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
	return HelperSwitches{On: on != "false", Look: look}
}

// HelperCatalog: one side's catalog as it is served, with the version the
// browser keeps it by.
func (a *App) HelperCatalog(side string) ([]byte, string, error) {
	b, v, err := help.JSON(side)
	if errors.Is(err, help.ErrNoSide) {
		return nil, "", ErrValidation("side is one of customer, merchant, hq, work")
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
}

// helperKinds: whose choices they are.
var helperKinds = map[string]bool{"customer": true, "staff": true, "admin": true}

// HelperPrefsOf reads a person's choices: the defaults when they never chose,
// and "today off" back on once its day is over.
func (a *App) HelperPrefsOf(ctx context.Context, kind string, id int64) (*HelperPrefs, error) {
	if !helperKinds[kind] {
		return nil, ErrValidation("bad account kind")
	}
	p := HelperPrefs{State: "on"}
	var y *float32
	err := a.DB.QueryRow(ctx, `SELECT state, off_until, side, y, look FROM helper_prefs WHERE account_kind=$1 AND account_id=$2`, kind, id).
		Scan(&p.State, &p.OffUntil, &p.Side, &y, &p.Look)
	if errors.Is(err, pgx.ErrNoRows) {
		return &p, nil
	}
	if err != nil {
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
}

// SaveHelperPrefs keeps what a person changed and gives back where it stands.
func (a *App) SaveHelperPrefs(ctx context.Context, kind string, id int64, in HelperPrefsIn) (*HelperPrefs, error) {
	cur, err := a.HelperPrefsOf(ctx, kind, id)
	if err != nil {
		return nil, err
	}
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
	_, err = a.DB.Exec(ctx, `INSERT INTO helper_prefs (account_kind, account_id, state, off_until, side, y, look)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (account_kind, account_id) DO UPDATE SET state=EXCLUDED.state, off_until=EXCLUDED.off_until,
			side=EXCLUDED.side, y=EXCLUDED.y, look=EXCLUDED.look, updated_at=now()`,
		kind, id, cur.State, cur.OffUntil, cur.Side, cur.Y, cur.Look)
	if err != nil {
		return nil, err
	}
	cur.Saved = true
	return cur, nil
}
