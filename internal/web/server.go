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
	"time"

	"newswire/internal/collector"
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

// placeholderArticle is temporary sample data until real articles exist.
type placeholderArticle struct {
	Title       string
	Description string
	Source      string
	PublishedAt time.Time
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	articles := []placeholderArticle{
		{"Welcome to NewsWire", "Your news feed will appear here once RSS sources are added.", "NewsWire", now},
		{"Sample headline: markets open higher", "This is placeholder content used to preview the layout.", "Example Business", now.Add(-time.Hour)},
		{"Sample headline: new space telescope images released", "This is placeholder content used to preview the layout.", "Example Science", now.Add(-3 * time.Hour)},
	}
	s.render(w, http.StatusOK, "home.html", map[string]any{
		"Title":    "Latest News",
		"Articles": articles,
	})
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
