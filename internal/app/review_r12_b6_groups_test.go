package app_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review R12 (main d70f746), the sixth batch: groups customers made, private
// chats, the brands' groups (docs/reviews/R12-d70f746.md §7.6).

// B48-2: the platform gave a group back: the reports before that count no
// more, so one more report does not stop it taking people in.
func TestReviewR12B6RestoredGroupStartsAnew(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.StopPct = 100 })
	admin := adminActor(t)
	ann := old(t)
	gid := ownGroup(t, ann)
	var who []int64
	for range 6 {
		who = append(who, old(t))
	}
	comeIn(t, gid, ann, who...)
	for _, c := range who[:4] {
		noErr(t, a.ReportInGroup(ctx, c, gid, app.GroupReportIn{Reason: "scam", Note: "拉人投资"}))
	}
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "诈骗群"}))
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "restore"}))
	noErr(t, a.ReportInGroup(ctx, who[4], gid, app.GroupReportIn{Reason: "scam", Note: "拉人投资"}))
	var paused *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT joins_paused_at FROM chat_groups WHERE id=$1`, gid).Scan(&paused))
	if paused != nil {
		t.Fatal("one report after it was given back stopped it: the four before still count")
	}
}

// B48-8, B48-20: one who asked to come in and closed their account is not
// let in, nor on the list; a request past its time lets nobody in, and the
// admin is told so.
func TestReviewR12B6RequestsThatAreOver(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	ownPatch(t, ann, gid, app.OwnGroupPatch{JoinApproval: ptr(true)})
	code := ownLink(t, ann, gid)
	for _, c := range []int64{bob, cat, dan} {
		out, err := a.JoinOwnGroup(ctx, c, app.OwnJoinIn{Code: code})
		noErr(t, err)
		if !out.Pending {
			t.Fatalf("asked: %+v", out)
		}
	}
	reqs, err := a.OwnGroupRequests(ctx, ann, gid)
	noErr(t, err)
	if len(reqs) != 3 {
		t.Fatalf("three ask: %+v", reqs)
	}
	// bob closes his account
	noErr(t, a.CloseAccount(ctx, bob, "注销"))
	left, err := a.OwnGroupRequests(ctx, ann, gid)
	noErr(t, err)
	if len(left) != 2 {
		t.Fatalf("who waits once one closed their account: %d, want 2", len(left))
	}
	wantCode(t, a.DecideOwnRequest(ctx, ann, gid, reqs[0].ID, true), "NOT_FOUND")
	// one kept pending by an account closed before this was written
	_, err = a.DB.Exec(ctx, `UPDATE group_join_requests SET status='pending' WHERE id=$1`, reqs[0].ID)
	noErr(t, err)
	wantCode(t, a.DecideOwnRequest(ctx, ann, gid, reqs[0].ID, true), "REQUEST_OVER")
	if inGroup(t, gid, bob) {
		t.Fatal("a closed account came in")
	}
	// cat's waited past the 48 hours while the page was open
	_, err = a.DB.Exec(ctx, `UPDATE group_join_requests SET created_at = now() - interval '49 hours' WHERE id=$1`, reqs[1].ID)
	noErr(t, err)
	wantCode(t, a.DecideOwnRequest(ctx, ann, gid, reqs[1].ID, true), "REQUEST_OVER")
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM group_join_requests WHERE id=$1`, reqs[1].ID).Scan(&st))
	if st != "expired" || inGroup(t, gid, cat) {
		t.Fatalf("over: %s, in the group %v", st, inGroup(t, gid, cat))
	}
	// dan's is in time
	noErr(t, a.DecideOwnRequest(ctx, ann, gid, reqs[2].ID, true))
	if !inGroup(t, gid, dan) {
		t.Fatal("dan is let in")
	}
}

// B48-10: the group of an owner muted for good goes to one who may speak:
// not to the admin muted for good before, nor to one who turned the
// community off; and nobody is offered it who may not look after it.
func TestReviewR12B6NextOwnerMaySpeak(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	admin := adminActor(t)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat, dan)
	noErr(t, a.SetOwnRole(ctx, ann, gid, handleOf(t, bob), "admin"))
	noErr(t, a.MuteCustomer(ctx, admin, bob, app.MuteIn{Days: -1, Rule: 3, Note: "多次广告"}))
	_, err := a.DB.Exec(ctx, `UPDATE community_profiles SET off_at = now() WHERE customer_id=$1`, cat)
	noErr(t, err)
	wantCode(t, a.OfferOwnGroup(ctx, ann, gid, handleOf(t, bob)), "CANNOT_OWN")
	wantCode(t, a.OfferOwnGroup(ctx, ann, gid, handleOf(t, cat)), "CANNOT_OWN")
	// offered while he could, muted for good before he said yes
	noErr(t, a.OfferOwnGroup(ctx, ann, gid, handleOf(t, dan)))
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = '9999-12-31' WHERE customer_id=$1`, dan)
	noErr(t, err)
	wantCode(t, a.AnswerOwnOffer(ctx, dan, gid, true), "CANNOT_OWN")
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = NULL WHERE customer_id=$1`, dan)
	noErr(t, err)

	noErr(t, a.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: -1, Rule: 3, Note: "多次广告"}))
	if st, _, owner := ownStatus(t, gid); st != "active" || owner != dan {
		t.Fatalf("the group is %s, its owner %d; want dan %d (ann %d, bob %d, cat %d)", st, owner, dan, ann, bob, cat)
	}
	// dan too: with nobody left who may look after it, it stays his
	noErr(t, a.MuteCustomer(ctx, admin, dan, app.MuteIn{Days: -1, Rule: 3, Note: "多次广告"}))
	if st, _, owner := ownStatus(t, gid); st != "active" || owner != dan {
		t.Fatalf("the group is %s, its owner %d; want it left to dan %d", st, owner, dan)
	}
}

// B48-9: a meetup's group is its host's alone: the host muted for good, it
// closes and those in it are told; it is not another's.
func TestReviewR12B6MeetupGroupOfAMutedHost(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := newMeetupCity(t)
	host, ann := meetupHost(t), old(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = ptr(true) })
	noErr(t, err)
	j, err := a.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	noErr(t, a.MuteCustomer(ctx, adminActor(t), host, app.MuteIn{Days: -1, Rule: 3, Note: "多次广告"}))
	st, how, owner := ownStatus(t, j.GroupID)
	if st != "dissolved" || how != "auto" || owner != host {
		t.Fatalf("the meetup's group: %s (%s), its owner %d; want closed, still of the host %d", st, how, owner, host)
	}
	if !slices.Contains(toldKeys(t, ann), "own.host_gone") {
		t.Fatalf("those in it are told: %v", toldKeys(t, ann))
	}
	var on bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT group_on FROM meetups WHERE id=$1`, m.ID).Scan(&on))
	if on {
		t.Fatal("the meetup still says it has a group")
	}
}

// B48-11, B48-12: a meetup's group given back is the meetup's again, with
// those who signed up meanwhile; not when the meetup has another one by
// now. A group its owner closed stays closed, also when an appeal about an
// earlier decision is right.
func TestReviewR12B6GivingGroupsBack(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := newMeetupCity(t)
	admin := adminActor(t)
	host, ann, bob := meetupHost(t), old(t), old(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = ptr(true) })
	noErr(t, err)
	_, err = a.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	gid := meetupPage(t, host, m.Code).GroupID
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "看错了"}))
	if p := meetupPage(t, host, m.Code); p.GroupOn {
		t.Fatal("closed by the platform: the meetup has no group")
	}
	_, err = a.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "restore"}))
	if p := meetupPage(t, host, m.Code); !p.GroupOn || p.GroupID != gid || !inGroup(t, gid, host) || !inGroup(t, gid, ann) || !inGroup(t, gid, bob) {
		t.Fatalf("given back: the meetup's group %v %d, host %v, ann %v, bob %v", p.GroupOn, p.GroupID, inGroup(t, gid, host), inGroup(t, gid, ann), inGroup(t, gid, bob))
	}
	// closed again, and the host opens another: the first does not come back
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "又看错了"}))
	_, err = a.DB.Exec(ctx, `UPDATE chat_groups SET dissolved_at = now() - interval '40 days' WHERE id=$1`, gid)
	noErr(t, err)
	noErr(t, a.SetMeetupGroup(ctx, host, m.ID, true))
	wantCode(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "restore"}), "GROUP_STATE")
	var live int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE meetup_id=$1 AND status='active'`, m.ID).Scan(&live))
	if live != 1 {
		t.Fatalf("%d groups of one meetup", live)
	}

	// closed by the platform, appealed, given back by the button, closed by its owner; then the appeal
	cat := old(t)
	g2 := ownGroup(t, cat)
	noErr(t, a.ActOnOwnGroup(ctx, admin, g2, app.AdminOwnAction{Action: "dissolve", Rule: 5, Note: "广告群"}))
	acts, err := a.MyCommunityActions(ctx, cat)
	noErr(t, err)
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: cat}, acts[0].ID, app.AppealIn{Text: "我们是街坊群"}))
	noErr(t, a.ActOnOwnGroup(ctx, admin, g2, app.AdminOwnAction{Action: "restore"}))
	noErr(t, a.DissolveOwnGroup(ctx, cat, g2))
	noErr(t, a.DecideAppeal(ctx, admin, acts[0].ID, app.AppealDecision{Overturn: true}))
	if st, how, _ := ownStatus(t, g2); st != "dissolved" || how != "owner" {
		t.Fatalf("closed by its owner, then an old appeal was right: %s (%s)", st, how)
	}
}

// B48-13: groups of meetups signed up for are not the day's own groups come
// into, nor the hour's that make one ask first.
func TestReviewR12B6MeetupGroupsAreNotJoins(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := newMeetupCity(t)
	ownRules(t, func(r *app.OwnRules) { r.JoinsPerDay, r.JoinsHour = 2, 2 })
	ann := old(t)
	for range 2 {
		m, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) { in.Group = ptr(true) })
		noErr(t, err)
		_, err = a.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	owner := old(t)
	gid := ownGroup(t, owner)
	out, err := a.JoinOwnGroup(ctx, ann, app.OwnJoinIn{Code: ownLink(t, owner, gid)})
	noErr(t, err)
	if out.Pending || out.GroupID != gid {
		t.Fatalf("two meetups' groups are none of today's two: %+v", out)
	}
}

// B48-14 (= B09…B23-6): the pictures and the voice messages of a group that
// closed are opened as long as it can be read, by those who were in it when
// it closed; not by one who left before, nor after the 30 days.
func TestReviewR12B6FilesOfAClosedGroup(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat)
	img, err := a.CustomerGroupImage(ctx, bob, gid, app.Upload{Data: tinyJPEG, By: app.UploadActor{Type: "customer", ID: bob}})
	noErr(t, err)
	_, err = a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "image", Image: img.Token})
	noErr(t, err)
	voice := uniq("vv")
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content)
		VALUES ($1, $2, $3, 'voice', 'audio/mp4', 4, 3, 'aaaa')`, voice, fmt.Sprintf("c_%d", bob), fmt.Sprintf("g_%d", gid))
	noErr(t, err)
	noErr(t, a.LeaveGroup(ctx, cat, gid))
	noErr(t, a.DissolveOwnGroup(ctx, ann, gid))
	opens := func(who int64) (bool, bool) {
		_, e1 := a.GroupImageFor(ctx, img.Token, app.FileViewer{CustomerID: who}, false)
		_, e2 := a.OpenChatMediaFor(ctx, voice, app.FileViewer{CustomerID: who})
		// (the recording is a stand-in, kept unsealed: past the door it says so)
		return e1 == nil, codeOf(e2) != "NOT_FOUND"
	}
	if p, v := opens(ann); !p || !v {
		t.Fatalf("in it when it closed: picture %v, voice %v", p, v)
	}
	if p, v := opens(cat); p || v {
		t.Fatalf("left before it closed: picture %v, voice %v", p, v)
	}
	_, err = a.DB.Exec(ctx, `UPDATE chat_groups SET dissolved_at = now() - interval '31 days' WHERE id=$1`, gid)
	noErr(t, err)
	if p, v := opens(ann); p || v {
		t.Fatalf("after 30 days: picture %v, voice %v", p, v)
	}
}

// B48-16: a new account that ate in and paid has ordered: it may make a
// second group.
func TestReviewR12B6DinedHasOrdered(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	s := newStore(t, false)
	ann, phone := customer(t)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	ownGroup(t, ann)
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: word("qun"), NotesOK: true, Anyway: true})
	if err == nil {
		t.Fatal("a new account that never ordered makes one group")
	}
	// one order, set down as eaten in and paid while this looks
	o, _ := levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 1})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET fulfillment_status='dined' WHERE id=$1 AND customer_id=$2`, o.ID, ann)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(ctx, `UPDATE orders SET fulfillment_status='delivered' WHERE id=$1`, o.ID)
		noErr(t, err)
	})
	_, err = a.CreateOwnGroup(ctx, ann, app.OwnGroupIn{Name: word("qun"), NotesOK: true, Anyway: true})
	noErr(t, err)
}

// B48-17: a private chat opened again with nothing said in it is not swept
// away while its first words are written.
func TestReviewR12B6EmptyChatOpenedAgain(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	d, err := a.StartDM(ctx, bob, handleOf(t, ann))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE deal_threads SET delete_at = now() + interval '1 second' WHERE id=$1`, d.ID)
	noErr(t, err)
	again, err := a.StartDM(ctx, bob, handleOf(t, ann))
	noErr(t, err)
	if again.ID != d.ID {
		t.Fatalf("another chat: %d, was %d", again.ID, d.ID)
	}
	var until time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT delete_at FROM deal_threads WHERE id=$1`, d.ID).Scan(&until))
	if left := time.Until(until); left < 23*time.Hour || left > 25*time.Hour {
		t.Fatalf("kept for %v, want a day", left)
	}
}

// B48-19: two polls sent at once do not both pass as the third.
func TestReviewR12B6PollsAtOnce(t *testing.T) {
	need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann := old(t)
	gid := ownGroup(t, ann)
	var who []int64
	for range 6 {
		who = append(who, old(t))
	}
	comeIn(t, gid, ann, who...)
	poll := func(c int64, q string) error {
		_, err := startPoll(c, gid, app.OwnPollIn{Question: q, Options: []app.OwnPollOptIn{{Text: "去"}, {Text: "不去"}}})
		return err
	}
	noErr(t, poll(ann, "周一聚餐去吗"))
	noErr(t, poll(ann, "周二聚餐去吗"))
	var wg sync.WaitGroup
	errs := make([]error, len(who))
	for i, c := range who {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = poll(c, fmt.Sprintf("第 %d 场去吗", i)) }()
	}
	wg.Wait()
	in := 0
	for _, err := range errs {
		if err == nil {
			in++
		}
	}
	if in != 1 {
		t.Fatalf("%d of six sent at once are the third poll, want one: %v", in, errs)
	}
}

// B48-21: one in more than a hundred groups has all of them on the list.
func TestReviewR12B6AllGroupsListed(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.MaxIn = 200 })
	ann, bob := old(t), old(t)
	_, err := a.DB.Exec(ctx, `WITH g AS (INSERT INTO chat_groups (kind, owner_id, name, intro, country_code, speak, slow_secs, members)
			SELECT 'own', $1, 'qun ' || n, '', 'PH', 'all', 0, 2 FROM generate_series(1, 130) n RETURNING id),
		o AS (INSERT INTO chat_group_members (group_id, customer_id, source, role) SELECT id, $1, 'create', 'owner' FROM g)
		INSERT INTO chat_group_members (group_id, customer_id, source, role) SELECT id, $2, 'link', 'member' FROM g`, ann, bob)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(ctx, `UPDATE chat_groups SET status='dissolved', dissolved_at=now() - interval '40 days', dissolved_how='auto', members=0 WHERE owner_id=$1`, ann)
		_, _ = a.DB.Exec(ctx, `UPDATE chat_group_members SET left_at=now(), left_how='dissolved' WHERE customer_id = ANY($1)`, []int64{ann, bob})
	})
	list, err := a.MyGroups(ctx, bob)
	noErr(t, err)
	if len(list) != 130 {
		t.Fatalf("%d groups on the list, in 130", len(list))
	}
}

// B09…B23-4, -5, -7, -10, -14: a store's meetup's group. The platform does
// not say it gave back what stays closed; a grey line is unread by nobody;
// its home offers no gift nor code; its people leaving by the clock stop no
// offers; and the platform reads no grey line around a message reported.
func TestReviewR12B6StoreMeetupGroup(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.BrakeMin = 3; r.BrakePct = 20 })
	c := newMeetupCity(t)
	s := c.s
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	fan, brandCode, _ := newGroup(t, s, owner, app.GroupIn{Speak: ptr("all")})
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 500, ValidDays: 7}))
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = ptr(true) })
	noErr(t, err)
	var gid int64
	var people []int64
	for range 5 {
		p := old(t)
		j, err := a.JoinMeetupGroup(ctx, p, m.ID, app.MeetupGroupIn{})
		noErr(t, err)
		gid = j.GroupID
		people = append(people, p)
	}
	home, err := a.GroupHomeOf(ctx, people[0], gid, "zh")
	noErr(t, err)
	if home.JoinGift != nil || home.Code != "" {
		t.Fatalf("its home: gift %+v, code %q; it has neither", home.JoinGift, home.Code)
	}

	// a grey line in the brand's own group: unread by nobody
	ann := old(t)
	joinGroup(t, ann, brandCode)
	msg := staffSay(t, s, owner, fan, app.GroupSendIn{Body: "今天有新鲜的虾"})
	if mg := mineIn(t, ann, fan); mg.Unread != 1 {
		t.Fatalf("one message of the store: %d unread", mg.Unread)
	}
	_, err = a.DB.Exec(ctx, `WITH g AS (UPDATE chat_groups SET last_seq = last_seq + 1 WHERE id=$1 RETURNING last_seq)
		INSERT INTO chat_group_messages (group_id, seq, author, kind, body, status) SELECT $1, last_seq, 'staff', 'sys', '{"t":"run_closed","x":"12"}', 'published' FROM g`, fan)
	noErr(t, err)
	if mg := mineIn(t, ann, fan); mg.Unread != 1 {
		t.Fatalf("a grey line after it: %d unread, want 1", mg.Unread)
	}
	bob := old(t)
	joinGroup(t, bob, brandCode)
	bad, err := say(bob, fan, "加我微信领红包")
	noErr(t, err)
	noErr(t, a.ReportInGroup(ctx, ann, fan, app.GroupReportIn{Seq: bad.Seq, Reason: "spam"}))
	detail, err := a.ModCaseDetail(ctx, openCaseOf(t, "gmsg", bad.ID))
	noErr(t, err)
	seqs := []int64{}
	for _, x := range detail.Content.Around {
		if x.Kind == "sys" {
			t.Fatalf("a grey line around it: %+v", x)
		}
		seqs = append(seqs, x.Seq)
	}
	if !slices.Contains(seqs, msg.Seq) || !slices.Contains(seqs, bad.Seq) {
		t.Fatalf("around it: %v, want %d and %d", seqs, msg.Seq, bad.Seq)
	}

	// four of five go: not for what was sent
	for _, p := range people[:4] {
		noErr(t, a.LeaveGroup(ctx, p, gid))
	}
	_, err = a.GroupBrake(ctx)
	noErr(t, err)
	var paused *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT offers_paused_until FROM chat_groups WHERE id=$1`, gid).Scan(&paused))
	if paused != nil {
		t.Fatal("people of a meetup's group going stopped its offers")
	}

	// closed by the platform: it does not come back, and nobody is told it did
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "dissolve", Note: "看错了"}))
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "restore"}), "GROUP_STATE")
	noErr(t, a.ActOnGroup(ctx, admin, fan, app.AdminGroupAction{Action: "dissolve", Note: "看错了"}))
	noErr(t, a.ActOnGroup(ctx, admin, fan, app.AdminGroupAction{Action: "restore"}))
}

// B09…B23-9, -11: a number whose codes never went out is tried again an
// hour later, not the day after; and such codes are none of those sent today.
func TestReviewR12B6CodesNeverSent(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	oldSMS, echo := a.SMS, a.OTPDevEcho
	down := &fakeSMS{fail: 1 << 30}
	a.SMS, a.OTPDevEcho = down, false
	t.Cleanup(func() { a.SMS, a.OTPDevEcho = oldSMS, echo })
	before, err := a.OTPSentToday(ctx)
	noErr(t, err)
	phone := freshPhone()
	for i := 0; i < app.OTPDailyPerPhone; i++ {
		_, err := a.RequestOTP(ctx, phone, "")
		wantCode(t, err, "SMS_FAILED")
	}
	_, err = a.RequestOTP(ctx, phone, "")
	wantCode(t, err, "OTP_DAILY_LIMIT")
	if n, err := a.OTPSentToday(ctx); err != nil || n != before {
		t.Fatalf("codes sent today: %d %v, want %d: none went out", n, err, before)
	}
	// the gateway is up again, an hour on
	down.fail = 0
	_, err = a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '61 minutes' WHERE phone=$1`, phone)
	noErr(t, err)
	_, err = a.RequestOTP(ctx, phone, "")
	noErr(t, err)
}

// B09…B23-12: the five minutes a taking back gives are given once. The time
// closes at 10:00: done 9:58 and taken back 9:59, it closes 10:04; done
// 10:03 and taken back 10:03, still 10:04.
func TestReviewR12B6TakenBackAgainAndAgain(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	_, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "收尾", Icon: "🌅", DaysKind: "daily",
		Anchor: "fixed", StartAt: "09:00", DueMin: 30, CloseMin: 30, GraceMin: 10,
		Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "关灯", Method: "tick"}}})
	noErr(t, err)
	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:01"), "收尾")
	if !r.ClosesAt.Equal(f.at(t, "10:00")) {
		t.Fatalf("closes %v", r.ClosesAt)
	}
	id := r.Marks[0].ID
	do := func(at string) {
		t.Helper()
		_, err := a.DoChecklistMark(ctx, f.waiter, id, app.CkMarkInput{}, f.at(t, at))
		noErr(t, err)
	}
	do("09:58")
	_, err = a.UndoChecklistMark(ctx, f.waiter, id, f.at(t, "09:59"))
	noErr(t, err)
	if r = runOf(t, f.mine(t, f.waiter, "09:59"), "收尾"); !r.ClosesAt.Equal(f.at(t, "10:04")) {
		t.Fatalf("taken back at 09:59: closes %v, want 10:04", r.ClosesAt)
	}
	do("10:03")
	_, err = a.UndoChecklistMark(ctx, f.waiter, id, f.at(t, "10:03"))
	noErr(t, err)
	if r = runOf(t, f.mine(t, f.waiter, "10:03"), "收尾"); !r.ClosesAt.Equal(f.at(t, "10:04")) {
		t.Fatalf("taken back again at 10:03: closes %v, want 10:04 still", r.ClosesAt)
	}
}

// B09…B23-13: a batch of the model service is not given up with its paid
// answers for want of a service to ask, however old.
func TestReviewR12B6BatchWaitsForAService(t *testing.T) {
	a, _ := poolStart(t, config.Config{})
	ctx := context.Background()
	a.DropGateway()
	ext := uniq("msgbatch_r12")
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO ai_batches (kind, line, external_id, model, items, status, created_at)
		VALUES ('echo', '1', $1, 'claude-haiku-5-5', '[]', 'sent', now() - interval '40 hours') RETURNING id`, ext).Scan(&id))
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM ai_batches WHERE id=$1`, id) })
	_, err := a.AIBatchPoll(ctx)
	noErr(t, err)
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM ai_batches WHERE id=$1`, id).Scan(&st))
	if st != "sent" {
		t.Fatalf("the batch is %s, want still out", st)
	}
}
