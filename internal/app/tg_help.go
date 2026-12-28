package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// 竞价推广's third batch, its middle part (docs/MALL_ADS_DESIGN.md §7.3,
// §7.6, §7.7, §18.5): what the owner reads before bidding. The quality in
// points with its three parts (TG24), what a bid would have got in the
// last 7 days (TG30), and the rules with every change of the floors
// (TG28). Nothing here moves money or changes an auction: prices are
// worked out with pricing.TgPrice as a click's would be, only to show.

// tgGuessDays is how far back an estimate looks (TG30).
const tgGuessDays = 7

// TgRate is the click rate behind C (TG22): the plan's 14 days at a kind
// of place, and its city's (the country's when the city had too few).
type TgRate struct {
	Clicks     int64 `json:"clicks"`
	Shows      int64 `json:"shows"`
	CityClicks int64 `json:"city_clicks"`
	CityShows  int64 `json:"city_shows"`
}

// TgGuess is one place a plan bids at (a kind, and in a search a word):
// the quality's parts and points, the middle price at the first place for
// ads in the store's city the last 7 days, the plan's own clicks there,
// and the clicks and spend a day the bid would have got (low to high).
type TgGuess struct {
	Kind   string  `json:"kind"`
	Term   string  `json:"term,omitempty"`
	Bid    int64   `json:"bid"`
	E      int     `json:"e"`
	C      int     `json:"c"`
	R      int     `json:"r"`
	Q      int     `json:"q"`
	Points int     `json:"points"`
	Rate   *TgRate `json:"rate"`
	// Median: none when nobody's ad was clicked there in the 7 days
	Median     *int64 `json:"median"`
	WeekClicks int    `json:"week_clicks"`
	WeekAvg    *int64 `json:"week_avg"`
	Low        int    `json:"low"`
	High       int    `json:"high"`
	SpendLow   int64  `json:"spend_low"`
	SpendHigh  int64  `json:"spend_high"`
	// Floor: the floor of the kind; none where the platform set none
	Floor *int64 `json:"floor"`
	// Short: the score (bid × quality) does not reach the floor (TG25)
	Short bool `json:"short"`
}

// TgEstimate is what a plan as set would have got a day (TG30), each place
// and all together within the day's budget. Not a promise.
type TgEstimate struct {
	Days      int       `json:"days"`
	Places    []TgGuess `json:"places"`
	Low       int       `json:"low"`
	High      int       `json:"high"`
	SpendLow  int64     `json:"spend_low"`
	SpendHigh int64     `json:"spend_high"`
}

// tgGuessRange turns n clicks costing spent in the 7 days into a day's,
// low to high (85% to 115% of the average, whole clicks), the spend at the
// average price of those clicks, within the budget.
func tgGuessRange(n int, spent, budget int64) (lo, hi int, spendLo, spendHi int64) {
	if n <= 0 || spent <= 0 {
		return 0, 0, 0, 0
	}
	days := int64(tgGuessDays)
	lo = int(int64(n) * 85 / (100 * days))
	hi = int((int64(n)*115 + 100*days - 1) / (100 * days))
	if budget > 0 {
		most := int(budget * int64(n) / spent) // the clicks a day's budget pays at the average
		lo, hi = min(lo, most), min(hi, most)
	}
	at := func(k int) int64 { return (spent*int64(k)*2 + int64(n)) / (int64(n) * 2) } // half up
	spendLo, spendHi = at(lo), at(hi)
	if budget > 0 {
		spendLo, spendHi = min(spendLo, budget), min(spendHi, budget)
	}
	return lo, hi, spendLo, spendHi
}

// tgFirstSlot is the first place for ads of a kind (TG3, TG4).
func tgFirstSlot(kind string) int {
	if kind == tgSearch {
		return 1
	}
	return 2
}

// TgEstimate replays the last 7 days for a plan as the owner set it (TG30):
// every paid click on an ad at the same kind of place (in a search, on the
// same word) in the store's city. Another merchant's click it would have
// taken when its score beats that ad's (bid × quality), at the price the
// click would have cost it then (that ad next); its own when its score
// still beats the one that was next. Its own merchant's other brands'
// clicks are not counted (TG56). R is 1.00 near the customer (2–5 km)
// and in 到店服务; in a search 1.20 when its goods hold the word.
func (a *App) TgEstimate(ctx context.Context, branchID, brandID int64, in TgPlanInput) (*TgEstimate, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	page, err := a.tgPlansPage(ctx, b, false)
	if err != nil {
		return nil, err
	}
	return a.tgEstimate(ctx, b, page, brandID, in)
}

// tgEstimate is a store's estimate, or its head office's for a head office
// brand (page its 推广计划 page): the city and the goods are the store b's
// (§18.7).
func (a *App) tgEstimate(ctx context.Context, b *Branch, page *TgPlansPage, brandID int64, in TgPlanInput) (*TgEstimate, error) {
	branchID := b.ID
	var brand *TgBrandPlan
	for i := range page.Brands {
		if page.Brands[i].BrandID == brandID {
			brand = &page.Brands[i]
		}
	}
	if brand == nil {
		return nil, ErrNotFound
	}
	if in.DailyBudget < 0 || in.NearbyBid < 0 || in.ServicesBid < 0 || len(in.Words) > tgWordsMax {
		return nil, ErrValidation("say the bids and the budget")
	}
	var plan int64
	cs, words := map[string]int{}, map[string]TgWord{}
	if brand.Plan != nil {
		plan = brand.Plan.ID
		for k, c := range brand.Plan.C {
			cs[k] = c
		}
		for _, w := range brand.Plan.Words {
			words[w.Term] = w
		}
	}
	rates := map[string]*TgRate{}
	if plan > 0 {
		if err := rowsEach(ctx, a.DB, `SELECT kind, clicks, shows, city_clicks, city_shows FROM tg_rates WHERE plan_id = $1`, []any{plan},
			func(r pgx.Rows) error {
				var k string
				var x TgRate
				if err := r.Scan(&k, &x.Clicks, &x.Shows, &x.CityClicks, &x.CityShows); err != nil {
					return err
				}
				rates[k] = &x
				return nil
			}); err != nil {
			return nil, err
		}
	}
	out := &TgEstimate{Days: tgGuessDays, Places: []TgGuess{}}
	add := func(kind, term string, bid int64) {
		out.Places = append(out.Places, TgGuess{Kind: kind, Term: term, Bid: bid})
	}
	if in.NearbyBid > 0 {
		add(tgNearby, "", in.NearbyBid)
	}
	seen := map[string]bool{}
	for _, w := range in.Words {
		if t, ok := tgTerm(w.Term); ok && w.Bid > 0 && !seen[t] {
			seen[t] = true
			add(tgSearch, t, w.Bid)
		}
	}
	if in.ServicesBid > 0 {
		add(tgServices, "", in.ServicesBid)
	}
	var allN int
	var allSpent int64
	for i := range out.Places {
		g := &out.Places[i]
		g.E, g.C, g.R, g.Rate = brand.E, 100, 100, rates[g.Kind]
		if c, ok := cs[g.Kind]; ok {
			g.C = c
		}
		if g.Kind == tgSearch {
			goods, err := tgGoodsHold(ctx, a.DB, branchID, g.Term)
			if err != nil {
				return nil, err
			}
			g.R = pricing.TgReachSearch(goods)
		}
		if g.E > 0 {
			g.Q = pricing.TgQuality(g.E, g.C, g.R)
			g.Points = pricing.TgPoints(g.Q)
		}
		fl := page.Floors[g.Kind]
		if fl == nil {
			continue
		}
		g.Floor = &fl.Floor
		score := pricing.TgScore(g.Bid, g.Q)
		// as the auction: the bid is the floor at least, its score too (TG17, TG25)
		g.Short = g.Q == 0 || g.Bid < fl.Floor || score < fl.Floor*100
		var n int
		var spent, own int64
		var firsts []int64
		err := rowsEach(ctx, a.DB, `SELECT c.plan_id, c.merchant_id, c.bid, c.quality, COALESCE(c.next_score, 0), c.price, c.slot
			FROM tg_clicks c JOIN branches b ON b.id = c.branch_id
			WHERE c.kind = $1 AND c.term = $2 AND c.charged AND c.backed_at IS NULL AND c.currency = $3
				AND c.created_at >= now() - make_interval(days => $4) AND b.country_code = $5 AND b.city = $6`,
			[]any{g.Kind, g.Term, b.Currency, tgGuessDays, b.CountryCode, b.City}, func(r pgx.Rows) error {
				var cPlan, cMerchant, cBid, next, price int64
				var cQ, slot int
				if err := r.Scan(&cPlan, &cMerchant, &cBid, &cQ, &next, &price, &slot); err != nil {
					return err
				}
				if slot == tgFirstSlot(g.Kind) {
					firsts = append(firsts, price)
				}
				if cPlan == plan && plan > 0 {
					g.WeekClicks++
					own += price
				}
				if g.Short {
					return nil
				}
				switch {
				case cPlan == plan && plan > 0:
					if next == 0 || score > next {
						n++
						spent += pricing.TgPrice(next, g.Q, g.Bid, fl.Floor)
					}
				case cMerchant == b.MerchantID:
					// its own merchant's other brand: never next to it (TG56)
				default:
					if theirs := pricing.TgScore(cBid, cQ); score > theirs {
						n++
						spent += pricing.TgPrice(theirs, g.Q, g.Bid, fl.Floor)
					}
				}
				return nil
			})
		if err != nil {
			return nil, err
		}
		if len(firsts) > 0 {
			slices.Sort(firsts)
			m := firsts[(len(firsts)+1)/2-1] // the lower of the middle two
			g.Median = &m
		}
		if g.WeekClicks > 0 {
			avg := (own*2 + int64(g.WeekClicks)) / (int64(g.WeekClicks) * 2)
			g.WeekAvg = &avg
		}
		g.Low, g.High, g.SpendLow, g.SpendHigh = tgGuessRange(n, spent, in.DailyBudget)
		allN += n
		allSpent += spent
	}
	out.Low, out.High, out.SpendLow, out.SpendHigh = tgGuessRange(allN, allSpent, in.DailyBudget)
	return out, nil
}

// tgGoodsHold says whether a store's goods hold a word (in their names or
// the platform's translations): a search for it gives R 1.20 (TG23).
func tgGoodsHold(ctx context.Context, q Querier, branchID int64, term string) (bool, error) {
	var yes bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_items i WHERE i.branch_id = $1 AND i.published AND NOT i.archived
		AND (strpos(lower(i.name), $2) > 0 OR strpos(lower(i.name_en), $2) > 0
			OR EXISTS (SELECT 1 FROM content_translations x WHERE x.entity = 'item' AND x.entity_id = i.id AND x.field = 'name'
				AND strpos(lower(x.text), $2) > 0)))`, branchID, term).Scan(&yes)
	return yes, err
}

// ---- the rules and their changes (TG28) ----

// TgRules is 竞价推广 → 规则: the floors in force of the store's country at
// each kind of place and those set to begin later, the places for ads (of
// a list of 60), and every change of the floors there, the last first.
type TgRules struct {
	Country  string               `json:"country"`
	Currency string               `json:"currency"`
	On       bool                 `json:"on"`
	Floors   map[string]*TgFloor  `json:"floors"`
	Coming   map[string][]TgFloor `json:"coming"`
	Slots    map[string][]int     `json:"slots"`
	Log      []TgFloor            `json:"log"`
	Limits   map[string]int       `json:"limits"`
	Notice   int                  `json:"notice_days"`
	// Timezone: the store's, to write the times in (none on the platform's)
	Timezone string `json:"timezone,omitempty"`
}

// tgRules reads a country's rules; platform: with who changed each floor.
func (a *App) tgRules(ctx context.Context, country string, platform bool) (*TgRules, error) {
	out := &TgRules{Country: country, Currency: CurrencyOf(country), Floors: map[string]*TgFloor{}, Coming: map[string][]TgFloor{},
		Slots: map[string][]int{tgNearby: tgSlots(60), tgSearch: tgSearchSlots(60), tgServices: tgSlots(60)},
		Log:   []TgFloor{}, Notice: int(tgRaiseNotice / (24 * time.Hour)),
		Limits: map[string]int{"words": tgWordsMax, "viewer_day": tgViewerDay, "viewer_minute": tgViewerMinute, "net_ten": tgNetTen,
			"token_minutes": int(tgTokenLife / time.Minute), "rate_days": tgRateDays, "city_shows": tgCityShowsLeast, "guess_days": tgGuessDays}}
	var err error
	if out.On, err = tgOn(ctx, a.DB, country); err != nil {
		return nil, err
	}
	// the mall's places, then the plaza's channels with ads (docs/LISTING_ADS_DESIGN.md §7.6)
	for _, k := range []string{tgNearby, tgSearch, tgServices, tgChHomes, tgChYp, tgChJobs} {
		if out.Floors[k], err = tgFloorNow(ctx, a.DB, country, k); err != nil {
			return nil, err
		}
		out.Coming[k] = []TgFloor{}
	}
	err = rowsEach(ctx, a.DB, `SELECT `+tgFloorCols+` FROM tg_floors f LEFT JOIN users u ON u.id = f.created_by
		WHERE f.country_code = $1 ORDER BY f.created_at DESC, f.id DESC LIMIT 100`, []any{country}, func(r pgx.Rows) error {
		f, err := scanTgFloor(r, platform)
		if err != nil {
			return err
		}
		out.Log = append(out.Log, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// those to come, the next one first, however long ago they were set
	err = rowsEach(ctx, a.DB, `SELECT `+tgFloorCols+` FROM tg_floors f LEFT JOIN users u ON u.id = f.created_by
		WHERE f.country_code = $1 AND f.starts_at > now() ORDER BY f.starts_at, f.id`, []any{country}, func(r pgx.Rows) error {
		f, err := scanTgFloor(r, platform)
		if err == nil {
			out.Coming[f.Kind] = append(out.Coming[f.Kind], f)
		}
		return err
	})
	return out, err
}

// MerchantTgRules is the rules page of a store (TG28).
func (a *App) MerchantTgRules(ctx context.Context, branchID int64) (*TgRules, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	r, err := a.tgRules(ctx, b.CountryCode, false)
	if r != nil {
		r.Timezone = b.Timezone
	}
	return r, err
}

// AdminTgRules is a country's rules and changes, with who made them.
func (a *App) AdminTgRules(ctx context.Context, country string) (*TgRules, error) {
	if !tgCountryRe.MatchString(country) {
		return nil, ErrValidation("unknown country")
	}
	return a.tgRules(ctx, country, true)
}

// tgTellRaise tells every store with a plan on in a country, by a message
// from the platform, of a floor set higher, before it begins (TG28): what
// it was, what it will be, from when (the store's day and time).
func tgTellRaise(ctx context.Context, tx pgx.Tx, was *TgFloor, kind string, floor, least int64, at time.Time) error {
	if was == nil {
		return nil
	}
	type store struct {
		id int64
		tz string
	}
	var stores []store
	// the plans of the floor's channel: the mall's three kinds of place, or
	// a channel of the plaza (docs/LISTING_ADS_DESIGN.md TG79)
	channel := "mall"
	if slices.Contains(tgChannels, kind) {
		channel = kind
	}
	err := rowsEach(ctx, tx, `SELECT DISTINCT b.id, b.timezone FROM tg_plans p JOIN branches b ON b.id = p.branch_id
		WHERE b.country_code = $1 AND p.active AND p.channel = $2 ORDER BY b.id`, []any{was.CountryCode, channel}, func(r pgx.Rows) error {
		var s store
		if err := r.Scan(&s.id, &s.tz); err != nil {
			return err
		}
		stores = append(stores, s)
		return nil
	})
	if err != nil {
		return err
	}
	where := map[string][2]string{tgNearby: {"附近的店", "stores nearby"}, tgSearch: {"搜索", "search"}, tgServices: {"到店服务", "in-store services"},
		tgChHomes: {"房屋", "homes"}, tgChYp: {"黄页", "the directory"}, tgChJobs: {"招聘", "jobs"}, tgChMarket: {"二手闲置", "second-hand"}}[kind]
	m := func(v int64) string { return fmtMoney(v, was.Currency) }
	for _, s := range stores {
		loc, err := time.LoadLocation(s.tz)
		if err != nil {
			loc = time.UTC
		}
		when := at.In(loc).Format("2006-01-02 15:04")
		zh := fmt.Sprintf("【竞价推广】平台调整了“%s”的规则，%s 起生效：底价 %s → %s，每日预算最少 %s → %s。之前的出价低于新底价的，到时候那里不再出广告，请在“市场营销 → 竞价推广 → 推广计划”调整；规则和规则更新记录在“竞价推广 → 规则”。",
			where[0], when, m(was.Floor), m(floor), m(was.MinDaily), m(least))
		en := fmt.Sprintf("[Sponsored listings] The platform changed the rules for %s, from %s: the floor %s → %s, the least daily budget %s → %s. A bid below the new floor stops showing there then; change it under Marketing → Sponsored listings → Plans. The rules and their changes are under Sponsored listings → Rules.",
			where[1], when, m(was.Floor), m(floor), m(was.MinDaily), m(least))
		if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: s.id, Text: zh + "\n" + en}); err != nil {
			return err
		}
	}
	return nil
}
