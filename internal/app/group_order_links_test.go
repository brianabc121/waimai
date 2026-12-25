package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A group order out of a group (docs/MERCHANT_GROUP_ORDER_DESIGN.md §10,
// FX1–FX10, HD8): started on a store's page, opened by its link by whoever
// has it, joined under a name of one's own, a starter who puts one out,
// turns the link off or gives it a new one, and a starter who treats
// everyone. The money steps are checked with CheckOrderMoney (HD-S11 worked
// out by hand).

// storeStart is Ann starting a group order on the store's page.
func (g *gshop) storeStart(t *testing.T, mod func(*app.GOrderIn)) *app.GOrderView {
	t.Helper()
	in := app.GOrderIn{Store: g.brand, ServiceType: "delivery", AddressID: &g.address}
	if mod != nil {
		mod(&in)
	}
	v, err := testApp.GroupOrderStart(context.Background(), g.ann, in, "zh")
	noErr(t, err)
	return v
}

func goLink(t *testing.T, code string, who int64) *app.GoLinkView {
	t.Helper()
	v, err := testApp.GoLink(context.Background(), code, who, "zh")
	noErr(t, err)
	return v
}

func TestGroupOrderOnStorePage(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	rice, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "奶茶", 9000)
	dan, eve := old(t), old(t)
	var store string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM brands WHERE id=$1`, g.brand).Scan(&store))

	// FX1: the same form as in a group, in no group
	_, err := a.GroupOrderStart(ctx, g.ann, app.GOrderIn{Store: g.brand, ServiceType: "delivery"}, "zh")
	wantCode(t, err, "VALIDATION")
	_, err = a.GroupOrderStart(ctx, g.bob, app.GOrderIn{Store: g.brand, ServiceType: "delivery", AddressID: &g.address}, "zh")
	wantCode(t, err, "ADDRESS_NOT_FOUND")
	_, err = a.GroupOrderStart(ctx, g.ann, app.GOrderIn{Store: g.brand, ServiceType: "pickup", Treat: false, Cap: 5000, Minutes: 3}, "zh")
	wantCode(t, err, "VALIDATION")
	v := g.storeStart(t, func(in *app.GOrderIn) { in.Note = " 中午一起点 " })
	cart, code := v.ID, v.Code
	if v.Origin != "store" || v.GroupID != 0 || v.GroupName != "" || len(code) != 8 || !v.LinkOn || !v.Starter || v.State != "open" ||
		v.Store != store || v.Note != "中午一起点" || !v.CanAdd || v.Place != "Tower" || v.StarterName == "" || v.Treat {
		t.Fatalf("started on the store's page: %s", toJSON(t, v))
	}
	var gid, msg *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT group_id, msg_id FROM group_carts WHERE id=$1`, cart).Scan(&gid, &msg))
	if gid != nil || msg != nil {
		t.Fatalf("in group %v, message %v", gid, msg)
	}
	// FX2: two open at most that are in no group
	second := g.storeStart(t, func(in *app.GOrderIn) { in.ServiceType, in.AddressID = "pickup", nil })
	_, err = a.GroupOrderStart(ctx, g.ann, app.GOrderIn{Store: g.brand, ServiceType: "pickup"}, "zh")
	wantCode(t, err, "GORDER_MANY")
	_, err = a.GroupOrderCancel(ctx, g.ann, second.ID, "zh")
	noErr(t, err)
	third := g.storeStart(t, func(in *app.GOrderIn) { in.ServiceType, in.AddressID = "pickup", nil })
	if third.Code == code {
		t.Fatalf("two group orders with one link")
	}

	// FX5: anyone with the link reads it, without the unit, the starter's
	// address, or anyone's community page
	g.add(t, g.ann, cart, one(rice))
	anon := goLink(t, code, 0)
	if anon.Seat != "sign_in" || anon.ID != cart || anon.Order == nil || anon.Order.ID != 0 || anon.Order.Store != store ||
		anon.Order.Place != "Tower" || anon.Order.AddressID != nil || anon.Order.Code != "" || anon.Order.Starter || anon.Order.CanAdd ||
		len(anon.Order.People) != 1 || anon.Order.People[0].Handle != "" || anon.Order.People[0].Lines[0].Name != "卤肉饭" {
		t.Fatalf("the link as one not signed in reads it: %s", toJSON(t, anon))
	}
	if j := goLink(t, code, dan); j.Seat != "join" || j.Nick == "" {
		t.Fatalf("the link as Dan reads it: %s", toJSON(t, j))
	}
	if j := goLink(t, code, g.ann); j.Seat != "in" || j.Order != nil {
		t.Fatalf("the link as its starter reads it: %s", toJSON(t, j))
	}
	_, err = a.GoLink(ctx, "nothing1", 0, "zh")
	wantCode(t, err, "NOT_FOUND")
	// to add, one comes in under a name of their own
	_, err = a.GroupOrderMine(ctx, dan, cart, []app.QuoteLineInput{one(tea)}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GoJoin(ctx, dan, code, "丹", "zh")
	wantCode(t, err, "GORDER_NICK")
	_, err = a.GoJoin(ctx, dan, code, "阿丹的名字真的非常非常长的", "zh")
	wantCode(t, err, "GORDER_NICK")
	dv, err := a.GoJoin(ctx, dan, code, " 阿丹 ", "zh")
	noErr(t, err)
	if dv.MyNick != "阿丹" || !dv.CanAdd || dv.Code != "" || dv.GroupName != "" || dv.Starter {
		t.Fatalf("Dan in: %s", toJSON(t, dv))
	}
	if j := goLink(t, code, dan); j.Seat != "in" {
		t.Fatalf("the link once in: %s", toJSON(t, j))
	}
	g.add(t, dan, cart, one(tea))
	if p := g.page(t, g.ann, cart).People; len(p) != 2 || p[1].Name != "阿丹" || p[1].Handle != "" || p[1].Pos != 1 || p[1].Lines[0].ID == 0 {
		t.Fatalf("Dan as Ann reads him: %s", toJSON(t, p))
	}
	// FX6: a name taken for it, changed
	_, err = a.GroupOrderNick(ctx, dan, cart, "丹丹丹", "zh")
	noErr(t, err)
	if p := g.page(t, g.ann, cart).People; p[1].Name != "丹丹丹" {
		t.Fatalf("Dan's new name: %s", toJSON(t, p))
	}
	_, err = a.GroupOrderNick(ctx, eve, cart, "伊芙", "zh")
	wantCode(t, err, "NOT_FOUND")

	// FX4: the link off lets nobody new in; who came in stays
	_, err = a.GroupOrderLink(ctx, dan, cart, false, "zh")
	wantCode(t, err, "GORDER_STARTER")
	v, err = a.GroupOrderLink(ctx, g.ann, cart, false, "zh")
	noErr(t, err)
	if v.LinkOn {
		t.Fatalf("the link still on")
	}
	if j := goLink(t, code, eve); j.Seat != "no" || j.Why != "link_off" || j.Order != nil {
		t.Fatalf("the link off, as Eve reads it: %s", toJSON(t, j))
	}
	_, err = a.GoJoin(ctx, eve, code, "伊芙", "zh")
	wantCode(t, err, "GORDER_LINK_OFF")
	g.add(t, dan, cart, one(tea), one(tea))
	// a new link: the old one opens nothing, and it is on again
	v, err = a.GroupOrderNewLink(ctx, g.ann, cart, "zh")
	noErr(t, err)
	if v.Code == code || len(v.Code) != 8 || !v.LinkOn {
		t.Fatalf("a new link: %s", toJSON(t, v))
	}
	_, err = a.GoLink(ctx, code, eve, "zh")
	wantCode(t, err, "NOT_FOUND")
	code = v.Code
	_, err = a.GoJoin(ctx, eve, code, "伊芙", "zh")
	noErr(t, err)

	// FX7: put out, what they added is gone and they cannot come in again
	_, err = a.GroupOrderOut(ctx, g.ann, cart, 0, 0, "zh")
	wantCode(t, err, "VALIDATION")
	_, err = a.GroupOrderOut(ctx, dan, cart, 0, 0, "zh")
	wantCode(t, err, "GORDER_STARTER")
	v, err = a.GroupOrderOut(ctx, g.ann, cart, 1, 0, "zh")
	noErr(t, err)
	if len(v.People) != 1 {
		t.Fatalf("Dan still listed: %s", toJSON(t, v.People))
	}
	_, err = a.GroupOrder(ctx, dan, cart, "zh")
	wantCode(t, err, "GORDER_OUT")
	if j := goLink(t, code, dan); j.Seat != "out" || j.Order != nil {
		t.Fatalf("the link as Dan put out reads it: %s", toJSON(t, j))
	}
	_, err = a.GoJoin(ctx, dan, code, "阿丹", "zh")
	wantCode(t, err, "GORDER_OUT")
	_, err = a.GroupOrderMine(ctx, dan, cart, []app.QuoteLineInput{one(tea)}, "zh")
	wantCode(t, err, "GORDER_OUT")
	_, err = a.GroupOrderOut(ctx, g.ann, cart, 1, 0, "zh")
	wantCode(t, err, "NOT_FOUND")

	// FX3 发到我的群聊: the same group order, its card in the group, its link goes on
	_, err = a.GroupSend(ctx, g.bob, g.gid, app.GroupSendIn{Kind: "gorder", GOrder: &app.GOrderIn{Cart: cart}})
	wantCode(t, err, "GORDER_STARTER")
	m, err := a.GroupSend(ctx, g.ann, g.gid, app.GroupSendIn{Kind: "gorder", GOrder: &app.GOrderIn{Cart: cart}})
	noErr(t, err)
	if c := m.GOrder; c == nil || c.ID != cart || c.Store != store || c.Note != "中午一起点" || c.State != "open" {
		t.Fatalf("sent to the group: %s", toJSON(t, m))
	}
	g.add(t, g.bob, cart, one(rice))
	bv := g.page(t, g.bob, cart)
	if bv.GroupID != g.gid || bv.GroupName == "" || bv.Origin != "store" || len(bv.People) != 2 || bv.People[0].Handle == "" {
		t.Fatalf("as Bob of the group reads it: %s", toJSON(t, bv))
	}
	if ev := g.page(t, eve, cart); ev.GroupID != 0 || ev.GroupName != "" || ev.People[1].Handle != "" || !ev.CanAdd {
		t.Fatalf("as Eve, by the link, reads it: %s", toJSON(t, ev))
	}
	// and once in a group it is sent to none other
	other := ownGroup(t, g.ann)
	_, err = a.GroupSend(ctx, g.ann, other, app.GroupSendIn{Kind: "gorder", GOrder: &app.GOrderIn{Cart: cart}})
	wantCode(t, err, "GORDER_SENT")

	// FX8: closed, the link only shows it; ordered, only who added reads it
	_, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	if j := goLink(t, code, 0); j.Seat != "no" || j.Why != "closed" || j.Order == nil {
		t.Fatalf("closed, by the link: %s", toJSON(t, j))
	}
	_, err = a.GoJoin(ctx, old(t), code, "路人", "zh")
	wantCode(t, err, "GORDER_CLOSED")
	o := g.order(t, cart)
	g.want(t, "placed", cart, 17450, 17450) // 150.00 each, and 49.00 by head: 24.50 each
	if j := goLink(t, code, 0); j.Seat != "no" || j.Why != "over" || j.Order != nil {
		t.Fatalf("ordered, by the link: %s", toJSON(t, j))
	}
	_, err = a.GroupOrder(ctx, eve, cart, "zh")
	wantCode(t, err, "NOT_FOUND")
	if o.Totals.Total != 30000+4900 {
		t.Fatalf("the order: %+v", o.Totals)
	}
	// the starter's order list: a group order in a group names it
	list, err := a.CustomerOrders(ctx, g.ann, "all", "", 0)
	noErr(t, err)
	if len(list.Orders) != 1 || list.Orders[0].GroupOrder != cart || list.Orders[0].GroupName == "" {
		t.Fatalf("Ann's orders: %s", toJSON(t, list))
	}
	_, err = a.GroupOrderCancel(ctx, g.ann, third.ID, "zh")
	noErr(t, err)
}

// HD-S11 (HD8): HD-S1's order, Ann treating everyone, each other one at
// most 200.00. Ann owes the whole 439.00, Bob and Cat nothing; Ann alone
// reads what each one's part came to, HD-S1's 155.63 / 183.47 / 99.90.
func TestGroupOrderSampleHDS11(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	rice, noodles, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000), g.goods(t, "奶茶", 9000)
	g.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	_, err := a.GroupSend(ctx, g.ann, g.gid, app.GroupSendIn{Kind: "gorder",
		GOrder: &app.GOrderIn{Store: g.brand, ServiceType: "delivery", AddressID: &g.address, Treat: true, Cap: -1}})
	wantCode(t, err, "VALIDATION")
	m, err := a.GroupSend(ctx, g.ann, g.gid, app.GroupSendIn{Kind: "gorder",
		GOrder: &app.GOrderIn{Store: g.brand, ServiceType: "delivery", AddressID: &g.address, Treat: true, Cap: 20000}})
	noErr(t, err)
	cart := m.GOrder.ID
	if !m.GOrder.Treat {
		t.Fatalf("the card says no treat: %s", toJSON(t, m.GOrder))
	}
	g.add(t, g.ann, cart, one(rice), one(rice)) // the starter has no cap
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(noodles))
	// Cat would add 90.00 + 150.00 = 240.00 > 200.00: stopped, and nothing of hers is kept
	_, err = a.GroupOrderMine(ctx, g.cat, cart, []app.QuoteLineInput{one(tea), one(rice)}, "zh")
	wantCode(t, err, "GORDER_CAP")
	if d := details(t, err); d["cap"] != int64(20000) {
		t.Fatalf("the cap told: %v", d)
	}
	g.add(t, g.cat, cart, one(tea))
	if v := g.page(t, g.cat, cart); v.Cap != 20000 || !v.Treat || v.People[2].Subtotal != 9000 {
		t.Fatalf("as Cat reads the treat: %s", toJSON(t, v))
	}

	// the quote and the order: Ann owes it all (HD8), her part and theirs as HD-S1
	_, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	q := g.quote(t, cart)
	if q.Group == nil || !q.Group.Treat || q.Totals.Total != 43900 {
		t.Fatalf("HD-S11 the quote: %s", toJSON(t, q.Group))
	}
	var due, spent []int64
	for _, p := range q.Group.People {
		due = append(due, p.Due)
		if p.Spent != nil {
			spent = append(spent, *p.Spent)
		}
	}
	if !slices.Equal(due, []int64{43900, 0, 0}) || !slices.Equal(spent, []int64{15563, 18347, 9990}) {
		t.Fatalf("HD-S11 the quote: owe %v, parts %v", due, spent)
	}
	o := g.order(t, cart)
	if o.Totals.Total != 43900 || o.Totals.Discount != 3000 {
		t.Fatalf("HD-S11 totals: %+v", o.Totals)
	}
	// what Ann owes is hers to read (HD8): the others read no amount at all
	owes := func(step string, due ...int64) {
		t.Helper()
		if got := g.dues(t, g.ann, cart); !slices.Equal(got, due) {
			t.Fatalf("%s: they owe %v, by hand %v", step, got, due)
		}
	}
	owes("HD-S11", 43900, 0, 0)
	va := g.page(t, g.ann, cart)
	spent = nil
	for _, p := range va.People {
		if p.Spent == nil {
			t.Fatalf("HD-S11 Ann reads no part: %s", toJSON(t, va.People))
		}
		spent = append(spent, *p.Spent)
	}
	if !slices.Equal(spent, []int64{15563, 18347, 9990}) || va.Due != nil || !va.Treat || va.People[0].Due != 43900 {
		t.Fatalf("HD-S11 as Ann reads it: %s", toJSON(t, va))
	}
	vb := g.page(t, g.bob, cart)
	if vb.Due != nil || !vb.Treat {
		t.Fatalf("HD-S11 as Bob reads it: %s", toJSON(t, vb))
	}
	for _, p := range vb.People {
		if p.Spent != nil || p.Goods != 0 || p.Share != 0 || p.Paid != nil || p.Due != 0 {
			t.Fatalf("HD-S11 Bob reads amounts of a treat: %s", toJSON(t, vb.People))
		}
	}
	if card := seesMsg(groupPage(t, g.cat, g.gid), m.ID).GOrder; card.Due != nil || !card.Treat || card.State != "ordered" {
		t.Fatalf("HD-S11 the card as Cat reads it: %s", toJSON(t, card))
	}
	// nobody owes, so nothing is noted as received
	_, err = a.GroupOrderPaid(ctx, g.ann, cart, 1, true, "zh")
	wantCode(t, err, "INVALID_STATE")
	// a refund comes off Ann alone: Cat's tea back for her own reason, 90.00 (HD-S6)
	o = deliver(t, g.store, o)
	refundOf(t, g.store, o, "customer", 9000, nil, itemByName(o, "奶茶"))
	owes("HD-S11 after the tea", 34900, 0, 0)
}
