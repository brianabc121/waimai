package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 拼单发到广场 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §21, GC1–GC12): a store
// posts its run, a customer a run or the group order they started; the
// plaza's topic 拼单 lists those one may still join; the card reads the
// group order as it is; whoever reads the post comments on it and comes in
// from its card. The money of an order placed so is the run's (SJ-S8,
// worked out by hand in docs/PRICING_CHECK.md §4), checked at each step.

// plazaPal is a customer of the community, and the phone they order with.
func plazaPal(t *testing.T) (int64, string) {
	t.Helper()
	id, phone := customer(t)
	_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	return id, phone
}

// plazaPost is the post as the feed of the plaza's topic shows it to v; nil when it is not there.
func plazaPost(t *testing.T, v app.PostViewer, plazaID int64, topic string, id int64) *app.FeedPost {
	t.Helper()
	page, err := testApp.PlazaFeed(context.Background(), v, plazaID, app.PlazaQuery{Tab: "new", Topic: topic})
	noErr(t, err)
	for i := range page.Posts {
		if page.Posts[i].ID == id {
			return &page.Posts[i]
		}
	}
	return nil
}

func TestPlazaGroupOrders(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(c *app.CommunityRules) { c.PostGapMinutes, c.NewHeld, c.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	p.in(t, r.store, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	plaza := plazaOf(t, r.store)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Fee = 2000 })
	var storeNo int
	noErr(t, a.DB.QueryRow(ctx, `SELECT store_no FROM brands WHERE id=$1`, run.BrandID).Scan(&storeNo))

	// GC1: the store posts its run, one of the brand's posts, in the plaza
	key := uniq("k")
	out, err := a.RunToPlaza(ctx, r.branchID, r.owner, run.ID, app.RunPlazaIn{Body: "12:00 送到 Ayala Tower One，一起拼！"}, key)
	noErr(t, err)
	if out.Plaza != "in" || out.PostID == 0 {
		t.Fatalf("the run's post: %s", toJSON(t, out))
	}
	again, err := a.RunToPlaza(ctx, r.branchID, r.owner, run.ID, app.RunPlazaIn{Body: "12:00 送到 Ayala Tower One，一起拼！"}, key)
	noErr(t, err)
	if again.PostID != out.PostID {
		t.Fatalf("the same press twice: %d, %d", out.PostID, again.PostID)
	}
	// GC5: once a brand
	_, err = a.RunToPlaza(ctx, r.branchID, r.owner, run.ID, app.RunPlazaIn{Body: "再发一次"}, uniq("k"))
	wantCode(t, err, "GO_POSTED")
	_, err = a.CreatePosts(ctx, r.branchID, 0, app.PostIn{Body: "再发一次", Cards: []app.CardRef{{K: "run", ID: run.ID}}}, uniq("k"))
	wantCode(t, err, "GO_POSTED")
	// another store's run, one that takes no more orders
	other := newRunShop(t)
	elsewhere := other.drop(t, nil)
	_, err = a.RunToPlaza(ctx, r.branchID, r.owner, elsewhere.ID, app.RunPlazaIn{Body: "别人的"}, uniq("k"))
	wantCode(t, err, "RUN_NOT_FOUND")
	_, err = a.CreatePosts(ctx, r.branchID, 0, app.PostIn{Body: "别人的", Cards: []app.CardRef{{K: "run", ID: elsewhere.ID}}}, uniq("k"))
	wantCode(t, err, "CARD_NOT_HERE")

	// GC2: the store's one post of the day is its own; two posts of runs beside it
	if plazaState(t, storePost(t, r.store, "今天上新")) != "in" {
		t.Fatal("a run's post took the store's one post of the day")
	}
	second := r.drop(t, func(in *app.GroupRunIn) { in.PlaceName = "Ayala Tower Two" })
	third := r.drop(t, func(in *app.GroupRunIn) { in.PlaceName = "Ayala Tower Three" })
	s2, err := a.RunToPlaza(ctx, r.branchID, r.owner, second.ID, app.RunPlazaIn{Body: "Tower Two 一起拼"}, uniq("k"))
	noErr(t, err)
	s3, err := a.RunToPlaza(ctx, r.branchID, r.owner, third.ID, app.RunPlazaIn{Body: "Tower Three 一起拼"}, uniq("k"))
	noErr(t, err)
	if s2.Plaza != "in" || s3.Plaza != "out" {
		t.Fatalf("two posts of runs a day: %s %s", s2.Plaza, s3.Plaza)
	}

	// GC7: its card, as anyone reads it; under the topic 拼单 (GC9)
	ann, annPhone := plazaPal(t)
	fp := plazaPost(t, app.PostViewer{CustomerID: ann}, plaza, "run", out.PostID)
	if fp == nil || len(fp.Cards) != 1 {
		t.Fatalf("the run's post under 拼单: %s", toJSON(t, fp))
	}
	c := fp.Cards[0]
	if c.K != "run" || c.State != "ok" || c.Run == nil || c.Run.Code != run.Code || c.Run.Fee != 2000 || c.Run.Mode != "drop" ||
		c.Run.PlaceName != "Ayala Tower One" || c.Run.Orders != 0 || c.Run.MyRunNo != 0 || c.StoreNo != storeNo || c.Slug == "" {
		t.Fatalf("the run's card: %s", toJSON(t, c))
	}
	if plazaPost(t, app.PostViewer{}, plaza, "show", out.PostID) != nil {
		t.Fatal("a run's post is not under another topic")
	}

	// GC10: commented on as any post
	bob, _ := plazaPal(t)
	_, err = a.AddComment(ctx, bob, out.PostID, app.CommentIn{Body: "几点能到？"})
	noErr(t, err)

	// GC8, GC12: Ann comes in from the card and orders: the run's money (SJ-S8)
	// 卤肉饭 150.00 × 2 = 300.00, the run's fee each 20.00: 320.00
	o := r.place(t, run, annPhone, runLine(r.rice, 2))
	if o.Totals.Subtotal != 30000 || o.Totals.DeliveryFee != 2000 || o.Totals.Total != 32000 {
		t.Fatalf("SJ-S8: %+v; by hand 300.00 + 20.00 = 320.00", o.Totals)
	}
	checked(t, "SJ-S8 从广场加入商家拼单", o.ID)
	// the same cart outside the run: the area's 49.00, 349.00
	plain, err := r.ownQuote(annPhone, 0, runLine(r.rice, 2))
	noErr(t, err)
	if plain.Totals.Subtotal != 30000 || plain.Totals.DeliveryFee != 4900 || plain.Totals.Total != 34900 {
		t.Fatalf("SJ-S8 outside the run: %+v; by hand 300.00 + 49.00 = 349.00", plain.Totals)
	}
	fp = plazaPost(t, app.PostViewer{CustomerID: ann}, plaza, "run", out.PostID)
	if fp == nil || fp.Cards[0].Run.Orders != 1 || fp.Cards[0].Run.MyRunNo != 1 || fp.Comments < 1 {
		t.Fatalf("the card after Ann's order: %s", toJSON(t, fp))
	}

	// GC3: a customer passes the run on; the store's city, the topic 拼单, no words needed
	cp, err := a.CreateCustomerPost(ctx, bob, app.CustomerPostIn{GoCode: " " + run.Code + " "}, uniq("k"))
	noErr(t, err)
	if cp.Status != "published" {
		t.Fatalf("the customer's post of the run: %s", toJSON(t, cp))
	}
	var topic string
	var postPlaza, runID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT topic, coalesce(plaza_id, 0), coalesce(run_id, 0) FROM posts WHERE id=$1`, cp.ID).Scan(&topic, &postPlaza, &runID))
	if topic != "run" || postPlaza != plaza || runID != run.ID {
		t.Fatalf("the customer's post: topic %q plaza %d (the store's %d) run %d", topic, postPlaza, plaza, runID)
	}
	if fp := plazaPost(t, app.PostViewer{}, plaza, "run", cp.ID); fp == nil || fp.Cards[0].K != "run" {
		t.Fatalf("the customer's post under 拼单: %s", toJSON(t, fp))
	}
	_, err = a.CreateCustomerPost(ctx, bob, app.CustomerPostIn{GoCode: run.Code, Body: "再发一次"}, uniq("k"))
	wantCode(t, err, "GO_POSTED")
	_, err = a.CreateCustomerPost(ctx, bob, app.CustomerPostIn{GoCode: "nothing1"}, uniq("k"))
	wantCode(t, err, "RUN_NOT_FOUND")
	// changed within 15 minutes: its words; the run stays its card
	_, err = a.EditCustomerPost(ctx, bob, cp.ID, app.CustomerPostIn{Body: "一起拼，12 点到"})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT topic, coalesce(run_id, 0) FROM posts WHERE id=$1`, cp.ID).Scan(&topic, &runID))
	if topic != "run" || runID != run.ID {
		t.Fatalf("edited: topic %q run %d", topic, runID)
	}

	// GC9: closed, the card says so; the posts stay, out of 拼单
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	checked(t, "SJ-S8 截单", o.ID)
	if plazaPost(t, app.PostViewer{}, plaza, "run", out.PostID) != nil || plazaPost(t, app.PostViewer{}, plaza, "run", cp.ID) != nil {
		t.Fatal("a closed run's posts are not under 拼单")
	}
	fp = plazaPost(t, app.PostViewer{CustomerID: ann}, plaza, "", out.PostID)
	if fp == nil || fp.Cards[0].State != "ended" || fp.Cards[0].Run.MyRunNo != 1 {
		t.Fatalf("a closed run's card: %s", toJSON(t, fp))
	}
	_, err = a.CreateCustomerPost(ctx, ann, app.CustomerPostIn{GoCode: run.Code}, uniq("k"))
	wantCode(t, err, "RUN_CLOSED")
	_, err = a.RunToPlaza(ctx, r.branchID, r.owner, run.ID, app.RunPlazaIn{Body: "截单了"}, uniq("k"))
	wantCode(t, err, "RUN_CLOSED")
	// the store's post keeps its run in an edit, closed or not
	noErr(t, a.EditPost(ctx, r.branchID, out.PostID, app.PostIn{Body: "已截单，谢谢大家"}))
	var cards string
	noErr(t, a.DB.QueryRow(ctx, `SELECT cards::text, coalesce(run_id, 0) FROM posts WHERE id=$1`, out.PostID).Scan(&cards, &runID))
	if runID != run.ID || cards != `[{"k": "run", "id": `+itoa(run.ID)+`}]` {
		t.Fatalf("the store's edit: %s, run %d", cards, runID)
	}
}

// GC4: a customer's group order is posted by its starter alone, while its
// link lets people in; the card says nothing of where it goes nor of who
// owes what; one who reads it comes in by its link (FX5).
func TestPlazaCustomerGroupOrder(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	communityRules(t, func(c *app.CommunityRules) { c.PostGapMinutes, c.NewHeld, c.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	p.in(t, g.store, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	plaza := plazaOf(t, g.store)
	for _, c := range []int64{g.ann, g.bob} {
		_, err := a.JoinCommunity(ctx, c, app.CommunityJoin{AgeOK: true, RulesOK: true})
		noErr(t, err)
	}
	v := g.storeStart(t, func(in *app.GOrderIn) { in.Note = "中午一起点" })

	_, err := a.CreateCustomerPost(ctx, g.bob, app.CustomerPostIn{GoCode: v.Code}, uniq("k"))
	wantCode(t, err, "GO_NOT_STARTER")
	cp, err := a.CreateCustomerPost(ctx, g.ann, app.CustomerPostIn{GoCode: v.Code, Body: "谁一起？"}, uniq("k"))
	noErr(t, err)
	var gorder int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(gorder_id, 0) FROM posts WHERE id=$1`, cp.ID).Scan(&gorder))
	if gorder != v.ID {
		t.Fatalf("the post's group order: %d, %d", gorder, v.ID)
	}

	dan, _ := plazaPal(t)
	fp := plazaPost(t, app.PostViewer{CustomerID: dan}, plaza, "run", cp.ID)
	if fp == nil {
		t.Fatal("the group order's post under 拼单")
	}
	c := fp.Cards[0]
	if c.K != "gorder" || c.State != "ok" || c.Code != v.Code || c.GOrder == nil || c.GOrder.Note != "中午一起点" ||
		c.GOrder.ServiceType != "delivery" || c.GOrder.Mine || c.GOrder.Starter || c.GOrder.Due != nil || c.Slug == "" {
		t.Fatalf("the group order's card: %s", toJSON(t, c))
	}
	if js := toJSON(t, c); strings.Contains(js, "Tower") || strings.Contains(js, `"place"`) {
		t.Fatalf("the card tells where it goes: %s", js)
	}
	// Dan comes in by the link on the card
	if goLink(t, c.Code, dan).Seat != "join" {
		t.Fatal("one from the plaza may come in")
	}
	_, err = a.GoJoin(ctx, dan, c.Code, "阿丹", "zh")
	noErr(t, err)

	// the link turned off: the card says so and has no code; out of 拼单
	_, err = a.GroupOrderLink(ctx, g.ann, v.ID, false, "zh")
	noErr(t, err)
	if plazaPost(t, app.PostViewer{}, plaza, "run", cp.ID) != nil {
		t.Fatal("a group order whose link is off is not under 拼单")
	}
	fp = plazaPost(t, app.PostViewer{}, plaza, "", cp.ID)
	if fp == nil || fp.Cards[0].State != "off" || fp.Cards[0].Code != "" {
		t.Fatalf("its link off: %s", toJSON(t, fp))
	}
	_, err = a.CreateCustomerPost(ctx, g.ann, app.CustomerPostIn{GoCode: v.Code, Body: "再来"}, uniq("k"))
	wantCode(t, err, "GORDER_LINK_OFF")
}
