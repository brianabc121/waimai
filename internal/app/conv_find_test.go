package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestFindInConvs: the customer finds their own messages, in every kind of
// conversation they are in, by words or by kind; nobody else's
// (docs/IM_UX_DESIGN.md §6.17).
func TestFindInConvs(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	cid := eater(t, s)
	stranger, _ := customer(t)
	find := func(who int64, f app.ConvFind) []app.ConvHit {
		t.Helper()
		found, err := a.FindInConvs(ctx, who, f)
		noErr(t, err)
		return found.Hits
	}
	one := func(hits []app.ConvHit, kind string) *app.ConvHit {
		t.Helper()
		for i := range hits {
			if hits[i].Kind == kind {
				return &hits[i]
			}
		}
		return nil
	}

	// a store chat and support, as the chat server's callbacks keep them
	var thread, support int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`, cid, s.branchID).Scan(&thread))
	tag := uniq("m")
	for i, m := range [][3]string{{"customer", "text", "老板，剁椒鱼头可以少辣吗？"}, {"store", "text", "可以，菜单在这 https://example.com/menu"},
		{"store", "image", "abc123"}, {"store", "cards", `[{"k":"item","id":1}]`}} {
		_, err := a.DB.Exec(ctx, `INSERT INTO chat_messages (thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
			VALUES ($1, $2, $3, $4, $5, $6, now() - make_interval(mins => 10 - $7))`, thread, m[0], m[1], m[2], fmt.Sprintf("%s-%d", tag, i), fmt.Sprintf("c%s-%d", tag, i), i)
		noErr(t, err)
	}
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO support_threads (party, customer_id) VALUES ($1, $2) RETURNING id`, app.CustomerParty(cid), cid).Scan(&support))
	_, err := a.DB.Exec(ctx, `INSERT INTO support_messages (thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
		VALUES ($1, 'platform', 'text', '单子里的鱼头少了一份，已经退款', $2, $3, now() - interval '1 day')`, support, tag+"-s", "c"+tag+"-s")
	noErr(t, err)
	// a group the customer is in
	owner := userByLogin(t, s.ownerName)
	gid, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	if g := joinGroup(t, cid, brand); g != gid {
		t.Fatalf("joined %d, not %d", g, gid)
	}
	gm, err := say(cid, gid, "周五午市剁椒鱼头接龙")
	noErr(t, err)

	hits := find(cid, app.ConvFind{Q: "鱼头"})
	st, sp, gr := one(hits, "store"), one(hits, "support"), one(hits, "group")
	if len(hits) != 3 || st == nil || sp == nil || gr == nil {
		t.Fatalf("found %+v", hits)
	}
	if st.ID != thread || st.Msg != "c"+tag+"-0" || !st.Mine || st.What != "text" || sp.ID != 0 || sp.Mine || sp.Msg != "c"+tag+"-s" ||
		gr.ID != gid || gr.Msg != fmt.Sprint(gm.Seq) || !gr.Mine {
		t.Fatalf("found %+v %+v %+v", st, sp, gr)
	}
	if hits[0].Kind != "group" || hits[2].Kind != "support" {
		t.Fatalf("the newest first: %+v", hits)
	}
	// by kind
	if h := find(cid, app.ConvFind{Type: "link"}); len(h) != 1 || h[0].Text != "可以，菜单在这 https://example.com/menu" {
		t.Fatalf("links: %+v", h)
	}
	if h := find(cid, app.ConvFind{Type: "photo"}); len(h) != 1 || h[0].URL != "/api/v1/chat-images/abc123" || h[0].What != "image" {
		t.Fatalf("photos: %+v", h)
	}
	if h := find(cid, app.ConvFind{Type: "card"}); len(h) != 1 || h[0].What != "cards" {
		t.Fatalf("cards: %+v", h)
	}
	// in one conversation
	if h := find(cid, app.ConvFind{Q: "鱼头", Kind: "store", ID: thread}); len(h) != 1 || h[0].Kind != "store" {
		t.Fatalf("in the store chat: %+v", h)
	}
	if h := find(cid, app.ConvFind{Q: "鱼头", Kind: "support"}); len(h) != 1 || h[0].Kind != "support" {
		t.Fatalf("in support: %+v", h)
	}
	n, latest, err := a.CountInConv(ctx, cid, "store", thread)
	noErr(t, err)
	if n.Photos != 1 || n.Links != 1 || n.Cards != 1 || len(latest) != 1 {
		t.Fatalf("counted %+v %+v", n, latest)
	}
	// nobody else's, and not what the customer left
	if h := find(stranger, app.ConvFind{Q: "鱼头"}); len(h) != 0 {
		t.Fatalf("a stranger found %+v", h)
	}
	if h := find(stranger, app.ConvFind{Q: "鱼头", Kind: "store", ID: thread}); len(h) != 0 {
		t.Fatalf("a stranger found %+v", h)
	}
	noErr(t, a.LeaveGroup(ctx, cid, gid))
	if h := find(cid, app.ConvFind{Q: "鱼头"}); len(h) != 2 || one(h, "group") != nil {
		t.Fatalf("after leaving the group: %+v", h)
	}
	_, err = a.FindInConvs(ctx, cid, app.ConvFind{Type: "video"})
	wantCode(t, err, "VALIDATION")
	if h := find(cid, app.ConvFind{}); len(h) != 0 {
		t.Fatalf("nothing asked: %+v", h)
	}

	// the rider of an order
	o, rcid := riderChatOrder(t, s)
	m, err := a.RiderChatSend(ctx, app.RiderChatViewer{CustomerID: rcid}, o.ID, app.RiderChatInput{Kind: "text", Text: "鱼头放门口就好"})
	noErr(t, err)
	if h := find(rcid, app.ConvFind{Q: "门口"}); len(h) != 1 || h[0].Kind != "rider" || h[0].ID != 0 || h[0].Key != o.OrderNo || h[0].Msg != fmt.Sprint(m.ID) || !h[0].Mine {
		t.Fatalf("rider chat: %+v", h)
	}

	// a second-hand deal, from both sides
	mk := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	seller := mk.seller(t)
	sofa := mk.list(t, seller, "布艺沙发")
	buyer, _ := customer(t)
	dt, err := a.StartListingDeal(ctx, buyer, sofa.ID, app.DealIn{Body: "沙发还在吗？", ClientID: "c1"})
	noErr(t, err)
	if h := find(buyer, app.ConvFind{Q: "沙发还在"}); len(h) != 1 || h[0].Kind != "deal" || h[0].ID != dt.ID || !h[0].Mine {
		t.Fatalf("the buyer: %+v", h)
	}
	if h := find(seller, app.ConvFind{Q: "沙发还在", Kind: "deal", ID: dt.ID}); len(h) != 1 || h[0].Mine {
		t.Fatalf("the seller: %+v", h)
	}
}
