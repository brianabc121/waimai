package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// walletChain is three stores of one boss in the Philippines with no tax,
// service charge or packaging fee (docs/CHAIN_DESIGN.md §9.2, §24.17):
// Makati (the test menu's store) offers top-ups of 1,000.00 + 100.00 and
// 200.00 + 20.00, BGC any amount from 100.00 (and 500.00 + 50.00), Ortigas
// none; the head office's good of 330.00 is at all three.
type walletChain struct {
	*chain
	boss                 *app.HQScope
	makati, bgc, ortigas int64
	good                 int64
	owner                map[int64]app.Actor
	tiers                map[int64]map[int64]int64 // store → pay → tier
}

func newWalletChain(t *testing.T) *walletChain {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	w := &walletChain{chain: newChain(t)}
	w.boss = w.scope(t, w.chain.boss)
	w.makati, w.bgc = w.branchID, w.b2
	var err error
	w.ortigas, err = a.CreateBranch(ctx, adminActor(t), w.mid, app.BranchInput{Name: "Ortigas", Slug: uniq("b")})
	noErr(t, err)
	for _, id := range []int64{w.makati, w.bgc, w.ortigas} {
		_, err := a.SaveSettings(ctx, id, app.SettingsInput{Name: uniq("S"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, id)
		noErr(t, err)
	}
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	w.owner = map[int64]app.Actor{w.makati: ownerOf(t, w.makati), w.bgc: ownerOf(t, w.bgc), w.ortigas: ownerOf(t, w.ortigas)}
	w.tiers = map[int64]map[int64]int64{}
	campaign := func(id int64, in app.StoredCampaignInput) {
		noErr(t, a.AcceptStoredTerms(ctx, id, w.owner[id]))
		_, err := a.SaveStoredCampaign(ctx, id, 0, in, w.owner[id])
		noErr(t, err)
		ov, err := a.StoredOverview(ctx, id)
		noErr(t, err)
		w.tiers[id] = map[int64]int64{}
		for _, tr := range ov.Campaigns[0].Tiers {
			w.tiers[id][tr.Pay] = tr.ID
		}
	}
	campaign(w.makati, app.StoredCampaignInput{Name: "充1000送100", Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 10000}, {Pay: 20000, Bonus: 2000}}})
	campaign(w.bgc, app.StoredCampaignInput{Name: "充500送50", CustomOK: true, CustomMin: 10000, Tiers: []app.StoredTierInput{{Pay: 50000, Bonus: 5000}}})
	cat, err := a.HQSaveCategory(ctx, w.boss, w.chain.boss, 0, app.HQCategoryInput{Name: "钱包"})
	noErr(t, err)
	w.good, err = a.HQSaveItem(ctx, w.boss, w.chain.boss, 0, app.HQItemInput{CategoryID: cat, Code: "W01", Name: "三百三套餐", Price: 33000,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, w.boss, w.chain.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	return w
}

func (w *walletChain) slugOf(t *testing.T, id int64) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT slug FROM branches WHERE id=$1`, id).Scan(&s))
	return s
}

// topup is a top-up at the store's counter, paid in cash.
func (w *walletChain) topup(t *testing.T, id, cust int64, in app.TopupInput) *app.Topup {
	t.Helper()
	ctx := context.Background()
	tp, err := testApp.CreateTopup(ctx, w.slugOf(t, id), cust, in)
	noErr(t, err)
	tp, err = testApp.ConfirmTopup(ctx, id, tp.ID, app.TopupConfirm{PayType: "cash"}, w.owner[id])
	noErr(t, err)
	if tp.Status != "paid" {
		t.Fatalf("top-up %+v", tp)
	}
	return tp
}

// hqPlan is the head office's top-up offer for the shared wallet (W52,
// hq_stored.go), the terms agreed first: its id and pay → tier.
func (w *walletChain) hqPlan(t *testing.T, in app.StoredCampaignInput) (int64, map[int64]int64) {
	t.Helper()
	ctx := context.Background()
	noErr(t, testApp.HQAcceptStoredTerms(ctx, w.boss, w.chain.boss, "PHP"))
	id, err := testApp.HQSaveStoredCampaign(ctx, w.boss, w.chain.boss, "PHP", 0, in)
	noErr(t, err)
	p, err := testApp.HQStoredOf(ctx, w.boss)
	noErr(t, err)
	tiers := map[int64]int64{}
	for _, c := range p.Currencies[0].Campaigns {
		if c.ID == id {
			for _, tr := range c.Tiers {
				tiers[tr.Pay] = tr.ID
			}
		}
	}
	if len(tiers) != len(in.Tiers) {
		t.Fatalf("the head office's offer %d: %+v", id, p)
	}
	return id, tiers
}

// order is a pickup order of the 330.00 good, paid from the balance or not.
func (w *walletChain) order(t *testing.T, id int64, phone string, useCredit bool, step string) *app.Order {
	t.Helper()
	ctx := context.Background()
	q, err := testApp.CreateQuote(ctx, w.slugOf(t, id), app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: hqCopy(t, id, w.good).ID, Qty: 1}}}, phone)
	noErr(t, err)
	if q.Totals.Total != 33000 {
		t.Fatalf("%s: the order is %d", step, q.Totals.Total)
	}
	p, err := testApp.PlaceOrder(ctx, w.slugOf(t, id), phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", UseCredit: useCredit})
	noErr(t, err)
	o, err := testApp.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, step, o.ID)
	return o
}

func (w *walletChain) quote(t *testing.T, id int64, phone string) *app.Quote {
	t.Helper()
	q, err := testApp.CreateQuote(context.Background(), w.slugOf(t, id), app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: hqCopy(t, id, w.good).ID, Qty: 1}}}, phone)
	noErr(t, err)
	return q
}

// held is what a customer holds in one book (a store's id, or minus the merchant's).
func held(t *testing.T, cust, scope int64) map[string]int64 {
	t.Helper()
	return kv(t, `SELECT kind, balance FROM wallet_accounts WHERE customer_id=$1 AND scope_id=$2 AND balance <> 0`, cust, scope)
}

// The chain's one wallet beyond the samples (B-S39, B-S40 in
// balance_check_test.go): who may change it, what keeps the wallets apart,
// what the pages show, a payback across the merge (W14) and the checks
// catching a book written wrong (W47, W49, W51).
func TestChainWallet(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	w := newWalletChain(t)
	c, boss := w.chain, w.boss
	makati, bgc, ortigas := w.makati, w.bgc, w.ortigas
	owner := w.owner

	// A holds 100.00 at BGC; C topped up 1,000.00 + 100.00 at Makati and spent 330.00 there:
	// 300.00 of the principal, 30.00 of the bonus
	custA, phoneA := customer(t)
	w.topup(t, bgc, custA, app.TopupInput{Amount: 10000})
	custC, phoneC := customer(t)
	w.topup(t, makati, custC, app.TopupInput{TierID: w.tiers[makati][100000]})
	o := w.order(t, makati, phoneC, true, "C pays at Makati from stored value")
	if o.CreditPaid != 33000 || o.StoredPrincipalPaid != 30000 || o.StoredBonusPaid != 3000 {
		t.Fatalf("C's order at Makati: %+v", o)
	}
	// BGC does not see Makati's balance
	if q := w.quote(t, bgc, phoneC); q.StoreCredit != 0 || q.CreditChain != nil {
		t.Fatalf("BGC sees Makati's balance: %+v", q)
	}
	walletClean(t)
	wp, err := a.HQWalletOf(ctx, boss)
	noErr(t, err)
	if len(wp.Currencies) != 1 || wp.Currencies[0].Currency != "PHP" || wp.Currencies[0].Mode != "store" || wp.Currencies[0].Blocked != "" ||
		len(wp.Currencies[0].Stores) != 3 || wp.Currencies[0].Holders != 2 {
		t.Fatalf("the wallet page (A at BGC, C at Makati: 2 customers hold something): %+v", wp)
	}
	for _, s := range wp.Currencies[0].Stores {
		want := map[int64]app.HQWalletStore{makati: {Customers: 1, Principal: 70000, Bonus: 7000},
			bgc: {Customers: 1, Principal: 10000}, ortigas: {}}[s.BranchID]
		if s.Customers != want.Customers || s.Credit != want.Credit || s.Principal != want.Principal || s.Bonus != want.Bonus {
			t.Fatalf("store %d on the wallet page: %+v", s.BranchID, s)
		}
	}

	// ---- who may, and what keeps the wallets apart ----
	key := uniq("w")
	roles, err := a.ListHQRoles(ctx, boss)
	noErr(t, err)
	if !slices.Contains(roles.Catalog, app.PermHQWallet) || slices.Contains(roles.Default, app.PermHQWallet) {
		t.Fatalf("the boss gives the wallet; an administrator does not have it by default: %+v %+v", roles.Catalog, roles.Default)
	}
	admin := &app.HQScope{MerchantID: c.mid, Role: app.HQAdmin, Perms: roles.Default, All: true}
	_, err = a.HQWalletOf(ctx, admin)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.HQSetWallet(ctx, admin, c.boss, "PHP", "chain", key)
	wantCode(t, err, "FORBIDDEN")
	platform := &app.HQScope{MerchantID: c.mid, Role: app.HQBoss, Perms: app.HQPermCatalog, All: true, ReadOnly: true}
	_, err = a.HQWalletOf(ctx, platform)
	noErr(t, err)
	_, err = a.HQSetWallet(ctx, platform, c.boss, "PHP", "chain", key)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", "")
	wantCode(t, err, "VALIDATION")
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "one", key)
	wantCode(t, err, "VALIDATION")
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "store", key)
	wantCode(t, err, "INVALID_STATE")
	// a parcel forwarder's store keeps its own balances (its claims are paid into them)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = array_append(service_modes, 'parcel') WHERE id=$1`, ortigas)
	noErr(t, err)
	if wp, err := a.HQWalletOf(ctx, boss); err != nil || wp.Currencies[0].Blocked != "WALLET_PARCEL" {
		t.Fatalf("a parcel store blocks: %+v %v", wp, err)
	}
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", key)
	wantCode(t, err, "WALLET_PARCEL")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = array_remove(service_modes, 'parcel') WHERE id=$1`, ortigas)
	noErr(t, err)
	// balances the platform froze are not moved
	_, err = a.AdminFreezeBranchCredits(ctx, app.AdminActor{ID: 1}, bgc, true, "check")
	noErr(t, err)
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", key)
	wantCode(t, err, "WALLET_FROZEN")
	_, err = a.AdminFreezeBranchCredits(ctx, app.AdminActor{ID: 1}, bgc, false, "")
	noErr(t, err)
	walletClean(t)

	mv, err := a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", key)
	noErr(t, err)
	if mv.Customers != 2 || mv.Moved != 10000+77000 {
		t.Fatalf("the merge: %+v", mv)
	}
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", uniq("w"))
	wantCode(t, err, "INVALID_STATE")
	chainBook := -c.mid
	walletClean(t)

	// the customer sees one wallet; every store sees it
	cr, err := a.MyStoreCredits(ctx, custA)
	noErr(t, err)
	if len(cr) != 1 || cr[0].Chain == nil || cr[0].Chain.Stores != 3 || cr[0].Chain.MerchantID != c.mid || cr[0].BranchID != makati ||
		cr[0].Balance != 10000 || cr[0].Principal != 10000 {
		t.Fatalf("A's wallets: %+v", cr)
	}
	for _, id := range []int64{makati, bgc, ortigas} {
		if q := w.quote(t, id, phoneA); q.StoreCredit != 10000 || q.CreditChain == nil || q.CreditChain.Stores != 3 {
			t.Fatalf("store %d sees A's wallet: %d %+v", id, q.StoreCredit, q.CreditChain)
		}
	}
	if bs, err := a.BranchStored(ctx, bgc, custC); err != nil || bs.Chain == nil || len(bs.Holders) != 1 || bs.Holders[0].Principal != 70000 {
		t.Fatalf("BGC finds C's stored value: %+v %v", bs, err)
	}
	bc, err := a.BranchCredit(ctx, ortigas, today())
	noErr(t, err)
	if bc.Chain == nil || bc.Chain.Stores != 3 {
		t.Fatalf("Ortigas's balances page: %+v", bc)
	}
	// a store of the shared wallet cannot start forwarding parcels
	_, err = a.SaveModes(ctx, ortigas, []string{"pickup", "parcel"}, owner[ortigas])
	wantCode(t, err, "WALLET_PARCEL")
	// a store that closes leaves the customers' money to the others
	if cb, err := a.HQCloseCheck(ctx, boss, ortigas); err != nil || cb.Credit != 0 {
		t.Fatalf("Ortigas holds nothing of its own: %+v %v", cb, err)
	}
	// the shared wallet does not go back apart while customers hold money in it
	if wp, err := a.HQWalletOf(ctx, boss); err != nil || wp.Currencies[0].Mode != "chain" || wp.Currencies[0].Blocked != "WALLET_HELD" ||
		wp.Currencies[0].Customers != 2 || wp.Currencies[0].Principal != 80000 || wp.Currencies[0].Bonus != 7000 {
		t.Fatalf("the wallet page after: %+v %v", wp, err)
	}
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "store", uniq("w"))
	wantCode(t, err, "WALLET_HELD")

	// W14 across the merge: C is paid back at Ortigas for C's own reasons:
	// Makati gave 100.00, 70.00 is left, so 30.00 was used: 700.00 − 30.00
	q, err := a.StoredCashoutQuote(ctx, ortigas, custC, "customer")
	noErr(t, err)
	if q.BonusGiven != 10000 || q.ToppedUp != 100000 || q.Principal != 70000 || q.Bonus != 7000 || q.BonusUsed != 3000 ||
		q.PaidOut != 67000 || q.Clawback != 3000 {
		t.Fatalf("C's payback across the merge: %+v", q)
	}
	_, err = a.StoredCashout(ctx, ortigas, custC, app.CashoutInput{Reason: "customer", PayType: "cash", Consent: "in_person",
		Expect: i64(67000)}, owner[ortigas])
	noErr(t, err)
	if h := held(t, custC, chainBook); len(h) != 0 {
		t.Fatalf("C after the payback: %+v", h)
	}
	walletClean(t)

	// a top-up in the shared wallet (by the head office's offer, W52) tells
	// the customer where it is good
	custB, _ := customer(t)
	_, plan := w.hqPlan(t, app.StoredCampaignInput{Name: "总部充200送20", Tiers: []app.StoredTierInput{{Pay: 20000, Bonus: 2000}}})
	tp := w.topup(t, makati, custB, app.TopupInput{TierID: plan[20000]})
	var body string
	noErr(t, a.DB.QueryRow(ctx, `SELECT body FROM customer_messages WHERE customer_id=$1 AND msg_key='stored_topup' ORDER BY id DESC LIMIT 1`,
		custB).Scan(&body))
	if !strings.Contains(body, "3 家门店都能用") {
		t.Fatalf("the top-up message says where it is good: %q", body)
	}

	// ---- the checks catch a book written wrong ----
	wantBad := func(prefix string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		if !slices.ContainsFunc(bad, func(b string) bool { return strings.HasPrefix(b, prefix) }) {
			t.Fatalf("%s not caught: %v", prefix, bad)
		}
	}
	var mergeID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_merges WHERE move_id=$1 AND branch_id=$2 AND customer_id=$3`, mv.ID, bgc, custA).Scan(&mergeID))
	if _, err := a.DB.Exec(ctx, `UPDATE wallet_merges SET principal = principal + 1 WHERE id=$1`, mergeID); err == nil {
		t.Fatal("a merge was changed")
	}
	tamper(t, `UPDATE wallet_merges SET principal = principal + 1 WHERE id=$1`, mergeID)
	wantBad("W51")
	tamper(t, `UPDATE wallet_merges SET principal = principal - 1 WHERE id=$1`, mergeID)
	// the change dated after B's top-up: B's top-up was then in the wrong book
	if _, err := a.DB.Exec(ctx, `UPDATE merchant_wallet_moves SET after_journal = after_journal + 1 WHERE id=$1`, mv.ID); err == nil {
		t.Fatal("a change of the wallets was moved")
	}
	var topJ, after int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE topup_id=$1 AND kind='topup'`, tp.ID).Scan(&topJ))
	noErr(t, a.DB.QueryRow(ctx, `SELECT after_journal FROM merchant_wallet_moves WHERE id=$1`, mv.ID).Scan(&after))
	tamper(t, `UPDATE merchant_wallet_moves SET after_journal = $2 WHERE id=$1`, mv.ID, topJ)
	wantBad("W49")
	tamper(t, `UPDATE merchant_wallet_moves SET after_journal = $2 WHERE id=$1`, mv.ID, after)
	// a journal of the shared wallet done at another merchant's store
	other := newStore(t, false)
	tamper(t, `UPDATE wallet_journals SET branch_id = $2 WHERE id=$1`, topJ, other.branchID)
	wantBad("W47")
	tamper(t, `UPDATE wallet_journals SET branch_id = $2 WHERE id=$1`, topJ, makati)
	walletClean(t)
}

// A wallet nobody holds anything in goes together and back apart.
func TestChainWalletBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	mv, err := a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	if mv.Customers != 0 || mv.Moved != 0 {
		t.Fatalf("nothing to move: %+v", mv)
	}
	back, err := a.HQSetWallet(ctx, boss, c.boss, "PHP", "store", uniq("w"))
	noErr(t, err)
	w, err := a.HQWalletOf(ctx, boss)
	noErr(t, err)
	if back.Mode != "store" || w.Currencies[0].Mode != "store" || len(w.Currencies[0].Moves) != 2 || w.Currencies[0].Moves[0].ID != back.ID {
		t.Fatalf("back apart: %+v %+v", back, w)
	}
	// a balance kept at the store again is the store's own
	cust, phone := customer(t)
	o, err := c.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: c.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, c.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "x", ToCredit: true,
		Consent: "in_person", Amount: i64(100)}, c.staff)
	noErr(t, err)
	checked(t, "a refund into the store's own balance", o.ID)
	if cr, err := a.MyStoreCredits(ctx, cust); err != nil || len(cr) != 1 || cr[0].Chain != nil || cr[0].BranchID != c.branchID || cr[0].Credit != 100 {
		t.Fatalf("the store's own balance: %+v %v", cr, err)
	}
	walletClean(t)
}

func journalCount(t *testing.T) int64 {
	t.Helper()
	var n int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM wallet_journals`).Scan(&n))
	return n
}

// bookKind is the balance of one kind of the side accounts of a book.
func bookKind(t *testing.T, scope int64, kind string) int64 {
	t.Helper()
	var v int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts
		WHERE scope_id=$1 AND kind=$2 AND customer_id IS NULL`, scope, kind).Scan(&v))
	return v
}

// wantJournal checks the one journal found: done at the store, in the
// merchant's shared wallet, posting these amounts by account kind.
func wantJournal(t *testing.T, step, where string, arg, branchID, merchantID int64, want map[string]int64) {
	t.Helper()
	var id, branch, merchant int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT j.id, j.branch_id, COALESCE(j.merchant_id, 0) FROM wallet_journals j
		WHERE `+where, arg).Scan(&id, &branch, &merchant))
	if branch != branchID || merchant != merchantID {
		t.Fatalf("%s: journal %d done at %d in merchant %d's book, want %d and %d", step, id, branch, merchant, branchID, merchantID)
	}
	got := kv(t, `SELECT w.kind, sum(p.amount)::bigint FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
		WHERE p.journal_id = $1 AND w.merchant_id = $2 GROUP BY w.kind`, id, merchantID)
	if len(got) != len(want) {
		t.Fatalf("%s: %+v, want %+v", step, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: %+v, want %+v", step, got, want)
		}
	}
}

// kv reads rows of a name and an amount.
func kv(t *testing.T, sql string, args ...any) map[string]int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), sql, args...)
	noErr(t, err)
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var v int64
		noErr(t, rows.Scan(&k, &v))
		out[k] = v
	}
	noErr(t, rows.Err())
	return out
}

// wantStoreJournal is wantJournal for a journal of a store's own book.
func wantStoreJournal(t *testing.T, step, where string, arg, branchID int64, want map[string]int64) {
	t.Helper()
	var id, branch int64
	var merchant *int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT j.id, j.branch_id, j.merchant_id FROM wallet_journals j
		WHERE `+where, arg).Scan(&id, &branch, &merchant))
	if branch != branchID || merchant != nil {
		t.Fatalf("%s: journal %d done at %d in book %v, want the store %d's own", step, id, branch, merchant, branchID)
	}
	got := kv(t, `SELECT w.kind, sum(p.amount)::bigint FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
		WHERE p.journal_id = $1 AND w.branch_id = $2 GROUP BY w.kind`, id, branchID)
	if len(got) != len(want) {
		t.Fatalf("%s: %+v, want %+v", step, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: %+v, want %+v", step, got, want)
		}
	}
}
