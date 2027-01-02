package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// subscription describes what one SSE connection is allowed to hear about.
// Exactly one of the fields after typ is set.
type subscription struct {
	ch chan struct{}
	// orders: the page may see the store's orders, and is told which ones
	// changed, to read just those (docs/PERFORMANCE_DESIGN.md P14). Waiting
	// to be sent, under the hub's lock: changed, or all when something else
	// changed too or there are too many.
	orders  bool
	changed []int64
	all     bool
	// convs: the same of a customer's conversations (app.Event.Conv), which
	// every page of theirs may know, and of a store's (conv)
	convs []string
	// typing: the connection also hears "正在输入…" (app.Typing) and that
	// a conversation has new messages (app.ChatHint), which only the sides
	// of a conversation may hear, not a queue screen or a table's page
	typing bool
	typ    chan sseData
	branch int64
	order  int64
	rider  int64
	// a signed-in customer, wherever they are on the site
	customer int64
	// the members of a customer group, and a store's group desk
	group       int64
	groupBranch int64
	// member: whose page of the group it is (app.Event.GroupFor)
	member int64
	// the administrators' support desk
	platform bool
	// scoped: a store's staff, who hear the hints with data (typing, chat)
	// of what they may see only (review 2e50bcc M05): customers' chats with
	// "客户消息" and of their brands (nil: all), the platform's messages
	// with "平台消息", job applications with hiring.
	scoped              bool
	chat, support, hire bool
	// house: the conversations about the store's homes (docs/HOMES_DESIGN.md FY52)
	house bool
	// riderTalk: they may read what customers and riders wrote to each other
	riderTalk bool
	brands    []int64
	// user: whose back office it is; kick ends the stream when what they may
	// do at the store changed (app.Event.Reauth), so that it is opened again
	// with what they may hear now (codex review 08d6ec0 M07)
	user int64
	kick chan struct{}
	// page: whose page this is and its name (app.PageKey); while the stream
	// is open, a page in view need not say so all the time
	// (docs/IM_PERF_DESIGN.md LT11)
	page string
	// n counts what this connection was told, and the messages that found no
	// room, under the hub's lock: each refresh and each heartbeat says it, so
	// that the page knows whether it missed one, and does not read again to
	// find out (docs/RECOMPUTE_DESIGN.md CF15).
	n int64
}

// reauthed says whether an event changed what this connection's person may do.
func (s *subscription) reauthed(ev app.Event) bool {
	return s.scoped && s.branch != 0 && s.branch == ev.BranchID && (ev.ReauthAll || slices.Contains(ev.Reauth, s.user))
}

// mayHear says whether a hint with data reaches this connection.
func (s *subscription) mayHear(ev app.Event) bool {
	if !s.matches(ev) {
		return false
	}
	if !s.scoped {
		return true
	}
	switch ev.HintArea() {
	case "chat":
		return s.chat && (s.brands == nil || slices.Contains(s.brands, ev.Brand))
	case "support":
		return s.support
	case "job":
		return s.hire
	}
	return false
}

// changedMost is how many orders, or conversations, a page is told of at
// once; more, and it reads its whole list.
const changedMost = 20

// note keeps what a page is to be told; the hub's lock is held.
func (s *subscription) note(ev app.Event, all bool) {
	if name := s.conv(ev); !all && name != "" {
		if slices.Contains(s.convs, name) {
			return
		}
		if len(s.convs) < changedMost {
			s.convs = append(s.convs, name)
			return
		}
	}
	switch {
	case all || !s.orders || ev.OrderID == 0 || len(s.changed) >= changedMost && !slices.Contains(s.changed, ev.OrderID):
		s.all = true
	case !slices.Contains(s.changed, ev.OrderID):
		s.changed = append(s.changed, ev.OrderID)
	}
}

// conv is what a page is told of the conversation a hint is about: its name;
// "store:0", one of the store's with its customers, for those who work on
// some brands only and may not know which.
func (s *subscription) conv(ev app.Event) string {
	switch {
	case s.customer == 0 && s.branch == 0:
		return ""
	case s.branch != 0 && s.brands != nil && strings.HasPrefix(ev.Conv, "store:"):
		return "store:0"
	}
	return ev.Conv
}

// mayRead says whether the conversation a hint of the store names is one
// that this connection's person may see; a screen (the queue's, a table's)
// sees none. For the others nothing changed: they read nothing again
// (docs/IM_PERF_DESIGN.md LT8).
func (s *subscription) mayRead(conv string) bool {
	kind, _, _ := strings.Cut(conv, ":")
	switch kind {
	case "":
		return true
	case "store", "telegram":
		return s.chat
	case "support":
		return s.support
	case "hiring":
		return s.hire
	case "house":
		return s.house
	}
	return s.scoped
}

// told takes what the page is to be told: the orders or the conversations
// that changed, or nothing named when it is to read everything.
func (h *Hub) told(s *subscription) []byte {
	h.mu.Lock()
	ids, convs, all := s.changed, s.convs, s.all
	s.changed, s.convs, s.all = nil, nil, false
	s.n++
	n := s.n
	h.mu.Unlock()
	if all {
		ids, convs = nil, nil
	}
	b, _ := json.Marshal(struct {
		N      int64    `json:"n"`
		Orders []int64  `json:"orders,omitempty"`
		Convs  []string `json:"convs,omitempty"`
	}{n, ids, convs})
	return b
}

func (s *subscription) matches(ev app.Event) bool {
	if s.platform {
		return ev.Platform
	}
	if s.branch != 0 {
		return s.branch == ev.BranchID && s.mayRead(ev.Conv)
	}
	if s.order != 0 {
		return s.order == ev.OrderID
	}
	if s.customer != 0 {
		return s.customer == ev.CustomerID
	}
	if s.group != 0 {
		return s.group == ev.GroupID && (ev.GroupFor == nil || slices.Contains(ev.GroupFor, s.member))
	}
	if s.groupBranch != 0 {
		return s.groupBranch == ev.GroupBranch
	}
	for _, r := range ev.RiderIDs {
		if r == s.rider {
			return true
		}
	}
	return false
}

// topic is what a connection hears about: one store, order, customer, group,
// store's group desk or rider, or the platform's desk.
type topic struct {
	kind topicKind
	id   int64
}

type topicKind byte

const (
	ofRider topicKind = iota
	ofPlatform
	ofBranch
	ofOrder
	ofCustomer
	ofGroup
	ofGroupBranch
)

// topic is the connection's, as matches reads its fields. They do not change
// while it is with the hub.
func (s *subscription) topic() topic {
	switch {
	case s.platform:
		return topic{ofPlatform, 0}
	case s.branch != 0:
		return topic{ofBranch, s.branch}
	case s.order != 0:
		return topic{ofOrder, s.order}
	case s.customer != 0:
		return topic{ofCustomer, s.customer}
	case s.group != 0:
		return topic{ofGroup, s.group}
	case s.groupBranch != 0:
		return topic{ofGroupBranch, s.groupBranch}
	}
	return topic{ofRider, s.rider}
}

// near calls f with every connection an event may be for, each once: those of
// the event's topics. matches still says whether it is.
func (h *Hub) near(ev app.Event, f func(*subscription)) {
	of := func(kind topicKind, id int64) {
		for s := range h.by[topic{kind, id}] {
			f(s)
		}
	}
	if ev.Platform {
		of(ofPlatform, 0)
	}
	for _, t := range [...]topic{{ofBranch, ev.BranchID}, {ofOrder, ev.OrderID}, {ofCustomer, ev.CustomerID},
		{ofGroup, ev.GroupID}, {ofGroupBranch, ev.GroupBranch}} {
		if t.id != 0 {
			of(t.kind, t.id)
		}
	}
	for i, r := range ev.RiderIDs {
		if !slices.Contains(ev.RiderIDs[:i], r) {
			of(ofRider, r)
		}
	}
}

// Hub fans refresh hints out to SSE connections. Hints carry no data but the
// numbers of the orders that changed, for those who may see them: a hint can
// be lost, so screens always re-read the snapshot and also poll slowly.
type Hub struct {
	mu   sync.Mutex
	subs map[*subscription]struct{}
	// by: the same connections by what they hear about, so that a hint finds
	// its few among many without asking each (docs/IM_PERF_DESIGN.md LT15)
	by map[topic]map[*subscription]struct{}
	// heard is told of each event before the pages are, and that events may
	// have been missed: what this process keeps of people is forgotten
	// before a page asks again (app.HeardUsers)
	heard func(ev app.Event, missed bool)
	// lately: the hints of the last unchangedFor, so that a page whose read
	// and stream started together is told that nothing changed in between
	// and does not read everything twice (docs/PERFORMANCE_DESIGN.md P16).
	// listening: hints do arrive; before that, nobody is told so.
	lately    []heardHint
	dropped   time.Time
	listening bool
	// came counts the notifications that arrived, for the back office's
	// front page (docs/IM_PERF_DESIGN.md LT4, LT16)
	came atomic.Int64
	// after quiet without a notification the listener asks whether its
	// connection is alive, and gives it answer to say so
	quiet, answer time.Duration
	// closing ends the open streams when the server shuts down
	closing   chan struct{}
	closeOnce sync.Once
}

// unchangedFor is how far back a new stream is told that nothing changed,
// and latelyMost the hints kept for it.
const (
	unchangedFor = 5 * time.Second
	latelyMost   = 2000
)

// heardHint is a hint and when it came; all: every page was told to read again.
type heardHint struct {
	at  time.Time
	ev  app.Event
	all bool
}

// keep remembers a hint for a while; the caller holds the lock.
func (h *Hub) keep(ev app.Event, all bool, now time.Time) {
	if ev.Typing != nil {
		return // nothing to read
	}
	n := 0
	for n < len(h.lately) && now.Sub(h.lately[n].at) > unchangedFor {
		n++
	}
	if len(h.lately)-n >= latelyMost {
		h.dropped, n = h.lately[n].at, n+1
	}
	// what is past is left behind, not the rest moved up for each hint: append
	// moves them once its room is used up
	h.lately = append(h.lately[n:], heardHint{at: now, ev: ev, all: all})
}

// unchanged says that this stream missed no hint in the last unchangedFor.
func (h *Hub) unchanged(s *subscription, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.listening || now.Sub(h.dropped) <= unchangedFor {
		return false
	}
	for _, x := range h.lately {
		// (a rider's conversation names its store in RiderTalk, which matches
		// does not look at: review 1184f67 B28b-4)
		if now.Sub(x.at) <= unchangedFor && (x.all || s.matches(x.ev) || s.hearsRider(x.ev)) {
			return false
		}
	}
	return true
}

// hearsRider says the stream is told of ev, something new in a conversation
// of a rider of its store.
func (s *subscription) hearsRider(ev app.Event) bool {
	return ev.RiderTalk != 0 && s.riderTalk && s.typ != nil && s.branch == ev.RiderTalk
}

// beat is the heartbeat's data: how much the page was told, and whether hints
// do arrive at all. Without them the page reads by the clock.
func (h *Hub) beat(s *subscription) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return fmt.Sprintf(`{"n":%d,"hears":%t}`, s.n, h.listening)
}

// Pages are the pages whose streams are open here (app.StillHere), each once.
func (h *Hub) Pages() []string {
	h.mu.Lock()
	out := make([]string, 0, len(h.subs))
	for s := range h.subs {
		if s.page != "" {
			out = append(out, s.page)
		}
	}
	h.mu.Unlock()
	slices.Sort(out)
	return slices.Compact(out)
}

// Came is how many notifications this process has heard since it started.
func (h *Hub) Came() int64 { return h.came.Load() }

func (h *Hub) listens(on bool) {
	h.mu.Lock()
	h.listening = on
	h.mu.Unlock()
}

func NewHub() *Hub {
	return &Hub{subs: map[*subscription]struct{}{}, by: map[topic]map[*subscription]struct{}{}, closing: make(chan struct{}), quiet: 15 * time.Second, answer: 5 * time.Second}
}

// Close ends the open streams: the server is shutting down, and the clients
// reconnect (to the next server) while the requests at work finish (review
// 58fcf7d M38).
func (h *Hub) Close() { h.closeOnce.Do(func() { close(h.closing) }) }

func (h *Hub) tell(heard func(ev app.Event, missed bool)) {
	h.mu.Lock()
	h.heard = heard
	h.mu.Unlock()
}

func (h *Hub) add(s *subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[s] = struct{}{}
	t := s.topic()
	if h.by[t] == nil {
		h.by[t] = map[*subscription]struct{}{}
	}
	h.by[t][s] = struct{}{}
}

func (h *Hub) remove(s *subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, s)
	t := s.topic()
	if delete(h.by[t], s); len(h.by[t]) == 0 {
		delete(h.by, t)
	}
}

// sseData is an event that carries its data: "typing" or "chat".
type sseData struct {
	name string
	data []byte
}

func (h *Hub) publish(ev app.Event, all bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.heard != nil {
		h.heard(ev, all)
	}
	if !all && (ev.Forget || len(ev.ForgetOf) > 0) {
		return // for the servers alone (TellForget): no page reads again for it
	}
	h.keep(ev, all, time.Now())
	if ev.Typing != nil || ev.Chat != nil {
		// a hint with data: "正在输入…", which a page that misses it misses
		// for a moment; or which conversation to fetch, which the page also
		// fetches by itself now and then
		d := sseData{name: "typing"}
		if ev.Chat != nil {
			d = sseData{name: "chat"}
			d.data, _ = json.Marshal(ev.Chat)
		} else {
			d.data, _ = json.Marshal(ev.Typing)
		}
		h.near(ev, func(s *subscription) {
			if s.typ != nil && s.mayHear(ev) {
				select {
				case s.typ <- d:
				default:
					if ev.Chat != nil {
						s.n++ // lost: the page reads again at the next heartbeat
					}
				}
			}
		})
		return
	}
	if ev.RiderTalk != 0 {
		for s := range h.by[topic{ofBranch, ev.RiderTalk}] {
			if s.hearsRider(ev) {
				select {
				case s.typ <- sseData{name: "rider-chat", data: []byte("{}")}:
				default:
					s.n++ // lost: the page reads again at the next heartbeat
				}
			}
		}
	}
	tell := func(s *subscription) {
		if s.kick != nil && s.reauthed(ev) {
			select {
			case s.kick <- struct{}{}:
			default:
			}
		}
		if all || s.matches(ev) {
			s.note(ev, all)
			select {
			case s.ch <- struct{}{}:
			default: // a refresh is already pending for this connection
			}
		}
	}
	if !all {
		h.near(ev, tell)
		return
	}
	for s := range h.subs {
		tell(s)
	}
}

// Listen holds a dedicated connection on LISTEN and reconnects forever. It
// must use a direct connection, not a transaction-mode pooler. After every
// reconnect all screens are told to refresh, since hints may have been missed.
func (h *Hub) Listen(ctx context.Context, url string) {
	for ctx.Err() == nil {
		err := h.listenOnce(ctx, url)
		if ctx.Err() != nil {
			return
		}
		log.Printf("sse: listener disconnected: %v; reconnecting", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (h *Hub) listenOnce(ctx context.Context, url string) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer func() {
		// a broken connection is not waited for
		bye, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		_ = conn.Close(bye)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+app.NotifyChannel); err != nil {
		return err
	}
	h.publish(app.Event{}, true)
	h.listens(true)
	defer h.listens(false)
	for {
		wait, done := context.WithTimeout(ctx, h.quiet)
		n, err := conn.WaitForNotification(wait)
		done()
		if n != nil {
			h.came.Add(1)
			var ev app.Event
			if json.Unmarshal([]byte(n.Payload), &ev) == nil {
				h.publish(ev, false)
			}
		}
		if err == nil {
			continue
		}
		if ctx.Err() != nil || !errors.Is(wait.Err(), context.DeadlineExceeded) || conn.IsClosed() {
			return err
		}
		// nothing for a while: is the connection alive at all? One that broke
		// without a word would leave the pages believing that nothing changed
		// (docs/RECOMPUTE_DESIGN.md CF15).
		ask, done := context.WithTimeout(ctx, h.answer)
		err = conn.Ping(ask)
		done()
		if err != nil {
			return fmt.Errorf("no answer on a quiet connection: %w", err)
		}
	}
}

const (
	sseHeartbeat   = 20 * time.Second
	sseMaxLifetime = 30 * time.Minute // forces periodic re-authorisation
)

func (h *Hub) serve(c *gin.Context, sub *subscription) {
	sub.ch = make(chan struct{}, 1)
	sub.kick = make(chan struct{}, 1)
	if sub.typing {
		sub.typ = make(chan sseData, 16)
	}
	h.add(sub)
	defer h.remove(sub)

	w := c.Writer
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	var ready struct {
		Unchanged int `json:"unchanged_s,omitempty"`
		// Chats: this stream also tells of the conversations: web/src/chat.ts
		// does not ask by the clock while it is well (docs/IM_PERF_DESIGN.md LT7)
		Chats bool `json:"chats,omitempty"`
		// Page: this stream says for its page that it is in view (web/src/here.ts)
		Page bool `json:"page,omitempty"`
	}
	if h.unchanged(sub, time.Now()) {
		ready.Unchanged = int(unchangedFor / time.Second)
	}
	ready.Chats, ready.Page = sub.typ != nil, sub.page != ""
	first, _ := json.Marshal(ready)
	_, _ = w.WriteString("retry: 3000\nevent: ready\ndata: " + string(first) + "\n\n")
	w.Flush()

	beat := time.NewTicker(sseHeartbeat)
	defer beat.Stop()
	deadline := time.NewTimer(sseMaxLifetime)
	defer deadline.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.closing:
			return
		case <-deadline.C:
			return
		case <-sub.kick:
			// the page reads everything again once it is back
			_, _ = w.WriteString("event: refresh\ndata: {}\n\n")
			w.Flush()
			return
		case <-sub.ch:
			_, _ = w.WriteString("event: refresh\ndata: " + string(h.told(sub)) + "\n\n")
		case d := <-sub.typ:
			_, _ = w.WriteString("event: " + d.name + "\ndata: " + string(d.data) + "\n\n")
		case <-beat.C:
			// an event, not a comment, so that the page notices when they stop
			_, _ = w.WriteString("event: beat\ndata: " + h.beat(sub) + "\n\n")
		}
		w.Flush()
	}
}
