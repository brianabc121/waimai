package app

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// The helper (docs/HELPER_DESIGN.md): the floating "问一问" button that
// finds pages and buttons. Its catalog is internal/help; here are the
// platform's switches and each person's own: on or off, where the button
// sits and what it looks like (§9, ZS7–ZS9). Whether an entry is open to the
// person is worked out in the browser, by the same rules as the side menu
// (web/src/help/reach.ts), so the catalog is one file for everybody.

// HelperSwitches: the platform's switches (§16.4). A side switched off shows
// no button there at all, whatever a person chose.
type HelperSwitches struct {
	On   bool   `json:"on"`
	Look string `json:"look"` // pet, plain: what a person who did not choose sees
	// Tips: the hippo's tips when a person stops (§12, HELPER_TIPS_ON), and
	// how often on this side (ZS39, ZS44, HELPER_TIP_LIMITS)
	Tips TipLimits `json:"tips"`
	// Teach: "刚才问的是这个吗？" (docs/HELPER_GROW_DESIGN.md ZS53, HELPER_ASK_TEACH)
	Teach bool `json:"teach"`
}

// HelperSwitchesFor: the switches of one side of the catalog (customer,
// merchant, hq, work).
func (a *App) HelperSwitchesFor(side string) HelperSwitches {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &a.base
	}
	on := cfg.HelperCustomerOn
	switch side {
	case "merchant", "hq":
		on = cfg.HelperMerchantOn
	case "work":
		on = cfg.HelperWorkOn
	case "admin":
		on = cfg.HelperAdminOn
	}
	look := cfg.HelperLook
	if look != "plain" {
		look = "pet"
	}
	// on unless switched off (Q1: everyone has it, and may close it)
	lim := tipLimitsFor(cfg.HelperTipLimits, side)
	// the platform's back office has no tips written for it: the hippo there
	// only answers (docs/HELPER_DESIGN.md 18.1, the fourth batch)
	lim.On = cfg.HelperTipsOn != "false" && side != "admin"
	return HelperSwitches{On: on != "false", Look: look, Tips: lim, Teach: cfg.HelperAskTeach != "false"}
}

// HelperCatalog: one side's catalog as it is served, with what the platform
// added (helper_admin.go), and the version the browser keeps it by.
func (a *App) HelperCatalog(ctx context.Context, side, lang string) ([]byte, string, error) {
	b, v, err := help.JSONFor(a.helperOverlay(ctx), side, lang)
	if errors.Is(err, help.ErrNoSide) {
		return nil, "", ErrValidation("side is one of customer, merchant, hq, work, admin")
	}
	return b, v, err
}

// HelperPrefs: a person's own choices (ZS7–ZS9).
type HelperPrefs struct {
	State    string     `json:"state"` // on, today_off, off: as it stands now
	OffUntil *time.Time `json:"off_until,omitempty"`
	Side     string     `json:"side"` // '', left, right
	Y        *float64   `json:"y"`    // from the bottom, a share of the screen's height
	Look     string     `json:"look"` // '', pet, plain
	Saved    bool       `json:"saved"`
	HelperTipState
	// Facts: what the person's tips may ask of the server (has:orders), on
	// a customer's
	Facts []string `json:"facts"`
}

// helperKinds: whose choices they are.
var helperKinds = map[string]bool{"customer": true, "staff": true, "admin": true}

// HelperPrefsOf reads a person's choices: the defaults when they never chose,
// and "today off" back on once its day is over.
func (a *App) HelperPrefsOf(ctx context.Context, kind string, id int64) (*HelperPrefs, error) {
	return helperPrefsOf(ctx, a.DB, kind, id)
}

func helperPrefsOf(ctx context.Context, q Querier, kind string, id int64) (*HelperPrefs, error) {
	if !helperKinds[kind] {
		return nil, ErrValidation("bad account kind")
	}
	p := HelperPrefs{State: "on", HelperTipState: HelperTipState{Seen: map[string]HelperTipSeen{}}}
	var y *float32
	var day *time.Time
	err := q.QueryRow(ctx, `SELECT state, off_until, side, y, look, tips, quiet_until, ignored_run, intro_done, tips_day, tips_today, last_tip_at
		FROM helper_prefs WHERE account_kind=$1 AND account_id=$2`, kind, id).
		Scan(&p.State, &p.OffUntil, &p.Side, &y, &p.Look, &p.Tips, &p.QuietUntil, &p.IgnoredRun, &p.IntroDone, &day, &p.TipsToday, &p.LastTipAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &p, nil
	}
	if err != nil {
		return nil, err
	}
	if day != nil {
		p.TipsDay = day.Format("2006-01-02")
	}
	if p.QuietUntil != nil && !p.QuietUntil.After(time.Now()) {
		p.QuietUntil = nil
	}
	if err := helperSeen(ctx, q, kind, id, p.Seen); err != nil {
		return nil, err
	}
	p.Saved = true
	if y != nil {
		v := math.Round(float64(*y)*1000) / 1000
		p.Y = &v
	}
	if p.State == "today_off" && (p.OffUntil == nil || !p.OffUntil.After(time.Now())) {
		p.State, p.OffUntil = "on", nil
	}
	if p.State != "today_off" {
		p.OffUntil = nil
	}
	return &p, nil
}

// HelperPrefsIn: what a person changes; what is not sent stays.
type HelperPrefsIn struct {
	State *string `json:"state"`
	// OffUntil: the end of the person's day, worked out by their browser in
	// their own time zone; at most 36 hours away.
	OffUntil *time.Time `json:"off_until"`
	Side     *string    `json:"side"`
	Y        *float64   `json:"y"`
	ClearY   bool       `json:"clear_y"`
	Look     *string    `json:"look"`
	// the tips (ZS49, ZS50): how many, the hello said; ClearQuiet ends the
	// week of quiet that three tips nobody heard began (ZS46: 想听提示点这里)
	Tips       *string `json:"tips"`
	IntroDone  *bool   `json:"intro_done"`
	ClearQuiet bool    `json:"clear_quiet"`
}

// SaveHelperPrefs keeps what a person changed and gives back where it stands.
// Read and written on the person's row, held: a tip told of at the same
// moment is not put back to what it was (review bea0966 B57a-3).
func (a *App) SaveHelperPrefs(ctx context.Context, kind string, id int64, in HelperPrefsIn) (*HelperPrefs, error) {
	if !helperKinds[kind] {
		return nil, ErrValidation("bad account kind")
	}
	var out *HelperPrefs
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the row there to hold, so that the first save waits like the rest
		if _, err := tx.Exec(ctx, `INSERT INTO helper_prefs (account_kind, account_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, kind, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM helper_prefs WHERE account_kind=$1 AND account_id=$2 FOR UPDATE`, kind, id); err != nil {
			return err
		}
		cur, err := helperPrefsOf(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		if out, err = cur.change(in); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE helper_prefs SET state=$3, off_until=$4, side=$5, y=$6, look=$7, tips=$8, intro_done=$9, quiet_until=$10,
				ignored_run=$11, updated_at=now() WHERE account_kind=$1 AND account_id=$2`,
			kind, id, out.State, out.OffUntil, out.Side, out.Y, out.Look, out.Tips, out.IntroDone, out.QuietUntil, out.IgnoredRun)
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Saved = true
	return out, nil
}

// change is the prefs with what was sent put in.
func (cur *HelperPrefs) change(in HelperPrefsIn) (*HelperPrefs, error) {
	if in.State != nil {
		switch *in.State {
		case "on", "off":
			cur.State, cur.OffUntil = *in.State, nil
		case "today_off":
			now := time.Now()
			if in.OffUntil == nil || !in.OffUntil.After(now) || in.OffUntil.After(now.Add(36*time.Hour)) {
				return nil, ErrValidation("today_off needs off_until: later today, at most 36 hours away")
			}
			t := in.OffUntil.UTC()
			cur.State, cur.OffUntil = "today_off", &t
		default:
			return nil, ErrValidation("state is on, today_off or off")
		}
	}
	if in.Side != nil {
		if *in.Side != "" && *in.Side != "left" && *in.Side != "right" {
			return nil, ErrValidation("side is left, right or empty")
		}
		cur.Side = *in.Side
	}
	if in.ClearY {
		cur.Y = nil
	} else if in.Y != nil {
		if math.IsNaN(*in.Y) || *in.Y < 0 || *in.Y > 1 {
			return nil, ErrValidation("y is a share of the screen's height, from 0 to 1")
		}
		v := math.Round(*in.Y*1000) / 1000
		cur.Y = &v
	}
	if in.Look != nil {
		if *in.Look != "" && *in.Look != "pet" && *in.Look != "plain" {
			return nil, ErrValidation("look is pet, plain or empty")
		}
		cur.Look = *in.Look
	}
	if in.Tips != nil {
		switch *in.Tips {
		case "", "some":
			cur.Tips = ""
		case "more", "quiet":
			cur.Tips = *in.Tips
		default:
			return nil, ErrValidation("tips is some, more or quiet")
		}
	}
	if in.IntroDone != nil {
		cur.IntroDone = *in.IntroDone
	}
	if in.ClearQuiet {
		cur.QuietUntil, cur.IgnoredRun = nil, 0
	}
	return cur, nil
}
