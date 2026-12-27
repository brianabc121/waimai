package app

// AI 搜索第四批 (docs/GEO_DESIGN.md §8, §9.4, §10): AI 抽查. Every Sunday from
// 03:00 (Manila) the platform's questions — "{city}有什么好吃的{category}外卖可以
// 在线点？" and the like, filled in for each city search engines are given,
// in Chinese, English and the city's own language — are asked of the models
// that search the web, through the relays the platform marked for it
// (Anthropic's web search tool, OpenAI's search models, Perplexity's Sonar).
// Each answer is kept with the pages it cited: whether one of them is ours
// (the mall, a store's page, a store's own domain, the company website),
// which of our stores it named, which other sites it cited. The questions
// are public and the platform's own, with nothing of a customer or an order
// (§13); the answers are kept 90 days. Off by default; a monthly cap stops
// it (Q9). The stores see the questions their city is asked and whether
// they were named (Q10).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// geoCheckMax is the most questions one run asks; more are asked in turn
	geoCheckMax = 60
	// a run starts on Sunday from 03:00 in Manila
	geoCheckZone = "Asia/Manila"
	geoCheckHour = 3
	// geoCheckPerTurn is how many answers a job asks for before it hands on
	geoCheckPerTurn = 4
	// geoCheckKeep is how long an answer's words are kept (§8.4, §13)
	geoCheckKeep = 90 * 24 * time.Hour
	// what a search costs, for the estimate (Anthropic: $10 a thousand
	// searches; OpenAI's search models and Perplexity: a fee a call, at
	// most about $0.03)
	geoAnthropicSearchUSD = 0.01
	geoCallSearchUSD      = 0.03
	// geoAskReserve is kept under the cap for the next answer
	geoAskReserve = 0.05
	// geoCheckTokens is the longest answer asked for
	geoCheckTokens = 1500
	// geoCheckQuestions is the most questions the platform may write
	geoCheckQuestions = 100
	// geoMentionWeeks is how far back a store sees (§8.5)
	geoMentionWeeks = 4
)

// GeoCheckKinds are the kinds of question (§8.2), in the order they are shown.
var GeoCheckKinds = []string{"store", "food", "jobs", "system", "brand"}

// geoCheckSystem asks the model to answer as it would anyone: the platform's
// name is not in it, nothing that would lean the answer our way.
const geoCheckSystem = `Answer the question as you would for anyone who asked it, in the language of the question. Search the web for current information and cite the pages you used. Keep the answer under 300 words.`

// GeoCheckSettings are the platform's switch, cap and languages.
type GeoCheckSettings struct {
	Enabled    bool    `json:"enabled"`
	CapUSD     float64 `json:"cap_usd"`
	LocalLangs bool    `json:"local_langs"`
}

func (a *App) geoCheckSettings(ctx context.Context, q Querier) (GeoCheckSettings, *time.Time, int, error) {
	var s GeoCheckSettings
	var on *time.Time
	var rotation int
	err := q.QueryRow(ctx, `SELECT enabled, enabled_at, cap_usd::float8, local_langs, rotation FROM geo_check_settings`).
		Scan(&s.Enabled, &on, &s.CapUSD, &s.LocalLangs, &rotation)
	return s, on, rotation, err
}

// SaveGeoCheckSettings keeps the switch, the cap and the languages.
func (a *App) SaveGeoCheckSettings(ctx context.Context, actor AdminActor, in GeoCheckSettings) (*GeoCheckView, error) {
	if math.IsNaN(in.CapUSD) || in.CapUSD < 1 || in.CapUSD > 1000 {
		return nil, ErrValidation("the monthly cap must be from 1 to 1000 dollars")
	}
	in.CapUSD = math.Round(in.CapUSD*100) / 100
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE geo_check_settings SET enabled_at = CASE WHEN $1 AND NOT enabled THEN now() ELSE enabled_at END,
				enabled = $1, cap_usd = $2, local_langs = $3, updated_at = now(), updated_by = $4`,
			in.Enabled, in.CapUSD, in.LocalLangs, nullID(actor.ID)); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "geo.check.settings", "geo_check", 0, in)
	})
	if err != nil {
		return nil, wrap("save AI check settings", err)
	}
	return a.GeoCheckStatus(ctx)
}

// ---- the questions ----

// GeoQuestion is a question as the platform wrote it.
type GeoQuestion struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Lang     string `json:"lang"`
	Text     string `json:"text"`
	Enabled  bool   `json:"enabled"`
	Position int    `json:"position"`
}

var geoPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

func (q *GeoQuestion) check() error {
	q.Text = strings.TrimSpace(q.Text)
	if !slices.Contains(GeoCheckKinds, q.Kind) {
		return ErrValidation("kind must be store, food, jobs, system or brand")
	}
	if !slices.Contains(pageLangs, q.Lang) {
		return ErrValidation("not a language of the pages: " + q.Lang)
	}
	if n := utf8.RuneCountInString(q.Text); n < 4 || n > 200 {
		return ErrValidation("a question is 4 to 200 characters")
	}
	for _, p := range geoPlaceholder.FindAllString(q.Text, -1) {
		if p != "{city}" && p != "{category}" && p != "{country}" {
			return Err(http.StatusUnprocessableEntity, "GEO_PLACEHOLDER", "only {city}, {category} and {country} are filled in: "+p)
		}
	}
	if strings.Contains(q.Text, "{category}") && !strings.Contains(q.Text, "{city}") {
		return Err(http.StatusUnprocessableEntity, "GEO_PLACEHOLDER", "{category} is a city's: the question needs {city} too")
	}
	return nil
}

func (a *App) geoQuestionsOf(ctx context.Context) ([]GeoQuestion, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, kind, lang, text, enabled, position FROM geo_check_questions ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GeoQuestion{}
	for rows.Next() {
		var q GeoQuestion
		if err := rows.Scan(&q.ID, &q.Kind, &q.Lang, &q.Text, &q.Enabled, &q.Position); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// SaveGeoQuestion adds a question (id 0) or changes one.
func (a *App) SaveGeoQuestion(ctx context.Context, actor AdminActor, id int64, in GeoQuestion) (*GeoCheckView, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM geo_check_questions`).Scan(&n); err != nil {
				return err
			}
			if n >= geoCheckQuestions {
				return ErrValidation(fmt.Sprintf("at most %d questions", geoCheckQuestions))
			}
			if err := tx.QueryRow(ctx, `INSERT INTO geo_check_questions (kind, lang, text, enabled, position)
				VALUES ($1, $2, $3, $4, (SELECT coalesce(max(position), 0) + 10 FROM geo_check_questions)) RETURNING id`,
				in.Kind, in.Lang, in.Text, in.Enabled).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE geo_check_questions SET kind = $2, lang = $3, text = $4, enabled = $5, updated_at = now()
				WHERE id = $1`, id, in.Kind, in.Lang, in.Text, in.Enabled)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		return adminAudit(ctx, tx, actor, "geo.check.question", "geo_check_question", id, in)
	})
	if err != nil {
		return nil, wrap("save AI check question", err)
	}
	return a.GeoCheckStatus(ctx)
}

// DeleteGeoQuestion takes a question off; its answers keep their words.
func (a *App) DeleteGeoQuestion(ctx context.Context, actor AdminActor, id int64) (*GeoCheckView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM geo_check_questions WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "geo.check.question_delete", "geo_check_question", id, nil)
	})
	if err != nil {
		return nil, wrap("delete AI check question", err)
	}
	return a.GeoCheckStatus(ctx)
}

// geoAsk is a question filled in, as it is asked.
type geoAsk struct {
	QuestionID int64
	Kind, Lang string
	Text       string
	PlazaID    int64
	Country    string
	City       string // in English, for the model's idea of where the asker is
	TZ         string
}

// geoCity is a city the questions are asked about: its name and its
// biggest kind of store in a language ("" when it has none), and whether
// its jobs page is given to search engines.
type geoCity struct {
	ID      int64
	Country string
	Name    func(lang string) string
	Cat     func(lang string) string
	Jobs    bool
	TZ      string
}

// localLang says a language is a country's own, not Chinese or English:
// such a question is asked only in that country's cities.
func localLang(lang string) bool { return lang != "zh" && lang != "zh-Hant" && lang != "en" }

// geoQuestions fills the questions in (§8.2): one without a place once; one
// with {country} for each country of the cities; one with {city} for each
// city, the busiest first ({category} only where the city has a kind of
// store, a jobs question only where its jobs page is given). A question in a
// country's own language is asked only in that country, and only with local.
// The questions without a city are always asked; of the others, more than
// max leave the rest for the next runs: a window from rotation. all is how
// many there are; next where the next run's window starts.
func geoQuestions(qs []GeoQuestion, cities []geoCity, local bool, rotation, max int) (asks []geoAsk, all, next int) {
	var fixed, rest []geoAsk
	fill := func(q GeoQuestion, c *geoCity, country string) (geoAsk, bool) {
		ask := geoAsk{QuestionID: q.ID, Kind: q.Kind, Lang: q.Lang, Country: country}
		r := []string{}
		if country != "" {
			r = append(r, "{country}", countryName(country, q.Lang))
		}
		if c != nil {
			name := c.Name(q.Lang)
			if name == "" {
				return ask, false
			}
			r = append(r, "{city}", name)
			if strings.Contains(q.Text, "{category}") {
				cat := c.Cat(q.Lang)
				if cat == "" {
					return ask, false
				}
				r = append(r, "{category}", cat)
			}
			ask.PlazaID, ask.City, ask.TZ = c.ID, c.Name("en"), c.TZ
		}
		ask.Text = strings.NewReplacer(r...).Replace(q.Text)
		return ask, true
	}
	for _, q := range qs {
		if !q.Enabled || (localLang(q.Lang) && !local) {
			continue
		}
		city := strings.Contains(q.Text, "{city}")
		if !city && !strings.Contains(q.Text, "{country}") {
			if ask, ok := fill(q, nil, ""); ok {
				fixed = append(fixed, ask)
			}
			continue
		}
		if city {
			continue
		}
		seen := map[string]bool{}
		for _, c := range cities {
			if seen[c.Country] || (localLang(q.Lang) && countryLangs[c.Country] != q.Lang) {
				continue
			}
			seen[c.Country] = true
			if ask, ok := fill(q, nil, c.Country); ok {
				rest = append(rest, ask)
			}
		}
	}
	for i := range cities {
		c := &cities[i]
		for _, q := range qs {
			if !q.Enabled || !strings.Contains(q.Text, "{city}") || (localLang(q.Lang) && (!local || countryLangs[c.Country] != q.Lang)) ||
				(q.Kind == "jobs" && !c.Jobs) {
				continue
			}
			if ask, ok := fill(q, c, c.Country); ok {
				rest = append(rest, ask)
			}
		}
	}
	all = len(fixed) + len(rest)
	room := max - len(fixed)
	if room < 0 {
		fixed, room = fixed[:max], 0
	}
	if len(rest) <= room {
		return append(fixed, rest...), all, 0
	}
	start := rotation % len(rest)
	for i := range room {
		fixed = append(fixed, rest[(start+i)%len(rest)])
	}
	return fixed, all, (start + room) % len(rest)
}

// geoCities are the cities search engines are given, the busiest first,
// with their names and biggest kind of store in each language.
func (a *App) geoCities(ctx context.Context) ([]geoCity, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	all, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	kinds, err := a.cityStoreKinds(ctx, 0)
	if err != nil {
		return nil, err
	}
	zones, err := a.cityZones(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := mallCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	locs := map[string]*platformLocale{}
	catName := func(code, lang string) string {
		for _, k := range cats {
			if k.Code != code {
				continue
			}
			if lang == "zh" {
				return k.Name
			}
			loc := locs[lang]
			if loc == nil {
				if loc, err = loadPlatformLocale(ctx, a.DB, lang); err != nil {
					return ""
				}
				locs[lang] = loc
			}
			return firstOf(loc.text("mall_category", k.ID, "name", k.Name, k.NameEn), k.Name)
		}
		return ""
	}
	var out []geoCity
	for _, c := range all {
		if !c.listed(rules) || (a.geoCitiesOnly != nil && !slices.Contains(a.geoCitiesOnly, c.ID)) {
			continue
		}
		// the kind with the most stores, the first in the platform's order of equal ones
		top, n := "", 0
		for _, k := range cats {
			if m := kinds[c.ID][k.Code].N; m > n {
				top, n = k.Code, m
			}
		}
		tz := "UTC"
		if z := zones[c.ID]; z != nil {
			tz = z.String()
		}
		out = append(out, geoCity{ID: c.ID, Country: c.Country, Name: c.nameIn, Jobs: c.jobsListed(rules), TZ: tz,
			Cat: func(lang string) string {
				if top == "" {
					return ""
				}
				return catName(top, lang)
			}})
	}
	return out, nil
}

// ---- the lines that search ----

// geoLine is a relay that answers web search questions.
type geoLine struct {
	RelayID int64  `json:"relay_id"`
	Name    string `json:"name"`
	Model   string `json:"model"`
	// Protocol: anthropic or openai
	Protocol string `json:"protocol"`
	// Ready: it has a key that can be used now; WebOK what its test found
	Ready bool  `json:"ready"`
	WebOK *bool `json:"web_ok"`
}

// geoLines are the relays marked to search (§8.3), in the pool's order.
func (a *App) geoLines(ctx context.Context) ([]geoLine, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, name, web_model, protocol, web_ok FROM ai_relays
		WHERE deleted_at IS NULL AND enabled AND web_model <> '' ORDER BY tier, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []geoLine{}
	g := a.aiGateway()
	for rows.Next() {
		var l geoLine
		if err := rows.Scan(&l.RelayID, &l.Name, &l.Model, &l.Protocol, &l.WebOK); err != nil {
			return nil, err
		}
		l.Ready = g.webLine(l.RelayID) != nil
		out = append(out, l)
	}
	return out, rows.Err()
}

// webLine is a line of the relay to ask a web search question on: a key
// the administrator has on and the pool has not turned off, one that is
// not resting first.
func (g *modelGateway) webLine(relayID int64) *relayLine {
	if g == nil {
		return nil
	}
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	now := g.rt.now()
	var best *relayLine
	for _, l := range g.lines {
		if l.relayID != relayID || l.webModel == "" || !l.on() {
			continue
		}
		k := g.rt.key(l.keyID)
		if k.state != "ok" {
			continue
		}
		if k.phase(now) == "ok" {
			return l
		}
		if best == nil {
			best = l
		}
	}
	return best
}

// ---- a run ----

// geoWeek is the Sunday whose 03:00 (Manila) last came at or before now:
// the week a run is of.
func geoWeek(now time.Time) time.Time {
	loc, err := time.LoadLocation(geoCheckZone)
	if err != nil {
		loc = time.UTC
	}
	l := now.In(loc)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -int(l.Weekday()))
	if day.Add(geoCheckHour * time.Hour).After(l) {
		day = day.AddDate(0, 0, -7)
	}
	return day
}

// geoNextAt is when the next scheduled run starts.
func geoNextAt(now time.Time) time.Time {
	return geoWeek(now).AddDate(0, 0, 7).Add(geoCheckHour * time.Hour)
}

// geoMonthStart is the start of the month (Manila) the cap counts.
func geoMonthStart(now time.Time) time.Time {
	loc, err := time.LoadLocation(geoCheckZone)
	if err != nil {
		loc = time.UTC
	}
	l := now.In(loc)
	return time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
}

func (a *App) geoSpent(ctx context.Context, q Querier, now time.Time) (float64, error) {
	var spent float64
	err := q.QueryRow(ctx, `SELECT coalesce(sum(cost_usd), 0)::float8 FROM geo_check_answers WHERE asked_at >= $1`,
		geoMonthStart(now)).Scan(&spent)
	return spent, err
}

var errGeoRunning = Err(http.StatusConflict, "GEO_CHECK_RUNNING", "a run is going on: wait for it to end")

// StartGeoCheck starts a run now ("现在跑一次").
func (a *App) StartGeoCheck(ctx context.Context, actor AdminActor) (*GeoCheckView, error) {
	if _, err := a.startGeoCheck(ctx, "manual", actor.ID, time.Now()); err != nil {
		return nil, err
	}
	if err := adminAudit(ctx, a.DB, actor, "geo.check.run", "geo_check", 0, nil); err != nil {
		return nil, err
	}
	return a.GeoCheckStatus(ctx)
}

// startGeoCheck makes a run: the questions filled in, asked of each line
// that searches, and the job that asks them. A scheduled run that finds no
// line makes none; one at the cap is kept as capped, so the week is done.
func (a *App) startGeoCheck(ctx context.Context, trigger string, by int64, now time.Time) (int64, error) {
	lines, err := a.geoLines(ctx)
	if err != nil {
		return 0, err
	}
	lines = slices.DeleteFunc(lines, func(l geoLine) bool { return !l.Ready })
	if len(lines) == 0 {
		if trigger == "schedule" {
			return 0, nil
		}
		return 0, Err(http.StatusUnprocessableEntity, "GEO_CHECK_NO_LINE",
			"no relay can search the web: mark one in 模型接入 with its web search model")
	}
	qs, err := a.geoQuestionsOf(ctx)
	if err != nil {
		return 0, err
	}
	cities, err := a.geoCities(ctx)
	if err != nil {
		return 0, err
	}
	var runID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		set, _, rotation, err := a.geoCheckSettings(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM geo_check_settings FOR UPDATE`); err != nil {
			return err
		}
		var running bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM geo_check_runs WHERE status = 'running')`).Scan(&running); err != nil {
			return err
		}
		if running {
			return errGeoRunning
		}
		spent, err := a.geoSpent(ctx, tx, now)
		if err != nil {
			return err
		}
		week := geoWeek(now).Format(time.DateOnly)
		if spent+geoAskReserve > set.CapUSD {
			if trigger == "manual" {
				return Err(http.StatusConflict, "GEO_CHECK_CAP", fmt.Sprintf("this month's cap ($%.2f) is reached", set.CapUSD))
			}
			return tx.QueryRow(ctx, `INSERT INTO geo_check_runs (week, trigger, status, finished_at, started_by)
				VALUES ($1, $2, 'capped', now(), $3) RETURNING id`, week, trigger, nullID(by)).Scan(&runID)
		}
		asks, _, next := geoQuestions(qs, cities, set.LocalLangs, rotation, geoCheckMax)
		if len(asks) == 0 {
			if trigger == "manual" {
				return ErrValidation("no question to ask: turn one on")
			}
			return nil
		}
		if err := tx.QueryRow(ctx, `INSERT INTO geo_check_runs (week, trigger, questions, lines, started_by)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, week, trigger, len(asks), len(lines), nullID(by)).Scan(&runID); err != nil {
			return err
		}
		// the same question of each line one after the other, so a run cut
		// short by the cap still compares the lines
		for _, q := range asks {
			for _, l := range lines {
				if _, err := tx.Exec(ctx, `INSERT INTO geo_check_answers (run_id, question_id, kind, lang, question, plaza_id, country,
						relay_id, relay_name, model)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, runID, nullID(q.QuestionID), q.Kind, q.Lang, q.Text,
					nullID(q.PlazaID), q.Country, l.RelayID, l.Name, l.Model); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE geo_check_settings SET rotation = $1`, next); err != nil {
			return err
		}
		return enqueue(ctx, tx, "geo_check", geoCheckJob{Run: runID})
	})
	if err != nil {
		return 0, err
	}
	return runID, nil
}

type geoCheckJob struct {
	Run int64 `json:"run"`
}

// runGeoCheck asks a few of the run's questions, and hands the rest on to
// a job of its own; it stops at the cap or when the check is turned off.
func (a *App) runGeoCheck(ctx context.Context, p geoCheckJob) error {
	for range geoCheckPerTurn {
		var status string
		if err := a.DB.QueryRow(ctx, `SELECT status FROM geo_check_runs WHERE id = $1`, p.Run).Scan(&status); err != nil {
			if isNoRows(err) {
				return nil
			}
			return err
		}
		if status != "running" {
			return nil
		}
		set, _, _, err := a.geoCheckSettings(ctx, a.DB)
		if err != nil {
			return err
		}
		if !set.Enabled {
			return a.endGeoRun(ctx, p.Run, "stopped")
		}
		spent, err := a.geoSpent(ctx, a.DB, time.Now())
		if err != nil {
			return err
		}
		if spent+geoAskReserve > set.CapUSD {
			return a.endGeoRun(ctx, p.Run, "capped")
		}
		var id int64
		err = a.DB.QueryRow(ctx, `SELECT id FROM geo_check_answers WHERE run_id = $1 AND status = 'pending' ORDER BY id LIMIT 1`,
			p.Run).Scan(&id)
		if isNoRows(err) {
			return a.endGeoRun(ctx, p.Run, "done")
		}
		if err != nil {
			return err
		}
		if err := a.askGeo(ctx, p.Run, id); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return enqueue(ctx, tx, "geo_check", p) })
}

// endGeoRun ends a run; what it did not ask is left as skipped.
func (a *App) endGeoRun(ctx context.Context, runID int64, status string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE geo_check_answers SET status = 'skipped' WHERE run_id = $1 AND status = 'pending'`, runID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE geo_check_runs SET status = $2, finished_at = now() WHERE id = $1 AND status = 'running'`, runID, status)
		return err
	})
}

// askGeo asks one question of its line and keeps what the answer says.
func (a *App) askGeo(ctx context.Context, runID, id int64) error {
	var ans struct {
		question, kind, lang, country, model string
		relay, plaza                         *int64
	}
	if err := a.DB.QueryRow(ctx, `SELECT question, kind, lang, country, model, relay_id, plaza_id FROM geo_check_answers WHERE id = $1`, id).
		Scan(&ans.question, &ans.kind, &ans.lang, &ans.country, &ans.model, &ans.relay, &ans.plaza); err != nil {
		return err
	}
	fail := func(msg string) error {
		_, err := a.DB.Exec(ctx, `UPDATE geo_check_answers SET status = 'failed', error = $2, asked_at = now() WHERE id = $1`, id, firstRunes(msg, 300))
		return err
	}
	g := a.aiGateway()
	var line *relayLine
	if ans.relay != nil {
		line = g.webLine(*ans.relay)
	}
	if line == nil {
		return fail("the relay has no key that can be used now")
	}
	place := aiPlace{Country: ans.country}
	if ans.plaza != nil {
		var name, tz string
		_ = a.DB.QueryRow(ctx, `SELECT coalesce(nullif(names->>'en', ''), name) FROM plazas WHERE id = $1`, *ans.plaza).Scan(&name)
		if zones, err := a.cityZones(ctx); err == nil && zones[*ans.plaza] != nil {
			tz = zones[*ans.plaza].String()
		}
		place.City, place.Timezone = name, tz
	}
	actx, cancel := context.WithTimeout(withAIUse(ctx, AIUse{Feature: "geo_check", ActorKind: "system", RefKind: "geo_check",
		RefID: runID, RefItemID: id, Detail: firstRunes(ans.question, 100), Priority: "background"}), 3*time.Minute)
	defer cancel()
	res, err := g.Call(actx, aiRequest{Model: ans.model, System: geoCheckSystem, Parts: []aiPart{{Text: ans.question}},
		MaxTokens: geoCheckTokens, WebSearch: true, Place: place, Line: line.keyID})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fail(asAIError(err).Error())
	}
	site, err := a.geoSiteOf(ctx)
	if err != nil {
		return err
	}
	var plaza int64
	if ans.plaza != nil {
		plaza = *ans.plaza
	}
	brands, err := a.geoBrandNames(ctx, plaza)
	if err != nil {
		return err
	}
	an := geoAnalyze(res.Text, res.Citations, site, brands)
	cost := geoCost(ans.model, line.protocol, res)
	cites, _ := json.Marshal(nonNil(res.Citations))
	ours, _ := json.Marshal(an.Ours)
	quotes, _ := json.Marshal(an.Quotes)
	_, err = a.DB.Exec(ctx, `UPDATE geo_check_answers SET status = 'ok', error = '', answer = $2, citations = $3, ours = $4, cited = $5,
			named = $6, brands = $7, quotes = $8, other_hosts = $9, searches = $10, cost_usd = $11, asked_at = now(),
			model = CASE WHEN $12 <> '' THEN $12 ELSE model END
		WHERE id = $1`, id, firstRunes(res.Text, 20000), cites, ours, an.Cited, an.Named, an.Brands, quotes, an.Others, res.Searches,
		cost, firstRunes(res.Model, 100))
	return err
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// geoCost is what an answer cost at list prices: its tokens (a model
// without a known price at $3 and $15 a million) and its searches.
func geoCost(model, protocol string, res *aiResult) float64 {
	c, ok := aiCost(model, res.InputTokens, res.OutputTokens, res.CacheRead, res.CacheWrite)
	if !ok {
		c = (float64(res.promptTokens())*3 + float64(res.OutputTokens)*15) / 1e6
	}
	if protocol == "anthropic" {
		c += float64(res.Searches) * geoAnthropicSearchUSD
	} else {
		c += geoCallSearchUSD
	}
	return math.Round(c*1e6) / 1e6
}

// ---- what an answer says ----

// geoSite is what tells our pages: the mall's host, the company website's,
// the domain the stores' own pages are under, and the brand of a store's
// page found by its address.
type geoSite struct {
	Mall, Site, StoreDomain string
	BySlug                  func(slug string) int64
	ByNo                    func(no int) int64
	ByDomain                func(host string) int64
}

func (a *App) geoSiteOf(ctx context.Context) (*geoSite, error) {
	host := func(raw string) string {
		if u, err := url.Parse(raw); err == nil {
			return geoHost(u.Host)
		}
		return ""
	}
	one := func(sql string, arg any) int64 {
		var id int64
		if err := a.DB.QueryRow(ctx, sql, arg).Scan(&id); err != nil {
			return 0
		}
		return id
	}
	mall := host(a.PublicBaseURL)
	if mall == "" {
		// a test site, which has no address of its own (PUBLIC_BASE_URL
		// unset): its pages are on this machine
		mall = "localhost"
	}
	return &geoSite{Mall: mall, Site: host(a.SiteURL), StoreDomain: a.siteDomain(),
		BySlug: func(slug string) int64 {
			return one(`SELECT id FROM brands WHERE slug = $1 AND status = 'active'`, slug)
		},
		ByNo: func(no int) int64 {
			return one(`SELECT id FROM brands WHERE store_no = $1 AND status = 'active'`, no)
		},
		ByDomain: func(h string) int64 {
			return one(`SELECT br.id FROM branch_domains d JOIN brands br ON br.branch_id = d.branch_id AND br.is_main AND br.status = 'active'
				WHERE d.domain = $1 AND d.status = 'active'`, h)
		}}, nil
}

// geoHost is a host as it is compared: lower case, without the port and www.
func geoHost(h string) string {
	return strings.TrimPrefix(normHost(h), "www.")
}

// GeoOurs is a page of ours an answer cited.
type GeoOurs struct {
	URL     string `json:"url"`
	Kind    string `json:"kind"` // store, city, jobs, market, plaza, news, mall, site
	BrandID int64  `json:"brand_id,omitempty"`
}

// classify says whether a page is ours, and what it is.
func (s *geoSite) classify(raw string) (GeoOurs, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return GeoOurs{}, false
	}
	h := geoHost(u.Host)
	o := GeoOurs{URL: raw}
	switch {
	case s.Site != "" && h == s.Site:
		o.Kind = "site"
	case s.Mall != "" && h == s.Mall:
		_, p := splitLang(u.Path)
		parts := strings.Split(strings.Trim(p, "/"), "/")
		switch {
		case len(parts) >= 3 && parts[0] == "mall" && parts[1] == "s":
			o.Kind = "mall"
			if s.BySlug != nil {
				if id := s.BySlug(parts[2]); id > 0 {
					o.Kind, o.BrandID = "store", id
				}
			}
		case len(parts) >= 2 && parts[0] == "mall" && len(parts[1]) == 2:
			o.Kind = "city"
		case slices.Contains([]string{"jobs", "market", "plaza", "news"}, parts[0]):
			o.Kind = parts[0]
		case parts[0] == "events" || parts[0] == "directory" || parts[0] == "homes":
			// 活动召集, 黄页 and 房屋, channels of the plaza
			o.Kind = "plaza"
		default:
			o.Kind = "mall"
		}
	default:
		if no, ok := storeNoOf(h, s.StoreDomain); ok && s.ByNo != nil {
			if id := s.ByNo(no); id > 0 {
				o.Kind, o.BrandID = "store", id
				return o, true
			}
		}
		if s.ByDomain != nil {
			if id := s.ByDomain(h); id > 0 {
				o.Kind, o.BrandID = "store", id
				return o, true
			}
		}
		return GeoOurs{}, false
	}
	return o, true
}

// geoBrand is one of our stores' brands an answer may name.
type geoBrand struct {
	ID     int64
	Name   string
	NameEn string
}

// geoBrandNames are the brands of a city's stores, by the names an answer
// may use; none for a question of no city.
func (a *App) geoBrandNames(ctx context.Context, plazaID int64) ([]geoBrand, error) {
	if plazaID == 0 {
		return nil, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT br.id, br.name, br.name_en FROM `+cityStoreFrom+` JOIN `+plazaCityOf+`
			JOIN brands br ON br.branch_id = b.id AND br.status = 'active' AND br.delivery AND br.mall_visible
		WHERE pc.plaza_id = $1 AND `+cityStoreSQL+` ORDER BY br.id`, plazaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []geoBrand
	for rows.Next() {
		var b geoBrand
		if err := rows.Scan(&b.ID, &b.Name, &b.NameEn); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// geoPlatformNames are the names an answer calls the platform by.
var geoPlatformNames = []string{"河马点餐", "河馬點餐", platformNameEn}

// geoAnalysis is what an answer says of us.
type geoAnalysis struct {
	Ours   []GeoOurs
	Cited  bool
	Named  bool
	Brands []int64
	Quotes map[string]string // brand id → the sentence
	Others []string
}

// geoAnalyze reads an answer (§8.4): the pages of ours among its
// citations, our name in it, our stores it named or cited (with the
// sentence that names each), and the other sites it cited, each once.
func geoAnalyze(text string, cites []aiCitation, site *geoSite, brands []geoBrand) geoAnalysis {
	an := geoAnalysis{Ours: []GeoOurs{}, Brands: []int64{}, Quotes: map[string]string{}, Others: []string{}}
	add := func(id int64) {
		if !slices.Contains(an.Brands, id) {
			an.Brands = append(an.Brands, id)
		}
	}
	for _, c := range cites {
		if o, ok := site.classify(c.URL); ok {
			an.Ours = append(an.Ours, o)
			an.Cited = true
			if o.BrandID > 0 {
				add(o.BrandID)
			}
			continue
		}
		if u, err := url.Parse(c.URL); err == nil {
			if h := geoHost(u.Host); h != "" && !slices.Contains(an.Others, h) {
				an.Others = append(an.Others, h)
			}
		}
	}
	for _, n := range geoPlatformNames {
		if i, _ := geoFind(text, n); i >= 0 {
			an.Named = true
			break
		}
	}
	for _, b := range brands {
		for _, n := range []string{b.Name, b.NameEn} {
			if !geoNameable(n) {
				continue
			}
			// the length of what was found, not of the name as kept (it may
			// have spaces at its ends; review 5b80f72 B27-9)
			if i, m := geoFind(text, n); i >= 0 {
				add(b.ID)
				an.Quotes[strconv.FormatInt(b.ID, 10)] = geoSentence(text, i, m)
				break
			}
		}
	}
	return an
}

// geoNameable says a store's name can be looked for in an answer: two
// characters at least of Chinese and the like, four of letters, so that a
// store called "A1" does not match every answer.
func geoNameable(n string) bool {
	n = strings.TrimSpace(n)
	wide := false
	for _, r := range n {
		if r > 0x2E7F {
			wide = true
			break
		}
	}
	if wide {
		return utf8.RuneCountInString(n) >= 2
	}
	return utf8.RuneCountInString(n) >= 4
}

// geoFind is where name first is in text (a byte offset) and how many
// bytes of text it takes, -1 when it is not: letters without regard to
// case and as whole words, Chinese as it is.
func geoFind(text, name string) (int, int) {
	name = strings.TrimSpace(name)
	if name == "" {
		return -1, 0
	}
	lt, ln := strings.ToLower(text), strings.ToLower(name)
	if len(lt) != len(text) {
		// a lower case that changes the length: as it is written
		lt, ln = text, name
	}
	letter := func(r rune) bool { return r < 0x2E80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	for from := 0; from < len(lt); {
		i := strings.Index(lt[from:], ln)
		if i < 0 {
			return -1, 0
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(lt[:i])
		after, _ := utf8.DecodeRuneInString(lt[i+len(ln):])
		first, _ := utf8.DecodeRuneInString(ln)
		last, _ := utf8.DecodeLastRuneInString(ln)
		if (i == 0 || !letter(first) || !letter(before)) && (i+len(ln) == len(lt) || !letter(last) || !letter(after)) {
			return i, len(ln)
		}
		from = i + len(ln)
	}
	return -1, 0
}

// geoSentence is the sentence of text around the name at [at, at+n), at
// most 200 characters, for the store to read.
// geoMarks are what an answer marks its text with: bold, and the numbers
// of the pages it cites.
var geoMarks = regexp.MustCompile(`[ \t]*(\[\d+\])+|\*\*|__`)

func geoSentence(text string, at, n int) string {
	at = max(0, min(at, len(text)))
	n = max(0, min(n, len(text)-at))
	start := 0
	if i := strings.LastIndexAny(text[:at], "。！？!?\n"); i >= 0 {
		_, w := utf8.DecodeRuneInString(text[i:])
		start = i + w
	}
	if i := strings.LastIndex(text[:at], ". "); i >= 0 && i+2 > start {
		start = i + 2
	}
	end, rest := len(text), text[at+n:]
	if i := strings.IndexAny(rest, "。！？!?\n"); i >= 0 {
		_, w := utf8.DecodeRuneInString(rest[i:])
		end = at + n + i + w
	}
	if i := strings.Index(rest, ". "); i >= 0 && at+n+i+1 < end {
		end = at + n + i + 1
	}
	s := text[start:end]
	// the list's and heading's marks before it, never into the name (a
	// store called "#1 Burger"; review 5b80f72 B27-1)
	lead := min(len(s)-len(strings.TrimLeft(s, " \t*-•#>")), at-start)
	trimmed := s[lead:]
	// without the answer's marks (bold, the [1] of a cited page), and where
	// the name is in what is kept, in characters
	off := at - start - lead
	before, after := geoMarks.ReplaceAllString(trimmed[:off], ""), geoMarks.ReplaceAllString(trimmed[off:], "")
	pos := utf8.RuneCountInString(before)
	rs := []rune(strings.TrimSpace(before + after))
	if len(rs) <= 200 {
		return string(rs)
	}
	from := max(0, min(pos-80, len(rs)-200))
	out := string(rs[from : from+200])
	if from > 0 {
		out = "…" + out
	}
	if from+200 < len(rs) {
		out += "…"
	}
	return out
}

// ---- the platform's tab ----

// GeoCheckView is the platform's "AI 抽查" tab (§10, 效果图 07).
type GeoCheckView struct {
	Settings  GeoCheckSettings `json:"settings"`
	Lines     []geoLine        `json:"lines"`
	SpentUSD  float64          `json:"spent_usd"`
	Questions []GeoQuestion    `json:"questions"`
	// Planned are the questions a run asks now (at most 60), All before the
	// cap, ByLang how many of them in each language
	Planned int            `json:"planned"`
	All     int            `json:"all"`
	ByLang  map[string]int `json:"by_lang"`
	NextAt  time.Time      `json:"next_at"`
	Run     *GeoCheckRun   `json:"run"`
	// Trend is the last 8 weeks, the oldest first
	Trend []GeoCheckWeek `json:"trend"`
	// Others are the other sites the last run's answers cited most
	Others []GeoHostCount `json:"others"`
}

// GeoCheckRun is a run with its answers.
type GeoCheckRun struct {
	ID         int64            `json:"id"`
	Week       string           `json:"week"`
	Trigger    string           `json:"trigger"`
	Status     string           `json:"status"`
	Questions  int              `json:"questions"`
	Lines      int              `json:"lines"`
	StartedAt  time.Time        `json:"started_at"`
	FinishedAt *time.Time       `json:"finished_at"`
	Pending    int              `json:"pending"`
	Answers    []GeoCheckAnswer `json:"answers"`
	GeoCheckWeek
}

// GeoCheckWeek is a run's numbers: of the questions answered, how many
// cited a page of ours (Rate, in per cent); the stores named; the brand
// answers no one has checked yet.
type GeoCheckWeek struct {
	Week      string `json:"week"`
	Asked     int    `json:"asked"`
	Cited     int    `json:"cited"`
	Rate      int    `json:"rate"`
	Stores    int    `json:"stores"`
	BrandOpen int    `json:"brand_open"`
}

// GeoCheckAnswer is one answer in the list.
type GeoCheckAnswer struct {
	ID          int64          `json:"id"`
	Question    string         `json:"question"`
	Kind        string         `json:"kind"`
	Lang        string         `json:"lang"`
	RelayName   string         `json:"relay_name"`
	Model       string         `json:"model"`
	Status      string         `json:"status"`
	Error       string         `json:"error,omitempty"`
	Cited       bool           `json:"cited"`
	Named       bool           `json:"named"`
	Ours        map[string]int `json:"ours"` // kind → how many pages
	Stores      []string       `json:"stores"`
	Verdict     string         `json:"verdict"`
	VerdictNote string         `json:"verdict_note"`
	AskedAt     *time.Time     `json:"asked_at"`
	CostUSD     float64        `json:"cost_usd"`
}

// GeoHostCount is another site and how many answers cited it.
type GeoHostCount struct {
	Host string `json:"host"`
	N    int    `json:"n"`
}

// GeoCheckStatus is the tab.
func (a *App) GeoCheckStatus(ctx context.Context) (*GeoCheckView, error) {
	now := time.Now()
	set, _, rotation, err := a.geoCheckSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &GeoCheckView{Settings: set, ByLang: map[string]int{}, NextAt: geoNextAt(now), Trend: []GeoCheckWeek{}, Others: []GeoHostCount{}}
	if out.Lines, err = a.geoLines(ctx); err != nil {
		return nil, err
	}
	if out.SpentUSD, err = a.geoSpent(ctx, a.DB, now); err != nil {
		return nil, err
	}
	out.SpentUSD = math.Round(out.SpentUSD*100) / 100
	if out.Questions, err = a.geoQuestionsOf(ctx); err != nil {
		return nil, err
	}
	cities, err := a.geoCities(ctx)
	if err != nil {
		return nil, err
	}
	asks, all, _ := geoQuestions(out.Questions, cities, set.LocalLangs, rotation, geoCheckMax)
	out.Planned, out.All = len(asks), all
	for _, q := range asks {
		out.ByLang[q.Lang]++
	}
	// the latest run of each of the last 8 weeks
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT ON (week) id, week::text FROM geo_check_runs
		WHERE week > $1::date - 56 AND status <> 'running' ORDER BY week, id DESC`, geoWeek(now).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	type wk struct {
		id   int64
		week string
	}
	var weeks []wk
	for rows.Next() {
		var w wk
		if err := rows.Scan(&w.id, &w.week); err != nil {
			rows.Close()
			return nil, err
		}
		weeks = append(weeks, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, w := range weeks {
		n, err := a.geoRunNumbers(ctx, w.id)
		if err != nil {
			return nil, err
		}
		n.Week = w.week
		out.Trend = append(out.Trend, n)
	}
	var runID int64
	err = a.DB.QueryRow(ctx, `SELECT id FROM geo_check_runs ORDER BY id DESC LIMIT 1`).Scan(&runID)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if runID > 0 {
		if out.Run, err = a.geoRun(ctx, runID); err != nil {
			return nil, err
		}
		rows, err := a.DB.Query(ctx, `SELECT h, count(*) FROM geo_check_answers, unnest(other_hosts) h
			WHERE run_id = $1 AND status = 'ok' GROUP BY h ORDER BY count(*) DESC, h LIMIT 8`, runID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var h GeoHostCount
			if err := rows.Scan(&h.Host, &h.N); err != nil {
				rows.Close()
				return nil, err
			}
			out.Others = append(out.Others, h)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// geoRunNumbers counts a run: a question (by its words) is answered when
// one of the lines answered it, cited when one of them cited us.
func (a *App) geoRunNumbers(ctx context.Context, runID int64) (GeoCheckWeek, error) {
	var w GeoCheckWeek
	err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT question) FILTER (WHERE status = 'ok'),
			count(DISTINCT question) FILTER (WHERE status = 'ok' AND cited),
			(SELECT count(DISTINCT b) FROM geo_check_answers, unnest(brands) b WHERE run_id = $1 AND status = 'ok'),
			count(*) FILTER (WHERE status = 'ok' AND kind = 'brand' AND verdict = '')
		FROM geo_check_answers WHERE run_id = $1`, runID).Scan(&w.Asked, &w.Cited, &w.Stores, &w.BrandOpen)
	if w.Asked > 0 {
		w.Rate = (w.Cited*100 + w.Asked/2) / w.Asked
	}
	return w, err
}

func (a *App) geoRun(ctx context.Context, runID int64) (*GeoCheckRun, error) {
	r := &GeoCheckRun{Answers: []GeoCheckAnswer{}}
	if err := a.DB.QueryRow(ctx, `SELECT id, week::text, trigger, status, questions, lines, started_at, finished_at,
			(SELECT count(*) FROM geo_check_answers WHERE run_id = r.id AND status = 'pending')
		FROM geo_check_runs r WHERE id = $1`, runID).Scan(&r.ID, &r.Week, &r.Trigger, &r.Status, &r.Questions, &r.Lines,
		&r.StartedAt, &r.FinishedAt, &r.Pending); err != nil {
		return nil, err
	}
	n, err := a.geoRunNumbers(ctx, runID)
	if err != nil {
		return nil, err
	}
	n.Week = r.Week
	r.GeoCheckWeek = n
	rows, err := a.DB.Query(ctx, `SELECT a.id, a.question, a.kind, a.lang, a.relay_name, a.model, a.status, a.error, a.cited, a.named,
			a.ours, a.verdict, a.verdict_note, a.asked_at, a.cost_usd::float8,
			coalesce((SELECT array_agg(br.name ORDER BY array_position(a.brands, br.id)) FROM brands br WHERE br.id = ANY(a.brands)), '{}')
		FROM geo_check_answers a WHERE a.run_id = $1 ORDER BY a.id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x GeoCheckAnswer
		var ours []byte
		if err := rows.Scan(&x.ID, &x.Question, &x.Kind, &x.Lang, &x.RelayName, &x.Model, &x.Status, &x.Error, &x.Cited, &x.Named,
			&ours, &x.Verdict, &x.VerdictNote, &x.AskedAt, &x.CostUSD, &x.Stores); err != nil {
			return nil, err
		}
		var list []GeoOurs
		_ = json.Unmarshal(ours, &list)
		x.Ours = map[string]int{}
		for _, o := range list {
			x.Ours[o.Kind]++
		}
		r.Answers = append(r.Answers, x)
	}
	return r, rows.Err()
}

// GeoCheckAnswerDetail is one answer to read: its words and the pages it cited.
type GeoCheckAnswerDetail struct {
	GeoCheckAnswer
	Answer    string            `json:"answer"`
	Citations []GeoCitation     `json:"citations"`
	Quotes    map[string]string `json:"quotes"` // store name → the sentence
	Searches  int               `json:"searches"`
}

// GeoCitation is a cited page, with what it is when it is ours.
type GeoCitation struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	Ours  string `json:"ours,omitempty"`
}

// GeoCheckAnswerOf is one answer.
func (a *App) GeoCheckAnswerOf(ctx context.Context, id int64) (*GeoCheckAnswerDetail, error) {
	var runID int64
	var answer string
	var cites, ours, quotes []byte
	var searches int
	if err := a.DB.QueryRow(ctx, `SELECT run_id, answer, citations, ours, quotes, searches FROM geo_check_answers WHERE id = $1`, id).
		Scan(&runID, &answer, &cites, &ours, &quotes, &searches); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r, err := a.geoRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(r.Answers, func(x GeoCheckAnswer) bool { return x.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	out := &GeoCheckAnswerDetail{GeoCheckAnswer: r.Answers[i], Answer: answer, Citations: []GeoCitation{}, Quotes: map[string]string{},
		Searches: searches}
	var list []aiCitation
	_ = json.Unmarshal(cites, &list)
	var mine []GeoOurs
	_ = json.Unmarshal(ours, &mine)
	for _, c := range list {
		g := GeoCitation{URL: c.URL, Title: c.Title}
		if j := slices.IndexFunc(mine, func(o GeoOurs) bool { return o.URL == c.URL }); j >= 0 {
			g.Ours = mine[j].Kind
		}
		out.Citations = append(out.Citations, g)
	}
	byID := map[string]string{}
	_ = json.Unmarshal(quotes, &byID)
	for k, q := range byID {
		var name string
		if err := a.DB.QueryRow(ctx, `SELECT name FROM brands WHERE id = $1`, k).Scan(&name); err == nil {
			out.Quotes[name] = q
		}
	}
	return out, nil
}

// SetGeoVerdict keeps a person's check of an answer about the platform:
// right, or wrong with what is wrong (§8.4).
func (a *App) SetGeoVerdict(ctx context.Context, actor AdminActor, id int64, verdict, note string) (*GeoCheckAnswerDetail, error) {
	note = strings.TrimSpace(note)
	if verdict != "right" && verdict != "wrong" && verdict != "" {
		return nil, ErrValidation("the verdict is right or wrong")
	}
	if utf8.RuneCountInString(note) > 300 {
		return nil, ErrValidation("the note is 300 characters at most")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE geo_check_answers SET verdict = $2, verdict_note = $3, verdict_by = $4, verdict_at = now()
			WHERE id = $1 AND status = 'ok'`, id, verdict, note, nullID(actor.ID))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "geo.check.verdict", "geo_check_answer", id, map[string]string{"verdict": verdict, "note": note})
	})
	if err != nil {
		return nil, wrap("keep verdict", err)
	}
	return a.GeoCheckAnswerOf(ctx, id)
}

// ---- the worker ----

// GeoCheckDue is the worker's turn: the answers' words over 90 days old
// are taken off; the week's run starts on Sunday from 03:00 (Manila), not
// for a Sunday from before the check was turned on; a run whose job was
// lost is handed on again.
func (a *App) GeoCheckDue(ctx context.Context) (int, error) { return a.geoCheckDue(ctx, time.Now()) }

func (a *App) geoCheckDue(ctx context.Context, now time.Time) (int, error) {
	if _, err := a.DB.Exec(ctx, `UPDATE geo_check_answers SET answer = '', quotes = '{}'
		WHERE asked_at < $1 AND (answer <> '' OR quotes <> '{}')`, now.Add(-geoCheckKeep)); err != nil {
		return 0, err
	}
	set, on, _, err := a.geoCheckSettings(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	// a running run nothing moved for an hour: its job is lost
	var stuck int64
	err = a.DB.QueryRow(ctx, `SELECT r.id FROM geo_check_runs r WHERE r.status = 'running'
			AND greatest(r.started_at, (SELECT max(asked_at) FROM geo_check_answers WHERE run_id = r.id)) < $1
			AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.kind = 'geo_check' AND j.status = 'pending' AND (j.payload->>'run')::bigint = r.id)`,
		now.Add(-time.Hour)).Scan(&stuck)
	if err != nil && !isNoRows(err) {
		return 0, err
	}
	if stuck > 0 {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { return enqueue(ctx, tx, "geo_check", geoCheckJob{Run: stuck}) }); err != nil {
			return 0, err
		}
	}
	if !set.Enabled {
		return 0, nil
	}
	week := geoWeek(now)
	if on != nil && on.After(week.Add(geoCheckHour*time.Hour)) {
		return 0, nil
	}
	var done bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM geo_check_runs WHERE week = $1 AND trigger = 'schedule')`,
		week.Format(time.DateOnly)).Scan(&done); err != nil {
		return 0, err
	}
	if done {
		return 0, nil
	}
	id, err := a.startGeoCheck(ctx, "schedule", 0, now)
	if errors.Is(err, errGeoRunning) {
		return 0, nil
	}
	if err != nil || id == 0 {
		return 0, err
	}
	return 1, nil
}

// ---- the store's card (§8.5, §9.4) ----

// GeoMentions is "在 AI 回答里被提到": the questions asked about the store's
// city in the last 4 weeks, and those that named it anywhere, with how many
// weeks they were asked and named it.
type GeoMentions struct {
	Weeks int              `json:"weeks"`
	Rows  []GeoMentionLine `json:"rows"`
}

// GeoMentionLine is a question and the store in its answers.
type GeoMentionLine struct {
	Question string `json:"question"`
	Lang     string `json:"lang"`
	Asked    int    `json:"asked"` // weeks
	Named    int    `json:"named"` // weeks
	// Quote is the latest sentence that named it
	Quote string `json:"quote,omitempty"`
}

// geoMentionsOf is the card of a brand, nil while the platform has the
// check off (Q10).
func (a *App) geoMentionsOf(ctx context.Context, branchID, brandID int64) (*GeoMentions, error) {
	set, _, _, err := a.geoCheckSettings(ctx, a.DB)
	if err != nil || !set.Enabled {
		return nil, err
	}
	var plaza int64
	if c, err := a.branchCity(ctx, branchID); err != nil {
		return nil, err
	} else if c != nil {
		plaza = c.ID
	}
	out := &GeoMentions{Weeks: geoMentionWeeks, Rows: []GeoMentionLine{}}
	rows, err := a.DB.Query(ctx, `SELECT a.question, min(a.lang), count(DISTINCT r.week), count(DISTINCT r.week) FILTER (WHERE $2 = ANY(a.brands)),
			coalesce((array_agg(a.quotes->>($2::text) ORDER BY a.asked_at DESC) FILTER (WHERE a.quotes ? ($2::text)))[1], '')
		FROM geo_check_answers a JOIN geo_check_runs r ON r.id = a.run_id
		WHERE a.status = 'ok' AND a.asked_at > $3 AND (a.plaza_id = $1 OR $2 = ANY(a.brands))
		GROUP BY a.question ORDER BY 4 DESC, 3 DESC, a.question LIMIT 30`, plaza, brandID, time.Now().AddDate(0, 0, -7*geoMentionWeeks))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l GeoMentionLine
		if err := rows.Scan(&l.Question, &l.Lang, &l.Asked, &l.Named, &l.Quote); err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, l)
	}
	return out, rows.Err()
}
