package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestIsPublicIP(t *testing.T) {
	public := []string{"93.184.216.34", "8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	for _, s := range public {
		if !IsPublicIP(netip.MustParseAddr(s)) {
			t.Errorf("IsPublicIP(%s) = false, want true", s)
		}
	}

	blocked := []string{
		"127.0.0.1", "127.8.8.8", "10.0.0.1", "172.16.5.4", "192.168.1.1",
		"169.254.169.254", "100.64.0.1", "0.0.0.0", "0.1.2.3", "255.255.255.255",
		"224.0.0.1", "192.0.2.10", "198.18.0.1", "203.0.113.5", "240.0.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd12:3456::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::7f00:1", "2001:db8::1", "2002:7f00:1::1",
	}
	for _, s := range blocked {
		if IsPublicIP(netip.MustParseAddr(s)) {
			t.Errorf("IsPublicIP(%s) = true, want false", s)
		}
	}
}

// TestDialControlBlocksLoopback makes a real connection attempt to a local
// server through a guarded client and checks that it is refused.
func TestDialControlBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request reached the loopback server")
	}))
	defer srv.Close()

	dialer := &net.Dialer{Timeout: 2 * time.Second, Control: DialControl}
	client := &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext}}

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected dial to loopback to be blocked")
	}
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
}

func TestDialControlBlocksLocalhostName(t *testing.T) {
	// "localhost" resolves to a loopback address; the check happens on the
	// resolved IP, so the name itself doesn't matter.
	dialer := &net.Dialer{Timeout: 2 * time.Second, Control: DialControl}
	conn, err := dialer.Dial("tcp", "localhost:9")
	if err == nil {
		conn.Close()
		t.Fatal("expected dial to localhost to be blocked")
	}
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
}
