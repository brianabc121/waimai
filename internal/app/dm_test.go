package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 群友私聊 (docs/USER_GROUP_DESIGN.md §21, dm.go): two members of one group
// write to each other in private. Who may begin, the few first messages,
// the switch, the block, a new account's day, the mute, the report.

func dmStart(t *testing.T, me, other int64) int64 {
	t.Helper()
	out, err := testApp.StartDM(context.Background(), me, handleOf(t, other))
	noErr(t, err)
	return out.ID
}

func dmSay(me, thread int64, body string) error {
	_, err := testApp.SendDM(context.Background(), me, thread, app.DealIn{Body: body})
	return err
}

func dmRowOf(t *testing.T, me, thread int64) *app.InboxRow {
	t.Helper()
	in, err := testApp.CustomerInbox(context.Background(), me, nil)
	noErr(t, err)
	for _, r := range in.Rows {
		if r.Kind == app.InboxDM && r.ID == thread {
			return r
		}
	}
	return nil
}

func cardOf(t *testing.T, me, other int64) *app.PersonCard {
	t.Helper()
	c, err := testApp.PersonCardOf(context.Background(), app.PostViewer{CustomerID: me}, handleOf(t, other), 0)
	noErr(t, err)
	return c
}

func dmSwitch(t *testing.T, who int64, on bool) {
	t.Helper()
	set := "none"
	if on {
		set = "mates"
	}
	_, err := testApp.SavePrivacy(context.Background(), who, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, DMWho: &set})
	noErr(t, err)
}

// Two in a group: one taps the other and writes, three messages at most
// until they answer; then the two talk on, in a group together or not.
func TestMemberChat(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)

	// the card says who can be written to: a group mate, not a stranger, not oneself
	if c := cardOf(t, ann, bob); c.DM == nil || !c.DM.Can {
		t.Fatalf("a group mate's card: %+v", c.DM)
	}
	if c := cardOf(t, cat, bob); c.DM != nil {
		t.Fatalf("a stranger's card: %+v", c.DM)
	}
	if c := cardOf(t, ann, ann); c.DM != nil {
		t.Fatalf("one's own card: %+v", c.DM)
	}
	_, err := a.StartDM(ctx, cat, handleOf(t, bob))
	wantCode(t, err, "DM_NO_GROUP")
	_, err = a.StartDM(ctx, ann, handleOf(t, ann))
	wantCode(t, err, "VALIDATION")
	_, err = a.StartDM(ctx, ann, "nobody-by-this-name")
	wantCode(t, err, "PERSON_NOT_FOUND")

	// one chat for the two, whoever opens it; nothing written, it is on nobody's list
	id := dmStart(t, ann, bob)
	if again, other := dmStart(t, ann, bob), dmStart(t, bob, ann); again != id || other != id {
		t.Fatalf("one chat for the pair: %d %d %d", id, again, other)
	}
	if dmRowOf(t, ann, id) != nil || dmRowOf(t, bob, id) != nil {
		t.Fatal("an empty chat is listed")
	}
	_, err = a.DMOf(ctx, cat, id, 0)
	wantCode(t, err, "DEAL_NOT_FOUND")
	wantCode(t, dmSay(cat, id, "hi"), "DEAL_NOT_FOUND")
	// the pages of listings' conversations do not know it
	_, err = a.ListingDealOf(ctx, ann, id, 0)
	wantCode(t, err, "DEAL_NOT_FOUND")

	v, err := a.DMOf(ctx, ann, id, 0)
	noErr(t, err)
	if v.Other.Handle != handleOf(t, bob) || v.Group == "" || v.GroupKind != "own" || v.Left != 3 || v.First != 3 || v.Wait != "" || len(v.Messages) != 0 {
		t.Fatalf("the chat before a word: %+v", v)
	}

	// three messages before an answer: a link and a number go through as in the group
	noErr(t, dmSay(ann, id, "你好，我是群里的小安"))
	noErr(t, dmSay(ann, id, "加我微信 wx_ann_2026 或者打 09171234567"))
	noErr(t, dmSay(ann, id, "看这个 https://example.com/menu"))
	wantCode(t, dmSay(ann, id, "在吗"), "DM_WAIT")
	if v, err = a.DMOf(ctx, ann, id, 0); err != nil || v.Left != 0 || v.Wait != "wait" || len(v.Messages) != 3 {
		t.Fatalf("after three: %+v %v", v, err)
	}
	for _, m := range v.Messages {
		if !m.Mine || len(m.Risk) != 0 || m.Kind != "text" {
			t.Fatalf("a message of hers: %+v", m)
		}
	}
	// the other reads them on their list and in the chat, with no warning under them
	row := dmRowOf(t, bob, id)
	if row == nil || row.Unread != 3 || !row.Red || row.DM.Other.Handle != handleOf(t, ann) || row.DM.LastSender != "them" || row.DM.LastText == "" {
		t.Fatalf("the other's row: %+v", row)
	}
	if mine := dmRowOf(t, ann, id); mine == nil || mine.Unread != 0 || mine.DM.LastSender != "me" {
		t.Fatalf("the writer's row: %+v", mine)
	}
	bv, err := a.DMOf(ctx, bob, id, 0)
	noErr(t, err)
	if bv.Left != -1 || bv.Wait != "" || len(bv.Messages) != 3 || bv.Messages[0].Mine || bv.Me != "other" {
		t.Fatalf("the other's chat: %+v", bv)
	}
	u, err := a.CustomerUnread(ctx, bob, nil)
	noErr(t, err)
	if u.DMs != 3 || u.Deals != 0 {
		t.Fatalf("the other's numbers: %+v", u)
	}
	// not a conversation of a listing or a job: their dot stays off
	if n, err := a.DealUnread(ctx, bob); err != nil || n != 0 {
		t.Fatalf("counted with the listings' conversations: %d %v", n, err)
	}
	// reading, pinning, typing and searching go by the chat's own kind
	_, err = a.ReadDeal(ctx, app.DealParty{CustomerID: bob}, id, 0)
	noErr(t, err)
	if row := dmRowOf(t, bob, id); row.Unread != 0 {
		t.Fatalf("read: %+v", row)
	}
	yes := true
	noErr(t, a.SetInboxPref(ctx, bob, app.InboxDM, id, app.InboxPrefIn{Pin: &yes}))
	if row := dmRowOf(t, bob, id); !row.Pinned {
		t.Fatalf("pinned: %+v", row)
	}
	wantCode(t, a.SetInboxPref(ctx, cat, app.InboxDM, id, app.InboxPrefIn{Pin: &yes}), "NOT_FOUND")
	noErr(t, a.CustomerTyping(ctx, bob, app.InboxDM, id))
	wantCode(t, a.CustomerTyping(ctx, cat, app.InboxDM, id), "DEAL_NOT_FOUND")
	found, err := a.FindInConvs(ctx, bob, app.ConvFind{Q: "小安"})
	noErr(t, err)
	if len(found.Hits) != 1 || found.Hits[0].Kind != app.InboxDM || found.Hits[0].ID != id {
		t.Fatalf("found: %+v", found.Hits)
	}
	if found, err = a.FindInConvs(ctx, bob, app.ConvFind{Type: "link", Kind: app.InboxDM, ID: id}); err != nil || len(found.Hits) != 1 {
		t.Fatalf("the links of the chat: %+v %v", found, err)
	}

	// they answer: the two talk on, and still do when one has left the group
	noErr(t, dmSay(bob, id, "你好呀"))
	for i := 0; i < 4; i++ {
		noErr(t, dmSay(ann, id, word("再说一句")))
	}
	if v, err = a.DMOf(ctx, ann, id, 0); err != nil || v.Left != -1 || v.Wait != "" {
		t.Fatalf("answered: %+v %v", v, err)
	}
	noErr(t, a.LeaveGroup(ctx, bob, gid))
	noErr(t, dmSay(ann, id, "你退群了也能聊"))
	noErr(t, dmSay(bob, id, "嗯"))
	if v, err = a.DMOf(ctx, bob, id, 0); err != nil || v.Group != "" || v.Wait != "" {
		t.Fatalf("out of the group: %+v %v", v, err)
	}
	// and the card still leads to the chat they have
	if c := cardOf(t, ann, bob); c.DM == nil || !c.DM.Can {
		t.Fatalf("the card of one written with: %+v", c.DM)
	}

	// kept half a year from its last message
	var days int
	noErr(t, a.DB.QueryRow(ctx, `SELECT extract(day FROM delete_at - now())::int FROM deal_threads WHERE id=$1`, id).Scan(&days))
	if days < 178 || days > 180 {
		t.Fatalf("kept %d days", days)
	}

	inboxShaken(t, bob, app.InboxDM)
}

// What stops it: the switch, leaving before an answer, a block either way,
// the community's mute, a closed account.
func TestMemberChatStops(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat, dan, eve := old(t), old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat, dan, eve)

	// “谁能主动私聊我” nobody: the card says so and nobody begins; one begun waits
	p, err := a.PrivacyOf(ctx, bob)
	noErr(t, err)
	if p.DMWho == nil || *p.DMWho != "mates" || p.StrangersTell == nil || !*p.StrangersTell {
		t.Fatalf("group mates may, unless they say otherwise: %+v", p)
	}
	dmSwitch(t, bob, false)
	if c := cardOf(t, ann, bob); c.DM == nil || c.DM.Can || c.DM.Why != "off" {
		t.Fatalf("the card of one who turned it off: %+v", c.DM)
	}
	_, err = a.StartDM(ctx, ann, handleOf(t, bob))
	wantCode(t, err, "DM_OFF")
	// they may still write to others themselves
	bobAnn := dmStart(t, bob, ann)
	noErr(t, dmSay(bob, bobAnn, "我先找你"))
	// and the one written to answers, whatever the writer's switch
	noErr(t, dmSay(ann, bobAnn, "好的"))
	dmSwitch(t, bob, true)
	annCat := dmStart(t, ann, cat)
	noErr(t, dmSay(ann, annCat, "在吗"))
	dmSwitch(t, cat, false)
	wantCode(t, dmSay(ann, annCat, "看到回我"), "DM_OFF")
	if v, err := a.DMOf(ctx, ann, annCat, 0); err != nil || v.Wait != "off" || v.Left != 2 {
		t.Fatalf("waiting on a switch: %+v %v", v, err)
	}
	// left out of a change, the switch stays
	_, err = a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "all"})
	noErr(t, err)
	if p, err = a.PrivacyOf(ctx, cat); err != nil || *p.DMWho != "none" {
		t.Fatalf("the switch stays off: %+v %v", p, err)
	}
	dmSwitch(t, cat, true)
	noErr(t, dmSay(ann, annCat, "看到回我"))

	// no longer in a group together before an answer: no more
	annDan := dmStart(t, ann, dan)
	noErr(t, dmSay(ann, annDan, "你好"))
	noErr(t, a.LeaveGroup(ctx, dan, gid))
	wantCode(t, dmSay(ann, annDan, "还在吗"), "DM_NO_GROUP")
	if v, err := a.DMOf(ctx, ann, annDan, 0); err != nil || v.Wait != "no_group" {
		t.Fatalf("not in a group together: %+v %v", v, err)
	}
	if c := cardOf(t, eve, dan); c.DM != nil {
		t.Fatalf("the card of one who left: %+v", c.DM)
	}
	// the one written to may answer all the same, and then the two talk on
	noErr(t, dmSay(dan, annDan, "我退群了，有事这里说"))
	noErr(t, dmSay(ann, annDan, "好"))

	// a block is the person's, the same as on their card: both ways
	annEve := dmStart(t, ann, eve)
	noErr(t, dmSay(ann, annEve, "你好"))
	noErr(t, a.BlockDM(ctx, eve, annEve, true))
	wantCode(t, dmSay(ann, annEve, "?"), "DEAL_BLOCKED")
	wantCode(t, dmSay(eve, annEve, "?"), "DEAL_YOU_BLOCKED")
	if v, err := a.DMOf(ctx, eve, annEve, 0); err != nil || !v.Blocked || v.BlockedMe {
		t.Fatalf("the one who blocked: %+v %v", v, err)
	}
	if v, err := a.DMOf(ctx, ann, annEve, 0); err != nil || v.Blocked || !v.BlockedMe {
		t.Fatalf("the one blocked: %+v %v", v, err)
	}
	// a stranger's, blocked, is on no list (contacts_test.go); one they had
	// taken stays, and says so
	if row := dmRowOf(t, eve, annEve); row != nil {
		t.Fatalf("the row of a stranger blocked: %+v", row)
	}
	noErr(t, a.TakeDM(ctx, eve, annEve))
	if row := dmRowOf(t, eve, annEve); row == nil || !row.DM.Blocked {
		t.Fatalf("the row of one blocked: %+v", row)
	}
	list, err := a.Blocks(ctx, eve)
	noErr(t, err)
	if len(list.People) != 1 || list.People[0].Handle != handleOf(t, ann) {
		t.Fatalf("the block list: %+v", list.People)
	}
	if c := cardOf(t, ann, eve); c.DM != nil {
		t.Fatalf("the card of one who blocked the reader: %+v", c.DM)
	}
	// taken off on the card, it is off here
	noErr(t, a.Block(ctx, eve, handleOf(t, ann), false))
	noErr(t, dmSay(ann, annEve, "谢谢"))
	// a block from the card stops one that never began
	fay := old(t)
	comeIn(t, gid, ann, fay)
	noErr(t, a.Block(ctx, fay, handleOf(t, ann), true))
	_, err = a.StartDM(ctx, ann, handleOf(t, fay))
	wantCode(t, err, "PERSON_NOT_FOUND")

	// the community's mute holds in private too
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = now() + interval '1 day' WHERE customer_id=$1`, ann)
	noErr(t, err)
	wantCode(t, dmSay(ann, annCat, "?"), "MUTED")
	if v, err := a.DMOf(ctx, ann, annCat, 0); err != nil || v.Wait != "muted" {
		t.Fatalf("muted: %+v %v", v, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = NULL WHERE customer_id=$1`, ann)
	noErr(t, err)

	// a closed account is written to no more
	_, err = a.DB.Exec(ctx, `UPDATE customers SET closed_at = now() WHERE id=$1`, cat)
	noErr(t, err)
	wantCode(t, dmSay(ann, annCat, "?"), "DM_GONE")
	if v, err := a.DMOf(ctx, ann, annCat, 0); err != nil || v.Wait != "gone" {
		t.Fatalf("gone: %+v %v", v, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET closed_at = NULL WHERE id=$1`, cat)
	noErr(t, err)
}

// A new account writes first to so many people a day; one who wrote to
// them first does not count, nor do more words to the same person.
func TestMemberChatNewAccount(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.DMNewDay, r.NewbieMembers = 2, 50 })
	owner := old(t)
	gid := ownGroup(t, owner)
	nia := pal(t) // a day old, never ordered
	a1, a2, a3, a4 := old(t), old(t), old(t), old(t)
	comeIn(t, gid, owner, nia, a1, a2, a3, a4)

	t1, t2, t3, t4 := dmStart(t, nia, a1), dmStart(t, nia, a2), dmStart(t, nia, a3), dmStart(t, a4, nia)
	noErr(t, dmSay(nia, t1, "你好"))
	noErr(t, dmSay(nia, t1, "再说一句")) // the same person
	noErr(t, dmSay(nia, t2, "你好"))
	err := dmSay(nia, t3, "你好")
	wantCode(t, err, "DAILY_LIMIT")
	// answering one who wrote first is not a new person
	noErr(t, dmSay(a4, t4, "新来的你好"))
	noErr(t, dmSay(nia, t4, "你好你好"))
	wantCode(t, dmSay(nia, t3, "你好"), "DAILY_LIMIT")
	// the next day, or an account no longer new, writes on
	_, err = a.DB.Exec(ctx, `UPDATE deal_messages SET sent_at = sent_at - interval '25 hours' WHERE thread_id = $1`, t1)
	noErr(t, err)
	noErr(t, dmSay(nia, t3, "你好"))
	a5 := old(t)
	comeIn(t, gid, owner, a5)
	t5 := dmStart(t, nia, a5)
	wantCode(t, dmSay(nia, t5, "你好"), "DAILY_LIMIT")
	_, err = a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, nia)
	noErr(t, err)
	noErr(t, dmSay(nia, t5, "你好"))

	// the platform's two numbers are kept in their range
	admin := adminActor(t)
	bad := ownDefaults()
	bad.DMFirst = 0
	_, err = a.SaveOwnGroupRules(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")
}

// A message is reported: the platform reads what was reported, not the
// chat; taken down, both read a note in its place and its writer is told.
func TestMemberChatReport(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	admin := adminActor(t)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	id := dmStart(t, ann, bob)
	noErr(t, dmSay(ann, id, "第一句没什么"))
	noErr(t, dmSay(bob, id, "嗯"))
	noErr(t, dmSay(ann, id, "借我五千，明天还你"))
	noErr(t, dmSay(bob, id, "不借"))
	v, err := a.DMOf(ctx, bob, id, 0)
	noErr(t, err)
	bad := v.Messages[2]
	if bad.Mine || bad.Body != "借我五千，明天还你" {
		t.Fatalf("the third message: %+v", bad)
	}
	// one's own message is not reported, nor by someone outside
	wantCode(t, a.ReportHire(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "deal", ID: bad.ID, Reason: "scam"}), "NOT_FOUND")
	wantCode(t, a.ReportHire(ctx, app.Reporter{CustomerID: old(t)}, app.ReportIn{Kind: "deal", ID: bad.ID, Reason: "scam"}), "NOT_FOUND")
	noErr(t, a.ReportHire(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "deal", ID: bad.ID, Reason: "scam", Note: "借钱"}))
	caseID := openCaseOf(t, "deal", bad.ID)
	d, err := a.ModCaseDetail(ctx, caseID)
	noErr(t, err)
	if !d.Content.DM || d.Content.Body != bad.Body || len(d.Content.Thread) != 1 || d.Content.Thread[0].ID != bad.ID {
		t.Fatalf("the platform reads what was reported only: %+v", d.Content)
	}
	if len(d.ReportList) != 1 || d.ReportList[0].Reason != "scam" {
		t.Fatalf("the reports: %+v", d.ReportList)
	}
	// taken down with a mute: the community's, which holds here
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 4, MuteDays: 1}))
	if v, err = a.DMOf(ctx, bob, id, 0); err != nil || !v.Messages[2].Removed || v.Messages[2].Body != "" {
		t.Fatalf("taken down: %+v %v", v.Messages[2], err)
	}
	if keys := toldKeys(t, ann); !slices.Contains(keys, "community.removed") && !slices.Contains(keys, "community.removed.deal") {
		t.Fatalf("its writer is told: %v", keys)
	}
	wantCode(t, dmSay(ann, id, "?"), "MUTED")
	var market *string
	noErr(t, a.DB.QueryRow(ctx, `SELECT market_off_until::text FROM community_profiles WHERE customer_id=$1`, ann).Scan(&market))
	if market != nil {
		t.Fatalf("stopped in the market for a private message: %v", *market)
	}
}

// Two fans of one store's group write to each other the same way; the
// store's people are not customers and are not written to.
func TestMemberChatFanGroup(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	ownRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob, cat := old(t), old(t), old(t)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)

	if c := cardOf(t, ann, bob); c.DM == nil || !c.DM.Can {
		t.Fatalf("a fan's card: %+v", c.DM)
	}
	_, err := a.StartDM(ctx, cat, handleOf(t, bob))
	wantCode(t, err, "DM_NO_GROUP")
	id := dmStart(t, ann, bob)
	noErr(t, dmSay(ann, id, "你也喜欢这家店吗"))
	v, err := a.DMOf(ctx, bob, id, 0)
	noErr(t, err)
	if v.GroupKind != "fan" || v.Group == "" || len(v.Messages) != 1 {
		t.Fatalf("met in the store's group: %+v", v)
	}
	noErr(t, dmSay(bob, id, "喜欢"))
	// the group closed, the two who answered each other talk on
	noErr(t, a.DissolveGroup(ctx, s.branchID, owner, gid))
	noErr(t, dmSay(ann, id, "群没了也能聊"))
}
