package httpapi

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// How a part of the stable API is retired (docs/OPEN_API_DESIGN.md §6.4,
// Q15; 评估 96a6f25 第 5 批).
//
// /open/v1 has been frozen since OpenFrozenSince: it only gains fields and
// endpoints. The tests hold it to that (open_shapes.txt: an answer that
// loses a field or changes a type fails them). An endpoint that has to go
// is first named in openRetired, at least a year before it stops
// answering, and from then on each of its answers says so:
//
//	Deprecation: @1798761600                 since when (RFC 9745)
//	Sunset: Sat, 01 Jan 2028 00:00:00 GMT    when it stops answering (RFC 8594)
//	Link: </developers#op-…>; rel="deprecation"; type="text/html"
//
// openapi.json marks it deprecated and the developers' page lists it with
// what to call instead. It answers as before until its route is taken out,
// which may not be before its sunset.

// OpenFrozenSince is the day from which /open/v1 only gains.
const OpenFrozenSince = "2026-12-23"

// openRetiring is an endpoint on its way out.
type openRetiring struct {
	Since, Sunset time.Time
	// Instead is what to call in its place, as the developers' page says it.
	Instead string
}

// openRetired names the endpoints on their way out, by "METHOD /path" as
// openHandle takes them: since when (a day, UTC), the day they stop
// answering, at least a year later, and what to call instead. None so far.
var openRetired = map[string][3]string{}

// openRetire marks the endpoints of openRetired; what it cannot mark is a
// mistake in that list, found when the server starts.
func (s *Server) openRetire() {
	for route, v := range openRetired {
		if err := s.openMarkRetiring(route, v[0], v[1], v[2]); err != nil {
			panic("openRetired: " + err.Error())
		}
	}
}

// openMarkRetiring marks one endpoint ("GET /stores/:store/staff").
func (s *Server) openMarkRetiring(route, since, sunset, instead string) error {
	method, path, _ := strings.Cut(route, " ")
	key := method + " /open/v1" + path
	r, ok := s.open.routes[key]
	if !ok {
		return fmt.Errorf("%s is no endpoint of /open/v1", route)
	}
	from, err := time.Parse(time.DateOnly, since)
	if err != nil {
		return fmt.Errorf("%s: since %q is no day", route, since)
	}
	to, err := time.Parse(time.DateOnly, sunset)
	if err != nil {
		return fmt.Errorf("%s: sunset %q is no day", route, sunset)
	}
	if to.Before(from.AddDate(1, 0, 0)) {
		return fmt.Errorf("%s: it stops answering on %s, less than 12 months after %s (§6.4)", route, sunset, since)
	}
	if strings.TrimSpace(instead) == "" {
		return fmt.Errorf("%s: say what to call instead", route)
	}
	r.Retiring = &openRetiring{Since: from, Sunset: to, Instead: instead}
	s.openSetRoute(key, r)
	return nil
}

// openSetRoute puts a route in the door's table and its list again.
func (s *Server) openSetRoute(key string, r openRoute) {
	s.open.routes[key] = r
	for i := range s.open.list {
		if s.open.list[i].Method+" "+s.open.list[i].Path == key {
			s.open.list[i] = r
		}
	}
}

var openAnchorSkip = regexp.MustCompile(`[^a-z0-9]+`)

// openAnchor is the endpoint's place on the developers' page, as the page
// names it (opID in web/src/views/developers/devCode.ts).
func openAnchor(r openRoute) string {
	p := strings.NewReplacer(":", "", "{", "", "}", "").Replace(strings.TrimPrefix(r.Path, "/open/v1"))
	return "/developers#op-" + strings.Trim(openAnchorSkip.ReplaceAllString(strings.ToLower(r.Method+p), "-"), "-")
}

// retiringHeaders says on an answer that its endpoint is on its way out.
func retiringHeaders(c *gin.Context, r openRoute) {
	if r.Retiring == nil {
		return
	}
	c.Header("Deprecation", "@"+strconv.FormatInt(r.Retiring.Since.Unix(), 10))
	c.Header("Sunset", r.Retiring.Sunset.UTC().Format(http.TimeFormat))
	c.Writer.Header().Add("Link", "<"+openAnchor(r)+`>; rel="deprecation"; type="text/html"`)
}
