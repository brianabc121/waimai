package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// 用户等级 against the real database (docs/USER_LEVEL_DESIGN.md §14.5): what
// customers do goes through the real orders, refunds, reviews, posts and
// group orders, the day's run is run as if the clock were at its hour, and
// the numbers were worked out by hand. The sums themselves (the limits of a
// day, the currencies, the samples DJ-S1–DJ-S4) are internal/levels' tests.
//
// 成长值 reads what was paid and writes no amount: every step that writes
// an order's money is still checked with CheckOrderMoney.

// levelClock is the clock ten minutes after a day's run: the next one from
// now for 0, n days later for n. Never a Monday's, when everyone is worked
// out again and other tests' customers would be too.
func levelClock(n int) time.Time {
	now := time.Now().In(levels.Manila)
	run := time.Date(now.Year(), now.Month(), now.Day(), levels.Default().Hour, 0, 0, 0, levels.Manila)
	if !run.After(now) {
		run = run.AddDate(0, 0, 1)
	}
	for run = run.AddDate(0, 0, n); run.Weekday() == time.Monday; {
		run = run.AddDate(0, 0, 1)
	}
	return run.Add(10 * time.Minute)
}

// levelMonth is the clock ten minutes after the run of a 1st: the first 1st
// that is at least so many days (and an hour) from now for 0, the next one
// for each n. Never a Monday, as with levelClock.
func levelMonth(days, n int) time.Time {
	from := time.Now().In(levels.Manila).AddDate(0, 0, days).Add(time.Hour)
	first := time.Date(from.Year(), from.Month(), 1, levels.Default().Hour, 0, 0, 0, levels.Manila)
	for first.Before(from) || first.Weekday() == time.Monday || n > 0 {
		if !first.Before(from) && first.Weekday() != time.Monday {
			n--
		}
		first = first.AddDate(0, 1, 0)
	}
	return first.Add(10 * time.Minute)
}

// levelRunAt is the worker's task as if the clock were then, for these
// customers: what other tests left to work out is put aside, and a run of
// that day an earlier test did is forgotten.
func levelRunAt(t *testing.T, clock time.Time, ids ...int64) app.LevelRunResult {
	t.Helper()
	ctx := context.Background()
	if ids == nil {
		ids = []int64{}
	}
	_, err := testApp.DB.Exec(ctx, `DELETE FROM level_dirty WHERE NOT (customer_id = ANY($1))`, ids)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `DELETE FROM level_runs WHERE day = $1::date`, levels.Day(levels.Default().LastRun(clock)))
	noErr(t, err)
	res, err := testApp.LevelDailyAt(ctx, clock)
	noErr(t, err)
	// a Monday's run is of everyone, more than one turn has time for: the
	// worker's next turns go on with it
	for more := res; more.Left != 0; {
		if more.People == 0 {
			t.Fatalf("the run left %d to work out", more.Left)
		}
		more, err = testApp.LevelDailyAt(ctx, clock)
		noErr(t, err)
		res.People, res.Ups, res.Downs = res.People+more.People, res.Ups+more.Ups, res.Downs+more.Downs
		res.Warned, res.Coupons, res.Left = res.Warned+more.Warned, res.Coupons+more.Coupons, more.Left
	}
	return res
}

// levelTouch puts a customer with those to work out, as a change to one
// of their things does.
func levelTouch(t *testing.T, id int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO level_dirty (customer_id) VALUES ($1) ON CONFLICT DO NOTHING`, id)
	noErr(t, err)
}

// levelRules saves the platform's rules changed for a test and puts the
// defaults back after it.
func levelRules(t *testing.T, mod func(*levels.Rules)) *app.LevelRulesView {
	t.Helper()
	admin := adminActor(t)
	r := levels.Default()
	mod(&r)
	v, err := testApp.SaveLevelRules(context.Background(), admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveLevelRules(context.Background(), admin, levels.Default())
		noErr(t, err)
	})
	return v
}

// leveled reads a customer as the platform's page has them and says so
// when their level or 成长值 is not what was worked out by hand: both what
// the last run kept and what their record comes to line by line.
func leveled(t *testing.T, step string, id int64, level, growth int) *app.LevelUser {
	t.Helper()
	u, err := testApp.LevelUserOf(context.Background(), id)
	noErr(t, err)
	if u.Level != level || u.Growth != growth || u.Score.Growth != growth {
		t.Fatalf("%s: Lv%d with %d (the record comes to %d), by hand Lv%d with %d\n%s", step, u.Level, u.Growth, u.Score.Growth, level, growth, toJSON(t, u))
	}
	return u
}

// levelLine is the line of a customer's record for a thing.
func levelLine(t *testing.T, u *app.LevelUser, kind string) app.LevelRecord {
	t.Helper()
	for _, r := range u.Records {
		if r.Kind == kind {
			return r
		}
	}
	t.Fatalf("no %s in the record: %s", kind, toJSON(t, u.Records))
	return app.LevelRecord{}
}

// levelOrder is a customer's order for pickup, picked up: the order and
// the token its review is written with. Each step that writes its money is
// checked.
func levelOrder(t *testing.T, s *store, phone string, lines ...app.QuoteLineInput) (*app.Order, string) {
	t.Helper()
	ctx, a := context.Background(), testApp
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: lines}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "placed", o.ID)
	o = finishPickup(t, o, s.staff)
	checked(t, "picked up", o.ID)
	return o, p.AccessToken
}

// levelRefund refunds so many of an order's line to the customer and says
// so when the refund is not what was worked out by hand.
func levelRefund(t *testing.T, s *store, o *app.Order, item int64, qty int, want int64) {
	t.Helper()
	ctx, a := context.Background(), testApp
	in := app.RefundInput{ReasonKind: "customer", Dry: true}
	in.Lines = append(in.Lines, struct {
		ItemID int64 `json:"item_id"`
		Qty    int   `json:"qty"`
	}{item, qty})
	rq, _, err := a.Refund(ctx, o.ID, in, s.staff)
	noErr(t, err)
	if rq.Suggested != want {
		t.Fatalf("the refund suggests %d, by hand %d", rq.Suggested, want)
	}
	in.Dry, in.Method, in.Reason = false, "现金", "x"
	_, _, err = a.Refund(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "refunded", o.ID)
}

// DJ30, DJ1–DJ6: nothing moves when the customer does a thing; the day's
// run works it out. An order, its review, a refund of part and of all of
// it, and the next order.
func TestLevelDailyRun(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s := newStore(t, true)
	cust, phone := customer(t)

	// five teas at 69.00 with tax in the price: 345.00, the store's service charge of 5% 17.25,
	// the packaging 10.00: 372.25
	o, token := levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 5})
	if o.Totals.Total != 37225 {
		t.Fatalf("the order comes to %d, by hand 37225", o.Totals.Total)
	}
	// picked up, and nothing moved: they wait for the day's run
	u := leveled(t, "an order, before the run", cust, 1, 0)
	if !u.Waiting || u.ComputedAt != nil || len(u.Records) != 0 {
		t.Fatalf("before the run: %s", toJSON(t, u))
	}
	// the run of a day before the order was completed is not theirs either
	levelRunAt(t, time.Now().Add(-24*time.Hour), cust)
	leveled(t, "an order, after yesterday's run", cust, 1, 0)

	// the day's run. ⌊372.25 ÷ 10⌋ + 2 = 39, the first order ever 20: 59, Lv2 (50)
	if res := levelRunAt(t, levelClock(0), cust); res.People < 1 || res.Ups < 1 {
		t.Fatalf("the run: %+v", res)
	}
	u = leveled(t, "an order", cust, 2, 59)
	if u.Waiting || u.Score.Orders != 1 || u.Score.Classes[levels.Spend] != 59 || levelLine(t, u, levels.KOrder).Pts != 39 ||
		levelLine(t, u, levels.KOrder).Amount != 37225 || levelLine(t, u, levels.KFirst).Pts != 20 {
		t.Fatalf("after the run: %s", toJSON(t, u))
	}
	if len(u.Changes) != 1 || u.Changes[0].From != 1 || u.Changes[0].To != 2 || u.Changes[0].Reason != "up" || u.Changes[0].Growth != 59 {
		t.Fatalf("the level's changes: %s", toJSON(t, u.Changes))
	}
	// the same run again does nothing: it is done for the day
	if res, err := a.LevelDailyAt(ctx, levelClock(0)); err != nil || res.People != 0 {
		t.Fatalf("the day's run a second time: %+v %v", res, err)
	}

	// a review of 120 characters: 5 for its words and 5 for their length, at the next run
	_, err := a.SubmitReview(ctx, token, app.ReviewInput{Rating: 5, Taste: 5, Packaging: 5, Comment: strings.Repeat("好", 120)})
	noErr(t, err)
	if u = leveled(t, "a review, before the run", cust, 2, 59); !u.Waiting {
		t.Fatal("a review puts its writer with those to work out")
	}
	levelRunAt(t, levelClock(1), cust)
	u = leveled(t, "a review", cust, 2, 69)
	if u.Score.Reviews != 1 || u.Score.Classes[levels.Review] != 10 {
		t.Fatalf("a review: %s", toJSON(t, u.Score))
	}

	// two of the teas back, 138.00 and their 6.90 of the service charge: 144.90. What was paid is
	// 227.35: ⌊22.735⌋ + 2 = 24; 24 + 20 + 10 = 54
	levelRefund(t, s, o, o.Items[0].ID, 2, 14490)
	leveled(t, "two teas back, before the run", cust, 2, 69)
	levelRunAt(t, levelClock(2), cust)
	u = leveled(t, "two teas back", cust, 2, 54)
	if l := levelLine(t, u, levels.KOrder); l.Pts != 24 || l.Amount != 22735 {
		t.Fatalf("the order's line: %+v", l)
	}

	// the rest back, with the packaging: nothing was paid, so the order, "the first order" and the
	// order's review are worth nothing. Nobody goes down at a day's run: still Lv2.
	levelRefund(t, s, o, o.Items[0].ID, 3, 22735)
	levelRunAt(t, levelClock(3), cust)
	u = leveled(t, "all of it back", cust, 2, 0)
	if l := levelLine(t, u, levels.KOrder); l.Void != "refunded" || l.Pts != 0 || u.Score.Orders != 0 || u.Score.Reviews != 0 || u.Reach != 1 ||
		levelLine(t, u, levels.KReview).Void != "refunded" || levelLine(t, u, levels.KFirst).Void != "gone" {
		t.Fatalf("all of it back: %s", toJSON(t, u))
	}

	// the next order is their first that was paid for: one tea, 69.00 + 3.45 + 10.00 = 82.45,
	// 8 + 2 + 20 = 30.
	// "现在重算" is the platform not waiting for the hour.
	_, token2 := levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 1})
	leveled(t, "the next order, before the run", cust, 2, 0)
	_, err = a.DB.Exec(ctx, `DELETE FROM level_dirty WHERE customer_id <> $1`, cust)
	noErr(t, err)
	now, err := a.LevelRunNow(ctx, adminActor(t))
	noErr(t, err)
	if now.People != 1 || now.Left != 0 {
		t.Fatalf("现在重算: %+v", now)
	}
	leveled(t, "the next order", cust, 2, 30)

	// its review, stars and two words: 1 (DJ3). Deleted, it leaves the record (DJ17).
	_, err = a.SubmitReview(ctx, token2, app.ReviewInput{Rating: 4, Taste: 4, Packaging: 4, Comment: "好喝"})
	noErr(t, err)
	noErr(t, a.LevelRecalc(ctx, cust, time.Now()))
	if u = leveled(t, "stars and two words", cust, 2, 31); u.Score.Reviews != 0 {
		t.Fatalf("a review of two words is not one of the reviews a level asks for: %s", toJSON(t, u.Score))
	}
	_, err = a.RemoveReview(ctx, token2, cust)
	noErr(t, err)
	if u = leveled(t, "the review deleted, before the run", cust, 2, 31); !u.Waiting {
		t.Fatal("deleting a review puts its writer with those to work out")
	}
	noErr(t, a.LevelRecalc(ctx, cust, time.Now()))
	u = leveled(t, "the review deleted", cust, 2, 30)
	if !slices.ContainsFunc(u.Records, func(r app.LevelRecord) bool { return r.Kind == levels.KReview && r.Void == "gone" && r.N == 2 }) {
		t.Fatalf("the review deleted: %s", toJSON(t, u.Records))
	}
}

// DJ22: an order at the customer's own store is worth nothing, and so is
// its review; an order a member of staff placed for the customer counts,
// unless the platform says it does not.
func TestLevelOwnStoreAndStaffOrders(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	own, other := newStore(t, true), newStore(t, true)
	cust, phone := customer(t)
	// the number of the store's owner is the customer's
	_, err := a.DB.Exec(ctx, `UPDATE users SET phone = $2 WHERE username = $1`, own.ownerName, phone)
	noErr(t, err)
	_, token := levelOrder(t, own, phone, app.QuoteLineInput{ItemID: own.tea, Qty: 5})
	_, err = a.SubmitReview(ctx, token, app.ReviewInput{Rating: 5, Taste: 5, Packaging: 5, Comment: strings.Repeat("好", 120)})
	noErr(t, err)
	levelRunAt(t, levelClock(0), cust)
	u := leveled(t, "an order at their own store", cust, 1, 0)
	if levelLine(t, u, levels.KOrder).Void != "own_store" || levelLine(t, u, levels.KReview).Void != "own_store" || len(u.Records) != 2 ||
		u.Score.Orders != 0 {
		t.Fatalf("an order at their own store: %s", toJSON(t, u))
	}
	// at somebody else's store: one tea, 82.45, 8 + 2, and it is their first: 30
	o, _ := levelOrder(t, other, phone, app.QuoteLineInput{ItemID: other.tea, Qty: 1})
	levelRunAt(t, levelClock(1), cust)
	leveled(t, "an order at another store", cust, 1, 30)

	// the same order as one the store's staff placed for them (代客单): it counts (Q9) …
	// (an order's type never changes in the store's hands, so nothing tells of it here)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET order_type = 'staff' WHERE id = $1`, o.ID)
	noErr(t, err)
	levelTouch(t, cust)
	levelRunAt(t, levelClock(2), cust)
	if u = leveled(t, "an order placed for them", cust, 1, 30); !levelLine(t, u, levels.KOrder).Flag {
		t.Fatalf("an order placed for them: %s", toJSON(t, u.Records))
	}
	// … until the platform switches that off: the rules saved move nobody, the next run does.
	// "The first order" is still theirs: 20.
	levelRules(t, func(r *levels.Rules) { r.Staff = false })
	// Until then the platform's page has what the last run kept, and the record by the new rules.
	u, err = a.LevelUserOf(ctx, cust)
	noErr(t, err)
	if !u.Waiting || u.Growth != 30 || u.Score.Growth != 20 {
		t.Fatalf("the rules saved: %s", toJSON(t, u))
	}
	levelRunAt(t, levelClock(3), cust)
	u = leveled(t, "orders placed for them switched off", cust, 1, 20)
	if l := levelLine(t, u, levels.KOrder); l.Why != levels.WhyStaff || l.Pts != 0 || u.Score.Orders != 0 {
		t.Fatalf("orders placed for them switched off: %s", toJSON(t, u))
	}
}

// DJ10, DJ11: the one who started a group order two others ordered in, and
// the others. The order is HD-S1 of docs/USER_GROUP_DESIGN.md:
// 439.00, paid by Ann.
func TestLevelGroupOrder(t *testing.T) {
	g := newGShop(t, 4900, nil)
	rice, noodles, tea := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000), g.goods(t, "奶茶", 9000)
	g.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	cart := g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(noodles))
	g.add(t, g.cat, cart, one(tea))
	o := g.order(t, cart)
	if o.Totals.Total != 43900 {
		t.Fatalf("HD-S1 comes to %d", o.Totals.Total)
	}
	// ordered and not delivered yet: nothing for anyone
	levelRunAt(t, levelClock(0), g.ann, g.bob, g.cat)
	leveled(t, "ordered, not delivered", g.ann, 1, 0)
	o = deliver(t, g.store, o)
	checked(t, "delivered", o.ID)
	leveled(t, "delivered, before the run", g.ann, 1, 0)

	// Ann paid 439.00: ⌊43.9⌋ + 2 = 45, her first order 20, and 15 for the group order she started
	// that two others ordered in: 80, Lv2. Bob and Cat: 3 each for ordering in it; the order's
	// points of spending are the payer's.
	levelRunAt(t, levelClock(1), g.ann, g.bob, g.cat)
	u := leveled(t, "the one who started it", g.ann, 2, 80)
	if u.Score.Classes[levels.Spend] != 65 || u.Score.Classes[levels.Group] != 15 || levelLine(t, u, levels.KGroupHost).N != 2 {
		t.Fatalf("the one who started it: %s", toJSON(t, u))
	}
	for _, who := range []int64{g.bob, g.cat} {
		u = leveled(t, "one who ordered in it", who, 1, 3)
		if u.Score.Classes[levels.Group] != 3 || u.Score.Orders != 0 || len(u.Records) != 1 {
			t.Fatalf("one who ordered in it: %s", toJSON(t, u))
		}
	}
	// HD-S6: Cat's tea goes back, 90.00. Ann paid 349.00 in the end: 34 + 2 + 20 + 15 = 71
	refundOf(t, g.store, o, "customer", 9000, nil, itemByName(o, "奶茶"))
	levelRunAt(t, levelClock(2), g.ann, g.bob, g.cat)
	leveled(t, "the tea back", g.ann, 2, 71)
}

// DJ12–DJ15, DJ17–DJ19: posts in the plaza, the people who liked them,
// comments on other people's posts; a post the platform took down and one
// its writer deleted.
func TestLevelPlaza(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Limited.Posts = 0, 0, 20, 20
	})
	p := newPlace(t)
	s := newStore(t, true)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	// each had one tea at the store: 82.45, 8 + 2 and their first order 20: 30
	ann, bob := eater(t, s), eater(t, s)

	// (short words: the same longer words three times in a day, by anyone, are held)
	plain, err := customerPost(t, ann, s, "奶茶不错")
	noErr(t, err)
	var orderNo string
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE customer_id = $1`, ann).Scan(&orderNo))
	show, err := a.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "晒这一单", Topic: "show", OrderNo: orderNo, Items: []int64{s.tea}}, uniq("k"))
	noErr(t, err)
	if plain.Status != "published" || show.Status != "published" {
		t.Fatalf("the posts are out: %s %s", plain.Status, show.Status)
	}
	// Bob's comment on Ann's post is his; Ann's answer under her own post is nothing
	_, err = a.AddComment(ctx, bob, plain.ID, app.CommentIn{Body: "看着不错"})
	noErr(t, err)
	_, err = a.AddComment(ctx, ann, plain.ID, app.CommentIn{Body: "谢谢"})
	noErr(t, err)
	// five people who ordered before like the post with the order, and one who signed up
	// today and never ordered: five count; and Ann herself, who does not
	likers := []int64{bob, eater(t, s), eater(t, s), eater(t, s), eater(t, s)}
	fresh, _ := customer(t)
	_, err = a.JoinCommunity(ctx, fresh, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	for _, who := range append(likers, fresh, ann) {
		_, err = a.LikePost(ctx, who, show.ID, true)
		noErr(t, err)
	}

	// the likes of a day count once the day is over: the run after the next.
	// Ann: 30, a post 2, a post with her order 2 + 3, five likes 1: 38. Bob: 30 and a comment 1: 31.
	levelRunAt(t, levelClock(1), ann, bob)
	u := leveled(t, "posts and likes", ann, 1, 38)
	if u.Score.Classes[levels.Plaza] != 8 || levelLine(t, u, levels.KLikes).N != 5 || levelLine(t, u, levels.KLikes).Pts != 1 ||
		slices.ContainsFunc(u.Records, func(r app.LevelRecord) bool { return r.Kind == levels.KComment }) {
		t.Fatalf("posts and likes: %s", toJSON(t, u))
	}
	if u = leveled(t, "a comment", bob, 1, 31); u.Score.Classes[levels.Plaza] != 1 {
		t.Fatalf("a comment: %s", toJSON(t, u))
	}

	// the platform takes the plain post down: its 2 are gone, 10 more for the post taken down and 50
	// for being dealt with (DJ18, DJ19). 30 + 5 + 1 − 60 is under 0: 0 (DJ21).
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "post", ID: plain.ID, Reason: "spam"}))
	noErr(t, a.DecideCase(ctx, adminActor(t), openCaseOf(t, "post", plain.ID), app.DecideIn{Decision: "remove", Rule: 3}))
	levelRunAt(t, levelClock(2), ann, bob)
	u = leveled(t, "a post taken down", ann, 1, 0)
	if u.Score.Classes[levels.Plaza] != 6 || u.Score.Classes[levels.Spend] != 30 || u.Score.Minus != 60 ||
		levelLine(t, u, levels.KRemoved).Pts != -10 || levelLine(t, u, levels.KStrike).Pts != -50 {
		t.Fatalf("a post taken down: %s", toJSON(t, u))
	}
	// Bob's comment under it is still his
	leveled(t, "a comment under a post taken down", bob, 1, 31)

	// Ann deletes the other post: its 5 and its likes' 1 are gone, nothing more (DJ17)
	noErr(t, a.DeleteMyPost(ctx, ann, show.ID))
	levelRunAt(t, levelClock(3), ann)
	u = leveled(t, "a post deleted", ann, 1, 0)
	if u.Score.Classes[levels.Plaza] != 0 || u.Score.Minus != 60 || levelLine(t, u, levels.KLikes).Void != "gone" {
		t.Fatalf("a post deleted: %s", toJSON(t, u))
	}
}

// levelPlus is the platform adding to or taking from a customer's 成长值:
// it counts at once.
func levelPlus(t *testing.T, id int64, points int) *app.LevelUser {
	t.Helper()
	u, err := testApp.AdjustLevel(context.Background(), adminActor(t), id, app.LevelAdjustIn{Points: points, Note: "测试"})
	noErr(t, err)
	return u
}

// DJ31: nobody goes down but at the month's review, a level at a time, told
// a month before; not within the days after going up; not when frozen.
func TestLevelMonthlyReview(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	// three reviews a month apart, none of them 28 days after the one before
	// and before them a day's run that is not a 1st's (on the last day of a
	// month the next run is one)
	day := levelClock(0)
	if day.In(levels.Manila).Day() == 1 {
		day = levelClock(1)
	}
	first := levelMonth(0, 0)
	for m := first.In(levels.Manila).Month(); m == time.January || m == time.February || first.Before(day); m = first.In(levels.Manila).Month() {
		first = first.AddDate(0, 1, 0)
	}
	month := func(n int) time.Time { return first.AddDate(0, n, 0) }
	run := func(n int) time.Time { return levels.Default().LastRun(month(n)) }

	// 250 is Lv3 (200) at once; 220 taken away again leaves 30, which reaches Lv1: still Lv3
	fall := func() int64 {
		id, _ := customer(t)
		if u := levelPlus(t, id, 250); u.Level != 3 || u.HoldUntil == nil || u.HoldUntil.Before(time.Now().AddDate(0, 0, 59)) {
			t.Fatalf("250 by the platform: %s", toJSON(t, u))
		}
		if u := levelPlus(t, id, -220); u.Level != 3 || u.Reach != 1 || u.Score.Growth != 30 || u.WarnAt != nil {
			t.Fatalf("220 taken away: %s", toJSON(t, u))
		}
		return id
	}
	hold := func(id int64, until time.Time) {
		_, err := a.DB.Exec(ctx, `UPDATE customer_levels SET hold_until = $2 WHERE customer_id = $1`, id, until)
		noErr(t, err)
	}
	// long: went up long ago. fresh: went up of late, held until a day after the second review.
	// frozen: went up long ago, frozen for good.
	long, fresh, frozen := fall(), fall(), fall()
	hold(long, time.Now())
	hold(fresh, run(1).AddDate(0, 0, 1))
	hold(frozen, time.Now())
	_, err := a.FreezeLevel(ctx, adminActor(t), frozen, app.LevelFreezeIn{Days: -1, Reason: "测试"})
	noErr(t, err)

	// a day's run that is not the 1st's reviews nobody
	levelRunAt(t, day, long, fresh, frozen)
	if u := leveled(t, "a day's run", long, 3, 30); u.WarnAt != nil {
		t.Fatalf("a day's run told them: %s", toJSON(t, u))
	}

	// the first review. long: told, not down (nobody told them before). fresh: nothing, the next
	// review is still within their hold. frozen: nothing, ever.
	res := levelRunAt(t, month(0), long, fresh, frozen)
	if res.Warned < 1 {
		t.Fatalf("the first review: %+v", res)
	}
	if u := leveled(t, "the first review, long", long, 3, 30); u.WarnAt == nil || !u.WarnAt.Equal(run(0)) {
		t.Fatalf("the first review, long: %s", toJSON(t, u))
	}
	if u := leveled(t, "the first review, fresh", fresh, 3, 30); u.WarnAt != nil {
		t.Fatalf("the first review, fresh: %s", toJSON(t, u))
	}
	// the same review again does nothing
	if res, err := a.LevelDailyAt(ctx, month(0)); err != nil || res.People != 0 || res.Warned != 0 {
		t.Fatalf("the review a second time: %+v %v", res, err)
	}

	// the second, a month on. long: down one level, to Lv2, and 30 does not reach Lv2 (50): told
	// again. fresh: still held, but the next review is past it: told.
	res = levelRunAt(t, month(1), long, fresh, frozen)
	if res.Downs < 1 || res.Warned < 2 {
		t.Fatalf("the second review: %+v", res)
	}
	u := leveled(t, "the second review, long", long, 2, 30)
	if u.WarnAt == nil || !u.WarnAt.Equal(run(1)) || u.Changes[0].From != 3 || u.Changes[0].To != 2 || u.Changes[0].Reason != "review" {
		t.Fatalf("the second review, long: %s", toJSON(t, u))
	}
	if u = leveled(t, "the second review, fresh", fresh, 3, 30); u.WarnAt == nil || !u.WarnAt.Equal(run(1)) {
		t.Fatalf("the second review, fresh: %s", toJSON(t, u))
	}

	// the third. long: Lv1, nothing more to tell. fresh: down one level. frozen: Lv3 as ever.
	levelRunAt(t, month(2), long, fresh, frozen)
	if u = leveled(t, "the third review, long", long, 1, 30); u.WarnAt != nil || len(u.Changes) != 3 {
		t.Fatalf("the third review, long: %s", toJSON(t, u))
	}
	leveled(t, "the third review, fresh", fresh, 2, 30)
	if u = leveled(t, "the third review, frozen", frozen, 3, 30); u.WarnAt != nil || !u.Forever || len(u.Changes) != 1 {
		t.Fatalf("the third review, frozen: %s", toJSON(t, u))
	}
}

// DJ32: rules saved move nobody; at the next run those who reach more go
// up and those who reach less are told, and go down no sooner than a
// review 30 days on. DJ40: switched off, nothing is worked out.
func TestLevelRulesChange(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	high, _ := customer(t)
	low, _ := customer(t)
	levelPlus(t, high, 250) // Lv3 (200)
	levelPlus(t, low, 40)   // Lv1 (Lv2 is 50)
	_, err := a.DB.Exec(ctx, `UPDATE customer_levels SET hold_until = now() WHERE customer_id = $1`, high)
	noErr(t, err)

	// rules that are not rules are not saved
	bad := levels.Default()
	bad.Levels[2].Min = 10
	_, err = a.SaveLevelRules(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")
	_, err = a.TryLevels(ctx, bad)
	wantCode(t, err, "VALIDATION")

	// Lv2 from 40 and Lv3 from 300
	before, err := a.LevelRulesOf(ctx)
	noErr(t, err)
	v := levelRules(t, func(r *levels.Rules) { r.Levels[1].Min, r.Levels[2].Min = 40, 300 })
	if v.Version != before.Version+1 || v.Rules.Levels[2].Min != 300 || v.Defaults.Levels[2].Min != 200 || len(v.Log) == 0 ||
		v.Log[0].Version != v.Version {
		t.Fatalf("the rules saved: %s", toJSON(t, v))
	}
	var paths []string
	for _, c := range v.Log[0].Changes {
		paths = append(paths, c.Path)
	}
	if !slices.Contains(paths, "levels.2.min") || !slices.Contains(paths, "levels.3.min") {
		t.Fatalf("what changed: %s", toJSON(t, v.Log[0]))
	}
	// nobody moved
	if u := leveled(t, "the rules saved, high", high, 3, 250); !u.Waiting || u.WarnAt != nil {
		t.Fatalf("the rules saved, high: %s", toJSON(t, u))
	}
	leveled(t, "the rules saved, low", low, 1, 40)

	// the next run: low reaches Lv2 and is there; high reaches Lv2 only and is told
	clock := levelClock(0)
	if res := levelRunAt(t, clock, high, low); res.People < 2 || res.Ups < 1 {
		t.Fatalf("the run after the rules: %+v", res)
	}
	leveled(t, "the run after the rules, low", low, 2, 40)
	u := leveled(t, "the run after the rules, high", high, 3, 250)
	if u.Reach != 2 || u.WarnAt == nil || !u.WarnAt.Equal(levels.Default().LastRun(clock)) {
		t.Fatalf("the run after the rules, high: %s", toJSON(t, u))
	}
	// a review less than 30 days after they were told leaves them; one after takes a level
	if soon := levelMonth(0, 0); soon.Before(clock.AddDate(0, 0, 30)) {
		levelRunAt(t, soon, high)
		leveled(t, "a review too soon", high, 3, 250)
	}
	levelRunAt(t, levelMonth(33, 0), high)
	if u = leveled(t, "a review 30 days on", high, 2, 250); u.WarnAt != nil || u.Changes[0].Reason != "review" {
		t.Fatalf("a review 30 days on: %s", toJSON(t, u))
	}

	// "试算" writes nothing: spending switched off, all the points of spending are gone
	try := levels.Default()
	try.Acts[levels.AOrder], try.Acts[levels.AFirst] = levels.Act{Pts: 2}, levels.Act{Pts: 20}
	out, err := a.TryLevels(ctx, try)
	noErr(t, err)
	sum := 0
	for _, n := range out.Now {
		sum += n
	}
	if out.ClassesAfter[levels.Spend] != 0 || len(out.Now) != 9 || len(out.After) != 9 || sum != out.Total || out.Customers == 0 {
		t.Fatalf("试算: %s", toJSON(t, out))
	}
	// "变化最大的" are people something moves for
	for _, p := range out.People {
		if p.Growth == p.GrowthAfter && p.Level == p.LevelAfter {
			t.Fatalf("试算 lists someone nothing moves for: %s", toJSON(t, out))
		}
	}
	if len(out.People) == 0 {
		t.Fatalf("试算 lists nobody: %s", toJSON(t, out))
	}
	if after, err := a.LevelRulesOf(ctx); err != nil || after.Version != v.Version {
		t.Fatalf("试算 saved something: %v", err)
	}

	// switched off: the day's run works nothing out, "现在重算" says so
	levelRules(t, func(r *levels.Rules) { r.Mode = "off" })
	if res := levelRunAt(t, levelClock(1), high, low); res.People != 0 {
		t.Fatalf("switched off, the run worked out %d", res.People)
	}
	if u = leveled(t, "switched off", low, 2, 40); !u.Waiting {
		t.Fatal("switched off: they wait")
	}
	_, err = a.LevelRunNow(ctx, admin)
	wantCode(t, err, "INVALID_STATE")
}

// §11.4, §12.6, §12.7, DJ30, DJ33: what the platform does to one customer
// counts at once: plus and minus, freezing, "没问题" and "确认刷分" for the
// ones the system marked, yes and no to the top level.
func TestLevelPlatformActs(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	has := func(list []app.LevelUserRow, id int64) bool {
		return slices.ContainsFunc(list, func(r app.LevelUserRow) bool { return r.CustomerID == id })
	}
	users := func(q, filter string) []app.LevelUserRow {
		t.Helper()
		list, err := a.LevelUsers(ctx, q, filter)
		noErr(t, err)
		return list
	}

	// plus and minus say why
	cust, phone := customer(t)
	_, err := a.AdjustLevel(ctx, admin, cust, app.LevelAdjustIn{Points: 0, Note: "x"})
	wantCode(t, err, "VALIDATION")
	_, err = a.AdjustLevel(ctx, admin, cust, app.LevelAdjustIn{Points: 10})
	wantCode(t, err, "VALIDATION")
	_, err = a.AdjustLevel(ctx, admin, 999999999, app.LevelAdjustIn{Points: 10, Note: "x"})
	wantCode(t, err, "NOT_FOUND")
	if u := levelPlus(t, cust, 60); u.Level != 2 || u.Score.Adjust != 60 || u.Changes[0].By == "" || u.Records[0].Note != "测试" {
		t.Fatalf("60 by the platform: %s", toJSON(t, u))
	}
	// frozen for 7 days: the 成长值 is still worked out, the level does not go up
	_, err = a.FreezeLevel(ctx, admin, cust, app.LevelFreezeIn{Days: 7})
	wantCode(t, err, "VALIDATION")
	_, err = a.FreezeLevel(ctx, admin, cust, app.LevelFreezeIn{Days: 5000, Reason: "x"})
	wantCode(t, err, "VALIDATION")
	u, err := a.FreezeLevel(ctx, admin, cust, app.LevelFreezeIn{Days: 7, Reason: "查一下"})
	noErr(t, err)
	if u.FrozenUntil == nil || u.Forever || u.FrozenNote != "查一下" || !has(users("", "frozen"), cust) {
		t.Fatalf("frozen: %s", toJSON(t, u))
	}
	if u = levelPlus(t, cust, 200); u.Level != 2 || u.Reach != 3 || u.Score.Growth != 260 {
		t.Fatalf("200 more while frozen: %s", toJSON(t, u))
	}
	if list := users(phone, "all"); len(list) != 1 || list[0].Level != 2 || list[0].Growth != 260 || list[0].FrozenUntil == nil {
		t.Fatalf("found by their number: %s", toJSON(t, list))
	}
	// the 7 days over, the run of the day after lets them go, with nothing else having touched them
	levelRunAt(t, levelClock(9))
	if u = leveled(t, "the freeze ended", cust, 3, 260); u.FrozenUntil != nil || has(users("", "frozen"), cust) {
		t.Fatalf("the freeze ended: %s", toJSON(t, u))
	}
	// frozen again and let go by the platform: up at once
	twice, _ := customer(t)
	levelPlus(t, twice, 60)
	_, err = a.FreezeLevel(ctx, admin, twice, app.LevelFreezeIn{Days: -1, Reason: "查一下"})
	noErr(t, err)
	if u = levelPlus(t, twice, 200); u.Level != 2 || !u.Forever {
		t.Fatalf("frozen for good: %s", toJSON(t, u))
	}
	u, err = a.FreezeLevel(ctx, admin, twice, app.LevelFreezeIn{})
	noErr(t, err)
	if u.Level != 3 || u.Forever || u.FrozenUntil != nil || u.FrozenNote != "" {
		t.Fatalf("let go: %s", toJSON(t, u))
	}

	// 可疑. Three orders on three days at a store that opened today: 29 teas are 2,001.00, the
	// service charge 100.05, the packaging 10.00: 2,111.05, which is 211 + 2 and an order's most
	// is 200. 3 × 200 + 20 = 620 with 3 orders reaches Lv4 (600, 3 orders): but 620 in a week
	// from nothing, all of it at a store 0 days old, is marked, and marked they do not go up.
	s := newStore(t, true)
	sus, susPhone := customer(t)
	var orderIDs []int64
	for day := 1; day <= 3; day++ {
		o, _ := levelOrder(t, s, susPhone, app.QuoteLineInput{ItemID: s.tea, Qty: 29})
		if o.Totals.Total != 211105 {
			t.Fatalf("29 teas come to %d, by hand 211105", o.Totals.Total)
		}
		_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - make_interval(days => $2) WHERE id = $1`, o.ID, day)
		noErr(t, err)
		orderIDs = append(orderIDs, o.ID)
	}
	levelRunAt(t, levelClock(0), sus)
	u = leveled(t, "marked", sus, 1, 620)
	if u.Reach != 4 || !slices.Equal(u.Suspect, []string{"gain", "store"}) || u.SuspectWhy == nil || u.SuspectWhy.Week != 620 ||
		u.SuspectWhy.StoreID != s.branchID || u.SuspectWhy.Share != 100 || !has(users("", "suspect"), sus) {
		t.Fatalf("marked: %s", toJSON(t, u))
	}
	// what the platform adds by hand is not "points that came fast"
	if u = levelPlus(t, twice, 600); len(u.Suspect) != 0 || u.Score.Growth != 860 {
		t.Fatalf("600 by the platform: %s", toJSON(t, u))
	}
	// "确认刷分": two of the orders are taken out for good. What is left, 200 + 20, is Lv3 … they
	// were Lv1, so there they go at once, the mark gone; frozen 30 days, they stay Lv1.
	u, err = a.LevelUserOf(ctx, sus)
	noErr(t, err)
	var lines []int64
	for _, r := range u.Records {
		if r.Kind == levels.KOrder && r.Ref != "order:"+itoa(orderIDs[0]) {
			lines = append(lines, r.ID)
		}
	}
	_, err = a.ConfirmLevelSpam(ctx, admin, sus, app.LevelSpamIn{Facts: lines})
	wantCode(t, err, "VALIDATION")
	_, err = a.ConfirmLevelSpam(ctx, admin, sus, app.LevelSpamIn{Facts: []int64{lines[0], 999999999}, Reason: "x"})
	wantCode(t, err, "VALIDATION")
	u, err = a.ConfirmLevelSpam(ctx, admin, sus, app.LevelSpamIn{Facts: lines, Reason: "和店铺串通", Shown: "订单异常", Freeze: 30})
	noErr(t, err)
	if u.Level != 1 || u.Score.Growth != 220 || u.Score.Orders != 1 || len(u.Suspect) != 0 || u.FrozenUntil == nil || has(users("", "suspect"), sus) {
		t.Fatalf("确认刷分: %s", toJSON(t, u))
	}
	if n := slices.IndexFunc(u.Records, func(r app.LevelRecord) bool {
		return r.Struck && r.Note == "和店铺串通" && r.Shown == "订单异常" && r.Pts == 0
	}); n < 0 {
		t.Fatalf("the lines taken out: %s", toJSON(t, u.Records))
	}
	_, err = a.ConfirmLevelSpam(ctx, admin, sus, app.LevelSpamIn{Facts: lines, Reason: "x"})
	wantCode(t, err, "VALIDATION")
	// they stay out when the orders are read again
	levelTouch(t, sus)
	levelRunAt(t, levelClock(1), sus)
	leveled(t, "the lines taken out stay out", sus, 1, 220)

	// 确认刷分 for one above what is left: down at once, however many levels, held or not
	gamer, gamerPhone := customer(t)
	for day := 1; day <= 3; day++ {
		o, _ := levelOrder(t, s, gamerPhone, app.QuoteLineInput{ItemID: s.tea, Qty: 29})
		_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - make_interval(days => $2) WHERE id = $1`, o.ID, day)
		noErr(t, err)
	}
	levelRunAt(t, levelClock(0), gamer)
	leveled(t, "marked", gamer, 1, 620)
	// "没问题": they go up at once, to Lv4, and are not marked again at the next runs
	_, err = a.ClearLevelSuspect(ctx, admin, cust)
	wantCode(t, err, "INVALID_STATE")
	u, err = a.ClearLevelSuspect(ctx, admin, gamer)
	noErr(t, err)
	if u.Level != 4 || len(u.Suspect) != 0 || u.SuspectOKAt == nil {
		t.Fatalf("没问题: %s", toJSON(t, u))
	}
	levelTouch(t, gamer)
	levelRunAt(t, levelClock(1), gamer)
	if u = leveled(t, "not marked again", gamer, 4, 620); len(u.Suspect) != 0 {
		t.Fatalf("not marked again: %s", toJSON(t, u))
	}
	// and then the platform finds all three orders gamed after all: only the first order's 20 is
	// left. Lv4 to Lv1 at once: no review, not a level at a time, not held for 60 days.
	lines = nil
	for _, r := range u.Records {
		if r.Kind == levels.KOrder {
			lines = append(lines, r.ID)
		}
	}
	u, err = a.ConfirmLevelSpam(ctx, admin, gamer, app.LevelSpamIn{Facts: lines, Reason: "和店铺串通"})
	noErr(t, err)
	if u.Level != 1 || u.Score.Growth != 20 || u.Changes[0].Reason != "spam" || u.Changes[0].From != 4 || u.Changes[0].To != 1 || u.FrozenUntil != nil {
		t.Fatalf("确认刷分 from Lv4: %s", toJSON(t, u))
	}

	// a level the platform confirms (Lv9 by default; here Lv3): reached, it waits
	levelRules(t, func(r *levels.Rules) { r.Levels[2].Confirm = true })
	yes, _ := customer(t)
	no, _ := customer(t)
	for _, id := range []int64{yes, no} {
		if u = levelPlus(t, id, 250); u.Level != 2 || u.Reach != 3 || !u.TopWait || !has(users("", "top"), id) {
			t.Fatalf("reached a level the platform confirms: %s", toJSON(t, u))
		}
	}
	u, err = a.ConfirmLevelTop(ctx, admin, yes, true)
	noErr(t, err)
	if u.Level != 3 || u.TopWait || u.TopOKAt == nil || u.Changes[0].Reason != "top" || has(users("", "top"), yes) {
		t.Fatalf("confirmed: %s", toJSON(t, u))
	}
	_, err = a.ConfirmLevelTop(ctx, admin, yes, false)
	wantCode(t, err, "INVALID_STATE")
	u, err = a.ConfirmLevelTop(ctx, admin, no, false)
	noErr(t, err)
	if u.Level != 2 || u.TopWait || has(users("", "top"), no) {
		t.Fatalf("turned down: %s", toJSON(t, u))
	}
	// turned down, they are not asked about again at the next runs
	if u = levelPlus(t, no, 10); u.Level != 2 || u.TopWait {
		t.Fatalf("turned down, and 10 more: %s", toJSON(t, u))
	}
}

// DJ28: what was done more than 12 months ago no longer counts, and the
// day's run finds those it left without anything having touched them.
func TestLevelWindow(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s := newStore(t, true)
	cust, phone := customer(t)
	// the run of 5 or 6 days from now, not a Monday's; the order was completed 366 days before it
	in := 6
	now := time.Now().In(levels.Manila)
	if now.AddDate(0, 0, in).Weekday() == time.Monday {
		in = 5
	}
	later := time.Date(now.Year(), now.Month(), now.Day()+in, levels.Default().Hour, 10, 0, 0, levels.Manila)
	o, _ := levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 5})
	_, err := a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - make_interval(days => $2) WHERE id = $1`, o.ID, 366-in)
	noErr(t, err)
	// 372.25: 37 + 2 and their first order 20
	levelRunAt(t, levelClock(0), cust)
	leveled(t, "an order of almost a year ago", cust, 2, 59)
	// 366 days after it: out of the 12 months. Nobody goes down at a day's run.
	levelRunAt(t, later)
	u := leveled(t, "an order of more than a year ago", cust, 2, 0)
	if l := levelLine(t, u, levels.KOrder); l.Why != levels.WhyOut || u.Reach != 1 || u.Score.Orders != 0 {
		t.Fatalf("an order of more than a year ago: %s", toJSON(t, u))
	}
}

// A meetup's own post (docs/MEETUP_DESIGN.md: one post a meetup, also in the
// plaza's feed) is the meetup, not a post of its host's: it earns nothing
// as "发动态". The points of meetups are their own class's (DJ7), once
// signing in is there.
func TestLevelMeetupPost(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	var plaza, status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT plaza, status FROM posts WHERE id = $1 AND meetup_id = $2`, m.PostID, m.ID).Scan(&plaza, &status))
	if plaza != "in" || status != "published" {
		t.Fatalf("the meetup's post is out in the plaza: %s %s", plaza, status)
	}
	// a post of their own beside it: 2
	_, err = customerPost(t, host, c.s, "周六见")
	noErr(t, err)
	levelRunAt(t, levelClock(0), host)
	u := leveled(t, "a meetup and a post", host, 1, 2)
	if len(u.Records) != 1 || u.Records[0].Kind != levels.KPost || u.Score.Classes[levels.Plaza] != 2 {
		t.Fatalf("the record has the post alone: %s", toJSON(t, u))
	}
}

// §9, DJ36, DJ38, DJ41 (brian 2026-12-24: 顾客端只写大概): while the switch
// is "只算不显示" customers are given and told nothing. Switched on, a
// customer reads their level, their points all together, how far the next
// level is and whether the level is safe; never what a thing is worth, the
// five classes or the lines of their record. They are told when they go
// up, when a review to come would take the level (with the day), when it
// did, and what the platform did to them by hand.
func TestLevelCustomerSide(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := newStore(t, true)
	early, earlyPhone := customer(t)

	// 只算不显示: worked out, and nothing for the customer
	levelRules(t, func(*levels.Rules) {})
	levelOrder(t, s, earlyPhone, app.QuoteLineInput{ItemID: s.tea, Qty: 5})
	levelRunAt(t, levelClock(0), early)
	leveled(t, "not shown yet", early, 2, 59)
	v, err := a.MyLevelOf(ctx, early, false)
	noErr(t, err)
	ladder, err := a.LevelLadderOf(ctx, early)
	noErr(t, err)
	if v.On || v.Level != 0 || v.Growth != 0 || ladder.On || len(ladder.Steps) != 0 || msgs(t, early, "level.up") != 0 {
		t.Fatalf("not shown yet: %s %s", toJSON(t, v), toJSON(t, ladder))
	}
	if p, err := a.CustomerProfile(ctx, early); err != nil || p.Lv != 0 || p.Growth != 0 || p.LvCheer != 0 {
		t.Fatalf("not shown yet, the profile: %v %s", err, toJSON(t, p))
	}

	// 打开. Who went up before is Lv2 with no message about it, and is shown the card once
	levelRules(t, func(r *levels.Rules) { r.Mode = "on" })
	clock := levelClock(1)
	levelRunAt(t, clock, early)
	v, err = a.MyLevelAt(ctx, early, true, clock)
	noErr(t, err)
	if !v.On || v.Level != 2 || v.Growth != 59 || v.Cheer != 2 || !v.Shown || msgs(t, early, "level.up") != 0 {
		t.Fatalf("switched on, the early one: %s", toJSON(t, v))
	}

	// a new customer: five teas, 372.25 by hand (TestLevelDailyRun): 39 + 20 = 59
	cust, phone := customer(t)
	levelOrder(t, s, phone, app.QuoteLineInput{ItemID: s.tea, Qty: 5})
	v, err = a.MyLevelAt(ctx, cust, false, clock)
	noErr(t, err)
	if !v.On || v.Level != 1 || v.Levels != 9 || v.Growth != 0 || v.UpdatedAt != nil || v.Cheer != 0 ||
		v.Next == nil || v.Next.Level != 2 || v.Next.Min != 50 || v.Next.Gap != 50 || v.Next.Orders != 0 {
		t.Fatalf("before the day's run: %s", toJSON(t, v))
	}
	clock = levelClock(2)
	levelRunAt(t, clock, cust)
	u := leveled(t, "the day's run", cust, 2, 59)
	v, err = a.MyLevelAt(ctx, cust, false, clock)
	noErr(t, err)
	// Lv3 asks for 200: 141 to go; the level is safe at the review to come
	if v.Level != 2 || v.Growth != 59 || v.Cheer != 2 || v.UpdatedAt == nil || v.Next.Level != 3 || v.Next.Gap != 141 || v.Next.Confirm ||
		v.Keep == nil || !v.Keep.Safe || v.Keep.DownAt != nil || v.Expiring != 0 || v.Frozen || v.TopWait {
		t.Fatalf("after the day's run: %s", toJSON(t, v))
	}
	if msgs(t, cust, "level.up") != 1 {
		t.Fatalf("told once that they went up: %d", msgs(t, cust, "level.up"))
	}
	// their one order counts toward the levels that ask for orders; what makes them grow is named
	// by its kind and no more
	if v.Orders != 1 || v.Reviews != 0 || !slices.Equal(v.Ways, []string{levels.Spend, levels.Review, levels.Meetup, levels.Group, levels.Plaza}) {
		t.Fatalf("their orders and the ways to grow: %s", toJSON(t, v))
	}
	// the "我的" page has the level with the profile
	p, err := a.CustomerProfile(ctx, cust)
	noErr(t, err)
	if p.Lv != 2 || p.Growth != 59 || p.LvCheer != 2 || p.LvColor != levels.Default().Levels[1].Color {
		t.Fatalf("the profile: %s", toJSON(t, p))
	}
	// DJ41: nothing of how the points came about
	raw := toJSON(t, v)
	for _, k := range []string{"classes", "records", "scores", "pts", "day_caps", "acts", `"per"`, "minus", "over"} {
		if strings.Contains(raw, k) {
			t.Fatalf("the customer's page says %q: %s", k, raw)
		}
	}
	// the card that cheers the level is shown once
	noErr(t, a.LevelCheered(ctx, cust))
	if v, err = a.MyLevelAt(ctx, cust, true, clock); err != nil || v.Cheer != 0 {
		t.Fatalf("cheered: %v %s", err, toJSON(t, v))
	}
	// the ladder: thresholds and perks, Lv9 the platform's to confirm
	ladder, err = a.LevelLadderOf(ctx, early)
	noErr(t, err)
	if !ladder.On || len(ladder.Steps) != 9 || ladder.Steps[1].Min != 50 || ladder.Steps[3].Orders != 3 || !ladder.Steps[8].Confirm ||
		!ladder.Steps[5].Perks.Frame || ladder.MaxDown != 1 || ladder.HoldDays != 60 {
		t.Fatalf("the ladder: %s", toJSON(t, ladder))
	}
	// DJ38: the badge is theirs to hide
	noErr(t, a.SetLevelShown(ctx, cust, false))
	if v, err = a.MyLevelAt(ctx, cust, true, clock); err != nil || v.Shown || v.Level != 2 {
		t.Fatalf("hidden from others: %v %s", err, toJSON(t, v))
	}

	// points a year old: 30 the platform gave 365 days and an hour before the review to come.
	// 59 + 30 = 89 now, and 30 of them are gone by then
	review := levels.Default().NextReview(clock)
	_, err = a.DB.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at, n, note) VALUES ($1, 'adjust', 'adjust:old', $2, 30, '测试')`,
		cust, review.AddDate(0, 0, -levels.WindowDays).Add(-time.Hour))
	noErr(t, err)
	levelTouch(t, cust)
	clock = levelClock(3)
	if !clock.Before(review) {
		// the run fell on the review's day: the 30 are gone already; put them an hour inside the next window
		review = levels.Default().NextReview(clock)
		_, err = a.DB.Exec(ctx, `UPDATE growth_facts SET at = $2 WHERE customer_id = $1 AND ref = 'adjust:old'`, cust,
			review.AddDate(0, 0, -levels.WindowDays).Add(-time.Hour))
		noErr(t, err)
	}
	levelRunAt(t, clock, cust)
	leveled(t, "points a year old", cust, 2, 89)
	if v, err = a.MyLevelAt(ctx, cust, false, clock); err != nil || v.Growth != 89 || v.Expiring != 30 {
		t.Fatalf("30 are gone by the review: %v %s", err, toJSON(t, v))
	}
	if v, err = a.MyLevelAt(ctx, cust, true, clock); err != nil || v.Expiring != 0 {
		t.Fatalf("the brief page does not read the record: %v %s", err, toJSON(t, v))
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM growth_facts WHERE customer_id = $1 AND ref = 'adjust:old'`, cust)
	noErr(t, err)

	// the platform's own doings are told: points with words for the customer, a freeze, its end
	u, err = a.AdjustLevel(ctx, admin, cust, app.LevelAdjustIn{Points: 10, Note: "测试"})
	noErr(t, err)
	if u.Growth != 69 || msgs(t, cust, "level.adjust") != 0 {
		t.Fatalf("points without words are not told: %d %d", u.Growth, msgs(t, cust, "level.adjust"))
	}
	_, err = a.AdjustLevel(ctx, admin, cust, app.LevelAdjustIn{Points: 10, Note: "测试", Shown: "平台活动奖励"})
	noErr(t, err)
	_, err = a.FreezeLevel(ctx, admin, cust, app.LevelFreezeIn{Days: 30, Reason: "观察"})
	noErr(t, err)
	v, err = a.MyLevelOf(ctx, cust, true)
	noErr(t, err)
	if v.Growth != 79 || !v.Frozen || v.FrozenUntil == nil || v.Keep != nil || msgs(t, cust, "level.adjust") != 1 || msgs(t, cust, "level.frozen") != 1 {
		t.Fatalf("frozen: %s", toJSON(t, v))
	}
	_, err = a.FreezeLevel(ctx, admin, cust, app.LevelFreezeIn{})
	noErr(t, err)
	if v, err = a.MyLevelOf(ctx, cust, true); err != nil || v.Frozen || v.Keep == nil || msgs(t, cust, "level.unfrozen") != 1 {
		t.Fatalf("let go: %v %s", err, toJSON(t, v))
	}

	// content the platform took down: told once which, never how many points (10 by the defaults)
	_, err = a.DB.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at, title) VALUES ($1, 'removed', 'post:0', $2, '违规的一条')`, cust, time.Now())
	noErr(t, err)
	// the platform's decision against a customer alone (50): told without a name for it. 59 − 50 = 9
	_, err = a.DB.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at) VALUES ($1, 'strike', 'strike:1', $2)`, early, time.Now())
	noErr(t, err)
	levelTouch(t, early)
	levelTouch(t, cust)
	clock = levelClock(4)
	levelRunAt(t, clock, cust, early)
	leveled(t, "content taken down", cust, 2, 69)
	leveled(t, "dealt with by the platform", early, 2, 9)
	if msgs(t, early, "level.minus_strike") != 1 || msgs(t, early, "level.minus") != 0 {
		t.Fatalf("dealt with: %d %d", msgs(t, early, "level.minus_strike"), msgs(t, early, "level.minus"))
	}
	// content taken down and the decision that came with it are one message, which names the content.
	// 9 − 10 − 50 is under 0: 0 (DJ21)
	_, err = a.DB.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at, title) VALUES ($1, 'removed', 'post:0', $2, '另一条'),
		($1, 'strike', 'strike:2', $2, '')`, early, time.Now())
	noErr(t, err)
	levelTouch(t, early)
	levelTouch(t, cust)
	levelRunAt(t, levelClock(5), cust, early)
	leveled(t, "taken down and dealt with", early, 2, 0)
	if msgs(t, early, "level.minus_strike") != 1 || msgs(t, early, "level.minus") != 1 {
		t.Fatalf("taken down and dealt with: %d %d", msgs(t, early, "level.minus_strike"), msgs(t, early, "level.minus"))
	}
	var body, args string
	noErr(t, a.DB.QueryRow(ctx, `SELECT body, msg_args::text FROM customer_messages WHERE customer_id = $1 AND msg_key = 'level.minus'`, cust).Scan(&body, &args))
	if msgs(t, cust, "level.minus") != 1 || !strings.Contains(args, "违规的一条") || strings.Contains(args, "10") || strings.Contains(body, "10") {
		t.Fatalf("told once, which and not how many: %d %s %s", msgs(t, cust, "level.minus"), args, body)
	}

	// Lv2 now asks for 100: 69 reach less. Told at the next run, with the day of the review that
	// takes the level: the first one once the 60 days after going up are over
	levelRules(t, func(r *levels.Rules) { r.Mode, r.Levels[1].Min = "on", 100 })
	clock = levelClock(6)
	levelRunAt(t, clock, cust)
	u = leveled(t, "the rules ask for more", cust, 2, 69)
	if u.WarnAt == nil || u.HoldUntil == nil || msgs(t, cust, "level.warn") != 1 {
		t.Fatalf("told that the level is at risk: %s", toJSON(t, u))
	}
	hold := u.HoldUntil.In(levels.Manila)
	down := time.Date(hold.Year(), hold.Month(), 1, levels.Default().Hour, 0, 0, 0, levels.Manila)
	if down.Before(hold) {
		down = down.AddDate(0, 1, 0)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_args->>'day' FROM customer_messages WHERE customer_id = $1 AND msg_key = 'level.warn'`, cust).Scan(&args))
	v, err = a.MyLevelAt(ctx, cust, true, clock)
	noErr(t, err)
	if args != levels.Day(down) || v.Keep == nil || v.Keep.Safe || v.Keep.Gap != 31 || v.Keep.DownAt == nil || !v.Keep.DownAt.Equal(down) ||
		v.Next.Level != 3 || v.Next.Gap != 131 {
		t.Fatalf("at risk: the day is %s, by hand %s; %s", args, levels.Day(down), toJSON(t, v))
	}
	// that review: down to Lv1, and told
	levelRunAt(t, down.Add(10*time.Minute), cust)
	leveled(t, "the review", cust, 1, 69)
	v, err = a.MyLevelAt(ctx, cust, true, down.Add(time.Hour))
	noErr(t, err)
	if v.Level != 1 || v.Next.Level != 2 || v.Next.Gap != 31 || !v.Keep.Safe || msgs(t, cust, "level.down") != 1 || msgs(t, cust, "level.up") != 1 {
		t.Fatalf("after the review: %s", toJSON(t, v))
	}

	// 确认刷分 is told with the platform's words, not as a review's "down"
	levelRules(t, func(r *levels.Rules) { r.Mode = "on" })
	levelRunAt(t, down.AddDate(0, 0, 2).Add(20*time.Minute), cust)
	u = leveled(t, "Lv2 at 50 again", cust, 2, 69)
	_, err = a.ConfirmLevelSpam(ctx, admin, cust, app.LevelSpamIn{Facts: []int64{levelLine(t, u, levels.KOrder).ID, levelLine(t, u, levels.KFirst).ID},
		Reason: "自买自卖", Shown: "订单经核实不符合规则"})
	noErr(t, err)
	leveled(t, "确认刷分", cust, 1, 10)
	if msgs(t, cust, "level.spam") != 1 || msgs(t, cust, "level.down") != 1 || msgs(t, cust, "level.up") != 2 {
		t.Fatalf("确认刷分 is told once: %d %d %d", msgs(t, cust, "level.spam"), msgs(t, cust, "level.down"), msgs(t, cust, "level.up"))
	}
}

// limitOf is the number a "that is all for today" names.
func limitOf(t *testing.T, err error) int {
	t.Helper()
	wantCode(t, err, "DAILY_LIMIT")
	var ae *app.Error
	errors.As(err, &ae)
	d, _ := ae.Details.(map[string]any)
	n, _ := d["limit"].(int)
	return n
}

// DJ37, DJ38, §8.1, §10: the level beside a customer's name, for other
// customers and for stores, and nothing else of it; the customer's own
// switch; what a level gives that costs nothing, where it takes effect.
func TestLevelSeenByOthers(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	// everybody is "普通" from the start, with 1 post and 1 comment a day
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.NewDays, r.NewWrites = 0, 0, 0, 0
		r.Normal, r.Limited = app.CommunityLevel{Posts: 1, Comments: 1, Likes: 300}, app.CommunityLevel{Posts: 1, Comments: 1, Likes: 100}
	})
	// Lv3 gives 1 more post and 1 more comment a day, 5 meetups at once, a ring and support first
	levelRules(t, func(r *levels.Rules) {
		r.Mode = "on"
		r.Levels[2].Perks = levels.Perks{Frame: true, Posts: 1, Comments: 1, Meetups: 5, Support: true}
	})
	p := newPlace(t)
	s := newStore(t, true)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")

	// Ann: five teas, 372.25 by hand (TestLevelDailyRun): 39 + 20 = 59, Lv2; the platform adds
	// 141: 200, Lv3 at once. Bob had one tea and nothing was worked out for him: Lv1.
	ann, annPhone := customer(t)
	o, token := levelOrder(t, s, annPhone, app.QuoteLineInput{ItemID: s.tea, Qty: 5})
	levelRunAt(t, levelClock(0), ann)
	leveled(t, "the day's run", ann, 2, 59)
	levelPlus(t, ann, 141)
	leveled(t, "the platform added", ann, 3, 200)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	bob := eater(t, s)

	look, err := a.LevelLookOf(ctx)
	noErr(t, err)
	if !look.On || len(look.Colors) != 9 || look.Colors[2] != "#2a8584" || !slices.Equal(look.Frames, []int{3, 6, 7, 8, 9}) {
		t.Fatalf("how the levels look: %s", toJSON(t, look))
	}

	// what others see: her posts and comments, her card and page, her review; the store sees
	// it on her order, in its conversation with her and on the member with her number
	post, err := customerPost(t, ann, s, "奶茶不错")
	noErr(t, err)
	bobPost, err := customerPost(t, bob, s, "真好喝")
	noErr(t, err)
	_, err = a.AddComment(ctx, ann, bobPost.ID, app.CommentIn{Body: "同感"})
	noErr(t, err)
	_, err = a.SubmitReview(ctx, token, app.ReviewInput{Rating: 5, Taste: 5, Packaging: 5, Comment: "好喝"})
	noErr(t, err)
	me, err := a.CommunityOf(ctx, ann)
	noErr(t, err)
	m, err := a.NewMember(ctx, s.branchID, 0, 0)
	noErr(t, err)
	_, err = a.SaveMember(ctx, s.branchID, 0, 0, app.MemberInput{No: m.No, Phone: annPhone, Source: "wechat", Contact: "ann"})
	noErr(t, err)
	seen := func(step string, want, bobs int) {
		t.Helper()
		viewer := app.PostViewer{CustomerID: bob}
		d, err := a.PostDetail(ctx, viewer, post.ID)
		noErr(t, err)
		theirs, err := a.PostDetail(ctx, viewer, bobPost.ID)
		noErr(t, err)
		card, err := a.PersonCardOf(ctx, viewer, me.Handle, 0)
		noErr(t, err)
		page, err := a.PersonPageOf(ctx, viewer, me.Handle, 0)
		noErr(t, err)
		revs, err := a.StoreReviews(ctx, s.slug, "all", 0)
		noErr(t, err)
		oc, err := a.OrderCustomerPresence(ctx, s.branchID, o.ID, nil)
		noErr(t, err)
		chat, err := a.StoreChatWith(ctx, s.branchID, ann, nil)
		noErr(t, err)
		mem, err := a.GetMember(ctx, s.branchID, 0, m.No)
		noErr(t, err)
		if len(theirs.Shown) < 1 || len(revs.Reviews) != 1 {
			t.Fatalf("%s: her comment and her review: %s %s", step, toJSON(t, theirs.Shown), toJSON(t, revs.Reviews))
		}
		got := []int{d.Author.Lv, theirs.Shown[0].Author.Lv, card.Lv, page.Lv, revs.Reviews[0].Lv, oc.Lv, chat.Lv, mem.Lv}
		if !slices.Equal(got, []int{want, want, want, want, want, want, want, want}) {
			t.Fatalf("%s: her level on her post, comment, card, page and review, and for the store on her order, conversation and member: %v, want %d", step, got, want)
		}
		// Lv1 is shown like any level
		if theirs.Author.Lv != bobs {
			t.Fatalf("%s: Bob's level on his post: %d", step, theirs.Author.Lv)
		}
		// and nothing else of it goes with the number
		for _, v := range []any{d.Author, card, oc, mem} {
			if js := toJSON(t, v); strings.Contains(js, `"growth"`) || strings.Contains(js, `"reach"`) {
				t.Fatalf("%s: more than the level: %s", step, js)
			}
		}
	}
	seen("shown", 3, 1)

	// more a day on top of "普通": Ann 1 + 1 posts and comments, Bob 1
	_, err = customerPost(t, ann, s, "再来一杯")
	noErr(t, err)
	_, err = customerPost(t, ann, s, "第三条")
	if n := limitOf(t, err); n != 2 {
		t.Fatalf("Ann's posts a day: %d", n)
	}
	_, err = customerPost(t, bob, s, "第二条")
	if n := limitOf(t, err); n != 1 {
		t.Fatalf("Bob's posts a day: %d", n)
	}
	_, err = a.AddComment(ctx, ann, bobPost.ID, app.CommentIn{Body: "还有"})
	noErr(t, err)
	_, err = a.AddComment(ctx, ann, bobPost.ID, app.CommentIn{Body: "第三句"})
	if n := limitOf(t, err); n != 2 {
		t.Fatalf("Ann's comments a day: %d", n)
	}
	_, err = a.AddComment(ctx, bob, post.ID, app.CommentIn{Body: "谢谢"})
	noErr(t, err)
	_, err = a.AddComment(ctx, bob, post.ID, app.CommentIn{Body: "第二句"})
	if n := limitOf(t, err); n != 1 {
		t.Fatalf("Bob's comments a day: %d", n)
	}
	// more meetups at once: 5 for Ann, the meetups' own 3 for Bob
	open := func(id int64) int {
		t.Helper()
		q, err := a.MeetupQuotaOf(ctx, id, "")
		noErr(t, err)
		return q.Max
	}
	if open(ann) != 5 || open(bob) != 3 {
		t.Fatalf("meetups at once: Ann %d, Bob %d", open(ann), open(bob))
	}

	// the platform's support answers her first: Bob wrote after her and is below her; it sees
	// the level of each
	party := func(id int64) string { return fmt.Sprintf("c_%d", id) }
	_, err = a.ChatSend(ctx, party(ann), app.PlatformParty, nil, app.ChatSendIn{Text: "退款没到", ClientID: uniq("lv")})
	noErr(t, err)
	_, err = a.ChatSend(ctx, party(bob), app.PlatformParty, nil, app.ChatSendIn{Text: "怎么改号码", ClientID: uniq("lv")})
	noErr(t, err)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, sql, args...)
		noErr(t, err)
	}
	exec(`UPDATE support_threads SET last_at = last_at + interval '1 minute' WHERE party = $1`, party(bob))
	inbox := func(step string) (annAt, bobAt int, annRow, bobRow app.SupportRow) {
		t.Helper()
		l, err := a.AdminSupport(ctx, app.SupportFilter{Who: "customer"})
		noErr(t, err)
		annAt, bobAt = -1, -1
		for i, r := range l.Chats {
			switch r.Party {
			case party(ann):
				annAt, annRow = i, r
			case party(bob):
				bobAt, bobRow = i, r
			}
		}
		if annAt < 0 || bobAt < 0 {
			t.Fatalf("%s: both are in the inbox: %d %d", step, annAt, bobAt)
		}
		return
	}
	annAt, bobAt, annRow, bobRow := inbox("unread")
	if annAt > bobAt || annRow.Lv != 3 || !annRow.First || bobRow.Lv != 1 || bobRow.First {
		t.Fatalf("support first: Ann at %d %s, Bob at %d %s", annAt, toJSON(t, annRow), bobAt, toJSON(t, bobRow))
	}
	// read, hers is a conversation like the others: the unread one is above it
	_, err = a.ReadSupport(ctx, party(ann), true, 0, admin.ID)
	noErr(t, err)
	if annAt, bobAt, _, _ = inbox("read"); annAt < bobAt {
		t.Fatalf("read, hers is not kept on top: Ann at %d, Bob at %d", annAt, bobAt)
	}
	noErr(t, a.MarkSupport(ctx, party(ann), admin.ID, true))

	// she keeps her level to herself: nobody sees it, the store neither; she does, and what
	// it gives stays hers; the platform's support sees it as before
	noErr(t, a.SetLevelShown(ctx, ann, false))
	seen("kept to herself", 0, 1)
	v, err := a.MyLevelOf(ctx, ann, true)
	noErr(t, err)
	if v.Level != 3 || v.Shown || open(ann) != 5 {
		t.Fatalf("kept to herself, hers all the same: %s, %d meetups", toJSON(t, v), open(ann))
	}
	if annAt, bobAt, annRow, _ = inbox("kept to herself"); annAt > bobAt || annRow.Lv != 3 || !annRow.First {
		t.Fatalf("kept to herself, support first all the same: Ann at %d %s, Bob at %d", annAt, toJSON(t, annRow), bobAt)
	}
	noErr(t, a.SetLevelShown(ctx, ann, true))
	seen("shown again", 3, 1)

	// decided against lately ("受限"): the day's numbers are the limited ones with nothing
	// on top, and the meetups' own number
	exec(`UPDATE community_profiles SET struck_at = now() WHERE customer_id = $1`, ann)
	_, err = customerPost(t, ann, s, "第三条")
	if n := limitOf(t, err); n != 1 {
		t.Fatalf("limited, Ann's posts a day: %d", n)
	}
	if open(ann) != 3 {
		t.Fatalf("limited, Ann's meetups at once: %d", open(ann))
	}
	exec(`UPDATE community_profiles SET struck_at = NULL WHERE customer_id = $1`, ann)

	// 只算不显示: no level anywhere, and nothing of what the levels give
	levelRules(t, func(r *levels.Rules) { r.Mode = "watch" })
	seen("not shown to anybody", 0, 0)
	if look, err = a.LevelLookOf(ctx); err != nil || look.On || len(look.Colors) != 0 || len(look.Frames) != 0 {
		t.Fatalf("not shown to anybody, the look: %v %s", err, toJSON(t, look))
	}
	_, err = customerPost(t, ann, s, "第三条")
	if n := limitOf(t, err); n != 1 {
		t.Fatalf("not on, Ann's posts a day: %d", n)
	}
	if open(ann) != 3 {
		t.Fatalf("not on, Ann's meetups at once: %d", open(ann))
	}
	if annAt, bobAt, annRow, _ = inbox("not on"); annAt < bobAt || annRow.Lv != 0 || annRow.First {
		t.Fatalf("not on, support as before: Ann at %d %s, Bob at %d", annAt, toJSON(t, annRow), bobAt)
	}
}
