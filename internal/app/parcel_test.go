package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Parcels (集运, docs/PARCEL_DESIGN.md §10.5): the samples JY-S1, JY-S2 and
// JY-S4 (PRICING_CHECK.md §4 S54, S55, S57) worked through the real flow, the
// money checked after every step.

// parcelShop is §10.3's store 鹏程集运 in Manila (PHP, no tax): the
// warehouse in Guangzhou, the lines air general, sea general and sea bulky,
// the extras (reinforce 50.00 a box, photos 20.00 a parcel, crate 300.00 a
// box), storage free 30 days then 5.00 a parcel a day, insurance 2% at
// least 20.00, ¥1 = ₱7.5. It also sells goods (newStore's menu).
type parcelShop struct {
	*storedStore
	wh                       int64
	air, sea, bulky          int64
	reinforce, photo, crate  int64
	point                    int64
	airPlan, seaPlan, bigPln pricing.LinePlan
}

func newParcelShop(t *testing.T) *parcelShop {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := &parcelShop{storedStore: newStoredStore(t)}
	_, err := a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "鹏程集运", AcceptTimeoutMinutes: 10, DeliveryEnabled: true,
		PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	_, err = a.SaveModes(ctx, s.branchID, []string{"delivery", "pickup", "parcel"}, s.owner)
	noErr(t, err)
	// a forwarder the platform has checked: in the comparison, may sell stored value (§6.1)
	parcelVerified(t, s.branchID)
	_, err = a.SaveParcelSettings(ctx, s.branchID, app.ParcelSettings{FreeDays: 30, PerDay: 500, MaxDays: 90, QuoteDays: 7,
		CnyRate: 7500}, s.owner)
	noErr(t, err)
	w, err := a.SaveParcelWarehouse(ctx, s.branchID, 0, app.ParcelWarehouse{Name: "广州白云仓", Phone: "13800000000",
		Region: "广东省广州市白云区", Address: "白云大道 1 号", Active: true}, s.owner)
	noErr(t, err)
	if w.Contact != "{store} {mark}" || w.Timezone != "Asia/Shanghai" {
		t.Fatalf("warehouse defaults %+v", w)
	}
	s.wh = w.ID
	s.airPlan = pricing.LinePlan{Calc: pricing.CalcFirstExtra, Divisor: 6000, StepG: 500, MinG: 1000,
		FirstG: 1000, FirstPrice: 30000, ExtraG: 500, ExtraPrice: 12000, OverG: 30000, OverCm: 120, OverFee: 50000}
	s.seaPlan = pricing.LinePlan{Calc: pricing.CalcTiers, Divisor: 6000, StepG: 500, MinG: 3000,
		Tiers: []pricing.Tier{{UpToG: 10000, PerKg: 9500}, {UpToG: 30000, PerKg: 8500}, {PerKg: 7500}}}
	s.bigPln = pricing.LinePlan{Calc: pricing.CalcVolume, StepG: 500, CbmPrice: 900000, MinCC: 100000}
	line := func(name, mode string, plan pricing.LinePlan, goods ...string) int64 {
		l, err := a.SaveParcelLine(ctx, s.branchID, 0, app.ParcelLine{WarehouseID: s.wh, Name: name, Mode: mode, DaysMin: 7,
			DaysMax: 10, Customs: "包清关", Goods: goods, Plan: plan, InsureBP: 200, InsureMin: 2000, LostTimes: 3, Active: true}, s.owner)
		noErr(t, err)
		return l.ID
	}
	s.air = line("空运普货", "air", s.airPlan, "general")
	s.sea = line("海运普货", "sea", s.seaPlan, "general")
	s.bulky = line("海运大件", "sea", s.bigPln, "general", "bulky")
	extra := func(name, per string, price int64) int64 {
		x, err := a.SaveParcelExtra(ctx, s.branchID, 0, app.ParcelExtra{Name: name, Price: price, Per: per, Active: true}, s.owner)
		noErr(t, err)
		return x.ID
	}
	s.reinforce = extra("加固包装", "box", 5000)
	s.photo = extra("开箱拍照", "parcel", 2000)
	s.crate = extra("木架", "box", 30000)
	p, err := a.SaveParcelPoint(ctx, s.branchID, 0, app.ParcelPoint{Name: "马尼拉自提点", Address: "1 Ongpin St", KeepDays: 7,
		Active: true}, s.owner)
	noErr(t, err)
	s.point = p.ID
	return s
}

// parcelVerified passes the store's parcel check (the rule for every country).
func parcelVerified(t *testing.T, branchID int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO branch_licences (branch_id, rule_id, answers, status, reviewed_at)
		SELECT $1, id, '{"reg": "PH-1"}', 'verified', now() FROM licence_rules WHERE country_code = '*' AND industry = 'parcel'
		ON CONFLICT (branch_id, rule_id) DO UPDATE SET status = 'verified'`, branchID)
	noErr(t, err)
}

// parcelCustomer is a customer who joined the store.
type parcelCustomer struct {
	id       int64
	phone    string
	mark     string
	memberID int64
}

func (s *parcelShop) join(t *testing.T, name string) parcelCustomer {
	t.Helper()
	ctx := context.Background()
	c := parcelCustomer{}
	c.id, c.phone = customer(t)
	me, err := testApp.JoinParcel(ctx, s.slug, "", c.phone, name)
	noErr(t, err)
	if me.Mark == "" || len(me.Addresses) != 1 {
		t.Fatalf("joined: %+v", me)
	}
	c.mark = me.Mark
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM store_members WHERE branch_id=$1 AND phone=$2`, s.branchID, c.phone).Scan(&c.memberID))
	return c
}

// stored forecasts a parcel and takes it in at the warehouse, in days ago.
func (s *parcelShop) stored(t *testing.T, c parcelCustomer, weightG int64, valueCny int64, daysAgo int) int64 {
	t.Helper()
	ctx := context.Background()
	tracking := fmt.Sprintf("SF%d", time.Now().UnixNano()%1e12+seq.Add(1))
	got, err := testApp.Forecast(ctx, s.slug, "", c.phone, []app.ForecastInput{{Tracking: tracking, Goods: "衣服", Qty: 1,
		ValueCny: valueCny}})
	noErr(t, err)
	if len(got) != 1 || got[0].Status != "forecast" {
		t.Fatalf("forecast: %+v", got)
	}
	v, err := testApp.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: tracking, WarehouseID: s.wh, WeightG: weightG, Shelf: "A-01"}, s.staff)
	noErr(t, err)
	if v.Status != "stored" || v.ID != got[0].ID {
		t.Fatalf("taken in: %+v", v)
	}
	if daysAgo > 0 {
		_, err := testApp.DB.Exec(ctx, `UPDATE parcels SET stored_at = stored_at - make_interval(days => $2) WHERE id=$1`, v.ID, daysAgo)
		noErr(t, err)
	}
	return v.ID
}

func (s *parcelShop) shipment(t *testing.T, token string) *app.Order {
	t.Helper()
	o, err := testApp.OrderByToken(context.Background(), token)
	noErr(t, err)
	if o.Parcel == nil {
		t.Fatalf("order %d has no shipment", o.ID)
	}
	return o
}

// feeLines are an order's lines as kind: total (share of the discounts).
func feeLines(o *app.Order) []string {
	out := []string{}
	for _, it := range o.Items {
		if it.PrepStatus == "cancelled" {
			continue
		}
		out = append(out, fmt.Sprintf("%s %d×%d=%d (-%d)", it.Name, it.UnitPrice, it.Qty, it.LineTotal, it.DiscountShare))
	}
	return out
}

func wantTotal(t *testing.T, step string, o *app.Order, total int64) {
	t.Helper()
	if o.Totals.Total != total {
		t.Fatalf("%s: total %d, want %d\n%v", step, o.Totals.Total, total, feeLines(o))
	}
}

// parcelCoupon gives the customer a store coupon for parcel orders.
func (s *parcelShop) parcelCoupon(t *testing.T, customerID int64, value, threshold int64) int64 {
	t.Helper()
	ctx := context.Background()
	var batch, id int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, kind, source, name, currency, value,
		threshold, valid_days, order_kinds) VALUES ('store', $1, 'store_threshold', 'manual', '集运满减', 'PHP', $2, $3, 7, '{parcel}')
		RETURNING id`, s.branchID, value, threshold).Scan(&batch))
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, currency,
		name, value, threshold, source, expires_at)
		SELECT id, $2, issuer, kind, branch_id, currency, name, value, threshold, source, now() + interval '7 days'
		FROM coupon_batches WHERE id=$1 RETURNING id`, batch, customerID).Scan(&id))
	return id
}

// promoOf is the promotion an order took, 0 for none.
func promoOf(t *testing.T, orderID int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(promotion_id, 0) FROM orders WHERE id=$1`, orderID).Scan(&id))
	return id
}

func gcash(t *testing.T) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM pay_channels WHERE country='PH' AND name='GCash'`).Scan(&id))
	return id
}

// ship takes a paid shipment through a batch to its customer's side: in a
// batch, out, one step of the way, every box in.
func (s *parcelShop) ship(t *testing.T, o *app.Order, line int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	bt, err := a.CreateBatch(ctx, s.branchID, app.ShipBatchInput{LineID: line, DepartOn: time.Now().Format("2006-01-02"),
		Carrier: "CX 912"}, s.staff)
	noErr(t, err)
	for _, b := range o.Parcel.Boxes {
		_, err = a.LoadBox(ctx, s.branchID, bt.ID, b.Code, s.staff)
		noErr(t, err)
	}
	_, err = a.DepartBatch(ctx, s.branchID, bt.ID, s.staff)
	noErr(t, err)
	checked(t, "departed", o.ID)
	_, err = a.BatchStep(ctx, s.branchID, bt.ID, app.StepInput{Node: "flight"}, s.staff)
	noErr(t, err)
	var out *app.Order
	for _, b := range o.Parcel.Boxes {
		out, err = a.ArriveBox(ctx, s.branchID, app.ArriveInput{Code: b.Code, Shelf: "B-2"}, s.staff)
		noErr(t, err)
	}
	checked(t, "arrived", o.ID)
	return out
}

// JY-S1 (S54) through the whole flow: joined, two parcels forecast and taken
// in (34 and 15 days before asking), packed into one box with reinforcing,
// photos and insurance, the parcel coupon 1,000 off 100, a store balance
// and a transfer the store sees, a batch, the pickup point and its code.
func TestParcelFlow(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Ann")
	// the mark is the store's code and the member number
	var code string
	noErr(t, a.DB.QueryRow(ctx, `SELECT store_code FROM branches WHERE id=$1`, s.branchID).Scan(&code))
	if len(c.mark) != len(code)+6 || c.mark[:len(code)] != code {
		t.Fatalf("mark %q of store %q", c.mark, code)
	}
	pa := s.stored(t, c, 2000, 50000, 34)
	pb := s.stored(t, c, 2320, 30000, 15)

	// a parcel nobody forecast, its mark read off the label
	v, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: uniq("YT"), WarehouseID: s.wh, WeightG: 800, Mark: c.mark}, s.staff)
	noErr(t, err)
	if v.Status != "stored" || v.MemberID == nil || *v.MemberID != c.memberID {
		t.Fatalf("taken in by mark: %+v", v)
	}
	mine, err := a.MyParcels(ctx, s.slug, "", c.phone)
	noErr(t, err)
	if len(mine.Parcels) != 3 {
		t.Fatalf("my parcels: %+v", mine)
	}

	// asking to pack the two: no lines yet, nothing to pay at a pickup point
	_, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa, pb}, LineID: s.bulky,
		How: "pickup", PointID: s.point})
	noErr(t, err) // the bulky line takes general goods too; withdrawn below
	var withdrawn int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT shipment_id FROM parcels WHERE id=$1`, pa).Scan(&withdrawn))
	_, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa}, LineID: s.air,
		How: "pickup", PointID: s.point})
	wantCode(t, err, "PARCEL_NOT_STORED")
	checked(t, "asked to pack", withdrawn)
	_, err = a.CancelShipment(ctx, withdrawn, "", app.Actor{Type: "customer"})
	noErr(t, err)
	checked(t, "withdrawn", withdrawn)

	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa, pb}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.reinforce, s.photo}, Insure: true})
	noErr(t, err)
	o := s.shipment(t, placed.AccessToken)
	wantTotal(t, "asked", o, 0)
	if o.Parcel.Status != "requested" || o.DisplayStatus != "parcel_requested" || o.Parcel.DeclaredCny != 80000 {
		t.Fatalf("asked: %+v %+v", o.DisplayStatus, o.Parcel)
	}
	checked(t, "asked to pack", o.ID)

	// packed into one box 40 × 30 × 25, 4.32 kg: 5,000 g charged
	// freight 300.00 + 8 × 120.00 = 1,260.00; reinforcing 1 box 50.00;
	// photos 2 parcels 40.00; storage 4 days 20.00; insurance ¥800 × 7.5 ×
	// 2% = 120.00; 1,490.00
	o, err = a.PackShipment(ctx, s.branchID, o.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}},
		Done: []int64{s.reinforce, s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "quoted", o, 149000)
	want := map[string]int64{"运费（空运普货，计费 5 kg）": 126000, "加固包装": 5000, "开箱拍照": 4000, "仓储超期费（共 4 天）": 2000, "保价费": 12000}
	for _, it := range o.Items {
		if want[it.Name] != it.LineTotal {
			t.Fatalf("quoted lines %v", feeLines(o))
		}
	}
	if len(o.Items) != 5 || o.DisplayStatus != "parcel_quoted" || len(o.Parcel.Boxes) != 1 || o.Parcel.Boxes[0].ChargeG != 5000 {
		t.Fatalf("quoted: %v %s %+v", feeLines(o), o.DisplayStatus, o.Parcel.Boxes)
	}
	checked(t, "packed and quoted", o.ID)
	// nothing can be added to a parcel order: the customer's page offers no add-on
	if v := s.shipment(t, placed.AccessToken); v.Addon != nil && v.Addon.Open {
		t.Fatalf("a parcel order open to add-ons: %+v", v.Addon)
	}

	// a goods coupon is no use on a parcel order; the parcel coupon is
	goods := s.give(t, c.id, app.CouponStoreFree, 5000, 0, 7)
	cp := s.parcelCoupon(t, c.id, 10000, 100000)
	pv, err := a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, []int64{cp})
	noErr(t, err)
	if pv.Totals.Total != 139000 {
		t.Fatalf("with the coupon: %+v", pv.Totals)
	}
	for _, x := range pv.Coupons {
		if x.ID == goods && x.Usable {
			t.Fatalf("a goods coupon on a parcel order: %+v", x)
		}
	}
	// someone else's number cannot pay it
	_, other := customer(t)
	_, err = a.PayParcel(ctx, placed.AccessToken, other, app.ParcelPayInput{Way: "transfer"})
	wantCode(t, err, "NOT_YOURS")

	// a store balance of 330.00 (pay 300 get 30), the rest by GCash
	s.topupPaid(t, c.id, s.first, "cash")
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{CouponIDs: []int64{cp}, UseBalance: true,
		Way: "transfer", ChannelID: gcash(t), Ref: "GC123"})
	noErr(t, err)
	wantTotal(t, "paid", o, 139000)
	if o.CreditPaid != 33000 || o.DisplayStatus != "parcel_checking" || o.Parcel.PayClaim == nil || o.Parcel.PayClaim.Amount != 106000 {
		t.Fatalf("paid: credit %d %s %+v", o.CreditPaid, o.DisplayStatus, o.Parcel.PayClaim)
	}
	// the coupon's 100.00 over the lines by their amounts (S54)
	shares := []int64{}
	for _, it := range o.Items {
		shares = append(shares, it.DiscountShare)
	}
	if !slices.Equal(shares, []int64{8456, 336, 269, 134, 805}) {
		t.Fatalf("shares %v", feeLines(o))
	}
	checked(t, "coupon, balance and a transfer", o.ID)
	// paid: the price no longer moves
	_, err = a.ChangeLine(ctx, o.ID, s.sea, app.Actor{Type: "customer"})
	wantCode(t, err, "INVALID_STATE")
	o, err = a.ConfirmParcelPay(ctx, s.branchID, o.ID, true, s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.Parcel.Status != "ready" || o.AmountReceived == nil || *o.AmountReceived != 106000 {
		t.Fatalf("transfer seen: %s %s %v", o.PaymentStatus, o.Parcel.Status, o.AmountReceived)
	}
	checked(t, "transfer seen", o.ID)

	o = s.ship(t, o, s.air)
	if o.DisplayStatus != "parcel_at_point" || len(o.Parcel.PickupCode) != 6 {
		t.Fatalf("at the point: %s %q", o.DisplayStatus, o.Parcel.PickupCode)
	}
	found, err := a.FindPickup(ctx, s.branchID, o.Parcel.PickupCode)
	noErr(t, err)
	if found.ID != o.ID {
		t.Fatalf("found %d", found.ID)
	}
	wrong := "000000"
	if o.Parcel.PickupCode == wrong {
		wrong = "000001"
	}
	_, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: wrong}, s.staff)
	wantCode(t, err, "CODE_MISMATCH")
	o, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "picked_up" || o.PayType != "online" || o.DisplayStatus != "parcel_done" {
		t.Fatalf("picked up: %s %s %s", o.FulfillmentStatus, o.PayType, o.DisplayStatus)
	}
	checked(t, "picked up", o.ID)

	// reviewed for speed, packing and service (§4.8), not taste nor the rider
	rv, err := a.OrderReview(ctx, placed.AccessToken)
	noErr(t, err)
	if !rv.Parcel || !rv.CanReview || rv.Service {
		t.Fatalf("reviewable: %+v", rv)
	}
	cards, err := a.CustomerOrders(ctx, c.id, "parcel", "", 0)
	noErr(t, err)
	if cards.Orders[0].Token != placed.AccessToken || !cards.Orders[0].CanReview {
		t.Fatalf("the list offers the review: %+v", cards.Orders[0])
	}
	_, err = a.SubmitReview(ctx, placed.AccessToken, app.ReviewInput{Rating: 5, Packaging: 4})
	wantCode(t, err, "VALIDATION")
	_, err = a.SubmitReview(ctx, placed.AccessToken, app.ReviewInput{Rating: 5, Speed: 4, Packaging: 5, Service: 3, Comment: "到得快"})
	noErr(t, err)
	info, err := a.ParcelStore(ctx, s.slug, "", "")
	noErr(t, err)
	if r := info.Reviews; r == nil || r.Parcel != 1 || r.Speed != 4 || r.Packaging != 5 || r.Service != 3 || r.Goods != 0 {
		t.Fatalf("summary %+v", info.Reviews)
	}
	reviews, err := a.StoreReviews(ctx, s.slug, "", 0)
	noErr(t, err)
	if len(reviews.Reviews) != 1 || reviews.Reviews[0].Speed == nil || *reviews.Reviews[0].Speed != 4 || reviews.Reviews[0].Delivery != nil {
		t.Fatalf("reviews %+v", reviews.Reviews)
	}
	checked(t, "reviewed", o.ID)

	// the customer's list has it under parcels
	page, err := a.CustomerOrders(ctx, c.id, "parcel", "", 0)
	noErr(t, err)
	if !page.Parcels || len(page.Orders) != 2 || page.Orders[0].Parcel == nil || page.Orders[0].Parcel.Boxes != 1 ||
		!page.Orders[0].Reviewed || page.Orders[0].CanReview {
		t.Fatalf("parcel orders: %+v", page)
	}
	walletClean(t)
}

// JY-S4 (S57): the quote holds when the line's price changes; another line
// is priced at its price now; an expired quote is quoted again at today's
// prices, storage counted to today.
func TestParcelQuoteHolds(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Bea")
	// asked 8 days ago: A was in 34 days then, B 15
	pa := s.stored(t, c, 2000, 50000, 42)
	pb := s.stored(t, c, 2320, 30000, 23)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa, pb}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.reinforce, s.photo}, Insure: true})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET storage_to = storage_to - 8 WHERE order_id=$1`, placed.OrderID)
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}},
		Done: []int64{s.reinforce, s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "quoted", o, 149000)
	checked(t, "quoted", o.ID)
	cp := s.parcelCoupon(t, c.id, 10000, 100000)

	// the line goes up to 130.00 a step: the quote does not
	plan := s.airPlan
	plan.ExtraPrice = 13000
	lines, err := a.ParcelLines(ctx, s.branchID)
	noErr(t, err)
	for _, l := range lines {
		if l.ID == s.air {
			l.Plan = plan
			_, err = a.SaveParcelLine(ctx, s.branchID, s.air, *l, s.owner)
			noErr(t, err)
		}
	}
	pv, err := a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, []int64{cp})
	noErr(t, err)
	if pv.Totals.Total != 139000 {
		t.Fatalf("held: %+v", pv.Totals)
	}
	checked(t, "line's price changed", o.ID)

	// sea general: 5,000 g in "up to 10 kg", 475.00; the rest stays:
	// 475.00 + 50.00 + 40.00 + 20.00 + 120.00 = 705.00, below the coupon
	o, err = a.ChangeLine(ctx, o.ID, s.sea, app.Actor{Type: "customer"})
	noErr(t, err)
	wantTotal(t, "sea", o, 70500)
	checked(t, "another line", o.ID)
	pv, err = a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, []int64{cp})
	noErr(t, err)
	if pv.Totals.Total != 70500 {
		t.Fatalf("the coupon on 705.00: %+v", pv.Totals)
	}
	// back on air, now at 130.00: 300.00 + 8 × 130.00 = 1,340.00; 1,570.00
	o, err = a.ChangeLine(ctx, o.ID, s.air, app.Actor{Type: "customer"})
	noErr(t, err)
	wantTotal(t, "air again", o, 157000)
	checked(t, "back to the first line", o.ID)

	// the quote runs out: it cannot be paid; quoted again it counts storage
	// to today (A 42 days, 12 past; B 23): 1,340.00 + 50.00 + 40.00 + 60.00
	// + 120.00 = 1,610.00; with the coupon 1,510.00
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET quote_until = now() - interval '1 minute' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{CouponIDs: []int64{cp}, Way: "transfer",
		ChannelID: gcash(t)})
	wantCode(t, err, "QUOTE_EXPIRED")
	if o = s.shipment(t, placed.AccessToken); o.DisplayStatus != "parcel_expired" {
		t.Fatalf("expired: %s", o.DisplayStatus)
	}
	o, err = a.Requote(ctx, o.ID, app.Actor{Type: "customer"})
	noErr(t, err)
	wantTotal(t, "quoted again", o, 161000)
	checked(t, "quoted again", o.ID)
	total := int64(151000)
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{CouponIDs: []int64{cp}, Way: "transfer",
		ChannelID: gcash(t), ExpectedTotal: &total})
	noErr(t, err)
	wantTotal(t, "paid", o, 151000)
	checked(t, "paid", o.ID)
	// once paid, it is not quoted again
	_, err = a.Requote(ctx, o.ID, s.staff)
	wantCode(t, err, "INVALID_STATE")
	walletClean(t)
}

// JY-S2 (S55), asked by the store for its customer (代客): two boxes each
// rounded on its own, one too long; the parcel promotion 5,000 off 200;
// brought to the door (150.00, not in the threshold) and paid there to the
// rider (到付). A goods order of the same store takes none of it.
func TestParcelCashOnDelivery(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	at := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Ongpin St"})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Quezon", Fee: 15000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	promo := s.promo(t, app.PromotionInput{Name: "集运满5000减200", Scope: "parcel", Kind: "amount_off", Threshold: 500000, Value: 20000})
	c := s.join(t, "Cat")
	p1 := s.stored(t, c, 9000, 0, 1)
	p2 := s.stored(t, c, 3000, 0, 1)
	home := m(1000, 1000)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p1, p2}, LineID: s.air,
		How: "delivery", Address: "Quezon City", Lat: &home[0], Lng: &home[1], StaffNote: "微信说的", Source: "wechat"}, s.staff)
	noErr(t, err)
	o := s.shipment(t, placed.AccessToken)
	wantTotal(t, "asked", o, 15000)
	checked(t, "asked by the store", o.ID)
	o, err = a.PackShipment(ctx, s.branchID, o.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 9800, L: 50, W: 37, H: 40},
		{WeightG: 3210, L: 122, W: 20, H: 15}}}, s.staff)
	noErr(t, err)
	// freight 300.00 + 36 × 120.00 = 4,620.00, too long 1 box 500.00;
	// 5,120.00 − 200.00 + 150.00 = 5,070.00
	wantTotal(t, "quoted", o, 507000)
	if promoOf(t, o.ID) != promo || o.Totals.DeliveryFee != 15000 {
		t.Fatalf("quoted: promotion %d fee %d %v", promoOf(t, o.ID), o.Totals.DeliveryFee, feeLines(o))
	}
	checked(t, "quoted", o.ID)

	// paying at the door needs the store's yes for this member, whoever
	// says so (docs/SECURITY_REVIEW_NEW_MODULES.md R13)
	_, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	wantCode(t, err, "NO_COD")
	_, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cod"}, s.staff)
	wantCode(t, err, "NO_COD")
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.COD = true
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	noErr(t, a.SetParcelCOD(ctx, s.branchID, c.memberID, true, s.owner))
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	noErr(t, err)
	if o.PaymentStatus == "paid" || o.Parcel.Status != "ready" {
		t.Fatalf("cod: %s %s", o.PaymentStatus, o.Parcel.Status)
	}
	checked(t, "to pay at the door", o.ID)

	// a rider takes it only once its boxes are in
	_, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	wantCode(t, err, "INVALID_STATE")
	o = s.ship(t, o, s.air)
	if o.DisplayStatus != "parcel_arrived" || o.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("arrived: %s %s", o.DisplayStatus, o.FulfillmentStatus)
	}
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	checked(t, "on the way", o.ID)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 507000)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.FulfillmentStatus != "delivered" {
		t.Fatalf("delivered: %s %s", o.PaymentStatus, o.FulfillmentStatus)
	}
	checked(t, "delivered, paid to the rider", o.ID)

	// the goods side of the store: its order takes no parcel promotion
	g := s.place(t, "pickup", s.cart())
	if promoOf(t, g.ID) == promo {
		t.Fatalf("a parcel promotion on a goods order")
	}
	checked(t, "goods order", g.ID)
	walletClean(t)
}

// Paid at the store and cancelled before leaving: the parcels go back on the
// shelf and what was paid is given back (P6); an extra asked for and not
// done is not charged; the customer may withdraw only before paying. A
// parcel promotion of another line, and a goods promotion, do not touch it.
// At a pickup point the customer pays when they come, rounded off.
func TestParcelCancelAndPayAtPoint(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	s.promo(t, app.PromotionInput{Name: "海运九折", Scope: "parcel", Kind: "percent_off", Value: 1000, ParcelLines: []int64{s.sea}})
	gp := s.promo(t, app.PromotionInput{Name: "商品减10", Kind: "amount_off", Threshold: 1000, Value: 1000})
	c := s.join(t, "Dee")
	p := s.stored(t, c, 1500, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.reinforce, s.photo}})
	noErr(t, err)
	// 20 × 20 × 20: 1,334 g by volume, 1,500 g weighed → 1,500 g; 300.00 +
	// 120.00 = 420.00; photos 1 parcel 20.00; reinforcing not done
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}},
		Done: []int64{s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "quoted", o, 44000)
	if len(o.Items) != 2 || promoOf(t, o.ID) != 0 {
		t.Fatalf("quoted: %v promotion %d", feeLines(o), promoOf(t, o.ID))
	}
	checked(t, "quoted", o.ID)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.PaymentMethod != "prepaid" {
		t.Fatalf("paid at the store: %s %s", o.PaymentStatus, o.PaymentMethod)
	}
	checked(t, "paid at the store", o.ID)
	_, err = a.CancelShipment(ctx, o.ID, "", app.Actor{Type: "customer"})
	wantCode(t, err, "INVALID_STATE")
	o, err = a.CancelShipment(ctx, o.ID, "顾客不寄了", s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.DisplayStatus != "cancelled" {
		t.Fatalf("cancelled: %s %s", o.AcceptanceStatus, o.DisplayStatus)
	}
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM parcels WHERE id=$1`, p).Scan(&st))
	if st != "stored" {
		t.Fatalf("parcel after cancelling: %s", st)
	}
	checked(t, "cancelled", o.ID)
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	noErr(t, err)
	checked(t, "given back", o.ID)

	// again on sea general to the pickup point, paid there: 3,000 g (the
	// least) 285.00 + photos 20.00 = 305.00, 10% off (sea only) 30.50 →
	// 274.50, rounded off 4.50 → 270.00
	placed, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.sea,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.photo}})
	noErr(t, err)
	o, err = a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}},
		Done: []int64{s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "sea quoted", o, 27450)
	checked(t, "sea quoted", o.ID)
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.COD = true
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	noErr(t, a.SetParcelCOD(ctx, s.branchID, c.memberID, true, s.owner))
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	noErr(t, err)
	o = s.ship(t, o, s.sea)
	o, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode, PayType: "cash",
		Adjust: &app.Adjust{Mode: "round", Amount: 450}}, s.staff)
	noErr(t, err)
	wantTotal(t, "rounded off at the point", o, 27000)
	if o.PaymentStatus != "paid" || o.FulfillmentStatus != "picked_up" {
		t.Fatalf("picked up: %s %s", o.PaymentStatus, o.FulfillmentStatus)
	}
	checked(t, "paid at the point", o.ID)

	// a goods order takes the goods promotion, not the parcel one
	g := s.place(t, "pickup", s.cart())
	if promoOf(t, g.ID) != gp {
		t.Fatalf("goods order promotion %d", promoOf(t, g.ID))
	}
	checked(t, "goods order", g.ID)
	walletClean(t)
}

// The parcel checks catch fee lines that no longer work out (JY1, JY7,
// JY8, JY9): a box weighed again without quoting again, storage days
// counted wrong, a declared value changed after the quote, lines on a
// shipment not packed.
func TestParcelCheckCatches(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Eve")
	pa := s.stored(t, c, 2000, 50000, 34)
	pb := s.stored(t, c, 2320, 30000, 15)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa, pb}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.reinforce, s.photo}, Insure: true})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}},
		Done: []int64{s.reinforce, s.photo}}, s.staff)
	noErr(t, err)
	checked(t, "quoted", o.ID)
	catches := func(rule, sql, undo string) {
		t.Helper()
		tamper(t, sql, o.ID)
		bad, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		found := false
		for _, b := range bad {
			found = found || len(b) >= len(rule) && b[:len(rule)] == rule
		}
		if !found {
			t.Fatalf("%s not caught: %v", rule, bad)
		}
		tamper(t, undo, o.ID)
		checked(t, "put back", o.ID)
	}
	catches("JY1", `UPDATE parcel_boxes SET weight_g = 6000 WHERE order_id=$1`,
		`UPDATE parcel_boxes SET weight_g = 4320 WHERE order_id=$1`)
	catches("JY7", `UPDATE order_items SET fee_calc = jsonb_set(fee_calc, '{parcels,0,days}', '30') WHERE order_id=$1 AND fee_kind='storage'`,
		`UPDATE order_items SET fee_calc = jsonb_set(fee_calc, '{parcels,0,days}', '34') WHERE order_id=$1 AND fee_kind='storage'`)
	catches("JY8", `UPDATE parcel_shipments SET declared_cny = 90000 WHERE order_id=$1`,
		`UPDATE parcel_shipments SET declared_cny = 80000 WHERE order_id=$1`)
	catches("JY9", `UPDATE parcel_shipments SET status = 'requested' WHERE order_id=$1`,
		`UPDATE parcel_shipments SET status = 'quoted' WHERE order_id=$1`)
}

// Forecasting someone else's tracking number does not catch their parcel
// (docs/SECURITY_REVIEW_NEW_MODULES.md R14): the label's mark is checked at
// the warehouse, a parcel forecast or in without a name answers the same,
// and a member has a few hundred forecasts waiting at most; once in, the
// kind of goods is the warehouse's (R16).
func TestParcelForecastHijack(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	ann, bob := s.join(t, "Ann"), s.join(t, "Bob")
	tr := func() string { return fmt.Sprintf("YT%d", time.Now().UnixNano()%1e12+seq.Add(1)) }
	forecast := func(c parcelCustomer, tracking string) error {
		_, err := a.Forecast(ctx, s.slug, "", c.phone, []app.ForecastInput{{Tracking: tracking, Goods: "鞋", Qty: 1}})
		return err
	}

	// Bob forecasts Ann's parcel first; its label says Ann's mark
	x := tr()
	noErr(t, forecast(bob, x))
	wantCode(t, forecast(ann, x), "PARCEL_TAKEN")
	v, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: x, WarehouseID: s.wh, WeightG: 800, Mark: ann.mark}, s.staff)
	noErr(t, err)
	if v.Status != "problem" || v.Problem != "mismatch" || v.Mark != "" {
		t.Fatalf("taken in against another mark: %s %s %q", v.Status, v.Problem, v.Mark)
	}
	// the store checks and gives it to Ann
	v, err = a.GiveParcel(ctx, s.branchID, v.ID, ann.mark, s.staff)
	noErr(t, err)
	if v.Mark != ann.mark {
		t.Fatalf("given to %q", v.Mark)
	}
	// the label's mark is the forecaster's: theirs
	y := tr()
	noErr(t, forecast(ann, y))
	v, err = a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: y, WarehouseID: s.wh, WeightG: 800, Mark: ann.mark}, s.staff)
	noErr(t, err)
	if v.Status != "stored" || v.Mark != ann.mark {
		t.Fatalf("forecast and label agree: %s %q", v.Status, v.Mark)
	}
	// in without a name answers as forecast
	z := tr()
	_, err = a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: z, WarehouseID: s.wh, WeightG: 500}, s.staff)
	noErr(t, err)
	wantCode(t, forecast(bob, z), "PARCEL_TAKEN")

	// in, the kind of goods is the warehouse's
	_, err = a.EditMyParcel(ctx, s.slug, "", ann.phone, v.ID, app.ForecastInput{Goods: "鞋", Qty: 1, GoodsType: "battery"})
	noErr(t, err)
	var kind string
	noErr(t, a.DB.QueryRow(ctx, `SELECT goods_type FROM parcels WHERE id=$1`, v.ID).Scan(&kind))
	if kind == "battery" {
		t.Fatal("the customer changed the kind of goods of a parcel in")
	}

	// a few hundred waiting at most
	for i := 0; i < 5; i++ {
		var in []app.ForecastInput
		for j := 0; j < 50; j++ {
			in = append(in, app.ForecastInput{Tracking: tr(), Goods: "杂", Qty: 1})
		}
		_, err := a.Forecast(ctx, s.slug, "", bob.phone, in)
		if i < 4 {
			noErr(t, err)
		} else {
			wantCode(t, err, "TOO_MANY_FORECASTS")
		}
	}
}

// A parcel without a name shows no photo to customers: its outside mostly
// shows the label (docs/SECURITY_DESIGN.md SEC-4); a claim keeps one
// screenshot, the latest, apart from the store's photos (R21).
func TestParcelUnknownNoPhotos(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	ann, bob := s.join(t, "Ann"), s.join(t, "Bob")
	tracking := fmt.Sprintf("JT%d", time.Now().UnixNano()%1e12+seq.Add(1))
	v, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: tracking, WarehouseID: s.wh, WeightG: 700}, s.staff)
	noErr(t, err)
	v, err = a.AddParcelPhoto(ctx, s.branchID, v.ID, "outside", app.Upload{Data: slices.Clone(tinyJPEG)})
	noErr(t, err)
	photo := v.Photos[0].ID
	list, err := a.UnknownParcels(ctx, s.slug, "")
	noErr(t, err)
	if len(list) != 1 || list[0].Last4 != tracking[len(tracking)-4:] {
		t.Fatalf("unknown %+v", list)
	}
	for _, c := range []parcelCustomer{ann, bob} {
		_, err := a.CustomerParcelPhoto(ctx, c.phone, photo, false)
		wantCode(t, err, "NOT_FOUND")
	}
	// asking again and again keeps one screenshot; the store's photos stay free
	for i := 0; i < 10; i++ {
		noErr(t, a.ClaimParcel(ctx, s.slug, "", ann.phone, v.ID, tracking, &app.Upload{Data: slices.Clone(tinyJPEG)}))
	}
	var claims int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_photos WHERE parcel_id=$1 AND kind='claim'`, v.ID).Scan(&claims))
	if claims != 1 {
		t.Fatalf("%d claim screenshots", claims)
	}
	_, err = a.AddParcelPhoto(ctx, s.branchID, v.ID, "outside", app.Upload{Data: slices.Clone(tinyJPEG)})
	noErr(t, err)
	// given to Ann, it is hers to see
	_, err = a.GiveParcel(ctx, s.branchID, v.ID, ann.mark, s.staff)
	noErr(t, err)
	_, err = a.CustomerParcelPhoto(ctx, ann.phone, photo, false)
	noErr(t, err)
	_, err = a.CustomerParcelPhoto(ctx, bob.phone, photo, false)
	wantCode(t, err, "NOT_FOUND")
}
