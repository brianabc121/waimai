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

// Paying the platform's fees (docs/PLATFORM_FEE_DESIGN.md §4.5, §4.7; the
// second batch): what a merchant says it sent is booked when the platform
// confirms it, the platform's own changes carry their reason. What the
// platform owes for its coupons is another book, the merchant's balance
// (merchant_balance.go), never set against the fees by itself. The samples
// worked by hand are in balance_check_test.go (B-S74 to B-S76, B-S82,
// B-S83); here the helpers and what is refused.

// feeAccts is a merchant's fee book of a currency: its five accounts.
// Due is what it owes (below 0: paid ahead); Charged is never above 0, the
// other three never below; together they are 0 (W63).
type feeAccts struct{ Due, Charged, Received, Offset, Waived int64 }

func feeBookOf(t *testing.T, merchantID int64, currency string) feeAccts {
	t.Helper()
	var b feeAccts
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'fee_due'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'fee_charged'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'fee_received'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'fee_offset'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'fee_waived'), 0)
		FROM wallet_accounts WHERE merchant_id = $1 AND currency = $2 AND starts_with(kind, 'fee_')`, merchantID, currency).
		Scan(&b.Due, &b.Charged, &b.Received, &b.Offset, &b.Waived))
	return b
}

// book checks the merchant's fee book in pesos.
func (s *feeStore) book(t *testing.T, step string, want feeAccts) {
	t.Helper()
	got := feeBookOf(t, s.merchantID, "PHP")
	if got != want {
		t.Fatalf("%s: the fee book is %+v, want %+v", step, got, want)
	}
	if sum := got.Due + got.Charged + got.Received + got.Offset + got.Waived; sum != 0 {
		t.Fatalf("%s: the fee book adds up to %d", step, sum)
	}
}

// feeBookLine is a journal of the fee book: what it did to what is owed, and
// to which other account.
type feeBookLine struct {
	Kind, Key string
	Due       int64
	Other     string
	OtherBy   int64
	DueAfter  int64
}

func feeJournals(t *testing.T, merchantID int64) []feeBookLine {
	t.Helper()
	var out []feeBookLine
	rows, err := testApp.DB.Query(context.Background(), `SELECT j.kind, j.idem_key, COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'fee_due'), 0),
			COALESCE(max(w.kind) FILTER (WHERE w.kind <> 'fee_due'), ''), COALESCE(sum(p.amount) FILTER (WHERE w.kind <> 'fee_due'), 0),
			COALESCE(max(p.balance_after) FILTER (WHERE w.kind = 'fee_due'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.merchant_id = $1 AND starts_with(j.kind, 'fee_') GROUP BY j.id ORDER BY j.id`, merchantID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var l feeBookLine
		noErr(t, rows.Scan(&l.Kind, &l.Key, &l.Due, &l.Other, &l.OtherBy, &l.DueAfter))
		out = append(out, l)
	}
	noErr(t, rows.Err())
	return out
}

// feePayAccount is a way to pay the platform in the Philippines.
func feePayAccount(t *testing.T) *app.FeePayAccount {
	t.Helper()
	acc, err := testApp.SaveFeePayAccount(context.Background(), adminActor(t), 0, app.FeePayAccountInput{Country: "PH", Title: uniq("GCash"),
		Holder: "Hippo Order Inc.", AccountNo: "0917 000 0000", Note: "转账备注写店名", Active: true})
	noErr(t, err)
	return acc
}

// feeProof is a photo of a transfer the owner took.
func (s *feeStore) feeProof(t *testing.T, owner *app.User) int64 {
	t.Helper()
	id, err := testApp.AddFeeFile(context.Background(), "proof", s.branchID, owner.ID,
		app.Upload{Data: smallJPEG(t), By: app.UploadActor{Type: "staff", ID: owner.ID}})
	noErr(t, err)
	return id
}

// say is the owner saying the merchant sent so much to the platform.
func (s *feeStore) say(t *testing.T, owner *app.User, account, amount int64) *app.FeePayment {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	p, err := testApp.SubmitFeePayment(context.Background(), owner, s.branchID, uniq("pay"), app.FeePayInput{Amount: amount,
		AccountID: account, PaidAt: &at, RefTail: "A1B2", ProofID: s.feeProof(t, owner)})
	noErr(t, err)
	if p.Status != "submitted" || p.Amount != amount || p.Source != "merchant" || !p.Proof || p.Confirmed != nil {
		t.Fatalf("a payment sent in: %+v", p)
	}
	return p
}

// most is the limit an error of the fee book names.
func mostOf(t *testing.T, err error, code string) int64 {
	t.Helper()
	wantCode(t, err, code)
	var e *app.Error
	errors.As(err, &e)
	d, _ := e.Details.(map[string]any)
	n, ok := d["most"].(int64)
	if !ok {
		t.Fatalf("%s says no limit: %#v", code, e.Details)
	}
	return n
}

// feeNotesSent sends the notes that wait: they are queued with what they
// tell of and go by the worker (review d70f746 B44-7).
func feeNotesSent(t *testing.T) {
	t.Helper()
	noErr(t, testApp.RunJobs(context.Background()))
}

// feeTexts catches the notes about platform fees sent to stores.
func feeTexts(t *testing.T) map[int64][]string {
	t.Helper()
	notes := map[int64][]string{}
	testApp.SendTap = func(from, to, kind, text, ex string, send func() error) error {
		if id, ok := strings.CutPrefix(to, "s_"); ok && strings.Contains(text, "平台服务费") {
			var bid int64
			fmt.Sscan(id, &bid)
			notes[bid] = append(notes[bid], text)
		}
		return send()
	}
	t.Cleanup(func() { testApp.SendTap = nil })
	return notes
}

// What a store may do about paying, and what is refused before anything
// is written.
func TestPlatformFeePaySubmit(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner := hireOwner(t, s.store)
	acc := feePayAccount(t)
	o := s.pickup(t, false, 39000)
	s.book(t, "one mall order", feeAccts{Due: 1950, Charged: -1950})

	// the ways to pay the store is shown: those of its money that are on
	accs, err := a.FeePayAccounts(ctx, s.branchID, "")
	noErr(t, err)
	if !slices.ContainsFunc(accs, func(x *app.FeePayAccount) bool {
		return x.ID == acc.ID && x.Currency == "PHP" && x.AccountNo == "0917 000 0000"
	}) {
		t.Fatalf("the store is not shown the account: %+v", accs)
	}
	sg, err := a.SaveFeePayAccount(ctx, adminActor(t), 0, app.FeePayAccountInput{Country: "SG", Title: uniq("PayNow"), AccountNo: "UEN 1", Active: true})
	noErr(t, err)
	off, err := a.SaveFeePayAccount(ctx, adminActor(t), 0, app.FeePayAccountInput{Country: "PH", Title: uniq("Maya"), AccountNo: "1", Active: false})
	noErr(t, err)
	accs, err = a.FeePayAccounts(ctx, s.branchID, "")
	noErr(t, err)
	if slices.ContainsFunc(accs, func(x *app.FeePayAccount) bool { return x.ID == sg.ID || x.ID == off.ID }) {
		t.Fatalf("the store is shown another country's account or one that is off: %+v", accs)
	}
	// an account needs its number or its code, and keeps its country
	_, err = a.SaveFeePayAccount(ctx, adminActor(t), 0, app.FeePayAccountInput{Country: "PH", Title: "x", Active: true})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveFeePayAccount(ctx, adminActor(t), 0, app.FeePayAccountInput{Country: "XX", Title: "x", AccountNo: "1", Active: true})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveFeePayAccount(ctx, adminActor(t), acc.ID, app.FeePayAccountInput{Country: "SG", Title: "x", AccountNo: "1", Active: true})
	wantCode(t, err, "VALIDATION")
	// with a picture of its code, which the store can read while it is on
	qr, err := a.AddFeeFile(ctx, "qr", 0, adminActor(t).ID, app.Upload{Data: smallJPEG(t), By: app.UploadActor{Type: "admin", ID: adminActor(t).ID}})
	noErr(t, err)
	withQR, err := a.SaveFeePayAccount(ctx, adminActor(t), acc.ID, app.FeePayAccountInput{Country: "PH", Title: acc.Title, Holder: acc.Holder,
		AccountNo: acc.AccountNo, QRFile: &qr, Active: true})
	noErr(t, err)
	if !withQR.QR {
		t.Fatalf("the account has no code: %+v", withQR)
	}
	if f, err := a.FeePayAccountQR(ctx, s.branchID, acc.ID); err != nil || len(f.Data) == 0 && f.URL == "" {
		t.Fatalf("the store cannot read the code: %v", err)
	}
	_, err = a.FeePayAccountQR(ctx, s.branchID, off.ID)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.AddFeeFile(ctx, "qr", 0, 1, app.Upload{Data: []byte("not a picture")})
	wantCode(t, err, "VALIDATION")

	// what is refused of a payment: nothing is written
	at := time.Now().Add(-time.Hour)
	good := app.FeePayInput{Amount: 1950, AccountID: acc.ID, PaidAt: &at, RefTail: "A1B2", ProofID: s.feeProof(t, owner)}
	bad := func(what string, mod func(*app.FeePayInput), code string) {
		t.Helper()
		in := good
		mod(&in)
		_, err := a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), in)
		if err == nil {
			t.Fatalf("%s was taken", what)
		}
		wantCode(t, err, code)
	}
	bad("no amount", func(in *app.FeePayInput) { in.Amount = 0 }, "VALIDATION")
	bad("a reference of 3 characters", func(in *app.FeePayInput) { in.RefTail = "123" }, "VALIDATION")
	bad("a reference with a space", func(in *app.FeePayInput) { in.RefTail = "12 34" }, "VALIDATION")
	bad("no time", func(in *app.FeePayInput) { in.PaidAt = nil }, "VALIDATION")
	bad("a time to come", func(in *app.FeePayInput) { x := time.Now().Add(time.Hour); in.PaidAt = &x }, "VALIDATION")
	bad("a time 91 days ago", func(in *app.FeePayInput) { x := time.Now().Add(-91 * 24 * time.Hour); in.PaidAt = &x }, "VALIDATION")
	bad("no photo", func(in *app.FeePayInput) { in.ProofID = 0 }, "VALIDATION")
	bad("an account that is off", func(in *app.FeePayInput) { in.AccountID = off.ID }, "FEE_PAY_ACCOUNT")
	bad("another country's account", func(in *app.FeePayInput) { in.AccountID = sg.ID }, "FEE_PAY_ACCOUNT")
	bad("money the merchant keeps no fees in", func(in *app.FeePayInput) { in.Currency = "SGD" }, "VALIDATION")
	other := plainFeeStore(t, nil)
	otherOwner := hireOwner(t, other.store)
	bad("another merchant's photo", func(in *app.FeePayInput) { in.ProofID = other.feeProof(t, otherOwner) }, "VALIDATION")
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, "", good)
	wantCode(t, err, "VALIDATION")
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM fee_payments WHERE merchant_id = $1`, s.merchantID).Scan(&n))
	if n != 0 {
		t.Fatalf("%d payments were written by what was refused", n)
	}

	// sent once: the same key again answers the same payment, with other
	// words it is refused; the photo is of one payment only
	key := uniq("pay")
	p, err := a.SubmitFeePayment(ctx, owner, s.branchID, key, good)
	noErr(t, err)
	again, err := a.SubmitFeePayment(ctx, owner, s.branchID, key, good)
	noErr(t, err)
	if again.ID != p.ID || p.DueThen != 1950 || p.Method != acc.Title || p.RefTail != "A1B2" || p.By == "" || p.DecidedBy != "" {
		t.Fatalf("sent twice with one key: %+v, %+v", p, again)
	}
	more := good
	more.Amount = 2000
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, key, more)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), good)
	wantCode(t, err, "VALIDATION") // the photo is used
	// nothing is booked by saying so; the page says one waits
	s.book(t, "a payment sent in", feeAccts{Due: 1950, Charged: -1950})
	sum, err := a.FeeSummary(ctx, s.branchID)
	noErr(t, err)
	if k := sum.Books[0]; k.Currency != "PHP" || k.Due != 1950 || k.Waiting != 1 || k.WaitingAmount != 1950 || k.LastPaidAt != nil {
		t.Fatalf("the page while one waits: %+v", k)
	}
	// its photo: the merchant's stores and the platform read it, no other store
	if f, err := a.FeePaymentProof(ctx, s.branchID, p.ID); err != nil || len(f.Data) == 0 && f.URL == "" {
		t.Fatalf("the store cannot read its photo: %v", err)
	}
	if _, err := a.FeePaymentProof(ctx, 0, p.ID); err != nil {
		t.Fatalf("the platform cannot read the photo: %v", err)
	}
	_, err = a.FeePaymentProof(ctx, other.branchID, p.ID)
	wantCode(t, err, "NOT_FOUND")
	// another merchant's store neither lists it nor takes it back
	l, err := a.FeePayments(ctx, other.branchID, 0)
	noErr(t, err)
	if len(l.Payments) != 0 {
		t.Fatalf("another merchant lists it: %+v", l.Payments)
	}
	_, err = a.WithdrawFeePayment(ctx, otherOwner, other.branchID, p.ID)
	wantCode(t, err, "NOT_FOUND")

	// the platform's list: it waits there, with who sent it
	wl, err := a.AdminFeePayments(ctx, "submitted", s.merchantID, 0)
	noErr(t, err)
	if len(wl.Payments) != 1 || wl.Payments[0].ID != p.ID || wl.Waiting < 1 || wl.Payments[0].MerchantID != s.merchantID {
		t.Fatalf("the platform's list: %+v", wl)
	}
	_, err = a.AdminFeePayments(ctx, "x", 0, 0)
	wantCode(t, err, "VALIDATION")

	// the owner takes it back (twice is once); the platform cannot decide it any more
	w, err := a.WithdrawFeePayment(ctx, owner, s.branchID, p.ID)
	noErr(t, err)
	w2, err := a.WithdrawFeePayment(ctx, owner, s.branchID, p.ID)
	noErr(t, err)
	if w.Status != "withdrawn" || w2.Status != "withdrawn" {
		t.Fatalf("taken back: %+v", w)
	}
	_, err = a.ConfirmFeePayment(ctx, adminActor(t), p.ID, 0, "", uniq("ok"))
	wantCode(t, err, "FEE_PAY_DECIDED")
	_, err = a.RejectFeePayment(ctx, adminActor(t), p.ID, "没有这笔")
	wantCode(t, err, "FEE_PAY_DECIDED")
	_, err = a.RevokeFeePayment(ctx, adminActor(t), p.ID, "没有这笔", uniq("rv"))
	wantCode(t, err, "FEE_PAY_DECIDED")
	s.book(t, "taken back", feeAccts{Due: 1950, Charged: -1950})
	checked(t, "the order after the payment was taken back", o.ID)
	walletClean(t)
}

// The lines of the book and the month's statement read what was booked:
// a payment, what the platform took off and corrected, each with its note.
func TestPlatformFeePayLinesAndStatement(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner, admin := hireOwner(t, s.store), adminActor(t)
	acc := feePayAccount(t)
	notes := feeTexts(t)
	o1 := s.pickup(t, false, 39000) // 19.50
	o2 := s.pickup(t, true, 40000)  // the store's own page: 400.00 × 0.5% = 2.00
	s.book(t, "two orders", feeAccts{Due: 2150, Charged: -2150})

	p := s.say(t, owner, acc.ID, 1000)
	p, err := a.ConfirmFeePayment(ctx, admin, p.ID, 0, "", uniq("ok"))
	noErr(t, err)
	if p.Status != "confirmed" || p.Confirmed == nil || *p.Confirmed != 1000 || p.DecidedBy == "" || p.DecidedAt == nil {
		t.Fatalf("confirmed: %+v", p)
	}
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: 150, Note: "开业优惠"}, uniq("w"))
	noErr(t, err)
	sum, err := a.AdjustFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "php", Amount: 300, Note: "漏记一张单"}, uniq("a"))
	noErr(t, err)
	// 21.50 − 10.00 − 1.50 + 3.00 = 13.00
	s.book(t, "paid, taken off, corrected", feeAccts{Due: 1300, Charged: -2450, Received: 1000, Waived: 150})
	if k := sum.Books[0]; k.Due != 1300 || k.Waiting != 0 || k.LastPaid != 1000 || k.LastPaidAt == nil {
		t.Fatalf("the platform's view after: %+v", k)
	}

	// the store's lines: its two orders, and the three the merchant's book has besides
	l, err := a.FeeLines(ctx, s.branchID, app.FeeLineFilter{})
	noErr(t, err)
	type row struct {
		Kind             string
		Amount, DueAfter int64
		Note             string
		Order            int64
	}
	var got []row
	for _, x := range l.Lines {
		got = append(got, row{x.Kind, x.Amount, x.DueAfter, x.Note, x.OrderID})
	}
	want := []row{{"fee_adjust", 300, 1300, "漏记一张单", 0}, {"fee_waive", -150, 1000, "开业优惠", 0}, {"fee_pay", -1000, 1150, "", 0},
		{"fee_charge", 200, 2150, "", o2.ID}, {"fee_charge", 1950, 1950, "", o1.ID}}
	if !slices.Equal(got, want) {
		t.Fatalf("the store's lines:\n got %+v\nwant %+v", got, want)
	}
	// one kind; a kind that is none
	l, err = a.FeeLines(ctx, s.branchID, app.FeeLineFilter{Kind: "fee_pay"})
	noErr(t, err)
	if len(l.Lines) != 1 || l.Lines[0].Amount != -1000 {
		t.Fatalf("the payments' lines: %+v", l.Lines)
	}
	_, err = a.FeeLines(ctx, s.branchID, app.FeeLineFilter{Kind: "store_spend"})
	wantCode(t, err, "VALIDATION")
	// a second store of the merchant reads the payment and the changes, not the first store's orders
	al, err := a.AdminFeeLines(ctx, app.FeeLineFilter{MerchantID: s.merchantID})
	noErr(t, err)
	if len(al.Lines) != 5 || al.Lines[0].MerchantName == "" {
		t.Fatalf("the platform's lines: %+v", al.Lines)
	}

	// the month's statement, from the book
	sts, err := a.FeeStatements(ctx, s.branchID, "")
	noErr(t, err)
	if len(sts) != 1 {
		t.Fatalf("statements: %+v", sts)
	}
	st := sts[0]
	if st.Opening != 0 || st.Charged != 2150 || st.Returned != 0 || st.Paid != 1000 || st.Offset != 0 || st.Waived != 150 || st.Adjusted != 300 ||
		st.Closing != 1300 || !st.Open || st.Currency != "PHP" {
		t.Fatalf("the month's statement: %+v", st)
	}
	if !slices.Equal(st.Sources, []app.FeeBySource{{Source: "mall", Orders: 1, Fee: 1950}, {Source: "web", Orders: 1, Fee: 200}}) {
		t.Fatalf("the statement by source: %+v", st.Sources)
	}
	// opening + charged − given back − paid − set off − taken off + corrected = closing
	if st.Opening+st.Charged-st.Returned-st.Paid-st.Offset-st.Waived+st.Adjusted != st.Closing {
		t.Fatalf("the statement does not add up: %+v", st)
	}
	ast, err := a.AdminFeeStatements(ctx, s.merchantID, "php")
	noErr(t, err)
	if len(ast) != 1 || ast[0].Closing != 1300 {
		t.Fatalf("the platform's statements: %+v", ast)
	}

	// the notes: the payment confirmed was told to the store, with what is owed after it
	feeNotesSent(t)
	if n := notes[s.branchID]; len(n) != 1 || !strings.Contains(n[0], "付款 ₱10，") || !strings.Contains(n[0], "欠平台 ₱11.50") {
		t.Fatalf("the notes to the store: %q", n)
	}
	// next month the statement is told once, with the month's numbers
	next := time.Now().AddDate(0, 1, 0)
	told, err := a.FeeStatementNotesAt(ctx, next, s.merchantID)
	noErr(t, err)
	again, err := a.FeeStatementNotesAt(ctx, next, s.merchantID)
	noErr(t, err)
	if told != 1 || again != 0 {
		t.Fatalf("the month's statement told %d times, then %d", told, again)
	}
	if n := notes[s.branchID]; len(n) != 2 || !strings.Contains(n[1], "月账单：本月记 ₱21.50") || !strings.Contains(n[1], "付款 ₱10") ||
		!strings.Contains(n[1], "减免 ₱1.50") || !strings.Contains(n[1], "更正 ₱3") || !strings.Contains(n[1], "月底欠平台 ₱13。") {
		t.Fatalf("the statement's note: %q", n)
	}
	// this month, nothing: last month the book did not move and owed nothing
	told, err = a.FeeStatementNotesAt(ctx, time.Now(), s.merchantID)
	noErr(t, err)
	if told != 0 || len(notes[s.branchID]) != 2 {
		t.Fatalf("a statement of a month with nothing in it was told: %d", told)
	}
	checked(t, "the mall order", o1.ID)
	checked(t, "the own page's order", o2.ID)
	walletClean(t)
}

// A rate that goes up is told to the merchants it will count for, once.
func TestPlatformFeeRateNote(t *testing.T) {
	s := plainFeeStore(t, nil)
	other := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	notes := feeTexts(t)
	// whatever other tests left to tell is told first
	_, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	clear(notes)
	bp := 600
	starts := time.Now().Add(8 * 24 * time.Hour)
	_, err = a.SaveFeeRate(ctx, adminActor(t), uniq("rate"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID,
		Kinds: []string{"goods", "service"}, Source: "mall", RateBP: &bp, StartsAt: &starts})
	noErr(t, err)
	// lower rates are not news that needs a week: no note
	low := 100
	_, err = a.SaveFeeRate(ctx, adminActor(t), uniq("rate"), app.FeeRateInput{Scope: "merchant", MerchantID: other.merchantID,
		Kinds: []string{"goods"}, Source: "mall", RateBP: &low})
	noErr(t, err)
	told, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	again, err := a.FeeRateNotes(ctx)
	noErr(t, err)
	if told != 1 || again != 0 {
		t.Fatalf("the higher rate told to %d merchants, then %d", told, again)
	}
	feeNotesSent(t)
	if n := notes[s.branchID]; len(n) != 1 || !strings.Contains(n[0], "6%") || !strings.Contains(n[0], "商城单") ||
		!strings.Contains(n[0], "商品订单、服务订单") {
		t.Fatalf("the note of the higher rate: %q", n)
	}
	if len(notes[other.branchID]) != 0 {
		t.Fatalf("a lower rate was told as a higher one: %q", notes[other.branchID])
	}
}
