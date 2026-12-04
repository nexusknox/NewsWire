package feeds

import (
	"net/url"
	"strings"
)

const maxURLLen = 2048

// trackingParams are query parameters that identify a campaign or click
// rather than the article itself. Removing them lets the same article
// shared with different tracking tags be recognised as a duplicate.
var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "dclid": true, "msclkid": true, "yclid": true,
	"mc_cid": true, "mc_eid": true, "igshid": true, "_hsenc": true, "_hsmi": true,
}

// NormalizeURL resolves raw against base (which may be nil) and returns a
// canonical absolute http(s) URL, or ok=false if raw is unusable.
//
// Normalization lowercases the scheme and host, drops default ports,
// fragments and tracking parameters, and rejects URLs carrying credentials.
func NormalizeURL(raw string, base *url.URL) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLLen {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if base != nil {
		u = base.ResolveReference(u)
	}

	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	if u.User != nil || u.Opaque != "" {
		return "", false
	}

	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return "", false
	}
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	u.Host = host
	if port != "" {
		u.Host = host + ":" + port
	}
	if strings.Contains(host, ":") { // IPv6 literal needs brackets back
		u.Host = "[" + host + "]"
		if port != "" {
			u.Host += ":" + port
		}
	}

	if u.Path == "" {
		u.Path = "/"
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.RawQuery = stripTracking(u.RawQuery)

	s := u.String()
	if len(s) > maxURLLen {
		return "", false
	}
	return s, true
}

// stripTracking removes tracking parameters. The query is only re-encoded
// when something was removed, so unusual but meaningful queries (such as
// "?123" or "?a&b") are otherwise preserved exactly.
func stripTracking(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}
	removed := false
	for key := range values {
		lk := strings.ToLower(key)
		if strings.HasPrefix(lk, "utm_") || trackingParams[lk] {
			values.Del(key)
			removed = true
		}
	}
	if !removed {
		return rawQuery
	}
	return values.Encode()
}
