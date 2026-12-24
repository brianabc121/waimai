package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// The platform's fee on orders (docs/PLATFORM_FEE_DESIGN.md; rules FW1–FW11
// of docs/PRICING_CHECK.md §2, W63, W64 of docs/BALANCE_CHECK.md §3). The
// amounts are the hand-worked samples FW-S1 – FW-S10 of PRICING_CHECK.md §4:
// worked by hand there, not read off the program.

// feeStore is 马卡蒂小馆 of the samples: no tax, no table service charge,
// packaging 10.00, delivery 49.00; rice 120.00 and noodles 130.00.
type feeStore struct {
	*store
	merchantID   int64
	rice, noodle int64
}

func newFeeStore(t *testing.T) *feeStore {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := &feeStore{store: newStore(t, false)}
	s.settings(t, func(in *app.SettingsInput) { in.TaxRateBP, in.ServiceChargeBP, in.PackagingFee = 0, 0, 1000 })
	var err error
	s.zoneID, err = a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "near", Fee: 4900, Active: true})
	noErr(t, err)
	s.rice, s.noodle = s.goods(t, "rice", 12000), s.goods(t, "noodle", 13000)
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&s.merchantID))
	return s
}

// basket is the samples' order: one rice and two noodles, 380.00.
func (s *feeStore) basket() []app.QuoteLineInput {
	return []app.QuoteLineInput{{ItemID: s.rice, Qty: 1}, {ItemID: s.noodle, Qty: 2}}
}

// order places a delivery in the mall, or on the store's own page.
func (s *feeStore) order(t *testing.T, own bool, lines []app.QuoteLineInput, coupons ...int64) *app.Order {
	t.Helper()
	_, phone := customer(t)
	return s.orderAs(t, phone, own, lines, coupons...)
}

func (s *feeStore) orderAs(t *testing.T, phone string, own bool, lines []app.QuoteLineInput, coupons ...int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	in := app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: lines, OwnSite: own}
	if len(coupons) > 0 {
		in.CouponIDs = &coupons
	}
	q, err := a.CreateQuote(ctx, s.slug, in, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"),
		app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St", OwnSite: own})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "placed", o.ID)
	return o
}

// deliver takes a delivery to the door, the rider collecting what is due.
func (s *feeStore) deliver(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	o, err := a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	for _, it := range o.Items {
		if it.PrepStatus != "cancelled" && it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderArrive(ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	checked(t, "at the door", o.ID)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, o.Totals.Total)
	noErr(t, err)
	checked(t, "delivered", o.ID)
	return o
}

// feeRow is the order's fee as kept.
type feeRow struct {
	Source                            string
	RateBP                            int
	Cap, Base, Fee, Charged, Returned int64
	IsCharged                         bool
	RefundBase                        *int64
	ChargeJournals, ReturnJournals    int
}

func feeOf(t *testing.T, orderID int64) feeRow {
	t.Helper()
	var f feeRow
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT f.source, f.rate_bp, f.cap, f.base, f.fee, f.charged, f.returned,
			f.charged_at IS NOT NULL, f.refund_base,
			(SELECT count(*) FROM wallet_journals j WHERE j.order_id = f.order_id AND j.kind = 'fee_charge'),
			(SELECT count(*) FROM wallet_journals j WHERE j.order_id = f.order_id AND j.kind = 'fee_return')
		FROM order_fees f WHERE f.order_id = $1`, orderID).Scan(&f.Source, &f.RateBP, &f.Cap, &f.Base, &f.Fee, &f.Charged, &f.Returned,
		&f.IsCharged, &f.RefundBase, &f.ChargeJournals, &f.ReturnJournals))
	return f
}

// feeBooks is the merchant's fee book of a currency: what it owes, and what
// was charged less given back.
func feeBooks(t *testing.T, merchantID int64, currency string) (due, charged int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'fee_due'), 0),
			-COALESCE(sum(balance) FILTER (WHERE kind = 'fee_charged'), 0)
		FROM wallet_accounts WHERE merchant_id = $1 AND currency = $2 AND kind IN ('fee_due', 'fee_charged')`, merchantID, currency).
		Scan(&due, &charged))
	return due, charged
}

func (s *feeStore) owes(t *testing.T, step string, want int64) {
	t.Helper()
	due, charged := feeBooks(t, s.merchantID, "PHP")
	if due != want || charged != want {
		t.Fatalf("%s: the merchant owes %d (charged %d), want %d", step, due, charged, want)
	}
}

// FW-S1, FW-S2, FW-S6: the same basket in the mall and on the store's own
// page; nothing is owed before the door; the mall order is then refunded in
// two goes, and the fee goes back with it to the cent.
func TestPlatformFeeMallAndOwnPage(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp

	mall := s.order(t, false, s.basket())
	// FW-S1: 380.00 + packaging 10.00 + delivery 49.00 = 439.00
	if mall.Totals.Total != 43900 || mall.OrderType != app.TypeMall {
		t.Fatalf("mall order: %s total %d", mall.OrderType, mall.Totals.Total)
	}
	if f := feeOf(t, mall.ID); f.Source != "mall" || f.RateBP != 500 || f.IsCharged || f.Fee != 0 {
		t.Fatalf("placed in the mall: %+v", f)
	}
	// what the store is told to expect before the door (FW10: the server's figure)
	est, err := a.OrderFeeOf(ctx, s.branchID, mall.ID)
	noErr(t, err)
	if est == nil || est.State != "estimate" || est.Base != 39000 || est.Fee != 1950 || est.RateBP != 500 || est.Source != "mall" {
		t.Fatalf("estimate: %+v", est)
	}
	s.owes(t, "before the door", 0) // FW6

	mall = s.deliver(t, mall)
	// FW-S1: 439.00 − 49.00 = 390.00; 5% of it = 19.50
	if f := feeOf(t, mall.ID); !f.IsCharged || f.Base != 39000 || f.Fee != 1950 || f.Charged != 1950 || f.Returned != 0 || f.ChargeJournals != 1 {
		t.Fatalf("FW-S1: %+v", f)
	}
	s.owes(t, "FW-S1", 1950)

	own := s.deliver(t, s.order(t, true, s.basket()))
	// FW-S2: the same 390.00 at 0.5% = 1.95
	if f := feeOf(t, own.ID); own.OrderType != app.TypeWeb || f.Source != "web" || f.RateBP != 50 || f.Base != 39000 || f.Fee != 195 {
		t.Fatalf("FW-S2: %s %+v", own.OrderType, f)
	}
	s.owes(t, "FW-S2", 1950+195)

	// FW9: the orders' own money is what it was
	for _, o := range []*app.Order{mall, own} {
		got, err := a.GetOrder(ctx, o.ID)
		noErr(t, err)
		if got.Totals != o.Totals || got.Totals.Total != 43900 {
			t.Fatalf("FW9: order %d's totals moved: %+v", o.ID, got.Totals)
		}
	}

	// FW-S6 step 1: the rice (120.00) goes back: 390.00 − 120.00 = 270.00,
	// 5% = 13.50; 19.50 − 13.50 = 6.00 back
	var rice, noodle int64
	for _, it := range mall.Items {
		if it.ItemID == s.rice {
			rice = it.ID
		} else {
			noodle = it.ID
		}
	}
	_, _, err = a.Refund(ctx, mall.ID, app.RefundInput{Lines: refundLines(rice, 1), ReasonKind: "customer", Method: "现金", Reason: "x"}, s.staff)
	noErr(t, err)
	checked(t, "FW-S6 step 1", mall.ID)
	if f := feeOf(t, mall.ID); f.Fee != 1350 || f.Charged != 1950 || f.Returned != 600 || f.ReturnJournals != 1 ||
		f.RefundBase == nil || *f.RefundBase != 27000 {
		t.Fatalf("FW-S6 step 1: %+v", f)
	}
	s.owes(t, "FW-S6 step 1", 1350+195)
	// step 2: the rest goes back, the packaging and the delivery fee with
	// the last dish: nothing is left to charge, 13.50 more back
	_, _, err = a.Refund(ctx, mall.ID, app.RefundInput{Lines: refundLines(noodle, 2), ReasonKind: "customer", Method: "现金", Reason: "x"}, s.staff)
	noErr(t, err)
	checked(t, "FW-S6 step 2", mall.ID)
	if f := feeOf(t, mall.ID); f.Fee != 0 || f.Charged != 1950 || f.Returned != 1950 || f.ReturnJournals != 2 || f.ChargeJournals != 1 {
		t.Fatalf("FW-S6 step 2: %+v", f)
	}
	s.owes(t, "FW-S6 step 2", 195)
	got, err := a.OrderFeeOf(ctx, s.branchID, mall.ID)
	noErr(t, err)
	if got.State != "charged" || got.Fee != 0 || got.Charged != 1950 || got.Returned != 1950 {
		t.Fatalf("the order's fee after both refunds: %+v", got)
	}

	// FW8: the same order refunded in one go gives back the same 19.50
	once := s.deliver(t, s.order(t, false, s.basket()))
	s.owes(t, "another mall order", 195+1950)
	lines := refundLines(once.Items[0].ID, once.Items[0].Qty)
	lines = append(lines, refundLines(once.Items[1].ID, once.Items[1].Qty)...)
	_, _, err = a.Refund(ctx, once.ID, app.RefundInput{Lines: lines, ReasonKind: "customer", Method: "现金", Reason: "x"}, s.staff)
	noErr(t, err)
	checked(t, "FW8", once.ID)
	if f := feeOf(t, once.ID); f.Fee != 0 || f.Returned != 1950 || f.ReturnJournals != 1 {
		t.Fatalf("FW8: %+v", f)
	}
	s.owes(t, "FW8", 195)

	// the store's page: the lines of its merchant's book, newest first, and
	// what it owes (FW10, FW11)
	l, err := a.FeeLines(ctx, s.branchID, app.FeeLineFilter{})
	noErr(t, err)
	want := []int64{-1950, 1950, -1350, -600, 195, 1950}
	if len(l.Lines) != len(want) {
		t.Fatalf("lines: %+v", l.Lines)
	}
	var sum int64
	for i, x := range l.Lines {
		if x.Amount != want[i] {
			t.Fatalf("line %d: %+v, want %d", i, x, want[i])
		}
		sum += x.Amount
	}
	if l.Lines[0].DueAfter != 195 || sum != 195 || l.Lines[5].Base != 39000 || l.Lines[3].Base != 27000 || l.Lines[2].Base != 0 ||
		l.Lines[5].RateBP != 500 || l.Lines[4].Source != "web" || l.Lines[5].PublicNo != mall.PublicNo {
		t.Fatalf("lines: %+v", l.Lines)
	}
	sm, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	if len(sm.Books) != 1 || sm.Books[0].Currency != "PHP" || sm.Books[0].Due != 195 || sm.Books[0].MonthFee != 195 {
		t.Fatalf("summary: %+v", sm.Books)
	}
	now := today()
	p, err := a.FeePeriod(ctx, s.branchID, now.From, now.To)
	noErr(t, err)
	// FW11: charged 19.50 + 1.95 + 19.50, given back 6.00 + 13.50 + 19.50
	if p.Orders != 3 || p.Charged != 4095 || p.Returns != 3 || p.Returned != 3900 || p.Net != 195 || p.Due != 195 {
		t.Fatalf("period: %+v", p)
	}
	walletClean(t)
}

// plainFeeStore is the samples' store without a packaging fee.
func plainFeeStore(t *testing.T, mod func(*app.SettingsInput)) *feeStore {
	t.Helper()
	s := newFeeStore(t)
	s.settings(t, func(in *app.SettingsInput) {
		in.TaxRateBP, in.ServiceChargeBP, in.PackagingFee = 0, 0, 0
		if mod != nil {
			mod(in)
		}
	})
	return s
}

// pickup places a pickup order of one piece at a price, in the mall or on
// the store's own page, and hands it over the counter.
func (s *feeStore) pickup(t *testing.T, own bool, price int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	item := s.goods(t, uniq("g"), price)
	_, phone := customer(t)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}},
		OwnSite: own}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", OwnSite: own})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "placed", o.ID)
	o = finishPickup(t, o, s.staff)
	checked(t, "picked up", o.ID)
	return o
}

// FW-S3: a mall order with the store's 100.00 off 600.00, the store's
// delivery coupon of 20.00 and the platform's coupon of 30.00.
//
//	620.00 + 10.00 + 60.00 − 100.00 − 20.00 − 30.00 = 540.00
//	base: 540.00 − (60.00 − 20.00) + 30.00 = 530.00 = 620.00 + 10.00 − 100.00
//	fee: 530.00 × 5% = 26.50
func TestPlatformFeeSampleS3_Discounts(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	var err error
	s.zoneID, err = a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "far", Fee: 6000, Active: true})
	noErr(t, err)
	s.promo(t, app.PromotionInput{Name: "满600减100", Kind: "amount_off", Threshold: 60000, Value: 10000})
	cust, phone := customer(t)
	ship := s.give(t, cust, app.CouponStoreDelivery, 2000, 0, 7)
	plat := s.give(t, cust, app.CouponPlatformFree, 3000, 0, 7)
	o := s.orderAs(t, phone, false, []app.QuoteLineInput{{ItemID: s.rice, Qty: 3}, {ItemID: s.noodle, Qty: 2}}, ship, plat)
	if o.Totals.Subtotal != 62000 || o.Totals.Total != 54000 || o.Totals.PlatformSubsidy != 3000 || o.Totals.Discount != 15000 {
		t.Fatalf("FW-S3 order: %+v", o.Totals)
	}
	o = s.deliver(t, o)
	if f := feeOf(t, o.ID); f.Base != 53000 || f.Fee != 2650 || f.RateBP != 500 {
		t.Fatalf("FW-S3: %+v", f)
	}
	s.owes(t, "FW-S3", 2650)
	walletClean(t)
}

// FW-S4: tax of 12% on top (the delivery fee is not taxed).
//
//	500.00 + 50.00 + 60.00 = 610.00; base 610.00 − 50.00 − 60.00 = 500.00; fee 25.00
func TestPlatformFeeSampleS4_TaxOnTop(t *testing.T) {
	s := plainFeeStore(t, func(in *app.SettingsInput) { in.TaxRateBP, in.TaxInclusive = 1200, false })
	ctx, a := context.Background(), testApp
	var err error
	s.zoneID, err = a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "mid", Fee: 5000, Active: true})
	noErr(t, err)
	soup := s.goods(t, "soup", 25000)
	o := s.order(t, false, []app.QuoteLineInput{{ItemID: soup, Qty: 2}})
	if o.Totals.Subtotal != 50000 || o.Totals.TaxAmount != 6000 || o.Totals.Total != 61000 {
		t.Fatalf("FW-S4 order: %+v", o.Totals)
	}
	o = s.deliver(t, o)
	if f := feeOf(t, o.ID); f.Base != 50000 || f.Fee != 2500 {
		t.Fatalf("FW-S4: %+v", f)
	}
	s.owes(t, "FW-S4", 2500)
	walletClean(t)
}

// FW-S5: rounding to the cent, an order too small to owe anything, and the
// most one order is charged.
func TestPlatformFeeSampleS5_Rounding(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	// the store's own page, 0.5%: 187.00 → 0.935 → 0.94; 45.00 → 0.225 → 0.23
	if f := feeOf(t, s.pickup(t, true, 18700).ID); f.Base != 18700 || f.Fee != 94 || f.RateBP != 50 {
		t.Fatalf("187.00: %+v", f)
	}
	if f := feeOf(t, s.pickup(t, true, 4500).ID); f.Base != 4500 || f.Fee != 23 {
		t.Fatalf("45.00: %+v", f)
	}
	s.owes(t, "two orders", 94+23)
	// 0.90 → 0.0045 → 0.00: completed, nothing booked (FW5, W64)
	small := s.pickup(t, true, 90)
	if f := feeOf(t, small.ID); !f.IsCharged || f.Base != 90 || f.Fee != 0 || f.Charged != 0 || f.ChargeJournals != 0 {
		t.Fatalf("0.90: %+v", f)
	}
	got, err := a.OrderFeeOf(ctx, s.branchID, small.ID)
	noErr(t, err)
	if got == nil || got.State != "none" || got.Fee != 0 {
		t.Fatalf("0.90 as the store sees it: %+v", got)
	}
	s.owes(t, "0.90 owes nothing", 94+23)
	// the mall, 5%, at most 150.00 an order: 4,200.00 → 210.00 → 150.00
	bp := 500
	_, err = a.SaveFeeRate(ctx, adminActor(t), uniq("k"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods"}, Source: "mall", RateBP: &bp, Cap: 15000, CapCurrency: "PHP", Note: "封顶"})
	noErr(t, err)
	big := s.pickup(t, false, 420000)
	if f := feeOf(t, big.ID); f.Base != 420000 || f.Fee != 15000 || f.Cap != 15000 || f.RateBP != 500 {
		t.Fatalf("4,200.00 capped: %+v", f)
	}
	s.owes(t, "capped", 94+23+15000)
	// under the cap the rate counts: 187.00 × 5% = 9.35
	if f := feeOf(t, s.pickup(t, false, 18700).ID); f.Fee != 935 {
		t.Fatalf("187.00 in the mall: %+v", f)
	}
	walletClean(t)
}

// FW-S10: an order keeps the rate it was placed under; a merchant's own rate.
func TestPlatformFeeSampleS10_Rates(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	rate := func(bp int, mod func(*app.FeeRateInput)) ([]*app.FeeRate, error) {
		in := app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID, Kinds: []string{"goods"}, Source: "mall", RateBP: &bp}
		if mod != nil {
			mod(&in)
		}
		return a.SaveFeeRate(ctx, admin, uniq("k"), in)
	}
	old := s.order(t, false, s.basket()) // placed at the platform's 5%
	// the platform gives the merchant 3% of its own: lower, so from now
	out, err := rate(300, nil)
	noErr(t, err)
	if len(out) != 1 || out[0].State != "now" || out[0].RateBP == nil || *out[0].RateBP != 300 || out[0].MerchantID != s.merchantID {
		t.Fatalf("saved: %+v", out[0])
	}
	// the order placed before is charged what it was placed under: 390.00 × 5% = 19.50
	old = s.deliver(t, old)
	if f := feeOf(t, old.ID); f.RateBP != 500 || f.Fee != 1950 {
		t.Fatalf("FW-S10 the order placed before: %+v", f)
	}
	// one placed now: 390.00 × 3% = 11.70
	now := s.deliver(t, s.order(t, false, s.basket()))
	if f := feeOf(t, now.ID); f.RateBP != 300 || f.Fee != 1170 {
		t.Fatalf("FW-S10 the merchant's own rate: %+v", f)
	}
	s.owes(t, "FW-S10", 1950+1170)
	// the store's own page is not the mall: still the platform's 0.5%
	if f := feeOf(t, s.order(t, true, s.basket()).ID); f.RateBP != 50 {
		t.Fatalf("own page: %+v", f)
	}

	// a higher rate is told 7 days ahead (Q16)
	_, err = rate(400, nil)
	wantCode(t, err, "FEE_RAISE_NOTICE")
	soon := time.Now().Add(6 * 24 * time.Hour)
	_, err = rate(400, func(in *app.FeeRateInput) { in.StartsAt = &soon })
	wantCode(t, err, "FEE_RAISE_NOTICE")
	later := time.Now().Add(8 * 24 * time.Hour)
	out, err = rate(400, func(in *app.FeeRateInput) { in.StartsAt = &later })
	noErr(t, err)
	if out[0].State != "next" {
		t.Fatalf("a rate to come: %+v", out[0])
	}
	// ending the own rate is going back to the platform's 5%: higher too
	_, err = a.SaveFeeRate(ctx, admin, uniq("k"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods"}, Source: "mall"})
	wantCode(t, err, "FEE_RAISE_NOTICE")
	// the store is told what is to come; orders placed now are still at 3%
	sm, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	var mall *app.FeeRateNow
	for i, r := range sm.Rates {
		if r.Kind == "goods" && r.Source == "mall" {
			mall = &sm.Rates[i]
		}
	}
	if mall == nil || mall.RateBP != 300 || mall.Scope != "merchant" || mall.NextBP == nil || *mall.NextBP != 400 || mall.NextFrom == nil {
		t.Fatalf("the store's rates: %+v", mall)
	}
	if f := feeOf(t, s.order(t, false, s.basket()).ID); f.RateBP != 300 {
		t.Fatalf("before the higher rate begins: %+v", f)
	}
	// a rate that has not begun can be called off; one that counts cannot
	noErr(t, a.CancelFeeRate(ctx, admin, out[0].ID))
	noErr(t, a.CancelFeeRate(ctx, admin, out[0].ID)) // again: nothing
	var first int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM fee_rates WHERE merchant_id=$1 AND rate_bp=300`, s.merchantID).Scan(&first))
	wantCode(t, a.CancelFeeRate(ctx, admin, first), "FEE_RATE_BEGUN")
	sm, err = a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	for _, r := range sm.Rates {
		if r.Kind == "goods" && r.Source == "mall" && (r.RateBP != 300 || r.NextBP != nil) {
			t.Fatalf("after calling the higher rate off: %+v", r)
		}
	}
	// an own rate that lasts a while: after it the merchant's own 3% counts
	// again, and not the platform's 5% (brian, 2026-12-25, M3-5)
	until := time.Now().Add(30 * 24 * time.Hour)
	out, err = rate(200, func(in *app.FeeRateInput) { in.EndsAt = &until; in.Note = "到期回原来的" })
	noErr(t, err)
	if out[0].AfterBP == nil || *out[0].AfterBP != 300 || out[0].AfterScope != "merchant" {
		t.Fatalf("what is said to follow it: %v of %q", out[0].AfterBP, out[0].AfterScope)
	}
	var during, after int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT rate_bp FROM fee_rate_at($1, 'PH', 'goods', 'mall', now() + interval '29 days')),
		(SELECT rate_bp FROM fee_rate_at($1, 'PH', 'goods', 'mall', now() + interval '31 days'))`, s.merchantID).Scan(&during, &after))
	if during != 200 || after != 300 {
		t.Fatalf("an own rate that runs out: %d while it lasts, %d after", during, after)
	}

	// what is refused
	bad := func(mod func(*app.FeeRateInput)) {
		t.Helper()
		_, err := rate(100, mod)
		wantCode(t, err, "VALIDATION")
	}
	bad(func(in *app.FeeRateInput) { in.Scope = "store" })
	bad(func(in *app.FeeRateInput) { in.Kinds = nil })
	bad(func(in *app.FeeRateInput) { in.Kinds = []string{"food"} })
	bad(func(in *app.FeeRateInput) { in.Source = "app" })
	bad(func(in *app.FeeRateInput) { over := 10001; in.RateBP = &over })
	bad(func(in *app.FeeRateInput) { in.Cap = 100 })                           // no currency
	bad(func(in *app.FeeRateInput) { in.Cap, in.CapCurrency = 100, "XXX" })    // not a currency stores keep
	bad(func(in *app.FeeRateInput) { in.Scope, in.Country = "country", "ZZ" }) // no such country
	bad(func(in *app.FeeRateInput) { in.Scope = "default" })                   // with a merchant
	bad(func(in *app.FeeRateInput) { in.Country = "PH" })                      // a merchant's rate names no country
	bad(func(in *app.FeeRateInput) { past := time.Now().Add(-time.Hour); in.EndsAt = &past })
	_, err = a.SaveFeeRate(ctx, admin, "", app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID, Kinds: []string{"goods"},
		Source: "mall", RateBP: new(int)})
	wantCode(t, err, "VALIDATION") // no key
	// the same key again saves nothing new
	key := uniq("k")
	free := 0
	in := app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID, Kinds: []string{"service", "parcel"}, Source: "web", RateBP: &free}
	one, err := a.SaveFeeRate(ctx, admin, key, in)
	noErr(t, err)
	two, err := a.SaveFeeRate(ctx, admin, key, in)
	noErr(t, err)
	if len(one) != 2 || len(two) != 2 || one[0].ID != two[0].ID || one[1].ID != two[1].ID {
		t.Fatalf("the same key twice: %+v %+v", one, two)
	}
	// the platform's page lists what counts and what is over
	board, err := a.FeeRates(ctx)
	noErr(t, err)
	var mine, defaults, past int
	for _, r := range board.Rates {
		if r.MerchantID == s.merchantID {
			mine++
		}
		if r.Scope == "default" {
			defaults++
		}
	}
	for _, r := range board.Past {
		if r.MerchantID == s.merchantID {
			past++
		}
	}
	// now: goods mall 2%, service and parcel web 0%; 3% waits for the 2% to run out; off: 4%
	if mine != 4 || defaults < 6 || past != 1 || board.RaiseDays != 7 {
		t.Fatalf("board: %d of the merchant's, %d of the platform's, %d past", mine, defaults, past)
	}
	walletClean(t)
}

// FW-S12: the store moves to another country and keeps another money. The
// fee follows the order's money (FW6, W47): an order of pesos is charged
// and given back in the merchant's book of pesos, at the order's store,
// also after the move; orders placed afterwards are in the new book.
//
//	A, pesos, delivered before the move: 439.00 − 49.00 = 390.00; 5% = 19.50
//	B, pesos, placed before and delivered after: the same 19.50; pesos owed 39.00
//	A's rice (120.00) goes back after the move: 270.00, 5% = 13.50; 6.00 back; pesos owed 33.00
//	C, baht, placed and delivered after: 390.00; 5% = 19.50; baht owed 19.50
func TestPlatformFeeSampleS12_StoreMovedCountry(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	oa := s.deliver(t, s.order(t, false, s.basket()))
	ob := s.order(t, false, s.basket())
	s.owes(t, "FW-S12 A", 1950)

	b, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: 13.7563, Lng: 100.5018, Address: "Bangkok",
		Region: &app.Region{CountryCode: "TH", Country: "Thailand"}})
	noErr(t, err)
	if b.Currency != "THB" || ob.Currency != "PHP" {
		t.Fatalf("moved: the store in %s, order B in %s", b.Currency, ob.Currency)
	}

	ob = s.deliver(t, ob)
	if f := feeOf(t, ob.ID); !f.IsCharged || f.Base != 39000 || f.Fee != 1950 || f.ChargeJournals != 1 {
		t.Fatalf("FW-S12 B: %+v", f)
	}
	s.owes(t, "FW-S12 B, in pesos", 3900)

	var rice int64
	for _, it := range oa.Items {
		if it.ItemID == s.rice {
			rice = it.ID
		}
	}
	_, _, err = a.Refund(ctx, oa.ID, app.RefundInput{Lines: refundLines(rice, 1), ReasonKind: "customer", Method: "现金", Reason: "x"}, s.staff)
	noErr(t, err)
	checked(t, "FW-S12 A's rice back", oa.ID)
	if f := feeOf(t, oa.ID); f.Fee != 1350 || f.Returned != 600 || f.ReturnJournals != 1 {
		t.Fatalf("FW-S12 A after the refund: %+v", f)
	}
	s.owes(t, "FW-S12 after the refund, in pesos", 3300)
	if due, charged := feeBooks(t, s.merchantID, "THB"); due != 0 || charged != 0 {
		t.Fatalf("FW-S12 nothing in baht yet: owes %d, charged %d", due, charged)
	}

	oc := s.deliver(t, s.order(t, false, s.basket()))
	if f := feeOf(t, oc.ID); oc.Currency != "THB" || oc.Totals.Total != 43900 || f.Base != 39000 || f.Fee != 1950 {
		t.Fatalf("FW-S12 C: %s %d %+v", oc.Currency, oc.Totals.Total, f)
	}
	if due, charged := feeBooks(t, s.merchantID, "THB"); due != 1950 || charged != 1950 {
		t.Fatalf("FW-S12 C, in baht: owes %d, charged %d; hand-worked 19.50", due, charged)
	}
	s.owes(t, "FW-S12 the pesos stay", 3300)
	// each journal in the order's money, at the order's store
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals j JOIN orders o ON o.id = j.order_id
		WHERE j.order_id = ANY($1) AND j.kind IN ('fee_charge', 'fee_return') AND j.currency = o.currency AND j.branch_id = o.branch_id
			AND j.merchant_id = $2`, []int64{oa.ID, ob.ID, oc.ID}, s.merchantID).Scan(&n))
	if n != 4 {
		t.Fatalf("FW-S12: %d fee journals in their order's money at its store, want 3 charges and 1 return", n)
	}
	sm, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	books := map[string]int64{}
	for _, bk := range sm.Books {
		books[bk.Currency] = bk.Due
	}
	if len(books) != 2 || books["PHP"] != 3300 || books["THB"] != 1950 {
		t.Fatalf("FW-S12 the store's page: %+v", sm.Books)
	}
	// a journal that is not a fee's is still refused in a merchant's book
	// of a money the store does not keep (W47)
	var due, charged int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_accounts WHERE merchant_id=$1 AND currency='PHP' AND kind='fee_due'`, s.merchantID).Scan(&due))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_accounts WHERE merchant_id=$1 AND currency='PHP' AND kind='fee_charged'`, s.merchantID).Scan(&charged))
	_, err = a.DB.Exec(ctx, `SELECT wallet_post_journal('spend', $1, $2, 'PHP', NULL, NULL, NULL, NULL, 'system', NULL, NULL, '', NULL, $3, $4)`,
		uniq("j"), s.branchID, []int64{due, charged}, []int64{100, -100})
	if err == nil || !strings.Contains(err.Error(), "is not done at one of its stores of PHP") {
		t.Fatalf("a journal of another kind in the merchant's pesos at a store of baht: %v", err)
	}
	walletClean(t)
}

// Orders the platform charges nothing for: those the staff enter (no rate),
// and those that are never completed (FW6).
func TestPlatformFeeNotCharged(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	p, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{No: 123, Phone: "+639450001234", Source: "wechat"},
		ServiceType: "pickup", Accept: true, Items: []app.StaffLine{{ItemID: s.rice, Qty: 1}}})
	noErr(t, err)
	desk := finishPickup(t, p.Order, s.staff)
	checked(t, "a staff order picked up", desk.ID)
	if f := feeOf(t, desk.ID); f.Source != "staff" || f.RateBP != 0 || f.IsCharged || f.Fee != 0 {
		t.Fatalf("a staff order: %+v", f)
	}
	got, err := a.OrderFeeOf(ctx, s.branchID, desk.ID)
	noErr(t, err)
	if got != nil {
		t.Fatalf("a staff order's fee as the store sees it: %+v", got)
	}
	// a mall order the store cancels
	o := s.order(t, false, s.basket())
	o, err = a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	o, err = a.StaffCancel(ctx, o.ID, o.Version, "sold out", s.staff)
	noErr(t, err)
	checked(t, "cancelled", o.ID)
	if f := feeOf(t, o.ID); f.IsCharged || f.Fee != 0 || f.ChargeJournals != 0 {
		t.Fatalf("a cancelled order: %+v", f)
	}
	got, err = a.OrderFeeOf(ctx, s.branchID, o.ID)
	noErr(t, err)
	if got == nil || got.State != "none" || got.Fee != 0 {
		t.Fatalf("a cancelled order's fee as the store sees it: %+v", got)
	}
	// another store's order is not this store's to read
	other := newFeeStore(t)
	got, err = a.OrderFeeOf(ctx, other.branchID, o.ID)
	noErr(t, err)
	if got != nil {
		t.Fatalf("another store reads the order's fee: %+v", got)
	}
	s.owes(t, "nothing completed that is charged", 0)
	sm, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	// no book yet: the store's currency with nothing owed
	if len(sm.Books) != 1 || sm.Books[0].Currency != "PHP" || sm.Books[0].Due != 0 || len(sm.Rates) != 18 {
		t.Fatalf("summary without a book: %+v, %d rates", sm.Books, len(sm.Rates))
	}
	walletClean(t)
}

// A service order is charged when it is paid at the desk (FW6), on what the
// store sold: what the platform's coupon paid counts (FW3), and a refund
// afterwards gives the fee back (FW7). Tax of 12% is in the prices.
//
//	the mall: a director's cut 450.00, the platform's coupon 50.00 off: the
//	guest pays 400.00; base 400.00 + 50.00 = 450.00; 5% = 22.50
//	the store's own page: no platform coupon, 450.00; 0.5% = 2.25
func TestPlatformFeeServiceOrder(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&merchant))
	pay := func(own bool, day int) *app.Order {
		t.Helper()
		cust, phone := customer(t)
		cp := platformCoupon(t, s.branchID, cust, "{service}")
		out, err := a.Book(ctx, s.slug, phone, uniq("bk"), app.BookingInput{Start: s.at(day, 10, 0), CustomerName: "顾客", OwnSite: own,
			Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]}}})
		noErr(t, err)
		checked(t, "booked", out.OrderID)
		if f := feeOf(t, out.OrderID); f.IsCharged || (own && (f.Source != "web" || f.RateBP != 50)) ||
			(!own && (f.Source != "mall" || f.RateBP != 500)) {
			t.Fatalf("booked on the own page %v: %+v", own, f)
		}
		noErr(t, a.ArriveService(ctx, out.OrderID, s.staff0()))
		o := s.order(t, out.OrderID)
		pv, err := a.PreviewServiceCheckout(ctx, o.ID, []int64{cp}, nil)
		noErr(t, err)
		total := pv.Totals.Total
		noErr(t, a.PayService(ctx, o.ID, app.ServicePayInput{CouponIDs: []int64{cp}, CloseInput: app.CloseInput{
			ExpectedManifest: o.ManifestVersion, AmountReceived: total, PayType: "cash", ExpectedTotal: &total}}, s.staff0()))
		checked(t, "paid at the desk", o.ID)
		return s.order(t, o.ID)
	}
	mall := pay(false, 2)
	if mall.Totals.Total != 40000 || mall.Totals.PlatformSubsidy != 5000 {
		t.Fatalf("the mall booking: %+v", mall.Totals)
	}
	if f := feeOf(t, mall.ID); !f.IsCharged || f.Base != 45000 || f.Fee != 2250 {
		t.Fatalf("the mall booking's fee: %+v", f)
	}
	own := pay(true, 3)
	if own.Totals.Total != 45000 || own.Totals.PlatformSubsidy != 0 {
		t.Fatalf("the own page's booking: %+v", own.Totals)
	}
	if f := feeOf(t, own.ID); f.Base != 45000 || f.Fee != 225 {
		t.Fatalf("the own page's fee: %+v", f)
	}
	if due, charged := feeBooks(t, merchant, "PHP"); due != 2250+225 || charged != due {
		t.Fatalf("the merchant owes %d (charged %d)", due, charged)
	}
	// the cut is refunded: nothing was sold, the 22.50 goes back
	_, _, err := a.Refund(ctx, mall.ID, app.RefundInput{Lines: refundLines(mall.Items[0].ID, 1), ReasonKind: "store", Method: "现金",
		Reason: "剪坏了"}, s.staff0())
	noErr(t, err)
	checked(t, "refunded", mall.ID)
	if f := feeOf(t, mall.ID); f.Fee != 0 || f.Returned != 2250 {
		t.Fatalf("after the refund: %+v", f)
	}
	if due, _ := feeBooks(t, merchant, "PHP"); due != 225 {
		t.Fatalf("the merchant owes %d after the refund", due)
	}
	walletClean(t)
}

// A shipment the customer asks for is an order of the store's own page by
// its type wherever it was asked (D12); the fee goes by where it was asked
// (FW1), and is charged when the boxes are handed over.
//
//	freight 300.00 + 8 × 120.00 = 1,260.00, 4 days of storage 20.00: 1,280.00
//	asked in the mall: 1,280.00 × 5% = 64.00; on the store's own page: × 0.5% = 6.40
func TestPlatformFeeParcelOrder(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&merchant))
	send := func(own bool, want int64) {
		t.Helper()
		c := s.join(t, uniq("Di"))
		p := s.stored(t, c, 2000, 50000, 34)
		placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
			How: "pickup", PointID: s.point, OwnSite: own})
		noErr(t, err)
		f := feeOf(t, placed.OrderID)
		if (own && (f.Source != "web" || f.RateBP != 50)) || (!own && (f.Source != "mall" || f.RateBP != 500)) {
			t.Fatalf("asked on the own page %v: %+v", own, f)
		}
		o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}}}, s.staff)
		noErr(t, err)
		wantTotal(t, "quoted", o, 128000)
		if o.OrderType != app.TypeWeb {
			t.Fatalf("a shipment's type: %s", o.OrderType)
		}
		o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "transfer", ChannelID: gcash(t), Ref: "FW"})
		noErr(t, err)
		o, err = a.ConfirmParcelPay(ctx, s.branchID, o.ID, true, s.staff)
		noErr(t, err)
		checked(t, "paid", o.ID)
		if f := feeOf(t, o.ID); f.IsCharged {
			t.Fatalf("charged before it was handed over: %+v", f)
		}
		o = s.ship(t, o, s.air)
		o, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
		noErr(t, err)
		checked(t, "handed over", o.ID)
		if f := feeOf(t, o.ID); !f.IsCharged || f.Base != 128000 || f.Fee != want {
			t.Fatalf("handed over (own page %v): %+v, want %d", own, f, want)
		}
	}
	send(false, 6400)
	send(true, 640)
	if due, charged := feeBooks(t, merchant, "PHP"); due != 6400+640 || charged != due {
		t.Fatalf("the merchant owes %d (charged %d)", due, charged)
	}
	walletClean(t)
}

// The checks catch a fee or a book that was changed behind the program's
// back (FW5, FW7, W63, W64), and the platform's pages list the merchant.
func TestPlatformFeeChecksAndBoard(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	o := s.deliver(t, s.order(t, false, s.basket()))
	s.owes(t, "one mall order", 1950)
	finds := func(step string, bad []string, rules ...string) {
		t.Helper()
		for _, rule := range rules {
			if !slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, rule) }) {
				t.Fatalf("%s: no %s in %v", step, rule, bad)
			}
		}
	}
	// the order says it owes less than was booked
	tamper(t, `UPDATE order_fees SET fee = 1900, charged = 1900 WHERE order_id=$1`, o.ID)
	bad, err := a.CheckOrderMoney(ctx, o.ID)
	noErr(t, err)
	finds("a fee changed on the order", bad, "FW5", "W64")
	bad, err = a.CheckWallet(ctx)
	noErr(t, err)
	finds("a fee changed on the order", bad, "W63", "W64")
	tamper(t, `UPDATE order_fees SET fee = 1950, charged = 1950 WHERE order_id=$1`, o.ID)
	// the base as sold is not the base as paid
	tamper(t, `UPDATE order_fees SET base_paid = base - 1 WHERE order_id=$1`, o.ID)
	bad, err = a.CheckOrderMoney(ctx, o.ID)
	noErr(t, err)
	finds("two bases", bad, "FW3")
	tamper(t, `UPDATE order_fees SET base_paid = base WHERE order_id=$1`, o.ID)
	// a fee booked on an order that was never completed
	var done time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT completed_at FROM orders WHERE id=$1`, o.ID).Scan(&done))
	tamper(t, `UPDATE orders SET completed_at = NULL WHERE id=$1`, o.ID)
	bad, err = a.CheckOrderMoney(ctx, o.ID)
	noErr(t, err)
	finds("charged without being completed", bad, "FW6")
	tamper(t, `UPDATE orders SET completed_at = $2 WHERE id=$1`, o.ID, done)
	// the book says the merchant owes less
	tamper(t, `UPDATE wallet_accounts SET balance = balance - 50 WHERE kind = 'fee_due' AND merchant_id=$1`, s.merchantID)
	bad, err = a.CheckWallet(ctx)
	noErr(t, err)
	finds("a balance changed", bad, "W63")
	tamper(t, `UPDATE wallet_accounts SET balance = balance + 50 WHERE kind = 'fee_due' AND merchant_id=$1`, s.merchantID)
	checked(t, "put back", o.ID)
	walletClean(t)

	// a fee account is a merchant's, never a store's or the platform's
	_, err = a.DB.Exec(ctx, `INSERT INTO wallet_accounts (kind, branch_id, currency) VALUES ('fee_due', $1, 'PHP')`, s.branchID)
	if err == nil {
		t.Fatal("a store was given a fee account")
	}

	// the platform's list: the merchant, what it owes and this month's orders
	_, name := merchantOf(t, s.branchID)
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET name=$2 WHERE id=$1`, s.merchantID, uniq("fee-board-"))
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM merchants WHERE id=$1`, s.merchantID).Scan(&name))
	own := s.deliver(t, s.order(t, true, s.basket()))
	board, err := a.AdminFees(ctx, name)
	noErr(t, err)
	if len(board.Rows) != 1 {
		t.Fatalf("the platform's list for %q: %+v", name, board.Rows)
	}
	row := board.Rows[0]
	if row.MerchantID != s.merchantID || row.Currency != "PHP" || row.Due != 1950+195 || row.MonthFee != 1950+195 ||
		row.MallOrders != 1 || row.MallFee != 1950 || row.WebOrders != 1 || row.WebFee != 195 || row.OtherFee != 0 || row.OwnRate ||
		row.Stores != 1 {
		t.Fatalf("the platform's row: %+v", row)
	}
	if len(board.Totals) != 1 || board.Totals[0].Owed != 1950+195 || board.Totals[0].Merchants != 1 || board.Totals[0].Prepaid != 0 {
		t.Fatalf("the platform's totals: %+v", board.Totals)
	}
	all, err := a.AdminFees(ctx, "")
	noErr(t, err)
	if len(all.Rows) < 1 || len(all.Totals) < 1 {
		t.Fatalf("the platform's whole list: %d rows", len(all.Rows))
	}
	one, err := a.AdminFeeMerchant(ctx, s.merchantID)
	noErr(t, err)
	if one.MerchantName != name || one.Stores != 1 || len(one.Books) != 1 || one.Books[0].Due != 1950+195 || len(one.Books[0].Month) != 2 ||
		one.Books[0].Month[0] != (app.FeeBySource{Source: "mall", Orders: 1, Fee: 1950}) ||
		one.Books[0].Month[1] != (app.FeeBySource{Source: "web", Orders: 1, Fee: 195}) {
		t.Fatalf("the merchant's book as the platform sees it: %+v", one)
	}
	_, err = a.AdminFeeMerchant(ctx, 1<<40)
	if !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("a merchant there is not: %v", err)
	}
	lines, err := a.AdminFeeLines(ctx, app.FeeLineFilter{MerchantID: s.merchantID})
	noErr(t, err)
	if len(lines.Lines) != 2 || lines.Lines[0].OrderID != own.ID || lines.Lines[0].MerchantName != name || lines.Lines[1].OrderID != o.ID ||
		lines.Lines[1].BranchID != s.branchID {
		t.Fatalf("the platform's lines: %+v", lines.Lines)
	}
	// by kind, by day, a page at a time
	lines, err = a.AdminFeeLines(ctx, app.FeeLineFilter{MerchantID: s.merchantID, Kind: "fee_return"})
	noErr(t, err)
	if len(lines.Lines) != 0 {
		t.Fatalf("returns: %+v", lines.Lines)
	}
	now := today()
	lines, err = a.AdminFeeLines(ctx, app.FeeLineFilter{MerchantID: s.merchantID, From: now.From, To: now.To, Limit: 1})
	noErr(t, err)
	if len(lines.Lines) != 1 || !lines.More {
		t.Fatalf("the first page: %+v", lines)
	}
	lines, err = a.AdminFeeLines(ctx, app.FeeLineFilter{MerchantID: s.merchantID, Before: lines.Lines[0].ID, Limit: 1})
	noErr(t, err)
	if len(lines.Lines) != 1 || lines.More || lines.Lines[0].OrderID != o.ID {
		t.Fatalf("the second page: %+v", lines)
	}
	// only the fee's own vouchers are asked for here: another kind of the
	// ledger is refused (a payment is one of the fee's from the second batch on)
	_, err = a.AdminFeeLines(ctx, app.FeeLineFilter{Kind: "change_in"})
	wantCode(t, err, "VALIDATION")
	walletClean(t)
}
