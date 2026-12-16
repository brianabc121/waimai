package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The cash tables of the countries and what the customer says they will pay
// with (docs/CASH_CHANGE_DESIGN.md §5.1, §5.3, §6, batch 2 above;
// docs/PRICING_CHECK.md LQ7, sample LQ-S9). Every number was worked out by
// hand; every step of an order is checked.

// TestCashRules: the platform keeps one table a country; nothing of it
// counts for the stores until it is checked.
func TestCashRules(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	ph, err := a.CashRuleOf(ctx, "ph")
	noErr(t, err)
	if ph == nil || ph.Verified || ph.Currency != "PHP" || !slices.Equal(ph.Notes, []int64{5000, 10000, 20000, 50000, 100000}) ||
		ph.MinUnit != 100 || ph.Rounding != "down" || !slices.Equal(ph.BigNotes, []int64{100000, 50000}) {
		t.Fatalf("PH, first version: %+v", ph)
	}
	// the other tests see PH as it came
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `UPDATE cash_rules SET notes=$2, coins=$3, min_unit=$4, rounding=$5,
			big_notes=$6, float_suggest=$7, habit=$8, verified_by=NULL, verified_at=NULL WHERE country=$1`,
			"PH", ph.Notes, ph.Coins, ph.MinUnit, ph.Rounding, ph.BigNotes, ph.FloatSuggest, ph.Habit)
		noErr(t, err)
	})
	p := newPickShop(t)
	rs, err := a.CashRules(ctx)
	noErr(t, err)
	var listed *app.CashRule
	for _, r := range rs {
		if r.Country == "PH" {
			listed = r
		}
	}
	if listed == nil || listed.Stores < 1 || len(rs) < 30 {
		t.Fatalf("the list: %d countries, PH %+v", len(rs), listed)
	}

	// not checked: no notes for the store, no rounding
	br, err := a.BranchCashRule(ctx, p.branchID)
	noErr(t, err)
	if br.Country != "PH" || br.Currency != "PHP" || len(br.Notes) != 0 || br.Rounding != "none" || br.Verified {
		t.Fatalf("store's table before the check: %+v", br)
	}

	good := app.CashRuleInput{Notes: []int64{50000, 5000, 10000, 5000, 20000, 100000}, Coins: []int64{100, 500, 1000, 2000},
		MinUnit: 100, Rounding: "down", BigNotes: []int64{100000, 50000}, FloatSuggest: 100000, Habit: "  不凑整  ", Verified: true}
	bad := func(country string, change func(in *app.CashRuleInput)) {
		t.Helper()
		in := good
		in.Notes, in.Coins, in.BigNotes = slices.Clone(good.Notes), slices.Clone(good.Coins), slices.Clone(good.BigNotes)
		if change != nil {
			change(&in)
		}
		_, err := a.SaveCashRule(ctx, admin, country, in)
		wantCode(t, err, "VALIDATION")
	}
	bad("P1", nil)
	bad("XX", nil) // no money known there
	bad("PH", func(in *app.CashRuleInput) { in.Notes = nil })
	bad("PH", func(in *app.CashRuleInput) { in.Notes = []int64{5000, 0} })
	bad("PH", func(in *app.CashRuleInput) { in.Coins = []int64{-100} })
	bad("PH", func(in *app.CashRuleInput) { in.BigNotes = []int64{30000} })
	bad("PH", func(in *app.CashRuleInput) { in.MinUnit = 0 })
	bad("PH", func(in *app.CashRuleInput) { in.MinUnit = 6000 }) // more than the smallest note, 50.00
	bad("PH", func(in *app.CashRuleInput) { in.Rounding = "up" })
	bad("PH", func(in *app.CashRuleInput) { in.FloatSuggest = -1 })

	r, err := a.SaveCashRule(ctx, admin, " ph ", good)
	noErr(t, err)
	if !r.Verified || r.VerifiedAt == nil || r.VerifiedBy == "" || !slices.Equal(r.Notes, []int64{5000, 10000, 20000, 50000, 100000}) ||
		!slices.Equal(r.BigNotes, []int64{100000, 50000}) || r.Habit != "不凑整" || r.FloatSuggest != 100000 {
		t.Fatalf("saved, checked: %+v", r)
	}
	var audits int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE admin_id=$1 AND action='cash_rule.saved'
		AND detail->>'country'='PH'`, admin.ID).Scan(&audits))
	if audits < 1 {
		t.Fatal("not written down")
	}
	br, err = a.BranchCashRule(ctx, p.branchID)
	noErr(t, err)
	if !br.Verified || !slices.Equal(br.Notes, []int64{5000, 10000, 20000, 50000, 100000}) || br.Rounding != "down" || br.MinUnit != 100 ||
		br.VerifiedBy != "" {
		t.Fatalf("store's table once checked: %+v", br)
	}
	// a store keeping another money than its country's: not its table
	q := newPickShop(t)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='USD' WHERE id=$1`, q.branchID)
	noErr(t, err)
	br, err = a.BranchCashRule(ctx, q.branchID)
	noErr(t, err)
	if len(br.Notes) != 0 || br.Rounding != "none" || br.Currency != "USD" {
		t.Fatalf("a store in dollars in PH: %+v", br)
	}
	// saved without the tick: not checked any more
	good.Verified = false
	r, err = a.SaveCashRule(ctx, admin, "PH", good)
	noErr(t, err)
	if r.Verified || r.VerifiedAt != nil {
		t.Fatalf("saved, not checked: %+v", r)
	}
	br, err = a.BranchCashRule(ctx, p.branchID)
	noErr(t, err)
	if len(br.Notes) != 0 || br.Rounding != "none" {
		t.Fatalf("store's table after the check was taken away: %+v", br)
	}
	_, err = a.BranchCashRule(ctx, -1)
	wantCode(t, err, "NOT_FOUND")
}

// LQ-S9 (LQ7, GZ9): what the customer says they pay with is in no amount; the
// rider takes 430.00 after a fee typed on the way and is told the customer's
// ₱400 is 30.00 short.
func TestPricingSampleLQS9_TenderShort(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	place := func(svc string, tender int64, pay int64) (*app.Order, error) {
		t.Helper()
		at := g.cbd()
		phone := fmt.Sprintf("+63918%07d", seq.Add(1)%10000000)
		in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0],
			Lng: &at[1], PinSource: "staff"}, ServiceType: svc, Accept: true, Items: []app.StaffLine{{ItemID: g.set, Qty: 1}},
			CashTender: &tender}
		if pay != 0 {
			in.Pay = &app.PayInput{Type: "online", ChannelID: pay}
		}
		out, err := a.PlaceStaffOrder(ctx, g.branchID, g.staff, uniq("k"), in)
		if err != nil {
			return nil, err
		}
		return out.Order, nil
	}

	// less than the 399.00 to take: refused, with what is due
	_, err := place("delivery", 39000, 0)
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "TENDER_SHORT" || fmt.Sprint(ae.Details.(map[string]any)["due"]) != "39900" {
		t.Fatalf("₱390 for ₱399: %v", err)
	}
	// a pickup is paid at the counter
	_, err = place("pickup", 40000, 0)
	wantCode(t, err, "VALIDATION")
	// paid in advance: nothing to take, nothing kept
	ch := payPH(t, g.store)
	o, err := place("delivery", 40000, ch)
	noErr(t, err)
	if o.CashTender != nil || o.Totals.Total != 39900 {
		t.Fatalf("paid in advance: tender %v total %d", o.CashTender, o.Totals.Total)
	}

	// ₱400 for 380 − 30 + 49 = 399.00: kept, in no amount
	o, err = place("delivery", 40000, 0)
	noErr(t, err)
	if o.CashTender == nil || *o.CashTender != 40000 || o.Totals.Total != 39900 || o.Due != 39900 {
		t.Fatalf("placed: tender %v total %d due %d; hand-worked ₱400 said, 399.00 to take", o.CashTender, o.Totals.Total, o.Due)
	}
	checked(t, "LQ-S9 placed", o.ID)
	o = g.readyAndOut(t, o)
	checked(t, "LQ-S9 on the way", o.ID)

	// moved on the way at a fee of 80.00 typed: 380 − 30 + 80 = 430.00; the ₱400 stays
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)), g.staff)
	noErr(t, err)
	if o.Totals.Total != 43000 || o.Due != 43000 || o.CashTender == nil || *o.CashTender != 40000 {
		t.Fatalf("moved: total %d due %d tender %v; hand-worked 430.00, ₱400 still said", o.Totals.Total, o.Due, o.CashTender)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 3100 {
		t.Fatalf("ledger %s %d, hand-worked address +31.00", kind, delta)
	}
	checked(t, "LQ-S9 moved, fee typed", o.ID)
	var short int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint = $1
		AND payload->'message'->>'title_key' = 'sys.push.rider.tender_short' AND payload->'message'->>'body' LIKE '%💵 ₱430'`,
		g.rider1).Scan(&short))
	if short != 1 {
		t.Fatalf("the rider was told the customer's cash is short %d times", short)
	}

	// the customer only had the ₱400: 400.00 taken of 430.00, 30.00 short (P2)
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 40000, nil, 43000)
	noErr(t, err)
	var due, got int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT amount_due, amount_collected FROM cash_collections WHERE order_id=$1`, o.ID).Scan(&due, &got))
	if due != 43000 || got != 40000 || o.PaymentStatus == "paid" {
		t.Fatalf("delivered: due %d collected %d payment %s; hand-worked 430.00, 400.00, not paid", due, got, o.PaymentStatus)
	}
	checked(t, "LQ-S9 delivered short", o.ID)
}

// TestCashTenderCustomer: the customer's own order keeps their word; lower
// the amount on the way and the rider is told the usual way.
func TestCashTenderCustomer(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	home := g.saveAt(t, cust, phone, "Home", g.cbd())
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &home,
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
	noErr(t, err)
	_, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CashTender: i64(39800)})
	wantCode(t, err, "TENDER_SHORT")
	q, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &home,
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
	noErr(t, err)
	out, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CashTender: i64(100000)})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, out.AccessToken)
	noErr(t, err)
	if o.CashTender == nil || *o.CashTender != 100000 || o.Totals.Total != 39900 {
		t.Fatalf("placed: tender %v total %d; hand-worked ₱1,000 said, 399.00", o.CashTender, o.Totals.Total)
	}
	checked(t, "customer's ₱1,000", o.ID)
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	o = g.readyAndOut(t, o)
	o, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000, Reason: "送晚了"}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 36400 || *o.CashTender != 100000 {
		t.Fatalf("10%% off on the way: %d, tender %v; hand-worked 364.00, ₱1,000 still", o.Totals.Total, o.CashTender)
	}
	checked(t, "customer's order lower on the way", o.ID)
	var told, short int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE payload->'message'->>'title_key' = 'sys.push.rider.amount_changed'),
			count(*) FILTER (WHERE payload->'message'->>'title_key' = 'sys.push.rider.tender_short')
		FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint = $1`, g.rider1).Scan(&told, &short))
	if told != 1 || short != 0 {
		t.Fatalf("pushes: amount changed %d, short %d", told, short)
	}
}
