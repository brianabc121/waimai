package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// The hippo's tips (docs/HELPER_DESIGN.md §12): what it says when a person
// stops on a page. The tips are written in internal/help/tips and the browser
// picks one (web/src/help/idle.ts); here are the platform's limits, what each
// person heard and how it ended (ZS44–ZS46), and the few facts about them a
// tip's if and unless may ask (help.TipConditions). Visitors keep theirs in
// the browser.

// TipLimits: how long a stop is before the hippo speaks (seconds), the
// minutes between two tips and how many a day, on one side (ZS39, ZS44).
type TipLimits struct {
	On   bool    `json:"on"`
	Idle int     `json:"idle"`
	Gap  float64 `json:"gap"`
	Day  int     `json:"day"`
}

// tipDefaults: customers, the back office and head office, the workbench (Q17, Q18)
var tipDefaults = [3]TipLimits{{Idle: 20, Gap: 3, Day: 3}, {Idle: 30, Gap: 5, Day: 5}, {Idle: 45, Gap: 10, Day: 2}}

// parseTipLimits reads HELPER_TIP_LIMITS: "idle:20,30,45 gap:3,5,10 day:3,5,2",
// three numbers each (customers, back office, workbench); what is left out
// stays as it is by default.
func parseTipLimits(v string) ([3]TipLimits, error) {
	out := tipDefaults
	bad := ErrValidation(`HELPER_TIP_LIMITS is like "idle:20,30,45 gap:3,5,10 day:3,5,2": seconds of a stop, minutes between two, tips a day, for customers, the back office and the workbench`)
	for _, part := range strings.Fields(v) {
		name, nums, ok := strings.Cut(part, ":")
		ns := strings.Split(nums, ",")
		if !ok || len(ns) != 3 {
			return out, bad
		}
		for i, n := range ns {
			f, err := strconv.ParseFloat(n, 64)
			if err != nil {
				return out, bad
			}
			switch name {
			case "idle":
				if f < 3 || f > 3600 || f != float64(int(f)) {
					return out, bad
				}
				out[i].Idle = int(f)
			case "gap":
				if !(f >= 0 && f <= 24*60) { // NaN is neither (review bea0966 B57a-7)
					return out, bad
				}
				out[i].Gap = f
			case "day":
				if f < 0 || f > 50 || f != float64(int(f)) {
					return out, bad
				}
				out[i].Day = int(f)
			default:
				return out, bad
			}
		}
	}
	return out, nil
}

// tipLimitsFor: one side's; a setting that does not read keeps the defaults
// (the settings page checks it before saving).
func tipLimitsFor(v, side string) TipLimits {
	all, err := parseTipLimits(v)
	if err != nil {
		all = tipDefaults
	}
	switch side {
	case "merchant", "hq", "admin":
		return all[1]
	case "work":
		return all[2]
	}
	return all[0]
}

// HelperTipState: a person's tips, as kept on their helper_prefs row and in
// helper_tip_seen.
type HelperTipState struct {
	Tips       string                   `json:"tips"` // '' now and then, more, quiet (ZS50)
	QuietUntil *time.Time               `json:"quiet_until"`
	IgnoredRun int                      `json:"ignored_run"`
	IntroDone  bool                     `json:"intro_done"`
	TipsDay    string                   `json:"tips_day"` // the person's own day of TipsToday
	TipsToday  int                      `json:"tips_today"`
	LastTipAt  *time.Time               `json:"last_tip_at"`
	Seen       map[string]HelperTipSeen `json:"seen"`
}

// HelperTipSeen: one tip and one person (ZS45).
type HelperTipSeen struct {
	Shown   int        `json:"shown"`
	Ignored int        `json:"ignored"`
	Last    *time.Time `json:"last"`
	Outcome string     `json:"outcome"` // '', clicked, ok, ignored, never
}

func helperSeen(ctx context.Context, q Querier, kind string, id int64, into map[string]HelperTipSeen) error {
	rows, err := q.Query(ctx, `SELECT tip_id, shown, ignored, last_shown_at, outcome FROM helper_tip_seen WHERE account_kind=$1 AND account_id=$2`, kind, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tip string
		var s HelperTipSeen
		if err := rows.Scan(&tip, &s.Shown, &s.Ignored, &s.Last, &s.Outcome); err != nil {
			return err
		}
		into[tip] = s
	}
	return rows.Err()
}

// TipSeenIn: a tip was said (shown), or how it ended. Day is the person's own
// day, from their browser, that a day's count is kept by.
type TipSeenIn struct {
	Tip     string `json:"tip"`
	Outcome string `json:"outcome"` // shown, clicked, ok, ignored, never
	Day     string `json:"day"`
}

// TipQuietRun, TipQuietFor: three tips in a row that nobody heard and the
// hippo keeps quiet for a week (ZS46).
const (
	TipQuietRun = 3
	TipQuietFor = 7 * 24 * time.Hour
)

// HelperTipSeen keeps that a person heard a tip, or how it ended, and gives
// back where their tips stand. The browser keeps the same count as it goes
// (web/src/help/idle.ts), so another device of theirs knows it too.
func (a *App) HelperTipSeen(ctx context.Context, kind string, id int64, in TipSeenIn) (*HelperPrefs, error) {
	if !helperKinds[kind] {
		return nil, ErrValidation("bad account kind")
	}
	ov := a.helperOverlay(ctx)
	if !help.IsTipIn(ov, in.Tip) {
		return nil, ErrValidation("no such tip")
	}
	// said on a side they are not on: not theirs to tell of
	if side := help.TipSide(ov, in.Tip); side != "" && (side == "customer") != (kind == "customer") {
		return nil, ErrValidation("no such tip")
	}
	day, err := time.Parse("2006-01-02", in.Day)
	now := time.Now()
	if err != nil || day.Before(now.UTC().AddDate(0, 0, -2)) || day.After(now.UTC().AddDate(0, 0, 2)) {
		return nil, ErrValidation("day is the person's own day, 2006-01-02")
	}
	switch in.Outcome {
	case "shown", "clicked", "ok", "ignored", "never":
	default:
		return nil, ErrValidation("outcome is shown, clicked, ok, ignored or never")
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO helper_prefs (account_kind, account_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, kind, id); err != nil {
		return nil, err
	}
	paused := false
	if in.Outcome == "shown" {
		if _, err := tx.Exec(ctx, `UPDATE helper_prefs SET tips_today = CASE WHEN tips_day = $3::date THEN tips_today + 1 ELSE 1 END,
			tips_day = $3::date, last_tip_at = now(), updated_at = now() WHERE account_kind=$1 AND account_id=$2`, kind, id, in.Day); err != nil {
			return nil, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO helper_tip_seen (account_kind, account_id, tip_id, shown, last_shown_at) VALUES ($1, $2, $3, 1, now())
			ON CONFLICT (account_kind, account_id, tip_id) DO UPDATE SET shown = helper_tip_seen.shown + 1, last_shown_at = now()`, kind, id, in.Tip); err != nil {
			return nil, err
		}
		// what stops a tip for everybody counts a person once a day, whatever
		// they send (ZS47; review bea0966 B57a-2: one account did it alone)
		var counts bool
		if counts, err = tipCounts(ctx, tx, kind, id, in.Tip, true); err == nil && counts {
			_, err = a.countTip(ctx, tx, in.Tip, in.Outcome, false)
		}
	} else if off, err := tipNever(ctx, tx, kind, id, in.Tip); err != nil {
		return nil, err
	} else if off {
		// "这条别再说" stays: another device of theirs, that still shows it,
		// tells of it later (review bea0966 B57a-5)
	} else {
		ignored := 0
		if in.Outcome == "ignored" {
			ignored = 1
		}
		_, err = tx.Exec(ctx, `INSERT INTO helper_tip_seen (account_kind, account_id, tip_id, shown, ignored, last_shown_at, outcome) VALUES ($1, $2, $3, 1, $4, now(), $5)
			ON CONFLICT (account_kind, account_id, tip_id) DO UPDATE SET ignored = helper_tip_seen.ignored + $4, outcome = $5`, kind, id, in.Tip, ignored, in.Outcome)
		quieted := false
		if err == nil && ignored == 1 {
			// the third in a row nobody heard: a week of quiet, and the count starts again
			err = tx.QueryRow(ctx, `UPDATE helper_prefs SET ignored_run = CASE WHEN ignored_run + 1 >= $3 THEN 0 ELSE ignored_run + 1 END,
				quiet_until = CASE WHEN ignored_run + 1 >= $3 THEN now() + $4::interval ELSE quiet_until END, updated_at = now()
				WHERE account_kind=$1 AND account_id=$2 RETURNING ignored_run = 0`, kind, id, TipQuietRun, fmt.Sprintf("%d seconds", int(TipQuietFor.Seconds()))).Scan(&quieted)
		} else if err == nil {
			_, err = tx.Exec(ctx, `UPDATE helper_prefs SET ignored_run = 0, updated_at = now() WHERE account_kind=$1 AND account_id=$2`, kind, id)
		}
		// how the tip does on the platform's page, and ZS47
		counts := false
		if err == nil {
			counts, err = tipCounts(ctx, tx, kind, id, in.Tip, false)
		}
		if err == nil && counts {
			paused, err = a.countTip(ctx, tx, in.Tip, in.Outcome, quieted)
		}
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if paused {
		a.helperStale()
	}
	return a.HelperPrefsOf(ctx, kind, id)
}

// tipNever: the person said never again of a tip; the row is held.
func tipNever(ctx context.Context, tx pgx.Tx, kind string, id int64, tip string) (bool, error) {
	var outcome string
	err := tx.QueryRow(ctx, `SELECT outcome FROM helper_tip_seen WHERE account_kind=$1 AND account_id=$2 AND tip_id=$3 FOR UPDATE`, kind, id, tip).Scan(&outcome)
	if isNoRows(err) {
		return false, nil
	}
	return outcome == "never", err
}

// tipCounts says whether this telling counts for the tip (countTip): the
// first time a day it was shown to the person, and how that one ended, once.
func tipCounts(ctx context.Context, tx pgx.Tx, kind string, id int64, tip string, shown bool) (bool, error) {
	set, when := `counted_on = NULL`, `counted_on IS NOT NULL`
	if shown {
		set, when = `counted_on = current_date, counted_day = current_date`, `counted_day IS DISTINCT FROM current_date`
	}
	tag, err := tx.Exec(ctx, `UPDATE helper_tip_seen SET `+set+` WHERE account_kind = $1 AND account_id = $2 AND tip_id = $3 AND `+when, kind, id, tip)
	return err == nil && tag.RowsAffected() > 0, err
}

// CustomerTipFacts: what a customer's tips may ask of the server (has:…).
func (a *App) CustomerTipFacts(ctx context.Context, customerID int64) ([]string, error) {
	var orders bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE customer_id=$1)`, customerID).Scan(&orders); err != nil {
		return nil, err
	}
	out := []string{}
	if orders {
		out = append(out, "has:orders")
	}
	return out, nil
}

// StoreTipFacts: what the tips of a store's back office may ask of the
// server (used:…).
func (a *App) StoreTipFacts(ctx context.Context, branchID int64) ([]string, error) {
	var imported bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_imports WHERE branch_id=$1)`, branchID).Scan(&imported); err != nil {
		return nil, err
	}
	out := []string{}
	if imported {
		out = append(out, "used:menu_import")
	}
	return out, nil
}
