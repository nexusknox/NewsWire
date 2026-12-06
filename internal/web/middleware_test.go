package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The admin fetch handlers extend their write deadline through
// http.ResponseController. That only works if the logging middleware's
// wrapper exposes the underlying ResponseWriter; otherwise the server's
// 15s WriteTimeout cuts long "Fetch all" responses off.
func TestLogRequestsKeepsResponseControllerWorking(t *testing.T) {
	var gotErr error
	h := logRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotErr = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		w.WriteHeader(http.StatusNoContent)
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotErr != nil {
		t.Fatalf("SetWriteDeadline through logRequests: %v", gotErr)
	}
}
