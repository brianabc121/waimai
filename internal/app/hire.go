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
	"strings"
	"sync"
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
	hireKinds      = []string{"full", "part", "hourly"}
	hireUnits      = []string{"hour", "day", "month"}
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
}

// perHour puts pay on one scale to compare it: a day of 8 hours, a month
// of 26 days.
func perHour(amount int64, unit string) float64 {
	switch unit {
	case "day":
		return float64(amount) / 8
	case "month":
		return float64(amount) / 208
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
	case in.PayMin <= 0 || in.PayMax < in.PayMin || !slices.Contains(hireUnits, in.PayUnit):
		// Q17: the pay is a range, never "to be agreed"
		return Err(http.StatusUnprocessableEntity, "PAY_RANGE", "give the pay from and to, by the hour, the day or the month")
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
	return nil
}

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
}

func loadHireStore(ctx context.Context, q Querier, branchID int64, lock bool) (*hireStore, error) {
	s := &hireStore{ID: branchID}
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE OF b"
	}
	err := q.QueryRow(ctx, `SELECT b.name, coalesce(b.country_code, ''), b.province, b.city, b.district, b.timezone, b.address, b.currency, b.slug,
			b.lat, b.lng, b.opened_at, b.created_at, b.hire_off_until, (b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active')
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`+forUpdate, branchID).
		Scan(&s.Name, &s.Country, &s.Province, &s.City, &s.District, &s.TZ, &s.Address, &s.Currency, &s.Slug,
			&s.Lat, &s.Lng, &s.OpenedAt, &s.CreatedAt, &s.OffUntil, &s.Standing)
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
	// high_pay, new_store, struck, words: the platform looks first
	Flags   []string `json:"flags"`
	Held    bool     `json:"held"`
	MinWage *MinWage `json:"min_wage,omitempty"`
	// Median: what jobs of the kind in the city pay an hour, when there are enough
	Median float64 `json:"median_hour,omitempty"`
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
	out := &JobCheck{Checks: map[string]bool{}, Found: map[string][]string{}, Flags: []string{}}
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
	// the store: new, or dealt with in the last 30 days (§7.1)
	var orders int
	var struck bool
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM orders WHERE branch_id=$1 AND fulfillment_status IN ('delivered', 'picked_up', 'dined')),
			EXISTS (SELECT 1 FROM moderation_actions WHERE branch_id=$1 AND target_kind='job' AND kind IN ('remove', 'severe', 'hire_off')
				AND created_at > now() - interval '30 days' AND appeal <> 'overturned')`, st.ID).Scan(&orders, &struck); err != nil {
		return nil, nil, err
	}
	if st.OpenedAt == nil || time.Since(*st.OpenedAt) < time.Duration(rules.JobNewDays)*24*time.Hour || orders < rules.JobNewOrders {
		out.Flags = append(out.Flags, "new_store")
		out.Held = true
	}
	if struck {
		out.Flags = append(out.Flags, "struck")
		out.Held = true
	}
	// the pay: under the local minimum (a hint), far over what the city pays (held)
	mw, err := minWageFor(ctx, q, st.Country, st.Province, st.City)
	if err != nil {
		return nil, nil, err
	}
	if mw != nil && mw.Currency == st.Currency {
		out.MinWage = mw
		if perHour(in.PayMin, in.PayUnit) < perHour(mw.Amount, mw.Unit) {
			out.Flags = append(out.Flags, "low_pay")
		}
	}
	rows, err := q.Query(ctx, `SELECT j.pay_min, j.pay_max, j.pay_unit FROM hire_posts j JOIN branches b ON b.id = j.branch_id
		WHERE j.category=$1 AND j.status='published' AND j.currency=$2 AND j.id <> $3 AND coalesce(b.country_code, '')=$4 AND b.city=$5
			AND j.created_at > now() - interval '180 days'`, in.Category, st.Currency, selfID, st.Country, st.City)
	if err != nil {
		return nil, nil, err
	}
	var hours []float64
	for rows.Next() {
		var lo, hi int64
		var unit string
		if err := rows.Scan(&lo, &hi, &unit); err != nil {
			rows.Close()
			return nil, nil, err
		}
		hours = append(hours, (perHour(lo, unit)+perHour(hi, unit))/2)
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
		if perHour(in.PayMax, in.PayUnit) > m*rules.JobHighPayX {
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
	for _, k := range []string{"pay", "place", "fee", "discrim", "abroad", "contact", "words"} {
		if v, ok := c.Checks[k]; ok && !v {
			failed = append(failed, k)
		}
	}
	e.Details = map[string]any{"failed": failed, "found": c.Found}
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
	Categories []HireCategory `json:"categories"`
	Perks      []string       `json:"perks"`
	Langs      []string       `json:"langs"`
	Shifts     []JobShift     `json:"shifts"`
	Currency   string         `json:"currency"`
	Address    string         `json:"address"`
	Located    bool           `json:"located"`
	MinWage    *MinWage       `json:"min_wage,omitempty"`
	Brands     []PostFace     `json:"brands"`
	BrandIDs   []int64        `json:"brand_ids"`
	JobDays    int            `json:"job_days"`
	JobsOn     bool           `json:"jobs_on"`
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
	cats, err := a.HireCategories(ctx, false)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &JobForm{Write: a.postWriteModel(cr) != "", Categories: cats, Perks: append(slices.Clone(HirePerks), country.Perks...), Langs: HireLangs, Shifts: []JobShift{},
		Currency: st.Currency, Address: st.Address, Located: st.Lat != nil && st.Address != "", JobDays: rules.JobDays, JobsOn: country.JobsOn,
		Brands: []PostFace{}, BrandIDs: []int64{}}
	if st.off() {
		if st.OffUntil.Year() >= 9000 {
			out.Forever = true
		} else {
			out.Off = st.OffUntil
		}
	}
	if out.MinWage, err = minWageFor(ctx, a.DB, st.Country, st.Province, st.City); err != nil {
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
		var cat HireCategory
		if err := tx.QueryRow(ctx, `SELECT code, active FROM hire_categories WHERE code=$1`, in.Category).Scan(&cat.Code, &cat.Active); isNoRows(err) || err == nil && !cat.Active {
			return ErrValidation("pick the kind of job")
		} else if err != nil {
			return err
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
					expires_at, published_at)
				VALUES ($1,$2,nullif($3,0),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,
					now() + make_interval(days => $27), CASE WHEN $24 = 'published' THEN now() END) RETURNING id`,
				branchID, br.ID, userID, in.Category, in.Title, in.Kind, in.Headcount, in.PayMin, in.PayMax, in.PayUnit, st.Currency, in.PayNote,
				shiftsJSON, in.HoursNote, in.DaysWeek, in.HoursWeek, in.Perks, langsJSON, in.Experience, in.Permit, in.Body, in.Lang, photosJSON,
				status, status == "pending", chk.Flags, rules.JobDays).Scan(&jobID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE hire_posts SET brand_id=$3, category=$4, title=$5, kind=$6, headcount=$7, pay_min=$8, pay_max=$9, pay_unit=$10,
					pay_note=$11, shifts=$12, hours_note=$13, days_week=$14, hours_week=$15, perks=$16, langs=$17, experience=$18, permit=$19, body=$20,
					lang=$21, photos=$22, status=$23, held=$24, flags=$25, tr='{}', updated_at=now(),
					published_at = CASE WHEN $23 = 'published' THEN coalesce(published_at, now()) ELSE published_at END
				WHERE id=$1 AND branch_id=$2`, jobID, branchID, br.ID, in.Category, in.Title, in.Kind, in.Headcount, in.PayMin, in.PayMax, in.PayUnit,
				in.PayNote, shiftsJSON, in.HoursNote, in.DaysWeek, in.HoursWeek, in.Perks, langsJSON, in.Experience, in.Permit, in.Body, in.Lang,
				photosJSON, status, status == "pending", chk.Flags)
		}
		if err != nil {
			return err
		}
		out.ID, out.Status, out.Flags = jobID, status, chk.Flags
		if err := a.afterJobWrite(ctx, tx, rules, crules, jobID, branchID, status, chk, tc); err != nil {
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
// one in ten is looked at (§8.1, §8.3).
func (a *App) afterJobWrite(ctx context.Context, tx pgx.Tx, rules ChannelRules, crules CommunityRules, jobID, branchID int64, status string,
	chk *JobCheck, tc *TextCheck) error {
	words := flagWords(chk.Flags, tc)
	if status == "pending" {
		if _, err := openCase(ctx, tx, caseIn{Kind: "job", ID: jobID, BranchID: branchID, Source: "prereview", Priority: 2, Words: words}); err != nil {
			return err
		}
	} else {
		if slices.Contains(chk.Flags, "low_pay") || (tc != nil && (tc.Held || tc.Rude)) {
			if _, err := openCase(ctx, tx, caseIn{Kind: "job", ID: jobID, BranchID: branchID, Source: "words", Priority: 3, Words: words}); err != nil {
				return err
			}
		} else if rules.JobSamplePct > 0 && rand.IntN(100) < rules.JobSamplePct {
			if _, err := openCase(ctx, tx, caseIn{Kind: "job", ID: jobID, BranchID: branchID, Source: "sample", Priority: 3}); err != nil {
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
		err := tx.QueryRow(ctx, `SELECT status, phase, expires_at FROM hire_posts WHERE id=$1 AND branch_id=$2 FOR UPDATE`, jobID, branchID).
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
			var live int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM hire_posts WHERE branch_id=$1 AND status IN ('pending', 'published') AND phase='open'`, branchID).
				Scan(&live); err != nil {
				return err
			}
			if live >= rules.JobsLive {
				return errDailyLimit("jobs_live", rules.JobsLive)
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
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "hire.phase", map[string]any{"job_id": jobID, "phase": phase})
	})
}

// RenewJob gives a job another run of days (§7.2), from an ended one too.
func (a *App) RenewJob(ctx context.Context, branchID, userID, jobID int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := loadHireStore(ctx, tx, branchID, true)
		if err != nil {
			return err
		}
		if st.off() {
			return errHireOff(*st.OffUntil)
		}
		var status, phase string
		err = tx.QueryRow(ctx, `SELECT status, phase FROM hire_posts WHERE id=$1 AND branch_id=$2 FOR UPDATE`, jobID, branchID).Scan(&status, &phase)
		if isNoRows(err) || err == nil && (status == "removed" || status == "deleted") {
			return errJobNotFound
		}
		if err != nil {
			return err
		}
		if phase != "open" {
			var live int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM hire_posts WHERE branch_id=$1 AND status IN ('pending', 'published') AND phase='open'`, branchID).
				Scan(&live); err != nil {
				return err
			}
			if live >= rules.JobsLive {
				return errDailyLimit("jobs_live", rules.JobsLive)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_posts SET expires_at = now() + make_interval(days => $2), reminded_at=NULL, phase='open',
			closed_at=NULL, updated_at=now() WHERE id=$1`, jobID, rules.JobDays); err != nil {
			return err
		}
		if phase != "open" {
			if err := reopenApplications(ctx, tx, jobID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "hire.renew", map[string]any{"job_id": jobID})
	})
}

// DeleteJob takes a job down for good; its conversations stay readable until they close.
func (a *App) DeleteJob(ctx context.Context, branchID, userID, jobID int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE hire_posts SET status='deleted', gone_at=now(), phase = CASE WHEN phase='open' THEN 'closed' ELSE phase END,
			closed_at=coalesce(closed_at, now()) WHERE id=$1 AND branch_id=$2 AND status NOT IN ('removed', 'deleted')`, jobID, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errJobNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), decision='keep', note='职位已被门店删除'
			WHERE target_kind='job' AND target_id=$1 AND status='open' AND NOT ('report' = ANY(sources))`, jobID); err != nil {
			return err
		}
		if err := a.closeApplications(ctx, tx, rules, jobID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "hire.delete", map[string]any{"job_id": jobID})
	})
}

// ---- reading ----

// JobStore is the store of a job as an applicant sees it (§7.3): the
// certified store card.
type JobStore struct {
	Brand    PostFace `json:"brand"`
	Name     string   `json:"name"`
	Rating   float64  `json:"rating,omitempty"`
	Reviews  int      `json:"reviews"`
	Days     int      `json:"days"`   // on the platform
	Orders   int      `json:"orders"` // finished
	New      bool     `json:"new"`
	Address  string   `json:"address,omitempty"`
	District string   `json:"district,omitempty"`
	City     string   `json:"city,omitempty"`
	// the store's place is public: the map of the job shows it (§7.3)
	Lat *float64 `json:"lat,omitempty"`
	Lng *float64 `json:"lng,omitempty"`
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
	// for the store's own list and the applicant's
	Status string `json:"status,omitempty"`

	branchID, brandID int64
	lat, lng          *float64
	hour              float64
}

const jobCardCols = `j.id, j.branch_id, coalesce(j.brand_id, (SELECT id FROM brands WHERE branch_id = j.branch_id AND is_main)), j.category, j.title,
	j.kind, j.headcount, j.pay_min, j.pay_max, j.pay_unit, j.currency, j.pay_note, j.perks, j.langs, j.experience, j.permit,
	coalesce(j.published_at, j.created_at), j.phase, j.status, b.lat, b.lng, b.name, b.address, b.district, b.city`

func scanJobCard(r pgx.CollectableRow) (*JobCard, error) {
	c := &JobCard{}
	var langs []byte
	err := r.Scan(&c.ID, &c.branchID, &c.brandID, &c.Category, &c.Title, &c.Kind, &c.Headcount, &c.PayMin, &c.PayMax, &c.PayUnit, &c.Currency,
		&c.PayNote, &c.Perks, &langs, &c.Experience, &c.Permit, &c.At, &c.Phase, &c.Status, &c.lat, &c.lng, &c.Store.Name, &c.Store.Address,
		&c.Store.District, &c.Store.City)
	_ = json.Unmarshal(langs, &c.Langs)
	if c.Langs == nil {
		c.Langs = []JobLang{}
	}
	c.Store.Lat, c.Store.Lng = c.lat, c.lng
	c.hour = perHour(c.PayMax, c.PayUnit)
	return c, err
}

// dressJobs fills in the store cards: the brand, its rating, the store's days and orders.
func (a *App) dressJobs(ctx context.Context, list []*JobCard) error {
	if len(list) == 0 {
		return nil
	}
	var brandIDs, branchIDs []int64
	for _, c := range list {
		if !slices.Contains(brandIDs, c.brandID) {
			brandIDs = append(brandIDs, c.brandID)
		}
		if !slices.Contains(branchIDs, c.branchID) {
			branchIDs = append(branchIDs, c.branchID)
		}
	}
	faces, err := brandFaces(ctx, a.DB, brandIDs)
	if err != nil {
		return err
	}
	type rating struct {
		n int
		r float64
	}
	ratings := map[int64]rating{}
	rows, err := a.DB.Query(ctx, `SELECT brand_id, count(*), coalesce(round(avg(rating), 1), 0)::float8 FROM reviews WHERE brand_id = ANY($1) GROUP BY brand_id`, brandIDs)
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
	type store struct {
		since      time.Time
		preparing  bool
		orders     int
		newUntilOK bool
	}
	stores := map[int64]store{}
	rows, err = a.DB.Query(ctx, `SELECT b.id, coalesce(b.opened_at, b.created_at), b.opened_at IS NULL,
			(SELECT count(*) FROM orders o WHERE o.branch_id = b.id AND o.fulfillment_status IN ('delivered', 'picked_up', 'dined'))
		FROM branches b WHERE b.id = ANY($1)`, branchIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var s store
		if err := rows.Scan(&id, &s.since, &s.preparing, &s.orders); err != nil {
			rows.Close()
			return err
		}
		stores[id] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range list {
		c.Store.Brand = faces[c.brandID]
		if r := ratings[c.brandID]; r.n >= mallMinReviews {
			c.Store.Rating, c.Store.Reviews = r.r, r.n
		}
		s := stores[c.branchID]
		c.Store.Days = int(time.Since(s.since).Hours() / 24)
		c.Store.Orders = s.orders
		c.Store.New = s.preparing || c.Store.Days < 30
	}
	return nil
}

// jobLiveSQL is a job the channel shows: out, hiring, not ended, of a store
// standing and not stopped, in a country where jobs are on ($1: those off).
const jobLiveSQL = `j.status = 'published' AND j.phase = 'open' AND j.expires_at > now()
	AND b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active'
	AND (b.hire_off_until IS NULL OR b.hire_off_until <= now())
	AND NOT (coalesce(nullif(b.country_code, ''), 'PH') = ANY($1::text[]))`

const jobFromSQL = ` FROM hire_posts j JOIN branches b ON b.id = j.branch_id JOIN merchants m ON m.id = b.merchant_id `

// JobQuery is what the channel's page asks for (§7.3).
type JobQuery struct {
	Lat, Lng *float64
	Cat      string
	Q        string
	Sort     string // near (the default), new, pay
	Kind     string // full, part (part and by the hour)
	Perks    []string
	Lang     string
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
}

// JobPage is a page of the channel.
type JobPage struct {
	Jobs []*JobCard `json:"jobs"`
	More bool       `json:"more"`
	On   bool       `json:"on"`
	// Cats: the kinds of job the platform has on, for the row of kinds
	Cats []string `json:"cats"`
}

// candidateJobs loads the live jobs a place can see, nearest first when it is known.
func (a *App) candidateJobs(ctx context.Context, lat, lng *float64, km int, where string, args ...any) ([]*JobCard, error) {
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	if off == nil {
		off = []string{}
	}
	all := append([]any{off}, args...)
	box := ""
	if lat != nil && lng != nil {
		// a box around the place first, the distance after
		d := float64(km) / 111.0
		dl := d / math.Max(math.Cos(*lat*math.Pi/180), 0.1)
		box = fmt.Sprintf(` AND b.lat BETWEEN %f AND %f AND b.lng BETWEEN %f AND %f`, *lat-d, *lat+d, *lng-dl, *lng+dl)
	}
	rows, err := a.DB.Query(ctx, `SELECT `+jobCardCols+jobFromSQL+`WHERE `+jobLiveSQL+box+where+` ORDER BY j.id DESC LIMIT 1000`, all...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanJobCard)
	if err != nil {
		return nil, err
	}
	if lat == nil || lng == nil {
		return list, nil
	}
	out := list[:0]
	for _, c := range list {
		if c.lat == nil || c.lng == nil {
			continue
		}
		m := int(math.Round(metresBetween(LatLng{*lat, *lng}, LatLng{*c.lat, *c.lng})))
		if m > km*1000 {
			continue
		}
		c.DistanceM = &m
		out = append(out, c)
	}
	return out, nil
}

// Jobs lists the channel (§7.3): what is near, newest, or best paid; no
// guessing what someone likes.
func (a *App) Jobs(ctx context.Context, q JobQuery) (*JobPage, error) {
	if q.Offset < 0 || q.Offset > 2000 {
		return nil, ErrValidation("offset out of range")
	}
	km := q.DistKm
	if km <= 0 || km > hireCityKm {
		km = hireCityKm
	}
	where := ""
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args)+1)
	}
	if q.Cat != "" {
		where += ` AND j.category = ` + arg(q.Cat)
	}
	switch q.Kind {
	case "full":
		where += ` AND j.kind = 'full'`
	case "part":
		where += ` AND j.kind IN ('part', 'hourly')`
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
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		where += ` AND (j.title ILIKE ` + arg(like) + ` OR b.name ILIKE $` + fmt.Sprint(len(args)+1) +
			` OR EXISTS (SELECT 1 FROM brands x WHERE x.id = j.brand_id AND (x.name ILIKE $` + fmt.Sprint(len(args)+1) + ` OR x.name_en ILIKE $` + fmt.Sprint(len(args)+1) + `)))`
	}
	city, err := circleOf(ctx, a.DB, q.PlazaID)
	if err != nil {
		return nil, err
	}
	var list []*JobCard
	switch {
	case city == nil && q.Far:
		list = []*JobCard{}
	case city == nil:
		list, err = a.candidateJobs(ctx, q.Lat, q.Lng, km, where, args...)
	default:
		// in the city's country (§6.6); "附近" from the reader in its circle, else from its middle
		where += ` AND upper(coalesce(nullif(b.country_code, ''), 'PH')) = ` + arg(city.Country)
		var at *LatLng
		if q.Lat != nil && q.Lng != nil {
			at = &LatLng{*q.Lat, *q.Lng}
		}
		from := city.origin(at)
		switch {
		case q.Far:
			if list, err = a.candidateJobs(ctx, nil, nil, 0, where, args...); err == nil {
				list = slices.DeleteFunc(list, func(c *JobCard) bool {
					return c.lat == nil || c.lng == nil || city.holds(LatLng{*c.lat, *c.lng})
				})
			}
		case q.DistKm > 0:
			list, err = a.candidateJobs(ctx, &from[0], &from[1], km, where, args...)
		default:
			list, err = a.candidateJobs(ctx, &city.Center[0], &city.Center[1], city.RadiusKm, where, args...)
		}
		for _, c := range list {
			m := int(math.Round(metresBetween(*from, LatLng{*c.lat, *c.lng})))
			c.DistanceM = &m
		}
	}
	if err != nil {
		return nil, err
	}
	if q.Far {
		q.Sort = "near"
	}
	if q.MinPay > 0 && slices.Contains(hireUnits, q.MinUnit) {
		want := perHour(q.MinPay, q.MinUnit)
		keep := list[:0]
		for _, c := range list {
			if c.hour >= want {
				keep = append(keep, c)
			}
		}
		list = keep
	}
	sort.SliceStable(list, func(i, j int) bool {
		x, y := list[i], list[j]
		switch q.Sort {
		case "new":
			return x.At.After(y.At)
		case "pay":
			if x.hour != y.hour {
				return x.hour > y.hour
			}
			return x.At.After(y.At)
		}
		if x.DistanceM != nil && y.DistanceM != nil && *x.DistanceM != *y.DistanceM {
			return *x.DistanceM < *y.DistanceM
		}
		return x.At.After(y.At)
	})
	out := &JobPage{Jobs: []*JobCard{}, On: true, Cats: []string{}}
	cats, err := a.HireCategories(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, c := range cats {
		out.Cats = append(out.Cats, c.Code)
	}
	if q.Offset < len(list) {
		end := min(q.Offset+hirePageSize, len(list))
		out.Jobs = list[q.Offset:end]
		out.More = end < len(list)
	}
	return out, a.dressJobs(ctx, out.Jobs)
}

// JobsHome is the channel's card in the mall (§5.1): how many stores near
// are hiring, the kinds most asked for, the best pay.
type JobsHome struct {
	On     bool     `json:"on"`
	Stores int      `json:"stores"`
	Jobs   int      `json:"jobs"`
	Cats   []string `json:"cats"`
	Top    *JobCard `json:"top,omitempty"`
}

type jobsHomeCache struct {
	at  time.Time
	out *JobsHome
}

var (
	jobsHomeMu    sync.Mutex
	jobsHomeCells = map[string]jobsHomeCache{}
)

// jobsHomeFor is how long the card's numbers are kept (§5.1: ten minutes).
var jobsHomeFor = 10 * time.Minute

func (a *App) JobsHome(ctx context.Context, lat, lng *float64, country string) (*JobsHome, error) {
	c, err := a.channelCountry(ctx, country)
	if err != nil {
		return nil, err
	}
	if !c.JobsOn {
		return &JobsHome{Cats: []string{}}, nil
	}
	key := strings.ToUpper(country)
	if lat != nil && lng != nil {
		// cells of about a kilometre
		key += fmt.Sprintf(":%.2f:%.2f", *lat, *lng)
	}
	jobsHomeMu.Lock()
	cell, ok := jobsHomeCells[key]
	jobsHomeMu.Unlock()
	if ok && time.Since(cell.at) < jobsHomeFor {
		return cell.out, nil
	}
	list, err := a.candidateJobs(ctx, lat, lng, hireNearKm, "")
	if err != nil {
		return nil, err
	}
	out := &JobsHome{On: true, Cats: []string{}}
	stores := map[int64]bool{}
	cats := map[string]int{}
	for _, j := range list {
		stores[j.branchID] = true
		cats[j.Category]++
		if out.Top == nil || j.hour > out.Top.hour {
			out.Top = j
		}
	}
	out.Stores, out.Jobs = len(stores), len(list)
	for k := range cats {
		out.Cats = append(out.Cats, k)
	}
	sort.Slice(out.Cats, func(i, j int) bool {
		if cats[out.Cats[i]] != cats[out.Cats[j]] {
			return cats[out.Cats[i]] > cats[out.Cats[j]]
		}
		return out.Cats[i] < out.Cats[j]
	})
	if len(out.Cats) > 3 {
		out.Cats = out.Cats[:3]
	}
	if out.Top != nil {
		if err := a.dressJobs(ctx, []*JobCard{out.Top}); err != nil {
			return nil, err
		}
	}
	jobsHomeMu.Lock()
	if len(jobsHomeCells) > 5000 {
		jobsHomeCells = map[string]jobsHomeCache{}
	}
	jobsHomeCells[key] = jobsHomeCache{at: time.Now(), out: out}
	jobsHomeMu.Unlock()
	return out, nil
}

// forgetJobsHome drops the cached cards (tests, and a store's change).
func forgetJobsHome() {
	jobsHomeMu.Lock()
	jobsHomeCells = map[string]jobsHomeCache{}
	jobsHomeMu.Unlock()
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
	// HasCard: the reader has a job card already
	HasCard bool `json:"has_card"`
	// ApplyAge the reader says they have reached to apply (§7.4)
	ApplyAge int `json:"apply_age"`
}

// MyApplicationRef points at the reader's application of a job.
type MyApplicationRef struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Thread int64  `json:"thread_id"`
}

const jobDetailCols = `, j.shifts, j.hours_note, j.days_week, j.hours_week, j.body, j.lang, j.photos, j.expires_at`

// JobOf is a job for anyone. One that is not out is not found, except by
// whoever applied to it (they keep seeing what they applied to).
func (a *App) JobOf(ctx context.Context, id, customerID int64, lat, lng *float64) (*JobDetail, error) {
	return a.jobOf(ctx, id, customerID, lat, lng, true)
}

// jobOf is JobOf; count says a person read it (the server's own page for
// search engines does not count, docs/SEO_DESIGN.md §7.6).
func (a *App) jobOf(ctx context.Context, id, customerID int64, lat, lng *float64, count bool) (*JobDetail, error) {
	var d JobDetail
	var shifts, photos []byte
	var langs []byte
	var branchID, brandID int64
	var blat, blng *float64
	var country string
	err := a.DB.QueryRow(ctx, `SELECT j.id, j.branch_id, coalesce(j.brand_id, (SELECT id FROM brands WHERE branch_id = j.branch_id AND is_main)), j.category,
			j.title, j.kind, j.headcount, j.pay_min, j.pay_max, j.pay_unit, j.currency, j.pay_note, j.perks, j.langs, j.experience, j.permit,
			coalesce(j.published_at, j.created_at), j.phase, j.status, b.lat, b.lng, b.name, b.address, b.district, b.city`+jobDetailCols+`,
			coalesce(b.country_code, '')
		`+jobFromSQL+`WHERE j.id=$1 AND (j.status = 'published' OR EXISTS (SELECT 1 FROM hire_applications x WHERE x.post_id = j.id AND x.customer_id = $2))
			AND j.status <> 'deleted' AND b.deleted_at IS NULL`, id, customerID).
		Scan(&d.ID, &branchID, &brandID, &d.Category, &d.Title, &d.Kind, &d.Headcount, &d.PayMin, &d.PayMax, &d.PayUnit, &d.Currency, &d.PayNote,
			&d.Perks, &langs, &d.Experience, &d.Permit, &d.At, &d.Phase, &d.Status, &blat, &blng, &d.Store.Name, &d.Store.Address, &d.Store.District,
			&d.Store.City, &shifts, &d.HoursNote, &d.DaysWeek, &d.HoursWeek, &d.Body, &d.Lang, &photos, &d.Expires, &country)
	if isNoRows(err) {
		return nil, errJobNotFound
	}
	if err != nil {
		return nil, err
	}
	d.branchID, d.brandID, d.lat, d.lng = branchID, brandID, blat, blng
	d.Store.Lat, d.Store.Lng = blat, blng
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
	if d.Status != "published" {
		d.Phase = "closed"
	}
	if lat != nil && lng != nil && blat != nil {
		m := int(math.Round(metresBetween(LatLng{*lat, *lng}, LatLng{*blat, *blng})))
		d.DistanceM = &m
	}
	if err := a.dressJobs(ctx, []*JobCard{&d.JobCard}); err != nil {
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
		if err == nil {
			d.Applied = &ref
		} else if !isNoRows(err) {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM seeker_cards WHERE customer_id=$1)`, customerID).Scan(&d.HasCard); err != nil {
			return nil, err
		}
	}
	if count && d.Applied == nil && d.Phase == "open" {
		_, _ = a.DB.Exec(ctx, `UPDATE hire_posts SET views = views + 1 WHERE id=$1`, id)
	}
	return &d, nil
}

// StoreJobs are the jobs a store is hiring for, on its page and its own site (§5.4).
func (a *App) StoreJobs(ctx context.Context, slug string) ([]*JobCard, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	list, err := a.candidateJobs(ctx, nil, nil, 0, ` AND j.branch_id = $2`, b.ID)
	if err != nil {
		return nil, err
	}
	return list, a.dressJobs(ctx, list)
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
	var j StoreJob
	var shifts, photos, langs []byte
	var reminded *time.Time
	err := a.DB.QueryRow(ctx, `SELECT j.id, j.branch_id, coalesce(j.brand_id, 0), j.category, j.title, j.kind, j.headcount, j.pay_min, j.pay_max,
			j.pay_unit, j.currency, j.pay_note, j.perks, j.langs, j.experience, j.permit, coalesce(j.published_at, j.created_at), j.phase, j.status,
			b.lat, b.lng, b.name, b.address, b.district, b.city`+jobDetailCols+`,
			j.held, j.flags, j.views, j.applies, (SELECT count(*) FROM hire_applications x WHERE x.post_id = j.id AND x.status = 'new'),
			j.created_at, j.reminded_at
		`+jobFromSQL+`WHERE j.id=$1 AND j.branch_id=$2 AND j.status <> 'deleted'`, id, branchID).
		Scan(&j.ID, &j.branchID, &j.BrandID, &j.Category, &j.Title, &j.Kind, &j.Headcount, &j.PayMin, &j.PayMax, &j.PayUnit, &j.Currency, &j.PayNote,
			&j.Perks, &langs, &j.Experience, &j.Permit, &j.At, &j.Phase, &j.Status, &j.lat, &j.lng, &j.Store.Name, &j.Store.Address, &j.Store.District,
			&j.Store.City, &shifts, &j.HoursNote, &j.DaysWeek, &j.HoursWeek, &j.Body, &j.Lang, &photos, &j.Expires,
			&j.Held, &j.Flags, &j.Views, &j.Applies, &j.Waiting, &j.Created, &reminded)
	if isNoRows(err) {
		return nil, errJobNotFound
	}
	if err != nil {
		return nil, err
	}
	j.brandID = j.BrandID
	j.Store.Lat, j.Store.Lng = j.lat, j.lng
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
			FROM moderation_actions WHERE target_kind='job' AND target_id=$1 AND branch_id=$2 ORDER BY id DESC LIMIT 1`, id, branchID, a.appealDays(ctx)).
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
		WHERE x.branch_id=$1 AND x.status='new' AND x.created_at > coalesce(b.hire_seen_at, '-infinity')`, branchID).Scan(&n)
	return n, err
}

// SeenHire takes the dot off the menu.
func (a *App) SeenHire(ctx context.Context, branchID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE branches SET hire_seen_at=now() WHERE id=$1`, branchID)
	return err
}
