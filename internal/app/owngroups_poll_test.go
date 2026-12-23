package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Polls of the groups customers make (docs/USER_GROUP_DESIGN.md §11.1).

func startPoll(who, gid int64, p app.OwnPollIn) (*app.GroupMsg, error) {
	return testApp.GroupSend(context.Background(), who, gid, app.GroupSendIn{Kind: "poll", Poll: &p})
}

func pollTexts(s ...string) []app.OwnPollOptIn {
	out := make([]app.OwnPollOptIn, len(s))
	for i, x := range s {
		out[i].Text = x
	}
	return out
}

// pollOf is the poll of a message as the customer's page of the group shows it.
func pollOf(t *testing.T, who, gid, msgID int64) *app.OwnPollView {
	t.Helper()
	m := seesMsg(groupPage(t, who, gid), msgID)
	if m == nil || m.Kind != "poll" || m.Poll == nil || m.Body != "" {
		t.Fatalf("the poll on the page of customer %d: %+v", who, m)
	}
	return m.Poll
}

func pollCounts(p *app.OwnPollView) []int {
	out := make([]int, len(p.Options))
	for i, o := range p.Options {
		out[i] = o.Count
	}
	return out
}

func pollNames(o app.OwnPollOption) string {
	var out []string
	for _, w := range o.Who {
		out = append(out, w.Name)
	}
	return strings.Join(out, ",")
}

func TestOwnGroupPolls(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	s := newStore(t, false)
	brand := mainBrand(t, s.branchID)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat, dan)
	for who, nick := range map[int64]string{ann: "安", bob: "波", cat: "猫", dan: "丹"} {
		noErr(t, a.SetOwnNick(ctx, who, gid, nick))
	}

	// what a poll is
	long := strings.Repeat("长", 31)
	for name, p := range map[string]app.OwnPollIn{
		"no question":   {Options: pollTexts("a", "b")},
		"a long one":    {Question: strings.Repeat("问", 61), Options: pollTexts("a", "b")},
		"one answer":    {Question: "吃啥", Options: pollTexts("a")},
		"eleven":        {Question: "吃啥", Options: pollTexts("1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11")},
		"an empty one":  {Question: "吃啥", Options: pollTexts("a", " ")},
		"a long answer": {Question: "吃啥", Options: pollTexts("a", long)},
		"twice":         {Question: "吃啥", Options: pollTexts("面", " 面 ")},
		"the same card": {Question: "吃啥", Options: []app.OwnPollOptIn{{Card: &app.CardRef{K: "store", ID: brand}}, {Card: &app.CardRef{K: "store", ID: brand}}}},
		"too long open": {Question: "吃啥", Options: pollTexts("a", "b"), Hours: 7*24 + 1},
		"an order":      {Question: "吃啥", Options: []app.OwnPollOptIn{{Text: "a"}, {Card: &app.CardRef{K: "order", N: "D-1"}}}},
		"a coupon":      {Question: "吃啥", Options: []app.OwnPollOptIn{{Text: "a"}, {Card: &app.CardRef{K: "coupon", ID: 1}}}},
	} {
		if _, err := startPoll(bob, gid, p); err == nil {
			t.Fatalf("%s: a poll was started", name)
		} else {
			wantCode(t, err, "VALIDATION")
		}
	}
	_, err := a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "poll"})
	wantCode(t, err, "VALIDATION")
	// a card nobody can open is no answer
	_, err = startPoll(bob, gid, app.OwnPollIn{Question: "吃啥", Options: []app.OwnPollOptIn{{Text: "a"}, {Card: &app.CardRef{K: "item", ID: 1 << 40}}}})
	wantCode(t, err, "CARD_NOT_HERE")

	// the stores to pick answers from: those one keeps or ordered from
	if vs, err := a.OwnPollStores(ctx, bob, "zh"); err != nil || len(vs) != 0 {
		t.Fatalf("no stores yet: %s %v", toJSON(t, vs), err)
	}
	noErr(t, a.SetFavorite(ctx, bob, s.slug, true))
	if vs, err := a.OwnPollStores(ctx, bob, "zh"); err != nil || len(vs) != 1 || vs[0].K != "store" || vs[0].ID != brand || vs[0].Name == "" {
		t.Fatalf("the store one keeps: %s %v", toJSON(t, vs), err)
	}

	// any member starts one: a store, one of its goods, and words; it answers
	// nothing and @-s nobody
	before, err := say(ann, gid, "周五中午吃啥？投个票")
	noErr(t, err)
	m, err := a.GroupSend(ctx, bob, gid, app.GroupSendIn{Kind: "poll", Body: "不是投票的字", ReplyTo: before.Seq, AtAll: true, At: []string{handleOf(t, cat)},
		Poll: &app.OwnPollIn{Question: " 中午吃哪家 ", Named: true, Options: []app.OwnPollOptIn{
			{Card: &app.CardRef{K: "store", ID: brand}}, {Card: &app.CardRef{K: "item", ID: s.chicken, P: 1}, Text: "不算数"}, {Text: " 随便 "}}}})
	noErr(t, err)
	if m.Kind != "poll" || m.Poll == nil || m.Body != "" || m.Reply != nil || m.AtAll || len(m.Mentions) != 0 || m.Status != "published" {
		t.Fatalf("the poll's message: %+v", m)
	}
	p := m.Poll
	if p.Question != "中午吃哪家" || !p.Named || p.Multi || p.State != "open" || p.Voters != 0 || p.Counts || p.Voted != nil || !p.CanEnd || len(p.Options) != 3 {
		t.Fatalf("the poll to its starter: %+v", p)
	}
	if left := time.Until(p.EndsAt); left < 23*time.Hour || left > 25*time.Hour {
		t.Fatalf("open for a day: %v", left)
	}
	if o := p.Options; o[0].Card == nil || o[0].Card.K != "store" || o[0].Text == "" || o[0].Text != o[0].Card.Name ||
		o[1].Card == nil || o[1].Card.K != "item" || o[1].Card.ID != s.chicken || o[1].Text != o[1].Card.Name || o[2].Card != nil || o[2].Text != "随便" {
		t.Fatalf("the answers: %s", toJSON(t, o))
	}
	// its words are kept sealed, the lists' line of it too
	var body, lastText, lastKind string
	var sealed, lastSealed bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.body, m.sealed IS NOT NULL, g.last_text, g.last_sealed IS NOT NULL, g.last_kind
		FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id WHERE m.id=$1`, m.ID).Scan(&body, &sealed, &lastText, &lastSealed, &lastKind))
	if body != "" || !sealed || lastText != "" || !lastSealed || lastKind != "poll" {
		t.Fatalf("kept: body %q sealed %v, last %q sealed %v kind %s", body, sealed, lastText, lastSealed, lastKind)
	}
	if w, err := a.MessageWords(ctx, "chat_group_messages", m.ID); err != nil || !strings.Contains(w, "中午吃哪家") || strings.Contains(w, "不算数") || strings.Contains(w, "不是投票的字") {
		t.Fatalf("the words kept: %q %v", w, err)
	}
	if mg := mineIn(t, cat, gid); mg.LastKind != "poll" || mg.LastText != "中午吃哪家" || mg.Alert != "" {
		t.Fatalf("on a member's list: %+v", mg)
	}

	// one who has not voted sees no counts, and nobody's name
	if p := pollOf(t, cat, gid, m.ID); p.Counts || p.CanEnd || p.Voters != 0 || p.Options[0].Count != 0 || p.Options[0].Who != nil {
		t.Fatalf("before voting: %s", toJSON(t, p))
	}
	// one answer in a poll of one
	for _, c := range [][]int{nil, {0, 1}, {3}, {-1}} {
		_, err := a.OwnPollVote(ctx, cat, p.ID, c, "zh")
		wantCode(t, err, "VALIDATION")
	}
	v, err := a.OwnPollVote(ctx, cat, p.ID, []int{0}, "zh")
	noErr(t, err)
	if !v.Counts || toJSON(t, v.Voted) != "[0]" || v.Voters != 1 || toJSON(t, pollCounts(v)) != "[1,0,0]" || pollNames(v.Options[0]) != "猫" || v.CanEnd {
		t.Fatalf("after voting: %s", toJSON(t, v))
	}
	// changed, as often as they like
	for _, c := range []int{2, 1, 2} {
		v, err = a.OwnPollVote(ctx, cat, p.ID, []int{c}, "zh")
		noErr(t, err)
	}
	if toJSON(t, v.Voted) != "[2]" || v.Voters != 1 || toJSON(t, pollCounts(v)) != "[0,0,1]" || pollNames(v.Options[2]) != "猫" || v.Options[0].Who != nil {
		t.Fatalf("after changing: %s", toJSON(t, v))
	}
	// the same again changes nothing, not even its place among those who chose
	_, err = a.OwnPollVote(ctx, ann, p.ID, []int{2}, "zh")
	noErr(t, err)
	_, err = a.OwnPollVote(ctx, cat, p.ID, []int{2}, "zh")
	noErr(t, err)
	_, err = a.OwnPollVote(ctx, dan, p.ID, []int{0}, "zh")
	noErr(t, err)
	if v := pollOf(t, ann, gid, m.ID); v.Voters != 3 || toJSON(t, pollCounts(v)) != "[1,0,2]" || pollNames(v.Options[2]) != "猫,安" || pollNames(v.Options[0]) != "丹" || !v.CanEnd {
		t.Fatalf("the owner's page: %s", toJSON(t, v))
	}
	// its starter has not voted: no counts for them either
	if v := pollOf(t, bob, gid, m.ID); v.Counts || v.Voters != 3 || v.Options[2].Count != 0 || !v.CanEnd {
		t.Fatalf("the starter who has not voted: %s", toJSON(t, v))
	}
	// the page asks again for the polls it shows
	vs, err := a.OwnPolls(ctx, cat, gid, []int64{p.ID, 1 << 40}, "zh")
	noErr(t, err)
	if len(vs) != 1 || vs[0].ID != p.ID || toJSON(t, pollCounts(vs[0])) != "[1,0,2]" {
		t.Fatalf("asked again: %s", toJSON(t, vs))
	}
	// an answer to it quotes its question
	re, err := a.GroupSend(ctx, cat, gid, app.GroupSendIn{Kind: "text", Body: "我投了随便", ReplyTo: m.Seq})
	noErr(t, err)
	if re.Reply == nil || re.Reply.Kind != "poll" || re.Reply.Text != "中午吃哪家" {
		t.Fatalf("the quote of a poll: %+v", re.Reply)
	}

	// nobody outside the group learns of it
	zed := old(t)
	_, err = a.OwnPollVote(ctx, zed, p.ID, []int{0}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OwnPollEnd(ctx, zed, p.ID, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OwnPolls(ctx, zed, gid, []int64{p.ID}, "zh")
	wantCode(t, err, "NOT_MEMBER")
	// nor through another group they are in
	other := ownGroup(t, zed)
	if vs, err := a.OwnPolls(ctx, zed, other, []int64{p.ID}, "zh"); err != nil || len(vs) != 0 {
		t.Fatalf("a poll asked for through another group: %s %v", toJSON(t, vs), err)
	}

	// ended before its time: not by any member, by its starter
	_, err = a.OwnPollEnd(ctx, cat, p.ID, "zh")
	wantCode(t, err, "ADMIN_ONLY")
	v, err = a.OwnPollEnd(ctx, bob, p.ID, "zh")
	noErr(t, err)
	if v.State != "ended" || v.EndedBy != "starter" || !v.Counts || v.CanEnd || toJSON(t, pollCounts(v)) != "[1,0,2]" || time.Since(v.EndsAt) > time.Minute {
		t.Fatalf("ended by its starter: %s", toJSON(t, v))
	}
	_, err = a.OwnPollVote(ctx, cat, p.ID, []int{0}, "zh")
	wantCode(t, err, "POLL_ENDED")
	_, err = a.OwnPollVote(ctx, bob, p.ID, []int{0}, "zh")
	wantCode(t, err, "POLL_ENDED")
	// ended again: the same poll
	v, err = a.OwnPollEnd(ctx, ann, p.ID, "zh")
	noErr(t, err)
	if v.State != "ended" || v.EndedBy != "starter" {
		t.Fatalf("ended twice: %s", toJSON(t, v))
	}

	// one that names nobody, of several answers, open for an hour
	m2, err := startPoll(ann, gid, app.OwnPollIn{Question: "周末去哪", Options: pollTexts("爬山", "海边", "在家"), Multi: true, Hours: 1})
	noErr(t, err)
	p2 := m2.Poll
	if left := time.Until(p2.EndsAt); p2.Named || !p2.Multi || left < 59*time.Minute || left > 61*time.Minute {
		t.Fatalf("the second poll: %s", toJSON(t, p2))
	}
	_, err = a.OwnPollVote(ctx, cat, p2.ID, []int{1, 0, 1}, "zh")
	noErr(t, err)
	v, err = a.OwnPollVote(ctx, dan, p2.ID, []int{1}, "zh")
	noErr(t, err)
	if v.Voters != 2 || toJSON(t, pollCounts(v)) != "[1,2,0]" || toJSON(t, v.Voted) != "[1]" {
		t.Fatalf("several answers: %s", toJSON(t, v))
	}
	for _, o := range v.Options {
		if o.Who != nil {
			t.Fatalf("a poll that names nobody names someone: %s", toJSON(t, v))
		}
	}
	if v := pollOf(t, cat, gid, m2.ID); toJSON(t, v.Voted) != "[0,1]" {
		t.Fatalf("what one chose: %s", toJSON(t, v))
	}
	// the owner ends a member's poll, an admin too; here its time comes
	_, err = a.DB.Exec(ctx, `UPDATE own_polls SET ends_at = now() - interval '1 minute' WHERE id=$1`, p2.ID)
	noErr(t, err)
	if v := pollOf(t, bob, gid, m2.ID); v.State != "ended" || v.EndedBy != "" || !v.Counts || v.CanEnd || toJSON(t, pollCounts(v)) != "[1,2,0]" {
		t.Fatalf("when its time came, to one who did not vote: %s", toJSON(t, v))
	}
	_, err = a.OwnPollVote(ctx, bob, p2.ID, []int{0}, "zh")
	wantCode(t, err, "POLL_ENDED")

	// three open at a time; ended ones do not count
	var open []*app.GroupMsg
	for i := range 3 {
		x, err := startPoll(cat, gid, app.OwnPollIn{Question: "第" + string(rune('一'+i)) + "个", Options: pollTexts("好", "不好")})
		noErr(t, err)
		open = append(open, x)
	}
	_, err = startPoll(dan, gid, app.OwnPollIn{Question: "第四个", Options: pollTexts("好", "不好")})
	wantCode(t, err, "POLLS_OPEN")
	// the owner ends a member's
	v, err = a.OwnPollEnd(ctx, ann, open[0].Poll.ID, "zh")
	noErr(t, err)
	if v.State != "ended" || v.EndedBy != "keeper" {
		t.Fatalf("ended by the owner: %s", toJSON(t, v))
	}
	// its starter takes one back: gone with its votes' meaning, and room for another
	_, err = a.OwnPollVote(ctx, dan, open[1].Poll.ID, []int{0}, "zh")
	noErr(t, err)
	noErr(t, a.GroupRecall(ctx, cat, gid, open[1].Seq))
	if x := seesMsg(groupPage(t, dan, gid), open[1].ID); x == nil || x.Kind != "deleted" || x.Poll != nil {
		t.Fatalf("a poll taken back: %+v", x)
	}
	_, err = a.OwnPollVote(ctx, dan, open[1].Poll.ID, []int{1}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OwnPollEnd(ctx, cat, open[1].Poll.ID, "zh")
	wantCode(t, err, "NOT_FOUND")
	if vs, err := a.OwnPolls(ctx, dan, gid, []int64{open[1].Poll.ID}, "zh"); err != nil || len(vs) != 0 {
		t.Fatalf("a poll taken back, asked again: %s %v", toJSON(t, vs), err)
	}
	for _, q := range []string{"第四个", "第五个"} {
		_, err = startPoll(dan, gid, app.OwnPollIn{Question: q, Options: pollTexts("好", "不好")})
		noErr(t, err)
	}
	_, err = startPoll(dan, gid, app.OwnPollIn{Question: "第六个", Options: pollTexts("好", "不好")})
	wantCode(t, err, "POLLS_OPEN")
	// the owner deletes a member's poll
	noErr(t, a.DeleteOwnMsg(ctx, ann, gid, open[2].Seq))
	_, err = a.OwnPollVote(ctx, dan, open[2].Poll.ID, []int{1}, "zh")
	wantCode(t, err, "NOT_FOUND")

	// the words that never go out stop a poll's question and its answers
	bad := word("zang")
	_, err = a.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: bad, Kind: "block", Rule: 1})
	noErr(t, err)
	_, err = startPoll(ann, gid, app.OwnPollIn{Question: "选一个", Options: pollTexts("好", bad)})
	wantCode(t, err, "WORDS_BLOCKED")
	_, err = startPoll(ann, gid, app.OwnPollIn{Question: bad, Options: pollTexts("好", "不好")})
	wantCode(t, err, "WORDS_BLOCKED")

	// one who may not speak starts none, and still votes
	six, err := startPoll(ann, gid, app.OwnPollIn{Question: "第六个", Options: pollTexts("好", "不好"), Named: true})
	noErr(t, err)
	noErr(t, a.MuteOwnMember(ctx, ann, gid, handleOf(t, dan), 60))
	_, err = startPoll(dan, gid, app.OwnPollIn{Question: "禁言了", Options: pollTexts("好", "不好")})
	wantCode(t, err, "GROUP_CANT_SPEAK")
	_, err = a.OwnPollVote(ctx, dan, six.Poll.ID, []int{1}, "zh")
	noErr(t, err)
	// one who left votes no more; what they chose stays counted
	noErr(t, a.LeaveGroup(ctx, dan, gid))
	_, err = a.OwnPollVote(ctx, dan, six.Poll.ID, []int{0}, "zh")
	wantCode(t, err, "NOT_FOUND")
	v, err = a.OwnPollVote(ctx, cat, six.Poll.ID, []int{1}, "zh")
	noErr(t, err)
	if v.Voters != 2 || toJSON(t, pollCounts(v)) != "[0,2]" || pollNames(v.Options[1]) != "丹,猫" {
		t.Fatalf("after one left: %s", toJSON(t, v))
	}

	// reported: the platform reads what it asks and its answers, never who chose what
	noErr(t, a.ReportInGroup(ctx, cat, gid, app.GroupReportIn{Seq: six.Seq, Reason: "spam"}))
	view, err := a.AdminOwnGroupOf(ctx, gid)
	noErr(t, err)
	if len(view.Reports) != 1 || view.Reports[0].MsgKind != "poll" || view.Reports[0].Body != "[投票] 第六个\n1. 好\n2. 不好" {
		t.Fatalf("the platform's page: %s", toJSON(t, view.Reports))
	}
	if js := toJSON(t, view); strings.Contains(js, `"q"`) || strings.Contains(js, "voted") {
		t.Fatalf("the platform's page shows how a poll is kept: %s", js)
	}
	c, err := a.ModCaseDetail(ctx, openCaseOf(t, "gmsg", six.ID))
	noErr(t, err)
	if c.Content == nil || c.Content.Body != "[投票] 第六个\n1. 好\n2. 不好" {
		t.Fatalf("the case: %s", toJSON(t, c.Content))
	}
	// taken down: gone, and no vote goes in
	noErr(t, a.DecideCase(ctx, adminActor(t), openCaseOf(t, "gmsg", six.ID), app.DecideIn{Decision: "remove", Rule: 3}))
	_, err = a.OwnPollVote(ctx, bob, six.Poll.ID, []int{0}, "zh")
	wantCode(t, err, "NOT_FOUND")
	if x := seesMsg(groupPage(t, bob, gid), six.ID); x == nil || x.Kind != "deleted" || x.Poll != nil {
		t.Fatalf("a poll taken down: %+v", x)
	}

	// a group that was closed: nothing more
	last, err := startPoll(bob, gid, app.OwnPollIn{Question: "解散前", Options: pollTexts("好", "不好")})
	noErr(t, err)
	noErr(t, a.DissolveOwnGroup(ctx, ann, gid))
	_, err = a.OwnPollVote(ctx, bob, last.Poll.ID, []int{0}, "zh")
	if err == nil {
		t.Fatal("a vote in a group that was closed")
	}
}

// A poll that three people reported is folded like any message (ZQ23): the
// others read that it waits for the platform and vote no more; its starter
// still reads it. One who came in later than the group lets them read back
// to has no poll to vote in.
func TestOwnGroupPollReported(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.StopPct = 100 })
	ann, bob, cat, dan, eve := old(t), old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat, dan, eve)
	m, err := startPoll(bob, gid, app.OwnPollIn{Question: "加我领红包", Options: pollTexts("要", "不要"), Named: true})
	noErr(t, err)
	_, err = a.OwnPollVote(ctx, cat, m.Poll.ID, []int{0}, "zh")
	noErr(t, err)
	for _, who := range []int64{ann, cat, dan} {
		noErr(t, a.ReportInGroup(ctx, who, gid, app.GroupReportIn{Seq: m.Seq, Reason: "spam"}))
	}
	if st := msgStatus(t, m.ID); st != "folded" {
		t.Fatalf("after three people: %s", st)
	}
	if x := seesMsg(groupPage(t, eve, gid), m.ID); x == nil || x.Kind != "deleted" || x.DeletedBy != "reported" || x.Poll != nil {
		t.Fatalf("the group reads that it waits for the platform: %+v", x)
	}
	_, err = a.OwnPollVote(ctx, eve, m.Poll.ID, []int{0}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OwnPollVote(ctx, cat, m.Poll.ID, []int{1}, "zh") // nor is a vote changed
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OwnPollEnd(ctx, ann, m.Poll.ID, "zh")
	wantCode(t, err, "NOT_FOUND")
	if vs, err := a.OwnPolls(ctx, eve, gid, []int64{m.Poll.ID}, "zh"); err != nil || len(vs) != 0 {
		t.Fatalf("asked again by one of the others: %s %v", toJSON(t, vs), err)
	}
	// its starter still reads it, with the vote that went in before
	x := seesMsg(groupPage(t, bob, gid), m.ID)
	if x == nil || x.Kind != "poll" || x.Poll == nil || x.Poll.Voters != 1 {
		t.Fatalf("its starter still reads it: %+v", x)
	}
	// a folded poll does not count as one of the three that are open
	for _, q := range []string{"一", "二", "三"} {
		_, err = startPoll(ann, gid, app.OwnPollIn{Question: q, Options: pollTexts("好", "不好")})
		noErr(t, err)
	}
}

// The same poll sent to group after group is stopped like the same words
// (ZQ20). That a store's group takes no poll of a member's: TestGroupSpeaking.
func TestOwnGroupPollsElsewhere(t *testing.T) {
	need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.FloodGroups = 3 })
	ann := old(t)
	p := app.OwnPollIn{Question: "加我领红包 " + word("hb"), Options: pollTexts("要", "不要")}
	for i := range 3 {
		_, err := startPoll(ann, ownGroup(t, ann), p)
		if i < 2 {
			noErr(t, err)
		} else {
			wantCode(t, err, "GROUP_FLOOD")
		}
	}
	// another question is another poll
	p.Question = "今天吃啥 " + word("cs")
	_, err := startPoll(ann, ownGroup(t, ann), p)
	noErr(t, err)
}
