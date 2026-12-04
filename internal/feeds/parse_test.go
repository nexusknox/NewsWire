package feeds

import (
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func byURL(items []Item) map[string]Item {
	m := make(map[string]Item, len(items))
	for _, it := range items {
		m[it.URL] = it
	}
	return m
}

func TestParseRSS2(t *testing.T) {
	items, err := Parse(mustRead(t, "rss2.xml"), mustURL("https://news.example.com/rss"))
	if err != nil {
		t.Fatal(err)
	}
	// 7 items in the fixture; the javascript: link and the non-permalink
	// GUID item have no usable URL and are skipped.
	if len(items) != 5 {
		for _, it := range items {
			t.Logf("item: %+v", it)
		}
		t.Fatalf("got %d items, want 5", len(items))
	}
	m := byURL(items)

	first, ok := m["https://news.example.com/2026/01/first?id=7"]
	if !ok {
		t.Fatalf("first item missing or not normalized; got URLs %v", keys(m))
	}
	if first.Title != "First & foremost" {
		t.Errorf("title = %q", first.Title)
	}
	if first.Description != "Hello world — read more." {
		t.Errorf("description = %q (HTML, script and entities should be stripped)", first.Description)
	}
	if want := time.Date(2026, 1, 5, 7, 30, 0, 0, time.UTC); !first.PublishedAt.Equal(want) {
		t.Errorf("published = %v, want %v", first.PublishedAt, want)
	}
	if first.ImageURL != "https://cdn.example.com/first.jpg" {
		t.Errorf("image = %q (from enclosure)", first.ImageURL)
	}

	second := m["https://news.example.com/2026/01/second"]
	if second.ImageURL != "https://cdn.example.com/second-thumb.png" {
		t.Errorf("relative link or media:thumbnail not handled: %+v", second)
	}
	if want := time.Date(2026, 1, 6, 9, 0, 0, 0, time.UTC); !second.PublishedAt.Equal(want) {
		t.Errorf("GMT date = %v", second.PublishedAt)
	}

	third := m["https://news.example.com/2026/01/third"]
	if third.ImageURL != "https://cdn.example.com/third.gif" {
		t.Errorf("image from description = %q", third.ImageURL)
	}
	// "&amp;amp;" is XML-escaped HTML for "&amp;", which is HTML for "&".
	if third.Description != "Escaped HTML & entities" {
		t.Errorf("description = %q", third.Description)
	}
	if want := time.Date(2026, 1, 7, 8, 15, 0, 0, time.UTC); !third.PublishedAt.Equal(want) {
		t.Errorf("dc:date = %v", third.PublishedAt)
	}

	fourth := m["https://news.example.com/2026/01/fourth"]
	if fourth.ImageURL != "https://cdn.example.com/fourth.webp" {
		t.Errorf("guid permalink / media:content not handled: %+v", fourth)
	}

	untitled := m["https://news.example.com/2026/01/untitled"]
	if !strings.HasPrefix(untitled.Title, "Only a description") {
		t.Errorf("missing title should fall back to description, got %q", untitled.Title)
	}
	if !untitled.PublishedAt.IsZero() {
		t.Errorf("unparseable date should be zero, got %v", untitled.PublishedAt)
	}
}

func TestParseAtom(t *testing.T) {
	items, err := Parse(mustRead(t, "atom.xml"), mustURL("https://blog.example.org/feed.atom"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("got %d items, want 3: %+v", len(items), items)
	}
	m := byURL(items)

	one := m["https://blog.example.org/posts/one"]
	if one.Title != "Atom entry one" {
		t.Errorf("html title = %q", one.Title)
	}
	if one.Description != "Short summary of entry one." {
		t.Errorf("summary = %q", one.Description)
	}
	if one.ImageURL != "https://blog.example.org/img/one.png" {
		t.Errorf("enclosure link image = %q", one.ImageURL)
	}
	if want := time.Date(2026, 2, 1, 7, 0, 0, 0, time.UTC); !one.PublishedAt.Equal(want) {
		t.Errorf("published (preferred over updated) = %v", one.PublishedAt)
	}

	two := m["https://blog.example.org/posts/two"]
	if two.Description != "Rich content" {
		t.Errorf("xhtml content = %q", two.Description)
	}
	if two.ImageURL != "https://blog.example.org/img/two-thumb.jpg" {
		t.Errorf("thumbnail should win over inline img: %q", two.ImageURL)
	}

	if _, ok := m["https://blog.example.org/posts/three"]; !ok {
		t.Errorf("entry with URL id missing; got %v", keys(m))
	}
}

func TestParseRSS1Latin1(t *testing.T) {
	items, err := Parse(mustRead(t, "rss1.xml"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if items[0].Title != "Café news" {
		t.Errorf("ISO-8859-1 title = %q", items[0].Title)
	}
	if want := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC); !items[0].PublishedAt.Equal(want) {
		t.Errorf("date = %v", items[0].PublishedAt)
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	cases := map[string]string{
		"empty":       "",
		"not xml":     "this is not xml at all",
		"html page":   "<!doctype html><html><body>Not a feed</body></html>",
		"other xml":   `<?xml version="1.0"?><config><a>1</a></config>`,
		"truncated":   `<rss version="2.0"><channel><item><title>Cut off`,
		"bad charset": `<?xml version="1.0" encoding="EBCDIC"?><rss/>`,
	}
	for name, input := range cases {
		if items, err := Parse([]byte(input), nil); err == nil {
			t.Errorf("%s: expected error, got %d items", name, len(items))
		}
	}
}

func TestParseToleratesSloppyFeeds(t *testing.T) {
	// HTML entities that aren't defined in XML (&nbsp;) and a bare ampersand
	// would make a strict XML parser reject the whole feed.
	feed := `<rss version="2.0"><channel><item>
		<title>Tom&nbsp;&amp;&nbsp;Jerry & friends</title>
		<link>https://example.com/a</link>
	</item></channel></rss>`
	items, err := Parse([]byte(feed), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "Tom & Jerry & friends" {
		t.Fatalf("got %+v", items)
	}
}

func TestParseCapsItemsAndLengths(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<rss version="2.0"><channel>`)
	for i := 0; i < maxItems+50; i++ {
		b.WriteString(`<item><title>` + strings.Repeat("t", 1000) + `</title><link>https://example.com/` +
			strings.Repeat("x", i%7) + itoa(i) + `</link><description>` + strings.Repeat("d ", 2000) + `</description></item>`)
	}
	b.WriteString(`</channel></rss>`)

	items, err := Parse([]byte(b.String()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != maxItems {
		t.Fatalf("got %d items, want cap of %d", len(items), maxItems)
	}
	for _, it := range items[:3] {
		if n := len([]rune(it.Title)); n > maxTitleRunes {
			t.Errorf("title has %d runes, cap is %d", n, maxTitleRunes)
		}
		if n := len([]rune(it.Description)); n > maxDescRunes {
			t.Errorf("description has %d runes, cap is %d", n, maxDescRunes)
		}
	}
}

func TestParseDate(t *testing.T) {
	want := time.Date(2026, 1, 5, 7, 30, 0, 0, time.UTC)
	ok := []string{
		"Mon, 05 Jan 2026 10:30:00 +0300",
		"Mon, 5 Jan 2026 07:30:00 GMT",
		"Mon, 05 Jan 2026 07:30:00 UT",
		"Mon, 05 Jan 2026 07:30 +0000",
		"05 Jan 2026 07:30:00 +0000",
		"Fri, 05 Jan 2026 07:30:00 +0000", // wrong weekday
		"2026-01-05T07:30:00Z",
		"2026-01-05T10:30:00+03:00",
		"2026-01-05T07:30:00.000Z",
		"2026-01-05 07:30:00",
		"  Mon,  05 Jan 2026   07:30:00 +0000 ",
	}
	for _, s := range ok {
		got, parsed := parseDate(s)
		if !parsed || !got.Equal(want) {
			t.Errorf("parseDate(%q) = %v, %v; want %v", s, got, parsed, want)
		}
	}
	if got, parsed := parseDate("2026-01-05"); !parsed || !got.Equal(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date-only = %v, %v", got, parsed)
	}
	for _, s := range []string{"", "yesterday", "13/13/2026", "Mon, 32 Jan 2026 00:00:00 GMT"} {
		if _, parsed := parseDate(s); parsed {
			t.Errorf("parseDate(%q) should fail", s)
		}
	}
}

func keys(m map[string]Item) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func itoa(i int) string { return strconv.Itoa(i) }
