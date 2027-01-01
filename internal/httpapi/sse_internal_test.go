package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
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
	// and so is one in a rider's conversation, for the store's page that hears
	// of them (review 1184f67 B28b-4); one that could not be told is counted
	desk, other := &subscription{branch: 1, riderTalk: true, typ: make(chan sseData)}, &subscription{branch: 3, riderTalk: true, typ: make(chan sseData)}
	h.add(desk)
	h.publish(app.Event{RiderTalk: 1}, false)
	if h.unchanged(desk, time.Now()) || !h.unchanged(other, time.Now()) {
		t.Fatal("a customer wrote to store 1's rider")
	}
	if desk.n != 1 {
		t.Fatalf("the hint that had no room is counted %d times", desk.n)
	}
	h.remove(desk)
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
	// without how much it was told before (TestHubBeatCountsHints)
	told := func(s *subscription) string {
		t.Helper()
		select {
		case <-s.ch:
			var x map[string]json.RawMessage
			if err := json.Unmarshal(h.told(s), &x); err != nil {
				t.Fatal(err)
			}
			delete(x, "n")
			b, _ := json.Marshal(x)
			return string(b)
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

// docs/IM_PERF_DESIGN.md LT9: a customer's page is told which conversations
// changed, so that the inbox reads their rows and an open conversation only
// itself; anything else, or too many, and it is a plain "read again".
func TestHubNamesTheConversations(t *testing.T) {
	h := NewHub()
	defer h.Close()
	cust, other, order, rider := &subscription{customer: 5}, &subscription{customer: 6}, &subscription{order: 7}, &subscription{rider: 3}
	for _, s := range []*subscription{cust, other, order, rider} {
		s.ch = make(chan struct{}, 1)
		h.add(s)
	}
	told := func(s *subscription) string {
		t.Helper()
		select {
		case <-s.ch:
			var x map[string]json.RawMessage
			if err := json.Unmarshal(h.told(s), &x); err != nil {
				t.Fatal(err)
			}
			delete(x, "n")
			b, _ := json.Marshal(x)
			return string(b)
		default:
			return "nothing"
		}
	}
	h.publish(app.Event{CustomerID: 5, Conv: "deal:12"}, false)
	h.publish(app.Event{CustomerID: 5, Conv: app.InboxNotices}, false)
	h.publish(app.Event{CustomerID: 5, Conv: "deal:12"}, false)
	if got := told(cust); got != `{"convs":["deal:12","notices"]}` {
		t.Errorf("the customer: %s", got)
	}
	if got := told(other); got != "nothing" {
		t.Errorf("someone else: %s", got)
	}
	// a rider's conversation has an order and a rider too: their pages read again, and are given no name
	h.publish(app.Event{CustomerID: 5, OrderID: 7, RiderIDs: []int64{3}, Conv: "rider:HM1"}, false)
	if a, b, c := told(cust), told(order), told(rider); a != `{"convs":["rider:HM1"]}` || b != "{}" || c != "{}" {
		t.Errorf("a rider's conversation: %s %s %s", a, b, c)
	}
	// a call has no name, whatever else was told: everything
	h.publish(app.Event{CustomerID: 5, Conv: "deal:12"}, false)
	h.publish(app.Event{CustomerID: 5, OrderID: 7}, false)
	h.publish(app.Event{CustomerID: 5, Conv: "deal:13"}, false)
	if got := told(cust); got != "{}" {
		t.Errorf("with something unnamed: %s", got)
	}
	h.publish(app.Event{CustomerID: 5, Conv: "deal:13"}, false)
	if got := told(cust); got != `{"convs":["deal:13"]}` {
		t.Errorf("anew after that: %s", got)
	}
	for id := range changedMost + 1 {
		h.publish(app.Event{CustomerID: 5, Conv: "group:" + strconv.Itoa(id)}, false)
	}
	if got := told(cust); got != "{}" {
		t.Errorf("too many: %s", got)
	}
	h.publish(app.Event{CustomerID: 5, Conv: "deal:13"}, false)
	h.publish(app.Event{}, true)
	if got := told(cust); got != "{}" {
		t.Errorf("after the listener was gone: %s", got)
	}
}

// docs/IM_PERF_DESIGN.md LT8: a store's page is told which of its
// conversations changed, when its person may see that kind; the others are
// told nothing, as nothing of theirs changed. Someone who works on some
// brands only is not told whose conversation it is.
func TestHubNamesTheStoresConversations(t *testing.T) {
	h := NewHub()
	defer h.Close()
	owner := &subscription{branch: 1, scoped: true, orders: true, chat: true, support: true, hire: true, house: true}
	brand := &subscription{branch: 1, scoped: true, chat: true, brands: []int64{4}}
	hires := &subscription{branch: 1, scoped: true, hire: true}
	cook := &subscription{branch: 1, scoped: true, orders: true}
	screen, other := &subscription{branch: 1}, &subscription{branch: 2, scoped: true, chat: true}
	all := []*subscription{owner, brand, hires, cook, screen, other}
	for _, s := range all {
		s.ch = make(chan struct{}, 1)
		h.add(s)
	}
	told := func(s *subscription) string {
		select {
		case <-s.ch:
			var x map[string]json.RawMessage
			if err := json.Unmarshal(h.told(s), &x); err != nil {
				t.Fatal(err)
			}
			delete(x, "n")
			b, _ := json.Marshal(x)
			return string(b)
		default:
			return "-"
		}
	}
	for _, c := range []struct {
		what string
		evs  []app.Event
		want string
	}{
		{"a customer's message", []app.Event{{BranchID: 1, Conv: "store:7"}}, `{"convs":["store:7"]} {"convs":["store:0"]} - - - -`},
		{"two customers'", []app.Event{{BranchID: 1, Conv: "store:7"}, {BranchID: 1, Conv: "store:8"}, {BranchID: 1, Conv: "store:7"}}, `{"convs":["store:7","store:8"]} {"convs":["store:0"]} - - - -`},
		{"the platform's", []app.Event{{BranchID: 1, Conv: "support"}}, `{"convs":["support"]} - - - - -`},
		{"an applicant's", []app.Event{{BranchID: 1, Conv: "hiring:3"}}, `{"convs":["hiring:3"]} - {"convs":["hiring:3"]} - - -`},
		{"about a home", []app.Event{{BranchID: 1, Conv: "house:3"}}, `{"convs":["house:3"]} - - - - -`},
		{"an order and a message", []app.Event{{BranchID: 1, OrderID: 5}, {BranchID: 1, Conv: "store:7"}}, `{"convs":["store:7"],"orders":[5]} {} {} {"orders":[5]} {} -`},
		{"the store itself", []app.Event{{BranchID: 1, Conv: "store:7"}, {BranchID: 1}}, `{} {} {} {} {} -`},
	} {
		for _, ev := range c.evs {
			h.publish(ev, false)
		}
		var got []string
		for _, s := range all {
			got = append(got, told(s))
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, g, c.want)
		}
	}
}

// docs/IM_PERF_DESIGN.md LT11: the pages whose streams are open, each once
// however many streams it has, and gone with the last of them.
func TestHubPages(t *testing.T) {
	h := NewHub()
	defer h.Close()
	one, two, three := &subscription{customer: 5, page: "c5/a"}, &subscription{group: 9, page: "c5/a"}, &subscription{customer: 5, page: "c5/b"}
	for _, s := range []*subscription{one, two, three, {branch: 1}} {
		s.ch = make(chan struct{}, 1)
		h.add(s)
	}
	is := func(want ...string) {
		t.Helper()
		if got := h.Pages(); !slices.Equal(got, want) {
			t.Fatalf("pages %q, want %q", got, want)
		}
	}
	is("c5/a", "c5/b")
	h.remove(one)
	is("c5/a", "c5/b")
	h.remove(two)
	is("c5/b")
}

// The first word of a stream says whether it tells of the conversations: a
// page with one that does not ask by the clock (web/src/chat.ts, LT7).
func TestHubSaysItTellsOfChats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHub()
	for _, c := range []struct {
		sub  *subscription
		want string
	}{{&subscription{customer: 5, typing: true}, "event: ready\ndata: {\"chats\":true}"}, {&subscription{order: 7}, "event: ready\ndata: {}"},
		{&subscription{order: 7, page: "c5/a"}, "event: ready\ndata: {\"page\":true}"}} {
		w := httptest.NewRecorder()
		g, _ := gin.CreateTestContext(w)
		ctx, stop := context.WithTimeout(context.Background(), 30*time.Millisecond)
		g.Request = httptest.NewRequest("GET", "/api/v1/customer/events", nil).WithContext(ctx)
		h.serve(g, c.sub)
		stop()
		if !strings.Contains(w.Body.String(), c.want+"\n") {
			t.Errorf("%+v: %q", c.sub, w.Body.String())
		}
	}
}

// docs/RECOMPUTE_DESIGN.md CF15: the heartbeat says how many hints the page
// was told, so that one it missed is noticed and nothing is read otherwise.
func TestHubBeatCountsHints(t *testing.T) {
	h := NewHub()
	defer h.Close()
	one := &subscription{branch: 1, ch: make(chan struct{}, 1), typing: true, typ: make(chan sseData, 1)}
	two := &subscription{branch: 2, ch: make(chan struct{}, 1)}
	h.add(one)
	h.add(two)
	says := func(what string, s *subscription, want string) {
		t.Helper()
		if got := h.beat(s); got != want {
			t.Fatalf("%s: %s, want %s", what, got, want)
		}
	}
	takes := func(s *subscription) string {
		t.Helper()
		select {
		case <-s.ch:
			return string(h.told(s))
		default:
			return "nothing"
		}
	}
	says("not listening yet", one, `{"n":0,"hears":false}`)
	h.listens(true)
	says("nothing yet", one, `{"n":0,"hears":true}`)
	// two hints before the page took the first are one refresh, and until it
	// is sent the heartbeat does not speak of it: the page would read twice
	h.publish(app.Event{BranchID: 1, OrderID: 9}, false)
	h.publish(app.Event{BranchID: 1}, false)
	says("a refresh on its way", one, `{"n":0,"hears":true}`)
	if got := takes(one); got != `{"n":1}` {
		t.Fatalf("the refresh: %s", got)
	}
	if got := takes(one); got != "nothing" {
		t.Fatalf("a second refresh: %s", got)
	}
	says("two changes at store 1", one, `{"n":1,"hears":true}`)
	says("none at store 2", two, `{"n":0,"hears":true}`)
	// typing is nothing to read; a message told is not counted, one lost is
	h.publish(app.Event{BranchID: 1, Typing: &app.Typing{}}, false)
	h.publish(app.Event{BranchID: 1, Typing: &app.Typing{}}, false)
	says("typing", one, `{"n":1,"hears":true}`)
	h.publish(app.Event{BranchID: 1, Chat: &app.ChatHint{}}, false)
	says("a message that found no room", one, `{"n":2,"hears":true}`)
	<-one.typ
	h.publish(app.Event{BranchID: 1, Chat: &app.ChatHint{}}, false)
	says("a message told", one, `{"n":2,"hears":true}`)
	// the listener was gone: everyone reads again
	h.publish(app.Event{}, true)
	if a, b := takes(one), takes(two); a != `{"n":3}` || b != `{"n":1}` {
		t.Fatalf("all: %s, %s", a, b)
	}
}

// docs/RECOMPUTE_DESIGN.md CF15: a connection to the database that broke
// without a word (a pulled cable, a firewall that forgot it) is found out, and
// until it is there again no page is told that hints arrive.
func TestHubNoticesASilentBreak(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	real := u.Host
	if u.Port() == "" {
		real += ":5432"
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// what goes through is dropped while broken, and the connections stay open
	var broken atomic.Bool
	pass := func(to, from net.Conn) {
		b := make([]byte, 4096)
		for {
			n, err := from.Read(b)
			if err != nil {
				to.Close()
				return
			}
			if !broken.Load() {
				_, _ = to.Write(b[:n])
			}
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			db, err := net.Dial("tcp", real)
			if err != nil {
				c.Close()
				return
			}
			go pass(db, c)
			go pass(c, db)
		}
	}()
	u.Host = ln.Addr().String()

	h := NewHub()
	h.quiet, h.answer = 200*time.Millisecond, 300*time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { h.Listen(ctx, u.String()); close(over) }()
	defer func() { stop(); <-over }()
	hears := func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.listening
	}
	until := func(what string, want bool) {
		t.Helper()
		for i := 0; hears() != want; i++ {
			if i == 1000 {
				t.Fatal(what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	until("it does not listen", true)
	// quiet, but alive
	time.Sleep(time.Second)
	if !hears() {
		t.Fatal("a quiet connection was given up")
	}
	broken.Store(true)
	until("the break is not noticed", false)
	broken.Store(false)
	until("it does not listen again", true)
}
