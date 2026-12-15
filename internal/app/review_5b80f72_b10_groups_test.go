package app_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 10: customer groups (B21).

// lockWaiters waits until n sessions of the database wait on a lock, so a
// test knows its requests are where it wants them.
func lockWaiters(t *testing.T, n int) {
	t.Helper()
	for range 200 {
		var c int
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&c))
		if c >= n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("not %d waiting on a lock", n)
}

// otherConn is a connection of its own, outside the app's pool.
func otherConn(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	noErr(t, err)
	t.Cleanup(p.Close)
	return p
}

// B21-2: saving the whole form with the notice as it was does not make it
// new for every member again, nor write that the notice changed.
func TestReviewB10NoticeKept(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	notice := "周末上新"
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{Notice: &notice})
	var at time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT notice_at FROM chat_groups WHERE id=$1`, gid).Scan(&at))
	logs := func(action string) int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_log WHERE group_id=$1 AND action=$2`, gid, action).Scan(&n))
		return n
	}
	notices := logs("notice")

	slow, welcome := 60, ""
	none, noneW := []app.CardRef{}, []app.CardRef{}
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{SlowSecs: &slow, Notice: &notice, NoticeCards: &none,
		Welcome: &welcome, WelcomeCards: &noneW}))
	var after time.Time
	var slowNow int
	noErr(t, a.DB.QueryRow(ctx, `SELECT notice_at, slow_secs FROM chat_groups WHERE id=$1`, gid).Scan(&after, &slowNow))
	if slowNow != 60 || !after.Equal(at) || logs("notice") != notices {
		t.Fatalf("only the slow mode changed: slow %d, notice at %v → %v, notice lines %d → %d", slowNow, at, after, notices, logs("notice"))
	}
	var detail []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT detail FROM chat_group_log WHERE group_id=$1 AND action='settings' ORDER BY id DESC LIMIT 1`, gid).Scan(&detail))
	var changed map[string]any
	noErr(t, json.Unmarshal(detail, &changed))
	if _, ok := changed["welcome"]; ok {
		t.Fatalf("the welcome did not change: %s", detail)
	}
	// a real change still counts
	other := "下周上新"
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Notice: &other, NoticeCards: &none}))
	if logs("notice") != notices+1 {
		t.Fatal("a new notice is written")
	}
}

// B21-3: a message the store deleted that was the group's last is not what
// the lists show of the group.
func TestReviewB10DeletedLastLine(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	bad, err := say(ann, gid, "这家店的老板是个骗子")
	noErr(t, err)
	noErr(t, a.StoreGroupDelete(ctx, s.branchID, owner, gid, bad.ID))
	mine, err := a.MyGroups(ctx, bob)
	noErr(t, err)
	if len(mine) != 1 || mine[0].LastKind != "deleted" || mine[0].LastText != "" {
		t.Fatalf("the list shows it gone: %+v", mine)
	}
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_sealed FROM chat_groups WHERE id=$1`, gid).Scan(&sealed))
	if sealed != nil {
		t.Fatal("its words are not kept for the list")
	}
}

// B21-5: a member's page open when the platform changes the country's
// rules reads itself again: the state changes.
func TestReviewB10CountryModeState(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='FJ' WHERE id=$1`, s.branchID)
	noErr(t, err)
	noErr(t, a.SetGroupCountry(ctx, admin, app.GroupCountry{CountryCode: "FJ", Mode: "open"}))
	t.Cleanup(func() {
		noErr(t, a.SetGroupCountry(context.Background(), admin, app.GroupCountry{CountryCode: "FJ", Mode: "open"}))
	})
	before, err := a.GroupNews(ctx, ann, gid, 0, "zh")
	noErr(t, err)
	noErr(t, a.SetGroupCountry(ctx, admin, app.GroupCountry{CountryCode: "FJ", Mode: "staff"}))
	after, err := a.GroupNews(ctx, ann, gid, 0, "zh")
	noErr(t, err)
	if before.State == after.State {
		t.Fatal("the page does not see the country's change")
	}
	noErr(t, a.SetGroupCountry(ctx, admin, app.GroupCountry{CountryCode: "FJ", Mode: "staff", LocalOnly: true}))
	last, err := a.GroupNews(ctx, ann, gid, 0, "zh")
	noErr(t, err)
	if last.State == after.State {
		t.Fatal("the page does not see the own numbers only rule")
	}
}

// B21-7: the days of the numbers are the store's days, across the clocks
// going back too.
func TestReviewB10StatsDaysDST(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{})
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='Europe/Berlin' WHERE id=$1`, s.branchID)
	noErr(t, err)
	// 00:30 on 28 October in Berlin (UTC+1 by then) is 23:30 UTC the day before
	ann, _ := customer(t)
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_group_log (group_id, customer_id, action, at) VALUES ($1, $2, 'join', '2026-10-27 23:30:00+00')`, gid, ann)
	noErr(t, err)
	st, err := a.GroupStatsOf(ctx, s.branchID, owner, app.GroupStatsIn{From: "2026-10-20", To: "2026-10-30"})
	noErr(t, err)
	var days []string
	joins := map[string]int{}
	for _, d := range st.Days {
		days = append(days, d.Day)
		joins[d.Day] = d.Joins
	}
	want := []string{"2026-10-20", "2026-10-21", "2026-10-22", "2026-10-23", "2026-10-24", "2026-10-25", "2026-10-26",
		"2026-10-27", "2026-10-28", "2026-10-29", "2026-10-30"}
	if !slices.Equal(days, want) {
		t.Fatalf("the store's days: %v", days)
	}
	if joins["2026-10-28"] != 1 || joins["2026-10-27"] != 0 {
		t.Fatalf("the join on the store's 28th: %v", joins)
	}
}

// B21-10: a vote waiting while the store ends the poll is not counted.
func TestReviewB10VoteAfterEnd(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	gid, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	voter, _ := customer(t)
	joinGroup(t, voter, brand)
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "poll", GroupIDs: []int64{gid}, Poll: &app.PerkPoll{Question: "吃什么", Hours: 2,
		Options: []app.PollOption{{Text: "面"}, {Text: "饭"}}}})

	// the store's end holds the poll while the vote comes in
	other := otherConn(t)
	tx, err := other.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `UPDATE group_perks SET status='ended', ends_at=least(ends_at, now()) WHERE id=$1`, out.PerkID)
	noErr(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := a.VoteGroupPoll(ctx, voter, out.PerkID, []int{0}, "zh")
		done <- err
	}()
	lockWaiters(t, 1)
	noErr(t, tx.Commit(ctx))
	wantCode(t, <-done, "POLL_ENDED")
	var votes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM group_poll_votes WHERE perk_id=$1`, out.PerkID).Scan(&votes))
	if votes != 0 {
		t.Fatalf("counted after the end: %d", votes)
	}
}

// B21-11: the staff's retry of a message still on its way gets that
// message, not an error.
func TestReviewB10StaffSendRetry(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{})
	// the group's row held: both sends are past their check for the client id
	other := otherConn(t)
	tx, err := other.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SELECT 1 FROM chat_groups WHERE id=$1 FOR UPDATE`, gid)
	noErr(t, err)
	type res struct {
		m   *app.GroupMsg
		err error
	}
	got := make(chan res, 2)
	for range 2 {
		go func() {
			m, err := a.GroupStaffSend(ctx, s.branchID, owner, gid, app.GroupSendIn{Kind: "text", Body: "今天营业到十点", ClientID: "c-retry-1"})
			got <- res{m, err}
		}()
	}
	lockWaiters(t, 2)
	noErr(t, tx.Commit(ctx))
	r1, r2 := <-got, <-got
	noErr(t, r1.err)
	noErr(t, r2.err)
	if r1.m.ID != r2.m.ID {
		t.Fatalf("one message: %d and %d", r1.m.ID, r2.m.ID)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND client_id='c-retry-1'`, gid).Scan(&n))
	if n != 1 {
		t.Fatalf("messages: %d", n)
	}
}

// B21-12: what would change nothing is refused, not told to the store and
// written in the audit.
func TestReviewB10PlatformNoOp(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{})
	audits := func(action string) int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action=$1 AND target_id=$2`, action, gid).Scan(&n))
		return n
	}
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "restore"}), "GROUP_STATE")
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "unpause"}), "GROUP_STATE")
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "open_up"}), "GROUP_STATE")
	if audits("group.restore") != 0 || audits("group.unpause") != 0 || audits("group.open_up") != 0 {
		t.Fatal("nothing done, nothing written")
	}
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "dissolve", Note: "违规"}))
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "pause", Days: 7}), "GROUP_STATE")
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "staff_only"}), "GROUP_STATE")
	wantCode(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "dissolve", Note: "违规"}), "GROUP_STATE")
	if audits("group.pause") != 0 || audits("group.staff_only") != 0 || audits("group.dissolve") != 1 {
		t.Fatal("a closed group is not paused")
	}
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "restore"}))
}

// B21-13: a message put back after an appeal and later deleted by its
// author reads as theirs, not the platform's.
func TestReviewB10RestoredMsgDeletedBy(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	m, err := say(ann, gid, "这家的面一般")
	noErr(t, err)
	noErr(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: m.Seq, Reason: "harass"}))
	var caseID, act int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='gmsg' AND target_id=$1 AND status='open'`, m.ID).Scan(&caseID))
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE target_id=$1 AND kind='remove' ORDER BY id DESC LIMIT 1`, m.ID).Scan(&act))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, act, app.AppealIn{Text: "只是说真话"}))
	noErr(t, a.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	var status, by string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, deleted_by FROM chat_group_messages WHERE id=$1`, m.ID).Scan(&status, &by))
	if status != "published" || by != "" {
		t.Fatalf("put back as it was: %s %q", status, by)
	}
	if x := seesMsg(groupPage(t, bob, gid), m.ID); x == nil || x.DeletedBy != "" {
		t.Fatalf("out again: %+v", x)
	}
}

// B21-14: a news card is not the store's to put in a notice: refused as
// such, not an error of the server.
func TestReviewB10NewsCardInNotice(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{})
	notice := "看看新闻"
	cards := []app.CardRef{{K: "news", ID: 1}}
	wantCode(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Notice: &notice, NoticeCards: &cards}), "GROUP_NO_NEWS")
	welcome := "欢迎"
	wantCode(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Welcome: &welcome, WelcomeCards: &cards}), "GROUP_NO_NEWS")
}

// B21-15: a poll's results go to its groups once.
func TestReviewB10PollResultOnce(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	gid, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	ann, _ := customer(t)
	joinGroup(t, ann, brand)
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "poll", GroupIDs: []int64{gid}, Poll: &app.PerkPoll{Question: "吃什么", Hours: 2,
		Options: []app.PollOption{{Text: "面"}, {Text: "饭"}}}})
	noErr(t, a.EndGroupPerk(ctx, s.branchID, owner, out.PerkID))
	before := len(groupPage(t, ann, gid).Messages)
	noErr(t, a.PostPollResult(ctx, s.branchID, owner, out.PerkID, "zh"))
	wantCode(t, a.PostPollResult(ctx, s.branchID, owner, out.PerkID, "zh"), "POLL_RESULT_SENT")
	if n := len(groupPage(t, ann, gid).Messages); n != before+1 {
		t.Fatalf("one results message: %d → %d", before, n)
	}
	ps, err := a.StoreGroupPerks(ctx, s.branchID, owner, 0, "zh")
	noErr(t, err)
	if len(ps) != 1 || !ps[0].ResultSent {
		t.Fatalf("the store sees it was sent: %+v", ps)
	}
}

// B21-16: banning one from a group they left tells the page of the group
// they were in.
func TestReviewB10BanTellsNowGroup(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	first, _, code1 := newGroup(t, s, owner, app.GroupIn{})
	name := "二群"
	second, _, code2 := newGroup(t, s, owner, app.GroupIn{Name: &name})
	ann := eater(t, s)
	joinGroup(t, ann, code1)
	_, err := a.JoinGroup(ctx, ann, app.GroupJoinIn{Code: code2, Source: "store", Move: true})
	noErr(t, err)
	if mine, _ := a.MyGroups(ctx, ann); len(mine) != 1 || mine[0].ID != second {
		t.Fatalf("moved to the second group: %+v", mine)
	}
	heard := hearGroups(t, second)
	noErr(t, a.BanGroupMember(ctx, s.branchID, owner, first, ann))
	if !heard(3 * time.Second) {
		t.Fatal("the second group's pages are not told")
	}
	if _, n := groupStatus(t, second); n != 0 {
		t.Fatalf("out of the second group: %d", n)
	}
}

// hearGroups listens as the live streams do for a group's events.
func hearGroups(t *testing.T, groupID int64) func(time.Duration) bool {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	noErr(t, err)
	_, err = conn.Exec(ctx, "LISTEN "+app.NotifyChannel)
	noErr(t, err)
	var mu sync.Mutex
	got := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			n, err := conn.WaitForNotification(ctx)
			if err != nil {
				return
			}
			var ev app.Event
			if json.Unmarshal([]byte(n.Payload), &ev) == nil && ev.GroupID == groupID {
				mu.Lock()
				got = true
				mu.Unlock()
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done; conn.Close(context.Background()) })
	return func(d time.Duration) bool {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			mu.Lock()
			g := got
			mu.Unlock()
			if g {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
}

// B21-17: one a member hid is not shown to them in another's quote either.
func TestReviewB10QuoteOfHidden(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	m, err := say(bob, gid, "老板今天有没有优惠")
	noErr(t, err)
	noErr(t, a.HideInGroup(ctx, ann, gid, m.Seq))
	reply := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "有的，第二份半价", ReplyTo: m.Seq})
	x := seesMsg(groupPage(t, ann, gid), reply.ID)
	if x == nil || x.Reply == nil || x.Reply.Name != "" || x.Reply.Text != "" || x.Reply.Kind != "deleted" {
		t.Fatalf("the quote of one hidden: %+v", x)
	}
	// the others still see whom it answers
	if y := seesMsg(groupPage(t, bob, gid), reply.ID); y == nil || y.Reply == nil || y.Reply.Text == "" {
		t.Fatalf("the quote for the others: %+v", y)
	}
}

// B21-19: an @ deleted in the wait before the push tells no one.
func TestReviewB10AlertAfterDelete(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	_, err := a.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, ann, uniq("push-token"))
	noErr(t, err)
	// what earlier tests left to do first: a job that reloads the keys
	// would put the real senders back
	noErr(t, a.RunJobs(ctx))
	web := &fakePush{}
	a.Push = map[string]app.PushSender{"web": web}
	defer func() { a.Push = nil }()
	tag := "grp-" + itoa(gid)
	pushes := func() int {
		return len(slices.DeleteFunc(web.take(), func(m app.PushMessage) bool { return m.Tag != tag }))
	}
	due := func() {
		_, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='group_alert' AND status='pending' AND (payload->>'group_id')::bigint=$1`, gid)
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
	}
	m := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "@你 的单好了", Mentions: []int64{ann}})
	noErr(t, a.StoreGroupDelete(ctx, s.branchID, owner, gid, m.ID))
	due()
	if n := pushes(); n != 0 {
		t.Fatalf("pushed for a deleted message: %d", n)
	}
	// one left out there still tells them
	staffSay(t, s, owner, gid, app.GroupSendIn{Body: "@你 再看看", Mentions: []int64{ann}})
	due()
	if n := pushes(); n != 1 {
		t.Fatalf("pushed for the one out: %d", n)
	}
}

// B21-20: a group coupon with no name or words shows its name in the lists.
func TestReviewB10PerkPreviewName(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	gid, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	ann, _ := customer(t)
	joinGroup(t, ann, brand)
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{gid}, Coupon: perkCoupon(500, nil)})
	mine, err := a.MyGroups(ctx, ann)
	noErr(t, err)
	if len(mine) != 1 || mine[0].LastText != "粉丝群专享券" {
		t.Fatalf("the list's line: %+v", mine)
	}
}

// B21-21: putting a closed group back keeps to the store's numbers.
func TestReviewB10RestoreWithinLimits(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	one, ten := 1, 10
	noErr(t, a.SetGroupStoreLimits(ctx, admin, s.branchID, app.GroupStoreLimits{MaxGroups: &one, MaxMembers: &ten}))
	old, _, _ := newGroup(t, s, owner, app.GroupIn{})
	noErr(t, a.ActOnGroup(ctx, admin, old, app.AdminGroupAction{Action: "dissolve", Note: "违规"}))
	name := "新群"
	newGroup(t, s, owner, app.GroupIn{Name: &name})
	wantCode(t, a.ActOnGroup(ctx, admin, old, app.AdminGroupAction{Action: "restore"}), "GROUP_LIMIT")
	var open int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE branch_id=$1 AND status='active'`, s.branchID).Scan(&open))
	if open != 1 {
		t.Fatalf("open groups: %d", open)
	}
}
