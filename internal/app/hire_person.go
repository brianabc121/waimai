package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 个人发布招聘 (docs/OPEN_HIRING_DESIGN.md §4.2, §6, §9): a person posts a
// job for their home or a one-off job from their customer account, under
// their own name for it, with the place of work picked on the map. What the
// public sees is the area and a point some hundred metres off; the door is
// given on the interview card to the one applicant it is for. Their first
// jobs, a job living in and a number not of the country are looked at
// first. "我的招聘" is the back office's "应聘管理" for them: the same
// conversation, the same cards, a hire that is only a card.

// Poster is who a job is of: a store (BranchID, with the member of staff
// UserID who acts) or a person (CustomerID).
type Poster struct {
	BranchID, UserID, CustomerID int64
}

func (p Poster) person() bool { return p.CustomerID != 0 }

func (p Poster) id() int64 {
	if p.person() {
		return p.CustomerID
	}
	return p.BranchID
}

// jobCol is the column of hire_posts and of moderation_actions naming the poster.
func (p Poster) jobCol() string {
	if p.person() {
		return "customer_id"
	}
	return "branch_id"
}

func (p Poster) actionCol() string { return p.jobCol() }

// appCol is the column of hire_applications naming the poster (customer_id
// there is the applicant).
func (p Poster) appCol() string {
	if p.person() {
		return "poster_id"
	}
	return "branch_id"
}

// party is the poster's side of a conversation.
func (p Poster) party() DealParty {
	if p.person() {
		return DealParty{CustomerID: p.CustomerID}
	}
	return DealParty{BranchID: p.BranchID, UserID: p.UserID}
}

// audit keeps what a store's member of staff did; a person's own jobs are
// their own business.
func (p Poster) audit(ctx context.Context, tx pgx.Tx, action string, detail any) error {
	if p.person() {
		return nil
	}
	return audit(ctx, tx, p.BranchID, 0, Actor{Type: "staff", ID: p.UserID}, action, detail)
}

// checkLive keeps the jobs hiring at once under the poster's limit.
func (p Poster) checkLive(ctx context.Context, tx pgx.Tx, rules ChannelRules) error {
	limit := rules.JobsLive
	if p.person() {
		limit = rules.PersonJobsLive
	}
	var live int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM hire_posts WHERE `+p.jobCol()+`=$1 AND status IN ('pending', 'published') AND phase='open'`, p.id()).
		Scan(&live); err != nil {
		return err
	}
	if live >= limit {
		return errDailyLimit("jobs_live", limit)
	}
	return nil
}

// mayPost says whether the poster may put a job up again: a store or a
// person the platform has not stopped.
func (p Poster) mayPost(ctx context.Context, tx pgx.Tx) error {
	if !p.person() {
		st, err := loadHireStore(ctx, tx, p.BranchID, true)
		if err != nil {
			return err
		}
		if st.off() {
			return errHireOff(*st.OffUntil)
		}
		return nil
	}
	pp, err := loadHirePerson(ctx, tx, p.CustomerID, true)
	if err != nil {
		return err
	}
	if pp.off() {
		return errPersonHireOff(*pp.OffUntil)
	}
	// paused after applicants blocked or reported them: renewing, opening
	// again or changing a job waits for the platform too (R31)
	if paused, err := personPaused(ctx, tx, p.CustomerID); err != nil {
		return err
	} else if paused {
		return errPersonPaused
	}
	return nil
}

// ---- the person ----

// hirePerson is a customer as posting jobs sees them.
type hirePerson struct {
	ID       int64
	Nickname string
	Phone    string
	Joined   time.Time
	OK       bool // 18 or more and the rules taken (§4.2)
	OffUntil *time.Time
	Muted    *time.Time
	CommOff  bool
	// Merchant: their number is a store's owner's or staff's (Q17)
	Merchant bool
}

func (p *hirePerson) off() bool { return p.OffUntil != nil && p.OffUntil.After(time.Now()) }

func loadHirePerson(ctx context.Context, q Querier, customerID int64, lock bool) (*hirePerson, error) {
	p := &hirePerson{ID: customerID}
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE OF c"
	}
	err := q.QueryRow(ctx, `SELECT c.nickname, c.phone, c.created_at, c.hire_ok_at IS NOT NULL, c.hire_off_until, cp.muted_until, coalesce(cp.off_at IS NOT NULL, false),
			EXISTS (SELECT 1 FROM users u JOIN user_branch_roles r ON r.user_id = u.id JOIN branches b ON b.id = r.branch_id
				WHERE u.phone = c.phone AND u.phone_verified_at IS NOT NULL AND u.active AND u.deleted_at IS NULL AND b.deleted_at IS NULL)
		FROM customers c LEFT JOIN community_profiles cp ON cp.customer_id = c.id WHERE c.id=$1 AND c.closed_at IS NULL`+forUpdate, customerID).
		Scan(&p.Nickname, &p.Phone, &p.Joined, &p.OK, &p.OffUntil, &p.Muted, &p.CommOff, &p.Merchant)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if p.Muted != nil && !p.Muted.After(time.Now()) {
		p.Muted = nil
	}
	return p, err
}

var (
	errPersonMerchant = Err(http.StatusConflict, "HIRE_MERCHANT", "you are a merchant: post the jobs of your store in its back office, under its name")
	errPersonNoPlace  = Err(http.StatusUnprocessableEntity, "HIRE_NO_PLACE", "the place of work is not in a city of the platform")
	errPersonOffHere  = Err(http.StatusForbidden, "HIRE_PERSON_OFF", "people cannot post jobs in this country yet")
	errPersonPaused   = Err(http.StatusForbidden, "HIRE_PAUSED", "applicants blocked or reported your jobs: the platform looks at them before you post again")
)

func errPersonHireOff(until time.Time) *Error {
	e := Err(http.StatusForbidden, "HIRE_OFF", "the platform stopped you posting jobs")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until.UTC().Format(time.RFC3339)}
	} else {
		e.Details = map[string]any{"forever": true}
	}
	return e
}

// personPaused: applicants blocked the person in a conversation or reported
// one of their jobs in the last 30 days, since the platform last looked at
// their jobs (§7.4), weighing 2 or more: no new job until it has. A block
// in a conversation of an application weighs 1; a report what the report
// weighs (half for an account that never had an order, less for one whose
// reports are mostly turned down), so that two new accounts cannot pause a
// person (docs/SECURITY_REVIEW_NEW_MODULES.md R32). One person counts once,
// at their heaviest. What came before a look was dealt with; it does not add
// to what comes after.
func personPaused(ctx context.Context, q Querier, customerID int64) (bool, error) {
	var paused bool
	err := q.QueryRow(ctx, `WITH since AS (
			SELECT greatest(now() - interval '30 days', coalesce(max(c.closed_at), '-infinity')) AS at FROM moderation_cases c
				WHERE c.customer_id = $1 AND c.target_kind = 'job' AND c.status = 'closed' AND c.closed_by IS NOT NULL),
		w AS (
			SELECT t.customer_id AS who, 1.0::float8 AS weight FROM deal_threads t, since
				WHERE t.seller_id = $1 AND t.kind = 'application' AND t.customer_blocked_at > since.at
			UNION ALL
			SELECT r.customer_id, r.weight::float8 FROM content_reports r JOIN hire_posts j ON j.id = r.target_id, since
				WHERE r.target_kind = 'job' AND j.customer_id = $1 AND r.created_at > since.at)
		SELECT coalesce(sum(m), 0) >= 2 FROM (SELECT max(weight) AS m FROM w GROUP BY who) x`, customerID).Scan(&paused)
	return paused, err
}

// personFace is what a job card says of a person: the days since they
// joined, the people they hired here.
type personFace struct{ days, hires int }

func hirePersonFaces(ctx context.Context, q Querier, ids []int64) (map[int64]personFace, error) {
	out := map[int64]personFace{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT c.id, c.created_at, (SELECT count(*) FROM hire_applications x WHERE x.poster_id = c.id AND x.status = 'hired')
		FROM customers c WHERE c.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var joined time.Time
		var f personFace
		if err := rows.Scan(&id, &joined, &f.hires); err != nil {
			return nil, err
		}
		f.days = int(time.Since(joined).Hours() / 24)
		out[id] = f
	}
	return out, rows.Err()
}

// ---- the form ----

// PersonHireForm is what posting a job needs (效果图 03, 04): what is
// missing first, the kinds of job a person may post, the money and the
// minimum wage of the place, the limits.
type PersonHireForm struct {
	// Need: what to do first: rules (18 or more, and the rules of posting)
	Need []string `json:"need"`
	// Name: what they go by, for the job's name
	Name string `json:"name"`
	// Merchant: their number is a store's: they post in its back office (Q17)
	Merchant bool `json:"merchant"`
	// On: people post jobs where the place is (the country has jobs and people posting on)
	On         bool           `json:"on"`
	Country    string         `json:"country"`
	City       string         `json:"city"`
	Currency   string         `json:"currency"`
	Categories []HireCategory `json:"categories"`
	Industries []HireIndustry `json:"industries"`
	Perks      []string       `json:"perks"`
	Langs      []string       `json:"langs"`
	MinWage    *MinWage       `json:"min_wage,omitempty"`
	// MinWageBlock: the country blocks a pay under the minimum wage
	MinWageBlock bool `json:"min_wage_block"`
	JobDays      int  `json:"job_days"`
	Live         int  `json:"live"`
	LiveMax      int  `json:"live_max"`
	Today        int  `json:"today"`
	TodayMax     int  `json:"today_max"`
	// Held: the next job is looked at first (their first ones); Foreign:
	// their number is not of the country, every job is (Q3)
	Held    bool `json:"held"`
	Foreign bool `json:"foreign"`
	// Off: the platform stopped them posting; Paused: applicants blocked
	// or reported them, the platform looks first (§7.4); Muted: the community
	// muted them (posting jobs weighs more than speaking, §4.2)
	Off     *time.Time `json:"off_until,omitempty"`
	Forever bool       `json:"off_forever,omitempty"`
	Paused  bool       `json:"paused,omitempty"`
	Muted   *time.Time `json:"muted_until,omitempty"`
	// Waiting: applications they have not opened
	Waiting int `json:"waiting"`
	// Posted: they posted a job before ("我的招聘" shows on "我的")
	Posted bool `json:"posted"`
}

// PersonHireFormOf answers the form for a customer whose place of work is
// at (or, before they pick it, where they are).
func (a *App) PersonHireFormOf(ctx context.Context, customerID int64, at *LatLng) (*PersonHireForm, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	p, err := loadHirePerson(ctx, a.DB, customerID, false)
	if err != nil {
		return nil, err
	}
	tree, err := a.HireTreeOf(ctx, false)
	if err != nil {
		return nil, err
	}
	out := &PersonHireForm{Need: []string{}, Name: p.Nickname, Merchant: p.Merchant, Categories: []HireCategory{}, Industries: []HireIndustry{},
		Langs: HireLangs, JobDays: rules.JobDays, LiveMax: rules.PersonJobsLive, TodayMax: rules.PersonJobsDay, Muted: p.Muted}
	if !p.OK {
		out.Need = append(out.Need, "rules")
	}
	has := map[string]bool{}
	for _, c := range tree.Cats {
		if slices.Contains(c.Who, "person") {
			out.Categories = append(out.Categories, c)
			has[c.Industry] = true
		}
	}
	for _, x := range tree.Industries {
		if has[x.Code] {
			out.Industries = append(out.Industries, x)
		}
	}
	if p.off() {
		if p.OffUntil.Year() >= 9000 {
			out.Forever = true
		} else {
			out.Off = p.OffUntil
		}
	}
	if out.Paused, err = personPaused(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	var posted int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending', 'published') AND phase = 'open'),
			count(*) FILTER (WHERE created_at > now() - interval '1 day'),
			count(*) FILTER (WHERE published_at IS NOT NULL AND status <> 'removed'), count(*)
		FROM hire_posts WHERE customer_id=$1 AND status <> 'deleted'`, customerID).Scan(&out.Live, &out.Today, &posted, new(int)); err != nil {
		return nil, err
	}
	out.Held = posted < rules.PersonJobsHeld
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hire_posts WHERE customer_id=$1),
			(SELECT count(*) FROM hire_applications x JOIN customers c ON c.id = x.poster_id
				WHERE x.poster_id=$1 AND x.status='new' AND x.created_at > coalesce(c.hire_seen_at, '-infinity'))`, customerID).
		Scan(&out.Posted, &out.Waiting); err != nil {
		return nil, err
	}
	if at != nil && validLatLng(*at) {
		if place, err := a.marketPlace(ctx, a.DB, *at); err == nil {
			out.Country, out.City = place.Country, place.Name
		} else if err != errMarketNoPlace {
			return nil, err
		}
	}
	if out.Country != "" {
		c, err := a.channelCountry(ctx, out.Country)
		if err != nil {
			return nil, err
		}
		out.On, out.Currency, out.MinWageBlock = c.JobsOn && c.HirePerson, CurrencyOf(c.Code), c.MinWageBlock
		out.Perks = append(slices.Clone(HirePerks), c.Perks...)
		out.Foreign = c.HireForeignPhoneHold && !phoneIn(p.Phone, c.Code)
		if out.MinWage, err = minWageFor(ctx, a.DB, out.Country, "", out.City, ""); err != nil {
			return nil, err
		}
	} else {
		out.Perks = slices.Clone(HirePerks)
	}
	return out, nil
}

// TakeHireRules is the customer saying they are 18 or more and take the
// rules of posting jobs (§4.2: no fee, no discrimination, the door later,
// only for themselves, no business jobs).
func (a *App) TakeHireRules(ctx context.Context, customerID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE customers SET hire_ok_at = coalesce(hire_ok_at, now()) WHERE id=$1 AND closed_at IS NULL`, customerID)
	return err
}

// ---- writing ----

// PersonJobIn is what a person writes (§6.2): the job, the name it is
// under, the place of work on the map with its door (kept, never shown) and
// the area shown, and whether the one hired lives in.
type PersonJobIn struct {
	JobIn
	PosterName string  `json:"poster_name"`
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	Addr       string  `json:"addr"`
	Area       string  `json:"area"`
	LiveIn     bool    `json:"live_in"`
}

// personPhotosMax pictures of a person's job (§6.2: "不用拍家里，可以不传").
const personPhotosMax = 3

// liveInIndustries are where a job can be living in (§6.2: 家政、育儿照护).
var liveInIndustries = []string{"domestic", "care"}

func (in *PersonJobIn) cleanPerson() error {
	in.PosterName = strings.TrimSpace(in.PosterName)
	in.Addr = strings.TrimSpace(in.Addr)
	in.Area = strings.TrimSpace(in.Area)
	switch {
	case in.PosterName == "" || utf8.RuneCountInString(in.PosterName) > 20:
		return Err(http.StatusUnprocessableEntity, "POSTER_NAME", "the name on the job is 1 to 20 characters")
	case utf8.RuneCountInString(in.Addr) > 120 || utf8.RuneCountInString(in.Area) > 60:
		return ErrValidation("the address is too long")
	case !validLatLng(LatLng{in.Lat, in.Lng}) || in.Lat == 0 && in.Lng == 0:
		return Err(http.StatusUnprocessableEntity, "NEED_PLACE", "pick the place of work on the map")
	case len(in.Photos) > personPhotosMax:
		return ErrValidation(fmt.Sprintf("a job shows at most %d pictures", personPhotosMax))
	}
	if found := contactIn(in.PosterName+"\n"+in.Area, false); found != "" {
		return errContact(found)
	}
	return nil
}

// personStore is the person posting as the checks of a job read a poster:
// the place of work is where the job is.
func (a *App) personStore(p *hirePerson, place *plazaInfo, in *PersonJobIn) *hireStore {
	lat, lng := in.Lat, in.Lng
	area := in.Area
	if area == "" {
		area = place.Name
	}
	return &hireStore{CustomerID: p.ID, Name: in.PosterName, Country: place.Country, City: place.Name, Address: area,
		Currency: CurrencyOf(place.Country), TZ: TimezoneOf(place.Country, lat, lng), Lat: &lat, Lng: &lng, CreatedAt: p.Joined, Standing: true,
		ForeignPhone: !phoneIn(p.Phone, place.Country), LiveIn: in.LiveIn}
}

// PreviewPersonJob runs the checks on what the person is writing.
func (a *App) PreviewPersonJob(ctx context.Context, customerID, jobID int64, in PersonJobIn) (*JobCheck, error) {
	p, err := loadHirePerson(ctx, a.DB, customerID, false)
	if err != nil {
		return nil, err
	}
	if !validLatLng(LatLng{in.Lat, in.Lng}) || in.Lat == 0 && in.Lng == 0 {
		return nil, Err(http.StatusUnprocessableEntity, "NEED_PLACE", "pick the place of work on the map")
	}
	place, err := a.marketPlace(ctx, a.DB, LatLng{in.Lat, in.Lng})
	if err == errMarketNoPlace {
		return nil, errPersonNoPlace
	}
	if err != nil {
		return nil, err
	}
	perks, err := a.hirePerksOf(ctx, place.Country)
	if err != nil {
		return nil, err
	}
	in.Title = strings.TrimSpace(in.Title)
	_ = in.JobIn.clean(perks)
	in.LiveIn = in.LiveIn && a.liveInAllowed(ctx, in.Category)
	c, _, err := a.checkJob(ctx, a.DB, a.personStore(p, place, &in), &in.JobIn, jobID)
	return c, err
}

// liveInAllowed: a job of this kind can be living in.
func (a *App) liveInAllowed(ctx context.Context, category string) bool {
	cat, _, err := hireCategoryOf(ctx, a.DB, category)
	return err == nil && cat != nil && slices.Contains(liveInIndustries, cat.Industry)
}

// CreatePersonJob posts a person's job, or holds it for the platform.
func (a *App) CreatePersonJob(ctx context.Context, customerID int64, in PersonJobIn, idemKey string) (*SavedJob, error) {
	return a.writePersonJob(ctx, customerID, 0, in, idemKey)
}

// EditPersonJob changes a person's job; the checks run again.
func (a *App) EditPersonJob(ctx context.Context, customerID, jobID int64, in PersonJobIn) (*SavedJob, error) {
	return a.writePersonJob(ctx, customerID, jobID, in, "")
}

func (a *App) writePersonJob(ctx context.Context, customerID, jobID int64, in PersonJobIn, idemKey string) (*SavedJob, error) {
	if err := in.cleanPerson(); err != nil {
		return nil, err
	}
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
		scope := fmt.Sprintf("phire:%d", customerID)
		if jobID == 0 {
			if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
				return err
			}
		}
		p, err := loadHirePerson(ctx, tx, customerID, true)
		if err != nil {
			return err
		}
		switch {
		case p.Merchant:
			return errPersonMerchant
		case !p.OK:
			e := errGate("rules")
			e.Details = map[string]any{"need": []string{"rules"}}
			return e
		case p.off():
			return errPersonHireOff(*p.OffUntil)
		case p.CommOff:
			return errCommunityOff
		case p.Muted != nil:
			return errMuted(*p.Muted)
		}
		place, err := a.marketPlace(ctx, tx, LatLng{in.Lat, in.Lng})
		if err == errMarketNoPlace {
			return errPersonNoPlace
		}
		if err != nil {
			return err
		}
		country, err := a.channelCountry(ctx, place.Country)
		if err != nil {
			return err
		}
		if !country.JobsOn {
			return errJobsOff
		}
		if !country.HirePerson {
			return errPersonOffHere
		}
		perks := append(slices.Clone(HirePerks), country.Perks...)
		if err := in.JobIn.clean(perks); err != nil {
			return err
		}
		cat, on, err := hireCategoryOf(ctx, tx, in.Category)
		if err != nil {
			return err
		}
		if cat == nil || !on {
			return ErrValidation("pick the kind of job")
		}
		if !slices.Contains(cat.Who, "person") {
			// a business's job: free to sign up as a merchant (Q1)
			return Err(http.StatusUnprocessableEntity, "CATEGORY_NOT_PERSON", "this kind of job is posted by a merchant: sign up as one, it is free")
		}
		in.LiveIn = in.LiveIn && slices.Contains(liveInIndustries, cat.Industry)
		var old struct {
			status            string
			lat, lng          float64
			pubLat, pubLng    float64
			published         *time.Time
			expires           time.Time
			placeArea, branch string
		}
		if jobID != 0 {
			err := tx.QueryRow(ctx, `SELECT status, place_lat, place_lng, pub_lat, pub_lng FROM hire_posts WHERE id=$1 AND customer_id=$2 FOR UPDATE`,
				jobID, customerID).Scan(&old.status, &old.lat, &old.lng, &old.pubLat, &old.pubLng)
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
			// a pause holds changes too (R31)
			if err := (Poster{CustomerID: customerID}).mayPost(ctx, tx); err != nil {
				return err
			}
		} else {
			paused, err := personPaused(ctx, tx, customerID)
			if err != nil {
				return err
			}
			if paused {
				return errPersonPaused
			}
			var live, today, same int
			if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending', 'published') AND phase = 'open'),
					count(*) FILTER (WHERE created_at > now() - interval '1 day'),
					count(*) FILTER (WHERE created_at > now() - interval '1 day' AND title=$2 AND body=$3)
				FROM hire_posts WHERE customer_id=$1`, customerID, in.Title, in.Body).Scan(&live, &today, &same); err != nil {
				return err
			}
			if same > 0 {
				return Err(http.StatusConflict, "JOB_REPEAT", "the same job was posted in the last 24 hours")
			}
			if live >= rules.PersonJobsLive {
				return errDailyLimit("jobs_live", rules.PersonJobsLive)
			}
			if today >= rules.PersonJobsDay {
				return errDailyLimit("jobs", rules.PersonJobsDay)
			}
		}
		st := a.personStore(p, place, &in)
		chk, tc, err := a.checkJob(ctx, tx, st, &in.JobIn, jobID)
		if err != nil {
			return err
		}
		if !chk.ok() {
			return errJobCheck(chk)
		}
		photos, err := personJobPhotos(ctx, tx, customerID, in.Photos)
		if err != nil {
			return err
		}
		photosJSON, _ := json.Marshal(photos)
		shiftsJSON, _ := json.Marshal(in.Shifts)
		langsJSON, _ := json.Marshal(in.Langs)
		gigJSON, _ := json.Marshal(in.GigDates)
		expires := time.Now().Add(time.Duration(rules.JobDays) * 24 * time.Hour)
		if end := in.gigEnds(st.TZ); !end.IsZero() && end.Before(expires) {
			expires = end
		}
		// the point shown moves only when the place does: drawing it again
		// at each change would let the real one be found from them (§10)
		pubLat, pubLng := old.pubLat, old.pubLng
		if jobID == 0 || metresBetween(LatLng{old.lat, old.lng}, LatLng{in.Lat, in.Lng}) > 1 {
			pubLat, pubLng = a.blurPoint(fmt.Sprintf("hire:%d", customerID), in.Lat, in.Lng)
		}
		status := "published"
		if chk.Held {
			status = "pending"
		}
		if jobID != 0 && old.status == "pending" {
			status = "pending"
		}
		if jobID == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO hire_posts (poster, customer_id, poster_name, country_code, city, place_lat, place_lng, place_addr, place_area,
					pub_lat, pub_lng, live_in, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency, pay_note, shifts, hours_note, days_week,
					hours_week, perks, langs, experience, permit, body, lang, photos, status, held, flags, expires_at, published_at, gig_dates, gig_hours)
				VALUES ('person', $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,
					$32,$33,$34,$35, CASE WHEN $32 = 'published' THEN now() END, $36, $37) RETURNING id`,
				customerID, in.PosterName, place.Country, place.Name, in.Lat, in.Lng, in.Addr, st.Address, pubLat, pubLng, in.LiveIn,
				in.Category, in.Title, in.Kind, in.Headcount, in.PayMin, in.PayMax, in.PayUnit, st.Currency, in.PayNote, shiftsJSON, in.HoursNote,
				in.DaysWeek, in.HoursWeek, in.Perks, langsJSON, in.Experience, in.Permit, in.Body, in.Lang, photosJSON,
				status, status == "pending", chk.Flags, expires, gigJSON, in.GigHours).Scan(&jobID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE hire_posts SET poster_name=$3, country_code=$4, city=$5, place_lat=$6, place_lng=$7, place_addr=$8, place_area=$9,
					pub_lat=$10, pub_lng=$11, live_in=$12, category=$13, title=$14, kind=$15, headcount=$16, pay_min=$17, pay_max=$18, pay_unit=$19,
					currency=$20, pay_note=$21, shifts=$22, hours_note=$23, days_week=$24, hours_week=$25, perks=$26, langs=$27, experience=$28, permit=$29,
					body=$30, lang=$31, photos=$32, status=$33, held=$34, flags=$35, tr='{}', updated_at=now(), gig_dates=$36, gig_hours=$37,
					expires_at = CASE WHEN $15 = 'gig' THEN $38 ELSE expires_at END,
					published_at = CASE WHEN $33 = 'published' THEN coalesce(published_at, now()) ELSE published_at END
				WHERE id=$1 AND customer_id=$2`, jobID, customerID, in.PosterName, place.Country, place.Name, in.Lat, in.Lng, in.Addr, st.Address,
				pubLat, pubLng, in.LiveIn, in.Category, in.Title, in.Kind, in.Headcount, in.PayMin, in.PayMax, in.PayUnit, st.Currency, in.PayNote,
				shiftsJSON, in.HoursNote, in.DaysWeek, in.HoursWeek, in.Perks, langsJSON, in.Experience, in.Permit, in.Body, in.Lang, photosJSON,
				status, status == "pending", chk.Flags, gigJSON, in.GigHours, expires)
		}
		if err != nil {
			return err
		}
		out.ID, out.Status, out.Flags = jobID, status, chk.Flags
		if err := a.afterJobWrite(ctx, tx, rules, crules, jobID, Poster{CustomerID: customerID}, status, chk, tc); err != nil {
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
	forgetJobsHome()
	return out, nil
}

// personJobPhotos checks the pictures are the person's own uploads.
func personJobPhotos(ctx context.Context, q Querier, customerID int64, in []PostMedia) ([]PostMedia, error) {
	ph := make([]PostPhoto, 0, len(in))
	for _, m := range in {
		if m.T != "" && m.T != "image" {
			return nil, ErrValidation("a job shows pictures only")
		}
		ph = append(ph, PostPhoto{URL: m.URL, W: m.W, H: m.H})
	}
	got, _, err := listingPhotos(ctx, q, customerID, ph)
	if err != nil {
		return nil, err
	}
	out := make([]PostMedia, len(got))
	for i, p := range got {
		out[i] = PostMedia{T: "image", URL: p.URL, W: p.W, H: p.H}
	}
	return out, nil
}

// ---- "我的招聘" ----

// MyHiringJob is one of a person's jobs as "我的招聘" lists it.
type MyHiringJob struct {
	*StoreJob
	// Place: the place of work as they gave it (theirs to see and change)
	Place *PersonPlace `json:"place,omitempty"`
}

// PersonPlace is a person's place of work, for themselves only.
type PersonPlace struct {
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	Addr       string  `json:"addr"`
	Area       string  `json:"area"`
	PosterName string  `json:"poster_name"`
	LiveIn     bool    `json:"live_in"`
}

// MyHiringJobs lists the person's jobs: hiring first, then the rest.
func (a *App) MyHiringJobs(ctx context.Context, customerID int64) ([]*MyHiringJob, error) {
	rows, err := a.DB.Query(ctx, `SELECT j.id FROM hire_posts j WHERE j.customer_id=$1 AND j.status <> 'deleted'
			AND (j.status <> 'removed' OR j.gone_at > now() - interval '90 days')
		ORDER BY (j.phase = 'open' AND j.status IN ('pending', 'published')) DESC, j.id DESC LIMIT 100`, customerID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := []*MyHiringJob{}
	for _, id := range ids {
		j, err := a.postedJob(ctx, Poster{CustomerID: customerID}, id)
		if err != nil {
			return nil, err
		}
		out = append(out, &MyHiringJob{StoreJob: j})
	}
	return out, nil
}

// MyHiringJobOf is one of the person's jobs with its place, to change it.
func (a *App) MyHiringJobOf(ctx context.Context, customerID, id int64) (*MyHiringJob, error) {
	j, err := a.postedJob(ctx, Poster{CustomerID: customerID}, id)
	if err != nil {
		return nil, err
	}
	pl := &PersonPlace{}
	if err := a.DB.QueryRow(ctx, `SELECT place_lat, place_lng, place_addr, place_area, poster_name, live_in FROM hire_posts WHERE id=$1 AND customer_id=$2`,
		id, customerID).Scan(&pl.Lat, &pl.Lng, &pl.Addr, &pl.Area, &pl.PosterName, &pl.LiveIn); err != nil {
		return nil, err
	}
	return &MyHiringJob{StoreJob: j, Place: pl}, nil
}

func (a *App) SetMyJobPhase(ctx context.Context, customerID, jobID int64, phase string) error {
	err := a.setJobPhase(ctx, Poster{CustomerID: customerID}, jobID, phase)
	forgetJobsHome()
	return err
}

func (a *App) RenewMyJob(ctx context.Context, customerID, jobID int64) error {
	err := a.renewJob(ctx, Poster{CustomerID: customerID}, jobID)
	forgetJobsHome()
	return err
}

func (a *App) DeleteMyJob(ctx context.Context, customerID, jobID int64) error {
	err := a.deleteJob(ctx, Poster{CustomerID: customerID}, jobID)
	forgetJobsHome()
	return err
}

// MyHiringActions are the platform's decisions about the person's jobs, with
// their appeals.
func (a *App) MyHiringActions(ctx context.Context, customerID int64) ([]ModAction, error) {
	list, err := a.modActions(ctx, `m.customer_id=$1 AND (m.target_kind = 'job' OR m.kind = 'hire_off_customer')`, customerID)
	for i := range list {
		list[i].By, list[i].AppealBy, list[i].Note, list[i].Who = "", "", "", ""
	}
	return list, err
}

// SeenMyHiring takes the dot off "我的招聘".
func (a *App) SeenMyHiring(ctx context.Context, customerID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE customers SET hire_seen_at=now() WHERE id=$1`, customerID)
	return err
}

// ---- the person's applications ----

// HiringConv is a conversation of a person's job with one applicant, as the
// person's inbox lists it (§9: "闲置招聘").
type HiringConv struct {
	ID       int64  `json:"id"` // the application
	Status   string `json:"status"`
	JobID    int64  `json:"job_id"`
	JobTitle string `json:"job_title"`
	// Name: the name on the applicant's card (gone when they took it back)
	Name       string    `json:"name"`
	ThreadID   int64     `json:"thread_id"`
	Unread     int       `json:"unread"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"` // me, them, system
	LastAt     time.Time `json:"last_at"`
	Open       bool      `json:"open"`
}

// MyHiringConvs are the conversations of the person's jobs, newest first;
// those closed more than 30 days ago are left out.
func (a *App) MyHiringConvs(ctx context.Context, customerID int64) ([]*HiringConv, error) {
	rows, err := a.DB.Query(ctx, `SELECT x.id, x.status, x.post_id, p.title, coalesce(x.card->>'name', ''), t.id, t.other_unread, t.last_text, t.last_sender,
			t.last_at, t.closes_at IS NULL OR t.closes_at > now(), t.last_sealed
		FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id JOIN deal_threads t ON t.application_id = x.id
		WHERE x.poster_id=$1 AND (t.closes_at IS NULL OR t.closes_at > now() - interval '30 days')
		ORDER BY t.last_at DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*HiringConv, error) {
		h := &HiringConv{}
		var sealed []byte
		err := r.Scan(&h.ID, &h.Status, &h.JobID, &h.JobTitle, &h.Name, &h.ThreadID, &h.Unread, &h.LastText, &h.LastSender, &h.LastAt, &h.Open, &sealed)
		h.LastText = a.lastWords(ctx, "deal_threads", h.ThreadID, h.LastText, sealed)
		h.LastSender = map[string]string{"customer": "them", "other": "me", "system": "system"}[h.LastSender]
		return h, err
	})
}

func (a *App) MyHiringApplications(ctx context.Context, customerID int64, status string, jobID int64) (*StoreApplicationList, error) {
	return a.posterApplications(ctx, Poster{CustomerID: customerID}, status, jobID)
}

func (a *App) MyHiringApplicationOf(ctx context.Context, customerID, id int64) (*StoreApplication, error) {
	return a.posterApplicationOf(ctx, Poster{CustomerID: customerID}, id)
}

func (a *App) MyHiringInterview(ctx context.Context, customerID, id int64, in InterviewIn) error {
	return a.setInterview(ctx, Poster{CustomerID: customerID}, id, in)
}

func (a *App) MyHiringReject(ctx context.Context, customerID, id int64, reason string) error {
	return a.rejectApplication(ctx, Poster{CustomerID: customerID}, id, reason)
}

func (a *App) MyHiringAskPhone(ctx context.Context, customerID, id int64) error {
	return a.askPhone(ctx, Poster{CustomerID: customerID}, id)
}

// MyHiringHire marks the applicant hired: a person's hire is a card, with
// what the law of the country asks of a job living in (§8).
func (a *App) MyHiringHire(ctx context.Context, customerID, id int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		status, t, err := a.posterApplicationTx(ctx, tx, Poster{CustomerID: customerID}, id)
		if err != nil {
			return err
		}
		if status == "hired" {
			return Err(http.StatusConflict, "HIRED", "hired already")
		}
		var country string
		var liveIn bool
		if err := tx.QueryRow(ctx, `SELECT p.country_code, p.live_in FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id WHERE x.id=$1`, id).
			Scan(&country, &liveIn); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status='hired', updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "other", Kind: "hired", Data: map[string]any{"person": true, "country": country, "live_in": liveIn}}); err != nil {
			return err
		}
		if err := closeDeal(ctx, tx, id, rules.DealCloseDays); err != nil {
			return err
		}
		return tellApplicant(ctx, tx, id, "hired", "恭喜，你被录用了", "Congratulations, you are hired")
	})
}

// MyHiringThread is the conversation of one of the person's applications.
func (a *App) MyHiringThread(ctx context.Context, customerID, id int64) (int64, error) {
	var t int64
	err := a.DB.QueryRow(ctx, `SELECT t.id FROM hire_applications x JOIN deal_threads t ON t.application_id = x.id WHERE x.id=$1 AND x.poster_id=$2`,
		id, customerID).Scan(&t)
	if isNoRows(err) {
		return 0, errApplicationNotFound
	}
	return t, err
}

// MyHiringMeetSpots are the places to meet near a person's job (§8: the
// five stores nearest the place of work, within 5 km), for the interview card.
func (a *App) MyHiringMeetSpots(ctx context.Context, customerID, id int64) ([]MeetSpot, error) {
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hire_applications WHERE id=$1 AND poster_id=$2)`, id, customerID).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, errApplicationNotFound
	}
	return a.personMeetSpots(ctx, a.DB, id)
}

// personMeetSpots are the places to meet near the place of work of an
// application's job.
func (a *App) personMeetSpots(ctx context.Context, q Querier, applicationID int64) ([]MeetSpot, error) {
	var at LatLng
	err := q.QueryRow(ctx, `SELECT p.place_lat, p.place_lng FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
		WHERE x.id=$1 AND p.poster = 'person'`, applicationID).Scan(&at[0], &at[1])
	if isNoRows(err) {
		return nil, errApplicationNotFound
	}
	if err != nil {
		return nil, err
	}
	spots, err := meetSpotsNear(ctx, q, at, personMeetKm, 5)
	if spots == nil && err == nil {
		spots = []MeetSpot{}
	}
	return spots, err
}

// personMeetKm: the places to meet of a person's job are this near its place.
const personMeetKm = 5.0

// ---- the platform: stopping a person posting jobs ----

// StopPersonHiring stops a person posting jobs for days (-1: for ever):
// what they are hiring for leaves the channel, ordering goes on (§7.3).
func (a *App) StopPersonHiring(ctx context.Context, actor AdminActor, customerID int64, in MuteIn) error {
	if in.Days == 0 || !slices.Contains(muteDays, in.Days) {
		return ErrValidation("stop for 1, 7 or 30 days, or for ever")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return ErrValidation("say which rule it breaks")
	}
	in.Note = strings.TrimSpace(in.Note)
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		var until time.Time
		if err := tx.QueryRow(ctx, `UPDATE customers SET hire_off_until = CASE WHEN $2 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
				ELSE greatest(coalesce(hire_off_until, now()), now() + make_interval(days => $2)) END
			WHERE id=$1 RETURNING hire_off_until`, customerID, in.Days).Scan(&until); err != nil {
			return err
		}
		var live int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hire_posts WHERE customer_id=$1 AND status IN ('pending', 'published') AND phase='open'`,
			customerID).Scan(&live); err != nil {
			return err
		}
		// what it is about: their jobs (target_kind job, as a store's 停用招聘)
		id, err := a.recordAction(ctx, tx, actionIn{Kind: "hire_off_customer", Target: &modTarget{Kind: "job", CustomerID: customerID},
			Rule: in.Rule, Until: &until, Days: in.Days, Removed: live, Note: in.Note, By: actor.ID})
		if err != nil {
			return err
		}
		if err := a.noticeAction(ctx, tx, cr, id); err != nil {
			return err
		}
		if err := strike(ctx, tx, customerID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "hire.off_customer", "customer", customerID, map[string]any{"days": in.Days, "rule": in.Rule})
	})
	forgetJobsHome()
	return err
}

// ResumePersonHiring lets a person post jobs again.
func (a *App) ResumePersonHiring(ctx context.Context, actor AdminActor, customerID int64) error {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customers SET hire_off_until=NULL WHERE id=$1 AND hire_off_until > now()`, customerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "NOT_STOPPED", "this customer is not stopped from posting jobs")
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE customer_id=$1 AND kind='hire_off_customer'
			AND lifted_at IS NULL AND (until IS NULL OR until > now())`, customerID); err != nil {
			return err
		}
		if err := tell(ctx, tx, customerID, Message{Kind: "jobs", Title: "你的招聘功能已恢复", TitleEn: "You can post jobs again",
			Link: "/me/hiring", Key: "jobs.hire_on"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "hire.on_customer", "customer", customerID, nil)
	})
	forgetJobsHome()
	return err
}

// HirePosterPerson is a person who posted jobs, as the platform's page
// "招聘发布者" lists them (§13.3): their jobs, what applicants did, and the
// signs to look at.
type HirePosterPerson struct {
	CustomerID int64 `json:"customer_id"`
	// Nickname: what they go by, or the name on their latest job
	Nickname string     `json:"nickname"`
	Phone    string     `json:"phone"`
	Country  string     `json:"country"`
	City     string     `json:"city"`
	Open     int        `json:"open"`
	Total    int        `json:"total"`
	Applies  int        `json:"applies"`
	Hired    int        `json:"hired"`
	Reports  int        `json:"reports"`
	Blocks   int        `json:"blocks"`
	Removed  int        `json:"removed"`
	OffUntil *time.Time `json:"off_until,omitempty"`
	Forever  bool       `json:"off_forever,omitempty"`
	Last     *time.Time `json:"last_post_at,omitempty"`
	// Flags: live_in (a job living in), foreign_phone (a number not of the
	// country of the job), paused (applicants blocked or reported them)
	Flags []string `json:"flags"`
}

// HirePersons lists the people who posted jobs, those to look at first.
func (a *App) HirePersons(ctx context.Context, q, filter string) ([]HirePosterPerson, error) {
	where := ""
	switch filter {
	case "", "all":
	case "open":
		where = ` AND s.open > 0`
	case "reported":
		where = ` AND (s.reports > 0 OR s.blocks > 0)`
	case "off":
		where = ` AND c.hire_off_until > now()`
	default:
		return nil, ErrValidation("unknown filter")
	}
	rows, err := a.DB.Query(ctx, `WITH s AS (
			SELECT j.customer_id,
				count(*) FILTER (WHERE j.status='published' AND j.phase='open' AND j.expires_at > now()) AS open,
				count(*) AS total, coalesce(sum(j.applies), 0) AS applies, max(j.created_at) AS last,
				count(*) FILTER (WHERE j.status='removed') AS removed, bool_or(j.live_in) AS live_in,
				(array_agg(j.country_code ORDER BY j.id DESC))[1] AS country, (array_agg(j.city ORDER BY j.id DESC))[1] AS city,
				(array_agg(j.poster_name ORDER BY j.id DESC))[1] AS poster_name,
				(SELECT count(*) FROM hire_applications x WHERE x.poster_id = j.customer_id AND x.status='hired') AS hired,
				(SELECT count(*) FROM content_reports r JOIN hire_posts p ON p.id = r.target_id
					WHERE r.target_kind='job' AND p.customer_id = j.customer_id AND r.created_at > now() - interval '30 days') AS reports,
				(SELECT count(DISTINCT t.customer_id) FROM deal_threads t WHERE t.seller_id = j.customer_id AND t.kind='application'
					AND t.customer_blocked_at > now() - interval '30 days') AS blocks
			FROM hire_posts j WHERE j.customer_id IS NOT NULL AND j.status <> 'deleted' GROUP BY j.customer_id)
		SELECT c.id, coalesce(nullif(c.nickname, ''), s.poster_name, ''), c.phone, s.country, s.city, s.open, s.total, s.applies, s.hired, s.reports, s.blocks, s.removed,
			c.hire_off_until, s.last, s.live_in
		FROM s JOIN customers c ON c.id = s.customer_id
		WHERE ($1 = '' OR c.nickname ILIKE '%' || $1 || '%' OR s.poster_name ILIKE '%' || $1 || '%' OR `+phoneHas("c.phone", "$2")+`)`+where+`
		ORDER BY (c.hire_off_until > now()) DESC NULLS LAST, s.reports + s.blocks DESC, s.open DESC, s.last DESC LIMIT 300`, strings.TrimSpace(q), phoneSearch(q))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HirePosterPerson, error) {
		var p HirePosterPerson
		var liveIn bool
		err := r.Scan(&p.CustomerID, &p.Nickname, &p.Phone, &p.Country, &p.City, &p.Open, &p.Total, &p.Applies, &p.Hired, &p.Reports, &p.Blocks, &p.Removed,
			&p.OffUntil, &p.Last, &liveIn)
		p.Flags = []string{}
		if liveIn {
			p.Flags = append(p.Flags, "live_in")
		}
		if p.Country != "" && !phoneIn(p.Phone, p.Country) {
			p.Flags = append(p.Flags, "foreign_phone")
		}
		if p.OffUntil != nil {
			if !p.OffUntil.After(time.Now()) {
				p.OffUntil = nil
			} else if p.OffUntil.Year() >= 9000 {
				p.OffUntil, p.Forever = nil, true
			}
		}
		return p, err
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		paused, err := personPaused(ctx, a.DB, list[i].CustomerID)
		if err != nil {
			return nil, err
		}
		if paused {
			list[i].Flags = append(list[i].Flags, "paused")
		}
	}
	return list, nil
}
