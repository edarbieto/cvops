package httpx

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	cases := []struct {
		name, remote, xff string
		trusted           []netip.Prefix
		want              string
	}{
		{"no proxies: peer, header ignored", "203.0.113.5:4000", "198.51.100.1", nil, "203.0.113.5"},
		{"untrusted peer: header ignored", "203.0.113.5:4000", "198.51.100.1", trusted, "203.0.113.5"},
		{"trusted proxy", "10.0.0.2:4000", "198.51.100.1", trusted, "198.51.100.1"},
		{"spoofed left hops are ignored", "10.0.0.2:4000", "1.2.3.4, 198.51.100.1", trusted, "198.51.100.1"},
		{"chain of trusted proxies", "10.0.0.2:4000", "198.51.100.1, 10.0.0.9", trusted, "198.51.100.1"},
		{"garbled hop", "10.0.0.2:4000", "198.51.100.1, junk", trusted, "10.0.0.2"},
		{"no header", "10.0.0.2:4000", "", trusted, "10.0.0.2"},
		{"ipv6 peer", "[::1]:4000", "2001:db8::7", trusted, "2001:db8::7"},
		{"ipv4-mapped peer", "[::ffff:203.0.113.5]:1", "", nil, "203.0.113.5"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(c.trusted)(r).String(); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
