package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 2 (balances and the books). Each test is the
// finding's example on a real database; the amounts are worked out by hand
// (docs/BALANCE_CHECK.md §4, B-S47 to B-S51).

// limitedTier makes the store's one offer a tier of 1,000.00 + 200.00 that
// each customer may take once.
func (s *storedStore) limitedTier(t *testing.T) int64 {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.SaveStoredCampaign(ctx, s.branchID, s.campaign, app.StoredCampaignInput{Name: "充值送", Tiers: []app.StoredTierInput{
		{Pay: 100000, Bonus: 20000, PerCustomer: ptr(1)}}}, s.owner)
	noErr(t, err)
	ov, err := a.StoredOverview(ctx, s.branchID)
	noErr(t, err)
	for _, c := range ov.Campaigns {
		if c.ID == s.campaign && len(c.Tiers) == 1 {
			return c.Tiers[0].ID
		}
	}
	t.Fatalf("the offer: %+v", ov.Campaigns)
	return 0
}

// B04-2: a tier each customer may take once. The customer's own top-up
// still waiting to be paid takes no place: asked for again (the code was
// lost), the new one replaces it. Once paid, the tier is closed to them.
func TestTopupAskedAgainReplacesTheOneWaiting(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	once := s.limitedTier(t)
	cust, _ := customer(t)

	first, err := a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: once})
	noErr(t, err)
	// the offers page still offers it to them: nothing was paid
	of, err := a.StoredOffers(ctx, s.slug, cust)
	noErr(t, err)
	if tr := of.Campaign.Tiers[0]; tr.Closed != "" || tr.Mine != 0 || of.Pending == nil || of.Pending.ID != first.ID {
		t.Fatalf("with one waiting: closed %q, taken %d, waiting %+v", tr.Closed, tr.Mine, of.Pending)
	}
	second, err := a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: once})
	noErr(t, err)
	var was string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM topups WHERE id=$1`, first.ID).Scan(&was))
	if second.ID == first.ID || was != "cancelled" {
		t.Fatalf("asked again: %d then %d, the first is %s", first.ID, second.ID, was)
	}
	// the one replaced cannot be paid; the new one can, once
	_, err = a.ConfirmTopup(ctx, s.branchID, first.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	if err == nil {
		t.Fatal("the top-up replaced was paid")
	}
	paid, err := a.ConfirmTopup(ctx, s.branchID, second.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	noErr(t, err)
	if b := storedAt(t, cust, s.branchID); paid.Status != "paid" || b.Principal != 100000 || b.Bonus != 20000 {
		t.Fatalf("paid: %s, holds %+v", paid.Status, b)
	}
	_, err = a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: once})
	wantCode(t, err, "STORED_TIER_CLOSED")
	of, err = a.StoredOffers(ctx, s.slug, cust)
	noErr(t, err)
	if tr := of.Campaign.Tiers[0]; tr.Closed != "per_customer" || tr.Mine != 1 {
		t.Fatalf("once paid: closed %q, taken %d", tr.Closed, tr.Mine)
	}
	walletClean(t)
}

// B04-6: two top-ups written for the wrong customer the same day, 1,000.00
// + 200.00 each. The later one undone, the earlier one can be too: another
// top-up undone is not money spent. Money spent still stops it.
func TestEarlierTopupUndoneAfterALaterOne(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	first := s.topupByCode(t, cust, s.big)
	second := s.topupByCode(t, cust, s.big)
	if b := storedAt(t, cust, s.branchID); b.Principal != 200000 || b.Bonus != 40000 {
		t.Fatalf("two top-ups: %+v", b)
	}
	noErr(t, a.RevokeTopup(ctx, s.branchID, second.ID, "记错人了", s.owner))
	noErr(t, a.RevokeTopup(ctx, s.branchID, first.ID, "记错人了", s.owner))
	if b := storedAt(t, cust, s.branchID); b.Principal != 0 || b.Bonus != 0 {
		t.Fatalf("both undone: %+v", b)
	}
	// spent in between: the earlier one stays (TOPUP_SPENT), as before
	third := s.topupByCode(t, cust, s.big)
	// (more than the 50.00 coupon that came with the top-up takes off)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 3, OptionIDs: []int64{s.spiceMild}}}, true, nil)
	noErr(t, err)
	if o.CreditPaid == 0 {
		t.Fatalf("nothing paid from the stored value: %+v", o.Totals)
	}
	checked(t, "paid from stored value", o.ID)
	fourth := s.topupByCode(t, cust, s.big)
	noErr(t, a.RevokeTopup(ctx, s.branchID, fourth.ID, "记错人了", s.owner))
	wantCode(t, a.RevokeTopup(ctx, s.branchID, third.ID, "", s.owner), "TOPUP_SPENT")
	walletClean(t)
}

// B04-8: the button pressed again with the same key after its answer was
// lost: the top-up is undone once and the second press is told so, not
// "only a top-up paid today can be undone".
func TestTopupUndoneTwiceWithOneKey(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	tp := s.topupByCode(t, cust, s.big)
	key := uniq("undo")
	noErr(t, a.RevokeTopupKeyed(ctx, s.branchID, tp.ID, "收错了", key, s.owner))
	noErr(t, a.RevokeTopupKeyed(ctx, s.branchID, tp.ID, "收错了", key, s.owner))
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals WHERE topup_id=$1 AND kind='topup_revoke'`, tp.ID).Scan(&n))
	if b := storedAt(t, cust, s.branchID); n != 1 || b.Principal != 0 || b.Bonus != 0 {
		t.Fatalf("%d journals undo it, the customer holds %+v", n, b)
	}
	// another press (another key): it is undone already
	wantCode(t, a.RevokeTopupKeyed(ctx, s.branchID, tp.ID, "收错了", uniq("undo"), s.owner), "TOPUP_NOT_REVOCABLE")
	// the same key for another reason is not the same request
	wantCode(t, a.RevokeTopupKeyed(ctx, s.branchID, tp.ID, "别的原因", key, s.owner), "IDEMPOTENCY_CONFLICT")
	walletClean(t)
}

// B04-5: the store's balance page lists the latest entries only; the
// period's totals are of all of them. Three refunds of 10.00 into a balance
// with room for two in the list: paid in 30.00, not 20.00.
func TestStoreBalancePageTotalsCountEveryEntry(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 3, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	chicken := itemByName(o, "chicken")
	for i := 0; i < 3; i++ {
		_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(chicken.ID, 1), Reason: "凉了", ToCredit: true, Amount: i64(1000),
			Consent: "in_person", IdemKey: uniq("r")}, s.staff)
		noErr(t, err)
	}
	checked(t, "three refunds into the balance", o.ID)
	if c := creditAt(t, cust, s.branchID); c != 3000 {
		t.Fatalf("balance %d, hand-worked 3000", c)
	}
	defer app.SetCreditEntriesMax(2)()
	bc, err := a.BranchCredit(ctx, s.branchID, today())
	noErr(t, err)
	if len(bc.Entries) != 2 || bc.In != 3000 || bc.Used != 0 || bc.Revoked != 0 || bc.Owed != 3000 {
		t.Fatalf("%d entries listed; in %d used %d revoked %d owed %d, hand-worked 3000 0 0 3000", len(bc.Entries), bc.In, bc.Used,
			bc.Revoked, bc.Owed)
	}
	// spent and revoked are summed the same way: 5.00 spent, one refund revoked
	o2, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}}, true, i64(3000))
	noErr(t, err)
	checked(t, "paid from the balance", o2.ID)
	bc, err = a.BranchCredit(ctx, s.branchID, today())
	noErr(t, err)
	if len(bc.Entries) != 2 || bc.In != 3000 || bc.Used != o2.CreditPaid || o2.CreditPaid == 0 || bc.Owed != 3000-o2.CreditPaid {
		t.Fatalf("after spending %d: %d entries, in %d used %d owed %d", o2.CreditPaid, len(bc.Entries), bc.In, bc.Used, bc.Owed)
	}
	walletClean(t)
}

// B04-3: the chain's one wallet, used, emptied and taken apart again; the
// customer then tops up 1,000.00 + 100.00 at Makati, the merchant's first
// store. The platform's customer page shows Makati with 1,100.00: the empty
// accounts left in the merchant's book are no row and hide no store's.
func TestPlatformSeesStoreBalanceAfterWalletsApartAgain(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	w := newWalletChain(t)
	makati := w.makati
	cust, _ := customer(t)
	w.topup(t, makati, cust, app.TopupInput{TierID: w.tiers[makati][100000]})
	_, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	// in the shared wallet the platform sees one row, the chain's
	rows, err := a.AdminStoreCredits(ctx, cust)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Chain == nil || rows[0].Balance != 110000 {
		t.Fatalf("in the shared wallet: %+v", rows)
	}
	// paid back in full for the customer's own reasons: nothing of the
	// 100.00 given was used, so the 1,000.00 paid goes back
	_, err = a.StoredCashout(ctx, makati, cust, app.CashoutInput{Reason: "customer", PayType: "cash", Consent: "in_person",
		Expect: i64(100000)}, w.owner[makati])
	noErr(t, err)
	// emptied, still the chain's wallet: the row stays, holding nothing
	rows, err = a.AdminStoreCredits(ctx, cust)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Chain == nil || rows[0].Balance != 0 {
		t.Fatalf("the shared wallet emptied: %+v", rows)
	}
	_, err = a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "store", uniq("w"))
	noErr(t, err)
	// Makati's own offer, paused while the wallet was one, is on again
	ov, err := a.StoredOverview(ctx, makati)
	noErr(t, err)
	noErr(t, a.SetStoredCampaignStatus(ctx, makati, ov.Campaigns[0].ID, "active", w.owner[makati]))
	w.topup(t, makati, cust, app.TopupInput{TierID: w.tiers[makati][100000]})
	rows, err = a.AdminStoreCredits(ctx, cust)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Chain != nil || rows[0].BranchID != makati || rows[0].Balance != 110000 ||
		rows[0].Principal != 100000 || rows[0].Bonus != 10000 {
		t.Fatalf("the platform's page, hand-worked Makati 1,100.00 (1,000.00 + 100.00): %+v", rows)
	}
	// the account it would freeze is Makati's, not the merchant's empty one
	var at *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT branch_id FROM wallet_accounts WHERE id=$1`, rows[0].AccountID).Scan(&at))
	if at == nil || *at != makati {
		t.Fatalf("the row's account is in book %v", at)
	}
	walletClean(t)
}

// B04-7: 1,000.00 + 100.00 topped up at Makati, 330.00 of it spent, the
// same again topped up, and the wallets made one the same day. Neither
// top-up is undone from the shared wallet: what was spent of them is in
// Makati's book, where the shared wallet's does not show it.
func TestTopupBeforeTheMergeIsNotUndoneAfter(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	w := newWalletChain(t)
	makati := w.makati
	cust, phone := customer(t)
	first := w.topup(t, makati, cust, app.TopupInput{TierID: w.tiers[makati][100000]})
	o := w.order(t, makati, phone, true, "330.00 from the stored value")
	if o.StoredPrincipalPaid != 30000 || o.StoredBonusPaid != 3000 {
		t.Fatalf("the order took %d + %d, hand-worked 300.00 + 30.00", o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	second := w.topup(t, makati, cust, app.TopupInput{TierID: w.tiers[makati][100000]})
	_, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	wantCode(t, a.RevokeTopup(ctx, makati, first.ID, "记错了", w.owner[makati]), "TOPUP_MOVED")
	wantCode(t, a.RevokeTopup(ctx, makati, second.ID, "记错了", w.owner[makati]), "TOPUP_MOVED")
	// 2,000.00 − 300.00 and 200.00 − 30.00, all in the shared wallet
	if h := held(t, cust, -w.mid); h["stored_principal"] != 170000 || h["stored_bonus"] != 17000 {
		t.Fatalf("the customer holds %+v, hand-worked 1,700.00 + 170.00", h)
	}
	walletClean(t)
}

// B04-4 (B-S49): the platform froze X's 50.00 for a stolen account. The store's
// balances are then frozen for a check and freed: Y's are free again, X's
// stay frozen with their own reason. Freed on its own while the store's are
// frozen, X's balance is free only once the store's are.
func TestStoreFreedKeepsABalanceFrozenOnItsOwn(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	admin := app.AdminActor{ID: 1}
	water := []app.QuoteLineInput{{ItemID: s.water, Qty: 1}}
	custX, phoneX := customer(t)
	o, err := s.placeAs(t, phoneX, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "凉了", ToCredit: true,
		Amount: i64(5000), Consent: "in_person", IdemKey: uniq("r")}, s.staff)
	noErr(t, err)
	checked(t, "50.00 into X's balance", o.ID)
	custY, phoneY := customer(t)
	s.topupByCode(t, custY, s.big)

	acctX := storedAt(t, custX, s.branchID).AccountID
	noErr(t, a.AdminFreezeCredit(ctx, admin, acctX, true, "账号被盗"))
	n, err := a.AdminFreezeBranchCredits(ctx, admin, s.branchID, true, "盘账")
	noErr(t, err)
	// X's refund balance, Y's principal and bonus
	if n != 3 {
		t.Fatalf("%d balances holding money frozen with the store, hand-counted 3", n)
	}
	notes := func(cust int64) map[string]string {
		t.Helper()
		rows, err := a.DB.Query(ctx, `SELECT kind, frozen::text || ':' || frozen_own::text || ':' || frozen_note FROM wallet_accounts
			WHERE customer_id=$1 AND branch_id=$2`, cust, s.branchID)
		noErr(t, err)
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var k, v string
			noErr(t, rows.Scan(&k, &v))
			out[k] = v
		}
		return out
	}
	if x, y := notes(custX), notes(custY); x["store_credit"] != "true:true:账号被盗" || y["stored_principal"] != "true:false:盘账" {
		t.Fatalf("frozen with the store: X %v, Y %v", x, y)
	}
	// (three chicken: more than the 50.00 coupon that came with Y's top-up takes off)
	chicken3 := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 3, OptionIDs: []int64{s.spiceMild}}}
	_, err = s.placeAs(t, phoneY, "pickup", chicken3, true, nil)
	wantCode(t, err, "CREDIT_FROZEN")

	_, err = a.AdminFreezeBranchCredits(ctx, admin, s.branchID, false, "")
	noErr(t, err)
	// Y's are free: the stored value pays
	oy, err := s.placeAs(t, phoneY, "pickup", chicken3, true, nil)
	noErr(t, err)
	if oy.CreditPaid == 0 {
		t.Fatalf("Y's stored value did not pay: %+v", oy.Totals)
	}
	checked(t, "Y pays once the store's balances are freed", oy.ID)
	// X's is not, and says why
	_, err = s.placeAs(t, phoneX, "pickup", water, true, nil)
	wantCode(t, err, "CREDIT_FROZEN")
	if x := notes(custX); x["store_credit"] != "true:true:账号被盗" {
		t.Fatalf("X after the store's were freed: %v", x)
	}
	if c := storedAt(t, custX, s.branchID); !c.Frozen || c.Balance != 5000 {
		t.Fatalf("X holds %+v, hand-worked 50.00 frozen", c)
	}
	// a stored value is not opened beside it
	_, err = a.CreateTopup(ctx, s.slug, custX, app.TopupInput{TierID: s.big})
	wantCode(t, err, "CREDIT_FROZEN")

	// the store's frozen again, X's freed on its own: still frozen, as the
	// store's, and for the store's reason (review 21f1e0c B02+B03+B04-8: the
	// reason was emptied); freed with them
	_, err = a.AdminFreezeBranchCredits(ctx, admin, s.branchID, true, "盘账")
	noErr(t, err)
	noErr(t, a.AdminFreezeCredit(ctx, admin, acctX, false, ""))
	if x := notes(custX); x["store_credit"] != "true:false:盘账" {
		t.Fatalf("X freed on its own in a frozen store: %v", x)
	}
	_, err = s.placeAs(t, phoneX, "pickup", water, true, nil)
	wantCode(t, err, "CREDIT_FROZEN")
	_, err = a.AdminFreezeBranchCredits(ctx, admin, s.branchID, false, "")
	noErr(t, err)
	if x := notes(custX); x["store_credit"] != "false:false:" {
		t.Fatalf("X once the store's are freed: %v", x)
	}
	ox, err := s.placeAs(t, phoneX, "pickup", water, true, nil)
	noErr(t, err)
	// water 30.00 of the 50.00
	if ox.CreditPaid != 3000 || creditAt(t, custX, s.branchID) != 2000 {
		t.Fatalf("X paid %d from the balance and holds %d, hand-worked 30.00 and 20.00", ox.CreditPaid, creditAt(t, custX, s.branchID))
	}
	checked(t, "X pays once freed", ox.ID)
	walletClean(t)
}

// B07-1 (KC16, W39; B-S48): 10 盒 of milk for ₱950.00 and 1 盒 given with them.
// 2 盒 go back with no amount written: the supplier's bill is 2 × ₱95.00 =
// ₱190.00 (what the store last paid, not the ₱0 of the 盒 given), and the
// store owes ₱950.00 − ₱190.00 = ₱760.00.
func TestReturnAfterAGiftIsAtThePricePaid(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30,
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, Main: true}}})
	_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 10 * milli, Price: 9500},
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 1 * milli, Gift: true}}}, uniq("r"), b.oa)
	noErr(t, err)
	if d := b.dues(t)[dairy]; d != 95000 {
		t.Fatalf("owed %d after the receipt, hand-worked 950.00", d)
	}
	// the supplier's page shows what was last paid, not 0
	sups, err := a.Suppliers(ctx, b.owner, b.branchID, false, time.Now())
	noErr(t, err)
	for _, s := range sups {
		if s.ID == dairy && (len(s.Items) != 1 || s.Items[0].LastPrice == nil || *s.Items[0].LastPrice != 9500) {
			t.Fatalf("the last price paid: %+v, hand-worked 95.00 a 盒", s.Items)
		}
	}
	tg, err := a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: dairy, Lines: []app.ReturnLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Reason: "broken"}}}, uniq("t"), b.oa)
	noErr(t, err)
	if tg.Lines[0].Bill == nil || *tg.Lines[0].Bill != 19000 {
		t.Fatalf("the supplier's bill for 2 盒: %v, hand-worked 190.00", tg.Lines[0].Bill)
	}
	if d := b.dues(t)[dairy]; d != 76000 {
		t.Fatalf("owed %d after the return, hand-worked 760.00", d)
	}
	// the stock side is as it was (KC4, KC16): the 11 盒 cost 950.00, 2 of
	// them leave at the average, 950.00 × 2/11 = 172.73, and 9 盒 worth
	// 777.27 are left; the 17.27 between that and the bill is the return's
	// difference
	if q, amt := b.level(t, "milk"); q != 9000*milli || amt != 77727 || tg.Total == nil || *tg.Total != 17273 {
		t.Fatalf("milk %d ml worth %d, the return at %v; hand-worked 9,000 ml, 777.27 and 172.73", q/milli, amt, tg.Total)
	}
	wantBooks(t, "B07-1", b.accounts(t), map[string]int64{"supplier_due": 76000, "store_purchase": -76000})
	b.books(t, "B07-1 returned")
}

// B05-5: money to a supplier is not moved without a key: the same 5,000.00
// sent twice without one was paid twice.
func TestSupplierMoneyNeedsAKey(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30})
	_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 50 * milli, Price: 10000}}}, uniq("r"), b.oa)
	noErr(t, err)
	pay := app.SupplierMoveInput{SupplierID: dairy, Kind: "pay", Amount: 500000, Way: "cash"}
	for _, key := range []string{"", strings.Repeat("k", 101)} {
		_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, pay, key, b.oa)
		wantCode(t, err, "VALIDATION")
	}
	if d := b.dues(t)[dairy]; d != 500000 {
		t.Fatalf("owed %d with nothing paid, hand-worked 5,000.00", d)
	}
	// with its key, sent twice it is paid once
	key := uniq("m")
	_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, pay, key, b.oa)
	noErr(t, err)
	_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, pay, key, b.oa)
	noErr(t, err)
	wantBooks(t, "B05-5", b.accounts(t), map[string]int64{"store_purchase": -500000, "store_supplier_cash": 500000})
	b.books(t, "B05-5 paid once")
}

// B05-12: a statement lists every entry of its days or says the days are
// too many; it does not drop the oldest and total the rest. Three receipts
// of 100.00 with room for two: refused; with room for three: bought 300.00,
// from 0 to 300.00.
func TestSupplierStatementIsWholeOrRefused(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30})
	for i := 0; i < 3; i++ {
		_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 1 * milli, Price: 10000}}}, uniq("r"), b.oa)
		noErr(t, err)
	}
	restore := app.SetSupplierStatementMax(2)
	_, err := a.SupplierStatementOf(ctx, b.branchID, dairy, "", "")
	restore()
	wantCode(t, err, "STATEMENT_TOO_LONG")
	if d := details(t, err); d["max"] != 2 {
		t.Fatalf("the most a statement lists: %+v", d)
	}
	defer app.SetSupplierStatementMax(3)()
	st, err := a.SupplierStatementOf(ctx, b.branchID, dairy, "", "")
	noErr(t, err)
	if len(st.Entries) != 3 || st.Opening != 0 || st.Bought != 30000 || st.Closing != 30000 {
		t.Fatalf("the statement: %d entries, from %d, bought %d, to %d; hand-worked 3, 0, 300.00, 300.00", len(st.Entries), st.Opening,
			st.Bought, st.Closing)
	}
}

// B05-13: a fine of 500.00 in cash, the days to explain still running when
// the platform stops fines carrying money in the country. Kept at review it
// books nothing and is not in effect; the owner drops it.
func TestFineWithMoneyStoppedBeforeItTakesEffect(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)
	fine, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 50000, How: "cash"}, now)
	noErr(t, err)
	_, err = a.SaveDisciplineCountry(ctx, f.owner, "PH", false, "菲律宾劳动法不许从工资里扣罚款。")
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.SaveDisciplineCountry(context.Background(), f.owner, "PH", true, "")
		noErr(t, err)
	})
	_, err = a.ExplainStaffAction(ctx, f.cheng, fine.ID, "那天客人多，找错了钱", now)
	noErr(t, err)
	_, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "keep", "", 0, now)
	wantCode(t, err, "FINE_NO_MONEY")
	_, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "lessen", "少罚一点", 20000, now)
	wantCode(t, err, "FINE_NO_MONEY")
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM staff_actions WHERE id=$1`, fine.ID).Scan(&status))
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 || status != "review" {
		t.Fatalf("the fine is %s and 阿成 owes %d: it still waits for review and nothing is booked", status, d)
	}
	v, err := a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "drop", "这个国家不扣钱了", 0, now)
	noErr(t, err)
	if v.State != "revoked" || staffDueOf(t, f.s.branchID, f.chengID) != 0 {
		t.Fatalf("dropped: %+v", v)
	}
	staffChecked(t, "B05-13 dropped")
}

// B10-13: 500.00 owed to one supplier and 500.00 paid ahead to another are
// two accounts to settle before the store closes, not nothing.
func TestCloseCheckCountsSuppliersApart(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	b.secondStore(t, "BGC")
	mid, _ := merchantOf(t, b.branchID)
	scope, err := a.HQScopeFor(ctx, ownerUser(t, b.ownerName), mid)
	noErr(t, err)
	first := b.supplier(t, app.SupplierInput{Name: "甲", Terms: "month", TermsDays: 30})
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &first, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 5 * milli, Price: 10000}}}, uniq("r"), b.oa)
	noErr(t, err)
	second := b.supplier(t, app.SupplierInput{Name: "乙", Terms: "month", TermsDays: 30})
	b.money(t, second, app.SupplierMoveInput{Kind: "pay", Amount: 50000, Way: "bank"})
	if d := b.dues(t); d[first] != 50000 || d[second] != -50000 {
		t.Fatalf("owed %+v, hand-worked +500.00 and −500.00", d)
	}
	blk, err := a.HQCloseCheck(ctx, scope, b.branchID)
	noErr(t, err)
	if blk.Supplier != 50000 || blk.SupplierOver != 50000 {
		t.Fatalf("the close check: owed %d, ahead %d; hand-worked 500.00 and 500.00", blk.Supplier, blk.SupplierOver)
	}
	err = a.HQCloseStore(ctx, scope, b.branchID)
	wantCode(t, err, "CLOSE_BLOCKED")
	if d := details(t, err); d["supplier"] != int64(50000) || d["supplier_over"] != int64(50000) {
		t.Fatalf("CLOSE_BLOCKED says %+v", d)
	}
	b.books(t, "B10-13")
}

// B12b-1 (W45): a merchant whose customer holds stored value, 1,000.00 +
// 200.00, and no refund balance is not deleted: 1,200.00 is owed.
func TestMerchantOwingStoredValueIsNotDeleted(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	s.topupByCode(t, cust, s.big)
	admin := adminActor(t)
	mid, name := merchantOf(t, s.branchID)
	noErr(t, a.SuspendMerchant(ctx, admin, mid, "papers missing"))
	err := a.DeleteMerchant(ctx, admin, mid, name)
	wantCode(t, err, "CREDIT_OWED")
	if d := details(t, err); d["owed"] != int64(120000) {
		t.Fatalf("CREDIT_OWED says %+v, hand-worked 1,200.00", d)
	}
	var gone bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM merchants WHERE id=$1`, mid).Scan(&gone))
	if gone {
		t.Fatal("the merchant was deleted")
	}
	// paid back, it can go
	_, err = a.StoredCashout(ctx, s.branchID, cust, app.CashoutInput{Reason: "store", PayType: "cash", Consent: "in_person"}, s.owner)
	noErr(t, err)
	noErr(t, a.DeleteMerchant(ctx, admin, mid, name))
	walletClean(t)
}

// B12b-7: in a chain whose wallet is one for all its stores, a store that
// only hired does not open ordering as a parcel forwarder, and the head
// office does not open a new store that takes parcels (WALLET_PARCEL, as
// changing a store's ways of selling has it).
func TestNoParcelStoreIntoTheSharedWallet(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	w := newWalletChain(t)
	_, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes='{hire}' WHERE id=$1`, w.ortigas)
	noErr(t, err)
	wantCode(t, a.OpenOrdering(ctx, w.ortigas, []string{"parcel"}, w.owner[w.ortigas]), "WALLET_PARCEL")
	wantCode(t, a.OpenOrdering(ctx, w.ortigas, []string{"pickup", "parcel"}, w.owner[w.ortigas]), "WALLET_PARCEL")
	var modes []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT service_modes FROM branches WHERE id=$1`, w.ortigas).Scan(&modes))
	if len(modes) != 1 || modes[0] != "hire" {
		t.Fatalf("a refused opening changed the store: %v", modes)
	}
	noErr(t, a.OpenOrdering(ctx, w.ortigas, []string{"pickup"}, w.owner[w.ortigas]))

	in := app.HQOpenInput{Name: "Pasig 集运", Modes: []string{"pickup", "parcel"}, Place: manila(), From: w.makati}
	var before, after int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1`, w.mid).Scan(&before))
	_, err = a.HQOpenStore(ctx, w.boss, in)
	wantCode(t, err, "WALLET_PARCEL")
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1`, w.mid).Scan(&after))
	if after != before {
		t.Fatalf("a refused opening left a store: %d → %d", before, after)
	}
	in.Modes = []string{"pickup"}
	_, err = a.HQOpenStore(ctx, w.boss, in)
	noErr(t, err)
	walletClean(t)
}

// B13-1 (W4; B-S47): a cut of 300.00 paid from 1,000.00 + 200.00 of stored
// value takes 250.00 of the principal and 50.00 of the bonus (300.00 ×
// 1,000/1,200 and × 200/1,200). The booking cancelled, by the store or by
// the guest, or the guest not coming: all of it goes back, the customer
// holds 1,000.00 + 200.00 again and the order keeps nothing paid.
func TestServiceOrderNotHappeningGivesTheBalanceBack(t *testing.T) {
	s := newPackShop(t)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	noErr(t, a.AcceptStoredTerms(ctx, s.branchID, owner))
	_, err := a.SaveStoredCampaign(ctx, s.branchID, 0, app.StoredCampaignInput{Name: "充1000送200",
		Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 20000}}}, owner)
	noErr(t, err)
	ov, err := a.StoredOverview(ctx, s.branchID)
	noErr(t, err)
	cust, phone := customer(t)
	tp, err := a.CreateTopup(ctx, s.slug, cust, app.TopupInput{TierID: ov.Campaigns[0].Tiers[0].ID})
	noErr(t, err)
	_, err = a.ConfirmTopup(ctx, s.branchID, tp.ID, app.TopupConfirm{PayType: "cash"}, owner)
	noErr(t, err)

	booked := func(step string, day int) *app.Order {
		t.Helper()
		o := s.book(t, phone, s.at(day, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
		sp, err := a.RequestCreditCode(ctx, o.ID, "", "spend", s.staff0())
		noErr(t, err)
		o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff0())
		noErr(t, err)
		if b := storedAt(t, cust, s.branchID); o.Totals.Total != 30000 || o.CreditPaid != 30000 || o.StoredPrincipalPaid != 25000 ||
			o.StoredBonusPaid != 5000 || b.Principal != 75000 || b.Bonus != 15000 {
			t.Fatalf("%s paid from stored value: %d of %d (%d + %d), the customer holds %d + %d; hand-worked 300.00 (250.00 + 50.00), 750.00 + 150.00",
				step, o.CreditPaid, o.Totals.Total, o.StoredPrincipalPaid, o.StoredBonusPaid, b.Principal, b.Bonus)
		}
		checked(t, step+": paid from stored value", o.ID)
		return o
	}
	back := func(step string, id int64) {
		t.Helper()
		o := s.order(t, id)
		if b := storedAt(t, cust, s.branchID); o.AcceptanceStatus != "cancelled" || o.CreditPaid != 0 || o.StoredPrincipalPaid != 0 ||
			o.StoredBonusPaid != 0 || b.Principal != 100000 || b.Bonus != 20000 {
			t.Fatalf("%s: the order is %s and keeps %d (%d + %d), the customer holds %d + %d; hand-worked 0 and 1,000.00 + 200.00",
				step, o.AcceptanceStatus, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, b.Principal, b.Bonus)
		}
		checked(t, step, id)
		walletClean(t)
	}

	o := booked("the store cancels", 2)
	noErr(t, a.CancelService(ctx, o.ID, "store", "师傅请假", s.staff0()))
	back("cancelled by the store", o.ID)

	o = booked("the guest cancels", 3)
	noErr(t, a.CustomerCancelService(ctx, s.tokens[o.ID], "有事"))
	back("cancelled by the guest", o.ID)

	o = booked("the guest does not come", 4)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET starts_at = now() - interval '20 minutes' WHERE id=$1`, o.ID)
	noErr(t, err)
	noErr(t, a.NoShowService(ctx, o.ID, s.staff0()))
	back("the guest did not come", o.ID)
}

// B15b-11 (W45): what customers hold at a parcel store, on the platform's
// watch page, counts a card of uses too: one card of 2,500.00 and nothing
// else is 2,500.00 held, not 0.
func TestParcelWatchCountsCards(t *testing.T) {
	s := newPackShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	s.sellPack(t, phone, s.plan(t, "剪发 10 次卡", s.cut, 10, 250000))
	_, err := a.SaveModes(ctx, s.branchID, []string{"visit", "pickup", "delivery", "parcel"}, s.staff0())
	noErr(t, err)
	list, err := a.ParcelWatch(ctx)
	noErr(t, err)
	var row *app.ParcelWatchRow
	for _, r := range list {
		if r.BranchID == s.branchID {
			row = r
		}
	}
	if row == nil || row.Balances != 250000 {
		t.Fatalf("the watch page: %+v, hand-worked 2,500.00 held", row)
	}
	// money of another currency left in the store's book is not added to it
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='USD' WHERE id=$1`, s.branchID)
	noErr(t, err)
	list, err = a.ParcelWatch(ctx)
	noErr(t, err)
	for _, r := range list {
		if r.BranchID == s.branchID && (r.Balances != 0 || r.Currency != "USD") {
			t.Fatalf("pesos counted as %s: %d", r.Currency, r.Balances)
		}
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='PHP' WHERE id=$1`, s.branchID)
	noErr(t, err)
	walletClean(t)
}

// daysBack dates a store's journals so many days back, as if they had been
// written then (a day is closed only once it has ended, M1-6), and gives the
// store's day they are on now.
func daysBack(t *testing.T, branchID int64, days int) string {
	t.Helper()
	tamper(t, `UPDATE wallet_journals SET created_at = created_at - make_interval(days => $2) WHERE branch_id=$1`, branchID, days)
	var day string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT max((j.created_at AT TIME ZONE b.timezone)::date)::text
		FROM wallet_journals j JOIN branches b ON b.id = j.branch_id WHERE b.id=$1`, branchID).Scan(&day))
	return day
}

// M1-6: a book's days are closed one after another, each once it has ended.
// A day not over, the day after a day not closed and a day before the last
// one closed are not closed.
func TestWalletDaysCloseInOrder(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	s.topupPaid(t, cust, s.big, "cash")
	closeDay := func(day string, plus int) (int, error) {
		var rows int
		err := a.DB.QueryRow(ctx, `SELECT wallet_close_day($1, $2::date + $3::int)`, s.branchID, day, plus).Scan(&rows)
		return rows, err
	}
	var today string
	noErr(t, a.DB.QueryRow(ctx, `SELECT (now() AT TIME ZONE timezone)::date::text FROM branches WHERE id=$1`, s.branchID).Scan(&today))
	// today is not over, tomorrow has not come
	_, err := closeDay(today, 0)
	wantDBError(t, err, "has not ended")
	_, err = closeDay(today, 1)
	wantDBError(t, err, "has not ended")

	// the top-up three days ago: that day first, then the next, then the next
	first := daysBack(t, s.branchID, 3)
	_, err = closeDay(first, 2)
	wantDBError(t, err, "its first day")
	rows, err := closeDay(first, 0)
	noErr(t, err)
	if rows < 4 {
		t.Fatalf("the first day closed %d accounts", rows)
	}
	_, err = closeDay(first, 2)
	wantDBError(t, err, "the day after the last one closed")
	// a day closed is closed once
	if rows, err = closeDay(first, 0); err != nil || rows != 0 {
		t.Fatalf("closed again: %d %v", rows, err)
	}
	for plus := 1; plus <= 2; plus++ {
		_, err = closeDay(first, plus)
		noErr(t, err)
	}
	// each day opens with what the day before closed with: 1,000.00 of principal
	var opening, closing int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT opening, closing FROM wallet_daily_balances WHERE account_id=$1 AND day = $2::date + 2`,
		acctID(t, s.branchID, "stored_principal", cust), first).Scan(&opening, &closing))
	if opening != 100000 || closing != 100000 {
		t.Fatalf("two days on: opened with %d, closed with %d, hand-worked 1,000.00", opening, closing)
	}
	walletClean(t)
}

// M1-8: a balance moves only with its posting. A trigger written later that
// set a balance passed the guard, being a trigger: it is stopped at once,
// and one that moved the account's number on too when the transaction ends.
func TestBalanceMovesOnlyWithItsPosting(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	s.topupPaid(t, cust, s.big, "cash")
	prin := acctID(t, s.branchID, "stored_principal", cust)
	rogue := func(set string) (insert, commit error) {
		tx, err := a.DB.Begin(ctx)
		noErr(t, err)
		defer tx.Rollback(ctx) //nolint:errcheck
		for _, q := range []string{
			`CREATE TEMP TABLE b2_rogue (account_id BIGINT) ON COMMIT DROP`,
			`CREATE FUNCTION pg_temp.b2_rogue_set() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN UPDATE wallet_accounts SET ` + set + ` WHERE id = NEW.account_id; RETURN NEW; END $$`,
			`CREATE TRIGGER b2_rogue BEFORE INSERT ON b2_rogue FOR EACH ROW EXECUTE FUNCTION pg_temp.b2_rogue_set()`,
		} {
			_, err = tx.Exec(ctx, q)
			noErr(t, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO b2_rogue VALUES ($1)`, prin); err != nil {
			return err, nil
		}
		return nil, tx.Commit(ctx)
	}
	ins, _ := rogue(`balance = balance + 1`)
	wantDBError(t, ins, "a wallet balance only changes by a posting")
	ins, com := rogue(`balance = balance + 1, posting_seq = posting_seq + 1, last_hash = '\x00'`)
	noErr(t, ins)
	wantDBError(t, com, "with no posting saying so")
	if b := storedAt(t, cust, s.branchID); b.Principal != 100000 {
		t.Fatalf("the balance moved: %+v", b)
	}
	// a posting still moves it
	second := s.topupPaid(t, cust, s.big, "cash")
	if b := storedAt(t, cust, s.branchID); second.Status != "paid" || b.Principal != 200000 {
		t.Fatalf("after another top-up: %+v", b)
	}
	walletClean(t)
}

// M1-9: a key in the books is that journal. Sent again as it was, nothing is
// written and nothing is wrong; sent as another kind or with other amounts,
// it is refused, where it was answered as if it had been booked.
func TestSameKeyAnotherJournalIsRefused(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	tp := s.topupPaid(t, cust, s.big, "cash")
	var jid int64
	var key, cur string
	var accts, amts []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT j.id, j.idem_key, j.currency, array_agg(p.account_id ORDER BY p.id), array_agg(p.amount ORDER BY p.id)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id WHERE j.topup_id=$1 AND j.kind='topup'
		GROUP BY j.id`, tp.ID).Scan(&jid, &key, &cur, &accts, &amts))
	post := func(kind string, amounts []int64) (id int64, fresh bool, err error) {
		err = a.DB.QueryRow(ctx, `SELECT o_id, o_fresh FROM wallet_post_journal($1,$2,$3,$4,NULL,NULL,$5,NULL,'system',NULL,NULL,'',NULL,$6,$7)`,
			kind, key, s.branchID, cur, tp.ID, accts, amounts).Scan(&id, &fresh)
		return
	}
	id, fresh, err := post("topup", amts)
	if err != nil || fresh || id != jid {
		t.Fatalf("the same journal again: %d (was %d) fresh %v, %v", id, jid, fresh, err)
	}
	double := make([]int64, len(amts))
	for i, v := range amts {
		double[i] = 2 * v
	}
	_, _, err = post("topup", double)
	wantDBError(t, err, "is in the books already")
	_, _, err = post("topup_revoke", amts)
	wantDBError(t, err, "is in the books already")
	if b := storedAt(t, cust, s.branchID); b.Principal != 100000 || b.Bonus != 20000 {
		t.Fatalf("the customer holds %+v, hand-worked 1,000.00 + 200.00", b)
	}
	walletClean(t)
}
