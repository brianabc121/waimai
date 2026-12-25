package app

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/levels"
)

// Level coupons (docs/USER_LEVEL_DESIGN.md §8.2, DJ35): a coupon the first
// time a customer goes up to a level, and one each month for those at a
// level. They are platform coupons like any other (docs/COUPON_DESIGN.md):
// the platform pays, they work at the stores of one country, and using
// one, stacking it, refunds and the month's statement are the platform
// coupon's own rules: not a line of the pricing changes. What is new is
// who gets one and when, and that one may ask for a minimum spend, which
// the checkout already judged for every kind of coupon.

const (
	couponLevelUp    = "level_up"
	couponLevelMonth = "level_month"
)

// levelCouponSources are the sources of the two batches a country has.
var levelCouponSources = []string{couponLevelUp, couponLevelMonth}

// levelCouponSQL picks the batches (or coupons) that are level coupons.
const levelCouponSQL = `source IN ('level_up', 'level_month')`

// errLevelBatch: a level coupon's batch is set in the levels' page, not
// with the platform's other coupons.
var errLevelBatch = ErrInvalidState("level coupons are set in 用户等级, not here")

// levelCouponCodes are the countries the rules give coupons in, in a fixed
// order: a number of a calling code two of them share (+1) gets the
// first's.
func levelCouponCodes(r levels.Rules) []string {
	out := []string{}
	for cc, c := range r.Coupons {
		if c.On {
			out = append(out, cc)
		}
	}
	sort.Strings(out)
	return out
}

// levelCouponsOf are the level coupons of a customer's country, which is
// their phone number's, as the new customer's coupon (§8.2). None where
// levels are not shown to customers, or the country has none.
func levelCouponsOf(ctx context.Context, q Querier, r levels.Rules, customerID int64) (string, levels.Coupons, bool, error) {
	if r.Mode != "on" || len(r.Coupons) == 0 {
		return "", levels.Coupons{}, false, nil
	}
	var phone string
	var open bool
	if err := q.QueryRow(ctx, `SELECT phone, closed_at IS NULL FROM customers WHERE id = $1`, customerID).Scan(&phone, &open); err != nil {
		if isNoRows(err) {
			return "", levels.Coupons{}, false, nil
		}
		return "", levels.Coupons{}, false, err
	}
	for _, cc := range levelCouponCodes(r) {
		if open && phoneIn(phone, cc) {
			return cc, r.Coupons[cc], true, nil
		}
	}
	return "", levels.Coupons{}, false, nil
}

// syncLevelBatches keeps a batch for each country's upgrade coupons and
// one for its monthly ones, as the rules saved name them: running where
// the country's coupons are on, paused where they are not or the country
// is no longer named. The money of a country is the money of its stores,
// as a platform batch's.
func syncLevelBatches(ctx context.Context, tx pgx.Tx, r levels.Rules) error {
	codes := []string{}
	for cc := range r.Coupons {
		codes = append(codes, cc)
	}
	sort.Strings(codes)
	for _, cc := range codes {
		c := r.Coupons[cc]
		var currency, country string
		err := tx.QueryRow(ctx, `SELECT currency, max(country) FROM branches WHERE deleted_at IS NULL AND country_code = $1
			GROUP BY currency ORDER BY count(*) DESC, currency LIMIT 1`, cc).Scan(&currency, &country)
		if isNoRows(err) {
			if c.On {
				return ErrValidation("there is no store in " + cc + " yet: its level coupons cannot be switched on")
			}
			continue
		} else if err != nil {
			return err
		}
		status := "paused"
		if c.On {
			status = "active"
		}
		for _, src := range levelCouponSources {
			name, nameEn, days := "等级升级券", "Level upgrade coupons", c.Days
			if src == couponLevelMonth {
				name, nameEn, days = "等级每月券", "Monthly level coupons", 31
			}
			if _, err := tx.Exec(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, name_en, currency, value, valid_days,
					scope, scope_branch_ids, country_code, country, province, status)
				VALUES ('platform', 'platform_free', $1, $2, $3, $4, 0, $5, 'all', '{}', $6, $7, '', $8)
				ON CONFLICT (country_code, source) WHERE source IN ('level_up', 'level_month')
				DO UPDATE SET currency = $4, valid_days = $5, country = $7, status = $8, updated_at = now()`,
				src, name, nameEn, currency, days, cc, country, status); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE coupon_batches SET status = 'paused', updated_at = now()
		WHERE `+levelCouponSQL+` AND status = 'active' AND NOT (country_code = ANY($1))`, levelCouponCodes(r))
	return err
}

// levelGift is a level coupon given.
type levelGift struct {
	CouponID   int64
	Level      int
	Value, Min int64
	Currency   string
	ExpiresAt  time.Time
}

// giveLevelCoupon gives a customer one level coupon of their country: the
// upgrade coupon of a level (month ""), once in their life, or the coupon
// of a month (month its first day) for the level they are at, once that
// month. nil: nothing to give, or given before. In the caller's
// transaction, the customer's level row locked.
func giveLevelCoupon(ctx context.Context, tx pgx.Tx, cc string, c levels.Coupons, customerID int64, level int, month string, now time.Time) (*levelGift, error) {
	src, list, kind := couponLevelUp, c.Up, "up"
	if month != "" {
		src, list, kind = couponLevelMonth, c.Month, "month"
	}
	if !c.On || level < 2 || level > len(list) || list[level-1].Value <= 0 {
		return nil, nil
	}
	x := list[level-1]
	var had bool
	var err error
	if month == "" {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM level_grants WHERE customer_id = $1 AND kind = 'up' AND level = $2)`,
			customerID, level).Scan(&had)
	} else {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM level_grants WHERE customer_id = $1 AND kind = 'month' AND month = $2::date)`,
			customerID, month).Scan(&had)
	}
	if err != nil || had {
		return nil, err
	}
	// the batch counts what was given; one that is paused or missing gives nothing
	var batchID int64
	var currency, country string
	err = tx.QueryRow(ctx, `UPDATE coupon_batches SET issued_count = issued_count + 1
		WHERE country_code = $1 AND source = $2 AND status = 'active' RETURNING id, currency, country`, cc, src).Scan(&batchID, &currency, &country)
	if isNoRows(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	lv := strconv.Itoa(level)
	g := &levelGift{Level: level, Value: x.Value, Min: x.Min, Currency: currency}
	name, nameEn := "Lv"+lv+" 升级券", "Lv"+lv+" upgrade coupon"
	if month == "" {
		g.ExpiresAt = now.Add(time.Duration(c.Days) * 24 * time.Hour)
	} else {
		// to the end of the month, on the clock the levels are worked out by
		l := now.In(levels.Manila)
		g.ExpiresAt = time.Date(l.Year(), l.Month()+1, 1, 0, 0, 0, 0, levels.Manila)
		name, nameEn = "Lv"+lv+" 每月券", "Lv"+lv+" monthly coupon"
	}
	if err := tx.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, currency, name, name_en, value, threshold,
			scope, scope_branch_ids, source, expires_at, country_code, country, province)
		VALUES ($1, $2, 'platform', 'platform_free', $3, $4, $5, $6, $7, 'all', '{}', $8, $9, $10, $11, '') RETURNING id`,
		batchID, customerID, currency, name, nameEn, x.Value, x.Min, src, g.ExpiresAt, cc, country).Scan(&g.CouponID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO level_grants (customer_id, kind, level, month, coupon_id) VALUES ($1, $2, $3, NULLIF($4, '')::date, $5)`,
		customerID, kind, level, month, g.CouponID); err != nil {
		return nil, err
	}
	// told as the platform's other coupons are: what it takes off, where it
	// works and until when
	zhWhere, enWhere := platformWhere(country, "", "all", 0)
	zh, en := couponWords(CouponPlatformFree, x.Value, x.Min, currency)
	day := levels.Day(g.ExpiresAt.Add(-time.Second))
	key, zhT, enT := "level.coupon_up", "Lv"+lv+" 升级券到了："+zh, "Your Lv"+lv+" upgrade coupon: "+en
	if month != "" {
		key, zhT, enT = "level.coupon_month", "Lv"+lv+" 这个月的等级券到了："+zh, "Your Lv"+lv+" coupon of the month: "+en
	}
	return g, tell(ctx, tx, customerID, Message{Kind: "wallet", Title: zhT, TitleEn: enT,
		Body: zhWhere + "，" + day + " 前有效，下单时自动使用", BodyEn: enWhere + "; valid until " + day + ", it applies by itself at checkout",
		Link: "/me/coupons", Key: key, Args: map[string]string{"lv": lv, "kind": CouponPlatformFree, "value": strconv.FormatInt(x.Value, 10),
			"threshold": strconv.FormatInt(x.Min, 10), "currency": currency, "day": day}})
}

// giveLevelUps gives the upgrade coupon of every level a customer just went
// up through (from+1 … to) that has one and that they never had (DJ35):
// "同一级一辈子只给一次". It says how many were given.
func giveLevelUps(ctx context.Context, tx pgx.Tx, r levels.Rules, customerID int64, from, to int, now time.Time) (int, error) {
	cc, c, ok, err := levelCouponsOf(ctx, tx, r, customerID)
	if err != nil || !ok {
		return 0, err
	}
	n := 0
	for lv := max(from, 1) + 1; lv <= to; lv++ {
		g, err := giveLevelCoupon(ctx, tx, cc, c, customerID, lv, "", now)
		if err != nil {
			return n, err
		}
		if g != nil {
			n++
		}
	}
	return n, nil
}

// levelMonth is the first day of the month a run falls in, on the levels'
// clock.
func levelMonth(run time.Time) string {
	l := run.In(levels.Manila)
	return time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, levels.Manila).Format("2006-01-02")
}

// monthLevelCoupons gives the month's coupons (DJ35): once a month, after
// the first day's run of the month (the 1st, after its review; a later day
// when nothing ran on the 1st), every customer whose level has one in
// their country gets it, valid to the end of the month. Not those whose
// level is frozen or marked 可疑, nor a closed account. Whether there is
// anything to give is decided by the rules of that run: coupons switched on
// later in the month begin with the next. A turn that could not finish
// goes on at the next.
func (a *App) monthLevelCoupons(ctx context.Context, r levels.Rules, run, stop time.Time) (given, left int, err error) {
	month := levelMonth(run)
	var runID int64
	var finished *time.Time
	// read first: most turns of most days find the month's coupons given
	err = a.DB.QueryRow(ctx, `SELECT id, finished_at FROM level_runs WHERE kind = 'coupons' AND day = $1`, month).Scan(&runID, &finished)
	if isNoRows(err) {
		err = a.DB.QueryRow(ctx, `INSERT INTO level_runs (kind, day) VALUES ('coupons', $1)
			ON CONFLICT (kind, day) WHERE kind <> 'manual' DO UPDATE SET day = excluded.day RETURNING id, finished_at`, month).Scan(&runID, &finished)
	}
	if err != nil {
		return 0, 0, err
	}
	if finished != nil {
		return 0, 0, nil
	}
	type due struct {
		cc    string
		level int
	}
	var todo []due
	if r.Mode == "on" {
		// a calling code two countries share is the first's, as levelCouponsOf
		// has it: the second gives nobody a coupon the first has none for
		taken := map[string]bool{}
		for _, cc := range levelCouponCodes(r) {
			d := dialCodes[cc]
			if d == "" || taken[d] {
				continue
			}
			taken[d] = true
			for i, x := range r.Coupons[cc].Month {
				if i > 0 && i < len(r.Levels) && x.Value > 0 {
					todo = append(todo, due{cc, i + 1})
				}
			}
		}
	}
	n := len(r.Levels)
	var firstErr error
	for _, d := range todo {
		for firstErr == nil && ctx.Err() == nil && time.Now().Before(stop) {
			var got int
			err := a.inTx(ctx, func(tx pgx.Tx) error {
				got = 0
				rows, err := tx.Query(ctx, `SELECT l.customer_id FROM customer_levels l JOIN customers c ON c.id = l.customer_id
					WHERE least(l.level, $1) = $2 AND c.phone LIKE $3 AND c.closed_at IS NULL AND l.suspect_at IS NULL
						AND (l.frozen_until IS NULL OR l.frozen_until <= $4)
						AND NOT EXISTS (SELECT 1 FROM level_grants g WHERE g.customer_id = l.customer_id AND g.kind = 'month' AND g.month = $5::date)
					ORDER BY l.customer_id LIMIT 50 FOR UPDATE OF l SKIP LOCKED`, n, d.level, "+"+dialCodes[d.cc]+"%", run, month)
				if err != nil {
					return err
				}
				ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
				if err != nil {
					return err
				}
				for _, id := range ids {
					g, err := giveLevelCoupon(ctx, tx, d.cc, r.Coupons[d.cc], id, d.level, month, run)
					if err != nil {
						return fmt.Errorf("customer %d: %w", id, err)
					}
					if g == nil {
						// the batch is paused or gone: nobody of this country gets one
						got = 0
						return nil
					}
					got++
				}
				return nil
			})
			if err != nil {
				firstErr = err
				break
			}
			given += got
			if got == 0 {
				break
			}
		}
	}
	// those still to get one, counted the way they are picked
	if firstErr == nil {
		for _, d := range todo {
			var c int
			if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_levels l JOIN customers c ON c.id = l.customer_id
				JOIN coupon_batches b ON b.country_code = $6 AND b.source = 'level_month' AND b.status = 'active'
				WHERE least(l.level, $1) = $2 AND c.phone LIKE $3 AND c.closed_at IS NULL AND l.suspect_at IS NULL
					AND (l.frozen_until IS NULL OR l.frozen_until <= $4)
					AND NOT EXISTS (SELECT 1 FROM level_grants g WHERE g.customer_id = l.customer_id AND g.kind = 'month' AND g.month = $5::date)`,
				n, d.level, "+"+dialCodes[d.cc]+"%", run, month, d.cc).Scan(&c); err != nil {
				firstErr = err
				break
			}
			left += c
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE level_runs SET coupons = coupons + $2, finished_at = CASE WHEN $3 THEN now() ELSE NULL END
		WHERE id = $1 AND finished_at IS NULL`, runID, given, firstErr == nil && left == 0); err != nil && firstErr == nil {
		firstErr = err
	}
	return given, left, firstErr
}

// voidLevelCoupons takes back the level coupons a customer has not used:
// what freezing their level does (DJ33). Those used stay as they are.
func voidLevelCoupons(ctx context.Context, tx pgx.Tx, customerID int64) (int, error) {
	tag, err := tx.Exec(ctx, `UPDATE customer_coupons SET status = 'void'
		WHERE customer_id = $1 AND `+levelCouponSQL+` AND status = 'unused'`, customerID)
	return int(tag.RowsAffected()), err
}

// LevelCouponView is a level coupon as customers read it.
type LevelCouponView struct {
	Value int64 `json:"value"`
	Min   int64 `json:"min"`
}

// levelCouponLook is what a customer is shown of their country's level
// coupons: the amounts by level and the money they are given in, which is
// their batch's. Nothing where the country gives none now.
func levelCouponLook(ctx context.Context, q Querier, r levels.Rules, customerID int64) (levels.Coupons, string, bool, error) {
	cc, cp, ok, err := levelCouponsOf(ctx, q, r, customerID)
	if err != nil || !ok {
		return cp, "", false, err
	}
	var currency string
	err = q.QueryRow(ctx, `SELECT currency FROM coupon_batches WHERE country_code = $1 AND source = 'level_up' AND status = 'active'`, cc).Scan(&currency)
	if isNoRows(err) {
		return cp, "", false, nil
	}
	return cp, currency, err == nil, err
}

func levelCouponView(list []levels.Coupon, level int) *LevelCouponView {
	if level < 1 || level > len(list) || list[level-1].Value <= 0 {
		return nil
	}
	return &LevelCouponView{Value: list[level-1].Value, Min: list[level-1].Min}
}

// LevelGrantRow is a level coupon a customer was given, for the platform.
type LevelGrantRow struct {
	Kind     string    `json:"kind"` // up, month
	Level    int       `json:"level"`
	Month    *string   `json:"month"`
	Value    int64     `json:"value"`
	Min      int64     `json:"min"`
	Currency string    `json:"currency"`
	Status   string    `json:"status"` // available, used, expired, void
	At       time.Time `json:"at"`
	Expires  time.Time `json:"expires_at"`
	OrderID  *int64    `json:"order_id"`
}

func levelGrants(ctx context.Context, q Querier, customerID int64) ([]LevelGrantRow, error) {
	rows, err := q.Query(ctx, `SELECT g.kind, g.level, to_char(g.month, 'YYYY-MM'), c.value, c.threshold, c.currency,
			CASE WHEN c.status = 'used' THEN 'used' WHEN c.status = 'void' THEN 'void' WHEN c.expires_at <= now() THEN 'expired' ELSE 'available' END,
			g.created_at, c.expires_at, c.order_id
		FROM level_grants g JOIN customer_coupons c ON c.id = g.coupon_id WHERE g.customer_id = $1 ORDER BY g.id DESC LIMIT 100`, customerID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LevelGrantRow, error) {
		var g LevelGrantRow
		return g, row.Scan(&g.Kind, &g.Level, &g.Month, &g.Value, &g.Min, &g.Currency, &g.Status, &g.At, &g.Expires, &g.OrderID)
	})
	if out == nil {
		out = []LevelGrantRow{}
	}
	return out, err
}

// LevelCouponCost is what a country's level coupons would cost by the
// rules tried (§11.3): how many each month and at the next run, and what
// they take off at most, were every one used.
type LevelCouponCost struct {
	CountryCode string `json:"country_code"`
	Currency    string `json:"currency"`
	On          bool   `json:"on"`
	// each month: coupons and their amounts, all together and by level (Lv1 first)
	Month      int     `json:"month"`
	MonthMax   int64   `json:"month_max"`
	MonthBy    []int   `json:"month_by"`
	MonthMaxBy []int64 `json:"month_max_by"`
	// at the next run: the upgrade coupons of those who go up
	Up    int   `json:"up"`
	UpMax int64 `json:"up_max"`
	// UsedPct: of this country's level coupons that are over (used or run
	// out), how many in a hundred were used; nil before there are enough
	UsedPct *int `json:"used_pct"`
}

// levelCouponCosts starts a country's line for each the rules tried name.
func levelCouponCosts(ctx context.Context, q Querier, in levels.Rules) (map[string]*LevelCouponCost, error) {
	out := map[string]*LevelCouponCost{}
	for cc, c := range in.Coupons {
		x := &LevelCouponCost{CountryCode: cc, On: c.On, MonthBy: make([]int, len(in.Levels)), MonthMaxBy: make([]int64, len(in.Levels))}
		err := q.QueryRow(ctx, `SELECT currency FROM branches WHERE deleted_at IS NULL AND country_code = $1
			GROUP BY currency ORDER BY count(*) DESC, currency LIMIT 1`, cc).Scan(&x.Currency)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		var used, over int
		if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'used'), count(*) FROM customer_coupons
			WHERE `+levelCouponSQL+` AND country_code = $1 AND (status = 'used' OR (status = 'unused' AND expires_at <= now()))`, cc).Scan(&used, &over); err != nil {
			return nil, err
		}
		if over >= 20 {
			pct := (used*100 + over/2) / over
			x.UsedPct = &pct
		}
		out[cc] = x
	}
	return out, nil
}

// levelCostCodes are the countries the rules tried name: first those that
// give coupons, as customers get them (levelCouponCodes: of two that share
// a calling code, only one that is on gives any), then the others.
func levelCostCodes(r levels.Rules) []string {
	out := levelCouponCodes(r)
	off := []string{}
	for cc, c := range r.Coupons {
		if !c.On {
			off = append(off, cc)
		}
	}
	sort.Strings(off)
	return append(out, off...)
}

// levelCostCountry is the country of the rules tried whose coupons a phone
// number gets, "" for none.
func levelCostCountry(codes []string, phone string) string {
	for _, cc := range codes {
		if phoneIn(phone, cc) {
			return cc
		}
	}
	return ""
}

// sortedCosts lists the countries' lines by their code.
func sortedCosts(m map[string]*LevelCouponCost) []LevelCouponCost {
	out := []LevelCouponCost{}
	for _, x := range m {
		out = append(out, *x)
	}
	slices.SortFunc(out, func(a, b LevelCouponCost) int {
		if a.CountryCode < b.CountryCode {
			return -1
		}
		if a.CountryCode > b.CountryCode {
			return 1
		}
		return 0
	})
	return out
}
