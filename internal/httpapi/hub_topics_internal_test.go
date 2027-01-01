package httpapi

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// tellEachAsked is Hub.publish as it was before the hub kept its connections
// by what they hear about: every one is asked whether the hint is for it.
func tellEachAsked(h *Hub, ev app.Event, all bool) {
	if !all && (ev.Forget || len(ev.ForgetOf) > 0) {
		return
	}
	say := func(ch chan struct{}) {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	if ev.Typing != nil || ev.Chat != nil {
		d := sseData{name: "typing"}
		if ev.Chat != nil {
			d = sseData{name: "chat"}
			d.data, _ = json.Marshal(ev.Chat)
		} else {
			d.data, _ = json.Marshal(ev.Typing)
		}
		for s := range h.subs {
			if s.typ != nil && s.mayHear(ev) {
				select {
				case s.typ <- d:
				default:
					if ev.Chat != nil {
						s.n++
					}
				}
			}
		}
		return
	}
	for s := range h.subs {
		if ev.RiderTalk != 0 && s.riderTalk && s.branch == ev.RiderTalk && s.typ != nil {
			select {
			case s.typ <- sseData{name: "rider-chat", data: []byte("{}")}:
			default:
				s.n++ // lost: the heartbeat's count says so (review 1184f67 B28b-4)
			}
		}
		if s.kick != nil && s.reauthed(ev) {
			say(s.kick)
		}
		if all || s.matches(ev) {
			s.note(ev, all)
			say(s.ch)
		}
	}
}

// anyPage is a page of any kind there is, of one of a few of each.
func anyPage(r *rand.Rand) subscription {
	id := 1 + r.Int64N(4)
	yes := func() bool { return r.IntN(2) == 0 }
	switch r.IntN(9) {
	case 0:
		return subscription{platform: true, typing: true}
	case 1: // a screen of the store: the queue's, a table's
		return subscription{branch: id}
	case 2, 3: // its back office
		s := subscription{branch: id, typing: true, scoped: true, orders: yes(), chat: yes(), support: yes(), hire: yes(), house: yes(), riderTalk: yes(), user: 1 + r.Int64N(4)}
		if yes() {
			s.brands = []int64{1 + r.Int64N(3)}
		}
		return s
	case 4:
		return subscription{order: id}
	case 5:
		return subscription{customer: id, typing: true}
	case 6:
		return subscription{group: id, member: 1 + r.Int64N(4)}
	case 7:
		return subscription{groupBranch: id}
	}
	return subscription{rider: id, typing: true}
}

// anyHint is a hint of any kind there is, for one or some of the same few.
func anyHint(r *rand.Rand) (ev app.Event, all bool) {
	id := func() int64 { return r.Int64N(5) } // 0: none
	some := func() (out []int64) {
		for range r.IntN(4) {
			out = append(out, 1+r.Int64N(4)) // one may be named twice
		}
		return out
	}
	yes := func(n int) bool { return r.IntN(n) == 0 }
	if yes(2) {
		ev.BranchID = id()
	}
	if yes(2) {
		ev.OrderID = id()
	}
	if yes(3) {
		ev.CustomerID = id()
	}
	if yes(3) {
		ev.RiderIDs = some()
	}
	if yes(4) {
		ev.GroupID, ev.GroupFor = id(), some()
	}
	if yes(4) {
		ev.GroupBranch = id()
	}
	ev.Platform = yes(5)
	if yes(2) {
		ev.Conv = []string{"store:3", "support", "hiring:2", "house:1", "deal:4", "notices"}[r.IntN(6)]
	}
	if yes(6) {
		ev.RiderTalk = id()
	}
	if yes(8) {
		ev.Reauth, ev.ReauthAll = some(), yes(3)
	}
	ev.Brand = r.Int64N(4)
	switch kinds := []string{app.InboxStore, app.InboxSupport, app.InboxJob, app.InboxRider}; r.IntN(10) {
	case 0:
		ev.Typing = &app.Typing{Kind: kinds[r.IntN(4)]}
	case 1:
		ev.Chat = &app.ChatHint{To: []string{"b_1", "s_1", "c_1", "p_1"}[r.IntN(4)], Peer: "c_2"}
	case 2:
		ev.Forget = yes(3)
	}
	return ev, yes(40)
}

// docs/IM_PERF_DESIGN.md LT15: a hub that keeps its connections by what they
// hear about tells exactly those, of exactly what, that one asking each of
// them does: pages of every kind come and go, some read and some lag behind,
// and hints of every kind are sent.
func TestHubTellsTheSamePages(t *testing.T) {
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 1))
	now, before := NewHub(), NewHub()
	type pair struct{ a, b *subscription }
	var open []pair
	told := map[string]int{}
	for i := range 8000 {
		if n := len(open); n < 40 || n < 120 && r.IntN(3) == 0 {
			s := anyPage(r)
			with := func() *subscription {
				c := s
				c.ch, c.kick = make(chan struct{}, 1), make(chan struct{}, 1)
				if c.typing {
					c.typ = make(chan sseData, 2)
				}
				return &c
			}
			p := pair{with(), with()}
			now.add(p.a)
			before.add(p.b)
			open = append(open, p)
		} else if r.IntN(3) == 0 {
			k := r.IntN(n)
			now.remove(open[k].a)
			before.remove(open[k].b)
			open = slices.Delete(open, k, k+1)
		}
		ev, all := anyHint(r)
		now.publish(ev, all)
		tellEachAsked(before, ev, all)
		for _, p := range open {
			if len(p.a.ch) != len(p.b.ch) || len(p.a.kick) != len(p.b.kick) || len(p.a.typ) != len(p.b.typ) || p.a.n != p.b.n || p.a.all != p.b.all ||
				!reflect.DeepEqual(p.a.changed, p.b.changed) || !reflect.DeepEqual(p.a.convs, p.b.convs) {
				t.Fatalf("seed %d, hint %d %+v (all: %v):\nthe page %+v\nasked it is %+v", seed, i, ev, all, *p.a, *p.b)
			}
			if r.IntN(3) != 0 {
				continue
			}
			// the page takes what waits for it
			for len(p.a.typ) > 0 {
				if x, y := <-p.a.typ, <-p.b.typ; x.name != y.name || string(x.data) != string(y.data) {
					t.Fatalf("seed %d, hint %d: %s %s, asked it is %s %s", seed, i, x.name, x.data, y.name, y.data)
				} else {
					told[x.name]++
				}
			}
			if len(p.a.kick) > 0 {
				<-p.a.kick
				<-p.b.kick
				told["kick"]++
			}
			if len(p.a.ch) > 0 {
				<-p.a.ch
				<-p.b.ch
				if x, y := now.told(p.a), before.told(p.b); string(x) != string(y) {
					t.Fatalf("seed %d, hint %d: told %s, asked it is %s", seed, i, x, y)
				}
				told[fmt.Sprint("refresh of ", p.a.topic().kind)]++
			}
		}
	}
	// it did come to every kind of page, and of hint
	for _, k := range []string{"typing", "chat", "rider-chat", "kick"} {
		if told[k] < 20 {
			t.Errorf("seed %d: %s was told %d times: %v", seed, k, told[k], told)
		}
	}
	for k := ofRider; k <= ofGroupBranch; k++ {
		if told[fmt.Sprint("refresh of ", k)] < 20 {
			t.Errorf("seed %d: pages of kind %d were told %v", seed, k, told)
		}
	}
	for len(open) > 0 {
		now.remove(open[0].a)
		open = open[1:]
	}
	if len(now.subs) != 0 || len(now.by) != 0 {
		t.Errorf("after the last page closed %d are kept, by %d topics", len(now.subs), len(now.by))
	}
}

// crowded is a hub with as many pages open as a big city's evening: most are
// customers', some of them in one group, the rest stores' and riders'.
func crowded(pages int) *Hub {
	h := NewHub()
	for i := range int64(pages) {
		s := &subscription{ch: make(chan struct{}, 1)}
		switch {
		case i%10 == 9:
			s.branch, s.scoped, s.chat, s.orders = 1+i/50, true, true, true
		case i%10 == 8:
			s.rider = 1 + i
		case i < 2000:
			s.group, s.member = 7, 1+i
		default:
			s.customer = 1 + i
		}
		h.add(s)
	}
	return h
}

// A hint for one customer asks that customer's pages and nobody else's,
// however many are open.
func TestHubAsksOnlyTheirPages(t *testing.T) {
	h := crowded(50000)
	asked := func(ev app.Event) (n int) {
		h.near(ev, func(*subscription) { n++ })
		return n
	}
	if n := asked(app.Event{CustomerID: 20003}); n != 1 {
		t.Errorf("a customer's hint: %d pages asked", n)
	}
	if n := asked(app.Event{BranchID: 5, OrderID: 9, RiderIDs: []int64{9, 9}}); n != 6 {
		t.Errorf("an order's hint, 5 pages of the store and its rider's: %d pages asked", n)
	}
	if n := asked(app.Event{GroupID: 7}); n != 1600 {
		t.Errorf("a group's hint, 1600 in it: %d pages asked", n)
	}
}

// go test -bench Hub -run '^$' ./internal/httpapi
func BenchmarkHub50000(b *testing.B) {
	h, ev := crowded(50000), app.Event{CustomerID: 20003, Conv: "store:1"}
	b.Run("by topic", func(b *testing.B) {
		for b.Loop() {
			h.publish(ev, false)
		}
	})
	b.Run("each asked", func(b *testing.B) {
		for b.Loop() {
			tellEachAsked(h, ev, false)
		}
	})
}
