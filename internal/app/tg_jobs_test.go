package app_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 招聘的广告 (docs/LISTING_ADS_DESIGN.md §5.1, §6.1, TG74, TG75, TG84, TG86;
// the third batch): a store promotes its jobs by its brand's plan of the
// jobs channel, out of the merchant's 推广金; a person a job they posted by
// 推一推, out of their own. The same auction as the other channels: no
// order's money and no pay is touched (TG104).

// tgJobsCity is a city where stores and people post jobs, the jobs' ads on
// (the floor ₱1.00, a store's least day ₱50.00).
func tgJobsCity(t *testing.T) *market {
	t.Helper()
	// jobs have no city circle, so their suggested bid is the country's
	// (§20.7): a fake country (X?) with no jobs' clicks of the last 7 days
	// left by an earlier test or run, so it is this test's own
	for try := 0; ; try++ {
		m := personHiring(t, func(r *app.ChannelRules) { r.JobsLive, r.JobsDay = 20, 20 }, false)
		var n int
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT
			(SELECT count(*) FROM tg_clicks c JOIN branches b ON b.id = c.branch_id
				WHERE c.kind = 'jobs' AND b.country_code = $1 AND c.created_at > now() - interval '8 days')
			+ (SELECT count(*) FROM tgc_clicks c JOIN hire_posts j ON c.target_kind = 'job' AND j.id = c.target_id
				WHERE upper(j.country_code) = $1 AND c.created_at > now() - interval '8 days')`, m.p.cc).Scan(&n))
		if n == 0 || try == 30 {
			tgChannelHere(t, m.p.cc, "jobs", 100, 5000)
			return m
		}
	}
}

// tgJobStore is a store hiring so many metres north of the circle's middle:
// its owner, its main brand, its merchant, a cover photo and a district.
func (m *market) tgJobStore(t *testing.T, north float64, fund int64) *tgAgency {
	t.Helper()
	ctx := context.Background()
	g := &tgAgency{s: newStore(t, true)}
	m.p.in(t, g.s, north/111320.0)
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET district = 'Poblacion', address = '1 Rizal St', cover_url = '/media/cover.jpg',
		opened_at = now() - interval '90 days', created_at = now() - interval '90 days' WHERE id = $1`, g.s.branchID)
	noErr(t, err)
	g.owner, g.brand = hireOwner(t, g.s), mainBrand(t, g.s.branchID)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, g.s.branchID).Scan(&g.merchant))
	if fund > 0 {
		_, err := testApp.RecordTgReceipt(ctx, adminActor(t), g.merchant, app.TgReceiptInput{Currency: "PHP", Amount: fund, Method: "现金",
			Note: "业务员当面收"}, uniq("r"))
		noErr(t, err)
	}
	return g
}

// tgJobBody is 31 characters of duties (TG84: 30 or more).
const tgJobBody = "中午和晚上招待客人、点单上菜、收台擦桌，忙的时候帮忙打包外卖。"

// tgFullJob is a store's job complete in all of TG84's table but the
// replies: the pay, its shifts and five days a week, the store's district,
// 31 characters of duties, meals, the store's cover.
func tgFullJob() app.JobIn {
	in := waiterJob()
	in.Title, in.Body, in.Perks, in.DaysWeek = "全职服务员 "+word(""), tgJobBody+word(" "), []string{"meals"}, 5
	in.Shifts = []app.JobShift{{Name: "午班", Start: "10:00", End: "14:00"}, {Name: "晚班", Start: "17:00", End: "21:00"}}
	return in
}

// tgApplied gives a job applications 3 days old, each opened by the one
// who posted it after so many hours (nil: not opened), from new seekers.
func tgApplied(t *testing.T, job, branch int64, opened ...*int) {
	t.Helper()
	for _, h := range opened {
		who, _ := customer(t)
		var seen any
		if h != nil {
			seen = *h
		}
		_, err := testApp.DB.Exec(context.Background(), `INSERT INTO hire_applications (post_id, branch_id, customer_id, status, created_at, seen_at)
			VALUES ($1, $2, $3, CASE WHEN $4::int IS NULL THEN 'new' ELSE 'seen' END, now() - interval '3 days',
				now() - interval '3 days' + make_interval(hours => $4::int))`, job, branch, who, seen)
		noErr(t, err)
	}
}

func hours(h int) *int { return &h }

// jobCardsOf are the jobs of a page by number, and the ads of them.
func jobCardsOf(page *app.JobPage) (ids []int64, ads map[int64]*app.ListingAd) {
	ads = map[int64]*app.ListingAd{}
	for _, j := range page.Jobs {
		ids = append(ids, j.ID)
		if j.Ad != nil {
			ads[j.ID] = j.Ad
		}
	}
	return
}

// TG-S25 (docs/LISTING_ADS_DESIGN.md §7.3–§7.4, TG84, TG86, TG88): ten jobs
// in the circle by 附近 (the reader at its middle), so the 2nd and 6th
// places; the jobs' floor ₱1.00.
//
//	好味餐厅 (a store, ₱3.00): its waiter's job 25 + 15 + 10 + 15 + 10 + 10,
//	  and 4 applications of the last 30 days of which 2 were opened within
//	  48 hours (half: 15) = 100 → E 1.2; 1.8 km off → R 1.1; C 1.00;
//	  q = 1.2 × 1.00 × 1.1 = 1.32, score 3.96
//	李太太 (a person, ₱2.50): her childcare job 25 + 15 + 10 + 15 + 10, no
//	  photo, no application = 75 → E 1.1; 4.2 km off → R 1.0; q 1.10, 2.75
//	阿明 (a person): his driver's job 25 + 10 (no hours, 9 characters of
//	  duties, no perks) = 35 → may not be promoted (TG75)
//
// 好味 takes the 2nd place and pays 2.75 ÷ 1.32 = 2.0833 → 2.09 + 0.01 =
// ₱2.10; 李太太 the 6th, nobody after her: the floor ₱1.00.
func TestTgJobsList(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgJobsCity(t)
	plaza := plazaOf(t, m.s)
	at := m.at(0)

	// seven jobs of a store at the middle, first by 附近 (no plan)
	filler := m.tgJobStore(t, 0, 0)
	for range 7 {
		in := waiterJob()
		in.Title = "服务员 " + word("")
		postJob(t, filler.s, in)
	}
	// 好味餐厅: 1.8 km north, its plan of the jobs channel at ₱3.00
	hw := m.tgJobStore(t, 1800, 100000)
	waiter := postJob(t, hw.s, tgFullJob())
	tgApplied(t, waiter.ID, hw.s.branchID, hours(2), hours(30), hours(60), nil)
	// 李太太: a nanny, its shown point 4.2 km north
	li := poster(t)
	tgcFunded(t, li, 20000)
	nanny := m.homeJob("育儿阿姨 " + word(""))
	nanny.Category, nanny.Body, nanny.Perks, nanny.DaysWeek = "childcare", "照顾一岁半的宝宝，喂饭、洗澡、哄睡，陪玩讲故事，宝宝睡觉时做点家务。"+word(" "), []string{"meals"}, 6
	nanny.Shifts = []app.JobShift{{Name: "白天", Start: "08:00", End: "18:00"}}
	nj := postHome(t, m, li, nanny)
	// 阿明: a driver, 5.5 km north, too little said
	ming := poster(t)
	tgcFunded(t, ming, 20000)
	drive := m.homeJob("司机 " + word(""))
	drive.Category = "private_driver"
	dj := postHome(t, m, ming, drive)
	_, err := a.DB.Exec(ctx, `UPDATE hire_posts SET currency = 'PHP', pub_lat = $2 + 0.0377, pub_lng = $3 WHERE id = $1`, nj.ID, m.p.lat, m.p.lng)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET currency = 'PHP', pub_lat = $2 + 0.0494, pub_lng = $3, shifts = '[]', hours_note = '',
		days_week = 0, body = '开车接送老板上下班', perks = '{}' WHERE id = $1`, dj.ID, m.p.lat, m.p.lng)
	noErr(t, err)
	for _, j := range []int64{nj.ID, dj.ID} {
		if s, _ := jobStatus(t, j); s != "published" {
			t.Fatalf("the person's job %d is %s", j, s)
		}
	}

	// the store's page of the channel: the job, 100 complete, 7 points
	// (1.2 × 1.00 at R 1.0 = 1.20 × 6 = 7.2 → 7)
	page, err := a.SaveTgChannelPlan(ctx, hw.owner, hw.s.branchID, "jobs", hw.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 5000, Bids: map[string]int64{"jobs": 300}})
	noErr(t, err)
	if len(page.Kinds) != 1 || page.Kinds[0] != "jobs" || page.Floor == nil || page.Floor.Floor != 100 || len(page.Items) != 1 {
		t.Fatalf("the jobs page: %+v", page)
	}
	if it := page.Items[0]; it.Code != strconv.FormatInt(waiter.ID, 10) || it.Complete.Score != 100 || !it.Can || it.E != 120 || it.Points != 7 {
		t.Fatalf("the waiter's row: %+v", it)
	}
	_, err = a.SaveTgChannelPlan(ctx, hw.owner, hw.s.branchID, "jobs", hw.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 5000, Bids: map[string]int64{"jobs": 99}})
	wantCode(t, err, "TG_BID_LOW")
	_, err = a.SaveTgChannelPlan(ctx, hw.owner, hw.s.branchID, "jobs", hw.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 5000, Bids: map[string]int64{"jobs": 300}, ItemsMode: "picked",
			Items: []string{strconv.FormatInt(nj.ID, 10)}})
	wantCode(t, err, "TG_ITEM")

	// 李太太's 推一推: 75 complete, the floor × 1.5 suggested with no clicks yet
	offer, err := a.TgBoostOfferOf(ctx, li, "job", strconv.FormatInt(nj.ID, 10))
	noErr(t, err)
	if len(offer.Target.Why) != 0 || offer.Target.Complete.Score != 75 || offer.Target.Channel != "jobs" || offer.Target.BidKind != "jobs" ||
		offer.Floor != 100 || offer.Suggested != 150 || offer.MinDaily != 2000 {
		t.Fatalf("李太太's offer: %+v %+v", offer, offer.Target)
	}
	b, err := a.StartTgBoost(ctx, li, uniq("b"), app.TgBoostInput{TargetKind: "job", Ref: strconv.FormatInt(nj.ID, 10), Daily: 2000, Days: 3, Bid: 250})
	noErr(t, err)
	if b.Channel != "jobs" || b.Kind != "jobs" || b.Currency != "PHP" || b.Title != nanny.Title {
		t.Fatalf("李太太's 推一推: %+v", b)
	}
	// 阿明's: 35, not 40 (TG75); another's job is not his
	offer, err = a.TgBoostOfferOf(ctx, ming, "job", strconv.FormatInt(dj.ID, 10))
	noErr(t, err)
	if offer.Target.Complete.Score != 35 || len(offer.Target.Why) != 1 || offer.Target.Why[0] != "complete" {
		t.Fatalf("阿明's offer: %+v", offer.Target)
	}
	_, err = a.StartTgBoost(ctx, ming, uniq("b"), app.TgBoostInput{TargetKind: "job", Ref: strconv.FormatInt(dj.ID, 10), Daily: 2000, Days: 1, Bid: 150})
	wantCode(t, err, "TG_BOOST_NOT_OK")
	_, err = a.TgBoostOfferOf(ctx, ming, "job", strconv.FormatInt(nj.ID, 10))
	wantCode(t, err, "NOT_FOUND")

	q := app.JobQuery{PlazaID: plaza, Lat: &at[0], Lng: &at[1], Ads: true}
	list := func(step string, q app.JobQuery) ([]int64, map[int64]*app.ListingAd, *app.JobPage) {
		t.Helper()
		p, err := a.Jobs(ctx, q)
		noErr(t, err)
		ids, ads := jobCardsOf(p)
		return ids, ads, p
	}
	ids, ads, jp := list("附近", q)
	if len(ids) != 10 || jp.Next != 10 || jp.More || len(ads) != 2 || ids[1] != waiter.ID || ids[5] != nj.ID {
		t.Fatalf("附近: %v, ads %v, next %d", ids, ads, jp.Next)
	}
	if ad := ads[waiter.ID]; ad.Kind != "jobs" || ad.Person || ad.By == "" {
		t.Fatalf("好味's ad: %+v", ad)
	}
	if ad := ads[nj.ID]; !ad.Person || ad.By != "" {
		t.Fatalf("李太太's ad: %+v", ad)
	}
	// none by 最新 or 工资, past the circle, or asked without ads (TG63, TG64)
	for _, mod := range []func(*app.JobQuery){
		func(x *app.JobQuery) { x.Sort = "new" }, func(x *app.JobQuery) { x.Sort = "pay" },
		func(x *app.JobQuery) { x.Far = true }, func(x *app.JobQuery) { x.Ads = false },
	} {
		x := q
		mod(&x)
		if _, ads, _ := list("another order", x); len(ads) != 0 {
			t.Fatalf("ads in %+v: %v", x, ads)
		}
	}

	// a seeker opens both: 好味 ₱2.10 at q 1.32, 李太太 the floor at q 1.10
	who := seeker(t)
	if r := tgClick(t, ads[waiter.ID].Token, app.TgClickInput{CustomerID: who}); !r.Charged {
		t.Fatalf("好味's click: %+v", r)
	}
	var price int64
	var quality, e, c, r int
	noErr(t, a.DB.QueryRow(ctx, `SELECT price, quality, q_e, q_c, q_r FROM tg_clicks WHERE merchant_id = $1 AND channel = 'jobs'
		AND target_kind = 'job' AND target_id = $2 ORDER BY id DESC LIMIT 1`, hw.merchant, waiter.ID).Scan(&price, &quality, &e, &c, &r))
	if price != 210 || quality != 132 || e != 120 || c != 100 || r != 110 {
		t.Fatalf("TG-S25 好味's click: %d at q %d (%d %d %d); hand-worked 2.10 at 1.32 (1.2 1.00 1.1)", price, quality, e, c, r)
	}
	if res := tgClick(t, ads[nj.ID].Token, app.TgClickInput{CustomerID: who}); !res.Charged {
		t.Fatalf("李太太's click: %+v", res)
	}
	if k := lastTgcClick(t, b.ID); k.price != 100 || k.quality != 110 || k.e != 110 || k.r != 100 || k.slot != 6 {
		t.Fatalf("TG-S25 李太太's click: %+v; hand-worked the floor 1.00 at 1.10 (1.1 1.00 1.0), the 6th place", k)
	}
	// again within 24 hours, and her own: not paid (TG90, TG91)
	_, ads, _ = list("again", q)
	if res := tgClick(t, ads[nj.ID].Token, app.TgClickInput{CustomerID: who}); res.Charged || lastTgcClick(t, b.ID).reason != "again" {
		t.Fatalf("the seeker again: %+v", res)
	}
	_, ads, _ = list("her own", q)
	if res := tgClick(t, ads[nj.ID].Token, app.TgClickInput{CustomerID: li}); res.Charged || lastTgcClick(t, b.ID).reason != "self" {
		t.Fatalf("李太太's own click: %+v", res)
	}
	// a report being looked at takes the waiter out (TG75)
	_, err = a.DB.Exec(ctx, `INSERT INTO moderation_cases (target_kind, target_id, status, sources, priority) VALUES ('job', $1, 'open', '{report}', 2)
		ON CONFLICT (target_kind, target_id) WHERE status = 'open' DO UPDATE SET sources = array_append(moderation_cases.sources, 'report')`, waiter.ID)
	noErr(t, err)
	if _, ads, _ := list("reported", q); ads[waiter.ID] != nil || ads[nj.ID] == nil {
		t.Fatalf("a reported job: %v", ads)
	}
	_, err = a.DB.Exec(ctx, `UPDATE moderation_cases SET status = 'closed', closed_at = now() WHERE target_kind = 'job' AND target_id = $1`, waiter.ID)
	noErr(t, err)

	// the hour: one tg_charge of 2.10, one tgc_charge of 1.00
	tgBookHour(t, hw.merchant)
	tgcBookHour(t, li)
	var bal, spent int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'tg_balance'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'tg_spent'), 0)
		FROM wallet_accounts WHERE merchant_id = $1 AND currency = 'PHP'`, hw.merchant).Scan(&bal, &spent))
	if bal != 99790 || spent != 210 {
		t.Fatalf("好味's 推广金 %d, spent %d; hand-worked 997.90 and 2.10", bal, spent)
	}
	tgc(t, "李太太's hour", li, tgcAccts{Balance: 19900, Paid: -20000, Spent: 100})
	walletClean(t)
}
