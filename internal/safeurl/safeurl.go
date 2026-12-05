// Package safeurl says which addresses the servers may send to in plain
// text (docs/SECURITY_DESIGN.md SEC-13): the SMS and alert webhooks, the
// model relays, LiveKit, the object store and its CDN carry phone numbers,
// codes, chats and keys, so on the internet they must be https (wss). Plain
// http (ws) is kept for this machine, a service on the Docker network (a name
// without a dot, such as minio) and a private network address, which tests
// and a single-host setup use.
package safeurl

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

// Local reports whether host (without a port) is this machine, a name on the
// Docker network or a private address.
func Local(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return !strings.Contains(h, ".")
}

// Check returns an error unless raw is an absolute address whose scheme is
// secure (https, wss), or plain (http, ws) on a Local host. Addresses with a
// user name or password are refused: keys go in their own settings.
func Check(raw, secure, plain string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("must be a %s:// address", secure)
	}
	switch strings.ToLower(u.Scheme) {
	case secure:
		return nil
	case plain:
		if Local(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("must be a %s:// address: %s:// sends it in plain text over the internet", secure, plain)
	}
	return fmt.Errorf("must be a %s:// address", secure)
}

// HTTPS is Check for web addresses.
func HTTPS(raw string) error { return Check(raw, "https", "http") }

// hostOnly drops a port; net.SplitHostPort fails on a bare host.
func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// LocalHostPort is Local for a host that may carry a port (host:5432).
func LocalHostPort(hostport string) bool { return Local(hostOnly(hostport)) }

// notPublic are the ranges that are not the internet (IANA special-purpose
// registries): carrier-grade NAT (100.64.0.0/10, where some clouds keep
// their metadata service), benchmarking, documentation, IPv4 inside IPv6
// (NAT64, 6to4, Teredo) and the like, besides what net.IP already names.
var notPublic = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/128", "::1/128", "::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20", "5f00::/16", "fc00::/7", "fe80::/10", "fec0::/10",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Public reports whether ip is an address on the internet: not this
// machine, a private or link-local network, multicast or a reserved range.
// Servers that fetch an address someone else gave (news sources, push
// endpoints) connect only to these.
func Public(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsInterfaceLocalMulticast() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// ErrNotPublic is what a guarded dialer answers for an address that is not
// Public. Say only "cannot be reached" to whoever gave the address: the
// address a name resolved to inside the network is not theirs to learn.
var ErrNotPublic = fmt.Errorf("the address cannot be reached")

// DialGuard is a net.Dialer Control that refuses addresses that are not Public.
func DialGuard(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrNotPublic
	}
	if ip := net.ParseIP(host); ip == nil || !Public(ip) {
		return ErrNotPublic
	}
	return nil
}
