package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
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
