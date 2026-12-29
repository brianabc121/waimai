package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), batch 8: the platform's
// fee and the merchants' balances with it, told right and in time. No amount
// is worked out anew here; every one is checked against the books as it was.

// malaysia moves the store to Malaysia, whose limit no other test needs, and
// sets that limit; it stops nobody again once the test is over.
func (s *feeStore) malaysia(t *testing.T) (limit func(amount int64, days int, small int64)) {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: 3.139, Lng: 101.6869, Address: "Kuala Lumpur",
		Region: &app.Region{CountryCode: "MY", Country: "Malaysia"}})
	noErr(t, err)
	limit = func(amount int64, days int, small int64) {
		t.Helper()
		_, err := a.SaveFeeLimit(ctx, adminActor(t), "MYR", app.FeeLimitInput{Limit: amount, Warn1: 70, Warn2: 90, OverdueDays: days, Small: small})
		noErr(t, err)
	}
	limit(100000000, 0, 0)
	t.Cleanup(func() { limit(100000000, 0, 0) })
	return limit
}

// B44-1: a wider limit of the merchant's own that ran out is the limit going
// down: told, and three days to pay, whether the watch sees it or a fee does.
func TestReviewR12B8OwnLimitRunsOut(t *testing.T) {
	for _, by := range []string{"watch", "order"} {
		s := plainFeeStore(t, nil)
		ctx, a := context.Background(), testApp
		notes := feeTexts(t)
		limit := s.malaysia(t)
		limit(3000, 0, 0)
		until := time.Now().Add(time.Hour)
		_, err := a.SaveFeeOwnLimit(ctx, adminActor(t), s.merchantID, app.FeeOwnLimitInput{Currency: "MYR", Limit: 5000, Until: &until, Note: "旺季"})
		noErr(t, err)
		s.pickup(t, false, 78000) // 39.00 of 50.00
		if st := s.feeState(t); st.Locked {
			t.Fatalf("%s: 39.00 owed of 50.00: %+v", by, st)
		}
		// an hour passes
		tamper(t, `UPDATE fee_merchant_limits SET until = now() - interval '1 minute' WHERE merchant_id = $1`, s.merchantID)
		if by == "watch" {
			_, err = a.FeeWatchMerchant(ctx, s.merchantID, time.Time{})
			noErr(t, err)
		} else {
			s.pickup(t, false, 10000)
		}
		st := s.feeState(t)
		if st.Locked || len(st.Books) != 1 || st.Books[0].GraceUntil == nil || st.Books[0].Limit != 3000 {
			t.Fatalf("%s: the own limit is over: %+v; want not stopped, three days given", by, st)
		}
		if d := time.Until(*st.Books[0].GraceUntil); d < 71*time.Hour || d > 73*time.Hour {
			t.Fatalf("%s: the days given: %s", by, d)
		}
		if ev := feeEvents(t, s.merchantID); !slices.Contains(ev, "limit_down:own_ended") {
			t.Fatalf("%s: what happened: %v", by, ev)
		}
		feeNotesSent(t)
		if n := notes[s.branchID]; !slices.ContainsFunc(n, func(x string) bool {
			return strings.Contains(x, "给你单独放宽的欠费上限到期了，现在的上限是 RM30") && !strings.Contains(x, "平台把欠费上限调到")
		}) {
			t.Fatalf("%s: the note: %q", by, n)
		}
		// once: the next look says nothing more, and after the three days it is stopped
		if n, err := a.FeeWatchMerchant(ctx, s.merchantID, time.Time{}); err != nil || n != 0 {
			t.Fatalf("%s: looked at again: %d %v", by, n, err)
		}
		if _, err := a.FeeWatchMerchant(ctx, s.merchantID, time.Now().Add(73*time.Hour)); err != nil || !s.feeState(t).Locked {
			t.Fatalf("%s: after the three days: %v %+v", by, err, s.feeState(t))
		}
	}
	walletClean(t)
}

// Over the wider limit as well, there is no more time: it is stopped as it
// would have been.
func TestReviewR12B8OverTheOwnLimitToo(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	limit := s.malaysia(t)
	limit(3000, 0, 0)
	until := time.Now().Add(time.Hour)
	_, err := a.SaveFeeOwnLimit(ctx, adminActor(t), s.merchantID, app.FeeOwnLimitInput{Currency: "MYR", Limit: 3500, Until: &until, Note: "旺季"})
	noErr(t, err)
	tamper(t, `UPDATE fee_book_states SET seen_limit = 3500 WHERE merchant_id = $1`, s.merchantID)
	s.pickup(t, false, 78000) // 39.00, over 35.00 and 30.00
	if st := s.feeState(t); !st.Locked {
		t.Fatalf("over its own limit: %+v", st)
	}
}

// B44-2: ending a merchant's own low rate tells the merchant what counts
// then; the terms are the ones that will count, not "the general rate".
func TestReviewR12B8OwnRateCalledOffIsTold(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	notes := feeTexts(t)
	_, err := s.feeRate(t, bps(100), nil, nil)
	noErr(t, err)
	_, err = a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	clear(notes)
	_, err = s.feeRate(t, nil, inDays(8), nil)
	noErr(t, err)
	told, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	again, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	n := notes[s.branchID]
	if told != 1 || again != 0 || len(n) != 1 || !strings.Contains(n[0], "5%") || !strings.Contains(n[0], "商城单") {
		t.Fatalf("from 1%% back to 5%%: told %d, then %d: %q", told, again, n)
	}
}

// B44-13: a rate of the merchant's own for a while is told of again before
// it runs out into a higher one, 7 days before; into a lower one, nothing.
func TestReviewR12B8OfferRunsOutIsTold(t *testing.T) {
	s, cheaper := plainFeeStore(t, nil), plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	notes := feeTexts(t)
	ended := time.Now().Add(90 * 24 * time.Hour)
	_, err := s.feeRate(t, bps(0), nil, &ended)
	noErr(t, err)
	_, err = cheaper.feeRate(t, bps(900), inDays(8), inDays(98))
	noErr(t, err)
	_, err = a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	if n := notes[s.branchID]; len(n) != 0 {
		t.Fatalf("three months ahead: %q", n)
	}
	clear(notes)
	// 84 days pass
	tamper(t, `UPDATE fee_rates SET starts_at = starts_at - interval '92 days', ends_at = ends_at - interval '84 days'
		WHERE merchant_id = $1`, s.merchantID)
	tamper(t, `UPDATE fee_rates SET starts_at = starts_at - interval '100 days', ends_at = ends_at - interval '92 days'
		WHERE merchant_id = $1`, cheaper.merchantID)
	told, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	again, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	n := notes[s.branchID]
	if told != 1 || again != 0 || len(n) != 1 || !strings.Contains(n[0], "5%") {
		t.Fatalf("from 0%% to 5%% in 6 days: told %d, then %d: %q", told, again, n)
	}
	if x := notes[cheaper.branchID]; len(x) != 0 {
		t.Fatalf("from 9%% down to 5%%: %q", x)
	}
}

// B44-7: a payment confirmed, taken back or written down is told of once,
// however often it is asked with the same key.
func TestReviewR12B8PaymentToldOnce(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	notes := feeTexts(t)
	owner, admin := hireOwner(t, s.store), adminActor(t)
	s.pickup(t, false, 78000) // 39.00
	p := s.say(t, owner, feePayAccount(t).ID, 3900)
	ok, back, in := uniq("ok"), uniq("back"), uniq("in")
	want := func(step string, n int, has string) {
		t.Helper()
		feeNotesSent(t)
		if x := notes[s.branchID]; len(x) != n || !strings.Contains(x[n-1], has) {
			t.Fatalf("%s: %d notes, want %d, the last with %q: %q", step, len(x), n, has, x)
		}
	}
	for range 2 {
		_, err := a.ConfirmFeePayment(ctx, admin, p.ID, 0, "", ok)
		noErr(t, err)
	}
	want("confirmed twice with one key", 1, "₱39")
	for range 2 {
		_, err := a.RevokeFeePayment(ctx, admin, p.ID, "没到账", back)
		noErr(t, err)
	}
	want("taken back twice with one key", 2, "没到账")
	// the answer to the confirmation comes again after it was taken back
	_, err := a.ConfirmFeePayment(ctx, admin, p.ID, 0, "", ok)
	noErr(t, err)
	want("the confirmation asked again", 2, "没到账")
	for range 2 {
		_, err := a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 3900, Method: "GCash", Note: "当面收"}, in)
		noErr(t, err)
	}
	want("written down twice with one key", 3, "₱39")
	s.book(t, "paid once", feeAccts{Due: 0, Charged: -3900, Received: 3900})
	walletClean(t)
}

// B44-9: a pass ended by hand just after its time came is told of like one
// the watch ends: whoever listens hears the merchant is stopped.
func TestReviewR12B8PassEndedAfterItsTime(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	hireOwner(t, s.store)
	moneyKey(t, s.branchID, 100) // somebody listens
	s.ownFeeLimit(t, 3000)
	s.pickup(t, false, 65000) // 32.50 of 30.00
	_, err := a.SetFeePass(ctx, admin, s.merchantID, app.FeePassInput{Until: time.Now().Add(time.Hour), Note: "今天内付"})
	noErr(t, err)
	tamper(t, `UPDATE merchants SET fee_pass_until = now() - interval '3 minutes' WHERE id = $1`, s.merchantID)
	_, err = a.EndFeePass(ctx, admin, s.merchantID)
	noErr(t, err)
	var types []string
	rows, err := a.DB.Query(ctx, `SELECT type FROM open_events WHERE branch_id = $1 AND type LIKE 'merchant.fee_%' ORDER BY id`, s.branchID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var x string
		noErr(t, rows.Scan(&x))
		types = append(types, x)
	}
	noErr(t, rows.Err())
	if want := []string{"merchant.fee_locked", "merchant.fee_unlocked", "merchant.fee_locked"}; !slices.Equal(types, want) {
		t.Fatalf("told whoever listens %v, want %v", types, want)
	}
}

// B44-10: a merchant whose book cannot be looked at keeps none of the
// others from it.
func TestReviewR12B8WatchGoesOnPastOne(t *testing.T) {
	bad, s := plainFeeStore(t, nil), plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	for _, x := range []*feeStore{bad, s} {
		x.ownFeeLimit(t, 3000)
		x.pickup(t, false, 65000)
		_, err := a.SetFeePass(ctx, admin, x.merchantID, app.FeePassInput{Until: time.Now().Add(time.Hour), Note: "今天内付"})
		noErr(t, err)
		tamper(t, `UPDATE merchants SET fee_pass_until = now() - interval '3 minutes' WHERE id = $1`, x.merchantID)
	}
	// the first one's events cannot be written
	tamper(t, `CREATE FUNCTION zz_b8_no() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN
		IF NEW.merchant_id = `+itoa(bad.merchantID)+` THEN RAISE EXCEPTION 'no'; END IF; RETURN NEW; END $f$`)
	tamper(t, `CREATE TRIGGER zz_b8_no BEFORE INSERT ON fee_events FOR EACH ROW EXECUTE FUNCTION zz_b8_no()`)
	t.Cleanup(func() {
		tamper(t, `DROP TRIGGER zz_b8_no ON fee_events`)
		tamper(t, `DROP FUNCTION zz_b8_no()`)
	})
	if _, err := a.FeeWatch(ctx); err == nil || !strings.Contains(err.Error(), "merchant "+itoa(bad.merchantID)) {
		t.Fatalf("the watch says nothing of the one that failed: %v", err)
	}
	if ev := feeEvents(t, s.merchantID); !slices.Contains(ev, "pass_end") {
		t.Fatalf("the merchant after it was not looked at: %v", ev)
	}
}

// B44-11: the worker is stopped while the platform is being told: it is told
// in the next round, of the stop and of the payment.
func TestReviewR12B8AlertNotLostWhenStopped(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := plainFeeStore(t, nil)
	owner := hireOwner(t, s.store)
	s.ownFeeLimit(t, 3000)
	s.pickup(t, false, 65000)
	s.say(t, owner, feePayAccount(t).ID, 3250)
	during, stop := context.WithCancel(ctx)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		stop()
		<-r.Context().Done()
	}))
	defer hook.Close()
	t.Setenv("WALLET_ALERT_WEBHOOK", hook.URL)
	_, _ = a.FeeTellPlatform(during)
	var events, payments int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM fee_events WHERE merchant_id = $1 AND kind = 'locked' AND told_at IS NULL),
		(SELECT count(*) FROM fee_payments WHERE merchant_id = $1 AND told_at IS NULL)`, s.merchantID).Scan(&events, &payments))
	if events != 1 || payments != 1 {
		t.Fatalf("stopped while telling: %d stops and %d payments wait to be told, want 1 and 1", events, payments)
	}
}

// B44-14: the page shows the first change that is one for this merchant, a
// cap gone too.
func TestReviewR12B8NextRateShown(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	mall := func() app.FeeRateNow {
		t.Helper()
		sm, err := a.FeeSummary(ctx, s.branchID)
		noErr(t, err)
		for _, r := range sm.Rates {
			if r.Kind == "goods" && r.Source == "mall" {
				return r
			}
		}
		t.Fatal("no rate")
		return app.FeeRateNow{}
	}
	_, err := s.feeRate(t, bps(300), nil, nil)
	noErr(t, err)
	// a rate of the country's in 8 days changes nothing for a merchant with
	// its own; its own goes to 6% in 10 days
	bp := 700
	out, err := a.SaveFeeRate(ctx, admin, uniq("rate"), app.FeeRateInput{Scope: "country", Country: "PH", Kinds: []string{"goods"}, Source: "mall",
		RateBP: &bp, StartsAt: inDays(8)})
	noErr(t, err)
	t.Cleanup(func() { noErr(t, a.CancelFeeRate(ctx, admin, out[0].ID)) })
	_, err = s.feeRate(t, bps(600), inDays(10), nil)
	noErr(t, err)
	r := mall()
	if r.RateBP != 300 || r.NextBP == nil || *r.NextBP != 600 || r.NextFrom == nil || time.Until(*r.NextFrom) < 9*24*time.Hour {
		t.Fatalf("3%% now, 6%% in ten days: %+v", r)
	}

	// 3% of at most 20.00, and at most 50.00 in ten days
	o := plainFeeStore(t, nil)
	s = o
	three := 300
	in := app.FeeRateInput{Scope: "merchant", MerchantID: o.merchantID, Kinds: []string{"goods"}, Source: "mall", RateBP: &three, Cap: 2000, CapCurrency: "PHP"}
	_, err = a.SaveFeeRate(ctx, admin, uniq("rate"), in)
	noErr(t, err)
	in.Cap, in.StartsAt = 5000, inDays(10)
	_, err = a.SaveFeeRate(ctx, admin, uniq("rate"), in)
	noErr(t, err)
	r = mall()
	if r.Cap != 2000 || r.NextBP == nil || *r.NextBP != 300 || r.NextCap != 5000 {
		t.Fatalf("at most 20.00 now, 50.00 in ten days: %+v", r)
	}
}

// B44-17: where a fee may stand only a few days, the reminders wait their
// turn: half of the days and a quarter before the end.
func TestReviewR12B8RemindersOfAShortTime(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	limit := s.malaysia(t)
	limit(100000000, 5, 1000)
	s.pickup(t, false, 78000)
	look := func(days float64) []string {
		t.Helper()
		_, err := a.FeeWatchMerchant(ctx, s.merchantID, *inDays(days))
		noErr(t, err)
		return feeEvents(t, s.merchantID)
	}
	if ev := look(0.01); len(ev) != 0 {
		t.Fatalf("booked a moment ago, five days to stand: %v", ev)
	}
	if ev := look(2.5); len(ev) != 0 {
		t.Fatalf("three days left: %v", ev)
	}
	if ev := look(3.5); !slices.Equal(ev, []string{"late1"}) {
		t.Fatalf("two days left: %v", ev)
	}
	if ev := look(4.5); !slices.Equal(ev, []string{"late1", "late2"}) {
		t.Fatalf("one day left: %v", ev)
	}
	limit(100000000, 0, 0)
}

// B45-4: what was taken out of the balance and put back is told once, with
// the change, also when it is asked again with the same key.
// B45-5, B45-6: a day that cannot be and a currency that is none are said.
// B45-8: what is past the first hundred is there, on both pages.
// B45-9: the merchants who owe the platform are first.
func TestReviewR12B8MerchantBalanceTold(t *testing.T) {
	s, owing := plainFeeStore(t, nil), plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	var notes []string
	a.SendTap = func(from, to, kind, text, ex string, send func() error) error {
		if to == "s_"+itoa(s.branchID) {
			notes = append(notes, text)
		}
		return send()
	}
	t.Cleanup(func() { a.SendTap = nil })
	o := s.couponPickup(t) // 50.00 of the platform's coupon
	feeNotesSent(t)
	notes = nil
	today := time.Now().UTC()
	take := func(in app.MBWithdrawInput, key string) (*app.MerchantWithdrawal, error) {
		return a.WithdrawMerchantBalance(ctx, admin, s.merchantID, in, key)
	}
	in := app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1000, PaidOn: today.Format("2006-01-02"), TransferRef: uniq("BDO")}
	for _, day := range []string{today.AddDate(0, 0, 2).Format("2006-01-02"), today.AddDate(36, 0, 0).Format("2006-01-02"),
		today.AddDate(0, 0, -100).Format("2006-01-02"), "0000-01-01"} {
		bad := in
		bad.PaidOn = day
		_, err := take(bad, uniq("k"))
		wantCode(t, err, "MB_PAID_ON")
	}
	// three letters are asked of the books, which hold nothing of XXX: a store
	// may keep a currency the countries' table does not have (review bea0966
	// B45-2)
	for cur, code := range map[string]string{"": "VALIDATION", "PESO": "VALIDATION", "XXX": "MB_SHORT"} {
		bad := in
		bad.Currency = cur
		_, err := take(bad, uniq("k"))
		wantCode(t, err, code)
	}
	key := uniq("k")
	var w *app.MerchantWithdrawal
	for range 2 {
		x, err := take(in, key)
		noErr(t, err)
		w = x
	}
	feeNotesSent(t)
	if len(notes) != 1 || !strings.Contains(notes[0], "₱10") {
		t.Fatalf("taken out twice with one key: %q", notes)
	}
	back := uniq("back")
	for range 2 {
		_, err := a.RevokeMerchantWithdrawal(ctx, admin, w.ID, "记错了", back)
		noErr(t, err)
	}
	feeNotesSent(t)
	if len(notes) != 2 || !strings.Contains(notes[1], "记错了") {
		t.Fatalf("put back twice with one key: %q", notes)
	}
	// 105 more of 0.10 each
	var ids []int64
	for range 105 {
		in.Amount, in.TransferRef = 10, uniq("BDO")
		x, err := take(in, uniq("k"))
		noErr(t, err)
		ids = append(ids, x.ID)
	}
	board, err := a.AdminMerchantBalances(ctx, "", s.merchantID, 0)
	noErr(t, err)
	if len(board.Withdrawals) != 100 || !board.More {
		t.Fatalf("the platform's first page: %d, more %v", len(board.Withdrawals), board.More)
	}
	next, err := a.AdminMerchantBalances(ctx, "", s.merchantID, board.Withdrawals[99].ID)
	noErr(t, err)
	if len(next.Withdrawals) != 6 || next.More || next.Withdrawals[5].ID != w.ID || next.Withdrawals[4].ID != ids[0] {
		t.Fatalf("the platform's second page: %d, more %v", len(next.Withdrawals), next.More)
	}
	sum, err := a.BillSummary(ctx, s.branchID, nil, today.Format("2006-01-02"), today.Format("2006-01-02"))
	noErr(t, err)
	if len(sum.Withdrawals) != 100 || !sum.WithdrawalsMore {
		t.Fatalf("the store's page: %d, more %v", len(sum.Withdrawals), sum.WithdrawalsMore)
	}
	rest, more, err := a.StoreWithdrawals(ctx, s.branchID, sum.Withdrawals[99].ID)
	noErr(t, err)
	if len(rest) != 6 || more || rest[0].By != "" {
		t.Fatalf("the store's second page: %d, more %v", len(rest), more)
	}
	checked(t, "105 transfers", o.ID)

	// paid out, then the order is given back: the merchant owes 50.00
	oo := owing.couponPickup(t)
	in.Amount, in.TransferRef = 5000, uniq("BDO")
	_, err = a.WithdrawMerchantBalance(ctx, admin, owing.merchantID, in, uniq("k"))
	noErr(t, err)
	owing.giveBack(t, oo, false, [2]int64{oo.Items[0].ID, 1})
	board, err = a.AdminMerchantBalances(ctx, "", 0, 0)
	noErr(t, err)
	if len(board.Balances) < 2 || board.Balances[0].Balance >= 0 {
		t.Fatalf("the first of the balances is %+v; want one below 0", board.Balances[0])
	}
	walletClean(t)
}

// B44-18: the push of a book that works again while another is still stopped
// says why it does: a higher limit is not a payment.
func TestReviewR12B8ShortTextOfAHigherLimit(t *testing.T) {
	_, _, short := app.FeeEventText("unlocked", "limit_up", "PHP", 1)
	if strings.Contains(short, "付清") || strings.Contains(short, "paid off") || !strings.Contains(short, "PHP") {
		t.Fatalf("the platform raised the limit: %q", short)
	}
	if _, _, short = app.FeeEventText("unlocked", "paid", "PHP", 1); !strings.Contains(short, "PHP") {
		t.Fatalf("paid: %q", short)
	}
}

// F18-13: one of the two days alone is a filter too, from it on or up to it;
// F18-24: and the bar knows whose clock "until" is by.
func TestReviewR12B8FeeLinesOfOneDayAlone(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	s.pickup(t, false, 10000)
	loc, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	day := func(n int) string { return time.Now().In(loc).AddDate(0, 0, n).Format("2006-01-02") }
	for _, c := range []struct {
		from, to string
		want     int
	}{
		{"", "", 1}, {day(0), "", 1}, {day(-500), "", 1}, {day(1), "", 0}, {"", day(0), 1}, {"", day(1), 1}, {"", day(-1), 0},
		{day(-1), day(0), 1}, {day(-3), day(-1), 0},
	} {
		f := app.FeeLineFilter{From: c.from, To: c.to}
		l, err := a.FeeLines(ctx, s.branchID, f)
		noErr(t, err)
		f.MerchantID = s.merchantID
		all, err := a.AdminFeeLines(ctx, f)
		noErr(t, err)
		if len(l.Lines) != c.want || len(all.Lines) != c.want {
			t.Fatalf("from %q to %q: %d lines, %d for the platform, want %d", c.from, c.to, len(l.Lines), len(all.Lines), c.want)
		}
	}
	// two days still stand no more than a year apart, and a day is a day
	for _, f := range []app.FeeLineFilter{{From: day(-500), To: day(0)}, {From: "yesterday"}, {To: "2026-13-01"}} {
		if _, err := a.FeeLines(ctx, s.branchID, f); errCode(err) != "VALIDATION" {
			t.Fatalf("%+v: %v", f, err)
		}
	}
	if st := s.feeState(t); st.Timezone != "Asia/Manila" {
		t.Fatalf("the bar's clock: %q", st.Timezone)
	}
}
