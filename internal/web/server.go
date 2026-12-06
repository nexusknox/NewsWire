// Package web contains the HTTP handlers, templates and static assets.
package web

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"newswire/internal/collector"
	"newswire/internal/db"
	"newswire/internal/feeds"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Server holds dependencies shared by HTTP handlers.
type Server struct {
	db        *sql.DB
	admin     AdminCredentials
	pages     map[string]*template.Template
	collector *collector.Collector
	// shutdown is cancelled when the application stops; long-running
	// handlers (manual feed fetches) stop with it so the HTTP server can
	// shut down promptly. See SetShutdownContext.
	shutdown context.Context
}

// templateFuncs are helpers available to every template.
var templateFuncs = template.FuncMap{
	"fmtTime": formatTime,
}

// New parses templates and returns a ready-to-use Server. Feeds are fetched
// with the SSRF-guarded default fetcher.
func New(db *sql.DB, admin AdminCredentials) (*Server, error) {
	pages := make(map[string]*template.Template)
	for _, page := range []string{"home.html", "search.html", "error.html", "admin_sources.html", "admin_source_form.html", "admin_fetch.html"} {
		t, err := template.New(page).Funcs(templateFuncs).ParseFS(templateFS, "templates/layout.html", "templates/feed.html", "templates/sidebar.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("web: parse template %s: %w", page, err)
		}
		pages[page] = t
	}
	return &Server{
		db:        db,
		admin:     admin,
		pages:     pages,
		collector: collector.New(db, feeds.NewFetcher(feeds.Options{})),
		shutdown:  context.Background(),
	}, nil
}

// SetShutdownContext makes manual feed fetches stop when ctx is cancelled.
// http.Server.Shutdown waits for running handlers but does not cancel their
// contexts, so without this an admin's "Fetch all" could hold up shutdown
// for up to fetchTimeout.
func (s *Server) SetShutdownContext(ctx context.Context) { s.shutdown = ctx }

// Collector returns the collector used for manual fetches from the admin
// interface. The background scheduler must share it so that the two never
// fetch the same source at the same time.
func (s *Server) Collector() *collector.Collector { return s.collector }

// formatTime renders a stored RFC 3339 timestamp for display, or returns
// the input unchanged if it can't be parsed.
func formatTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.UTC().Format("Jan 2, 2006 15:04 UTC")
}

// Routes returns the application's HTTP handler.
func (s *Server) Routes() http.Handler {
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // embedded path is fixed at compile time
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /category/{slug}", s.handleCategory)
	mux.HandleFunc("GET /search", s.handleSearch)
	s.registerAdminRoutes(mux)
	mux.HandleFunc("/", s.handleNotFound)

	// Browsers resend basic-auth credentials automatically, so admin forms
	// would be open to cross-site request forgery. CrossOriginProtection
	// rejects unsafe (POST, etc.) requests coming from another origin,
	// using the Sec-Fetch-Site and Origin headers browsers send.
	csrf := http.NewCrossOriginProtection()
	return logRequests(securityHeaders(csrf.Handler(mux)))
}

// contentSecurityPolicy allows only NewsWire's own scripts, styles and
// forms. Article thumbnails are hot-linked from publishers, so images may
// come from any web origin. If feed content ever slipped past template
// escaping, injected scripts still would not run.
const contentSecurityPolicy = "default-src 'self'; img-src 'self' https: http: data:; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// securityHeaders adds browser hardening headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY") // for browsers without frame-ancestors
		next.ServeHTTP(w, r)
	})
}

// articlesPerPage is how many articles a feed page shows.
const articlesPerPage = 20

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	page, ok := s.pageParam(w, r)
	if !ok {
		return
	}
	data, ok := s.loadFeed(w, r, page, feedSource{
		count: func(ctx context.Context) (int, error) { return db.CountArticles(ctx, s.db) },
		list: func(ctx context.Context, limit, offset int) ([]db.FeedArticle, error) {
			return db.ListLatestArticles(ctx, s.db, limit, offset)
		},
		pageURL: func(p int) string { return "/?page=" + strconv.Itoa(p) },
	})
	if !ok {
		return
	}
	data["Title"] = titleWithPage("Latest News", page)
	data["Heading"] = "Latest News"
	data["Active"] = "home"
	data["EmptyMessage"] = "No articles yet. Once sources are added and fetched in the admin area, the latest news will appear here."
	s.addSidebar(r.Context(), data)
	s.render(w, http.StatusOK, "home.html", data)
}

func (s *Server) handleCategory(w http.ResponseWriter, r *http.Request) {
	cat, err := db.GetCategoryBySlug(r.Context(), s.db, r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		s.renderError(w, http.StatusNotFound, "That category does not exist.")
		return
	}
	if err != nil {
		log.Printf("web: get category: %v", err)
		s.renderError(w, http.StatusInternalServerError, "The category could not be loaded.")
		return
	}

	page, ok := s.pageParam(w, r)
	if !ok {
		return
	}
	data, ok := s.loadFeed(w, r, page, feedSource{
		count: func(ctx context.Context) (int, error) { return db.CountArticlesInCategory(ctx, s.db, cat.ID) },
		list: func(ctx context.Context, limit, offset int) ([]db.FeedArticle, error) {
			return db.ListArticlesInCategory(ctx, s.db, cat.ID, limit, offset)
		},
		pageURL: func(p int) string { return "/category/" + url.PathEscape(cat.Slug) + "?page=" + strconv.Itoa(p) },
	})
	if !ok {
		return
	}
	data["Title"] = titleWithPage(cat.Name, page)
	data["Heading"] = cat.Name
	data["Active"] = cat.Slug
	data["EmptyMessage"] = "No " + cat.Name + " articles yet. Articles appear here once a source in this category has been fetched."
	s.addSidebar(r.Context(), data)
	s.render(w, http.StatusOK, "home.html", data)
}

// maxSearchQueryLength is the longest search input accepted, in characters.
const maxSearchQueryLength = 200

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(query) {
		s.renderError(w, http.StatusBadRequest, "The search text is not valid text.")
		return
	}
	if utf8.RuneCountInString(query) > maxSearchQueryLength {
		s.renderError(w, http.StatusBadRequest,
			fmt.Sprintf("Search text can be at most %d characters long.", maxSearchQueryLength))
		return
	}

	data := map[string]any{
		"Title":          "Search",
		"Active":         "search",
		"Query":          query,
		"MaxQueryLength": maxSearchQueryLength,
	}
	terms := db.SearchTerms(query)
	switch {
	case query == "":
		data["Notice"] = "Enter a word or phrase to search article titles and summaries."
		s.render(w, http.StatusOK, "search.html", data)
		return
	case len(terms) == 0:
		data["Notice"] = "Your search needs at least one letter or number."
		s.render(w, http.StatusOK, "search.html", data)
		return
	}

	page, ok := s.pageParam(w, r)
	if !ok {
		return
	}
	feed, ok := s.loadFeed(w, r, page, feedSource{
		count: func(ctx context.Context) (int, error) { return db.CountSearchResults(ctx, s.db, terms) },
		list: func(ctx context.Context, limit, offset int) ([]db.FeedArticle, error) {
			return db.SearchArticles(ctx, s.db, terms, limit, offset)
		},
		pageURL: func(p int) string {
			return "/search?" + url.Values{"q": {query}, "page": {strconv.Itoa(p)}}.Encode()
		},
	})
	if !ok {
		return
	}
	maps.Copy(data, feed)
	data["Title"] = titleWithPage("Search: "+query, page)
	data["EmptyMessage"] = "No articles match your search. Try fewer or different words."
	s.addSidebar(r.Context(), data)
	s.render(w, http.StatusOK, "search.html", data)
}

// pageParam reads the optional ?page= parameter. On invalid input it
// renders a 400 page and returns ok == false.
func (s *Server) pageParam(w http.ResponseWriter, r *http.Request) (page int, ok bool) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		return 1, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		s.renderError(w, http.StatusBadRequest, "The page number must be a whole number of 1 or more.")
		return 0, false
	}
	return n, true
}

// feedSource describes one paginated list of articles: how to count it,
// how to read a page of it, and the URL of a given page.
type feedSource struct {
	count   func(ctx context.Context) (int, error)
	list    func(ctx context.Context, limit, offset int) ([]db.FeedArticle, error)
	pageURL func(page int) string
}

// loadFeed reads one page of src and returns the template data the "feed"
// template needs. It renders an error page and returns ok == false if the
// page doesn't exist or the database fails.
func (s *Server) loadFeed(w http.ResponseWriter, r *http.Request, page int, src feedSource) (map[string]any, bool) {
	total, err := src.count(r.Context())
	if err != nil {
		log.Printf("web: count articles: %v", err)
		s.renderError(w, http.StatusInternalServerError, "The articles could not be loaded.")
		return nil, false
	}
	totalPages := max(1, (total+articlesPerPage-1)/articlesPerPage)
	if page > totalPages {
		s.renderError(w, http.StatusNotFound, "That page does not exist.")
		return nil, false
	}

	articles, err := src.list(r.Context(), articlesPerPage, (page-1)*articlesPerPage)
	if err != nil {
		log.Printf("web: list articles: %v", err)
		s.renderError(w, http.StatusInternalServerError, "The articles could not be loaded.")
		return nil, false
	}

	data := map[string]any{
		"Articles":   articles,
		"Total":      total,
		"Page":       page,
		"TotalPages": totalPages,
		"PrevURL":    "",
		"NextURL":    "",
	}
	if page > 1 {
		data["PrevURL"] = src.pageURL(page - 1)
	}
	if page < totalPages {
		data["NextURL"] = src.pageURL(page + 1)
	}
	return data, true
}

// titleWithPage adds the page number to a browser-tab title after page 1.
func titleWithPage(title string, page int) string {
	if page > 1 {
		return fmt.Sprintf("%s – Page %d", title, page)
	}
	return title
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.renderError(w, http.StatusNotFound, "The page you are looking for does not exist.")
}

func (s *Server) renderError(w http.ResponseWriter, status int, message string) {
	s.render(w, status, "error.html", map[string]any{
		"Title":   http.StatusText(status),
		"Status":  status,
		"Message": message,
	})
}

// render executes a page into a buffer first so template errors never send
// a half-written response.
func (s *Server) render(w http.ResponseWriter, status int, page string, data any) {
	t, ok := s.pages[page]
	if !ok {
		log.Printf("web: unknown template %q", page)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if m, ok := data.(map[string]any); ok {
		s.addLayoutData(m)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		log.Printf("web: render %s: %v", page, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// addLayoutData fills in the values the shared layout reads, so every page
// gets the category navigation and handlers only set what they use.
func (s *Server) addLayoutData(data map[string]any) {
	for _, key := range []string{"Active", "Query"} {
		if _, ok := data[key]; !ok {
			data[key] = ""
		}
	}
	if _, ok := data["NavCategories"]; ok || s.db == nil {
		return
	}
	// The navigation is a convenience: if it can't be loaded the page is
	// still shown, just without it.
	cats, err := db.ListCategories(context.Background(), s.db)
	if err != nil {
		log.Printf("web: list categories for navigation: %v", err)
		return
	}
	data["NavCategories"] = cats
}

// Sidebar limits: how many popular categories and sources are listed.
const (
	sidebarCategories = 7
	sidebarSources    = 8
)

// sidebarData is what the feed pages' sidebar shows.
type sidebarData struct {
	Categories []db.CategoryCount
	Sources    []db.SourceCount
}

// addSidebar loads the popular categories and sources shown beside the
// news feed. Like the navigation it is a convenience: if it can't be loaded
// the page is still shown, just without the sidebar.
func (s *Server) addSidebar(ctx context.Context, data map[string]any) {
	if s.db == nil {
		return
	}
	cats, err := db.PopularCategories(ctx, s.db, sidebarCategories)
	if err != nil {
		log.Printf("web: load sidebar categories: %v", err)
		return
	}
	srcs, err := db.TopSources(ctx, s.db, sidebarSources)
	if err != nil {
		log.Printf("web: load sidebar sources: %v", err)
		return
	}
	data["Sidebar"] = sidebarData{Categories: cats, Sources: srcs}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer, so
// handlers can still extend their write deadline (see fetchContext).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Microsecond))
	})
}
