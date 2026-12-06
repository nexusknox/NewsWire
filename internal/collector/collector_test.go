package collector

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"newswire/internal/db"
	"newswire/internal/feeds"
)

const goodFeed = `<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>One</title><link>/a/1?utm_source=rss</link><pubDate>Mon, 05 Jan 2026 10:30:00 GMT</pubDate></item>
<item><title>Two</title><link>/a/2</link></item>
<item><title>Future</title><link>/a/3</link><pubDate>Mon, 01 Jan 2099 00:00:00 GMT</pubDate></item>
</channel></rss>`

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func addSource(t *testing.T, conn *sql.DB, name, feedURL string, enabled bool) int64 {
	t.Helper()
	id, err := db.CreateSource(context.Background(), conn, db.Source{
		Name: name, WebsiteURL: "https://example.com", FeedURL: feedURL, CategoryID: 1, Enabled: enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func feedServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/good.xml", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(goodFeed)) })
	mux.HandleFunc("/broken.xml", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<rss><channel><item>")) })
	mux.HandleFunc("/gone.xml", http.NotFound)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newCollector(conn *sql.DB) *Collector {
	c := New(conn, feeds.NewFetcher(feeds.Options{AllowPrivateNetworks: true, Timeout: 2 * time.Second}))
	c.now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	return c
}

func TestCollectAllStoresArticlesWithoutDuplicates(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	srv := feedServer(t)
	id := addSource(t, conn, "Good", srv.URL+"/good.xml", true)
	c := newCollector(conn)

	results, err := c.CollectAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Err != nil || results[0].Items != 3 || results[0].New != 3 {
		t.Fatalf("first run: %+v", results)
	}

	results, _ = c.CollectAll(ctx)
	if results[0].New != 0 || results[0].Items != 3 {
		t.Fatalf("second run should find no new articles: %+v", results)
	}
	if n, _ := db.CountArticles(ctx, conn); n != 3 {
		t.Fatalf("articles = %d, want 3", n)
	}

	// Stored URL is normalized (tracking parameter removed), and dates fall
	// back to the fetch time when missing or implausibly in the future.
	rows, err := conn.QueryContext(ctx, `SELECT url, published_at, source_id FROM articles ORDER BY url`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := []struct{ url, published string }{
		{srv.URL + "/a/1", "2026-01-05T10:30:00Z"},
		{srv.URL + "/a/2", "2026-06-01T12:00:00Z"},
		{srv.URL + "/a/3", "2026-06-01T12:00:00Z"},
	}
	i := 0
	for rows.Next() {
		var url, published string
		var sourceID int64
		rows.Scan(&url, &published, &sourceID)
		if url != want[i].url || published != want[i].published || sourceID != id {
			t.Errorf("row %d = %s %s %d, want %+v", i, url, published, sourceID, want[i])
		}
		i++
	}

	src, _ := db.GetSource(ctx, conn, id)
	if src.LastFetchedAt != "2026-06-01T12:00:00Z" || src.LastFetchError != "" {
		t.Errorf("fetch status = %q / %q", src.LastFetchedAt, src.LastFetchError)
	}
}

func TestFailingFeedsDoNotAffectOthers(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	srv := feedServer(t)
	broken := addSource(t, conn, "Broken", srv.URL+"/broken.xml", true)
	gone := addSource(t, conn, "Gone", srv.URL+"/gone.xml", true)
	unreachable := addSource(t, conn, "Unreachable", "http://127.0.0.1:1/feed.xml", true)
	good := addSource(t, conn, "Good", srv.URL+"/good.xml", true)
	addSource(t, conn, "Disabled", srv.URL+"/good.xml?disabled", false)

	results, err := newCollector(conn).CollectAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("disabled source should be skipped; got %d results", len(results))
	}

	byID := map[int64]Result{}
	for _, r := range results {
		byID[r.SourceID] = r
	}
	for _, id := range []int64{broken, gone, unreachable} {
		if byID[id].Err == nil {
			t.Errorf("source %d (%s) should have failed", id, byID[id].SourceName)
		}
		src, _ := db.GetSource(ctx, conn, id)
		if src.LastFetchError == "" {
			t.Errorf("source %d: error not recorded", id)
		}
	}
	if !strings.Contains(byID[gone].Err.Error(), "404") {
		t.Errorf("gone error = %v", byID[gone].Err)
	}
	if byID[good].Err != nil || byID[good].New != 3 {
		t.Errorf("good feed affected by failures: %+v", byID[good])
	}
}

type panickyFetcher struct{}

func (panickyFetcher) Fetch(context.Context, string) ([]feeds.Item, error) { panic("boom") }

func TestPanicInOneFeedIsContained(t *testing.T) {
	conn := openDB(t)
	id := addSource(t, conn, "Panics", "https://example.com/feed.xml", true)

	results, err := New(conn, panickyFetcher{}).CollectAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Err == nil || !strings.Contains(results[0].Err.Error(), "boom") {
		t.Fatalf("panic not converted to error: %+v", results[0])
	}
	if src, _ := db.GetSource(context.Background(), conn, id); src.LastFetchError == "" {
		t.Error("panic not recorded on source")
	}
}

func TestCollectSource(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	srv := feedServer(t)
	// Disabled sources can still be fetched individually from the admin.
	id := addSource(t, conn, "Good", srv.URL+"/good.xml", false)
	c := newCollector(conn)

	res, err := c.CollectSource(ctx, id)
	if err != nil || res.New != 3 {
		t.Fatalf("CollectSource = %+v, %v", res, err)
	}
	if _, err := c.CollectSource(ctx, 999); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown source err = %v", err)
	}
}

func TestPublishedAt(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	past := now.Add(-48 * time.Hour)
	if got := publishedAt(past, now); !got.Equal(past) {
		t.Errorf("past date changed: %v", got)
	}
	if got := publishedAt(time.Time{}, now); !got.Equal(now) {
		t.Errorf("zero date = %v", got)
	}
	if got := publishedAt(now.Add(30*time.Minute), now); !got.Equal(now.Add(30 * time.Minute)) {
		t.Errorf("small clock skew should be kept: %v", got)
	}
	if got := publishedAt(now.Add(48*time.Hour), now); !got.Equal(now) {
		t.Errorf("far future date = %v", got)
	}
}

// cancelWaitFetcher waits until its context is cancelled, like a slow feed
// interrupted by shutdown.
type cancelWaitFetcher struct{ started chan struct{} }

func (f cancelWaitFetcher) Fetch(ctx context.Context, _ string) ([]feeds.Item, error) {
	f.started <- struct{}{}
	<-ctx.Done()
	return nil, ctx.Err()
}

// Cancelling a collection (shutdown, or the admin leaving the page) must
// not overwrite each source's last fetch status with "context canceled",
// and sources still waiting their turn must not be started.
func TestCancelledCollectionKeepsSourceStatus(t *testing.T) {
	conn := openDB(t)
	ids := make([]int64, concurrency+3) // more sources than run at once
	for i := range ids {
		ids[i] = addSource(t, conn, "Slow", "https://example.com/feed"+string(rune('a'+i))+".xml", true)
	}

	f := cancelWaitFetcher{started: make(chan struct{}, len(ids))}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan []Result)
	go func() {
		results, _ := New(conn, f).CollectAll(ctx)
		done <- results
	}()
	for range concurrency {
		<-f.started
	}
	cancel()

	results := <-done
	if n := len(f.started); n != 0 {
		t.Errorf("%d queued sources were started after cancellation", n)
	}
	for _, r := range results {
		if !errors.Is(r.Err, context.Canceled) {
			t.Errorf("source %d: err = %v, want context.Canceled", r.SourceID, r.Err)
		}
	}
	for _, id := range ids {
		src, err := db.GetSource(context.Background(), conn, id)
		if err != nil {
			t.Fatal(err)
		}
		if src.LastFetchedAt != "" || src.LastFetchError != "" {
			t.Errorf("source %d status overwritten: fetched=%q error=%q", id, src.LastFetchedAt, src.LastFetchError)
		}
	}
}
