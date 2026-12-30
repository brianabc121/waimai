package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 店间往来 beyond the sample (B-S44 in balance_check_test.go): who sees what,
// the mark of a month settled and when the month moves after it, a currency
// gone back to a wallet per store, and the check catching a journal the
// report does not read (W50).
func TestHQInterStore(t *testing.T) {
	ctx, a := context.Background(), testApp
	w := newWalletChain(t)
	span := today()
	r, err := a.HQInterStoreOf(ctx, w.boss, "", span.From, span.To)
	noErr(t, err)
	if len(r.Currencies) != 0 || len(r.Stores) != 0 || r.Currency != "" {
		t.Fatalf("no shared wallet yet: %+v", r)
	}
	_, err = a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	_, plan := w.hqPlan(t, app.StoredCampaignInput{Name: "总部充300送100", Tiers: []app.StoredTierInput{{Pay: 30000, Bonus: 10000}}})
	cust, phone := customer(t)
	w.topup(t, w.makati, cust, app.TopupInput{TierID: plan[30000]})
	w.order(t, w.bgc, phone, true, "A spends at BGC what Makati took")

	// the days of the shared wallet's clock: this month so far
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM merchant_wallets WHERE merchant_id=$1 AND currency='PHP'`, w.mid).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	now := time.Now().In(loc)
	day, month := now.Format("2006-01-02"), now.Format("2006-01")
	r, err = a.HQInterStoreOf(ctx, w.boss, "", month+"-01", day)
	noErr(t, err)
	if r.Currency != "PHP" || len(r.Currencies) != 1 || r.Currencies[0].Mode != "chain" || r.Currencies[0].Stores != 3 ||
		r.Month != month || !r.CanSettle || r.Settled != nil || r.Timezone != tz {
		t.Fatalf("the month so far: %+v", r)
	}
	if r.Sum.In != 30000 || r.Sum.Used != 24750 || r.Sum.Net != -5250 || r.HeldTo-r.HeldFrom != 5250 {
		t.Fatalf("Makati took 300.00, BGC used 247.50 of it, A holds 52.50: %+v", r)
	}
	// a period across two months is not a month to mark
	// (from the last day of the month before: "a month ago" of 31 December is
	// 1 December, the same month)
	r, err = a.HQInterStoreOf(ctx, w.boss, "PHP", now.AddDate(0, 0, -now.Day()).Format("2006-01-02"), day)
	noErr(t, err)
	if r.Month != "" || r.CanSettle || r.Sum.Net != -5250 {
		t.Fatalf("across two months: %+v", r)
	}
	_, err = a.HQInterStoreOf(ctx, w.boss, "SGD", day, day)
	wantCode(t, err, "VALIDATION")
	_, err = a.HQInterStoreOf(ctx, w.boss, "PHP", day, "2026-13-01")
	wantCode(t, err, "VALIDATION")

	// ---- who sees what ----
	finance := &app.HQScope{MerchantID: w.mid, Role: app.HQFinance, Perms: []string{app.PermHQFinance}, All: true}
	area := &app.HQScope{MerchantID: w.mid, Role: app.HQArea, Perms: []string{app.PermHQStaff, app.PermHQFinance}, Branches: []int64{w.bgc}}
	promos := &app.HQScope{MerchantID: w.mid, Role: app.HQAdmin, Perms: []string{app.PermHQPromos}, All: true}
	platform := &app.HQScope{MerchantID: w.mid, Role: app.HQBoss, Perms: app.HQPermCatalog, All: true, ReadOnly: true}
	_, err = a.HQInterStoreOf(ctx, promos, "PHP", day, day)
	wantCode(t, err, "FORBIDDEN")
	r, err = a.HQInterStoreOf(ctx, area, "PHP", month+"-01", day)
	noErr(t, err)
	if !r.Partial || len(r.Stores) != 1 || r.Stores[0].BranchID != w.bgc || r.Stores[0].Used != 24750 || r.Sum != (app.InterFlows{}) ||
		r.HeldTo != 0 || r.CanSettle {
		t.Fatalf("the area manager sees BGC only, nothing added up: %+v", r)
	}
	r, err = a.HQInterStoreOf(ctx, platform, "PHP", month+"-01", day)
	noErr(t, err)
	if r.Partial || len(r.Stores) != 3 || r.CanSettle {
		t.Fatalf("the platform reads it all and marks nothing: %+v", r)
	}

	// ---- the month marked settled ----
	for _, s := range []*app.HQScope{area, promos, platform} {
		wantCode(t, a.HQSettleInterStore(ctx, s, w.chain.boss, "PHP", month, true), "FORBIDDEN")
	}
	wantCode(t, a.HQSettleInterStore(ctx, w.boss, w.chain.boss, "PHP", "2026/12", true), "VALIDATION")
	wantCode(t, a.HQSettleInterStore(ctx, w.boss, w.chain.boss, "PHP", now.AddDate(0, 2, 0).Format("2006-01"), true), "VALIDATION")
	wantCode(t, a.HQSettleInterStore(ctx, w.boss, w.chain.boss, "SGD", month, true), "VALIDATION")
	noErr(t, a.HQSettleInterStore(ctx, finance, w.chain.boss, "PHP", month, true))
	mark := func(step string, changed bool) {
		t.Helper()
		r, err := a.HQInterStoreOf(ctx, w.boss, "PHP", month+"-01", day)
		noErr(t, err)
		if r.Settled == nil || r.Settled.Month != month || r.Settled.By == "" || r.Settled.Changed != changed {
			t.Fatalf("%s: %+v", step, r.Settled)
		}
	}
	mark("marked", false)
	// the month moves after it was marked: the page says so; marked again it is as it is
	w.order(t, w.ortigas, phone, true, "A spends the rest at Ortigas")
	mark("moved after the mark", true)
	noErr(t, a.HQSettleInterStore(ctx, w.boss, w.chain.boss, "PHP", month, true))
	mark("marked again", false)
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM hq_log WHERE merchant_id=$1 AND action='interstore.settled'`, w.mid).Scan(&logged))
	if logged != 2 {
		t.Fatalf("the marks logged: %d", logged)
	}
	noErr(t, a.HQSettleInterStore(ctx, w.boss, w.chain.boss, "PHP", month, false))
	r, err = a.HQInterStoreOf(ctx, w.boss, "PHP", month+"-01", day)
	noErr(t, err)
	if r.Settled != nil {
		t.Fatalf("the mark is off: %+v", r.Settled)
	}

	// ---- back to a wallet per store: the report of the time it was shared stays ----
	if h := held(t, cust, -w.mid); len(h) != 0 {
		t.Fatalf("A spent it all: %+v", h)
	}
	_, err = a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "store", uniq("w"))
	noErr(t, err)
	r, err = a.HQInterStoreOf(ctx, w.boss, "", month+"-01", day)
	noErr(t, err)
	if len(r.Currencies) != 1 || r.Currencies[0].Mode != "store" || r.Currency != "PHP" || r.Sum.Net+r.HeldTo-r.HeldFrom != 0 ||
		r.HeldTo != 0 || r.Sum.In != 30000 {
		t.Fatalf("gone back apart: %+v", r)
	}
	walletClean(t)

	// ---- the check catches a journal the report does not read ----
	var topJ int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE merchant_id=$1 AND kind='topup'`, w.mid).Scan(&topJ))
	tamper(t, `UPDATE wallet_journals SET kind='claim_credit' WHERE id=$1`, topJ)
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	var journal, sum bool
	for _, b := range bad {
		journal = journal || strings.HasPrefix(b, "W50 journal "+itoa(topJ)+" ")
		sum = sum || strings.HasPrefix(b, "W50 merchant "+itoa(w.mid)+" ")
	}
	tamper(t, `UPDATE wallet_journals SET kind='topup' WHERE id=$1`, topJ)
	if !journal || !sum {
		t.Fatalf("W50 not caught: %v", bad)
	}
	walletClean(t)
}
