package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 活动召集 and money (docs/MEETUP_DESIGN.md HZ64–HZ66; PRICING_CHECK.md §4
// HZ-S1, BALANCE_CHECK.md §4 HZ-S2): a meetup has no money of its own; the
// coupon its check-in gives and the class's seats it books are priced and
// paid as any other. Every number below is worked out by hand.

func phoneOf(t *testing.T, customerID int64) string {
	t.Helper()
	var phone string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&phone))
	return phone
}

// HZ-S1: the store's 满300减50 (for delivery) given at a meetup's check-in;
// the next day a delivery order: 卤肉饭 150.00 × 2 = 300.00, packaging
// 10.00, delivery 49.00, no other offer.
//
//	the threshold 300.00 is the goods' 300.00: reached
//	to pay 300.00 − 50.00 + 10.00 + 49.00 = 309.00
//
// The order carries nothing of the meetup: one who claimed the same coupon
// on the store's page and ordered the same comes to the same, line by line.
func TestPricingSampleHZS1_MeetupCoupon(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=0, service_charge_bp=0, packaging_fee=1000 WHERE id=$1`, s.branchID)
	noErr(t, err)
	zone, err := testApp.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "马卡蒂", Fee: 4900, Active: true})
	noErr(t, err)
	cat, err := testApp.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "饭"})
	noErr(t, err)
	rice, err := testApp.SaveItem(ctx, s.branchID, 0, app.ItemInput{Name: "卤肉饭", Price: 15000, CategoryID: cat, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)
	batch := meetupBatch(t, s, "满300减50", app.CouponStoreThreshold, 5000, 30000)

	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.CouponBatch = batch })
	noErr(t, err)
	zhou := old(t)
	_, err = testApp.JoinMeetup(ctx, zhou, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	meetupAt(t, m.ID, 30*time.Minute)
	code, err := testApp.StoreCheckinCode(ctx, s.branchID, m.ID)
	noErr(t, err)
	noErr(t, testApp.CheckIn(ctx, zhou, m.ID, code.Token))
	var given int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coupon_id FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, zhou).Scan(&given))

	// the same coupon claimed on the store's page
	lin := old(t)
	claimed, err := testApp.ClaimCoupon(ctx, s.slug, batch, lin)
	noErr(t, err)

	order := func(who, coupon int64, step string) *app.Order {
		t.Helper()
		phone := phoneOf(t, who)
		ids := []int64{coupon}
		q, err := testApp.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &zone,
			Items: []app.QuoteLineInput{{ItemID: rice, Qty: 2}}, CouponIDs: &ids}, phone)
		noErr(t, err)
		p, err := testApp.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周",
			AddressLine: "Ayala Ave 1"})
		noErr(t, err)
		o, err := testApp.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		checked(t, step+" placed", o.ID)
		g := o.Totals
		if g.Subtotal != 30000 || g.PackagingFee != 1000 || g.DeliveryFee != 4900 || g.Discount != 5000 || g.MerchantDiscount != 5000 ||
			g.TaxAmount != 0 || g.ServiceCharge != 0 || g.Total != 30900 {
			t.Fatalf("%s: %+v; hand-worked 300.00 − 50.00 + 10.00 + 49.00 = 309.00", step, g)
		}
		if it := itemByName(o, "卤肉饭"); it.DiscountShare != 5000 {
			t.Fatalf("%s: the line's share %d, hand-worked 50.00", step, it.DiscountShare)
		}
		o, err = testApp.Accept(ctx, o.ID, 0, s.staff)
		noErr(t, err)
		checked(t, step+" accepted", o.ID)
		return o
	}
	a := order(zhou, given, "HZ-S1 the coupon of the meetup")
	b := order(lin, claimed.ID, "HZ-S1 the coupon of the store's page")
	if a.Totals != b.Totals {
		t.Fatalf("the same order, the same coupon: %+v / %+v", a.Totals, b.Totals)
	}
	var used string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM customer_coupons WHERE id=$1`, given).Scan(&used))
	if used != "used" {
		t.Fatalf("the coupon: %s", used)
	}
	stats, err := testApp.StoreMeetupStats(ctx, s.branchID, m.ID)
	noErr(t, err)
	if stats.Coupons != 1 || stats.Used != 1 {
		t.Fatalf("what it brought: %+v", stats)
	}
}

// HZ-S2 (BALANCE_CHECK.md §4): 甜心烘焙's meetup is a class's session, a
// seat 800.00 (12% tax in it), no offer or coupon. Ana holds 300.00 of
// refund balance at the store.
//
//	signed up: a seat, its service order 800.00, nothing taken yet
//	checked in at the desk, the bill: balance 300.00 + cash 500.00 = 800.00;
//	  Ana's balance 300.00 → 0; the store's books refund −300.00 + sales
//	  300.00 = 0 = minus what customers hold
//	another session, 3 seats taken (3 / 3), Dan first on the waitlist: Ana
//	  gives hers up before the class: nothing was taken, her balance stays
//	  300.00, no entry in the books; 3 → 2, Dan moves up with an order of
//	  his own (800.00, the price then): 3 / 3 again
func TestBalanceSampleHZS2_ClassMeetup(t *testing.T) {
	need(t)
	ctx := context.Background()
	p := newPlace(t)
	s := newClassShop(t)
	p.in(t, s.store, 0)
	room := s.kinds["教室"]
	bake := s.service(t, 0, app.ItemInput{Name: "亲子烘焙体验", Price: 80000, Service: &app.ServiceSpec{DurDo: 90, StaffNeed: 1,
		OnlineBookable: true, BookShape: app.ShapeClass, StaffIDs: []int64{s.staff["Ana"]}, RoomKinds: []int64{room}}})

	// Ana's 300.00: part of a pickup order refunded into her balance
	ana := old(t)
	phone := phoneOf(t, ana)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	if o.Totals.Total != 33800 {
		t.Fatalf("Ana's pickup order %d, hand-worked 169.00 × 2 = 338.00", o.Totals.Total)
	}
	o = finishPickup(t, o, s.staff0())
	_, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 2), Reason: "凉了", ToCredit: true,
		Consent: "in_person", Amount: i64(30000)}, s.staff0())
	noErr(t, err)
	checked(t, "HZ-S2 300.00 kept as a balance", o.ID)
	if c := creditAt(t, ana, s.branchID); c != 30000 {
		t.Fatalf("Ana's balance %d, hand-worked 300.00", c)
	}
	books := map[string]int64{"store_refund": -30000}
	wantBooks(t, "HZ-S2 before", storeBooks(t, s.branchID), books)

	// signed up from the meetup: a seat, an order, nothing taken
	x := classMeetupOf(t, s, bake, soon(90*time.Minute), 10, 10)
	j, err := testApp.JoinMeetup(ctx, ana, x.m.ID, app.MeetupJoinIn{Name: "Ana"})
	noErr(t, err)
	id := j.Seat.Order.OrderID
	o = s.order(t, id)
	checked(t, "HZ-S2 booked from the meetup", id)
	if o.Totals.Total != 80000 || o.Totals.TaxAmount != 8571 || o.Totals.Discount != 0 || o.CreditPaid != 0 || o.PaymentStatus == "paid" {
		t.Fatalf("booked: total %d tax %d discount %d balance %d %s; hand-worked 800.00, tax 800.00 × 12/112 = 85.71, nothing taken",
			o.Totals.Total, o.Totals.TaxAmount, o.Totals.Discount, o.CreditPaid, o.PaymentStatus)
	}
	if pg := x.card(t, ana); pg.Class == nil || pg.Class.Price != 80000 || pg.Going != 1 {
		t.Fatalf("its page reads the class's price: %+v going %d", pg.Class, pg.Going)
	}
	wantBooks(t, "HZ-S2 booked", storeBooks(t, s.branchID), books)

	// the day: checked in at the desk, the balance first, the rest in cash
	noErr(t, testApp.ArriveService(ctx, id, s.staff0()))
	checked(t, "HZ-S2 checked in", id)
	if pg := x.card(t, ana); pg.ArrivedAt == nil {
		t.Fatal("checked in at the desk is checked in to the meetup")
	}
	sp, err := testApp.RequestCreditCode(ctx, id, "", "spend", s.staff0())
	noErr(t, err)
	o, err = testApp.SpendCreditByCode(ctx, id, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff0())
	noErr(t, err)
	if o.CreditPaid != 30000 || o.Due != 50000 {
		t.Fatalf("the balance: %d, due %d; hand-worked 300.00 and 500.00", o.CreditPaid, o.Due)
	}
	checked(t, "HZ-S2 the balance paid 300.00", id)
	total := o.Totals.Total
	noErr(t, testApp.PayService(ctx, id, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion,
		AmountReceived: 50000, PayType: "cash", ExpectedTotal: &total}}, s.staff0()))
	o = s.order(t, id)
	checked(t, "HZ-S2 paid", id)
	if o.PaymentStatus != "paid" || o.Totals.Total != 80000 || o.CreditPaid != 30000 || o.Due != 50000 || o.PayType != "cash" ||
		o.Service.Status != app.SvcDone {
		t.Fatalf("paid: %s total %d balance %d, %d by %s, %s; hand-worked 800.00 = 300.00 + 500.00 in cash", o.PaymentStatus,
			o.Totals.Total, o.CreditPaid, o.Due, o.PayType, o.Service.Status)
	}
	if c := creditAt(t, ana, s.branchID); c != 0 {
		t.Fatalf("Ana's balance %d, hand-worked 0", c)
	}
	books["store_sales"] = 30000
	wantBooks(t, "HZ-S2 paid", storeBooks(t, s.branchID), books)
	walletClean(t)

	// given up before the class: nothing taken, nothing written
	bea := old(t)
	o, err = s.placeAs(t, phoneOf(t, bea), "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff0())
	_, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 2), Reason: "凉了", ToCredit: true,
		Consent: "in_person", Amount: i64(30000)}, s.staff0())
	noErr(t, err)
	books["store_refund"] = -60000
	wantBooks(t, "HZ-S2 Bea's 300.00", storeBooks(t, s.branchID), books)
	y := classMeetupOf(t, s, bake, soon(50*time.Hour), 10, 3)
	cal, dan := old(t), old(t)
	seats := map[int64]int64{}
	for _, who := range []int64{bea, cal, old(t), dan} {
		j, err := testApp.JoinMeetup(ctx, who, y.m.ID, app.MeetupJoinIn{Wait: who == dan})
		noErr(t, err)
		if j.Seat.Order != nil {
			seats[who] = j.Seat.Order.OrderID
		}
	}
	if pg := y.card(t, dan); pg.Going != 3 || pg.Mine != "wait" {
		t.Fatalf("3 / 3, Dan waits: going %d mine %s", pg.Going, pg.Mine)
	}
	var before int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals WHERE branch_id=$1`, s.branchID).Scan(&before))
	noErr(t, testApp.LeaveMeetup(ctx, bea, y.m.ID))
	o = s.order(t, seats[bea])
	checked(t, "HZ-S2 given up before the class", o.ID)
	if o.AcceptanceStatus != "cancelled" || o.CreditPaid != 0 || o.PaymentStatus == "paid" {
		t.Fatalf("given up: %s balance %d %s", o.AcceptanceStatus, o.CreditPaid, o.PaymentStatus)
	}
	var after int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals WHERE branch_id=$1`, s.branchID).Scan(&after))
	if after != before || creditAt(t, bea, s.branchID) != 30000 {
		t.Fatalf("given up: %d entries written, Bea holds %d; hand-worked none and 300.00", after-before, creditAt(t, bea, s.branchID))
	}
	wantBooks(t, "HZ-S2 given up", storeBooks(t, s.branchID), books)
	pg := y.card(t, dan)
	if pg.Going != 3 || pg.Mine != "going" {
		t.Fatalf("Dan moved up: going %d mine %s", pg.Going, pg.Mine)
	}
	var danOrder int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(x.order_id, 0) FROM meetup_people p JOIN class_seats x ON x.id = p.seat_id
		WHERE p.meetup_id=$1 AND p.customer_id=$2`, y.m.ID, dan).Scan(&danOrder))
	if danOrder == 0 {
		t.Fatal("Dan has an order once moved up")
	}
	checked(t, "HZ-S2 Dan moved up", danOrder)
	if o := s.order(t, danOrder); o.Totals.Total != 80000 || o.CreditPaid != 0 {
		t.Fatalf("Dan's order: %d, balance %d; hand-worked 800.00, nothing taken", o.Totals.Total, o.CreditPaid)
	}
	walletClean(t)
}
