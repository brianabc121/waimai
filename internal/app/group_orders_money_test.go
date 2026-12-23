package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A group order's money (docs/USER_GROUP_DESIGN.md §12, docs/PRICING_CHECK.md
// §2 HD1–HD7, §3, §4 HD-S1 to HD-S10) through the real database: the order
// is priced like any other, every line remembers who added it, and what each
// one owes the one who paid is read from the order's own lines. Every step
// that writes or reads money is checked with CheckOrderMoney. The numbers
// were worked out by hand.

// gshop is a store with a group of three who order together; Ann starts
// every group order and pays.
type gshop struct {
	*store
	brand, gid    int64
	ann, bob, cat int64
	annPhone      string
	address       int64
	mod           func(*app.SettingsInput)
}

// set saves the store's settings as the hand samples have them, with one
// more change.
func (g *gshop) set(t *testing.T, more func(*app.SettingsInput)) {
	t.Helper()
	g.settings(t, func(in *app.SettingsInput) {
		in.TaxRateBP, in.TaxInclusive, in.ServiceChargeBP, in.PackagingFee = 0, false, 0, 0
		if g.mod != nil {
			g.mod(in)
		}
		if more != nil {
			more(in)
		}
	})
}

// newGShop makes the store of the hand samples: prices without tax, no
// service charge, no packaging fee, delivery at fee (mod changes that).
func newGShop(t *testing.T, fee int64, mod func(*app.SettingsInput)) *gshop {
	t.Helper()
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	s := newStore(t, false)
	g := &gshop{store: s, mod: mod, brand: mainBrand(t, s.branchID), ann: old(t), bob: old(t), cat: old(t)}
	g.set(t, nil)
	_, err := a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: fee, Active: true})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, g.ann).Scan(&g.annPhone))
	g.gid = ownGroup(t, g.ann)
	comeIn(t, g.gid, g.ann, g.bob, g.cat)
	lat, lng := 14.5547, 121.0244
	ad, err := a.SaveAddress(ctx, g.ann, 0, app.AddressInput{ContactName: "Ann", Phone: g.annPhone, PlaceName: "Tower",
		PlaceAddress: "1 Main St", Lat: &lat, Lng: &lng, Unit: "18F"})
	noErr(t, err)
	g.address = ad.ID
	return g
}

// start is Ann starting a group order for delivery to her address.
func (g *gshop) start(t *testing.T) int64 {
	t.Helper()
	m, err := testApp.GroupSend(context.Background(), g.ann, g.gid, app.GroupSendIn{Kind: "gorder",
		GOrder: &app.GOrderIn{Store: g.brand, ServiceType: "delivery", AddressID: &g.address}})
	noErr(t, err)
	if m.Kind != "gorder" || m.GOrder == nil || m.GOrder.State != "open" || !m.GOrder.Starter || m.Body != "" {
		t.Fatalf("the group order's message: %s", toJSON(t, m))
	}
	return m.GOrder.ID
}

func (g *gshop) add(t *testing.T, who, cart int64, items ...app.QuoteLineInput) {
	t.Helper()
	_, err := testApp.GroupOrderMine(context.Background(), who, cart, items, "zh")
	noErr(t, err)
}

func (g *gshop) quote(t *testing.T, cart int64, coupons ...int64) *app.Quote {
	t.Helper()
	if coupons == nil {
		coupons = []int64{}
	}
	q, err := testApp.CreateQuote(context.Background(), g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID,
		AddressID: &g.address, GroupCart: cart, CouponIDs: &coupons}, g.annPhone)
	noErr(t, err)
	return q
}

// order is Ann closing the group order and placing its order; the order
// comes to what the quote said, and what the quote said each one would owe
// is what they owe.
func (g *gshop) order(t *testing.T, cart int64, coupons ...int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	q := g.quote(t, cart, coupons...)
	p, err := a.PlaceOrder(ctx, g.slug, g.annPhone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != q.Totals.Total {
		t.Fatalf("placed %d, quoted %d", o.Totals.Total, q.Totals.Total)
	}
	checked(t, "placed", o.ID)
	var quoted []int64
	for _, p := range q.Group.People {
		quoted = append(quoted, p.Due)
	}
	if got := g.dues(t, g.ann, cart); !slices.Equal(got, quoted) {
		t.Fatalf("the quote said they would owe %v, they owe %v", quoted, got)
	}
	return o
}

func (g *gshop) page(t *testing.T, who, cart int64) *app.GOrderView {
	t.Helper()
	v, err := testApp.GroupOrder(context.Background(), who, cart, "zh")
	noErr(t, err)
	return v
}

// dues is what each one owes now, as who reads the group order's page: the
// people in the order they came, Ann first.
func (g *gshop) dues(t *testing.T, who, cart int64) []int64 {
	t.Helper()
	var out []int64
	for _, p := range g.page(t, who, cart).People {
		out = append(out, p.Due)
	}
	return out
}

func (g *gshop) want(t *testing.T, step string, cart int64, due ...int64) {
	t.Helper()
	if got := g.dues(t, g.bob, cart); !slices.Equal(got, due) {
		t.Fatalf("%s: they owe %v, by hand %v\n%s", step, got, due, toJSON(t, g.page(t, g.bob, cart)))
	}
}

// deliver takes a delivery to the door, paid in full.
func deliver(t *testing.T, s *store, o *app.Order) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	o, err := a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	for _, it := range o.Items {
		if it.NeedsPrep && it.PrepStatus != "cancelled" && it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderArrive(ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, o.Totals.Total)
	noErr(t, err)
	checked(t, "delivered", o.ID)
	return o
}

// refundOf gives lines of the order back for a reason; amount nil gives what
// the system suggests, which must be want.
func refundOf(t *testing.T, s *store, o *app.Order, kind string, want int64, amount *int64, lines ...app.OrderItem) {
	t.Helper()
	ctx, a := context.Background(), testApp
	in := app.RefundInput{ReasonKind: kind, Dry: true}
	for _, l := range lines {
		in.Lines = append(in.Lines, struct {
			ItemID int64 `json:"item_id"`
			Qty    int   `json:"qty"`
		}{l.ID, 1})
	}
	rq, _, err := a.Refund(ctx, o.ID, in, s.staff)
	noErr(t, err)
	if rq.Suggested != want {
		t.Fatalf("the refund suggests %d, by hand %d", rq.Suggested, want)
	}
	in.Dry, in.Amount, in.Method, in.Reason = false, amount, "现金", "x"
	_, _, err = a.Refund(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "refunded", o.ID)
}

func one(item int64) app.QuoteLineInput { return app.QuoteLineInput{ItemID: item, Qty: 1} }

// HD-S1 and what follows it: three people, 满 300 减 30, delivery 49.00.
func TestGroupOrderSampleHDS1(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	rice, noodles, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000), g.goods(t, "奶茶", 9000)
	g.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	three := func() (int64, *app.Order) {
		t.Helper()
		cart := g.start(t)
		g.add(t, g.ann, cart, one(rice))
		g.add(t, g.bob, cart, one(noodles))
		g.add(t, g.cat, cart, one(tea))
		return cart, g.order(t, cart)
	}

	// HD-S1. 150.00 + 180.00 + 90.00 = 420.00; 30.00 off shared 10.71 / 12.86 / 6.43; total 420.00 − 30.00 +
	// 49.00 = 439.00. Goods 139.29 / 167.14 / 83.57; the 49.00 is 16.34 / 16.33 / 16.33, the cent to Ann.
	cart, o := three()
	if o.Totals.Total != 43900 || o.Totals.Discount != 3000 || o.Totals.DeliveryFee != 4900 {
		t.Fatalf("HD-S1 totals: %+v", o.Totals)
	}
	if d := []int64{itemByName(o, "卤肉饭").DiscountShare, itemByName(o, "牛肉面").DiscountShare, itemByName(o, "奶茶").DiscountShare}; !slices.Equal(d, []int64{1071, 1286, 643}) {
		t.Fatalf("HD-S1 the 30.00 on the lines: %v", d)
	}
	g.want(t, "HD-S1", cart, 15563, 18347, 9990)
	v := g.page(t, g.bob, cart)
	if v.State != "ordered" || v.Order == nil || v.Order.Total != 43900 || v.Order.Whole != 4900 || v.Order.Token != "" || v.Order.PublicNo != o.PublicNo ||
		v.Due == nil || *v.Due != 18347 || v.AddressID != nil {
		t.Fatalf("HD-S1 as Bob reads it: %s", toJSON(t, v))
	}
	if p := v.People; len(p) != 3 || !p[0].Starter || p[0].Goods != 13929 || p[0].Share != 1634 || p[1].Goods != 16714 || p[1].Share != 1633 ||
		!p[1].Me || p[2].Goods != 8357 || p[2].Share != 1633 || p[0].Was != nil || p[1].Was != nil {
		t.Fatalf("HD-S1 the people: %s", toJSON(t, p))
	}
	// Ann reads what the others owe her together, and opens the order
	if va := g.page(t, g.ann, cart); va.Due == nil || *va.Due != 18347+9990 || va.Order.Token == "" || va.AddressID == nil {
		t.Fatalf("HD-S1 as Ann reads it: %s", toJSON(t, va))
	}
	// the store reads that three people ordered together and whose line is whose, never the group
	so, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if so.GroupPeople != 3 || itemByName(so, "卤肉饭").Who != 1 || itemByName(so, "牛肉面").Who != 2 || itemByName(so, "奶茶").Who != 3 {
		t.Fatalf("the store's order: %d people, %s", so.GroupPeople, toJSON(t, so.Items))
	}
	var name string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM chat_groups WHERE id=$1`, g.gid).Scan(&name))
	if strings.Contains(toJSON(t, so), name) {
		t.Fatal("the store's order names the group")
	}
	// in Ann's own list it is a group order of that group; it is in nobody else's list
	list, err := a.CustomerOrders(ctx, g.ann, "all", "", 0)
	noErr(t, err)
	if len(list.Orders) != 1 || list.Orders[0].GroupOrder != cart || list.Orders[0].GroupName != name {
		t.Fatalf("Ann's orders: %s", toJSON(t, list.Orders))
	}
	if list, err := a.CustomerOrders(ctx, g.bob, "all", "", 0); err != nil || len(list.Orders) != 0 {
		t.Fatalf("Bob's orders: %s %v", toJSON(t, list), err)
	}

	// HD-S6 (HD6, HD7): delivered; Cat's tea goes back for her own reason. The other two still reach 300.00
	// and keep the 30.00: 439.00 − (330.00 − 30.00 + 49.00) = 90.00 back. Her tea came to 83.57: all of it
	// off, 6.43 over, off the 49.00: 42.57 = 21.29 + 21.28. Ann 160.58, Bob 188.42, Cat 0.
	o = deliver(t, g.store, o)
	refundOf(t, g.store, o, "customer", 9000, nil, itemByName(o, "奶茶"))
	g.want(t, "HD-S6", cart, 16058, 18842, 0)
	v = g.page(t, g.cat, cart)
	if p := v.People; p[0].Was == nil || *p[0].Was != 15563 || p[2].Was == nil || *p[2].Was != 9990 || p[2].Lines[0].Back != 1 ||
		v.Order.Refunded != 9000 || v.Order.Whole != 4257 || *v.Due != 0 {
		t.Fatalf("HD-S6 as Cat reads it: %s", toJSON(t, v))
	}
	// then Bob's noodles for the store's fault, which keeps the 30.00 in proportion: before, without the tea,
	// 330.00 − 23.57 + 49.00 = 355.43; after 150.00 − 10.71 + 49.00 = 188.29: 167.14 back, what the noodles
	// came to. 439.00 − 90.00 − 167.14 = 181.86 is left, all Ann's: her rice 139.29 and 42.57 of the rest.
	refundOf(t, g.store, o, "store", 16714, nil, itemByName(o, "牛肉面"))
	g.want(t, "after the noodles", cart, 18186, 0, 0)
	// and Ann's rice, the last dish: everything left goes back (S11), nobody owes anything
	refundOf(t, g.store, o, "store", 18186, nil, itemByName(o, "卤肉饭"))
	g.want(t, "all given back", cart, 0, 0, 0)

	// HD-S9: the same order again; Bob's noodles go back for his own reason, and the other two no longer
	// reach 300.00: 439.00 − (240.00 + 49.00) = 150.00 back, not the 167.14 the noodles came to. The 17.14
	// stays Bob's, who has nothing left and shares no fee: Ann 139.29 + 24.50, Cat 83.57 + 24.50.
	cart, o = three()
	o = deliver(t, g.store, o)
	refundOf(t, g.store, o, "customer", 15000, nil, itemByName(o, "牛肉面"))
	g.want(t, "HD-S9", cart, 16379, 1714, 10807)

	// HD-S8: the same order; the store gives back only 50.00 for Cat's tea (its fault: 439.00 − (330.00 −
	// 23.57 + 49.00) = 83.57 suggested). 33.57 stays Cat's: Ann 139.29 + 24.50, Bob 167.14 + 24.50.
	cart, o = three()
	o = deliver(t, g.store, o)
	less := int64(5000)
	refundOf(t, g.store, o, "store", 8357, &less, itemByName(o, "奶茶"))
	g.want(t, "HD-S8", cart, 16379, 19164, 3357)

	// taken off before it leaves the store (退货): Bob's noodles, the store's fault. The order is priced
	// again and keeps 30 × 240/420 = 17.14 of the offer: 240.00 − 17.14 + 49.00 = 271.86; on the lines
	// 10.71 / 6.43. Ann 139.29 + 24.50, Cat 83.57 + 24.50; Bob has no line and owes nothing.
	cart, o = three()
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	_, err = a.VoidLine(ctx, itemByName(o, "牛肉面").ID, app.VoidInput{Reason: "卖完了", ReasonKind: "store"}, g.staff, true)
	noErr(t, err)
	checked(t, "voided", o.ID)
	g.want(t, "after the void", cart, 16379, 0, 10807)
	if v := g.page(t, g.bob, cart); v.Order.Total != 27186 || !v.People[1].Lines[0].Gone || *v.People[1].Was != 18347 {
		t.Fatalf("after the void, as Bob reads it: %s", toJSON(t, v))
	}

	// Ann adds to the order afterwards (加单): the line is hers. A side at 30.00: 450.00, the 30.00 shared
	// 10.00 / 12.00 / 6.00 / 2.00; total 450.00 − 30.00 + 49.00 = 469.00. Ann 140.00 + 28.00 + 16.34, Bob
	// 168.00 + 16.33, Cat 84.00 + 16.33.
	side := g.goods(t, "小菜", 3000)
	cart, o = three()
	tok := g.page(t, g.ann, cart).Order.Token
	o, err = a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{one(side)}})
	noErr(t, err)
	checked(t, "added to", o.ID)
	if o.Totals.Total != 46900 {
		t.Fatalf("after adding the side: %+v", o.Totals)
	}
	g.want(t, "after adding to it", cart, 18434, 18433, 10033)
	so, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if itemByName(so, "小菜").Who != 1 || so.GroupPeople != 3 {
		t.Fatalf("the line added afterwards is Ann's: %s", toJSON(t, so.Items))
	}

	// the order cancelled before the store takes it: nobody owes anything
	cart, o = three()
	_, err = a.CustomerCancel(ctx, g.page(t, g.ann, cart).Order.Token)
	noErr(t, err)
	checked(t, "cancelled", o.ID)
	g.want(t, "cancelled", cart, 0, 0, 0)
	if v := g.page(t, g.bob, cart); v.State != "cancelled" || v.Due != nil {
		t.Fatalf("a cancelled order's group order: %s", toJSON(t, v))
	}
}

// HD-S2, HD-S7 and HD-S10: two people, Ann's own coupons (25.00 off, 20.00
// off the delivery), delivery 59.00, packaging 5.00.
func TestGroupOrderSampleHDS2(t *testing.T) {
	g := newGShop(t, 5900, func(in *app.SettingsInput) { in.PackagingFee = 500 })
	tea, chicken := g.goods(t, "奶茶", 9000), g.goods(t, "炸鸡", 20000)
	two := func() (int64, *app.Order) {
		t.Helper()
		free := g.give(t, g.ann, app.CouponStoreFree, 2500, 0, 7)
		ship := g.give(t, g.ann, app.CouponStoreDelivery, 2000, 0, 7)
		cart := g.start(t)
		g.add(t, g.ann, cart, app.QuoteLineInput{ItemID: tea, Qty: 2})
		g.add(t, g.bob, cart, one(chicken))
		return cart, g.order(t, cart, free, ship)
	}
	// HD-S2. 180.00 + 200.00 = 380.00; 25.00 off shared 11.84 / 13.16; total 380.00 − 25.00 + 59.00 − 20.00
	// + 5.00 = 399.00. Goods 168.16 / 186.84; the rest 44.00, 22.00 each.
	cart, o := two()
	if o.Totals.Total != 39900 {
		t.Fatalf("HD-S2 totals: %+v", o.Totals)
	}
	g.want(t, "HD-S2", cart, 19016, 20884)
	// HD-S7: delivered; one of Ann's two teas goes back for her own reason: 399.00 − (290.00 − 25.00 + 59.00
	// − 20.00 + 5.00) = 90.00. The one tea came to 168.16 − 84.08 = 84.08: 5.92 over, off the 44.00: 38.08,
	// 19.04 each. Ann 84.08 + 19.04, Bob 186.84 + 19.04.
	o = deliver(t, g.store, o)
	refundOf(t, g.store, o, "customer", 9000, nil, itemByName(o, "奶茶"))
	g.want(t, "HD-S7", cart, 10312, 20588)

	// HD-S10: the same order; one refund for one of Ann's teas and Bob's chicken, of which the store gives
	// back 200.00 (399.00 − (90.00 − 25.00 + 59.00 − 20.00 + 5.00) = 290.00 suggested). They came to 84.08
	// and 186.84: 62.07 and 137.93 off, 22.01 and 48.91 stay with them. 199.00 is left: Ann's other tea
	// 84.08 + 22.01 and all of the 44.00, Bob 48.91.
	cart, o = two()
	o = deliver(t, g.store, o)
	short := int64(20000)
	refundOf(t, g.store, o, "customer", 29000, &short, itemByName(o, "奶茶"), itemByName(o, "炸鸡"))
	g.want(t, "HD-S10", cart, 15009, 4891)
}

// HD-S3 and HD-S3b: the platform's coupon comes off the order, not off its
// lines; HD-S4: tax and service charge on top go with each one's own lines;
// HD-S5: tax inside the prices.
func TestGroupOrderSampleHDS3S4S5(t *testing.T) {
	g := newGShop(t, 4900, nil)
	rice, noodles, candy := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000), g.goods(t, "糖", 1000)
	// HD-S3 (HD4a). 150.00 + 10.00 + 49.00 − 80.00 = 129.00. The 80.00 is 31.00 more than the fee: that
	// comes off the goods in proportion, 29.06 / 1.94. Ann 120.94, Bob 8.06.
	big := g.give(t, g.ann, app.CouponPlatformFree, 8000, 0, 7)
	cart := g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(candy))
	o := g.order(t, cart, big)
	if o.Totals.Total != 12900 || o.Totals.PlatformSubsidy != 8000 {
		t.Fatalf("HD-S3 totals: %+v", o.Totals)
	}
	g.want(t, "HD-S3", cart, 12094, 806)
	if v := g.page(t, g.bob, cart); v.Order.Whole != -3100 || v.People[0].Share != -2906 || v.People[1].Share != -194 {
		t.Fatalf("HD-S3 as Bob reads it: %s", toJSON(t, v))
	}
	// HD-S3b. 150.00 + 180.00 + 49.00 − 30.00 = 349.00: the 30.00 takes the fee down to 19.00, 9.50 each.
	small := g.give(t, g.ann, app.CouponPlatformFree, 3000, 0, 7)
	cart = g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(noodles))
	o = g.order(t, cart, small)
	if o.Totals.Total != 34900 {
		t.Fatalf("HD-S3b totals: %+v", o.Totals)
	}
	g.want(t, "HD-S3b", cart, 15950, 18950)

	// HD-S4: the store of sample S1 (tax 12% and service 5% on top, packaging 10.00, delivery 69.00). Ann two
	// chickens 338.00 + 16.90 + 42.59 = 397.49, Bob a water 30.00 + 1.50 + 3.78 = 35.28; total 512.97, the
	// rest 80.20 (delivery, packaging and its tax 1.20), 40.10 each.
	h := newGShop(t, 6900, func(in *app.SettingsInput) { in.TaxRateBP, in.ServiceChargeBP, in.PackagingFee = 1200, 500, 1000 })
	cart = h.start(t)
	h.add(t, h.ann, cart, app.QuoteLineInput{ItemID: h.chicken, Qty: 2, OptionIDs: []int64{h.spiceMild}})
	h.add(t, h.bob, cart, one(h.water))
	o = h.order(t, cart)
	if o.Totals.Total != 51297 {
		t.Fatalf("HD-S4 totals: %+v", o.Totals)
	}
	h.want(t, "HD-S4", cart, 43759, 7538)

	// HD-S5: prices that include 12% tax, packaging 5.00, delivery 69.00. Ann 100.00, Bob 60.00: 160.00 +
	// 5.00 + 69.00 = 234.00, the tax is inside the prices. The rest 74.00, 37.00 each.
	k := newGShop(t, 6900, func(in *app.SettingsInput) { in.TaxRateBP, in.TaxInclusive, in.PackagingFee = 1200, true, 500 })
	bun, soup := k.goods(t, "包子", 10000), k.goods(t, "汤", 6000)
	cart = k.start(t)
	k.add(t, k.ann, cart, one(bun))
	k.add(t, k.bob, cart, one(soup))
	o = k.order(t, cart)
	if o.Totals.Total != 23400 || o.Totals.TaxAmount != 1768 {
		t.Fatalf("HD-S5 totals: %+v", o.Totals)
	}
	k.want(t, "HD-S5", cart, 13700, 9700)
}

// What comes free with a line is whose line it is; the check catches an
// order whose lines name someone who is not of the group order, and an
// ordinary order that names anyone.
func TestGroupOrderLinesAndCheck(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	rice, tea, candy := g.goods(t, "卤肉饭", 15000), g.goods(t, "奶茶", 9000), g.goods(t, "糖", 1000)
	g.gift(t, tea, candy, 1, "delivery")
	cart := g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(tea))
	q := g.quote2(t, cart)
	if len(q.Lines) != 3 || q.Lines[0].Who != 1 || q.Lines[1].Who != 2 || !q.Lines[2].Gift || q.Lines[2].Who != 2 {
		t.Fatalf("the quote's lines: %s", toJSON(t, q.Lines))
	}
	if strings.Contains(toJSON(t, q), "added_by") {
		t.Fatal("the quote tells the page who the customers are")
	}
	o := g.order(t, cart)
	so, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if c := itemByName(so, "糖"); !c.Gift || c.Who != 2 {
		t.Fatalf("the gift is Bob's: %s", toJSON(t, so.Items))
	}
	// 150.00 + 90.00 + 49.00 = 289.00: 174.50 / 114.50
	g.want(t, "with a gift", cart, 17450, 11450)

	// a line that names a stranger: HD2, and the pages' sums no longer match the lines (HD3)
	stranger, _ := customer(t)
	tamper(t, `UPDATE order_items SET added_by=$2 WHERE order_id=$1 AND name='奶茶'`, o.ID, stranger)
	bad, err := a.CheckOrderMoney(ctx, o.ID)
	noErr(t, err)
	if !hasRule(bad, "HD2") || !hasRule(bad, "HD3") {
		t.Fatalf("a stranger's line: %v", bad)
	}
	tamper(t, `UPDATE order_items SET added_by=$2 WHERE order_id=$1 AND name='奶茶'`, o.ID, g.bob)
	checked(t, "put back", o.ID)
	// what was written down when it was placed no longer adds up: HD5
	tamper(t, `UPDATE group_cart_payers SET owed = owed + 1 WHERE cart_id=$1 AND customer_id=$2`, cart, g.bob)
	if bad, err := a.CheckOrderMoney(ctx, o.ID); err != nil || !hasRule(bad, "HD5") {
		t.Fatalf("a cent more owed at placing: %v %v", bad, err)
	}
	tamper(t, `UPDATE group_cart_payers SET owed = owed - 1 WHERE cart_id=$1 AND customer_id=$2`, cart, g.bob)
	checked(t, "put back", o.ID)
	// an ordinary order names nobody
	plain := g.place(t, "pickup", []app.QuoteLineInput{one(rice)})
	checked(t, "an ordinary order", plain.ID)
	tamper(t, `UPDATE order_items SET added_by=$2 WHERE order_id=$1`, plain.ID, g.bob)
	if bad, err := a.CheckOrderMoney(ctx, plain.ID); err != nil || !hasRule(bad, "HD2") {
		t.Fatalf("an ordinary order naming someone: %v %v", bad, err)
	}
	tamper(t, `UPDATE order_items SET added_by=NULL WHERE order_id=$1`, plain.ID)
}

// quote2 is the quote of a group order that still takes goods, closed first.
func (g *gshop) quote2(t *testing.T, cart int64) *app.Quote {
	t.Helper()
	_, err := testApp.GroupOrderClose(context.Background(), g.ann, cart, "zh")
	noErr(t, err)
	return g.quote(t, cart)
}

func hasRule(bad []string, rule string) bool {
	return slices.ContainsFunc(bad, func(s string) bool { return strings.HasPrefix(s, rule+" ") })
}
