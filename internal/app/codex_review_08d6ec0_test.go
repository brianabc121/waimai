package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The existing errors codex's third review (baseline 08d6ec0) found, put
// right in batch 1: H04 + N2 (S63), H05 (B-S35), M03 (KC-S18), M02 (KC-S19).

// platformCouponOf is a platform coupon of value for service orders, given
// to a customer of the store's country.
func platformCouponOf(t *testing.T, branchID, customerID, value int64) int64 {
	t.Helper()
	ctx := context.Background()
	var batch, id int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, currency, value, threshold,
		valid_days, scope, country_code, order_kinds)
		SELECT 'platform', 'platform_free', 'manual', '平台券', currency, $2, 0, 7, 'all', country_code, '{service}'
		FROM branches WHERE id=$1 RETURNING id`, branchID, value).Scan(&batch))
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, currency, name, value,
		threshold, source, expires_at, country_code)
		SELECT id, $2, issuer, kind, currency, name, value, threshold, source, now() + interval '7 days', country_code
		FROM coupon_batches WHERE id=$1 RETURNING id`, batch, customerID).Scan(&id))
	return id
}

// S63 (H04, N2): services booked in the mall and paid with platform coupons
// go into the platform's monthly statement, the store's bill and the
// platform's coupon figures, like goods orders (docs/PRICING_CHECK.md §4,
// rule P8). Tax 12% included; the platform coupon comes off after tax.
//
//	last month  cut by Ken  450.00 − 50.00 = 400.00
//	            cut by Mia  380.00 − 30.00 = 350.00
//	            a cut by Ken booked, then cancelled: not counted (K7)
//	statement   2 orders, 50.00 + 30.00 = 80.00
//	bill        2 done, 1 cancelled; goods at full price 830.00, platform 80.00,
//	            paid 750.00, takings 750.00 + 80.00 = 830.00; all of it services
//	this month  cut by Ken 450.00 − 20.00: platform coupons spent +20.00, +1 order
//
// Before: no statement at all, and the bill had none of the three.
func TestPricingSampleS63_ServiceCouponsInStatement(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	booked := func(day int, who string) (*app.Order, int64) {
		t.Helper()
		cust, phone := customer(t)
		out, err := a.Book(ctx, s.slug, phone, uniq("bk"), app.BookingInput{Start: s.at(day, 10, 0), CustomerName: "顾客",
			Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff[who]}}})
		noErr(t, err)
		return s.order(t, out.OrderID), cust
	}
	paid := func(step string, day int, who string, coupon int64) *app.Order {
		t.Helper()
		o, cust := booked(day, who)
		var otype string
		noErr(t, a.DB.QueryRow(ctx, `SELECT order_type FROM orders WHERE id=$1`, o.ID).Scan(&otype))
		if otype != "mall" {
			t.Fatalf("%s: booked in the mall, got %s", step, otype)
		}
		cp := platformCouponOf(t, s.branchID, cust, coupon)
		noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
		o = s.order(t, o.ID)
		pv, err := a.PreviewServiceCheckout(ctx, o.ID, []int64{cp}, nil)
		noErr(t, err)
		total := pv.Totals.Total
		noErr(t, a.PayService(ctx, o.ID, app.ServicePayInput{CouponIDs: []int64{cp}, CloseInput: app.CloseInput{
			ExpectedManifest: o.ManifestVersion, AmountReceived: total, PayType: "cash", ExpectedTotal: &total}}, s.staff0()))
		checked(t, step, o.ID)
		return s.order(t, o.ID)
	}
	// the 10th of last month, the store's days, at 10:00
	at := fmt.Sprintf(`((date_trunc('month', now() AT TIME ZONE '%[1]s') - interval '1 month' + interval '9 days 10 hours')
		AT TIME ZONE '%[1]s')`, b.Timezone)
	lastMonth := func(step string, id int64, hours int) {
		t.Helper()
		shift := fmt.Sprintf(`%s + interval '%d hours'`, at, hours)
		_, err := a.DB.Exec(ctx, `UPDATE orders SET starts_at = `+shift+`, ends_at = `+shift+` + interval '45 minutes',
			created_at = LEAST(created_at, `+shift+` - interval '2 days'),
			completed_at = CASE WHEN completed_at IS NULL THEN NULL ELSE `+shift+` + interval '1 hour' END,
			paid_at = CASE WHEN paid_at IS NULL THEN NULL ELSE `+shift+` + interval '1 hour' END WHERE id=$1`, id)
		noErr(t, err)
		checked(t, step, id)
	}

	ken := paid("S63 Ken", 2, "Ken", 5000)
	mia := paid("S63 Mia", 3, "Mia", 3000)
	if ken.Totals.Subtotal != 45000 || ken.Totals.PlatformSubsidy != 5000 || ken.Totals.Total != 40000 || ken.Totals.TaxAmount != 4821 {
		t.Fatalf("S63 Ken: hand-worked 450.00 − 50.00 = 400.00, tax 48.21: %+v", ken.Totals)
	}
	if mia.Totals.Subtotal != 38000 || mia.Totals.PlatformSubsidy != 3000 || mia.Totals.Total != 35000 || mia.Totals.TaxAmount != 4071 {
		t.Fatalf("S63 Mia: hand-worked 380.00 − 30.00 = 350.00, tax 40.71: %+v", mia.Totals)
	}
	gone, _ := booked(4, "Ken")
	noErr(t, a.CancelService(ctx, gone.ID, "customer", "改天", s.staff0()))
	lastMonth("S63 Ken last month", ken.ID, 0)
	lastMonth("S63 Mia last month", mia.ID, 2)
	lastMonth("S63 cancelled last month", gone.ID, 4)

	// the statement
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	var sid int64
	var n int
	var amount int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id, orders, amount FROM platform_settlements WHERE branch_id=$1 AND currency=$3
		AND month = (date_trunc('month', now() AT TIME ZONE $2) - interval '1 month')::date`, s.branchID, b.Timezone, b.Currency).
		Scan(&sid, &n, &amount))
	if n != 2 || amount != 8000 {
		t.Fatalf("S63 statement: %d orders %d, hand-worked 2 orders 80.00", n, amount)
	}
	behind, err := a.SettlementOrders(ctx, s.branchID, sid, nil)
	noErr(t, err)
	if len(behind) != 2 || behind[0].ID != ken.ID || behind[0].PlatformFree != 5000 || behind[1].ID != mia.ID ||
		behind[1].PlatformFree != 3000 || behind[0].Kind != app.KindService {
		t.Fatalf("S63 the statement's orders: %+v", behind)
	}
	audit, err := a.SettlementAudit(ctx)
	noErr(t, err)
	for _, r := range audit {
		if r.BranchID == s.branchID {
			t.Fatalf("S63: the audit finds the statement wrong: %+v", r)
		}
	}

	// the store's bill of last month
	now := time.Now().In(s.loc)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, s.loc).AddDate(0, -1, 0)
	from, to := first.Format("2006-01-02"), first.AddDate(0, 1, -1).Format("2006-01-02")
	sum, err := a.BillSummary(ctx, s.branchID, nil, from, to)
	noErr(t, err)
	if sum.Orders != 2 || sum.Cancelled != 1 || sum.Food != 83000 || sum.PlatformDiscount != 8000 || sum.MerchantDiscount != 0 ||
		sum.Paid != 75000 || sum.Takings != 83000 {
		t.Fatalf("S63 bill: %+v", sum)
	}
	want := app.BillOrderKind{Kind: app.KindService, Orders: 2, Food: 83000, Discount: 8000, Paid: 75000, Takings: 83000}
	if len(sum.ByKind) != 1 || sum.ByKind[0] != want {
		t.Fatalf("S63 bill by kind: %+v, hand-worked %+v", sum.ByKind, want)
	}
	for _, k := range sum.Kinds {
		if k.Kind == app.CouponPlatformFree && (k.Orders != 2 || k.Amount != 8000) {
			t.Fatalf("S63 platform coupons on the bill: %+v", k)
		}
	}
	if len(sum.Settlements) != 1 || sum.Settlements[0].Amount != 8000 {
		t.Fatalf("S63 the bill's statements: %+v", sum.Settlements)
	}
	list, err := a.Bills(ctx, s.branchID, nil, from, to, "")
	noErr(t, err)
	if list.Count != 3 || list.Sum.PlatformFree != 8000 || list.Sum.Paid != 75000 || list.Sum.Takings != 83000 {
		t.Fatalf("S63 bill lines: %d, sum %+v", list.Count, list.Sum)
	}
	states := map[int64]string{}
	for _, o := range list.Orders {
		states[o.ID] = o.State
		if o.ServiceType != "visit" || o.Kind != app.KindService {
			t.Fatalf("S63 bill line %+v", o)
		}
	}
	if states[ken.ID] != "completed" || states[mia.ID] != "completed" || states[gone.ID] != "cancelled" {
		t.Fatalf("S63 bill states: %v", states)
	}
	coupon, err := a.Bills(ctx, s.branchID, nil, from, to, app.CouponPlatformFree)
	noErr(t, err)
	if coupon.Count != 2 {
		t.Fatalf("S63 bill, platform coupons only: %d", coupon.Count)
	}

	// the platform's figures of this month
	spent := func() (int64, int) {
		t.Helper()
		all, err := a.PlatformCouponSummary(ctx)
		noErr(t, err)
		for _, x := range all {
			if x.Currency == b.Currency {
				return x.MonthSpent, x.MonthOrders
			}
		}
		return 0, 0
	}
	v0, n0 := spent()
	paid("S63 this month", 5, "Ken", 2000)
	if v1, n1 := spent(); v1-v0 != 2000 || n1-n0 != 1 {
		t.Fatalf("S63 platform coupons this month: +%d, +%d orders; hand-worked +20.00, +1", v1-v0, n1-n0)
	}
}

// staffDueIn is a person's staff account in one currency.
func staffDueIn(t *testing.T, branchID, userID int64, cur string) (int64, bool) {
	t.Helper()
	var v int64
	err := testApp.DB.QueryRow(context.Background(), `SELECT balance FROM wallet_accounts WHERE kind='staff_due'
		AND branch_id=$1 AND staff_user_id=$2 AND currency=$3`, branchID, userID, cur).Scan(&v)
	if err != nil {
		return 0, false
	}
	return v, true
}

// staffBooksIn is the store's own side of the staff's books, by kind and currency.
func staffBooksIn(t *testing.T, branchID int64) map[string]int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind || ' ' || currency, balance FROM wallet_accounts
		WHERE branch_id=$1 AND customer_id IS NULL AND staff_user_id IS NULL AND kind LIKE 'store_staff_%'`, branchID)
	noErr(t, err)
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var v int64
		noErr(t, rows.Scan(&k, &v))
		if v != 0 {
			out[k] = v
		}
	}
	return out
}

// B-S35 (H05, rule W44): the store's currency does not change while money
// between it and its staff is open, and a request is paid in its own money.
//
//	阿成 claims 500.00 (PHP), approved     阿成 PHP +500.00   store_staff_cost PHP −500.00
//	小林 claims 120.00, not decided yet
//	the store moves to Bangkok             refused (STAFF_MONEY_OPEN), still PHP
//	阿成 paid 500.00 cash                  阿成 PHP 0         store_staff_cash PHP +500.00
//	moves again                            refused: 小林's claim is open
//	小林's claim refused; moves            THB
//	阿成 claims 300.00 (THB), approved,    阿成 THB +300.00, then 0
//	  paid by transfer                     store_staff_cost THB −300.00, store_staff_bank THB +300.00
//
// And if the currency changed anyway (as the old code let it): 小林 claims
// 200.00 THB, approved; the store is PHP again; paying the claim books THB
// (小林 THB +200.00 → 0), not PHP. Before: 小林 THB +200.00 and PHP −200.00.
func TestBalanceSampleStaffCurrencyHeld(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	bangkok := app.LocationInput{Lat: 13.7563, Lng: 100.5018, Address: "Bangkok",
		Region: &app.Region{CountryCode: "TH", Country: "Thailand"}}
	cur := func() string {
		b, err := a.BranchByID(ctx, f.s.branchID)
		noErr(t, err)
		return b.Currency
	}
	if cur() != "PHP" {
		t.Fatalf("the store's money: %s", cur())
	}
	c := f.claim(t, f.cheng, []app.ReceiptIn{{Amount: 50000, Day: day, Vendor: "S&R", Category: "food"}}, nil, now)
	c, err := a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	if c.Status != "approved" || c.Currency != "PHP" {
		t.Fatalf("B-S35 the claim: %+v", c)
	}
	if d, _ := staffDueIn(t, f.s.branchID, f.chengID, "PHP"); d != 50000 {
		t.Fatalf("B-S35 阿成 %d, hand-worked +500.00", d)
	}
	lin := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 12000, Day: day, Vendor: "Ace", Category: "supplies"}}, nil, now)

	_, err = a.SaveLocation(ctx, f.s.branchID, bangkok)
	wantCode(t, err, "STAFF_MONEY_OPEN")
	if cur() != "PHP" {
		t.Fatalf("B-S35 refused, yet the money is %s", cur())
	}
	staffChecked(t, "B-S35 refused")

	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c.ID, Amount: 50000, Way: "cash"}, "bs35-1", now)
	if d, _ := staffDueIn(t, f.s.branchID, f.chengID, "PHP"); d != 0 {
		t.Fatalf("B-S35 阿成 after the pay: %d", d)
	}
	_, err = a.SaveLocation(ctx, f.s.branchID, bangkok)
	wantCode(t, err, "STAFF_MONEY_OPEN")
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, lin.ID, "reject", "收据看不清", now)
	noErr(t, err)
	_, err = a.SaveLocation(ctx, f.s.branchID, bangkok)
	noErr(t, err)
	if cur() != "THB" {
		t.Fatalf("B-S35 moved: %s", cur())
	}
	staffChecked(t, "B-S35 moved")

	c2 := f.claim(t, f.cheng, []app.ReceiptIn{{Amount: 30000, Day: day, Vendor: "Big C", Category: "food"}}, nil, now)
	c2, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c2.ID, "approve", "", now)
	noErr(t, err)
	if c2.Currency != "THB" {
		t.Fatalf("B-S35 the second claim: %+v", c2)
	}
	if d, _ := staffDueIn(t, f.s.branchID, f.chengID, "THB"); d != 30000 {
		t.Fatalf("B-S35 阿成 THB %d, hand-worked +300.00", d)
	}
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c2.ID, Amount: 30000, Way: "bank", Ref: "PromptPay"}, "bs35-2", now)
	if d, _ := staffDueIn(t, f.s.branchID, f.chengID, "THB"); d != 0 {
		t.Fatalf("B-S35 阿成 THB after the pay: %d", d)
	}
	wantBooks(t, "B-S35", staffBooksIn(t, f.s.branchID), map[string]int64{
		"store_staff_cost PHP": -50000, "store_staff_cash PHP": 50000, "store_staff_cost THB": -30000, "store_staff_bank THB": 30000})
	staffChecked(t, "B-S35 paid")

	// the old code's way: the money changed under an approved claim
	c3 := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 20000, Day: day, Vendor: "7-Eleven", Category: "supplies"}}, nil, now)
	c3, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c3.ID, "approve", "", now)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='PHP' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	r, err := a.RequestOf(ctx, f.mgr, c3.ID, "", now)
	noErr(t, err)
	if r.Money == nil || r.Money.Currency != "THB" || r.Money.ToPay != 20000 {
		t.Fatalf("B-S35 the claim to pay: %+v", r.Money)
	}
	m := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c3.ID, Amount: 20000, Way: "cash"}, "bs35-3", now)
	if m.Currency != "THB" {
		t.Fatalf("B-S35 paid in %s, the claim is THB", m.Currency)
	}
	if d, _ := staffDueIn(t, f.s.branchID, f.linID, "THB"); d != 0 {
		t.Fatalf("B-S35 小林 THB %d", d)
	}
	if d, ok := staffDueIn(t, f.s.branchID, f.linID, "PHP"); ok && d != 0 {
		t.Fatalf("B-S35 小林 PHP %d: the payment went into the other money", d)
	}
	r, err = a.RequestOf(ctx, f.mgr, c3.ID, "", now)
	noErr(t, err)
	if r.Money.Paid != 20000 || r.Money.ToPay != 0 {
		t.Fatalf("B-S35 the claim paid: %+v", r.Money)
	}
	staffChecked(t, "B-S35 paid in its own money")
	walletClean(t)
}

// W44: a payment booked in another money than its request's, or a person
// owed money in two currencies at one store, is caught by the hourly check.
func TestStaffMoneyCheckCatchesCurrency(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	c := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 10000, Day: f.day(0), Vendor: "店", Category: "food"}}, nil, now)
	_, err := a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	m := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c.ID, Amount: 10000, Way: "cash"}, "w44-1", now)
	walletClean(t)
	expect := func(step string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), "W44 ") {
			t.Fatalf("%s: want W44 in %v", step, bad)
		}
	}
	tamper(t, `UPDATE staff_money_moves SET currency = 'THB' WHERE id=$1`, m.ID)
	expect("a payment in another money")
	tamper(t, `UPDATE staff_money_moves SET currency = 'PHP' WHERE id=$1`, m.ID)
	tamper(t, `INSERT INTO wallet_accounts (kind, branch_id, staff_user_id, currency, balance)
		SELECT kind, branch_id, staff_user_id, 'THB', 1 FROM wallet_accounts
		WHERE kind = 'staff_due' AND branch_id = $1 AND staff_user_id = $2 AND currency = 'PHP'`, f.s.branchID, f.linID)
	tamper(t, `UPDATE wallet_accounts SET balance = 1 WHERE kind = 'staff_due' AND branch_id = $1 AND staff_user_id = $2 AND currency = 'PHP'`,
		f.s.branchID, f.linID)
	expect("owed in two moneys")
	tamper(t, `DELETE FROM wallet_accounts WHERE kind = 'staff_due' AND branch_id = $1 AND staff_user_id = $2 AND currency = 'THB'`,
		f.s.branchID, f.linID)
	tamper(t, `UPDATE wallet_accounts SET balance = 0 WHERE kind = 'staff_due' AND branch_id = $1 AND staff_user_id = $2 AND currency = 'PHP'`,
		f.s.branchID, f.linID)
	walletClean(t)
}

// KC-S18 (M03, rule KC6): goods sold at the counter on a service order that
// is then cancelled go back on the shelf at what they were taken out at.
//
//	shampoo stock item: 10 bottles for 1,200.00 (120.00 each); a bottle sold is 1
//	booked, arrived, 2 shampoos added  sale −2, −240.00   book 8, 960.00
//	the store cancels                  back +2, +240.00   book 10, 1,200.00; the order nets 0
//
// Before: the 2 stayed out and KC6 failed.
func TestStockSampleKCS18_ServiceCancelGivesBack(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, sys)
	noErr(t, err)
	on := true
	bottle, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "洗发水", Unit: "pc", Stop: &on}, sys)
	noErr(t, err)
	amt := int64(120000)
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: bottle, UnitQty: 10 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.shampoo, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: bottle, Qty: 1 * milli}}}, sys))
	book := func() (int64, int64) {
		t.Helper()
		var q, v int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT qty, amount FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
			s.branchID, bottle).Scan(&q, &v))
		return q, v
	}
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 11, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	noErr(t, a.AddToService(ctx, o.ID, app.ServiceAddInput{Goods: []app.QuoteLineInput{{ItemID: s.shampoo, Qty: 2}},
		ExpectedVersion: o.Version}, s.staff0()))
	checked(t, "KC-S18 shampoo added", o.ID)
	if q, v := book(); q != 8*milli || v != 96000 {
		t.Fatalf("KC-S18 after the sale: %d / %d, hand-worked 8 bottles 960.00", q, v)
	}
	noErr(t, a.CancelService(ctx, o.ID, "store", "顾客临时有事", s.staff0()))
	checked(t, "KC-S18 cancelled", o.ID)
	if q, v := book(); q != 10*milli || v != 120000 {
		t.Fatalf("KC-S18 after the cancelling: %d / %d, hand-worked 10 bottles 1,200.00", q, v)
	}
	var sale, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount) FILTER (WHERE kind='sale'), 0),
		COALESCE(sum(amount) FILTER (WHERE kind='sale_back'), 0) FROM stock_moves WHERE order_id=$1`, o.ID).Scan(&sale, &back))
	if sale != -24000 || back != 24000 {
		t.Fatalf("KC-S18 moves: sale %d, back %d; hand-worked −240.00, +240.00", sale, back)
	}
	bad, err := a.CheckStock(ctx, s.branchID)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("KC-S18 the stock check: %v", bad)
	}
}

// KC-S19 (M02, rules KC8, D16): a gift the cups cannot cover besides the
// teas bought is not given; the order goes on. Tea 69.00, water 30.00; buy
// a tea, get a water; each takes one cup, cups stop selling when they run
// out (S20's store: service 5%, packaging 10.00, tax 12% on top).
//
//	2 cups (2.80 each)     2 teas: the teas take both, no water given
//	                       138.00 + 6.90 + 10.00 + 18.59 = 173.49 (S20); cups 0
//	4 cups in (11.20)      1 tea: 1 + 1 ≤ 4, the water is given (quote A)
//	                       3 teas: 3 + 3 > 4, no water; 207.00 + 10.35 + 10.00
//	                       + 227.35 × 12% = 27.28: 254.63; 1 cup left
//	quote A placed         the gift changed: confirm again; 1 tea, no water:
//	                       69.00 + 3.45 + 10.00 + 9.89 = 92.34; cups 0
//
// Before: the 2 teas failed with ITEM_UNAVAILABLE. And when the books run
// short between the quote and the stock being taken (the moment the books
// are locked), the gift line goes then.
func TestStockSampleKCS19_GiftSharesTheCup(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.setStop(t, "cupM", "pack", "pc", true)
	s.gift(t, s.tea, s.water, 1, "")
	cup := []app.RecipeRow{{StockItemID: s.ids["cupM"], Qty: 1 * milli}}
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.tea, app.ItemStockInput{Mode: "recipe", Lines: cup}, sys))
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "recipe", Lines: cup}, sys))
	s.receive(t, "cupM", 2, 560)

	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	if len(q.Lines) != 1 || q.Totals.Total != 17349 {
		t.Fatalf("KC-S19 2 teas, 2 cups: %+v %+v", q.Lines, q.Totals)
	}
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	if len(o.Items) != 1 || o.Totals.Total != 17349 {
		t.Fatalf("KC-S19 placed: %+v %+v", o.Items, o.Totals)
	}
	checked(t, "KC-S19 no water", o.ID)
	if n, v := s.level(t, "cupM"); n != 0 || v != 0 {
		t.Fatalf("KC-S19 cups %d / %d", n, v)
	}

	s.receive(t, "cupM", 4, 1120)
	qa := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	if len(qa.Lines) != 2 || !qa.Lines[1].Gift || qa.Lines[1].Qty != 1 {
		t.Fatalf("KC-S19 quote A: %+v", qa.Lines)
	}
	ob := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 3}})
	if len(ob.Items) != 1 || ob.Totals.Total != 25463 {
		t.Fatalf("KC-S19 3 teas: %+v %+v; hand-worked 254.63", ob.Items, ob.Totals)
	}
	checked(t, "KC-S19 3 teas", ob.ID)
	_, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: qa.ID, CustomerName: "Ann"})
	wantCode(t, err, "QUOTE_CHANGED")
	oa := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	if len(oa.Items) != 1 || oa.Totals.Total != 9234 {
		t.Fatalf("KC-S19 A again: %+v %+v; hand-worked 92.34", oa.Items, oa.Totals)
	}
	checked(t, "KC-S19 A", oa.ID)
	if n, _ := s.level(t, "cupM"); n != 0 {
		t.Fatalf("KC-S19 cups at the end: %d", n)
	}

	// short when the books are locked: the gift line goes, the tea is sold
	s2 := stocked(t)
	s2.gift(t, s2.tea, s2.water, 1, "")
	race := s2.place(t, "pickup", []app.QuoteLineInput{{ItemID: s2.tea, Qty: 1}})
	if len(race.Items) != 2 {
		t.Fatalf("KC-S19 nothing stocked yet, the water is given: %+v", race.Items)
	}
	s2.setStop(t, "cupM", "pack", "pc", true)
	cup2 := []app.RecipeRow{{StockItemID: s2.ids["cupM"], Qty: 1 * milli}}
	noErr(t, a.SaveItemStock(ctx, s2.branchID, s2.tea, app.ItemStockInput{Mode: "recipe", Lines: cup2}, sys))
	noErr(t, a.SaveItemStock(ctx, s2.branchID, s2.water, app.ItemStockInput{Mode: "recipe", Lines: cup2}, sys))
	s2.receive(t, "cupM", 1, 280)
	var batch int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM order_batches WHERE order_id=$1 AND seq=1`, race.ID).Scan(&batch))
	noErr(t, a.StockSellBatch(ctx, batch))
	after, err := a.GetOrder(ctx, race.ID)
	noErr(t, err)
	if len(after.Items) != 1 || after.Items[0].ItemID != s2.tea || after.Totals != race.Totals {
		t.Fatalf("KC-S19 locked short: %+v %+v", after.Items, after.Totals)
	}
	checked(t, "KC-S19 locked short", race.ID)
	if n, v := s2.level(t, "cupM"); n != 0 || v != 0 {
		t.Fatalf("KC-S19 the one cup went to the tea: %d / %d", n, v)
	}
	s.clean(t, "KC-S19")
	s2.clean(t, "KC-S19 locked short")
}
