package collector

import (
	"context"
	"testing"
	"time"

	"newswire/internal/feeds"
)

// blockingFetcher holds every fetch until release is closed, so tests can
// start a second collection while the first is still running.
type blockingFetcher struct {
	started chan struct{}
	release chan struct{}
}

func (f blockingFetcher) Fetch(ctx context.Context, _ string) ([]feeds.Item, error) {
	f.started <- struct{}{}
	select {
	case <-f.release:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestOverlappingCollectionsSkipBusySource(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	id := addSource(t, conn, "Slow", "https://example.com/feed.xml", true)

	f := blockingFetcher{started: make(chan struct{}, 1), release: make(chan struct{})}
	c := New(conn, f)

	done := make(chan Result, 1)
	go func() {
		res, _ := c.CollectSource(ctx, id)
		done <- res
	}()

	select {
	case <-f.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first fetch never started")
	}

	// A second collection while the first is running must skip the source.
	results, err := c.CollectAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Skipped() {
		t.Fatalf("expected busy source to be skipped, got %+v", results)
	}
	res, _ := c.CollectSource(ctx, id)
	if !res.Skipped() {
		t.Fatalf("expected manual fetch to be skipped, got %+v", res)
	}

	close(f.release)
	if res := <-done; res.Err != nil {
		t.Fatalf("first fetch: %v", res.Err)
	}

	// Once the first fetch is finished the source can be fetched again.
	f2 := blockingFetcher{started: make(chan struct{}, 1), release: make(chan struct{})}
	close(f2.release)
	c.fetcher = f2
	res, _ = c.CollectSource(ctx, id)
	if res.Err != nil {
		t.Fatalf("fetch after release: %v", res.Err)
	}
}
