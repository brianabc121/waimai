package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A group's picks (精华, docs/PROFILE_MOMENTS_DESIGN.md §7.5, §9): the store
// keeps a message on the group's home, where newcomers see it too; its
// writer may say no once and for all; a message taken back or deleted takes
// its pick with it; a group keeps so many; a pick outlives the chat's
// keeping days. The store pins a post first; a dot tells a member of what
// came out since they last looked.
func TestGroupPick(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	groupRules(t, noQuiet)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob, cat, dan := eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	_, err := testApp.DB.Exec(ctx, `UPDATE chat_group_members SET joined_at = now() - interval '30 days' WHERE group_id=$1`, gid)
	noErr(t, err)
	sayOK := func(cid int64, body string) *app.GroupMsg {
		t.Helper()
		m, err := say(cid, gid, body)
		noErr(t, err)
		return m
	}
	a1, a2, b1 := sayOK(ann, "第一次来 "+word("a")), sayOK(ann, "好吃 "+word("a")), sayOK(bob, "排队吗 "+word("b"))
	s1 := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "周五新品 " + word("s")})
	// a picture of ann's, ten days ago
	up, err := testApp.CustomerGroupImage(ctx, ann, gid, app.Upload{Data: append(append([]byte{}, tinyJPEG...), []byte(word("p"))...),
		By: app.UploadActor{Type: "customer", ID: ann}})
	noErr(t, err)
	pic, err := testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: up.Token})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '10 days' WHERE id = ANY($1)`, []int64{a1.ID, pic.ID})
	noErr(t, err)

	pick := func(m *app.GroupMsg, on bool) error {
		return testApp.StorePick(ctx, s.branchID, owner, gid, m.ID, on)
	}
	noErr(t, pick(a1, true))
	noErr(t, pick(a1, true)) // twice: the same
	noErr(t, pick(pic, true))
	noErr(t, pick(s1, true))

	// its writer sees it is one, in the chat
	chat, err := testApp.GroupOf(ctx, ann, gid, 0, 0, "zh")
	noErr(t, err)
	picked := map[int64]bool{}
	for _, m := range chat.Messages {
		picked[m.Seq] = m.Picked
	}
	if !picked[a1.Seq] || picked[a2.Seq] || !picked[s1.Seq] {
		t.Fatalf("picked in the chat: %v", picked)
	}

	// a newcomer: not ann's old words in the chat, but on the home
	joinGroup(t, cat, code)
	chat, err = testApp.GroupOf(ctx, cat, gid, 0, 0, "zh")
	noErr(t, err)
	for _, m := range chat.Messages {
		if m.Seq == a1.Seq || m.Seq == pic.Seq {
			t.Fatal("ten days back is not in a newcomer's chat")
		}
	}
	if chat.HomeNew {
		t.Fatal("what came before one joined is no dot")
	}
	homeOf := func(cid int64) []app.HomeItem {
		t.Helper()
		mo, err := testApp.GroupMomentsOf(ctx, cid, gid, "posts", 0, "zh")
		noErr(t, err)
		return mo.Items
	}
	picksOf := func(items []app.HomeItem) (seqs []int64) {
		for _, it := range items {
			if it.Pick != nil {
				seqs = append(seqs, it.Pick.Msg.Seq)
			}
		}
		return
	}
	items := homeOf(cat)
	if got := picksOf(items); len(got) != 3 || got[0] != s1.Seq || got[1] != pic.Seq || got[2] != a1.Seq {
		t.Fatalf("the home's picks, newest first: %v", got)
	}
	if p := items[2].Pick; items[2].Kind != "pick" || p.By == "" || p.Msg.Body != a1.Body || p.Msg.Who.Kind != "customer" || !p.Msg.Picked || p.Msg.Who.CustomerID != 0 {
		t.Fatalf("a pick as a member sees it: %+v", items[2])
	}
	mo, err := testApp.GroupMomentsOf(ctx, cat, gid, "photos", 0, "zh")
	noErr(t, err)
	if len(mo.Photos) != 1 || mo.Photos[0].Seq != pic.Seq {
		t.Fatalf("a newcomer sees a picked picture: %+v", mo.Photos)
	}
	home, err := testApp.GroupHomeOf(ctx, cat, gid, "zh")
	noErr(t, err)
	if home.Counts.Picks != 3 {
		t.Fatalf("the home's picks: %+v", home.Counts)
	}
	info, err := testApp.GroupJoinInfoOf(ctx, code, dan)
	noErr(t, err)
	if info.Preview == nil || info.Preview.Picks != 3 {
		t.Fatalf("the join page tells how many: %+v", info.Preview)
	}

	// a post: the dot, until the home is opened; pinned, it comes first
	gp, err := groupPost(t, s, "群友先尝 "+word("g"), app.PostIn{}, gid)
	noErr(t, err)
	if chat, err = testApp.GroupOf(ctx, cat, gid, 0, 0, "zh"); err != nil || !chat.HomeNew {
		t.Fatalf("a dot for the post: %v %v", err, chat != nil && chat.HomeNew)
	}
	_, err = testApp.GroupHomeOf(ctx, cat, gid, "zh")
	noErr(t, err)
	if chat, err = testApp.GroupOf(ctx, cat, gid, 0, 0, "zh"); err != nil || chat.HomeNew {
		t.Fatal("seen: no dot")
	}
	if items = homeOf(cat); items[0].Post == nil || items[0].Post.ID != gp || items[0].Pinned {
		t.Fatalf("the newest first: %+v", items[0])
	}
	noErr(t, testApp.PinGroupPost(ctx, s.branchID, owner, gid, 0)) // nothing pinned: fine
	other := newStore(t, false)
	wantCode(t, testApp.PinGroupPost(ctx, s.branchID, owner, gid, storePost(t, other, "别家的 "+word("o"))), "POST_NOT_FOUND")
	older := storePost(t, s, "公开的 "+word("u"))
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '20 days' WHERE id=$1`, older)
	noErr(t, err)
	noErr(t, testApp.PinGroupPost(ctx, s.branchID, owner, gid, older))
	if items = homeOf(ann); items[0].Post == nil || items[0].Post.ID != older || !items[0].Pinned || items[0].Kind != "public" {
		t.Fatalf("the pinned one first: %+v", items[0])
	}

	// the store's desk: the same, with numbers
	desk, err := testApp.StoreGroupMoments(ctx, s.branchID, owner, gid, 0, "zh")
	noErr(t, err)
	if desk.Picks != 3 || desk.PicksMax != app.GroupPicksMax || desk.Pinned != older || len(desk.Items) != 5 || desk.Items[0].Post.Stats == nil {
		t.Fatalf("the desk's 动态: %+v", desk)
	}
	if p := desk.Items[2].Pick; p == nil || p.Msg.Seq != s1.Seq && p.Msg.Seq != pic.Seq {
		t.Fatalf("the desk's picks: %+v", desk.Items)
	}
	msgs, _, err := testApp.StoreGroupMessages(ctx, s.branchID, owner, gid, 0, 0, "zh")
	noErr(t, err)
	for _, m := range msgs {
		if m.Seq == s1.Seq && !m.Picked {
			t.Fatal("the desk sees which are picks")
		}
	}

	// the writer says no: off, and never again; another may not say it for them
	wantCode(t, testApp.RefusePick(ctx, bob, gid, a1.Seq), "FORBIDDEN")
	noErr(t, testApp.RefusePick(ctx, ann, gid, a1.Seq))
	noErr(t, testApp.RefusePick(ctx, ann, gid, a1.Seq))
	wantCode(t, testApp.RefusePick(ctx, ann, gid, a2.Seq), "NOT_FOUND")
	wantCode(t, pick(a1, true), "PICK_REFUSED")
	if got := picksOf(homeOf(cat)); len(got) != 2 {
		t.Fatalf("said no: off the home: %v", got)
	}
	// the store takes one off and puts it back
	noErr(t, pick(s1, false))
	if got := picksOf(homeOf(cat)); len(got) != 1 {
		t.Fatalf("off: %v", got)
	}
	noErr(t, pick(s1, true))

	// taken back, deleted: the pick goes with it; a line of a post, a deleted one may not be picked
	a3 := sayOK(ann, "拿回去 "+word("a"))
	noErr(t, pick(a3, true))
	noErr(t, pick(b1, true))
	noErr(t, testApp.GroupRecall(ctx, ann, gid, a3.Seq))
	noErr(t, testApp.StoreGroupDelete(ctx, s.branchID, owner, gid, b1.ID))
	if got := picksOf(homeOf(cat)); len(got) != 2 || got[0] != s1.Seq {
		t.Fatalf("taken back and deleted: off the home: %v", got)
	}
	wantCode(t, pick(b1, true), "CANT_PICK")
	var line int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND kind='post' LIMIT 1`, gid).Scan(&line))
	wantCode(t, testApp.StorePick(ctx, s.branchID, owner, gid, line, true), "CANT_PICK")

	// so many a group: full, until one is taken off
	app.GroupPicksMax = 2
	defer func() { app.GroupPicksMax = 200 }()
	wantCode(t, pick(a2, true), "GROUP_PICKS_FULL")
	noErr(t, pick(pic, false))
	noErr(t, pick(a2, true))
	app.GroupPicksMax = 200

	// the daily clean-up: a pick outlives the chat's days, until it is taken off
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '400 days' WHERE id = ANY($1)`, []int64{s1.ID, a2.ID, a1.ID})
	noErr(t, err)
	noErr(t, testApp.Cleanup(ctx))
	kept := func(id int64) bool {
		t.Helper()
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE id=$1`, id).Scan(&n))
		return n == 1
	}
	if !kept(s1.ID) || !kept(a2.ID) || kept(a1.ID) {
		t.Fatalf("kept: picks %v %v, said no %v", kept(s1.ID), kept(a2.ID), kept(a1.ID))
	}
	noErr(t, pick(a2, false))
	noErr(t, testApp.Cleanup(ctx))
	if kept(a2.ID) || !kept(s1.ID) {
		t.Fatal("taken off: its days as before")
	}

	// the group's log tells of it
	log, err := testApp.GroupLogOf(ctx, s.branchID, owner, gid)
	noErr(t, err)
	acts := map[string]int{}
	for _, l := range log {
		acts[l.Action]++
	}
	if acts["pick"] < 5 || acts["unpick"] < 2 || acts["pick_no"] != 1 || acts["pin"] < 2 {
		t.Fatalf("the log: %v", acts)
	}
}
