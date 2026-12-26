package app

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// 广场分类信息的竞价推广 (docs/LISTING_ADS_DESIGN.md §5–§8, rules TG63–TG104):
// the plaza's channels show ads as the mall does, the same auction and the
// same 推广金 of a merchant. What is promoted is a listing (a home, an entry
// of the directory), only among those the reader's request lists anyway
// (TG68): the natural list is worked out as it always was, then the
// listings of it whose promoter has a plan for the channel bid, one a
// promoter (TG88), and the winners are put at the places for ads (TG66).
// A click is booked on the merchant's tg_clicks with its channel and its
// listing, and paid in the same hourly tg_charge (TG92, W74).

const (
	tgChHomes  = "homes"
	tgChYp     = "yp"
	tgChJobs   = "jobs"
	tgChMarket = "market"
	// tgSeenMax: the ads of earlier pages a list is told of (TG67)
	tgSeenMax = 60
)

// tgChannels are the channels of the plaza the platform switches by country
// (TG73); tgChannelKinds the kinds of bids of a store's plan of each (TG78):
// a home's by its tab (租房、买房、商铺写字楼), the others one.
var (
	tgChannels     = []string{tgChHomes, tgChYp, tgChJobs, tgChMarket}
	tgChannelKinds = map[string][]string{tgChHomes: {"homes_rent", "homes_sale", "homes_biz"}, tgChYp: {"yp"}}
)

// tgHomesKind is the kind of bid of a homes' tab.
func tgHomesKind(deal string) string { return "homes_" + deal }

// tgChannelOn says whether a channel shows ads in a country: ads on for
// the platform and the channel on there (off until the platform turns it
// on, TG73).
func tgChannelOn(ctx context.Context, q Querier, country, channel string) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT s.enabled AND COALESCE((SELECT c.enabled FROM tg_channels c WHERE c.country_code = $1 AND c.channel = $2), false)
		FROM tg_setup s`, country, channel).Scan(&on)
	return on, err
}

// ListingAd is what a listing's card carries when it is an ad (TG69): the
// token a click and a showing come back with, the kind of bid, and who
// pays for it (为什么看到这个广告, TG71).
type ListingAd struct {
	Token string `json:"token"`
	Kind  string `json:"kind"`
	By    string `json:"by"`
}

// tgItem is a listing of a natural list that may take a place for an ad
// (TG75): what it is, its store and brand, its place among the cards from
// the page's first, how complete it is and R where it is listed.
type tgItem struct {
	target        string // house, yp
	id            int64
	branch, brand int64
	card          int
	complete      int
	r             int
}

// tgListingIn is one auction of a channel's page: the country, the
// channel and the kind of bid, a search or a list, how many cards there are
// from the page's first (n) and on the page, and the listings that may bid.
type tgListingIn struct {
	country, channel, kind string
	search                 bool
	n, page                int
	items                  []tgItem
}

// tgListingWon is a place won: the item, its place, its card's ad.
type tgListingWon struct {
	item, slot int
	ad         *ListingAd
}

// tgListingAuction holds a page's auction (§7.4): the plans of the
// channel of the items' brands with a bid of the kind, on, in their hours,
// with room in the day and the money for one click at the bid; of each
// merchant the item with the best quality (the earlier in the list when
// even, TG88); best score first, placed by tgPlace, each winner's price set
// and signed into its card's token.
func (a *App) tgListingAuction(ctx context.Context, in tgListingIn) ([]tgListingWon, error) {
	if len(in.items) == 0 {
		return nil, nil
	}
	slots := tgSlots(in.page)
	if in.search {
		slots = tgSearchSlots(in.page)
	}
	if len(slots) == 0 {
		return nil, nil
	}
	if on, err := tgChannelOn(ctx, a.DB, in.country, in.channel); err != nil || !on {
		return nil, err
	}
	floor, err := tgFloorNow(ctx, a.DB, in.country, in.channel)
	if err != nil || floor == nil {
		return nil, err
	}
	var brands, ids []int64
	for _, it := range in.items {
		if !slices.Contains(brands, it.brand) {
			brands = append(brands, it.brand)
		}
		ids = append(ids, it.id)
	}
	target := in.items[0].target
	// C of each item (TG85): none yet, 1.00
	rate := map[int64]int{}
	err = rowsEach(ctx, a.DB, `SELECT target_id, c FROM tg_item_rates WHERE target_kind = $1 AND target_id = ANY($2)`, []any{target, ids},
		func(r pgx.Rows) error {
			var id int64
			var c int
			if err := r.Scan(&id, &c); err != nil {
				return err
			}
			rate[id] = c
			return nil
		})
	if err != nil {
		return nil, err
	}
	type plan struct {
		tgBidder
		picked bool
		by     string
	}
	var plans []plan
	err = rowsEach(ctx, a.DB, `SELECT p.id, p.merchant_id, p.branch_id, p.brand_id, p.currency, p.daily_budget, p.hours, p.items_mode = 'picked', x.bid,
			COALESCE(d.spent, 0), COALESCE(d.stopped, false), to_char(now() AT TIME ZONE b.timezone, 'HH24:MI'), br.name
		FROM tg_plans p JOIN tg_bids x ON x.plan_id = p.id AND x.kind = $3 AND x.term = '' AND x.status = 'ok'
		JOIN branches b ON b.id = p.branch_id JOIN merchants m ON m.id = p.merchant_id JOIN brands br ON br.id = p.brand_id
		LEFT JOIN tg_day_spend d ON d.plan_id = p.id AND d.day = (now() AT TIME ZONE b.timezone)::date
		WHERE p.channel = $4 AND p.brand_id = ANY($1) AND p.active AND p.paused_at IS NULL AND p.currency = $2
			AND b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND fee_locked(m.id) IS NULL AND NOT tg_blocked(p.merchant_id)
			AND NOT EXISTS (SELECT 1 FROM tg_refunds r WHERE r.merchant_id = p.merchant_id AND r.currency = p.currency AND r.status = 'asked')`,
		[]any{brands, floor.Currency, in.kind, in.channel},
		func(r pgx.Rows) error {
			var p plan
			var budget, spent int64
			var stopped bool
			var hours []byte
			var clock string
			if err := r.Scan(&p.plan, &p.merchant, &p.branch, &p.brand, &p.currency, &budget, &hours, &p.picked, &p.bid, &spent, &stopped,
				&clock, &p.by); err != nil {
				return err
			}
			var hs [][]string
			if json.Unmarshal(hours, &hs) != nil || !inHours(hs, clock) {
				return nil
			}
			// room for a click at the floor, the bid at the floor (TG79, TG89)
			if stopped || spent+floor.Floor > budget || p.bid < floor.Floor {
				return nil
			}
			plans = append(plans, p)
			return nil
		})
	if err != nil || len(plans) == 0 {
		return nil, err
	}
	// the listings a plan picked (只推选中的, TG78)
	picked := map[[2]int64]bool{}
	var pids []int64
	for _, p := range plans {
		if p.picked {
			pids = append(pids, p.plan)
		}
	}
	if len(pids) > 0 {
		err = rowsEach(ctx, a.DB, `SELECT plan_id, target_id FROM tg_plan_items WHERE plan_id = ANY($1) AND target_kind = $2 AND target_id = ANY($3)`,
			[]any{pids, target, ids}, func(r pgx.Rows) error {
				var k [2]int64
				if err := r.Scan(&k[0], &k[1]); err != nil {
					return err
				}
				picked[k] = true
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	// of each merchant one item: the best quality, the earlier when even (TG88)
	best := map[int64]tgBidder{}
	by := map[int64]string{}
	for _, p := range plans {
		for k, it := range in.items {
			if it.brand != p.brand || p.picked && !picked[[2]int64{p.plan, it.id}] {
				continue
			}
			e, ok := pricing.TgListingE(it.complete)
			if !ok {
				continue
			}
			c, ok := rate[it.id]
			if !ok {
				c = 100
			}
			t := p.tgBidder
			t.spot, t.card, t.e, t.c, t.r = k, it.card, e, c, it.r
			t.q = pricing.TgQuality(t.e, t.c, t.r)
			t.score = pricing.TgScore(t.bid, t.q)
			was, ok := best[t.merchant]
			if !ok || t.q > was.q || t.q == was.q && t.card < was.card {
				best[t.merchant], by[t.merchant] = t, p.by
			}
		}
	}
	var bidders []tgBidder
	for _, t := range best {
		if t.score >= floor.Floor*100 { // TG25
			bidders = append(bidders, t)
		}
	}
	if len(bidders) == 0 {
		return nil, nil
	}
	// the 推广金 pays one click at the bid at least (TG42)
	avail, err := tgAvailableOf(ctx, a.DB, bidders, floor.Currency)
	if err != nil {
		return nil, err
	}
	bidders = slices.DeleteFunc(bidders, func(t tgBidder) bool { return avail[t.merchant] < t.bid })
	// by score; the same score: the earlier in the list, then the plan opened first
	sort.SliceStable(bidders, func(i, j int) bool {
		x, y := bidders[i], bidders[j]
		if x.score != y.score {
			return x.score > y.score
		}
		if x.card != y.card {
			return x.card < y.card
		}
		return x.plan < y.plan
	})
	shownAt := time.Now().Unix()
	var out []tgListingWon
	for _, w := range tgPlace(bidders, in.n, slots) {
		t := bidders[w.bidder]
		var next int64
		if w.next >= 0 {
			next = bidders[w.next].score
		}
		price := pricing.TgPrice(next, t.q, t.bid, floor.Floor)
		it := in.items[t.spot]
		out = append(out, tgListingWon{item: t.spot, slot: w.slot, ad: &ListingAd{Token: a.tgSign(tgCard{Plan: t.plan, Merchant: t.merchant,
			Branch: t.branch, Brand: t.brand, Currency: t.currency, Kind: in.kind, Slot: w.slot, Bid: t.bid, E: t.e, C: t.c, R: t.r, Q: t.q,
			Next: next, Floor: floor.Floor, Price: price, Shown: shownAt, Nonce: tgNonce(), Ch: in.channel, Tk: it.target, Ti: it.id}),
			Kind: in.kind, By: by[t.merchant]}})
	}
	return out, nil
}

// tgAvailableOf is the 推广金 each bidder's merchant may still spend: the
// balance less the clicks charged and not booked yet (TG42).
func tgAvailableOf(ctx context.Context, q Querier, bidders []tgBidder, currency string) (map[int64]int64, error) {
	avail := map[int64]int64{}
	var ms []int64
	for _, t := range bidders {
		if _, ok := avail[t.merchant]; !ok {
			avail[t.merchant] = 0
			ms = append(ms, t.merchant)
		}
	}
	err := rowsEach(ctx, q, `SELECT w.merchant_id, w.balance - COALESCE((SELECT sum(c.price) FROM tg_clicks c WHERE c.merchant_id = w.merchant_id
			AND c.currency = w.currency AND c.charged AND c.journal_id IS NULL AND c.backed_at IS NULL), 0)
		FROM wallet_accounts w WHERE w.kind = 'tg_balance' AND w.merchant_id = ANY($1) AND w.currency = $2`, []any{ms, currency},
		func(r pgx.Rows) error {
			var m, v int64
			if err := r.Scan(&m, &v); err != nil {
				return err
			}
			avail[m] += v
			return nil
		})
	return avail, err
}

// tgListingMerge puts the winners at their places on a page (TG66): a
// winner on the page leaves where it was, one from further down comes in
// (the page one card longer for each). cards are the natural cards from
// the page's first, nil past the page but for the winners.
func tgListingMerge[T any](cards []T, page int, won []tgListingWon, items []tgItem, mark func(T, *ListingAd) T) []T {
	ads, used := map[int]T{}, map[int]bool{}
	more := 0
	for _, w := range won {
		k := items[w.item].card
		ads[w.slot] = mark(cards[k], w.ad)
		used[k] = true
		if k >= page {
			more++
		}
	}
	merged := tgMerge(cards, len(cards), ads, used)
	return merged[:min(len(merged), page+more)]
}

// tgSeenCodes keeps the codes of the ads of the pages before (TG67), at
// most so many.
func tgSeenCodes(codes []string) map[string]bool {
	out := map[string]bool{}
	for _, c := range codes {
		if c = strings.TrimSpace(c); c != "" && len(out) < tgSeenMax && len(c) <= 20 {
			out[c] = true
		}
	}
	return out
}

// tgTitleHit says whether the words typed are in a listing's title (its
// name), which makes R of a search 1.2 (TG86).
func tgTitleHit(title, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	return q != "" && strings.Contains(strings.ToLower(title), q)
}

// ---- the homes' lists (房屋, §5.1) ----

// houseAds holds the auction of a page of homes (租房、买房、商铺写字楼 by
// its default order, or a search) and puts the winners at the places for
// ads. cards are the natural list from the page's first; page how many of
// them the page shows.
func (a *App) houseAds(ctx context.Context, country, deal string, q HouseQuery, cards []*HouseCard, page int) ([]*HouseCard, error) {
	seen := tgSeenCodes(q.Seen)
	var ids []int64
	for _, c := range cards {
		if c.Lister.Kind == "store" && c.Lister.brand != 0 && !seen[c.Code] {
			ids = append(ids, c.id)
		}
	}
	if len(ids) == 0 {
		return cards[:page], nil
	}
	ok, err := houseAdChecks(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	search := strings.TrimSpace(q.Q) != ""
	in := tgListingIn{country: country, channel: tgChHomes, kind: tgHomesKind(deal), search: search, n: len(cards), page: page}
	for k, c := range cards {
		score, yes := ok[c.id]
		if !yes || seen[c.Code] {
			continue
		}
		// R: a search, the words in its title; a list always 1.0 (TG86)
		r := 100
		if search {
			r = pricing.TgReachTitle(tgTitleHit(c.Title, q.Q))
		}
		in.items = append(in.items, tgItem{target: "house", id: c.id, branch: c.Lister.branch, brand: c.Lister.brand, card: k, complete: score, r: r})
	}
	won, err := a.tgListingAuction(ctx, in)
	if err != nil || len(won) == 0 {
		return cards[:page], err
	}
	return tgListingMerge(cards, page, won, in.items, func(c *HouseCard, ad *ListingAd) *HouseCard {
		x := *c
		x.Ad = ad
		return &x
	}), nil
}

// houseAdChecks is of the stores' homes those that may be promoted (TG75),
// with their scores (TG84): not rented or sold, nobody said it is gone, no
// report being looked at, someone of the store handling it, an agent's
// license checked within a year, not one not built yet (its permit is
// checked with the homes' third batch), complete 40 or more.
func houseAdChecks(ctx context.Context, q Querier, ids []int64) (map[int64]int, error) {
	var ok []int64
	err := rowsEach(ctx, q, `SELECT h.id FROM house_listings h WHERE h.id = ANY($1) AND h.branch_id IS NOT NULL AND h.status = 'published'
			AND h.phase IN ('open', 'talking') AND h.said_gone_at IS NULL AND h.kind <> 'presale' AND h.agent_user_id IS NOT NULL
			AND (h.role <> 'agent' OR EXISTS (SELECT 1 FROM house_licenses l WHERE (l.brand_id = h.brand_id OR l.user_id = h.agent_user_id)
				AND l.checked_at > now() - interval '365 days'))
			AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'house' AND c.target_id = h.id AND c.status = 'open'
				AND 'report' = ANY(c.sources))`,
		[]any{ids}, func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			ok = append(ok, id)
			return nil
		})
	if err != nil {
		return nil, err
	}
	scores, err := houseComplete(ctx, q, ok)
	if err != nil {
		return nil, err
	}
	out := map[int64]int{}
	for id, c := range scores {
		if c.Score >= 40 {
			out[id] = c.Score
		}
	}
	return out, nil
}

// ---- the directory's lists (黄页, §5.1) ----

// ypAdsIn is a page of the directory as YpEntries read it: the natural
// rows of the page and, of a list of those open now, all of them from the
// page's first (pool); else how the list is read (where, order, args) to
// find the promoted ones further down.
type ypAdsIn struct {
	city  *ypCity
	q     YpQuery
	rows  []*ypRow
	cards []*YpCard
	pool  []*ypRow
	where string
	order string
	args  []any
	card  func(*ypRow) *YpCard
}

// ypAdsFar is how far down the list the promoted entries are looked for.
const ypAdsFar = 200

// ypAds holds the auction of a page of the directory (a category's list by
// 离我近, or a search) and puts the winners at the places for ads.
func (a *App) ypAds(ctx context.Context, x ypAdsIn) ([]*YpCard, error) {
	seen := tgSeenCodes(x.q.Seen)
	page := len(x.cards)
	rows := x.pool
	if rows == nil {
		rows = slices.Clone(x.rows)
		// the promoted ones further down: their places in the list
		at := map[int64]int{}
		var ids []int64
		err := rowsEach(ctx, a.DB, `SELECT x.id, x.pos FROM (SELECT e.id, e.brand_id, row_number() OVER (ORDER BY `+x.order+`) AS pos`+ypFrom+
			` WHERE `+x.where+`) x WHERE x.pos > `+strconv.Itoa(x.q.Offset+len(x.rows))+` AND x.brand_id IN (SELECT pl.brand_id FROM tg_plans pl
				WHERE pl.channel = 'yp' AND pl.active AND pl.paused_at IS NULL) ORDER BY x.pos LIMIT `+strconv.Itoa(ypAdsFar), x.args,
			func(r pgx.Rows) error {
				var id int64
				var pos int
				if err := r.Scan(&id, &pos); err != nil {
					return err
				}
				at[id] = pos - 1 - x.q.Offset
				ids = append(ids, id)
				return nil
			})
		if err != nil {
			return nil, err
		}
		if len(ids) > 0 {
			list, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE e.id = ANY($1)`, ids)
			if err != nil {
				return nil, err
			}
			more, err := pgx.CollectRows(list, scanYp)
			if err != nil {
				return nil, err
			}
			for _, e := range more {
				k := at[e.ID]
				for len(rows) <= k {
					rows = append(rows, nil)
				}
				rows[k] = e
			}
		}
	}
	now := time.Now()
	var ids []int64
	for _, e := range rows {
		if e != nil && e.ypAdOK(now) && !seen[e.Code] {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return x.cards, nil
	}
	// the category may be promoted, the license looked at where it must be
	// (§6.3), no report being looked at
	ok := map[int64]bool{}
	err := rowsEach(ctx, a.DB, `SELECT e.id FROM yp_entries e JOIN yp_categories c ON c.id = e.category_id
		WHERE e.id = ANY($1)
			AND NOT EXISTS (SELECT 1 FROM tg_cat_rules r WHERE r.channel = 'yp' AND r.category_id IN (c.id, c.parent_id) AND r.rule IN ('no', 'none'))
			AND (NOT EXISTS (SELECT 1 FROM tg_cat_rules r WHERE r.channel = 'yp' AND r.category_id IN (c.id, c.parent_id) AND r.rule = 'review')
				OR EXISTS (SELECT 1 FROM tg_item_reviews v WHERE v.target_kind = 'yp' AND v.target_id = e.id AND v.status = 'ok' AND v.ok_until > now()))
			AND NOT `+ypReportedSQL, []any{ids}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		ok[id] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	search := strings.TrimSpace(x.q.Q) != ""
	in := tgListingIn{country: x.city.plaza.Country, channel: tgChYp, kind: "yp", search: search, n: max(len(rows), page), page: page}
	for k, e := range rows {
		if e == nil || !ok[e.ID] {
			continue
		}
		score := e.complete().Score
		if score < 40 {
			continue
		}
		// R (TG86): a search, the words in its name; a list, how far a shop
		// is from the reader (one who goes to people, online, a reader with
		// no place: 1.0)
		r := 100
		switch {
		case search:
			r = pricing.TgReachTitle(tgTitleHit(e.Name, x.q.Q))
		case e.PlaceMode == "shop" && x.q.At != nil:
			r = pricing.TgReachListing(int(shownKm(*x.q.At, e.Lat, e.Lng) * 1000))
		}
		in.items = append(in.items, tgItem{target: "yp", id: e.ID, branch: e.BranchID, brand: e.BrandID, card: k, complete: score, r: r})
	}
	won, err := a.tgListingAuction(ctx, in)
	if err != nil || len(won) == 0 {
		return x.cards, err
	}
	cards := make([]*YpCard, in.n)
	copy(cards, x.cards)
	for _, w := range won {
		k := in.items[w.item].card
		if cards[k] == nil {
			cards[k] = x.card(rows[k])
		}
	}
	return tgListingMerge(cards, page, won, in.items, func(c *YpCard, ad *ListingAd) *YpCard {
		y := *c
		y.Ad = ad
		return &y
	}), nil
}

// ypAdOK says whether a store's entry may be promoted as it reads (TG74,
// TG75): its store's (auto, claimed or its own), not one the platform
// keeps, not made one with another, no yellow bar, its numbers not held,
// its number checked (a store's own entry takes the store's).
func (e *ypRow) ypAdOK(now time.Time) bool {
	return e.BranchID != 0 && e.BrandID != 0 && e.ByAdmin == 0 && e.MergedInto == 0 && e.Status == "live" && e.flag(now) == "" &&
		e.HeldAt == nil && (e.Auto || slices.ContainsFunc(e.Phones, func(p ypPhone) bool { return p.OK != nil }))
}

// tgItemRates works out C of each listing shown at the places for ads in
// the last 14 days (TG85), once a day with the plans' (tgRates): its
// clicks and showings against those of its city's (circle's) listings of
// the same kind, the country's where the city has had too few showings.
func tgItemRates(ctx context.Context, tx pgx.Tx) error {
	type row struct {
		kind, country string
		id, plaza     int64
		clicks, shows int64
	}
	var rows []row
	city := map[[2]any][2]int64{}      // kind, circle → clicks, shows
	nation := map[[2]string][2]int64{} // kind, country
	err := rowsEach(ctx, tx, `WITH s AS (SELECT target_kind, target_id, sum(shows)::bigint AS shows FROM tg_item_shows
			WHERE day >= (now() AT TIME ZONE 'UTC')::date - $1::int AND day < (now() AT TIME ZONE 'UTC')::date GROUP BY 1, 2),
		c AS (SELECT target_kind, target_id, count(*)::bigint AS clicks FROM tg_clicks
			WHERE target_id IS NOT NULL AND day >= (now() AT TIME ZONE 'UTC')::date - $1::int AND day < (now() AT TIME ZONE 'UTC')::date
				AND reason NOT IN ('staff', 'fast', 'net') GROUP BY 1, 2)
		SELECT s.target_kind, s.target_id, COALESCE(c.clicks, 0), s.shows, COALESCE(h.plaza_id, y.plaza_id, 0),
			COALESCE(h.country_code, y.country_code, '')
		FROM s LEFT JOIN c ON c.target_kind = s.target_kind AND c.target_id = s.target_id
			LEFT JOIN house_listings h ON s.target_kind = 'house' AND h.id = s.target_id
			LEFT JOIN yp_entries y ON s.target_kind = 'yp' AND y.id = s.target_id`, []any{tgRateDays}, func(r pgx.Rows) error {
		var x row
		if err := r.Scan(&x.kind, &x.id, &x.clicks, &x.shows, &x.plaza, &x.country); err != nil {
			return err
		}
		rows = append(rows, x)
		k := [2]any{x.kind, x.plaza}
		v := city[k]
		city[k] = [2]int64{v[0] + x.clicks, v[1] + x.shows}
		n := [2]string{x.kind, x.country}
		w := nation[n]
		nation[n] = [2]int64{w[0] + x.clicks, w[1] + x.shows}
		return nil
	})
	if err != nil {
		return err
	}
	for _, x := range rows {
		avg := city[[2]any{x.kind, x.plaza}]
		if x.plaza == 0 || avg[1] < tgCityShowsLeast {
			avg = nation[[2]string{x.kind, x.country}]
		}
		c := pricing.TgClickRate(x.clicks, x.shows, avg[0], avg[1])
		if _, err := tx.Exec(ctx, `INSERT INTO tg_item_rates (target_kind, target_id, clicks, shows, city_clicks, city_shows, c, day)
			VALUES ($1, $2, $3, $4, $5, $6, $7, (now() AT TIME ZONE 'UTC')::date)
			ON CONFLICT (target_kind, target_id) DO UPDATE SET clicks = EXCLUDED.clicks, shows = EXCLUDED.shows, city_clicks = EXCLUDED.city_clicks,
				city_shows = EXCLUDED.city_shows, c = EXCLUDED.c, day = EXCLUDED.day`,
			x.kind, x.id, x.clicks, x.shows, avg[0], avg[1], c); err != nil {
			return err
		}
	}
	// one not shown in the 14 days goes back to 1.00
	_, err = tx.Exec(ctx, `DELETE FROM tg_item_rates WHERE day < (now() AT TIME ZONE 'UTC')::date`)
	return err
}
