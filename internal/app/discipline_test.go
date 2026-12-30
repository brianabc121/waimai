package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The store's rules, warnings and praise (docs/STAFF_REQUEST_DESIGN.md §8,
// §17.5): rules read and read again when changed; a warning carrying the
// clockings, signed for, explained; the same rule again suggests the next
// level; a final warning's days to explain, its review and reminders; a
// refusal before a witness; revoked and expired ones do not count; who may
// do what.

func rulesIn(t *testing.T, f *rqFixture) map[string]*app.StoreRule {
	t.Helper()
	rules, err := testApp.StoreRulesOf(context.Background(), f.owner, f.s.branchID, "zh")
	noErr(t, err)
	out := map[string]*app.StoreRule{}
	for _, r := range rules {
		out[r.Cat] = r
	}
	return out
}

func TestDisciplineRules(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	// only the owner writes the rules
	_, err := a.AddStoreRules(ctx, f.mgr, f.s.branchID, []app.StoreRuleInput{{Cat: "other", Body: "x"}})
	wantCode(t, err, "OWNER_ONLY")
	_, err = a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{{Cat: "nap", Body: "x"}})
	wantCode(t, err, "VALIDATION")
	ids, err := a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{
		{Cat: "attendance", Body: "按排班准时到店，超过 5 分钟算迟到", Suggest: "一个月 3 次：书面警告", Level: "note"},
		{Cat: "grooming", Body: "上班戴帽子和口罩"},
		{Cat: "cash", Body: "收钱当面点清", Level: "written"},
	})
	noErr(t, err)
	if len(ids) != 3 {
		t.Fatalf("ids %v", ids)
	}
	// a rule for another store only is not this store's
	other := newStore(t, true)
	_, err = a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{{Cat: "other", Body: "x", Branches: []int64{other.branchID}}})
	wantCode(t, err, "VALIDATION")
	rules := rulesIn(t, f)
	if rules["attendance"].No != 1 || rules["cash"].No != 3 || rules["cash"].Level != "written" || !rules["grooming"].Here ||
		rules["attendance"].Staff < 3 || rules["attendance"].Read != 0 {
		t.Fatalf("rules %+v %+v", rules["attendance"], rules["cash"])
	}

	// 小林 has three to read; reads them all; the owner reads none
	mine, err := a.MyStoreRulesOf(ctx, f.lin, f.s.branchID, "zh")
	noErr(t, err)
	if mine.Unread != 3 || len(mine.Rules) != 3 || mine.Rules[0].ReadAt != nil {
		t.Fatalf("mine %+v", mine)
	}
	seen := rulesSeen(mine)
	n, err := a.ReadStoreRules(ctx, f.lin, f.s.branchID, seen)
	noErr(t, err)
	if mine, _ = a.MyStoreRulesOf(ctx, f.lin, f.s.branchID, "zh"); n != 3 || mine.Unread != 0 || mine.Rules[0].ReadAt == nil {
		t.Fatalf("read %d %+v", n, mine)
	}
	if n, _ = a.ReadStoreRules(ctx, f.lin, f.s.branchID, seen); n != 0 {
		t.Fatalf("read again %d", n)
	}
	if rulesIn(t, f)["attendance"].Read != 1 {
		t.Fatal("one has read it")
	}
	// a new suggestion is no new wording; a new wording is read again
	att := rules["attendance"]
	r, err := a.SaveStoreRule(ctx, f.owner, f.s.branchID, att.ID, app.StoreRuleInput{Cat: "attendance", Body: att.Body, Suggest: "一个月 3 次：最后警告", Level: "written"})
	noErr(t, err)
	if r.Version != 1 {
		t.Fatalf("version %d", r.Version)
	}
	r, err = a.SaveStoreRule(ctx, f.owner, f.s.branchID, att.ID, app.StoreRuleInput{Cat: "attendance", Body: "按排班准时到店，超过 5 分钟算迟到；有事提前请假", Level: "note"})
	noErr(t, err)
	if mine, _ = a.MyStoreRulesOf(ctx, f.lin, f.s.branchID, "zh"); r.Version != 2 || mine.Unread != 1 {
		t.Fatalf("v2 %d, unread %d", r.Version, mine.Unread)
	}
	for _, x := range mine.Rules {
		if x.ReadOld != (x.ID == att.ID) || (x.ReadAt == nil) != (x.ID == att.ID) {
			t.Fatalf("rule %d: read old %v, read at %v", x.No, x.ReadOld, x.ReadAt)
		}
	}
	// stopped: not to read, not to warn on
	off := false
	_, err = a.SaveStoreRule(ctx, f.owner, f.s.branchID, rules["grooming"].ID, app.StoreRuleInput{Cat: "grooming", Body: "上班戴帽子和口罩", Active: &off})
	noErr(t, err)
	if mine, _ = a.MyStoreRulesOf(ctx, f.lin, f.s.branchID, "zh"); len(mine.Rules) != 2 {
		t.Fatalf("stopped shows: %d", len(mine.Rules))
	}
	gid := rules["grooming"].ID
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "warning", Level: "note", UserID: f.linID, RuleID: &gid,
		Facts: "没戴帽子", Send: true}, time.Now())
	wantCode(t, err, "VALIDATION")

	// settings: the Philippines give five days to explain
	s, err := a.DisciplineSettingsOf(ctx, f.mgr, f.s.branchID)
	noErr(t, err)
	if s.ExplainDefault != 5 || s.ExplainDays != nil || s.NoteMonths != 6 || s.FinalMonths != 12 {
		t.Fatalf("settings %+v", s)
	}
	_, err = a.SaveDisciplineSettings(ctx, f.mgr, f.s.branchID, *s)
	wantCode(t, err, "OWNER_ONLY")
	s.NoteMonths = 0
	_, err = a.SaveDisciplineSettings(ctx, f.owner, f.s.branchID, *s)
	wantCode(t, err, "VALIDATION")
}

func TestDisciplineWarnings(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	ids, err := a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{
		{Cat: "attendance", Body: "按排班准时到店", Level: "note"},
		{Cat: "cash", Body: "收钱当面点清", Level: "written"},
	})
	noErr(t, err)
	att, cash := ids[0], ids[1]
	noErr(t, func() error {
		_, err := a.ReadStoreRules(ctx, f.lin, f.s.branchID, []app.RuleSeen{{ID: att, Version: 1}})
		return err
	}())

	// last week's rota, and 小林's clockings: late on Monday, early on
	// Tuesday, not there on Wednesday
	lin := fmt.Sprintf("u%d", f.linID)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	mon := f.monday(-1)
	day := func(n int) string { return mon.AddDate(0, 0, n).Format("2006-01-02") }
	at := func(n, h, m int) time.Time {
		return mon.AddDate(0, 0, n).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, day(0), "template"))
	_, err = a.PublishRota(ctx, f.owner, f.s.branchID, day(0), now)
	noErr(t, err)
	for _, c := range [][2]time.Time{{at(0, 9, 12), at(0, 17, 0)}, {at(1, 9, 0), at(1, 16, 30)}, {at(3, 9, 0), at(3, 17, 0)}, {at(4, 9, 0), at(4, 17, 0)}} {
		_, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: &c[0], EndedAt: &c[1], Reason: "test"}, f.owner)
		noErr(t, err)
	}

	// the hint: 小林 read the rule; the clockings marked; a first time is
	// the rule's own level
	h, err := a.StaffActionHint(ctx, f.mgr, f.s.branchID, f.linID, &att, now)
	noErr(t, err)
	if h.Level != "note" || h.Rule.ReadAt == nil || len(h.Same) != 0 || h.HiredOn == nil || h.Months["note"] != 6 {
		t.Fatalf("hint %+v", h)
	}
	marks := map[string]app.ActionMark{}
	for _, m := range h.Marks {
		marks[m.Day] = m
	}
	lates := h.Marks
	if len(h.Marks) != 3 || marks[day(0)].Late != 12 || marks[day(0)].Start != 540 || marks[day(1)].Early != 30 || !marks[day(2)].Absent {
		t.Fatalf("marks %+v", h.Marks)
	}
	// a rule not about attendance brings no clockings; 阿成 did not read it
	if h, err = a.StaffActionHint(ctx, f.mgr, f.s.branchID, f.chengID, &cash, now); err != nil || len(h.Marks) != 0 || h.Rule.ReadAt != nil ||
		h.Level != "written" {
		t.Fatalf("cash hint %+v %v", h, err)
	}

	// who may: not oneself, not the owner, a warning stands on a rule, the
	// facts are a must when it goes
	warn := func(u *app.User, who int64, level string, rule *int64, send bool) (*app.StaffAction, error) {
		return a.NewStaffAction(ctx, u, f.s.branchID, app.ActionInput{Kind: "warning", Level: level, UserID: who, RuleID: rule,
			Facts: "12-02 迟到 12 分钟", Marks: lates, Expect: "按排班准时到店", Send: send}, now)
	}
	_, err = warn(f.mgr, f.mgr.ID, "note", &att, true)
	wantCode(t, err, "SELF")
	_, err = warn(f.mgr, f.owner.ID, "note", &att, true)
	wantCode(t, err, "OWNER")
	_, err = warn(f.mgr, f.linID, "note", nil, true)
	wantCode(t, err, "VALIDATION")
	_, err = warn(f.lin, f.chengID, "note", &att, true)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "warning", Level: "note", UserID: f.linID, RuleID: &att, Send: true}, now)
	wantCode(t, err, "VALIDATION")
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.linID, RuleID: &att, Facts: "x",
		Send: true}, now)
	wantCode(t, err, "VALIDATION")

	// a draft first: 小林 does not see it; then sent, it counts six months
	d, err := warn(f.mgr, f.linID, "note", &att, false)
	noErr(t, err)
	if d.State != "draft" || d.No != "JG-0001" || !d.CanEdit || d.SentAt != nil || *d.Months != 6 {
		t.Fatalf("draft %+v", d)
	}
	if mine, _ := a.MyStaffActionsOf(ctx, f.lin, f.s.branchID, now); len(mine.Items) != 0 {
		t.Fatal("a draft shows to the person")
	}
	_, err = a.MyStaffActionOf(ctx, f.lin, d.ID, "zh", now)
	wantCode(t, err, "NOT_FOUND")
	d, err = a.SaveStaffAction(ctx, f.mgr, f.s.branchID, d.ID, app.ActionInput{Level: "note", UserID: f.linID, RuleID: &att,
		Facts: "12-02 迟到 12 分钟，12-05 迟到 25 分钟", Marks: lates, Expect: "按排班准时到店", Send: true}, now)
	noErr(t, err)
	// the same day six months on, the month's last where it has none such (31 December: 30 June)
	exp := now.In(f.loc).AddDate(0, 6, 0)
	if exp.Day() != now.In(f.loc).Day() {
		exp = exp.AddDate(0, 0, -exp.Day())
	}
	if d.State != "effective" || d.Kind != "warning" || *d.ExpiresOn != exp.Format("2006-01-02") || d.Rule == nil || d.Rule.No != 1 || d.Rule.ReadAt == nil ||
		len(d.Marks) != 3 || d.CanEdit || !d.CanRevoke || !d.CanRefuse || pushes(t, f.linID, "sys.push.jg.note") != 1 {
		t.Fatalf("sent %+v", d)
	}
	_, err = a.SaveStaffAction(ctx, f.mgr, f.s.branchID, d.ID, app.ActionInput{Level: "note", UserID: f.linID, RuleID: &att, Facts: "x"}, now)
	wantCode(t, err, "INVALID_STATE")

	// 小林 signs for it and writes his side; signing again is nothing
	mine, err := a.MyStaffActionsOf(ctx, f.lin, f.s.branchID, now)
	noErr(t, err)
	if mine.ToAck != 1 || !mine.Items[0].CanAck || !mine.Items[0].CanExplain || mine.Items[0].CanRevoke {
		t.Fatalf("mine %+v", mine.Items[0])
	}
	v, err := a.AckStaffAction(ctx, f.lin, d.ID, now)
	noErr(t, err)
	if v.AckAt == nil || v.CanAck {
		t.Fatalf("acked %+v", v)
	}
	_, err = a.AckStaffAction(ctx, f.lin, d.ID, now)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.AckStaffAction(ctx, f.cheng, d.ID, now)
	wantCode(t, err, "NOT_FOUND")
	if v, err = a.ExplainStaffAction(ctx, f.lin, d.ID, "摩托车爆胎", now); err != nil || v.Explain != "摩托车爆胎" || v.State != "effective" ||
		pushes(t, f.mgr.ID, "sys.push.jg.explained") != 1 {
		t.Fatalf("explained %+v %v", v, err)
	}

	// the same rule again: one level up
	if h, _ = a.StaffActionHint(ctx, f.mgr, f.s.branchID, f.linID, &att, now); h.Level != "written" || len(h.Same) != 1 || h.Active != 1 {
		t.Fatalf("again %+v", h)
	}
	w2, err := warn(f.mgr, f.linID, "written", &att, true)
	noErr(t, err)
	if h, _ = a.StaffActionHint(ctx, f.mgr, f.s.branchID, f.linID, &att, now); h.Level != "final" || len(h.Same) != 2 || h.Active != 2 ||
		w2.No != "JG-0002" {
		t.Fatalf("third %+v", h)
	}

	// a final warning: five days to explain (the Philippines), not counting
	// yet; nothing to review before
	fw, err := warn(f.mgr, f.linID, "final", &att, true)
	noErr(t, err)
	if fw.State != "explaining" || fw.ExpiresOn != nil || fw.ExplainUntil.Sub(*fw.SentAt) != 5*24*time.Hour || fw.CanReview ||
		pushes(t, f.linID, "sys.push.jg.final") != 1 {
		t.Fatalf("final %+v", fw)
	}
	_, err = a.ReviewStaffAction(ctx, f.mgr, f.s.branchID, fw.ID, "keep", "", 0, now)
	wantCode(t, err, "INVALID_STATE")
	// 小林 explains: it waits for review; the manager lessens it to a written
	// warning, with a reason; a written warning counts its own twelve months
	if v, err = a.ExplainStaffAction(ctx, f.lin, fw.ID, "那天孩子生病", now); err != nil || v.State != "review" {
		t.Fatalf("explained final %+v %v", v, err)
	}
	if n, _ := a.RequestBadge(ctx, f.mgr, f.s.branchID); n != 1 {
		t.Fatalf("badge %d", n)
	}
	_, err = a.ReviewStaffAction(ctx, f.mgr, f.s.branchID, fw.ID, "lessen", "", 0, now)
	wantCode(t, err, "VALIDATION")
	v, err = a.ReviewStaffAction(ctx, f.mgr, f.s.branchID, fw.ID, "lessen", "第一次，孩子生病", 0, now)
	noErr(t, err)
	exp12 := now.In(f.loc).AddDate(0, 12, 0).Format("2006-01-02")
	if v.State != "effective" || v.Level != "written" || v.FromLevel != "final" || v.Review != "lessen" || *v.ExpiresOn != exp12 ||
		v.ReviewedBy != "老王" || pushes(t, f.linID, "sys.push.jg.reviewed_lessen") != 1 || v.CanExplain {
		t.Fatalf("lessened %+v", v)
	}
	if n, _ := a.RequestBadge(ctx, f.mgr, f.s.branchID); n != 0 {
		t.Fatalf("badge after %d", n)
	}

	// another final warning, left without a word: the day before its end
	// 小林 is told, at its end the manager is asked to review, once each;
	// the owner keeps it
	fw2, err := warn(f.mgr, f.linID, "final", &att, true)
	noErr(t, err)
	remind := func(at time.Time) int {
		n, err := a.RemindActionsAt(ctx, at)
		noErr(t, err)
		return n
	}
	if remind(now.Add(4*24*time.Hour+time.Hour)) != 1 || remind(now.Add(4*24*time.Hour+2*time.Hour)) != 0 ||
		pushes(t, f.linID, "sys.push.jg.explain_end") != 1 {
		t.Fatal("explain_end reminder")
	}
	later := now.Add(5*24*time.Hour + time.Minute)
	if remind(later) != 1 || remind(later) != 0 || pushes(t, f.mgr.ID, "sys.push.jg.review_due") != 1 {
		t.Fatal("review reminder")
	}
	if v, _ = a.StaffActionOf(ctx, f.owner, f.s.branchID, fw2.ID, later); v.State != "review" || !v.CanReview {
		t.Fatalf("waits %+v", v)
	}
	if v, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fw2.ID, "keep", "", 0, later); err != nil || v.State != "effective" || v.Level != "final" {
		t.Fatalf("kept %+v %v", v, err)
	}
	// a final warning dropped on review: revoked, not counting
	fw3, err := warn(f.mgr, f.linID, "final", &att, true)
	noErr(t, err)
	if v, err = a.ReviewStaffAction(ctx, f.mgr, f.s.branchID, fw3.ID, "drop", "看错了排班", 0, later); err != nil || v.State != "revoked" {
		t.Fatalf("dropped %+v %v", v, err)
	}

	// 阿成 would not sign: a witness, not himself nor who records it
	cw, err := warn(f.mgr, f.chengID, "written", &cash, true)
	noErr(t, err)
	_, err = a.RefusedStaffAction(ctx, f.mgr, f.s.branchID, cw.ID, &f.chengID, "", now)
	wantCode(t, err, "VALIDATION")
	_, err = a.RefusedStaffAction(ctx, f.mgr, f.s.branchID, cw.ID, nil, "", now)
	wantCode(t, err, "VALIDATION")
	if v, err = a.RefusedStaffAction(ctx, f.mgr, f.s.branchID, cw.ID, &f.linID, "", now); err != nil || v.RefusedAt == nil || v.Witness != "小林" ||
		v.CanRefuse {
		t.Fatalf("refused %+v %v", v, err)
	}
	// revoked by the owner: stays on file, does not count, 阿成 is told
	if v, err = a.RevokeStaffAction(ctx, f.owner, f.s.branchID, cw.ID, "", now); err == nil {
		t.Fatal("a reason is a must")
	}
	if v, err = a.RevokeStaffAction(ctx, f.owner, f.s.branchID, cw.ID, "钱是别人收的", now); err != nil || v.State != "revoked" || v.CanRevoke ||
		pushes(t, f.chengID, "sys.push.jg.revoked") != 1 {
		t.Fatalf("revoked %+v %v", v, err)
	}
	if h, _ = a.StaffActionHint(ctx, f.mgr, f.s.branchID, f.chengID, &cash, now); h.Active != 0 || len(h.Same) != 0 {
		t.Fatalf("revoked counts %+v", h)
	}
	if mine, _ = a.MyStaffActionsOf(ctx, f.cheng, f.s.branchID, now); mine.ToAck != 0 || mine.Items[0].CanExplain {
		t.Fatalf("revoked asks %+v", mine.Items[0])
	}

	// months over: on file as expired, not counting toward the next level
	_, err = a.DB.Exec(ctx, `UPDATE staff_actions SET expires_on = (now() AT TIME ZONE 'Asia/Manila')::date - 1 WHERE id=$1`, d.ID)
	noErr(t, err)
	if v, _ = a.StaffActionOf(ctx, f.mgr, f.s.branchID, d.ID, now); v.State != "expired" {
		t.Fatalf("expired %+v", v.State)
	}
	if h, _ = a.StaffActionHint(ctx, f.mgr, f.s.branchID, f.linID, &att, now); len(h.Same) != 3 {
		t.Fatalf("expired counts %d", len(h.Same))
	}

	// praise: sent at once, seen; only the owner warns a manager
	p, err := a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.chengID,
		Facts: "顾客点名表扬", Send: true}, now)
	noErr(t, err)
	if p.No != "JL-0001" || p.State != "effective" || p.ExpiresOn != nil || pushes(t, f.chengID, "sys.push.jg.praise") != 1 {
		t.Fatalf("praise %+v", p)
	}
	if v, err = a.AckStaffAction(ctx, f.cheng, p.ID, now); err != nil || v.SeenAt == nil {
		t.Fatalf("seen %+v %v", v, err)
	}
	mgr2 := uniq("mgr2")
	m2, err := a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: mgr2, Password: "password1", DisplayName: "阿May", Role: "manager"})
	noErr(t, err)
	_, err = warn(f.mgr, m2, "note", &att, true)
	wantCode(t, err, "OWNER_ONLY")

	// the box: the manager's, with what waits for review; a cashier without
	// the permission sees nothing
	box, err := a.StaffActionsOf(ctx, f.mgr, f.s.branchID, app.ActionQuery{Kind: "warning"}, now)
	noErr(t, err)
	if len(box.Items) != 6 || box.Review != 0 || len(box.People) < 3 {
		t.Fatalf("box %d %d %d", len(box.Items), box.Review, len(box.People))
	}
	cashier := uniq("cash")
	_, err = a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: cashier, Password: "password1", DisplayName: "收银", Role: "cashier"})
	noErr(t, err)
	_, err = a.StaffActionsOf(ctx, userByLogin(t, cashier), f.s.branchID, app.ActionQuery{}, now)
	wantCode(t, err, "FORBIDDEN")
}

// rulesSeen is the rules as the page showed them.
func rulesSeen(m *app.MyStoreRules) []app.RuleSeen {
	var out []app.RuleSeen
	for _, r := range m.Rules {
		out = append(out, app.RuleSeen{ID: r.ID, Version: r.Version})
	}
	return out
}
