// Package netguard provides outbound network defaults shared by every HTTP
// client in the application.
//
// The panel accepts user-configured upstream URLs (Jackett, proxies, RSS feeds,
// webhooks). Dialing is done here so that link-local addresses, cloud metadata
// endpoints, multicast and unspecified targets are refused after DNS
// resolution. Loopback and private LAN addresses remain reachable because the
// built-in Jackett instance and common self-hosted feeds live there.
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var blockedCIDRs = mustCIDRs(
	"169.254.0.0/16", // IPv4 link-local, including 169.254.169.254 metadata
	"fe80::/10",      // IPv6 link-local
	"ff00::/8",       // IPv6 multicast
	"224.0.0.0/4",    // IPv4 multicast
	"240.0.0.0/4",    // reserved
	"0.0.0.0/8",      // "this" network / unspecified
	"100.64.0.0/10",  // carrier-grade NAT shared address space
	"192.0.0.0/24",   // IETF protocol assignments
	"198.18.0.0/15",  // benchmarking
	"::/128",         // unspecified IPv6
)

func mustCIDRs(values ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(values))
	for _, v := range values {
		_, n, err := net.ParseCIDR(v)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}

// Blocked reports whether ip is in a range that outbound dialing must refuse.
func Blocked(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	for _, n := range blockedCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

var baseDialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}

// DialContext resolves host and dials only addresses approved by Blocked.
// Resolving here (rather than relying on the kernel to pick any address)
// keeps a hostname that resolves to a blocked address from being contacted.
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip != nil {
		if Blocked(ip) {
			return nil, fmt.Errorf("netguard: outbound address %s is blocked", host)
		}
		return baseDialer.DialContext(ctx, network, addr)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	var lastErr error = fmt.Errorf("netguard: %s has no permitted addresses", host)
	for _, resolved := range ips {
		if Blocked(resolved.IP) {
			continue
		}
		conn, err := baseDialer.DialContext(ctx, network, net.JoinHostPort(resolved.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// GuardedTransport returns a cloned transport wired to the guarded dialer.
func GuardedTransport(base *http.Transport) *http.Transport {
	if base == nil {
		base = http.DefaultTransport.(*http.Transport)
	}
	t := base.Clone()
	t.DialContext = DialContext
	return t
}

// ValidateHTTPURL accepts only absolute http(s) URLs with a host.
func ValidateHTTPURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q (http or https required)", u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("URL has no host")
	}
	return nil
}

// Control blocks non-permitted destinations at connect time for dialers that
// cannot use DialContext directly.
func Control(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || Blocked(ip) {
		return fmt.Errorf("netguard: outbound address %s is blocked", host)
	}
	return nil
}
