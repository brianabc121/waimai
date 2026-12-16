package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Changing a parcel order over HTTP (docs/ORDER_EDIT_DESIGN.md §16.5, batch
// 2 below ①): the desk's window lists the store's pickup points and the
// customer's does too; each moves the parcel to another point by point_id
// and the change log names both points; a point of another store or one
// stopped is refused, and once the parcel is at its point it stays. The
// home visit goes through the same routes as an order of goods (its money
// is in internal/app, GZ-S11).

// verifiedPhone goes through the OTP flow and says the phone.
func verifiedPhone(t *testing.T) (*client, string) {
	t.Helper()
	c := newClient(t)
	phone := fmt.Sprintf("+6393%08d", time.Now().UnixNano()%1e8)
	out := c.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})
	c.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": out["dev_code"].(string)})
	return c, phone
}

func TestOrderEditParcelOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var ownerID int64
	if err := a.DB.QueryRow(ctx, `SELECT user_id FROM user_branch_roles WHERE branch_id=$1 AND role='owner' LIMIT 1`,
		f.branchID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	boss := app.Actor{Type: "staff", ID: ownerID}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := a.SaveSettings(ctx, f.branchID, app.SettingsInput{Name: "集运", AcceptTimeoutMinutes: 10, DeliveryEnabled: true,
		PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	must(err)
	_, err = a.SaveModes(ctx, f.branchID, []string{"delivery", "pickup", "parcel"}, boss)
	must(err)
	_, err = a.DB.Exec(ctx, `INSERT INTO branch_licences (branch_id, rule_id, answers, status, reviewed_at)
		SELECT $1, id, '{"reg": "PH-1"}', 'verified', now() FROM licence_rules WHERE country_code = '*' AND industry = 'parcel'
		ON CONFLICT (branch_id, rule_id) DO UPDATE SET status = 'verified'`, f.branchID)
	must(err)
	_, err = a.SaveParcelSettings(ctx, f.branchID, app.ParcelSettings{FreeDays: 30, PerDay: 500, MaxDays: 90, QuoteDays: 7,
		CnyRate: 7500}, boss)
	must(err)
	wh, err := a.SaveParcelWarehouse(ctx, f.branchID, 0, app.ParcelWarehouse{Name: "广州仓", Phone: "13800000000",
		Region: "广东省广州市", Address: "白云大道 1 号", Active: true}, boss)
	must(err)
	line, err := a.SaveParcelLine(ctx, f.branchID, 0, app.ParcelLine{WarehouseID: wh.ID, Name: "空运", Mode: "air", DaysMin: 7,
		DaysMax: 10, Customs: "包清关", Goods: []string{"general"}, Plan: pricing.LinePlan{Calc: pricing.CalcFirstExtra, Divisor: 6000,
			StepG: 500, MinG: 1000, FirstG: 1000, FirstPrice: 30000, ExtraG: 500, ExtraPrice: 12000}, Active: true}, boss)
	must(err)
	point := func(name string) int64 {
		p, err := a.SaveParcelPoint(ctx, f.branchID, 0, app.ParcelPoint{Name: name, Address: name + " St", KeepDays: 7,
			Active: true}, boss)
		must(err)
		return p.ID
	}
	ongpin, timog, closed := point("Ongpin"), point("Timog"), point("Shut")
	_, err = a.SaveParcelPoint(ctx, f.branchID, closed, app.ParcelPoint{Name: "Shut", Address: "Shut St", KeepDays: 7}, boss)
	must(err)
	other := newFixture(t)
	var otherOwner int64
	must(a.DB.QueryRow(ctx, `SELECT user_id FROM user_branch_roles WHERE branch_id=$1 AND role='owner' LIMIT 1`,
		other.branchID).Scan(&otherOwner))
	elsewhere, err := a.SaveParcelPoint(ctx, other.branchID, 0, app.ParcelPoint{Name: "Elsewhere", Address: "1 Far St",
		KeepDays: 7, Active: true}, app.Actor{Type: "staff", ID: otherOwner})
	must(err)

	// the customer joins, a parcel is taken in and they ask for it at Ongpin
	cust, phone := verifiedPhone(t)
	_, err = a.JoinParcel(ctx, f.slug, "", phone, "Dan")
	must(err)
	tracking := fmt.Sprintf("SF%d", time.Now().UnixNano()%1e12)
	_, err = a.Forecast(ctx, f.slug, "", phone, []app.ForecastInput{{Tracking: tracking, Goods: "衣服", Qty: 1}})
	must(err)
	v, err := a.TakeIn(ctx, f.branchID, app.InboundInput{Tracking: tracking, WarehouseID: wh.ID, WeightG: 2000, Shelf: "A-01"}, boss)
	must(err)
	placed, err := a.RequestPacking(ctx, f.slug, "", phone, uniq("pk"), app.PackRequest{ParcelIDs: []int64{v.ID}, LineID: line.ID,
		How: "pickup", PointID: ongpin})
	must(err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	must(err)
	oid, token := fmt.Sprint(o.ID), placed.AccessToken
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)

	// the desk: the point is open, the address is not this order's, the
	// note and the time are the parcel's; the active points are listed
	w := owner.want(200, "", "GET", "/merchant/orders/"+oid+"/details", nil)
	fields := w["fields"].(map[string]any)
	if fields["parcel_point"] != "" || fields["address_line"] != "not_delivery" || fields["note"] != "parcel" ||
		fields["contact_phone"] != "" || fmt.Sprint(w["point_id"]) != fmt.Sprint(ongpin) || len(w["points"].([]any)) != 2 {
		t.Fatalf("desk window %v", w)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"point_id": timog, "reason": "call"})
	owner.want(422, "VALIDATION", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"point_id": closed, "reason": "call"})
	owner.want(422, "VALIDATION", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"point_id": elsewhere, "reason": "call"})
	owner.want(422, "NOTHING_CHANGED", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"point_id": ongpin, "reason": "call"})
	got := owner.want(200, "", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"point_id": timog, "reason": "call"},
		"Idempotency-Key", uniq("k"))
	if p := got["parcel"].(map[string]any)["point"].(map[string]any); fmt.Sprint(p["id"]) != fmt.Sprint(timog) ||
		fmt.Sprint(got["changed"].(map[string]any)["fields"]) != "[parcel_point]" {
		t.Fatalf("moved by the desk: %v / %v", p, got["changed"])
	}
	log := owner.want(200, "", "GET", "/merchant/orders/"+oid+"/changes", nil)["changes"].([]any)
	diff := log[0].(map[string]any)["change"].(map[string]any)["fields"].([]any)[0].(map[string]any)
	if diff["field"] != "parcel_point" || diff["from"] != "Ongpin" || diff["to"] != "Timog" {
		t.Fatalf("log %v", diff)
	}

	// the customer: a change counts at once, back to Ongpin
	base := "/customer/orders/" + token + "/details"
	cw := cust.want(200, "", "GET", base, nil)
	if cw["mode"] != "direct" || cw["fields"].(map[string]any)["parcel_point"] != "" ||
		fmt.Sprint(cw["point_id"]) != fmt.Sprint(timog) || len(cw["points"].([]any)) != 2 {
		t.Fatalf("customer window %v", cw)
	}
	cust.want(422, "VALIDATION", "POST", base, map[string]any{"point_id": elsewhere}, "Idempotency-Key", uniq("k"))
	mine := cust.want(200, "", "POST", base, map[string]any{"point_id": ongpin}, "Idempotency-Key", uniq("k"))
	if mine["change_request"] != nil || mine["customer_edits"] != float64(1) {
		t.Fatalf("customer's change %v %v", mine["change_request"], mine["customer_edits"])
	}
	desk := owner.want(200, "", "GET", "/merchant/orders/"+oid, nil)
	if p := desk["parcel"].(map[string]any)["point"].(map[string]any); fmt.Sprint(p["id"]) != fmt.Sprint(ongpin) {
		t.Fatalf("the customer's point %v", p)
	}

	// packed and at its point the parcel stays: the window says so to both
	_, err = a.PackShipment(ctx, f.branchID, o.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 2000, L: 30, W: 20, H: 10}}}, boss)
	must(err)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET status='arrived' WHERE order_id=$1`, o.ID)
	must(err)
	if w := owner.want(200, "", "GET", "/merchant/orders/"+oid+"/details", nil); w["fields"].(map[string]any)["parcel_point"] != "at_point" ||
		w["points"] != nil {
		t.Fatalf("at the point, desk %v", w)
	}
	owner.want(409, "EDIT_CLOSED", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"point_id": timog, "reason": "call"})
	if cw := cust.want(200, "", "GET", base, nil); cw["fields"].(map[string]any)["parcel_point"] != "at_point" {
		t.Fatalf("at the point, customer %v", cw)
	}
	cust.want(409, "EDIT_CLOSED", "POST", base, map[string]any{"point_id": timog}, "Idempotency-Key", uniq("k"))
	moneyOK(t, "a parcel moved between points", o.ID)
}
