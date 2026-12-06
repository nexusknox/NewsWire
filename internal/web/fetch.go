package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"newswire/internal/collector"
	"newswire/internal/db"
)

// fetchTimeout bounds a manual fetch triggered from the admin interface.
const fetchTimeout = 2 * time.Minute

// fetchRow is one line of the fetch summary page.
type fetchRow struct {
	SourceID int64
	Name     string
	Items    int
	New      int
	Error    string
	Skipped  bool // another fetch of this source was already running
}

func (s *Server) handleFetchAll(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.fetchContext(w, r)
	defer cancel()

	results, err := s.collector.CollectAll(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.renderFetchSummary(w, results)
}

func (s *Server) handleSourceFetch(w http.ResponseWriter, r *http.Request) {
	id, ok := s.sourceID(w, r)
	if !ok {
		return
	}
	ctx, cancel := s.fetchContext(w, r)
	defer cancel()

	res, err := s.collector.CollectSource(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		s.handleNotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.renderFetchSummary(w, []collector.Result{res})
}

// fetchContext returns a context for a manual fetch and extends this
// response's write deadline, which the server otherwise sets to 15s. The
// context ends after fetchTimeout, when the admin leaves the page, or when
// the application shuts down.
func (s *Server) fetchContext(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(fetchTimeout + 15*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Printf("web: extend write deadline: %v", err)
	}
	ctx, cancel := context.WithTimeout(r.Context(), fetchTimeout)
	stop := context.AfterFunc(s.shutdown, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (s *Server) renderFetchSummary(w http.ResponseWriter, results []collector.Result) {
	rows := make([]fetchRow, 0, len(results))
	newTotal, failed, skipped := 0, 0, 0
	for _, res := range results {
		row := fetchRow{SourceID: res.SourceID, Name: res.SourceName, Items: res.Items, New: res.New}
		switch {
		case res.Skipped():
			row.Skipped = true
			skipped++
		case res.Err != nil:
			row.Error = res.Err.Error()
			failed++
		}
		newTotal += res.New
		rows = append(rows, row)
	}
	s.render(w, http.StatusOK, "admin_fetch.html", map[string]any{
		"Title":    "Fetch results",
		"Admin":    true,
		"Rows":     rows,
		"NewTotal": newTotal,
		"Failed":   failed,
		"Skipped":  skipped,
	})
}
