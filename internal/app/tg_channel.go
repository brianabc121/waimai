package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// A store's plans of the plaza's channels (docs/LISTING_ADS_DESIGN.md §7.1,
// §9.3, TG78–TG81): a brand's plan of a channel, its bids (a homes' plan
// one at each tab), its budget and hours, all its listings that may be
// promoted or those picked; the table of its listings with how complete
// each is, what it lacks and why one may not be promoted; the bid
// suggested. The owner changes a plan, anyone who reads the store's 推广
// stops it (TG14, §6.1). And the platform's side: the switches by country
// and channel (TG73), the directory's categories (§6.3) and 推广先审.

// TgChannelPage is a store's page of a channel.
type TgChannelPage struct {
	Channel   string   `json:"channel"`
	Kinds     []string `json:"kinds"`
	Currency  string   `json:"currency"`
	Timezone  string   `json:"timezone"`
	Country   string   `json:"country"`
	On        bool     `json:"on"`
	Available int64    `json:"available"`
	// the channel's floor in force and one set to begin later
	Floor  *TgFloor `json:"floor"`
	Coming *TgFloor `json:"coming"`
	// Suggest: the bid suggested at each kind (TG81)
	Suggest map[string]int64 `json:"suggest"`
	Brands  []TgChannelBrand `json:"brands"`
	Items   []TgItemRow      `json:"items"`
	Blocked *TgBlock         `json:"blocked"`
}

// TgChannelBrand is a brand of the store, its listings in the channel and
// its plan there, if it has one.
type TgChannelBrand struct {
	BrandID   int64   `json:"brand_id"`
	BrandName string  `json:"brand_name"`
	Items     int     `json:"items"`
	Plan      *TgPlan `json:"plan"`
}

// TgAway is a listing a plan picked that is not in the store's table now
// (run out, rented, sold): its code and title.
type TgAway struct {
	Code  string `json:"code"`
	Title string `json:"title"`
}

// TgItemRow is a listing of the store in the channel.
type TgItemRow struct {
	Code    string `json:"code"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	BrandID int64  `json:"brand_id"`
	// how complete (TG84), E from it (TG83), C (TG85) and the points the
	// owner reads (q × 6 at R 1.0, TG87): what it would bid with, also while
	// it may not be promoted (Can, Why). 0 only below 40 points complete
	Complete TgComplete `json:"complete"`
	E        int        `json:"e"`
	C        int        `json:"c"`
	Points   int        `json:"points"`
	// Can: it may be promoted now (TG75); Why: the first reason it may not
	Can bool   `json:"can"`
	Why string `json:"why,omitempty"`
	// Until: the platform stopped the store's posting until then
	// (store_off, hire_off)
	Until *time.Time `json:"until,omitempty"`
	// Review: its last 推广先审, where its category is looked at first
	Review *TgItemReview `json:"review,omitempty"`
	Picked bool          `json:"picked"`
	// the last 7 days at the places for ads, and the asks its clicks
	// brought (TG99)
	Shows  int   `json:"shows"`
	Clicks int   `json:"clicks"`
	Paid   int   `json:"paid"`
	Spent  int64 `json:"spent"`
	Asks   int   `json:"asks"`
	id     int64
}

// tgChannelOK says a channel of the plaza merchants have plans of (homes,
// the directory, jobs; 二手 is the people's only).
func tgChannelOK(channel string) bool {
	_, ok := tgChannelKinds[channel]
	return ok
}

var errTgChannel = Err(http.StatusNotFound, "TG_CHANNEL", "no such channel of ads")

// MerchantTgChannel is the store's page of a channel.
func (a *App) MerchantTgChannel(ctx context.Context, branchID int64, channel string) (*TgChannelPage, error) {
	if !tgChannelOK(channel) {
		return nil, errTgChannel
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &TgChannelPage{Channel: channel, Kinds: tgChannelKinds[channel], Currency: b.Currency, Timezone: b.Timezone, Country: b.CountryCode,
		Suggest: map[string]int64{}, Brands: []TgChannelBrand{}, Items: []TgItemRow{}}
	if out.On, err = tgChannelOn(ctx, a.DB, b.CountryCode, channel); err != nil {
		return nil, err
	}
	if out.Floor, err = tgFloorNow(ctx, a.DB, b.CountryCode, channel); err != nil {
		return nil, err
	}
	coming, err := scanTgFloor(a.DB.QueryRow(ctx, `SELECT `+tgFloorCols+` FROM tg_floors f LEFT JOIN users u ON u.id = f.created_by
		WHERE f.country_code = $1 AND f.kind = $2 AND f.starts_at > now() ORDER BY f.starts_at, f.id LIMIT 1`, b.CountryCode, channel), false)
	if err == nil {
		out.Coming = &coming
	} else if !isNoRows(err) {
		return nil, err
	}
	var bal int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0)::bigint FROM wallet_accounts WHERE merchant_id = $1 AND kind = 'tg_balance'
		AND currency = $2`, b.MerchantID, b.Currency).Scan(&bal); err != nil {
		return nil, err
	}
	pending, err := tgPending(ctx, a.DB, b.MerchantID, b.Currency)
	if err != nil {
		return nil, err
	}
	out.Available = bal - pending
	if out.Blocked, err = tgBlockOf(ctx, a.DB, b.MerchantID); err != nil {
		return nil, err
	}
	// the store's brands, and their plans of the channel
	err = rowsEach(ctx, a.DB, `SELECT br.id, br.name FROM brands br WHERE br.branch_id = $1 AND br.status = 'active'
		ORDER BY br.is_main DESC, br.sort, br.id`, []any{b.ID}, func(r pgx.Rows) error {
		var x TgChannelBrand
		if err := r.Scan(&x.BrandID, &x.BrandName); err != nil {
			return err
		}
		out.Brands = append(out.Brands, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	plans, err := tgChannelPlans(ctx, a.DB, b.ID, channel)
	if err != nil {
		return nil, err
	}
	for i := range out.Brands {
		for _, p := range plans {
			if p.BrandID == out.Brands[i].BrandID {
				out.Brands[i].Plan = p
			}
		}
	}
	if out.Items, err = a.tgItemRows(ctx, b, channel, plans); err != nil {
		return nil, err
	}
	// the listings picked that are not in the table (run out, rented, sold):
	// they stay the plan's, for when they are back
	here := map[string]bool{}
	for _, it := range out.Items {
		here[it.Code] = true
	}
	for _, p := range plans {
		p.Away = slices.DeleteFunc(p.Away, func(x TgAway) bool { return here[x.Code] })
	}
	for _, it := range out.Items {
		for i := range out.Brands {
			if out.Brands[i].BrandID == it.BrandID {
				out.Brands[i].Items++
			}
		}
	}
	if out.Floor != nil {
		for _, k := range out.Kinds {
			if out.Suggest[k], err = tgSuggestOf(ctx, a.DB, b, channel, k, out.Floor.Floor); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// tgChannelPlans are a store's plans of a channel, each with its bids and
// the listings it picked.
func tgChannelPlans(ctx context.Context, q Querier, branchID int64, channel string) ([]*TgPlan, error) {
	var plans []*TgPlan
	err := rowsEach(ctx, q, `SELECT `+tgPlanCols+tgPlanFrom+` WHERE p.branch_id = $1 AND p.channel = $2 AND p.chain_brand_id IS NULL ORDER BY p.id`,
		[]any{branchID, channel}, func(r pgx.Rows) error {
			p, err := scanTgPlan(r, false)
			if err != nil {
				return err
			}
			p.Picked, p.Away = []string{}, []TgAway{}
			plans = append(plans, p)
			return nil
		})
	if err != nil || len(plans) == 0 {
		return plans, err
	}
	ids := make([]int64, len(plans))
	byID := map[int64]*TgPlan{}
	for i, p := range plans {
		ids[i], byID[p.ID] = p.ID, p
	}
	if err = withTgBids(ctx, q, plans); err != nil {
		return nil, err
	}
	// those deleted are not the plan's any more: a save would refuse them
	err = rowsEach(ctx, q, `SELECT i.plan_id, COALESCE(h.code, y.code, j.id::text, ''), COALESCE(h.title, y.name, j.title, '') FROM tg_plan_items i
			LEFT JOIN house_listings h ON i.target_kind = 'house' AND h.id = i.target_id AND h.status NOT IN ('removed', 'deleted')
			LEFT JOIN yp_entries y ON i.target_kind = 'yp' AND y.id = i.target_id AND y.status <> 'deleted'
			LEFT JOIN hire_posts j ON i.target_kind = 'job' AND j.id = i.target_id AND j.status <> 'deleted'
		WHERE i.plan_id = ANY($1) ORDER BY 2`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var x TgAway
		if err := r.Scan(&id, &x.Code, &x.Title); err != nil {
			return err
		}
		if x.Code != "" {
			byID[id].Picked = append(byID[id].Picked, x.Code)
			byID[id].Away = append(byID[id].Away, x)
		}
		return nil
	})
	return plans, err
}

// tgItemRows is the table of the store's listings in a channel (the live
// ones and those the platform looks at first, the newest first): the newest
// 200, with those its plans picked whichever they are. One picked that was
// older than those read as gone while it was being shown (review 1184f67
// B50a-7).
func (a *App) tgItemRows(ctx context.Context, b *Branch, channel string, plans []*TgPlan) ([]TgItemRow, error) {
	out := []TgItemRow{}
	target := ""
	picked := []string{}
	for _, p := range plans {
		picked = append(picked, p.Picked...)
	}
	switch channel {
	case tgChHomes:
		target = "house"
		var ids []int64
		err := rowsEach(ctx, a.DB, `SELECT h.id, h.code, h.title, h.deal, h.brand_id, h.status, h.kind, h.role, h.said_gone_at IS NOT NULL,
				h.agent_user_id IS NOT NULL, EXISTS (SELECT 1 FROM house_licenses l WHERE (l.brand_id = h.brand_id OR l.user_id = h.agent_user_id)
					AND l.checked_at > now() - interval '365 days'),
				EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'house' AND c.target_id = h.id AND c.status = 'open'
					AND 'report' = ANY(c.sources)),
				(SELECT hb.house_off_until FROM branches hb WHERE hb.id = h.branch_id AND hb.house_off_until > now())
			FROM house_listings h WHERE h.branch_id = $1 AND h.status IN ('pending', 'published') AND h.phase IN ('open', 'talking')
				AND h.expires_at > now() ORDER BY (h.code = ANY($2)) DESC, h.id DESC LIMIT 200`, []any{b.ID, picked}, func(r pgx.Rows) error {
			var x TgItemRow
			var deal, status, kind, role string
			var gone, agent, licensed, reported bool
			var off *time.Time
			if err := r.Scan(&x.id, &x.Code, &x.Title, &deal, &x.BrandID, &status, &kind, &role, &gone, &agent, &licensed, &reported, &off); err != nil {
				return err
			}
			x.Kind = tgHomesKind(deal)
			switch {
			case status == "pending":
				x.Why = "pending"
			case off != nil:
				x.Why, x.Until = "store_off", off
			case gone:
				x.Why = "said_gone"
			case kind == "presale":
				x.Why = "presale"
			case reported:
				x.Why = "report"
			case !agent:
				x.Why = "agent"
			case role == "agent" && !licensed:
				x.Why = "license"
			}
			out = append(out, x)
			ids = append(ids, x.id)
			return nil
		})
		if err != nil {
			return nil, err
		}
		scores, err := houseComplete(ctx, a.DB, ids)
		if err != nil {
			return nil, err
		}
		for i := range out {
			if c := scores[out[i].id]; c != nil {
				out[i].Complete = *c
			}
		}
	case tgChYp:
		target = "yp"
		rows, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE e.branch_id = $1 AND e.status IN ('live', 'paused')
			ORDER BY (e.code = ANY($2)) DESC, e.id DESC LIMIT 200`, b.ID, picked)
		if err != nil {
			return nil, err
		}
		list, err := pgx.CollectRows(rows, scanYp)
		if err != nil {
			return nil, err
		}
		_, cats, err := ypCategories(ctx, a.DB, true)
		if err != nil {
			return nil, err
		}
		rules, err := tgCatRules(ctx, a.DB, tgChYp)
		if err != nil {
			return nil, err
		}
		var ids []int64
		for _, e := range list {
			ids = append(ids, e.ID)
		}
		reviews, err := tgLastReviews(ctx, a.DB, "yp", ids)
		if err != nil {
			return nil, err
		}
		reported, passed := map[int64]bool{}, map[int64]bool{}
		err = rowsEach(ctx, a.DB, `SELECT e.id, `+ypReportedSQL+`, `+ypLookedOK+` FROM yp_entries e WHERE e.id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
			var id int64
			var rep, ok bool
			if err := r.Scan(&id, &rep, &ok); err != nil {
				return err
			}
			reported[id], passed[id] = rep, ok
			return nil
		})
		if err != nil {
			return nil, err
		}
		now := time.Now()
		for _, e := range list {
			x := TgItemRow{id: e.ID, Code: e.Code, Title: e.Name, Kind: "yp", BrandID: e.BrandID, Complete: *e.complete(), Review: reviews[e.ID]}
			rule := ypCatRule(rules, cats, e.CategoryID, e.ExtraCats)
			switch {
			case e.Status != "live":
				x.Why = "paused"
			case e.PostStatus != "published":
				x.Why = "pending"
			case e.BrandID == 0 || e.ByAdmin != 0 || e.MergedInto != 0:
				x.Why = "not_own"
			case e.flag(now) != "":
				x.Why = "flag"
			case e.HeldAt != nil:
				x.Why = "numbers_held"
			case rule == "no":
				x.Why = "category_no"
			case rule == "none":
				x.Why = "category_none"
			case !e.ypAdOK(now):
				x.Why = "phone"
			case rule == "review" && !passed[e.ID]:
				x.Why = "review"
			case reported[e.ID]:
				x.Why = "report"
			}
			if rule != "review" {
				x.Review = nil
			}
			out = append(out, x)
		}
	case tgChJobs:
		// the store's own jobs (a job with no brand is its main brand's)
		target = "job"
		var ids []int64
		err := rowsEach(ctx, a.DB, `SELECT j.id, j.title, COALESCE(j.brand_id, (SELECT x.id FROM brands x WHERE x.branch_id = j.branch_id AND x.is_main), 0),
				j.status, j.held, CASE WHEN b.hire_off_until > now() THEN b.hire_off_until END,
				EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'job' AND c.target_id = j.id AND c.status = 'open'
					AND 'report' = ANY(c.sources))
			FROM hire_posts j JOIN branches b ON b.id = j.branch_id WHERE j.branch_id = $1 AND j.poster = 'store'
				AND j.status IN ('pending', 'published') AND j.phase = 'open' AND j.expires_at > now()
			ORDER BY (j.id::text = ANY($2)) DESC, j.id DESC LIMIT 200`, []any{b.ID, picked},
			func(r pgx.Rows) error {
				var x TgItemRow
				var status string
				var held, reported bool
				var off *time.Time
				if err := r.Scan(&x.id, &x.Title, &x.BrandID, &status, &held, &off, &reported); err != nil {
					return err
				}
				x.Code, x.Kind = strconv.FormatInt(x.id, 10), "jobs"
				switch {
				case status == "pending" || held:
					x.Why = "pending"
				case off != nil:
					x.Why, x.Until = "hire_off", off
				case reported:
					x.Why = "report"
				}
				out = append(out, x)
				ids = append(ids, x.id)
				return nil
			})
		if err != nil {
			return nil, err
		}
		scores, err := jobComplete(ctx, a.DB, ids)
		if err != nil {
			return nil, err
		}
		for i := range out {
			if c := scores[out[i].id]; c != nil {
				out[i].Complete = *c
			}
		}
	}
	slices.SortFunc(out, func(x, y TgItemRow) int { return cmp.Compare(y.id, x.id) })
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].id
	}
	rate := map[int64]int{}
	err := rowsEach(ctx, a.DB, `SELECT target_id, c FROM tg_item_rates WHERE target_kind = $1 AND target_id = ANY($2)`, []any{target, ids},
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
	type week struct {
		shows, clicks, paid int
		spent               int64
	}
	weeks := map[int64]*week{}
	at := func(id int64) *week {
		if weeks[id] == nil {
			weeks[id] = &week{}
		}
		return weeks[id]
	}
	err = rowsEach(ctx, a.DB, `SELECT target_id, count(*)::int, (count(*) FILTER (WHERE charged AND backed_at IS NULL))::int,
			COALESCE(sum(price) FILTER (WHERE charged AND backed_at IS NULL), 0)::bigint
		FROM tg_clicks WHERE target_kind = $1 AND target_id = ANY($2) AND merchant_id = $3 AND created_at > now() - interval '7 days' GROUP BY 1`,
		[]any{target, ids, b.MerchantID}, func(r pgx.Rows) error {
			var id int64
			var w week
			if err := r.Scan(&id, &w.clicks, &w.paid, &w.spent); err != nil {
				return err
			}
			x := at(id)
			x.clicks, x.paid, x.spent = w.clicks, w.paid, w.spent
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT target_id, sum(shows)::int FROM tg_item_shows WHERE target_kind = $1 AND target_id = ANY($2)
		AND day > (now() AT TIME ZONE $3)::date - 7 GROUP BY 1`, []any{target, ids, b.Timezone}, func(r pgx.Rows) error {
		var id int64
		var n int
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		at(id).shows = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	// the asks of the week's clicks signed in
	var listed []tgAskClick
	err = rowsEach(ctx, a.DB, `SELECT viewer, target_id, created_at FROM tg_clicks WHERE target_kind = $1 AND target_id = ANY($2) AND merchant_id = $3
		AND created_at > now() - interval '7 days' AND viewer <> ''`, []any{target, ids, b.MerchantID}, func(r pgx.Rows) error {
		c := tgAskClick{target: target}
		if err := r.Scan(&c.viewer, &c.id, &c.at); err != nil {
			return err
		}
		c.row = len(listed)
		listed = append(listed, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	asked := map[int64]int{}
	hits, err := a.tgAsks(ctx, a.DB, listed)
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		asked[listed[h.row].id]++
	}
	for i := range out {
		x := &out[i]
		x.Asks = asked[x.id]
		if x.Why == "" && x.Complete.Score < 40 {
			x.Why = "complete"
		}
		x.Can = x.Why == ""
		x.C = 100
		if c, ok := rate[x.id]; ok {
			x.C = c
		}
		if e, ok := pricing.TgListingE(x.Complete.Score); ok {
			x.E = e
			x.Points = pricing.TgPoints(pricing.TgQuality(e, x.C, 100))
		}
		for _, p := range plans {
			if p.BrandID == x.BrandID && slices.Contains(p.Picked, x.Code) {
				x.Picked = true
			}
		}
		if w := weeks[x.id]; w != nil {
			x.Shows, x.Clicks, x.Paid, x.Spent = w.shows, w.clicks, w.paid, w.spent
		}
	}
	return out, nil
}

// tgSuggestOf is the bid suggested to a store at a kind of a channel
// (TG81): the median of the prices of the paid clicks there in the last 7
// days, in the city of the store's listings (all the country's when it has
// none yet).
func tgSuggestOf(ctx context.Context, q Querier, b *Branch, channel, kind string, floor int64) (int64, error) {
	var plaza int64
	sql := `SELECT COALESCE((SELECT plaza_id FROM house_listings WHERE branch_id = $1 AND plaza_id IS NOT NULL GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1), 0)`
	if channel == tgChYp {
		sql = `SELECT COALESCE((SELECT plaza_id FROM yp_entries WHERE branch_id = $1 AND plaza_id IS NOT NULL GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1), 0)`
	}
	// a job has no city of its own (it is where the store is): the country's
	if channel != tgChJobs {
		if err := q.QueryRow(ctx, sql, b.ID).Scan(&plaza); err != nil {
			return 0, err
		}
	}
	// the stores' clicks and the people's (推一推): the same auction (TG81)
	return tgcSuggestOf(ctx, q, kind, b.Currency, b.CountryCode, plaza, floor)
}

// TgChannelPlanInput is what the owner sets of a brand's plan of a channel.
type TgChannelPlanInput struct {
	Active      bool             `json:"active"`
	DailyBudget int64            `json:"daily_budget"`
	Bids        map[string]int64 `json:"bids"`
	Hours       [][]string       `json:"hours"`
	// ItemsMode: all (全部能推的) or picked (只推选中的, Items their codes)
	ItemsMode string   `json:"items_mode"`
	Items     []string `json:"items"`
}

// tgPickedMax: so many listings a plan picks at most.
const tgPickedMax = 50

// SaveTgChannelPlan opens or changes a brand's plan of a channel (the
// owner's): each bid at the channel's floor or more and not more than the
// day's budget, one at least; the budget at the country's least; up to
// three spans of hours in the store's time; the listings picked the
// store's own of the brand in the channel.
func (a *App) SaveTgChannelPlan(ctx context.Context, user *User, branchID int64, channel string, brandID int64, in TgChannelPlanInput) (*TgChannelPage, error) {
	if !tgChannelOK(channel) {
		return nil, errTgChannel
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	// 竞价推广 off: no plan set going (F25, GJ7)
	if in.Active {
		if err := needFeature(ctx, a.DB, branchID, "tg"); err != nil {
			return nil, err
		}
	}
	if in.Hours == nil {
		in.Hours = [][]string{}
	}
	if len(in.Hours) > 3 {
		return nil, ErrValidation("at most three spans of hours")
	}
	for _, h := range in.Hours {
		if len(h) != 2 || !tgClockRe.MatchString(h[0]) || !tgClockRe.MatchString(h[1]) || h[0] >= h[1] {
			return nil, ErrValidation("hours are like 11:00–14:00, the end after the start")
		}
	}
	if in.DailyBudget <= 0 || in.DailyBudget > moneyMax {
		return nil, ErrValidation("say a day's budget")
	}
	kinds := tgChannelKinds[channel]
	n := 0
	for k, v := range in.Bids {
		if !slices.Contains(kinds, k) || v < 0 {
			return nil, ErrD(http.StatusUnprocessableEntity, "TG_KIND", "no such kind of bid in the channel", map[string]any{"kind": k})
		}
		if v > 0 {
			n++
		}
	}
	if n == 0 {
		return nil, ErrValidation("bid at one place at least")
	}
	if in.ItemsMode == "" {
		in.ItemsMode = "all"
	}
	if in.ItemsMode != "all" && in.ItemsMode != "picked" {
		return nil, ErrValidation("items_mode is all or picked")
	}
	if in.ItemsMode == "all" {
		in.Items = nil
	}
	codes := []string{}
	for _, c := range in.Items {
		if c = strings.TrimSpace(c); c != "" && !slices.Contains(codes, c) {
			codes = append(codes, c)
		}
	}
	if in.ItemsMode == "picked" && len(codes) == 0 {
		return nil, ErrValidation("pick one listing at least")
	}
	if len(codes) > tgPickedMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d listings", tgPickedMax))
	}
	floor, err := tgFloorNow(ctx, a.DB, b.CountryCode, channel)
	if err != nil {
		return nil, err
	}
	if floor == nil || floor.Currency != b.Currency {
		return nil, Err(http.StatusConflict, "TG_NOT_HERE", "the platform has not set ads of this channel up in the store's country yet")
	}
	for _, k := range kinds {
		v := in.Bids[k]
		if v == 0 {
			continue
		}
		if v < floor.Floor {
			return nil, ErrD(http.StatusUnprocessableEntity, "TG_BID_LOW", "the bid is below the floor", map[string]any{"floor": floor.Floor, "kind": k})
		}
		if v > in.DailyBudget {
			return nil, ErrD(http.StatusUnprocessableEntity, "TG_BID_OVER", "a bid is more than the day's budget", map[string]any{"kind": k})
		}
	}
	if in.DailyBudget < floor.MinDaily {
		return nil, ErrD(http.StatusUnprocessableEntity, "TG_BUDGET_LOW", "the day's budget is below the least", map[string]any{"least": floor.MinDaily})
	}
	hours, _ := json.Marshal(in.Hours)
	target := map[string]string{tgChHomes: "house", tgChYp: "yp", tgChJobs: "job"}[channel]
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// held, so that two saves of the first plan at once are one after the other
		err := tx.QueryRow(ctx, `SELECT id FROM brands WHERE id = $1 AND branch_id = $2 AND status = 'active' FOR NO KEY UPDATE`, brandID, b.ID).
			Scan(&brandID)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// the listings picked: the store's own of the brand in the channel
		items := []int64{} // never nil: NOT (x = ANY(NULL)) takes nothing out
		if len(codes) > 0 {
			sql := `SELECT id FROM house_listings WHERE code = ANY($1) AND branch_id = $2 AND brand_id = $3 AND status NOT IN ('removed', 'deleted')`
			switch channel {
			case tgChYp:
				sql = `SELECT id FROM yp_entries WHERE code = ANY($1) AND branch_id = $2 AND brand_id = $3 AND status <> 'deleted'`
			case tgChJobs:
				// a job is told by its number; one with no brand is the store's main brand's
				sql = `SELECT j.id FROM hire_posts j WHERE j.id::text = ANY($1) AND j.branch_id = $2 AND j.poster = 'store'
					AND COALESCE(j.brand_id, (SELECT x.id FROM brands x WHERE x.branch_id = j.branch_id AND x.is_main)) = $3 AND j.status <> 'deleted'`
			}
			if err := rowsEach(ctx, tx, sql, []any{codes, b.ID, brandID}, func(r pgx.Rows) error {
				var id int64
				if err := r.Scan(&id); err != nil {
					return err
				}
				items = append(items, id)
				return nil
			}); err != nil {
				return err
			}
			if len(items) != len(codes) {
				return Err(http.StatusUnprocessableEntity, "TG_ITEM", "a listing picked is not the brand's in this channel")
			}
		}
		var id int64
		var was *TgPlan
		err = tx.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1 AND channel = $2 FOR UPDATE`, brandID, channel).Scan(&id)
		if err != nil && !isNoRows(err) {
			return err
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO tg_plans (merchant_id, branch_id, brand_id, channel, items_mode, currency, daily_budget, hours,
					active, created_by, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10) RETURNING id`, b.MerchantID, b.ID, brandID, channel,
				in.ItemsMode, b.Currency, in.DailyBudget, hours, in.Active, user.ID).Scan(&id); err != nil {
				return err
			}
		} else {
			if was, err = scanTgPlan(tx.QueryRow(ctx, `SELECT `+tgPlanCols+tgPlanFrom+` WHERE p.id = $1`, id), false); err != nil {
				return err
			}
			if was.Currency != b.Currency {
				return Err(http.StatusConflict, "TG_CURRENCY", "the store's currency changed: the plan's day was in another")
			}
			if _, err := tx.Exec(ctx, `UPDATE tg_plans SET daily_budget = $2, hours = $3, active = $4, items_mode = $5, updated_by = $6,
				updated_at = now() WHERE id = $1`, id, in.DailyBudget, hours, in.Active, in.ItemsMode, user.ID); err != nil {
				return err
			}
		}
		for _, k := range kinds {
			v := in.Bids[k]
			if v == 0 {
				if _, err := tx.Exec(ctx, `DELETE FROM tg_bids WHERE plan_id = $1 AND kind = $2`, id, k); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO tg_bids (plan_id, kind, term, bid) VALUES ($1, $2, '', $3)
				ON CONFLICT (plan_id, kind, term) DO UPDATE SET bid = EXCLUDED.bid`, id, k, v); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tg_plan_items WHERE plan_id = $1 AND NOT (target_id = ANY($2))`, id, items); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tg_plan_items (plan_id, target_kind, target_id) SELECT $1, $2, unnest($3::bigint[])
			ON CONFLICT DO NOTHING`, id, target, items); err != nil {
			return err
		}
		if was != nil {
			if err := tgDayGoesOn(ctx, tx, id, was.DailyBudget, in.DailyBudget); err != nil {
				return err
			}
		}
		detail := map[string]any{"channel": channel, "brand": brandID, "active": in.Active, "daily_budget": in.DailyBudget, "bids": in.Bids,
			"hours": in.Hours, "items_mode": in.ItemsMode, "items": codes}
		if was != nil {
			detail["was"] = map[string]any{"active": was.Active, "daily_budget": was.DailyBudget, "hours": was.Hours, "items_mode": was.ItemsMode}
		}
		return audit(ctx, tx, b.ID, 0, Actor{Type: "staff", ID: user.ID}, "tg.plan_saved", detail)
	})
	if err != nil {
		return nil, err
	}
	return a.MerchantTgChannel(ctx, branchID, channel)
}

// StopTgChannelPlan turns a brand's plan of a channel off (anyone who reads
// the store's 推广).
func (a *App) StopTgChannelPlan(ctx context.Context, user *User, branchID int64, channel string, brandID int64) (*TgChannelPage, error) {
	if !tgChannelOK(channel) {
		return nil, errTgChannel
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tg_plans SET active = false, updated_by = $4, updated_at = now()
			WHERE brand_id = $1 AND branch_id = $2 AND channel = $3`, brandID, branchID, channel, user.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: user.ID}, "tg.plan_stopped", map[string]any{"channel": channel, "brand": brandID})
	})
	if err != nil {
		return nil, err
	}
	return a.MerchantTgChannel(ctx, branchID, channel)
}

// ---- which categories may be promoted (§6.3) ----

// TgCatRule is how a category of a channel may be promoted: ok, review
// (推广先审), no, none (不出广告: not a business).
type TgCatRule struct {
	Channel    string `json:"channel"`
	CategoryID int64  `json:"category_id"`
	Slug       string `json:"slug,omitempty"`
	ParentID   int64  `json:"parent_id,omitempty"`
	// Names: the category's in each language, for the platform's page
	Names     json.RawMessage `json:"names,omitempty"`
	Rule      string          `json:"rule"`
	Note      string          `json:"note"`
	UpdatedAt *time.Time      `json:"updated_at,omitempty"`
}

var tgCatRuleKinds = []string{"ok", "review", "no", "none"}

// tgCatRules are a channel's rules by category.
func tgCatRules(ctx context.Context, q Querier, channel string) (map[int64]string, error) {
	out := map[int64]string{}
	err := rowsEach(ctx, q, `SELECT category_id, rule FROM tg_cat_rules WHERE channel = $1`, []any{channel}, func(r pgx.Rows) error {
		var id int64
		var rule string
		if err := r.Scan(&id, &rule); err != nil {
			return err
		}
		out[id] = rule
		return nil
	})
	return out, err
}

// tgRuleRank: how strict a rule is.
var tgRuleRank = map[string]int{"": 0, "ok": 0, "review": 1, "none": 2, "no": 3}

// tgCatRuleOf is the rule of a category: its own, else its parent's; the
// stricter of them (no, none, review, ok).
func tgCatRuleOf(rules map[int64]string, cats map[int64]*YpCategory, id int64) string {
	rule := rules[id]
	if c := cats[id]; c != nil && c.ParentID != 0 && tgRuleRank[rules[c.ParentID]] > tgRuleRank[rule] {
		rule = rules[c.ParentID]
	}
	if rule == "" {
		return "ok"
	}
	return rule
}

// ypCatRule is the rule of a directory's entry: the strictest of the
// categories it is listed in, its own and the ones it adds, or a store
// adds the one it may not promote in and is promoted there all the same
// (review bea0966 B50c-2).
func ypCatRule(rules map[int64]string, cats map[int64]*YpCategory, id int64, extra []int64) string {
	rule := tgCatRuleOf(rules, cats, id)
	for _, x := range extra {
		if r := tgCatRuleOf(rules, cats, x); tgRuleRank[r] > tgRuleRank[rule] {
			rule = r
		}
	}
	return rule
}

// ypCatsRuled: a category the entry e is listed in, or its parent, is
// promoted by one of the rules.
func ypCatsRuled(rules string) string {
	return `EXISTS (SELECT 1 FROM yp_categories c JOIN tg_cat_rules r ON r.channel = 'yp' AND r.category_id IN (c.id, c.parent_id)
		WHERE (c.id = e.category_id OR c.id = ANY(e.extra_cats)) AND r.rule IN (` + rules + `))`
}

// ypLookedOK: the platform's last word on the entry e's license is yes and
// still good. One being looked at again keeps the word it had; one turned
// down since ends it (review bea0966 B50c-1).
const ypLookedOK = `COALESCE((SELECT v.status = 'ok' AND v.ok_until > now() FROM tg_item_reviews v
	WHERE v.target_kind = 'yp' AND v.target_id = e.id AND v.status <> 'asked' ORDER BY v.id DESC LIMIT 1), false)`

// AdminTgCatRules are the directory's categories with their rules.
func (a *App) AdminTgCatRules(ctx context.Context) ([]TgCatRule, error) {
	out := []TgCatRule{}
	err := rowsEach(ctx, a.DB, `SELECT c.id, c.slug, COALESCE(c.parent_id, 0), c.names, COALESCE(r.rule, 'ok'), COALESCE(r.note, ''), r.updated_at
			FROM yp_categories c LEFT JOIN tg_cat_rules r ON r.channel = 'yp' AND r.category_id = c.id
		ORDER BY COALESCE(c.parent_id, c.id), c.parent_id IS NOT NULL, c.sort, c.id`, nil, func(r pgx.Rows) error {
		x := TgCatRule{Channel: tgChYp}
		if err := r.Scan(&x.CategoryID, &x.Slug, &x.ParentID, &x.Names, &x.Rule, &x.Note, &x.UpdatedAt); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// SetTgCatRule sets how a category of the directory may be promoted; the
// ads of one that may not any more stop at once.
func (a *App) SetTgCatRule(ctx context.Context, actor AdminActor, in TgCatRule) ([]TgCatRule, error) {
	in.Note = strings.TrimSpace(in.Note)
	if in.Channel != tgChYp || !slices.Contains(tgCatRuleKinds, in.Rule) {
		return nil, ErrValidation("channel yp, rule ok, review, no or none")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_categories WHERE id = $1)`, in.CategoryID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tg_cat_rules (channel, category_id, rule, note, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (channel, category_id) DO UPDATE SET rule = EXCLUDED.rule, note = EXCLUDED.note, updated_by = EXCLUDED.updated_by,
				updated_at = now()`, in.Channel, in.CategoryID, in.Rule, in.Note, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.cat_rule", "yp_category", in.CategoryID, map[string]any{"rule": in.Rule, "note": in.Note})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgCatRules(ctx)
}

// ---- 推广先审 (§6.3, §9.4) ----

// TgItemReview is a store's ask that the platform look at the license of
// a listing of a category looked at first.
type TgItemReview struct {
	ID         int64      `json:"id"`
	TargetKind string     `json:"target_kind"`
	Code       string     `json:"code"`
	Title      string     `json:"title"`
	Category   string     `json:"category,omitempty"`
	MerchantID int64      `json:"merchant_id,omitempty"`
	Merchant   string     `json:"merchant_name,omitempty"`
	BranchID   int64      `json:"branch_id,omitempty"`
	Store      string     `json:"store,omitempty"`
	Files      []int64    `json:"files"`
	Note       string     `json:"note"`
	Status     string     `json:"status"`
	Answer     string     `json:"answer"`
	OkUntil    *time.Time `json:"ok_until,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	By         string     `json:"by,omitempty"`
}

const tgReviewCols = `v.id, v.target_kind, COALESCE(y.code, ''), COALESCE(y.name, ''), COALESCE(c.slug, ''), COALESCE(v.merchant_id, 0), COALESCE(m.name, ''),
	COALESCE(v.branch_id, 0), COALESCE(b.name, ''), v.files, v.note, v.status, v.answer, v.ok_until, v.created_at, v.decided_at,
	COALESCE(u.display_name, '')`

const tgReviewFrom = ` FROM tg_item_reviews v LEFT JOIN yp_entries y ON v.target_kind = 'yp' AND y.id = v.target_id
	LEFT JOIN yp_categories c ON c.id = y.category_id LEFT JOIN merchants m ON m.id = v.merchant_id LEFT JOIN branches b ON b.id = v.branch_id
	LEFT JOIN users u ON u.id = v.decided_by`

func scanTgReview(r pgx.Row, platform bool) (*TgItemReview, error) {
	var v TgItemReview
	var files []byte
	err := r.Scan(&v.ID, &v.TargetKind, &v.Code, &v.Title, &v.Category, &v.MerchantID, &v.Merchant, &v.BranchID, &v.Store, &files, &v.Note,
		&v.Status, &v.Answer, &v.OkUntil, &v.CreatedAt, &v.DecidedAt, &v.By)
	if err != nil {
		return nil, err
	}
	v.Files = []int64{}
	_ = json.Unmarshal(files, &v.Files)
	if !platform {
		v.Merchant, v.By = "", ""
	}
	return &v, nil
}

// tgLastReviews are the last asks of listings.
func tgLastReviews(ctx context.Context, q Querier, target string, ids []int64) (map[int64]*TgItemReview, error) {
	out := map[int64]*TgItemReview{}
	err := rowsEach(ctx, q, `SELECT DISTINCT ON (v.target_id) v.target_id, `+tgReviewCols+tgReviewFrom+`
		WHERE v.target_kind = $1 AND v.target_id = ANY($2) ORDER BY v.target_id, v.id DESC`, []any{target, ids}, func(r pgx.Rows) error {
		var id int64
		var v TgItemReview
		var files []byte
		if err := r.Scan(&id, &v.ID, &v.TargetKind, &v.Code, &v.Title, &v.Category, &v.MerchantID, &v.Merchant, &v.BranchID, &v.Store, &files,
			&v.Note, &v.Status, &v.Answer, &v.OkUntil, &v.CreatedAt, &v.DecidedAt, &v.By); err != nil {
			return err
		}
		v.Files = []int64{}
		_ = json.Unmarshal(files, &v.Files)
		v.Merchant, v.By = "", ""
		out[id] = &v
		return nil
	})
	return out, err
}

// TgReviewAsk is a store's ask: the listing, the photos of its license
// (the store's pictures sent as for a payment) and a note.
type TgReviewAsk struct {
	Code  string  `json:"code"`
	Files []int64 `json:"files"`
	Note  string  `json:"note"`
}

// AskTgReview sends a directory's entry of the store, of a category looked
// at first, with the photos of its license (1 to 5) to the platform; one
// ask a listing at a time (TG_REVIEW_ASKED). The owner's, as a plan is.
func (a *App) AskTgReview(ctx context.Context, user *User, branchID int64, in TgReviewAsk) (*TgChannelPage, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Files) == 0 || len(in.Files) > 5 {
		return nil, ErrValidation("send 1 to 5 photos of the license")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id, cat int64
		var extra []int64
		err := tx.QueryRow(ctx, `SELECT id, category_id, extra_cats FROM yp_entries WHERE code = $1 AND branch_id = $2 AND status <> 'deleted' FOR UPDATE`,
			in.Code, b.ID).Scan(&id, &cat, &extra)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		rules, err := tgCatRules(ctx, tx, tgChYp)
		if err != nil {
			return err
		}
		_, cats, err := ypCategories(ctx, tx, true)
		if err != nil {
			return err
		}
		if ypCatRule(rules, cats, cat, extra) != "review" {
			return Err(http.StatusConflict, "TG_REVIEW_NOT_NEEDED", "this category is not looked at first")
		}
		var asked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tg_item_reviews WHERE target_kind = 'yp' AND target_id = $1 AND status = 'asked')`, id).
			Scan(&asked); err != nil {
			return err
		}
		if asked {
			return Err(http.StatusConflict, "TG_REVIEW_ASKED", "the platform is looking at this one already")
		}
		var mine int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fee_files WHERE id = ANY($1) AND kind = 'proof' AND merchant_id = $2`, in.Files, b.MerchantID).
			Scan(&mine); err != nil {
			return err
		}
		if mine != len(in.Files) {
			return ErrValidation("a photo is not the store's")
		}
		files, _ := json.Marshal(in.Files)
		var rid int64
		if err := tx.QueryRow(ctx, `INSERT INTO tg_item_reviews (target_kind, target_id, merchant_id, branch_id, files, note, asked_by)
			VALUES ('yp', $1, $2, $3, $4, $5, $6) RETURNING id`, id, b.MerchantID, b.ID, files, in.Note, user.ID).Scan(&rid); err != nil {
			return err
		}
		return audit(ctx, tx, b.ID, 0, Actor{Type: "staff", ID: user.ID}, "tg.review_asked", map[string]any{"code": in.Code, "review": rid})
	})
	if err != nil {
		return nil, err
	}
	return a.MerchantTgChannel(ctx, branchID, tgChYp)
}

// TgReviewList is the platform's list of asks.
type TgReviewList struct {
	Reviews []*TgItemReview `json:"reviews"`
	More    bool            `json:"more"`
}

// AdminTgReviews lists the asks (asked: the oldest first; else the newest).
func (a *App) AdminTgReviews(ctx context.Context, status string, before int64) (*TgReviewList, error) {
	out := &TgReviewList{Reviews: []*TgItemReview{}}
	where, order := `v.status = 'asked'`, `v.id`
	args := []any{}
	switch {
	case status == "ok" || status == "refused":
		where, order, args = `v.status = $1`, `v.id DESC`, []any{status}
		if before > 0 {
			where += ` AND v.id < $2`
			args = append(args, before)
		}
	case before > 0: // the oldest first: past the last one of the page so far
		where, args = where+` AND v.id > $1`, []any{before}
	}
	err := rowsEach(ctx, a.DB, `SELECT `+tgReviewCols+tgReviewFrom+` WHERE `+where+` ORDER BY `+order+` LIMIT 51`, args, func(r pgx.Rows) error {
		v, err := scanTgReview(r, true)
		if err != nil {
			return err
		}
		out.Reviews = append(out.Reviews, v)
		return nil
	})
	if len(out.Reviews) > 50 {
		out.Reviews, out.More = out.Reviews[:50], true
	}
	return out, err
}

// DecideTgReview passes an ask for a year (ok) or sends it back with why
// the store reads; an ask decided stays as it was (TG_DECIDED).
func (a *App) DecideTgReview(ctx context.Context, actor AdminActor, id int64, ok bool, answer string) (*TgItemReview, error) {
	answer = strings.TrimSpace(answer)
	if !ok && (len([]rune(answer)) < 2 || len([]rune(answer)) > 200) {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	if len([]rune(answer)) > 200 {
		return nil, ErrValidation("at most 200 characters")
	}
	var out *TgItemReview
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM tg_item_reviews WHERE id = $1 FOR UPDATE`, id).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "asked" {
			return Err(http.StatusConflict, "TG_DECIDED", "this ask was decided already")
		}
		status = "refused"
		var until *time.Time
		if ok {
			status = "ok"
			t := time.Now().Add(tgCheckedYear)
			until = &t
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_item_reviews SET status = $2, answer = $3, ok_until = $4, decided_by = $5, decided_at = now()
			WHERE id = $1`, id, status, answer, until, actor.ID); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.review", "tg_item_review", id, map[string]any{"status": status, "answer": answer}); err != nil {
			return err
		}
		out, err = scanTgReview(tx.QueryRow(ctx, `SELECT `+tgReviewCols+tgReviewFrom+` WHERE v.id = $1`, id), true)
		return err
	})
	return out, err
}

// ---- the platform's switches by channel (TG73) ----

// SetTgChannel turns a channel's ads on or off in a country.
func (a *App) SetTgChannel(ctx context.Context, actor AdminActor, country, channel string, on bool) (*TgSetup, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if !tgCountryRe.MatchString(country) || CurrencyOf(country) == "" {
		return nil, ErrValidation("unknown country")
	}
	if !slices.Contains(tgChannels, channel) {
		return nil, errTgChannel
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tg_channels (country_code, channel, enabled, updated_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (country_code, channel) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			country, channel, on, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.channel", "tg_channel", 0, map[string]any{"country": country, "channel": channel, "enabled": on})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgSetup(ctx)
}
