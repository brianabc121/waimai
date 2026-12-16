package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

const (
	errorCodeKey    = "error_code"
	errorMessageKey = "error_message"
	// errorFieldKey is the field a 422 names, for the open API's request log.
	errorFieldKey = "error_field"
)

// streamKind names the kind of event stream a route serves, or "" for an
// ordinary request. Streams are read (GET): POST /posts/events is the feed's
// views, an ordinary request (review 5b80f72 B31-6).
func streamKind(method, route string) string {
	if method != http.MethodGet || !strings.HasSuffix(route, "/events") {
		return ""
	}
	switch {
	case strings.Contains(route, "/customer/"), strings.HasPrefix(route, "/api/v1/queue/tickets/"):
		// a guest's queue ticket is the customer's
		return "customer"
	case strings.Contains(route, "/table-sessions/"):
		return "table"
	case strings.Contains(route, "/rider/"):
		return "rider"
	}
	return "store"
}

// selfMonitoring reports the endpoints the back office polls every few
// seconds while it is open. Counting them would make an idle platform look
// busy just because somebody is watching it.
func selfMonitoring(route string) bool {
	for _, p := range []string{"/api/v1/admin/overview", "/api/v1/admin/metrics/", "/api/v1/admin/worker"} {
		if strings.HasPrefix(route, p) {
			return true
		}
	}
	return false
}

// metrics counts every API request by route template, so that neither order
// numbers nor tokens end up in the numbers. Health checks and static files
// are not counted, nor is the polling of the monitoring pages themselves. Event streams stay open for minutes: they are counted as
// open connections, not as requests, or they would drown every latency figure.
func (s *Server) metrics(c *gin.Context) {
	m := s.Metrics
	if m == nil {
		c.Next()
		return
	}
	route := c.FullPath()
	if route == "" && (strings.HasPrefix(c.Request.URL.Path, "/api/") || strings.HasPrefix(c.Request.URL.Path, "/open/") ||
		strings.HasPrefix(c.Request.URL.Path, "/platform/")) {
		route = "unmatched"
	}
	// the open API and the platforms' are counted too: the API monitor
	// tells them apart by the route (docs/OPEN_API_DESIGN.md §9.1 来源)
	if !strings.HasPrefix(route, "/api/") && !strings.HasPrefix(route, "/open/") && !strings.HasPrefix(route, "/platform/") &&
		route != "unmatched" {
		c.Next()
		return
	}
	start := time.Now()
	stream := streamKind(c.Request.Method, route)
	counted := stream == "" && !selfMonitoring(route)
	finished := false
	defer func() {
		status := c.Writer.Status()
		code := c.GetString(errorCodeKey)
		if !finished { // a panic is on its way up to gin.Recovery, which answers 500
			status, code = http.StatusInternalServerError, "PANIC"
		}
		d := time.Since(start)
		if counted {
			m.Observe(start, c.Request.Method, route, status, d)
		}
		if status >= 500 || status == http.StatusTooManyRequests {
			e := app.APIError{At: start, RequestID: c.GetString("request_id"), Method: c.Request.Method, Route: route,
				Status: status, Code: code, DurationMS: int(d.Milliseconds()), Message: c.GetString(errorMessageKey)}
			if u := currentUser(c); u != nil {
				e.UserID = &u.ID
			}
			m.Error(e)
		}
	}()
	if stream != "" {
		defer m.StreamOpened(stream)()
	}
	c.Next()
	finished = true
}
