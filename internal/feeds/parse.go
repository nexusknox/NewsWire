// Package feeds fetches and parses RSS and Atom feeds.
//
// Everything in a feed is untrusted: it is decoded leniently, HTML is
// reduced to plain text, lengths are capped, and only http(s) URLs are
// kept. The results are still escaped again when rendered by html/template.
package feeds

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxItems          = 200
	maxTitleRunes     = 300
	maxDescRunes      = 500
	nsAtom            = "http://www.w3.org/2005/Atom"
	nsRSS1            = "http://purl.org/rss/1.0/"
	nsMedia           = "http://search.yahoo.com/mrss/"
	nsContent         = "http://purl.org/rss/1.0/modules/content/"
	nsDublinCore      = "http://purl.org/dc/elements/1.1/"
	untitledPlacehold = "(untitled)"
)

// ErrUnknownFormat is returned for XML that is not RSS, RDF or Atom.
var ErrUnknownFormat = errors.New("not an RSS or Atom feed")

// Item is one parsed feed entry. PublishedAt is zero when the feed gave no
// usable date.
type Item struct {
	Title       string
	Description string
	URL         string // normalized absolute http(s) URL
	ImageURL    string // normalized absolute http(s) URL, or ""
	PublishedAt time.Time
}

// node captures an element's name, text, raw inner XML and the attributes
// feeds commonly use. Decoding repeated elements into []node lets the
// parser pick the one in the right namespace (e.g. <link> vs <atom:link>).
type node struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
	Inner   string `xml:",innerxml"`
	Href    string `xml:"href,attr"`
	Rel     string `xml:"rel,attr"`
	Type    string `xml:"type,attr"`
	URL     string `xml:"url,attr"`
	Medium  string `xml:"medium,attr"`
	// IsPermaLink is only meaningful on RSS <guid>.
	IsPermaLink string `xml:"isPermaLink,attr"`
}

type mediaGroup struct {
	Content   []node `xml:"http://search.yahoo.com/mrss/ content"`
	Thumbnail []node `xml:"http://search.yahoo.com/mrss/ thumbnail"`
}

// entry covers RSS 2.0 <item>, RSS 1.0 <item> and Atom <entry>.
type entry struct {
	Title       []node     `xml:"title"`
	Link        []node     `xml:"link"`
	GUID        []node     `xml:"guid"`
	ID          []node     `xml:"id"`
	Description []node     `xml:"description"`
	Summary     []node     `xml:"summary"`
	Content     []node     `xml:"content"`
	Encoded     []node     `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	PubDate     []node     `xml:"pubDate"`
	Published   []node     `xml:"published"`
	Updated     []node     `xml:"updated"`
	DCDate      []node     `xml:"http://purl.org/dc/elements/1.1/ date"`
	Enclosure   []node     `xml:"enclosure"`
	Thumbnail   []node     `xml:"http://search.yahoo.com/mrss/ thumbnail"`
	MediaGroup  mediaGroup `xml:"http://search.yahoo.com/mrss/ group"`
}

type rssDoc struct {
	Items []entry `xml:"channel>item"`
}

type rdfDoc struct {
	Items []entry `xml:"item"`
}

type atomDoc struct {
	Entries []entry `xml:"entry"`
}

// Parse reads an RSS 2.0, RSS 1.0 (RDF) or Atom document. Relative links
// are resolved against base. Entries without a usable link are skipped.
func Parse(data []byte, base *url.URL) ([]Item, error) {
	root, err := rootElement(data)
	if err != nil {
		return nil, err
	}

	var entries []entry
	var ns string
	switch {
	case root.Local == "rss":
		var doc rssDoc
		err = decode(data, &doc)
		entries, ns = doc.Items, ""
	case root.Local == "RDF":
		var doc rdfDoc
		err = decode(data, &doc)
		entries, ns = doc.Items, nsRSS1
	case root.Local == "feed" && root.Space == nsAtom:
		var doc atomDoc
		err = decode(data, &doc)
		entries, ns = doc.Entries, nsAtom
	default:
		return nil, ErrUnknownFormat
	}
	if err != nil {
		return nil, fmt.Errorf("parse feed: %w", err)
	}

	if len(entries) > maxItems {
		entries = entries[:maxItems]
	}
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		if item, ok := e.toItem(ns, base); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func newDecoder(data []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(data))
	// Real-world feeds are often sloppy: allow HTML entities like &nbsp;
	// and bare ampersands instead of rejecting the whole feed. AutoClose is
	// deliberately not set: xml.HTMLAutoClose treats <link> as an empty
	// element, which would discard every RSS item's link text.
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charsetReader
	return d
}

func decode(data []byte, v any) error {
	return newDecoder(data).Decode(v)
}

// rootElement returns the name of the document's first element.
func rootElement(data []byte) (xml.Name, error) {
	d := newDecoder(data)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return xml.Name{}, ErrUnknownFormat
		}
		if err != nil {
			return xml.Name{}, fmt.Errorf("parse feed: %w", err)
		}
		if start, ok := tok.(xml.StartElement); ok {
			return start.Name, nil
		}
	}
}

func (e entry) toItem(ns string, base *url.URL) (Item, bool) {
	link := e.link(ns, base)
	if link == "" {
		return Item{}, false
	}

	descHTML := firstText(e.Description, ns)
	if ns == nsAtom {
		descHTML = atomText(e.Summary)
		if descHTML == "" {
			descHTML = atomText(e.Content)
		}
	}
	if descHTML == "" {
		descHTML = firstText(e.Encoded, nsContent)
	}

	title := truncate(plainText(firstText(e.Title, ns)), maxTitleRunes)
	if ns == nsAtom {
		title = truncate(plainText(atomText(e.Title)), maxTitleRunes)
	}
	desc := truncate(plainText(descHTML), maxDescRunes)
	if title == "" {
		title = truncate(desc, 120)
	}
	if title == "" {
		title = untitledPlacehold
	}

	return Item{
		Title:       title,
		Description: desc,
		URL:         link,
		ImageURL:    e.image(base, descHTML, firstText(e.Encoded, nsContent)),
		PublishedAt: e.published(ns),
	}, true
}

func (e entry) link(ns string, base *url.URL) string {
	if ns == nsAtom {
		// Prefer rel="alternate" (or no rel), which points at the article.
		for _, l := range e.Link {
			if l.XMLName.Space == nsAtom && (l.Rel == "" || l.Rel == "alternate") {
				if u, ok := NormalizeURL(l.Href, base); ok {
					return u
				}
			}
		}
		if u, ok := NormalizeURL(firstText(e.ID, nsAtom), base); ok {
			return u
		}
		return ""
	}
	if u, ok := NormalizeURL(firstText(e.Link, ns), base); ok {
		return u
	}
	// RSS allows a permalink GUID instead of <link>.
	for _, g := range e.GUID {
		if g.XMLName.Space == ns && !strings.EqualFold(strings.TrimSpace(g.IsPermaLink), "false") {
			if u, ok := NormalizeURL(g.Text, base); ok {
				return u
			}
		}
	}
	return ""
}

func (e entry) published(ns string) time.Time {
	candidates := []string{firstText(e.PubDate, ns), firstText(e.DCDate, nsDublinCore)}
	if ns == nsAtom {
		candidates = []string{firstText(e.Published, nsAtom), firstText(e.Updated, nsAtom), firstText(e.DCDate, nsDublinCore)}
	}
	for _, c := range candidates {
		if t, ok := parseDate(c); ok {
			return t
		}
	}
	return time.Time{}
}

// image picks the first usable image: an image enclosure, Media RSS
// content/thumbnail, an Atom enclosure link, then the first <img> in the
// description or content HTML.
func (e entry) image(base *url.URL, htmlSources ...string) string {
	try := func(raw string) string {
		u, _ := NormalizeURL(raw, base)
		return u
	}
	for _, enc := range e.Enclosure {
		if strings.HasPrefix(strings.ToLower(enc.Type), "image/") {
			if u := try(enc.URL); u != "" {
				return u
			}
		}
	}
	// Item-level <media:content> lands in e.Content alongside Atom <content>.
	var media []node
	for _, c := range e.Content {
		if c.XMLName.Space == nsMedia {
			media = append(media, c)
		}
	}
	media = append(media, e.MediaGroup.Content...)
	media = append(media, e.Thumbnail...)
	media = append(media, e.MediaGroup.Thumbnail...)
	for _, m := range media {
		if m.XMLName.Local == "thumbnail" || m.Medium == "image" || strings.HasPrefix(strings.ToLower(m.Type), "image/") {
			if u := try(m.URL); u != "" {
				return u
			}
		}
	}
	for _, l := range e.Link {
		if l.Rel == "enclosure" && strings.HasPrefix(strings.ToLower(l.Type), "image/") {
			if u := try(l.Href); u != "" {
				return u
			}
		}
	}
	for _, h := range htmlSources {
		if m := imgSrcRe.FindStringSubmatch(h); m != nil {
			if u := try(html.UnescapeString(m[1])); u != "" {
				return u
			}
		}
	}
	return ""
}

// firstText returns the first non-empty text of an element in namespace ns.
func firstText(nodes []node, ns string) string {
	for _, n := range nodes {
		if n.XMLName.Space == ns {
			if s := strings.TrimSpace(n.Text); s != "" {
				return s
			}
		}
	}
	return ""
}

// atomText returns an Atom text construct as HTML-ish text. For
// type="xhtml" the content is markup, so the raw inner XML is used.
func atomText(nodes []node) string {
	for _, n := range nodes {
		if n.XMLName.Space != nsAtom {
			continue
		}
		if n.Type == "xhtml" {
			return strings.TrimSpace(n.Inner)
		}
		if s := strings.TrimSpace(n.Text); s != "" {
			return s
		}
	}
	return ""
}

var (
	scriptRe = regexp.MustCompile(`(?is)<script\b.*?</script\s*>`)
	styleRe  = regexp.MustCompile(`(?is)<style\b.*?</style\s*>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	imgSrcRe = regexp.MustCompile(`(?is)<img\b[^>]*?\bsrc\s*=\s*["']([^"']+)["']`)
)

// plainText strips HTML (including script/style contents), decodes
// entities and collapses whitespace.
func plainText(s string) string {
	s = scriptRe.ReplaceAllString(s, " ")
	s = styleRe.ReplaceAllString(s, " ")
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	// strings.Fields splits on all Unicode spaces, including the no-break
	// space that &nbsp; decodes to (regexp \s only matches ASCII spaces).
	return strings.Join(strings.Fields(s), " ")
}

func truncate(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}
