package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// TestRiderChatQuoteReactRecall: in a rider's conversation a message quotes
// another, each side reacts once, and a sender takes a message back within
// 15 minutes; the page hears what changed since it last read, the store's
// page sees it recalled, the platform still reads it (docs/IM_UX_DESIGN.md
// §6.7–§6.9).
func TestRiderChatQuoteReactRecall(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	o, customer := riderChatOrder(t, s)
	cu, r1 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}
	desk, admin := app.RiderChatViewer{BranchID: s.branchID}, app.RiderChatViewer{Admin: true}

	first, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code 1234", ClientID: "a1"})
	noErr(t, err)
	ans, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "ok, at the gate", ClientID: "b1", Reply: first.ID})
	noErr(t, err)
	if ans.Reply == nil || ans.Reply.ID != first.ID || ans.Reply.Sender != "customer" || ans.Reply.Text != "gate code 1234" {
		t.Fatalf("quote: %+v", ans.Reply)
	}
	// a quote of another order's message is left out
	other, _ := riderChatOrder(t, s)
	m, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "x", Reply: other.ID * 1000})
	noErr(t, err)
	if m.Reply != nil {
		t.Fatalf("a quote from elsewhere: %+v", m.Reply)
	}

	v, err := a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	since, after := time.UnixMilli(v.Now), v.Messages[len(v.Messages)-1].ID
	// one reaction from each side; again replaces it, "" takes it back
	noErr(t, a.RiderChatReact(ctx, cu, o.ID, ans.ID, "👍"))
	noErr(t, a.RiderChatReact(ctx, cu, o.ID, ans.ID, "❤️"))
	noErr(t, a.RiderChatReact(ctx, r1, o.ID, ans.ID, "🙏"))
	wantCode(t, a.RiderChatReact(ctx, cu, o.ID, ans.ID, "ok"), "VALIDATION")
	wantCode(t, a.RiderChatReact(ctx, desk, o.ID, ans.ID, "👍"), "RIDER_CHAT_READONLY")
	v, err = a.RiderChatSince(ctx, cu, o.ID, after, since)
	noErr(t, err)
	if len(v.Messages) != 0 || len(v.Changed) != 1 || v.Changed[0].ID != ans.ID {
		t.Fatalf("the page hears what changed: %+v", v.Changed)
	}
	if r := v.Changed[0].Reacts; len(r) != 2 || r[0].Emoji != "❤️" || r[0].Who != "customer" || r[1].Who != "rider" {
		t.Fatalf("reactions: %+v", r)
	}
	noErr(t, a.RiderChatReact(ctx, r1, o.ID, ans.ID, ""))

	// recall: one's own, within 15 minutes; the store's page reads it recalled
	wantCode(t, a.RiderChatRecall(ctx, r1, o.ID, first.ID), "FORBIDDEN")
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, first.ID))
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, first.ID)) // again: nothing more
	wantCode(t, a.RiderChatReact(ctx, r1, o.ID, first.ID, "👍"), "NOT_FOUND")
	for _, w := range []app.RiderChatViewer{r1, desk} {
		v, err = a.RiderChat(ctx, w, o.ID, 0)
		noErr(t, err)
		got := v.Messages[0]
		if got.ID != first.ID || !got.Recalled || got.Body != "" {
			t.Fatalf("recalled, its words gone: %+v", got)
		}
		if q := v.Messages[1].Reply; q == nil || !q.Recalled || q.Text != "" {
			t.Fatalf("the quote of a recalled message says so: %+v", q)
		}
	}
	v, err = a.RiderChat(ctx, admin, o.ID, 0)
	noErr(t, err)
	if got := v.Messages[0]; !got.Recalled || got.Body != "gate code 1234" {
		t.Fatalf("the platform still reads it: %+v", got)
	}
	// too late
	_, err = a.DB.Exec(ctx, `UPDATE rider_messages SET sent_at = now() - interval '16 minutes' WHERE id=$1`, ans.ID)
	noErr(t, err)
	wantCode(t, a.RiderChatRecall(ctx, r1, o.ID, ans.ID), "RECALL_LATE")

	// not read yet: recalled, it is no longer unread, and the list says so
	late, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "never mind"})
	noErr(t, err)
	unread := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT rider_unread FROM rider_threads WHERE order_id=$1`, o.ID).Scan(&n))
		return n
	}
	if unread() != 1 {
		t.Fatalf("unread before: %d", unread())
	}
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, late.ID))
	var last string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind FROM rider_threads WHERE order_id=$1`, o.ID).Scan(&last))
	if unread() != 0 || last != "recalled" {
		t.Fatalf("after: %d %q", unread(), last)
	}
}

// TestDealQuoteReactRecall: a second-hand conversation (jobs share the code):
// a quote, one reaction from each side, a recall within 15 minutes that the
// platform still reads (docs/IM_UX_DESIGN.md §6.7–§6.9).
func TestDealQuoteReactRecall(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	ann := m.seller(t)
	sofa := m.list(t, ann, "布艺沙发")
	bob, _ := customer(t)
	st, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)
	seller, buyer := app.DealParty{CustomerID: ann}, app.DealParty{CustomerID: bob}
	v, err := testApp.DealOf(ctx, buyer, st.ID, 0)
	noErr(t, err)
	first := v.Messages[0].ID
	ans, err := testApp.SendDeal(ctx, seller, st.ID, app.DealIn{Body: "在的，周末可以看", Reply: first})
	noErr(t, err)
	noErr(t, testApp.DealReact(ctx, buyer, st.ID, ans.ID, "👍"))
	noErr(t, testApp.DealReact(ctx, seller, st.ID, first, "🙏"))
	wantCode(t, testApp.DealReact(ctx, buyer, st.ID, ans.ID, "好"), "VALIDATION")
	wantCode(t, testApp.DealReact(ctx, app.DealParty{CustomerID: bob + 9999}, st.ID, ans.ID, "👍"), "DEAL_NOT_FOUND")
	v, err = testApp.DealOf(ctx, buyer, st.ID, 0)
	noErr(t, err)
	got := v.Messages[len(v.Messages)-1]
	if got.ID != ans.ID || got.Reply == nil || got.Reply.ID != first || got.Reply.Text != "还在吗？" || len(got.Reacts) != 1 || got.Reacts[0].Who != "customer" {
		t.Fatalf("quote and reaction: %+v", got)
	}

	// recall: one's own words, within 15 minutes
	wantCode(t, testApp.DealRecall(ctx, buyer, st.ID, ans.ID), "FORBIDDEN")
	noErr(t, testApp.DealRecall(ctx, seller, st.ID, ans.ID))
	wantCode(t, testApp.DealReact(ctx, buyer, st.ID, ans.ID, "❤️"), "NOT_FOUND")
	v, err = testApp.DealOf(ctx, buyer, st.ID, 0)
	noErr(t, err)
	got = v.Messages[len(v.Messages)-1]
	if !got.Recalled || got.Body != "" || got.Reacts != nil {
		t.Fatalf("the buyer sees it recalled: %+v", got)
	}
	var last string
	var unread int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT last_text, customer_unread FROM deal_threads WHERE id=$1`, st.ID).Scan(&last, &unread))
	if last != "[recalled]" || unread != 0 {
		t.Fatalf("the list's last line %q, unread %d", last, unread)
	}
	// the words stay for the platform
	var kept string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT body FROM deal_messages WHERE id=$1`, ans.ID).Scan(&kept))
	if kept != "在的，周末可以看" {
		t.Fatalf("kept: %q", kept)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE deal_messages SET sent_at = now() - interval '16 minutes' WHERE id=$1`, first)
	noErr(t, err)
	wantCode(t, testApp.DealRecall(ctx, buyer, st.ID, first), "RECALL_LATE")
}

// TestGroupReactRecall: in a group, reactions are counted, never named; a
// member takes back their message within 15 minutes and every page hears it
// (docs/IM_UX_DESIGN.md §6.8, §6.9).
func TestGroupReactRecall(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	hi := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "今天上新"})
	mine, err := say(ann, gid, "第一次来，奶茶很好喝")
	noErr(t, err)
	since := time.Now() // when bob's page read (the handler gives it as now)

	noErr(t, a.GroupReactTo(ctx, ann, gid, hi.Seq, "👍"))
	noErr(t, a.GroupReactTo(ctx, bob, gid, hi.Seq, "👍"))
	noErr(t, a.GroupReactTo(ctx, bob, gid, hi.Seq, "❤️")) // replaces bob's
	wantCode(t, a.GroupReactTo(ctx, bob, gid, hi.Seq, "好"), "VALIDATION")
	outsider, _ := customer(t)
	wantCode(t, a.GroupReactTo(ctx, outsider, gid, hi.Seq, "👍"), "NOT_MEMBER")
	changed, err := a.GroupChanged(ctx, bob, gid, mine.Seq, since, "zh")
	noErr(t, err)
	if len(changed) != 1 || changed[0].Seq != hi.Seq {
		t.Fatalf("what changed since: %+v", changed)
	}
	r := changed[0].Reacts
	if len(r) != 2 || r[0].Emoji != "👍" || r[0].N != 1 || r[0].Mine || r[1].Emoji != "❤️" || !r[1].Mine {
		t.Fatalf("counted, never named: %+v", r)
	}

	// recall: one's own only, within 15 minutes
	wantCode(t, a.GroupRecall(ctx, bob, gid, mine.Seq), "FORBIDDEN")
	wantCode(t, a.GroupRecall(ctx, ann, gid, hi.Seq), "FORBIDDEN")
	noErr(t, a.GroupRecall(ctx, ann, gid, mine.Seq))
	got := seesMsg(groupPage(t, bob, gid), mine.ID)
	if got == nil || got.Kind != "deleted" || !got.Recalled || got.DeletedBy != "self" || got.Body != "" {
		t.Fatalf("the others see it recalled: %+v", got)
	}
	n, err := a.GroupNews(ctx, bob, gid, mine.Seq, "zh")
	noErr(t, err)
	if !slices.Contains(n.Gone, mine.Seq) {
		t.Fatalf("a page with it takes it away: %+v", n.Gone)
	}
	wantCode(t, a.GroupReactTo(ctx, bob, gid, mine.Seq, "👍"), "NOT_FOUND")
	late, err := say(ann, gid, "再来一杯")
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '16 minutes' WHERE id=$1`, late.ID)
	noErr(t, err)
	wantCode(t, a.GroupRecall(ctx, ann, gid, late.Seq), "RECALL_LATE")
}
