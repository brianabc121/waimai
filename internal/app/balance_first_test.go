package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 付款时优先用余额第一批（docs/BALANCE_FIRST_DESIGN.md §4.3、§4.4、§8；
// docs/BALANCE_CHECK.md B-S65、B-S67、B-S68, rules W57, W58). Every number
// here was worked out by hand in BALANCE_CHECK.md §4; never copy one from
// the program's output.

// tierStore is a stored store (plainStore: an order costs its goods) whose
// one campaign is pay `pay`, get `bonus` free; its tier is s.big.
func tierStore(t *testing.T, pay, bonus int64) *storedStore {
	t.Helper()
	s := &storedStore{store: newStore(t, false)}
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, s.branchID)
	noErr(t, err)
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	s.owner = ownerOf(t, s.branchID)
	noErr(t, a.AcceptStoredTerms(ctx, s.branchID, s.owner))
	s.campaign, err = a.SaveStoredCampaign(ctx, s.branchID, 0, app.StoredCampaignInput{Name: "充值送",
		Tiers: []app.StoredTierInput{{Pay: pay, Bonus: bonus}}}, s.owner)
	noErr(t, err)
	ov, err := a.StoredOverview(ctx, s.branchID)
	noErr(t, err)
	s.big = ov.Campaigns[0].Tiers[0].ID
	plainStore(t, s.store)
	return s
}

// goods adds an item at a price to the store's menu, sold every way.
func (s *store) goods(t *testing.T, name string, price int64) int64 {
	t.Helper()
	ctx := context.Background()
	cat, err := testApp.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: uniq("c")})
	noErr(t, err)
	id, err := testApp.SaveItem(ctx, s.branchID, 0, app.ItemInput{Name: name, Price: price, CategoryID: cat, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)
	return id
}

// holdsStored fails unless the customer holds exactly this stored value
// (and no refund balance) at the store.
func holdsStored(t *testing.T, step string, cust, branchID, principal, bonus int64) {
	t.Helper()
	if b := storedAt(t, cust, branchID); b.Principal != principal || b.Bonus != bonus || b.Credit != 0 {
		t.Fatalf("%s: the customer holds %+v, hand-worked principal %d bonus %d", step, b, principal, bonus)
	}
}

// paidFrom fails unless the order paid this from balances: in all, of it
// stored principal and bonus.
func paidFrom(t *testing.T, step string, o *app.Order, total, credit, principal, bonus int64) {
	t.Helper()
	if o.Totals.Total != total || o.CreditPaid != credit || o.StoredPrincipalPaid != principal || o.StoredBonusPaid != bonus {
		t.Fatalf("%s: total %d, balance paid %d = %d + %d; hand-worked %d, %d = %d + %d", step, o.Totals.Total,
			o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, total, credit, principal, bonus)
	}
	checked(t, step, o.ID)
}

// journals is how many balance journals an order has.
func journals(t *testing.T, orderID int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM wallet_journals WHERE order_id=$1`, orderID).Scan(&n))
	return n
}

// B-S65, B-S68 (first): the guest at table 08 pays from their balance twice
// on their phone, the cashier rounds off 4.00 at checkout and the balance
// gets it back; another guest's balance cannot pay the same bill.
//
//	stored 1,000.00 + bonus 200.00
//	round 1 456.00: bonus ⌊45600 × 20000 ÷ 120000⌋ = 76.00, principal 380.00 → left 620.00 / 124.00
//	round 2 123.00: bonus ⌊12300 × 12400 ÷ 74400⌋ = 20.50, principal 102.50 → left 517.50 / 103.50
//	the order: 579.00 = principal 482.50 + bonus 96.50
//	round off 4.00 → 575.00: back principal ⌊400 × 48250 ÷ 57900⌋ = 3.33, bonus 0.67
//	the order: 575.00 = 479.17 + 95.83; the customer 520.83 / 104.17
func TestBalanceSampleTablePaysTwice(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	chicken, rice, bento, mango := s.goods(t, "盐酥鸡", 20400), s.goods(t, "白饭", 2400), s.goods(t, "卤肉饭", 15900),
		s.goods(t, "芒果冰沙", 9900)
	lemon := s.goods(t, "冰柠檬茶", 6900)
	cust, _ := customer(t)
	s.topupByCode(t, cust, s.big)
	holdsStored(t, "topped up", cust, s.branchID, 100000, 20000)

	tableID, code := s.table(t, "08")
	bill, err := a.OpenTable(ctx, tableID, 2, nil, s.staff)
	noErr(t, err)
	token, err := a.ExchangeTableCode(ctx, code)
	noErr(t, err)
	acc, err := a.AccessByToken(ctx, token)
	noErr(t, err)
	sid := acc.SessionID

	// round 1 from the signed-in phone: nothing is taken as it goes to the kitchen
	in := batch(app.QuoteLineInput{ItemID: chicken, Qty: 1}, app.QuoteLineInput{ItemID: bento, Qty: 1},
		app.QuoteLineInput{ItemID: lemon, Qty: 1}, app.QuoteLineInput{ItemID: rice, Qty: 1})
	in.Customer = cust
	bill, err = a.AddBatch(ctx, sid, "qr", uniq("k"), in, app.Actor{Type: "guest"})
	noErr(t, err)
	paidFrom(t, "round 1 sent", bill.Order, 45600, 0, 0, 0)
	tc, err := a.TableCredit(ctx, sid, cust)
	noErr(t, err)
	if !tc.SignedIn || tc.Balance != 120000 || tc.Bonus != 20000 || tc.Due != 45600 || tc.Paid != 0 || tc.Mine || tc.Other != "" {
		t.Fatalf("the phone sees %+v, hand-worked 1,200.00 (200.00 bonus), 456.00 to pay", tc)
	}
	if none, err := a.TableCredit(ctx, sid, 0); err != nil || none.SignedIn || none.Balance != 0 {
		t.Fatalf("a phone not signed in sees %+v %v", none, err)
	}

	// 用余额买单 456.00; the same tap again takes nothing more
	key := uniq("k")
	bill, err = a.PayTableFromCredit(ctx, sid, cust, 45600, key)
	noErr(t, err)
	paidFrom(t, "B-S65 round 1 paid", bill.Order, 45600, 45600, 38000, 7600)
	holdsStored(t, "B-S65 round 1 paid", cust, s.branchID, 62000, 12400)
	bill, err = a.PayTableFromCredit(ctx, sid, cust, 45600, key)
	noErr(t, err)
	paidFrom(t, "the same tap again", bill.Order, 45600, 45600, 38000, 7600)
	_, err = a.PayTableFromCredit(ctx, sid, cust, 0, uniq("k"))
	wantCode(t, err, "CREDIT_NONE")

	// round 2, 123.00: the amount the phone saw has to be the one taken
	in = batch(app.QuoteLineInput{ItemID: mango, Qty: 1}, app.QuoteLineInput{ItemID: rice, Qty: 1})
	in.Customer = cust
	_, err = a.AddBatch(ctx, sid, "qr", uniq("k"), in, app.Actor{Type: "guest"})
	noErr(t, err)
	n := journals(t, bill.Order.ID)
	_, err = a.PayTableFromCredit(ctx, sid, cust, 12000, uniq("k"))
	wantCode(t, err, "CREDIT_CHANGED")
	if journals(t, bill.Order.ID) != n {
		t.Fatal("a changed amount took something")
	}
	bill, err = a.PayTableFromCredit(ctx, sid, cust, 12300, uniq("k"))
	noErr(t, err)
	paidFrom(t, "B-S65 round 2 paid", bill.Order, 57900, 57900, 48250, 9650)
	holdsStored(t, "B-S65 round 2 paid", cust, s.branchID, 51750, 10350)
	tc, err = a.TableCredit(ctx, sid, cust)
	noErr(t, err)
	if !tc.Mine || tc.Paid != 57900 || tc.Due != 0 || tc.Balance != 62100 {
		t.Fatalf("after round 2 the phone sees %+v", tc)
	}

	// B-S68: another guest at the table, with a balance of their own
	cust2, phone2 := customer(t)
	s.topupByCode(t, cust2, s.first)
	tc, err = a.TableCredit(ctx, sid, cust2)
	noErr(t, err)
	if tc.Mine || !strings.Contains(tc.Other, "•") || strings.Contains(tc.Other, phone2) || tc.Balance != 33000 {
		t.Fatalf("the second phone sees %+v", tc)
	}
	n = journals(t, bill.Order.ID)
	_, err = a.PayTableFromCredit(ctx, sid, cust2, 0, uniq("k"))
	wantCode(t, err, "CREDIT_OTHER_CUSTOMER")
	if journals(t, bill.Order.ID) != n {
		t.Fatal("B-S68: the refused payment took something")
	}
	holdsStored(t, "B-S68 the second guest", cust2, s.branchID, 30000, 3000)

	// the cashier rounds 579.00 off to 575.00: 4.00 goes back to the balance
	total := int64(57500)
	bill, err = a.CloseTable(ctx, sid, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, ExpectedTotal: &total,
		Adjust: &app.Adjust{Mode: "round", Amount: 400, Reason: "抹零"}}, s.staff)
	noErr(t, err)
	if bill.Status != "closed" || bill.Order.PaymentStatus != "paid" || bill.Order.PayType != "credit" {
		t.Fatalf("closed: %s %s %q", bill.Status, bill.Order.PaymentStatus, bill.Order.PayType)
	}
	paidFrom(t, "B-S65 closed", bill.Order, 57500, 57500, 47917, 9583)
	holdsStored(t, "B-S65 closed", cust, s.branchID, 52083, 10417)
	_, err = a.PayTableFromCredit(ctx, sid, cust, 0, uniq("k"))
	wantCode(t, err, "TABLE_SESSION_CLOSED")
	walletClean(t)
}

// B-S67: the customer pays their order at checkout from their balance, adds
// a drink before picking it up, and the store takes the add-on: the balance
// pays it too. The store then cannot make the drink: it goes back.
//
//	stored 500.00 + bonus 50.00; order 260.00:
//	  bonus ⌊26000 × 5000 ÷ 55000⌋ = 23.63, principal 236.37 → left 263.63 / 26.37
//	add-on 85.00: bonus ⌊8500 × 2637 ÷ 29000⌋ = 7.72, principal 77.28 → left 186.35 / 18.65
//	the order: 345.00 = principal 313.65 + bonus 31.35
//	the drink voided, 85.00 back: principal ⌊8500 × 31365 ÷ 34500⌋ = 77.27, bonus 7.73
//	the order: 260.00 = 236.38 + 23.62; the customer 263.62 / 26.38
func TestBalanceSampleAddonFromBalance(t *testing.T) {
	s := tierStore(t, 50000, 5000)
	ctx, a := context.Background(), testApp
	bento, milkTea := s.goods(t, "便当", 26000), s.goods(t, "奶茶", 8500)
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	holdsStored(t, "topped up", cust, s.branchID, 50000, 5000)

	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: bento, Qty: 1}}}, phone)
	noErr(t, err)
	if q.StoreCredit != 55000 || q.StoreCreditBonus != 5000 || q.Credit != 26000 {
		t.Fatalf("checkout shows %d (%d bonus), pays %d; hand-worked 550.00 (50.00), 260.00", q.StoreCredit, q.StoreCreditBonus, q.Credit)
	}
	want := int64(26000)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		UseCredit: true, CreditExpected: &want})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	paidFrom(t, "B-S67 placed", o, 26000, 26000, 23637, 2363)
	holdsStored(t, "B-S67 placed", cust, s.branchID, 26363, 2637)
	o, err = a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)

	// the add-on page: only the customer who placed the order sees a balance
	tea := []app.QuoteLineInput{{ItemID: milkTea, Qty: 1}}
	aq, err := a.CustomerAddonQuote(ctx, p.AccessToken, app.AddonInput{Items: tea, Customer: cust})
	noErr(t, err)
	if aq.Extra != 8500 || aq.StoreCredit != 29000 || aq.StoreCreditBonus != 2637 || aq.Credit != 8500 {
		t.Fatalf("the add-on shows extra %d, balance %d (%d bonus), pays %d; hand-worked 85.00, 290.00 (26.37), 85.00",
			aq.Extra, aq.StoreCredit, aq.StoreCreditBonus, aq.Credit)
	}
	other, _ := customer(t)
	if aq, err := a.CustomerAddonQuote(ctx, p.AccessToken, app.AddonInput{Items: tea, Customer: other}); err != nil || aq.StoreCredit != 0 || aq.Credit != 0 {
		t.Fatalf("someone else sees %+v %v", aq, err)
	}
	wrong := int64(8000)
	_, err = a.CustomerAddon(ctx, p.AccessToken, uniq("k"), app.AddonInput{Items: tea, Customer: cust, UseCredit: true, CreditExpected: &wrong})
	wantCode(t, err, "CREDIT_CHANGED")
	_, err = a.CustomerAddon(ctx, p.AccessToken, uniq("k"), app.AddonInput{Items: tea, UseCredit: true, CreditExpected: &want})
	wantCode(t, err, "PHONE_NOT_VERIFIED")

	// the order was accepted: the add-on waits for the store, nothing is taken yet
	extra := int64(8500)
	o, err = a.CustomerAddon(ctx, p.AccessToken, uniq("k"), app.AddonInput{Items: tea, Customer: cust, UseCredit: true, CreditExpected: &extra})
	noErr(t, err)
	paidFrom(t, "B-S67 add-on waiting", o, 26000, 26000, 23637, 2363)
	o, err = a.AcceptAddon(ctx, o.ID, 2, s.staff)
	noErr(t, err)
	paidFrom(t, "B-S67 add-on taken", o, 34500, 34500, 31365, 3135)
	holdsStored(t, "B-S67 add-on taken", cust, s.branchID, 18635, 1865)
	if o.Due != 0 {
		t.Fatalf("still to pay %d, hand-worked 0", o.Due)
	}

	// the store cannot make the drink: what the balance paid for it goes back
	r, err := a.VoidLine(ctx, itemByName(o, "奶茶").ID, app.VoidInput{ReasonKind: "store", Reason: "做不了"}, s.staff, true)
	noErr(t, err)
	paidFrom(t, "B-S67 drink voided", r.Order, 26000, 26000, 23638, 2362)
	holdsStored(t, "B-S67 drink voided", cust, s.branchID, 26362, 2638)
	walletClean(t)
}

// An add-on to an order the store has not accepted yet joins it at once,
// and the balance pays it at once (§4.3); a staff add-on never uses it.
func TestBalanceFirstAddonAtOnce(t *testing.T) {
	s := tierStore(t, 50000, 5000)
	ctx, a := context.Background(), testApp
	bento, milkTea := s.goods(t, "便当", 26000), s.goods(t, "奶茶", 8500)
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: bento, Qty: 1}}}, phone)
	noErr(t, err)
	// the customer paid nothing from the balance at checkout: the add-on pays only its own part
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	extra := int64(8500)
	o, err := a.CustomerAddon(ctx, p.AccessToken, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{{ItemID: milkTea, Qty: 1}},
		Customer: cust, UseCredit: true, CreditExpected: &extra})
	noErr(t, err)
	// 85.00 of stored 500.00 + 50.00: bonus ⌊8500 × 5000 ÷ 55000⌋ = 7.72, principal 77.28
	paidFrom(t, "add-on at once", o, 34500, 8500, 7728, 772)
	if o.Due != 26000 {
		t.Fatalf("still to pay %d, hand-worked 260.00", o.Due)
	}
	r, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: milkTea, Qty: 1}}}, s.staff)
	noErr(t, err)
	paidFrom(t, "staff add-on", r.Order, 43000, 8500, 7728, 772)
	walletClean(t)
}

// The store uses a balance on the customer's texted code: the code shows the
// bonus part, an order can be paid from the same balance more than once
// (Q5), and the customer hears of each (Q11).
func TestBalanceFirstStaffSpendTellsCustomer(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.first) // 300.00 + 30.00
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
		Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.chicken, Qty: 3, OptionIDs: []int64{s.spiceMild}}}})
	noErr(t, err)
	o := out.Order
	spend := func(step string, holds, bonus int64) {
		t.Helper()
		// a store texts a number one code a minute
		_, err := a.DB.Exec(ctx, `UPDATE wallet_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone)
		noErr(t, err)
		sp, err := a.RequestCreditCode(ctx, o.ID, "", "spend", s.staff)
		noErr(t, err)
		if sp.Balance != holds || sp.Bonus != bonus || sp.Chain != nil {
			t.Fatalf("%s: the code shows %d (%d bonus) %v, hand-worked %d (%d)", step, sp.Balance, sp.Bonus, sp.Chain, holds, bonus)
		}
		o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff)
		noErr(t, err)
	}
	// 3 × 169.00 = 507.00: the first code pays 330.00 (bonus 30.00), the
	// rest 177.00 after a top-up of 1,000.00 + 200.00:
	// bonus ⌊17700 × 20000 ÷ 120000⌋ = 29.50, principal 147.50
	spend("first code", 33000, 3000)
	paidFrom(t, "first code", o, 50700, 33000, 30000, 3000)
	s.topupByCode(t, cust, s.big)
	spend("second code", 120000, 20000)
	paidFrom(t, "second code", o, 50700, 50700, 44750, 5950)
	holdsStored(t, "second code", cust, s.branchID, 85250, 17050)
	msgs, _, err := a.MyMessages(ctx, cust, 0)
	noErr(t, err)
	var spent []app.Message
	for _, m := range msgs {
		if m.Key == "store_credit_spent" {
			spent = append(spent, m)
		}
	}
	if len(spent) != 2 || spent[0].Args["amount"] != "₱177" || spent[0].Args["left"] != "₱1023" || spent[1].Args["amount"] != "₱330" ||
		spent[0].Link != "/me/support/chat" {
		t.Fatalf("the customer was told %+v", spent)
	}
	walletClean(t)
}

// W57, W58 catch a bill paid from the wrong balance.
func TestBalanceFirstChecksCatchTampering(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	other, _ := customer(t)
	s.topupByCode(t, cust, s.big)
	tableID, _ := s.table(t, "09")
	bill, err := a.OpenTable(ctx, tableID, 2, nil, s.staff)
	noErr(t, err)
	in := batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1})
	in.Customer = cust
	_, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"), in, app.Actor{Type: "guest"})
	noErr(t, err)
	_, err = a.PayTableFromCredit(ctx, bill.SessionID, cust, 6900, uniq("k"))
	noErr(t, err)
	id := bill.Order.ID
	checked(t, "paid", id)
	expect := func(step, code string) {
		t.Helper()
		bad, err := a.CheckOrderMoney(ctx, id)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), code+" ") {
			t.Fatalf("%s: want %s in %v", step, code, bad)
		}
	}
	tamper(t, `UPDATE orders SET credit_customer_id=$2 WHERE id=$1`, id, other)
	expect("another payer named", "W58")
	tamper(t, `UPDATE orders SET credit_customer_id=$2 WHERE id=$1`, id, cust)
	tamper(t, `DELETE FROM table_guests WHERE session_id=$1`, bill.SessionID)
	expect("no guest of the table", "W57")
	tamper(t, `INSERT INTO table_guests (session_id, customer_id, first_at) VALUES ($1, $2, now() - interval '1 day')`, bill.SessionID, cust)
	tamper(t, `UPDATE wallet_journals SET actor_id=$2 WHERE order_id=$1`, id, other)
	expect("someone else's own payment", "W57")
	tamper(t, `UPDATE wallet_journals SET actor_id=$2 WHERE order_id=$1`, id, cust)
	checked(t, "put back", id)
	walletClean(t)
}
