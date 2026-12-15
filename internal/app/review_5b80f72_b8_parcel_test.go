package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/pricing"
)

// 审查 5b80f72 第 8 批（集运）: each test fails on the code before the fix.

func trackingOf(t *testing.T, parcelID int64) string {
	t.Helper()
	var x string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT tracking FROM parcels WHERE id=$1`, parcelID).Scan(&x))
	return x
}

// B15b-7: the preview says what the desk will do: a parcel in as another
// member's, and one packed already, cannot be taken; the rest is applied as
// shown.
func TestReview5b80f72B8ImportPreview(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	amy, bob := s.join(t, "Amy"), s.join(t, "Bob")
	amys := s.stored(t, amy, 900, 0, 0)
	packed := s.stored(t, amy, 900, 0, 0)
	again := s.stored(t, amy, 900, 0, 0)
	_, err := a.StaffRequestPacking(ctx, s.branchID, amy.memberID, app.PackRequest{ParcelIDs: []int64{packed}, LineID: s.air,
		How: "pickup", PointID: s.point}, s.staff)
	noErr(t, err)
	file := sheetOf(t, []any{"快递单号 Tracking", "唛头 Mark", "重量(kg) Weight"},
		[]any{trackingOf(t, amys), bob.mark, 1},
		[]any{trackingOf(t, packed), amy.mark, 1},
		[]any{trackingOf(t, again), amy.mark, 1.2},
	)
	read, err := a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, file, false, s.staff)
	noErr(t, err)
	want := [][2]string{{"error", "other_member"}, {"error", "gone"}, {"update", ""}}
	for i, w := range want {
		if r := read.Rows[i]; r.Result != w[0] || r.Code != w[1] {
			t.Fatalf("row %d: %s %s, want %v", r.Row, r.Result, r.Code, w)
		}
	}
	done, err := a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, file, true, s.staff)
	noErr(t, err)
	for i, w := range want {
		if r := done.Rows[i]; r.Result != w[0] || r.Code != w[1] {
			t.Fatalf("applied row %d: %s %s (%s), want %v", r.Row, r.Result, r.Code, r.Error, w)
		}
	}
}

// B15b-5, B15b-6: a sheet of steps read in twice writes each step once and
// tells the customers once; a step older than one they were told of is
// written, and nobody is told of it.
func TestReview5b80f72B8ImportStepsOnce(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Cy")
	p := s.stored(t, c, 1000, 0, 0)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point}, s.staff)
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}}, s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	bt, err := a.CreateBatch(ctx, s.branchID, app.ShipBatchInput{LineID: s.air, DepartOn: time.Now().Format("2006-01-02")}, s.staff)
	noErr(t, err)
	_, err = a.LoadBox(ctx, s.branchID, bt.ID, o.Parcel.Boxes[0].Code, s.staff)
	noErr(t, err)
	_, err = a.DepartBatch(ctx, s.branchID, bt.ID, s.staff)
	noErr(t, err)
	sh := time.FixedZone("CST", 8*3600)
	older := time.Now().In(sh).Add(-5 * time.Hour).Format("2006-01-02 15:04")
	newer := time.Now().In(sh).Add(-2 * time.Hour).Format("2006-01-02 15:04")
	told := func(key string) int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key=$2`, c.id, key).Scan(&n))
		return n
	}
	events := func(node string) int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_events WHERE batch_id=$1 AND node=$2`, bt.ID, node).Scan(&n))
		return n
	}
	port := sheetOf(t, []any{"批次号", "时间", "节点", "说明"}, []any{bt.No, newer, "到港", ""})
	done, err := a.ImportBatchSteps(ctx, s.branchID, port, true, s.staff)
	noErr(t, err)
	if done.Counts["step"] != 1 || events("port") != 1 || told("order.parcel_port") != 1 {
		t.Fatalf("first: %+v, %d events, told %d", done.Counts, events("port"), told("order.parcel_port"))
	}
	// the same sheet again: had, nothing written, nobody told
	read, err := a.ImportBatchSteps(ctx, s.branchID, port, false, s.staff)
	noErr(t, err)
	if read.Rows[0].Result != "had" {
		t.Fatalf("preview of a step had: %+v", read.Rows[0])
	}
	done, err = a.ImportBatchSteps(ctx, s.branchID, port, true, s.staff)
	noErr(t, err)
	if done.Counts["had"] != 1 || events("port") != 1 || told("order.parcel_port") != 1 {
		t.Fatalf("again: %+v, %d events, told %d", done.Counts, events("port"), told("order.parcel_port"))
	}
	// an older step read in later: kept on the timeline, no news
	flight := sheetOf(t, []any{"批次号", "时间", "节点", "说明"}, []any{bt.No, older, "已起飞", ""})
	done, err = a.ImportBatchSteps(ctx, s.branchID, flight, true, s.staff)
	noErr(t, err)
	if done.Counts["step"] != 1 || events("flight") != 1 || told("order.parcel_flight") != 0 {
		t.Fatalf("older: %+v, %d events, told %d", done.Counts, events("flight"), told("order.parcel_flight"))
	}
	checked(t, "steps read in", o.ID)
}

// B15b-17: forecasting again a parcel of one's own that is packed says so,
// rather than saying it took what it did not.
func TestReview5b80f72B8ForecastPacked(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Di")
	p := s.stored(t, c, 900, 0, 0)
	_, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point}, s.staff)
	noErr(t, err)
	_, err = a.Forecast(ctx, s.slug, "", c.phone, []app.ForecastInput{{Tracking: trackingOf(t, p), Goods: "新的东西", Qty: 2, ValueCny: 9900}})
	wantCode(t, err, "INVALID_STATE")
	var goods string
	noErr(t, a.DB.QueryRow(ctx, `SELECT goods FROM parcels WHERE id=$1`, p).Scan(&goods))
	if goods != "衣服" {
		t.Fatalf("changed: %s", goods)
	}
}

// B15b-13: joining takes the number staff hold for the phone rather than a
// second one; with two numbers for one phone, the one the parcels are under
// stays the customer's.
func TestReview5b80f72B8OneMemberPerPhone(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	held, err := a.NewMember(ctx, s.branchID, 0, s.staff.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE store_members SET phone=$2 WHERE id=$1`, held.ID, phone)
	noErr(t, err)
	me, err := a.JoinParcel(ctx, s.slug, "", phone, "Eli")
	noErr(t, err)
	var n int
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), max(status) FROM store_members WHERE branch_id=$1 AND phone=$2`, s.branchID, phone).Scan(&n, &status))
	if n != 1 || status != "active" || me.No != held.No {
		t.Fatalf("joined as %d (held %d): %d numbers, %s", me.No, held.No, n, status)
	}

	// two numbers for one phone: the parcels' one is the mark shown
	c := s.join(t, "Fay")
	s.stored(t, c, 900, 0, 0)
	_, err = a.DB.Exec(ctx, `UPDATE store_members SET member_no = member_no + 500000 WHERE id=$1`, c.memberID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO store_members (branch_id, brand_id, member_no, status, phone, name, source)
		SELECT branch_id, brand_id, member_no - 400000, 'active', phone, 'Fay', 'staff' FROM store_members WHERE id=$1`, c.memberID)
	noErr(t, err)
	info, err := a.ParcelStore(ctx, s.slug, "", c.phone)
	noErr(t, err)
	var mark string
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(CASE WHEN br.is_main THEN b.store_code ELSE br.code END, '')
		|| lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0') FROM store_members m JOIN brands br ON br.id = m.brand_id
		JOIN branches b ON b.id = m.branch_id WHERE m.id=$1`, c.memberID).Scan(&mark))
	if info.Me == nil || info.Me.Mark != mark {
		t.Fatalf("the mark of the parcels' number %s, shown %+v", mark, info.Me)
	}
}

// B15a-16: a member number of seven digits keeps them all in the mark the
// warehouse sees.
func TestReview5b80f72B8LongMemberNo(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Gus")
	p := s.stored(t, c, 900, 0, 0)
	_, err := a.DB.Exec(ctx, `UPDATE store_members SET member_no = 1234567 WHERE id=$1`, c.memberID)
	noErr(t, err)
	file := sheetOf(t, []any{"快递单号 Tracking", "唛头 Mark", "重量(kg) Weight"}, []any{trackingOf(t, p), "", 1})
	read, err := a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, file, false, s.staff)
	noErr(t, err)
	if r := read.Rows[0]; r.Result != "update" || !strings.Contains(r.Who, "1234567") {
		t.Fatalf("whose: %+v", r)
	}
}

// B15b-15: a label photographed again takes the place of the one before, so
// retakes never fill the parcel's photos.
func TestReview5b80f72B8LabelRetakes(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	nobody, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: uniq("ZT"), WarehouseID: s.wh, WeightG: 900}, s.staff)
	noErr(t, err)
	jpeg := &app.Upload{Data: []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9, ' '}}
	for i := 0; i < 10; i++ {
		_, err := a.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{}, jpeg, s.staff)
		noErr(t, err)
	}
	var labels int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_photos WHERE parcel_id=$1 AND kind='label'`, nobody.ID).Scan(&labels))
	if labels != 1 {
		t.Fatalf("%d label photos", labels)
	}
}

// B15b-8: a number 17TRACK will not take for now (its quota used up) is not
// given up on: tried again an hour later.
func TestReview5b80f72B8TrackQuota(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	at := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Ongpin St"})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Quezon", Fee: 15000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	c := s.join(t, "Hal")
	p := s.stored(t, c, 1500, 0, 0)
	home := m(1000, 1000)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "delivery", Address: "Quezon City", Lat: &home[0], Lng: &home[1]}, s.staff)
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}}}, s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	o = s.ship(t, o, s.air)
	_, err = a.SendByCourier(ctx, s.branchID, o.ID, app.LastMileInput{No: uniq("QUOTA")}, s.staff)
	noErr(t, err)
	stub := settingsApp(t, config.Config{Track17Key: "stub"})
	_, err = stub.TrackLastMiles(ctx)
	noErr(t, err)
	var status string
	var registered, tried bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT track_status, track_at IS NOT NULL, track_checked_at IS NOT NULL FROM parcel_shipments WHERE order_id=$1`,
		o.ID).Scan(&status, &registered, &tried))
	if status == "rejected" || registered || !tried {
		t.Fatalf("for now: %q registered %v tried %v", status, registered, tried)
	}
	// an hour on, the quota back: registered
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET track_checked_at = now() - interval '61 minutes', last_mile = $2 WHERE order_id=$1`,
		o.ID, uniq("LBC"))
	noErr(t, err)
	_, err = stub.TrackLastMiles(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT track_status, track_at IS NOT NULL FROM parcel_shipments WHERE order_id=$1`, o.ID).Scan(&status, &registered))
	if !registered || status == "rejected" {
		t.Fatalf("later: %q registered %v", status, registered)
	}
}

// B15a-7: a shipment to pay when its boxes come, paid on the way, is taken
// as paid; then a courier may take it to the door.
func TestReview5b80f72B8PaidLater(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.COD = true
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	c := s.join(t, "Ida")
	noErr(t, a.SetParcelCOD(ctx, s.branchID, c.memberID, true, s.owner))
	p := s.stored(t, c, 1000, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}}, s.staff)
	noErr(t, err)
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	noErr(t, err)
	checked(t, "to pay when it comes", o.ID)
	// "when it comes" is not a way to have paid
	_, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cod"}, s.staff)
	wantCode(t, err, "VALIDATION")
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash", Note: "转账到了"}, s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" {
		t.Fatalf("paid: %s", o.PaymentStatus)
	}
	checked(t, "paid on the way", o.ID)
}

// B15a-4, B15a-13: a quote run out on a line the store closed moves to
// another line, quoted again there; the boxes show the new line's weights.
func TestReview5b80f72B8ExpiredQuoteMoves(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Jo")
	p := s.stored(t, c, 5000, 0, 0)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point}, s.staff)
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 5000, L: 60, W: 50, H: 40}}}, s.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET quote_until = now() - interval '1 minute' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	lines, err := a.ParcelLines(ctx, s.branchID)
	noErr(t, err)
	for _, l := range lines {
		if l.ID == s.air {
			l.Active = false
			_, err = a.SaveParcelLine(ctx, s.branchID, s.air, *l, s.owner)
			noErr(t, err)
		}
	}
	_, err = a.Requote(ctx, o.ID, s.staff)
	wantCode(t, err, "LINE_CLOSED")
	o, err = a.ChangeLine(ctx, o.ID, s.sea, s.staff)
	noErr(t, err)
	if o.Parcel.LineID != s.sea || o.Parcel.Expired {
		t.Fatalf("moved: line %d expired %v", o.Parcel.LineID, o.Parcel.Expired)
	}
	// sea divides by 6000 as air does; 60×50×40 / 6000 = 20 kg charged
	if b := o.Parcel.Boxes[0]; b.ChargeG != 20000 {
		t.Fatalf("box on the new line: %+v", b)
	}
	// S70 (b), by hand: 20 kg falls in sea's tier to 30 kg at 85.00 a kg:
	// 20,000 g × 85.00 ÷ 1,000 = 1,700.00; stored today (30 days free),
	// nothing asked for, no tax: 1,700.00
	if o.Totals.Total != 170000 {
		t.Fatalf("S70 (b) moved to sea: %+v", o.Totals)
	}
	checked(t, "moved after the quote ran out", o.ID)
	// a closed line cannot be moved to
	_, err = a.ChangeLine(ctx, o.ID, s.air, s.staff)
	wantCode(t, err, "VALIDATION")
}

// B15a-8: insurance cannot be stopped while insured shipments wait to be
// packed or paid.
func TestReview5b80f72B8InsuredWaiting(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Kim")
	p := s.stored(t, c, 1000, 50000, 0)
	_, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point, Insure: true}, s.staff)
	noErr(t, err)
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.CnyRate = 0
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	wantCode(t, err, "INSURED_WAITING")
	lines, err := a.ParcelLines(ctx, s.branchID)
	noErr(t, err)
	for _, l := range lines {
		if l.ID == s.air {
			l.InsureBP = 0
			_, err = a.SaveParcelLine(ctx, s.branchID, s.air, *l, s.owner)
			wantCode(t, err, "INSURED_WAITING")
		}
	}
}
