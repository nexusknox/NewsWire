package feeds

import (
	"strings"
	"time"
)

// dateLayouts covers RFC 822/1123 dates used by RSS, RFC 3339 used by Atom,
// and common deviations seen in real feeds (single-digit days, missing
// seconds, missing weekday, numeric or named zones).
var dateLayouts = []string{
	time.RFC1123Z,
	time.RFC1123,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04 -0700",
	"Mon, 2 Jan 2006 15:04 -0700",
	"Mon, 02 Jan 2006 15:04 MST",
	"Mon, 2 Jan 2006 15:04 MST",
	"02 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 -0700",
	"02 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 MST",
	time.RFC822Z,
	time.RFC822,
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05Z0700",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05 -0700",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// parseDate parses a feed date. Dates without a zone are taken as UTC.
func parseDate(s string) (time.Time, bool) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return time.Time{}, false
	}
	// "UT" and "Z" are valid RFC 822 zones that Go's MST layout rejects.
	if rest, ok := strings.CutSuffix(s, " UT"); ok {
		s = rest + " +0000"
	} else if rest, ok := strings.CutSuffix(s, " Z"); ok {
		s = rest + " +0000"
	}

	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	// Weekday names are sometimes wrong or misspelled; retry without one.
	if _, rest, ok := strings.Cut(s, ", "); ok && len(rest) < len(s) {
		for _, layout := range dateLayouts {
			if t, err := time.Parse(layout, rest); err == nil {
				return t.UTC(), true
			}
		}
	}
	return time.Time{}, false
}
