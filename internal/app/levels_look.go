package app

import (
	"context"

	"github.com/brianabc121/waimai/internal/levels"
)

// What others see of a customer's level, and what a level gives where it
// takes effect (docs/USER_LEVEL_DESIGN.md §8.1, §9.4, §9.5, §10; DJ37,
// DJ38). Others see the number and nothing else of it: never the growth,
// the scores or what was spent. The database's customer_lv decides it in
// one place for every query that names a customer (0: nothing to show —
// the platform's switch is not "打开", or the customer keeps theirs to
// themselves); customer_level is the real one, for the platform's own pages.

// customerLv is a customer's level as others see it.
func customerLv(ctx context.Context, q Querier, customerID int64) (int, error) {
	var lv int
	err := q.QueryRow(ctx, `SELECT customer_lv($1)`, customerID).Scan(&lv)
	return lv, err
}

// levelPerks are the perks of the customer's level now, and the level: none
// and 0 while the levels are not on. It is the real level: one who hides
// theirs from others keeps what it gives (§9.5).
func levelPerks(ctx context.Context, q Querier, customerID int64) (levels.Perks, int, error) {
	r, _, err := levelRules(ctx, q)
	if err != nil || r.Mode != "on" {
		return levels.Perks{}, 0, err
	}
	lv := 1
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT level FROM customer_levels WHERE customer_id = $1), 1)`, customerID).Scan(&lv); err != nil {
		return levels.Perks{}, 0, err
	}
	lv = min(max(lv, 1), len(r.Levels))
	return r.Levels[lv-1].Perks, lv, nil
}

// supportFirstLevels are the levels whose customers the platform's support
// answers first (§8.1 "平台客服优先"): none while the levels are not on.
func supportFirstLevels(ctx context.Context, q Querier) ([]int32, error) {
	r, _, err := levelRules(ctx, q)
	out := []int32{}
	if err != nil || r.Mode != "on" {
		return out, err
	}
	for i, l := range r.Levels {
		if l.Perks.Support {
			out = append(out, int32(i+1))
		}
	}
	return out, nil
}

// LevelLook is how a level looks beside a name, for every page that shows
// one: each level's colour, and which levels put a ring around the picture
// (头像框). Anyone may read it; it says nothing of anybody.
type LevelLook struct {
	On     bool     `json:"on"`
	Colors []string `json:"colors"`
	Frames []int    `json:"frames"`
}

// LevelLookOf answers the look. Nothing while the levels are not on.
func (a *App) LevelLookOf(ctx context.Context) (*LevelLook, error) {
	r, _, err := levelRules(ctx, a.DB)
	out := &LevelLook{On: r.Mode == "on", Colors: []string{}, Frames: []int{}}
	if err != nil || !out.On {
		return out, err
	}
	for i, l := range r.Levels {
		out.Colors = append(out.Colors, l.Color)
		if l.Perks.Frame {
			out.Frames = append(out.Frames, i+1)
		}
	}
	return out, nil
}
