package web

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"newswire/internal/db"
)

// addCategorySource stores a source in the category with the given slug
// and one article per title, each published an hour after the previous.
func addCategorySource(t *testing.T, conn *sql.DB, slug string, titles ...string) {
	t.Helper()
	ctx := context.Background()
	cat, err := db.GetCategoryBySlug(ctx, conn, slug)
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.CreateSource(ctx, conn, db.Source{
		Name: cat.Name + " Daily", WebsiteURL: "https://" + slug + ".test",
		FeedURL: "https://" + slug + ".test/rss", CategoryID: cat.ID, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	var batch []db.Article
	for i, title := range titles {
		batch = append(batch, db.Article{
			SourceID: id, Title: title, Description: "Report: " + title,
			URL:         fmt.Sprintf("https://%s.test/%d", slug, i),
			PublishedAt: base.Add(time.Duration(i) * time.Hour),
		})
	}
	if _, err := db.InsertArticles(ctx, conn, batch); err != nil {
		t.Fatal(err)
	}
}

func TestCategoryNavigationOnEveryPage(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	for _, path := range []string{"/", "/search", "/category/science", "/missing"} {
		_, body := get(t, ts.URL+path)
		for _, want := range []string{
			`<a href="/category/technology"`, `<a href="/category/world-news"`, ">World News</a>",
			`action="/search"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", path, want)
			}
		}
	}

	_, body := get(t, ts.URL+"/category/science")
	if !strings.Contains(body, `<a href="/category/science" aria-current="page">Science</a>`) {
		t.Error("current category not marked in navigation")
	}
	if strings.Count(body, `aria-current="page"`) != 1 {
		t.Error("more than one navigation link marked current")
	}
}

func TestCategoryPageShowsOnlyItsArticles(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	addCategorySource(t, conn, "sports", "Cup final", "Transfer window")
	addCategorySource(t, conn, "science", "Comet sighted")

	resp, body := get(t, ts.URL+"/category/sports")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, `<h1 class="page-title">Sports</h1>`) || !strings.Contains(body, "<title>Sports · NewsWire</title>") {
		t.Error("category heading or title missing")
	}
	if i, j := strings.Index(body, "Transfer window"), strings.Index(body, "Cup final"); i < 0 || j < 0 || i > j {
		t.Errorf("sports articles missing or not newest first (%d, %d)", i, j)
	}
	if strings.Contains(body, "Comet sighted") {
		t.Error("science article shown on sports page")
	}

	_, body = get(t, ts.URL+"/category/technology")
	if !strings.Contains(body, "No Technology articles yet") {
		t.Error("empty category message missing")
	}
}

func TestCategoryPageErrors(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	addCategorySource(t, conn, "business", "Earnings")

	cases := map[string]int{
		"/category/cooking":         http.StatusNotFound,
		"/category/business?page=0": http.StatusBadRequest,
		"/category/business?page=x": http.StatusBadRequest,
		"/category/business?page=2": http.StatusNotFound,
		"/category/business?page=1": http.StatusOK,
	}
	for path, want := range cases {
		if resp, _ := get(t, ts.URL+path); resp.StatusCode != want {
			t.Errorf("%s: status = %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestCategoryPagination(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	titles := make([]string, articlesPerPage+3)
	for i := range titles {
		titles[i] = fmt.Sprintf("Story %02d", i)
	}
	addCategorySource(t, conn, "politics", titles...)

	_, body := get(t, ts.URL+"/category/politics")
	if !strings.Contains(body, `href="/category/politics?page=2" rel="next"`) {
		t.Error("next link missing on page 1")
	}
	_, body = get(t, ts.URL+"/category/politics?page=2")
	if !strings.Contains(body, `href="/category/politics?page=1" rel="prev"`) || !strings.Contains(body, "Story 00") {
		t.Error("page 2 missing previous link or oldest story")
	}
}

func search(t *testing.T, base, query string) (*http.Response, string) {
	t.Helper()
	return get(t, base+"/search?q="+url.QueryEscape(query))
}

func TestSearchFindsMatchingArticles(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	addCategorySource(t, conn, "science", "Comet sighted over Nairobi", "Vaccine trial results")
	addCategorySource(t, conn, "sports", "Nairobi marathon record")

	resp, body := search(t, ts.URL, "nairobi")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "2 results for &ldquo;nairobi&rdquo;") {
		t.Error("result count missing")
	}
	if !strings.Contains(body, "Comet sighted over Nairobi") || !strings.Contains(body, "Nairobi marathon record") {
		t.Error("matching articles missing")
	}
	if strings.Contains(body, "Vaccine trial") {
		t.Error("non-matching article shown")
	}
	if !strings.Contains(body, `value="nairobi"`) {
		t.Error("search box not filled with the query")
	}
	// The header search box is the only one; the page doesn't repeat it.
	if n := strings.Count(body, `role="search"`); n != 1 {
		t.Errorf("search page has %d search forms, want 1", n)
	}
	if !strings.Contains(body, `maxlength="200"`) {
		t.Error("search box missing the query length limit")
	}

	_, body = search(t, ts.URL, "report vaccine") // description + title
	if !strings.Contains(body, "1 result for") || !strings.Contains(body, "Vaccine trial results") {
		t.Error("multi-word search failed")
	}

	_, body = search(t, ts.URL, "volcano")
	if !strings.Contains(body, "0 results for") || !strings.Contains(body, "No articles match your search") {
		t.Error("no-results message missing")
	}
}

func TestSearchHandlesEmptyAndInvalidInput(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	addCategorySource(t, conn, "world-news", "Summit opens")

	for _, q := range []string{"", "   "} {
		resp, body := search(t, ts.URL, q)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Enter a word or phrase") {
			t.Errorf("empty query %q: status %d", q, resp.StatusCode)
		}
		if strings.Contains(body, "Summit opens") {
			t.Errorf("empty query %q listed articles", q)
		}
	}

	// FTS5 syntax must never reach SQLite as syntax.
	for _, q := range []string{`"`, `***`, `-^`, `()`} {
		resp, body := search(t, ts.URL, q)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "at least one letter or number") {
			t.Errorf("query %q: status %d", q, resp.StatusCode)
		}
	}
	// Operators and column filters are searched as ordinary words.
	for _, q := range []string{`( OR )`, `title:summit`, `summit NOT`, `NEAR(summit)`} {
		resp, body := search(t, ts.URL, q)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "result") {
			t.Errorf("query %q: status %d", q, resp.StatusCode)
		}
	}
	resp, body := search(t, ts.URL, `summit" OR "x`)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "0 results") {
		t.Errorf("quote injection: status %d", resp.StatusCode)
	}

	if resp, _ := search(t, ts.URL, strings.Repeat("a", maxSearchQueryLength+1)); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("long query: status = %d, want 400", resp.StatusCode)
	}
	if resp, _ := get(t, ts.URL+"/search?q=%ff%fe"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid UTF-8: status = %d, want 400", resp.StatusCode)
	}
	if resp, _ := get(t, ts.URL+"/search?q=summit&page=-1"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad page: status = %d, want 400", resp.StatusCode)
	}
	if resp, _ := get(t, ts.URL+"/search?q=summit&page=2"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("page past end: status = %d, want 404", resp.StatusCode)
	}
}

func TestSearchEscapesQueryAndPaginates(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	titles := make([]string, articlesPerPage+1)
	for i := range titles {
		titles[i] = fmt.Sprintf("Election update %02d", i)
	}
	addCategorySource(t, conn, "politics", titles...)

	_, body := search(t, ts.URL, `<script>alert(1)</script>`)
	if strings.Contains(body, "<script>alert") || !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("query not escaped")
	}

	_, body = search(t, ts.URL, `"Election" & update`)
	if !strings.Contains(body, "21 results for &ldquo;&#34;Election&#34; &amp; update&rdquo;") {
		t.Error("count or quoted query missing")
	}
	if !strings.Contains(body, `href="/search?page=2&amp;q=%22Election%22&#43;%26&#43;update" rel="next"`) {
		t.Log(body[strings.Index(body, `class="pagination"`):])
		t.Error("next page link missing or does not keep the query")
	}
}
