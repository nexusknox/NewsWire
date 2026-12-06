package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/static/css/style.css", "/missing", "/admin"} {
		resp, _ := get(t, ts.URL+path)
		h := resp.Header
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s: Content-Security-Policy = %q", path, csp)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing X-Content-Type-Options", path)
		}
		if h.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: missing X-Frame-Options", path)
		}
	}
}
