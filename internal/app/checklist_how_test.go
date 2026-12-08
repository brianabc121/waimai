package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// "怎么做" on a checklist item (docs/CHECKLIST_DESIGN.md §5.4, Q20): a
// training manual, or one of its steps, hung on an item; the person doing
// the item sees it where they may read the manual, and only then.
func TestChecklistHow(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	bid := f.s.branchID

	// two manuals: one everyone reads, of three steps; one only the
	// packing post reads
	manual := func(title string, seeAll bool, rules []app.TrainingRule, steps ...string) *app.TrainingManual {
		t.Helper()
		m, err := a.CreateTrainingManual(ctx, f.owner, bid, app.NewTrainingInput{Title: title, Start: "steps"})
		noErr(t, err)
		in := app.TrainingInput{Title: title, AllBranches: true, SeeAll: seeAll, Rules: rules, Rev: m.Rev}
		for i, s := range steps {
			st := app.TrainingStep{Title: s}
			if i == 0 {
				st.ID = m.Steps[0].ID
			}
			in.Steps = append(in.Steps, st)
		}
		m, err = a.SaveTrainingManual(ctx, f.owner, bid, m.ID, in)
		noErr(t, err)
		return m
	}
	wash := manual("洗手间清洁", true, nil, "戴手套", "刷马桶", "拖地")
	cash := manual("收钱箱", false, []app.TrainingRule{{Target: "post", Ref: "packing"}}, "点钱")

	list, err := a.ChecklistManuals(ctx, bid)
	noErr(t, err)
	got := map[int64]app.CkManualRef{}
	for _, m := range list {
		got[m.ID] = m
	}
	if w := got[wash.ID]; w.Title != "洗手间清洁" || w.Status != "draft" || !w.SeeAll || len(w.Steps) != 3 || w.Steps[1].ID != wash.Steps[1].ID {
		t.Fatalf("the manuals to choose from: %+v", w)
	}
	if c := got[cash.ID]; c.SeeAll || len(c.Steps) != 1 {
		t.Fatalf("a manual for some: %+v", c)
	}

	step2 := wash.Steps[1].ID
	in := app.Checklist{Name: "洗手间巡查", DaysKind: "daily", Anchor: "fixed", StartAt: "09:00", DueMin: 60, CloseMin: 60,
		Branches: []int64{bid}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{
			{Name: "刷马桶", Method: "tick", ManualID: &wash.ID, ManualStep: &step2},
			{Name: "收钱箱", Method: "tick", ManualID: &cash.ID},
			{Name: "开灯", Method: "tick", ManualStep: &step2}, // a step without a manual is nothing
		}}

	// another merchant's manual, a step not in the manual: refused
	other := newCkFixture(t)
	theirs, err := a.CreateTrainingManual(ctx, other.owner, other.s.branchID, app.NewTrainingInput{Title: "别人的", Start: "steps"})
	noErr(t, err)
	bad := in
	bad.Items = []app.ChecklistItem{{Name: "x", Method: "tick", ManualID: &theirs.ID}}
	if _, err := a.SaveChecklist(ctx, f.owner, bid, bad); err == nil {
		t.Fatal("another merchant's manual was hung on an item")
	}
	wrongStep := cash.Steps[0].ID
	bad.Items = []app.ChecklistItem{{Name: "x", Method: "tick", ManualID: &wash.ID, ManualStep: &wrongStep}}
	if _, err := a.SaveChecklist(ctx, f.owner, bid, bad); err == nil {
		t.Fatal("a step of another manual was taken")
	}

	c, err := a.SaveChecklist(ctx, f.owner, bid, in)
	noErr(t, err)
	if it := c.Items[0]; it.ManualID == nil || *it.ManualID != wash.ID || it.ManualStep == nil || *it.ManualStep != step2 {
		t.Fatalf("the item's manual: %+v", it)
	}
	if it := c.Items[2]; it.ManualID != nil || it.ManualStep != nil {
		t.Fatalf("a step without a manual was kept: %+v", it)
	}

	f.plan(t, "08:00")
	how := func(u *app.User, item string) *app.CkHow {
		t.Helper()
		for _, m := range runOf(t, f.mine(t, u, "09:05"), "洗手间巡查").Marks {
			if m.Name == item {
				return m.How
			}
		}
		t.Fatalf("no item %s", item)
		return nil
	}
	// drafts: no one reads them yet
	if h := how(f.waiter, "刷马桶"); h != nil {
		t.Fatalf("a draft shown: %+v", h)
	}
	_, err = a.PublishTrainingManual(ctx, f.owner, bid, wash.ID)
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, f.owner, bid, cash.ID)
	noErr(t, err)

	h := how(f.waiter, "刷马桶")
	if h == nil || h.Manual != wash.ID || h.Title != "洗手间清洁" || h.Step == nil || *h.Step != step2 || h.StepNo != 2 || h.StepTitle != "刷马桶" {
		t.Fatalf("the waiter's 怎么做: %+v", h)
	}
	// the cash box manual is the packing post's: the cook (packing) sees it, the waiter not
	if h := how(f.waiter, "收钱箱"); h != nil {
		t.Fatalf("a manual the waiter may not read: %+v", h)
	}
	if h := how(f.cook, "收钱箱"); h == nil || h.Manual != cash.ID || h.Step != nil || h.StepNo != 0 {
		t.Fatalf("the cook's 怎么做: %+v", h)
	}
	if h := how(f.cook, "开灯"); h != nil {
		t.Fatalf("an item with nothing hung: %+v", h)
	}
	// the manual switched off: gone from the item
	_, err = a.SetTrainingManualState(ctx, f.owner, bid, wash.ID, "off")
	noErr(t, err)
	if h := how(f.waiter, "刷马桶"); h != nil {
		t.Fatalf("a manual switched off shown: %+v", h)
	}
}
