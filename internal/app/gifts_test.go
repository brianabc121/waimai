package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Item marketing: buy an item, get another free (gifts.go).

// gifts are o's live gift lines.
func gifts(o *app.Order) []app.OrderItem {
	var out []app.OrderItem
	for _, it := range live(o) {
		if it.Gift {
			out = append(out, it)
		}
	}
	return out
}

func giftQty(o *app.Order) int {
	n := 0
	for _, it := range gifts(o) {
		n += it.Qty
	}
	return n
}

func (s *store) gift(t *testing.T, buy, give int64, per int64, scope string) int64 {
	t.Helper()
	return s.promo(t, app.PromotionInput{Name: "gift", Kind: app.KindGift, Value: per, ItemIDs: []int64{buy}, GiftItemID: &give, Scope: scope})
}

// docs/PRICING_CHECK.md sample S20: buy a tea, get a water free. Pickup, tax
// 12% on top, service 5%, packaging 10.00; tea 69.00, water 30.00.
//
//	2 teas + 2 free waters: 138.00, service 6.90, packaging 10.00, tax 154.90 × 12% = 18.59: 173.49
//	one tea voided (its water goes too): 69.00, service 3.45, tax 82.45 × 12% = 9.89: 92.34
//	a tea added again (and its water): 173.49
//	2 teas + a water bought + 2 free, "150 off 20": 168.00 − 20.00, service 7.40, tax 165.40 × 12% = 19.85: 185.25
func TestPricingSampleS20_BuyOneGetAnother(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	giftID := s.gift(t, s.tea, s.water, 1, "")
	s.promo(t, app.PromotionInput{Name: "150-20", Kind: "amount_off", Threshold: 15000, Value: 2000})

	// the quote shows the gift before the order is placed
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	if len(q.Lines) != 2 || !q.Lines[1].Gift || q.Lines[1].ItemID != s.water || q.Lines[1].Qty != 2 ||
		q.Lines[1].UnitPrice != 0 || q.Lines[1].LineTotal != 0 || q.Lines[1].GiftValue != 3000 || q.Lines[1].GiftFor != 1 {
		t.Fatalf("quote lines %+v", q.Lines)
	}
	// the gift's 60.00 does not count toward "150 off 20"
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	tt := o.Totals
	if tt.Subtotal != 13800 || tt.Discount != 0 || tt.ServiceCharge != 690 || tt.TaxAmount != 1859 || tt.Total != 17349 {
		t.Fatalf("two teas with gifts %+v", tt)
	}
	tea := itemByName(o, "tea")
	g := gifts(o)
	if len(g) != 1 || g[0].Qty != 2 || g[0].Name != "water" || g[0].UnitPrice != 0 || g[0].GiftFor == nil || *g[0].GiftFor != tea.ID ||
		g[0].DiscountShare != 0 || g[0].ServiceShare != 0 || g[0].TaxShare != 0 {
		t.Fatalf("gift lines %+v", g)
	}
	if len(o.Discounts) != 0 {
		t.Fatalf("a gift is not a discount: %+v", o.Discounts)
	}
	checked(t, "two teas, two free waters", o.ID)

	// a water bought as well reaches the threshold; the gift still takes nothing
	o2 := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}, {ItemID: s.water, Qty: 1}})
	tt = o2.Totals
	if tt.Subtotal != 16800 || tt.Discount != 2000 || tt.ServiceCharge != 740 || tt.TaxAmount != 1985 || tt.Total != 18525 {
		t.Fatalf("with a water bought %+v", tt)
	}
	for _, it := range o2.Items {
		want := map[bool]int64{true: 0, false: map[string]int64{"tea": 1643, "water": 357}[it.Name]}[it.Gift]
		if it.DiscountShare != want {
			t.Fatalf("%s gift=%v share %d, want %d", it.Name, it.Gift, it.DiscountShare, want)
		}
	}
	checked(t, "a water bought and two free", o2.ID)

	// the gift ended for new orders: the order keeps what it was placed with
	noErr(t, a.SetPromotionStatus(ctx, s.branchID, giftID, "ended", s.staff))

	// one tea sent back: its water goes with it, and nothing else changes
	o, err := a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	r, err := a.VoidLine(ctx, tea.ID, app.VoidInput{Qty: 1, Reason: "changed mind", ReasonKind: "customer"}, s.staff, true)
	noErr(t, err)
	o = r.Order
	tt = o.Totals
	if tt.Subtotal != 6900 || tt.ServiceCharge != 345 || tt.TaxAmount != 989 || tt.Total != 9234 || giftQty(o) != 1 {
		t.Fatalf("one tea voided %+v gifts %d", tt, giftQty(o))
	}
	if len(o.Voids) != 2 || o.Voids[1].Amount != 0 || o.Voids[1].Qty != 1 || o.Voids[1].Name != "water" {
		t.Fatalf("voids %+v", o.Voids)
	}
	checked(t, "one tea voided, its water too", o.ID)

	// the last tea cannot be voided (the free water alone is no order)
	_, err = a.VoidLine(ctx, tea.ID, app.VoidInput{Reason: "x", ReasonKind: "customer"}, s.staff, true)
	wantCode(t, err, "LAST_DISH")

	// a tea added: the gift promotion runs again, so it comes with a water
	s.gift(t, s.tea, s.water, 1, "")
	res, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}}, s.staff)
	noErr(t, err)
	o = res.Order
	if o.Totals.Total != 17349 || o.Totals.Subtotal != 13800 || giftQty(o) != 2 || len(gifts(o)) != 2 {
		t.Fatalf("tea added %+v gifts %+v", o.Totals, gifts(o))
	}
	checked(t, "a tea added with its water", o.ID)

	// the staff take one free water off by hand: no amount moves
	before := o.Totals
	r, err = a.VoidLine(ctx, gifts(o)[1].ID, app.VoidInput{Reason: "customer does not want it", ReasonKind: "customer"}, s.staff, true)
	noErr(t, err)
	o = r.Order
	if o.Totals != before || giftQty(o) != 1 {
		t.Fatalf("gift voided %+v, was %+v, gifts %d", o.Totals, before, giftQty(o))
	}
	checked(t, "a free water taken off", o.ID)

	// collected; the teas are refunded: a gift has nothing to give back, and
	// with every bought dish refunded the whole amount goes back
	for _, it := range live(o) {
		if it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", s.staff)
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = checkedHandoff(a, ctx, o.ID, s.staff)
	noErr(t, err)
	checked(t, "collected", o.ID)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(gifts(o)[0].ID, 1), Reason: "x", Method: "现金", Dry: true}, s.staff)
	wantCode(t, err, "GIFT_NO_REFUND")
	lines := refundLines(0, 0)[:0]
	for _, it := range live(o) {
		if !it.Gift {
			lines = append(lines, refundLines(it.ID, it.Qty)...)
		}
	}
	rq, o, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: lines, Reason: "x", Method: "现金", ReasonKind: "store"}, s.staff)
	noErr(t, err)
	if rq.Suggested != 17349 || o.Refunded != 17349 {
		t.Fatalf("refund of the teas %+v refunded %d", rq, o.Refunded)
	}
	checked(t, "both teas refunded", o.ID)
}

func TestGiftRules(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp

	// a gift the customer would have to choose a size for cannot be given
	_, err := a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Name: "g", Kind: app.KindGift, Value: 1,
		ItemIDs: []int64{s.tea}, GiftItemID: &s.chicken, AppliesDelivery: true}, s.staff)
	wantCode(t, err, "GIFT_HAS_OPTIONS")
	_, err = a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Name: "g", Kind: app.KindGift, Value: 1,
		ItemIDs: []int64{s.tea}, AppliesDelivery: true}, s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Name: "g", Kind: app.KindGift, Value: 10,
		ItemIDs: []int64{s.tea}, GiftItemID: &s.water, AppliesDelivery: true}, s.staff)
	wantCode(t, err, "VALIDATION")

	// two waters with every tea; the one in stock once with every water
	s.gift(t, s.tea, s.water, 2, "")
	s.gift(t, s.water, s.limited, 1, "")
	// a limit on water counts what is bought, not what is given
	s.promo(t, app.PromotionInput{Name: "one water", Kind: app.KindLimitOrder, Value: 1, ItemIDs: []int64{s.water}})

	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	if len(sf.Promotions) != 0 || len(sf.ItemGifts) != 2 || sf.ItemGifts[0].ItemID != s.tea || sf.ItemGifts[0].GiftItemID != s.water ||
		sf.ItemGifts[0].Qty != 2 || len(sf.DineItemGifts) != 0 {
		t.Fatalf("storefront promotions %+v gifts %+v dine %+v", sf.Promotions, sf.ItemGifts, sf.DineItemGifts)
	}

	// 3 teas: 6 free waters, over the limit of 1 a customer may buy
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 3}})
	if giftQty(o) != 6 || o.Totals.Subtotal != 20700 {
		t.Fatalf("three teas %+v gifts %d", o.Totals, giftQty(o))
	}
	checked(t, "three teas, six free waters", o.ID)

	// a gift earns no gift of its own; a water bought does. Two waters would
	// need two of the one in stock: that order goes on without the gift.
	s2 := newStore(t, false)
	s2.gift(t, s2.water, s2.limited, 1, "")
	o = s2.place(t, "pickup", []app.QuoteLineInput{{ItemID: s2.water, Qty: 2}})
	if giftQty(o) != 0 || len(o.Items) != 1 {
		t.Fatalf("no stock for two gifts: %+v", o.Items)
	}
	checked(t, "gift out of stock, order without it", o.ID)
	o = s2.place(t, "pickup", []app.QuoteLineInput{{ItemID: s2.water, Qty: 1}})
	if giftQty(o) != 1 || gifts(o)[0].Name != "limited" {
		t.Fatalf("one gift from stock: %+v", o.Items)
	}
	checked(t, "the last one in stock given away", o.ID)
	// the stock is used up: nobody can buy it, and the next water has no gift
	wantCode(t, s2.tryQuote("+639170000001", "pickup", []app.QuoteLineInput{{ItemID: s2.limited, Qty: 1}}), "ITEM_UNAVAILABLE")
	o3 := s2.place(t, "pickup", []app.QuoteLineInput{{ItemID: s2.water, Qty: 1}})
	if giftQty(o3) != 0 {
		t.Fatalf("gift without stock: %+v", o3.Items)
	}
	// the order with the gift is cancelled whole: the stock comes back
	o, err = a.Accept(ctx, o.ID, 0, s2.staff)
	noErr(t, err)
	r, err := a.VoidLine(ctx, gifts(o)[0].ID, app.VoidInput{Reason: "x"}, s2.staff, true)
	noErr(t, err)
	checked(t, "gift from stock voided", r.Order.ID)
	noErr(t, s2.tryQuote("+639170000001", "pickup", []app.QuoteLineInput{{ItemID: s2.limited, Qty: 1}}))

	// a sold-out gift: the order goes on without it
	s3 := newStore(t, false)
	s3.gift(t, s3.tea, s3.water, 1, "")
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET sold_out = true WHERE id=$1`, s3.water)
	noErr(t, err)
	o = s3.place(t, "pickup", []app.QuoteLineInput{{ItemID: s3.tea, Qty: 1}})
	if giftQty(o) != 0 {
		t.Fatalf("sold-out gift given: %+v", o.Items)
	}
}

// A table: each round's dishes come with their gifts; a dish voided takes
// its gift along. Tax 12% included, service 5%.
//
//	2 teas + 2 free waters: 138.00, service 6.90: 144.90
//	one tea voided: 69.00 + 3.45 = 72.45
func TestGiftDineIn(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	s.gift(t, s.tea, s.water, 1, "dine_in")
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	// the table's gift is not the delivery's
	if o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}); giftQty(o) != 0 {
		t.Fatalf("dine-in gift on a pickup order: %+v", o.Items)
	}
	tbl, _ := s.table(t, "G1")
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 2}), s.staff)
	noErr(t, err)
	o := bill.Order
	if o.Totals.Subtotal != 13800 || o.Totals.ServiceCharge != 690 || o.Totals.Total != 14490 || giftQty(o) != 2 {
		t.Fatalf("table %+v gifts %d", o.Totals, giftQty(o))
	}
	checked(t, "table: two teas, two free waters", o.ID)
	bill, err = a.VoidItem(ctx, itemByName(o, "tea").ID, "点错", 1, s.staff)
	noErr(t, err)
	o = bill.Order
	if o.Totals.Total != 7245 || giftQty(o) != 1 {
		t.Fatalf("table after void %+v gifts %d", o.Totals, giftQty(o))
	}
	checked(t, "table: one tea voided, its water too", o.ID)
}

// An order placed by staff for a customer gets the gift as well.
func TestGiftStaffOrder(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	s.gift(t, s.tea, s.water, 1, "")
	in := app.StaffOrderInput{Member: app.MemberInput{Name: "Ann", Phone: newPhone(), Source: "wechat"}, ServiceType: "pickup",
		Items: []app.StaffLine{{ItemID: s.tea, Qty: 2}}}
	q, err := a.StaffQuote(ctx, s.branchID, in)
	noErr(t, err)
	if len(q.Lines) != 2 || !q.Lines[1].Gift || q.Totals.Total != 17349 {
		t.Fatalf("staff quote %+v %+v", q.Lines, q.Totals)
	}
	p, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	if giftQty(p.Order) != 2 || p.Order.Totals.Total != 17349 {
		t.Fatalf("staff order %+v gifts %d", p.Order.Totals, giftQty(p.Order))
	}
	checked(t, "staff order with gifts", p.Order.ID)
}
