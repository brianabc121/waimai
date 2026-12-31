package app_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Customer groups (docs/CUSTOMER_GROUP_DESIGN.md), first part: groups and
// their codes, joining and leaving, who may speak and how often, the
// store's desk, and the platform's queue and actions.

func groupDefaults() app.GroupRules {
	return app.GroupRules{MaxGroups: 5, MaxMembers: 500, PerCustomer: 50, JoinsPerDay: 10, JoinBurst: 60, HistoryDays: 3,
		SlowDefault: 30, CustomerDay: 50, LimitedDay: 10, ImagesHour: 10, RepeatMax: 2, StaffMinute: 20, NotifyGapMinutes: 30,
		OffersDay: 3, QuietFrom: 21, QuietTo: 9, MaxPolls: 3, BrakePct: 10, BrakeMin: 10, BrakeDays: 7}
}

// groupRules sets the platform's group numbers for a test and puts the
// defaults back after it.
func groupRules(t *testing.T, mod func(*app.GroupRules)) {
	t.Helper()
	admin := adminActor(t)
	r := groupDefaults()
	if mod != nil {
		mod(&r)
	}
	_, err := testApp.SaveGroupRules(context.Background(), admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveGroupRules(context.Background(), admin, groupDefaults())
		noErr(t, err)
	})
}

// newGroup makes a group of the store's main brand, without a slow mode
// unless asked; it answers the group and its codes.
func newGroup(t *testing.T, s *store, owner *app.User, in app.GroupIn) (id int64, brandCode, code string) {
	t.Helper()
	ctx := context.Background()
	if in.SlowSecs == nil {
		off := 0
		in.SlowSecs = &off
	}
	id, err := testApp.CreateGroup(ctx, s.branchID, owner, in)
	noErr(t, err)
	desk, err := testApp.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	for _, g := range desk.Groups {
		if g.ID == id {
			code, brandCode = g.Code, desk.BrandCodes[g.BrandID]
		}
	}
	if code == "" || brandCode == "" {
		t.Fatalf("codes of group %d: %+v", id, desk)
	}
	return id, brandCode, code
}

func joinGroup(t *testing.T, customerID int64, code string) int64 {
	t.Helper()
	out, err := testApp.JoinGroup(context.Background(), customerID, app.GroupJoinIn{Code: code, Source: "store"})
	noErr(t, err)
	return out.GroupID
}

func say(customerID, groupID int64, body string) (*app.GroupMsg, error) {
	return testApp.GroupSend(context.Background(), customerID, groupID, app.GroupSendIn{Kind: "text", Body: body})
}

func staffSay(t *testing.T, s *store, u *app.User, groupID int64, in app.GroupSendIn) *app.GroupMsg {
	t.Helper()
	if in.Kind == "" {
		in.Kind = "text"
	}
	m, err := testApp.GroupStaffSend(context.Background(), s.branchID, u, groupID, in)
	noErr(t, err)
	return m
}

// wantWhy is a refusal to speak, and why.
func wantWhy(t *testing.T, err error, why string) {
	t.Helper()
	if d := cantSpeak(err); d == nil || d["why"] != why {
		t.Fatalf("want GROUP_CANT_SPEAK %s, got %v %+v", why, err, d)
	}
}

// cantSpeak is the details of a refusal to speak.
func cantSpeak(err error) map[string]any {
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "GROUP_CANT_SPEAK" {
		return nil
	}
	d, _ := ae.Details.(map[string]any)
	return d
}

func groupPage(t *testing.T, customerID, groupID int64) *app.GroupView {
	t.Helper()
	v, err := testApp.GroupOf(context.Background(), customerID, groupID, 0, 0, "zh")
	noErr(t, err)
	return v
}

func seesMsg(v *app.GroupView, id int64) *app.GroupMsg {
	for i := range v.Messages {
		if v.Messages[i].ID == id {
			return &v.Messages[i]
		}
	}
	return nil
}

func groupStatus(t *testing.T, id int64) (status string, members int) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, members FROM chat_groups WHERE id=$1`, id).Scan(&status, &members))
	return status, members
}

func msgStatus(t *testing.T, id int64) string {
	t.Helper()
	var st string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status FROM chat_group_messages WHERE id=$1`, id).Scan(&st))
	return st
}

// A brand's code fills its default group, then makes the next while the
// store may have more; one group of a brand at a time; bans, removals,
// leaving, the day's joins, and the store closing a group (§7, §9).
func TestGroupJoining(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	two, ten := 2, 10
	noErr(t, a.SetGroupStoreLimits(ctx, admin, s.branchID, app.GroupStoreLimits{MaxGroups: &two, MaxMembers: &ten}))

	first, brand, code1 := newGroup(t, s, owner, app.GroupIn{})
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if len(desk.Groups) != 1 || !desk.Groups[0].IsDefault || desk.Groups[0].Name != "T粉丝福利群" || brand == code1 ||
		desk.Limits.MaxMembers != 10 || desk.Groups[0].Speak != "ordered" {
		t.Fatalf("the first group: %+v %+v", desk.Groups, desk.Limits)
	}
	entry, err := a.StoreGroupEntry(ctx, s.slug, 0, 0)
	noErr(t, err)
	if entry == nil || entry.Code != brand || entry.Members != 0 || entry.Mine != 0 {
		t.Fatalf("the store page's line: %+v", entry)
	}
	info, err := a.GroupJoinInfoOf(ctx, strings.ToUpper(brand), 0)
	noErr(t, err)
	if info.Group == nil || info.Group.ID != first || info.SignedIn || info.Full || info.Slug != s.slug {
		t.Fatalf("the code's page: %+v", info)
	}
	_, err = a.GroupJoinInfoOf(ctx, "nosuchcode1", 0)
	wantCode(t, err, "NOT_FOUND")

	// ten fill the first group, the eleventh opens the second
	var people []int64
	for range 10 {
		c, _ := customer(t)
		if g := joinGroup(t, c, brand); g != first {
			t.Fatalf("the default group first: %d", g)
		}
		people = append(people, c)
	}
	again, err := a.JoinGroup(ctx, people[0], app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if !again.Already || again.GroupID != first {
		t.Fatalf("joined already: %+v", again)
	}
	eleventh, _ := customer(t)
	second := joinGroup(t, eleventh, brand)
	if second == first {
		t.Fatal("a full group makes the next")
	}
	desk, err = a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if len(desk.Groups) != 2 || desk.Groups[1].Name != "T粉丝福利群 2群" || desk.Groups[0].Members != 10 || desk.Groups[1].Members != 1 {
		t.Fatalf("two groups: %+v", desk.Groups)
	}
	code2 := desk.Groups[1].Code
	var inSecond []int64
	for range 9 {
		c, _ := customer(t)
		if g := joinGroup(t, c, brand); g != second {
			t.Fatalf("the second group next: %d", g)
		}
		inSecond = append(inSecond, c)
	}
	late, _ := customer(t)
	_, err = a.JoinGroup(ctx, late, app.GroupJoinIn{Code: brand})
	wantCode(t, err, "GROUP_FULL")
	info, err = a.GroupJoinInfoOf(ctx, brand, late)
	noErr(t, err)
	if !info.Full || !info.SignedIn || info.Mine != nil {
		t.Fatalf("all full: %+v", info)
	}
	_, err = a.CreateGroup(ctx, s.branchID, owner, app.GroupIn{})
	wantCode(t, err, "GROUP_LIMIT")

	// one group of a brand: moving takes them out of the other
	noErr(t, a.LeaveGroup(ctx, eleventh, second))
	_, err = a.JoinGroup(ctx, people[0], app.GroupJoinIn{Code: code2})
	wantCode(t, err, "IN_OTHER_GROUP")
	moved, err := a.JoinGroup(ctx, people[0], app.GroupJoinIn{Code: code2, Move: true})
	noErr(t, err)
	if _, n := groupStatus(t, first); moved.GroupID != second || n != 9 {
		t.Fatalf("moved: %+v, the first has %d", moved, n)
	}
	if g := joinGroup(t, late, brand); g != first {
		t.Fatalf("the default group has room again: %d", g)
	}
	if entry, _ := a.StoreGroupEntry(ctx, s.slug, 0, people[0]); entry == nil || entry.Mine != second || entry.Members != 20 {
		t.Fatalf("the store page's line: %+v", entry)
	}
	mine, err := a.MyGroups(ctx, people[0])
	noErr(t, err)
	if len(mine) != 1 || mine[0].ID != second {
		t.Fatalf("one group: %+v", mine)
	}

	// banned: out of the brand's groups and kept out; let in again
	noErr(t, a.BanGroupMember(ctx, s.branchID, owner, first, people[1]))
	_, err = a.JoinGroup(ctx, people[1], app.GroupJoinIn{Code: code2})
	wantCode(t, err, "GROUP_BANNED")
	if k, _ := lastMessage(t, people[1]); k != "grp.banned" {
		t.Fatalf("told: %q", k)
	}
	bans, err := a.GroupBans(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if len(bans) != 1 || bans[0].CustomerID != people[1] || bans[0].By != "Owner" {
		t.Fatalf("bans: %+v", bans)
	}
	noErr(t, a.UnbanGroupMember(ctx, s.branchID, owner, 0, people[1]))
	joinGroup(t, people[1], brand)

	// removed: told, and may come back
	noErr(t, a.RemoveGroupMember(ctx, s.branchID, owner, first, people[2]))
	if k, _ := lastMessage(t, people[2]); k != "grp.removed" {
		t.Fatalf("told: %q", k)
	}
	if mine, _ := a.MyGroups(ctx, people[2]); len(mine) != 0 {
		t.Fatalf("out: %+v", mine)
	}
	joinGroup(t, people[2], code1)
	left, err := a.GroupMembers(ctx, s.branchID, owner, first, "", "left")
	noErr(t, err)
	if len(left) != 0 {
		// people[2] is back; people[0] moved; people[1] came back
		for _, m := range left {
			if m.CustomerID != people[0] {
				t.Fatalf("left: %+v", left)
			}
		}
	}
	members, err := a.GroupMembers(ctx, s.branchID, owner, first, "", "")
	noErr(t, err)
	if _, n := groupStatus(t, first); len(members) != n {
		t.Fatalf("members %d, counted %d", len(members), n)
	}
	log, err := a.GroupLogOf(ctx, s.branchID, owner, first)
	noErr(t, err)
	seen := map[string]bool{}
	for _, l := range log {
		seen[l.Action] = true
	}
	for _, want := range []string{"create", "join", "move", "ban", "unban", "remove"} {
		if !seen[want] {
			t.Fatalf("the log has no %s: %+v", want, seen)
		}
	}

	// the day's joins
	noErr(t, a.LeaveGroup(ctx, people[0], second))
	groupRules(t, func(r *app.GroupRules) { r.JoinsPerDay = 1 })
	busy, _ := customer(t)
	joinGroup(t, busy, code2)
	noErr(t, a.LeaveGroup(ctx, busy, second))
	_, err = a.JoinGroup(ctx, busy, app.GroupJoinIn{Code: code2})
	wantCode(t, err, "DAILY_LIMIT")

	// the store closes the second group: its members are out, the first stays the default
	noErr(t, a.DissolveGroup(ctx, s.branchID, owner, second))
	if st, n := groupStatus(t, second); st != "dissolved" || n != 0 {
		t.Fatalf("closed: %s %d", st, n)
	}
	v := groupPage(t, inSecond[0], second)
	if v.Me.Member || v.Me.LeftHow != "dissolved" || len(v.Messages) != 0 {
		t.Fatalf("a closed group's page: %+v", v.Me)
	}
	if mine, _ := a.MyGroups(ctx, inSecond[0]); len(mine) != 0 {
		t.Fatalf("out of a closed group: %+v", mine)
	}
	_, err = a.JoinGroup(ctx, inSecond[0], app.GroupJoinIn{Code: code2})
	wantCode(t, err, "GROUP_GONE")
	other := newStore(t, false)
	wantCode(t, a.DissolveGroup(ctx, other.branchID, userByLogin(t, other.ownerName), first), "NOT_FOUND")
}

// The group's QR card passed on by a member opens /g/<code>?from=share: who
// joins by it shows in the member list as come by a friend; a source the page
// made up is taken as the QR (2026-12-20).
func TestGroupJoinShared(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	id, _, code := newGroup(t, s, owner, app.GroupIn{})

	member, _ := customer(t)
	joinGroup(t, member, code)
	if v := groupPage(t, member, id); v.Code != code || v.JoinGift != nil {
		t.Fatalf("the member's card: code %q, gift %+v", v.Code, v.JoinGift)
	}
	// the brand's joining gift: on the member's card though they have had it
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 500, ValidDays: 7}))
	friend, _ := customer(t)
	stranger, _ := customer(t)
	for c, src := range map[int64]string{friend: "share", stranger: "friends-of-friends"} {
		out, err := a.JoinGroup(ctx, c, app.GroupJoinIn{Code: code, Source: src})
		noErr(t, err)
		if out.GroupID != id || out.Gift == nil {
			t.Fatalf("joined %d with %+v, want the group %d and the gift", out.GroupID, out.Gift, id)
		}
	}
	if v := groupPage(t, friend, id); v.Gift == nil || v.JoinGift == nil || v.JoinGift.Value != 500 || v.JoinGift.Kind != "store_free" {
		t.Fatalf("a friend's card after their gift: got %+v, offers %+v", v.Gift, v.JoinGift)
	}
	members, err := a.GroupMembers(ctx, s.branchID, owner, id, "", "")
	noErr(t, err)
	got := map[int64]string{}
	for _, m := range members {
		got[m.CustomerID] = m.Source
	}
	if got[member] != "store" || got[friend] != "share" || got[stranger] != "qr" {
		t.Fatalf("where they came from: %v", got)
	}
	var logged string
	noErr(t, a.DB.QueryRow(ctx, `SELECT source FROM chat_group_log WHERE group_id=$1 AND customer_id=$2 AND action='join'`, id, friend).Scan(&logged))
	if logged != "share" {
		t.Fatalf("the group's log says %q", logged)
	}
}

// Who may speak and how often (§6.2, §11.2, §12.1): those who ordered, the
// community's gate, contacts, the slow mode, quiet for all or one, the same
// words again; @ and answers count in the badge; a new member sees three
// days back; hiding someone; the store deletes.
func TestGroupSpeaking(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	notice := "本群每周三会员日"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Notice: &notice})
	ann := eater(t, s)
	bob, _ := customer(t)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)

	m1, err := say(ann, gid, "第一次来，奶茶很好喝")
	noErr(t, err)
	if m1.Who.Kind != "customer" || m1.Who.CustomerID != 0 || !m1.Mine || m1.Status != "published" {
		t.Fatalf("a customer's message: %+v", m1)
	}
	v := groupPage(t, bob, gid)
	if seesMsg(v, m1.ID) == nil || v.Me.CanSend || v.Me.Why != "need_order" || v.Notice == nil || v.Notice.Text != notice {
		t.Fatalf("bob reads: %+v", v.Me)
	}
	if seesMsg(v, m1.ID).Mine || seesMsg(v, m1.ID).Who.CustomerID != 0 {
		t.Fatal("other customers never see who it is")
	}
	_, err = say(bob, gid, "我也想说")
	wantWhy(t, err, "need_order")
	all := "all"
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Speak: &all}))
	_, err = say(bob, gid, "我也想说")
	wantCode(t, err, "COMMUNITY_GATE")
	_, err = a.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	bm, err := say(bob, gid, "我也想说")
	noErr(t, err)

	// stickers, on both sides; the lists say what it meant
	thanks := hippo(t, "谢谢")
	sm, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "sticker", Body: strconv.FormatInt(thanks, 10)})
	noErr(t, err)
	if sm.Sticker == nil || sm.Sticker.Name != "谢谢" || sm.Sticker.URL == "" {
		t.Fatalf("a sticker: %+v", sm.Sticker)
	}
	if mine, _ := a.MyGroups(ctx, bob); mine[0].LastKind != "sticker:static" || mine[0].LastText != "谢谢" {
		t.Fatalf("the list: %+v", mine[0])
	}
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "sticker", Body: "1099511627776"})
	wantCode(t, err, "STICKER_GONE")
	// a store's group takes no voice message (owngroups_voice.go): a member's, the store's
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "voice", Voice: "0123456789abcdef"})
	wantCode(t, err, "VALIDATION")
	_, err = a.GroupStaffSend(ctx, s.branchID, owner, gid, app.GroupSendIn{Kind: "voice", Voice: "0123456789abcdef"})
	wantCode(t, err, "VALIDATION")
	// nor a member's poll (owngroups_poll.go): its polls are the store's
	members := &app.OwnPollIn{Question: "吃啥", Options: []app.OwnPollOptIn{{Text: "面"}, {Text: "饭"}}}
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "poll", Poll: members})
	wantCode(t, err, "VALIDATION")
	_, err = a.GroupStaffSend(ctx, s.branchID, owner, gid, app.GroupSendIn{Kind: "poll", Poll: members})
	wantCode(t, err, "VALIDATION")
	// nor a group order (group_orders.go): those are of the customers' own groups
	together := &app.GOrderIn{Store: mainBrand(t, s.branchID), ServiceType: "pickup"}
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "gorder", GOrder: together})
	wantCode(t, err, "VALIDATION")
	_, err = a.GroupStaffSend(ctx, s.branchID, owner, gid, app.GroupSendIn{Kind: "gorder", GOrder: together})
	wantCode(t, err, "VALIDATION")
	staffSay(t, s, owner, gid, app.GroupSendIn{Kind: "sticker", Body: strconv.FormatInt(thanks, 10)})

	// what leads off the platform: not for customers; the store's phone is fine
	_, err = say(ann, gid, "加我 0917 555 1234")
	wantCode(t, err, "CONTACT_FOUND")
	st := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "门店电话 0917 123 4567，欢迎订座"})
	if st.Who.Kind != "staff" || !st.Who.Owner || st.Who.Name != "T · Owner" {
		t.Fatalf("the store signs: %+v", st.Who)
	}
	_, err = a.GroupStaffSend(ctx, s.branchID, owner, gid, app.GroupSendIn{Kind: "text", Body: "加微信 abc_12345 领券"})
	wantCode(t, err, "CONTACT_FOUND")

	// the slow mode
	thirty := 30
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{SlowSecs: &thirty}))
	_, err = say(ann, gid, "再说一句")
	wantCode(t, err, "TOO_SOON")
	if v := groupPage(t, ann, gid); v.Me.WaitSecs <= 0 || v.Me.SlowSecs != 30 {
		t.Fatalf("wait: %+v", v.Me)
	}
	off := 0
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{SlowSecs: &off}))

	// quiet: everyone, then one
	noErr(t, a.MuteAllGroup(ctx, s.branchID, owner, gid, 10))
	_, err = say(ann, gid, "再说一句")
	wantWhy(t, err, "all_muted")
	staffSay(t, s, owner, gid, app.GroupSendIn{Body: "全员禁言中，店员照常说话"})
	noErr(t, a.MuteAllGroup(ctx, s.branchID, owner, gid, 0))
	noErr(t, a.MuteGroupMember(ctx, s.branchID, owner, gid, ann, 10))
	_, err = say(ann, gid, "再说一句")
	wantWhy(t, err, "muted")
	if k, _ := lastMessage(t, ann); k != "grp.muted" {
		t.Fatalf("told: %q", k)
	}
	noErr(t, a.MuteGroupMember(ctx, s.branchID, owner, gid, ann, -1))
	_, err = say(ann, gid, "再说一句")
	if d := cantSpeak(err); d == nil || d["forever"] != true {
		t.Fatalf("for ever: %v", err)
	}
	if k, _ := lastMessage(t, ann); k != "grp.muted_forever" {
		t.Fatalf("told: %q", k)
	}
	wantCode(t, a.MuteGroupMember(ctx, s.branchID, owner, gid, ann, 7), "VALIDATION")
	noErr(t, a.MuteGroupMember(ctx, s.branchID, owner, gid, ann, 0))
	_, err = say(ann, gid, "再说一句")
	noErr(t, err)

	// the same words a third time in a day
	same := "好喝 " + word("重复")
	for i := range 3 {
		_, err = say(ann, gid, same)
		if i < 2 {
			noErr(t, err)
		}
	}
	wantCode(t, err, "REPEATED")

	// a new notice, @ and answers: red in the badge until read
	notice = "本周三会员日买一送一"
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Notice: &notice}))
	at := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "你的奶茶好了", Mentions: []int64{ann, 1}})
	if len(at.Mentions) != 1 {
		t.Fatalf("only members are @-ed: %+v", at.Mentions)
	}
	mine, err := a.MyGroups(ctx, ann)
	noErr(t, err)
	if len(mine) != 1 || mine[0].Alert != "at" || mine[0].Unread == 0 || !mine[0].NewNotice {
		t.Fatalf("ann's list: %+v", mine)
	}
	u, err := a.CustomerUnread(ctx, ann, nil)
	noErr(t, err)
	if u.Groups != 1 {
		t.Fatalf("badge: %+v", u)
	}
	v = groupPage(t, ann, gid)
	if x := seesMsg(v, at.ID); x == nil || !x.AtMe {
		t.Fatalf("@ me: %+v", x)
	}
	noErr(t, a.ReadGroup(ctx, ann, gid, at.Seq))
	if u, _ := a.CustomerUnread(ctx, ann, nil); u.Groups != 0 {
		t.Fatalf("read: %+v", u)
	}
	if mine, _ := a.MyGroups(ctx, ann); mine[0].Alert != "" || mine[0].NewNotice {
		t.Fatalf("read, the notice seen: %+v", mine[0])
	}
	staffSay(t, s, owner, gid, app.GroupSendIn{Body: "晚上十点关门", ReplyTo: bm.Seq})
	if mine, _ := a.MyGroups(ctx, bob); mine[0].Alert != "reply" {
		t.Fatalf("answered: %+v", mine[0])
	}

	// a new member sees three days back
	_, err = a.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '5 days' WHERE id=$1`, m1.ID)
	noErr(t, err)
	carol := eater(t, s)
	joinGroup(t, carol, code)
	v = groupPage(t, carol, gid)
	if seesMsg(v, m1.ID) != nil || seesMsg(v, st.ID) == nil || seesMsg(v, bm.ID) == nil || v.HistoryDays != 3 {
		t.Fatalf("carol reads %d messages", len(v.Messages))
	}

	// hiding someone: only carol knows
	noErr(t, a.HideInGroup(ctx, carol, gid, bm.Seq))
	v = groupPage(t, carol, gid)
	if seesMsg(v, bm.ID) != nil || len(v.Hidden) != 1 {
		t.Fatalf("hidden: %+v", v.Hidden)
	}
	wantCode(t, a.HideInGroup(ctx, carol, gid, st.Seq), "VALIDATION")
	noErr(t, a.UnhideInGroup(ctx, carol, gid, v.Hidden[0].Handle))
	if seesMsg(groupPage(t, carol, gid), bm.ID) == nil {
		t.Fatal("shown again")
	}

	// the store deletes: a line where it was, and the page hears of it
	noErr(t, a.StoreGroupDelete(ctx, s.branchID, owner, gid, bm.ID))
	if x := seesMsg(groupPage(t, ann, gid), bm.ID); x == nil || x.Kind != "deleted" || x.Body != "" || x.DeletedBy != "staff" {
		t.Fatalf("deleted: %+v", x)
	}
	nv, err := a.GroupOf(ctx, ann, gid, bm.Seq, 0, "zh")
	noErr(t, err)
	if !slices.Contains(nv.Gone, bm.Seq) {
		t.Fatalf("gone: %v", nv.Gone)
	}

	// the store's desk: unread from customers since its last answer, and reading them
	_, err = a.GroupSend(ctx, carol, gid, app.GroupSendIn{Kind: "text", Body: "请问有停车位吗", AtStore: true})
	noErr(t, err)
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if desk.Groups[0].Unread != 1 || desk.Groups[0].Ats != 1 {
		t.Fatalf("unread: %+v", desk.Groups[0])
	}
	ms, _, err := a.StoreGroupMessages(ctx, s.branchID, owner, gid, 0, 0, "zh")
	noErr(t, err)
	if len(ms) == 0 || ms[0].Who.Kind == "customer" && ms[0].Who.CustomerID == 0 {
		t.Fatalf("the store sees who wrote: %+v", ms)
	}
	noErr(t, a.StoreGroupRead(ctx, s.branchID, nil, gid, ms[len(ms)-1].Seq))
	if desk, _ := a.StoreGroups(ctx, s.branchID, owner); desk.Groups[0].Unread != 0 {
		t.Fatalf("read: %+v", desk.Groups[0])
	}
	_, err = a.GroupOf(ctx, carol+1_000_000_000, gid, 0, 0, "zh")
	wantCode(t, err, "NOT_MEMBER")

	inboxShaken(t, ann, app.InboxGroup)
}

// The platform's countries (§12.6): staff only, own numbers only, closed.
func TestGroupCountries(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	gid, brand, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	country := func(cc string) {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2 WHERE id=$1`, s.branchID, cc)
		noErr(t, err)
	}

	country("AU") // staff only (Q16)
	_, err := say(ann, gid, "你好")
	wantWhy(t, err, "country_staff")
	staffSay(t, s, owner, gid, app.GroupSendIn{Body: "本群只有店员发言"})
	country("VN") // the country's own numbers only
	_, err = say(ann, gid, "你好")
	wantWhy(t, err, "local_only")

	noErr(t, a.SetGroupCountry(ctx, admin, app.GroupCountry{CountryCode: "FJ", Mode: "closed"}))
	t.Cleanup(func() {
		noErr(t, a.SetGroupCountry(context.Background(), admin, app.GroupCountry{CountryCode: "FJ", Mode: "open"}))
	})
	country("FJ")
	_, err = say(ann, gid, "你好")
	wantWhy(t, err, "country_closed")
	_, err = a.GroupStaffSend(ctx, s.branchID, owner, gid, app.GroupSendIn{Kind: "text", Body: "还在吗"})
	wantCode(t, err, "GROUPS_CLOSED")
	bob, _ := customer(t)
	_, err = a.JoinGroup(ctx, bob, app.GroupJoinIn{Code: brand})
	wantCode(t, err, "GROUPS_CLOSED")
	_, err = a.CreateGroup(ctx, s.branchID, owner, app.GroupIn{})
	wantCode(t, err, "GROUPS_CLOSED")
	info, err := a.GroupJoinInfoOf(ctx, brand, bob)
	noErr(t, err)
	if !info.Closed {
		t.Fatalf("closed: %+v", info)
	}
	rows, err := a.GroupCountries(ctx)
	noErr(t, err)
	found := false
	for _, r := range rows {
		found = found || r.CountryCode == "FJ" && r.Mode == "closed" && r.Groups >= 1
	}
	if !found {
		t.Fatalf("the countries page: %+v", rows)
	}
	country("PH")
	_, err = say(ann, gid, "你好")
	noErr(t, err)
}

// Pictures, reports and the platform (§12): the model refuses a picture
// that breaks the rules and holds one it is unsure of; reports fold a
// message; the platform decides on messages and groups and acts on a group.
func TestGroupModeration(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)

	pic := func(mark string) app.Upload {
		return app.Upload{Data: append(slices.Clone(tinyJPEG), []byte(mark)...), By: app.UploadActor{Type: "customer", ID: ann}}
	}
	_, err := a.CustomerGroupImage(ctx, ann, gid, pic("stubviolation"))
	wantCode(t, err, "IMAGE_REFUSED")
	held, err := a.CustomerGroupImage(ctx, ann, gid, pic("stubsuspect"))
	noErr(t, err)
	if held.Review != "suspect" {
		t.Fatalf("unsure: %+v", held)
	}
	hm, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: held.Token})
	noErr(t, err)
	if hm.Status != "pending" || !strings.HasPrefix(hm.Image, "/api/v1/group-images/") {
		t.Fatalf("waits for the platform: %+v", hm)
	}
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: held.Token})
	wantCode(t, err, "VALIDATION") // a picture goes once
	if seesMsg(groupPage(t, bob, gid), hm.ID) != nil || seesMsg(groupPage(t, ann, gid), hm.ID) == nil {
		t.Fatal("the sender alone sees it")
	}
	f, err := a.GroupImageFile(ctx, held.Token)
	noErr(t, err)
	if len(f.Data) == 0 && f.URL == "" {
		t.Fatalf("the picture: %+v", f)
	}
	// its address opens it for the group only (docs/SECURITY_DESIGN.md SEC-7)
	for name, fv := range map[string]app.FileViewer{"the sender": {CustomerID: ann}, "a member": {CustomerID: bob},
		"the store": {Staff: owner}, "the platform": {Platform: true}} {
		if _, err := a.GroupImageFor(ctx, held.Token, fv, false); err != nil {
			t.Fatalf("%s opens the picture: %v", name, err)
		}
	}
	_, err = a.GroupImageFor(ctx, held.Token, app.FileViewer{CustomerID: eater(t, s)}, false)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GroupImageFor(ctx, held.Token, app.FileViewer{}, false)
	wantCode(t, err, "NOT_FOUND")
	caseOf := func(kind string, id int64) int64 {
		t.Helper()
		var cid int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind=$1 AND target_id=$2 AND status='open'`, kind, id).Scan(&cid))
		return cid
	}
	noErr(t, a.DecideCase(ctx, admin, caseOf("gmsg", hm.ID), app.DecideIn{Decision: "keep"}))
	if seesMsg(groupPage(t, bob, gid), hm.ID) == nil {
		t.Fatal("kept: everyone sees it")
	}
	ok, err := a.CustomerGroupImage(ctx, ann, gid, pic(""))
	noErr(t, err)
	om, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: ok.Token})
	noErr(t, err)
	if om.Status != "published" {
		t.Fatalf("a fine picture goes out: %+v", om)
	}

	// three reports fold a message; the platform takes it down
	bad, err := say(ann, gid, "这家老板人品不行")
	noErr(t, err)
	for _, r := range []int64{bob, eater(t, s), eater(t, s)} {
		if r != bob {
			joinGroup(t, r, code)
		}
		noErr(t, a.ReportInGroup(ctx, r, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "harass"}))
	}
	if st := msgStatus(t, bad.ID); st != "folded" {
		t.Fatalf("folded: %s", st)
	}
	if seesMsg(groupPage(t, bob, gid), bad.ID) != nil || seesMsg(groupPage(t, ann, gid), bad.ID) == nil {
		t.Fatal("folded: hidden from the others")
	}
	ms, _, err := a.StoreGroupMessages(ctx, s.branchID, owner, gid, 0, 0, "zh")
	noErr(t, err)
	found := false
	for _, m := range ms {
		found = found || m.ID == bad.ID && m.Status == "folded" && m.Reports == 3
	}
	if !found {
		t.Fatal("the store sees what was folded")
	}
	d, err := a.ModCaseDetail(ctx, caseOf("gmsg", bad.ID))
	noErr(t, err)
	if d.Content == nil || d.Content.GroupID != gid || len(d.Content.Around) == 0 {
		t.Fatalf("the case shows the messages around it: %+v", d.Content)
	}
	noErr(t, a.DecideCase(ctx, admin, caseOf("gmsg", bad.ID), app.DecideIn{Decision: "remove", Rule: 2}))
	if st := msgStatus(t, bad.ID); st != "removed" {
		t.Fatalf("removed: %s", st)
	}
	if k, _ := lastMessage(t, ann); k != "community.removed.gmsg" {
		t.Fatalf("told: %q", k)
	}
	if x := seesMsg(groupPage(t, bob, gid), bad.ID); x == nil || x.Kind != "deleted" || x.DeletedBy != "platform" {
		t.Fatalf("a line where it was: %+v", x)
	}

	// the store reports a customer's message in its own group
	spam, err := say(bob, gid, "便宜卖二手手机")
	noErr(t, err)
	noErr(t, a.StoreGroupReport(ctx, s.branchID, owner, gid, spam.ID, "spam", "卖别的东西"))
	// severe: taken down and the writer quiet for ever, in the groups too
	noErr(t, a.DecideCase(ctx, admin, caseOf("gmsg", spam.ID), app.DecideIn{Decision: "severe", Rule: 5}))
	_, err = say(bob, gid, "我错了")
	if d := cantSpeak(err); d == nil || d["why"] != "community_muted" || d["forever"] != true {
		t.Fatalf("muted for ever: %v %+v", err, d)
	}

	// the platform on a group: customers quiet, offers paused, closed and opened again
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "staff_only", Note: "整顿"}))
	_, err = say(ann, gid, "你好")
	wantWhy(t, err, "platform")
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "open_up"}))
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "pause", Days: 7, Note: "进群礼异常"}))
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if desk.Groups[0].OffersPaused == nil || desk.Groups[0].PausedNote != "进群礼异常" {
		t.Fatalf("paused: %+v", desk.Groups[0])
	}
	list, err := a.AdminGroups(ctx, app.AdminGroupFilter{Status: "paused"})
	noErr(t, err)
	if !slices.ContainsFunc(list, func(g app.AdminGroup) bool { return g.ID == gid }) {
		t.Fatal("in the platform's paused list")
	}
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "unpause"}))
	view, err := a.AdminGroupOf(ctx, gid, 0)
	noErr(t, err)
	if len(view.Messages) == 0 || len(view.Log) == 0 {
		t.Fatalf("the platform reads the group: %d messages, %d lines", len(view.Messages), len(view.Log))
	}

	// a report of the group: taking it down closes it; the platform opens it again
	noErr(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Reason: "scam"}))
	noErr(t, a.DecideCase(ctx, admin, caseOf("group", gid), app.DecideIn{Decision: "remove", Rule: 3}))
	if st, n := groupStatus(t, gid); st != "dissolved" || n != 0 {
		t.Fatalf("closed by the platform: %s %d", st, n)
	}
	if mine, _ := a.MyGroups(ctx, ann); len(mine) != 0 {
		t.Fatalf("out: %+v", mine)
	}
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "restore"}))
	if st, n := groupStatus(t, gid); st != "active" || n < 2 {
		t.Fatalf("open again with its members: %s %d", st, n)
	}
	if mine, _ := a.MyGroups(ctx, ann); len(mine) != 1 {
		t.Fatalf("back: %+v", mine)
	}
}

// TestGroupNews: what a member's page fetches on each hint (§17.6) brings the
// new messages and those taken away, and a state that changes only when the
// rest of the page did.
func TestGroupNews(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	first := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "今天上新"})
	v := groupPage(t, ann, gid)
	if v.State == "" {
		t.Fatal("the page has a state")
	}

	// a message, then another taken away: the state stays
	second := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "第二条"})
	noErr(t, a.StoreGroupDelete(ctx, s.branchID, owner, gid, first.ID))
	n, err := a.GroupNews(ctx, ann, gid, first.Seq, "zh")
	noErr(t, err)
	if len(n.Messages) != 1 || n.Messages[0].Seq != second.Seq || !slices.Contains(n.Gone, first.Seq) || n.State != v.State {
		t.Fatalf("news after the first: %+v (state was %s)", n, v.State)
	}
	// the member muted, the group's notice changed: the page reads it all again
	noErr(t, a.MuteGroupMember(ctx, s.branchID, owner, gid, ann, 10))
	n2, err := a.GroupNews(ctx, ann, gid, second.Seq, "zh")
	noErr(t, err)
	if len(n2.Messages) != 0 || n2.State == v.State {
		t.Fatalf("after a mute: %+v", n2)
	}
	notice := "周五满减"
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Notice: &notice}))
	n3, err := a.GroupNews(ctx, ann, gid, second.Seq, "zh")
	noErr(t, err)
	if n3.State == n2.State {
		t.Fatal("a new notice changes the state")
	}
	if full := groupPage(t, ann, gid); full.State != n3.State {
		t.Fatalf("the whole page has the same state: %s, %s", full.State, n3.State)
	}
	// not a member: nothing
	bob, _ := customer(t)
	_, err = a.GroupNews(ctx, bob, gid, 1, "zh")
	wantCode(t, err, "NOT_MEMBER")
}
