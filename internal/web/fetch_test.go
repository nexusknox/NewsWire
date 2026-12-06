package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"newswire/internal/collector"
	"newswire/internal/db"
	"newswire/internal/feeds"
)

const testFeed = `<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>Story &lt;b&gt;one&lt;/b&gt;</title><link>/story/1</link></item>
<item><title>Story two</title><link>/story/2</link></item>
</channel></rss>`

// newFetchTestServer starts the app with a collector that may reach the
// local feed server (the production fetcher blocks loopback addresses).
func newFetchTestServer(t *testing.T) (*httptest.Server, *httptest.Server, *sql.DB) {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	s, err := New(conn, AdminCredentials{User: testUser, Password: testPass})
	if err != nil {
		t.Fatal(err)
	}
	s.collector = collector.New(conn, feeds.NewFetcher(feeds.Options{AllowPrivateNetworks: true, Timeout: 2 * time.Second}))
	app := httptest.NewServer(s.Routes())
	t.Cleanup(app.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(testFeed)) })
	mux.HandleFunc("/broken.xml", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not a feed")) })
	feedSrv := httptest.NewServer(mux)
	t.Cleanup(feedSrv.Close)

	return app, feedSrv, conn
}

func TestAdminFetchAll(t *testing.T) {
	app, feedSrv, conn := newFetchTestServer(t)
	ctx := context.Background()
	db.CreateSource(ctx, conn, db.Source{Name: "Good Feed", WebsiteURL: "https://good.test", FeedURL: feedSrv.URL + "/feed.xml", CategoryID: 1, Enabled: true})
	db.CreateSource(ctx, conn, db.Source{Name: "Broken Feed", WebsiteURL: "https://broken.test", FeedURL: feedSrv.URL + "/broken.xml", CategoryID: 1, Enabled: true})

	resp, body := adminDo(t, http.MethodPost, app.URL+"/admin/fetch", url.Values{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{"Fetch results", "Good Feed", "Broken Feed", "2 new articles from 2 sources; 1 failed", "not an RSS or Atom feed"} {
		if !strings.Contains(body, want) {
			t.Errorf("summary missing %q", want)
		}
	}
	if n, _ := db.CountArticles(ctx, conn); n != 2 {
		t.Fatalf("articles = %d, want 2", n)
	}

	// Fetching again adds nothing.
	_, body = adminDo(t, http.MethodPost, app.URL+"/admin/fetch", url.Values{})
	if !strings.Contains(body, "0 new articles") {
		t.Error("second fetch should report 0 new articles")
	}
	if n, _ := db.CountArticles(ctx, conn); n != 2 {
		t.Fatalf("articles after refetch = %d, want 2", n)
	}

	// The sources page shows the fetch status, with feed-supplied error
	// text escaped like any other untrusted content.
	_, body = adminDo(t, http.MethodGet, app.URL+"/admin/sources", nil)
	if !strings.Contains(body, "UTC") || !strings.Contains(body, "badge-error") {
		t.Error("sources page does not show last fetch time and error")
	}
}

func TestAdminFetchSingleSource(t *testing.T) {
	app, feedSrv, conn := newFetchTestServer(t)
	id, _ := db.CreateSource(context.Background(), conn, db.Source{
		Name: "Solo", WebsiteURL: "https://solo.test", FeedURL: feedSrv.URL + "/feed.xml", CategoryID: 1,
	})

	resp, body := adminDo(t, http.MethodPost, app.URL+"/admin/sources/"+itoa(id)+"/fetch", url.Values{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "2 new articles from 1 source.") {
		t.Fatalf("status = %d; summary missing", resp.StatusCode)
	}
	// Titles from feeds are plain text: the escaped tags in the feed were
	// stripped by the parser, and nothing from the feed is rendered as HTML.
	if strings.Contains(body, "<b>one</b>") {
		t.Error("feed markup reached the page")
	}

	if resp, _ := adminDo(t, http.MethodPost, app.URL+"/admin/sources/999/fetch", url.Values{}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown source: status = %d, want 404", resp.StatusCode)
	}
}

func TestAdminFetchWithNoSources(t *testing.T) {
	app, _, _ := newFetchTestServer(t)
	_, body := adminDo(t, http.MethodPost, app.URL+"/admin/fetch", url.Values{})
	if !strings.Contains(body, "There are no enabled sources") {
		t.Error("empty state not shown")
	}
}

func TestAdminFetchRequiresAuthAndPost(t *testing.T) {
	app, _, _ := newFetchTestServer(t)

	resp, err := http.Post(app.URL+"/admin/fetch", "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unauthenticated fetch: status = %d, want 401", resp.StatusCode)
	}

	if resp, _ := adminDo(t, http.MethodGet, app.URL+"/admin/fetch", nil); resp.StatusCode == http.StatusOK {
		t.Error("GET /admin/fetch should not trigger a fetch")
	}

	req, _ := http.NewRequest(http.MethodPost, app.URL+"/admin/fetch", nil)
	req.SetBasicAuth(testUser, testPass)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site fetch: status = %d, want 403", resp.StatusCode)
	}
}

func TestDefaultCollectorBlocksLoopbackFeeds(t *testing.T) {
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	s, _ := New(conn, AdminCredentials{User: testUser, Password: testPass})
	app := httptest.NewServer(s.Routes()) // production collector: SSRF guard on
	defer app.Close()

	var hit atomic.Bool
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit.Store(true) }))
	defer feedSrv.Close()
	// Bypass form validation (which rejects 127.0.0.1) to simulate a
	// hostname that later resolves to a loopback address.
	db.CreateSource(context.Background(), conn, db.Source{Name: "Sneaky", WebsiteURL: "https://x.test", FeedURL: feedSrv.URL + "/feed.xml", CategoryID: 1, Enabled: true})

	_, body := adminDo(t, http.MethodPost, app.URL+"/admin/fetch", url.Values{})
	if !strings.Contains(body, "blocked: feed host resolves to a non-public address") {
		t.Errorf("block not reported in summary")
	}
	if hit.Load() {
		t.Fatal("collector reached a loopback feed server")
	}
}

func TestFormatTime(t *testing.T) {
	if got := formatTime("2026-05-06T07:08:09Z"); got != "May 6, 2026 07:08 UTC" {
		t.Errorf("formatTime = %q", got)
	}
	if got := formatTime("garbage"); got != "garbage" {
		t.Errorf("formatTime(garbage) = %q", got)
	}
}

// http.Server.Shutdown doesn't cancel running handlers, so a manual fetch
// of a slow feed must stop by itself when the application shuts down.
func TestManualFetchStopsOnShutdown(t *testing.T) {
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	requested := make(chan struct{}, 1)
	slowFeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested <- struct{}{}
		<-r.Context().Done() // never answers; waits until the client gives up
	}))
	t.Cleanup(slowFeed.Close)

	s, err := New(conn, AdminCredentials{User: testUser, Password: testPass})
	if err != nil {
		t.Fatal(err)
	}
	s.collector = collector.New(conn, feeds.NewFetcher(feeds.Options{AllowPrivateNetworks: true, Timeout: time.Minute}))
	shutdown, stop := context.WithCancel(context.Background())
	s.SetShutdownContext(shutdown)
	db.CreateSource(context.Background(), conn, db.Source{Name: "Slow", WebsiteURL: "https://slow.test", FeedURL: slowFeed.URL, CategoryID: 1, Enabled: true})

	done := make(chan int)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/admin/fetch", strings.NewReader(""))
		req.SetBasicAuth(testUser, testPass)
		rec := httptest.NewRecorder()
		s.Routes().ServeHTTP(rec, req)
		done <- rec.Code
	}()

	<-requested
	stop()
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("status = %d, want 200 with an interrupted result", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("manual fetch kept running after shutdown")
	}
}
