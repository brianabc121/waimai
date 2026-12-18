package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Changing the place of a parcel order and of a home visit
// (docs/ORDER_EDIT_DESIGN.md §9, batch 2 below; PRICING_CHECK.md GZ11,
// GZ12, samples GZ-S10, GZ-S11; BALANCE_CHECK.md B-S56): the place is
// found on the map in one of the store's areas and pays that area's fee
// for coming, never one typed; every money step checked.

// gzParcel is S54's forwarder in Manila (PHP, no tax) delivering in three
// areas: Quezon 150.00, Makati 200.00, Pasay 100.00, with a second pickup
// point.
type gzParcel struct {
	*parcelShop
	quezon, makati, pasay app.LatLng
	point2                int64
}

func newGZParcel(t *testing.T) *gzParcel {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := &gzParcel{parcelShop: newParcelShop(t)}
	at := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Ongpin St",
		Region: &app.Region{CountryCode: "PH"}})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Quezon", Fee: 15000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "Makati", Fee: 20000, Active: true, Polygon: box(3000, 0, 6000, 3000)})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "Pasay", Fee: 10000, Active: true, Polygon: box(0, 3000, 3000, 6000)})
	noErr(t, err)
	s.quezon, s.makati, s.pasay = m(1000, 1000), m(4000, 1000), m(1000, 4000)
	p, err := a.SaveParcelPoint(ctx, s.branchID, 0, app.ParcelPoint{Name: "奎松自提点", Address: "9 Timog Ave", KeepDays: 7,
		Active: true}, s.owner)
	noErr(t, err)
	s.point2 = p.ID
	return s
}

// box2kg packs one box of 2,000 g, 30 × 20 × 10 cm (by volume 1 kg): on
// the air line 300.00 + 2 × 120.00 = 540.00.
func (s *gzParcel) box2kg(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	o, err := testApp.PackShipment(context.Background(), s.branchID, o.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 2000, L: 30,
		W: 20, H: 10}}}, s.staff)
	noErr(t, err)
	return o
}

// GZ-S10 (GZ11, JY11, P1, P6): a parcel delivered to the door, paid at the
// store, moved to a dearer and then a cheaper area before it goes out; a
// pickup moved to another point by its customer.
func TestPricingSampleGZS10_ParcelAddress(t *testing.T) {
	s := newGZParcel(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Dan")
	p := s.stored(t, c, 2000, 0, 1)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "delivery", Address: "12 Kalayaan Ave", Lat: &s.quezon[0], Lng: &s.quezon[1], Source: "wechat"}, s.staff)
	noErr(t, err)
	o := s.shipment(t, placed.AccessToken)
	wantTotal(t, "asked", o, 15000)
	checked(t, "GZ-S10 asked, the home fee alone", o.ID)

	// what can change: who gets it and the place; not its note or time, no point
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Why != "" || w.Fields[app.FieldAddress] != "" || w.Fields[app.FieldPhone] != "" || w.Fields[app.FieldNote] != "parcel" ||
		w.Fields[app.FieldTime] != "parcel" || !w.MapZone || w.FeeTyped || len(w.Zones) != 3 {
		t.Fatalf("window %+v", w)
	}
	if _, has := w.Fields[app.FieldPoint]; has {
		t.Fatalf("a parcel to the door has a pickup point: %+v", w.Fields)
	}

	o = s.box2kg(t, o)
	wantTotal(t, "quoted", o, 69000)
	checked(t, "GZ-S10 quoted 540.00 + 150.00", o.ID)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.AmountReceived == nil || *o.AmountReceived != 69000 {
		t.Fatalf("paid at the store: %s %v", o.PaymentStatus, o.AmountReceived)
	}
	checked(t, "GZ-S10 paid 690.00 in cash", o.ID)

	// the fee follows the area: none is typed, none outside every area
	fee := int64(18000)
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(s.makati, "Makati Tower", &fee), s.staff)
	wantCode(t, err, "VALIDATION")
	far := m(20000, 20000)
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(far, "Far away", nil), s.staff)
	if d := errDetails(t, err, "OUT_OF_ZONE"); d["fee_typed"] != nil {
		t.Fatalf("a parcel outside the areas asks for a typed fee: %v", d)
	}
	noLat := "No pin St"
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressLine: &noLat, Reason: "call"}, s.staff)
	wantCode(t, err, "OUT_OF_ZONE")

	// (a) Makati: 540 + 200 = 740.00, unpaid again, 50.00 to collect (P1)
	q, err := a.QuoteOrderDetails(ctx, o.ID, moveIn(s.makati, "Makati Tower", nil))
	noErr(t, err)
	if mo := q.Money; mo == nil || mo.ZoneFrom != "Quezon" || mo.ZoneTo != "Makati" || mo.FeeFrom != 15000 || mo.FeeTo != 20000 ||
		mo.TotalFrom != 69000 || mo.TotalTo != 74000 || mo.CollectFrom != 0 || mo.CollectTo != 5000 || mo.MinOrder != 0 || mo.Short != 0 {
		t.Fatalf("quote (a) %+v", q.Money)
	}
	in := moveIn(s.makati, "Makati Tower", nil)
	in.ExpectedTotal = i64(74000)
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), in, s.staff)
	noErr(t, err)
	if o.Totals.Total != 74000 || o.Totals.DeliveryFee != 20000 || o.PaymentStatus != "unpaid" || o.ZoneName != "Makati" ||
		*o.AmountReceived != 69000 {
		t.Fatalf("(a) total %d fee %d %s zone %q received %d; hand-worked 740.00, 200.00, unpaid, Makati, 690.00", o.Totals.Total,
			o.Totals.DeliveryFee, o.PaymentStatus, o.ZoneName, *o.AmountReceived)
	}
	if k, d := lastMoney(t, o.ID); k != "address" || d != 5000 {
		t.Fatalf("(a) ledger %s %d, hand-worked address +50.00", k, d)
	}
	checked(t, "GZ-S10 (a) to Makati", o.ID)

	// (b) Pasay: 540 + 100 = 640.00, paid again, 50.00 paid beyond it (P6)
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), moveIn(s.pasay, "Pasay Rotonda", nil), s.staff)
	noErr(t, err)
	if o.Totals.Total != 64000 || o.PaymentStatus != "paid" || o.Overpaid != 5000 {
		t.Fatalf("(b) total %d %s overpaid %d; hand-worked 640.00, paid, 50.00", o.Totals.Total, o.PaymentStatus, o.Overpaid)
	}
	if k, d := lastMoney(t, o.ID); k != "address" || d != -10000 {
		t.Fatalf("(b) ledger %s %d, hand-worked address −100.00", k, d)
	}
	checked(t, "GZ-S10 (b) to Pasay", o.ID)

	// the boxes arrive and wait for a rider: the place still changes, in
	// the same area at the fee it has (GZ2)
	o = s.ship(t, o, s.air)
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), moveIn(m(1200, 4200), "Pasay Bay", nil), s.staff)
	noErr(t, err)
	if o.Totals.Total != 64000 || o.AddressLine != "Pasay Bay" {
		t.Fatalf("same area: total %d %q", o.Totals.Total, o.AddressLine)
	}
	checked(t, "GZ-S10 same area, nothing moves", o.ID)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	// out for delivery: the place stays, the unit still changes
	w, err = a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "sent_out" || w.Fields[app.FieldUnit] != "" {
		t.Fatalf("out for delivery %+v", w.Fields)
	}
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(s.quezon, "Back home", nil), s.staff)
	wantCode(t, err, "EDIT_CLOSED")
	unit := "Unit 5B"
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), app.OrderDetailsInput{AddressUnit: &unit, Reason: "message"}, s.staff)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" || o.Overpaid != 5000 {
		t.Fatalf("delivered: %s %s overpaid %d", o.FulfillmentStatus, o.PaymentStatus, o.Overpaid)
	}
	checked(t, "GZ-S10 delivered, 50.00 to give back", o.ID)

	// (c) a pickup: its customer moves it to the other point; nothing moves
	p2 := s.stored(t, c, 2000, 0, 1)
	pp, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p2}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	po := s.box2kg(t, s.shipment(t, pp.AccessToken))
	wantTotal(t, "(c) quoted", po, 54000)
	checked(t, "GZ-S10 (c) quoted", po.ID)
	ce, err := a.CustomerEditWindow(ctx, pp.AccessToken, c.phone)
	noErr(t, err)
	if ce.Mode != "direct" || ce.Fields[app.FieldPoint] != "" || ce.Fields[app.FieldAddress] != "not_delivery" || len(ce.Points) != 2 ||
		ce.PointID == nil || *ce.PointID != s.point || ce.Left != app.CustomerEditLimit {
		t.Fatalf("(c) the customer's window %+v", ce)
	}
	r, err := a.CustomerEditDetails(ctx, pp.AccessToken, c.phone, uniq("k"), app.CustomerDetailsInput{PointID: &s.point2})
	noErr(t, err)
	po = r.Order
	if r.Mode != "direct" || po.Parcel.Point == nil || po.Parcel.Point.ID != s.point2 || po.Totals.Total != 54000 || po.Totals.DeliveryFee != 0 {
		t.Fatalf("(c) moved: %s point %+v total %d fee %d", r.Mode, po.Parcel.Point, po.Totals.Total, po.Totals.DeliveryFee)
	}
	log, err := a.OrderChangeLog(ctx, po.ID)
	noErr(t, err)
	if len(log) == 0 || log[0].Change == nil || len(log[0].Change.Fields) != 1 || log[0].Change.Fields[0].From != "马尼拉自提点" ||
		log[0].Change.Fields[0].To != "奎松自提点" {
		t.Fatalf("(c) the log %+v", log)
	}
	checked(t, "GZ-S10 (c) another point, nothing moves", po.ID)
	// a point the store does not have, or the order's own, is no change
	other := int64(999999999)
	_, err = a.CustomerEditDetails(ctx, pp.AccessToken, c.phone, uniq("k"), app.CustomerDetailsInput{PointID: &other})
	wantCode(t, err, "VALIDATION")
	_, err = a.CustomerEditDetails(ctx, pp.AccessToken, c.phone, uniq("k"), app.CustomerDetailsInput{PointID: &s.point2})
	wantCode(t, err, "NOTHING_CHANGED")
	// once the boxes are at the point it stays there
	po, err = a.RecordParcelPay(ctx, s.branchID, po.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	po = s.ship(t, po, s.air)
	w, err = a.OrderEditWindow(ctx, po.ID)
	noErr(t, err)
	if w.Fields[app.FieldPoint] != "at_point" || len(w.Points) != 0 {
		t.Fatalf("(c) at the point %+v", w)
	}
	_, err = a.EditOrderDetails(ctx, po.ID, "", app.OrderDetailsInput{PointID: &s.point, Reason: "call"}, s.staff)
	wantCode(t, err, "EDIT_CLOSED")
	// a goods order has no point
	g := s.place(t, "pickup", s.cart())
	_, err = a.EditOrderDetails(ctx, g.ID, "", app.OrderDetailsInput{PointID: &s.point, Reason: "call"}, s.staff)
	if d := errDetails(t, err, "EDIT_CLOSED"); d["why"] != "no_point" {
		t.Fatalf("a goods order's point: %v", d)
	}
	walletClean(t)
}

// B-S56 (GZ11, P4, W9): a parcel paid from stored value; its customer moves
// it to a cheaper area themselves and what it no longer costs goes back to
// the stored value as it was used.
func TestBalanceSampleGZS10b_ParcelStoredBalance(t *testing.T) {
	s := newGZParcel(t)
	ctx, a := context.Background(), mapsOn()
	c := s.join(t, "Eve")
	office := s.saveAddress(t, c, "Office", s.makati)
	home := s.saveAddress(t, c, "Home", s.quezon)
	// pay 1,000 get 200: principal 1,000.00, bonus 200.00
	s.topupPaid(t, c.id, s.big, "cash")
	p := s.stored(t, c, 2000, 0, 1)
	pp, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "delivery", AddressID: office})
	noErr(t, err)
	o := s.box2kg(t, s.shipment(t, pp.AccessToken))
	wantTotal(t, "quoted", o, 74000)
	o, err = a.PayParcel(ctx, pp.AccessToken, c.phone, app.ParcelPayInput{UseBalance: true})
	noErr(t, err)
	// 740.00 from stored value: bonus ⌊74000 × 20000 ÷ 120000⌋ = 123.33, principal 616.67
	if o.PaymentStatus != "paid" || o.CreditPaid != 74000 || o.StoredPrincipalPaid != 61667 || o.StoredBonusPaid != 12333 {
		t.Fatalf("paid: %s %d = %d + %d; hand-worked paid, 740.00 = 616.67 + 123.33", o.PaymentStatus, o.CreditPaid,
			o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	if b := storedAt(t, c.id, s.branchID); b.Principal != 38333 || b.Bonus != 7667 {
		t.Fatalf("held after paying: %d + %d; hand-worked 383.33 + 76.67", b.Principal, b.Bonus)
	}
	checked(t, "B-S56 paid from stored value", o.ID)

	// the customer moves it home (Quezon): 540 + 150 = 690.00, 50.00 back:
	// principal ⌊5000 × 61667 ÷ 74000⌋ = 41.66, bonus 8.34
	q, err := a.QuoteCustomerDetails(ctx, pp.AccessToken, c.phone, app.CustomerDetailsInput{AddressID: &home})
	noErr(t, err)
	if q.Money == nil || q.Money.TotalTo != 69000 || q.Money.CreditBack != 5000 || q.Money.ZoneTo != "" {
		t.Fatalf("quote %+v", q.Money)
	}
	r, err := a.CustomerEditDetails(ctx, pp.AccessToken, c.phone, uniq("k"), app.CustomerDetailsInput{AddressID: &home,
		ExpectedTotal: i64(69000)})
	noErr(t, err)
	o = r.Order
	if r.Mode != "direct" || o.Totals.Total != 69000 || o.CreditPaid != 69000 || o.StoredPrincipalPaid != 57501 ||
		o.StoredBonusPaid != 11499 || o.Due != 0 || o.PaymentStatus != "paid" {
		t.Fatalf("moved: %s total %d paid %d = %d + %d due %d %s; hand-worked direct, 690.00 = 575.01 + 114.99, 0, paid", r.Mode,
			o.Totals.Total, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.Due, o.PaymentStatus)
	}
	if b := storedAt(t, c.id, s.branchID); b.Principal != 42499 || b.Bonus != 8501 {
		t.Fatalf("held after the move: %d + %d; hand-worked 424.99 + 85.01", b.Principal, b.Bonus)
	}
	checked(t, "B-S56 moved home by the customer", o.ID)
	walletClean(t)
}

// saveAddress is the customer's saved address at the pin.
func (s *gzParcel) saveAddress(t *testing.T, c parcelCustomer, name string, at app.LatLng) int64 {
	t.Helper()
	ad, err := testApp.SaveAddress(context.Background(), c.id, 0, app.AddressInput{ContactName: name, PlaceName: name + " Tower",
		Unit: "8F", Phone: c.phone, Lat: &at[0], Lng: &at[1]})
	noErr(t, err)
	return ad.ID
}

// GZ-S11 (GZ12, G7): a home visit moved to a dearer area, by staff and by
// its customer, with "900 off 80" and with "free home visit"; the place
// stays once someone set off, and the customer's own change ends ChangeMin
// before the start.
func TestPricingSampleGZS11_HomeVisitAddress(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), mapsOn()
	_, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "Z2", Fee: 15000, Active: true, Polygon: box(3000, 0, 6000, 3000)})
	noErr(t, err)
	z2 := m(4000, 1000)
	ad, err := a.SaveAddress(ctx, s.cust, 0, app.AddressInput{ContactName: "王女士", PlaceName: "Z2 Tower", Unit: "3F", Phone: s.phone,
		Lat: &z2[0], Lng: &z2[1]})
	noErr(t, err)
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满900减80", Kind: "amount_off", Threshold: 90000, Value: 8000})
	ann, bea := s.staff["Ann"], s.staff["Bea"]

	// (a) 3 hours with Ann: 1,150 − 80 + 100 = 1,170.00, tax 114.64; staff move it to Z2
	oa, err := s.bookAt(t, s.at(2, 10, 0), "home", s.at3(ann))
	noErr(t, err)
	if oa.Totals.Total != 117000 || oa.Totals.TaxAmount != 11464 {
		t.Fatalf("(a) booked %+v", oa.Totals)
	}
	checked(t, "GZ-S11 (a) booked", oa.ID)
	w, err := a.OrderEditWindow(ctx, oa.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "" || w.Fields[app.FieldTime] != "use_move" || !w.MapZone || len(w.Zones) != 2 {
		t.Fatalf("(a) window %+v", w)
	}
	fee := int64(12000)
	_, err = a.EditOrderDetails(ctx, oa.ID, "", moveIn(z2, "Z2 Tower", &fee), s.staff0())
	wantCode(t, err, "VALIDATION")
	_, err = a.EditOrderDetails(ctx, oa.ID, "", moveIn(s.far, "Far", nil), s.staff0())
	wantCode(t, err, "OUT_OF_ZONE")
	q, err := a.QuoteOrderDetails(ctx, oa.ID, moveIn(z2, "Z2 Tower", nil))
	noErr(t, err)
	if mo := q.Money; mo == nil || mo.FeeFrom != 10000 || mo.FeeTo != 15000 || mo.TotalFrom != 117000 || mo.TotalTo != 122000 ||
		mo.MinOrder != 0 || mo.Short != 0 {
		t.Fatalf("(a) quote %+v", q.Money)
	}
	oa, err = a.EditOrderDetails(ctx, oa.ID, uniq("k"), moveIn(z2, "Z2 Tower", nil), s.staff0())
	noErr(t, err)
	// 1,150 − 80 + 150 = 1,220.00; the fee is not taxed (C7): 114.64
	if oa.Totals.Total != 122000 || oa.Totals.TaxAmount != 11464 || oa.Totals.DeliveryFee != 15000 || oa.Totals.Discount != 8000 ||
		oa.ZoneName != "Z2" || oa.DestLat == nil || *oa.DestLat != z2[0] {
		t.Fatalf("(a) moved: %+v zone %q", oa.Totals, oa.ZoneName)
	}
	if k, d := lastMoney(t, oa.ID); k != "address" || d != 5000 {
		t.Fatalf("(a) ledger %s %d, hand-worked address +50.00", k, d)
	}
	checked(t, "GZ-S11 (a) moved to Z2 by staff", oa.ID)

	// once Ann set off the place stays
	noErr(t, a.HomeDepart(ctx, oa.ID, s.users["Ann"], s.staff0()))
	w, err = a.OrderEditWindow(ctx, oa.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "departed" || w.Fields[app.FieldUnit] != "departed" {
		t.Fatalf("(a) set off %+v", w.Fields)
	}
	_, err = a.EditOrderDetails(ctx, oa.ID, "", moveIn(s.home, "Back", nil), s.staff0())
	wantCode(t, err, "EDIT_CLOSED")

	// (b) 2 hours with Ann another day, 800 + 100 = 900.00; its customer
	// moves it to their Z2 address: 800 + 150 = 950.00, tax 85.71 (the fee
	// does not count towards 900)
	ob, err := s.bookAt(t, s.at(3, 10, 0), "home", s.at2(ann))
	noErr(t, err)
	if ob.Totals.Total != 90000 {
		t.Fatalf("(b) booked %+v", ob.Totals)
	}
	checked(t, "GZ-S11 (b) booked", ob.ID)
	token := s.tokens[ob.ID]
	ce, err := a.CustomerEditWindow(ctx, token, s.phone)
	noErr(t, err)
	if ce.Mode != "direct" || ce.Fields[app.FieldAddress] != "" || ce.Fields[app.FieldNote] != "accepted" ||
		ce.Fields[app.FieldTime] != "use_move" {
		t.Fatalf("(b) the customer's window %+v", ce)
	}
	r, err := a.CustomerEditDetails(ctx, token, s.phone, uniq("k"), app.CustomerDetailsInput{AddressID: &ad.ID, ExpectedTotal: i64(95000)})
	noErr(t, err)
	ob = r.Order
	if r.Mode != "direct" || ob.Totals.Total != 95000 || ob.Totals.TaxAmount != 8571 || ob.Totals.Discount != 0 ||
		ob.AddressUnit != "3F" || ob.Totals.DeliveryFee != 15000 {
		t.Fatalf("(b) moved: %s %+v unit %q", r.Mode, ob.Totals, ob.AddressUnit)
	}
	checked(t, "GZ-S11 (b) moved to Z2 by the customer", ob.ID)
	// a place outside the areas is not the customer's to pick
	_, err = a.CustomerEditDetails(ctx, token, s.phone, uniq("k"), app.CustomerDetailsInput{AddressID: &s.farway})
	wantCode(t, err, "OUT_OF_ZONE")

	// (c) "free home visit" too, 3 hours with Bea: 100.00 > 80.00, the fee
	// goes, 1,150.00, tax 123.21; in Z2 it takes the whole 150.00 off
	s.promo(t, app.PromotionInput{Scope: "service", Name: "免上门费", Kind: "free_delivery"})
	oc, err := s.bookAt(t, s.at(2, 10, 0), "home", s.at3(bea))
	noErr(t, err)
	if oc.Totals.Total != 115000 || oc.Totals.TaxAmount != 12321 {
		t.Fatalf("(c) booked %+v", oc.Totals)
	}
	checked(t, "GZ-S11 (c) booked", oc.ID)
	oc, err = a.EditOrderDetails(ctx, oc.ID, uniq("k"), moveIn(z2, "Z2 Tower", nil), s.staff0())
	noErr(t, err)
	if oc.Totals.Total != 115000 || oc.Totals.TaxAmount != 12321 || oc.Totals.DeliveryFee != 15000 || oc.Totals.Discount != 15000 {
		t.Fatalf("(c) moved %+v", oc.Totals)
	}
	if k, d := lastMoney(t, oc.ID); k != "address" || d != 0 {
		t.Fatalf("(c) ledger %s %d, hand-worked address 0.00", k, d)
	}
	checked(t, "GZ-S11 (c) moved, the visit still free", oc.ID)

	// the customer changes a visit only up to ChangeMin before it (7 days here)
	set, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.ChangeMin = 7 * 24 * 60
	noErr(t, a.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	ce, err = a.CustomerEditWindow(ctx, s.tokens[oc.ID], s.phone)
	noErr(t, err)
	if ce.Mode != "" || ce.Why != "too_late" {
		t.Fatalf("(c) the customer after ChangeMin %+v", ce)
	}
	_, err = a.CustomerEditDetails(ctx, s.tokens[oc.ID], s.phone, uniq("k"), app.CustomerDetailsInput{AddressID: &s.addr})
	wantCode(t, err, "EDIT_CLOSED")
	// a visit at the store has no place to change
	od, err := s.bookAt(t, s.at(4, 10, 0), "", s.at2(0))
	noErr(t, err)
	ce, err = a.CustomerEditWindow(ctx, s.tokens[od.ID], s.phone)
	noErr(t, err)
	if ce.Why != "not_goods" {
		t.Fatalf("a visit at the store: %+v", ce)
	}
	walletClean(t)
}
