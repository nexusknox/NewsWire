package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func protected(t *testing.T, admin AdminCredentials) http.Handler {
	t.Helper()
	s, err := New(nil, admin)
	if err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret area")) })
	return s.requireAdmin(ok)
}

func TestRequireAdmin(t *testing.T) {
	h := protected(t, AdminCredentials{User: "admin", Password: "hunter2"})

	cases := []struct {
		name       string
		user, pass string
		setAuth    bool
		want       int
	}{
		{"no credentials", "", "", false, http.StatusUnauthorized},
		{"wrong password", "admin", "nope", true, http.StatusUnauthorized},
		{"wrong user", "root", "hunter2", true, http.StatusUnauthorized},
		{"correct", "admin", "hunter2", true, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin", nil)
			if tc.setAuth {
				req.SetBasicAuth(tc.user, tc.pass)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusUnauthorized && !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Basic ") {
				t.Error("missing WWW-Authenticate challenge")
			}
			if tc.want == http.StatusOK && rec.Body.String() != "secret area" {
				t.Error("protected handler not reached")
			}
		})
	}
}

func TestRequireAdminDisabledWithoutPassword(t *testing.T) {
	h := protected(t, AdminCredentials{User: "admin"})

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.SetBasicAuth("admin", "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 when no admin password is configured", rec.Code)
	}
}
