package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 竞价推广 第三批下之三 (docs/MALL_ADS_DESIGN.md §18.7): a head office brand's
// plan, the head office's, bidding with the brand's card, its nearest outlet
// that delivers (TG8, TG16); a click kept at its outlet.
//
// TG-S17 (docs/PRICING_CHECK.md §2.2s): five stores of their own 100 m to
// 500 m north of the customer, F (300 m) bidding ₱2.50; the head office
// brand 一品湘's outlets S 2,500 m and T 2,800 m north, its plan ₱3.00 a
// click, ₱50.00 a day. The mall shows one card for the brand, S's. At the
// 2nd place (6 cards: one place): 一品湘 R 1.00 (2–5 km), E 1.00, C 1.00,
// q 1.00, score 300 × 100 = 30000; F R 1.10 (within 2 km), q 1.10, score
// 250 × 110 = 27500, F's card 3rd so not ahead of the place. 一品湘 takes
// it, F next: ⌈27500 ÷ 100⌉ + 0.01 = 2.75 + 0.01 = ₱2.76 (≤ ₱3.00).
// Clicked: ₱2.76 at S. T's card of the same plan (shown on the brand's
// page) clicked by another person: ₱2.76 at T; by the first person: the
// same plan in 24 hours, not charged. The plan's day 2.76 + 2.76 = ₱5.52,
// 2 paid clicks; booked in one hour: one tg_charge of ₱5.52, the 推广金
// 100.00 − 5.52 = ₱94.48. T's store's own plan (₱9.00, from before its
// brand went up to the head office) no longer bids.
func TestTgChainPlan(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	var shops []*tgShop
	for i := range 5 {
		shops = append(shops, tgShopAt(t, spot, float64(100*(i+1)), nil))
	}
	sf := shops[2]
	sf.fund(t, 10000)
	sf.bid(t, 250, 10000)

	// a merchant of two stores, T 2,800 m and S 2,500 m north, delivering here
	c := newChain(t)
	boss := c.scope(t, c.boss)
	T, S := c.branchID, c.b2
	for b, north := range map[int64]float64{T: 2800, S: 2500} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE branches SET mall_listed = true, mall_hidden = false, opened_at = coalesce(opened_at, now()),
			lat = $2, lng = $3, country_code = 'PH', currency = 'PHP' WHERE id = $1`, b, spot[0]+north/111320.0, spot[1])
		noErr(t, err)
		_, err = a.SaveZone(ctx, b, 0, app.ZoneInput{Name: "sea", Fee: 4900, Active: true, Polygon: tgSquare(spot, 4000)})
		noErr(t, err)
	}
	tMain, err := a.MainBrandID(ctx, T)
	noErr(t, err)
	sMain, err := a.MainBrandID(ctx, S)
	noErr(t, err)
	var sSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id = $1`, S).Scan(&sSlug))
	// T's own plan before: ₱9.00 a click
	tOwn := &tgShop{feeStore: &feeStore{store: c.store, merchantID: c.mid}, brand: tMain, owner: c.boss}
	tOwn.fund(t, 10000)
	tOwn.bid(t, 900, 10000)
	adOf := func() *app.MallStore {
		t.Helper()
		var ad *app.MallStore
		list := tgMall(t, spot, nil)
		for i := range list {
			if list[i].Ad != nil {
				if ad != nil {
					t.Fatalf("two ads: %s %s", ad.Slug, list[i].Slug)
				}
				ad = &list[i]
			}
		}
		return ad
	}
	var tSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id = $1`, T).Scan(&tSlug))
	if ad := adOf(); ad == nil || ad.Slug != tSlug {
		t.Fatalf("T's own plan bids before: %+v", ad)
	}

	// T's brand up to the head office, S opening it as itself
	ypx, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: uniq("Yi Pin"), Code: brandCode("Y"), Color: "#a02c20",
		FromBrandID: tMain})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, ypx, app.OutletInput{BranchID: S, How: "main", Name: "一品湘（S）", DineIn: true, Delivery: true})
	noErr(t, err)
	// a store's page: the outlet is the head office's
	page, err := a.MerchantTgPlans(ctx, S)
	noErr(t, err)
	if len(page.Brands) != 1 || !page.Brands[0].Chain || page.Brands[0].Plan != nil {
		t.Fatalf("S's page: %+v", page.Brands)
	}
	_, err = a.SaveTgPlan(ctx, c.boss, S, sMain, app.TgPlanInput{Active: true, DailyBudget: 5000, NearbyBid: 300})
	wantCode(t, err, "TG_CHAIN_HQ")
	// T's own plan stays on T's page but bids no more: F's ad
	if ad := adOf(); ad == nil || ad.Slug != sf.slug {
		t.Fatalf("an outlet's own plan bids: %+v", ad)
	}

	// the head office's page: the brand, two outlets, no plan; the boss opens it
	office, err := a.HQFeeStore(ctx, boss)
	noErr(t, err)
	hp, err := a.HQTgPlans(ctx, boss, office)
	noErr(t, err)
	if len(hp.Brands) != 1 || hp.Brands[0].BrandID != ypx || hp.Brands[0].Outlets != 2 || hp.Brands[0].Plan != nil || hp.Brands[0].Chain {
		t.Fatalf("the head office's page: %+v", hp.Brands)
	}
	hp, err = a.SaveHQTgPlan(ctx, c.boss, boss, office, ypx, app.TgPlanInput{Active: true, DailyBudget: 5000, NearbyBid: 300})
	noErr(t, err)
	plan := hp.Brands[0].Plan
	if plan == nil || plan.BrandID != ypx || plan.ChainBrandID != ypx || plan.BranchID != T || plan.NearbyBid != 300 || plan.Currency != "PHP" {
		t.Fatalf("the head office brand's plan: %+v", plan)
	}
	if _, err := a.SaveHQTgPlan(ctx, c.boss, boss, office, ypx+100000, app.TgPlanInput{Active: true, DailyBudget: 5000, NearbyBid: 300}); err == nil {
		t.Fatal("another merchant's brand")
	}

	// the mall: one card for the brand, S's, at the 2nd place
	list := tgMall(t, spot, nil)
	var ad *app.MallStore
	cards := 0
	for i := range list {
		if list[i].Chain != nil && list[i].Chain.ID == ypx {
			cards++
		}
		if list[i].Ad != nil {
			if ad != nil {
				t.Fatalf("two ads: %s %s", ad.Slug, list[i].Slug)
			}
			ad = &list[i]
			if i != 1 {
				t.Fatalf("the ad at %d", i+1)
			}
		}
	}
	if cards != 1 || ad == nil || ad.Slug != sSlug {
		t.Fatalf("one card for the brand, S's, the ad: %d %+v", cards, ad)
	}
	first := uniq("dev")
	if r := tgClick(t, ad.Ad.Token, app.TgClickInput{Device: first}); !r.Charged {
		t.Fatalf("the brand's ad clicked: %+v", r)
	}
	hc, err := a.HQTgClicks(ctx, boss, 0, "", "", 0)
	noErr(t, err)
	if len(hc.Clicks) != 1 || hc.Clicks[0].Price != 276 || hc.Clicks[0].NextScore == nil || *hc.Clicks[0].NextScore != 27500 ||
		hc.Clicks[0].Quality != 100 || hc.Clicks[0].R != 100 || hc.Clicks[0].BranchID != S || hc.Clicks[0].BrandID != sMain ||
		hc.Clicks[0].PlanID != plan.ID {
		t.Fatalf("TG-S17 the click at S: %+v", hc.Clicks)
	}
	// T's card of the same plan: another person ₱2.76 at T; the first, not again
	tToken := a.TgTokenForTest(app.TgCardForTest{Plan: plan.ID, Merchant: c.mid, Branch: T, Brand: tMain, Currency: "PHP", Slot: 2,
		Bid: 300, Floor: 100, Price: 276, Next: 27500, Q: 100})
	if r := tgClick(t, tToken, app.TgClickInput{}); !r.Charged {
		t.Fatalf("T's card: %+v", r)
	}
	tToken = a.TgTokenForTest(app.TgCardForTest{Plan: plan.ID, Merchant: c.mid, Branch: T, Brand: tMain, Currency: "PHP", Slot: 2,
		Bid: 300, Floor: 100, Price: 276, Next: 27500, Q: 100})
	if r := tgClick(t, tToken, app.TgClickInput{Device: first}); !r.Counted || r.Charged {
		t.Fatalf("the same person, the same plan at another outlet: %+v", r)
	}
	var spent int64
	var paid int
	noErr(t, a.DB.QueryRow(ctx, `SELECT spent, clicks FROM tg_day_spend WHERE plan_id = $1`, plan.ID).Scan(&spent, &paid))
	if spent != 552 || paid != 2 {
		t.Fatalf("TG-S17 the plan's day: %d, %d", spent, paid)
	}

	// the stores' pages leave the head office's clicks out; the head
	// office's has them, each with its store
	for _, b := range []int64{T, S} {
		l, err := a.MerchantTgClicks(ctx, b, 0, "", "", 0)
		noErr(t, err)
		d, err := a.MerchantTgData(ctx, b, 0, "", "", "day", "")
		noErr(t, err)
		bill, err := a.MerchantTgBill(ctx, b, "")
		noErr(t, err)
		if len(l.Clicks) != 0 || d.Total.Clicks != 0 || bill.Total.Clicks != 0 {
			t.Fatalf("store %d reads the head office's clicks: %d %+v %+v", b, len(l.Clicks), d.Total, bill.Total)
		}
	}
	hc, err = a.HQTgClicks(ctx, boss, ypx, "", "", 0)
	noErr(t, err)
	stores := []int64{}
	for _, x := range hc.Clicks {
		stores = append(stores, x.BranchID)
		if x.Store == "" {
			t.Fatalf("a click with no store: %+v", x)
		}
	}
	if !slices.Equal(stores, []int64{T, T, S}) {
		t.Fatalf("the head office's clicks: %v", stores)
	}
	d, err := a.HQTgData(ctx, boss, office, ypx, "", "", "day", "")
	noErr(t, err)
	bill, err := a.HQTgBill(ctx, boss, office, "")
	noErr(t, err)
	if d.Total.Clicks != 3 || d.Total.Paid != 2 || d.Total.Spent != 552 || bill.Total.Spent != 552 || bill.Total.Taken != 552 ||
		len(bill.Rows) != 1 || bill.Rows[0].BrandID != ypx || bill.Rows[0].BrandName != "一品湘" {
		t.Fatalf("the head office's data and bill: %+v %+v", d.Total, bill)
	}

	// booked in one hour: one tg_charge for the merchant, ₱94.48 left
	tgBookHour(t, c.mid)
	var journals int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(DISTINCT journal_id) FROM tg_clicks WHERE plan_id = $1 AND charged`, plan.ID).Scan(&journals))
	w, err := a.MerchantTg(ctx, office, "PHP", app.TgBefore{})
	noErr(t, err)
	var left int64 = -1
	for _, x := range w.Wallets {
		if x.Currency == "PHP" {
			left = x.Balance
		}
	}
	// the merchant's one book (paid in at T before its brand went up)
	if journals != 1 || left != 9448 {
		t.Fatalf("TG-S17 booked: %d journals, %d left", journals, left)
	}

	// the head office appeals S's click; the store cannot
	_, err = a.AppealTgClick(ctx, c.boss, S, hc.Clicks[2].ID, "同一个人连点", "")
	wantCode(t, err, "NOT_FOUND")
	ac, err := a.AppealHQTgClick(ctx, c.boss, boss, hc.Clicks[2].ID, "同一个人连点", "")
	noErr(t, err)
	if ac.Appeal == nil || ac.Appeal.Status != "asked" {
		t.Fatalf("the head office's appeal: %+v", ac)
	}

	// stopped: F's ad again
	_, err = a.StopHQTgPlan(ctx, c.boss, boss, office, ypx)
	noErr(t, err)
	if ad := adOf(); ad == nil || ad.Slug != sf.slug {
		t.Fatalf("the head office's plan stopped: %+v", ad)
	}
	walletClean(t)
}

// tgChainShop is a merchant of two stores, T and S, in the Philippines,
// with the head office brand 一品湘 (T's main brand gone up, S opening it
// as itself) and the brand's plan opened by the boss: ₱3.00 a click near
// the customer, ₱100.00 a day. No 推广金 yet.
type tgChainShop struct {
	*tgShop
	scope        *app.HQScope
	t, s         int64 // the stores
	tMain, sMain int64 // their outlets of the brand
	brand        int64 // the head office brand
	office       int64 // the store the head office's pages are served through
}

func tgChainAt(t *testing.T) *tgChainShop {
	t.Helper()
	ctx, a := context.Background(), testApp
	c := newChain(t)
	x := &tgChainShop{scope: c.scope(t, c.boss), t: c.branchID, s: c.b2}
	for _, b := range []int64{x.t, x.s} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code = 'PH', currency = 'PHP' WHERE id = $1`, b)
		noErr(t, err)
	}
	var err error
	x.tMain, err = a.MainBrandID(ctx, x.t)
	noErr(t, err)
	x.sMain, err = a.MainBrandID(ctx, x.s)
	noErr(t, err)
	x.brand, err = a.SaveChainBrand(ctx, x.scope, 0, app.ChainBrandInput{Name: "一品湘", NameEn: uniq("Yi Pin"), Code: brandCode("Y"),
		Color: "#a02c20", FromBrandID: x.tMain})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, x.scope, x.brand, app.OutletInput{BranchID: x.s, How: "main", Name: "一品湘（S）", DineIn: true, Delivery: true})
	noErr(t, err)
	x.office, err = a.HQFeeStore(ctx, x.scope)
	noErr(t, err)
	hp, err := a.SaveHQTgPlan(ctx, c.boss, x.scope, x.office, x.brand, app.TgPlanInput{Active: true, DailyBudget: 10000, NearbyBid: 300})
	noErr(t, err)
	x.tgShop = &tgShop{feeStore: &feeStore{store: c.store, merchantID: c.mid}, owner: c.boss, plan: hp.Brands[0].Plan.ID}
	return x
}

// token is a card of the brand's plan at an outlet (a store and its
// outlet brand), at a price.
func (x *tgChainShop) tokenAt(store, outlet, price int64) string {
	return testApp.TgTokenForTest(app.TgCardForTest{Plan: x.plan, Merchant: x.merchantID, Branch: store, Brand: outlet, Currency: "PHP",
		Slot: 2, Bid: 300, Floor: 100, Price: price, Q: 100})
}
