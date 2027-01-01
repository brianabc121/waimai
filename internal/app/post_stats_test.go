package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// What posts bring (docs/FEED_PLAZA_DESIGN.md, third part): people counted
// once a day, the writer left out; the orders that follow within 24 hours,
// given to the last post touched; the week; the line on the first page;
// writing help; the platform's overview.

func postStats(t *testing.T, s *store, id int64) app.PostStats {
	t.Helper()
	l, err := testApp.StorePosts(context.Background(), s.branchID, 0, nil, "", 0)
	noErr(t, err)
	for _, p := range l.Posts {
		if p.ID == id {
			if p.Stats == nil {
				t.Fatal("a store's list has its posts' numbers")
			}
			return *p.Stats
		}
	}
	t.Fatalf("post %d is not in the list", id)
	return app.PostStats{}
}

// openCity opens the store's city of the plaza, however many stores it has.
func openCity(t *testing.T, s *store, p plazaPlace) {
	t.Helper()
	noErr(t, testApp.SavePlaza(context.Background(), adminActor(t), plazaOf(t, s), app.PlazaIn{Name: p.city, Names: map[string]string{}, Open: "on"}))
}

func events(t *testing.T, customerID int64, device string, ev ...app.PostEvent) {
	t.Helper()
	noErr(t, testApp.RecordPostEvents(context.Background(), customerID, app.PostEventsIn{Device: device, Events: ev}))
}

// People are counted once a day for each post and kind; signed out by the
// device; the writer of a customer's post is not counted on it; the plaza's
// part is told apart.
func TestPostEvents(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	id := storePost(t, s, "今天新到的芒果 "+uniq("e"))
	ann := eater(t, s)
	dev := "dev" + strings.ReplaceAll(uniq("x"), "-", "")
	events(t, ann, "", app.PostEvent{ID: id, K: "view", Src: "store"}, app.PostEvent{ID: id, K: "view", Src: "store"})
	events(t, ann, "", app.PostEvent{ID: id, K: "view", Src: "plaza"}, app.PostEvent{ID: id, K: "open", Src: "plaza"})
	events(t, 0, dev, app.PostEvent{ID: id, K: "view", Src: "plaza"}, app.PostEvent{ID: id, K: "enter", Src: "plaza"})
	events(t, 0, "bad", app.PostEvent{ID: id, K: "view"})                  // not a device: nothing
	events(t, 0, dev, app.PostEvent{ID: id, K: "like", Src: "plaza"})      // not a kind: nothing
	events(t, 0, dev, app.PostEvent{ID: id + 1000000, K: "view", Src: ""}) // no such post: nothing
	st := postStats(t, s, id)
	if st.Views != 2 || st.Opens != 1 || st.Enters != 1 {
		t.Fatalf("two people saw it, one opened it, one went to the store: %+v", st)
	}
	var pz int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT pz_views FROM post_stats_daily WHERE post_id=$1 AND day=current_date`, id).Scan(&pz))
	if pz != 1 {
		t.Fatalf("one of the views was in the plaza (the customer's first one was on the store's page): %d", pz)
	}
	err := testApp.RecordPostEvents(ctx, ann, app.PostEventsIn{Events: make([]app.PostEvent, 51)})
	wantCode(t, err, "VALIDATION")

	// a customer's own post: their marks are left out, another's count
	p := newPlace(t)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld, r.PostGapMinutes = 0, 0 })
	mine, err := customerPost(t, ann, s, "芒果真甜 "+word("m"))
	noErr(t, err)
	events(t, ann, "", app.PostEvent{ID: mine.ID, K: "view", Src: "plaza"})
	events(t, 0, dev, app.PostEvent{ID: mine.ID, K: "view", Src: "plaza"})
	var views int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(sum(views), 0) FROM post_stats_daily WHERE post_id=$1`, mine.ID).Scan(&views))
	if views != 1 {
		t.Fatalf("the writer is not counted on their own post: %d", views)
	}
}

// back moves a touch, an order and the attribution's mark into the past,
// so that one run looks at the order: the run stays a minute behind now.
func back(t *testing.T, customerID, orderID int64, touchedAgo, orderedAgo time.Duration) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE post_touches SET at = now() - $2::interval WHERE customer_id=$1 AND at > now() - interval '1 minute'`,
		customerID, touchedAgo.String())
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET created_at = now() - $2::interval, completed_at = now() - interval '5 minutes' WHERE id=$1`,
		orderID, orderedAgo.String())
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE post_attribution SET done_until = least(done_until, now() - interval '10 minutes')`)
	noErr(t, err)
}

// A finished order goes to the last post the customer touched in the 24
// hours before ordering from that brand; one touched after ordering, or
// longer before, or of another brand, does not count.
func TestPostOrders(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s, other := newStore(t, false), newStore(t, false)
	early := storePost(t, s, "早上的动态 "+uniq("a"))
	late := storePost(t, s, "中午的动态 "+uniq("b"))
	elsewhere := storePost(t, other, "别家的动态 "+uniq("c"))
	ann, phone := customer(t)

	// seen an hour before, the other post half an hour before, then the order
	events(t, ann, "", app.PostEvent{ID: early, K: "view", Src: "store"})
	_, err := testApp.DB.Exec(ctx, `UPDATE post_touches SET at = now() - interval '60 minutes' WHERE customer_id=$1`, ann)
	noErr(t, err)
	events(t, ann, "", app.PostEvent{ID: late, K: "open", Src: "plaza"}, app.PostEvent{ID: elsewhere, K: "view", Src: "plaza"})
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	back(t, ann, o.ID, 30*time.Minute, 20*time.Minute)
	_, err = testApp.AttributePostOrders(ctx)
	noErr(t, err)
	var got int64
	var plaza bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT post_id, plaza FROM post_orders WHERE order_id=$1`, o.ID).Scan(&got, &plaza))
	if got != late || !plaza {
		t.Fatalf("the order goes to the last post touched, through the plaza: %d %v (early %d, late %d)", got, plaza, early, late)
	}
	var total int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT total FROM orders WHERE id=$1`, o.ID).Scan(&total))
	st := postStats(t, s, late)
	if st.Orders != 1 || st.Amount != total || total <= 0 {
		t.Fatalf("the post brought one order of %d: %+v", total, st)
	}
	if postStats(t, s, early).Orders != 0 {
		t.Fatal("an order counts once, for the last post")
	}
	l, err := testApp.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	if l.Week.Orders != 1 || l.Week.Amount != total || l.Week.Views < 1 || l.Week.Posts != 2 {
		t.Fatalf("the week: %+v", l.Week)
	}
	if l.LastWeek.Orders != 0 {
		t.Fatalf("nothing the week before: %+v", l.LastWeek)
	}

	// a touch after the order, or more than 24 hours before, brings nothing
	bob, bphone := customer(t)
	o2, err := s.placeAs(t, bphone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	o2 = finishPickup(t, o2, s.staff)
	events(t, bob, "", app.PostEvent{ID: late, K: "view", Src: "store"})
	back(t, bob, o2.ID, 10*time.Minute, 20*time.Minute)
	cy, cphone := customer(t)
	o3, err := s.placeAs(t, cphone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	o3 = finishPickup(t, o3, s.staff)
	events(t, cy, "", app.PostEvent{ID: early, K: "view", Src: "store"})
	back(t, cy, o3.ID, 26*time.Hour, 20*time.Minute)
	_, err = testApp.AttributePostOrders(ctx)
	noErr(t, err)
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM post_orders WHERE order_id = ANY($1)`, []int64{o2.ID, o3.ID}).Scan(&n))
	if n != 0 {
		t.Fatalf("seen after ordering, or the day before: no order of the post's (%d)", n)
	}
	if postStats(t, other, elsewhere).Orders != 0 {
		t.Fatal("another brand's post does not get this store's order")
	}
}

// The line on the store's first page: write the first post, or it has been
// three days; nothing while getting ready or after a recent post.
func TestPostNudge(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET opened_at = now() - interval '2 days' WHERE id=$1`, s.branchID)
	noErr(t, err)
	nudge := func() app.PostNudge {
		n, err := testApp.StorePostNudge(ctx, s.branchID)
		noErr(t, err)
		return *n
	}
	if n := nudge(); n.Kind != "first" || !n.New {
		t.Fatalf("a new store that never posted: %+v", n)
	}
	id := storePost(t, s, "开业啦 "+uniq("n"))
	if n := nudge(); n.Kind != "" {
		t.Fatalf("just posted: %+v", n)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '4 days' WHERE id=$1`, id)
	noErr(t, err)
	if n := nudge(); n.Kind != "quiet" || n.Days != 4 {
		t.Fatalf("four days without a post: %+v", n)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET opened_at = NULL WHERE id=$1`, s.branchID)
	noErr(t, err)
	if n := nudge(); n.Kind != "" {
		t.Fatalf("a store getting ready has the opening guide instead: %+v", n)
	}
}

// "帮我写": the model writes from a few words; counted to the store, at most
// so many a day; off without a model.
func TestWritePost(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel, r.AIWriteDay = "stub", 2 })
	s := newStore(t, false)
	l, err := testApp.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	if !l.AIWrite {
		t.Fatal("the store's list says writing help is there")
	}
	in := app.PostWriteIn{Template: "new", Hint: "新到泰国芒果", Lang: "zh"}
	text, err := testApp.WritePost(ctx, s.branchID, 0, "店员", in)
	noErr(t, err)
	if !strings.Contains(text, "新到泰国芒果") {
		t.Fatalf("written from the words: %q", text)
	}
	_, err = testApp.WritePost(ctx, s.branchID, 0, "店员", in)
	noErr(t, err)
	_, err = testApp.WritePost(ctx, s.branchID, 0, "店员", in)
	wantCode(t, err, "AI_WRITE_LIMIT")
	_, err = testApp.WritePost(ctx, s.branchID, 0, "店员", app.PostWriteIn{Template: "nope", Hint: "x"})
	wantCode(t, err, "VALIDATION")
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteDay = 0 })
	_, err = testApp.WritePost(ctx, s.branchID, 0, "店员", in)
	wantCode(t, err, "AI_WRITE_OFF")
}

// The platform's overview: the month's numbers, the queue, the days, and
// what the plaza brought each city.
func TestCommunityOverview(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld, r.PostGapMinutes = 0, 0 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	plaza := plazaOf(t, s)
	ann := eater(t, s)
	// a customer's post brings orders to the store it tagged
	tags, err := testApp.TagOrders(ctx, ann)
	noErr(t, err)
	mine, err := testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "这家的奶茶不错 " + word("o"), Topic: "show",
		OrderNo: tags[0].OrderNo}, uniq("k"))
	noErr(t, err)
	bob, phone := customer(t)
	events(t, bob, "", app.PostEvent{ID: mine.ID, K: "view", Src: "plaza"}, app.PostEvent{ID: mine.ID, K: "enter", Src: "plaza"})
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	back(t, bob, o.ID, 30*time.Minute, 20*time.Minute)
	_, err = testApp.AttributePostOrders(ctx)
	noErr(t, err)

	ov, err := testApp.CommunityOverview(ctx, "")
	noErr(t, err)
	if ov.Month != time.Now().UTC().Format("2006-01") || len(ov.Months) != 12 || len(ov.Days) != 30 {
		t.Fatalf("this month, the year's months, 30 days: %s %d %d", ov.Month, len(ov.Months), len(ov.Days))
	}
	if ov.Counts.CustomerPosts < 1 || ov.Counts.StorePosts < 1 {
		t.Fatalf("the month's posts: %+v", ov.Counts)
	}
	var city *app.OverviewCity
	for i := range ov.Cities {
		if ov.Cities[i].ID == plaza {
			city = &ov.Cities[i]
		}
	}
	if city == nil {
		t.Fatal("the city is listed")
	}
	if city.CustomerPosts != 1 || city.Views != 1 || city.Enters != 1 || city.Orders != 1 || city.AllOrders < 2 {
		t.Fatalf("the city: %+v", *city)
	}
	_, err = testApp.CommunityOverview(ctx, "2026-13")
	wantCode(t, err, "VALIDATION")
}

// "晒一晒" shows where the customer can write about the order's store.
func TestTagOrdersOpen(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	ann := eater(t, s)
	open := func() bool {
		os, err := testApp.TagOrders(ctx, ann)
		noErr(t, err)
		if len(os) == 0 {
			t.Fatal("the finished order is there")
		}
		return os[0].Open
	}
	openCity(t, s, p)
	if !open() {
		t.Fatal("a country is open to customers by default: yes")
	}
	p.mode(t, "stores", "")
	if open() {
		t.Fatal("a country open to stores only: no")
	}
	p.mode(t, "open", "")
	if !open() {
		t.Fatal("open to customers: yes")
	}
}
