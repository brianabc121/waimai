package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 客户端下单 off (docs/MERCHANT_FEATURES_DESIGN.md §22.4, GJ30): a customer
// looks at the store's goods but places no order, adds nothing to one they
// have, and the mall does not list the store; an order placed before goes on,
// the staff take and add to orders as before. The money is the order's as
// before: checked after every step (docs/PRICING_CHECK.md §3 row 202).
func TestOnlineOrdersOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	listed := func() string {
		t.Helper()
		m, err := a.AdminMall(ctx)
		noErr(t, err)
		for _, x := range m.Stores {
			if x.ID == s.branchID {
				return x.State
			}
		}
		t.Fatal("the store is not on the platform's mall page")
		return ""
	}
	// in the mall, and its city among those the mall offers
	city := uniq("City")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET city=$2, country_code='PH', country='Philippines', lat=14.6, lng=121.0,
		opened_at=now(), mall_listed=true, mall_hidden=false WHERE id=$1`, s.branchID, city)
	noErr(t, err)
	offered := func() bool {
		t.Helper()
		rs, err := a.MallRegions(ctx)
		noErr(t, err)
		for _, c := range rs {
			for _, x := range c.Cities {
				if x.City == city {
					return true
				}
			}
		}
		return false
	}
	before := listed()
	if before != "no_location" && before != "no_zones" && before != "shown" || !offered() {
		t.Fatalf("in the mall with it on: %s", before) // shown, to customers near it or by city
	}

	// an order the customer has, and a quote still open
	o, tok := s.placeTok(t, "pickup", s.cart())
	checked(t, "the customer's order", o.ID)
	if o.Addon == nil || !o.Addon.Open || o.Addon.CustomerLeft == 0 {
		t.Fatalf("the customer may add to it: %+v", o.Addon)
	}
	q := s.quote(t, "pickup", s.cart())

	// 拼单 is customers ordering together: it goes first (GJ23)
	c, err := a.FeatureOffCheck(ctx, s.branchID, "online_orders")
	noErr(t, err)
	if !c.Stops() || !slices.Equal(c.NeededBy, []string{"group_runs"}) || len(c.Blocks) != 0 {
		t.Fatalf("turning it off with 拼单 on: %+v", c)
	}
	switchModule(t, s.branchID, "group_runs", false)
	switchModule(t, s.branchID, "online_orders", false)

	// ---- off: to look at only
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	if !sf.Branch.OnlineOff || len(sf.Slots) != 0 || len(sf.Categories) == 0 {
		t.Fatalf("the page: off %v, %d slots, %d categories", sf.Branch.OnlineOff, len(sf.Slots), len(sf.Categories))
	}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: s.cart()}, "+639170000001")
	wantCode(t, err, "ONLINE_OFF")
	_, err = a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	wantCode(t, err, "ONLINE_OFF")
	if got := listed(); got != "online_off" || offered() {
		t.Fatalf("in the mall: %s, then %s", before, got)
	}

	// the order placed before: the customer adds nothing, the staff do
	again, err := a.OrderByToken(ctx, tok)
	noErr(t, err)
	noErr(t, a.CustomerOrderView(ctx, again))
	if again.Addon == nil || again.Addon.CustomerLeft != 0 {
		t.Fatalf("the customer's own page still offers 加单: %+v", again.Addon)
	}
	more := []app.QuoteLineInput{{ItemID: s.water, Qty: 1}}
	_, err = a.CustomerAddonQuote(ctx, tok, app.AddonInput{Items: more})
	wantCode(t, err, "ONLINE_OFF")
	_, err = a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: more})
	wantCode(t, err, "ONLINE_OFF")
	o, err = a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	checked(t, "accepted", o.ID)
	o, err = staffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	noErr(t, err)
	checked(t, "the staff added water", o.ID)

	// ---- on again, as before
	switchModule(t, s.branchID, "online_orders", true)
	if got := listed(); got != before || !offered() {
		t.Fatalf("in the mall again: %s, not %s", got, before)
	}
	d := s.place(t, "pickup", s.cart())
	checked(t, "ordered online again", d.ID)
}

// A store that begins to sell goods later gets what a new store that sells
// them starts with; what it was switched before stays (§22.4).
func TestFeaturesOfANewWayToSell(t *testing.T) {
	a, ctx := need(t), context.Background()
	resetPlatformFeatures(ctx, a)
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET service_modes = '{visit}', features_basic = true WHERE id = $1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM branch_features WHERE branch_id = $1`, s.branchID)
	noErr(t, err)
	if got := onKeys(t, a, s.branchID); len(got) != 0 {
		t.Fatalf("a basic salon has on: %v", got)
	}
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit", "pickup"}, s.staff)
	noErr(t, err)
	if got := onKeys(t, a, s.branchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders"}) {
		t.Fatalf("selling goods to pick up: %v", got)
	}
	// it turns one off, then delivers too: its choice stays, 配送 comes on with 员工, which it needs
	switchModule(t, s.branchID, "online_orders", false)
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit", "pickup", "delivery"}, s.staff)
	noErr(t, err)
	if got := onKeys(t, a, s.branchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "own_riders", "staff"}) {
		t.Fatalf("delivering too: %v", got)
	}
}
