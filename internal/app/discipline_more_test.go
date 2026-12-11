package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Suggestions, the honour board and a person's file
// (docs/STAFF_REQUEST_DESIGN.md §8.2, §8.4, §8.5): late three times this
// month suggests a warning, last month's full attendance and checklists all
// on time and five stars from customers suggest praise; a suggestion goes
// once written from or set aside; the board shows only praise the person
// agreed to show, never money; the file shows each part to who may read it.

func hintsOf(t *testing.T, u *app.User, branchID int64, now time.Time) map[string]app.DisciplineHint {
	t.Helper()
	hs, err := testApp.StaffActionHints(context.Background(), u, branchID, now)
	noErr(t, err)
	out := map[string]app.DisciplineHint{}
	for _, h := range hs {
		out[h.Key] = h
	}
	return out
}

// checklistMonth puts a checklist done by one person on the given days, each
// day one item, done late on the days in late.
func checklistMonth(t *testing.T, branchID, userID int64, loc *time.Location, days []string, late map[string]bool) {
	t.Helper()
	ctx, a := context.Background(), testApp
	var list int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO checklists (merchant_id, branch_id, name) SELECT merchant_id, id, '开店' FROM branches WHERE id=$1
		RETURNING id`, branchID).Scan(&list))
	for _, d := range days {
		day, err := time.ParseInLocation("2006-01-02", d, loc)
		noErr(t, err)
		start, due := day.Add(8*time.Hour), day.Add(9*time.Hour)
		var run int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO checklist_runs (checklist_id, branch_id, day, seq, user_id, name, starts_at, due_at, closes_at,
			status, done_at) VALUES ($1,$2,$3,1,$4,'开店',$5,$6,$6,'done',$6) RETURNING id`, list, branchID, d, userID, start, due).Scan(&run))
		lateMin := 0
		if late[d] {
			lateMin = 12
		}
		_, err = a.DB.Exec(ctx, `INSERT INTO checklist_marks (run_id, name, method, due_at, status, done_by, done_at, late_min)
			VALUES ($1,'开灯','tick',$2,'done',$3,$2,$4)`, run, due, userID, lateMin)
		noErr(t, err)
	}
}

func TestDisciplineHints(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	ids, err := a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{
		{Cat: "cash", Body: "收钱当面点清"},
		{Cat: "attendance", Body: "按排班准时到店", Level: "note"},
	})
	noErr(t, err)
	att := ids[1]
	// the 20th of October; September is last month
	at := func(m time.Month, d, h, min int) time.Time { return time.Date(2026, m, d, h, min, 0, 0, f.loc) }
	now := at(10, 20, 12, 0)

	// 小林 on the rota every weekday since the end of August: every shift
	// of September on time, late three times in October
	lin := fmt.Sprintf("u%d", f.linID)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	for mon := at(8, 31, 0, 0); !mon.After(at(10, 19, 0, 0)); mon = mon.AddDate(0, 0, 7) {
		noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, mon.Format("2006-01-02"), "template"))
		_, err = a.PublishRota(ctx, f.owner, f.s.branchID, mon.Format("2006-01-02"), now)
		noErr(t, err)
	}
	lateOn := map[string]int{"2026-10-06": 15, "2026-10-08": 20, "2026-10-13": 30}
	september := 0
	for d := at(9, 1, 0, 0); !d.After(at(10, 20, 0, 0)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		if d.Month() == time.September {
			september++
		}
		on := d.Add(9*time.Hour + time.Duration(lateOn[d.Format("2006-01-02")])*time.Minute)
		off := d.Add(17 * time.Hour)
		_, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: &on, EndedAt: &off, Reason: "test"}, f.owner)
		noErr(t, err)
	}
	// 阿成 did September's checklist on time, twelve days; 老王 once late
	var sept []string
	for d := 1; d <= 12; d++ {
		sept = append(sept, fmt.Sprintf("2026-09-%02d", d))
	}
	checklistMonth(t, f.s.branchID, f.chengID, f.loc, sept, nil)
	checklistMonth(t, f.s.branchID, f.mgr.ID, f.loc, sept, map[string]bool{"2026-09-03": true})

	late, full, ck := fmt.Sprintf("late:%d:2026-10", f.linID), fmt.Sprintf("attendance:%d:2026-09", f.linID),
		fmt.Sprintf("checklist:%d:2026-09", f.chengID)
	hs := hintsOf(t, f.mgr, f.s.branchID, now)
	if len(hs) != 3 || hs[late].Count != 3 || !slices.Equal(hs[late].Days, []string{"2026-10-06", "2026-10-08", "2026-10-13"}) ||
		hs[late].RuleID == nil || *hs[late].RuleID != att || hs[late].Name != "小林" || hs[full].Count != september ||
		hs[ck].Count != 12 || hs[ck].Name != "阿成" {
		t.Fatalf("hints %+v", hs)
	}
	// the owner sees 老王 too, whose checklist was late once: nothing for him
	if hs := hintsOf(t, f.owner, f.s.branchID, now); len(hs) != 3 {
		t.Fatalf("owner's hints %+v", hs)
	}
	// late four times before it says anything: nothing late yet
	set, err := a.DisciplineSettingsOf(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	if set.LateHint != 3 || set.HonorBoard {
		t.Fatalf("settings %+v", set)
	}
	set.LateHint = 4
	_, err = a.SaveDisciplineSettings(ctx, f.owner, f.s.branchID, *set)
	noErr(t, err)
	if _, ok := hintsOf(t, f.mgr, f.s.branchID, now)[late]; ok {
		t.Fatal("late four times is the line now")
	}
	set.LateHint = 3
	_, err = a.SaveDisciplineSettings(ctx, f.owner, f.s.branchID, *set)
	noErr(t, err)

	// a suggestion is written into its own kind, for its own person
	in := app.ActionInput{Kind: "warning", Level: "note", UserID: f.chengID, RuleID: &att, Facts: "本月迟到 3 次", Hint: late, Send: true}
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, in, now)
	wantCode(t, err, "VALIDATION")
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.linID, Facts: "x",
		Hint: late, Send: true}, now)
	wantCode(t, err, "VALIDATION")
	// the manager writes the warning from it: it goes
	in.UserID = f.linID
	w, err := a.NewStaffAction(ctx, f.mgr, f.s.branchID, in, now)
	noErr(t, err)
	if w.Hint != late || w.State != "effective" {
		t.Fatalf("warning %+v", w)
	}
	if _, ok := hintsOf(t, f.mgr, f.s.branchID, now)[late]; ok {
		t.Fatal("the late suggestion is in hand")
	}
	// a draft for someone else drops the suggestion it came from
	d, err := a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.chengID, Facts: "清单全准时",
		Hint: ck}, now)
	noErr(t, err)
	if _, ok := hintsOf(t, f.mgr, f.s.branchID, now)[ck]; ok {
		t.Fatal("a draft written from it takes it")
	}
	d, err = a.SaveStaffAction(ctx, f.mgr, f.s.branchID, d.ID, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.linID,
		Facts: "清单全准时"}, now)
	noErr(t, err)
	if d.Hint != "" {
		t.Fatalf("draft for another %+v", d)
	}
	if _, ok := hintsOf(t, f.mgr, f.s.branchID, now)[ck]; !ok {
		t.Fatal("the suggestion is back")
	}
	noErr(t, a.DropStaffAction(ctx, f.mgr, f.s.branchID, d.ID, now))
	// set aside: it does not come back; a made-up key is refused
	noErr(t, a.DropStaffActionHint(ctx, f.mgr, f.s.branchID, full))
	noErr(t, a.DropStaffActionHint(ctx, f.mgr, f.s.branchID, full))
	wantCode(t, a.DropStaffActionHint(ctx, f.mgr, f.s.branchID, "nap:1:x"), "VALIDATION")
	wantCode(t, a.DropStaffActionHint(ctx, f.cheng, f.s.branchID, ck), "FORBIDDEN")
	if hs := hintsOf(t, f.mgr, f.s.branchID, now); len(hs) != 1 || hs[ck].Kind != "checklist" {
		t.Fatalf("hints left %+v", hs)
	}

	// praise for 阿成 from the checklist suggestion, a bonus for 小林
	p, err := a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.chengID,
		Facts: "9 月每日清单 12 项全部准时\n谢谢你", Hint: ck, Send: true}, now)
	noErr(t, err)
	if len(hintsOf(t, f.mgr, f.s.branchID, now)) != 0 {
		t.Fatal("no suggestion left")
	}
	_, err = a.NewStaffAction(ctx, f.owner, f.s.branchID, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID,
		Facts: "9 月全勤", Amount: 20000, How: "payroll", Send: true}, now)
	noErr(t, err)

	// the honour board is off: nothing to show, nothing to put there
	mine, err := a.MyStaffActionsOf(ctx, f.cheng, f.s.branchID, now)
	noErr(t, err)
	if mine.Honor != nil || mine.Items[0].CanPublic {
		t.Fatalf("board off %+v %+v", mine.Honor, mine.Items[0])
	}
	_, err = a.SetStaffActionPublic(ctx, f.cheng, p.ID, true, now)
	wantCode(t, err, "INVALID_STATE")
	// on: 阿成 may put his praise there; until he does it is empty
	set.HonorBoard = true
	_, err = a.SaveDisciplineSettings(ctx, f.owner, f.s.branchID, *set)
	noErr(t, err)
	if mine, _ = a.MyStaffActionsOf(ctx, f.cheng, f.s.branchID, now); mine.Honor == nil || mine.Honor.Month != "2026-10" ||
		len(mine.Honor.Items) != 0 || !mine.Items[0].CanPublic {
		t.Fatalf("board on %+v", mine)
	}
	_, err = a.SetStaffActionPublic(ctx, f.lin, p.ID, true, now)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.SetStaffActionPublic(ctx, f.lin, w.ID, true, now)
	wantCode(t, err, "INVALID_STATE")
	one, err := a.SetStaffActionPublic(ctx, f.cheng, p.ID, true, now)
	noErr(t, err)
	if !one.Public || !one.CanPublic {
		t.Fatalf("public %+v", one)
	}
	// 小林 sees 阿成's praise, the first line only; his own bonus he did not show
	theirs, err := a.MyStaffActionsOf(ctx, f.lin, f.s.branchID, now)
	noErr(t, err)
	if b := theirs.Honor; b == nil || len(b.Items) != 1 || b.Items[0].Name != "阿成" || b.Items[0].Reason != "9 月每日清单 12 项全部准时" ||
		b.Items[0].Level != "praise" || b.Items[0].Day != "2026-10-20" {
		t.Fatalf("board %+v", theirs.Honor)
	}
	// next month it is a new board; taken off, it is gone
	if theirs, _ = a.MyStaffActionsOf(ctx, f.lin, f.s.branchID, at(11, 2, 12, 0)); len(theirs.Honor.Items) != 0 {
		t.Fatalf("November %+v", theirs.Honor)
	}
	_, err = a.SetStaffActionPublic(ctx, f.cheng, p.ID, false, now)
	noErr(t, err)
	if theirs, _ = a.MyStaffActionsOf(ctx, f.lin, f.s.branchID, now); len(theirs.Honor.Items) != 0 {
		t.Fatalf("taken off %+v", theirs.Honor)
	}
	set.LateHint = 32
	_, err = a.SaveDisciplineSettings(ctx, f.owner, f.s.branchID, *set)
	wantCode(t, err, "VALIDATION")
}

// Five stars from a customer for the person who served them (§8.4).
func TestDisciplineHintsFromReviews(t *testing.T) {
	s := newHairShop(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	owner := userByLogin(t, s.ownerName)
	kenName := uniq("ken")
	kenID, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: kenName, Password: "password1", DisplayName: "Ken", Role: "staff"})
	noErr(t, err)
	// Ken signs in as kenName; booked while he is only a name (an account
	// would want him on the rota), rated once he is the account
	link := func(id any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE service_staff SET user_id=$1 WHERE id=$2`, id, s.staff["Ken"])
		noErr(t, err)
	}
	day := 0
	review := func(stars int, comment string) {
		t.Helper()
		_, phone := customer(t)
		day++
		link(nil)
		o := s.book(t, phone, s.at(day, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.colour, StaffID: s.staff["Ken"]})
		noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
		o = s.pay(t, o)
		checked(t, "reviewed order paid", o.ID)
		link(kenID)
		_, err := a.SubmitReview(ctx, s.tokens[o.ID], app.ReviewInput{Rating: 5, Comment: comment,
			Staff: []app.StaffStars{{StaffID: s.staff["Ken"], Stars: stars}}})
		noErr(t, err)
	}
	review(4, "还行")
	if hs := hintsOf(t, owner, s.branchID, now); len(hs) != 0 {
		t.Fatalf("four stars %+v", hs)
	}
	review(5, "Ken 很贴心，主动帮我们拿了儿童椅")
	review(5, "")
	hs, err := a.StaffActionHints(ctx, owner, s.branchID, time.Now())
	noErr(t, err)
	if len(hs) != 1 || hs[0].Kind != "review" || hs[0].UserID != kenID || hs[0].Count != 2 || len(hs[0].Reviews) != 2 ||
		hs[0].Reviews[1].Comment != "Ken 很贴心，主动帮我们拿了儿童椅" || hs[0].Reviews[0].Name == "" {
		t.Fatalf("hints %+v", hs)
	}
	// praised from it: gone; a new five stars makes a new one, of one review
	_, err = a.NewStaffAction(ctx, owner, s.branchID, app.ActionInput{Kind: "reward", Level: "praise", UserID: kenID,
		Facts: "顾客点名表扬 2 次", Hint: hs[0].Key, Send: true}, time.Now())
	noErr(t, err)
	if hs := hintsOf(t, owner, s.branchID, time.Now()); len(hs) != 0 {
		t.Fatalf("after praise %+v", hs)
	}
	review(5, "Thank you Ken for the quick service!")
	hs, err = a.StaffActionHints(ctx, owner, s.branchID, time.Now())
	noErr(t, err)
	if len(hs) != 1 || hs[0].Count != 1 || hs[0].Reviews[0].Comment != "Thank you Ken for the quick service!" {
		t.Fatalf("new review %+v", hs)
	}
	// set aside: the next review starts after it
	noErr(t, a.DropStaffActionHint(ctx, owner, s.branchID, hs[0].Key))
	if hs := hintsOf(t, owner, s.branchID, time.Now()); len(hs) != 0 {
		t.Fatalf("set aside %+v", hs)
	}
	// more than a month ago is not offered
	if hs := hintsOf(t, owner, s.branchID, time.Now().AddDate(0, 0, 40)); len(hs) != 0 {
		t.Fatalf("old reviews %+v", hs)
	}
}

func TestStaffFile(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	_, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave", Body: "表姐结婚",
		Leave: &app.LeaveAsk{TypeID: f.typeID(t, "annual"), Unit: "day", From: f.day(20), To: f.day(20)}}, now)
	noErr(t, err)
	ids, err := a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{{Cat: "grooming", Body: "上班戴帽子"}})
	noErr(t, err)
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "warning", Level: "note", UserID: f.linID, RuleID: &ids[0],
		Facts: "没戴帽子", Send: true}, now)
	noErr(t, err)
	// a draft is nobody's file yet
	_, err = a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.linID, Facts: "草稿"}, now)
	noErr(t, err)

	file, err := a.StaffFileOf(ctx, f.owner, f.s.branchID, f.linID, "zh", now)
	noErr(t, err)
	if file.Name != "小林" || file.Role != "staff" || !file.Active || file.HiredOn == nil || file.Days == nil || *file.Days < 729 ||
		*file.Days > 732 || len(file.Leave) == 0 || len(file.Requests) != 1 || file.Requests[0].Kind != "leave" || len(file.Actions) != 1 ||
		file.Warnings != 1 || file.Money == nil || file.Money.Due != 0 || file.Money.Currency == "" {
		t.Fatalf("owner's view %+v", file)
	}
	// the manager decides requests and gives warnings, not the staff's money
	file, err = a.StaffFileOf(ctx, f.mgr, f.s.branchID, f.linID, "zh", now)
	noErr(t, err)
	if file.Money != nil || file.Requests == nil || file.Actions == nil {
		t.Fatalf("manager's view %+v", file)
	}
	// 阿成 started this month, no hire date: no days
	if file, err = a.StaffFileOf(ctx, f.mgr, f.s.branchID, f.chengID, "zh", now); err != nil || file.Days != nil ||
		len(file.Requests) != 0 || len(file.Actions) != 0 {
		t.Fatalf("阿成 %+v %v", file, err)
	}
	_, err = a.StaffFileOf(ctx, f.cheng, f.s.branchID, f.linID, "zh", now)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.StaffFileOf(ctx, f.mgr, f.s.branchID, f.owner.ID, "zh", now)
	wantCode(t, err, "NOT_FOUND")
	other := newStore(t, true)
	_, err = a.StaffFileOf(ctx, f.owner, other.branchID, f.linID, "zh", now)
	wantCode(t, err, "NOT_FOUND")
}
