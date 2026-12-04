package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/pricing"
)

// 第四批 第三方轨迹 (§20): a shipment sent on by a local courier has its
// number registered with the tracking service and asked after; the
// courier's steps are on the shipment, newest first; delivered is only told
// to the store, who closes the shipment as before. A number the service
// cannot follow is not asked after again; with no key nothing is sent.
func TestParcelTrackLastMile(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	at := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Ongpin St"})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Quezon", Fee: 15000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	c := s.join(t, "Eve")
	// a paid shipment to the customer's door, its boxes in, sent on by a courier
	tokens := map[int64]string{}
	courier := func(no string) *app.Order {
		t.Helper()
		p := s.stored(t, c, 1500, 0, 0)
		home := m(1000, 1000)
		placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
			How: "delivery", Address: "Quezon City", Lat: &home[0], Lng: &home[1]}, s.staff)
		noErr(t, err)
		tokens[placed.OrderID] = placed.AccessToken
		o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}}}, s.staff)
		noErr(t, err)
		o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
		noErr(t, err)
		o = s.ship(t, o, s.air)
		o, err = a.SendByCourier(ctx, s.branchID, o.ID, app.LastMileInput{No: no}, s.staff)
		noErr(t, err)
		if o.FulfillmentStatus != "out_for_delivery" || o.Parcel.TrackStatus != "" || len(o.Parcel.TrackEvents) != 0 {
			t.Fatalf("sent on: %s %+v", o.FulfillmentStatus, o.Parcel)
		}
		checked(t, "sent on by a courier", o.ID)
		return o
	}
	good := courier(uniq("LBCDLV"))
	bad := courier(uniq("BAD"))

	// no key: nothing sent, nothing kept
	n, err := a.TrackLastMiles(ctx)
	noErr(t, err)
	var registered bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT track_at IS NOT NULL FROM parcel_shipments WHERE order_id=$1`, good.ID).Scan(&registered))
	if n != 0 || registered {
		t.Fatalf("no key: %d %v", n, registered)
	}

	// registered, then asked after in the same run
	stub := settingsApp(t, config.Config{Track17Key: "stub"})
	_, err = stub.TrackLastMiles(ctx)
	noErr(t, err)
	o, err := a.ParcelOrderOf(ctx, s.branchID, good.ID)
	noErr(t, err)
	ev := o.Parcel.TrackEvents
	if o.Parcel.TrackStatus != "Delivered" || len(ev) != 2 || !ev[0].At.After(ev[1].At) || ev[0].Place != "Quezon City" ||
		o.Parcel.TrackCheckedAt == nil {
		t.Fatalf("tracked: %s %+v", o.Parcel.TrackStatus, ev)
	}
	// delivered is the store's to close
	if o.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("closed by the tracking: %s", o.FulfillmentStatus)
	}
	o, err = a.ParcelOrderOf(ctx, s.branchID, bad.ID)
	noErr(t, err)
	if o.Parcel.TrackStatus != "rejected" || len(o.Parcel.TrackEvents) != 0 {
		t.Fatalf("not followed: %s %+v", o.Parcel.TrackStatus, o.Parcel.TrackEvents)
	}
	// asked after once: a run soon after asks nothing about them
	var checkedAt1, checkedAt2 string
	noErr(t, a.DB.QueryRow(ctx, `SELECT track_checked_at::text FROM parcel_shipments WHERE order_id=$1`, good.ID).Scan(&checkedAt1))
	_, err = stub.TrackLastMiles(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT track_checked_at::text FROM parcel_shipments WHERE order_id=$1`, good.ID).Scan(&checkedAt2))
	if checkedAt1 != checkedAt2 {
		t.Fatalf("delivered is not asked after again: %s %s", checkedAt1, checkedAt2)
	}

	// the store closes it as before; the customer sees the courier's steps
	o, err = a.CourierDelivered(ctx, s.branchID, good.ID, s.staff)
	noErr(t, err)
	checked(t, "delivered", o.ID)
	mine, err := a.OrderByToken(ctx, tokens[good.ID])
	noErr(t, err)
	if len(mine.Parcel.TrackEvents) != 2 || mine.Parcel.TrackStatus != "Delivered" {
		t.Fatalf("the customer's view: %+v", mine.Parcel)
	}

	// the key is letters and digits, or stub
	for _, k := range []string{"bad key!", "short"} {
		_, err := stub.AdminSaveSettings(ctx, adminActor(t), map[string]string{"TRACK17_KEY": k})
		wantCode(t, err, "VALIDATION")
	}
}
