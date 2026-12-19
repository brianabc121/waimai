package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// The delivery platforms' pushed orders (docs/OPEN_API_DESIGN.md §7, rules
// KF1–KF5, samples KF-S1–KF-S3 of §13.3, PRICING_CHECK.md §3 rows 62–66):
// a partner signs in, the owner hands it a binding code, and its orders are
// priced at the platform's prices with every step checked.

type pushFixture struct {
	s       *store
	grab    int64
	partner *app.OpenPartner
	shop    string
}

// newPushStore is a store selling on Grab (30%, prices × 1.2) through a
// partner it connected with a binding code; the chicken is A12 and the
// water D03, as the platform's catalog would have them.
func newPushStore(t *testing.T, accept string) *pushFixture {
	t.Helper()
	return pushOn(t, newStore(t, false), accept) // tax on top at the store; platform orders include it all the same
}

// pushOn connects a store made already (stocked, say) the same way.
func pushOn(t *testing.T, s *store, accept string) *pushFixture {
	t.Helper()
	ctx, a := context.Background(), testApp
	grab := grabFor(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET code = CASE id WHEN $1 THEN 'A12' WHEN $2 THEN 'D03' END WHERE id IN ($1, $2)`,
		s.chicken, s.water)
	noErr(t, err)
	p, secret, err := a.AdminCreatePartner(ctx, app.AdminActor{ID: 1}, app.OpenPartnerInput{Name: uniq("聚合"), PlatformIDs: []int64{grab},
		AcceptMode: accept})
	noErr(t, err)
	if !strings.HasPrefix(p.ClientID, "hp_cli_") || !strings.HasPrefix(secret, "hp_sec_") || !strings.HasSuffix(p.SecretHint, secret[len(secret)-4:]) {
		t.Fatalf("client %q secret %q hint %q", p.ClientID, secret, p.SecretHint)
	}
	tok, _, err := a.PartnerSignIn(ctx, p.ClientID, secret, "203.0.113.5")
	noErr(t, err)
	if tok.ExpiresIn != 3600 || !strings.HasPrefix(tok.AccessToken, "hp_tok_") {
		t.Fatalf("token %+v", tok)
	}
	p, err = a.PartnerByToken(ctx, tok.AccessToken)
	noErr(t, err)
	_, _, err = a.PartnerSignIn(ctx, p.ClientID, secret+"x", "203.0.113.5")
	wantCode(t, err, "CLIENT_INVALID")

	// the owner, signed in with two-step sign-in, makes a code for Grab
	u := ownerUser(t, s.ownerName)
	_, err = a.NewBindingCode(ctx, u, s.branchID, 0, grab, "password1")
	wantCode(t, err, "TWO_STEP_REQUIRED")
	u.TwoStep = true
	_, err = a.NewBindingCode(ctx, u, s.branchID, 0, grab, "wrong-password")
	if err == nil {
		t.Fatal("a code with a wrong password")
	}
	code, err := a.NewBindingCode(ctx, u, s.branchID, 0, grab, "password1")
	noErr(t, err)
	if len(code.Code) != 9 || code.Code[4] != '-' {
		t.Fatalf("code %q", code.Code)
	}
	shop := uniq("GF-")
	got, err := a.BindShop(ctx, p, strings.ToLower(strings.ReplaceAll(code.Code, "-", " ")), shop)
	noErr(t, err)
	if got.ShopRef != shop || got.Platform != "Grab" || got.Currency != "PHP" {
		t.Fatalf("bound %+v", got)
	}
	// once only
	_, err = a.BindShop(ctx, p, code.Code, uniq("GF-"))
	wantCode(t, err, "BINDING_CODE_INVALID")
	return &pushFixture{s: s, grab: grab, partner: p, shop: shop}
}

// orderNoOf is an order's number (订单编号), as the partners hear it.
func orderNoOf(t *testing.T, id int64) string {
	t.Helper()
	var no string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT order_no FROM orders WHERE id=$1`, id).Scan(&no))
	return no
}

// pushedOrder is our id of the order a partner was answered with: the
// answer's order_id is the order's number (订单编号), never our id
// (docs/ORDER_NO_DESIGN.md §6.4).
func pushedOrder(t *testing.T, no string) int64 {
	t.Helper()
	if !orderno.Valid(no) {
		t.Fatalf("the partner's order_id %q is not an order number", no)
	}
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM orders WHERE order_no=$1`, no).Scan(&id))
	return id
}

// kfs1 is sample KF-S1's push: chicken 205.00 × 2 (ours is 203.00), water
// 36.00, the store's 50.00, Grab's 20.00, the customer paid 376.00.
func (f *pushFixture) kfs1(no string, paid int64) app.PushInput {
	return app.PushInput{PlatformOrderNo: no, Platform: "grab", ShopRef: f.shop, Currency: "PHP",
		Customer: app.PushCustomer{Name: "J*** D.", Phone: "+63 917 *** 4567 ext 12"},
		Items: []app.PushLine{{Ref: "g-778", Code: "A12", Name: "辣子鸡", Qty: 2, UnitPrice: i64p(20500),
			Options: []app.PushOption{{Code: "S2", Name: "大份", Qty: 1}}, Note: "少辣"},
			{Ref: "g-901", Code: "D03", Name: "矿泉水", Qty: 1, UnitPrice: i64p(3600)}},
		MerchantPromo: 5000, PlatformPromo: 2000, CustomerPaid: i64p(paid), Note: "放门口"}
}

func pushedLines(t *testing.T, orderID int64) map[string][3]int64 {
	t.Helper()
	out := map[string][3]int64{}
	rows, err := testApp.DB.Query(context.Background(), `SELECT name, unit_price, qty, discount_share, tax_share, price_source
		FROM order_items WHERE order_id=$1 AND void_id IS NULL ORDER BY id`, orderID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var name, src string
		var unit, qty, disc, tax int64
		noErr(t, rows.Scan(&name, &unit, &qty, &disc, &tax, &src))
		if src != "platform_push" {
			t.Fatalf("%s priced from %q", name, src)
		}
		out[name] = [3]int64{unit * qty, disc, tax}
	}
	return out
}

// Row 62 (KF-S1, KF1, KF2): at the platform's prices, pushed again the
// same and changed, the store voids the water, the platform cancels.
func TestPlatformPushAtPlatformPrices(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "KF-S1 推单", id)
	// the number as it came, not refused for being hidden in part, and not
	// the order's customer_phone (docs/PHONE_CHECK_DESIGN.md §10)
	var ph, raw, contact string
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_phone, customer_phone_raw, contact_phone FROM orders WHERE id=$1`, id).Scan(&ph, &raw, &contact))
	if ph != "" || raw != "+63 917 *** 4567 ext 12" || contact != "" {
		t.Fatalf("pushed phone: %q, raw %q, contact %q", ph, raw, contact)
	}
	// KF-S1 by hand: 446.00 of goods, the store's 50.00 as 45.96 / 4.04, tax
	// 42.43 as 39.01 / 3.42, paid 376.00; commission 30% × 396.00 = 118.80,
	// payout 277.20
	if r.Replayed || r.Status != "accepted" || r.AmountCheck != "ok" || r.OurTotal != 37600 || r.PlatformPaid != 37600 ||
		r.Difference != 0 || r.Total != 37600 || r.Commission != 11880 || r.Payout != 27720 || r.UnmatchedLines != 0 ||
		r.Currency != "PHP" || r.PublicNo != "Grab "+no {
		t.Fatalf("KF-S1 pushed: %+v", r)
	}
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.Subtotal != 44600 || o.Totals.MerchantDiscount != 5000 || o.Totals.PlatformSubsidy != 2000 ||
		o.Totals.TaxAmount != 4243 || !o.Totals.TaxInclusive || o.Totals.Total != 37600 || o.OrderType != app.TypePlatform ||
		o.AcceptanceStatus != "accepted" || o.PayType != "platform" || o.PaymentStatus != "paid" {
		t.Fatalf("KF-S1 order: %+v %s %s", o.Totals, o.OrderType, o.AcceptanceStatus)
	}
	lines := pushedLines(t, id)
	if lines["chicken"] != [3]int64{41000, 4596, 3901} || lines["water"] != [3]int64{3600, 404, 342} {
		t.Fatalf("KF-S1 lines (amount, store's share, tax): %v", lines)
	}
	if o.Platform == nil || o.Platform.Push == nil || o.Platform.Push.AmountCheck != "ok" || o.Platform.Push.PartnerID != f.partner.ID {
		t.Fatalf("the order desk's view of the push: %+v", o.Platform)
	}
	// the option with no code of ours is written on the line, the money is
	// the platform's unit price already
	var note string
	noErr(t, a.DB.QueryRow(ctx, `SELECT note FROM order_items WHERE order_id=$1 AND item_id=$2`, id, f.s.chicken).Scan(&note))
	if !strings.Contains(note, "少辣") || !strings.Contains(note, "大份") {
		t.Fatalf("the chicken's note %q", note)
	}

	// KF2: pushed again, the same; then changed (more paid, another line):
	// the first order, nothing of it changed
	again, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	changed := f.kfs1(no, 99900)
	changed.Items = append(changed.Items, app.PushLine{Ref: "x", Name: "多一行", Qty: 1, UnitPrice: i64p(1000)})
	third, err := a.PushOrder(ctx, f.partner, changed, nil)
	noErr(t, err)
	if !again.Replayed || !third.Replayed || again.OrderID != r.OrderID || third.OrderID != r.OrderID || third.Total != 37600 ||
		third.PlatformPaid != 37600 || third.AmountCheck != "ok" {
		t.Fatalf("pushed again: %+v / %+v", again, third)
	}
	var orders int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM platform_pushes WHERE partner_id=$1 AND platform_order_no=$2`,
		f.partner.ID, no).Scan(&orders))
	if orders != 1 {
		t.Fatalf("%d orders of one number", orders)
	}
	checked(t, "KF-S1 重推两次", id)

	// another partner of the same platform has its own numbers, and cannot
	// see or touch this one
	other, _, err := a.AdminCreatePartner(ctx, app.AdminActor{ID: 1}, app.OpenPartnerInput{Name: uniq("另一家"), PlatformIDs: []int64{f.grab}})
	noErr(t, err)
	_, err = a.PushedOrder(ctx, other, app.PushRef{No: no})
	wantCode(t, err, "ORDER_NOT_FOUND")
	_, err = a.PushOrder(ctx, other, f.kfs1(no, 37600), nil)
	wantCode(t, err, "STORE_NOT_BOUND")

	// the store voids the water (its fault): the store's offer keeps the
	// chicken's share 45.96; 410.00 − 45.96 − 20.00 = 344.04, tax 364.04 × 12
	// / 112 = 39.0043 → 39.00; commission 30% × 364.04 = 109.212 → 109.21,
	// payout 364.04 − 109.21 = 254.83
	water := itemByName(o, "water").ID
	v, err := a.VoidLine(ctx, water, app.VoidInput{Reason: "打翻了", ReasonKind: "store"}, f.s.staff, true)
	noErr(t, err)
	checked(t, "KF-S1 店铺原因退水", id)
	if v.Order.Totals.Subtotal != 41000 || v.Order.Totals.MerchantDiscount != 4596 || v.Order.Totals.TaxAmount != 3900 ||
		v.Order.Totals.Total != 34404 {
		t.Fatalf("after the void: %+v", v.Order.Totals)
	}
	if c, p := platformFees(t, v.Order); c != 10921 || p != 25483 {
		t.Fatalf("after the void: commission %d payout %d, hand-worked 10921 25483", c, p)
	}
	// no add-ons on a pushed order: the platform cancels and pushes again
	_, err = a.StaffAddon(ctx, id, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: f.s.tea, Qty: 1}}}, f.s.staff)
	wantCode(t, err, "INVALID_STATE")

	// the rider: an older update is ignored
	r, err = a.PushRider(ctx, f.partner, app.PushRef{No: no}, app.PushRiderInput{Status: "arrived", RiderName: "Ben"})
	noErr(t, err)
	old := r.CreatedAt.Add(-1)
	r, err = a.PushRider(ctx, f.partner, app.PushRef{No: no}, app.PushRiderInput{Status: "assigned", OccurredAt: &old})
	noErr(t, err)
	if !r.Ignored || r.RiderStatus != "arrived" {
		t.Fatalf("an older rider update: %+v", r)
	}

	// the platform cancels the rest (the customer called it off)
	r, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no}, "顾客取消", nil)
	noErr(t, err)
	checked(t, "KF-S1 平台取消", id)
	if r.Status != "cancelled" || r.CancelReason != "顾客取消" {
		t.Fatalf("cancelled: %+v", r)
	}
	r, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no}, "顾客取消", nil)
	noErr(t, err)
	if r.Status != "cancelled" {
		t.Fatalf("cancelled again: %+v", r)
	}
	_, err = a.PushOrder(ctx, f.partner, app.PushInput{PlatformOrderNo: uniq("GF-"), ShopRef: f.shop, Currency: "USD",
		Items: []app.PushLine{{Name: "x", Qty: 1, UnitPrice: i64p(100)}}, CustomerPaid: i64p(100)}, nil)
	wantCode(t, err, "CURRENCY_MISMATCH")
}

// Row 63 (KF-S2, KF3, KF5): the platform says 375.50, the order is taken at
// 376.00 and marked, then what the platform took back is recorded.
func TestPlatformPushAmountMismatch(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	moneyKey(t, f.s.branchID, 100000) // someone listens: the event is written
	no := uniq("GF-")
	in := f.kfs1(no, 37550)
	in.Customer.Phone = "0917 123 4567" // one that reads as a number: also the number to call (Q9)
	r, err := a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "KF-S2 金额不符", id)
	var ph, contact string
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_phone, contact_phone FROM orders WHERE id=$1`, id).Scan(&ph, &contact))
	if ph != "" || contact != "+639171234567" {
		t.Fatalf("pushed phone that reads: customer %q, contact %q", ph, contact)
	}
	if r.AmountCheck != "mismatch" || r.OurTotal != 37600 || r.PlatformPaid != 37550 || r.Difference != 50 || r.Total != 37600 ||
		r.Commission != 11880 || r.Payout != 27720 {
		t.Fatalf("KF-S2: %+v", r)
	}
	var events int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM open_events WHERE object_id=$1 AND type='order.amount_mismatch'
		AND (previous->>'platform_paid')::bigint = 37550 AND (previous->>'our_total')::bigint = 37600`, id).Scan(&events))
	if events != 1 {
		t.Fatalf("%d order.amount_mismatch events", events)
	}
	// the platform takes 0.50 back: payout 277.20 − 0.50 = 276.70
	r, err = a.PushAdjust(ctx, f.partner, app.PushRef{No: no}, app.PushAdjustInput{Amount: 50, Reason: "选项加价少传", Ref: "ADJ-1"})
	noErr(t, err)
	checked(t, "KF-S2 平台扣款 0.50", id)
	if r.Deducted != 50 || r.Payout != 27670 || r.Total != 37600 {
		t.Fatalf("KF-S2 after the adjustment: %+v", r)
	}
	// the same adjustment again is the same one
	r, err = a.PushAdjust(ctx, f.partner, app.PushRef{No: no}, app.PushAdjustInput{Amount: 50, Reason: "选项加价少传", Ref: "ADJ-1"})
	noErr(t, err)
	if r.Deducted != 50 {
		t.Fatalf("the adjustment twice: %+v", r)
	}
	// more than the order: refused (D7)
	_, err = a.PushAdjust(ctx, f.partner, app.PushRef{No: no}, app.PushAdjustInput{Amount: 37600, Reason: "全退", Ref: "ADJ-2"})
	if err == nil {
		t.Fatal("taking back more than the order")
	}
	checked(t, "KF-S2 多扣被拒", id)
	// the order desk sees it marked
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Platform.Push == nil || o.Platform.Push.AmountCheck != "mismatch" || o.Platform.Push.Difference != 50 {
		t.Fatalf("the order desk: %+v", o.Platform.Push)
	}
	// the table itself refuses 'ok' with 0.50 apart; KF3 catches our total
	// made the platform's behind the order's back
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET amount_check='ok' WHERE order_id=$1`, id)
	if err == nil {
		t.Fatal("marked ok with 0.50 apart")
	}
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET amount_check='ok', our_total=platform_paid WHERE order_id=$1`, id)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET amount_check='mismatch', our_total=37600 WHERE order_id=$1`, id)
	noErr(t, err)
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "KF3 ") {
		t.Fatalf("our total made the platform's gave %v, want KF3", problems)
	}
	checked(t, "KF-S2 改回", id)
}

// Row 64 (KF-S3, KF4): a line not matched hangs on 未对应商品 at the
// platform's price, is voided; a number matched since is known.
func TestPlatformPushUnmatchedLine(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	in := app.PushInput{PlatformOrderNo: no, ShopRef: f.shop,
		Items: []app.PushLine{{Ref: "g-778", Code: "A12", Name: "辣子鸡", Qty: 2, UnitPrice: i64p(20500)},
			{Ref: "g-555", Name: "椰子冻", Qty: 1, UnitPrice: i64p(4500)}},
		CustomerPaid: i64p(45500)}
	r, err := a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "KF-S3 有未对应商品", id)
	// KF-S3 by hand: 455.00, tax 48.75 as 43.93 / 4.82; commission 136.50,
	// payout 318.50
	if r.UnmatchedLines != 1 || r.Total != 45500 || r.AmountCheck != "ok" || r.Commission != 13650 || r.Payout != 31850 {
		t.Fatalf("KF-S3: %+v", r)
	}
	lines := pushedLines(t, id)
	if lines["chicken"] != [3]int64{41000, 0, 4393} || lines["椰子冻（Grab）"] != [3]int64{4500, 0, 482} {
		t.Fatalf("KF-S3 lines: %v", lines)
	}
	var placeholder, archived, published bool
	var item int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.id, m.placeholder, m.archived, m.published FROM order_items i JOIN menu_items m ON m.id = i.item_id
		WHERE i.order_id=$1 AND i.name='椰子冻（Grab）'`, id).Scan(&item, &placeholder, &archived, &published))
	if !placeholder || !archived || published {
		t.Fatalf("the line hangs on item %d: placeholder %v archived %v published %v", item, placeholder, archived, published)
	}
	// 未对应商品 is in no list of the store's goods, deleted ones included
	del, err := a.DeletedItems(ctx, f.s.branchID)
	noErr(t, err)
	for _, d := range del {
		if d.ID == item {
			t.Fatal("未对应商品 among the deleted goods")
		}
	}
	err = a.PatchItem(ctx, f.s.branchID, item, app.ItemPatch{Archived: new(bool)}, f.s.staff)
	wantCode(t, err, "NOT_FOUND")
	// KF4 catches a line moved off it
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET unmatched_lines = 0 WHERE order_id=$1`, id)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET unmatched_lines = 1 WHERE order_id=$1`, id)
	noErr(t, err)
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "KF4 ") {
		t.Fatalf("the count off by one gave %v, want KF4", problems)
	}

	// the store voids it (cannot make it): 410.00 left, tax 43.93, commission
	// 123.00, payout 287.00
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	v, err := a.VoidLine(ctx, itemByName(o, "椰子冻（Grab）").ID, app.VoidInput{Reason: "没有这个", ReasonKind: "store"}, f.s.staff, true)
	noErr(t, err)
	checked(t, "KF-S3 退掉未对应的一行", id)
	if v.Order.Totals.Subtotal != 41000 || v.Order.Totals.TaxAmount != 4393 || v.Order.Totals.Total != 41000 {
		t.Fatalf("after the void: %+v", v.Order.Totals)
	}
	if c, p := platformFees(t, v.Order); c != 12300 || p != 28700 {
		t.Fatalf("after the void: commission %d payout %d", c, p)
	}

	// matched since (5下 makes the page; the table is the same): g-555 is the
	// tea now, at the platform's price all the same (KF4)
	_, err = a.DB.Exec(ctx, `INSERT INTO platform_item_maps (branch_id, brand_id, platform_id, ref, item_id)
		SELECT $1, bp.brand_id, $2, 'g-555', $3 FROM branch_platforms bp WHERE bp.branch_id=$1 AND bp.platform_id=$2`,
		f.s.branchID, f.grab, f.s.tea)
	noErr(t, err)
	in.PlatformOrderNo = uniq("GF-")
	in.Items = in.Items[1:]
	in.CustomerPaid = i64p(4500)
	r, err = a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id2 := pushedOrder(t, r.OrderID)
	checked(t, "KF-S3 对上以后", id2)
	if r.UnmatchedLines != 0 || r.Total != 4500 {
		t.Fatalf("matched since: %+v", r)
	}
	if l := pushedLines(t, id2); l["tea"] != [3]int64{4500, 0, 482} {
		t.Fatalf("the tea at the platform's price: %v", l)
	}
}

// Row 65 (KF5): the platform says its commission; staff may still change it.
func TestPlatformPushGivenCommission(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	in := f.kfs1(uniq("GF-"), 37600)
	in.Commission = i64p(10000)
	r, err := a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "平台给佣金 100.00", id)
	// 396.00 − 100.00 = 296.00
	if r.Commission != 10000 || r.Payout != 29600 {
		t.Fatalf("given commission: %+v", r)
	}
	var manual bool
	var reason string
	noErr(t, a.DB.QueryRow(ctx, `SELECT manual, reason FROM order_platform_fees WHERE order_id=$1 AND kind='commission'`, id).
		Scan(&manual, &reason))
	if !manual || reason != app.PushCommissionReason {
		t.Fatalf("the commission typed %v %q", manual, reason)
	}
	// KF5 catches it changed with no one changing it
	_, err = a.DB.Exec(ctx, `UPDATE order_platform_fees SET amount = amount + 1 WHERE order_id=$1 AND kind='commission'`, id)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE order_platform_fees SET amount = amount - 1 WHERE order_id=$1 AND kind='commission'`, id)
	noErr(t, err)
	if !hasProblem(problems, "KF5 ") {
		t.Fatalf("a commission off by a cent gave %v, want KF5", problems)
	}
	// more than the store receives: refused, nothing made
	big := f.kfs1(uniq("GF-"), 37600)
	big.Commission = i64p(39601)
	_, err = a.PushOrder(ctx, f.partner, big, nil)
	wantCode(t, err, "VALIDATION")
	// KF1 catches a price that is not the platform's
	_, err = a.DB.Exec(ctx, `UPDATE platform_push_lines SET unit_price = unit_price + 1 WHERE order_id=$1 AND code='D03'`, id)
	noErr(t, err)
	problems, err = a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE platform_push_lines SET unit_price = unit_price - 1 WHERE order_id=$1 AND code='D03'`, id)
	noErr(t, err)
	if !hasProblem(problems, "KF1 ") {
		t.Fatalf("a line not at the pushed price gave %v, want KF1", problems)
	}
	checked(t, "平台给佣金 改回", id)
}

// Row 66 (§7.8): 在河马接单: the order waits for the store; the platform
// cancels a waiting one; a store disconnected is not pushed to.
func TestPlatformPushStoreAccepts(t *testing.T) {
	f := newPushStore(t, "store")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "在河马接单：待接单", id)
	if r.Status != "pending" {
		t.Fatalf("waiting: %+v", r)
	}
	_, err = a.Accept(ctx, id, 0, f.s.staff)
	noErr(t, err)
	r, err = a.PushedOrder(ctx, f.partner, app.PushRef{No: no})
	noErr(t, err)
	if r.Status != "accepted" {
		t.Fatalf("accepted: %+v", r)
	}
	// ready, then the rider took it: handed over
	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	r, err = a.PushRider(ctx, f.partner, app.PushRef{No: no}, app.PushRiderInput{Status: "picked_up"})
	noErr(t, err)
	checked(t, "平台骑手取走", id)
	if r.Status != "completed" {
		t.Fatalf("picked up: %+v", r)
	}
	_, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no}, "太晚了", nil)
	wantCode(t, err, "ALREADY_DELIVERED")

	// the owner disconnects: STORE_NOT_BOUND
	u := ownerUser(t, f.s.ownerName)
	noErr(t, a.UnbindShop(ctx, u, f.s.branchID, 0, f.grab))
	_, err = a.PushOrder(ctx, f.partner, f.kfs1(uniq("GF-"), 37600), nil)
	wantCode(t, err, "STORE_NOT_BOUND")
	l, err := a.PlatformBindings(ctx, f.s.branchID)
	noErr(t, err)
	for _, b := range l {
		if b.PlatformID == f.grab && b.PartnerID != nil {
			t.Fatalf("still connected: %+v", b)
		}
	}
	// paused by the platform's admin: no sign-in, no token
	_, err = a.AdminPartnerAction(ctx, app.AdminActor{ID: 1}, f.partner.ID, "pause", "对接方系统出错")
	noErr(t, err)
	_, _, err = a.PartnerSignIn(ctx, f.partner.ClientID, "hp_sec_x", "203.0.113.5")
	wantCode(t, err, "CLIENT_INVALID")
}

func hasProblem(problems []string, prefix string) bool {
	for _, p := range problems {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
