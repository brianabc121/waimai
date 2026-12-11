package app_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// codex review 08d6ec0, batch 3 (staff, rota, checklists at the same
// moment): M10 two leaves sent at once and approving a pair that slipped
// through, M11 a swap sent again asks the colleague again, M12 a shift of a
// leave not given to someone busy or off, M13 one rota cell saved twice at
// once, M14 an exam handed in from the phone it was taken from, M16 an item
// done offline before the time closed, M20 two edits of one person's
// attendance at once.

// together runs the calls at the same moment and answers their errors.
func together(fns ...func() error) []error {
	errs := make([]error, len(fns))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn()
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// oneWins says exactly one call went through and the other got code.
func oneWins(t *testing.T, what, code string, errs []error) {
	t.Helper()
	ok, refused := 0, 0
	for _, err := range errs {
		var ae *app.Error
		switch {
		case err == nil:
			ok++
		case errors.As(err, &ae) && ae.Code == code:
			refused++
		default:
			t.Fatalf("%s: %v", what, err)
		}
	}
	if ok != 1 || refused != len(errs)-1 {
		t.Fatalf("%s: %d through, %d refused (%v)", what, ok, refused, errs)
	}
}

// M10: two leaves over the same day sent at the same moment: one of them is
// taken. A pair that got in before (as the old check let it) is not both
// approved: the second is refused, and the days are taken off once.
func TestReviewLeaveTwiceAtOnce(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	annual := f.typeID(t, "annual")
	_, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	for round := 0; round < 4; round++ {
		day := f.day(20 + 3*round)
		ask := func() error {
			_, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
				Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: day, To: day}}, now)
			return err
		}
		oneWins(t, "round "+strconv.Itoa(round), "LEAVE_OVERLAP", together(ask, ask))
	}

	// two days asked twice: the first one's leave set aside while the second
	// was sent, as two requests at once could before
	from, to := f.day(40), f.day(41)
	asked := func() *app.StaffRequest {
		r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
			Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: from, To: to}}, now)
		noErr(t, err)
		return r
	}
	r1 := asked()
	_, err = a.DB.Exec(ctx, `UPDATE staff_leaves SET status='dropped' WHERE request_id=$1`, r1.ID)
	noErr(t, err)
	r2 := asked()
	_, err = a.DB.Exec(ctx, `UPDATE staff_leaves SET status='asked' WHERE request_id=$1`, r1.ID)
	noErr(t, err)
	if l := f.left(t, f.lin, "annual"); *l != 5 {
		t.Fatalf("before: %v", *l)
	}
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r1.ID, "approve", "", now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r2.ID, "approve", "", now)
	wantCode(t, err, "LEAVE_OVERLAP")
	// 5 − 2 = 3: the two days once
	if l := f.left(t, f.lin, "annual"); *l != 3 {
		t.Fatalf("taken twice: %v", *l)
	}
	look, err := a.RequestOf(ctx, f.mgr, r2.ID, "zh", now)
	noErr(t, err)
	if look.Status != "pending" || look.Leave.Status != "asked" {
		t.Fatalf("the second stays as it was: %s %s", look.Status, look.Leave.Status)
	}
}

// M11: a swap the colleague agreed to, sent back and sent again, goes back
// to the colleague before anyone approves it.
func TestReviewSwapSentAgainAsksPeer(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 6, Who: cheng, Shifts: packDay}))
	mon := f.monday(3)
	day := func(n int) string { return mon.AddDate(0, 0, n).Format("2006-01-02") }
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, day(0), "template"))
	_, err := a.PublishRota(ctx, f.owner, f.s.branchID, day(0), now)
	noErr(t, err)
	my, err := a.MyRotaOf(ctx, f.lin, f.s.branchID, day(0), "zh", now)
	noErr(t, err)
	myc, err := a.MyRotaOf(ctx, f.cheng, f.s.branchID, day(0), "zh", now)
	noErr(t, err)
	monLin, tueLin, satCheng := mineOn(t, my, day(0)), mineOn(t, my, day(1)), mineOn(t, myc, day(5))

	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "swap", ShiftID: monLin.ID, WithID: satCheng.ID}}, now)
	noErr(t, err)
	noErr(t, a.AnswerSwap(ctx, f.cheng, r.ID, true, now))
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "return", "换周二的", now)
	noErr(t, err)
	// sent again with another shift: 阿成 is asked again, the manager waits
	r, err = a.ResubmitRequest(ctx, f.lin, r.ID, app.RequestInput{Swap: &app.SwapAsk{Mode: "swap", ShiftID: tueLin.ID, WithID: satCheng.ID}}, now)
	noErr(t, err)
	if r.Status != "peer" || pushes(t, f.chengID, "sys.push.rq.peer_ask") != 2 {
		t.Fatalf("sent again: %s, asked %d times", r.Status, pushes(t, f.chengID, "sys.push.rq.peer_ask"))
	}
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "INVALID_STATE")
	noErr(t, a.AnswerSwap(ctx, f.cheng, r.ID, true, now))
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if r.Status != "approved" || steps(r) != "submit,peer_yes,return,resubmit,peer_yes,approve" {
		t.Fatalf("approved: %s %s", r.Status, steps(r))
	}
	w := f.week(t, mon)
	if s := shiftOn(t, w, day(1), 540); s.Who != cheng || s.FromWho != lin {
		t.Fatalf("Tuesday: %+v", s)
	}
	if s := shiftOn(t, w, day(0), 540); s.Who != lin {
		t.Fatalf("Monday stays: %+v", s)
	}
}

// M12: a shift of a leave is not given to someone who works then or is on
// leave then; the approver picks again, and nothing is approved meanwhile.
func TestReviewLeaveShiftToFreePerson(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	annual, sick := f.typeID(t, "annual"), f.typeID(t, "sick")
	_, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 1, Who: cheng, Shifts: packDay}))
	mon := f.monday(3)
	m, tue := mon.Format("2006-01-02"), mon.AddDate(0, 0, 1).Format("2006-01-02")

	// 阿成 is off sick on Tuesday (written down by the manager: approved)
	off, err := a.NewRequest(ctx, f.mgr, app.RequestInput{BranchID: f.s.branchID, UserID: f.chengID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: tue}}, now)
	noErr(t, err)
	if off.Status != "approved" {
		t.Fatalf("filed: %s", off.Status)
	}
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: m, To: tue}}, now)
	noErr(t, err)
	look, err := a.RequestOf(ctx, f.owner, r.ID, "zh", now)
	noErr(t, err)
	sh := look.Leave.Look.Shifts
	if len(sh) != 2 || sh[0].Day != m || sh[1].Day != tue {
		t.Fatalf("the shifts: %+v", sh)
	}
	// Monday 阿成 works the same hours; Tuesday he is off sick
	_, err = a.DecideRequestWith(ctx, f.owner, f.s.branchID, r.ID, "approve", "", []app.ShiftChoice{{ID: sh[0].ID, How: "assign", Who: cheng}}, now)
	wantCode(t, err, "SWAP_BUSY")
	_, err = a.DecideRequestWith(ctx, f.owner, f.s.branchID, r.ID, "approve", "", []app.ShiftChoice{{ID: sh[1].ID, How: "assign", Who: cheng}}, now)
	wantCode(t, err, "SWAP_LEAVE")
	if l := f.left(t, f.lin, "annual"); *l != 5 {
		t.Fatalf("nothing taken off yet: %v", *l)
	}
	w := f.week(t, mon)
	if s := shiftOn(t, w, tue, 540); s.Who != lin {
		t.Fatalf("Tuesday unchanged: %+v", s)
	}
	// picked again: both left open
	r, err = a.DecideRequestWith(ctx, f.owner, f.s.branchID, r.ID, "approve", "", []app.ShiftChoice{{ID: sh[0].ID, How: "open"}, {ID: sh[1].ID, How: "open"}}, now)
	noErr(t, err)
	if r.Status != "approved" || *f.left(t, f.lin, "annual") != 3 {
		t.Fatalf("approved: %s %v", r.Status, *f.left(t, f.lin, "annual"))
	}
}

// M13: two people saving one cell of the rota at the same moment: the cell
// is what one of them saved, not both added together.
func TestReviewRotaCellAtOnce(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	lin := fmt.Sprintf("u%d", f.linID)
	late := []app.RotaSpan{{Start: 720, End: 1200, Label: "晚班", Post: "packing"}}
	for round := 0; round < 4; round++ {
		mon := f.monday(4 + round)
		day := mon.AddDate(0, 0, 2).Format("2006-01-02")
		// the week is made already (Monday's cell saved), the cell empty
		noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: mon.Format("2006-01-02"), Who: lin, Shifts: packDay}))
		save := func(spans []app.RotaSpan, by *app.User) func() error {
			return func() error {
				return a.SetRotaCell(ctx, by, f.s.branchID, app.RotaCellInput{Day: day, Who: lin, Shifts: spans})
			}
		}
		errs := together(save(packDay, f.owner), save(late, f.mgr))
		for _, err := range errs {
			noErr(t, err)
		}
		w := f.week(t, mon)
		var got []*app.RotaShift
		for _, s := range rotaOf(w, lin) {
			if s.Day == day {
				got = append(got, s)
			}
		}
		if len(got) != 1 {
			t.Fatalf("round %d: %d shifts in the cell", round, len(got))
		}
	}
}

// M14: an exam taken over by another phone is not handed in from the first;
// two phones taking it over at once: one of them gets it.
func TestReviewExamHandedInFromItsPhone(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	for _, text := range []string{"上班先洗手", "围裙每天洗"} {
		_, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: text, Answer: []int{0}})
		noErr(t, err)
	}
	in := examInput("换手机", app.ExamScope{Manual: 0, N: 2})
	in.Rules = []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10)}}
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	v, err := a.StartExamOn(ctx, ts.cook, e.ID, "zh", "phone-a")
	noErr(t, err)
	quiet := func() {
		_, err := a.DB.Exec(ctx, `UPDATE training_exam_tries SET started_at = now() - interval '5 minutes', saved_at = now() - interval '3 minutes' WHERE id=$1`, v.ID)
		noErr(t, err)
	}
	// phone-a quiet: phone-b and phone-c open it at the same moment
	quiet()
	open := func(phone string) func() error {
		return func() error { _, err := a.ExamTryOn(ctx, ts.cook, v.ID, "zh", phone); return err }
	}
	oneWins(t, "taken over", "EXAM_OTHER_PHONE", together(open("phone-b"), open("phone-c")))
	var on string
	noErr(t, a.DB.QueryRow(ctx, `SELECT device FROM training_exam_tries WHERE id=$1`, v.ID).Scan(&on))
	if on != "phone-b" && on != "phone-c" {
		t.Fatalf("on %q", on)
	}
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v)), Device: on})
	noErr(t, err)
	// the first phone hands in: refused, still open
	_, err = a.SubmitExam(ctx, ts.cook, v.ID, "zh", "phone-a")
	wantCode(t, err, "EXAM_OTHER_PHONE")
	var handed bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT submitted_at IS NOT NULL FROM training_exam_tries WHERE id=$1`, v.ID).Scan(&handed))
	if handed {
		t.Fatal("handed in from the old phone")
	}
	done, err := a.SubmitExam(ctx, ts.cook, v.ID, "zh", on)
	noErr(t, err)
	if done.Passed == nil || !*done.Passed {
		t.Fatalf("handed in: %+v", done)
	}
	// handed in already: any phone sees it as it is
	_, err = a.SubmitExam(ctx, ts.cook, v.ID, "zh", "phone-a")
	noErr(t, err)
}

// M16: an item done on a phone without signal before the time closed, sent
// after the closing marked it missed: taken, at the phone's time, and the
// time is done (late) after all. Done after the closing, or sent with
// signal after it: still closed.
func TestReviewChecklistOfflineAfterClose(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	_, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "午市巡查", DaysKind: "daily", Anchor: "fixed",
		StartAt: "11:00", DueMin: 30, CloseMin: 60, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "擦桌", Method: "tick"}, {Name: "门口拍照", Method: "photo", MinPhotos: 1, MaxPhotos: 1}}})
	noErr(t, err)
	f.plan(t, "10:00")
	r := runOf(t, f.mine(t, f.waiter, "10:00"), "午市巡查")
	tick, photo := r.Marks[0], r.Marks[1]
	if !r.ClosesAt.Equal(f.at(t, "12:30")) {
		t.Fatalf("closes %v", r.ClosesAt)
	}
	// 12:31 the closing comes first: both missed
	_, err = a.CloseChecklistsAt(ctx, f.at(t, "12:31"))
	noErr(t, err)
	boss, err := a.ChecklistRun(ctx, f.s.branchID, r.ID, f.at(t, "12:32"))
	noErr(t, err)
	if boss.Status != "missed" {
		t.Fatalf("closed: %s", boss.Status)
	}
	// with signal after the closing, or done offline after it: closed
	_, err = a.DoChecklistMark(ctx, f.waiter, tick.ID, app.CkMarkInput{}, f.at(t, "12:40"))
	wantCode(t, err, "CLOSED")
	after := f.at(t, "12:35")
	_, err = a.DoChecklistMark(ctx, f.waiter, tick.ID, app.CkMarkInput{Offline: true, At: &after}, f.at(t, "12:40"))
	wantCode(t, err, "CLOSED")
	_, err = a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: tinyJPEG}, &after, false, f.at(t, "12:40"))
	wantCode(t, err, "CLOSED")
	// done at 12:20 offline, sent 12:40: taken at 12:20, 50 minutes late
	at := f.at(t, "12:20")
	_, err = a.DoChecklistMark(ctx, f.waiter, tick.ID, app.CkMarkInput{Offline: true, At: &at}, f.at(t, "12:40"))
	noErr(t, err)
	boss, err = a.ChecklistRun(ctx, f.s.branchID, r.ID, f.at(t, "12:41"))
	noErr(t, err)
	if m := byNameOf(boss, "擦桌"); m.Status != "done" || !m.Offline || !m.DoneAt.Equal(at) || m.LateMin != 50 || boss.Status != "missed" {
		t.Fatalf("ticked: %+v, the time %s", m, boss.Status)
	}
	// the photo taken at 12:25 and the item done then: the time is late, not missed
	shot := f.at(t, "12:25")
	_, err = a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: tinyJPEG}, &shot, false, f.at(t, "12:42"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.waiter, photo.ID, app.CkMarkInput{Offline: true, At: &shot}, f.at(t, "12:43"))
	noErr(t, err)
	boss, err = a.ChecklistRun(ctx, f.s.branchID, r.ID, f.at(t, "12:44"))
	noErr(t, err)
	if boss.Status != "late" || boss.DoneAt == nil || !boss.DoneAt.Equal(shot) {
		t.Fatalf("the time: %s %v", boss.Status, boss.DoneAt)
	}
}

// M20: two of one person's shifts edited at the same moment so that they
// would overlap: one edit goes through, the other is refused.
func TestReviewShiftEditsAtOnce(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	base := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	at := func(h int) *time.Time { x := base.Add(time.Duration(h) * time.Hour); return &x }
	for round := 0; round < 4; round++ {
		o := 8 * round
		s1, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: at(o), EndedAt: at(o + 2), Reason: "补记"}, f.owner)
		noErr(t, err)
		s2, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: at(o + 4), EndedAt: at(o + 6), Reason: "补记"}, f.owner)
		noErr(t, err)
		// one runs the first on to 3, the other starts the second at 2: each
		// fine alone, the two together overlap
		errs := together(func() error {
			_, err := a.EditShift(ctx, f.s.branchID, s1.ID, app.ShiftInput{EndedAt: at(o + 3), Reason: "忘了下班"}, f.owner)
			return err
		}, func() error {
			_, err := a.EditShift(ctx, f.s.branchID, s2.ID, app.ShiftInput{StartedAt: at(o + 2), Reason: "早到了"}, f.mgr)
			return err
		})
		oneWins(t, "round "+strconv.Itoa(round), "SHIFT_OVERLAP", errs)
	}
}
