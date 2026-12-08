package app

import (
	"slices"
	"testing"
)

// A batch's coupons may be for parcel orders (docs/PARCEL_DESIGN.md JY10):
// alone or with goods orders; a coupon off the delivery fee is for goods or
// parcel orders (the fee for bringing the boxes), never service orders.
func TestCouponBatchParcelKinds(t *testing.T) {
	cases := []struct {
		kind string
		in   []string
		want []string
	}{
		{CouponStoreThreshold, nil, []string{KindGoods}},
		{CouponStoreThreshold, []string{KindParcel}, []string{KindParcel}},
		{CouponStoreThreshold, []string{KindParcel, KindGoods, KindParcel}, []string{KindGoods, KindParcel}},
		{CouponStoreDelivery, []string{KindParcel}, []string{KindParcel}},
		{CouponStoreDelivery, []string{KindService}, nil},
		{CouponStoreThreshold, []string{"mall"}, nil},
	}
	for _, c := range cases {
		in := CouponBatchInput{Kind: c.kind, OrderKinds: c.in}
		err := in.cleanKinds()
		if c.want == nil {
			if err == nil {
				t.Errorf("%s %v: want an error, got %v", c.kind, c.in, in.OrderKinds)
			}
			continue
		}
		if err != nil || !slices.Equal(in.OrderKinds, c.want) {
			t.Errorf("%s %v: got %v %v, want %v", c.kind, c.in, in.OrderKinds, err, c.want)
		}
	}
}

// A coupon the store gives on its own (a top-up gift, a fan-group coupon)
// is for every kind of order the store sells; one off the delivery fee
// leaves service orders out; a store selling none of them (only hiring)
// gives one for goods orders (docs/PARCEL_DESIGN.md §21.3).
func TestStoreGivenCouponKinds(t *testing.T) {
	cases := []struct {
		modes []string
		kind  string
		want  []string
	}{
		{nil, CouponStoreFree, []string{KindGoods}},
		{[]string{"delivery", "pickup"}, CouponStoreFree, []string{KindGoods}},
		{[]string{"visit"}, CouponStoreFree, []string{KindService}},
		{[]string{"home"}, CouponStoreThreshold, []string{KindService}},
		{[]string{"parcel"}, CouponStoreFree, []string{KindParcel}},
		{[]string{"delivery", "pickup", "parcel"}, CouponStoreThreshold, []string{KindGoods, KindParcel}},
		{[]string{"dine_in", "visit"}, CouponStoreFree, []string{KindGoods, KindService}},
		{[]string{"delivery", "visit", "parcel"}, CouponStoreFree, []string{KindGoods, KindService, KindParcel}},
		{[]string{"delivery", "visit", "parcel"}, CouponStoreDelivery, []string{KindGoods, KindParcel}},
		{[]string{"visit"}, CouponStoreDelivery, []string{KindGoods}},
		{[]string{"hire"}, CouponStoreFree, []string{KindGoods}},
	}
	for _, c := range cases {
		got := storeKinds(&Branch{ServiceModes: c.modes}, c.kind)
		if !slices.Equal(got, c.want) {
			t.Errorf("%v %s: got %v, want %v", c.modes, c.kind, got, c.want)
		}
		// what it gives is always a set a batch may hold
		in := CouponBatchInput{Kind: c.kind, OrderKinds: got}
		if err := in.cleanKinds(); err != nil || !slices.Equal(in.OrderKinds, got) {
			t.Errorf("%v %s: %v is not a batch's set: %v %v", c.modes, c.kind, got, in.OrderKinds, err)
		}
	}
}
