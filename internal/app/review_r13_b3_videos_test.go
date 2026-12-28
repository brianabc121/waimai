package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy): videos.

// onlyPerms is a store's person who may do these things and no other.
func onlyPerms(u *app.User, branchID int64, perms ...string) *app.User {
	out := *u
	out.Roles = slices.Clone(u.Roles)
	for i := range out.Roles {
		if out.Roles[i].BranchID == branchID {
			out.Roles[i].Role, out.Roles[i].Perms = "cashier", perms
		}
	}
	return &out
}

// B46…-8 (= B09…-2): the members of a closed group read it 30 days more, and
// play its videos too. B49-2: a browser signed in as a customer who is not in
// the store's group and as the store's staff plays them by the second.
func TestR13WhoPlaysAGroupsVideo(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	groupRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	v := groupVideo(t, memberTo("own", ann, gid), "clip.mov", "r13own")
	tok := videoToken(groupVideoMsg(t, groupPage(t, bob, gid), v).Video.Src)
	noErr(t, a.DissolveOwnGroup(ctx, ann, gid))
	if groupVideoMsg(t, groupPage(t, bob, gid), v) == nil {
		t.Fatal("a closed group is read for a while")
	}
	if !mayPlay(t, tok, app.FileViewer{CustomerID: bob}) || mayPlay(t, tok, app.FileViewer{CustomerID: cat}) {
		t.Fatal("who plays a closed group's video")
	}
	tamper(t, `UPDATE chat_groups SET dissolved_at = now() - interval '31 days' WHERE id=$1`, gid)
	if mayPlay(t, tok, app.FileViewer{CustomerID: bob}) {
		t.Fatal("bob plays it when the group is not read any more")
	}

	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	fan, _, code := newGroup(t, s, owner, app.GroupIn{})
	dan := eater(t, s)
	joinGroup(t, dan, code)
	v = groupVideo(t, memberTo("fan", dan, fan), "clip.mov", "r13fan")
	tok = videoToken(groupVideoMsg(t, groupPage(t, dan, fan), v).Video.Src)
	if !mayPlay(t, tok, app.FileViewer{CustomerID: cat, Staff: owner}) {
		t.Fatal("the store's boss, a customer too and not in the group, does not play it")
	}
	if mayPlay(t, tok, app.FileViewer{CustomerID: cat}) {
		t.Fatal("a customer not in the group plays it")
	}
	// and the platform, when someone reports it
	noErr(t, a.ReportInGroup(ctx, dan2(t, s, code), fan, app.GroupReportIn{Seq: groupVideoMsg(t, groupPage(t, dan, fan), v).Seq, Reason: "video"}))
	if !mayPlay(t, tok, app.FileViewer{CustomerID: cat, Platform: true}) {
		t.Fatal("the platform, signed in as a customer too, does not play what was reported")
	}
}

// dan2 is another member of a store's group.
func dan2(t *testing.T, s *store, code string) int64 {
	t.Helper()
	id := eater(t, s)
	joinGroup(t, id, code)
	return id
}

// B49-7: a video the model held was its sender's alone; deleted by them, or
// taken down after an appeal, it leaves no line in the group that says so.
// B49-12: one who may not speak in the group has no held video to appeal.
func TestR13HeldVideoLeavesNoLine(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	groupRules(t, nil)
	videoRules(t, func(r *app.VideoRules) { r.Chat.HourCount = 20 })
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	to := memberTo("fan", ann, gid)
	nobody := func(step string, id int64) {
		t.Helper()
		if m := seesMsg(groupPage(t, bob, gid), id); m != nil {
			t.Fatalf("%s: bob reads %+v", step, m)
		}
		desk, _, err := a.StoreGroupMessages(ctx, s.branchID, owner, gid, 0, 0, "")
		noErr(t, err)
		if i := slices.IndexFunc(desk, func(m app.GroupMsg) bool { return m.ID == id }); i >= 0 {
			t.Fatalf("%s: the store reads %+v", step, desk[i])
		}
	}

	deleted := groupVideo(t, to, "stubviolation.mov", "r13h1")
	m := groupVideoMsg(t, groupPage(t, ann, gid), deleted)
	nobody("held", m.ID)
	noErr(t, a.GroupRecall(ctx, ann, gid, m.Seq))
	nobody("deleted by its sender", m.ID)

	removed := groupVideo(t, to, "stubviolation-2.mov", "r13h2")
	m = groupVideoMsg(t, groupPage(t, ann, gid), removed)
	noErr(t, a.AppealGroupVideo(ctx, ann, gid, m.Seq, "再看看"))
	noErr(t, a.DecideCase(ctx, adminActor(t), openCaseOf(t, "gmsg", m.ID), app.DecideIn{Decision: "remove", Rule: 1}))
	nobody("taken down by the platform", m.ID)
	if mayPlay(t, videoToken(m.Video.Src), app.FileViewer{Staff: owner}) {
		t.Fatal("the store plays what never was out")
	}
	// one that was out and is taken down says so, as ever
	communityRules(t, nil)
	out := groupVideo(t, to, "clip.mov", "r13h3")
	m = groupVideoMsg(t, groupPage(t, bob, gid), out)
	noErr(t, a.GroupRecall(ctx, ann, gid, m.Seq))
	if x := seesMsg(groupPage(t, bob, gid), m.ID); x == nil || x.Kind != "deleted" {
		t.Fatalf("taken back: bob reads %+v", x)
	}

	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	in := chatVidIn(3, 1, "r13h4")
	in.Source.Name = "stubviolation-3.mov"
	v, err := a.BeginChatVideo(ctx, to, in)
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	noErr(t, a.MuteGroupMember(ctx, s.branchID, owner, gid, ann, 60))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v = theVideo(t, to.By, v.ID); v.State != "failed" || v.Error != "refused" || v.Chat.Why != "GROUP_CANT_SPEAK" {
		t.Fatalf("kept quiet meanwhile: %+v", v)
	}
	if n := countOf(t, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND client_id='r13h4'`, gid); n != 0 {
		t.Fatal("a held message of one who may not speak")
	}
}

// B49-3: the store's people who list homes play the videos of its homes'
// conversations, with no right to hire. B49-11: a video taken back, or taken
// down, is opened no more by the one it was sent to.
func TestR13WhoPlaysAConversationsVideo(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	h := newHomesCity(t)
	communityRules(t, nil)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	home, err := a.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	asker := h.lister(t)
	st, err := a.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "周末能看吗？"})
	noErr(t, err)
	tokenOf := func(v *app.VideoView) string {
		t.Helper()
		if v.Chat == nil || v.Chat.Message == "" {
			t.Fatalf("not sent: %+v", v)
		}
		var tok string
		noErr(t, a.DB.QueryRow(ctx, `SELECT data->>'token' FROM deal_messages WHERE id=$1::bigint`, v.Chat.Message).Scan(&tok))
		return tok
	}
	boss := userByLogin(t, h.s.ownerName)
	theirs := tokenOf(dealVideo(t, customerTo("listing", asker, st.ID), "r13d1"))
	for _, c := range []struct {
		perm string
		want bool
	}{{app.PermHouseWrite, true}, {app.PermHireManage, false}} {
		if got := mayPlay(t, theirs, app.FileViewer{Staff: onlyPerms(boss, bid, c.perm)}); got != c.want {
			t.Fatalf("with %s alone: plays it %v", c.perm, got)
		}
	}

	mk := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	seller := mk.seller(t)
	buyer, _ := customer(t)
	deal, err := a.StartListingDeal(ctx, buyer, mk.list(t, seller, "台灯").ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)
	both := func(step, tok string, sender, other bool) {
		t.Helper()
		if mayPlay(t, tok, app.FileViewer{CustomerID: buyer}) != sender || mayPlay(t, tok, app.FileViewer{CustomerID: seller}) != other {
			t.Fatalf("%s: the sender should play it %v, the other %v", step, sender, other)
		}
	}
	v := dealVideo(t, customerTo("listing", buyer, deal.ID), "r13d2")
	tok := tokenOf(v)
	both("sent", tok, true, true)
	noErr(t, a.DealRecall(ctx, app.DealParty{CustomerID: buyer}, deal.ID, num(t, v.Chat.Message)))
	both("taken back", tok, true, false)
	v = dealVideo(t, customerTo("listing", buyer, deal.ID), "r13d3")
	tok = tokenOf(v)
	tamper(t, `UPDATE deal_messages SET status='removed' WHERE id=$1`, num(t, v.Chat.Message))
	both("taken down", tok, true, false)
}

// num reads an id a page has as text.
func num(t *testing.T, s string) (n int64) {
	t.Helper()
	noErr(t, json.Unmarshal([]byte(s), &n))
	return n
}

// B49-10: a home is out before its videos are; a video the model kept, or
// did not look at yet, is played by its lister alone, not by whoever has its
// link. B49-19: a video a post was taken down for does not go into a home,
// nor one a home was taken down for into a post.
func TestR13VideosOfHomes(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	h := newHomesCity(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 0, 20 })
	houseRules(t, func(r *app.HouseRules) { r.NewHeld, r.LiveMax, r.NewbieLive = 0, 9, 9 })
	for range 2 {
		h.p.in(t, newStore(t, false), 0.01)
	}
	ann := h.lister(t)
	tamper(t, `UPDATE customers SET created_at = now() - interval '60 days' WHERE id=$1`, ann)
	plaza := plazaOf(t, h.s)
	film := func(name string) (int64, string) {
		t.Helper()
		id := peopleVideo(t, ann, plaza, name, true)
		noErr(t, a.RunJobs(ctx))
		var token string
		noErr(t, a.DB.QueryRow(ctx, `SELECT token FROM videos WHERE id=$1`, id).Scan(&token))
		return id, token
	}
	with := func(id int64) app.HouseIn {
		in := h.homeIn(t, ann)
		in.Videos = []app.HouseVideo{{ID: id, Name: "tour"}}
		return in
	}
	id, token := film("a.mov")
	home := h.listHome(t, ann, with(id))
	hid, status, _ := houseRow(t, home.Code)
	if status != "published" {
		t.Fatalf("the home is %s", status)
	}
	plays := func(step string, who int64, want bool) {
		t.Helper()
		_, err := a.VideoLocation(ctx, token, "", app.FileViewer{CustomerID: who})
		if want {
			noErr(t, err)
		} else if err == nil {
			t.Fatalf("%s: customer %d plays it", step, who)
		}
	}
	tamper(t, `UPDATE videos SET ai_verdict='pass', cleared_at=NULL WHERE id=$1`, id)
	plays("let out", 0, true)
	for _, verdict := range []string{"", "violation"} {
		tamper(t, `UPDATE videos SET ai_verdict=$2, cleared_at=NULL WHERE id=$1`, id, verdict)
		plays("the model says '"+verdict+"'", 0, false)
		plays("the model says '"+verdict+"', the lister", ann, true)
	}
	tamper(t, `UPDATE videos SET cleared_at=now() WHERE id=$1`, id)
	plays("the platform let it out", 0, true)

	// the home taken down: its video goes into no post
	tamper(t, `UPDATE house_listings SET status='removed' WHERE id=$1`, hid)
	_, err := peoplePost(t, ann, h.s, "换成动态再发", id)
	wantCode(t, err, "VIDEO_TAKEN_DOWN")
	// a post taken down: its video goes into no home
	id, _ = film("b.mov")
	p, err := peoplePost(t, ann, h.s, "我拍的", id)
	noErr(t, err)
	tamper(t, `UPDATE posts SET status='removed' WHERE id=$1`, p.ID)
	_, err = a.CreateHouse(ctx, ann, with(id), uniq("k"))
	wantCode(t, err, "VIDEO_TAKEN_DOWN")
}
