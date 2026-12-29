package app

// How a store template does once stores show it (docs/STORE_THEME_DESIGN.md
// §9; third batch, §17.13): the store page's shells tell, a page at a time,
// which template version they showed and what happened (POST /theme-beacon);
// the counts are kept by hour (theme_stats_hourly). The watch blocks a
// template more than 1% of whose opens broke (classic shown in its place),
// tells the platform when guests go from the cart to checkout much less than
// a week before, and the stores' owners when their template is blocked or
// back.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// ThemeMsBuckets are the upper ends (ms) of the buckets the first screen's
// time is counted in; past the last is one more bucket.
var ThemeMsBuckets = [...]int{250, 500, 750, 1000, 1500, 2000, 2500, 3000, 4000, 5000, 8000}

// The watch's lines (Q12): a template version opened at least
// themeWatchOpens times over the hour before and this one so far, more than
// themeWatchBadPct% of them broken, is blocked. Going from the cart to
// checkout themeConversionDrop% less than the same hour a week before is
// told, read over at least themeConversionAdds opens with something added.
const (
	themeWatchOpens     = 200
	themeWatchBadPct    = 1
	themeConversionDrop = 30
	themeConversionAdds = 30
	// themeBeaconMax is how many opens of one template a beacon may tell of
	themeBeaconMax = 50
	themeBeaconMS  = 120000
	// themeWatchSources: the broken opens that block a template come from
	// at least so many addresses in an hour. The beacon has no sign-in, so
	// its counts are anyone's to send: one request of 500 opens all broken
	// blocked a template for every store (review 21f1e0c B31+B32-2, B39-1).
	// Fewer addresses than this is told to the platform and blocks nothing.
	themeWatchSources = 5
	// themeSourceBad: the broken opens of one address the watch counts, over
	// the two hours it looks at, of a template version: the rest of what it tells of are written
	// down but block nothing (review d70f746 B38…-6: five guests' broken
	// opens and one made-up beacon of fifty took a template off every store)
	themeSourceBad = 3
	// themeSourcesKept: the addresses kept an hour and template, no more; a
	// broken open told of by one more is not counted by the watch
	themeSourcesKept = 4096
)

// ThemeBeacon is what a store page's shell sends: for each template version
// it showed, the opens and what happened on them.
type ThemeBeacon struct {
	Entries []ThemeBeaconEntry `json:"e"`
}

// ThemeBeaconEntry is one template version's opens: x of them broke (the
// template threw), f gave way to classic (for any reason), a had something
// added to the cart and c went on to checkout; ms the first screen's time of
// those that came (in ms).
type ThemeBeaconEntry struct {
	Theme     string `json:"t"`
	Version   string `json:"v"`
	Opens     int    `json:"o"`
	Errors    int    `json:"x"`
	Fallbacks int    `json:"f"`
	Adds      int    `json:"a"`
	Checkouts int    `json:"c"`
	MS        []int  `json:"ms"`
}

type themeStatKey struct {
	theme, version string
	hour           time.Time
}

type themeTally struct {
	opens, errors, fallbacks, adds, checkouts int
	// from: the broken ones as the watch counts them (themeSourceBad), by
	// the address each came from (source)
	from map[int64]int
	ms   [len(ThemeMsBuckets) + 1]int
}

func (t *themeTally) add(o *themeTally) {
	t.opens += o.opens
	t.errors += o.errors
	t.fallbacks += o.fallbacks
	t.adds += o.adds
	t.checkouts += o.checkouts
	for src, n := range o.from {
		if t.from == nil {
			t.from = map[int64]int{}
		}
		t.from[src] += n
	}
	for i := range t.ms {
		t.ms[i] += o.ms[i]
	}
}

// ThemeStats counts the beacons in memory and writes them every minute.
type ThemeStats struct {
	app    *App
	logf   func(string, ...any)
	mu     sync.Mutex
	counts map[themeStatKey]*themeTally
	// bad: the addresses that told this server of a broken open of a template
	// version this hour and the one before, as source makes them, and how
	// many of its broken opens were counted
	bad map[themeStatKey]map[int64]int
	// Now is the clock (tests set it)
	Now func() time.Time
}

// NewThemeStats starts the counts; Run writes them.
func (a *App) NewThemeStats(logf func(string, ...any)) *ThemeStats {
	if logf == nil {
		logf = log.Printf
	}
	return &ThemeStats{app: a, logf: logf, counts: map[themeStatKey]*themeTally{}, bad: map[themeStatKey]map[int64]int{}, Now: time.Now}
}

// source is the address a beacon came from as the watch counts it: an IPv6
// address by its /64 (one line has all of those), anything else as it is;
// made a number with the site's secret, the same on every server, that says
// nothing of the address. theme_bad_opens keeps it for the hours watched.
func (s *ThemeStats) source(addr string) int64 {
	h := hmac.New(sha256.New, s.app.Secret)
	h.Write([]byte("theme-source:" + addrLine(addr)))
	return int64(binary.BigEndian.Uint64(h.Sum(nil)))
}

// addrLine is the line an address is of: an IPv6 one's /64, which its
// holder picks any address of; anything else as it is.
func addrLine(addr string) string {
	if ip, err := netip.ParseAddr(addr); err == nil && ip.Is6() && !ip.Is4In6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr
}

func themeMsBucket(ms int) int {
	for i, b := range ThemeMsBuckets {
		if ms <= b {
			return i
		}
	}
	return len(ThemeMsBuckets)
}

// Note counts a beacon. What makes no sense is left out: a template this
// server does not have, a version other than the one it carries (a page
// open since before the deploy), counts out of range, a template told of
// twice in one beacon (a page tells of each once). It says how many of the
// entries were counted.
func (s *ThemeStats) Note(b ThemeBeacon) int { return s.NoteFrom(b, "") }

// NoteFrom is Note for a beacon from an address: the watch counts how many
// addresses told of broken opens.
func (s *ThemeStats) NoteFrom(b ThemeBeacon, addr string) int {
	if s == nil {
		return 0
	}
	hour := s.Now().UTC().Truncate(time.Hour)
	kept := 0
	told := map[string]bool{}
	for i, e := range b.Entries {
		if i >= 10 {
			break
		}
		d, ok := themeDef(e.Theme)
		if !ok || e.Version != "" && e.Version != d.Version || told[d.Key] {
			continue
		}
		if e.Opens < 1 || e.Opens > themeBeaconMax || e.Errors < 0 || e.Errors > e.Opens || e.Fallbacks < 0 || e.Fallbacks > e.Opens ||
			e.Adds < 0 || e.Adds > e.Opens || e.Checkouts < 0 || e.Checkouts > e.Opens || len(e.MS) > e.Opens {
			continue
		}
		t := &themeTally{opens: e.Opens, errors: e.Errors, fallbacks: e.Fallbacks, adds: e.Adds, checkouts: e.Checkouts}
		for _, ms := range e.MS {
			if ms >= 0 && ms <= themeBeaconMS {
				t.ms[themeMsBucket(ms)]++
			}
		}
		told[d.Key] = true
		k := themeStatKey{d.Key, d.Version, hour}
		s.mu.Lock()
		if bad := max(e.Errors, e.Fallbacks); bad > 0 {
			from := s.bad[k]
			if from == nil {
				from = map[int64]int{}
				s.bad[k] = from
			}
			src := s.source(addr)
			had, known := from[src]
			if n := min(bad, themeSourceBad-had); n > 0 && (known || len(from) < themeSourcesKept) {
				t.from = map[int64]int{src: n}
				from[src] = had + n
			}
		}
		if c := s.counts[k]; c != nil {
			c.add(t)
		} else {
			s.counts[k] = t
		}
		s.mu.Unlock()
		kept++
	}
	return kept
}

// Flush writes what was counted since the last flush, adding to the hour's
// row; counts it could not write are kept for the next.
func (s *ThemeStats) Flush(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	counts := s.counts
	s.counts = map[themeStatKey]*themeTally{}
	// the hour's addresses stay until the hour after is over
	old := s.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	for k := range s.bad {
		if k.hour.Before(old) {
			delete(s.bad, k)
		}
	}
	s.mu.Unlock()
	if len(counts) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for k, c := range counts {
		b.Queue(`INSERT INTO theme_stats_hourly AS t (theme, version, hour, opens, errors, fallbacks, adds, checkouts, ms)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (theme, version, hour) DO UPDATE SET opens = t.opens + excluded.opens, errors = t.errors + excluded.errors,
				fallbacks = t.fallbacks + excluded.fallbacks, adds = t.adds + excluded.adds, checkouts = t.checkouts + excluded.checkouts,
				ms = ARRAY(SELECT coalesce(t.ms[i], 0) + coalesce(excluded.ms[i], 0)
					FROM generate_series(1, greatest(cardinality(t.ms), cardinality(excluded.ms))) i ORDER BY i)`,
			k.theme, k.version, k.hour, c.opens, c.errors, c.fallbacks, c.adds, c.checkouts, c.ms[:])
		if len(c.from) == 0 {
			continue
		}
		srcs, ns := make([]int64, 0, len(c.from)), make([]int32, 0, len(c.from))
		for src, n := range c.from {
			srcs, ns = append(srcs, src), append(ns, int32(n))
		}
		// an address is counted so many times whichever servers it told, and
		// whether they were started again since (review bea0966 B38…-6)
		b.Queue(`INSERT INTO theme_bad_opens AS t (theme, version, hour, source, n)
			SELECT $1, $2, $3, x.source, least(x.n, $6) FROM unnest($4::bigint[], $5::int[]) x(source, n) ORDER BY x.source
			ON CONFLICT (theme, version, hour, source) DO UPDATE SET n = least(t.n + excluded.n, $6)`,
			k.theme, k.version, k.hour, srcs, ns, themeSourceBad)
	}
	if err := s.app.DB.SendBatch(ctx, b).Close(); err != nil {
		s.mu.Lock()
		for k, c := range counts {
			if have := s.counts[k]; have != nil {
				have.add(c)
			} else {
				s.counts[k] = c
			}
		}
		s.mu.Unlock()
		return err
	}
	return nil
}

// Run writes the counts every minute until ctx is cancelled, then once more;
// it reads the platform's colour schemes again every minute too.
func (s *ThemeStats) Run(ctx context.Context) {
	if s == nil {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := s.Flush(last); err != nil {
				s.logf("theme stats: last flush: %v", err)
			}
			cancel()
			return
		case <-tick.C:
			if err := s.Flush(ctx); err != nil && ctx.Err() == nil {
				s.logf("theme stats: flush: %v", err)
			}
			// the platform's colour schemes, changed on another server (§17.15)
			if err := s.app.LoadThemePresets(ctx); err != nil && ctx.Err() == nil {
				s.logf("theme presets: %v", err)
			}
		}
	}
}

// themeQuantile estimates a percentile of the first screen's time from its
// buckets, inside the bucket it falls in (the last, open one taken as up to
// 1.5 times its start).
func themeQuantile(hist []int, q float64) int {
	total := 0
	for _, n := range hist {
		total += n
	}
	if total == 0 {
		return 0
	}
	rank, seen := q*float64(total), 0.0
	for i, n := range hist {
		if n == 0 {
			continue
		}
		if seen+float64(n) >= rank {
			lo, hi := 0.0, 0.0
			if i > 0 {
				lo = float64(ThemeMsBuckets[min(i, len(ThemeMsBuckets))-1])
			}
			if i < len(ThemeMsBuckets) {
				hi = float64(ThemeMsBuckets[i])
			} else {
				hi = lo * 1.5
			}
			return int(lo + (hi-lo)*(rank-seen)/float64(n) + 0.5)
		}
		seen += float64(n)
	}
	return 0
}

// ThemeNumbers are a template's counts over some hours: opens, those that
// broke or gave way to classic (Bad), the conversion from the cart to
// checkout, and the first screen's p75.
type ThemeNumbers struct {
	Opens     int `json:"opens"`
	Errors    int `json:"errors"`
	Fallbacks int `json:"fallbacks"`
	Adds      int `json:"adds"`
	Checkouts int `json:"checkouts"`
	P75       int `json:"p75_ms"`
}

// Bad is the opens that broke or gave way to classic: a template that
// throws gives way, so on any but classic the errors are fallbacks too.
func (n ThemeNumbers) Bad() int { return max(n.Errors, n.Fallbacks) }

func (n *ThemeNumbers) addRow(opens, errors, fallbacks, adds, checkouts int, ms []int32, hist []int) []int {
	n.Opens += opens
	n.Errors += errors
	n.Fallbacks += fallbacks
	n.Adds += adds
	n.Checkouts += checkouts
	if len(hist) < len(ThemeMsBuckets)+1 {
		hist = make([]int, len(ThemeMsBuckets)+1)
	}
	for i, v := range ms {
		if i < len(hist) {
			hist[i] += int(v)
		}
	}
	return hist
}

// ThemeDay is a day's numbers (the platform's clock, UTC).
type ThemeDay struct {
	Day string `json:"day"`
	ThemeNumbers
}

// themeWeeks reads each template's numbers over the last 7 days (all its
// versions).
func themeWeeks(ctx context.Context, q Querier) (map[string]ThemeNumbers, error) {
	rows, err := q.Query(ctx, `SELECT theme, opens, errors, fallbacks, adds, checkouts, ms FROM theme_stats_hourly
		WHERE hour >= now() - interval '7 days'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, hists := map[string]ThemeNumbers{}, map[string][]int{}
	for rows.Next() {
		var key string
		var o, e, f, a, c int
		var ms []int32
		if err := rows.Scan(&key, &o, &e, &f, &a, &c, &ms); err != nil {
			return nil, err
		}
		n := out[key]
		hists[key] = n.addRow(o, e, f, a, c, ms, hists[key])
		out[key] = n
	}
	for k, h := range hists {
		n := out[k]
		n.P75 = themeQuantile(h, 0.75)
		out[k] = n
	}
	return out, rows.Err()
}

// themeDays reads a template's numbers by day over the last 7 days, oldest
// first, a day with nothing left out.
func themeDays(ctx context.Context, q Querier, key string) ([]ThemeDay, error) {
	rows, err := q.Query(ctx, `SELECT to_char(hour AT TIME ZONE 'UTC', 'YYYY-MM-DD'), opens, errors, fallbacks, adds, checkouts, ms
		FROM theme_stats_hourly WHERE theme = $1 AND hour >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' - interval '6 days'`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days, hists := map[string]*ThemeDay{}, map[string][]int{}
	for rows.Next() {
		var day string
		var o, e, f, a, c int
		var ms []int32
		if err := rows.Scan(&day, &o, &e, &f, &a, &c, &ms); err != nil {
			return nil, err
		}
		d := days[day]
		if d == nil {
			d = &ThemeDay{Day: day}
			days[day] = d
		}
		hists[day] = d.addRow(o, e, f, a, c, ms, hists[day])
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]ThemeDay, 0, len(days))
	for k, d := range days {
		d.P75 = themeQuantile(hists[k], 0.75)
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out, nil
}

// ---- the watch (worker, every few minutes) ----

// ThemeAlert is what the watch told the platform.
type ThemeAlert struct {
	ID      int64          `json:"id"`
	Theme   string         `json:"theme"`
	Version string         `json:"version"`
	Kind    string         `json:"kind"`
	Hour    time.Time      `json:"hour"`
	Facts   map[string]any `json:"facts"`
	At      time.Time      `json:"at"`
	ReadAt  *time.Time     `json:"read_at"`
}

// Text is the alert in words, for the alert webhook.
func (al ThemeAlert) Text() string {
	f := al.Facts
	name := al.Theme
	if d, ok := builtTheme(al.Theme); ok && d.Name != "" {
		name = d.Name + "（" + al.Theme + "）"
	}
	switch al.Kind {
	case "blocked":
		return fmt.Sprintf("店铺模板 %s %s 自动停用：%d 次打开里 %d 次出错换成了经典（%s），%d 家店退回经典",
			name, al.Version, factInt(f, "opens"), factInt(f, "bad"), share(factInt(f, "bad"), factInt(f, "opens")), factInt(f, "stores"))
	case "few_sources":
		if _, few := f["trial_stores"]; few && factInt(f, "sources") < factInt(f, "need") {
			return fmt.Sprintf("店铺模板 %s %s（试用中，%d 家店）：%d 次打开里 %d 次出错（%s），出错只来自 %d 个网络地址。一家店的设备通常共用一个地址，试用的店又少，所以没有自动停用；可能真的坏了，请尽快看一下，要停就在后台手动停用",
				name, al.Version, factInt(f, "trial_stores"), factInt(f, "opens"), factInt(f, "bad"), share(factInt(f, "bad"), factInt(f, "opens")), factInt(f, "sources"))
		}
		if factInt(f, "sources") >= factInt(f, "need") {
			// enough addresses, but most of it told by few of them
			return fmt.Sprintf("店铺模板 %s %s：%d 次打开里 %d 次出错（%s），但大多来自个别网络地址（每个地址最多算 %d 次，只算 %d 次），可能是伪造的上报：没有自动停用，请看一下",
				name, al.Version, factInt(f, "opens"), factInt(f, "bad"), share(factInt(f, "bad"), factInt(f, "opens")), factInt(f, "each"), factInt(f, "counted"))
		}
		return fmt.Sprintf("店铺模板 %s %s：%d 次打开里 %d 次出错（%s），但出错只来自 %d 个网络地址（不到 %d 个），可能是伪造的上报：没有自动停用，请看一下",
			name, al.Version, factInt(f, "opens"), factInt(f, "bad"), share(factInt(f, "bad"), factInt(f, "opens")), factInt(f, "sources"), factInt(f, "need"))
	case "conversion":
		return fmt.Sprintf("店铺模板 %s 加购后去结算的比例 %s，上周同一小时 %s，低了 %d%%（只提醒，没有停用）",
			name, share(factInt(f, "checkouts"), factInt(f, "adds")), share(factInt(f, "week_checkouts"), factInt(f, "week_adds")), factInt(f, "drop"))
	}
	return al.Kind
}

// themeTrying is how many stores try the template out while it is on trial;
// one listed for every store is at themeWatchSources or more, whoever uses it.
func themeTrying(ctx context.Context, q Querier, key string) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT CASE WHEN t.state = 'trial' THEN (SELECT count(*) FROM theme_trials tt JOIN branches b ON b.id = tt.branch_id
			WHERE tt.theme = t.key AND b.deleted_at IS NULL) ELSE $2 END FROM themes t WHERE t.key = $1`, key, themeWatchSources).Scan(&n)
	return n, err
}

// ThemeWatch is the worker's look at the templates stores show (§9, Q12):
// a template version (any but classic, open to stores) opened at least 200
// times over the hour before and this one so far, more than 1% of them
// broken, is blocked: the stores using it show classic again and are told.
// A template whose guests went from the cart to checkout 30% less in the
// hour before than in the same hour a week before is told to the platform
// only. The alerts go to the alert webhook too.
func (a *App) ThemeWatch(ctx context.Context) (int, error) {
	return a.ThemeWatchAt(ctx, time.Now())
}

// ThemeWatchAt is ThemeWatch with its clock at now (tests).
func (a *App) ThemeWatchAt(ctx context.Context, now time.Time) (int, error) {
	hour := now.UTC().Truncate(time.Hour)
	var blocked []string
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// run again after a deadlock: each template's stores are told once
		// (review 21f1e0c B39-6)
		blocked, n = nil, 0
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('theme_watch'))`).Scan(&mine); err != nil || !mine {
			return err
		}
		type watched struct {
			key, version   string
			opens, e, f    int
			sources        int
			counted        int
			adds, checkout int
		}
		var list []watched
		for _, d := range Themes {
			if d.Key == themeFallback() {
				continue
			}
			w := watched{key: d.Key, version: d.Version}
			err := tx.QueryRow(ctx, `SELECT coalesce(sum(s.opens), 0), coalesce(sum(s.errors), 0), coalesce(sum(s.fallbacks), 0)
				FROM themes t JOIN theme_stats_hourly s ON s.theme = t.key AND s.version = $2
				WHERE t.key = $1 AND t.state IN ('trial', 'listed') AND s.hour >= $3 AND (t.watch_from IS NULL OR s.hour >= t.watch_from)`,
				d.Key, d.Version, hour.Add(-time.Hour)).Scan(&w.opens, &w.e, &w.f)
			if err != nil {
				return err
			}
			// an address that told in both hours is one, and counted so many
			// times over the two
			if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(least(x.n, $4)), 0) FROM (SELECT s.source, sum(s.n) AS n
					FROM themes t JOIN theme_bad_opens s ON s.theme = t.key AND s.version = $2
					WHERE t.key = $1 AND s.hour >= $3 AND (t.watch_from IS NULL OR s.hour >= t.watch_from) GROUP BY s.source) x`,
				d.Key, d.Version, hour.Add(-time.Hour), themeSourceBad).Scan(&w.sources, &w.counted); err != nil {
				return err
			}
			list = append(list, w)
		}
		for _, w := range list {
			bad := max(w.e, w.f)
			if w.opens < themeWatchOpens || bad*100 <= w.opens*themeWatchBadPct {
				continue
			}
			trying, err := themeTrying(ctx, tx, w.key)
			if err != nil {
				return err
			}
			if w.sources < themeWatchSources || w.counted*100 <= w.opens*themeWatchBadPct {
				// broken by the counts, told by too few to believe, or most
				// of it by one: the platform is told and looks, nothing is
				// blocked
				f := map[string]any{"opens": w.opens, "errors": w.e, "fallbacks": w.f, "bad": bad, "sources": w.sources,
					"need": themeWatchSources, "counted": w.counted, "each": themeSourceBad}
				// on trial at a few stores: the devices of a store share its
				// one address, so the line may never be reached though it is
				// broken for all of them (review d70f746 B38…-11)
				if trying < themeWatchSources {
					f["trial_stores"] = trying
				}
				facts, _ := json.Marshal(f)
				tag, err := tx.Exec(ctx, `INSERT INTO theme_alerts (theme, version, kind, hour, facts) VALUES ($1,$2,'few_sources',$3,$4)
					ON CONFLICT (theme, kind, hour) DO NOTHING`, w.key, w.version, hour, facts)
				if err != nil {
					return err
				}
				n += int(tag.RowsAffected())
				continue
			}
			reason := fmt.Sprintf("自动停用：近 1–2 小时 %d 次打开里 %d 次出错，换成了经典（%s，超过 %d%%）", w.opens, bad, share(int64(bad), int64(w.opens)), themeWatchBadPct)
			tag, err := tx.Exec(ctx, `UPDATE themes SET state_before = state, state = 'blocked', blocked_reason = $2, blocked_at = now(),
				blocked_auto = true, updated_at = now() WHERE key = $1 AND state IN ('trial', 'listed')`, w.key, reason)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			stores, err := themeStores(ctx, tx, w.key)
			if err != nil {
				return err
			}
			facts, _ := json.Marshal(map[string]any{"opens": w.opens, "errors": w.e, "fallbacks": w.f, "bad": bad, "stores": len(stores)})
			if _, err := tx.Exec(ctx, `INSERT INTO theme_alerts (theme, version, kind, hour, facts) VALUES ($1,$2,'blocked',$3,$4)
				ON CONFLICT (theme, kind, hour) DO NOTHING`, w.key, w.version, hour, facts); err != nil {
				return err
			}
			blocked = append(blocked, w.key)
			n++
		}
		// the addresses of the hours watched, no longer
		if _, err := tx.Exec(ctx, `DELETE FROM theme_bad_opens WHERE hour < $1`, hour.Add(-time.Hour)); err != nil {
			return err
		}
		// the cart to checkout, the hour before against the same hour a week before
		prev := hour.Add(-time.Hour)
		rows, err := tx.Query(ctx, `SELECT t.key,
				coalesce(sum(s.adds) FILTER (WHERE s.hour = $1), 0), coalesce(sum(s.checkouts) FILTER (WHERE s.hour = $1), 0),
				coalesce(sum(s.adds) FILTER (WHERE s.hour = $2), 0), coalesce(sum(s.checkouts) FILTER (WHERE s.hour = $2), 0)
			FROM themes t JOIN theme_stats_hourly s ON s.theme = t.key AND s.hour IN ($1, $2)
			WHERE t.state <> 'blocked' GROUP BY t.key`, prev, prev.Add(-7*24*time.Hour))
		if err != nil {
			return err
		}
		type conv struct {
			key          string
			a, c, wa, wc int
		}
		var convs []conv
		for rows.Next() {
			var c conv
			if err := rows.Scan(&c.key, &c.a, &c.c, &c.wa, &c.wc); err != nil {
				rows.Close()
				return err
			}
			convs = append(convs, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range convs {
			if c.a < themeConversionAdds || c.wa < themeConversionAdds || c.wc == 0 {
				continue
			}
			// now c/a against wc/wa: dropped by more than 30% when c*wa*100 < wc*a*70
			if int64(c.c)*int64(c.wa)*100 >= int64(c.wc)*int64(c.a)*(100-themeConversionDrop) {
				continue
			}
			drop := 100 - int(int64(c.c)*int64(c.wa)*100/(int64(c.wc)*int64(c.a)))
			version := ""
			if d, ok := builtTheme(c.key); ok {
				version = d.Version
			}
			facts, _ := json.Marshal(map[string]any{"adds": c.a, "checkouts": c.c, "week_adds": c.wa, "week_checkouts": c.wc, "drop": drop})
			tag, err := tx.Exec(ctx, `INSERT INTO theme_alerts (theme, version, kind, hour, facts) VALUES ($1,$2,'conversion',$3,$4)
				ON CONFLICT (theme, kind, hour) DO NOTHING`, c.key, version, prev, facts)
			if err != nil {
				return err
			}
			n += int(tag.RowsAffected())
		}
		_, err = tx.Exec(ctx, `DELETE FROM theme_alerts WHERE at < now() - interval '90 days'`)
		return err
	})
	if err != nil {
		return n, err
	}
	for _, key := range blocked {
		a.tellThemeStores(ctx, key, true)
	}
	a.sendThemeAlerts(ctx)
	return n, nil
}

// themeStores are the stores whose own look or one of whose brands' looks
// is published with a template that is open to them, or was until it was
// blocked: listed, or on trial with them. A store whose trial the platform
// ended shows classic either way and is told nothing (it was told its
// guests saw its look again; review 21f1e0c B39-7).
func themeStores(ctx context.Context, q Querier, key string) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT st.branch_id FROM store_themes st JOIN branches b ON b.id = st.branch_id
			JOIN themes t ON t.key = $1, LATERAL (SELECT CASE WHEN t.state = 'blocked' THEN t.state_before ELSE t.state END AS was) w
		WHERE st.published->>'theme' = $1 AND b.deleted_at IS NULL
			AND (w.was = 'listed' OR (w.was = 'trial' AND EXISTS (SELECT 1 FROM theme_trials tt WHERE tt.theme = $1 AND tt.branch_id = st.branch_id)))
		ORDER BY 1`, key)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// tellThemeStores tells the owners of the stores using a template, in the
// platform's messages, that it was blocked (their page shows classic, their
// look is kept) or is back.
func (a *App) tellThemeStores(ctx context.Context, key string, blocked bool) {
	stores, err := themeStores(ctx, a.DB, key)
	if err != nil {
		log.Printf("theme %s: the stores to tell: %v", key, err)
		return
	}
	name := key
	if d, ok := builtTheme(key); ok && d.Name != "" {
		name = d.Name
	}
	text := fmt.Sprintf("店铺页模板「%s」平台恢复了，顾客又能看到你设置的样子。", name)
	if blocked {
		text = fmt.Sprintf("店铺页模板「%s」出了问题，平台暂时停用了，顾客现在看到的是经典外卖，照样能下单。你的设置都留着，平台恢复以后自动回来；也可以在“店铺装修 › 模板”换一个。", name)
	}
	for _, b := range stores {
		if err := a.sendPlatformNote(ctx, b, text); err != nil {
			log.Printf("theme %s: tell store %d: %v", key, b, err)
		}
	}
}

// sendThemeAlerts posts the alerts not yet sent to the alert webhook (tried
// again at the next look until it answers).
func (a *App) sendThemeAlerts(ctx context.Context) {
	url := a.walletAlertURL()
	if url == "" {
		return
	}
	list, err := a.themeAlerts(ctx, `sent_at IS NULL`, 20)
	if err != nil {
		log.Printf("theme alerts: %v", err)
		return
	}
	for _, al := range list {
		var mine bool
		if err := a.DB.QueryRow(ctx, `UPDATE theme_alerts SET sent_at = now() WHERE id = $1 AND sent_at IS NULL RETURNING true`, al.ID).Scan(&mine); err != nil || !mine {
			continue
		}
		text := "河马点餐 店铺模板告警：" + al.Text()
		body, _ := json.Marshal(map[string]any{"text": text, "content": text, "theme_alert": al})
		ok := false
		if req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body)); err == nil {
			req.Header.Set("Content-Type", "application/json")
			if res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req); err == nil {
				res.Body.Close()
				ok = res.StatusCode < 300
			}
		}
		if !ok {
			if _, err := a.DB.Exec(ctx, `UPDATE theme_alerts SET sent_at = NULL WHERE id = $1`, al.ID); err != nil {
				log.Printf("theme alert %d: %v", al.ID, err)
			}
		}
	}
}

func (a *App) themeAlerts(ctx context.Context, where string, limit int, args ...any) ([]ThemeAlert, error) {
	return a.themeAlertsBy(ctx, where, `at DESC, id DESC`, limit, args...)
}

func (a *App) themeAlertsBy(ctx context.Context, where, order string, limit int, args ...any) ([]ThemeAlert, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, theme, version, kind, hour, facts, at, read_at FROM theme_alerts
		WHERE `+where+fmt.Sprintf(` ORDER BY %s LIMIT %d`, order, limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ThemeAlert{}
	for rows.Next() {
		var al ThemeAlert
		if err := rows.Scan(&al.ID, &al.Theme, &al.Version, &al.Kind, &al.Hour, &al.Facts, &al.At, &al.ReadAt); err != nil {
			return nil, err
		}
		out = append(out, al)
	}
	return out, rows.Err()
}

// AdminThemeAlerts are the watch's alerts of the last 30 days, the unread
// first.
func (a *App) AdminThemeAlerts(ctx context.Context) ([]ThemeAlert, error) {
	// the unread first, before the 50 are cut: an older one not read was
	// cut away by 50 newer ones (review 21f1e0c B39-12)
	return a.themeAlertsBy(ctx, `at >= now() - interval '30 days'`, `read_at IS NOT NULL, at DESC, id DESC`, 50)
}

// ReadThemeAlert marks an alert read (知道了).
func (a *App) ReadThemeAlert(ctx context.Context, actor AdminActor, id int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE theme_alerts SET read_at = coalesce(read_at, now()), read_by = coalesce(read_by, $2) WHERE id = $1`, id, nullID(actor.ID))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
