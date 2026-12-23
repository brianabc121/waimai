package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A group order in a group of customers' own (docs/USER_GROUP_DESIGN.md
// §11.2, ZQ29, ZQ30): who starts one, who adds to it, who orders it, how it
// ends, and what each reader is shown. Its money is in
// group_orders_money_test.go.

func gorderIn(g *gshop, mod func(*app.GOrderIn)) app.GroupSendIn {
	in := &app.GOrderIn{Store: g.brand, ServiceType: "delivery", AddressID: &g.address}
	if mod != nil {
		mod(in)
	}
	return app.GroupSendIn{Kind: "gorder", GOrder: in}
}

func cartStatus(t *testing.T, cart int64) string {
	t.Helper()
	var st string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status FROM group_carts WHERE id=$1`, cart).Scan(&st))
	return st
}

func TestGroupOrderStartAndAdd(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	rice, noodles, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000), g.goods(t, "奶茶", 9000)
	dan := old(t) // of another group
	var store string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM brands WHERE id=$1`, g.brand).Scan(&store))

	// what it takes to start one
	for name, mod := range map[string]func(*app.GOrderIn){
		"no store":            func(in *app.GOrderIn) { in.Store = 0 },
		"eaten in":            func(in *app.GOrderIn) { in.ServiceType = "dine_in" },
		"a delivery nowhere":  func(in *app.GOrderIn) { in.AddressID = nil },
		"three minutes":       func(in *app.GOrderIn) { in.Minutes = 3 },
		"three hours":         func(in *app.GOrderIn) { in.Minutes = 180 },
		"a page of words":     func(in *app.GOrderIn) { in.Note = strings.Repeat("字", 61) },
		"nothing in the kind": nil,
	} {
		in := gorderIn(g, mod)
		if mod == nil {
			in.GOrder = nil
		}
		_, err := a.GroupSend(ctx, g.ann, g.gid, in)
		if err == nil {
			t.Fatalf("%s: started", name)
		}
		wantCode(t, err, "VALIDATION")
	}
	_, err := a.GroupSend(ctx, g.ann, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.Store = 1 << 40 }))
	wantCode(t, err, "CARD_NOT_HERE")
	// to an address of the starter's own
	_, err = a.GroupSend(ctx, g.bob, g.gid, gorderIn(g, nil))
	wantCode(t, err, "ADDRESS_NOT_FOUND")
	// by a member
	_, err = a.GroupSend(ctx, dan, g.gid, gorderIn(g, nil))
	wantCode(t, err, "NOT_MEMBER")
	// from a store that takes orders now
	g.set(t, func(in *app.SettingsInput) { in.PickupEnabled = false })
	_, err = a.GroupSend(ctx, g.ann, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.ServiceType = "pickup" }))
	wantCode(t, err, "SERVICE_UNAVAILABLE")
	g.set(t, nil)
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM group_carts WHERE group_id=$1`, g.gid).Scan(&n))
	if n != 0 {
		t.Fatalf("%d group orders after none started", n)
	}

	// started: a message of the group with its card
	m, err := a.GroupSend(ctx, g.ann, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.Note, in.Minutes = " 中午一起点 ", 45 }))
	noErr(t, err)
	cart := m.GOrder.ID
	if c := m.GOrder; c.Store != store || c.Note != "中午一起点" || c.State != "open" || c.ServiceType != "delivery" || c.People != 0 || c.Mine ||
		!c.Starter || c.Due != nil || c.OrderNo != "" || c.Currency != "PHP" {
		t.Fatalf("the card: %s", toJSON(t, c))
	}
	if d := m.GOrder.ClosesAt.Sub(m.SentAt).Minutes(); d < 44 || d > 46 {
		t.Fatalf("it takes goods for %v minutes", d)
	}
	// its words are kept sealed; the lists say the store's name
	var body, lastText, lastKind string
	var sealed bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.body, m.sealed IS NOT NULL, g.last_text, g.last_kind
		FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id WHERE m.id=$1`, m.ID).Scan(&body, &sealed, &lastText, &lastKind))
	if body != "" || !sealed || lastText != "" || lastKind != "gorder" {
		t.Fatalf("kept: body %q sealed %v, last %q kind %s", body, sealed, lastText, lastKind)
	}
	if mg := mineIn(t, g.cat, g.gid); mg.LastKind != "gorder" || mg.LastText != store {
		t.Fatalf("on a member's list: %+v", mg)
	}
	if got := seesMsg(groupPage(t, g.bob, g.gid), m.ID); got == nil || got.Kind != "gorder" || got.GOrder == nil || got.GOrder.ID != cart ||
		got.GOrder.Starter || got.Body != "" {
		t.Fatalf("as Bob reads the message: %s", toJSON(t, got))
	}
	// one at a time in a group (ZQ29): the page is told which one is open
	_, err = a.GroupSend(ctx, g.bob, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.ServiceType = "pickup" }))
	wantCode(t, err, "GORDER_OPEN")
	if d := details(t, err); d["id"] != cart {
		t.Fatalf("the one open: %v", d)
	}

	// nobody outside the group learns of it
	_, err = a.GroupOrder(ctx, dan, cart, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GroupOrderMine(ctx, dan, cart, []app.QuoteLineInput{one(tea)}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GroupOrderCards(ctx, dan, g.gid, []int64{cart}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GroupOrderClose(ctx, dan, cart, "zh")
	wantCode(t, err, "NOT_FOUND")

	// each one adds their own
	g.add(t, g.bob, cart, one(noodles), app.QuoteLineInput{ItemID: tea, Qty: 2, Note: "少冰"})
	v := g.page(t, g.bob, cart)
	if v.State != "open" || !v.CanAdd || !v.Mine || v.Starter || v.GOrderCard.People != 1 || v.Subtotal != 36000 || v.GroupID != g.gid ||
		v.Slug != g.slug || v.VoidAt == nil || v.AddressID != nil || v.Order != nil || len(v.MyItems) != 2 || v.MyItems[1].Note != "少冰" {
		t.Fatalf("as Bob reads it: %s", toJSON(t, v))
	}
	// the starter is first whatever they add; then as they came
	if p := v.People; len(p) != 2 || !p[0].Starter || len(p[0].Lines) != 0 || !p[1].Me || p[1].Handle != handleOf(t, g.bob) || p[1].Subtotal != 36000 ||
		len(p[1].Lines) != 2 || p[1].Lines[0].Name != "牛肉面" || p[1].Lines[1].Qty != 2 || p[1].Lines[1].LineTotal != 18000 || p[1].Lines[1].Note != "少冰" ||
		p[1].Paid != nil || p[1].Due != 0 {
		t.Fatalf("the people: %s", toJSON(t, p))
	}
	g.add(t, g.cat, cart, one(tea))
	g.add(t, g.ann, cart, one(rice))
	// what one gives is all of theirs from now on; it touches nobody else's
	g.add(t, g.bob, cart, one(noodles))
	v = g.page(t, g.cat, cart)
	if p := v.People; len(p) != 3 || p[0].Subtotal != 15000 || len(p[1].Lines) != 1 || p[1].Subtotal != 18000 || !p[2].Me || p[2].Subtotal != 9000 ||
		v.Subtotal != 42000 || len(v.MyItems) != 1 || v.MyItems[0].ItemID != tea {
		t.Fatalf("after each added: %s", toJSON(t, v))
	}
	cards, err := a.GroupOrderCards(ctx, g.cat, g.gid, []int64{cart, cart + 1000}, "zh")
	noErr(t, err)
	if len(cards) != 1 || cards[0].ID != cart || cards[0].People != 3 || !cards[0].Mine || cards[0].Starter {
		t.Fatalf("the card read again: %s", toJSON(t, cards))
	}
	// goods the store does not sell this way, more lines than one adds
	_, err = a.GroupOrderMine(ctx, g.cat, cart, []app.QuoteLineInput{{ItemID: 1 << 40, Qty: 1}}, "zh")
	wantCode(t, err, "ITEM_UNAVAILABLE")
	_, err = a.GroupOrderMine(ctx, g.cat, cart, make([]app.QuoteLineInput, 31), "zh")
	wantCode(t, err, "VALIDATION")
	if v := g.page(t, g.cat, cart); len(v.MyItems) != 1 {
		t.Fatalf("what was refused changed her lines: %s", toJSON(t, v.MyItems))
	}
	// one who takes everything out again is no person of it; the starter stays
	g.add(t, g.cat, cart)
	g.add(t, g.ann, cart)
	if v := g.page(t, g.cat, cart); len(v.People) != 2 || v.Mine || !v.People[0].Starter || len(v.People[0].Lines) != 0 || v.GOrderCard.People != 1 {
		t.Fatalf("after taking out: %s", toJSON(t, v))
	}
	g.add(t, g.cat, cart, one(tea))
	g.add(t, g.ann, cart, one(rice))

	// twenty people at most
	for i := 0; i < 17; i++ {
		id, _ := customer(t)
		tamper(t, `INSERT INTO group_cart_payers (cart_id, customer_id, pos) VALUES ($1, $2, $3)`, cart, id, 10+i)
	}
	eve := old(t)
	comeIn(t, g.gid, g.ann, eve)
	_, err = a.GroupOrderMine(ctx, eve, cart, []app.QuoteLineInput{one(tea)}, "zh")
	wantCode(t, err, "GORDER_FULL")
	g.add(t, g.cat, cart, one(tea)) // one of the twenty changes theirs as before
	tamper(t, `DELETE FROM group_cart_payers WHERE cart_id=$1 AND pos >= 10`, cart)

	// only the starter takes another's line out, stops it, calls it off
	bobLine := g.page(t, g.ann, cart).People[1].Lines[0].ID
	_, err = a.GroupOrderRemove(ctx, g.bob, cart, bobLine, "zh")
	wantCode(t, err, "GORDER_STARTER")
	_, err = a.GroupOrderClose(ctx, g.cat, cart, "zh")
	wantCode(t, err, "GORDER_STARTER")
	_, err = a.GroupOrderCancel(ctx, g.cat, cart, "zh")
	wantCode(t, err, "GORDER_STARTER")
	// nor is it ordered while it takes goods, or by another
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, AddressID: &g.address, GroupCart: cart}, g.annPhone)
	wantCode(t, err, "GORDER_TAKING")

	// one who left the group still reads it, and adds no more
	noErr(t, a.LeaveGroup(ctx, g.cat, g.gid))
	if v := g.page(t, g.cat, cart); v.CanAdd || !v.Mine || len(v.People) != 3 {
		t.Fatalf("as one who left reads it: %s", toJSON(t, v))
	}
	_, err = a.GroupOrderMine(ctx, g.cat, cart, []app.QuoteLineInput{one(rice)}, "zh")
	wantCode(t, err, "NOT_MEMBER")

	// stopped: nobody adds; the starter still takes lines out
	v, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	if v.State != "closed" || v.CanAdd || v.AddressID == nil || *v.AddressID != g.address {
		t.Fatalf("stopped: %s", toJSON(t, v))
	}
	_, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	_, err = a.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{one(tea)}, "zh")
	wantCode(t, err, "GORDER_CLOSED")
	_, err = a.GroupSend(ctx, g.bob, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.ServiceType = "pickup" }))
	wantCode(t, err, "GORDER_OPEN")
	var bobPhone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, g.bob).Scan(&bobPhone))
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, GroupCart: cart}, bobPhone)
	wantCode(t, err, "GORDER_STARTER")
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", GroupCart: cart}, g.annPhone)
	wantCode(t, err, "VALIDATION")

	// what sold out since stops the order until the starter takes it out (ZQ30)
	tamper(t, `UPDATE menu_items SET sold_out=true WHERE id=$1`, tea)
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, AddressID: &g.address, GroupCart: cart}, g.annPhone)
	wantCode(t, err, "ITEM_UNAVAILABLE")
	catLine := g.page(t, g.ann, cart).People[2].Lines[0].ID
	v, err = a.GroupOrderRemove(ctx, g.ann, cart, catLine, "zh")
	noErr(t, err)
	if len(v.People) != 2 || v.Subtotal != 33000 {
		t.Fatalf("after taking the tea out: %s", toJSON(t, v))
	}
	_, err = a.GroupOrderRemove(ctx, g.ann, cart, catLine, "zh") // gone already
	noErr(t, err)
	_, err = a.GroupOrder(ctx, g.cat, cart, "zh") // left the group and has nothing in it
	wantCode(t, err, "NOT_FOUND")

	// the quote is of the cart, whatever the page sends with it
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, AddressID: &g.address, GroupCart: cart,
		Items: []app.QuoteLineInput{{ItemID: g.water, Qty: 9}}}, g.annPhone)
	noErr(t, err)
	if len(q.Lines) != 2 || q.Lines[0].ItemID != rice || q.Lines[0].Who != 1 || q.Lines[1].ItemID != noodles || q.Lines[1].Who != 2 ||
		q.Group == nil || len(q.Group.People) != 2 || q.Totals.Total != 15000+18000+4900 {
		t.Fatalf("the quote: %s", toJSON(t, q))
	}
	// the cart changed since the quote: the order is not placed
	_, err = a.GroupOrderRemove(ctx, g.ann, cart, bobLine, "zh")
	noErr(t, err)
	_, err = a.PlaceOrder(ctx, g.slug, g.annPhone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID})
	wantCode(t, err, "QUOTE_CHANGED")
	if st := cartStatus(t, cart); st != "open" {
		t.Fatalf("after an order refused the group order is %s", st)
	}

	// called off: over for everyone, and the group starts another
	v, err = a.GroupOrderCancel(ctx, g.ann, cart, "zh")
	noErr(t, err)
	if v.State != "cancelled" || v.CanAdd || v.VoidAt != nil {
		t.Fatalf("called off: %s", toJSON(t, v))
	}
	_, err = a.GroupOrderCancel(ctx, g.ann, cart, "zh")
	noErr(t, err)
	_, err = a.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{one(rice)}, "zh")
	wantCode(t, err, "GORDER_OVER")
	_, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	wantCode(t, err, "GORDER_OVER")
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, AddressID: &g.address, GroupCart: cart}, g.annPhone)
	wantCode(t, err, "GORDER_OVER")
	if got := seesMsg(groupPage(t, g.bob, g.gid), m.ID); got.GOrder == nil || got.GOrder.State != "cancelled" {
		t.Fatalf("the card of one called off: %s", toJSON(t, got))
	}

	// a pickup, by another member
	m2, err := a.GroupSend(ctx, g.bob, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.ServiceType = "pickup" }))
	noErr(t, err)
	pick := m2.GOrder.ID
	if m2.GOrder.ServiceType != "pickup" || !m2.GOrder.Starter {
		t.Fatalf("a pickup: %s", toJSON(t, m2.GOrder))
	}
	g.add(t, g.bob, pick, one(noodles))
	g.add(t, g.ann, pick, one(rice))
	_, err = a.GroupOrderClose(ctx, g.bob, pick, "zh")
	noErr(t, err)
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, GroupCart: pick}, bobPhone)
	wantCode(t, err, "VALIDATION")
	other := newStore(t, false)
	_, err = a.CreateQuote(ctx, other.slug, app.QuoteInput{ServiceType: "pickup", GroupCart: pick}, bobPhone)
	wantCode(t, err, "VALIDATION")
	pq, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", GroupCart: pick}, bobPhone)
	noErr(t, err)
	// 180.00 + 150.00 and nothing else: each their own
	if pq.Totals.Total != 33000 || pq.Group.Whole != 0 || pq.Group.People[0].Due != 18000 || pq.Group.People[1].Due != 15000 {
		t.Fatalf("the pickup's quote: %s", toJSON(t, pq.Group))
	}
	key := uniq("k")
	placed, err := a.PlaceOrder(ctx, g.slug, bobPhone, key, app.PlaceOrderInput{QuoteID: pq.ID, CustomerName: "Bob"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	checked(t, "a pickup placed", o.ID)
	// the same press again is the same order
	again, err := a.PlaceOrder(ctx, g.slug, bobPhone, key, app.PlaceOrderInput{QuoteID: pq.ID, CustomerName: "Bob"})
	noErr(t, err)
	if again.AccessToken != placed.AccessToken {
		t.Fatal("the same press placed another order")
	}
	// and it is ordered once
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", GroupCart: pick}, bobPhone)
	wantCode(t, err, "GORDER_OVER")
	_, err = a.GroupOrderCancel(ctx, g.bob, pick, "zh")
	wantCode(t, err, "INVALID_STATE")
	_, err = a.GroupOrderMine(ctx, g.ann, pick, []app.QuoteLineInput{one(rice)}, "zh")
	wantCode(t, err, "GORDER_OVER")
	card := seesMsg(groupPage(t, g.ann, g.gid), m2.ID).GOrder
	if card.State != "ordered" || card.OrderNo != o.PublicNo || card.Due == nil || *card.Due != 15000 || card.People != 2 || card.Currency != o.Currency {
		t.Fatalf("the card once ordered, as Ann reads it: %s", toJSON(t, card))
	}
	if card := seesMsg(groupPage(t, g.bob, g.gid), m2.ID).GOrder; card.Due == nil || *card.Due != 15000 {
		t.Fatalf("the card once ordered, as Bob who paid reads it: %s", toJSON(t, card))
	}
	// a member with nothing in it reads the sums and owes nothing
	if v := g.page(t, eve, pick); v.Due != nil || v.Mine || len(v.People) != 2 || v.People[1].Due != 15000 || v.Order.Token != "" {
		t.Fatalf("as a member with nothing in it reads it: %s", toJSON(t, v))
	}

	// "received": the starter's note, seen by them and by the one it is about
	_, err = a.GroupOrderPaid(ctx, g.ann, pick, handleOf(t, g.bob), true, "zh")
	wantCode(t, err, "GORDER_STARTER")
	_, err = a.GroupOrderPaid(ctx, g.bob, pick, "nobody-here", true, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GroupOrderPaid(ctx, g.bob, pick, handleOf(t, g.bob), true, "zh") // not their own part
	wantCode(t, err, "NOT_FOUND")
	v, err = a.GroupOrderPaid(ctx, g.bob, pick, handleOf(t, g.ann), true, "zh")
	noErr(t, err)
	if p := v.People; p[0].Paid != nil || p[1].Paid == nil || !*p[1].Paid {
		t.Fatalf("as the starter reads the note: %s", toJSON(t, p))
	}
	if p := g.page(t, g.ann, pick).People; p[1].Paid == nil || !*p[1].Paid {
		t.Fatalf("as the one it is about reads the note: %s", toJSON(t, p))
	}
	if p := g.page(t, eve, pick).People; p[0].Paid != nil || p[1].Paid != nil {
		t.Fatalf("as another reads the note: %s", toJSON(t, p))
	}
	v, err = a.GroupOrderPaid(ctx, g.bob, pick, handleOf(t, g.ann), false, "zh")
	noErr(t, err)
	if p := v.People; p[1].Paid == nil || *p[1].Paid {
		t.Fatalf("the note taken back: %s", toJSON(t, p))
	}
	// the note is of an order placed
	m3, err := a.GroupSend(ctx, g.ann, g.gid, gorderIn(g, nil))
	noErr(t, err)
	g.add(t, g.bob, m3.GOrder.ID, one(noodles))
	_, err = a.GroupOrderPaid(ctx, g.ann, m3.GOrder.ID, handleOf(t, g.bob), true, "zh")
	wantCode(t, err, "INVALID_STATE")
}

func TestGroupOrderEndsAndIsRead(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	noodles := g.goods(t, "牛肉面", 18000)
	var store string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM brands WHERE id=$1`, g.brand).Scan(&store))

	// not ordered half an hour after it stopped taking goods: void (ZQ29),
	// read so at once and written so by the sweep
	cart := g.start(t)
	g.add(t, g.bob, cart, one(noodles))
	tamper(t, `UPDATE group_carts SET closes_at = now() - interval '29 minutes' WHERE id=$1`, cart)
	if v := g.page(t, g.bob, cart); v.State != "closed" || v.CanAdd || v.VoidAt == nil {
		t.Fatalf("past its time: %s", toJSON(t, v))
	}
	_, err := a.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{one(noodles)}, "zh")
	wantCode(t, err, "GORDER_CLOSED")
	tamper(t, `UPDATE group_carts SET closes_at = now() - interval '31 minutes' WHERE id=$1`, cart)
	if v := g.page(t, g.bob, cart); v.State != "void" || v.VoidAt != nil {
		t.Fatalf("not ordered in time: %s", toJSON(t, v))
	}
	_, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &g.zoneID, AddressID: &g.address, GroupCart: cart}, g.annPhone)
	wantCode(t, err, "GORDER_OVER")
	_, err = a.GroupOrderRemove(ctx, g.ann, cart, 1, "zh")
	wantCode(t, err, "GORDER_OVER")
	if st := cartStatus(t, cart); st != "open" {
		t.Fatalf("before the sweep it is kept as %s", st)
	}
	_, err = a.GroupOrderSweep(ctx)
	noErr(t, err)
	if st := cartStatus(t, cart); st != "void" {
		t.Fatalf("after the sweep it is kept as %s", st)
	}

	// its message taken back: called off, and the group starts another without waiting for the sweep
	m, err := a.GroupSend(ctx, g.ann, g.gid, gorderIn(g, nil))
	noErr(t, err)
	cart = m.GOrder.ID
	g.add(t, g.bob, cart, one(noodles))
	noErr(t, a.GroupRecall(ctx, g.ann, g.gid, m.Seq))
	if v := g.page(t, g.bob, cart); v.State != "cancelled" || v.CanAdd {
		t.Fatalf("its message taken back: %s", toJSON(t, v))
	}
	_, err = a.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{one(noodles)}, "zh")
	wantCode(t, err, "GORDER_OVER")
	if cards, err := a.GroupOrderCards(ctx, g.bob, g.gid, []int64{cart}, "zh"); err != nil || len(cards) != 0 {
		t.Fatalf("the card of a message taken back: %s %v", toJSON(t, cards), err)
	}
	m, err = a.GroupSend(ctx, g.bob, g.gid, gorderIn(g, func(in *app.GOrderIn) { in.ServiceType, in.Note = "pickup", "谁要面" }))
	noErr(t, err)
	if st := cartStatus(t, cart); st != "cancelled" {
		t.Fatalf("after the next one started it is kept as %s", st)
	}
	cart = m.GOrder.ID

	// reported: the platform reads the store and the words with it, nothing of who added what
	g.add(t, g.cat, cart, one(noodles))
	noErr(t, a.ReportInGroup(ctx, g.cat, g.gid, app.GroupReportIn{Seq: m.Seq, Reason: "spam"}))
	view, err := a.AdminOwnGroupOf(ctx, g.gid)
	noErr(t, err)
	if len(view.Reports) != 1 || view.Reports[0].MsgKind != "gorder" || view.Reports[0].Body != "[拼单] "+store+"\n谁要面" {
		t.Fatalf("the platform's page: %s", toJSON(t, view.Reports))
	}
	if js := toJSON(t, view); strings.Contains(js, `"s"`) || strings.Contains(js, "牛肉面") {
		t.Fatalf("the platform's page shows how a group order is kept: %s", js)
	}
	c, err := a.ModCaseDetail(ctx, openCaseOf(t, "gmsg", m.ID))
	noErr(t, err)
	if c.Content == nil || c.Content.Body != "[拼单] "+store+"\n谁要面" {
		t.Fatalf("the case: %s", toJSON(t, c.Content))
	}
	// taken down by the platform: called off
	noErr(t, a.DecideCase(ctx, adminActor(t), openCaseOf(t, "gmsg", m.ID), app.DecideIn{Decision: "remove", Rule: 3}))
	if v := g.page(t, g.cat, cart); v.State != "cancelled" {
		t.Fatalf("taken down: %s", toJSON(t, v))
	}

	// the group closed with one open: called off by the sweep
	m, err = a.GroupSend(ctx, g.ann, g.gid, gorderIn(g, nil))
	noErr(t, err)
	cart = m.GOrder.ID
	noErr(t, a.DissolveOwnGroup(ctx, g.ann, g.gid))
	_, err = a.GroupOrderSweep(ctx)
	noErr(t, err)
	if st := cartStatus(t, cart); st != "cancelled" {
		t.Fatalf("after its group closed it is kept as %s", st)
	}
}
