package web

import (
	"strings"
	"testing"

	"newswire/internal/db"
)

func TestValidateURL(t *testing.T) {
	valid := map[string]string{
		"https://example.com/feed.xml":     "https://example.com/feed.xml",
		"  http://Example.COM/rss  ":       "http://example.com/rss",
		"HTTPS://news.example.org/a#frag":  "https://news.example.org/a",
		"https://93.184.216.34/rss":        "https://93.184.216.34/rss",
		"https://example.com:8443/rss?x=1": "https://example.com:8443/rss?x=1",
	}
	for in, want := range valid {
		got, err := validateURL(in)
		if err != nil {
			t.Errorf("validateURL(%q) unexpected error: %v", in, err)
		} else if got != want {
			t.Errorf("validateURL(%q) = %q, want %q", in, got, want)
		}
	}

	invalid := []string{
		"",
		"example.com/rss",
		"ftp://example.com/rss",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"https://",
		"https://user:pass@example.com/rss",
		"http://localhost/rss",
		"http://app.localhost/rss",
		"http://127.0.0.1/rss",
		"http://10.0.0.5/rss",
		"http://192.168.1.1/rss",
		"http://172.16.0.1/rss",
		"http://169.254.169.254/latest/meta-data",
		"http://100.64.0.1/rss",
		"http://0.0.0.0/rss",
		"http://[::1]/rss",
		"http://[::ffff:127.0.0.1]/rss",
		"http://[fe80::1]/rss",
		"https://example.com/" + strings.Repeat("a", maxURLLen),
		"http://exa mple.com/rss",
	}
	for _, in := range invalid {
		if got, err := validateURL(in); err == nil {
			t.Errorf("validateURL(%q) = %q, want error", in, got)
		}
	}
}

func TestSourceFormValidate(t *testing.T) {
	cats := []db.Category{{ID: 1, Name: "Technology"}, {ID: 2, Name: "Science"}}

	src, errs := sourceForm{
		Name: "  Example  ", WebsiteURL: "https://example.com", FeedURL: "https://example.com/rss",
		CategoryID: "2", Enabled: true,
	}.validate(cats)
	if errs != nil {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if src.Name != "Example" || src.CategoryID != 2 || !src.Enabled {
		t.Fatalf("unexpected source: %+v", src)
	}

	_, errs = sourceForm{
		Name: strings.Repeat("x", maxNameLen+1), WebsiteURL: "nope", FeedURL: "http://127.0.0.1/rss", CategoryID: "99",
	}.validate(cats)
	for _, field := range []string{"Name", "WebsiteURL", "FeedURL", "CategoryID"} {
		if errs[field] == "" {
			t.Errorf("expected error for %s, got %v", field, errs)
		}
	}

	_, errs = sourceForm{WebsiteURL: "https://a.test", FeedURL: "https://a.test/rss", CategoryID: "1"}.validate(cats)
	if errs["Name"] == "" {
		t.Error("expected error for empty name")
	}
}
