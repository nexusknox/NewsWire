package feeds

import "testing"

func TestNormalizeURL(t *testing.T) {
	base := mustURL("https://example.com/news/feed.xml")
	cases := []struct{ in, want string }{
		{"https://example.com/a", "https://example.com/a"},
		{"HTTPS://Example.COM/A", "https://example.com/A"}, // path case is significant
		{"https://example.com", "https://example.com/"},
		{"https://example.com:443/a", "https://example.com/a"},
		{"http://example.com:80/a", "http://example.com/a"},
		{"http://example.com:8080/a", "http://example.com:8080/a"},
		{"https://example.com./a", "https://example.com/a"},
		{"https://example.com/a#section", "https://example.com/a"},
		{"https://example.com/a?utm_source=rss&utm_medium=feed", "https://example.com/a"},
		{"https://example.com/a?id=5&utm_campaign=x&fbclid=abc", "https://example.com/a?id=5"},
		{"https://example.com/a?b=2&a=1", "https://example.com/a?b=2&a=1"}, // untouched when no tracking
		{"https://example.com/a?123", "https://example.com/a?123"},
		{"/story/1", "https://example.com/story/1"},
		{"story/2", "https://example.com/news/story/2"},
		{"//cdn.example.com/x.jpg", "https://cdn.example.com/x.jpg"},
		{"  https://example.com/space  ", "https://example.com/space"},
		{"https://[2001:DB8::1]:443/a", "https://[2001:db8::1]/a"},
	}
	for _, c := range cases {
		got, ok := NormalizeURL(c.in, base)
		if !ok || got != c.want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}

	bad := []string{
		"", "   ", "javascript:alert(1)", "data:text/html,hi", "mailto:a@example.com",
		"ftp://example.com/f", "https://user:pw@example.com/", "https:///nohost",
		"https://example.com/" + string(make([]byte, maxURLLen)),
	}
	for _, in := range bad {
		if got, ok := NormalizeURL(in, base); ok {
			t.Errorf("NormalizeURL(%q) = %q, want rejection", in, got)
		}
	}
}

func TestNormalizeURLMakesDuplicatesEqual(t *testing.T) {
	a, _ := NormalizeURL("https://Example.com:443/story?utm_source=twitter#top", nil)
	b, _ := NormalizeURL("https://example.com/story?utm_source=rss", nil)
	if a != b {
		t.Fatalf("%q != %q", a, b)
	}
}
