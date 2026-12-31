package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Groups customers make themselves, what guards them (docs/USER_GROUP_DESIGN.md
// §9, §10): reports, the brakes, the same thing sent to group after group,
// and the platform's hand. Nothing reads a message for contacts or links
// (brian, 2026-12-23).

// keysOf are the keys of what the customer was told, the newest first.
func toldKeys(t *testing.T, customerID int64) []string {
	t.Helper()
	msgs, _, err := testApp.MyMessages(context.Background(), customerID, 0)
	noErr(t, err)
	var out []string
	for _, m := range msgs {
		out = append(out, m.Key)
	}
	return out
}

func openCaseOf(t *testing.T, kind string, id int64) int64 {
	t.Helper()
	var cid int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM moderation_cases WHERE target_kind=$1 AND target_id=$2 AND status='open'`, kind, id).Scan(&cid))
	return cid
}

func joinState(t *testing.T, code string, who int64) *app.OwnJoinInfo {
	t.Helper()
	info, err := testApp.OwnJoinInfoOf(context.Background(), code, who)
	noErr(t, err)
	return info
}

// Reports (ZQ22–ZQ24): a member reports a message or the group, one who
// looks at the page of a link reports the group; three people fold a
// message; enough of them stop the group taking people in until the platform
// has looked; the platform keeps, takes down, closes, and gives back.
func TestOwnGroupReports(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	// the group stops at 5 reporters whatever its size, so that folding is seen apart
	ownRules(t, func(r *app.OwnRules) { r.StopPct = 100 })
	admin := adminActor(t)
	ann, bob, cat, dan, eve, fay := old(t), old(t), old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat, dan, eve, fay)
	code := ownLink(t, ann, gid)

	bad, err := say(bob, gid, "加我看片，私聊发你")
	noErr(t, err)
	// its writer does not report it; the first two reports leave it out
	wantCode(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "sexual"}), "VALIDATION")
	noErr(t, a.ReportInGroup(ctx, cat, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "sexual"}))
	noErr(t, a.ReportInGroup(ctx, cat, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "spam"})) // once is enough
	noErr(t, a.ReportInGroup(ctx, dan, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "sexual"}))
	if st := msgStatus(t, bad.ID); st != "published" {
		t.Fatalf("after two people: %s", st)
	}
	// the third folds it: the group reads that it waits for the platform
	noErr(t, a.ReportInGroup(ctx, eve, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "spam"}))
	if st := msgStatus(t, bad.ID); st != "folded" {
		t.Fatalf("after three people: %s", st)
	}
	if got := seesMsg(groupPage(t, fay, gid), bad.ID); got == nil || got.Kind != "deleted" || got.DeletedBy != "reported" || got.Body != "" {
		t.Fatalf("the group reads that it waits for the platform: %+v", got)
	}
	if got := seesMsg(groupPage(t, bob, gid), bad.ID); got == nil || got.Kind != "text" || got.Status != "folded" || got.Body == "" {
		t.Fatalf("its writer still reads it: %+v", got)
	}
	news, err := a.GroupNews(ctx, fay, gid, bad.Seq, "zh")
	noErr(t, err)
	if !slices.Contains(news.Folded, bad.Seq) || !slices.Contains(news.Gone, bad.Seq) {
		t.Fatalf("a page that had it is told: %+v", news)
	}
	// the platform's queue shows the message, and nothing around it
	caseID := openCaseOf(t, "gmsg", bad.ID)
	detail, err := a.ModCaseDetail(ctx, caseID)
	noErr(t, err)
	if c := detail.Content; c == nil || !c.Own || c.GroupID != gid || !strings.Contains(c.Body, "私聊") || len(c.Around) != 0 || c.Seq != bad.Seq || c.Store != "" {
		t.Fatalf("the case's content: %+v", detail.Content)
	}
	if len(detail.ReportList) != 3 {
		t.Fatalf("its reports: %+v", detail.ReportList)
	}
	// nothing wrong: it is back, its writer and those who reported are told
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "keep"}))
	if st := msgStatus(t, bad.ID); st != "published" {
		t.Fatalf("kept: %s", st)
	}
	if !slices.Contains(toldKeys(t, bob), "community.restored") || !slices.Contains(toldKeys(t, cat), "community.report_kept") {
		t.Fatalf("told: writer %v, reporter %v", toldKeys(t, bob), toldKeys(t, cat))
	}

	// taken down: gone for the group, counted against its writer, who is told and muted for a day
	worse, err := say(bob, gid, "刷单返现日结三百，加群")
	noErr(t, err)
	noErr(t, a.ReportInGroup(ctx, cat, gid, app.GroupReportIn{Seq: worse.Seq, Reason: "scam"}))
	noErr(t, a.DecideCase(ctx, admin, openCaseOf(t, "gmsg", worse.ID), app.DecideIn{Decision: "remove", Rule: 3, MuteDays: 1}))
	if st := msgStatus(t, worse.ID); st != "removed" {
		t.Fatalf("removed: %s", st)
	}
	if k := toldKeys(t, bob); !slices.Contains(k, "community.removed.gmsg") || !slices.Contains(k, "community.muted") {
		t.Fatalf("the writer is told: %v", k)
	}
	_, err = say(bob, gid, "还能说话吗")
	wantCode(t, err, "GROUP_CANT_SPEAK")

	// the group itself: its members report it, and one who looks at a link's page without coming in
	zed, yan := old(t), old(t)
	for _, who := range []int64{cat, dan, eve} {
		noErr(t, a.ReportInGroup(ctx, who, gid, app.GroupReportIn{Reason: "scam", Note: "群主拉人投资"}))
	}
	noErr(t, a.ReportOwnByLink(ctx, zed, code, "scam", ""))
	wantCode(t, a.ReportOwnByLink(ctx, zed, "nosuchcode12", "scam", ""), "NOT_FOUND")
	wantCode(t, a.ReportInGroup(ctx, ann, gid, app.GroupReportIn{Reason: "scam"}), "VALIDATION") // its owner
	if info := joinState(t, code, yan); info.State != "ok" || info.Group == nil || !info.Group.Reported {
		t.Fatalf("four reporters: the page warns and still lets in: %+v %+v", info, info.Group)
	}
	// the fifth person within the week: nobody comes in until the platform has looked (ZQ24)
	noErr(t, a.ReportOwnByLink(ctx, yan, code, "fake", ""))
	if info := joinState(t, code, yan); info.State != "nojoin" || info.Group == nil {
		t.Fatalf("five reporters: %+v", info)
	}
	_, err = a.JoinOwnGroup(ctx, yan, app.OwnJoinIn{Code: code})
	wantCode(t, err, "GROUP_NO_JOIN")
	if !slices.Contains(toldKeys(t, ann), "own.joins_off") {
		t.Fatalf("the owner is told: %v", toldKeys(t, ann))
	}
	if v := groupPage(t, ann, gid); v.Own == nil || v.Own.NoJoin != "reports" {
		t.Fatalf("the owner's page: %+v", v.Own)
	}
	_, err = say(cat, gid, "群里照常聊")
	noErr(t, err)
	var priority int
	groupCase := openCaseOf(t, "group", gid)
	noErr(t, a.DB.QueryRow(ctx, `SELECT priority FROM moderation_cases WHERE id=$1`, groupCase).Scan(&priority))
	if priority != 1 {
		t.Fatalf("the group goes to the front of the queue: %d", priority)
	}
	// the platform finds nothing wrong: people come in again, and the reports settled do not stop it anew
	noErr(t, a.DecideCase(ctx, admin, groupCase, app.DecideIn{Decision: "keep"}))
	if info := joinState(t, code, yan); info.State != "ok" || info.Group.Reported {
		t.Fatalf("kept: %+v %+v", info, info.Group)
	}
	if !slices.Contains(toldKeys(t, ann), "own.joins_on") {
		t.Fatalf("the owner is told it is open: %v", toldKeys(t, ann))
	}
	noErr(t, a.ReportInGroup(ctx, fay, gid, app.GroupReportIn{Reason: "spam"}))
	if info := joinState(t, code, yan); info.State != "ok" {
		t.Fatalf("one report after the platform looked: %+v", info)
	}

	// closed by the platform: everyone is out and told, its owner with the rule and how to appeal
	noErr(t, a.DecideCase(ctx, admin, openCaseOf(t, "group", gid), app.DecideIn{Decision: "remove", Rule: 3}))
	var status, how string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, dissolved_how FROM chat_groups WHERE id=$1`, gid).Scan(&status, &how))
	if status != "dissolved" || how != "platform" {
		t.Fatalf("closed: %s %s", status, how)
	}
	if mg := mineIn(t, cat, gid); mg == nil || mg.Status != "dissolved" {
		t.Fatalf("a member's list after the platform closed it: %+v", mg)
	}
	if !slices.Contains(toldKeys(t, cat), "own.dissolved") || slices.Contains(toldKeys(t, ann), "own.dissolved") ||
		!slices.Contains(toldKeys(t, ann), "community.removed.group") {
		t.Fatalf("told: member %v, owner %v", toldKeys(t, cat), toldKeys(t, ann))
	}
	if info := joinState(t, code, yan); info.State != "gone" || info.Group != nil {
		t.Fatalf("its link after: %+v", info)
	}
	// its owner appeals and is right: the group is back with its people, hers still
	acts, err := a.MyCommunityActions(ctx, ann)
	noErr(t, err)
	var act *app.ModAction
	for i := range acts {
		if acts[i].Target == "group" && acts[i].TargetID == gid {
			act = &acts[i]
		}
	}
	if act == nil || act.Kind != "remove" || act.Rule != 3 || strings.Contains(act.Excerpt, "\n") {
		t.Fatalf("the owner's record: %+v", acts)
	}
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, act.ID, app.AppealIn{Text: "我们是饭搭子群，没有拉人投资"}))
	noErr(t, a.DecideAppeal(ctx, admin, act.ID, app.AppealDecision{Overturn: true}))
	v := groupPage(t, cat, gid)
	if v.Group.Status != "active" || !v.Me.Member || !v.Me.CanSend || v.Own == nil || v.Own.Owner.Handle != handleOf(t, ann) || v.Group.Members != 6 {
		t.Fatalf("given back: %+v me %+v own %+v", v.Group, v.Me, v.Own)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, dissolved_how FROM chat_groups WHERE id=$1`, gid).Scan(&status, &how))
	if status != "active" || how != "" {
		t.Fatalf("given back: %s %q", status, how)
	}
	// the old links died with it; a member's next is a new one
	if next := ownLink(t, ann, gid); next == code {
		t.Fatal("the link of a group given back is the old one")
	}
}

// One whose groups the platform closed (ZQ25): after two, none for 30 days;
// after a third, none for good. And one the platform itself keeps from it.
func TestOwnGroupBlocks(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	admin := adminActor(t)
	ann := old(t)
	g1, g2, g3 := ownGroup(t, ann), ownGroup(t, ann), ownGroup(t, ann)
	wantCode(t, a.ActOnOwnGroup(ctx, admin, g1, app.AdminOwnAction{Action: "dissolve", Note: "诈骗群"}), "VALIDATION") // which rule
	wantCode(t, a.ActOnOwnGroup(ctx, admin, g1, app.AdminOwnAction{Action: "dissolve", Rule: 3}), "VALIDATION")     // and why
	noErr(t, a.ActOnOwnGroup(ctx, admin, g1, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "诈骗群"}))
	wantCode(t, a.ActOnOwnGroup(ctx, admin, g1, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "诈骗群"}), "GROUP_STATE")
	q, err := a.OwnGroupQuota(ctx, ann, "")
	noErr(t, err)
	if q.Why != "" {
		t.Fatalf("one group closed: %+v", q)
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, g2, app.AdminOwnAction{Action: "dissolve", Rule: 5, Note: "广告群"}))
	q, err = a.OwnGroupQuota(ctx, ann, "")
	noErr(t, err)
	if q.Why != "blocked" || q.BlockedUntil == nil {
		t.Fatalf("two groups closed: %+v", q)
	}
	if days := int(q.BlockedUntil.Sub(time.Now()).Hours()/24 + 0.5); days != 30 {
		t.Fatalf("for 30 days: %d", days)
	}
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: word("qun"), NotesOK: true, Anyway: true})
	wantCode(t, err, "GROUP_BLOCKED")
	// the days over, she makes one again; a third closed and it is for good
	_, err = a.DB.Exec(ctx, `UPDATE chat_groups SET dissolved_at = now() - interval '31 days' WHERE id = ANY($1)`, []int64{g1, g2})
	noErr(t, err)
	if q, err = a.OwnGroupQuota(ctx, ann, ""); err != nil || q.Why != "" {
		t.Fatalf("after the 30 days: %+v %v", q, err)
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, g3, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "又一个"}))
	if q, err = a.OwnGroupQuota(ctx, ann, ""); err != nil || q.Why != "blocked" || q.BlockedUntil != nil {
		t.Fatalf("three groups closed: %+v %v", q, err)
	}
	// a group given back no longer counts
	noErr(t, a.ActOnOwnGroup(ctx, admin, g3, app.AdminOwnAction{Action: "restore"}))
	if q, err = a.OwnGroupQuota(ctx, ann, ""); err != nil || q.Why != "" {
		t.Fatalf("one given back: %+v %v", q, err)
	}
	// each closing is a decision she can appeal, counted against her
	acts, err := a.MyCommunityActions(ctx, ann)
	noErr(t, err)
	if len(acts) != 3 {
		t.Fatalf("her record: %+v", acts)
	}

	// the platform's own word about one owner, and taking it back
	bob := old(t)
	gb := ownGroup(t, bob)
	wantCode(t, a.ActOnOwnGroup(ctx, admin, gb, app.AdminOwnAction{Action: "block_owner", Days: 7, Note: "反复建广告群"}), "VALIDATION")
	noErr(t, a.ActOnOwnGroup(ctx, admin, gb, app.AdminOwnAction{Action: "block_owner", Days: 30, Note: "反复建广告群"}))
	if q, err = a.OwnGroupQuota(ctx, bob, ""); err != nil || q.Why != "blocked" || q.BlockedUntil == nil {
		t.Fatalf("kept from it for 30 days: %+v %v", q, err)
	}
	if !slices.Contains(toldKeys(t, bob), "own.blocked") {
		t.Fatalf("he is told: %v", toldKeys(t, bob))
	}
	// the group he has stays his
	_, err = say(bob, gb, "老群照常")
	noErr(t, err)
	noErr(t, a.ActOnOwnGroup(ctx, admin, gb, app.AdminOwnAction{Action: "block_owner", Days: -1, Note: "又来"}))
	if q, err = a.OwnGroupQuota(ctx, bob, ""); err != nil || q.Why != "blocked" || q.BlockedUntil != nil {
		t.Fatalf("for good: %+v %v", q, err)
	}
	view, err := a.AdminOwnGroupOf(ctx, gb)
	noErr(t, err)
	if b := view.OwnerBlock; !b.Blocked || !b.Manual || b.Until != nil || b.Note != "又来" || b.Closed != 0 {
		t.Fatalf("the platform's page: %+v", b)
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gb, app.AdminOwnAction{Action: "unblock_owner"}))
	if q, err = a.OwnGroupQuota(ctx, bob, ""); err != nil || q.Why != "" {
		t.Fatalf("free again: %+v %v", q, err)
	}
}

// The brakes (ZQ17, ZQ20): a link by which new accounts pour in stops
// itself; one who comes into group after group asks at the next; the same
// words or picture to a third group within the hour are refused.
func TestOwnGroupBrakes(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.LinkNewHour, r.JoinsHour, r.NewbieMembers = 3, 2, 50 })
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	code := ownLink(t, bob, gid)
	join := func(who int64, code string) (*app.OwnJoined, error) {
		return a.JoinOwnGroup(ctx, who, app.OwnJoinIn{Code: code})
	}
	// accounts of a month by his link: any number
	for range 3 {
		_, err := join(old(t), code)
		noErr(t, err)
	}
	// the third new account within the hour stops the link
	for i := range 3 {
		out, err := join(pal(t), code)
		noErr(t, err)
		if out.GroupID != gid {
			t.Fatalf("new account %d: %+v", i, out)
		}
	}
	_, err := join(old(t), code)
	wantCode(t, err, "LINK_GONE")
	_, err = a.OwnGroupLink(ctx, bob, gid)
	wantCode(t, err, "LINK_STOPPED")
	if v := groupPage(t, bob, gid); v.Own == nil || !v.Own.LinkStopped {
		t.Fatalf("his page: %+v", v.Own)
	}
	if !slices.Contains(toldKeys(t, ann), "own.link_stopped") || slices.Contains(toldKeys(t, bob), "own.link_stopped") {
		t.Fatalf("the owner is told, not the member: %v %v", toldKeys(t, ann), toldKeys(t, bob))
	}
	members, err := a.OwnGroupMembers(ctx, ann, gid)
	noErr(t, err)
	stopped := 0
	for _, m := range members.Members {
		if m.LinkStopped {
			stopped++
			if m.Handle != handleOf(t, bob) {
				t.Fatalf("whose link was stopped: %+v", m)
			}
		}
	}
	if stopped != 1 {
		t.Fatalf("the list of members marks it: %d", stopped)
	}
	// a member does not open it again; the owner does, and his next link is a new one
	wantCode(t, a.ReopenOwnLink(ctx, bob, gid, handleOf(t, bob)), "ADMIN_ONLY")
	noErr(t, a.ReopenOwnLink(ctx, ann, gid, handleOf(t, bob)))
	if next := ownLink(t, bob, gid); next == code {
		t.Fatal("the link opened again is the stopped one")
	}
	// the owner's own, stopped, opens by asking for it
	annCode := ownLink(t, ann, gid)
	for range 3 {
		_, err := join(pal(t), annCode)
		noErr(t, err)
	}
	if next := ownLink(t, ann, gid); next == annCode {
		t.Fatal("the owner's stopped link is still her link")
	}

	// group after group within the hour: at the third he asks, though the group lets anyone in
	cat := old(t)
	g2, g3 := ownGroup(t, ann), ownGroup(t, old(t))
	comeIn(t, gid, ann, cat)
	comeIn(t, g2, ann, cat)
	var owner3 int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT owner_id FROM chat_groups WHERE id=$1`, g3).Scan(&owner3))
	out, err := join(cat, ownLink(t, owner3, g3))
	noErr(t, err)
	if !out.Pending || out.GroupID != 0 {
		t.Fatalf("the third group within the hour: %+v", out)
	}
	reqs, err := a.OwnGroupRequests(ctx, owner3, g3)
	noErr(t, err)
	if len(reqs) != 1 {
		t.Fatalf("its owner sees who waits: %+v", reqs)
	}
	noErr(t, a.DecideOwnRequest(ctx, owner3, g3, reqs[0].ID, true))
	if mineIn(t, cat, g3) == nil {
		t.Fatal("let in by the owner")
	}

	// the same words to a third group within the hour (ZQ20)
	line := "周五晚上七点老地方拼火锅，来的扣一"
	_, err = say(cat, gid, line)
	noErr(t, err)
	_, err = say(cat, gid, line) // again in the same group: the group's own matter
	noErr(t, err)
	_, err = say(cat, g2, "周五晚上七点 老地方拼火锅，来的扣一！")
	noErr(t, err)
	_, err = say(cat, g3, line)
	wantCode(t, err, "GROUP_FLOOD")
	_, err = say(cat, g3, "周六中午也行")
	noErr(t, err)
	// a few words anyone says anywhere are let be
	for _, g := range []int64{gid, g2, g3} {
		_, err = say(cat, g, "好的")
		noErr(t, err)
	}
	// the same picture
	pic := func(g int64, mark string) string {
		t.Helper()
		img, err := a.CustomerGroupImage(ctx, cat, g, app.Upload{Data: append(slices.Clone(tinyJPEG), []byte(mark)...), By: app.UploadActor{Type: "customer", ID: cat}})
		noErr(t, err)
		return img.Token
	}
	for _, g := range []int64{gid, g2} {
		_, err = a.GroupSend(ctx, cat, g, app.GroupSendIn{Kind: "image", Image: pic(g, "海报")})
		noErr(t, err)
	}
	_, err = a.GroupSend(ctx, cat, g3, app.GroupSendIn{Kind: "image", Image: pic(g3, "海报")})
	wantCode(t, err, "GROUP_FLOOD")
	_, err = a.GroupSend(ctx, cat, g3, app.GroupSendIn{Kind: "image", Image: pic(g3, "另一张")})
	noErr(t, err)
}

// The platform's pages of own groups (ZQ26, ZQ27): the list and its
// numbers, one group with what was reported of it, what is around a
// reported message, and what the platform does to a group.
func TestOwnGroupPlatform(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.StopPct = 100 })
	admin := adminActor(t)
	s := newStore(t, false)
	staff := userByLogin(t, s.ownerName)
	fan, _, _ := newGroup(t, s, staff, app.GroupIn{})
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat, dan)
	noErr(t, a.SetOwnRole(ctx, ann, gid, handleOf(t, bob), "admin"))
	for _, line := range []string{"早", "中午吃什么", "楼下新开了一家"} {
		_, err := say(cat, gid, line)
		noErr(t, err)
	}
	img, err := a.CustomerGroupImage(ctx, dan, gid, app.Upload{Data: slices.Clone(tinyJPEG), By: app.UploadActor{Type: "customer", ID: dan}})
	noErr(t, err)
	shot, err := a.GroupSend(ctx, dan, gid, app.GroupSendIn{Kind: "image", Image: img.Token})
	noErr(t, err)
	img2, err := a.CustomerGroupImage(ctx, dan, gid, app.Upload{Data: append(slices.Clone(tinyJPEG), 'x'), By: app.UploadActor{Type: "customer", ID: dan}})
	noErr(t, err)
	_, err = a.GroupSend(ctx, dan, gid, app.GroupSendIn{Kind: "image", Image: img2.Token})
	noErr(t, err)
	bad, err := say(dan, gid, "投资稳赚，私我")
	noErr(t, err)
	_, err = say(cat, gid, "别信")
	noErr(t, err)

	// nothing reported: the platform opens nothing said in it
	_, err = a.AdminOwnContext(ctx, gid, bad.Seq)
	wantCode(t, err, "NOT_REPORTED")
	for name, token := range map[string]string{"a picture": img.Token, "another": img2.Token} {
		_, err = a.GroupImageFor(ctx, token, app.FileViewer{Platform: true}, false)
		if err == nil {
			t.Fatalf("the platform opened %s nobody reported", name)
		}
	}
	noErr(t, a.ReportInGroup(ctx, cat, gid, app.GroupReportIn{Seq: bad.Seq, Reason: "scam", Note: "拉人投资"}))
	noErr(t, a.ReportInGroup(ctx, cat, gid, app.GroupReportIn{Seq: shot.Seq, Reason: "sexual"}))

	// the list and its numbers
	list, err := a.AdminOwnGroups(ctx, app.AdminOwnFilter{Pick: "reported"})
	noErr(t, err)
	var row *app.AdminOwnGroup
	for i := range list {
		if list[i].ID == fan {
			t.Fatal("a store's group among the own groups")
		}
		if list[i].ID == gid {
			row = &list[i]
		}
	}
	if row == nil || row.Reports != 2 || row.Cases != 2 || row.State != "active" || row.Members != 4 || row.OwnerID != ann || row.OwnerHandle != handleOf(t, ann) {
		t.Fatalf("the group in the list: %+v", row)
	}
	_, err = a.AdminOwnGroups(ctx, app.AdminOwnFilter{State: "nope"})
	wantCode(t, err, "VALIDATION")
	stats, err := a.AdminOwnStatsOf(ctx)
	noErr(t, err)
	if stats.NewToday < 1 || stats.Active < 1 || stats.Reports < 2 {
		t.Fatalf("the numbers: %+v", stats)
	}
	_, err = a.AdminOwnGroupOf(ctx, fan)
	wantCode(t, err, "NOT_FOUND")
	wantCode(t, a.ActOnOwnGroup(ctx, admin, fan, app.AdminOwnAction{Action: "pause", Note: "测试"}), "NOT_FOUND")

	// the group's page: who keeps it, what was reported (the messages themselves), its record
	view, err := a.AdminOwnGroupOf(ctx, gid)
	noErr(t, err)
	if len(view.Keepers) != 2 || view.Keepers[0].Role != "owner" || view.Keepers[0].CustomerID != ann || view.Keepers[1].Role != "admin" {
		t.Fatalf("its owner and admins: %+v", view.Keepers)
	}
	if len(view.Reports) != 2 {
		t.Fatalf("its reports: %+v", view.Reports)
	}
	var words, picture *app.AdminOwnReport
	for i := range view.Reports {
		switch view.Reports[i].Seq {
		case bad.Seq:
			words = &view.Reports[i]
		case shot.Seq:
			picture = &view.Reports[i]
		}
	}
	if words == nil || words.WhoHandle != handleOf(t, dan) || words.Body != "投资稳赚，私我" || words.Reason != "scam" || words.Note != "拉人投资" || words.CaseStatus != "open" || words.Kind != "gmsg" {
		t.Fatalf("the reported words: %+v", words)
	}
	if picture == nil || !strings.HasPrefix(picture.Image, "/api/v1/group-images/") {
		t.Fatalf("the reported picture: %+v", picture)
	}
	if !slices.ContainsFunc(view.Log, func(l app.GroupLogLine) bool { return l.Action == "promote" }) {
		t.Fatalf("its record: %+v", view.Log)
	}
	// the reported picture opens for the platform; the one beside it does not
	if _, err := a.GroupImageFor(ctx, img.Token, app.FileViewer{Platform: true}, false); err != nil {
		t.Fatalf("the platform opens the reported picture: %v", err)
	}
	if _, err := a.GroupImageFor(ctx, img2.Token, app.FileViewer{Platform: true}, false); err == nil {
		t.Fatal("the platform opened a picture nobody reported")
	}
	if _, err := a.GroupImageFor(ctx, img.Token, app.FileViewer{Staff: staff}, false); err == nil {
		t.Fatal("a store opened an own group's picture")
	}
	// around the reported message: the words, a picture only named
	around, err := a.AdminOwnContext(ctx, gid, bad.Seq)
	noErr(t, err)
	var this, pics, after int
	for _, m := range around {
		if m.This {
			this++
		}
		if m.Body == "[图片]" {
			pics++
		}
		if m.Body == "别信" {
			after++
		}
		if m.Kind == "sys" {
			t.Fatalf("a grey line around: %+v", m)
		}
	}
	if this != 1 || pics != 2 || after != 1 || len(around) != 7 {
		t.Fatalf("around the message: %+v", around)
	}
	_, err = a.AdminOwnContext(ctx, fan, 1)
	wantCode(t, err, "NOT_FOUND")

	// stopping it taking people in, and letting it again
	code := ownLink(t, ann, gid)
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "joins_off", Note: "核实中"}))
	wantCode(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "joins_off", Note: "核实中"}), "GROUP_STATE")
	if info := joinState(t, code, 0); info.State != "nojoin" {
		t.Fatalf("stopped by the platform: %+v", info)
	}
	if v := groupPage(t, ann, gid); v.Own.NoJoin != "platform" {
		t.Fatalf("the owner's page: %+v", v.Own)
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "joins_on"}))
	if info := joinState(t, code, 0); info.State != "ok" {
		t.Fatalf("open again: %+v", info)
	}
	// paused: nobody speaks, nobody comes in; and on again
	wantCode(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "pause"}), "VALIDATION")
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "pause", Note: "处理举报"}))
	_, err = say(cat, gid, "还能说吗")
	wantCode(t, err, "GROUP_CANT_SPEAK")
	if info := joinState(t, code, 0); info.State != "paused" {
		t.Fatalf("paused: %+v", info)
	}
	if !slices.Contains(toldKeys(t, ann), "own.paused") || !slices.Contains(toldKeys(t, bob), "own.paused") || slices.Contains(toldKeys(t, cat), "own.paused") {
		t.Fatalf("the owner and the admin are told: %v %v %v", toldKeys(t, ann), toldKeys(t, bob), toldKeys(t, cat))
	}
	list, err = a.AdminOwnGroups(ctx, app.AdminOwnFilter{State: "paused"})
	noErr(t, err)
	if !slices.ContainsFunc(list, func(g app.AdminOwnGroup) bool { return g.ID == gid && g.Note == "处理举报" && g.How == "platform" }) {
		t.Fatalf("the paused groups: %+v", list)
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "resume"}))
	_, err = say(cat, gid, "又能说了")
	noErr(t, err)

	// taking someone out: out for good, and told; the owner taken out, the admin who came first has the group
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "remove_member", Handle: handleOf(t, dan), Note: "发诈骗信息"}))
	if v := groupPage(t, dan, gid); v.Me.Member || v.Me.CanSend {
		t.Fatalf("taken out: %+v", v.Me)
	}
	_, err = a.JoinOwnGroup(ctx, dan, app.OwnJoinIn{Code: code})
	wantCode(t, err, "GROUP_BANNED")
	if !slices.Contains(toldKeys(t, dan), "own.removed_by_platform") {
		t.Fatalf("he is told: %v", toldKeys(t, dan))
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "remove_member", Handle: handleOf(t, ann), Note: "群主本人违规"}))
	v := groupPage(t, cat, gid)
	if v.Own.Owner.Handle != handleOf(t, bob) || v.Group.Members != 2 {
		t.Fatalf("the group after its owner was taken out: owner %+v members %d", v.Own.Owner, v.Group.Members)
	}
	view, err = a.AdminOwnGroupOf(ctx, gid)
	noErr(t, err)
	if view.OwnerID != bob || !slices.ContainsFunc(view.Log, func(l app.GroupLogLine) bool { return l.Action == "ban" && l.Platform }) {
		t.Fatalf("the page after: owner %d log %+v", view.OwnerID, view.Log)
	}
	// the countries' switch lists where groups are
	countries, err := a.OwnGroupCountries(ctx)
	noErr(t, err)
	if !slices.ContainsFunc(countries, func(c app.OwnCountryRow) bool { return c.CountryCode == "PH" && c.Groups >= 1 && c.OwnMode != "" }) {
		t.Fatalf("the countries: %+v", countries)
	}
}
