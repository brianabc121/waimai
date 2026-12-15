package app_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// 第四批 Excel 导入入库: a partner warehouse's sheet. Read first, row by row
// (forecast, by the mark, nobody's, in already, and the rows that cannot be
// taken), then applied: each row as at the desk, the photo link kept.
func TestParcelImportInbound(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Ivy")
	fc := uniq("SF")
	_, err := a.Forecast(ctx, s.slug, "", c.phone, []app.ForecastInput{{Tracking: fc, Goods: "鞋", Qty: 1}})
	noErr(t, err)
	in := s.stored(t, c, 900, 0, 0)
	var inTracking string
	noErr(t, a.DB.QueryRow(ctx, `SELECT tracking FROM parcels WHERE id=$1`, in).Scan(&inTracking))
	byMark, nobody, dup := uniq("YT"), uniq("ZT"), uniq("JD")
	file := sheetOf(t,
		[]any{"快递单号 Tracking", "唛头 Mark", "重量(kg) Weight", "长宽高(cm) Size", "库位 Shelf", "照片链接 Photo link"},
		[]any{fc, "", 1.25, "30×20×10", "C-01", "https://wh.example.com/p/1.jpg"}, // forecast: in for Ivy
		[]any{byMark, c.mark, "800g", "", "C-02", ""},                             // the mark: in for Ivy
		[]any{nobody, "", 2, "", "", ""},                                          // nobody's
		[]any{inTracking, "", 0.95, "", "C-03", ""},                               // in already: corrected
		[]any{dup, "NOPE999999", 1, "", "", ""},                                   // no such mark
		[]any{uniq("EM"), "", "", "", "", ""},                                     // no weight
		[]any{uniq("EM"), "", 1, "40x30", "", ""},                                 // two sides
		[]any{uniq("EM"), "", 1, "", "", "ftp://x"},                               // not a web link
		[]any{byMark, "", 1, "", "", ""},                                          // the same number again
	)
	read, err := a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, file, false, s.staff)
	noErr(t, err)
	want := []string{"in", "in", "unknown", "update", "error", "error", "error", "error", "error"}
	if len(read.Rows) != len(want) || read.Done {
		t.Fatalf("read: %+v", read)
	}
	for i, w := range want {
		if read.Rows[i].Result != w {
			t.Fatalf("row %d: %s, want %s (%s)", read.Rows[i].Row, read.Rows[i].Result, w, read.Rows[i].Error)
		}
	}
	for i, code := range map[int]string{4: "mark", 5: "weight", 6: "sides", 7: "photo", 8: "same"} {
		if read.Rows[i].Code != code {
			t.Fatalf("row %d: why %q, want %q", read.Rows[i].Row, read.Rows[i].Code, code)
		}
	}
	if read.Rows[0].Row != 2 || read.Rows[0].Who == "" || read.Rows[1].WeightG != 800 || read.Rows[0].L != 30 {
		t.Fatalf("rows read: %+v %+v", read.Rows[0], read.Rows[1])
	}
	// reading takes nothing in
	if v, err := a.FindInbound(ctx, s.branchID, nobody); err != nil || v.Parcel != nil {
		t.Fatalf("read only: %+v %v", v, err)
	}

	done, err := a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, file, true, s.staff)
	noErr(t, err)
	if !done.Done || done.Counts["in"] != 2 || done.Counts["unknown"] != 1 || done.Counts["update"] != 1 || done.Counts["error"] != 5 {
		t.Fatalf("applied: %+v", done.Counts)
	}
	got, err := a.FindInbound(ctx, s.branchID, fc)
	noErr(t, err)
	if p := got.Parcel; p == nil || p.Status != "stored" || *p.WeightG != 1250 || p.Shelf != "C-01" || p.PhotoLink != "https://wh.example.com/p/1.jpg" ||
		p.MemberID == nil || *p.MemberID != c.memberID {
		t.Fatalf("forecast one in: %+v", got.Parcel)
	}
	if got, _ := a.FindInbound(ctx, s.branchID, byMark); got.Parcel == nil || got.Parcel.MemberID == nil || *got.Parcel.MemberID != c.memberID {
		t.Fatalf("by the mark: %+v", got.Parcel)
	}
	if got, _ := a.FindInbound(ctx, s.branchID, nobody); got.Parcel == nil || got.Parcel.MemberID != nil {
		t.Fatalf("nobody's: %+v", got.Parcel)
	}
	if got, _ := a.FindInbound(ctx, s.branchID, inTracking); *got.Parcel.WeightG != 950 || got.Parcel.Shelf != "C-03" {
		t.Fatalf("corrected: %+v", got.Parcel)
	}

	// a sheet without the columns, a file that is not a sheet
	_, err = a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, sheetOf(t, []any{"名字", "电话"}, []any{"a", "b"}), false, s.staff)
	wantCode(t, err, "NO_HEADER")
	_, err = a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, []byte("not a sheet"), false, s.staff)
	wantCode(t, err, "VALIDATION")
	tpl, err := app.ParcelImportTemplate("inbound")
	noErr(t, err)
	read, err = a.ImportInbound(ctx, s.branchID, app.ParcelScope{}, s.wh, tpl, false, s.staff)
	noErr(t, err)
	if len(read.Rows) != 1 || read.Rows[0].Tracking != "SF1234567890" || read.Rows[0].WeightG != 2500 || read.Rows[0].H != 20 {
		t.Fatalf("the template reads: %+v", read.Rows)
	}
}

// 第四批 Excel 导入轨迹: an upstream line's track of a batch. Each step at the
// time written, on the warehouse's clock; the batch's customers told once,
// of the latest step.
func TestParcelImportSteps(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.COD = true
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	c := s.join(t, "Joe")
	noErr(t, a.SetParcelCOD(ctx, s.branchID, c.memberID, true, s.owner))
	p := s.stored(t, c, 1000, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}}, s.staff)
	noErr(t, err)
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	noErr(t, err)
	bt, err := a.CreateBatch(ctx, s.branchID, app.ShipBatchInput{LineID: s.air, DepartOn: time.Now().Format("2006-01-02")}, s.staff)
	noErr(t, err)
	loading, err := a.CreateBatch(ctx, s.branchID, app.ShipBatchInput{LineID: s.air, DepartOn: time.Now().Format("2006-01-02")}, s.staff)
	noErr(t, err)
	_, err = a.LoadBox(ctx, s.branchID, bt.ID, o.Parcel.Boxes[0].Code, s.staff)
	noErr(t, err)
	_, err = a.DepartBatch(ctx, s.branchID, bt.ID, s.staff)
	noErr(t, err)

	sh := time.FixedZone("CST", 8*3600)
	t1 := time.Now().In(sh).Add(-5 * time.Hour).Format("2006-01-02 15:04")
	t2 := time.Now().In(sh).Add(-2 * time.Hour).Format("2006/01/02 15:04")
	file := sheetOf(t,
		[]any{"批次号", "时间", "节点", "说明"},
		[]any{bt.No, t1, "已起飞", "CZ3091"},
		[]any{bt.No, t2, "到港", ""},
		[]any{bt.No, t2, "备注", "等提货"},
		[]any{"B-99999", t1, "已起飞", ""},
		[]any{loading.No, t1, "已起飞", ""},
		[]any{bt.No, t1, "飞走了", ""},
		[]any{bt.No, "明天", "到港", ""},
		[]any{bt.No, time.Now().In(sh).Add(48 * time.Hour).Format("2006-01-02 15:04"), "到港", ""},
	)
	read, err := a.ImportBatchSteps(ctx, s.branchID, file, false, s.staff)
	noErr(t, err)
	want := []string{"step", "step", "step", "error", "error", "error", "error", "error"}
	for i, w := range want {
		if read.Rows[i].Result != w {
			t.Fatalf("row %d: %s, want %s (%s)", read.Rows[i].Row, read.Rows[i].Result, w, read.Rows[i].Error)
		}
	}
	for i, code := range map[int]string{3: "batch", 4: "loading", 5: "step", 6: "time", 7: "time_range"} {
		if read.Rows[i].Code != code {
			t.Fatalf("row %d: why %q, want %q", read.Rows[i].Row, read.Rows[i].Code, code)
		}
	}
	if read.Rows[0].Node != "flight" || read.Rows[1].Node != "port" || read.Rows[2].Node != "note" {
		t.Fatalf("steps read: %+v", read.Rows[:3])
	}
	if at := read.Rows[0].At.In(sh).Format("2006-01-02 15:04"); at != t1 {
		t.Fatalf("on the warehouse's clock: %s, want %s", at, t1)
	}
	before, _ := lastNews(t, c.id)
	done, err := a.ImportBatchSteps(ctx, s.branchID, file, true, s.staff)
	noErr(t, err)
	if done.Counts["step"] != 3 || done.Counts["error"] != 5 {
		t.Fatalf("applied: %+v", done.Counts)
	}
	got, err := a.ParcelBatchOf(ctx, s.branchID, bt.ID)
	noErr(t, err)
	var nodes []string
	for _, e := range got.Events {
		if e.Node != "departed" {
			nodes = append(nodes, e.Node)
		}
	}
	if len(nodes) != 3 {
		t.Fatalf("the batch's steps: %v", nodes)
	}
	// told once, of the latest step (at the port)
	if k, _ := lastNews(t, c.id); k != "order.parcel_port" || k == before {
		t.Fatalf("told %q (before %q)", k, before)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='order.parcel_flight'`, c.id).Scan(&n))
	if n != 0 {
		t.Fatalf("told of every row: %d", n)
	}
	checked(t, "steps imported", o.ID)
}

// 第四批 合作仓账号: someone from a partner's warehouse holds the warehouse
// post kept to that warehouse. They see its parcels only, take parcels in
// there, and see the marks but not the customers.
func TestParcelPartnerScope(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Kim")
	w2, err := a.SaveParcelWarehouse(ctx, s.branchID, 0, app.ParcelWarehouse{Name: "义乌合作仓", Phone: "13900000000",
		Region: "浙江省金华市义乌市", Address: "国际商贸城 5 区", Active: true}, s.owner)
	noErr(t, err)
	bad := int64(999999999)
	_, err = a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("wh"), Password: "password1", DisplayName: "错仓",
		Role: "staff", Posts: []app.PostInput{{Kind: app.PostWarehouse, WarehouseID: &bad}}})
	wantCode(t, err, "VALIDATION")
	name := uniq("yiwu")
	_, err = a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "义乌小王",
		Role: "staff", Posts: []app.PostInput{{Kind: app.PostWarehouse, WarehouseID: &w2.ID, Partner: true}}})
	noErr(t, err)
	_, u, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	sc := u.ParcelScope(s.branchID)
	if !sc.Warehouse || !slices.Equal(sc.WarehouseIDs, []int64{w2.ID}) || !sc.Partner || sc.Point {
		t.Fatalf("scope: %+v (%+v)", sc, u.Roles)
	}
	if u.Roles[0].Posts[0].WarehouseName != "义乌合作仓" {
		t.Fatalf("post: %+v", u.Roles[0].Posts)
	}
	// a cashier with the post bound sees the whole store all the same
	cashier := &app.User{Roles: []app.BranchRole{{BranchID: s.branchID, Role: "cashier",
		Posts: []app.Post{{Kind: app.PostWarehouse, WarehouseID: &w2.ID, Partner: true}}}}}
	if full := cashier.ParcelScope(s.branchID); !reflect.DeepEqual(full, app.ParcelScope{}) {
		t.Fatalf("the cashier is kept: %+v", full)
	}

	home := s.stored(t, c, 900, 0, 0) // in the store's own warehouse
	var homeTracking string
	noErr(t, a.DB.QueryRow(ctx, `SELECT tracking FROM parcels WHERE id=$1`, home).Scan(&homeTracking))
	// taken in by the partner: into their warehouse whatever was asked
	mine, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: uniq("YT"), WarehouseID: s.wh, Mark: c.mark, WeightG: 1200,
		Keep: sc.WarehouseIDs}, s.staff)
	noErr(t, err)
	if mine.WarehouseID != w2.ID || mine.MemberID == nil || *mine.MemberID != c.memberID {
		t.Fatalf("taken in: %+v", mine)
	}
	_, err = a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: homeTracking, WeightG: 800, Keep: sc.WarehouseIDs}, s.staff)
	wantCode(t, err, "OTHER_WAREHOUSE")
	if got, err := a.FindInboundAs(ctx, s.branchID, sc, homeTracking); err != nil || got.Parcel != nil {
		t.Fatalf("another warehouse's parcel: %+v %v", got, err)
	}
	got, err := a.FindInboundAs(ctx, s.branchID, sc, mine.Tracking)
	noErr(t, err)
	if got.Parcel == nil || got.Parcel.Mark != c.mark || got.Parcel.CustomerName != "" || got.Parcel.CustomerPhone != "" {
		t.Fatalf("the mark only: %+v", got.Parcel)
	}
	// a forecast parcel is theirs to take in wherever it was forecast to
	fc := uniq("SF")
	_, err = a.Forecast(ctx, s.slug, "", c.phone, []app.ForecastInput{{Tracking: fc, Goods: "包", Qty: 1}})
	noErr(t, err)
	if got, _ := a.FindInboundAs(ctx, s.branchID, sc, fc); got.Parcel == nil || got.Parcel.Status != "forecast" {
		t.Fatalf("forecast: %+v", got.Parcel)
	}

	desk, err := a.DeskParcels(ctx, s.branchID, app.DeskFilter{View: "stored", Scope: sc})
	noErr(t, err)
	if len(desk) != 1 || desk[0].ID != mine.ID || desk[0].CustomerName != "" || desk[0].Mark != c.mark {
		t.Fatalf("the desk: %+v", desk)
	}
	// no finding a customer by phone
	if desk, _ := a.DeskParcels(ctx, s.branchID, app.DeskFilter{Q: c.phone[len(c.phone)-6:], Scope: sc}); len(desk) != 0 {
		t.Fatalf("by phone: %+v", desk)
	}
	if desk, _ := a.DeskParcels(ctx, s.branchID, app.DeskFilter{View: "stored"}); len(desk) != 2 || desk[0].CustomerName == "" {
		t.Fatalf("the whole store: %+v", desk)
	}
	wantCode(t, a.ParcelInScope(ctx, s.branchID, sc, "parcel", home), "NOT_YOURS")
	noErr(t, a.ParcelInScope(ctx, s.branchID, sc, "parcel", mine.ID))

	// a shipment of the store's own warehouse is not theirs; one at the
	// point is the point's
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{home}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	wantCode(t, a.ParcelInScope(ctx, s.branchID, sc, "shipment", placed.OrderID), "NOT_YOURS")
	if list, _ := a.ParcelOrdersAs(ctx, s.branchID, sc, "", ""); len(list) != 0 {
		t.Fatalf("shipments: %+v", list)
	}
	atPoint := app.ParcelScope{Point: true, PointIDs: []int64{s.point}, Partner: true}
	list, err := a.ParcelOrdersAs(ctx, s.branchID, atPoint, "", "")
	noErr(t, err)
	if len(list) != 1 || list[0].CustomerName != "" || list[0].CustomerPhone != "" || list[0].Parcel.Mark != c.mark ||
		list[0].Parcel.Parcels[0].CustomerName != "" {
		t.Fatalf("at the point: %+v", list)
	}
	other, err := a.SaveParcelPoint(ctx, s.branchID, 0, app.ParcelPoint{Name: "宿务自提点", Address: "2 Colon St", KeepDays: 7,
		Active: true}, s.owner)
	noErr(t, err)
	wantCode(t, a.ParcelInScope(ctx, s.branchID, app.ParcelScope{Point: true, PointIDs: []int64{other.ID}}, "shipment", placed.OrderID), "NOT_YOURS")

	// the sheet: into their warehouse, the marks only
	file := sheetOf(t,
		[]any{"快递单号", "唛头", "重量(kg)"},
		[]any{uniq("ZT"), c.mark, 1},
		[]any{homeTracking, "", 1},
	)
	read, err := a.ImportInbound(ctx, s.branchID, sc, s.wh, file, false, s.staff)
	noErr(t, err)
	if read.Rows[0].Result != "in" || read.Rows[0].Who != c.mark || read.Rows[1].Code != "warehouse" {
		t.Fatalf("the sheet: %+v", read.Rows)
	}
	done, err := a.ImportInbound(ctx, s.branchID, sc, s.wh, file, true, s.staff)
	noErr(t, err)
	if done.Counts["in"] != 1 {
		t.Fatalf("applied: %+v", done.Counts)
	}
	if got, _ := a.FindInbound(ctx, s.branchID, read.Rows[0].Tracking); got.Parcel == nil || got.Parcel.WarehouseID != w2.ID {
		t.Fatalf("imported into: %+v", got.Parcel)
	}
}

// A partner reads a shipment without the customer: claims and transfers too
// (docs/SECURITY_REVIEW_NEW_MODULES.md R15).
func TestParcelPartnerNoClaims(t *testing.T) {
	o := &app.Order{CustomerName: "王", CustomerPhone: "+639170000001", Parcel: &app.ParcelInfo{
		Claim:    &app.ParcelClaim{CustomerName: "王", CustomerPhone: "+639170000001"},
		PayClaim: &app.ParcelPayClaim{Ref: "WX123"}}}
	app.ParcelScope{Warehouse: true, Partner: true}.MaskOrder(o)
	if o.CustomerName != "" || o.Parcel.Claim != nil || o.Parcel.PayClaim != nil {
		t.Fatalf("a partner sees %+v %+v", o.Parcel.Claim, o.Parcel.PayClaim)
	}
	own := &app.Order{Parcel: &app.ParcelInfo{Claim: &app.ParcelClaim{CustomerName: "王"}}}
	app.ParcelScope{Warehouse: true}.MaskOrder(own)
	if own.Parcel.Claim == nil {
		t.Fatal("the store's own warehouse lost the claim")
	}
}
