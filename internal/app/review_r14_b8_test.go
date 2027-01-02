package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The eighth batch of review 1184f67 (docs/reviews/R14-1184f67.md §7.8): the
// stores' ads, the plaza, the riders. TG-S34 is worked by hand in
// docs/PRICING_CHECK.md.

// TG-S34 (TG40; B50a-4): the day goes on by the highest bid the plan is shown
// at; a word the platform refused is not one.
//
//	budget ₱100.00, nearby ₱3.00, the word refused ₱50.00
//	33 clicks at ₱3.00 = 99.00; the next, 102.00 > 100.00: not charged, stopped
//	raised to ₱101.00: 99.00 + 3.00 = 102.00 > 101.00, stopped still
//	raised to ₱102.00: 102.00 ≤ 102.00, it goes on, and one more makes 102.00
func TestR14TgDayGoesOnByTheBidsShown(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 50000)
	word := uniq("酸菜鱼")
	set := func(step string, budget int64, stopped bool) {
		t.Helper()
		_, err := a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: budget, NearbyBid: 300,
			Words: []app.TgWordInput{{Term: word, Bid: 5000}}})
		noErr(t, err)
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1`, s.brand).Scan(&s.plan))
		if _, _, got := s.day(t); got != stopped {
			t.Fatalf("TG-S34 %s: stopped %v, want %v", step, got, stopped)
		}
	}
	set("begins", 10000, false)
	var term string
	noErr(t, a.DB.QueryRow(ctx, `SELECT term FROM tg_bids WHERE plan_id = $1 AND kind = 'search'`, s.plan).Scan(&term))
	tamper(t, `INSERT INTO tg_word_looks (plan_id, term, status) VALUES ($1, $2, 'refused')`, s.plan, term)
	tamper(t, `UPDATE tg_bids SET status = 'refused', why = 'platform' WHERE plan_id = $1 AND term = $2`, s.plan, term)
	for range 33 {
		if r := tgClick(t, s.token(300, 300, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("TG-S34 a click of 3.00: %+v", r)
		}
	}
	if r := tgClick(t, s.token(300, 300, 0), app.TgClickInput{}); r.Charged {
		t.Fatalf("TG-S34 99.00 + 3.00 over 100.00: %+v", r)
	}
	if spent, n, stopped := s.day(t); spent != 9900 || n != 33 || !stopped {
		t.Fatalf("TG-S34 the day: %d in %d, stopped %v", spent, n, stopped)
	}
	set("raised, not by one click", 10100, true)
	set("raised enough", 10200, false)
	if r := tgClick(t, s.token(300, 300, 0), app.TgClickInput{}); !r.Charged {
		t.Fatalf("TG-S34 99.00 + 3.00 of 102.00: %+v", r)
	}
	if spent, n, _ := s.day(t); spent != 10200 || n != 34 {
		t.Fatalf("TG-S34 at the end: %d in %d, hand-worked 102.00 in 34", spent, n)
	}
	walletClean(t)
}

// B50a-6: a sixth report from one network does not count, and who sends it is
// not told to have reported the ad before.
func TestR14TgReportFromAFullNetwork(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	ip := fmt.Sprintf("198.51.%d.%d", 1+seq.Add(1)%250, 1+seq.Add(1)%250)
	report := func(dev string) error {
		return a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 0), Reason: "misleading", Detail: "x", Device: dev, IP: ip})
	}
	first := uniq("dev")
	noErr(t, report(first))
	wantCode(t, report(first), "TG_REPORTED")
	for range 5 {
		noErr(t, report(uniq("dev")))
	}
	if n := countOf(t, `SELECT count(*) FROM tg_reports WHERE plan_id = $1`, s.plan); n != 5 {
		t.Fatalf("%d reports of one network count, want 5", n)
	}
}

// B50a-7: a home picked long ago, with 200 newer ones, is in the table, not
// among those that are gone.
func TestR14TgPickedBehindTheNewest(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	g := h.tgAgency(t, 0.001, 50000)
	old, id := g.home(t, h, 1, 3000000, 1, 100, 100)
	// 205 more like it
	tamper(t, `INSERT INTO house_listings SELECT (jsonb_populate_record(h, jsonb_build_object('id', nextval(pg_get_serial_sequence('house_listings', 'id')),
		'code', 'T' || lpad(upper(to_hex(h.id % 4096 * 65536 + n)), 7, '0'), 'idem_key', md5(random()::text || n)))).* FROM house_listings h, generate_series(1, 205) n WHERE h.id = $1`, id)
	_, err := a.SaveTgChannelPlan(ctx, g.owner, g.s.branchID, "homes", g.brand, app.TgChannelPlanInput{Active: true, DailyBudget: 30000,
		Bids: map[string]int64{"homes_rent": 300}, ItemsMode: "picked", Items: []string{old}})
	noErr(t, err)
	page, err := a.MerchantTgChannel(ctx, g.s.branchID, "homes")
	noErr(t, err)
	plan := page.Brands[0].Plan
	if len(plan.Away) != 0 || !slices.Equal(plan.Picked, []string{old}) {
		t.Fatalf("picked %v, away %+v", plan.Picked, plan.Away)
	}
	i := slices.IndexFunc(page.Items, func(x app.TgItemRow) bool { return x.Code == old })
	if len(page.Items) != 200 || i != 199 || !page.Items[i].Picked {
		t.Fatalf("%d in the table, the picked one at %d", len(page.Items), i)
	}
}

// B50a-8: a floor set without a day, below one that begins before it: no
// raise, and the stores are not told of one.
func TestR14TgFloorUnderOneToCome(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	_, err := a.DB.Exec(ctx, `INSERT INTO tg_countries (country_code, enabled) VALUES ('MM', true) ON CONFLICT DO NOTHING`)
	noErr(t, err)
	clean := func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_floors WHERE country_code = 'MM'`)
	}
	clean()
	t.Cleanup(clean)
	set := func(floor int64) {
		t.Helper()
		_, err := a.SetTgFloor(ctx, admin, app.TgFloorInput{CountryCode: "MM", Kind: "nearby", Floor: floor, MinDaily: 5000})
		noErr(t, err)
	}
	set(1000)
	s := tgShopAt(t, tgSpot(), 0, nil)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code = 'MM', currency = 'MMK', timezone = 'Asia/Yangon' WHERE id = $1`, s.branchID)
	noErr(t, err)
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 50000, NearbyBid: 3000})
	noErr(t, err)
	// 2000 in three days, as set four days ago
	tamper(t, `INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note)
		VALUES ('MM', 'nearby', 'MMK', 2000, 5000, now() + interval '3 days', 'test')`)
	floors := func() int {
		n := 0
		for _, s := range tgNotesOf(t, s.branchID) {
			if strings.Contains(s, "底价") {
				n++
			}
		}
		return n
	}
	set(1500)
	if n := floors(); n != 0 {
		t.Fatalf("20 down to 15 that day, and the store told of a raise: %v", tgNotesOf(t, s.branchID))
	}
	set(2500)
	if l := tgNotesOf(t, s.branchID); floors() != 1 || strings.Contains(l[len(l)-1], "10.00") {
		t.Fatalf("up to 25 that day: %v", l)
	}
}

// tgNotesOf are all the platform's messages queued for a store.
func tgNotesOf(t *testing.T, branch int64) []string {
	t.Helper()
	var out []string
	rows, err := testApp.DB.Query(context.Background(), `SELECT payload->>'text' FROM jobs WHERE kind = 'community_store_note'
		AND (payload->>'branch_id')::bigint = $1 ORDER BY id`, branch)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var s string
		noErr(t, rows.Scan(&s))
		out = append(out, s)
	}
	noErr(t, rows.Err())
	return out
}

// B10-3: a home sent to the feed by a customer keeps to its card and one
// line, as a store's does, also when it is edited.
func TestR14HomePostKeepsItsLine(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	h.p.mode(t, "open", "")
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld = 0 })
	cust := h.lister(t)
	home := h.listHome(t, cust, h.homeIn(t, cust))
	noErr(t, a.SavePlaza(ctx, adminActor(t), housePlaza(t, home.Code), app.PlazaIn{Name: h.p.city, Names: map[string]string{}, Open: "on"}))
	fed, err := a.HouseToFeed(ctx, app.HouseByCustomer(cust), home.Code, app.HouseFeedIn{Words: "平日看房"})
	noErr(t, err)
	_, err = a.EditCustomerPost(ctx, cust, fed.PostID, app.CustomerPostIn{Body: strings.Repeat("好", 201)})
	wantCode(t, err, "HOUSE_POST")
	_, err = a.EditCustomerPost(ctx, cust, fed.PostID, app.CustomerPostIn{Body: "今天可以看房", Photos: []app.PostPhoto{{URL: "/uploads/x.jpg", W: 90, H: 80}}})
	wantCode(t, err, "HOUSE_POST")
	_, err = a.EditCustomerPost(ctx, cust, fed.PostID, app.CustomerPostIn{Body: "今天可以看房"})
	noErr(t, err)
}

// B37-4: every bag a rider went for has it on record that the other was not
// found, and is another version.
func TestR14NobodyThereIsOnEachOrder(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr, err := a.ReportTrouble(ctx, f.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", PlaceNote: "x"})
	noErr(t, err)
	tr, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0], MeetLng: &f.meet[1],
		Orders: []app.SwapPlan{{OrderID: f.b.ID, Mode: "meet", RiderID: f.rider2}, {OrderID: f.c.ID, Mode: "meet", RiderID: f.rider2}}}, g.staff)
	noErr(t, err)
	before := map[int64]int{f.b.ID: mustOrder(t, f.b.ID).Version, f.c.ID: mustOrder(t, f.c.ID).Version}
	noErr(t, a.MissedSwap(ctx, swapOf(t, tr, f.b.ID).ID, f.rider2, "nobody"))
	for id, v := range before {
		if d := auditOf(t, id, "delivery.swap_missed"); d["swap_id"] != float64(swapOf(t, tr, id).ID) || d["why"] != "nobody" {
			t.Fatalf("order %d on record: %v", id, d)
		}
		if got := mustOrder(t, id).Version; got <= v {
			t.Fatalf("order %d is version %d, was %d", id, got, v)
		}
	}
}

// B37-1: a new store with one text left that day: the customer the rider
// waits for gets it, not those whose bags arrived with theirs.
func TestR14WaitTextFirst(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	withSignupSettings(t, func(s *app.SignupSettings) { s.NewSMSDay = 2 })
	_, err := a.SetDuty(ctx, r.rider1, true, "")
	noErr(t, err)
	run := r.drop(t, nil)
	var ids, who []int64
	for range 3 {
		id, phone := customer(t)
		who = append(who, id)
		ids = append(ids, r.place(t, run, phone, runLine(r.rice, 1)).ID)
	}
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	for _, id := range ids {
		readyPack(t, mustOrder(t, id), r.staff)
	}
	r.pickedUp(t, r.rider1, ids...)
	tamper(t, `UPDATE branches SET notify_sms = true WHERE id = $1`, r.branchID)
	tamper(t, `UPDATE merchants SET source = 'self', reviewed_at = NULL, new_until = now() + interval '20 days' WHERE id = (SELECT merchant_id FROM branches WHERE id = $1)`, r.branchID)
	if ok, err := a.StoreTextOK(ctx, r.branchID); err != nil || !ok {
		t.Fatalf("the first of the day's two texts: %v %v", ok, err)
	}
	var from int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM jobs`).Scan(&from))
	first, _ := taskOf(t, ids[0])
	_, err = a.RiderWait(ctx, first, r.rider1, nil)
	noErr(t, err)
	var text, phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT payload->>'message', payload->>'phone' FROM jobs WHERE id > $1 AND kind = 'sms'`, from).Scan(&text, &phone))
	if phone != mustOrder(t, ids[0]).CustomerPhone {
		t.Fatalf("the last text of the day went to %s: %s", phone, text)
	}
	// on the phone and in the messages, all as before: the wait is the last
	var last string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_key FROM customer_messages WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, who[0]).Scan(&last))
	if title, _ := toldOf(t, who[0], "run_arrived"); last != "order.rider_waiting" || title == "" {
		t.Fatalf("the last the first customer hears: %s (there: %q)", last, title)
	}
	if n := countOf(t, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key = 'order.rider_waiting'`, who[0]); n != 1 {
		t.Fatalf("told %d times", n)
	}
}

// B10-1: an interview whose place cannot be read at the moment is not
// written over by the answer to it.
func TestR14InterviewUnreadIsKept(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	job, owner, cust := postJob(t, s, waiterJob()), hireOwner(t, s), seeker(t)
	applied, err := a.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	id := applied.ID
	noErr(t, a.SetInterview(ctx, s.branchID, owner.ID, id, app.InterviewIn{At: time.Now().Add(26 * time.Hour), Who: "王经理", Bring: "身份证"}))
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT interview_sealed FROM hire_applications WHERE id=$1`, id).Scan(&sealed))
	bad := slices.Clone(sealed)
	bad[len(bad)-1] ^= 1
	tamper(t, `UPDATE hire_applications SET interview_sealed=$2 WHERE id=$1`, id, bad)
	if err := a.ReplyInterview(ctx, cust, id, app.InterviewReply{Reply: "ok", Note: "准时到"}); err == nil {
		t.Fatal("answered over what could not be read")
	}
	var now []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT interview_sealed FROM hire_applications WHERE id=$1`, id).Scan(&now))
	if !slices.Equal(now, bad) {
		t.Fatal("it was written over")
	}
	tamper(t, `UPDATE hire_applications SET interview_sealed=$2 WHERE id=$1`, id, sealed)
	noErr(t, a.ReplyInterview(ctx, cust, id, app.InterviewReply{Reply: "ok", Note: "准时到"}))
	mine, err := a.MyApplicationOf(ctx, cust, id)
	noErr(t, err)
	if iv := string(mine.Interview); !strings.Contains(iv, "王经理") || !strings.Contains(iv, "准时到") {
		t.Fatalf("the interview: %s", iv)
	}
}

// F25a-4: the overview reads the bids of a plan of a channel, so it can say
// which is under the floor.
func TestR14TgOverviewHasTheChannelBids(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 300, 5000)
	g := h.tgAgency(t, 0.001, 50000)
	_, err := a.SaveTgChannelPlan(ctx, g.owner, g.s.branchID, "homes", g.brand, app.TgChannelPlanInput{Active: true, DailyBudget: 30000,
		Bids: map[string]int64{"homes_rent": 300}})
	noErr(t, err)
	page, err := a.MerchantTgPlans(ctx, g.s.branchID)
	noErr(t, err)
	if len(page.Channels) != 1 || page.Channels[0].Bids["homes_rent"] != 300 || page.Floors["homes"] == nil || page.Floors["homes"].Floor != 300 {
		t.Fatalf("the overview: %+v, floor %+v", page.Channels, page.Floors["homes"])
	}
}

// F18-2: an order whose amount was set to nothing has no change to keep: the
// sheet is closed and says so.
func TestR14ChangeSheetWithNothingToTake(t *testing.T) {
	z := newZLShop(t)
	ctx, a := context.Background(), mapsOn()
	o := z.one(t, 0, "")
	o, err := a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{Mode: "set_total", Amount: 0, Reason: "老客户"}, z.staff)
	noErr(t, err)
	checked(t, "set to nothing", o.ID)
	v, err := a.StaffChange(ctx, o.ID)
	noErr(t, err)
	if v.Open || v.Why != "nothing" || v.Due != 0 {
		t.Fatalf("the sheet: %+v", v)
	}
}
