package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"newswire/internal/db"
)

const maxFormBytes = 64 << 10 // 64 KiB is plenty for the source form

// flashMessages maps the ?msg= codes used after redirects to display text.
var flashMessages = map[string]string{
	"created":  "Source added.",
	"updated":  "Source updated.",
	"deleted":  "Source deleted.",
	"enabled":  "Source enabled.",
	"disabled": "Source disabled.",
}

func (s *Server) registerAdminRoutes(mux *http.ServeMux) {
	admin := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, s.requireAdmin(h))
	}
	admin("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/sources", http.StatusSeeOther)
	})
	admin("GET /admin/sources", s.handleSourceList)
	admin("GET /admin/sources/new", s.handleSourceNew)
	admin("POST /admin/sources", s.handleSourceCreate)
	admin("GET /admin/sources/{id}/edit", s.handleSourceEdit)
	admin("POST /admin/sources/{id}", s.handleSourceUpdate)
	admin("POST /admin/sources/{id}/toggle", s.handleSourceToggle)
	admin("POST /admin/sources/{id}/delete", s.handleSourceDelete)
	admin("POST /admin/sources/{id}/fetch", s.handleSourceFetch)
	admin("POST /admin/fetch", s.handleFetchAll)
}

// handleSourceToggle sets the enabled flag to the submitted value. Sending
// the target state (rather than "flip it") keeps a double submit harmless.
func (s *Server) handleSourceToggle(w http.ResponseWriter, r *http.Request) {
	id, ok := s.sourceID(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		s.renderError(w, http.StatusBadRequest, "The submitted form could not be read.")
		return
	}
	enabled := r.PostForm.Get("enabled") == "true"

	err := db.SetSourceEnabled(r.Context(), s.db, id, enabled)
	switch {
	case errors.Is(err, db.ErrNotFound):
		s.handleNotFound(w, r)
	case err != nil:
		s.serverError(w, err)
	case enabled:
		http.Redirect(w, r, "/admin/sources?msg=enabled", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/admin/sources?msg=disabled", http.StatusSeeOther)
	}
}

func (s *Server) handleSourceDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := s.sourceID(w, r)
	if !ok {
		return
	}
	err := db.DeleteSource(r.Context(), s.db, id)
	switch {
	case errors.Is(err, db.ErrNotFound):
		s.handleNotFound(w, r)
	case err != nil:
		s.serverError(w, err)
	default:
		http.Redirect(w, r, "/admin/sources?msg=deleted", http.StatusSeeOther)
	}
}

func (s *Server) handleSourceList(w http.ResponseWriter, r *http.Request) {
	sources, err := db.ListSources(r.Context(), s.db)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.render(w, http.StatusOK, "admin_sources.html", map[string]any{
		"Title":   "Sources",
		"Admin":   true,
		"Sources": sources,
		"Message": flashMessages[r.URL.Query().Get("msg")],
	})
}

func (s *Server) handleSourceNew(w http.ResponseWriter, r *http.Request) {
	s.renderSourceForm(w, r, http.StatusOK, 0, sourceForm{Enabled: true}, nil)
}

func (s *Server) handleSourceCreate(w http.ResponseWriter, r *http.Request) {
	form, ok := s.parseSourceForm(w, r)
	if !ok {
		return
	}
	src, errs, err := s.validateSourceForm(r, form)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if errs != nil {
		s.renderSourceForm(w, r, http.StatusUnprocessableEntity, 0, form, errs)
		return
	}

	_, err = db.CreateSource(r.Context(), s.db, src)
	if errors.Is(err, db.ErrDuplicateFeed) {
		s.renderSourceForm(w, r, http.StatusUnprocessableEntity, 0, form, map[string]string{"FeedURL": err.Error() + "."})
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/admin/sources?msg=created", http.StatusSeeOther)
}

func (s *Server) handleSourceEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := s.sourceID(w, r)
	if !ok {
		return
	}
	src, err := db.GetSource(r.Context(), s.db, id)
	if errors.Is(err, db.ErrNotFound) {
		s.handleNotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	form := sourceForm{
		Name:       src.Name,
		WebsiteURL: src.WebsiteURL,
		FeedURL:    src.FeedURL,
		CategoryID: strconv.FormatInt(src.CategoryID, 10),
		Enabled:    src.Enabled,
	}
	s.renderSourceForm(w, r, http.StatusOK, id, form, nil)
}

func (s *Server) handleSourceUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := s.sourceID(w, r)
	if !ok {
		return
	}
	form, ok := s.parseSourceForm(w, r)
	if !ok {
		return
	}
	src, errs, err := s.validateSourceForm(r, form)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if errs != nil {
		s.renderSourceForm(w, r, http.StatusUnprocessableEntity, id, form, errs)
		return
	}

	src.ID = id
	err = db.UpdateSource(r.Context(), s.db, src)
	switch {
	case errors.Is(err, db.ErrNotFound):
		s.handleNotFound(w, r)
	case errors.Is(err, db.ErrDuplicateFeed):
		s.renderSourceForm(w, r, http.StatusUnprocessableEntity, id, form, map[string]string{"FeedURL": err.Error() + "."})
	case err != nil:
		s.serverError(w, err)
	default:
		http.Redirect(w, r, "/admin/sources?msg=updated", http.StatusSeeOther)
	}
}

// sourceID parses the {id} path value, rendering a 404 if it is invalid.
func (s *Server) sourceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.handleNotFound(w, r)
		return 0, false
	}
	return id, true
}

// parseSourceForm reads the submitted form, limiting the body size.
func (s *Server) parseSourceForm(w http.ResponseWriter, r *http.Request) (sourceForm, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		s.renderError(w, http.StatusBadRequest, "The submitted form could not be read.")
		return sourceForm{}, false
	}
	return sourceForm{
		Name:       r.PostForm.Get("name"),
		WebsiteURL: r.PostForm.Get("website_url"),
		FeedURL:    r.PostForm.Get("feed_url"),
		CategoryID: r.PostForm.Get("category_id"),
		Enabled:    r.PostForm.Get("enabled") == "on",
	}, true
}

func (s *Server) validateSourceForm(r *http.Request, form sourceForm) (db.Source, map[string]string, error) {
	cats, err := db.ListCategories(r.Context(), s.db)
	if err != nil {
		return db.Source{}, nil, err
	}
	src, errs := form.validate(cats)
	return src, errs, nil
}

// renderSourceForm shows the add form (id == 0) or the edit form.
func (s *Server) renderSourceForm(w http.ResponseWriter, r *http.Request, status int, id int64, form sourceForm, errs map[string]string) {
	cats, err := db.ListCategories(r.Context(), s.db)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if errs == nil {
		errs = map[string]string{}
	}
	title, action := "Add source", "/admin/sources"
	if id != 0 {
		title, action = "Edit source", "/admin/sources/"+strconv.FormatInt(id, 10)
	}
	s.render(w, status, "admin_source_form.html", map[string]any{
		"Title":      title,
		"Admin":      true,
		"Action":     action,
		"Form":       form,
		"Errors":     errs,
		"Categories": cats,
	})
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	log.Printf("web: %v", err)
	s.renderError(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
}
