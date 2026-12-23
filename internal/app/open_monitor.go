package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// What the platform's "开放平台 → 调用监控" and the merchant's "开放接口 →
// 调用记录" show (docs/OPEN_API_DESIGN.md §9.2, §9.6), read from the counts
// (open_api_stats) and the request log (open_api_requests) the door writes.

type openRange struct {
	step time.Duration
	n    int
	// hours reads the hours folded (and the minutes of the last hour or
	// two, not folded yet); otherwise the minutes, which are kept 7 days.
	hours bool
}

// OpenRanges are the ranges of the monitor: a point a minute, a quarter, two
// hours or a day.
var openRanges = map[string]openRange{
	"1h":  {time.Minute, 60, false},
	"24h": {15 * time.Minute, 96, false},
	"7d":  {2 * time.Hour, 84, true},
	"30d": {24 * time.Hour, 30, true},
}

func (r openRange) start(now time.Time) time.Time {
	s := int64(r.step.Seconds())
	return time.Unix(now.Unix()/s*s-int64(r.n-1)*s, 0)
}

func rangeOf(name string) (openRange, error) {
	r, ok := openRanges[name]
	if !ok {
		return r, OpenFieldError("range", "1h, 24h, 7d or 30d")
	}
	return r, nil
}

// openStats is the counts from $1 on. The hours are folded every 10
// minutes, a few hours back each time (RollOpenStats): an hour that ended
// more than an hour ago is there; the minutes since are read as they are.
func openStats(hours bool) string {
	if !hours {
		return `(SELECT * FROM open_api_stats WHERE grain = 'm' AND bucket >= $1)`
	}
	return `(SELECT * FROM open_api_stats WHERE grain = 'h' AND bucket >= $1 AND bucket < date_trunc('hour', now()) - interval '1 hour'
		UNION ALL SELECT * FROM open_api_stats WHERE grain = 'm' AND bucket >= greatest($1, date_trunc('hour', now()) - interval '1 hour'))`
}

// histAs is histSums with a name for each bucket (h1, h2, …), and histOf
// reads them back from a table named t, nothing counting as zero.
var histAs, histOf = func() (string, string) {
	as, of := make([]string, histSize), make([]string, histSize)
	for i := range as {
		as[i] = fmt.Sprintf("coalesce(sum(hist[%d]), 0)::bigint AS h%d", i+1, i+1)
		of[i] = fmt.Sprintf("coalesce(t.h%d, 0)", i+1)
	}
	return strings.Join(as, ", "), strings.Join(of, ", ")
}()

// OpenPoint is a point of the monitor's charts: calls by what came of them
// (4xx without the 429s, which are apart) and how long they took.
type OpenPoint struct {
	T       time.Time `json:"t"`
	OK      int64     `json:"ok"`
	C4      int64     `json:"c4"`
	Limited int64     `json:"limited"`
	C5      int64     `json:"c5"`
	P50     int       `json:"p50"`
	P95     int       `json:"p95"`
}

// OpenTotals add up a range.
type OpenTotals struct {
	Calls   int64 `json:"calls"`
	C4      int64 `json:"c4"`
	Limited int64 `json:"limited"`
	C5      int64 `json:"c5"`
	P50     int   `json:"p50"`
	P95     int   `json:"p95"`
	MaxMS   int   `json:"max_ms"`
}

// openSeries is the range's points and totals, of one key or one merchant
// (0 for all).
func (a *App) openSeries(ctx context.Context, r openRange, keyID, merchantID int64) ([]OpenPoint, OpenTotals, error) {
	var tot OpenTotals
	start := r.start(time.Now())
	stepS := int64(r.step.Seconds())
	points := make([]OpenPoint, r.n)
	hists := make([][histSize]int64, r.n)
	maxes := make([]int, r.n)
	for i := range points {
		points[i].T = start.Add(time.Duration(i) * r.step)
	}
	var all [histSize]int64
	err := rowsEach(ctx, a.DB, `SELECT floor((extract(epoch FROM bucket) - $2) / $3)::int, class, sum(count)::bigint,
			sum(limited)::bigint, max(max_ms), `+histSums+`
		FROM `+openStats(r.hours)+` s WHERE ($4::bigint = 0 OR key_id = $4) AND ($5::bigint = 0 OR merchant_id = $5)
		GROUP BY 1, 2`, []any{start, start.Unix(), stepS, keyID, merchantID}, func(rows pgx.Rows) error {
		var i, class, maxMS int
		var count, limited int64
		var h [histSize]int64
		if err := rows.Scan(append([]any{&i, &class, &count, &limited, &maxMS}, histDest(&h)...)...); err != nil {
			return err
		}
		if i < 0 || i >= r.n {
			return nil
		}
		p := &points[i]
		switch class {
		case 4:
			p.C4 += count - limited
			p.Limited += limited
			tot.C4 += count - limited
			tot.Limited += limited
		case 5:
			p.C5 += count
			tot.C5 += count
		default:
			p.OK += count
		}
		tot.Calls += count
		addHist(&hists[i], h)
		addHist(&all, h)
		maxes[i] = max(maxes[i], maxMS)
		tot.MaxMS = max(tot.MaxMS, maxMS)
		return nil
	})
	if err != nil {
		return nil, tot, err
	}
	for i := range points {
		points[i].P50 = Quantile(hists[i][:], 0.5, maxes[i])
		points[i].P95 = Quantile(hists[i][:], 0.95, maxes[i])
	}
	tot.P50 = Quantile(all[:], 0.5, tot.MaxMS)
	tot.P95 = Quantile(all[:], 0.95, tot.MaxMS)
	return points, tot, nil
}

// OpenCallerSum is one caller in the overview's rankings. Errors are the
// 4xx but 429 and the 5xx.
type OpenCallerSum struct {
	KeyID      int64  `json:"key_id"`
	Name       string `json:"name"`
	MerchantID int64  `json:"merchant_id"`
	Merchant   string `json:"merchant"`
	Calls      int64  `json:"calls"`
	Errors     int64  `json:"errors"`
	Limited    int64  `json:"limited"`
}

// OpenOverview is the monitor's first tab (§9.2 总览).
type OpenOverview struct {
	Range       string      `json:"range"`
	StepSeconds int         `json:"step_seconds"`
	Series      []OpenPoint `json:"series"`
	Totals      OpenTotals  `json:"totals"`
	// ActiveKeys can be used now; CallingKeys called in the range, of
	// Merchants merchants.
	ActiveKeys  int             `json:"active_keys"`
	CallingKeys int             `json:"calling_keys"`
	Merchants   int             `json:"merchants"`
	TopCalls    []OpenCallerSum `json:"top_calls"`
	TopErrors   []OpenCallerSum `json:"top_errors"`
	TopLimited  []OpenCallerSum `json:"top_limited"`
}

// openTop is how many callers each ranking shows.
const openTop = 10

func (a *App) OpenOverviewOf(ctx context.Context, rng string) (*OpenOverview, error) {
	r, err := rangeOf(rng)
	if err != nil {
		return nil, err
	}
	out := &OpenOverview{Range: rng, StepSeconds: int(r.step.Seconds()), TopCalls: []OpenCallerSum{}, TopErrors: []OpenCallerSum{},
		TopLimited: []OpenCallerSum{}}
	if out.Series, out.Totals, err = a.openSeries(ctx, r, 0, 0); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE revoked_at IS NULL AND paused_at IS NULL
		AND (expires_at IS NULL OR expires_at > now())`).Scan(&out.ActiveKeys); err != nil {
		return nil, err
	}
	var sums []OpenCallerSum
	merchants := map[int64]bool{}
	// a key is its merchant's, also for calls counted under none (a revoked key tried)
	if err := rowsEach(ctx, a.DB, `SELECT s.key_id, COALESCE(k.name, ''), COALESCE(k.merchant_id, max(s.merchant_id)), COALESCE(m.name, ''), sum(s.count)::bigint,
			(COALESCE(sum(s.count - s.limited) FILTER (WHERE s.class = 4), 0) + COALESCE(sum(s.count) FILTER (WHERE s.class = 5), 0))::bigint,
			sum(s.limited)::bigint
		FROM `+openStats(r.hours)+` s LEFT JOIN api_keys k ON k.id = s.key_id LEFT JOIN merchants m ON m.id = k.merchant_id
		WHERE s.key_id <> 0 GROUP BY s.key_id, k.name, k.merchant_id, m.name`, []any{r.start(time.Now())}, func(rows pgx.Rows) error {
		var x OpenCallerSum
		if err := rows.Scan(&x.KeyID, &x.Name, &x.MerchantID, &x.Merchant, &x.Calls, &x.Errors, &x.Limited); err != nil {
			return err
		}
		sums = append(sums, x)
		if x.MerchantID != 0 {
			merchants[x.MerchantID] = true
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out.CallingKeys, out.Merchants = len(sums), len(merchants)
	top := func(by func(OpenCallerSum) int64) []OpenCallerSum {
		l := slices.Clone(sums)
		slices.SortStableFunc(l, func(x, y OpenCallerSum) int {
			if c := cmp.Compare(by(y), by(x)); c != 0 {
				return c
			}
			return cmp.Compare(x.KeyID, y.KeyID)
		})
		res := []OpenCallerSum{}
		for _, x := range l {
			if len(res) == openTop || by(x) == 0 {
				break
			}
			res = append(res, x)
		}
		return res
	}
	out.TopCalls = top(func(x OpenCallerSum) int64 { return x.Calls })
	out.TopErrors = top(func(x OpenCallerSum) int64 { return x.Errors })
	out.TopLimited = top(func(x OpenCallerSum) int64 { return x.Limited })
	return out, nil
}

// ---- callers ----

// OpenCallerFilter narrows the callers tab.
type OpenCallerFilter struct {
	Range      string
	MerchantID int64
	Q          string // the key's or the merchant's name
	State      string // "" all; active, paused, expired, revoked
	Page
}

// OpenCallerRow is one key on the callers tab (§9.2 调用方) and in the
// merchant's usage: what it did in the range.
type OpenCallerRow struct {
	KeyID      int64      `json:"key_id"`
	MerchantID int64      `json:"merchant_id"`
	Merchant   string     `json:"merchant"`
	Name       string     `json:"name"`
	Mode       string     `json:"mode"`
	Hint       string     `json:"hint"`
	State      string     `json:"state"`
	PauseWhy   string     `json:"pause_reason"`
	Stores     int        `json:"stores"`
	Calls      int64      `json:"calls"`
	C4         int64      `json:"c4"`
	Limited    int64      `json:"limited"`
	C5         int64      `json:"c5"`
	P95        int        `json:"p95"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastUsedIP string     `json:"last_used_ip"`
}

type OpenCallerList struct {
	Items []OpenCallerRow `json:"items"`
	Total int             `json:"total"`
}

// keyStateSQL is OpenKey.state in SQL.
const keyStateSQL = `(CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked'
	WHEN k.expires_at IS NOT NULL AND k.expires_at <= now() THEN 'expired'
	WHEN k.paused_at IS NOT NULL THEN 'paused' ELSE 'active' END)`

var openKeyStates = []string{KeyActive, KeyPaused, KeyExpired, KeyRevoked}

func (a *App) OpenCallers(ctx context.Context, f OpenCallerFilter) (*OpenCallerList, error) {
	r, err := rangeOf(f.Range)
	if err != nil {
		return nil, err
	}
	if f.State != "" && !slices.Contains(openKeyStates, f.State) {
		return nil, OpenFieldError("state", "active, paused, expired or revoked")
	}
	where := ` FROM api_keys k JOIN merchants m ON m.id = k.merchant_id LEFT JOIN t ON t.key_id = k.id
		WHERE ($2::bigint = 0 OR k.merchant_id = $2) AND ($3 = '' OR k.name ILIKE $3 OR m.name ILIKE $3)
			AND ($4 = '' OR ` + keyStateSQL + ` = $4)`
	with := `WITH t AS (SELECT key_id, sum(count)::bigint AS calls,
			COALESCE(sum(count - limited) FILTER (WHERE class = 4), 0)::bigint AS c4, sum(limited)::bigint AS lim,
			COALESCE(sum(count) FILTER (WHERE class = 5), 0)::bigint AS c5, max(max_ms) AS mx, ` + histAs + `
		FROM ` + openStats(r.hours) + ` s WHERE key_id <> 0 GROUP BY key_id) `
	q := ""
	if s := strings.TrimSpace(f.Q); s != "" {
		q = like(s)
	}
	args := []any{r.start(time.Now()), f.MerchantID, q, f.State}
	out := &OpenCallerList{Items: []OpenCallerRow{}}
	if err := a.DB.QueryRow(ctx, with+`SELECT count(*)`+where, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	limit, offset := f.limitOffset()
	err = rowsEach(ctx, a.DB, with+`SELECT k.id, k.merchant_id, m.name, k.name, k.mode, k.last4, `+keyStateSQL+`, k.pause_reason,
			CASE WHEN k.all_branches THEN cardinality(open_owned_stores(k.scope_by, k.merchant_id)) ELSE cardinality(k.branch_ids) END,
			COALESCE(t.calls, 0), COALESCE(t.c4, 0), COALESCE(t.lim, 0), COALESCE(t.c5, 0), COALESCE(t.mx, 0), `+histOf+`,
			k.last_used_at, k.last_used_ip`+where+`
		ORDER BY COALESCE(t.calls, 0) DESC, k.id DESC LIMIT $5 OFFSET $6`, append(args, limit, offset), func(rows pgx.Rows) error {
		var x OpenCallerRow
		var last4 string
		var maxMS int
		var h [histSize]int64
		if err := rows.Scan(append(append([]any{&x.KeyID, &x.MerchantID, &x.Merchant, &x.Name, &x.Mode, &last4, &x.State,
			&x.PauseWhy, &x.Stores, &x.Calls, &x.C4, &x.Limited, &x.C5, &maxMS}, histDest(&h)...), &x.LastUsedAt, &x.LastUsedIP)...); err != nil {
			return err
		}
		x.Hint = OpenKeyHint(x.Mode, last4)
		x.P95 = Quantile(h[:], 0.95, maxMS)
		out.Items = append(out.Items, x)
		return nil
	})
	return out, err
}

// OpenStoreName is a store a key reaches.
type OpenStoreName struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// OpenCodeCount is how often a caller got an error.
type OpenCodeCount struct {
	Status int       `json:"status"`
	Code   string    `json:"code"`
	Count  int64     `json:"count"`
	Last   time.Time `json:"last"`
}

// OpenCallerDetail is one key opened on the callers tab: its last 7 days.
type OpenCallerDetail struct {
	Key      *OpenKey        `json:"key"`
	Merchant string          `json:"merchant"`
	Stores   []OpenStoreName `json:"stores"`
	// Series is an hour a point.
	StepSeconds int             `json:"step_seconds"`
	Series      []OpenPoint     `json:"series"`
	Totals      OpenTotals      `json:"totals"`
	Routes      []OpenRouteRow  `json:"routes"`
	Codes       []OpenCodeCount `json:"codes"`
}

var openWeek = openRange{time.Hour, 168, true}

func (a *App) OpenCallerOf(ctx context.Context, keyID int64) (*OpenCallerDetail, error) {
	k, err := a.apiKeyByID(ctx, keyID)
	if err != nil {
		return nil, err
	}
	out := &OpenCallerDetail{Key: k, Stores: []OpenStoreName{}, StepSeconds: int(openWeek.step.Seconds()), Codes: []OpenCodeCount{}}
	if err := a.DB.QueryRow(ctx, `SELECT name FROM merchants WHERE id=$1`, k.MerchantID).Scan(&out.Merchant); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT id, name FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL
		AND id = ANY($2) ORDER BY id`, []any{k.MerchantID, k.Reach}, func(rows pgx.Rows) error {
		var s OpenStoreName
		if err := rows.Scan(&s.ID, &s.Name); err != nil {
			return err
		}
		out.Stores = append(out.Stores, s)
		return nil
	}); err != nil {
		return nil, err
	}
	if out.Series, out.Totals, err = a.openSeries(ctx, openWeek, keyID, 0); err != nil {
		return nil, err
	}
	if out.Routes, err = a.openRoutes(ctx, openWeek, keyID); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT status, code, count(*), max(at) FROM open_api_requests
		WHERE key_id = $1 AND status >= 400 AND at >= now() - interval '7 days'
		GROUP BY status, code ORDER BY 3 DESC, 1 LIMIT 20`, []any{keyID}, func(rows pgx.Rows) error {
		var c OpenCodeCount
		if err := rows.Scan(&c.Status, &c.Code, &c.Count, &c.Last); err != nil {
			return err
		}
		out.Codes = append(out.Codes, c)
		return nil
	})
	return out, err
}

// ---- routes ----

// OpenRouteRow is one route on the routes tab (§9.2 接口).
type OpenRouteRow struct {
	Method  string `json:"method"`
	Route   string `json:"route"`
	Calls   int64  `json:"calls"`
	C4      int64  `json:"c4"`
	Limited int64  `json:"limited"`
	C5      int64  `json:"c5"`
	P50     int    `json:"p50"`
	P95     int    `json:"p95"`
	MaxMS   int    `json:"max_ms"`
	// Callers is how many keys called it.
	Callers int `json:"callers"`
}

func (a *App) OpenRoutes(ctx context.Context, rng string) ([]OpenRouteRow, error) {
	r, err := rangeOf(rng)
	if err != nil {
		return nil, err
	}
	return a.openRoutes(ctx, r, 0)
}

func (a *App) openRoutes(ctx context.Context, r openRange, keyID int64) ([]OpenRouteRow, error) {
	out := []OpenRouteRow{}
	err := rowsEach(ctx, a.DB, `SELECT method, route, sum(count)::bigint,
			COALESCE(sum(count - limited) FILTER (WHERE class = 4), 0)::bigint, sum(limited)::bigint,
			COALESCE(sum(count) FILTER (WHERE class = 5), 0)::bigint, max(max_ms), count(DISTINCT key_id) FILTER (WHERE key_id <> 0),
			`+histSums+`
		FROM `+openStats(r.hours)+` s WHERE ($2::bigint = 0 OR key_id = $2)
		GROUP BY method, route ORDER BY 3 DESC, 2, 1`, []any{r.start(time.Now()), keyID}, func(rows pgx.Rows) error {
		var x OpenRouteRow
		var h [histSize]int64
		if err := rows.Scan(append([]any{&x.Method, &x.Route, &x.Calls, &x.C4, &x.Limited, &x.C5, &x.MaxMS, &x.Callers},
			histDest(&h)...)...); err != nil {
			return err
		}
		x.P50, x.P95 = Quantile(h[:], 0.5, x.MaxMS), Quantile(h[:], 0.95, x.MaxMS)
		out = append(out, x)
		return nil
	})
	return out, err
}

// ---- the request log ----

// OpenRequestFilter narrows the request log (§9.2 请求记录).
type OpenRequestFilter struct {
	MerchantID, KeyID, BranchID int64
	RequestID, Route, Code      string
	// Method with Route is one line of the routes table ("POST" and
	// "/open/v1/orders"): "" is any (review 21f1e0c F13-7).
	Method string
	// Status is 0 for any, 2, 4 or 5 for a class, else the code itself.
	Status int
	Since  time.Time
	// Keys and Stores keep an owner to their own keys and stores (nil: all);
	// a call that named no store (/me, /stores) is the key's.
	Keys, Stores []int64
	Page
}

// OpenRequestRow is one request of the log, never with its body.
type OpenRequestRow struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	RequestID  string    `json:"request_id"`
	KeyID      int64     `json:"key_id"`
	KeyName    string    `json:"key_name"`
	MerchantID int64     `json:"merchant_id"`
	Merchant   string    `json:"merchant"`
	BranchID   int64     `json:"branch_id"`
	Store      string    `json:"store"`
	Method     string    `json:"method"`
	Route      string    `json:"route"`
	Status     int       `json:"status"`
	Code       string    `json:"code"`
	Field      string    `json:"field"`
	DurationMS int       `json:"duration_ms"`
	IP         string    `json:"ip"`
	IdemKey    string    `json:"idem_key"`
	Replayed   bool      `json:"replayed"`
	LimitLayer string    `json:"limit_layer"`
	Remaining  *int      `json:"remaining"`
	Message    string    `json:"message,omitempty"`
	// Country is the CDN's word for where it came from (§9.5), "" without one.
	Country string `json:"country"`
}

// OpenRequestList is a page of the log. Total stops counting at
// openRequestsCounted, More then says there are more.
type OpenRequestList struct {
	Items []OpenRequestRow `json:"items"`
	Total int              `json:"total"`
	More  bool             `json:"more"`
}

const openRequestsCounted = 10000

func (a *App) OpenRequests(ctx context.Context, f OpenRequestFilter) (*OpenRequestList, error) {
	if utf8.RuneCountInString(f.RequestID) > 100 || utf8.RuneCountInString(f.Route) > 200 || utf8.RuneCountInString(f.Code) > 60 ||
		utf8.RuneCountInString(f.Method) > 10 {
		return nil, ErrValidation("too long")
	}
	const where = ` FROM open_api_requests r WHERE r.at >= $1 AND ($2::bigint = 0 OR r.merchant_id = $2)
		AND ($3::bigint = 0 OR r.key_id = $3) AND ($4::bigint = 0 OR r.branch_id = $4) AND ($5 = '' OR r.request_id = $5)
		AND ($6 = '' OR r.route = $6) AND ($7 = '' OR r.code = $7)
		AND ($8::int = 0 OR CASE WHEN $8::int < 10 THEN r.status / 100 = $8::int ELSE r.status = $8::int END)
		AND ($9::bigint[] IS NULL OR r.key_id = ANY($9)) AND ($10::bigint[] IS NULL OR r.branch_id = 0 OR r.branch_id = ANY($10))
		AND ($11 = '' OR r.method = $11)`
	args := []any{f.Since, f.MerchantID, f.KeyID, f.BranchID, strings.TrimSpace(f.RequestID), strings.TrimSpace(f.Route),
		strings.TrimSpace(f.Code), f.Status, f.Keys, f.Stores, strings.ToUpper(strings.TrimSpace(f.Method))}
	out := &OpenRequestList{Items: []OpenRequestRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1`+where+` LIMIT `+fmt.Sprint(openRequestsCounted+1)+`) x`,
		args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	if out.Total > openRequestsCounted {
		out.Total, out.More = openRequestsCounted, true
	}
	limit, offset := f.limitOffset()
	err := rowsEach(ctx, a.DB, `SELECT r.id, r.at, r.request_id, r.key_id, COALESCE(k.name, ''), r.merchant_id, COALESCE(m.name, ''),
			r.branch_id, COALESCE(b.name, ''), r.method, r.route, r.status, r.code, r.field, r.duration_ms, r.ip, r.idem_key,
			r.replayed, r.limit_layer, r.remaining, r.message, r.country
		FROM (SELECT r.*`+where+` ORDER BY r.at DESC, r.id DESC LIMIT $12 OFFSET $13) r
		LEFT JOIN api_keys k ON k.id = r.key_id LEFT JOIN merchants m ON m.id = r.merchant_id
		LEFT JOIN branches b ON b.id = r.branch_id ORDER BY r.at DESC, r.id DESC`, append(args, limit, offset),
		func(rows pgx.Rows) error {
			var x OpenRequestRow
			if err := rows.Scan(&x.ID, &x.At, &x.RequestID, &x.KeyID, &x.KeyName, &x.MerchantID, &x.Merchant, &x.BranchID, &x.Store,
				&x.Method, &x.Route, &x.Status, &x.Code, &x.Field, &x.DurationMS, &x.IP, &x.IdemKey, &x.Replayed, &x.LimitLayer,
				&x.Remaining, &x.Message, &x.Country); err != nil {
				return err
			}
			out.Items = append(out.Items, x)
			return nil
		})
	return out, err
}

// ---- what the platform does to a key ----

// AdminOpenKeyAction pauses, resumes or revokes a merchant's key from the
// callers tab (§9.2): always with a reason, which the owner sees on the
// key and the platform's log keeps.
func (a *App) AdminOpenKeyAction(ctx context.Context, actor AdminActor, keyID int64, action, reason string) (*OpenKey, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 2 || n > 200 {
		return nil, OpenFieldError("reason", "say why, in 2 to 200 characters")
	}
	k, err := a.apiKeyByID(ctx, keyID)
	if err != nil {
		return nil, err
	}
	if k.RevokedAt != nil {
		return nil, Err(409, "KEY_REVOKED", "the key was revoked")
	}
	var q string
	switch action {
	case "pause":
		q = `UPDATE api_keys SET paused_at=now(), paused_by=$2, pause_reason=$3 WHERE id=$1`
	case "resume":
		q = `UPDATE api_keys SET paused_at=NULL, paused_by=NULL, pause_reason='' WHERE id=$1 AND $2::bigint IS NOT NULL AND $3 <> ''`
	case "revoke":
		q = `UPDATE api_keys SET revoked_at=now(), revoked_by=$2, revoke_reason=$3, old_until=NULL, older_until=NULL WHERE id=$1`
	default:
		return nil, ErrNotFound
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, q, keyID, actor.ID, reason); err != nil {
			return err
		}
		// a key revoked takes the addresses it made with it
		if action == "revoke" {
			if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET deleted_at=now() WHERE key_id=$1 AND deleted_at IS NULL`, keyID); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "open_key."+action, "api_key", keyID,
			map[string]any{"merchant_id": k.MerchantID, "name": k.Name, "reason": reason})
	}); err != nil {
		return nil, err
	}
	return a.apiKeyByID(ctx, keyID)
}

// ---- the owner's own (§9.6) ----

// openOwnKeys are the keys an owner sees on a store's 开放接口 page and the
// stores they own of its merchant.
func (a *App) openOwnKeys(ctx context.Context, u *User, branchID int64) (mid int64, keys, stores []int64, err error) {
	l, err := a.OpenKeys(ctx, u, branchID)
	if err != nil {
		return 0, nil, nil, err
	}
	if mid, err = branchMerchant(ctx, a.DB, branchID); err != nil {
		return 0, nil, nil, err
	}
	keys = []int64{}
	for _, k := range l {
		keys = append(keys, k.ID)
	}
	return mid, keys, ownerStores(u, mid), nil
}

// OpenRequestsOf is an owner's 调用记录: their keys' calls of the last 7
// days, on their stores, without what went wrong inside.
func (a *App) OpenRequestsOf(ctx context.Context, u *User, branchID int64, f OpenRequestFilter) (*OpenRequestList, error) {
	mid, keys, stores, err := a.openOwnKeys(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	f.MerchantID, f.Keys, f.Stores = mid, keys, stores
	if week := time.Now().Add(-7 * 24 * time.Hour); f.Since.Before(week) {
		f.Since = week
	}
	l, err := a.OpenRequests(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range l.Items {
		l.Items[i].Message = ""
	}
	return l, nil
}

// OpenUsageOf is what an owner's keys did in the last 24 hours, and the
// merchant they belong to.
func (a *App) OpenUsageOf(ctx context.Context, u *User, branchID int64) (int64, []OpenCallerRow, error) {
	mid, keys, _, err := a.openOwnKeys(ctx, u, branchID)
	if err != nil {
		return 0, nil, err
	}
	l, err := a.OpenCallers(ctx, OpenCallerFilter{Range: "24h", MerchantID: mid, Page: Page{PageSize: 100}})
	if err != nil {
		return 0, nil, err
	}
	out := []OpenCallerRow{}
	for _, x := range l.Items {
		if slices.Contains(keys, x.KeyID) {
			out = append(out, x)
		}
	}
	return mid, out, nil
}
