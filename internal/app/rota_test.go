package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The rota, the second batch (docs/STAFF_REQUEST_DESIGN.md §6): a week as it
// usually is, a week made from it and changed, the least number of people,
// the hours cap, sending the week (only to those whose shifts changed), a
// shift given up and given to someone, copying a week and saving one as the
// template; leave meeting the rota (Q5): the shifts it takes, who could take
// them, the three choices, calling it off.

// monday is the store's Monday n weeks after this one.
func (f *rqFixture) monday(n int) time.Time {
	d := time.Now().In(f.loc)
	d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, f.loc)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, -1)
	}
	return d.AddDate(0, 0, 7*n)
}

func (f *rqFixture) week(t *testing.T, day time.Time) *app.RotaWeek {
	t.Helper()
	w, err := testApp.RotaWeekOf(context.Background(), f.owner, f.s.branchID, day.Format("2006-01-02"), "zh", time.Now())
	noErr(t, err)
	return w
}

func rotaOf(w *app.RotaWeek, who string) []*app.RotaShift {
	var out []*app.RotaShift
	for _, s := range w.Shifts {
		if s.Who == who {
			out = append(out, s)
		}
	}
	return out
}

func shiftOn(t *testing.T, w *app.RotaWeek, day string, start int) *app.RotaShift {
	t.Helper()
	for _, s := range w.Shifts {
		if s.Day == day && s.Start == start {
			return s
		}
	}
	t.Fatalf("no shift on %s at %d: %+v", day, start, w.Shifts)
	return nil
}

func personOf(t *testing.T, people []app.RotaPerson, who string) app.RotaPerson {
	t.Helper()
	for _, p := range people {
		if p.Who == who {
			return p
		}
	}
	t.Fatalf("no %s in %+v", who, people)
	return app.RotaPerson{}
}

var packDay = []app.RotaSpan{{Start: 540, End: 1020, Label: "早班", Post: "packing"}}

func TestRota(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	mon := f.monday(3)
	m, tue, fri := mon.Format("2006-01-02"), mon.AddDate(0, 0, 1).Format("2006-01-02"), mon.AddDate(0, 0, 4).Format("2006-01-02")

	// no rota yet: the workbench says so
	my, err := a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	noErr(t, err)
	if my.Uses || my.Published || len(my.Days) != 7 || my.Monday != m {
		t.Fatalf("no rota: %+v", my)
	}

	// the template: 小林 packs Monday to Friday, 9 to 17
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	wantCode(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 6, Who: lin,
		Shifts: []app.RotaSpan{{Start: 540, End: 1020, Post: "boss"}}}), "VALIDATION")
	wantCode(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 6, Who: lin,
		Shifts: []app.RotaSpan{{Start: 540, End: 800}, {Start: 700, End: 1020}}}), "VALIDATION")
	wantCode(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 6, Who: "u999999999",
		Shifts: packDay}), "NOT_FOUND")
	tp, err := a.RotaTemplateOf(ctx, f.s.branchID)
	noErr(t, err)
	if p := personOf(t, tp.People, lin); p.Hours != 40 || p.Group != "packing" || len(tp.Week[lin][1]) != 1 || len(tp.Week[lin][0]) != 0 {
		t.Fatalf("template: %+v %+v", p, tp.Week[lin])
	}

	// a week nobody made reads the template; nothing has a number yet
	w := f.week(t, mon)
	if w.Made || !w.HasTemplate || len(rotaOf(w, lin)) != 5 || rotaOf(w, lin)[0].ID != 0 || w.Monday != m {
		t.Fatalf("from the template: %+v", w)
	}

	// 阿成 put on Monday 10–18: the week is made, 小林's shifts copied in
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: m, Who: cheng,
		Shifts: []app.RotaSpan{{Start: 600, End: 1080}}}))
	w = f.week(t, mon)
	if !w.Made || len(rotaOf(w, lin)) != 5 || len(rotaOf(w, cheng)) != 1 {
		t.Fatalf("made: %+v", w.Shifts)
	}
	for _, s := range w.Shifts {
		if s.ID == 0 {
			t.Fatalf("a made week's shift without a number: %+v", s)
		}
	}

	// two packers 10–17 every day: one short Monday to Friday, none at the weekend
	mins, err := a.SaveRotaMins(ctx, f.owner, f.s.branchID, []app.RotaMin{{Post: "packing", Days: 127, Start: 600, End: 1020, Min: 2}})
	noErr(t, err)
	_, err = a.SaveRotaMins(ctx, f.owner, f.s.branchID, []app.RotaMin{{Post: "packing", Days: 0, Start: 600, End: 1020, Min: 2}})
	wantCode(t, err, "VALIDATION")
	w = f.week(t, mon)
	if len(mins) != 1 || len(w.Short) != 7 || w.Short[0].Have != 1 || w.Short[0].Min != 2 || w.Short[5].Have != 0 {
		t.Fatalf("short: %+v", w.Short)
	}

	// 30 hours a week at most: 小林 has 40
	noErr(t, a.SaveRotaSettings(ctx, f.owner, f.s.branchID, 30, nil))
	wantCode(t, a.SaveRotaSettings(ctx, f.owner, f.s.branchID, 0, nil), "VALIDATION")
	w = f.week(t, mon)
	if p := personOf(t, w.People, lin); w.HoursMax != 30 || p.Hours != 40 || !p.Over {
		t.Fatalf("小林's hours: %+v", p)
	}
	if p := personOf(t, w.People, cheng); p.Hours != 8 || p.Over {
		t.Fatalf("阿成's hours: %+v", p)
	}

	// sent: to both the first time; nobody when nothing changed
	n, err := a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)
	if n != 2 || pushes(t, f.linID, "sys.push.ro.published") != 1 || pushes(t, f.chengID, "sys.push.ro.published") != 1 {
		t.Fatalf("published to %d", n)
	}
	if n, err = a.PublishRota(ctx, f.owner, f.s.branchID, m, now); err != nil || n != 0 {
		t.Fatalf("nothing changed, sent to %d %v", n, err)
	}
	// 阿成 on Tuesday too: one change, sent to him only
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: tue, Who: cheng,
		Shifts: []app.RotaSpan{{Start: 600, End: 1080}}}))
	w = f.week(t, mon)
	if w.Changes != 1 || !slices.Equal(w.ChangedCells, []string{cheng + "|" + tue}) || w.PublishedAt == nil {
		t.Fatalf("changes: %d %v", w.Changes, w.ChangedCells)
	}
	if n, err = a.PublishRota(ctx, f.owner, f.s.branchID, m, now); err != nil || n != 1 || pushes(t, f.chengID, "sys.push.ro.published") != 2 {
		t.Fatalf("sent to %d %v", n, err)
	}

	// the workbench: what was sent, and everyone's
	my, err = a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	noErr(t, err)
	if !my.Uses || !my.Published || len(my.Mine) != 5 || my.Hours != 40 || my.Mine[0].Label != "早班" {
		t.Fatalf("小林's week: %+v", my)
	}
	for _, p := range my.People {
		if p.Who == cheng && len(p.Shifts) != 2 {
			t.Fatalf("阿成 on 小林's sheet: %+v", p)
		}
	}
	// a change not sent yet is not seen
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: tue, Who: cheng}))
	if my, _ = a.MyRotaOf(ctx, f.cheng, f.s.branchID, m, "zh", now); len(my.Mine) != 2 {
		t.Fatalf("an unsent change seen: %+v", my.Mine)
	}

	// 小林's Friday given up, then given to 阿成
	fr := shiftOn(t, f.week(t, mon), fri, 540)
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, fr.ID, "open", ""))
	wantCode(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, fr.ID, "open", ""), "INVALID_STATE")
	if s := shiftOn(t, f.week(t, mon), fri, 540); !s.Open || s.Who != "" || s.FromWho != lin {
		t.Fatalf("given up: %+v", s)
	}
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, fr.ID, "assign", cheng))
	if s := shiftOn(t, f.week(t, mon), fri, 540); s.Open || s.Who != cheng || pushes(t, f.chengID, "sys.push.ro.given") != 1 {
		t.Fatalf("given: %+v", s)
	}
	wantCode(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, fr.ID, "swap", cheng), "VALIDATION")

	// next week copied: the same a week later
	next := mon.AddDate(0, 0, 7)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, next.Format("2006-01-02"), "copy"))
	w = f.week(t, next)
	if len(rotaOf(w, lin)) != 4 || len(rotaOf(w, cheng)) != 2 || !w.Made {
		t.Fatalf("copied: %+v", w.Shifts)
	}
	// back to the template
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, next.Format("2006-01-02"), "template"))
	if w = f.week(t, next); len(rotaOf(w, lin)) != 5 || len(rotaOf(w, cheng)) != 0 {
		t.Fatalf("from the template again: %+v", w.Shifts)
	}
	// this week saved as the template
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "save_template"))
	tp, err = a.RotaTemplateOf(ctx, f.s.branchID)
	noErr(t, err)
	if personOf(t, tp.People, lin).Hours != 32 || personOf(t, tp.People, cheng).Hours != 16 {
		t.Fatalf("saved: %+v", tp.Week)
	}
	wantCode(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "burn"), "VALIDATION")
}

func TestRotaLeave(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	// 阿成 packs too
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	annual := f.typeID(t, "annual") // the store's kinds made first
	_, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)

	// 小林 Monday to Friday, 阿成 Mondays; two packers wanted on weekdays
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 1, Who: cheng, Shifts: packDay}))
	_, err = a.SaveRotaMins(ctx, f.owner, f.s.branchID, []app.RotaMin{{Post: "packing", Days: 62, Start: 540, End: 1020, Min: 2}})
	noErr(t, err)
	mon := f.monday(3)
	m, tue, wed, sun := mon.Format("2006-01-02"), mon.AddDate(0, 0, 1).Format("2006-01-02"), mon.AddDate(0, 0, 2).Format("2006-01-02"),
		mon.AddDate(0, 0, 6).Format("2006-01-02")

	// the whole week is five days of 小林's
	prev, err := a.LeavePreview(ctx, f.lin, f.s.branchID, app.LeaveAsk{TypeID: annual, Unit: "day", From: m, To: sun}, "zh", now)
	noErr(t, err)
	if prev.Amount != 5 || !prev.Look.Scheduled || len(prev.Look.Shifts) != 5 {
		t.Fatalf("the week: %+v %+v", prev, prev.Look)
	}

	// 小林 asks Monday to Wednesday: the week is made, each shift numbered
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: m, To: wed}}, now)
	noErr(t, err)
	if r.Leave.Amount != 3 {
		t.Fatalf("asked: %+v", r.Leave)
	}
	look, err := a.RequestOf(ctx, f.owner, r.ID, "zh", now)
	noErr(t, err)
	sh := look.Leave.Look.Shifts
	if len(sh) != 3 || sh[0].ID == 0 || sh[0].Day != m || sh[0].Others != 1 || sh[0].Min != 2 || sh[0].How != "" {
		t.Fatalf("the shifts: %+v", sh)
	}
	// Monday 阿成 works already; Tuesday he is free (16 hours with it)
	if len(sh[0].Candidates) != 0 || len(sh[1].Candidates) != 1 || sh[1].Candidates[0].Who != cheng || sh[1].Candidates[0].Hours != 16 {
		t.Fatalf("who could: %+v / %+v", sh[0].Candidates, sh[1].Candidates)
	}
	// 小林 sees her shifts, not who could take them
	mine, err := a.RequestOf(ctx, f.lin, r.ID, "zh", now)
	noErr(t, err)
	if len(mine.Leave.Look.Shifts) != 3 || mine.Leave.Look.Shifts[1].Candidates != nil {
		t.Fatalf("小林's look: %+v", mine.Leave.Look.Shifts)
	}
	// the week shows the leave asked for
	if w := f.week(t, mon); len(w.Asks) != 1 || w.Asks[0].Who != lin || w.Asks[0].No != r.No {
		t.Fatalf("asked on the rota: %+v", w.Asks)
	}

	// a shift is not given to the person herself
	_, err = a.DecideRequestWith(ctx, f.owner, f.s.branchID, r.ID, "approve", "", []app.ShiftChoice{{ID: sh[1].ID, How: "assign", Who: lin}}, now)
	wantCode(t, err, "VALIDATION")
	// approved: Monday given up, Tuesday to 阿成, Wednesday kept for later
	r, err = a.DecideRequestWith(ctx, f.owner, f.s.branchID, r.ID, "approve", "", []app.ShiftChoice{
		{ID: sh[1].ID, How: "assign", Who: cheng}, {ID: sh[2].ID, How: "keep"}}, now)
	noErr(t, err)
	if r.Status != "approved" || pushes(t, f.chengID, "sys.push.ro.given") != 1 {
		t.Fatalf("approved: %+v", r)
	}
	if l := f.left(t, f.lin, "annual"); *l != 2 {
		t.Fatalf("left: %v", *l)
	}
	w := f.week(t, mon)
	var monOpen, tueCheng, wedKept bool
	for _, s := range w.Shifts {
		switch {
		case s.Day == m && s.Open && s.FromWho == lin && s.LeaveRequestID != nil && *s.LeaveRequestID == r.ID:
			monOpen = true
		case s.Day == tue && s.Who == cheng && s.FromWho == lin:
			tueCheng = true
		case s.Day == wed && s.Who == lin && s.LeaveRequestID != nil && *s.LeaveRequestID == r.ID:
			wedKept = true
		}
	}
	if !monOpen || !tueCheng || !wedKept || len(w.Leaves) != 1 || !w.Leaves[0].Approved || w.Leaves[0].TypeCode != "annual" {
		t.Fatalf("after: %+v / %+v", w.Shifts, w.Leaves)
	}
	// Monday is one packer short now
	if len(w.Short) == 0 || w.Short[0].Day != m || w.Short[0].Have != 1 {
		t.Fatalf("short: %+v", w.Short)
	}
	look, err = a.RequestOf(ctx, f.owner, r.ID, "zh", now)
	noErr(t, err)
	if sh = look.Leave.Look.Shifts; len(sh) != 3 || sh[0].How != "open" || sh[1].How != "assign" || sh[1].To != "阿成" || sh[2].How != "keep" {
		t.Fatalf("decided shifts: %+v", sh)
	}
	// 阿成 sees 小林 is off, not why
	noErr(t, func() error { _, err := a.PublishRota(ctx, f.owner, f.s.branchID, m, now); return err }())
	my, err := a.MyRotaOf(ctx, f.cheng, f.s.branchID, m, "zh", now)
	noErr(t, err)
	if len(my.Leaves) != 1 || my.Leaves[0].Who != lin || my.Leaves[0].TypeCode != "" || my.Leaves[0].No != "" || len(my.Open) != 1 {
		t.Fatalf("阿成's week: %+v", my)
	}

	// called off before it starts: the days back, the kept shift unmarked;
	// the shifts given away stay where they are
	noErr(t, a.AskRevoke(ctx, f.lin, r.ID, "", "", now))
	r, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "revoke", "", now)
	noErr(t, err)
	if r.Status != "revoked" || *f.left(t, f.lin, "annual") != 5 {
		t.Fatalf("revoked: %+v", r)
	}
	w = f.week(t, mon)
	if s := shiftOn(t, w, wed, 540); s.Who != lin || s.LeaveRequestID != nil {
		t.Fatalf("kept shift: %+v", s)
	}
	if s := shiftOn(t, w, tue, 540); s.Who != cheng {
		t.Fatalf("given shift: %+v", s)
	}

	// next week copied from this: 小林's shifts given away come back to her
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, mon.AddDate(0, 0, 7).Format("2006-01-02"), "copy"))
	w = f.week(t, mon.AddDate(0, 0, 7))
	if len(rotaOf(w, lin)) != 5 || len(rotaOf(w, cheng)) != 1 {
		t.Fatalf("copied after a leave: %+v", w.Shifts)
	}
}
