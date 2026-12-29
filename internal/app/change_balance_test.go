package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md, batch 1; rules
// LQ13–LQ16 of docs/PRICING_CHECK.md and W59, W60, W62 of
// docs/BALANCE_CHECK.md; samples ZL-S1–ZL-S7). Every number here was worked
// out by hand in those sections; never copy a number from the program's
// output into this file. Every step is checked.
//
// The store is the order-edit samples' (gzShop) with no promotion: 马卡蒂 CBD
// 49.00, no tax, service charge or packaging; a 381.00 set, so an order of one
// is 381.00 + 49.00 = 430.00. The Philippines: cash is taken to the peso,
// down; notes of 50, 100, 200, 500 and 1,000; one order stores at most
// 1,000 − 1 = 999.00; a customer holds at most 50,000.00 at a store.

type zlShop struct {
	*gzShop
	set381 int64
	cust   int64
	phone  string
	home   int64
	owner  app.Actor
}

func newZLShop(t *testing.T) *zlShop {
	t.Helper()
	g := newGZShop(t, nil)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), testApp
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	_, err := a.DB.Exec(ctx, `UPDATE cash_rules SET change_credit=true, change_max=0, change_notes=true WHERE country='PH'`)
	noErr(t, err)
	z := &zlShop{gzShop: g, set381: g.item(t, "set381", 38100), owner: ownerOf(t, g.branchID)}
	z.cust, z.phone = customer(t)
	z.home = g.saveAt(t, z.cust, z.phone, "Home", g.cbd())
	return z
}

// place is the customer's own delivery to pay at the door with a note of
// tender (0: nothing said), the change the way to ("": nothing said).
func (z *zlShop) place(t *testing.T, tender int64, to string, use bool, lines ...app.QuoteLineInput) (*app.Order, error) {
	t.Helper()
	a, ctx := mapsOn(), context.Background()
	q, err := a.CreateQuote(ctx, z.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &z.home, Items: lines}, z.phone)
	noErr(t, err)
	in := app.PlaceOrderInput{QuoteID: q.ID, ChangeTo: to, UseCredit: use}
	if tender > 0 {
		in.CashTender = &tender
	}
	out, err := a.PlaceOrder(ctx, z.slug, z.phone, uniq("k"), in)
	if err != nil {
		return nil, err
	}
	return a.OrderByToken(ctx, out.AccessToken)
}

// one is an order of one 381.00 set: 430.00.
func (z *zlShop) one(t *testing.T, tender int64, to string) *app.Order {
	t.Helper()
	o, err := z.place(t, tender, to, false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	noErr(t, err)
	if o.Totals.Total != 43000 || o.Due != 43000 {
		t.Fatalf("placed: total %d due %d; hand-worked 381.00 + 49.00 = 430.00", o.Totals.Total, o.Due)
	}
	return o
}

// out has the store accept the order, pack it and rider1 set off with it.
func (z *zlShop) out(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	o, err := mapsOn().Accept(context.Background(), o.ID, 0, z.staff)
	noErr(t, err)
	return z.readyAndOut(t, o)
}

// given has rider1 confirm the delivery with what the customer handed over.
func (z *zlShop) given(t *testing.T, o *app.Order, given int64, to string, expect int64) (*app.Order, error) {
	t.Helper()
	return mapsOn().RiderDeliverGiven(context.Background(), o.Delivery.ID, z.rider1, app.DoorCash{Given: given, ChangeTo: to}, expect)
}

// changeJournals counts the order's journals of change.
func changeJournals(t *testing.T, orderID int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM wallet_journals WHERE order_id=$1
		AND kind IN ('change_in', 'change_revoke')`, orderID).Scan(&n))
	return n
}

// wantCash checks what was written down of the cash at the order's door.
func wantCash(t *testing.T, step string, o *app.Order, due, collected, given, in, back int64, to string) {
	t.Helper()
	c := o.Cash
	if c == nil || c.AmountDue != due || c.AmountCollected != collected || c.AmountGiven == nil || *c.AmountGiven != given ||
		c.ChangeIn != in || c.ChangeCash != back || c.ChangeTo != to {
		t.Fatalf("%s: cash %+v; hand-worked due %d taken %d of %d handed over, %d stored, %d back (%s)", step, c, due, collected,
			given, in, back, to)
	}
	// LQ13: what was handed over is what was taken, stored and given back
	if given >= due && given != collected+in+back {
		t.Fatalf("%s: %d handed over is not %d + %d + %d", step, given, collected, in, back)
	}
}

// ZL-S1 (LQ13–LQ16, W59, W62): 430.00 paid with ₱1,000, all the change into
// the balance; ZL-S2 (W9, W14, W62): the next order spends it, the rest is
// paid back in cash.
func TestPricingSampleZLS1_ChangeStored(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()

	// the checkout page is told the rule: allowed, at most 999.00 an order, the country's notes
	q, err := a.CreateQuote(ctx, z.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &z.home,
		Items: []app.QuoteLineInput{{ItemID: z.set381, Qty: 1}}}, z.phone)
	noErr(t, err)
	if c := q.Change; c == nil || !c.Allowed || c.Why != "" || c.Max != 99900 || len(c.Notes) != 5 || c.Notes[0] != 5000 ||
		c.Notes[4] != 100000 || c.Room == nil || *c.Room != 5000000 || c.Last != "" {
		t.Fatalf("the quote's rule %+v; hand-worked allowed, 999.00 an order, notes 50–1,000, room 50,000.00", q.Change)
	}
	// a pickup has none
	qp, err := a.CreateQuote(ctx, z.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: z.set381, Qty: 1}}}, z.phone)
	noErr(t, err)
	if qp.Change != nil {
		t.Fatalf("a pickup's quote has a rule of change: %+v", qp.Change)
	}

	o := z.one(t, 100000, "credit")
	// 1,000.00 − 430.00 = 570.00, all of it to be stored
	if c := o.TenderChange; o.ChangeTo != "credit" || c == nil || c.To != "credit" || c.Back != 0 || c.Store != 57000 || c.Done ||
		c.Why != "" || o.CashTender == nil || *o.CashTender != 100000 {
		t.Fatalf("placed: %s %+v; hand-worked 570.00 to store, none back", o.ChangeTo, o.TenderChange)
	}
	checked(t, "ZL-S1 placed", o.ID)
	if changeJournals(t, o.ID) != 0 || storedAt(t, z.cust, z.branchID).Balance != 0 {
		t.Fatal("ZL-S1: something was stored before the door")
	}

	// LQ15 the desk: no change to carry, 430.00 + 570.00 = 1,000.00 comes back
	o, err = a.Accept(ctx, o.ID, 0, z.staff)
	noErr(t, err)
	o = z.packed(t, o)
	if c, ok := z.board(t, o.ID); !ok || c.Change != 0 || c.Given || c.Guess || c.Store != 57000 || c.Back != 100000 {
		t.Fatalf("on the desk: %+v; hand-worked no change, 570.00 to store, 1,000.00 back", c)
	}
	o = z.readyAndOut(t, o)
	if o.Delivery.Change != 0 {
		t.Fatalf("change carried %d; hand-worked none", o.Delivery.Change)
	}
	if c := z.held(t, z.rider1); c.Float != 0 || c.Owed != 0 {
		t.Fatalf("Rommel on the way %+v; hand-worked no change out", c)
	}
	if r := z.recon(t); r.Cash.FloatOut != 0 || r.Cash.Expected != 0 {
		t.Fatalf("the drawer gave %d, expects %d; hand-worked nothing", r.Cash.FloatOut, r.Cash.Expected)
	}
	checked(t, "ZL-S1 on the way", o.ID)
	// the rider's task says it, without what the customer holds
	tasks, err := a.RiderTasks(ctx, z.rider1)
	noErr(t, err)
	if len(tasks) != 1 || tasks[0].TenderChange == nil || tasks[0].TenderChange.Store != 57000 || tasks[0].TenderChange.Back != 0 ||
		tasks[0].TenderChange.Rule == nil || tasks[0].TenderChange.Rule.Max != 99900 {
		t.Fatalf("the rider's task: %+v", tasks)
	}

	// a page that does not say what was handed over cannot take the cash
	_, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, z.rider1, 43000, nil, 43000)
	wantCode(t, err, "GIVEN_NEEDED")
	checked(t, "ZL-S1 a page saying nothing of the note is refused", o.ID)

	// at the door: 1,000.00 handed over, 430.00 taken, 570.00 stored, nothing back
	o, err = z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.Totals.Total != 43000 || o.Totals.CashRound != 0 || o.CreditPaid != 0 {
		t.Fatalf("delivered: %s total %d round %d credit %d; hand-worked paid 430.00, none of it from the balance", o.PaymentStatus,
			o.Totals.Total, o.Totals.CashRound, o.CreditPaid)
	}
	wantCash(t, "ZL-S1 delivered", o, 43000, 43000, 100000, 57000, 0, "credit")
	if c := o.TenderChange; c == nil || !c.Done || c.Store != 57000 || c.Back != 0 || c.Given == nil || *c.Given != 100000 {
		t.Fatalf("delivered: %+v", o.TenderChange)
	}
	checked(t, "ZL-S1 delivered", o.ID)
	// the books: the customer's principal +570.00, the store's store_change −570.00
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 57000 || b.Bonus != 0 || b.Credit != 0 || b.Balance != 57000 {
		t.Fatalf("the customer holds %+v; hand-worked 570.00 of principal", b)
	}
	wantBooks(t, "ZL-S1 stored", storeBooks(t, z.branchID), map[string]int64{"store_change": -57000})
	if changeJournals(t, o.ID) != 1 || customerMessages(t, z.cust, "store_change_in") != 1 {
		t.Fatalf("%d journals, %d messages; hand-worked 1 and 1", changeJournals(t, o.ID), customerMessages(t, z.cust, "store_change_in"))
	}
	var body string
	noErr(t, a.DB.QueryRow(ctx, `SELECT title || ' ' || body FROM customer_messages WHERE customer_id=$1 AND msg_key='store_change_in'`,
		z.cust).Scan(&body))
	for _, s := range []string{"₱570", "₱1000", "₱430"} {
		if !strings.Contains(body, s) {
			t.Fatalf("the message %q does not say %s", body, s)
		}
	}
	// confirmed twice: stored once
	_, err = z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	if changeJournals(t, o.ID) != 1 || storedAt(t, z.cust, z.branchID).Principal != 57000 {
		t.Fatal("ZL-S1: confirmed twice, stored twice")
	}
	checked(t, "ZL-S1 delivered twice", o.ID)

	// LQ16 Rommel holds 430.00 + 570.00 = 1,000.00: the customer's note
	if c := z.held(t, z.rider1); c.Owed != 100000 || c.Pending != 1 || c.Float != 0 || c.Held != 100000 {
		t.Fatalf("Rommel holds %+v; hand-worked 430.00 + 570.00 = 1,000.00", c)
	}
	r := z.recon(t)
	if r.Total != 43000 || r.Cash.RiderCollected != 43000 || r.Cash.RiderPending != 43000 || r.Cash.RiderReturned != 0 ||
		r.Cash.ChangeTaken != 57000 || r.Cash.ChangeCount != 1 || r.Cash.ChangePending != 57000 || r.Cash.ChangeIn != 0 ||
		r.Cash.Expected != 0 || r.Stored.ChangeIn != 57000 || r.Stored.ChangeCount != 1 || r.Stored.Paid != 0 {
		t.Fatalf("before the hand-in: total %d cash %+v stored %+v; hand-worked takings 430.00, 430.00 + 570.00 with the rider",
			r.Total, r.Cash, r.Stored)
	}
	// the order's cash alone is not what Rommel holds
	_, err = a.HandIn(ctx, z.branchID, z.rider1, uniq("k"), app.HandInInput{Returned: 43000}, z.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	h, err := a.HandIn(ctx, z.branchID, z.rider1, uniq("k"), app.HandInInput{Returned: 100000}, z.staff)
	noErr(t, err)
	if h.Owed != 100000 || h.Count != 1 || h.Float != 0 {
		t.Fatalf("handed in %+v; hand-worked 1,000.00 in 1 collection, no change", h)
	}
	r = z.recon(t)
	// the drawer +1,000.00 = order cash 430.00 + change stored 570.00; the takings 430.00
	if r.Total != 43000 || r.Cash.RiderReturned != 43000 || r.Cash.RiderPending != 0 || r.Cash.ChangeIn != 57000 ||
		r.Cash.ChangePending != 0 || r.Cash.Expected != 100000 {
		t.Fatalf("after the hand-in: total %d cash %+v; hand-worked takings 430.00, drawer 430.00 + 570.00 = 1,000.00", r.Total, r.Cash)
	}
	checked(t, "ZL-S1 handed in", o.ID)
	walletClean(t)

	// ZL-S2: the next order, 366.50 + 49.00 = 415.50, all from the balance; 570.00 − 415.50 = 154.50 left
	set366 := z.item(t, "set36650", 36650)
	q, err = a.CreateQuote(ctx, z.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &z.home,
		Items: []app.QuoteLineInput{{ItemID: set366, Qty: 1}}}, z.phone)
	noErr(t, err)
	// the page starts from what the customer chose the last time
	if q.StoreCredit != 57000 || q.Credit != 41550 || q.Change == nil || q.Change.Last != "credit" || *q.Change.Room != 4943000 {
		t.Fatalf("the next quote: balance %d pays %d, rule %+v; hand-worked 570.00 pays 415.50, room 50,000.00 − 570.00", q.StoreCredit,
			q.Credit, q.Change)
	}
	o2, err := z.place(t, 0, "", true, app.QuoteLineInput{ItemID: set366, Qty: 1})
	noErr(t, err)
	if o2.Totals.Total != 41550 || o2.CreditPaid != 41550 || o2.StoredPrincipalPaid != 41550 || o2.StoredBonusPaid != 0 || o2.Due != 0 {
		t.Fatalf("the next order: total %d, balance %d (principal %d, bonus %d), due %d; hand-worked 415.50 all from principal",
			o2.Totals.Total, o2.CreditPaid, o2.StoredPrincipalPaid, o2.StoredBonusPaid, o2.Due)
	}
	checked(t, "ZL-S2 the next order from the balance", o2.ID)
	wantBooks(t, "ZL-S2 spent", storeBooks(t, z.branchID), map[string]int64{"store_change": -57000, "store_stored_sales": 41550})
	o2 = z.out(t, o2)
	o2, err = a.RiderDeliverChecked(ctx, o2.Delivery.ID, z.rider1, 0, nil, 0)
	noErr(t, err)
	if o2.PaymentStatus != "paid" || o2.Cash != nil {
		t.Fatalf("the next order delivered: %s cash %+v; hand-worked paid, nothing at the door", o2.PaymentStatus, o2.Cash)
	}
	checked(t, "ZL-S2 the next order delivered", o2.ID)
	// the rest paid back in cash: no bonus was ever given, so all 154.50
	cq, err := a.StoredCashout(ctx, z.branchID, z.cust, app.CashoutInput{Reason: "customer", PayType: "cash", Consent: "in_person",
		IdemKey: uniq("zl2")}, z.owner)
	noErr(t, err)
	if cq.PaidOut != 15450 || cq.Clawback != 0 || cq.Bonus != 0 || cq.BonusUsed != 0 {
		t.Fatalf("payback %+v; hand-worked 154.50 paid out, nothing kept back", cq)
	}
	// the store's books: −570.00 + 415.50 + 154.50 = 0; the customer holds nothing
	wantBooks(t, "ZL-S2 paid back", storeBooks(t, z.branchID), map[string]int64{"store_change": -57000, "store_stored_sales": 41550,
		"store_cashout": 15450})
	if b := storedAt(t, z.cust, z.branchID); b.Balance != 0 || b.Principal != 0 {
		t.Fatalf("the customer still holds %+v", b)
	}
	if r := z.recon(t); r.Stored.CashoutCash != 15450 || r.Cash.Expected != 100000-15450 {
		t.Fatalf("the day: paid back %d, drawer %d; hand-worked 154.50 and 1,000.00 − 154.50 = 845.50", r.Stored.CashoutCash, r.Cash.Expected)
	}
	walletClean(t)
}

// ZL-S3 (LQ14, LQ15, LQ16): 363.10 taken as 363.00, paid with ₱500: the
// notes back (100.00), the rest (37.00) into the balance.
func TestPricingSampleZLS3_NotesBack(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	set314 := z.item(t, "set31410", 31410)
	o, err := z.place(t, 50000, "notes", false, app.QuoteLineInput{ItemID: set314, Qty: 1})
	noErr(t, err)
	// 314.10 + 49.00 = 363.10; in cash 363.00; 500.00 − 363.00 = 137.00 = 100.00 in notes + 37.00
	if c := o.TenderChange; o.Totals.Total != 36310 || o.CashDue == nil || *o.CashDue != 36300 || c == nil || c.To != "notes" ||
		c.Back != 10000 || c.Store != 3700 {
		t.Fatalf("placed: total %d cash %v change %+v; hand-worked 363.10, 363.00 in cash, 100.00 back and 37.00 stored",
			o.Totals.Total, o.CashDue, o.TenderChange)
	}
	checked(t, "ZL-S3 placed", o.ID)
	o, err = a.Accept(ctx, o.ID, 0, z.staff)
	noErr(t, err)
	o = z.packed(t, o)
	// the desk gives the notes part alone: 100.00; 363.00 + 100.00 + 37.00 = 500.00 comes back
	if c, ok := z.board(t, o.ID); !ok || c.Change != 10000 || c.Guess || c.Store != 3700 || c.Back != 50000 {
		t.Fatalf("on the desk: %+v; hand-worked 100.00 of change, 37.00 to store, 500.00 back", c)
	}
	o = z.readyAndOut(t, o)
	if o.Delivery.Change != 10000 {
		t.Fatalf("change carried %d; hand-worked 100.00", o.Delivery.Change)
	}
	if r := z.recon(t); r.Cash.FloatOut != 10000 || r.Cash.Expected != -10000 {
		t.Fatalf("the drawer gave %d, expects %d; hand-worked −100.00", r.Cash.FloatOut, r.Cash.Expected)
	}
	checked(t, "ZL-S3 on the way", o.ID)
	o, err = z.given(t, o, 50000, "", 36300)
	noErr(t, err)
	if o.Totals.Total != 36300 || o.Totals.CashRound != 10 || o.PaymentStatus != "paid" {
		t.Fatalf("delivered: total %d round %d %s; hand-worked 363.00, 0.10 rounded off", o.Totals.Total, o.Totals.CashRound, o.PaymentStatus)
	}
	wantCash(t, "ZL-S3 delivered", o, 36300, 36300, 50000, 3700, 10000, "notes")
	checked(t, "ZL-S3 delivered", o.ID)
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 3700 || b.Balance != 3700 {
		t.Fatalf("the customer holds %+v; hand-worked 37.00", b)
	}
	wantBooks(t, "ZL-S3 stored", storeBooks(t, z.branchID), map[string]int64{"store_change": -3700})
	// Rommel holds the ₱500 note: 363.00 + 37.00 + the 100.00 of change to hand back
	if c := z.held(t, z.rider1); c.Owed != 40000 || c.Float != 10000 || c.FloatBack != 10000 || c.Held != 50000 {
		t.Fatalf("Rommel holds %+v; hand-worked 363.00 + 37.00 + 100.00 = 500.00", c)
	}
	h, err := a.HandIn(ctx, z.branchID, z.rider1, uniq("k"), app.HandInInput{Returned: 50000}, z.staff)
	noErr(t, err)
	if h.Owed != 50000 || h.Float != 10000 {
		t.Fatalf("handed in %+v; hand-worked 500.00 of which 100.00 change", h)
	}
	// the drawer: −100.00 + 100.00 + 363.00 + 37.00 = +400.00; the takings 363.00
	r := z.recon(t)
	if r.Total != 36300 || r.Cash.RiderReturned != 36300 || r.Cash.ChangeIn != 3700 || r.Cash.FloatOut != 10000 ||
		r.Cash.FloatIn != 10000 || r.Cash.Expected != 40000 || r.Stored.ChangeIn != 3700 {
		t.Fatalf("the day: total %d cash %+v; hand-worked takings 363.00, drawer +400.00", r.Total, r.Cash)
	}
	checked(t, "ZL-S3 handed in", o.ID)
	walletClean(t)
}

// ZL-S4 (LQ13, LQ14): what the customer hands over at the door is not what
// they said: another note, the exact amount, too little; the change given
// back in cash at the door after all; the door may not store more than the
// customer chose; the desk confirms for a rider back at the store.
func TestPricingSampleZLS4_AtTheDoor(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()

	// said ₱1,000, handed over ₱500: 500.00 − 430.00 = 70.00 stored
	o := z.out(t, z.one(t, 100000, "credit"))
	o, err := z.given(t, o, 50000, "", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S4 gave 500", o, 43000, 43000, 50000, 7000, 0, "credit")
	if o.PaymentStatus != "paid" || storedAt(t, z.cust, z.branchID).Principal != 7000 || changeJournals(t, o.ID) != 1 {
		t.Fatalf("gave 500: %s, holds %d; hand-worked paid, 70.00 stored", o.PaymentStatus, storedAt(t, z.cust, z.branchID).Principal)
	}
	checked(t, "ZL-S4 said 1,000 gave 500", o.ID)
	var title string
	noErr(t, a.DB.QueryRow(ctx, `SELECT title FROM customer_messages WHERE customer_id=$1 AND msg_key='store_change_in'`, z.cust).Scan(&title))
	if !strings.Contains(title, "₱70") {
		t.Fatalf("the message %q does not say ₱70", title)
	}

	// the exact amount: nothing stored, no journal; the customer is told so
	o = z.out(t, z.one(t, 100000, "credit"))
	o, err = z.given(t, o, 43000, "", 43000)
	noErr(t, err)
	if c := o.Cash; c == nil || c.AmountCollected != 43000 || c.AmountGiven == nil || *c.AmountGiven != 43000 || c.ChangeIn != 0 ||
		c.ChangeCash != 0 || c.ChangeTo != "" || o.PaymentStatus != "paid" {
		t.Fatalf("gave 430: %+v %s; hand-worked 430.00 taken, nothing stored or back", o.Cash, o.PaymentStatus)
	}
	if changeJournals(t, o.ID) != 0 || customerMessages(t, z.cust, "store_change_none") != 1 {
		t.Fatalf("gave 430: %d journals, %d messages; hand-worked none and 1", changeJournals(t, o.ID), customerMessages(t, z.cust, "store_change_none"))
	}
	checked(t, "ZL-S4 gave the exact amount", o.ID)

	// too little: 400.00 taken, 30.00 short as ever (P2), nothing stored
	o = z.out(t, z.one(t, 100000, "credit"))
	o, err = z.given(t, o, 40000, "", 43000)
	noErr(t, err)
	if c := o.Cash; c == nil || c.AmountCollected != 40000 || *c.AmountGiven != 40000 || c.ChangeIn != 0 || c.ChangeCash != 0 ||
		c.Short != 3000 || o.PaymentStatus != "unpaid" {
		t.Fatalf("gave 400: %+v %s; hand-worked 400.00 taken, 30.00 short, not paid", o.Cash, o.PaymentStatus)
	}
	if changeJournals(t, o.ID) != 0 {
		t.Fatal("gave 400: something was stored")
	}
	checked(t, "ZL-S4 gave too little", o.ID)

	// the customer wants the change in cash after all: 570.00 back, nothing stored
	o = z.out(t, z.one(t, 100000, "credit"))
	o, err = z.given(t, o, 100000, "cash", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S4 cash after all", o, 43000, 43000, 100000, 0, 57000, "cash")
	if o.ChangeTo != "credit" || changeJournals(t, o.ID) != 0 || customerMessages(t, z.cust, "store_change_none") != 3 {
		t.Fatalf("cash after all: chose %s, %d journals, %d messages; hand-worked the choice kept, nothing stored, told",
			o.ChangeTo, changeJournals(t, o.ID), customerMessages(t, z.cust, "store_change_none"))
	}
	checked(t, "ZL-S4 the change in cash after all", o.ID)
	// so far Rommel holds 500 + 430 + 400 + (1,000 − 570) = 1,760.00, and owes the same: 500 + 430 + 400 + 430
	if c := z.held(t, z.rider1); c.Owed != 176000 || c.Pending != 4 || c.Float != 0 {
		t.Fatalf("Rommel holds %+v; hand-worked 1,760.00, no change given", c)
	}
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 7000 {
		t.Fatalf("the customer holds %+v; hand-worked 70.00", b)
	}

	// chose cash: the door may not store it (that needs the customer's yes, batch 2)
	o = z.out(t, z.one(t, 100000, "cash"))
	if o.TenderChange != nil || o.ChangeTo != "cash" || o.Delivery.Change != 57000 {
		t.Fatalf("chose cash: %s %+v, change carried %d; hand-worked 570.00 carried as ever", o.ChangeTo, o.TenderChange, o.Delivery.Change)
	}
	_, err = z.given(t, o, 100000, "credit", 43000)
	wantCode(t, err, "CHANGE_NOT_ASKED")
	_, err = z.given(t, o, 100000, "notes", 43000)
	wantCode(t, err, "CHANGE_NOT_ASKED")
	checked(t, "ZL-S4 the door may not store what was not asked", o.ID)
	// the old page still works for it: what the rider keeps
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, z.rider1, 43000, nil, 43000)
	noErr(t, err)
	if c := o.Cash; c == nil || c.AmountCollected != 43000 || c.AmountGiven != nil || c.ChangeIn != 0 || c.ChangeCash != 0 {
		t.Fatalf("chose cash, the old page: %+v", o.Cash)
	}
	checked(t, "ZL-S4 chose cash, delivered", o.ID)

	// nothing said when ordering: what is handed over is written down, the change goes back
	o = z.out(t, z.one(t, 0, ""))
	o, err = z.given(t, o, 50000, "", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S4 nothing said", o, 43000, 43000, 50000, 0, 7000, "cash")
	if o.ChangeTo != "" || changeJournals(t, o.ID) != 0 {
		t.Fatalf("nothing said: %q, %d journals", o.ChangeTo, changeJournals(t, o.ID))
	}
	checked(t, "ZL-S4 nothing said, 500 handed over", o.ID)

	// chose notes; at the door ₱500 instead of ₱1,000: 70.00 = 50.00 back + 20.00 stored; to cash is allowed, to credit is not
	o = z.one(t, 100000, "notes")
	if c := o.TenderChange; c == nil || c.Back != 55000 || c.Store != 2000 {
		t.Fatalf("chose notes: %+v; hand-worked 570.00 = 550.00 back + 20.00 stored", o.TenderChange)
	}
	o = z.out(t, o)
	if o.Delivery.Change != 55000 {
		t.Fatalf("chose notes: change carried %d; hand-worked 550.00", o.Delivery.Change)
	}
	_, err = z.given(t, o, 50000, "credit", 43000)
	wantCode(t, err, "CHANGE_NOT_ASKED")
	o, err = z.given(t, o, 50000, "", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S4 notes, gave 500", o, 43000, 43000, 50000, 2000, 5000, "notes")
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 9000 {
		t.Fatalf("the customer holds %+v; hand-worked 70.00 + 20.00 = 90.00", b)
	}
	checked(t, "ZL-S4 notes, another note at the door", o.ID)

	// the desk confirms for a rider back at the store, saying what was handed over: stored the same
	o = z.out(t, z.one(t, 100000, "credit"))
	res, err := a.RiderBack(ctx, z.branchID, z.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: o.ID, Outcome: "delivered", Due: 43000, Collected: 43000}}}, z.staff)
	if err == nil && len(res.Skipped) == 0 {
		t.Fatal("the desk confirmed without saying what was handed over")
	}
	g1000 := int64(100000)
	_, err = a.RiderBack(ctx, z.branchID, z.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: o.ID, Outcome: "delivered", Due: 43000, Given: &g1000}}}, z.staff)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	wantCash(t, "ZL-S4 the desk confirms", o, 43000, 43000, 100000, 57000, 0, "credit")
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 66000 {
		t.Fatalf("the customer holds %+v; hand-worked 90.00 + 570.00 = 660.00", b)
	}
	checked(t, "ZL-S4 confirmed at the desk", o.ID)
	wantBooks(t, "ZL-S4", storeBooks(t, z.branchID), map[string]int64{"store_change": -66000})
	walletClean(t)
}

// ZL-S5 (LQ1–LQ4, LQ14): 10% off after the rider set off: 391.90, 391.00 in
// cash; the ₱1,000 stores 609.00.
func TestPricingSampleZLS5_DiscountOnTheWay(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o := z.out(t, z.one(t, 100000, "credit"))
	checked(t, "ZL-S5 on the way", o.ID)
	// 381.00 × 10% = 38.10 off; 430.00 − 38.10 = 391.90; in cash 391.00; 1,000.00 − 391.00 = 609.00
	o, err := a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000, Reason: "送晚了"}, z.staff)
	noErr(t, err)
	if c := o.TenderChange; o.Totals.Total != 39190 || o.Totals.StaffDiscount != 3810 || o.CashDue == nil || *o.CashDue != 39100 ||
		c == nil || c.Store != 60900 || c.Back != 0 {
		t.Fatalf("10%% off: total %d off %d cash %v change %+v; hand-worked 391.90, 38.10 off, 391.00 in cash, 609.00 to store",
			o.Totals.Total, o.Totals.StaffDiscount, o.CashDue, o.TenderChange)
	}
	checked(t, "ZL-S5 10% off on the way", o.ID)
	if c, ok := z.board(t, o.ID); !ok || c.Store != 60900 || c.Back != 100000 {
		t.Fatalf("on the desk: %+v; hand-worked 609.00 to store, 1,000.00 back", c)
	}
	// the page still saying 430.00 is refused
	_, err = z.given(t, o, 100000, "", 43000)
	if due := dueChanged(t, err); due != "39100" {
		t.Fatalf("to take %s, hand-worked 391.00", due)
	}
	o, err = z.given(t, o, 100000, "", 39100)
	noErr(t, err)
	if o.Totals.Total != 39100 || o.Totals.CashRound != 90 || o.PaymentStatus != "paid" {
		t.Fatalf("delivered: total %d round %d; hand-worked 391.00, 0.90 rounded off", o.Totals.Total, o.Totals.CashRound)
	}
	wantCash(t, "ZL-S5 delivered", o, 39100, 39100, 100000, 60900, 0, "credit")
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 60900 {
		t.Fatalf("the customer holds %+v; hand-worked 609.00", b)
	}
	checked(t, "ZL-S5 delivered", o.ID)
	if c := z.held(t, z.rider1); c.Owed != 100000 {
		t.Fatalf("Rommel holds %+v; hand-worked 391.00 + 609.00 = 1,000.00", c)
	}
	walletClean(t)
}

// ZL-S7 (LQ14, W60): more change than one order may store; and where
// nothing may be stored: the country, the store's switch, a customer not
// known, the most one customer holds, accounts frozen.
func TestPricingSampleZLS7_Limits(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	set31 := z.item(t, "set31", 3100)
	small := app.QuoteLineInput{ItemID: set31, Qty: 1}
	// 31.00 + 49.00 = 80.00 paid with 2,000.00: 1,920.00 is more than 999.00
	_, err := z.place(t, 200000, "credit", false, small)
	wantCode(t, err, "CHANGE_TOO_BIG")
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1`, z.branchID).Scan(&n))
	if n != 0 {
		t.Fatalf("%d orders placed with a way refused", n)
	}
	// the notes way: 1,900.00 back, 20.00 stored
	o, err := z.place(t, 200000, "notes", false, small)
	noErr(t, err)
	if c := o.TenderChange; o.Totals.Total != 8000 || c == nil || c.Back != 190000 || c.Store != 2000 {
		t.Fatalf("placed: total %d %+v; hand-worked 80.00, 1,900.00 back and 20.00 stored", o.Totals.Total, o.TenderChange)
	}
	checked(t, "ZL-S7 notes", o.ID)
	// said ₱1,000 (920.00, within 999.00), hands over 2,000.00 at the door: all of 1,920.00 is refused, nothing written
	o, err = z.place(t, 100000, "credit", false, small)
	noErr(t, err)
	if c := o.TenderChange; c == nil || c.Store != 92000 {
		t.Fatalf("placed: %+v; hand-worked 920.00 to store", o.TenderChange)
	}
	o = z.out(t, o)
	_, err = z.given(t, o, 200000, "", 8000)
	wantCode(t, err, "CHANGE_TOO_BIG")
	var ae *app.Error
	if errors.As(err, &ae); ae == nil || ae.Details.(map[string]any)["max"] != int64(99900) {
		t.Fatalf("CHANGE_TOO_BIG says %+v; hand-worked at most 999.00", ae)
	}
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.FulfillmentStatus == "delivered" || o.Cash != nil || changeJournals(t, o.ID) != 0 {
		t.Fatalf("refused, yet %s cash %+v", o.FulfillmentStatus, o.Cash)
	}
	checked(t, "ZL-S7 too much at the door", o.ID)
	// the rider gives the notes back instead: 1,900.00 back, 20.00 stored
	o, err = z.given(t, o, 200000, "notes", 8000)
	noErr(t, err)
	wantCash(t, "ZL-S7 notes at the door", o, 8000, 8000, 200000, 2000, 190000, "notes")
	checked(t, "ZL-S7 delivered", o.ID)

	// the store's switch off: no new choice; what was chosen before is still done
	before := z.out(t, z.one(t, 100000, "credit"))
	off := false
	noErr(t, a.SavePaySettings(ctx, z.branchID, app.PaySettingsInput{Cash: true, Card: true, ChangeCredit: &off}, z.staff))
	if r, err := a.ChangeRuleOf(ctx, z.branchID, z.cust); err != nil || r.Allowed || r.Why != "store" {
		t.Fatalf("the switch off: %+v %v", r, err)
	}
	if p, err := a.PayOptions(ctx, z.branchID); err != nil || p.ChangeCredit || !p.ChangeOn || p.ChangeCap != 99900 {
		t.Fatalf("pay options: %+v %v", p, err)
	}
	_, err = z.place(t, 100000, "credit", false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	wantCode(t, err, "CHANGE_OFF")
	// in cash it is placed as ever
	o, err = z.place(t, 100000, "cash", false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	noErr(t, err)
	checked(t, "ZL-S7 switch off, in cash", o.ID)
	before, err = z.given(t, before, 100000, "", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S7 chosen before the switch", before, 43000, 43000, 100000, 57000, 0, "credit")
	checked(t, "ZL-S7 chosen before the switch went off", before.ID)
	on := true
	noErr(t, a.SavePaySettings(ctx, z.branchID, app.PaySettingsInput{Cash: true, Card: true, ChangeCredit: &on}, z.staff))

	// the most a customer holds: 590.00 held (20.00 + 570.00), the cap set to 1,000.00 leaves room for 410.00
	if b := storedAt(t, z.cust, z.branchID); b.Principal != 59000 {
		t.Fatalf("the customer holds %+v; hand-worked 20.00 + 570.00 = 590.00", b)
	}
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 100000}))
	t.Cleanup(func() {
		noErr(t, a.SaveStoredCountry(context.Background(), app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	})
	if r, err := a.ChangeRuleOf(ctx, z.branchID, z.cust); err != nil || !r.Allowed || r.Room == nil || *r.Room != 41000 {
		t.Fatalf("room %+v %v; hand-worked 1,000.00 − 590.00 = 410.00", r, err)
	}
	_, err = z.place(t, 100000, "credit", false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	wantCode(t, err, "STORED_CAP")
	// 500.00 − 430.00 = 70.00 fits
	o, err = z.place(t, 50000, "credit", false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	noErr(t, err)
	checked(t, "ZL-S7 within the room", o.ID)
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))

	// the customer's account frozen: nothing more goes in; the rider gives the change back
	frozen := z.out(t, z.one(t, 100000, "credit"))
	acct := storedAt(t, z.cust, z.branchID).AccountID
	noErr(t, a.AdminFreezeCredit(ctx, adminActor(t), acct, true, "核对中"))
	if r, err := a.ChangeRuleOf(ctx, z.branchID, z.cust); err != nil || r.Allowed || r.Why != "frozen" {
		t.Fatalf("frozen: %+v %v", r, err)
	}
	_, err = z.given(t, frozen, 100000, "", 43000)
	wantCode(t, err, "CHANGE_OFF")
	frozen, err = a.GetOrder(ctx, frozen.ID)
	noErr(t, err)
	if c := frozen.TenderChange; c == nil || c.Why != "frozen" || c.Store != 0 || c.Back != 57000 {
		t.Fatalf("frozen, the order says %+v; hand-worked all 570.00 back, why frozen", frozen.TenderChange)
	}
	frozen, err = z.given(t, frozen, 100000, "cash", 43000)
	noErr(t, err)
	wantCash(t, "ZL-S7 frozen", frozen, 43000, 43000, 100000, 0, 57000, "cash")
	checked(t, "ZL-S7 frozen, the change in cash", frozen.ID)
	noErr(t, a.AdminFreezeCredit(ctx, adminActor(t), acct, false, "好了"))

	// the country's switch off: no such thing here
	_, err = a.DB.Exec(ctx, `UPDATE cash_rules SET change_credit=false WHERE country='PH'`)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `UPDATE cash_rules SET change_credit=true WHERE country='PH'`)
		noErr(t, err)
	})
	if r, err := a.ChangeRuleOf(ctx, z.branchID, z.cust); err != nil || r.Allowed || r.Why != "country" {
		t.Fatalf("the country off: %+v %v", r, err)
	}
	if p, err := a.PayOptions(ctx, z.branchID); err != nil || p.ChangeOn {
		t.Fatalf("pay options with the country off: %+v %v", p, err)
	}
	_, err = z.place(t, 100000, "notes", false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	wantCode(t, err, "CHANGE_OFF")
	_, err = a.DB.Exec(ctx, `UPDATE cash_rules SET change_credit=true, verified_at=NULL WHERE country='PH'`)
	noErr(t, err)
	// its cash table not checked: all of it may still be stored, "the notes back" is not offered (brian 2026-12-28, ZL-S12)
	if r, err := a.ChangeRuleOf(ctx, z.branchID, z.cust); err != nil || !r.Allowed || r.Why != "" || len(r.Notes) != 0 {
		t.Fatalf("the table not checked: %+v %v", r, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE cash_rules SET verified_at=now() WHERE country='PH'`)
	noErr(t, err)
	// stored value off in the country
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: false, Cap: 5000000}))
	if r, err := a.ChangeRuleOf(ctx, z.branchID, z.cust); err != nil || r.Allowed || r.Why != "country" {
		t.Fatalf("stored value off: %+v %v", r, err)
	}
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))

	// nobody logged in: the quote says so
	at := z.cbd()
	q, err := a.CreateQuote(ctx, z.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: z.set381, Qty: 1}}}, "")
	noErr(t, err)
	if q.Change == nil || q.Change.Allowed || q.Change.Why != "customer" {
		t.Fatalf("nobody logged in: %+v", q.Change)
	}
	walletClean(t)
}

// The customer chooses another way after ordering (§4.3): until the order
// is given to a rider, held to the rule as a new choice is; after that it
// is said at the door. 430.00 paid with ₱1,000: 570.00 of change, 550.00 of
// it in notes (500 + 50) and 20.00 left over.
func TestChangeWayAfterOrdering(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	placed := func(tender int64, to string) (string, *app.Order) {
		t.Helper()
		q, err := a.CreateQuote(ctx, z.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &z.home,
			Items: []app.QuoteLineInput{{ItemID: z.set381, Qty: 1}}}, z.phone)
		noErr(t, err)
		in := app.PlaceOrderInput{QuoteID: q.ID, ChangeTo: to}
		if tender > 0 {
			in.CashTender = &tender
		}
		out, err := a.PlaceOrder(ctx, z.slug, z.phone, uniq("k"), in)
		noErr(t, err)
		return out.AccessToken, z.page(t, out.AccessToken)
	}

	// said ₱1,000 and nothing of the change: back in cash, another way is open
	token, o := placed(100000, "")
	if o.ChangeTo != "" || o.TenderChange != nil || o.ChangeOpen == nil || !o.ChangeOpen.Allowed || o.ChangeOpen.Max != 99900 {
		t.Fatalf("placed: way %q change %+v open %+v; hand-worked nothing chosen, another way open under 999.00 an order",
			o.ChangeTo, o.TenderChange, o.ChangeOpen)
	}
	// all of it into the balance: 570.00
	o, err := a.CustomerSetChangeTo(ctx, token, "credit")
	noErr(t, err)
	if c := o.TenderChange; o.ChangeTo != "credit" || c == nil || c.Back != 0 || c.Store != 57000 || c.Done {
		t.Fatalf("to the balance: %s %+v; hand-worked 570.00 stored, none back", o.ChangeTo, o.TenderChange)
	}
	checked(t, "the way changed to the balance", o.ID)
	// the notes back: 550.00 back, 20.00 stored; said twice, once done
	for range 2 {
		o, err = a.CustomerSetChangeTo(ctx, token, "notes")
		noErr(t, err)
	}
	if c := o.TenderChange; o.ChangeTo != "notes" || c == nil || c.Back != 55000 || c.Store != 2000 {
		t.Fatalf("the notes back: %s %+v; hand-worked 550.00 back, 20.00 stored", o.ChangeTo, o.TenderChange)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='order.change_to'`, o.ID).Scan(&n))
	if n != 2 {
		t.Fatalf("%d changes of the way written down; hand-worked 2 (to the balance, to the notes)", n)
	}
	_, err = a.CustomerSetChangeTo(ctx, token, "gold")
	wantCode(t, err, "VALIDATION")
	_, err = a.CustomerSetChangeTo(ctx, "no-such-order", "cash")
	wantCode(t, err, "NOT_FOUND")
	checked(t, "the way changed to the notes", o.ID)

	// given to a rider: the change to carry was worked out (550.00), another way is said at the door
	o = z.out(t, o)
	if o.Delivery == nil || o.Delivery.Change != 55000 {
		t.Fatalf("on the way: %+v; hand-worked 550.00 of change carried", o.Delivery)
	}
	_, err = a.CustomerSetChangeTo(ctx, token, "cash")
	wantCode(t, err, "CHANGE_WAY_CLOSED")
	if p := z.page(t, token); p.ChangeOpen != nil || p.ChangeTo != "notes" {
		t.Fatalf("with the rider: way %q open %+v; hand-worked the notes, closed", p.ChangeTo, p.ChangeOpen)
	}
	o, err = z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	wantCash(t, "the way chosen after ordering", o, 43000, 43000, 100000, 2000, 55000, "notes")
	if p := z.page(t, token); p.ChangeOpen != nil || p.TenderChange == nil || !p.TenderChange.Done || p.TenderChange.Store != 2000 ||
		p.TenderChange.Back != 55000 {
		t.Fatalf("delivered, the customer's page: open %+v change %+v; hand-worked 20.00 stored, 550.00 back", p.ChangeOpen, p.TenderChange)
	}
	_, err = a.CustomerSetChangeTo(ctx, token, "cash")
	wantCode(t, err, "INVALID_STATE")
	checked(t, "the way chosen after ordering, delivered", o.ID)

	// nothing said of what they pay with: nothing to choose
	token, o = placed(0, "")
	if o.ChangeOpen != nil {
		t.Fatalf("no note said, yet a way is open: %+v", o.ChangeOpen)
	}
	_, err = a.CustomerSetChangeTo(ctx, token, "credit")
	wantCode(t, err, "INVALID_STATE")
	// the exact amount: no change
	token, o = placed(43000, "")
	_, err = a.CustomerSetChangeTo(ctx, token, "credit")
	wantCode(t, err, "INVALID_STATE")
	if o.ChangeOpen != nil {
		t.Fatalf("the exact amount, yet a way is open: %+v", o.ChangeOpen)
	}

	// ₱2,000: 1,570.00 of change is more than 999.00 an order; the notes back leaves 20.00
	token, o = placed(200000, "")
	_, err = a.CustomerSetChangeTo(ctx, token, "credit")
	wantCode(t, err, "CHANGE_TOO_BIG")
	o, err = a.CustomerSetChangeTo(ctx, token, "notes")
	noErr(t, err)
	if c := o.TenderChange; c == nil || c.Back != 155000 || c.Store != 2000 {
		t.Fatalf("₱2,000, the notes back: %+v; hand-worked 1,550.00 back, 20.00 stored", o.TenderChange)
	}
	checked(t, "₱2,000, the notes back", o.ID)

	// the store's switch off: one who chose nothing has nothing to choose; one who chose to store may still take cash
	kept, k := placed(100000, "credit")
	token, o = placed(100000, "")
	off := false
	noErr(t, a.SavePaySettings(ctx, z.branchID, app.PaySettingsInput{Cash: true, Card: true, ChangeCredit: &off}, z.staff))
	if p := z.page(t, token); p.ChangeOpen != nil {
		t.Fatalf("the switch off, nothing chosen, yet a way is open: %+v", p.ChangeOpen)
	}
	_, err = a.CustomerSetChangeTo(ctx, token, "credit")
	wantCode(t, err, "CHANGE_OFF")
	if p := z.page(t, kept); p.ChangeOpen == nil || p.ChangeOpen.Allowed || p.ChangeOpen.Why != "store" || p.TenderChange == nil ||
		p.TenderChange.Store != 57000 {
		t.Fatalf("the switch off, chosen before: open %+v change %+v; hand-worked still 570.00 to store, cash may be chosen",
			p.ChangeOpen, p.TenderChange)
	}
	k, err = a.CustomerSetChangeTo(ctx, kept, "cash")
	noErr(t, err)
	if k.ChangeTo != "cash" || k.TenderChange != nil {
		t.Fatalf("back in cash: %s %+v", k.ChangeTo, k.TenderChange)
	}
	// and not back again while the switch is off
	_, err = a.CustomerSetChangeTo(ctx, kept, "credit")
	wantCode(t, err, "CHANGE_OFF")
	checked(t, "the switch off, back in cash", k.ID)
	walletClean(t)
}

// page is the customer's own page of the order.
func (z *zlShop) page(t *testing.T, token string) *app.Order {
	t.Helper()
	a, ctx := mapsOn(), context.Background()
	o, err := a.OrderByToken(ctx, token)
	noErr(t, err)
	noErr(t, a.CustomerOrderView(ctx, o))
	return o
}
