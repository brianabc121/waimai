package app_test

// The bill page by page (docs/MERCHANT_PERF_DESIGN.md SD9; docs/
// PRICING_CHECK.md §4, SD-S1): its sums are the whole period's on every page,
// and the same as the summary's and the Excel file's.

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

func TestPricingSampleSDS1_BillPages(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", PackagingFee: 1000, AcceptTimeoutMinutes: 10,
		DeliveryEnabled: true, PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	s.promo(t, app.PromotionInput{Name: "满300减50", Kind: "amount_off", Threshold: 30000, Value: 5000, AppliesDelivery: true, AppliesPickup: true})
	cust, phone := customer(t)
	storeCoupon := s.give(t, cust, app.CouponStoreFree, 2000, 0, 30)
	platformCoupon := s.give(t, cust, app.CouponPlatformFree, 1500, 0, 30)

	place := func(step, service string, total int64, coupons []int64, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		in := app.QuoteInput{ServiceType: service, Items: lines, CouponIDs: &coupons}
		if service == "delivery" {
			in.ZoneID = &s.zoneID
		}
		q, err := a.CreateQuote(ctx, s.slug, in, phone)
		noErr(t, err)
		if q.Totals.Total != total {
			t.Fatalf("%s: %d, by hand %d", step, q.Totals.Total, total)
		}
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
		noErr(t, err)
		checked(t, step, p.OrderID)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		return o
	}
	// by hand: 338.00 + 30.00 + 10.00 + 69.00 − 50.00 = 397.00
	o1 := place("第一单：活动", "delivery", 39700, []int64{}, app.QuoteLineInput{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, app.QuoteLineInput{ItemID: s.water, Qty: 1})
	deliver(t, s, o1)
	checked(t, "第一单送达", o1.ID)
	// 69.00 + 60.00 + 10.00 − 20.00 − 15.00 = 104.00
	o2 := place("第二单：两张券", "pickup", 10400, []int64{storeCoupon, platformCoupon}, app.QuoteLineInput{ItemID: s.tea, Qty: 1}, app.QuoteLineInput{ItemID: s.water, Qty: 2})
	finishPickup(t, o2, s.staff)
	checked(t, "第二单取走", o2.ID)
	// 30.00 + 10.00 = 40.00, cancelled
	o3 := place("第三单：取消", "pickup", 4000, []int64{}, app.QuoteLineInput{ItemID: s.water, Qty: 1})
	_, err = a.Reject(ctx, o3.ID, 0, "没有水了", s.staff)
	noErr(t, err)
	checked(t, "第三单取消", o3.ID)
	// 138.00 + 10.00 + 69.00 = 217.00
	o4 := place("第四单：没有优惠", "delivery", 21700, []int64{}, app.QuoteLineInput{ItemID: s.tea, Qty: 2})
	deliver(t, s, o4)
	checked(t, "第四单送达", o4.ID)

	defer app.SetBillPage(2)()
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format(time.DateOnly)
	// the platform's fee, 5% of a mall order without the delivery (FW4): 328.00 → 16.40, 119.00 → 5.95, 148.00 → 7.40
	want := app.BillOrder{Food: 63500, DeliveryFee: 13800, Promotion: 5000, StoreFree: 2000, PlatformFree: 1500, Paid: 71800, Takings: 73300, PlatformFee: 2975}
	for page, rows := range [][]int64{1: {o4.ID, o3.ID}, 2: {o2.ID, o1.ID}, 3: {}} {
		if page == 0 {
			continue
		}
		l, err := a.BillsPage(ctx, s.branchID, nil, day, day, "", page)
		noErr(t, err)
		got := []int64{}
		for _, o := range l.Orders {
			got = append(got, o.ID)
		}
		if !reflect.DeepEqual(got, rows) || !reflect.DeepEqual(l.Sum, want) || l.Count != 4 || l.Done != 3 || l.Shown != len(rows) || l.Page != page || l.Size != 2 {
			t.Fatalf("SD-S1 page %d: orders %v (want %v), %d of %d, sum %+v\nwant %+v", page, got, rows, l.Done, l.Count, l.Sum, want)
		}
	}
	// the Excel file adds up its own rows
	file, err := a.BillsFile(ctx, s.branchID, nil, day, day, "")
	noErr(t, err)
	if !reflect.DeepEqual(file.Sum, want) || file.Count != 4 || file.Done != 3 || len(file.Orders) != 4 {
		t.Fatalf("SD-S1 the file: %d orders, sum %+v", len(file.Orders), file.Sum)
	}
	// the summary: 70.00 the store's (50 + 20), 15.00 the platform's
	sum, err := a.BillSummary(ctx, s.branchID, nil, day, day)
	noErr(t, err)
	if sum.Orders != 3 || sum.Cancelled != 1 || sum.Food != 63500 || sum.MerchantDiscount != 7000 || sum.PlatformDiscount != 1500 || sum.Paid != 71800 || sum.Takings != 73300 {
		t.Fatalf("SD-S1 the summary: %+v", sum)
	}
	// some orders only: their own sums
	for f, w := range map[string]struct {
		count, done   int
		paid, takings int64
	}{"coupon": {1, 1, 10400, 11900}, "none": {2, 1, 21700, 21700}, "promotion": {1, 1, 39700, 39700}, app.CouponStoreDelivery: {}} {
		l, err := a.BillsPage(ctx, s.branchID, nil, day, day, f, 1)
		noErr(t, err)
		if l.Count != w.count || l.Done != w.done || l.Sum.Paid != w.paid || l.Sum.Takings != w.takings {
			t.Fatalf("SD-S1 %s: %d of %d, paid %d, takings %d; want %+v", f, l.Done, l.Count, l.Sum.Paid, l.Sum.Takings, w)
		}
	}
	// the stable interface's read: its rows end somewhere, its total does not
	l, err := a.Bills(ctx, s.branchID, nil, day, day, "")
	noErr(t, err)
	if !reflect.DeepEqual(l.Sum, want) || l.Shown != 4 || l.Count != 4 {
		t.Fatalf("SD-S1 the interface: %+v", l)
	}
}
