package httpapi

import (
	"github.com/gin-gonic/gin"
)

// The headers every answer carries (docs/SECURITY_DESIGN.md SEC-5). Nginx
// gives the files it serves itself (index.html, /assets/) the same from
// deploy/security-headers.conf; TestSecurityHeadersMatchNginx keeps the two
// equal, and TestCSPAllowsIndexScript keeps the hash of index.html's one
// inline script (the language picked before the page paints) up to date.
//
// The policy: scripts only from here, Google Maps and Cloudflare Turnstile.
// No inline script but index.html's own (by its hash), so a name or a post
// that slipped through as HTML cannot run. 'unsafe-eval' and blob: are
// there because Google's Maps JavaScript API asks for them
// (developers.google.com/maps/documentation/javascript/content-security-policy).
// Pictures, videos and uploads may be on the CDN and the object store the
// platform sets in the back office (any https address); calls use wss.
// http and ws on this machine are for a developer's own MinIO and LiveKit.
// Pages may be framed only by this site (the language page's preview), never
// by another site (clickjacking).
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'sha256-1DX/wZq6lYBYsts1o+INpZh4kFgmM6TtyswgKEM7ryA=' 'unsafe-eval' blob: " +
	"https://maps.googleapis.com https://*.googleapis.com https://*.gstatic.com https://*.google.com https://*.ggpht.com https://*.googleusercontent.com https://challenges.cloudflare.com; " +
	"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"img-src 'self' data: blob: https: http://localhost:* http://127.0.0.1:*; " +
	"media-src 'self' data: blob: https: http://localhost:* http://127.0.0.1:*; " +
	"font-src 'self' data: https://fonts.gstatic.com; " +
	"connect-src 'self' https: wss: data: blob: http://localhost:* http://127.0.0.1:* ws://localhost:* ws://127.0.0.1:*; " +
	"frame-src 'self' https://*.google.com https://challenges.cloudflare.com; " +
	"worker-src 'self' blob:; " +
	"manifest-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'self'"

var securityHeaderList = [][2]string{
	// browsers keep to https for a year once they saw this over https; over
	// http (a test on localhost) they ignore it
	{"Strict-Transport-Security", "max-age=31536000; includeSubDomains"},
	{"Content-Security-Policy", contentSecurityPolicy},
	{"X-Content-Type-Options", "nosniff"},
	{"X-Frame-Options", "SAMEORIGIN"},
	{"Referrer-Policy", "strict-origin-when-cross-origin"},
	// the camera (photos, scanning), the microphone (voice messages, calls)
	// and the location (the map) only for this site, no payment requests
	{"Permissions-Policy", "camera=(self), microphone=(self), geolocation=(self), payment=()"},
}

// securityHeaders sets them before a handler runs; a handler may still set
// its own (the pictures read from a price list: "default-src 'none'; sandbox").
func (s *Server) securityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	for _, kv := range securityHeaderList {
		h.Set(kv[0], kv[1])
	}
	c.Set(hostCookiesKey, s.Cfg.CookieSecure)
	c.Next()
}

// hostCookiesKey tells readCookie and setCookie that this site's cookies are
// secure and so carry the __Host- prefix (SEC-15): a browser takes such a
// cookie only from this host over https, with Path=/ and no Domain, so
// another subdomain (a store's own page) cannot plant a session.
const hostCookiesKey = "hostCookies"

// cookieName is name as this site's cookies carry it.
func cookieName(c *gin.Context, name string) string {
	if c.GetBool(hostCookiesKey) {
		return "__Host-" + name
	}
	return name
}

// readCookie reads one of this site's own cookies; with __Host- cookies, a
// cookie of the bare name (set by someone else) is not read.
func readCookie(c *gin.Context, name string) (string, error) {
	return c.Cookie(cookieName(c, name))
}
