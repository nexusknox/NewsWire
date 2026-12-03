package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

// AdminCredentials are the HTTP basic auth credentials for /admin.
// An empty Password disables the admin interface entirely.
type AdminCredentials struct {
	User     string
	Password string
}

// requireAdmin wraps next with HTTP basic authentication.
func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.admin.Password == "" {
			s.renderError(w, http.StatusServiceUnavailable,
				"The admin interface is disabled. Set NEWSWIRE_ADMIN_PASSWORD to enable it.")
			return
		}

		user, pass, ok := r.BasicAuth()
		if !ok || !s.admin.matches(user, pass) {
			w.Header().Set("WWW-Authenticate", `Basic realm="NewsWire Admin", charset="UTF-8"`)
			s.renderError(w, http.StatusUnauthorized, "Valid admin credentials are required.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// matches compares credentials in constant time. Hashing first makes the
// comparison independent of the inputs' lengths as well as their contents.
func (c AdminCredentials) matches(user, pass string) bool {
	gotUser, wantUser := sha256.Sum256([]byte(user)), sha256.Sum256([]byte(c.User))
	gotPass, wantPass := sha256.Sum256([]byte(pass)), sha256.Sum256([]byte(c.Password))
	userOK := subtle.ConstantTimeCompare(gotUser[:], wantUser[:])
	passOK := subtle.ConstantTimeCompare(gotPass[:], wantPass[:])
	return userOK&passOK == 1
}
