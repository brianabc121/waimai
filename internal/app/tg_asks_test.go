package app_test

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 广场分类信息的竞价推广, the third batch's end (docs/LISTING_ADS_DESIGN.md
// §9.3, §10 TG99, §20.9): the asks the ads of listings brought, what each
// cost, and the channel and the listing on every page of numbers.

// TG-S26 (TG99): ten homes to rent, the 2nd and 6th places; the homes
// floor ₱2.00. 嘉华 bids 6.00 on home A, 王府 5.00 on home B, both complete
// 100 (E 1.2) and C 1.00, so q 1.20: 嘉华 7.20 takes the 2nd and pays 王府's
// 6.00 ÷ 1.20 = 5.00 + 0.01 = ₱5.01; 王府 the 6th, nobody after: the floor
// ₱2.00.
//
//	阿安 clicks A (5.01), looks at its number, then writes: one ask, 看电话
//	阿宝 clicks A (5.01), asks to see it (the conversation opens with it):
//	  one ask, 约看房
//	阿成 clicks A (5.01), again (not paid: 24 hours), looks at its number:
//	  one ask, of the click not paid for
//	阿德 wrote about A two hours before he clicked it (5.01): none
//	阿飞 clicks B (2.00), looks at its number 25 hours later: none
//	a browser not signed in clicks B (2.00): none, it is no account
//	阿安 clicks B (2.00) and writes: one ask, 聊一聊
//
//	嘉华: 5 clicks, 4 paid, 5.01 × 4 = 20.04; 3 asks (看电话 2, 约看房 1),
//	  20.04 ÷ 3 = ₱6.68 an ask
//	王府: 3 clicks, 3 paid, 2.00 × 3 = 6.00; 1 ask (聊一聊), ₱6.00 an ask
//
// Nothing is charged by an ask; the clicks' hour is one tg_charge a
// merchant (W74).
func TestTgListingAsks(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	jia := h.tgAgency(t, 0.001, 100000)
	wang := h.tgAgency(t, 0.002, 100000)
	filler := h.tgAgency(t, 0.006, 0)
	for i := range 8 {
		filler.home(t, h, 1, 2000000+int64(i)*100000, i, 100, 100)
	}
	homeA, idA := jia.home(t, h, 1, 3800000, 10, 100, 100)
	homeB, idB := wang.home(t, h, 1, 3500000, 11, 100, 100)
	jia.plan(t, 600, 30000)
	wang.plan(t, 500, 30000)
	before, err := a.AdminTgOverview(ctx)
	noErr(t, err)

	q := app.HouseQuery{PlazaID: plazaOf(t, h.s), Ads: true}
	ad := func(code string) string {
		t.Helper()
		page, err := a.Houses(ctx, q)
		noErr(t, err)
		_, ads := houseCodes(page)
		if ads[code] == nil {
			t.Fatalf("TG-S26 no ad of %s: %v", code, ads)
		}
		return ads[code].Token
	}
	click := func(code string, who int64, paid bool) {
		t.Helper()
		in := app.TgClickInput{CustomerID: who}
		if r := tgClick(t, ad(code), in); r.Charged != paid {
			t.Fatalf("TG-S26 a click on %s by %d: %+v", code, who, r)
		}
	}
	seen, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{ad(homeA), ad(homeB)}})
	noErr(t, err)
	if seen != 2 {
		t.Fatalf("TG-S26 seen %d", seen)
	}
	an, bao, cheng, de, fei := h.lister(t), h.lister(t), h.lister(t), h.lister(t), h.lister(t)
	click(homeA, an, true)
	_, err = a.RevealHouse(ctx, an, homeA)
	noErr(t, err)
	_, err = a.StartHouseDeal(ctx, an, homeA, app.DealIn{Body: "你好，这套还在租吗？"})
	noErr(t, err)
	click(homeA, bao, true)
	_, err = a.AskHouseViewing(ctx, bao, homeA, app.HouseViewingIn{At: time.Now().Add(26 * time.Hour), People: 1})
	noErr(t, err)
	click(homeA, cheng, true)
	click(homeA, cheng, false)
	_, err = a.RevealHouse(ctx, cheng, homeA)
	noErr(t, err)
	_, err = a.StartHouseDeal(ctx, de, homeA, app.DealIn{Body: "能养猫吗？"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE deal_threads SET opened_at = now() - interval '2 hours' WHERE customer_id = $1 AND house_id = $2`, de, idA)
	noErr(t, err)
	click(homeA, de, true)
	click(homeB, fei, true)
	_, err = a.RevealHouse(ctx, fei, homeB)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE house_reveals SET at = now() + interval '25 hours' WHERE customer_id = $1 AND house_id = $2`, fei, idB)
	noErr(t, err)
	if r := tgClick(t, ad(homeB), app.TgClickInput{Device: uniq("dev")}); !r.Charged {
		t.Fatalf("TG-S26 the browser's click: %+v", r)
	}
	click(homeB, an, true)
	_, err = a.StartHouseDeal(ctx, an, homeB, app.DealIn{Body: "周末可以看吗？"})
	noErr(t, err)

	// the store's numbers: by day, by channel, by listing
	want := func(step string, r app.TgDataRow, clicks, paid int, spent int64, kinds map[string]int, perAsk int64) {
		t.Helper()
		asks := 0
		for _, n := range kinds {
			asks += n
		}
		if r.Clicks != clicks || r.Paid != paid || r.Spent != spent || r.Asks != asks || !maps.Equal(r.AskKinds, kinds) ||
			r.PerAsk == nil || *r.PerAsk != perAsk || r.Orders != 0 {
			t.Fatalf("TG-S26 %s: %+v (per ask %v), hand-worked %d clicks, %d paid, %d spent, asks %v, %d an ask", step, r, r.PerAsk,
				clicks, paid, spent, kinds, perAsk)
		}
	}
	jiaKinds := map[string]int{"phone": 2, "viewing": 1}
	d, err := a.MerchantTgData(ctx, jia.s.branchID, 0, "", "", "day", "")
	noErr(t, err)
	want("嘉华 by day", d.Total, 5, 4, 2004, jiaKinds, 668)
	want("嘉华 today", d.Rows[0], 5, 4, 2004, jiaKinds, 668)
	d, err = a.MerchantTgData(ctx, jia.s.branchID, jia.brand, "", "", "channel", "")
	noErr(t, err)
	if len(d.Rows) != 1 || d.Rows[0].Channel != "homes" || d.Rows[0].Shows != 1 {
		t.Fatalf("TG-S26 嘉华 by channel: %+v", d.Rows)
	}
	want("嘉华 homes", d.Rows[0], 5, 4, 2004, jiaKinds, 668)
	d, err = a.MerchantTgData(ctx, jia.s.branchID, 0, "", "", "item", "homes")
	noErr(t, err)
	if len(d.Rows) != 1 || d.Rows[0].Target != "house" || d.Rows[0].TargetID != idA || d.Rows[0].Ref != homeA || d.Rows[0].Item == "" ||
		d.Rows[0].Shows != 1 || d.Channel != "homes" {
		t.Fatalf("TG-S26 嘉华 by listing: %+v", d.Rows)
	}
	want("嘉华's home A", d.Rows[0], 5, 4, 2004, jiaKinds, 668)
	d, err = a.MerchantTgData(ctx, jia.s.branchID, 0, "", "", "place", "mall")
	noErr(t, err)
	if len(d.Rows) != 0 || d.Total.Clicks != 0 || d.Total.Asks != 0 || d.Total.PerAsk != nil {
		t.Fatalf("TG-S26 嘉华's mall: %+v", d)
	}
	d, err = a.MerchantTgData(ctx, jia.s.branchID, 0, "", "", "place", "")
	noErr(t, err)
	if len(d.Rows) != 1 || d.Rows[0].Kind != "homes_rent" {
		t.Fatalf("TG-S26 嘉华 by place: %+v", d.Rows)
	}
	_, err = a.MerchantTgData(ctx, jia.s.branchID, 0, "", "", "week", "")
	wantCode(t, err, "VALIDATION")
	_, err = a.MerchantTgData(ctx, jia.s.branchID, 0, "", "", "day", "market")
	wantCode(t, err, "TG_CHANNEL")
	d, err = a.MerchantTgData(ctx, wang.s.branchID, 0, "", "", "item", "")
	noErr(t, err)
	want("王府 by listing", d.Total, 3, 3, 600, map[string]int{"chat": 1}, 600)
	if len(d.Rows) != 1 || d.Rows[0].Ref != homeB {
		t.Fatalf("TG-S26 王府 by listing: %+v", d.Rows)
	}

	// the plan's table of listings: this week's asks
	ch, err := a.MerchantTgChannel(ctx, jia.s.branchID, "homes")
	noErr(t, err)
	if len(ch.Items) != 1 || ch.Items[0].Code != homeA || ch.Items[0].Asks != 3 || ch.Items[0].Clicks != 5 || ch.Items[0].Spent != 2004 {
		t.Fatalf("TG-S26 嘉华's plan, its listings: %+v", ch.Items)
	}
	// the clicks and the month's bill say the channel and the listing
	cl, err := a.MerchantTgClicks(ctx, jia.s.branchID, 0, "", "", 0)
	noErr(t, err)
	if len(cl.Clicks) != 5 {
		t.Fatalf("TG-S26 嘉华's clicks: %d", len(cl.Clicks))
	}
	for _, c := range cl.Clicks {
		if c.Channel != "homes" || c.TargetKind != "house" || c.TargetID != idA || c.Ref != homeA || c.Item == "" {
			t.Fatalf("TG-S26 a click of 嘉华's: %+v", c)
		}
	}
	bill, err := a.MerchantTgBill(ctx, jia.s.branchID, "")
	noErr(t, err)
	if len(bill.Rows) != 1 || bill.Rows[0].Channel != "homes" || bill.Rows[0].Taken != 2004 || bill.Total.Spent != 2004 {
		t.Fatalf("TG-S26 嘉华's bill: %+v", bill.Rows)
	}
	// a report of the ad keeps which listing it was
	noErr(t, a.ReportTgAd(ctx, app.TgReportInput{Token: ad(homeA), Reason: "misleading", Detail: "图片和实物不一样", CustomerID: fei}))
	var report *app.TgReport
	for after := int64(0); report == nil; {
		list, err := a.AdminTgReports(ctx, false, after)
		noErr(t, err)
		for i, r := range list.Reports {
			if r.MerchantID == jia.merchant {
				report = &list.Reports[i]
			}
			after = r.ID
		}
		if !list.More {
			break
		}
	}
	if report == nil || report.Channel != "homes" || report.TargetKind != "house" || report.TargetID != idA || report.Ref != homeA || report.Item == "" {
		t.Fatalf("TG-S26 the report: %+v", report)
	}
	// the platform's day by channel: 8 more clicks of homes, 7 paid, 20.04
	// + 6.00 = 26.04, none of them a person's
	after, err := a.AdminTgOverview(ctx)
	noErr(t, err)
	of := func(o *app.TgOverview) app.TgChannelDay {
		for _, c := range o.Channels {
			if c.Channel == "homes" && c.Currency == "PHP" {
				return c
			}
		}
		return app.TgChannelDay{}
	}
	x, y := of(before), of(after)
	if y.Clicks-x.Clicks != 8 || y.Paid-x.Paid != 7 || y.Spent-x.Spent != 2604 || y.PersonClicks != x.PersonClicks || y.Plans < 2 || y.Free == nil {
		t.Fatalf("TG-S26 the platform's homes today: %+v then %+v", x, y)
	}
	tgBookHour(t, jia.merchant, wang.merchant)
	walletClean(t)
}

// TG-S26, a person's (TG99): 小美's fridge is promoted at 0.80; 阿波 clicks
// it (0.62) and writes about it, 阿卡 clicks it (0.55) and does not: spent
// 0.62 + 0.55 = 1.17, one ask, ₱1.17 an ask.
func TestTgBoostAsks(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	mei := m.seller(t)
	tgcFunded(t, mei, 20000)
	fridge := m.tgThing(t, mei, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, mei, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: fmt.Sprint(fridge), Daily: 2000, Days: 3, Bid: 80})
	noErr(t, err)
	bo, ka := m.seller(t), m.seller(t)
	if r := tgClick(t, tgcToken(b, mei, 80, 62), app.TgClickInput{CustomerID: bo}); !r.Charged {
		t.Fatalf("TG-S26 阿波's click: %+v", r)
	}
	_, err = a.StartListingDeal(ctx, bo, fridge, app.DealIn{Body: "冰箱还在吗？"})
	noErr(t, err)
	if r := tgClick(t, tgcToken(b, mei, 80, 55), app.TgClickInput{CustomerID: ka}); !r.Charged {
		t.Fatalf("TG-S26 阿卡's click: %+v", r)
	}
	list, err := a.MyTgBoosts(ctx, mei, 0)
	noErr(t, err)
	x := list.Boosts[0]
	if x.ID != b.ID || x.Clicks != 2 || x.Spent != 117 || x.Asks != 1 || x.PerAsk == nil || *x.PerAsk != 117 {
		t.Fatalf("TG-S26 小美's 推一推: %+v (per ask %v), hand-worked 2 clicks, 1.17 spent, 1 ask, 1.17 an ask", x, x.PerAsk)
	}
	tgcBookHour(t, mei)
	walletClean(t)
}
