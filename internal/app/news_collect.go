package app

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"github.com/brianabc121/waimai/internal/safeurl"
	"html"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/encoding/htmlindex"
)

// 采集 (docs/NEWS_DESIGN.md §6.4, the second batch): the worker reads the
// RSS of the sources at their pace, keeps of each item its title, its
// address, its time and a summary of at most 300 characters (never the
// text), and puts the items that tell the same event into one lead. The
// model, when there is one, gives each lead a title in Chinese, a section,
// a place and a weight; nothing goes out by itself (§4.5).

const (
	// newsFeedMax: a feed larger than this is not read (§10)
	newsFeedMax = 2 << 20
	// newsSourcesTurn sources are read in one turn of the worker
	newsSourcesTurn = 10
	// newsItemsRead: the newest items of a feed taken in one reading
	newsItemsRead = 50
	// newsItemDays: an item older than this is not taken
	newsItemDays = 7
	// newsLeadHours: items this close in time may tell the same event (§6.4)
	newsLeadHours = 48
	// newsSameEvent: titles this alike tell the same event (§6.4)
	newsSameEvent = 0.6
	// newsTagTurn leads are read by the model in one turn
	newsTagTurn = 20
	// newsTagTries answers that do not read, and a lead is left with its
	// source's title
	newsTagTries = 3
	// newsFailRed: a source failing this long turns red (§6.4)
	newsFailRed = 24 * time.Hour
	// newsBackoffMax: a failing source waits at most this long
	newsBackoffMax = 6 * time.Hour
	// newsLeadDays: leads and items are kept this long (§6.4)
	newsLeadDays = 30
	// newsLeadFoldHours: a lead nobody took up, with nothing new, folds away after this (§13.2)
	newsLeadFoldHours = 48
	newsBotName       = "HippoNewsBot"
)

// newsFetchInterval is how often the worker looks for sources due.
const newsFetchInterval = time.Minute

// ---- reading ----

// newsUserAgent says who reads, and where to read about us (§6.4).
func (a *App) newsUserAgent() string {
	if o := a.mallOrigin(""); o != "" {
		return newsBotName + "/1.0 (+" + o + "/zh/news/about)"
	}
	return newsBotName + "/1.0"
}

// newsHostOf is a host without its port and its "www.".
func newsHostOf(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimPrefix(strings.ToLower(h), "www.")
}

// newsSameSite says two hosts are one site: the same, or one under the other.
func newsSameSite(a, b string) bool {
	a, b = newsHostOf(a), newsHostOf(b)
	return a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a)
}

// newsClient reads the sources: no address inside the network (unless the
// tests read a server of their own), no proxy, at most three redirects and
// only on the source's own site (§10).
func (a *App) newsClient() *http.Client {
	dial := &net.Dialer{Timeout: 10 * time.Second}
	if !a.NewsFetchLocal {
		dial.Control = safeurl.DialGuard
	}
	return &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			switch {
			case len(via) >= 3:
				return errors.New("too many redirects")
			case req.URL.Scheme != "http" && req.URL.Scheme != "https":
				return errors.New("redirected away from the web")
			case !newsSameSite(req.URL.Host, via[0].URL.Host):
				return fmt.Errorf("redirected to another site (%s)", req.URL.Hostname())
			}
			return nil
		},
		Transport: &http.Transport{Proxy: nil, DialContext: dial.DialContext, TLSHandshakeTimeout: 10 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second, MaxIdleConns: 10, IdleConnTimeout: time.Minute},
	}
}

// ---- robots.txt ----

type newsRobots struct {
	at       time.Time
	all      bool // nothing may be read (the file could not be had)
	allow    []string
	disallow []string
}

// may says a path may be read: the longest rule that matches wins, Allow on a tie.
func (r *newsRobots) may(path string) bool {
	if r.all {
		return false
	}
	best, ok := -1, true
	for _, p := range r.disallow {
		if p != "" && robotsMatch(p, path) && len(p) > best {
			best, ok = len(p), false
		}
	}
	for _, p := range r.allow {
		if robotsMatch(p, path) && len(p) >= best {
			best, ok = len(p), true
		}
	}
	return ok
}

// robotsMatch says a rule matches the path from its start, with "*" for
// any run of characters and "$" at its end for the end of the path (RFC
// 9309 §2.2.3; review 5b80f72 B26-17).
func robotsMatch(rule, path string) bool {
	end := strings.HasSuffix(rule, "$")
	rule = strings.TrimSuffix(rule, "$")
	parts := strings.Split(rule, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, p := range parts[1:] {
		last := i == len(parts)-2
		if last && end {
			return strings.HasSuffix(rest, p)
		}
		j := strings.Index(rest, p)
		if j < 0 {
			return false
		}
		rest = rest[j+len(p):]
	}
	return !end || rest == ""
}

// parseNewsRobots reads the group for us, else the one for everyone.
func parseNewsRobots(text string) *newsRobots {
	type group struct{ allow, disallow []string }
	var mine, any *group
	var cur []*group
	inRules := false
	for _, line := range strings.Split(text, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if inRules {
				cur, inRules = nil, false
			}
			ua := strings.ToLower(v)
			switch {
			case strings.Contains(strings.ToLower(newsBotName), ua) && ua != "" && ua != "*":
				if mine == nil {
					mine = &group{}
				}
				cur = append(cur, mine)
			case ua == "*":
				if any == nil {
					any = &group{}
				}
				cur = append(cur, any)
			default:
				cur = append(cur, &group{})
			}
		case "allow", "disallow":
			inRules = true
			for _, g := range cur {
				if k == "allow" {
					g.allow = append(g.allow, v)
				} else {
					g.disallow = append(g.disallow, v)
				}
			}
		}
	}
	g := mine
	if g == nil {
		g = any
	}
	r := &newsRobots{at: time.Now()}
	if g != nil {
		r.allow, r.disallow = g.allow, g.disallow
	}
	return r
}

var newsRobotsCache = struct {
	sync.Mutex
	m map[string]*newsRobots
}{m: map[string]*newsRobots{}}

// newsMayRead asks a site's robots.txt, kept for a day: a site without one
// may be read; one that cannot answer (5xx, no connection) may not, for now.
func (a *App) newsMayRead(ctx context.Context, c *http.Client, u *url.URL) (bool, error) {
	key := u.Scheme + "://" + u.Host
	newsRobotsCache.Lock()
	r := newsRobotsCache.m[key]
	newsRobotsCache.Unlock()
	if r == nil || time.Since(r.at) > 24*time.Hour || (r.all && time.Since(r.at) > 10*time.Minute) {
		r = &newsRobots{at: time.Now()}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, key+"/robots.txt", nil)
		if err != nil {
			return false, err
		}
		req.Header.Set("User-Agent", a.newsUserAgent())
		res, err := c.Do(req)
		switch {
		case err != nil:
			r.all = true
		case res.StatusCode >= 500:
			r.all = true
		case res.StatusCode >= 200 && res.StatusCode < 300:
			b, _ := io.ReadAll(io.LimitReader(res.Body, 512<<10))
			r = parseNewsRobots(string(b))
		}
		if res != nil {
			res.Body.Close()
		}
		newsRobotsCache.Lock()
		newsRobotsCache.m[key] = r
		newsRobotsCache.Unlock()
		if errors.Is(err, safeurl.ErrNotPublic) {
			return false, safeurl.ErrNotPublic
		}
		if err != nil {
			return false, fmt.Errorf("robots.txt: %w", err)
		}
	}
	if r.all {
		return false, errors.New("robots.txt could not be read")
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	if !r.may(p) {
		return false, errors.New("robots.txt does not let us read this address")
	}
	return true, nil
}

// ---- the feeds ----

type rssItem struct {
	Title string   `xml:"title"`
	Links []string `xml:"link"`
	GUID  string   `xml:"guid"`
	Desc  string   `xml:"description"`
	Pub   string   `xml:"pubDate"`
	Date  string   `xml:"date"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

type atomEntry struct {
	Title     string     `xml:"title"`
	Links     []atomLink `xml:"link"`
	Summary   string     `xml:"summary"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
}

type feedDoc struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	// RSS 1.0: the items beside the channel
	Items   []rssItem   `xml:"item"`
	Entries []atomEntry `xml:"entry"`
}

// FeedItem is an item of a feed, as kept.
type FeedItem struct {
	URL       string
	Title     string
	Summary   string
	Published *time.Time
}

var (
	newsTagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	newsScriptRe = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
)

// newsPlainText is a feed's text without its markup: no tag, no script, its
// entities read, on one line.
func newsPlainText(s string) string {
	for i := 0; i < 2; i++ {
		// entities written twice (&amp;lt;b&amp;gt;) hide tags once read
		s = newsScriptRe.ReplaceAllString(s, " ")
		s = newsTagRe.ReplaceAllString(s, " ")
		s = html.UnescapeString(s)
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return oneLine(strings.ToValidUTF8(s, ""))
}

var newsTimeLayouts = []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04 -0700", "Mon, 02 Jan 2006 15:04:05 Z", time.RFC3339, "2006-01-02T15:04:05Z0700",
	"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}

func parseNewsTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, l := range newsTimeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			if t.After(time.Now().Add(24 * time.Hour)) {
				t = time.Now()
			}
			return &t
		}
	}
	return nil
}

// parseNewsFeed reads RSS 2.0, RSS 1.0 or Atom, in any encoding they name;
// base resolves the items' relative addresses.
func parseNewsFeed(data []byte, base *url.URL) ([]FeedItem, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		enc, err := htmlindex.Get(label)
		if err != nil {
			return nil, err
		}
		return enc.NewDecoder().Reader(in), nil
	}
	var doc feedDoc
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("not a feed: %v", err)
	}
	var out []FeedItem
	add := func(title, link, summary string, at *time.Time) {
		title = firstRunes(newsPlainText(title), 300)
		if title == "" {
			return
		}
		// an item with no link of its own is not the feed's own address
		// (review 5b80f72 B26-3)
		link = strings.TrimSpace(link)
		if link == "" {
			return
		}
		u, err := base.Parse(link)
		if err != nil {
			return
		}
		clean, ok := cleanWebURL(u.String())
		if !ok || clean == "" {
			return
		}
		out = append(out, FeedItem{URL: clean, Title: title, Summary: firstRunes(newsPlainText(summary), 300), Published: at})
	}
	for _, it := range append(doc.Channel.Items, doc.Items...) {
		link := ""
		for _, l := range it.Links {
			if l = strings.TrimSpace(l); l != "" {
				link = l
				break
			}
		}
		if link == "" && strings.HasPrefix(strings.TrimSpace(it.GUID), "http") {
			link = it.GUID
		}
		add(it.Title, link, it.Desc, parseNewsTime(firstNonEmpty(it.Pub, it.Date)))
	}
	for _, e := range doc.Entries {
		link := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		add(e.Title, link, e.Summary, parseNewsTime(firstNonEmpty(e.Published, e.Updated)))
	}
	if len(out) == 0 && len(doc.Channel.Items)+len(doc.Items)+len(doc.Entries) == 0 && !bytes.Contains(data, []byte("<rss")) &&
		!bytes.Contains(data, []byte("<feed")) && !bytes.Contains(data, []byte("<rdf")) && !bytes.Contains(data, []byte("<RDF")) {
		return nil, errors.New("not a feed")
	}
	return out, nil
}

// ---- the same event ----

// newsGrams are a title's pairs of letters, its case, spaces and marks aside.
func newsGrams(s string) map[string]struct{} {
	rs := []rune{}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			rs = append(rs, r)
		}
	}
	out := make(map[string]struct{}, len(rs))
	for i := 0; i+1 < len(rs); i++ {
		out[string(rs[i:i+2])] = struct{}{}
	}
	if len(rs) == 1 {
		out[string(rs)] = struct{}{}
	}
	return out
}

// newsAlike is how alike two titles are, from 0 to 1 (Jaccard of the pairs).
func newsAlike(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	same := 0
	for g := range a {
		if _, ok := b[g]; ok {
			same++
		}
	}
	return float64(same) / float64(len(a)+len(b)-same)
}

// newsLeadPool is the leads of the last two days, with the titles that tell them.
type newsLeadPool struct {
	ids   []int64
	grams [][]map[string]struct{}
}

func (p *newsLeadPool) add(id int64, title string) {
	g := newsGrams(title)
	for i, x := range p.ids {
		if x == id {
			p.grams[i] = append(p.grams[i], g)
			return
		}
	}
	p.ids = append(p.ids, id)
	p.grams = append(p.grams, []map[string]struct{}{g})
}

// best is the lead most like a title, 0 when none is alike enough.
func (p *newsLeadPool) best(title string, skip int64) int64 {
	g := newsGrams(title)
	var id int64
	top := newsSameEvent - 1e-9
	for i, gs := range p.grams {
		if p.ids[i] == skip {
			continue
		}
		for _, x := range gs {
			if s := newsAlike(g, x); s > top {
				top, id = s, p.ids[i]
			}
		}
	}
	return id
}

func (a *App) newsLeadPool(ctx context.Context, q Querier) (*newsLeadPool, error) {
	rows, err := q.Query(ctx, fmt.Sprintf(`SELECT l.id, l.title FROM news_leads l WHERE l.status <> 'merged' AND l.first_at > now() - interval '%d hours'
		UNION ALL SELECT i.lead_id, i.title FROM news_feed_items i JOIN news_leads l ON l.id = i.lead_id
		WHERE l.status <> 'merged' AND l.first_at > now() - interval '%d hours'`, newsLeadHours, newsLeadHours))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	p := &newsLeadPool{}
	for rows.Next() {
		var id int64
		var t string
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		p.add(id, t)
	}
	return p, rows.Err()
}

// ---- a source read ----

// newsSourceDue is a source as the worker reads it.
type newsSourceDue struct {
	ID           int64
	Name, RSS    string
	Country      string
	PlazaID      int64
	Lang         string
	EveryMin     int
	ETag, LastMd string
	Fails        int
}

// newsReadErr is a source that could not be read: what to show on it.
type newsReadErr struct{ msg string }

func (e *newsReadErr) Error() string { return e.msg }

// readNewsFeed asks a source for its feed: nil items when it did not change.
func (a *App) readNewsFeed(ctx context.Context, c *http.Client, s *newsSourceDue) ([]FeedItem, string, string, error) {
	u, err := url.Parse(s.RSS)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "", "", &newsReadErr{"the RSS address is not an address of the web"}
	}
	if ok, err := a.newsMayRead(ctx, c, u); !ok {
		return nil, "", "", &newsReadErr{err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("User-Agent", a.newsUserAgent())
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.1")
	if s.ETag != "" {
		req.Header.Set("If-None-Match", s.ETag)
	}
	if s.LastMd != "" {
		req.Header.Set("If-Modified-Since", s.LastMd)
	}
	res, err := c.Do(req)
	if err != nil {
		msg := err.Error()
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil {
			msg = ue.Err.Error()
		}
		if errors.Is(err, safeurl.ErrNotPublic) {
			msg = safeurl.ErrNotPublic.Error() // not what the name resolved to inside the network
		}
		return nil, "", "", &newsReadErr{msg}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified {
		return nil, s.ETag, s.LastMd, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", "", &newsReadErr{fmt.Sprintf("HTTP %d", res.StatusCode)}
	}
	if res.ContentLength > newsFeedMax {
		return nil, "", "", &newsReadErr{"the feed is larger than 2 MB"}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, newsFeedMax+1))
	if err != nil {
		return nil, "", "", &newsReadErr{err.Error()}
	}
	if len(data) > newsFeedMax {
		return nil, "", "", &newsReadErr{"the feed is larger than 2 MB"}
	}
	items, err := parseNewsFeed(data, res.Request.URL)
	if err != nil {
		return nil, "", "", &newsReadErr{err.Error()}
	}
	return items, firstRunes(res.Header.Get("ETag"), 200), firstRunes(res.Header.Get("Last-Modified"), 100), nil
}

// readNewsSource reads a source and keeps what is new, each item in its
// lead; it answers how many items were new.
func (a *App) readNewsSource(ctx context.Context, c *http.Client, s *newsSourceDue, pool *newsLeadPool) (int, error) {
	items, etag, lastMd, err := a.readNewsFeed(ctx, c, s)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		msg := firstRunes(err.Error(), 300)
		// fails+1 waits every_min × 2^fails, at most six hours; a day of failing turns it red
		_, dbErr := a.DB.Exec(ctx, `UPDATE news_sources SET fails = fails + 1, error = $2, error_since = coalesce(error_since, now()),
				status = CASE WHEN status <> 'off' AND coalesce(error_since, now()) < now() - $3::interval THEN 'error' ELSE status END,
				next_fetch_at = now() + least(make_interval(mins => every_min) * power(2, least(fails, 10)), $4::interval)
			WHERE id = $1`, s.ID, msg, fmt.Sprintf("%d seconds", int(newsFailRed.Seconds())), fmt.Sprintf("%d seconds", int(newsBackoffMax.Seconds())))
		if dbErr != nil {
			return 0, dbErr
		}
		return 0, nil
	}
	// the newest first, a week at most
	slices.SortStableFunc(items, func(x, y FeedItem) int {
		switch {
		case x.Published == nil && y.Published == nil:
			return 0
		case x.Published == nil:
			return 1
		case y.Published == nil:
			return -1
		}
		return y.Published.Compare(*x.Published)
	})
	n := 0
	taken := 0
	for _, it := range items {
		if taken >= newsItemsRead {
			break
		}
		if it.Published != nil && time.Since(*it.Published) > newsItemDays*24*time.Hour {
			continue
		}
		taken++
		added, err := a.keepFeedItem(ctx, s, it, pool)
		if err != nil {
			return n, err
		}
		if added {
			n++
		}
	}
	_, err = a.DB.Exec(ctx, `UPDATE news_sources SET fetched_at = now(), etag = $2, last_modified = $3, fails = 0, error = '', error_since = NULL,
			status = CASE WHEN status = 'error' THEN 'ok' ELSE status END, next_fetch_at = now() + make_interval(mins => every_min)
		WHERE id = $1`, s.ID, etag, lastMd)
	return n, err
}

// keepFeedItem keeps an item not seen before, in the lead of its event:
// one of the last two days told alike, else a new one.
func (a *App) keepFeedItem(ctx context.Context, s *newsSourceDue, it FeedItem, pool *newsLeadPool) (bool, error) {
	added := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		id, _, _, err := keepFeedItemTx(ctx, tx, s, it, s.Lang, 0, pool)
		added = id != 0
		return err
	})
	return added, err
}

// keepFeedItemTx is keepFeedItem in the caller's transaction, of a source's
// feed or pushed by an ops key (keyID, docs/OPS_API_DESIGN.md YY71). It
// answers the item and its lead, and whether the lead was there before
// (the same event); 0 when the address was kept already.
func keepFeedItemTx(ctx context.Context, tx pgx.Tx, s *newsSourceDue, it FeedItem, lang string, keyID int64, pool *newsLeadPool) (int64, int64, bool, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO news_feed_items (source_id, url, title, summary, lang, published_at, ops_key_id) VALUES ($1,$2,$3,$4,$5,$6,nullif($7,0))
		ON CONFLICT (url) DO NOTHING RETURNING id`, s.ID, it.URL, it.Title, it.Summary, lang, it.Published, keyID).Scan(&id)
	if isNoRows(err) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	lead := pool.best(it.Title, 0)
	joined := lead != 0
	if lead == 0 {
		first := time.Now()
		if it.Published != nil && it.Published.Before(first) {
			first = *it.Published
		}
		if err := tx.QueryRow(ctx, `INSERT INTO news_leads (title, country, plaza_id, first_at) VALUES ($1,$2,nullif($3,0),$4) RETURNING id`,
			it.Title, s.Country, s.PlazaID, first).Scan(&lead); err != nil {
			return 0, 0, false, err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE news_leads SET updated_at = now(),
			first_at = least(first_at, coalesce($2, first_at)),
			country = CASE WHEN country = '' THEN $3 ELSE country END,
			-- one that folded away by itself is back with the new report;
			-- one an editor ignored stays so (review 5b80f72 B26-20)
			status = CASE WHEN status = 'ignored' AND handled_by IS NULL THEN 'new' ELSE status END
		WHERE id = $1`, lead, it.Published, s.Country); err != nil {
		return 0, 0, false, err
	}
	pool.add(lead, it.Title)
	_, err = tx.Exec(ctx, `UPDATE news_feed_items SET lead_id = $2 WHERE id = $1`, id, lead)
	return id, lead, joined, err
}

// NewsFetch is the worker's task: the sources due are read (each marked
// first, so that two workers never read the same), then the model reads
// the new leads. It answers how many items were new.
func (a *App) NewsFetch(ctx context.Context) (int, error) {
	rows, err := a.DB.Query(ctx, `UPDATE news_sources s SET next_fetch_at = now() + make_interval(mins => s.every_min)
		WHERE s.id IN (SELECT id FROM news_sources WHERE rss <> '' AND status <> 'off' AND (next_fetch_at IS NULL OR next_fetch_at <= now())
			ORDER BY next_fetch_at NULLS FIRST, id LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING s.id, s.name, s.rss, s.country, coalesce(s.plaza_id, 0), s.lang, s.every_min, s.etag, s.last_modified, s.fails`, newsSourcesTurn)
	if err != nil {
		return 0, err
	}
	due, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (newsSourceDue, error) {
		var s newsSourceDue
		return s, r.Scan(&s.ID, &s.Name, &s.RSS, &s.Country, &s.PlazaID, &s.Lang, &s.EveryMin, &s.ETag, &s.LastMd, &s.Fails)
	})
	if err != nil {
		return 0, err
	}
	n := 0
	if len(due) > 0 {
		pool, err := a.newsLeadPool(ctx, a.DB)
		if err != nil {
			return 0, err
		}
		c := a.newsClient()
		defer c.CloseIdleConnections()
		for i := range due {
			m, err := a.readNewsSource(ctx, c, &due[i], pool)
			n += m
			if err != nil {
				return n, err
			}
		}
	}
	// a lead nobody took up in two days, with no new report, folds away
	// ("已忽略", with no one's name): it can be taken back
	if _, err := a.DB.Exec(ctx, fmt.Sprintf(`UPDATE news_leads l SET status = 'ignored', updated_at = now()
		WHERE l.status = 'new' AND l.updated_at < now() - interval '%[1]d hours'
			AND NOT EXISTS (SELECT 1 FROM news_feed_items i WHERE i.lead_id = l.id AND i.fetched_at > now() - interval '%[1]d hours')`, newsLeadFoldHours)); err != nil {
		return n, err
	}
	if _, err := a.tagNewsLeads(ctx); err != nil {
		return n, err
	}
	return n, nil
}

// FetchNewsSourceNow reads a source at once ("立即拉取", §6.5): how many
// items were new, and what went wrong if it could not be read.
func (a *App) FetchNewsSourceNow(ctx context.Context, d NewsDesk, id int64) (int, string, error) {
	var s newsSourceDue
	err := a.DB.QueryRow(ctx, `SELECT id, name, rss, country, coalesce(plaza_id, 0), lang, every_min, '', '', fails FROM news_sources WHERE id=$1`, id).
		Scan(&s.ID, &s.Name, &s.RSS, &s.Country, &s.PlazaID, &s.Lang, &s.EveryMin, &s.ETag, &s.LastMd, &s.Fails)
	if isNoRows(err) {
		return 0, "", ErrNotFound
	}
	if err != nil {
		return 0, "", err
	}
	if s.RSS == "" {
		return 0, "", ErrValidation("this source has no RSS address")
	}
	pool, err := a.newsLeadPool(ctx, a.DB)
	if err != nil {
		return 0, "", err
	}
	c := a.newsClient()
	defer c.CloseIdleConnections()
	n, err := a.readNewsSource(ctx, c, &s, pool)
	if err != nil {
		return n, "", err
	}
	var msg string
	if err := a.DB.QueryRow(ctx, `SELECT error FROM news_sources WHERE id=$1`, id).Scan(&msg); err != nil {
		return n, "", err
	}
	if _, err := a.tagNewsLeads(ctx); err != nil {
		return n, msg, err
	}
	return n, msg, nil
}

// ---- the model reads the leads (§4.5) ----

const newsTagPrompt = `You sort news leads for the editors of a Chinese-language local news service for overseas Chinese.
Each lead is one event; you get the titles and a short summary the sources gave, the source's country, and the sections.
For each lead answer:
title_zh: the event as a short, plain Chinese headline (simplified Chinese, at most 40 characters), from the titles only; keep names, numbers and dates exactly.
section: the code of the section it belongs in, or "" when none fits.
country: the ISO 3166 two-letter code of the country it happens in, or "" when it is not one country.
city: the city it happens in, in English, or "".
weight: "urgent" only for a danger to people now (a typhoon, an attack, an embassy's safety warning, an evacuation); "important" for what many readers must act on (visa rules, deadlines, closures); else "normal".
note: one Chinese sentence (at most 60 characters) saying what happened, from the summaries only.
Use only what the titles and summaries say; never add facts. Answer as JSON only.`

var newsTagSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"leads": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":       map[string]any{"type": "integer"},
				"title_zh": map[string]any{"type": "string"},
				"section":  map[string]any{"type": "string"},
				"country":  map[string]any{"type": "string"},
				"city":     map[string]any{"type": "string"},
				"weight":   map[string]any{"type": "string", "enum": []string{"normal", "important", "urgent"}},
				"note":     map[string]any{"type": "string"},
			},
			"required":             []string{"id", "title_zh", "section", "country", "city", "weight", "note"},
			"additionalProperties": false,
		}},
	},
	"required":             []string{"leads"},
	"additionalProperties": false,
}

type newsTag struct {
	ID      int64  `json:"id"`
	TitleZh string `json:"title_zh"`
	Section string `json:"section"`
	Country string `json:"country"`
	City    string `json:"city"`
	Weight  string `json:"weight"`
	Note    string `json:"note"`
}

// newsAIModel is the model that sorts the leads: the community's quick one,
// "" when there is none to ask (§4.5: the inbox reads on without it).
func (a *App) newsAIModel(ctx context.Context, write bool) (string, error) {
	cr, err := a.communityRules(ctx)
	if err != nil {
		return "", err
	}
	m := cr.AIModel
	if write {
		m = cr.AIWriteModel
	}
	if m == "" || (!isStubModel(m) && !a.aiGateway().on()) {
		return "", nil
	}
	return m, nil
}

// newsStubTags are the tests' stand-in for the model: the title as it is,
// the first section, "urgent" for a title that says so.
func newsStubTags(leads []newsTagLead, secs []NewsSection) []newsTag {
	out := []newsTag{}
	for _, l := range leads {
		t := newsTag{ID: l.ID, TitleZh: l.Titles[0], Country: l.Country, Weight: "normal", Note: firstRunes(l.Summary, 60)}
		if len(secs) > 0 {
			t.Section = secs[0].Code
		}
		low := strings.ToLower(l.Titles[0])
		if strings.Contains(low, "urgent") || strings.Contains(low, "紧急") || strings.Contains(low, "typhoon") || strings.Contains(low, "台风") {
			t.Weight = "urgent"
		}
		out = append(out, t)
	}
	return out
}

type newsTagLead struct {
	ID      int64    `json:"id"`
	Titles  []string `json:"titles"`
	Summary string   `json:"summary"`
	Country string   `json:"source_country"`
	Lang    string   `json:"source_language"`
	// Tries: the answers that did not read with this lead in the turn
	Tries int `json:"-"`
}

// newsTagSize is how many leads are asked at once when the first of them
// was in so many turns whose answer did not read: all, then five, then
// the lead alone, so that the one the model cannot answer is found
// (review 21f1e0c B22b…B27-12).
func newsTagSize(tries int) int {
	switch {
	case tries <= 0:
		return newsTagTurn
	case tries == 1:
		return 5
	}
	return 1
}

// tagNewsLeads has the model read the leads it has not read; it answers how
// many it read. Without a model the leads keep their source's title.
func (a *App) tagNewsLeads(ctx context.Context) (int, error) {
	model, err := a.newsAIModel(ctx, false)
	if err != nil || model == "" {
		return 0, err
	}
	rows, err := a.DB.Query(ctx, `SELECT l.id, l.country,
			coalesce((SELECT array_agg(i.title ORDER BY i.id) FROM (SELECT title, id FROM news_feed_items WHERE lead_id = l.id ORDER BY id LIMIT 3) i), '{}'),
			coalesce((SELECT i.summary FROM news_feed_items i WHERE i.lead_id = l.id AND i.summary <> '' ORDER BY i.id LIMIT 1), ''),
			coalesce((SELECT i.lang FROM news_feed_items i WHERE i.lead_id = l.id ORDER BY i.id LIMIT 1), ''), l.ai_tries
		FROM news_leads l WHERE l.ai_at IS NULL AND l.status = 'new' ORDER BY l.id LIMIT $1`, newsTagTurn)
	if err != nil {
		return 0, err
	}
	leads, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (newsTagLead, error) {
		var l newsTagLead
		err := r.Scan(&l.ID, &l.Country, &l.Titles, &l.Summary, &l.Lang, &l.Tries)
		l.Summary = firstRunes(l.Summary, 200)
		return l, err
	})
	if err != nil {
		return 0, err
	}
	keep := leads[:0]
	for _, l := range leads {
		if len(l.Titles) > 0 {
			keep = append(keep, l)
		}
	}
	leads = keep
	// a lead whose answer did not read newsTagTries times, the last time
	// asked alone, keeps its source's title and is not asked again: the
	// inbox's newer leads are not kept waiting behind it for ever, each
	// turn paid for (review 21f1e0c B22b…B27-12)
	for len(leads) > 0 && leads[0].Tries >= newsTagTries {
		if _, err := a.DB.Exec(ctx, `UPDATE news_leads SET ai_at = now() WHERE id = $1 AND ai_at IS NULL`, leads[0].ID); err != nil {
			return 0, err
		}
		log.Printf("news: lead %d is left with its source's title: its tags did not read %d times", leads[0].ID, leads[0].Tries)
		leads = leads[1:]
	}
	if len(leads) == 0 {
		return 0, nil
	}
	leads = leads[:min(len(leads), newsTagSize(leads[0].Tries))]
	secs, err := a.NewsSections(ctx, false)
	if err != nil {
		return 0, err
	}
	ctx = withAIUse(ctx, AIUse{Feature: "news_tag", ActorKind: "system", Priority: "background", Detail: fmt.Sprintf("%d leads", len(leads))})
	var tags []newsTag
	if isStubModel(model) {
		a.aiGateway().recordStub(ctx, model, int64(300*len(leads)), int64(60*len(leads)), false)
		tags = newsStubTags(leads, secs)
	} else {
		type secBrief struct {
			Code string `json:"code"`
			Name string `json:"name"`
		}
		sb := []secBrief{}
		for _, s := range secs {
			sb = append(sb, secBrief{s.Code, s.Name})
		}
		ask, _ := json.Marshal(map[string]any{"sections": sb, "leads": leads})
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: newsTagPrompt, Parts: []aiPart{{Text: string(ask)}},
			MaxTokens: 400 * len(leads), Schema: newsTagSchema, SchemaName: "news_leads", Retries: 1, CacheSystem: true})
		cancel()
		if err != nil {
			// the inbox reads on: they are tried again at the next turn
			return 0, nil
		}
		var out struct {
			Leads []newsTag `json:"leads"`
		}
		// an answer that does not read (cut short, most likely) is a call
		// that failed: they are tried again, none marked read (review
		// 5b80f72 B26-4), in a smaller turn the next time (newsTagSize)
		if json.Unmarshal([]byte(replyJSON(res.Text)), &out) != nil {
			log.Printf("news: the tags of %d leads do not read", len(leads))
			ids := make([]int64, 0, len(leads))
			for _, l := range leads {
				ids = append(ids, l.ID)
			}
			_, err := a.DB.Exec(ctx, `UPDATE news_leads SET ai_tries = ai_tries + 1 WHERE id = ANY($1) AND ai_at IS NULL`, ids)
			return 0, err
		}
		tags = out.Leads
	}
	asked := map[int64]bool{}
	for _, l := range leads {
		asked[l.ID] = true
	}
	secByCode := map[string]int64{}
	for _, s := range secs {
		secByCode[s.Code] = s.ID
	}
	n := 0
	for _, t := range tags {
		if !asked[t.ID] {
			continue
		}
		delete(asked, t.ID)
		t.TitleZh = firstRunes(oneLine(t.TitleZh), 300)
		t.Note = firstRunes(oneLine(t.Note), 300)
		t.Country = strings.ToUpper(strings.TrimSpace(t.Country))
		if len(t.Country) != 2 || t.Country[0] < 'A' || t.Country[0] > 'Z' || t.Country[1] < 'A' || t.Country[1] > 'Z' {
			t.Country = ""
		}
		if !slices.Contains([]string{"normal", "important", "urgent"}, t.Weight) {
			t.Weight = "normal"
		}
		var sec *int64
		if id, ok := secByCode[t.Section]; ok {
			sec = &id
		}
		// the city: one of the plaza's, by its name, in the lead's country
		if _, err := a.DB.Exec(ctx, `UPDATE news_leads l SET title = CASE WHEN $2 <> '' THEN $2 ELSE l.title END, note = $3,
				section_id = coalesce($4, l.section_id), country = CASE WHEN l.country = '' THEN $5 ELSE l.country END,
				plaza_id = coalesce(l.plaza_id, (SELECT p.id FROM plazas p WHERE $6 <> '' AND p.country_code = (CASE WHEN l.country = '' THEN $5 ELSE l.country END)
					AND (lower(p.name) = lower($6) OR p.slug = lower(replace($6, ' ', '-'))) ORDER BY p.id LIMIT 1)),
				weight = $7, ai_at = now(), updated_at = now()
			WHERE l.id = $1 AND l.ai_at IS NULL`, t.ID, t.TitleZh, t.Note, sec, t.Country, strings.TrimSpace(t.City), t.Weight); err != nil {
			return n, err
		}
		n++
	}
	// what the model left out is not asked again and again
	for id := range asked {
		if _, err := a.DB.Exec(ctx, `UPDATE news_leads SET ai_at = now() WHERE id = $1 AND ai_at IS NULL`, id); err != nil {
			return n, err
		}
	}
	// the same event in two languages: alike once both are in Chinese (§6.4)
	if n > 0 {
		if err := a.mergeLeadsAlike(ctx); err != nil {
			return n, err
		}
	}
	return n, nil
}

// mergeLeadsAlike puts a new lead whose Chinese title is like an earlier
// one's into it.
func (a *App) mergeLeadsAlike(ctx context.Context) error {
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT id, title, status FROM news_leads WHERE status <> 'merged' AND ai_at IS NOT NULL
		AND first_at > now() - interval '%d hours' ORDER BY first_at, id`, newsLeadHours))
	if err != nil {
		return err
	}
	type lead struct {
		id     int64
		status string
		g      map[string]struct{}
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (lead, error) {
		var l lead
		var t string
		err := r.Scan(&l.id, &t, &l.status)
		l.g = newsGrams(t)
		return l, err
	})
	if err != nil {
		return err
	}
	gone := map[int64]bool{}
	for i := range list {
		if list[i].status != "new" {
			continue
		}
		for j := 0; j < i; j++ {
			if gone[list[j].id] || newsAlike(list[i].g, list[j].g) < newsSameEvent {
				continue
			}
			if err := a.mergeLead(ctx, a.DB, list[i].id, list[j].id, 0); err != nil {
				return err
			}
			gone[list[i].id] = true
			break
		}
	}
	return nil
}

// mergeLead puts a lead's items into another and marks it merged.
func (a *App) mergeLead(ctx context.Context, q Querier, from, into, by int64) error {
	if _, err := q.Exec(ctx, `UPDATE news_feed_items SET lead_id = $2 WHERE lead_id = $1`, from, into); err != nil {
		return err
	}
	// one that folded away by itself is back with the reports put into it
	// (review 5b80f72 B26-20)
	if _, err := q.Exec(ctx, `UPDATE news_leads t SET first_at = least(t.first_at, f.first_at), updated_at = now(),
			weight = CASE WHEN f.weight = 'urgent' OR t.weight = 'urgent' THEN 'urgent' WHEN f.weight = 'important' OR t.weight = 'important' THEN 'important' ELSE 'normal' END,
			status = CASE WHEN t.status = 'ignored' AND t.handled_by IS NULL AND f.status = 'new' THEN 'new' ELSE t.status END
		FROM news_leads f WHERE t.id = $2 AND f.id = $1`, from, into); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE news_leads SET status = 'merged', merged_into = $2, handled_by = nullif($3, 0), updated_at = now() WHERE id = $1`, from, into, by)
	return err
}

// newsBackoff is how long a source waits after fails failures (for the tests).
func newsBackoff(everyMin, fails int) time.Duration {
	d := time.Duration(float64(everyMin)*math.Pow(2, float64(min(fails, 10)))) * time.Minute
	return min(d, newsBackoffMax)
}
