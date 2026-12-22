package app_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 删除评价 (docs/STORE_REVIEW_DESIGN.md, rules PJ1–PJ11): who wrote a review
// may delete it at any time; it is gone for good from every score and list,
// its words are not kept, and the order is never reviewed again. The
// numbers below are worked out by hand.

// finishPickupAs is a pickup order of the customer with that phone, handed over.
func (s *store) finishPickupAs(t *testing.T, phone string) (*app.Order, string) {
	t.Helper()
	ctx := context.Background()
	a := testApp
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.Accept(ctx, p.OrderID, 0, s.staff)
	noErr(t, err)
	o, err = a.SetItemStatus(ctx, o.ID, o.Items[0].ID, "ready", s.staff)
	noErr(t, err)
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = checkedHandoff(a, ctx, o.ID, s.staff)
	noErr(t, err)
	return o, p.AccessToken
}

func TestReviewRemove(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	me, phone := customer(t)
	other, otherPhone := customer(t)
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}
	score := func() app.ReviewSummary {
		t.Helper()
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		return sf.Rating
	}

	// ---- three reviews: 5, 5 and 2 stars ----
	o1, t1 := s.finishPickupAs(t, phone)
	o2, t2 := s.finishPickupAs(t, phone)
	o3, t3 := s.finishPickupAs(t, otherPhone)

	// no review yet: nothing to delete, and it can still be reviewed for 30 days
	_, err := a.RemoveReview(ctx, t1, me)
	wantCode(t, err, "NOT_REVIEWED")
	if st, err := a.OrderReview(ctx, t1); err != nil || !st.CanReview || st.DaysLeft != 30 || st.RemovedAt != nil {
		t.Fatalf("before the review: %+v %v", st, err)
	}
	if l, err := a.CustomerOrders(ctx, me, "review", "", 0); err != nil || len(l.Orders) != 2 || l.Orders[0].ReviewDaysLeft != 30 {
		t.Fatalf("to review: %+v %v", l, err)
	}

	_, err = a.SubmitReview(ctx, t1, app.ReviewInput{Rating: 5, Taste: 5, Packaging: 4, Comment: "很好喝"})
	noErr(t, err)
	_, err = a.SubmitReview(ctx, t2, app.ReviewInput{Rating: 2, Taste: 1, Packaging: 3, Comment: "等了很久"})
	noErr(t, err)
	_, err = a.SubmitReview(ctx, t3, app.ReviewInput{Rating: 5, Taste: 4, Packaging: 5})
	noErr(t, err)
	// (5+2+5)/3 = 4.0; taste (5+1+4)/3 = 3.33, shown 3.3; packaging (4+3+5)/3 = 4.0
	if g := score(); g.Count != 3 || g.Recent != 3 || g.Default || g.Average != 4 || g.Taste != 3.3 || g.Packaging != 4 {
		t.Fatalf("three reviews: %+v", g)
	}

	// ---- whose review it is, on the store's page ----
	page, err := a.StoreReviews(ctx, s.slug, "all", 0)
	noErr(t, err)
	for _, r := range page.Reviews {
		if r.Mine || r.Token != "" {
			t.Fatalf("nobody signed in, and a review is marked: %+v", r)
		}
	}
	page, err = a.StoreReviewsFor(ctx, s.slug, "all", 0, me)
	noErr(t, err)
	mine := 0
	for _, r := range page.Reviews {
		switch {
		case r.Rating == 2 && (!r.Mine || r.Token != t2), r.Comment == "很好喝" && (!r.Mine || r.Token != t1):
			t.Fatalf("my own review is not marked: %+v", r)
		case r.Comment == "" && (r.Mine || r.Token != ""):
			t.Fatalf("someone else's review is marked as mine: %+v", r)
		}
		if r.Mine {
			mine++
		}
	}
	if len(page.Reviews) != 3 || mine != 2 {
		t.Fatalf("my reviews on the store's page: %d of %d", mine, len(page.Reviews))
	}
	// the customer's own list: the three parts of each, and the link that deletes it
	list, err := a.MyReviews(ctx, me)
	noErr(t, err)
	if len(list) != 2 || list[0].Token != t2 || list[0].Rating != 2 || list[0].Taste != 1 || list[0].Packaging != 3 || list[1].Token != t1 {
		t.Fatalf("my reviews: %+v", list)
	}
	if l, err := a.CustomerOrders(ctx, me, "all", "", 0); err != nil || len(l.Orders) != 2 || !l.Orders[0].Reviewed ||
		l.Orders[0].ReviewRating != 2 || l.Orders[1].ReviewRating != 5 || l.Orders[0].CanReview || l.Orders[0].ReviewRemoved {
		t.Fatalf("reviewed cards: %+v %v", l, err)
	}

	// ---- the 2 stars are deleted ----
	st, err := a.RemoveReview(ctx, t2, me)
	noErr(t, err)
	if st.Review != nil || st.CanReview || st.RemovedAt == nil || st.DaysLeft != 0 {
		t.Fatalf("after deleting: %+v", st)
	}
	if n := count(`SELECT count(*) FROM reviews WHERE order_id=$1`, o2.ID); n != 0 {
		t.Fatalf("the review is still there: %d", n)
	}
	// one row of it stays: the stars, that it had words, who deleted it; its words are nowhere
	var rating int
	var words bool
	var by *int64
	var branch int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT rating, had_comment, removed_by, branch_id FROM review_removals WHERE order_id=$1`, o2.ID).
		Scan(&rating, &words, &by, &branch))
	if rating != 2 || !words || by == nil || *by != me || branch != s.branchID {
		t.Fatalf("what is kept: %d %v %v %d", rating, words, by, branch)
	}
	if n := count(`SELECT count(*) FROM information_schema.columns WHERE table_name='review_removals' AND data_type IN ('text', 'character varying')`); n != 0 {
		t.Fatalf("review_removals has %d columns that could hold the words", n)
	}
	// (5+5)/2 = 5.0; taste (5+4)/2 = 4.5; packaging (4+5)/2 = 4.5
	if g := score(); g.Count != 2 || g.Recent != 2 || g.Default || g.Average != 5 || g.Taste != 4.5 || g.Packaging != 4.5 {
		t.Fatalf("without the 2 stars: %+v", g)
	}
	if page, err := a.StoreReviewsFor(ctx, s.slug, "bad", 0, me); err != nil || len(page.Reviews) != 0 || page.Summary.Count != 2 {
		t.Fatalf("the bad reviews after deleting the only one: %+v %v", page, err)
	}
	if list, err := a.MyReviews(ctx, me); err != nil || len(list) != 1 || list[0].Token != t1 {
		t.Fatalf("my reviews after deleting one: %+v %v", list, err)
	}

	// ---- never again: not by the API, not past it ----
	_, err = a.SubmitReview(ctx, t2, app.ReviewInput{Rating: 5, Taste: 5, Packaging: 5})
	wantCode(t, err, "REVIEW_DELETED")
	_, err = a.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, display_name) VALUES ($1, $2, 5, 5, 5, 'x')`,
		s.branchID, o2.ID)
	if code, constraint := pgCode(err); code != "23514" || constraint != "reviews_not_removed" {
		t.Fatalf("the database let a deleted review be written again: %v", err)
	}
	// deleting again answers the same; nothing more is kept
	st2, err := a.RemoveReview(ctx, t2, 0)
	noErr(t, err)
	if st2.RemovedAt == nil || !st2.RemovedAt.Equal(*st.RemovedAt) || st2.CanReview {
		t.Fatalf("deleting twice: %+v", st2)
	}
	if n := count(`SELECT count(*) FROM review_removals WHERE branch_id=$1`, s.branchID); n != 1 {
		t.Fatalf("%d removals kept, want 1", n)
	}
	// the order's page and the list of orders say so: not to review, though inside its 30 days
	if st, err := a.OrderReview(ctx, t2); err != nil || st.CanReview || st.Review != nil || st.RemovedAt == nil {
		t.Fatalf("the order's page after deleting: %+v %v", st, err)
	}
	l, err := a.CustomerOrders(ctx, me, "all", "", 0)
	noErr(t, err)
	if c := l.Orders[0]; c.Token != t2 || !c.ReviewRemoved || c.CanReview || c.Reviewed || c.ReviewRating != 0 || c.ReviewDaysLeft != 0 {
		t.Fatalf("the deleted one's card: %+v", c)
	}
	if l, err := a.CustomerOrders(ctx, me, "review", "", 0); err != nil || len(l.Orders) != 0 {
		t.Fatalf("to review after deleting: %+v %v", l, err)
	}

	// ---- one order's link deletes that order's review only ----
	if n := count(`SELECT count(*) FROM reviews WHERE order_id IN ($1, $2)`, o1.ID, o3.ID); n != 2 {
		t.Fatalf("deleting one review took others: %d left of 2", n)
	}
	_, err = a.RemoveReview(ctx, "no-such-link", me)
	wantCode(t, err, "NOT_FOUND")

	// ---- past the 30 days it is still deleted (PJ5); with the link alone, nobody's name is kept ----
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '45 days' WHERE id=$1`, o3.ID)
	noErr(t, err)
	if _, err = a.RemoveReview(ctx, t3, 0); err != nil {
		t.Fatalf("an old order's review is not deleted: %v", err)
	}
	if n := count(`SELECT count(*) FROM review_removals WHERE order_id=$1 AND removed_by IS NULL AND NOT had_comment AND rating=5`, o3.ID); n != 1 {
		t.Fatal("the removal by link is not kept as it was")
	}
	_ = other
	// one left: 5.0 of 1 review
	if g := score(); g.Count != 1 || g.Recent != 1 || g.Default || g.Average != 5 {
		t.Fatalf("one review left: %+v", g)
	}

	// ---- two at once: one row, both answered ----
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = a.RemoveReview(ctx, t1, me)
		}()
	}
	wg.Wait()
	noErr(t, errs[0])
	noErr(t, errs[1])
	if n := count(`SELECT count(*) FROM review_removals WHERE order_id=$1`, o1.ID); n != 1 {
		t.Fatalf("two deletes at once kept %d rows", n)
	}
	// none left: the platform's default score again (5.0)
	if g := score(); g.Count != 0 || g.Recent != 0 || !g.Default || g.Average != 5 {
		t.Fatalf("every review deleted: %+v", g)
	}
}

// A service order's review takes the stars it gave its people with it (PJ9).
func TestReviewRemoveStaffStars(t *testing.T) {
	need(t)
	s := newHairShop(t)
	ctx := context.Background()
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.pay(t, o)
	token := s.tokens[o.ID]
	_, err := testApp.SubmitReview(ctx, token, app.ReviewInput{Rating: 4, Staff: []app.StaffStars{{StaffID: s.staff["Ken"], Stars: 5}}})
	noErr(t, err)
	kenReviews := func() int {
		t.Helper()
		info, err := testApp.StoreBookingInfo(ctx, s.slug, "zh")
		noErr(t, err)
		for _, p := range info.Staff {
			if p.ID == s.staff["Ken"] {
				return p.Reviews
			}
		}
		t.Fatal("Ken is not on the page")
		return 0
	}
	if n := kenReviews(); n != 1 {
		t.Fatalf("Ken's reviews before: %d", n)
	}
	st, err := testApp.RemoveReview(ctx, token, 0)
	noErr(t, err)
	if st.RemovedAt == nil || st.CanReview || !st.Service || len(st.Staff) != 1 || st.Staff[0].Stars != 0 {
		t.Fatalf("after deleting: %+v", st)
	}
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM review_staff WHERE staff_id=$1`, s.staff["Ken"]).Scan(&n))
	if n != 0 || kenReviews() != 0 {
		t.Fatalf("Ken's stars stayed: %d rows, %d reviews", n, kenReviews())
	}
	_, err = testApp.SubmitReview(ctx, token, app.ReviewInput{Rating: 5})
	wantCode(t, err, "REVIEW_DELETED")
}

// The platform sees how many reviews of a store their writers deleted in the
// months of a score, and which stores lost many bad ones (PJ11).
func TestReviewRemovePlatformCount(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	// a review of the given stars on a new order; its order's link
	review := func(rating int) string {
		t.Helper()
		o, token := s.placeTok(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		_, err := a.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, display_name) VALUES ($1, $2, $3, $3, $3, '顾客')`,
			s.branchID, o.ID, rating)
		noErr(t, err)
		return token
	}
	row := func(show string) (app.RatingStoreRow, *app.RatingStoreList) {
		t.Helper()
		l, err := a.AdminRatingStores(ctx, app.RatingStoreFilter{Q: s.slug, Show: show})
		noErr(t, err)
		if len(l.Items) == 0 {
			return app.RatingStoreRow{}, l
		}
		return l.Items[0], l
	}
	remove := func(token string) {
		t.Helper()
		_, err := a.RemoveReview(ctx, token, 0)
		noErr(t, err)
	}

	// 5 bad reviews (1 or 2 stars) to be deleted, 3 bad that stay, 1 good to be deleted, 2 good that stay
	var bad []string
	for _, stars := range []int{1, 2, 1, 2, 1} {
		bad = append(bad, review(stars))
	}
	for _, stars := range []int{2, 1, 2, 5, 4} {
		review(stars)
	}
	good := review(5)
	if x, l := row(""); x.Removed != 0 || x.RemovedBad != 0 || x.RemovedFlag || l.Counts["removed"] != 0 {
		t.Fatalf("nothing deleted yet: %+v %v", x, l.Counts)
	}

	// 4 bad and 1 good deleted: 5 in all, 4 bad; 4 is under the 5 that it takes
	for _, token := range bad[:4] {
		remove(token)
	}
	remove(good)
	if x, l := row(""); x.Removed != 5 || x.RemovedBad != 4 || x.RemovedFlag || l.Counts["removed"] != 0 || x.Reviews != 6 {
		t.Fatalf("4 bad deleted: %+v %v", x, l.Counts)
	}
	if _, l := row("removed"); l.Total != 0 || len(l.Items) != 0 {
		t.Fatalf("not one of those with many deleted: %+v", l)
	}

	// the 5th: 5 ≥ 5, and of the store's 5 + 3 = 8 bad reviews of these
	// months 5 were deleted, 5/8 ≥ half: flagged
	remove(bad[4])
	if x, l := row("removed"); x.Removed != 6 || x.RemovedBad != 5 || !x.RemovedFlag || l.Total != 1 || l.Counts["removed"] != 1 {
		t.Fatalf("5 bad deleted, 3 left: %+v %v", x, l.Counts)
	}

	// 3 more bad ones stay: 5 deleted of 5 + 6 = 11, under half: not flagged
	for _, stars := range []int{1, 1, 2} {
		review(stars)
	}
	if x, _ := row(""); x.RemovedBad != 5 || x.RemovedFlag {
		t.Fatalf("5 bad deleted, 6 left: %+v", x)
	}
	// one more bad review written and deleted: 6 deleted of 6 + 6 = 12,
	// exactly half: flagged again
	remove(review(1))
	if x, _ := row(""); x.Removed != 7 || x.RemovedBad != 6 || !x.RemovedFlag {
		t.Fatalf("6 bad deleted, 6 left: %+v", x)
	}
	// what was deleted before the months of a score (2) does not count: two
	// of them 100 days ago leave 4 of these months, under the 5
	_, err := a.DB.Exec(ctx, `UPDATE review_removals SET removed_at = now() - interval '100 days'
		WHERE order_id IN (SELECT order_id FROM review_removals WHERE branch_id=$1 AND rating <= 2 ORDER BY order_id LIMIT 2)`, s.branchID)
	noErr(t, err)
	if x, _ := row(""); x.Removed != 5 || x.RemovedBad != 4 || x.RemovedFlag {
		t.Fatalf("old removals counted: %+v", x)
	}
}

// A merchant's program that was told of a review is told it was deleted:
// which one, nothing of what it said (docs/STORE_REVIEW_DESIGN.md Q8).
func TestReviewRemoveOpenEvent(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	var mid, owner int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.merchant_id, u.id FROM branches b, users u WHERE b.id=$1 AND u.username=$2`,
		s.branchID, s.ownerName).Scan(&mid, &owner))
	_, err := a.DB.Exec(ctx, `INSERT INTO webhook_endpoints (merchant_id, url, secret, secret_last4, types, all_branches, created_by)
		VALUES ($1, 'https://example.com/h', '\x00', 'abcd', '{review.created,review.deleted}', true, $2)`, mid, owner)
	noErr(t, err)
	if !slices.Contains(app.WebhookTypes, "review.deleted") {
		t.Fatal("review.deleted is not an event a merchant can ask for")
	}

	o, token := s.finishPickup(t)
	st, err := a.SubmitReview(ctx, token, app.ReviewInput{Rating: 1, Taste: 1, Packaging: 2, Comment: "不好喝"})
	noErr(t, err)
	id := st.Review.ID
	_, err = a.RemoveReview(ctx, token, 0)
	noErr(t, err)
	_, err = a.RemoveReview(ctx, token, 0) // again: no second event
	noErr(t, err)

	rows, err := a.DB.Query(ctx, `SELECT type FROM open_events WHERE branch_id=$1 AND object_kind='review' AND object_id=$2 ORDER BY id`, s.branchID, id)
	noErr(t, err)
	var got []string
	for rows.Next() {
		var typ string
		noErr(t, rows.Scan(&typ))
		got = append(got, typ)
	}
	noErr(t, rows.Err())
	if !slices.Equal(got, []string{"review.created", "review.deleted"}) {
		t.Fatalf("the review's events: %v", got)
	}
	b, _, err := a.OpenBrief(ctx, "review", id, s.branchID)
	noErr(t, err)
	if b["id"] != id || b["order_id"] != o.OrderNo || b["deleted_at"] == nil {
		t.Fatalf("the deleted review's object: %v", b)
	}
	for _, k := range []string{"comment", "rating", "taste", "packaging", "display_name"} {
		if _, ok := b[k]; ok {
			t.Fatalf("the deleted review's object still says its %s: %v", k, b)
		}
	}
	// another store does not read it
	other := newStore(t, false)
	if b, _, err := a.OpenBrief(ctx, "review", id, other.branchID); err != nil || b != nil {
		t.Fatalf("another store reads it: %v %v", b, err)
	}
}
