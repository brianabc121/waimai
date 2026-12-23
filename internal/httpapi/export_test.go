package httpapi

import "github.com/gin-gonic/gin"

// Test hooks: the pieces a test needs to build a small router of its own
// around the metrics middleware.
var (
	RequestID = requestID
	Fail      = fail
)

func (s *Server) MetricsMiddleware() gin.HandlerFunc { return s.metrics }

// OpenQueryDocRoutes are the routes openapi.json writes query parameters
// for; OpenRouteKnown says whether one is a route (TestOpenDeveloperDocs).
func OpenQueryDocRoutes() []string {
	out := []string{}
	for k := range openQueryDocs() {
		out = append(out, k)
	}
	return out
}

func (s *Server) OpenRouteKnown(k string) bool { _, ok := s.open.routes[k]; return ok }

// OpenCachedCallers is how many keys looked up are kept (review a8647ba
// A-11).
func (s *Server) OpenCachedCallers() int {
	s.open.mu.Lock()
	defer s.open.mu.Unlock()
	return len(s.open.callers)
}

// FeeGatedRoute and FeeOpenRoute are the gate's two questions of a route
// (TestPlatformFeeLockOverHTTP asks them of every route).
var (
	FeeGatedRoute = feeGatedRoute
	FeeOpenRoute  = feeOpenRoute
)

// KeyWriteOff takes a write of the back office out of the ones a key may
// make until the test ends: what a route nobody sorted for keys is
// (keyWrites; 评估 96a6f25 第 2 批).
func KeyWriteOff(t interface{ Cleanup(func()) }, mr string) {
	was := keyWrites[mr]
	delete(keyWrites, mr)
	t.Cleanup(func() { keyWrites[mr] = was })
}

// OpenShapesText is the list of the fields the stable API answers with
// (open_shapes.txt), and OpenRouteList its routes ("METHOD /open/v1/…"):
// the tests compare the list with the answers they get.
func OpenShapesText() string { return openShapesText }

func (s *Server) OpenRouteList() []string {
	out := make([]string, 0, len(s.open.list))
	for _, r := range s.open.list {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}
