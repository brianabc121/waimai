package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// Code review R12, the sixth part: what the level pages are given
// (docs/reviews/R12-d70f746.md §7.6, F23). No amount or balance is written.

// F23-3: two admins with the rules open: the second to save is told, and
// what the first saved stays.
func TestReviewR12B6LevelRulesVersion(t *testing.T) {
	need(t)
	ctx, a, admin := context.Background(), testApp, adminActor(t)
	was := levelRules(t, func(r *levels.Rules) { r.HoldDays = 61 })
	mine, theirs := was.Rules, was.Rules
	theirs.HoldDays = 45
	v, err := a.SaveLevelRulesFrom(ctx, admin, theirs, was.Version)
	noErr(t, err)
	if v.Version != was.Version+1 || v.Rules.HoldDays != 45 {
		t.Fatalf("the first saved: version %d, %d days", v.Version, v.Rules.HoldDays)
	}
	mine.MaxDown = 2
	_, err = a.SaveLevelRulesFrom(ctx, admin, mine, was.Version)
	wantCode(t, err, "LEVEL_RULES_CHANGED")
	now, err := a.LevelRulesOf(ctx)
	noErr(t, err)
	if now.Version != v.Version || now.Rules.HoldDays != 45 || now.Rules.MaxDown != 1 {
		t.Fatalf("the rules after: version %d, %d days, %d down", now.Version, now.Rules.HoldDays, now.Rules.MaxDown)
	}
	// over the new ones it is saved
	next := now.Rules
	next.MaxDown = 2
	v, err = a.SaveLevelRulesFrom(ctx, admin, next, now.Version)
	noErr(t, err)
	if v.Rules.MaxDown != 2 || v.Rules.HoldDays != 45 {
		t.Fatalf("saved again: %d days, %d down", v.Rules.HoldDays, v.Rules.MaxDown)
	}
}

// F23-6: points sent twice with one key are given once; another key, or
// none, is another adjustment.
func TestReviewR12B6LevelAdjustOnce(t *testing.T) {
	need(t)
	ctx, a, admin := context.Background(), testApp, adminActor(t)
	id, _ := customer(t)
	in := app.LevelAdjustIn{Points: 70, Note: "测试", Key: uniq("k")}
	for i := 0; i < 2; i++ {
		u, err := a.AdjustLevel(ctx, admin, id, in)
		noErr(t, err)
		if u.Growth != 70 || u.Score.Adjust != 70 {
			t.Fatalf("try %d: growth %d, adjusted %d", i+1, u.Growth, u.Score.Adjust)
		}
	}
	var acts int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action = 'level.adjust' AND target_id = $1`, id).Scan(&acts))
	if acts != 1 {
		t.Fatalf("noted %d times", acts)
	}
	other := in
	other.Points = 80
	_, err := a.AdjustLevel(ctx, admin, id, other)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	other.Key = uniq("k")
	_, err = a.AdjustLevel(ctx, admin, id, other)
	noErr(t, err)
	levelPlus(t, id, 5)
	levelPlus(t, id, 5)
	// 70 + 80 + 5 + 5
	leveled(t, "four adjustments", id, 2, 160)
}

// F23-7: a long record is read to its first line.
func TestReviewR12B6LevelRecordPages(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	id, _ := customer(t)
	_, err := a.DB.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at, n)
		SELECT $1, 'comment', 'comment:' || (900000000 + i), now() - make_interval(hours => 700 - i), 20 FROM generate_series(1, 650) i`, id)
	noErr(t, err)
	u, err := a.LevelUserOf(ctx, id)
	noErr(t, err)
	if len(u.Records) != 300 || !u.More {
		t.Fatalf("the first page: %d lines, more %v", len(u.Records), u.More)
	}
	seen, last := map[int64]bool{}, u.Records[len(u.Records)-1]
	for _, r := range u.Records {
		seen[r.ID] = true
	}
	for _, want := range []struct {
		n    int
		more bool
	}{{300, true}, {50, false}, {0, false}} {
		list, more, err := a.LevelRecordsOf(ctx, id, last.ID)
		noErr(t, err)
		if len(list) != want.n || more != want.more {
			t.Fatalf("a page: %d lines, more %v, not %+v", len(list), more, want)
		}
		for _, r := range list {
			if seen[r.ID] || r.At.After(last.At) {
				t.Fatalf("line %d comes again or out of order", r.ID)
			}
			seen[r.ID], last = true, r
		}
	}
	if len(seen) != 650 {
		t.Fatalf("%d lines read of 650", len(seen))
	}
	// one of the oldest can be taken out as gamed
	if _, err := a.ConfirmLevelSpam(ctx, adminActor(t), id, app.LevelSpamIn{Facts: []int64{last.ID}, Reason: "刷分"}); err != nil {
		t.Fatalf("the oldest line taken out: %v", err)
	}
}

// F23-8: the card for a new level names its coupon only while the coupon
// can still be used.
func TestReviewR12B6LevelCheerCoupon(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code = 'PH', country = 'Philippines', currency = 'PHP' WHERE id = $1`, s.branchID)
	noErr(t, err)
	levelRules(t, levelCoupons("on", true))
	id, _ := customer(t)
	levelPlus(t, id, 200) // Lv3: 20.00 off 200.00, for 30 days
	gift := func(step string, now time.Time, want bool) {
		t.Helper()
		v, err := a.MyLevelAt(ctx, id, true, now)
		noErr(t, err)
		if v.Cheer != 3 || (v.Gift != nil) != want {
			t.Fatalf("%s: cheer %d, gift %+v", step, v.Cheer, v.Gift)
		}
	}
	now := time.Now()
	gift("just given", now, true)
	gift("a month and a day on", now.AddDate(0, 0, 31), false)
	_, err = a.DB.Exec(ctx, `UPDATE customer_coupons SET status = 'void' WHERE id = (SELECT coupon_id FROM level_grants WHERE customer_id = $1 AND kind = 'up')`, id)
	noErr(t, err)
	gift("taken back", now, false)
}

// F23-5, F23-9: what the customer's page is told of the window and of the
// level a review leaves.
func TestReviewR12B6LevelPageNumbers(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	levelRules(t, func(r *levels.Rules) { r.Mode, r.MaxDown = "on", 2 })
	id := levelFallen(t) // Lv3 with 30: Lv1's
	v, err := a.MyLevelOf(ctx, id, true)
	noErr(t, err)
	if v.Window != "rolling" || v.Keep == nil || v.Keep.Safe || v.Keep.DownAt == nil || v.Keep.DownTo != 1 {
		t.Fatalf("two levels at a time: %s", toJSON(t, v))
	}
	levelRules(t, func(r *levels.Rules) { r.Mode = "on" })
	v, err = a.MyLevelOf(ctx, id, true)
	noErr(t, err)
	if v.Keep == nil || v.Keep.DownTo != 2 {
		t.Fatalf("one level at a time: %s", toJSON(t, v))
	}
	levelRules(t, func(r *levels.Rules) { r.Mode, r.Window = "on", "total" })
	if _, err = a.FreezeLevel(ctx, adminActor(t), id, app.LevelFreezeIn{Days: 30, Reason: "测试"}); err != nil {
		t.Fatal(err)
	}
	v, err = a.MyLevelOf(ctx, id, true)
	noErr(t, err)
	if v.Window != "total" || !v.Frozen || v.Keep != nil {
		t.Fatalf("frozen, everything counted: %s", toJSON(t, v))
	}
}

// F23-14: "N meetups at once" is shown only where the level gives more than
// anyone has.
func TestReviewR12B6LevelMeetupPerk(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	meetupRules(t, func(r *app.MeetupRules) { r.MaxOpen = 5 })
	levelRules(t, func(r *levels.Rules) {
		r.Mode = "on"
		for i := range r.Levels {
			r.Levels[i].Perks.Meetups = 0
		}
		r.Levels[1].Perks.Meetups, r.Levels[2].Perks.Meetups, r.Levels[3].Perks.Meetups = 4, 5, 6
	})
	id, _ := customer(t)
	levelPlus(t, id, 200) // Lv3
	v, err := a.MyLevelOf(ctx, id, true)
	noErr(t, err)
	l, err := a.LevelLadderOf(ctx, id)
	noErr(t, err)
	if v.Level != 3 || v.Perks.Meetups != 0 || l.Steps[1].Perks.Meetups != 0 || l.Steps[2].Perks.Meetups != 0 || l.Steps[3].Perks.Meetups != 6 {
		t.Fatalf("shown: Lv%d %d; the ladder %d %d %d", v.Level, v.Perks.Meetups, l.Steps[1].Perks.Meetups, l.Steps[2].Perks.Meetups, l.Steps[3].Perks.Meetups)
	}
}

// F21-9: a meetup's group says it cannot be handed over; another group
// says nothing.
func TestReviewR12B6GroupFixed(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := newMeetupCity(t)
	host, on := meetupHost(t), true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.Group = 8, &on })
	noErr(t, err)
	v, err := a.OwnGroupMembers(ctx, host, meetupPage(t, host, m.Code).GroupID)
	noErr(t, err)
	if !v.Fixed {
		t.Fatal("a meetup's group can be handed over")
	}
	owner := old(t)
	v, err = a.OwnGroupMembers(ctx, owner, ownGroup(t, owner))
	noErr(t, err)
	if v.Fixed {
		t.Fatal("their own group cannot be handed over")
	}
}
