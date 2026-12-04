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
