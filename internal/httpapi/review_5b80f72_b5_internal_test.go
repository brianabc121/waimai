package httpapi

import (
	"math"
	"net/http"
	"testing"
)

// B31-6: an event stream is read; POST /posts/events (the feed's views) is
// an ordinary request, and a guest's queue ticket stream is the customer's.
func TestReviewB5StreamKind(t *testing.T) {
	for _, c := range []struct{ method, route, want string }{
		{http.MethodPost, "/api/v1/posts/events", ""},
		{http.MethodGet, "/api/v1/queue/tickets/:token/events", "customer"},
		{http.MethodGet, "/api/v1/customer/events", "customer"},
		{http.MethodGet, "/api/v1/posts", ""},
	} {
		if got := streamKind(c.method, c.route); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.method, c.route, got, c.want)
		}
	}
}

// B30-12, B31-11: NaN fails every range test, so it is refused on its own.
func TestReviewB5LatLngOK(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		lat, lng float64
		ok       bool
	}{{14.5, 121, true}, {90, 180, true}, {nan, 121, false}, {14.5, nan, false}, {91, 0, false}, {0, -181, false}} {
		if latLngOK(c.lat, c.lng) != c.ok {
			t.Errorf("%v,%v: want %v", c.lat, c.lng, c.ok)
		}
	}
}
