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
