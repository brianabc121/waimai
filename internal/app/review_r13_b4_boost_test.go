package app_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The R13 review's fixes of 推一推 (batch 4, the B50d items of
// docs/reviews/R13-bea0966.md §7.4). TG-S33 of docs/PRICING_CHECK.md §4 is
// worked by hand here.

// thingAt is a thing of the person's as 推一推 asks for it.
func thingAt(id, daily int64, days int, bid int64) app.TgBoostInput {
	return app.TgBoostInput{TargetKind: "market", Ref: strconv.FormatInt(id, 10), Daily: daily, Days: days, Bid: bid}
}

// B50d-1, TG-S33: a day stopped at its most goes on the same day once the
// person raises the most a day far enough for a click at the bid. ₱20.00 a
// day, ₱0.80 a click; 0.80 × 23 + 0.60 × 2 = 19.60 taken, a click of 0.62
// (20.22) stops the day:
//
//	raised to 20.30: 19.60 + 0.80 = 20.40 is over it, still stopped
//	raised to 20.40: goes on; 0.62 → 20.22; then 0.50 → 20.72, over: stops
//
// The hour books 20.22.
func TestR13TgDayRaised(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	filler := m.seller(t)
	for k := 1; k <= 8; k++ {
		m.tgThing(t, filler, word("旧家电 "), k)
	}
	amy := m.seller(t)
	tgcFunded(t, amy, 20000)
	fridge := m.tgThing(t, amy, "冰箱 "+word(""), 9)
	b, err := a.StartTgBoost(ctx, amy, uniq("b"), thingAt(fridge, 2000, 3, 80))
	noErr(t, err)
	click := func(price int64) bool {
		t.Helper()
		return tgClick(t, tgcToken(b, amy, 80, price), app.TgClickInput{}).Charged
	}
	day := func() (spent int64, stopped bool) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT spent, stopped FROM tgc_day_spend WHERE boost_id = $1`, b.ID).Scan(&spent, &stopped))
		return
	}
	shows := func() bool {
		t.Helper()
		page, err := a.Listings(ctx, app.ListingQuery{PlazaID: plazaOf(t, m.s), Ads: true})
		noErr(t, err)
		return slices.ContainsFunc(page.Listings, func(l *app.ListingCard) bool { return l.ID == fridge && l.Ad != nil })
	}
	for range 23 {
		if !click(80) {
			t.Fatalf("TG-S33 a click at 0.80: %+v", lastTgcClick(t, b.ID))
		}
	}
	if !click(60) || !click(60) || click(62) {
		t.Fatalf("TG-S33 the day: %+v", lastTgcClick(t, b.ID))
	}
	if spent, stopped := day(); spent != 1960 || !stopped || shows() {
		t.Fatalf("TG-S33 %d taken, stopped %v; hand-worked 19.60, stopped", spent, stopped)
	}
	_, err = a.ChangeTgBoost(ctx, amy, b.ID, app.TgBoostChange{Daily: 2030, Bid: 80})
	noErr(t, err)
	if _, stopped := day(); !stopped || shows() || click(62) {
		t.Fatal("TG-S33 raised to 20.30: no room for a click at the bid, still stopped")
	}
	_, err = a.ChangeTgBoost(ctx, amy, b.ID, app.TgBoostChange{Daily: 2040, Bid: 80})
	noErr(t, err)
	if _, stopped := day(); stopped || !shows() {
		t.Fatalf("TG-S33 raised to 20.40: stopped %v", stopped)
	}
	if !click(62) || click(50) {
		t.Fatalf("TG-S33 0.62, then 0.50: %+v", lastTgcClick(t, b.ID))
	}
	if spent, stopped := day(); spent != 2022 || !stopped {
		t.Fatalf("TG-S33 %d taken, stopped %v; hand-worked 20.22, stopped", spent, stopped)
	}
	// lowered, it stays stopped
	_, err = a.ChangeTgBoost(ctx, amy, b.ID, app.TgBoostChange{Daily: 2030, Bid: 50})
	noErr(t, err)
	if _, stopped := day(); !stopped {
		t.Fatal("lowered: still stopped")
	}
	tgcBookHour(t, amy)
	tgc(t, "TG-S33 the hour", amy, tgcAccts{Balance: 17978, Paid: -20000, Spent: 2022})
	walletClean(t)
}

// B50d-8, M3-2: one bar stands at a time, one that ran out makes room for
// the next, and lifting it lets them promote again.
func TestR13TgBarredOnce(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	cy := m.seller(t)
	tgcFunded(t, cy, 10000)
	lamp := m.tgThing(t, cy, word("台灯 "), 1)
	b, err := a.StartTgBoost(ctx, cy, uniq("b"), thingAt(lamp, 2000, 3, 50))
	noErr(t, err)
	who, err := a.AdminTgcPerson(ctx, cy)
	noErr(t, err)
	if who.ID != cy || who.On != 1 || who.Barred || !strings.Contains(who.Phone, "•") {
		t.Fatalf("who it is, before: %+v", who)
	}
	_, err = a.AdminTgcPerson(ctx, 1<<40)
	wantCode(t, err, "NOT_FOUND")
	blk, err := a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "刷点击"})
	noErr(t, err)
	if !blk.Standing {
		t.Fatalf("barred: %+v", blk)
	}
	_, err = a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "刷点击"})
	wantCode(t, err, "TG_BLOCKED")
	if who, err = a.AdminTgcPerson(ctx, cy); err != nil || !who.Barred || who.On != 0 {
		t.Fatalf("who it is, barred: %+v %v", who, err)
	}
	var told int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id = $1 AND starts_with(msg_key, 'tgc_blocked:')`, cy).Scan(&told))
	if told != 1 {
		t.Fatalf("told %d times", told)
	}
	noErr(t, a.LiftTgcBlock(ctx, admin, blk.ID, "查过了"))
	b2, err := a.StartTgBoost(ctx, cy, uniq("b"), thingAt(lamp, 2000, 3, 50))
	noErr(t, err)
	if b2.ID == b.ID {
		t.Fatal("the one it stopped stays stopped")
	}
	// until a day, and that day gone by: over in the list, room for another
	until := time.Now().Add(time.Hour)
	short, err := a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "先停一小时", Until: &until})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE tgc_blocks SET created_at = now() - interval '2 hours', until = now() - interval '1 minute' WHERE id = $1`, short.ID)
	noErr(t, err)
	list, err := a.AdminTgcBlocks(ctx)
	noErr(t, err)
	i := slices.IndexFunc(list, func(x app.TgcBlock) bool { return x.ID == short.ID })
	if i < 0 || list[i].Standing || list[i].LiftedAt != nil {
		t.Fatalf("run out: %+v", list)
	}
	again, err := a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "又来了"})
	noErr(t, err)
	noErr(t, a.LiftTgcBlock(ctx, admin, again.ID, "查过了"))
	if who, err = a.AdminTgcPerson(ctx, cy); err != nil || who.Barred {
		t.Fatalf("nothing stands: %+v %v", who, err)
	}
	walletClean(t)
}

// B50d-9: barred at the moment they begin one: whichever is first, none is
// on once both are done, and barred twice at once is one bar.
func TestR13TgBarredAsItBegins(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	cy := m.seller(t)
	tgcFunded(t, cy, 10000)
	lamp := m.tgThing(t, cy, word("台灯 "), 1)
	for round := range 12 {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(3)
		go func() {
			defer wg.Done()
			if _, err := a.StartTgBoost(ctx, cy, uniq("b"), thingAt(lamp, 2000, 3, 50)); err != nil && codeOf(err) != "TG_BOOST_NOT_OK" {
				t.Errorf("round %d: %v", round, err)
			}
		}()
		for i := range errs {
			go func() {
				defer wg.Done()
				_, errs[i] = a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "刷点击"})
			}()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) || codeOf(errs[0]) != "TG_BLOCKED" && codeOf(errs[1]) != "TG_BLOCKED" {
			t.Fatalf("round %d, barred twice: %v, %v", round, errs[0], errs[1])
		}
		var on, bars int
		var bar int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_boosts WHERE customer_id = $1 AND status = 'on'`, cy).Scan(&on))
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), max(id) FROM tgc_blocks WHERE customer_id = $1 AND lifted_at IS NULL`, cy).Scan(&bars, &bar))
		if on != 0 || bars != 1 {
			t.Fatalf("round %d: %d on, %d bars", round, on, bars)
		}
		noErr(t, a.LiftTgcBlock(ctx, admin, bar, "查过了"))
	}
}

// B50d-10: a 推一推 whose days are over ran its days, whatever is pressed
// before the hour's job marks it.
func TestR13TgRanItsDays(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	m := tgMarket(t)
	cy := m.seller(t)
	tgcFunded(t, cy, 10000)
	b, err := a.StartTgBoost(ctx, cy, uniq("b"), thingAt(m.tgThing(t, cy, word("台灯 "), 1), 2000, 3, 50))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE tg_boosts SET starts_at = now() - interval '3 days 2 minutes', ends_at = now() - interval '2 minutes' WHERE id = $1`, b.ID)
	noErr(t, err)
	_, err = a.PauseTgBoost(ctx, admin, b.ID, "截图是假的")
	wantCode(t, err, "TG_BOOST_OFF")
	if x, err := a.StopTgBoost(ctx, cy, b.ID); err != nil || x.StoppedBy != "" {
		t.Fatalf("their own stop: %+v %v", x, err)
	}
	blk, err := a.BlockTgc(ctx, admin, app.TgcBlockInput{CustomerID: cy, Note: "截图是假的"})
	noErr(t, err)
	noErr(t, a.LiftTgcBlock(ctx, admin, blk.ID, "查过了"))
	mine, err := a.MyTgBoosts(ctx, cy, 0)
	noErr(t, err)
	if len(mine.Boosts) != 1 || mine.Boosts[0].Status != "ended" || mine.Boosts[0].StoppedBy != "" {
		t.Fatalf("ran its days: %+v", mine.Boosts[0])
	}
}

// B50d-11: one 推一推 read by itself says the asks it brought and what each
// cost, as the list does.
func TestR13TgBoostAsks(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	mei := m.seller(t)
	tgcFunded(t, mei, 10000)
	fridge := m.tgThing(t, mei, "冰箱 "+word(""), 1)
	b, err := a.StartTgBoost(ctx, mei, uniq("b"), thingAt(fridge, 2000, 3, 80))
	noErr(t, err)
	buyer := m.seller(t)
	if r := tgClick(t, tgcToken(b, mei, 80, 66), app.TgClickInput{CustomerID: buyer}); !r.Charged {
		t.Fatalf("a buyer's click: %+v", lastTgcClick(t, b.ID))
	}
	_, err = a.StartListingDeal(ctx, buyer, fridge, app.DealIn{Body: "冰箱还在吗？"})
	noErr(t, err)
	mine, err := a.MyTgBoosts(ctx, mei, 0)
	noErr(t, err)
	if x := mine.Boosts[0]; x.Asks != 1 || x.PerAsk == nil || *x.PerAsk != 66 {
		t.Fatalf("the list: %d asks, each %v", x.Asks, x.PerAsk)
	}
	one, err := a.ChangeTgBoost(ctx, mei, b.ID, app.TgBoostChange{Daily: 2000, Bid: 90})
	noErr(t, err)
	offer, err := a.TgBoostOfferOf(ctx, mei, "market", strconv.FormatInt(fridge, 10))
	noErr(t, err)
	for _, x := range []*app.TgBoost{one, offer.On} {
		if x == nil || x.Asks != 1 || x.PerAsk == nil || *x.PerAsk != 66 {
			t.Fatalf("by itself: %+v", x)
		}
	}
	tgcBookHour(t, mei)
	walletClean(t)
}

// B50d-12 (TG76), F25b-7: the 推一推 of a thing deleted or sold stops and
// gives its place back; one of a thing reserved waits.
func TestR13TgBoostGone(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	cy := m.seller(t)
	tgcFunded(t, cy, 10000)
	var things []int64
	boosts := map[int64]int64{}
	for k := range 6 {
		id := m.tgThing(t, cy, word("台灯 "), k+1)
		things = append(things, id)
		if k < 5 {
			b, err := a.StartTgBoost(ctx, cy, uniq("b"), thingAt(id, 2000, 14, 50))
			noErr(t, err)
			boosts[id] = b.ID
		}
	}
	_, err := a.StartTgBoost(ctx, cy, uniq("b"), thingAt(things[5], 2000, 14, 50))
	wantCode(t, err, "TG_BOOST_MOST")
	noErr(t, a.DeleteListing(ctx, cy, things[0]))
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET phase = 'reserved' WHERE id = $1`, things[1])
	noErr(t, err)
	// the place is free at once, no hour to wait for
	_, err = a.StartTgBoost(ctx, cy, uniq("b"), thingAt(things[5], 2000, 14, 50))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET phase = 'sold' WHERE id = $1`, things[2])
	noErr(t, err)
	mine, err := a.MyTgBoosts(ctx, cy, 0)
	noErr(t, err)
	by := map[int64]*app.TgBoost{}
	for _, b := range mine.Boosts {
		by[b.ID] = b
	}
	for i, want := range []string{"gone", "", "gone", "", ""} {
		if b := by[boosts[things[i]]]; b == nil || b.StoppedBy != want || (b.Status == "stopped") != (want != "") {
			t.Fatalf("the thing %d: %+v, wanted %q", i, b, want)
		}
	}
}

// B50d-15: a channel not open with no floor set is said once.
func TestR13TgWhyOnce(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := tgMarket(t)
	cy := m.seller(t)
	tgcFunded(t, cy, 10000)
	lamp := m.tgThing(t, cy, word("台灯 "), 1)
	_, err := a.DB.Exec(ctx, `DELETE FROM tg_channels WHERE country_code = $1`, m.p.cc)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM tg_floors WHERE country_code = $1`, m.p.cc)
	noErr(t, err)
	o, err := a.TgBoostOfferOf(ctx, cy, "market", strconv.FormatInt(lamp, 10))
	noErr(t, err)
	if !slices.Equal(o.Target.Why, []string{"channel_off"}) {
		t.Fatalf("why: %v", o.Target.Why)
	}
}
