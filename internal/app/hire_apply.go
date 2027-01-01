package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The applicant's side and the store's handling of applications
// (docs/SECONDHAND_JOBS_DESIGN.md §7.4, §7.5): the job card, applying with
// a copy of it, the store opening it, talking, an interview at the store,
// a polite no, and a hire that becomes a member of staff.

var (
	seekerParts = []string{"morning", "noon", "evening"}
	// how long someone did a kind of job: 3 or 6 months, 1, 2, 3, 5 years and more
	seekerSpans   = []string{"m3", "m6", "y1", "y2", "y3", "y5"}
	rejectReasons = []string{"experience", "hours", "language", "distance", "filled", "other"}
)

// SeekerExp is one job someone did.
type SeekerExp struct {
	Cat  string `json:"cat"`
	Span string `json:"span"`
	// the store's name, if they want to say it
	Note string `json:"note,omitempty"`
}

// SeekerCard is a customer's job card (§7.4). No birthday, sex, photo,
// papers, visa or past pay is asked (Q20, Q22).
type SeekerCard struct {
	Name       string      `json:"name"`
	Wants      []string    `json:"wants"`
	Kinds      []string    `json:"kinds"`
	Days       []int       `json:"days"`
	Parts      []string    `json:"parts"`
	StartOn    string      `json:"start_on"`
	Area       string      `json:"area"`
	Lat        *float64    `json:"lat,omitempty"`
	Lng        *float64    `json:"lng,omitempty"`
	Langs      []JobLang   `json:"langs"`
	Experience []SeekerExp `json:"experience"`
	Intro      string      `json:"intro"`
	// AgeOK: they said they are old enough to apply and take the rules
	AgeOK     bool       `json:"age_ok"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

func (c *SeekerCard) clean(cats []string) error {
	c.Name = strings.TrimSpace(c.Name)
	c.Area = strings.TrimSpace(c.Area)
	c.Intro = strings.TrimSpace(c.Intro)
	switch {
	case c.Name == "" || utf8.RuneCountInString(c.Name) > 20:
		return ErrValidation("a name of 1 to 20 characters")
	case len(c.Wants) == 0:
		return errNeedWants
	case len(c.Wants) > 3:
		return ErrValidation("at most 3 kinds of job")
	case utf8.RuneCountInString(c.Area) > 60:
		return ErrValidation("the area is too long")
	case utf8.RuneCountInString(c.Intro) > 200:
		return ErrValidation("the introduction is at most 200 characters")
	case len(c.Experience) > 5:
		return ErrValidation("at most 5 jobs")
	}
	for _, w := range c.Wants {
		if !slices.Contains(cats, w) {
			return ErrValidation("unknown kind of job")
		}
	}
	for _, k := range c.Kinds {
		if !slices.Contains(hireKinds, k) {
			return ErrValidation("unknown kind of work")
		}
	}
	for _, d := range c.Days {
		if d < 1 || d > 7 {
			return ErrValidation("days are 1 (Monday) to 7")
		}
	}
	for _, p := range c.Parts {
		if !slices.Contains(seekerParts, p) {
			return ErrValidation("morning, noon or evening")
		}
	}
	if c.StartOn != "" {
		if _, err := time.Parse("2006-01-02", c.StartOn); err != nil {
			return ErrValidation("the date is YYYY-MM-DD")
		}
	}
	if (c.Lat == nil) != (c.Lng == nil) || c.Lat != nil && (*c.Lat < -90 || *c.Lat > 90 || *c.Lng < -180 || *c.Lng > 180) {
		return ErrValidation("bad place")
	}
	for _, l := range c.Langs {
		if !slices.Contains(HireLangs, l.Code) || !slices.Contains(hireLangLevels, l.Level) {
			return ErrValidation("unknown language")
		}
	}
	for i := range c.Experience {
		e := &c.Experience[i]
		e.Note = strings.TrimSpace(e.Note)
		if !slices.Contains(cats, e.Cat) || !slices.Contains(seekerSpans, e.Span) || utf8.RuneCountInString(e.Note) > 30 {
			return ErrValidation("a job done is its kind and about how long")
		}
	}
	if found := contactIn(c.Intro+"\n"+c.Name, false); found != "" {
		return errContact(found)
	}
	c.empties()
	return nil
}

func strsOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// cardCategories are the kinds of job a customer's card may name: those on
// offer, and those already on their card that the platform stopped
// offering since, so that the rest of the card can still be saved (review
// 2e50bcc L03).
func (a *App) cardCategories(ctx context.Context, customerID int64) ([]string, error) {
	cats, err := a.HireCategories(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(cats))
	for i, c := range cats {
		out[i] = c.Code
	}
	rows, err := a.DB.Query(ctx, `SELECT w FROM seeker_cards c, unnest(c.wants) w WHERE c.customer_id=$1
		UNION SELECT e->>'cat' FROM seeker_cards c, jsonb_array_elements(c.experience) e WHERE c.customer_id=$1`, customerID)
	if err != nil {
		return nil, err
	}
	had, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, c := range had {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

// errCardExists: the first card was saved from another page meanwhile;
// the three quick steps do not write over it (review 2e50bcc M11).
var errCardExists = Err(http.StatusConflict, "CARD_EXISTS", "you have a card already")

// SeekerCardOf is the customer's card; nil when they have none. The place
// is the customer's own: they see it, nobody else does.
func (a *App) SeekerCardOf(ctx context.Context, customerID int64) (*SeekerCard, error) {
	var c SeekerCard
	var langs, exp []byte
	var start *time.Time
	var ageOK *time.Time
	var updated time.Time
	err := a.DB.QueryRow(ctx, `SELECT name, wants, kinds, days, parts, start_on, area, lat, lng, langs, experience, intro, age_ok_at, updated_at
		FROM seeker_cards WHERE customer_id=$1`, customerID).
		Scan(&c.Name, &c.Wants, &c.Kinds, &c.Days, &c.Parts, &start, &c.Area, &c.Lat, &c.Lng, &langs, &exp, &c.Intro, &ageOK, &updated)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if start != nil {
		c.StartOn = start.Format("2006-01-02")
	}
	_ = json.Unmarshal(langs, &c.Langs)
	_ = json.Unmarshal(exp, &c.Experience)
	c.AgeOK, c.UpdatedAt = ageOK != nil, &updated
	c.empties()
	return &c, nil
}

// empties puts empty lists where there are none, for the pages.
func (c *SeekerCard) empties() {
	c.Wants, c.Kinds, c.Parts = strsOrEmpty(c.Wants), strsOrEmpty(c.Kinds), strsOrEmpty(c.Parts)
	if c.Days == nil {
		c.Days = []int{}
	}
	if c.Langs == nil {
		c.Langs = []JobLang{}
	}
	if c.Experience == nil {
		c.Experience = []SeekerExp{}
	}
}

// SaveSeekerCard writes the customer's card. create: it is their first,
// from the three quick steps, and is not written over one they have.
func (a *App) SaveSeekerCard(ctx context.Context, customerID int64, in SeekerCard, create bool) (*SeekerCard, error) {
	cats, err := a.cardCategories(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if err := in.clean(cats); err != nil {
		return nil, err
	}
	tc, err := a.checkText(ctx, in.Name+"\n"+in.Intro, false)
	if err != nil {
		return nil, err
	}
	if tc.Block {
		return nil, errBlocked(tc.BlockRule)
	}
	if err := saveSeekerCard(ctx, a.DB, customerID, &in, create); err != nil {
		return nil, err
	}
	return a.SeekerCardOf(ctx, customerID)
}

func saveSeekerCard(ctx context.Context, q Querier, customerID int64, in *SeekerCard, create bool) error {
	langs, _ := json.Marshal(in.Langs)
	exp, _ := json.Marshal(in.Experience)
	var start *string
	if in.StartOn != "" {
		start = &in.StartOn
	}
	conflict := `DO UPDATE SET name=$2, wants=$3, kinds=$4, days=$5, parts=$6, start_on=$7, area=$8, lat=$9, lng=$10, langs=$11,
			experience=$12, intro=$13, age_ok_at = coalesce(seeker_cards.age_ok_at, EXCLUDED.age_ok_at), updated_at=now()`
	if create {
		conflict = `DO NOTHING`
	}
	tag, err := q.Exec(ctx, `INSERT INTO seeker_cards (customer_id, name, wants, kinds, days, parts, start_on, area, lat, lng, langs, experience, intro, age_ok_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13, CASE WHEN $14 THEN now() END)
		ON CONFLICT (customer_id) `+conflict,
		customerID, in.Name, in.Wants, in.Kinds, in.Days, in.Parts, start, in.Area, in.Lat, in.Lng, langs, exp, in.Intro, in.AgeOK)
	if err == nil && tag.RowsAffected() == 0 {
		return errCardExists
	}
	return err
}

// cardCopy is what the store gets of a card: everything but the place.
func cardCopy(c *SeekerCard) []byte {
	cp := *c
	cp.Lat, cp.Lng, cp.UpdatedAt, cp.AgeOK = nil, nil, nil, false
	b, _ := json.Marshal(cp)
	return b
}

// ApplyIn is an application (§7.4).
type ApplyIn struct {
	// Card: the card as changed on the spot; it is saved too
	Card *SeekerCard `json:"card"`
	// AgeOK: they say they are old enough and take the channel's rules
	AgeOK bool `json:"age_ok"`
	// PermitOK: they have the right to work the job asks for (this application only)
	PermitOK   bool   `json:"permit_ok"`
	SharePhone bool   `json:"share_phone"`
	Note       string `json:"note"`
}

// Applied is what applying did.
type Applied struct {
	ID       int64 `json:"id"`
	ThreadID int64 `json:"thread_id"`
}

var errApplied = Err(http.StatusConflict, "APPLIED", "you applied to this job already")

// errNeedWants: a card says at least one kind of job it is for
// (docs/SEEKER_CARD_DESIGN.md Q4); a card saved before that rule is asked
// for one when it is sent.
var errNeedWants = Err(http.StatusUnprocessableEntity, "NEED_WANTS", "choose at least one kind of job on your card")

// Apply sends the customer's card to the store of a job.
func (a *App) Apply(ctx context.Context, customerID, jobID int64, in ApplyIn, idemKey string) (*Applied, error) {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if found := contactIn(in.Note, false); found != "" {
		return nil, errContact(found)
	}
	if in.Note != "" {
		tc, err := a.checkText(ctx, in.Note, false)
		if err != nil {
			return nil, err
		}
		if tc.Block {
			return nil, errBlocked(tc.BlockRule)
		}
	}
	cats, err := a.cardCategories(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if in.Card != nil {
		if err := in.Card.clean(cats); err != nil {
			return nil, err
		}
		tc, err := a.checkText(ctx, in.Card.Name+"\n"+in.Card.Intro, false)
		if err != nil {
			return nil, err
		}
		if tc.Block {
			return nil, errBlocked(tc.BlockRule)
		}
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &Applied{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("apply:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(map[string]any{"job": jobID, "in": in}), out); err != nil || replayed {
			return err
		}
		var branchID, posterID int64
		var status, phase, permit, title, country string
		var expires time.Time
		var off *time.Time
		var gone bool
		err := tx.QueryRow(ctx, `SELECT coalesce(j.branch_id, 0), coalesce(j.customer_id, 0), j.status, j.phase, j.permit, j.title, j.expires_at,
				CASE WHEN j.poster = 'person' THEN j.country_code ELSE coalesce(b.country_code, '') END,
				CASE WHEN j.poster = 'person' THEN pc.hire_off_until ELSE b.hire_off_until END,
				-- a store gone or a merchant stopped hires no more, as the lists say (review 5b80f72 B25-6)
				CASE WHEN j.poster = 'person' THEN pc.closed_at IS NOT NULL
					ELSE b.deleted_at IS NOT NULL OR m.deleted_at IS NOT NULL OR m.status IS DISTINCT FROM 'active' END
			FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id LEFT JOIN merchants m ON m.id = b.merchant_id
				LEFT JOIN customers pc ON pc.id = j.customer_id
			WHERE j.id=$1 FOR UPDATE OF j`, jobID).
			Scan(&branchID, &posterID, &status, &phase, &permit, &title, &expires, &country, &off, &gone)
		if isNoRows(err) {
			return errJobNotFound
		}
		if err != nil {
			return err
		}
		if status != "published" || phase != "open" || expires.Before(time.Now()) || off != nil && off.After(time.Now()) || gone {
			return Err(http.StatusConflict, "JOB_CLOSED", "the job is not hiring any more")
		}
		if posterID == customerID {
			return Err(http.StatusConflict, "OWN_JOB", "this is your own job")
		}
		c, err := a.channelCountry(ctx, country)
		if err != nil {
			return err
		}
		if !c.JobsOn {
			return errJobsOff
		}
		if permit == "have" && !in.PermitOK {
			return Err(http.StatusUnprocessableEntity, "PERMIT_OK_NEEDED", "the job needs the right to work here already: say you have it")
		}
		if in.Card != nil {
			in.Card.AgeOK = in.AgeOK
			if err := saveSeekerCard(ctx, tx, customerID, in.Card, false); err != nil {
				return err
			}
		} else if in.AgeOK {
			if _, err := tx.Exec(ctx, `UPDATE seeker_cards SET age_ok_at = coalesce(age_ok_at, now()) WHERE customer_id=$1`, customerID); err != nil {
				return err
			}
		}
		card, err := seekerCardTx(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if card == nil {
			return Err(http.StatusUnprocessableEntity, "NEED_CARD", "fill in your job card first")
		}
		if len(card.Wants) == 0 {
			return errNeedWants
		}
		if !card.AgeOK {
			e := Err(http.StatusUnprocessableEntity, "AGE_NEEDED", "say you are old enough to apply and take the rules")
			e.Details = map[string]any{"age": c.ApplyAge}
			return e
		}
		// how many a day (§9)
		var today int
		var joined time.Time
		var struck *time.Time
		var phone string
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM hire_applications WHERE customer_id=$1 AND created_at > now() - interval '1 day'),
				c.created_at, p.struck_at, c.phone
			FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID).Scan(&today, &joined, &struck, &phone); err != nil {
			return err
		}
		limit := rules.AppliesNormal
		switch {
		case struck != nil && time.Since(*struck) < 30*24*time.Hour:
			limit = rules.AppliesLimited
		case time.Since(joined) < 7*24*time.Hour:
			limit = rules.AppliesNew
		}
		if today >= limit {
			return errDailyLimit("applications", limit)
		}
		if !in.SharePhone {
			phone = ""
		}
		var was string
		var tookBack bool
		err = tx.QueryRow(ctx, `SELECT status, withdrawn_at IS NOT NULL FROM hire_applications WHERE post_id=$1 AND customer_id=$2 FOR UPDATE`,
			jobID, customerID).Scan(&was, &tookBack)
		switch {
		case isNoRows(err):
			err = tx.QueryRow(ctx, `INSERT INTO hire_applications (post_id, branch_id, poster_id, customer_id, card, phone, permit_ok, note)
				VALUES ($1,nullif($2, 0),nullif($3, 0),$4,$5,$6,$7,$8) RETURNING id`, jobID, branchID, posterID, customerID, cardCopy(card), phone,
				in.PermitOK && permit == "have", in.Note).Scan(&out.ID)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE hire_posts SET applies = applies + 1 WHERE id=$1`, jobID); err != nil {
				return err
			}
		case err != nil:
			return err
		// one taken back while the job was closed may be sent again now it is
		// open (it does not come back by itself: review 5b80f72 B25-7)
		case was != "withdrawn" && !(was == "closed" && tookBack):
			return errApplied
		default:
			// applying again after taking it back: a new copy, unless the
			// poster blocked the conversation (it would open it again and
			// carry the note in: review 5b80f72 B25-2)
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deal_threads t JOIN hire_applications h ON h.id = t.application_id
					WHERE h.post_id=$1 AND h.customer_id=$2 AND t.other_blocked_at IS NOT NULL)`, jobID, customerID).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errDealBlocked
			}
			if err := tx.QueryRow(ctx, `UPDATE hire_applications SET card=$3, phone=$4, permit_ok=$5, note=$6, status='new', reject_reason='', interview=NULL, interview_sealed=NULL,
					created_at=now(), seen_at=NULL, updated_at=now(), nagged_at=NULL, withdrawn_at=NULL WHERE post_id=$1 AND customer_id=$2 RETURNING id`,
				jobID, customerID, cardCopy(card), phone, in.PermitOK && permit == "have", in.Note).Scan(&out.ID); err != nil {
				return err
			}
		}
		threadID, err := openDealThread(ctx, tx, out.ID, customerID, Poster{BranchID: branchID, CustomerID: posterID}, rules.DealKeepDays)
		if err != nil {
			return err
		}
		out.ThreadID = threadID
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", Data: map[string]any{"event": "applied", "title": title}}); err != nil {
			return err
		}
		if posterID != 0 {
			// a person's job: the line on top of the conversation (§7.4)
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", ForSide: "customer",
				Data: map[string]any{"event": "person_job"}}); err != nil {
				return err
			}
		}
		if in.Note != "" {
			tags, _ := dealRisk(in.Note)
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "customer", Kind: "text", Body: in.Note, Risk: tags}); err != nil {
				return err
			}
		}
		if err := enqueue(ctx, tx, "hire_new", hireNewJob{ApplicationID: out.ID}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func seekerCardTx(ctx context.Context, q Querier, customerID int64) (*SeekerCard, error) {
	var c SeekerCard
	var langs, exp []byte
	var start, ageOK *time.Time
	err := q.QueryRow(ctx, `SELECT name, wants, kinds, days, parts, start_on, area, langs, experience, intro, age_ok_at FROM seeker_cards WHERE customer_id=$1`,
		customerID).Scan(&c.Name, &c.Wants, &c.Kinds, &c.Days, &c.Parts, &start, &c.Area, &langs, &exp, &c.Intro, &ageOK)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if start != nil {
		c.StartOn = start.Format("2006-01-02")
	}
	_ = json.Unmarshal(langs, &c.Langs)
	_ = json.Unmarshal(exp, &c.Experience)
	c.AgeOK = ageOK != nil
	c.empties()
	return &c, nil
}

// hireNewJob reminds the store's people who hire of a new application (§14).
type hireNewJob struct {
	ApplicationID int64 `json:"application_id"`
}

func (a *App) runHireNew(ctx context.Context, j hireNewJob) error {
	var branchID, posterID int64
	var title string
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(x.branch_id, 0), coalesce(x.poster_id, 0), p.title FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
		WHERE x.id=$1 AND x.status='new'`, j.ApplicationID).Scan(&branchID, &posterID, &title); isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	tag := fmt.Sprintf("hire-%d", j.ApplicationID)
	if posterID != 0 {
		// a person's job: their messages and their devices (§9)
		if err := tell(ctx, a.DB, posterID, Message{Kind: "jobs", Title: "有人投递了你的职位", TitleEn: "Someone applied to your job", Body: title, BodyEn: title,
			Link: fmt.Sprintf("/me/hiring/a/%d", j.ApplicationID), Key: "jobs.new_application", Args: map[string]string{"title": title}}); err != nil {
			return err
		}
		return a.pushConv(ctx, posterID, InboxHiring, j.ApplicationID, PushMessage{TitleKey: "sys.push.jobs.new_application", Body: title, Tag: tag,
			URL: fmt.Sprintf("/me/hiring/a/%d", j.ApplicationID)})
	}
	users, err := hireUsers(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	m := PushMessage{TitleKey: "sys.push.jobs.new_application", Body: title, Tag: tag,
		URL: fmt.Sprintf("/merchant/hiring?a=%d", j.ApplicationID)}
	for _, u := range users {
		_ = a.sendPush(ctx, pushJob{UserID: u, Message: m})
	}
	return nil
}

// tellApplicant leaves a message about an application in the customer's
// messages, and queues a reminder on their devices (§14).
func tellApplicant(ctx context.Context, tx pgx.Tx, applicationID int64, key, zh, en string) error {
	var customerID, threadID int64
	var store, title string
	var person bool
	if err := tx.QueryRow(ctx, `SELECT x.customer_id, coalesce(t.id, 0), coalesce(b.name, p.poster_name), p.title, x.poster_id IS NOT NULL
		FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
		LEFT JOIN branches b ON b.id = x.branch_id LEFT JOIN deal_threads t ON t.application_id = x.id WHERE x.id=$1`, applicationID).
		Scan(&customerID, &threadID, &store, &title, &person); err != nil {
		return err
	}
	if person && strings.Contains(zh, "店家") {
		// a person, not a store: "the poster" in the words (§8)
		key += "_p"
		zh = strings.Replace(zh, "店家", "发布人", 1)
		en = strings.Replace(en, "The store", "The poster", 1)
	}
	body := store + " · " + title
	if err := tell(ctx, tx, customerID, Message{Kind: "jobs", Title: zh, TitleEn: en, Body: body, BodyEn: body,
		Link: fmt.Sprintf("/me/jobs/%d", applicationID), Key: "jobs." + key, Args: map[string]string{"store": store, "title": title}}); err != nil {
		return err
	}
	if threadID == 0 {
		return nil
	}
	return enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: threadID, To: "customer", Key: key})
}

// ---- the applicant's own ----

// MyApplication is an application as its applicant sees it.
type MyApplication struct {
	ID        int64           `json:"id"`
	Status    string          `json:"status"`
	Job       *JobCard        `json:"job"`
	ThreadID  int64           `json:"thread_id"`
	Unread    int             `json:"unread"`
	LastText  string          `json:"last_text"`
	LastAt    time.Time       `json:"last_at"`
	Interview json.RawMessage `json:"interview,omitempty"`
	At        time.Time       `json:"at"`
	PhoneSent bool            `json:"phone_sent"`
	Note      string          `json:"note,omitempty"`
}

const myApplicationCols = `x.id, x.status, x.post_id, coalesce(t.id, 0), coalesce(t.customer_unread, 0), coalesce(t.last_text, ''),
	coalesce(t.last_at, x.created_at), x.interview, x.created_at, x.phone <> '', x.note, t.last_sealed, x.interview_sealed`

func (a *App) scanMyApplications(ctx context.Context, rows pgx.Rows) ([]*MyApplication, error) {
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*MyApplication, error) {
		m := &MyApplication{}
		var post int64
		var iv, sealed, private []byte
		err := r.Scan(&m.ID, &m.Status, &post, &m.ThreadID, &m.Unread, &m.LastText, &m.LastAt, &iv, &m.At, &m.PhoneSent, &m.Note, &sealed, &private)
		m.LastText = a.lastWords(ctx, "deal_threads", m.ThreadID, m.LastText, sealed)
		m.Job = &JobCard{ID: post}
		if iv != nil {
			m.Interview = a.withPrivate(ctx, privateWhat("hire_applications", "interview_sealed", m.ID), iv, private)
		}
		return m, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	ids := make([]int64, len(list))
	for i, m := range list {
		ids[i] = m.Job.ID
	}
	jrows, err := a.DB.Query(ctx, `SELECT `+jobCardCols+jobFromSQL+`WHERE j.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	jobs, err := pgx.CollectRows(jrows, scanJobCard)
	if err != nil {
		return nil, err
	}
	if err := a.dressJobs(ctx, jobs); err != nil {
		return nil, err
	}
	byID := map[int64]*JobCard{}
	for _, j := range jobs {
		if j.Status != "published" {
			j.Phase = "closed"
		}
		j.Status = ""
		byID[j.ID] = j
	}
	for _, m := range list {
		if j := byID[m.Job.ID]; j != nil {
			m.Job = j
		}
	}
	return list, nil
}

// MyJobApplications lists the customer's applications, the latest talk
// first; or only these.
func (a *App) MyJobApplications(ctx context.Context, customerID int64, only ...int64) ([]*MyApplication, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+myApplicationCols+` FROM hire_applications x LEFT JOIN deal_threads t ON t.application_id = x.id
		WHERE x.customer_id=$1`+onlyThese("x.id", 2)+` ORDER BY coalesce(t.last_at, x.created_at) DESC LIMIT 200`, customerID, only)
	if err != nil {
		return nil, err
	}
	return a.scanMyApplications(ctx, rows)
}

// MyApplicationView is one application with its conversation.
type MyApplicationView struct {
	*MyApplication
	Card *SeekerCard `json:"card"`
	Deal *DealView   `json:"deal"`
}

func (a *App) MyApplicationOf(ctx context.Context, customerID, id int64) (*MyApplicationView, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+myApplicationCols+` FROM hire_applications x LEFT JOIN deal_threads t ON t.application_id = x.id
		WHERE x.customer_id=$1 AND x.id=$2`, customerID, id)
	if err != nil {
		return nil, err
	}
	list, err := a.scanMyApplications(ctx, rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errApplicationNotFound
	}
	out := &MyApplicationView{MyApplication: list[0]}
	var card []byte
	if err := a.DB.QueryRow(ctx, `SELECT card FROM hire_applications WHERE id=$1`, id).Scan(&card); err != nil {
		return nil, err
	}
	if len(card) > 2 {
		out.Card = &SeekerCard{}
		_ = json.Unmarshal(card, out.Card)
	}
	if out.ThreadID != 0 {
		d, err := a.DealOf(ctx, DealParty{CustomerID: customerID}, out.ThreadID, 0)
		if err != nil {
			return nil, err
		}
		out.Deal = d
	}
	return out, nil
}

var errApplicationNotFound = Err(http.StatusNotFound, "APPLICATION_NOT_FOUND", "no such application")

// lockMine locks one of the customer's applications.
func lockApplication(ctx context.Context, tx pgx.Tx, id int64, where string, arg int64) (status string, threadID int64, err error) {
	err = tx.QueryRow(ctx, `SELECT x.status, coalesce((SELECT t.id FROM deal_threads t WHERE t.application_id = x.id), 0)
		FROM hire_applications x WHERE x.id=$1 AND x.`+where+`=$2 FOR UPDATE`, id, arg).Scan(&status, &threadID)
	if isNoRows(err) {
		err = errApplicationNotFound
	}
	return
}

// applicationThread is the conversation of an application under way to
// write in. One cleared after its time (an old one, before SweepDeals kept
// those under way) opens again, so that the application can still be dealt
// with (review 5b80f72 B25-12).
func (a *App) applicationThread(ctx context.Context, tx pgx.Tx, id, threadID int64) (*dealThread, error) {
	if threadID == 0 {
		rules, err := a.channelRules(ctx)
		if err != nil {
			return nil, err
		}
		var customerID, branchID, posterID int64
		if err := tx.QueryRow(ctx, `SELECT customer_id, coalesce(branch_id, 0), coalesce(poster_id, 0) FROM hire_applications WHERE id=$1`, id).
			Scan(&customerID, &branchID, &posterID); err != nil {
			return nil, err
		}
		if threadID, err = openDealThread(ctx, tx, id, customerID, Poster{BranchID: branchID, CustomerID: posterID}, rules.DealKeepDays); err != nil {
			return nil, err
		}
	}
	return loadDealThread(ctx, tx, threadID, true)
}

// WithdrawApplication takes an application back: the store sees "withdrawn", the copy
// of the card is gone (§7.4).
func (a *App) WithdrawApplication(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		status, threadID, err := lockApplication(ctx, tx, id, "customer_id", customerID)
		if err != nil {
			return err
		}
		if status == "withdrawn" {
			return nil
		}
		if status == "hired" {
			return Err(http.StatusConflict, "HIRED", "you were hired: talk to the store")
		}
		// a store's "no" (or a job that closed) stays: the copy of the card
		// goes, but the application is not "withdrawn", which could be sent
		// again as a new one (review 58fcf7d M7)
		// (withdrawn_at: one closed so does not come back with the job, review 5b80f72 B25-7)
		next := "withdrawn"
		if status == "rejected" || status == "closed" {
			next = status
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status=$2, card='{}', phone='', note='', interview=NULL, interview_sealed=NULL, updated_at=now(),
			withdrawn_at=now() WHERE id=$1`, id, next); err != nil {
			return err
		}
		if next != "withdrawn" {
			return nil
		}
		if threadID != 0 {
			t, err := loadDealThread(ctx, tx, threadID, true)
			if err != nil {
				return err
			}
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", Data: map[string]any{"event": "withdrawn"}}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE deal_threads SET closes_at=now() WHERE id=$1`, threadID); err != nil {
				return err
			}
		}
		return nil
	})
}

// InterviewReply is the applicant's answer to an interview card.
type InterviewReply struct {
	// Reply: ok, change, or meet (a person's job: "想先在见面点见", §8)
	Reply string `json:"reply"`
	Note  string `json:"note"`
}

func (a *App) ReplyInterview(ctx context.Context, customerID, id int64, in InterviewReply) error {
	in.Note = strings.TrimSpace(in.Note)
	if in.Reply != "ok" && in.Reply != "change" && in.Reply != "meet" {
		return ErrValidation("ok, change or meet")
	}
	if utf8.RuneCountInString(in.Note) > 200 {
		return ErrValidation("the note is at most 200 characters")
	}
	if found := contactIn(in.Note, false); found != "" {
		return errContact(found)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		status, threadID, err := lockApplication(ctx, tx, id, "customer_id", customerID)
		if err != nil {
			return err
		}
		if status != "interview" {
			return Err(http.StatusConflict, "NO_INTERVIEW", "there is no interview to answer")
		}
		if in.Reply == "meet" {
			var person bool
			if err := tx.QueryRow(ctx, `SELECT poster_id IS NOT NULL FROM hire_applications WHERE id=$1`, id).Scan(&person); err != nil {
				return err
			}
			if !person {
				return ErrValidation("a store's interview is at the store")
			}
		}
		// the answer's note is kept with the place and the rest, sealed
		// (the row is locked: lockApplication)
		var sealed []byte
		if err := tx.QueryRow(ctx, `SELECT interview_sealed FROM hire_applications WHERE id=$1`, id).Scan(&sealed); err != nil {
			return err
		}
		// one that cannot be read now is not written over: the place and the
		// one to ask for went with it (review 1184f67 B10-1)
		what, private := privateWhat("hire_applications", "interview_sealed", id), map[string]any{}
		if s, err := a.openString(ctx, what, sealed); err != nil && !errors.Is(err, ErrSealedGone) {
			return err
		} else if s != "" {
			_ = json.Unmarshal([]byte(s), &private)
		}
		private["reply_note"] = in.Note
		if sealed, err = a.sealPrivate(ctx, what, private); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET interview = interview || jsonb_build_object('reply', $2::text), interview_sealed=$3,
			updated_at=now() WHERE id=$1`, id, in.Reply, sealed); err != nil {
			return err
		}
		t, err := a.applicationThread(ctx, tx, id, threadID)
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "customer", Kind: "event", Body: in.Note,
			Data: map[string]any{"event": "interview_" + in.Reply}}); err != nil {
			return err
		}
		return a.dealAlert(ctx, tx, t, "customer")
	})
}

// SharePhone gives the store the customer's phone number, when it asked (§7.5).
func (a *App) SharePhone(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		status, threadID, err := lockApplication(ctx, tx, id, "customer_id", customerID)
		if err != nil {
			return err
		}
		if status == "withdrawn" || status == "closed" || status == "rejected" {
			return Err(http.StatusConflict, "APPLICATION_ENDED", "the application has ended")
		}
		var phone string
		if err := tx.QueryRow(ctx, `UPDATE hire_applications x SET phone = c.phone, updated_at=now() FROM customers c
			WHERE x.id=$1 AND c.id = x.customer_id RETURNING x.phone`, id).Scan(&phone); err != nil {
			return err
		}
		t, err := a.applicationThread(ctx, tx, id, threadID)
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "customer", Kind: "phone", Data: map[string]any{"phone": phone}}); err != nil {
			return err
		}
		return a.dealAlert(ctx, tx, t, "customer")
	})
}

// ---- the store's side ----

// StoreApplication is an application as the store sees it (§7.5): the copy
// of the card, never the applicant's other applications.
type StoreApplication struct {
	ID           int64           `json:"id"`
	JobID        int64           `json:"job_id"`
	JobTitle     string          `json:"job_title"`
	JobCategory  string          `json:"job_category"`
	Status       string          `json:"status"`
	RejectReason string          `json:"reject_reason,omitempty"`
	Card         *SeekerCard     `json:"card"`
	Phone        string          `json:"phone,omitempty"`
	PermitOK     bool            `json:"permit_ok"`
	Permit       string          `json:"permit"`
	Note         string          `json:"note,omitempty"`
	Interview    json.RawMessage `json:"interview,omitempty"`
	At           time.Time       `json:"at"`
	SeenAt       *time.Time      `json:"seen_at,omitempty"`
	ThreadID     int64           `json:"thread_id"`
	Unread       int             `json:"unread"`
	LastText     string          `json:"last_text"`
	LastAt       *time.Time      `json:"last_at,omitempty"`
	HiredUserID  int64           `json:"hired_user_id,omitempty"`
	Deal         *DealView       `json:"deal,omitempty"`
	// Presence: the applicant online, or when they were (docs/IM_UX_DESIGN.md §6.18); on the list
	Presence *Presence `json:"presence,omitempty"`
	// Marked: someone at the store marked it unread (docs/READ_RECEIPT_DESIGN.md §6.3)
	Marked *ReadMark `json:"marked,omitempty"`
}

const storeApplicationCols = `x.id, x.post_id, p.title, p.category, x.status, x.reject_reason, x.card, x.phone, x.permit_ok, p.permit, x.note, x.interview,
	x.created_at, x.seen_at, coalesce(t.id, 0), coalesce(t.other_unread, 0), coalesce(t.last_text, ''), t.last_at, coalesce(x.hired_user_id, 0),
	t.last_sealed, t.other_marked_at, (SELECT COALESCE(NULLIF(mu.display_name, ''), mu.username) FROM users mu WHERE mu.id = t.other_marked_by),
	x.interview_sealed`

// scanStoreApplication reads an application, the conversation's last
// words opened (chat_seal.go).
func (a *App) scanStoreApplication(r pgx.CollectableRow) (*StoreApplication, error) {
	s := &StoreApplication{}
	var card, iv, sealed, private []byte
	var mark markRow
	err := r.Scan(&s.ID, &s.JobID, &s.JobTitle, &s.JobCategory, &s.Status, &s.RejectReason, &card, &s.Phone, &s.PermitOK, &s.Permit, &s.Note, &iv,
		&s.At, &s.SeenAt, &s.ThreadID, &s.Unread, &s.LastText, &s.LastAt, &s.HiredUserID, &sealed, &mark.at, &mark.by, &private)
	s.Marked = mark.mark()
	s.LastText = a.lastWords(context.Background(), "deal_threads", s.ThreadID, s.LastText, sealed)
	if len(card) > 2 {
		s.Card = &SeekerCard{}
		_ = json.Unmarshal(card, s.Card)
		s.Card.empties()
	}
	if iv != nil {
		s.Interview = a.withPrivate(context.Background(), privateWhat("hire_applications", "interview_sealed", s.ID), iv, private)
	}
	return s, err
}

// StoreApplicationList is the store's list with the counts of its tabs.
type StoreApplicationList struct {
	Applications []*StoreApplication `json:"applications"`
	Counts       map[string]int      `json:"counts"`
}

// StoreApplications lists the store's applications of a status (or all), of one job or all.
func (a *App) StoreApplications(ctx context.Context, branchID int64, status string, jobID int64) (*StoreApplicationList, error) {
	return a.posterApplications(ctx, Poster{BranchID: branchID}, status, jobID)
}

// posterApplications lists a poster's applications (a store's, or a person's
// in "我的招聘").
func (a *App) posterApplications(ctx context.Context, p Poster, status string, jobID int64) (*StoreApplicationList, error) {
	statuses := map[string][]string{
		"": nil, "new": {"new"}, "talking": {"seen", "talking"}, "interview": {"interview"}, "hired": {"hired"},
		"rejected": {"rejected"}, "ended": {"withdrawn", "closed"},
	}
	want, ok := statuses[status]
	if !ok {
		return nil, ErrValidation("unknown status")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+storeApplicationCols+` FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
			LEFT JOIN deal_threads t ON t.application_id = x.id
		WHERE x.`+p.appCol()+`=$1 AND ($2::text[] IS NULL OR x.status = ANY($2)) AND ($3 = 0 OR x.post_id = $3)
		ORDER BY coalesce(t.last_at, x.created_at) DESC LIMIT 300`, p.id(), want, jobID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, a.scanStoreApplication)
	if err != nil {
		return nil, err
	}
	if err := a.applicantsPresence(ctx, p, list); err != nil {
		return nil, err
	}
	out := &StoreApplicationList{Applications: list, Counts: map[string]int{}}
	crows, err := a.DB.Query(ctx, `SELECT status, count(*) FROM hire_applications WHERE `+p.appCol()+`=$1 AND ($2 = 0 OR post_id = $2) GROUP BY status`,
		p.id(), jobID)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var st string
		var n int
		if err := crows.Scan(&st, &n); err != nil {
			return nil, err
		}
		for k, v := range statuses {
			if k != "" && slices.Contains(v, st) {
				out.Counts[k] += n
			}
		}
		out.Counts["all"] += n
	}
	return out, crows.Err()
}

// StoreApplicationOf opens one application; a new one is "seen" from now,
// and its applicant is told (§7.4).
func (a *App) StoreApplicationOf(ctx context.Context, branchID, userID, id int64) (*StoreApplication, error) {
	return a.posterApplicationOf(ctx, Poster{BranchID: branchID, UserID: userID}, id)
}

func (a *App) posterApplicationOf(ctx context.Context, p Poster, id int64) (*StoreApplication, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		status, threadID, err := lockApplication(ctx, tx, id, p.appCol(), p.id())
		if err != nil {
			return err
		}
		if status != "new" {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status='seen', seen_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if threadID != 0 {
			t, err := loadDealThread(ctx, tx, threadID, true)
			if err != nil {
				return err
			}
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", ForSide: "customer", Data: map[string]any{"event": "seen"}}); err != nil {
				return err
			}
		}
		return tellApplicant(ctx, tx, id, "seen", "店家查看了你的投递", "The store read your application")
	})
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+storeApplicationCols+` FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
		LEFT JOIN deal_threads t ON t.application_id = x.id WHERE x.id=$1 AND x.`+p.appCol()+`=$2`, id, p.id())
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, a.scanStoreApplication)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errApplicationNotFound
	}
	s := list[0]
	if s.ThreadID != 0 {
		d, err := a.DealOf(ctx, p.party(), s.ThreadID, 0)
		if err != nil {
			return nil, err
		}
		s.Deal = d
	}
	return s, nil
}

// posterApplicationTx locks an application of the poster that is still going.
func (a *App) posterApplicationTx(ctx context.Context, tx pgx.Tx, p Poster, id int64) (string, *dealThread, error) {
	status, threadID, err := lockApplication(ctx, tx, id, p.appCol(), p.id())
	if err != nil {
		return "", nil, err
	}
	if slices.Contains([]string{"withdrawn", "closed", "rejected"}, status) {
		return "", nil, Err(http.StatusConflict, "APPLICATION_ENDED", "the application has ended")
	}
	t, err := a.applicationThread(ctx, tx, id, threadID)
	if err != nil {
		return "", nil, err
	}
	return status, t, nil
}

// InterviewIn is an interview the poster sets (§7.4, §8): a store's is at
// the store, always; a person picks the place of work (its door goes to this
// applicant only), a place to meet near it, or another public place.
type InterviewIn struct {
	At    time.Time `json:"at"`
	Who   string    `json:"who"`
	Bring string    `json:"bring"`
	// Place: work, meet, public (a person's; a store's is its own address)
	Place string `json:"place"`
	// Spot: the place to meet (a store's id), for "meet"
	Spot int64 `json:"spot"`
	// PlaceName: the public place, for "public"
	PlaceName string `json:"place_name"`
}

func (a *App) SetInterview(ctx context.Context, branchID, userID, id int64, in InterviewIn) error {
	return a.setInterview(ctx, Poster{BranchID: branchID, UserID: userID}, id, in)
}

func (a *App) setInterview(ctx context.Context, p Poster, id int64, in InterviewIn) error {
	in.Who, in.Bring, in.PlaceName = strings.TrimSpace(in.Who), strings.TrimSpace(in.Bring), strings.TrimSpace(in.PlaceName)
	if in.At.Before(time.Now().Add(10*time.Minute)) || in.At.After(time.Now().Add(60*24*time.Hour)) {
		return ErrValidation("the interview is within the next 60 days")
	}
	if utf8.RuneCountInString(in.Who) > 30 || utf8.RuneCountInString(in.Bring) > 100 || utf8.RuneCountInString(in.PlaceName) > 60 {
		return ErrValidation("too long")
	}
	if !p.person() || in.Place == "" {
		in.Place = "work"
	}
	switch in.Place {
	case "work", "meet":
	case "public":
		if in.PlaceName == "" {
			return Err(http.StatusUnprocessableEntity, "NEED_PLACE_NAME", "say which public place")
		}
	default:
		return ErrValidation("work, meet or public")
	}
	chk := checkJobText(in.Who + "\n" + in.Bring + "\n" + in.PlaceName)
	if chk.blocked() {
		return errJobCheck(&JobCheck{Checks: map[string]bool{"fee": len(chk.Fee) == 0, "abroad": len(chk.Abroad) == 0, "contact": chk.Contact == "",
			"discrim": len(chk.Discrim) == 0}, Found: map[string][]string{"fee": chk.Fee, "abroad": chk.Abroad, "discrim": chk.Discrim}})
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		status, t, err := a.posterApplicationTx(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if status == "hired" {
			return Err(http.StatusConflict, "HIRED", "hired already")
		}
		// when, the answer and the kind of place are read by the reminders;
		// who, what to bring and where are kept sealed
		iv := map[string]any{"at": in.At.UTC().Format(time.RFC3339), "reply": "", "place": in.Place}
		private := map[string]any{"who": in.Who, "bring": in.Bring}
		var address, name string
		var lat, lng *float64
		switch {
		case !p.person():
			if err := tx.QueryRow(ctx, `SELECT address, lat, lng FROM branches WHERE id=$1`, p.BranchID).Scan(&address, &lat, &lng); err != nil {
				return err
			}
		case in.Place == "work":
			// the door of the place of work, to this applicant only (§10)
			var area, door string
			if err := tx.QueryRow(ctx, `SELECT p.place_area, p.place_addr, p.place_lat, p.place_lng FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
				WHERE x.id=$1`, id).Scan(&area, &door, &lat, &lng); err != nil {
				return err
			}
			address = strings.TrimSpace(strings.Trim(area+" · "+door, " ·"))
		case in.Place == "meet":
			spots, err := a.personMeetSpots(ctx, tx, id)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(spots, func(m MeetSpot) bool { return m.ID == in.Spot })
			if i < 0 {
				return Err(http.StatusUnprocessableEntity, "NO_SPOT", "pick one of the places to meet near the job")
			}
			m := spots[i]
			name, address = m.Name, m.Address
			lat, lng = &m.Lat, &m.Lng
			private["spot"] = m.ID
		default:
			name = in.PlaceName
		}
		private["address"], private["name"], private["lat"], private["lng"] = address, name, lat, lng
		ivJSON, _ := json.Marshal(iv)
		sealed, err := a.sealPrivate(ctx, privateWhat("hire_applications", "interview_sealed", id), private)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status='interview', interview=$2, interview_sealed=$3, updated_at=now() WHERE id=$1`,
			id, ivJSON, sealed); err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "other", By: p.UserID, Kind: "interview", Data: iv, Private: private}); err != nil {
			return err
		}
		if err := p.audit(ctx, tx, "hire.interview", map[string]any{"application_id": id, "at": in.At}); err != nil {
			return err
		}
		return tellApplicant(ctx, tx, id, "interview", "店家约你面试", "The store asks you to an interview")
	})
}

// RejectApplication says no in the platform's polite words; the reason is the store's own (§7.5).
func (a *App) RejectApplication(ctx context.Context, branchID, userID, id int64, reason string) error {
	return a.rejectApplication(ctx, Poster{BranchID: branchID, UserID: userID}, id, reason)
}

func (a *App) rejectApplication(ctx context.Context, p Poster, id int64, reason string) error {
	if reason == "" {
		reason = "other"
	}
	if !slices.Contains(rejectReasons, reason) {
		return ErrValidation("unknown reason")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		status, t, err := a.posterApplicationTx(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if status == "hired" {
			return Err(http.StatusConflict, "HIRED", "hired already")
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status='rejected', reject_reason=$2, updated_at=now() WHERE id=$1`, id, reason); err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "other", By: p.UserID, Kind: "rejected"}); err != nil {
			return err
		}
		if err := closeDeal(ctx, tx, id, rules.DealCloseDays); err != nil {
			return err
		}
		if err := p.audit(ctx, tx, "hire.reject", map[string]any{"application_id": id, "reason": reason}); err != nil {
			return err
		}
		return tellApplicant(ctx, tx, id, "rejected", "店家回复了你的投递", "The store answered your application")
	})
}

// AskPhone asks the applicant for their phone number, with a card they
// answer with one press (§7.5).
func (a *App) AskPhone(ctx context.Context, branchID, userID, id int64) error {
	return a.askPhone(ctx, Poster{BranchID: branchID, UserID: userID}, id)
}

func (a *App) askPhone(ctx context.Context, p Poster, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, t, err := a.posterApplicationTx(ctx, tx, p, id)
		if err != nil {
			return err
		}
		var phone string
		if err := tx.QueryRow(ctx, `SELECT phone FROM hire_applications WHERE id=$1`, id).Scan(&phone); err != nil {
			return err
		}
		if phone != "" {
			return Err(http.StatusConflict, "PHONE_GIVEN", "the applicant gave their number already")
		}
		var asked int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM deal_messages WHERE thread_id=$1 AND kind='phone_ask' AND sent_at > now() - interval '1 day'`, t.ID).
			Scan(&asked); err != nil {
			return err
		}
		if asked > 0 {
			return Err(http.StatusConflict, "PHONE_ASKED", "asked today already")
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "other", By: p.UserID, Kind: "phone_ask"}); err != nil {
			return err
		}
		return a.dealAlert(ctx, tx, t, "other")
	})
}

// HireDraft is the "add as staff" form filled in from the application (§7.5).
type HireDraft struct {
	DisplayName string      `json:"display_name"`
	Phone       string      `json:"phone"`
	Role        string      `json:"role"`
	PostKind    string      `json:"post_kind"`
	Posts       []PostInput `json:"posts"`
	Category    string      `json:"category"`
}

func (a *App) HireDraftOf(ctx context.Context, branchID, id int64) (*HireDraft, error) {
	var card []byte
	d := &HireDraft{Posts: []PostInput{}}
	err := a.DB.QueryRow(ctx, `SELECT x.card, x.phone, p.category, c.role, c.post_kind FROM hire_applications x JOIN hire_posts p ON p.id = x.post_id
		JOIN hire_categories c ON c.code = p.category WHERE x.id=$1 AND x.branch_id=$2`, id, branchID).Scan(&card, &d.Phone, &d.Category, &d.Role, &d.PostKind)
	if isNoRows(err) {
		return nil, errApplicationNotFound
	}
	if err != nil {
		return nil, err
	}
	var c SeekerCard
	_ = json.Unmarshal(card, &c)
	d.DisplayName = c.Name
	switch d.PostKind {
	case "packing", "rider":
		d.Posts = append(d.Posts, PostInput{Kind: d.PostKind})
	case "station":
		// the first station of the kitchen; the store picks another if it wants
		var sid int64
		if err := a.DB.QueryRow(ctx, `SELECT id FROM kitchen_stations WHERE branch_id=$1 AND active ORDER BY sort, id LIMIT 1`, branchID).Scan(&sid); err == nil {
			d.Posts = append(d.Posts, PostInput{Kind: "station", StationID: &sid})
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	return d, nil
}

// HireIn is the hire: with a new member of staff, or only marked.
type HireIn struct {
	AddStaff bool    `json:"add_staff"`
	Staff    NewUser `json:"staff"`
}

// Hired is what a hire did.
type Hired struct {
	UserID int64 `json:"user_id,omitempty"`
}

// Hire takes the applicant on (§7.5): the member of staff is created as on
// the staff page, and remembers the application it came from. The applicant
// is told; the account and its password are given in person.
func (a *App) Hire(ctx context.Context, branchID int64, by *User, id int64, in HireIn) (*Hired, error) {
	// a key marks an applicant hired; the account is a person's to make,
	// here as on the staff page (docs/OPEN_API_DESIGN.md §6.3)
	if in.AddStaff && by.RoleIn(branchID) == RoleAPI {
		return nil, ErrKeyNoStaff
	}
	if in.AddStaff && senior(in.Staff.Role) && by.RoleIn(branchID) != "owner" {
		return nil, errOwnerOnly
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &Hired{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		status, t, err := a.posterApplicationTx(ctx, tx, Poster{BranchID: branchID}, id)
		if err != nil {
			return err
		}
		if status == "hired" {
			return Err(http.StatusConflict, "HIRED", "hired already")
		}
		if in.AddStaff {
			if err := checkNewStoreStaff(ctx, tx, branchID); err != nil {
				return err
			}
			uid, err := createUser(ctx, tx, in.Staff, branchID)
			if err != nil {
				return err
			}
			if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: by.ID}, "staff.create",
				map[string]any{"user_id": uid, "username": strings.ToLower(strings.TrimSpace(in.Staff.Username)), "role": in.Staff.Role, "hired_from": id}); err != nil {
				return err
			}
			if err := staffChanged(ctx, tx, branchID, uid); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET hired_from=$2 WHERE id=$1`, uid, id); err != nil {
				return err
			}
			out.UserID = uid
		}
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status='hired', hired_user_id=nullif($2, 0), updated_at=now() WHERE id=$1`, id, out.UserID); err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "other", By: by.ID, Kind: "hired"}); err != nil {
			return err
		}
		if err := closeDeal(ctx, tx, id, rules.DealCloseDays); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: by.ID}, "hire.hire", map[string]any{"application_id": id, "user_id": out.UserID}); err != nil {
			return err
		}
		return tellApplicant(ctx, tx, id, "hired", "恭喜，你被录用了", "Congratulations, you are hired")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- a job closing and opening again ----

// closeApplications ends the applications still going when a job is full,
// closed, ended or taken down: their conversations close some days later.
func (a *App) closeApplications(ctx context.Context, tx pgx.Tx, rules ChannelRules, jobID int64) error {
	rows, err := tx.Query(ctx, `UPDATE hire_applications SET status='closed', updated_at=now()
		WHERE post_id=$1 AND status IN ('new', 'seen', 'talking', 'interview') RETURNING id`, jobID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := closeDeal(ctx, tx, id, rules.DealCloseDays); err != nil {
			return err
		}
		var threadID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM deal_threads WHERE application_id=$1`, id).Scan(&threadID); err == nil {
			t, err := loadDealThread(ctx, tx, threadID, true)
			if err != nil {
				return err
			}
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", Data: map[string]any{"event": "closed"}}); err != nil {
				return err
			}
		} else if !isNoRows(err) {
			return err
		}
		if err := tellApplicant(ctx, tx, id, "closed", "你投递的职位已关闭", "The job you applied to has closed"); err != nil {
			return err
		}
	}
	return nil
}

// reopenApplications brings back the applications a closing ended, where they were.
func reopenApplications(ctx context.Context, tx pgx.Tx, jobID int64) error {
	rows, err := tx.Query(ctx, `UPDATE hire_applications x SET updated_at=now(), status = CASE
			WHEN x.interview IS NOT NULL THEN 'interview'
			WHEN EXISTS (SELECT 1 FROM deal_threads t JOIN deal_messages m ON m.thread_id = t.id WHERE t.application_id = x.id AND m.sender = 'other') THEN 'talking'
			WHEN x.seen_at IS NOT NULL THEN 'seen' ELSE 'new' END
		WHERE x.post_id=$1 AND x.status='closed' AND x.withdrawn_at IS NULL RETURNING x.id`, jobID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE deal_threads SET closes_at=NULL WHERE application_id = ANY($1)`, ids)
	return err
}

// StoreApplicationThread is the conversation of one of the store's applications.
func (a *App) StoreApplicationThread(ctx context.Context, branchID, id int64) (int64, error) {
	var t int64
	err := a.DB.QueryRow(ctx, `SELECT t.id FROM hire_applications x JOIN deal_threads t ON t.application_id = x.id WHERE x.id=$1 AND x.branch_id=$2`,
		id, branchID).Scan(&t)
	if isNoRows(err) {
		return 0, errApplicationNotFound
	}
	return t, err
}

// MyApplicationThread is the conversation of one of the customer's applications.
func (a *App) MyApplicationThread(ctx context.Context, customerID, id int64) (int64, error) {
	var t int64
	err := a.DB.QueryRow(ctx, `SELECT t.id FROM hire_applications x JOIN deal_threads t ON t.application_id = x.id WHERE x.id=$1 AND x.customer_id=$2`,
		id, customerID).Scan(&t)
	if isNoRows(err) {
		return 0, errApplicationNotFound
	}
	return t, err
}
