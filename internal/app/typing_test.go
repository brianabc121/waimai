package app_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// hearTyping listens as the live streams do and passes on the "正在输入…"
// hints.
func hearTyping(t *testing.T) func(time.Duration) *app.Event {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	noErr(t, err)
	_, err = conn.Exec(ctx, "LISTEN "+app.NotifyChannel)
	noErr(t, err)
	ch := make(chan app.Event, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			n, err := conn.WaitForNotification(ctx)
			if err != nil {
				return
			}
			var ev app.Event
			// only what this test makes: another package's test may write too
			if json.Unmarshal([]byte(n.Payload), &ev) == nil && ev.Typing != nil && ev.Typing.Kind != app.InboxStore && ev.Typing.Kind != app.InboxSupport {
				ch <- ev
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done; conn.Close(context.Background()) })
	return func(d time.Duration) *app.Event {
		select {
		case ev := <-ch:
			return &ev
		case <-time.After(d):
			return nil
		}
	}
}

// TestTypingRiderAndDeal: the customer and the rider of an order, and the
// two sides of a second-hand deal, hear each other write; nobody else does.
func TestTypingRiderAndDeal(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	heard := hearTyping(t)
	o, cid := riderChatOrder(t, s)

	noErr(t, a.RiderChatTyping(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID))
	ev := heard(3 * time.Second)
	if ev == nil || len(ev.RiderIDs) != 1 || ev.RiderIDs[0] != s.rider1 || ev.CustomerID != 0 ||
		ev.Typing.Kind != app.InboxRider || ev.Typing.ID != o.ID || ev.Typing.Who != "customer" {
		t.Fatalf("rider heard %+v", ev)
	}
	noErr(t, a.RiderChatTyping(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID))
	ev = heard(3 * time.Second)
	// the customer's page knows the order by its number, never by our running id
	if ev == nil || ev.CustomerID != cid || len(ev.RiderIDs) != 0 || ev.Typing.Who != "rider" || ev.Typing.ID != 0 || ev.Typing.No != o.OrderNo {
		t.Fatalf("customer heard %+v", ev)
	}
	// another rider, another customer: not theirs
	wantCode(t, a.RiderChatTyping(ctx, app.RiderChatViewer{RiderID: s.rider2}, o.ID), "NOT_FOUND")
	wantCode(t, a.RiderChatTyping(ctx, app.RiderChatViewer{CustomerID: cid + 999}, o.ID), "NOT_FOUND")
	// the store's page only reads
	noErr(t, a.RiderChatTyping(ctx, app.RiderChatViewer{BranchID: s.branchID}, o.ID))
	if ev := heard(500 * time.Millisecond); ev != nil && ev.Typing.Kind == app.InboxRider && ev.Typing.ID == o.ID {
		t.Fatalf("from the store's page: %+v", ev)
	}
	// the customer's inbox names the conversation by the order; said again at once, nothing new goes
	time.Sleep(app.TypingGap)
	noErr(t, a.CustomerTyping(ctx, cid, app.InboxRider, o.ID))
	if ev := heard(3 * time.Second); ev == nil || ev.Typing.ID != o.ID {
		t.Fatalf("rider heard %+v", ev)
	}
	noErr(t, a.CustomerTyping(ctx, cid, app.InboxRider, o.ID))
	if ev := heard(500 * time.Millisecond); ev != nil {
		t.Fatalf("said twice within a moment: %+v", ev)
	}

	// a second-hand deal
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	seller := m.seller(t)
	sofa := m.list(t, seller, "布艺沙发")
	buyer, _ := customer(t)
	st, err := a.StartListingDeal(ctx, buyer, sofa.ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)
	thread := st.ID
	noErr(t, a.CustomerTyping(ctx, buyer, app.InboxDeal, thread))
	ev = heard(3 * time.Second)
	if ev == nil || ev.CustomerID != seller || ev.Typing.Kind != app.InboxDeal || ev.Typing.ID != thread || ev.Typing.Who != "customer" {
		t.Fatalf("seller heard %+v", ev)
	}
	noErr(t, a.DealTyping(ctx, app.DealParty{CustomerID: seller}, thread))
	ev = heard(3 * time.Second)
	if ev == nil || ev.CustomerID != buyer || ev.Typing.ID != thread {
		t.Fatalf("buyer heard %+v", ev)
	}
	stranger, _ := customer(t)
	wantCode(t, a.DealTyping(ctx, app.DealParty{CustomerID: stranger}, thread), "DEAL_NOT_FOUND")
	// a conversation that closed has no typing
	_, err = a.DB.Exec(ctx, `UPDATE deal_threads SET closes_at = now() - interval '1 minute' WHERE id=$1`, thread)
	noErr(t, err)
	time.Sleep(app.TypingGap)
	noErr(t, a.DealTyping(ctx, app.DealParty{CustomerID: buyer}, thread))
	if ev := heard(time.Second); ev != nil {
		t.Fatalf("a closed conversation: %+v", ev)
	}
}
