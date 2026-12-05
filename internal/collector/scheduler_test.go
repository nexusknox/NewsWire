package collector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"newswire/internal/db"
)

func TestSchedulerCollectsAutomatically(t *testing.T) {
	conn := openDB(t)
	srv := feedServer(t)
	addSource(t, conn, "Good", srv.URL+"/good.xml", true)
	addSource(t, conn, "Gone", srv.URL+"/gone.xml", true)

	s := NewScheduler(newCollector(conn), 20*time.Millisecond)
	s.firstRunDelay = 0

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { s.Run(ctx); close(stopped) }()

	// Articles from the working feed appear without any manual fetch,
	// even though the other feed fails.
	deadline := time.Now().Add(5 * time.Second)
	for {
		page, err := db.ListLatestArticles(context.Background(), conn, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduler did not store articles; have %d", len(page))
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler did not stop after cancellation")
	}
}

func TestSchedulerRunsDoNotOverlapAndStopPromptly(t *testing.T) {
	conn := openDB(t)

	var active, maxActive, requests atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for {
			m := maxActive.Load()
			if n <= m || maxActive.CompareAndSwap(m, n) {
				break
			}
		}
		select {
		case <-time.After(150 * time.Millisecond):
		case <-r.Context().Done():
		}
		w.Write([]byte(goodFeed))
	}))
	t.Cleanup(slow.Close)
	addSource(t, conn, "Slow", slow.URL+"/feed.xml", true)

	// The interval is much shorter than one fetch: runs must still be
	// sequential, so the single source is never fetched twice at once.
	s := NewScheduler(newCollector(conn), time.Millisecond)
	s.firstRunDelay = 0

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { s.Run(ctx); close(stopped) }()

	time.Sleep(500 * time.Millisecond)
	cancel()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not stop promptly during a fetch")
	}

	if requests.Load() < 2 {
		t.Fatalf("expected repeated collections, got %d requests", requests.Load())
	}
	if maxActive.Load() != 1 {
		t.Fatalf("feed fetched concurrently: max %d at once", maxActive.Load())
	}
}
