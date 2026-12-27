package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 河马新闻, the third batch (docs/NEWS_DESIGN.md §13): the pushes (§5.7),
// the share codes and what they bring (§5.5), the counts of each news a
// day and the data page (§6.8), "今日要闻" on the mall's home (§5.1).

const (
	// newsAlertsADay: safety alerts a reader is pushed a day at most (§5.7)
	newsAlertsADay = 2
	// newsDailyHour: the morning news goes out from this hour, the country's time
	newsDailyHour = 8
	// newsDailyLate: a morning not sent by this hour (the server was down) is skipped
	newsDailyLate = 11
	// newsPushTurn readers are sent to in one turn of the worker
	newsPushTurn = 500
	// newsPushStale: a news ticked "推送" not pushed within this is not pushed
	newsPushStale = 6 * time.Hour
	// newsPushInterval is how often the worker looks for pushes to send
	newsPushInterval = time.Minute
	// newsPushRunes: the words of a push (§5.7)
	newsPushRunes = 40
	// newsTodayMax: the news "今日要闻" turns through (§5.1)
	newsTodayMax = 3
	// newsSingaporeIPs: Singapore's licence counts the addresses of a month (§2.3)
	newsSingaporeIPs = 50000
	// newsSignupHours: a customer this new who came by a code is one it brought
	newsSignupHours = 24
)

// ---- a reader's pushes (§5.7) ----

// NewsPrefs are a reader's pushes, and the place their news is of.
type NewsPrefs struct {
	Alert   bool   `json:"alert"`
	Daily   bool   `json:"daily"`
	Country string `json:"country"`
	PlazaID int64  `json:"plaza_id"`
	City    string `json:"city"`
	// Devices: the browsers they switched reminders on in; none, no push reaches them
	Devices int `json:"devices"`
}

// NewsPrefsOf are a reader's pushes: the safety alerts on, the morning news
// off, until they say otherwise.
func (a *App) NewsPrefsOf(ctx context.Context, customerID int64) (*NewsPrefs, error) {
	p := &NewsPrefs{Alert: true}
	err := a.DB.QueryRow(ctx, `SELECT p.alert, p.daily, p.country, coalesce(p.plaza_id, 0), coalesce(z.name, '')
		FROM news_prefs p LEFT JOIN plazas z ON z.id = p.plaza_id WHERE p.customer_id=$1`, customerID).
		Scan(&p.Alert, &p.Daily, &p.Country, &p.PlazaID, &p.City)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_devices WHERE customer_id=$1`, customerID).Scan(&p.Devices); err != nil {
		return nil, err
	}
	return p, nil
}

// SetNewsPrefs switches a reader's pushes.
func (a *App) SetNewsPrefs(ctx context.Context, customerID int64, alert, daily *bool) (*NewsPrefs, error) {
	if alert != nil || daily != nil {
		p, err := a.NewsPrefsOf(ctx, customerID)
		if err != nil {
			return nil, err
		}
		if alert != nil {
			p.Alert = *alert
		}
		if daily != nil {
			p.Daily = *daily
		}
		if _, err := a.DB.Exec(ctx, `INSERT INTO news_prefs (customer_id, alert, daily) VALUES ($1, $2, $3)
			ON CONFLICT (customer_id) DO UPDATE SET alert = $2, daily = $3, updated_at = now()`, customerID, p.Alert, p.Daily); err != nil {
			return nil, err
		}
	}
	return a.NewsPrefsOf(ctx, customerID)
}

// noteNewsPlace keeps the country and the city whose news a signed-in reader
// reads: their pushes are of them.
func (a *App) noteNewsPlace(ctx context.Context, customerID int64, country string, plazaID int64) error {
	if customerID == 0 || country == "" {
		return nil
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO news_prefs (customer_id, country, plaza_id) VALUES ($1, $2, nullif($3, 0))
		ON CONFLICT (customer_id) DO UPDATE SET country = EXCLUDED.country, plaza_id = EXCLUDED.plaza_id, updated_at = now()
		WHERE news_prefs.country IS DISTINCT FROM EXCLUDED.country OR news_prefs.plaza_id IS DISTINCT FROM EXCLUDED.plaza_id`,
		customerID, country, plazaID)
	return err
}

// ---- the pushes (§5.7) ----

// countryDay is the day and the hour in a country now.
func countryDay(cc string, now time.Time) (time.Time, int) {
	loc := time.UTC
	if cc != "" {
		if l, err := time.LoadLocation(TimezoneOf(cc, 0, 0)); err == nil {
			loc = l
		}
	}
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), t.Hour()
}

// NewsPush is the worker's task: a news ticked "推送" goes to the readers of
// its place who keep the safety alerts on (two a day at most); at eight in
// the morning of a country, its most important news of the day goes to those
// who asked for the morning news. Each turn sends to a few hundred readers
// and goes on at the next. It answers how many were sent to.
func (a *App) NewsPush(ctx context.Context) (int, error) { return a.newsPushAt(ctx, time.Now()) }

func (a *App) newsPushAt(ctx context.Context, now time.Time) (int, error) {
	// the news ticked "推送" that went out: each gets its log
	rows, err := a.DB.Query(ctx, `SELECT n.id, n.scope, n.country, coalesce(n.plaza_id, 0), n.published_at FROM news_articles n
		WHERE n.push AND n.pushed_at IS NULL AND n.status = 'published' ORDER BY n.published_at LIMIT 20`)
	if err != nil {
		return 0, err
	}
	type due struct {
		id, plaza int64
		scope, cc string
		at        time.Time
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.scope, &d.cc, &d.plaza, &d.at)
	})
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		if now.Sub(d.at) > newsPushStale {
			// too late to be news to anyone
			if _, err := a.DB.Exec(ctx, `UPDATE news_articles SET pushed_at = now() WHERE id=$1`, d.id); err != nil {
				return 0, err
			}
			continue
		}
		cc, plaza := d.cc, d.plaza
		if d.scope == "global" {
			cc, plaza = "", 0
		} else if d.scope == "country" {
			plaza = 0
		}
		day, _ := countryDay(cc, now)
		if _, err := a.DB.Exec(ctx, `INSERT INTO news_push_log (kind, article_id, country, plaza_id, day) VALUES ('alert', $1, $2, nullif($3, 0), $4)
			ON CONFLICT (article_id) WHERE kind = 'alert' DO NOTHING`, d.id, cc, plaza, day); err != nil {
			return 0, err
		}
		if _, err := a.DB.Exec(ctx, `UPDATE news_articles SET pushed_at = now() WHERE id=$1`, d.id); err != nil {
			return 0, err
		}
	}

	// the mornings: the countries where it is eight now and readers asked
	rows, err = a.DB.Query(ctx, `SELECT DISTINCT p.country FROM news_prefs p WHERE p.daily AND p.country <> ''`)
	if err != nil {
		return 0, err
	}
	countries, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for _, cc := range countries {
		day, hour := countryDay(cc, now)
		if hour < newsDailyHour || hour >= newsDailyLate {
			continue
		}
		on, err := a.newsOn(ctx, cc)
		if err != nil {
			return 0, err
		}
		if !on {
			continue
		}
		var logID int64
		err = a.DB.QueryRow(ctx, `INSERT INTO news_push_log (kind, country, day) VALUES ('daily', $1, $2)
			ON CONFLICT (country, day) WHERE kind = 'daily' DO NOTHING RETURNING id`, cc, day).Scan(&logID)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		// the day's most important news of the country
		var article int64
		err = a.DB.QueryRow(ctx, `SELECT n.id FROM news_articles n JOIN news_sections s ON s.id = n.section_id
			WHERE n.status = 'published' AND n.scope = 'country' AND n.country = $1 AND n.kind IN ('report', 'brief') AND s.active
				AND n.published_at > now() - interval '24 hours' AND (n.expires_at IS NULL OR n.expires_at > now())
			ORDER BY (n.pinned_until > now()) IS TRUE DESC, CASE n.weight WHEN 'top' THEN 0 WHEN 'important' THEN 1 ELSE 2 END,
				n.views DESC, n.published_at DESC LIMIT 1`, cc).Scan(&article)
		if isNoRows(err) {
			_, err = a.DB.Exec(ctx, `UPDATE news_push_log SET done_at = now() WHERE id=$1`, logID)
		} else if err == nil {
			_, err = a.DB.Exec(ctx, `UPDATE news_push_log SET article_id = $2 WHERE id=$1`, logID, article)
		}
		if err != nil {
			return 0, err
		}
	}

	// sending: a few hundred readers of each push not done
	rows, err = a.DB.Query(ctx, `SELECT l.id, l.kind, coalesce(l.article_id, 0), l.country, coalesce(l.plaza_id, 0), l.day,
			coalesce(n.title, ''), coalesce(s.alert, false), coalesce(n.status, '')
		FROM news_push_log l LEFT JOIN news_articles n ON n.id = l.article_id LEFT JOIN news_sections s ON s.id = n.section_id
		WHERE l.done_at IS NULL ORDER BY l.id`)
	if err != nil {
		return 0, err
	}
	type push struct {
		id, article, plaza int64
		kind, cc, title    string
		day                time.Time
		alert              bool
		status             string
	}
	pushes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (push, error) {
		var p push
		return p, r.Scan(&p.id, &p.kind, &p.article, &p.cc, &p.plaza, &p.day, &p.title, &p.alert, &p.status)
	})
	if err != nil {
		return 0, err
	}
	// each reader's own day, by the country they read (review 5b80f72
	// B26-18): a world alert counts on the day of each reader it goes to,
	// not on the world's (UTC) day, which may be another one of theirs
	rows, err = a.DB.Query(ctx, `SELECT DISTINCT country FROM news_prefs`)
	if err != nil {
		return 0, err
	}
	readerCCs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	readerDays := make([]time.Time, len(readerCCs))
	for i, cc := range readerCCs {
		readerDays[i], _ = countryDay(cc, now)
	}
	type reader struct {
		id  int64
		day time.Time
	}
	sent := 0
	for _, p := range pushes {
		if p.article == 0 || p.status != "published" {
			// taken down meanwhile: no more of it
			if _, err := a.DB.Exec(ctx, `UPDATE news_push_log SET done_at = now() WHERE id=$1`, p.id); err != nil {
				return sent, err
			}
			continue
		}
		flag, most := "p.alert", newsAlertsADay
		if p.kind == "daily" {
			flag, most = "p.daily", 1
		}
		rows, err := a.DB.Query(ctx, `SELECT p.customer_id, coalesce(rd.day, $4::date) FROM news_prefs p
				LEFT JOIN unnest($8::text[], $9::date[]) AS rd(cc, day) ON rd.cc = p.country
			WHERE `+flag+` AND ($1 = '' OR p.country = $1) AND ($2::bigint = 0 OR p.plaza_id = $2)
				AND EXISTS (SELECT 1 FROM customer_devices d WHERE d.customer_id = p.customer_id)
				AND NOT EXISTS (SELECT 1 FROM news_push_sent x WHERE x.customer_id = p.customer_id AND x.log_id = $3)
				AND (SELECT count(*) FROM news_push_sent x WHERE x.customer_id = p.customer_id
					AND x.day = coalesce(rd.day, $4::date) AND x.kind = $5) < $6
			ORDER BY p.customer_id LIMIT $7`, p.cc, p.plaza, p.id, p.day, p.kind, most, newsPushTurn, readerCCs, readerDays)
		if err != nil {
			return sent, err
		}
		readers, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (reader, error) {
			var x reader
			return x, r.Scan(&x.id, &x.day)
		})
		if err != nil {
			return sent, err
		}
		m := PushMessage{TitleKey: "sys.push.news", Body: firstRunes(oneLine(p.title), newsPushRunes),
			Tag: fmt.Sprintf("news-%d", p.article), URL: fmt.Sprintf("/news/%d?from=push", p.article)}
		if p.kind == "alert" && p.alert {
			m.TitleKey = "sys.push.news_alert"
		} else if p.kind == "daily" {
			m.TitleKey = "sys.push.news_daily"
		}
		n := 0
		for _, c := range readers {
			tag, err := a.DB.Exec(ctx, `INSERT INTO news_push_sent (customer_id, log_id, kind, day) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
				c.id, p.id, p.kind, c.day)
			if err != nil {
				return sent, err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if err := a.pushCustomer(ctx, c.id, m); err != nil {
				// a browser that could not be reached is not the others' loss
				log.Printf("news push %d to customer %d: %v", p.id, c.id, err)
			}
			n++
		}
		sent += n
		if _, err := a.DB.Exec(ctx, `UPDATE news_push_log SET sent = sent + $2, done_at = CASE WHEN $3 THEN now() END WHERE id=$1`,
			p.id, n, len(readers) < newsPushTurn); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// ---- passing a news on, and what it brings (§5.5, §6.8) ----

const newsCodeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

var newsCodeRe = regexp.MustCompile(`^[A-Za-z0-9]{8}$`)

func newsShareCode() string {
	b := make([]byte, 8)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(newsCodeLetters))))
		b[i] = newsCodeLetters[n.Int64()]
	}
	return string(b)
}

var errNewsCode = ErrValidation("a share code is eight letters or digits, not used before")

// newsShared counts a news passed on, and gives the way it went its code: a
// new one, or the one the page made up (so that the link is ready while the
// tap that copies or shares it lasts, without waiting for us).
func (a *App) newsShared(ctx context.Context, q Querier, id int64, way, want string) (string, error) {
	if want != "" && !newsCodeRe.MatchString(want) {
		return "", errNewsCode
	}
	for range 5 {
		code := want
		if code == "" {
			code = newsShareCode()
		}
		tag, err := q.Exec(ctx, `INSERT INTO news_shares (code, article_id, way) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, code, id, way)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() == 1 {
			_, err = q.Exec(ctx, `UPDATE news_articles SET shares = shares + 1 WHERE id=$1`, id)
			return code, err
		}
		if want != "" {
			return "", errNewsCode
		}
	}
	return "", fmt.Errorf("no free share code")
}

// NewsReader is who opened a news, as far as the request tells: a customer,
// or an address and a browser; the country the address is in when the
// network in front says so.
type NewsReader struct {
	CustomerID int64
	IP, Agent  string
	IPCountry  string
	// Country: the country whose news they read, when the address's is not known
	Country string
}

// NewsViewIn is a reading: the share code of the link it came by, where it
// came from (a search engine, a link passed on, a push), and whether it is
// the reader getting to the end.
type NewsViewIn struct {
	S    string `json:"s"`
	From string `json:"from"`
	Done bool   `json:"done"`
}

// who is a reader once a day: the customer, or the address hashed with a
// key of the day, so that no day's can be matched to another's. The browser
// is not part of it: a new one each time would count again (review R26).
func (a *App) newsWho(r NewsReader, day time.Time) string {
	if r.CustomerID != 0 {
		return "c:" + strconv.FormatInt(r.CustomerID, 10)
	}
	return "h:" + a.derive("news-reader:"+day.Format("2006-01-02"), []byte(r.IP))[:22]
}

// newsAnonReadsPerDay: the readings one address counts a day, when nobody
// signed in reads, over all the news; more are not counted (review R26).
const newsAnonReadsPerDay = 100

// ViewNews counts a reading (§6.8): one a person a day, where it came from,
// the code it came by; and the person's address in the month's count of
// its country. Getting to the end is counted once too.
func (a *App) ViewNews(ctx context.Context, id int64, r NewsReader, in NewsViewIn) error {
	var shown bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_articles WHERE id=$1 AND status='published')`, id).Scan(&shown); err != nil {
		return err
	}
	if !shown {
		return nil
	}
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	who := a.newsWho(r, day)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Done {
			tag, err := tx.Exec(ctx, `INSERT INTO news_seen (article_id, kind, who, day) VALUES ($1, 'done', $2, $3) ON CONFLICT DO NOTHING`, id, who, day)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO news_stats_daily (article_id, day, done) VALUES ($1, $2, 1)
				ON CONFLICT (article_id, day) DO UPDATE SET done = news_stats_daily.done + 1`, id, day)
			return err
		}
		// the month's addresses, by where they are (§2.3): an address that
		// reached us counts whether or not its reading was counted today
		// (one address is one reader a day, review R26, but it may come from
		// another country, as behind a VPN)
		cc := strings.ToUpper(firstNonEmpty(r.IPCountry, r.Country))
		if r.IP != "" && len(cc) == 2 {
			month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
			ipWho := a.derive("news-ip:"+month.Format("2006-01"), []byte(r.IP))[:22]
			if _, err := tx.Exec(ctx, `INSERT INTO news_ip_month (month, country, who) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
				month, cc, ipWho); err != nil {
				return err
			}
		}
		code := ""
		if newsCodeRe.MatchString(in.S) {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_shares WHERE code=$1 AND article_id=$2)`, in.S, id).Scan(&ok); err != nil {
				return err
			}
			if ok {
				code = in.S
			}
		}
		// a code opened: once a reader a day for each code, apart from the
		// reading (several people behind one address are one reader of
		// it, review R26, but each link passed on to them was opened)
		if code != "" {
			opener := "o:" + a.derive("news-open:"+day.Format("2006-01-02"), []byte(who+"/"+code))[:22]
			tag, err := tx.Exec(ctx, `INSERT INTO news_seen (article_id, kind, who, day) VALUES ($1, 'open', $2, $3) ON CONFLICT DO NOTHING`,
				id, opener, day)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if _, err := tx.Exec(ctx, `INSERT INTO news_share_daily (code, day, opens) VALUES ($1, $2, 1)
					ON CONFLICT (code, day) DO UPDATE SET opens = news_share_daily.opens + 1`, code, day); err != nil {
					return err
				}
			}
		}
		if r.CustomerID == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM news_seen WHERE who=$1 AND day=$2 AND kind='read'`, who, day).Scan(&n); err != nil {
				return err
			}
			if n >= newsAnonReadsPerDay {
				return nil
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO news_seen (article_id, kind, who, day) VALUES ($1, 'read', $2, $3) ON CONFLICT DO NOTHING`, id, who, day)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		search, share, push := in.From == "search", code != "", in.From == "push"
		if _, err := tx.Exec(ctx, `INSERT INTO news_stats_daily (article_id, day, reads, from_search, from_share, from_push) VALUES ($1, $2, 1, $3, $4, $5)
			ON CONFLICT (article_id, day) DO UPDATE SET reads = news_stats_daily.reads + 1, from_search = news_stats_daily.from_search + $3,
				from_share = news_stats_daily.from_share + $4, from_push = news_stats_daily.from_push + $5`,
			id, day, b2i(search), b2i(share), b2i(push)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET views = views + 1 WHERE id=$1`, id); err != nil {
			return err
		}
		return nil
	})
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// NewsShareSignup counts a new customer who came by a news passed on: their
// account is a day old at most, and the code was opened within the week.
func (a *App) NewsShareSignup(ctx context.Context, customerID int64, code string) error {
	if !newsCodeRe.MatchString(code) {
		return nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var fresh, opened bool
		err := tx.QueryRow(ctx, `SELECT c.created_at > now() - make_interval(hours => $3),
				EXISTS (SELECT 1 FROM news_share_daily d WHERE d.code = $2 AND d.opens > 0 AND d.day >= current_date - 7)
			FROM customers c WHERE c.id=$1`, customerID, code, newsSignupHours).Scan(&fresh, &opened)
		if isNoRows(err) || err == nil && (!fresh || !opened) {
			return nil
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO news_share_signups (customer_id, code) VALUES ($1, $2) ON CONFLICT DO NOTHING`, customerID, code)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO news_share_daily (code, day, signups) VALUES ($1, current_date, 1)
			ON CONFLICT (code, day) DO UPDATE SET signups = news_share_daily.signups + 1`, code)
		return err
	})
}

// newsStatsCleanup goes with the daily clean-up: the marks behind the daily
// counts, the month's addresses after a year, who was pushed what after a week.
var newsStatsCleanup = []string{
	`DELETE FROM news_seen WHERE day < current_date - 2`,
	`DELETE FROM news_ip_month WHERE month < current_date - interval '13 months'`,
	`DELETE FROM news_push_sent WHERE day < current_date - 7`,
	// a code nobody opened in a month was only counted (review R26)
	`DELETE FROM news_shares s WHERE s.created_at < now() - interval '30 days'
		AND NOT EXISTS (SELECT 1 FROM news_share_daily d WHERE d.code = s.code)
		AND NOT EXISTS (SELECT 1 FROM news_share_signups u WHERE u.code = s.code)`,
}

// ---- "今日要闻" on the mall's home (§5.1) ----

// NewsToday are the few important news of the reader's city and country of
// the last two days: pinned, or marked 头条 or 重要; none when the channel is
// closed in the country.
func (a *App) NewsToday(ctx context.Context, v NewsViewer) ([]NewsCard, error) {
	if v.PlazaID != 0 {
		err := a.DB.QueryRow(ctx, `SELECT country_code FROM plazas WHERE id=$1`, v.PlazaID).Scan(&v.Country)
		if isNoRows(err) {
			v.PlazaID = 0
		} else if err != nil {
			return nil, err
		}
	}
	v.Country = strings.ToUpper(v.Country)
	out := []NewsCard{}
	if v.Country == "" {
		return out, nil
	}
	on, err := a.newsOn(ctx, v.Country)
	if err != nil || !on {
		return out, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE `+newsShownSQL+newsLiveSQL+` AND n.scope <> 'global' AND n.kind <> 'link'
			AND n.published_at > now() - interval '48 hours' AND (n.weight IN ('top', 'important') OR n.pinned_until > now())
		ORDER BY (n.scope = 'city') DESC, (n.pinned_until > now()) IS TRUE DESC, CASE n.weight WHEN 'top' THEN 0 ELSE 1 END, n.published_at DESC
		LIMIT $3`, v.Country, v.PlazaID, newsTodayMax)
	if err != nil {
		return nil, err
	}
	return a.scanNewsCards(ctx, rows, v.Lang)
}

// ---- 新闻数据 (§6.8) ----

// NewsStatsQuery is the days looked at, ending today.
type NewsStatsQuery struct {
	Days int
}

// NewsStatDay is a day of the news.
type NewsStatDay struct {
	Day   string `json:"day"`
	Reads int    `json:"reads"`
	Done  int    `json:"done"`
}

// NewsStatRow is a line of a summary: a section, a country, a source, an editor.
type NewsStatRow struct {
	Name     string  `json:"name"`
	Code     string  `json:"code,omitempty"`
	Articles int     `json:"articles"`
	Reads    int     `json:"reads"`
	AvgReads float64 `json:"avg_reads,omitempty"`
}

// NewsStatArticle is what a news did in the days looked at.
type NewsStatArticle struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Kind        string         `json:"kind"`
	Section     string         `json:"section"`
	PublishedAt *time.Time     `json:"published_at"`
	Status      string         `json:"status"`
	Reads       int            `json:"reads"`
	Done        int            `json:"done"`
	FromSearch  int            `json:"from_search"`
	FromShare   int            `json:"from_share"`
	FromPush    int            `json:"from_push"`
	Likes       int            `json:"likes"`
	Comments    int            `json:"comments"`
	Saves       int            `json:"saves"`
	Shares      int            `json:"shares"`
	Ways        map[string]int `json:"ways"`
	Signups     int            `json:"signups"`
}

// NewsIPCount is a country's addresses in a month.
type NewsIPCount struct {
	Country string `json:"country"`
	Month   string `json:"month"`
	IPs     int    `json:"ips"`
}

// NewsStatsPage is the data page (§6.8).
type NewsStatsPage struct {
	From     string            `json:"from"`
	To       string            `json:"to"`
	Days     []NewsStatDay     `json:"days"`
	Total    NewsStatArticle   `json:"total"`
	Sections []NewsStatRow     `json:"sections"`
	Sources  []NewsStatRow     `json:"sources"`
	Editors  []NewsStatRow     `json:"editors"`
	IPs      []NewsIPCount     `json:"ips"`
	Articles []NewsStatArticle `json:"articles"`
	// Singapore: its addresses this month and last, against the licence's 50 000 (§2.3)
	Singapore struct {
		This  int  `json:"this"`
		Last  int  `json:"last"`
		Limit int  `json:"limit"`
		Near  bool `json:"near"`
	} `json:"singapore"`
	Pushes []NewsPushRow `json:"pushes"`
}

// NewsPushRow is a push sent.
type NewsPushRow struct {
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	ID      int64     `json:"article_id"`
	Country string    `json:"country"`
	City    string    `json:"city"`
	Sent    int       `json:"sent"`
	At      time.Time `json:"at"`
}

var errNewsStatsDays = ErrValidation("look at 7, 30 or 90 days")

// NewsStats is the data page of the days looked at.
func (a *App) NewsStats(ctx context.Context, d NewsDesk, q NewsStatsQuery) (*NewsStatsPage, error) {
	if !d.lead() {
		return nil, errNewsLead
	}
	if q.Days != 7 && q.Days != 30 && q.Days != 90 {
		return nil, errNewsStatsDays
	}
	now := time.Now().UTC()
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := to.AddDate(0, 0, 1-q.Days)
	out := &NewsStatsPage{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Days: []NewsStatDay{}, Sections: []NewsStatRow{},
		Sources: []NewsStatRow{}, Editors: []NewsStatRow{}, IPs: []NewsIPCount{}, Articles: []NewsStatArticle{}, Pushes: []NewsPushRow{}}
	out.Total.Ways = map[string]int{}

	// the days, each one there
	rows, err := a.DB.Query(ctx, `SELECT g::date, coalesce(sum(s.reads), 0), coalesce(sum(s.done), 0)
		FROM generate_series($1::date, $2::date, interval '1 day') g LEFT JOIN news_stats_daily s ON s.day = g::date
		GROUP BY g ORDER BY g`, from, to)
	if err != nil {
		return nil, err
	}
	out.Days, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsStatDay, error) {
		var x NewsStatDay
		var day time.Time
		err := r.Scan(&day, &x.Reads, &x.Done)
		x.Day = day.Format("2006-01-02")
		return x, err
	})
	if err != nil {
		return nil, err
	}

	// the news read in the days, or put out in them
	rows, err = a.DB.Query(ctx, `WITH st AS (
			SELECT article_id, sum(reads) reads, sum(done) done, sum(from_search) fs, sum(from_share) fsh, sum(from_push) fp
			FROM news_stats_daily WHERE day BETWEEN $1 AND $2 GROUP BY article_id),
		su AS (
			SELECT sh.article_id, sum(d.signups) signups FROM news_share_daily d JOIN news_shares sh ON sh.code = d.code
			WHERE d.day BETWEEN $1 AND $2 GROUP BY sh.article_id)
		SELECT n.id, n.title, n.kind, coalesce(s.name, ''), n.published_at, n.status, coalesce(st.reads, 0), coalesce(st.done, 0),
			coalesce(st.fs, 0), coalesce(st.fsh, 0), coalesce(st.fp, 0), n.likes,
			-- the readers' comments: the platform's accounts' are not counted (docs/OPS_API_DESIGN.md YY16)
			(SELECT count(*) FROM news_comments c WHERE c.article_id = n.id AND c.status = 'published' AND `+opsOut("c.customer_id")+`),
			n.saves, n.shares, coalesce(su.signups, 0)
		FROM news_articles n LEFT JOIN news_sections s ON s.id = n.section_id LEFT JOIN st ON st.article_id = n.id LEFT JOIN su ON su.article_id = n.id
		WHERE st.article_id IS NOT NULL OR (n.published_at >= $1 AND n.status IN ('published', 'removed'))
		ORDER BY coalesce(st.reads, 0) DESC, n.published_at DESC NULLS LAST LIMIT 200`, from, to)
	if err != nil {
		return nil, err
	}
	out.Articles, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsStatArticle, error) {
		x := NewsStatArticle{Ways: map[string]int{}}
		return x, r.Scan(&x.ID, &x.Title, &x.Kind, &x.Section, &x.PublishedAt, &x.Status, &x.Reads, &x.Done, &x.FromSearch, &x.FromShare,
			&x.FromPush, &x.Likes, &x.Comments, &x.Saves, &x.Shares, &x.Signups)
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(out.Articles))
	at := map[int64]int{}
	for i, x := range out.Articles {
		ids[i], at[x.ID] = x.ID, i
	}
	// the ways they were passed on, in the days
	rows, err = a.DB.Query(ctx, `SELECT article_id, way, count(*) FROM news_shares
		WHERE created_at >= $1 AND created_at < $2::date + 1 GROUP BY article_id, way`, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var way string
		var n int
		if err := rows.Scan(&id, &way, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.Total.Ways[way] += n
		if i, ok := at[id]; ok {
			out.Articles[i].Ways[way] = n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// the totals of the days
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(reads), 0), coalesce(sum(done), 0), coalesce(sum(from_search), 0), coalesce(sum(from_share), 0),
			coalesce(sum(from_push), 0) FROM news_stats_daily WHERE day BETWEEN $1 AND $2`, from, to).
		Scan(&out.Total.Reads, &out.Total.Done, &out.Total.FromSearch, &out.Total.FromShare, &out.Total.FromPush); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(signups), 0) FROM news_share_daily WHERE day BETWEEN $1 AND $2`, from, to).
		Scan(&out.Total.Signups); err != nil {
		return nil, err
	}
	for _, n := range out.Total.Ways {
		out.Total.Shares += n
	}

	// by section; the sources written up; the editors
	rows, err = a.DB.Query(ctx, `SELECT s.code, s.name, count(DISTINCT n.id) FILTER (WHERE n.published_at >= $1), coalesce(sum(st.reads), 0)
		FROM news_sections s LEFT JOIN news_articles n ON n.section_id = s.id AND n.status IN ('published', 'removed')
		LEFT JOIN news_stats_daily st ON st.article_id = n.id AND st.day BETWEEN $1 AND $2
		GROUP BY s.id ORDER BY s.sort, s.id`, from, to)
	if err != nil {
		return nil, err
	}
	if out.Sections, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsStatRow, error) {
		var x NewsStatRow
		return x, r.Scan(&x.Code, &x.Name, &x.Articles, &x.Reads)
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT coalesce(nullif(src->>'name', ''), '—'), count(DISTINCT n.id)
		FROM news_articles n CROSS JOIN LATERAL jsonb_array_elements(n.sources) src
		WHERE n.published_at >= $1 AND n.status IN ('published', 'removed') GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 30`, from)
	if err != nil {
		return nil, err
	}
	if out.Sources, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsStatRow, error) {
		var x NewsStatRow
		return x, r.Scan(&x.Name, &x.Articles)
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `WITH st AS (SELECT article_id, sum(reads) reads FROM news_stats_daily WHERE day BETWEEN $1 AND $2 GROUP BY article_id)
		SELECT coalesce(e.name, u.username, '—'), count(n.id), coalesce(sum(st.reads), 0)
		FROM news_articles n LEFT JOIN news_editors e ON e.user_id = n.author_id LEFT JOIN users u ON u.id = n.author_id
			LEFT JOIN st ON st.article_id = n.id
		WHERE n.published_at >= $1 AND n.status IN ('published', 'removed') GROUP BY 1 ORDER BY 2 DESC, 1`, from, to)
	if err != nil {
		return nil, err
	}
	if out.Editors, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsStatRow, error) {
		var x NewsStatRow
		err := r.Scan(&x.Name, &x.Articles, &x.Reads)
		if x.Articles > 0 {
			x.AvgReads = float64(int(float64(x.Reads)/float64(x.Articles)*10+.5)) / 10
		}
		return x, err
	}); err != nil {
		return nil, err
	}

	// the addresses of this month and the last, by country; Singapore's against its licence (§2.3)
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := this.AddDate(0, -1, 0)
	rows, err = a.DB.Query(ctx, `SELECT country, month, count(*) FROM news_ip_month WHERE month >= $1 GROUP BY country, month ORDER BY month DESC, 3 DESC`, last)
	if err != nil {
		return nil, err
	}
	if out.IPs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsIPCount, error) {
		var x NewsIPCount
		var m time.Time
		err := r.Scan(&x.Country, &m, &x.IPs)
		x.Month = m.Format("2006-01")
		return x, err
	}); err != nil {
		return nil, err
	}
	out.Singapore.Limit = newsSingaporeIPs
	for _, x := range out.IPs {
		if x.Country == "SG" {
			if x.Month == this.Format("2006-01") {
				out.Singapore.This = x.IPs
			} else {
				out.Singapore.Last = x.IPs
			}
		}
	}
	out.Singapore.Near = max(out.Singapore.This, out.Singapore.Last) >= newsSingaporeIPs*8/10

	// the pushes sent in the days
	rows, err = a.DB.Query(ctx, `SELECT l.kind, coalesce(n.title, ''), coalesce(l.article_id, 0), l.country, coalesce(p.name, ''), l.sent, l.created_at
		FROM news_push_log l LEFT JOIN news_articles n ON n.id = l.article_id LEFT JOIN plazas p ON p.id = l.plaza_id
		WHERE l.created_at >= $1 ORDER BY l.id DESC LIMIT 50`, from)
	if err != nil {
		return nil, err
	}
	if out.Pushes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsPushRow, error) {
		var x NewsPushRow
		return x, r.Scan(&x.Kind, &x.Title, &x.ID, &x.Country, &x.City, &x.Sent, &x.At)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- the news in a fan group (§5.5) ----

// errGroupNoNews: the group's owner keeps the news out of it.
var errGroupNoNews = Err(http.StatusForbidden, "GROUP_NO_NEWS", "this group does not take news")
