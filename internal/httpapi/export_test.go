package httpapi

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// SetPoolWaits sets how long the open API's door waits for a connection of
// the database (a call with a key, a pushed order) and how long it keeps
// saying busy after waiting in vain; the answer puts them back.
func SetPoolWaits(open, push, stuckFor time.Duration) (back func()) {
	o, p, f := openPoolWait, pushPoolWait, poolStuckFor
	openPoolWait, pushPoolWait, poolStuckFor = open, push, stuckFor
	return func() { openPoolWait, pushPoolWait, poolStuckFor = o, p, f }
}

// BrowseEvery sets how often who was over the plaza's limit is written down
// (RunBrowse); the answer puts it back.
func BrowseEvery(d time.Duration) (back func()) {
	was := browseTick
	browseTick = d
	return func() { browseTick = was }
}

// Test hooks: the pieces a test needs to build a small router of its own
// around the metrics middleware.
var (
	RequestID = requestID
	// LongQueries gives an export more time in the database (export.go)
	LongQueries = longQueries
	Fail        = fail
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

// OpenZh is the Chinese of the stable API's description, by the English
// sentence (open_zh.go).
func OpenZh() map[string]string { return openZh() }

// OpenErrorZhOf is an error's message in Chinese, "" for a code without one
// (open_errors_zh.go).
func OpenErrorZhOf(code string, details any, en string) string {
	return openErrorZhOf(code, details, en)
}

func (s *Server) OpenRouteList() []string {
	out := make([]string, 0, len(s.open.list))
	for _, r := range s.open.list {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

// OpenRetiring marks an endpoint of the stable API as on its way out
// until the test ends ("GET /stores/:store/staff"; open_retire.go), as a
// line of openRetired would. It answers why it cannot.
func (s *Server) OpenRetiring(t interface{ Cleanup(func()) }, route, since, sunset, instead string) error {
	method, path, _ := strings.Cut(route, " ")
	key := method + " /open/v1" + path
	was, known := s.open.routes[key]
	if err := s.openMarkRetiring(route, since, sunset, instead); err != nil {
		return err
	}
	if known {
		t.Cleanup(func() { s.openSetRoute(key, was) })
	}
	return nil
}

// Listening says that hints of the other processes reach this one from now on.
func (h *Hub) Listening() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listening
}
