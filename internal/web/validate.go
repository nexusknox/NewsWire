package web

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"newswire/internal/db"
)

const (
	maxNameLen = 100
	maxURLLen  = 2048
)

// sourceForm holds raw form input so it can be redisplayed on error.
type sourceForm struct {
	Name       string
	WebsiteURL string
	FeedURL    string
	CategoryID string
	Enabled    bool
}

// validate checks the form and returns a Source ready to save, or a map of
// field name to error message.
func (f sourceForm) validate(categories []db.Category) (db.Source, map[string]string) {
	errs := make(map[string]string)
	src := db.Source{Enabled: f.Enabled}

	src.Name = strings.TrimSpace(f.Name)
	switch {
	case src.Name == "":
		errs["Name"] = "Name is required."
	case utf8.RuneCountInString(src.Name) > maxNameLen:
		errs["Name"] = "Name must be at most 100 characters."
	}

	var err error
	if src.WebsiteURL, err = validateURL(f.WebsiteURL); err != nil {
		errs["WebsiteURL"] = err.Error()
	}
	if src.FeedURL, err = validateURL(f.FeedURL); err != nil {
		errs["FeedURL"] = err.Error()
	}

	src.CategoryID, err = strconv.ParseInt(f.CategoryID, 10, 64)
	if err != nil || !hasCategory(categories, src.CategoryID) {
		errs["CategoryID"] = "Choose a category."
	}

	if len(errs) > 0 {
		return db.Source{}, errs
	}
	return src, nil
}

func hasCategory(categories []db.Category, id int64) bool {
	for _, c := range categories {
		if c.ID == id {
			return true
		}
	}
	return false
}

// validateURL checks that raw is an absolute http(s) URL pointing at a
// public host, and returns it in normalized form.
//
// This rejects obvious internal targets (localhost, private and loopback IP
// literals). Hostnames that *resolve* to internal addresses must still be
// blocked when feeds are fetched, since DNS can change after validation.
func validateURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("URL is required.")
	}
	if len(raw) > maxURLLen {
		return "", errors.New("URL is too long.")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("Enter a valid URL.")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("URL must start with http:// or https://.")
	}
	if u.User != nil {
		return "", errors.New("URL must not contain a username or password.")
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", errors.New("URL must include a host name.")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "", errors.New("URL must point to a public website.")
	}
	if ip, err := netip.ParseAddr(host); err == nil && !isPublicIP(ip) {
		return "", errors.New("URL must point to a public website.")
	}

	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	return u.String(), nil
}

// isPublicIP reports whether ip is a globally routable unicast address.
func isPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap() // treat ::ffff:127.0.0.1 as 127.0.0.1
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() &&
		!ip.IsLinkLocalUnicast() && !cgnat.Contains(ip)
}

// cgnat is the shared address space used by carrier-grade NAT (RFC 6598).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")
