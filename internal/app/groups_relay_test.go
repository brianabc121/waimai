package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Pre-order relays (docs/CUSTOMER_GROUP_DESIGN.md §10.5, §13,
// docs/PRICING_CHECK.md §3 row 26): an order of a relay is an ordinary
// scheduled order. The relay only says no (over, full, not its time, not a
// member); it never changes an amount, and its list and what is left follow
// the orders through an add-on, a line taken back and a cancel.

type relayCase struct {
	s           *store
	owner       *app.User
	group       int64
	brand       string
	perk        int64
	serve, ends time.Time
}

func newRelay(t *testing.T, cap int) *relayCase {
	t.Helper()
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	s.settings(t, func(in *app.SettingsInput) { in.SchedulingEnabled, in.PrepMinutes = true, 30 })
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	r := &relayCase{s: s, owner: owner, group: id, brand: brand, serve: sf.Slots[12], ends: time.Now().Add(time.Hour)}
	relay := &app.PerkRelay{Title: "周五午市 · 限量", Items: []int64{s.water, s.tea}, Service: "delivery", EndsAt: r.ends, ServeAt: r.serve, Cap: &cap}
	r.perk = sendPerk(t, s, owner, app.GroupPerkIn{Kind: "relay", GroupIDs: []int64{id}, Relay: relay, Note: "要的接龙"}).PerkID
	return r
}

// order places a delivery for the relay's time; relay 0 is an order of no relay.
func (r *relayCase) order(phone string, relay int64, lines []app.QuoteLineInput) (*app.Order, string, error) {
	ctx, s := context.Background(), r.s
	at := r.serve
	q, err := testApp.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: lines, ScheduledFor: &at,
		RelayID: relay}, phone)
	if err != nil {
		return nil, "", err
	}
	p, err := testApp.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "安妮", AddressLine: "1 Main St"})
	if err != nil {
		return nil, "", err
	}
	o, err := testApp.OrderByToken(ctx, p.AccessToken)
	return o, p.AccessToken, err
}

func (r *relayCase) view(t *testing.T, customerID int64) app.PerkView {
	t.Helper()
	vs, err := testApp.GroupPerks(context.Background(), customerID, []int64{r.perk}, "zh")
	noErr(t, err)
	if len(vs) != 1 {
		t.Fatalf("the relay: %+v", vs)
	}
	return vs[0]
}

func TestGroupRelayMoney(t *testing.T) {
	r := newRelay(t, 3)
	s, ctx, a := r.s, context.Background(), testApp
	ann, annPhone := customer(t)
	joinGroup(t, ann, r.brand)
	bob, bobPhone := customer(t)
	joinGroup(t, bob, r.brand)
	_, outsider := customer(t)
	water := func(n int) []app.QuoteLineInput { return []app.QuoteLineInput{{ItemID: s.water, Qty: n}} }

	// it says no, and why
	_, _, err := r.order(outsider, r.perk, water(1))
	wantCode(t, err, "GROUP_PERK_MEMBERS")
	_, _, err = r.order(annPhone, r.perk, []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}})
	wantCode(t, err, "RELAY_EMPTY")
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: water(1), RelayID: r.perk}, annPhone)
	wantCode(t, err, "RELAY_CHANGED") // as soon as possible is not the relay's time
	_, _, err = r.order(annPhone, r.perk, water(4))
	wantCode(t, err, "RELAY_FULL")

	// Ann joins with two waters and a chicken: the same money as the same order of no relay
	cart := []app.QuoteLineInput{{ItemID: s.water, Qty: 2}, {ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}
	o, annTok, err := r.order(annPhone, r.perk, cart)
	noErr(t, err)
	if o.RelayID != r.perk || o.RelayTitle != "周五午市 · 限量" || o.ScheduledFor == nil || !o.ScheduledFor.Equal(r.serve) {
		t.Fatalf("the relay's order: relay %d %q at %v", o.RelayID, o.RelayTitle, o.ScheduledFor)
	}
	checked(t, "接龙单：下单", o.ID)
	plain, _, err := r.order(outsider, 0, cart)
	noErr(t, err)
	if plain.Totals != o.Totals {
		t.Fatalf("a relay changed the money: %+v / %+v", o.Totals, plain.Totals)
	}
	checked(t, "同一购物车不接龙", plain.ID)
	v := r.view(t, ann)
	if v.Kind != "relay" || v.State != "ok" || v.Taken != 2 || v.Left == nil || *v.Left != 1 || !v.Joined || len(v.Lines) != 1 ||
		v.Lines[0].Who != "安**" || v.Lines[0].Goods != "water ×2" || !v.Lines[0].Mine || v.Lines[0].OrderID != 0 || len(v.Options) != 2 ||
		v.Options[0].Price != 3000 || v.Service != "delivery" || v.ServeAt == nil || !v.ServeAt.Equal(r.serve) {
		t.Fatalf("Ann's look: %+v", v)
	}

	// Bob takes the last one; then the relay is full
	_, _, err = r.order(bobPhone, r.perk, water(2))
	wantCode(t, err, "RELAY_FULL")
	bo, bobTok, err := r.order(bobPhone, r.perk, water(1))
	noErr(t, err)
	checked(t, "接龙单：接满", bo.ID)
	if v = r.view(t, bob); v.State != "gone" || *v.Left != 0 || len(v.Lines) != 2 || v.Lines[0].Mine || !v.Lines[1].Mine {
		t.Fatalf("full: %+v", v)
	}
	// an add-on takes no more of the relay's goods once it is full; other goods it may
	tea := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}
	_, err = a.CustomerAddon(ctx, annTok, uniq("k"), app.AddonInput{Items: tea})
	wantCode(t, err, "RELAY_FULL")
	before := o.Totals
	o, err = a.CustomerAddon(ctx, annTok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}})
	noErr(t, err)
	if o.Totals.Subtotal != before.Subtotal+16900 {
		t.Fatalf("the add-on: %+v", o.Totals)
	}
	checked(t, "接龙单：加单（别的商品）", o.ID)

	// one of Ann's waters taken back: one is free again, and her add-on of tea fits
	var waterLine int64
	for _, it := range o.Items {
		if it.ItemID == s.water {
			waterLine = it.ID
		}
	}
	res, err := a.VoidLine(ctx, waterLine, app.VoidInput{Qty: 1, Reason: "顾客不要了", ReasonKind: "customer", ExpectedVersion: o.Version}, s.staff, false)
	noErr(t, err)
	o = res.Order
	checked(t, "接龙单：退货", o.ID)
	if v = r.view(t, ann); v.Taken != 2 || *v.Left != 1 || v.State != "ok" || v.Lines[0].Goods != "water ×1" {
		t.Fatalf("after the void: %+v", v)
	}
	o, err = a.CustomerAddon(ctx, annTok, uniq("k"), app.AddonInput{Items: tea})
	noErr(t, err)
	checked(t, "接龙单：退货后加单", o.ID)
	if v = r.view(t, ann); v.Taken != 3 || v.Lines[0].Goods != "water ×1、tea ×1" {
		t.Fatalf("after the tea: %+v", v)
	}

	// Bob cancels: his line is struck through and his water is free again
	bo, err = a.CustomerCancel(ctx, bobTok)
	noErr(t, err)
	checked(t, "接龙单：取消", bo.ID)
	if v = r.view(t, ann); v.Taken != 2 || *v.Left != 1 || !v.Lines[1].Gone || v.Lines[1].Goods != "water ×1" {
		t.Fatalf("after the cancel: %+v", v)
	}

	// the desk sees the orders themselves
	lines, err := a.RelayOrders(ctx, s.branchID, r.owner, r.perk)
	noErr(t, err)
	if len(lines) != 2 || lines[0].OrderID != o.ID || lines[0].PublicNo == "" || lines[0].Qty != 2 || lines[1].Status != "cancelled" {
		t.Fatalf("the desk's list: %+v", lines)
	}

	// ended: no one joins any more, and the orders keep their money
	total := o.Totals
	noErr(t, a.EndGroupPerk(ctx, s.branchID, r.owner, r.perk))
	_, _, err = r.order(bobPhone, r.perk, water(1))
	wantCode(t, err, "RELAY_ENDED")
	_, err = a.CustomerAddon(ctx, annTok, uniq("k"), app.AddonInput{Items: tea})
	wantCode(t, err, "RELAY_ENDED")
	o, err = a.OrderByToken(ctx, annTok)
	noErr(t, err)
	if o.Totals != total || r.view(t, ann).State != "ended" {
		t.Fatalf("after the end: %+v", o.Totals)
	}
	checked(t, "接龙结束后", o.ID)
}

// A relay as the store sets it: goods without choices, a time the store
// takes scheduled orders for, not on the calendar; it counts as an offer.
func TestGroupRelayRules(t *testing.T) {
	r := newRelay(t, 5)
	s, ctx, a := r.s, context.Background(), testApp
	base := func() *app.PerkRelay {
		return &app.PerkRelay{Title: "周末", Items: []int64{s.water}, Service: "pickup", EndsAt: r.ends, ServeAt: r.serve}
	}
	send := func(rl *app.PerkRelay) error {
		_, err := a.SendGroupPerk(ctx, s.branchID, r.owner, app.GroupPerkIn{Kind: "relay", GroupIDs: []int64{r.group}, Relay: rl})
		return err
	}
	bad := base()
	bad.Items = []int64{s.chicken}
	wantCode(t, send(bad), "RELAY_CHOICES")
	bad = base()
	bad.EndsAt = time.Now().Add(-time.Minute)
	wantCode(t, send(bad), "RELAY_TIME")
	bad = base()
	bad.ServeAt = time.Now().Add(72 * time.Hour)
	wantCode(t, send(bad), "SCHEDULE_INVALID")
	bad = base()
	bad.Service = "dine_in"
	wantCode(t, send(bad), "VALIDATION")
	bad = base()
	bad.Title = ""
	wantCode(t, send(bad), "VALIDATION")
	noErr(t, send(base()))

	// two relays and nothing else: two of the day's offers
	desk, err := a.StoreGroups(ctx, s.branchID, r.owner)
	noErr(t, err)
	for _, g := range desk.Groups {
		if g.ID == r.group && (g.Offers.Sent != 2) {
			t.Fatalf("offers today: %+v", g.Offers)
		}
	}
	_, err = a.SaveGroupSchedule(ctx, s.branchID, r.owner, 0, app.GroupScheduleIn{GroupIDs: []int64{r.group}, At: "10:00",
		Weekdays: []int{1, 2, 3, 4, 5, 6, 7}, What: app.ScheduleWhat{Kind: "perk", Perk: &app.GroupPerkIn{Kind: "relay", Relay: base()}}})
	wantCode(t, err, "SCHEDULE_RELAY")
}
