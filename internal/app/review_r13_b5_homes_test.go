package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 5: homes that people list (docs/HOMES_DESIGN.md).
// Prices are only shown, never paid (§17.7).

// setHouse changes a home's row as days gone by would.
func setHouse(t *testing.T, code, set string, args ...any) {
	t.Helper()
	tag, err := testApp.DB.Exec(context.Background(), `UPDATE house_listings SET `+set+` WHERE code=$1`, append([]any{code}, args...)...)
	noErr(t, err)
	if tag.RowsAffected() != 1 {
		t.Fatalf("no home %s", code)
	}
}

// moreHomes puts n homes like one in its city, each with its price, and
// takes them away after the test. Their codes count up: 2,100 of them drawn
// at random had two alike once in some 120 runs.
func moreHomes(t *testing.T, code string, n int, price, firstAgo string) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `INSERT INTO house_listings SELECT (jsonb_populate_record(h, jsonb_build_object('id', nextval(pg_get_serial_sequence('house_listings', 'id')),
			'code', 'Z' || lpad(upper(to_hex(h.id % 4096 * 65536 + g)), 7, '0'), 'price', `+price+`, 'house_key', h.house_key || g, 'title', 'many of ' || h.code,
			'building_id', null, 'idem_key', '', 'first_published_at', now() - `+firstAgo+`))).* FROM house_listings h, generate_series(1, $2) g WHERE h.code=$1`, code, n)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM house_listings WHERE title = 'many of ' || $1`, code)
	})
}

// B51a-1, F26a-2: the day one may move in gone by, its owner changes the
// price all the same; another day gone by is turned back. The price is in the
// money the form showed.
func TestR13B5HomeDayGoneBy(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	setHouse(t, home.Code, `move_in = current_date - 9`)
	in, err := a.MyHouseOf(ctx, owner, home.Code)
	noErr(t, err)
	if want := time.Now().UTC().AddDate(0, 0, -9).Format(time.DateOnly); in.MoveIn != want {
		t.Fatalf("the form has the day there was: %s, not %s", in.MoveIn, want)
	}
	in.Price, in.NotesOK = 3500000, true
	_, err = a.EditHouse(ctx, owner, home.Code, *in)
	noErr(t, err)
	in.MoveIn = time.Now().AddDate(0, 0, -5).Format(time.DateOnly)
	_, err = a.EditHouse(ctx, owner, home.Code, *in)
	wantCode(t, err, "VALIDATION")

	in.MoveIn, in.Currency = "", "XXX"
	_, err = a.EditHouse(ctx, owner, home.Code, *in)
	wantCode(t, err, "HOUSE_CURRENCY")
	noErr(t, a.DB.QueryRow(ctx, `SELECT currency FROM house_listings WHERE code=$1`, home.Code).Scan(&in.Currency))
	_, err = a.EditHouse(ctx, owner, home.Code, *in)
	noErr(t, err)

	// a size that rounds to nothing is no size (B51a-9)
	tiny := h.homeIn(t, owner)
	tiny.SizeSqm = 0.04
	_, err = a.CreateHouse(ctx, owner, tiny, uniq("k"))
	wantCode(t, err, "VALIDATION")
}

// B51a-3, B51a-8: a home let half a year ago is a new one when it is listed
// again, whenever its old row was tidied away; one off the list for ten days
// keeps the day it first went out. One that ran out does not come back beside
// the same home listed again.
func TestR13B5HomeListedAgain(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	firstOut := func(code string) (d time.Duration) {
		var at time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT first_published_at FROM house_listings WHERE code=$1`, code).Scan(&at))
		return time.Since(at)
	}
	again := func(in app.HouseIn) string {
		in.Photos = h.homeIn(t, owner).Photos
		return h.listHome(t, owner, in).Code
	}
	in := h.homeIn(t, owner)
	let := h.listHome(t, owner, in).Code
	noErr(t, a.SetHousePhase(ctx, owner, let, app.HousePhaseIn{Phase: "done"}))
	setHouse(t, let, `first_published_at = now() - interval '200 days', done_at = now() - interval '180 days', ended_at = now() - interval '180 days'`)
	noErr(t, a.DeleteHouse(ctx, owner, let))
	if d := firstOut(again(in)); d > time.Hour {
		t.Fatalf("let half a year ago, a new home: first out %v ago", d)
	}

	in = h.homeIn(t, owner)
	off := h.listHome(t, owner, in).Code
	noErr(t, a.SetHousePhase(ctx, owner, off, app.HousePhaseIn{Phase: "off"}))
	setHouse(t, off, `first_published_at = now() - interval '40 days', ended_at = now() - interval '10 days'`)
	if d := firstOut(again(in)); d < 39*24*time.Hour {
		t.Fatalf("off the list for ten days: first out %v ago", d)
	}

	in = h.homeIn(t, owner)
	old := h.listHome(t, owner, in).Code
	setHouse(t, old, `phase = 'expired', expires_at = now() - interval '1 day', ended_at = now() - interval '1 day'`)
	b := again(in)
	wantCode(t, a.RenewHouse(ctx, owner, old), "HOUSE_REPEAT")
	noErr(t, a.SetHousePhase(ctx, owner, b, app.HousePhaseIn{Phase: "off"}))
	noErr(t, a.RenewHouse(ctx, owner, old))
}

// B51a-6, B51a-7: what a lister says they do not take is no offer of it, and
// a day, a price from and to, or a number at the end of one line and the
// start of the next are no phone; what is offered, and a phone, are found.
func TestR13B5HomeWords(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	for _, intro := range []string{"只做长租，不接日租，不收看房费，不限国籍。", "2027-01-15 起可入住，月租 25000-28000。", "52平，朝东。"} {
		in := h.homeIn(t, owner)
		in.Title, in.Intro = "月租25000 "+word(""), intro
		if out := h.listHome(t, owner, in); out.Status != "published" {
			t.Fatalf("%q: %+v", intro, out)
		}
	}
	for intro, code := range map[string]string{"可以日租，拎包入住。": "HOUSE_BANNED", "打 0917 123 4567 看房": "CONTACT_FOUND"} {
		in := h.homeIn(t, owner)
		in.Intro = intro
		_, err := a.CreateHouse(ctx, owner, in, uniq("k"))
		wantCode(t, err, code)
	}
}

// B51a-10: the middle price is of all the homes alike, not of the 500
// cheapest. 1,000 homes at ₱10,010, 10,020 … 20,000: the middle is ₱15,005,
// and ₱7,000 (47% of it) is looked at first. Of the 500 cheapest the middle
// is ₱12,505, of which it is 56%.
func TestR13B5HomeMiddlePrice(t *testing.T) {
	need(t)
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay, r.LowPct, r.LowMin = 20, 50, 5 })
	owner := h.lister(t)
	in := h.homeIn(t, owner)
	in.Price = 1500000
	first := h.listHome(t, owner, in)
	setHouse(t, first.Code, `created_at = now() - interval '100 days'`)
	moreHomes(t, first.Code, 1000, `1000000 + g * 1000`, `interval '1 day'`)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE house_listings SET created_at = now() - interval '1 day' WHERE title = 'many of ' || $1`, first.Code)
	noErr(t, err)
	other := h.lister(t)
	bait := h.homeIn(t, other)
	bait.Price = 700000
	if out := h.listHome(t, other, bait); out.Status != "pending" || !slices.Contains(out.Flags, "low_price") {
		t.Fatalf("₱7,000 where the middle is ₱15,005: %+v", out)
	}
}

// B51a-15: by price, the cheapest of all the city's homes comes first, not of
// the 2,000 newest.
func TestR13B5HomeCheapestOfAll(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	owner := h.lister(t)
	cheap := h.homeIn(t, owner)
	cheap.Price = 900000
	low := h.listHome(t, owner, cheap)
	setHouse(t, low.Code, `first_published_at = now() - interval '60 days'`)
	other := h.lister(t)
	dear := h.listHome(t, other, h.homeIn(t, other))
	moreHomes(t, dear.Code, 2100, `2000000 + g`, `interval '1 day'`)
	page, err := a.Houses(ctx, app.HouseQuery{PlazaID: housePlaza(t, low.Code), Sort: "price_asc"})
	noErr(t, err)
	if len(page.Homes) == 0 || page.Homes[0].Code != low.Code {
		t.Fatalf("the cheapest first: %+v", page.Homes[0])
	}
}

// B51a-11, B51a-12: put back by the platform, a home's conversations go on;
// passed after its days ran out in the queue, it is up.
func TestR13B5HomePutBack(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner, asker := h.lister(t), h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	talk, err := a.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "还在吗"})
	noErr(t, err)
	id, _, _ := houseRow(t, home.Code)
	closes := func() (at *time.Time) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT closes_at FROM deal_threads WHERE id=$1`, talk.ID).Scan(&at))
		return at
	}
	noErr(t, a.ReportHire(ctx, app.Reporter{CustomerID: asker}, app.ReportIn{Kind: "house", ID: id, Reason: "fake"}))
	decideLast(t, "house", id, app.DecideIn{Decision: "remove", Rule: 3})
	if closes() == nil {
		t.Fatal("taken down, its conversation ends")
	}
	var act int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE target_kind='house' AND target_id=$1 ORDER BY id DESC LIMIT 1`, id).Scan(&act))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: owner}, act, app.AppealIn{Text: "房子是真的，可以来看"}))
	noErr(t, a.DecideAppeal(ctx, adminActor(t), act, app.AppealDecision{Overturn: true, Note: "看过了"}))
	if _, status, _ := houseRow(t, home.Code); status != "published" {
		t.Fatalf("put back: %s", status)
	}
	if at := closes(); at != nil {
		t.Fatalf("up again, its conversation still ends %v", at)
	}

	in := h.homeIn(t, owner)
	in.Intro = "看房前先交 2000 定金锁房"
	held := h.listHome(t, owner, in)
	setHouse(t, held.Code, `expires_at = now() - interval '1 minute'`)
	_, err = a.HouseSweep(ctx)
	noErr(t, err)
	hid, _, _ := houseRow(t, held.Code)
	decideLast(t, "house", hid, app.DecideIn{Decision: "keep"})
	if _, status, phase := houseRow(t, held.Code); status != "published" || phase != "open" {
		t.Fatalf("passed: %s %s", status, phase)
	}
	page, err := a.HouseOf(ctx, held.Code, asker, nil, "zh")
	noErr(t, err)
	if page.Phase != "open" {
		t.Fatalf("its page says %s", page.Phase)
	}
}

// B51a-14: homes stopped from a person's page, put right on appeal: they are
// not looked at first for it any more.
func TestR13B5HomeStopTakenBack(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	owner := h.lister(t)
	noErr(t, a.HouseOffCustomer(ctx, adminActor(t), owner, app.MuteIn{Days: 7, Rule: 3, Note: "假房源"}))
	var act int64
	var strikes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT max(id) FROM moderation_actions WHERE customer_id=$1 AND kind='house_off'),
		(SELECT strikes FROM community_profiles WHERE customer_id=$1)`, owner).Scan(&act, &strikes))
	if strikes != 1 {
		t.Fatalf("stopped: %d strikes", strikes)
	}
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: owner}, act, app.AppealIn{Text: "弄错人了，房子是我的"}))
	noErr(t, a.DecideAppeal(ctx, adminActor(t), act, app.AppealDecision{Overturn: true, Note: "弄错了"}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT strikes FROM community_profiles WHERE customer_id=$1`, owner).Scan(&strikes))
	if out := h.listHome(t, owner, h.homeIn(t, owner)); strikes != 0 || slices.Contains(out.Flags, "struck") {
		t.Fatalf("taken back: %d strikes, %+v", strikes, out)
	}
}

// ---- 约看房 ----

func viewingState(t *testing.T, id int64) (state, card string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT v.state, coalesce(m.data->>'state', '') FROM house_viewings v LEFT JOIN deal_messages m ON m.id = v.message_id
		WHERE v.id=$1`, id).Scan(&state, &card))
	return state, card
}

// B51c-2: its hour gone by, a visit agreed on is not taken back, by either
// side; what the visitor says of it counts.
func TestR13B5VisitNotTakenBack(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	owner, who := h.lister(t), h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	vid, _ := h.visit(t, owner, who, home.Code, 3*time.Hour)
	for _, p := range []int64{owner, who} {
		wantCode(t, a.AnswerHouseViewing(ctx, app.DealParty{CustomerID: p}, vid, app.HouseViewingAnswer{Do: "cancel", Note: "有事"}), "HOUSE_VIEWING_PAST")
	}
	// five reports made today, and what the visit showed is reported all the same (B51c-19)
	for range 5 {
		o := h.lister(t)
		x := h.listHome(t, o, h.homeIn(t, o))
		id, _, _ := houseRow(t, x.Code)
		noErr(t, a.ReportHire(ctx, app.Reporter{CustomerID: who}, app.ReportIn{Kind: "house", ID: id, Reason: "other"}))
	}
	noErr(t, a.SayHouseViewing(ctx, who, vid, app.HouseSaid{Answer: "pay_first"}))
	id, _, _ := houseRow(t, home.Code)
	var reports int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM content_reports WHERE target_kind='house' AND target_id=$1 AND customer_id=$2`, id, who).Scan(&reports))
	if reports != 1 {
		t.Fatalf("money asked first: %d reports", reports)
	}
	// what they said goes with their account, and the count on the home with it (B51c-26)
	_, err := a.DB.Exec(ctx, `DELETE FROM house_feedback WHERE viewing_id=$1`, vid)
	noErr(t, err)
	var bad int
	noErr(t, a.DB.QueryRow(ctx, `SELECT seen_bad FROM house_listings WHERE id=$1`, id).Scan(&bad))
	if bad != 0 {
		t.Fatalf("nobody left who said it: %d", bad)
	}
}

// B51c-7: the last of the most at once, asked again after a lost answer, is
// answered as it was; another ask is one too many.
func TestR13B5VisitAskedTwice(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.ViewingsOpen = 1 })
	owner, who := h.lister(t), h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	in := app.HouseViewingIn{At: time.Now().Add(26 * time.Hour), People: 1, ClientID: uniq("v")}
	one, err := a.AskHouseViewing(ctx, who, home.Code, in)
	noErr(t, err)
	two, err := a.AskHouseViewing(ctx, who, home.Code, in)
	noErr(t, err)
	if one.ID != two.ID || one.SentDeal.ID != two.SentDeal.ID {
		t.Fatalf("asked again: %+v, then %+v", one, two)
	}
	o2 := h.lister(t)
	other := h.listHome(t, o2, h.homeIn(t, o2))
	in.ClientID = uniq("v")
	_, err = a.AskHouseViewing(ctx, who, other.Code, in)
	wantCode(t, err, "DAILY_LIMIT")
}

// B51c-8: a home let or taken down calls its visits off: whoever agreed on
// one is told not to go, once, and is not reminded; one gone by stays.
func TestR13B5VisitsOfAHomeGone(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner, went, agreed, asked := h.lister(t), h.lister(t), h.lister(t), h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	past, _ := h.visit(t, owner, went, home.Code, 3*time.Hour)
	soon, _ := h.visit(t, owner, agreed, home.Code, -90*time.Minute) // in an hour and a half
	_, err := a.AskHouseViewing(ctx, asked, home.Code, app.HouseViewingIn{At: time.Now().Add(50 * time.Hour), People: 1})
	noErr(t, err)
	noErr(t, a.SetHousePhase(ctx, owner, home.Code, app.HousePhaseIn{Phase: "done"}))
	if s, c := viewingState(t, soon); s != "cancelled" || c != "ended" {
		t.Fatalf("let, the visit is %s, its card %s", s, c)
	}
	if s, _ := viewingState(t, past); s != "confirmed" {
		t.Fatalf("a visit gone by is %s", s)
	}
	for range 2 {
		_, err = a.HouseSweep(ctx)
		noErr(t, err)
	}
	if off, soonN := toldKey(t, agreed, "homes.viewing_off"), toldKey(t, agreed, "homes.viewing_soon"); off != 1 || soonN != 0 {
		t.Fatalf("told it is off %d times, reminded %d", off, soonN)
	}
	if toldKey(t, asked, "homes.viewing_off") != 0 {
		t.Fatal("one not agreed on is told not to go")
	}
}

// B51c-9: a store hears of its visits: two hours before, and after, whether
// they came; and that its home was put away.
func TestR13B5StoreHearsOfVisits(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.NewDay = 0, 20 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	home, err := a.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	who := h.lister(t)
	out, err := a.AskHouseViewing(ctx, who, home.Code, app.HouseViewingIn{At: time.Now().Add(26 * time.Hour), People: 1})
	noErr(t, err)
	var vid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM house_viewings WHERE thread_id=$1`, out.ID).Scan(&vid))
	noErr(t, a.AnswerHouseViewing(ctx, app.DealParty{BranchID: bid, UserID: owner}, vid, app.HouseViewingAnswer{Do: "confirm"}))
	notes := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='community_store_note' AND (payload->>'branch_id')::bigint=$1`, bid).Scan(&n))
		return n
	}
	was := notes()
	for i, at := range []string{`now() + interval '90 minutes'`, `now() - interval '3 hours'`} {
		_, err = a.DB.Exec(ctx, `UPDATE house_viewings SET at = `+at+` WHERE id=$1`, vid)
		noErr(t, err)
		for range 2 {
			_, err = a.HouseSweep(ctx)
			noErr(t, err)
		}
		if n := notes() - was; n != i+1 {
			t.Fatalf("at %s the store has %d notes", at, n)
		}
	}
	setHouse(t, home.Code, `said_gone_at = now() - interval '30 days'`)
	_, err = a.HouseSweep(ctx)
	noErr(t, err)
	if _, status, _ := houseRow(t, home.Code); status != "folded" || notes()-was != 3 {
		t.Fatalf("put away (%s), the store has %d notes", status, notes()-was)
	}
	// the coming first, then the latest gone by (F26b-16)
	w2, w3 := h.lister(t), h.lister(t)
	setHouse(t, home.Code, `said_gone_at = NULL, status = 'published'`)
	for _, w := range []int64{w2, w3} {
		_, err = a.AskHouseViewing(ctx, w, home.Code, app.HouseViewingIn{At: time.Now().Add(26 * time.Hour), People: 1})
		noErr(t, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE house_viewings SET at = now() - interval '1 hour', state='confirmed' WHERE customer_id=$1`, w2)
	noErr(t, err)
	list, err := a.StoreHouseViewings(ctx, bid, 0)
	noErr(t, err)
	if len(list) != 3 || !list[0].At.After(time.Now()) || !list[1].At.After(list[2].At) {
		t.Fatalf("the store's visits: %v %v %v", list[0].At, list[1].At, list[2].At)
	}
}

// ---- 求租求购 and 找房提醒 ----

// B51c-10, B51c-11: a want of five bedrooms is not told of a home of three;
// its city gone, its page is empty and not an error. B51c-15: what listers
// send to it is not counted as conversations its owner began.
func TestR13B5WantBedsAndChats(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay, r.ChatsDay, r.ChatsNew = 20, 1, 1 })
	owner, wanter := h.lister(t), h.lister(t)
	three := h.homeIn(t, owner)
	three.Beds = 3
	small := h.listHome(t, owner, three)
	big := h.homeIn(t, owner)
	big.Beds = 5
	fits := h.listHome(t, owner, big)
	plaza := housePlaza(t, small.Code)
	in, five := h.wantIn(plaza), 5
	in.Beds = &five
	want, err := a.CreateHouseWant(ctx, wanter, in)
	noErr(t, err)
	homes, err := a.HouseFitWant(ctx, wanter, want.Code)
	noErr(t, err)
	if !hasHouse(homes, fits.Code) || hasHouse(homes, small.Code) {
		t.Fatalf("five bedrooms wanted: %d homes", len(homes))
	}
	_, err = a.AnswerHouseWant(ctx, app.HouseByCustomer(owner), want.Code, app.HouseWantAnswer{Home: fits.Code, Body: "五房的，来看看", ClientID: uniq("w")})
	noErr(t, err)
	_, err = a.StartHouseDeal(ctx, wanter, small.Code, app.DealIn{Body: "还在吗"})
	noErr(t, err)

	_, err = a.DB.Exec(ctx, `UPDATE house_wants SET plaza_id=NULL WHERE code=$1`, want.Code)
	noErr(t, err)
	if homes, err = a.HouseFitWant(ctx, wanter, want.Code); err != nil || len(homes) != 0 {
		t.Fatalf("its city gone: %v, %d homes", err, len(homes))
	}
}

// B51c-4, B51c-17, B51c-18: a kept search past the first 500, none of which
// anything fits, is told of all its new homes (22, not a page of 20), and its
// list goes on saying they are new until it is opened. What was looked
// through is not looked through again.
func TestR13B5SearchesAllTold(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner, seeker := h.lister(t), h.lister(t)
	first := h.listHome(t, owner, h.homeIn(t, owner))
	plaza := housePlaza(t, first.Code)
	// 510 searches nothing fits, before the seeker's
	_, err := a.DB.Exec(ctx, `INSERT INTO house_alerts (customer_id, plaza_id, query, name, seen_at, looked_at)
		SELECT $1, $2, '{"tab":"rent","max_price":1}', 'nothing', now() - interval '1 hour', now() - interval '1 hour' FROM generate_series(1, 510)`, owner, plaza)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM house_alerts WHERE customer_id=$1`, owner)
	})
	kept, err := a.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: plaza, Query: app.HouseAlertQuery{MaxPrice: 4000000}})
	noErr(t, err)
	time.Sleep(10 * time.Millisecond)
	moreHomes(t, first.Code, 22, `3000000 + g`, `interval '0'`)
	day := time.Now()
	for app.HouseQuietAt(day, h.p.cc, h.p.lat, h.p.lng) {
		day = day.Add(time.Hour)
	}
	for range 2 {
		_, err = a.HouseAlertRoundAt(ctx, day)
		noErr(t, err)
	}
	var n string
	noErr(t, a.DB.QueryRow(ctx, `SELECT string_agg(msg_args->>'n', ',') FROM customer_messages WHERE customer_id=$1 AND msg_key='homes.alert'`, seeker).Scan(&n))
	if n != "22" {
		t.Fatalf("told of %s new homes, not of 22 once", n)
	}
	list, err := a.HouseSearches(ctx, seeker)
	noErr(t, err)
	if len(list) != 1 || list[0].New != 22 {
		t.Fatalf("not opened yet: %+v", *list[0])
	}
	noErr(t, a.SeeHouseSearch(ctx, seeker, kept.ID))
	if list, err = a.HouseSearches(ctx, seeker); err != nil || list[0].New != 0 {
		t.Fatalf("opened: %v %+v", err, *list[0])
	}
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM house_alerts a WHERE a.customer_id=$1 AND EXISTS (SELECT 1 FROM house_listings h
		WHERE h.country_code=$2 AND h.status='published' AND h.first_published_at > greatest(a.seen_at, a.looked_at))`, owner, h.p.cc).Scan(&left))
	if left != 0 {
		t.Fatalf("%d searches nothing fits are read again every round", left)
	}
}
