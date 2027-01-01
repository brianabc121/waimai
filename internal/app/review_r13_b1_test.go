package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The first batch of review bea0966 (docs/reviews/R13-bea0966.md §7.1): the
// ads' price, their day and hour, and the 推广金 of merchants and people.
// The amounts are worked by hand in PRICING_CHECK.md (TG-S27, TG-S28) and
// BALANCE_CHECK.md (B-S106 to B-S108).

// caughtBy is the wallet's check finding what a rule says.
func caughtBy(t *testing.T, what, rule string) {
	t.Helper()
	bad, err := testApp.CheckWallet(context.Background())
	noErr(t, err)
	if !strings.Contains(strings.Join(bad, "\n"), rule) {
		t.Fatalf("the check missed %s (%s): %v", what, rule, bad)
	}
}

// TG-S27 (TG6, TG26; B50a-3, brian 2026-12-28): the one next is never a
// shop ahead of the ad's place anyway. Six shops 100 m to 600 m away, one
// place, the 2nd; q is 1.10 for each, the floor ₱1.00.
//
//	A (100 m, 1st without ads) bids ₱6.00: 6.60
//	D (400 m, 4th) bids ₱7.00: 7.70, the best: it takes the 2nd place
//	E (500 m, 5th) bids ₱3.00: 3.30
//	D's next is E, not A (1st already, it would not pay for the 2nd
//	  place): 3.30 ÷ 1.10 = 3.00 → 3.00 + 0.01 = ₱3.01 (by A it was
//	  6.60 ÷ 1.10 = 6.00 → ₱6.01)
func TestR13TgNextIsNotAhead(t *testing.T) {
	tgAdsOn(t)
	spot := tgSpot()
	var shops []*tgShop
	for i := range 6 {
		s := tgShopAt(t, spot, float64(100*(i+1)), nil)
		s.fund(t, 20000)
		shops = append(shops, s)
	}
	shops[0].bid(t, 600, 10000)
	shops[3].bid(t, 700, 10000)
	shops[4].bid(t, 300, 10000)
	order, ads := tgOrder(t, tgMall(t, spot, nil), shops)
	if want := []int{0, 3, 1, 2, 4, 5}; !slices.Equal(order, want) || len(ads) != 1 || ads[2] == "" {
		t.Fatalf("TG-S27 the list %v, ads %v; want %v and one ad, the 2nd", order, ads, want)
	}
	if _, _, slot, bid, _, _, _, q, price, ok := testApp.TgCardOf(ads[2]); !ok || slot != 2 || bid != 700 || q != 110 || price != 301 {
		t.Fatalf("TG-S27 the 2nd place: bid %d q %d pays %d, hand-worked 3.01", bid, q, price)
	}
	if r := tgClick(t, ads[2], app.TgClickInput{}); !r.Charged {
		t.Fatalf("TG-S27 the click: %+v", r)
	}
	if spent, n, _ := shops[3].day(t); spent != 301 || n != 1 {
		t.Fatalf("TG-S27 the day took %d in %d", spent, n)
	}
	walletClean(t)
}

// TG-S28 (TG40; B50a-1): a day that stopped at its budget goes on only once
// the budget is higher and what is left pays one click at the highest bid.
//
//	budget ₱99.00, bid ₱5.00: twenty clicks at ₱4.75 = 95.00; the next,
//	  95.00 + 4.75 = 99.75 > 99.00: not charged, stopped
//	saved again at ₱99.00, or at ₱90.00: stopped still; raised to ₱99.99:
//	  95.00 + 5.00 = 100.00 > 99.99, stopped still; to ₱100.00: it goes on,
//	  and a click at ₱4.75 makes 99.75 ≤ 100.00
func TestR13TgDayGoesOn(t *testing.T) {
	tgAdsOn(t)
	ctx := context.Background()
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 50000)
	s.bid(t, 500, 10000)
	set := func(step string, budget int64, stopped bool) {
		t.Helper()
		s.bid(t, 500, budget)
		if _, _, got := s.day(t); got != stopped {
			t.Fatalf("TG-S28 %s: stopped %v, want %v", step, got, stopped)
		}
	}
	set("begins", 9900, false)
	for range 20 {
		if r := tgClick(t, s.token(475, 500, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("TG-S28 a click of 4.75: %+v", r)
		}
	}
	if r := tgClick(t, s.token(475, 500, 0), app.TgClickInput{}); r.Charged {
		t.Fatalf("TG-S28 95.00 + 4.75 = 99.75 over 99.00: %+v", r)
	}
	if spent, n, stopped := s.day(t); spent != 9500 || n != 20 || !stopped {
		t.Fatalf("TG-S28 the day: %d in %d, stopped %v", spent, n, stopped)
	}
	set("saved again as it was", 9900, true)
	set("less", 9000, true)
	set("raised, not by one click at the bid (95.00 + 5.00 = 100.00)", 9999, true)
	set("raised enough", 10000, false)
	if r := tgClick(t, s.token(475, 500, 0), app.TgClickInput{}); !r.Charged {
		t.Fatalf("TG-S28 95.00 + 4.75 = 99.75 of 100.00: %+v", r)
	}
	if spent, n, _ := s.day(t); spent != 9975 || n != 21 {
		t.Fatalf("TG-S28 at the end: %d in %d, hand-worked 99.75 in 21", spent, n)
	}
	// clicks kept say the budget of their moment (W75)
	var budgets []int64
	rows, err := testApp.DB.Query(ctx, `SELECT DISTINCT budget FROM tg_clicks WHERE plan_id = $1 AND charged ORDER BY 1`, s.plan)
	noErr(t, err)
	for rows.Next() {
		var b int64
		noErr(t, rows.Scan(&b))
		budgets = append(budgets, b)
	}
	noErr(t, rows.Err())
	if !slices.Equal(budgets, []int64{9900, 10000}) {
		t.Fatalf("TG-S28 the budgets of the clicks: %v", budgets)
	}
	walletClean(t)
}

// Whose clicks are not paid (TG29, TG34, TG47): somebody of the head office
// who has no role at any store (its finance), and a click that waited while
// the merchant asked the 推广金 back.
func TestR13TgClicksOfTheHeadOfficeAndAskedBack(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	fin := hireOwner(t, plainFeeStore(t, nil).store) // a role elsewhere, none here
	if r := tgClick(t, s.token(201, 300, 0), app.TgClickInput{StaffID: fin.ID}); !r.Charged {
		t.Fatalf("somebody else's owner: %+v", r)
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO merchant_roles (merchant_id, user_id, role) VALUES ($1, $2, 'finance')`, s.merchantID, fin.ID)
	noErr(t, err)
	if r := tgClick(t, s.token(201, 300, 0), app.TgClickInput{StaffID: fin.ID, Device: uniq("dev")}); !r.Counted || r.Charged {
		t.Fatalf("the head office's finance: %+v", r)
	}
	if c := s.clicks(t)[0]; c.Reason != "staff" {
		t.Fatalf("the head office's finance: %q, want staff", c.Reason)
	}

	// the book held by somebody asking the 推广金 back; the click waits for
	// it, and finds what was asked
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SELECT id FROM wallet_accounts WHERE merchant_id = $1 AND kind = 'tg_balance' FOR UPDATE`, s.merchantID)
	noErr(t, err)
	type res struct {
		r   *app.TgClickResult
		err error
	}
	done := make(chan res, 1)
	tok := s.token(201, 300, 0)
	go func() {
		r, err := a.ClickTgAd(ctx, app.TgClickInput{Token: tok, Device: uniq("dev")})
		done <- res{r, err}
	}()
	waitLocked(t, s.merchantID)
	_, err = tx.Exec(ctx, `INSERT INTO tg_refunds (merchant_id, branch_id, currency, amount, send_to) VALUES ($1, $2, 'PHP', 9799, 'BDO 林某 0012')`,
		s.merchantID, s.branchID)
	noErr(t, err)
	noErr(t, tx.Commit(ctx))
	got := <-done
	noErr(t, got.err)
	if !got.r.Counted || got.r.Charged {
		t.Fatalf("a click while the 推广金 was asked back: %+v", got.r)
	}
	if c := s.clicks(t)[0]; c.Reason != "off" {
		t.Fatalf("a click while asked back: %q, want off", c.Reason)
	}
	if w := s.wallet(t); w.Pending != 201 {
		t.Fatalf("the 推广金: %+v, only the first click pending", w)
	}
	walletClean(t)
}

// waitLocked waits for a session of ours to wait for a lock.
func waitLocked(t *testing.T, _ int64) {
	t.Helper()
	for range 200 {
		var n int
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
			AND wait_event_type = 'Lock' AND state = 'active'`).Scan(&n))
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("nobody waits for the lock")
}

// A head office's plan opened through a store closed since: the clicks on
// its other outlets are paid (B50a-2, §18.7).
func TestR13TgChainPlanOfAClosedStore(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	c := newChain(t)
	boss := c.scope(t, c.boss)
	T, S := c.branchID, c.b2
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code = 'PH', currency = 'PHP' WHERE id = ANY($1)`, []int64{T, S})
	noErr(t, err)
	tMain, err := a.MainBrandID(ctx, T)
	noErr(t, err)
	sMain, err := a.MainBrandID(ctx, S)
	noErr(t, err)
	// T's own plan from before its brand went up
	own := &tgShop{feeStore: &feeStore{store: c.store, merchantID: c.mid}, brand: tMain, owner: c.boss}
	own.fund(t, 10000)
	own.bid(t, 300, 9000)
	page, err := a.MerchantTgPlans(ctx, T)
	noErr(t, err)
	if page.Budgets != 9000 || page.Least != 300 || len(page.Channels) != 0 {
		t.Fatalf("T's page before: budgets %d, least %d, channels %v", page.Budgets, page.Least, page.Channels)
	}
	yp, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: uniq("Yi Pin"), Code: brandCode("Y"), Color: "#a02c20",
		FromBrandID: tMain})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, yp, app.OutletInput{BranchID: S, How: "main", Name: "一品湘（S）", DineIn: true, Delivery: true})
	noErr(t, err)
	// the plan from before spends nothing now: not in the budgets, and no
	// message about them (F25b-3)
	page, err = a.MerchantTgPlans(ctx, T)
	noErr(t, err)
	if page.Budgets != 0 || page.Least != 0 || !page.Brands[0].Chain || page.Brands[0].Plan == nil {
		t.Fatalf("T's page after: budgets %d, least %d, %+v", page.Budgets, page.Least, page.Brands[0])
	}
	_, err = a.TgCharge(ctx)
	noErr(t, err)
	var told int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_tells WHERE merchant_id = $1`, c.mid).Scan(&told))
	if told != 0 {
		t.Fatalf("told of a plan that never shows: %d", told)
	}

	office, err := a.HQFeeStore(ctx, boss)
	noErr(t, err)
	hp, err := a.SaveHQTgPlan(ctx, c.boss, boss, office, yp, app.TgPlanInput{Active: true, DailyBudget: 5000, NearbyBid: 300})
	noErr(t, err)
	plan := hp.Brands[0].Plan
	if hp.Budgets != 5000 || hp.Least != 300 {
		t.Fatalf("the head office's page: budgets %d, least %d", hp.Budgets, hp.Least)
	}
	at := plan.BranchID
	other, brand := S, sMain
	if at == S {
		other, brand = T, tMain
	}
	tok := func() string {
		return a.TgTokenForTest(app.TgCardForTest{Plan: plan.ID, Merchant: c.mid, Branch: other, Brand: brand, Currency: "PHP", Slot: 2,
			Bid: 300, Floor: 100, Price: 201, Q: 110})
	}
	if r := tgClick(t, tok(), app.TgClickInput{}); !r.Charged {
		t.Fatalf("a click on the other outlet: %+v", r)
	}
	tamper(t, `UPDATE branches SET deleted_at = now() WHERE id = $1`, at)
	t.Cleanup(func() { tamper(t, `UPDATE branches SET deleted_at = NULL WHERE id = $1`, at) })
	if r := tgClick(t, tok(), app.TgClickInput{}); !r.Charged {
		t.Fatalf("a click on the other outlet once the plan's store closed: %+v", r)
	}
	walletClean(t)
}

// B-S106 (W74, W81; B50d-4): a click that comes in after its hour was
// booked goes on a journal more of the hour, and a merchant whose hour
// cannot be booked keeps nobody else's.
//
//	X, credit ₱100.00: clicks ₱2.01 and ₱1.50 in one hour, booked: tg_charge
//	  3.51 → 96.49; a click of ₱1.20 of the same hour ends after: a second
//	  journal, its key …:2, 1.20 → 95.29
//	Y, credit ₱100.00: a click of ₱1.00 in the hour, but its book is broken
//	  (the balance says ₱0.50): not booked, X's is all the same, the run says
//	  so; put right, booked the next time: 99.00
//	Z, a person with ₱200.00: ₱0.80 booked 199.20, a late ₱0.90 → 198.30
func TestBalanceSampleTgLateClick(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	x, y := tgShopAt(t, spot, 100, nil), tgShopAt(t, spot, 200, nil)
	for _, s := range []*tgShop{x, y} {
		s.fund(t, 10000)
		s.bid(t, 300, 10000)
	}
	hour := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Hour)
	toHour := func(s *tgShop) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE tg_clicks SET created_at = $2::timestamptz + interval '10 minutes' + id % 1000 * interval '1 millisecond'
			WHERE merchant_id = $1 AND journal_id IS NULL`, s.merchantID, hour)
		noErr(t, err)
	}
	tgClick(t, x.token(201, 300, 0), app.TgClickInput{})
	tgClick(t, x.token(150, 300, 0), app.TgClickInput{})
	toHour(x)
	_, err := a.TgCharge(ctx)
	noErr(t, err)
	x.tg(t, "B-S106 the hour", tgAccts{Balance: 9649, Paid: -10000, Spent: 351})
	tgClick(t, x.token(120, 300, 0), app.TgClickInput{})
	toHour(x)
	tgClick(t, y.token(100, 300, 0), app.TgClickInput{})
	toHour(y)
	tamper(t, `UPDATE wallet_accounts SET balance = 50 WHERE merchant_id = $1 AND kind = 'tg_balance'`, y.merchantID)
	t.Cleanup(func() {
		tamper(t, `UPDATE wallet_accounts SET balance = 10000 WHERE merchant_id = $1 AND kind = 'tg_balance' AND balance = 50`, y.merchantID)
	})
	n, err := a.TgCharge(ctx)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("merchant %d", y.merchantID)) || n < 1 {
		t.Fatalf("B-S106 Y cannot be booked: %d booked, %v", n, err)
	}
	x.tg(t, "B-S106 the late click", tgAccts{Balance: 9529, Paid: -10000, Spent: 471})
	tamper(t, `UPDATE wallet_accounts SET balance = 10000 WHERE merchant_id = $1 AND kind = 'tg_balance'`, y.merchantID)
	_, err = a.TgCharge(ctx)
	noErr(t, err)
	y.tg(t, "B-S106 Y put right", tgAccts{Balance: 9900, Paid: -10000, Spent: 100})
	base := fmt.Sprintf("tg_charge:%d:PHP:%s", x.merchantID, hour.Format("2006-01-02T15"))
	var keys []string
	for _, l := range tgJournals(t, x.merchantID) {
		if l.Kind == "tg_charge" {
			keys = append(keys, fmt.Sprintf("%s %d %d", l.Key, l.Balance, l.After))
		}
	}
	if want := []string{base + " -351 9649", base + ":2 -120 9529"}; !slices.Equal(keys, want) {
		t.Fatalf("B-S106 X's hour: %q, want %q", keys, want)
	}
	m := tgMarket(t)
	z := m.seller(t)
	tgcFunded(t, z, 20000)
	b, err := a.StartTgBoost(ctx, z, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: strconv.FormatInt(m.tgThing(t, z, "冰箱 "+word(""), 1), 10),
		Daily: 2000, Days: 3, Bid: 90})
	noErr(t, err)
	for _, price := range []int64{80, 90} {
		if r := tgClick(t, tgcToken(b, z, 90, price), app.TgClickInput{}); !r.Charged {
			t.Fatalf("B-S106 Z's click: %+v", r)
		}
		_, err := a.DB.Exec(ctx, `UPDATE tgc_clicks SET created_at = $2::timestamptz + interval '10 minutes' + id % 1000 * interval '1 millisecond'
			WHERE customer_id = $1 AND journal_id IS NULL`, z, hour)
		noErr(t, err)
		_, err = a.TgCharge(ctx)
		noErr(t, err)
	}
	tgc(t, "B-S106 Z", z, tgcAccts{Balance: 19830, Paid: -20000, Spent: 170})
	zb := fmt.Sprintf("tgc_charge:%d:PHP:%s", z, hour.Format("2006-01-02T15"))
	if l := tgcJournals(t, z); len(l) != 3 || l[1].Key != zb || l[1].After != 19920 || l[2].Key != zb+":2" || l[2].After != 19830 {
		t.Fatalf("B-S106 Z's hour: %+v", l)
	}
	// the ":2" is which journal of the hour it is, no top-up's number (review
	// 1184f67 B50a…-9); a top-up's line names its top-up
	page, err := a.MyTgc(ctx, z, "PHP", app.TgBefore{})
	noErr(t, err)
	board, err := a.AdminTgWallets(ctx, "", x.merchantID, "PHP", 0)
	noErr(t, err)
	for _, l := range page.Lines {
		if (l.Of != 0) != (l.Kind == "tgc_pay") {
			t.Fatalf("B-S106 Z's line %s is of %d", l.Kind, l.Of)
		}
	}
	for _, l := range board.Lines {
		if (l.Of != 0) != (l.Kind == "tg_pay") {
			t.Fatalf("B-S106 X's line %s is of %d", l.Kind, l.Of)
		}
	}
	if len(page.Lines) != 3 || len(board.Lines) != 3 {
		t.Fatalf("B-S106 %d and %d lines; three each", len(page.Lines), len(board.Lines))
	}
	walletClean(t)
	// a key of another hour is caught, with a number or without
	tamper(t, `UPDATE wallet_journals SET idem_key = replace(idem_key, $2, $3) WHERE idem_key = $1`, base+":2", hour.Format("T15"),
		hour.Add(-time.Hour).Format("T15"))
	caughtBy(t, "a second journal of another hour", "W74 tg_charge")
	tamper(t, `UPDATE wallet_journals SET idem_key = $2 WHERE idem_key = $1`,
		strings.Replace(base+":2", hour.Format("T15"), hour.Add(-time.Hour).Format("T15"), 1), base+":2")
	walletClean(t)
}

// B-S107 (W83; B50d-3, B50d-5, B50d-6): a top-up taken back while its
// account waits to be paid back to; and the 推广金 of an account closed since.
//
//	₱200.00 from …2468 (P1) and ₱300.00 from …1357 (P2) confirmed: 500.00
//	asked back ₱150.00, to P2's account; P2 is taken back: 200.00, and the
//	  request is turned down with why
//	asked again: ₱200.00, to P1's account (the last that stands); paid:
//	  0, out 200.00
//	the account is closed; the bank returns the payment, taken back: 200.00
//	  in the 推广金 of a closed account → asked back for them at once,
//	  ₱200.00 to P1's account; it cannot be turned down; 150.00 of it is
//	  sent: 50.00, asked back for them too; paid: 0
func TestBalanceSampleTgcPayerGone(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	me, _ := customer(t)
	acc := feePayAccount(t)
	at := time.Now().Add(-time.Hour)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	p1 := tgcSay(t, me, acc.ID, 20000, "A1B2")
	_, err := a.ConfirmTgcTopup(ctx, admin, p1.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	p2, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), app.TgcTopupInput{Amount: 30000, AccountID: acc.ID, PaidAt: &at, RefTail: "C3D4",
		Payer: "Maya 0918-777-1357", ProofID: tgcShot(t, me, nil)})
	noErr(t, err)
	_, err = a.ConfirmTgcTopup(ctx, admin, p2.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	f, err := a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP", Amount: 15000})
	noErr(t, err)
	if f.TopupID != p2.ID || f.PayerTail != "1357" {
		t.Fatalf("B-S107 asked back to: %+v", f)
	}
	_, err = a.RevokeTgcTopup(ctx, admin, p2.ID, "截图是假的，没有到账", uniq("v"))
	noErr(t, err)
	tgc(t, "B-S107 P2 taken back", me, tgcAccts{Balance: 20000, Paid: -20000})
	page, err := a.MyTgc(ctx, me, "PHP", app.TgBefore{})
	noErr(t, err)
	if len(page.Refunds.Refunds) != 1 || page.Refunds.Refunds[0].Status != "rejected" || !strings.Contains(page.Refunds.Refunds[0].DecideNote, "请重新申请") {
		t.Fatalf("B-S107 the request to a payer gone: %+v", page.Refunds.Refunds)
	}
	_, err = a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-1"}, uniq("p"))
	wantCode(t, err, "TG_REFUND_DECIDED")
	walletClean(t)

	f, err = a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
	noErr(t, err)
	if f.Amount != 20000 || f.TopupID != p1.ID || f.PayerTail != "2468" {
		t.Fatalf("B-S107 asked again: %+v; hand-worked 200.00 to …2468", f)
	}
	f, err = a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-2"}, uniq("p"))
	noErr(t, err)
	tgc(t, "B-S107 paid back", me, tgcAccts{Paid: -20000, Out: 20000})
	noErr(t, a.CloseAccount(ctx, me, "注销"))
	_, err = a.RevokeTgcRefund(ctx, admin, f.ID, "银行退回来了", uniq("v"))
	noErr(t, err)
	tgc(t, "B-S107 the bank returned it", me, tgcAccts{Balance: 20000, Paid: -20000})
	list, err := a.AdminTgcRefunds(ctx, "asked", me, 0)
	noErr(t, err)
	if len(list.Refunds) != 1 || list.Refunds[0].Amount != 20000 || list.Refunds[0].TopupID != p1.ID || !strings.Contains(list.Refunds[0].Note, "账号已注销") {
		t.Fatalf("B-S107 asked back for a closed account: %+v", list.Refunds)
	}
	walletClean(t)
	g := list.Refunds[0]
	_, err = a.RejectTgcRefund(ctx, admin, g.ID, "不想转")
	wantCode(t, err, "TGC_CLOSED")
	// ₱150.00 of it sent: the rest is asked back for them too
	_, err = a.PayTgcRefund(ctx, admin, g.ID, app.TgRefundPay{Amount: 15000, PaidOn: day, TransferRef: "GC-3", Note: "对方账户收款超限，分两次转"}, uniq("p"))
	noErr(t, err)
	tgc(t, "B-S107 150.00 of it sent", me, tgcAccts{Balance: 5000, Paid: -20000, Out: 15000})
	walletClean(t)
	list, err = a.AdminTgcRefunds(ctx, "asked", me, 0)
	noErr(t, err)
	if len(list.Refunds) != 1 || list.Refunds[0].Amount != 5000 || list.Refunds[0].TopupID != p1.ID {
		t.Fatalf("B-S107 the rest asked back: %+v", list.Refunds)
	}
	g = list.Refunds[0]
	_, err = a.PayTgcRefund(ctx, admin, g.ID, app.TgRefundPay{PaidOn: day, TransferRef: "GC-4"}, uniq("p"))
	noErr(t, err)
	tgc(t, "B-S107 at the end", me, tgcAccts{Paid: -20000, Out: 20000})
	want := []string{"tgc_pay 20000 20000", "tgc_pay 30000 50000", "tgc_pay_revoke -30000 20000", "tgc_refund -20000 0", "tgc_refund_revoke 20000 20000",
		"tgc_refund -15000 5000", "tgc_refund -5000 0"}
	var got []string
	for _, l := range tgcJournals(t, me) {
		got = append(got, fmt.Sprintf("%s %d %d", l.Kind, l.Balance, l.After))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("B-S107 the journals %q, want %q", got, want)
	}
	walletClean(t)

	// the checks: a request that waits for a payer taken back, and a closed
	// account that holds money nobody asked back
	tamper(t, `UPDATE tgc_refunds SET status = 'asked', paid = NULL, paid_on = NULL, transfer_ref = '', decided_at = NULL, decided_by = NULL, decide_note = '',
		topup_id = $2, payer_tail = '1357' WHERE id = $1`, g.ID, p2.ID)
	caughtBy(t, "a request to a payer taken back", fmt.Sprintf("W83 payment back %d (asked) goes to top-up %d's account, which was taken back before", g.ID, p2.ID))
	caughtBy(t, "a closed account's book", fmt.Sprintf("W83 the closed account %d's 推广金 (PHP) holds 0, 5000 of it asked back", me))
	tamper(t, `UPDATE tgc_refunds SET status = 'paid', paid = 5000, paid_on = $2::date, transfer_ref = 'GC-4', decided_at = now(), decided_by = $3,
		topup_id = $4, payer_tail = '2468' WHERE id = $1`, g.ID, day, admin.ID, p1.ID)
	walletClean(t)
}

// B-S108 (W65, W76, W83; B50d-2 and B50d-13): a photo of a transfer sent in
// with a wrong amount may be sent in again once that one was taken back or
// turned down; of one confirmed, or confirmed and taken back, never. And an
// amount that is likely a digit too many is looked at once more.
//
//	₱2,000.00 said, taken back; again with the same photo, ₱200.00: confirmed
//	  as ₱2,000.00 → asked once more (said 200.00, after 2,000.00); it was
//	  ₱200.00: 200.00
//	₱5,000.00 said, ₱5,100.00 arrived: over what was said → asked once more,
//	  sure: 200.00 + 5,100.00 = 5,300.00 (what arrived is booked, the most a
//	  top-up may be, ₱5,000.00, is what a person may say)
func TestBalanceSampleTgShotAgain(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	me, _ := customer(t)
	acc := feePayAccount(t)
	at := time.Now().Add(-time.Hour)
	pic := shotJPEG(t)
	in := app.TgcTopupInput{Amount: 200000, AccountID: acc.ID, PaidAt: &at, RefTail: "8173", Payer: "GCash 0917 555 2468", ProofID: tgcShot(t, me, pic)}
	p, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	noErr(t, err)
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	wantCode(t, err, "TG_SHOT_USED") // it waits: not twice
	_, err = a.WithdrawTgcTopup(ctx, me, p.ID)
	noErr(t, err)
	in.Amount = 20000
	p, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	noErr(t, err)
	_, err = a.WithdrawTgcTopup(ctx, me, p.ID)
	noErr(t, err)
	in.ProofID = tgcShot(t, me, pic) // the same picture uploaded again
	p, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	noErr(t, err)
	key := uniq("c")
	_, err = a.ConfirmTgcTopup(ctx, admin, p.ID, 200000, "到账 2000", false, key)
	wantCode(t, err, "TGC_CONFIRM_MORE")
	if d := detailsOf(err); d["said"] != int64(20000) || d["amount"] != int64(200000) || d["after"] != int64(200000) || d["max"] != int64(500000) ||
		d["cap"] != int64(2000000) {
		t.Fatalf("B-S108 looked at once more: %+v", d)
	}
	tgc(t, "B-S108 not booked yet", me, tgcAccts{})
	_, err = a.ConfirmTgcTopup(ctx, admin, p.ID, 0, "", false, key)
	noErr(t, err)
	tgc(t, "B-S108 200.00", me, tgcAccts{Balance: 20000, Paid: -20000})
	p2 := tgcSay(t, me, acc.ID, 500000, "9041")
	_, err = a.ConfirmTgcTopup(ctx, admin, p2.ID, 510000, "多转了 100", false, uniq("c"))
	wantCode(t, err, "TGC_CONFIRM_MORE")
	_, err = a.ConfirmTgcTopup(ctx, admin, p2.ID, 510000, "多转了 100", true, uniq("c"))
	noErr(t, err)
	tgc(t, "B-S108 5,300.00", me, tgcAccts{Balance: 530000, Paid: -530000})
	// confirmed and taken back: its photo stays used
	_, err = a.RevokeTgcTopup(ctx, admin, p.ID, "其实没到账", uniq("v"))
	noErr(t, err)
	tgc(t, "B-S108 the first taken back", me, tgcAccts{Balance: 510000, Paid: -510000})
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
	wantCode(t, err, "TG_SHOT_USED")

	// a merchant's, and a payment of its fees: the same
	s := plainFeeStore(t, nil)
	owner := hireOwner(t, s.store)
	photo := s.feeProof(t, owner)
	tin := app.TgTopupInput{Amount: 200000, AccountID: acc.ID, PaidAt: &at, RefTail: "A1B2", ProofID: photo}
	mp, err := a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), tin)
	noErr(t, err)
	_, err = a.RejectTgTopup(ctx, admin, mp.ID, "金额写错了，请按截图重新提交")
	noErr(t, err)
	tin.Amount = 20000
	mp, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), tin)
	noErr(t, err)
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("fp"), app.FeePayInput{Currency: "PHP", Amount: 20000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "A1B2", ProofID: photo})
	wantCode(t, err, "VALIDATION") // the photo waits with the top-up
	_, err = a.WithdrawTgTopup(ctx, owner, s.branchID, mp.ID)
	noErr(t, err)
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("fp"), app.FeePayInput{Currency: "PHP", Amount: 20000, AccountID: acc.ID, PaidAt: &at,
		RefTail: "A1B2", ProofID: photo})
	noErr(t, err)
	walletClean(t)
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), tin)
	wantCode(t, err, "TG_PROOF_USED")
	// two that count with one photo are still caught
	tamper(t, `UPDATE tg_topups SET status = 'submitted', decided_at = NULL WHERE id = $1`, mp.ID)
	caughtBy(t, "a photo of a top-up and a fee payment", "W76")
	tamper(t, `UPDATE tg_topups SET status = 'withdrawn', decided_at = now() WHERE id = $1`, mp.ID)
	walletClean(t)
}

// An appeal another administrator turned down meanwhile moves nothing when
// it is let through from a page not refreshed (TG38; B50d-7, F25a-18); the
// platform may still give the click back by its own hand.
func TestR13TgcAppealDecidedOnce(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	thing := m.tgThing(t, amy, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, amy, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: strconv.FormatInt(thing, 10), Daily: 2000, Days: 3, Bid: 80})
	noErr(t, err)
	if r := tgClick(t, tgcToken(b, amy, 80, 80), app.TgClickInput{}); !r.Charged {
		t.Fatalf("a click: %+v", r)
	}
	tgcBookHour(t, amy)
	tgc(t, "booked", amy, tgcAccts{Balance: 19920, Paid: -20000, Spent: 80})
	clicks, err := a.MyTgcClicks(ctx, amy, b.ID, 0)
	noErr(t, err)
	click := clicks.Clicks[0].ID
	_, err = a.AppealTgcClick(ctx, amy, click, "不是真的顾客")
	noErr(t, err)
	var appeal int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tgc_appeals WHERE click_id = $1`, click).Scan(&appeal))
	_, err = a.DecideTgcAppeal(ctx, admin, appeal, false, "查过了，是真的顾客", uniq("d"))
	noErr(t, err)
	_, err = a.DecideTgcAppeal(ctx, admin, appeal, true, "", uniq("d"))
	wantCode(t, err, "TG_APPEAL_DECIDED")
	tgc(t, "turned down, then let through", amy, tgcAccts{Balance: 19920, Paid: -20000, Spent: 80})
	_, err = a.BackTgcClick(ctx, admin, click, "平台自己查出来是刷的", uniq("b"))
	noErr(t, err)
	tgc(t, "given back by the platform's hand", amy, tgcAccts{Balance: 20000, Paid: -20000})
	walletClean(t)
}

// 推一推 begun again with the same key: the same request finds the first,
// another amount is refused, not taken for it (F25b-9).
func TestR13TgBoostSameKey(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	ref := strconv.FormatInt(m.tgThing(t, amy, "冰箱 "+word(""), 1), 10)
	key := uniq("b")
	in := app.TgBoostInput{TargetKind: "market", Ref: ref, Daily: 10000, Days: 7, Bid: 80}
	b, err := a.StartTgBoost(ctx, amy, key, in)
	noErr(t, err)
	same, err := a.StartTgBoost(ctx, amy, key, in)
	noErr(t, err)
	if same.ID != b.ID {
		t.Fatalf("the same request again: %d, %d", same.ID, b.ID)
	}
	in.Daily, in.Days = 2000, 1
	_, err = a.StartTgBoost(ctx, amy, key, in)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.StartTgBoost(ctx, amy, uniq("b"), in)
	wantCode(t, err, "TG_BOOST_ON")
	// what is too low says of which currency (F25b-15)
	in.Ref, in.Daily = strconv.FormatInt(m.tgThing(t, amy, "风扇 "+word(""), 2), 10), 1999
	_, err = a.StartTgBoost(ctx, amy, uniq("b"), in)
	wantCode(t, err, "TG_DAILY_LOW")
	if d := detailsOf(err); d["currency"] != "PHP" || d["least"] != int64(2000) {
		t.Fatalf("the least a day: %+v", d)
	}
}

// A floor lowered and raised again is raised (TG28; B50a-10): what is in
// force when it begins is what it is held against, by the database's clock.
func TestR13TgFloorLoweredFirst(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	_, err := a.DB.Exec(ctx, `INSERT INTO tg_countries (country_code, enabled) VALUES ('KH', true) ON CONFLICT DO NOTHING`)
	noErr(t, err)
	clean := func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_floors WHERE country_code = 'KH'`)
	}
	clean()
	t.Cleanup(clean)
	set := func(floor int64, at *time.Time) error {
		_, err := a.SetTgFloor(ctx, admin, app.TgFloorInput{CountryCode: "KH", Kind: "nearby", Floor: floor, MinDaily: 5000, StartsAt: at})
		return err
	}
	in := func(d time.Duration) *time.Time { x := time.Now().Add(d); return &x }
	noErr(t, set(100, nil))
	noErr(t, set(50, in(24*time.Hour)))                      // lower from tomorrow: at once is fine
	wantCode(t, set(100, in(48*time.Hour)), "FLOOR_NOTICE")  // back up the day after: a raise, 7 days
	noErr(t, set(100, in(8*24*time.Hour)))                   // with its notice
	noErr(t, set(80, in(9*24*time.Hour)))                    // lower than what is in force then
	wantCode(t, set(90, in(6*24*time.Hour)), "FLOOR_NOTICE") // above the 50 of that day
	noErr(t, set(100, in(8*24*time.Hour+time.Hour)))         // no higher than the 100 of that day
	setup, err := a.AdminTgSetup(ctx)
	noErr(t, err)
	for _, c := range setup.Countries {
		if c.CountryCode == "KH" && (len(c.Floors) != 1 || c.Floors[0].Floor != 100 || len(c.Coming) != 4) {
			t.Fatalf("the floors in force and coming: %+v %+v", c.Floors, c.Coming)
		}
	}
}

// The merchant balance (W71): moved to the 推广金 only in a currency the
// merchant keeps money in (B45-1), one the countries' table does not have
// comes out like any (B45-2), a payout is dated by Manila's day (B45-5),
// and one transfer is one payout by the database and by the check (B45-6).
func TestR13MerchantBalanceOut(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s.couponPickup(t)
	manila, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	day := func(d int) string { return time.Now().In(manila).AddDate(0, 0, d).Format("2006-01-02") }
	out := func(mod func(*app.MBWithdrawInput)) (*app.MerchantWithdrawal, error) {
		in := app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1000, PaidOn: day(0), TransferRef: "BDO-1"}
		mod(&in)
		return a.WithdrawMerchantBalance(ctx, admin, s.merchantID, in, uniq("m"))
	}
	_, err = out(func(in *app.MBWithdrawInput) { in.PaidOn = day(1) })
	wantCode(t, err, "MB_PAID_ON")
	first, err := out(func(in *app.MBWithdrawInput) {})
	noErr(t, err)
	_, err = out(func(in *app.MBWithdrawInput) { in.TransferRef = " bdo-1 " })
	wantCode(t, err, "MB_REF_USED")
	_, err = out(func(in *app.MBWithdrawInput) { in.Currency = "php1" })
	wantCode(t, err, "VALIDATION")
	_, err = out(func(in *app.MBWithdrawInput) { in.Currency = "XAU" })
	wantCode(t, err, "MB_SHORT") // asked, not refused by its name
	_, err = out(func(in *app.MBWithdrawInput) {
		in.Currency, in.Kind, in.Note = "SGD", app.MBToTg, "用于充值推广金"
	})
	wantCode(t, err, "VALIDATION")
	var other int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_accounts WHERE merchant_id = $1 AND currency <> 'PHP'`, s.merchantID).Scan(&other))
	if other != 0 {
		t.Fatalf("%d accounts in another currency", other)
	}
	second, err := out(func(in *app.MBWithdrawInput) { in.TransferRef = "BDO-2" })
	noErr(t, err)
	s.balance(t, "50.00 − 10.00 − 10.00", mbAccts{Balance: 3000, Coupon: -5000, Paid: 2000})
	walletClean(t)
	// the database holds one transfer to one payout; the check says so were it gone
	if _, err := a.DB.Exec(ctx, `UPDATE merchant_withdrawals SET transfer_ref = 'bdo-1 ' WHERE id = $1`, second.ID); err == nil {
		t.Fatal("two payouts of one transfer")
	}
	_, err = a.DB.Exec(ctx, `DROP INDEX merchant_withdrawals_ref_once`)
	noErr(t, err)
	tamper(t, `UPDATE merchant_withdrawals SET transfer_ref = 'bdo-1' WHERE id = $1`, second.ID)
	caughtBy(t, "two payouts of one transfer", fmt.Sprintf("W71 merchant %d's payouts {%d,%d} (PHP) are of one transfer, BDO-1", s.merchantID, first.ID, second.ID))
	tamper(t, `UPDATE merchant_withdrawals SET transfer_ref = 'BDO-2' WHERE id = $1`, second.ID)
	_, err = a.DB.Exec(ctx, `CREATE UNIQUE INDEX merchant_withdrawals_ref_once ON merchant_withdrawals (merchant_id, currency, upper(btrim(transfer_ref)))
		WHERE kind = 'payout' AND status = 'done' AND NOT carried AND transfer_ref <> ''`)
	noErr(t, err)
	walletClean(t)
}

// A merchant's 推广金 never goes below 0 in the database itself (W73, M3-11).
func TestR13TgBalanceNotNegative(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	_, err := a.RecordTgReceipt(ctx, adminActor(t), s.merchantID, app.TgReceiptInput{Currency: "PHP", Amount: 1000, Method: "现金", Note: "业务员当面收"}, uniq("r"))
	noErr(t, err)
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
	noErr(t, err)
	_, err = tx.Exec(ctx, `UPDATE wallet_accounts SET balance = -1 WHERE merchant_id = $1 AND kind = 'tg_balance'`, s.merchantID)
	if err == nil || !strings.Contains(err.Error(), "wallet_accounts_not_negative") {
		t.Fatalf("a 推广金 of -0.01: %v", err)
	}
}

// 附近 for a reader outside the city's circle (TG86; B50c-9): R is by how
// far the thing is from them, 0.90, not by how far from the middle of the
// circle, which the card says.
func TestR13TgNearFromTheReader(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	plaza := plazaOf(t, m.s)
	filler := m.seller(t)
	for k := 1; k <= 5; k++ {
		m.tgThing(t, filler, word("旧家电 "), k)
	}
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	fridge := m.tgThing(t, amy, "冰箱 "+word(""), 6)
	_, err := a.StartTgBoost(ctx, amy, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: strconv.FormatInt(fridge, 10), Daily: 2000, Days: 3, Bid: 80})
	noErr(t, err)
	rOf := func(at app.LatLng) int {
		t.Helper()
		page, err := a.Listings(ctx, app.ListingQuery{PlazaID: plaza, At: &at, Ads: true})
		noErr(t, err)
		for _, l := range page.Listings {
			if l.Ad != nil {
				_, _, _, _, _, _, r, _, _, ok := a.TgCardOf(l.Ad.Token)
				if !ok || l.ID != fridge {
					t.Fatalf("the ad: %d %v", l.ID, ok)
				}
				return r
			}
		}
		t.Fatalf("no ad for a reader at %v among %d things", at, len(page.Listings))
		return 0
	}
	in, out := rOf(app.LatLng{m.p.lat, m.p.lng}), rOf(app.LatLng{m.p.lat + 3, m.p.lng}) // 330 km north
	if in < 100 || out != 90 {
		t.Fatalf("R in the middle %d, 330 km away %d; want 100 or more, and 90", in, out)
	}
}

// The papers of a home looked at within 180 days count as its license does
// (TG84; B50c-3): 20 of the 100.
func TestR13TgHomePapersCount(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.NewHeld = 0, 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	dee := h.lister(t)
	saved := h.listHome(t, dee, h.homeIn(t, dee))
	id, _, _ := houseRow(t, saved.Code)
	score := func() (int, bool) {
		t.Helper()
		o, err := a.TgBoostOfferOf(ctx, dee, "house", saved.Code)
		noErr(t, err)
		return o.Target.Complete.Score, slices.ContainsFunc(o.Target.Complete.Missing, func(x app.TgMiss) bool { return x.Item == "license" })
	}
	was, lacks := score()
	if !lacks {
		t.Fatalf("no papers yet: %d", was)
	}
	_, err := a.DB.Exec(ctx, `UPDATE house_listings SET papers_ok_at = now() - interval '179 days' WHERE id = $1`, id)
	noErr(t, err)
	if now, lacks := score(); lacks || now <= was {
		t.Fatalf("its papers looked at 179 days ago: %d (before %d), lacks %v", now, was, lacks)
	}
	_, err = a.DB.Exec(ctx, `UPDATE house_listings SET papers_ok_at = now() - interval '181 days' WHERE id = $1`, id)
	noErr(t, err)
	if now, lacks := score(); !lacks || now != was {
		t.Fatalf("181 days ago: %d, want %d again", now, was)
	}
}

// detailsOf is what an error says more.
func detailsOf(err error) map[string]any {
	var e *app.Error
	if !errors.As(err, &e) {
		return nil
	}
	d, _ := e.Details.(map[string]any)
	return d
}
