package httpx

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP returns a function that tells which address a request comes from. Without
// trusted proxies it is the TCP peer. When the peer is a trusted proxy, X-Forwarded-For
// is read from the right and the first hop that is not a trusted proxy wins; clients can
// prepend anything to that header, so only hops added by trusted proxies are believed.
func ClientIP(trusted []netip.Prefix) func(*http.Request) netip.Addr {
	isTrusted := func(a netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	return func(r *http.Request) netip.Addr {
		peer := parseAddr(r.RemoteAddr)
		if !peer.IsValid() || !isTrusted(peer) {
			return peer
		}
		var hops []string
		for _, h := range r.Header.Values("X-Forwarded-For") {
			hops = append(hops, strings.Split(h, ",")...)
		}
		client := peer
		for i := len(hops) - 1; i >= 0; i-- {
			a := parseAddr(strings.TrimSpace(hops[i]))
			if !a.IsValid() {
				break // a garbled hop: stop at the last address we could trust
			}
			client = a
			if !isTrusted(a) {
				break
			}
		}
		return client
	}
}

// parseAddr accepts "ip", "ip:port" and "[ipv6]:port"; IPv4-mapped IPv6 becomes IPv4.
func parseAddr(s string) netip.Addr {
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap().WithZone("")
}
