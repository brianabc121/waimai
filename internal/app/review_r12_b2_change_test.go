package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of main d70f746, batch 2 (docs/reviews/R12-d70f746.md §7.2):
// change kept as a balance. The store is ZL-S1's: one 381.00 set to 马卡蒂
// CBD is 381.00 + 49.00 = 430.00.

// B35…-1 (W61, §4.10): the rider wrote down ₱1,000 of a ₱500 note: 570.00
// stored instead of 70.00. Before the cash is counted the customer's balance
// is frozen, or the country stops storing change, or the most one order may
// store is set below 70.00: the 500.00 too much still comes back; more than
// is stored now cannot go in.
//
//	500.00 − 430.00 = 70.00 is to stay, 570.00 − 70.00 = 500.00 comes back;
//	the rider owes 430.00 + 70.00 = 500.00
func TestReviewR12B2TooMuchStoredComesBack(t *testing.T) {
	ctx, a := context.Background(), mapsOn()
	for name, stop := range map[string]func(t *testing.T, z *zlShop){
		"the customer frozen": func(t *testing.T, z *zlShop) {
			noErr(t, a.AdminFreezeCredit(ctx, app.AdminActor{ID: 1}, storedAt(t, z.cust, z.branchID).AccountID, true, "账号被盗"))
		},
		"the country's switch off": func(t *testing.T, z *zlShop) {
			_, err := a.DB.Exec(ctx, `UPDATE cash_rules SET change_credit=false WHERE country='PH'`)
			noErr(t, err)
		},
		"at most 50.00 an order": func(t *testing.T, z *zlShop) {
			_, err := a.DB.Exec(ctx, `UPDATE cash_rules SET change_max=5000 WHERE country='PH'`)
			noErr(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			z := newZLShop(t)
			o := z.out(t, z.one(t, 100000, "credit"))
			o, err := z.given(t, o, 100000, "", 43000)
			noErr(t, err)
			wantCash(t, "as the rider wrote it", o, 43000, 43000, 100000, 57000, 0, "credit")
			cash := o.Cash.ID
			stop(t, z)
			// more cannot be stored now: ₱1,200 would store 770.00
			_, err = a.FixChange(ctx, cash, uniq("k"), app.ChangeFixInput{Given: 120000, ChangeTo: "credit", Reason: "rider_typo"}, z.staff)
			if err == nil {
				t.Fatal("200.00 more was stored")
			}
			checked(t, "nothing more stored", o.ID)

			f, err := a.FixChange(ctx, cash, uniq("k"), app.ChangeFixInput{Given: 50000, ChangeTo: "credit", Reason: "customer_gave"}, z.staff)
			noErr(t, err)
			if f.Moved != -50000 || f.Lost != 0 || f.Store != 7000 {
				t.Fatalf("corrected %+v; hand-worked 500.00 taken back, 70.00 stays", f)
			}
			o, err = a.GetOrder(ctx, o.ID)
			noErr(t, err)
			wantCash(t, "corrected", o, 43000, 43000, 50000, 7000, 0, "credit")
			if b := storedAt(t, z.cust, z.branchID); b.Principal != 7000 {
				t.Fatalf("the customer holds %d; hand-worked 70.00", b.Principal)
			}
			if c := z.held(t, z.rider1); c.Owed != 50000 {
				t.Fatalf("the rider owes %d; hand-worked 430.00 + 70.00 = 500.00", c.Owed)
			}
			checked(t, "corrected", o.ID)
			walletClean(t)
		})
	}
	cashRuleOn(t, 100, "down")
}

// B35…-9 (§4.11): the customer chose to have the change stored, then the
// store turned the switch off. The choice stands: another note, or a way
// that stores less, is still written down; nothing that stores more.
//
//	₱500 for 430.00: 70.00 stored; ₱1,000 with the notes back: 550.00 back, 20.00 stored
func TestReviewR12B2ChosenBeforeTheSwitchWentOff(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	off := func(on bool) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE branches SET change_credit=$2 WHERE id=$1`, z.branchID, on)
		noErr(t, err)
	}
	credit, notes, cash := z.one(t, 100000, "credit"), z.one(t, 100000, "notes"), z.one(t, 100000, "cash")
	off(false)
	v, err := a.StaffChange(ctx, credit.ID)
	noErr(t, err)
	if v.Rule == nil || v.Rule.Allowed || v.Rule.Why != "store" || v.Rule.UpTo != "credit" {
		t.Fatalf("what the desk may still write for a customer who chose it: %+v", v.Rule)
	}
	t500, t1000 := int64(50000), int64(100000)
	o, err := a.StaffSetChange(ctx, credit.ID, app.StaffChangeInput{CashTender: &t500, ChangeTo: "credit"}, z.staff)
	noErr(t, err)
	if c := o.TenderChange; o.ChangeTo != "credit" || c == nil || c.Store != 7000 || c.Back != 0 {
		t.Fatalf("₱500, stored: %q %+v; hand-worked 70.00 stored", o.ChangeTo, o.TenderChange)
	}
	checked(t, "₱500, stored", o.ID)
	if customerMessages(t, z.cust, "store_change_asked") != 1 {
		t.Fatal("the customer was not told of the note written down for them")
	}
	o, err = a.StaffSetChange(ctx, credit.ID, app.StaffChangeInput{CashTender: &t1000, ChangeTo: "notes"}, z.staff)
	noErr(t, err)
	if c := o.TenderChange; c == nil || c.Store != 2000 || c.Back != 55000 {
		t.Fatalf("₱1,000, the notes back: %+v; hand-worked 550.00 back, 20.00 stored", o.TenderChange)
	}
	checked(t, "the notes back", o.ID)

	// the customer who said the notes: less may be stored, not more
	_, err = a.StaffSetChange(ctx, notes.ID, app.StaffChangeInput{ChangeTo: "credit"}, z.staff)
	wantCode(t, err, "CHANGE_OFF")
	// the customer who said all in cash: a new choice, which the store takes no more
	_, err = a.StaffSetChange(ctx, cash.ID, app.StaffChangeInput{ChangeTo: "notes"}, z.staff)
	wantCode(t, err, "CHANGE_OFF")
	_, err = z.place(t, 100000, "credit", false, app.QuoteLineInput{ItemID: z.set381, Qty: 1})
	wantCode(t, err, "CHANGE_OFF")
	// the customer's own page the same
	if p := z.page(t, tokenOf(t, notes.ID)); p.ChangeOpen == nil || p.ChangeOpen.Allowed || p.ChangeOpen.UpTo != "notes" {
		t.Fatalf("the page of a customer who chose the notes: %+v", p.ChangeOpen)
	}
	_, err = a.CustomerSetChangeTo(ctx, tokenOf(t, notes.ID), "credit")
	wantCode(t, err, "CHANGE_OFF")
	checked(t, "the notes, as chosen", notes.ID)

	// at the door it is stored as chosen
	o = z.out(t, notes)
	o, err = z.given(t, o, 100000, "", 43000)
	noErr(t, err)
	wantCash(t, "chosen before the switch went off", o, 43000, 43000, 100000, 2000, 55000, "notes")
	checked(t, "chosen before the switch went off", o.ID)
	walletClean(t)
}

// B35…-7 (§14.1): an order under a number alone, whose account was made
// after it and is frozen: the desk and the rider are told so before the
// customer is asked, not refused at the door.
func TestReviewR12B2RuleOfTheNumbersOwnAccount(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	at := z.cbd()
	phone := freshPhone()
	tender := int64(50000)
	place := func() *app.Order {
		t.Helper()
		out, err := a.PlaceStaffOrder(ctx, z.branchID, z.staff, uniq("k"), app.StaffOrderInput{Member: app.MemberInput{Phone: phone,
			Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1], PinSource: "staff"}, ServiceType: "delivery", Accept: true,
			Items: []app.StaffLine{{ItemID: z.set381, Qty: 1}}, CashTender: &tender})
		noErr(t, err)
		return out.Order
	}
	first, second := place(), place()
	rule := func(step string, allowed bool, why string) {
		t.Helper()
		v, err := a.StaffChange(ctx, first.ID)
		noErr(t, err)
		if v.Rule == nil || v.Rule.Allowed != allowed || v.Rule.Why != why {
			t.Fatalf("%s, the desk: %+v; want allowed %v %q", step, v.Rule, allowed, why)
		}
	}
	rule("no account yet", true, "")
	// the second order's 70.00 makes the number its account, which the platform freezes
	second = z.readyAndOut(t, second)
	second, err := a.RiderDeliverGiven(ctx, second.Delivery.ID, z.rider1, app.DoorCash{Given: 50000, ChangeTo: "credit", Agreed: true}, 43000)
	noErr(t, err)
	checked(t, "the second order", second.ID)
	var cust int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&cust))
	noErr(t, a.AdminFreezeCredit(ctx, app.AdminActor{ID: 1}, storedAt(t, cust, z.branchID).AccountID, true, "账号被盗"))
	rule("its account frozen", false, "frozen")

	o := z.readyAndOut(t, first)
	list, err := a.RiderTasks(ctx, z.rider1)
	noErr(t, err)
	noErr(t, a.ForRider(ctx, list...))
	seen := false
	for _, x := range list {
		if x.ID == o.ID {
			seen = true
			if x.DoorRule != nil && x.DoorRule.Allowed {
				t.Fatalf("the rider is offered to store it: %+v", x.DoorRule)
			}
		}
	}
	if !seen {
		t.Fatal("the rider does not see the order")
	}
	// refused at the door as before, and given back in cash
	_, err = z.given(t, o, 50000, "credit", 43000)
	if err == nil {
		t.Fatal("stored in a frozen balance")
	}
	o, err = z.given(t, o, 50000, "cash", 43000)
	noErr(t, err)
	wantCash(t, "back in cash", o, 43000, 43000, 50000, 0, 7000, "cash")
	checked(t, "back in cash", o.ID)
	walletClean(t)
}
