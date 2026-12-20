package app

// The template market's last parts (docs/STORE_THEME_DESIGN.md §7.1, §8.6,
// mockup 03; third batch, §17.14): which templates are new (listed in the
// last 30 days), what the platform's checks measured of each, and the
// owners who ask to try new templates before they are listed.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// ThemeNewDays: a template listed this many days ago or less is "新".
const ThemeNewDays = 30

// ThemeTested is what the platform's checks measured of a template on a
// phone (the report of the version passed last): the quality scores and
// the first screen.
type ThemeTested struct {
	Perf int     `json:"perf"`
	A11y int     `json:"a11y"`
	BP   int     `json:"bp"`
	LCP  int     `json:"lcp"`
	CLS  float64 `json:"cls"`
}

type themeMarketFact struct {
	listedAt *time.Time
	tested   *ThemeTested
}

// themeMarketFacts reads, for each template the platform has recorded, when
// it was listed and the phone's scores of its last passed version's report.
func themeMarketFacts(ctx context.Context, q Querier) (map[string]themeMarketFact, error) {
	rows, err := q.Query(ctx, `SELECT t.key, t.listed_at, v.report->'quality'->'mobile'
		FROM themes t LEFT JOIN LATERAL (SELECT report FROM theme_versions v WHERE v.theme = t.key AND v.review = 'passed' AND v.report IS NOT NULL
			ORDER BY v.reviewed_at DESC NULLS LAST, v.id DESC LIMIT 1) v ON true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]themeMarketFact{}
	for rows.Next() {
		var key string
		var f themeMarketFact
		var mobile []byte
		if err := rows.Scan(&key, &f.listedAt, &mobile); err != nil {
			return nil, err
		}
		if len(mobile) > 0 && string(mobile) != "null" {
			var t ThemeTested
			if json.Unmarshal(mobile, &t) == nil && t.Perf > 0 {
				f.tested = &t
			}
		}
		out[key] = f
	}
	return out, rows.Err()
}

// ThemeVolunteering is the owner's 抢先用新模板: asked or not, and the
// templates waiting for the platform's review now (the next ones).
type ThemeVolunteering struct {
	On     bool     `json:"on"`
	Coming []string `json:"coming"`
}

// ThemeVolunteer reads a store's 抢先用新模板.
func (a *App) ThemeVolunteer(ctx context.Context, branchID int64) (*ThemeVolunteering, error) {
	out := &ThemeVolunteering{Coming: []string{}}
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM theme_volunteers WHERE branch_id = $1)`, branchID).Scan(&out.On); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT key FROM themes WHERE state = 'new' ORDER BY created_at, key`)
	if err != nil {
		return nil, err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if _, ok := builtTheme(k); ok {
			out.Coming = append(out.Coming, k)
		}
	}
	return out, nil
}

// SetThemeVolunteer turns a store's 抢先用新模板 on or off.
func (a *App) SetThemeVolunteer(ctx context.Context, branchID, userID int64, on bool) error {
	var err error
	if on {
		_, err = a.DB.Exec(ctx, `INSERT INTO theme_volunteers (branch_id, by_user) VALUES ($1, $2) ON CONFLICT (branch_id) DO NOTHING`, branchID, nullID(userID))
	} else {
		_, err = a.DB.Exec(ctx, `DELETE FROM theme_volunteers WHERE branch_id = $1`, branchID)
	}
	return err
}
