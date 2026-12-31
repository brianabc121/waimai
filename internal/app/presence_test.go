package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// TestPresence: the sides of a store's chat, the platform's support, a
// rider's conversation and a second-hand deal see whether the other is
// online, or since when not (docs/IM_UX_DESIGN.md §6.18); a customer can
// hide theirs; someone who blocked the other side is not shown to them.
func TestPresence(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	here := func(away bool, seats ...string) {
		t.Helper()
		app.ForgetPresence()
		noErr(t, a.Here(ctx, seats, away))
	}
	// how long ago a seat said it is here
	ago := func(seat string, d time.Duration) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE presence SET seen_at = now() - make_interval(secs => $2) WHERE seat=$1`, seat, d.Seconds())
		noErr(t, err)
	}
	online := func(what string, p *app.Presence, want bool) {
		t.Helper()
		if p == nil || p.Online != want || time.Since(p.SeenAt) > time.Hour {
			t.Fatalf("%s: want online=%v, got %+v", what, want, p)
		}
	}
	none := func(what string, p *app.Presence) {
		t.Helper()
		if p != nil {
			t.Fatalf("%s: shown %+v", what, p)
		}
	}
	_, err := a.ChatSend(ctx, fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID), nil, app.ChatSendIn{Text: "在吗？", ClientID: uniq("p")})
	noErr(t, err)
	desk := func() *app.Presence {
		t.Helper()
		v, err := a.StoreChatWith(ctx, s.branchID, cid, nil)
		noErr(t, err)
		list, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{})
		noErr(t, err)
		for _, r := range list {
			if r.CustomerID == cid && (r.Presence == nil) != (v.Presence == nil) {
				t.Fatalf("the list and the pane differ: %+v, %+v", r.Presence, v.Presence)
			}
		}
		return v.Presence
	}
	storeSide := func() *app.Presence {
		t.Helper()
		v, err := a.CustomerChat(ctx, cid, s.slug)
		noErr(t, err)
		return v.Presence
	}

	// never seen: nothing to say
	none("the customer before", desk())
	none("the store before", storeSide())

	// the customer's page in view, then put away, then nothing for 90 seconds
	here(false, app.CustomerSeat(cid))
	online("the customer here", desk(), true)
	if p := desk(); p.Who != "" {
		t.Fatalf("a customer is one person: %q", p.Who)
	}
	here(true, app.CustomerSeat(cid))
	online("the customer away", desk(), false)
	here(false, app.CustomerSeat(cid))
	ago(app.CustomerSeat(cid), app.PresenceOnline+5*time.Second)
	if p := desk(); p == nil || p.Online || time.Since(p.SeenAt) < app.PresenceOnline {
		t.Fatalf("silent for 95 seconds: %+v", p)
	}

	// someone at the store who answers customers; a workbench without the
	// desk keeps their own seat only
	here(false, app.UserSeat(s.rider1))
	none("a rider is not the store", storeSide())
	owner := app.StaffSeats(s.rider2, s.branchID, true, false, false)
	here(false, owner...)
	online("the store here", storeSide(), true)
	// one person putting the page away is not the whole store
	here(true, owner...)
	online("the store after one went", storeSide(), true)
	ago(app.StoreSeat(s.branchID, app.DeskChat), 10*time.Minute)
	online("the store long ago", storeSide(), false)

	// the customer hides theirs: the store sees nothing, the platform still does
	here(false, app.CustomerSeat(cid))
	noErr(t, a.SetShowOnline(ctx, cid, false))
	none("hidden from the store", desk())
	sup, err := a.AdminSupportChat(ctx, app.CustomerParty(cid))
	noErr(t, err)
	online("the platform sees a hidden customer", sup.Presence, true)
	set, err := a.MessageSettings(ctx, cid)
	noErr(t, err)
	if set.ShowOnline {
		t.Fatal("message settings: shown")
	}
	noErr(t, a.SetShowOnline(ctx, cid, true))
	online("shown again", desk(), true)

	// the platform, and a store as the platform sees it
	here(false, app.UserSeat(1), app.PlatformSeat)
	v, err := a.SupportOf(ctx, app.StoreParty(s.branchID), false)
	noErr(t, err)
	online("the platform here", v.Presence, true)
	if v.Presence.Who != "support" {
		t.Fatalf("the platform is someone of theirs: %q", v.Presence.Who)
	}
	sup, err = a.AdminSupportChat(ctx, app.StoreParty(s.branchID))
	noErr(t, err)
	none("the store's support desk before", sup.Presence)
	here(false, app.StaffSeats(s.rider2, s.branchID, false, true, false)...)
	sup, err = a.AdminSupportChat(ctx, app.StoreParty(s.branchID))
	noErr(t, err)
	online("the store's support desk", sup.Presence, true)
	if sup.Presence.Who != "store" {
		t.Fatalf("a store is someone of theirs: %q", sup.Presence.Who)
	}

	// the customer's inbox: the store and the platform are online
	_, err = a.ChatSend(ctx, fmt.Sprintf("c_%d", cid), "p_1", nil, app.ChatSendIn{Text: "你好", ClientID: uniq("p")})
	noErr(t, err)
	here(false, owner...)
	in, err := a.CustomerInbox(ctx, cid, nil)
	noErr(t, err)
	kinds := map[string]bool{}
	for _, r := range in.Rows {
		if r.Presence != nil && r.Presence.Online {
			kinds[r.Kind] = true
		}
		if r.Kind == app.InboxSupport && (r.Presence == nil || r.Presence.Who != "support") {
			t.Fatalf("inbox: the platform is someone of theirs: %+v", r.Presence)
		}
	}
	if !kinds[app.InboxStore] || !kinds[app.InboxSupport] {
		t.Fatalf("inbox online: %v", kinds)
	}

	// a store that blocked the customer is not shown to them
	noErr(t, a.BlockChatCustomer(ctx, s.branchID, cid, s.rider2, true))
	none("a store that blocked the customer", storeSide())
	in, err = a.CustomerInbox(ctx, cid, nil)
	noErr(t, err)
	for _, r := range in.Rows {
		if r.Kind == app.InboxStore && r.Presence != nil && r.Presence.Online {
			t.Fatal("inbox: a store that blocked the customer is online")
		}
	}
}

// TestPresenceRiderAndDeal: the customer and the rider of an order; the two
// sides of a second-hand deal, where a customer who hides theirs sees no
// other customer's either.
func TestPresenceRiderAndDeal(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	here := func(away bool, seats ...string) {
		t.Helper()
		app.ForgetPresence()
		noErr(t, a.Here(ctx, seats, away))
	}
	o, cid := riderChatOrder(t, s)
	cu, r1 := app.RiderChatViewer{CustomerID: cid}, app.RiderChatViewer{RiderID: s.rider1}
	view := func(v app.RiderChatViewer) *app.Presence {
		t.Helper()
		out, err := a.RiderChat(ctx, v, o.ID, 0)
		noErr(t, err)
		return out.Presence
	}
	if view(cu) != nil || view(r1) != nil {
		t.Fatal("never seen, yet shown")
	}
	here(false, app.UserSeat(s.rider1))
	here(false, app.CustomerSeat(cid))
	if p := view(cu); p == nil || !p.Online {
		t.Fatalf("the customer sees the rider: %+v", p)
	}
	if p := view(r1); p == nil || !p.Online {
		t.Fatalf("the rider sees the customer: %+v", p)
	}
	// the store's read-only page shows none
	if p := view(app.RiderChatViewer{BranchID: s.branchID}); p != nil {
		t.Fatalf("the store's page: %+v", p)
	}
	in, err := a.CustomerInbox(ctx, cid, nil)
	noErr(t, err)
	found := false
	for _, r := range in.Rows {
		found = found || r.Kind == app.InboxRider && r.Presence != nil && r.Presence.Online
	}
	if !found {
		t.Fatal("inbox: the rider is not online")
	}
	// the rider blocks the customer: the customer no longer sees the rider
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET rider_blocked_at = now() WHERE order_id=$1`, o.ID)
	noErr(t, err)
	if p := view(cu); p != nil {
		t.Fatalf("a rider who blocked the customer: %+v", p)
	}
	if p := view(r1); p == nil {
		t.Fatal("the rider who blocked still sees the customer")
	}

	// a second-hand deal
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	seller := m.seller(t)
	sofa := m.list(t, seller, "布艺沙发")
	buyer, _ := customer(t)
	st, err := a.StartListingDeal(ctx, buyer, sofa.ID, app.DealIn{Body: "还在吗？", ClientID: uniq("p")})
	noErr(t, err)
	deal := func(who int64) *app.Presence {
		t.Helper()
		v, err := a.ListingDealOf(ctx, who, st.ID, 0)
		noErr(t, err)
		return v.Presence
	}
	here(false, app.CustomerSeat(seller))
	here(false, app.CustomerSeat(buyer))
	if p := deal(buyer); p == nil || !p.Online {
		t.Fatalf("the buyer sees the seller: %+v", p)
	}
	if p := deal(seller); p == nil || !p.Online {
		t.Fatalf("the seller sees the buyer: %+v", p)
	}
	in, err = a.CustomerInbox(ctx, buyer, nil)
	noErr(t, err)
	found = false
	for _, r := range in.Rows {
		found = found || r.Kind == app.InboxDeal && r.Presence != nil && r.Presence.Online
	}
	if !found {
		t.Fatal("inbox: the seller is not online")
	}
	// the buyer hides theirs: neither sees the other
	noErr(t, a.SetShowOnline(ctx, buyer, false))
	if p := deal(seller); p != nil {
		t.Fatalf("a hidden buyer: %+v", p)
	}
	if p := deal(buyer); p != nil {
		t.Fatalf("who hides theirs sees no other customer's: %+v", p)
	}
	noErr(t, a.SetShowOnline(ctx, buyer, true))
	// the seller blocks the buyer: the buyer no longer sees the seller
	noErr(t, a.BlockDeal(ctx, app.DealParty{CustomerID: seller}, st.ID, true))
	if p := deal(buyer); p != nil {
		t.Fatalf("a seller who blocked the buyer: %+v", p)
	}
	if p := deal(seller); p == nil {
		t.Fatal("the seller who blocked still sees the buyer")
	}

	inboxShaken(t, cid, app.InboxRider)
	inboxShaken(t, buyer, app.InboxDeal)
	inboxShaken(t, seller, app.InboxDeal)
}

// TestPresenceApplicants: a store's list of applications says whether each
// applicant is online; not one who hides it, nor one who blocked the store.
func TestPresenceApplicants(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	row := func() *app.StoreApplication {
		t.Helper()
		sl, err := testApp.StoreApplications(ctx, s.branchID, "", 0)
		noErr(t, err)
		for _, a := range sl.Applications {
			if a.ID == applied.ID {
				return a
			}
		}
		t.Fatal("the application is not on the list")
		return nil
	}
	if p := row().Presence; p != nil {
		t.Fatalf("never seen: %+v", p)
	}
	app.ForgetPresence()
	noErr(t, testApp.Here(ctx, []string{app.CustomerSeat(cust)}, false))
	if p := row().Presence; p == nil || !p.Online {
		t.Fatalf("the applicant here: %+v", p)
	}
	noErr(t, testApp.SetShowOnline(ctx, cust, false))
	if p := row().Presence; p != nil {
		t.Fatalf("the applicant hides it: %+v", p)
	}
	noErr(t, testApp.SetShowOnline(ctx, cust, true))
	// the store opens it and writes: a conversation, which the applicant blocks
	owner := hireOwner(t, s)
	sa, err := testApp.StoreApplicationOf(ctx, s.branchID, owner.ID, applied.ID)
	noErr(t, err)
	if sa.ThreadID == 0 {
		t.Skip("no conversation yet to block")
	}
	noErr(t, testApp.BlockDeal(ctx, app.DealParty{CustomerID: cust}, sa.ThreadID, true))
	if p := row().Presence; p != nil {
		t.Fatalf("the applicant blocked the store: %+v", p)
	}
}

// TestPresenceOfOrder: beside "联系顾客" in the order popup, whether the
// customer has an account, and online or when they were.
func TestPresenceOfOrder(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	guest := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	oc, err := testApp.OrderCustomerPresence(ctx, s.branchID, guest.ID, nil)
	noErr(t, err)
	if oc.Registered || oc.Presence != nil {
		t.Fatalf("an order without an account: %+v", oc)
	}
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	cid, _ := customer(t)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cid)
	noErr(t, err)
	oc, err = testApp.OrderCustomerPresence(ctx, s.branchID, o.ID, nil)
	noErr(t, err)
	if !oc.Registered || oc.Presence != nil {
		t.Fatalf("an account never seen: %+v", oc)
	}
	app.ForgetPresence()
	noErr(t, testApp.Here(ctx, []string{app.CustomerSeat(cid)}, false))
	oc, err = testApp.OrderCustomerPresence(ctx, s.branchID, o.ID, nil)
	noErr(t, err)
	if !oc.Registered || oc.Presence == nil || !oc.Presence.Online {
		t.Fatalf("the customer here: %+v", oc)
	}
	// hidden: only that they have an account
	noErr(t, testApp.SetShowOnline(ctx, cid, false))
	oc, err = testApp.OrderCustomerPresence(ctx, s.branchID, o.ID, nil)
	noErr(t, err)
	if !oc.Registered || oc.Presence != nil {
		t.Fatalf("the customer hides it: %+v", oc)
	}
	// another store's order is not found
	other := newStore(t, true)
	_, err = testApp.OrderCustomerPresence(ctx, other.branchID, o.ID, nil)
	if err == nil {
		t.Fatal("another store's order")
	}
}

// TestPresenceByStream: while a page's event stream is open the server says
// for it that it is in view, for as long as the page itself said so within
// PresenceSaid; a page that went away is not brought back by its stream
// (docs/IM_PERF_DESIGN.md LT11).
func TestPresenceByStream(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	seat := app.CustomerSeat(cid)
	phone, laptop := app.PageKey(seat, "phone"), app.PageKey(seat, "laptop")
	here := func(seats []string, page string, away bool) {
		t.Helper()
		app.ForgetPresence()
		noErr(t, a.HereOn(ctx, seats, page, away))
	}
	still := func(pages ...string) {
		t.Helper()
		noErr(t, a.StillHere(ctx, pages))
	}
	// everything of these seats was that long ago
	pass := func(d time.Duration, seats ...string) {
		t.Helper()
		for _, q := range []string{`UPDATE presence SET seen_at = seen_at - $2::interval WHERE seat = ANY($1)`,
			`UPDATE presence_pages SET seen_at = seen_at - $2::interval, said_at = said_at - $2::interval WHERE seat = ANY($1)`} {
			_, err := a.DB.Exec(ctx, q, seats, d)
			noErr(t, err)
		}
	}
	online := func(what, seat string, want bool) {
		t.Helper()
		var on bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT NOT away AND seen_at > now() - make_interval(secs => $2) FROM presence WHERE seat=$1), false)`,
			seat, app.PresenceOnline.Seconds()).Scan(&on))
		if on != want {
			t.Fatalf("%s: online %v, want %v", what, on, want)
		}
	}

	still(phone)
	online("a stream of a page that never said it is in view", seat, false)
	here([]string{seat}, "phone", false)
	for range 2 {
		pass(80*time.Second, seat)
		still(phone, app.PageKey(app.CustomerSeat(cid+1), "phone"))
		online("the stream says it", seat, true)
	}
	pass(80*time.Second, seat)
	still(phone)
	online("80 seconds since, and the page silent for four minutes", seat, true)
	pass(20*time.Second, seat)
	still(phone)
	online("the page silent for longer: the stream is not believed", seat, false)

	// the page goes out of view, its stream stays open
	here([]string{seat}, "phone", false)
	here([]string{seat}, "phone", true)
	still(phone)
	online("away with the stream open", seat, false)
	// one of two pages goes: the other's stream keeps the person there
	here([]string{seat}, "phone", false)
	here([]string{seat}, "laptop", false)
	pass(80*time.Second, seat)
	still(phone, laptop)
	here([]string{seat}, "phone", true)
	online("the laptop is still there", seat, true)
	pass(80*time.Second, seat)
	still(phone, laptop)
	online("by its stream", seat, true)

	// at the store the shared seats too, of what the person may answer
	owner, desk, support := app.UserSeat(s.rider2), app.StoreSeat(s.branchID, app.DeskChat), app.StoreSeat(s.branchID, app.DeskSupport)
	page := app.PageKey(owner, "office")
	here(app.StaffSeats(s.rider2, s.branchID, true, true, false), "office", false)
	pass(80*time.Second, owner, desk, support)
	still(page)
	pass(80*time.Second, owner, desk, support)
	online("the store by its stream", desk, true)
	// they may no longer answer the platform's messages
	here(app.StaffSeats(s.rider2, s.branchID, true, false, false), "office", false)
	pass(80*time.Second, owner, desk, support)
	still(page)
	online("the store", desk, true)
	online("not for the platform's messages", support, false)
	here(app.StaffSeats(s.rider2, s.branchID, true, false, false), "office", true)
	pass(100*time.Second, owner, desk, support)
	still(page)
	online("the back office was closed", desk, false)

	// a page's name is only its person's: nobody keeps, or ends, another's
	if app.PageKey(desk, "office") != "" || app.PageKey(seat, "") != "" || app.PageKey(seat, string(make([]byte, 200))) != "" {
		t.Fatal("a page without a person, a name, or with one too long")
	}
	other, _ := customer(t)
	here([]string{seat}, "phone", false)
	here([]string{app.CustomerSeat(other)}, "phone", true)
	pass(80*time.Second, seat)
	still(app.PageKey(app.CustomerSeat(other), "phone"))
	pass(20*time.Second, seat)
	online("another customer's page of the same name", seat, false)
}
