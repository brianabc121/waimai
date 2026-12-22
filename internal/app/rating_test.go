package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家评分 (docs/RATING_DESIGN.md): a store without enough reviews in the
// last months shows the platform's default score; with enough, their
// average; the platform administrator changes the three numbers. The
// numbers below are worked out by hand.
func TestRatingRules(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	save := func(def float64, months, min int) {
		t.Helper()
		_, err := a.AdminSaveRatingRules(ctx, admin, app.RatingRules{DefaultScore: def, Months: months, MinReviews: min})
		noErr(t, err)
	}
	// the other tests see the rules as they ship
	t.Cleanup(func() { save(5, 2, 1) })
	save(5, 2, 1)

	r, err := a.AdminRatingRules(ctx)
	noErr(t, err)
	if r.DefaultScore != 5 || r.Months != 2 || r.MinReviews != 1 || r.UpdatedBy == "" {
		t.Fatalf("rules %+v", r)
	}
	for _, bad := range []app.RatingRules{{DefaultScore: 0.9, Months: 2, MinReviews: 1}, {DefaultScore: 5.1, Months: 2, MinReviews: 1},
		{DefaultScore: 5, Months: 0, MinReviews: 1}, {DefaultScore: 5, Months: 25, MinReviews: 1},
		{DefaultScore: 5, Months: 2, MinReviews: 0}, {DefaultScore: 5, Months: 2, MinReviews: 1001}} {
		_, err := a.AdminSaveRatingRules(ctx, admin, bad)
		wantCode(t, err, "VALIDATION")
	}

	s := newStore(t, false)
	score := func() app.ReviewSummary {
		t.Helper()
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		return sf.Rating
	}

	// ---- a new store: 5 stars, its parts too ----
	if g := score(); g.Count != 0 || g.Recent != 0 || !g.Default || g.Average != 5 || g.Taste != 5 || g.Packaging != 5 || g.Months != 2 {
		t.Fatalf("a new store: %+v", g)
	}

	// two old reviews, 100 and 75 days ago: older than two months, they
	// stay on the list but do not count
	review := func(rating, taste, packaging, daysAgo int) {
		t.Helper()
		o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
		_, err := a.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, display_name, created_at)
			VALUES ($1, $2, $3, $4, $5, '顾客', now() - make_interval(days => $6))`, s.branchID, o.ID, rating, taste, packaging, daysAgo)
		noErr(t, err)
	}
	review(2, 2, 3, 100)
	review(1, 1, 1, 75)
	if g := score(); g.Count != 2 || g.Recent != 0 || !g.Default || g.Average != 5 {
		t.Fatalf("only old reviews: %+v", g)
	}

	// two of the last two months: 4 and 5 stars, (4+5)/2 = 4.5; taste
	// (5+4)/2 = 4.5, packaging (4+5)/2 = 4.5; pickup orders: no delivery
	review(4, 5, 4, 10)
	review(5, 4, 5, 1)
	if g := score(); g.Count != 4 || g.Recent != 2 || g.Default || g.Average != 4.5 || g.Taste != 4.5 ||
		g.Packaging != 4.5 || g.Delivery != 0 {
		t.Fatalf("two recent reviews: %+v", g)
	}
	page, err := a.StoreReviews(ctx, s.slug, "all", 0)
	noErr(t, err)
	if len(page.Reviews) != 4 || page.Summary.Average != 4.5 {
		t.Fatalf("the list keeps every review: %d, %+v", len(page.Reviews), page.Summary)
	}

	// three needed: two are too few, the default again, now 4.2
	save(4.2, 2, 3)
	if g := score(); g.Recent != 2 || !g.Default || g.Average != 4.2 || g.Taste != 4.2 {
		t.Fatalf("too few reviews: %+v", g)
	}

	// four months: all four count, (2+1+4+5)/4 = 3.0; taste (2+1+5+4)/4 =
	// 3.0; packaging (3+1+4+5)/4 = 3.25, shown 3.3
	save(4.2, 4, 3)
	if g := score(); g.Recent != 4 || g.Default || g.Average != 3 || g.Taste != 3 || g.Packaging != 3.3 || g.Months != 4 {
		t.Fatalf("four months: %+v", g)
	}

	// ---- the page of stores ----
	l, err := a.AdminRatingStores(ctx, app.RatingStoreFilter{Q: s.slug})
	noErr(t, err)
	if l.Total != 1 || len(l.Items) != 1 || l.Counts["scored"] != 1 || l.Counts["default"] != 0 {
		t.Fatalf("stores %+v", l)
	}
	if x := l.Items[0]; x.Reviews != 4 || x.Average != 3 || x.Recent != 4 || x.RecentAvg != 3 || x.Score != 3 || x.Default || x.BranchID != s.branchID {
		t.Fatalf("the store's row %+v", x)
	}
	l, err = a.AdminRatingStores(ctx, app.RatingStoreFilter{Q: s.slug, Show: "default"})
	noErr(t, err)
	if l.Total != 0 || len(l.Items) != 0 {
		t.Fatalf("no default-score store: %+v", l)
	}
	// back to two months: two recent of three needed, the default
	save(4.2, 2, 3)
	l, err = a.AdminRatingStores(ctx, app.RatingStoreFilter{Q: s.slug, Show: "default"})
	noErr(t, err)
	if len(l.Items) != 1 || !l.Items[0].Default || l.Items[0].Score != 4.2 || l.Items[0].Recent != 2 || l.Items[0].RecentAvg != 4.5 {
		t.Fatalf("a default-score store: %+v", l)
	}
	_, err = a.AdminRatingStores(ctx, app.RatingStoreFilter{Show: "x"})
	wantCode(t, err, "VALIDATION")
	if auditCount(t, "rating.rules") == 0 {
		t.Fatal("saving the rules is in the audit trail")
	}
}
