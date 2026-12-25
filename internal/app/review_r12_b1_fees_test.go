package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// The review of the new code at main d70f746 (R12), batch 1: the platform's
// fee, levels, meetups and rooms charged by the time. Every number is worked
// by hand (docs/PRICING_CHECK.md §4, docs/BALANCE_CHECK.md §4).

// feeRate sets the merchant's own rate for goods bought in the mall.
func (s *feeStore) feeRate(t *testing.T, bp *int, from, until *time.Time) ([]*app.FeeRate, error) {
	t.Helper()
	return testApp.SaveFeeRate(context.Background(), adminActor(t), uniq("rate"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods"}, Source: "mall", RateBP: bp, StartsAt: from, EndsAt: until})
}

// feeRateOn is the rate for the merchant's goods in the mall some days from now.
func (s *feeStore) feeRateOn(t *testing.T, days float64) int {
	t.Helper()
	var bp int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE((SELECT rate_bp FROM fee_rate_at($1, 'PH', 'goods', 'mall',
		now() + $2 * interval '1 day')), 0)`, s.merchantID, days).Scan(&bp))
	return bp
}

func inDays(n float64) *time.Time {
	x := time.Now().Add(time.Duration(n * float64(24*time.Hour)))
	return &x
}

func bps(n int) *int { return &n }

// FW-S15 (FW2, M3-5; brian, 2026-12-25): the merchant has 3% of its own for
// good, and is then given 0% for a while. While it lasts 390.00 costs
// nothing; once it is over the merchant's own 3% counts again, 390.00 × 3% =
// 11.70, and not the platform's 5% (19.50).
func TestPricingSampleFWS15_OwnRateBackAfterAnOffer(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	_, err := s.feeRate(t, bps(300), nil, nil)
	noErr(t, err)
	// for 2 days: what follows is what the merchant has now, nobody is asked
	// more, so it needs no week's notice
	out, err := s.feeRate(t, bps(0), nil, inDays(2))
	noErr(t, err)
	if out[0].State != "now" || out[0].AfterBP == nil || *out[0].AfterBP != 300 || out[0].AfterScope != "merchant" {
		t.Fatalf("FW-S15 saved: %+v, after it %v of %q; the merchant's own 3%%", out[0], out[0].AfterBP, out[0].AfterScope)
	}
	if now, after := s.feeRateOn(t, 1), s.feeRateOn(t, 3); now != 0 || after != 300 {
		t.Fatalf("FW-S15: %d tomorrow, %d in three days; hand-worked 0, then 300", now, after)
	}
	free := s.pickup(t, false, 39000)
	if f := feeOf(t, free.ID); f.RateBP != 0 || f.Fee != 0 {
		t.Fatalf("FW-S15 while the offer lasts: %+v", f)
	}
	mine := func() map[int]string {
		t.Helper()
		b, err := a.FeeRates(ctx)
		noErr(t, err)
		got := map[int]string{}
		for _, r := range append(slices.Clone(b.Rates), b.Past...) {
			if r.MerchantID == s.merchantID && r.RateBP != nil {
				got[*r.RateBP] = r.State
			}
		}
		return got
	}
	if got := mine(); got[300] != "wait" || got[0] != "now" {
		t.Fatalf("FW-S15 the platform's page while it lasts: %v; the 3%% waits for the 0%% to run out", got)
	}
	// the offer is over: as if it had begun and run out before now
	_, err = a.DB.Exec(ctx, `ALTER TABLE fee_rates DISABLE TRIGGER fee_rates_keep`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE fee_rates SET starts_at = now() - interval '1 minute', ends_at = now() - interval '1 second' WHERE id = $1`, out[0].ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `ALTER TABLE fee_rates ENABLE TRIGGER fee_rates_keep`)
	noErr(t, err)
	o := s.pickup(t, false, 39000)
	if f := feeOf(t, o.ID); f.RateBP != 300 || f.Fee != 1170 {
		t.Fatalf("FW-S15 after the offer: %+v; hand-worked 390.00 × 3%% = 11.70", f)
	}
	s.owes(t, "FW-S15", 1170)
	if got := mine(); got[300] != "now" || got[0] != "over" {
		t.Fatalf("FW-S15 the platform's page after it: %v", got)
	}
	// the merchant's own rates ended for good (no rate): an offer given then
	// goes back to the platform's 5%
	_, err = s.feeRate(t, nil, inDays(8), nil)
	noErr(t, err)
	out, err = s.feeRate(t, bps(100), inDays(9), inDays(20))
	noErr(t, err)
	if *out[0].AfterBP != 500 || out[0].AfterScope != "default" {
		t.Fatalf("FW-S15 with no own rate left: %d of %q; the platform's 5%%", *out[0].AfterBP, out[0].AfterScope)
	}
	if a, b, c := s.feeRateOn(t, 8.5), s.feeRateOn(t, 10), s.feeRateOn(t, 21); a != 500 || b != 100 || c != 500 {
		t.Fatalf("FW-S15 no own rate, an offer, none again: %d, %d, %d; hand-worked 5%%, 1%%, 5%%", a, b, c)
	}
	walletClean(t)
}

// B44-8 (FW2, Q16): 5% now, 1% from tomorrow, 4% from the day after. The 4%
// is no higher than today's, and asks 390.00 × 4% = 15.60 of an order that
// cost 3.90 the day before: a higher rate like any other, told 7 days
// ahead. The same the other way round, the 4% saved first.
func TestReviewR12B1FeeRaiseAfterALowerOne(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	raised := func(id int64) bool {
		t.Helper()
		var yes bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT raise FROM fee_rates WHERE id=$1`, id).Scan(&yes))
		return yes
	}
	_, err := s.feeRate(t, bps(100), inDays(1), nil)
	noErr(t, err)
	_, err = s.feeRate(t, bps(400), inDays(2), nil)
	wantCode(t, err, "FEE_RAISE_NOTICE")
	out, err := s.feeRate(t, bps(400), inDays(8), nil)
	noErr(t, err)
	if !raised(out[0].ID) {
		t.Fatal("4% after 1% is a higher rate: the store is told")
	}
	// one lower still, from then on: nobody is asked more
	out, err = s.feeRate(t, bps(50), inDays(1.5), nil)
	noErr(t, err)
	if raised(out[0].ID) {
		t.Fatal("0.5% after 1% is no higher rate")
	}

	// the other way round
	s = plainFeeStore(t, nil)
	four, err := s.feeRate(t, bps(400), inDays(2), nil)
	noErr(t, err) // 4% after 5%: lower
	_, err = s.feeRate(t, bps(100), inDays(1), nil)
	wantCode(t, err, "FEE_RAISE_NOTICE")
	if n := s.feeRateOn(t, 1.5); n != 500 {
		t.Fatalf("refused, and kept: %d", n)
	}
	noErr(t, a.CancelFeeRate(ctx, adminActor(t), four[0].ID))
	four, err = s.feeRate(t, bps(400), inDays(8), nil)
	noErr(t, err)
	if raised(four[0].ID) {
		t.Fatal("4% after 5% is lower")
	}
	_, err = s.feeRate(t, bps(100), inDays(1), nil)
	noErr(t, err)
	if !raised(four[0].ID) {
		t.Fatal("the 1% put before it makes the 4% a higher rate: the store is told")
	}
	// one that runs out before then: what counts the day before is 5% again
	s = plainFeeStore(t, nil)
	four, err = s.feeRate(t, bps(400), inDays(4), nil)
	noErr(t, err)
	_, err = s.feeRate(t, bps(100), inDays(1), inDays(3))
	noErr(t, err)
	if raised(four[0].ID) || s.feeRateOn(t, 2) != 100 || s.feeRateOn(t, 3.5) != 500 || s.feeRateOn(t, 5) != 400 {
		t.Fatalf("1%% for two days, 5%%, then 4%%: %d %d %d", s.feeRateOn(t, 2), s.feeRateOn(t, 3.5), s.feeRateOn(t, 5))
	}
}

// B-S88 (FW14, B44-12; brian, 2026-12-25): the merchant's limit is 50.00. It
// owes 19.50 and sends 19.50 in; two orders of 390.00 later it owes 58.50
// and is stopped. The platform finds the 19.50: 39.00 is left, under the
// limit, and the merchant is stopped still, for the payment was sent in
// before it was and what it owed then is not what stopped it. It sends the
// 39.00 in: paid off.
func TestBalanceSampleFeePaySentBeforeStopped(t *testing.T) {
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
			t.Fatalf("B-S88 %s: stopped %v, want %v", step, l != nil, want)
		}
	}
	s.pickup(t, false, 39000)
	early := s.say(t, owner, acc.ID, 1950)
	if early.DueThen != 1950 {
		t.Fatalf("B-S88 owed when it was sent in: %d, hand-worked 390.00 × 5%% = 19.50", early.DueThen)
	}
	s.pickup(t, false, 39000)
	stopped("39.00 of 50.00", false)
	s.pickup(t, false, 39000)
	s.book(t, "B-S88 three orders", feeAccts{Due: 5850, Charged: -5850})
	stopped("58.50 of 50.00", true)
	_, err := a.ConfirmFeePayment(ctx, admin, early.ID, 0, "", uniq("ok"))
	noErr(t, err)
	s.book(t, "B-S88 the early 19.50", feeAccts{Due: 3900, Charged: -5850, Received: 1950})
	stopped("39.00 left, the payment sent in before", true)
	late := s.say(t, owner, acc.ID, 3900)
	_, err = a.ConfirmFeePayment(ctx, admin, late.ID, 0, "", uniq("ok"))
	noErr(t, err)
	s.book(t, "B-S88 the 39.00", feeAccts{Charged: -5850, Received: 5850})
	stopped("all of it paid", false)
	if got := feeEvents(t, s.merchantID); !slices.Equal(got, []string{"warn1", "locked:limit", "unlocked:paid"}) {
		t.Fatalf("B-S88 told: %v", got)
	}
	walletClean(t)
}

// B46-8, B46-9 (DJ23, DJ24): what a customer paid for an order in the end is
// without what the store let go, and nothing once it was all given back, in
// money or as a use of their card.
func TestReviewR12B1LevelPointsOfWhatWasPaid(t *testing.T) {
	ctx, a := context.Background(), testApp

	// a cut of 300.00 paid by a card of ten: ⌊300 ÷ 10⌋ + 2 = 32, the first
	// order 20: 52. Refunded, the use goes back to the card: nothing
	h := newPackShop(t)
	cust, phone := customer(t)
	card := h.sellPack(t, phone, h.plan(t, "剪发 10 次", h.cut, 10, 250000))
	o := h.visit(t, phone, h.at(1, 10, 0), map[int]int64{0: card.ID}, app.ServiceLineInput{Guest: 1, ItemID: h.cut})
	if o.Totals.Total != 30000 || o.PackPaid != 30000 {
		t.Fatalf("a cut by the card: total %d, by the card %d", o.Totals.Total, o.PackPaid)
	}
	levelRunAt(t, levelClock(0), cust)
	if u := leveled(t, "a cut by the card", cust, 2, 52); u.Score.Orders != 1 {
		t.Fatalf("orders: %d", u.Score.Orders)
	}
	_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(lineFor(t, o, h.cut, 1).ID, 1), Reason: "不满意", Method: "现金"}, h.staff0())
	noErr(t, err)
	checked(t, "a cut by the card refunded", o.ID)
	levelRunAt(t, levelClock(1), cust)
	u, err := a.LevelUserOf(ctx, cust)
	noErr(t, err)
	if u.Growth != 0 || u.Score.Growth != 0 || u.Score.Orders != 0 {
		t.Fatalf("a cut by the card, refunded: %d points, %d orders; hand-worked 0 and 0", u.Score.Growth, u.Score.Orders)
	}

	// a tea delivered, 161.34 to collect; the rider brings 100.00 and the
	// store lets 61.34 go: ⌊100 ÷ 10⌋ + 2 + 20 = 32 (before: 38). The 100.00
	// given back: nothing (before: 28)
	s := newStore(t, false)
	cust, phone = customer(t)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	o, err = a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	o = deliverCollect(t, s, o, 10000)
	if o.Totals.Total != 16134 {
		t.Fatalf("a tea delivered: %d, by hand 161.34", o.Totals.Total)
	}
	cash, err := a.ListCash(ctx, s.branchID)
	noErr(t, err)
	if len(cash) != 1 {
		t.Fatalf("one cash collection: %d", len(cash))
	}
	_, err = a.SettleShort(ctx, cash[0].ID, "waived", "老顾客，下次补", s.staff)
	noErr(t, err)
	checked(t, "61.34 let go", o.ID)
	levelTouch(t, cust)
	levelRunAt(t, levelClock(2), cust)
	if u, err = a.LevelUserOf(ctx, cust); err != nil || u.Score.Growth != 32 || u.Score.Orders != 1 {
		t.Fatalf("100.00 of 161.34 paid: %d points, %d orders (%v); hand-worked 32 and 1", u.Score.Growth, u.Score.Orders, err)
	}
	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), ReasonKind: "store", Reason: "x", Method: "现金"}, s.staff)
	noErr(t, err)
	if rq.Suggested != 10000 {
		t.Fatalf("all that came in: %d", rq.Suggested)
	}
	checked(t, "the 100.00 back", o.ID)
	levelRunAt(t, levelClock(3), cust)
	if u, err = a.LevelUserOf(ctx, cust); err != nil || u.Score.Growth != 0 || u.Score.Orders != 0 {
		t.Fatalf("all that was paid given back: %d points, %d orders (%v); hand-worked 0 and 0", u.Score.Growth, u.Score.Orders, err)
	}
}

// B46-2 (DJ33): 确认刷分 with 冻结 takes the level coupons not used back, as
// 冻结 alone does; without it they stay.
func TestReviewR12B1SpamFrozenCoupons(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code = 'PH', country = 'Philippines', currency = 'PHP' WHERE id = $1`, s.branchID)
	noErr(t, err)
	levelRules(t, levelCoupons("on", true))
	unused := func(id int64) int {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE customer_id=$1 AND source='level_up' AND status='unused'`, id).Scan(&n))
		return n
	}
	for _, x := range []struct{ freeze, left int }{{-1, 0}, {30, 0}, {0, 1}} {
		who, phone := customer(t)
		levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 1})
		levelPlus(t, who, 200) // Lv3 and its coupon, 20.00 off 200.00
		if unused(who) != 1 {
			t.Fatalf("the coupon of Lv3: %d", unused(who))
		}
		u, err := a.LevelUserOf(ctx, who)
		noErr(t, err)
		u, err = a.ConfirmLevelSpam(ctx, adminActor(t), who, app.LevelSpamIn{Facts: []int64{levelLine(t, u, levels.KOrder).ID},
			Reason: "刷单", Freeze: x.freeze})
		noErr(t, err)
		if n := unused(who); n != x.left || (u.FrozenUntil != nil || u.Forever) != (x.freeze != 0) {
			t.Fatalf("刷分 with a freeze of %d: %d coupons left, frozen until %v; want %d", x.freeze, n, u.FrozenUntil, x.left)
		}
	}
}

// B46-23: two countries of one calling code (+1), one of them switched off:
// the cost of the coupons tried is counted for the one that gives them.
func TestReviewR12B1CouponCostOfACallingCode(t *testing.T) {
	r := levels.Default()
	levelCoupons("on", true)(&r)
	on := r.Coupons["PH"]
	off := on
	off.On = false
	r.Coupons = map[string]levels.Coupons{"CA": off, "US": on, "AG": off}
	if got := app.LevelCostCodes(r); !slices.Equal(got, []string{"US", "AG", "CA"}) {
		t.Fatalf("whose coupons a +1 number gets first: %v", got)
	}
	who, _ := customer(t)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET phone = '+1213555' || lpad(($1::bigint % 10000)::text, 4, '0') WHERE id = $1`, who)
	noErr(t, err)
	levelPlus(t, who, 200)
	try, err := testApp.TryLevels(context.Background(), r)
	noErr(t, err)
	for _, c := range try.Coupons {
		if (c.Month > 0) != (c.CountryCode == "US") {
			t.Fatalf("the month's coupons: %s", toJSON(t, try.Coupons))
		}
	}
}

// B47b-16 (HZ47, HZ51): a class's meetup taken down by the platform gives
// no coupon at the class's desk; the class itself goes on.
func TestReviewR12B1ClassMeetupTakenDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	x := newClassMeetup(t, soon(90*time.Minute), 10, 3)
	batch := meetupBatch(t, x.store, "满300减50", app.CouponStoreThreshold, 5000, 30000)
	_, err := testApp.DB.Exec(ctx, `UPDATE meetups SET coupon_batch_id=$2 WHERE id=$1`, x.m.ID, batch)
	noErr(t, err)
	ann, bob := old(t), old(t)
	seat := map[int64]int64{}
	for _, who := range []int64{ann, bob} {
		j, err := testApp.JoinMeetup(ctx, who, x.m.ID, app.MeetupJoinIn{Name: "学员"})
		noErr(t, err)
		seat[who] = j.Seat.Order.OrderID
	}
	noErr(t, testApp.ArriveService(ctx, seat[ann], x.staff0()))
	if couponsOf(t, ann, batch) != 1 {
		t.Fatalf("ann, checked in: %d coupons", couponsOf(t, ann, batch))
	}
	// reported, and taken down
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "post", ID: x.m.PostID, Reason: "scam"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, x.m.PostID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.ArriveService(ctx, seat[bob], x.staff0()))
	if o := x.order(t, seat[bob]); o.Service.Status != app.SvcArrived {
		t.Fatalf("bob's seat: %s; the class goes on", o.Service.Status)
	}
	if couponsOf(t, bob, batch) != 0 || msgs(t, bob, "meetup.coupon") != 0 {
		t.Fatalf("bob, checked in after it was taken down: %d coupons, told %d", couponsOf(t, bob, batch), msgs(t, bob, "meetup.coupon"))
	}
}

// S78 (rule G6; review d70f746 B09…B23-1): a class of 60 minutes at 500.00 is
// taught in a room charged by the time, 90.00 each 30 minutes. It costs its
// own price: 500.00 booked, 500.00 moved 30 minutes later (before: 2 ×
// 90.00 = 180.00 of the room on top, 680.00), 500.00 when they come, and
// no clock runs.
func TestPricingSampleS78_OwnPriceInATimedRoom(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	item := s.service(t, 0, app.ItemInput{Name: "台球课 60 分钟", Price: 50000, Service: &app.ServiceSpec{DurDo: 60, BookShape: "slot",
		RoomKinds: []int64{s.kind}}})
	_, phone := customer(t)
	start := now.Add(3 * time.Hour)
	out, err := testApp.StaffBook(ctx, s.branchID, uniq("sb"), app.BookingInput{Start: start, Force: true,
		Member: app.MemberInput{Phone: phone, Name: "Ken", Source: "phone"},
		Lines:  []app.ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: s.rooms["台球2"]}}}, s.staff0())
	noErr(t, err)
	at := func(step string) *app.Order {
		t.Helper()
		o := s.order(t, out.OrderID)
		if o.Totals.Total != 50000 || len(tableLines(o)) != 0 || len(stretches(t, o.ID)) != 0 {
			t.Fatalf("S78 %s: %d, %v %v; hand-worked 500.00 and no time of the table", step, o.Totals.Total, tableLines(o), stretches(t, o.ID))
		}
		checked(t, "S78 "+step, o.ID)
		return o
	}
	o := at("订好")
	later := start.Add(30 * time.Minute)
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Force: true, ExpectedVersion: o.Version, Start: &later}, s.staff0()))
	o = at("晚 30 分钟")
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Force: true, ExpectedVersion: o.Version, Lines: []app.LineMove{
		{LineID: lineFor(t, o, item, 1).ID, ResourceID: s.rooms["台球3"]}}}, s.staff0()))
	at("换到台球3")
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	at("到店")
}

// B04…B08-9 (P3): every figure the drawer's cash is made of is one of its
// lines, once: what came in added, what went out taken off. Each figure
// here is another power of two, so that no two mistakes cancel out:
//
//	in 1 + 2 + 4 + 16 + 64 + 128 + 256 + 1024 + 8192 + 32768 + 131072 = 173527
//	out 8 + 32 + 512 + 2048 + 4096 + 16384 + 65536 = 88616
//	173527 − 88616 = 84911
func TestReviewR12B1DrawerLines(t *testing.T) {
	c := app.ReconCash{Counter: 1, RiderReturned: 2, ChangeIn: 4, Refunded: 8, StoredIn: 16, StoredOut: 32, Overpaid: 64, CourierOver: 128,
		PacksIn: 256, PacksOut: 512, Tips: 1024, ClaimsOut: 2048, StaffOut: 4096, StaffIn: 8192, SupplierOut: 16384, SupplierIn: 32768,
		FloatOut: 65536, FloatIn: 131072,
		// said on the page, and in the lines above already or no cash of the drawer's
		RiderCollected: 1 << 20, RiderEarlier: 1 << 20, RiderPending: 1 << 20, ChangeTaken: 1 << 20, ChangePending: 1 << 20,
		TopUp: 1 << 20, LateCash: 1 << 20, Waived: 1 << 20, RiderShort: 1 << 20, FloatOwed: 1 << 20}
	var sum int64
	seen := map[string]bool{}
	for _, l := range c.Drawer() {
		if seen[l.Kind] {
			t.Fatalf("%s twice", l.Kind)
		}
		seen[l.Kind] = true
		sum += l.Amount
	}
	if sum != 84911 {
		t.Fatalf("the lines come to %d; hand-worked 173527 − 88616 = 84911", sum)
	}
}

// B04…B08-8 (FW6): the orders behind a statement say what each owes the
// platform, as the bills do: 390.00 + 0 with the platform's coupon of 10.00,
// 390.00 × 5% = 19.50 (before: 0).
func TestReviewR12B1StatementOrdersFee(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	coupon := s.give(t, cust, app.CouponPlatformFree, 1000, 0, 30)
	item := s.goods(t, uniq("g"), 39000)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}},
		CouponIDs: &[]int64{coupon}}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	checked(t, "with the platform's coupon", o.ID)
	if f := feeOf(t, o.ID); o.Totals.Total != 38000 || f.Fee != 1950 {
		t.Fatalf("the order: %d, its fee %+v; hand-worked 390.00 − 10.00, 390.00 × 5%% = 19.50", o.Totals.Total, f)
	}
	// last month's, so that the month's statement is written
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = date_trunc('month', now() AT TIME ZONE 'Asia/Manila') AT TIME ZONE 'Asia/Manila' - interval '5 days'
		WHERE id=$1`, o.ID)
	noErr(t, err)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM platform_settlements WHERE branch_id=$1`, s.branchID).Scan(&id))
	list, err := a.SettlementOrders(ctx, s.branchID, id, nil)
	noErr(t, err)
	if len(list) != 1 || list[0].PlatformFree != 1000 || list[0].PlatformFee != 1950 {
		t.Fatalf("the orders behind the statement: %+v; hand-worked 10.00 of the platform's, 19.50 of its fee", list)
	}
}

// F06…F09b-17: the platform's list of coupon statements holds the newest 500;
// it says when there are older ones, and a store's or a merchant's name
// finds all of its own.
func TestReviewR12B1StatementsOlderThanTheList(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	name := uniq("旧单店")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET name=$2 WHERE id=$1`, s.branchID, name)
	noErr(t, err)
	// 501 months of one store, the newest in 1995: any store's of this century come before them
	_, err = a.DB.Exec(ctx, `INSERT INTO platform_settlements (branch_id, month, currency, orders, amount)
		SELECT $1, (date '1995-01-01' - make_interval(months => n))::date, 'PHP', 1, 100 FROM generate_series(0, 500) n`, s.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(ctx, `DELETE FROM platform_settlements WHERE branch_id=$1 AND month <= '1995-01-01'`, s.branchID)
		noErr(t, err)
	})
	list, more, err := a.ListSettlements(ctx, "")
	noErr(t, err)
	if len(list) != 500 || !more {
		t.Fatalf("all stores: %d statements, more %v; want the newest 500 and that there are more", len(list), more)
	}
	// 501 of the store's own: the oldest is left out, and said to be
	list, more, err = a.ListSettlements(ctx, " "+strings.ToUpper(name)+" ")
	noErr(t, err)
	if len(list) != 500 || !more || list[0].Month != "1995-01" || list[499].Month != "1953-06" {
		t.Fatalf("the store's: %d, more %v, from %s to %s; hand-worked 1995-01 back 499 months = 1953-06", len(list), more, list[0].Month, list[len(list)-1].Month)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM platform_settlements WHERE branch_id=$1 AND month < '1994-11-01'`, s.branchID)
	noErr(t, err)
	list, more, err = a.ListSettlements(ctx, name)
	noErr(t, err)
	if len(list) != 3 || more {
		t.Fatalf("three left: %d, more %v", len(list), more)
	}
	for _, x := range list {
		if x.BranchID != s.branchID {
			t.Fatalf("another store's statement under the name: %+v", x)
		}
	}
	if list, _, err = a.ListSettlements(ctx, uniq("没有这家")); err != nil || len(list) != 0 {
		t.Fatalf("nobody's name: %v, %v", list, err)
	}
	if _, _, err = a.ListSettlements(ctx, strings.Repeat("长", 61)); err == nil {
		t.Fatal("a search of 61 characters was taken")
	}
}
