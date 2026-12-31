package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Groups customers make themselves (docs/USER_GROUP_DESIGN.md), first part:
// making one, links and coming in, the owner's and admins' keeping, what is
// said, and the border with the stores' groups.

func ownDefaults() app.OwnRules {
	return app.OwnRules{MaxMembers: 200, NewbieDays: 7, NewbieGroups: 1, NewbieMembers: 20, MaxOwned: 10, MaxIn: 50, JoinsPerDay: 10,
		Admins: 5, AtAllDay: 3, PerMinute: 10, ImagesHour: 20, RequestHours: 48, RejectDays: 7, HideFrom: 50, NotifyAllMax: 50,
		LinkNewHour: 10, JoinsHour: 5, FloodGroups: 3, FoldReports: 3, StopReports: 5, StopPct: 10, BlockAfter: 2, BlockDays: 30,
		DMFirst: 3, DMNewDay: 5}
}

// ownRules sets the platform's numbers of own groups for a test and puts
// the defaults back after it. Joining is not counted by the day or the hour
// unless the test asks: the customers of one test come into many groups.
func ownRules(t *testing.T, mod func(*app.OwnRules)) {
	t.Helper()
	admin := adminActor(t)
	r := ownDefaults()
	r.JoinsPerDay, r.PerMinute, r.JoinsHour = 100, 120, 100
	if mod != nil {
		mod(&r)
	}
	_, err := testApp.SaveOwnGroupRules(context.Background(), admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveOwnGroupRules(context.Background(), admin, ownDefaults())
		noErr(t, err)
	})
}

// pal is a customer who took the community's rules and never ordered: a
// new account. old is one whose account is a month old.
func pal(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	return id
}

func old(t *testing.T) int64 {
	t.Helper()
	id := pal(t)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id)
	noErr(t, err)
	return id
}

// ownGroup makes a group of the customer's; its name reads like no store's.
func ownGroup(t *testing.T, owner int64) int64 {
	t.Helper()
	id, err := testApp.CreateOwnGroup(context.Background(), owner, app.OwnGroupIn{Name: word("qun"), NotesOK: true, Anyway: true})
	noErr(t, err)
	return id
}

func ownLink(t *testing.T, who, gid int64) string {
	t.Helper()
	l, err := testApp.OwnGroupLink(context.Background(), who, gid)
	noErr(t, err)
	if len(l.Code) != 12 {
		t.Fatalf("a link's code: %+v", l)
	}
	return l.Code
}

// comeIn joins the group by a link of the inviter's.
func comeIn(t *testing.T, gid, inviter int64, who ...int64) {
	t.Helper()
	code := ownLink(t, inviter, gid)
	for _, c := range who {
		out, err := testApp.JoinOwnGroup(context.Background(), c, app.OwnJoinIn{Code: code})
		noErr(t, err)
		if out.GroupID != gid || out.Pending || out.Already {
			t.Fatalf("coming in: %+v", out)
		}
	}
}

func ownPatch(t *testing.T, who, gid int64, p app.OwnGroupPatch) {
	t.Helper()
	noErr(t, testApp.UpdateOwnGroup(context.Background(), who, gid, p))
}

// sysOf are the grey lines of a page, as "type:by>who".
func sysOf(v *app.GroupView) []string {
	var out []string
	for _, m := range v.Messages {
		if m.Kind == "sys" && m.Sys != nil {
			out = append(out, m.Sys.Type+":"+m.Sys.By+">"+m.Sys.Who)
		}
	}
	return out
}

func mineIn(t *testing.T, customerID, gid int64) *app.MyGroup {
	t.Helper()
	list, err := testApp.MyGroups(context.Background(), customerID)
	noErr(t, err)
	for i := range list {
		if list[i].ID == gid {
			return &list[i]
		}
	}
	return nil
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	noErr(t, err)
	return string(b)
}

// Making a group (ZQ1–ZQ7): who may, how many, what a new account gets,
// the owner's notes, and names that are not theirs to take.
func TestOwnGroupCreate(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.MaxOwned = 2 })

	// someone who never took the community's rules
	raw, _ := customer(t)
	q, err := a.OwnGroupQuota(ctx, raw, "")
	noErr(t, err)
	if q.Why != "gate" || len(q.Gate) != 2 {
		t.Fatalf("before the rules: %+v", q)
	}
	_, err = a.CreateOwnGroup(ctx, raw, app.OwnGroupIn{Name: word("qun"), NotesOK: true, Anyway: true})
	wantCode(t, err, "COMMUNITY_GATE")

	// a new account: one group, twenty people
	ann := pal(t)
	q, err = a.OwnGroupQuota(ctx, ann, "")
	noErr(t, err)
	if q.Why != "" || !q.Newbie || q.Max != 1 || q.MaxMembers != 20 || !q.NeedNotes || q.Owned != 0 {
		t.Fatalf("a new account: %+v", q)
	}
	name := word("qun")
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: name, Anyway: true})
	wantCode(t, err, "OWNER_NOTES")
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: "", NotesOK: true})
	wantCode(t, err, "VALIDATION")
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: strings.Repeat("长", 31), NotesOK: true, Anyway: true})
	wantCode(t, err, "VALIDATION")
	for _, n := range []string{"官方福利群", "河马客服", "Official deals"} {
		_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: n, NotesOK: true, Anyway: true})
		wantCode(t, err, "NAME_RESERVED")
	}
	gid, err := a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: name, Intro: "加我微信 abc12345，电话 09171234567，https://example.com", NotesOK: true, Anyway: true})
	noErr(t, err)
	q, err = a.OwnGroupQuota(ctx, ann, "")
	noErr(t, err)
	if q.Why != "limit" || q.NeedNotes || q.Owned != 1 {
		t.Fatalf("after the first: %+v", q)
	}
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: word("qun"), Anyway: true})
	wantCode(t, err, "OWN_GROUP_LIMIT")

	// the page of its owner
	v, err := a.GroupOf(ctx, ann, gid, 0, 0, "zh")
	noErr(t, err)
	if v.Group.Kind != "own" || v.Group.Name != name || v.Group.Members != 1 || len(v.Group.Faces) != 1 || v.Group.BrandID != 0 ||
		!v.Me.Member || !v.Me.CanSend || v.Own == nil || v.Own.Role != "owner" || v.Own.MaxMembers != 20 || !v.Own.CanInvite ||
		v.Own.Owner.Handle != handleOf(t, ann) || v.Own.NotifyDefault != "all" {
		t.Fatalf("the owner's page: %+v own %+v", v, v.Own)
	}
	if got := sysOf(v); len(got) != 1 || !strings.HasPrefix(got[0], "create:>") || len(v.Messages) != 1 {
		t.Fatalf("the first line: %v", got)
	}
	mg := mineIn(t, ann, gid)
	if mg == nil || mg.Kind != "own" || mg.Unread != 0 || mg.LastText != "" || !mg.Notify {
		t.Fatalf("on the owner's list: %+v", mg)
	}
	// a stranger learns nothing of it by its number
	bob := old(t)
	_, err = a.GroupOf(ctx, bob, gid, 0, 0, "zh")
	wantCode(t, err, "NOT_MEMBER")
	if mineIn(t, bob, gid) != nil {
		t.Fatal("on a stranger's list")
	}

	// an account of a month: as many groups as the platform says
	q, err = a.OwnGroupQuota(ctx, bob, "")
	noErr(t, err)
	if q.Newbie || q.Max != 2 || q.MaxMembers != 200 {
		t.Fatalf("an old account: %+v", q)
	}
	ownGroup(t, bob)
	b2 := ownGroup(t, bob)
	_, err = a.CreateOwnGroup(ctx, bob, app.OwnGroupIn{Name: word("qun"), Anyway: true})
	wantCode(t, err, "OWN_GROUP_LIMIT")
	// one closed makes room for another
	noErr(t, a.DissolveOwnGroup(ctx, bob, b2))
	ownGroup(t, bob)

	// one who ordered is no new account, however young
	s := newStore(t, false)
	eve := eater(t, s)
	q, err = a.OwnGroupQuota(ctx, eve, "")
	noErr(t, err)
	if q.Newbie || q.Max != 2 {
		t.Fatalf("one who ordered: %+v", q)
	}

	// a name that reads like a store's is asked about once (ZQ6)
	shop := word("shop")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET name=$2 WHERE id=$1`, s.branchID, shop)
	noErr(t, err)
	_, err = a.CreateOwnGroup(ctx, eve, app.OwnGroupIn{Name: strings.ToUpper(shop) + " fans", NotesOK: true})
	wantCode(t, err, "LIKE_BRAND")
	_, err = a.CreateOwnGroup(ctx, eve, app.OwnGroupIn{Name: shop + " fans", NotesOK: true, Anyway: true})
	noErr(t, err)

	// words that never go out are in no group's name
	bad := word("zang")
	_, err = a.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: bad, Kind: "block", Rule: 1})
	noErr(t, err)
	_, err = a.CreateOwnGroup(ctx, eve, app.OwnGroupIn{Name: "群 " + bad, Anyway: true})
	wantCode(t, err, "WORDS_BLOCKED")

	// the platform's switch of a country (ZQ28)
	admin := adminActor(t)
	noErr(t, a.SetOwnGroupCountry(ctx, admin, "PH", "join_only"))
	t.Cleanup(func() { noErr(t, a.SetOwnGroupCountry(context.Background(), admin, "PH", "open")) })
	q, err = a.OwnGroupQuota(ctx, eve, "")
	noErr(t, err)
	if q.Why != "closed" {
		t.Fatalf("no new groups here: %+v", q)
	}
	_, err = a.CreateOwnGroup(ctx, eve, app.OwnGroupIn{Name: word("qun"), Anyway: true})
	wantCode(t, err, "GROUPS_CLOSED")
	// those there are go on
	_, err = say(ann, gid, "还能说话")
	noErr(t, err)
	noErr(t, a.SetOwnGroupCountry(ctx, admin, "PH", "closed"))
	_, err = say(ann, gid, "不能了")
	wantWhy(t, err, "country_closed")
	_, err = a.OwnGroupLink(ctx, ann, gid)
	wantCode(t, err, "GROUPS_CLOSED")
	noErr(t, a.SetOwnGroupCountry(ctx, admin, "PH", "open"))
	wantCode(t, a.SetOwnGroupCountry(ctx, admin, "PH", "half"), "VALIDATION")
	_, err = a.SaveOwnGroupRules(ctx, admin, app.OwnRules{})
	wantCode(t, err, "VALIDATION")
}

// Links and coming in (ZQ8–ZQ11): nobody is put into a group; a member's
// own link lets people in while it lives, and its page says of the group
// only what one needs to decide.
func TestOwnGroupLinks(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.NewbieMembers = 4 })
	ann, bob, cat := pal(t), old(t), old(t)
	gid := ownGroup(t, ann)
	_, err := say(ann, gid, "进群前说的话")
	noErr(t, err)
	code := ownLink(t, ann, gid)
	if again := ownLink(t, ann, gid); again != code {
		t.Fatalf("a member has one link: %s, %s", code, again)
	}

	// the page of the link, to someone not signed in
	info, err := a.OwnJoinInfoOf(ctx, strings.ToUpper(code), 0)
	noErr(t, err)
	if info.State != "ok" || info.SignedIn || info.Group == nil || info.Group.Members != 1 || info.Group.Max != 4 || !info.Group.Fresh ||
		info.Group.Owner == "" || info.Group.Owner != info.Group.Inviter || len(info.Group.Faces) != 1 || info.Group.Approval {
		t.Fatalf("the link's page: %+v %+v", info, info.Group)
	}
	_, err = a.OwnJoinInfoOf(ctx, "nosuchcode12", 0)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.JoinOwnGroup(ctx, bob, app.OwnJoinIn{Code: "nosuchcode12"})
	wantCode(t, err, "LINK_GONE")

	// coming in: the group says who came and by whose link
	out, err := a.JoinOwnGroup(ctx, bob, app.OwnJoinIn{Code: code})
	noErr(t, err)
	if out.GroupID != gid || out.Already || out.Pending {
		t.Fatalf("in: %+v", out)
	}
	out, err = a.JoinOwnGroup(ctx, bob, app.OwnJoinIn{Code: code})
	noErr(t, err)
	if !out.Already {
		t.Fatalf("in already: %+v", out)
	}
	info, err = a.OwnJoinInfoOf(ctx, code, bob)
	noErr(t, err)
	if info.State != "member" || info.GroupID != gid {
		t.Fatalf("a member opens the link: %+v", info)
	}
	v := groupPage(t, bob, gid)
	if got := sysOf(v); len(got) != 1 || !strings.HasPrefix(got[0], "join:") || strings.HasPrefix(got[0], "join:>") {
		t.Fatalf("who came, by whom: %v", got)
	}
	// nothing from before they came (ZQ13)
	if len(v.Messages) != 1 || v.Own.Role != "member" || v.Group.Members != 2 || len(v.Group.Faces) != 2 {
		t.Fatalf("the new member's page: %+v", v)
	}
	var uses int
	noErr(t, a.DB.QueryRow(ctx, `SELECT uses FROM group_links WHERE code=$1`, code).Scan(&uses))
	if uses != 1 {
		t.Fatalf("the link's count: %d", uses)
	}

	// a member's own link, while the owner lets members invite
	bobCode := ownLink(t, bob, gid)
	if bobCode == code {
		t.Fatal("each member their own link")
	}
	ownPatch(t, ann, gid, app.OwnGroupPatch{InviteByMembers: ptr(false)})
	_, err = a.OwnGroupLink(ctx, bob, gid)
	wantCode(t, err, "INVITE_OFF")
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: bobCode})
	wantCode(t, err, "LINK_GONE")
	info, err = a.OwnJoinInfoOf(ctx, bobCode, cat)
	noErr(t, err)
	if info.State != "gone" || info.Group != nil {
		t.Fatalf("a dead link says nothing of its group: %+v", info)
	}
	wantCode(t, a.UpdateOwnGroup(ctx, bob, gid, app.OwnGroupPatch{InviteByMembers: ptr(true)}), "OWNER_ONLY")
	ownPatch(t, ann, gid, app.OwnGroupPatch{InviteByMembers: ptr(true)})

	// a link that ran out or let in all it may is dead; its member's next is another
	_, err = a.DB.Exec(ctx, `UPDATE group_links SET expires_at = now() - interval '1 minute' WHERE code=$1`, bobCode)
	noErr(t, err)
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: bobCode})
	wantCode(t, err, "LINK_GONE")
	bob2 := ownLink(t, bob, gid)
	if bob2 == bobCode {
		t.Fatal("a new link after the old ran out")
	}
	_, err = a.DB.Exec(ctx, `UPDATE group_links SET max_uses = 1, uses = 1 WHERE code=$1`, bob2)
	noErr(t, err)
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: bob2})
	wantCode(t, err, "LINK_GONE")

	// how long links last and how many they let in is the group's (ZQ10)
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{LinkDays: ptr(2)}), "VALIDATION")
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{LinkMax: ptr(3)}), "VALIDATION")
	ownPatch(t, ann, gid, app.OwnGroupPatch{LinkDays: ptr(1), LinkMax: ptr(10)})
	l, err := a.OwnGroupLink(ctx, ann, gid)
	noErr(t, err)
	if l.Code != code || l.MaxUses != 10 || l.ExpiresAt == nil || l.Uses != 1 {
		t.Fatalf("the link after the group's change: %+v", l)
	}
	ownPatch(t, ann, gid, app.OwnGroupPatch{LinkDays: ptr(0), LinkMax: ptr(0)})

	// the owner ends one member's link, or all at once
	bob3 := ownLink(t, bob, gid)
	wantCode(t, a.RevokeOwnLink(ctx, bob, gid, handleOf(t, ann)), "ADMIN_ONLY")
	noErr(t, a.RevokeOwnLink(ctx, ann, gid, handleOf(t, bob)))
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: bob3})
	wantCode(t, err, "LINK_GONE")
	bob4 := ownLink(t, bob, gid)
	wantCode(t, a.ResetOwnLinks(ctx, bob, gid), "ADMIN_ONLY")
	noErr(t, a.ResetOwnLinks(ctx, ann, gid))
	for _, c := range []string{code, bob4} {
		_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: c})
		wantCode(t, err, "LINK_GONE")
	}
	code = ownLink(t, ann, gid)

	// one who leaves takes their link with them
	bob5 := ownLink(t, bob, gid)
	noErr(t, a.LeaveGroup(ctx, bob, gid))
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: bob5})
	wantCode(t, err, "LINK_GONE")
	if v := groupPage(t, bob, gid); v.Me.Member || len(v.Messages) != 0 || v.Own != nil || v.Me.LeftHow != "self" {
		t.Fatalf("after leaving: %+v", v)
	}
	if mineIn(t, bob, gid) != nil {
		t.Fatal("a group left is off the list")
	}
	// nobody is told that someone left
	if got := sysOf(groupPage(t, ann, gid)); len(got) != 2 {
		t.Fatalf("the owner's grey lines: %v", got)
	}

	// a new account's group holds what the platform says of new accounts
	dan, eve, fay := old(t), old(t), old(t)
	comeIn(t, gid, ann, bob, cat, dan)
	info, err = a.OwnJoinInfoOf(ctx, code, eve)
	noErr(t, err)
	if info.State != "full" || info.Group.Members != 4 {
		t.Fatalf("a full group's page: %+v", info)
	}
	_, err = a.JoinOwnGroup(ctx, eve, app.OwnJoinIn{Code: code})
	wantCode(t, err, "GROUP_FULL")
	// its owner is a new account no more: it holds the platform's number
	_, err = a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, ann)
	noErr(t, err)
	comeIn(t, gid, ann, eve)

	// one put out may come back; one banned may not
	wantCode(t, a.RemoveOwnMember(ctx, bob, gid, handleOf(t, cat), false), "ADMIN_ONLY")
	noErr(t, a.RemoveOwnMember(ctx, ann, gid, handleOf(t, cat), false))
	if v := groupPage(t, cat, gid); v.Me.Member || v.Me.LeftHow != "removed" || len(v.Messages) != 0 {
		t.Fatalf("put out: %+v", v.Me)
	}
	comeIn(t, gid, ann, cat)
	noErr(t, a.RemoveOwnMember(ctx, ann, gid, handleOf(t, cat), true))
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: code})
	wantCode(t, err, "GROUP_BANNED")
	info, err = a.OwnJoinInfoOf(ctx, code, cat)
	noErr(t, err)
	if info.State != "banned" || info.Group != nil {
		t.Fatalf("a banned one's page: %+v", info)
	}
	bans, err := a.OwnGroupBans(ctx, ann, gid)
	noErr(t, err)
	if len(bans) != 1 || bans[0].Handle != handleOf(t, cat) {
		t.Fatalf("the banned: %+v", bans)
	}
	_, err = a.OwnGroupBans(ctx, bob, gid)
	wantCode(t, err, "ADMIN_ONLY")
	noErr(t, a.UnbanOwnMember(ctx, ann, gid, handleOf(t, cat)))
	comeIn(t, gid, ann, cat)

	// how many groups a day, and at a time (ZQ3)
	ownRules(t, func(r *app.OwnRules) { r.JoinsPerDay = 1 })
	g2 := ownGroup(t, dan)
	_, err = a.JoinOwnGroup(ctx, fay, app.OwnJoinIn{Code: ownLink(t, dan, g2)})
	noErr(t, err)
	_, err = a.JoinOwnGroup(ctx, fay, app.OwnJoinIn{Code: code})
	wantCode(t, err, "DAILY_LIMIT")
	ownRules(t, func(r *app.OwnRules) { r.MaxIn = 1 })
	_, err = a.JoinOwnGroup(ctx, fay, app.OwnJoinIn{Code: code})
	wantCode(t, err, "GROUP_TOO_MANY")
}

// A group that looks at who comes (ZQ12): they ask, the owner or an admin
// says, and a no is not asked again for a week.
func TestOwnGroupApproval(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.MaxMembers = 4 })
	ann, bob, cat, dan, eve := old(t), old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	ownPatch(t, ann, gid, app.OwnGroupPatch{JoinApproval: ptr(true)})
	code := ownLink(t, bob, gid)

	_, err := a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: code, Note: strings.Repeat("字", 51)})
	wantCode(t, err, "VALIDATION")
	out, err := a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: code, Note: "我是楼下的邻居"})
	noErr(t, err)
	if !out.Pending || out.GroupID != 0 {
		t.Fatalf("asked: %+v", out)
	}
	out, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: code})
	noErr(t, err)
	if !out.Pending {
		t.Fatalf("asked already: %+v", out)
	}
	info, err := a.OwnJoinInfoOf(ctx, code, cat)
	noErr(t, err)
	if info.State != "pending" || !info.Group.Approval {
		t.Fatalf("the page while waiting: %+v", info)
	}
	_, err = a.GroupOf(ctx, cat, gid, 0, 0, "zh")
	wantCode(t, err, "NOT_MEMBER")

	// the owner and the admins see who waits; a plain member does not
	_, err = a.OwnGroupRequests(ctx, bob, gid)
	wantCode(t, err, "ADMIN_ONLY")
	reqs, err := a.OwnGroupRequests(ctx, ann, gid)
	noErr(t, err)
	if len(reqs) != 1 || reqs[0].Note != "我是楼下的邻居" || reqs[0].Who.Handle != handleOf(t, cat) || reqs[0].Inviter == "" || reqs[0].New {
		t.Fatalf("who waits: %+v", reqs)
	}
	if mg := mineIn(t, ann, gid); mg.Requests != 1 {
		t.Fatalf("on the owner's list: %+v", mg)
	}
	if mg := mineIn(t, bob, gid); mg.Requests != 0 {
		t.Fatalf("on a member's list: %+v", mg)
	}
	if v := groupPage(t, ann, gid); v.Own.Requests != 1 {
		t.Fatalf("on the owner's page: %+v", v.Own)
	}
	wantCode(t, a.DecideOwnRequest(ctx, bob, gid, reqs[0].ID, true), "ADMIN_ONLY")

	// no: they are not told why, and wait a week before asking again
	noErr(t, a.DecideOwnRequest(ctx, ann, gid, reqs[0].ID, false))
	wantCode(t, a.DecideOwnRequest(ctx, ann, gid, reqs[0].ID, true), "NOT_FOUND")
	info, err = a.OwnJoinInfoOf(ctx, code, cat)
	noErr(t, err)
	if info.State != "wait" || info.WaitDays != 7 {
		t.Fatalf("after a no: %+v", info)
	}
	_, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: code})
	wantCode(t, err, "JOIN_WAIT")
	_, err = a.DB.Exec(ctx, `UPDATE group_join_requests SET decided_at = now() - interval '8 days', created_at = now() - interval '9 days'
		WHERE group_id=$1 AND customer_id=$2`, gid, cat)
	noErr(t, err)
	out, err = a.JoinOwnGroup(ctx, cat, app.OwnJoinIn{Code: code})
	noErr(t, err)
	if !out.Pending {
		t.Fatalf("asking again after the week: %+v", out)
	}

	// yes, by an admin: they are in, and the group says by whose link
	noErr(t, a.SetOwnRole(ctx, ann, gid, handleOf(t, bob), "admin"))
	reqs, err = a.OwnGroupRequests(ctx, bob, gid)
	noErr(t, err)
	if len(reqs) != 1 {
		t.Fatalf("who waits now: %+v", reqs)
	}
	noErr(t, a.DecideOwnRequest(ctx, bob, gid, reqs[0].ID, true))
	v := groupPage(t, cat, gid)
	if !v.Me.Member || v.Group.Members != 3 || len(sysOf(v)) != 1 {
		t.Fatalf("let in: %+v", v)
	}
	if mg := mineIn(t, ann, gid); mg.Requests != 0 {
		t.Fatalf("nobody waits: %+v", mg)
	}

	// a request not answered in its hours lapses, and they may ask again
	_, err = a.JoinOwnGroup(ctx, dan, app.OwnJoinIn{Code: code})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE group_join_requests SET created_at = now() - interval '49 hours' WHERE group_id=$1 AND customer_id=$2`, gid, dan)
	noErr(t, err)
	if reqs, err = a.OwnGroupRequests(ctx, ann, gid); err != nil || len(reqs) != 0 {
		t.Fatalf("a lapsed request: %+v %v", reqs, err)
	}
	info, err = a.OwnJoinInfoOf(ctx, code, dan)
	noErr(t, err)
	if info.State != "ok" {
		t.Fatalf("after a lapsed request: %+v", info)
	}
	out, err = a.JoinOwnGroup(ctx, dan, app.OwnJoinIn{Code: code})
	noErr(t, err)
	if !out.Pending {
		t.Fatalf("asking again: %+v", out)
	}
	// once a day
	_, err = a.DB.Exec(ctx, `UPDATE group_join_requests SET status='expired' WHERE group_id=$1 AND customer_id=$2`, gid, dan)
	noErr(t, err)
	_, err = a.JoinOwnGroup(ctx, dan, app.OwnJoinIn{Code: code})
	wantCode(t, err, "DAILY_LIMIT")

	// a full group lets nobody in, whoever says yes
	_, err = a.JoinOwnGroup(ctx, eve, app.OwnJoinIn{Code: code})
	noErr(t, err)
	ownPatch(t, ann, gid, app.OwnGroupPatch{JoinApproval: ptr(false)})
	if reqs, err = a.OwnGroupRequests(ctx, ann, gid); err != nil || len(reqs) != 0 {
		t.Fatalf("requests of a group that stopped looking: %+v %v", reqs, err)
	}
	// it stopped looking: the link lets them straight in
	comeIn(t, gid, bob, eve)
	fay := old(t)
	_, err = a.JoinOwnGroup(ctx, fay, app.OwnJoinIn{Code: code})
	wantCode(t, err, "GROUP_FULL")
}

// The owner's and the admins' keeping (§8): admins, muting, slow mode,
// taking a message away, the list of members and hiding it, names in a group.
func TestOwnGroupKeeping(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.Admins, r.HideFrom = 1, 4 })
	ann, bob, cat, dan := old(t), old(t), old(t), pal(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat)
	comeIn(t, gid, bob, dan)
	hAnn, hBob, hCat, hDan := handleOf(t, ann), handleOf(t, bob), handleOf(t, cat), handleOf(t, dan)

	// admins: the owner's to name, as many as the platform says
	wantCode(t, a.SetOwnRole(ctx, bob, gid, hCat, "admin"), "OWNER_ONLY")
	wantCode(t, a.SetOwnRole(ctx, ann, gid, hBob, "boss"), "VALIDATION")
	noErr(t, a.SetOwnRole(ctx, ann, gid, hBob, "admin"))
	wantCode(t, a.SetOwnRole(ctx, ann, gid, hCat, "admin"), "ADMIN_LIMIT")
	wantCode(t, a.SetOwnRole(ctx, ann, gid, "nosuchhandle", "admin"), "NOT_FOUND")

	// the list: the owner, the admins, the rest as they came
	list, err := a.OwnGroupMembers(ctx, ann, gid)
	noErr(t, err)
	var order, roles []string
	for _, m := range list.Members {
		order, roles = append(order, m.Handle), append(roles, m.Role)
	}
	if !slices.Equal(order, []string{hAnn, hBob, hCat, hDan}) || !slices.Equal(roles, []string{"owner", "admin", "member", "member"}) ||
		list.Total != 4 || list.Hidden || !list.Members[0].Me || list.Members[3].InvitedBy == "" || !list.Members[3].New || list.Members[2].New {
		t.Fatalf("the owner's list: %+v", list)
	}
	list, err = a.OwnGroupMembers(ctx, cat, gid)
	noErr(t, err)
	if len(list.Members) != 4 || list.Members[3].InvitedBy != "" || list.Members[3].New || list.Role != "member" {
		t.Fatalf("a member's list: %+v", list)
	}
	_, err = a.OwnGroupMembers(ctx, old(t), gid)
	wantCode(t, err, "NOT_MEMBER")

	// muting: an admin a plain member, never the owner; nobody themselves
	wantCode(t, a.MuteOwnMember(ctx, cat, gid, hDan, 60), "ADMIN_ONLY")
	wantCode(t, a.MuteOwnMember(ctx, bob, gid, hAnn, 60), "OUTRANKED")
	wantCode(t, a.MuteOwnMember(ctx, bob, gid, hBob, 60), "VALIDATION")
	wantCode(t, a.MuteOwnMember(ctx, bob, gid, hCat, 5), "VALIDATION")
	noErr(t, a.MuteOwnMember(ctx, bob, gid, hCat, 60))
	_, err = say(cat, gid, "说不了")
	wantWhy(t, err, "muted")
	if v := groupPage(t, cat, gid); v.Me.CanSend || v.Me.Why != "muted" || v.Me.Until == nil {
		t.Fatalf("a muted member's page: %+v", v.Me)
	}
	list, err = a.OwnGroupMembers(ctx, bob, gid)
	noErr(t, err)
	if list.Members[2].MutedUntil == nil {
		t.Fatalf("an admin sees who is muted: %+v", list.Members[2])
	}
	noErr(t, a.MuteOwnMember(ctx, ann, gid, hCat, -1))
	_, err = say(cat, gid, "还是说不了")
	wantWhy(t, err, "muted")
	noErr(t, a.MuteOwnMember(ctx, bob, gid, hCat, 0))
	catMsg, err := say(cat, gid, "能说了")
	noErr(t, err)

	// everyone but the owner and the admins, for a while
	wantCode(t, a.OwnMuteAll(ctx, cat, gid, 60), "ADMIN_ONLY")
	wantCode(t, a.OwnMuteAll(ctx, bob, gid, 7), "VALIDATION")
	noErr(t, a.OwnMuteAll(ctx, bob, gid, 60))
	_, err = say(cat, gid, "全员禁言")
	wantWhy(t, err, "all_muted")
	bobMsg, err := say(bob, gid, "管理员能说")
	noErr(t, err)
	if v := groupPage(t, ann, gid); v.Own.MutedAll == nil {
		t.Fatalf("the page while all are muted: %+v", v.Own)
	}
	noErr(t, a.OwnMuteAll(ctx, bob, gid, 0))
	// or for good: only the owner and the admins speak
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{Speak: ptr("ordered")}), "VALIDATION")
	ownPatch(t, bob, gid, app.OwnGroupPatch{Speak: ptr("admins")})
	_, err = say(dan, gid, "只有管理员能说")
	wantWhy(t, err, "admins")
	ownPatch(t, bob, gid, app.OwnGroupPatch{Speak: ptr("all")})

	// the slow mode is the plain members'
	ownPatch(t, bob, gid, app.OwnGroupPatch{SlowSecs: ptr(30)})
	_, err = say(dan, gid, "第一条")
	noErr(t, err)
	_, err = say(dan, gid, "第二条")
	wantCode(t, err, "TOO_SOON")
	for range 2 {
		_, err = say(bob, gid, "管理员不限")
		noErr(t, err)
	}
	ownPatch(t, bob, gid, app.OwnGroupPatch{SlowSecs: ptr(0)})

	// taking a message away: the owner anyone's, an admin a plain member's
	annMsg, err := say(ann, gid, "群主的话")
	noErr(t, err)
	wantCode(t, a.DeleteOwnMsg(ctx, cat, gid, annMsg.Seq), "ADMIN_ONLY")
	wantCode(t, a.DeleteOwnMsg(ctx, bob, gid, annMsg.Seq), "OUTRANKED")
	wantCode(t, a.DeleteOwnMsg(ctx, bob, gid, 1), "NOT_FOUND") // a grey line is nobody's
	noErr(t, a.DeleteOwnMsg(ctx, bob, gid, catMsg.Seq))
	wantCode(t, a.DeleteOwnMsg(ctx, bob, gid, catMsg.Seq), "NOT_FOUND")
	noErr(t, a.DeleteOwnMsg(ctx, ann, gid, bobMsg.Seq))
	for _, id := range []int64{catMsg.ID, bobMsg.ID} {
		if m := seesMsg(groupPage(t, dan, gid), id); m == nil || m.Kind != "deleted" || m.Body != "" || m.DeletedBy != "admin" {
			t.Fatalf("a message taken away: %+v", m)
		}
	}
	// the settings: the first lot an admin's too, the second the owner's alone
	// Anyway: word() spells with a–j, and a store of the test database
	// (BGC) can sit inside it, asking LIKE_BRAND; that is tested elsewhere
	ownPatch(t, bob, gid, app.OwnGroupPatch{Name: ptr("新名字 " + word("n")), Intro: ptr("新的介绍"), Notice: ptr("周六聚餐，微信 abc12345"), Anyway: true})
	wantCode(t, a.UpdateOwnGroup(ctx, cat, gid, app.OwnGroupPatch{Notice: ptr("我来写")}), "ADMIN_ONLY")
	wantCode(t, a.UpdateOwnGroup(ctx, bob, gid, app.OwnGroupPatch{NewSeeDays: ptr(3)}), "OWNER_ONLY")
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{NewSeeDays: ptr(5)}), "VALIDATION")
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{Name: ptr("平台客服群")}), "NAME_RESERVED")
	v := groupPage(t, dan, gid)
	if v.Notice == nil || v.Notice.Text != "周六聚餐，微信 abc12345" || v.Group.Intro != "新的介绍" || !strings.HasPrefix(v.Group.Name, "新名字") {
		t.Fatalf("after the admin's changes: %+v %+v", v.Group, v.Notice)
	}
	if got := sysOf(v); len(got) == 0 || !strings.HasPrefix(got[len(got)-1], "name:") {
		t.Fatalf("the group says it was renamed: %v", got)
	}
	if mg := mineIn(t, cat, gid); mg == nil || !mg.NewNotice {
		t.Fatalf("a new notice on a member's list: %+v", mg)
	}

	// hiding the members: a group large enough, and then a plain member sees the owner and the admins
	ownPatch(t, ann, gid, app.OwnGroupPatch{MembersHidden: ptr(true)})
	list, err = a.OwnGroupMembers(ctx, cat, gid)
	noErr(t, err)
	if !list.Hidden || len(list.Members) != 2 || list.Total != 4 {
		t.Fatalf("a hidden list, to a member: %+v", list)
	}
	if v := groupPage(t, cat, gid); len(v.Group.Faces) != 2 {
		t.Fatalf("the faces of a group that hides its members: %+v", v.Group.Faces)
	}
	list, err = a.OwnGroupMembers(ctx, bob, gid)
	noErr(t, err)
	if list.Hidden || len(list.Members) != 4 {
		t.Fatalf("a hidden list, to an admin: %+v", list)
	}
	ownPatch(t, ann, gid, app.OwnGroupPatch{MembersHidden: ptr(false)})
	noErr(t, a.RemoveOwnMember(ctx, bob, gid, hDan, false))
	wantCode(t, a.UpdateOwnGroup(ctx, ann, gid, app.OwnGroupPatch{MembersHidden: ptr(true)}), "GROUP_TOO_SMALL")
	// an admin puts out no admin and not the owner
	wantCode(t, a.RemoveOwnMember(ctx, bob, gid, hAnn, false), "OUTRANKED")
	wantCode(t, a.RemoveOwnMember(ctx, bob, gid, hBob, false), "VALIDATION")

	// a name of one's own in the group
	wantCode(t, a.SetOwnNick(ctx, cat, gid, "官方客服"), "NAME_RESERVED")
	wantCode(t, a.SetOwnNick(ctx, cat, gid, strings.Repeat("名", 21)), "VALIDATION")
	noErr(t, a.SetOwnNick(ctx, cat, gid, "三楼小猫"))
	m, err := say(cat, gid, "换了名字")
	noErr(t, err)
	if got := seesMsg(groupPage(t, ann, gid), m.ID); got == nil || got.Who.Name != "三楼小猫" || got.Who.Role != "" || got.Who.Handle != hCat || got.Who.CustomerID != 0 {
		t.Fatalf("a member's name in the group: %+v", got)
	}
	bm, err := say(bob, gid, "管理员的话")
	noErr(t, err)
	if got := seesMsg(groupPage(t, cat, gid), bm.ID); got == nil || got.Who.Role != "admin" {
		t.Fatalf("an admin's badge: %+v", got)
	}
	if got := seesMsg(groupPage(t, cat, gid), annMsg.ID); got == nil || got.Who.Role != "owner" {
		t.Fatalf("the owner's badge: %+v", got)
	}
	wantCode(t, a.SetOwnNick(ctx, dan, gid, "走了的人"), "NOT_MEMBER")

	// demoted: an admin no more
	noErr(t, a.SetOwnRole(ctx, ann, gid, hBob, "member"))
	wantCode(t, a.MuteOwnMember(ctx, bob, gid, hCat, 60), "ADMIN_ONLY")
}

// Handing a group over, leaving it, closing it (§7.6, §8, ZQ16).
func TestOwnGroupHandOverAndClose(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat)
	hBob := handleOf(t, bob)

	// the owner does not walk out of a group with people in it
	wantCode(t, a.LeaveGroup(ctx, ann, gid), "OWNER_LEAVE")
	wantCode(t, a.DissolveOwnGroup(ctx, bob, gid), "OWNER_ONLY")
	wantCode(t, a.OfferOwnGroup(ctx, bob, gid, handleOf(t, cat)), "OWNER_ONLY")
	wantCode(t, a.OfferOwnGroup(ctx, ann, gid, handleOf(t, ann)), "VALIDATION")

	// offered, and not taken
	noErr(t, a.OfferOwnGroup(ctx, ann, gid, hBob))
	if v := groupPage(t, bob, gid); v.Own.Transfer == nil || !v.Own.Transfer.ToMe {
		t.Fatalf("the one offered: %+v", v.Own)
	}
	if v := groupPage(t, ann, gid); v.Own.Transfer == nil || v.Own.Transfer.ToMe {
		t.Fatalf("the owner who offers: %+v", v.Own)
	}
	if v := groupPage(t, cat, gid); v.Own.Transfer != nil {
		t.Fatalf("someone else: %+v", v.Own.Transfer)
	}
	wantCode(t, a.AnswerOwnOffer(ctx, cat, gid, true), "NOT_FOUND")
	noErr(t, a.AnswerOwnOffer(ctx, bob, gid, false))
	if v := groupPage(t, ann, gid); v.Own.Transfer != nil || v.Own.Role != "owner" {
		t.Fatalf("after a no: %+v", v.Own)
	}
	// an offer nobody took in a week is no offer
	noErr(t, a.OfferOwnGroup(ctx, ann, gid, hBob))
	_, err := a.DB.Exec(ctx, `UPDATE chat_groups SET transfer_at = now() - interval '8 days' WHERE id=$1`, gid)
	noErr(t, err)
	wantCode(t, a.AnswerOwnOffer(ctx, bob, gid, true), "NOT_FOUND")
	// taken back
	noErr(t, a.OfferOwnGroup(ctx, ann, gid, hBob))
	noErr(t, a.OfferOwnGroup(ctx, ann, gid, ""))
	wantCode(t, a.AnswerOwnOffer(ctx, bob, gid, true), "NOT_FOUND")

	// taken: the group is theirs, and the one before stays as a member
	noErr(t, a.OfferOwnGroup(ctx, ann, gid, hBob))
	noErr(t, a.AnswerOwnOffer(ctx, bob, gid, true))
	v := groupPage(t, ann, gid)
	if v.Own.Role != "member" || v.Own.Owner.Handle != hBob || v.Own.Transfer != nil {
		t.Fatalf("the owner before: %+v", v.Own)
	}
	if got := sysOf(v); !strings.HasPrefix(got[len(got)-1], "owner:>") {
		t.Fatalf("the group says whose it is: %v", got)
	}
	if v := groupPage(t, bob, gid); v.Own.Role != "owner" {
		t.Fatalf("the new owner: %+v", v.Own)
	}
	noErr(t, a.LeaveGroup(ctx, ann, gid))
	_, err = say(bob, gid, "散伙饭")
	noErr(t, err)
	code := ownLink(t, bob, gid)

	// closed: its links die, nobody speaks, and those who were in it read it for a month
	noErr(t, a.DissolveOwnGroup(ctx, bob, gid))
	_, err = a.JoinOwnGroup(ctx, ann, app.OwnJoinIn{Code: code})
	wantCode(t, err, "LINK_GONE")
	info, err := a.OwnJoinInfoOf(ctx, code, 0)
	noErr(t, err)
	if info.State != "gone" || info.Group != nil {
		t.Fatalf("the link of a closed group: %+v", info)
	}
	for _, c := range []int64{bob, cat} {
		v := groupPage(t, c, gid)
		if v.Me.Member || v.Me.CanSend || v.Me.Why != "dissolved" || v.Group.Status != "dissolved" || len(v.Messages) == 0 || v.Me.LeftHow != "dissolved" {
			t.Fatalf("a closed group's page: %+v", v)
		}
		if mg := mineIn(t, c, gid); mg == nil || mg.Status != "dissolved" || mg.Unread != 0 {
			t.Fatalf("a closed group on the list: %+v", mg)
		}
		_, err = say(c, gid, "还能说吗")
		wantCode(t, err, "NOT_MEMBER")
	}
	// the one who left before it closed reads nothing
	if v := groupPage(t, ann, gid); len(v.Messages) != 0 {
		t.Fatalf("one who had left: %+v", v)
	}
	if mineIn(t, ann, gid) != nil {
		t.Fatal("on the list of one who had left")
	}
	_, err = a.DB.Exec(ctx, `UPDATE chat_groups SET dissolved_at = now() - interval '31 days' WHERE id=$1`, gid)
	noErr(t, err)
	if v := groupPage(t, cat, gid); len(v.Messages) != 0 {
		t.Fatalf("a month after: %+v", v)
	}
	if mineIn(t, cat, gid) != nil {
		t.Fatal("on the list a month after")
	}

	// alone in it, the owner's leaving closes it
	solo := ownGroup(t, cat)
	noErr(t, a.LeaveGroup(ctx, cat, solo))
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, solo).Scan(&status))
	if status != "dissolved" {
		t.Fatalf("a group its owner left alone: %s", status)
	}

	// an owner whose account closes: the group goes to its oldest admin, or
	// its oldest member; one they were alone in closes (ZQ16)
	dan, eve, fay := old(t), old(t), old(t)
	g1, g2, g3 := ownGroup(t, dan), ownGroup(t, dan), ownGroup(t, dan)
	comeIn(t, g1, dan, eve, fay)
	noErr(t, a.SetOwnRole(ctx, dan, g1, handleOf(t, fay), "admin"))
	comeIn(t, g2, dan, eve, fay)
	g4 := ownGroup(t, eve)
	comeIn(t, g4, eve, dan)
	noErr(t, a.CloseAccount(ctx, dan, "注销"))
	owner := func(g int64) (id int64, status string, members int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce((SELECT customer_id FROM chat_group_members WHERE group_id = g.id AND role = 'owner' AND left_at IS NULL), 0),
			g.status, g.members FROM chat_groups g WHERE g.id=$1`, g).Scan(&id, &status, &members))
		return
	}
	if id, st, n := owner(g1); id != fay || st != "active" || n != 2 {
		t.Fatalf("to its admin: %d %s %d (fay %d)", id, st, n, fay)
	}
	if id, st, n := owner(g2); id != eve || st != "active" || n != 2 {
		t.Fatalf("to its oldest member: %d %s %d (eve %d)", id, st, n, eve)
	}
	if _, st, _ := owner(g3); st != "dissolved" {
		t.Fatalf("alone in it: %s", st)
	}
	if id, st, n := owner(g4); id != eve || st != "active" || n != 1 {
		t.Fatalf("a group they were a member of: %d %s %d", id, st, n)
	}
	if v := groupPage(t, fay, g1); v.Own.Role != "owner" || v.Own.Owner.Handle != handleOf(t, fay) {
		t.Fatalf("the new owner's page: %+v", v.Own)
	}
}

// What is said in an own group (§7, ZQ15, ZQ21; brian 2026-12-23: contacts
// and links are let be, and nobody is muted by a machine).
func TestOwnGroupMessages(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.AtAllDay = 1 })
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat)
	hBob := handleOf(t, bob)

	// numbers, accounts and links go out here
	for _, s := range []string{"加我微信 abc12345", "电话 09171234567", "看这个 https://example.com/a?b=1", "tg @someone_here，WhatsApp +63 917 123 4567"} {
		m, err := say(ann, gid, s)
		noErr(t, err)
		if m.Status != "published" || m.Body != s {
			t.Fatalf("%q: %+v", s, m)
		}
	}
	// the words that never go out stay in
	bad := word("zang")
	_, err := a.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: bad, Kind: "block", Rule: 1})
	noErr(t, err)
	_, err = say(ann, gid, "这是 "+bad)
	wantCode(t, err, "WORDS_BLOCKED")
	// and nobody was muted for any of it
	if v := groupPage(t, ann, gid); !v.Me.CanSend {
		t.Fatalf("the writer may still speak: %+v", v.Me)
	}

	// @ a member: red on their list, and on nobody else's
	at, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "@小明 周六来吗", At: []string{hBob, "nosuchhandle", handleOf(t, old(t))}})
	noErr(t, err)
	if len(at.Mentions) != 1 {
		t.Fatalf("those @-ed are members: %+v", at.Mentions)
	}
	if m := seesMsg(groupPage(t, bob, gid), at.ID); m == nil || !m.AtMe {
		t.Fatalf("the one @-ed: %+v", m)
	}
	if m := seesMsg(groupPage(t, cat, gid), at.ID); m == nil || m.AtMe {
		t.Fatalf("someone else: %+v", m)
	}
	if mg := mineIn(t, bob, gid); mg.Alert != "at" || mg.Unread == 0 {
		t.Fatalf("on the list of the one @-ed: %+v", mg)
	}
	if mg := mineIn(t, cat, gid); mg.Alert != "" || mg.Unread == 0 || !strings.Contains(mg.LastText, "周六来吗") {
		t.Fatalf("on someone else's list: %+v", mg)
	}
	// a small group's words count in the red number of its members, as friends' do;
	// one who hears only of their own mentions counts those
	inboxOf := func(c int64) (red bool, unread int) {
		t.Helper()
		in, err := a.CustomerInbox(ctx, c, nil)
		noErr(t, err)
		for _, r := range in.Rows {
			if r.Kind == app.InboxGroup && r.ID == gid {
				return r.Red, in.Unread
			}
		}
		t.Fatalf("the group is not on the list of customer %d", c)
		return
	}
	if red, n := inboxOf(cat); !red || n < 5 {
		t.Fatalf("a member's red number: %v %d", red, n)
	}
	noErr(t, a.SetOwnNotify(ctx, cat, gid, "mention"))
	if red, n := inboxOf(cat); red || n != 0 {
		t.Fatalf("the red number of one who hears of mentions only: %v %d", red, n)
	}
	noErr(t, a.SetOwnNotify(ctx, bob, gid, "mention"))
	if red, n := inboxOf(bob); !red || n != 1 {
		t.Fatalf("the red number of one @-ed: %v %d", red, n)
	}
	noErr(t, a.SetOwnNotify(ctx, cat, gid, ""))
	noErr(t, a.SetOwnNotify(ctx, bob, gid, ""))
	// an answer tells the one answered
	re, err := a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "text", Body: "来", ReplyTo: at.Seq})
	noErr(t, err)
	if m := seesMsg(groupPage(t, ann, gid), re.ID); m == nil || !m.AtMe || m.Reply == nil || m.Reply.Seq != at.Seq {
		t.Fatalf("the one answered: %+v", m)
	}
	// reading clears it
	noErr(t, a.ReadGroup(ctx, bob, gid, re.Seq))
	if mg := mineIn(t, bob, gid); mg.Alert != "" || mg.Unread != 0 {
		t.Fatalf("after reading: %+v", mg)
	}
	if mg := mineIn(t, ann, gid); mg.Alert != "reply" {
		t.Fatalf("on the list of the one answered: %+v", mg)
	}
	_, err = a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "text", Body: "回灰字", ReplyTo: 1})
	wantCode(t, err, "VALIDATION")

	// @ everyone: the owner's and the admins', so many times a day
	_, err = a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "text", Body: "@所有人 开饭", AtAll: true})
	wantCode(t, err, "ADMIN_ONLY")
	all, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "@所有人 开饭", AtAll: true})
	noErr(t, err)
	for _, c := range []int64{bob, cat} {
		if m := seesMsg(groupPage(t, c, gid), all.ID); m == nil || !m.AtMe || !m.AtAll {
			t.Fatalf("everyone @-ed: %+v", m)
		}
		if mg := mineIn(t, c, gid); mg.Alert != "at" {
			t.Fatalf("on everyone's list: %+v", mg)
		}
	}
	if v := groupPage(t, ann, gid); v.Own.AtAllLeft != 0 {
		t.Fatalf("what is left of today's: %+v", v.Own)
	}
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "@所有人 再来", AtAll: true})
	wantCode(t, err, "DAILY_LIMIT")

	// the same message sent twice is one
	one, err := a.GroupSend(ctx, cat, gid, app.GroupSendIn{Kind: "text", Body: "只发一次", ClientID: "c-1"})
	noErr(t, err)
	two, err := a.GroupSend(ctx, cat, gid, app.GroupSendIn{Kind: "text", Body: "只发一次", ClientID: "c-1"})
	noErr(t, err)
	if one.ID != two.ID {
		t.Fatalf("sent twice: %d, %d", one.ID, two.ID)
	}

	// taking one's own back, reacting, hiding someone: as in a store's group
	noErr(t, a.GroupRecall(ctx, cat, gid, one.Seq))
	if m := seesMsg(groupPage(t, bob, gid), one.ID); m == nil || !m.Recalled {
		t.Fatalf("taken back: %+v", m)
	}
	wantCode(t, a.GroupRecall(ctx, ann, gid, 1), "FORBIDDEN") // a grey line is not taken back
	noErr(t, a.GroupReactTo(ctx, bob, gid, all.Seq, "👍"))
	if m := seesMsg(groupPage(t, ann, gid), all.ID); m == nil || len(m.Reacts) != 1 {
		t.Fatalf("a reaction: %+v", m)
	}
	wantCode(t, a.GroupReactTo(ctx, bob, gid, 1, "👍"), "NOT_FOUND")
	noErr(t, a.HideInGroup(ctx, cat, gid, re.Seq))
	if v := groupPage(t, cat, gid); seesMsg(v, re.ID) != nil || len(v.Hidden) != 1 {
		t.Fatalf("someone hidden: %+v", v.Hidden)
	}
	noErr(t, a.UnhideInGroup(ctx, cat, gid, hBob))
	// an open page hears of what is new and of what changed, as a store's group's does
	news, err := a.GroupNews(ctx, bob, gid, all.Seq, "zh")
	noErr(t, err)
	if len(news.Messages) != 1 || news.Messages[0].ID != one.ID || !news.Messages[0].Recalled {
		t.Fatalf("what is new to an open page: %+v", news.Messages)
	}
	changed, err := a.GroupChanged(ctx, ann, gid, one.Seq, time.Now().Add(-time.Hour), "zh")
	noErr(t, err)
	if !slices.ContainsFunc(changed, func(m app.GroupMsg) bool { return m.ID == all.ID && len(m.Reacts) == 1 }) {
		t.Fatalf("what changed on an open page: %+v", changed)
	}

	// what one hears of a group: all of a small one unless they say otherwise
	if v := groupPage(t, bob, gid); v.Own.NotifyMode != "" || v.Own.NotifyDefault != "all" || !v.Me.Notify {
		t.Fatalf("before choosing: %+v", v.Own)
	}
	wantCode(t, a.SetOwnNotify(ctx, bob, gid, "loud"), "VALIDATION")
	noErr(t, a.SetOwnNotify(ctx, bob, gid, "off"))
	if v := groupPage(t, bob, gid); v.Own.NotifyMode != "off" || v.Me.Notify {
		t.Fatalf("after choosing none: %+v %+v", v.Own, v.Me)
	}
	if mg := mineIn(t, bob, gid); mg.Notify {
		t.Fatalf("on the list: %+v", mg)
	}
	wantCode(t, a.SetOwnNotify(ctx, old(t), gid, "all"), "NOT_MEMBER")
	// the pushes go out without a word of what was written, and fail nobody
	noErr(t, a.RunJobs(ctx))

	// one who has not taken the community's rules comes in and reads, and speaks after
	raw, _ := customer(t)
	comeIn(t, gid, cat, raw)
	if v := groupPage(t, raw, gid); len(v.Me.Gate) != 2 {
		t.Fatalf("before the rules: %+v", v.Me)
	}
	_, err = say(raw, gid, "我先说一句")
	wantCode(t, err, "COMMUNITY_GATE")

	// a new member reads nothing from before, or three days of it when the owner says so (ZQ13)
	if v := groupPage(t, raw, gid); len(v.Messages) != 1 || v.HistoryDays != 0 {
		t.Fatalf("nothing from before: %d messages", len(v.Messages))
	}
	ownPatch(t, ann, gid, app.OwnGroupPatch{NewSeeDays: ptr(3)})
	if v := groupPage(t, raw, gid); len(v.Messages) < 8 || v.HistoryDays != 3 {
		t.Fatalf("three days from before: %d messages", len(v.Messages))
	}
	ownPatch(t, ann, gid, app.OwnGroupPatch{NewSeeDays: ptr(0)})

	// the search of one's conversations finds what one can read, and no grey line
	found, err := a.FindInConvs(ctx, ann, app.ConvFind{Q: "周六来吗"})
	noErr(t, err)
	if !strings.Contains(strings.ToLower(toJSON(t, found)), "周六来吗") {
		t.Fatalf("the owner's search: %s", toJSON(t, found))
	}
	found, err = a.FindInConvs(ctx, raw, app.ConvFind{Q: "周六来吗"})
	noErr(t, err)
	if strings.Contains(toJSON(t, found), "周六来吗") {
		t.Fatalf("a new member finds what was said before they came: %s", toJSON(t, found))
	}

	// so many messages a minute (ZQ21)
	ownRules(t, func(r *app.OwnRules) { r.PerMinute = 2 })
	dan := old(t)
	comeIn(t, gid, ann, dan)
	for range 2 {
		_, err = say(dan, gid, "刷屏")
		noErr(t, err)
	}
	_, err = say(dan, gid, "刷屏")
	wantCode(t, err, "TOO_FAST")
	ownRules(t, nil)

	// cards: what anyone can open, never one's own orders or where one is
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "order", ID: 1}}})
	if err == nil {
		t.Fatal("an order's card in a group")
	}

	inboxShaken(t, bob, app.InboxGroup)
	inboxShaken(t, ann, app.InboxGroup)
}

// Pictures (ZQ21): the model looks for sex and violence only; what it is
// unsure of goes out, since nobody at the platform reads these groups; the
// group's own picture must pass. Only the group opens a picture.
func TestOwnGroupPictures(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	ownRules(t, func(r *app.OwnRules) { r.ImagesHour = 2 })
	s := newStore(t, false)
	staff := userByLogin(t, s.ownerName)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	pic := func(who int64, mark string) app.Upload {
		return app.Upload{Data: append(slices.Clone(tinyJPEG), []byte(mark)...), By: app.UploadActor{Type: "customer", ID: who}}
	}
	_, err := a.CustomerGroupImage(ctx, bob, gid, pic(bob, "stubviolation"))
	wantCode(t, err, "IMAGE_REFUSED")
	_, err = a.CustomerGroupImage(ctx, old(t), gid, pic(bob, ""))
	wantCode(t, err, "NOT_MEMBER")
	img, err := a.CustomerGroupImage(ctx, bob, gid, pic(bob, "stubsuspect"))
	noErr(t, err)
	if img.Review != "pass" {
		t.Fatalf("a picture the model is unsure of: %+v", img)
	}
	m, err := a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "image", Image: img.Token})
	noErr(t, err)
	if m.Status != "published" || !strings.HasPrefix(m.Image, "/api/v1/group-images/") {
		t.Fatalf("it goes out: %+v", m)
	}
	if got := seesMsg(groupPage(t, ann, gid), m.ID); got == nil || got.Image == "" {
		t.Fatalf("the group sees it: %+v", got)
	}
	_, err = a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "image", Image: img.Token})
	wantCode(t, err, "VALIDATION") // a picture goes once
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: img.Token})
	wantCode(t, err, "VALIDATION") // and is its sender's

	// the group alone opens it: no stranger, no store, and not the platform
	for name, fv := range map[string]app.FileViewer{"the sender": {CustomerID: bob}, "a member": {CustomerID: ann}} {
		if _, err := a.GroupImageFor(ctx, img.Token, fv, false); err != nil {
			t.Fatalf("%s opens the picture: %v", name, err)
		}
	}
	for name, fv := range map[string]app.FileViewer{"a stranger": {CustomerID: old(t)}, "nobody": {}, "a store": {Staff: staff}, "the platform": {Platform: true}} {
		if _, err := a.GroupImageFor(ctx, img.Token, fv, false); err == nil {
			t.Fatalf("%s opens a picture of an own group", name)
		}
	}

	// the group's own picture: the owner's and the admins', and it must pass
	_, err = a.SetOwnAvatar(ctx, bob, gid, pic(bob, ""))
	wantCode(t, err, "ADMIN_ONLY")
	_, err = a.SetOwnAvatar(ctx, ann, gid, pic(ann, "stubsuspect"))
	wantCode(t, err, "IMAGE_REFUSED")
	url, err := a.SetOwnAvatar(ctx, ann, gid, pic(ann, ""))
	noErr(t, err)
	v := groupPage(t, bob, gid)
	if v.Group.Avatar != url || !strings.HasPrefix(url, "/api/v1/group-images/") {
		t.Fatalf("the group's picture: %+v", v.Group)
	}
	// anyone with its address sees it: the page of a link shows it
	token := strings.TrimPrefix(url, "/api/v1/group-images/")
	if _, err := a.GroupImageFor(ctx, token, app.FileViewer{}, false); err != nil {
		t.Fatalf("the group's picture, to the page of a link: %v", err)
	}
	info, err := a.OwnJoinInfoOf(ctx, ownLink(t, ann, gid), 0)
	noErr(t, err)
	if info.Group.Avatar != url || len(info.Group.Faces) != 0 {
		t.Fatalf("on the link's page: %+v", info.Group)
	}
	// it is no message's picture
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: token})
	wantCode(t, err, "VALIDATION")
	// the nightly cleaning keeps it, however old
	_, err = a.DB.Exec(ctx, `UPDATE chat_group_images SET created_at = now() - interval '100 days' WHERE token=$1`, token)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if _, err := a.GroupImageFor(ctx, token, app.FileViewer{}, false); err != nil {
		t.Fatalf("the group's picture after the cleaning: %v", err)
	}
	// so many pictures an hour
	for range 2 {
		_, err = a.CustomerGroupImage(ctx, ann, gid, pic(ann, ""))
		noErr(t, err)
	}
	_, err = a.CustomerGroupImage(ctx, ann, gid, pic(ann, ""))
	wantCode(t, err, "DAILY_LIMIT")
	// back to the members' faces
	ownPatch(t, ann, gid, app.OwnGroupPatch{NoAvatar: ptr(true)})
	if v := groupPage(t, bob, gid); v.Group.Avatar != "" || len(v.Group.Faces) != 2 {
		t.Fatalf("without a picture of its own: %+v", v.Group)
	}
	if _, err := a.GroupImageFor(ctx, token, app.FileViewer{CustomerID: ann}, false); err == nil {
		t.Fatal("the old picture is gone")
	}
}

// The border with the stores' groups: nothing of a store's desk or of the
// platform's pages of fan groups reaches a group customers made, and the
// two kinds do not count into each other's numbers.
func TestOwnGroupBorder(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { r.JoinsPerDay, r.PerCustomer = 1, 1 })
	ownRules(t, func(r *app.OwnRules) { r.JoinsPerDay, r.MaxIn = 2, 2 })
	s := newStore(t, false)
	staff := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	fan, _, fanCode := newGroup(t, s, staff, app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	m, err := say(bob, gid, "只有群里的人看得到")
	noErr(t, err)

	// the store's desk
	desk, err := a.StoreGroups(ctx, s.branchID, staff)
	noErr(t, err)
	for _, g := range desk.Groups {
		if g.ID == gid {
			t.Fatal("an own group on a store's desk")
		}
	}
	_, err = a.GroupStaffSend(ctx, s.branchID, staff, gid, app.GroupSendIn{Kind: "text", Body: "商家来了"})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.StaffGroupImage(ctx, s.branchID, staff, gid, app.Upload{Data: tinyJPEG, By: app.UploadActor{Type: "user", ID: staff.ID}})
	wantCode(t, err, "NOT_FOUND")

	// the platform's pages of the stores' groups
	list, err := a.AdminGroups(ctx, app.AdminGroupFilter{})
	noErr(t, err)
	for _, g := range list {
		if g.ID == gid {
			t.Fatal("an own group among the stores' groups at the platform")
		}
	}
	_, err = a.AdminGroupOf(ctx, gid, 0)
	wantCode(t, err, "NOT_FOUND")
	for _, act := range []string{"dissolve", "staff_only", "pause"} {
		if err := a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: act, Note: "测试"}); err == nil {
			t.Fatalf("the platform's %s of fan groups reached an own group", act)
		}
	}
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, gid).Scan(&status))
	if status != "active" {
		t.Fatalf("the own group after the platform's fan actions: %s", status)
	}

	// an own group and what is said in it are reported by its members (owngroups_guard_test.go):
	// no store reports them, and nobody who is not in it
	stranger := old(t)
	for _, in := range []app.ReportIn{{Kind: "gmsg", ID: m.ID, Reason: "spam"}, {Kind: "group", ID: gid, Reason: "spam"}} {
		wantCode(t, a.Report(ctx, app.Reporter{BranchID: s.branchID}, in), "NOT_FOUND")
		wantCode(t, a.Report(ctx, app.Reporter{CustomerID: stranger}, in), "NOT_MEMBER")
	}
	wantCode(t, a.ReportInGroup(ctx, stranger, gid, app.GroupReportIn{Seq: m.Seq, Reason: "spam"}), "NOT_MEMBER")
	var cases int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE (target_kind='gmsg' AND target_id=$1) OR (target_kind='group' AND target_id=$2)`,
		m.ID, gid).Scan(&cases))
	if cases != 0 {
		t.Fatalf("cases of an own group: %d", cases)
	}

	// a store's code opens no own group, and a link no store's group
	if _, err := a.JoinGroup(ctx, old(t), app.GroupJoinIn{Code: ownLink(t, ann, gid), Source: "store"}); err == nil {
		t.Fatal("a link of an own group as a store's code")
	}
	_, err = a.JoinOwnGroup(ctx, old(t), app.OwnJoinIn{Code: fanCode})
	wantCode(t, err, "LINK_GONE")
	// what is an own group's alone answers nothing of a store's
	wantCode(t, a.UpdateOwnGroup(ctx, ann, fan, app.OwnGroupPatch{Name: ptr("改名")}), "NOT_FOUND")
	_, err = a.OwnGroupMembers(ctx, ann, fan)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OwnGroupLink(ctx, ann, fan)
	wantCode(t, err, "NOT_FOUND")
	wantCode(t, a.DissolveOwnGroup(ctx, ann, fan), "NOT_FOUND")
	wantCode(t, a.SetOwnNotify(ctx, ann, fan, "off"), "NOT_MEMBER")

	// each kind counts its own: one fan group a day and at a time, two own groups
	joinGroup(t, bob, fanCode)
	g2 := ownGroup(t, ann)
	comeIn(t, g2, ann, bob)
	cat := old(t)
	g3 := ownGroup(t, cat)
	_, err = a.JoinOwnGroup(ctx, bob, app.OwnJoinIn{Code: ownLink(t, cat, g3)})
	wantCode(t, err, "DAILY_LIMIT")
	_, err = say(bob, fan, "粉丝群照常")
	noErr(t, err)
	// in a store's group the contact rule still holds
	_, err = say(bob, fan, "加我微信 abc12345")
	wantCode(t, err, "CONTACT_FOUND")
	_, err = say(bob, gid, "加我微信 abc12345")
	noErr(t, err)
	// @ everyone is no customer's in a store's group
	fm, err := a.GroupSend(ctx, bob, fan, app.GroupSendIn{Kind: "text", Body: "大家好", AtAll: true, At: []string{handleOf(t, ann)}})
	if err == nil && (fm.AtAll || len(fm.Mentions) != 0) {
		t.Fatalf("a customer @-ed everyone in a store's group: %+v", fm)
	}

	// both kinds on one list, each with its own face
	mine, err := a.MyGroups(ctx, bob)
	noErr(t, err)
	kinds := map[int64]string{}
	for _, g := range mine {
		kinds[g.ID] = g.Kind
	}
	if kinds[gid] != "own" || kinds[g2] != "own" || kinds[fan] == "own" || len(mine) != 3 {
		t.Fatalf("the list: %v", kinds)
	}
	// leaving goes each kind's way
	noErr(t, a.LeaveGroup(ctx, bob, fan))
	noErr(t, a.LeaveGroup(ctx, bob, gid))
	if mine, err = a.MyGroups(ctx, bob); err != nil || len(mine) != 1 {
		t.Fatalf("after leaving two: %+v %v", mine, err)
	}
}
