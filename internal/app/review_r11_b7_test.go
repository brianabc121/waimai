package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Review 21f1e0c (R11), batch 7: the rest of the server. Each test is the
// case its finding gives, failing before the fix. None of them changes how
// a price or a balance is worked out.

// B01-2: a name of 21 Chinese characters is 63 bytes: the page, which
// counts letters, took it and the server, which counted bytes, did not.
func TestReviewR11B7CouponNameCountsLetters(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	name := strings.Repeat("券", 21)
	_, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: name, Kind: app.CouponStoreFree, Value: 500,
		ValidDays: 7, Source: "manual"}, s.staff)
	noErr(t, err)
	_, err = a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: strings.Repeat("券", 61), Kind: app.CouponStoreFree,
		Value: 500, ValidDays: 7, Source: "manual"}, s.staff)
	wantCode(t, err, "VALIDATION")
}

// B01-4, B01-9: the reminder of a coupon about to run out names the brand
// that gave it (by its English name in English), and a platform coupon of
// one province says so instead of "any store on the platform".
func TestReviewR11B7CouponReminderSaysWhose(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	cust, _ := customer(t)
	brands, err := a.ListBrands(ctx, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE brands SET name='好吃党', name_en='Tasty Party' WHERE id=$1`, brands[0].ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET name='某某餐饮管理有限公司' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	mine := s.give(t, cust, app.CouponStoreFree, 2000, 0, 30)
	_, err = a.DB.Exec(ctx, `UPDATE customer_coupons SET brand_id=$2,
		issued_at = now() - interval '28 days', expires_at = now() + interval '2 days' WHERE id=$1`, mine, brands[0].ID)
	noErr(t, err)
	plat := s.give(t, cust, app.CouponPlatformFree, 500, 0, 30)
	_, err = a.DB.Exec(ctx, `UPDATE customer_coupons SET country='Philippines', province='Cebu',
		issued_at = now() - interval '28 days', expires_at = now() + interval '2 days' WHERE id=$1`, plat)
	noErr(t, err)
	_, err = a.RemindExpiringCoupons(ctx)
	noErr(t, err)
	rows, err := a.DB.Query(ctx, `SELECT body, body_en FROM customer_messages WHERE customer_id=$1 AND kind='wallet' ORDER BY id`, cust)
	noErr(t, err)
	var got []string
	for rows.Next() {
		var zh, en string
		noErr(t, rows.Scan(&zh, &en))
		got = append(got, zh+" / "+en)
	}
	rows.Close()
	want := map[string]bool{"好吃党 / Tasty Party": true, "限Philippines Cebu店铺使用 / Stores in Philippines Cebu": true}
	if len(got) != 2 || !want[got[0]] || !want[got[1]] || got[0] == got[1] {
		t.Fatalf("the reminders say %q", got)
	}
}

// B01-6: a country whose stores were all deleted is not one with stores.
// B01-10: the platform cannot stop the one method a store takes: it takes
// neither cash nor cards, and could take no payment at all.
func TestReviewR11B7PayMethodsLookAtStores(t *testing.T) {
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	// two countries of this test's own
	const gone, only = "XQ", "XR"
	clean := func() {
		_, _ = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE country_code IN ($1,$2)`, gone, only)
		_, _ = a.DB.Exec(ctx, `DELETE FROM pay_channels WHERE country IN ($1,$2)`, gone, only)
	}
	clean()
	t.Cleanup(clean)

	old := newStore(t, false)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, deleted_at=now() WHERE id=$1`, old.branchID, gone)
	noErr(t, err)
	list, err := a.PayCountries(ctx)
	noErr(t, err)
	for _, c := range list {
		if c.Country == gone {
			t.Fatalf("a country with deleted stores only is listed: %+v", c)
		}
	}

	s := newStore(t, false)
	id, err := a.SavePayChannel(ctx, admin, 0, app.PayChannelInput{Country: only, Name: "OnlyPay", Active: true})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, pay_settings='{"cash": false, "card": false, "off": []}' WHERE id=$1`,
		s.branchID, only)
	noErr(t, err)
	_, err = a.SavePayChannel(ctx, admin, id, app.PayChannelInput{Country: only, Name: "OnlyPay", Active: false})
	wantCode(t, err, "PAY_ONLY")
	var active bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT active FROM pay_channels WHERE id=$1`, id).Scan(&active))
	if !active {
		t.Fatal("the method was stopped all the same")
	}
	// with another way to pay it can be stopped
	_, err = a.DB.Exec(ctx, `UPDATE branches SET pay_settings='{"cash": true, "card": false, "off": []}' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.SavePayChannel(ctx, admin, id, app.PayChannelInput{Country: only, Name: "OnlyPay", Active: false})
	noErr(t, err)
}

// B12b…B16-1: someone of two warehouses weighs again a parcel that is in
// the second: it stays there. It moved to the first of their post.
// B12b…B16-11: a sheet of theirs has to say which of the two.
// B12b…B16-2: a partner's search at the desk was a fault every time.
func TestReviewR11B7ParcelDeskOfTwoWarehouses(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newParcelShop(t)
	c := s.join(t, "Ivy")
	w2, err := a.SaveParcelWarehouse(ctx, s.branchID, 0, app.ParcelWarehouse{Name: "义乌仓", Phone: "13900000000",
		Region: "浙江省义乌市", Address: "稠州路 2 号", Active: true}, s.owner)
	noErr(t, err)
	both := []int64{s.wh, w2.ID}
	tracking := uniq("YT")
	in, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: tracking, WarehouseID: w2.ID, Mark: c.mark, WeightG: 1200, Keep: both}, s.staff)
	noErr(t, err)
	if in.WarehouseID != w2.ID {
		t.Fatalf("taken in to %d, want the one named %d", in.WarehouseID, w2.ID)
	}
	again, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: tracking, WeightG: 1250, Keep: both}, s.staff)
	noErr(t, err)
	if again.WarehouseID != w2.ID || again.WeightG == nil || *again.WeightG != 1250 {
		t.Fatalf("weighed again: warehouse %d (want %d), %v g", again.WarehouseID, w2.ID, again.WeightG)
	}

	file := sheetOf(t, []any{"快递单号 Tracking", "唛头 Mark", "重量(kg) Weight"}, []any{uniq("ZT"), c.mark, 1})
	sc := app.ParcelScope{Warehouse: true, WarehouseIDs: both}
	_, err = a.ImportInbound(ctx, s.branchID, sc, 0, file, false, s.staff)
	wantCode(t, err, "VALIDATION")
	read, err := a.ImportInbound(ctx, s.branchID, sc, w2.ID, file, false, s.staff)
	noErr(t, err)
	if len(read.Rows) != 1 {
		t.Fatalf("the sheet read: %+v", read)
	}

	partner := app.ParcelScope{Warehouse: true, WarehouseIDs: []int64{w2.ID}, Partner: true}
	desk, err := a.DeskParcels(ctx, s.branchID, app.DeskFilter{Q: tracking, Scope: partner})
	noErr(t, err)
	if len(desk) != 1 || desk[0].ID != in.ID {
		t.Fatalf("a partner's search by tracking number: %+v", desk)
	}
	// and still not by a customer's number
	desk, err = a.DeskParcels(ctx, s.branchID, app.DeskFilter{Q: c.phone[len(c.phone)-6:], Scope: partner})
	noErr(t, err)
	if len(desk) != 0 {
		t.Fatalf("a partner found a parcel by phone: %+v", desk)
	}
	if orders, err := a.ParcelOrdersAs(ctx, s.branchID, partner, "", "P-"); err != nil {
		t.Fatalf("a partner's search of the shipments: %v (%d)", err, len(orders))
	}
}

// B12b…B16-14: no new price for a shipment of a warehouse closed since.
// B12b…B16-17: the address a member copies to the seller has the
// warehouse's extension.
func TestReviewR11B7ParcelWarehouseClosedAndExtension(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newParcelShop(t)
	w, err := a.SaveParcelWarehouse(ctx, s.branchID, s.wh, app.ParcelWarehouse{Name: "广州白云仓", Phone: "075512345678", PhoneExt: "12",
		Region: "广东省广州市白云区", Address: "白云大道 1 号", Active: true}, s.owner)
	noErr(t, err)
	if w.PhoneExt != "12" {
		t.Fatalf("the warehouse: %+v", w)
	}
	_, other := customer(t)
	me, err := a.JoinParcel(ctx, s.slug, "", other, "Kim")
	noErr(t, err)
	c := s.join(t, "Jo")
	if len(me.Addresses) != 1 || me.Addresses[0].PhoneExt != "12" || !strings.HasSuffix(me.Addresses[0].Phone, " 转 12") ||
		!strings.Contains(me.Addresses[0].Full, "转 12") {
		t.Fatalf("the address to copy: %+v", me.Addresses)
	}

	p := s.stored(t, c, 5000, 0, 0)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point}, s.staff)
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 5000, L: 60, W: 50, H: 40}}}, s.staff)
	noErr(t, err)
	checked(t, "packed", o.ID)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET quote_until = now() - interval '1 minute' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_warehouses SET active=false WHERE id=$1`, s.wh)
	noErr(t, err)
	_, err = a.Requote(ctx, o.ID, s.staff)
	wantCode(t, err, "LINE_CLOSED")
	checked(t, "not quoted again", o.ID)
}

// B05…B08-3: a row pasted with its own unit word ("ctn"), put by hand to a
// stock item in the store's unit: the next paste of that row knows both. The
// unit picked was kept for the name with no unit word, and never used again.
func TestReviewR11B7PastedUnitRemembered(t *testing.T) {
	a, ctx := need(t), context.Background()
	b := buying(t)
	sup := b.supplier(t, app.SupplierInput{Name: "饮料行", Terms: "cash"})
	name := uniq("Coke ")
	rows := []app.InvoiceReadLine{{Name: name, Qty: "5", Unit: "ctn"}}
	got, err := a.PasteRows(ctx, b.branchID, &sup, rows)
	noErr(t, err)
	if got[0].StockItemID != 0 {
		t.Fatalf("a name never seen was put to %d", got[0].StockItemID)
	}
	noErr(t, a.RememberPasteNames(ctx, b.branchID, &sup, []app.PasteName{{Name: name, StockItemID: b.ids["milk"], UnitID: &b.box, UnitText: "ctn"}}))
	got, err = a.PasteRows(ctx, b.branchID, &sup, rows)
	noErr(t, err)
	if got[0].StockItemID != b.ids["milk"] || got[0].UnitID == nil || *got[0].UnitID != b.box || got[0].UnitQty != 5000 {
		t.Fatalf("pasted again: item %d unit %v qty %d; want the milk, by the box, 5 of them", got[0].StockItemID, got[0].UnitID, got[0].UnitQty)
	}
}

// B09…B12a-9: a brand of its own has the takeout page only: its look of the
// dine-in pages is refused, and the store's is what guests at a table get
// whichever brand they came by.
func TestReviewR11B7BrandLookIsTakeoutOnly(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	other, err := a.CreateBrand(ctx, s.branchID, app.Actor{Type: "staff"}, app.BrandInput{Name: "第二品牌", Code: strings.ToUpper(uniq("B"))[:6], Delivery: true})
	noErr(t, err)
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, other.ID, "delivery", app.ThemeLook{Theme: "classic", Preset: "violet"}))
	for _, ch := range []string{"qr", "ipad"} {
		wantCode(t, a.SaveThemeDraft(ctx, s.branchID, other.ID, ch, app.ThemeLook{Theme: "classic", Preset: "violet"}), "VALIDATION")
		wantCode(t, a.PublishTheme(ctx, s.branchID, other.ID, ch, s.staff), "VALIDATION")
	}
}

// B09…B12a-12: the readings counted for pictures taken out of an import
// are dropped once no day counts them.
func TestReviewR11B7VisionSpentPurged(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	_, err := a.DB.Exec(ctx, `INSERT INTO menu_vision_spent (branch_id, readings, spent_at) VALUES
		($1, 2, now() - interval '3 days'), ($1, 1, now() - interval '30 hours'), ($1, 4, now() - interval '1 hour')`, s.branchID)
	noErr(t, err)
	n, err := a.PurgeVisionSpent(ctx)
	noErr(t, err)
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_vision_spent WHERE branch_id=$1`, s.branchID).Scan(&left))
	if n < 1 || left != 2 {
		t.Fatalf("dropped %d, %d left of this store's; want the one of three days ago gone, two left", n, left)
	}
}

// B12b…B16-10: the booking settings saved with the minutes only: the step
// and the three counts left out are the defaults, not a refusal.
func TestReviewR11B7BookingSetupCountsLeftOut(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	set, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.SlotMin, set.Settings.AheadDays, set.Settings.MaxFuture, set.Settings.NoShows = 0, 0, 0, 0
	noErr(t, a.SaveBookingSetup(ctx, s.branchID, *set, s.staff))
	got, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	if g := got.Settings; g.SlotMin != 15 || g.AheadDays != 30 || g.MaxFuture != 3 || g.NoShows != 2 {
		t.Fatalf("left out: step %d, %d days ahead, %d to come, %d missed; want 15, 30, 3, 2", g.SlotMin, g.AheadDays, g.MaxFuture, g.NoShows)
	}
	// what is out of range is still refused
	set.Settings.AheadDays = 400
	wantCode(t, a.SaveBookingSetup(ctx, s.branchID, *set, s.staff), "VALIDATION")
}

// B28…B30-5: a store's own domain the hourly look found, saved once by the
// platform for its note, is still looked at: pointed elsewhere it stops
// serving the store. It had become "put to use by hand" by that save.
func TestReviewR11B7DomainSavedIsStillLookedAt(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	s := newStore(t, true)
	admin := adminActor(t)
	own := word("shop") + ".example.test"
	d, err := a.AddDomain(ctx, s.branchID, app.DomainInput{Kind: "own", Domain: own})
	noErr(t, err)
	a.LookupCNAME = func(context.Context, string) (string, error) { return d.Target + ".", nil }
	due := func() {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE branch_domains SET checked_at = now() - interval '2 hours' WHERE id=$1`, d.ID)
		noErr(t, err)
		_, err = a.CheckDomains(ctx)
		noErr(t, err)
	}
	due()
	site, err := a.SiteFor(ctx, own)
	noErr(t, err)
	if site.Store == nil || site.Store.Slug != s.slug {
		t.Fatalf("the domain found by the look does not serve the store: %+v", site)
	}
	_, err = a.AdminUpdateDomain(ctx, admin, d.ID, app.AdminDomainInput{Status: "active", AdminNote: "店主来问过"})
	noErr(t, err)
	a.LookupCNAME = func(_ context.Context, host string) (string, error) { return "elsewhere.example.net.", nil }
	due()
	site, err = a.SiteFor(ctx, own)
	noErr(t, err)
	if site.Store != nil {
		t.Fatal("a domain pointed elsewhere still serves the store: the save for its note made it the platform's word")
	}
}

// B28…B30-6: the extension typed with the phone of an application to open
// a store is kept.
func TestReviewR11B7ApplicationKeepsExtension(t *testing.T) {
	a, ctx := need(t), context.Background()
	id, err := a.SubmitLead(ctx, app.LeadInput{StoreName: uniq("分机店"), ContactName: "陈", CountryCode: "PH", Country: "Philippines",
		Phone: "(02) 8123 4567 ext 12", City: "Manila", Agree: true})
	noErr(t, err)
	var ph, ext string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone, phone_ext FROM merchant_applications WHERE id=$1`, id).Scan(&ph, &ext))
	if ph != "+63281234567" || ext != "12" {
		t.Fatalf("kept %q ext %q; want +63281234567 and 12", ph, ext)
	}
}

// B31+B32-8: "fixed" sent again with the same key (the answer was lost on
// the way) is the same answer, not a 409: the breakdown is closed already.
func TestReviewR11B7TroubleFixedSentAgain(t *testing.T) {
	f := newJJTrip(t)
	ctx, a := context.Background(), mapsOn()
	f.trouble(t)
	key := uniq("k")
	first, err := a.TroubleFixed(ctx, f.rider1, key)
	noErr(t, err)
	again, err := a.TroubleFixed(ctx, f.rider1, key)
	noErr(t, err)
	if first.Status != "fixed" || again.ID != first.ID || again.Status != "fixed" {
		t.Fatalf("sent again: %+v, first %+v", again, first)
	}
	// with another key there is nothing to fix
	if _, err := a.TroubleFixed(ctx, f.rider1, uniq("k")); err == nil {
		t.Fatal("fixed twice")
	}
}

// B40-12: the notes of an order saved are kept though who sent it is gone.
func TestReviewR11B7NotesKeptAfterTheRequestIsGone(t *testing.T) {
	a := need(t)
	s := newStore(t, false)
	chen := person(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	a.RememberNotes(gone, app.NoteOwnerStaff, chen.ID, s.branchID, []app.NoteEntry{{Field: app.MemOrder, Text: "放保安亭"}})
	m, err := a.NoteMemory(context.Background(), app.NoteOwnerStaff, chen.ID)
	noErr(t, err)
	if texts(m.Order) != "[放保安亭×1]" {
		t.Fatalf("kept: %s", texts(m.Order))
	}
}

// M3-1: a booking under a forced one may give time back (clocked off early,
// done sooner); it still may not be put over the forced one anew.
func TestReviewR11B7BusyUnderForcedMayShrink(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	who, err := a.SaveServiceStaff(ctx, s.branchID, 0, app.ServiceStaffInput{Name: "Mali", Online: true}, s.staff)
	noErr(t, err)
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO service_busy (branch_id, staff_id, during, kind)
		VALUES ($1, $2, tstzrange('2030-01-07 10:00+08', '2030-01-07 12:00+08'), 'lock') RETURNING id`, s.branchID, who).Scan(&id))
	// forced over it, as the desk's "arrange anyway"
	_, err = a.DB.Exec(ctx, `INSERT INTO service_busy (branch_id, staff_id, during, kind, forced)
		VALUES ($1, $2, tstzrange('2030-01-07 11:00+08', '2030-01-07 13:00+08'), 'lock', true)`, s.branchID, who)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE service_busy SET during = tstzrange('2030-01-07 10:00+08', '2030-01-07 11:30+08') WHERE id=$1`, id)
	if err != nil {
		t.Fatalf("giving back the last half hour: %v", err)
	}
	// longer again, over the forced one: still refused
	_, err = a.DB.Exec(ctx, `UPDATE service_busy SET during = tstzrange('2030-01-07 10:00+08', '2030-01-07 12:30+08') WHERE id=$1`, id)
	if err == nil {
		t.Fatal("made longer over a forced booking")
	}
}

// M3-2: order.delivery_failed says why an outside courier brought it back.
// Its delivery task went when the order was handed over, and the event's
// fail_code was ”.
func TestReviewR11B7CourierFailEventSaysWhy(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	// someone listens: events are written for a merchant with a key
	openKeyFor(t, p.store)
	oe := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	checked(t, "packed", oe.ID)
	oe, err := withCourier(t, a, oe.ID, 30000, "Mark", 9000, p.staff)
	noErr(t, err)
	checked(t, "with the courier", oe.ID)
	oe, err = a.CourierFail(ctx, oe.ID, app.CourierFailInput{Code: "refused", Reason: "不要了"}, p.staff)
	noErr(t, err)
	checked(t, "brought back", oe.ID)
	var code string
	noErr(t, a.DB.QueryRow(ctx, `SELECT previous->>'fail_code' FROM open_events WHERE type='order.delivery_failed' AND object_id=$1
		ORDER BY id DESC LIMIT 1`, oe.ID).Scan(&code))
	if code != "refused" {
		t.Fatalf("the event's fail_code is %q, want refused", code)
	}
	walletClean(t)
}

// M3-5: a brand's code is no other merchant's store code either. A store
// whose main brand is an outlet of a chain brand carries the chain's code
// in brands and keeps its own outside them: another merchant's new brand
// could take it.
func TestReviewR11B7BrandCodeIsNoOtherStoreCode(t *testing.T) {
	a, ctx := need(t), context.Background()
	s, other := newStore(t, false), newStore(t, false)
	chain, own := brandCode("C"), brandCode("Z")
	// the other merchant's store: an outlet of its chain brand, its own code beside
	var cb int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chain_brands (merchant_id, name, code, slug)
		VALUES ((SELECT merchant_id FROM branches WHERE id=$1), '连锁', $2, lower($2)) RETURNING id`, other.branchID, chain).Scan(&cb))
	_, err := a.DB.Exec(ctx, `UPDATE brands SET chain_brand_id=$2, code=$3 WHERE branch_id=$1 AND is_main`, other.branchID, cb, chain)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET store_code=$2 WHERE id=$1`, other.branchID, own)
	noErr(t, err)
	var kept string
	noErr(t, a.DB.QueryRow(ctx, `SELECT code FROM brands WHERE branch_id=$1 AND is_main`, other.branchID).Scan(&kept))
	if kept != chain {
		t.Fatalf("the outlet's brand carries %q, want the chain's %q", kept, chain)
	}
	// a second brand of this merchant's with that store's code
	_, err = a.CreateBrand(ctx, s.branchID, app.Actor{Type: "staff"}, app.BrandInput{Name: "第二品牌", Code: own, Delivery: true})
	if err == nil {
		t.Fatal("a brand took the code of another merchant's store")
	}
	// the code of its own merchant's store it may carry: the store's code follows its main brand's
	mine := brandCode("M")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET store_code=$2 WHERE id=$1`, s.branchID, mine)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT code FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&kept))
	if kept != mine {
		t.Fatalf("this store's main brand carries %q, want its store's %q", kept, mine)
	}
}

// The comparison (a follow-up of the review): a line by volume cannot be
// priced from a weight alone. Its least box is a "from" price, after the
// estimates however low it is; with the sides given it is an estimate like
// the others. Hand-worked: sea 3,000 g × 95.00 ÷ 1000 = 285.00; air 300.00 +
// 3 × 120.00 = 660.00; by volume the least 0.10 m³ × 1,000.00 = 100.00.
func TestReviewR11B7CompareFromPrice(t *testing.T) {
	a, ctx := need(t), context.Background()
	shipCountry(t, "QY")
	s := shipShop(t, "QY")
	low := s.bigPln
	low.CbmPrice = 100000
	_, err := a.SaveParcelLine(ctx, s.branchID, s.bulky, app.ParcelLine{WarehouseID: s.wh, Name: "海运大件", Mode: "sea", DaysMin: 7,
		DaysMax: 10, Customs: "包清关", Goods: []string{"general", "bulky"}, Plan: low, Active: true}, s.owner)
	noErr(t, err)
	l, err := a.ShipCompare(ctx, app.ShipQuery{Country: "QY", WeightG: 2500, Sort: "price"})
	noErr(t, err)
	want := []string{s.slug + "/海运普货", s.slug + "/空运普货", s.slug + "/海运大件"}
	if got := offerKeys(l); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("by price, a weight only: %v, want %v", got, want)
	}
	if o := offerOf(t, l, s.slug, "海运大件"); !o.From || o.Total != 10000 {
		t.Fatalf("by volume without a size: from %v, %d; hand-worked a from price of 100.00", o.From, o.Total)
	}
	// nor is it where "by sea, from" starts (LB8)
	if m := l.Modes[1]; m.Mode != "sea" || m.Lines != 2 || m.Price == nil || *m.Price != 28500 {
		t.Fatalf("by sea %+v, hand-worked from 285.00", m)
	}
	if o := offerOf(t, l, s.slug, "海运普货"); o.From || o.Total != 28500 {
		t.Fatalf("by weight: from %v, %d; hand-worked 285.00", o.From, o.Total)
	}
	// 50 × 40 × 30 cm = 0.06 m³, the least 0.10 m³: 100.00, an estimate now and the lowest
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QY", WeightG: 2500, L: 50, W: 40, H: 30, Sort: "price"})
	noErr(t, err)
	if o := l.Offers[0]; o.Line.Name != "海运大件" || o.From || o.Total != 10000 {
		t.Fatalf("with the sides: first %s from %v %d; hand-worked 海运大件 100.00", o.Line.Name, o.From, o.Total)
	}
	if m := l.Modes[1]; m.Price == nil || *m.Price != 10000 {
		t.Fatalf("by sea with the sides %+v, hand-worked from 100.00", m)
	}
}

// slowDraw is a media worker whose pictures take a while, or that is away.
type slowDraw struct {
	media.Worker
	wait time.Duration
	away error
}

func (s slowDraw) Picture(ctx context.Context, in []byte) (*media.Picture, error) {
	if s.away != nil {
		return nil, s.away
	}
	select {
	case <-time.After(s.wait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.Worker.Picture(ctx, in)
}

// B28…B30-2: a picture that is not drawn in the time a picture has is that
// link's (IMAGE_LINK, the save says which), not a fault of the server; the
// drawing has a time of its own, apart from the other site's.
// B28…B30-9: with the media worker away the links not begun are not fetched.
func TestReviewR11B7ImageLinkTimes(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	srv, asked := picServer(t)
	cat := mustCategory(t, s.branchID)
	save := func(name string, photos ...string) error {
		_, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: name, Price: 100, ImageURL: photos[0], Photos: photos})
		return err
	}
	real := a.MediaWorker()
	// the other site has 2 seconds, the drawing 50 ms: a drawing of 400 ms is too slow
	t.Cleanup(app.SetImageLinkWaits(2*time.Second, 50*time.Millisecond))
	back := a.SetMedia(slowDraw{Worker: real, wait: 400 * time.Millisecond})
	wantCode(t, save("slow", srv.URL+"/slow.png"), "IMAGE_LINK")
	back()
	// the link took its time; the drawing still has all of its own
	app.SetImageLinkWaits(300*time.Millisecond, 2*time.Second)
	back = a.SetMedia(slowDraw{Worker: real, wait: 400 * time.Millisecond})
	noErr(t, save("in time", srv.URL+"/intime.png"))
	back()

	// the media worker away: this server's fault, and the rest is left
	back = a.SetMedia(slowDraw{Worker: real, away: errors.New("the media worker is away")})
	defer back()
	before := asked.Load()
	var links []string
	for i := 0; i < 8; i++ {
		links = append(links, fmt.Sprintf("%s/many-%d.png", srv.URL, i))
	}
	err := save("many", links...)
	var ae *app.Error
	if err == nil || errors.As(err, &ae) {
		t.Fatalf("the media worker away: %v; want a fault of the server, not of a link or of what was sent", err)
	}
	if n := asked.Load() - before; n < 1 || n > 6 {
		t.Fatalf("%d of 8 links fetched; want those begun at once (6) at most, the rest left after the first failure", n)
	}
}
