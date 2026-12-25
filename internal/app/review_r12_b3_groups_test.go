package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), batch 3: who reads,
// writes and comes into the groups customers make, a fans' group and a group
// order. Each test failed before its fix.

// B42-2: a new name puts nobody back into a group order they are out of: Bob
// added in the group, left it, and takes a name.
func TestReviewR12B3NickIsNoWayIn(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	cart := g.start(t)
	g.add(t, g.bob, cart, one(rice))
	noErr(t, a.LeaveGroup(ctx, g.bob, g.gid))
	_, err := a.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{one(rice), one(rice)}, "zh")
	wantCode(t, err, "NOT_MEMBER")
	_, _ = a.GroupOrderNick(ctx, g.bob, cart, "小鲍勃", "zh")
	_, err = a.GroupOrderMine(ctx, g.bob, cart, []app.QuoteLineInput{one(rice), one(rice)}, "zh")
	wantCode(t, err, "NOT_MEMBER")
}

// B42-3 (FX7): one with nothing in it can be put out too: who came by the
// link and added nothing, and who took theirs out again. Put out, they do
// not come back, and their seat is free.
func TestReviewR12B3PutOutWithNothingIn(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	v := g.storeStart(t, nil)
	cart, code := v.ID, v.Code
	dan, eve := old(t), old(t)
	for who, nick := range map[int64]string{dan: "阿丹", eve: "伊芙"} {
		_, err := a.GoJoin(ctx, who, code, nick, "zh")
		noErr(t, err)
	}
	g.add(t, dan, cart, one(rice))
	g.add(t, dan, cart)
	v = g.page(t, g.ann, cart)
	if len(v.Came) != 2 || len(v.People) != 1 {
		t.Fatalf("those with nothing in it, for Ann: %s", toJSON(t, v))
	}
	if x := g.page(t, dan, cart); len(x.Came) != 0 {
		t.Fatalf("Dan reads who else came: %s", toJSON(t, x.Came))
	}
	i := slices.IndexFunc(v.Came, func(x app.GOrderGuest) bool { return x.Name == "阿丹" })
	if i < 0 {
		t.Fatalf("Dan among them: %s", toJSON(t, v.Came))
	}
	id := v.Came[i].ID
	_, err := a.GroupOrderOut(ctx, dan, cart, 0, id, "zh")
	wantCode(t, err, "GORDER_STARTER")
	v, err = a.GroupOrderOut(ctx, g.ann, cart, 0, id, "zh")
	noErr(t, err)
	if len(v.Came) != 1 || v.Came[0].Name != "伊芙" {
		t.Fatalf("Dan is put out: %s", toJSON(t, v.Came))
	}
	_, err = a.GroupOrderMine(ctx, dan, cart, []app.QuoteLineInput{one(rice)}, "zh")
	wantCode(t, err, "GORDER_OUT")
	_, err = a.GoJoin(ctx, dan, code, "阿丹", "zh")
	wantCode(t, err, "GORDER_OUT")
	_, err = a.GroupOrderOut(ctx, g.ann, cart, 0, id, "zh")
	wantCode(t, err, "NOT_FOUND")
}

// B42-7 (HD8): of a treat, the others read what was ordered and no amount,
// ordered or not: neither of the order, of a line, nor of an option. What
// Bob put in himself he reads while he still may add, for the cap.
func TestReviewR12B3TreatShowsNoAmounts(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "奶茶", 9000)
	v := g.storeStart(t, func(in *app.GOrderIn) { in.Treat, in.Cap = true, 0 })
	cart := v.ID
	bob, cat := old(t), old(t)
	for who, nick := range map[int64]string{bob: "小鲍勃", cat: "小凯特"} {
		_, err := a.GoJoin(ctx, who, v.Code, nick, "zh")
		noErr(t, err)
	}
	g.add(t, g.ann, cart, one(rice))
	g.add(t, bob, cart, one(rice))
	g.add(t, cat, cart, one(tea))
	none := func(step string, v *app.GOrderView, mine bool) {
		t.Helper()
		if v.Subtotal != 0 || v.Order != nil && (v.Order.Total != 0 || v.Order.Whole != 0 || v.Order.Refunded != 0) {
			t.Fatalf("%s: Bob reads what it comes to: %s", step, toJSON(t, v))
		}
		for _, p := range v.People {
			sum := p.Subtotal
			for _, l := range p.Lines {
				sum += l.UnitPrice + l.LineTotal
			}
			switch {
			case p.Due != 0 || p.Spent != nil:
				t.Fatalf("%s: Bob reads what %s owes", step, p.Name)
			case p.Me && mine && sum == 0:
				t.Fatalf("%s: Bob does not read his own while adding", step)
			case !(p.Me && mine) && sum != 0:
				t.Fatalf("%s: Bob reads %s's amounts: %s", step, p.Name, toJSON(t, p))
			}
		}
	}
	none("open", g.page(t, bob, cart), true)
	if j := goLink(t, v.Code, 0); j.Order == nil {
		t.Fatal("the link reads it")
	} else {
		none("by the link", j.Order, false)
	}
	_, err := a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	o := g.order(t, cart)
	none("ordered", g.page(t, bob, cart), false)
	// Ann reads it all: 150.00 + 150.00 + 90.00 = 390.00
	if va := g.page(t, g.ann, cart); o.Totals.Total != 39000 || va.Order.Total != 39000 || va.People[0].Due != 39000 {
		t.Fatalf("as Ann reads it: %s", toJSON(t, va))
	}
}

// B42-10 (FX5): the name one has in a group is read in the group; who comes
// by the link, signed in or not, reads the name of the community.
func TestReviewR12B3GroupNameStaysInTheGroup(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	secret := "3栋1202 " + wordOf("n", 4)
	noErr(t, a.SetOwnNick(ctx, g.bob, g.gid, secret))
	cart := g.start(t)
	g.add(t, g.bob, cart, one(rice))
	if p := g.page(t, g.cat, cart).People; p[len(p)-1].Name != secret {
		t.Fatalf("in the group: %s", toJSON(t, p))
	}
	v, err := a.GroupOrderLink(ctx, g.ann, cart, true, "zh")
	noErr(t, err)
	eve := old(t)
	for _, who := range []int64{0, eve} {
		if j := goLink(t, v.Code, who); j.Order == nil || strings.Contains(toJSON(t, j), secret) {
			t.Fatalf("by the link, %d reads the group's name: %s", who, toJSON(t, j))
		}
	}
	ev, err := a.GoJoin(ctx, eve, v.Code, "伊芙", "zh")
	noErr(t, err)
	if strings.Contains(toJSON(t, ev), secret) {
		t.Fatal("come in by the link, Eve reads the group's name")
	}
}

// B42-15, B42-16: a line's note is held to the community's words as the
// order's is; a name of nothing one can see is no name, and a character that
// shows nothing hides no kept word.
func TestReviewR12B3NotesAndNames(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	bad := "坏词" + wordOf("k", 5)
	_, err := a.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: bad, Kind: "block", Rule: 1})
	noErr(t, err)
	v := g.storeStart(t, nil)
	line := one(rice)
	line.Note = "少放辣，" + bad
	if _, err = a.GroupOrderMine(ctx, g.ann, v.ID, []app.QuoteLineInput{line}, "zh"); err == nil {
		t.Fatal("a word kept out goes in a line's note")
	}
	line.Note = "少放辣"
	g.add(t, g.ann, v.ID, line)
	dan := old(t)
	for _, nick := range []string{"\u200b\u200b", "\u200b丹\u200d", "\u2060\u2060\ufeff", "平\u200b台客服", "\u202e官\u200b方"} {
		_, err := a.GoJoin(ctx, dan, v.Code, nick, "zh")
		if err == nil {
			t.Fatalf("%q is taken for a name", nick)
		}
	}
	dv, err := a.GoJoin(ctx, dan, v.Code, "阿\u200b丹", "zh")
	noErr(t, err)
	if dv.MyNick != "阿丹" {
		t.Fatalf("what does not show is left out: %q", dv.MyNick)
	}
}

// B48-1, B48-4: who asked to come in waits while the group takes nobody in,
// or its country is closed; one taken out for good is not let in by what
// they asked before, and one who came in another way waits no more.
func TestReviewR12B3AskedWhileStopped(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	admin := adminActor(t)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	yes, no := true, false
	ownPatch(t, ann, gid, app.OwnGroupPatch{JoinApproval: &yes})
	code := ownLink(t, ann, gid)
	for _, who := range []int64{bob, dan} {
		out, err := a.JoinOwnGroup(ctx, who, app.OwnJoinIn{Code: code})
		noErr(t, err)
		if !out.Pending {
			t.Fatalf("asked: %+v", out)
		}
	}
	ask := func(who int64) int64 {
		t.Helper()
		list, err := a.OwnGroupRequests(ctx, ann, gid)
		noErr(t, err)
		h := handleOf(t, who)
		for _, r := range list {
			if r.Who.Handle == h {
				return r.ID
			}
		}
		return 0
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "joins_off", Note: "核实中"}))
	wantCode(t, a.DecideOwnRequest(ctx, ann, gid, ask(bob), true), "GROUP_NO_JOIN")
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "joins_on"}))
	noErr(t, a.SetOwnGroupCountry(ctx, admin, "PH", "closed"))
	t.Cleanup(func() { noErr(t, testApp.SetOwnGroupCountry(context.Background(), admin, "PH", "open")) })
	if err := a.DecideOwnRequest(ctx, ann, gid, ask(bob), true); err == nil || inGroup(t, gid, bob) {
		t.Fatal("let in while its country is closed")
	}
	noErr(t, a.SetOwnGroupCountry(ctx, admin, "PH", "open"))
	noErr(t, a.DecideOwnRequest(ctx, ann, gid, ask(bob), true))

	// taken out for good since he asked
	_, err := a.DB.Exec(ctx, `INSERT INTO own_group_bans (group_id, customer_id) VALUES ($1, $2)`, gid, dan)
	noErr(t, err)
	wantCode(t, a.DecideOwnRequest(ctx, ann, gid, ask(dan), true), "THEY_BANNED")
	if inGroup(t, gid, dan) {
		t.Fatal("taken out for good, and in again")
	}

	// Cat asked (the brake on coming into many made her), then came in by the
	// link: she waits no more, and what she asked lets nobody in later
	ownPatch(t, ann, gid, app.OwnGroupPatch{JoinApproval: &no})
	var asked int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO group_join_requests (group_id, customer_id, status) VALUES ($1, $2, 'pending')
		ON CONFLICT DO NOTHING RETURNING id`, gid, cat).Scan(&asked))
	comeIn(t, gid, ann, cat)
	if ask(cat) != 0 {
		t.Fatal("in the group and still asking")
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "remove_member", Handle: handleOf(t, cat), Note: "发诈骗信息"}))
	if err := a.DecideOwnRequest(ctx, ann, gid, asked, true); err == nil || inGroup(t, gid, cat) {
		t.Fatal("the platform took her out for good, and an old request lets her in")
	}
}

// B48-3: a picture the model could not read is not a group's own picture.
func TestReviewR12B3AvatarNotRead(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	ownRules(t, nil)
	ann := old(t)
	gid := ownGroup(t, ann)
	pic := func(mark string) app.Upload {
		return app.Upload{Data: append(slices.Clone(tinyJPEG), []byte(mark)...), By: app.UploadActor{Type: "customer", ID: ann}}
	}
	_, err := a.SetOwnAvatar(ctx, ann, gid, pic("stuberror"))
	wantCode(t, err, "IMAGE_UNREAD")
	_, err = a.SetOwnAvatar(ctx, ann, gid, pic("ok"))
	noErr(t, err)
	// in the group itself a picture goes out all the same (ZQ21)
	img, err := a.CustomerGroupImage(ctx, ann, gid, pic("stuberror"))
	noErr(t, err)
	if img.Review != "pass" {
		t.Fatalf("a picture of a message: %+v", img)
	}
}

// B48-5 (ZQ13): what was said before one came in is not theirs to quote.
func TestReviewR12B3QuoteFromBefore(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	before, err := say(ann, gid, "只跟你们说："+word("mi"))
	noErr(t, err)
	comeIn(t, gid, ann, bob)
	after, err := say(ann, gid, "欢迎新朋友")
	noErr(t, err)
	_, err = a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "text", Body: "?", ReplyTo: before.Seq})
	wantCode(t, err, "VALIDATION")
	m, err := a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "text", Body: "你好", ReplyTo: after.Seq})
	noErr(t, err)
	if m.Reply == nil || !strings.Contains(m.Reply.Text, "欢迎") {
		t.Fatalf("what he does see: %+v", m.Reply)
	}
	m, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "补一句", ReplyTo: before.Seq})
	noErr(t, err)
	if m.Reply == nil {
		t.Fatal("Ann quotes her own")
	}
}

// B48-6 (ZQ10): a link run out, or used up, stays so when its owner lets
// links last longer or let more in.
func TestReviewR12B3LinkRunOutStaysOut(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	seven, thirty := 7, 30
	ownPatch(t, ann, gid, app.OwnGroupPatch{LinkDays: &seven})
	gone := ownLink(t, bob, gid)
	_, err := a.DB.Exec(ctx, `UPDATE group_links SET created_at = now() - interval '60 days', expires_at = now() - interval '53 days' WHERE code=$1`, gone)
	noErr(t, err)
	live := ownLink(t, ann, gid)
	ownPatch(t, ann, gid, app.OwnGroupPatch{LinkDays: &thirty})
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: gone})
	if err == nil || inGroup(t, gid, cat) {
		t.Fatal("two months gone, the link lets a stranger in again")
	}
	out, err := a.JoinOwnGroup(ctx, dan, app.OwnJoinIn{Code: live})
	noErr(t, err)
	if out.GroupID != gid {
		t.Fatalf("one still good: %+v", out)
	}
}

// B48-7, B09…-2: a message taken back, or taken down, is on no list of
// groups any more, whatever grey line came after it; given back it is.
func TestReviewR12B3LastWordsGone(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	preview := func() string {
		t.Helper()
		return mineIn(t, bob, gid).LastText
	}
	secret := "私密的话" + word("si")
	m, err := say(ann, gid, secret)
	noErr(t, err)
	comeIn(t, gid, ann, cat) // a grey line
	if !strings.Contains(preview(), secret) {
		t.Fatalf("the last thing said: %q", preview())
	}
	noErr(t, a.GroupRecall(ctx, ann, gid, m.Seq))
	if strings.Contains(preview(), secret) {
		t.Fatalf("taken back, still on the list: %q", preview())
	}
	rude := "骂人的话" + word("ma")
	m, err = say(cat, gid, rude)
	noErr(t, err)
	comeIn(t, gid, ann, dan)
	noErr(t, a.DeleteOwnMsg(ctx, ann, gid, m.Seq))
	if strings.Contains(preview(), rude) {
		t.Fatalf("deleted, still on the list: %q", preview())
	}
}

// B48-15: who one hides calls them no more: neither @, nor a reply, nor @all.
func TestReviewR12B3HiddenCallsNobody(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, bob)
	comeIn(t, gid, bob, ann, cat)
	mine, err := say(ann, gid, "大家好")
	noErr(t, err)
	hers, err := say(cat, gid, "你好")
	noErr(t, err)
	first, err := say(bob, gid, "第一句")
	noErr(t, err)
	noErr(t, a.HideInGroup(ctx, ann, gid, first.Seq))
	for _, in := range []app.GroupSendIn{
		{Kind: "text", Body: "@你", At: []string{handleOf(t, ann), handleOf(t, cat)}},
		{Kind: "text", Body: "回你", ReplyTo: mine.Seq},
		{Kind: "text", Body: "@所有人", AtAll: true},
	} {
		_, err := a.GroupSend(ctx, bob, gid, in)
		noErr(t, err)
		if mg := mineIn(t, ann, gid); mg.Alert != "" {
			t.Fatalf("%s: hidden, he still calls Ann: %q", in.Body, mg.Alert)
		}
	}
	if mg := mineIn(t, cat, gid); mg.Alert == "" {
		t.Fatal("Cat did not hide him")
	}
	_ = hers
}

// F21-13 (ZQ6): a group renamed like a store is asked about as one made so.
func TestReviewR12B3RenamedLikeAStore(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	s := newStore(t, false)
	shop := "老王烧腊" + wordOf("w", 5)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET name=$2 WHERE id=$1`, s.branchID, shop)
	noErr(t, err)
	ann := old(t)
	gid := ownGroup(t, ann)
	name := shop + "粉丝群"
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{Name: &name}), "LIKE_BRAND")
	noErr(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{Name: &name, Anyway: true}))
	// the same name saved again with something else is not asked about
	intro := "只是老顾客"
	noErr(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{Name: &name, Intro: &intro}))
}

// B38…-2: in two of the groups a post went to, and muted in one of them, no
// words under it, whichever of the two the database reads first.
func TestReviewR12B3MutedInOneOfThePostsGroups(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	groupRules(t, noQuiet)
	s := c.s
	owner := userByLogin(t, s.ownerName)
	fans, _, code := newGroup(t, s, owner, app.GroupIn{})
	on := true
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	mg := groupOfMeetup(t, m.ID)
	ann, bob := eater(t, s), eater(t, s)
	for _, who := range []int64{ann, bob} {
		joinGroup(t, who, code)
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		if !inGroup(t, mg, who) {
			t.Fatal("in the meetup's group")
		}
	}
	post, err := groupPost(t, s, "两个群都看得到 "+word("two"), app.PostIn{}, fans, mg)
	noErr(t, err)
	// one is muted in the fans' group, the other in the meetup's
	for who, in := range map[int64]int64{ann: fans, bob: mg} {
		_, err := testApp.DB.Exec(ctx, `UPDATE chat_group_members SET muted_until = now() + interval '1 day' WHERE group_id=$1 AND customer_id=$2`, in, who)
		noErr(t, err)
		if _, err := testApp.AddComment(ctx, who, post, app.CommentIn{Body: "好的"}); err == nil {
			t.Fatalf("muted in group %d, words under its post", in)
		}
	}
}

// B38…-3 (HZ12): a store's meetup for those with its link, or for a group,
// is on none of its brand's pages for everybody.
func TestReviewR12B3LinkMeetupOffTheStoresPages(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	words := map[string]string{}
	for _, aud := range []string{"public", "link"} {
		words[aud] = "品鉴会 " + word(aud[:2])
		_, err := c.storeStart(t, func(in *app.MeetupIn) { in.Audience, in.ToFeed, in.Words = aud, false, words[aud] })
		noErr(t, err)
	}
	brand := brandOf(t, s.branchID)
	card, err := testApp.StoreCardOf(ctx, s.slug, brand, app.PostViewer{}, nil)
	noErr(t, err)
	feed, err := testApp.StoreFeed(ctx, s.slug, brand, app.PostViewer{}, 0)
	noErr(t, err)
	for what, v := range map[string]any{"its card": card, "its feed": feed} {
		j := toJSON(t, v)
		if strings.Contains(j, words["link"]) || !strings.Contains(j, words["public"]) {
			t.Fatalf("%s: %s", what, j)
		}
	}
	if card.Posts != 1 {
		t.Fatalf("%d counted", card.Posts)
	}
}
