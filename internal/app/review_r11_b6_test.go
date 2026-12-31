package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Code review R11 (main 21f1e0c), batch 6: training, checklists, fan groups.

// B17a…B22a-1: a manual or an exam whose rules name someone who has left is
// still saved and copied: the old rule goes, the rest stays. Someone who was
// never the merchant's is refused as before.
func TestReviewR11B6RuleOfSomeoneGone(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "开店", Start: "steps"})
	noErr(t, err)
	in := again(m)
	in.Rules = []app.TrainingRule{{Target: "user", Ref: itoa(ts.cook.ID)}, {Target: "post", Ref: "station:" + itoa(ts.station)},
		{Target: "user", Ref: itoa(ts.packer.ID)}}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	for _, text := range []string{"上班先洗手", "围裙每天洗"} {
		_, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: text, Answer: []int{0}})
		noErr(t, err)
	}
	ein := examInput("上岗", app.ExamScope{Manual: 0, N: 2})
	ein.Rules = []app.TrainingRule{{Target: "user", Ref: itoa(ts.cook.ID)}, {Target: "all"}}
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, ein)
	noErr(t, err)

	// the cook leaves; the editor sends the rules back as they were kept
	noErr(t, a.DeleteStaff(ctx, bid, ts.cook.ID, ts.owner))
	m, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(m.Rules) != 3 {
		t.Fatalf("the rules kept: %+v", m.Rules)
	}
	in = again(m)
	in.Title = "开店（改了一个字）"
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if len(m.Rules) != 2 || m.Rules[0].Ref != "station:"+itoa(ts.station) || m.Rules[1].Ref != itoa(ts.packer.ID) || m.Title != in.Title {
		t.Fatalf("saved without the rule of the one gone: %q %+v", m.Title, m.Rules)
	}
	c, err := a.CopyTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if len(c.Rules) != 1 || c.Rules[0].Target != "all" {
		t.Fatalf("the copy's rules: %+v", c.Rules)
	}
	e, _, err = a.TrainingExamOf(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	ein.Rules, ein.Title = e.Rules, "上岗考"
	e, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, ein)
	noErr(t, err)
	if len(e.Rules) != 1 || e.Rules[0].Target != "all" {
		t.Fatalf("the exam's rules: %+v", e.Rules)
	}
	// one who was never the merchant's: refused
	other := newTrainingStore(t)
	in = again(m)
	in.Rules = append(in.Rules, app.TrainingRule{Target: "user", Ref: itoa(other.cook.ID)})
	_, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	wantCode(t, err, "VALIDATION")
}

// B17a…B22a-2: a notice whose words are taken away and whose card stays is
// still a notice.
func TestReviewR11B6NoticeOfCardsOnly(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	notice := "今晚八点抢券"
	cards := []app.CardRef{{K: "item", ID: s.chicken}}
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{Notice: &notice, NoticeCards: &cards})
	at := func() *time.Time {
		var at *time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT notice_at FROM chat_groups WHERE id=$1`, gid).Scan(&at))
		return at
	}
	if at() == nil {
		t.Fatal("a new notice has its time")
	}
	// the form as the page sends it: the words emptied, the cards as kept
	var kept []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT notice_cards FROM chat_groups WHERE id=$1`, gid).Scan(&kept))
	var same []app.CardRef
	noErr(t, json.Unmarshal(kept, &same))
	empty := ""
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Notice: &empty, NoticeCards: &same}))
	var words string
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT notice, jsonb_array_length(notice_cards) FROM chat_groups WHERE id=$1`, gid).Scan(&words, &n))
	if words != "" || n != 1 || at() == nil {
		t.Fatalf("the card is still the notice: words %q, cards %d, at %v", words, n, at())
	}
	// the card taken away too: no notice
	none := []app.CardRef{}
	noErr(t, a.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{Notice: &empty, NoticeCards: &none}))
	if at() != nil {
		t.Fatal("nothing left: no notice")
	}
}

// B17a…B22a-3: the group's last message taken down and put back after an
// appeal is the lists' last line again, not "deleted".
func TestReviewR11B6LastLineBackWithTheMessage(t *testing.T) {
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
	mine, err := a.MyGroups(ctx, bob)
	noErr(t, err)
	if len(mine) != 1 || mine[0].LastKind != "deleted" {
		t.Fatalf("taken down: %+v", mine)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE target_id=$1 AND kind='remove' ORDER BY id DESC LIMIT 1`, m.ID).Scan(&act))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, act, app.AppealIn{Text: "只是说真话"}))
	noErr(t, a.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	mine, err = a.MyGroups(ctx, bob)
	noErr(t, err)
	if len(mine) != 1 || mine[0].LastKind != "text" || mine[0].LastText != "这家的面一般" {
		t.Fatalf("out again, the last line with it: %+v", mine[0])
	}
	// not when something was said after it
	m2, err := say(ann, gid, "不过汤不错")
	noErr(t, err)
	_, err = say(bob, gid, "同意")
	noErr(t, err)
	noErr(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: m2.Seq, Reason: "harass"}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='gmsg' AND target_id=$1 AND status='open'`, m2.ID).Scan(&caseID))
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE target_id=$1 AND kind='remove' ORDER BY id DESC LIMIT 1`, m2.ID).Scan(&act))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, act, app.AppealIn{Text: "这句也没问题"}))
	noErr(t, a.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	mine, err = a.MyGroups(ctx, bob)
	noErr(t, err)
	if mine[0].LastText != "同意" {
		t.Fatalf("the last line is the last message's: %+v", mine[0])
	}
}

// B17a…B22a-4: an appeal upheld gives a closed group back also when the
// brand has since opened another in its place; the platform's own "restore"
// keeps to the number.
func TestReviewR11B6AppealGivesTheGroupBack(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	one, ten := 1, 10
	noErr(t, a.SetGroupStoreLimits(ctx, admin, s.branchID, app.GroupStoreLimits{MaxGroups: &one, MaxMembers: &ten}))
	old, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	noErr(t, a.ReportInGroup(ctx, ann, old, app.GroupReportIn{Reason: "scam"}))
	var caseID, act int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='group' AND target_id=$1 AND status='open'`, old).Scan(&caseID))
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 3}))
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, old).Scan(&status))
	if status != "dissolved" {
		t.Fatalf("the decision closes the group: %s", status)
	}
	name := "新群"
	newGroup(t, s, owner, app.GroupIn{Name: &name})
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE target_kind='group' AND target_id=$1 AND kind='remove' ORDER BY id DESC LIMIT 1`, old).Scan(&act))
	noErr(t, a.Appeal(ctx, app.Reporter{BranchID: s.branchID}, act, app.AppealIn{Text: "这个群没有问题"}))
	noErr(t, a.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	var open int
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, old).Scan(&status))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE branch_id=$1 AND status='active'`, s.branchID).Scan(&open))
	if status != "active" || open != 2 {
		t.Fatalf("given back: %s, %d open", status, open)
	}
	// over its number, the brand opens no new one
	third := "第三个"
	_, err := a.CreateGroup(ctx, s.branchID, owner, app.GroupIn{Name: &third})
	wantCode(t, err, "GROUP_LIMIT")
}

// B17a…B22a-5: an item taken back just after its time's own closing (kept
// open by its retest) can be done again; it is not swept as missed.
func TestReviewR11B6UndoPastTheClosing(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	high := 8.0
	_, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "冷柜", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 30, CloseMin: 30, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "温度", Method: "number", Unit: "°C", High: &high, Fixes: []string{"调低"}, RetestMin: 30}}})
	noErr(t, err)
	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:05"), "冷柜")
	closes := f.at(t, "10:00")
	if !r.ClosesAt.Equal(closes) {
		t.Fatalf("closes %v", r.ClosesAt)
	}
	// 09:59: a wrong number, out of range: a retest at 10:29 keeps the time open
	v, fix := 12.0, 0
	_, err = a.DoChecklistMark(ctx, f.waiter, r.Marks[0].ID, app.CkMarkInput{Value: &v, Fix: &fix}, f.at(t, "09:59"))
	noErr(t, err)
	// 10:00:30: taken back
	back := closes.Add(30 * time.Second)
	_, err = a.UndoChecklistMark(ctx, f.waiter, r.Marks[0].ID, back)
	noErr(t, err)
	_, err = a.CloseChecklistsAt(ctx, f.at(t, "10:01"))
	noErr(t, err)
	r, err = a.WorkChecklistRun(ctx, f.waiter, r.ID, "zh", f.at(t, "10:01"))
	noErr(t, err)
	if r.Status == "missed" || len(r.Marks) != 1 || r.Marks[0].Status != "todo" || !r.ClosesAt.Equal(back.Add(5*time.Minute)) {
		t.Fatalf("to do again until 10:05:30: %s, %+v, closes %v", r.Status, r.Marks, r.ClosesAt)
	}
	ok := 4.0
	_, err = a.DoChecklistMark(ctx, f.waiter, r.Marks[0].ID, app.CkMarkInput{Value: &ok}, f.at(t, "10:02"))
	noErr(t, err)
	r, err = a.WorkChecklistRun(ctx, f.waiter, r.ID, "zh", f.at(t, "10:02"))
	noErr(t, err)
	if r.Marks[0].Status != "done" {
		t.Fatalf("done again: %+v", r.Marks[0])
	}
}

// B17a…B22a-6: a good's manual back from the trash is on its good again;
// in the trash it does not fill the good's three, and it comes back on no
// good that has its three since.
func TestReviewR11B6ManualBackOnItsGood(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	sizedTea(t, ts)
	mk := func(title string) int64 {
		m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: title, Start: "steps"})
		noErr(t, err)
		return m.ID
	}
	on := func() []int64 {
		it, err := a.ItemTrainingManuals(ctx, ts.owner, bid, ts.tea, false)
		noErr(t, err)
		ids := []int64{}
		for _, m := range it.Manuals {
			ids = append(ids, m.ID)
		}
		return ids
	}
	card, err := a.CreateItemTrainingManual(ctx, ts.owner, bid, ts.tea, "")
	noErr(t, err)
	_, err = a.SetTrainingManualState(ctx, ts.owner, bid, card.ID, "delete")
	noErr(t, err)
	if len(on()) != 0 {
		t.Fatalf("in the trash it is on no good: %v", on())
	}
	back, err := a.SetTrainingManualState(ctx, ts.owner, bid, card.ID, "restore")
	noErr(t, err)
	if got := on(); len(got) != 1 || got[0] != card.ID || len(back.Goods) != 1 || back.Goods[0].ItemID != ts.tea {
		t.Fatalf("back on its good: %v, %+v", got, back.Goods)
	}
	// in the trash again: three others go on the good
	_, err = a.SetTrainingManualState(ctx, ts.owner, bid, card.ID, "delete")
	noErr(t, err)
	n1, n2, n3 := mk("一"), mk("二"), mk("三")
	_, err = a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.tea, []int64{n1, n2, n3})
	noErr(t, err)
	back, err = a.SetTrainingManualState(ctx, ts.owner, bid, card.ID, "restore")
	noErr(t, err)
	if got := on(); len(got) != 3 || len(back.Goods) != 0 {
		t.Fatalf("the good has its three: %v, the manual back on %+v", got, back.Goods)
	}
}

// B22b…B27-11: an account closed takes its news comment out, and the
// answers under it are not counted any more either.
func TestReviewR11B6NewsCountAfterTheAccount(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, _ := newsEditor(t, true)
	s := newStore(t, false)
	writer := eater(t, s)
	id := b11PublishedNews(t, testApp, ed, newsReport(t, ed, "local", cc, "注销后的评论数 "+word("n")))
	c1, err := testApp.AddNewsComment(ctx, writer, id, app.CommentIn{Body: "路过看看 " + word("a"), Lang: "zh"})
	noErr(t, err)
	// each by someone else: one person writes again only after a while
	for i := 0; i < 2; i++ {
		_, err = testApp.AddNewsComment(ctx, eater(t, s), id, app.CommentIn{Body: "同感 " + word("b"), Lang: "zh", ReplyTo: c1.ID})
		noErr(t, err)
	}
	_, err = testApp.AddNewsComment(ctx, eater(t, s), id, app.CommentIn{Body: "我自己也说一句 " + word("c"), Lang: "zh"})
	noErr(t, err)
	count := func() int {
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT comments FROM news_articles WHERE id=$1`, id).Scan(&n))
		return n
	}
	if n := count(); n != 4 {
		t.Fatalf("four comments counted %d", n)
	}
	noErr(t, testApp.CloseAccount(ctx, writer, "注销"))
	// the writer's comment and the two answers under it are gone from the
	// page: the other's own comment is the one left
	if n := count(); n != 1 {
		t.Fatalf("after the account closed the news counts %d comments, want 1", n)
	}
}

// B22b…B27-12: a lead the model cannot answer for (its answer comes cut
// short every time) does not hold the inbox for ever: the turn is asked
// again smaller, down to the lead alone, which is then left with its
// source's title; the other leads are read.
func TestReviewR11B6OneLeadDoesNotHoldTheInbox(t *testing.T) {
	need(t)
	ctx := context.Background()
	idRe := regexp.MustCompile(`\\"id\\":(\d+)`)
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		if r.Path != "/v1/messages" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[],"has_more":false,"first_id":null,"last_id":null}`)
			return
		}
		model, _ := r.Body["model"].(string)
		if strings.Contains(r.RawBody, "Unanswerable") {
			anthropicStream(w, fmt.Sprintf("msg_%d", n), model, `{"leads":[{"id":1,"title_zh":"说到一`, 200, 400, "max_tokens")
			return
		}
		type tag struct {
			ID      int64  `json:"id"`
			TitleZh string `json:"title_zh"`
			Note    string `json:"note"`
			Weight  string `json:"weight"`
		}
		out := struct {
			Leads []tag `json:"leads"`
		}{}
		for _, m := range idRe.FindAllStringSubmatch(r.RawBody, -1) {
			var id int64
			fmt.Sscan(m[1], &id)
			out.Leads = append(out.Leads, tag{ID: id, TitleZh: "读过了 " + m[1], Note: "模型读过", Weight: "normal"})
		}
		b, _ := json.Marshal(out)
		anthropicStream(w, fmt.Sprintf("msg_%d", n), model, string(b), 200, 100, "end_turn")
	})
	a, _ := poolStart(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "env-key-0612"})
	communityRules(t, func(r *app.CommunityRules) { r.AIModel = "claude-haiku-5-5" })
	freshLeads(t)
	d, _ := newsEditor(t, true)
	src := newsSource(t, a, d, "tags-"+word("s"), "https://example.com/feed-"+word("f")+".xml", newsCountry())
	var ids []int64
	bad := int64(0)
	for i := 0; i < 8; i++ {
		title := fmt.Sprintf("Lead %d %s", i, word("t"))
		if i == 2 {
			title = "Unanswerable " + word("t")
		}
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO news_leads (title, country) VALUES ($1, '') RETURNING id`, title).Scan(&id))
		_, err := a.DB.Exec(ctx, `INSERT INTO news_feed_items (source_id, lead_id, url, title, lang) VALUES ($1,$2,$3,$4,'en')`,
			src, id, "https://example.com/"+uniq("u"), title)
		noErr(t, err)
		ids = append(ids, id)
		if i == 2 {
			bad = id
		}
	}
	left := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM news_leads WHERE id = ANY($1) AND ai_at IS NULL`, ids).Scan(&n))
		return n
	}
	asks := func() int {
		n := 0
		for i := 1; i <= relay.count(); i++ {
			if relay.req(i).Path == "/v1/messages" {
				n++
			}
		}
		return n
	}
	for turn := 0; turn < 12 && left() > 0; turn++ {
		_, err := a.TagNewsLeads(ctx)
		noErr(t, err)
	}
	if n := left(); n != 0 {
		t.Fatalf("%d of the 8 leads are still not read after 12 turns (asked %d times)", n, asks())
	}
	// 8 together, 5 together, 2 alone, the one alone (the third answer that
	// does not read), 2 alone, the last 3 together: eight asks
	if n := asks(); n > 9 {
		t.Fatalf("the model was asked %d times", n)
	}
	var title, note string
	noErr(t, a.DB.QueryRow(ctx, `SELECT title, note FROM news_leads WHERE id=$1`, bad).Scan(&title, &note))
	if !strings.HasPrefix(title, "Unanswerable") || note != "" {
		t.Fatalf("the lead left as it came: %q %q", title, note)
	}
	var read int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM news_leads WHERE id = ANY($1) AND note = '模型读过'`, ids).Scan(&read))
	if read != 7 {
		t.Fatalf("%d of the 7 other leads were read by the model", read)
	}
}

// B22b…B27-15: a week whose questions are kept and do not open says so,
// where it said "no one asked anything we could not answer".
func TestReviewR11B6WeekQuestionsThatDoNotOpen(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	_, err := a.DB.Exec(ctx, `INSERT INTO assist_weekly (branch_id, week, data, gaps) VALUES ($1, '2026-11-02', $2, $3)`,
		s.branchID, `{"week":"2026-11-02","cases":4,"direct":3}`, []byte("not what was sealed"))
	noErr(t, err)
	w, err := a.AssistWeeklyOf(ctx, s.branchID)
	noErr(t, err)
	if len(w.Weeks) != 1 || w.Weeks[0].Cases != 4 || !w.Weeks[0].GapsLost || len(w.Weeks[0].Gaps) != 0 {
		t.Fatalf("the week: %+v", w.Weeks)
	}
	if w.Current.GapsLost {
		t.Fatal("this week so far has nothing kept to open")
	}
}

// B38-1: the count of conversations seen and not answered, for someone
// held to some of the store's brands: it failed as soon as there was one.
func TestReviewR11B6WaitingForSomeBrands(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	owner := ownerOf(t, s.branchID)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "还有位子吗？", ClientID: "b38-1"})
	noErr(t, err)
	_, err = a.ReadChat(ctx, "store", s.branchID, cid, 0, owner.ID)
	noErr(t, err)
	// five minutes pass
	var thread, brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cid).Scan(&thread))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brand))
	_, err = a.DB.Exec(ctx, `UPDATE chat_messages SET sent_at = sent_at - interval '5 minutes' WHERE thread_id=$1`, thread)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE im_reads SET at = at - interval '5 minutes' WHERE kind='store' AND thread_id=$1`, thread)
	noErr(t, err)
	if n, err := a.StoreWaiting(ctx, s.branchID, nil); err != nil || n != 1 {
		t.Fatalf("anyone of the store: %d waiting, %v", n, err)
	}
	if n, err := a.StoreWaiting(ctx, s.branchID, []int64{brand}); err != nil || n != 1 {
		t.Fatalf("someone of the conversation's brand: %d waiting, %v", n, err)
	}
	var other int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(max(id), 0) + 1000 FROM brands`).Scan(&other))
	if n, err := a.StoreWaiting(ctx, s.branchID, []int64{other}); err != nil || n != 0 {
		t.Fatalf("someone of another brand: %d waiting, %v", n, err)
	}
}

// B38-6: the pages of a group's photos give each picture once: a post's
// pictures, all of one time, in the post's order whatever the page.
func TestReviewR11B6PhotosPagedOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	groupRules(t, noQuiet)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	// two posts of the same minute, 35 pictures each: the page of 60 ends
	// inside the second
	var posts []int64
	for i := 0; i < 2; i++ {
		id, err := groupPost(t, s, "新品图集 "+word("g"), app.PostIn{}, gid)
		noErr(t, err)
		media := []map[string]any{}
		for n := 1; n <= 35; n++ {
			media = append(media, map[string]any{"t": "image", "url": fmt.Sprintf("/media/b6-%d-%02d.jpg", id, n), "w": 800, "h": 600})
		}
		raw, _ := json.Marshal(media)
		_, err = testApp.DB.Exec(ctx, `UPDATE posts SET media = $2, publish_at = date_trunc('minute', now()) - interval '1 hour' WHERE id=$1`, id, raw)
		noErr(t, err)
		posts = append(posts, id)
	}
	var got []string
	for off := 0; ; {
		mo, err := testApp.GroupMomentsOf(ctx, ann, gid, "photos", off, "zh")
		noErr(t, err)
		for _, ph := range mo.Photos {
			got = append(got, ph.URL)
		}
		off += len(mo.Photos)
		if !mo.More || len(mo.Photos) == 0 {
			break
		}
	}
	// the later post first, each in its own order
	var want []string
	for _, id := range []int64{posts[1], posts[0]} {
		for n := 1; n <= 35; n++ {
			want = append(want, fmt.Sprintf("/media/b6-%d-%02d.jpg", id, n))
		}
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("the pages gave %d pictures, not the 70 once each in order:\n%v", len(got), got)
	}
}

// B38-7: someone with two pages in view (the phone and the laptop) is not
// away when one of the two goes; they are when the last one does, or when
// the other went without a word a while ago.
func TestReviewR11B6OnePageAwayIsNotThePerson(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	cid, _ := customer(t)
	seat := app.CustomerSeat(cid)
	here := func(page string, away bool) {
		t.Helper()
		app.ForgetPresence()
		noErr(t, a.HereOn(ctx, []string{seat}, page, away))
	}
	online := func() (on bool) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT NOT away AND seen_at > now() - interval '90 seconds' FROM presence WHERE seat=$1`, seat).Scan(&on))
		return
	}
	here("phone", false)
	here("laptop", false)
	here("laptop", true)
	if !online() {
		t.Fatal("the laptop's tab went, the phone is still in view: shown as away")
	}
	here("phone", true)
	if online() {
		t.Fatal("the last page went: still shown online")
	}
	// the phone's page went without a word two minutes ago
	here("phone", false)
	_, err := a.DB.Exec(ctx, `UPDATE presence_pages SET seen_at = now() - interval '2 minutes' WHERE seat=$1 AND page=$1 || '/phone'`, seat)
	noErr(t, err)
	here("laptop", false)
	here("laptop", true)
	if online() {
		t.Fatal("a page silent for two minutes does not keep the person online")
	}
	var pages int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM presence_pages WHERE seat=$1`, seat).Scan(&pages))
	if pages != 0 {
		t.Fatalf("%d pages kept after all went", pages)
	}
	// a page that gives no name, as before
	here("", false)
	if !online() {
		t.Fatal("here")
	}
	here("", true)
	if online() {
		t.Fatal("away")
	}
}

// B38-8: a post sent to the store's own groups finds one membership of its
// reader at most: the groups are of one brand, and a customer is in one group
// of a brand. Groups customers make themselves (#705) are not held to that: a
// post of a meetup may be in several of them, see
// TestReviewR12B3MutedInOneOfThePostsGroups (review d70f746 B38…-2).
func TestReviewR11B6OneGroupOfThePostAtMost(t *testing.T) {
	need(t)
	ctx := context.Background()
	groupRules(t, noQuiet)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	_, _, code1 := newGroup(t, s, owner, app.GroupIn{})
	_, _, code2 := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code1)
	_, err := testApp.JoinGroup(ctx, ann, app.GroupJoinIn{Code: code2, Source: "store"})
	wantCode(t, err, "IN_OTHER_GROUP")
	// and a post does not go to the groups of two brands
	other := newStore(t, false)
	g3, _, _ := newGroup(t, other, userByLogin(t, other.ownerName), app.GroupIn{})
	var g1 int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT group_id FROM chat_group_members WHERE customer_id=$1 AND left_at IS NULL`, ann).Scan(&g1))
	_, err = groupPost(t, s, "两个品牌的群 "+word("p"), app.PostIn{}, g1, g3)
	wantCode(t, err, "GROUP_UNKNOWN")
}

// B38-9: eight different lines saved at once: three go through, as one
// after the other would, not all eight.
func TestReviewR11B6BioThreeTimesEvenAtOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	s := newStore(t, false)
	ann := eater(t, s)
	_, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	var wg sync.WaitGroup
	var mu sync.Mutex
	saved, refused := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			bio := fmt.Sprintf("第 %d 种写法", i)
			_, err := testApp.SaveLook(ctx, ann, app.Look{Bio: &bio})
			mu.Lock()
			defer mu.Unlock()
			var ae *app.Error
			switch {
			case err == nil:
				saved++
			case errors.As(err, &ae) && (ae.Code == "BIO_TOO_SOON" || ae.Code == "LOOK_CHANGED"):
				refused++
			default:
				t.Errorf("save %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT bio_n FROM community_profiles WHERE customer_id=$1`, ann).Scan(&n))
	if saved != 3 || refused != 5 || n != 3 {
		t.Fatalf("%d saved, %d refused, %d counted: want 3, 5, 3", saved, refused, n)
	}
}

// B38-10: the card counts the comments the drawer lists: one under a post
// since taken down is not among them.
func TestReviewR11B6CardCountsWhatTheDrawerLists(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	ann := eater(t, s)
	var order int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM orders WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, ann).Scan(&order))
	var posts []int64
	for i := 0; i < 2; i++ {
		sp := storePost(t, s, "今日新品 "+word("p"))
		posts = append(posts, sp)
		_, err := testApp.AddComment(ctx, ann, sp, app.CommentIn{Body: "想吃 " + word("c")})
		noErr(t, err)
		// one person writes again only after a while: the next is later
		_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET created_at = created_at - interval '1 hour' WHERE customer_id=$1`, ann)
		noErr(t, err)
	}
	count := func() int {
		t.Helper()
		c, err := testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "order", Ref: order}, "zh")
		noErr(t, err)
		return c.Ours.Comments
	}
	if n := count(); n != 2 {
		t.Fatalf("two comments under the store's posts: %d", n)
	}
	_, err := testApp.DB.Exec(ctx, `UPDATE posts SET status='removed' WHERE id=$1`, posts[0])
	noErr(t, err)
	if n := count(); n != 1 {
		t.Fatalf("one of the posts was taken down: the card counts %d comments, the drawer lists 1", n)
	}
}

// B38-11: the marks of what this server wrote for a seat do not pile up
// for ever: the old ones go at the next sweep.
func TestReviewR11B6PresenceMarksSwept(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	app.ForgetPresence()
	var seats []string
	for i := 0; i < 5; i++ {
		cid, _ := customer(t)
		seats = append(seats, app.CustomerSeat(cid))
	}
	noErr(t, a.HereOn(ctx, seats, "p1", false))
	if n := app.PresenceMarks(); n != 5 {
		t.Fatalf("%d marks for 5 seats", n)
	}
	// an hour on, someone else says "here"
	app.AgePresenceMarks(time.Hour)
	cid, _ := customer(t)
	noErr(t, a.HereOn(ctx, []string{app.CustomerSeat(cid)}, "p1", false))
	if n := app.PresenceMarks(); n != 1 {
		t.Fatalf("%d marks kept: the five of an hour ago should be gone", n)
	}
}

// B38-12: a pick made while a member's home was being read keeps its dot:
// the home counts as seen as of when the reading began.
func TestReviewR11B6DotForWhatCameWhileLoading(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	groupRules(t, noQuiet)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	m, err := say(ann, gid, "这家的汤很好 "+word("m"))
	noErr(t, err)

	// the home's reading is held where it reads the perks, after its start
	hold, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = hold.Rollback(ctx) }()
	_, err = hold.Exec(ctx, `LOCK TABLE group_perks IN ACCESS EXCLUSIVE MODE`)
	noErr(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := a.GroupHomeOf(ctx, ann, gid, "zh")
		done <- err
	}()
	waiting := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
			WHERE c.relname = 'group_perks' AND NOT l.granted`).Scan(&n))
		return
	}
	for i := 0; i < 250 && waiting() == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if waiting() == 0 {
		t.Fatal("the home's reading did not get to the perks")
	}
	// meanwhile the store picks the member's words
	noErr(t, a.StorePick(ctx, s.branchID, owner, gid, m.ID, true))
	noErr(t, hold.Rollback(ctx))
	noErr(t, <-done)
	chat, err := a.GroupOf(ctx, ann, gid, 0, 0, "zh")
	noErr(t, err)
	if !chat.HomeNew {
		t.Fatal("the pick came while the home was being read, and has no dot")
	}
	// opened again, it is seen
	_, err = a.GroupHomeOf(ctx, ann, gid, "zh")
	noErr(t, err)
	if chat, err = a.GroupOf(ctx, ann, gid, 0, 0, "zh"); err != nil || chat.HomeNew {
		t.Fatalf("seen now: %v %v", err, chat != nil && chat.HomeNew)
	}
}

// B22b…B27-3: a poll while no model service is loaded (its settings could
// not be read just then) leaves the batch out, to be read when it is back;
// nobody is told the answers will not come.
func TestReviewR11B6BatchKeptWhileNoService(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay := b10BatchRelay(t, "msgbatch_b6a", 0)
	a, _ := poolStart(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "b6a1", "b6a2"))
	a.DropGateway()
	_, err = a.AIBatchPoll(ctx)
	noErr(t, err)
	if st, read := batchStatus(t, "msgbatch_b6a"); st != "sent" || len(read) != 0 || len(app.BatchEchoGot()) != 0 {
		t.Fatalf("with no service loaded the batch is %s, read %v, told %v", st, read, app.BatchEchoGot())
	}
	// the service is back
	noErr(t, a.ReloadSettings(ctx))
	_, _ = testApp.DB.Exec(ctx, `UPDATE ai_batches SET checked_at = now() - interval '1 hour'`)
	_, err = a.AIBatchPoll(ctx)
	noErr(t, err)
	got := app.BatchEchoGot()
	if st, _ := batchStatus(t, "msgbatch_b6a"); st != "done" || got["b6a1"] != "said b6a1" || got["b6a2"] != "said b6a2" {
		t.Fatalf("read once the service is back: %s %v", st, got)
	}
}

// B22b…B27-4: an old batch given up halfway through its reading tells only
// the answers not handed out that none will come: the one its reader took a
// moment before is not told again, as failed.
func TestReviewR11B6GivenUpTellsOnlyTheUnread(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay := b10BatchRelay(t, "msgbatch_b6b", 0)
	a, _ := poolStart(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "b6b1", "b6b2", "b6b3"))
	_, err = testApp.DB.Exec(ctx, `UPDATE ai_batches SET created_at = now() - interval '31 hours' WHERE external_id='msgbatch_b6b'`)
	noErr(t, err)
	// the second answer cannot be saved: the reading stops there, and the
	// batch is past its 30 hours
	app.BatchEchoFailOnce("b6b2")
	_, err = a.AIBatchPoll(ctx)
	noErr(t, err)
	got, reads := app.BatchEchoGot(), app.BatchEchoReads()
	if got["b6b1"] != "said b6b1" || reads["b6b1"] != 1 {
		t.Fatalf("the answer handed out was told again: %q, read %d times", got["b6b1"], reads["b6b1"])
	}
	for _, id := range []string{"b6b2", "b6b3"} {
		if !strings.HasPrefix(got[id], "error:") {
			t.Fatalf("%s was not told: %v", id, got)
		}
	}
	if st, read := batchStatus(t, "msgbatch_b6b"); st != "failed" || len(read) != 3 {
		t.Fatalf("the batch: %s, read %v", st, read)
	}
}

// B17a…B22a-9: the platform's translations run again with nothing new for
// the stickers: the panels are not told to read everything again.
func TestReviewR11B6StickerWordsToldOnlyWhenChanged(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	suffix := word("s")
	// a still picture goes into a pack: this test brings its own
	_, err := a.AdminSaveStickerPack(ctx, adminActor(t), 0, app.StickerGroupInput{Name: "组" + suffix})
	noErr(t, err)
	g := addSticker(t, "static", "多谢惠顾"+suffix, nil)
	version := func() (v int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT version FROM sticker_settings WHERE id=1`).Scan(&v))
		return
	}
	noErr(t, a.SyncStickerTrTermsForTest(ctx))
	v0 := version()
	noErr(t, a.SyncStickerTrTermsForTest(ctx))
	if v := version(); v != v0 {
		t.Fatalf("nothing changed, the panels were told again: version %d, then %d", v0, v)
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash, provider)
		VALUES ('sticker', $1, 'name', 'en', NULL, $2, 'machine', md5('zh' || chr(31) || (SELECT name FROM stickers WHERE id = $1)), 'test')`,
		g.ID, "Much obliged "+suffix)
	noErr(t, err)
	noErr(t, a.SyncStickerTrTermsForTest(ctx))
	v1 := version()
	if v1 <= v0 {
		t.Fatal("a new translation: the panels were not told")
	}
	noErr(t, a.SyncStickerTrTermsForTest(ctx))
	if v := version(); v != v1 {
		t.Fatalf("told again with nothing new: %d, then %d", v1, v)
	}
}

// B17a…B22a-10: the writing help's asks a day are the merchant's, counted
// in one day whichever of its stores asks: two stores a day apart on the
// clock do not each have the day's number.
func TestReviewR11B6AIAsksOfOneMerchantDay(t *testing.T) {
	need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	a := settingsApp(t, config.Config{})
	b2, _ := secondStore(t, ts)
	// the two stores are never on the same date
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone = CASE WHEN id=$1 THEN 'Pacific/Kiritimati' ELSE 'Pacific/Pago_Pago' END WHERE id IN ($1, $2)`,
		ts.branchID, b2)
	noErr(t, err)
	trainingAI(t, true, 2)
	recipe := "打两个鸡蛋，加盐搅匀。\n锅里放油，小火煎 2 分钟。\n翻面再煎一会儿，出锅装盘。"
	for _, bid := range []int64{ts.branchID, b2} {
		m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "煎蛋 " + word("m"), Start: "steps"})
		noErr(t, err)
		_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{Text: recipe})
		noErr(t, err)
	}
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, ts.branchID).Scan(&mid))
	var days, n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), coalesce(sum(n), 0) FROM training_ai_uses WHERE merchant_id=$1`, mid).Scan(&days, &n))
	if days != 1 || n != 2 {
		t.Fatalf("the two asks are counted in %d days (%d asks): want one day with 2", days, n)
	}
	// the day's two are used, at either store
	for _, bid := range []int64{ts.branchID, b2} {
		m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "第三次 " + word("m"), Start: "steps"})
		noErr(t, err)
		if m.AI == nil || m.AI.Left != 0 {
			t.Fatalf("store %d: asks left %+v", bid, m.AI)
		}
		if _, err := a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{Text: recipe}); err == nil {
			t.Fatalf("store %d: a third ask went through", bid)
		}
	}
}

// B17a…B22a-12: a platform template's items change places: a translation
// someone wrote for the item that was first is not shown on the item that
// is first now.
func TestReviewR11B6TemplateTranslationStaysWithItsItem(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	admin := app.AdminActor{ID: f.owner.ID}
	wash := app.ChecklistItem{Name: "洗手", Method: "tick"}
	fire := app.ChecklistItem{Name: "关火", Method: "tick"}
	in := app.CkTemplateInput{Kind: "food", List: app.Checklist{Name: "收档检查 " + word("c"), DaysKind: "weekly", Weekdays: []int{1}, Anchor: "close",
		Offset: 0, DueMin: 30, CloseMin: 60, GraceMin: 10, Targets: []app.ChecklistTarget{{Kind: "station", Name: "炸炉"}},
		Items: []app.ChecklistItem{wash, fire}}}
	key, err := a.SavePlatformChecklistTemplate(ctx, admin, "", in)
	noErr(t, err)
	t.Cleanup(func() { _ = a.DropPlatformChecklistTemplate(context.Background(), admin, key) })
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM checklist_platform_templates WHERE key=$1`, key).Scan(&id))
	// written by a person, each for the item at its place then
	_, err = a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		VALUES ('ck_template', $1, 'i0.name', 'en', NULL, 'Wash hands', 'human', md5('zh' || chr(31) || '洗手')),
			('ck_template', $1, 'i1.name', 'en', NULL, 'Turn off the fire', 'human', md5('zh' || chr(31) || '关火'))
		ON CONFLICT (entity, entity_id, field, lang) DO UPDATE SET text = EXCLUDED.text, status = EXCLUDED.status, source_hash = EXCLUDED.source_hash`, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET menu_lang='en' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	names := func() []string {
		t.Helper()
		tpls, err := a.ChecklistTemplates(ctx, f.s.branchID)
		noErr(t, err)
		for _, x := range tpls {
			if x.Key == key {
				return []string{x.List.Items[0].Name, x.List.Items[1].Name}
			}
		}
		t.Fatal("the template is not offered")
		return nil
	}
	if n := names(); n[0] != "Wash hands" || n[1] != "Turn off the fire" {
		t.Fatalf("in English: %v", n)
	}
	// the two change places
	in.List.Items = []app.ChecklistItem{fire, wash}
	_, err = a.SavePlatformChecklistTemplate(ctx, admin, key, in)
	noErr(t, err)
	if n := names(); n[0] == "Wash hands" || n[1] == "Turn off the fire" {
		t.Fatalf("after the two changed places, the first item (关火) reads %q and the second (洗手) %q", n[0], n[1])
	}
}

// B17a…B22a-13: the same PDF on two steps of a manual: its pages go where
// the first is, and the second keeps what was written on it, as a step
// without the file (it went from the draft with its words).
func TestReviewR11B6SecondStepOfThePDFKeepsItsWords(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	m, err := a.CreateTrainingManual(ctx, ts.owner, ts.branchID, app.NewTrainingInput{Title: "设备 " + word("m"), Start: "steps"})
	noErr(t, err)
	const pdf = 990001
	doc := map[string]any{"steps": []app.TrainingStep{
		{ID: 1, Title: "开机流程", Body: "先开电再开气", Media: &app.TrainingMedia{File: pdf, Kind: "pdf"}},
		{ID: 2, Title: "中间这一步"},
		{ID: 3, Title: "关机流程", Body: "先关气再关电", Points: []string{"等 5 分钟"}, Media: &app.TrainingMedia{File: pdf, Kind: "pdf"}},
		// nothing written on it: this one only stood for the file
		{ID: 4, Media: &app.TrainingMedia{File: pdf, Kind: "pdf"}},
	}}
	raw, _ := json.Marshal(doc)
	_, err = a.DB.Exec(ctx, `UPDATE training_manuals SET draft=$2 WHERE id=$1`, m.ID, raw)
	noErr(t, err)
	noErr(t, a.ExpandPDFStep(ctx, m.ID, pdf, []int64{990101, 990102}))
	var got struct {
		Steps []app.TrainingStep `json:"steps"`
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT draft FROM training_manuals WHERE id=$1`, m.ID).Scan(&raw))
	noErr(t, json.Unmarshal(raw, &got))
	var lines []string
	for _, s := range got.Steps {
		file := "-"
		if s.Media != nil {
			file = fmt.Sprintf("%s:%d", s.Media.Kind, s.Media.File)
		}
		lines = append(lines, s.Title+"|"+s.Body+"|"+file)
	}
	want := []string{"开机流程|先开电再开气|page:990101", "||page:990102", "中间这一步||-", "关机流程|先关气再关电|-"}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the draft's steps:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if p := got.Steps[3].Points; len(p) != 1 || p[0] != "等 5 分钟" {
		t.Fatalf("the points of the second step: %v", p)
	}
}

// B17a…B22a-11: a sheet with the same question on two rows, the bank's own
// copy of it deleted between the sheet being read and its rows going in:
// the question comes back once, not twice.
func TestReviewR11B6SameQuestionTwiceComesInOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m := publishedManual(t, ts, "卫生 "+word("m"), app.TrainingInput{Steps: []app.TrainingStep{{Title: "洗手"}}})
	text := "洗手要洗够 20 秒 " + word("q")
	q, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: text, Answer: []int{0}})
	noErr(t, err)
	content := sheet(t, [][]any{
		{"章节 Chapter", "题型 Kind", "题目 Question", "选项A", "选项B", "选项C", "选项D", "选项E", "选项F", "答案 Answer", "解析", "只考不练"},
		{m.Title, "判断", text, "", "", "", "", "", "", "对", "", ""},
		{m.Title, "判断", text, "", "", "", "", "", "", "对", "", ""},
	})
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, bid).Scan(&mid))
	// the import is held at the door of its transaction, its sheet read
	hold, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = hold.Rollback(ctx) }()
	_, err = hold.Exec(ctx, `SELECT pg_advisory_xact_lock(19313, $1::int)`, mid)
	noErr(t, err)
	type result struct {
		r   *app.BankImport
		err error
	}
	done := make(chan result, 1)
	go func() {
		r, err := a.ImportBankSheet(ctx, ts.owner, bid, content, true)
		done <- result{r, err}
	}()
	waiting := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND classid = 19313
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n))
		return
	}
	for i := 0; i < 250 && waiting() == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if waiting() == 0 {
		t.Fatal("the import did not get to its transaction")
	}
	// meanwhile a colleague deletes the bank's copy
	_, err = hold.Exec(ctx, `UPDATE training_bank_questions SET deleted_at = now() WHERE id=$1`, q.ID)
	noErr(t, err)
	noErr(t, hold.Commit(ctx))
	res := <-done
	noErr(t, res.err)
	var live int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM training_bank_questions WHERE merchant_id=$1 AND text=$2 AND status='live' AND deleted_at IS NULL`,
		mid, text).Scan(&live))
	if live != 1 {
		t.Fatalf("the question is in the bank %d times, want once (rows: %s, %s)", live, res.r.Rows[0].Result, res.r.Rows[1].Result)
	}
}

// B22b…B27-1, -5, -16: editing a store's post. Its language stays when the
// page sends none; who it is for stays what it was, and so does its place
// on the plaza; a waiting post with a pin that the edit sends out now takes
// the pin from the one pinned before.
func TestReviewR11B6EditingAStorePost(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	s := newStore(t, false)
	later := time.Now().Add(72 * time.Hour)
	yes := true
	row := func(id int64) (lang, audience, plaza, status string, pinned bool) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT lang, audience, plaza, status, pinned_at IS NOT NULL FROM posts WHERE id=$1`, id).
			Scan(&lang, &audience, &plaza, &status, &pinned))
		return
	}

	// -1: the language
	out, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "今天有新品 " + word("p"), Lang: "zh"}, uniq("k"))
	noErr(t, err)
	first := out.IDs[0]
	noErr(t, a.EditPost(ctx, s.branchID, first, app.PostIn{Body: "今天有新品，欢迎来试 " + word("p")}))
	if lang, _, _, _, _ := row(first); lang != "zh" {
		t.Fatalf("an edit that names no language left the post's as %q", lang)
	}
	noErr(t, a.EditPost(ctx, s.branchID, first, app.PostIn{Body: "New today " + word("p"), Lang: "en"}))
	if lang, _, _, _, _ := row(first); lang != "en" {
		t.Fatalf("an edit that names one: %q", lang)
	}

	// -16: a public post waiting for its time, edited as if for the groups
	out, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "周末活动 " + word("p"), PublishAt: &later, Plaza: &yes}, uniq("k"))
	noErr(t, err)
	wait := out.IDs[0]
	_, aud0, plaza0, st0, _ := row(wait)
	if aud0 != "public" || plaza0 == "" || st0 != "scheduled" {
		t.Fatalf("a public post waiting, for the plaza too: %s %q %s", aud0, plaza0, st0)
	}
	noErr(t, a.EditPost(ctx, s.branchID, wait, app.PostIn{Body: "周末活动改一下 " + word("p"), PublishAt: &later, Plaza: &yes, Audience: "groups"}))
	if _, aud, plaza, _, _ := row(wait); aud != "public" || plaza != plaza0 {
		t.Fatalf("after an edit that said \"groups\": for %s, plaza %q (was %q)", aud, plaza, plaza0)
	}

	// -5: one pinned; a waiting one with a pin is sent out by an edit
	out, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "置顶的老动态 " + word("p"), Pin: true}, uniq("k"))
	noErr(t, err)
	old := out.IDs[0]
	out, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "明天的置顶 " + word("p"), PublishAt: &later, Pin: true}, uniq("k"))
	noErr(t, err)
	next := out.IDs[0]
	if _, _, _, _, p := row(old); !p {
		t.Fatal("the old one keeps its pin while the next waits")
	}
	noErr(t, a.EditPost(ctx, s.branchID, next, app.PostIn{Body: "不等了，现在发 " + word("p"), Pin: true}))
	_, _, _, st, pinNext := row(next)
	_, _, _, _, pinOld := row(old)
	if st != "published" || !pinNext || pinOld {
		t.Fatalf("sent out by the edit: %s, pinned %v; the one pinned before still pinned %v", st, pinNext, pinOld)
	}
	var pins int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM posts WHERE brand_id = (SELECT brand_id FROM posts WHERE id=$1) AND pinned_at IS NOT NULL
		AND status='published'`, next).Scan(&pins))
	if pins != 1 {
		t.Fatalf("the brand has %d pinned posts", pins)
	}
}

// B22b…B27-6 (fixed with batch 3, tested here): a group's waiting post that
// an edit sends out now is said in the group's chat, as one whose time came.
func TestReviewR11B6GroupPostSentByAnEditIsSaid(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	g, _, _ := newGroup(t, s, owner, app.GroupIn{})
	later := time.Now().Add(72 * time.Hour)
	id, err := groupPost(t, s, "群里的预告 "+word("p"), app.PostIn{PublishAt: &later}, g)
	noErr(t, err)
	said := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='post'`, g).Scan(&n))
		return
	}
	if said() != 0 {
		t.Fatal("said before it is out")
	}
	noErr(t, a.EditPost(ctx, s.branchID, id, app.PostIn{Body: "不等了，现在就发 " + word("p"), Audience: "groups"}))
	var status string
	var pinged bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT p.status, pg.pinged_at IS NOT NULL FROM posts p JOIN post_groups pg ON pg.post_id = p.id WHERE p.id=$1`, id).
		Scan(&status, &pinged))
	if status != "published" || !pinged || said() != 1 {
		t.Fatalf("sent by the edit: %s, told %v, lines in the chat %d", status, pinged, said())
	}
}

// F10b-10, F10b-16, F10b-17: the joining gift on a QR card is the one given
// now, the same for the member's card (from the chat and from the group's
// home) and the store's, also in the hands of someone who only chats: it
// comes with the store's groups. The store's card took it from the gift's
// settings, which say "on" also once the last one was given.
func TestReviewR11B6GiftOnTheCardsWhileSomeAreLeft(t *testing.T) {
	need(t)
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	two := 2
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2000, ValidDays: 7, Total: &two}))
	gid, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	brandID := desk.Groups[0].BrandID
	if o := desk.JoinGifts[brandID]; o == nil || o.Value != 2000 || o.Kind != app.CouponStoreFree {
		t.Fatalf("the gift with the store's groups: %+v", desk.JoinGifts)
	}

	first, _ := customer(t)
	got, err := a.JoinGroup(ctx, first, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if got.Gift == nil {
		t.Fatal("the first one's gift")
	}
	home, err := a.GroupHomeOf(ctx, first, gid, "zh")
	noErr(t, err)
	if home.JoinGift == nil || home.JoinGift.Value != 2000 {
		t.Fatalf("one left: the card from the group's home says it: %+v", home.JoinGift)
	}

	// the last one given
	second, _ := customer(t)
	got, err = a.JoinGroup(ctx, second, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if got.Gift == nil {
		t.Fatal("the second one's gift")
	}
	settings, err := a.GroupGiftOf(ctx, s.branchID, owner, brandID)
	noErr(t, err)
	if !settings.On || settings.Given != 2 {
		t.Fatalf("the settings: still on, both given: %+v", settings)
	}
	desk, err = a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if o := desk.JoinGifts[brandID]; o != nil {
		t.Fatalf("none left: the store's card promises none: %+v", o)
	}
	home, err = a.GroupHomeOf(ctx, first, gid, "zh")
	noErr(t, err)
	if home.JoinGift != nil {
		t.Fatalf("none left: nor the member's: %+v", home.JoinGift)
	}
	third, _ := customer(t)
	got, err = a.JoinGroup(ctx, third, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if got.Gift != nil {
		t.Fatalf("a third one gets none: %+v", got.Gift)
	}
}
