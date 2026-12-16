package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Changing an order's details through the open API, batch 2 below ②
// (docs/ORDER_EDIT_DESIGN.md §10, Q15; docs/PRICING_CHECK.md rule GZ13,
// sample GZ-S12; docs/BALANCE_CHECK.md B-S57). Every number here was worked
// out by hand in those sections; never copy a number from the program's
// output into this file. Every step is checked.

// GZ-S12, B-S57: a key with 动钱 and a cap of 25.00 a day moves an order
// paid from the store balance to the cheaper area: 20.00 back to the
// balance and 20.00 counted; back to the dearer one counts 0; another 20.00
// less would go over the cap and nothing of it stays; a person is never
// counted.
func TestPricingSampleGZS12_KeyMovesArea(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	// 500.00 in the balance from a refund of an earlier pickup (a person's,
	// never counted)
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 2}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	first, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	first = finishPickup(t, first, g.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "set").ID, 2), Reason: "x",
		ToCredit: true, Consent: "phone", Amount: i64(50000)}, g.staff)
	noErr(t, err)
	if c := creditAt(t, cust, g.branchID); c != 50000 {
		t.Fatalf("balance %d, 500.00 given", c)
	}
	key, keyID := moneyKey(t, g.branchID, 2500) // ₱25.00 a day

	// the set to 萨尔塞多村: 380 + 69 = 449.00, all from the balance, 51.00 left
	at := g.salcedoAt()
	q, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Salcedo Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.Totals.Total != 44900 || o.CreditPaid != 44900 || creditAt(t, cust, g.branchID) != 5100 {
		t.Fatalf("placed: total %d paid from the balance %d, left %d; hand-worked 449.00, 449.00, 51.00", o.Totals.Total,
			o.CreditPaid, creditAt(t, cust, g.branchID))
	}
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	checked(t, "GZ-S12 placed", o.ID)
	cbd := func() app.OrderDetailsInput { return moveIn(g.cbd(), "Ayala Tower", nil) }

	// 动钱 off: a key that does not say it moves no money is refused by the
	// count itself, and nothing of the change stays
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money=false WHERE id=$1`, keyID)
	noErr(t, err)
	_, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), cbd(), key)
	wantCode(t, err, "KEY_NOT_ALLOWED")
	in := cbd()
	in.NoMoney = true
	_, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), in, key)
	wantCode(t, err, "ZONE_CHANGE")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.Totals.Total != 44900 || o.AddressLine != "Salcedo Tower" || o.Changed != nil {
		t.Fatalf("refused: total %d %q changed %v", o.Totals.Total, o.AddressLine, o.Changed)
	}
	if _, all := movedToday(t, keyID); all != 0 {
		t.Fatalf("counted %d, nothing moved", all)
	}
	checked(t, "GZ-S12 动钱 off", o.ID)
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money=true WHERE id=$1`, keyID)
	noErr(t, err)

	// the quote keeps nothing and counts nothing
	qq, err := a.QuoteOrderDetails(ctx, o.ID, cbd())
	noErr(t, err)
	if m := qq.Money; m == nil || m.TotalTo != 42900 || m.CreditBack != 2000 || m.CollectTo != 0 {
		t.Fatalf("quote %+v", qq.Money)
	}
	if _, all := movedToday(t, keyID); all != 0 {
		t.Fatalf("the quote counted %d", all)
	}

	// (a) to 马卡蒂 CBD: 429.00, 20.00 back to the balance (71.00), 20.00
	// counted
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), cbd(), key)
	noErr(t, err)
	if o.Totals.Total != 42900 || o.CreditPaid != 42900 || o.Due != 0 || creditAt(t, cust, g.branchID) != 7100 {
		t.Fatalf("(a): total %d paid from the balance %d due %d, left %d; hand-worked 429.00, 429.00, 0, 71.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != -2000 {
		t.Fatalf("(a) ledger %s %d, hand-worked address −20.00", kind, delta)
	}
	if by, all := movedToday(t, keyID); all != 2000 || by["address"] != 2000 {
		t.Fatalf("(a) counted %v, hand-worked address 20.00", by)
	}
	var byType string
	noErr(t, a.DB.QueryRow(ctx, `SELECT actor_type FROM order_changes WHERE order_id=$1 ORDER BY id DESC LIMIT 1`, o.ID).Scan(&byType))
	if byType != "key" {
		t.Fatalf("(a) the change is by %q", byType)
	}
	checked(t, "GZ-S12 (a) the key moves it to the cheaper area", o.ID)
	// KF6 catches a count that is not the change's own 20.00
	_, err = a.DB.Exec(ctx, `UPDATE api_money_moves SET amount = amount + 1 WHERE key_id=$1 AND kind='address'`, keyID)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, o.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE api_money_moves SET amount = amount - 1 WHERE key_id=$1 AND kind='address'`, keyID)
	noErr(t, err)
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "KF6 1 ") {
		t.Fatalf("a change counted 20.01 gave %v, want KF6", problems)
	}

	// (b) back to 萨尔塞多村: 449.00, the balance paid 429.00 of it, 20.00
	// at the door (P4); more to pay counts 0
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), moveIn(g.salcedoAt(), "Salcedo Tower", nil), key)
	noErr(t, err)
	if o.Totals.Total != 44900 || o.CreditPaid != 42900 || o.Due != 2000 || creditAt(t, cust, g.branchID) != 7100 {
		t.Fatalf("(b): total %d paid from the balance %d due %d, left %d; hand-worked 449.00, 429.00, 20.00, 71.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	if by, all := movedToday(t, keyID); all != 2000 || by["address"] != 2000 {
		t.Fatalf("(b) counted %v, hand-worked still 20.00", by)
	}
	checked(t, "GZ-S12 (b) back to the dearer area", o.ID)

	// (c) to 马卡蒂 CBD again: 20.00 + 20.00 = 40.00 is over the 25.00 a
	// day; nothing of the change stays
	_, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), cbd(), key)
	wantCode(t, err, "API_MONEY_CAP")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	var changes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM order_changes WHERE order_id=$1`, o.ID).Scan(&changes))
	if o.Totals.Total != 44900 || o.AddressLine != "Salcedo Tower" || o.Due != 2000 || changes != 2 {
		t.Fatalf("(c) over the cap: total %d %q due %d, %d changes", o.Totals.Total, o.AddressLine, o.Due, changes)
	}
	checked(t, "GZ-S12 (c) over the cap", o.ID)

	// (d) the desk makes the same change: a person is never counted; the
	// balance had paid 429.00, nothing comes back
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), cbd(), g.staff)
	noErr(t, err)
	if o.Totals.Total != 42900 || o.CreditPaid != 42900 || o.Due != 0 || creditAt(t, cust, g.branchID) != 7100 {
		t.Fatalf("(d): total %d paid from the balance %d due %d, left %d; hand-worked 429.00, 429.00, 0, 71.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	if by, all := movedToday(t, keyID); all != 2000 || by["address"] != 2000 {
		t.Fatalf("(d) counted %v, hand-worked still 20.00", by)
	}
	// the vouchers of the order: spent 449.00, 20.00 back
	var spent, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT
			COALESCE(sum(-p.amount) FILTER (WHERE j.kind = 'spend'), 0), COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'return'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id=$1 AND w.customer_id IS NOT NULL`, o.ID).Scan(&spent, &back))
	if spent != 44900 || back != 2000 {
		t.Fatalf("vouchers: spent %d back %d, hand-worked 449.00 and 20.00", spent, back)
	}
	checked(t, "GZ-S12 (d) the desk, not counted", o.ID)
	walletClean(t)
}
