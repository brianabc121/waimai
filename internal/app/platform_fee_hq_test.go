package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The fourth batch of the platform's fee (docs/PLATFORM_FEE_DESIGN.md
// §13.4): what the head office reads, what the store's link page and the
// last step of opening a store say of the rates, the fee on the open API's
// order, and where the orders are placed. Nothing here books anything new;
// the head office paying is B-S79 (TestBalanceSampleFeeHeadOffice).

// What the link page and the last step of opening a store say: the rates
// the server has, for the kind of order the store takes.
//
//	the platform's: mall 5%, the store's own link 0.5%, entered by the store 0
//	the merchant is given 3% for mall orders of goods: lower, so from now
func TestPlatformFeeRatesSaid(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	r, err := a.FeeLinkRates(ctx, s.branchID)
	noErr(t, err)
	if *r != (app.FeeLinkRates{Kind: "goods", Mall: 500, Web: 50, Own: 0}) {
		t.Fatalf("the store's rates: %+v", r)
	}
	bp := 300
	_, err = a.SaveFeeRate(ctx, adminActor(t), uniq("k"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods"}, Source: "mall", RateBP: &bp})
	noErr(t, err)
	r, err = a.FeeLinkRates(ctx, s.branchID)
	noErr(t, err)
	if *r != (app.FeeLinkRates{Kind: "goods", Mall: 300, Web: 50, Own: 0}) {
		t.Fatalf("with the merchant's own rate: %+v", r)
	}
	// a store not opened yet has no rate of its own; the kind follows how it will sell
	for _, c := range []struct {
		modes []string
		kind  string
	}{{nil, "goods"}, {[]string{"delivery", "pickup"}, "goods"}, {[]string{"visit"}, "service"}, {[]string{"home"}, "service"},
		{[]string{"parcel"}, "parcel"}, {[]string{"pickup", "visit"}, "goods"}, {[]string{"hire"}, "goods"}} {
		r, err := a.FeeSignupRates(ctx, " ph ", c.modes)
		noErr(t, err)
		if *r != (app.FeeLinkRates{Kind: c.kind, Mall: 500, Web: 50, Own: 0}) {
			t.Fatalf("a store to be opened selling %v: %+v", c.modes, r)
		}
	}
}

// A place made free to win its first stores (docs/PLATFORM_FEE_DESIGN.md
// §4.13, brian 2026-12-29): the last step of opening a store says "free",
// and until when when a rate saved already ends it. No amount is worked
// out here: only which rate counts when, by fee_rate_at.
//
//	the merchant's own 0% on mall orders for 30 days, the link's 0.5% still: not free
//	and 0% on link orders for 20 days: free, until the 20th day (the link's 0.5% again)
//	a country's 0% on both, no end saved: free, no day
//	the country's mall rate back to the platform's 5% in 90 days: free until then
//	the country's link 0% alone: not free (the mall's 5%), no day
func TestPlatformFeeFreeUntil(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	near := func(at *time.Time, want time.Time) bool { return at != nil && at.Sub(want).Abs() < time.Second }
	zero := 0
	mallEnd, webEnd := time.Now().Add(30*24*time.Hour), time.Now().Add(20*24*time.Hour)
	_, err := a.SaveFeeRate(ctx, admin, uniq("k"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods"}, Source: "mall", RateBP: &zero, EndsAt: &mallEnd})
	noErr(t, err)
	r, err := a.FeeLinkRates(ctx, s.branchID)
	noErr(t, err)
	if *r != (app.FeeLinkRates{Kind: "goods", Mall: 0, Web: 50, Own: 0}) {
		t.Fatalf("the mall free, the link not: %+v", r)
	}
	_, err = a.SaveFeeRate(ctx, admin, uniq("k"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods"}, Source: "web", RateBP: &zero, EndsAt: &webEnd})
	noErr(t, err)
	r, err = a.FeeLinkRates(ctx, s.branchID)
	noErr(t, err)
	if r.Mall != 0 || r.Web != 0 || !near(r.FreeUntil, webEnd) {
		t.Fatalf("free until the link's 0%% runs out (%s): %+v, until %v", webEnd, r, r.FreeUntil)
	}

	// a country's rates are the whole test database's: saved in a
	// transaction that is rolled back
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	set := func(source string, bp *int, in time.Duration) {
		t.Helper()
		_, err := tx.Exec(ctx, `INSERT INTO fee_rates (scope, country, kind, source, rate_bp, starts_at, note)
			VALUES ('country', 'TH', 'goods', $1, $2, now() + make_interval(secs => $3), 'test')`, source, bp, in.Seconds())
		noErr(t, err)
	}
	said := func() *app.FeeLinkRates {
		t.Helper()
		r, err := app.FeeSignupRatesTx(ctx, tx, "TH", []string{"delivery"})
		noErr(t, err)
		return r
	}
	set("web", &zero, 0)
	if r := said(); r.Mall != 500 || r.Web != 0 || r.FreeUntil != nil {
		t.Fatalf("the link free, the mall not: %+v", r)
	}
	set("mall", &zero, 0)
	if r := said(); r.Mall != 0 || r.Web != 0 || r.Own != 0 || r.FreeUntil != nil {
		t.Fatalf("free, no end saved: %+v, until %v", r, r.FreeUntil)
	}
	set("mall", nil, 90*24*time.Hour)
	var begin time.Time
	noErr(t, tx.QueryRow(ctx, `SELECT now() + interval '90 days'`).Scan(&begin))
	if r := said(); r.Mall != 0 || r.Web != 0 || !near(r.FreeUntil, begin) {
		t.Fatalf("free until the mall's 5%% again (%s): %+v, until %v", begin, r, r.FreeUntil)
	}
	// elsewhere nothing changed
	if r, err := app.FeeSignupRatesTx(ctx, tx, "PH", nil); err != nil || r.Mall != 500 || r.Web != 50 || r.FreeUntil != nil {
		t.Fatalf("PH: %+v %v", r, err)
	}
}

// The open API's order carries its fee (§4.14): what it would be charged
// while it waits, what it was charged once handed over.
//
//	a mall pickup of 240.00: 240.00 × 5% = 12.00
func TestPlatformFeeOnOpenOrder(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	o := s.waiting(t, 24000)
	_, m, err := a.OpenOrder(ctx, o.ID)
	noErr(t, err)
	if f := m.Fee; f == nil || f.State != "estimate" || f.Source != "mall" || f.RateBP != 500 || f.Base != 24000 || f.Fee != 1200 ||
		f.Charged != 0 || f.ChargedAt != nil || f.Currency != "PHP" {
		t.Fatalf("while it waits: %+v", m.Fee)
	}
	o = finishPickup(t, o, s.staff)
	checked(t, "picked up", o.ID)
	_, m, err = a.OpenOrder(ctx, o.ID)
	noErr(t, err)
	if f := m.Fee; f == nil || f.State != "charged" || f.Base != 24000 || f.Fee != 1200 || f.Charged != 1200 || f.Returned != 0 || f.ChargedAt == nil {
		t.Fatalf("handed over: %+v", m.Fee)
	}
	// the page of the store's orders reads the same, in one go
	_, metas, _, err := a.OpenOrders(ctx, app.OpenOrderQuery{BranchID: s.branchID, CreatedFrom: time.Now().Add(-time.Hour),
		CreatedTo: time.Now().Add(time.Hour)})
	noErr(t, err)
	if f := metas[o.ID].Fee; f == nil || f.State != "charged" || f.Fee != 1200 {
		t.Fatalf("in the list: %+v", metas[o.ID])
	}
	// and the store's own page of the order, which the two share
	f, err := a.OrderFeeOf(ctx, s.branchID, o.ID)
	noErr(t, err)
	if f == nil || f.State != m.Fee.State || f.Base != m.Fee.Base || f.Fee != m.Fee.Fee || f.Charged != m.Fee.Charged ||
		f.ChargedAt == nil || !f.ChargedAt.Equal(*m.Fee.ChargedAt) {
		t.Fatalf("the store's page of the order: %+v, the open API: %+v", f, m.Fee)
	}
	if f, err := a.OrderFeeOf(ctx, plainFeeStore(t, nil).branchID, o.ID); err != nil || f != nil {
		t.Fatalf("another store read the order's fee: %+v %v", f, err)
	}
	s.owes(t, "one mall order", 1200)
}

// Where a merchant's orders are placed, the last days against the days
// before (Q5, §13.4). Counts and the orders' totals, nothing booked.
//
//	40 days ago: two mall pickups, 100.00 and 200.00
//	today: one mall pickup of 300.00, two on the store's own link, 50.00 and 70.00
//	30 days: now 1 mall (300.00) and 2 link (120.00), the mall 1 / 3 = 33%; before 2 mall (300.00), 100%: down 67 points
//	90 days: all five now, 3 mall (600.00) of 5: 60%; nothing before
//	7 days: the same now as 30 days; nothing in the 7 days before
func TestPlatformFeeSources(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	old := []int64{s.pickup(t, false, 10000).ID, s.pickup(t, false, 20000).ID}
	// the two were completed long ago: put back when the test is over, so
	// that nothing else reads orders completed before they were placed
	_, err := a.DB.Exec(ctx, `UPDATE orders SET completed_at = completed_at - interval '40 days' WHERE id = ANY($1)`, old)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE orders SET completed_at = completed_at + interval '40 days' WHERE id = ANY($1)`, old)
	})
	s.pickup(t, false, 30000)
	s.pickup(t, true, 5000)
	s.pickup(t, true, 7000)
	waiting := s.waiting(t, 90000) // not completed: not counted
	_, name := merchantOf(t, s.branchID)

	row := func(days int) (*app.FeeSourceBoard, app.FeeSourceRow) {
		t.Helper()
		b, err := a.AdminFeeSources(ctx, days, name)
		noErr(t, err)
		for _, r := range b.Rows {
			if r.MerchantID == s.merchantID {
				return b, r
			}
		}
		t.Fatalf("the merchant is not listed for %d days: %+v", days, b.Rows)
		return nil, app.FeeSourceRow{}
	}
	share := func(c app.FeeSourceCount) int {
		if c.MallShare == nil {
			return -1
		}
		return *c.MallShare
	}
	counts := func(c app.FeeSourceCount) [7]int64 {
		return [7]int64{int64(c.Mall), c.MallAmount, int64(c.Web), c.WebAmount, int64(c.Own), int64(c.Apps), int64(share(c))}
	}
	b, r := row(0) // 30 days when not said
	if b.Days != 30 || b.MinMall != 10 || b.DropPoints != 20 || r.Currency != "PHP" || r.Stores != 1 ||
		counts(r.Now) != [7]int64{1, 30000, 2, 12000, 0, 0, 33} || counts(r.Before) != [7]int64{2, 30000, 0, 0, 0, 0, 100} ||
		r.Drop == nil || *r.Drop != 67 || r.Watch {
		t.Fatalf("30 days: %+v (%d days)", r, b.Days)
	}
	if _, r := row(90); counts(r.Now) != [7]int64{3, 60000, 2, 12000, 0, 0, 60} || counts(r.Before) != [7]int64{0, 0, 0, 0, 0, 0, -1} || r.Drop != nil || r.Watch {
		t.Fatalf("90 days: %+v", r)
	}
	if _, r := row(7); counts(r.Now) != [7]int64{1, 30000, 2, 12000, 0, 0, 33} || counts(r.Before) != [7]int64{0, 0, 0, 0, 0, 0, -1} || r.Drop != nil {
		t.Fatalf("7 days: %+v", r)
	}
	_, err = a.AdminFeeSources(ctx, 5, "")
	wantCode(t, err, "VALIDATION")
	if b, err := a.AdminFeeSources(ctx, 30, uniq("nobody")); err != nil || len(b.Rows) != 0 || b.Watched != 0 {
		t.Fatalf("a name nobody has: %+v %v", b, err)
	}
	finishPickup(t, waiting, s.staff)
	if _, r := row(30); counts(r.Now) != [7]int64{2, 120000, 2, 12000, 0, 0, 50} {
		t.Fatalf("with the order handed over: %+v", r.Now)
	}
}
