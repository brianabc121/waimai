package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// The opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7).

func guideOf(t *testing.T, out *app.SignupResult) *app.Onboarding {
	t.Helper()
	o, err := need(t).Onboarding(context.Background(), out.BranchID, out.User.ID)
	noErr(t, err)
	return o
}

func stepOf(o *app.Onboarding, key string) app.GuideStep {
	for _, s := range append(slices.Clone(o.Steps), o.More...) {
		if s.Key == key {
			return s
		}
	}
	return app.GuideStep{Key: "none"}
}

func keysOf(steps []app.GuideStep) []string {
	out := []string{}
	for _, s := range steps {
		out = append(out, s.Key)
	}
	return out
}

// addGoods puts n more items on sale.
func addGoods(t *testing.T, branchID int64, n int) []int64 {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	cat, err := a.SaveCategory(ctx, branchID, 0, app.CategoryInput{Name: uniq("c")})
	noErr(t, err)
	ids := []int64{}
	for i := 0; i < n; i++ {
		id, err := a.SaveItem(ctx, branchID, 0, app.ItemInput{CategoryID: cat, Name: fmt.Sprintf("item %d", i), Price: 5000,
			Published: true, DeliveryAvailable: true, PickupAvailable: true})
		noErr(t, err)
		ids = append(ids, id)
	}
	return ids
}

// readyToOpen does every step a store needs before it opens, the way the
// owner would on each page.
func readyToOpen(t *testing.T, branchID int64, goods int) {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET phone='+6621234567' WHERE id=$1`, branchID)
	noErr(t, err)
	noErr(t, a.GuideAck(ctx, branchID, "profile"))
	_, err = a.SaveZone(ctx, branchID, 0, app.ZoneInput{Name: "Near", Fee: 3000, Active: true,
		Polygon: app.Polygon{{13.70, 100.45}, {13.80, 100.45}, {13.80, 100.55}, {13.70, 100.55}}})
	noErr(t, err)
	if goods < app.GuideGoodsNeeded {
		addGoods(t, branchID, app.GuideGoodsNeeded-goods)
	}
	_, err = a.SaveStorePictures(ctx, branchID, app.StorePictures{LogoURL: "/demo/logo.jpg", CoverURL: "/demo/cover.jpg"}, app.Actor{Type: "staff"})
	noErr(t, err)
	noErr(t, a.GuideAck(ctx, branchID, "payments"))
}

func TestOpeningGuide(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	out, item := openSignupStore(t)
	owner := app.Actor{Type: "staff", ID: out.User.ID}

	// a new delivery and pickup store: eight steps, the account already done
	o := guideOf(t, out)
	if want := []string{"account", "profile", "place", "goods", "images", "payments", "try", "open"}; !slices.Equal(keysOf(o.Steps), want) {
		t.Fatalf("steps %v", keysOf(o.Steps))
	}
	if o.Done != 1 || o.Total != 8 || o.Next != "profile" || !o.Pinned || !o.Listed || !o.Preparing || o.Prep == nil || o.Prep.TryToken == "" {
		t.Fatalf("guide %+v", o)
	}
	if !slices.Equal(o.Missing, []string{"profile", "place", "goods", "images", "payments"}) {
		t.Fatalf("missing %v", o.Missing)
	}
	if g := stepOf(o, "goods"); g.Count != 1 || g.Need != 5 || g.Done {
		t.Fatalf("goods %+v", g)
	}
	// a delivery store's next things: staff, riders, an offer, languages. The
	// look of its page, platforms, posts, a group, the kitchen's stations and
	// checklists are 进阶功能 a new store has off: they come once it turns
	// them on (docs/MERCHANT_FEATURES_DESIGN.md GJ14)
	if want := []string{"staff", "rider", "promo", "translate"}; !slices.Equal(keysOf(o.More), want) {
		t.Fatalf("more %v", keysOf(o.More))
	}
	for _, f := range []string{"decor", "platform", "posts", "groups", "kitchen_plus", "checklists"} {
		setFeature(t, out.BranchID, f, true)
	}
	if want := []string{"theme", "staff", "rider", "platforms", "promo", "post", "group", "translate", "kitchen", "checklist"}; !slices.Equal(keysOf(guideOf(t, out).More), want) {
		t.Fatalf("more with the features on %v", keysOf(guideOf(t, out).More))
	}
	// the look: a draft is not a choice yet, publishing it is
	noErr(t, a.SaveThemeDraft(ctx, out.BranchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "teal"}))
	if stepOf(guideOf(t, out), "theme").Done {
		t.Fatal("theme done with a draft only")
	}
	noErr(t, a.PublishTheme(ctx, out.BranchID, 0, "delivery", owner))
	if !stepOf(guideOf(t, out), "theme").Done {
		t.Fatal("theme not done after publishing a look")
	}

	// it cannot open yet, and says what is left
	_, err := a.OpenStore(ctx, out.BranchID, true, owner)
	wantCode(t, err, "STEPS_LEFT")
	var ae *app.Error
	if !errors.As(err, &ae) || fmt.Sprint(ae.Details) != fmt.Sprint(map[string]any{"missing": o.Missing}) {
		t.Fatalf("details %+v", ae)
	}

	// the phone alone is not the step: the owner confirms the details by saving them
	_, err = a.DB.Exec(ctx, `UPDATE branches SET phone='+6621234567' WHERE id=$1`, out.BranchID)
	noErr(t, err)
	if stepOf(guideOf(t, out), "profile").Done {
		t.Fatal("profile done without saving")
	}
	noErr(t, a.GuideAck(ctx, out.BranchID, "profile"))
	noErr(t, a.GuideAck(ctx, out.BranchID, "profile")) // twice is once
	o = guideOf(t, out)
	if !stepOf(o, "profile").Done || o.Done != 2 || o.Next != "place" {
		t.Fatalf("after profile %+v", o)
	}
	wantCode(t, a.GuideAck(ctx, out.BranchID, "goods"), "VALIDATION")

	// later: the step is put off and the next one comes first; it is still required
	noErr(t, a.GuideSkip(ctx, out.BranchID, "place", true))
	o = guideOf(t, out)
	if p := stepOf(o, "place"); !p.Skipped || p.Done || o.Next != "goods" || o.Done != 2 || !slices.Contains(o.Missing, "place") {
		t.Fatalf("skipped place %+v next %s", p, o.Next)
	}
	wantCode(t, a.GuideSkip(ctx, out.BranchID, "open", true), "VALIDATION")

	// the steps follow the data: four more items, then deleting one undoes it
	more := addGoods(t, out.BranchID, 4)
	if g := stepOf(guideOf(t, out), "goods"); !g.Done || g.Count != 5 {
		t.Fatalf("goods %+v", g)
	}
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET archived=true WHERE id=$1`, more[0])
	noErr(t, err)
	if g := stepOf(guideOf(t, out), "goods"); g.Done || g.Count != 4 {
		t.Fatalf("goods after deleting %+v", g)
	}
	_ = item

	// the rest: the steps' own pages
	readyToOpen(t, out.BranchID, 4)
	o = guideOf(t, out)
	if len(o.Missing) != 0 || stepOf(o, "place").Skipped || o.Next != "try" || o.Done != 6 {
		t.Fatalf("ready %+v", o)
	}
	var finished *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT finished_at FROM branch_onboarding WHERE branch_id=$1`, out.BranchID).Scan(&finished))
	if finished == nil {
		t.Fatal("finished_at not set")
	}

	// trying an order: waiting for the owner to accept it, then done
	prep := o.Prep
	customer := newPhone()
	q, err := a.CreateQuote(ctx, out.Slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: more[1], Qty: 1}},
		Try: prep.TryToken}, customer)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, out.Slug, customer, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "试单下单", placed.OrderID)
	if tr := stepOf(guideOf(t, out), "try"); tr.Done || !tr.Waiting {
		t.Fatalf("try %+v", tr)
	}
	_, err = a.Accept(ctx, placed.OrderID, 0, owner)
	noErr(t, err)
	checked(t, "试单接单", placed.OrderID)
	_, err = a.StaffCancel(ctx, placed.OrderID, 0, "试单", owner)
	noErr(t, err)
	checked(t, "试单取消", placed.OrderID)
	o = guideOf(t, out)
	if tr := stepOf(o, "try"); !tr.Done || tr.Waiting || o.Done != 7 || o.Next != "open" {
		t.Fatalf("after trying %+v next %s", tr, o.Next)
	}

	// open: the last step; the guide stays first in the menu for a month
	_, err = a.OpenStore(ctx, out.BranchID, true, owner)
	noErr(t, err)
	o = guideOf(t, out)
	if o.Done != 8 || o.Next != "" || o.Preparing || !o.Pinned || o.Prep.TryToken != "" {
		t.Fatalf("opened %+v", o)
	}
	// folded away it moves under the settings; brought back it is first again
	noErr(t, a.GuideDismiss(ctx, out.BranchID, true))
	if o = guideOf(t, out); o.Pinned || !o.Listed || !o.Dismissed {
		t.Fatalf("dismissed %+v", o)
	}
	noErr(t, a.GuideDismiss(ctx, out.BranchID, false))
	if o = guideOf(t, out); !o.Pinned {
		t.Fatalf("back %+v", o)
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET opened_at = now() - interval '31 days' WHERE id=$1`, out.BranchID)
	noErr(t, err)
	if o = guideOf(t, out); o.Pinned || !o.Listed {
		t.Fatalf("a month on %+v", o)
	}
	// an open store's steps still follow the data
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET archived=true WHERE id=$1`, more[1])
	noErr(t, err)
	if o = guideOf(t, out); stepOf(o, "goods").Done || o.Done != 7 {
		t.Fatalf("open store without items %+v", o)
	}

	// the tips each page shows once per account
	noErr(t, a.GuideSeen(ctx, out.User.ID, "settings"))
	noErr(t, a.GuideSeen(ctx, out.User.ID, "settings"))
	wantCode(t, a.GuideSeen(ctx, out.User.ID, "Bad Page"), "VALIDATION")
	if o = guideOf(t, out); !slices.Equal(o.Seen, []string{"settings"}) {
		t.Fatalf("seen %v", o.Seen)
	}
}

func TestOpeningGuideDineInOnly(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	in := signupInput(signupPhone())
	in.Modes = []string{"dine_in"}
	out := signup(t, in)
	o := guideOf(t, out)
	// the place is only where the store is (chosen when signing up); the tables are a step of their own
	if want := []string{"account", "profile", "place", "goods", "tables", "images", "payments", "try", "open"}; !slices.Equal(keysOf(o.Steps), want) {
		t.Fatalf("steps %v", keysOf(o.Steps))
	}
	if !stepOf(o, "place").Done || o.Done != 2 || o.Total != 9 || !slices.Contains(o.Missing, "tables") {
		t.Fatalf("dine-in guide %+v", o)
	}
	if slices.Contains(keysOf(o.More), "rider") || slices.Contains(keysOf(o.More), "tables") {
		t.Fatalf("more %v", keysOf(o.More))
	}
	_, err := a.SaveTable(ctx, out.BranchID, 0, app.TableInput{Name: "A1", Active: true})
	noErr(t, err)
	if !stepOf(guideOf(t, out), "tables").Done {
		t.Fatal("tables not done")
	}
}

func TestOpeningGuideOldStores(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	// a store open since before the guide has none, and saving its details makes none
	s := newStore(t, true)
	noErr(t, a.GuideAck(ctx, s.branchID, "profile"))
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM branch_onboarding WHERE branch_id=$1`, s.branchID).Scan(&n))
	if n != 0 {
		t.Fatal("an old store got a guide")
	}
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))
	o, err := a.Onboarding(ctx, s.branchID, ownerID)
	noErr(t, err)
	if o.Pinned || o.Listed || o.Preparing {
		t.Fatalf("old store %+v", o)
	}
	// opening an open store needs nothing
	_, err = a.OpenStore(ctx, s.branchID, true, app.Actor{Type: "staff", ID: ownerID})
	noErr(t, err)
}

func TestOpeningReminders(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	out := signup(t, signupInput(signupPhone()))
	old := signup(t, signupInput(signupPhone()))
	// four days ago: the first and the third day's reminders are due (as one)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET created_at = now() - interval '4 days' WHERE id=$1`, out.BranchID)
	noErr(t, err)
	// opened, or more than a month old: nothing
	_, err = a.DB.Exec(ctx, `UPDATE branches SET created_at = now() - interval '40 days' WHERE id=$1`, old.BranchID)
	noErr(t, err)
	_, err = a.RemindPreparing(ctx)
	noErr(t, err)
	var days []int32
	noErr(t, a.DB.QueryRow(ctx, `SELECT reminded FROM branch_onboarding WHERE branch_id=$1`, out.BranchID).Scan(&days))
	if !slices.Equal(days, []int32{1, 3}) {
		t.Fatalf("reminded %v", days)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce((SELECT reminded FROM branch_onboarding WHERE branch_id=$1), '{}')`, old.BranchID).Scan(&days))
	if len(days) != 0 {
		t.Fatalf("an old store reminded %v", days)
	}
	// not twice
	_, err = a.RemindPreparing(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT reminded FROM branch_onboarding WHERE branch_id=$1`, out.BranchID).Scan(&days))
	if !slices.Equal(days, []int32{1, 3}) {
		t.Fatalf("reminded again %v", days)
	}
}

// A store that only sells services has the booking guide
// (docs/BOOKING_DESIGN.md §4.1): a massage shop adds its rooms and beds
// before its services; saving the booking rules confirms them.
func TestOpeningGuideServiceStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	in := signupInput(signupPhone())
	in.Modes, in.BusinessType = []string{"visit"}, "massage"
	out := signup(t, in)
	o := guideOf(t, out)
	// a first post once 店铺动态 is on (GJ14)
	if want := []string{"place", "images", "rooms", "services", "people", "rules", "try", "open"}; !slices.Equal(keysOf(o.Steps), want) {
		t.Fatalf("steps %v", keysOf(o.Steps))
	}
	if !o.Modes.Visit || o.Modes.Goods || !stepOf(o, "place").Done || o.Done != 1 || o.Total != 8 {
		t.Fatalf("service guide %+v", o)
	}
	if want := []string{"images", "rooms", "services", "people", "rules"}; !slices.Equal(o.Missing, want) {
		t.Fatalf("missing %v", o.Missing)
	}
	// no riders nor a kitchen; the look of its page once 店铺装修 is on (GJ14)
	if slices.Contains(keysOf(o.More), "rider") || slices.Contains(keysOf(o.More), "kitchen") || slices.Contains(keysOf(o.More), "theme") {
		t.Fatalf("more %v", keysOf(o.More))
	}
	actor := app.Actor{Type: "staff", ID: out.User.ID}
	for _, what := range []string{"rooms", "services"} {
		n, err := a.AddServiceExamples(ctx, out.BranchID, what, actor)
		noErr(t, err)
		if n == 0 {
			t.Fatalf("no %s added", what)
		}
	}
	_, err := a.SaveServiceStaff(ctx, out.BranchID, 0, app.ServiceStaffInput{Name: "Mali", Online: true}, actor)
	noErr(t, err)
	setup, err := a.BookingSetupOf(ctx, out.BranchID)
	noErr(t, err)
	noErr(t, a.SaveBookingSetup(ctx, out.BranchID, *setup, actor))
	o = guideOf(t, out)
	for _, k := range []string{"rooms", "services", "people", "rules"} {
		if !stepOf(o, k).Done {
			t.Fatalf("%s not done: %+v", k, o.Steps)
		}
	}
	if want := []string{"images"}; !slices.Equal(o.Missing, want) {
		t.Fatalf("missing %v", o.Missing)
	}

	// a hair salon has no rooms; a store that sells goods too keeps the goods guide
	in = signupInput(signupPhone())
	in.Modes, in.BusinessType = []string{"visit"}, "hair"
	if keys := keysOf(guideOf(t, signup(t, in)).Steps); slices.Contains(keys, "rooms") || !slices.Contains(keys, "services") {
		t.Fatalf("hair steps %v", keys)
	}
	in = signupInput(signupPhone())
	in.Modes = []string{"pickup", "visit"}
	o = guideOf(t, signup(t, in))
	if !slices.Contains(keysOf(o.Steps), "goods") || !slices.Contains(keysOf(o.More), "services") || !slices.Contains(keysOf(o.More), "rules") {
		t.Fatalf("goods and services %v / %v", keysOf(o.Steps), keysOf(o.More))
	}
}

// The fourth batch's industries (docs/SERVICE_DESIGN.md §4): a billiard hall
// books tables, nobody, so its guide asks for no people; its example tables
// come with their time price and the service that books them, named in the
// store's language. A car wash starts with its questions about the car and
// its option templates.
func TestOpeningGuideVenueAndCar(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	in := signupInput(signupPhone())
	in.Modes, in.BusinessType = []string{"visit"}, "venue"
	out := signup(t, in)
	o := guideOf(t, out)
	if want := []string{"place", "images", "rooms", "services", "rules", "try", "open"}; !slices.Equal(keysOf(o.Steps), want) {
		t.Fatalf("venue steps %v", keysOf(o.Steps))
	}
	actor := app.Actor{Type: "staff", ID: out.User.ID}
	n, err := a.AddServiceExamples(ctx, out.BranchID, "rooms", actor)
	noErr(t, err)
	board, err := a.VenueBoardOf(ctx, out.BranchID)
	noErr(t, err)
	if n != 2 || len(board.Kinds) != 2 {
		t.Fatalf("added %d, board %+v", n, board)
	}
	pool, karaoke := board.Kinds[0], board.Kinds[1]
	if pool.Name != "Billiard table" || len(pool.Tables) != 6 || pool.Plan.BlockMin != 30 || pool.Plan.Price != 9000 ||
		pool.Plan.PeakPrice != 12000 || pool.Plan.GraceMin != 5 || len(pool.Plan.Peaks) != 1 ||
		karaoke.Name != "Small karaoke room" || len(karaoke.Tables) != 3 || karaoke.Tables[0].Name != "K1" ||
		karaoke.Plan.BlockMin != 60 || karaoke.Plan.MinBlocks != 2 || karaoke.Plan.Label != "Room fee" || karaoke.Plan.LabelEn != "" {
		t.Fatalf("example tables %+v / %+v", pool, karaoke)
	}
	var cats []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(DISTINCT c.name) FROM menu_items i JOIN menu_categories c ON c.id = i.category_id
		WHERE i.branch_id=$1 AND i.book_shape='timed'`, out.BranchID).Scan(&cats))
	if !slices.Equal(cats, []string{"Tables"}) {
		t.Fatalf("categories %v", cats)
	}
	if o := guideOf(t, out); !stepOf(o, "rooms").Done || !stepOf(o, "services").Done {
		t.Fatalf("venue guide %+v", o.Steps)
	}
	// again: nothing more
	n, err = a.AddServiceExamples(ctx, out.BranchID, "rooms", actor)
	noErr(t, err)
	var services int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE branch_id=$1 AND book_shape='timed'`, out.BranchID).Scan(&services))
	if n != 0 || services != 2 {
		t.Fatalf("again %d, %d services", n, services)
	}

	in = signupInput(signupPhone())
	in.Modes, in.BusinessType, in.Lang = []string{"visit"}, "car", "zh"
	out = signup(t, in)
	forms, err := a.ProfileForms(ctx, out.BranchID)
	noErr(t, err)
	i := slices.IndexFunc(forms, func(f app.ProfileForm) bool { return f.Subject == "car" })
	if i < 0 || !forms[i].On || forms[i].Questions[0].Text != "车牌" {
		t.Fatalf("car forms %+v", forms)
	}
	actor = app.Actor{Type: "staff", ID: out.User.ID}
	for what, want := range map[string]int{"rooms": 1, "services": 2} {
		n, err := a.AddServiceExamples(ctx, out.BranchID, what, actor)
		noErr(t, err)
		if n != want {
			t.Fatalf("car %s: %d", what, n)
		}
	}
	var tpl int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_item_option_templates x JOIN menu_items i ON i.id = x.item_id
		WHERE i.branch_id=$1 AND i.name='普洗'`, out.BranchID).Scan(&tpl))
	if tpl < 2 {
		t.Fatalf("basic wash templates %d", tpl)
	}
	if keys := keysOf(guideOf(t, out).Steps); !slices.Contains(keys, "people") || !slices.Contains(keys, "rooms") {
		t.Fatalf("car steps %v", keys)
	}
}

// A parcel forwarder that signed up (docs/PARCEL_DESIGN.md §5.1) has its own
// guide: where it is, its pictures, a warehouse in China, a line, a pickup
// point or a delivery area; a shipment asked for is the try. It starts with
// the trade's extras switched off, and opens once the five are done.
func TestOpeningGuideParcelStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	in := signupInput(signupPhone())
	in.Modes, in.BusinessType = []string{"parcel"}, "parcel"
	out := signup(t, in)
	o := guideOf(t, out)
	if want := []string{"place", "images", "warehouse", "lines", "handover", "check", "try", "open"}; !slices.Equal(keysOf(o.Steps), want) {
		t.Fatalf("steps %v", keysOf(o.Steps))
	}
	if !o.Modes.Parcel || o.Modes.Goods || o.Modes.Visit || !stepOf(o, "place").Done {
		t.Fatalf("parcel guide %+v", o)
	}
	if want := []string{"images", "warehouse", "lines", "handover"}; !slices.Equal(o.Missing, want) {
		t.Fatalf("missing %v", o.Missing)
	}
	// no riders nor a kitchen; the look of its page once 店铺装修 is on (GJ14)
	if slices.Contains(keysOf(o.More), "rider") || slices.Contains(keysOf(o.More), "kitchen") || slices.Contains(keysOf(o.More), "theme") {
		t.Fatalf("more %v", keysOf(o.More))
	}
	owner := app.Actor{Type: "staff", ID: out.User.ID}
	_, err := a.OpenStore(ctx, out.BranchID, true, owner)
	wantCode(t, err, "STEPS_LEFT")
	extras, err := a.ParcelExtras(ctx, out.BranchID)
	noErr(t, err)
	// 退回卖家 is not an extra but a shipment of its own (§4.9)
	if len(extras) != 4 || extras[0].Active || extras[0].Price != 0 {
		t.Fatalf("starter extras %+v", extras)
	}

	w, err := a.SaveParcelWarehouse(ctx, out.BranchID, 0, app.ParcelWarehouse{Name: "义乌仓", Phone: "13800000000",
		Region: "浙江省金华市义乌市", Address: "国际商贸城 1 号", Active: true}, owner)
	noErr(t, err)
	_, err = a.SaveParcelLine(ctx, out.BranchID, 0, app.ParcelLine{WarehouseID: w.ID, Name: "空运普货", Mode: "air", DaysMin: 5, DaysMax: 8,
		Customs: "包税清关", Goods: []string{"general"}, Plan: pricing.LinePlan{Calc: pricing.CalcFirstExtra, Divisor: 6000, StepG: 500, MinG: 1000,
			FirstG: 1000, FirstPrice: 30000, ExtraG: 500, ExtraPrice: 12000}, Active: true}, owner)
	noErr(t, err)
	_, err = a.SaveParcelPoint(ctx, out.BranchID, 0, app.ParcelPoint{Name: "店里自提", Address: "1 Sukhumvit", KeepDays: 7, Active: true}, owner)
	noErr(t, err)
	_, err = a.SaveStorePictures(ctx, out.BranchID, app.StorePictures{LogoURL: "/demo/logo.jpg", CoverURL: "/demo/cover.jpg"}, app.Actor{Type: "staff"})
	noErr(t, err)
	o = guideOf(t, out)
	if len(o.Missing) != 0 || stepOf(o, "try").Done {
		t.Fatalf("all done but the try: missing %v %+v", o.Missing, o.Steps)
	}
	// the platform's check: not needed to open, waiting once sent, done once verified
	if c := stepOf(o, "check"); c.Done || c.Waiting || c.Required {
		t.Fatalf("check before %+v", c)
	}
	_, err = a.OpenStore(ctx, out.BranchID, true, owner)
	noErr(t, err)
	needs, err := a.StoreLicences(ctx, out.BranchID)
	noErr(t, err)
	var rule int64
	for _, n := range needs {
		if n.Rule.Industry == "parcel" {
			rule = n.Rule.ID
		}
	}
	lic, err := a.SubmitLicence(ctx, out.BranchID, rule, app.LicenceInput{Answers: map[string]string{"reg": "91330782MA2", "warehouse": "义乌国际商贸城 1 号",
		"contact": "陈先生 13800000000"}}, &app.Upload{Data: smallJPEG(t)}, owner)
	noErr(t, err)
	if c := stepOf(guideOf(t, out), "check"); c.Done || !c.Waiting {
		t.Fatalf("check sent %+v", c)
	}
	noErr(t, a.ReviewLicence(ctx, lic.ID, "verified", "", adminActor(t)))
	if c := stepOf(guideOf(t, out), "check"); !c.Done || c.Waiting {
		t.Fatalf("check verified %+v", c)
	}
}
