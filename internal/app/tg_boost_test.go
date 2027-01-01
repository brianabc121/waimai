package app_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 推一推 (docs/LISTING_ADS_DESIGN.md §7–§9, TG80–TG91; W81, W82 of
// docs/BALANCE_CHECK.md): a person promotes a listing of their own out of
// their own 推广金, in the same auction as the stores. The samples worked by
// hand are TG-S19, TG-S21 (internal/pricing), TG-S24 and B-S99, B-S101
// (balance_check_test.go); here the list, the clicks and the refusals.

// tgcFunded makes a person a week old (TG75) and puts so much in their
// 推广金, confirmed by the platform.
func tgcFunded(t *testing.T, id, amount int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id = $1`, id)
	noErr(t, err)
	if amount > 0 {
		p := tgcSay(t, id, feePayAccount(t).ID, amount, "7788")
		_, err := testApp.ConfirmTgcTopup(ctx, adminActor(t), p.ID, 0, "", false, uniq("c"))
		noErr(t, err)
	}
}

// tgMarket is a city of 二手 where a seller may list ten things a day,
// its ads on (the floor ₱0.50).
func tgMarket(t *testing.T) *market {
	t.Helper()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.ListingsDay, r.ListingsLive = app.ChannelLevel{20, 20, 20}, app.ChannelLevel{50, 50, 50}
	})
	tgChannelHere(t, m.p.cc, "market", 50, 5000)
	return m
}

// tgThing is a thing a seller sells in pesos, k thousandths of a degree
// north of the circle's middle (shown where it is, so the list's order is
// the test's): 4 photos 25, how worn 10, a body of 30 characters or more
// 15, where to meet 15 (TG84): 65, and 10 more with two good reviews.
func (m *market) tgThing(t *testing.T, who int64, title string, k int) int64 {
	t.Helper()
	ctx := context.Background()
	in := m.listingIn(t, who, title)
	in.Photos = nil
	for range 4 {
		in.Photos = append(in.Photos, upload(t, who, marketPic(t)))
	}
	in.Body = "双门冰箱用了两年，制冷很好没有异味，因为回国所以便宜出，可以先看货再付钱。"
	in.MeetNote = "Greenbelt 1 门口"
	in.Lat = m.p.lat + 0.001*float64(k)
	out, err := testApp.CreateListing(ctx, who, in, uniq("k"))
	noErr(t, err)
	if out.Status != "published" {
		t.Fatalf("the thing is %s %v", out.Status, out.Flags)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE market_listings SET currency = 'PHP', shown_lat = lat, shown_lng = lng WHERE id = $1`, out.ID)
	noErr(t, err)
	return out.ID
}

// tgcToken is a card of a person's ad as the auction signs it: its 推一推,
// at the price given.
func tgcToken(b *app.TgBoost, person, bid, price int64) string {
	return testApp.TgTokenForTest(app.TgCardForTest{Boost: b.ID, Person: person, Currency: "PHP", Slot: 1, Bid: bid, Floor: 50, Price: price,
		Q: 100, Kind: b.Kind, Ch: b.Channel, Tk: b.TargetKind, Ti: b.TargetID})
}

// tgcBookHour books the people's paid clicks as if their hour ended an
// hour and a half ago (W81), as tgBookHour the stores'.
func tgcBookHour(t *testing.T, people ...int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE tgc_clicks c SET created_at = date_trunc('hour', now()) - interval '90 minutes' + (c.id - x.first) * interval '1 millisecond'
		FROM (SELECT min(id) AS first FROM tgc_clicks WHERE customer_id = ANY($1) AND journal_id IS NULL) x
		WHERE c.customer_id = ANY($1) AND c.journal_id IS NULL`, people)
	noErr(t, err)
	_, err = testApp.TgCharge(ctx)
	noErr(t, err)
}

// tgcClickRow is a click of the person's 推一推 as the database keeps it.
type tgcClickRow struct {
	price, quality       int64
	e, c, r, slot        int
	charged              bool
	reason               string
	spentBefore, budget  *int64
	totalBefore, inTotal *int64
}

func lastTgcClick(t *testing.T, boost int64) tgcClickRow {
	t.Helper()
	var k tgcClickRow
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT price, quality, q_e, q_c, q_r, slot, charged, reason, spent_before, budget,
			total_before, total FROM tgc_clicks WHERE boost_id = $1 ORDER BY id DESC LIMIT 1`, boost).
		Scan(&k.price, &k.quality, &k.e, &k.c, &k.r, &k.slot, &k.charged, &k.reason, &k.spentBefore, &k.budget, &k.totalBefore, &k.inTotal))
	return k
}

// 二手 (§5.1, TG77, TG84–TG91): a person's 推一推 on their fridge, nine
// things found by a search for "冰箱" in the circle, the fridge the last of
// them: it comes to the 1st place for a search, marked as the person's
// own; q 1.10 × 1.16 × 1.20 = 1.53 as TG-S19, alone, so the floor ₱0.50.
// Their own click and the same person again are not paid; 最新 and a list
// asked without ads show none. The day's most (TG-S21): ₱20.00 a day, 3
// days, ₱0.80 a click; 0.50 + 0.80 × 23 + 0.70 = 19.60 taken, then a click
// of ₱0.62 would make 20.22: not paid, the day stops; nothing more that
// day, and no ad. The hour books 19.60 on one tgc_charge (W81, W82).
func TestTgBoostMarket(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	plaza := plazaOf(t, m.s)
	filler := m.seller(t)
	var others []int64
	for k := 1; k <= 8; k++ {
		others = append(others, m.tgThing(t, filler, word("旧家电 "), k))
	}
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	fridge := m.tgThing(t, amy, "冰箱 双门 九成新 "+word(""), 9)
	ref := strconv.FormatInt(fridge, 10)
	for _, l := range others[:2] {
		buyer, _ := customer(t)
		_, err := a.DB.Exec(ctx, `INSERT INTO market_reviews (listing_id, from_id, to_id, role, rating) VALUES ($1, $2, $3, 'seller', 'good')`,
			l, buyer, amy)
		noErr(t, err)
	}
	// C as TG-S19: 12 clicks of 300 shown, the city's 3%
	_, err := a.DB.Exec(ctx, `INSERT INTO tg_item_rates (target_kind, target_id, clicks, shows, city_clicks, city_shows, c, day)
		VALUES ('market', $1, 12, 300, 90, 3000, 116, (now() AT TIME ZONE 'UTC')::date)`, fridge)
	noErr(t, err)

	// the page before it begins (§9.2): it may, 75 complete, the floor and
	// the least a day of pesos (Q9), all the 推广金 to spend
	offer, err := a.TgBoostOfferOf(ctx, amy, "market", ref)
	noErr(t, err)
	if len(offer.Target.Why) != 0 || offer.Target.Complete.Score != 75 || offer.Floor != 50 || offer.MinDaily != 2000 || offer.Available != 20000 ||
		offer.Suggested != 75 || offer.On != nil {
		t.Fatalf("the offer: %+v %+v", offer, offer.Target)
	}
	_, err = a.TgBoostOfferOf(ctx, filler, "market", ref)
	wantCode(t, err, "NOT_FOUND")
	in := app.TgBoostInput{TargetKind: "market", Ref: ref, Daily: 1999, Days: 3, Bid: 80}
	_, err = a.StartTgBoost(ctx, amy, uniq("b"), in)
	wantCode(t, err, "TG_DAILY_LOW")
	in.Daily, in.Bid = 2000, 49
	_, err = a.StartTgBoost(ctx, amy, uniq("b"), in)
	wantCode(t, err, "TG_BID_LOW")
	in.Bid, in.Days = 80, 2
	if _, err := a.StartTgBoost(ctx, amy, uniq("b"), in); codeOf(err) != "VALIDATION" {
		t.Fatalf("2 days: %v", err)
	}
	in.Days = 3
	b, err := a.StartTgBoost(ctx, amy, uniq("b"), in)
	noErr(t, err)
	if b.Status != "on" || b.Daily != 2000 || b.Days != 3 || b.Total() != 6000 || b.Bid != 80 || b.Channel != "market" || b.Kind != "market" ||
		b.Currency != "PHP" {
		t.Fatalf("the 推一推: %+v", b)
	}
	_, err = a.StartTgBoost(ctx, amy, uniq("b"), in)
	wantCode(t, err, "TG_BOOST_ON")

	q := app.ListingQuery{PlazaID: plaza, Q: "冰箱", Ads: true}
	adOf := func(step string) *app.ListingAd {
		t.Helper()
		page, err := a.Listings(ctx, q)
		noErr(t, err)
		var ad *app.ListingAd
		n := 0
		for k, l := range page.Listings {
			if l.Ad != nil {
				n++
				if l.ID != fridge || k != 0 {
					t.Fatalf("%s: an ad of %d at %d", step, l.ID, k)
				}
				ad = l.Ad
			}
		}
		if len(page.Listings) != 9 || n > 1 || page.More || page.Next != 9 {
			t.Fatalf("%s: %d things, %d ads, more %v next %d", step, len(page.Listings), n, page.More, page.Next)
		}
		return ad
	}
	ad := adOf("the search")
	if ad == nil || !ad.Person || ad.By != "" || ad.Kind != "market" {
		t.Fatalf("the person's ad: %+v", ad)
	}
	// seen once a card (its 推一推's numbers and the thing's, for C)
	for range 2 {
		n, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{ad.Token}})
		noErr(t, err)
		if n > 1 {
			t.Fatalf("seen %d", n)
		}
	}
	var shown int
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(shows), 0)::int FROM tg_item_shows WHERE target_kind = 'market' AND target_id = $1`, fridge).
		Scan(&shown))
	if shown != 1 {
		t.Fatalf("the thing seen %d times as an ad", shown)
	}
	// reported as the thing is, not as a store's ad
	err = a.ReportTgAd(ctx, app.TgReportInput{Token: ad.Token, Device: uniq("dev"), Reason: "wrong"})
	wantCode(t, err, "TG_REPORT_LISTING")
	// none by 最新, none asked without ads (TG63, Q6)
	for _, mod := range []func(*app.ListingQuery){func(x *app.ListingQuery) { x.Tab = "new" }, func(x *app.ListingQuery) { x.Ads = false }} {
		x := q
		mod(&x)
		page, err := a.Listings(ctx, x)
		noErr(t, err)
		for _, l := range page.Listings {
			if l.Ad != nil {
				t.Fatalf("an ad in %+v", x)
			}
		}
	}

	// the seller's own click, then a buyer's: q 1.53, alone so the floor
	r := tgClick(t, ad.Token, app.TgClickInput{CustomerID: amy})
	if !r.Counted || r.Charged || lastTgcClick(t, b.ID).reason != "self" {
		t.Fatalf("their own click: %+v %+v", r, lastTgcClick(t, b.ID))
	}
	buyer, _ := customer(t)
	if r := tgClick(t, adOf("again").Token, app.TgClickInput{CustomerID: buyer}); !r.Charged {
		t.Fatalf("a buyer's click: %+v", r)
	}
	k := lastTgcClick(t, b.ID)
	if k.price != 50 || k.quality != 153 || k.e != 110 || k.c != 116 || k.r != 120 || k.slot != 1 || *k.budget != 2000 || *k.spentBefore != 0 ||
		*k.inTotal != 6000 || *k.totalBefore != 0 {
		t.Fatalf("the click: %+v", k)
	}
	if r := tgClick(t, adOf("the same buyer").Token, app.TgClickInput{CustomerID: buyer}); r.Charged || lastTgcClick(t, b.ID).reason != "again" {
		t.Fatalf("the same buyer again: %+v", r)
	}

	// TG-S21: 0.50 + 0.80 × 23 + 0.70 = 19.60, then 0.62 is over 20.00
	for range 23 {
		if r := tgClick(t, tgcToken(b, amy, 80, 80), app.TgClickInput{}); !r.Charged {
			t.Fatalf("TG-S21 a click at 0.80: %+v %+v", r, lastTgcClick(t, b.ID))
		}
	}
	if r := tgClick(t, tgcToken(b, amy, 80, 70), app.TgClickInput{}); !r.Charged || *lastTgcClick(t, b.ID).spentBefore != 1890 {
		t.Fatalf("TG-S21 the click at 0.70 after 18.90: %+v", lastTgcClick(t, b.ID))
	}
	if r := tgClick(t, tgcToken(b, amy, 80, 62), app.TgClickInput{}); r.Charged || lastTgcClick(t, b.ID).reason != "budget" {
		t.Fatalf("TG-S21 19.60 + 0.62: %+v %+v", r, lastTgcClick(t, b.ID))
	}
	if r := tgClick(t, tgcToken(b, amy, 80, 40), app.TgClickInput{}); r.Charged || lastTgcClick(t, b.ID).reason != "budget" {
		t.Fatalf("TG-S21 the day stopped: %+v", r)
	}
	var spent, clicks int64
	var stopped bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT spent, clicks, stopped FROM tgc_day_spend WHERE boost_id = $1`, b.ID).Scan(&spent, &clicks, &stopped))
	if spent != 1960 || clicks != 25 || !stopped {
		t.Fatalf("TG-S21 the day: %d in %d clicks, stopped %v; hand-worked 19.60 in 25", spent, clicks, stopped)
	}
	if adOf("the day full") != nil {
		t.Fatal("TG-S21 an ad once the day is full")
	}
	mine, err := a.MyTgBoosts(ctx, amy, 0)
	noErr(t, err)
	if len(mine.Boosts) != 1 || mine.Boosts[0].Today != 1960 || mine.Boosts[0].Spent != 1960 || mine.Boosts[0].Clicks != 25 ||
		mine.Boosts[0].Shows != 1 {
		t.Fatalf("我的推广: %+v", mine.Boosts[0])
	}
	// what is paid and not booked is not to spend (TG93): 200.00 − 19.60
	offer, err = a.TgBoostOfferOf(ctx, amy, "market", ref)
	noErr(t, err)
	if offer.Available != 18040 || offer.On == nil || offer.On.ID != b.ID {
		t.Fatalf("the offer with the clicks: %+v", offer)
	}
	tgc(t, "TG-S21 not booked", amy, tgcAccts{Balance: 20000, Paid: -20000})
	tgcBookHour(t, amy)
	tgc(t, "TG-S21 the hour", amy, tgcAccts{Balance: 18040, Paid: -20000, Spent: 1960})
	lines := tgcJournals(t, amy)
	if last := lines[len(lines)-1]; last.Kind != "tgc_charge" || last.Balance != -1960 || last.Other != "tgc_spent" || last.OtherBy != 1960 ||
		last.Note != "25 次点击" {
		t.Fatalf("TG-S21 the hour's journal: %+v", last)
	}
	// stopped: no ad, a new one may begin
	stoppedB, err := a.StopTgBoost(ctx, amy, b.ID)
	noErr(t, err)
	if stoppedB.Status != "stopped" || stoppedB.StoppedBy != "self" {
		t.Fatalf("stopped: %+v", stoppedB)
	}
	walletClean(t)
}

// TG-S24 (TG42, TG93): the 推广金 holds ₱0.50, the bid is ₱0.80: the
// 推一推 takes no part in the auction, shows no ad, is not paid, and the
// person is told once (not again at the next hour).
func TestTgBoostShort(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	plaza := plazaOf(t, m.s)
	filler := m.seller(t)
	for k := 1; k <= 6; k++ {
		m.tgThing(t, filler, word("旧家电 "), k)
	}
	ben := m.seller(t)
	tgcFunded(t, ben, 10000)
	thing := m.tgThing(t, ben, "冰箱 "+word(""), 9)
	b, err := a.StartTgBoost(ctx, ben, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: strconv.FormatInt(thing, 10), Daily: 20000,
		Days: 1, Bid: 80})
	noErr(t, err)
	shows := func() bool {
		t.Helper()
		page, err := a.Listings(ctx, app.ListingQuery{PlazaID: plaza, Ads: true})
		noErr(t, err)
		for _, l := range page.Listings {
			if l.Ad != nil && l.ID == thing {
				return true
			}
		}
		return false
	}
	if !shows() {
		t.Fatal("TG-S24 the ad with ₱100.00")
	}
	// one click of 99.50 leaves 0.50
	if r := tgClick(t, tgcToken(b, ben, 9950, 9950), app.TgClickInput{}); !r.Charged {
		t.Fatalf("TG-S24 the click of 99.50: %+v", lastTgcClick(t, b.ID))
	}
	if shows() {
		t.Fatal("TG-S24 an ad with ₱0.50 at a bid of ₱0.80")
	}
	if r := tgClick(t, tgcToken(b, ben, 80, 80), app.TgClickInput{}); r.Charged || lastTgcClick(t, b.ID).reason != "short" {
		t.Fatalf("TG-S24 a card shown before: %+v", lastTgcClick(t, b.ID))
	}
	told := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id = $1 AND starts_with(msg_key, 'tgc_out:')`, ben).Scan(&n))
		return n
	}
	tgcBookHour(t, ben)
	tgc(t, "TG-S24 booked", ben, tgcAccts{Balance: 50, Paid: -10000, Spent: 9950})
	if told() != 1 {
		t.Fatalf("TG-S24 told %d times", told())
	}
	_, err = a.TgCharge(ctx)
	noErr(t, err)
	if told() != 1 {
		t.Fatalf("TG-S24 told again: %d", told())
	}
	_, err = a.StopTgBoost(ctx, ben, b.ID)
	noErr(t, err)
	walletClean(t)
}

// What keeps a listing from 推一推 (TG75, TG77): another's, given away,
// reserved, a category the platform took out, a new account, one barred;
// five at once at most; nothing while the 推广金 is being paid back (TG95),
// and asking it back stops those on.
func TestTgBoostRefusals(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	cy := m.seller(t)
	var things []string
	for k := 1; k <= 6; k++ {
		things = append(things, strconv.FormatInt(m.tgThing(t, cy, word("台灯 "), k), 10))
	}
	in := func(ref string) app.TgBoostInput {
		return app.TgBoostInput{TargetKind: "market", Ref: ref, Daily: 2000, Days: 1, Bid: 50}
	}
	why := func(ref string) []string {
		t.Helper()
		o, err := a.TgBoostOfferOf(ctx, cy, "market", ref)
		noErr(t, err)
		return o.Target.Why
	}
	// a day old: not yet, and nothing to spend
	if w := why(things[0]); len(w) != 1 || w[0] != "new_account" {
		t.Fatalf("a new account: %v", w)
	}
	_, err := a.StartTgBoost(ctx, cy, uniq("b"), in(things[0]))
	wantCode(t, err, "TG_BOOST_NOT_OK")
	tgcFunded(t, cy, 0)
	_, err = a.StartTgBoost(ctx, cy, uniq("b"), in(things[0]))
	wantCode(t, err, "TG_SHORT")
	tgcFunded(t, cy, 10000)
	// given away, reserved, its category off
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET free = true, price = 0 WHERE id = $1`, things[1])
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET phase = 'reserved' WHERE id = $1`, things[2])
	noErr(t, err)
	if w := why(things[1]); len(w) != 1 || w[0] != "free" {
		t.Fatalf("given away: %v", w)
	}
	if w := why(things[2]); len(w) != 1 || w[0] != "reserved" {
		t.Fatalf("reserved: %v", w)
	}
	cats, err := a.SetTgMarketCat(ctx, admin, app.TgMarketCat{Category: "furniture", Rule: "no", Note: "测试"})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_market_cats WHERE category = 'furniture'`)
	})
	if len(cats) == 0 {
		t.Fatal("the categories")
	}
	if w := why(things[0]); len(w) != 1 || w[0] != "category" {
		t.Fatalf("its category off: %v", w)
	}
	_, err = a.SetTgMarketCat(ctx, admin, app.TgMarketCat{Category: "furniture", Rule: "ok"})
	noErr(t, err)
	// five at once
	var on []*app.TgBoost
	for _, ref := range []string{things[0], things[3], things[4], things[5]} {
		b, err := a.StartTgBoost(ctx, cy, uniq("b"), in(ref))
		noErr(t, err)
		on = append(on, b)
	}
	key := uniq("b")
	again, err := a.StartTgBoost(ctx, cy, key, in(things[1]))
	if err == nil {
		t.Fatalf("given away promoted: %+v", again)
	}
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET free = false, price = 50000 WHERE id = $1`, things[1])
	noErr(t, err)
	fifth, err := a.StartTgBoost(ctx, cy, key, in(things[1]))
	noErr(t, err)
	same, err := a.StartTgBoost(ctx, cy, key, in(things[1]))
	noErr(t, err)
	if same.ID != fifth.ID {
		t.Fatal("the same key, another 推一推")
	}
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET phase = 'selling' WHERE id = $1`, things[2])
	noErr(t, err)
	_, err = a.StartTgBoost(ctx, cy, uniq("b"), in(things[2]))
	wantCode(t, err, "TG_BOOST_MOST")
	// asking the 推广金 back stops every one on, and none begins meanwhile
	f, err := a.AskTgcRefund(ctx, cy, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
	noErr(t, err)
	mine, err := a.MyTgBoosts(ctx, cy, 0)
	noErr(t, err)
	for _, b := range mine.Boosts {
		if b.Status != "stopped" || b.StoppedBy != "refund" {
			t.Fatalf("asked back: %+v", b)
		}
	}
	_, err = a.StartTgBoost(ctx, cy, uniq("b"), in(things[2]))
	wantCode(t, err, "TG_REFUND_WAITING")
	_, err = a.WithdrawTgcRefund(ctx, cy, f.ID)
	noErr(t, err)
	// barred: none begins, the 推广金 stays
	blk, err := a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "刷点击"})
	noErr(t, err)
	if w := why(things[2]); len(w) != 1 || w[0] != "blocked" {
		t.Fatalf("barred: %v", w)
	}
	tgc(t, "barred", cy, tgcAccts{Balance: 10000, Paid: -10000})
	noErr(t, a.LiftTgcBlock(ctx, admin, blk.ID, "查过了，不是刷的"))
	// a colleague did it first: said so (review 1184f67 F25a-10)
	wantCode(t, a.LiftTgcBlock(ctx, admin, blk.ID, "查过了，不是刷的"), "TG_LIFTED")
	wantCode(t, a.LiftTgcBlock(ctx, admin, 1<<50, "查过了，不是刷的"), "NOT_FOUND")
	if w := why(things[2]); len(w) != 0 {
		t.Fatalf("lifted: %v", w)
	}
	_ = on
	walletClean(t)
}

// A person's own home (§5.1, TG93): its 推一推 bids in the homes' list as
// a store's plan does, the person's card marked as their own; the homes'
// floor ₱2.00 and R 1.0 (TG86). Asking without ads shows none.
func TestTgBoostHome(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.NewHeld = 0, 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	filler := h.tgAgency(t, 0.006, 0)
	for i := range 8 {
		filler.home(t, h, 1, 2000000, i, 100, 100)
	}
	dee := h.lister(t)
	tgcFunded(t, dee, 20000)
	saved := h.listHome(t, dee, h.homeIn(t, dee))
	id, status, _ := houseRow(t, saved.Code)
	if status != "published" {
		t.Fatalf("the person's home is %s", status)
	}
	// listed before the agency's: the last of the list by 最新; all TG84
	// asks but a video and "the same" seen (80)
	fees := `{"assoc": {"how": "in"}, "utilities": {"how": "meter"}, "internet": {"how": "has"}, "parking": {"how": "none"}}`
	_, err := a.DB.Exec(ctx, `UPDATE house_listings SET currency = 'PHP', first_published_at = now() - interval '50 days',
			created_at = now() - interval '50 days', fees = $2::jsonb, min_months = 6, pets = 'no', cook = 'electric',
			photos = (SELECT jsonb_agg(x.photos->0) FROM house_listings x, generate_series(1, 8) WHERE x.id = $1)
		WHERE id = $1`, id, fees)
	noErr(t, err)
	offer, err := a.TgBoostOfferOf(ctx, dee, "house", saved.Code)
	noErr(t, err)
	if len(offer.Target.Why) != 0 || offer.Floor != 200 || offer.Target.BidKind != "homes_rent" || offer.Target.Complete.Score < 40 {
		t.Fatalf("the offer: %+v %+v", offer, offer.Target)
	}
	b, err := a.StartTgBoost(ctx, dee, uniq("b"), app.TgBoostInput{TargetKind: "house", Ref: saved.Code, Daily: 2000, Days: 7, Bid: 300})
	noErr(t, err)
	if b.Channel != "homes" || b.Kind != "homes_rent" || b.Ref != saved.Code {
		t.Fatalf("the 推一推: %+v", b)
	}
	q := app.HouseQuery{PlazaID: plazaOf(t, h.s), Ads: true}
	page, err := a.Houses(ctx, q)
	noErr(t, err)
	codes, ads := houseCodes(page)
	if len(codes) != 9 || codes[1] != saved.Code || len(ads) != 1 || !ads[saved.Code].Person || ads[saved.Code].By != "" {
		t.Fatalf("the homes: %v %v", codes, ads)
	}
	if r := tgClick(t, ads[saved.Code].Token, app.TgClickInput{}); !r.Charged {
		t.Fatalf("a click on the person's home: %+v", r)
	}
	if k := lastTgcClick(t, b.ID); k.price != 200 || k.r != 100 || k.slot != 2 {
		t.Fatalf("the click: %+v", k)
	}
	q.Ads = false
	page, err = a.Houses(ctx, q)
	noErr(t, err)
	if _, ads := houseCodes(page); len(ads) != 0 {
		t.Fatalf("ads asked without: %v", ads)
	}
	tgcBookHour(t, dee)
	tgc(t, "the home's click", dee, tgcAccts{Balance: 19800, Paid: -20000, Spent: 200})
	walletClean(t)
}

// What the checks of the clicks catch (W81, W82): a paid click not booked
// two hours on, a tgc_charge not the sum of its clicks, a day that says it
// took another sum, a click whose day before it is not the clicks before.
func TestTgcClicksCheckCatches(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	thing := m.tgThing(t, amy, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, amy, uniq("b"), app.TgBoostInput{TargetKind: "market", Ref: strconv.FormatInt(thing, 10), Daily: 2000, Days: 3,
		Bid: 80})
	noErr(t, err)
	for _, p := range []int64{62, 55} {
		if r := tgClick(t, tgcToken(b, amy, 80, p), app.TgClickInput{}); !r.Charged {
			t.Fatalf("a click: %+v", r)
		}
	}
	tgcBookHour(t, amy)
	walletClean(t)
	caught := func(what, rule string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), rule) {
			t.Fatalf("the check missed %s: %v", what, bad)
		}
	}
	tamper(t, `UPDATE tgc_day_spend SET spent = spent + 1 WHERE boost_id = $1`, b.ID)
	caught("a day that took another sum", "W82 推一推")
	tamper(t, `UPDATE tgc_day_spend SET spent = spent - 1 WHERE boost_id = $1`, b.ID)
	tamper(t, `UPDATE tgc_clicks SET spent_before = 1 WHERE boost_id = $1 AND price = 55`, b.ID)
	caught("a click whose day before it is not the clicks before", "W82 click")
	tamper(t, `UPDATE tgc_clicks SET spent_before = 62 WHERE boost_id = $1 AND price = 55`, b.ID)
	walletClean(t)
	tamper(t, `UPDATE tgc_clicks SET journal_id = NULL WHERE boost_id = $1 AND price = 55`, b.ID)
	caught("a booked click taken off its journal", "W81 tgc_charge")
	caught("so a paid click not booked", "W81 click")
	tamper(t, `UPDATE tgc_clicks SET journal_id = (SELECT journal_id FROM tgc_clicks WHERE boost_id = $1 AND price = 62) WHERE boost_id = $1
		AND price = 55`, b.ID)
	walletClean(t)
}
