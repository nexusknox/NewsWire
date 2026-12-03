package web

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"newswire/internal/db"
)

const testUser, testPass = "admin", "test-password"

// newAdminTestServer starts the full app against a temporary database.
func newAdminTestServer(t *testing.T) (*httptest.Server, *sql.DB) {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	s, err := New(conn, AdminCredentials{User: testUser, Password: testPass})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Routes())
	t.Cleanup(ts.Close)
	return ts, conn
}

// noRedirect returns a client that reports redirects instead of following them.
func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func adminDo(t *testing.T, method, target string, form url.Values) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.SetBasicAuth(testUser, testPass)
	resp, err := noRedirect().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func validForm() url.Values {
	return url.Values{
		"name":        {"Example News"},
		"website_url": {"https://example.com"},
		"feed_url":    {"https://example.com/rss"},
		"category_id": {"1"},
		"enabled":     {"on"},
	}
}

func TestAdminRequiresAuth(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	for _, path := range []string{"/admin", "/admin/sources", "/admin/sources/new", "/admin/sources/1/edit"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s without auth: status = %d, want 401", path, resp.StatusCode)
		}
	}
}

func TestAdminCreateAndListSource(t *testing.T) {
	ts, conn := newAdminTestServer(t)

	resp, _ := adminDo(t, http.MethodPost, ts.URL+"/admin/sources", validForm())
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/sources?msg=created" {
		t.Fatalf("create: status = %d, location = %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	sources, err := db.ListSources(context.Background(), conn)
	if err != nil || len(sources) != 1 || sources[0].Name != "Example News" || !sources[0].Enabled {
		t.Fatalf("source not persisted: %+v, %v", sources, err)
	}

	resp, body := adminDo(t, http.MethodGet, ts.URL+"/admin/sources?msg=created", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: status = %d", resp.StatusCode)
	}
	for _, want := range []string{"Example News", "https://example.com/rss", "Source added."} {
		if !strings.Contains(body, want) {
			t.Errorf("list page missing %q", want)
		}
	}
}

func TestAdminRejectsInvalidSource(t *testing.T) {
	ts, conn := newAdminTestServer(t)

	form := validForm()
	form.Set("feed_url", "javascript:alert(1)")
	form.Set("name", "")
	resp, body := adminDo(t, http.MethodPost, ts.URL+"/admin/sources", form)

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
	if !strings.Contains(body, "URL must start with http:// or https://.") || !strings.Contains(body, "Name is required.") {
		t.Error("validation messages not shown")
	}
	// Submitted values are redisplayed (escaped) so the admin can fix them.
	if !strings.Contains(body, `value="https://example.com"`) {
		t.Error("valid input was not preserved in the form")
	}
	if sources, _ := db.ListSources(context.Background(), conn); len(sources) != 0 {
		t.Fatalf("invalid source was saved: %+v", sources)
	}
}

func TestAdminRejectsDuplicateFeed(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	adminDo(t, http.MethodPost, ts.URL+"/admin/sources", validForm())

	resp, body := adminDo(t, http.MethodPost, ts.URL+"/admin/sources", validForm())
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
	if !strings.Contains(body, "already exists") {
		t.Error("duplicate feed message not shown")
	}
}

func TestAdminEditSource(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	ctx := context.Background()
	id, err := db.CreateSource(ctx, conn, db.Source{
		Name: "Old", WebsiteURL: "https://old.test", FeedURL: "https://old.test/rss", CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	editURL := ts.URL + "/admin/sources/" + itoa(id)

	resp, body := adminDo(t, http.MethodGet, editURL+"/edit", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `value="https://old.test/rss"`) {
		t.Fatalf("edit form: status = %d, prefilled = %v", resp.StatusCode, strings.Contains(body, "old.test/rss"))
	}

	form := validForm()
	form.Set("name", "New")
	form.Set("category_id", "2")
	form.Del("enabled") // unchecked checkbox
	resp, _ = adminDo(t, http.MethodPost, editURL, form)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("update: status = %d", resp.StatusCode)
	}

	got, err := db.GetSource(ctx, conn, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "New" || got.CategoryID != 2 || got.Enabled || got.FeedURL != "https://example.com/rss" {
		t.Fatalf("update not persisted: %+v", got)
	}
}

func TestAdminToggleAndDeleteSource(t *testing.T) {
	ts, conn := newAdminTestServer(t)
	ctx := context.Background()
	id, err := db.CreateSource(ctx, conn, db.Source{
		Name: "Toggle", WebsiteURL: "https://t.test", FeedURL: "https://t.test/rss", CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := ts.URL + "/admin/sources/" + itoa(id)

	for _, step := range []struct {
		value string
		want  bool
		msg   string
	}{
		{"false", false, "disabled"},
		{"false", false, "disabled"}, // repeating a submit is harmless
		{"true", true, "enabled"},
	} {
		resp, _ := adminDo(t, http.MethodPost, base+"/toggle", url.Values{"enabled": {step.value}})
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/sources?msg="+step.msg {
			t.Fatalf("toggle %s: status = %d, location = %q", step.value, resp.StatusCode, resp.Header.Get("Location"))
		}
		if got, _ := db.GetSource(ctx, conn, id); got.Enabled != step.want {
			t.Fatalf("after toggle %s: enabled = %v", step.value, got.Enabled)
		}
	}

	resp, body := adminDo(t, http.MethodGet, ts.URL+"/admin/sources", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `action="/admin/sources/`+itoa(id)+`/delete"`) {
		t.Fatal("list page missing delete form")
	}

	resp, _ = adminDo(t, http.MethodPost, base+"/delete", url.Values{})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete: status = %d", resp.StatusCode)
	}
	if _, err := db.GetSource(ctx, conn, id); err != db.ErrNotFound {
		t.Fatalf("source still exists after delete: %v", err)
	}

	resp, _ = adminDo(t, http.MethodPost, base+"/delete", url.Values{})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleting missing source: status = %d, want 404", resp.StatusCode)
	}
}

func TestAdminDeleteRequiresPost(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	resp, _ := adminDo(t, http.MethodGet, ts.URL+"/admin/sources/1/delete", nil)
	if resp.StatusCode == http.StatusSeeOther || resp.StatusCode == http.StatusOK {
		t.Fatalf("GET delete should not succeed, got %d", resp.StatusCode)
	}
}

func TestAdminUnknownSourceIs404(t *testing.T) {
	ts, _ := newAdminTestServer(t)
	for _, path := range []string{"/admin/sources/999/edit", "/admin/sources/abc/edit"} {
		if resp, _ := adminDo(t, http.MethodGet, ts.URL+path, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", path, resp.StatusCode)
		}
	}
	if resp, _ := adminDo(t, http.MethodPost, ts.URL+"/admin/sources/999", validForm()); resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST update of missing source: status = %d, want 404", resp.StatusCode)
	}
}

func TestAdminRejectsCrossOriginPost(t *testing.T) {
	ts, conn := newAdminTestServer(t)

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/admin/sources", strings.NewReader(validForm().Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site") // what a browser sends for a form posted from another site
	req.SetBasicAuth(testUser, testPass)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if sources, _ := db.ListSources(context.Background(), conn); len(sources) != 0 {
		t.Fatal("cross-origin request created a source")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
