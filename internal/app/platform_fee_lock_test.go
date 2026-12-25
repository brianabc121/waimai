package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Owing the platform's fee up to the limit stops the merchant
// (docs/PLATFORM_FEE_DESIGN.md §4.8–§4.11, §13.3; rules FW12–FW14 of
// docs/PRICING_CHECK.md §2, W69 of docs/BALANCE_CHECK.md §3). The amounts
// are those of the hand-worked sample B-S78 (FW-S7); the limits here are
// each merchant's own, or Malaysia's, where no other test keeps a store:
// the tests share one database, and a limit on pesos would stop their stores.

// feeEvents is what happened to a merchant for what it owes, in order:
// the kind, and why where one is kept.
func feeEvents(t *testing.T, merchantID int64) []string {
	t.Helper()
	var out []string
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind || CASE WHEN why = '' THEN '' ELSE ':' || why END FROM fee_events
		WHERE merchant_id = $1 ORDER BY id`, merchantID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var k string
		noErr(t, rows.Scan(&k))
		out = append(out, k)
	}
	noErr(t, rows.Err())
	return out
}

// ownFeeLimit gives the store's merchant a limit of its own in pesos.
func (s *feeStore) ownFeeLimit(t *testing.T, limit int64) {
	t.Helper()
	_, err := testApp.SaveFeeOwnLimit(context.Background(), adminActor(t), s.merchantID,
		app.FeeOwnLimitInput{Currency: "PHP", Limit: limit, Note: "谈好的上限"})
	noErr(t, err)
}

// waiting places a pickup order of one piece at a price in the mall and
// leaves it at the counter.
func (s *feeStore) waiting(t *testing.T, price int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	item := s.goods(t, uniq("g"), price)
	_, phone := customer(t)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}}}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "placed", o.ID)
	return o
}

// feeState is what the top of the store's pages reads.
func (s *feeStore) feeState(t *testing.T) *app.FeeState {
	t.Helper()
	st, err := testApp.FeeStateOf(context.Background(), s.branchID)
	noErr(t, err)
	return st
}

// A stopped merchant's store takes nothing new and finishes what it has
// (FW13); the platform lets it through for some days (§4.11); taking a part
// off does not let it work again, taking all of it off does (FW14).
func TestPlatformFeeLockOnlyLooks(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner, admin := hireOwner(t, s.store), adminActor(t)
	s.ownFeeLimit(t, 3000)

	// before: a table is open, an order waits at the counter
	oldTable, code := s.table(t, "A1")
	_, err := a.OpenTable(ctx, oldTable, 2, nil, s.staff)
	noErr(t, err)
	token, err := a.ExchangeTableCode(ctx, code)
	noErr(t, err)
	acc, err := a.AccessByToken(ctx, token)
	noErr(t, err)
	newTable, _ := s.table(t, "A2")
	inHand := s.waiting(t, 39000)
	city := uniq("Feecity")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET mall_listed=true, lat=14.55, lng=121.02, city=$2, country_code='PH' WHERE id=$1`, s.branchID, city)
	noErr(t, err)
	inMall := func(step string, want bool) {
		t.Helper()
		list, err := a.MallStores(ctx, app.MallQuery{CountryCode: "PH", City: city})
		noErr(t, err)
		if (len(list.Stores) == 1) != want {
			t.Fatalf("%s: %d stores of the city in the mall, listed should be %v", step, len(list.Stores), want)
		}
	}
	inMall("working", true)
	if _, err := a.SetFeePass(ctx, admin, s.merchantID, app.FeePassInput{Until: time.Now().Add(time.Hour), Note: "银行慢"}); err == nil {
		t.Fatal("a merchant that is not stopped was let through")
	} else {
		wantCode(t, err, "FEE_NOT_LOCKED")
	}

	// 19.50, then 39.00 of a limit of 30.00: stopped
	s.pickup(t, false, 39000)
	if st := s.feeState(t); st.Locked || st.Stopped || len(st.Books) != 0 {
		t.Fatalf("19.50 of 30.00, under the first reminder at 21.00: %+v", st)
	}
	s.pickup(t, false, 39000)
	st := s.feeState(t)
	if !st.Locked || !st.Stopped || len(st.Books) != 1 || st.Books[0] != (app.FeeStateBook{Currency: "PHP", Due: 3900, Limit: 3000, Level: 2,
		Locked: true, LockWhy: "limit"}) {
		t.Fatalf("39.00 of 30.00: %+v", st)
	}
	if got, want := feeEvents(t, s.merchantID), []string{"locked:limit"}; !slices.Equal(got, want) {
		t.Fatalf("what happened: %v, want %v", got, want)
	}
	// everyone of the merchant's knows from the sign-in
	if owner.FeeLockIn(s.branchID) != nil || owner.FeeLockAll() != nil {
		t.Fatal("the owner signed in before the merchant was stopped")
	}
	u := hireOwner(t, s.store)
	if l := u.FeeLockIn(s.branchID); l == nil || l.Due != 3900 || l.Limit != 3000 || l.Why != "limit" || l.Currency != "PHP" ||
		u.FeeLockAll() == nil || u.FeeLockOf(s.merchantID) == nil {
		t.Fatalf("the owner's sign-in: %+v", l)
	}

	// customers find the store not taking orders, and are not told why;
	// the mall does not list it
	inMall("stopped", false)
	_, phone := customer(t)
	item := s.goods(t, uniq("g"), 10000)
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}}}, phone)
	wantCode(t, err, "STORE_CLOSED")
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	if !sf.Branch.Paused {
		t.Fatal("the storefront of a stopped merchant takes orders")
	}
	// its people begin nothing new: no table
	_, err = a.OpenTable(ctx, newTable, 2, nil, s.staff)
	wantCode(t, err, "FEE_LOCKED")
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Status != 402 {
		t.Fatalf("a new table at a stopped merchant: %v", err)
	}
	// what was there goes on: the open table adds, the order in hand is
	// handed over and charged like any other
	bill, err := a.AddBatch(ctx, acc.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: item, Qty: 1}), s.staff)
	noErr(t, err)
	checked(t, "added at a table open before", bill.Order.ID)
	inHand = finishPickup(t, inHand, s.staff)
	checked(t, "an order in hand finished", inHand.ID)
	s.book(t, "the order in hand is charged", feeAccts{Due: 5850, Charged: -5850})

	// taken off in part: under the limit, and still stopped
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: 4000, Note: "活动减免"}, uniq("w"))
	noErr(t, err)
	if st := s.feeState(t); !st.Locked || st.Books[0].Due != 1850 {
		t.Fatalf("18.50 of 30.00 after a part was taken off: %+v", st)
	}

	// let through: too long is refused, an hour is given
	_, err = a.SetFeePass(ctx, admin, s.merchantID, app.FeePassInput{Until: time.Now().Add(8 * 24 * time.Hour), Note: "银行慢"})
	wantCode(t, err, "FEE_PASS_LONG")
	_, err = a.SetFeePass(ctx, admin, s.merchantID, app.FeePassInput{Until: time.Now().Add(time.Hour)})
	wantCode(t, err, "VALIDATION")
	until := time.Now().Add(time.Hour)
	noErr(t, a.RunJobs(ctx))
	texts := feeTexts(t)
	sum, err := a.SetFeePass(ctx, admin, s.merchantID, app.FeePassInput{Until: until, Note: "银行慢"})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if got := texts[s.branchID]; len(got) != 1 || !strings.Contains(got[0], "临时放行到") || strings.Contains(got[0], "银行慢") {
		t.Fatalf("the store is told until when, not the platform's reason (review d70f746 B44-4): %q", got)
	}
	if sum.Locked || !sum.Stopped || sum.PassUntil == nil || sum.PassNote != "银行慢" || !sum.Books[0].Locked {
		t.Fatalf("let through: %+v", sum)
	}
	// the store sees that it is let through, not the platform's note
	mine, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	if mine.Locked || !mine.Stopped || mine.PassUntil == nil || mine.PassNote != "" || mine.PassBy != "" {
		t.Fatalf("let through, as the store reads it: %+v", mine)
	}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}}}, phone)
	noErr(t, err)
	_, err = a.OpenTable(ctx, newTable, 2, nil, s.staff)
	noErr(t, err)
	inMall("let through", true)
	// ended by the platform: stopped again
	_, err = a.EndFeePass(ctx, admin, s.merchantID)
	noErr(t, err)
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}}}, phone)
	wantCode(t, err, "STORE_CLOSED")
	// given again, and its time comes: stopped again by itself
	_, err = a.SetFeePass(ctx, admin, s.merchantID, app.FeePassInput{Until: until, Note: "再等一天"})
	noErr(t, err)
	n, err := a.FeeWatchMerchant(ctx, s.merchantID, until.Add(time.Minute))
	noErr(t, err)
	if st := s.feeState(t); n != 1 || !st.Locked || st.PassUntil != nil {
		t.Fatalf("the pass ran out: %d changed, %+v", n, st)
	}
	if got, want := feeEvents(t, s.merchantID), []string{"locked:limit", "pass", "pass_off", "pass", "pass_end"}; !slices.Equal(got, want) {
		t.Fatalf("what happened: %v, want %v", got, want)
	}

	// all of it taken off: it works again
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: 1850, Note: "全部减免"}, uniq("w"))
	noErr(t, err)
	if st := s.feeState(t); st.Locked || st.Stopped || len(st.Books) != 0 {
		t.Fatalf("nothing owed: %+v", st)
	}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}}}, phone)
	noErr(t, err)
	if got := feeEvents(t, s.merchantID); got[len(got)-1] != "unlocked:paid" {
		t.Fatalf("what happened: %v", got)
	}
	s.book(t, "at the end", feeAccts{Due: 0, Charged: -5850, Waived: 5850})
	walletClean(t)
}

// The limit of a currency (§4.4): none set, nobody is stopped; set below
// what a merchant owes, it is told and given three days; raised, a merchant
// under it works again. The oldest unpaid fee may stand so many days, with
// two reminders before; what is too little is left alone.
func TestPlatformFeeLimitAndStanding(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	b, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: 3.139, Lng: 101.6869, Address: "Kuala Lumpur",
		Region: &app.Region{CountryCode: "MY", Country: "Malaysia"}})
	noErr(t, err)
	if b.Currency != "MYR" {
		t.Fatalf("the store keeps %s", b.Currency)
	}
	limit := func(limit int64, days int, small int64) {
		t.Helper()
		_, err := a.SaveFeeLimit(ctx, admin, "MYR", app.FeeLimitInput{Limit: limit, Warn1: 70, Warn2: 90, OverdueDays: days, Small: small})
		noErr(t, err)
	}
	// however an earlier run left it: no limit that stops anyone
	limit(100000000, 0, 0)
	t.Cleanup(func() { limit(100000000, 0, 0) })
	state := func() app.FeeStateBook {
		t.Helper()
		st, err := a.FeeStateOf(ctx, s.branchID)
		noErr(t, err)
		if len(st.Books) == 0 {
			return app.FeeStateBook{}
		}
		return st.Books[0]
	}
	book := func() feeAccts { return feeBookOf(t, s.merchantID, "MYR") }

	// two orders of 390.00: 39.00 owed
	s.pickup(t, false, 39000)
	first := time.Now()
	s.pickup(t, false, 39000)
	if k := book(); k.Due != 3900 {
		t.Fatalf("owed %+v", k)
	}
	// a limit of 30.00 is set: over it, told, three days given
	limit(3000, 0, 0)
	k := state()
	if k.Locked || k.GraceUntil == nil || k.Limit != 3000 || k.Level != 2 {
		t.Fatalf("a limit set below what is owed: %+v", k)
	}
	if d := time.Until(*k.GraceUntil); d < 71*time.Hour || d > 73*time.Hour {
		t.Fatalf("the days given: %s", d)
	}
	if n, err := a.FeeWatchMerchant(ctx, s.merchantID, time.Now().Add(71*time.Hour)); err != nil || n != 0 || state().Locked {
		t.Fatalf("before the three days are over: %d %v", n, err)
	}
	// a fee booked meanwhile does not stop it early either
	s.pickup(t, false, 13000)
	if k := state(); k.Locked || k.Due != 4550 {
		t.Fatalf("a fee booked in the three days: %+v", k)
	}
	if n, err := a.FeeWatchMerchant(ctx, s.merchantID, time.Now().Add(73*time.Hour)); err != nil || n != 1 {
		t.Fatalf("the three days are over: %d %v", n, err)
	}
	if k := state(); !k.Locked || k.LockWhy != "limit" || k.GraceUntil != nil {
		t.Fatalf("the three days are over: %+v", k)
	}
	// raised above what it owes: it works again without paying
	limit(10000, 0, 0)
	if k := state(); k != (app.FeeStateBook{}) {
		t.Fatalf("under a higher limit, 45.50 of 100.00 says nothing: %+v", k)
	}
	if got, want := feeEvents(t, s.merchantID), []string{"limit_down", "locked:limit", "unlocked:limit_up"}; !slices.Equal(got, want) {
		t.Fatalf("what happened: %v, want %v", got, want)
	}

	// the oldest fee may stand 60 days; 10.00 or less is left alone
	limit(10000, 60, 1000)
	day := func(n int) time.Time { return first.Add(time.Duration(n)*24*time.Hour + time.Hour) }
	watch := func(n int) int {
		t.Helper()
		k, err := a.FeeWatchMerchant(ctx, s.merchantID, day(n))
		noErr(t, err)
		return k
	}
	if n := watch(44); n != 0 || state().LateLeft != nil {
		t.Fatalf("day 44: %d %+v", n, state())
	}
	if n := watch(45); n != 1 {
		t.Fatalf("day 45, 15 days left: %d", n)
	}
	if n := watch(50); n != 0 {
		t.Fatalf("day 50, told once: %d", n)
	}
	if n := watch(55); n != 1 {
		t.Fatalf("day 55, 5 days left: %d", n)
	}
	if n := watch(59); n != 0 || state().Locked {
		t.Fatalf("day 59: %d %+v", n, state())
	}
	if n := watch(60); n != 1 {
		t.Fatalf("day 60: %d", n)
	}
	if k := state(); !k.Locked || k.LockWhy != "overdue" || k.Due != 4550 {
		t.Fatalf("day 60: %+v", k)
	}
	// a part received: still stopped, although the oldest fees are paid
	_, err = a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "MYR", Amount: 3900, Method: "bank", Note: "银行到账"}, uniq("r"))
	noErr(t, err)
	if k := state(); !k.Locked || k.Due != 650 {
		t.Fatalf("a part received: %+v", k)
	}
	_, err = a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "MYR", Amount: 650, Method: "bank", Note: "银行到账"}, uniq("r"))
	noErr(t, err)
	if k := state(); k.Locked {
		t.Fatalf("paid off: %+v", k)
	}
	if got, want := feeEvents(t, s.merchantID), []string{"limit_down", "locked:limit", "unlocked:limit_up", "late1", "late2", "locked:overdue",
		"unlocked:paid"}; !slices.Equal(got, want) {
		t.Fatalf("what happened: %v, want %v", got, want)
	}
	// 6.50 owed, under 10.00: never stopped for standing
	s.pickup(t, false, 13000)
	if n, err := a.FeeWatchMerchant(ctx, s.merchantID, time.Now().Add(400*24*time.Hour)); err != nil || n != 0 || state().Locked {
		t.Fatalf("6.50 standing 400 days: %d %v %+v", n, err, state())
	}
	if k := book(); k != (feeAccts{Due: 650, Charged: -5200, Received: 4550}) {
		t.Fatalf("the book at the end: %+v", k)
	}

	// the platform's page lists the limit, and a currency without one
	board, err := a.FeeLimits(ctx)
	noErr(t, err)
	i := slices.IndexFunc(board.Limits, func(l app.FeeLimit) bool { return l.Currency == "MYR" })
	if i < 0 || board.Limits[i].Limit != 10000 || board.Limits[i].OverdueDays != 60 || board.Limits[i].Small != 1000 || board.Limits[i].Books < 1 {
		t.Fatalf("the limits: %+v", board.Limits)
	}
	if j := slices.IndexFunc(board.Missing, func(l app.FeeLimit) bool { return l.Currency == "PHP" }); j < 0 ||
		board.Missing[j].Limit != 200000 || board.Missing[j].Small != 10000 {
		t.Fatalf("pesos have no limit in the tests, and 2,000.00 is suggested: %+v", board.Missing)
	}
	_, err = a.SaveFeeLimit(ctx, admin, "MYR", app.FeeLimitInput{Limit: 1000, Warn1: 90, Warn2: 70})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveFeeLimit(ctx, admin, "MYR", app.FeeLimitInput{Limit: 1000, Warn1: 70, Warn2: 90, Small: 1000})
	wantCode(t, err, "VALIDATION")

	// a merchant that owes is not deleted (§4.13)
	noErr(t, a.SuspendMerchant(ctx, admin, s.merchantID, "test"))
	var name string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM merchants WHERE id=$1`, s.merchantID).Scan(&name))
	wantCode(t, a.DeleteMerchant(ctx, admin, s.merchantID, name), "FEE_OWED")
	noErr(t, a.ResumeMerchant(ctx, admin, s.merchantID))
	walletClean(t)
}

// §13.5: a site on which no limit was ever set begins with the limits the
// design suggests (cmd/admin calls this when it makes the administrator);
// where the platform has set a limit, nothing is added or changed. A store
// that owes its new limit already is told and given three days: it is
// never stopped by the limits arriving.
//
//	a mall order of 40,400.00: fee 40,400.00 × 5% = 2,020.00, over 2,000.00
//	a mall order of 10,000.00: fee 10,000.00 × 5% = 500.00, a quarter of it
//
// The limits are the whole test database's, so everything is done in one
// transaction that is rolled back: pesos stay without a limit for the
// other tests.
func TestPlatformFeeLimitsBegin(t *testing.T) {
	over, under := plainFeeStore(t, nil), plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	over.pickup(t, false, 4040000)
	under.pickup(t, false, 1000000)
	if o, u := feeBookOf(t, over.merchantID, "PHP").Due, feeBookOf(t, under.merchantID, "PHP").Due; o != 202000 || u != 50000 {
		t.Fatalf("owed before: %d and %d", o, u)
	}
	admin := adminActor(t)
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	// as on a site that was just made: no limit at all
	_, err = tx.Exec(ctx, `DELETE FROM fee_limits`)
	noErr(t, err)
	limits := func() (out []app.FeeLimit, by []int64) {
		t.Helper()
		rows, err := tx.Query(ctx, `SELECT currency, limit_amount, warn1_pct, warn2_pct, overdue_days, small_amount, COALESCE(updated_by, 0)
			FROM fee_limits ORDER BY currency`)
		noErr(t, err)
		defer rows.Close()
		for rows.Next() {
			var l app.FeeLimit
			var b int64
			noErr(t, rows.Scan(&l.Currency, &l.Limit, &l.Warn1, &l.Warn2, &l.OverdueDays, &l.Small, &b))
			out, by = append(out, l), append(by, b)
		}
		noErr(t, rows.Err())
		return out, by
	}
	events := func(merchantID int64) []string {
		t.Helper()
		var out []string
		rows, err := tx.Query(ctx, `SELECT kind FROM fee_events WHERE merchant_id = $1 ORDER BY id`, merchantID)
		noErr(t, err)
		defer rows.Close()
		for rows.Next() {
			var k string
			noErr(t, rows.Scan(&k))
			out = append(out, k)
		}
		noErr(t, rows.Err())
		return out
	}

	// in the name of an administrator of the platform, not of anyone
	_, err = app.BeginFeeLimitsTx(ctx, tx, uniq("nobody"))
	wantCode(t, err, "NOT_FOUND")
	if l, _ := limits(); len(l) != 0 {
		t.Fatalf("limits without an administrator: %+v", l)
	}
	got, err := app.BeginFeeLimitsTx(ctx, tx, " Admin-AppTest ")
	noErr(t, err)
	want := []app.FeeLimit{
		{Currency: "MYR", Limit: 15000, Warn1: 70, Warn2: 90, OverdueDays: 60, Small: 1000},
		{Currency: "PHP", Limit: 200000, Warn1: 70, Warn2: 90, OverdueDays: 60, Small: 10000},
		{Currency: "SGD", Limit: 5000, Warn1: 70, Warn2: 90, OverdueDays: 60, Small: 300},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the limits a site begins with: %+v", got)
	}
	if l, by := limits(); !slices.Equal(l, want) || !slices.Equal(by, []int64{admin.ID, admin.ID, admin.ID}) {
		t.Fatalf("as written: %+v by %v", l, by)
	}

	// 2,020.00 owed under a limit of 2,000.00 that was not there a moment ago: told, three days, not stopped
	var grace, locked *time.Time
	var warned int
	var now time.Time
	noErr(t, tx.QueryRow(ctx, `SELECT grace_until, locked_at, warned, now() FROM fee_book_states WHERE merchant_id = $1 AND currency = 'PHP'`,
		over.merchantID).Scan(&grace, &locked, &warned, &now))
	if locked != nil || grace == nil || grace.Sub(now) != 3*24*time.Hour || warned != 2 {
		t.Fatalf("2,020.00 owed as the limits arrive: stopped %v, until %v (now %v), reminded %d", locked, grace, now, warned)
	}
	if got := events(over.merchantID); !slices.Equal(got, []string{"limit_down"}) {
		t.Fatalf("what the store that owes 2,020.00 was told: %v", got)
	}
	// 500.00 owed: nothing to say
	if got := events(under.merchantID); len(got) != 0 {
		t.Fatalf("what the store that owes 500.00 was told: %v", got)
	}

	// once more: the limits are there, nothing is written or said again
	got, err = app.BeginFeeLimitsTx(ctx, tx, "admin-apptest")
	noErr(t, err)
	if l, _ := limits(); len(got) != 0 || !slices.Equal(l, want) || len(events(over.merchantID)) != 1 {
		t.Fatalf("the second time: %+v, %+v", got, l)
	}
	// the platform changed one limit and has none for the other currencies: all of it stays
	_, err = tx.Exec(ctx, `DELETE FROM fee_limits WHERE currency <> 'SGD'`)
	noErr(t, err)
	_, err = tx.Exec(ctx, `UPDATE fee_limits SET limit_amount = 8000 WHERE currency = 'SGD'`)
	noErr(t, err)
	got, err = app.BeginFeeLimitsTx(ctx, tx, "admin-apptest")
	noErr(t, err)
	if l, _ := limits(); len(got) != 0 || len(l) != 1 || l[0].Currency != "SGD" || l[0].Limit != 8000 {
		t.Fatalf("where the platform set a limit: %+v, %+v", got, l)
	}

	noErr(t, tx.Rollback(ctx))
	// nothing of it stayed: pesos have no limit, and the store that owes 2,020.00 was never told
	board, err := a.FeeLimits(ctx)
	noErr(t, err)
	if slices.ContainsFunc(board.Limits, func(l app.FeeLimit) bool { return l.Currency == "PHP" }) ||
		len(feeEvents(t, over.merchantID)) != 0 {
		t.Fatalf("after the test: %+v, %v", board.Limits, feeEvents(t, over.merchantID))
	}
	walletClean(t)
}

// W69 and FW13: the hourly check finds a state that does not follow its
// book, and an order placed while the merchant was stopped.
func TestPlatformFeeLockChecks(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	s.ownFeeLimit(t, 3000)
	s.pickup(t, false, 39000)
	o := s.pickup(t, false, 39000)
	if st := s.feeState(t); !st.Locked {
		t.Fatalf("39.00 of 30.00: %+v", st)
	}
	walletClean(t)
	finds := func(step string, rules ...string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		for _, rule := range rules {
			if !slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, rule) }) {
				t.Fatalf("%s: no %s in %v", step, rule, bad)
			}
		}
	}
	var since time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT locked_at FROM fee_book_states WHERE merchant_id=$1`, s.merchantID).Scan(&since))

	// owes its limit and more, and is not stopped
	tamper(t, `UPDATE fee_book_states SET locked_at = NULL, lock_why = '' WHERE merchant_id=$1`, s.merchantID)
	finds("over the limit and working", fmt.Sprintf("W69 merchant %d (PHP) owes 3900, its limit is 3000, and it is not stopped", s.merchantID))
	tamper(t, `UPDATE fee_book_states SET locked_at = $2, lock_why = 'limit' WHERE merchant_id=$1`, s.merchantID, since)
	// stopped, and owes nothing
	tamper(t, `UPDATE wallet_accounts SET balance = 0 WHERE kind = 'fee_due' AND merchant_id=$1`, s.merchantID)
	finds("stopped and owing nothing", fmt.Sprintf("W69 merchant %d (PHP) is stopped for its fees (limit) and owes 0", s.merchantID), "W63")
	tamper(t, `UPDATE wallet_accounts SET balance = 3900 WHERE kind = 'fee_due' AND merchant_id=$1`, s.merchantID)
	// an order placed after it was stopped
	tamper(t, `UPDATE fee_book_states SET locked_at = locked_at - interval '1 hour' WHERE merchant_id=$1`, s.merchantID)
	finds("an order while stopped", fmt.Sprintf("FW13 order %d was placed", o.ID))
	// not one when the platform was letting the merchant through then
	tamper(t, `INSERT INTO fee_events (merchant_id, currency, kind, until, at)
		VALUES ($1, 'PHP', 'pass', now() + interval '1 hour', now() - interval '50 minutes')`, s.merchantID)
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	if slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, "FW13") }) {
		t.Fatalf("orders placed while the merchant was let through: %v", bad)
	}
	tamper(t, `DELETE FROM fee_events WHERE merchant_id=$1 AND kind = 'pass'`, s.merchantID)
	tamper(t, `UPDATE fee_book_states SET locked_at = $2 WHERE merchant_id=$1`, s.merchantID, since)
	checked(t, "put back", o.ID)
	walletClean(t)
}
