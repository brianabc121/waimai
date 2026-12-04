package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// seedParcelStore is a parcel forwarder (快递集运, docs/PARCEL_DESIGN.md):
// 鹏程集运 in Manila with a warehouse in Guangzhou, the sample lines of §10.3
// (air general, sea general, sea bulky), the extras, a pickup point in
// Binondo and a door delivery area; sending a parcel back to its seller
// costs 150.00 (第三批). A warehouse hand (warehouse1) and the
// pickup point's clerk (point1) sign in to the work app. Lin, a member,
// has a parcel on the way, two in the warehouse and a shipment packed and
// waiting to be paid.
func seedParcelStore(ctx context.Context, a *app.App) {
	m, err := a.CreateMerchant(ctx, app.NewMerchant{
		MerchantName: "鹏程集运", BranchName: "鹏程集运", BranchNameEn: "Pengcheng Parcel", Slug: "parcel",
		Timezone: "Asia/Manila", Currency: "PHP",
		Owner: app.NewUser{Username: "owner15", Password: demoPassword, DisplayName: "店长 owner15"},
	})
	var ae *app.Error
	if errors.As(err, &ae) && (ae.Code == "SLUG_TAKEN" || ae.Code == "USERNAME_TAKEN") {
		log.Printf("store parcel already exists, skipping")
		return
	}
	must(err)
	bid := m.BranchID
	sys := app.Actor{Type: "system"}
	addr := "Ongpin St 1, Binondo, Manila"
	_, err = a.SaveSettings(ctx, bid, app.SettingsInput{
		Name: "鹏程集运", NameEn: "Pengcheng Parcel", Address: addr, Phone: "+63 2 8765 4321",
		AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true, OpenTime: "09:00", CloseTime: "20:00",
		Intro: strp("淘宝、拼多多、抖音买的东西寄到我们广州仓，合箱空运或海运到马尼拉，自提点取或送货上门。"),
	})
	must(err)
	_, err = a.SaveLocation(ctx, bid, app.LocationInput{Lat: 14.6000, Lng: 120.9750, Address: addr,
		Region: &app.Region{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Manila"}})
	must(err)
	_, err = a.SaveModes(ctx, bid, []string{"parcel"}, sys)
	must(err)
	// what a self-signed-up forwarder is (signup's business type), for its licences
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type = 'parcel' WHERE id = $1`, bid)
	must(err)
	// checked by the platform (§6.1): in the mall and the comparison
	parcelChecked(ctx, a, bid, "91440111MA5")
	_, err = a.SaveStoreParcelRule(ctx, bid, 0, app.StoreParcelRule{Name: "整箱香烟、酒", Note: "我们的线路都不收，零散几条也不收"}, sys)
	must(err)
	_, err = a.SaveZone(ctx, bid, 0, app.ZoneInput{Name: "大马尼拉", NameEn: "Metro Manila", Fee: 15000, Active: true, Color: "#2563eb",
		Polygon: app.Polygon{{14.7600, 120.9300}, {14.7600, 121.1300}, {14.4000, 121.1300}, {14.4000, 120.9300}}})
	must(err)
	_, err = a.SaveParcelSettings(ctx, bid, app.ParcelSettings{FreeDays: 30, PerDay: 500, MaxDays: 90, QuoteDays: 7, CnyRate: 7500,
		ReturnFee: 15000}, sys)
	must(err)
	wh, err := a.SaveParcelWarehouse(ctx, bid, 0, app.ParcelWarehouse{Name: "广州白云仓", Phone: "13800000000",
		Region: "广东省广州市白云区", Address: "白云大道北 1688 号鹏程仓 3 号库", Postcode: "510000", Active: true}, sys)
	must(err)
	line := func(name, nameEn, mode string, dmin, dmax int, plan pricing.LinePlan, goods ...string) int64 {
		l, err := a.SaveParcelLine(ctx, bid, 0, app.ParcelLine{WarehouseID: wh.ID, Name: name, NameEn: nameEn, Mode: mode,
			DaysMin: dmin, DaysMax: dmax, DepartDays: []int{2, 5}, CutoffDays: 1, CutoffTime: "18:00", TaxIncluded: true,
			Customs: "包税清关，不用顾客报关", Goods: goods, Plan: plan, InsureBP: 200, InsureMin: 2000, LostTimes: 3, Active: true}, sys)
		must(err)
		return l.ID
	}
	air := line("空运普货", "Air, general goods", "air", 5, 8, pricing.LinePlan{Calc: pricing.CalcFirstExtra, Divisor: 6000, StepG: 500,
		MinG: 1000, FirstG: 1000, FirstPrice: 30000, ExtraG: 500, ExtraPrice: 12000, OverG: 30000, OverCm: 120, OverFee: 50000}, "general")
	line("海运普货", "Sea, general goods", "sea", 15, 25, pricing.LinePlan{Calc: pricing.CalcTiers, Divisor: 6000, StepG: 500, MinG: 3000,
		Tiers: []pricing.Tier{{UpToG: 10000, PerKg: 9500}, {UpToG: 30000, PerKg: 8500}, {PerKg: 7500}}}, "general", "food")
	line("海运大件", "Sea, bulky items", "sea", 20, 30, pricing.LinePlan{Calc: pricing.CalcVolume, StepG: 500, CbmPrice: 900000,
		MinCC: 100000}, "general", "bulky")
	extra := func(name, nameEn, per string, price int64, sort int) int64 {
		x, err := a.SaveParcelExtra(ctx, bid, 0, app.ParcelExtra{Name: name, NameEn: nameEn, Price: price, Per: per, Active: true, Sort: sort}, sys)
		must(err)
		return x.ID
	}
	reinforce := extra("加固包装", "Extra padding", "box", 5000, 0)
	photo := extra("开箱拍照", "Open and photograph", "parcel", 2000, 1)
	extra("木架", "Wooden crate", "box", 30000, 2)
	lat, lng := 14.6005, 120.9745
	pt, err := a.SaveParcelPoint(ctx, bid, 0, app.ParcelPoint{Name: "王彬街自提点", Address: addr, Lat: &lat, Lng: &lng,
		Hours: "09:00–20:00", Phone: "+63 2 8765 4321", KeepDays: 7, Active: true}, sys)
	must(err)
	for _, p := range []struct{ user, display, post string }{{"warehouse1", "仓管 小陈", app.PostWarehouse}, {"point1", "自提点 Ana", app.PostPickup}} {
		_, err := a.CreateStaff(ctx, bid, app.NewUser{Username: p.user, Password: demoPassword, DisplayName: p.display, Role: "staff",
			Posts: []app.PostInput{{Kind: p.post}}})
		must(err)
	}

	// Lin joins, forecasts three parcels; two came in and were packed into
	// one box (S54's numbers, without the storage days), waiting to be paid
	phone := "+639170000104"
	_, err = a.DB.Exec(ctx, `INSERT INTO customers (phone, nickname) VALUES ($1, 'Lin') ON CONFLICT (phone) DO NOTHING`, phone)
	must(err)
	_, err = a.JoinParcel(ctx, "parcel", "", phone, "Lin")
	must(err)
	stamp := time.Now().Unix() % 1e8
	tr := func(i int) string { return fmt.Sprintf("SF%08d%d", stamp, i) }
	_, err = a.Forecast(ctx, "parcel", "", phone, []app.ForecastInput{
		{Tracking: tr(1), Courier: "顺丰", Goods: "衣服", Qty: 3, GoodsType: "general", ValueCny: 50000},
		{Tracking: tr(2), Courier: "中通", Goods: "手机壳", Qty: 2, GoodsType: "general", ValueCny: 30000, WantPhoto: true},
		{Tracking: tr(3), Courier: "韵达", Goods: "零食", Qty: 1, GoodsType: "food", ValueCny: 12000},
	})
	must(err)
	var ids []int64
	for i, w := range []int64{2000, 2320} {
		v, err := a.TakeIn(ctx, bid, app.InboundInput{Tracking: tr(i + 1), WarehouseID: wh.ID, WeightG: w, Shelf: fmt.Sprintf("A-0%d", i+1)}, sys)
		must(err)
		ids = append(ids, v.ID)
	}
	placed, err := a.RequestPacking(ctx, "parcel", "", phone, fmt.Sprintf("seed-parcel-%d", time.Now().UnixNano()), app.PackRequest{
		ParcelIDs: ids, LineID: air, How: "pickup", PointID: pt.ID, ExtraIDs: []int64{reinforce, photo}, Insure: true,
		Declared: []app.DeclaredInput{{ParcelID: ids[0], Goods: "衣服", ValueCny: 50000}, {ParcelID: ids[1], Goods: "手机壳", ValueCny: 30000}}})
	if err != nil {
		log.Printf("parcel: no shipment: %v", err)
		return
	}
	_, err = a.PackShipment(ctx, bid, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}},
		Done: []int64{reinforce, photo}}, sys)
	if err != nil {
		log.Printf("parcel: not packed: %v", err)
	}
}

// parcelChecked is the platform's check of a forwarder, done (the rule for
// every country, migration 00174).
func parcelChecked(ctx context.Context, a *app.App, bid int64, reg string) {
	_, err := a.DB.Exec(ctx, `INSERT INTO branch_licences (branch_id, rule_id, answers, status, reviewed_at)
		SELECT $1, id, jsonb_build_object('reg', $2::text, 'warehouse', '广州白云区', 'contact', '陈先生 13800000000'), 'verified', now()
		FROM licence_rules WHERE country_code = '*' AND industry = 'parcel'
		ON CONFLICT (branch_id, rule_id) DO UPDATE SET status = 'verified'`, bid, reg)
	must(err)
}

// seedParcelStore2 is a second forwarder in Manila, for the comparison
// (寄快递, §4.1): cheaper by air, slower by sea, no delivery to the door.
func seedParcelStore2(ctx context.Context, a *app.App) {
	m, err := a.CreateMerchant(ctx, app.NewMerchant{
		MerchantName: "速达集运", BranchName: "速达集运", BranchNameEn: "Suda Parcel", Slug: "parcel2",
		Timezone: "Asia/Manila", Currency: "PHP",
		Owner: app.NewUser{Username: "owner16", Password: demoPassword, DisplayName: "店长 owner16"},
	})
	var ae *app.Error
	if errors.As(err, &ae) && (ae.Code == "SLUG_TAKEN" || ae.Code == "USERNAME_TAKEN") {
		log.Printf("store parcel2 already exists, skipping")
		return
	}
	must(err)
	bid := m.BranchID
	sys := app.Actor{Type: "system"}
	addr := "Quezon Ave 88, Quezon City"
	_, err = a.SaveSettings(ctx, bid, app.SettingsInput{
		Name: "速达集运", NameEn: "Suda Parcel", Address: addr, Phone: "+63 2 8123 4567",
		AcceptTimeoutMinutes: 10, PickupEnabled: true, OpenTime: "10:00", CloseTime: "19:00",
		Intro: strp("义乌仓收货，每周三、六发空运，海运每周一班。到奎松城店里自提。"),
	})
	must(err)
	_, err = a.SaveLocation(ctx, bid, app.LocationInput{Lat: 14.6420, Lng: 121.0310, Address: addr,
		Region: &app.Region{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Quezon City"}})
	must(err)
	_, err = a.SaveModes(ctx, bid, []string{"parcel"}, sys)
	must(err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type = 'parcel' WHERE id = $1`, bid)
	must(err)
	parcelChecked(ctx, a, bid, "91330782MA2")
	_, err = a.SaveParcelSettings(ctx, bid, app.ParcelSettings{FreeDays: 15, PerDay: 1000, MaxDays: 60, QuoteDays: 5, CnyRate: 7600}, sys)
	must(err)
	wh, err := a.SaveParcelWarehouse(ctx, bid, 0, app.ParcelWarehouse{Name: "义乌仓", Phone: "13900000000",
		Region: "浙江省金华市义乌市", Address: "国际商贸城五区 9 号速达仓", Postcode: "322000", Active: true}, sys)
	must(err)
	line := func(name, nameEn, mode string, dmin, dmax int, days []int, plan pricing.LinePlan, goods ...string) {
		_, err := a.SaveParcelLine(ctx, bid, 0, app.ParcelLine{WarehouseID: wh.ID, Name: name, NameEn: nameEn, Mode: mode,
			DaysMin: dmin, DaysMax: dmax, DepartDays: days, CutoffDays: 1, CutoffTime: "17:00",
			Customs: "我们统一报关，关税另算", Goods: goods, Plan: plan, InsureBP: 300, InsureMin: 3000, LostTimes: 2, Active: true}, sys)
		must(err)
	}
	line("空运特惠", "Air saver", "air", 7, 12, []int{3, 6}, pricing.LinePlan{Calc: pricing.CalcFirstExtra, Divisor: 6000, StepG: 500,
		MinG: 1000, FirstG: 1000, FirstPrice: 26000, ExtraG: 500, ExtraPrice: 11000}, "general")
	line("海运普货", "Sea, general goods", "sea", 20, 35, []int{1}, pricing.LinePlan{Calc: pricing.CalcTiers, Divisor: 6000, StepG: 500,
		MinG: 5000, Tiers: []pricing.Tier{{UpToG: 20000, PerKg: 8000}, {PerKg: 7000}}}, "general")
	lat, lng := 14.6420, 121.0310
	_, err = a.SaveParcelPoint(ctx, bid, 0, app.ParcelPoint{Name: "奎松城店", Address: addr, Lat: &lat, Lng: &lng,
		Hours: "10:00–19:00", Phone: "+63 2 8123 4567", KeepDays: 5, Active: true}, sys)
	must(err)
}
