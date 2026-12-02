package app

// The platform's settings for search engines (docs/SEO_DESIGN.md §13.2): how
// many open stores or jobs a city needs before its page is listed, the AI
// crawlers, the codes Google and Bing check the site by, the IndexNow key,
// and the switch that keeps the whole site out at once.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// SEORules are the platform's settings for search engines.
type SEORules struct {
	// CityStores: a city's page (and a city × kind of store) is listed once
	// it has this many open stores (Q5).
	CityStores int `json:"city_stores"`
	// JobsCity: a city's jobs page (and a city × kind of job) is listed once
	// it has this many open jobs (§8.9).
	JobsCity int `json:"jobs_city"`
	// MarketCity: a city's second-hand page (and a city × kind) is listed
	// once this many things are for sale there (§8.6).
	MarketCity int `json:"market_city"`
	// What customers write (§8.5): listings, the plaza and its posts, and
	// people's pages, each kept out at once when off.
	IndexMarket bool `json:"index_market"`
	IndexPlaza  bool `json:"index_plaza"`
	IndexPeople bool `json:"index_people"`
	// AI crawlers (§9.5): those that read a page to answer someone now, and
	// those that read for training. Both allowed by default.
	AISearch   bool `json:"ai_search"`
	AITraining bool `json:"ai_training"`
	// NoIndex keeps the whole site out of search engines (an emergency, or
	// a test site that has a public address).
	NoIndex bool `json:"noindex"`
	// The codes Google Search Console and Bing Webmaster Tools give to put
	// on the home page (the DNS way needs none).
	GoogleVerify string `json:"google_verify"`
	BingVerify   string `json:"bing_verify"`
	// Telling search engines of changes (§9.3, §9.4).
	IndexNowOn   bool   `json:"indexnow_on"`
	IndexNowKey  string `json:"indexnow_key"`
	GoogleJobsOn bool   `json:"google_jobs_on"`
	// SameAs are the platform's own pages elsewhere (YouTube, Facebook,
	// LinkedIn...): the platform's Organization says it is them, so AI
	// search knows them as one (docs/GEO_DESIGN.md §10, §11.2).
	SameAs []string `json:"same_as"`
}

func defaultSEORules() SEORules {
	return SEORules{CityStores: 3, JobsCity: 3, MarketCity: 5, IndexMarket: true, IndexPlaza: true, IndexPeople: true,
		AISearch: true, AITraining: true, IndexNowOn: true, GoogleJobsOn: true}
}

const seoCacheFor = 30 * time.Second

var seoCache struct {
	mu    sync.Mutex
	rules SEORules
	at    time.Time
}

// forgetSEO makes the next read go to the database (after a save, in tests).
func forgetSEO() {
	seoCache.mu.Lock()
	seoCache.at = time.Time{}
	seoCache.mu.Unlock()
}

// seoRules are the settings, kept half a minute. A first read gives the site
// its IndexNow key.
func (a *App) seoRules(ctx context.Context) (SEORules, error) {
	seoCache.mu.Lock()
	if !seoCache.at.IsZero() && time.Since(seoCache.at) < seoCacheFor {
		r := seoCache.rules
		seoCache.mu.Unlock()
		return r, nil
	}
	seoCache.mu.Unlock()
	r, err := readSEORules(ctx, a.DB)
	if err != nil {
		return defaultSEORules(), err
	}
	if r.IndexNowKey == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		key := hex.EncodeToString(b)
		if _, err := a.DB.Exec(ctx, `INSERT INTO seo_settings (id, rules) VALUES (true, jsonb_build_object('indexnow_key', $1::text))
			ON CONFLICT (id) DO UPDATE SET rules = seo_settings.rules || jsonb_build_object('indexnow_key', $1::text)
			WHERE coalesce(seo_settings.rules->>'indexnow_key', '') = ''`, key); err != nil {
			return r, err
		}
		if r, err = readSEORules(ctx, a.DB); err != nil {
			return r, err
		}
	}
	seoCache.mu.Lock()
	seoCache.rules, seoCache.at = r, time.Now()
	seoCache.mu.Unlock()
	return r, nil
}

func readSEORules(ctx context.Context, q Querier) (SEORules, error) {
	r := defaultSEORules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules FROM seo_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	// saved values over the defaults: a setting added later keeps its default
	_ = json.Unmarshal(raw, &r)
	return r, nil
}

var verifyCode = regexp.MustCompile(`^[A-Za-z0-9_\-]{0,100}$`)

// SaveSEORules saves the platform's settings; the IndexNow key stays.
func (a *App) SaveSEORules(ctx context.Context, actor AdminActor, in SEORules) (SEORules, error) {
	in.GoogleVerify, in.BingVerify = strings.TrimSpace(in.GoogleVerify), strings.TrimSpace(in.BingVerify)
	switch {
	case in.CityStores < 1 || in.CityStores > 100:
		return in, ErrValidation("a city needs 1 to 100 stores")
	case in.JobsCity < 1 || in.JobsCity > 100:
		return in, ErrValidation("a city needs 1 to 100 jobs")
	case in.MarketCity < 1 || in.MarketCity > 100:
		return in, ErrValidation("a city needs 1 to 100 things for sale")
	case !verifyCode.MatchString(in.GoogleVerify) || !verifyCode.MatchString(in.BingVerify):
		return in, ErrValidation("a verification code is letters, digits, - and _")
	}
	same := []string{}
	for _, u := range in.SameAs {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if pu, err := url.Parse(u); err != nil || pu.Scheme != "https" || pu.Host == "" || len(u) > 300 {
			return in, ErrValidation("each of the platform's other pages is an https address")
		}
		if !slices.Contains(same, u) {
			same = append(same, u)
		}
	}
	if len(same) > 20 {
		return in, ErrValidation("at most 20 other pages")
	}
	in.SameAs = same
	cur, err := a.seoRules(ctx)
	if err != nil {
		return in, err
	}
	in.IndexNowKey = cur.IndexNowKey
	raw, _ := json.Marshal(in)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO seo_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=EXCLUDED.rules, updated_at=now(), updated_by=EXCLUDED.updated_by`, raw, nullID(actor.ID)); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "seo.rules", "seo_settings", 0, in)
	})
	forgetSEO()
	return in, err
}

// IndexNowKey is the key IndexNow checks at /<key>.txt on every host.
func (a *App) IndexNowKey(ctx context.Context) string {
	r, _ := a.seoRules(ctx)
	return r.IndexNowKey
}

// seoNoIndexSaved says the platform keeps the whole site out (the switch on
// its page); read through the cache, so cheap on every page.
func (a *App) seoNoIndexSaved() bool {
	r, err := a.seoRules(context.Background())
	return err == nil && r.NoIndex
}

// aiBots are the AI crawlers by kind (§9.5).
var aiBots = map[string][]string{
	"search":   {"OAI-SearchBot", "ChatGPT-User", "PerplexityBot", "Perplexity-User", "Claude-SearchBot", "Claude-User"},
	"training": {"GPTBot", "ClaudeBot", "Google-Extended", "CCBot", "Applebot-Extended", "Bytespider", "meta-externalagent"},
}
