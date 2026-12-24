package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A 商家拼单 sent to the fan groups (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ10,
// SJ13, docs/PRICING_CHECK.md §3 row 142): one of the groups' perks, an
// offer, never scheduled; its card reads the run as it is now and ends with
// it. The card changes no amount: an order from it is the run's order, and
// a run to everyone's own address (what the pre-order relays became, Q8)
// costs what the same cart costs outside it (SJ-S6, worked out by hand in
// PRICING_CHECK.md §4).

// ownRun is a run to everyone's own address at r.serve, of rice and tea only.
func (r *runShop) ownRun(t *testing.T, more func(*app.GroupRunIn)) *app.GroupRun {
	t.Helper()
	in := app.GroupRunIn{Mode: "own", ServeAt: r.serve, Items: []app.GroupRunItemIn{{ItemID: r.rice}, {ItemID: r.tea}}, Note: "周五午市"}
	if more != nil {
		more(&in)
	}
	run, err := testApp.StartGroupRun(context.Background(), r.branchID, r.owner, in)
	noErr(t, err)
	return run
}

// ownQuote prices lines for a delivery to the store's area, in the run or not (run 0).
func (r *runShop) ownQuote(phone string, run int64, lines ...app.QuoteLineInput) (*app.Quote, error) {
	coupons := []int64{}
	return testApp.CreateQuote(context.Background(), r.slug, app.QuoteInput{GroupRun: run, ServiceType: "delivery", ZoneID: &r.zoneID,
		Items: lines, CouponIDs: &coupons}, phone)
}

// ownPlace places an order of the run to the customer's address.
func (r *runShop) ownPlace(t *testing.T, phone string, run int64, lines ...app.QuoteLineInput) *app.Order {
	t.Helper()
	ctx := context.Background()
	q, err := r.ownQuote(phone, run, lines...)
	noErr(t, err)
	p, err := testApp.PlaceOrder(ctx, r.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	o, err := testApp.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != q.Totals.Total {
		t.Fatalf("placed %d, quoted %d", o.Totals.Total, q.Totals.Total)
	}
	checked(t, "placed", o.ID)
	return o
}

func TestGroupRunPerk(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	gid, brandCode, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	ann, annPhone := customer(t)
	joinGroup(t, ann, brandCode)
	run := r.ownRun(t, func(in *app.GroupRunIn) { two := 2; in.MaxOrders = &two })

	// what it refuses: no run, a run of another store, one closed; never scheduled
	_, err := a.SendGroupPerk(ctx, r.branchID, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}})
	wantCode(t, err, "VALIDATION")
	other := newRunShop(t)
	elsewhere := other.drop(t, nil)
	_, err = a.SendGroupPerk(ctx, r.branchID, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: elsewhere.ID})
	wantCode(t, err, "RUN_NOT_FOUND")
	_, err = a.SaveGroupSchedule(ctx, r.branchID, r.owner, 0, app.GroupScheduleIn{GroupIDs: []int64{gid}, At: "11:00", Weekdays: []int{1, 2, 3, 4, 5},
		What: app.ScheduleWhat{Kind: "perk", Perk: &app.GroupPerkIn{Kind: "run", RunID: run.ID}}})
	wantCode(t, err, "SCHEDULE_RUN")

	// sent: the card in the group is the run as it is, an offer of the day
	out := sendPerk(t, r.store, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: run.ID, Note: "要的点卡片"})
	if len(out.Sent) != 1 || out.Sent[0] != gid {
		t.Fatalf("sent to %v", out.Sent)
	}
	m := perkMsg(t, ann, gid, out.PerkID)
	v := m.Perk
	if v.Kind != "run" || v.State != "ok" || v.Run == nil || v.Run.ID != run.ID || v.Run.Code != run.Code || v.Run.Mode != "own" ||
		v.Run.Orders != 0 || v.Run.MaxOrders == nil || *v.Run.MaxOrders != 2 || v.Run.Status != "open" || v.Run.MyRunNo != 0 ||
		len(v.Run.Goods) != 2 || v.Run.Goods[0] != "卤肉饭" || v.Run.Goods[1] != "珍珠奶茶" || !v.Run.ServeAt.Equal(run.ServeAt) || m.Body != "要的点卡片" {
		t.Fatalf("the card: %s", toJSON(t, m))
	}
	var offer bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT offer FROM chat_group_messages WHERE perk_id=$1`, out.PerkID).Scan(&offer))
	if !offer {
		t.Fatalf("a run's card is one of the day's offers")
	}
	// it ends with the run, not by itself
	wantCode(t, a.EndGroupPerk(ctx, r.branchID, r.owner, out.PerkID), "RUN_PERK_ENDS")

	// Ann orders from it: the card has her order and her number; the group's page lists it
	o := r.ownPlace(t, annPhone, run.ID, runLine(r.rice, 1))
	if o.GroupRunID != run.ID {
		t.Fatalf("Ann's order is not of the run: %d", o.GroupRunID)
	}
	v = perkMsg(t, ann, gid, out.PerkID).Perk
	if v.State != "ok" || v.Run.Orders != 1 || v.Run.MyRunNo != 1 {
		t.Fatalf("after Ann's order: %s", toJSON(t, v))
	}
	home, err := a.GroupHomeOf(ctx, ann, gid, "zh")
	noErr(t, err)
	if len(home.Perks) != 1 || home.Perks[0].ID != out.PerkID {
		t.Fatalf("the group's page: %s", toJSON(t, home.Perks))
	}
	_, bobPhone := customer(t)
	r.ownPlace(t, bobPhone, run.ID, runLine(r.rice, 1), runLine(r.tea, 1))
	if v = perkMsg(t, ann, gid, out.PerkID).Perk; v.State != "gone" || v.Run.Orders != 2 {
		t.Fatalf("full: %s", toJSON(t, v))
	}

	// closed now: the card reads closed with its orders, the perk ended, the group's page lists it no more
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if v = perkMsg(t, ann, gid, out.PerkID).Perk; v.State != "ended" || v.Run.Status != "closed" || v.Run.Orders != 2 || v.Run.MyRunNo != 1 {
		t.Fatalf("closed: %s", toJSON(t, v))
	}
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM group_perks WHERE id=$1`, out.PerkID).Scan(&st))
	home, err = a.GroupHomeOf(ctx, ann, gid, "zh")
	noErr(t, err)
	if st != "ended" || len(home.Perks) != 0 {
		t.Fatalf("closed: the perk is %s, the group's page lists %d", st, len(home.Perks))
	}
	noErr(t, a.EndGroupPerk(ctx, r.branchID, r.owner, out.PerkID)) // ended already: nothing to do

	// a closed run is not sent again; one called off reads so on its card
	_, err = a.SendGroupPerk(ctx, r.branchID, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: run.ID})
	wantCode(t, err, "RUN_CLOSED")
	second := r.ownRun(t, func(in *app.GroupRunIn) { in.ServeAt = r.serve.Add(time.Hour) })
	out2 := sendPerk(t, r.store, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: second.ID})
	_, err = a.CancelGroupRun(ctx, r.branchID, second.ID, r.owner, "下雨")
	noErr(t, err)
	if v = perkMsg(t, ann, gid, out2.PerkID).Perk; v.State != "ended" || v.Run.Status != "cancelled" {
		t.Fatalf("called off: %s", toJSON(t, v))
	}
}

// SJ-S6 (docs/PRICING_CHECK.md §4): a run to everyone's own address keeps
// the area's fee 49.00 and minimum 150.00; the same cart in it and not in it
// costs the same, line by line.
func TestGroupRunSampleSJS6(t *testing.T) {
	r := newRunShop(t)
	run := r.ownRun(t, nil)
	_, phone := customer(t)

	// 珍珠奶茶 90.00 alone is below the area's minimum 150.00: not the run's 0
	_, err := r.ownQuote(phone, run.ID, runLine(r.tea, 1))
	wantCode(t, err, "BELOW_MINIMUM")

	// 卤肉饭 150.00 + 珍珠奶茶 90.00 = 240.00; the area's delivery 49.00: 289.00
	cart := []app.QuoteLineInput{runLine(r.rice, 1), runLine(r.tea, 1)}
	q, err := r.ownQuote(phone, run.ID, cart...)
	noErr(t, err)
	if q.Totals.Subtotal != 24000 || q.Totals.DeliveryFee != 4900 || q.Totals.Discount != 0 || q.Totals.Total != 28900 || q.Run == nil || q.Run.ID != run.ID {
		t.Fatalf("SJ-S6: %+v; by hand 240.00 + 49.00 = 289.00", q.Totals)
	}
	plain, err := r.ownQuote(phone, 0, cart...)
	noErr(t, err)
	if plain.Totals != q.Totals {
		t.Fatalf("SJ-S6: in the run %+v, not in it %+v", q.Totals, plain.Totals)
	}
	o := r.ownPlace(t, phone, run.ID, cart...)
	if o.Totals.Total != 28900 || o.Totals.DeliveryFee != 4900 || o.ServiceType != "delivery" || o.ScheduledFor == nil || !o.ScheduledFor.Equal(run.ServeAt) {
		t.Fatalf("SJ-S6 placed: %+v at %v", o.Totals, o.ScheduledFor)
	}
	checked(t, "SJ-S6 送到各自地址", o.ID)
}
