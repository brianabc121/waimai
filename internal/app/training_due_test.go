package app_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// learnAll has a person read every step and learn the manual.
func learnAll(t *testing.T, u *app.User, id int64) {
	t.Helper()
	a, ctx := testApp, context.Background()
	r, err := a.ReadTraining(ctx, u, id, "zh")
	noErr(t, err)
	for _, st := range r.Steps {
		_, err := a.NoteTraining(ctx, u, id, app.TrainingNote{Step: st.ID, Seconds: 30})
		noErr(t, err)
	}
	_, err = a.TrainingDone(ctx, u, id)
	noErr(t, err)
}

func cellOf(t *testing.T, b *app.TrainingBoard, user, manual int64) (app.TrainingCell, bool) {
	t.Helper()
	for _, p := range b.People {
		if p.UserID == user {
			c, ok := p.Cells[strconv.FormatInt(manual, 10)]
			return c, ok
		}
	}
	t.Fatalf("person %d not on the table", user)
	return app.TrainingCell{}, false
}

func pushesTo(t *testing.T, user int64, key string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint=$1
		AND payload->'message'->>'title_key' = $2`, user, key).Scan(&n))
	return n
}

// TestTrainingMust: who has to learn a manual and by when (docs/TRAINING_DESIGN.md
// §6.3), the reminders, the store's table (§6.4), new staff, and a manual on
// goods that becomes a must for those who make them (Q7).
func TestTrainingMust(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	// the cook's phone takes reminders
	_, err := a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, ts.cook.ID, uniq("tok"))
	noErr(t, err)

	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "开店检查", Start: "steps"})
	noErr(t, err)
	in := app.TrainingInput{Title: "开店检查", AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: []app.TrainingStep{{ID: m.Steps[0].ID, Title: "开灯"}, {Title: "开收银机"}}}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	m, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)

	// a must for the wok station within 3 days, for order takers by a day
	three, five, day := 3, 5, time.Now().AddDate(0, 0, 20).Format(time.DateOnly)
	station := "station:" + strconv.FormatInt(ts.station, 10)
	in.Rev = m.Rev
	in.Steps = m.Steps
	in.Rules = []app.TrainingRule{{Target: "post", Ref: station, Must: true, Due: &three}, {Target: "role", Ref: "cashier", Must: true, DueDate: &day}}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if len(m.Rules) != 2 || m.Rules[1].DueDate == nil || *m.Rules[1].DueDate != day {
		t.Fatalf("the rules: %+v", m.Rules)
	}
	bad := in
	bad.Rev = m.Rev
	bad.Rules = []app.TrainingRule{{Target: "role", Ref: "cashier", Must: true, Due: &three, DueDate: &day}}
	if _, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, bad); err == nil {
		t.Fatal("a due of days and a day both")
	}
	bad.Rules = []app.TrainingRule{{Target: "new_hire", Must: true}}
	if _, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, bad); err == nil {
		t.Fatal("new staff with no days to learn it in")
	}

	b, err := a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	if len(b.Manuals) != 1 || b.Manuals[0].ID != m.ID || b.Manuals[0].Must != 2 || b.Manuals[0].Steps != 2 {
		t.Fatalf("the table's manuals: %+v", b.Manuals)
	}
	cook, ok := cellOf(t, b, ts.cook.ID, m.ID)
	want := time.Now().In(time.UTC).AddDate(0, 0, 3).Format(time.DateOnly) // the test store is in Manila: allow its day
	if !ok || cook.State != "new" || cook.DueOn == nil {
		t.Fatalf("the cook's cell: %+v", cook)
	}
	if d, _ := time.Parse(time.DateOnly, *cook.DueOn); d.Sub(mustDate(t, want)).Abs() > 24*time.Hour {
		t.Fatalf("the cook learns it within 3 days: %s, about %s", *cook.DueOn, want)
	}
	if c, ok := cellOf(t, b, ts.cashier.ID, m.ID); !ok || c.DueOn == nil || *c.DueOn != day {
		t.Fatalf("the order taker learns it by %s: %+v", day, c)
	}
	if _, ok := cellOf(t, b, ts.packer.ID, m.ID); ok {
		t.Fatal("the packer does not have to learn it")
	}
	for _, p := range b.People {
		if p.UserID == ts.owner.ID {
			t.Fatal("the owner is not on the table")
		}
	}
	if pushesTo(t, ts.cook.ID, "sys.push.trn.must") != 1 || pushesTo(t, ts.cashier.ID, "sys.push.trn.must") != 0 {
		t.Fatal("the cook's phone was reminded once; the order taker has no phone")
	}
	// the cook's list: a must, the number on the tab
	sh, err := a.MyTraining(ctx, ts.cook, "zh")
	noErr(t, err)
	if sh.MustLeft != 1 || sh.NextDue == nil || *sh.NextDue != *cook.DueOn || sh.Manuals[0].Must == nil || !sh.DueSoon {
		t.Fatalf("the cook's list: left %d, next %v, soon %v", sh.MustLeft, sh.NextDue, sh.DueSoon)
	}
	if sh, err := a.MyTraining(ctx, ts.packer, "zh"); err != nil || sh.MustLeft != 0 {
		t.Fatalf("the packer has no must: %+v %v", sh, err)
	}

	// working it out again keeps the day it was sent and sends nothing again
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	b2, err := a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	if c, _ := cellOf(t, b2, ts.cook.ID, m.ID); !c.Since.Equal(cook.Since) || *c.DueOn != *cook.DueOn {
		t.Fatalf("the cook's must moved: %+v then %+v", cook, c)
	}
	if pushesTo(t, ts.cook.ID, "sys.push.trn.must") != 1 {
		t.Fatal("the cook was reminded twice")
	}

	// the cook learns it; the order taker is late
	learnAll(t, ts.cook, m.ID)
	_, err = a.DB.Exec(ctx, `UPDATE training_assignments SET due_on = current_date - 2 WHERE manual_id=$1 AND user_id=$2`, m.ID, ts.cashier.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE training_rules SET due_date = current_date - 2 WHERE manual_id=$1 AND target='role'`, m.ID)
	noErr(t, err)
	b, err = a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	if c, _ := cellOf(t, b, ts.cook.ID, m.ID); c.State != "done" || c.DoneAt == nil || c.Seconds != 60 {
		t.Fatalf("the cook learned it: %+v", c)
	}
	if c, _ := cellOf(t, b, ts.cashier.ID, m.ID); !c.Overdue || c.State != "new" {
		t.Fatalf("the order taker is late: %+v", c)
	}
	if mc := b.Manuals[0]; mc.Done != 1 || mc.Overdue != 1 || mc.AvgSecs != 60 || !mc.Nudgable {
		t.Fatalf("the manual's figures: %+v", mc)
	}
	if sh, _ := a.MyTraining(ctx, ts.cook, "zh"); sh.MustLeft != 0 {
		t.Fatalf("the cook has nothing left: %d", sh.MustLeft)
	}

	// "提醒没学完的人": the order taker, once a day
	n, err := a.NudgeTraining(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("one person reminded, not %d", n)
	}
	if _, err := a.NudgeTraining(ctx, ts.owner, bid, m.ID); err == nil || !strings.Contains(err.Error(), "TRAINING_NUDGED") {
		t.Fatalf("reminded twice a day: %v", err)
	}
	if _, err := a.NudgeTraining(ctx, ts.cashier, bid, m.ID); err == nil {
		t.Fatal("an order taker reminded the staff")
	}
	if _, err := a.TrainingProgressTable(ctx, ts.cashier, bid); err == nil {
		t.Fatal("an order taker read the table")
	}

	// a cell: the days they read it
	d, err := a.TrainingProgressDetail(ctx, ts.owner, bid, m.ID, ts.cook.ID)
	noErr(t, err)
	if d.Cell == nil || d.Cell.State != "done" || len(d.Views) != 1 || d.Views[0].Seconds != 60 || d.Steps != 2 {
		t.Fatalf("the cook's record: %+v", d)
	}
	other := newTrainingStore(t)
	if _, err := a.TrainingProgressDetail(ctx, ts.owner, bid, m.ID, other.cook.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("someone of another store: %v", err)
	}

	// new staff: those who join after the rule, within 5 days of joining;
	// a manual only for some is theirs to read too
	mm, err := a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	in.Rev, in.SeeAll = mm.Rev, false
	in.Rules = []app.TrainingRule{{Target: "post", Ref: station, Must: true, Due: &three}, {Target: "new_hire", Must: true, Due: &five}}
	_, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if hasManual(t, ts.packer, m.ID) {
		t.Fatal("staff who joined before the rule are not new staff")
	}
	b, err = a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	if _, ok := cellOf(t, b, ts.cashier.ID, m.ID); ok {
		t.Fatal("the order taker no longer has to learn it")
	}
	name := uniq("new")
	_, err = a.CreateStaff(ctx, bid, app.NewUser{Username: name, Password: "password1", DisplayName: "新人", Phone: "+639170001234", Role: "staff"})
	noErr(t, err)
	newbie := login(t, name)
	sh, err = a.MyTraining(ctx, newbie, "zh")
	noErr(t, err)
	if sh.MustLeft != 1 || len(sh.Manuals) != 1 || sh.Manuals[0].ID != m.ID || sh.Manuals[0].Must.DueOn == nil {
		t.Fatalf("the new person's list: %+v", sh)
	}
	if _, err := a.ReadTraining(ctx, newbie, m.ID, "zh"); err != nil {
		t.Fatalf("the new person reads their must: %v", err)
	}
	// saved again, the rule stays as old as it was: the new person keeps it
	mm, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	in.Rev = mm.Rev
	_, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if !hasManual(t, newbie, m.ID) || hasManual(t, ts.packer, m.ID) {
		t.Fatal("saving the manual again changed who the new staff are")
	}

	// switched off, it is nobody's must; the reading is kept
	_, err = a.SetTrainingManualState(ctx, ts.owner, bid, m.ID, "off")
	noErr(t, err)
	if sh, _ := a.MyTraining(ctx, newbie, "zh"); sh.MustLeft != 0 || len(sh.Manuals) != 0 {
		t.Fatalf("a manual switched off is still a must: %+v", sh)
	}
	var kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM training_progress WHERE manual_id=$1 AND done_at IS NOT NULL`, m.ID).Scan(&kept))
	if kept != 1 {
		t.Fatal("the cook's learning was kept")
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	noErr(t, err)
	return d
}

// TestTrainingGoodsMust: a manual on goods, first published, is a must for
// the station that makes them within a week (Q7), unless the window says no.
func TestTrainingGoodsMust(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET station_id=$2, needs_prep=true WHERE id=$1`, ts.tea, ts.station)
	noErr(t, err)

	pub := func(auto *bool) *app.TrainingManual {
		t.Helper()
		m, err := a.CreateItemTrainingManual(ctx, ts.owner, bid, ts.tea, "")
		noErr(t, err)
		m, err = a.PublishTrainingManualWith(ctx, ts.owner, bid, m.ID, app.TrainingPublishInput{AutoMust: auto})
		noErr(t, err)
		return m
	}
	m := pub(nil)
	station := "station:" + strconv.FormatInt(ts.station, 10)
	if len(m.Rules) != 1 || !m.Rules[0].Must || m.Rules[0].Target != "post" || m.Rules[0].Ref != station || *m.Rules[0].Due != 7 {
		t.Fatalf("the wok station within a week: %+v", m.Rules)
	}
	sh, err := a.MyTraining(ctx, ts.cook, "zh")
	noErr(t, err)
	if sh.MustLeft != 1 {
		t.Fatalf("the cook has to learn it: %+v", sh)
	}
	no := false
	if m := pub(&no); len(m.Rules) != 0 {
		t.Fatalf("the window said no: %+v", m.Rules)
	}
	// goods no station makes: all the store's staff
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET needs_prep=false WHERE id=$1`, ts.tea)
	noErr(t, err)
	if m := pub(nil); len(m.Rules) != 1 || m.Rules[0].Target != "all" {
		t.Fatalf("all staff for goods nobody makes: %+v", m.Rules)
	}
	if sh, _ := a.MyTraining(ctx, ts.cashier, "zh"); sh.MustLeft != 1 {
		t.Fatalf("the order taker has it too: %d", sh.MustLeft)
	}
}

// TestTrainingDueSoon: the reminder the day before, in the store's day.
func TestTrainingDueSoon(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	// a time zone where it is noon now
	off := 12 - time.Now().UTC().Hour()
	tz := "Etc/GMT"
	if off > 0 {
		tz = fmt.Sprintf("Etc/GMT-%d", off)
	} else if off < 0 {
		tz = fmt.Sprintf("Etc/GMT+%d", -off)
	}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2 WHERE id=$1`, bid, tz)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, ts.cook.ID, uniq("tok"))
	noErr(t, err)
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "收店", Start: "steps"})
	noErr(t, err)
	one := 1
	in := app.TrainingInput{Title: "收店", AllBranches: true, SeeAll: true, Rev: m.Rev, Steps: []app.TrainingStep{{ID: m.Steps[0].ID, Title: "关灯"}},
		Rules: []app.TrainingRule{{Target: "post", Ref: "station:" + strconv.FormatInt(ts.station, 10), Must: true, Due: &one}}}
	_, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if pushesTo(t, ts.cook.ID, "sys.push.trn.must") != 1 {
		t.Fatal("sent to the cook")
	}
	// just sent: no "due soon" on top of it
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	if pushesTo(t, ts.cook.ID, "sys.push.trn.due_soon") != 0 {
		t.Fatal("due soon right after it was sent")
	}
	_, err = a.DB.Exec(ctx, `UPDATE training_assignments SET told_at = now() - interval '1 day' WHERE manual_id=$1`, m.ID)
	noErr(t, err)
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	if n := pushesTo(t, ts.cook.ID, "sys.push.trn.due_soon"); n != 1 {
		t.Fatalf("one reminder a day, not %d", n)
	}
	var title, key string
	noErr(t, a.DB.QueryRow(ctx, `SELECT payload->'message'->'args'->>1, payload->'message'->>'body_key' FROM jobs WHERE kind='push'
		AND (payload->>'user_id')::bigint=$1 AND payload->'message'->>'title_key'='sys.push.trn.due_soon'`, ts.cook.ID).Scan(&title, &key))
	if title != "收店" || key != "sys.push.trn.by" {
		t.Fatalf("the reminder names the manual and the day: %s %s", title, key)
	}
}
