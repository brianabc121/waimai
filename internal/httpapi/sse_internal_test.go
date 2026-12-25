package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// review 58fcf7d M38: shutting down ends the open streams at once, so the
// server waits only for the requests at work.
func TestHubCloseEndsStreams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHub()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/customer/orders/x/events", nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.serve(c, &subscription{order: 1})
	}()
	time.Sleep(20 * time.Millisecond)
	h.Close()
	h.Close() // twice is fine
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stream is still open after Close")
	}
	// a stream opened afterwards ends at once too
	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Request = httptest.NewRequest("GET", "/api/v1/customer/orders/x/events", nil)
	start := time.Now()
	h.serve(c2, &subscription{order: 1})
	if time.Since(start) > time.Second {
		t.Fatal("a stream after Close stayed open")
	}
}

// codex review 08d6ec0 M07: a change to what someone may do at a store ends
// their back office's streams there, and only theirs, at once; the page
// opens them again with what they may hear now.
func TestHubReauthEndsStreams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHub()
	defer h.Close()
	open := func(sub *subscription) chan struct{} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/api/v1/merchant/branches/1/events", nil)
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.serve(c, sub)
		}()
		return done
	}
	ended := func(done chan struct{}) bool {
		select {
		case <-done:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	ann := open(&subscription{branch: 1, scoped: true, typing: true, user: 7})
	ben := open(&subscription{branch: 1, scoped: true, typing: true, user: 8})
	elsewhere := open(&subscription{branch: 2, scoped: true, typing: true, user: 7})
	screen := open(&subscription{branch: 1}) // a queue screen: no one's permissions
	time.Sleep(20 * time.Millisecond)
	h.publish(app.Event{BranchID: 1, Reauth: []int64{7}}, false)
	if !ended(ann) {
		t.Fatal("ann's stream is open after her role changed")
	}
	if ended(ben) || ended(elsewhere) || ended(screen) {
		t.Fatal("someone else's stream ended")
	}
	h.publish(app.Event{BranchID: 1, ReauthAll: true}, false)
	if !ended(ben) {
		t.Fatal("ben's stream is open after the store's permissions changed")
	}
	if ended(elsewhere) || ended(screen) {
		t.Fatal("another store's stream or a screen ended")
	}
}

// docs/PERFORMANCE_DESIGN.md P16: a stream that opens says whether anything
// it would have told of happened in the seconds before, so that the page,
// which read its snapshot at the same moment, need not read it twice.
func TestHubSaysUnchanged(t *testing.T) {
	h := NewHub()
	defer h.Close()
	one, two := &subscription{branch: 1}, &subscription{branch: 2}
	now := time.Now()
	if h.unchanged(one, now) {
		t.Fatal("not listening yet: hints may have been missed")
	}
	h.listens(true)
	if !h.unchanged(one, now) {
		t.Fatal("nothing happened")
	}
	h.publish(app.Event{BranchID: 1, OrderID: 9}, false)
	now = time.Now()
	if h.unchanged(one, now) || !h.unchanged(two, now) || h.unchanged(&subscription{order: 9}, now) {
		t.Fatal("a change of store 1's order 9 is told to those it is about, and only them")
	}
	// typing changes nothing to read; a new message does
	h.publish(app.Event{BranchID: 2, Typing: &app.Typing{}}, false)
	if !h.unchanged(two, time.Now()) {
		t.Fatal("someone typing is no change")
	}
	h.publish(app.Event{BranchID: 2, Chat: &app.ChatHint{}}, false)
	if h.unchanged(two, time.Now()) {
		t.Fatal("a new message is one")
	}
	// it is forgotten after a while
	later := time.Now().Add(unchangedFor + time.Second)
	if !h.unchanged(one, later) || !h.unchanged(two, later) {
		t.Fatal("still remembered")
	}
	// the listener was gone: everyone reads again
	h.publish(app.Event{}, true)
	if h.unchanged(&subscription{branch: 3}, time.Now()) {
		t.Fatal("hints may have been missed")
	}
	h.listens(false)
	if h.unchanged(one, later) {
		t.Fatal("no longer listening")
	}
	// more hints than are kept: nobody is told that nothing changed
	h = NewHub()
	defer h.Close()
	h.listens(true)
	for range latelyMost + 10 {
		h.publish(app.Event{BranchID: 5}, false)
	}
	if len(h.lately) > latelyMost {
		t.Fatalf("%d hints kept", len(h.lately))
	}
	if h.unchanged(one, time.Now()) {
		t.Fatal("some hints were dropped")
	}
	if !h.unchanged(one, time.Now().Add(unchangedFor+time.Second)) {
		t.Fatal("dropped long ago")
	}
}

// docs/PERFORMANCE_DESIGN.md P14: a page that may see the store's orders is
// told which ones changed; anything else that changed, too many of them, or
// someone who may not see orders, and it is a plain "read again".
func TestHubNamesTheOrders(t *testing.T) {
	h := NewHub()
	defer h.Close()
	desk, cook := &subscription{branch: 1, orders: true}, &subscription{branch: 1}
	guest := &subscription{order: 7}
	for _, s := range []*subscription{desk, cook, guest} {
		s.ch = make(chan struct{}, 1)
		h.add(s)
	}
	told := func(s *subscription) string {
		t.Helper()
		select {
		case <-s.ch:
			return string(h.told(s))
		default:
			return "nothing"
		}
	}
	h.publish(app.Event{BranchID: 1, OrderID: 7}, false)
	h.publish(app.Event{BranchID: 1, OrderID: 9, RiderIDs: []int64{3}}, false)
	h.publish(app.Event{BranchID: 1, OrderID: 7}, false)
	h.publish(app.Event{BranchID: 2, OrderID: 8}, false)
	if got := told(desk); got != `{"orders":[7,9]}` {
		t.Errorf("the desk: %s", got)
	}
	if a, b := told(cook), told(guest); a != "{}" || b != "{}" {
		t.Errorf("numbers for those who may not see the store's orders: %s, %s", a, b)
	}
	// the store changed as well: everything
	h.publish(app.Event{BranchID: 1, OrderID: 7}, false)
	h.publish(app.Event{BranchID: 1}, false)
	h.publish(app.Event{BranchID: 1, OrderID: 9}, false)
	if got := told(desk); got != "{}" {
		t.Errorf("an order and the store: %s", got)
	}
	// and it starts anew after that
	h.publish(app.Event{BranchID: 1, OrderID: 9}, false)
	if got := told(desk); got != `{"orders":[9]}` {
		t.Errorf("afterwards: %s", got)
	}
	for id := range int64(changedMost + 1) {
		h.publish(app.Event{BranchID: 1, OrderID: 100 + id}, false)
	}
	if got := told(desk); got != "{}" {
		t.Errorf("too many: %s", got)
	}
	// hints may have been missed
	h.publish(app.Event{BranchID: 1, OrderID: 9}, false)
	h.publish(app.Event{}, true)
	if got := told(desk); got != "{}" {
		t.Errorf("after the listener was gone: %s", got)
	}
}
