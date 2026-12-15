package app

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The two channels of the mall besides ordering (docs/SECONDHAND_JOBS_DESIGN.md):
// 求职招聘 (jobs, hire*.go) and 二手闲置 (the second part). Here are what
// the platform sets for both: the switches by country (§11), the numbers
// (§9), the local minimum wages (§11) and the kinds of job (§7.2).

// ChannelRules are the platform's numbers: all can be changed in the back
// office; these are the defaults (§8, §9).
type ChannelRules struct {
	// a store's jobs: hiring at once, new a day, days a job stays up
	JobsLive int `json:"jobs_live"`
	JobsDay  int `json:"jobs_day"`
	JobDays  int `json:"job_days"`
	// reports adding up to this hide a job (§8.3: stricter than a post)
	JobFoldScore float64 `json:"job_fold_score"`
	// pay above this many times what the same jobs in the city pay is held (§7.2)
	JobHighPayX float64 `json:"job_high_pay_x"`
	// a store younger than this, or with fewer finished orders, has its jobs looked at first (§7.1)
	JobNewDays   int `json:"job_new_days"`
	JobNewOrders int `json:"job_new_orders"`
	// a merchant who only hires has no orders: its jobs are looked at
	// first until this many went out (docs/OPEN_HIRING_DESIGN.md §7.2)
	JobNewPosts int `json:"job_new_posts"`
	// what is looked at afterwards of what went out straight away
	JobSamplePct int `json:"job_sample_pct"`
	// a person's jobs (docs/OPEN_HIRING_DESIGN.md §4.1, §7.2): hiring at
	// once, new a day, the first this many looked at first, and the share of
	// the rest looked at after they went out
	PersonJobsLive  int `json:"person_jobs_live"`
	PersonJobsDay   int `json:"person_jobs_day"`
	PersonJobsHeld  int `json:"person_jobs_held"`
	PersonSamplePct int `json:"person_sample_pct"`
	// applications a day (§9): a customer new to the channel, the rest, one
	// with a decision against them in the last 30 days
	AppliesNew     int `json:"applies_new"`
	AppliesNormal  int `json:"applies_normal"`
	AppliesLimited int `json:"applies_limited"`
	// messages a minute in a conversation, and for one held against
	MsgsMinute        int `json:"msgs_minute"`
	MsgsMinuteLimited int `json:"msgs_minute_limited"`
	// a conversation closes this many days after what it is about ended,
	// and is deleted this many days after it opened (§6.4, §10)
	DealCloseDays int `json:"deal_close_days"`
	DealKeepDays  int `json:"deal_keep_days"`
	// the second-hand market (second part): listings up at once and new a day
	// by level, conversations started a day, reports to hide one, the price
	// above which (in US dollars) and the share of the city's middle price
	// below which a listing is held, and the days it stays up
	ListingsLive     ChannelLevel `json:"listings_live"`
	ListingsDay      ChannelLevel `json:"listings_day"`
	DealsDay         ChannelLevel `json:"deals_day"`
	DealsDayNoOrder  int          `json:"deals_day_no_order"`
	MarketFoldScore  float64      `json:"market_fold_score"`
	MarketHighUSD    int          `json:"market_high_usd"`
	MarketLowPct     int          `json:"market_low_pct"`
	ListingDays      int          `json:"listing_days"`
	MarketNewHeld    int          `json:"market_new_held"`
	MarketSamplePct  int          `json:"market_sample_pct"`
	MarketCategories []string     `json:"market_categories"`
	// times a customer may have the model fill a listing in from its
	// picture a day (§6.3, Q14); 0 turns it off
	MarketFillDay int `json:"market_fill_day"`
}

// ChannelLevel is one number for a new customer, the rest, and one with a
// decision against them.
type ChannelLevel struct {
	New     int `json:"new"`
	Normal  int `json:"normal"`
	Limited int `json:"limited"`
}

func (l ChannelLevel) of(level string) int {
	switch level {
	case "new":
		return l.New
	case "limited":
		return l.Limited
	}
	return l.Normal
}

// MarketCategoryCodes are the kinds of listing of the first version (§6.1).
var MarketCategoryCodes = []string{"furniture", "appliances", "phones", "computers", "baby", "clothes", "books", "kitchen", "sports", "home"}

func defaultChannelRules() ChannelRules {
	return ChannelRules{
		JobsLive: 10, JobsDay: 5, JobDays: 30, JobFoldScore: 2, JobHighPayX: 2.5, JobNewDays: 30, JobNewOrders: 30, JobNewPosts: 3, JobSamplePct: 10,
		PersonJobsLive: 2, PersonJobsDay: 1, PersonJobsHeld: 3, PersonSamplePct: 30,
		AppliesNew: 10, AppliesNormal: 20, AppliesLimited: 5, MsgsMinute: 20, MsgsMinuteLimited: 5,
		DealCloseDays: 30, DealKeepDays: 180,
		ListingsLive: ChannelLevel{5, 50, 3}, ListingsDay: ChannelLevel{3, 10, 1}, DealsDay: ChannelLevel{30, 30, 5}, DealsDayNoOrder: 5,
		MarketFoldScore: 3, MarketHighUSD: 2000, MarketLowPct: 30, ListingDays: 30, MarketNewHeld: 3, MarketSamplePct: 10,
		MarketCategories: slices.Clone(MarketCategoryCodes), MarketFillDay: 10,
	}
}

func (r ChannelRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	lvl := func(l ChannelLevel, hi int) bool {
		return in(l.New, 0, hi) && in(l.Normal, 0, hi) && in(l.Limited, 0, hi)
	}
	switch {
	case !in(r.JobsLive, 1, 100), !in(r.JobsDay, 1, 100), !in(r.JobDays, 1, 90), r.JobFoldScore < 0.5 || r.JobFoldScore > 100,
		r.JobHighPayX < 1.1 || r.JobHighPayX > 20, !in(r.JobNewDays, 0, 365), !in(r.JobNewOrders, 0, 10000), !in(r.JobNewPosts, 0, 50), !in(r.JobSamplePct, 0, 100),
		!in(r.PersonJobsLive, 1, 20), !in(r.PersonJobsDay, 1, 20), !in(r.PersonJobsHeld, 0, 50), !in(r.PersonSamplePct, 0, 100),
		!in(r.AppliesNew, 0, 500), !in(r.AppliesNormal, 0, 500), !in(r.AppliesLimited, 0, 500),
		!in(r.MsgsMinute, 1, 200), !in(r.MsgsMinuteLimited, 1, 200), !in(r.DealCloseDays, 1, 365), !in(r.DealKeepDays, 30, 3650),
		!lvl(r.ListingsLive, 1000), !lvl(r.ListingsDay, 500), !lvl(r.DealsDay, 1000), !in(r.DealsDayNoOrder, 0, 1000),
		r.MarketFoldScore < 0.5 || r.MarketFoldScore > 100, !in(r.MarketHighUSD, 10, 1000000), !in(r.MarketLowPct, 0, 100),
		!in(r.ListingDays, 1, 365), !in(r.MarketNewHeld, 0, 50), !in(r.MarketSamplePct, 0, 100),
		!in(r.MarketFillDay, 0, 100):
		return ErrValidation("a number of the channel rules is out of range")
	}
	for _, c := range r.MarketCategories {
		if !slices.Contains(MarketCategoryCodes, c) {
			return ErrValidation("unknown kind of listing")
		}
	}
	return nil
}

// ChannelCountry is what the platform switched on in one country (§11).
type ChannelCountry struct {
	Code   string `json:"code"`
	JobsOn bool   `json:"jobs_on"`
	// NewsOn: the news channel is shown (docs/NEWS_DESIGN.md §5.1)
	NewsOn     bool     `json:"news_on"`
	Market     string   `json:"market"` // open, view, off
	LocalPhone bool     `json:"local_phone"`
	MarketAge  int      `json:"market_age"`
	ApplyAge   int      `json:"apply_age"`
	Perks      []string `json:"perks"`
	// MinWageBlock: a job paying under the minimum wage cannot go out (Q8:
	// Australia), not only a hint; HireOnlySignup: merchants may sign up
	// only to hire (docs/OPEN_HIRING_DESIGN.md §4.3, Q15)
	MinWageBlock   bool `json:"min_wage_block"`
	HireOnlySignup bool `json:"hire_only_signup"`
	// HirePerson: people post jobs for their home and one-off jobs here
	// (docs/OPEN_HIRING_DESIGN.md §4.2, Q15); HireForeignPhoneHold: a person
	// whose number is not of the country has every job looked at first (Q3)
	HirePerson           bool `json:"hire_person"`
	HireForeignPhoneHold bool `json:"hire_foreign_phone_hold"`
	// Saved: the platform set it; otherwise these are the defaults
	Saved bool `json:"saved"`
	// Stores: stores standing there (for the settings page)
	Stores int `json:"stores,omitempty"`
}

// localPhoneCountries are where only numbers of the country list things and
// start conversations unless the platform says otherwise (§11, Q30).
var localPhoneCountries = []string{"SG", "VN"}

// countryPerks are the perks a job of the country can tick besides the common ones.
var countryPerks = map[string][]string{"PH": {"sss", "philhealth", "pagibig"}}

// minWageBlockCountries block a job paying under the minimum wage unless
// the platform says otherwise (docs/OPEN_HIRING_DESIGN.md §6.3, Q8).
var minWageBlockCountries = []string{"AU"}

// HirePerks are the perks every job can tick (§7.2).
var HirePerks = []string{"meals", "housing", "transport", "tips", "commission", "paid_leave", "insurance"}

// knownCountryPerks are every perk a country may add.
var knownCountryPerks = []string{"sss", "philhealth", "pagibig", "cpf", "epf", "socso", "super", "mpf"}

// HireLangs are the languages a job asks for and a card says (§7.2).
var HireLangs = []string{"zh", "yue", "nan", "hak", "en", "tl", "th", "vi", "ms", "id", "km", "my", "ja", "ko"}

func defaultCountry(code string) ChannelCountry {
	return ChannelCountry{Code: code, JobsOn: true, NewsOn: true, Market: "view", LocalPhone: slices.Contains(localPhoneCountries, code),
		MarketAge: 16, ApplyAge: 18, Perks: slices.Clone(countryPerks[code]), MinWageBlock: slices.Contains(minWageBlockCountries, code),
		HireOnlySignup: true, HirePerson: true, HireForeignPhoneHold: true}
}

// channelCache keeps the rules and the countries for half a minute: every
// list and every job reads them.
type channelCache struct {
	mu        sync.Mutex
	gen       int64 // counts forgetChannels: a load begun before a save is not kept
	at        time.Time
	rules     ChannelRules
	countries map[string]ChannelCountry
}

var chanCache = &channelCache{}

func forgetChannels() {
	chanCache.mu.Lock()
	chanCache.at = time.Time{}
	chanCache.gen++
	chanCache.mu.Unlock()
}

func (a *App) loadChannels(ctx context.Context) error {
	chanCache.mu.Lock()
	fresh := !chanCache.at.IsZero() && time.Since(chanCache.at) < communityCacheFor
	gen := chanCache.gen
	chanCache.mu.Unlock()
	if fresh {
		return nil
	}
	r := defaultChannelRules()
	var raw []byte
	err := a.DB.QueryRow(ctx, `SELECT rules FROM channel_settings`).Scan(&raw)
	if err != nil && !isNoRows(err) {
		return err
	}
	if raw != nil {
		_ = json.Unmarshal(raw, &r)
	}
	rows, err := a.DB.Query(ctx, `SELECT country_code, jobs_on, news_on, market, local_phone, market_age, apply_age, perks, min_wage_block,
		hire_only_signup, hire_person, hire_foreign_phone_hold FROM channel_countries`)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ChannelCountry, error) {
		c := ChannelCountry{Saved: true}
		return c, row.Scan(&c.Code, &c.JobsOn, &c.NewsOn, &c.Market, &c.LocalPhone, &c.MarketAge, &c.ApplyAge, &c.Perks, &c.MinWageBlock,
			&c.HireOnlySignup, &c.HirePerson, &c.HireForeignPhoneHold)
	})
	if err != nil {
		return err
	}
	m := map[string]ChannelCountry{}
	for _, c := range list {
		m[c.Code] = c
	}
	chanCache.mu.Lock()
	if chanCache.gen == gen {
		chanCache.rules, chanCache.countries, chanCache.at = r, m, time.Now()
	} else if chanCache.at.IsZero() {
		// a save came in while reading: answer from what was read this once,
		// but leave the cache to the next load
		chanCache.rules, chanCache.countries = r, m
	}
	chanCache.mu.Unlock()
	return nil
}

// channelRules are the numbers in force.
func (a *App) channelRules(ctx context.Context) (ChannelRules, error) {
	if err := a.loadChannels(ctx); err != nil {
		return ChannelRules{}, err
	}
	chanCache.mu.Lock()
	defer chanCache.mu.Unlock()
	return chanCache.rules, nil
}

// ChannelCountryOf is what is switched on in a country now: a change starts
// from it, so a switch the page does not send stays as it was.
func (a *App) ChannelCountryOf(ctx context.Context, code string) (ChannelCountry, error) {
	return a.channelCountry(ctx, code)
}

// channelCountry is what is switched on in a country; a store without a
// country is taken as the platform's first market, the Philippines.
func (a *App) channelCountry(ctx context.Context, code string) (ChannelCountry, error) {
	code = strings.ToUpper(code)
	if code == "" {
		code = "PH"
	}
	if err := a.loadChannels(ctx); err != nil {
		return ChannelCountry{}, err
	}
	chanCache.mu.Lock()
	defer chanCache.mu.Unlock()
	if c, ok := chanCache.countries[code]; ok {
		return c, nil
	}
	return defaultCountry(code), nil
}

// jobsOffCountries are the countries where the platform switched jobs off.
func (a *App) jobsOffCountries(ctx context.Context) ([]string, error) {
	if err := a.loadChannels(ctx); err != nil {
		return nil, err
	}
	chanCache.mu.Lock()
	defer chanCache.mu.Unlock()
	out := []string{}
	for code, c := range chanCache.countries {
		if !c.JobsOn {
			out = append(out, code)
		}
	}
	return out, nil
}

// ---- the platform's pages ----

// ChannelSettings is the back office's page "二手和招聘设置".
type ChannelSettings struct {
	Rules     ChannelRules     `json:"rules"`
	Countries []ChannelCountry `json:"countries"`
	MinWages  []MinWage        `json:"min_wages"`
	Hire      []HireCategory   `json:"hire_categories"`
	// Industries: the industries the kinds of job are of (docs/OPEN_HIRING_DESIGN.md §5.1)
	Industries []HireIndustry `json:"industries"`
	Perks      []string       `json:"perks"`
	// every perk a country may add
	CountryPerks []string `json:"country_perks"`
}

func (a *App) ChannelSettingsOf(ctx context.Context) (*ChannelSettings, error) {
	r, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &ChannelSettings{Rules: r, Perks: HirePerks, CountryPerks: knownCountryPerks}
	// every country a store stands in, and every one the platform set
	rows, err := a.DB.Query(ctx, `SELECT code, count(b.id) FROM (
			SELECT DISTINCT upper(coalesce(nullif(country_code, ''), 'PH')) AS code FROM branches WHERE deleted_at IS NULL
			UNION SELECT country_code FROM channel_countries) c
		LEFT JOIN branches b ON upper(coalesce(nullif(b.country_code, ''), 'PH')) = c.code AND b.deleted_at IS NULL
		GROUP BY code ORDER BY count(b.id) DESC, code`)
	if err != nil {
		return nil, err
	}
	type row struct {
		code string
		n    int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.code, &x.n)
	})
	if err != nil {
		return nil, err
	}
	out.Countries = []ChannelCountry{}
	for _, x := range list {
		c, err := a.channelCountry(ctx, x.code)
		if err != nil {
			return nil, err
		}
		c.Stores = x.n
		out.Countries = append(out.Countries, c)
	}
	if out.MinWages, err = a.MinWages(ctx); err != nil {
		return nil, err
	}
	if out.Hire, err = a.HireCategories(ctx, true); err != nil {
		return nil, err
	}
	if out.Industries, err = a.HireIndustries(ctx, true); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveChannelRules replaces the numbers.
func (a *App) SaveChannelRules(ctx context.Context, actor AdminActor, r ChannelRules) (ChannelRules, error) {
	if r.MarketCategories == nil {
		r.MarketCategories = []string{}
	}
	if err := r.check(); err != nil {
		return r, err
	}
	b, _ := json.Marshal(r)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO channel_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=EXCLUDED.rules, updated_at=now(), updated_by=EXCLUDED.updated_by`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "channels.rules", "channel_settings", 0, r)
	})
	forgetChannels()
	return r, err
}

// SaveChannelCountry sets what is switched on in one country.
func (a *App) SaveChannelCountry(ctx context.Context, actor AdminActor, in ChannelCountry) (ChannelCountry, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if len(in.Code) != 2 || in.Code[0] < 'A' || in.Code[0] > 'Z' || in.Code[1] < 'A' || in.Code[1] > 'Z' {
		return in, ErrValidation("not a country code")
	}
	if !slices.Contains([]string{"open", "view", "off"}, in.Market) {
		return in, ErrValidation("the market is open, view or off")
	}
	if in.MarketAge < 13 || in.MarketAge > 21 || in.ApplyAge < 16 || in.ApplyAge > 21 {
		return in, ErrValidation("ages are 13–21 for the market and 16–21 for applying")
	}
	perks := []string{}
	for _, p := range in.Perks {
		if slices.Contains(knownCountryPerks, p) && !slices.Contains(perks, p) {
			perks = append(perks, p)
		}
	}
	in.Perks, in.Saved = perks, true
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO channel_countries (country_code, jobs_on, market, local_phone, market_age, apply_age, perks, updated_at, updated_by, news_on,
				min_wage_block, hire_only_signup, hire_person, hire_foreign_phone_hold)
			VALUES ($1,$2,$3,$4,$5,$6,$7,now(),$8,$9,$10,$11,$12,$13)
			ON CONFLICT (country_code) DO UPDATE SET jobs_on=EXCLUDED.jobs_on, news_on=EXCLUDED.news_on, market=EXCLUDED.market, local_phone=EXCLUDED.local_phone,
				market_age=EXCLUDED.market_age, apply_age=EXCLUDED.apply_age, perks=EXCLUDED.perks, updated_at=now(), updated_by=EXCLUDED.updated_by,
				min_wage_block=EXCLUDED.min_wage_block, hire_only_signup=EXCLUDED.hire_only_signup, hire_person=EXCLUDED.hire_person,
				hire_foreign_phone_hold=EXCLUDED.hire_foreign_phone_hold`,
			in.Code, in.JobsOn, in.Market, in.LocalPhone, in.MarketAge, in.ApplyAge, in.Perks, actor.ID, in.NewsOn, in.MinWageBlock, in.HireOnlySignup,
			in.HirePerson, in.HireForeignPhoneHold); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "channels.country", "channel_country", 0, in)
	})
	forgetChannels()
	return in, err
}

// ---- minimum wages ----

// MinWage is the platform's note of a local minimum wage (§11): a hint, or
// a block where the country says so (ChannelCountry.MinWageBlock).
type MinWage struct {
	ID      int64  `json:"id"`
	Country string `json:"country"`
	Region  string `json:"region"`
	// Category: the kind of job it is for ('' every kind; a household worker
	// has a minimum of their own in the Philippines, docs/OPEN_HIRING_DESIGN.md §6.3)
	Category string `json:"category"`
	Amount   int64  `json:"amount"`
	Unit     string `json:"unit"`
	Currency string `json:"currency"`
	Since    string `json:"since"`
	Source   string `json:"source"`
	Note     string `json:"note"`
}

func (a *App) MinWages(ctx context.Context) ([]MinWage, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, country_code, region, category, amount, unit, currency, coalesce(to_char(since, 'YYYY-MM-DD'), ''), source, note
		FROM hire_min_wages ORDER BY country_code, region, category`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MinWage, error) {
		var m MinWage
		return m, r.Scan(&m.ID, &m.Country, &m.Region, &m.Category, &m.Amount, &m.Unit, &m.Currency, &m.Since, &m.Source, &m.Note)
	})
}

// SaveMinWage adds or changes one (id 0 adds).
func (a *App) SaveMinWage(ctx context.Context, actor AdminActor, id int64, in MinWage) (int64, error) {
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.Region, in.Category = strings.TrimSpace(in.Region), strings.TrimSpace(in.Category)
	in.Source, in.Note = strings.TrimSpace(in.Source), strings.TrimSpace(in.Note)
	if len(in.Country) != 2 {
		return 0, ErrValidation("not a country code")
	}
	if in.Currency == "" {
		in.Currency = CurrencyOf(in.Country)
	}
	if in.Currency == "" || in.Amount <= 0 || !slices.Contains([]string{"hour", "day", "month"}, in.Unit) {
		return 0, ErrValidation("give the amount, its unit and its money")
	}
	if utf8.RuneCountInString(in.Region) > 60 || utf8.RuneCountInString(in.Source) > 500 || utf8.RuneCountInString(in.Note) > 200 {
		return 0, ErrValidation("too long")
	}
	var since *string
	if in.Since != "" {
		if _, err := time.Parse("2006-01-02", in.Since); err != nil {
			return 0, ErrValidation("the date is YYYY-MM-DD")
		}
		since = &in.Since
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Category != "" {
			var known bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hire_categories WHERE code=$1)`, in.Category).Scan(&known); err != nil {
				return err
			}
			if !known {
				return ErrValidation("unknown kind of job")
			}
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO hire_min_wages (country_code, region, category, amount, unit, currency, since, source, note)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, in.Country, in.Region, in.Category, in.Amount, in.Unit, in.Currency, since, in.Source,
				in.Note).Scan(&id)
		} else {
			var tag pgconn.CommandTag
			tag, err = tx.Exec(ctx, `UPDATE hire_min_wages SET country_code=$2, region=$3, category=$4, amount=$5, unit=$6, currency=$7, since=$8, source=$9,
				note=$10, updated_at=now() WHERE id=$1`, id, in.Country, in.Region, in.Category, in.Amount, in.Unit, in.Currency, since, in.Source, in.Note)
			if err == nil && tag.RowsAffected() == 0 {
				err = ErrNotFound
			}
		}
		if isUnique(err, "hire_min_wages_place_key") {
			return Err(http.StatusConflict, "DUPLICATE", "this place has a minimum wage already")
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "channels.min_wage", "hire_min_wage", id, in)
	})
	return id, err
}

func (a *App) DeleteMinWage(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM hire_min_wages WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "channels.min_wage_delete", "hire_min_wage", id, nil)
	})
}

// minWageFor is the minimum wage of a kind of job at the store's place: of
// the kind first (a household worker's own), then of every kind; its
// province or city first, then its country. nil when the platform has none.
func minWageFor(ctx context.Context, q Querier, country, province, city, category string) (*MinWage, error) {
	var m MinWage
	err := q.QueryRow(ctx, `SELECT id, country_code, region, category, amount, unit, currency, coalesce(to_char(since, 'YYYY-MM-DD'), ''), source, note
		FROM hire_min_wages WHERE country_code = upper($1) AND region IN ('', $2, $3) AND category IN ('', $4)
		ORDER BY category = '', region = '', region = $3 DESC, id LIMIT 1`, country, province, city, category).
		Scan(&m.ID, &m.Country, &m.Region, &m.Category, &m.Amount, &m.Unit, &m.Currency, &m.Since, &m.Source, &m.Note)
	if isNoRows(err) || strings.TrimSpace(country) == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ---- industries and kinds of job ----

// HireIndustry is one industry (docs/OPEN_HIRING_DESIGN.md §5.1): its name
// is the pages' text "jb.ind.<code>", or Names, what the platform calls it
// ({"zh","en"}, over the text; the only name of an industry it added).
type HireIndustry struct {
	Code   string            `json:"code"`
	Sort   int               `json:"sort"`
	Active bool              `json:"active"`
	Icon   string            `json:"icon"`
	Names  map[string]string `json:"names"`
}

// HireCategory is one kind of job: its name is the pages' text
// "jb.cat.<code>" (or Names), its industry, who may post it (a merchant, a
// person), whether every job of it waits for the platform (Prereview), and
// what a hire of it is offered in the back office (Role, PostKind).
type HireCategory struct {
	Code      string            `json:"code"`
	Sort      int               `json:"sort"`
	Active    bool              `json:"active"`
	Role      string            `json:"role"`
	PostKind  string            `json:"post_kind"`
	Industry  string            `json:"industry"`
	Who       []string          `json:"who"`
	Prereview bool              `json:"prereview"`
	Names     map[string]string `json:"names"`
}

// HireTree is the industries and their kinds of job, in the platform's order.
type HireTree struct {
	Industries []HireIndustry `json:"industries"`
	Cats       []HireCategory `json:"cats"`
}

var hireCodeRe = regexp.MustCompile(`^[a-z][a-z_]{1,19}$`)

// hireWho are who may post a kind of job: merchants (stores and those who
// only hire), and people for their home (the second part).
var hireWho = []string{"merchant", "person"}

func scanNames(raw []byte) map[string]string {
	m := map[string]string{}
	_ = json.Unmarshal(raw, &m)
	return m
}

// HireIndustries are the industries, the ones switched off too when all.
func (a *App) HireIndustries(ctx context.Context, all bool) ([]HireIndustry, error) {
	rows, err := a.DB.Query(ctx, `SELECT code, sort, active, icon, names FROM hire_industries WHERE $1 OR active ORDER BY sort, code`, all)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (HireIndustry, error) {
		var x HireIndustry
		var names []byte
		err := r.Scan(&x.Code, &x.Sort, &x.Active, &x.Icon, &names)
		x.Names = scanNames(names)
		return x, err
	})
}

// HireCategories are the kinds of job; without all, only those offered: on,
// and of an industry that is on.
func (a *App) HireCategories(ctx context.Context, all bool) ([]HireCategory, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.code, c.sort, c.active, c.role, c.post_kind, c.industry, c.who, c.prereview, c.names
		FROM hire_categories c JOIN hire_industries i ON i.code = c.industry
		WHERE $1 OR (c.active AND i.active) ORDER BY i.sort, i.code, c.sort, c.code`, all)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (HireCategory, error) {
		var c HireCategory
		var names []byte
		err := r.Scan(&c.Code, &c.Sort, &c.Active, &c.Role, &c.PostKind, &c.Industry, &c.Who, &c.Prereview, &names)
		c.Names = scanNames(names)
		return c, err
	})
}

// HireTreeOf is the tree the pages pick from (all: the platform's page).
func (a *App) HireTreeOf(ctx context.Context, all bool) (*HireTree, error) {
	inds, err := a.HireIndustries(ctx, all)
	if err != nil {
		return nil, err
	}
	cats, err := a.HireCategories(ctx, all)
	if err != nil {
		return nil, err
	}
	return &HireTree{Industries: inds, Cats: cats}, nil
}

// hireCategoryOf is one kind of job with whether it is offered now.
func hireCategoryOf(ctx context.Context, q Querier, code string) (*HireCategory, bool, error) {
	var c HireCategory
	var on bool
	var names []byte
	err := q.QueryRow(ctx, `SELECT c.code, c.sort, c.active, c.role, c.post_kind, c.industry, c.who, c.prereview, c.names, c.active AND i.active
		FROM hire_categories c JOIN hire_industries i ON i.code = c.industry WHERE c.code=$1`, code).
		Scan(&c.Code, &c.Sort, &c.Active, &c.Role, &c.PostKind, &c.Industry, &c.Who, &c.Prereview, &names, &on)
	if isNoRows(err) {
		return nil, false, nil
	}
	c.Names = scanNames(names)
	return &c, on, err
}

func cleanNames(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range []string{"zh", "en"} {
		v := strings.TrimSpace(in[k])
		if utf8.RuneCountInString(v) > 20 {
			return nil, ErrValidation("a name is at most 20 characters")
		}
		if v != "" {
			out[k] = v
		}
	}
	return out, nil
}

// SaveHireTree sets the industries and the kinds of job (§5.1): their order,
// which are offered, their names, who may post each, which wait for the
// platform and what a hire is offered. A code not there yet is added (it
// needs a name); none is ever deleted (jobs and cards point at them): a
// kind no longer wanted is switched off.
func (a *App) SaveHireTree(ctx context.Context, actor AdminActor, in HireTree) error {
	inds := map[string]bool{}
	for i := range in.Industries {
		x := &in.Industries[i]
		if !hireCodeRe.MatchString(x.Code) || inds[x.Code] || x.Icon != "" && !hireCodeRe.MatchString(x.Icon) {
			return ErrValidation("an industry's code is 2 to 20 small letters")
		}
		inds[x.Code] = true
		names, err := cleanNames(x.Names)
		if err != nil {
			return err
		}
		x.Names = names
	}
	seen := map[string]bool{}
	for i := range in.Cats {
		c := &in.Cats[i]
		if !hireCodeRe.MatchString(c.Code) || seen[c.Code] {
			return ErrValidation("a kind of job's code is 2 to 20 small letters")
		}
		seen[c.Code] = true
		if !slices.Contains([]string{"staff", "cashier", "manager"}, c.Role) || !slices.Contains([]string{"", "station", "packing", "rider"}, c.PostKind) {
			return ErrValidation("unknown role or post")
		}
		who := []string{}
		for _, w := range hireWho {
			if slices.Contains(c.Who, w) {
				who = append(who, w)
			}
		}
		if len(who) == 0 {
			return ErrValidation("say who may post " + c.Code)
		}
		c.Who = who
		names, err := cleanNames(c.Names)
		if err != nil {
			return err
		}
		c.Names = names
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		for i, x := range in.Industries {
			names, _ := json.Marshal(x.Names)
			tag, err := tx.Exec(ctx, `UPDATE hire_industries SET sort=$2, active=$3, icon=$4, names=$5 WHERE code=$1`, x.Code, i+1, x.Active, x.Icon, names)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				if x.Names["zh"] == "" && x.Names["en"] == "" {
					return ErrValidation("a new industry needs a name")
				}
				if _, err := tx.Exec(ctx, `INSERT INTO hire_industries (code, sort, active, icon, names) VALUES ($1,$2,$3,$4,$5)`,
					x.Code, i+1, x.Active, x.Icon, names); err != nil {
					return err
				}
			}
		}
		for i, c := range in.Cats {
			names, _ := json.Marshal(c.Names)
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hire_industries WHERE code=$1)`, c.Industry).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("unknown industry " + c.Industry)
			}
			tag, err := tx.Exec(ctx, `UPDATE hire_categories SET sort=$2, active=$3, role=$4, post_kind=$5, industry=$6, who=$7, prereview=$8, names=$9
				WHERE code=$1`, c.Code, i+1, c.Active, c.Role, c.PostKind, c.Industry, c.Who, c.Prereview, names)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				if c.Names["zh"] == "" && c.Names["en"] == "" {
					return ErrValidation("a new kind of job needs a name")
				}
				if _, err := tx.Exec(ctx, `INSERT INTO hire_categories (code, sort, active, role, post_kind, industry, who, prereview, names)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, c.Code, i+1, c.Active, c.Role, c.PostKind, c.Industry, c.Who, c.Prereview, names); err != nil {
					return err
				}
			}
		}
		return adminAudit(ctx, tx, actor, "channels.hire_tree", "hire_category", 0, in)
	})
	forgetJobsHome()
	return err
}
