package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// How often one reader may read the plaza's pages
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP15, Q3; brian, 2026-12-31): who is
// over is only written down for the first seven days, for the platform to
// see whether they are people, and refused from then on.

const (
	browseTrial = 7 * 24 * time.Hour
	browseShown = 20
)

// browseCleanup keeps who was over for 30 days: every night, not only when
// someone is over again (review 1184f67 M3-11).
const browseCleanup = `DELETE FROM browse_over WHERE day < now()::date - 30`

// BrowseBlocking says whether readers over the limit are refused by now.
func (a *App) BrowseBlocking(ctx context.Context) (bool, error) {
	from, _, err := a.channels.blockFrom.Get(ctx, "", a.browseBlockFrom)
	return err == nil && !time.Now().Before(from), err
}

func (a *App) browseBlockFrom(ctx context.Context) (from time.Time, err error) {
	err = a.DB.QueryRow(ctx, `SELECT block_from FROM browse_settings`).Scan(&from)
	return from, err
}

// NoteBrowseOver adds how many times each was over ("c:12" a customer,
// "ip:1.2.3.4" one not signed in).
func (a *App) NoteBrowseOver(ctx context.Context, over map[string]int) error {
	who := make([]string, 0, len(over))
	for k := range over {
		who = append(who, k)
	}
	slices.Sort(who)
	n := make([]int, len(who))
	for i, k := range who {
		n[i] = over[k]
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO browse_over (day, who, n) SELECT now()::date, x.who, x.n FROM unnest($1::text[], $2::int[]) x(who, n)
		ON CONFLICT (day, who) DO UPDATE SET n = browse_over.n + excluded.n, last_at = now()`, who, n)
	return err
}

// BrowseLimit is what the platform sees of it: since when they are refused,
// and who was over in the last seven days, the most often first.
type BrowseLimit struct {
	BlockFrom time.Time `json:"block_from"`
	Blocking  bool      `json:"blocking"`
	// Accounts and Addresses: how many of each were over, N times in all
	Accounts  int         `json:"accounts"`
	Addresses int         `json:"addresses"`
	N         int         `json:"n"`
	Most      []BrowseWho `json:"most"`
}

// BrowseWho is one reader over the limit: a customer, or an address.
type BrowseWho struct {
	CustomerID int64     `json:"customer_id,omitempty"`
	Name       string    `json:"name,omitempty"`
	IP         string    `json:"ip,omitempty"`
	N          int       `json:"n"`
	Days       int       `json:"days"`
	LastAt     time.Time `json:"last_at"`
}

func (a *App) BrowseLimitOf(ctx context.Context) (*BrowseLimit, error) {
	out := &BrowseLimit{Most: []BrowseWho{}}
	var err error
	if out.BlockFrom, err = a.browseBlockFrom(ctx); err != nil {
		return nil, err
	}
	out.Blocking = !time.Now().Before(out.BlockFrom)
	return out, rowsEach(ctx, a.DB, `SELECT o.who, coalesce(c.nickname, ''), sum(o.n)::int AS n, count(*)::int, max(o.last_at)
		FROM browse_over o LEFT JOIN customers c ON c.id = CASE WHEN o.who LIKE 'c:%' THEN substr(o.who, 3)::bigint END
		WHERE o.day > now()::date - 7 GROUP BY 1, 2 ORDER BY n DESC, 1`, nil, func(r pgx.Rows) error {
		var w BrowseWho
		var who string
		if err := r.Scan(&who, &w.Name, &w.N, &w.Days, &w.LastAt); err != nil {
			return err
		}
		if id, ok := strings.CutPrefix(who, "c:"); ok {
			w.CustomerID, _ = strconv.ParseInt(id, 10, 64)
			out.Accounts++
		} else {
			w.IP = strings.TrimPrefix(who, "ip:")
			out.Addresses++
		}
		if out.N += w.N; len(out.Most) < browseShown {
			out.Most = append(out.Most, w)
		}
		return nil
	})
}

// SetBrowseBlocking has readers over the limit refused from now on, or only
// written down for seven days more.
func (a *App) SetBrowseBlocking(ctx context.Context, actor AdminActor, on bool) (*BrowseLimit, error) {
	defer a.PlazaChanged()
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		from := time.Now()
		if !on {
			from = from.Add(browseTrial)
		}
		if _, err := tx.Exec(ctx, `UPDATE browse_settings SET block_from = $1`, from); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "plaza.browse_limit", "browse_settings", 0, map[string]any{"block_from": from})
	})
	if err != nil {
		return nil, err
	}
	return a.BrowseLimitOf(ctx)
}
