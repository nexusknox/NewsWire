package feeds

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"newswire/internal/netguard"
)

const (
	defaultTimeout  = 15 * time.Second
	defaultMaxBytes = 5 << 20 // 5 MiB
	maxRedirects    = 5
	userAgent       = "NewsWire/1.0 (+RSS reader)"
)

// Options configures a Fetcher. Zero values select safe defaults.
type Options struct {
	// Timeout bounds the whole request, including redirects and reading
	// the body. Default 15s.
	Timeout time.Duration
	// MaxBytes is the largest feed body accepted. Default 5 MiB.
	MaxBytes int64
	// AllowPrivateNetworks disables the SSRF guard. Only tests should set
	// it, so they can fetch from httptest servers on 127.0.0.1.
	AllowPrivateNetworks bool
}

// Fetcher downloads and parses feeds over HTTP.
type Fetcher struct {
	client   *http.Client
	maxBytes int64
}

// NewFetcher returns a Fetcher. Unless opts.AllowPrivateNetworks is set,
// every connection (including redirects) is checked by netguard after DNS
// resolution, so feeds cannot be used to reach internal services.
func NewFetcher(opts Options) *Fetcher {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultMaxBytes
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !opts.AllowPrivateNetworks {
		dialer.Control = netguard.DialControl
	}
	transport := &http.Transport{
		// No proxy: with a proxy the guard would check the proxy's address
		// instead of the feed server's.
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}

	return &Fetcher{
		maxBytes: opts.MaxBytes,
		client: &http.Client{
			Timeout:       opts.Timeout,
			Transport:     transport,
			CheckRedirect: checkRedirect,
		},
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
	}
	return nil
}

// Fetch downloads the feed at feedURL and parses it.
func (f *Fetcher) Fetch(ctx context.Context, feedURL string) ([]Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid feed URL: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, describeError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %s", resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		return nil, describeError(err)
	}
	if int64(len(data)) > f.maxBytes {
		return nil, fmt.Errorf("feed is larger than %d bytes", f.maxBytes)
	}

	// Resolve relative links against the final URL, after any redirects.
	return Parse(data, resp.Request.URL)
}

// describeError turns transport errors into short messages suitable for
// showing to an administrator, keeping the underlying error wrapped.
func describeError(err error) error {
	var netErr net.Error
	switch {
	case errors.Is(err, netguard.ErrBlocked):
		return fmt.Errorf("blocked: feed host resolves to a non-public address: %w", err)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return fmt.Errorf("timed out: %w", err)
	default:
		return fmt.Errorf("request failed: %w", err)
	}
}
