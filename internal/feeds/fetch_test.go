package feeds

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"newswire/internal/netguard"
)

const tinyFeed = `<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>Hello</title><link>/posts/hello</link><pubDate>Mon, 05 Jan 2026 10:30:00 GMT</pubDate></item>
</channel></rss>`

func testFetcher() *Fetcher {
	return NewFetcher(Options{AllowPrivateNetworks: true, Timeout: 2 * time.Second})
}

func TestFetchParsesAndResolvesAgainstFinalURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new/feed.xml", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/new/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != userAgent {
			t.Errorf("User-Agent = %q", ua)
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(tinyFeed))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	items, err := testFetcher().Fetch(context.Background(), srv.URL+"/old")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].URL != srv.URL+"/posts/hello" {
		t.Fatalf("items = %+v", items)
	}
}

func TestFetchErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/missing", http.NotFound)
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<!doctype html><html><body>Not a feed</body></html>"))
	})
	mux.HandleFunc("/huge", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<rss>" + strings.Repeat("x", 2048)))
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/ftp", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/feed", http.StatusFound)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	f := NewFetcher(Options{AllowPrivateNetworks: true, Timeout: 500 * time.Millisecond, MaxBytes: 1024})
	cases := map[string]string{
		"/missing": "unexpected HTTP status 404",
		"/html":    "not an RSS or Atom feed",
		"/huge":    "larger than 1024 bytes",
		"/loop":    "stopped after 5 redirects",
		"/ftp":     "unsupported scheme",
		"/slow":    "timed out",
	}
	for path, want := range cases {
		_, err := f.Fetch(context.Background(), srv.URL+path)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want containing %q", path, err, want)
		}
	}
}

func TestFetchBlocksPrivateAddressesByDefault(t *testing.T) {
	var hit atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Store(true)
		w.Write([]byte(tinyFeed))
	}))
	defer srv.Close()

	_, err := NewFetcher(Options{}).Fetch(context.Background(), srv.URL)
	if !errors.Is(err, netguard.ErrBlocked) {
		t.Fatalf("err = %v, want netguard.ErrBlocked", err)
	}
	if !strings.HasPrefix(err.Error(), "blocked:") {
		t.Errorf("error message should explain the block: %v", err)
	}
	if hit.Load() {
		t.Fatal("request reached the loopback server")
	}
}
