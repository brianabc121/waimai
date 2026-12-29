package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 竞价推广's third batch, its last part (docs/MALL_ADS_DESIGN.md §18.6):
// appeals (TG38), reports of ads, keeping a merchant off (TG52), the
// numbers and the orders the ads brought (TG51), the month's bill (TG49),
// forgetting who clicked (TG59). The numbers are TG-S16 of
// docs/PRICING_CHECK.md; an appeal let through is B-S97 of
// docs/BALANCE_CHECK.md (balance_check_test.go).

// TG38: a merchant appeals a paid click within 30 days, once; the
// platform lets it through (the click given back, tg_click_back) or
// refuses with why; one the platform gave back itself meanwhile is
// answered with it.
func TestTgAppeals(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	tgClick(t, s.token(201, 300, 0), app.TgClickInput{})
	tgClick(t, s.token(150, 300, 0), app.TgClickInput{StaffID: s.owner.ID})
	tgClick(t, s.token(120, 300, 0), app.TgClickInput{})
	cs := s.clicks(t) // newest first: ₱1.20, the owner's (free), ₱2.01
	if !cs[0].CanAppeal || cs[1].CanAppeal || !cs[2].CanAppeal || cs[0].Appeal != nil {
		t.Fatalf("which can be appealed: %+v", cs)
	}
	_, err := a.AppealTgClick(ctx, s.owner, s.branchID, cs[1].ID, "店员自己点的", "")
	wantCode(t, err, "TG_NOT_PAID")
	_, err = a.AppealTgClick(ctx, s.owner, s.branchID, cs[0].ID, "x", "")
	wantCode(t, err, "VALIDATION")
	other := tgShopAt(t, tgSpot(), 100, nil)
	_, err = a.AppealTgClick(ctx, other.owner, other.branchID, cs[0].ID, "不是我们的点击", "")
	wantCode(t, err, "NOT_FOUND")
	c, err := a.AppealTgClick(ctx, s.owner, s.branchID, cs[0].ID, "同一个人一分钟内点了好几次", "")
	noErr(t, err)
	if c.Appeal == nil || c.Appeal.Status != "asked" || c.CanAppeal {
		t.Fatalf("appealed: %+v", c)
	}
	_, err = a.AppealTgClick(ctx, s.owner, s.branchID, cs[0].ID, "再申诉一次", "")
	wantCode(t, err, "TG_APPEALED")
	// 31 days old: too late
	tamper(t, `UPDATE tg_clicks SET created_at = created_at - interval '31 days' WHERE id = $1`, cs[2].ID)
	if cs := s.clicks(t); cs[2].CanAppeal {
		t.Fatalf("a click 31 days old can be appealed: %+v", cs[2])
	}
	_, err = a.AppealTgClick(ctx, s.owner, s.branchID, cs[2].ID, "顾客说点错了", "")
	wantCode(t, err, "TG_APPEAL_LATE")
	tamper(t, `UPDATE tg_clicks SET created_at = created_at + interval '31 days' WHERE id = $1`, cs[2].ID)
	l, err := a.AdminTgAppeals(ctx, "asked", s.merchantID, 0)
	noErr(t, err)
	if len(l.Appeals) != 1 || l.Appeals[0].Click.ID != cs[0].ID || l.Appeals[0].Note != "同一个人一分钟内点了好几次" {
		t.Fatalf("the platform's appeals: %+v", l.Appeals)
	}
	id := l.Appeals[0].ID
	// refused: why is needed; the click stays paid
	_, err = a.DecideTgAppeal(ctx, admin, id, false, "", "")
	wantCode(t, err, "VALIDATION")
	ap, err := a.DecideTgAppeal(ctx, admin, id, false, "点击间隔正常，不是同一网络", "")
	noErr(t, err)
	if ap.Status != "refused" || ap.Answer != "点击间隔正常，不是同一网络" || ap.DecidedAt == nil {
		t.Fatalf("refused: %+v", ap)
	}
	_, err = a.DecideTgAppeal(ctx, admin, id, true, "", uniq("ap"))
	wantCode(t, err, "TG_DECIDED")
	if c := s.clicks(t)[0]; c.Appeal == nil || c.Appeal.Status != "refused" || c.Appeal.Answer == "" || c.BackedAt != nil {
		t.Fatalf("the merchant reads the answer: %+v", c)
	}
	// another, given back by the platform itself while it waits
	_, err = a.AppealTgClick(ctx, s.owner, s.branchID, cs[2].ID, "顾客说点错了", "")
	noErr(t, err)
	_, err = a.BackTgClick(ctx, admin, cs[2].ID, "复查发现同一网段", uniq("b"))
	noErr(t, err)
	if l, err = a.AdminTgAppeals(ctx, "", s.merchantID, 0); err != nil || len(l.Appeals) != 0 {
		t.Fatalf("none waits: %+v, %v", l, err)
	}
	l, err = a.AdminTgAppeals(ctx, "backed", s.merchantID, 0)
	noErr(t, err)
	if len(l.Appeals) != 1 || l.Appeals[0].Click.ID != cs[2].ID || l.Appeals[0].Answer != "复查发现同一网段" {
		t.Fatalf("answered by the giving back: %+v", l.Appeals)
	}
	_, err = a.DecideTgAppeal(ctx, admin, l.Appeals[0].ID, true, "", uniq("ap"))
	wantCode(t, err, "TG_DECIDED")
	walletClean(t)
}

// TG52: a merchant kept off has no ads and pays for no click, its plans
// as the owner set them; lifted, or run out, its ads are back.
func TestTgBlocks(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	spot := tgSpot()
	var shops []*tgShop
	for i := range 5 {
		shops = append(shops, tgShopAt(t, spot, float64(100*(i+1)), nil))
	}
	s := shops[2]
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	order, ads := tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 2, 1, 3, 4}) || ads[2] == "" {
		t.Fatalf("before: %v, ads at %v", order, ads)
	}
	shown := ads[2]
	_, err := a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "x"})
	wantCode(t, err, "VALIDATION")
	past := time.Now().Add(-time.Hour)
	_, err = a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "广告图片和店不符", Until: &past})
	wantCode(t, err, "VALIDATION")
	k, err := a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "广告图片和店不符"})
	noErr(t, err)
	if !k.Standing || k.By == "" {
		t.Fatalf("the block: %+v", k)
	}
	_, err = a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "又一次"})
	wantCode(t, err, "TG_BLOCKED")
	p, err := a.MerchantTgPlans(ctx, s.branchID)
	noErr(t, err)
	if p.Blocked == nil || p.Blocked.Note != "广告图片和店不符" || p.Blocked.By != "" || len(p.Brands) == 0 || p.Brands[0].Plan == nil ||
		!p.Brands[0].Plan.Active {
		t.Fatalf("the merchant reads it, its plan as it was: %+v", p)
	}
	order, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 1, 2, 3, 4}) || len(ads) != 0 {
		t.Fatalf("kept off: %v, ads at %v", order, ads)
	}
	// a card shown before: counted, not paid for
	if r := tgClick(t, shown, app.TgClickInput{}); !r.Counted || r.Charged {
		t.Fatalf("a card shown before clicked: %+v", r)
	}
	if c := s.clicks(t)[0]; c.Reason != "off" || c.CanAppeal {
		t.Fatalf("the click: %+v", c)
	}
	_, err = a.LiftTgBlock(ctx, admin, k.ID, "商家换了图片", "")
	noErr(t, err)
	_, err = a.LiftTgBlock(ctx, admin, k.ID, "商家换了图片", "")
	wantCode(t, err, "TG_LIFTED")
	if _, ads = tgOrder(t, tgMall(t, spot, nil), shops); ads[2] == "" {
		t.Fatalf("lifted, no ad: %v", ads)
	}
	// one that runs out: off till then, back after; a new one may be made
	soon := time.Now().Add(2 * time.Minute)
	k, err = a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "暂停三天看看", Until: &soon})
	noErr(t, err)
	if _, ads = tgOrder(t, tgMall(t, spot, nil), shops); len(ads) != 0 {
		t.Fatalf("kept off till later: %v", ads)
	}
	tamper(t, `UPDATE tg_blocks SET created_at = now() - interval '1 hour', until = now() - interval '1 second' WHERE id = $1`, k.ID)
	if _, ads = tgOrder(t, tgMall(t, spot, nil), shops); ads[2] == "" {
		t.Fatalf("run out, no ad: %v", ads)
	}
	if p, _ := a.MerchantTgPlans(ctx, s.branchID); p.Blocked != nil {
		t.Fatalf("run out, still read: %+v", p.Blocked)
	}
	k2, err := a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "又发现问题"})
	noErr(t, err)
	bs, err := a.AdminTgBlocks(ctx, s.merchantID)
	noErr(t, err)
	if len(bs) != 3 || bs[0].ID != k2.ID || !bs[0].Standing || bs[1].Standing || bs[1].LiftNote != "ran out" || bs[2].LiftNote != "商家换了图片" {
		t.Fatalf("the blocks: %+v", bs)
	}
	o, err := a.AdminTgOverview(ctx)
	noErr(t, err)
	if o.Blocks < 1 || !o.Enabled {
		t.Fatalf("the overview: %+v", o)
	}
	_, err = a.LiftTgBlock(ctx, admin, k2.ID, "测试结束", "")
	noErr(t, err)
	walletClean(t)
}

// A customer reports an ad's card (§11): once a person a plan a day; the
// platform marks it done with what it did.
func TestTgReports(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	cust, _ := customer(t)
	in := app.TgReportInput{Token: s.token(201, 300, 0), Reason: "misleading", Detail: "写着免配送费，结账收了", CustomerID: cust}
	noErr(t, a.ReportTgAd(ctx, in))
	wantCode(t, a.ReportTgAd(ctx, in), "TG_REPORTED")
	wantCode(t, a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 25*time.Hour), Reason: "other", Device: uniq("dev")}), "VALIDATION")
	wantCode(t, a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 0), Reason: "ugly", Device: uniq("dev")}), "VALIDATION")
	noErr(t, a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 0), Reason: "wrong", Device: uniq("dev")}))
	l, err := a.AdminTgReports(ctx, false, 0)
	noErr(t, err)
	var mine []app.TgReport
	for _, r := range l.Reports {
		if r.MerchantID == s.merchantID {
			mine = append(mine, r)
		}
	}
	if len(mine) != 2 || mine[0].Reason != "misleading" || mine[0].Detail != "写着免配送费，结账收了" || mine[0].Kind != "nearby" ||
		mine[0].Reports != 2 || mine[0].Paused {
		t.Fatalf("the reports: %+v", mine)
	}
	noErr(t, a.DoneTgReport(ctx, admin, mine[0].ID, "看过广告，和店里一致", ""))
	wantCode(t, a.DoneTgReport(ctx, admin, mine[0].ID, "再看一次", ""), "TG_DONE")
	l, err = a.AdminTgReports(ctx, true, 0)
	noErr(t, err)
	if i := slices.IndexFunc(l.Reports, func(r app.TgReport) bool { return r.ID == mine[0].ID }); i < 0 || l.Reports[i].Answer != "看过广告，和店里一致" ||
		l.Reports[i].DoneBy == "" {
		t.Fatalf("done: %+v", l.Reports)
	}
	noErr(t, a.DoneTgReport(ctx, admin, mine[1].ID, "商家确认是新店，没问题", ""))
}

// TG-S16: a day of a brand's ads, its numbers, the orders they brought
// (TG51) and its bill (TG49), all by hand:
//
//	clicks (nearby, ₱): 阿安 2.01, 阿宝 1.50, 阿成 2.20 and again 1.80
//	  (free: the same store within 24 hours), a browser not signed in
//	  1.60, 阿德 1.40 (given back later); search “鸡饭”: 阿飞 1.20
//	orders (rice 120.00, noodles 130.00, packaging 10.00, delivery 49.00):
//	  阿安 a rice 179.00 and a noodles 189.00, both brought; 阿宝 a rice
//	  25 hours after the click, not brought; 阿成 two rice 299.00, brought
//	  (by the free click, its last); 阿德 a rice, refused, not counted;
//	  阿飞 a noodles 189.00, brought by the search; someone who did not
//	  click a rice, not brought
//	the numbers: clicks 7, paid 5 (阿德's given back), spent 2.01 + 1.50
//	  + 2.20 + 1.60 + 1.20 = 8.51, 1.70 a click (8.51 ÷ 5 = 1.702), 4
//	  orders 179 + 189 + 299 + 189 = 856.00, return 856.00 ÷ 8.51 =
//	  100.587 → 100.59
//	  nearby: 6, 4, 7.31, 1.83 (1.8275), 3 orders 667.00, 91.24 (91.244)
//	  search “鸡饭”: 1, 1, 1.20, 1.20, 1 order 189.00, 157.50
//	shows: 40 nearby, 10 search; the other six days nothing
//	the bill: shows 50, clicks 7, paid for 6, taken 9.91, given back
//	  1.40, spent 8.51; the 推广金 100.00 − 9.91 + 1.40 = 91.49
func TestTgDataAndBill(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, func(in *app.SettingsInput) { in.PackagingFee = 1000 })
	s.fund(t, 10000)
	_, err := a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 10000, NearbyBid: 300,
		Words: []app.TgWordInput{{Term: "鸡饭", Bid: 300}}})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1`, s.brand).Scan(&s.plan))
	search := func(price int64) string {
		return a.TgTokenForTest(app.TgCardForTest{Plan: s.plan, Merchant: s.merchantID, Branch: s.branchID, Brand: s.brand, Currency: "PHP",
			Slot: 1, Bid: 300, Floor: 100, Price: price, Q: 110, Kind: "search", Term: "鸡饭"})
	}
	var seen []string
	for range 40 {
		seen = append(seen, s.token(201, 300, 0))
	}
	for range 10 {
		seen = append(seen, search(120))
	}
	n, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: seen})
	noErr(t, err)
	if n != 50 {
		t.Fatalf("seen %d", n)
	}
	type person struct {
		id    int64
		phone string
	}
	who := func() person { id, phone := customer(t); return person{id, phone} }
	an, bao, cheng, de, fei, nobody := who(), who(), who(), who(), who(), who()
	click := func(p person, token string, charged bool) {
		t.Helper()
		if r := tgClick(t, token, app.TgClickInput{CustomerID: p.id}); r.Charged != charged {
			t.Fatalf("a click: %+v", r)
		}
	}
	click(an, s.token(201, 300, 0), true)
	click(bao, s.token(150, 300, 0), true)
	click(cheng, s.token(220, 300, 0), true)
	click(cheng, s.token(180, 300, 0), false)
	if r := tgClick(t, s.token(160, 300, 0), app.TgClickInput{}); !r.Charged {
		t.Fatalf("the browser's click: %+v", r)
	}
	click(de, s.token(140, 300, 0), true)
	click(fei, search(120), true)
	tgBookHour(t, s.merchantID)
	_, err = a.BackTgClick(ctx, admin, s.clicks(t)[1].ID, "同一网段刷的", uniq("b"))
	noErr(t, err)

	rice := []app.QuoteLineInput{{ItemID: s.rice, Qty: 1}}
	noodles := []app.QuoteLineInput{{ItemID: s.noodle, Qty: 1}}
	for _, o := range []struct {
		p     person
		lines []app.QuoteLineInput
		total int64
	}{{an, rice, 17900}, {an, noodles, 18900}, {bao, rice, 17900}, {cheng, []app.QuoteLineInput{{ItemID: s.rice, Qty: 2}}, 29900},
		{de, rice, 17900}, {fei, noodles, 18900}, {nobody, rice, 17900}} {
		x := s.orderAs(t, o.p.phone, false, o.lines)
		if x.Totals.Total != o.total {
			t.Fatalf("an order: %+v", x.Totals)
		}
		switch o.p {
		case bao:
			tamper(t, `UPDATE orders SET created_at = created_at + interval '23 hours' WHERE id = $1`, x.ID)
		case de:
			_, err := a.Reject(ctx, x.ID, x.Version, "太忙了", s.staff)
			noErr(t, err)
			checked(t, "refused", x.ID)
		}
	}

	money := func(v *int64) int64 {
		if v == nil {
			return -1
		}
		return *v
	}
	want := func(what string, r app.TgDataRow, shows, clicks, paid int, spent, avg int64, orders int, amount, ret int64) {
		t.Helper()
		if r.Shows != shows || r.Clicks != clicks || r.Paid != paid || r.Spent != spent || money(r.Avg) != avg || r.Orders != orders ||
			r.Amount != amount || money(r.Return) != ret {
			t.Fatalf("TG-S16 %s: %+v (avg %d, return %d)", what, r, money(r.Avg), money(r.Return))
		}
	}
	d, err := a.MerchantTgData(ctx, s.branchID, 0, "", "", "", "")
	noErr(t, err)
	if d.Currency != "PHP" || len(d.Rows) != 7 || d.To != d.Rows[0].Day {
		t.Fatalf("TG-S16 the days: %+v", d)
	}
	want("today", d.Rows[0], 50, 7, 5, 851, 170, 4, 85600, 10059)
	for _, r := range d.Rows[1:] {
		want("another day", r, 0, 0, 0, 0, -1, 0, 0, -1)
	}
	want("the total", d.Total, 50, 7, 5, 851, 170, 4, 85600, 10059)
	d, err = a.MerchantTgData(ctx, s.branchID, s.brand, "", "", "place", "")
	noErr(t, err)
	if len(d.Rows) != 2 || d.Rows[0].Kind != "nearby" || d.Rows[1].Kind != "search" || d.Rows[1].Term != "鸡饭" {
		t.Fatalf("TG-S16 the places: %+v", d.Rows)
	}
	want("nearby", d.Rows[0], 40, 6, 4, 731, 183, 3, 66700, 9124)
	want("search", d.Rows[1], 10, 1, 1, 120, 120, 1, 18900, 15750)
	want("the total by place", d.Total, 50, 7, 5, 851, 170, 4, 85600, 10059)
	_, err = a.MerchantTgData(ctx, s.branchID, 0, "2026-01-01", "2026-06-01", "", "")
	wantCode(t, err, "VALIDATION")

	b, err := a.MerchantTgBill(ctx, s.branchID, "")
	noErr(t, err)
	if !b.Open || len(b.Rows) != 1 || b.Rows[0].Day != d.To || b.Rows[0].BrandID != s.brand {
		t.Fatalf("TG-S16 the bill: %+v", b)
	}
	for _, r := range []app.TgBillRow{b.Rows[0], b.Total} {
		if r.Shows != 50 || r.Clicks != 7 || r.Paid != 6 || r.Taken != 991 || r.Back != 140 || r.Spent != 851 {
			t.Fatalf("TG-S16 the bill's numbers: %+v", r)
		}
	}
	s.tg(t, "TG-S16", tgAccts{Balance: 9149, Paid: -10000, Spent: 851})
	last, err := a.MerchantTgBill(ctx, s.branchID, "2026-01")
	noErr(t, err)
	if last.Open || len(last.Rows) != 0 {
		t.Fatalf("an old month: %+v", last)
	}
	walletClean(t)
}

// TG59: after 13 months a click keeps its amounts and books, not who
// clicked; the numbers of its day stay.
func TestTgForget(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	tgClick(t, s.token(201, 300, 0), app.TgClickInput{IP: "198.51.100.9"})
	tgClick(t, s.token(150, 300, 0), app.TgClickInput{})
	tgBookHour(t, s.merchantID)
	cs := s.clicks(t)
	tamper(t, `UPDATE tg_clicks SET created_at = created_at - interval '14 months' WHERE id = $1`, cs[1].ID)
	_, err := a.TgCharge(ctx)
	noErr(t, err)
	var viewer, net string
	var forgot bool
	for i, want := range []bool{false, true} {
		noErr(t, a.DB.QueryRow(ctx, `SELECT viewer, net, forgot_at IS NOT NULL FROM tg_clicks WHERE id = $1`, cs[i].ID).Scan(&viewer, &net, &forgot))
		if forgot != want || (viewer == "") != want || (want && net != "") {
			t.Fatalf("click %d: %q %q %v", i, viewer, net, forgot)
		}
	}
	tamper(t, `UPDATE tg_clicks SET created_at = created_at + interval '14 months' WHERE id = $1`, cs[1].ID)
	if c := s.clicks(t)[1]; c.Price != 201 || !c.Booked {
		t.Fatalf("the click forgotten keeps its amount: %+v", c)
	}
	walletClean(t)
}
