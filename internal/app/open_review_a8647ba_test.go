package app_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review a8647ba of the open API, first batch: money and balances
// (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 1 批”, docs/PRICING_CHECK.md
// samples KF-S4–KF-S7, §3 rows 68–77). Each of these failed before the fix
// (the review's own runs); every order is checked after every step.

func liveOrdersWithNo(t *testing.T, branchID int64, no string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE branch_id=$1 AND platform_order_no=$2
		AND acceptance_status NOT IN ('rejected', 'cancelled')`, branchID, no).Scan(&n))
	return n
}

// Row 68 (E-3, KF2, KF3, sample KF-S4): staff typed a Grab order in from
// the tablet, then the partner pushed the same number: the push hangs on
// the typed order, nothing is made twice; typed after a push stays refused.
func TestReviewA8647bPushHangsOnTypedOrder(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	// S9 typed in: chicken 203.00 × 2 + water 36.00 at our platform prices,
	// the store's 50.00, Grab's 20.00 → 372.00; 30% × 392.00 = 117.60,
	// payout 274.40
	in := app.PlatformOrderInput{PlatformID: f.grab, PlatformNo: no, CustomerName: "Ann",
		Items:         []app.StaffLine{{ItemID: f.s.chicken, Qty: 2, OptionIDs: []int64{f.s.spiceMild}}, {ItemID: f.s.water, Qty: 1}},
		MerchantPromo: 5000, PlatformPromo: 2000}
	typed, err := a.PlacePlatformOrder(ctx, f.s.branchID, f.s.staff, uniq("k"), in)
	noErr(t, err)
	checked(t, "KF-S4 店员先手录", typed.ID)
	if typed.Totals.Total != 37200 {
		t.Fatalf("KF-S4 typed total %d, hand-worked 37200", typed.Totals.Total)
	}
	// the partner pushes KF-S1 with the same number: hung on, one order
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	checked(t, "KF-S4 推单挂到手录的单", typed.ID)
	if pushedOrder(t, r.OrderID) != typed.ID || !r.TypedFirst || r.Replayed || r.Total != 37200 || r.OurTotal != 37200 ||
		r.PlatformPaid != 37600 || r.AmountCheck != "mismatch" || r.Difference != -400 || r.Commission != 11760 || r.Payout != 27440 {
		t.Fatalf("KF-S4 pushed onto the typed order: %+v", r)
	}
	if n := liveOrdersWithNo(t, f.s.branchID, no); n != 1 {
		t.Fatalf("KF-S4 %d orders with the number, want 1", n)
	}
	o, err := a.GetOrder(ctx, typed.ID)
	noErr(t, err)
	if o.Platform == nil || o.Platform.Push == nil || !o.Platform.Push.TypedFirst || o.Platform.Push.AmountCheck != "mismatch" ||
		o.Platform.Payout != 27440 {
		t.Fatalf("KF-S4 the order desk's block: %+v", o.Platform)
	}
	var lines int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM platform_push_lines WHERE order_id=$1`, typed.ID).Scan(&lines))
	if lines != 0 {
		t.Fatalf("KF-S4 %d pushed lines on a typed order", lines)
	}
	// again: the same order, replayed
	r2, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	if r2.OrderID != r.OrderID || !r2.Replayed || !r2.TypedFirst {
		t.Fatalf("KF-S4 pushed again: %+v", r2)
	}
	// staff typing it once more: DUPLICATE, as ever
	_, err = a.PlacePlatformOrder(ctx, f.s.branchID, f.s.staff, uniq("k"), in)
	wantCode(t, err, "DUPLICATE")
	// staff add-ons to their own order stay open (it is not the platform's lines)
	q, err := a.StaffAddonQuote(ctx, typed.ID, app.StaffAddonInput{Items: []app.StaffLine{{ItemID: f.s.water, Qty: 1}}})
	noErr(t, err)
	if q.After.Total <= q.Before.Total {
		t.Fatalf("KF-S4 add-on quote %+v", q)
	}
	// the platform's rider and cancel find it by the number
	r, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no}, "顾客取消", nil)
	noErr(t, err)
	checked(t, "KF-S4 平台取消", typed.ID)
	if r.Status != "cancelled" {
		t.Fatalf("KF-S4 cancelled: %+v", r)
	}

	// pushed first, typed after: refused as before
	no2 := uniq("GF-")
	r, err = a.PushOrder(ctx, f.partner, f.kfs1(no2, 37600), nil)
	noErr(t, err)
	pushed := pushedOrder(t, r.OrderID)
	checked(t, "KF-S4 先推单", pushed)
	if r.TypedFirst {
		t.Fatalf("a push of its own says typed first: %+v", r)
	}
	in.PlatformNo = no2
	_, err = a.PlacePlatformOrder(ctx, f.s.branchID, f.s.staff, uniq("k"), in)
	wantCode(t, err, "DUPLICATE")

	// KF2 catches a second live order with the number the same day
	in.PlatformNo = uniq("GF-")
	other, err := a.PlacePlatformOrder(ctx, f.s.branchID, f.s.staff, uniq("k"), in)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET platform_order_no=$2 WHERE id=$1`, other.ID, no2)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, pushed)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET platform_order_no=$2 WHERE id=$1`, other.ID, in.PlatformNo)
	noErr(t, err)
	if !hasProblem(problems, "KF2 ") {
		t.Fatalf("two live orders with one number gave %v, want KF2", problems)
	}
	checked(t, "KF-S4 改回", pushed)
}

// Row 69 (E-5, KF5): the platform's rider took the order away before it was
// packed here: the platform can no longer cancel it, and packing it hands
// it over.
func TestReviewA8647bNoCancelOnceTheRiderHasIt(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	for _, how := range []string{"ready", "pack"} {
		no := uniq("GF-")
		r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
		noErr(t, err)
		id := pushedOrder(t, r.OrderID)
		checked(t, how+" 推单", id)
		ref := app.PushRef{No: no}
		_, err = a.PushRider(ctx, f.partner, ref, app.PushRiderInput{Status: "picked_up", RiderName: "Ben"})
		noErr(t, err)
		_, err = a.PushRider(ctx, f.partner, ref, app.PushRiderInput{Status: "delivered"})
		noErr(t, err)
		o, err := a.GetOrder(ctx, id)
		noErr(t, err)
		if o.FulfillmentStatus != "none" || o.AcceptanceStatus != "accepted" {
			t.Fatalf("%s: not packed yet: %s %s", how, o.AcceptanceStatus, o.FulfillmentStatus)
		}
		// KF-S1 stays: 376.00, payout 277.20
		_, err = a.PushCancel(ctx, f.partner, ref, "顾客说没收到", nil)
		wantCode(t, err, "ALREADY_DELIVERED")
		checked(t, how+" 送达后取消被拒", id)
		o, err = a.GetOrder(ctx, id)
		noErr(t, err)
		if o.AcceptanceStatus != "accepted" || o.Totals.Total != 37600 || o.Platform.Payout != 27720 {
			t.Fatalf("%s: after the refused cancel: %s total %d payout %d", how, o.AcceptanceStatus, o.Totals.Total, o.Platform.Payout)
		}
		// packed now: handed over at once
		if how == "ready" {
			o, err = a.ReadyAll(ctx, id, 1, f.s.staff)
		} else {
			for _, it := range o.Items {
				o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
				noErr(t, err)
			}
			o, err = a.Pack(ctx, id, 1, o.ManifestVersion, f.s.staff)
		}
		noErr(t, err)
		checked(t, how+" 出餐即交接", id)
		if o.PackingStatus != "packed" || o.FulfillmentStatus != "picked_up" {
			t.Fatalf("%s: packed after the rider: %s %s", how, o.PackingStatus, o.FulfillmentStatus)
		}
		r, err = a.PushedOrder(ctx, f.partner, ref)
		noErr(t, err)
		if r.Status != "completed" || r.Total != 37600 || r.Payout != 27720 {
			t.Fatalf("%s: %+v", how, r)
		}
	}
	// the rider only on the way: cancelled as before
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	_, err = a.PushRider(ctx, f.partner, app.PushRef{No: no}, app.PushRiderInput{Status: "arrived"})
	noErr(t, err)
	r, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no}, "顾客取消", nil)
	noErr(t, err)
	checked(t, "骑手到店未取走可以取消", pushedOrder(t, r.OrderID))
	if r.Status != "cancelled" {
		t.Fatalf("cancelled before the rider took it: %+v", r)
	}
}

// Row 70 (E2-5, KF5, sample KF-S2): the platform's number of an adjustment
// is kept with the order: sent again days later it is the same deduction.
func TestReviewA8647bAdjustmentNumberKept(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37550), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	ref := app.PushRef{No: no}
	r, err = a.PushAdjust(ctx, f.partner, ref, app.PushAdjustInput{Amount: 50, Reason: "选项加价少传", Ref: "ADJ-9"})
	noErr(t, err)
	checked(t, "KF-S2 扣 0.50", id)
	// KF-S2: 277.20 − 0.50 = 276.70
	if r.Deducted != 50 || r.Payout != 27670 {
		t.Fatalf("KF-S2 deducted %d payout %d, hand-worked 50, 27670", r.Deducted, r.Payout)
	}
	// three days on: the cleaning of the idempotency records has run, the
	// number is still the order's
	_, err = a.DB.Exec(ctx, `UPDATE idempotency_records SET created_at = now() - interval '72 hours' WHERE scope = $1`,
		"platform-deduction:"+strconv.FormatInt(id, 10))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE platform_adjust_refs SET created_at = now() - interval '72 hours' WHERE order_id=$1`, id)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	r, err = a.PushAdjust(ctx, f.partner, ref, app.PushAdjustInput{Amount: 50, Reason: "选项加价少传", Ref: "ADJ-9"})
	noErr(t, err)
	checked(t, "KF-S2 三天后再发 ADJ-9", id)
	if r.Deducted != 50 || r.Payout != 27670 {
		t.Fatalf("KF-S2 sent again: deducted %d payout %d, hand-worked 50, 27670", r.Deducted, r.Payout)
	}
	// the same number with another amount: a conflict, nothing recorded
	_, err = a.PushAdjust(ctx, f.partner, ref, app.PushAdjustInput{Amount: 100, Reason: "选项加价少传", Ref: "ADJ-9"})
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	var rows int
	var sum int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0) FROM order_refunds WHERE order_id=$1`, id).Scan(&rows, &sum))
	if rows != 1 || sum != 50 {
		t.Fatalf("KF-S2 %d deductions of %d, want 1 of 50", rows, sum)
	}
	// another number is another deduction
	r, err = a.PushAdjust(ctx, f.partner, ref, app.PushAdjustInput{Amount: 100, Reason: "包装费", Ref: "ADJ-10"})
	noErr(t, err)
	checked(t, "KF-S2 另一个编号", id)
	if r.Deducted != 150 || r.Payout != 27570 {
		t.Fatalf("KF-S2 ADJ-10: deducted %d payout %d, hand-worked 150, 27570", r.Deducted, r.Payout)
	}
}

// twoPlatformPartner is a store on Grab and foodpanda (each 30%, × 1.2)
// and one partner pushing for both, through a shop on each.
func twoPlatformPartner(t *testing.T) (f *pushFixture, fp int64, fpShop string) {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	grab := grabFor(t, s)
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='FP'`).Scan(&fp))
	c, m := 3000, 2000
	_, err := a.SaveBranchPlatforms(ctx, s.branchID, 0, []app.BranchPlatformInput{{PlatformID: fp, Enabled: true,
		OwnCommission: &c, OwnMarkup: &m, RoundStep: 100}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET code = CASE id WHEN $1 THEN 'A12' WHEN $2 THEN 'D03' END WHERE id IN ($1, $2)`,
		s.chicken, s.water)
	noErr(t, err)
	p, _, err := a.AdminCreatePartner(ctx, app.AdminActor{ID: 1}, app.OpenPartnerInput{Name: uniq("聚合"), PlatformIDs: []int64{grab, fp},
		AcceptMode: "auto"})
	noErr(t, err)
	u := ownerUser(t, s.ownerName)
	u.TwoStep = true
	bind := func(platform int64) string {
		code, err := a.NewBindingCode(ctx, u, s.branchID, 0, platform, "password1")
		noErr(t, err)
		shop := uniq("S-")
		_, err = a.BindShop(ctx, p, code.Code, shop)
		noErr(t, err)
		return shop
	}
	gShop := bind(grab)
	fpShop = bind(fp)
	return &pushFixture{s: s, grab: grab, partner: p, shop: gShop}, fp, fpShop
}

// Row 71 (E-1, KF2, sample KF-S1 twice): one partner pushes for Grab and
// foodpanda, and both give the number 1001: two orders; the platform says
// which one it means.
func TestReviewA8647bTwoPlatformsOneNumber(t *testing.T) {
	f, _, fpShop := twoPlatformPartner(t)
	ctx, a := context.Background(), testApp
	no := uniq("1001-")
	rg, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	inF := f.kfs1(no, 37600)
	inF.Platform, inF.ShopRef = "foodpanda", fpShop
	rf, err := a.PushOrder(ctx, f.partner, inF, nil)
	noErr(t, err)
	g, fo := pushedOrder(t, rg.OrderID), pushedOrder(t, rf.OrderID)
	checked(t, "Grab 1001", g)
	checked(t, "foodpanda 1001", fo)
	// KF-S1 each: 376.00, payout 277.20; together 554.40
	if g == fo || rf.Replayed || rg.PublicNo != "Grab "+no || rf.PublicNo != "FP "+no || rg.Payout+rf.Payout != 55440 ||
		rf.Total != 37600 || rf.AmountCheck != "ok" {
		t.Fatalf("two platforms, one number: %+v / %+v", rg, rf)
	}
	// pushed again on foodpanda: its own order
	again, err := a.PushOrder(ctx, f.partner, inF, nil)
	noErr(t, err)
	if again.OrderID != rf.OrderID || !again.Replayed {
		t.Fatalf("foodpanda again: %+v", again)
	}
	// the number alone is not guessed
	_, err = a.PushedOrder(ctx, f.partner, app.PushRef{No: no})
	wantCode(t, err, "PLATFORM_NEEDED")
	_, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no}, "顾客取消", nil)
	wantCode(t, err, "PLATFORM_NEEDED")
	// foodpanda cancels its own; Grab's stays
	r, err := a.PushCancel(ctx, f.partner, app.PushRef{No: no, Platform: "FP"}, "顾客取消", nil)
	noErr(t, err)
	checked(t, "foodpanda 取消", fo)
	checked(t, "Grab 不受影响", g)
	if r.OrderID != rf.OrderID || r.Status != "cancelled" {
		t.Fatalf("foodpanda cancelled: %+v", r)
	}
	r, err = a.PushedOrder(ctx, f.partner, app.PushRef{No: no, Platform: "grab"})
	noErr(t, err)
	if r.OrderID != rg.OrderID || r.Status != "accepted" || r.Payout != 27720 {
		t.Fatalf("Grab's after foodpanda's cancel: %+v", r)
	}
	_, err = a.PushedOrder(ctx, f.partner, app.PushRef{No: no, Platform: "nope"})
	wantCode(t, err, "VALIDATION")
	// a number one platform gave is found without saying which
	solo := uniq("GF-")
	r, err = a.PushOrder(ctx, f.partner, f.kfs1(solo, 37600), nil)
	noErr(t, err)
	r2, err := a.PushedOrder(ctx, f.partner, app.PushRef{No: solo})
	noErr(t, err)
	if r2.OrderID != r.OrderID {
		t.Fatalf("one platform's number: %+v", r2)
	}
}

// Row 72 (E-4): the store stopped selling on Grab, or Grab is off: its
// pushes are refused as staff typing one are; paused still takes them.
func TestReviewA8647bPushToPlatformOff(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	c, m := 3000, 2000
	_, err := a.SaveBranchPlatforms(ctx, f.s.branchID, 0, []app.BranchPlatformInput{{PlatformID: f.grab, Enabled: false,
		ShopRef: f.shop, OwnCommission: &c, OwnMarkup: &m, RoundStep: 100}})
	noErr(t, err)
	st, err := a.PartnerShopStatus(ctx, f.partner, app.ShopRef{Ref: f.shop})
	noErr(t, err)
	if st["status"] != "paused" {
		t.Fatalf("status %v", st)
	}
	no := uniq("GF-")
	_, err = a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	wantCode(t, err, "PLATFORM_OFF")
	if n := liveOrdersWithNo(t, f.s.branchID, no); n != 0 {
		t.Fatalf("%d orders made on a platform turned off", n)
	}
	_, err = a.SaveBranchPlatforms(ctx, f.s.branchID, 0, []app.BranchPlatformInput{{PlatformID: f.grab, Enabled: true,
		ShopRef: f.shop, OwnCommission: &c, OwnMarkup: &m, RoundStep: 100}})
	noErr(t, err)
	// the platform's administrators turn Grab off
	_, err = a.DB.Exec(ctx, `UPDATE delivery_platforms SET active=false WHERE id=$1`, f.grab)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE delivery_platforms SET active=true WHERE id=$1`, f.grab)
	})
	_, err = a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	wantCode(t, err, "PLATFORM_OFF")
	_, err = a.DB.Exec(ctx, `UPDATE delivery_platforms SET active=true WHERE id=$1`, f.grab)
	noErr(t, err)
	// paused for a while: taken (§7.8)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused=true WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused=false WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	checked(t, "暂停接单照收", pushedOrder(t, r.OrderID))
	if r.Total != 37600 {
		t.Fatalf("paused: %+v", r)
	}
}

// Row 73 (C2-2, KF6, sample KF-S5): an add-on makes the key's percentage off
// at checkout take off more: the growth counts against its cap, over it the
// add-on is refused.
func TestReviewA8647bAddonDiscountCounts(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET price = CASE id WHEN $1 THEN 12000 ELSE 18000 END WHERE id IN ($1, $2)`, s.tea, s.water)
	noErr(t, err)
	key, keyID := moneyKey(t, s.branchID, 500000) // ₱5,000.00 a day
	_, phone := customer(t)
	both := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}
	o, err := s.placeAs(t, phone, "pickup", both, false, nil)
	noErr(t, err)
	o, err = a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	checked(t, "KF-S5 300.00", o.ID)
	// KF-S5 1: half off 300.00 = 150.00 off, 150.00 to pay; counted 150.00
	o, err = a.SetOrderAdjustExpect(ctx, o.ID, 0, app.Adjust{PercentBP: 5000, Reason: "老客"}, i64(15000), key)
	noErr(t, err)
	checked(t, "KF-S5 密钥打5折", o.ID)
	if o.Totals.Total != 15000 || o.Totals.StaffDiscount != 15000 {
		t.Fatalf("KF-S5 1: total %d off %d, hand-worked 15000, 15000", o.Totals.Total, o.Totals.StaffDiscount)
	}
	if by, _ := movedToday(t, keyID); by[app.MoveDiscount] != 15000 {
		t.Fatalf("KF-S5 1 moved %v, hand-worked 15000", by)
	}
	// KF-S5 2: 60 more waters, 10,800.00: 11,100.00 half off = 5,550.00 off,
	// 5,400.00 more; 150.00 + 5,400.00 > 5,000.00: refused, nothing added
	sixty := app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 60}}}
	_, err = a.StaffAddon(ctx, o.ID, uniq("k"), sixty, key)
	wantCode(t, err, "API_MONEY_CAP")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	checked(t, "KF-S5 超上限加单被拒", o.ID)
	if o.Totals.Total != 15000 || len(o.Items) != 2 {
		t.Fatalf("KF-S5 2 refused: total %d, %d lines", o.Totals.Total, len(o.Items))
	}
	if _, all := movedToday(t, keyID); all != 15000 {
		t.Fatalf("KF-S5 2 moved %d, hand-worked 15000", all)
	}
	// KF-S5 3: the cap at ₱10,000.00: added, the 5,400.00 counted
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money_caps = '{"PHP": 1000000}' WHERE id=$1`, keyID)
	noErr(t, err)
	res, err := a.StaffAddon(ctx, o.ID, uniq("k"), sixty, key)
	noErr(t, err)
	o = res.Order
	checked(t, "KF-S5 加单 60 瓶水", o.ID)
	if o.Totals.Subtotal != 1110000 || o.Totals.StaffDiscount != 555000 || o.Totals.Total != 555000 {
		t.Fatalf("KF-S5 3: %+v, hand-worked 1110000, 555000 off, 555000", o.Totals)
	}
	if by, _ := movedToday(t, keyID); by[app.MoveDiscount] != 555000 {
		t.Fatalf("KF-S5 3 moved %v, hand-worked 15000 + 540000 = 555000", by)
	}
	// KF-S5 4: the same half off again: nothing more
	o, err = a.SetOrderAdjustExpect(ctx, o.ID, 0, app.Adjust{PercentBP: 5000, Reason: "老客"}, i64(555000), key)
	noErr(t, err)
	checked(t, "KF-S5 同样的折扣再设", o.ID)
	if by, _ := movedToday(t, keyID); by[app.MoveDiscount] != 555000 {
		t.Fatalf("KF-S5 4 moved %v, hand-worked 555000", by)
	}
	// KF-S5 5: a person adds a water: 11,280.00 half off = 5,640.00, not counted
	res, err = a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	noErr(t, err)
	checked(t, "KF-S5 店员加单", res.Order.ID)
	if res.Order.Totals.Total != 564000 {
		t.Fatalf("KF-S5 5 total %d, hand-worked 564000", res.Order.Totals.Total)
	}
	if _, all := movedToday(t, keyID); all != 555000 {
		t.Fatalf("KF-S5 5 moved %d, hand-worked 555000", all)
	}

	// a key without 动钱 adds to an order with no discount: no money; to one
	// with a percentage off: refused (money_off)
	plain, plainID := moneyKey(t, s.branchID, 500000)
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money=false WHERE id=$1`, plainID)
	noErr(t, err)
	b, err := s.placeAs(t, phone, "pickup", both, false, nil)
	noErr(t, err)
	b, err = a.Accept(ctx, b.ID, 0, s.staff)
	noErr(t, err)
	res, err = a.StaffAddon(ctx, b.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, plain)
	noErr(t, err)
	checked(t, "无折扣的单加单", b.ID)
	if res.Order.Totals.Total != 48000 {
		t.Fatalf("no discount: total %d, hand-worked 48000", res.Order.Totals.Total)
	}
	_, err = a.SetOrderAdjustExpect(ctx, b.ID, 0, app.Adjust{PercentBP: 5000, Reason: "老客"}, i64(24000), s.staff)
	noErr(t, err)
	_, err = a.StaffAddon(ctx, b.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, plain)
	wantCode(t, err, "KEY_NOT_ALLOWED")
	checked(t, "没开动钱的密钥加单被拒", b.ID)
	if _, all := movedToday(t, plainID); all != 0 {
		t.Fatalf("a key without 动钱 moved %d", all)
	}
	walletClean(t)
}

// Row 74 (C-2, C2-3, KF6): the store moved to Thailand, its money is baht
// now; a key's refund of an order in pesos counts in pesos against its peso
// cap. A key with no baht cap may still move nothing in baht.
func TestReviewA8647bKeyMovesInTheOrdersCurrency(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET price = CASE id WHEN $1 THEN 12000 ELSE 18000 END WHERE id IN ($1, $2)`, s.tea, s.water)
	noErr(t, err)
	key, keyID := moneyKey(t, s.branchID, 500000) // pesos only
	_, phone := customer(t)
	both := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}
	o, err := s.placeAs(t, phone, "pickup", both, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	checked(t, "PHP 300.00", o.ID)
	bangkok := app.LocationInput{Lat: 13.7563, Lng: 100.5018, Address: "Bangkok", Region: &app.Region{CountryCode: "TH", Country: "Thailand"}}
	b, err := a.SaveLocation(ctx, s.branchID, bangkok)
	noErr(t, err)
	if b.Currency != "THB" || o.Currency != "PHP" {
		t.Fatalf("moved: the store in %s, the order in %s", b.Currency, o.Currency)
	}
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "tea").ID, 1), Reason: "凉了", ReasonKind: "store",
		Method: "cash", Expect: i64(12000), IdemKey: "open:K:c2"}, key)
	noErr(t, err)
	checked(t, "C-2 密钥退 PHP 订单", o.ID)
	var cur string
	var amount int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT currency, amount FROM api_money_moves WHERE key_id=$1 AND order_id=$2`, keyID, o.ID).Scan(&cur, &amount))
	if cur != "PHP" || amount != 12000 {
		t.Fatalf("C-2 counted %s %d, want PHP 12000", cur, amount)
	}

	// C2-3: a baht order, a person gives 10% off; the key with no baht cap
	// gives the same (0 more) and takes it off (0): both go; more is refused
	t2, err := s.placeAs(t, phone, "pickup", both, false, nil)
	noErr(t, err)
	t2, err = a.Accept(ctx, t2.ID, 0, s.staff)
	noErr(t, err)
	if t2.Currency != "THB" {
		t.Fatalf("the new order in %s", t2.Currency)
	}
	t2, err = a.SetOrderAdjustExpect(ctx, t2.ID, 0, app.Adjust{PercentBP: 9000, Reason: "老客"}, i64(27000), s.staff)
	noErr(t, err)
	checked(t, "C2-3 店员 9 折", t2.ID)
	t2, err = a.SetOrderAdjustExpect(ctx, t2.ID, 0, app.Adjust{PercentBP: 9000, Reason: "老客"}, i64(27000), key)
	noErr(t, err)
	checked(t, "C2-3 密钥再给同样的", t2.ID)
	t2, err = a.SetOrderAdjustExpect(ctx, t2.ID, 0, app.Adjust{}, i64(30000), key)
	noErr(t, err)
	checked(t, "C2-3 密钥拿掉折扣", t2.ID)
	if t2.Totals.Total != 30000 {
		t.Fatalf("C2-3 taken off: total %d", t2.Totals.Total)
	}
	_, err = a.SetOrderAdjustExpect(ctx, t2.ID, 0, app.Adjust{PercentBP: 9000, Reason: "老客"}, i64(27000), key)
	wantCode(t, err, "API_MONEY_CAP")
	checked(t, "C2-3 没设泰铢上限", t2.ID)
	var baht int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM api_money_moves WHERE key_id=$1 AND currency='THB'`, keyID).Scan(&baht))
	if baht != 0 {
		t.Fatalf("C2-3 counted %d baht", baht)
	}
	walletClean(t)
}

// catalogWatch is a pushing store whose partner listens, with what tells
// it: tell makes whatever changed so far quiet for 30 s and lets it go (the
// time it was told before goes back as far), then nothing is waiting.
type catalogWatch struct {
	f *pushFixture
	p *app.OpenPartner
}

func newCatalogWatch(t *testing.T) *catalogWatch {
	t.Helper()
	f := newPushStore(t, "auto")
	w := &catalogWatch{f: f, p: f.listen(t, "auto")}
	w.tell(t)
	return w
}

func (w *catalogWatch) tell(t *testing.T) {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET catalog_changed_at = now() - interval '31 seconds',
		catalog_told_at = CASE WHEN catalog_told_at IS NULL THEN NULL ELSE now() - interval '1 minute' END
		WHERE partner_id=$1 AND shop_ref=$2 AND catalog_seq > catalog_told_seq`, w.p.ID, w.f.shop)
	noErr(t, err)
	_, err = a.PartnerCatalogDue(ctx)
	noErr(t, err)
	for _, d := range takeMine(t, w.p.ID) {
		noErr(t, a.PartnerCallbackDone(ctx, d, app.DeliveryResult{OK: true, Code: 200}))
	}
}

func (w *catalogWatch) price(t *testing.T, item int64) int64 {
	t.Helper()
	c, err := testApp.PartnerCatalog(context.Background(), w.p, app.ShopRef{Ref: w.f.shop}, "")
	noErr(t, err)
	for _, cat := range c.Categories {
		for _, it := range cat.Items {
			if it.ID == item {
				return it.Price
			}
		}
	}
	t.Fatalf("item %d not in the catalog", item)
	return 0
}

// Row 75 (F-1, KF1, sample KF-S6): the shop is on Grab's own markup, and
// Grab's goes from 0 to 5%: its catalog changed, the partner is told.
func TestReviewA8647bPlatformMarkupTold(t *testing.T) {
	w := newCatalogWatch(t)
	f, p := w.f, w.p
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET markup_bp = NULL WHERE partner_id=$1 AND shop_ref=$2`, p.ID, f.shop)
	noErr(t, err)
	w.tell(t)
	if c := w.price(t, f.s.chicken); c != 16900 {
		t.Fatalf("KF-S6 at Grab's 0%%: %d", c)
	}
	mark := lastCallback(callbacksOf(t, p.ID, 0))
	_, err = a.DB.Exec(ctx, `UPDATE delivery_platforms SET markup_bp = 500 WHERE id=$1`, f.grab)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE delivery_platforms SET markup_bp = 0 WHERE id=$1`, f.grab)
	})
	// 169.00 × 1.05 = 177.45 → 177.00
	if c := w.price(t, f.s.chicken); c != 17700 {
		t.Fatalf("KF-S6 at Grab's 5%%: %d, hand-worked 17700", c)
	}
	w.tell(t)
	if l := callbacksOf(t, p.ID, mark); cbTypes(l) != "catalog.changed" {
		t.Fatalf("KF-S6 Grab's markup changed: told %q", cbTypes(l))
	}
	// a shop with a markup of its own is not touched
	_, err = a.DB.Exec(ctx, `UPDATE branch_platforms SET markup_bp = 2000 WHERE partner_id=$1 AND shop_ref=$2`, p.ID, f.shop)
	noErr(t, err)
	w.tell(t)
	mark = lastCallback(callbacksOf(t, p.ID, 0))
	_, err = a.DB.Exec(ctx, `UPDATE delivery_platforms SET markup_bp = 0 WHERE id=$1`, f.grab)
	noErr(t, err)
	w.tell(t)
	if l := callbacksOf(t, p.ID, mark); len(l) != 0 {
		t.Fatalf("KF-S6 a shop with its own markup told %q", cbTypes(l))
	}
}

// Row 76 (F-2, KF1, sample KF-S7): an earlier change is due; a transaction
// that changes the chicken to 174.00 starts, the earlier change is told
// meanwhile, then it commits: 174.00 × 1.2 = 208.80 → 209.00 is still told.
func TestReviewA8647bLateCatalogChangeTold(t *testing.T) {
	w := newCatalogWatch(t)
	f, p := w.f, w.p
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET description = description || ' ' WHERE id=$1`, f.s.water)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branch_platforms SET catalog_changed_at = now() - interval '31 seconds',
		catalog_told_at = CASE WHEN catalog_told_at IS NULL THEN NULL ELSE now() - interval '1 minute' END
		WHERE partner_id=$1 AND shop_ref=$2`, p.ID, f.shop)
	noErr(t, err)
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1`)
	noErr(t, err)
	time.Sleep(300 * time.Millisecond)
	w.tell(t) // the earlier change, while the transaction is open
	_, err = tx.Exec(ctx, `UPDATE menu_items SET price = 17400 WHERE id=$1`, f.s.chicken)
	noErr(t, err)
	noErr(t, tx.Commit(ctx))
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE menu_items SET price = 16900 WHERE id=$1`, f.s.chicken)
	})
	var changed, told time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT catalog_changed_at, catalog_told_at FROM branch_platforms WHERE partner_id=$1 AND shop_ref=$2`,
		p.ID, f.shop).Scan(&changed, &told))
	if !changed.Before(told) {
		t.Fatalf("KF-S7 set up: changed %v is not before told %v", changed, told)
	}
	if c := w.price(t, f.s.chicken); c != 20900 {
		t.Fatalf("KF-S7 chicken at 174.00 × 1.2: %d, hand-worked 20900", c)
	}
	// 30 s on
	mark := lastCallback(callbacksOf(t, p.ID, 0))
	_, err = a.DB.Exec(ctx, `UPDATE branch_platforms SET catalog_changed_at = catalog_changed_at - interval '31 seconds',
		catalog_told_at = catalog_told_at - interval '31 seconds' WHERE partner_id=$1 AND shop_ref=$2`, p.ID, f.shop)
	noErr(t, err)
	_, err = a.PartnerCatalogDue(ctx)
	noErr(t, err)
	if l := callbacksOf(t, p.ID, mark); cbTypes(l) != "catalog.changed" {
		t.Fatalf("KF-S7 the change committed after the partner was told: %q", cbTypes(l))
	}
}
