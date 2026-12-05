package web

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"newswire/internal/db"
)

// seedArticles adds one source and n articles; article i is published i
// hours after a fixed base time, so the highest i is the newest.
func seedArticles(t *testing.T, conn *sql.DB, n int) {
	t.Helper()
	ctx := context.Background()
	sourceID, err := db.CreateSource(ctx, conn, db.Source{
		Name: "Example Times", WebsiteURL: "https://example.test", FeedURL: "https://example.test/rss",
		CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)
	var batch []db.Article
	for i := 1; i <= n; i++ {
		a := db.Article{
			SourceID:    sourceID,
			Title:       fmt.Sprintf("Headline %02d", i),
			Description: fmt.Sprintf("Summary %02d", i),
			URL:         fmt.Sprintf("https://example.test/news/%d", i),
			PublishedAt: base.Add(time.Duration(i) * time.Hour),
		}
		if i == n {
			a.ImageURL = "https://example.test/img/lead.jpg"
		}
		batch = append(batch, a)
	}
	if _, err := db.InsertArticles(ctx, conn, batch); err != nil {
		t.Fatal(err)
	}
}

func TestHomepageShowsArticlesNewestFirst(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	seedArticles(t, conn, 3)

	resp, body := get(t, ts.URL+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`<a href="https://example.test/news/3" target="_blank" rel="noopener noreferrer">Headline 03`,
		"Summary 03",
		"Example Times",
		`<time datetime="2026-04-01T11:00:00Z">Apr 1, 2026 11:00 UTC</time>`,
		`<img src="https://example.test/img/lead.jpg"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("homepage missing %q", want)
		}
	}
	if strings.Contains(body, "No articles yet") {
		t.Error("empty-state message shown alongside articles")
	}
	if strings.Count(body, "<img ") != 1 {
		t.Errorf("want exactly one thumbnail, got %d", strings.Count(body, "<img "))
	}
	i3, i2, i1 := strings.Index(body, "Headline 03"), strings.Index(body, "Headline 02"), strings.Index(body, "Headline 01")
	if !(i3 < i2 && i2 < i1) {
		t.Errorf("articles not newest first: positions %d, %d, %d", i3, i2, i1)
	}
	if strings.Contains(body, `class="pagination"`) {
		t.Error("pagination shown for a single page")
	}
}

func TestHomepagePagination(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	seedArticles(t, conn, articlesPerPage+5) // two pages

	_, page1 := get(t, ts.URL+"/")
	newest := fmt.Sprintf("Headline %02d", articlesPerPage+5)
	if !strings.Contains(page1, newest) || strings.Contains(page1, "Headline 05<") {
		t.Error("page 1 should hold the newest articles only")
	}
	if !strings.Contains(page1, "Page 1 of 2") || !strings.Contains(page1, `href="/?page=2"`) {
		t.Error("page 1 missing pagination to page 2")
	}
	if strings.Contains(page1, "Newer") {
		t.Error("page 1 should not link to a newer page")
	}

	resp, page2 := get(t, ts.URL+"/?page=2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("page 2 status = %d", resp.StatusCode)
	}
	if got := strings.Count(page2, "<article "); got != 5 {
		t.Errorf("page 2 articles = %d, want 5", got)
	}
	if !strings.Contains(page2, "Headline 01") || strings.Contains(page2, newest) {
		t.Error("page 2 should hold the oldest articles only")
	}
	if !strings.Contains(page2, "Page 2 of 2") || !strings.Contains(page2, `href="/?page=1"`) || strings.Contains(page2, "Older") {
		t.Error("page 2 pagination links wrong")
	}
	if !strings.Contains(page2, "<title>Latest News – Page 2 · NewsWire</title>") {
		t.Error("page 2 title missing page number")
	}
}

func TestHomepageBadPage(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	seedArticles(t, conn, 2)

	for query, want := range map[string]int{
		"?page=0":                    http.StatusBadRequest,
		"?page=-1":                   http.StatusBadRequest,
		"?page=abc":                  http.StatusBadRequest,
		"?page=1.5":                  http.StatusBadRequest,
		"?page=99999999999999999999": http.StatusBadRequest,
		"?page=2":                    http.StatusNotFound,
		"?page=1":                    http.StatusOK,
	} {
		resp, _ := get(t, ts.URL+"/"+query)
		if resp.StatusCode != want {
			t.Errorf("%s: status = %d, want %d", query, resp.StatusCode, want)
		}
	}
}

func TestHomepageEscapesFeedContent(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	ctx := context.Background()
	sourceID, err := db.CreateSource(ctx, conn, db.Source{
		Name: "Evil <b>Source</b>", WebsiteURL: "https://evil.test", FeedURL: "https://evil.test/rss", CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.InsertArticles(ctx, conn, []db.Article{{
		SourceID: sourceID, Title: `<script>alert(1)</script>`, Description: `<img src=x onerror=alert(1)>`,
		URL: "javascript:alert(1)", PublishedAt: time.Now(),
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, body := get(t, ts.URL+"/")
	for _, bad := range []string{"<script>alert", "<img src=x", "<b>Source</b>", `href="javascript:`} {
		if strings.Contains(body, bad) {
			t.Errorf("unescaped feed content in page: %q", bad)
		}
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("title not shown escaped")
	}
}
