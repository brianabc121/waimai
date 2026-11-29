package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The message assistant says offers in the pages' words: the samples in
// testdata/offer_texts.json are written by hand, and web/tests/offertext.test.mjs
// checks the pages against the same ones.
func TestOfferTextsAsThePages(t *testing.T) {
	raw, err := os.ReadFile("testdata/offer_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Fn, Lang, Cur, Want string
			In                  json.RawMessage
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Cases {
		tr := offerTr{lang: c.Lang}
		var in struct {
			Kind             string
			Threshold, Value int64
			MaxDiscount      *int64 `json:"max_discount"`
			DailyStart       string `json:"daily_start"`
			DailyEnd         string `json:"daily_end"`
			PerOrder         int    `json:"per_order"`
			PerDay           int    `json:"per_day"`
			Pay, Bonus       int64
			CouponKind       string `json:"coupon_kind"`
			CouponValue      int64  `json:"coupon_value"`
			CouponMin        int64  `json:"coupon_min"`
			CouponQty        int    `json:"coupon_qty"`
			Name             string
			N                int
		}
		if err := json.Unmarshal(c.In, &in); err != nil {
			t.Fatal(err)
		}
		var got string
		switch c.Fn {
		case "promo":
			got = offerPromoText(in.Kind, in.Threshold, in.Value, in.MaxDiscount, c.Cur, tr)
		case "dish":
			got = offerDishTag(in.Kind, in.Value, in.MaxDiscount, c.Cur, tr)
		case "hours":
			got = offerHours(in.DailyStart, in.DailyEnd, tr)
		case "limits":
			got = strings.Join(offerLimits(in.PerOrder, in.PerDay, tr), " · ")
		case "coupon":
			got = offerCouponText(in.Kind, in.Value, in.Threshold, c.Cur, tr)
		case "tier":
			got = offerTierText(in.Pay, in.Bonus, in.CouponKind, in.CouponValue, in.CouponMin, in.CouponQty, c.Cur, tr)
		case "gift":
			got = offerGiftText(in.Name, in.N, tr)
		default:
			t.Fatalf("unknown sample %q", c.Fn)
		}
		if got != c.Want {
			t.Errorf("%s %s %s: got %q, want %q", c.Fn, c.Lang, c.In, got, c.Want)
		}
	}
}

func TestOfferMoney(t *testing.T) {
	for _, c := range []struct {
		v    int64
		cur  string
		want string
	}{{123456789, "PHP", "₱1,234,567.89"}, {-2050, "USD", "-$20.50"}, {15050, "JPY", "¥151"}, {500000, "VND", "₫5,000"},
		{30000, "", "₱300"}, {1990, "XXX", "XXX 19.90"}} {
		if got := offerMoney(c.v, c.cur); got != c.want {
			t.Errorf("%d %s: got %q, want %q", c.v, c.cur, got, c.want)
		}
	}
	// a plural in a correction: the page's rule for "one" and "other"
	tr := offerTr{lang: "ru", fixes: map[string]string{"pr.limit_order": "Не больше {n, plural, one {# штуки} other {# штук}} в заказе"}}
	if got := tr.text("pr.limit_order", "n", 1); got != "Не больше 1 штуки в заказе" {
		t.Error(got)
	}
	if got := tr.text("pr.limit_order", "n", 5); got != "Не больше 5 штук в заказе" {
		t.Error(got)
	}
}
