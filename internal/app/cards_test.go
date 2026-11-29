package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Card messages (docs/CARD_MESSAGE_DESIGN.md).

// chatCards plays a card message through OpenIM's two callbacks and returns
// its client id, or the reason it was refused.
func chatCards(t *testing.T, from, to string, cards []app.CardRef, ex string) (string, error) {
	t.Helper()
	ctx := context.Background()
	data, _ := json.Marshal(map[string]any{"t": "cards", "c": cards, "s": []map[string]string{{"n": "假的名字", "p": "₱1"}}})
	content, _ := json.Marshal(map[string]string{"data": string(data)})
	id := uniq("cm")
	h := app.ChatHook{SendID: from, RecvID: to, ContentType: 110, SessionType: 1, Content: string(content), Ex: ex,
		ServerMsgID: uniq("srv"), ClientMsgID: id, SendTime: time.Now().UnixMilli()}
	if err := testApp.ChatBeforeSend(ctx, h); err != nil {
		return "", err
	}
	return id, testApp.ChatAfterSend(ctx, h)
}

func chatText(t *testing.T, from, to, text, ex string) {
	t.Helper()
	ctx := context.Background()
	content, _ := json.Marshal(map[string]string{"content": text})
	h := app.ChatHook{SendID: from, RecvID: to, ContentType: 101, SessionType: 1, Content: string(content), Ex: ex,
		ServerMsgID: uniq("srv"), ClientMsgID: uniq("cm"), SendTime: time.Now().UnixMilli()}
	noErr(t, testApp.ChatBeforeSend(ctx, h))
	noErr(t, testApp.ChatAfterSend(ctx, h))
}

func ownerID(t *testing.T, s *store) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&id))
	return id
}

// What may be sent where, how it looks to whoever opens it, and what the
// lists say.
func TestCardMessages(t *testing.T) {
	s, other := newStore(t, false), newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	c2, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID)
	staff := fmt.Sprintf(`{"uid":%d}`, ownerID(t, s))
	chatText(t, cIM, bIM, "chicken 辣不辣？", "")

	// a customer: products of this store, not another's, not an offer
	item := []app.CardRef{{K: "item", ID: s.chicken}, {K: "item", ID: s.tea}}
	cm, err := chatCards(t, cIM, bIM, item, "")
	noErr(t, err)
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "item", ID: other.chicken}}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	promo := s.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000,
		AppliesDelivery: true, AppliesPickup: true})
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "promo", ID: promo}}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	// one kind, six at most
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "item", ID: s.chicken}, {K: "order", ID: 1}}, "")
	wantCode(t, err, "VALIDATION")
	seven := []app.CardRef{}
	for i := 0; i < 7; i++ {
		seven = append(seven, app.CardRef{K: "item", ID: s.chicken + int64(i)})
	}
	_, err = chatCards(t, cIM, bIM, seven, "")
	wantCode(t, err, "VALIDATION")

	// the store: an offer of its own, sent by its desk
	pm, err := chatCards(t, bIM, cIM, []app.CardRef{{K: "promo", ID: promo}}, staff)
	noErr(t, err)
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "promo", ID: promo}}, `{"uid":999999}`)
	wantCode(t, err, "FORBIDDEN")

	// the lists name the cards from what was looked up, never what the sender wrote
	chats, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{})
	noErr(t, err)
	if len(chats) != 1 || chats[0].LastKind != "card:promo" || chats[0].LastText == "" || chats[0].LastText == "假的名字" {
		t.Fatalf("the list: %+v", chats)
	}

	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "item", ID: s.water}}, staff)
	noErr(t, err)

	// opening: as it is now, the price it was sent with kept apart
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET price=17900 WHERE id=$1`, s.chicken)
	noErr(t, err)
	look, err := a.LookCards(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, app.CardLook{Cards: item, Msgs: []string{cm}}, "zh")
	noErr(t, err)
	if len(look.Cards) != 2 || look.Cards[0].Name != "chicken" || look.Cards[0].Price != 17900 || look.Cards[0].State != "ok" ||
		!look.Cards[0].From || look.Cards[0].Slug != s.slug {
		t.Fatalf("the cards now: %+v", look.Cards)
	}
	if sent := look.Msgs[cm].Sent; len(sent) != 2 || sent[0].P != 16900 || sent[1].P != 6900 {
		t.Fatalf("sent with: %+v", look.Msgs)
	}
	// another customer does not get this conversation's prices
	look, err = a.LookCards(ctx, app.CardViewer{Kind: "customer", CustomerID: c2}, app.CardLook{Cards: item, Msgs: []string{cm}}, "zh")
	noErr(t, err)
	if len(look.Msgs) != 0 {
		t.Fatalf("someone else's conversation: %+v", look.Msgs)
	}

	// what the customer did shows to the store only
	noErr(t, a.NoteCardEvent(ctx, cust, app.CardEvent{Chat: "chat", Slug: s.slug, Msg: pm, K: "promo", ID: promo}, "open"))
	noErr(t, a.NoteCardEvent(ctx, cust, app.CardEvent{Chat: "chat", Slug: s.slug, Msg: pm, K: "promo", ID: promo}, "open"))
	wantCode(t, a.NoteCardEvent(ctx, c2, app.CardEvent{Chat: "chat", Slug: s.slug, Msg: pm, K: "promo", ID: promo}, "open"), "NOT_FOUND")
	pr := []app.CardRef{{K: "promo", ID: promo}}
	look, err = a.LookCards(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, app.CardLook{Cards: pr, Msgs: []string{pm}}, "zh")
	noErr(t, err)
	if o := look.Msgs[pm].Opened; len(o) != 1 || o[0].ID != promo || look.Cards[0].Text == "" || look.Cards[0].State != "ok" {
		t.Fatalf("opened, once: %+v %+v", look.Msgs, look.Cards)
	}
	look, err = a.LookCards(ctx, app.CardViewer{Kind: "store", BranchID: other.branchID}, app.CardLook{Cards: pr, Msgs: []string{pm}}, "zh")
	noErr(t, err)
	if len(look.Msgs) != 0 {
		t.Fatalf("another store sees nothing of it: %+v", look.Msgs)
	}
	look, err = a.LookCards(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, app.CardLook{Cards: pr, Msgs: []string{pm}}, "zh")
	noErr(t, err)
	if len(look.Msgs[pm].Opened) != 0 {
		t.Fatalf("the customer is not told: %+v", look.Msgs)
	}

	// an ended offer, a product taken off
	_, err = a.DB.Exec(ctx, `UPDATE promotions SET status='ended' WHERE id=$1`, promo)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=true WHERE id=$1`, s.tea)
	noErr(t, err)
	vs, err := a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, append(pr, item...), "zh")
	noErr(t, err)
	if vs[0].State != "ended" || vs[1].State != "ok" || vs[2].State != "sold_out" {
		t.Fatalf("states: %+v", vs)
	}
	_, err = chatCards(t, bIM, cIM, pr, staff)
	wantCode(t, err, "CARD_NOT_HERE")

	// orders: the customer's own, and an order card says nothing to others
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}})
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "order", ID: o.ID}}, "")
	wantCode(t, err, "CARD_NOT_HERE") // placed by another phone
	_, err = a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cust)
	noErr(t, err)
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "order", ID: o.ID}}, "")
	noErr(t, err)
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "order", ID: o.ID}}, staff)
	noErr(t, err)
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: c2}, []app.CardRef{{K: "order", ID: o.ID}}, "zh")
	noErr(t, err)
	if vs[0].State != "invalid" || vs[0].PublicNo != "" || vs[0].Total != 0 || vs[0].Token != "" {
		t.Fatalf("someone else's order: %+v", vs[0])
	}
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, []app.CardRef{{K: "order", ID: o.ID}}, "zh")
	noErr(t, err)
	if vs[0].State != "ok" || vs[0].PublicNo == "" || vs[0].Token != "" || vs[0].Total != o.Totals.Total {
		t.Fatalf("the store's order, without the customer's link: %+v", vs[0])
	}
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, []app.CardRef{{K: "order", ID: o.ID}}, "zh")
	noErr(t, err)
	if vs[0].Token == "" {
		t.Fatalf("the customer's own order opens: %+v", vs[0])
	}

	// a customer's coupon: their own, where it works; never the store's to send
	mine := s.give(t, cust, app.CouponStoreThreshold, 1500, 10000, 7)
	theirs := s.give(t, c2, app.CouponStoreThreshold, 1500, 10000, 7)
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "mycoupon", ID: mine}}, "")
	noErr(t, err)
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "mycoupon", ID: theirs}}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, cIM, fmt.Sprintf("b_%d", other.branchID), []app.CardRef{{K: "mycoupon", ID: mine}}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "mycoupon", ID: mine}}, staff)
	wantCode(t, err, "CARD_NOT_HERE")
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: c2}, []app.CardRef{{K: "mycoupon", ID: mine}}, "zh")
	noErr(t, err)
	if vs[0].State != "invalid" || vs[0].Value != 0 {
		t.Fatalf("someone else's coupon (Q28): %+v", vs[0])
	}
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, []app.CardRef{{K: "mycoupon", ID: mine}}, "zh")
	noErr(t, err)
	if vs[0].State != "ok" || vs[0].Value != 1500 || vs[0].Text == "" {
		t.Fatalf("the store the customer talks to sees it: %+v", vs[0])
	}

	// the platform's support: any store's product; a coupon of the customer's
	pIM := "p_1"
	h := func(from, to string, cards []app.CardRef) error {
		data, _ := json.Marshal(map[string]any{"t": "cards", "c": cards})
		content, _ := json.Marshal(map[string]string{"data": string(data)})
		hk := app.ChatHook{SendID: from, RecvID: to, ContentType: 110, SessionType: 1, Content: string(content),
			ServerMsgID: uniq("srv"), ClientMsgID: uniq("cm"), SendTime: time.Now().UnixMilli()}
		if err := a.ChatBeforeSend(ctx, hk); err != nil {
			return err
		}
		return a.ChatAfterSend(ctx, hk)
	}
	noErr(t, h(cIM, pIM, []app.CardRef{{K: "item", ID: other.chicken}}))
	noErr(t, h(cIM, pIM, []app.CardRef{{K: "mycoupon", ID: mine}}))
	wantCode(t, h(cIM, pIM, []app.CardRef{{K: "mycoupon", ID: theirs}}), "CARD_NOT_HERE")
	wantCode(t, h(cIM, pIM, []app.CardRef{{K: "promo", ID: promo}}), "CARD_NOT_HERE")
	desk := fmt.Sprintf("s_%d", s.branchID)
	_, err = a.DB.Exec(ctx, `UPDATE promotions SET status='active' WHERE id=$1`, promo)
	noErr(t, err)
	wantCode(t, h(desk, pIM, []app.CardRef{{K: "promo", ID: promo}}), "FORBIDDEN") // no member of staff named
	var last string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind FROM support_threads WHERE party=$1`, cIM).Scan(&last))
	if last != "card:mycoupon" {
		t.Fatalf("support list: %s", last)
	}

	// where a copied card can be pasted (§6.6.5)
	ts, err := a.PasteTargets(ctx, cust, app.CardRef{K: "item", ID: s.chicken})
	noErr(t, err)
	if len(ts) != 2 || ts[0].Kind != "support" || ts[1].Slug != s.slug || ts[1].New {
		t.Fatalf("a product: the platform and its store: %+v", ts)
	}
	ts, err = a.PasteTargets(ctx, cust, app.CardRef{K: "item", ID: other.chicken})
	noErr(t, err)
	if len(ts) != 2 || ts[1].Slug != other.slug || !ts[1].New {
		t.Fatalf("a product of a store not talked to yet: %+v", ts)
	}
	ts, err = a.PasteTargets(ctx, c2, app.CardRef{K: "mycoupon", ID: mine})
	noErr(t, err)
	if len(ts) != 0 {
		t.Fatalf("someone else's coupon goes nowhere: %+v", ts)
	}
	ts, err = a.PasteTargets(ctx, cust, app.CardRef{K: "order", ID: o.ID})
	noErr(t, err)
	if len(ts) != 2 || ts[1].Slug != s.slug {
		t.Fatalf("an order: the platform and its store: %+v", ts)
	}

	// links pasted into a conversation
	hosts := []string{"order.example.test"}
	cv := app.CardViewer{Kind: "customer", CustomerID: cust}
	u, err := a.UnfurlCard(ctx, cv, fmt.Sprintf("看看这个 https://order.example.test/mall/s/%s?item=%d", s.slug, s.chicken), hosts, "zh")
	noErr(t, err)
	if u.Card.K != "item" || u.Card.ID != s.chicken || u.View.Name != "chicken" {
		t.Fatalf("a product link: %+v", u)
	}
	_, err = a.UnfurlCard(ctx, cv, fmt.Sprintf("https://elsewhere.test/mall/s/%s?item=%d", s.slug, s.chicken), hosts, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.UnfurlCard(ctx, cv, fmt.Sprintf("https://order.example.test/mall/s/%s?item=%d", s.slug, other.chicken), hosts, "zh")
	wantCode(t, err, "NOT_FOUND") // a product of another store under this store's address
	u, err = a.UnfurlCard(ctx, cv, "https://order.example.test/mall/s/"+s.slug, hosts, "zh")
	noErr(t, err)
	if u.Card.K != "store" || u.View.Name == "" {
		t.Fatalf("a store link: %+v", u)
	}
	u, err = a.UnfurlCard(ctx, cv, "https://order.example.test/orders?no="+o.PublicNo, hosts, "zh")
	noErr(t, err)
	if u.Card.K != "order" || u.Card.ID != o.ID {
		t.Fatalf("an order link: %+v", u)
	}
	_, err = a.UnfurlCard(ctx, app.CardViewer{Kind: "customer", CustomerID: c2}, "https://order.example.test/orders?no="+o.PublicNo, hosts, "zh")
	wantCode(t, err, "CARD_NOT_YOURS")
	_, err = a.UnfurlCard(ctx, app.CardViewer{Kind: "customer", CustomerID: c2}, fmt.Sprintf("https://order.example.test/me/coupons?c=%d", mine), hosts, "zh")
	wantCode(t, err, "CARD_NOT_YOURS")
	u, err = a.UnfurlCard(ctx, cv, fmt.Sprintf("https://order.example.test/me/coupons?c=%d", mine), hosts, "zh")
	noErr(t, err)
	if u.Card.K != "mycoupon" || u.View.Value != 1500 {
		t.Fatalf("my coupon link: %+v", u)
	}

	// the store's drawer: what the customer just named comes first
	picks, err := a.StoreCardPicks(ctx, s.branchID, 0, cust, "item", "zh")
	noErr(t, err)
	groups := map[int64]app.CardPick{}
	for _, p := range picks {
		groups[p.Card.ID] = p
	}
	if groups[s.chicken].Group != "mentioned" || groups[s.tea].Why != "sold_out" || groups[s.tea].Group != "all" || groups[s.water].Group != "recent" {
		t.Fatalf("drawer: %+v", picks)
	}
	offers, err := a.StoreCardPicks(ctx, s.branchID, 0, cust, "offer", "zh")
	noErr(t, err)
	if len(offers) != 1 || offers[0].Card.K != "promo" || offers[0].Why != "" {
		t.Fatalf("offers: %+v", offers)
	}
}

// docs/CARD_MESSAGE_DESIGN.md §10: a coupon claimed from a card in the chat
// is the same coupon as one claimed on the store's page, and the same order
// costs the same with either. Every order is checked (docs/PRICING_CHECK.md).
func TestCardCouponSameMoney(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	batch, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "满100减15", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7}, s.staff)
	noErr(t, err)
	viaChat, chatPhone := customer(t)
	viaPage, pagePhone := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", viaChat), fmt.Sprintf("b_%d", s.branchID)
	chatText(t, cIM, bIM, "有券吗", "")
	cm, err := chatCards(t, bIM, cIM, []app.CardRef{{K: "coupon", ID: batch}}, fmt.Sprintf(`{"uid":%d}`, ownerID(t, s)))
	noErr(t, err)

	// the card shows the coupon as the store's page does, claimed or not
	cr := []app.CardRef{{K: "coupon", ID: batch}}
	vs, err := a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: viaChat}, cr, "zh")
	noErr(t, err)
	page, err := a.StoreCoupons(ctx, s.slug, viaChat)
	noErr(t, err)
	if vs[0].State != "ok" || vs[0].Claimed || vs[0].Value != page[0].Value || vs[0].Threshold != page[0].Threshold ||
		vs[0].CouponKind != page[0].Kind || vs[0].Slug != s.slug {
		t.Fatalf("card %+v, page %+v", vs[0], page[0])
	}

	// claimed from the card (the same ClaimCoupon), and on the page
	fromChat, err := a.ClaimCoupon(ctx, vs[0].Slug, batch, viaChat)
	noErr(t, err)
	noErr(t, a.NoteCardEvent(ctx, viaChat, app.CardEvent{Chat: "chat", Slug: s.slug, Msg: cm, K: "coupon", ID: batch}, "claim"))
	fromPage, err := a.ClaimCoupon(ctx, s.slug, batch, viaPage)
	noErr(t, err)
	if fromChat.Value != fromPage.Value || fromChat.Threshold != fromPage.Threshold || fromChat.Kind != fromPage.Kind ||
		!fromChat.ExpiresAt.Truncate(time.Hour).Equal(fromPage.ExpiresAt.Truncate(time.Hour)) {
		t.Fatalf("chat %+v, page %+v", fromChat, fromPage)
	}
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: viaChat}, cr, "zh")
	noErr(t, err)
	if !vs[0].Claimed || vs[0].MineID != fromChat.ID {
		t.Fatalf("claimed on the card: %+v", vs[0])
	}
	look, err := a.LookCards(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, app.CardLook{Cards: cr, Msgs: []string{cm}}, "zh")
	noErr(t, err)
	if c := look.Msgs[cm].Claimed; len(c) != 1 || c[0].ID != batch {
		t.Fatalf("the store sees it claimed from its message: %+v", look.Msgs)
	}

	// the same cart, each with its coupon
	place := func(phone string, coupon int64) *app.Order {
		ids := []int64{coupon}
		q := s.quoteAs(t, phone, "pickup", &ids)
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		if o.Totals.Total != q.Totals.Total {
			t.Fatalf("placed %d, quoted %d", o.Totals.Total, q.Totals.Total)
		}
		return o
	}
	oc := place(chatPhone, fromChat.ID)
	checked(t, "coupon claimed from the chat", oc.ID)
	op := place(pagePhone, fromPage.ID)
	checked(t, "coupon claimed on the page", op.ID)
	if oc.Totals != op.Totals {
		t.Fatalf("chat %+v, page %+v", oc.Totals, op.Totals)
	}
	if len(oc.Discounts) != len(op.Discounts) {
		t.Fatalf("discounts: %+v / %+v", oc.Discounts, op.Discounts)
	}
	off := int64(0)
	for i := range oc.Discounts {
		dc, dp := oc.Discounts[i], op.Discounts[i]
		if dc.Kind != dp.Kind || dc.Amount != dp.Amount || dc.FundedBy != dp.FundedBy || dc.Name != dp.Name {
			t.Fatalf("discount %d: %+v / %+v", i, dc, dp)
		}
		if dc.CouponID != nil {
			off += dc.Amount
		}
	}
	if off != 1500 {
		t.Fatalf("the coupon took %d off, want 1500", off)
	}
	// both coupons used by their orders
	for _, c := range [][2]int64{{fromChat.ID, oc.ID}, {fromPage.ID, op.ID}} {
		st, ord := couponStatus(t, c[0])
		if st != "used" || ord == nil || *ord != c[1] {
			t.Fatalf("coupon %d: %s %v", c[0], st, ord)
		}
	}
}
