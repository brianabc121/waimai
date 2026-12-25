package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform changes an order it pushed
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7, rules KF10, KF12 and KF13,
// sample KF-S10; KF-S11 as the design has it, on the changed order; KF-S12,
// the credit and the deduction after it was delivered). Every amount below
// is worked out by hand in docs/PRICING_CHECK.md.

// kfs10 is KF-S9 with the platform's numbers of its lines, as an order that
// may be changed is pushed.
func (f *pushFixture) kfs10(no string) app.PushInput {
	in := f.kfs9(no)
	in.Items[0].LineRef, in.Items[1].LineRef = "L1", "L2"
	return in
}

// tea and cake are the samples' two lines, as the platform names them.
func tea(qty int, unit int64) app.PushLine {
	return app.PushLine{LineRef: "L1", Ref: "g-778", Code: "A12", Name: "珍珠奶茶", Qty: qty, UnitPrice: i64p(unit)}
}

func cake(qty int, unit int64) app.PushLine {
	return app.PushLine{LineRef: "L2", Ref: "g-901", Code: "D03", Name: "芒果蛋糕", Qty: qty, UnitPrice: i64p(unit)}
}

// wantPush checks what the partner is answered against the hand's numbers.
func wantPush(t *testing.T, step string, r *app.PushResult, revision int, total, commission, payout int64, check string) {
	t.Helper()
	if r.Revision != revision || r.Total != total || r.Commission != commission || r.Payout != payout || r.AmountCheck != check {
		t.Fatalf("%s: revision %d total %d commission %d payout %d check %s; want %d %d %d %d %s", step, r.Revision, r.Total,
			r.Commission, r.Payout, r.AmountCheck, revision, total, commission, payout, check)
	}
}

// liveLines is the order's lines still on it, "name×qty@unit" by line id.
func liveLines(t *testing.T, id int64) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(string_agg(l.name || '×' || i.qty || '@' || i.unit_price, ' ' ORDER BY i.id), '')
		FROM order_items i JOIN platform_push_lines l ON l.order_item_id = i.id
		WHERE i.order_id=$1 AND i.prep_status <> 'cancelled'`, id).Scan(&s))
	return s
}

func wantFieldErr(t *testing.T, err error, code, field string) {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != code {
		t.Fatalf("%s: got %v, want %s", field, err, code)
	}
	if d, _ := ae.Details.(map[string]any); d["field"] != field {
		t.Fatalf("%s: said %v", field, ae.Details)
	}
}

// KF-S10, then the design's KF-S11 on it: an order the store delivers is
// changed while the kitchen works on it, its rider leaves, the address and
// the fee change on the way, it is delivered; every step checked.
func TestPlatformReplaceOrder(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t)
	no := uniq("KR-")
	r, err := a.PushOrder(ctx, p, f.kfs10(no), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "KF-S10 推单（KF-S9，带行编号）", id)
	wantPush(t, "pushed", r, 1, 32900, 6000, 28900, "ok")
	ref := app.PushRef{No: no}

	change := func(revision int, paid int64, items ...app.PushLine) app.PushReplaceInput {
		in := f.kfs10(no)
		in.Items, in.CustomerPaid = items, i64p(paid)
		in.Delivery = &app.PushDelivery{By: "store", Fee: i64p(4900)}
		return app.PushReplaceInput{PushInput: in, Revision: revision, Reason: "顾客加了一杯奶茶、去掉蛋糕"}
	}

	// said badly: nothing is done
	for field, spoil := range map[string]func(*app.PushReplaceInput){
		"revision":          func(in *app.PushReplaceInput) { in.Revision = 1 },
		"reason":            func(in *app.PushReplaceInput) { in.Reason = " " },
		"platform_order_no": func(in *app.PushReplaceInput) { in.PlatformOrderNo = no + "-x" },
		"items":             func(in *app.PushReplaceInput) { in.Items = nil },
		"items[1].line_ref": func(in *app.PushReplaceInput) { in.Items = []app.PushLine{tea(3, 12000), tea(1, 12000)} },
		"merchant_promo":    func(in *app.PushReplaceInput) { in.MerchantPromo = 36100 },
		"shop_ref":          func(in *app.PushReplaceInput) { in.ShopRef = "another-shop" },
		"delivery.fee":      func(in *app.PushReplaceInput) { in.Delivery = &app.PushDelivery{By: "store"} },
	} {
		in := change(2, 35900, tea(3, 12000))
		spoil(&in)
		_, err := a.PushReplace(ctx, p, ref, in, nil)
		wantFieldErr(t, err, "VALIDATION", field)
	}
	// a line without the platform's number of it, and who delivers changed
	in := change(2, 35900, tea(3, 12000))
	in.Items[0].LineRef = ""
	_, err = a.PushReplace(ctx, p, ref, in, nil)
	wantFieldErr(t, err, "LINE_REF_NEEDED", "items[0].line_ref")
	in = change(2, 35900, tea(3, 12000))
	in.Delivery = &app.PushDelivery{By: "platform"}
	_, err = a.PushReplace(ctx, p, ref, in, nil)
	wantFieldErr(t, err, "DELIVERY_BY_FIXED", "delivery.by")
	checked(t, "KF-S10 写错的改单都没动订单", id)
	if got := liveLines(t, id); got != "珍珠奶茶×2@12000 芒果蛋糕×1@9000" {
		t.Fatalf("after the refused changes: %s", got)
	}

	// KF-S10: 奶茶 ×3, the cake gone (not made). 120.00 × 3 = 360.00;
	// 360.00 − 30.00 − 20.00 + 49.00 = 359.00; receivable 379.00;
	// commission 20% × 330.00 = 66.00; payout 313.00; tax 330.00 × 12 / 112 = 35.36
	r, err = a.PushReplace(ctx, p, ref, change(2, 35900, tea(3, 12000)), []byte(`{"revision":2}`))
	noErr(t, err)
	checked(t, "KF-S10 改单：奶茶 ×3、去掉蛋糕", id)
	wantPush(t, "KF-S10", r, 2, 35900, 6600, 31300, "ok")
	if r.Replayed || r.OurTotal != 35900 || r.PlatformPaid != 35900 || r.Delivery.Fee != 4900 {
		t.Fatalf("KF-S10 answered %+v", r)
	}
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.Subtotal != 36000 || o.Totals.TaxAmount != 3536 || o.Totals.MerchantDiscount != 3000 || o.Totals.PlatformSubsidy != 2000 ||
		o.Totals.DeliveryFee != 4900 || o.Platform.Receivable != 37900 {
		t.Fatalf("KF-S10 the order: %+v receivable %d", o.Totals, o.Platform.Receivable)
	}
	if got := liveLines(t, id); got != "珍珠奶茶×2@12000 珍珠奶茶×1@12000" {
		t.Fatalf("KF-S10 lines: %s", got)
	}
	// the piece more is an add-on batch of its own (the kitchen's ticket),
	// the cake a return that cost the store nothing: it was not made
	if len(o.Batches) != 2 || o.Batches[1].Source != "platform" || len(o.Voids) != 1 || o.Voids[0].Wasted || o.Voids[0].Qty != 1 ||
		o.Voids[0].Amount != 9000 || !strings.HasPrefix(o.Voids[0].Reason, app.PushReasonChanged) {
		t.Fatalf("KF-S10 batches %+v voids %+v", o.Batches, o.Voids)
	}
	var before, after int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT total_before, total_after FROM order_voids WHERE order_id=$1`, id).Scan(&before, &after))
	if before != 32900 || after != 35900 {
		t.Fatalf("KF-S10 the return says %d → %d", before, after)
	}
	// the order desk is shown it in red until someone says they saw it
	pu := o.Platform.Push
	if pu.Revision != 2 || pu.RevisionSeen != 1 || len(pu.Revisions) != 1 {
		t.Fatalf("KF-S10 on the desk: %+v", pu)
	}
	v := pu.Revisions[0]
	if v.TotalFrom != 32900 || v.TotalTo != 35900 || v.FeeFrom != 4900 || v.FeeTo != 4900 || len(v.Added) != 1 || v.Added[0].Qty != 1 ||
		v.Added[0].UnitPrice != 12000 || len(v.Removed) != 1 || v.Removed[0].Made || len(v.Repriced) != 0 || v.Reason != "顾客加了一杯奶茶、去掉蛋糕" {
		t.Fatalf("KF-S10 written down: %+v", v)
	}
	o, err = a.PlatformRevisionSeen(ctx, id, 0, f.s.staff)
	noErr(t, err)
	if o.Platform.Push.RevisionSeen != 2 {
		t.Fatalf("seen: %+v", o.Platform.Push)
	}
	_, err = a.PlatformRevisionSeen(ctx, id, 0, f.s.staff) // said twice it is said
	noErr(t, err)
	// one line in the ledger for the change, at the amount it left
	var changes int
	var last string
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind = 'platform_change'),
		(SELECT e.kind || ':' || e.total || ':' || e.delta_total FROM order_money_events e WHERE e.order_id=$1 ORDER BY e.id DESC LIMIT 1)
		FROM order_money_events WHERE order_id=$1`, id).Scan(&changes, &last))
	if changes != 1 || last != "platform_change:35900:3000" {
		t.Fatalf("KF-S10 ledger: %d lines of the change, the last %s", changes, last)
	}
	// what came is kept sealed
	var sealed bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT body IS NOT NULL AND position('revision'::bytea in body) = 0 FROM platform_push_revisions
		WHERE order_id=$1`, id).Scan(&sealed))
	if !sealed {
		t.Fatal("the change is not kept sealed")
	}

	// the same version again, whatever it says, and an older one: nothing
	// changes, the order is answered as it is (replayed)
	r, err = a.PushReplace(ctx, p, ref, change(2, 59900, tea(5, 12000)), nil)
	noErr(t, err)
	checked(t, "KF-S10 同一个版本号重发", id)
	wantPush(t, "resent", r, 2, 35900, 6600, 31300, "ok")
	if !r.Replayed {
		t.Fatal("the same version again was not answered as replayed")
	}

	// KF10 and KF3 catch what nobody changed
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET revision = 3 WHERE order_id=$1`, id)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	if !hasProblem(problems, "KF10 ") {
		t.Fatalf("a version nobody sent gave %v, want KF10", problems)
	}
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET revision = 2, revision_seen = 2, our_total = our_total + 100, platform_paid = platform_paid + 100
		WHERE order_id=$1`, id)
	noErr(t, err)
	problems, err = a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	if !hasProblem(problems, "KF3 ") {
		t.Fatalf("our total moved by nobody gave %v, want KF3", problems)
	}
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET our_total = our_total - 100, platform_paid = platform_paid - 100 WHERE order_id=$1`, id)
	noErr(t, err)
	checked(t, "KF-S10 改回", id)

	// packed, given to the store's rider, taken out: handed over, the
	// order's lines are closed (KF13)
	o, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	checked(t, "KF-S10 骑手确认取餐", id)
	_, err = a.PushReplace(ctx, p, ref, change(3, 23900, tea(2, 12000)), nil)
	wantCode(t, err, "ALREADY_DELIVERED")
	checked(t, "KF-S10 交出去以后改单被拒", id)

	// the design's KF-S11, on the changed order: the address and the fee
	// change on the way. 360.00 − 30.00 − 20.00 + 69.00 = 379.00;
	// receivable 399.00; commission still 66.00; payout 333.00
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{
		Address: &app.PushAddressChange{Line: sp("Paseo de Roxas 8747, Makati"), Unit: sp("3F")},
		Fee:     i64p(6900), CustomerPaid: i64p(37900), Reason: "顾客换了地址"}, nil)
	noErr(t, err)
	checked(t, "KF-S11（接着 KF-S10）骑手出发后改地址和配送费", id)
	wantPush(t, "KF-S11 on KF-S10", r, 2, 37900, 6600, 33300, "ok")
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.TaxAmount != 3536 || o.Totals.DeliveryFee != 6900 || o.Platform.Receivable != 39900 {
		t.Fatalf("KF-S11 on KF-S10: %+v receivable %d", o.Totals, o.Platform.Receivable)
	}
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, f.s.rider1, 0)
	noErr(t, err)
	checked(t, "KF-S11（接着 KF-S10）送达", id)
	_, err = a.PushReplace(ctx, p, ref, change(4, 23900, tea(2, 12000)), nil)
	wantCode(t, err, "ALREADY_DELIVERED")
	checked(t, "KF-S10 送达以后改单被拒", id)

	// the day's reconciliation has it as it ended: receivable 399.00, of
	// it the delivery fee 69.00, commission 66.00, payout 333.00
	// (goods 360.00 − the store's own 30.00 + delivery 69.00 − commission 66.00)
	manila, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	today := time.Now().In(manila).Format("2006-01-02")
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, today, today)
	noErr(t, err)
	if len(rc.Platforms) != 1 {
		t.Fatalf("platforms: %+v", rc.Platforms)
	}
	if x := rc.Platforms[0]; x.Count != 1 || x.Subtotal != 36000 || x.Merchant != 3000 || x.Subsidy != 2000 || x.Paid != 37900 ||
		x.Receivable != 39900 || x.DeliveryFee != 6900 || x.Commission != 6600 || x.Payout != 33300 {
		t.Fatalf("KF-S10 and KF-S11 in the accounts with the platform: %+v", x)
	}

	// KF-S12 after the order was delivered the platform adds 25.00 (its
	// number A1) for the cake that was made, and takes back 10.00 (A2).
	// The order's amount stays 379.00 (KF13); the platform owes
	// 399.00 + 25.00 = 424.00, payout 424.00 − 66.00 = 358.00; then
	// 399.00 + 25.00 − 10.00 = 414.00, payout 414.00 − 66.00 = 348.00
	r, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Kind: "credit", Amount: 2500, Reason: "去掉的蛋糕门店已经做好", Ref: "A1"})
	noErr(t, err)
	checked(t, "KF-S12 送达后补款 25.00", id)
	if r.Total != 37900 || r.Credited != 2500 || r.Deducted != 0 || r.Commission != 6600 || r.Payout != 35800 {
		t.Fatalf("KF-S12 credit: %+v", r)
	}
	r, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Amount: 1000, Reason: "顾客说少了吸管", Ref: "A2"})
	noErr(t, err)
	checked(t, "KF-S12 再扣款 10.00", id)
	if r.Total != 37900 || r.Credited != 2500 || r.Deducted != 1000 || r.Commission != 6600 || r.Payout != 34800 {
		t.Fatalf("KF-S12 deduction: %+v", r)
	}
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.Total != 37900 || o.Totals.TaxAmount != 3536 || o.Platform.Receivable != 41400 || o.Platform.Credited != 2500 ||
		o.Platform.Deducted != 1000 || o.Platform.Commission != 6600 || o.Platform.Payout != 34800 {
		t.Fatalf("KF-S12 the order: %+v, with the platform %+v", o.Totals, o.Platform)
	}
	if c := o.Platform.Credits; len(c) != 1 || c[0].Ref != "A1" || c[0].Amount != 2500 || c[0].Reason != "去掉的蛋糕门店已经做好" {
		t.Fatalf("KF-S12 credits on the order: %+v", c)
	}
	// A1 again is the same credit, not one more; with another amount, or as
	// the other kind, a number is a conflict; so is A2 as a credit
	r, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Kind: "credit", Amount: 2500, Reason: "去掉的蛋糕门店已经做好", Ref: "A1"})
	noErr(t, err)
	if r.Credited != 2500 || r.Deducted != 1000 || r.Payout != 34800 {
		t.Fatalf("KF-S12 A1 again: %+v", r)
	}
	_, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Kind: "credit", Amount: 3000, Reason: "去掉的蛋糕门店已经做好", Ref: "A1"})
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Amount: 2500, Reason: "去掉的蛋糕门店已经做好", Ref: "A1"})
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Kind: "credit", Amount: 1000, Reason: "顾客说少了吸管", Ref: "A2"})
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Kind: "bonus", Amount: 100, Reason: "x", Ref: "A3"})
	wantFieldErr(t, err, "VALIDATION", "kind")
	r, err = a.PushAdjust(ctx, p, ref, app.PushAdjustInput{Amount: 1000, Reason: "顾客说少了吸管", Ref: "A2"})
	noErr(t, err)
	checked(t, "KF-S12 重发和冲突都没有多记", id)
	if r.Credited != 2500 || r.Deducted != 1000 || r.Payout != 34800 {
		t.Fatalf("KF-S12 after the repeats: %+v", r)
	}
	// a credit is only added: nobody rewrites one or takes one away
	if _, err = a.DB.Exec(ctx, `UPDATE platform_credits SET amount = 1 WHERE order_id=$1`, id); err == nil {
		t.Fatal("a credit was rewritten")
	}
	if _, err = a.DB.Exec(ctx, `DELETE FROM platform_credits WHERE order_id=$1`, id); err == nil {
		t.Fatal("a credit was taken away")
	}
	// KF12 catches a number that is a credit's and a deduction's
	_, err = a.DB.Exec(ctx, `UPDATE platform_adjust_refs SET ref = 'A1' WHERE order_id=$1 AND ref = 'A2'`, id)
	noErr(t, err)
	problems, err = a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	if !hasProblem(problems, "KF12 ") {
		t.Fatalf("one number for a credit and a deduction gave %v, want KF12", problems)
	}
	_, err = a.DB.Exec(ctx, `UPDATE platform_adjust_refs SET ref = 'A2' WHERE order_id=$1 AND ref = 'A1'`, id)
	noErr(t, err)
	checked(t, "KF-S12 改回", id)

	// the accounts with the platform: receivable for the orders 399.00,
	// taken back 10.00, added 25.00, payout 399.00 − 66.00 − 10.00 + 25.00 = 348.00
	rc, err = a.Reconciliation(ctx, f.s.branchID, nil, today, today)
	noErr(t, err)
	if x := rc.Platforms[0]; x.Count != 1 || x.Paid != 37900 || x.Receivable != 39900 || x.Commission != 6600 || x.Deducted != 1000 ||
		x.Credited != 2500 || x.Payout != 34800 {
		t.Fatalf("KF-S12 in the accounts with the platform: %+v", x)
	}
	rows, err := a.PlatformReconOrders(ctx, f.s.branchID, nil, today, today, 0)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Paid != 37900 || rows[0].Receivable != 39900 || rows[0].Deducted != 1000 || rows[0].Credited != 2500 ||
		rows[0].Payout != 34800 {
		t.Fatalf("KF-S12 the order in the accounts with the platform: %+v", rows)
	}
}

// Changes of an order the platform's rider comes for: a piece the kitchen
// had started is the store's loss, a new price alone moves no line, the
// offers and the packing fee are the platform's of now, a line not known
// hangs on 未对应商品, an older version changes nothing, a line the store
// took off itself is not taken off twice.
func TestPlatformReplaceLines(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t) // the samples' commission, 20% of the goods less the store's offer
	no := uniq("KR-")
	in := f.kfs10(no)
	in.Delivery, in.CustomerPaid = nil, i64p(28000)
	// 330.00 − 30.00 − 20.00 = 280.00; receivable 300.00; commission 60.00; payout 240.00
	r, err := a.PushOrder(ctx, p, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "改单各格：推单（平台骑手取）", id)
	wantPush(t, "pushed", r, 1, 28000, 6000, 24000, "ok")
	ref := app.PushRef{No: no}
	change := func(revision int, merchant, platform, packaging, paid int64, items ...app.PushLine) app.PushReplaceInput {
		return app.PushReplaceInput{Revision: revision, Reason: "顾客在平台改了", PushInput: app.PushInput{Items: items,
			MerchantPromo: merchant, PlatformPromo: platform, PackagingFee: packaging, CustomerPaid: i64p(paid)}}
	}

	// the kitchen starts the 奶茶; the platform then says one, not two:
	// the piece taken off was being made, the store's loss (退货损耗).
	// 120.00 + 90.00 = 210.00; 210.00 − 30.00 − 20.00 = 160.00; receivable
	// 180.00; commission 20% × 180.00 = 36.00; payout 144.00; tax 180.00 × 12 / 112 = 19.29
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	teaLine := o.Items[0].ID
	_, err = a.SetItemStatus(ctx, id, teaLine, "start", f.s.staff)
	noErr(t, err)
	r, err = a.PushReplace(ctx, p, ref, change(2, 3000, 2000, 0, 16000, tea(1, 12000), cake(1, 9000)), nil)
	noErr(t, err)
	checked(t, "改单：已经在做的奶茶减一杯", id)
	wantPush(t, "one made piece fewer", r, 2, 16000, 3600, 14400, "ok")
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.TaxAmount != 1929 || len(o.Voids) != 1 || !o.Voids[0].Wasted || o.Voids[0].Qty != 1 || o.Voids[0].Amount != 12000 ||
		len(o.Batches) != 1 {
		t.Fatalf("one made piece fewer: tax %d voids %+v batches %d", o.Totals.TaxAmount, o.Voids, len(o.Batches))
	}
	if v := o.Platform.Push.Revisions[0]; len(v.Removed) != 1 || !v.Removed[0].Made || len(v.Added) != 0 {
		t.Fatalf("one made piece fewer, written down: %+v", v)
	}

	// a new price, other offers and a packing fee, the lines as they are:
	// nothing for the kitchen. 125.00 + 90.00 = 215.00; 215.00 + 5.00 −
	// 25.00 − 10.00 = 185.00; receivable 195.00; commission 20% × 190.00 =
	// 38.00; payout 157.00; tax (190.00 + 5.00) × 12 / 112 = 20.89
	r, err = a.PushReplace(ctx, p, ref, change(3, 2500, 1000, 500, 18500, tea(1, 12500), cake(1, 9000)), nil)
	noErr(t, err)
	checked(t, "改单：只改单价、优惠和包装费", id)
	wantPush(t, "a new price", r, 3, 18500, 3800, 15700, "ok")
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.TaxAmount != 2089 || o.Totals.PackagingFee != 500 || o.Totals.MerchantDiscount != 2500 || o.Totals.PlatformSubsidy != 1000 ||
		len(o.Voids) != 1 || len(o.Batches) != 1 || o.Platform.Receivable != 19500 {
		t.Fatalf("a new price: %+v voids %d batches %d", o.Totals, len(o.Voids), len(o.Batches))
	}
	if got := liveLines(t, id); got != "珍珠奶茶×1@12500 芒果蛋糕×1@9000" {
		t.Fatalf("a new price, lines: %s", got)
	}
	if v := o.Platform.Push.Revisions[1]; len(v.Repriced) != 1 || v.Repriced[0].From != 12000 || v.Repriced[0].UnitPrice != 12500 ||
		len(v.Added) != 0 || len(v.Removed) != 0 || v.TotalFrom != 16000 || v.TotalTo != 18500 {
		t.Fatalf("a new price, written down: %+v", v)
	}

	// the cake gone, a line we do not know come, and the platform's sum is
	// 5.00 short. 125.00 + 60.00 = 185.00; 185.00 + 5.00 − 25.00 − 10.00 =
	// 155.00 (the platform says 150.00: 金额不符, 5.00 apart); receivable
	// 165.00; commission 20% × 160.00 = 32.00; payout 133.00; tax (160.00 + 5.00) × 12 / 112 = 17.68
	jelly := app.PushLine{LineRef: "L3", Ref: "g-555", Name: "椰子冻", Qty: 1, UnitPrice: i64p(6000)}
	r, err = a.PushReplace(ctx, p, ref, change(5, 2500, 1000, 500, 15000, tea(1, 12500), jelly), nil)
	noErr(t, err)
	checked(t, "改单：去掉蛋糕、加一行对不上的商品、平台实付少 5.00", id)
	wantPush(t, "a line not known", r, 5, 15500, 3200, 13300, "mismatch")
	if r.OurTotal != 15500 || r.PlatformPaid != 15000 || r.Difference != 500 || r.UnmatchedLines != 1 {
		t.Fatalf("a line not known: %+v", r)
	}
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.TaxAmount != 1768 || len(o.Batches) != 2 || len(o.Voids) != 2 || len(o.Platform.Push.Unmatched) != 1 {
		t.Fatalf("a line not known: tax %d batches %d voids %d unmatched %+v", o.Totals.TaxAmount, len(o.Batches), len(o.Voids),
			o.Platform.Push.Unmatched)
	}

	// an older version arrives late: nothing changes
	r, err = a.PushReplace(ctx, p, ref, change(4, 3000, 2000, 0, 28000, tea(2, 12000), cake(1, 9000)), nil)
	noErr(t, err)
	checked(t, "改单：晚到的旧版本", id)
	wantPush(t, "an older version", r, 5, 15500, 3200, 13300, "mismatch")
	if !r.Replayed {
		t.Fatal("an older version was not answered as replayed")
	}

	// the store has no 椰子冻 and takes it off itself; the platform then
	// sends the order without it: it is not taken off twice.
	// 125.00 + 5.00 − 20.00 − 10.00 = 100.00; receivable 110.00;
	// commission 20% × 105.00 = 21.00; payout 89.00; tax (105.00 + 5.00) × 12 / 112 = 11.79
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	_, err = a.VoidLine(ctx, itemByName(o, "椰子冻（Grab）").ID, app.VoidInput{Reason: "没有这个", ReasonKind: "store"}, f.s.staff, true)
	noErr(t, err)
	checked(t, "改单：门店自己退掉对不上的那一行", id)
	r, err = a.PushReplace(ctx, p, ref, change(6, 2000, 1000, 500, 10000, tea(1, 12500)), nil)
	noErr(t, err)
	checked(t, "改单：平台跟着去掉门店已经退掉的那一行", id)
	wantPush(t, "taken off by the store already", r, 6, 10000, 2100, 8900, "ok")
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.TaxAmount != 1179 || len(o.Voids) != 3 || r.UnmatchedLines != 0 {
		t.Fatalf("taken off by the store already: tax %d voids %d unmatched %d", o.Totals.TaxAmount, len(o.Voids), r.UnmatchedLines)
	}
	if v := o.Platform.Push.Revisions[3]; len(v.Removed) != 0 || len(v.Added) != 0 {
		t.Fatalf("taken off by the store already, written down: %+v", v)
	}

	// the platform's rider took it: closed (KF13)
	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	_, err = a.PushRider(ctx, p, ref, app.PushRiderInput{Status: "picked_up", RiderName: "Pedro S."})
	noErr(t, err)
	checked(t, "改单：平台骑手取走", id)
	_, err = a.PushReplace(ctx, p, ref, change(7, 2000, 1000, 500, 22500, tea(2, 12500)), nil)
	wantCode(t, err, "ALREADY_DELIVERED")
	checked(t, "改单：平台骑手取走以后被拒", id)
}

// An order the store has not accepted yet simply becomes what the platform
// says; one pushed without the platform's line numbers cannot be changed;
// a cancelled one neither.
func TestPlatformReplaceBeforeAccept(t *testing.T) {
	f := newPushStore(t, "store")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "store")
	f.storeDelivers(t)
	no := uniq("KR-")
	// 120.00 × 2 = 240.00, no offers: commission 20% × 240.00 = 48.00; payout 192.00
	r, err := a.PushOrder(ctx, p, app.PushInput{PlatformOrderNo: no, Platform: "grab", ShopRef: f.shop,
		Items: []app.PushLine{tea(2, 12000)}, CustomerPaid: i64p(24000)}, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "接单前改单：推单", id)
	wantPush(t, "pushed", r, 1, 24000, 4800, 19200, "ok")
	ref := app.PushRef{No: no}
	// the same number of the line now names another thing: the old line is
	// gone, the new one comes. 90.00 × 2 = 180.00; commission 36.00; payout 144.00
	other := cake(2, 9000)
	other.LineRef = "L1"
	r, err = a.PushReplace(ctx, p, ref, app.PushReplaceInput{Revision: 2, Reason: "顾客换了商品",
		PushInput: app.PushInput{Items: []app.PushLine{other}, CustomerPaid: i64p(18000)}}, nil)
	noErr(t, err)
	checked(t, "接单前改单：同一个行编号换了商品", id)
	wantPush(t, "another thing", r, 2, 18000, 3600, 14400, "ok")
	if got := liveLines(t, id); got != "芒果蛋糕×2@9000" {
		t.Fatalf("another thing: %s", got)
	}
	o, err := a.Accept(ctx, id, 0, f.s.staff)
	noErr(t, err)
	checked(t, "接单前改单：接单", id)
	if o.Totals.Total != 18000 {
		t.Fatalf("accepted at %d", o.Totals.Total)
	}
	// called off by the platform: no more changes
	_, err = a.PushCancel(ctx, p, ref, "顾客取消", nil)
	noErr(t, err)
	_, err = a.PushReplace(ctx, p, ref, app.PushReplaceInput{Revision: 3, Reason: "再改",
		PushInput: app.PushInput{Items: []app.PushLine{other}, CustomerPaid: i64p(18000)}}, nil)
	wantCode(t, err, "EDIT_CLOSED")
	checked(t, "接单前改单：取消以后被拒", id)

	// pushed without line numbers: it cannot be changed
	no2 := uniq("KR-")
	plain := tea(2, 12000)
	plain.LineRef = ""
	r, err = a.PushOrder(ctx, p, app.PushInput{PlatformOrderNo: no2, Platform: "grab", ShopRef: f.shop,
		Items: []app.PushLine{plain}, CustomerPaid: i64p(24000)}, nil)
	noErr(t, err)
	id2 := pushedOrder(t, r.OrderID)
	_, err = a.PushReplace(ctx, p, app.PushRef{No: no2}, app.PushReplaceInput{Revision: 2, Reason: "加一杯",
		PushInput: app.PushInput{Items: []app.PushLine{tea(3, 12000)}, CustomerPaid: i64p(36000)}}, nil)
	wantFieldErr(t, err, "LINE_REF_NEEDED", "items[0].line_ref")
	checked(t, "没带行编号的推单改不了", id2)
	// and a push with the number on some lines only is refused whole
	_, err = a.PushOrder(ctx, p, app.PushInput{PlatformOrderNo: uniq("KR-"), Platform: "grab", ShopRef: f.shop,
		Items: []app.PushLine{tea(1, 12000), plain}, CustomerPaid: i64p(36000)}, nil)
	wantFieldErr(t, err, "VALIDATION", "items[1].line_ref")
}

// One order is changed six times a minute (§11), and the store's own system
// hears of a change with the events it knows: order.items_changed when the
// lines' sum moved, order.amount_changed when only the amount did.
func TestPlatformReplaceLimit(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t)                // the samples' shop: Grab takes 20%
	moneyKey(t, f.s.branchID, 100000) // the store's own system listens: its events are written
	no := uniq("KR-")
	// 120.00, no offers: commission 20% × 120.00 = 24.00; payout 96.00
	r, err := a.PushOrder(ctx, p, app.PushInput{PlatformOrderNo: no, Platform: "grab", ShopRef: f.shop,
		Items: []app.PushLine{tea(1, 12000)}, CustomerPaid: i64p(12000)}, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "改单上限：推单", id)
	wantPush(t, "pushed", r, 1, 12000, 2400, 9600, "ok")
	ref := app.PushRef{No: no}
	change := func(revision int, platformPromo, paid int64, qty int) app.PushReplaceInput {
		return app.PushReplaceInput{Revision: revision, Reason: "顾客改了", PushInput: app.PushInput{Items: []app.PushLine{tea(qty, 12000)},
			PlatformPromo: platformPromo, CustomerPaid: i64p(paid)}}
	}
	// the platform's own discount alone: the lines stay, the amount moves.
	// 120.00 − 10.00 = 110.00; receivable 120.00; commission 24.00; payout 96.00
	r, err = a.PushReplace(ctx, p, ref, change(2, 1000, 11000, 1), nil)
	noErr(t, err)
	checked(t, "改单上限：只多了平台出资 10.00", id)
	wantPush(t, "the platform's discount", r, 2, 11000, 2400, 9600, "ok")
	// one more piece: 240.00 − 10.00 = 230.00; receivable 240.00;
	// commission 20% × 240.00 = 48.00; payout 192.00
	r, err = a.PushReplace(ctx, p, ref, change(3, 1000, 23000, 2), nil)
	noErr(t, err)
	checked(t, "改单上限：加一杯", id)
	wantPush(t, "one more", r, 3, 23000, 4800, 19200, "ok")
	var items, amounts int
	var was int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE type = 'order.items_changed'), count(*) FILTER (WHERE type = 'order.amount_changed'),
		COALESCE(max((previous->>'total')::bigint) FILTER (WHERE type = 'order.amount_changed'), 0)
		FROM open_events WHERE object_id=$1 AND object_kind='order'`, id).Scan(&items, &amounts, &was))
	if items != 1 || amounts != 1 || was != 12000 {
		t.Fatalf("the store's system heard %d items_changed, %d amount_changed (from %d); want 1, 1 (from 12000)", items, amounts, was)
	}
	// back and forth four times more: six changes in the minute
	for i, qty := range []int{1, 2, 1, 2} {
		paid := int64(12000*qty - 1000)
		r, err = a.PushReplace(ctx, p, ref, change(4+i, 1000, paid, qty), nil)
		noErr(t, err)
		if r.Total != paid || r.Revision != 4+i {
			t.Fatalf("change %d: %+v", 4+i, r)
		}
	}
	checked(t, "改单上限：一分钟里第六次", id)
	wantPush(t, "the sixth", r, 7, 23000, 4800, 19200, "ok")
	// the seventh is told to wait; the order stays; the same version again
	// is still answered (it changes nothing)
	_, err = a.PushReplace(ctx, p, ref, change(8, 1000, 11000, 1), nil)
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "RATE_LIMITED" || ae.Status != 429 {
		t.Fatalf("the seventh change in a minute: %v", err)
	}
	if d, _ := ae.Details.(map[string]any); d["limit"] != "order" || d["retry_after"].(int) < 1 || d["retry_after"].(int) > 60 {
		t.Fatalf("the seventh change in a minute said %v", ae.Details)
	}
	r, err = a.PushReplace(ctx, p, ref, change(7, 1000, 23000, 2), nil)
	noErr(t, err)
	checked(t, "改单上限：第七次被拒，订单没动", id)
	wantPush(t, "after the refusal", r, 7, 23000, 4800, 19200, "ok")
	if !r.Replayed {
		t.Fatal("the same version again was not answered as replayed")
	}
	// a minute later it is taken: 120.00 − 10.00 = 110.00; payout 96.00
	_, err = a.DB.Exec(ctx, `UPDATE platform_push_revisions SET created_at = created_at - interval '61 seconds' WHERE order_id=$1`, id)
	noErr(t, err)
	r, err = a.PushReplace(ctx, p, ref, change(8, 1000, 11000, 1), nil)
	noErr(t, err)
	checked(t, "改单上限：过了一分钟再改", id)
	wantPush(t, "a minute later", r, 8, 11000, 2400, 9600, "ok")
}
