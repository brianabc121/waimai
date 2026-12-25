package app

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/levels"
	"github.com/jackc/pgx/v5"
)

// 用户等级, what customers see (docs/USER_LEVEL_DESIGN.md §9, DJ41, brian
// 2026-12-24: "只需要写一个大概"). A customer is given their level, their
// points all together, how far the next level is and what it also asks
// for, whether the level is safe at the next review, and each level's
// threshold and perks. Never what a thing is worth, the limits, the five
// classes or the lines of the record: no route here answers them.

// MyLevelNext is the level above and what is still missing for it.
type MyLevelNext struct {
	Level int `json:"level"`
	Min   int `json:"min"`
	// Gap: points still missing; Orders, Reviews: completed orders and
	// reviews of 15 characters still missing
	Gap     int `json:"gap"`
	Orders  int `json:"orders"`
	Reviews int `json:"reviews"`
	// Confirm: the platform confirms this level before it shows
	Confirm bool `json:"confirm"`
}

// MyLevelKeep says whether the level stays at the reviews to come (DJ31).
type MyLevelKeep struct {
	ReviewAt time.Time `json:"review_at"`
	Safe     bool      `json:"safe"`
	// not safe: what is missing to keep the level, and the review that
	// takes it down a level if nothing changes
	Gap     int        `json:"gap"`
	Orders  int        `json:"orders"`
	Reviews int        `json:"reviews"`
	DownAt  *time.Time `json:"down_at"`
	// DownTo: the level that review leaves; MaxDown levels lower, or less
	DownTo int `json:"down_to"`
}

// MyLevel is a customer's own level page.
type MyLevel struct {
	// On: the levels are shown to customers; false, and nothing else is set
	On     bool   `json:"on"`
	Level  int    `json:"level"`
	Levels int    `json:"levels"`
	Color  string `json:"color"`
	// Min: what their level asks for, where the bar to the next one starts
	Min    int `json:"min"`
	Growth int `json:"growth"`
	// Orders, Reviews: their completed orders and reviews of 15 characters
	// in the window, which some levels ask for
	Orders  int `json:"orders"`
	Reviews int `json:"reviews"`
	// Next: nil at the top
	Next *MyLevelNext `json:"next"`
	// TopWait: the points reach a level the platform has yet to confirm
	TopWait bool `json:"top_wait"`
	// UpdatedAt: the day's run these numbers are of; NextRun the one to come
	UpdatedAt *time.Time `json:"updated_at"`
	NextRun   time.Time  `json:"next_run"`
	// Window: rolling (the last 12 months) or total, as the rules have it
	Window string `json:"window"`
	// Keep: nil where levels never go down
	Keep *MyLevelKeep `json:"keep"`
	// Expiring: points that are older than 12 months by the next review
	Expiring    int        `json:"expiring"`
	Frozen      bool       `json:"frozen"`
	FrozenUntil *time.Time `json:"frozen_until"`
	// Perks: Meetups only where it is more than anyone has (levelPerksShown)
	Perks levels.Perks `json:"perks"`
	// Shown: others see the badge (DJ38)
	Shown bool `json:"shown"`
	// Cheer: a level they went up to and were not yet shown the card for
	Cheer int `json:"cheer"`
	// Ways: the kinds of things that make them grow now (levels.Classes);
	// never what each is worth
	Ways []string `json:"ways"`
	// Gift: the upgrade coupon that came with the level to cheer (DJ35);
	// Month: the coupon their level gets each month in their country, nil
	// for none or while frozen (not asked for in brief). Both in Currency.
	Gift     *LevelCouponView `json:"gift"`
	Month    *LevelCouponView `json:"month"`
	Currency string           `json:"currency,omitempty"`
}

// MyLevelOf answers a customer's level page. brief leaves out what takes
// reading their record again (Expiring): the "我的" page and the card that
// cheers a new level ask for that.
func (a *App) MyLevelOf(ctx context.Context, customerID int64, brief bool) (*MyLevel, error) {
	return a.MyLevelAt(ctx, customerID, brief, time.Now())
}

// MyLevelAt is MyLevelOf at a time of the caller's (tests set the clock).
func (a *App) MyLevelAt(ctx context.Context, customerID int64, brief bool, now time.Time) (*MyLevel, error) {
	r, _, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &MyLevel{On: r.Mode == "on", Ways: []string{}}
	if !out.On {
		return out, nil
	}
	shown, err := a.levelPerksShown(ctx)
	if err != nil {
		return nil, err
	}
	row := levelRow{level: 1}
	var growth, orders, reviews, reach, cheered int
	var wait bool
	var computed *time.Time
	// a customer nothing was worked out for yet is Lv1 with nothing
	err = a.DB.QueryRow(ctx, `SELECT c.level_shown, coalesce(l.level, 1), coalesce(l.growth, 0), coalesce(l.orders, 0), coalesce(l.reviews, 0),
		coalesce(l.reach, 1), coalesce(l.hold_until, c.created_at), l.warn_at, coalesce(l.top_wait, false), l.frozen_until, l.computed_at, coalesce(l.cheered, 1)
		FROM customers c LEFT JOIN customer_levels l ON l.customer_id = c.id WHERE c.id = $1`, customerID).
		Scan(&out.Shown, &row.level, &growth, &orders, &reviews, &reach, &row.holdUntil, &row.warnAt, &wait, &row.frozenUntil, &computed, &cheered)
	if err != nil {
		return nil, err
	}
	n := len(r.Levels)
	lv := min(max(row.level, 1), n)
	out.Level, out.Levels, out.Color, out.Growth, out.Perks = lv, n, r.Levels[lv-1].Color, growth, shown(r.Levels[lv-1].Perks)
	out.Min, out.Orders, out.Reviews, out.Ways = r.Levels[lv-1].Min, orders, reviews, r.Ways()
	out.UpdatedAt, out.NextRun, out.TopWait, out.Window = computed, r.LastRun(now).AddDate(0, 0, 1), wait, r.Window
	out.FrozenUntil, out.Frozen = levelFrozen(row.frozenUntil, now)
	out.Frozen = out.Frozen || out.FrozenUntil != nil
	if lv > cheered {
		out.Cheer = lv
		// the coupon while it can still be used: the card waits for the
		// customer to come by, which may be long after (review d70f746 F23-8)
		var g LevelCouponView
		err := a.DB.QueryRow(ctx, `SELECT c.value, c.threshold, c.currency FROM level_grants g JOIN customer_coupons c ON c.id = g.coupon_id
			WHERE g.customer_id = $1 AND g.kind = 'up' AND g.level = $2 AND c.status NOT IN ('used', 'void') AND c.expires_at > $3`, customerID, lv, now).Scan(&g.Value, &g.Min, &out.Currency)
		if err == nil {
			out.Gift = &g
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	if !brief && !out.Frozen {
		cp, cur, ok, err := levelCouponLook(ctx, a.DB, r, customerID)
		if err != nil {
			return nil, err
		}
		if ok {
			if out.Month = levelCouponView(cp.Month, lv); out.Month != nil {
				out.Currency = cur
			}
		}
	}
	if lv < n {
		l := r.Levels[lv]
		out.Next = &MyLevelNext{Level: lv + 1, Min: l.Min, Gap: max(l.Min-growth, 0), Orders: max(l.Orders-orders, 0),
			Reviews: max(l.Reviews-reviews, 0), Confirm: l.Confirm}
	}
	if r.Window == "rolling" && !out.Frozen {
		k := &MyLevelKeep{ReviewAt: r.NextReview(now), Safe: reach >= lv}
		if !k.Safe {
			l := r.Levels[lv-1]
			k.Gap, k.Orders, k.Reviews = max(l.Min-growth, 0), max(l.Orders-orders, 0), max(l.Reviews-reviews, 0)
			// the reviews to come, one by one, as Review decides them
			st := levels.State{Level: lv, HoldUntil: row.holdUntil, WarnAt: row.warnAt}
			for t, i := k.ReviewAt, 0; i < 14; t, i = r.NextReview(t), i+1 {
				to, warn := r.Review(st, reach, t)
				if to < lv {
					at := t
					k.DownAt, k.DownTo = &at, to
					break
				}
				st.WarnAt = warn
			}
		}
		out.Keep = k
	}
	if brief || r.Window != "rolling" || computed == nil {
		return out, nil
	}
	facts, err := loadLevelFacts(ctx, a.DB, r, customerID, *computed)
	if err != nil {
		return nil, err
	}
	fs := levelFactsOf(facts)
	out.Expiring = max(r.Score(fs, *computed).Growth-r.Score(fs, r.NextReview(now)).Growth, 0)
	return out, nil
}

// levelPerksShown gives a level's perks as customers read them: how many
// meetups at a time only where it is more than anyone may have (the server
// takes the larger of the two, MeetupCan). A smaller number read as less than
// they had, and was marked new (review d70f746 F23-14).
func (a *App) levelPerksShown(ctx context.Context) (func(levels.Perks) levels.Perks, error) {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	return func(p levels.Perks) levels.Perks {
		if p.Meetups <= mr.MaxOpen {
			p.Meetups = 0
		}
		return p
	}, nil
}

// LevelStep is one level of the ladder as customers read it: what it asks
// for and what it gives. The thresholds are public; how points are earned
// is not (DJ41).
type LevelStep struct {
	Level   int          `json:"level"`
	Color   string       `json:"color"`
	Min     int          `json:"min"`
	Orders  int          `json:"orders"`
	Reviews int          `json:"reviews"`
	Confirm bool         `json:"confirm"`
	Perks   levels.Perks `json:"perks"`
	// Up, Month: the level's coupons in the reader's country, nil for none (DJ35)
	Up    *LevelCouponView `json:"up"`
	Month *LevelCouponView `json:"month"`
}

// LevelLadder is every level, for "全部权益" and "等级说明".
type LevelLadder struct {
	On     bool        `json:"on"`
	Window string      `json:"window"`
	Hour   int         `json:"hour"`
	Steps  []LevelStep `json:"steps"`
	// how a review goes, in the rules' numbers
	MaxDown  int  `json:"max_down"`
	HoldDays int  `json:"hold_days"`
	Notice   bool `json:"notice"`
	// Ways: the kinds of things that make a customer grow now
	Ways []string `json:"ways"`
	// Currency: the money of the level coupons of the reader's country, ""
	// where it has none; CouponDays: how long an upgrade coupon lasts
	Currency   string `json:"currency"`
	CouponDays int    `json:"coupon_days"`
}

// LevelLadderOf answers the ladder as a customer reads it, with the level
// coupons of their country; nothing of it when the levels are not shown.
func (a *App) LevelLadderOf(ctx context.Context, customerID int64) (*LevelLadder, error) {
	r, _, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &LevelLadder{On: r.Mode == "on", Steps: []LevelStep{}, Ways: []string{}}
	if !out.On {
		return out, nil
	}
	shown, err := a.levelPerksShown(ctx)
	if err != nil {
		return nil, err
	}
	out.Ways = r.Ways()
	out.Window, out.Hour, out.MaxDown, out.HoldDays, out.Notice = r.Window, r.Hour, r.MaxDown, r.HoldDays, r.Notice
	cp, cur, ok, err := levelCouponLook(ctx, a.DB, r, customerID)
	if err != nil {
		return nil, err
	}
	if ok {
		out.Currency, out.CouponDays = cur, cp.Days
	}
	for i, l := range r.Levels {
		st := LevelStep{Level: i + 1, Color: l.Color, Min: l.Min, Orders: l.Orders, Reviews: l.Reviews, Confirm: l.Confirm, Perks: shown(l.Perks)}
		if ok {
			st.Up, st.Month = levelCouponView(cp.Up, i+1), levelCouponView(cp.Month, i+1)
		}
		out.Steps = append(out.Steps, st)
	}
	return out, nil
}

// SetLevelShown is the privacy switch "别人能看到我的等级" (DJ38).
func (a *App) SetLevelShown(ctx context.Context, customerID int64, shown bool) error {
	_, err := a.DB.Exec(ctx, `UPDATE customers SET level_shown = $2 WHERE id = $1`, customerID, shown)
	return err
}

// LevelCheered notes that the customer saw the card for the level they have.
func (a *App) LevelCheered(ctx context.Context, customerID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE customer_levels SET cheered = level WHERE customer_id = $1 AND cheered < level`, customerID)
	return err
}

// ---- what customers are told (DJ36) ----

// tellLevel leaves a customer a message about their level, where levels
// are shown to customers; in the caller's transaction.
func tellLevel(ctx context.Context, tx pgx.Tx, r levels.Rules, customerID int64, key, zh, en string, args map[string]string) error {
	if r.Mode != "on" {
		return nil
	}
	return tell(ctx, tx, customerID, Message{Kind: "service", Title: zh, TitleEn: en, Link: "/me/level", Key: "level." + key, Args: args})
}

// tellLevelMoved tells what working a customer out did: up, down, or that
// a review to come takes a level (with the day it would).
func tellLevelMoved(ctx context.Context, tx pgx.Tx, r levels.Rules, id int64, done levelDone, reason string, st levels.State, reach int, now time.Time) error {
	lv := strconv.Itoa(done.To)
	// a level down with the next one to come is told of both: the message
	// is the notice the next review asks for (DJ31; review d70f746 B46-4)
	if done.To < done.From && reason != "spam" {
		if err := tellLevel(ctx, tx, r, id, "down", "你的等级调整为 Lv"+lv, "Your level is Lv"+lv+" now", map[string]string{"lv": lv}); err != nil {
			return err
		}
	}
	switch {
	case done.To > done.From:
		return tellLevel(ctx, tx, r, id, "up", "你升到 Lv"+lv+" 了", "You are Lv"+lv+" now", map[string]string{"lv": lv})
	case done.To < done.From && reason == "spam":
		// told with what the platform found (tellLevelAct)
		return nil
	case done.Warned:
		// the review that takes the level, if nothing changes
		day := ""
		for t, i := r.NextReview(now), 0; i < 14; t, i = r.NextReview(t), i+1 {
			to, warn := r.Review(st, reach, t)
			if to < st.Level {
				day = levels.Day(t)
				break
			}
			st.WarnAt = warn
		}
		if day == "" {
			return nil
		}
		return tellLevel(ctx, tx, r, id, "warn", "Lv"+lv+" 快保不住了", "Your Lv"+lv+" is at risk", map[string]string{"lv": lv, "day": day})
	}
	return nil
}

// tellLevelMinus tells a customer about content the platform took down
// that cost them points, once each: which, never how many (DJ36, DJ41).
// The lines are marked told whether or not levels are shown, so that
// nothing old is told about the day they are.
func tellLevelMinus(ctx context.Context, tx pgx.Tx, r levels.Rules, id int64, now time.Time) error {
	rows, err := tx.Query(ctx, `UPDATE growth_facts SET told_at = $2 WHERE customer_id = $1 AND kind IN ('removed', 'strike')
		AND told_at IS NULL AND at <= $2 RETURNING kind, title, voided_at IS NULL AND struck_at IS NULL`, id, now)
	if err != nil {
		return err
	}
	type line struct {
		kind, title string
		live        bool
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
		var l line
		return l, row.Scan(&l.kind, &l.title, &l.live)
	})
	if err != nil {
		return err
	}
	// content taken down mostly comes with the platform's decision against
	// its writer: one message says it, naming the content
	named := slices.ContainsFunc(lines, func(l line) bool { return l.kind == levels.KRemoved && l.live && r.Acts[l.kind].On })
	for _, l := range lines {
		if !l.live || !r.Acts[l.kind].On || (named && l.kind == levels.KStrike) {
			continue
		}
		key, zh, en := "minus", "一条内容被平台删除，成长值减少了", "Content of yours was taken down: fewer points"
		args := map[string]string{"excerpt": l.title}
		if l.kind == levels.KStrike {
			key, zh, en, args = "minus_strike", "因为违规被平台处理，成长值减少了", "The platform acted on a violation: fewer points", nil
		}
		if err := tellLevel(ctx, tx, r, id, key, zh, en, args); err != nil {
			return err
		}
	}
	return nil
}

// tellLevelAct tells a customer what the platform did to their level by
// hand: points with words for them, points taken out as gamed, a freeze
// and its end. detail is what the audit log keeps of it.
func tellLevelAct(ctx context.Context, tx pgx.Tx, r levels.Rules, id int64, action string, detail map[string]any, done levelDone, now time.Time) error {
	words, _ := detail["shown"].(string)
	switch action {
	case "level.adjust":
		if words == "" {
			return nil
		}
		return tellLevel(ctx, tx, r, id, "adjust", "平台调整了你的成长值", "The platform changed your points", map[string]string{"note": words})
	case "level.spam":
		return tellLevel(ctx, tx, r, id, "spam", "平台核实后扣除了部分成长值", "The platform took out points that did not count",
			map[string]string{"note": words, "lv": strconv.Itoa(done.To)})
	case "level.freeze":
		args := map[string]string{}
		key := "frozen_forever"
		if days, _ := detail["days"].(int); days > 0 {
			key, args["day"] = "frozen", levels.Day(now.AddDate(0, 0, days))
		}
		return tellLevel(ctx, tx, r, id, key, "你的等级暂时冻结了", "Your level is frozen for now", args)
	case "level.unfreeze":
		return tellLevel(ctx, tx, r, id, "unfrozen", "你的等级解冻了", "Your level is no longer frozen", nil)
	}
	return nil
}
