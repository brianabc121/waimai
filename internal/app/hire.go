package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7): a store posts jobs for
// itself; the place of work is the store's address, the pay is a range,
// nothing is asked of the applicant's age, sex, looks or people, nobody
// pays to work. What a store writes goes out at once and is checked after,
// unless the store is new or was dealt with lately, or the pay looks too
// good (§7.1, §8.3): then the platform looks first.

const (
	hireTitleMax  = 20
	hireBodyMax   = 1000
	hirePhotosMax = 6
	// hireCityKm is what "全城" reaches (§7.3), hireNearKm what the mall's card counts (§5.1)
	hireCityKm = 50
	hireNearKm = 10
	// hirePageSize jobs a page of the channel
	hirePageSize = 20
	// hireMedianMin jobs of the kind in the city before pay is compared with them
	hireMedianMin = 3
)

var (
	// gig: one-off work on given days (docs/OPEN_HIRING_DESIGN.md §6.2),
	// the only kind paid by the job
	hireKinds      = []string{"full", "part", "hourly", "gig"}
	hireUnits      = []string{"hour", "day", "month", "job"}
	hireExperience = []string{"any", "1y", "3y"}
	hirePermits    = []string{"have", "help"}
	hireLangLevels = []string{"speak", "fluent"}
)

// JobShift is a shift of the store a job is for, as it was when ticked.
type JobShift struct {
	Name  string `json:"name"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// GigDate is a day of a one-off job, from when to when.
type GigDate struct {
	Date  string `json:"date"` // YYYY-MM-DD
	Start string `json:"start"`
	End   string `json:"end"`
}

// gigDatesMax days of a one-off job; gigHoursGuess the hours a job paid by
// the job is taken to last when it does not say (§6.3)
const (
	gigDatesMax   = 14
	gigHoursGuess = 4
)

// JobLang is a language a job asks for, and how well.
type JobLang struct {
	Code  string `json:"code"`
	Level string `json:"level"` // speak, fluent
}

// JobIn is what a store writes (§7.2).
type JobIn struct {
	BrandID    int64       `json:"brand_id"`
	Category   string      `json:"category"`
	Title      string      `json:"title"`
	Kind       string      `json:"kind"`
	Headcount  int         `json:"headcount"`
	PayMin     int64       `json:"pay_min"`
	PayMax     int64       `json:"pay_max"`
	PayUnit    string      `json:"pay_unit"`
	PayNote    string      `json:"pay_note"`
	Shifts     []JobShift  `json:"shifts"`
	HoursNote  string      `json:"hours_note"`
	DaysWeek   int         `json:"days_week"`
	HoursWeek  int         `json:"hours_week"`
	Perks      []string    `json:"perks"`
	Langs      []JobLang   `json:"langs"`
	Experience string      `json:"experience"`
	Permit     string      `json:"permit"`
	Body       string      `json:"body"`
	Lang       string      `json:"lang"`
	Photos     []PostMedia `json:"photos"`
	// a one-off job's days and about how many hours it takes (§6.2)
	GigDates []GigDate `json:"gig_dates"`
	GigHours int       `json:"gig_hours"`
}

// perHour puts pay on one scale to compare it: a day of 8 hours, a month
// of 26 days, a job of the hours it says (or four, §6.3).
func perHour(amount int64, unit string, gigHours int) float64 {
	switch unit {
	case "day":
		return float64(amount) / 8
	case "month":
		return float64(amount) / 208
	case "job":
		if gigHours <= 0 {
			gigHours = gigHoursGuess
		}
		return float64(amount) / float64(gigHours)
	}
	return float64(amount)
}

// text is everything of a job the checks read.
func (in *JobIn) text() string {
	return strings.Join([]string{in.Title, in.PayNote, in.HoursNote, in.Body}, "\n")
}

func (in *JobIn) clean(perks []string) error {
	in.Title = strings.TrimSpace(in.Title)
	in.PayNote = strings.TrimSpace(in.PayNote)
	in.HoursNote = strings.TrimSpace(in.HoursNote)
	in.Body = strings.TrimSpace(in.Body)
	switch {
	case in.Title == "" || utf8.RuneCountInString(in.Title) > hireTitleMax:
		return ErrValidation(fmt.Sprintf("the title is 1 to %d characters", hireTitleMax))
	case !slices.Contains(hireKinds, in.Kind):
		return ErrValidation("full time, part time or by the hour")
	case in.Headcount < 1 || in.Headcount > 20:
		return ErrValidation("hire 1 to 20 people")
	case in.PayMin <= 0 || in.PayMax < in.PayMin || !slices.Contains(hireUnits, in.PayUnit) || in.PayUnit == "job" && in.Kind != "gig":
		// Q17: the pay is a range, never "to be agreed"; by the job only a one-off job
		return Err(http.StatusUnprocessableEntity, "PAY_RANGE", "give the pay from and to, by the hour, the day or the month")
	case in.Kind == "gig" && in.PayUnit == "month":
		return Err(http.StatusUnprocessableEntity, "PAY_RANGE", "a one-off job is paid by the hour, the day or the job")
	case in.PayMax > in.PayMin*5:
		return Err(http.StatusUnprocessableEntity, "PAY_RANGE", "the top of the pay is at most five times its bottom")
	case utf8.RuneCountInString(in.PayNote) > 40, utf8.RuneCountInString(in.HoursNote) > 60:
		return ErrValidation("a note is too long")
	case in.DaysWeek < 0 || in.DaysWeek > 7 || in.HoursWeek < 0 || in.HoursWeek > 84:
		return ErrValidation("days and hours a week are out of range")
	case utf8.RuneCountInString(in.Body) > hireBodyMax:
		return ErrValidation(fmt.Sprintf("the description is at most %d characters", hireBodyMax))
	case in.Experience == "":
		in.Experience = "any"
	}
	if !slices.Contains(hireExperience, in.Experience) {
		return ErrValidation("unknown experience")
	}
	if !slices.Contains(hirePermits, in.Permit) {
		return Err(http.StatusUnprocessableEntity, "PERMIT_NEEDED", "say whether the job needs the right to work already or the store helps get it")
	}
	if len(in.Shifts) > 6 {
		return ErrValidation("at most 6 shifts")
	}
	for i := range in.Shifts {
		s := &in.Shifts[i]
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" || utf8.RuneCountInString(s.Name) > 20 || !hhmmRe.MatchString(s.Start) || !hhmmRe.MatchString(s.End) {
			return ErrValidation("a shift has a name and times HH:MM")
		}
	}
	seen := map[string]bool{}
	out := []string{}
	for _, p := range in.Perks {
		if seen[p] {
			continue
		}
		if !slices.Contains(perks, p) {
			return ErrValidation("unknown perk " + p)
		}
		seen[p] = true
		out = append(out, p)
	}
	in.Perks = out
	langs := []JobLang{}
	seenL := map[string]bool{}
	for _, l := range in.Langs {
		if !slices.Contains(HireLangs, l.Code) || seenL[l.Code] {
			return ErrValidation("unknown language")
		}
		if l.Level == "" {
			l.Level = "speak"
		}
		if !slices.Contains(hireLangLevels, l.Level) {
			return ErrValidation("a language is spoken or fluent")
		}
		seenL[l.Code] = true
		langs = append(langs, l)
	}
	if len(langs) > 6 {
		return ErrValidation("at most 6 languages")
	}
	in.Langs = langs
	if in.Shifts == nil {
		in.Shifts = []JobShift{}
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	return in.cleanGig()
}

// cleanGig checks a one-off job's days (§6.2): one to fourteen, from
// yesterday (a store a time zone behind) to half a year away, in order;
// every other kind has none.
func (in *JobIn) cleanGig() error {
	if in.Kind != "gig" {
		in.GigDates, in.GigHours = []GigDate{}, 0
		return nil
	}
	if len(in.GigDates) == 0 || len(in.GigDates) > gigDatesMax {
		return Err(http.StatusUnprocessableEntity, "GIG_DATES", fmt.Sprintf("a one-off job says its days: 1 to %d", gigDatesMax))
	}
	if in.GigHours < 1 || in.GigHours > 24 {
		return Err(http.StatusUnprocessableEntity, "GIG_DATES", "say about how many hours the job takes")
	}
	from := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	to := time.Now().UTC().AddDate(0, 0, 183).Format("2006-01-02")
	seen := map[string]bool{}
	for _, d := range in.GigDates {
		if _, err := time.Parse("2006-01-02", d.Date); err != nil || d.Date < from || d.Date > to || seen[d.Date] {
			return Err(http.StatusUnprocessableEntity, "GIG_DATES", "the days are from today to half a year away, each once")
		}
		if !hhmmRe.MatchString(d.Start) || !hhmmRe.MatchString(d.End) {
			return Err(http.StatusUnprocessableEntity, "GIG_DATES", "a day has its times HH:MM")
		}
		seen[d.Date] = true
	}
	sort.Slice(in.GigDates, func(i, j int) bool { return in.GigDates[i].Date < in.GigDates[j].Date })
	return nil
}

// gigEnds is when a one-off job has no more days: the day after its last,
// where the store is. Zero for any other job.
func (in *JobIn) gigEnds(tz string) time.Time {
	if in.Kind != "gig" || len(in.GigDates) == 0 {
		return time.Time{}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	d, err := time.ParseInLocation("2006-01-02", in.GigDates[len(in.GigDates)-1].Date, loc)
	if err != nil {
		return time.Time{}
	}
	return d.AddDate(0, 0, 1)
}

// jobGigEnds is gigEnds of a job saved: when a one-off job has no more
// days; zero for any other (review 5b80f72 B25-5).
func jobGigEnds(ctx context.Context, q Querier, jobID int64) (time.Time, error) {
	var in JobIn
	var gig []byte
	var tz, country string
	var lat, lng *float64
	err := q.QueryRow(ctx, `SELECT j.kind, j.gig_dates, coalesce(b.timezone, ''), j.country_code, j.place_lat, j.place_lng
		FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id WHERE j.id=$1`, jobID).Scan(&in.Kind, &gig, &tz, &country, &lat, &lng)
	if err != nil {
		return time.Time{}, err
	}
	if in.Kind != "gig" {
		return time.Time{}, nil
	}
	_ = json.Unmarshal(gig, &in.GigDates)
	if tz == "" && lat != nil && lng != nil {
		tz = TimezoneOf(country, *lat, *lng)
	}
	return in.gigEnds(tz), nil
}

// errGigOver: a one-off job whose days are past runs again only with new days.
var errGigOver = Err(http.StatusConflict, "GIG_OVER", "the job's days are past: give it new days to run it again")

// ---- the store ----

// hireStore is what a job needs of its store.
type hireStore struct {
	ID                                          int64
	Name, Country, Province, City, District, TZ string
	Address, Currency, Slug                     string
	Lat, Lng                                    *float64
	OpenedAt                                    *time.Time
	CreatedAt                                   time.Time
	OffUntil                                    *time.Time
	Standing                                    bool
	// HireOnly: a merchant who signed up only to hire (docs/OPEN_HIRING_DESIGN.md §4.3);
	// BusinessType what the owner said the store is (its industry)
	HireOnly     bool
	BusinessType string
	// CustomerID: not a store but a person posting for their home or a
	// one-off job (§4.2), the place being where the work is; ForeignPhone:
	// their number is not of its country (Q3)
	CustomerID   int64
	ForeignPhone bool
	LiveIn       bool
}

func loadHireStore(ctx context.Context, q Querier, branchID int64, lock bool) (*hireStore, error) {
	s := &hireStore{ID: branchID}
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE OF b"
	}
	err := q.QueryRow(ctx, `SELECT b.name, coalesce(b.country_code, ''), b.province, b.city, b.district, b.timezone, b.address, b.currency, b.slug,
			b.lat, b.lng, b.opened_at, b.created_at, b.hire_off_until, (b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active'),
			'hire' = ANY (b.service_modes), b.business_type
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`+forUpdate, branchID).
		Scan(&s.Name, &s.Country, &s.Province, &s.City, &s.District, &s.TZ, &s.Address, &s.Currency, &s.Slug,
			&s.Lat, &s.Lng, &s.OpenedAt, &s.CreatedAt, &s.OffUntil, &s.Standing, &s.HireOnly, &s.BusinessType)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return s, err
}

func (s *hireStore) off() bool { return s.OffUntil != nil && s.OffUntil.After(time.Now()) }

var (
	errJobsOff     = Err(http.StatusForbidden, "JOBS_OFF", "jobs are switched off in this country")
	errJobNotFound = Err(http.StatusNotFound, "JOB_NOT_FOUND", "no such job")
)

func errHireOff(until time.Time) *Error {
	e := Err(http.StatusForbidden, "HIRE_OFF", "the platform stopped this store posting jobs")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until.UTC().Format(time.RFC3339)}
	} else {
		e.Details = map[string]any{"forever": true}
	}
	return e
}

// hirePerksOf are the perks the store's country offers.
func (a *App) hirePerksOf(ctx context.Context, country string) ([]string, error) {
	c, err := a.channelCountry(ctx, country)
	if err != nil {
		return nil, err
	}
	return append(slices.Clone(HirePerks), c.Perks...), nil
}

// ---- checks ----

// JobCheck is the list beside the form (§7.2), ticked as the store writes,
// and what the platform will do with it.
type JobCheck struct {
	// pay, place, fee, discrim, contact, abroad: true when it passes
	Checks map[string]bool `json:"checks"`
	// the words to take out, by check
	Found map[string][]string `json:"found"`
	// low_pay: under the platform's note of the local minimum wage (a hint);
	// high_pay, new_store, struck, words, and (docs/OPEN_HIRING_DESIGN.md
	// §7.2) role (a kind of job the platform looks at each of), risky (a
	// word of work often a scam), brand and same_ip (the store's warning
	// signs), mixed (jobs of three industries in a week): the platform looks first
	Flags   []string `json:"flags"`
	Held    bool     `json:"held"`
	MinWage *MinWage `json:"min_wage,omitempty"`
	// Median: what jobs of the kind in the city pay an hour, when there are enough
	Median float64 `json:"median_hour,omitempty"`
	// Rule: the rule of 不收的工作 the job breaks (§7.1), 0 when none
	Rule int `json:"rule,omitempty"`
	// MinWageBlock: the country blocks a pay under its minimum wage (Q8)
	MinWageBlock bool `json:"min_wage_block,omitempty"`
}

func (c *JobCheck) ok() bool {
	for _, v := range c.Checks {
		if !v {
			return false
		}
	}
	return true
}

// checkJob reads a job against the rules: what blocks it, what holds it.
func (a *App) checkJob(ctx context.Context, q Querier, st *hireStore, in *JobIn, selfID int64) (*JobCheck, *TextCheck, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	country, err := a.channelCountry(ctx, st.Country)
	if err != nil {
		return nil, nil, err
	}
	out := &JobCheck{Checks: map[string]bool{}, Found: map[string][]string{}, Flags: []string{}, MinWageBlock: country.MinWageBlock}
	out.Checks["pay"] = in.PayMin > 0 && in.PayMax >= in.PayMin && slices.Contains(hireUnits, in.PayUnit)
	out.Checks["place"] = st.Lat != nil && strings.TrimSpace(st.Address) != ""
	hc := checkJobText(in.text())
	out.Checks["fee"] = len(hc.Fee) == 0
	out.Checks["discrim"] = len(hc.Discrim) == 0
	out.Checks["abroad"] = len(hc.Abroad) == 0
	out.Checks["contact"] = hc.Contact == ""
	if len(hc.Fee) > 0 {
		out.Found["fee"] = hc.Fee
	}
	if len(hc.Discrim) > 0 {
		out.Found["discrim"] = hc.Discrim
	}
	if len(hc.Abroad) > 0 {
		out.Found["abroad"] = hc.Abroad
	}
	if hc.Contact != "" {
		out.Found["contact"] = []string{hc.Contact}
	}
	// work the channel does not take, and what is often a scam (§7.1)
	out.Checks["banned"] = len(hc.Banned) == 0
	if len(hc.Banned) > 0 {
		out.Found["banned"], out.Rule = hc.Banned, hc.Rule
	}
	if len(hc.Hold) > 0 {
		out.Flags = append(out.Flags, "risky")
		out.Held = true
	}
	cat, _, err := hireCategoryOf(ctx, q, in.Category)
	if err != nil {
		return nil, nil, err
	}
	if cat != nil && cat.Prereview {
		out.Flags = append(out.Flags, "role")
		out.Held = true
	}
	tc, err := a.checkText(ctx, in.text(), false)
	if err != nil {
		return nil, nil, err
	}
	if tc.Block {
		out.Checks["words"] = false
		out.Found["words"] = tc.Hits
	}
	if tc.Held {
		out.Flags = append(out.Flags, "words")
		out.Held = true
	}
	// the store: new, or dealt with in the last 30 days (§7.1); one that
	// only hires has no orders, its jobs that went out count instead; its
	// warning signs, and the industries of its jobs of the week
	// (docs/OPEN_HIRING_DESIGN.md §7.2). A person: their first jobs, a job
	// living in, a number not of the country, dealt with lately (§7.2)
	var orders, posted int
	var struck bool
	var signs, inds []string
	if st.CustomerID != 0 {
		out.Checks["person_cat"] = cat != nil && slices.Contains(cat.Who, "person")
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_actions WHERE customer_id=$1
					AND (target_kind='job' AND kind IN ('remove', 'severe') OR kind = 'hire_off_customer')
					AND created_at > now() - interval '30 days' AND appeal <> 'overturned'),
				(SELECT count(*) FROM hire_posts WHERE customer_id=$1 AND published_at IS NOT NULL AND status <> 'removed' AND id <> $2),
				coalesce((SELECT array_agg(DISTINCT c.industry) FROM hire_posts p JOIN hire_categories c ON c.code = p.category
					WHERE p.customer_id=$1 AND p.id <> $2 AND p.created_at > now() - interval '7 days' AND p.status <> 'deleted'), '{}')`,
			st.CustomerID, selfID).Scan(&struck, &posted, &inds); err != nil {
			return nil, nil, err
		}
		if posted < rules.PersonJobsHeld {
			out.Flags = append(out.Flags, "person_new")
			out.Held = true
		}
		if st.LiveIn || len(hc.LiveIn) > 0 {
			out.Flags = append(out.Flags, "live_in")
			out.Held = true
		}
		if st.ForeignPhone && country.HireForeignPhoneHold {
			out.Flags = append(out.Flags, "foreign_phone")
			out.Held = true
		}
	} else {
		if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM orders WHERE branch_id=$1 AND fulfillment_status IN ('delivered', 'picked_up', 'dined')),
				EXISTS (SELECT 1 FROM moderation_actions WHERE branch_id=$1 AND target_kind='job' AND kind IN ('remove', 'severe', 'hire_off')
					AND created_at > now() - interval '30 days' AND appeal <> 'overturned'),
				(SELECT count(*) FROM hire_posts WHERE branch_id=$1 AND published_at IS NOT NULL AND status <> 'removed' AND id <> $2),
				coalesce((SELECT array_agg(DISTINCT f.kind ORDER BY f.kind) FROM merchant_flags f JOIN branches b ON b.merchant_id = f.merchant_id
					WHERE b.id=$1 AND f.cleared_at IS NULL AND f.kind IN ('brand', 'same_ip')), '{}'),
				coalesce((SELECT array_agg(DISTINCT c.industry) FROM hire_posts p JOIN hire_categories c ON c.code = p.category
					WHERE p.branch_id=$1 AND p.id <> $2 AND p.created_at > now() - interval '7 days' AND p.status <> 'deleted'), '{}')`,
			st.ID, selfID).Scan(&orders, &struck, &posted, &signs, &inds); err != nil {
			return nil, nil, err
		}
		newDays := time.Duration(rules.JobNewDays) * 24 * time.Hour
		if st.HireOnly && (time.Since(st.CreatedAt) < newDays || posted < rules.JobNewPosts) ||
			!st.HireOnly && (st.OpenedAt == nil || time.Since(*st.OpenedAt) < newDays || orders < rules.JobNewOrders) {
			out.Flags = append(out.Flags, "new_store")
			out.Held = true
		}
	}
	// the same description by another poster this week (同文多号, §7.2)
	if body := strings.TrimSpace(in.Body); utf8.RuneCountInString(body) >= 20 {
		var others int
		// a poster is a person, or a merchant (its stores post the same text rightly)
		if err := q.QueryRow(ctx, `SELECT count(DISTINCT CASE WHEN j.poster = 'person' THEN -j.customer_id ELSE b.merchant_id END)
			FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id
			WHERE md5(j.body) = md5($1) AND char_length(j.body) >= 20 AND j.created_at > now() - interval '7 days' AND j.status <> 'deleted'
				AND NOT (j.poster = 'person' AND j.customer_id = $3)
				AND NOT (j.poster = 'store' AND b.merchant_id IS NOT DISTINCT FROM (SELECT merchant_id FROM branches WHERE id = $2))`,
			body, st.ID, st.CustomerID).Scan(&others); err != nil {
			return nil, nil, err
		}
		if others > 0 {
			out.Flags = append(out.Flags, "same_text")
			out.Held = true
		}
	}
	if struck {
		out.Flags = append(out.Flags, "struck")
		out.Held = true
	}
	for _, f := range signs {
		out.Flags = append(out.Flags, f)
		out.Held = true
	}
	if cat != nil && !slices.Contains(inds, cat.Industry) {
		inds = append(inds, cat.Industry)
	}
	if len(inds) >= 3 {
		out.Flags = append(out.Flags, "mixed")
		out.Held = true
	}
	// the pay: under the local minimum (a hint, or a block where the law
	// says so), far over what the city pays (held)
	mw, err := minWageFor(ctx, q, st.Country, st.Province, st.City, in.Category)
	if err != nil {
		return nil, nil, err
	}
	if mw != nil && mw.Currency == st.Currency {
		out.MinWage = mw
		if in.PayMin > 0 && perHour(in.PayMin, in.PayUnit, in.GigHours) < perHour(mw.Amount, mw.Unit, 0) {
			if country.MinWageBlock {
				out.Checks["min_wage"] = false
			} else {
				out.Flags = append(out.Flags, "low_pay")
			}
		} else if country.MinWageBlock {
			out.Checks["min_wage"] = true
		}
	}
	rows, err := q.Query(ctx, `SELECT j.pay_min, j.pay_max, j.pay_unit, j.gig_hours`+jobFromSQL+`
		WHERE j.category=$1 AND j.status='published' AND j.currency=$2 AND j.id <> $3 AND `+jobCountrySQL+` = upper(coalesce(nullif($4, ''), 'PH'))
			AND `+jobCitySQL+` = $5 AND j.created_at > now() - interval '180 days'`, in.Category, st.Currency, selfID, st.Country, st.City)
	if err != nil {
		return nil, nil, err
	}
	var hours []float64
	for rows.Next() {
		var lo, hi int64
		var unit string
		var gh int
		if err := rows.Scan(&lo, &hi, &unit, &gh); err != nil {
			rows.Close()
			return nil, nil, err
		}
		hours = append(hours, (perHour(lo, unit, gh)+perHour(hi, unit, gh))/2)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(hours) >= hireMedianMin {
		sort.Float64s(hours)
		m := hours[len(hours)/2]
		if len(hours)%2 == 0 {
			m = (hours[len(hours)/2-1] + hours[len(hours)/2]) / 2
		}
		out.Median = math.Round(m)
		if perHour(in.PayMax, in.PayUnit, in.GigHours) > m*rules.JobHighPayX {
			out.Flags = append(out.Flags, "high_pay")
			out.Held = true
		}
	}
	return out, tc, nil
}

// errJobCheck says what of a job has to change before it goes out.
func errJobCheck(c *JobCheck) *Error {
	e := Err(http.StatusUnprocessableEntity, "JOB_CHECK", "the job cannot go out as it is: change what is marked")
	failed := []string{}
	for _, k := range []string{"pay", "place", "fee", "discrim", "abroad", "contact", "banned", "person_cat", "min_wage", "words"} {
		if v, ok := c.Checks[k]; ok && !v {
			failed = append(failed, k)
		}
	}
	d := map[string]any{"failed": failed, "found": c.Found}
	if c.Rule > 0 {
		d["rule"] = c.Rule
	}
	e.Details = d
	return e
}

// PreviewJob runs the checks on what the store is writing (§7.2).
func (a *App) PreviewJob(ctx context.Context, branchID, jobID int64, in JobIn) (*JobCheck, error) {
	st, err := loadHireStore(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	perks, err := a.hirePerksOf(ctx, st.Country)
	if err != nil {
		return nil, err
	}
	// a half written form is checked as far as it goes
	in.Title = strings.TrimSpace(in.Title)
	_ = in.clean(perks)
	c, _, err := a.checkJob(ctx, a.DB, st, &in, jobID)
	return c, err
}

// ---- writing ----

// JobForm is what the form offers the store.
type JobForm struct {
	// Categories: the kinds of job a merchant may post, of Industries
	// (docs/OPEN_HIRING_DESIGN.md §5.4); Industry the one the form opens
	// on: the last job's, else the store's own
	Categories []HireCategory `json:"categories"`
	Industries []HireIndustry `json:"industries"`
	Industry   string         `json:"industry"`
	// HireOnly: a merchant who only hires; MinWageBlock: the country
	// blocks a pay under the minimum wage
	HireOnly     bool       `json:"hire_only"`
	MinWageBlock bool       `json:"min_wage_block"`
	Perks        []string   `json:"perks"`
	Langs        []string   `json:"langs"`
	Shifts       []JobShift `json:"shifts"`
	Currency     string     `json:"currency"`
	Address      string     `json:"address"`
	Located      bool       `json:"located"`
	MinWage      *MinWage   `json:"min_wage,omitempty"`
	Brands       []PostFace `json:"brands"`
	BrandIDs     []int64    `json:"brand_ids"`
	JobDays      int        `json:"job_days"`
	JobsOn       bool       `json:"jobs_on"`
	// Write: "帮我写描述" can be offered (§7.2)
	Write bool `json:"write"`
	// Off: the platform stopped the store posting jobs until then
	Off     *time.Time `json:"off_until,omitempty"`
	Forever bool       `json:"off_forever,omitempty"`
}

func (a *App) JobFormOf(ctx context.Context, branchID int64) (*JobForm, error) {
	st, err := loadHireStore(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	country, err := a.channelCountry(ctx, st.Country)
	if err != nil {
		return nil, err
	}
	tree, err := a.HireTreeOf(ctx, false)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &JobForm{Write: a.postWriteModel(cr) != "", Categories: []HireCategory{}, Industries: []HireIndustry{},
		Perks: append(slices.Clone(HirePerks), country.Perks...), Langs: HireLangs, Shifts: []JobShift{},
		Currency: st.Currency, Address: st.Address, Located: st.Lat != nil && st.Address != "", JobDays: rules.JobDays, JobsOn: country.JobsOn,
		Brands: []PostFace{}, BrandIDs: []int64{}, HireOnly: st.HireOnly, MinWageBlock: country.MinWageBlock}
	has := map[string]bool{}
	for _, c := range tree.Cats {
		if slices.Contains(c.Who, "merchant") {
			out.Categories = append(out.Categories, c)
			has[c.Industry] = true
		}
	}
	for _, x := range tree.Industries {
		if has[x.Code] {
			out.Industries = append(out.Industries, x)
		}
	}
	// the industry of the last job, else the store's own (§5.4)
	var last string
	if err := a.DB.QueryRow(ctx, `SELECT c.industry FROM hire_posts p JOIN hire_categories c ON c.code = p.category
		WHERE p.branch_id=$1 AND p.status <> 'deleted' ORDER BY p.id DESC LIMIT 1`, branchID).Scan(&last); err != nil && !isNoRows(err) {
		return nil, err
	}
	for _, ind := range []string{last, IndustryOf(st.BusinessType)} {
		if out.Industry == "" && has[ind] {
			out.Industry = ind
		}
	}
	if out.Industry == "" && len(out.Industries) > 0 {
		out.Industry = out.Industries[0].Code
	}
	if st.off() {
		if st.OffUntil.Year() >= 9000 {
			out.Forever = true
		} else {
			out.Off = st.OffUntil
		}
	}
	if out.MinWage, err = minWageFor(ctx, a.DB, st.Country, st.Province, st.City, ""); err != nil {
		return nil, err
	}
	ws, err := a.WorkShifts(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if ws.Current != nil && ws.Current.Enabled {
		for _, s := range ws.Current.Shifts {
			out.Shifts = append(out.Shifts, JobShift{Name: s.Name, Start: s.Start, End: s.End})
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND status='active' ORDER BY is_main DESC, sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	faces, err := brandFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out.BrandIDs = append(out.BrandIDs, id)
		out.Brands = append(out.Brands, faces[id])
	}
	return out, nil
}

// readJobPhotos checks the pictures are the store's own uploads (videos are not offered).
func (a *App) readJobPhotos(ctx context.Context, q Querier, branchID int64, in []PostMedia) ([]PostMedia, error) {
	for _, m := range in {
		if m.T != "image" {
			return nil, ErrValidation("a job shows pictures only")
		}
	}
	if len(in) > hirePhotosMax {
		return nil, ErrValidation(fmt.Sprintf("a job shows at most %d pictures", hirePhotosMax))
	}
	return a.readPostMedia(ctx, q, branchID, in)
}

// SavedJob is what a write did.
type SavedJob struct {
	ID     int64    `json:"id"`
	Status string   `json:"status"` // published, pending
	Flags  []string `json:"flags"`
}

// CreateJob posts a job for the store (§7.1, §7.2).
func (a *App) CreateJob(ctx context.Context, branchID, userID int64, in JobIn, idemKey string) (*SavedJob, error) {
	return a.writeJob(ctx, branchID, userID, 0, in, idemKey)
}

// EditJob changes a job; the checks run again, and a job that now needs
// the platform's look waits for it.
func (a *App) EditJob(ctx context.Context, branchID, userID, jobID int64, in JobIn) (*SavedJob, error) {
	return a.writeJob(ctx, branchID, userID, jobID, in, "")
}

func (a *App) writeJob(ctx context.Context, branchID, userID, jobID int64, in JobIn, idemKey string) (*SavedJob, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	crules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SavedJob{Flags: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("hire:%d", branchID)
		if jobID == 0 {
			if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
				return err
			}
		}
		st, err := loadHireStore(ctx, tx, branchID, true)
		if err != nil {
			return err
		}
		if st.off() {
			return errHireOff(*st.OffUntil)
		}
		country, err := a.channelCountry(ctx, st.Country)
		if err != nil {
			return err
		}
		if !country.JobsOn {
			return errJobsOff
		}
		if st.Lat == nil || strings.TrimSpace(st.Address) == "" {
			return Err(http.StatusUnprocessableEntity, "NEED_ADDRESS", "set the store's address on the map first: it is the place of work")
		}
		perks := append(slices.Clone(HirePerks), country.Perks...)
		if err := in.clean(perks); err != nil {
			return err
		}
		cat, on, err := hireCategoryOf(ctx, tx, in.Category)
		if err != nil {
			return err
		}
		if cat == nil || !on {
			return ErrValidation("pick the kind of job")
		}
		if !slices.Contains(cat.Who, "merchant") {
			return Err(http.StatusUnprocessableEntity, "CATEGORY_NOT_MERCHANT", "this kind of job is posted by people for their home, not by a merchant")
		}
		br, err := loadBrand(ctx, tx, branchID, in.BrandID)
		if err == ErrNotFound || err == nil && br.Status != "active" {
			return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
		}
		if err != nil {
			return err
		}
		var old struct {
			status, phase string
		}
		if jobID != 0 {
			err := tx.QueryRow(ctx, `SELECT status, phase FROM hire_posts WHERE id=$1 AND branch_id=$2 FOR UPDATE`, jobID, branchID).Scan(&old.status, &old.phase)
			if isNoRows(err) {
				return errJobNotFound
			}
			if err != nil {
				return err
			}
			switch old.status {
			case "folded":
				return Err(http.StatusConflict, "JOB_FOLDED", "the job is hidden after reports until the platform decides")
			case "removed", "deleted":
				return errJobNotFound
			}
		} else {
			var live, today, same int
			if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending', 'published') AND phase = 'open'),
					count(*) FILTER (WHERE created_at > now() - interval '1 day'),
					count(*) FILTER (WHERE created_at > now() - interval '1 day' AND title=$2 AND body=$3)
				FROM hire_posts WHERE branch_id=$1`, branchID, in.Title, in.Body).Scan(&live, &today, &same); err != nil {
				return err
			}
			if same > 0 {
				return Err(http.StatusConflict, "JOB_REPEAT", "the same job was posted in the last 24 hours")
			}
			if live >= rules.JobsLive {
				return errDailyLimit("jobs_live", rules.JobsLive)
			}
			if today >= rules.JobsDay {
				return errDailyLimit("jobs", rules.JobsDay)
			}
		}
		chk, tc, err := a.checkJob(ctx, tx, st, &in, jobID)
		if err != nil {
			return err
		}
		if !chk.ok() {
			return errJobCheck(chk)
		}
		photos, err := a.readJobPhotos(ctx, tx, branchID, in.Photos)
		if err != nil {
			return err
		}
		photosJSON, _ := json.Marshal(photos)
		shiftsJSON, _ := json.Marshal(in.Shifts)
		langsJSON, _ := json.Marshal(in.Langs)
		gigJSON, _ := json.Marshal(in.GigDates)
		// a one-off job ends after its last day, a run of days at most (§6.2)
		expires := time.Now().Add(time.Duration(rules.JobDays) * 24 * time.Hour)
		if end := in.gigEnds(st.TZ); !end.IsZero() && end.Before(expires) {
			expires = end
		}
		status := "published"
		if chk.Held {
			status = "pending"
		}
		// an edit of a job out already that needs no look stays out; one waiting keeps waiting
		if jobID != 0 && old.status == "pending" {
			status = "pending"
		}
		if jobID == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO hire_posts (branch_id, brand_id, by_user_id, category, title, kind, headcount, pay_min, pay_max, pay_unit,
					currency, pay_note, shifts, hours_note, days_week, hours_week, perks, langs, experience, permit, body, lang, photos, status, held, flags,
					expires_at, published_at, gig_dates, gig_hours)
				VALUES ($1,$2,nullif($3,0),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,
					$27, CASE WHEN $24 = 'published' THEN now() END, $28, $29) RETURNING id`,
				branchID, br.ID, userID, in.Category, in.Title, in.Kind, in.Headcount, in.PayMin, in.PayMax, in.PayUnit, st.Currency, in.PayNote,
				shiftsJSON, in.HoursNote, in.DaysWeek, in.HoursWeek, in.Perks, langsJSON, in.Experience, in.Permit, in.Body, in.Lang, photosJSON,
				status, status == "pending", chk.Flags, expires, gigJSON, in.GigHours).Scan(&jobID)
		} else {
			// a one-off job's days decide when it ends (within a run of days from now)
			_, err = tx.Exec(ctx, `UPDATE hire_posts SET brand_id=$3, category=$4, title=$5, kind=$6, headcount=$7, pay_min=$8, pay_max=$9, pay_unit=$10,
					pay_note=$11, shifts=$12, hours_note=$13, days_week=$14, hours_week=$15, perks=$16, langs=$17, experience=$18, permit=$19, body=$20,
					lang=$21, photos=$22, status=$23, held=$24, flags=$25, tr='{}', updated_at=now(), gig_dates=$26, gig_hours=$27,
					expires_at = CASE WHEN $6 = 'gig' THEN $28 ELSE expires_at END,
					published_at = CASE WHEN $23 = 'published' THEN coalesce(published_at, now()) ELSE published_at END
				WHERE id=$1 AND branch_id=$2`, jobID, branchID, br.ID, in.Category, in.Title, in.Kind, in.Headcount, in.PayMin, in.PayMax, in.PayUnit,
				in.PayNote, shiftsJSON, in.HoursNote, in.DaysWeek, in.HoursWeek, in.Perks, langsJSON, in.Experience, in.Permit, in.Body, in.Lang,
				photosJSON, status, status == "pending", chk.Flags, gigJSON, in.GigHours, expires)
		}
		if err != nil {
			return err
		}
		out.ID, out.Status, out.Flags = jobID, status, chk.Flags
		if err := a.afterJobWrite(ctx, tx, rules, crules, jobID, Poster{BranchID: branchID}, status, chk, tc); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, map[bool]string{true: "hire.create", false: "hire.edit"}[old.status == ""],
			map[string]any{"job_id": jobID, "title": in.Title, "status": status, "flags": chk.Flags}); err != nil {
			return err
		}
		if old.status == "" {
			return idemSave(ctx, tx, scope, idemKey, out)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// flagWords are the flags of a job as the queue shows them ("#high_pay").
func flagWords(flags []string, tc *TextCheck) []string {
	out := []string{}
	for _, f := range flags {
		if f != "words" {
			out = append(out, "#"+f)
		}
	}
	if tc != nil {
		out = append(out, tc.Hits...)
	}
	return out
}

// afterJobWrite opens the job's case: held, it waits for the platform; out,
// a low pay or a watched word puts it in the queue, the model reads it, and
// one in ten is looked at (§8.1, §8.3); of a person's, three in ten
// (docs/OPEN_HIRING_DESIGN.md §7.2).
func (a *App) afterJobWrite(ctx context.Context, tx pgx.Tx, rules ChannelRules, crules CommunityRules, jobID int64, p Poster, status string,
	chk *JobCheck, tc *TextCheck) error {
	words := flagWords(chk.Flags, tc)
	sample := rules.JobSamplePct
	if p.person() {
		sample = rules.PersonSamplePct
	}
	open := func(source string, priority int, words []string) error {
		_, err := openCase(ctx, tx, caseIn{Kind: "job", ID: jobID, BranchID: p.BranchID, CustomerID: p.CustomerID, Source: source, Priority: priority, Words: words})
		return err
	}
	if status == "pending" {
		if err := open("prereview", 2, words); err != nil {
			return err
		}
	} else {
		if slices.Contains(chk.Flags, "low_pay") || (tc != nil && (tc.Held || tc.Rude)) {
			if err := open("words", 3, words); err != nil {
				return err
			}
		} else if sample > 0 && rand.IntN(100) < sample {
			if err := open("sample", 3, nil); err != nil {
				return err
			}
		}
	}
	if a.aiReviewOn(crules) {
		return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "job", ID: jobID})
	}
	return nil
}

// SetJobPhase is the store's switch (§7.2): hiring again, full, or closed.
// Full or closed, the applications still going are closed, and their
// conversations close some days later; open again, they come back.
func (a *App) SetJobPhase(ctx context.Context, branchID, userID, jobID int64, phase string) error {
	return a.setJobPhase(ctx, Poster{BranchID: branchID, UserID: userID}, jobID, phase)
}

func (a *App) setJobPhase(ctx context.Context, p Poster, jobID int64, phase string) error {
	if !slices.Contains([]string{"open", "full", "closed"}, phase) {
		return ErrValidation("open, full or closed")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status, was string
		var expires time.Time
		err := tx.QueryRow(ctx, `SELECT status, phase, expires_at FROM hire_posts WHERE id=$1 AND `+p.jobCol()+`=$2 FOR UPDATE`, jobID, p.id()).
			Scan(&status, &was, &expires)
		if isNoRows(err) || err == nil && (status == "removed" || status == "deleted") {
			return errJobNotFound
		}
		if err != nil {
			return err
		}
		if was == phase {
			return nil
		}
		if phase == "open" {
			if expires.Before(time.Now()) || was == "expired" {
				return Err(http.StatusConflict, "JOB_EXPIRED", "the job ended: renew it")
			}
			// opening again is posting again: not while stopped or paused (R31)
			if err := p.mayPost(ctx, tx); err != nil {
				return err
			}
			if err := p.checkLive(ctx, tx, rules); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_posts SET phase=$2, closed_at = CASE WHEN $2 = 'open' THEN NULL ELSE now() END, updated_at=now()
			WHERE id=$1`, jobID, phase); err != nil {
			return err
		}
		if phase == "open" {
			if err := reopenApplications(ctx, tx, jobID); err != nil {
				return err
			}
		} else if err := a.closeApplications(ctx, tx, rules, jobID); err != nil {
			return err
		}
		return p.audit(ctx, tx, "hire.phase", map[string]any{"job_id": jobID, "phase": phase})
	})
}

// RenewJob gives a job another run of days (§7.2), from an ended one too.
func (a *App) RenewJob(ctx context.Context, branchID, userID, jobID int64) error {
	return a.renewJob(ctx, Poster{BranchID: branchID, UserID: userID}, jobID)
}

func (a *App) renewJob(ctx context.Context, p Poster, jobID int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := p.mayPost(ctx, tx); err != nil {
			return err
		}
		var status, phase string
		err = tx.QueryRow(ctx, `SELECT status, phase FROM hire_posts WHERE id=$1 AND `+p.jobCol()+`=$2 FOR UPDATE`, jobID, p.id()).Scan(&status, &phase)
		if isNoRows(err) || err == nil && (status == "removed" || status == "deleted") {
			return errJobNotFound
		}
		if err != nil {
			return err
		}
		if phase != "open" {
			if err := p.checkLive(ctx, tx, rules); err != nil {
				return err
			}
		}
		// a one-off job runs to its last day, never past it (review 5b80f72 B25-5)
		expires := time.Now().Add(time.Duration(rules.JobDays) * 24 * time.Hour)
		end, err := jobGigEnds(ctx, tx, jobID)
		if err != nil {
			return err
		}
		if !end.IsZero() {
			if !end.After(time.Now()) {
				return errGigOver
			}
			if end.Before(expires) {
				expires = end
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_posts SET expires_at = $2, reminded_at=NULL, phase='open',
			closed_at=NULL, updated_at=now() WHERE id=$1`, jobID, expires); err != nil {
			return err
		}
		if phase != "open" {
			if err := reopenApplications(ctx, tx, jobID); err != nil {
				return err
			}
		}
		return p.audit(ctx, tx, "hire.renew", map[string]any{"job_id": jobID})
	})
}

// DeleteJob takes a job down for good; its conversations stay readable until they close.
func (a *App) DeleteJob(ctx context.Context, branchID, userID, jobID int64) error {
	return a.deleteJob(ctx, Poster{BranchID: branchID, UserID: userID}, jobID)
}

func (a *App) deleteJob(ctx context.Context, p Poster, jobID int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE hire_posts SET status='deleted', gone_at=now(), phase = CASE WHEN phase='open' THEN 'closed' ELSE phase END,
			closed_at=coalesce(closed_at, now()) WHERE id=$1 AND `+p.jobCol()+`=$2 AND status NOT IN ('removed', 'deleted')`, jobID, p.id())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errJobNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), decision='keep', note=$2
			WHERE target_kind='job' AND target_id=$1 AND status='open' AND NOT ('report' = ANY(sources))`, jobID,
			map[bool]string{true: "职位已被发布人删除", false: "职位已被门店删除"}[p.person()]); err != nil {
			return err
		}
		if err := a.closeApplications(ctx, tx, rules, jobID); err != nil {
			return err
		}
		return p.audit(ctx, tx, "hire.delete", map[string]any{"job_id": jobID})
	})
}

// ---- reading ----

// JobStore is the store of a job as an applicant sees it (§7.3): the
// certified store card.
type JobStore struct {
	Brand PostFace `json:"brand"`
	Name  string   `json:"name"`
	// Rating is the store's score (rating.go), none for one that only
	// hires; Reviews are the recent ones it is of
	Rating  float64 `json:"rating,omitempty"`
	Reviews int     `json:"reviews"`
	Days    int     `json:"days"`   // on the platform
	Orders  int     `json:"orders"` // finished
	New     bool    `json:"new"`
	// HireOnly: a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §5.3):
	// "商家 · 只招人 · 开店 2 个月 · 招过 4 次人", never "认证门店"; Days
	// are since it signed up, Hires the people it hired here, Industry its own
	HireOnly bool   `json:"hire_only,omitempty"`
	Hires    int    `json:"hires"`
	Industry string `json:"industry,omitempty"`
	Slug     string `json:"slug,omitempty"`
	Address  string `json:"address,omitempty"`
	District string `json:"district,omitempty"`
	City     string `json:"city,omitempty"`
	// the store's place is public: the map of the job shows it (§7.3); a
	// person's is the point shown, some hundred metres off (docs/OPEN_HIRING_DESIGN.md §10)
	Lat *float64 `json:"lat,omitempty"`
	Lng *float64 `json:"lng,omitempty"`
	// Person: a person posted it for their home or a one-off job
	// (docs/OPEN_HIRING_DESIGN.md §8): "个人发布 · 手机号已验证 · 在平台 1 年 ·
	// 招过 1 次人"; Name is what they go by, Days since they joined, Hires
	// the people they hired here, District the area of the place of work
	Person bool `json:"person,omitempty"`
	// CameDays: how many days ago they last had their messages open (0:
	// today), none when never seen or hidden; AnswerH: the hours their middle
	// answer takes, 0 where there is nothing to say it from (jobPosters)
	CameDays *int `json:"came_days,omitempty"`
	AnswerH  int  `json:"answer_h,omitempty"`
}

// JobCard is a job in a list.
type JobCard struct {
	ID         int64     `json:"id"`
	Category   string    `json:"category"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"`
	Headcount  int       `json:"headcount"`
	PayMin     int64     `json:"pay_min"`
	PayMax     int64     `json:"pay_max"`
	PayUnit    string    `json:"pay_unit"`
	Currency   string    `json:"currency"`
	PayNote    string    `json:"pay_note,omitempty"`
	Perks      []string  `json:"perks"`
	Langs      []JobLang `json:"langs"`
	Experience string    `json:"experience"`
	Permit     string    `json:"permit"`
	At         time.Time `json:"at"`
	Phase      string    `json:"phase"`
	Store      JobStore  `json:"store"`
	DistanceM  *int      `json:"distance_m,omitempty"`
	// a one-off job's days and hours (docs/OPEN_HIRING_DESIGN.md §6.2)
	GigDates []GigDate `json:"gig_dates,omitempty"`
	GigHours int       `json:"gig_hours,omitempty"`
	// for the store's own list and the applicant's
	Status string `json:"status,omitempty"`
	// Poster: store or person (docs/OPEN_HIRING_DESIGN.md §4); LiveIn: living
	// in the employer's home
	Poster string `json:"poster"`
	LiveIn bool   `json:"live_in,omitempty"`
	// Ad: the card is an ad (广告 ⓘ, docs/LISTING_ADS_DESIGN.md TG69)
	Ad *ListingAd `json:"ad,omitempty"`
	// the reader's own (readerJobs): what of it matches their card, and
	// whether they keep it
	Fit *JobFit `json:"fit,omitempty"`
	Fav bool    `json:"fav,omitempty"`

	branchID, brandID, customerID int64
	lat, lng                      *float64
	hour                          float64
	country                       string
}

// A job's poster is a store or a person (docs/OPEN_HIRING_DESIGN.md §4):
// these say a job's place, name and country whichever it is. A person's
// place is the point shown, its area and city: the real point and the door
// are never read here (§10).
const (
	jobLatSQL     = `j.at_lat`
	jobLngSQL     = `j.at_lng`
	jobCountrySQL = `j.at_country`
	jobCitySQL    = `(CASE WHEN j.poster = 'person' THEN j.city ELSE b.city END)`
)

const jobCardCols = `j.id, coalesce(j.branch_id, 0), coalesce(j.brand_id, (SELECT id FROM brands WHERE branch_id = j.branch_id AND is_main), 0), j.category, j.title,
	j.kind, j.headcount, j.pay_min, j.pay_max, j.pay_unit, j.currency, j.pay_note, j.perks, j.langs, j.experience, j.permit,
	coalesce(j.published_at, j.created_at), j.phase, j.status, ` + jobLatSQL + `, ` + jobLngSQL + `,
	CASE WHEN j.poster = 'person' THEN j.poster_name ELSE b.name END, CASE WHEN j.poster = 'person' THEN '' ELSE b.address END,
	CASE WHEN j.poster = 'person' THEN j.place_area ELSE b.district END, ` + jobCitySQL + `, j.gig_dates, j.gig_hours,
	j.poster, coalesce(j.customer_id, 0), j.live_in, ` + jobCountrySQL

func scanJobCard(r pgx.CollectableRow) (*JobCard, error) {
	c := &JobCard{}
	var langs, gig []byte
	err := r.Scan(&c.ID, &c.branchID, &c.brandID, &c.Category, &c.Title, &c.Kind, &c.Headcount, &c.PayMin, &c.PayMax, &c.PayUnit, &c.Currency,
		&c.PayNote, &c.Perks, &langs, &c.Experience, &c.Permit, &c.At, &c.Phase, &c.Status, &c.lat, &c.lng, &c.Store.Name, &c.Store.Address,
		&c.Store.District, &c.Store.City, &gig, &c.GigHours, &c.Poster, &c.customerID, &c.LiveIn, &c.country)
	c.Store.Person = c.Poster == "person"
	_ = json.Unmarshal(langs, &c.Langs)
	if c.Langs == nil {
		c.Langs = []JobLang{}
	}
	c.setGig(gig)
	c.Store.Lat, c.Store.Lng = c.lat, c.lng
	c.hour = perHour(c.PayMax, c.PayUnit, c.GigHours)
	return c, err
}

// setDistance says how far the job is from a point: to the metre for a
// store, from the point shown and to half a kilometre (never under one) for
// a person's job, so no number of readers finds the real place from it
// (docs/OPEN_HIRING_DESIGN.md §10).
func (c *JobCard) setDistance(from LatLng) {
	if c.lat == nil || c.lng == nil {
		return
	}
	m := jobMetres(from, LatLng{*c.lat, *c.lng}, c.Poster == "person")
	c.DistanceM = &m
}

func jobMetres(from, at LatLng, person bool) int {
	m := int(math.Round(metresBetween(from, at)))
	if person {
		m = max(500, int(math.Round(float64(m)/500))*500)
	}
	return m
}

// setGig reads a one-off job's days; any other job has none.
func (c *JobCard) setGig(raw []byte) {
	c.GigDates = nil
	if c.Kind == "gig" {
		_ = json.Unmarshal(raw, &c.GigDates)
	}
}

// dressJobs fills in the store cards: the brand, its rating, the store's days and orders.
func (a *App) dressJobs(ctx context.Context, list []*JobCard) error {
	if len(list) == 0 {
		return nil
	}
	var brandIDs, branchIDs, people []int64
	for _, c := range list {
		if c.Poster == "person" {
			if !slices.Contains(people, c.customerID) {
				people = append(people, c.customerID)
			}
			continue
		}
		if !slices.Contains(brandIDs, c.brandID) {
			brandIDs = append(brandIDs, c.brandID)
		}
		if !slices.Contains(branchIDs, c.branchID) {
			branchIDs = append(branchIDs, c.branchID)
		}
	}
	persons, err := hirePersonFaces(ctx, a.DB, people)
	if err != nil {
		return err
	}
	faces, err := brandFaces(ctx, a.DB, brandIDs)
	if err != nil {
		return err
	}
	// the store's score under the platform's rules (rating.go): the
	// reviews of the last months
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return err
	}
	type rating struct {
		n int
		r float64
	}
	ratings := map[int64]rating{}
	rows, err := a.DB.Query(ctx, `SELECT brand_id, count(*), coalesce(round(avg(rating), 1), 0)::float8 FROM reviews
		WHERE brand_id = ANY($1) AND created_at >= $2 GROUP BY brand_id`, brandIDs, rules.since(time.Now()))
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var r rating
		if err := rows.Scan(&id, &r.n, &r.r); err != nil {
			rows.Close()
			return err
		}
		ratings[id] = r
	}
	rows.Close()
	// a read cut short is an error, not cards without their ratings (review 5b80f72 B25-14)
	if err := rows.Err(); err != nil {
		return err
	}
	type store struct {
		since     time.Time
		preparing bool
		orders    int
		hireOnly  bool
		hires     int
		industry  string
		slug      string
	}
	stores := map[int64]store{}
	rows, err = a.DB.Query(ctx, `SELECT b.id, coalesce(b.opened_at, b.created_at), b.opened_at IS NULL,
			(SELECT count(*) FROM orders o WHERE o.branch_id = b.id AND o.fulfillment_status IN ('delivered', 'picked_up', 'dined')),
			'hire' = ANY (b.service_modes), (SELECT count(*) FROM hire_applications x WHERE x.branch_id = b.id AND x.status = 'hired'),
			b.business_type, b.slug
		FROM branches b WHERE b.id = ANY($1)`, branchIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var s store
		var bt string
		if err := rows.Scan(&id, &s.since, &s.preparing, &s.orders, &s.hireOnly, &s.hires, &bt, &s.slug); err != nil {
			rows.Close()
			return err
		}
		s.industry = IndustryOf(bt)
		stores[id] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range list {
		if c.Poster == "person" {
			p := persons[c.customerID]
			c.Store.Days, c.Store.Hires = p.days, p.hires
			c.Store.Brand = PostFace{Kind: "person", Name: c.Store.Name}
			continue
		}
		c.Store.Brand = faces[c.brandID]
		s := stores[c.branchID]
		// one that only hires sells nothing and has no score (§5.3)
		if !s.hireOnly {
			r := ratings[c.brandID]
			c.Store.Rating, _ = rules.score(r.r, r.n)
			c.Store.Reviews = r.n
		}
		c.Store.Days = int(time.Since(s.since).Hours() / 24)
		c.Store.Orders = s.orders
		c.Store.Hires, c.Store.Slug = s.hires, s.slug
		// one that only hires is a merchant, never new nor certified (§5.3)
		c.Store.HireOnly = s.hireOnly
		c.Store.New = !s.hireOnly && (s.preparing || c.Store.Days < 30)
		if s.hireOnly {
			c.Store.Industry = s.industry
		}
	}
	return nil
}

// jobLiveSQL is a job the channel shows: out, hiring, not ended, of a store
// standing and not stopped, in a country where jobs are on ($1: those off).
// A person's job shows while their account is open and the platform has
// not stopped them posting (docs/OPEN_HIRING_DESIGN.md §7.3).
const jobLiveSQL = `j.status = 'published' AND j.phase = 'open' AND j.expires_at > now()
	AND ` + jobPosterSQL + `
	AND NOT (` + jobCountrySQL + ` = ANY($1::text[]))`

// jobPosterSQL: the job's store stands and is not stopped, or its person.
const jobPosterSQL = `(j.poster = 'store' AND b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active'
			AND (b.hire_off_until IS NULL OR b.hire_off_until <= now())
		OR j.poster = 'person' AND pc.closed_at IS NULL AND (pc.hire_off_until IS NULL OR pc.hire_off_until <= now()))`

// jobPosterGoneSQL is jobPosterSQL for a list: the few stores and people
// whose jobs are not shown are asked for once, not each job's.
const jobPosterGoneSQL = ` AND (j.branch_id IS NULL OR j.branch_id NOT IN (SELECT xb.id FROM branches xb JOIN merchants xm ON xm.id = xb.merchant_id
			WHERE xb.deleted_at IS NOT NULL OR xm.deleted_at IS NOT NULL OR xm.status <> 'active' OR xb.hire_off_until > now()))
	AND (j.customer_id IS NULL OR j.customer_id NOT IN (SELECT xc.id FROM customers xc WHERE xc.closed_at IS NOT NULL
		UNION ALL SELECT xc.id FROM customers xc WHERE xc.hire_off_until > now()))`

const jobFromSQL = ` FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id LEFT JOIN merchants m ON m.id = b.merchant_id
	LEFT JOIN customers pc ON pc.id = j.customer_id `

// JobQuery is what the channel's page asks for (§7.3).
type JobQuery struct {
	Lat, Lng *float64
	Cat      string
	// Ind: the jobs of one industry (docs/OPEN_HIRING_DESIGN.md §5.2);
	// Poster: merchant (stores and merchants who only hire) or person (§13.3)
	Ind    string
	Poster string
	Q      string
	Sort   string // near (the default), new, pay
	Kind   string // full, part (part and by the hour), gig
	Perks  []string
	Lang   string
	// MinPay: at least this much in MinUnit
	MinPay  int64
	MinUnit string
	// DistKm: how far; 0 is the whole city
	DistKm int
	Offset int
	// PlazaID: the city the plaza's channels are read in (PLAZA_RADIUS_DESIGN
	// §6.5): "全城" is its circle; Far what is past it, in its country
	PlazaID int64
	Far     bool
	// Ads: the list with its ads (docs/LISTING_ADS_DESIGN.md §5.1): 附近,
	// the default order, and a search in it; Seen the ads of the pages
	// before (TG67)
	Ads  bool
	Seen []string
	// CustomerID reads the list, 0 nobody signed in: with a job card, what
	// fits it (Sort "fit") and how much of each job does
	CustomerID int64
	// Box: a part of the map (south, west, north, east) instead of a circle
	Box *[4]float64
}

// JobPage is a page of the channel.
type JobPage struct {
	Jobs []*JobCard `json:"jobs"`
	More bool       `json:"more"`
	// Next: where the next page starts (an ad from further down makes a page longer, TG66)
	Next int  `json:"next"`
	On   bool `json:"on"`
	// Cats: the kinds of job the platform has on, for the row of kinds
	Cats []string `json:"cats"`
	// Inds: the industries with jobs where the page looks, the most first
	// (the row of industries, §5.2), counted before the industry and the
	// kind of job are chosen
	Inds []IndustryCount `json:"inds"`
	// Gigs: how many of those are one-off jobs (短工日历)
	Gigs int `json:"gigs"`
	// Sort: the order it is in: "fit" only for a reader with a job card
	Sort string `json:"sort"`
	// Fits: how many match the reader's card, with the first page; none
	// for a reader without one
	Fits *JobFits `json:"fits,omitempty"`
}

// IndustryCount is an industry and how many jobs it has, one-off ones among them.
type IndustryCount struct {
	Code string `json:"code"`
	N    int    `json:"n"`
	Gigs int    `json:"gigs,omitempty"`
}

// candidateJobs loads the live jobs anywhere that pass where (its arguments
// from $2), the last written first: a city's page for the search engines, a
// store's own. The channel's own list is read in steps (Jobs).
func (a *App) candidateJobs(ctx context.Context, where string, args ...any) ([]*JobCard, error) {
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	if off == nil {
		off = []string{}
	}
	all := append(append([]any{off}, args...), candidateCap/2)
	rows, err := a.DB.Query(ctx, `SELECT `+jobCardCols+jobFromSQL+`WHERE `+jobLiveSQL+where+` ORDER BY j.id DESC LIMIT $`+strconv.Itoa(len(all)), all...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanJobCard)
}

// jobTable is what the list is read from (SP9). A person's job is said to
// the nearest half kilometre.
var jobTable = &listTable{from: "hire_posts j", alias: "j",
	phases: []string{`j.status = 'published' AND j.phase = 'open'`},
	lat:    jobLatSQL, lng: jobLngSQL, at: `coalesce(j.published_at, j.created_at)`,
	aux: `CASE WHEN j.poster = 'person' THEN 1 ELSE 0 END::float8`, slack: 0.26}

// jobPayTable is jobTable for the best paid first (pay_hour is perHour of a
// job's top pay).
var jobPayTable = func() *listTable { t := *jobTable; t.aux = `j.pay_hour`; return &t }()

// jobCards are the cards of what was picked, in its order, with how far
// they are from a point.
func (a *App) jobCards(ctx context.Context, picks []listPick, from *LatLng) ([]*JobCard, error) {
	if len(picks) == 0 {
		return []*JobCard{}, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT `+jobCardCols+jobFromSQL+`WHERE j.id = ANY($1)`, pickedIDs(picks))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanJobCard)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if from != nil {
			c.setDistance(*from)
		}
	}
	return inPicked(picks, list, func(c *JobCard) int64 { return c.ID }), nil
}

// jobIndustries counts the live jobs of the place by industry, all of them
// (not only those read back), the most first.
func (a *App) jobIndustries(ctx context.Context, area listArea, tests listTests) ([]IndustryCount, error) {
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	rows, err := a.DB.Query(ctx, `SELECT c.industry, count(*), count(*) FILTER (WHERE j.kind = 'gig') FROM `+jobTable.from+` JOIN hire_categories c ON c.code = j.category
		JOIN hire_industries i ON i.code = c.industry AND i.active
		WHERE c.active AND `+jobTable.phases[0]+jobTable.around(area, arg)+` AND `+jobTable.pass(area, tests, arg)+`
		GROUP BY c.industry ORDER BY count(*) DESC, c.industry`, replan(args)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (IndustryCount, error) {
		var x IndustryCount
		return x, r.Scan(&x.Code, &x.N, &x.Gigs)
	})
}

func latLngOf(lat, lng *float64) *LatLng {
	if lat == nil || lng == nil {
		return nil
	}
	return &LatLng{*lat, *lng}
}

// jobsDeepest is how far down the list goes.
const jobsDeepest = 2000

// jobLook is where a query looks for jobs, and the tests of them.
type jobLook struct {
	q       *JobQuery
	city    *plazaInfo
	country string  // the city's, "" without one
	from    *LatLng // where the distances are from
	area    listArea
	off     []string // the countries where jobs are off
}

// jobLook finds where a query looks.
func (a *App) jobLook(ctx context.Context, q *JobQuery) (*jobLook, error) {
	if q.Box != nil && !houseBoxOK(*q.Box) {
		return nil, ErrValidation("a part of the map, 250 km a side at most")
	}
	km := q.DistKm
	if km <= 0 || km > hireCityKm {
		km = hireCityKm
	}
	city, err := a.circleKept(ctx, q.PlazaID)
	if err != nil {
		return nil, err
	}
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	if off == nil {
		off = []string{}
	}
	if q.Far {
		q.Sort, q.Box = "near", nil
	}
	l := &jobLook{q: q, city: city, from: latLngOf(q.Lat, q.Lng), off: off}
	l.area = listArea{near: nearOf(l.from, km)}
	if city != nil {
		// in the city's country (§6.6); "附近" from the reader in its circle, else from its middle
		l.country, l.from = city.Country, city.origin(l.from)
		switch {
		case q.Far:
			// past the circle, the nearest first: what is in it does not crowd it out (review 2e50bcc M09)
			l.area.near = &nearRule{at: *city.Center, km: city.RadiusKm, far: true, from: *l.from}
		case q.DistKm > 0:
			l.area.near = nearOf(l.from, km)
		default:
			l.area.near = nearOf(city.Center, city.RadiusKm)
		}
	}
	if q.Box != nil {
		l.area = listArea{box: q.Box}
	}
	return l, nil
}

// asked is what is asked for but the industry and the kind of job: those are counted.
func (l *jobLook) asked(arg func(any) string) string {
	where := jobListTests(l.q, arg) + ` AND j.at_country <> ALL(` + arg(l.off) + `)`
	if l.country != "" {
		where += ` AND j.at_country = ` + arg(l.country)
	}
	return where
}

// tests are all that is asked for.
func (l *jobLook) tests(arg func(any) string) string {
	where := l.asked(arg)
	if l.q.Ind != "" {
		where += ` AND j.category IN (SELECT c.code FROM hire_categories c JOIN hire_industries i ON i.code = c.industry
				WHERE c.active AND i.active AND c.industry = ` + arg(l.q.Ind) + `)`
	}
	if l.q.Cat != "" {
		where += ` AND j.category = ` + arg(l.q.Cat)
	}
	return where
}

// Jobs lists the channel (§7.3): what fits the reader's card (by what the
// two say, hire_fit.go), what is near, newest, or best paid; no guessing
// what someone likes.
func (a *App) Jobs(ctx context.Context, q JobQuery) (*JobPage, error) {
	if q.Offset < 0 || q.Offset > jobsDeepest {
		return nil, ErrValidation("offset out of range")
	}
	look, err := a.jobLook(ctx, &q)
	if err != nil {
		return nil, err
	}
	city, country, from, area, asked, tests := look.city, look.country, look.from, look.area, look.asked, look.tests
	out := &JobPage{Jobs: []*JobCard{}, On: true, Cats: []string{}, Inds: []IndustryCount{}, Sort: q.Sort}
	cats, err := a.HireCategories(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, c := range cats {
		out.Cats = append(out.Cats, c.Code)
	}
	if city == nil && q.Far {
		return out, nil
	}
	plain := q.Poster == "" && q.Kind == "" && len(q.Perks) == 0 && q.Lang == "" && q.MinPay <= 0 && strings.TrimSpace(q.Q) == ""
	// the industries counted on what the place has, then the one chosen and
	// the kind of job (§5.2); a city's own, a minute old at most
	read := func(ctx context.Context) ([]IndustryCount, error) { return a.jobIndustries(ctx, area, asked) }
	switch {
	case q.Far || q.Offset > 0:
		// said with the first page
		out.Inds = nil
	case plain && city != nil && q.DistKm <= 0 && q.Box == nil:
		out.Inds, _, err = a.channels.jobInds.Get(ctx, strconv.FormatInt(city.ID, 10), read)
	default:
		out.Inds, err = read(ctx)
	}
	if err != nil {
		return nil, err
	}
	for _, i := range out.Inds {
		out.Gigs += i.Gigs
	}
	// what fits the reader's card, counted with the first page; a page
	// further down by it has one still, or is 附近 again
	if q.CustomerID != 0 && !q.Far && (q.Offset == 0 || q.Sort == "fit") {
		if out.Fits, err = a.countFits(ctx, q.CustomerID, area, tests); err != nil {
			return nil, err
		}
	}
	if q.Sort == "fit" && out.Fits == nil || q.Sort == "" {
		q.Sort = "near"
	}
	table, order := jobTable, listOrder{key: newestKey}
	switch {
	case q.Sort == "fit":
		table, tests = jobFitTable(q.CustomerID), fitTest(tests)
		if from != nil {
			order.key = func(p *listPick) float64 {
				return float64(jobMetres(*from, LatLng{p.lat, p.lng}, int(p.aux)%2 == 1)) / 1000
			}
		}
	case q.Sort == "pay":
		table, order.key = jobPayTable, func(p *listPick) float64 { return -p.aux }
		order.index = `j.pay_hour DESC`
	case q.Sort == "new" || from == nil:
		order.index = `coalesce(j.published_at, j.created_at) DESC`
	default:
		order = listOrder{from: *from, byDist: true, key: func(p *listPick) float64 {
			return float64(jobMetres(*from, LatLng{p.lat, p.lng}, p.aux == 1)) / 1000
		}}
	}
	out.Sort = q.Sort
	if country == "" {
		order.index = ""
	}
	order.only = func(arg func(any) string) string { return `j.at_country = ` + arg(country) }
	picks, _, err := table.first(ctx, a.DB, area, order, tests, plain && q.Ind == "" && q.Cat == "", q.Offset+hirePageSize+1)
	if err != nil {
		return nil, err
	}
	if q.Offset >= len(picks) {
		return out, nil
	}
	end := min(q.Offset+hirePageSize, len(picks))
	out.More, out.Next = end < len(picks) && end < jobsDeepest, end
	page := picks[q.Offset:end]
	if out.Jobs, err = a.jobCards(ctx, page, from); err != nil {
		return nil, err
	}
	// ads by the default order (附近) and a search in it, in the circle
	// only (TG63, TG64)
	if q.Ads && q.Sort == "near" && !q.Far && city != nil {
		on, err := tgChannelOn(ctx, a.DB, city.Country, tgChJobs)
		if err != nil {
			return nil, err
		}
		if on {
			// the promoted ones further down the list bid too (TG66)
			p, err := tgPromotedNow(ctx, a.DB, tgChJobs, city.Country)
			if err != nil {
				return nil, err
			}
			further, err := table.after(ctx, a.DB, area, order, func(arg func(any) string) string {
				return tests(arg) + ` AND (j.id = ANY(` + arg(p.ids) + `) OR j.branch_id = ANY(` + arg(p.stores) + `)
					AND (j.brand_id = ANY(` + arg(p.brands) + `) OR j.brand_id IS NULL AND j.branch_id = ANY(` + arg(p.main) + `)))`
			}, page[len(page)-1])
			if err != nil {
				return nil, err
			}
			more, err := a.jobCards(ctx, further, from)
			if err != nil {
				return nil, err
			}
			if out.Jobs, err = a.jobAds(ctx, city.Country, q, slices.Concat(out.Jobs, more), len(out.Jobs)); err != nil {
				return nil, err
			}
		}
	}
	return out, a.dressForReader(ctx, q.CustomerID, out.Jobs)
}

// dressForReader fills in the cards of a page of jobs: the posters, how
// lately they came and how soon they answer, and what is the reader's own.
func (a *App) dressForReader(ctx context.Context, customerID int64, list []*JobCard) error {
	if err := a.dressJobs(ctx, list); err != nil {
		return err
	}
	if err := a.jobPosters(ctx, customerID, list); err != nil {
		return err
	}
	return a.readerJobs(ctx, customerID, list)
}

// jobListTests are the tests of the channel's list (jobLiveSQL's but the
// phase and the country) and of what was asked for.
func jobListTests(q *JobQuery, arg func(any) string) string {
	where := ` AND j.expires_at > now()`
	switch q.Poster {
	case "merchant":
		where += ` AND j.poster = 'store'`
	case "person":
		where += ` AND j.poster = 'person'`
	}
	switch q.Kind {
	case "full":
		where += ` AND j.kind = 'full'`
	case "part":
		where += ` AND j.kind IN ('part', 'hourly')`
	case "gig":
		where += ` AND j.kind = 'gig'`
	}
	for _, p := range q.Perks {
		where += ` AND ` + arg(p) + ` = ANY(j.perks)`
	}
	// only a language a job can ask for: anything else matches no job
	// (and is never spelt into JSON by hand; review 58fcf7d L58)
	if q.Lang != "" {
		if slices.Contains(HireLangs, q.Lang) {
			want, _ := json.Marshal([]map[string]string{{"code": q.Lang}})
			where += ` AND j.langs @> ` + arg(string(want)) + `::jsonb`
		} else {
			where += ` AND false`
		}
	}
	if s := strings.TrimSpace(q.Q); s != "" {
		p := arg("%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%")
		where += ` AND (j.title ILIKE ` + p + ` OR j.poster = 'person' AND j.poster_name ILIKE ` + p +
			` OR j.branch_id IN (SELECT x.id FROM branches x WHERE x.name ILIKE ` + p + `)
			OR j.brand_id IN (SELECT x.id FROM brands x WHERE x.name ILIKE ` + p + ` OR x.name_en ILIKE ` + p + `))`
	}
	if q.MinPay > 0 && slices.Contains(hireUnits, q.MinUnit) {
		where += ` AND j.pay_hour >= ` + arg(perHour(q.MinPay, q.MinUnit, 0)) + `::float8`
	}
	return where + jobPosterGoneSQL
}

// JobDetail is one job (§7.3).
type JobDetail struct {
	JobCard
	Shifts    []JobShift  `json:"shifts"`
	HoursNote string      `json:"hours_note,omitempty"`
	DaysWeek  int         `json:"days_week,omitempty"`
	HoursWeek int         `json:"hours_week,omitempty"`
	Body      string      `json:"body"`
	Lang      string      `json:"lang"`
	Photos    []PostMedia `json:"photos"`
	Expires   time.Time   `json:"expires_at"`
	// the reader's application, if any
	Applied *MyApplicationRef `json:"applied,omitempty"`
	// Asked: they only asked it something (hire_ask.go)
	Asked *JobAsked `json:"asked,omitempty"`
	// HasCard: the reader has a job card already
	HasCard bool `json:"has_card"`
	// ApplyAge the reader says they have reached to apply (§7.4)
	ApplyAge int `json:"apply_age"`
	// Reach: how far it is for a reader with a card
	Reach *JobReach `json:"reach,omitempty"`
}

// MyApplicationRef points at the reader's application of a job.
type MyApplicationRef struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Thread int64  `json:"thread_id"`
}

const jobDetailCols = `, j.shifts, j.hours_note, j.days_week, j.hours_week, j.body, j.lang, j.photos, j.expires_at, j.gig_dates, j.gig_hours`

// JobOf is a job for anyone. One that is not out is not found, except by
// whoever applied to it (they keep seeing what they applied to).
func (a *App) JobOf(ctx context.Context, id, customerID int64, lat, lng *float64) (*JobDetail, error) {
	return a.jobOf(ctx, id, customerID, lat, lng, true)
}

// jobOf is JobOf; count says a person read it (the server's own page for
// search engines does not count, docs/SEO_DESIGN.md §7.6).
func (a *App) jobOf(ctx context.Context, id, customerID int64, lat, lng *float64, count bool) (*JobDetail, error) {
	var d JobDetail
	var shifts, photos, gig []byte
	var langs []byte
	var country string
	var stopped bool
	err := a.DB.QueryRow(ctx, `SELECT `+jobCardCols+jobDetailCols+`, `+jobCountrySQL+`,
			coalesce(j.poster = 'store' AND (m.deleted_at IS NOT NULL OR m.status IS DISTINCT FROM 'active' OR b.hire_off_until > now())
				OR j.poster = 'person' AND (pc.closed_at IS NOT NULL OR pc.hire_off_until > now()), false)
		`+jobFromSQL+`WHERE j.id=$1 AND j.status <> 'deleted' AND (j.poster = 'person' OR b.deleted_at IS NULL)
			AND (EXISTS (SELECT 1 FROM hire_applications x WHERE x.post_id = j.id AND x.customer_id = $2)
				OR j.status = 'published'
					-- a poster the platform stopped, or a closed account: their jobs are gone
					-- for all but who applied (docs/SECURITY_REVIEW_NEW_MODULES.md R33)
					-- (a merchant stopped too: as the lists, review 5b80f72 B25-6)
					AND (j.poster = 'store' AND m.deleted_at IS NULL AND m.status = 'active' AND (b.hire_off_until IS NULL OR b.hire_off_until <= now())
						OR j.poster = 'person' AND pc.closed_at IS NULL AND (pc.hire_off_until IS NULL OR pc.hire_off_until <= now())))`, id, customerID).
		Scan(&d.ID, &d.branchID, &d.brandID, &d.Category, &d.Title, &d.Kind, &d.Headcount, &d.PayMin, &d.PayMax, &d.PayUnit, &d.Currency, &d.PayNote,
			&d.Perks, &langs, &d.Experience, &d.Permit, &d.At, &d.Phase, &d.Status, &d.lat, &d.lng, &d.Store.Name, &d.Store.Address, &d.Store.District,
			&d.Store.City, &gig, &d.GigHours, &d.Poster, &d.customerID, &d.LiveIn, &d.country,
			&shifts, &d.HoursNote, &d.DaysWeek, &d.HoursWeek, &d.Body, &d.Lang, &photos, &d.Expires, &gig, &d.GigHours, &country, &stopped)
	if isNoRows(err) {
		return nil, errJobNotFound
	}
	if err != nil {
		return nil, err
	}
	d.Store.Person = d.Poster == "person"
	d.Store.Lat, d.Store.Lng = d.lat, d.lng
	d.setGig(gig)
	_ = json.Unmarshal(langs, &d.Langs)
	_ = json.Unmarshal(shifts, &d.Shifts)
	_ = json.Unmarshal(photos, &d.Photos)
	if d.Langs == nil {
		d.Langs = []JobLang{}
	}
	if d.Shifts == nil {
		d.Shifts = []JobShift{}
	}
	if d.Photos == nil {
		d.Photos = []PostMedia{}
	}
	if d.Expires.Before(time.Now()) && d.Phase == "open" {
		d.Phase = "expired"
	}
	// what one who applied still sees of a poster stopped: no longer hiring
	if d.Status != "published" || stopped && d.Phase == "open" {
		d.Phase = "closed"
	}
	if lat != nil && lng != nil {
		d.setDistance(LatLng{*lat, *lng})
	}
	if err := a.dressForReader(ctx, customerID, []*JobCard{&d.JobCard}); err != nil {
		return nil, err
	}
	if d.Reach, err = a.jobReach(ctx, customerID, &d.JobCard, latLngOf(lat, lng)); err != nil {
		return nil, err
	}
	c, err := a.channelCountry(ctx, country)
	if err != nil {
		return nil, err
	}
	d.ApplyAge = c.ApplyAge
	d.Status = ""
	if customerID != 0 {
		var ref MyApplicationRef
		err := a.DB.QueryRow(ctx, `SELECT x.id, x.status, coalesce(t.id, 0) FROM hire_applications x LEFT JOIN deal_threads t ON t.application_id = x.id
			WHERE x.post_id=$1 AND x.customer_id=$2`, id, customerID).Scan(&ref.ID, &ref.Status, &ref.Thread)
		if err == nil && ref.Status == "asking" {
			if d.Asked, err = jobAskedOf(ctx, a.DB, ref.ID); err != nil {
				return nil, err
			}
		} else if err == nil {
			d.Applied = &ref
		} else if !isNoRows(err) {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM seeker_cards WHERE customer_id=$1)`, customerID).Scan(&d.HasCard); err != nil {
			return nil, err
		}
	}
	if count && d.Applied == nil && d.Phase == "open" {
		_ = a.countView(ctx, viewedHire, id)
	}
	return &d, nil
}

// StoreJobs are the jobs a store is hiring for, on its page and its own site (§5.4).
func (a *App) StoreJobs(ctx context.Context, slug string) ([]*JobCard, error) {
	list, _, err := a.StoreHiring(ctx, slug)
	return list, err
}

// HireMerchant is what the page of a merchant who only hires says of it
// (docs/OPEN_HIRING_DESIGN.md §5.3): "商家 · 只招人 · 开店 2 个月 · 招过 4
// 次人", its industry; nil for a store that sells.
type HireMerchant struct {
	Days     int    `json:"days"`
	Hires    int    `json:"hires"`
	Industry string `json:"industry"`
	Jobs     int    `json:"jobs"` // hiring now
}

// StoreHiring is the store's jobs that are out and, for a merchant who only
// hires, what its page says of it.
func (a *App) StoreHiring(ctx context.Context, slug string) ([]*JobCard, *HireMerchant, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, nil, err
	}
	list, err := a.candidateJobs(ctx, ` AND j.branch_id = $2`, b.ID)
	if err != nil {
		return nil, nil, err
	}
	if err := a.dressJobs(ctx, list); err != nil {
		return nil, nil, err
	}
	if !b.HireOnly() {
		return list, nil, nil
	}
	m := &HireMerchant{Industry: IndustryOf(b.BusinessType), Jobs: len(list)}
	var since time.Time
	if err := a.DB.QueryRow(ctx, `SELECT created_at,
			(SELECT count(*) FROM hire_applications x WHERE x.branch_id = b.id AND x.status = 'hired')
		FROM branches b WHERE b.id = $1`, b.ID).Scan(&since, &m.Hires); err != nil {
		return nil, nil, err
	}
	m.Days = int(time.Since(since).Hours() / 24)
	return list, m, nil
}

// ---- the store's own list ----

// StoreJob is a job in the store's list.
type StoreJob struct {
	JobDetail
	Held     bool        `json:"held"`
	Flags    []string    `json:"flags"`
	Views    int         `json:"views"`
	Applies  int         `json:"applies"`
	Waiting  int         `json:"waiting"` // new applications
	Created  time.Time   `json:"created_at"`
	Action   *PostAction `json:"action,omitempty"`
	BrandID  int64       `json:"brand_id"`
	Reminded bool        `json:"reminded,omitempty"`
}

// StoreJobs lists the store's jobs: hiring first, then the rest, newest first.
func (a *App) StoreJobList(ctx context.Context, branchID int64) ([]*StoreJob, error) {
	rows, err := a.DB.Query(ctx, `SELECT j.id FROM hire_posts j WHERE j.branch_id=$1 AND j.status <> 'deleted'
			AND (j.status <> 'removed' OR j.gone_at > now() - interval '90 days')
		ORDER BY (j.phase = 'open' AND j.status IN ('pending', 'published')) DESC, j.id DESC LIMIT 200`, branchID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := []*StoreJob{}
	for _, id := range ids {
		j, err := a.storeJob(ctx, branchID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

// StoreJobOf is one of the store's jobs, whatever its state.
func (a *App) StoreJobOf(ctx context.Context, branchID, id int64) (*StoreJob, error) {
	return a.storeJob(ctx, branchID, id)
}

func (a *App) storeJob(ctx context.Context, branchID, id int64) (*StoreJob, error) {
	return a.postedJob(ctx, Poster{BranchID: branchID}, id)
}

// postedJob is one of a poster's jobs, whatever its state: a store's, or a
// person's (docs/OPEN_HIRING_DESIGN.md §9), with the place as the public sees it.
func (a *App) postedJob(ctx context.Context, p Poster, id int64) (*StoreJob, error) {
	var j StoreJob
	var shifts, photos, langs, gig []byte
	var reminded *time.Time
	err := a.DB.QueryRow(ctx, `SELECT `+jobCardCols+jobDetailCols+`,
			j.held, j.flags, j.views, j.applies, (SELECT count(*) FROM hire_applications x WHERE x.post_id = j.id AND x.status = 'new'),
			j.created_at, j.reminded_at
		`+jobFromSQL+`WHERE j.id=$1 AND j.`+p.jobCol()+`=$2 AND j.status <> 'deleted'`, id, p.id()).
		Scan(&j.ID, &j.branchID, &j.brandID, &j.Category, &j.Title, &j.Kind, &j.Headcount, &j.PayMin, &j.PayMax, &j.PayUnit, &j.Currency, &j.PayNote,
			&j.Perks, &langs, &j.Experience, &j.Permit, &j.At, &j.Phase, &j.Status, &j.lat, &j.lng, &j.Store.Name, &j.Store.Address, &j.Store.District,
			&j.Store.City, &gig, &j.GigHours, &j.Poster, &j.customerID, &j.LiveIn, &j.country,
			&shifts, &j.HoursNote, &j.DaysWeek, &j.HoursWeek, &j.Body, &j.Lang, &photos, &j.Expires, &gig, &j.GigHours,
			&j.Held, &j.Flags, &j.Views, &j.Applies, &j.Waiting, &j.Created, &reminded)
	if isNoRows(err) {
		return nil, errJobNotFound
	}
	if err != nil {
		return nil, err
	}
	j.BrandID = j.brandID
	if p.CustomerID != 0 {
		j.BrandID = 0
	}
	j.Store.Person = j.Poster == "person"
	j.Store.Lat, j.Store.Lng = j.lat, j.lng
	j.setGig(gig)
	j.Reminded = reminded != nil
	_ = json.Unmarshal(langs, &j.Langs)
	_ = json.Unmarshal(shifts, &j.Shifts)
	_ = json.Unmarshal(photos, &j.Photos)
	if j.Langs == nil {
		j.Langs = []JobLang{}
	}
	if j.Shifts == nil {
		j.Shifts = []JobShift{}
	}
	if j.Photos == nil {
		j.Photos = []PostMedia{}
	}
	if j.Flags == nil {
		j.Flags = []string{}
	}
	if j.Phase == "open" && j.Expires.Before(time.Now()) {
		j.Phase = "expired"
	}
	if j.Status == "removed" {
		var act PostAction
		var until *time.Time
		err := a.DB.QueryRow(ctx, `SELECT id, kind, rule, created_at, appeal, created_at + make_interval(days => $3)
			FROM moderation_actions WHERE target_kind='job' AND target_id=$1 AND `+p.actionCol()+`=$2 ORDER BY id DESC LIMIT 1`, id, p.id(), a.appealDays(ctx)).
			Scan(&act.ID, &act.Kind, &act.Rule, &act.At, &act.Appeal, &until)
		if err == nil {
			if act.Appeal == "" && until != nil && until.After(time.Now()) {
				act.Until = until
			}
			j.Action = &act
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	return &j, a.dressJobs(ctx, []*JobCard{&j.JobCard})
}

// appealDays is how long a decision can be appealed.
func (a *App) appealDays(ctx context.Context) int {
	r, err := a.communityRules(ctx)
	if err != nil {
		return 14
	}
	return r.AppealDays
}

// HireBadge is the dot on the menu: applications the store has not opened.
func (a *App) HireBadge(ctx context.Context, branchID int64) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM hire_applications x JOIN branches b ON b.id = x.branch_id
		WHERE x.branch_id=$1 AND x.status IN ('new', 'asking') AND x.created_at > coalesce(b.hire_seen_at, '-infinity')`, branchID).Scan(&n)
	return n, err
}

// SeenHire takes the dot off the menu.
func (a *App) SeenHire(ctx context.Context, branchID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE branches SET hire_seen_at=now() WHERE id=$1`, branchID)
	return err
}

// IndustryOf is the industry of what an owner said the store is when
// signing up (docs/OPEN_HIRING_DESIGN.md §4.3): the kinds of food place are
// food, and so are billiard halls and karaoke (they sign up there, and hire
// waiters and cashiers); a grocery is retail; the kinds of beauty place
// (hair, nails, skin, massage, pets, photo studios: docs/SERVICE_DESIGN.md
// §4) are beauty; a car wash is repairs; gyms and tutoring schools are
// education; the other industries are their own
// code.
func IndustryOf(businessType string) string {
	switch businessType {
	case "", "quick", "full", "tea", "bakery", "other", "venue":
		return "food"
	case "mart":
		return "retail"
	case "hair", "nails", "skin", "massage", "pet", "photo":
		return "beauty"
	case "car":
		return "repair"
	case "parcel":
		return "transport"
	case "fitness", "tutor":
		return "education"
	}
	return businessType
}
