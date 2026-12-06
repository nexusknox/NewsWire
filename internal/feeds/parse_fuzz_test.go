package feeds

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzParse feeds arbitrary bytes to the parser. Feed content is untrusted,
// so whatever it receives, Parse must not panic and every item it returns
// must be safe to store: a non-empty title, bounded text and a normalized
// http(s) link. `go test` runs the seed corpus; run
// `go test -fuzz=FuzzParse ./internal/feeds` to explore further.
func FuzzParse(f *testing.F) {
	seeds, _ := filepath.Glob(filepath.Join("testdata", "*.xml"))
	for _, p := range seeds {
		data, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`<rss><channel><item><title>x</title><link>javascript:alert(1)</link></item></channel></rss>`))
	f.Add([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><title type="html">&lt;b&gt;x</title><link href="/a"/></entry></feed>`))
	f.Add([]byte("<rss><channel><item><title>\xff\xfe</title><link>http://e.com/\xff</link></item></channel></rss>"))

	base, _ := url.Parse("https://example.com/feed.xml")
	f.Fuzz(func(t *testing.T, data []byte) {
		items, err := Parse(data, base)
		if err != nil {
			return
		}
		if len(items) > maxItems {
			t.Fatalf("%d items, more than maxItems", len(items))
		}
		for _, it := range items {
			if it.Title == "" || !utf8.ValidString(it.Title) || utf8.RuneCountInString(it.Title) > maxTitleRunes {
				t.Fatalf("bad title %q", it.Title)
			}
			if !utf8.ValidString(it.Description) || utf8.RuneCountInString(it.Description) > maxDescRunes {
				t.Fatalf("bad description %q", it.Description)
			}
			if it.URL == "" {
				t.Fatal("item without a link")
			}
			for _, link := range []string{it.URL, it.ImageURL} {
				if link == "" {
					continue // only the image is optional
				}
				if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
					t.Fatalf("link is not http(s): %q", link)
				}
				if again, ok := NormalizeURL(link, nil); !ok || again != link {
					t.Fatalf("link not normalized: %q -> %q (ok=%v)", link, again, ok)
				}
			}
		}
	})
}
