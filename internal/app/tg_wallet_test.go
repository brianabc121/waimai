package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 推广金 (docs/MALL_ADS_DESIGN.md §9; W73, W76–W78 of docs/BALANCE_CHECK.md):
// the samples worked by hand are in balance_check_test.go (B-S92, B-S93);
// here the helpers, what is refused and what the checks catch.

// tgAccts is a merchant's 推广金 of a currency: its five accounts. Balance
// is what it holds, never below 0; Paid (transfers) and FromMB (moved in out
// of its balance) are never above 0, Spent and Out (paid back) never below;
// together they are 0 (W73).
type tgAccts struct{ Balance, Paid, FromMB, Spent, Out int64 }

// tg checks the merchant's 推广金 in pesos.
func (s *feeStore) tg(t *testing.T, step string, want tgAccts) {
	t.Helper()
	var got tgAccts
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'tg_balance'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'tg_paid'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'tg_from_mb'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'tg_spent'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'tg_out'), 0)
		FROM wallet_accounts WHERE merchant_id = $1 AND currency = 'PHP' AND starts_with(kind, 'tg_')`, s.merchantID).
		Scan(&got.Balance, &got.Paid, &got.FromMB, &got.Spent, &got.Out))
	if got != want {
		t.Fatalf("%s: the 推广金 is %+v, want %+v", step, got, want)
	}
	if sum := got.Balance + got.Paid + got.FromMB + got.Spent + got.Out; sum != 0 {
		t.Fatalf("%s: the 推广金 adds up to %d", step, sum)
	}
}

// tgBookLine is a journal of a 推广金: what it did to what it holds, to
// which other account, what it held after, and its note.
type tgBookLine struct {
	Kind, Key string
	Balance   int64
	Other     string
	OtherBy   int64
	After     int64
	Note      string
}

func tgJournals(t *testing.T, merchantID int64) []tgBookLine {
	t.Helper()
	var out []tgBookLine
	rows, err := testApp.DB.Query(context.Background(), `SELECT j.kind, j.idem_key, COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'tg_balance'), 0),
			COALESCE(max(w.kind) FILTER (WHERE w.kind <> 'tg_balance'), ''), COALESCE(sum(p.amount) FILTER (WHERE w.kind <> 'tg_balance'), 0),
			COALESCE(max(p.balance_after) FILTER (WHERE w.kind = 'tg_balance'), 0), j.note
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.merchant_id = $1 AND starts_with(w.kind, 'tg_') GROUP BY j.id ORDER BY j.id`, merchantID)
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

// tgSay is the owner saying the merchant sent so much for its ads, with a
// new photo; ref is the transfer's last characters.
func (s *feeStore) tgSay(t *testing.T, owner *app.User, account, amount int64, ref string) *app.TgTopup {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	p, err := testApp.SubmitTgTopup(context.Background(), owner, s.branchID, uniq("tg"), app.TgTopupInput{Amount: amount,
		AccountID: account, PaidAt: &at, RefTail: ref, ProofID: s.feeProof(t, owner)})
	noErr(t, err)
	if p.Status != "submitted" || p.Amount != amount || p.Source != "merchant" || !p.Proof || p.Confirmed != nil || p.Currency != "PHP" {
		t.Fatalf("a top-up sent in: %+v", p)
	}
	return p
}

// What is refused around a top-up and a payment back, and who sees what.
func TestTgRefusals(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	owner := hireOwner(t, s.store)
	acc := feePayAccount(t)
	at := time.Now().Add(-time.Hour)
	ok := app.TgTopupInput{Amount: 10000, AccountID: acc.ID, PaidAt: &at, RefTail: "A1B2", ProofID: s.feeProof(t, owner)}

	for name, mod := range map[string]func(*app.TgTopupInput){
		"no amount":       func(in *app.TgTopupInput) { in.Amount = 0 },
		"no reference":    func(in *app.TgTopupInput) { in.RefTail = "1" },
		"no time":         func(in *app.TgTopupInput) { in.PaidAt = nil },
		"no photo":        func(in *app.TgTopupInput) { in.ProofID = 0 },
		"a year ago":      func(in *app.TgTopupInput) { old := time.Now().AddDate(-1, 0, 0); in.PaidAt = &old },
		"another's photo": func(in *app.TgTopupInput) { in.ProofID = plainFeeStore(t, nil).feeProof(t, owner) },
	} {
		in := ok
		mod(&in)
		_, err := a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), in)
		if err == nil {
			t.Fatalf("%s: sent in", name)
		}
		wantCode(t, err, "VALIDATION")
	}
	_, err := a.SubmitTgTopup(ctx, owner, s.branchID, "", ok)
	wantCode(t, err, "VALIDATION")
	bad := ok
	bad.Currency = "SGD"
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), bad)
	wantCode(t, err, "VALIDATION")
	bad = ok
	bad.AccountID = 0
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), bad)
	wantCode(t, err, "FEE_PAY_ACCOUNT")

	// sent in, taken back by the owner before the platform decided: it
	// cannot be confirmed any more, and nothing was booked
	key := uniq("tg")
	p, err := a.SubmitTgTopup(ctx, owner, s.branchID, key, ok)
	noErr(t, err)
	again, err := a.SubmitTgTopup(ctx, owner, s.branchID, key, ok)
	noErr(t, err)
	if again.ID != p.ID {
		t.Fatalf("the same key sent in another top-up: %d, %d", p.ID, again.ID)
	}
	p, err = a.WithdrawTgTopup(ctx, owner, s.branchID, p.ID)
	noErr(t, err)
	if p.Status != "withdrawn" {
		t.Fatalf("taken back: %+v", p)
	}
	_, err = a.ConfirmTgTopup(ctx, admin, p.ID, 0, "", uniq("c"))
	wantCode(t, err, "TG_TOPUP_DECIDED")
	// its photo is free again (brian 2026-12-28: a wrong amount is sent in
	// again with the same photo), and used while this one waits
	p, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), ok)
	noErr(t, err)
	_, err = a.SubmitTgTopup(ctx, owner, s.branchID, uniq("tg"), ok)
	wantCode(t, err, "TG_PROOF_USED")
	_, err = a.WithdrawTgTopup(ctx, owner, s.branchID, p.ID)
	noErr(t, err)
	s.tg(t, "taken back", tgAccts{})

	// rejected with why: nothing booked, nothing more to do with it
	p2 := s.tgSay(t, owner, acc.ID, 20000, "C3D4")
	_, err = a.RejectTgTopup(ctx, admin, p2.ID, "")
	wantCode(t, err, "VALIDATION")
	p2, err = a.RejectTgTopup(ctx, admin, p2.ID, "没有收到这笔转账")
	noErr(t, err)
	if p2.Status != "rejected" || p2.DecideNote != "没有收到这笔转账" || p2.DecidedBy == "" {
		t.Fatalf("rejected: %+v", p2)
	}
	_, err = a.RevokeTgTopup(ctx, admin, p2.ID, "确认错了", uniq("v"))
	wantCode(t, err, "TG_TOPUP_DECIDED")
	_, err = a.WithdrawTgTopup(ctx, owner, s.branchID, p2.ID)
	wantCode(t, err, "TG_TOPUP_DECIDED")
	s.tg(t, "rejected", tgAccts{})

	// a payment back: nothing to pay back yet, and where to send it is said
	_, err = a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 1, SendTo: "BDO 林某 0012 3456 7890"})
	if most := mostOf(t, err, "TG_SHORT"); most != 0 {
		t.Fatalf("an empty 推广金 pays back at most %d", most)
	}
	p3 := s.tgSay(t, owner, acc.ID, 30000, "E5F6")
	_, err = a.ConfirmTgTopup(ctx, admin, p3.ID, 0, "", uniq("c"))
	noErr(t, err)
	_, err = a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 10000})
	wantCode(t, err, "VALIDATION")
	f, err := a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 10000, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	day := time.Now().Format("2006-01-02")
	_, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day}, uniq("p"))
	wantCode(t, err, "VALIDATION")
	_, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-1", Amount: 10001}, uniq("p"))
	if most := mostOf(t, err, "TG_REFUND_OVER"); most != 10000 {
		t.Fatalf("no more than was asked: %d", most)
	}
	_, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-1", Amount: 5000}, uniq("p"))
	wantCode(t, err, "VALIDATION") // less than was asked, without why
	f, err = a.WithdrawTgRefund(ctx, owner, s.branchID, f.ID)
	noErr(t, err)
	_, err = a.PayTgRefund(ctx, admin, f.ID, app.TgRefundPay{PaidOn: day, TransferRef: "BDO-1"}, uniq("p"))
	wantCode(t, err, "TG_REFUND_DECIDED")
	f2, err := a.AskTgRefund(ctx, owner, s.branchID, uniq("f"), app.TgRefundAsk{Amount: 30000, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	f2, err = a.RejectTgRefund(ctx, admin, f2.ID, "先停掉所有推广计划再申请")
	noErr(t, err)
	if f2.Status != "rejected" {
		t.Fatalf("rejected: %+v", f2)
	}
	_, err = a.RevokeTgRefund(ctx, admin, f2.ID, "记错了", uniq("v"))
	wantCode(t, err, "TG_REFUND_DECIDED")
	s.tg(t, "nothing paid back", tgAccts{Balance: 30000, Paid: -30000})

	// a merchant whose 推广金 is not paid back is not deleted (TG48)
	noErr(t, a.SuspendMerchant(ctx, admin, s.merchantID, "推广金没退完的商户不能删"))
	_, name := merchantOf(t, s.branchID)
	wantCode(t, a.DeleteMerchant(ctx, admin, s.merchantID, name), "TG_OPEN")

	// the store sees what the platform did, not which administrator
	page, err := a.MerchantTg(ctx, s.branchID, "", app.TgBefore{})
	noErr(t, err)
	if page.Currency != "PHP" || page.Timezone == "" || len(page.Wallets) != 1 || page.Wallets[0].Available != 30000 || page.Wallets[0].PaidIn != 30000 {
		t.Fatalf("the store's page: %+v", page)
	}
	for _, p := range page.Topups.Topups {
		if p.DecidedBy != "" {
			t.Fatalf("the store sees who decided: %+v", p)
		}
	}
	for _, l := range page.Lines {
		if l.By != "" {
			t.Fatalf("the store sees who booked: %+v", l)
		}
	}
	if len(page.Topups.Topups) != 4 || len(page.Refunds.Refunds) != 2 || len(page.Lines) != 1 {
		t.Fatalf("the store's page: %d top-ups, %d requests, %d lines", len(page.Topups.Topups), len(page.Refunds.Refunds), len(page.Lines))
	}
	// the 余额账本 page does not list it (TG50)
	ledger, err := a.WalletLedger(ctx, app.LedgerFilter{BranchID: s.branchID})
	noErr(t, err)
	for _, r := range ledger.Rows {
		if r.AccountKind == "tg_balance" || r.AccountKind == "tg_paid" {
			t.Fatalf("the store's ledger lists the 推广金: %+v", r)
		}
	}
	walletClean(t)
}

// The checks catch a 推广金 that went wrong (W76): a top-up marked
// confirmed and never booked, and a photo given to a payment of the fees
// as well.
func TestTgCheckCatches(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	owner := hireOwner(t, s.store)
	acc := feePayAccount(t)
	p := s.tgSay(t, owner, acc.ID, 10000, "A1B2")
	_, err := a.ConfirmTgTopup(ctx, admin, p.ID, 0, "", uniq("c"))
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

	p2 := s.tgSay(t, owner, acc.ID, 20000, "C3D4")
	tamper(t, `UPDATE tg_topups SET status = 'confirmed', confirmed = amount, decided_at = now() WHERE id = $1`, p2.ID)
	caught("a top-up never booked", "W76 top-up")
	tamper(t, `UPDATE tg_topups SET status = 'withdrawn', confirmed = NULL WHERE id = $1`, p2.ID)
	walletClean(t)

	fp := s.say(t, owner, acc.ID, 5000)
	var was int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT proof_file FROM fee_payments WHERE id = $1`, fp.ID).Scan(&was))
	tamper(t, `UPDATE fee_payments SET proof_file = (SELECT proof_file FROM tg_topups WHERE id = $2) WHERE id = $1`, fp.ID, p.ID)
	caught("a photo of two transfers", "W76 top-up")
	tamper(t, `UPDATE fee_payments SET proof_file = $2 WHERE id = $1`, fp.ID, was)
	walletClean(t)
}
