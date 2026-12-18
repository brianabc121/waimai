package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the code added from e9affd2 to 4985cb9, first batch of
// fixes: the dispatch desk and the cash (brian 2026-12-17, every finding
// fixed as recommended). Every number here was worked out by hand
// (docs/PRICING_CHECK.md PS-S7); never copy a number from the program's
// output into this file. Every step of an order is checked. Each test
// failed before the fix.

// PS-S7 (C-3, C-4): an order of nothing goes with a courier and is
// delivered by it; one with 0.30 left that cash takes to 0 does not go.
func TestPricingSamplePSS7_CourierNothingDue(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()

	// F 251.00 + 49.00 = 300.00 cash on delivery; the owner treats them
	// before it leaves: to pay 0.00, 300.00 taken off
	o := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	o, err := a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{Mode: "set_total", Amount: 0, Reason: "老板请客"}, p.staff)
	noErr(t, err)
	if o.Totals.Total != 0 || o.Totals.RoundOff != 30000 || o.PaymentStatus != "unpaid" || o.Due != 0 {
		t.Fatalf("treated: %d off %d %s due %d; hand-worked 0.00, 300.00 off, unpaid, 0 at the door", o.Totals.Total,
			o.Totals.RoundOff, o.PaymentStatus, o.Due)
	}
	checked(t, "PS-S7 treated", o.ID)
	o, err = checkedCourier(a, ctx, o.ID, lalamove("LLM-0", 9000), p.staff)
	noErr(t, err)
	checked(t, "PS-S7 with the courier", o.ID)
	// delivered by the courier: paid, nothing taken (it was NOT_PAID)
	o, err = a.CourierDone(ctx, o.ID, p.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" || o.Totals.Total != 0 {
		t.Fatalf("delivered: %s %s %d; hand-worked delivered, paid, 0.00", o.FulfillmentStatus, o.PaymentStatus, o.Totals.Total)
	}
	if c := cashOf(t, p.branchID, o.ID); c != nil {
		t.Fatalf("cash recorded for an order of nothing: %+v", c)
	}
	checked(t, "PS-S7 delivered by the courier", o.ID)

	// C 199.50 + 49.00 = 248.50, 248.20 of it from the store balance: 0.30
	// left at the door, in cash to ₱1 down 0.00 (LQ4)
	cashRuleOn(t, 100, "down")
	cust, phone := p.withBalanceOf(t, 24820)
	at := p.cbd()
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: p.c, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	c, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	c, err = a.Accept(ctx, c.ID, 0, p.staff)
	noErr(t, err)
	c = p.packed(t, c)
	c, err = a.GetOrder(ctx, c.ID)
	noErr(t, err)
	if c.Totals.Total != 24850 || c.CreditPaid != 24820 || c.Due != 30 || c.CashDue == nil || *c.CashDue != 0 ||
		creditAt(t, cust, p.branchID) != 0 {
		t.Fatalf("C: %d, balance %d, due %d, cash %v; hand-worked 248.50, 248.20, 0.30, 0.00", c.Totals.Total, c.CreditPaid,
			c.Due, c.CashDue)
	}
	checked(t, "PS-S7 C packed", c.ID)
	if _, mid, _ := boardCash(t, p.branchID, p.rider1); mid != 0 {
		t.Fatalf("waiting: %d at the door; hand-worked 0.00 in cash", mid)
	}
	// a courier takes nothing: 0.30 is not paid (brian 2026-12-17: the
	// courier goes by what is left unrounded, PS5)
	_, err = checkedCourier(a, ctx, c.ID, lalamove("LLM-1", 9000), p.staff)
	wantCode(t, err, "NOT_PAID")
	// a rider takes 0.00 in cash: 248.20 to pay, 0.30 rounded off
	c, err = a.AssignRider(ctx, c.ID, p.rider1, p.staff)
	noErr(t, err)
	c, err = checkedPickup(a, ctx, c.Delivery.ID, p.rider1)
	noErr(t, err)
	c, err = a.RiderDeliver(ctx, c.Delivery.ID, p.rider1, 0)
	noErr(t, err)
	if c.PaymentStatus != "paid" || c.Totals.Total != 24820 || c.Totals.CashRound != 30 {
		t.Fatalf("C by a rider: %s %d round %d; hand-worked paid, 248.20, 0.30", c.PaymentStatus, c.Totals.Total, c.Totals.CashRound)
	}
	if cc := cashOf(t, p.branchID, c.ID); cc == nil || cc.AmountDue != 0 || cc.AmountCollected != 0 {
		t.Fatalf("C's cash: %+v; hand-worked 0.00", cc)
	}
	checked(t, "PS-S7 C delivered by a rider", c.ID)
	walletClean(t)
}

// C-5: an order closed while a courier has it (a lost parcel's claim paid
// out) calls the courier off; the courier can neither deliver nor bring
// back a closed order.
func TestReview4985CourierOfAClosedOrder(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := p.withBalanceOf(t, 30000)
	at := p.cbd()
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: p.c, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	o, err = a.Accept(ctx, o.ID, 0, p.staff)
	noErr(t, err)
	o = p.packed(t, o)
	o, err = checkedCourier(a, ctx, o.ID, lalamove("LLM-5", 9000), p.staff)
	noErr(t, err)
	checked(t, "C-5 with the courier", o.ID)

	o, err = a.CloseForTest(ctx, o.ID, "parcel_lost", p.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || creditAt(t, cust, p.branchID) != 30000 {
		t.Fatalf("closed: %s, balance %d; hand-worked cancelled, 300.00 back", o.AcceptanceStatus, creditAt(t, cust, p.branchID))
	}
	checked(t, "C-5 closed", o.ID)
	var status string
	var fee int64
	var ended bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, fee, ended_at IS NOT NULL FROM courier_jobs WHERE order_id=$1`, o.ID).
		Scan(&status, &fee, &ended))
	if status != "cancelled" || !ended || fee != 9000 {
		t.Fatalf("the courier: %s ended %v fee %d; called off, the fee as typed", status, ended, fee)
	}
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if b.Couriers[o.ID] != nil {
		t.Fatal("a closed order's courier still on the board")
	}
	if d := auditOf(t, o.ID, "order.cancelled"); d["courier_cancelled"] != true {
		t.Fatalf("the close does not say the courier was called off: %+v", d)
	}
	_, err = a.CourierCancel(ctx, o.ID, nil, "", p.staff)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.CourierDone(ctx, o.ID, p.staff)
	wantCode(t, err, "INVALID_STATE")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.FulfillmentStatus == "awaiting_handoff" {
		t.Fatalf("the closed order moved: %s %s", o.AcceptanceStatus, o.FulfillmentStatus)
	}
	checked(t, "C-5 after", o.ID)
	walletClean(t)
}

// C-6: a handover taken back before the rider left (UndoHandoff) keeps the
// rider's turn: only how long one waited counts (brian 2026-12-17).
func TestReview4985UndoKeepsTurn(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	const lat, lng = 14.55, 121.02
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3 WHERE id=$1`, s.branchID, lat, lng)
	noErr(t, err)
	now := time.Now()
	for _, id := range []int64{s.rider1, s.rider2} {
		_, err = a.SetDuty(ctx, id, true, "")
		noErr(t, err)
		_, err = a.ReportLocations(ctx, id, []app.LocationPoint{{Lat: lat, Lng: lng, At: now}})
		noErr(t, err)
	}
	// R1 came on an hour ago, R2 half an hour ago: R1 is next
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '60 minutes' WHERE user_id=$1`, s.rider1)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '30 minutes' WHERE user_id=$1`, s.rider2)
	noErr(t, err)
	next := func(step string) app.QueuedRider {
		t.Helper()
		q, _, err := a.RiderQueue(ctx, s.branchID)
		noErr(t, err)
		for _, r := range q {
			if r.Next {
				return r
			}
		}
		t.Fatalf("%s: nobody next", step)
		return app.QueuedRider{}
	}
	if r := next("before"); r.ID != s.rider1 {
		t.Fatalf("before: %s next", r.DisplayName)
	}
	o := s.packed(t, s.rider1)
	o, err = checkedHandoff(a, ctx, o.ID, s.staff)
	noErr(t, err)
	_, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	r := next("after the handover was taken back")
	if r.ID != s.rider1 || r.Since == nil || time.Since(*r.Since) < 59*time.Minute {
		t.Fatalf("after the undo: %s next, waiting since %v; R1, an hour", r.DisplayName, r.Since)
	}
}

// C-1: the same batch sent again with its key answers with the orders, as
// the first time did.
func TestReview4985AssignAgainAnswers(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	var picks []app.DispatchPick
	for range 2 {
		o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		readyPack(t, o, s.staff)
		picks = append(picks, app.DispatchPick{ID: o.ID})
	}
	key := uniq("k")
	in := app.DispatchAssign{RiderID: s.rider1, Orders: picks}
	for _, step := range []string{"first", "again"} {
		got, err := a.BatchAssign(ctx, s.branchID, key, in, s.staff)
		noErr(t, err)
		if len(got) != 2 || got[0].Delivery == nil || got[0].Delivery.RiderID != s.rider1 || got[1].Delivery == nil {
			t.Fatalf("%s: %d orders answered", step, len(got))
		}
	}
}

// C-2: the desk's settings are all checked before any is written: one
// refused leaves every one as it was.
func TestReview4985SettingsAtOnce(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	audits := func() int {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE branch_id=$1
			AND action IN ('dispatch.float_settings', 'dispatch.trip_max', 'dispatch.busy_minutes')`, s.branchID).Scan(&n))
		return n
	}
	float := app.FloatSettingsInput{Default: i64(50000), Return: "trip"}
	_, err := a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{Float: &float, TripMax: intp(50)}, s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{TripMax: intp(4), BusyMinutes: []int{30, 0, 10, 20}}, s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{}, s.staff)
	wantCode(t, err, "VALIDATION")
	fs, err := a.FloatSettingsOf(ctx, s.branchID)
	noErr(t, err)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if fs.Own != nil || fs.Return != "shift" || b.TripMax != app.TripMaxDefault || b.Busy.Minutes[0] != -15 || audits() != 0 {
		t.Fatalf("refused, yet written: float %v %s, trip %d, busy %v, %d audits", fs.Own, fs.Return, b.TripMax, b.Busy.Minutes, audits())
	}
	// all three right: all three written
	got, err := a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{Float: &float, TripMax: intp(4),
		BusyMinutes: []int{-10, 0, 20, 40}}, s.staff)
	noErr(t, err)
	b, err = a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if got == nil || got.Own == nil || *got.Own != 50000 || got.Return != "trip" || b.TripMax != 4 || b.Busy.Minutes[3] != 40 || audits() != 3 {
		t.Fatalf("written: float %+v, trip %d, busy %v, %d audits", got, b.TripMax, b.Busy.Minutes, audits())
	}
}

// B2-1: an order whose amounts do not price again (the money check's R2,
// here a line changed behind the program's back) takes no cash, with a
// code the staff is told; a rider back at the store has the rest of the
// trip recorded and that one passed over.
func TestReview4985MoneyCheckPassedOver(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oa, ob, oc, _ := p.threeOut(t)
	cashRuleOn(t, 100, "down")
	// C's line 0.10 more than the order says: written wrong before
	_, err := a.DB.Exec(ctx, `UPDATE order_items SET line_total = line_total + 10 WHERE order_id=$1`, oc.ID)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `UPDATE order_items SET line_total = line_total - 10 WHERE order_id=$1`, oc.ID)
		noErr(t, err)
	})
	// the rider at the door: refused with a code, nothing taken
	_, err = a.RiderDeliver(ctx, oc.Delivery.ID, p.rider1, 14800)
	wantCode(t, err, "MONEY_CHECK")
	// the desk confirms the trip: A and B recorded, C passed over
	key := uniq("k")
	in := app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: oa.ID, Outcome: "delivered", Due: 37900, Collected: 37900},
		{OrderID: ob.ID, Outcome: "delivered", Due: 0},
		{OrderID: oc.ID, Outcome: "delivered", Due: 14800, Collected: 14800},
	}}
	for _, step := range []string{"first", "again"} {
		res, err := a.RiderBack(ctx, p.branchID, p.rider1, key, in, p.staff)
		noErr(t, err)
		if len(res.Skipped) != 1 || res.Skipped[0].OrderID != oc.ID || res.Skipped[0].PublicNo != oc.PublicNo ||
			res.Skipped[0].Code != "MONEY_CHECK" {
			t.Fatalf("%s: passed over %+v; hand-worked C", step, res.Skipped)
		}
		if res.Owed != 37900 {
			t.Fatalf("%s: Jun holds %d; hand-worked 379.00 (A alone)", step, res.Owed)
		}
	}
	for _, o := range []*app.Order{oa, ob} {
		got, err := a.GetOrder(ctx, o.ID)
		noErr(t, err)
		if got.FulfillmentStatus != "delivered" || got.PaymentStatus != "paid" {
			t.Fatalf("%s: %s %s", got.PublicNo, got.FulfillmentStatus, got.PaymentStatus)
		}
		checked(t, "B2-1 recorded", o.ID)
	}
	if cc := cashOf(t, p.branchID, oa.ID); cc == nil || cc.AmountCollected != 37900 {
		t.Fatalf("A's cash: %+v; hand-worked 379.00", cc)
	}
	c, err := a.GetOrder(ctx, oc.ID)
	noErr(t, err)
	if c.FulfillmentStatus != "out_for_delivery" || c.PaymentStatus != "unpaid" || c.Totals.CashRound != 0 || cashOf(t, p.branchID, oc.ID) != nil {
		t.Fatalf("C moved: %s %s round %d", c.FulfillmentStatus, c.PaymentStatus, c.Totals.CashRound)
	}
	// C alone: refused as one, named
	_, err = a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: oc.ID, Outcome: "delivered", Due: 14800, Collected: 14800}}}, p.staff)
	wantCode(t, err, "MONEY_CHECK")
	if d := detailOf(t, err); d["public_no"] != oc.PublicNo {
		t.Fatalf("the refusal names C: %+v", d)
	}
}

// B-1, B-2: a country's table saved without its big notes keeps none; a
// store taken down, or of a merchant taken down, has no table to show.
func TestReview4985CashRuleEdges(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	jp, err := a.CashRuleOf(ctx, "JP")
	noErr(t, err)
	if jp == nil {
		t.Fatal("no table for JP")
	}
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `UPDATE cash_rules SET notes=$2, coins=$3, min_unit=$4, rounding=$5,
			big_notes=$6, float_suggest=$7, habit=$8, verified_by=NULL, verified_at=NULL WHERE country=$1`,
			"JP", jp.Notes, jp.Coins, jp.MinUnit, jp.Rounding, jp.BigNotes, jp.FloatSuggest, jp.Habit)
		noErr(t, err)
	})
	r, err := a.SaveCashRule(ctx, admin, "JP", app.CashRuleInput{Notes: jp.Notes, Coins: jp.Coins, MinUnit: jp.MinUnit,
		Rounding: jp.Rounding, FloatSuggest: jp.FloatSuggest, Habit: jp.Habit})
	noErr(t, err)
	if r.BigNotes == nil || len(r.BigNotes) != 0 {
		t.Fatalf("big notes left out: %v", r.BigNotes)
	}

	p := newPickShop(t)
	_, err = a.BranchCashRule(ctx, p.branchID)
	noErr(t, err)
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, p.branchID).Scan(&merchant))
	_, err = a.DB.Exec(ctx, `UPDATE branches SET deleted_at = now() WHERE id=$1`, p.branchID)
	noErr(t, err)
	_, err = a.BranchCashRule(ctx, p.branchID)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET deleted_at = NULL WHERE id=$1`, p.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET deleted_at = now() WHERE id=$1`, merchant)
	noErr(t, err)
	_, err = a.BranchCashRule(ctx, p.branchID)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET deleted_at = NULL WHERE id=$1`, merchant)
	noErr(t, err)
}

func intp(n int) *int { return &n }
