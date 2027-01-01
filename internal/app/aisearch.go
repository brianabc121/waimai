package app

// AI 搜索第一批“看得见” (docs/GEO_DESIGN.md §5): which AI assistant a
// customer came from (the order's came_ai, the visits counted by the day),
// which crawlers read the pages, and what the back offices show of it.
// Only numbers by the day are kept: no address, no IP, nobody (the day's
// addresses stay in memory, to count a visit to a store once each). The crawler
// gets the same page as everybody else; knowing it is only for counting.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// AISources are the AI assistants a visit or an order is counted by, in the
// order the back offices show them; other_ai is Meta AI, Grok, Mistral and
// the like.
var AISources = []string{"chatgpt", "perplexity", "gemini", "copilot", "claude", "deepseek", "doubao", "yuanbao", "kimi", "other_ai"}

// aiHosts are the sites of the AI assistants: the host itself or one under
// it (www.perplexity.ai). web/src/cameFrom.ts has the same list.
var aiHosts = []struct{ host, ai string }{
	{"chatgpt.com", "chatgpt"}, {"chat.openai.com", "chatgpt"},
	{"perplexity.ai", "perplexity"},
	{"gemini.google.com", "gemini"}, {"bard.google.com", "gemini"},
	{"copilot.microsoft.com", "copilot"},
	{"claude.ai", "claude"},
	{"chat.deepseek.com", "deepseek"},
	{"doubao.com", "doubao"},
	{"yuanbao.tencent.com", "yuanbao"},
	{"kimi.com", "kimi"}, {"kimi.moonshot.cn", "kimi"},
	{"meta.ai", "other_ai"}, {"grok.com", "other_ai"}, {"chat.mistral.ai", "other_ai"},
}

// aiSourceNames are utm_source values that are not a host: ChatGPT writes
// utm_source=chatgpt.com, others their name.
var aiSourceNames = map[string]string{
	"chatgpt": "chatgpt", "openai": "chatgpt", "perplexity": "perplexity", "gemini": "gemini", "copilot": "copilot",
	"bing_copilot": "copilot", "claude": "claude", "deepseek": "deepseek", "doubao": "doubao", "yuanbao": "yuanbao",
	"kimi": "kimi", "meta_ai": "other_ai", "grok": "other_ai", "mistral": "other_ai",
}

func aiOfHost(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, h := range aiHosts {
		if host == h.host || strings.HasSuffix(host, "."+h.host) {
			return h.ai
		}
	}
	return ""
}

// AIFrom is the AI assistant a visit came from, by its utm_source and then
// its Referer; "" when it did not come from one. A link of the store's
// Google Business Profile (utm_medium=gbp) is never an AI's.
func AIFrom(q url.Values, referer string) string {
	if m := strings.ToLower(q.Get("utm_medium")); m == "gbp" || m == "organic_gbp" {
		return ""
	}
	if src := strings.ToLower(strings.TrimSpace(q.Get("utm_source"))); src != "" {
		if ai := aiSourceNames[src]; ai != "" {
			return ai
		}
		if ai := aiOfHost(src); ai != "" {
			return ai
		}
	}
	if referer == "" {
		return ""
	}
	u, err := url.Parse(referer)
	if err != nil {
		return ""
	}
	return aiOfHost(u.Hostname())
}

// cameAI is what the page said of the AI an order's customer came from, or
// "" when it is not one of them.
func cameAI(s string) string {
	if slices.Contains(AISources, s) {
		return s
	}
	return ""
}

// GeoBot is a crawler known by the name in its User-Agent. Class: index
// (search engines and AI search: whether we can be found and quoted), user
// (an AI opening a page for someone asking it right now), training.
type GeoBot struct {
	Name  string `json:"name"`
	Class string `json:"class"`
}

// GeoBots are the crawlers counted, in the order the back office shows
// them (§5.2). Google-Extended and Applebot-Extended are only names in
// robots.txt: they never read a page, so they are not here.
var GeoBots = []GeoBot{
	{"Googlebot", "index"}, {"Bingbot", "index"}, {"OAI-SearchBot", "index"}, {"PerplexityBot", "index"},
	{"Claude-SearchBot", "index"}, {"Applebot", "index"}, {"DuckDuckBot", "index"},
	{"ChatGPT-User", "user"}, {"Claude-User", "user"}, {"Perplexity-User", "user"}, {"DuckAssistBot", "user"},
	{"MistralAI-User", "user"},
	{"GPTBot", "training"}, {"ClaudeBot", "training"}, {"CCBot", "training"}, {"Bytespider", "training"},
	{"meta-externalagent", "training"}, {"Amazonbot", "training"},
}

// geoWatched are the crawlers that should come every week (§5.2): when one
// has not for 7 days, something (a CDN, a firewall) may be keeping it off.
var geoWatched = []string{"OAI-SearchBot", "PerplexityBot", "Claude-SearchBot", "Bingbot"}

// BotOf is the crawler a User-Agent names, or nil. The name may be forged:
// the back office says so.
func BotOf(ua string) *GeoBot {
	if ua == "" {
		return nil
	}
	low := strings.ToLower(ua)
	for i := range GeoBots {
		if strings.Contains(low, strings.ToLower(GeoBots[i].Name)) {
			return &GeoBots[i]
		}
	}
	return nil
}

// ---- counting ----

type geoVisitKey struct {
	day, ai, kind string
	brand         int64
}

type geoBotKey struct {
	day, bot, class, kind string
	brand                 int64
	status                int
}

type geoBotCell struct {
	n    int64
	last time.Time
}

// GeoTally counts, in memory, the AI visits and the crawlers' reads of one
// api process and writes them every minute; nothing is written on the
// request path, and what cannot be written is dropped. A nil GeoTally
// counts nothing.
type GeoTally struct {
	app    *App
	logf   func(string, ...any)
	mu     sync.Mutex
	visits map[geoVisitKey]int64
	bots   map[geoBotKey]*geoBotCell
	now    func() time.Time
	// trusted are the addresses each AI reading for someone publishes
	// (geoBotLists); a store's count takes a read only from one of them
	trusted map[string][]netip.Prefix
	// local: this machine is trusted as every AI (the browser tests)
	local bool
	// the day's counting for stores: the addresses a visit came from, how
	// many each store got (docs/SECURITY_REVIEW_NEW_MODULES.md R34)
	day      string
	seen     map[string]struct{}
	brandDay map[string]int
}

func (a *App) NewGeoTally(logf func(string, ...any)) *GeoTally {
	return &GeoTally{app: a, logf: logf, visits: map[geoVisitKey]int64{}, bots: map[geoBotKey]*geoBotCell{}, now: time.Now,
		trusted: map[string][]netip.Prefix{}, seen: map[string]struct{}{}, brandDay: map[string]int{}}
}

// geoBotLists are where the AIs that read a page for someone publish the
// addresses they read from. The name in a User-Agent is anyone's to write:
// a store's "AI 助手来过" counts a read only from one of these addresses,
// and an AI without a list is counted for the platform only (R34). So do
// the search engines: theirs read the plaza's lists without a limit
// (SearchEngine).
var geoBotLists = map[string]string{
	"Googlebot":       "https://developers.google.com/static/crawling/ipranges/common-crawlers.json",
	"Bingbot":         "https://www.bing.com/toolbox/bingbot.json",
	"Applebot":        "https://search.developer.apple.com/applebot.json",
	"DuckDuckBot":     "https://duckduckgo.com/duckduckbot.json",
	"ChatGPT-User":    "https://openai.com/chatgpt-user.json",
	"Claude-User":     "https://claude.com/crawling/bots.json",
	"Perplexity-User": "https://www.perplexity.ai/perplexity-user.json",
	"DuckAssistBot":   "https://duckduckgo.com/duckassistbot.json",
	"MistralAI-User":  "https://mistral.ai/mistralai-user-ips.json",
}

// geoListsRetry: how soon a list never read yet is tried again (review
// 5b80f72 B23-10); a variable for the tests
var geoListsRetry = 5 * time.Minute

// geoListsRetryMax: the longest a list still missing waits to be tried
// again.
var geoListsRetryMax = time.Hour

const (
	// geoListsEvery: how often the lists are read again
	geoListsEvery = 24 * time.Hour
	// geoBrandDayMax: what a store's page counts a day at most, of reads and
	// of visits each; geoSeenMax the addresses kept for the day
	geoBrandDayMax = 500
	geoSeenMax     = 200000
)

// Trust sets the addresses an AI reads from, as prefixes (203.0.113.0/24).
func (g *GeoTally) Trust(bot string, prefixes ...string) error {
	list := make([]netip.Prefix, 0, len(prefixes))
	for _, p := range prefixes {
		x, err := netip.ParsePrefix(strings.TrimSpace(p))
		if err != nil {
			return err
		}
		list = append(list, x.Masked())
	}
	g.mu.Lock()
	g.trusted[bot] = list
	g.mu.Unlock()
	return nil
}

// TrustLocal takes this machine's requests named as an AI reader for the
// AI's (GEO_TRUST_LOCAL, the browser tests only).
func (g *GeoTally) TrustLocal() {
	g.mu.Lock()
	g.local = true
	g.mu.Unlock()
}

// trustedIP says ip is one the bot publishes; under g.mu.
func (g *GeoTally) trustedIP(bot, ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	if g.local && a.IsLoopback() {
		return true
	}
	for _, p := range g.trusted[bot] {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// SearchEngine says a request is a search engine's crawler: by its name, and
// from an address it publishes.
func (g *GeoTally) SearchEngine(ua, ip string) bool {
	if g == nil {
		return false
	}
	bot := BotOf(ua)
	if bot == nil || bot.Class != "index" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.trustedIP(bot.Name, ip)
}

// forBrand says a read or a visit counts for the store's page: under the
// day's most, and, once, each address a day (once ""); under g.mu.
func (g *GeoTally) forBrand(day, what string, brand int64, once string) bool {
	if g.day != day {
		g.day, g.seen, g.brandDay = day, map[string]struct{}{}, map[string]int{}
	}
	bk := what + "\x00" + strconv.FormatInt(brand, 10)
	if g.brandDay[bk] >= geoBrandDayMax {
		return false
	}
	if once != "" {
		k := bk + "\x00" + once
		if _, ok := g.seen[k]; ok || len(g.seen) >= geoSeenMax {
			return false
		}
		g.seen[k] = struct{}{}
	}
	g.brandDay[bk]++
	return true
}

// readLists reads the addresses the AIs publish; a list that cannot be read
// keeps the one read before. It says whether each AI has a list now.
func (g *GeoTally) readLists(ctx context.Context) bool {
	return len(g.readListsOf(ctx, nil)) == 0
}

// readListsOf reads the lists of these AIs, of all of them when none is
// named, and says which AIs still have no list.
func (g *GeoTally) readListsOf(ctx context.Context, only []string) []string {
	// the addresses are ours, not anyone's to give: the ordinary client
	c := &http.Client{Timeout: 20 * time.Second}
	defer c.CloseIdleConnections()
	for bot, u := range geoBotLists {
		if len(only) > 0 && !slices.Contains(only, bot) {
			continue
		}
		list, err := readGeoList(ctx, c, u)
		if err == nil && len(list) == 0 {
			err = errors.New("no addresses")
		}
		if err != nil {
			g.logf("geo: the addresses of %s: %v", bot, err)
			continue
		}
		if err := g.Trust(bot, list...); err != nil {
			g.logf("geo: the addresses of %s: %v", bot, err)
		}
	}
	// each has a list, this time's or one read before
	g.mu.Lock()
	defer g.mu.Unlock()
	var none []string
	for bot := range geoBotLists {
		if len(g.trusted[bot]) == 0 {
			none = append(none, bot)
		}
	}
	slices.Sort(none)
	return none
}

// readListsTillHad reads the lists, and again until each was read once: a
// start while one service is down does not leave the stores without their
// AI readers for a day. Only the lists still missing are asked for again,
// and each time after twice as long, up to geoListsRetryMax: one publisher
// that moved its list away is not every publisher asked every five
// minutes for as long as the server runs (review 21f1e0c B22b…B27-8).
func (g *GeoTally) readListsTillHad(ctx context.Context) {
	none := g.readListsOf(ctx, nil)
	for wait := geoListsRetry; len(none) > 0; wait = min(wait*2, max(geoListsRetryMax, geoListsRetry)) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		none = g.readListsOf(ctx, none)
	}
}

// readGeoList reads a list in the form the search engines use:
// {"prefixes": [{"ipv4Prefix": "…"}, {"ipv6Prefix": "…"}]}.
func readGeoList(ctx context.Context, c *http.Client, u string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var doc struct {
		Prefixes []struct {
			V4 string `json:"ipv4Prefix"`
			V6 string `json:"ipv6Prefix"`
		} `json:"prefixes"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range doc.Prefixes {
		for _, x := range []string{p.V4, p.V6} {
			if _, err := netip.ParsePrefix(x); err == nil {
				out = append(out, x)
			}
		}
	}
	return out, nil
}

// geoFlush is how often the counts are written.
const geoFlush = time.Minute

// NotePage counts a public page answered with status: a crawler's read, or
// a visit an AI assistant sent (a person's GET, not a crawler's). kind and
// brandID are the page's (PageHead.Kind, BrandID); rawURI is the address
// asked for, with its query; ip the address that asked.
func (g *GeoTally) NotePage(method, kind string, brandID int64, status int, ua, referer, rawURI, ip string) {
	if g == nil {
		return
	}
	if kind == "" {
		kind = "other"
	}
	if bot := BotOf(ua); bot != nil {
		g.noteBot(bot, kind, brandID, status, ip)
		return
	}
	if method != "GET" || status != 200 {
		return
	}
	var q url.Values
	if i := strings.IndexByte(rawURI, '?'); i >= 0 {
		q, _ = url.ParseQuery(rawURI[i+1:])
	}
	ai := AIFrom(q, referer)
	if ai == "" {
		return
	}
	k := geoVisitKey{day: g.now().UTC().Format(time.DateOnly), ai: ai, kind: kind, brand: brandID}
	g.mu.Lock()
	defer g.mu.Unlock()
	// a store's: once an address a day from each AI, so many a day at most;
	// the link of an AI is anyone's to copy (R34)
	if brandID != 0 && !g.forBrand(k.day, "visit", brandID, ai+"\x00"+ip) {
		return
	}
	g.visits[k]++
}

// NoteCrawl counts a crawler's read of robots.txt or a sitemap (kind).
func (g *GeoTally) NoteCrawl(kind string, status int, ua string) {
	if g == nil {
		return
	}
	if bot := BotOf(ua); bot != nil {
		g.noteBot(bot, kind, 0, status, "")
	}
}

func (g *GeoTally) noteBot(bot *GeoBot, kind string, brandID int64, status int, ip string) {
	now := g.now()
	day := now.UTC().Format(time.DateOnly)
	g.mu.Lock()
	defer g.mu.Unlock()
	// the store is kept for the AIs reading for someone (the store's "AI 助手来过"),
	// from the addresses the AI publishes and so many a day at most (R34)
	if bot.Class != "user" || brandID != 0 && (!g.trustedIP(bot.Name, ip) || !g.forBrand(day, "read", brandID, "")) {
		brandID = 0
	}
	k := geoBotKey{day: day, bot: bot.Name, class: bot.Class, kind: kind, brand: brandID, status: status}
	c := g.bots[k]
	if c == nil {
		c = &geoBotCell{}
		g.bots[k] = c
	}
	c.n++
	c.last = now
}

// Flush writes what was counted since the last flush; a day's row gets the
// later parts added to it.
func (g *GeoTally) Flush(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	visits, bots := g.visits, g.bots
	g.visits, g.bots = map[geoVisitKey]int64{}, map[geoBotKey]*geoBotCell{}
	g.mu.Unlock()
	if len(visits) == 0 && len(bots) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for k, n := range visits {
		b.Queue(`INSERT INTO geo_visits AS t (day, ai, kind, brand_id, n) VALUES ($1::date, $2, $3, $4, $5)
			ON CONFLICT (day, ai, kind, brand_id) DO UPDATE SET n = t.n + excluded.n`, k.day, k.ai, k.kind, k.brand, n)
	}
	for k, c := range bots {
		b.Queue(`INSERT INTO geo_bot_hits AS t (day, bot, class, kind, brand_id, status, n, last_at)
			VALUES ($1::date, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (day, bot, kind, brand_id, status) DO UPDATE SET n = t.n + excluded.n,
				last_at = greatest(t.last_at, excluded.last_at)`, k.day, k.bot, k.class, k.kind, k.brand, k.status, c.n, c.last)
	}
	return g.app.DB.SendBatch(ctx, b).Close()
}

// Run flushes every minute until ctx is cancelled, then once more.
func (g *GeoTally) Run(ctx context.Context) {
	if g == nil {
		return
	}
	tick := time.NewTicker(geoFlush)
	defer tick.Stop()
	lists := time.NewTicker(geoListsEvery)
	defer lists.Stop()
	go g.readListsTillHad(ctx)
	for {
		select {
		case <-lists.C:
			go g.readLists(ctx)
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := g.Flush(last); err != nil {
				g.logf("geo: last flush: %v", err)
			}
			cancel()
			return
		case <-tick.C:
			if err := g.Flush(ctx); err != nil && ctx.Err() == nil {
				g.logf("geo: flush: %v", err)
			}
		}
	}
}

// geoCleanup forgets the counts after a little more than a year.
var geoCleanup = []string{
	`DELETE FROM geo_visits WHERE day < current_date - 400`,
	`DELETE FROM geo_bot_hits WHERE day < current_date - 400`,
}

// ---- what the platform sees (§10) ----

// GeoBotRow is a crawler's line in the platform's "AI 搜索" tab.
type GeoBotRow struct {
	Bot   string `json:"bot"`
	Class string `json:"class"`
	Week  int64  `json:"week"`
	Month int64  `json:"month"`
	// LastAt is its last read in the last 90 days
	LastAt *time.Time `json:"last_at"`
	// Kinds are the sorts of page it read most in 30 days
	Kinds []string `json:"kinds"`
	// Non200 is the share, in percent, of its reads in 30 days answered
	// with another status (a 301, a 404 …); Blocked of those in 7 days
	// answered 403, 429 or 5xx.
	Non200  int `json:"non200"`
	Blocked int `json:"blocked"`
}

// GeoSource is an AI assistant's line: the visits it sent and the orders
// of the customers it sent, in 30 days.
type GeoSource struct {
	AI     string `json:"ai"`
	Visits int64  `json:"visits"`
	Orders int64  `json:"orders"`
	// Kind is the sort of page its visits landed on most
	Kind string `json:"kind,omitempty"`
}

// GeoDay is a day's count.
type GeoDay struct {
	Day string `json:"day"`
	N   int64  `json:"n"`
}

// GeoAlert is a line at the top of the tab: a watched crawler that has not
// come in 7 days ("missing"), or one too many of whose reads were refused
// ("blocked", Share in percent).
type GeoAlert struct {
	Kind  string `json:"kind"`
	Bot   string `json:"bot"`
	Share int    `json:"share,omitempty"`
}

// GeoStatus is the platform's "AI 搜索" tab.
type GeoStatus struct {
	// Since is when the counting started; Watching once a week of it is
	// there, and the alerts are given.
	Since    time.Time   `json:"since"`
	Watching bool        `json:"watching"`
	NoIndex  bool        `json:"noindex"`
	Bots     []GeoBotRow `json:"bots"`
	Alerts   []GeoAlert  `json:"alerts"`
	// UserDays are the last 14 days' reads of the AIs reading for someone
	UserDays []GeoDay    `json:"user_days"`
	Sources  []GeoSource `json:"sources"`
	// Signal is the Content-Signal line of robots.txt (§5.5)
	Signal string `json:"signal"`
}

// geoAlertMin: a crawler with fewer reads than this in 7 days is not
// alerted on for refusals (a few 404s are not a block).
const geoAlertMin = 20

func geoDay(t time.Time, back int) string {
	return t.UTC().AddDate(0, 0, -back).Format(time.DateOnly)
}

// GeoStatus is what the platform's "AI 搜索" tab shows.
func (a *App) GeoStatus(ctx context.Context) (*GeoStatus, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := &GeoStatus{NoIndex: a.SiteNoIndex(), Bots: []GeoBotRow{}, Alerts: []GeoAlert{}, UserDays: []GeoDay{}, Sources: []GeoSource{},
		Signal: contentSignal(rules)}
	if err := a.DB.QueryRow(ctx, `SELECT since FROM geo_state`).Scan(&out.Since); err != nil {
		if err != pgx.ErrNoRows {
			return nil, err
		}
		out.Since = now
	}
	out.Watching = now.Sub(out.Since) >= 7*24*time.Hour

	week, month, quarter := geoDay(now, 6), geoDay(now, 29), geoDay(now, 89)
	rows, err := a.DB.Query(ctx, `SELECT bot,
			coalesce(sum(n) FILTER (WHERE day >= $1::date), 0),
			coalesce(sum(n) FILTER (WHERE day >= $2::date), 0),
			max(last_at),
			coalesce(sum(n) FILTER (WHERE day >= $2::date AND status <> 200), 0),
			coalesce(sum(n) FILTER (WHERE day >= $1::date AND (status IN (403, 429) OR status >= 500)), 0)
		FROM geo_bot_hits WHERE day >= $3::date GROUP BY bot`, week, month, quarter)
	if err != nil {
		return nil, err
	}
	seen := map[string]*GeoBotRow{}
	for rows.Next() {
		r := &GeoBotRow{Kinds: []string{}}
		var non200, blocked int64
		if err := rows.Scan(&r.Bot, &r.Week, &r.Month, &r.LastAt, &non200, &blocked); err != nil {
			rows.Close()
			return nil, err
		}
		if r.Month > 0 {
			r.Non200 = int((non200*100 + r.Month/2) / r.Month)
		}
		if r.Week > 0 {
			r.Blocked = int((blocked*100 + r.Week/2) / r.Week)
		}
		if r.Week >= geoAlertMin && blocked*10 > r.Week {
			out.Alerts = append(out.Alerts, GeoAlert{Kind: "blocked", Bot: r.Bot, Share: r.Blocked})
		}
		seen[r.Bot] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT bot, kind FROM geo_bot_hits WHERE day >= $1::date
		GROUP BY bot, kind ORDER BY bot, sum(n) DESC, kind`, month)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var bot, kind string
		if err := rows.Scan(&bot, &kind); err != nil {
			rows.Close()
			return nil, err
		}
		if r := seen[bot]; r != nil && len(r.Kinds) < 2 {
			r.Kinds = append(r.Kinds, kind)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// every search and reading crawler, also one that never came; a
	// training crawler once it came
	for _, b := range GeoBots {
		r := seen[b.Name]
		if r == nil {
			if b.Class == "training" {
				continue
			}
			r = &GeoBotRow{Bot: b.Name, Kinds: []string{}}
		}
		r.Class = b.Class
		out.Bots = append(out.Bots, *r)
	}
	if out.Watching && !out.NoIndex {
		for _, name := range geoWatched {
			// the AI search crawlers are kept off by the platform's own switch
			if name != "Bingbot" && !rules.AISearch {
				continue
			}
			if r := seen[name]; r == nil || r.Week == 0 {
				out.Alerts = append(out.Alerts, GeoAlert{Kind: "missing", Bot: name})
			}
		}
	}

	// the AIs reading for someone, day by day
	days := map[string]int64{}
	rows, err = a.DB.Query(ctx, `SELECT day::text, sum(n) FROM geo_bot_hits WHERE class = 'user' AND day >= $1::date GROUP BY day`, geoDay(now, 13))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d string
		var n int64
		if err := rows.Scan(&d, &n); err != nil {
			rows.Close()
			return nil, err
		}
		days[d] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := 13; i >= 0; i-- {
		d := geoDay(now, i)
		out.UserDays = append(out.UserDays, GeoDay{Day: d, N: days[d]})
	}

	// the AIs the customers came from
	src := map[string]*GeoSource{}
	rows, err = a.DB.Query(ctx, `SELECT ai, kind, sum(n) FROM geo_visits WHERE day >= $1::date
		GROUP BY ai, kind ORDER BY ai, sum(n) DESC, kind`, month)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ai, kind string
		var n int64
		if err := rows.Scan(&ai, &kind, &n); err != nil {
			rows.Close()
			return nil, err
		}
		s := src[ai]
		if s == nil {
			s = &GeoSource{AI: ai, Kind: kind}
			src[ai] = s
		}
		s.Visits += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT came_ai, count(*) FROM orders WHERE came_from = 'ai' AND created_at > now() - $1::interval
		GROUP BY came_ai`, seoSince.String())
	if err != nil {
		return nil, err
	}
	if err := geoOrders(rows, src); err != nil {
		return nil, err
	}
	out.Sources = geoSources(src)
	return out, nil
}

// geoOrders adds the orders by came_ai; an AI not named is counted as other_ai.
func geoOrders(rows pgx.Rows, src map[string]*GeoSource) error {
	defer rows.Close()
	for rows.Next() {
		var ai string
		var n int64
		if err := rows.Scan(&ai, &n); err != nil {
			return err
		}
		if ai == "" {
			ai = "other_ai"
		}
		s := src[ai]
		if s == nil {
			s = &GeoSource{AI: ai}
			src[ai] = s
		}
		s.Orders += n
	}
	return rows.Err()
}

// geoSources are the AIs with visits or orders, most visits first.
func geoSources(src map[string]*GeoSource) []GeoSource {
	out := []GeoSource{}
	for _, s := range src {
		out = append(out, *s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Visits != out[j].Visits {
			return out[i].Visits > out[j].Visits
		}
		if out[i].Orders != out[j].Orders {
			return out[i].Orders > out[j].Orders
		}
		return slices.Index(AISources, out[i].AI) < slices.Index(AISources, out[j].AI)
	})
	return out
}

// contentSignal is the line robots.txt says what the pages may be used for
// with (§5.5): search, an AI's answer (follows "AI 搜索"), training an AI
// (follows "AI 训练").
func contentSignal(r SEORules) string {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	return "Content-Signal: search=yes, ai-input=" + yes(r.AISearch) + ", ai-train=" + yes(r.AITraining)
}

// ---- what the store sees (§9.3) ----

// MerchantGeo is the "AI 助手来过" card of a brand: in 30 days, how often an
// AI opened its page for someone asking it (by AI crawler), how many
// visits and orders came from an AI (by AI).
type MerchantGeo struct {
	Reads   int64            `json:"reads"`
	ReadsBy map[string]int64 `json:"reads_by"`
	Visits  int64            `json:"visits"`
	Orders  int64            `json:"orders"`
	Sources []GeoSource      `json:"sources"`
}

func (a *App) merchantGeo(ctx context.Context, branchID, brandID int64) (*MerchantGeo, error) {
	out := &MerchantGeo{ReadsBy: map[string]int64{}, Sources: []GeoSource{}}
	month := geoDay(time.Now(), 29)
	rows, err := a.DB.Query(ctx, `SELECT bot, sum(n) FROM geo_bot_hits
		WHERE brand_id = $1 AND class = 'user' AND day >= $2::date GROUP BY bot`, brandID, month)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var bot string
		var n int64
		if err := rows.Scan(&bot, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.ReadsBy[bot] = n
		out.Reads += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	src := map[string]*GeoSource{}
	rows, err = a.DB.Query(ctx, `SELECT ai, sum(n) FROM geo_visits WHERE brand_id = $1 AND day >= $2::date GROUP BY ai`, brandID, month)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ai string
		var n int64
		if err := rows.Scan(&ai, &n); err != nil {
			rows.Close()
			return nil, err
		}
		src[ai] = &GeoSource{AI: ai, Visits: n}
		out.Visits += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// an order of the main brand may name no brand
	rows, err = a.DB.Query(ctx, `SELECT came_ai, count(*) FROM orders
		WHERE branch_id=$1 AND coalesce(brand_id, (SELECT id FROM brands WHERE branch_id=$1 AND is_main)) = $2
			AND created_at > now() - $3::interval AND came_from = 'ai' GROUP BY came_ai`, branchID, brandID, seoSince.String())
	if err != nil {
		return nil, err
	}
	if err := geoOrders(rows, src); err != nil {
		return nil, err
	}
	out.Sources = geoSources(src)
	for _, s := range out.Sources {
		out.Orders += s.Orders
	}
	return out, nil
}
