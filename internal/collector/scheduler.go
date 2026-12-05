package collector

import (
	"context"
	"log"
	"time"
)

// maxRunTime bounds one scheduled collection. Each feed request already has
// its own HTTP timeout; this is a backstop so a stuck run cannot block the
// scheduler forever.
const maxRunTime = 10 * time.Minute

// Scheduler runs CollectAll in the background at a fixed interval.
type Scheduler struct {
	collector *Collector
	interval  time.Duration
	// firstRunDelay is how long after start the first collection runs.
	firstRunDelay time.Duration
}

// NewScheduler returns a scheduler that collects every interval. The first
// collection runs a few seconds after Run is called, so a freshly started
// server has new articles without waiting a whole interval.
func NewScheduler(c *Collector, interval time.Duration) *Scheduler {
	return &Scheduler{collector: c, interval: interval, firstRunDelay: 5 * time.Second}
}

// Run collects until ctx is cancelled, then returns once any collection in
// progress has stopped. Runs never overlap: the next run is scheduled one
// interval after the previous one finishes, however long it took.
//
// Collections happen in this goroutine (feeds are fetched concurrently by
// the collector), so HTTP handlers are never blocked by background fetching.
func (s *Scheduler) Run(ctx context.Context) {
	log.Printf("scheduler: collecting enabled sources every %s", s.interval)
	timer := time.NewTimer(s.firstRunDelay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("scheduler: stopped")
			return
		case <-timer.C:
		}

		s.runOnce(ctx)
		if ctx.Err() != nil {
			log.Println("scheduler: stopped")
			return
		}
		timer.Reset(s.interval)
	}
}

// runOnce performs one collection. Errors are logged; a panic is contained
// so the scheduler keeps running for the next interval.
func (s *Scheduler) runOnce(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("scheduler: collection panicked: %v", p)
		}
	}()

	runCtx, cancel := context.WithTimeout(ctx, maxRunTime)
	defer cancel()

	started := time.Now()
	if _, err := s.collector.CollectAll(runCtx); err != nil {
		log.Printf("scheduler: collection failed: %v", err)
		return
	}
	log.Printf("scheduler: collection finished in %s", time.Since(started).Round(time.Millisecond))
}
