package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Change kept as a balance, batch 2 (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4,
// §4.5, §4.9, §4.10; rules LQ13, LQ14 of docs/PRICING_CHECK.md and W61 of
// docs/BALANCE_CHECK.md; samples ZL-S8, ZL-S10, ZL-S11). Every number here
// was worked out by hand in those sections; never copy a number from the
// program's output into this file. Every step is checked.
//
// The store is ZL-S1's: an order of one 381.00 set to 马卡蒂 CBD is 381.00 +
// 49.00 = 430.00; notes of 50, 100, 200, 500 and 1,000; cash to the peso;
// one order stores at most 999.00.

// fixes counts the corrections written down for the order.
func fixes(t *testing.T, orderID int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM cash_change_fixes WHERE order_id=$1`, orderID).Scan(&n))
	return n
}

// lastSaid is the newest message of a kind the customer got: title and body.
func lastSaid(t *testing.T, customerID int64, key string) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT title || ' ' || body FROM customer_messages
		WHERE customer_id=$1 AND msg_key=$2 ORDER BY id DESC LIMIT 1`, customerID, key).Scan(&s))
	return s
}

func wantSays(t *testing.T, step, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Fatalf("%s: %q does not say %s", step, text, p)
		}
	}
}

// ZL-S8 (W61, LQ13, LQ16): the rider wrote down ₱1,000 handed over for
// 430.00, so 570.00 went into the balance; the customer really gave ₱500.
// Corrected before the cash is counted: 500.00 − 430.00 = 70.00 stored,
// 570.00 − 70.00 = 500.00 taken back.
func TestBalanceSampleZLS8_FixBeforeCount(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o := z.out(t, z.one(t, 100000, "credit"))
	o, err := z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S8 as the rider wrote it", o, 43000, 43000, 100000, 57000, 0, "credit")
	checked(t, "ZL-S8 as the rider wrote it", o.ID)
	cash := o.Cash.ID
	if c := z.held(t, z.rider1); c.Owed != 100000 {
		t.Fatalf("Rommel owes %d; hand-worked 430.00 + 570.00 = 1,000.00", c.Owed)
	}

	// what the correction would come to, and nothing done
	p, err := a.PreviewChangeFix(ctx, cash, app.ChangeFixInput{Given: 50000, ChangeTo: "credit"})
	noErr(t, err)
	if p.Given != 50000 || p.Back != 0 || p.Store != 7000 || p.Moved != -50000 || p.Lost != 0 || p.Balance != 57000 {
		t.Fatalf("the preview %+v; hand-worked 70.00 stored, 500.00 taken back of the 570.00 held, nothing lost", p)
	}
	if fixes(t, o.ID) != 0 || changeJournals(t, o.ID) != 1 || storedAt(t, z.cust, z.branchID).Principal != 57000 ||
		customerMessages(t, z.cust, "store_change_fixed") != 0 {
		t.Fatal("ZL-S8: the preview did something")
	}
	// what is asked of a correction
	for _, in := range []app.ChangeFixInput{
		{Given: 50000, ChangeTo: "credit"},                          // no reason
		{Given: 50000, ChangeTo: "credit", Reason: "other"},         // other, and no word why
		{Given: 50000, ChangeTo: "wallet", Reason: "customer_gave"}, // no such way
		{Given: 40000, ChangeTo: "cash", Reason: "customer_gave"},   // less than was due: settled as a short order
		{Given: -1, ChangeTo: "cash", Reason: "customer_gave"},      // not an amount
		{Given: 50000, ChangeTo: "credit", Reason: "customer_gave", Note: strings.Repeat("字", 201)},
	} {
		_, err := a.FixChange(ctx, cash, uniq("k"), in, z.staff)
		wantCode(t, err, "VALIDATION")
	}
	_, err = a.FixChange(ctx, cash, "", app.ChangeFixInput{Given: 50000, ChangeTo: "credit", Reason: "customer_gave"}, z.staff)
	wantCode(t, err, "VALIDATION")
	// the same as written down is no correction
	_, err = a.FixChange(ctx, cash, uniq("k"), app.ChangeFixInput{Given: 100000, ChangeTo: "credit", Reason: "rider_typo"}, z.staff)
	wantCode(t, err, "CHANGE_FIX_SAME")
	checked(t, "ZL-S8 nothing corrected yet", o.ID)

	// corrected: 500.00 handed over, 70.00 stored, 500.00 taken back
	key := uniq("k")
	in := app.ChangeFixInput{Given: 50000, ChangeTo: "credit", Reason: "customer_gave", Note: "顾客来电说只给了 500"}
	f, err := a.FixChange(ctx, cash, key, in, z.staff)
	noErr(t, err)
	if f.Moved != -50000 || f.Lost != 0 || f.Store != 7000 || f.Back != 0 || f.Cash == nil || f.Cash.ChangeFixes != 1 ||
		f.Cash.ChangeLost != 0 {
		t.Fatalf("corrected %+v (%+v); hand-worked 500.00 taken back, 70.00 stored", f, f.Cash)
	}
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	wantCash(t, "ZL-S8 corrected", o, 43000, 43000, 50000, 7000, 0, "credit")
	if c := o.TenderChange; c == nil || !c.Fixed || c.Store != 7000 || c.Given == nil || *c.Given != 50000 {
		t.Fatalf("the order's change after the correction: %+v", o.TenderChange)
	}
	checked(t, "ZL-S8 corrected", o.ID)
	// the books: the customer's principal 570.00 − 500.00 = 70.00, the store's side −70.00
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 7000 || b.Balance != 7000 {
		t.Fatalf("the customer holds %+v; hand-worked 70.00", b)
	}
	wantBooks(t, "ZL-S8 corrected", storeBooks(t, z.branchID), map[string]int64{"store_change": -7000})
	if changeJournals(t, o.ID) != 2 || fixes(t, o.ID) != 1 || customerMessages(t, z.cust, "store_change_fixed") != 1 {
		t.Fatalf("%d journals, %d corrections, %d messages; hand-worked 2, 1, 1", changeJournals(t, o.ID), fixes(t, o.ID),
			customerMessages(t, z.cust, "store_change_fixed"))
	}
	wantSays(t, "ZL-S8 the customer is told", lastSaid(t, z.cust, "store_change_fixed"), "₱70", "₱570", "₱500", "₱430")
	if d := auditOf(t, o.ID, "cash.change_fixed"); d["reason"] != "customer_gave" || d["moved"] != float64(-50000) ||
		d["was_in"] != float64(57000) || d["change_in"] != float64(7000) {
		t.Fatalf("the audit %v", d)
	}
	// the same tap again does nothing more
	f2, err := a.FixChange(ctx, cash, key, in, z.staff)
	noErr(t, err)
	if f2.Moved != -50000 || fixes(t, o.ID) != 1 || changeJournals(t, o.ID) != 2 || storedAt(t, z.cust, z.branchID).Principal != 7000 {
		t.Fatal("ZL-S8: one tap corrected twice")
	}
	rows, err := a.ChangeFixes(ctx, cash)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Seq != 1 || rows[0].GivenFrom == nil || *rows[0].GivenFrom != 100000 || rows[0].GivenTo != 50000 ||
		rows[0].InFrom != 57000 || rows[0].InTo != 7000 || rows[0].Lost != 0 || rows[0].WayTo != "credit" || rows[0].By == "" {
		t.Fatalf("the corrections listed: %+v", rows)
	}

	// LQ16 Rommel owes 430.00 + 70.00 = 500.00: the note the customer gave
	if c := z.held(t, z.rider1); c.Owed != 50000 || c.Pending != 1 {
		t.Fatalf("Rommel holds %+v; hand-worked 430.00 + 70.00 = 500.00", c)
	}
	r := z.recon(t)
	if r.Total != 43000 || r.Cash.ChangeTaken != 7000 || r.Cash.ChangePending != 7000 || r.Stored.ChangeIn != 7000 ||
		r.Stored.ChangeCount != 1 {
		t.Fatalf("the day after the correction: total %d cash %+v stored %+v; hand-worked takings 430.00, 70.00 of change", r.Total,
			r.Cash, r.Stored)
	}
	h, err := a.HandIn(ctx, z.branchID, z.rider1, uniq("k"), app.HandInInput{Returned: 50000}, z.staff)
	noErr(t, err)
	if h.Owed != 50000 || h.Count != 1 {
		t.Fatalf("handed in %+v; hand-worked 500.00", h)
	}
	if r := z.recon(t); r.Cash.Expected != 50000 || r.Cash.ChangeIn != 7000 || r.Cash.RiderReturned != 43000 {
		t.Fatalf("the drawer %+v; hand-worked 430.00 + 70.00 = 500.00", r.Cash)
	}
	checked(t, "ZL-S8 handed in", o.ID)
	// counted: no more corrections, not even looked at
	_, err = a.FixChange(ctx, cash, uniq("k"), app.ChangeFixInput{Given: 100000, ChangeTo: "credit", Reason: "rider_typo"}, z.staff)
	wantCode(t, err, "CHANGE_FIX_CLOSED")
	_, err = a.PreviewChangeFix(ctx, cash, app.ChangeFixInput{Given: 100000, ChangeTo: "credit"})
	wantCode(t, err, "CHANGE_FIX_CLOSED")
	if fixes(t, o.ID) != 1 || storedAt(t, z.cust, z.branchID).Principal != 7000 {
		t.Fatal("ZL-S8: corrected after the cash was counted")
	}
	checked(t, "ZL-S8 counted", o.ID)
	walletClean(t)
}

// ZL-S8, the customer spent some of it meanwhile (W61, LQ13): of the 570.00
// stored by mistake they paid a 415.50 order; 154.50 is left. Corrected to
// ₱500 handed over, 70.00 is to stay and 500.00 to come back: only 154.50
// can. 570.00 − 154.50 = 415.50 stays stored, 415.50 − 70.00 = 345.50 of it
// the rider's to make good: they owe 430.00 + 415.50 = 845.50 and hold 500.00.
func TestBalanceSampleZLS8_SpentMeanwhile(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o := z.out(t, z.one(t, 100000, "credit"))
	o, err := z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	wantCash(t, "as the rider wrote it", o, 43000, 43000, 100000, 57000, 0, "credit")
	// the next order, 366.50 + 49.00 = 415.50, from the balance: 570.00 − 415.50 = 154.50 left
	set366 := z.item(t, "set36650", 36650)
	o2, err := z.place(t, 0, "", true, app.QuoteLineInput{ItemID: set366, Qty: 1})
	noErr(t, err)
	if o2.CreditPaid != 41550 || storedAt(t, z.cust, z.branchID).Principal != 15450 {
		t.Fatalf("the next order took %d, %d left; hand-worked 415.50 and 154.50", o2.CreditPaid, storedAt(t, z.cust, z.branchID).Principal)
	}
	checked(t, "ZL-S8 the next order from the balance", o2.ID)

	in := app.ChangeFixInput{Given: 50000, ChangeTo: "credit", Reason: "customer_gave"}
	p, err := a.PreviewChangeFix(ctx, o.Cash.ID, in)
	noErr(t, err)
	if p.Moved != -15450 || p.Lost != 34550 || p.Store != 41550 || p.Balance != 15450 {
		t.Fatalf("the preview %+v; hand-worked 154.50 taken back, 415.50 stays stored, 345.50 of it lost", p)
	}
	f, err := a.FixChange(ctx, o.Cash.ID, uniq("k"), in, z.staff)
	noErr(t, err)
	if f.Moved != -15450 || f.Lost != 34550 || f.Store != 41550 || f.Cash.ChangeLost != 34550 || f.Cash.ChangeIn != 41550 {
		t.Fatalf("corrected %+v (%+v); hand-worked 154.50 taken back, 345.50 lost", f, f.Cash)
	}
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	// LQ13 with what could not be taken back: 500.00 + 345.50 = 430.00 + 415.50 + 0
	if c := o.Cash; c.AmountDue != 43000 || c.AmountCollected != 43000 || c.AmountGiven == nil || *c.AmountGiven != 50000 ||
		c.ChangeIn != 41550 || c.ChangeCash != 0 || c.ChangeLost != 34550 || c.ChangeTo != "credit" ||
		*c.AmountGiven+c.ChangeLost != c.AmountCollected+c.ChangeIn+c.ChangeCash {
		t.Fatalf("the collection %+v; hand-worked 500.00 handed over, 415.50 stored, 345.50 of it not taken back", c)
	}
	checked(t, "ZL-S8 corrected as far as the customer holds", o.ID)
	checked(t, "ZL-S8 the next order stays as it was", o2.ID)
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 0 || b.Balance != 0 {
		t.Fatalf("the customer holds %+v; hand-worked nothing", b)
	}
	// the books: change stored 570.00 − 154.50 = 415.50, all of it spent on the next order
	wantBooks(t, "ZL-S8 spent meanwhile", storeBooks(t, z.branchID), map[string]int64{"store_change": -41550, "store_stored_sales": 41550})
	wantSays(t, "ZL-S8 the customer is told", lastSaid(t, z.cust, "store_change_fixed"), "₱415.50", "₱570", "₱500")
	// Rommel owes 430.00 + 415.50 = 845.50; he hands in the 500.00 he holds: 345.50 short
	if c := z.held(t, z.rider1); c.Owed != 84550 {
		t.Fatalf("Rommel owes %d; hand-worked 430.00 + 415.50 = 845.50", c.Owed)
	}
	_, err = a.HandIn(ctx, z.branchID, z.rider1, uniq("k"), app.HandInInput{Returned: 50000}, z.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	c, err := a.Reconcile(ctx, o.Cash.ID, 50000, "顾客只给了 500，多存的被用掉 345.50", z.staff)
	noErr(t, err)
	if c.ReconcileStatus != "discrepancy" || c.AmountReturned == nil || *c.AmountReturned != 50000 {
		t.Fatalf("counted %+v; hand-worked 500.00 of 845.50: a discrepancy", c)
	}
	checked(t, "ZL-S8 counted short", o.ID)
	walletClean(t)
}

// More corrections of one order, each starting where the one before ended
// (W61): stored too little is added, the way is changed to the notes back,
// and to all in cash.
func TestChangeFixMoreAndWay(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	// the rider wrote down ₱500: 500.00 − 430.00 = 70.00 stored
	o := z.out(t, z.one(t, 100000, "credit"))
	o, err := z.given(t, o, 50000, "", 43000)
	noErr(t, err)
	wantCash(t, "as the rider wrote it", o, 43000, 43000, 50000, 7000, 0, "credit")
	cash := o.Cash.ID
	fix := func(step string, in app.ChangeFixInput, given, stored, back int64, way string) *app.ChangeFix {
		t.Helper()
		f, err := a.FixChange(ctx, cash, uniq("k"), in, z.staff)
		noErr(t, err)
		o, err = a.GetOrder(ctx, o.ID)
		noErr(t, err)
		wantCash(t, step, o, 43000, 43000, given, stored, back, way)
		checked(t, step, o.ID)
		return f
	}
	// 1: it was ₱1,000: 570.00 is to be stored, 500.00 more goes in
	f := fix("1 stored too little", app.ChangeFixInput{Given: 100000, ChangeTo: "credit", Reason: "rider_typo"}, 100000, 57000, 0, "credit")
	if f.Moved != 50000 || f.Lost != 0 || storedAt(t, z.cust, z.branchID).Principal != 57000 {
		t.Fatalf("1: %+v, the customer holds %d; hand-worked 500.00 more, 570.00", f, storedAt(t, z.cust, z.branchID).Principal)
	}
	wantBooks(t, "1", storeBooks(t, z.branchID), map[string]int64{"store_change": -57000})
	// 2: the notes came back: 570.00 is 550.00 in notes and 20.00 stored; 550.00 taken back
	f = fix("2 the notes back", app.ChangeFixInput{Given: 100000, ChangeTo: "notes", Reason: "way"}, 100000, 2000, 55000, "notes")
	if f.Moved != -55000 || storedAt(t, z.cust, z.branchID).Principal != 2000 {
		t.Fatalf("2: %+v, the customer holds %d; hand-worked 550.00 taken back, 20.00", f, storedAt(t, z.cust, z.branchID).Principal)
	}
	// 3: all of it came back in cash: nothing stored
	f = fix("3 all in cash", app.ChangeFixInput{Given: 100000, ChangeTo: "cash", Reason: "way"}, 100000, 0, 57000, "cash")
	if f.Moved != -2000 || storedAt(t, z.cust, z.branchID).Principal != 0 {
		t.Fatalf("3: %+v, the customer holds %d; hand-worked 20.00 taken back, nothing", f, storedAt(t, z.cust, z.branchID).Principal)
	}
	wantBooks(t, "3", storeBooks(t, z.branchID), map[string]int64{})
	// 4: handed over exactly 430.00 after all: no change at all, nothing in the books moves
	f = fix("4 no change at all", app.ChangeFixInput{Given: 43000, ChangeTo: "credit", Reason: "other", Note: "顾客给的刚好"}, 43000, 0, 0, "")
	if f.Moved != 0 {
		t.Fatalf("4: %+v; hand-worked nothing moves", f)
	}
	// 4 corrections; journals: the first storing, +500.00, −550.00, −20.00
	if fixes(t, o.ID) != 4 || changeJournals(t, o.ID) != 4 {
		t.Fatalf("%d corrections, %d journals; hand-worked 4 and 4", fixes(t, o.ID), changeJournals(t, o.ID))
	}
	rows, err := a.ChangeFixes(ctx, cash)
	noErr(t, err)
	for i, x := range rows {
		if x.Seq != i+1 || (i > 0 && (x.GivenFrom == nil || *x.GivenFrom != rows[i-1].GivenTo || x.InFrom != rows[i-1].InTo)) {
			t.Fatalf("correction %d does not start where the one before ended: %+v", x.Seq, rows)
		}
	}
	// more than one order may store is refused, as at the door: ₱2,000 for 430.00 would store 1,570.00
	_, err = a.FixChange(ctx, cash, uniq("k"), app.ChangeFixInput{Given: 200000, ChangeTo: "credit", Reason: "rider_typo"}, z.staff)
	wantCode(t, err, "CHANGE_TOO_BIG")
	// Rommel owes the 430.00 of the order alone
	if c := z.held(t, z.rider1); c.Owed != 43000 {
		t.Fatalf("Rommel owes %d; hand-worked 430.00", c.Owed)
	}
	checked(t, "after all corrections", o.ID)
	walletClean(t)
}

// ZL-S10 (LQ14, LQ15, W60): the desk takes a delivery by message for a
// number with no account: 430.00, "I pay with ₱1,000, give me the notes
// back and keep the coins": 570.00 of change is 550.00 in notes and 20.00
// stored. No code is asked; the customer of the number is told.
func TestPricingSampleZLS10_StaffOrder(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	at := z.cbd()
	phone := freshPhone()
	tender := int64(100000)
	in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1],
		PinSource: "staff"}, ServiceType: "delivery", Accept: true, Items: []app.StaffLine{{ItemID: z.set381, Qty: 1}},
		CashTender: &tender, ChangeTo: "notes"}
	// the desk's quote carries the rule, without what the customer holds
	q, err := a.StaffQuote(ctx, z.branchID, in)
	noErr(t, err)
	if c := q.Change; q.Totals.Total != 43000 || c == nil || !c.Allowed || c.Max != 99900 || len(c.Notes) != 5 || c.Room != nil || c.Last != "" {
		t.Fatalf("the desk's quote: total %d rule %+v; hand-worked 430.00, allowed, 999.00 an order", q.Totals.Total, q.Change)
	}
	// paid ahead: no note, no rule
	pay := in
	pay.CashTender, pay.ChangeTo = nil, ""
	pay.ServiceType = "pickup"
	qp, err := a.StaffQuote(ctx, z.branchID, pay)
	noErr(t, err)
	if qp.Change != nil {
		t.Fatalf("a pickup's quote has a rule of change: %+v", qp.Change)
	}
	// a way that is none
	bad := in
	bad.ChangeTo = "wallet"
	_, err = a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), bad)
	wantCode(t, err, "VALIDATION")

	out, err := a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), in)
	noErr(t, err)
	o := out.Order
	if o.Totals.Total != 43000 || o.Due != 43000 || o.ChangeTo != "notes" || o.TenderChange == nil || o.TenderChange.Back != 55000 ||
		o.TenderChange.Store != 2000 || o.TenderChange.Done {
		t.Fatalf("placed: total %d due %d way %s change %+v; hand-worked 430.00, 550.00 back in notes, 20.00 stored", o.Totals.Total,
			o.Due, o.ChangeTo, o.TenderChange)
	}
	checked(t, "ZL-S10 placed by the desk", o.ID)
	// the number has its account now, and was told
	var cust int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT c.id FROM customers c JOIN orders o ON o.customer_id = c.id WHERE o.id=$1 AND c.phone=$2`,
		o.ID, phone).Scan(&cust))
	if customerMessages(t, cust, "store_change_asked") != 1 {
		t.Fatalf("%d messages of the way chosen; hand-worked 1", customerMessages(t, cust, "store_change_asked"))
	}
	wantSays(t, "ZL-S10 the customer is told", lastSaid(t, cust, "store_change_asked"), "₱1000", "₱430", "₱550", "₱20")
	if changeJournals(t, o.ID) != 0 || storedAt(t, cust, z.branchID).Balance != 0 {
		t.Fatal("ZL-S10: something was stored before the door")
	}

	// the desk changes it while the order is in the store: all into the balance, 570.00
	o, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "credit"}, z.staff)
	noErr(t, err)
	if o.ChangeTo != "credit" || o.TenderChange.Store != 57000 || o.TenderChange.Back != 0 ||
		customerMessages(t, cust, "store_change_asked") != 2 {
		t.Fatalf("changed to the balance: %s %+v, %d messages; hand-worked 570.00 stored, told again", o.ChangeTo, o.TenderChange,
			customerMessages(t, cust, "store_change_asked"))
	}
	if d := auditOf(t, o.ID, "order.change_to"); d["from"] != "notes" || d["to"] != "credit" || d["by"] != "staff" {
		t.Fatalf("the audit %v", d)
	}
	// the same again: nothing
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "credit"}, z.staff)
	noErr(t, err)
	if customerMessages(t, cust, "store_change_asked") != 2 {
		t.Fatal("ZL-S10: told twice for one choice")
	}
	// all in cash: no word needed
	o, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "cash"}, z.staff)
	noErr(t, err)
	if o.ChangeTo != "cash" || o.TenderChange != nil || customerMessages(t, cust, "store_change_asked") != 2 {
		t.Fatalf("changed to cash: %s %+v", o.ChangeTo, o.TenderChange)
	}
	// another note, ₱500, and the notes back: 70.00 of change is 50.00 in notes and 20.00 stored
	t500 := int64(50000)
	o, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{CashTender: &t500, ChangeTo: "notes"}, z.staff)
	noErr(t, err)
	if o.CashTender == nil || *o.CashTender != 50000 || o.TenderChange == nil || o.TenderChange.Back != 5000 || o.TenderChange.Store != 2000 ||
		customerMessages(t, cust, "store_change_asked") != 3 {
		t.Fatalf("₱500 and the notes back: %+v; hand-worked 50.00 back, 20.00 stored", o.TenderChange)
	}
	// a note that leaves no change stores nothing; less than is due is refused as ever
	t430 := int64(43000)
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{CashTender: &t430, ChangeTo: "credit"}, z.staff)
	wantCode(t, err, "INVALID_STATE")
	t400 := int64(40000)
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{CashTender: &t400, ChangeTo: "cash"}, z.staff)
	wantCode(t, err, "TENDER_SHORT")
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "wallet"}, z.staff)
	wantCode(t, err, "VALIDATION")
	checked(t, "ZL-S10 the desk changed the way", o.ID)
	// the sheet is open, and says why once it is not (review 1184f67 F18-1)
	if v, err := a.StaffChange(ctx, o.ID); err != nil || !v.Open || v.Why != "" || v.Due != 43000 {
		t.Fatalf("the sheet: %+v %v; hand-worked 430.00 to take", v, err)
	}

	// LQ15 on the desk: 50.00 of change to carry, 20.00 to store, the ₱500 note comes back
	o = z.packed(t, o)
	if c, ok := z.board(t, o.ID); !ok || c.Change != 5000 || c.Store != 2000 || c.Back != 50000 {
		t.Fatalf("on the desk: %+v; hand-worked 50.00 to carry, 20.00 to store, 500.00 back", c)
	}
	// given to the rider, the 50.00 of change with it: the way is closed; taken back from them, it opens again
	o, err = a.AssignRider(ctx, o.ID, z.rider1, z.staff)
	noErr(t, err)
	if o.Delivery.Change != 5000 {
		t.Fatalf("change carried %d; hand-worked 50.00", o.Delivery.Change)
	}
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "credit"}, z.staff)
	wantCode(t, err, "CHANGE_WAY_CLOSED")
	if v, err := a.StaffChange(ctx, o.ID); err != nil || v.Open || v.Why != "rider" {
		t.Fatalf("the sheet, with a rider: %+v %v", v, err)
	}
	o, err = a.UnassignRider(ctx, o.ID, z.staff)
	noErr(t, err)
	o, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{CashTender: &tender, ChangeTo: "notes"}, z.staff)
	noErr(t, err)
	if o.TenderChange.Back != 55000 || o.TenderChange.Store != 2000 || customerMessages(t, cust, "store_change_asked") != 4 {
		t.Fatalf("₱1,000 again: %+v; hand-worked 550.00 back, 20.00 stored", o.TenderChange)
	}
	checked(t, "ZL-S10 taken back and changed", o.ID)
	// with the rider again, 550.00 of change to carry, and gone
	o, err = a.AssignRider(ctx, o.ID, z.rider1, z.staff)
	noErr(t, err)
	if o.Delivery.Change != 55000 {
		t.Fatalf("change carried %d; hand-worked 550.00", o.Delivery.Change)
	}
	o, err = checkedPickup(a, ctx, o.Delivery.ID, z.rider1)
	noErr(t, err)
	_, err = a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{ChangeTo: "credit"}, z.staff)
	wantCode(t, err, "CHANGE_WAY_CLOSED")
	checked(t, "ZL-S10 on the way", o.ID)

	// at the door: ₱1,000 handed over, 430.00 taken, 550.00 back, 20.00 stored
	o, err = a.RiderDeliverGiven(ctx, o.Delivery.ID, z.rider1, app.DoorCash{Given: 100000}, 43000)
	noErr(t, err)
	wantCash(t, "ZL-S10 delivered", o, 43000, 43000, 100000, 2000, 55000, "notes")
	if o.PaymentStatus != "paid" || o.Cash.ChangeAgreed || o.Cash.ChangeChosen != "notes" {
		t.Fatalf("delivered: %s %+v", o.PaymentStatus, o.Cash)
	}
	checked(t, "ZL-S10 delivered", o.ID)
	if b := storedAt(t, cust, z.branchID); b.Principal != 2000 || b.Balance != 2000 {
		t.Fatalf("the number holds %+v; hand-worked 20.00", b)
	}
	wantBooks(t, "ZL-S10 stored", storeBooks(t, z.branchID), map[string]int64{"store_change": -2000})
	if customerMessages(t, cust, "store_change_in") != 1 {
		t.Fatal("ZL-S10: the customer was not told what was stored")
	}
	// LQ16 Rommel owes 430.00 + 20.00 = 450.00 of the order; with the 550.00 of change he carried and gave
	// to the customer he holds the ₱1,000 note
	if c := z.held(t, z.rider1); c.Owed != 45000 || c.Held != 100000 {
		t.Fatalf("Rommel holds %+v; hand-worked 430.00 + 20.00 = 450.00 taken, 550.00 of change, 1,000.00 in hand", c)
	}
	walletClean(t)

	// a number that is none: nothing to keep a balance under
	odd := in
	odd.Member.Phone = "12345"
	if _, err := a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), odd); err == nil {
		t.Fatal("ZL-S10: change stored under a number that is none")
	}
	// the store's switch off: the desk's quote says why, and placing it so is refused
	_, err = a.DB.Exec(ctx, `UPDATE branches SET change_credit=false WHERE id=$1`, z.branchID)
	noErr(t, err)
	in.Member.Phone = freshPhone()
	q, err = a.StaffQuote(ctx, z.branchID, in)
	noErr(t, err)
	if q.Change == nil || q.Change.Allowed || q.Change.Why != "store" {
		t.Fatalf("the switch off: %+v", q.Change)
	}
	_, err = a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), in)
	wantCode(t, err, "CHANGE_OFF")
	walletClean(t)
}

// ZL-S11 (LQ14, W60, W61): the customer chose their change back in cash; at
// the door the rider has none and the customer says "keep it in my
// balance": 570.00 stored on their yes, written down as such. Later they
// say it was not so: the store looks into it and corrects it.
func TestPricingSampleZLS11_AgreedAtTheDoor(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	placed := z.one(t, 100000, "cash")
	token := tokenOf(t, placed.ID)
	o := z.out(t, placed)
	// more than was chosen needs the customer's yes
	_, err := z.given(t, o, 100000, "credit", 43000)
	wantCode(t, err, "CHANGE_NOT_ASKED")
	checked(t, "ZL-S11 not without a yes", o.ID)
	// the customer cannot say anything of it before the door
	_, err = a.DisputeChange(ctx, token)
	wantCode(t, err, "INVALID_STATE")
	o, err = a.RiderDeliverGiven(ctx, o.Delivery.ID, z.rider1, app.DoorCash{Given: 100000, ChangeTo: "credit", Agreed: true}, 43000)
	noErr(t, err)
	wantCash(t, "ZL-S11 stored on the customer's yes", o, 43000, 43000, 100000, 57000, 0, "credit")
	if !o.Cash.ChangeAgreed || o.Cash.ChangeChosen != "cash" || o.TenderChange == nil || !o.TenderChange.Agreed || !o.TenderChange.DisputeOpen {
		t.Fatalf("delivered: %+v, %+v; hand-worked agreed at the door, the customer may say otherwise", o.Cash, o.TenderChange)
	}
	checked(t, "ZL-S11 stored on the customer's yes", o.ID)
	if storedAt(t, z.cust, z.branchID).Principal != 57000 {
		t.Fatalf("the customer holds %d; hand-worked 570.00", storedAt(t, z.cust, z.branchID).Principal)
	}
	if d := auditOf(t, o.ID, "delivery.delivered"); d["change_agreed"] != true || d["change_chosen"] != "cash" {
		t.Fatalf("the audit %v", d)
	}
	// told at once, with the rider's name and the way to the order's page
	msg := lastSaid(t, z.cust, "store_change_in")
	wantSays(t, "ZL-S11 the customer is told", msg, "₱570", "R1", "当面同意")
	var link, bodyKey string
	noErr(t, a.DB.QueryRow(ctx, `SELECT link, msg_args->>'_body' FROM customer_messages WHERE customer_id=$1 AND msg_key='store_change_in'
		ORDER BY id DESC LIMIT 1`, z.cust).Scan(&link, &bodyKey))
	if link != "/o/"+token || bodyKey != "msg.store_change_in.body_door" {
		t.Fatalf("the message leads to %s (%s); hand-worked the order's page", link, bodyKey)
	}
	// the rider does not see what the customer says afterwards
	rider := riderCopy(t, o)
	if rider.TenderChange == nil || rider.TenderChange.DisputeOpen {
		t.Fatalf("the rider's copy: %+v", rider.TenderChange)
	}

	// the platform's look by rider: 1 order, 570.00, 1 of them at the door
	if r := riderRow(t, z.rider1, z.branchID); r.Orders != 1 || r.Stored != 57000 || r.Agreed != 1 || r.Disputed != 0 || r.Fixed != 0 {
		t.Fatalf("by rider: %+v; hand-worked 1 order, 570.00, 1 at the door", r)
	}

	// "it was not me who agreed"
	oc, err := a.DisputeChange(ctx, token)
	noErr(t, err)
	if c := oc.TenderChange; c == nil || c.DisputedAt == nil || c.DisputeOpen || c.DisputeDone {
		t.Fatalf("said not so: %+v", oc.TenderChange)
	}
	_, err = a.DisputeChange(ctx, token)
	noErr(t, err)
	var said int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='order.change_disputed'`, o.ID).Scan(&said))
	if said != 1 {
		t.Fatalf("said %d times; hand-worked once", said)
	}
	if r := riderRow(t, z.rider1, z.branchID); r.Disputed != 1 {
		t.Fatalf("by rider: %+v; hand-worked 1 said not right", r)
	}
	checked(t, "ZL-S11 the customer says not so", o.ID)
	// the store finds the customer right: the 570.00 came back in cash (the rider gives it), nothing stays stored
	f, err := a.FixChange(ctx, o.Cash.ID, uniq("k"), app.ChangeFixInput{Given: 100000, ChangeTo: "cash", Reason: "not_agreed"}, z.staff)
	noErr(t, err)
	if f.Moved != -57000 || f.Lost != 0 || f.Cash.ChangeDisputeDoneAt == nil || !f.Cash.ChangeAgreed {
		t.Fatalf("corrected %+v (%+v); hand-worked 570.00 taken back, the dispute closed, the yes still written down", f, f.Cash)
	}
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	wantCash(t, "ZL-S11 corrected", o, 43000, 43000, 100000, 0, 57000, "cash")
	checked(t, "ZL-S11 corrected", o.ID)
	if storedAt(t, z.cust, z.branchID).Principal != 0 {
		t.Fatal("ZL-S11: the customer still holds what they did not agree to")
	}
	wantBooks(t, "ZL-S11 corrected", storeBooks(t, z.branchID), map[string]int64{})
	oc, err = a.OrderByToken(ctx, token)
	noErr(t, err)
	if c := oc.TenderChange; c == nil || !c.DisputeDone || c.DisputeNote != "" || !c.Fixed || c.Store != 0 || c.Back != 57000 {
		t.Fatalf("the customer's page after the correction: %+v", oc.TenderChange)
	}
	// Rommel owes the 430.00 alone; the platform still counts the door and the correction
	if c := z.held(t, z.rider1); c.Owed != 43000 {
		t.Fatalf("Rommel owes %d; hand-worked 430.00", c.Owed)
	}
	if r := riderRow(t, z.rider1, z.branchID); r.Orders != 0 || r.Stored != 0 || r.Agreed != 1 || r.Disputed != 1 || r.Fixed != 1 {
		t.Fatalf("by rider after the correction: %+v; hand-worked nothing stored, 1 at the door, 1 said not right, 1 corrected", r)
	}
	walletClean(t)

	// the store's switch off: storing more than chosen is a new choice, refused; what was chosen before still goes
	_, err = a.DB.Exec(ctx, `UPDATE branches SET change_credit=false WHERE id=$1`, z.branchID)
	noErr(t, err)
	o2 := z.out(t, z.one(t, 100000, "cash"))
	_, err = a.RiderDeliverGiven(ctx, o2.Delivery.ID, z.rider1, app.DoorCash{Given: 100000, ChangeTo: "credit", Agreed: true}, 43000)
	wantCode(t, err, "CHANGE_OFF")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET change_credit=true WHERE id=$1`, z.branchID)
	noErr(t, err)
	// a yes at the door to the notes back: 550.00 in notes, 20.00 stored
	o2, err = a.RiderDeliverGiven(ctx, o2.Delivery.ID, z.rider1, app.DoorCash{Given: 100000, ChangeTo: "notes", Agreed: true}, 43000)
	noErr(t, err)
	wantCash(t, "the notes back on a yes", o2, 43000, 43000, 100000, 2000, 55000, "notes")
	if !o2.Cash.ChangeAgreed {
		t.Fatal("the yes at the door is not written down")
	}
	checked(t, "the notes back on a yes", o2.ID)
	// the store looks into what the customer says and finds it right as it is: said so, the customer is told
	token2 := tokenOf(t, o2.ID)
	_, err = a.DisputeChange(ctx, token2)
	noErr(t, err)
	_, err = a.CloseChangeDispute(ctx, o2.Cash.ID, "  ", z.staff)
	wantCode(t, err, "VALIDATION")
	c, err := a.CloseChangeDispute(ctx, o2.Cash.ID, "骑手和顾客通话确认过，顾客同意存 20", z.staff)
	noErr(t, err)
	if c.ChangeDisputeDoneAt == nil || c.ChangeDisputeNote == "" || c.ChangeIn != 2000 {
		t.Fatalf("looked into: %+v", c)
	}
	_, err = a.CloseChangeDispute(ctx, o2.Cash.ID, "again", z.staff)
	wantCode(t, err, "INVALID_STATE")
	oc, err = a.OrderByToken(ctx, token2)
	noErr(t, err)
	if tc := oc.TenderChange; tc == nil || !tc.DisputeDone || !strings.Contains(tc.DisputeNote, "通话确认") {
		t.Fatalf("the customer's page: %+v", oc.TenderChange)
	}
	if customerMessages(t, z.cust, "store_change_checked") != 1 {
		t.Fatal("the customer was not told what the store found")
	}
	checked(t, "looked into, right as it is", o2.ID)
	walletClean(t)

	// an order that needed no yes: the customer may still say it is not right, for 30 days
	o3 := z.out(t, z.one(t, 50000, "credit"))
	o3, err = z.given(t, o3, 50000, "", 43000)
	noErr(t, err)
	if o3.Cash.ChangeAgreed || !o3.TenderChange.DisputeOpen {
		t.Fatalf("as chosen: %+v %+v", o3.Cash, o3.TenderChange)
	}
	tamper(t, `UPDATE cash_collections SET created_at = now() - interval '31 days' WHERE order_id=$1`, o3.ID)
	_, err = a.DisputeChange(ctx, tokenOf(t, o3.ID))
	wantCode(t, err, "CHANGE_DISPUTE_LATE")
	tamper(t, `UPDATE cash_collections SET created_at = now() WHERE order_id=$1`, o3.ID)
	checked(t, "as chosen", o3.ID)
	walletClean(t)
}

// The door's yes for an order of the desk's under a number alone: the
// number gets its account as the change is stored.
func TestChangeAgreedForANumberAlone(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	at := z.cbd()
	phone := freshPhone()
	tender := int64(50000)
	out, err := a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), app.StaffOrderInput{Member: app.MemberInput{Phone: phone,
		Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1], PinSource: "staff"}, ServiceType: "delivery", Accept: true,
		Items: []app.StaffLine{{ItemID: z.set381, Qty: 1}}, CashTender: &tender})
	noErr(t, err)
	var has bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE phone=$1)`, phone).Scan(&has))
	if has || out.Order.ChangeTo != "" {
		t.Fatalf("no way chosen, yet an account %v or a way %q", has, out.Order.ChangeTo)
	}
	o := z.readyAndOut(t, out.Order)
	// ₱500 for 430.00: 70.00 stored on the customer's yes
	o, err = a.RiderDeliverGiven(ctx, o.Delivery.ID, z.rider1, app.DoorCash{Given: 50000, ChangeTo: "credit", Agreed: true}, 43000)
	noErr(t, err)
	wantCash(t, "stored for the number", o, 43000, 43000, 50000, 7000, 0, "credit")
	checked(t, "stored for the number", o.ID)
	var cust int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT c.id FROM customers c JOIN orders o ON o.customer_id = c.id WHERE o.id=$1 AND c.phone=$2`,
		o.ID, phone).Scan(&cust))
	if storedAt(t, cust, z.branchID).Principal != 7000 || customerMessages(t, cust, "store_change_in") != 1 {
		t.Fatalf("the number holds %d; hand-worked 70.00, told once", storedAt(t, cust, z.branchID).Principal)
	}
	walletClean(t)
}

// An order whose customer chose to have the change stored leaves with an
// outside courier: nothing is stored, the customer is told the change
// comes back in cash (§14.1 point 9).
func TestChangeWithAnOutsideCourier(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o := z.one(t, 100000, "credit")
	o, err := a.Accept(ctx, o.ID, 0, z.staff)
	noErr(t, err)
	o = z.packed(t, o)
	fee := int64(9500)
	o, err = a.HandToCourier(ctx, o.ID, app.CourierInput{Service: "Lalamove", Rider: "Rico", Fee: &fee}, z.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.TenderChange != nil {
		t.Fatalf("with the courier: %s, change %+v; hand-worked paid by the courier, nothing to store", o.PaymentStatus, o.TenderChange)
	}
	checked(t, "with the courier", o.ID)
	if customerMessages(t, z.cust, "store_change_courier") != 1 {
		t.Fatal("the customer was not told")
	}
	// 1,000.00 − 430.00 = 570.00 back in cash
	wantSays(t, "the customer is told", lastSaid(t, z.cust, "store_change_courier"), "₱1000", "₱430", "₱570")
	if d := auditOf(t, o.ID, "courier.handed"); d["change_dropped"] != "credit" {
		t.Fatalf("the audit %v", d)
	}
	o, err = a.CourierDone(ctx, o.ID, z.staff)
	noErr(t, err)
	checked(t, "delivered by the courier", o.ID)
	if changeJournals(t, o.ID) != 0 || storedAt(t, z.cust, z.branchID).Balance != 0 {
		t.Fatal("something was stored for an order a courier delivered")
	}
	// one whose change comes back in cash anyway: no word
	o2 := z.one(t, 100000, "cash")
	o2, err = a.Accept(ctx, o2.ID, 0, z.staff)
	noErr(t, err)
	o2 = z.packed(t, o2)
	_, err = a.HandToCourier(ctx, o2.ID, app.CourierInput{Service: "Lalamove", Rider: "Rico", Fee: &fee}, z.staff)
	noErr(t, err)
	if customerMessages(t, z.cust, "store_change_courier") != 1 {
		t.Fatal("told of cash that was to come back in cash anyway")
	}
	walletClean(t)
}

// tokenOf mints the customer's link to an order anew, as the store may.
func tokenOf(t *testing.T, orderID int64) string {
	t.Helper()
	var nonce []byte
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT token_nonce FROM orders WHERE id=$1`, orderID).Scan(&nonce))
	return testApp.OrderToken(nonce)
}

// riderCopy is the order as the rider's task shows it.
func riderCopy(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	c, err := testApp.GetOrder(context.Background(), o.ID)
	noErr(t, err)
	c.TenderChange.ForRider()
	return c
}

// riderRow is the platform's count of how one rider of a store gave change
// into balances in the last 30 days.
func riderRow(t *testing.T, riderID, branchID int64) app.ChangeRider {
	t.Helper()
	l, err := testApp.ChangeRiders(context.Background(), "PH", 30)
	noErr(t, err)
	for _, r := range l {
		if r.RiderID == riderID && r.BranchID == branchID {
			return r
		}
	}
	return app.ChangeRider{}
}

// ZL-S12 (LQ13, LQ14, LQ16, W59, W60, W62; brian 2026-12-28): the country's cash table is not checked, so cash is not
// rounded and "the notes back" is not offered, yet the desk types what the customer pays with and all the change is
// stored. 430.00: paid with 434.50 the change is 4.50; with 2,000.00 it is 1,570.00, over the 999.00 one order stores.
func TestPricingSampleZLS12_TableNotChecked(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	_, err := a.DB.Exec(ctx, `UPDATE cash_rules SET verified_at=NULL WHERE country='PH'`)
	noErr(t, err)
	if p, err := a.PayOptions(ctx, z.branchID); err != nil || !p.ChangeOn || p.ChangeCap != 99900 {
		t.Fatalf("the store's page: %+v %v", p, err)
	}
	o := z.one(t, 0, "")
	v, err := a.StaffChange(ctx, o.ID)
	noErr(t, err)
	if !v.Open || v.Due != 43000 || v.Rule == nil || !v.Rule.Allowed || len(v.Rule.Notes) != 0 || v.Rule.Max != 99900 || v.Rule.CashUnit != 0 {
		t.Fatalf("the desk is told %+v %+v; hand-worked due 430.00, allowed, no notes way, 999.00 at most, not rounded", v, v.Rule)
	}
	say := func(tender int64, to string) error {
		t.Helper()
		got, err := a.StaffSetChange(ctx, o.ID, app.StaffChangeInput{CashTender: &tender, ChangeTo: to}, z.staff)
		if err == nil {
			o = got
		}
		return err
	}
	wantCode(t, say(42999, "credit"), "TENDER_SHORT")
	wantCode(t, say(200000, "credit"), "CHANGE_TOO_BIG")
	wantCode(t, say(50000, "notes"), "CHANGE_OFF")
	noErr(t, say(43450, "credit"))
	if c := o.TenderChange; c == nil || c.Store != 450 || c.Back != 0 || c.Why != "" || o.Totals.Total != 43000 {
		t.Fatalf("434.50 said: %+v; hand-worked 4.50 stored, none back", o.TenderChange)
	}
	checked(t, "ZL-S12 the desk typed 434.50", o.ID)
	o = z.out(t, o)
	if o.Delivery.Change != 0 {
		t.Fatalf("change carried %d; hand-worked none", o.Delivery.Change)
	}
	o, err = z.given(t, o, 43450, "", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S12 delivered", o, 43000, 43000, 43450, 450, 0, "credit")
	checked(t, "ZL-S12 delivered", o.ID)
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 450 || b.Balance != 450 {
		t.Fatalf("the customer holds %+v; hand-worked 4.50", b)
	}
	wantBooks(t, "ZL-S12", storeBooks(t, z.branchID), map[string]int64{"store_change": -450})
	if n := changeJournals(t, o.ID); n != 1 {
		t.Fatalf("%d journals; hand-worked 1", n)
	}
	if c := z.held(t, z.rider1); c.Owed != 43450 {
		t.Fatalf("the rider holds %+v; hand-worked 430.00 + 4.50 = 434.50", c)
	}
	walletClean(t)
}
