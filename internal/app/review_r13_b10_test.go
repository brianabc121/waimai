package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.10), 第 10 批: orders, runs,
// riders, the staff's leave, and the merchant balance.

// B34…B44-3: the words of a line's note are looked at before the
// transaction. With one connection and one adding, it waited for itself.
func TestR13B10NoteNeedsNoSecondConnection(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// a word that is let through, and counted
	admin, watched := adminActor(t), word("watched")
	_, err := testApp.AddCommunityWords(ctx, admin, app.WordIn{Words: watched, Kind: "watch"})
	noErr(t, err)
	t.Cleanup(func() { tamper(t, `DELETE FROM community_words WHERE word = $1`, watched) })
	rice := g.goods(t, "卤肉饭", 15000)
	cart := g.start(t)
	small := poolOf(t, "2")
	// what it reads once and keeps
	_, err = small.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{{ItemID: rice, Qty: 1}}, "zh")
	noErr(t, err)
	busy, err := small.DB.Acquire(ctx)
	noErr(t, err)
	defer busy.Release()
	_, err = small.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{{ItemID: rice, Qty: 1, Note: "少饭 " + watched}}, "zh")
	noErr(t, err)
}

// B34…B44-5: a rate of the merchant's own runs out; what follows asks more
// in one country of its stores and not in the other. It is told, and which.
// By hand: 2% runs out; the first store's country asks 2%, the second's 3%.
func TestR13B10RateEndsInOneCountry(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	second, err := a.CreateBranch(ctx, admin, s.merchantID, app.BranchInput{Name: "Second", Slug: uniq("b")})
	noErr(t, err)
	// countries no other test has stores in
	tamper(t, `UPDATE branches SET country_code = CASE WHEN id = $1 THEN 'NZ' ELSE 'IE' END WHERE merchant_id = $2`, s.branchID, s.merchantID)
	for cc, bp := range map[string]int{"NZ": 200, "IE": 300} {
		_, err := a.SaveFeeRate(ctx, admin, uniq("rate"), app.FeeRateInput{Scope: "country", Country: cc, Kinds: []string{"goods"}, Source: "mall",
			RateBP: bps(bp)})
		noErr(t, err)
	}
	notes := feeTexts(t)
	_, err = s.feeRate(t, bps(200), nil, inDays(90))
	noErr(t, err)
	_, err = a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	clear(notes)
	// 84 days pass
	tamper(t, `UPDATE fee_rates SET starts_at = starts_at - interval '84 days', ends_at = ends_at - interval '84 days'
		WHERE merchant_id = $1`, s.merchantID)
	told, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	again, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	n := notes[second]
	if told != 1 || again != 0 || len(n) != 1 || !strings.Contains(n[0], "爱尔兰的店") || !strings.Contains(n[0], "3%") || strings.Contains(n[0], "新西兰") {
		t.Fatalf("from 2%% to 3%% in one country: told %d, then %d: %q", told, again, n)
	}
}

// B34…B44-7: an order comes into a run while its time is moved, and is held
// by its customer's payment, which waits for the run in turn. Neither is
// ended by the database.
func TestR13B10RunMovedWhileOnePays(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	run := r.drop(t, nil)
	_, p1 := customer(t)
	_, p2 := customer(t)
	first := r.place(t, run, p1, runLine(r.rice, 1))
	late := r.place(t, run, p2, runLine(r.rice, 1))
	// the second is not in yet
	var no int
	noErr(t, a.DB.QueryRow(ctx, `SELECT run_no FROM orders WHERE id = $1`, late.ID).Scan(&no))
	tamper(t, `UPDATE orders SET group_run_id = NULL, run_no = NULL WHERE id = $1`, late.ID)
	placing, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = placing.Rollback(ctx) }()
	const runLock = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`
	key := fmt.Sprintf("group_run:%d", run.ID)
	_, err = placing.Exec(ctx, runLock, key)
	noErr(t, err)
	moved := make(chan error, 1)
	later := r.serve.Add(time.Hour)
	go func() {
		_, err := a.PostponeGroupRun(ctx, r.branchID, run.ID, r.owner, later)
		moved <- err
	}()
	lockWaiters(t, 1)
	tamper(t, `UPDATE orders SET group_run_id = $2, run_no = $3 WHERE id = $1`, late.ID, run.ID, no)
	paying, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = paying.Rollback(ctx) }()
	_, err = paying.Exec(ctx, `SELECT 1 FROM orders WHERE id = $1 FOR UPDATE`, late.ID)
	noErr(t, err)
	paid := make(chan error, 1)
	go func() {
		_, err := paying.Exec(ctx, runLock, key)
		if err == nil {
			err = paying.Commit(ctx)
		}
		paid <- err
	}()
	lockWaiters(t, 2)
	noErr(t, placing.Rollback(ctx))
	if err := <-paid; err != nil {
		t.Fatalf("the one paying: %v", err)
	}
	noErr(t, <-moved)
	for _, id := range []int64{first.ID, late.ID} {
		if o := mustOrder(t, id); o.ScheduledFor == nil || !o.ScheduledFor.Equal(later) {
			t.Fatalf("order %d is for %v; the run for %v", id, o.ScheduledFor, later)
		}
		checked(t, "moved", id)
	}
}

// B34…B44-8: an order that cannot be closed says so in one line, with how
// often it was tried, not in one each ten minutes.
func TestR13B10StuckIsOneLine(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	run := r.drop(t, nil)
	o := r.place(t, run, phone, runLine(r.rice, 1))
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	tamper(t, `UPDATE group_runs SET status='cancelled', end_reason='停电', ended_at=now() WHERE id=$1`, run.ID)
	// closing it fails
	fn := strings.ReplaceAll(uniq("stuck_"), "-", "_")
	_, err = a.DB.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'the refund did not go through'; END $$;
		CREATE TRIGGER %[1]s BEFORE UPDATE ON orders FOR EACH ROW WHEN (OLD.id = %[2]d AND NEW.acceptance_status = 'cancelled')
		EXECUTE FUNCTION %[1]s()`, fn, o.ID))
	noErr(t, err)
	drop := func() { _, _ = a.DB.Exec(ctx, `DROP FUNCTION IF EXISTS `+fn+`() CASCADE`) }
	defer drop()
	for range 3 {
		_, err = a.RunGroupRunClock(ctx)
		noErr(t, err)
		tamper(t, `UPDATE audit_logs SET created_at = created_at - interval '11 minutes',
			detail = CASE WHEN detail ? 'last' THEN jsonb_set(detail, '{last}', to_jsonb(now() - interval '11 minutes')) ELSE detail END
			WHERE order_id = $1 AND action = 'group_run.stuck'`, o.ID)
	}
	if n := countOf(t, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='group_run.stuck'`, o.ID); n != 1 {
		t.Fatalf("%d lines say it", n)
	}
	if d := auditOf(t, o.ID, "group_run.stuck"); d["tries"] != float64(3) || !strings.Contains(fmt.Sprint(d["error"]), "did not go through") {
		t.Fatalf("the line: %v", d)
	}
	drop()
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	if st, _ := orderState(t, o.ID); st != "cancelled" {
		t.Fatalf("once it can be: %s", st)
	}
	checked(t, "closed", o.ID)
}

// B37-1: Rommel cannot find Jun: it is so of every bag he went for, and a
// desk that reads the orders named alone is told to read them all.
// B37-2: how long the rider waits is the last the customer hears.
// B37-4: a bag of a run checked wrong is named as its sheet names it.
func TestR13B10BagsOfARun(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET handoff_check = true WHERE id = $1`, r.branchID)
	noErr(t, err)
	for _, id := range []int64{r.rider1, r.rider2} {
		_, err := a.SetDuty(ctx, id, true, "")
		noErr(t, err)
	}
	run := r.drop(t, nil)
	var os []*app.Order
	var who []int64
	for len(os) < 3 {
		id, phone := customer(t)
		o := r.place(t, run, phone, runLine(r.rice, 1))
		if clashes(o, os...) { // the same last digits, 1 in 300
			_, err := a.StaffCancel(ctx, o.ID, 0, "test", r.staff)
			noErr(t, err)
			continue
		}
		os, who = append(os, o), append(who, id)
	}
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	var picks []app.DispatchPick
	for _, o := range os {
		readyPack(t, mustOrder(t, o.ID), r.staff)
		picks = append(picks, app.DispatchPick{ID: o.ID, CheckDigits: tailOf(o)})
	}
	picks[1].CheckDigits = tailOf(os[2])
	_, err = a.BatchAssign(ctx, r.branchID, uniq("k"), app.DispatchAssign{RiderID: r.rider1, Handoff: true, Orders: picks}, r.staff)
	wantCode(t, err, "CHECK_WRONG")
	if d := checkErr(t, err); d["run_no"] != float64(mustOrder(t, os[1].ID).RunNo) {
		t.Fatalf("a bag of the run is named %v", d)
	}
	picks[1].CheckDigits = tailOf(os[1])
	_, err = a.BatchAssign(ctx, r.branchID, uniq("k"), app.DispatchAssign{RiderID: r.rider1, Handoff: true, Orders: picks}, r.staff)
	noErr(t, err)

	lat, lng := r.lat, r.lng
	tr, err := a.ReportTrouble(ctx, r.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", Food: "ok", Lat: &lat, Lng: &lng, PlaceNote: "7-Eleven"})
	noErr(t, err)
	in := app.SwapArrange{TroubleID: tr.ID, MeetLat: &lat, MeetLng: &lng}
	for _, o := range os {
		in.Orders = append(in.Orders, app.SwapPlan{OrderID: o.ID, Mode: "meet", RiderID: r.rider2})
	}
	tr, err = a.ArrangeSwap(ctx, r.branchID, r.rider1, uniq("k"), in, r.staff)
	noErr(t, err)
	conn, err := a.DB.Acquire(ctx)
	noErr(t, err)
	defer conn.Release()
	_, err = conn.Exec(ctx, `LISTEN waimai_events`)
	noErr(t, err)
	defer func() { _, _ = conn.Exec(ctx, `UNLISTEN *`) }()
	noErr(t, a.MissedSwap(ctx, swapOf(t, tr, os[0].ID).ID, r.rider2, "nobody"))
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		n, err := conn.Conn().WaitForNotification(wait)
		if err != nil {
			t.Fatalf("no word to the whole desk: %v", err)
		}
		var ev app.Event
		noErr(t, json.Unmarshal([]byte(n.Payload), &ev))
		if ev.BranchID == r.branchID && ev.OrderID == 0 {
			break
		}
	}

	// Jun got there after all, never tapped so, and waits for the first
	first, _ := taskOf(t, os[0].ID)
	_, err = a.RiderWait(ctx, first, r.rider1, nil)
	noErr(t, err)
	var last string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_key FROM customer_messages WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, who[0]).Scan(&last))
	if last != "order.rider_waiting" {
		t.Fatalf("the last the first customer hears: %s", last)
	}
	if title, _ := toldOf(t, who[0], "run_arrived"); title == "" {
		t.Fatal("and that it is there")
	}
	for _, o := range os {
		checked(t, "a run's bags", o.ID)
	}
}

// B37-3: a wrong number and then the right one, sent before the first was
// answered: the wrong one, first in the person's line, wanted the order the
// right one held, and that one the line.
func TestR13B10WrongThenRightTogether(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.packed(t, s.rider1)
	hold, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = hold.Rollback(ctx) }()
	_, err = hold.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('handoff-tries:rider:' || ($1::bigint)::text))`, s.rider1)
	noErr(t, err)
	type said struct {
		res *app.HandoffCheckResult
		err error
	}
	try := func(typed string) chan said {
		c := make(chan said, 1)
		go func() {
			res, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, typed)
			c <- said{res, err}
		}()
		return c
	}
	wrong := try(notTail(o))
	lockWaiters(t, 1)
	right := try(tailOf(o))
	lockWaiters(t, 2)
	inLine := countOf(t, `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity p ON p.pid = l.pid
		WHERE NOT l.granted AND l.locktype = 'advisory' AND p.datname = current_database()`)
	noErr(t, hold.Rollback(ctx))
	w, ok := <-wrong, <-right
	noErr(t, w.err)
	noErr(t, ok.err)
	if inLine != 1 || w.res.OK || w.res.Fails != 1 || !ok.res.OK {
		t.Fatalf("%d in the person's line; the wrong one %+v, the right one %+v", inLine, w.res, ok.res)
	}
}

// B01…B08-4: as many days back as asked, of the list and of one address's
// orders; more than there are dates for is all of them.
func TestR13B10AddressDays(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	s.packed(t, s.rider1)
	list := func(days int) *app.CustomerAddressList {
		t.Helper()
		l, err := a.CustomerAddresses(ctx, app.CustomerAddressFilter{DeliveryScope: app.DeliveryScope{BranchID: s.branchID}, Days: days})
		noErr(t, err)
		return l
	}
	for _, days := range []int{3000000, 1 << 40} {
		if l := list(days); len(l.Items) != 1 {
			t.Fatalf("%d days back: %d addresses", days, len(l.Items))
		}
	}
	row := list(30).Items[0]
	tamper(t, `UPDATE orders SET created_at = created_at - interval '40 days' WHERE branch_id = $1`, s.branchID)
	orders := func(days int) int {
		t.Helper()
		h, err := a.AddressOrders(ctx, s.branchID, nil, row.Cust, row.Key, row.UnitKey, days, app.Page{})
		noErr(t, err)
		return h.Total
	}
	if n := len(list(30).Items); n != 0 || orders(30) != 0 || orders(60) != 1 || orders(3000000) != 1 {
		t.Fatalf("40 days ago: listed %d of the last 30 days; its orders %d, %d, %d of the last 30, 60 and all", n, orders(30), orders(60), orders(3000000))
	}
}

// B09…B23-1: the hire date put right by some months after a year's leave was
// given: the next is given on the new day, not one more in between.
// By hand, 5 days a year: hired 2024-06-01, given on 2025-06-01; put right to
// 2024-09-01: nothing on 2025-09-01 (that year's was given), 2026-09-01, 2027-09-01.
func TestR13B10HireDatePutRight(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	five := 5.0
	kind, err := a.SaveLeaveType(ctx, f.owner, f.s.branchID, app.LeaveType{Name: "周年假", Color: "#123456", Unit: "day", Yearly: &five,
		GrantOn: "hired", AfterMonths: 12, Active: true})
	noErr(t, err)
	hire := func(day string) {
		t.Helper()
		noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.linID, app.StaffPatch{HiredOn: &day}, f.owner))
	}
	hire("2024-06-01")
	at := func(day string) string {
		t.Helper()
		x, err := time.ParseInLocation("2006-01-02 15:04", day+" 12:00", f.loc)
		noErr(t, err)
		_, err = a.GrantLeaveAt(ctx, x)
		noErr(t, err)
		var keys string
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(string_agg(l.grant_key || '=' || l.amount::float8, ' ' ORDER BY l.id), '') FROM leave_ledger l
			WHERE l.user_id = $1 AND l.type_id = $2 AND l.kind = 'grant'`, f.linID, kind.ID).Scan(&keys))
		return keys
	}
	if g := at("2025-06-01"); g != "H2025-06-01=5" {
		t.Fatalf("a year served: %q", g)
	}
	hire("2024-09-01")
	for _, c := range [][2]string{
		{"2025-09-01", "H2025-06-01=5"}, {"2026-05-30", "H2025-06-01=5"}, {"2026-06-02", "H2025-06-01=5"},
		{"2026-09-01", "H2025-06-01=5 H2026-09-01=5"}, {"2027-06-02", "H2025-06-01=5 H2026-09-01=5"},
		{"2027-09-01", "H2025-06-01=5 H2026-09-01=5 H2027-09-01=5"},
	} {
		if g := at(c[0]); g != c[1] {
			t.Fatalf("on %s: %q; by hand %q", c[0], g, c[1])
		}
	}
}

// B45-4: the same transfer written down again says when it was, also when it
// took all there was. B45-7: what is wrong with one taken back is said of
// the journal's writer, not of the log.
// By hand: 50.00 in the balance, 50.00 paid out, 0 left; back 50.00.
func TestBalanceSampleSameTransferAgain(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	o := s.couponPickup(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	pay := func(ref string) (*app.MerchantWithdrawal, error) {
		return a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 5000,
			PaidOn: day, TransferRef: ref}, uniq("m"))
	}
	w, err := pay("BDO-X")
	noErr(t, err)
	s.balance(t, "50.00 − 50.00", mbAccts{Balance: 0, Coupon: -5000, Paid: 5000})
	_, err = pay("bdo-x")
	wantCode(t, err, "MB_REF_USED")
	if d := checkErr(t, err); d["amount"] != float64(5000) || d["paid_on"] != day || d["id"] != float64(w.ID) {
		t.Fatalf("which one it is: %v", d)
	}
	_, err = pay("BDO-Y")
	wantCode(t, err, "MB_SHORT")
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w.ID, "转错了", uniq("m"))
	noErr(t, err)
	s.balance(t, "50.00 − 50.00 + 50.00", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "taken back", o.ID)
	walletClean(t)
	key := fmt.Sprintf("mb_payout_revoke:%d", w.ID)
	tamper(t, `UPDATE wallet_journals SET actor_type = 'staff' WHERE idem_key = $1`, key)
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	tamper(t, `UPDATE wallet_journals SET actor_type = 'admin' WHERE idem_key = $1`, key)
	said := ""
	for _, p := range bad {
		if strings.Contains(p, fmt.Sprintf("W71 withdrawal %d ", w.ID)) {
			said = p
		}
	}
	if !strings.Contains(said, "its taking back said why, by an administrator, and logged once: false") ||
		!strings.Contains(said, "said how and by an administrator, and logged once: true") {
		t.Fatalf("a journal of nobody's: %q of %v", said, bad)
	}
	walletClean(t)
}

// B09…B23-3: a database where no store took anything yet has nothing to
// compare, and is no crash.
func TestR13B10NoStoresToCompare(t *testing.T) {
	ctx, a := context.Background(), need(t)
	bad, err := a.CheckHQViews(ctx, nil, "2026-12-01", "2026-12-02")
	noErr(t, err)
	if len(bad) != 0 {
		t.Fatalf("%v", bad)
	}
}
