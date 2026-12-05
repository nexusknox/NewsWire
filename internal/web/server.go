// Package web contains the HTTP handlers, templates and static assets.
package web

import (
	"bytes"
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"time"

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
}

// templateFuncs are helpers available to every template.
var templateFuncs = template.FuncMap{
	"fmtTime": formatTime,
}

// New parses templates and returns a ready-to-use Server. Feeds are fetched
// with the SSRF-guarded default fetcher.
func New(db *sql.DB, admin AdminCredentials) (*Server, error) {
	pages := make(map[string]*template.Template)
	for _, page := range []string{"home.html", "error.html", "admin_sources.html", "admin_source_form.html", "admin_fetch.html"} {
		t, err := template.New(page).Funcs(templateFuncs).ParseFS(templateFS, "templates/layout.html", "templates/"+page)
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
	}, nil
}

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
	s.registerAdminRoutes(mux)
	mux.HandleFunc("/", s.handleNotFound)

	// Browsers resend basic-auth credentials automatically, so admin forms
	// would be open to cross-site request forgery. CrossOriginProtection
	// rejects unsafe (POST, etc.) requests coming from another origin,
	// using the Sec-Fetch-Site and Origin headers browsers send.
	csrf := http.NewCrossOriginProtection()
	return logRequests(csrf.Handler(mux))
}

// articlesPerPage is how many articles the homepage shows per page.
const articlesPerPage = 20

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			s.renderError(w, http.StatusBadRequest, "The page number must be a whole number of 1 or more.")
			return
		}
		page = n
	}

	total, err := db.CountArticles(r.Context(), s.db)
	if err != nil {
		log.Printf("web: count articles: %v", err)
		s.renderError(w, http.StatusInternalServerError, "The news feed could not be loaded.")
		return
	}
	totalPages := max(1, (total+articlesPerPage-1)/articlesPerPage)
	if page > totalPages {
		s.renderError(w, http.StatusNotFound, "That page of the news feed does not exist.")
		return
	}

	articles, err := db.ListLatestArticles(r.Context(), s.db, articlesPerPage, (page-1)*articlesPerPage)
	if err != nil {
		log.Printf("web: list articles: %v", err)
		s.renderError(w, http.StatusInternalServerError, "The news feed could not be loaded.")
		return
	}

	title := "Latest News"
	if page > 1 {
		title = fmt.Sprintf("Latest News – Page %d", page)
	}
	s.render(w, http.StatusOK, "home.html", map[string]any{
		"Title":      title,
		"Articles":   articles,
		"Page":       page,
		"TotalPages": totalPages,
		"PrevPage":   page - 1, // 0 means there is no previous page
		"NextPage":   nextPage(page, totalPages),
	})
}

// nextPage returns the page after page, or 0 when page is the last one.
func nextPage(page, totalPages int) int {
	if page >= totalPages {
		return 0
	}
	return page + 1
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

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Microsecond))
	})
}
