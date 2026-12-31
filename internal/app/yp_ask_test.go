package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 黄页 站内咨询 and the entry's card (docs/YELLOW_PAGES_DESIGN.md HY13,
// HY16, §22.5): someone asks the keeper of an entry here, as a listing's
// buyer asks its seller; only an entry its keeper keeps takes messages; a
// block is the person's; an entry deleted leaves its conversations to be
// read; so many a day; the card goes in a chat and in a group of one's own.

func ypAskRow(t *testing.T, who, id int64) *app.YpAskRow {
	t.Helper()
	list, err := testApp.MyYpAsks(context.Background(), who)
	noErr(t, err)
	for _, r := range list {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func TestYpAsk(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 0 })
	keeper := old(t)
	shop, err := c.ypShop(t, keeper, nil)
	noErr(t, err)
	asker := old(t)

	// the page offers it to others, not to its keeper
	page, err := testApp.YpByCode(ctx, asker, shop.Code, "zh", nil)
	noErr(t, err)
	if !page.Ask || page.AskID != 0 {
		t.Fatalf("its page: ask %v %d", page.Ask, page.AskID)
	}
	mine, err := testApp.YpByCode(ctx, keeper, shop.Code, "zh", nil)
	noErr(t, err)
	if mine.Ask {
		t.Fatal("the keeper is offered to ask themselves")
	}
	_, err = testApp.StartYpAsk(ctx, keeper, shop.Code, app.DealIn{Body: "自己问自己"})
	wantCode(t, err, "VALIDATION")
	// a link never goes, and opens nothing
	_, err = testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "看这里 https://bit.ly/x"})
	wantCode(t, err, "LINK_BLOCKED")
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM deal_threads WHERE yp_entry_id=$1`, shop.ID).Scan(&n))
	if n != 0 {
		t.Fatal("a refused first message opened a conversation")
	}
	st, err := testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "周六中午营业吗？", ClientID: "y1"})
	noErr(t, err)
	st2, err := testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "有包间吗", ClientID: "y2"})
	noErr(t, err)
	if st2.ID != st.ID {
		t.Fatal("two conversations of one entry and asker")
	}
	page, err = testApp.YpByCode(ctx, asker, shop.Code, "zh", nil)
	noErr(t, err)
	if page.AskID != st.ID {
		t.Fatalf("the page opens the conversation again: %d", page.AskID)
	}
	// 咨询 counts once a person a day in its numbers (HY47)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM yp_hits WHERE entry_id=$1 AND kind='ask'`, shop.ID).Scan(&n))
	if n != 1 {
		t.Fatalf("asks counted %d", n)
	}

	// the keeper's list and inbox
	row := ypAskRow(t, keeper, st.ID)
	if row == nil || row.Side != "keeper" || row.Code != shop.Code || row.Unread != 2 || row.LastSender != "them" || !row.Open {
		t.Fatalf("keeper's row: %+v", row)
	}
	inbox, err := testApp.CustomerInbox(ctx, keeper, nil)
	noErr(t, err)
	found := false
	for _, r := range inbox.Rows {
		if r.Kind == app.InboxYp && r.ID == st.ID && r.Yp != nil && r.Unread == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("not in the keeper's inbox: %s", toJSON(t, inbox.Rows))
	}

	// the keeper asks for a deposit: a warning under it for the asker, not for the keeper
	sent, err := testApp.SendYpAsk(ctx, keeper, st.ID, app.DealIn{Body: "可以订，先付定金 200 我给你留位子"})
	noErr(t, err)
	if !slices.Contains(sent.Tips, "money") {
		t.Fatalf("tips: %+v", sent)
	}
	av, err := testApp.YpAskOf(ctx, asker, st.ID, 0)
	noErr(t, err)
	kv, err := testApp.YpAskOf(ctx, keeper, st.ID, 0)
	noErr(t, err)
	if !hasTip(av.Messages) || hasTip(kv.Messages) || av.Side != "asker" || kv.Side != "keeper" || av.Entry == nil || av.Entry.Code != shop.Code || !av.Open {
		t.Fatalf("asker %s keeper %s", toJSON(t, av), toJSON(t, kv))
	}
	// the keeper's message and the warning under it
	if row := ypAskRow(t, asker, st.ID); row == nil || row.Side != "asker" || row.Unread != 2 || row.LastSender != "them" {
		t.Fatalf("asker's row: %+v", row)
	}
	// someone else reads nothing of it
	_, err = testApp.YpAskOf(ctx, old(t), st.ID, 0)
	wantCode(t, err, "DEAL_NOT_FOUND")
	// the asker reports the keeper's message: the platform reads it as the directory's
	var msgID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT max(id) FROM deal_messages WHERE thread_id=$1 AND sender='other'`, st.ID).Scan(&msgID))
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: asker}, app.ReportIn{Kind: "deal", ID: msgID, Reason: "scam"}))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM content_reports WHERE target_kind='deal' AND target_id=$1`, msgID).Scan(&n))
	if n != 1 {
		t.Fatalf("reports %d", n)
	}

	// a block is the person's: the keeper blocks the asker, who writes no more and asks nothing else of them
	noErr(t, testApp.BlockYpAsk(ctx, keeper, st.ID, true))
	_, err = testApp.SendYpAsk(ctx, asker, st.ID, app.DealIn{Body: "还在吗"})
	wantCode(t, err, "DEAL_BLOCKED")
	other, err := c.ypShop(t, keeper, nil)
	noErr(t, err)
	_, err = testApp.StartYpAsk(ctx, asker, other.Code, app.DealIn{Body: "这家呢"})
	wantCode(t, err, "YP_NOT_FOUND")
	var blocked bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2)`, keeper, asker).Scan(&blocked))
	if !blocked {
		t.Fatal("not the person's block")
	}
	if kv, err = testApp.YpAskOf(ctx, keeper, st.ID, 0); err != nil || !kv.Blocked {
		t.Fatalf("the keeper's side: %v %+v", err, kv)
	}
	noErr(t, testApp.BlockYpAsk(ctx, keeper, st.ID, false))
	_, err = testApp.SendYpAsk(ctx, asker, st.ID, app.DealIn{Body: "那周日呢"})
	noErr(t, err)

	// an entry deleted: its conversations are only read, by the generic way in too
	noErr(t, testApp.DeleteYp(ctx, keeper, shop.Code))
	_, err = testApp.SendYpAsk(ctx, asker, st.ID, app.DealIn{Body: "人呢"})
	wantCode(t, err, "DEAL_CLOSED")
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: keeper}, st.ID, app.DealIn{Body: "关了"})
	wantCode(t, err, "DEAL_CLOSED")
	av, err = testApp.YpAskOf(ctx, asker, st.ID, 0)
	noErr(t, err)
	if !av.Gone || av.Open {
		t.Fatalf("after it was deleted: %+v", av)
	}
	if row := ypAskRow(t, asker, st.ID); row == nil || row.Open {
		t.Fatalf("the row after: %+v", row)
	}
	_, err = testApp.StartYpAsk(ctx, old(t), shop.Code, app.DealIn{Body: "还开吗"})
	wantCode(t, err, "YP_NOT_FOUND")

	inboxShaken(t, keeper, app.InboxYp)
	inboxShaken(t, asker, app.InboxYp)
}

// Who takes messages: an entry its keeper keeps; not one someone recommended
// and nobody claimed. A new account asks so many a day; the community's
// gate first.
func TestYpAskWho(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 0 })
	rec, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	asker := old(t)
	page, err := testApp.YpByCode(ctx, asker, rec.Code, "zh", nil)
	noErr(t, err)
	if page.Ask {
		t.Fatal("one recommended and not claimed is offered to ask")
	}
	_, err = testApp.StartYpAsk(ctx, asker, rec.Code, app.DealIn{Body: "你好"})
	wantCode(t, err, "YP_NO_ASK")
	_, err = testApp.StartYpAsk(ctx, asker, "NOPE0000", app.DealIn{Body: "你好"})
	wantCode(t, err, "YP_NOT_FOUND")

	// the gate: one who has not joined the community
	stranger, _ := customer(t)
	shop, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	_, err = testApp.StartYpAsk(ctx, stranger, shop.Code, app.DealIn{Body: "你好"})
	wantCode(t, err, "COMMUNITY_GATE")

	// a new account, no order: 5 new conversations a day
	young := pal(t)
	for i := range 5 {
		s, err := c.ypShop(t, old(t), nil)
		noErr(t, err)
		_, err = testApp.StartYpAsk(ctx, young, s.Code, app.DealIn{Body: "请问营业到几点"})
		if err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
	}
	_, err = testApp.StartYpAsk(ctx, young, shop.Code, app.DealIn{Body: "请问营业到几点"})
	wantCode(t, err, "DAILY_LIMIT")
}

// The entry's card (HY16): in a group of one's own and a chat; one deleted
// is no card; a meetup's goes in one's group too (its 分享 sheet).
func TestYpCard(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	ownRules(t, nil)
	keeper := old(t)
	shop, err := c.ypShop(t, keeper, nil)
	noErr(t, err)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)

	msg, err := testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "yp", ID: shop.ID}}})
	noErr(t, err)
	if msg == nil {
		t.Fatal("no message")
	}
	views, err := testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: bob}, []app.CardRef{{K: "yp", ID: shop.ID}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State != "ok" || views[0].Yp == nil || views[0].Code != shop.Code {
		t.Fatalf("its card: %s", toJSON(t, views))
	}
	m, err := c.start(t, meetupHost(t), nil)
	noErr(t, err)
	_, err = testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "meetup", ID: m.ID}}})
	noErr(t, err)

	// one recommended and not claimed is a card too: it is out for all
	rec, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	_, err = testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "yp", ID: rec.ID}}})
	noErr(t, err)

	// deleted: no card, and the one sent says it is gone
	noErr(t, testApp.DeleteYp(ctx, keeper, shop.Code))
	_, err = testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "yp", ID: shop.ID}}})
	wantCode(t, err, "CARD_NOT_HERE")
	views, err = testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: bob}, []app.CardRef{{K: "yp", ID: shop.ID}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State == "ok" || views[0].Yp != nil {
		t.Fatalf("a deleted one's card: %s", toJSON(t, views))
	}
}
