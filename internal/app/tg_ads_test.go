package app_test

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 附近的店的广告 (docs/MALL_ADS_DESIGN.md §5–§8): the places, the auction,
// the clicks and what they cost. The amounts are TG26 and TG31–TG42 of
// docs/PRICING_CHECK.md §2.2s (TG-S5, TG-S7–TG-S9 here; the formulas'
// samples in internal/pricing); the books are W74, W75 of
// docs/BALANCE_CHECK.md (B-S94, B-S95 in balance_check_test.go).

// tgAdsOn turns ads on in the Philippines, where 附近的店's floor is seeded:
// ₱1.00 a click, ₱50.00 a day at least.
func tgAdsOn(t *testing.T) {
	t.Helper()
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	_, err := a.SetTgEnabled(ctx, admin, true)
	noErr(t, err)
	_, err = a.SetTgCountry(ctx, admin, "PH", true)
	noErr(t, err)
}

// tgSpot is a customer's spot far out at sea, where no other test puts a
// store.
func tgSpot() app.LatLng {
	return app.LatLng{-5 - float64(seq.Add(1)%3000)/100, -150 + float64(time.Now().UnixNano()%200000)/10000}
}

// tgSquare is the square of m metres each way round a spot.
func tgSquare(c app.LatLng, m float64) app.Polygon {
	dLat, dLng := m/111320.0, m/(111320.0*math.Cos(c[0]*math.Pi/180))
	return app.Polygon{{c[0] - dLat, c[1] - dLng}, {c[0] - dLat, c[1] + dLng}, {c[0] + dLat, c[1] + dLng}, {c[0] + dLat, c[1] - dLng}}
}

// tgShop is a store of its own merchant in the mall, its main brand and
// the brand's plan.
type tgShop struct {
	*feeStore
	brand, plan int64
	owner       *app.User
}

// tgShopAt puts a new store north metres north of the spot, delivering
// there (3 km round it), in the Philippines, with no 推广金 yet. A new store
// has the platform's default score, so E is 1.00 (TG21); within 2 km R is
// 1.10 (TG23); C is 1.00 until the third batch (§18.2): q = 1.10.
func tgShopAt(t *testing.T, spot app.LatLng, north float64, mod func(*app.SettingsInput)) *tgShop {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := &tgShop{feeStore: plainFeeStore(t, mod)}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET mall_listed = true, mall_hidden = false, opened_at = coalesce(opened_at, now()),
		lat = $2, lng = $3, country_code = 'PH' WHERE id = $1`, s.branchID, spot[0]+north/111320.0, spot[1])
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "sea", Fee: 4900, Active: true, Polygon: tgSquare(spot, 3000)})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id = $1 AND is_main`, s.branchID).Scan(&s.brand))
	s.owner = hireOwner(t, s.store)
	return s
}

// fund is 推广金 the platform got itself (a salesperson's cash).
func (s *tgShop) fund(t *testing.T, amount int64) {
	t.Helper()
	_, err := testApp.RecordTgReceipt(context.Background(), adminActor(t), s.merchantID, app.TgReceiptInput{Currency: "PHP", Amount: amount,
		Method: "现金", Note: "业务员当面收"}, uniq("r"))
	noErr(t, err)
}

// bid opens the brand's plan, or changes it.
func (s *tgShop) bid(t *testing.T, bid, budget int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: budget, NearbyBid: bid})
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1`, s.brand).Scan(&s.plan))
}

// token is a card of the plan's as the auction signs it, at a price.
func (s *tgShop) token(price, bid int64, age time.Duration) string {
	return testApp.TgTokenForTest(app.TgCardForTest{Plan: s.plan, Merchant: s.merchantID, Branch: s.branchID, Brand: s.brand,
		Currency: "PHP", Slot: 2, Bid: bid, Floor: 100, Price: price, Q: 110, Age: age})
}

// clicks are the brand's clicks as the merchant reads them, newest first.
func (s *tgShop) clicks(t *testing.T) []app.TgClick {
	t.Helper()
	l, err := testApp.MerchantTgClicks(context.Background(), s.branchID, s.brand, "", "", 0)
	noErr(t, err)
	return l.Clicks
}

// wallet is the merchant's 推广金 in pesos as its page reads it.
func (s *tgShop) wallet(t *testing.T) app.TgWallet {
	t.Helper()
	p, err := testApp.MerchantTg(context.Background(), s.branchID, "PHP", app.TgBefore{})
	noErr(t, err)
	for _, w := range p.Wallets {
		if w.Currency == "PHP" {
			return w
		}
	}
	return app.TgWallet{}
}

// day is the plan's day so far: taken, paid clicks, stopped.
func (s *tgShop) day(t *testing.T) (spent int64, clicks int, stopped bool) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(spent), 0), COALESCE(sum(clicks), 0), COALESCE(bool_or(stopped), false)
		FROM tg_day_spend WHERE plan_id = $1`, s.plan).Scan(&spent, &clicks, &stopped)
	noErr(t, err)
	return
}

// tgClick is a click from a browser of its own unless the input names one.
func tgClick(t *testing.T, token string, in app.TgClickInput) *app.TgClickResult {
	t.Helper()
	in.Token = token
	if in.Device == "" && in.CustomerID == 0 {
		in.Device = uniq("dev")
	}
	r, err := testApp.ClickTgAd(context.Background(), in)
	noErr(t, err)
	return r
}

// tgMall is the mall's list at the spot as a customer's browser asks.
func tgMall(t *testing.T, spot app.LatLng, mod func(*app.MallQuery)) []app.MallStore {
	t.Helper()
	q := app.MallQuery{At: &spot, Ads: true}
	if mod != nil {
		mod(&q)
	}
	l, err := testApp.MallStores(context.Background(), q)
	noErr(t, err)
	return l.Stores
}

// tgOrder is the list by the shops (stores of other tests far off, which
// do not deliver here, left out): which shop each card is, and the places
// of ads (from 1).
func tgOrder(t *testing.T, list []app.MallStore, shops []*tgShop) (order []int, ads map[int]string) {
	t.Helper()
	ads = map[int]string{}
	seen := map[string]bool{}
	for i, c := range list {
		if seen[c.Slug] {
			t.Fatalf("the card of %s twice in the list", c.Slug)
		}
		seen[c.Slug] = true
		k := slices.IndexFunc(shops, func(s *tgShop) bool { return s.slug == c.Slug })
		if k < 0 {
			if !c.NoDelivery || c.Ad != nil {
				t.Fatalf("another test's store %s in the list: %+v", c.Slug, c)
			}
			continue
		}
		order = append(order, k)
		if c.Ad != nil {
			if c.Ad.Token == "" {
				t.Fatalf("an ad with no token at %d", i+1)
			}
			ads[i+1] = c.Ad.Token
		}
	}
	return order, ads
}

// tgBookHour books the clicks not booked yet as made in an hour that
// ended (between 90 and 30 minutes ago, in the order they came), as the
// hourly run does.
func tgBookHour(t *testing.T, merchants ...int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE tg_clicks c SET created_at = date_trunc('hour', now()) - interval '90 minutes' + (c.id - x.first) * interval '1 millisecond'
		FROM (SELECT min(id) AS first FROM tg_clicks WHERE merchant_id = ANY($1) AND journal_id IS NULL) x
		WHERE c.merchant_id = ANY($1) AND c.journal_id IS NULL`, merchants)
	noErr(t, err)
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
}

// The places for ads (TG3) and who takes them (TG6, TG7, TG56): the
// bidders best first, each with its merchant, score and its card's place
// in the list without ads (from 0).
//
//	places: the 2nd, 6th, 11th, 17th, then every 10th; the k-th only with
//	  5k cards or more: 4 cards none; 5 → 2; 10 → 2, 6; 16 → 2, 6, 11;
//	  25 → up to 17; 27 → 27 too; 54 → 27, 37, 47
//	TG-S7: A is 1st without ads and the best bidder: it is ahead of the 2nd
//	  place, passed over, not charged; B takes it, its next is C (A is
//	  neither its next nor before it)
//	a bidder whose card is at the place itself is passed over too; B
//	  takes it and has no next: it pays the floor
//	TG-S9: A (6.50) and B (5.40) are one merchant's, C (3.30) another's:
//	  A takes the 2nd place, B the 6th; A's next is C, not its own B
//	A passed at the 2nd; B takes it; C's card is then 5th, ahead of the
//	  6th place: passed over too, so B has no next
func TestTgPlaces(t *testing.T) {
	for _, c := range []struct {
		n    int
		want []int
	}{{4, nil}, {5, []int{2}}, {9, []int{2}}, {10, []int{2, 6}}, {16, []int{2, 6, 11}}, {25, []int{2, 6, 11, 17}},
		{27, []int{2, 6, 11, 17, 27}}, {54, []int{2, 6, 11, 17, 27, 37, 47}}} {
		if got := app.TgSlots(c.n); !slices.Equal(got, c.want) {
			t.Fatalf("the places in %d cards: %v, want %v", c.n, got, c.want)
		}
	}
	type B = app.TgBidderForTest
	for _, c := range []struct {
		name string
		in   []B
		n    int
		want [][3]int // bidder, place, next
	}{
		{"TG-S7", []B{{1, 900, 0}, {2, 700, 3}, {3, 500, 4}}, 5, [][3]int{{1, 2, 2}}},
		{"at the place", []B{{1, 900, 1}, {2, 700, 3}}, 5, [][3]int{{1, 2, -1}}},
		{"TG-S9", []B{{1, 65000, 5}, {1, 54000, 6}, {2, 33000, 7}}, 10, [][3]int{{0, 2, 2}, {1, 6, 2}}},
		// B50a-3: the one next is not a shop ahead of the place anyway
		{"TG-S27", []B{{2, 77000, 3}, {1, 66000, 0}, {3, 33000, 4}}, 6, [][3]int{{0, 2, 2}}},
		{"ahead of a later place", []B{{1, 900, 0}, {2, 700, 3}, {3, 500, 4}}, 10, [][3]int{{1, 2, -1}}},
	} {
		if got := app.TgPlaceForTest(c.in, c.n, app.TgSlots(c.n)); !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The auction in 附近的店 (TG1, TG2, TG6, TG7, TG10, TG15, TG25, TG26,
// TG42): seven stores deliver to the customer, 100 m to 700 m away, and
// one 6 km away. Eight cards: one place, the 2nd.
//
//	the nearest (A) bids ₱5.00: 5.00 × 1.10 = 5.50, the best, but it is 1st
//	  already: passed over (TG6)
//	D bids ₱3.00: 3.30; E ₱2.00: 2.20; F ₱9.00 has no 推广金 (TG42); G, 6 km
//	  away (R 0.90), ₱1.00: 0.90 < the floor 1.00 (TG25)
//	D takes the 2nd place, its card leaving the 4th (TG7); its price: E's
//	  2.20 ÷ 1.10 = 2.00 → 2.00 + 0.01 = ₱2.01
//	the list: A, D (ad), B, C, E, F, the 7th, G
//	without ads the list is A to G as it always was (TG53); no ads in
//	  another order, a search, or for search engines (TG2, TG10)
//	the platform pauses D: E takes the place, no one after it: ₱1.00
//	D asks its 推广金 back: E takes the place until the request is withdrawn
//	ads off in the country: no ad; a card shown before is not charged
func TestTgAdsInTheMall(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	spot := tgSpot()
	var shops []*tgShop
	for i := range 7 {
		shops = append(shops, tgShopAt(t, spot, float64(100*(i+1)), nil))
	}
	shops = append(shops, tgShopAt(t, spot, -6000, nil))
	sa, sd, se, sf, sg := shops[0], shops[3], shops[4], shops[5], shops[7]
	for _, s := range []*tgShop{sa, sd, se, sg} {
		s.fund(t, 10000)
	}
	sa.bid(t, 500, 10000)
	sd.bid(t, 300, 10000)
	se.bid(t, 200, 10000)
	sf.bid(t, 900, 10000)
	sg.bid(t, 100, 10000)

	order, ads := tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 3, 1, 2, 4, 5, 6, 7}) || len(ads) != 1 || ads[2] == "" {
		t.Fatalf("the list with ads: %v, ads at %v", order, ads)
	}
	r := tgClick(t, ads[2], app.TgClickInput{IP: "198.51.100.7"})
	if !r.Counted || !r.Charged {
		t.Fatalf("D's ad clicked: %+v", r)
	}
	cs := sd.clicks(t)
	if len(cs) != 1 || cs[0].Price != 201 || cs[0].Bid != 300 || cs[0].E != 100 || cs[0].C != 100 || cs[0].R != 110 || cs[0].Quality != 110 ||
		cs[0].NextScore == nil || *cs[0].NextScore != 22000 || cs[0].Floor != 100 || cs[0].Slot != 2 || cs[0].Booked || !cs[0].Charged {
		t.Fatalf("D's click: %+v", cs)
	}
	// the token once: the same card again is not a click
	if r := tgClick(t, ads[2], app.TgClickInput{}); r.Counted {
		t.Fatalf("a card's token used twice: %+v", r)
	}
	if w := sd.wallet(t); w.Balance != 10000 || w.Pending != 201 || w.Available != 9799 {
		t.Fatalf("D's 推广金 after a click: %+v", w)
	}
	// seen: once a card
	_, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	n, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{ads[2], ads[2], "nonsense"}})
	noErr(t, err)
	if n != 1 {
		t.Fatalf("a card seen twice counted %d times", n)
	}
	if n, err = a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{ads[2]}}); err != nil || n != 0 {
		t.Fatalf("seen again: %d, %v", n, err)
	}

	// the order of the stores is the same with plans or without (TG53)
	if order, _ := tgOrder(t, tgMall(t, spot, func(q *app.MallQuery) { q.Ads = false }), shops); !slices.Equal(order, []int{0, 1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("the list without ads: %v", order)
	}
	for name, mod := range map[string]func(*app.MallQuery){
		"for search engines": func(q *app.MallQuery) { q.Ads = false },
		"nearest first":      func(q *app.MallQuery) { q.Sort = "distance" },
		"by score":           func(q *app.MallQuery) { q.Sort = "rating" },
		"a search":           func(q *app.MallQuery) { q.Q = "T" },
	} {
		for _, c := range tgMall(t, spot, mod) {
			if c.Ad != nil {
				t.Fatalf("%s: an ad on %s", name, c.Slug)
			}
		}
	}

	// the platform pauses D's plan: E takes the place at the floor
	_, err = a.PauseTgPlan(ctx, admin, sd.plan, true, "核实店铺资料")
	noErr(t, err)
	order, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 4, 1, 2, 3, 5, 6, 7}) || len(ads) != 1 {
		t.Fatalf("D paused: %v, ads at %v", order, ads)
	}
	if r := tgClick(t, ads[2], app.TgClickInput{}); !r.Charged {
		t.Fatalf("E's ad: %+v", r)
	}
	if cs := se.clicks(t); len(cs) != 1 || cs[0].Price != 100 || cs[0].NextScore != nil {
		t.Fatalf("E alone pays the floor: %+v", cs)
	}
	_, err = a.PauseTgPlan(ctx, admin, sd.plan, false, "")
	noErr(t, err)
	order, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 3, 1, 2, 4, 5, 6, 7}) {
		t.Fatalf("D again: %v", order)
	}

	// D's owner asks its 推广金 back: its plan stops while that waits (TG47),
	// a card shown before costs nothing; asked no more, D bids again
	f, err := a.AskTgRefund(ctx, sd.owner, sd.branchID, uniq("f"), app.TgRefundAsk{Amount: 5000, SendTo: "BDO 林某 0012 3456 7890"})
	noErr(t, err)
	order, _ = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 4, 1, 2, 3, 5, 6, 7}) {
		t.Fatalf("D asks its 推广金 back: %v", order)
	}
	if r := tgClick(t, ads[2], app.TgClickInput{}); !r.Counted || r.Charged {
		t.Fatalf("D's card while its 推广金 is asked back: %+v", r)
	}
	_, err = a.WithdrawTgRefund(ctx, sd.owner, sd.branchID, f.ID)
	noErr(t, err)
	order, ads = tgOrder(t, tgMall(t, spot, nil), shops)
	if !slices.Equal(order, []int{0, 3, 1, 2, 4, 5, 6, 7}) {
		t.Fatalf("D asks no more: %v", order)
	}

	// ads off in the Philippines: none, and a card shown before costs nothing
	_, err = a.SetTgCountry(ctx, admin, "PH", false)
	noErr(t, err)
	defer tgAdsOn(t)
	for _, c := range tgMall(t, spot, nil) {
		if c.Ad != nil {
			t.Fatalf("ads off: an ad on %s", c.Slug)
		}
	}
	if r := tgClick(t, ads[2], app.TgClickInput{}); !r.Counted || r.Charged {
		t.Fatalf("a card shown before ads went off: %+v", r)
	}
	if cs := sd.clicks(t); len(cs) != 3 || cs[0].Reason != "off" || cs[1].Reason != "off" || cs[0].Charged {
		t.Fatalf("D's clicks: %+v", cs)
	}
	tgAdsOn(t)
	walletClean(t)
}

// The clicks that do not count, each kept with why (TG31–TG37): tokens of
// this server under 30 minutes old, once; the merchant's own people; the
// same person on the same brand in 24 hours; more than 5 of a person's in
// a minute or 20 of a network's in ten; a person's 10 paid ones in a day;
// a plan turned off; 推广金 short. The price is the token's (TG27).
func TestTgClicksThatDoNotCount(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	var shops []*tgShop
	for i := range 11 {
		s := tgShopAt(t, spot, float64(100*(i+1)), nil)
		s.fund(t, 20000)
		s.bid(t, 300, 10000)
		shops = append(shops, s)
	}
	x, y := shops[0], shops[1]
	tok := x.token(201, 300, 0)

	// not this server's, too old, or with nobody's browser
	if r := tgClick(t, tok[:len(tok)-2]+"zz", app.TgClickInput{}); r.Counted {
		t.Fatalf("a token changed: %+v", r)
	}
	if r := tgClick(t, x.token(201, 300, 31*time.Minute), app.TgClickInput{}); r.Counted {
		t.Fatalf("a card shown 31 minutes ago: %+v", r)
	}
	_, err := a.ClickTgAd(ctx, app.TgClickInput{Token: tok, Device: "x"})
	wantCode(t, err, "VALIDATION")
	if len(x.clicks(t)) != 0 {
		t.Fatal("clicks that are not clicks were kept")
	}

	// the store's own owner, signed in to its office in the browser
	if r := tgClick(t, tok, app.TgClickInput{StaffID: x.owner.ID}); !r.Counted || r.Charged {
		t.Fatalf("the owner's click: %+v", r)
	}
	// a person, then the same person on the same brand
	dev := uniq("dev")
	if r := tgClick(t, x.token(201, 300, 0), app.TgClickInput{Device: dev}); !r.Charged {
		t.Fatalf("a person's first click: %+v", r)
	}
	for range 4 {
		if r := tgClick(t, x.token(201, 300, 0), app.TgClickInput{Device: dev}); !r.Counted || r.Charged {
			t.Fatalf("the same person again: %+v", r)
		}
	}
	// five clicks in the minute: the sixth, on another brand, is too fast
	if r := tgClick(t, y.token(150, 300, 0), app.TgClickInput{Device: dev}); r.Charged {
		t.Fatalf("a sixth click in a minute: %+v", r)
	}
	// twenty of a network in ten minutes, any of them: the next does not count
	netDev := uniq("net")
	for range 20 {
		tgClick(t, y.token(100, 300, 0), app.TgClickInput{Device: netDev, IP: "203.0.113.9"})
	}
	if r := tgClick(t, y.token(100, 300, 0), app.TgClickInput{IP: "203.0.113.9"}); r.Charged {
		t.Fatalf("the network's 21st click: %+v", r)
	}
	// a customer's ten paid clicks in a day, all stores: the 11th does not
	// count (five a minute, so they are spread out)
	cust, _ := customer(t)
	spread := func() {
		_, err := a.DB.Exec(ctx, `UPDATE tg_clicks SET created_at = created_at - interval '2 minutes'
			WHERE viewer = (SELECT viewer FROM tg_clicks WHERE plan_id = $1 ORDER BY id DESC LIMIT 1)`, shops[2].plan)
		noErr(t, err)
	}
	for i, s := range shops[2:] { // nine stores
		if i == 5 {
			spread()
		}
		if r := tgClick(t, s.token(110, 300, 0), app.TgClickInput{CustomerID: cust}); !r.Charged {
			t.Fatalf("the customer's click %d: %+v", i+1, r)
		}
	}
	// the tenth, on x, is paid; the eleventh, on y, is one too many
	spread()
	if r := tgClick(t, x.token(110, 300, 0), app.TgClickInput{CustomerID: cust}); !r.Charged {
		t.Fatalf("the customer's 10th click: %+v", r)
	}
	if r := tgClick(t, y.token(110, 300, 0), app.TgClickInput{CustomerID: cust}); !r.Counted || r.Charged {
		t.Fatalf("the customer's 11th click: %+v", r)
	}

	// the plan turned off by the owner; 推广金 short
	_, err = a.StopTgPlan(ctx, x.owner, x.branchID, x.brand)
	noErr(t, err)
	if r := tgClick(t, x.token(201, 300, 0), app.TgClickInput{}); r.Charged {
		t.Fatalf("a plan turned off: %+v", r)
	}
	poor := tgShopAt(t, spot, 50, nil)
	poor.fund(t, 150)
	poor.bid(t, 300, 10000)
	if r := tgClick(t, poor.token(201, 300, 0), app.TgClickInput{}); r.Charged {
		t.Fatalf("₱2.01 of ₱1.50: %+v", r)
	}

	reasons := func(s *tgShop) []string {
		var out []string
		for _, c := range slices.Backward(s.clicks(t)) {
			out = append(out, c.Reason)
		}
		return out
	}
	if got, want := reasons(x), []string{"staff", "", "again", "again", "again", "again", "", "off"}; !slices.Equal(got, want) {
		t.Fatalf("x's clicks: %q, want %q", got, want)
	}
	wantY := []string{"fast", ""}
	for range 19 {
		wantY = append(wantY, "again")
	}
	wantY = append(wantY, "net", "day_cap")
	if got := reasons(y); !slices.Equal(got, wantY) {
		t.Fatalf("y's clicks: %q, want %q", got, wantY)
	}
	if got := reasons(shops[2]); !slices.Equal(got, []string{""}) {
		t.Fatalf("the third store's clicks: %q", got)
	}
	if got := reasons(poor); !slices.Equal(got, []string{"short"}) {
		t.Fatalf("the poor store's click: %q", got)
	}
	// x: one paid at ₱2.01 and one at ₱1.10 = ₱3.11 (the tokens' prices)
	if spent, n, _ := x.day(t); spent != 311 || n != 2 {
		t.Fatalf("x's day: %d in %d clicks", spent, n)
	}
	if w := x.wallet(t); w.Pending != 311 || w.Available != 20000-311 {
		t.Fatalf("x's 推广金: %+v", w)
	}
	walletClean(t)
}

// TG-S5 (TG40): a day's budget is never passed.
//
//	budget ₱300.00, bid ₱5.00; 70 clicks at ₱4.25: 70 × 4.25 = ₱297.50
//	a click at ₱4.17: 297.50 + 4.17 = 301.67 > 300.00 → not charged, the
//	  plan stops for the day; the day took ₱297.50
//	then even ₱1.00 (298.50 would fit): stopped, not charged
//	the owner raises the budget to ₱400.00: 297.50 + 1.00 ≤ 400.00, the day
//	  goes on; ₱4.17 → 301.67 ≤ 400.00, charged
//	推广金 ₱500.00: 500.00 − 301.67 = ₱198.33 available, nothing booked yet
func TestTgBudgetLastClick(t *testing.T) {
	tgAdsOn(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 50000)
	s.bid(t, 500, 30000)
	for i := range 70 {
		if r := tgClick(t, s.token(425, 500, 0), app.TgClickInput{}); !r.Charged {
			t.Fatalf("click %d at ₱4.25: %+v", i+1, r)
		}
	}
	if spent, n, stopped := s.day(t); spent != 29750 || n != 70 || stopped {
		t.Fatalf("TG-S5 70 clicks: %d in %d, stopped %v", spent, n, stopped)
	}
	if r := tgClick(t, s.token(417, 500, 0), app.TgClickInput{}); !r.Counted || r.Charged {
		t.Fatalf("TG-S5 the click over the budget: %+v", r)
	}
	if spent, n, stopped := s.day(t); spent != 29750 || n != 70 || !stopped {
		t.Fatalf("TG-S5 after: %d in %d, stopped %v", spent, n, stopped)
	}
	if r := tgClick(t, s.token(100, 500, 0), app.TgClickInput{}); r.Charged {
		t.Fatalf("TG-S5 stopped for the day: %+v", r)
	}
	s.bid(t, 500, 40000)
	if _, _, stopped := s.day(t); stopped {
		t.Fatal("TG-S5 a higher budget: still stopped")
	}
	if r := tgClick(t, s.token(417, 500, 0), app.TgClickInput{}); !r.Charged {
		t.Fatalf("TG-S5 at ₱400.00: %+v", r)
	}
	if spent, n, _ := s.day(t); spent != 30167 || n != 71 {
		t.Fatalf("TG-S5 at the end: %d in %d", spent, n)
	}
	if w := s.wallet(t); w.Balance != 50000 || w.Pending != 30167 || w.Available != 19833 {
		t.Fatalf("TG-S5 推广金: %+v", w)
	}
	if got := s.clicks(t); got[1].Reason != "budget" || got[2].Reason != "budget" || got[2].Price != 417 {
		t.Fatalf("TG-S5 the clicks over the budget: %+v %+v", got[1], got[2])
	}
	walletClean(t)
}

// TG-S8 (TG53): an ad changes nothing of an order. The same basket ordered
// after a click on the store's ad and without one is the same order; the
// mall's fee is the same.
//
//	3 × ₱120.00 = 360.00 + packing 10.00 + delivery 49.00 − 满300减29 29.00
//	  = ₱390.00
//	fee: (360.00 + 10.00 − 29.00) × 5% = 341.00 × 5% = ₱17.05, each
func TestTgOrderFromAd(t *testing.T) {
	tgAdsOn(t)
	s := tgShopAt(t, tgSpot(), 100, func(in *app.SettingsInput) { in.PackagingFee = 1000 })
	s.promo(t, app.PromotionInput{Name: "满300减29", Kind: "amount_off", Threshold: 30000, Value: 2900})
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	basket := []app.QuoteLineInput{{ItemID: s.rice, Qty: 3}}

	cust, phone := customer(t)
	if r := tgClick(t, s.token(201, 300, 0), app.TgClickInput{CustomerID: cust}); !r.Charged {
		t.Fatalf("TG-S8 the click: %+v", r)
	}
	fromAd := s.orderAs(t, phone, false, basket)
	plain := s.order(t, false, basket)
	if fromAd.Totals.Subtotal != 36000 || fromAd.Totals.Discount != 2900 || fromAd.Totals.Total != 39000 {
		t.Fatalf("TG-S8 the order from the ad: %+v", fromAd.Totals)
	}
	if !reflect.DeepEqual(fromAd.Totals, plain.Totals) {
		t.Fatalf("TG-S8 from the ad %+v, without %+v", fromAd.Totals, plain.Totals)
	}
	fromAd, plain = s.deliver(t, fromAd), s.deliver(t, plain)
	for _, o := range []*app.Order{fromAd, plain} {
		if f := feeOf(t, o.ID); f.Base != 34100 || f.Fee != 1705 || f.Source != "mall" {
			t.Fatalf("TG-S8 the fee of %d: %+v", o.ID, f)
		}
	}
	s.owes(t, "TG-S8", 3410)
	if w := s.wallet(t); w.Balance != 10000 || w.Pending != 201 {
		t.Fatalf("TG-S8 the orders touched the 推广金: %+v", w)
	}
	walletClean(t)
}

// A click given back before its hour is booked never reaches the books;
// one given back after has its own journal (W74). Only one that was paid
// for, once.
func TestTgClickBack(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	tgClick(t, s.token(201, 300, 0), app.TgClickInput{})
	tgClick(t, s.token(150, 300, 0), app.TgClickInput{})
	tgClick(t, s.token(150, 300, 0), app.TgClickInput{StaffID: s.owner.ID})
	cs := s.clicks(t) // newest first: the owner's, ₱1.50, ₱2.01
	_, err := a.BackTgClick(ctx, admin, cs[0].ID, "店员自己点的", uniq("b"))
	wantCode(t, err, "TG_NOT_PAID")
	_, err = a.BackTgClick(ctx, admin, cs[2].ID, "x", uniq("b"))
	wantCode(t, err, "VALIDATION")
	key := uniq("b")
	c, err := a.BackTgClick(ctx, admin, cs[2].ID, "同一网段刷的", key)
	noErr(t, err)
	if c.BackedAt == nil || c.BackNote != "同一网段刷的" || c.Booked {
		t.Fatalf("given back before booked: %+v", c)
	}
	// the same request again answers the same; another is refused
	_, err = a.BackTgClick(ctx, admin, cs[2].ID, "同一网段刷的", key)
	noErr(t, err)
	_, err = a.BackTgClick(ctx, admin, cs[2].ID, "同一网段刷的", uniq("b"))
	wantCode(t, err, "TG_NOT_PAID")
	if w := s.wallet(t); w.Pending != 150 || w.Available != 9850 {
		t.Fatalf("one of two given back: %+v", w)
	}
	tgBookHour(t, s.merchantID)
	s.tg(t, "the hour booked", tgAccts{Balance: 9850, Paid: -10000, Spent: 150})
	_, err = a.BackTgClick(ctx, admin, cs[1].ID, "顾客误点", uniq("b"))
	noErr(t, err)
	s.tg(t, "given back after", tgAccts{Balance: 10000, Paid: -10000})
	var kinds []string
	for _, l := range tgJournals(t, s.merchantID) {
		kinds = append(kinds, l.Kind)
	}
	if !slices.Equal(kinds, []string{"tg_pay", "tg_charge", "tg_click_back"}) {
		t.Fatalf("the journals: %v", kinds)
	}
	// the day's spend does not go down: the budget was used (§18.2)
	if spent, n, _ := s.day(t); spent != 351 || n != 2 {
		t.Fatalf("the day: %d in %d", spent, n)
	}
	walletClean(t)
}

// What the checks catch of clicks and their books (W74, W75).
func TestTgClickCheckCatches(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	tgClick(t, s.token(201, 300, 0), app.TgClickInput{})
	tgClick(t, s.token(150, 300, 0), app.TgClickInput{})
	tgBookHour(t, s.merchantID)
	tgClick(t, s.token(120, 300, 0), app.TgClickInput{})
	walletClean(t)
	cs := s.clicks(t) // ₱1.20 not booked, ₱1.50, ₱2.01
	caught := func(what, rule string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), rule) {
			t.Fatalf("the check missed %s: %v", what, bad)
		}
	}
	tamper(t, `UPDATE tg_clicks SET created_at = created_at - interval '3 hours' WHERE id = $1`, cs[0].ID)
	caught("a paid click not booked", "W74 click")
	tamper(t, `UPDATE tg_clicks SET created_at = created_at + interval '3 hours' WHERE id = $1`, cs[0].ID)
	tamper(t, `UPDATE tg_clicks SET price = 140 WHERE id = $1`, cs[1].ID)
	caught("a click off its journal's amount", "W74 tg_charge")
	tamper(t, `UPDATE tg_clicks SET price = 150 WHERE id = $1`, cs[1].ID)
	tamper(t, `UPDATE tg_day_spend SET spent = spent - 1 WHERE plan_id = $1`, s.plan)
	caught("a day's spend off its clicks", "W75 plan")
	tamper(t, `UPDATE tg_day_spend SET spent = spent + 1 WHERE plan_id = $1`, s.plan)
	// (a price over the bid or under the floor, or over the day's budget,
	// the table itself refuses)
	tamper(t, `UPDATE tg_clicks SET spent_before = spent_before + 1 WHERE id = $1`, cs[1].ID)
	caught("a click's day so far off the clicks before it", "W75 click")
	tamper(t, `UPDATE tg_clicks SET spent_before = spent_before - 1 WHERE id = $1`, cs[1].ID)
	walletClean(t)
}

// TG42: the owner is told once that the 推广金 cannot pay one more click
// (the plans stopped) or holds less than three days of the budgets, and
// told again only after it was back above.
func TestTgTells(t *testing.T) {
	tgAdsOn(t)
	ctx := context.Background()
	s := tgShopAt(t, tgSpot(), 0, nil)
	s.bid(t, 300, 5000) // ₱3.00 a click, ₱50.00 a day: three days ₱150.00
	s.fund(t, 200)
	notes := func(like string) int {
		t.Helper()
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'community_store_note'
			AND (payload->>'branch_id')::bigint = $1 AND payload->>'text' LIKE $2`, s.branchID, like).Scan(&n))
		return n
	}
	tells := func() string {
		t.Helper()
		var kinds string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT COALESCE(string_agg(kind, ',' ORDER BY kind), '') FROM tg_tells WHERE merchant_id = $1`,
			s.merchantID).Scan(&kinds))
		return kinds
	}
	_, err := testApp.TgCharge(ctx)
	noErr(t, err)
	// ₱2.00 left, below one click of ₱3.00: told it stopped, not also that it is low
	if got := tells(); got != "low,out" {
		t.Fatalf("marks %q, want low,out", got)
	}
	if n, low := notes("%推广金只剩 ₱2，不够付一次点击（最低出价 ₱3）%"), notes("%不到三天的预算%"); n != 1 || low != 0 {
		t.Fatalf("notes: stopped %d, low %d; want 1, 0", n, low)
	}
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
	if n := notes("%不够付一次点击%"); n != 1 {
		t.Fatalf("told %d times, want once", n)
	}
	// ₱100.00: clicks again, still under three days, said already
	s.fund(t, 9800)
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
	if got := tells(); got != "low" {
		t.Fatalf("marks %q, want low", got)
	}
	if n, low := notes("%不够付一次点击%"), notes("%不到三天的预算%"); n != 1 || low != 0 {
		t.Fatalf("notes: stopped %d, low %d; want 1, 0", n, low)
	}
	// ₱200.00: above three days, the marks go; spending down tells again
	s.fund(t, 10000)
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
	if got := tells(); got != "" {
		t.Fatalf("marks %q, want none", got)
	}
	_, err = testApp.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 7000, NearbyBid: 300})
	noErr(t, err)
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
	if n := notes("%推广金还剩 ₱200，不到三天的预算（每天合计 ₱70）%"); n != 1 {
		t.Fatalf("low told %d times, want once", n)
	}
	// a plan turned off: nothing to tell about, the mark goes
	_, err = testApp.StopTgPlan(ctx, s.owner, s.branchID, s.brand)
	noErr(t, err)
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
	if got := tells(); got != "" {
		t.Fatalf("marks %q after the plan stopped, want none", got)
	}
}
