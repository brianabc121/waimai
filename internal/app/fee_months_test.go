package app_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// journalsTo dates the store's journals written after one (0: all) to a
// moment of the month so many months ago by Manila's clock, as if they had
// been written then, and answers the last one: at is an interval from the
// month's first moment, below 0 from its last.
func journalsTo(t *testing.T, branchID, after int64, monthsAgo int, at string) (last int64) {
	t.Helper()
	tamper(t, `UPDATE wallet_journals SET created_at = (date_trunc('month', now() AT TIME ZONE 'Asia/Manila') - make_interval(months => $3)
			+ CASE WHEN $4::interval < '0' THEN interval '1 month' ELSE interval '0' END + $4::interval) AT TIME ZONE 'Asia/Manila'
		WHERE branch_id = $1 AND id > $2`, branchID, after, monthsAgo, at)
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT max(id) FROM wallet_journals WHERE branch_id = $1`, branchID).Scan(&last))
	return last
}

// Sample B-S96 (docs/BALANCE_CHECK.md): the months of a fee book that are
// over are added up once and kept (docs/RECOMPUTE_DESIGN.md CF9). The store
// of B-S73: one rice 120.00 and two noodles 130.00, packaging 10.00, 390.00;
// 5% in the mall, 0.5% on the store's own page. By hand:
//
//	two months ago   A in the mall 390.00 × 5% = 19.50; B on the own page 390.00 × 0.5% = 1.95;
//	                 10.00 paid at the month's last moment      19.50 + 1.95 − 10.00 = 11.45
//	last month       A's rice given back at its first moment, 120.00 × 5% = 6.00;
//	                 1.50 taken off by the platform             11.45 − 6.00 − 1.50 = 3.95
//	this month       C in the mall 19.50; B's rice given back,
//	                 270.00 × 0.5% = 1.35, 1.95 − 1.35 = 0.60   3.95 + 19.50 − 0.60 = 22.85
func TestBalanceSampleBS96_FeeMonthsKept(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	owner, admin, acc := hireOwner(t, s.store), adminActor(t), feePayAccount(t)
	riceBack := func(o *app.Order) {
		t.Helper()
		var rice int64
		for _, it := range o.Items {
			if it.ItemID == s.rice {
				rice = it.ID
			}
		}
		_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Method: "cash", Lines: refundLines(rice, 1), ReasonKind: "customer", Reason: "x"},
			ownerOf(t, s.branchID))
		noErr(t, err)
	}
	A := s.deliver(t, s.order(t, false, s.basket()))
	B := s.deliver(t, s.order(t, true, s.basket()))
	last := journalsTo(t, s.branchID, 0, 2, "9 days")
	p := s.say(t, owner, acc.ID, 1000)
	_, err := a.ConfirmFeePayment(ctx, admin, p.ID, 0, "", uniq("ok"))
	noErr(t, err)
	last = journalsTo(t, s.branchID, last, 2, "-1 microsecond")
	riceBack(A)
	last = journalsTo(t, s.branchID, last, 1, "0")
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: 150, Note: "开业优惠"}, uniq("w"))
	noErr(t, err)
	journalsTo(t, s.branchID, last, 1, "20 days")
	C := s.deliver(t, s.order(t, false, s.basket()))
	riceBack(B)
	for i, o := range []*app.Order{A, B, C} {
		checked(t, fmt.Sprintf("B-S96 order %d", i+1), o.ID)
	}

	month := func(ago int) (m string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT to_char(date_trunc('month', now() AT TIME ZONE 'Asia/Manila') - make_interval(months => $1), 'YYYY-MM')`, ago).Scan(&m))
		return m
	}
	want := []app.FeeStatement{
		{Month: month(0), Currency: "PHP", Opening: 395, Charged: 1950, Returned: 60, Closing: 2285, Open: true,
			Sources: []app.FeeBySource{{Source: "mall", Orders: 1, Fee: 1950}}},
		{Month: month(1), Currency: "PHP", Opening: 1145, Returned: 600, Waived: 150, Closing: 395, Sources: []app.FeeBySource{}},
		{Month: month(2), Currency: "PHP", Opening: 0, Charged: 2145, Paid: 1000, Closing: 1145,
			Sources: []app.FeeBySource{{Source: "mall", Orders: 1, Fee: 1950}, {Source: "web", Orders: 1, Fee: 195}}},
	}
	say := func(step string) {
		t.Helper()
		got, err := a.FeeStatements(ctx, s.branchID, "")
		noErr(t, err)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("B-S96 %s:\n got  %+v\n want %+v", step, got, want)
		}
	}
	due := acctOf(t, s.merchantID, "fee_due")
	kept := func() (out []string) {
		t.Helper()
		rows, err := a.DB.Query(ctx, `SELECT to_char(month, 'YYYY-MM') || ' ' || kind || ' ' || source || ' ' || lines || ' ' || amount
			FROM fee_months WHERE account_id = $1 ORDER BY month, kind, source`, due)
		noErr(t, err)
		defer rows.Close()
		for rows.Next() {
			var l string
			noErr(t, rows.Scan(&l))
			out = append(out, l)
		}
		noErr(t, rows.Err())
		return out
	}
	check := func(step string, want int) []app.StoredFault {
		t.Helper()
		_, err := a.CheckStored(ctx, time.Now(), -1)
		noErr(t, err)
		all, err := a.StoredFaults(ctx)
		noErr(t, err)
		mine := slices.DeleteFunc(all, func(f app.StoredFault) bool { return f.Kind != "fee_month" || f.RefID != due })
		if len(mine) != want {
			t.Fatalf("B-S96 %s: %d kept amounts do not match, want %d: %+v", step, len(mine), want, mine)
		}
		return mine
	}

	say("added up live")
	if k := kept(); len(k) != 0 {
		t.Fatalf("kept before it was time: %q", k)
	}
	lines := []string{month(2) + " fee_charge mall 1 1950", month(2) + " fee_charge web 1 195", month(2) + " fee_pay  1 -1000",
		month(1) + " fee_return  1 -600", month(1) + " fee_waive  1 -150"}
	// a month is over an hour after its last moment: until then only the one before is kept, and the page adds
	// last month up live. The hour is set around now, as this runs in a month's first hour too (CI, 2027-01-01 00:53)
	var sofar float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT extract(epoch FROM now() AT TIME ZONE 'Asia/Manila' - date_trunc('month', now() AT TIME ZONE 'Asia/Manila'))::float8`).Scan(&sofar))
	t.Cleanup(app.SetFeeMonthGrace(time.Duration(sofar)*time.Second + time.Hour))
	_, err = a.CloseFeeMonths(ctx)
	noErr(t, err)
	if k := kept(); !slices.Equal(k, lines[:3]) {
		t.Fatalf("within the hour:\n got  %q\n want %q", k, lines[:3])
	}
	say("within the hour")
	app.SetFeeMonthGrace(0)
	_, err = a.CloseFeeMonths(ctx)
	noErr(t, err)
	if k := kept(); !slices.Equal(k, lines) {
		t.Fatalf("the months over:\n got  %q\n want %q", k, lines)
	}
	say("the two months over kept")
	check("the night after", 0)
	if n, err := a.CloseFeeMonths(ctx); err != nil || n != 0 {
		t.Fatalf("kept again: %d %v", n, err)
	}
	if sum, err := a.AdminFeeMerchant(ctx, s.merchantID); err != nil || sum.Books[0].Due != 2285 || sum.Books[0].MonthFee != 1890 ||
		!reflect.DeepEqual(sum.Books[0].Month, []app.FeeBySource{{Source: "mall", Orders: 1, Fee: 1950}, {Source: "web", Orders: 0, Fee: -60}}) {
		t.Fatalf("this month on the merchant's page: %+v %v", sum.Books[0], err)
	}

	// what is over moves on: a third month
	C2 := s.deliver(t, s.order(t, false, s.basket())) // 19.50 more this month
	want[0].Charged, want[0].Closing, want[0].Sources = 3900, 4235, []app.FeeBySource{{Source: "mall", Orders: 2, Fee: 3900}}
	checked(t, "B-S96 a fourth order", C2.ID)
	say("an order later")

	// somebody changes a kept amount: 10.00 more was charged two months ago
	_, err = a.DB.Exec(ctx, `UPDATE fee_months SET amount = amount + 1000 WHERE account_id = $1 AND kind = 'fee_charge' AND source = 'mall'`, due)
	noErr(t, err)
	if got, err := a.FeeStatements(ctx, s.branchID, ""); err != nil || got[2].Charged != 3145 || got[0].Closing != 5235 {
		t.Fatalf("the page reads the kept month: %+v %v", got, err)
	}
	f := check("changed", 1)[0]
	if f.Stored != "2950" || f.Live != "1950" || f.Part != month(2)+" fee_charge mall" || f.Currency != "PHP" {
		t.Fatalf("the fault: %+v", f)
	}
	say("found: read live again")
	if g := check("the next night", 1)[0]; g.ID != f.ID {
		t.Fatalf("the same fault twice: %+v %+v", f, g)
	}
	// and a count, and a month with a line too many
	_, err = a.DB.Exec(ctx, `UPDATE fee_months SET lines = 5 WHERE account_id = $1 AND kind = 'fee_waive'`, due)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO fee_months (account_id, month, kind, lines, amount) SELECT account_id, month, 'fee_adjust', 1, 5 FROM fee_months
		WHERE account_id = $1 AND kind = 'fee_waive'`, due)
	noErr(t, err)
	all := check("two more", 3)
	if all[1].Part != month(1)+" fee_adjust" || all[1].Stored != "5" || all[1].Live != "0" || all[2].Stored != "× 5" || all[2].Live != "× 1" {
		t.Fatalf("the faults: %+v", all)
	}
	say("still live")
	// looked at: added up again from the book
	n, err := a.FixStoredFaults(ctx, admin, []int64{all[0].ID, all[1].ID, all[2].ID})
	noErr(t, err)
	if k := kept(); n != 3 || !slices.Equal(k, lines) {
		t.Fatalf("put right: %d\n got  %q\n want %q", n, k, lines)
	}
	check("put right", 0)
	say("put right")
	walletClean(t)
}

// acctOf is a merchant's account of a kind in pesos.
func acctOf(t *testing.T, merchantID int64, kind string) (id int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM wallet_accounts WHERE merchant_id = $1 AND kind = $2 AND currency = 'PHP'`,
		merchantID, kind).Scan(&id))
	return id
}

// feeMonthsOverAll: of every fee book the tests of the package made, the
// months over are what the book says, and the newest month closes with what
// the merchant owes.
func feeMonthsOverAll(t *testing.T) {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.CloseFeeMonths(ctx)
	noErr(t, err)
	_, err = a.CheckStored(ctx, time.Now(), -1)
	noErr(t, err)
	all, err := a.StoredFaults(ctx)
	noErr(t, err)
	for _, f := range all {
		if f.Kind == "fee_month" {
			t.Errorf("a kept month is not the book's: %+v", f)
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT w.merchant_id, w.currency, w.balance FROM wallet_accounts w WHERE w.kind = 'fee_due' AND w.posting_seq > 0
		AND EXISTS (SELECT 1 FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id WHERE p.account_id = w.id AND j.created_at >= $1)`, pkgStart)
	noErr(t, err)
	type book struct {
		merchant int64
		currency string
		due      int64
	}
	var books []book
	for rows.Next() {
		var b book
		noErr(t, rows.Scan(&b.merchant, &b.currency, &b.due))
		books = append(books, b)
	}
	noErr(t, rows.Err())
	for _, b := range books {
		sts, err := a.AdminFeeStatements(ctx, b.merchant, b.currency)
		noErr(t, err)
		if len(sts) == 0 || sts[0].Closing != b.due {
			t.Errorf("merchant %d owes %d (%s), its statements close with %+v", b.merchant, b.due, b.currency, sts)
		}
	}
	t.Logf("%d fee books read", len(books))
}

// The kinds of journal the fee pages know are those the books let move what
// a merchant owes: a kind added to one and not to the other would be left
// out of a list, or of a month's statement.
func TestFeeLineKindsAreTheBooks(t *testing.T) {
	var kinds []string
	noErr(t, need(t).DB.QueryRow(context.Background(), `SELECT array_agg(journal_kind ORDER BY journal_kind) FROM wallet_journal_rules
		WHERE account_kind = 'fee_due'`).Scan(&kinds))
	want := slices.Sorted(slices.Values(app.FeeLineKinds))
	if !slices.Equal(kinds, want) {
		t.Fatalf("the books let %v move what a merchant owes, the pages know %v", kinds, want)
	}
}

// A page of fee lines is the newest that fit, whatever is asked for: each
// filter, page by page, against the lines picked one by one
// (docs/RECOMPUTE_DESIGN.md CF5).
func TestFeeLinePages(t *testing.T) {
	s, other := newFeeStore(t), newFeeStore(t)
	ctx, a := context.Background(), testApp
	owner, admin, acc := hireOwner(t, s.store), adminActor(t), feePayAccount(t)
	for i := range 3 {
		s.pickup(t, i%2 == 1, 10000+int64(i)*1000)
		other.pickup(t, false, 20000)
	}
	p := s.say(t, owner, acc.ID, 500)
	_, err := a.ConfirmFeePayment(ctx, admin, p.ID, 0, "", uniq("ok"))
	noErr(t, err)
	last := journalsTo(t, s.branchID, 0, 1, "3 days")
	s.pickup(t, false, 30000)
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: 50, Note: "开业优惠"}, uniq("w"))
	noErr(t, err)
	if last == 0 {
		t.Fatal("nothing was booked")
	}
	l, err := a.AdminFeeLines(ctx, app.FeeLineFilter{MerchantID: s.merchantID})
	noErr(t, err)
	if len(l.Lines) != 6 {
		t.Fatalf("%d lines", len(l.Lines))
	}
	inMonth := l.Lines[5].At.In(time.FixedZone("Manila", 8*3600)).Format("2006-01")
	read := func(name string, f app.FeeLineFilter, pick func(app.FeeLine) bool) {
		t.Helper()
		var want, got []int64
		for _, x := range l.Lines {
			if pick(x) {
				want = append(want, x.ID)
			}
		}
		f.MerchantID, f.Limit = s.merchantID, 2
		for range 5 {
			page, err := a.AdminFeeLines(ctx, f)
			noErr(t, err)
			for _, x := range page.Lines {
				got = append(got, x.ID)
			}
			if !page.More {
				break
			}
			f.Before = page.Lines[len(page.Lines)-1].ID
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: read %v, want %v", name, got, want)
		}
	}
	read("all", app.FeeLineFilter{}, func(app.FeeLine) bool { return true })
	read("charges", app.FeeLineFilter{Kind: "fee_charge"}, func(x app.FeeLine) bool { return x.Kind == "fee_charge" })
	read("payments", app.FeeLineFilter{Kind: "fee_pay"}, func(x app.FeeLine) bool { return x.Kind == "fee_pay" })
	read("pesos", app.FeeLineFilter{Currency: "PHP"}, func(app.FeeLine) bool { return true })
	read("dollars", app.FeeLineFilter{Currency: "USD"}, func(app.FeeLine) bool { return false })
	read("a month", app.FeeLineFilter{From: inMonth + "-01", To: inMonth + "-28"}, func(x app.FeeLine) bool { return x.JournalID <= last })
	read("a month's charges", app.FeeLineFilter{From: inMonth + "-01", To: inMonth + "-28", Kind: "fee_charge"},
		func(x app.FeeLine) bool { return x.JournalID <= last && x.Kind == "fee_charge" })
	// every merchant's: the newest of all, in order
	every, err := a.AdminFeeLines(ctx, app.FeeLineFilter{Limit: 8})
	noErr(t, err)
	var ids []int64
	rows, err := a.DB.Query(ctx, `SELECT p.id FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id WHERE w.kind = 'fee_due' ORDER BY p.id DESC LIMIT 8`)
	noErr(t, err)
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	noErr(t, rows.Err())
	var got []int64
	for _, x := range every.Lines {
		got = append(got, x.ID)
	}
	if !slices.Equal(got, ids) {
		t.Errorf("every merchant's: %v, want %v", got, ids)
	}
	if every.Lines[0].MerchantID != s.merchantID || !slices.ContainsFunc(every.Lines, func(x app.FeeLine) bool { return x.MerchantID == other.merchantID }) {
		t.Errorf("both merchants' lines: %+v", every.Lines)
	}
}

// The hourly check goes on from what an account held before the first
// posting it has not been over (docs/RECOMPUTE_DESIGN.md CF10): what is
// wrong with a new posting, or with the account, is found within the hour;
// what somebody changed in an old one by the daily check of everything.
func TestHourlyCheckGoesOnFromBefore(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	s.topupPaid(t, cust, s.big, "cash")
	var sinceJ, sinceP int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT max(id) FROM wallet_journals), (SELECT max(id) FROM wallet_postings)`).Scan(&sinceJ, &sinceP))
	s.topupPaid(t, cust, s.big, "cash")
	s.topupPaid(t, cust, s.big, "cash")
	acct := acctID(t, s.branchID, "stored_principal", cust)
	var ids []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(id ORDER BY seq) FROM wallet_postings WHERE account_id = $1`, acct).Scan(&ids))
	if len(ids) != 3 || ids[0] > sinceP || ids[1] <= sinceP {
		t.Fatalf("the account's postings %v, checked up to %d", ids, sinceP)
	}
	found := func(full bool) (rules []string) {
		t.Helper()
		j, p := sinceJ, sinceP
		if full {
			j, p = 0, 0
		}
		bad, err := a.CheckWalletSince(ctx, j, p)
		noErr(t, err)
		for _, b := range bad {
			if strings.Contains(b, fmt.Sprintf("account %d ", acct)) {
				rules = append(rules, strings.Fields(b)[0])
			}
		}
		return slices.Compact(rules)
	}
	both := []string{"W2", "W18"}
	for _, x := range []struct {
		name, bend, back string
		id               int64
		hourly, daily    []string
	}{
		{"nothing", `SELECT $1::bigint`, `SELECT $1::bigint`, acct, nil, nil},
		{"a new posting", `UPDATE wallet_postings SET amount = amount + 1 WHERE id = $1`, `UPDATE wallet_postings SET amount = amount - 1 WHERE id = $1`,
			ids[1], both, both},
		{"the newest posting's balance", `UPDATE wallet_postings SET balance_after = balance_after + 1 WHERE id = $1`,
			`UPDATE wallet_postings SET balance_after = balance_after - 1 WHERE id = $1`, ids[2], []string{"W18"}, []string{"W18"}},
		{"the account", `UPDATE wallet_accounts SET balance = balance + 1 WHERE id = $1`, `UPDATE wallet_accounts SET balance = balance - 1 WHERE id = $1`,
			acct, both, both},
		{"how many it has", `UPDATE wallet_accounts SET posting_seq = posting_seq + 1 WHERE id = $1`,
			`UPDATE wallet_accounts SET posting_seq = posting_seq - 1 WHERE id = $1`, acct, both, both},
		{"an old posting", `UPDATE wallet_postings SET amount = amount + 1 WHERE id = $1`, `UPDATE wallet_postings SET amount = amount - 1 WHERE id = $1`,
			ids[0], nil, both},
	} {
		tamper(t, x.bend, x.id)
		hourly, daily := found(false), found(true)
		tamper(t, x.back, x.id)
		if !slices.Equal(hourly, x.hourly) || !slices.Equal(daily, x.daily) {
			t.Errorf("%s changed: the hourly check says %v, want %v; the daily %v, want %v", x.name, hourly, x.hourly, daily, x.daily)
		}
	}
	walletClean(t)
}

// A store's ledger is what moved in its own accounts and, of its merchant's
// shared wallet, what was done there: the same rows and sums as picked by
// account, for every store the tests moved balances at.
func storeLedgersOverAll(t *testing.T) {
	t.Helper()
	ctx, a := context.Background(), testApp
	rows, err := a.DB.Query(ctx, `SELECT branch_id FROM wallet_journals WHERE branch_id IS NOT NULL AND created_at >= $1
		GROUP BY 1 ORDER BY max(id) DESC LIMIT 150`, pkgStart)
	noErr(t, err)
	var stores []int64
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		stores = append(stores, id)
	}
	noErr(t, rows.Err())
	lines, shared := 0, 0
	for _, id := range stores {
		l, err := a.WalletLedger(ctx, app.LedgerFilter{BranchID: id})
		noErr(t, err)
		var ids []int64
		var n int
		var in, out int64
		noErr(t, a.DB.QueryRow(ctx, `WITH x AS (SELECT p.id, p.amount FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				JOIN wallet_journals j ON j.id = p.journal_id JOIN branches b ON b.id = COALESCE(w.branch_id, j.branch_id)
				WHERE (w.branch_id = $1 OR (w.merchant_id IS NOT NULL AND j.branch_id = $1 AND left(w.kind, 4) <> 'fee_'
						AND left(w.kind, 3) <> 'mb_' AND left(w.kind, 3) <> 'tg_'))
					AND (j.created_at AT TIME ZONE b.timezone)::date BETWEEN $2::date - 30 AND $2::date + 1)
			SELECT COALESCE((SELECT array_agg(y.id ORDER BY y.id DESC) FROM (SELECT id FROM x ORDER BY id DESC LIMIT 300) y), '{}'), count(*),
				COALESCE(sum(amount) FILTER (WHERE amount > 0), 0), COALESCE(-sum(amount) FILTER (WHERE amount < 0), 0) FROM x`,
			id, time.Now().Format("2006-01-02")).Scan(&ids, &n, &in, &out))
		got := []int64{}
		for _, r := range l.Rows {
			got = append(got, r.PostingID)
			if r.MerchantID != 0 {
				shared++
			}
		}
		var gn int
		var gin, gout int64
		for _, x := range l.Totals {
			gn, gin, gout = gn+x.Count, gin+x.In, gout+x.Out
		}
		if !slices.Equal(got, ids) || gn != n || gin != in || gout != out || l.More != (n > 300) {
			t.Errorf("store %d: %d rows %d in %d out, want %d rows %d in %d out", id, gn, gin, gout, n, in, out)
		}
		lines += n
	}
	t.Logf("%d stores' ledgers, %d rows, %d of shared wallets", len(stores), lines, shared)
}
