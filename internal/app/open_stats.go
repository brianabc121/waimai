package app

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the open API was asked (docs/OPEN_API_DESIGN.md §9.3, §9.4). Like the
// request metrics of the pages (apimetrics.go), each api process counts in
// memory and writes every few seconds; nothing is written on the request
// path. The counts are also the 15-minute and the daily quotas (§8.4): what
// the database holds, from every process, plus what this one counted since.

// OpenRequest is one call, as the request log keeps it: never the bodies.
type OpenRequest struct {
	At        time.Time
	RequestID string
	KeyID     int64
	PartnerID int64
	// OpsKeyID: a platform's key to /ops/v1 (docs/OPS_API_DESIGN.md YY7)
	OpsKeyID   int64
	MerchantID int64
	BranchID   int64
	Method     string
	Route      string
	Status     int
	Code       string
	Field      string
	DurationMS int
	IP         string
	IdemKey    string
	Replayed   bool
	LimitLayer string
	Remaining  *int
	// Message is what went wrong inside (5xx), for the platform only.
	Message string
	// Country is where the call came from as the CDN in front says
	// (CF-IPCountry), "" without one (§9.5 密钥异常).
	Country string
	// NoQuota: a key that may not be used now (revoked, expired, paused)
	// was tried; logged under it, its merchant's quotas untouched.
	NoQuota bool
}

type openCellKey struct {
	minute                      int64
	key, partner, ops, merchant int64
	method, route               string
	class                       int
}

const (
	// openReqBuffer is how many calls a process keeps between two writes;
	// past it only the failed ones are kept (§9.3: a flood of successful
	// reads is sampled, not stored).
	openReqBuffer = 50000
	openQuarter   = 15 * time.Minute
)

// OpenStats collects one api process's counts of the open API.
type OpenStats struct {
	app  *App
	logf func(string, ...any)

	mu      sync.Mutex
	cells   map[openCellKey]*metricCell
	reqs    []OpenRequest
	dropped int
	// the quotas: the 15 minutes the key counts are of, what the database
	// held at the last write (every process), what was written since and
	// what was counted since
	quarter                        time.Time
	baseKey, flyKey, pendKey       map[int64]int
	baseMerch, flyMerch, pendMerch map[int64]int
	// merchAt is when the merchants' days were last read: once a minute,
	// and again in each new 15 minutes (a day starts on one of them in
	// every time zone), not at every write (review a8647ba A-8)
	merchAt time.Time
	// instances is how many api processes were seen lately: the buckets of
	// each are that share of the limits (§8.4).
	instances int
}

func (a *App) NewOpenStats(logf func(string, ...any)) *OpenStats {
	return &OpenStats{app: a, logf: logf, cells: map[openCellKey]*metricCell{},
		baseKey: map[int64]int{}, flyKey: map[int64]int{}, pendKey: map[int64]int{},
		baseMerch: map[int64]int{}, flyMerch: map[int64]int{}, pendMerch: map[int64]int{}}
}

// rollQuarter starts new key counts when a new 15 minutes began; mu is held.
// It never goes back: a call that began in the last 15 minutes and ended in
// these does not clear these' counts (review a8647ba A-4).
func (s *OpenStats) rollQuarter(now time.Time) {
	q := now.UTC().Truncate(openQuarter)
	if !q.After(s.quarter) {
		return
	}
	s.quarter = q
	s.baseKey, s.flyKey, s.pendKey = map[int64]int{}, map[int64]int{}, map[int64]int{}
}

// Record counts one finished call.
func (s *OpenStats) Record(r OpenRequest) {
	class := r.Status / 100
	if class < 1 || class > 5 {
		class = 0
	}
	method := r.Method
	if !metricMethods[method] {
		method = "OTHER"
	}
	merchant := r.MerchantID
	if r.NoQuota {
		// the merchant's day (summed from these counts) is not touched by a
		// key it can no longer use; the request log still names it
		merchant = 0
	}
	k := openCellKey{minute: r.At.Truncate(time.Minute).Unix(), key: r.KeyID, partner: r.PartnerID, ops: r.OpsKeyID, merchant: merchant,
		method: method, route: r.Route, class: class}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cells[k]
	if c == nil && len(s.cells) >= metricCellsMax {
		k = openCellKey{minute: k.minute, method: "OTHER", route: "other", class: class}
		c = s.cells[k]
	}
	if c == nil {
		c = &metricCell{}
		s.cells[k] = c
	}
	c.count++
	if r.Status == 429 {
		c.limited++
	}
	c.sumMS += int64(r.DurationMS)
	if r.DurationMS > c.maxMS {
		c.maxMS = r.DurationMS
	}
	c.hist[histIndex(r.DurationMS)]++
	if r.Status != 429 && !r.NoQuota {
		s.rollQuarter(r.At)
		// a call of the 15 minutes before is theirs (its minute is written
		// under them), not these'
		thisQuarter := !r.At.UTC().Truncate(openQuarter).Before(s.quarter)
		if r.KeyID != 0 && thisQuarter {
			s.pendKey[r.KeyID]++
		}
		// a partner's 15 minutes count everything but its pushed orders
		// (§8.2), kept beside the keys' under the partner's id made negative
		if r.PartnerID != 0 && !IsPushRoute(r.Method, r.Route) && thisQuarter {
			s.pendKey[-r.PartnerID]++
		}
		if r.MerchantID != 0 {
			s.pendMerch[r.MerchantID]++
		}
		// an ops key's day (YY5) is kept beside the merchants' under its id
		// made negative
		if r.OpsKeyID != 0 {
			s.pendMerch[-r.OpsKeyID]++
		}
	}
	if len(s.reqs) < openReqBuffer || r.Status >= 400 && len(s.reqs) < 2*openReqBuffer {
		s.reqs = append(s.reqs, r)
	} else {
		s.dropped++
	}
}

// Used is what a key used of its 15 minutes and its merchant of its day.
func (s *OpenStats) Used(keyID, merchantID int64) (quarter, day int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollQuarter(time.Now())
	return s.baseKey[keyID] + s.flyKey[keyID] + s.pendKey[keyID],
		s.baseMerch[merchantID] + s.flyMerch[merchantID] + s.pendMerch[merchantID]
}

// PartnerUsed is what a partner used of its 15 minutes.
func (s *OpenStats) PartnerUsed(partnerID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollQuarter(time.Now())
	return s.baseKey[-partnerID] + s.flyKey[-partnerID] + s.pendKey[-partnerID]
}

// OpsUsed is what a platform's ops key used of its day.
func (s *OpenStats) OpsUsed(opsKeyID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.baseMerch[-opsKeyID] + s.flyMerch[-opsKeyID] + s.pendMerch[-opsKeyID]
}

// PushRoute is the route of a pushed order, which no quota counts (§7.9).
const PushRoute = "/platform/v1/orders"

// IsPushRoute says a call is a pushed order.
func IsPushRoute(method, route string) bool { return method == "POST" && route == PushRoute }

// Instances is how many api processes share the limits, at least one.
func (s *OpenStats) Instances() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(1, s.instances)
}

// QuarterEnds is when the 15 minutes of the key counts end.
func (s *OpenStats) QuarterEnds() time.Time {
	return time.Now().UTC().Truncate(openQuarter).Add(openQuarter)
}

// Flush writes what was counted and reads the quotas' counts back.
func (s *OpenStats) Flush(ctx context.Context) error {
	s.mu.Lock()
	cells, reqs, dropped := s.cells, s.reqs, s.dropped
	s.cells, s.reqs, s.dropped = map[openCellKey]*metricCell{}, nil, 0
	for k, n := range s.pendKey {
		s.flyKey[k] += n
	}
	for k, n := range s.pendMerch {
		s.flyMerch[k] += n
	}
	s.pendKey, s.pendMerch = map[int64]int{}, map[int64]int{}
	quarter := s.quarter
	s.mu.Unlock()
	if dropped > 0 {
		s.logf("open api: %d successful calls not kept in the request log", dropped)
	}

	if len(cells) > 0 {
		b := &pgx.Batch{}
		for k, c := range cells {
			hist := make([]int32, histSize)
			for i, n := range c.hist {
				hist[i] = int32(n)
			}
			b.Queue(`INSERT INTO open_api_stats AS t (grain, bucket, key_id, partner_id, merchant_id, method, route, class,
				count, limited, sum_ms, max_ms, hist, ops_key_id) VALUES ('m',$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
				ON CONFLICT (grain, bucket, key_id, partner_id, ops_key_id, merchant_id, method, route, class) DO UPDATE SET
					count = t.count + excluded.count, limited = t.limited + excluded.limited, sum_ms = t.sum_ms + excluded.sum_ms,
					max_ms = greatest(t.max_ms, excluded.max_ms),
					hist = ARRAY(SELECT x + y FROM unnest(t.hist, excluded.hist) AS u(x, y))`,
				time.Unix(k.minute, 0), k.key, k.partner, k.merchant, k.method, k.route, k.class, c.count, c.limited,
				c.sumMS, c.maxMS, hist, k.ops)
		}
		if err := s.app.DB.SendBatch(ctx, b).Close(); err != nil {
			return err
		}
	}
	if len(reqs) > 0 {
		rows := make([][]any, len(reqs))
		for i, r := range reqs {
			rows[i] = []any{r.At, r.RequestID, r.KeyID, r.PartnerID, r.MerchantID, r.BranchID, r.Method, truncate(r.Route, 200),
				r.Status, truncate(r.Code, 60), truncate(r.Field, 120), r.DurationMS, truncate(r.IP, 60), truncate(r.IdemKey, 100),
				r.Replayed, r.LimitLayer, r.Remaining, truncate(r.Message, 500), r.Country, r.OpsKeyID}
		}
		if _, err := s.app.DB.CopyFrom(ctx, pgx.Identifier{"open_api_requests"}, []string{"at", "request_id", "key_id",
			"partner_id", "merchant_id", "branch_id", "method", "route", "status", "code", "field", "duration_ms", "ip",
			"idem_key", "replayed", "limit_layer", "remaining", "message", "country", "ops_key_id"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
	}
	return s.refresh(ctx, quarter)
}

// refresh reads the quotas' counts of every process.
func (s *OpenStats) refresh(ctx context.Context, quarter time.Time) error {
	if quarter.IsZero() {
		quarter = time.Now().UTC().Truncate(openQuarter)
	}
	keys := map[int64]int{}
	rows, err := s.app.DB.Query(ctx, `SELECT key_id, sum(count - limited) FROM open_api_stats
		WHERE grain='m' AND key_id <> 0 AND bucket >= $1 GROUP BY key_id
		UNION ALL
		SELECT -partner_id, sum(count - limited) FROM open_api_stats
		WHERE grain='m' AND partner_id <> 0 AND bucket >= $1 AND NOT (method = 'POST' AND route = $2) GROUP BY partner_id`,
		quarter, PushRoute)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k int64
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			rows.Close()
			return err
		}
		keys[k] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// a merchant's day is its first store's (docs/OPEN_API_DESIGN.md §8.2):
	// summing a day of minutes is heavier, read once a minute and in each
	// new 15 minutes; meanwhile this process's own calls add up (review
	// a8647ba A-8)
	s.mu.Lock()
	now := time.Now()
	merchDue := now.Sub(s.merchAt) >= openMerchEvery || now.UTC().Truncate(openQuarter).After(s.merchAt.UTC().Truncate(openQuarter))
	s.mu.Unlock()
	var merch map[int64]int
	if merchDue {
		if merch, err = s.merchantDays(ctx); err != nil {
			return err
		}
	}
	var live int
	if err := s.app.DB.QueryRow(ctx, `SELECT count(*) FROM api_instances
		WHERE last_seen_at > now() - interval '30 seconds'`).Scan(&live); err != nil {
		return err
	}
	s.mu.Lock()
	s.instances = live
	if s.quarter.IsZero() {
		s.quarter = quarter
	}
	if s.quarter.Equal(quarter) {
		s.baseKey, s.flyKey = keys, map[int64]int{}
	}
	if merchDue {
		s.baseMerch, s.flyMerch, s.merchAt = merch, map[int64]int{}, now
	}
	s.mu.Unlock()
	return nil
}

// openMerchEvery is how often the merchants' days are read.
const openMerchEvery = time.Minute

// merchantDays is each merchant's calls of its day so far, every process's.
func (s *OpenStats) merchantDays(ctx context.Context) (map[int64]int, error) {
	merch := map[int64]int{}
	rows, err := s.app.DB.Query(ctx, `SELECT s.merchant_id, sum(s.count - s.limited) FROM open_api_stats s
		JOIN LATERAL (SELECT b.timezone FROM branches b WHERE b.merchant_id = s.merchant_id ORDER BY b.id LIMIT 1) t ON true
		WHERE s.grain='m' AND s.merchant_id <> 0 AND s.bucket >= now() - interval '26 hours'
			AND s.bucket >= (date_trunc('day', now() AT TIME ZONE t.timezone) AT TIME ZONE t.timezone)
		GROUP BY s.merchant_id
		UNION ALL
		SELECT -ops_key_id, sum(count - limited) FROM open_api_stats
		WHERE grain='m' AND ops_key_id <> 0 AND bucket >= now() - interval '26 hours'
			AND bucket >= (date_trunc('day', now() AT TIME ZONE '`+opsZone+`') AT TIME ZONE '`+opsZone+`')
		GROUP BY ops_key_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m int64
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			return nil, err
		}
		merch[m] = n
	}
	return merch, rows.Err()
}

// Run writes every few seconds until ctx is cancelled, then once more.
func (s *OpenStats) Run(ctx context.Context) {
	tick := time.NewTicker(metricsFlush)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			fctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := s.Flush(fctx); err != nil {
				s.logf("open api: last flush: %v", err)
			}
			cancel()
			return
		case <-tick.C:
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			if err := s.Flush(fctx); err != nil {
				s.logf("open api: flush: %v", err)
			}
			cancel()
		}
	}
}

// RollOpenStats folds the minutes of the last hours into hours and the
// hours of the last days into days, and drops what is past keeping
// (docs/OPEN_API_DESIGN.md §9.3). It recomputes a few hours back each time,
// so that what came late is folded in on the next run.
func (a *App) RollOpenStats(ctx context.Context) error {
	if err := a.rollOpen(ctx, "m", "h", "hour", 3*time.Hour); err != nil {
		return err
	}
	if err := a.rollOpen(ctx, "h", "d", "day", 48*time.Hour); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM open_api_stats WHERE grain='m' AND bucket < now() - interval '7 days'`,
		`DELETE FROM open_api_stats WHERE grain='h' AND bucket < now() - interval '90 days'`,
		`DELETE FROM open_api_stats WHERE grain='d' AND bucket < now() - interval '400 days'`,
		`DELETE FROM open_api_requests WHERE at < now() - interval '30 days' OR (status < 400 AND at < now() - interval '7 days')`,
		`DELETE FROM api_pii_reads WHERE day < current_date - 400`,
		// what a platform pushed is kept a month (its vault key goes then too)
		`UPDATE platform_pushes SET body = NULL WHERE body IS NOT NULL AND created_at < now() - interval '31 days'`,
		`UPDATE platform_push_changes SET body = NULL WHERE body IS NOT NULL AND created_at < now() - interval '31 days'`,
		`UPDATE platform_push_revisions SET body = NULL WHERE body IS NOT NULL AND created_at < now() - interval '31 days'`,
		`DELETE FROM open_partner_tokens WHERE expires_at < now() - interval '1 day'`,
		`DELETE FROM open_binding_codes WHERE expires_at < now() - interval '30 days'`,
		`DELETE FROM partner_callbacks WHERE created_at < now() - interval '30 days' AND status <> 'pending'`,
		// an export's file is kept a day, its record a month (open_exports.go)
		`UPDATE open_exports SET body = NULL WHERE body IS NOT NULL AND expires_at < now()`,
		`DELETE FROM open_exports WHERE created_at < now() - interval '30 days'`,
	} {
		if _, err := a.DB.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) rollOpen(ctx context.Context, from, to, unit string, back time.Duration) error {
	rows, err := a.DB.Query(ctx, `SELECT date_trunc('`+unit+`', bucket), key_id, partner_id, ops_key_id, merchant_id, method, route, class,
		count, limited, sum_ms, max_ms, hist FROM open_api_stats
		WHERE grain=$1 AND bucket >= date_trunc('`+unit+`', now() - $2 * interval '1 second') AND bucket < date_trunc('`+unit+`', now())`,
		from, int64(back.Seconds()))
	if err != nil {
		return err
	}
	type key struct {
		bucket                      time.Time
		key, partner, ops, merchant int64
		method, route               string
		class                       int
	}
	sums := map[key]*metricCell{}
	for rows.Next() {
		var k key
		var count, limited, maxMS int
		var sumMS int64
		var hist []int32
		if err := rows.Scan(&k.bucket, &k.key, &k.partner, &k.ops, &k.merchant, &k.method, &k.route, &k.class, &count, &limited, &sumMS,
			&maxMS, &hist); err != nil {
			rows.Close()
			return err
		}
		c := sums[k]
		if c == nil {
			c = &metricCell{}
			sums[k] = c
		}
		c.count += count
		c.limited += limited
		c.sumMS += sumMS
		c.maxMS = max(c.maxMS, maxMS)
		for i := 0; i < len(hist) && i < histSize; i++ {
			c.hist[i] += int(hist[i])
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(sums) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for k, c := range sums {
		hist := make([]int32, histSize)
		for i, n := range c.hist {
			hist[i] = int32(n)
		}
		b.Queue(`INSERT INTO open_api_stats (grain, bucket, key_id, partner_id, merchant_id, method, route, class,
			count, limited, sum_ms, max_ms, hist, ops_key_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			ON CONFLICT (grain, bucket, key_id, partner_id, ops_key_id, merchant_id, method, route, class) DO UPDATE SET
				count = excluded.count, limited = excluded.limited, sum_ms = excluded.sum_ms, max_ms = excluded.max_ms,
				hist = excluded.hist`,
			to, k.bucket, k.key, k.partner, k.merchant, k.method, k.route, k.class, c.count, c.limited, c.sumMS, c.maxMS, hist, k.ops)
	}
	return a.DB.SendBatch(ctx, b).Close()
}
