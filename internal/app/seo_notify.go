package app

// Telling search engines what changed (docs/SEO_DESIGN.md §9.3, §9.4).
// Every five minutes the worker reads what changed since its last run, from
// when store pages, jobs, listings, posts and people's pages last changed
// (seo_page_changes and the seo_at columns, kept by the database), and gives the addresses to IndexNow (Bing,
// Yandex, Naver, Seznam and others share it) and the jobs to Google's
// Indexing API, which Google offers for jobs only. Nothing is said while the
// site keeps out of search engines.

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
)

const (
	seoNotifyInterval = 5 * time.Minute
	// seoNotifyLag: a change is told once it is this old, so that one
	// written by a transaction still open is not passed over
	seoNotifyLag = time.Minute
)

var (
	// googleJobsPerRun: Google gives 200 a day to begin with
	googleJobsPerRun = 50
	// indexNowMax: the addresses a request to IndexNow takes
	indexNowMax = 10000

	// IndexNowURL and IndexingURL are where the notices go; tests point
	// them at a server of their own.
	IndexNowURL = "https://api.indexnow.org/indexnow"
	IndexingURL = "https://indexing.googleapis.com/v3/urlNotifications:publish"
	seoClient   = &http.Client{Timeout: 15 * time.Second}
)

// SEONotify tells search engines what changed since the last run.
func (a *App) SEONotify(ctx context.Context) (int, error) {
	if a.SiteNoIndex() {
		return 0, nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return 0, err
	}
	n1, err1 := a.notifyIndexNow(ctx, rules)
	n2, err2 := a.notifyGoogleJobs(ctx, rules)
	return n1 + n2, errors.Join(err1, err2)
}

// notifyCursor reads where the last run of kind got to; the first run
// starts now (what was there before is in the sitemaps).
func (a *App) notifyCursor(ctx context.Context, kind string) (cur, upTo time.Time, first bool, err error) {
	err = a.DB.QueryRow(ctx, `WITH n AS (INSERT INTO seo_notify_state (kind) VALUES ($1) ON CONFLICT (kind) DO NOTHING RETURNING cursor_at)
		SELECT coalesce((SELECT cursor_at FROM n), (SELECT cursor_at FROM seo_notify_state WHERE kind=$1)), now() - $2::interval,
			EXISTS (SELECT 1 FROM n)`, kind, seoNotifyLag.String()).Scan(&cur, &upTo, &first)
	return cur, upTo, first, err
}

// seoCursor is where a run got to: the time, and for the jobs told to
// Google the last one told at that time (several can change at the same
// time, more than a run tells; review 58fcf7d L55). allTold: every change
// at that time was told.
type seoCursor struct {
	At time.Time
	ID int64
}

const allTold = math.MaxInt64

// moveCursor moves kind's cursor from one place to another, if no one else
// moved it first; ok says this run has the stretch between.
func (a *App) moveCursor(ctx context.Context, kind string, from, to seoCursor) (bool, error) {
	tag, err := a.DB.Exec(ctx, `UPDATE seo_notify_state SET cursor_at=$4, cursor_id=$5 WHERE kind=$1 AND cursor_at=$2 AND cursor_id=$3`,
		kind, from.At, from.ID, to.At, to.ID)
	return err == nil && tag.RowsAffected() == 1, err
}

// notifyDone records a run for the platform's page.
func (a *App) notifyDone(ctx context.Context, kind string, n int, runErr error) {
	msg := ""
	if runErr != nil {
		msg = truncate(runErr.Error(), 500)
	}
	_, _ = a.DB.Exec(ctx, `UPDATE seo_notify_state SET last_at=now(), last_count=$2, last_error=$3 WHERE kind=$1`, kind, n, msg)
	// the log keeps two weeks
	_, _ = a.DB.Exec(ctx, `DELETE FROM seo_notify_log WHERE kind=$1 AND at < now() - interval '14 days'`, kind)
}

func (a *App) notifyLog(ctx context.Context, kind, u, action string, status int, err error) {
	msg := ""
	if err != nil {
		msg = truncate(err.Error(), 300)
	}
	_, _ = a.DB.Exec(ctx, `INSERT INTO seo_notify_log (kind, url, action, status, error) VALUES ($1,$2,$3,$4,$5)`, kind, truncate(u, 500), action, status, msg)
}

// ---- IndexNow ----

func (a *App) notifyIndexNow(ctx context.Context, rules SEORules) (int, error) {
	if !rules.IndexNowOn || rules.IndexNowKey == "" {
		return 0, nil
	}
	release, mine, err := a.notifyLock(ctx, "indexnow")
	if err != nil || !mine {
		return 0, err
	}
	defer release()
	cur, upTo, first, err := a.notifyCursor(ctx, "indexnow")
	if err != nil || first || !upTo.After(cur) {
		return 0, err
	}
	from, to := seoCursor{cur, allTold}, seoCursor{upTo, allTold}
	urls, err := a.changedURLs(ctx, cur, upTo)
	var refused error
	if err == nil && len(urls) > 0 {
		err, refused = a.sendIndexNow(ctx, rules.IndexNowKey, urls)
	}
	// told, or refused for good by a host (a store's domain without the
	// key's file): past the stretch, the refusal on the platform's page
	// (review 5b80f72 B28a-2); not reached (or the run cut short), the
	// next run tries the same stretch again
	if err == nil {
		_, err = a.moveCursor(ctx, "indexnow", from, to)
	}
	a.notifyDone(context.WithoutCancel(ctx), "indexnow", len(urls), errors.Join(err, refused))
	return len(urls), err
}

// notifyAgain says a search engine's answer is one to ask again later (it
// was not reached, too many asked, it failed), not a refusal for good.
//
// ours: the answer is about the platform's own account or site (Google's
// API, IndexNow for the mall's host). There an answer about who asks is one
// to ask again too (401, 403: the account is not an owner of the site yet,
// the key's file is not up): it is not about the address, and taken for a
// refusal of the address it moved the cursor past every change waiting,
// none of which was told once the account was put right (review 21f1e0c
// B28…B30-3). For a store's own domain it stays that host's refusal: the
// mall's addresses do not wait for a store to put its domain right (review
// 5b80f72 B28a-2).
func notifyAgain(status int, ours bool) bool {
	if ours && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return true
	}
	return status == 0 || status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500
}

// notifyLock lets one run of kind tell search engines at a time, so that
// the cursor can move only once what it passes was told (codex review
// 08d6ec0 M23): a run stopped half-way leaves it where it was, and the
// next tells that stretch again (telling twice does no harm). mine is false
// while another run has it.
func (a *App) notifyLock(ctx context.Context, kind string) (release func(), mine bool, err error) {
	conn, err := a.DB.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('seo_notify:' || $1))`, kind).Scan(&mine); err != nil || !mine {
		conn.Release()
		return nil, false, err
	}
	return func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtext('seo_notify:' || $1))`, kind)
		conn.Release()
	}, true, nil
}

// changedURLs are the addresses of the store pages and jobs that changed
// between two times, in every language search engines are given.
func (a *App) changedURLs(ctx context.Context, from, to time.Time) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	// a store taken down is told too: search engines read its 410
	// everything in the stretch, however much: the cursor moves past it
	// (review 58fcf7d L55); IndexNow takes it 10,000 at a time
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT ON (br.id) `+pageBrandSel+`, coalesce(b.country_code, ''), b.menu_langs_off
		FROM seo_page_changes c JOIN branches b ON b.id = c.branch_id JOIN merchants m ON m.id = b.merchant_id
		JOIN brands br ON br.branch_id = b.id
		WHERE c.changed_at > $1 AND c.changed_at <= $2 ORDER BY br.id`, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p pageBrand
		var country string
		var off []string
		if err := rows.Scan(p.dest(&country, &off)...); err != nil {
			rows.Close()
			return nil, err
		}
		if !p.Main {
			p.Domain = ""
		}
		home := a.home(&p, "")
		if !strings.HasPrefix(home, "http") {
			continue // no public address for the mall
		}
		for _, x := range alternates(home, indexLangs([]string{country}, off)) {
			add(x.URL)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	mall := a.mallOrigin("")
	if mall == "" {
		return out, nil
	}
	// jobs, second-hand listings and posts (each in the language it was
	// written in), and people's pages; one taken down is told too
	for _, q := range []struct{ sql, path string }{
		{`SELECT id, lang FROM hire_posts WHERE seo_at > $1 AND seo_at <= $2 AND published_at IS NOT NULL ORDER BY id`, "/jobs/%d"},
		{`SELECT id, lang FROM market_listings WHERE seo_at > $1 AND seo_at <= $2 ORDER BY id`, "/market/%d"},
		// a post set for later is told when it goes out
		// a group's own post is never told (PROFILE_MOMENTS_DESIGN §11.2), nor
		// a meetup's, whose page is /events/<code> (postSEOSQL)
		{`SELECT id, lang FROM posts p WHERE ((seo_at > $1 AND seo_at <= $2) OR (publish_at > $1 AND publish_at <= $2)) AND publish_at <= $2
			AND yp_id IS NULL AND ` + postPublicSQL + ` AND p.meetup_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM meetups m WHERE m.id = p.shot_of AND m.audience <> 'public')
			ORDER BY id`, "/p/%d"},
	} {
		rows, err = a.DB.Query(ctx, q.sql, from, to)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var lang string
			if err := rows.Scan(&id, &lang); err != nil {
				rows.Close()
				return nil, err
			}
			if !IsLang(lang) {
				lang = ""
			}
			add(langURL(fmt.Sprintf(mall+q.path, id), lang))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	// the news that went out, changed or came down (NEWS_DESIGN §10)
	news, err := a.newsChangedURLs(ctx, mall, from, to)
	if err != nil {
		return nil, err
	}
	for _, u := range news {
		add(u)
	}
	// the meetups search engines are given (meetupSEOSQL) and those that were:
	// called off, over, taken down (review d70f746 B28a…B32-11). One only for
	// a group or by its link, at a home or by the host's yes, is never told.
	if err := rowsEach(ctx, a.DB, `SELECT m.code, m.lang`+meetupFrom+` WHERE m.audience = 'public' AND NOT m.approve AND m.place_kind <> 'private'
			AND p.status IN ('published', 'folded', 'removed', 'deleted') AND (m.seo_at > $1 AND m.seo_at <= $2 OR p.seo_at > $1 AND p.seo_at <= $2)
		ORDER BY m.id`, []any{from, to}, func(r pgx.Rows) error {
		var code, lang string
		if err := r.Scan(&code, &lang); err != nil {
			return err
		}
		if !IsLang(lang) {
			lang = ""
		}
		add(langURL(mall+"/events/"+code, lang))
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT handle FROM community_profiles WHERE seo_at > $1 AND seo_at <= $2 AND handle <> '' ORDER BY customer_id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var handle string
		if err := rows.Scan(&handle); err != nil {
			return nil, err
		}
		add(mall + "/u/" + handle)
	}
	return out, rows.Err()
}

// sendIndexNow posts the addresses, a request per host: each host shows
// the key at /<key>.txt. again is what is to be told again later (not
// reached, too many asked); refused, the hosts it refused for good.
func (a *App) sendIndexNow(ctx context.Context, key string, urls []string) (again, refused error) {
	byHost := map[string][]string{}
	for _, s := range urls {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			continue
		}
		byHost[u.Host] = append(byHost[u.Host], s)
	}
	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	// the mall's own host: what it is refused for is the platform's to put right
	mall := ""
	if u, err := url.Parse(a.mallOrigin("")); err == nil {
		mall = u.Host
	}
	var errs, nos []error
	for _, h := range hosts {
		all := byHost[h]
		scheme := "https"
		if strings.HasPrefix(all[0], "http://") {
			scheme = "http"
		}
		// a request takes 10,000; the rest go in the next ones
		for list := range slices.Chunk(all, indexNowMax) {
			body, _ := json.Marshal(map[string]any{"host": h, "key": key, "keyLocation": scheme + "://" + h + "/" + key + ".txt", "urlList": list})
			status, err := postJSON(ctx, IndexNowURL, "", body)
			if err == nil && status != http.StatusOK && status != http.StatusAccepted {
				err = fmt.Errorf("IndexNow answered %d for %s", status, h)
			}
			a.notifyLog(ctx, "indexnow", h, fmt.Sprintf("%d", len(list)), status, err)
			if err != nil {
				if notifyAgain(status, h == mall) {
					errs = append(errs, err)
				} else {
					nos = append(nos, err)
				}
				break
			}
		}
	}
	return errors.Join(errs...), errors.Join(nos...)
}

func postJSON(ctx context.Context, to, bearer string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := seoClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<12))
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%d: %s", resp.StatusCode, truncate(strings.TrimSpace(string(msg)), 200))
	}
	return resp.StatusCode, nil
}

// ---- Google's Indexing API, for jobs ----

func (a *App) notifyGoogleJobs(ctx context.Context, rules SEORules) (int, error) {
	acct := a.indexingAccount()
	if !rules.GoogleJobsOn || acct == nil {
		return 0, nil
	}
	mall := a.mallOrigin("")
	if mall == "" {
		return 0, nil
	}
	release, mine, err := a.notifyLock(ctx, "google_jobs")
	if err != nil || !mine {
		return 0, err
	}
	defer release()
	curAt, upTo, first, err := a.notifyCursor(ctx, "google_jobs")
	if err != nil || first || !upTo.After(curAt) {
		return 0, err
	}
	cur := seoCursor{At: curAt}
	if err := a.DB.QueryRow(ctx, `SELECT cursor_id FROM seo_notify_state WHERE kind='google_jobs'`).Scan(&cur.ID); err != nil {
		return 0, err
	}
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return 0, err
	}
	type job struct {
		id   int64
		lang string
		at   time.Time
		live bool
	}
	rows, err := a.DB.Query(ctx, `SELECT j.id, j.lang, j.seo_at, (`+jobLiveSQL+`)`+jobFromSQL+`
		WHERE (j.seo_at, j.id) > ($2, $5) AND j.seo_at <= $3 AND j.published_at IS NOT NULL ORDER BY j.seo_at, j.id LIMIT $4`,
		off, cur.At, upTo, googleJobsPerRun, cur.ID)
	if err != nil {
		return 0, err
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.id, &j.lang, &j.at, &j.live); err != nil {
			rows.Close()
			return 0, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	to := seoCursor{upTo, allTold}
	if len(jobs) == googleJobsPerRun {
		// the rest next time, those changed at the same time as the last too
		to = seoCursor{jobs[len(jobs)-1].at, jobs[len(jobs)-1].id}
	}
	token := ""
	if len(jobs) > 0 {
		if token, err = acct.accessToken(ctx); err != nil {
			a.notifyDone(context.WithoutCancel(ctx), "google_jobs", 0, err)
			return 0, err
		}
	}
	// the cursor follows each job told, and passes the stretch once all are
	sent, told := 0, cur
	var refused error
	for _, j := range jobs {
		lang := j.lang
		if !IsLang(lang) {
			lang = ""
		}
		u := langURL(fmt.Sprintf("%s/jobs/%d", mall, j.id), lang)
		action := "URL_DELETED"
		if j.live {
			action = "URL_UPDATED"
		}
		body, _ := json.Marshal(map[string]string{"url": u, "type": action})
		status, err := postJSON(ctx, IndexingURL, token, body)
		a.notifyLog(context.WithoutCancel(ctx), "google_jobs", u, action, status, err)
		if err != nil && notifyAgain(status, true) {
			// this one and the ones after it, next time (out of quota, most likely; or the account is not let in yet)
			a.notifyDone(context.WithoutCancel(ctx), "google_jobs", sent, err)
			return sent, err
		}
		if err != nil {
			// refused for good (an address Google will not take): in the
			// log, and the ones after it go on (review 5b80f72 B28a-3)
			refused = errors.Join(refused, err)
		}
		if err == nil {
			sent++
		}
		next := seoCursor{j.at, j.id}
		if ok, err := a.moveCursor(ctx, "google_jobs", told, next); !ok {
			a.notifyDone(context.WithoutCancel(ctx), "google_jobs", sent, errors.Join(err, refused))
			return sent, err
		}
		told = next
	}
	if ok, err := a.moveCursor(ctx, "google_jobs", told, to); !ok {
		a.notifyDone(context.WithoutCancel(ctx), "google_jobs", sent, errors.Join(err, refused))
		return sent, err
	}
	a.notifyDone(ctx, "google_jobs", sent, refused)
	return sent, nil
}

// googleAccount signs in to Google's APIs as a service account.
type googleAccount struct {
	email, tokenURL, scope string
	key                    *rsa.PrivateKey

	mu      sync.Mutex
	token   string
	expires time.Time
}

// newGoogleAccount reads a service account: the JSON itself or the path of
// its file.
func newGoogleAccount(account, scope string) (*googleAccount, error) {
	account = strings.TrimSpace(account)
	if !strings.HasPrefix(account, "{") {
		b, err := os.ReadFile(account)
		if err != nil {
			return nil, fmt.Errorf("google service account file: %w", err)
		}
		account = string(b)
	}
	var sa struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(account), &sa); err != nil {
		return nil, fmt.Errorf("google service account is not JSON: %w", err)
	}
	if sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, errors.New("google service account needs client_email and private_key")
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("google service account private key: %w", err)
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return &googleAccount{email: sa.ClientEmail, tokenURL: sa.TokenURI, scope: scope, key: key}, nil
}

func (g *googleAccount) accessToken(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.token != "" && time.Until(g.expires) > time.Minute {
		return g.token, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": g.email, "scope": g.scope, "aud": g.tokenURL, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}).SignedString(g.key)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := seoClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &out) != nil || out.AccessToken == "" {
		return "", fmt.Errorf("google sign-in answered %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	g.token, g.expires = out.AccessToken, now.Add(time.Duration(out.ExpiresIn)*time.Second)
	return g.token, nil
}

const indexingScope = "https://www.googleapis.com/auth/indexing"

func (a *App) indexingAccount() *googleAccount {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.indexing
}

// ---- the platform's page ----

// SEOStatus is what the platform's page shows of the search engines (§13.2).
type SEOStatus struct {
	Rules SEORules `json:"rules"`
	// NoIndexEnv: SEO_NOINDEX, or no PUBLIC_BASE_URL, keeps the site out
	// whatever the switch says.
	NoIndexEnv  bool                `json:"noindex_env"`
	NoIndex     bool                `json:"noindex"`
	IndexingKey bool                `json:"indexing_key"`
	Sitemaps    map[string]int      `json:"sitemaps"`
	Notify      []SEONotifyState    `json:"notify"`
	Log         []SEONotifyLog      `json:"log"`
	Cities      []SEOCityStatus     `json:"cities"`
	KeyURL      string              `json:"key_url"`
	Origin      string              `json:"origin"`
	Bots        map[string][]string `json:"bots"`
	// From counts the last 30 days' orders by where their customers came from (§14)
	From map[string]int `json:"from"`
}

type SEONotifyState struct {
	Kind      string     `json:"kind"`
	LastAt    *time.Time `json:"last_at"`
	LastCount int        `json:"last_count"`
	LastError string     `json:"last_error"`
}

type SEONotifyLog struct {
	Kind   string    `json:"kind"`
	URL    string    `json:"url"`
	Action string    `json:"action"`
	Status int       `json:"status"`
	Error  string    `json:"error"`
	At     time.Time `json:"at"`
}

type SEOCityStatus struct {
	ID         int64  `json:"id"`
	Country    string `json:"country"`
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Open       string `json:"open"`
	Stores     int    `json:"stores"`
	Jobs       int    `json:"jobs"`
	Market     int    `json:"market"`
	Listed     bool   `json:"listed"`
	JobsListed bool   `json:"jobs_listed"`
	// MarketListed: its second-hand page is given to search engines
	MarketListed bool `json:"market_listed"`
	// PlazaListed: its plaza is given to search engines; MarketOff,
	// PlazaOff: the platform keeps its second-hand, its plaza out (§13.2)
	PlazaListed bool `json:"plaza_listed"`
	MarketOff   bool `json:"market_off"`
	PlazaOff    bool `json:"plaza_off"`
}

// SEOStatus is the platform's page of the search engines.
func (a *App) SEOStatus(ctx context.Context, reqOrigin string) (*SEOStatus, error) {
	ctx = withCityMemo(ctx)
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	origin := a.mallOrigin(reqOrigin)
	out := &SEOStatus{Rules: rules, NoIndex: a.SiteNoIndex(), IndexingKey: a.indexingAccount() != nil, Sitemaps: map[string]int{}, From: map[string]int{},
		Notify: []SEONotifyState{}, Log: []SEONotifyLog{}, Cities: []SEOCityStatus{}, Origin: origin, Bots: aiBots,
		KeyURL: origin + "/" + rules.IndexNowKey + ".txt"}
	// the server's settings alone: with the switch on too, turning it off
	// would not let the site back in
	out.NoIndexEnv = a.envNoIndex()
	stores, err := a.storeHomes(ctx, reqOrigin, 0)
	if err != nil {
		return nil, err
	}
	out.Sitemaps["stores"] = len(stores)
	mallURLs, err := a.mallURLs(ctx, origin)
	if err != nil {
		return nil, err
	}
	out.Sitemaps["mall"] = len(mallURLs)
	jobURLs, err := a.jobURLs(ctx, origin)
	if err != nil {
		return nil, err
	}
	out.Sitemaps["jobs"] = len(jobURLs)
	marketURLs, err := a.marketURLs(ctx, origin)
	if err != nil {
		return nil, err
	}
	out.Sitemaps["market"] = len(marketURLs)
	plazaURLs, err := a.plazaURLs(ctx, origin)
	if err != nil {
		return nil, err
	}
	out.Sitemaps["plaza"] = len(plazaURLs)
	rows, err := a.DB.Query(ctx, `SELECT came_from, count(*) FROM orders WHERE created_at > now() - $1::interval AND came_from <> ''
		GROUP BY came_from`, seoSince.String())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.From[k] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT kind, last_at, last_count, last_error FROM seo_notify_state ORDER BY kind`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s SEONotifyState
		if err := rows.Scan(&s.Kind, &s.LastAt, &s.LastCount, &s.LastError); err != nil {
			rows.Close()
			return nil, err
		}
		out.Notify = append(out.Notify, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT kind, url, action, status, error, at FROM seo_notify_log ORDER BY at DESC, id DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l SEONotifyLog
		if err := rows.Scan(&l.Kind, &l.URL, &l.Action, &l.Status, &l.Error, &l.At); err != nil {
			rows.Close()
			return nil, err
		}
		out.Log = append(out.Log, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cities {
		if c.Stores == 0 && c.Jobs == 0 && c.Market == 0 && !shown[c.ID] && !c.MarketOff && !c.PlazaOff {
			continue
		}
		out.Cities = append(out.Cities, SEOCityStatus{ID: c.ID, Country: c.Country, Slug: c.Slug, Name: c.Name, Open: c.Open,
			Stores: c.Stores, Jobs: c.Jobs, Market: c.Market, Listed: c.listed(rules), JobsListed: c.jobsListed(rules),
			MarketListed: c.marketListed(rules), PlazaListed: rules.IndexPlaza && shown[c.ID], MarketOff: c.MarketOff, PlazaOff: c.PlazaOff})
	}
	return out, nil
}
