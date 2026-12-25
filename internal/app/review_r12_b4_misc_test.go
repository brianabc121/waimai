package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review d70f746 (R12) batch 4: change into a balance, coupons, pay
// methods, the riders' bar. No amount is worked out differently; what the
// steps below come to by hand is written beside them.

// B35…-3 (LQ13): an order under a number with no account, paid in cash with
// change in cash. ₱1,000 for 430.00 written down, ₱500 it was: putting the
// slip right makes nobody an account; and at the desk, a note that leaves
// no change makes none either.
func TestReviewR12B4SlipMakesNoAccount(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	at := z.cbd()
	phone := freshPhone()
	tender := int64(100000)
	out, err := a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat",
		AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1], PinSource: "staff"}, ServiceType: "delivery", Accept: true,
		Items: []app.StaffLine{{ItemID: z.set381, Qty: 1}}, CashTender: &tender})
	noErr(t, err)
	nobody := func(step string) {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM customers WHERE phone=$1) +
			(SELECT count(*) FROM orders WHERE id=$2 AND customer_id IS NOT NULL)`, phone, out.Order.ID).Scan(&n))
		if n != 0 {
			t.Fatalf("%s: the number has an account now", step)
		}
		checked(t, step, out.Order.ID)
	}
	nobody("placed")
	t430 := int64(43000)
	_, err = a.StaffSetChange(ctx, out.Order.ID, app.StaffChangeInput{CashTender: &t430, ChangeTo: "credit"}, z.staff)
	wantCode(t, err, "INVALID_STATE")
	nobody("430.00 for 430.00, nothing to keep")
	o := z.out(t, out.Order)
	o, err = z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	wantCash(t, "as written down", o, 43000, 43000, 100000, 0, 57000, "cash")
	_, err = a.FixChange(ctx, o.Cash.ID, uniq("k"), app.ChangeFixInput{Given: 50000, ChangeTo: "cash", Reason: "rider_typo"}, z.staff)
	noErr(t, err)
	o = mustOrder(t, o.ID)
	wantCash(t, "put right: 500.00 − 430.00 = 70.00 back", o, 43000, 43000, 50000, 0, 7000, "cash")
	nobody("put right")
	// put right again, 70.00 of it to be kept: now there is something to keep
	_, err = a.FixChange(ctx, o.Cash.ID, uniq("k"), app.ChangeFixInput{Given: 50000, ChangeTo: "credit", Reason: "customer_gave"}, z.staff)
	noErr(t, err)
	var cust int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, o.ID).Scan(&cust))
	if storedAt(t, cust, z.branchID).Principal != 7000 {
		t.Fatalf("kept %d, by hand 70.00", storedAt(t, cust, z.branchID).Principal)
	}
	checked(t, "70.00 kept", o.ID)
	walletClean(t)
}

// B35…-8: the desk writes cash where the customer chose their balance: they
// are told, with what comes back: 1,000.00 − 430.00 = 570.00.
func TestReviewR12B4DeskTakesTheChoiceBack(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o := z.one(t, 100000, "credit")
	o, err := a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "cash"}, z.staff)
	noErr(t, err)
	if o.ChangeTo != "cash" || customerMessages(t, z.cust, "store_change_undone") != 1 {
		t.Fatalf("change %s, told %d times", o.ChangeTo, customerMessages(t, z.cust, "store_change_undone"))
	}
	wantSays(t, "told", lastSaid(t, z.cust, "store_change_undone"), "₱1000", "₱430", "₱570")
	// the same again says nothing
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "cash"}, z.staff)
	noErr(t, err)
	if n := customerMessages(t, z.cust, "store_change_undone"); n != 1 {
		t.Fatalf("told %d times", n)
	}
	checked(t, "in cash", o.ID)
}

// B35…-10: a customer said it was not right; put right with no balance
// moved, they hear of it all the same. ₱500 agreed at the door to be kept,
// 70.00; then cash: 0 kept; then the note was ₱600: 170.00 back in cash.
func TestReviewR12B4SaidItWasNotSo(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	placed := z.one(t, 50000, "cash")
	token := tokenOf(t, placed.ID)
	o := z.out(t, placed)
	o, err := a.RiderDeliverGiven(ctx, o.Delivery.ID, z.rider1, app.DoorCash{Given: 50000, ChangeTo: "credit", Agreed: true}, 43000)
	noErr(t, err)
	_, err = a.FixChange(ctx, o.Cash.ID, uniq("k"), app.ChangeFixInput{Given: 50000, ChangeTo: "cash", Reason: "customer_gave"}, z.staff)
	noErr(t, err)
	told := customerMessages(t, z.cust, "store_change_fixed")
	_, err = a.DisputeChange(ctx, token)
	noErr(t, err)
	_, err = a.FixChange(ctx, o.Cash.ID, uniq("k"), app.ChangeFixInput{Given: 60000, ChangeTo: "cash", Reason: "customer_gave"}, z.staff)
	noErr(t, err)
	if n := customerMessages(t, z.cust, "store_change_fixed"); n != told+1 {
		t.Fatalf("told %d times more of what they said was not right", n-told)
	}
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 0 {
		t.Fatalf("holds %d, by hand nothing", b.Principal)
	}
	checked(t, "put right in cash", o.ID)
	walletClean(t)
}

// B04…-6: the code just paid with, sent again when its answer was lost, is no
// guess at the customer's next one.
func TestReviewR12B4PaidCodeSentAgain(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	order := func(v app.CreditVerify) (*app.StaffOrder, error) {
		return a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
			Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}}, Credit: &v})
	}
	s.topupByCode(t, cust, s.big) // 240.00 twice: 480.00, 281.00 of it paid
	pc, err := a.MyPayCode(ctx, cust, s.branchID)
	noErr(t, err)
	out, err := order(app.CreditVerify{PayCode: pc.Code})
	noErr(t, err)
	next, err := a.MyPayCode(ctx, cust, s.branchID)
	noErr(t, err)
	tries := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(sum(attempts), 0) FROM wallet_pay_codes WHERE customer_id=$1 AND consumed_at IS NULL`, cust).Scan(&n))
		return n
	}
	for range 6 {
		_, err = order(app.CreditVerify{PayCode: pc.Code})
		wantCode(t, err, "OTP_INVALID")
	}
	if tries() != 0 {
		t.Fatalf("%d wrong tries at the next code", tries())
	}
	bad := otherCode(next.Code)
	if bad == pc.Code {
		bad = "222222"
	}
	_, err = order(app.CreditVerify{PayCode: bad})
	wantCode(t, err, "OTP_INVALID")
	if tries() != 1 {
		t.Fatalf("a wrong one counts: %d", tries())
	}
	checked(t, "paid once", out.Order.ID)
	walletClean(t)
}

// B01…-3, B01…-7: where a coupon works, as the new customer's message and the
// reminder say it: args for the page to say in its reader's language, and
// "a few excepted" for one that leaves some stores out.
func TestReviewR12B4WhereACouponWorks(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	prov := uniq("Province ")
	// a country no other test has a store in: other tests leave stores of PH
	// with another country's name, and the batch takes a name of its stores
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='BN', country='Brunei', province=$2 WHERE id=$1`, s.branchID, prov)
	noErr(t, err)
	gift, err := a.SavePlatformBatch(ctx, admin, 0, app.CouponBatchInput{Name: "新人礼", Value: 1000, ValidDays: 14, Source: "new_customer",
		CountryCode: "bn", Province: prov})
	noErr(t, err)
	defer func() { _ = a.SetPlatformBatchStatus(ctx, admin, gift, "ended") }()
	come := func() int64 {
		phone := fmt.Sprintf("+6737%06d", seq.Add(1)%1_000_000) // of Brunei: the gift goes by the phone's country
		code, err := a.RequestOTP(ctx, phone, "")
		noErr(t, err)
		_, _, err = a.VerifyOTP(ctx, phone, code)
		noErr(t, err)
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&id))
		return id
	}
	told := func(cust int64) (string, map[string]string) {
		var body string
		var raw []byte
		noErr(t, a.DB.QueryRow(ctx, `SELECT body, msg_args FROM customer_messages WHERE customer_id=$1 AND msg_key='welcome_gift'
			AND msg_args->>'where' LIKE '%' || $2`, cust, prov).Scan(&body, &raw))
		args := map[string]string{}
		noErr(t, json.Unmarshal(raw, &args))
		return body, args
	}
	where := "Brunei " + prov
	if body, args := told(come()); args["where"] != where || args["stores"] != "area" || !strings.Contains(body, "限"+where) {
		t.Fatalf("in one province: %q %v", body, args)
	}
	_, err = a.DB.Exec(ctx, `UPDATE coupon_batches SET scope='except', scope_branch_ids=ARRAY[$2::bigint] WHERE id=$1`, gift, s.branchID)
	noErr(t, err)
	cust := come()
	if body, args := told(cust); args["stores"] != "except" || !strings.Contains(body, "除外") {
		t.Fatalf("all but one there: %q %v", body, args)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customer_coupons SET issued_at = now() - interval '13 days', expires_at = now() + interval '2 days'
		WHERE customer_id=$1 AND batch_id=$2`, cust, gift)
	noErr(t, err)
	_, err = a.RemindExpiringCoupons(ctx)
	noErr(t, err)
	var zh, en string
	noErr(t, a.DB.QueryRow(ctx, `SELECT body, body_en FROM customer_messages WHERE customer_id=$1 AND body LIKE '%除外%' ORDER BY id DESC LIMIT 1`,
		cust).Scan(&zh, &en))
	if !strings.Contains(zh, where) || strings.Contains(zh, "指定") || !strings.Contains(en, "excepted") {
		t.Fatalf("the reminder: %q / %q", zh, en)
	}
}

// B01…-6: a pay method off already is renamed whatever the stores take: it
// stops nobody. One that is on is still not stopped from under a store.
func TestReviewR12B4RenameAMethodThatIsOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	const land = "XS"
	clean := func() {
		_, _ = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE country_code=$1`, land)
		_, _ = a.DB.Exec(ctx, `DELETE FROM pay_channels WHERE country=$1`, land)
	}
	clean()
	t.Cleanup(clean)
	s := newStore(t, false)
	id, err := a.SavePayChannel(ctx, admin, 0, app.PayChannelInput{Country: land, Name: "OldPay", Active: false})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, pay_settings='{"cash": false, "card": false, "off": []}' WHERE id=$1`, s.branchID, land)
	noErr(t, err)
	_, err = a.SavePayChannel(ctx, admin, id, app.PayChannelInput{Country: land, Name: "Old Pay", Active: false})
	noErr(t, err)
	_, err = a.SavePayChannel(ctx, admin, id, app.PayChannelInput{Country: land, Name: "Old Pay", Active: true})
	noErr(t, err)
	_, err = a.SavePayChannel(ctx, admin, id, app.PayChannelInput{Country: land, Name: "Old Pay", Active: false})
	wantCode(t, err, "PAY_ONLY")
	_, err = a.SavePayChannel(ctx, admin, id+1_000_000, app.PayChannelInput{Country: land, Name: "x", Active: true})
	wantCode(t, err, "NOT_FOUND")
}

// B01…-11, B25…-23: how often the store took an order to an address: its own
// two, not the thirty a platform sent it.
func TestReviewR12B4TakenToAnAddress(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	line := uniq("Uses") + " Tower, Ayala Ave"
	for i := range 5 {
		o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		was := o.OrderType
		typ := "mall"
		if i > 1 {
			typ = "platform"
		}
		_, err := a.DB.Exec(ctx, `UPDATE orders SET address_line=$2, order_type=$3 WHERE id=$1`, o.ID, line, typ)
		noErr(t, err)
		// for this question alone: a platform's order has its commission and
		// no service charge (D10, D11), which every order is checked for at the end
		t.Cleanup(func() {
			_, err := a.DB.Exec(ctx, `UPDATE orders SET order_type=$2 WHERE id=$1`, o.ID, was)
			noErr(t, err)
		})
	}
	hs, err := a.SuggestAddresses(ctx, app.AddressAsk{Q: strings.Fields(line)[0], Staff: true, BranchID: s.branchID})
	noErr(t, err)
	for _, h := range hs {
		if h.Line == line {
			if h.Uses != 2 {
				t.Fatalf("taken there %d times, by hand 2", h.Uses)
			}
			return
		}
	}
	t.Fatalf("not offered: %s", toJSON(t, hs))
}

// B37-3: who went off in a shift was at work in it: clocked off at another
// store, or only a little late from the shift before, they have not come.
func TestReviewR12B4NeverCame(t *testing.T) {
	s, other := newStore(t, false), newStore(t, false)
	ctx, a := context.Background(), testApp
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	_, err := a.DB.Exec(ctx, `INSERT INTO rota_weeks (branch_id, monday) VALUES ($1, date_trunc('week', now() AT TIME ZONE $2)::date)`, s.branchID, tz)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, start_min, end_min, starts_at, ends_at, label)
		SELECT $1, date_trunc('week', now() AT TIME ZONE $2)::date, (now() AT TIME ZONE $2)::date, u, 600, 720,
			now() - interval '1 hour', now() + interval '3 hours', '' FROM unnest($3::bigint[]) AS u`, s.branchID, tz, []int64{s.rider1, s.rider2})
	noErr(t, err)
	on := func(user, branch int64, from, to string) {
		_, err := a.DB.Exec(ctx, fmt.Sprintf(`INSERT INTO staff_shifts (user_id, branch_id, started_at, ended_at)
			VALUES ($1, $2, now() - interval '%s', now() - interval '%s')`, from, to), user, branch)
		noErr(t, err)
	}
	// R1 clocked off at the other store 5 minutes into the shift, and at
	// this one 5 minutes into it from the shift before
	on(s.rider1, other.branchID, "6 hours", "55 minutes")
	on(s.rider1, s.branchID, "5 hours", "55 minutes")
	// R2 stayed on half the shift
	on(s.rider2, s.branchID, "5 hours", "10 minutes")
	riders, _, err := a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	_, err = a.RiderBar(ctx, s.branchID, riders)
	noErr(t, err)
	for _, r := range riders {
		if r.Shift == nil {
			t.Fatalf("%s has a shift: %+v", r.DisplayName, r)
		}
		if came := r.Shift.WentOffAt != nil; came != (r.ID == s.rider2) {
			t.Fatalf("%s went off in it: %v", r.DisplayName, r.Shift.WentOffAt)
		}
	}
}

// B37-4: a bag called back before it left settles the breakdown of its
// rider: the next day they are in the queue again.
func TestReviewR12B4CalledBackAfterABreakdown(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.SetDuty(ctx, s.rider1, true, "")
	noErr(t, err)
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	o, err = a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	o = readyPack(t, o, s.staff)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	tr, err := a.ReportTrouble(ctx, s.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", PlaceNote: "店门口"})
	noErr(t, err)
	_, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM rider_troubles WHERE id=$1`, tr.ID).Scan(&st))
	if st == "open" || st == "arranged" {
		t.Fatalf("nothing of it is left, and the breakdown is %s", st)
	}
	checked(t, "called back", o.ID)
}

// B37-8: a wrong bag stopped is named on the board as on its ticket: by its
// number in the run.
func TestReviewR12B4StoppedBagOfARun(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, ann := customer(t)
	run := r.drop(t, nil)
	o := r.place(t, run, ann, runLine(r.rice, 1))
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	o = readyPack(t, mustOrder(t, o.ID), r.staff)
	var own *app.Order
	for own == nil {
		x := r.store.place(t, "delivery", []app.QuoteLineInput{{ItemID: r.rice, Qty: 1}})
		x, err = a.Accept(ctx, x.ID, x.Version, r.staff)
		noErr(t, err)
		// of the same last 3 digits (1 in 1000) it would be the right bag
		if clashes(x, o) {
			_, err = a.StaffCancel(ctx, x.ID, 0, "test", r.staff)
			noErr(t, err)
			continue
		}
		own = readyPack(t, x, r.staff)
	}
	own, err = a.AssignRider(ctx, own.ID, r.rider1, r.staff)
	noErr(t, err)
	_, err = a.RiderCheckTask(ctx, own.Delivery.ID, r.rider1, ticketTail(a, ctx, o.ID))
	noErr(t, err)
	b, err := a.Dispatch(ctx, r.branchID)
	noErr(t, err)
	if len(b.Stopped) != 1 || b.Stopped[0].Bag.PublicNo != o.PublicNo || b.Stopped[0].Bag.RunNo != 1 {
		t.Fatalf("stopped: %s", toJSON(t, b.Stopped))
	}
}
