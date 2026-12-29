package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 个人推广金 (docs/LISTING_ADS_DESIGN.md §8.2; W80, W83, W84 of
// docs/BALANCE_CHECK.md): the samples worked by hand are in
// balance_check_test.go (B-S102, B-S103); here the helpers, what is refused
// and what the checks catch.

// tgcAccts is a person's 推广金 of a currency: its four accounts. Balance is
// what it holds, never below 0; Paid (transfers) never above 0; Spent and
// Out (paid back) never below; together they are 0 (W80).
type tgcAccts struct{ Balance, Paid, Spent, Out int64 }

// tgc checks a person's 推广金 in pesos.
func tgc(t *testing.T, step string, customerID int64, want tgcAccts) {
	t.Helper()
	var got tgcAccts
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'tgc_balance'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'tgc_paid'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'tgc_spent'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'tgc_out'), 0)
		FROM wallet_accounts WHERE customer_id = $1 AND currency = 'PHP' AND starts_with(kind, 'tgc_')`, customerID).
		Scan(&got.Balance, &got.Paid, &got.Spent, &got.Out))
	if got != want {
		t.Fatalf("%s: the person's 推广金 is %+v, want %+v", step, got, want)
	}
	if sum := got.Balance + got.Paid + got.Spent + got.Out; sum != 0 {
		t.Fatalf("%s: the person's 推广金 adds up to %d", step, sum)
	}
}

// tgcJournals is a person's 推广金's book, as tgJournals is a merchant's.
func tgcJournals(t *testing.T, customerID int64) []tgBookLine {
	t.Helper()
	var out []tgBookLine
	rows, err := testApp.DB.Query(context.Background(), `SELECT j.kind, j.idem_key, COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'tgc_balance'), 0),
			COALESCE(max(w.kind) FILTER (WHERE w.kind <> 'tgc_balance'), ''), COALESCE(sum(p.amount) FILTER (WHERE w.kind <> 'tgc_balance'), 0),
			COALESCE(max(p.balance_after) FILTER (WHERE w.kind = 'tgc_balance'), 0), j.note
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE w.customer_id = $1 AND starts_with(w.kind, 'tgc_') GROUP BY j.id ORDER BY j.id`, customerID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var l tgBookLine
		noErr(t, rows.Scan(&l.Kind, &l.Key, &l.Balance, &l.Other, &l.OtherBy, &l.After, &l.Note))
		out = append(out, l)
	}
	noErr(t, rows.Err())
	return out
}

// shotJPEG is a picture no other test sent: a photo of a transfer is of one
// transfer, by its bytes too (W83).
func shotJPEG(t *testing.T) []byte {
	t.Helper()
	n := seq.Add(1) + time.Now().UnixNano()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for k := 0; k < 8; k++ {
		img.Set(k, int(n>>(k*3))&7, color.RGBA{uint8(n >> (k * 8)), uint8(k * 30), uint8(n >> 3), 255})
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 100}))
	return b.Bytes()
}

// tgcShot is a person's photo of a transfer, with its bytes.
func tgcShot(t *testing.T, customerID int64, pic []byte) int64 {
	t.Helper()
	if pic == nil {
		pic = shotJPEG(t)
	}
	id, err := testApp.AddTgcProof(context.Background(), customerID, app.Upload{Data: pic})
	noErr(t, err)
	return id
}

// tgcSay is a person saying they sent so much from their GCash.
func tgcSay(t *testing.T, customerID, account, amount int64, ref string) *app.TgcTopup {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	p, err := testApp.SubmitTgcTopup(context.Background(), customerID, uniq("tgc"), app.TgcTopupInput{Amount: amount, AccountID: account,
		PaidAt: &at, RefTail: ref, Payer: "GCash 0917 555 2468", ProofID: tgcShot(t, customerID, nil)})
	noErr(t, err)
	if p.Status != "submitted" || p.Amount != amount || p.Confirmed != nil || p.Currency != "PHP" || p.PayerTail != "2468" {
		t.Fatalf("a top-up sent in: %+v", p)
	}
	return p
}

// What is refused around a person's top-up and a payment back, who sees
// what, and that the account paid from is kept sealed.
func TestTgcRefusals(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	me, _ := customer(t)
	other, _ := customer(t)
	acc := feePayAccount(t)
	at := time.Now().Add(-time.Hour)
	ok := app.TgcTopupInput{Amount: 10000, AccountID: acc.ID, PaidAt: &at, RefTail: "A1B2", Payer: "Maya 0918-777-1357",
		ProofID: tgcShot(t, me, nil)}
	for name, mod := range map[string]func(*app.TgcTopupInput){
		"no amount":       func(in *app.TgcTopupInput) { in.Amount = 0 },
		"no reference":    func(in *app.TgcTopupInput) { in.RefTail = "1" },
		"no time":         func(in *app.TgcTopupInput) { in.PaidAt = nil },
		"no photo":        func(in *app.TgcTopupInput) { in.ProofID = 0 },
		"no account":      func(in *app.TgcTopupInput) { in.Payer = "" },
		"a short account": func(in *app.TgcTopupInput) { in.Payer = "G-1 2" },
		"a year ago":      func(in *app.TgcTopupInput) { old := time.Now().AddDate(-1, 0, 0); in.PaidAt = &old },
		"another's photo": func(in *app.TgcTopupInput) { in.ProofID = tgcShot(t, other, nil) },
	} {
		in := ok
		mod(&in)
		_, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), in)
		if err == nil {
			t.Fatalf("%s: sent in", name)
		}
		wantCode(t, err, "VALIDATION")
	}
	_, err := a.SubmitTgcTopup(ctx, me, "", ok)
	wantCode(t, err, "VALIDATION")
	bad := ok
	bad.AccountID = 0
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), bad)
	wantCode(t, err, "FEE_PAY_ACCOUNT")
	// the limits (Q9): ₱100.00 to ₱5,000.00 a transfer
	for _, x := range []int64{9999, 500001} {
		bad = ok
		bad.Amount = x
		_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), bad)
		wantCode(t, err, "TGC_TOPUP_LIMIT")
	}

	// sent in, taken back by the person before the platform decided
	key := uniq("tgc")
	p, err := a.SubmitTgcTopup(ctx, me, key, ok)
	noErr(t, err)
	again, err := a.SubmitTgcTopup(ctx, me, key, ok)
	noErr(t, err)
	if again.ID != p.ID {
		t.Fatalf("the same key sent in another top-up: %d, %d", p.ID, again.ID)
	}
	if p.PayerTail != "1357" || p.Name != "" || p.Phone != "" {
		t.Fatalf("the person's top-up: %+v", p)
	}
	_, err = a.WithdrawTgcTopup(ctx, other, p.ID)
	wantCode(t, err, "NOT_FOUND")
	p, err = a.WithdrawTgcTopup(ctx, me, p.ID)
	noErr(t, err)
	if p.Status != "withdrawn" {
		t.Fatalf("taken back: %+v", p)
	}
	_, err = a.ConfirmTgcTopup(ctx, admin, p.ID, 0, "", false, uniq("c"))
	wantCode(t, err, "TG_TOPUP_DECIDED")
	// its photo is free again (brian 2026-12-28), and used while this one
	// waits
	again, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), ok)
	noErr(t, err)
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), ok)
	wantCode(t, err, "TG_SHOT_USED")
	_, err = a.WithdrawTgcTopup(ctx, me, again.ID)
	noErr(t, err)
	tgc(t, "taken back", me, tgcAccts{})

	// the account paid from is sealed: the row holds no digits of it, the
	// platform opens it with a line in its log
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT payer FROM tgc_topups WHERE id = $1`, p.ID).Scan(&sealed))
	if bytes.Contains(sealed, []byte("0918")) || bytes.Contains(sealed, []byte("Maya")) {
		t.Fatalf("the account is kept in the clear: %q", sealed)
	}
	payer, err := a.AdminTgcPayer(ctx, admin, p.ID)
	noErr(t, err)
	if payer.Payer != "Maya 0918-777-1357" {
		t.Fatalf("the account paid from: %+v", payer)
	}
	var looked int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action = 'tgc.payer_read' AND target_id = $1`, p.ID).Scan(&looked))
	if looked != 1 {
		t.Fatalf("the look at the account: %d lines in the platform's log", looked)
	}

	// nothing is asked back without a confirmed transfer to send it to
	_, err = a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
	wantCode(t, err, "TG_SHORT")
	_, err = a.AskTgcRefund(ctx, me, "", app.TgcRefundAsk{Currency: "PHP"})
	wantCode(t, err, "VALIDATION")

	// what it holds stays within ₱20,000.00, with what waits to be confirmed
	for range 4 {
		r := tgcSay(t, me, acc.ID, 500000, "C3D4")
		_, err = a.ConfirmTgcTopup(ctx, admin, r.ID, 0, "", false, uniq("c"))
		noErr(t, err)
	}
	tgc(t, "20,000.00", me, tgcAccts{Balance: 2000000, Paid: -2000000})
	_, err = a.SubmitTgcTopup(ctx, me, uniq("tgc"), app.TgcTopupInput{Amount: 10000, AccountID: acc.ID, PaidAt: &at, RefTail: "E5F6",
		Payer: "GCash 0917 555 2468", ProofID: tgcShot(t, me, nil)})
	if most := mostOf(t, err, "TGC_CAP"); most != 0 {
		t.Fatalf("at most %d more, hand-worked 0", most)
	}
	page, err := a.MyTgc(ctx, me, "", app.TgBefore{})
	noErr(t, err)
	if page.Currency != "PHP" || len(page.Wallets) != 1 || page.Wallets[0].Available != 2000000 || page.Limits == nil ||
		page.Limits.Cap != 2000000 || page.PayerTail != "2468" || len(page.Topups.Topups) != 6 || len(page.Accounts) == 0 {
		t.Fatalf("the person's page: %+v", page)
	}
	// another person sees none of it
	theirs, err := a.MyTgc(ctx, other, "PHP", app.TgBefore{})
	noErr(t, err)
	if len(theirs.Wallets) != 0 || len(theirs.Topups.Topups) != 0 {
		t.Fatalf("another person's page: %+v", theirs)
	}
	_, err = a.TgcTopupProof(ctx, other, p.ID)
	wantCode(t, err, "NOT_FOUND")
	walletClean(t)
}

// A person with money in their 推广金, or asked back, or a transfer not yet
// confirmed, cannot close their account (TG95); once all of it went back
// they can.
func TestTgcCloseAccount(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	me, _ := customer(t)
	acc := feePayAccount(t)
	p := tgcSay(t, me, acc.ID, 20000, "A1B2")
	wantCode(t, a.CloseAccount(ctx, me, "注销"), "ACCOUNT_HAS_BALANCE")
	_, err := a.ConfirmTgcTopup(ctx, admin, p.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	wantCode(t, a.CloseAccount(ctx, me, "注销"), "ACCOUNT_HAS_BALANCE")
	f, err := a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
	noErr(t, err)
	wantCode(t, a.CloseAccount(ctx, me, "注销"), "ACCOUNT_HAS_BALANCE")
	_, err = a.PayTgcRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: time.Now().Format("2006-01-02"), TransferRef: "GC-1"}, uniq("p"))
	noErr(t, err)
	tgc(t, "all of it back", me, tgcAccts{Paid: -20000, Out: 20000})
	noErr(t, a.CloseAccount(ctx, me, "注销"))
	walletClean(t)
}

// The checks catch a person's 推广金 that went wrong (W83): a top-up marked
// confirmed and never booked; a payment back to another account than the
// one paid from; a photo of a person's top-up that is a merchant's as well.
func TestTgcCheckCatches(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	me, _ := customer(t)
	acc := feePayAccount(t)
	p := tgcSay(t, me, acc.ID, 10000, "A1B2")
	_, err := a.ConfirmTgcTopup(ctx, admin, p.ID, 0, "", false, uniq("c"))
	noErr(t, err)
	walletClean(t)
	caught := func(what, rule string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), rule) {
			t.Fatalf("the check missed %s: %v", what, bad)
		}
	}

	p2 := tgcSay(t, me, acc.ID, 20000, "C3D4")
	tamper(t, `UPDATE tgc_topups SET status = 'confirmed', confirmed = amount, decided_at = now(), decided_by = $2 WHERE id = $1`, p2.ID, admin.ID)
	caught("a top-up never booked", "W83 top-up")
	tamper(t, `UPDATE tgc_topups SET status = 'withdrawn', confirmed = NULL, decided_by = NULL WHERE id = $1`, p2.ID)
	walletClean(t)

	f, err := a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP", Amount: 1000})
	noErr(t, err)
	tamper(t, `UPDATE tgc_refunds SET payer_tail = '9999' WHERE id = $1`, f.ID)
	caught("a payment back to another account", "W83 payment back")
	tamper(t, `UPDATE tgc_refunds SET payer_tail = '2468' WHERE id = $1`, f.ID)
	walletClean(t)

	s := plainFeeStore(t, nil)
	owner := hireOwner(t, s.store)
	mp := s.tgSay(t, owner, acc.ID, 10000, "G7H8")
	var was int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT proof_file FROM tg_topups WHERE id = $1`, mp.ID).Scan(&was))
	tamper(t, `UPDATE tg_topups SET proof_file = (SELECT proof_file FROM tgc_topups WHERE id = $2) WHERE id = $1`, mp.ID, p.ID)
	caught("a photo of two transfers", "W83 top-up")
	tamper(t, `UPDATE tg_topups SET proof_file = $2 WHERE id = $1`, mp.ID, was)
	walletClean(t)
}
