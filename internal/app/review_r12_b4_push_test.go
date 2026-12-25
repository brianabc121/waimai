package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Code review R12 (main d70f746), batch 4: orders the platforms push, the
// open API's exports and the keys' reminders (docs/reviews/R12-d70f746.md §7.4).

// Two changes of the address that cross on the way: the later one said what
// the order had already, and the earlier one, coming after it, does not go
// over it.
func TestReviewR12B4AddressChangesCross(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	f.storeDelivers(t)
	no := uniq("KN-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs9(no), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	t0 := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	at := func(min int) *time.Time { x := t0.Add(time.Duration(min) * time.Minute); return &x }
	unit := func(u string, when *time.Time) *app.PushResult {
		t.Helper()
		r, err := a.PushChangeDelivery(ctx, f.partner, app.PushRef{No: no}, app.PushDeliveryChange{
			Address: &app.PushAddressChange{Unit: sp(u)}, OccurredAt: when}, nil)
		noErr(t, err)
		return r
	}
	if r := unit("12F-B", at(2)); r.Ignored { // back to what it was: nothing to change
		t.Fatalf("the later one: %+v", r)
	}
	if r := unit("15C", at(1)); !r.Ignored {
		t.Fatalf("the earlier one, late, was made: %+v", r)
	}
	checked(t, "两次改地址反着到", id)
	var kept string
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_unit FROM orders WHERE id=$1`, id).Scan(&kept))
	if kept != "12F-B" {
		t.Fatalf("the rider goes to %q", kept)
	}
	// and one said later still is made
	if r := unit("16A", at(3)); r.Ignored {
		t.Fatalf("a later one: %+v", r)
	}
}

// A line the platform did not touch is left alone, whatever became of our
// menu since: its option renamed, the line matched to an item by staff. One
// it did touch is made anew, though our item of it is another one now.
func TestReviewR12B4ReplaceGoesByThePlatformsWords(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	f.storeDelivers(t)
	no := uniq("KR-")
	in := f.kfs10(no)
	in.Items[0].Options = []app.PushOption{{Code: "S2", Name: "大份"}}
	in.Items[0].Note = "少冰"
	in.Items[1] = app.PushLine{LineRef: "L2", Ref: uniq("g-"), Name: "桂花糕", Qty: 1, UnitPrice: i64p(9000),
		Options: []app.PushOption{{Name: "加热"}}}
	r, err := a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "推单", id)
	kitchen := func() string {
		t.Helper()
		var s string
		noErr(t, a.DB.QueryRow(ctx, `SELECT string_agg(id || ':' || qty || ':' || prep_status, ' ' ORDER BY id) FROM order_items WHERE order_id=$1`, id).Scan(&s))
		return s
	}
	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	made := kitchen()
	// the owner renames the option (the menu saved gives it a new number as
	// well), staff match the cake's line to the water
	_, err = a.DB.Exec(ctx, `UPDATE options SET name='特大份', name_en='XL', code='S9' WHERE group_id IN (SELECT id FROM option_groups WHERE item_id=$1)`, f.s.chicken)
	noErr(t, err)
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT brand_id FROM orders WHERE id=$1`, id).Scan(&brand))
	m, err := a.MatchPlatformItem(ctx, ownerUser(t, f.s.ownerName), f.s.branchID, app.PlatformMatchInput{BrandID: brand, PlatformID: f.grab,
		Ref: in.Items[1].Ref, ItemID: f.s.water})
	noErr(t, err)
	if m.Lines != 1 {
		t.Fatalf("matched %+v", m)
	}
	// version 2 changes the store's offer only: 30.00 to 20.00
	change := func(rev int, promo, paid int64, items ...app.PushLine) {
		t.Helper()
		c := f.kfs10(no)
		c.Items, c.MerchantPromo, c.CustomerPaid = items, promo, i64p(paid)
		c.Delivery = &app.PushDelivery{By: "store", Fee: i64p(4900)}
		_, err := a.PushReplace(ctx, f.partner, app.PushRef{No: no}, app.PushReplaceInput{PushInput: c, Revision: rev, Reason: "改单"}, nil)
		noErr(t, err)
		checked(t, fmt.Sprintf("改单第 %d 版", rev), id)
	}
	change(2, 2000, 33900, in.Items...)
	if now := kitchen(); now != made {
		t.Fatalf("an offer alone made the kitchen's lines %s, they were %s", now, made)
	}
	// the option's price only says what it was, and the order they come in
	// says nothing
	again := in.Items[0]
	again.Options = []app.PushOption{{Code: " S2 ", Name: "大份", Qty: 1, Price: 500}}
	change(3, 2000, 33900, again, in.Items[1])
	if now := kitchen(); now != made {
		t.Fatalf("the same choices said again: %s, were %s", now, made)
	}
	// the tea goes off the menu; the customer wants no ice now: made anew
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET archived=true WHERE id=$1`, f.s.chicken)
	noErr(t, err)
	noIce := in.Items[0]
	noIce.Note = "去冰"
	change(4, 2000, 33900, noIce, in.Items[1])
	var notes string
	noErr(t, a.DB.QueryRow(ctx, `SELECT string_agg(note, '|' ORDER BY id) FROM order_items i JOIN platform_push_lines l ON l.order_item_id = i.id
		WHERE i.order_id=$1 AND i.prep_status <> 'cancelled' AND l.line_ref = 'L1'`, id).Scan(&notes))
	if !strings.Contains(notes, "去冰") || strings.Contains(notes, "少冰") {
		t.Fatalf("the kitchen reads %q", notes)
	}
}

// 2 pushed, 3 by the second version (the third an add-on line), the store
// takes one off the first line; the platform says 2: that is what the order
// has already, nothing more comes off.
func TestReviewR12B4StoresOwnVoidCountsOnce(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	f.storeDelivers(t)
	no := uniq("KR-")
	in := f.kfs10(no)
	in.Items = []app.PushLine{tea(2, 12000)}
	in.CustomerPaid = i64p(23900) // 240.00 − 30.00 − 20.00 + 49.00
	r, err := a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "推单 2 杯", id)
	change := func(rev, qty int, paid int64) {
		t.Helper()
		c := in
		c.Items, c.CustomerPaid = []app.PushLine{tea(qty, 12000)}, i64p(paid)
		c.Delivery = &app.PushDelivery{By: "store", Fee: i64p(4900)}
		_, err := a.PushReplace(ctx, f.partner, app.PushRef{No: no}, app.PushReplaceInput{PushInput: c, Revision: rev, Reason: "改数量"}, nil)
		noErr(t, err)
		checked(t, fmt.Sprintf("改成 %d 杯", qty), id)
	}
	live := func() (n int, total int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(i.qty), 0), o.total FROM orders o LEFT JOIN order_items i ON i.order_id=o.id
			AND i.prep_status <> 'cancelled' WHERE o.id=$1 GROUP BY o.id`, id).Scan(&n, &total))
		return n, total
	}
	change(2, 3, 35900)
	var first int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT min(id) FROM order_items WHERE order_id=$1`, id).Scan(&first))
	_, err = a.VoidLine(ctx, first, app.VoidInput{Qty: 1, Reason: "少了一杯", ReasonKind: "store"}, f.s.staff, true)
	noErr(t, err)
	checked(t, "店里退 1 杯", id)
	// 240.00 − 30.00 × 240 / 360 (the store's own void leaves its offer in
	// proportion) − 20.00 + 49.00 = 249.00
	if n, total := live(); n != 2 || total != 24900 {
		t.Fatalf("after the store's own: %d for %d, hand-worked 24900", n, total)
	}
	change(3, 2, 23900)
	if n, total := live(); n != 2 || total != 23900 {
		t.Fatalf("the platform says 2: %d on the order for %d, hand-worked 23900", n, total)
	}
	// down to one: one more comes off, the piece added last
	change(4, 1, 11900)
	if n, total := live(); n != 1 || total != 11900 {
		t.Fatalf("the platform says 1: %d for %d, hand-worked 11900", n, total)
	}
	var said int
	noErr(t, a.DB.QueryRow(ctx, `SELECT sum(qty) FROM platform_push_lines WHERE order_id=$1`, id).Scan(&said))
	if said != 1 {
		t.Fatalf("the platform's lines add up to %d", said)
	}
}

// KF-S13: staff typed the order in as one the platform's rider comes for;
// the push says the store delivers it. The order becomes the store's to
// deliver, with its address and the fee.
func TestReviewR12B4TypedOrderBecomesTheStoresToDeliver(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	noErr(t, a.SetStoreDelivery(ctx, ownerUser(t, f.s.ownerName), f.s.branchID, 0, f.grab, true))
	typedIn := func(no string) *app.Order {
		t.Helper()
		o, err := a.PlacePlatformOrder(ctx, f.s.branchID, f.s.staff, uniq("k"), app.PlatformOrderInput{PlatformID: f.grab, PlatformNo: no, CustomerName: "Ann",
			Items:         []app.StaffLine{{ItemID: f.s.chicken, Qty: 2, OptionIDs: []int64{f.s.spiceMild}}, {ItemID: f.s.water, Qty: 1}},
			MerchantPromo: 5000, PlatformPromo: 2000})
		noErr(t, err)
		return o
	}
	push := func(no string) app.PushInput {
		in := f.kfs1(no, 42100)
		in.Delivery = f.kfs9(no).Delivery
		return in
	}
	no := uniq("G-")
	typed := typedIn(no)
	checked(t, "KF-S13 店员先手录", typed.ID)
	_, err := a.ReadyAll(ctx, typed.ID, 1, f.s.staff)
	noErr(t, err)
	checked(t, "KF-S13 做好等平台骑手", typed.ID)
	// 372.00 + 49.00 = 421.00; receivable 441.00; commission 117.60 as it
	// was (the fee is no part of its base), payout 323.40
	r, err := a.PushOrder(ctx, f.partner, push(no), nil)
	noErr(t, err)
	checked(t, "KF-S13 平台推来说由商家配送", typed.ID)
	if pushedOrder(t, r.OrderID) != typed.ID || !r.TypedFirst || r.Total != 42100 || r.OurTotal != 42100 || r.AmountCheck != "ok" ||
		r.Commission != 11760 || r.Payout != 32340 || r.Delivery.By != "store" || r.Delivery.Fee != 4900 || r.Delivery.Status != "waiting" ||
		r.Delivery.DeliverBy == nil {
		t.Fatalf("KF-S13 %+v", r)
	}
	o, err := a.GetOrder(ctx, typed.ID)
	noErr(t, err)
	if o.ServiceType != "delivery" || o.FulfillmentStatus != "awaiting_handoff" || o.AddressLine != "Ayala Ave 6789, Makati" ||
		o.AddressUnit != "12F-B" || o.CustomerName != "Juan Dela Cruz" || o.CustomerPhoneRaw != "+63 2 8888 0142" || o.ContactPin != "5521" {
		t.Fatalf("KF-S13 the desk's order: %s %s %q %q %q %q %q", o.ServiceType, o.FulfillmentStatus, o.AddressLine, o.AddressUnit,
			o.CustomerName, o.CustomerPhoneRaw, o.ContactPin)
	}
	// a rider of the store's takes it, and the platform's change of the
	// address finds it
	_, err = a.AssignRider(ctx, typed.ID, f.s.rider1, f.s.staff)
	noErr(t, err)
	r, err = a.PushChangeDelivery(ctx, f.partner, app.PushRef{No: no}, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("15C")}}, nil)
	noErr(t, err)
	checked(t, "KF-S13 平台再改门牌", typed.ID)
	if r.Ignored || r.Total != 42100 {
		t.Fatalf("KF-S13 the address changed after: %+v", r)
	}

	// one the platform's rider took already stays as staff typed it
	no = uniq("G-")
	typed = typedIn(no)
	_, err = a.ReadyAll(ctx, typed.ID, 1, f.s.staff)
	noErr(t, err)
	_, err = a.StaffHandoff(ctx, typed.ID, f.s.staff)
	noErr(t, err)
	r, err = a.PushOrder(ctx, f.partner, push(no), nil)
	noErr(t, err)
	checked(t, "KF-S13 已经被取走的", typed.ID)
	if r.Total != 37200 || r.Delivery.By != "platform" || r.AmountCheck != "mismatch" {
		t.Fatalf("KF-S13 taken already: %+v", r)
	}
}

// An export that takes its server down each time is given up like any other
// that cannot be made; one the server let go of on its way down loses no try.
func TestReviewR12B4ExportsGivenUp(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `DELETE FROM open_exports WHERE status='pending'`)
	noErr(t, err)
	e, err := a.NewOpenExport(ctx, s.branchID, 0, "bills", "2026-01-01", "2026-01-31", "")
	noErr(t, err)
	id := e.ID
	claim := func() *app.OpenExport {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE open_exports SET locked_until = now() - interval '1 second' WHERE id=$1 AND locked_until IS NOT NULL`, id)
		noErr(t, err)
		e, err := a.ClaimOpenExport(ctx)
		noErr(t, err)
		return e
	}
	// let go of twice by servers going down: still its first try
	for i := 0; i < 2; i++ {
		if e = claim(); e == nil || e.Attempts != 1 {
			t.Fatalf("taken %+v", e)
		}
		noErr(t, a.ReleaseOpenExport(ctx, e))
	}
	for try := 1; try <= 3; try++ {
		if e = claim(); e == nil || e.ID != id || e.Attempts != try {
			t.Fatalf("try %d: %+v", try, e)
		}
	}
	if e = claim(); e != nil {
		t.Fatalf("taken a fourth time: %+v", e)
	}
	e, err = a.OpenExportByID(ctx, s.branchID, id)
	noErr(t, err)
	if e.Status != "failed" || e.DoneAt == nil {
		t.Fatalf("it is %+v", e)
	}
	// 366 days, both counted, and no more
	e, err = a.NewOpenExport(ctx, s.branchID, 0, "bills", "2025-01-01", "2026-01-01", "")
	noErr(t, err)
	// not left waiting: the next to build the exports would make it too
	_, err = a.DB.Exec(ctx, `DELETE FROM open_exports WHERE id=$1`, e.ID)
	noErr(t, err)
	_, err = a.NewOpenExport(ctx, s.branchID, 0, "bills", "2025-01-01", "2026-01-02", "")
	wantCode(t, err, "RANGE_TOO_LONG")
	_, err = a.Bills(ctx, s.branchID, nil, "2025-01-01", "2026-01-01", "")
	noErr(t, err)
	if _, err = a.Bills(ctx, s.branchID, nil, "2025-01-01", "2026-01-02", ""); err == nil {
		t.Fatal("a bill of 367 days")
	}
}

// A reminder that could not be sent is sent at the next look, and keeps none
// of the others back.
func TestReviewR12B4KeyReminderNotLost(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	var told []string
	fail := ""
	old := a.SendTap
	a.SendTap = func(from, to, kind, text, ex string, send func() error) error {
		if fail != "" && strings.Contains(text, "「"+fail+"」") {
			return errors.New("the database blinked")
		}
		if strings.HasPrefix(text, "开放接口：密钥") {
			told = append(told, text)
		}
		return send()
	}
	t.Cleanup(func() { a.SendTap = old })
	var names []string
	for i := 0; i < 3; i++ {
		s := newStore(t, false)
		u := ownerUser(t, s.ownerName)
		u.TwoStep = true
		k, _, err := a.CreateOpenKey(ctx, u, s.branchID, app.OpenKeyInput{Name: uniq("快到期"), BranchIDs: []int64{s.branchID},
			Perms: []string{"order.view"}, Password: "password1"})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE api_keys SET expires_at = now() + make_interval(days => $2), last_used_at=now() WHERE id=$1`, k.ID, 5+i)
		noErr(t, err)
		names = append(names, k.Name)
	}
	heard := func(name string) int {
		n := 0
		for _, x := range told {
			if strings.Contains(x, "「"+name+"」") {
				n++
			}
		}
		return n
	}
	fail = names[0]
	if _, err := a.RemindOpenKeys(ctx); err == nil {
		t.Fatal("the failure was not said")
	}
	if heard(names[0]) != 0 || heard(names[1]) != 1 || heard(names[2]) != 1 {
		t.Fatalf("told %v", told)
	}
	fail = ""
	for i := 0; i < 2; i++ {
		_, err := a.RemindOpenKeys(ctx)
		noErr(t, err)
	}
	if heard(names[0]) != 1 || heard(names[1]) != 1 || heard(names[2]) != 1 {
		t.Fatalf("told at the next looks: %v", told)
	}
}

// Two changes of the platform's, the desk had the first of them on screen:
// "seen" is said of that one, the second is still red. A delivery that
// failed is said as failed in both lists, not as still on its way.
func TestReviewR12B4SeenIsWhatWasShown(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	f.storeDelivers(t)
	no := uniq("KV-")
	in := f.kfs10(no)
	r, err := a.PushOrder(ctx, f.partner, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	in.Note = "少糖"
	_, err = a.PushReplace(ctx, f.partner, app.PushRef{No: no}, app.PushReplaceInput{PushInput: in, Revision: 2, Reason: "改备注"}, nil)
	noErr(t, err)
	shown := mustOrder(t, id).Platform.Push.Revision
	in.Note = "少糖，多冰"
	_, err = a.PushReplace(ctx, f.partner, app.PushRef{No: no}, app.PushReplaceInput{PushInput: in, Revision: 3, Reason: "又改备注"}, nil)
	noErr(t, err)
	o, err := a.PlatformRevisionSeen(ctx, id, shown, f.s.staff)
	noErr(t, err)
	if pu := o.Platform.Push; shown != 2 || pu.RevisionSeen != 2 || pu.Revision != 3 {
		t.Fatalf("seen up to %d of %d, the desk was shown %d", pu.RevisionSeen, pu.Revision, shown)
	}
	o, err = a.PlatformRevisionSeen(ctx, id, 99, f.s.staff) // no further than there is
	noErr(t, err)
	if o.Platform.Push.RevisionSeen != 3 {
		t.Fatalf("seen: %+v", o.Platform.Push)
	}
	checked(t, "改了两次备注", id)

	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	_, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	o = mustOrder(t, id)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	_, err = a.RiderFail(ctx, o.Delivery.ID, f.s.rider1, app.FailInput{Code: "address"})
	noErr(t, err)
	rows, _, _, err := a.PlatformPushes(ctx, f.s.branchID, "", "", "")
	noErr(t, err)
	if len(rows) != 1 || rows[0].Status != "delivery_failed" {
		t.Fatalf("the store's list: %s", toJSON(t, rows))
	}
	list, _, err := a.AdminPushes(ctx, app.AdminPushFilter{PartnerID: f.partner.ID, Since: time.Now().Add(-time.Hour)})
	noErr(t, err)
	if len(list) != 1 || list[0].Status != "delivery_failed" {
		t.Fatalf("the platform's list: %s", toJSON(t, list))
	}
	checked(t, "没送到", id)
}
