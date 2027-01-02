package app_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// The hand-worked samples of docs/BALANCE_CHECK.md §4 (B-S1 to B-S4), run
// on the real database. Every number here was worked out by hand in that
// section; never copy a number from the program's output into this file.

// plainStore is a store with no tax, no service charge and no packaging
// fee, so an order's total is just its dishes: 2 chicken = 338.00,
// tea 69.00, water 30.00.
func plainStore(t *testing.T, s *store) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET tax_rate_bp=0, service_charge_bp=0, packaging_fee=0 WHERE id=$1`, s.branchID)
	noErr(t, err)
}

// storeBooks is every one of a store's own accounts with its balance.
func storeBooks(t *testing.T, branchID int64) map[string]int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind, balance FROM wallet_accounts
		WHERE branch_id=$1 AND customer_id IS NULL`, branchID)
	noErr(t, err)
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var b int64
		noErr(t, rows.Scan(&k, &b))
		out[k] = b
	}
	noErr(t, rows.Err())
	return out
}

func wantBooks(t *testing.T, step string, got, want map[string]int64) {
	t.Helper()
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: %s = %d, hand-worked %d (all: %v)", step, k, got[k], v, got)
		}
	}
	for k, v := range got {
		if _, ok := want[k]; !ok && v != 0 {
			t.Fatalf("%s: %s = %d, hand-worked 0", step, k, v)
		}
	}
}

// B-S1, B-S2: paying stored value back books where the money went (H1).
// Top-up 1,000.00 + 200.00 (which gives two 50.00 coupons), 2 chicken
// 338.00 − coupon 50.00 = 288.00 from stored value:
//
//	bonus = ⌊28800 × 20000 ÷ 120000⌋ = 48.00, principal 240.00
//	left: principal 760.00, bonus 152.00
//
// B-S1 customer's reason: paid out 760.00 − 48.00 = 712.00, kept back 48.00,
// void 152.00. B-S2 store's reason: paid out 760.00, kept back 0, void 152.00.
func TestBalanceSampleCashout(t *testing.T) {
	for _, c := range []struct {
		reason                 string
		paid, clawback, voided int64
	}{{"customer", 71200, 4800, 15200}, {"store", 76000, 0, 15200}} {
		t.Run(c.reason, func(t *testing.T) {
			s := newStoredStore(t)
			plainStore(t, s.store)
			ctx, a := context.Background(), testApp
			cust, phone := customer(t)
			s.topupByCode(t, cust, s.big)
			wantBooks(t, "top-up", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})
			o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, true, nil)
			noErr(t, err)
			if o.Totals.Total != 28800 || o.StoredBonusPaid != 4800 || o.StoredPrincipalPaid != 24000 {
				t.Fatalf("spend: total %d, bonus %d, principal %d; hand-worked 28800, 4800, 24000",
					o.Totals.Total, o.StoredBonusPaid, o.StoredPrincipalPaid)
			}
			checked(t, "B-S1 spend", o.ID)
			wantBooks(t, "spend", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
				"store_stored_sales": 28800})
			if bal := storedAt(t, cust, s.branchID); bal.Principal != 76000 || bal.Bonus != 15200 {
				t.Fatalf("left %+v, hand-worked 76000 + 15200", bal)
			}
			q, err := a.StoredCashout(ctx, s.branchID, cust, app.CashoutInput{Reason: c.reason, PayType: "cash", Consent: "in_person",
				IdemKey: uniq("bs1")}, s.owner)
			noErr(t, err)
			if q.PaidOut != c.paid || q.Clawback != c.clawback || q.Bonus != c.voided || q.BonusUsed != 4800 {
				t.Fatalf("payback %+v, hand-worked paid %d kept %d void %d", q, c.paid, c.clawback, c.voided)
			}
			want := map[string]int64{"store_topup": -100000, "store_bonus": -20000, "store_stored_sales": 28800,
				"store_cashout": c.paid, "store_bonus_void": c.voided}
			if c.clawback != 0 {
				want["store_clawback"] = c.clawback
			}
			wantBooks(t, "payback", storeBooks(t, s.branchID), want)
			if bal := storedAt(t, cust, s.branchID); bal.Principal != 0 || bal.Bonus != 0 {
				t.Fatalf("left after payback %+v", bal)
			}
			walletClean(t)
		})
	}
}

// B-S3: a refund's balance share reverses balance sales (M2, W16).
//
//	A 338.00 cash, refund one chicken 169.00 into the balance: refund −169.00
//	B 99.00 (tea + water) all from the balance: sales +99.00, balance 70.00
//	refund B's tea 69.00 in money: all of it was balance, so it goes back:
//	  sales −69.00, refund unchanged; balance 139.00
//	C 338.00 = balance 139.00 + cash 199.00; refund one chicken 169.00, all
//	  kept as balance: cash share ⌊16900 × 19900 ÷ 33800⌋ = 99.50, balance
//	  share 69.50: sales −69.50, refund −99.50; balance 169.00
//
// After: refund −268.50, sales 99.00 − 69.00 + 139.00 − 69.50 = 99.50;
// sum −169.00 = minus the customer's 169.00.
func TestBalanceSampleRefundShare(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	owner := ownerOf(t, s.branchID)
	two := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}

	o, err := s.placeAs(t, phone, "pickup", two, false, nil)
	noErr(t, err)
	if o.Totals.Total != 33800 {
		t.Fatalf("A total %d, hand-worked 33800", o.Totals.Total)
	}
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	noErr(t, err)
	checked(t, "B-S3 A refunded into the balance", o.ID)
	wantBooks(t, "A", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900})

	b, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	if b.Totals.Total != 9900 || b.CreditPaid != 9900 {
		t.Fatalf("B total %d paid from balance %d, hand-worked 9900", b.Totals.Total, b.CreditPaid)
	}
	b = finishPickup(t, b, s.staff)
	wantBooks(t, "B", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 9900})
	rq, _, err := a.Refund(ctx, b.ID, app.RefundInput{Lines: refundLines(itemByName(b, "tea").ID, 1), Reason: "x", Method: "现金"}, owner)
	noErr(t, err)
	if rq.CashPart != 0 || rq.CreditPart != 6900 {
		t.Fatalf("B refund %+v, hand-worked cash 0, balance 6900", rq)
	}
	checked(t, "B-S3 B refunded", b.ID)
	wantBooks(t, "B refund", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 3000})
	if c := creditAt(t, cust, s.branchID); c != 13900 {
		t.Fatalf("balance %d, hand-worked 13900", c)
	}

	c, err := s.placeAs(t, phone, "pickup", two, true, nil)
	noErr(t, err)
	if c.CreditPaid != 13900 {
		t.Fatalf("C paid from balance %d, hand-worked 13900", c.CreditPaid)
	}
	c = finishPickup(t, c, s.staff)
	wantBooks(t, "C", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 16900})
	rq, _, err = a.Refund(ctx, c.ID, app.RefundInput{Lines: refundLines(itemByName(c, "chicken").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	noErr(t, err)
	if rq.CashPart != 9950 || rq.CreditPart != 6950 {
		t.Fatalf("C refund %+v, hand-worked cash 9950, balance 6950", rq)
	}
	checked(t, "B-S3 C refunded into the balance", c.ID)
	wantBooks(t, "C refund", storeBooks(t, s.branchID), map[string]int64{"store_refund": -26850, "store_sales": 9950})
	if cr := creditAt(t, cust, s.branchID); cr != 16900 {
		t.Fatalf("balance %d, hand-worked 16900", cr)
	}
	walletClean(t)
}

// B-S4: the day's trial balance. B-S1's top-up and 288.00 spend on one day:
//
//	principal    0 + 1,000.00 − 240.00 =    760.00
//	bonus        0 +   200.00 −  48.00 =    152.00
//	topup        0 −             1,000.00 = −1,000.00
//	bonus fund   0 −               200.00 =   −200.00
//	stored sales 0 +   288.00             =    288.00
//	closings: 760.00 + 152.00 − 1,000.00 − 200.00 + 288.00 = 0
func TestBalanceSampleTrialBalance(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, true, nil)
	noErr(t, err)
	checked(t, "B-S4 spend", o.ID)
	// The order is handed over before the day is closed. Left waiting, it is
	// cancelled for not being accepted ten minutes later, and when the whole
	// package takes longer than that the money comes back on the closed day
	// (W19 at the final check over everything).
	o = finishPickup(t, o, s.staff)
	checked(t, "B-S4 handed over", o.ID)
	// a day is closed once it has ended (review 5b80f72 M1-6): the day's
	// journals are dated a day back, as if this were the morning after
	day := daysBack(t, s.branchID, 1)
	_, err = a.DB.Exec(ctx, `SELECT wallet_close_day($1, $2::date)`, s.branchID, day)
	noErr(t, err)
	tb, err := a.WalletTrialBalance(ctx, s.branchID, false, day)
	noErr(t, err)
	want := map[string][4]int64{ // opening, credits, debits, closing
		"stored_principal":   {0, 100000, 24000, 76000},
		"stored_bonus":       {0, 20000, 4800, 15200},
		"store_topup":        {0, 0, 100000, -100000},
		"store_bonus":        {0, 0, 20000, -20000},
		"store_stored_sales": {0, 28800, 0, 28800},
	}
	if !tb.Balanced || tb.Unclosed || len(tb.Rows) != len(want) {
		t.Fatalf("trial balance %+v", tb)
	}
	for _, r := range tb.Rows {
		w, ok := want[r.AccountKind]
		if !ok || [4]int64{r.Opening, r.Credits, r.Debits, r.Closing} != w {
			t.Fatalf("%s: %d + %d − %d = %d, hand-worked %v", r.AccountKind, r.Opening, r.Credits, r.Debits, r.Closing, w)
		}
	}
	walletClean(t)
}

// B-S7 (rule W5a): an order that was not paid in full is refunded from what
// it took in. Tea delivered, 161.34: 50.00 from the balance, 100.00 of the
// 111.34 due collected, so 150.00 received. All of it back: cash
// ⌊15000 × 10000 ÷ 15000⌋ = 100.00 outside the books, 50.00 back into the
// balance against store_sales; store_refund only holds the 50.00 that first
// went in.
func TestBalanceSampleUnderpaidRefund(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	first, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	first = finishPickup(t, first, s.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(first.Items[0].ID, 1), Reason: "x", ToCredit: true,
		Amount: i64(5000), Consent: "in_person"}, s.staff)
	noErr(t, err)
	wantBooks(t, "50.00 in", storeBooks(t, s.branchID), map[string]int64{"store_refund": -5000})

	o, err := s.placeAs(t, phone, "delivery", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, true, i64(5000))
	noErr(t, err)
	if o.Totals.Total != 16134 || o.CreditPaid != 5000 {
		t.Fatalf("total %d, from the balance %d, hand-worked 16134 and 5000", o.Totals.Total, o.CreditPaid)
	}
	wantBooks(t, "spent", storeBooks(t, s.branchID), map[string]int64{"store_refund": -5000, "store_sales": 5000})
	o = deliverCollect(t, s, o, 10000)
	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), ReasonKind: "store", Reason: "x", Method: "现金"}, s.staff)
	noErr(t, err)
	if rq.Received != 15000 || rq.CashPart != 10000 || rq.CreditPart != 5000 {
		t.Fatalf("refund %+v, hand-worked received 15000, cash 10000, balance 5000", rq)
	}
	checked(t, "B-S7 refunded", o.ID)
	wantBooks(t, "refunded", storeBooks(t, s.branchID), map[string]int64{"store_refund": -5000, "store_sales": 0})
	if c := creditAt(t, cust, s.branchID); c != 5000 {
		t.Fatalf("balance %d, hand-worked 5000", c)
	}
	walletClean(t)
}

// B-S9 (docs/BALANCE_CHECK.md §4): the shift report only reads the books.
// A store with two shifts from 00:00, so that today's shift day is today:
//
//	top-up: pay 1,000.00 in cash, get 200.00 and two coupons of 50.00
//	top-up: pay 300.00 in cash, get 30.00, then undone (the cash goes back)
//	tea + water, pickup, tax 12% on top, one of the coupons used:
//	  99.00 - 50.00 = 49.00; service 5% 2.45; packaging 10.00;
//	  tax (49.00 + 10.00 + 2.45) x 12% = 7.374 -> 7.37; total 68.82,
//	  paid from stored value 5:1: principal 57.35, bonus 11.47
//
// The day's column says: stored value sold 1,300.00 (300.00 undone), spent
// 68.82 as a takings row of its own, and the drawer holds the 1,000.00.
// It is the reconciliation page's figures to the cent, the shifts add up to
// it, and the books are as clean as before.
func TestBalanceSampleShiftReport(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	setFeature(t, s.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "上午", Start: "00:00", End: "12:00"}, {Name: "下午", Start: "12:00", End: "00:00"}}}, s.staff)
	noErr(t, err)
	if ws.Now == nil || ws.Now.Shift == nil {
		t.Fatalf("shifts run at once: %+v", ws)
	}
	c1, phone := customer(t)
	c2, _ := customer(t)
	s.topupPaid(t, c1, s.big, "cash")
	undone := s.topupPaid(t, c2, s.first, "cash")
	noErr(t, a.RevokeTopup(ctx, s.branchID, undone.ID, "收错了", s.owner))
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	if o.Totals.Total != 6882 || o.CreditPaid != 6882 || o.StoredBonusPaid != 1147 || o.ShiftName != ws.Now.Shift.Name {
		t.Fatalf("the order: total %d, from stored value %d (bonus %d), shift %q", o.Totals.Total, o.CreditPaid, o.StoredBonusPaid, o.ShiftName)
	}
	o = finishPickup(t, o, s.staff)
	checked(t, "B-S9 picked up", o.ID)

	day := ws.Now.ShiftDay
	r, err := a.ShiftDay(ctx, s.branchID, nil, day)
	noErr(t, err)
	k := r.Total.Takings
	if k.Stored.Count != 2 || k.Stored.Paid != 130000 || k.Stored.Bonus != 23000 || k.Stored.Cash != 130000 || k.Stored.Revoked != 30000 ||
		k.Stored.RevokedCash != 30000 || k.Stored.SpentPrincipal != 5735 || k.Stored.SpentBonus != 1147 {
		t.Fatalf("stored value of the day: %+v", k.Stored)
	}
	if k.Total != 6882 || len(k.Rows) != 1 || k.Rows[0].PayType != "stored_value" || k.Rows[0].Amount != 6882 ||
		k.Cash.StoredIn != 100000 || k.Cash.Expected != 100000 {
		t.Fatalf("takings of the day: total %d rows %+v drawer %+v", k.Total, k.Rows, k.Cash)
	}
	if r.Total.Sales.Orders != 1 || r.Total.Sales.Subtotal != 9900 || r.Total.Sales.Discount != 5000 || r.Total.Sales.Total != 6882 {
		t.Fatalf("sales of the day: %+v", r.Total.Sales)
	}
	rc, err := a.Reconciliation(ctx, s.branchID, nil, day, day)
	noErr(t, err)
	if k.Count != rc.Count || k.Total != rc.Total || k.Net != rc.Net || !reflect.DeepEqual(k.Rows, rc.Rows) || k.Cash != rc.Cash ||
		k.Refunds != rc.Refunds || k.Stored != rc.Stored || k.Discounts != rc.Discounts {
		t.Fatalf("the shift day\n %+v\nis not the reconciliation page's day\n %+v", *k, *rc)
	}
	shiftsAddUp(t, r)
	// everything happened in the running shift
	for _, c := range r.Shifts {
		want := int64(0)
		if c.ID == ws.Now.Shift.ID {
			want = 130000
		}
		if c.Takings.Stored.Paid != want {
			t.Fatalf("shift %q: stored value sold %d, want %d", c.Name, c.Takings.Stored.Paid, want)
		}
	}
	walletClean(t)
}

// B-S10: a new store does not sell stored value (docs/MERCHANT_SIGNUP_DESIGN.md
// §8.2, §16 Q6). It is a switch on the way in, not a change to the books:
// while the store is new, a campaign, a customer's top-up and one started
// at the counter are all refused, and nothing is booked at all. Once the
// platform looked at the store, a top-up of 500.00 with 50.00 given books
// as any other:
//
//	customer: principal +500.00, bonus +50.00
//	store: store_topup −500.00, store_bonus −50.00 (together −550.00, the customer's side negated)
func TestBalanceSampleNewStoreStored(t *testing.T) {
	ctx, a := context.Background(), testApp
	lat, lng := 14.5547, 121.0244 // Makati
	in := signupInput(signupPhone())
	in.Place = app.SignupPlace{CountryCode: "PH", Country: "Philippines", City: "Makati", Address: "1 Ayala", Lat: &lat, Lng: &lng}
	out := signup(t, in)
	owner := app.Actor{Type: "staff", ID: out.User.ID}
	// a store that signs up starts basic: its owner turns 充值送 on first
	// (docs/MERCHANT_FEATURES_DESIGN.md F18)
	_, err := a.SetFeature(ctx, out.User, out.BranchID, "stored", true)
	noErr(t, err)
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	noErr(t, a.AcceptStoredTerms(ctx, out.BranchID, owner))
	campaign := app.StoredCampaignInput{Name: "充 500 送 50", Tiers: []app.StoredTierInput{{Pay: 50000, Bonus: 5000}}}
	_, err = a.SaveStoredCampaign(ctx, out.BranchID, 0, campaign, owner)
	wantCode(t, err, "NEW_STORE_LIMIT")
	cust, phone := customer(t)
	_, err = a.CreateTopup(ctx, out.Slug, cust, app.TopupInput{Amount: 50000})
	wantCode(t, err, "NEW_STORE_LIMIT")
	_, err = a.StartStaffTopup(ctx, out.BranchID, app.TopupInput{Phone: phone, Amount: 50000}, owner)
	wantCode(t, err, "NEW_STORE_LIMIT")
	var topups, codes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM topups WHERE branch_id=$1),
		(SELECT count(*) FROM wallet_verifications v JOIN topups p ON p.id = v.topup_id WHERE p.branch_id=$1)`, out.BranchID).
		Scan(&topups, &codes))
	if topups != 0 || codes != 0 {
		t.Fatalf("a new store wrote %d top-ups and %d codes", topups, codes)
	}
	wantBooks(t, "B-S10 new store", storeBooks(t, out.BranchID), map[string]int64{})

	// the platform looked: stored value is the store's to sell
	noErr(t, a.MarkReviewed(ctx, adminActor(t), merchantOfBranch(t, out.BranchID)))
	_, err = a.SaveStoredCampaign(ctx, out.BranchID, 0, campaign, owner)
	noErr(t, err)
	ov, err := a.StoredOverview(ctx, out.BranchID)
	noErr(t, err)
	tp, err := a.CreateTopup(ctx, out.Slug, cust, app.TopupInput{TierID: ov.Campaigns[0].Tiers[0].ID})
	noErr(t, err)
	tp, err = a.ConfirmTopup(ctx, out.BranchID, tp.ID, app.TopupConfirm{PayType: "cash"}, owner)
	noErr(t, err)
	if tp.Status != "paid" || tp.Pay != 50000 || tp.Bonus != 5000 {
		t.Fatalf("top-up %+v", tp)
	}
	wantBooks(t, "B-S10 after review", storeBooks(t, out.BranchID), map[string]int64{"store_topup": -50000, "store_bonus": -5000})
	var principal, bonus int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT
		coalesce(sum(balance) FILTER (WHERE kind='stored_principal'), 0), coalesce(sum(balance) FILTER (WHERE kind='stored_bonus'), 0)
		FROM wallet_accounts WHERE branch_id=$1 AND customer_id=$2`, out.BranchID, cust).Scan(&principal, &bonus))
	if principal != 50000 || bonus != 5000 {
		t.Fatalf("the customer's stored value: principal %d bonus %d, hand-worked 50000 and 5000", principal, bonus)
	}
	walletClean(t)
}

// B-S11 and S23 (docs/CODEX_REVIEW_979ad91 H3, N1; rules P4, P5): an order
// the staff took paid in advance, a water added, the difference paid from the
// customer's store balance with the code texted to them. The store as in
// S16: tax 12% on top, service 5%, packaging 10.00, delivery 69.00.
//
//	the customer holds stored value 1,000.00 + 200.00 = 1,200.00
//	A delivery: tea paid online 161.34; with a water 196.62, 35.28 still due
//	  the balance pays 35.28 (not 196.62): bonus ⌊3528 × 20000 ÷ 120000⌋ = 5.88,
//	  principal 29.40; left 970.60 + 194.12; the order is paid; the rider
//	  takes nothing; online 161.34 + stored value 35.28
//	B the same, then the water is taken off before it leaves: 161.34 again,
//	  the 35.28 (29.40 + 5.88) goes back; left 970.60 + 194.12
//	C pickup: tea paid online 92.34; with a water 127.62; the balance pays
//	  35.28 (5:1 still: 5.88 + 29.40); left 941.20 + 188.24; nothing at the counter
//	D delivery like A, not paid from the balance; the rider takes 20.00 of the
//	  35.28: the balance is refused now (the rest is for the cash page), the
//	  15.28 comes in at the counter
//	E an order like A that the old code left unpaid after the balance paid
//	  the 35.28: delivered, it keeps online 161.34 (the old code wrote it off
//	  as paid from the balance, 0 received); left 911.80 + 182.36
//	F a pickup the old code took all 127.62 from the balance for (principal
//	  106.35, bonus 21.27) although the tea's 92.34 was paid online in
//	  advance: handed over, the 92.34 too much goes back (principal
//	  ⌊9234 × 10635 ÷ 12762⌋ = 76.95, bonus 15.39), and it is C again;
//	  left 882.40 + 176.48
//
// The day: online 161.34 × 4 + 92.34 × 2 = 830.04, stored value 35.28 × 4 =
// 141.12, cash 35.28 (D), together 1,006.44; at the counter 15.28, riders
// took 20.00. The books: stored sales 141.12; the customer holds 1,058.88 =
// 1,200.00 − 141.12.
func TestBalanceSamplePrepaidAddonFromBalance(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	gcash := payPH(t, s.store)
	place := func(service string, prepaid bool, items ...int64) *app.Order {
		t.Helper()
		in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Main St"},
			ServiceType: service, Accept: true}
		for _, id := range items {
			in.Items = append(in.Items, app.StaffLine{ItemID: id, Qty: 1})
		}
		if prepaid {
			in.Pay = &app.PayInput{Type: "online", ChannelID: gcash}
		}
		if service == "delivery" {
			in.ZoneID = &s.zoneID
		}
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
		noErr(t, err)
		return out.Order
	}
	addWater := func(o *app.Order) *app.Order {
		t.Helper()
		r, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
		noErr(t, err)
		if r.Order.PaymentStatus != "unpaid" || *r.Order.AmountReceived != o.Totals.Total || r.Order.Due != 3528 {
			t.Fatalf("after the add-on: %s received %d due %d, hand-worked 35.28 due", r.Order.PaymentStatus,
				*r.Order.AmountReceived, r.Order.Due)
		}
		return r.Order
	}
	spend := func(o *app.Order, holds int64) *app.Order {
		t.Helper()
		sp, err := a.RequestCreditCode(ctx, o.ID, "", "spend", s.staff)
		noErr(t, err)
		if sp.Balance != holds {
			t.Fatalf("the code shows %d, hand-worked %d", sp.Balance, holds)
		}
		o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff)
		noErr(t, err)
		return o
	}
	ready := func(o *app.Order) *app.Order {
		t.Helper()
		var err error
		for _, it := range o.Items {
			if it.PrepStatus != "cancelled" && it.PrepStatus != "ready" {
				o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
				noErr(t, err)
			}
		}
		o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
		noErr(t, err)
		return o
	}
	deliver := func(o *app.Order, collected int64) *app.Order {
		t.Helper()
		o = ready(o)
		o, err := a.AssignRider(ctx, o.ID, s.rider1, s.staff)
		noErr(t, err)
		_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
		noErr(t, err)
		o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, collected)
		noErr(t, err)
		return o
	}
	holds := func(step string, principal, bonus int64) {
		t.Helper()
		if b := storedAt(t, cust, s.branchID); b.Principal != principal || b.Bonus != bonus || b.Credit != 0 {
			t.Fatalf("%s: the customer holds %+v, hand-worked principal %d bonus %d", step, b, principal, bonus)
		}
	}
	paidAs := func(step string, o *app.Order, total, credit, principal, bonus, received int64) {
		t.Helper()
		if o.Totals.Total != total || o.PaymentStatus != "paid" || o.CreditPaid != credit || o.StoredPrincipalPaid != principal ||
			o.StoredBonusPaid != bonus || o.AmountReceived == nil || *o.AmountReceived != received || o.PayType != "online" {
			t.Fatalf("%s: total %d %s, balance %d = %d + %d, received %v by %q; hand-worked %d, %d = %d + %d, %d online",
				step, o.Totals.Total, o.PaymentStatus, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.AmountReceived,
				o.PayType, total, credit, principal, bonus, received)
		}
		checked(t, step, o.ID)
	}

	// A
	o := addWater(place("delivery", true, s.tea))
	o = spend(o, 120000)
	paidAs("A paid from the balance", o, 19662, 3528, 2940, 588, 16134)
	holds("A", 97060, 19412)
	o = deliver(o, 0)
	if o.FulfillmentStatus != "delivered" {
		t.Fatalf("A not delivered: %s", o.FulfillmentStatus)
	}
	paidAs("A delivered", o, 19662, 3528, 2940, 588, 16134)

	// B
	b := addWater(place("delivery", true, s.tea))
	b = spend(b, 116472)
	paidAs("B paid from the balance", b, 19662, 3528, 2940, 588, 16134)
	holds("B spent", 94120, 18824)
	_, err := a.VoidLine(ctx, itemByName(b, "water").ID, app.VoidInput{ReasonKind: "customer", Reason: "不要了",
		ExpectedVersion: b.Version}, s.staff, true)
	noErr(t, err)
	b, err = a.GetOrder(ctx, b.ID)
	noErr(t, err)
	paidAs("B water taken off", b, 16134, 0, 0, 0, 16134)
	holds("B given back", 97060, 19412)

	// C
	c := addWater(place("pickup", true, s.tea))
	if c.Totals.Total != 12762 {
		t.Fatalf("C total %d, hand-worked 12762", c.Totals.Total)
	}
	c = spend(c, 116472)
	paidAs("C paid from the balance", c, 12762, 3528, 2940, 588, 9234)
	holds("C", 94120, 18824)
	c, err = checkedHandoff(a, ctx, ready(c).ID, s.staff)
	noErr(t, err)
	paidAs("C picked up", c, 12762, 3528, 2940, 588, 9234)

	// D
	d := deliver(addWater(place("delivery", true, s.tea)), 2000)
	if d.PaymentStatus != "unpaid" || d.FulfillmentStatus != "delivered" {
		t.Fatalf("D: %s %s", d.PaymentStatus, d.FulfillmentStatus)
	}
	checked(t, "D collected short", d.ID)
	_, err = a.RequestCreditCode(ctx, d.ID, "", "spend", s.staff)
	wantCode(t, err, "CREDIT_AT_DOOR")
	l, err := a.ListCash(ctx, s.branchID)
	noErr(t, err)
	var cc *app.CashCollection
	for _, x := range l {
		if x.OrderID == d.ID {
			cc = x
		}
	}
	if cc == nil || cc.AmountDue != 3528 || cc.Short != 1528 {
		t.Fatalf("D at the door: %+v, hand-worked 35.28 due, 15.28 short", cc)
	}
	_, err = a.SettleShort(ctx, cc.ID, "collected", "", s.staff)
	noErr(t, err)
	d, err = a.GetOrder(ctx, d.ID)
	noErr(t, err)
	paidAs("D the rest at the counter", d, 19662, 0, 0, 0, 19662)
	holds("D", 94120, 18824)

	// E: the old code left it unpaid after the balance paid the difference
	e := spend(addWater(place("delivery", true, s.tea)), 112944)
	tamper(t, `UPDATE orders SET payment_status='unpaid' WHERE id=$1`, e.ID)
	e = deliver(e, 0)
	paidAs("E delivered", e, 19662, 3528, 2940, 588, 16134)
	holds("E", 91180, 18236)

	// F: the old code took the whole order from the balance although the
	// tea was paid online in advance (H3)
	f := spend(place("pickup", false, s.tea, s.water), 109416)
	if f.Totals.Total != 12762 || f.CreditPaid != 12762 {
		t.Fatalf("F paid %d of %d from the balance", f.CreditPaid, f.Totals.Total)
	}
	tamper(t, `UPDATE orders SET amount_received=9234, pay_type='online', pay_channel_id=$2, pay_method='GCash' WHERE id=$1`,
		f.ID, gcash)
	f, err = checkedHandoff(a, ctx, ready(f).ID, s.staff)
	noErr(t, err)
	paidAs("F picked up", f, 12762, 3528, 2940, 588, 9234)
	holds("F", 88240, 17648)

	rc := reconToday(t, s.store)
	if reconRow(rc, "online") != 83004 || reconRow(rc, "stored_value") != 14112 || reconRow(rc, "cash") != 3528 ||
		rc.Total != 100644 || rc.Cash.Counter != 1528 || rc.Cash.RiderCollected != 2000 || rc.Cash.LateCash != 1528 {
		t.Fatalf("the day: rows %+v total %d cash %+v; hand-worked online 830.04, stored value 141.12, cash 35.28, "+
			"together 1,006.44, at the counter 15.28, riders 20.00", rc.Rows, rc.Total, rc.Cash)
	}
	wantBooks(t, "B-S11", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 14112})
	walletClean(t)
}

// B-S12: an order paid in advance, the add-on paid from the balance, then
// cancelled (PRICING_CHECK.md P6, S28; codex review 979ad91 N3). The
// balance gets its part back by itself; only what was paid in advance is
// left to give back, the way it was paid.
//
//	top-up 1,000.00 + 200.00; tea for pickup, 92.34 by GCash in advance
//	water added: 127.62, 35.28 from the balance: principal 29.40, bonus floor(3528 x 20000 / 120000) = 5.88
//	cancelled: stored_return 35.28 (29.40 + 5.88), the customer holds 1,000.00 + 200.00 again
//	taken in beyond what it came to: 92.34 + 0 - 0 = 92.34, not 127.62; given back by GCash
func TestBalanceSamplePrepaidCancelledBalanceBack(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	gcash := payPH(t, s.store)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member: app.MemberInput{Phone: phone, Source: "wechat"}, ServiceType: "pickup", Accept: true,
		Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}, Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	noErr(t, err)
	r, err := a.StaffAddon(ctx, out.Order.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	noErr(t, err)
	if r.Order.Totals.Total != 12762 || r.Order.Due != 3528 {
		t.Fatalf("water added: total %d due %d, hand-worked 127.62 and 35.28", r.Order.Totals.Total, r.Order.Due)
	}
	sp, err := a.RequestCreditCode(ctx, r.Order.ID, "", "spend", s.staff)
	noErr(t, err)
	o, err := a.SpendCreditByCode(ctx, r.Order.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.CreditPaid != 3528 || o.StoredPrincipalPaid != 2940 || o.StoredBonusPaid != 588 || o.Overpaid != 0 {
		t.Fatalf("from the balance: %s %d = %d + %d, overpaid %d; hand-worked 35.28 = 29.40 + 5.88, nothing overpaid",
			o.PaymentStatus, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.Overpaid)
	}
	checked(t, "B-S12 the add-on from the balance", o.ID)
	if b := storedAt(t, cust, s.branchID); b.Principal != 97060 || b.Bonus != 19412 {
		t.Fatalf("spent: the customer holds %+v, hand-worked 970.60 + 194.12", b)
	}
	o, err = a.StaffCancel(ctx, o.ID, o.Version, "顾客不要了", s.staff)
	noErr(t, err)
	if o.CreditPaid != 0 || o.Overpaid != 9234 || o.OverpaidOwed != 9234 || !o.OverpaidOpen {
		t.Fatalf("cancelled: balance %d, overpaid %d owed %d open %v; hand-worked 0 and 92.34 to give back",
			o.CreditPaid, o.Overpaid, o.OverpaidOwed, o.OverpaidOpen)
	}
	checked(t, "B-S12 cancelled", o.ID)
	if b := storedAt(t, cust, s.branchID); b.Principal != 100000 || b.Bonus != 20000 || b.Credit != 0 {
		t.Fatalf("cancelled: the customer holds %+v, hand-worked 1,000.00 + 200.00", b)
	}
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	noErr(t, err)
	if o.OverpaidBack != 9234 || o.OverpaidOwed != 0 || o.OverpaidRefunds[0].PayType != "online" || o.OverpaidRefunds[0].Method != "GCash" {
		t.Fatalf("given back: %d owed %d %+v; hand-worked 92.34 by GCash", o.OverpaidBack, o.OverpaidOwed, o.OverpaidRefunds)
	}
	checked(t, "B-S12 given back", o.ID)
	rc := reconToday(t, s.store)
	if rc.Total != 0 || reconRow(rc, "stored_value") != 0 || rc.Overpaid.In != 9234 || rc.Overpaid.Out != 9234 || rc.Overpaid.CashIn != 0 {
		t.Fatalf("the day: total %d rows %+v overpaid %+v; hand-worked no takings, 92.34 in and out by GCash", rc.Total, rc.Rows, rc.Overpaid)
	}
	wantBooks(t, "B-S12", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})
	walletClean(t)
}

// B-S21: a parcel order (集运单, docs/PARCEL_DESIGN.md §10.4) paid from
// stored value, cancelled before it left, asked for again on another line.
// No new kind of entry: stored_spend and stored_return as for any order.
//
//	top-up 1,000.00 + 200.00
//	air general, one box 1,500 g: 300.00 + 120.00 = 420.00, photos 20.00 → 440.00
//	paid from the balance: bonus ⌊44000 × 20000 ÷ 120000⌋ = 73.33, principal 366.67
//	the store cancels: stored_return 440.00 (366.67 + 73.33), nothing else to give back
//	sea general, the same box: the least 3,000 g × 95.00 = 285.00, photos 20.00 → 305.00
//	paid from the balance: bonus ⌊30500 × 20000 ÷ 120000⌋ = 50.83, principal 254.17
//	the customer holds 745.83 + 149.17 = 895.00 = 1,200.00 − 305.00
func TestBalanceSampleParcelStored(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Bo")
	s.topupPaid(t, c.id, s.big, "cash")
	p := s.stored(t, c, 1500, 0, 0)
	box := []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}}

	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.photo}})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: box, Done: []int64{s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "B-S21 air quoted", o, 44000)
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{UseBalance: true})
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.PaymentMethod != "prepaid" || o.CreditPaid != 44000 ||
		o.StoredPrincipalPaid != 36667 || o.StoredBonusPaid != 7333 || o.Parcel.Status != "ready" {
		t.Fatalf("from the balance: %s %s %d = %d + %d, %s; hand-worked 440.00 = 366.67 + 73.33",
			o.PaymentStatus, o.PaymentMethod, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.Parcel.Status)
	}
	checked(t, "B-S21 paid from the balance", o.ID)
	if b := storedAt(t, c.id, s.branchID); b.Principal != 63333 || b.Bonus != 12667 {
		t.Fatalf("spent: the customer holds %+v, hand-worked 633.33 + 126.67", b)
	}
	wantBooks(t, "B-S21 paid", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 44000})

	o, err = a.CancelShipment(ctx, o.ID, "顾客改走海运", s.staff)
	noErr(t, err)
	if o.CreditPaid != 0 || o.Overpaid != 0 || o.OverpaidOpen {
		t.Fatalf("cancelled: balance %d overpaid %d open %v; hand-worked all back to the balance, nothing to give back",
			o.CreditPaid, o.Overpaid, o.OverpaidOpen)
	}
	checked(t, "B-S21 cancelled", o.ID)
	if b := storedAt(t, c.id, s.branchID); b.Principal != 100000 || b.Bonus != 20000 {
		t.Fatalf("cancelled: the customer holds %+v, hand-worked 1,000.00 + 200.00", b)
	}
	wantBooks(t, "B-S21 cancelled", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})

	placed, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.sea,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.photo}})
	noErr(t, err)
	o, err = a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: box, Done: []int64{s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "B-S21 sea quoted", o, 30500)
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{UseBalance: true})
	noErr(t, err)
	if o.CreditPaid != 30500 || o.StoredPrincipalPaid != 25417 || o.StoredBonusPaid != 5083 {
		t.Fatalf("sea from the balance: %d = %d + %d; hand-worked 305.00 = 254.17 + 50.83", o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	checked(t, "B-S21 sea paid", o.ID)
	o = s.ship(t, o, s.sea)
	o, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "picked_up" || o.PayType != "credit" {
		t.Fatalf("picked up: %s, paid by %s; hand-worked all from the balance", o.FulfillmentStatus, o.PayType)
	}
	checked(t, "B-S21 picked up", o.ID)
	if b := storedAt(t, c.id, s.branchID); b.Principal != 74583 || b.Bonus != 14917 {
		t.Fatalf("at the end: the customer holds %+v, hand-worked 745.83 + 149.17", b)
	}
	wantBooks(t, "B-S21", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 30500})
	walletClean(t)
}

// B-S22: a parcel claim paid into the customer's balance at the store (理赔,
// docs/PARCEL_DESIGN.md §5.7, JY12), the shipment's own money refunded into
// it too, part of the balance spent, part of the claim given in cash after
// all. New entries: claim_credit (the balance +x, the store's claims −x) and
// claim_revoke (the balance −y, the store's claims +y).
//
//	air general, one parcel 1,500 g declared ¥200.00, not insured:
//	  freight 300.00 + 120.00 = 420.00, paid in cash at the store
//	lost on the way: suggested 420.00 × 3 = 1,260.00 (not over ¥200.00 × 7.5 = 1,500.00)
//	paid into the balance: balance 1,260.00, the store's claims −1,260.00
//	the shipment's 420.00 refunded into the balance: balance 1,680.00, store_refund −420.00
//	sea general, one parcel 2,000 g: the least 3,000 g × 95.00 = 285.00 from the balance:
//	  balance 1,395.00, store_sales 285.00
//	500.00 of the claim given in cash: balance 895.00, the store's claims −760.00
//	800.00 more asked: only 1,260.00 − 500.00 = 760.00 is left → refused
//	books: 895.00 − 760.00 − 420.00 + 285.00 = 0
//	the day: one claim, 1,260.00 into balances; 500.00 of it left the drawer
func TestBalanceSampleParcelClaim(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Cy")
	owner := ownerOf(t, s.branchID)
	p := s.stored(t, c, 1500, 20000, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}}},
		s.staff)
	noErr(t, err)
	wantTotal(t, "B-S22 air quoted", o, 42000)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	checked(t, "B-S22 paid in cash", o.ID)
	// out of the warehouse, never arrived
	bt, err := a.CreateBatch(ctx, s.branchID, app.ShipBatchInput{LineID: s.air, DepartOn: time.Now().Format("2006-01-02"),
		Carrier: "CX 912"}, s.staff)
	noErr(t, err)
	_, err = a.LoadBox(ctx, s.branchID, bt.ID, o.Parcel.Boxes[0].Code, s.staff)
	noErr(t, err)
	_, err = a.DepartBatch(ctx, s.branchID, bt.ID, s.staff)
	noErr(t, err)
	checked(t, "B-S22 departed", o.ID)

	cl, err := a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "lost", Note: "两周没有动静"})
	noErr(t, err)
	if cl.Suggested != 126000 || cl.Status != "open" || len(cl.ParcelIDs) != 1 {
		t.Fatalf("claim %+v; hand-worked 420.00 × 3 = 1,260.00 for the one parcel", cl)
	}
	checked(t, "B-S22 claimed", o.ID)
	cl, err = a.DecideClaim(ctx, s.branchID, cl.ID, app.ClaimDecision{Pay: true, Amount: 126000, Method: "balance", IdemKey: uniq("d")}, owner)
	noErr(t, err)
	if cl.Status != "paid" || cl.Amount != 126000 {
		t.Fatalf("paid %+v", cl)
	}
	checked(t, "B-S22 claim paid", o.ID)
	if b := creditAt(t, c.id, s.branchID); b != 126000 {
		t.Fatalf("balance %d, hand-worked 1,260.00", b)
	}
	wantBooks(t, "B-S22 claim paid", storeBooks(t, s.branchID), map[string]int64{"store_topup": 0, "store_claim": -126000})

	o, err = a.ParcelOrderOf(ctx, s.branchID, o.ID)
	noErr(t, err)
	if len(o.Items) != 1 {
		t.Fatalf("lines %v", feeLines(o))
	}
	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "丢件", Method: "现金",
		ToCredit: true, Consent: "chat"}, owner)
	noErr(t, err)
	// paid in cash, going into the balance as she agreed (ToCredit)
	if rq.Received != 42000 || rq.CashPart != 42000 || rq.CreditPart != 0 {
		t.Fatalf("refund %+v, hand-worked 420.00 paid in cash", rq)
	}
	checked(t, "B-S22 refunded into the balance", o.ID)
	if b := creditAt(t, c.id, s.branchID); b != 168000 {
		t.Fatalf("balance %d, hand-worked 1,680.00", b)
	}

	q := s.stored(t, c, 2000, 0, 0)
	placed, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{q}, LineID: s.sea,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o2, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 2000, L: 20, W: 20, H: 20}}},
		s.staff)
	noErr(t, err)
	wantTotal(t, "B-S22 sea quoted", o2, 28500)
	o2, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{UseBalance: true})
	noErr(t, err)
	if o2.CreditPaid != 28500 || o2.PaymentStatus != "paid" {
		t.Fatalf("from the balance: %d %s; hand-worked 285.00", o2.CreditPaid, o2.PaymentStatus)
	}
	checked(t, "B-S22 spent", o2.ID)
	if b := creditAt(t, c.id, s.branchID); b != 139500 {
		t.Fatalf("balance %d, hand-worked 1,395.00", b)
	}

	cl, err = a.RevokeClaim(ctx, s.branchID, cl.ID, app.ClaimRevoke{Amount: 50000, Way: "cash", IdemKey: uniq("r")}, owner)
	noErr(t, err)
	if cl.Revoked != 50000 {
		t.Fatalf("revoked %d, want 500.00", cl.Revoked)
	}
	checked(t, "B-S22 given in cash", o.ID)
	if b := creditAt(t, c.id, s.branchID); b != 89500 {
		t.Fatalf("balance %d, hand-worked 895.00", b)
	}
	_, err = a.RevokeClaim(ctx, s.branchID, cl.ID, app.ClaimRevoke{Amount: 80000, Way: "cash", IdemKey: uniq("r")}, owner)
	wantCode(t, err, "REVOKE_TOO_MUCH")
	wantBooks(t, "B-S22", storeBooks(t, s.branchID), map[string]int64{"store_topup": 0, "store_claim": -76000, "store_refund": -42000,
		"store_sales": 28500})
	rc := reconToday(t, s.store)
	if rc.Claims.Count != 1 || rc.Claims.ToBalance != 126000 || rc.Claims.Total != 126000 || rc.Claims.Revoked != 50000 ||
		rc.Claims.RevokedCash != 50000 || rc.Cash.ClaimsOut != 50000 {
		t.Fatalf("the day's claims %+v, drawer out %d; hand-worked one, 1,260.00, 500.00 in cash", rc.Claims, rc.Cash.ClaimsOut)
	}
	walletClean(t)
}

// B-S23 (also docs/PRICING_CHECK.md S60, docs/PARCEL_DESIGN.md §21): a
// top-up's coupon used on a parcel order, the transfer for the rest not
// seen by the store, the quote unpaid again with everything back, then paid
// again. No new kind of entry: stored_spend, then stored_return.
//
//	the store sells goods and parcels; parcel offer 满 1,200 减 50
//	top-up 1,000.00 + 200.00 with two no-minimum coupons of 50.00: for goods
//	  and parcel orders (what the store sells, §21.3)
//	the S54 shipment: 1,260.00 + 50.00 + 40.00 + 20.00 + 120.00 = 1,490.00,
//	  the offer 50.00: quoted 1,440.00
//	a coupon 50.00: 1,390.00; the balance 1,200.00 (bonus ⌊120,000 × 20,000
//	  ÷ 120,000⌋ = 200.00, principal 1,000.00); 190.00 by transfer
//	transfer not seen: stored_return 1,000.00 + 200.00, the coupon unused,
//	  the offer's use given back, 1,440.00 to pay, nothing paid
//	paid again the same way, the transfer seen: 190.00 received
func TestBalanceSampleParcelTransferRefused(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Cy")
	promo := s.promo(t, app.PromotionInput{Name: "集运满1200减50", Scope: "parcel", Kind: "amount_off", Threshold: 120000, Value: 5000})
	// the offer's uses, and its rows of uses (one per order, applied)
	used := func() (n int, rows int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT used_count, (SELECT count(*) FROM promotion_redemptions WHERE promotion_id=$1 AND status='applied')
			FROM promotions WHERE id=$1`, promo).Scan(&n, &rows))
		return n, rows
	}
	s.topupPaid(t, c.id, s.big, "cash")
	var gift int64
	var kinds []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT id, order_kinds FROM customer_coupons WHERE customer_id=$1 AND topup_id IS NOT NULL
		ORDER BY id LIMIT 1`, c.id).Scan(&gift, &kinds))
	if !reflect.DeepEqual(kinds, []string{app.KindGoods, app.KindParcel}) {
		t.Fatalf("the top-up's coupon is for %v; hand-worked goods and parcel orders", kinds)
	}
	pa := s.stored(t, c, 2000, 50000, 34)
	pb := s.stored(t, c, 2320, 30000, 15)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa, pb}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.reinforce, s.photo}, Insure: true})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}},
		Done: []int64{s.reinforce, s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "S60 quoted, 1,490.00 − 50.00", o, 144000)
	if promoOf(t, o.ID) != promo {
		t.Fatalf("quoted without the offer: %v", feeLines(o))
	}
	checked(t, "S60 quoted", o.ID)

	pv, err := a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, []int64{gift})
	noErr(t, err)
	if pv.Totals.Total != 139000 || len(pv.Applied) != 1 || pv.Applied[0].ID != gift || pv.Applied[0].Amount != 5000 {
		t.Fatalf("the top-up's coupon on the parcel order: %+v %+v; hand-worked 1,390.00", pv.Totals, pv.Applied)
	}
	pay := app.ParcelPayInput{CouponIDs: []int64{gift}, UseBalance: true, Way: "transfer", ChannelID: gcash(t), Ref: "GC60"}
	paid := func(step string) *app.Order {
		t.Helper()
		o, err := a.PayParcel(ctx, placed.AccessToken, c.phone, pay)
		noErr(t, err)
		wantTotal(t, step, o, 139000)
		if o.CreditPaid != 120000 || o.StoredPrincipalPaid != 100000 || o.StoredBonusPaid != 20000 || o.Parcel.PayClaim == nil ||
			o.Parcel.PayClaim.Amount != 19000 || o.DisplayStatus != "parcel_checking" {
			t.Fatalf("%s: balance %d = %d + %d, claim %+v, %s; hand-worked 1,200.00 = 1,000.00 + 200.00, 190.00 by transfer",
				step, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.Parcel.PayClaim, o.DisplayStatus)
		}
		shares := []int64{}
		for _, it := range o.Items {
			shares = append(shares, it.DiscountShare)
		}
		if !reflect.DeepEqual(shares, []int64{8456, 336, 268, 134, 806}) {
			t.Fatalf("%s: shares %v, hand-worked 8,456 / 336 / 268 / 134 / 806", step, shares)
		}
		if st, on := couponStatus(t, gift); st != "used" || on == nil || *on != o.ID {
			t.Fatalf("%s: the coupon is %s", step, st)
		}
		if n, rows := used(); n != 1 || rows != 1 {
			t.Fatalf("%s: the offer used %d times (%d rows)", step, n, rows)
		}
		checked(t, step, o.ID)
		if b := storedAt(t, c.id, s.branchID); b.Principal != 0 || b.Bonus != 0 {
			t.Fatalf("%s: the customer holds %+v, hand-worked nothing", step, b)
		}
		wantBooks(t, step, storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
			"store_stored_sales": 120000})
		return o
	}
	o = paid("S60 the coupon, the balance and a transfer")

	// the store did not see the transfer: the quote is unpaid again
	o, err = a.ConfirmParcelPay(ctx, s.branchID, o.ID, false, s.staff)
	noErr(t, err)
	wantTotal(t, "S60 transfer not seen, 1,490.00 − 50.00", o, 144000)
	if o.CreditPaid != 0 || o.StoredPrincipalPaid != 0 || o.StoredBonusPaid != 0 || o.PaymentStatus != "unpaid" ||
		o.Parcel.CommittedAt != nil || o.Parcel.PayClaim != nil || o.DisplayStatus != "parcel_quoted" || promoOf(t, o.ID) != promo {
		t.Fatalf("not seen: balance %d (%d + %d), %s, committed %v, claim %+v, %s",
			o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.PaymentStatus, o.Parcel.CommittedAt, o.Parcel.PayClaim, o.DisplayStatus)
	}
	for _, d := range o.Discounts {
		if d.CouponID != nil {
			t.Fatalf("not seen: a coupon still on the order %+v", o.Discounts)
		}
	}
	if st, on := couponStatus(t, gift); st != "unused" || on != nil {
		t.Fatalf("not seen: the coupon is %s", st)
	}
	if n, rows := used(); n != 0 || rows != 0 {
		t.Fatalf("not seen: the offer used %d times (%d rows)", n, rows)
	}
	checked(t, "S60 transfer not seen", o.ID)
	if b := storedAt(t, c.id, s.branchID); b.Principal != 100000 || b.Bonus != 20000 {
		t.Fatalf("not seen: the customer holds %+v, hand-worked 1,000.00 + 200.00", b)
	}
	wantBooks(t, "S60 not seen", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})
	// the store's counter may take the payment now (it could not before)
	pv, err = a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, []int64{gift})
	noErr(t, err)
	if pv.Totals.Total != 139000 {
		t.Fatalf("the preview again %+v; hand-worked 1,390.00", pv.Totals)
	}

	// paid again the same way; this time the transfer is seen
	o = paid("S60 paid again")
	o, err = a.ConfirmParcelPay(ctx, s.branchID, o.ID, true, s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.Parcel.Status != "ready" || o.AmountReceived == nil || *o.AmountReceived != 19000 || o.Totals.Total != 139000 {
		t.Fatalf("transfer seen: %s %s %v %d; hand-worked 190.00 received", o.PaymentStatus, o.Parcel.Status, o.AmountReceived, o.Totals.Total)
	}
	checked(t, "S60 transfer seen", o.ID)
	if n, rows := used(); n != 1 || rows != 1 {
		t.Fatalf("seen: the offer used %d times (%d rows)", n, rows)
	}
	walletClean(t)
}

// bookAccounts is every side account (not a customer's) of a book: a
// store's id, or minus a merchant's for its shared wallet.
func bookAccounts(t *testing.T, scope int64) map[string]int64 {
	t.Helper()
	// the wallet: a merchant's platform fees are a book of their own beside
	// it (fee_due, fee_charged), with samples of their own (B-S73)
	return kv(t, `SELECT kind, sum(balance)::bigint FROM wallet_accounts WHERE scope_id=$1 AND customer_id IS NULL
		AND NOT starts_with(kind, 'fee_') GROUP BY kind`, scope)
}

// B-S39 (W47–W49): one wallet for the chain; Makati tops up, BGC spends,
// Ortigas pays back.
//
//	Makati: top-up 1,000.00 + 100.00 by the head office's offer (W52) into the shared wallet:
//	  principal +1,000.00, bonus +100.00; store_topup −1,000.00, store_bonus −100.00
//	BGC: 330.00 all from stored value, in proportion (W9):
//	  principal 330.00 × 1,000 ÷ 1,100 = 300.00, bonus 30.00; store_stored_sales +330.00
//	  left: principal 700.00, bonus 70.00
//	Ortigas: paid back for the customer's reasons (W14): bonus used 100.00 − 70.00 = 30.00,
//	  paid out 700.00 − 30.00 = 670.00, kept back 30.00, void 70.00
//	the shared wallet: −1,000 − 100 + 330 + 670 + 30 + 70 = 0; the customer holds 0
//
// Each journal names the store that did it; the stores' own books are untouched.
func TestBalanceSampleChainWallet(t *testing.T) {
	ctx, a := context.Background(), testApp
	w := newWalletChain(t)
	mv, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	if mv.Customers != 0 || mv.Moved != 0 {
		t.Fatalf("nothing to put together: %+v", mv)
	}
	book := -w.mid
	_, plan := w.hqPlan(t, app.StoredCampaignInput{Name: "总部充1000送100", Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 10000}}})
	cust, phone := customer(t)
	tp := w.topup(t, w.makati, cust, app.TopupInput{TierID: plan[100000]})
	wantJournal(t, "B-S39 top-up at Makati", `j.topup_id = $1 AND j.kind = 'topup'`, tp.ID, w.makati, w.mid,
		map[string]int64{"stored_principal": 100000, "stored_bonus": 10000, "store_topup": -100000, "store_bonus": -10000})
	wantBooks(t, "B-S39 top-up", bookAccounts(t, book), map[string]int64{"store_topup": -100000, "store_bonus": -10000})

	o := w.order(t, w.bgc, phone, true, "B-S39 BGC spends from the wallet topped up at Makati")
	if o.CreditPaid != 33000 || o.StoredPrincipalPaid != 30000 || o.StoredBonusPaid != 3000 {
		t.Fatalf("B-S39 spend: %d = principal %d + bonus %d; hand-worked 33000 = 30000 + 3000",
			o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	wantJournal(t, "B-S39 spend at BGC", `j.order_id = $1 AND j.kind = 'stored_spend'`, o.ID, w.bgc, w.mid,
		map[string]int64{"stored_principal": -30000, "stored_bonus": -3000, "store_stored_sales": 33000})
	if h := held(t, cust, book); h["stored_principal"] != 70000 || h["stored_bonus"] != 7000 {
		t.Fatalf("B-S39 left %+v, hand-worked 70000 + 7000", h)
	}

	q, err := a.StoredCashout(ctx, w.ortigas, cust, app.CashoutInput{Reason: "customer", PayType: "cash", Consent: "in_person",
		Expect: i64(67000), IdemKey: uniq("bs39")}, w.owner[w.ortigas])
	noErr(t, err)
	if q.BonusUsed != 3000 || q.PaidOut != 67000 || q.Clawback != 3000 || q.Bonus != 7000 {
		t.Fatalf("B-S39 payback %+v, hand-worked used 3000, paid 67000, kept 3000, void 7000", q)
	}
	var cashout int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stored_cashouts WHERE customer_id=$1 AND branch_id=$2`, cust, w.ortigas).Scan(&cashout))
	wantJournal(t, "B-S39 payback at Ortigas", `j.cashout_id = $1 AND j.kind = 'stored_cashout'`, cashout, w.ortigas, w.mid,
		map[string]int64{"stored_principal": -70000, "stored_bonus": -7000, "store_cashout": 67000, "store_clawback": 3000,
			"store_bonus_void": 7000})
	wantBooks(t, "B-S39 the shared wallet", bookAccounts(t, book), map[string]int64{"store_topup": -100000, "store_bonus": -10000,
		"store_stored_sales": 33000, "store_cashout": 67000, "store_clawback": 3000, "store_bonus_void": 7000})
	for _, id := range []int64{w.makati, w.bgc, w.ortigas, book} {
		if h := held(t, cust, id); len(h) != 0 {
			t.Fatalf("B-S39 the customer still holds in book %d: %+v", id, h)
		}
	}
	for _, id := range []int64{w.makati, w.bgc, w.ortigas} {
		wantBooks(t, "B-S39 a store's own book", bookAccounts(t, id), map[string]int64{})
	}
	walletClean(t)
}

// B-S40 (W51): the wallets put together.
//
//	before: Makati principal 200.00, bonus 20.00, refund balance 50.00; BGC principal 100.00
//	Makati merge_out: principal −200.00, bonus −20.00, refund balance −50.00, store_merge +270.00
//	  merge_in (the shared wallet, done at Makati): +200.00, +20.00, +50.00, store_merge −270.00
//	BGC merge_out: principal −100.00, store_merge +100.00
//	  merge_in (done at BGC): principal +100.00, store_merge −100.00
//	after: the shared wallet holds principal 300.00, bonus 20.00, refund balance 50.00 for the
//	  customer, store_merge −370.00; Makati's book store_merge +270.00 against the refund of
//	  −50.00 and the top-up of −200.00 − 20.00; BGC's +100.00 against −100.00: each adds up to 0
//	asked again with the same key: nothing more is written
func TestBalanceSampleChainMerge(t *testing.T) {
	ctx, a := context.Background(), testApp
	w := newWalletChain(t)
	cust, phone := customer(t)
	o := w.order(t, w.makati, phone, false, "B-S40 paid in cash at Makati")
	o = finishPickup(t, o, w.staff)
	_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "凉了", ToCredit: true,
		Consent: "in_person", Amount: i64(5000)}, w.staff)
	noErr(t, err)
	checked(t, "B-S40 50.00 kept as a balance at Makati", o.ID)
	w.topup(t, w.makati, cust, app.TopupInput{TierID: w.tiers[w.makati][20000]})
	w.topup(t, w.bgc, cust, app.TopupInput{Amount: 10000})
	wantBooks(t, "B-S40 Makati before", bookAccounts(t, w.makati), map[string]int64{"store_refund": -5000, "store_topup": -20000,
		"store_bonus": -2000})
	wantBooks(t, "B-S40 BGC before", bookAccounts(t, w.bgc), map[string]int64{"store_topup": -10000})

	key := uniq("w")
	before := journalCount(t)
	mv, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", key)
	noErr(t, err)
	if mv.Customers != 1 || mv.Moved != 37000 {
		t.Fatalf("B-S40 moved %d for %d customers, hand-worked 37000 for the one customer (at two stores)", mv.Moved, mv.Customers)
	}
	out := func(id int64) string { return `j.kind = 'merge_out' AND j.branch_id = ` + itoa(id) + ` AND j.id > $1` }
	in := func(id int64) string { return `j.kind = 'merge_in' AND j.branch_id = ` + itoa(id) + ` AND j.id > $1` }
	wantStoreJournal(t, "B-S40 Makati merge_out", out(w.makati), before, w.makati,
		map[string]int64{"stored_principal": -20000, "stored_bonus": -2000, "store_credit": -5000, "store_merge": 27000})
	wantJournal(t, "B-S40 Makati merge_in", in(w.makati), before, w.makati, w.mid,
		map[string]int64{"stored_principal": 20000, "stored_bonus": 2000, "store_credit": 5000, "store_merge": -27000})
	wantStoreJournal(t, "B-S40 BGC merge_out", out(w.bgc), before, w.bgc,
		map[string]int64{"stored_principal": -10000, "store_merge": 10000})
	wantJournal(t, "B-S40 BGC merge_in", in(w.bgc), before, w.bgc, w.mid,
		map[string]int64{"stored_principal": 10000, "store_merge": -10000})
	if h := held(t, cust, -w.mid); h["stored_principal"] != 30000 || h["stored_bonus"] != 2000 || h["store_credit"] != 5000 || len(h) != 3 {
		t.Fatalf("B-S40 the shared wallet holds %+v, hand-worked 30000 + 2000 + 5000", h)
	}
	for _, id := range []int64{w.makati, w.bgc} {
		if h := held(t, cust, id); len(h) != 0 {
			t.Fatalf("B-S40 store %d still holds %+v", id, h)
		}
	}
	wantBooks(t, "B-S40 Makati after", bookAccounts(t, w.makati), map[string]int64{"store_refund": -5000, "store_topup": -20000,
		"store_bonus": -2000, "store_merge": 27000})
	wantBooks(t, "B-S40 BGC after", bookAccounts(t, w.bgc), map[string]int64{"store_topup": -10000, "store_merge": 10000})
	wantBooks(t, "B-S40 the shared wallet", bookAccounts(t, -w.mid), map[string]int64{"store_merge": -37000})
	if n := journalCount(t) - before; n != 4 {
		t.Fatalf("B-S40 wrote %d journals, hand-worked 4", n)
	}
	again, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", key)
	noErr(t, err)
	if again.ID != mv.ID || journalCount(t)-before != 4 {
		t.Fatalf("B-S40 asked again it merged again: %+v", again)
	}
	walletClean(t)
}

// B-S43 (W52): the head office's top-up offer at every store of the shared
// wallet; its limits count over all of them.
//
//	the offer: X 1,000.00 + 100.00, 2 in all, 1 for each customer; Y 500.00 + 30.00, first top-up only
//	A takes X at Makati: principal +1,000.00, bonus +100.00; store_topup −1,000.00, store_bonus −100.00 (done at Makati)
//	B takes X at BGC: the same, done at BGC
//	C asks X at Ortigas: refused, 2 of 2 taken; A asks Y at BGC: refused, A topped up before (at Makati);
//	  A asks X at Ortigas: refused, A took it
//	C takes Y at Ortigas: principal +500.00, bonus +30.00; store_topup −500.00, store_bonus −30.00
//	the shared wallet: store_topup −2,500.00, store_bonus −230.00; the customers hold
//	  1,100.00 + 1,100.00 + 530.00 = 2,730.00 = 2,500.00 + 230.00; the stores' own books are untouched
//	the head office's page: 3 top-ups, 2,500.00 paid, 230.00 given; Makati 1 / 1,000.00 / 100.00,
//	  BGC 1 / 1,000.00 / 100.00, Ortigas 1 / 500.00 / 30.00
func TestBalanceSampleHQStored(t *testing.T) {
	ctx, a := context.Background(), testApp
	w := newWalletChain(t)
	_, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	book := -w.mid
	camp, plan := w.hqPlan(t, app.StoredCampaignInput{Name: "总部储值", Tiers: []app.StoredTierInput{
		{Pay: 100000, Bonus: 10000, PerCustomer: ptr(1), Quota: ptr(2)}, {Pay: 50000, Bonus: 3000, FirstOnly: true}}})
	x, y := plan[100000], plan[50000]
	custA, _ := customer(t)
	custB, _ := customer(t)
	custC, _ := customer(t)

	tp := w.topup(t, w.makati, custA, app.TopupInput{TierID: x})
	wantJournal(t, "B-S43 A takes X at Makati", `j.topup_id = $1 AND j.kind = 'topup'`, tp.ID, w.makati, w.mid,
		map[string]int64{"stored_principal": 100000, "stored_bonus": 10000, "store_topup": -100000, "store_bonus": -10000})
	tp = w.topup(t, w.bgc, custB, app.TopupInput{TierID: x})
	wantJournal(t, "B-S43 B takes X at BGC", `j.topup_id = $1 AND j.kind = 'topup'`, tp.ID, w.bgc, w.mid,
		map[string]int64{"stored_principal": 100000, "stored_bonus": 10000, "store_topup": -100000, "store_bonus": -10000})
	refused := func(step string, id, cust, tier int64, why string) {
		t.Helper()
		_, err := a.CreateTopup(ctx, w.slugOf(t, id), cust, app.TopupInput{TierID: tier})
		var e *app.Error
		if !errors.As(err, &e) || e.Code != "STORED_TIER_CLOSED" || e.Details.(map[string]any)["why"] != why {
			t.Fatalf("%s: %v, hand-worked closed by %s", step, err, why)
		}
	}
	refused("B-S43 C asks X at Ortigas", w.ortigas, custC, x, "quota")
	refused("B-S43 A asks Y at BGC", w.bgc, custA, y, "first_only")
	refused("B-S43 A asks X at Ortigas", w.ortigas, custA, x, "per_customer")
	tp = w.topup(t, w.ortigas, custC, app.TopupInput{TierID: y})
	wantJournal(t, "B-S43 C takes Y at Ortigas", `j.topup_id = $1 AND j.kind = 'topup'`, tp.ID, w.ortigas, w.mid,
		map[string]int64{"stored_principal": 50000, "stored_bonus": 3000, "store_topup": -50000, "store_bonus": -3000})

	wantBooks(t, "B-S43 the shared wallet", bookAccounts(t, book), map[string]int64{"store_topup": -250000, "store_bonus": -23000})
	var heldAll int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0)::bigint FROM wallet_accounts WHERE scope_id=$1 AND customer_id = ANY($2)`,
		book, []int64{custA, custB, custC}).Scan(&heldAll))
	if heldAll != 273000 {
		t.Fatalf("B-S43 the customers hold %d, hand-worked 273000", heldAll)
	}
	for _, id := range []int64{w.makati, w.bgc, w.ortigas} {
		wantBooks(t, "B-S43 a store's own book", bookAccounts(t, id), map[string]int64{})
	}
	p, err := a.HQStoredOf(ctx, w.boss)
	noErr(t, err)
	cur := p.Currencies[0]
	if len(cur.Campaigns) != 1 || cur.Campaigns[0].ID != camp || cur.Campaigns[0].Count != 3 || cur.Campaigns[0].Paid != 250000 ||
		cur.Campaigns[0].Given != 23000 {
		t.Fatalf("B-S43 the offer: %+v, hand-worked 3 top-ups, 250000 paid, 23000 given", cur.Campaigns)
	}
	want := map[int64][3]int64{w.makati: {1, 100000, 10000}, w.bgc: {1, 100000, 10000}, w.ortigas: {1, 50000, 3000}}
	if len(cur.ByStore) != 3 {
		t.Fatalf("B-S43 by store: %+v", cur.ByStore)
	}
	for _, s := range cur.ByStore {
		if got := [3]int64{int64(s.Count), s.Paid, s.Given}; got != want[s.BranchID] {
			t.Fatalf("B-S43 store %d sold %v, hand-worked %v", s.BranchID, got, want[s.BranchID])
		}
	}
	walletClean(t)
}

// B-S44 (W50): 店间往来, what each store of the shared wallet took in, used,
// paid out and is given of the clawback, adding up with what customers hold
// to 0.
//
//	the stores keep their own wallets:
//	  B pays 330.00 in cash at Makati, 50.00 of it refunded into the balance (Makati's own book)
//	  B tops up 100.00 at BGC (no bonus; BGC's own book)
//	together: merge_in at Makati refund balance 50.00 (Makati takes in 50.00), at BGC principal 100.00 (BGC 100.00)
//	the head office's offer: 300.00 + 100.00, or any amount from 100.00 with no bonus
//	A takes 300.00 + 100.00 at Makati: Makati takes in 300.00
//	A spends 330.00 at BGC: bonus ⌊33,000 × 10,000 ÷ 40,000⌋ = 82.50, principal 247.50 (W9): BGC uses 247.50;
//	  A has 52.50 + 17.50
//	A tops up 300.00 at Ortigas: Ortigas takes in 300.00; A has 352.50 + 17.50
//	A spends 330.00 at Ortigas: bonus ⌊33,000 × 1,750 ÷ 37,000⌋ = ⌊1,560.81⌋ = 15.60, principal 314.40:
//	  Ortigas uses 314.40; A has 38.10 + 1.90
//	B pays 330.00 in cash at Ortigas, 80.00 refunded into the balance: Ortigas takes in 80.00;
//	  then the store pays it in cash instead: Ortigas pays out 80.00
//	B spends at BGC: refund balance 50.00, principal 100.00 (180.00 in cash): BGC uses 150.00
//	the report now: Makati in 350.00, net −350.00; BGC in 100.00, used 397.50, net +297.50;
//	  Ortigas in 380.00, used 314.40, out 80.00, net +14.40; together −38.10; customers hold
//	  38.10 (A's principal; the bonus is not in it): −38.10 + 38.10 = 0
//	A's payback at Makati, the customer's reasons: bonus given 100.00, 1.90 left, used 98.10;
//	  paid max(0, 38.10 − 98.10) = 0, clawback 38.10, void 1.90 (W14)
//	the clawback by the bonus used: BGC ⌊3,810 × 8,250 ÷ 9,810⌋ = ⌊3,204.13⌋ = 32.04,
//	  Ortigas ⌊3,810 × 1,560 ÷ 9,810⌋ = ⌊605.87⌋ = 6.05, the cent left to BGC (used the most): 32.05 + 6.05
//	the report then: Makati −350.00; BGC 397.50 + 32.05 − 100.00 = +329.55;
//	  Ortigas 314.40 + 80.00 + 6.05 − 380.00 = +20.45; together 0, customers hold 0
func TestBalanceSampleInterStore(t *testing.T) {
	ctx, a := context.Background(), testApp
	w := newWalletChain(t)
	custB, phoneB := customer(t)
	o := w.order(t, w.makati, phoneB, false, "B-S44 B pays in cash at Makati")
	o = finishPickup(t, o, w.staff)
	_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "凉了", ToCredit: true,
		Consent: "in_person", Amount: i64(5000)}, w.staff)
	noErr(t, err)
	checked(t, "B-S44 50.00 kept as a balance at Makati", o.ID)
	w.topup(t, w.bgc, custB, app.TopupInput{Amount: 10000})
	_, err = a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	if h := held(t, custB, -w.mid); h["store_credit"] != 5000 || h["stored_principal"] != 10000 || len(h) != 2 {
		t.Fatalf("B-S44 B's balances went together as %+v, hand-worked 5000 + 10000", h)
	}
	_, plan := w.hqPlan(t, app.StoredCampaignInput{Name: "总部充300送100", CustomOK: true, CustomMin: 10000,
		Tiers: []app.StoredTierInput{{Pay: 30000, Bonus: 10000}}})

	custA, phoneA := customer(t)
	w.topup(t, w.makati, custA, app.TopupInput{TierID: plan[30000]})
	o = w.order(t, w.bgc, phoneA, true, "B-S44 A spends at BGC")
	if o.StoredPrincipalPaid != 24750 || o.StoredBonusPaid != 8250 {
		t.Fatalf("B-S44 A at BGC: principal %d + bonus %d, hand-worked 24750 + 8250", o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	w.topup(t, w.ortigas, custA, app.TopupInput{Amount: 30000})
	o = w.order(t, w.ortigas, phoneA, true, "B-S44 A spends at Ortigas")
	if o.StoredPrincipalPaid != 31440 || o.StoredBonusPaid != 1560 {
		t.Fatalf("B-S44 A at Ortigas: principal %d + bonus %d, hand-worked 31440 + 1560", o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	if h := held(t, custA, -w.mid); h["stored_principal"] != 3810 || h["stored_bonus"] != 190 || len(h) != 2 {
		t.Fatalf("B-S44 A holds %+v, hand-worked 3810 + 190", h)
	}

	o = w.order(t, w.ortigas, phoneB, false, "B-S44 B pays in cash at Ortigas")
	o = finishPickup(t, o, w.owner[w.ortigas])
	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "凉了", ToCredit: true,
		Consent: "in_person", Amount: i64(8000)}, w.owner[w.ortigas])
	noErr(t, err)
	checked(t, "B-S44 80.00 kept as a balance at Ortigas", o.ID)
	tells(t, "B-S44 paid in cash instead", w.ortigas, []int64{o.ID}, func() {
		noErr(t, a.RevokeCreditRefund(ctx, rq.RefundID, uniq("rv"), w.owner[w.ortigas]))
	})
	checked(t, "B-S44 Ortigas pays the 80.00 in cash instead", o.ID)
	o = w.order(t, w.bgc, phoneB, true, "B-S44 B spends at BGC")
	if o.CreditPaid != 15000 || o.StoredPrincipalPaid != 10000 || o.StoredBonusPaid != 0 {
		t.Fatalf("B-S44 B at BGC: %d = principal %d + bonus %d, hand-worked 15000 = 10000 + 0", o.CreditPaid,
			o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	if h := held(t, custB, -w.mid); len(h) != 0 {
		t.Fatalf("B-S44 B still holds %+v", h)
	}

	report := func(step string, want map[int64]app.InterFlows, sum app.InterFlows, heldTo int64) {
		t.Helper()
		span := today()
		r, err := a.HQInterStoreOf(ctx, w.boss, "PHP", span.From, span.To)
		noErr(t, err)
		if len(r.Stores) != 3 || r.Partial || r.Currency != "PHP" {
			t.Fatalf("%s: %+v", step, r)
		}
		for _, s := range r.Stores {
			if s.InterFlows != want[s.BranchID] {
				t.Fatalf("%s: store %d %+v, hand-worked %+v", step, s.BranchID, s.InterFlows, want[s.BranchID])
			}
		}
		if r.Sum != sum || r.HeldFrom != 0 || r.HeldTo != heldTo || r.Sum.Net+r.HeldTo-r.HeldFrom != 0 {
			t.Fatalf("%s: together %+v, customers hold %d → %d; hand-worked %+v, 0 → %d", step, r.Sum, r.HeldFrom, r.HeldTo, sum, heldTo)
		}
	}
	report("B-S44 before A's payback", map[int64]app.InterFlows{
		w.makati:  {In: 35000, Net: -35000},
		w.bgc:     {In: 10000, Used: 39750, Net: 29750},
		w.ortigas: {In: 38000, Used: 31440, Out: 8000, Net: 1440},
	}, app.InterFlows{In: 83000, Used: 71190, Out: 8000, Net: -3810}, 3810)

	q, err := a.StoredCashout(ctx, w.makati, custA, app.CashoutInput{Reason: "customer", PayType: "cash", Consent: "in_person",
		Expect: i64(0), IdemKey: uniq("bs44")}, w.owner[w.makati])
	noErr(t, err)
	if q.BonusGiven != 10000 || q.BonusUsed != 9810 || q.PaidOut != 0 || q.Clawback != 3810 || q.Bonus != 190 {
		t.Fatalf("B-S44 payback %+v, hand-worked given 10000, used 9810, paid 0, kept 3810, void 190", q)
	}
	report("B-S44 after A's payback", map[int64]app.InterFlows{
		w.makati:  {In: 35000, Net: -35000},
		w.bgc:     {In: 10000, Used: 39750, Clawback: 3205, Net: 32955},
		w.ortigas: {In: 38000, Used: 31440, Out: 8000, Clawback: 605, Net: 2045},
	}, app.InterFlows{In: 83000, Used: 71190, Out: 8000, Clawback: 3810}, 0)
	walletClean(t)
}

// ZL-S6 (W9, W59, W62; docs/CHANGE_TO_BALANCE_DESIGN.md §10.3): the balance
// pays first, the change of what is left at the door goes into stored
// principal. The store of the change samples (change_balance_test.go): a
// 381.00 set, 49.00 delivery.
//
//	a pickup of 381.00 paid in cash, 120.00 of it given back into the balance:
//	  refund balance +120.00, store_refund −120.00
//	a delivery of 430.00: the balance pays 120.00 (store_sales +120.00), 310.00 at the door;
//	  paid with ₱500: 500.00 − 310.00 = 190.00 stored: principal +190.00, store_change −190.00
//	the customer holds: refund balance 0, principal 190.00
//	the store's books: −120.00 + 120.00 − 190.00 = −190.00, minus what the customer holds
//	the rider hands in 310.00 + 190.00 = 500.00; the drawer: counter 381.00 + 310.00 + 190.00 = 881.00
func TestBalanceSampleChangeAfterBalance(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o, err := z.placeAs(t, z.phone, "pickup", []app.QuoteLineInput{{ItemID: z.set381, Qty: 1}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, z.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "凉了", ToCredit: true,
		Consent: "in_person", Amount: i64(12000), IdemKey: uniq("zl6")}, z.staff)
	noErr(t, err)
	checked(t, "ZL-S6 120.00 kept as a balance", o.ID)
	wantBooks(t, "ZL-S6 refund", storeBooks(t, z.branchID), map[string]int64{"store_refund": -12000})

	d, err := z.place(t, 50000, "credit", true, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	noErr(t, err)
	if c := d.TenderChange; d.Totals.Total != 43000 || d.CreditPaid != 12000 || d.Due != 31000 || c == nil || c.Store != 19000 || c.Back != 0 {
		t.Fatalf("placed: total %d balance %d due %d change %+v; hand-worked 430.00 − 120.00 = 310.00 at the door, 190.00 to store",
			d.Totals.Total, d.CreditPaid, d.Due, d.TenderChange)
	}
	checked(t, "ZL-S6 placed", d.ID)
	wantBooks(t, "ZL-S6 spent", storeBooks(t, z.branchID), map[string]int64{"store_refund": -12000, "store_sales": 12000})
	d = z.out(t, d)
	if d.Delivery.Change != 0 {
		t.Fatalf("change carried %d; hand-worked none", d.Delivery.Change)
	}
	d, err = z.given(t, d, 50000, "", 31000)
	noErr(t, err)
	wantCash(t, "ZL-S6 delivered", d, 31000, 31000, 50000, 19000, 0, "credit")
	if d.PaymentStatus != "paid" || d.CreditPaid != 12000 || d.Totals.Total != 43000 {
		t.Fatalf("delivered: %s balance %d total %d", d.PaymentStatus, d.CreditPaid, d.Totals.Total)
	}
	checked(t, "ZL-S6 delivered", d.ID)
	if b := storedAt(t, z.cust, z.branchID); b.Credit != 0 || b.Principal != 19000 || b.Bonus != 0 || b.Balance != 19000 {
		t.Fatalf("the customer holds %+v; hand-worked refund balance 0, principal 190.00", b)
	}
	wantBooks(t, "ZL-S6 stored", storeBooks(t, z.branchID), map[string]int64{"store_refund": -12000, "store_sales": 12000,
		"store_change": -19000})
	if got := kv(t, `SELECT w.kind, sum(p.amount)::bigint FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = $1 AND j.kind = 'change_in' AND j.branch_id = $2 AND w.branch_id = $2 GROUP BY w.kind`, d.ID, z.branchID); len(got) != 2 ||
		got["stored_principal"] != 19000 || got["store_change"] != -19000 {
		t.Fatalf("ZL-S6 change_in: %+v; hand-worked principal +190.00, store_change −190.00", got)
	}
	h, err := a.HandIn(ctx, z.branchID, z.rider1, uniq("k"), app.HandInInput{Returned: 50000}, z.staff)
	noErr(t, err)
	if h.Owed != 50000 || h.Count != 1 {
		t.Fatalf("handed in %+v; hand-worked 310.00 + 190.00 = 500.00", h)
	}
	r := z.recon(t)
	if r.Cash.Counter != 38100 || r.Cash.RiderReturned != 31000 || r.Cash.ChangeIn != 19000 || r.Cash.Refunded != 0 ||
		r.Cash.Expected != 88100 || r.Stored.ChangeIn != 19000 || r.Stored.ChangeCount != 1 {
		t.Fatalf("the day: cash %+v stored %+v; hand-worked 381.00 + 310.00 + 190.00 = 881.00 in the drawer", r.Cash, r.Stored)
	}
	checked(t, "ZL-S6 handed in", d.ID)
	walletClean(t)
}

// ZL-S9 (W47, W50, W59, W62): a chain with one wallet. Change stored at
// Makati goes into the merchant's book and is spent at BGC.
//
//	Makati (no tax, service charge or packaging): 330.00 + 69.00 delivery = 399.00, paid
//	  with ₱500: 500.00 − 399.00 = 101.00 stored: the shared wallet's principal +101.00,
//	  its store_change −101.00, done at Makati
//	BGC: a pickup of 330.00, 101.00 of it from the wallet: principal −101.00,
//	  store_stored_sales +101.00; 229.00 left to pay
//	店间往来: Makati took in 101.00 (−101.00), BGC used 101.00 (+101.00), together 0;
//	  the customers hold 0
func TestBalanceSampleChangeChain(t *testing.T) {
	ctx, a := context.Background(), testApp
	w := newWalletChain(t)
	plainStore(t, w.store)
	cashRuleOn(t, 100, "down")
	_, err := a.DB.Exec(ctx, `UPDATE cash_rules SET change_credit=true, change_max=0, change_notes=true WHERE country='PH'`)
	noErr(t, err)
	_, err = a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	cust, phone := customer(t)
	q, err := a.CreateQuote(ctx, w.slugOf(t, w.makati), app.QuoteInput{ServiceType: "delivery", ZoneID: &w.zoneID,
		Items: []app.QuoteLineInput{{ItemID: hqCopy(t, w.makati, w.good).ID, Qty: 1}}}, phone)
	noErr(t, err)
	if q.Totals.Total != 39900 || q.Change == nil || !q.Change.Allowed || q.CreditChain == nil {
		t.Fatalf("the quote: %d, rule %+v, chain %+v; hand-worked 330.00 + 69.00 = 399.00", q.Totals.Total, q.Change, q.CreditChain)
	}
	tender := int64(50000)
	p, err := a.PlaceOrder(ctx, w.slugOf(t, w.makati), phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "1 Main St", CashTender: &tender, ChangeTo: "credit"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if c := o.TenderChange; c == nil || c.Store != 10100 || c.Back != 0 {
		t.Fatalf("placed: %+v; hand-worked 101.00 to store", o.TenderChange)
	}
	checked(t, "ZL-S9 placed at Makati", o.ID)
	o, err = a.Accept(ctx, o.ID, 0, w.staff)
	noErr(t, err)
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, w.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, w.rider1, w.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, w.rider1)
	noErr(t, err)
	o, err = a.RiderDeliverGiven(ctx, o.Delivery.ID, w.rider1, app.DoorCash{Given: 50000}, 39900)
	noErr(t, err)
	wantCash(t, "ZL-S9 delivered", o, 39900, 39900, 50000, 10100, 0, "credit")
	checked(t, "ZL-S9 delivered at Makati", o.ID)
	wantJournal(t, "ZL-S9 change_in", `j.order_id = $1 AND j.kind = 'change_in'`, o.ID, w.makati, w.mid,
		map[string]int64{"stored_principal": 10100, "store_change": -10100})
	if h := held(t, cust, -w.mid); h["stored_principal"] != 10100 || len(h) != 1 {
		t.Fatalf("ZL-S9 the customer holds %+v in the shared wallet, hand-worked 101.00 of principal", h)
	}
	wantBooks(t, "ZL-S9 the shared wallet", bookAccounts(t, -w.mid), map[string]int64{"store_change": -10100})
	wantBooks(t, "ZL-S9 Makati's own book", storeBooks(t, w.makati), map[string]int64{})
	// the customer is told it is good at every store of the chain
	var body, stores, amount string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_args->>'_body', msg_args->>'stores', msg_args->>'amount' FROM customer_messages
		WHERE customer_id=$1 AND msg_key='store_change_in'`, cust).Scan(&body, &stores, &amount))
	if body != "msg.store_change_in.body_chain" || stores != "3" || amount != "₱101" {
		t.Fatalf("ZL-S9 the message: body %q, %s stores, %s; hand-worked the chain's wording, 3 stores, ₱101", body, stores, amount)
	}

	o2 := w.order(t, w.bgc, phone, true, "ZL-S9 BGC spends the change stored at Makati")
	if o2.CreditPaid != 10100 || o2.StoredPrincipalPaid != 10100 || o2.StoredBonusPaid != 0 || o2.Due != 22900 {
		t.Fatalf("ZL-S9 at BGC: %d from the wallet (principal %d), due %d; hand-worked 101.00 and 229.00", o2.CreditPaid,
			o2.StoredPrincipalPaid, o2.Due)
	}
	wantBooks(t, "ZL-S9 spent", bookAccounts(t, -w.mid), map[string]int64{"store_change": -10100, "store_stored_sales": 10100})
	span := today()
	r, err := a.HQInterStoreOf(ctx, w.boss, "PHP", span.From, span.To)
	noErr(t, err)
	want := map[int64]app.InterFlows{w.makati: {In: 10100, Net: -10100}, w.bgc: {Used: 10100, Net: 10100}, w.ortigas: {}}
	for _, s := range r.Stores {
		if s.InterFlows != want[s.BranchID] {
			t.Fatalf("ZL-S9 店间往来: store %d %+v, hand-worked %+v", s.BranchID, s.InterFlows, want[s.BranchID])
		}
	}
	if r.Sum != (app.InterFlows{In: 10100, Used: 10100}) || r.HeldTo != 0 {
		t.Fatalf("ZL-S9 店间往来 together %+v, customers hold %d; hand-worked in 101.00, used 101.00, 0 held", r.Sum, r.HeldTo)
	}
	walletClean(t)
}

// The checks catch change written wrong (LQ13, LQ14, W59, W60, W62), and
// the database refuses what it can.
func TestBalanceChangeCheckCatchesTampering(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	// ZL-S4's notes order: 430.00 paid with ₱500, 50.00 back and 20.00 stored
	o := z.out(t, z.one(t, 50000, "notes"))
	o, err := z.given(t, o, 50000, "", 43000)
	noErr(t, err)
	wantCash(t, "placed", o, 43000, 43000, 50000, 2000, 5000, "notes")
	checked(t, "delivered", o.ID)
	walletClean(t)
	want := func(prefix string) {
		t.Helper()
		bad, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		for _, b := range bad {
			if strings.HasPrefix(b, prefix) {
				return
			}
		}
		t.Fatalf("%s not caught: %v", prefix, bad)
	}
	wantWallet := func(prefix string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		for _, b := range bad {
			if strings.HasPrefix(b, prefix) {
				return
			}
		}
		t.Fatalf("%s not caught by the wallet check: %v", prefix, bad)
	}
	refused := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, sql, args...); err == nil {
			t.Fatalf("the database took %s", what)
		}
	}
	// the database: what was handed over is what was taken, stored and given back; stored within the cap, a way said
	refused("more stored than handed over", `UPDATE cash_collections SET change_in = change_in + 100 WHERE order_id=$1`, o.ID)
	refused("change with nothing handed over", `UPDATE cash_collections SET amount_given = NULL WHERE order_id=$1`, o.ID)
	refused("more stored than one order may", `UPDATE cash_collections SET change_cap = change_in - 1 WHERE order_id=$1`, o.ID)
	refused("stored with no way", `UPDATE cash_collections SET change_to = NULL WHERE order_id=$1`, o.ID)
	refused("stored the cash way", `UPDATE cash_collections SET change_to = 'cash' WHERE order_id=$1`, o.ID)
	refused("all stored yet some back", `UPDATE cash_collections SET change_to = 'credit' WHERE order_id=$1`, o.ID)
	refused("a way with no note said", `UPDATE orders SET cash_tender = NULL WHERE id=$1`, o.ID)
	refused("an unknown way", `UPDATE orders SET change_to = 'wallet' WHERE id=$1`, o.ID)
	// W59: the collection says 19.00 stored, the books 20.00
	_, err = a.DB.Exec(ctx, `UPDATE cash_collections SET change_in = change_in - 100, change_cash = change_cash + 100 WHERE order_id=$1`, o.ID)
	noErr(t, err)
	want("W59")
	_, err = a.DB.Exec(ctx, `UPDATE cash_collections SET change_in = change_in + 100, change_cash = change_cash - 100 WHERE order_id=$1`, o.ID)
	noErr(t, err)
	checked(t, "put back", o.ID)
	// W60: a pickup stores no change
	tamper(t, `UPDATE orders SET service_type = 'pickup' WHERE id=$1`, o.ID)
	want("W60")
	tamper(t, `UPDATE orders SET service_type = 'delivery' WHERE id=$1`, o.ID)
	checked(t, "put back", o.ID)
	// LQ14: more stored than the way the customer chose, and no yes at the door written down
	tamper(t, `UPDATE orders SET change_to = 'cash' WHERE id=$1`, o.ID)
	want("LQ14")
	tamper(t, `UPDATE orders SET change_to = 'notes' WHERE id=$1`, o.ID)
	// LQ14: a yes at the door written down for the way the customer chose themselves
	tamper(t, `UPDATE cash_collections SET change_agreed = true WHERE order_id=$1`, o.ID)
	want("LQ14")
	tamper(t, `UPDATE cash_collections SET change_agreed = false WHERE order_id=$1`, o.ID)
	checked(t, "put back", o.ID)
	// W62: the store's side is not what was stored for its customers
	tamper(t, `UPDATE wallet_accounts SET balance = balance + 100 WHERE branch_id=$1 AND kind='store_change'`, z.branchID)
	wantWallet("W62")
	tamper(t, `UPDATE wallet_accounts SET balance = balance - 100 WHERE branch_id=$1 AND kind='store_change'`, z.branchID)
	// W59: a journal of change whose order took no cash at the door
	tamper(t, `UPDATE cash_collections SET order_id = -order_id WHERE order_id=$1`, o.ID)
	wantWallet("W59")
	tamper(t, `UPDATE cash_collections SET order_id = -order_id WHERE order_id=$1`, -o.ID)
	// the books take a journal of change only between the customer's principal and the store's store_change
	var prin, side int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT id FROM wallet_accounts WHERE branch_id=$1 AND customer_id=$2 AND kind='stored_principal'),
		(SELECT id FROM wallet_accounts WHERE branch_id=$1 AND customer_id IS NULL AND kind='store_change')`, z.branchID, z.cust).
		Scan(&prin, &side))
	refused("a top-up booked against store_change", `SELECT wallet_post_journal('topup', $1, $2, 'PHP', NULL, NULL, NULL, NULL, 'system', 0,
		NULL, '', NULL, ARRAY[$3, $4]::bigint[], ARRAY[100, -100]::bigint[])`, uniq("zl"), z.branchID, prin, side)
	// ... while the same between the same accounts is a journal of change (taken back out at once)
	var jid, jid2 int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT o_id FROM wallet_post_journal('change_in', $1, $2, 'PHP', $5, NULL, NULL, NULL, 'system', 0,
		NULL, '', NULL, ARRAY[$3, $4]::bigint[], ARRAY[100, -100]::bigint[])`, uniq("zl"), z.branchID, prin, side, o.ID).Scan(&jid))
	// W59: the books now hold 21.00 for an order whose collection says 20.00
	want("W59")
	noErr(t, a.DB.QueryRow(ctx, `SELECT o_id FROM wallet_post_journal('change_revoke', $1, $2, 'PHP', $5, NULL, NULL, NULL, 'system', 0,
		NULL, '', $6, ARRAY[$3, $4]::bigint[], ARRAY[-100, 100]::bigint[])`, uniq("zl"), z.branchID, prin, side, o.ID, jid).Scan(&jid2))
	// W61: the books hold 20.00 again, but a second storing and a taking back that no correction names
	want("W61")
	wantWallet("W61")
	// written down as two corrections (1: 21.00 stored and 49.00 back, 2: as it was), they are accounted for
	_, err = a.DB.Exec(ctx, `INSERT INTO cash_change_fixes (collection_id, order_id, branch_id, seq, reason, note, given_from, given_to,
			in_from, in_to, cash_from, cash_to, lost_from, lost_to, way_from, way_to, journal_id)
		SELECT c.id, c.order_id, c.branch_id, v.seq, 'other', 'test', 50000, 50000, v.in_from, v.in_to, v.cash_from, v.cash_to, 0, 0,
			'notes', 'notes', v.jid
		FROM cash_collections c, (VALUES (1, 2000, 2100, 5000, 4900, $2::bigint), (2, 2100, 2000, 4900, 5000, $3::bigint))
			v(seq, in_from, in_to, cash_from, cash_to, jid) WHERE c.order_id=$1`, o.ID, jid, jid2)
	noErr(t, err)
	checked(t, "all put back", o.ID)
	walletClean(t)

	// W61: a correction that says it moved more than its journal did
	tamper(t, `UPDATE cash_change_fixes SET in_to = in_to + 100, cash_to = cash_to - 100 WHERE order_id=$1 AND seq=1`, o.ID)
	want("W61")
	tamper(t, `UPDATE cash_change_fixes SET in_to = in_to - 100, cash_to = cash_to + 100 WHERE order_id=$1 AND seq=1`, o.ID)
	checked(t, "put back", o.ID)
	// W61: the last correction is not what the collection says
	tamper(t, `UPDATE cash_change_fixes SET given_to = given_to + 100, cash_to = cash_to + 100 WHERE order_id=$1 AND seq=2`, o.ID)
	want("W61")
	tamper(t, `UPDATE cash_change_fixes SET given_to = given_to - 100, cash_to = cash_to - 100 WHERE order_id=$1 AND seq=2`, o.ID)
	checked(t, "put back", o.ID)
	// W61: a correction that does not add up (500.00 handed over is not 430.00 + 21.00 + 50.00)
	tamper(t, `UPDATE cash_change_fixes SET cash_to = cash_to + 100 WHERE order_id=$1 AND seq=1`, o.ID)
	want("W61")
	tamper(t, `UPDATE cash_change_fixes SET cash_to = cash_to - 100 WHERE order_id=$1 AND seq=1`, o.ID)
	checked(t, "put back", o.ID)
	// W61: something "not taken back" that no correction left behind
	_, err = a.DB.Exec(ctx, `UPDATE cash_collections SET change_lost = 100, change_cash = change_cash + 100 WHERE order_id=$1`, o.ID)
	noErr(t, err)
	want("W61")
	_, err = a.DB.Exec(ctx, `UPDATE cash_collections SET change_lost = 0, change_cash = change_cash - 100 WHERE order_id=$1`, o.ID)
	noErr(t, err)
	checked(t, "put back", o.ID)
	// W61: a correction made after the cash was counted
	tamper(t, `UPDATE cash_collections SET reconciled_at = now() - interval '1 hour' WHERE order_id=$1`, o.ID)
	want("W61")
	tamper(t, `UPDATE cash_collections SET reconciled_at = NULL WHERE order_id=$1`, o.ID)
	checked(t, "put back", o.ID)
	// the database: no more "not taken back" than is stored; a correction that moved the books names its journal
	refused("more lost than stored", `UPDATE cash_collections SET change_lost = change_in + 1 WHERE order_id=$1`, o.ID)
	refused("a correction that moved the books with no journal", `UPDATE cash_change_fixes SET journal_id = NULL WHERE order_id=$1 AND seq=1`, o.ID)
	refused("an unknown reason", `UPDATE cash_change_fixes SET reason = 'because' WHERE order_id=$1 AND seq=1`, o.ID)
	walletClean(t)
}

// B-S73 (docs/BALANCE_CHECK.md §4; docs/PLATFORM_FEE_DESIGN.md §9.2): a
// merchant's platform fee book. A mall order of 390.00 sold is delivered
// (5%: 19.50), one of the same on the store's own page (0.5%: 1.95); the mall
// order is then refunded in two goes (6.00 and 13.50 back).
//
//	journal      fee_due   fee_charged   owes after
//	fee_charge   +19.50    −19.50        19.50
//	fee_charge   +1.95     −1.95         21.45
//	fee_return   −6.00     +6.00         15.45
//	fee_return   −13.50    +13.50        1.95
//
// Every journal adds up to 0, so the two accounts do (W63): 1.95 − 1.95.
func TestBalanceSamplePlatformFee(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	mall := s.deliver(t, s.order(t, false, s.basket()))
	own := s.deliver(t, s.order(t, true, s.basket()))
	var rice, noodle int64
	for _, it := range mall.Items {
		if it.ItemID == s.rice {
			rice = it.ID
		} else {
			noodle = it.ID
		}
	}
	q1, _, err := a.Refund(ctx, mall.ID, app.RefundInput{Lines: refundLines(rice, 1), ReasonKind: "customer", Method: "现金", Reason: "x"}, s.staff)
	noErr(t, err)
	q2, _, err := a.Refund(ctx, mall.ID, app.RefundInput{Lines: refundLines(noodle, 2), ReasonKind: "customer", Method: "现金", Reason: "x"}, s.staff)
	noErr(t, err)
	checked(t, "B-S73 the mall order", mall.ID)
	checked(t, "B-S73 the own page's order", own.ID)

	type line struct {
		Kind, Key                    string
		Due, Charged, DueAfter, Left int64
		Branch, Order                int64
		Scope                        int64
		Others                       int
	}
	want := []line{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", mall.ID), 1950, -1950, 1950, -1950, s.branchID, mall.ID, -s.merchantID, 0},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", own.ID), 195, -195, 2145, -2145, s.branchID, own.ID, -s.merchantID, 0},
		{"fee_return", fmt.Sprintf("fee_return:%d:%d", mall.ID, q1.RefundID), -600, 600, 1545, -1545, s.branchID, mall.ID, -s.merchantID, 0},
		{"fee_return", fmt.Sprintf("fee_return:%d:%d", mall.ID, q2.RefundID), -1350, 1350, 195, -195, s.branchID, mall.ID, -s.merchantID, 0},
	}
	var got []line
	rows, err := a.DB.Query(ctx, `SELECT j.kind, j.idem_key, COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'fee_due'), 0),
			COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'fee_charged'), 0), COALESCE(max(p.balance_after) FILTER (WHERE w.kind = 'fee_due'), 0),
			COALESCE(max(p.balance_after) FILTER (WHERE w.kind = 'fee_charged'), 0), j.branch_id, j.order_id, min(w.scope_id),
			count(*) FILTER (WHERE w.kind NOT IN ('fee_due', 'fee_charged'))
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.merchant_id = $1 AND j.kind IN ('fee_charge', 'fee_return') GROUP BY j.id ORDER BY j.id`, s.merchantID)
	noErr(t, err)
	for rows.Next() {
		var l line
		noErr(t, rows.Scan(&l.Kind, &l.Key, &l.Due, &l.Charged, &l.DueAfter, &l.Left, &l.Branch, &l.Order, &l.Scope, &l.Others))
		got = append(got, l)
	}
	rows.Close()
	noErr(t, rows.Err())
	if !slices.Equal(got, want) {
		t.Fatalf("B-S73 the book:\n got %+v\nwant %+v", got, want)
	}
	// W63: what the merchant owes is what was charged less what went back
	s.owes(t, "B-S73", 195)
	// the book closes its days in the store's time zone, written down with its first account
	var tz, storeTZ string
	noErr(t, a.DB.QueryRow(ctx, `SELECT wallet_book_tz(-$1::bigint), (SELECT timezone FROM branches WHERE id=$2)`, s.merchantID, s.branchID).
		Scan(&tz, &storeTZ))
	if tz != storeTZ || tz == "" {
		t.Fatalf("the fee book's days close in %q, the store's are %q", tz, storeTZ)
	}

	// the database (W68): a fee line is never rewritten or removed, a fee
	// account takes only fee journals, and a book keeps its time zone
	refused := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, sql, args...); err == nil {
			t.Fatalf("the database took %s", what)
		}
	}
	var due, charged int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT id FROM wallet_accounts WHERE merchant_id=$1 AND kind='fee_due'),
		(SELECT id FROM wallet_accounts WHERE merchant_id=$1 AND kind='fee_charged')`, s.merchantID).Scan(&due, &charged))
	refused("a fee line rewritten", `UPDATE wallet_postings SET amount = amount - 100 WHERE account_id=$1`, due)
	refused("a fee line removed", `DELETE FROM wallet_postings WHERE account_id=$1`, due)
	refused("a fee journal removed", `DELETE FROM wallet_journals WHERE merchant_id=$1 AND kind='fee_charge'`, s.merchantID)
	refused("what is owed changed without a line", `UPDATE wallet_accounts SET balance = 0 WHERE id=$1`, due)
	refused("a top-up booked on the fee accounts", `SELECT wallet_post_journal('topup', $1, $2, 'PHP', NULL, NULL, NULL, NULL, 'system', 0,
		NULL, '', NULL, ARRAY[$3, $4]::bigint[], ARRAY[100, -100]::bigint[])`, uniq("fw"), s.branchID, due, charged)
	refused("a fee journal that does not add up", `SELECT wallet_post_journal('fee_charge', $1, $2, 'PHP', $5, NULL, NULL, NULL, 'system', 0,
		NULL, '', NULL, ARRAY[$3, $4]::bigint[], ARRAY[100, -90]::bigint[])`, uniq("fw"), s.branchID, due, charged, own.ID)
	other := newFeeStore(t)
	refused("a fee journal written at another merchant's store", `SELECT wallet_post_journal('fee_charge', $1, $2, 'PHP', NULL, NULL, NULL,
		NULL, 'system', 0, NULL, '', NULL, ARRAY[$3, $4]::bigint[], ARRAY[100, -100]::bigint[])`, uniq("fw"), other.branchID, due, charged)
	refused("the book's time zone moved", `UPDATE wallet_books SET timezone = 'UTC' WHERE scope_id = -$1::bigint`, s.merchantID)
	refused("an order's fee that does not add up", `UPDATE order_fees SET fee = fee + 1 WHERE order_id=$1`, own.ID)
	refused("a rate rewritten", `UPDATE fee_rates SET rate_bp = 1 WHERE scope = 'default' AND source = 'mall'`)
	refused("a rate removed", `DELETE FROM fee_rates WHERE scope = 'default' AND source = 'mall'`)
	s.owes(t, "B-S73 after everything refused", 195)
	walletClean(t)
}

// B-S74 (FW-S8): the fees are paid, in part, and ahead
// (docs/BALANCE_CHECK.md §4; a mall order of 390.00 is charged 5%: 19.50).
//
//	two mall orders: 19.50 + 19.50 = 39.00 owed
//	the owner says 30.00 was sent: nothing is booked, 39.00 owed, one payment waits
//	the platform confirms 30.00: 39.00 − 30.00 = 9.00 owed, received 30.00
//	1,009.00 sent and confirmed: 9.00 − 1,009.00 = −1,000.00, that is 1,000.00 paid ahead; received 1,039.00
//	a third mall order: −1,000.00 + 19.50 = −980.50, 980.50 still paid ahead
//	the book: owed −980.50, charged −58.50, received +1,039.00, together 0
func TestBalanceSampleFeePay(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner, admin := hireOwner(t, s.store), adminActor(t)
	acc := feePayAccount(t)
	o1 := s.pickup(t, false, 39000)
	o2 := s.pickup(t, false, 39000)
	s.book(t, "B-S74 two orders", feeAccts{Due: 3900, Charged: -3900})

	p1 := s.say(t, owner, acc.ID, 3000)
	if p1.DueThen != 3900 {
		t.Fatalf("B-S74 owed when the payment was sent in: %+v", p1)
	}
	s.book(t, "B-S74 said, not booked", feeAccts{Due: 3900, Charged: -3900})
	key := uniq("ok")
	c1, err := a.ConfirmFeePayment(ctx, admin, p1.ID, 0, "", key)
	noErr(t, err)
	if c1.Status != "confirmed" || c1.Confirmed == nil || *c1.Confirmed != 3000 {
		t.Fatalf("B-S74 confirmed: %+v", c1)
	}
	s.book(t, "B-S74 30.00 confirmed", feeAccts{Due: 900, Charged: -3900, Received: 3000})
	// the same press again books nothing more; another press finds it decided
	_, err = a.ConfirmFeePayment(ctx, admin, p1.ID, 0, "", key)
	noErr(t, err)
	_, err = a.ConfirmFeePayment(ctx, admin, p1.ID, 0, "", uniq("ok"))
	wantCode(t, err, "FEE_PAY_DECIDED")
	_, err = a.ConfirmFeePayment(ctx, admin, p1.ID, 0, "", "")
	wantCode(t, err, "VALIDATION")
	s.book(t, "B-S74 confirmed once", feeAccts{Due: 900, Charged: -3900, Received: 3000})

	// more than is owed: the rest is paid ahead
	p2 := s.say(t, owner, acc.ID, 100900)
	if p2.DueThen != 900 {
		t.Fatalf("B-S74 owed when the second payment was sent in: %+v", p2)
	}
	_, err = a.ConfirmFeePayment(ctx, admin, p2.ID, 0, "", uniq("ok"))
	noErr(t, err)
	s.book(t, "B-S74 paid ahead", feeAccts{Due: -100000, Charged: -3900, Received: 103900})
	o3 := s.pickup(t, false, 39000)
	s.book(t, "B-S74 a fee out of what was paid ahead", feeAccts{Due: -98050, Charged: -5850, Received: 103900})

	want := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o1.ID), 1950, "fee_charged", -1950, 1950},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o2.ID), 1950, "fee_charged", -1950, 3900},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", p1.ID), -3000, "fee_received", 3000, 900},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", p2.ID), -100900, "fee_received", 100900, -100000},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o3.ID), 1950, "fee_charged", -1950, -98050},
	}
	if got := feeJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S74 the book:\n got %+v\nwant %+v", got, want)
	}
	sum, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	if k := sum.Books[0]; k.Due != -98050 || k.Waiting != 0 || k.WaitingAmount != 0 || k.LastPaid != 100900 {
		t.Fatalf("B-S74 the page: %+v", k)
	}
	for _, o := range []*app.Order{o1, o2, o3} {
		checked(t, "B-S74 an order after the payments", o.ID)
	}
	walletClean(t)
}

// B-S75: what arrived is another amount, a payment confirmed by mistake is
// taken back, one is sent back, one is withdrawn (W65).
//
//	two mall orders: 39.00 owed
//	the owner says 39.00, 35.00 arrived: confirmed at 35.00, with why: 39.00 − 35.00 = 4.00 owed, received 35.00
//	it was another merchant's transfer: taken back, 4.00 + 35.00 = 39.00 owed, received 0
//	sent in again, no such transfer is found: sent back, nothing booked
//	sent in again and withdrawn by the owner: nothing booked
//	the book: owed 39.00, charged −39.00, received 0
func TestBalanceSampleFeePayTakenBack(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner, admin := hireOwner(t, s.store), adminActor(t)
	acc := feePayAccount(t)
	o1 := s.pickup(t, false, 39000)
	o2 := s.pickup(t, false, 39000)

	p1 := s.say(t, owner, acc.ID, 3900)
	// another amount than was said needs its reason
	_, err := a.ConfirmFeePayment(ctx, admin, p1.ID, 3500, "", uniq("ok"))
	wantCode(t, err, "VALIDATION")
	c1, err := a.ConfirmFeePayment(ctx, admin, p1.ID, 3500, "到账 35.00，少了手续费", uniq("ok"))
	noErr(t, err)
	if c1.Status != "confirmed" || *c1.Confirmed != 3500 || c1.Amount != 3900 || c1.DecideNote == "" {
		t.Fatalf("B-S75 confirmed at what arrived: %+v", c1)
	}
	s.book(t, "B-S75 35.00 of 39.00 arrived", feeAccts{Due: 400, Charged: -3900, Received: 3500})

	// taken back: with why, once
	_, err = a.RevokeFeePayment(ctx, admin, p1.ID, " ", uniq("rv"))
	wantCode(t, err, "VALIDATION")
	rv := uniq("rv")
	r1, err := a.RevokeFeePayment(ctx, admin, p1.ID, "是另一个商户的转账", rv)
	noErr(t, err)
	if r1.Status != "revoked" || r1.RevokedAt == nil || r1.RevokeNote == "" || *r1.Confirmed != 3500 {
		t.Fatalf("B-S75 taken back: %+v", r1)
	}
	_, err = a.RevokeFeePayment(ctx, admin, p1.ID, "是另一个商户的转账", rv)
	noErr(t, err)
	_, err = a.RevokeFeePayment(ctx, admin, p1.ID, "是另一个商户的转账", uniq("rv"))
	wantCode(t, err, "FEE_PAY_DECIDED")
	s.book(t, "B-S75 taken back", feeAccts{Due: 3900, Charged: -3900})
	// the journal that takes it back names the one it undoes
	var named bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT r.reverses = j.id FROM wallet_journals r, wallet_journals j
		WHERE r.idem_key = $1 AND j.idem_key = $2`, fmt.Sprintf("fee_pay_revoke:%d", p1.ID), fmt.Sprintf("fee_pay:%d", p1.ID)).Scan(&named))
	if !named {
		t.Fatal("B-S75 the journal that takes the payment back does not name it")
	}

	// sent back: with why; nothing is booked
	p2 := s.say(t, owner, acc.ID, 3900)
	_, err = a.RejectFeePayment(ctx, admin, p2.ID, "")
	wantCode(t, err, "VALIDATION")
	j2, err := a.RejectFeePayment(ctx, admin, p2.ID, "账户里没有这笔转账")
	noErr(t, err)
	if j2.Status != "rejected" || j2.Confirmed != nil || j2.DecideNote != "账户里没有这笔转账" {
		t.Fatalf("B-S75 sent back: %+v", j2)
	}
	_, err = a.RejectFeePayment(ctx, admin, p2.ID, "账户里没有这笔转账") // pressed twice
	noErr(t, err)
	_, err = a.ConfirmFeePayment(ctx, admin, p2.ID, 0, "", uniq("ok"))
	wantCode(t, err, "FEE_PAY_DECIDED")
	// withdrawn by the owner
	p3 := s.say(t, owner, acc.ID, 3900)
	w3, err := a.WithdrawFeePayment(ctx, owner, s.branchID, p3.ID)
	noErr(t, err)
	if w3.Status != "withdrawn" {
		t.Fatalf("B-S75 withdrawn: %+v", w3)
	}
	_, err = a.WithdrawFeePayment(ctx, owner, s.branchID, p2.ID) // one the platform decided
	wantCode(t, err, "FEE_PAY_DECIDED")
	s.book(t, "B-S75 sent back and withdrawn", feeAccts{Due: 3900, Charged: -3900})

	want := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o1.ID), 1950, "fee_charged", -1950, 1950},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o2.ID), 1950, "fee_charged", -1950, 3900},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", p1.ID), -3500, "fee_received", 3500, 400},
		{"fee_pay_revoke", fmt.Sprintf("fee_pay_revoke:%d", p1.ID), 3500, "fee_received", -3500, 3900},
	}
	if got := feeJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S75 the book:\n got %+v\nwant %+v", got, want)
	}
	// the list keeps all three, newest first, each as it ended
	l, err := a.FeePayments(ctx, s.branchID, 0)
	noErr(t, err)
	var ends []string
	for _, p := range l.Payments {
		ends = append(ends, p.Status)
		if p.DecidedBy != "" {
			t.Fatalf("B-S75 the store is told which administrator decided: %+v", p)
		}
	}
	if !slices.Equal(ends, []string{"withdrawn", "rejected", "revoked"}) {
		t.Fatalf("B-S75 the payments ended %v", ends)
	}
	checked(t, "B-S75 the first order", o1.ID)
	checked(t, "B-S75 the second order", o2.ID)
	walletClean(t)
}

// B-S76: the platform's own changes (W67): taking off, correcting, writing
// a payment it got itself, paying back what was paid ahead. Each has its
// reason; none takes an account of the book across 0.
//
//	two mall orders: 39.00 owed, charged 39.00
//	9.00 taken off: 39.00 − 9.00 = 30.00 owed, waived 9.00; 31.00 more cannot be (30.00 at most)
//	5.00 was not charged, corrected: 30.00 + 5.00 = 35.00 owed, charged 44.00
//	10.00 too much was charged on the second order, corrected: 35.00 − 10.00 = 25.00 owed, charged 34.00, and the order's fee
//	    19.50 − 10.00 = 9.50; 9.51 more cannot be (9.50 at most); of no order 5.01 cannot be (5.00 was added of no order: 5.00 at most)
//	125.00 in cash, written by the platform: 25.00 − 125.00 = −100.00, 100.00 paid ahead; received 125.00
//	60.00 of it paid back: −100.00 + 60.00 = −40.00, 40.00 paid ahead; received 65.00; 40.01 cannot be (40.00 at most)
//	the book: owed −40.00, charged −34.00, received +65.00, waived +9.00, together 0
func TestBalanceSampleFeeChanges(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	o1 := s.pickup(t, false, 39000)
	o2 := s.pickup(t, false, 39000)
	in := func(amount int64, note string) app.FeeChangeInput {
		return app.FeeChangeInput{Currency: "PHP", Amount: amount, Note: note}
	}

	// taken off
	_, err := a.WaiveFee(ctx, admin, s.merchantID, in(900, ""), uniq("w"))
	wantCode(t, err, "VALIDATION") // no reason
	_, err = a.WaiveFee(ctx, admin, s.merchantID, in(900, "开业第一个月的优惠"), "")
	wantCode(t, err, "VALIDATION") // no key
	_, err = a.WaiveFee(ctx, admin, s.merchantID, in(0, "开业第一个月的优惠"), uniq("w"))
	wantCode(t, err, "VALIDATION")
	wk := uniq("w")
	sum, err := a.WaiveFee(ctx, admin, s.merchantID, in(900, "开业第一个月的优惠"), wk)
	noErr(t, err)
	if sum.Books[0].Due != 3000 {
		t.Fatalf("B-S76 after 9.00 was taken off: %+v", sum.Books[0])
	}
	_, err = a.WaiveFee(ctx, admin, s.merchantID, in(900, "开业第一个月的优惠"), wk) // the same press
	noErr(t, err)
	s.book(t, "B-S76 9.00 taken off, once", feeAccts{Due: 3000, Charged: -3900, Waived: 900})
	if most := mostOf(t, func() error {
		_, err := a.WaiveFee(ctx, admin, s.merchantID, in(3100, "x再减"), uniq("w"))
		return err
	}(),
		"FEE_WAIVE_OVER"); most != 3000 {
		t.Fatalf("B-S76 at most %d can be taken off, want 3000", most)
	}

	// corrected, up and down
	ak1, ak2 := uniq("a"), uniq("a")
	_, err = a.AdjustFee(ctx, admin, s.merchantID, in(500, "一张单漏记了"), ak1)
	noErr(t, err)
	s.book(t, "B-S76 5.00 more", feeAccts{Due: 3500, Charged: -4400, Waived: 900})
	of2 := func(amount int64, note string) app.FeeChangeInput {
		c := in(amount, note)
		c.OrderNo = o2.OrderNo
		return c
	}
	_, err = a.AdjustFee(ctx, admin, s.merchantID, of2(-1000, "一张测试单多记了"), ak2)
	noErr(t, err)
	s.book(t, "B-S76 10.00 less", feeAccts{Due: 2500, Charged: -3400, Waived: 900})
	for _, c := range []struct {
		in   app.FeeChangeInput
		most int64
	}{{of2(-951, "这张单全部冲掉再多一分"), 950}, {in(-501, "没写哪张单"), 500}} {
		if most := mostOf(t, func() error { _, err := a.AdjustFee(ctx, admin, s.merchantID, c.in, uniq("a")); return err }(),
			"FEE_ADJUST_OVER"); most != c.most {
			t.Fatalf("B-S76 at most %d can be corrected away (order %q), want %d", most, c.in.OrderNo, c.most)
		}
	}
	_, err = a.AdjustFee(ctx, admin, s.merchantID, in(0, "x没有数"), uniq("a"))
	wantCode(t, err, "VALIDATION")

	// a payment the platform got itself: booked at once
	_, err = a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 12500, Method: "现金"}, uniq("r"))
	wantCode(t, err, "VALIDATION") // no reason
	_, err = a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 12500, Note: "业务员上门收的"}, uniq("r"))
	wantCode(t, err, "VALIDATION") // not said how
	rk := uniq("r")
	rc, err := a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 12500, Method: "现金",
		Note: "业务员上门收的"}, rk)
	noErr(t, err)
	if rc.Source != "platform" || rc.Status != "confirmed" || *rc.Confirmed != 12500 || rc.DueThen != 2500 || rc.Proof {
		t.Fatalf("B-S76 the platform's receipt: %+v", rc)
	}
	again, err := a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 12500, Method: "现金",
		Note: "业务员上门收的"}, rk)
	noErr(t, err)
	if again.ID != rc.ID {
		t.Fatalf("B-S76 the receipt was written twice: %d, %d", rc.ID, again.ID)
	}
	s.book(t, "B-S76 125.00 in cash", feeAccts{Due: -10000, Charged: -3400, Received: 12500, Waived: 900})
	// nothing is owed: nothing can be taken off
	if most := mostOf(t, func() error { _, err := a.WaiveFee(ctx, admin, s.merchantID, in(1, "x再减"), uniq("w")); return err }(),
		"FEE_WAIVE_OVER"); most != 0 {
		t.Fatalf("B-S76 at most %d can be taken off a merchant that is paid ahead, want 0", most)
	}

	// what was paid ahead, paid back
	fk := uniq("f")
	_, err = a.RefundFeePrepaid(ctx, admin, s.merchantID, in(6000, "商户要退一部分预存"), fk)
	noErr(t, err)
	s.book(t, "B-S76 60.00 paid back", feeAccts{Due: -4000, Charged: -3400, Received: 6500, Waived: 900})
	if most := mostOf(t, func() error {
		_, err := a.RefundFeePrepaid(ctx, admin, s.merchantID, in(4001, "x多退"), uniq("f"))
		return err
	}(),
		"FEE_REFUND_OVER"); most != 4000 {
		t.Fatalf("B-S76 at most %d can be paid back, want 4000", most)
	}
	// a payment that was partly paid back cannot be taken back whole
	if most := mostOf(t, func() error { _, err := a.RevokeFeePayment(ctx, admin, rc.ID, "记错了", uniq("rv")); return err }(),
		"FEE_REVOKE_SHORT"); most != 6500 {
		t.Fatalf("B-S76 %d of the receipt is left, want 6500", most)
	}
	// another merchant, a currency the merchant has no fees in
	_, err = a.WaiveFee(ctx, admin, 1<<40, in(100, "没有这个商户"), uniq("w"))
	wantCode(t, err, "NOT_FOUND")
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "SGD", Amount: 100, Note: "没有这本账"}, uniq("w"))
	wantCode(t, err, "VALIDATION")

	m := s.merchantID
	want := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o1.ID), 1950, "fee_charged", -1950, 1950},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o2.ID), 1950, "fee_charged", -1950, 3900},
		{"fee_waive", fmt.Sprintf("fee_waive:%d:%s", m, wk), -900, "fee_waived", 900, 3000},
		{"fee_adjust", fmt.Sprintf("fee_adjust:%d:%s", m, ak1), 500, "fee_charged", -500, 3500},
		{"fee_adjust", fmt.Sprintf("fee_adjust:%d:%s", m, ak2), -1000, "fee_charged", 1000, 2500},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", rc.ID), -12500, "fee_received", 12500, -10000},
		{"fee_refund", fmt.Sprintf("fee_refund:%d:%s", m, fk), 6000, "fee_received", -6000, -4000},
	}
	if got := feeJournals(t, m); !slices.Equal(got, want) {
		t.Fatalf("B-S76 the book:\n got %+v\nwant %+v", got, want)
	}
	// W67: each change is in the platform's log, with the journal it wrote
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs l JOIN wallet_journals j ON j.id = l.target_id
		WHERE l.target_type = 'wallet_journal' AND j.merchant_id = $1 AND l.action IN ('fee.waive', 'fee.adjust', 'fee.refund')
			AND l.admin_id = $2`, m, admin.ID).Scan(&logged))
	if logged != 4 {
		t.Fatalf("B-S76 %d of the 4 changes are in the platform's log", logged)
	}
	checked(t, "B-S76 the first order", o1.ID)
	checked(t, "B-S76 the second order", o2.ID)
	walletClean(t)
}

// couponPickup is a mall order of 390.00 with the platform's coupon of
// 50.00, picked up, and completed last month by the store's calendar: the
// customer pays 340.00, the platform owes the store the 50.00, which is in
// the merchant's balance from the moment it is picked up (W70) and on last
// month's coupon statement, and the fee counts all of it (FW3):
// 390.00 × 5% = 19.50.
func (s *feeStore) couponPickup(t *testing.T) *app.Order {
	t.Helper()
	return s.couponPickupOf(t, 39000, 5000, 1950)
}

// couponOrderOf is a mall order of one piece at a price with the platform's
// coupon of so much, placed and not picked up yet.
func (s *feeStore) couponOrderOf(t *testing.T, price, coupon int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	coupons := []int64{s.give(t, cust, app.CouponPlatformFree, coupon, 0, 7)}
	item := s.goods(t, uniq("g"), price)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}},
		CouponIDs: &coupons}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != price-coupon || o.Totals.PlatformSubsidy != coupon {
		t.Fatalf("the order with the platform's coupon: %+v", o.Totals)
	}
	return o
}

// lastMonthSQL is a moment of last month by Manila's calendar.
const lastMonthSQL = `(date_trunc('month', now() AT TIME ZONE 'Asia/Manila') AT TIME ZONE 'Asia/Manila' - interval '5 days')`

// couponPickupOf is a mall order of one piece at a price with the
// platform's coupon of so much, picked up, and completed last month by the
// store's calendar; fee is what was worked out by hand for it.
func (s *feeStore) couponPickupOf(t *testing.T, price, coupon, fee int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	o := finishPickup(t, s.couponOrderOf(t, price, coupon), s.staff)
	if o.Totals.Total != price-coupon || o.Totals.PlatformSubsidy != coupon {
		t.Fatalf("the order with the platform's coupon: %+v", o.Totals)
	}
	if f := feeOf(t, o.ID); f.Base != price || f.Fee != fee || !f.IsCharged {
		t.Fatalf("its fee: %+v", f)
	}
	checked(t, "picked up with the platform's coupon", o.ID)
	_, err := a.DB.Exec(ctx, `UPDATE orders SET completed_at = `+lastMonthSQL+`, created_at = LEAST(created_at, `+lastMonthSQL+`) WHERE id = $1`, o.ID)
	noErr(t, err)
	return o
}

// settlementOf is the store's coupon statement: its amount, and whether it
// went into the merchant's balance whole (only the ones from before 00401 did).
func (s *feeStore) settlementOf(t *testing.T) (id, amount int64, booked bool) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id, amount, booked_at IS NOT NULL FROM platform_settlements
		WHERE branch_id = $1`, s.branchID).Scan(&id, &amount, &booked))
	return
}

// mbAccts is a merchant's balance with the platform in a currency: its six
// accounts. Balance is what the platform owes it (below 0: what the
// merchant owes, after a refund took back coupons whose money had left the
// balance, W72); Coupon (what the platform's coupons on its completed
// orders brought in) is never above 0; Paid, Fee, Back (what refunds by
// dish took back of the coupons) and Tg (what was moved to its 推广金, W77)
// never below; together they are 0 (W70).
type mbAccts struct{ Balance, Coupon, Paid, Fee, Back, Tg int64 }

// balance checks the merchant's balance with the platform in pesos.
func (s *feeStore) balance(t *testing.T, step string, want mbAccts) {
	t.Helper()
	var got mbAccts
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'mb_balance'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'mb_coupon'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'mb_paid'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'mb_fee'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'mb_back'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'mb_tg'), 0)
		FROM wallet_accounts WHERE merchant_id = $1 AND currency = 'PHP' AND starts_with(kind, 'mb_')`, s.merchantID).
		Scan(&got.Balance, &got.Coupon, &got.Paid, &got.Fee, &got.Back, &got.Tg))
	if got != want {
		t.Fatalf("%s: the merchant's balance is %+v, want %+v", step, got, want)
	}
	if sum := got.Balance + got.Coupon + got.Paid + got.Fee + got.Back + got.Tg; sum != 0 {
		t.Fatalf("%s: the merchant's balance adds up to %d", step, sum)
	}
}

// mbBookLine is a journal of a merchant's balance: what it did to the
// balance, to which other account, what the balance was after it, and its note.
type mbBookLine struct {
	Kind, Key string
	Balance   int64
	Other     string
	OtherBy   int64
	After     int64
	Note      string
}

func mbJournals(t *testing.T, merchantID int64) []mbBookLine {
	t.Helper()
	var out []mbBookLine
	rows, err := testApp.DB.Query(context.Background(), `SELECT j.kind, j.idem_key, COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'mb_balance'), 0),
			COALESCE(max(w.kind) FILTER (WHERE w.kind <> 'mb_balance'), ''), COALESCE(sum(p.amount) FILTER (WHERE w.kind <> 'mb_balance'), 0),
			COALESCE(max(p.balance_after) FILTER (WHERE w.kind = 'mb_balance'), 0), j.note
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.merchant_id = $1 AND starts_with(j.kind, 'mb_') GROUP BY j.id ORDER BY j.id`, merchantID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var l mbBookLine
		noErr(t, rows.Scan(&l.Kind, &l.Key, &l.Balance, &l.Other, &l.OtherBy, &l.After, &l.Note))
		out = append(out, l)
	}
	noErr(t, rows.Err())
	return out
}

// B-S82 (FW-S9): what the platform's coupons took off an order is the
// merchant's balance from the moment the order is completed, a book of its
// own beside the fees (W70): it takes nothing off what the merchant owes,
// and the month's statement is a summary that books nothing. Only an
// administrator takes money out of the balance (W71), and a move to the
// fees writes one line in each book, each with its note (W66).
//
//	four mall orders of 3,900.00, the first with the platform's coupon of 600.00:
//	  the first is picked up: 3,900.00 × 5% = 195.00 owed, and the same moment its 600.00 is in the balance
//	  the other three: 195.00 × 4 = 780.00 owed; the balance stays 600.00, nothing went against what is owed
//	the month over, its statement is written: 600.00 of 1 order; the balance is still 600.00, not 1,200.00
//	the statements written again: nothing changes
//	the administrator takes 500.00 out of the balance, note “用于充值商家服务费”;
//	  the fee book takes 500.00 in, note “商家余额充值”:
//	  balance 600.00 − 500.00 = 100.00; owed 780.00 − 500.00 = 280.00
//	100.01 more cannot be taken out (100.00 at most)
//	the platform transfers the 100.00 left (BDO-100): balance 100.00 − 100.00 = 0; 0.01 more cannot be (0 at most)
//	the balance: holds 0, brought in −600.00, transferred +100.00, moved to the fees +500.00, together 0
//	the fee book: owed +280.00, charged −780.00, paid in out of the balance +500.00, together 0
func TestBalanceSampleMerchantBalance(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	o1 := s.couponPickupOf(t, 390000, 60000, 19500)
	s.book(t, "B-S82 the first order picked up", feeAccts{Due: 19500, Charged: -19500})
	s.balance(t, "B-S82 the first order picked up", mbAccts{Balance: 60000, Coupon: -60000})
	checked(t, "B-S82 the first order picked up", o1.ID)
	o2 := s.pickup(t, false, 390000)
	o3 := s.pickup(t, false, 390000)
	o4 := s.pickup(t, false, 390000)
	s.book(t, "B-S82 four orders picked up", feeAccts{Due: 78000, Charged: -78000})
	s.balance(t, "B-S82 four orders picked up", mbAccts{Balance: 60000, Coupon: -60000})
	checked(t, "B-S82 four orders picked up", o1.ID)

	// the month's statement is a summary: it books nothing
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	_, amount, booked := s.settlementOf(t)
	if amount != 60000 || booked {
		t.Fatalf("B-S82 the statement: %d, booked whole %v", amount, booked)
	}
	s.balance(t, "B-S82 the statement of 600.00", mbAccts{Balance: 60000, Coupon: -60000})
	checked(t, "B-S82 the statement of 600.00", o1.ID)
	s.book(t, "B-S82 the statement takes nothing off the fees", feeAccts{Due: 78000, Charged: -78000})
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	s.balance(t, "B-S82 the statements written again", mbAccts{Balance: 60000, Coupon: -60000})
	checked(t, "B-S82 the statements written again", o1.ID)
	s.book(t, "B-S82 the statements written again", feeAccts{Due: 78000, Charged: -78000})

	// only an administrator moves it, each line with its note
	move := app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 50000, Note: "用于充值商家服务费", FeeNote: "商家余额充值"}
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 50000,
		Note: "用于充值商家服务费"}, uniq("m"))
	wantCode(t, err, "VALIDATION")
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 50000,
		FeeNote: "商家余额充值"}, uniq("m"))
	wantCode(t, err, "VALIDATION")
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, move, "")
	wantCode(t, err, "VALIDATION")
	key := uniq("m")
	w1, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, move, key)
	noErr(t, err)
	if w1.Kind != app.MBToFee || w1.Amount != 50000 || w1.Status != "done" || w1.Note != "用于充值商家服务费" || w1.FeeNote != "商家余额充值" {
		t.Fatalf("B-S82 the move: %+v", w1)
	}
	s.balance(t, "B-S82 500.00 moved to the fees", mbAccts{Balance: 10000, Coupon: -60000, Fee: 50000})
	checked(t, "B-S82 500.00 moved to the fees", o1.ID)
	s.book(t, "B-S82 500.00 moved to the fees", feeAccts{Due: 28000, Charged: -78000, Offset: 50000})
	// the same button pressed again: the same move, nothing booked twice
	again, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, move, key)
	noErr(t, err)
	if again.ID != w1.ID {
		t.Fatalf("B-S82 the same key wrote another move: %d, %d", w1.ID, again.ID)
	}
	s.balance(t, "B-S82 the same key again", mbAccts{Balance: 10000, Coupon: -60000, Fee: 50000})
	checked(t, "B-S82 the same key again", o1.ID)
	// no more than the balance holds
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 10001,
		Note: "用于充值商家服务费", FeeNote: "商家余额充值"}, uniq("m"))
	if most := mostOf(t, err, "MB_SHORT"); most != 10000 {
		t.Fatalf("B-S82 at most %d can be taken out, hand-worked 100.00", most)
	}
	// the rest is transferred
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 10000,
		PaidOn: day}, uniq("m"))
	wantCode(t, err, "VALIDATION")
	w2, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 10000,
		PaidOn: day, TransferRef: "BDO-100", Note: "十一月平台券补贴"}, uniq("m"))
	noErr(t, err)
	if w2.Kind != app.MBPayout || w2.PaidOn == nil || *w2.PaidOn != day || w2.TransferRef != "BDO-100" {
		t.Fatalf("B-S82 the transfer: %+v", w2)
	}
	s.balance(t, "B-S82 100.00 transferred", mbAccts{Coupon: -60000, Paid: 10000, Fee: 50000})
	checked(t, "B-S82 100.00 transferred", o1.ID)
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1,
		PaidOn: day, TransferRef: "BDO-0"}, uniq("m"))
	if most := mostOf(t, err, "MB_SHORT"); most != 0 {
		t.Fatalf("B-S82 at most %d can be taken out of an empty balance", most)
	}
	s.book(t, "B-S82 at the end", feeAccts{Due: 28000, Charged: -78000, Offset: 50000})

	// each book has its own lines
	wantMB := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", o1.ID), 60000, "mb_coupon", -60000, 60000, ""},
		{"mb_to_fee", fmt.Sprintf("mb_to_fee:%d", w1.ID), -50000, "mb_fee", 50000, 10000, "用于充值商家服务费"},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w2.ID), -10000, "mb_paid", 10000, 0, "十一月平台券补贴"},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, wantMB) {
		t.Fatalf("B-S82 the balance's book:\n got %+v\nwant %+v", got, wantMB)
	}
	wantFee := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o1.ID), 19500, "fee_charged", -19500, 19500},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o2.ID), 19500, "fee_charged", -19500, 39000},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o3.ID), 19500, "fee_charged", -19500, 58500},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o4.ID), 19500, "fee_charged", -19500, 78000},
		{"fee_offset", fmt.Sprintf("fee_offset:w%d", w1.ID), -50000, "fee_offset", 50000, 28000},
	}
	if got := feeJournals(t, s.merchantID); !slices.Equal(got, wantFee) {
		t.Fatalf("B-S82 the fee book:\n got %+v\nwant %+v", got, wantFee)
	}

	// the store reads its statement, the balance and what was taken out of it
	bills, err := a.BillSummary(ctx, s.branchID, nil, day, day)
	noErr(t, err)
	if len(bills.Settlements) != 1 || bills.Settlements[0].Amount != 60000 || bills.Settlements[0].Orders != 1 ||
		bills.Settlements[0].BookedAt != nil {
		t.Fatalf("B-S82 the store reads its statement: %+v", bills.Settlements)
	}
	if len(bills.Balances) != 1 || bills.Balances[0] != (app.MerchantBalance{MerchantID: s.merchantID, Currency: "PHP", CouponIn: 60000,
		PaidOut: 10000, ToFee: 50000}) {
		t.Fatalf("B-S82 the store reads its balance: %+v", bills.Balances)
	}
	if len(bills.Withdrawals) != 2 || bills.Withdrawals[0].ID != w2.ID || bills.Withdrawals[1].ID != w1.ID ||
		bills.Withdrawals[1].FeeNote != "商家余额充值" || bills.Withdrawals[0].By != "" || bills.Withdrawals[1].By != "" {
		t.Fatalf("B-S82 the store reads what was taken out: %+v, %+v", bills.Withdrawals[0], bills.Withdrawals[1])
	}
	// who works on some brands only is not shown the merchant's balance
	part, err := a.BillSummary(ctx, s.branchID, []int64{}, day, day)
	noErr(t, err)
	if part.Balances != nil || part.Withdrawals != nil {
		t.Fatalf("B-S82 a person of some brands reads the merchant's balance: %+v", part.Balances)
	}
	// the fee book's line says where the money came from; the month's statement counts it
	lines, err := a.FeeLines(ctx, s.branchID, app.FeeLineFilter{Kind: "fee_offset"})
	noErr(t, err)
	if len(lines.Lines) != 1 || lines.Lines[0].Amount != -50000 || lines.Lines[0].DueAfter != 28000 || lines.Lines[0].Note != "商家余额充值" {
		t.Fatalf("B-S82 the fee book's line: %+v", lines.Lines)
	}
	sts, err := a.FeeStatements(ctx, s.branchID, "")
	noErr(t, err)
	if len(sts) != 1 || sts[0].Charged != 78000 || sts[0].Offset != 50000 || sts[0].Closing != 28000 {
		t.Fatalf("B-S82 the fees of the month: %+v", sts)
	}
	// the platform reads the balance beside what is owed, two numbers
	board, err := a.AdminMerchantBalances(ctx, "", s.merchantID, 0)
	noErr(t, err)
	if len(board.Balances) != 1 || board.Balances[0].Balance != 0 || board.Balances[0].CouponIn != 60000 ||
		board.Balances[0].FeeDue == nil || *board.Balances[0].FeeDue != 28000 || len(board.Withdrawals) != 2 || board.Withdrawals[0].By == "" {
		t.Fatalf("B-S82 the platform reads the balance: %+v", board.Balances)
	}
	for _, o := range []*app.Order{o1, o2, o3, o4} {
		checked(t, "B-S82 an order at the end", o.ID)
	}
	walletClean(t)
}

// lastMonthOf is last month by Manila's calendar, as a statement names it.
func lastMonthOf(t *testing.T) string {
	t.Helper()
	var m string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT to_char(date_trunc('month', now() AT TIME ZONE 'Asia/Manila') - interval '1 month',
		'YYYY-MM')`).Scan(&m))
	return m
}

// B-S83: money in the balance does not pay the fees by itself, also not for
// a merchant stopped for what it owes (W69); a withdrawal written by mistake
// is taken back by journals the other way, in both books at once (W66, W71).
//
//	the merchant's own limit is 15.00; a mall order of 390.00 with the platform's coupon of 50.00 is picked up:
//	  390.00 × 5% = 19.50 owed, at the limit: stopped; the same moment its 50.00 is in the balance
//	  the balance is 50.00; 19.50 is still owed, still stopped
//	the month's statement of 50.00 is written: nothing changes
//	19.50 moved to the fees: balance 50.00 − 19.50 = 30.50; owed 19.50 − 19.50 = 0: it works again
//	the move taken back (“转错了商家”): balance 30.50 + 19.50 = 50.00; owed 0 + 19.50 = 19.50: stopped again
//	taken back once more: refused
//	50.00 transferred (BDO-50), taken back (“流水号记错了”): balance 50.00 − 50.00 = 0, then 0 + 50.00 = 50.00
//	50.00 transferred again (BDO-5000): balance 50.00 − 50.00 = 0
//	the balance: holds 0, brought in −50.00, transferred 50.00 − 50.00 + 50.00 = +50.00, moved to the fees 19.50 − 19.50 = 0
//	the fee book: owed +19.50, charged −19.50, paid in out of the balance 19.50 − 19.50 = 0
func TestBalanceSampleMerchantBalanceRevoke(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s.ownFeeLimit(t, 1500)
	o := s.couponPickup(t)
	stopped := func(step string, want bool) {
		t.Helper()
		if st := s.feeState(t); st.Locked != want {
			t.Fatalf("B-S83 %s: stopped %v, want %v (%+v)", step, st.Locked, want, st)
		}
	}
	stopped("19.50 of a limit of 15.00", true)
	s.balance(t, "B-S83 picked up: 50.00 in the balance", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "B-S83 picked up: 50.00 in the balance", o.ID)
	s.book(t, "B-S83 the balance takes nothing off the fees", feeAccts{Due: 1950, Charged: -1950})
	stopped("50.00 in the balance, 19.50 owed", true)
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	_, amount, booked := s.settlementOf(t)
	if amount != 5000 || booked {
		t.Fatalf("B-S83 the statement: %d, booked whole %v", amount, booked)
	}
	s.balance(t, "B-S83 the statement of 50.00", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "B-S83 the statement of 50.00", o.ID)
	s.book(t, "B-S83 the statement takes nothing off the fees", feeAccts{Due: 1950, Charged: -1950})
	stopped("the statement written", true)

	// moved by the platform's hand: paid off, it works again
	w1, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 1950,
		Note: "用于充值商家服务费", FeeNote: "商家余额充值"}, uniq("m"))
	noErr(t, err)
	s.balance(t, "B-S83 19.50 moved to the fees", mbAccts{Balance: 3050, Coupon: -5000, Fee: 1950})
	checked(t, "B-S83 19.50 moved to the fees", o.ID)
	s.book(t, "B-S83 19.50 moved to the fees", feeAccts{Charged: -1950, Offset: 1950})
	stopped("paid off out of the balance", false)

	// taken back in both books at once
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w1.ID, "", uniq("r"))
	wantCode(t, err, "VALIDATION")
	key := uniq("r")
	back, err := a.RevokeMerchantWithdrawal(ctx, admin, w1.ID, "转错了商家", key)
	noErr(t, err)
	if back.Status != "revoked" || back.RevokeNote != "转错了商家" || back.RevokedAt == nil {
		t.Fatalf("B-S83 the move taken back: %+v", back)
	}
	s.balance(t, "B-S83 the move taken back", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "B-S83 the move taken back", o.ID)
	s.book(t, "B-S83 the move taken back", feeAccts{Due: 1950, Charged: -1950})
	stopped("the move taken back, 19.50 owed again", true)
	// the same button again finds it done; another press is refused
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w1.ID, "转错了商家", key)
	noErr(t, err)
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w1.ID, "转错了商家", uniq("r"))
	wantCode(t, err, "INVALID_STATE")
	s.balance(t, "B-S83 taken back once only", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "B-S83 taken back once only", o.ID)

	// a transfer written wrong, taken back and written again
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	w2, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 5000,
		PaidOn: day, TransferRef: "BDO-50"}, uniq("m"))
	noErr(t, err)
	s.balance(t, "B-S83 50.00 transferred", mbAccts{Coupon: -5000, Paid: 5000})
	checked(t, "B-S83 50.00 transferred", o.ID)
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w2.ID, "流水号记错了", uniq("r"))
	noErr(t, err)
	s.balance(t, "B-S83 the transfer taken back", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "B-S83 the transfer taken back", o.ID)
	w3, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 5000,
		PaidOn: day, TransferRef: "BDO-5000"}, uniq("m"))
	noErr(t, err)
	s.balance(t, "B-S83 at the end", mbAccts{Coupon: -5000, Paid: 5000})
	checked(t, "B-S83 at the end", o.ID)
	s.book(t, "B-S83 at the end", feeAccts{Due: 1950, Charged: -1950})
	stopped("at the end", true)

	wantMB := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", o.ID), 5000, "mb_coupon", -5000, 5000, ""},
		{"mb_to_fee", fmt.Sprintf("mb_to_fee:%d", w1.ID), -1950, "mb_fee", 1950, 3050, "用于充值商家服务费"},
		{"mb_to_fee_revoke", fmt.Sprintf("mb_to_fee_revoke:%d", w1.ID), 1950, "mb_fee", -1950, 5000, "转错了商家"},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w2.ID), -5000, "mb_paid", 5000, 0, ""},
		{"mb_payout_revoke", fmt.Sprintf("mb_payout_revoke:%d", w2.ID), 5000, "mb_paid", -5000, 5000, "流水号记错了"},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w3.ID), -5000, "mb_paid", 5000, 0, ""},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, wantMB) {
		t.Fatalf("B-S83 the balance's book:\n got %+v\nwant %+v", got, wantMB)
	}
	wantFee := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o.ID), 1950, "fee_charged", -1950, 1950},
		{"fee_offset", fmt.Sprintf("fee_offset:w%d", w1.ID), -1950, "fee_offset", 1950, 0},
		{"fee_offset_revoke", fmt.Sprintf("fee_offset_revoke:%d", w1.ID), 1950, "fee_offset", -1950, 1950},
	}
	if got := feeJournals(t, s.merchantID); !slices.Equal(got, wantFee) {
		t.Fatalf("B-S83 the fee book:\n got %+v\nwant %+v", got, wantFee)
	}
	// the month's statement of the fees: paid in 19.50 − 19.50 = 0
	sts, err := a.FeeStatements(ctx, s.branchID, "")
	noErr(t, err)
	if len(sts) != 1 || sts[0].Charged != 1950 || sts[0].Offset != 0 || sts[0].Closing != 1950 {
		t.Fatalf("B-S83 the fees of the month: %+v", sts)
	}
	checked(t, "B-S83 the order at the end", o.ID)
	walletClean(t)
}

// B-S78 (FW-S7): owing up to the limit stops the merchant, and only paying
// off lets it work again (FW12–FW14, W69). The merchant's own limit is
// 50.00: the first reminder at 70% = 35.00, the second at 90% = 45.00.
// Mall pickup orders at 5%: 390.00 → 19.50, 130.00 → 6.50.
//
//	order 1  390.00   owed 19.50   under 35.00: nothing said
//	order 2  390.00   owed 39.00   ≥ 35.00: the first reminder
//	order 3  130.00   owed 45.50   ≥ 45.00: the second reminder; under 50.00 it works
//	orders 5 and 6 (390.00 each) are placed and wait at the counter
//	order 4  390.00   owed 65.00   ≥ 50.00: stopped on the spot
//	stopped: a new order is refused; order 5 is handed over, owed 84.50
//	60.00 paid and confirmed: owed 24.50, under the limit and not paid off: still stopped
//	the owner sends in 24.50 (all that is owed then); order 6 is handed over, owed 44.00
//	the 24.50 is confirmed: no less than was owed when it was sent in, so it
//	works again; 19.50 stays owed, under the first reminder
//
//	fee_due +19.50, fee_charged −104.00 (19.50 × 5 + 6.50), fee_received +84.50: 0
func TestBalanceSampleFeeLock(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner, admin := hireOwner(t, s.store), adminActor(t)
	acc := feePayAccount(t)
	s.ownFeeLimit(t, 5000)
	stopped := func(step string, want bool) {
		t.Helper()
		l, err := a.FeeLockOf(ctx, s.merchantID)
		noErr(t, err)
		if (l != nil) != want {
			t.Fatalf("B-S78 %s: stopped %v, want %v", step, l != nil, want)
		}
	}
	said := func(step string, want ...string) {
		t.Helper()
		if got := feeEvents(t, s.merchantID); !slices.Equal(got, want) {
			t.Fatalf("B-S78 %s: told %v, want %v", step, got, want)
		}
	}

	o1 := s.pickup(t, false, 39000)
	s.book(t, "B-S78 order 1", feeAccts{Due: 1950, Charged: -1950})
	said("19.50 of 50.00")
	o2 := s.pickup(t, false, 39000)
	s.book(t, "B-S78 order 2", feeAccts{Due: 3900, Charged: -3900})
	said("39.00 of 50.00", "warn1")
	o3 := s.pickup(t, false, 13000)
	s.book(t, "B-S78 order 3", feeAccts{Due: 4550, Charged: -4550})
	said("45.50 of 50.00", "warn1", "warn2")
	stopped("45.50 of 50.00", false)

	o5, o6 := s.waiting(t, 39000), s.waiting(t, 39000)
	o4 := s.pickup(t, false, 39000)
	s.book(t, "B-S78 order 4", feeAccts{Due: 6500, Charged: -6500})
	said("65.00 of 50.00", "warn1", "warn2", "locked:limit")
	l, err := a.FeeLockOf(ctx, s.merchantID)
	noErr(t, err)
	if l == nil || l.Currency != "PHP" || l.Due != 6500 || l.Limit != 5000 || l.Why != "limit" {
		t.Fatalf("B-S78 stopped at 65.00 of 50.00: %+v", l)
	}

	// stopped: nothing new, what is in hand is finished and charged
	_, phone := customer(t)
	more := []app.QuoteLineInput{{ItemID: s.goods(t, uniq("g"), 39000), Qty: 1}}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: more}, phone)
	wantCode(t, err, "STORE_CLOSED")
	o5 = finishPickup(t, o5, s.staff)
	checked(t, "B-S78 order 5, placed before, handed over while stopped", o5.ID)
	s.book(t, "B-S78 order 5", feeAccts{Due: 8450, Charged: -8450})

	// a part: under the limit again, and still stopped
	p1 := s.say(t, owner, acc.ID, 6000)
	_, err = a.ConfirmFeePayment(ctx, admin, p1.ID, 0, "", uniq("ok"))
	noErr(t, err)
	s.book(t, "B-S78 60.00 confirmed", feeAccts{Due: 2450, Charged: -8450, Received: 6000})
	stopped("24.50 of 50.00 after a part", true)

	// all that is owed is sent in; an order finished meanwhile adds to it
	p2 := s.say(t, owner, acc.ID, 2450)
	if p2.DueThen != 2450 {
		t.Fatalf("B-S78 owed when the second payment was sent in: %+v", p2)
	}
	o6 = finishPickup(t, o6, s.staff)
	checked(t, "B-S78 order 6, handed over while the payment waits", o6.ID)
	s.book(t, "B-S78 order 6", feeAccts{Due: 4400, Charged: -10400, Received: 6000})
	stopped("44.00 while the payment waits", true)
	_, err = a.ConfirmFeePayment(ctx, admin, p2.ID, 0, "", uniq("ok"))
	noErr(t, err)
	s.book(t, "B-S78 24.50 confirmed", feeAccts{Due: 1950, Charged: -10400, Received: 8450})
	stopped("paid what was owed when it was sent in", false)
	said("at the end", "warn1", "warn2", "locked:limit", "unlocked:paid")
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: more}, phone)
	noErr(t, err)
	if st := s.feeState(t); st.Locked || st.Stopped || len(st.Books) != 0 {
		t.Fatalf("B-S78 19.50 of 50.00 says nothing: %+v", st)
	}

	want := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o1.ID), 1950, "fee_charged", -1950, 1950},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o2.ID), 1950, "fee_charged", -1950, 3900},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o3.ID), 650, "fee_charged", -650, 4550},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o4.ID), 1950, "fee_charged", -1950, 6500},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o5.ID), 1950, "fee_charged", -1950, 8450},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", p1.ID), -6000, "fee_received", 6000, 2450},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o6.ID), 1950, "fee_charged", -1950, 4400},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", p2.ID), -2450, "fee_received", 2450, 1950},
	}
	if got := feeJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S78 the book:\n got %+v\nwant %+v", got, want)
	}
	for _, o := range []*app.Order{o1, o2, o3, o4, o5, o6} {
		checked(t, "B-S78 an order at the end", o.ID)
	}
	walletClean(t)
}

// B-S79: a chain's fees are one book, read and paid at the head office
// (docs/BALANCE_CHECK.md §4, docs/PLATFORM_FEE_DESIGN.md §13.4). Nothing new
// is booked: the head office is served through a store in its reach, and the
// payment is the merchant's whichever store that is.
//
//	总店, a mall pickup of 200.00: 200.00 × 5% = 10.00 owed
//	二店, a pickup on its own link of 300.00: 300.00 × 0.5% = 1.50; 10.00 + 1.50 = 11.50 owed
//	the boss says 11.50 was sent, at the head office: nothing booked, one payment waits
//	the platform confirms 11.50: 11.50 − 11.50 = 0 owed, received 11.50
//	the book: owed 0, charged −11.50, received +11.50, together 0
//	one who reaches 二店 only reads its 1.50 and the payment, not 总店's 10.00
func TestBalanceSampleFeeHeadOffice(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	slug := uniq("two")
	second, err := a.CreateBranch(ctx, adminActor(t), s.merchantID, app.BranchInput{Name: uniq("二店"), Slug: slug})
	noErr(t, err)
	_, err = a.SaveSettings(ctx, second, app.SettingsInput{Name: "二店", AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	two := &feeStore{store: &store{slug: slug, branchID: second, staff: s.staff}, merchantID: s.merchantID}

	o1 := s.pickup(t, false, 20000)
	s.book(t, "B-S79 总店's mall order", feeAccts{Due: 1000, Charged: -1000})
	o2 := two.pickup(t, true, 30000)
	s.book(t, "B-S79 二店's order on its link", feeAccts{Due: 1150, Charged: -1150})

	all := &app.HQScope{MerchantID: s.merchantID, Branches: []int64{s.branchID, second}, All: true}
	far := &app.HQScope{MerchantID: s.merchantID, Branches: []int64{second}}
	office, err := a.HQFeeStore(ctx, all)
	noErr(t, err)
	if office != s.branchID {
		t.Fatalf("B-S79 the store the head office is served through: %d, want its first, %d", office, s.branchID)
	}
	if id, err := a.HQFeeStore(ctx, far); err != nil || id != second {
		t.Fatalf("B-S79 one that reaches 二店 only: %d %v", id, err)
	}
	if _, err := a.HQFeeStore(ctx, &app.HQScope{MerchantID: s.merchantID}); err == nil {
		t.Fatal("B-S79 a head office role that reaches no store read the fees")
	}
	// the one book, whichever store it is read through
	for what, bid := range map[string]int64{"总店": office, "二店": second} {
		sum, err := a.FeeSummary(ctx, bid)
		noErr(t, err)
		if sum.Stores != 2 || len(sum.Books) != 1 || sum.Books[0].Due != 1150 || sum.Books[0].Currency != "PHP" {
			t.Fatalf("B-S79 the merchant's book read through %s: %+v", what, sum)
		}
	}
	lines := func(sc *app.HQScope, through, store int64, kind string) []app.FeeLine {
		t.Helper()
		l, err := a.HQFeeLines(ctx, sc, through, app.FeeLineFilter{BranchID: store, Kind: kind})
		noErr(t, err)
		return l.Lines
	}
	is := func(step string, got []app.FeeLine, want ...[4]int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("B-S79 %s: %d lines, want %d: %+v", step, len(got), len(want), got)
		}
		for i, w := range want {
			if l := got[i]; l.OrderID != w[0] || l.BranchID != w[1] || l.Amount != w[2] || l.DueAfter != w[3] || l.MerchantName != "" {
				t.Fatalf("B-S79 %s, line %d: %+v, want order %d at store %d, %d, owed after %d", step, i, l, w[0], w[1], w[2], w[3])
			}
		}
	}
	// newest first: each fee with its store, and what the merchant owed after it
	is("every store", lines(all, office, 0, ""), [4]int64{o2.ID, second, 150, 1150}, [4]int64{o1.ID, s.branchID, 1000, 1000})
	is("总店 picked", lines(all, office, s.branchID, ""), [4]int64{o1.ID, s.branchID, 1000, 1000})
	is("二店 picked", lines(all, office, second, ""), [4]int64{o2.ID, second, 150, 1150})
	is("one who reaches 二店 only", lines(far, second, 0, ""), [4]int64{o2.ID, second, 150, 1150})
	if l := lines(all, office, 0, "")[0]; l.Kind != "fee_charge" || l.Source != "web" || l.RateBP != 50 || l.Base != 30000 || l.BranchName == "" {
		t.Fatalf("B-S79 二店's line: %+v", l)
	}
	_, err = a.HQFeeLines(ctx, far, second, app.FeeLineFilter{BranchID: s.branchID})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.HQFeeLines(ctx, all, office, app.FeeLineFilter{BranchID: plainFeeStore(t, nil).branchID})
	wantCode(t, err, "NOT_FOUND")

	// paid at the head office: sent in through the store it is served by
	owner := hireOwner(t, s.store)
	p := s.say(t, owner, feePayAccount(t).ID, 1150)
	if p.DueThen != 1150 {
		t.Fatalf("B-S79 owed when the payment was sent in: %+v", p)
	}
	s.book(t, "B-S79 said, not booked", feeAccts{Due: 1150, Charged: -1150})
	// it is the merchant's: 二店's page lists it too
	for what, bid := range map[string]int64{"总店": office, "二店": second} {
		l, err := a.FeePayments(ctx, bid, 0)
		noErr(t, err)
		if len(l.Payments) != 1 || l.Payments[0].ID != p.ID {
			t.Fatalf("B-S79 the payment as %s lists it: %+v", what, l.Payments)
		}
	}
	_, err = a.ConfirmFeePayment(ctx, adminActor(t), p.ID, 0, "", uniq("ok"))
	noErr(t, err)
	s.book(t, "B-S79 11.50 confirmed", feeAccts{Due: 0, Charged: -1150, Received: 1150})
	is("the book, paid", lines(all, office, 0, ""), [4]int64{0, office, -1150, 0}, [4]int64{o2.ID, second, 150, 1150}, [4]int64{o1.ID, s.branchID, 1000, 1000})
	// the payment is no store's: one who reaches 二店 only reads it, and still not 总店's order
	is("one who reaches 二店 only, paid", lines(far, second, 0, ""), [4]int64{0, office, -1150, 0}, [4]int64{o2.ID, second, 150, 1150})
	is("the payments alone", lines(far, second, 0, "fee_pay"), [4]int64{0, office, -1150, 0})
	is("二店 picked, paid", lines(all, office, second, ""), [4]int64{0, office, -1150, 0}, [4]int64{o2.ID, second, 150, 1150})
	if z := a.FeeBookZone(ctx, s.merchantID); z == "" || z == "UTC" {
		t.Fatalf("B-S79 the zone the merchant's book counts its days in: %q", z)
	}
	want := []feeBookLine{
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o1.ID), 1000, "fee_charged", -1000, 1000},
		{"fee_charge", fmt.Sprintf("fee_charge:%d", o2.ID), 150, "fee_charged", -150, 1150},
		{"fee_pay", fmt.Sprintf("fee_pay:%d", p.ID), -1150, "fee_received", 1150, 0},
	}
	if got := feeJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S79 the book:\n got %+v\nwant %+v", got, want)
	}
	checked(t, "B-S79 总店's order", o1.ID)
	checked(t, "B-S79 二店's order", o2.ID)
	walletClean(t)
}

// B-S80 (and SJ-S1, SJ-S2, SJ-S3 of docs/PRICING_CHECK.md §4): three
// orders of a 商家拼单 to one place, too few: all three refused, the coupon
// and the balance back (group_runs_test.go has the run's helpers).
func TestBalanceSampleGroupRun(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, aPhone := customer(t)
	bID, bPhone := customer(t)
	cID, cPhone := customer(t)

	// C has 300.00 of balance at the store: 300.00 of an order of 360.00 given back into it
	pre, err := r.placeAs(t, cPhone, "pickup", []app.QuoteLineInput{runLine(r.noodles, 2)}, false, nil)
	noErr(t, err)
	pre = finishPickup(t, pre, r.staff)
	_, _, err = a.Refund(ctx, pre.ID, app.RefundInput{Lines: refundLines(itemByName(pre, "牛肉面").ID, 2), Reason: "凉了", ToCredit: true,
		Amount: i64(30000), Consent: "in_person", IdemKey: uniq("i")}, r.staff)
	noErr(t, err)
	if c := creditAt(t, cID, r.branchID); c != 30000 {
		t.Fatalf("C's balance before: %d", c)
	}
	r.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	five := 5
	run := r.drop(t, func(in *app.GroupRunIn) { in.NeedOrders = &five })

	// SJ-S1: tea 90.00, below the area's 150.00 minimum but not the run's 0; 90.00 + 10.00 = 100.00
	_, err = a.CreateQuote(ctx, r.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &r.zoneID, Items: []app.QuoteLineInput{runLine(r.tea, 1)}}, aPhone)
	wantCode(t, err, "BELOW_MINIMUM")
	q, err := r.runQuote(t, run, aPhone, nil, runLine(r.tea, 1))
	noErr(t, err)
	if q.Totals.Subtotal != 9000 || q.Totals.Discount != 0 || q.Totals.DeliveryFee != 1000 || q.Totals.Total != 10000 {
		t.Fatalf("SJ-S1: %+v", q.Totals)
	}
	oa, err := r.order(t, q, aPhone, false, nil)
	noErr(t, err)

	// SJ-S2: rice 150.00 × 2 = 300.00, 30.00 off; a 20.00 delivery coupon takes the 10.00 fee to 0:
	// 300.00 − 30.00 + 10.00 − 10.00 = 270.00. Not on the run, the place's fee 49.00, the coupon 20.00:
	// 300.00 − 30.00 + 49.00 − 20.00 = 299.00
	coupon := r.give(t, bID, app.CouponStoreDelivery, 2000, 0, 7)
	plain, err := a.CreateQuote(ctx, r.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &r.zoneID, Items: []app.QuoteLineInput{runLine(r.rice, 2)},
		CouponIDs: &[]int64{coupon}}, bPhone)
	noErr(t, err)
	if plain.Totals.Total != 29900 || plain.Totals.DeliveryFee != 4900 {
		t.Fatalf("SJ-S2, not on the run: %+v", plain.Totals)
	}
	q, err = r.runQuote(t, run, bPhone, []int64{coupon}, runLine(r.rice, 2))
	noErr(t, err)
	if q.Totals.Subtotal != 30000 || q.Totals.PromotionDiscount != 3000 || q.Totals.DeliveryFee != 1000 || q.Totals.Total != 27000 {
		t.Fatalf("SJ-S2: %+v", q.Totals)
	}
	ob, err := r.order(t, q, bPhone, false, nil)
	noErr(t, err)
	if st, _ := couponStatus(t, coupon); st != "used" {
		t.Fatalf("SJ-S2: the coupon is %s", st)
	}

	// SJ-S3: noodles 180.00 + 10.00 = 190.00, all of it from C's balance: 300.00 − 190.00 = 110.00
	q, err = r.runQuote(t, run, cPhone, nil, runLine(r.noodles, 1))
	noErr(t, err)
	if q.Totals.Total != 19000 || q.Credit != 19000 {
		t.Fatalf("SJ-S3 quote: %+v, credit %d", q.Totals, q.Credit)
	}
	oc, err := r.order(t, q, cPhone, true, i64(19000))
	noErr(t, err)
	if oc.CreditPaid != 19000 || oc.Due != 0 || creditAt(t, cID, r.branchID) != 11000 {
		t.Fatalf("SJ-S3 placed: paid %d, due %d, balance %d", oc.CreditPaid, oc.Due, creditAt(t, cID, r.branchID))
	}
	walletClean(t)

	// the deadline with 3 of the 5 it needs: each refused as the store refuses an order (SJ37)
	got, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if got.Status != "failed" || got.EndReason != "没凑够 5 单" {
		t.Fatalf("SJ-S3 the run: %s", toJSON(t, got))
	}
	for _, o := range []*app.Order{oa, ob, oc} {
		if st, why := orderState(t, o.ID); st != "rejected" || why != "拼单不成团：没凑够 5 单" {
			t.Fatalf("SJ-S3 order %d: %s %q", o.ID, st, why)
		}
		checked(t, "refused, too few", o.ID)
	}
	if st, _ := couponStatus(t, coupon); st != "unused" {
		t.Fatalf("SJ-S3: B's coupon is %s", st)
	}
	if c := creditAt(t, cID, r.branchID); c != 30000 {
		t.Fatalf("SJ-S3: C's balance after: %d", c)
	}
	var paid, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT -coalesce(sum(p.amount) FILTER (WHERE j.kind = 'spend'), 0), coalesce(sum(p.amount) FILTER (WHERE j.kind = 'return'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = $1 AND w.kind = 'store_credit'`, oc.ID).Scan(&paid, &back))
	if paid != 19000 || back != 19000 {
		t.Fatalf("B-S80 the journals of C's order: paid %d, back %d", paid, back)
	}
	walletClean(t)
}

// B-S81 and SJ-S5 (docs/BALANCE_CHECK.md §4, docs/PRICING_CHECK.md §4): a
// 商家拼单 paid first, to Ayala Tower One at 10.00 each, 满300减30. D pays
// 280.00 by GCash, E's balance pays 190.00 by itself, F's 50.00 is too
// little and F pays nothing, G's transfer is not looked at by the
// deadline. Then the store calls the run off: E's 190.00 goes back into the
// balance, D's 280.00 is to be given back by the store. Worked out by hand.
func TestBalanceSampleGroupRunPayFirst(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	dID, dPhone := customer(t)
	eID, ePhone := customer(t)
	fID, fPhone := customer(t)
	gID, gPhone := customer(t)

	// E holds 300.00 of balance (300.00 of an order of 360.00 given back), F 50.00 (of 90.00)
	pre, err := r.placeAs(t, ePhone, "pickup", []app.QuoteLineInput{runLine(r.noodles, 2)}, false, nil)
	noErr(t, err)
	pre = finishPickup(t, pre, r.staff)
	_, _, err = a.Refund(ctx, pre.ID, app.RefundInput{Lines: refundLines(itemByName(pre, "牛肉面").ID, 2), Reason: "凉了", ToCredit: true,
		Amount: i64(30000), Consent: "in_person", IdemKey: uniq("i")}, r.staff)
	noErr(t, err)
	pre, err = r.placeAs(t, fPhone, "pickup", []app.QuoteLineInput{runLine(r.tea, 1)}, false, nil)
	noErr(t, err)
	pre = finishPickup(t, pre, r.staff)
	_, _, err = a.Refund(ctx, pre.ID, app.RefundInput{Lines: refundLines(itemByName(pre, "珍珠奶茶").ID, 1), Reason: "洒了", ToCredit: true,
		Amount: i64(5000), Consent: "in_person", IdemKey: uniq("i")}, r.staff)
	noErr(t, err)
	if e, f := creditAt(t, eID, r.branchID), creditAt(t, fID, r.branchID); e != 30000 || f != 5000 {
		t.Fatalf("before: E %d, F %d; by hand 300.00 and 50.00", e, f)
	}
	walletClean(t)
	r.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay = "first" })

	// D: rice × 2 = 300.00 − 30.00 + 10.00 = 280.00, all of it by transfer
	q, err := r.runQuote(t, run, dPhone, nil, runLine(r.rice, 2))
	noErr(t, err)
	if q.Totals.Total != 28000 || q.Totals.PromotionDiscount != 3000 || q.Totals.DeliveryFee != 1000 {
		t.Fatalf("SJ-S5 D: %+v; by hand 280.00", q.Totals)
	}
	od, err := r.order(t, q, dPhone, false, nil)
	noErr(t, err)
	dTok := r.token
	if od.CreditPaid != 0 || od.Due != 28000 {
		t.Fatalf("SJ-S5 D placed: balance %d, due %d", od.CreditPaid, od.Due)
	}
	_, err = a.ClaimRunPay(ctx, dTok, dID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, dTok, dID), Ref: "GC-1001", Amount: i64(28000)})
	noErr(t, err)
	od, err = a.DecideRunPay(ctx, r.branchID, run.ID, od.ID, payWord(t, od.ID, true), r.owner)
	noErr(t, err)
	var received int64
	var method string
	noErr(t, a.DB.QueryRow(ctx, `SELECT amount_received, payment_method FROM orders WHERE id=$1`, od.ID).Scan(&received, &method))
	if od.PaymentStatus != "paid" || received != 28000 || method != "prepaid" {
		t.Fatalf("SJ-S5 D paid: %s, received %d, %s; by hand 280.00 paid in advance", od.PaymentStatus, received, method)
	}
	checked(t, "SJ-S5 D paid by transfer", od.ID)

	// E: noodles 180.00 + 10.00 = 190.00; 300.00 of balance covers it: paid without asking, 110.00 left
	q, err = r.runQuote(t, run, ePhone, nil, runLine(r.noodles, 1))
	noErr(t, err)
	if q.Totals.Total != 19000 || q.Credit != 19000 {
		t.Fatalf("SJ-S5 E: %+v, credit %d; by hand 190.00", q.Totals, q.Credit)
	}
	oe, err := r.order(t, q, ePhone, false, nil)
	noErr(t, err)
	if oe.CreditPaid != 19000 || oe.Due != 0 || creditAt(t, eID, r.branchID) != 11000 {
		t.Fatalf("SJ-S5 E placed: balance paid %d, due %d, E holds %d; by hand 190.00, 0, 110.00", oe.CreditPaid, oe.Due, creditAt(t, eID, r.branchID))
	}
	walletClean(t)

	// F: tea 90.00 + 10.00 = 100.00; 50.00 does not cover it, so nothing is taken; F pays nothing
	q, err = r.runQuote(t, run, fPhone, nil, runLine(r.tea, 1))
	noErr(t, err)
	if q.Totals.Total != 10000 || q.Credit != 5000 {
		t.Fatalf("SJ-S5 F: %+v, credit %d; by hand 100.00, 50.00", q.Totals, q.Credit)
	}
	of, err := r.order(t, q, fPhone, false, nil)
	noErr(t, err)
	if of.CreditPaid != 0 || of.Due != 10000 || creditAt(t, fID, r.branchID) != 5000 {
		t.Fatalf("SJ-S5 F placed: balance paid %d, due %d, F holds %d", of.CreditPaid, of.Due, creditAt(t, fID, r.branchID))
	}

	// G: rice 150.00 + 10.00 = 160.00 (below 300.00, no discount), a transfer the store has not looked at
	q, err = r.runQuote(t, run, gPhone, nil, runLine(r.rice, 1))
	noErr(t, err)
	if q.Totals.Total != 16000 || q.Totals.Discount != 0 {
		t.Fatalf("SJ-S5 G: %+v; by hand 160.00", q.Totals)
	}
	og, err := r.order(t, q, gPhone, false, nil)
	noErr(t, err)
	gTok := r.token
	_, err = a.ClaimRunPay(ctx, gTok, gID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, gTok, gID), Ref: "GC-1002", Amount: i64(16000)})
	noErr(t, err)

	// the deadline (SJ47): D and E paid, accepted; F cancelled, nothing of its balance moved; G waits
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	for _, x := range []struct {
		o          *app.Order
		state, why string
	}{{od, "accepted", ""}, {oe, "accepted", ""}, {of, "cancelled", "拼单要先付款：截单时还没付"}, {og, "pending", ""}} {
		if st, why := orderState(t, x.o.ID); st != x.state || why != x.why {
			t.Fatalf("SJ-S5 at the deadline, order %d: %s %q; want %s %q", x.o.ID, st, why, x.state, x.why)
		}
		checked(t, "SJ-S5 at the deadline", x.o.ID)
	}
	if f := creditAt(t, fID, r.branchID); f != 5000 {
		t.Fatalf("SJ-S5 F after: %d; by hand 50.00", f)
	}
	og, err = a.DecideRunPay(ctx, r.branchID, run.ID, og.ID, payWord(t, og.ID, false), r.owner)
	noErr(t, err)
	if st, why := orderState(t, og.ID); st != "cancelled" || why != "拼单要先付款：商家没收到转账" {
		t.Fatalf("SJ-S5 G: %s %q", st, why)
	}
	checked(t, "SJ-S5 G not seen", og.ID)
	walletClean(t)

	// B-S81: the store calls the run off. E's 190.00 goes back: 110.00 + 190.00 = 300.00; D's 280.00
	// came by transfer, outside the balances: the order shows 280.00 for the store to give back (P6)
	_, err = a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "厨房停电")
	noErr(t, err)
	for _, o := range []*app.Order{od, oe} {
		if st, why := orderState(t, o.ID); st != "cancelled" || why != "拼单取消：厨房停电" {
			t.Fatalf("B-S81 order %d: %s %q", o.ID, st, why)
		}
		checked(t, "B-S81 called off", o.ID)
	}
	if e := creditAt(t, eID, r.branchID); e != 30000 {
		t.Fatalf("B-S81 E after: %d; by hand 300.00", e)
	}
	var paid, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT -coalesce(sum(p.amount) FILTER (WHERE j.kind = 'spend'), 0), coalesce(sum(p.amount) FILTER (WHERE j.kind = 'return'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = $1 AND w.kind = 'store_credit'`, oe.ID).Scan(&paid, &back))
	if paid != 19000 || back != 19000 {
		t.Fatalf("B-S81 the journals of E's order: paid %d, back %d; by hand 190.00 and 190.00", paid, back)
	}
	var journals int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals WHERE order_id = ANY($1)`, []int64{od.ID, of.ID, og.ID}).Scan(&journals))
	if journals != 0 {
		t.Fatalf("B-S81: D's, F's and G's orders have %d journals; by hand none", journals)
	}
	d, err := a.GetOrder(ctx, od.ID)
	noErr(t, err)
	if d.Overpaid != 28000 || d.OverpaidOwed != 28000 || !d.OverpaidOpen {
		t.Fatalf("B-S81 D: overpaid %d owed %d open %v; by hand 280.00 to give back", d.Overpaid, d.OverpaidOwed, d.OverpaidOpen)
	}
	walletClean(t)
}

// B-S92 (W73, W76, W78; docs/MALL_ADS_DESIGN.md §9): 推广金 is paid first
// and booked only when the platform finds the money; a photo is of one
// transfer; what the platform takes back says why; it never goes below 0.
//
//	the owner sends in a transfer of 2,000.00 with its photo: nothing booked
//	the platform confirms it: tg_balance 2,000.00, tg_paid −2,000.00
//	the same photo again, for the 推广金 or for the fees: refused
//	a second one, 500.00 said, 480.00 arrived: confirmed at 480.00 with why:
//	  tg_balance 2,000.00 + 480.00 = 2,480.00, tg_paid −2,480.00
//	300.00 the salesperson got in cash, written by the platform:
//	  tg_balance 2,480.00 + 300.00 = 2,780.00, tg_paid −2,780.00
//	the second one did not arrive after all: taken back, with why:
//	  tg_balance 2,780.00 − 480.00 = 2,300.00, tg_paid −2,300.00
//	2,300.01 asked back: refused, 2,300.00 at most
//	2,300.00 asked back: nothing booked until it is sent;
//	  sent (BDO-7781): tg_balance 0, tg_out 2,300.00
//	the transfer came back to the platform: the payment back taken back:
//	  tg_balance 2,300.00, tg_out 0
//	each step: tg_balance + tg_paid + tg_from_mb + tg_spent + tg_out = 0
//	(at the end 2,300.00 − 2,300.00 + 0 + 0 + 0 = 0); the balance and the
//	fee book never move
func TestBalanceSampleTgTopups(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	owner := hireOwner(t, s.store)
	acc := feePayAccount(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")

	at := time.Now().Add(-time.Hour)
	proof := s.feeProof(t, owner)
	in := app.TgTopupInput{Amount: 200000, AccountID: acc.ID, PaidAt: &at, RefTail: "8173", ProofID: proof}
	p1, err := a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), in)
	noErr(t, err)
	s.tg(t, "B-S92 2,000.00 sent in", tgAccts{})
	p1, err = a.ConfirmTgTopup(ctx, admin, p1.ID, 0, "", uniq("c"))
	noErr(t, err)
	if p1.Status != "confirmed" || p1.Confirmed == nil || *p1.Confirmed != 200000 {
		t.Fatalf("B-S92 confirmed: %+v", p1)
	}
	s.tg(t, "B-S92 2,000.00 confirmed", tgAccts{Balance: 200000, Paid: -200000})
	_, err = a.ConfirmTgTopup(ctx, admin, p1.ID, 0, "", uniq("c"))
	wantCode(t, err, "TG_TOPUP_DECIDED")

	// a photo is of one transfer: here, and among the fees' payments
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), in)
	wantCode(t, err, "TG_PROOF_USED")
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), app.FeePayInput{Amount: 200000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "8173", ProofID: proof})
	wantCode(t, err, "VALIDATION")
	feeProof := s.feeProof(t, owner)
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), app.FeePayInput{Amount: 5000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "5511", ProofID: feeProof})
	noErr(t, err)
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), app.TgTopupInput{Amount: 5000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "5511", ProofID: feeProof})
	wantCode(t, err, "TG_PROOF_USED")

	// what arrived, not what was said
	p2 := s.tgSay(t, owner, acc.ID, 50000, "9041")
	_, err = a.ConfirmTgTopup(ctx, admin, p2.ID, 48000, "", uniq("c"))
	wantCode(t, err, "VALIDATION")
	p2, err = a.ConfirmTgTopup(ctx, admin, p2.ID, 48000, "到账少了 20.00 手续费", uniq("c"))
	noErr(t, err)
	s.tg(t, "B-S92 480.00 confirmed", tgAccts{Balance: 248000, Paid: -248000})
	r, err := a.RecordTgReceipt(ctx, admin, s.merchantID, app.TgReceiptInput{Currency: "PHP", Amount: 30000, Method: "现金",
		Note: "业务员当面收"}, uniq("r"))
	noErr(t, err)
	if r.Source != "platform" || r.Status != "confirmed" {
		t.Fatalf("B-S92 the receipt: %+v", r)
	}
	s.tg(t, "B-S92 300.00 received in cash", tgAccts{Balance: 278000, Paid: -278000})
	_, err = a.RevokeTgTopup(ctx, admin, p2.ID, "", uniq("v"))
	wantCode(t, err, "VALIDATION")
	p2, err = a.RevokeTgTopup(ctx, admin, p2.ID, "其实没到账，银行退回了", uniq("v"))
	noErr(t, err)
	if p2.Status != "revoked" || p2.RevokeNote != "其实没到账，银行退回了" {
		t.Fatalf("B-S92 taken back: %+v", p2)
	}
	s.tg(t, "B-S92 480.00 taken back", tgAccts{Balance: 230000, Paid: -230000})

	// asked back: never more than it holds, booked when it is sent
	_, err = a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 230001, SendTo: "BDO 林某 0012 3456 7890"})
	if most := mostOf(t, err, "TG_SHORT"); most != 230000 {
		t.Fatalf("B-S92 at most %d paid back, hand-worked 2,300.00", most)
	}
	f, err := a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 230000, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	_, err = a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 100, SendTo: "BDO 林某 0012 3456 7890"})
	wantCode(t, err, "TG_REFUND_WAITING")
	s.tg(t, "B-S92 2,300.00 asked back", tgAccts{Balance: 230000, Paid: -230000})
	key := uniq("p")
	f, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-7781"}, key)
	noErr(t, err)
	if f.Status != "paid" || f.Paid == nil || *f.Paid != 230000 || f.TransferRef != "BDO-7781" {
		t.Fatalf("B-S92 paid back: %+v", f)
	}
	s.tg(t, "B-S92 2,300.00 paid back", tgAccts{Paid: -230000, Out: 230000})
	again, err := a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-7781"}, key)
	noErr(t, err)
	if again.ID != f.ID {
		t.Fatalf("B-S92 the same key paid back another: %+v", again)
	}
	s.tg(t, "B-S92 the same key again", tgAccts{Paid: -230000, Out: 230000})
	f, err = a.RevokeTgRefund(ctx, admin, f.ID, "转账被银行退回，钱没出去", uniq("v"))
	noErr(t, err)
	s.tg(t, "B-S92 the payment back taken back", tgAccts{Balance: 230000, Paid: -230000})

	want := []tgBookLine{
		{"tg_pay", fmt.Sprintf("tg_pay:%d", p1.ID), 200000, "tg_paid", -200000, 200000, ""},
		{"tg_pay", fmt.Sprintf("tg_pay:%d", p2.ID), 48000, "tg_paid", -48000, 248000, "到账少了 20.00 手续费"},
		{"tg_pay", fmt.Sprintf("tg_pay:%d", r.ID), 30000, "tg_paid", -30000, 278000, "业务员当面收"},
		{"tg_pay_revoke", fmt.Sprintf("tg_pay_revoke:%d", p2.ID), -48000, "tg_paid", 48000, 230000, "其实没到账，银行退回了"},
		{"tg_refund", fmt.Sprintf("tg_refund:%d", f.ID), -230000, "tg_out", 230000, 0, "BDO-7781"},
		{"tg_refund_revoke", fmt.Sprintf("tg_refund_revoke:%d", f.ID), 230000, "tg_out", -230000, 230000, "转账被银行退回，钱没出去"},
	}
	if got := tgJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S92 the 推广金's book:\n got %+v\nwant %+v", got, want)
	}
	// the other two books never moved (W77)
	s.balance(t, "B-S92 the balance", mbAccts{})
	s.book(t, "B-S92 the fee book", feeAccts{})
	walletClean(t)
}

// B-S93 (W70, W71, W77): an administrator moves money out of a merchant's
// balance into its 推广金, one line in each book, each with its note; taken
// back in both at once, while the 推广金 still has it to spare.
//
//	a mall order of 3,900.00 with the platform's coupon of 1,240.00, picked up:
//	  the balance 1,240.00; the fee 3,900.00 × 5% = 195.00 owed
//	500.00 moved, notes “用于充值推广金” and “商家余额转入”:
//	  balance 1,240.00 − 500.00 = 740.00, mb_tg 500.00; tg_balance 500.00, tg_from_mb −500.00
//	without one of the notes: refused; 740.01 more: refused, 740.00 at most
//	moved by mistake, nothing spent yet: taken back in both books:
//	  balance 740.00 + 500.00 = 1,240.00, mb_tg 0; tg_balance 0, tg_from_mb 0
//	moved again: as before, 740.00 and 500.00
//	200.00 of it paid back to the merchant: tg_balance 500.00 − 200.00 = 300.00, tg_out 200.00
//	taken back again: refused, the 推广金 has 300.00 < 500.00 to spare
//	the balance: 740.00 − 1,240.00 + 500.00 = 0; the 推广金: 300.00 − 500.00 + 200.00 = 0;
//	the fee book stays owed 195.00, charged −195.00 throughout
func TestBalanceSampleMerchantBalanceToTg(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	owner := hireOwner(t, s.store)
	o := s.couponPickupOf(t, 390000, 124000, 19500)
	s.balance(t, "B-S93 the coupon's 1,240.00", mbAccts{Balance: 124000, Coupon: -124000})
	s.book(t, "B-S93 the fee", feeAccts{Due: 19500, Charged: -19500})
	checked(t, "B-S93 the coupon's 1,240.00", o.ID)

	move := app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToTg, Amount: 50000, Note: "用于充值推广金", TgNote: "商家余额转入"}
	_, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToTg, Amount: 50000,
		Note: "用于充值推广金"}, uniq("m"))
	wantCode(t, err, "VALIDATION")
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToTg, Amount: 50000,
		TgNote: "商家余额转入"}, uniq("m"))
	wantCode(t, err, "VALIDATION")
	key := uniq("m")
	w1, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, move, key)
	noErr(t, err)
	if w1.Kind != app.MBToTg || w1.Note != "用于充值推广金" || w1.TgNote != "商家余额转入" || w1.FeeNote != "" {
		t.Fatalf("B-S93 the move: %+v", w1)
	}
	s.balance(t, "B-S93 500.00 moved", mbAccts{Balance: 74000, Coupon: -124000, Tg: 50000})
	s.tg(t, "B-S93 500.00 moved", tgAccts{Balance: 50000, FromMB: -50000})
	s.book(t, "B-S93 500.00 moved", feeAccts{Due: 19500, Charged: -19500})
	checked(t, "B-S93 500.00 moved", o.ID)
	again, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, move, key)
	noErr(t, err)
	if again.ID != w1.ID {
		t.Fatalf("B-S93 the same key moved again: %d, %d", w1.ID, again.ID)
	}
	s.tg(t, "B-S93 the same key again", tgAccts{Balance: 50000, FromMB: -50000})
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToTg, Amount: 74001,
		Note: "用于充值推广金", TgNote: "商家余额转入"}, uniq("m"))
	if most := mostOf(t, err, "MB_SHORT"); most != 74000 {
		t.Fatalf("B-S93 at most %d moved, hand-worked 740.00", most)
	}

	// moved by mistake: taken back in both books
	w1, err = a.RevokeMerchantWithdrawal(ctx, admin, w1.ID, "转错了，应该转去充服务费", uniq("v"))
	noErr(t, err)
	if w1.Status != "revoked" {
		t.Fatalf("B-S93 taken back: %+v", w1)
	}
	s.balance(t, "B-S93 taken back", mbAccts{Balance: 124000, Coupon: -124000})
	s.tg(t, "B-S93 taken back", tgAccts{})
	checked(t, "B-S93 taken back", o.ID)

	// moved again, 200.00 of it paid back: what left cannot come back
	w2, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, move, uniq("m"))
	noErr(t, err)
	s.balance(t, "B-S93 moved again", mbAccts{Balance: 74000, Coupon: -124000, Tg: 50000})
	s.tg(t, "B-S93 moved again", tgAccts{Balance: 50000, FromMB: -50000})
	f, err := a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 20000, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	f, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-2201"}, uniq("p"))
	noErr(t, err)
	s.tg(t, "B-S93 200.00 paid back", tgAccts{Balance: 30000, FromMB: -50000, Out: 20000})
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w2.ID, "又转错了", uniq("v"))
	if most := mostOf(t, err, "TG_REVOKE_SHORT"); most != 30000 {
		t.Fatalf("B-S93 the 推广金 has %d to spare, hand-worked 300.00", most)
	}
	s.balance(t, "B-S93 at the end", mbAccts{Balance: 74000, Coupon: -124000, Tg: 50000})
	s.tg(t, "B-S93 at the end", tgAccts{Balance: 30000, FromMB: -50000, Out: 20000})
	s.book(t, "B-S93 at the end", feeAccts{Due: 19500, Charged: -19500})
	checked(t, "B-S93 at the end", o.ID)

	wantMB := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", o.ID), 124000, "mb_coupon", -124000, 124000, ""},
		{"mb_to_tg", fmt.Sprintf("mb_to_tg:%d", w1.ID), -50000, "mb_tg", 50000, 74000, "用于充值推广金"},
		{"mb_to_tg_revoke", fmt.Sprintf("mb_to_tg_revoke:%d", w1.ID), 50000, "mb_tg", -50000, 124000, "转错了，应该转去充服务费"},
		{"mb_to_tg", fmt.Sprintf("mb_to_tg:%d", w2.ID), -50000, "mb_tg", 50000, 74000, "用于充值推广金"},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, wantMB) {
		t.Fatalf("B-S93 the balance's book:\n got %+v\nwant %+v", got, wantMB)
	}
	wantTg := []tgBookLine{
		{"tg_from_mb", fmt.Sprintf("tg_from_mb:%d", w1.ID), 50000, "tg_from_mb", -50000, 50000, "商家余额转入"},
		{"tg_from_mb_revoke", fmt.Sprintf("tg_from_mb_revoke:%d", w1.ID), -50000, "tg_from_mb", 50000, 0, "转错了，应该转去充服务费"},
		{"tg_from_mb", fmt.Sprintf("tg_from_mb:%d", w2.ID), 50000, "tg_from_mb", -50000, 50000, "商家余额转入"},
		{"tg_refund", fmt.Sprintf("tg_refund:%d", f.ID), -20000, "tg_out", 20000, 30000, "BDO-2201"},
	}
	if got := tgJournals(t, s.merchantID); !slices.Equal(got, wantTg) {
		t.Fatalf("B-S93 the 推广金's book:\n got %+v\nwant %+v", got, wantTg)
	}
	// the store's bill page and the platform's board say where it went
	board, err := a.AdminMerchantBalances(ctx, "", s.merchantID, 0)
	noErr(t, err)
	if len(board.Balances) != 1 || board.Balances[0].ToTg != 50000 || board.Balances[0].Balance != 74000 {
		t.Fatalf("B-S93 the platform's board: %+v", board.Balances)
	}
	tgb, err := a.AdminTgWallets(ctx, "", s.merchantID, "PHP", 0)
	noErr(t, err)
	if len(tgb.Wallets) != 1 || tgb.Wallets[0].FromBalance != 50000 || tgb.Wallets[0].PaidBack != 20000 || len(tgb.Lines) != 4 {
		t.Fatalf("B-S93 the platform's 推广金: %+v", tgb)
	}
	walletClean(t)
}

// B-S94 (W73, W77; TG15): a merchant stopped for its fees has no ads and
// pays for no click; its 推广金 stays as it is, the fee book and the 推广金
// each get nothing of the other; paid up, its ads go on.
//
//	six stores deliver to the customer; the 6th, 600 m away, bids 3.00 alone
//	  (its own limit of fees 30.00) and holds 500.00: tg_balance 500.00, tg_paid −500.00
//	its ad at the 2nd place, clicked: no one after it, the floor 1.00:
//	  available 500.00 − 1.00 = 499.00, nothing booked yet
//	two pickups of 390.00 in the mall: fees 19.50 + 19.50 = 39.00 > 30.00: stopped
//	the mall: five stores, no ad; a card of its shown before, clicked: not
//	  charged; the 推广金 500.00 held, 1.00 waiting; the fee book owes 39.00
//	39.00 received for the fees: working; its ad again, clicked: 1.00
//	the hour booked: tg_balance 500.00 − 2.00 = 498.00, tg_spent 2.00
//	498.00 − 500.00 + 0 + 2.00 + 0 = 0; the fee book: 0 − 39.00 + 39.00 = 0
func TestBalanceSampleTgFeeStopped(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	spot := tgSpot()
	var shops []*tgShop
	for i := range 6 {
		shops = append(shops, tgShopAt(t, spot, float64(100*(i+1)), nil))
	}
	s := shops[5]
	s.ownFeeLimit(t, 3000)
	s.fund(t, 50000)
	s.bid(t, 300, 10000)
	s.tg(t, "B-S94 500.00", tgAccts{Balance: 50000, Paid: -50000})

	order, ads := tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 5, 1, 2, 3, 4}) || len(ads) != 1 {
		t.Fatalf("B-S94 the list: %v, ads at %v", order, ads)
	}
	if r := tgClick(t, ads[2], app.TgClickInput{}); !r.Charged {
		t.Fatalf("B-S94 the ad: %+v", r)
	}
	_, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	before := ads[2]
	if w := s.wallet(t); w.Balance != 50000 || w.Pending != 100 || w.Available != 49900 {
		t.Fatalf("B-S94 a click: %+v", w)
	}

	s.pickup(t, false, 39000)
	s.pickup(t, false, 39000)
	if st := s.feeState(t); !st.Locked {
		t.Fatalf("B-S94 39.00 of 30.00: %+v", st)
	}
	order, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 1, 2, 3, 4}) || len(ads) != 0 {
		t.Fatalf("B-S94 stopped: %v, ads at %v", order, ads)
	}
	if r := tgClick(t, before, app.TgClickInput{}); !r.Counted || r.Charged {
		t.Fatalf("B-S94 a card shown before: %+v", r)
	}
	if cs := s.clicks(t); cs[0].Reason != "off" {
		t.Fatalf("B-S94 the click while stopped: %+v", cs[0])
	}
	s.tg(t, "B-S94 stopped", tgAccts{Balance: 50000, Paid: -50000})
	if w := s.wallet(t); w.Pending != 100 || w.Available != 49900 {
		t.Fatalf("B-S94 stopped: %+v", w)
	}
	s.book(t, "B-S94 stopped", feeAccts{Due: 3900, Charged: -3900})

	_, err := a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 3900, Method: "bank",
		Note: "银行到账"}, uniq("r"))
	noErr(t, err)
	if st := s.feeState(t); st.Locked {
		t.Fatalf("B-S94 paid up: %+v", st)
	}
	order, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 5, 1, 2, 3, 4}) || len(ads) != 1 {
		t.Fatalf("B-S94 working again: %v, ads at %v", order, ads)
	}
	if r := tgClick(t, ads[2], app.TgClickInput{}); !r.Charged {
		t.Fatalf("B-S94 the ad again: %+v", r)
	}
	tgBookHour(t, s.merchantID)
	s.tg(t, "B-S94 the hour", tgAccts{Balance: 49800, Paid: -50000, Spent: 200})
	s.book(t, "B-S94 the hour", feeAccts{Charged: -3900, Received: 3900})
	var kinds []string
	for _, l := range tgJournals(t, s.merchantID) {
		kinds = append(kinds, l.Kind)
	}
	if !slices.Equal(kinds, []string{"tg_pay", "tg_charge"}) {
		t.Fatalf("B-S94 the 推广金's journals: %v", kinds)
	}
	walletClean(t)
}

// B-S95 (W73, W74, W75, W78; TG33, §9.4): an hour's clicks are one journal;
// a click the platform gives back is its own.
//
//	a transfer of 2,000.00 confirmed: tg_balance 2,000.00, tg_paid −2,000.00
//	in one hour 27 paid clicks: 25 × 3.37 = 84.25, one at 3.68, one at 3.02:
//	  84.25 + 3.68 + 3.02 = 90.95; the day took 90.95 of its 300.00;
//	  available 2,000.00 − 90.95 = 1,909.05, nothing booked yet
//	the hour booked, one tg_charge (tg_charge:<merchant>:PHP:<hour>):
//	  tg_balance 2,000.00 − 90.95 = 1,909.05, tg_spent 90.95
//	the 3.68 given back by the platform, with why:
//	  tg_balance 1,909.05 + 3.68 = 1,912.73, tg_spent 90.95 − 3.68 = 87.27;
//	  once only; the day still took 90.95
//	1,912.73 asked back and sent: tg_balance 0, tg_out 1,912.73
//	0 − 2,000.00 + 0 + 87.27 + 1,912.73 = 0
func TestBalanceSampleTgClicksBooked(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	acc := feePayAccount(t)
	p := s.tgSay(t, s.owner, acc.ID, 200000, "5521")
	_, err := a.ConfirmTgTopup(ctx, admin, p.ID, 0, "", uniq("c"))
	noErr(t, err)
	s.tg(t, "B-S95 2,000.00", tgAccts{Balance: 200000, Paid: -200000})
	s.bid(t, 500, 30000)

	prices := []int64{368, 302}
	for range 25 {
		prices = append(prices, 337)
	}
	for i, price := range prices {
		if r := tgClick(t, s.token(price, 500, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S95 click %d: %+v", i+1, r)
		}
	}
	if spent, n, _ := s.day(t); spent != 9095 || n != 27 {
		t.Fatalf("B-S95 the day: %d in %d", spent, n)
	}
	if w := s.wallet(t); w.Balance != 200000 || w.Pending != 9095 || w.Available != 190905 {
		t.Fatalf("B-S95 27 clicks: %+v", w)
	}
	s.tg(t, "B-S95 27 clicks", tgAccts{Balance: 200000, Paid: -200000})

	tgBookHour(t, s.merchantID)
	s.tg(t, "B-S95 the hour", tgAccts{Balance: 190905, Paid: -200000, Spent: 9095})
	lines := tgJournals(t, s.merchantID)
	if len(lines) != 2 || lines[1].Kind != "tg_charge" || lines[1].Balance != -9095 || lines[1].Other != "tg_spent" || lines[1].After != 190905 ||
		!strings.HasPrefix(lines[1].Key, fmt.Sprintf("tg_charge:%d:PHP:", s.merchantID)) || lines[1].Note != "27 次点击" {
		t.Fatalf("B-S95 the hour's journal: %+v", lines)
	}
	cs := s.clicks(t)
	var back int64
	for _, c := range cs {
		if !c.Booked {
			t.Fatalf("B-S95 a click not booked: %+v", c)
		}
		if c.Price == 368 {
			back = c.ID
		}
	}
	if w := s.wallet(t); w.Pending != 0 || w.Available != 190905 {
		t.Fatalf("B-S95 booked: %+v", w)
	}

	_, err = a.BackTgClick(ctx, admin, back, "申诉通过：同一台手机连点", uniq("b"))
	noErr(t, err)
	s.tg(t, "B-S95 3.68 given back", tgAccts{Balance: 191273, Paid: -200000, Spent: 8727})
	_, err = a.BackTgClick(ctx, admin, back, "申诉通过：同一台手机连点", uniq("b"))
	wantCode(t, err, "TG_NOT_PAID")
	if spent, n, _ := s.day(t); spent != 9095 || n != 27 {
		t.Fatalf("B-S95 the day after: %d in %d", spent, n)
	}

	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	f, err := a.AskTgRefund(ctx, s.owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 191273, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	_, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-9031"}, uniq("p"))
	noErr(t, err)
	s.tg(t, "B-S95 paid back", tgAccts{Paid: -200000, Spent: 8727, Out: 191273})
	var kinds []string
	for _, l := range tgJournals(t, s.merchantID) {
		kinds = append(kinds, l.Kind)
	}
	if !slices.Equal(kinds, []string{"tg_pay", "tg_charge", "tg_click_back", "tg_refund"}) {
		t.Fatalf("B-S95 the journals: %v", kinds)
	}
	walletClean(t)
}

// B-S97 a merchant's appeal let through gives the click back as the
// platform's own giving back does; one refused moves nothing (TG38;
// docs/MALL_ADS_DESIGN.md §18.6). By hand:
//
//	推广金 500.00 the platform got itself; clicks 2.75, 2.40 and 1.85 that
//	  day, the hour booked: tg_charge 7.00, the 推广金 493.00, spent 7.00
//	the merchant appeals 2.75 and 2.40; the platform refuses 2.40 (with
//	  why, no journal) and lets 2.75 through: tg_click_back 2.75 on its
//	  own key, the 推广金 495.75, spent 4.25; the same request again
//	  answers the same, with no other journal
//	the day's spend stays 7.00 (§18.2: the budget was used)
func TestBalanceSampleTgAppeal(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 50000)
	s.bid(t, 300, 10000)
	for _, price := range []int64{275, 240, 185} {
		if r := tgClick(t, s.token(price, 300, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S97 a click: %+v", r)
		}
	}
	tgBookHour(t, s.merchantID)
	s.tg(t, "B-S97 the hour", tgAccts{Balance: 49300, Paid: -50000, Spent: 700})
	cs := s.clicks(t) // newest first: 1.85, 2.40, 2.75
	for _, c := range cs[1:] {
		_, err := a.AppealTgClick(ctx, s.owner, s.branchID, c.ID, "同一台手机一分钟点了三次", "")
		noErr(t, err)
	}
	l, err := a.AdminTgAppeals(ctx, "asked", s.merchantID, 0)
	noErr(t, err)
	if len(l.Appeals) != 2 || l.Appeals[0].Click.Price != 240 || l.Appeals[1].Click.Price != 275 {
		t.Fatalf("B-S97 the appeals, the oldest first: %+v", l.Appeals)
	}
	refused, ok := l.Appeals[0].ID, l.Appeals[1].ID
	_, err = a.DecideTgAppeal(ctx, admin, refused, false, "间隔正常、不同网络", "")
	noErr(t, err)
	s.tg(t, "B-S97 refused", tgAccts{Balance: 49300, Paid: -50000, Spent: 700})
	_, err = a.DecideTgAppeal(ctx, admin, ok, true, "", "")
	wantCode(t, err, "VALIDATION")
	key := uniq("ap")
	ap, err := a.DecideTgAppeal(ctx, admin, ok, true, "", key)
	noErr(t, err)
	if ap.Status != "backed" || ap.Click.BackedAt == nil {
		t.Fatalf("B-S97 let through: %+v", ap)
	}
	s.tg(t, "B-S97 2.75 given back", tgAccts{Balance: 49575, Paid: -50000, Spent: 425})
	if _, err = a.DecideTgAppeal(ctx, admin, ok, true, "", key); err != nil {
		t.Fatalf("B-S97 the same request again: %v", err)
	}
	_, err = a.DecideTgAppeal(ctx, admin, ok, true, "", uniq("ap"))
	wantCode(t, err, "TG_DECIDED")
	s.tg(t, "B-S97 once", tgAccts{Balance: 49575, Paid: -50000, Spent: 425})
	lines := tgJournals(t, s.merchantID)
	var kinds []string
	for _, l := range lines {
		kinds = append(kinds, l.Kind)
	}
	last := lines[len(lines)-1]
	if !slices.Equal(kinds, []string{"tg_pay", "tg_charge", "tg_click_back"}) || last.Balance != 275 || last.Other != "tg_spent" ||
		last.After != 49575 || last.Key != fmt.Sprintf("tg_click_back:%d", cs[2].ID) || last.Note != "申诉通过 / appeal let through: 同一台手机一分钟点了三次" {
		t.Fatalf("B-S97 the journals: %+v", lines)
	}
	if spent, n, _ := s.day(t); spent != 700 || n != 3 {
		t.Fatalf("B-S97 the day: %d in %d", spent, n)
	}
	walletClean(t)
}

// B-S98 一个总部品牌的点击记在两家分店，整点合成商户的一张 tg_charge；总部申诉通过退回一次
// （docs/MALL_ADS_DESIGN.md §18.7，凭证 tg_pay、tg_charge、tg_click_back，规则 W73–W75、W78）：
// 商户收 300.00；总部品牌 一品湘 的计划在 S 店卡上点了 2.40、在 T 店卡上点了 1.85、
// S 店又点了 2.75（不同的人）。整点：一张 tg_charge 2.40 + 1.85 + 2.75 = 7.00，
// 推广金 300.00 − 7.00 = 293.00。T 店自己申诉那次 NOT_FOUND、不动钱；总部对 T 店那次（1.85）申诉，平台通过：
// tg_click_back 1.85，推广金 293.00 + 1.85 = 294.85，花掉的 7.00 − 1.85 = 5.15；
// 当天预算还是记 7.00、3 次（退回不还预算）。S 店、T 店自己的页面都看不到这些点击。
func TestBalanceSampleTgChain(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	x := tgChainAt(t)
	x.fund(t, 30000)
	for _, c := range []struct{ store, outlet, price int64 }{{x.s, x.sMain, 240}, {x.t, x.tMain, 185}, {x.s, x.sMain, 275}} {
		if r := tgClick(t, x.tokenAt(c.store, c.outlet, c.price), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S98 a click: %+v", r)
		}
	}
	tgBookHour(t, x.merchantID)
	x.tg(t, "B-S98 the hour", tgAccts{Balance: 29300, Paid: -30000, Spent: 700})
	l, err := a.HQTgClicks(ctx, x.scope, x.brand, "", "", 0)
	noErr(t, err)
	var journals int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(DISTINCT journal_id) FROM tg_clicks WHERE plan_id = $1`, x.plan).Scan(&journals))
	if len(l.Clicks) != 3 || l.Clicks[1].BranchID != x.t || l.Clicks[1].Price != 185 || !l.Clicks[1].Booked || journals != 1 {
		t.Fatalf("B-S98 the clicks, in one journal: %d %+v", journals, l.Clicks)
	}
	for _, b := range []int64{x.t, x.s} {
		if own, err := a.MerchantTgClicks(ctx, b, 0, "", "", 0); err != nil || len(own.Clicks) != 0 {
			t.Fatalf("B-S98 store %d reads the head office's clicks: %v %v", b, own, err)
		}
	}
	// T's store cannot appeal it: not the store's plan, nothing moves
	_, err = a.AppealTgClick(ctx, x.owner, x.t, l.Clicks[1].ID, "同一个网络连点", "")
	wantCode(t, err, "NOT_FOUND")
	x.tg(t, "B-S98 the store's appeal", tgAccts{Balance: 29300, Paid: -30000, Spent: 700})
	_, err = a.AppealHQTgClick(ctx, x.owner, x.scope, l.Clicks[1].ID, "同一个网络连点", "")
	noErr(t, err)
	ap, err := a.AdminTgAppeals(ctx, "asked", x.merchantID, 0)
	noErr(t, err)
	if len(ap.Appeals) != 1 {
		t.Fatalf("B-S98 the appeal: %+v", ap.Appeals)
	}
	_, err = a.DecideTgAppeal(ctx, adminActor(t), ap.Appeals[0].ID, true, "", uniq("ap"))
	noErr(t, err)
	x.tg(t, "B-S98 1.85 given back", tgAccts{Balance: 29485, Paid: -30000, Spent: 515})
	var kinds []string
	for _, j := range tgJournals(t, x.merchantID) {
		kinds = append(kinds, j.Kind)
	}
	if !slices.Equal(kinds, []string{"tg_pay", "tg_charge", "tg_click_back"}) {
		t.Fatalf("B-S98 the journals: %v", kinds)
	}
	if spent, n, _ := x.day(t); spent != 700 || n != 3 {
		t.Fatalf("B-S98 the day: %d in %d", spent, n)
	}
	walletClean(t)
}

// B-S100 (docs/LISTING_ADS_DESIGN.md §8.1, §13.2, TG92): a merchant's hour
// of clicks in the mall and on its homes is one tg_charge: the mall 4.17 +
// 3.68 + 4.17 + 4.17 + 4.66 = 20.85, the homes 4.77 × 3 = 14.31, together
// 35.16 (tg_balance −35.16, tg_spent +35.16); the clicks of each channel
// add up to their part, of the one journal.
func TestBalanceSampleTgListing(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	_, err := a.SetTgChannel(ctx, adminActor(t), "PH", "homes", true)
	noErr(t, err)
	t.Cleanup(func() { _, _ = testApp.SetTgChannel(context.Background(), adminActor(t), "PH", "homes", false) })
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 100000)
	s.tg(t, "B-S100 1,000.00", tgAccts{Balance: 100000, Paid: -100000})
	s.bid(t, 500, 30000)
	// its homes plan (the Philippines: ₱2.00 a click the least, ₱50.00 a day)
	_, err = a.SaveTgChannelPlan(ctx, s.owner, s.branchID, "homes", s.brand, app.TgChannelPlanInput{Active: true, DailyBudget: 30000,
		Bids: map[string]int64{"homes_rent": 600}})
	noErr(t, err)
	var homes int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1 AND channel = 'homes'`, s.brand).Scan(&homes))
	if homes == s.plan {
		t.Fatal("B-S100 the homes plan is the mall's")
	}
	for _, p := range []int64{417, 368, 417, 417, 466} {
		if r := tgClick(t, s.token(p, 500, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S100 a click in the mall at %d: %+v", p, r)
		}
	}
	house := int64(seq.Add(1)) + 1e9
	for range 3 {
		tok := a.TgTokenForTest(app.TgCardForTest{Plan: homes, Merchant: s.merchantID, Branch: s.branchID, Brand: s.brand, Currency: "PHP",
			Slot: 2, Bid: 600, Floor: 200, Price: 477, Q: 125, Kind: "homes_rent", Ch: "homes", Tk: "house", Ti: house})
		if r := tgClick(t, tok, app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S100 a click on the home: %+v", r)
		}
	}
	s.tg(t, "B-S100 eight clicks, not booked", tgAccts{Balance: 100000, Paid: -100000})
	tgBookHour(t, s.merchantID)
	s.tg(t, "B-S100 the hour", tgAccts{Balance: 96484, Paid: -100000, Spent: 3516})
	lines := tgJournals(t, s.merchantID)
	if len(lines) != 2 || lines[1].Kind != "tg_charge" || lines[1].Balance != -3516 || lines[1].Other != "tg_spent" || lines[1].OtherBy != 3516 ||
		lines[1].Note != "8 次点击" {
		t.Fatalf("B-S100 the hour's journal: %+v", lines)
	}
	var mall, onHomes, journals int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(price) FILTER (WHERE channel = 'mall'), 0), COALESCE(sum(price) FILTER (WHERE channel = 'homes'), 0),
		count(DISTINCT journal_id) FROM tg_clicks WHERE merchant_id = $1`, s.merchantID).Scan(&mall, &onHomes, &journals))
	if mall != 2085 || onHomes != 1431 || journals != 1 {
		t.Fatalf("B-S100 the clicks: the mall %d, the homes %d, in %d journals; hand-worked 20.85 and 14.31 in one", mall, onHomes, journals)
	}
	walletClean(t)
}

// B-S104 (W74, W81, W84; docs/LISTING_ADS_DESIGN.md §8, the third batch):
// the jobs' clicks are paid as the other channels' are, each from its own
// book. In one hour:
//
//	好味餐厅's 推广金 (₱500.00): 2 clicks in the mall ₱3.10 + ₱2.85 = ₱5.95
//	  and 3 on its waiter's job ₱2.10 × 3 = ₱6.30 → at the hour one
//	  tg_charge of 5.95 + 6.30 = ₱12.25: tg_balance 500.00 − 12.25 =
//	  487.75, tg_spent 12.25 (the clicks by channel add up to the journal)
//	李太太's 推广金 (₱200.00): 2 clicks on her childcare job ₱1.00 × 2 → one
//	  tgc_charge of ₱2.00: tgc_balance 198.00, tgc_paid −200.00, tgc_spent
//	  2.00; 198.00 − 200.00 + 2.00 = 0
//
// Neither journal moves the other's accounts (W84).
func TestBalanceSampleTgJobs(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	_, err := a.SetTgChannel(ctx, adminActor(t), "PH", "jobs", true)
	noErr(t, err)
	t.Cleanup(func() { _, _ = testApp.SetTgChannel(context.Background(), adminActor(t), "PH", "jobs", false) })
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 50000)
	s.bid(t, 500, 30000)
	// its jobs plan (the Philippines: ₱1.00 a click the least, ₱50.00 a day)
	_, err = a.SaveTgChannelPlan(ctx, s.owner, s.branchID, "jobs", s.brand, app.TgChannelPlanInput{Active: true, DailyBudget: 5000,
		Bids: map[string]int64{"jobs": 300}})
	noErr(t, err)
	var jobsPlan int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1 AND channel = 'jobs'`, s.brand).Scan(&jobsPlan))
	for _, p := range []int64{310, 285} {
		if r := tgClick(t, s.token(p, 500, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S104 a click in the mall at %d: %+v", p, r)
		}
	}
	job := int64(seq.Add(1)) + 1e9
	for range 3 {
		tok := a.TgTokenForTest(app.TgCardForTest{Plan: jobsPlan, Merchant: s.merchantID, Branch: s.branchID, Brand: s.brand, Currency: "PHP",
			Slot: 2, Bid: 300, Floor: 100, Price: 210, Q: 132, Kind: "jobs", Ch: "jobs", Tk: "job", Ti: job})
		if r := tgClick(t, tok, app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S104 a click on the job: %+v", r)
		}
	}
	// 李太太's job and her 推一推 (₱2.50 a click at most, ₱20.00 a day)
	m := tgJobsCity(t)
	li := poster(t)
	tgcFunded(t, li, 20000)
	in := m.homeJob("育儿阿姨 " + word(""))
	in.Category, in.Body, in.Perks, in.DaysWeek = "childcare", "照顾一岁半的宝宝，喂饭、洗澡、哄睡，陪玩讲故事，宝宝睡觉时做点家务。"+word(" "), []string{"meals"}, 6
	in.Shifts = []app.JobShift{{Name: "白天", Start: "08:00", End: "18:00"}}
	nj := postHome(t, m, li, in)
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET currency = 'PHP' WHERE id = $1`, nj.ID)
	noErr(t, err)
	b, err := a.StartTgBoost(ctx, li, uniq("b"), app.TgBoostInput{TargetKind: "job", Ref: fmt.Sprint(nj.ID), Daily: 2000, Days: 3, Bid: 250})
	noErr(t, err)
	for range 2 {
		tok := a.TgTokenForTest(app.TgCardForTest{Boost: b.ID, Person: li, Currency: "PHP", Slot: 6, Bid: 250, Floor: 100, Price: 100, Q: 110,
			Kind: "jobs", Ch: "jobs", Tk: "job", Ti: nj.ID})
		if r := tgClick(t, tok, app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S104 a click on 李太太's job: %+v", r)
		}
	}
	s.tg(t, "B-S104 five clicks, not booked", tgAccts{Balance: 50000, Paid: -50000})
	tgc(t, "B-S104 two clicks, not booked", li, tgcAccts{Balance: 20000, Paid: -20000})
	tgBookHour(t, s.merchantID)
	tgcBookHour(t, li)
	s.tg(t, "B-S104 the store's hour", tgAccts{Balance: 48775, Paid: -50000, Spent: 1225})
	tgc(t, "B-S104 李太太's hour", li, tgcAccts{Balance: 19800, Paid: -20000, Spent: 200})
	lines := tgJournals(t, s.merchantID)
	if len(lines) != 2 || lines[1].Kind != "tg_charge" || lines[1].Balance != -1225 || lines[1].Other != "tg_spent" || lines[1].OtherBy != 1225 ||
		lines[1].Note != "5 次点击" {
		t.Fatalf("B-S104 the store's journal: %+v", lines)
	}
	var mall, onJobs, journals int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(price) FILTER (WHERE channel = 'mall'), 0), COALESCE(sum(price) FILTER (WHERE channel = 'jobs'), 0),
		count(DISTINCT journal_id) FROM tg_clicks WHERE merchant_id = $1`, s.merchantID).Scan(&mall, &onJobs, &journals))
	if mall != 595 || onJobs != 630 || journals != 1 {
		t.Fatalf("B-S104 the clicks: the mall %d, the jobs %d, in %d journals; hand-worked 5.95 and 6.30 in one", mall, onJobs, journals)
	}
	pl := tgcJournals(t, li)
	if last := pl[len(pl)-1]; len(pl) != 2 || last.Kind != "tgc_charge" || last.Balance != -200 || last.Other != "tgc_spent" || last.OtherBy != 200 ||
		last.Note != "2 次点击" {
		t.Fatalf("B-S104 李太太's journal: %+v", pl)
	}
	walletClean(t)
}

// B-S103 (W80, W83, W84; docs/LISTING_ADS_DESIGN.md §8.2, TG93–TG96): a
// person's 推广金 is paid first and booked only when the platform finds the
// money; a photo is of one transfer; what the platform takes back says why;
// it goes back only to the account of the transfer confirmed last.
//
//	the person sends in 200.00 from GCash …2468 with its photo: nothing booked
//	the platform confirms it: tgc_balance 200.00, tgc_paid −200.00
//	the same photo again, or the same picture uploaded again: refused
//	a second one, 500.00 said, 480.00 arrived: confirmed at 480.00 with why:
//	  tgc_balance 200.00 + 480.00 = 680.00, tgc_paid −680.00
//	the second one did not arrive after all: taken back, with why:
//	  tgc_balance 680.00 − 480.00 = 200.00, tgc_paid −200.00
//	a third, 150.00 from Maya …1357, confirmed:
//	  tgc_balance 200.00 + 150.00 = 350.00, tgc_paid −350.00
//	350.01 asked back: refused, 350.00 at most
//	all of it asked back: 350.00, to …1357 (the transfer confirmed last);
//	  nothing booked until it is sent; sent (GC-5521): tgc_balance 0, tgc_out 350.00
//	the transfer came back to the platform: the payment back taken back:
//	  tgc_balance 350.00, tgc_out 0
//	each step: tgc_balance + tgc_paid + tgc_spent + tgc_out = 0 (at the end
//	350.00 − 350.00 + 0 + 0 = 0); the person has no other account
func TestBalanceSampleTgcTopups(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	me, _ := customer(t)
	acc := feePayAccount(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	at := time.Now().Add(-time.Hour)

	pic := shotJPEG(t)
	in := app.TgcTopupInput{Amount: 20000, AccountID: acc.ID, PaidAt: &at, RefTail: "8173", Payer: "GCash 0917 555 2468",
		ProofID: tgcShot(t, me, pic)}
	p1, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	noErr(t, err)
	tgc(t, "B-S103 200.00 sent in", me, tgcAccts{})
	p1, err = a.ConfirmTgcTopup(ctx, admin, p1.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	if p1.Status != "confirmed" || p1.Confirmed == nil || *p1.Confirmed != 20000 || p1.PayerTail != "2468" {
		t.Fatalf("B-S103 confirmed: %+v", p1)
	}
	tgc(t, "B-S103 200.00 confirmed", me, tgcAccts{Balance: 20000, Paid: -20000})
	_, err = a.ConfirmTgcTopup(ctx, admin, p1.ID, 0, "", false, uniq("c"))
	wantCode(t, err, "TG_TOPUP_DECIDED")
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	wantCode(t, err, "TG_SHOT_USED")
	again := in
	again.ProofID = tgcShot(t, me, pic)
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), again)
	wantCode(t, err, "TG_SHOT_USED")

	// what arrived, not what was said
	p2 := tgcSay(t, me, acc.ID, 50000, "9041")
	_, err = a.ConfirmTgcTopup(ctx, admin, p2.ID, 48000, "", false, uniq("c"))
	wantCode(t, err, "VALIDATION")
	p2, err = a.ConfirmTgcTopup(ctx, admin, p2.ID, 48000, "到账少了 20.00 手续费", false, uniq("c"))
	noErr(t, err)
	tgc(t, "B-S103 480.00 confirmed", me, tgcAccts{Balance: 68000, Paid: -68000})
	_, err = a.RevokeTgcTopup(ctx, admin, p2.ID, "", uniq("v"))
	wantCode(t, err, "VALIDATION")
	p2, err = a.RevokeTgcTopup(ctx, admin, p2.ID, "其实没到账，GCash 退回了", uniq("v"))
	noErr(t, err)
	if p2.Status != "revoked" || p2.RevokeNote != "其实没到账，GCash 退回了" {
		t.Fatalf("B-S103 taken back: %+v", p2)
	}
	tgc(t, "B-S103 480.00 taken back", me, tgcAccts{Balance: 20000, Paid: -20000})
	p3, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), app.TgcTopupInput{Amount: 15000, AccountID: acc.ID, PaidAt: &at, RefTail: "6620",
		Payer: "Maya 0918-777-1357", ProofID: tgcShot(t, me, nil)})
	noErr(t, err)
	p3, err = a.ConfirmTgcTopup(ctx, admin, p3.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	tgc(t, "B-S103 150.00 confirmed", me, tgcAccts{Balance: 35000, Paid: -35000})

	// asked back: never more than it holds, to the account paid from last,
	// booked when it is sent
	_, err = a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP", Amount: 35001})
	if most := mostOf(t, err, "TG_SHORT"); most != 35000 {
		t.Fatalf("B-S103 at most %d paid back, hand-worked 350.00", most)
	}
	f, err := a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
	noErr(t, err)
	if f.Amount != 35000 || f.TopupID != p3.ID || f.PayerTail != "1357" || f.Status != "asked" {
		t.Fatalf("B-S103 asked back: %+v; hand-worked 350.00 to …1357", f)
	}
	_, err = a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP", Amount: 100})
	wantCode(t, err, "TG_REFUND_WAITING")
	tgc(t, "B-S103 350.00 asked back", me, tgcAccts{Balance: 35000, Paid: -35000})
	key := uniq("p")
	f, err = a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-5521"}, key)
	noErr(t, err)
	if f.Status != "paid" || f.Paid == nil || *f.Paid != 35000 || f.TransferRef != "GC-5521" {
		t.Fatalf("B-S103 paid back: %+v", f)
	}
	tgc(t, "B-S103 350.00 paid back", me, tgcAccts{Paid: -35000, Out: 35000})
	same, err := a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-5521"}, key)
	noErr(t, err)
	if same.ID != f.ID {
		t.Fatalf("B-S103 the same key paid back another: %+v", same)
	}
	tgc(t, "B-S103 the same key again", me, tgcAccts{Paid: -35000, Out: 35000})
	_, err = a.RevokeTgcRefund(ctx, admin, f.ID, "转账被退回，钱没出去", uniq("v"))
	noErr(t, err)
	tgc(t, "B-S103 the payment back taken back", me, tgcAccts{Balance: 35000, Paid: -35000})

	want := []tgBookLine{
		{"tgc_pay", fmt.Sprintf("tgc_pay:%d", p1.ID), 20000, "tgc_paid", -20000, 20000, "转账到账"},
		{"tgc_pay", fmt.Sprintf("tgc_pay:%d", p2.ID), 48000, "tgc_paid", -48000, 68000, "到账少了 20.00 手续费"},
		{"tgc_pay_revoke", fmt.Sprintf("tgc_pay_revoke:%d", p2.ID), -48000, "tgc_paid", 48000, 20000, "其实没到账，GCash 退回了"},
		{"tgc_pay", fmt.Sprintf("tgc_pay:%d", p3.ID), 15000, "tgc_paid", -15000, 35000, "转账到账"},
		{"tgc_refund", fmt.Sprintf("tgc_refund:%d", f.ID), -35000, "tgc_out", 35000, 0, "GC-5521"},
		{"tgc_refund_revoke", fmt.Sprintf("tgc_refund_revoke:%d", f.ID), 35000, "tgc_out", -35000, 35000, "转账被退回，钱没出去"},
	}
	if got := tgcJournals(t, me); !slices.Equal(got, want) {
		t.Fatalf("B-S103 the person's 推广金:\n got %+v\nwant %+v", got, want)
	}
	// the person has no other account, and the journals are of no store (W84)
	var others, stores int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM wallet_accounts WHERE customer_id = $1 AND NOT starts_with(kind, 'tgc_')),
		(SELECT count(*) FROM wallet_journals j WHERE starts_with(j.kind, 'tgc_') AND (j.branch_id IS NOT NULL OR j.merchant_id IS NOT NULL))`, me).
		Scan(&others, &stores))
	if others != 0 || stores != 0 {
		t.Fatalf("B-S103 %d other accounts, %d journals at a store", others, stores)
	}
	walletClean(t)
}

// B-S102 (W83; docs/LISTING_ADS_DESIGN.md TG94): a photo of a transfer is
// of one transfer in the three books together (服务费付款、商家推广金、
// 个人推广金), the same picture uploaded again too.
//
//	a merchant's top-up of 1,000.00 with photo X, confirmed: tg_balance 1,000.00
//	a person uploads the same picture X for a top-up of 1,000.00: refused
//	  TG_SHOT_USED, no journal; the person's 推广金 0, 0, 0, 0
//	a person's top-up of 300.00 with photo Y, confirmed: tgc_balance 300.00
//	the merchant uploads Y: for the fees refused (VALIDATION), for the
//	  推广金 refused (TG_PROOF_USED); the merchant's 推广金 stays 1,000.00
func TestBalanceSampleTgShotOnce(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	owner := hireOwner(t, s.store)
	acc := feePayAccount(t)
	at := time.Now().Add(-time.Hour)
	me, _ := customer(t)

	x := shotJPEG(t)
	merchantShot := func(pic []byte) int64 {
		id, err := a.AddFeeFile(ctx, "proof", s.branchID, owner.ID, app.Upload{Data: pic, By: app.UploadActor{Type: "staff", ID: owner.ID}})
		noErr(t, err)
		return id
	}
	mp, err := a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), app.TgTopupInput{Amount: 100000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "4410", ProofID: merchantShot(x)})
	noErr(t, err)
	_, err = a.ConfirmTgTopup(ctx, admin, mp.ID, 0, "", uniq("c"))
	noErr(t, err)
	s.tg(t, "B-S102 the merchant's 1,000.00", tgAccts{Balance: 100000, Paid: -100000})
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), app.TgcTopupInput{Amount: 100000, AccountID: acc.ID, PaidAt: &at, RefTail: "4410",
		Payer: "GCash 0917 555 2468", ProofID: tgcShot(t, me, x)})
	wantCode(t, err, "TG_SHOT_USED")
	tgc(t, "B-S102 refused", me, tgcAccts{})
	if lines := tgcJournals(t, me); len(lines) != 0 {
		t.Fatalf("B-S102 journals: %+v", lines)
	}

	y := shotJPEG(t)
	p, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), app.TgcTopupInput{Amount: 30000, AccountID: acc.ID, PaidAt: &at, RefTail: "7702",
		Payer: "GCash 0917 555 2468", ProofID: tgcShot(t, me, y)})
	noErr(t, err)
	_, err = a.ConfirmTgcTopup(ctx, admin, p.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	tgc(t, "B-S102 the person's 300.00", me, tgcAccts{Balance: 30000, Paid: -30000})
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), app.FeePayInput{Amount: 30000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "7702", ProofID: merchantShot(y)})
	wantCode(t, err, "VALIDATION")
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), app.TgTopupInput{Amount: 30000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "7702", ProofID: merchantShot(y)})
	wantCode(t, err, "TG_PROOF_USED")
	// it was the photo: with a picture of its own the same payment is sent in
	fp, err := a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), app.FeePayInput{Amount: 30000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "7702", ProofID: merchantShot(shotJPEG(t))})
	noErr(t, err)
	if fp.Status != "submitted" {
		t.Fatalf("B-S102 the fees with a photo of its own: %+v", fp)
	}
	s.tg(t, "B-S102 the merchant's stays", tgAccts{Balance: 100000, Paid: -100000})
	walletClean(t)
}

// B-S99 (W80–W82; docs/LISTING_ADS_DESIGN.md §8.2, TG89–TG96): a person's
// 推广金 all the way round, with 推一推 on their fridge.
//
//	a transfer of 200.00 confirmed: tgc_balance 200.00, tgc_paid −200.00
//	three paid clicks in an hour, 0.62 + 0.55 + 0.80 = 1.97: nothing booked
//	  yet (what may be spent 200.00 − 1.97 = 198.03)
//	the hour's one tgc_charge: tgc_balance 200.00 − 1.97 = 198.03, tgc_spent 1.97
//	the 0.80 one appealed and let through (tgc_click_back):
//	  tgc_balance 198.03 + 0.80 = 198.83, tgc_spent 1.97 − 0.80 = 1.17
//	all of it asked back (the 推一推 stops), paid to the GCash it came from:
//	  tgc_balance 0, tgc_out 198.83
//	each step the four add up to 0: at the end 0 − 200.00 + 1.17 + 198.83 = 0
func TestBalanceSampleTgcBoost(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	tgc(t, "B-S99 200.00", amy, tgcAccts{Balance: 20000, Paid: -20000})
	fridge := m.tgThing(t, amy, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, amy, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: fmt.Sprint(fridge), Daily: 2000, Days: 3, Bid: 80})
	noErr(t, err)
	for _, p := range []int64{62, 55, 80} {
		if r := tgClick(t, tgcToken(b, amy, 80, p), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S99 a click at %d: %+v", p, r)
		}
	}
	tgc(t, "B-S99 three clicks, not booked", amy, tgcAccts{Balance: 20000, Paid: -20000})
	offer, err := a.TgBoostOfferOf(ctx, amy, "market", fmt.Sprint(fridge))
	noErr(t, err)
	if offer.Available != 19803 {
		t.Fatalf("B-S99 may spend %d, hand-worked 198.03", offer.Available)
	}
	tgcBookHour(t, amy)
	tgc(t, "B-S99 the hour", amy, tgcAccts{Balance: 19803, Paid: -20000, Spent: 197})
	lines := tgcJournals(t, amy)
	if last := lines[len(lines)-1]; len(lines) != 2 || last.Kind != "tgc_charge" || last.Balance != -197 || last.Other != "tgc_spent" ||
		last.OtherBy != 197 || last.After != 19803 || last.Note != "3 次点击" {
		t.Fatalf("B-S99 the hour's journal: %+v", lines)
	}
	// the 0.80 one appealed, let through
	clicks, err := a.MyTgcClicks(ctx, amy, b.ID, 0)
	noErr(t, err)
	var click int64
	for _, c := range clicks.Clicks {
		if c.Price == 80 && c.Booked && c.CanAppeal {
			click = c.ID
		}
	}
	if len(clicks.Clicks) != 3 || click == 0 {
		t.Fatalf("B-S99 the clicks: %+v", clicks.Clicks)
	}
	_, err = a.AppealTgcClick(ctx, amy, click, "同一个人连着点了两次")
	noErr(t, err)
	_, err = a.AppealTgcClick(ctx, amy, click, "再申诉一次")
	wantCode(t, err, "TG_APPEALED")
	appeals, err := a.AdminTgcAppeals(ctx, "asked")
	noErr(t, err)
	var appeal int64
	for _, x := range appeals {
		if x.ClickID == click {
			appeal = x.ID
		}
	}
	if appeal == 0 {
		t.Fatal("B-S99 the platform does not see the appeal")
	}
	back, err := a.DecideTgcAppeal(ctx, admin, appeal, true, "", uniq("d"))
	noErr(t, err)
	if back.BackedAt == nil || back.Appeal == nil || back.Appeal.Status != "backed" {
		t.Fatalf("B-S99 let through: %+v %+v", back, back.Appeal)
	}
	tgc(t, "B-S99 given back", amy, tgcAccts{Balance: 19883, Paid: -20000, Spent: 117})
	lines = tgcJournals(t, amy)
	if last := lines[len(lines)-1]; len(lines) != 3 || last.Kind != "tgc_click_back" || last.Balance != 80 || last.Other != "tgc_spent" ||
		last.OtherBy != -80 || last.After != 19883 {
		t.Fatalf("B-S99 the click given back: %+v", lines)
	}
	// all of it back
	f, err := a.AskTgcRefund(ctx, amy, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
	noErr(t, err)
	if f.Amount != 19883 || f.PayerTail != "2468" {
		t.Fatalf("B-S99 asked back: %+v", f)
	}
	stopped, err := a.MyTgBoosts(ctx, amy, 0)
	noErr(t, err)
	if stopped.Boosts[0].Status != "stopped" || stopped.Boosts[0].StoppedBy != "refund" {
		t.Fatalf("B-S99 the 推一推 once the money is asked back: %+v", stopped.Boosts[0])
	}
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	_, err = a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-6630"}, uniq("p"))
	noErr(t, err)
	tgc(t, "B-S99 paid back", amy, tgcAccts{Balance: 0, Paid: -20000, Spent: 117, Out: 19883})
	walletClean(t)
}

// B-S101 (W80, W83; docs/LISTING_ADS_DESIGN.md §9.4): what was spent cannot
// be taken back.
//
//	500.00 confirmed: tgc_balance 500.00
//	two clicks of 60.20 booked: 500.00 − 120.40 = 379.60, tgc_spent 120.40
//	the photo was false, the platform takes the 500.00 back: refused
//	  (TG_REVOKE_SHORT: 379.60 at most), nothing booked
//	the person barred instead: every 推一推 stops, a card shown before is not
//	  paid for; the 379.60 stays as it is (tgc_balance 379.60, tgc_paid
//	  −500.00, tgc_spent 120.40: 379.60 − 500.00 + 120.40 = 0)
func TestBalanceSampleTgcSpentStays(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	cy := m.seller(t)
	tgcFunded(t, cy, 0)
	p := tgcSay(t, cy, feePayAccount(t).ID, 50000, "5150")
	_, err := a.ConfirmTgcTopup(ctx, admin, p.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	thing := m.tgThing(t, cy, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, cy, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: fmt.Sprint(thing), Daily: 20000, Days: 1, Bid: 6020})
	noErr(t, err)
	for range 2 {
		if r := tgClick(t, tgcToken(b, cy, 6020, 6020), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S101 a click of 60.20: %+v", r)
		}
	}
	tgcBookHour(t, cy)
	tgc(t, "B-S101 120.40 spent", cy, tgcAccts{Balance: 37960, Paid: -50000, Spent: 12040})
	_, err = a.RevokeTgcTopup(ctx, admin, p.ID, "截图是假的", uniq("v"))
	if most := mostOf(t, err, "TG_REVOKE_SHORT"); most != 37960 {
		t.Fatalf("B-S101 may take back %d, hand-worked 379.60", most)
	}
	tgc(t, "B-S101 not taken back", cy, tgcAccts{Balance: 37960, Paid: -50000, Spent: 12040})
	card := tgcToken(b, cy, 6020, 6020)
	_, err = a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "截图是假的，先禁投"})
	noErr(t, err)
	mine, err := a.MyTgBoosts(ctx, cy, 0)
	noErr(t, err)
	if mine.Boosts[0].Status != "stopped" || mine.Boosts[0].StoppedBy != "platform" {
		t.Fatalf("B-S101 barred: %+v", mine.Boosts[0])
	}
	if r := tgClick(t, card, app.TgClickInput{}); r.Charged || lastTgcClick(t, b.ID).reason != "off" {
		t.Fatalf("B-S101 a card shown before: %+v %+v", r, lastTgcClick(t, b.ID))
	}
	tgc(t, "B-S101 stays", cy, tgcAccts{Balance: 37960, Paid: -50000, Spent: 12040})
	walletClean(t)
}

// B-S105 (W80–W84; docs/LISTING_ADS_DESIGN.md §9.2, §20.9): a person's month
// of 个人推广金 is what its journals did, before + every line = after.
//
//	300.00 confirmed; 150.00 confirmed, then revoked (a wrong photo)
//	clicks of 0.62, 0.55, 0.80 on their fridge, booked in one tgc_charge 1.97
//	the 0.55 found not to count, given back (tgc_click_back 0.55)
//	100.00 asked back and paid, then the transfer bounced (revoked)
//	this month: before 0; + 450.00 − 150.00 − 1.97 + 0.55 − 100.00 + 100.00
//	  = 298.58 after, 7 journals; the clicks: 3 paid, 1.97 taken, 0.55
//	  back, 1.42 spent
//	the books: tgc_balance 298.58, tgc_paid −300.00, tgc_spent 1.42,
//	  tgc_out 0: 298.58 − 300.00 + 1.42 + 0 = 0
//	the month before: 0 to 0, nothing; the next: before 298.58, nothing
func TestBalanceSampleTgcBill(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	mei := m.seller(t)
	tgcFunded(t, mei, 30000)
	wrong := tgcSay(t, mei, feePayAccount(t).ID, 15000, "9911")
	_, err := a.ConfirmTgcTopup(ctx, admin, wrong.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	_, err = a.RevokeTgcTopup(ctx, admin, wrong.ID, "截图是别人的", uniq("v"))
	noErr(t, err)
	fridge := m.tgThing(t, mei, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, mei, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: fmt.Sprint(fridge), Daily: 2000, Days: 3, Bid: 80})
	noErr(t, err)
	for _, p := range []int64{62, 55, 80} {
		if r := tgClick(t, tgcToken(b, mei, 80, p), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S105 a click at %d: %+v", p, r)
		}
	}
	tgcBookHour(t, mei)
	clicks, err := a.MyTgcClicks(ctx, mei, b.ID, 0)
	noErr(t, err)
	for _, c := range clicks.Clicks {
		if c.Price == 55 {
			_, err = a.BackTgcClick(ctx, admin, c.ID, "同一网络连着点", uniq("k"))
			noErr(t, err)
		}
	}
	f, err := a.AskTgcRefund(ctx, mei, uniq("f"), app.TgcRefundAsk{Currency: "PHP", Amount: 10000})
	noErr(t, err)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	_, err = a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-7001"}, uniq("p"))
	noErr(t, err)
	_, err = a.RevokeTgcRefund(ctx, admin, f.ID, "转账被退回来了", uniq("r"))
	noErr(t, err)
	tgc(t, "B-S105 the books", mei, tgcAccts{Balance: 29858, Paid: -30000, Spent: 142})

	bill, err := a.MyTgcBill(ctx, mei, "PHP", "")
	noErr(t, err)
	k := bill.Book
	if k.Before != 0 || k.Paid != 45000 || k.PayRevoked != 15000 || k.Charged != 197 || k.Back != 55 || k.Refunded != 10000 ||
		k.RefundRevoked != 10000 || k.After != 29858 || k.Journals != 7 || !bill.Open || bill.Currency != "PHP" {
		t.Fatalf("B-S105 the month's book %+v (%+v), hand-worked 0 + 450.00 − 150.00 − 1.97 + 0.55 − 100.00 + 100.00 = 298.58, 7 journals", k, bill)
	}
	if k.Before+k.Paid-k.PayRevoked-k.Charged+k.Back-k.Refunded+k.RefundRevoked != k.After {
		t.Fatalf("B-S105 before + the lines is not after: %+v", k)
	}
	r := bill.Total
	if len(bill.Rows) != 1 || bill.Rows[0].BoostID != b.ID || bill.Rows[0].Channel != "market" || bill.Rows[0].Title == "" ||
		r.Clicks != 3 || r.Paid != 3 || r.Taken != 197 || r.Back != 55 || r.Spent != 142 || r.Spent != k.Charged-k.Back {
		t.Fatalf("B-S105 the month's clicks %+v %+v, hand-worked 3 paid, 1.97 taken, 0.55 back, 1.42 spent", bill.Rows, r)
	}
	// the platform reads the same; the months around it have nothing
	same, err := a.AdminTgcBill(ctx, mei, "PHP", bill.Month)
	noErr(t, err)
	if same.Book != k || same.Total != r {
		t.Fatalf("B-S105 the platform's %+v", same)
	}
	_, err = a.AdminTgcBill(ctx, 0, "PHP", "")
	wantCode(t, err, "VALIDATION")
	this, err := time.Parse("2006-01", bill.Month)
	noErr(t, err)
	before, err := a.MyTgcBill(ctx, mei, "PHP", this.AddDate(0, -1, 0).Format("2006-01"))
	noErr(t, err)
	if before.Book != (app.TgcBillBook{}) || len(before.Rows) != 0 || before.Open {
		t.Fatalf("B-S105 the month before: %+v", before)
	}
	next, err := a.MyTgcBill(ctx, mei, "PHP", this.AddDate(0, 1, 0).Format("2006-01"))
	noErr(t, err)
	if next.Book.Before != 29858 || next.Book.After != 29858 || next.Book.Journals != 0 || len(next.Rows) != 0 || !next.Open {
		t.Fatalf("B-S105 the next month: %+v", next)
	}
	_, err = a.MyTgcBill(ctx, mei, "PHP", "2026-13")
	wantCode(t, err, "VALIDATION")
	walletClean(t)
}

// keptOf is what the store's owner is told at sign-in of the features of
// money that are off while money is still there (GJ7, featureKeptSQL).
func keptOf(t *testing.T, s *store) []string {
	t.Helper()
	for _, r := range hireOwner(t, s).Roles {
		if r.BranchID == s.branchID && r.Features != nil {
			return r.Features.Kept
		}
	}
	t.Fatalf("no features at the sign-in of store %d", s.branchID)
	return nil
}

// B-S111 (docs/MERCHANT_FEATURES_DESIGN.md F18, GJ6, GJ7; W9, W15):
// 充值送 turned off sells nothing new, and the stored value customers hold
// pays, goes back and is paid out as before. The campaign of B-S1, pay
// 1,000.00 get 200.00 and two coupons of 50.00:
//
//	a top-up waiting at the counter, the campaign on: not turned off
//	paid in cash: principal +1,000.00, bonus +200.00; store_topup −1,000.00, store_bonus −200.00
//	the campaign paused: turned off; a top-up, one at the counter, a new
//	  campaign, the old one started again: all refused, nothing booked
//	two chicken 338.00 − a coupon 50.00 = 288.00 from stored value, as B-S1:
//	  bonus ⌊28800 × 20000 ÷ 120000⌋ = 48.00, principal 240.00; stored sales 288.00
//	one chicken refunded (D7a): 288.00 − (169.00 − 50.00) = 169.00, all stored value (SV-S3):
//	  principal ⌊16900 × 24000 ÷ 28800⌋ = ⌊14083.3⌋ = 140.83, bonus 169.00 − 140.83 = 28.17;
//	  stored sales 288.00 − 169.00 = 119.00
//	  left: principal 760.00 + 140.83 = 900.83, bonus 152.00 + 28.17 = 180.17
//	paid out, the store's reason (B-S2): 900.83, nothing kept, 180.17 void
//	the store: −1,000.00 − 200.00 + 119.00 + 900.83 + 180.17 = 0
func TestBalanceSampleStoredOff(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	system := &app.User{}

	tp, err := a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: s.big})
	noErr(t, err)
	_, err = a.SetFeature(ctx, system, s.branchID, "stored", false)
	featureInUse(t, err, "stored_campaigns_on", "topups_waiting")
	tp, err = a.ConfirmTopup(ctx, s.branchID, tp.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	noErr(t, err)
	if tp.Status != "paid" || tp.Pay != 100000 || tp.Bonus != 20000 {
		t.Fatalf("B-S111 top-up %+v", tp)
	}
	wantBooks(t, "B-S111 top-up", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})

	noErr(t, a.SetStoredCampaignStatus(ctx, s.branchID, s.campaign, "paused", s.owner))
	_, err = a.SetFeature(ctx, system, s.branchID, "stored", false)
	noErr(t, err)
	if k := keptOf(t, s.store); !slices.Contains(k, "stored") {
		t.Fatalf("B-S111 the customer's stored value keeps the pages: %v", k)
	}
	_, err = a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: s.big})
	wantCode(t, err, "FEATURE_OFF")
	_, err = a.StartStaffTopup(ctx, s.branchID, app.TopupInput{Phone: phone, Amount: 50000}, s.owner)
	wantCode(t, err, "FEATURE_OFF")
	_, err = a.SaveStoredCampaign(ctx, s.branchID, 0, app.StoredCampaignInput{Name: "充 500 送 50",
		Tiers: []app.StoredTierInput{{Pay: 50000, Bonus: 5000}}}, s.owner)
	wantCode(t, err, "FEATURE_OFF")
	wantCode(t, a.SetStoredCampaignStatus(ctx, s.branchID, s.campaign, "active", s.owner), "FEATURE_OFF")
	if o, err := a.StoredOffers(ctx, s.slug, cust); err != nil || o.Enabled {
		t.Fatalf("B-S111 the store page still sells top-ups: %+v %v", o, err)
	}
	wantBooks(t, "B-S111 turned off", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})

	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, true, nil)
	noErr(t, err)
	if o.Totals.Total != 28800 || o.StoredBonusPaid != 4800 || o.StoredPrincipalPaid != 24000 {
		t.Fatalf("B-S111 spend: total %d, bonus %d, principal %d; hand-worked 28800, 4800, 24000",
			o.Totals.Total, o.StoredBonusPaid, o.StoredPrincipalPaid)
	}
	checked(t, "B-S111 paid from stored value, 充值送 off", o.ID)
	o = finishPickup(t, o, s.staff)
	wantBooks(t, "B-S111 spend", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 28800})

	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x", Method: "现金"}, s.owner)
	noErr(t, err)
	if rq.Suggested != 16900 || rq.CashPart != 0 || rq.CreditPart != 16900 || rq.StoredPart != 16900 {
		t.Fatalf("B-S111 refund %+v, hand-worked 16900, cash 0, all of it stored value", rq)
	}
	checked(t, "B-S111 one chicken refunded, 充值送 off", o.ID)
	if bal := storedAt(t, cust, s.branchID); bal.Principal != 90083 || bal.Bonus != 18017 {
		t.Fatalf("B-S111 left %+v, hand-worked 90083 + 18017", bal)
	}
	wantBooks(t, "B-S111 refund", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 11900})

	q, err := a.StoredCashout(ctx, s.branchID, cust, app.CashoutInput{Reason: "store", PayType: "cash", Consent: "in_person",
		IdemKey: uniq("bs111")}, s.owner)
	noErr(t, err)
	if q.PaidOut != 90083 || q.Clawback != 0 || q.Bonus != 18017 {
		t.Fatalf("B-S111 payback %+v, hand-worked paid 90083 kept 0 void 18017", q)
	}
	wantBooks(t, "B-S111 payback", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 11900, "store_cashout": 90083, "store_bonus_void": 18017})
	if k := keptOf(t, s.store); slices.Contains(k, "stored") {
		t.Fatalf("B-S111 nothing held, yet the pages stay: %v", k)
	}
	walletClean(t)
}

// B-S112 (F20, GJ7; W15, W16): 退款和找零存店铺余额 turned off puts no new
// money into a balance; the balance customers hold pays and comes back as
// before. B-S3's orders:
//
//	A 338.00 in cash, one chicken 169.00 refunded into the balance while it is on:
//	  balance 169.00; store_refund −169.00
//	turned off (nothing keeps it on): the balance keeps the pages
//	B tea + water 99.00 from the balance: balance 70.00; store_sales 99.00
//	B's tea into the balance: refused, nothing booked
//	B's tea refunded in money: all of it was balance, it goes back there:
//	  balance 139.00; store_sales 30.00
//	C 338.00 = balance 139.00 + cash 199.00: balance 0; store_sales 169.00
//	the store: −169.00 + 169.00 = 0 = minus the customer's 0
func TestBalanceSampleStoreCreditOff(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	owner := ownerOf(t, s.branchID)
	two := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}

	o, err := s.placeAs(t, phone, "pickup", two, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	noErr(t, err)
	checked(t, "B-S112 A refunded into the balance", o.ID)
	wantBooks(t, "B-S112 A", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900})

	_, err = a.SetFeature(ctx, &app.User{}, s.branchID, "store_credit", false)
	noErr(t, err)
	if k := keptOf(t, s); !slices.Contains(k, "store_credit") {
		t.Fatalf("B-S112 the customer's balance keeps the pages: %v", k)
	}
	if p, err := a.PayOptions(ctx, s.branchID); err != nil || p.ChangeCredit {
		t.Fatalf("B-S112 change still goes into a balance: %+v %v", p, err)
	}

	b, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	if b.Totals.Total != 9900 || b.CreditPaid != 9900 {
		t.Fatalf("B-S112 B total %d paid from balance %d, hand-worked 9900", b.Totals.Total, b.CreditPaid)
	}
	checked(t, "B-S112 B paid from the balance, switched off", b.ID)
	b = finishPickup(t, b, s.staff)
	wantBooks(t, "B-S112 B", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 9900})
	_, _, err = a.Refund(ctx, b.ID, app.RefundInput{Lines: refundLines(itemByName(b, "tea").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	wantCode(t, err, "FEATURE_OFF")
	wantBooks(t, "B-S112 refused", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 9900})
	rq, _, err := a.Refund(ctx, b.ID, app.RefundInput{Lines: refundLines(itemByName(b, "tea").ID, 1), Reason: "x", Method: "现金"}, owner)
	noErr(t, err)
	if rq.CashPart != 0 || rq.CreditPart != 6900 {
		t.Fatalf("B-S112 B refund %+v, hand-worked cash 0, balance 6900", rq)
	}
	checked(t, "B-S112 B refunded, switched off", b.ID)
	if c := creditAt(t, cust, s.branchID); c != 13900 {
		t.Fatalf("B-S112 balance %d, hand-worked 13900", c)
	}

	c, err := s.placeAs(t, phone, "pickup", two, true, nil)
	noErr(t, err)
	if c.CreditPaid != 13900 {
		t.Fatalf("B-S112 C paid from balance %d, hand-worked 13900", c.CreditPaid)
	}
	c = finishPickup(t, c, s.staff)
	checked(t, "B-S112 C", c.ID)
	wantBooks(t, "B-S112 C", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 16900})
	if cr := creditAt(t, cust, s.branchID); cr != 0 {
		t.Fatalf("B-S112 balance %d, hand-worked 0", cr)
	}
	if k := keptOf(t, s); slices.Contains(k, "store_credit") {
		t.Fatalf("B-S112 nothing held, yet the pages stay: %v", k)
	}
	walletClean(t)
}

// B-S113 (F19, GJ6, GJ7; W21–W24): 次卡 turned off sells no new card; a
// card sold is used, refunded and given back as before. B-S16's card
// "剪发 10 次" 2,500.00, worth 300.00 a use:
//
//	a sale waiting for the customer's code: not turned off
//	sold: card principal +2,500.00; store_pack_in −2,500.00
//	turned off: another sale refused; the card keeps the pages
//	a cut asked of Ken 450.00: the card pays 300.00 = 250.00 + 50.00, cash 150.00:
//	  left 2,250.00, 9 uses; store_pack_sales +300.00, store_pack_discount −50.00
//	the cut refunded (B-S18): 300.00 back to the card as a use, money 150.00:
//	  2,500.00, 10 uses; store_pack_sales 0, store_pack_discount 0
//	given back, the store's reason: 2,500.00 paid, nothing kept
//	the store: −2,500.00 + 2,500.00 = 0
func TestBalanceSamplePacksOff(t *testing.T) {
	s := newPackShop(t)
	ctx, a := context.Background(), testApp
	system := &app.User{}
	plan := s.plan(t, "剪发 10 次", s.cut, 10, 250000)
	_, phone := customer(t)

	st, err := a.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone, PlanID: plan}, s.staff0())
	noErr(t, err)
	_, err = a.SetFeature(ctx, system, s.branchID, "packs", false)
	featureInUse(t, err, "pack_sales_waiting")
	p, err := a.ConfirmPackSale(ctx, s.branchID, st.Pack.ID, app.PackConfirm{PayType: "cash",
		Verify: &app.CreditVerify{ID: st.Verify.ID, Code: st.Verify.DevCode}, IdemKey: uniq("pk")}, s.staff0())
	noErr(t, err)
	if p.Status != "active" || p.PrincipalLeft != 250000 || p.UsesLeft != 10 {
		t.Fatalf("B-S113 sold %+v", p)
	}
	wantBooks(t, "B-S113 sold", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000})

	_, err = a.SetFeature(ctx, system, s.branchID, "packs", false)
	noErr(t, err)
	if k := keptOf(t, s.store); !slices.Contains(k, "packs") {
		t.Fatalf("B-S113 the card keeps the pages: %v", k)
	}
	_, other := customer(t)
	_, err = a.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: other, PlanID: plan}, s.staff0())
	wantCode(t, err, "FEATURE_OFF")
	wantBooks(t, "B-S113 turned off", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000})

	o := s.visit(t, phone, s.at(1, 10, 0), map[int]int64{0: p.ID}, app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	if o.Totals.Total != 45000 || o.PackPaid != 30000 || o.PackPrincipalPaid != 25000 || o.PackDiscountPaid != 5000 || o.Due != 15000 {
		t.Fatalf("B-S113 used: total %d, card %d (%d + %d), due %d", o.Totals.Total, o.PackPaid, o.PackPrincipalPaid,
			o.PackDiscountPaid, o.Due)
	}
	if x := s.pack(t, p.ID); x.PrincipalLeft != 225000 || x.UsesLeft != 9 {
		t.Fatalf("B-S113 after the use %+v", x)
	}
	wantBooks(t, "B-S113 used", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000,
		"store_pack_sales": 30000, "store_pack_discount": -5000})

	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "不满意", Method: "现金"}, s.staff0())
	noErr(t, err)
	if rq.PackPart != 30000 || rq.Suggested != 15000 {
		t.Fatalf("B-S113 refund %+v, hand-worked card 30000, money 15000", rq)
	}
	checked(t, "B-S113 the cut refunded, 次卡 off", o.ID)
	if x := s.pack(t, p.ID); x.PrincipalLeft != 250000 || x.UsesLeft != 10 || x.Status != "active" {
		t.Fatalf("B-S113 after the refund %+v", x)
	}
	wantBooks(t, "B-S113 refunded", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000})

	got, err := a.RefundPack(ctx, s.branchID, p.ID, app.PackRefundInput{Reason: "store", PayType: "cash", Note: "不做了",
		IdemKey: uniq("pr")}, ownerOf(t, s.branchID))
	noErr(t, err)
	if got.Paid != 250000 || got.Kept != 0 {
		t.Fatalf("B-S113 given back %+v, hand-worked paid 250000 kept 0", got)
	}
	wantBooks(t, "B-S113 given back", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000, "store_pack_cashout": 250000})
	if k := keptOf(t, s.store); slices.Contains(k, "packs") {
		t.Fatalf("B-S113 no card, yet the pages stay: %v", k)
	}
	walletClean(t)
}

// B-S114 (F25, GJ6, GJ7; W73, W77): 竞价推广 turned off shows no new ad;
// the 推广金 stays and is asked back as before.
//
//	500.00 received: tg_balance 500.00, tg_paid −500.00
//	a plan bidding 3.00 on: not turned off; stopped: turned off
//	the plan set going again: refused; the 推广金 keeps the pages
//	500.00 asked back and sent: tg_balance 0, tg_out 500.00
//	0 − 500.00 + 0 + 0 + 500.00 = 0
func TestBalanceSampleTgOff(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	system := &app.User{}
	s.fund(t, 50000)
	s.bid(t, 300, 10000)
	s.tg(t, "B-S114 500.00", tgAccts{Balance: 50000, Paid: -50000})

	_, err := a.SetFeature(ctx, system, s.branchID, "tg", false)
	featureInUse(t, err, "tg_plans_live")
	_, err = a.StopTgPlan(ctx, s.owner, s.branchID, s.brand)
	noErr(t, err)
	_, err = a.SetFeature(ctx, system, s.branchID, "tg", false)
	noErr(t, err)
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 10000, NearbyBid: 300})
	wantCode(t, err, "FEATURE_OFF")
	if k := keptOf(t, s.store); !slices.Contains(k, "tg") {
		t.Fatalf("B-S114 the 推广金 keeps the pages: %v", k)
	}
	s.tg(t, "B-S114 turned off", tgAccts{Balance: 50000, Paid: -50000})

	f, err := a.AskTgRefund(ctx, s.owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 50000, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	f, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-1140"}, uniq("p"))
	noErr(t, err)
	if f.Status != "paid" || f.Paid == nil || *f.Paid != 50000 {
		t.Fatalf("B-S114 paid back: %+v", f)
	}
	s.tg(t, "B-S114 paid back", tgAccts{Paid: -50000, Out: 50000})
	if k := keptOf(t, s.store); slices.Contains(k, "tg") {
		t.Fatalf("B-S114 nothing held, yet the pages stay: %v", k)
	}
	walletClean(t)
}

// blocksOf is what a refused switch-off lists: each block's first items by
// its kind (FEATURE_IN_USE).
func blocksOf(t *testing.T, err error) map[string][]string {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "FEATURE_IN_USE" {
		t.Fatalf("want FEATURE_IN_USE, got %v", err)
	}
	c, _ := ae.Details.(*app.FeatureCheck)
	if c == nil {
		t.Fatalf("details %#v", ae.Details)
	}
	out := map[string][]string{}
	for _, b := range c.Blocks {
		out[b.Kind] = b.Items
	}
	return out
}

// B-S115 (docs/MERCHANT_FEATURES_DESIGN.md F13, GJ6, GJ7; W28–W32, W35,
// W44): 申请审批和奖惩 is turned off only once nothing waits and the money
// between the store and its people is settled; then the accounts read as
// they were and nothing new is asked. Worked by hand:
//
//	小林 asks to borrow 500.00 (paid back in cash)   refused: requests_waiting [JK]
//	the owner approves                             refused: requests_to_pay [JK]
//	paid from the drawer   staff_advance 500.00    小林 −500.00  store_staff_cash +500.00
//	                                               refused: staff_money_open [小林]
//	阿成 fined 100.00 in cash on 收钱当面点清, to explain   refused: actions_waiting [FK-0001]
//	explained, the owner keeps it  staff_fine 100.00  阿成 −100.00  store_staff_fine +100.00
//	handed in              staff_receive 100.00    阿成    0.00  store_staff_cash +400.00
//	小林 claims 200.00 (one receipt)               refused: requests_waiting [BX]
//	approved, against what he owes  staff_expense 200.00  小林 −300.00  store_staff_cost −200.00
//	he hands back 300.00   staff_receive 300.00    小林    0.00  store_staff_cash +100.00
//
// store: cash +100.00, cost −200.00, fine +100.00, together 0 = −(小林 + 阿成)
// (W15). Nothing waits, nobody owes: turned off. A new request and asking to
// call off 小林's approved day off are refused (FEATURE_OFF), nothing booked;
// the accounts and 小林's own read as before.
func TestBalanceSampleRequestsOff(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	off := func() error {
		_, err := a.SetFeature(ctx, f.owner, f.s.branchID, "requests", false)
		return err
	}
	refused := func(step, kind string, items ...string) {
		t.Helper()
		got := blocksOf(t, off())
		if !slices.Equal(got[kind], items) {
			t.Fatalf("B-S115 %s: %s = %v, want %v (all %v)", step, kind, got[kind], items, got)
		}
	}

	// a day off ten days ahead, approved: nothing waits for it
	annual := f.typeID(t, "annual")
	leave, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave", Body: "回老家",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.day(10), To: f.day(10)}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, leave.ID, "approve", "", now)
	noErr(t, err)

	r := f.advance(t, f.lin, 50000, now)
	refused("asked", "requests_waiting", r.No)
	r, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	refused("approved", "requests_to_pay", r.No)
	staffChecked(t, "B-S115 approved")
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: r.ID, Amount: 50000, Way: "cash"}, uniq("bs115"), now)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -50000 {
		t.Fatalf("B-S115 小林 after the borrowing: %d, hand-worked −500.00", d)
	}
	wantBooks(t, "B-S115 borrowing paid", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 50000})
	staffChecked(t, "B-S115 borrowing paid")
	refused("paid", "staff_money_open", "小林")

	rule := f.cashRule(t)
	fine, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 10000, How: "cash"}, now)
	noErr(t, err)
	refused("the fine to explain", "actions_waiting", "FK-0001")
	_, err = a.ExplainStaffAction(ctx, f.cheng, fine.ID, "找错了钱", now)
	noErr(t, err)
	v, err := a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "keep", "", 0, now)
	noErr(t, err)
	if v.State != "effective" || !v.CanCollect || staffDueOf(t, f.s.branchID, f.chengID) != -10000 {
		t.Fatalf("B-S115 the fine kept %+v, 阿成 %d, hand-worked −100.00", v, staffDueOf(t, f.s.branchID, f.chengID))
	}
	staffChecked(t, "B-S115 the fine kept")
	if got := blocksOf(t, off())["staff_money_open"]; !slices.Equal(got, []string{"小林", "阿成"}) {
		t.Fatalf("B-S115 the fine kept: owing %v", got)
	}
	_, err = a.ReceiveFromStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: fine.ID, Amount: 10000, Way: "cash"}, uniq("bs115"), now)
	noErr(t, err)
	wantBooks(t, "B-S115 the fine handed in", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 40000, "store_staff_fine": 10000})
	staffChecked(t, "B-S115 the fine handed in")
	refused("the fine handed in", "staff_money_open", "小林")

	c := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 20000, Day: f.day(0), Vendor: "菜市场", Category: "food"}}, nil, now)
	refused("the claim", "requests_waiting", c.No)
	c, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	if c.Amount != 20000 || c.Money.ToPay != 0 || c.Money.Due != -30000 {
		t.Fatalf("B-S115 the claim against what he owes: %+v money %+v, hand-worked −300.00", c, c.Money)
	}
	staffChecked(t, "B-S115 the claim approved")
	refused("the claim approved", "staff_money_open", "小林")
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: 30000, Way: "cash"}, uniq("bs115"), now)
	noErr(t, err)
	if staffDueOf(t, f.s.branchID, f.linID) != 0 || staffDueOf(t, f.s.branchID, f.chengID) != 0 {
		t.Fatalf("B-S115 settled: 小林 %d, 阿成 %d", staffDueOf(t, f.s.branchID, f.linID), staffDueOf(t, f.s.branchID, f.chengID))
	}
	books := map[string]int64{"store_staff_cash": 10000, "store_staff_cost": -20000, "store_staff_fine": 10000}
	wantBooks(t, "B-S115 settled", staffBooks(t, f.s.branchID), books)
	staffChecked(t, "B-S115 settled")

	ledger, err := a.StaffLedgerOf(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	mine, err := a.MyLedger(ctx, f.lin, f.s.branchID, now)
	noErr(t, err)
	noErr(t, off())
	var on bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT feature_on($1, 'requests')`, f.s.branchID).Scan(&on))
	if on {
		t.Fatal("B-S115 still on")
	}
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "advance",
		Advance: &app.AdvanceAsk{Amount: 10000, Repay: "cash"}}, now)
	wantCode(t, err, "FEATURE_OFF")
	wantCode(t, a.AskRevoke(ctx, f.lin, leave.ID, "", "不去了", now), "FEATURE_OFF")
	wantBooks(t, "B-S115 turned off", staffBooks(t, f.s.branchID), books)
	staffChecked(t, "B-S115 turned off")
	ledger2, err := a.StaffLedgerOf(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	mine2, err := a.MyLedger(ctx, f.lin, f.s.branchID, now)
	noErr(t, err)
	if !reflect.DeepEqual(ledger, ledger2) || mine2.Due != 0 || len(mine2.Entries) != len(mine.Entries) || len(mine.Entries) != 3 ||
		mine2.Entries[0].Kind != "staff_receive" || mine2.Entries[2].Kind != "staff_advance" {
		t.Fatalf("B-S115 the accounts turned off: %+v, before %+v; 小林's %+v", ledger2, ledger, mine2)
	}
	walletClean(t)
}

// B-S116 (docs/MERCHANT_FEATURES_DESIGN.md §10, GJ16, GJ7; W15, W16): the
// head office hands 退款和找零存店铺余额 down off and locked; as the
// owner's own switch (B-S112), no new money goes into a balance and the
// balance a customer holds pays as before. At Makati of the chain, B-S3's
// goods:
//
//	A 338.00 in cash, one chicken 169.00 refunded into the balance while it is on:
//	  balance 169.00; store_refund −169.00
//	handed down off and locked at both stores (nothing keeps it on); the
//	  owner cannot turn it on again; nothing booked
//	B tea 69.00 + water 30.00 = 99.00 from the balance: balance 70.00; store_sales 99.00
//	B's tea into the balance: refused, nothing booked
//	C two chicken 338.00 = balance 70.00 + cash 268.00: balance 0; store_sales 99.00 + 70.00 = 169.00
//	the store: −169.00 + 169.00 = 0 = minus the customer's 0
func TestBalanceSampleHQStoreCreditOff(t *testing.T) {
	c := newChain(t)
	s := c.store
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	boss := c.scope(t, c.boss)
	cust, phone := customer(t)
	owner := ownerOf(t, s.branchID)
	two := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}

	o, err := s.placeAs(t, phone, "pickup", two, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	noErr(t, err)
	checked(t, "B-S116 A refunded into the balance", o.ID)
	wantBooks(t, "B-S116 A", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900})

	off := false
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "f.store_credit", Mode: "lock", Value: app.SettingValue{On: &off}}}))
	plan, err := a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if plan.Stores != 2 || plan.Changed != 2 {
		t.Fatalf("B-S116 handed down: %+v", plan)
	}
	_, err = a.SetFeature(ctx, c.boss, s.branchID, "store_credit", true)
	wantCode(t, err, "FEATURE_LOCKED")
	if k := keptOf(t, s); !slices.Contains(k, "store_credit") {
		t.Fatalf("B-S116 the customer's balance keeps the pages: %v", k)
	}
	if p, err := a.PayOptions(ctx, s.branchID); err != nil || p.ChangeCredit {
		t.Fatalf("B-S116 change still goes into a balance: %+v %v", p, err)
	}
	wantBooks(t, "B-S116 handed down", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900})

	b, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	if b.Totals.Total != 9900 || b.CreditPaid != 9900 {
		t.Fatalf("B-S116 B total %d paid from balance %d, hand-worked 9900", b.Totals.Total, b.CreditPaid)
	}
	checked(t, "B-S116 B paid from the balance, handed down off", b.ID)
	b = finishPickup(t, b, s.staff)
	wantBooks(t, "B-S116 B", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 9900})
	_, _, err = a.Refund(ctx, b.ID, app.RefundInput{Lines: refundLines(itemByName(b, "tea").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	wantCode(t, err, "FEATURE_OFF")
	checked(t, "B-S116 B, its refund into the balance refused", b.ID)
	wantBooks(t, "B-S116 refused", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 9900})
	if cr := creditAt(t, cust, s.branchID); cr != 7000 {
		t.Fatalf("B-S116 balance %d, hand-worked 7000", cr)
	}

	cc, err := s.placeAs(t, phone, "pickup", two, true, nil)
	noErr(t, err)
	if cc.Totals.Total != 33800 || cc.CreditPaid != 7000 {
		t.Fatalf("B-S116 C total %d paid from balance %d, hand-worked 33800 and 7000", cc.Totals.Total, cc.CreditPaid)
	}
	cc = finishPickup(t, cc, s.staff)
	checked(t, "B-S116 C", cc.ID)
	wantBooks(t, "B-S116 C", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_sales": 16900})
	if cr := creditAt(t, cust, s.branchID); cr != 0 {
		t.Fatalf("B-S116 balance %d, hand-worked 0", cr)
	}
	if k := keptOf(t, s); slices.Contains(k, "store_credit") {
		t.Fatalf("B-S116 nothing held, yet the pages stay: %v", k)
	}
	walletClean(t)
}

// B-S117 (docs/MERCHANT_FEATURES_DESIGN.md §11, GJ18, GJ6, GJ7, §21.8; W15,
// W16): the platform makes 充值送 not offered and turns it off for the
// stores that have it (一起关掉), by the owner's own switch: a store with a
// campaign running is skipped and tried again on the next save; once off,
// the customer's stored value pays and is paid back as before, and the
// owner cannot turn it on; offered again, the store is back on. B-S111's
// store and numbers:
//
//	top-up 1,000.00 + bonus 200.00: store_topup −1,000.00, store_bonus −200.00
//	一起关掉 with 充 1000 送 200 running: skipped (in use), still on
//	the campaign paused, saved again: turned off, source platform
//	two chickens 288.00 from stored value: bonus 288.00 × 200 / 1,200 = 48.00,
//	  principal 240.00; store_stored_sales 288.00
//	offered again: on again (the platform turned it off), nothing booked
//	paid back: 1,000.00 − 240.00 = 760.00 in cash, 200.00 − 48.00 = 152.00 void
//	the store: −1,000.00 − 200.00 + 288.00 + 760.00 + 152.00 = 0
func TestBalanceSamplePlatformStoredOff(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	cust, phone := customer(t)
	system := &app.User{}
	t.Cleanup(func() {
		_, _ = a.SavePlatformFeatures(ctx, admin, []app.PlatformFeatureInput{{Key: "stored"}})
		_, _ = a.DB.Exec(ctx, `DELETE FROM platform_features`)
		a.ForgetPlatformFeatures()
	})
	closeOff := func() *app.PlatformFeatures {
		t.Helper()
		p, err := a.SavePlatformFeatures(ctx, admin, []app.PlatformFeatureInput{{Key: "stored", Closed: true, ClosedOff: true}})
		noErr(t, err)
		return p
	}
	skipped := func(p *app.PlatformFeatures) *app.PlatformSkip {
		for i, k := range p.Skipped {
			if k.BranchID == s.branchID {
				return &p.Skipped[i]
			}
		}
		return nil
	}
	lastLog := func() app.FeatureLogRow {
		t.Helper()
		f, err := a.FeaturesOf(ctx, s.branchID)
		noErr(t, err)
		for _, l := range f.Log {
			if l.Feature == "stored" {
				return l
			}
		}
		t.Fatal("B-S117 no line for 充值送 in the history")
		return app.FeatureLogRow{}
	}

	tp, err := a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: s.big})
	noErr(t, err)
	_, err = a.ConfirmTopup(ctx, s.branchID, tp.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	noErr(t, err)
	wantBooks(t, "B-S117 top-up", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})

	// 一起关掉 while 充 1000 送 200 runs: skipped, as the owner's switch would be
	p := closeOff()
	if k := skipped(p); k == nil || k.Why != "in_use" || k.Check == nil ||
		!slices.ContainsFunc(k.Check.Blocks, func(b app.FeatureBlock) bool { return b.Kind == "stored_campaigns_on" && b.Count == 1 }) {
		t.Fatalf("B-S117 the store with a campaign running: %+v", k)
	}
	if !slices.Contains(onKeys(t, a, s.branchID), "stored") {
		t.Fatal("B-S117 skipped, yet turned off")
	}
	wantBooks(t, "B-S117 skipped", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})

	// the campaign paused, the platform saves again: turned off for it
	noErr(t, a.SetStoredCampaignStatus(ctx, s.branchID, s.campaign, "paused", s.owner))
	p = closeOff()
	if skipped(p) != nil || p.TurnedOff < 1 || slices.Contains(onKeys(t, a, s.branchID), "stored") {
		t.Fatalf("B-S117 saved again: turned off %d, skipped %+v", p.TurnedOff, skipped(p))
	}
	if l := lastLog(); l.On || l.Source != "platform" || l.By != "" {
		t.Fatalf("B-S117 the history %+v", l)
	}
	if k := keptOf(t, s.store); !slices.Contains(k, "stored") {
		t.Fatalf("B-S117 the customer's stored value keeps the pages: %v", k)
	}
	_, err = a.SetFeature(ctx, system, s.branchID, "stored", true)
	wantCode(t, err, "FEATURE_CLOSED")
	_, err = a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: s.big})
	wantCode(t, err, "FEATURE_OFF")
	wantBooks(t, "B-S117 turned off", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000})

	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, true, nil)
	noErr(t, err)
	if o.Totals.Total != 28800 || o.StoredBonusPaid != 4800 || o.StoredPrincipalPaid != 24000 {
		t.Fatalf("B-S117 spend: total %d, bonus %d, principal %d; hand-worked 28800, 4800, 24000",
			o.Totals.Total, o.StoredBonusPaid, o.StoredPrincipalPaid)
	}
	checked(t, "B-S117 paid from stored value, 充值送 not offered", o.ID)
	o = finishPickup(t, o, s.staff)
	checked(t, "B-S117 picked up", o.ID)
	wantBooks(t, "B-S117 spend", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 28800})

	// offered again: the platform turned it off here, so it is on again
	p, err = a.SavePlatformFeatures(ctx, admin, []app.PlatformFeatureInput{{Key: "stored"}})
	noErr(t, err)
	if p.TurnedOn < 1 || !slices.Contains(onKeys(t, a, s.branchID), "stored") {
		t.Fatalf("B-S117 offered again: turned on %d", p.TurnedOn)
	}
	if l := lastLog(); !l.On || l.Source != "platform" {
		t.Fatalf("B-S117 the history %+v", l)
	}
	wantBooks(t, "B-S117 on again", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 28800})

	if bal := storedAt(t, cust, s.branchID); bal.Principal != 76000 || bal.Bonus != 15200 {
		t.Fatalf("B-S117 left %+v, hand-worked 76000 + 15200", bal)
	}
	q, err := a.StoredCashout(ctx, s.branchID, cust, app.CashoutInput{Reason: "store", PayType: "cash", Consent: "in_person",
		IdemKey: uniq("bs117")}, s.owner)
	noErr(t, err)
	if q.PaidOut != 76000 || q.Clawback != 0 || q.Bonus != 15200 {
		t.Fatalf("B-S117 payback %+v, hand-worked paid 76000 kept 0 void 15200", q)
	}
	wantBooks(t, "B-S117 payback", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 28800, "store_cashout": 76000, "store_bonus_void": 15200})
	walletClean(t)
}

// B-S118 (docs/MERCHANT_FEATURES_DESIGN.md §8.2, GJ10, §21.9; W9, W15): 常用
// 组合 “想多做回头客” turns 充值送 back on by the owner's own switch (source
// 常用组合); nothing is booked by turning it on, and what is sold after it
// is booked as any top-up. B-S111's store, its first-top-up tier 300 + 30:
//
//	the campaign paused, 充值送 off: a top-up refused, nothing booked
//	想多做回头客: 充值送 on, source combo; the campaign started again
//	first top-up 300.00 + bonus 30.00: store_topup −300.00, store_bonus −30.00
//	one chicken 169.00 from stored value (this tier gives no coupon):
//	  bonus ⌊16900 × 3000 ÷ 33000⌋ = ⌊1536.36⌋ = 15.36, principal 153.64;
//	  store_stored_sales 169.00; left principal 146.36, bonus 14.64
//	paid back, the store's reason: 146.36 in cash, nothing kept, 14.64 void
//	the store: −300.00 − 30.00 + 169.00 + 146.36 + 14.64 = 0
func TestBalanceSampleComboStoredOn(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	owner := hireOwner(t, s.store)

	noErr(t, a.SetStoredCampaignStatus(ctx, s.branchID, s.campaign, "paused", s.owner))
	_, err := a.SetFeature(ctx, &app.User{}, s.branchID, "stored", false)
	noErr(t, err)
	_, err = a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: s.first})
	wantCode(t, err, "FEATURE_OFF")
	wantBooks(t, "B-S118 off", storeBooks(t, s.branchID), map[string]int64{})

	r, err := a.TurnOnCombo(ctx, owner, s.branchID, "regulars")
	noErr(t, err)
	if len(r.Skipped) != 0 {
		t.Fatalf("B-S118 skipped %+v", r.Skipped)
	}
	if st := featureState(t, r.Features, "stored"); !st.On || st.Source != "combo" {
		t.Fatalf("B-S118 充值送 after the set: %+v", st)
	}
	wantBooks(t, "B-S118 turned on", storeBooks(t, s.branchID), map[string]int64{})
	noErr(t, a.SetStoredCampaignStatus(ctx, s.branchID, s.campaign, "active", s.owner))

	tp, err := a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: s.first})
	noErr(t, err)
	tp, err = a.ConfirmTopup(ctx, s.branchID, tp.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	noErr(t, err)
	if tp.Status != "paid" || tp.Pay != 30000 || tp.Bonus != 3000 {
		t.Fatalf("B-S118 top-up %+v, hand-worked 30000 + 3000", tp)
	}
	wantBooks(t, "B-S118 top-up", storeBooks(t, s.branchID), map[string]int64{"store_topup": -30000, "store_bonus": -3000})

	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, true, nil)
	noErr(t, err)
	if o.Totals.Total != 16900 || o.StoredBonusPaid != 1536 || o.StoredPrincipalPaid != 15364 {
		t.Fatalf("B-S118 spend: total %d, bonus %d, principal %d; hand-worked 16900, 1536, 15364",
			o.Totals.Total, o.StoredBonusPaid, o.StoredPrincipalPaid)
	}
	checked(t, "B-S118 paid from stored value, 充值送 on by the set", o.ID)
	o = finishPickup(t, o, s.staff)
	checked(t, "B-S118 picked up", o.ID)
	wantBooks(t, "B-S118 spend", storeBooks(t, s.branchID), map[string]int64{"store_topup": -30000, "store_bonus": -3000,
		"store_stored_sales": 16900})
	if bal := storedAt(t, cust, s.branchID); bal.Principal != 14636 || bal.Bonus != 1464 {
		t.Fatalf("B-S118 left %+v, hand-worked 14636 + 1464", bal)
	}

	q, err := a.StoredCashout(ctx, s.branchID, cust, app.CashoutInput{Reason: "store", PayType: "cash", Consent: "in_person",
		IdemKey: uniq("bs118")}, s.owner)
	noErr(t, err)
	if q.PaidOut != 14636 || q.Clawback != 0 || q.Bonus != 1464 {
		t.Fatalf("B-S118 payback %+v, hand-worked paid 14636 kept 0 void 1464", q)
	}
	wantBooks(t, "B-S118 payback", storeBooks(t, s.branchID), map[string]int64{"store_topup": -30000, "store_bonus": -3000,
		"store_stored_sales": 16900, "store_cashout": 14636, "store_bonus_void": 1464})
	walletClean(t)
}
