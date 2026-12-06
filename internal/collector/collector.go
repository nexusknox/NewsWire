// Package collector fetches registered feeds and stores their articles.
package collector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"newswire/internal/db"
	"newswire/internal/feeds"
)

// concurrency is how many feeds are fetched at once during a collection.
const concurrency = 4

// maxFutureSkew is how far in the future a publication date may be before
// it is treated as bogus. Feeds with wrong clocks or time zones would
// otherwise pin their articles to the top of the newest-first feed.
const maxFutureSkew = time.Hour

// ErrInProgress is reported for a source that is already being fetched by
// another collection (for example the background scheduler and an admin's
// manual fetch at the same time). The source is skipped, not fetched twice.
var ErrInProgress = errors.New("already being fetched")

// Fetcher downloads and parses one feed. *feeds.Fetcher implements it.
type Fetcher interface {
	Fetch(ctx context.Context, feedURL string) ([]feeds.Item, error)
}

// Result summarizes collecting one source.
type Result struct {
	SourceID   int64
	SourceName string
	Items      int   // entries parsed from the feed
	New        int   // articles not seen before
	Err        error // nil on success; ErrInProgress when skipped
}

// Skipped reports whether the source was not fetched because another
// collection was already fetching it.
func (r Result) Skipped() bool { return errors.Is(r.Err, ErrInProgress) }

// Collector fetches feeds and stores new articles.
//
// A Collector is safe for concurrent use. It tracks which sources are being
// fetched so that overlapping collections never fetch the same source twice
// at once.
type Collector struct {
	db      *sql.DB
	fetcher Fetcher
	now     func() time.Time

	mu       sync.Mutex
	inFlight map[int64]struct{} // source IDs currently being fetched
}

// New returns a Collector that stores articles in conn.
func New(conn *sql.DB, fetcher Fetcher) *Collector {
	return &Collector{db: conn, fetcher: fetcher, now: time.Now, inFlight: make(map[int64]struct{})}
}

// claim marks a source as being fetched. It returns false if another
// collection already holds it.
func (c *Collector) claim(id int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, busy := c.inFlight[id]; busy {
		return false
	}
	c.inFlight[id] = struct{}{}
	return true
}

func (c *Collector) release(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.inFlight, id)
}

// CollectAll fetches every enabled source. A failing feed is recorded in
// its Result and never stops the others. The returned error is only for
// problems that prevent collection from starting at all.
func (c *Collector) CollectAll(ctx context.Context) ([]Result, error) {
	sources, err := db.ListEnabledSources(ctx, c.db)
	if err != nil {
		return nil, err
	}

	results := make([]Result, len(sources))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = c.collect(ctx, src) // each goroutine writes only its own slot
		}()
	}
	wg.Wait()

	newTotal, failed, skipped := 0, 0, 0
	for _, r := range results {
		newTotal += r.New
		switch {
		case r.Skipped():
			skipped++
		case r.Err != nil:
			failed++
		}
	}
	log.Printf("collector: fetched %d sources: %d new articles, %d failed, %d skipped (already in progress)",
		len(results)-skipped, newTotal, failed, skipped)
	return results, nil
}

// CollectSource fetches a single source by ID, whether or not it is
// enabled. It returns db.ErrNotFound for unknown IDs.
func (c *Collector) CollectSource(ctx context.Context, id int64) (Result, error) {
	src, err := db.GetSource(ctx, c.db, id)
	if err != nil {
		return Result{}, err
	}
	return c.collect(ctx, src), nil
}

func (c *Collector) collect(ctx context.Context, src db.Source) (res Result) {
	res = Result{SourceID: src.ID, SourceName: src.Name}
	// A collection cancelled while this source was still queued (server
	// shutting down, admin closed the page) never starts it, and doesn't
	// touch the source's last-fetch status.
	if err := ctx.Err(); err != nil {
		res.Err = err
		return res
	}
	if !c.claim(src.ID) {
		res.Err = ErrInProgress
		log.Printf("collector: source %d (%s): skipped, already being fetched", src.ID, src.Name)
		return res
	}
	defer c.release(src.ID)

	fetchedAt := c.now()

	// Feed content is untrusted; a parser bug triggered by one feed must
	// not take down the whole collection run or the server.
	defer func() {
		if p := recover(); p != nil {
			res.Err = fmt.Errorf("internal error while processing feed: %v", p)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			// Interrupted, not a problem with the feed: keep the previous
			// status instead of saving "context canceled" as its error.
			log.Printf("collector: source %d (%s): interrupted: %v", src.ID, src.Name, res.Err)
			return
		}
		c.record(src, fetchedAt, res)
	}()

	items, err := c.fetcher.Fetch(ctx, src.FeedURL)
	if err != nil {
		res.Err = err
		return res
	}
	res.Items = len(items)

	articles := make([]db.Article, 0, len(items))
	for _, it := range items {
		articles = append(articles, db.Article{
			SourceID:    src.ID,
			Title:       it.Title,
			Description: it.Description,
			URL:         it.URL,
			ImageURL:    it.ImageURL,
			PublishedAt: publishedAt(it.PublishedAt, fetchedAt),
		})
	}

	res.New, res.Err = db.InsertArticles(ctx, c.db, articles)
	return res
}

// record logs the outcome and stores it on the source. It uses a fresh
// context so the status is saved even if the request context has expired.
func (c *Collector) record(src db.Source, fetchedAt time.Time, res Result) {
	errMsg := ""
	if res.Err != nil {
		errMsg = res.Err.Error()
		log.Printf("collector: source %d (%s): %v", src.ID, src.Name, res.Err)
	} else {
		log.Printf("collector: source %d (%s): %d items, %d new", src.ID, src.Name, res.Items, res.New)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.RecordFetch(ctx, c.db, src.ID, fetchedAt, errMsg); err != nil {
		log.Printf("collector: %v", err)
	}
}

// publishedAt falls back to the fetch time when a feed gives no date or a
// date implausibly far in the future.
func publishedAt(t, fetchedAt time.Time) time.Time {
	if t.IsZero() || t.After(fetchedAt.Add(maxFutureSkew)) {
		return fetchedAt
	}
	return t
}
