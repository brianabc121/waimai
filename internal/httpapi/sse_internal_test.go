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
