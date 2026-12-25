package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// Code review R12 (main d70f746), the sixth part: 用户等级
// (docs/reviews/R12-d70f746.md §7.6). The points are worked out by hand
// from docs/USER_LEVEL_DESIGN.md; no price, order amount or balance is
// written by any of it.

// levelNowRun is the day's run going on now, begun before: its row is
// there, so that a Monday's does not put every customer with those to
// work out.
func levelNowRun(t *testing.T) (now, run time.Time) {
	t.Helper()
	ctx := context.Background()
	now = time.Now()
	run = levels.Default().LastRun(now)
	_, err := testApp.DB.Exec(ctx, `DELETE FROM level_dirty`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO level_runs (kind, day) VALUES ('daily', $1)
		ON CONFLICT (kind, day) WHERE kind <> 'manual' DO UPDATE SET finished_at = NULL`, levels.Day(run))
	noErr(t, err)
	return now, run
}

// levelDirtyAt is when a customer was put with those to work out, nil when
// they are not.
func levelDirtyAt(t *testing.T, id int64) *time.Time {
	t.Helper()
	var at *time.Time
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT max(at) FROM level_dirty WHERE customer_id = $1`, id).Scan(&at))
	return at
}

// staffPhone gives a store's owner this customer's number.
func staffPhone(t *testing.T, s *store, id int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE users SET phone = (SELECT phone FROM customers WHERE id = $2) WHERE username = $1`, s.ownerName, id)
	noErr(t, err)
}

// B46-1: what happens after the day's run time, before the run comes to the
// customer, waits for the next run: not for the Monday after.
func TestReviewR12B6LevelLateFacts(t *testing.T) {
	need(t)
	s := newStore(t, true)
	cust, phone := customer(t)
	now, run := levelNowRun(t)
	// with those to work out since yesterday; then an order, done now
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO level_dirty (customer_id, at) VALUES ($1, $2)`, cust, run.Add(-time.Hour))
	noErr(t, err)
	levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 1})
	res, err := testApp.LevelDailyAt(context.Background(), now)
	noErr(t, err)
	if res.Left != 0 {
		t.Fatalf("the run: %+v", res)
	}
	if at := levelDirtyAt(t, cust); at == nil || !at.After(run) {
		t.Fatalf("their order is not for the next run: %v", at)
	}
	// 82.45: 8 + 2, and the first order 20
	levelRunAt(t, levelClock(0), cust)
	leveled(t, "the next run", cust, 1, 30)
}

// B46-1: rules saved while a run goes on: it works nobody out by the old
// ones, who would then not be worked out by the new.
func TestReviewR12B6LevelRulesMeanwhile(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	levelRules(t, func(r *levels.Rules) { r.HoldDays = 61 })
	cust, _ := customer(t)
	now, run := levelNowRun(t)
	_, err := a.DB.Exec(ctx, `INSERT INTO level_dirty (customer_id, at) VALUES ($1, $2)`, cust, run.Add(-time.Hour))
	noErr(t, err)
	// the rules being saved: their version is another one, not kept yet
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `UPDATE level_rules SET version = version + 1 WHERE id = 1`)
	noErr(t, err)
	done := make(chan error, 1)
	go func() { _, err := a.LevelDailyAt(ctx, now); done <- err }()
	select {
	case err := <-done:
		noErr(t, err)
	case <-time.After(700 * time.Millisecond):
	}
	noErr(t, tx.Commit(ctx))
	select {
	case err := <-done:
		noErr(t, err)
	case <-time.After(20 * time.Second):
		t.Fatal("the run did not end")
	default:
	}
	time.Sleep(200 * time.Millisecond)
	if levelDirtyAt(t, cust) == nil {
		t.Fatal("worked out by the rules that were being replaced, and no longer with those to work out")
	}
}

// B46-3: a currency taken off "多少钱算 1 分" stays off. B46-13: fewer levels
// tried: nobody is left at one that is gone. B46-15: and when they are
// saved, going down for that is not "升级".
func TestReviewR12B6LevelRules(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	levelPlus(t, cust, 700)
	// there since they had the orders Lv4 asks for
	_, err := a.DB.Exec(ctx, `UPDATE customer_levels SET level = 4 WHERE customer_id = $1`, cust)
	noErr(t, err)
	r := levels.Default()
	r.Levels = slices.Clone(r.Levels[:3])
	try, err := a.TryLevels(ctx, r)
	noErr(t, err)
	n := 0
	for i, x := range try.After {
		if n += x; i >= 3 && x != 0 {
			t.Fatalf("%d are at Lv%d of three: %v", x, i+1, try.After)
		}
	}
	if n != try.Total {
		t.Fatalf("%d of %d after: %v", n, try.Total, try.After)
	}

	v := levelRules(t, func(r *levels.Rules) {
		delete(r.Per, "USD")
		r.Levels = r.Levels[:3]
	})
	if _, there := v.Rules.Per["USD"]; there || v.Rules.Per["PHP"] == 0 {
		t.Fatalf("the currencies kept: %v", v.Rules.Per)
	}
	levelRunAt(t, levelClock(0), cust)
	if u := leveled(t, "three levels", cust, 3, 700); u.Changes[0].Reason != "rules" || u.Changes[0].From != 4 || u.Changes[0].To != 3 {
		t.Fatalf("three levels: %s", toJSON(t, u.Changes))
	}
}

// levelFallen is a customer at Lv3 whose points are Lv1's, long since held.
func levelFallen(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	levelPlus(t, id, 250)
	if u := levelPlus(t, id, -220); u.Level != 3 || u.Reach != 1 {
		t.Fatalf("fallen: %s", toJSON(t, u))
	}
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customer_levels SET hold_until = now() - interval '1 day' WHERE customer_id = $1`, id)
	noErr(t, err)
	return id
}

// levelReviews is the clock ten minutes after the run of a 1st, the first of
// so many in a row that can each have a review: none on a Monday, when
// everyone is worked out again, and none 28 days after the one before, as
// TestLevelMonthlyReview has it.
func levelReviews(n int) time.Time {
	for first := levelMonth(0, 0); ; first = first.AddDate(0, 1, 0) {
		ok := true
		for i := range n {
			m := first.AddDate(0, i, 0)
			ok = ok && m.Weekday() != time.Monday && (i == 0 || m.Month() != time.March)
		}
		if ok {
			return first
		}
	}
}

// B46-4: a review that takes a level and will take another tells of both:
// the word is the notice the next one asks for.
func TestReviewR12B6LevelDownAndWarned(t *testing.T) {
	need(t)
	levelRules(t, func(r *levels.Rules) { r.Mode = "on" })
	id, first := levelFallen(t), levelReviews(2)
	levelRunAt(t, first, id)
	if n := msgs(t, id, "level.warn"); n != 1 {
		t.Fatalf("told %d times before the first level", n)
	}
	levelRunAt(t, first.AddDate(0, 1, 0), id)
	u := leveled(t, "down a level, and another to come", id, 2, 30)
	if u.WarnAt == nil || msgs(t, id, "level.down") != 1 || msgs(t, id, "level.warn") != 2 {
		t.Fatalf("down a level, and another to come: down %d, warned %d", msgs(t, id, "level.down"), msgs(t, id, "level.warn"))
	}
}

// B46-5: the platform's points of after the run's time are not lost to the
// review that is still going on.
func TestReviewR12B6LevelReviewKeepsLater(t *testing.T) {
	need(t)
	ctx := context.Background()
	id, _ := customer(t)
	levelPlus(t, id, 250)
	clock := levelReviews(1)
	run := levels.Default().LastRun(clock)
	// the 250 were given three minutes into the run
	_, err := testApp.DB.Exec(ctx, `UPDATE growth_facts SET at = $2 WHERE customer_id = $1`, id, run.Add(3*time.Minute))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE customer_levels SET computed_at = $2, hold_until = now() WHERE customer_id = $1`, id, run.Add(3*time.Minute))
	noErr(t, err)
	levelRunAt(t, clock, []int64{}...)
	var on *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reviewed_on FROM customer_levels WHERE customer_id = $1`, id).Scan(&on))
	if u := leveled(t, "the review", id, 3, 250); on == nil || u.WarnAt != nil || !u.ComputedAt.Equal(run.Add(3*time.Minute)) {
		t.Fatalf("the review: %s", toJSON(t, u))
	}
}

// B46-11: no run on the 1st: the review is with the first run there is.
func TestReviewR12B6LevelReviewLate(t *testing.T) {
	need(t)
	ctx := context.Background()
	id := levelFallen(t)
	first := levelReviews(1)
	month := levels.Day(first)
	_, err := testApp.DB.Exec(ctx, `DELETE FROM level_runs WHERE day >= $1::date AND kind <> 'manual'`, month)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO level_runs (kind, day, finished_at) VALUES ('daily', $1::date - 3, now()) ON CONFLICT DO NOTHING`, month)
	noErr(t, err)
	late := first.AddDate(0, 0, 1)
	if late.In(levels.Manila).Weekday() == time.Monday {
		late = late.AddDate(0, 0, 1)
	}
	if res := levelRunAt(t, late, id); res.Warned < 1 {
		t.Fatalf("the month's first run: %+v", res)
	}
	if u := leveled(t, "told, a day late", id, 3, 30); u.WarnAt == nil {
		t.Fatalf("told, a day late: %s", toJSON(t, u))
	}
	// once a month all the same
	res, err := testApp.LevelDailyAt(ctx, late.AddDate(0, 0, 1))
	noErr(t, err)
	if res.Warned != 0 || res.Downs != 0 {
		t.Fatalf("reviewed again: %+v", res)
	}
}

// B46-12: one customer who cannot be worked out holds up neither the others
// nor the review. B46-24: and the platform's "现在重算" is kept all the same.
func TestReviewR12B6LevelOneFails(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	bad, good := levelFallen(t), levelFallen(t)
	_, err := a.DB.Exec(ctx, `CREATE FUNCTION test_level_fails() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$`)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(ctx, `DROP TRIGGER IF EXISTS test_level_fails ON customer_levels; DROP FUNCTION test_level_fails()`)
		noErr(t, err)
	})
	_, err = a.DB.Exec(ctx, `CREATE TRIGGER test_level_fails BEFORE UPDATE ON customer_levels FOR EACH ROW WHEN (NEW.customer_id = `+itoa(bad)+`)
		EXECUTE FUNCTION test_level_fails()`)
	noErr(t, err)

	clock := levelReviews(1)
	_, err = a.DB.Exec(ctx, `DELETE FROM level_dirty`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM level_runs WHERE day >= $1::date AND kind <> 'manual'`, levels.Day(clock))
	noErr(t, err)
	levelTouch(t, bad)
	res, err := a.LevelDailyAt(ctx, clock)
	if err == nil {
		t.Fatal("it does not say that one could not be worked out")
	}
	if u := leveled(t, "the others are reviewed", good, 3, 30); u.WarnAt == nil {
		t.Fatalf("the others are reviewed: %+v %s", res, toJSON(t, u))
	}

	// "现在重算": one fails, the other is worked out, and both runs are kept
	_, err = a.DB.Exec(ctx, `DELETE FROM level_dirty`)
	noErr(t, err)
	levelTouch(t, bad)
	levelTouch(t, good)
	var before, after int
	manual := `SELECT count(*) FROM level_runs WHERE kind = 'manual'`
	noErr(t, a.DB.QueryRow(ctx, manual).Scan(&before))
	if _, err = a.LevelRunNow(ctx, adminActor(t)); err == nil {
		t.Fatal("现在重算 does not say that one failed")
	}
	noErr(t, a.DB.QueryRow(ctx, manual).Scan(&after))
	if after != before+1 {
		t.Fatalf("%d runs kept, by hand %d", after, before+1)
	}
}

// B46-7: a group order refunded in full is worth nothing to the one who
// started it nor to those in it. B46-10: at their own store it is worth
// nothing to one in it. B46-17: head office's finance is staff too.
func TestReviewR12B6LevelGroupOrder(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx := context.Background()
	rice, noodles, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000), g.goods(t, "奶茶", 9000)
	order := func() *app.Order {
		cart := g.start(t)
		g.add(t, g.ann, cart, one(rice))
		g.add(t, g.bob, cart, one(noodles))
		g.add(t, g.cat, cart, one(tea))
		o := deliver(t, g.store, g.order(t, cart))
		checked(t, "delivered", o.ID)
		return o
	}
	o := order()
	levelRunAt(t, levelClock(0), g.ann, g.bob, g.cat)
	leveled(t, "one who ordered in it", g.bob, 1, 3)
	leveled(t, "another", g.cat, 1, 3)
	_, err := testApp.DB.Exec(ctx, `DELETE FROM level_dirty`)
	noErr(t, err)
	// all of it goes back: 420.00 of goods and the 49.00 for the way
	refundOf(t, g.store, o, "store", o.Totals.Total, nil, o.Items...)
	for _, id := range []int64{g.ann, g.bob, g.cat} {
		if levelDirtyAt(t, id) == nil {
			t.Fatalf("customer %d is not worked out again", id)
		}
	}
	levelRunAt(t, levelClock(1), g.ann, g.bob, g.cat)
	if u := leveled(t, "the one who started it", g.ann, 2, 0); levelLine(t, u, levels.KGroupHost).Void != "refunded" {
		t.Fatalf("the one who started it: %s", toJSON(t, u.Records))
	}
	if u := leveled(t, "one who ordered in it", g.bob, 1, 0); levelLine(t, u, levels.KGroupJoin).Void != "refunded" {
		t.Fatalf("one who ordered in it: %s", toJSON(t, u.Records))
	}

	// Bob is the store's owner, Cat in the finance of its head office: neither gets any
	staffPhone(t, g.store, g.bob)
	fin := chainStaff(t, g.store, g.cat, "finance")
	order()
	levelRunAt(t, levelClock(2), g.ann, g.bob, g.cat)
	for name, id := range map[string]int64{"the owner": g.bob, "head office's finance (" + itoa(fin) + ")": g.cat} {
		u := leveled(t, name, id, 1, 0)
		if !slices.ContainsFunc(u.Records, func(r app.LevelRecord) bool { return r.Kind == levels.KGroupJoin && r.Void == "own_store" }) {
			t.Fatalf("%s: %s", name, toJSON(t, u.Records))
		}
	}
}

// chainStaff makes a user of head office only, with a role and a
// customer's number.
func chainStaff(t *testing.T, s *store, customerID int64, role string) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `WITH u AS (INSERT INTO users (username, password_hash, display_name, phone)
			SELECT $1, '', 'x', phone FROM customers WHERE id = $2 RETURNING id)
		INSERT INTO merchant_roles (merchant_id, user_id, role) SELECT b.merchant_id, u.id, $4 FROM u, branches b WHERE b.id = $3 RETURNING user_id`,
		uniq("hq"), customerID, s.branchID, role).Scan(&id))
	return id
}

// levelPlaza is a plaza open to everyone, with a store in it.
func levelPlaza(t *testing.T, limited int) *store {
	t.Helper()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Limited.Posts, r.LimitedDays = 0, 0, 20, 20, limited
	})
	p := newPlace(t)
	s := newStore(t, true)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	return s
}

// B46-6: a post taken down does not cost less once it is too old to be read.
// B46-14: a comment is not lost with the post somebody else deleted. B46-18:
// a post shows an order that counts, or gets no more for it. B46-19: likes
// of an account dealt with, for as long as the community says. B46-20: a
// post nobody saw costs nothing.
func TestReviewR12B6LevelPlaza(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s := levelPlaza(t, 90)
	ann, bob := eater(t, s), eater(t, s)
	sql := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}

	// Bob's comment on Ann's post: 30 of his first order, and 1
	plain, err := customerPost(t, ann, s, "奶茶不错")
	noErr(t, err)
	_, err = a.AddComment(ctx, bob, plain.ID, app.CommentIn{Body: "看着不错"})
	noErr(t, err)
	// Bob was dealt with 45 days ago; his like and another's
	liker := eater(t, s)
	sql(`UPDATE community_profiles SET struck_at = now() - interval '45 days' WHERE customer_id = $1`, bob)
	for _, who := range []int64{bob, liker} {
		_, err = a.LikePost(ctx, who, plain.ID, true)
		noErr(t, err)
	}
	levelRunAt(t, levelClock(1), ann, bob)
	leveled(t, "a comment", bob, 1, 31)
	u, err := a.LevelUserOf(ctx, ann)
	noErr(t, err)
	if n := levelLine(t, u, levels.KLikes).N; n != 1 {
		t.Fatalf("%d likes count, one is of an account the platform dealt with 45 days ago", n)
	}

	// Ann's post with her order, refunded since: a post's 2 and not 3 more
	var orderNo string
	var orderID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_no, id FROM orders WHERE customer_id = $1`, liker).Scan(&orderNo, &orderID))
	show, err := a.CreateCustomerPost(ctx, liker, app.CustomerPostIn{Body: "晒这一单", Topic: "show", OrderNo: orderNo, Items: []int64{s.tea}}, uniq("k"))
	noErr(t, err)
	levelRunAt(t, levelClock(2), liker)
	leveled(t, "a post with an order", liker, 1, 35)
	o, err := a.GetOrder(ctx, orderID)
	noErr(t, err)
	levelRefund(t, s, o, o.Items[0].ID, 1, o.Totals.Total)
	levelRunAt(t, levelClock(3), liker)
	if u := leveled(t, "the order refunded", liker, 1, 2); levelLine(t, u, levels.KPost).Flag {
		t.Fatalf("the order refunded, post %d: %s", show.ID, toJSON(t, u.Records))
	}

	// Ann deletes her post, and it goes from its table with what was under it
	noErr(t, a.DeleteMyPost(ctx, ann, plain.ID))
	sql(`DELETE FROM posts WHERE id = $1`, plain.ID)
	levelTouch(t, bob)
	levelRunAt(t, levelClock(4), bob)
	leveled(t, "the post his comment was under is gone", bob, 1, 31)

	// a post of Bob's taken down, long after it was written: 10, for as long as any
	old, err := customerPost(t, bob, s, "老动态")
	noErr(t, err)
	sql(`UPDATE posts SET status = 'removed', gone_at = now() WHERE id = $1`, old.ID)
	levelRunAt(t, levelClock(5), bob)
	leveled(t, "taken down", bob, 1, 21)
	sql(`UPDATE posts SET publish_at = now() - interval '500 days' WHERE id = $1`, old.ID)
	levelRunAt(t, levelClock(6), bob)
	leveled(t, "taken down, too old to be read", bob, 1, 21)
	// put back on appeal, it costs nothing
	sql(`UPDATE posts SET status = 'published', gone_at = NULL WHERE id = $1`, old.ID)
	levelRunAt(t, levelClock(7), bob)
	leveled(t, "put back", bob, 1, 31)

	// one whose video was on its way when the platform cleaned up after its writer
	cat := eater(t, s)
	way, err := customerPost(t, cat, s, "视频在路上")
	noErr(t, err)
	sql(`UPDATE posts SET status = 'preparing' WHERE id = $1`, way.ID)
	_, err = a.CleanupCustomer(ctx, adminActor(t), cat, app.CleanupIn{Rule: 3, Days: 7})
	noErr(t, err)
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM posts WHERE id = $1`, way.ID).Scan(&status))
	levelRunAt(t, levelClock(8), cat)
	u, err = a.LevelUserOf(ctx, cat)
	noErr(t, err)
	if status != "removed" || slices.ContainsFunc(u.Records, func(r app.LevelRecord) bool { return r.Kind == levels.KRemoved }) {
		t.Fatalf("a post nobody saw (%s): %s", status, toJSON(t, u.Records))
	}
}

// B46-16: under "从注册到现在" an order of 800 days ago counts.
func TestReviewR12B6LevelTotal(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, true)
	cust, phone := customer(t)
	o, _ := levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 1})
	_, err := testApp.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '800 days' WHERE id = $1`, o.ID)
	noErr(t, err)
	levelRules(t, func(r *levels.Rules) { r.Window = "total" })
	levelTouch(t, cust)
	levelRunAt(t, levelClock(0), cust)
	if u := leveled(t, "all the time", cust, 1, 30); u.Score.Orders != 1 {
		t.Fatalf("all the time: %s", toJSON(t, u))
	}
}

// B46-21: 确认刷分 takes back the platform's yes to the top level. B46-22: an
// account that is closed is nobody's to change.
func TestReviewR12B6LevelActs(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	levelRules(t, func(r *levels.Rules) { r.Levels[2].Confirm = true })
	s := newStore(t, true)
	id, phone := customer(t)
	// 2,111.05: 211 capped at a day's 200, and the first order's 20: Lv3, that asks
	levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 29})
	levelRunAt(t, levelClock(0), id)
	_, err := a.ConfirmLevelTop(ctx, admin, id, true)
	noErr(t, err)
	u := leveled(t, "confirmed", id, 3, 220)
	u, err = a.ConfirmLevelSpam(ctx, admin, id, app.LevelSpamIn{Facts: []int64{levelLine(t, u, levels.KOrder).ID}, Reason: "x"})
	noErr(t, err)
	if u.Level != 1 || u.TopOKAt != nil {
		t.Fatalf("确认刷分: Lv%d, confirmed %v", u.Level, u.TopOKAt)
	}
	if u = levelPlus(t, id, 300); u.Level != 2 || !u.TopWait {
		t.Fatalf("reached again: Lv%d, waits %v", u.Level, u.TopWait)
	}

	_, err = a.DB.Exec(ctx, `UPDATE customers SET closed_at = now() WHERE id = $1`, id)
	noErr(t, err)
	_, err = a.AdjustLevel(ctx, admin, id, app.LevelAdjustIn{Points: 10, Note: "x"})
	wantCode(t, err, "INVALID_STATE")
}
