package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestFeedPagesShowSidebar(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	addCategorySource(t, conn, "sports", "Cup final", "Transfer news", "Match report")
	addCategorySource(t, conn, "science", "Comet seen")

	for _, path := range []string{"/", "/category/sports", "/search?q=comet"} {
		resp, body := get(t, ts.URL+path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status = %d", path, resp.StatusCode)
		}
		if !strings.Contains(body, `<main id="main" class="container has-sidebar"`) {
			t.Errorf("%s: main column not marked as having a sidebar", path)
		}
		if !strings.Contains(body, `<aside class="sidebar" aria-label="Browse news">`) {
			t.Errorf("%s: sidebar missing", path)
		}
	}

	_, body := get(t, ts.URL+"/")
	sidebar := body[strings.Index(body, `<aside`):]
	for _, want := range []string{
		`<a href="/category/sports">Sports</a> <span class="count" aria-label="3 articles">3</span>`,
		`<a href="/category/science">Science</a>`,
		`<a href="https://sports.test" target="_blank" rel="noopener noreferrer">Sports Daily`,
	} {
		if !strings.Contains(sidebar, want) {
			t.Errorf("sidebar missing %q", want)
		}
	}
	// Most articles first.
	if strings.Index(sidebar, "Sports Daily") > strings.Index(sidebar, "Science Daily") {
		t.Error("sources not ordered by article count")
	}
	// Categories without articles are left out of "Popular categories".
	if strings.Contains(sidebar, `href="/category/politics"`) {
		t.Error("empty category listed in the sidebar")
	}
}

func TestSidebarEmptyState(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	_, body := get(t, ts.URL+"/")
	for _, want := range []string{
		"Categories appear here once articles are collected.",
		"No sources have been fetched yet.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty sidebar missing %q", want)
		}
	}
}

func TestSidebarEscapesSourceNames(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	seedArticles(t, conn, 1)
	if _, err := conn.Exec(`UPDATE sources SET name = '<script>alert(1)</script>', website_url = 'javascript:alert(1)'`); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, ts.URL+"/")
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("source name not escaped")
	}
	if strings.Contains(body, `href="javascript:`) {
		t.Error("javascript: URL rendered as a link")
	}
}

func TestErrorPageHasNoSidebar(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	resp, body := get(t, ts.URL+"/no-such-page")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if strings.Contains(body, `class="sidebar"`) {
		t.Error("sidebar shown on the error page")
	}
}

func TestLayoutAccessibilityLandmarks(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	_, body := get(t, ts.URL+"/")
	for _, want := range []string{
		`<a class="skip-link" href="#main">Skip to main content</a>`,
		`<main id="main"`,
		`<nav class="category-nav" aria-label="Categories">`,
		`<form class="search-form" action="/search" method="get" role="search">`,
		`<meta name="viewport" content="width=device-width, initial-scale=1">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q", want)
		}
	}
}

func TestStylesheetHasResponsiveRules(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	_, css := get(t, ts.URL+"/static/css/style.css")
	for _, want := range []string{"@media (max-width: 900px)", "@media (max-width: 600px)", "prefers-reduced-motion", ":focus-visible"} {
		if !strings.Contains(css, want) {
			t.Errorf("stylesheet missing %q", want)
		}
	}
}
