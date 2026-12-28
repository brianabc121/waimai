package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 求租求购 (docs/HOMES_DESIGN.md §9, FY41–FY45): a customer says what home
// they look for; landlords and agents answer with one of their own homes
// out now, which opens the home's conversation with them. A want never
// shows a number. One to rent and one to buy at a time, for WantDays.

// HouseWantIn is a want as written.
type HouseWantIn struct {
	Deal    string   `json:"deal"` // rent, sale
	Kinds   []string `json:"kinds"`
	Places  []string `json:"places"`
	PlazaID int64    `json:"plaza_id"`
	Budget  int64    `json:"budget"`
	Beds    *int     `json:"beds"`
	MoveIn  string   `json:"move_in"` // yyyy-mm-dd, or none
	Months  *int     `json:"months"`
	People  *int     `json:"people"`
	Pets    string   `json:"pets"`
	Furnish string   `json:"furnish"`
	// to buy: in a foreigner's name, cash or a loan
	ForeignName *bool  `json:"foreign_name"`
	Pay         string `json:"pay"`
	Note        string `json:"note"`
	Lang        string `json:"lang"`
	AgentsOK    bool   `json:"agents_ok"`
}

// HouseWant is a want as the list and its page show it (FY42).
type HouseWant struct {
	Code        string     `json:"code"`
	Deal        string     `json:"deal"`
	Kinds       []string   `json:"kinds"`
	Places      []string   `json:"places"`
	Budget      int64      `json:"budget"`
	Currency    string     `json:"currency"`
	Beds        *int       `json:"beds,omitempty"`
	MoveIn      *time.Time `json:"move_in,omitempty"`
	Months      *int       `json:"months,omitempty"`
	People      *int       `json:"people,omitempty"`
	Pets        string     `json:"pets,omitempty"`
	Furnish     string     `json:"furnish,omitempty"`
	ForeignName *bool      `json:"foreign_name,omitempty"`
	Pay         string     `json:"pay,omitempty"`
	Note        string     `json:"note,omitempty"`
	AgentsOK    bool       `json:"agents_ok"`
	Face        PostFace   `json:"face"`
	Phase       string     `json:"phase"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	// the reader's: their own want; already answered it (with which homes)
	Mine     bool     `json:"mine,omitempty"`
	Answered []string `json:"answered,omitempty"`
	// for its owner: its status and how many answered it
	Status  string `json:"status,omitempty"`
	Answers int    `json:"answers,omitempty"`
	PlazaID int64  `json:"plaza_id,omitempty"`
	id      int64
	owner   int64
	plaza   *int64
	lat     float64
	lng     float64
}

const houseWantCols = `w.id, w.code, w.deal, w.kinds, w.places, w.budget, w.currency, w.beds, w.move_in, w.months, w.people, w.pets, w.furnish,
	w.foreign_name, w.pay, w.note, w.agents_ok, w.phase, w.created_at, w.expires_at, w.status, w.customer_id, w.plaza_id, w.lat, w.lng`

func scanHouseWant(r pgx.CollectableRow) (*HouseWant, error) {
	w := &HouseWant{}
	err := r.Scan(&w.id, &w.Code, &w.Deal, &w.Kinds, &w.Places, &w.Budget, &w.Currency, &w.Beds, &w.MoveIn, &w.Months, &w.People, &w.Pets,
		&w.Furnish, &w.ForeignName, &w.Pay, &w.Note, &w.AgentsOK, &w.Phase, &w.CreatedAt, &w.ExpiresAt, &w.Status, &w.owner, &w.plaza, &w.lat, &w.lng)
	return w, err
}

// houseWantLiveSQL: a want shown: out, open, its owner's account open.
const houseWantLiveSQL = `w.status = 'published' AND w.phase = 'open' AND w.expires_at > now()
	AND ` + houseWantOpenSQL

// houseWantOpenSQL: a want (w) others may read: its country has homes on, its
// owner's account and community stand.
const houseWantOpenSQL = `NOT EXISTS (SELECT 1 FROM house_countries k WHERE k.country_code = w.country_code AND k.mode = 'off')
	AND EXISTS (SELECT 1 FROM customers c JOIN community_profiles cp ON cp.customer_id = c.id
		WHERE c.id = w.customer_id AND c.closed_at IS NULL AND cp.off_at IS NULL)`

var (
	errHouseWantNotFound = Err(http.StatusNotFound, "HOUSE_WANT_NOT_FOUND", "no such want")
	errHouseWantEnded    = Err(http.StatusConflict, "HOUSE_WANT_ENDED", "the want was found or ran out of days")
	houseWantKinds       = map[string][]string{"rent": {"whole", "room", "bed"}, "sale": {"ready", "presale"}}
	houseWantFurnish     = []string{"", "full", "half", "none"}
)

const (
	houseWantPlaceMax = 40
	houseWantNoteMax  = 100
)

func (in *HouseWantIn) clean() error {
	kinds, ok := houseWantKinds[in.Deal]
	if !ok {
		return ErrValidation("to rent or to buy")
	}
	in.Kinds = slices.Compact(slices.Sorted(slices.Values(in.Kinds)))
	if in.Kinds == nil {
		in.Kinds = []string{}
	}
	for _, k := range in.Kinds {
		if !slices.Contains(kinds, k) {
			return ErrValidation("unknown kind of home")
		}
	}
	var places []string
	for _, p := range in.Places {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" {
			continue
		}
		if utf8.RuneCountInString(p) > houseWantPlaceMax {
			return ErrValidation("a place is 40 characters at most")
		}
		if !slices.Contains(places, p) {
			places = append(places, p)
		}
	}
	in.Places = places
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case len(places) < 1 || len(places) > 3:
		return ErrValidation("say one to three areas or buildings")
	case in.PlazaID <= 0:
		return ErrValidation("pick the city")
	case in.Budget <= 0 || in.Budget > 1e15:
		return ErrValidation("say the most you would pay")
	case in.Beds != nil && (*in.Beds < 0 || *in.Beds > 20):
		return ErrValidation("bedrooms 0–20")
	case in.Months != nil && (*in.Months < 1 || *in.Months > 120):
		return ErrValidation("1–120 months")
	case in.People != nil && (*in.People < 1 || *in.People > 20):
		return ErrValidation("1–20 people")
	case !slices.Contains([]string{"", "yes", "no"}, in.Pets):
		return ErrValidation("pets: yes or no")
	case !slices.Contains(houseWantFurnish, in.Furnish):
		return ErrValidation("unknown furnishing")
	case !slices.Contains([]string{"", "cash", "loan"}, in.Pay):
		return ErrValidation("cash or a loan")
	case utf8.RuneCountInString(in.Note) > houseWantNoteMax:
		return ErrValidation("a note is 100 characters at most")
	}
	if in.Deal == "rent" {
		in.ForeignName, in.Pay = nil, ""
	} else {
		in.Months, in.People, in.Pets, in.Furnish = nil, nil, "", ""
	}
	return houseMoveDay(in.MoveIn, in.MoveIn)
}

// checkHouseWant turns back what is never written in a want: what homes
// never list, nationality or faith, a number or a link (FY28, FY42).
func (a *App) checkHouseWant(ctx context.Context, r HouseRules, in *HouseWantIn) error {
	text := strings.Join(in.Places, "\n") + "\n" + in.Note
	list := readList(r.withoutRefused(text))
	if words := wordsIn(list, r.BannedWords); len(words) > 0 {
		return errHouseWords("HOUSE_BANNED", "this cannot be asked for in homes", words)
	}
	if words := wordsIn(list, r.DiscrimWords); len(words) > 0 {
		return errHouseWords("HOUSE_DISCRIM", "no nationality, people or faith", words)
	}
	tc, err := a.checkText(ctx, text, true)
	if err != nil {
		return err
	}
	tc.Contact = houseContactIn(append(slices.Clone(in.Places), in.Note)...)
	switch {
	case tc.Contact != "":
		// answered only from a home here (FY42)
		return errContact(tc.Contact)
	case tc.Block:
		return errBlocked(tc.BlockRule)
	}
	if _, link := dealRisk(text); link {
		return errContact("link")
	}
	return nil
}

// mayWantHouse checks the customer may write a want now: the community's
// gate (no picture, no notes asked: a want shows no home), the city and
// its country open, the platform's decisions.
func (a *App) mayWantHouse(ctx context.Context, tx pgx.Tx, r HouseRules, cr CommunityRules, customerID, plazaID int64) (*plazaInfo, *HouseCountry, error) {
	if cr.Paused {
		return nil, nil, errCommunityPaused
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house:' || $1::bigint::text))`, customerID); err != nil {
		return nil, nil, err
	}
	w, err := a.houseWriter(ctx, tx, customerID)
	if err != nil {
		return nil, nil, err
	}
	place, err := circleOf(ctx, tx, plazaID)
	if err != nil {
		return nil, nil, err
	}
	if place == nil {
		return nil, nil, ErrValidation("pick the city")
	}
	c, err := houseCountry(ctx, tx, place.Country)
	if err != nil {
		return nil, nil, err
	}
	switch c.Mode {
	case "off":
		return nil, nil, errHouseOff
	case "view":
		return nil, nil, errHouseView
	}
	ageMin := max(r.AgeMin, cr.AgeMin)
	need := slices.DeleteFunc(houseNeeds(w, ageMin), func(s string) bool { return s == "notes" || s == "avatar" })
	switch {
	case w.off:
		return nil, nil, errCommunityOff
	case len(need) > 0:
		e := errGate(need...)
		e.Details = map[string]any{"need": need, "age_min": ageMin}
		return nil, nil, e
	case w.offUntil != nil:
		return nil, nil, errHouseStopped(*w.offUntil)
	case w.muted != nil:
		return nil, nil, errMuted(*w.muted)
	case place.State() == "readonly":
		return nil, nil, errPlazaReadonly(place.Name)
	}
	return place, c, nil
}

func newHouseWantCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		c := strings.ToUpper(newGoCode())
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_wants WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

func nullDate(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// CreateHouseWant writes a customer's want (FY41): one to rent and one to
// buy at a time.
func (a *App) CreateHouseWant(ctx context.Context, customerID int64, in HouseWantIn) (*HouseWant, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if err := houseMoveDay(in.MoveIn, ""); err != nil {
		return nil, err
	}
	if err := a.checkHouseWant(ctx, r, &in); err != nil {
		return nil, err
	}
	var code string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		place, c, err := a.mayWantHouse(ctx, tx, r, cr, customerID, in.PlazaID)
		if err != nil {
			return err
		}
		var have string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT code FROM house_wants WHERE customer_id=$1 AND deal=$2 AND phase='open'
				AND status IN ('published', 'folded') AND expires_at > now() LIMIT 1), '')`, customerID, in.Deal).Scan(&have); err != nil {
			return err
		}
		if have != "" {
			return ErrD(http.StatusConflict, "HOUSE_WANT_ONE", "one want to rent and one to buy at a time", map[string]any{"code": have})
		}
		if code, err = newHouseWantCode(ctx, tx); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO house_wants (code, customer_id, deal, kinds, places, plaza_id, lat, lng, country_code, budget, currency, beds,
				move_in, months, people, pets, furnish, foreign_name, pay, note, lang, agents_ok, expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::date,$14,$15,$16,$17,$18,$19,$20,$21,$22, now() + make_interval(days => $23))`,
			code, customerID, in.Deal, in.Kinds, in.Places, place.ID, place.Center[0], place.Center[1], place.Country, in.Budget, c.Currency, in.Beds,
			nullDate(in.MoveIn), in.Months, in.People, in.Pets, in.Furnish, in.ForeignName, in.Pay, in.Note, cutText(in.Lang, 10), in.AgentsOK, r.WantDays)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.HouseWantOf(ctx, customerID, code)
}

// EditHouseWant changes a customer's open want: not what it is (to rent or
// to buy) nor its days.
func (a *App) EditHouseWant(ctx context.Context, customerID int64, code string, in HouseWantIn) (*HouseWant, error) {
	if !houseCodeOK(code) {
		return nil, errHouseWantNotFound
	}
	if err := in.clean(); err != nil {
		return nil, err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.checkHouseWant(ctx, r, &in); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var deal, status, phase, moveIn string
		err := tx.QueryRow(ctx, `SELECT id, deal, status, phase, coalesce(to_char(move_in, 'YYYY-MM-DD'), '') FROM house_wants
			WHERE code=$1 AND customer_id=$2 FOR UPDATE`, code, customerID).Scan(&id, &deal, &status, &phase, &moveIn)
		if isNoRows(err) || status == "deleted" || status == "removed" {
			return errHouseWantNotFound
		}
		if err != nil {
			return err
		}
		if phase != "open" {
			return errHouseWantEnded
		}
		if deal != in.Deal {
			return ErrValidation("a want to rent stays one to rent")
		}
		if err := houseMoveDay(in.MoveIn, moveIn); err != nil {
			return err
		}
		place, c, err := a.mayWantHouse(ctx, tx, r, cr, customerID, in.PlazaID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE house_wants SET kinds=$2, places=$3, plaza_id=$4, lat=$5, lng=$6, country_code=$7, budget=$8, currency=$9, beds=$10,
				move_in=$11::date, months=$12, people=$13, pets=$14, furnish=$15, foreign_name=$16, pay=$17, note=$18, agents_ok=$19, updated_at=now()
			WHERE id=$1`, id, in.Kinds, in.Places, place.ID, place.Center[0], place.Center[1], place.Country, in.Budget, c.Currency, in.Beds,
			nullDate(in.MoveIn), in.Months, in.People, in.Pets, in.Furnish, in.ForeignName, in.Pay, in.Note, in.AgentsOK)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.HouseWantOf(ctx, customerID, code)
}

// HouseWantPhase is the owner's word on a want: found (找到了, FY45: it goes),
// renew (another round, in its last 3 days or after), delete.
func (a *App) HouseWantPhase(ctx context.Context, customerID int64, code, to string) error {
	if !houseCodeOK(code) {
		return errHouseWantNotFound
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if to == "renew" {
			// one at a time, as when one is written (CreateHouseWant): two run
			// out renewed at once were both open (review bea0966 B51c-23)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house:' || $1::bigint::text))`, customerID); err != nil {
				return err
			}
		}
		var id int64
		var status, phase string
		var ends time.Time
		err := tx.QueryRow(ctx, `SELECT id, status, phase, expires_at FROM house_wants WHERE code=$1 AND customer_id=$2 FOR UPDATE`, code, customerID).
			Scan(&id, &status, &phase, &ends)
		if isNoRows(err) || status == "deleted" {
			return errHouseWantNotFound
		}
		if err != nil {
			return err
		}
		switch to {
		case "found":
			if phase != "open" {
				return errHouseWantEnded
			}
			_, err = tx.Exec(ctx, `UPDATE house_wants SET phase='found', updated_at=now() WHERE id=$1`, id)
		case "renew":
			if status == "removed" || phase == "found" {
				return errHouseWantEnded
			}
			if time.Until(ends) > 3*24*time.Hour {
				return Err(http.StatusConflict, "HOUSE_RENEW_EARLY", "a want is renewed in its last three days")
			}
			var other bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_wants WHERE customer_id=$1 AND id <> $2 AND phase='open' AND expires_at > now()
					AND status IN ('published', 'folded') AND deal = (SELECT deal FROM house_wants WHERE id=$2))`, customerID, id).Scan(&other); err != nil {
				return err
			}
			if other {
				return Err(http.StatusConflict, "HOUSE_WANT_ONE", "one want to rent and one to buy at a time")
			}
			_, err = tx.Exec(ctx, `UPDATE house_wants SET phase='open', reminded_at=NULL, updated_at=now(),
				expires_at = now() + make_interval(days => $2) WHERE id=$1`, id, r.WantDays)
		case "delete":
			_, err = tx.Exec(ctx, `UPDATE house_wants SET status='deleted', updated_at=now() WHERE id=$1`, id)
		default:
			return ErrValidation("found, renew or delete")
		}
		return err
	})
}

// dressHouseWants fills in who wrote each, and what the reader did.
func dressHouseWants(ctx context.Context, q Querier, viewer houseBy, list []*HouseWant) error {
	if len(list) == 0 {
		return nil
	}
	var people, ids []int64
	for _, w := range list {
		people = append(people, w.owner)
		ids = append(ids, w.id)
	}
	faces, err := customerFaces(ctx, q, people)
	if err != nil {
		return err
	}
	answered := map[int64][]string{}
	if viewer.CustomerID != 0 || viewer.BranchID != 0 {
		col, who := viewer.owner()
		rows, err := q.Query(ctx, `SELECT a.want_id, h.code FROM house_want_answers a JOIN house_listings h ON h.id = a.house_id
			WHERE a.want_id = ANY($1) AND h.`+col+` = $2 ORDER BY a.at`, ids, who)
		if err != nil {
			return err
		}
		type pair struct {
			want int64
			code string
		}
		got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
			var p pair
			return p, r.Scan(&p.want, &p.code)
		})
		if err != nil {
			return err
		}
		for _, p := range got {
			answered[p.want] = append(answered[p.want], p.code)
		}
	}
	for _, w := range list {
		w.Face = faces[w.owner]
		w.Mine = viewer.CustomerID != 0 && viewer.CustomerID == w.owner
		w.Answered = answered[w.id]
		if !w.Mine {
			w.Status = ""
		} else if w.plaza != nil {
			w.PlazaID = *w.plaza // the city its form is in
		}
	}
	return nil
}

// HouseWantQuery is what the tab 求租求购 asks for (FY42).
type HouseWantQuery struct {
	Viewer houseBy
	// PlazaID: the city whose circle is read; Far what is past it
	PlazaID int64
	Far     bool
	Deal    string // rent, sale; none is both
	Offset  int
}

// HouseWantPage is a page of wants.
type HouseWantPage struct {
	Wants []*HouseWant `json:"wants"`
	More  bool         `json:"more"`
	Mode  string       `json:"mode"`
}

// HouseWants lists the wants of a city, newest first.
func (a *App) HouseWants(ctx context.Context, q HouseWantQuery) (*HouseWantPage, error) {
	if q.Offset < 0 || q.Offset > 3000 {
		return nil, ErrValidation("offset out of range")
	}
	out := &HouseWantPage{Wants: []*HouseWant{}, Mode: "open"}
	city, err := circleOf(ctx, a.DB, q.PlazaID)
	if err != nil || city == nil {
		return out, err
	}
	c, err := houseCountry(ctx, a.DB, city.Country)
	if err != nil {
		return nil, err
	}
	out.Mode = c.Mode
	if c.Mode == "off" {
		return out, nil
	}
	args := []any{q.Viewer.CustomerID}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := ` AND w.country_code = ` + arg(city.Country)
	if q.Deal == "rent" || q.Deal == "sale" {
		where += ` AND w.deal = ` + arg(q.Deal)
	}
	near := &nearRule{at: *city.Center, km: city.RadiusKm}
	if q.Far {
		near = &nearRule{at: *city.Center, km: city.RadiusKm, far: true, from: *city.Center}
	}
	box, order := near.sql("w.lat", "w.lng", arg)
	rows, err := a.DB.Query(ctx, `SELECT `+houseWantCols+` FROM house_wants w WHERE `+houseWantLiveSQL+box+where+`
		AND ($1::bigint = 0 OR w.customer_id = $1 OR NOT EXISTS (SELECT 1 FROM customer_blocks b
			WHERE (b.customer_id = $1 AND b.blocked_id = w.customer_id) OR (b.customer_id = w.customer_id AND b.blocked_id = $1)))
		ORDER BY `+order+`w.created_at DESC OFFSET `+arg(q.Offset)+` LIMIT `+arg(housePageSize+1), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanHouseWant)
	if err != nil {
		return nil, err
	}
	if len(list) > housePageSize {
		list, out.More = list[:housePageSize], true
	}
	if err := dressHouseWants(ctx, a.DB, q.Viewer, list); err != nil {
		return nil, err
	}
	out.Wants = list
	return out, nil
}

// HouseWantOf is one want, for its link: its owner sees it whatever it is.
func (a *App) HouseWantOf(ctx context.Context, viewer int64, code string) (*HouseWant, error) {
	return a.houseWantFor(ctx, houseBy{CustomerID: viewer}, code)
}

func (a *App) houseWantFor(ctx context.Context, viewer houseBy, code string) (*HouseWant, error) {
	if !houseCodeOK(code) {
		return nil, errHouseWantNotFound
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseWantCols+` FROM house_wants w WHERE w.code=$1 AND w.status <> 'deleted'
		AND (w.customer_id = $2 OR w.status = 'published' AND `+houseWantOpenSQL+` AND NOT EXISTS (SELECT 1 FROM customer_blocks b
			WHERE (b.customer_id = $2 AND b.blocked_id = w.customer_id) OR (b.customer_id = w.customer_id AND b.blocked_id = $2)))`,
		code, viewer.CustomerID)
	if err != nil {
		return nil, err
	}
	w, err := pgx.CollectExactlyOneRow(rows, scanHouseWant)
	if isNoRows(err) {
		return nil, errHouseWantNotFound
	}
	if err != nil {
		return nil, err
	}
	if w.owner == viewer.CustomerID {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM house_want_answers WHERE want_id=$1`, w.id).Scan(&w.Answers); err != nil {
			return nil, err
		}
	}
	return w, dressHouseWants(ctx, a.DB, viewer, []*HouseWant{w})
}

// MyHouseWants are a customer's wants, newest first (not those deleted).
func (a *App) MyHouseWants(ctx context.Context, customerID int64) ([]*HouseWant, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+houseWantCols+` FROM house_wants w WHERE w.customer_id=$1 AND w.status <> 'deleted'
		ORDER BY w.phase = 'open' DESC, w.id DESC LIMIT 50`, customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanHouseWant)
	if err != nil {
		return nil, err
	}
	for _, w := range list {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM house_want_answers WHERE want_id=$1`, w.id).Scan(&w.Answers); err != nil {
			return nil, err
		}
	}
	return list, dressHouseWants(ctx, a.DB, houseBy{CustomerID: customerID}, list)
}

// ---- 我有合适的房 (FY43) ----

// HouseWantAnswer is a landlord's or an agent's answer: one of their homes
// out now, and a line.
type HouseWantAnswer struct {
	Home     string `json:"home"`
	Body     string `json:"body"`
	Lang     string `json:"lang"`
	ClientID string `json:"client_id"`
}

// AnswerHouseWant sends one of the lister's homes to the one who wants: the
// home's conversation with them starts with it, its card on top. A person
// answers 10 wants a day, a store's brand 30; a want takes 20 answerers a
// day; a want that said no agents is not answered by a store.
func (a *App) AnswerHouseWant(ctx context.Context, by houseBy, code string, in HouseWantAnswer) (*StartedDeal, error) {
	if !houseCodeOK(code) {
		return nil, errHouseWantNotFound
	}
	if !houseCodeOK(in.Home) {
		return nil, errHouseNotFound
	}
	if strings.TrimSpace(in.Body) == "" {
		in.Body = "你好，看到你的求租求购，我这套可能合适，可以看看。"
	}
	din := DealIn{Body: in.Body, Lang: in.Lang, ClientID: in.ClientID}
	tags, err := a.dealText(ctx, &din)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if cr.Paused {
		return nil, errCommunityPaused
	}
	out := &StartedDeal{SentDeal: SentDeal{Tips: []string{}}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var wantID, wanter int64
		var deal, status, phase, country string
		var agentsOK, current bool
		err := tx.QueryRow(ctx, `SELECT w.id, w.customer_id, w.deal, w.status, w.phase, w.agents_ok, w.expires_at > now(), w.country_code FROM house_wants w
			WHERE w.code=$1 AND EXISTS (SELECT 1 FROM customers c JOIN community_profiles cp ON cp.customer_id = c.id
				WHERE c.id = w.customer_id AND c.closed_at IS NULL AND cp.off_at IS NULL) FOR NO KEY UPDATE`, code).
			Scan(&wantID, &wanter, &deal, &status, &phase, &agentsOK, &current, &country)
		if isNoRows(err) || err == nil && status != "published" {
			return errHouseWantNotFound
		}
		if err != nil {
			return err
		}
		if phase != "open" || !current {
			return errHouseWantEnded
		}
		if by.CustomerID == wanter {
			return ErrValidation("this is your own want")
		}
		if by.store() && !agentsOK {
			// 不要中介联系 (FY43)
			return Err(http.StatusForbidden, "HOUSE_WANT_NO_AGENTS", "this one asked not to be contacted by agents")
		}
		col, who := by.owner()
		var houseID, brandID int64
		var hDeal, hStatus, hPhase, hCountry string
		var hPlaza *int64
		var hCurrent, live bool
		err = tx.QueryRow(ctx, `SELECT h.id, coalesce(h.brand_id, 0), h.deal, h.status, h.phase, h.expires_at > now(),
				h.branch_id IS NULL OR `+houseStoreLiveSQL+`, h.country_code, h.plaza_id FROM house_listings h WHERE h.code=$1 AND h.`+col+`=$2`, in.Home, who).
			Scan(&houseID, &brandID, &hDeal, &hStatus, &hPhase, &hCurrent, &live, &hCountry, &hPlaza)
		if isNoRows(err) || err == nil && !live {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if hStatus != "published" || (hPhase != "open" && hPhase != "talking") || !hCurrent {
			// only a home out now answers (FY43)
			return errHouseEnded
		}
		if hDeal != deal {
			return Err(http.StatusUnprocessableEntity, "HOUSE_WANT_DEAL", "a want to rent is answered with a home to rent, one to buy with one for sale")
		}
		// the same as asking about a home (mayStartHouseDeal), the other way
		// round: homes open here, the city not read only, the same country
		// (review bea0966 B51c-6)
		if hCountry != country {
			return Err(http.StatusUnprocessableEntity, "HOUSE_WANT_PLACE", "a want is answered with a home of its own country")
		}
		if err := houseTalksOn(ctx, tx, hCountry, hPlaza); err != nil {
			return err
		}
		if by.CustomerID != 0 {
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				by.CustomerID, wanter).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errHouseWantNotFound
			}
			w, err := a.houseWriter(ctx, tx, by.CustomerID)
			if err != nil {
				return err
			}
			switch {
			case w.off:
				return errCommunityOff
			case w.offUntil != nil:
				return errHouseStopped(*w.offUntil)
			}
			paused, err := dealPaused(ctx, tx, by.CustomerID)
			if err != nil {
				return err
			}
			if paused {
				return errDealPaused
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house_want:' || $1::bigint::text))`, wantID); err != nil {
			return err
		}
		var fresh bool
		if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM house_want_answers WHERE want_id=$1 AND house_id=$2)`, wantID, houseID).Scan(&fresh); err != nil {
			return err
		}
		if fresh {
			// a want takes WantAnswersDay answerers a day ("今天联系的人多，明天再来")
			var people int
			var already bool
			if err := tx.QueryRow(ctx, `SELECT count(DISTINCT coalesce(customer_id, -brand_id)) FILTER (WHERE at > now() - interval '1 day'),
					coalesce(bool_or(customer_id = $2 OR brand_id = $3), false) FROM house_want_answers WHERE want_id=$1`, wantID, by.CustomerID, brandID).
				Scan(&people, &already); err != nil && !isNoRows(err) {
				return err
			}
			if !already && people >= r.WantAnswersDay {
				return Err(http.StatusTooManyRequests, "HOUSE_WANT_BUSY", "many answered this today: come back tomorrow")
			}
			// a person answers WantPersonDay wants a day, a brand WantBrandDay
			var mine int
			limit, key := r.WantPersonDay, "house_want_answers"
			if by.store() {
				limit = r.WantBrandDay
				err = tx.QueryRow(ctx, `SELECT count(DISTINCT want_id) FROM house_want_answers WHERE brand_id=$1 AND at > now() - interval '1 day' AND want_id <> $2`,
					brandID, wantID).Scan(&mine)
			} else {
				err = tx.QueryRow(ctx, `SELECT count(DISTINCT want_id) FROM house_want_answers WHERE customer_id=$1 AND at > now() - interval '1 day' AND want_id <> $2`,
					by.CustomerID, wantID).Scan(&mine)
			}
			if err != nil {
				return err
			}
			if mine >= limit {
				return errDailyLimit(key, limit)
			}
		}
		// the home's conversation with the one who wants (FY43): as if they asked
		var threadID int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE house_id=$1 AND customer_id=$2), 0)`, houseID, wanter).
			Scan(&threadID); err != nil {
			return err
		}
		if threadID == 0 {
			var seller, store int64
			if by.store() {
				store = by.BranchID
			} else {
				seller = by.CustomerID
			}
			if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, house_id, house_want_id, customer_id, seller_id, branch_id, delete_at)
				VALUES ('house', $1, $2, $3, nullif($4, 0), nullif($5, 0), now() + make_interval(days => $6)) RETURNING id`,
				houseID, wantID, wanter, seller, store, rules.DealKeepDays).Scan(&threadID); err != nil {
				return err
			}
		}
		if fresh {
			var thread *int64
			if threadID != 0 {
				thread = &threadID
			}
			var customer, brand *int64
			if by.store() {
				brand = &brandID
			} else {
				customer = &by.CustomerID
			}
			if _, err := tx.Exec(ctx, `INSERT INTO house_want_answers (want_id, house_id, thread_id, customer_id, brand_id) VALUES ($1,$2,$3,$4,$5)`,
				wantID, houseID, thread, customer, brand); err != nil {
				return err
			}
		}
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		out.ID = threadID
		p := DealParty{CustomerID: by.CustomerID, BranchID: by.BranchID, UserID: by.UserID}
		// whether they may write now, and the answer to a retry before that
		// (review bea0966 B51c-7), are sendDealIn's
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "text", Body: din.Body, Lang: din.Lang, Client: din.ClientID, By: by.UserID,
			AlertKey: "house_want"}, tags, &out.SentDeal)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// HouseWantsFor are the wants a lister's home fits (FY44: "附近有 3 条求租
// 符合"): in its city, of its deal, its price within the budget, enough
// bedrooms, its kind if one was said; a store's leaves out those that
// asked no agents.
func (a *App) HouseWantsFor(ctx context.Context, by houseBy, code string) ([]*HouseWant, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	col, who := by.owner()
	var id int64
	var deal, kind, currency string
	var price int64
	var beds int
	var plazaID *int64
	err := a.DB.QueryRow(ctx, `SELECT id, deal, kind, price, currency, beds, plaza_id FROM house_listings h WHERE h.code=$1 AND h.`+col+`=$2
		AND h.status <> 'deleted'`, code, who).Scan(&id, &deal, &kind, &price, &currency, &beds, &plazaID)
	if isNoRows(err) {
		return nil, errHouseNotFound
	}
	if err != nil {
		return nil, err
	}
	if deal == "biz" || plazaID == nil {
		return []*HouseWant{}, nil
	}
	city, err := circleOf(ctx, a.DB, *plazaID)
	if err != nil || city == nil {
		return []*HouseWant{}, err
	}
	args := []any{by.CustomerID, deal, price, currency, beds, kind, city.Country}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	box, _ := (&nearRule{at: *city.Center, km: city.RadiusKm}).sql("w.lat", "w.lng", arg)
	agents := ""
	if by.store() {
		agents = ` AND w.agents_ok`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseWantCols+` FROM house_wants w WHERE `+houseWantLiveSQL+box+agents+`
		AND w.deal = $2 AND w.currency = $4 AND w.budget >= $3 AND (w.beds IS NULL OR $5 >= w.beds) AND (cardinality(w.kinds) = 0 OR $6 = ANY(w.kinds))
		AND w.country_code = $7 AND w.customer_id <> $1
		AND ($1::bigint = 0 OR NOT EXISTS (SELECT 1 FROM customer_blocks b
			WHERE (b.customer_id = $1 AND b.blocked_id = w.customer_id) OR (b.customer_id = w.customer_id AND b.blocked_id = $1)))
		ORDER BY w.created_at DESC LIMIT 50`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanHouseWant)
	if err != nil {
		return nil, err
	}
	return list, dressHouseWants(ctx, a.DB, by, list)
}

// ---- the community's queue (FY41–FY43: a want is reported like a home) ----

// houseWantReasons are what a report on a want can say.
var houseWantReasons = []string{"fake", "contact", "banned", "discrim", "harass", "other"}

func loadHouseWantTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	var lang string
	err := q.QueryRow(ctx, `SELECT status, customer_id, array_to_string(places, '、') || E'\n' || note, lang, created_at FROM house_wants WHERE id=$1`+forUpdate, t.ID).
		Scan(&t.Status, &t.CustomerID, &t.Body, &lang, &t.At)
	if isNoRows(err) {
		return ErrNotFound
	}
	t.Author = "customer"
	return err
}

func setHouseWantStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	_, err := q.Exec(ctx, `UPDATE house_wants SET status=$2, updated_at=now() WHERE id=$1`, t.ID, status)
	t.Status = status
	return err
}

// houseWantModContent reads a want for the platform.
func (a *App) houseWantModContent(ctx context.Context, id int64, out *ModContent) (int64, error) {
	var w HouseWant
	var customerID int64
	err := a.DB.QueryRow(ctx, `SELECT code, deal, kinds, places, budget, currency, beds, note, agents_ok, status, customer_id, created_at, lang
		FROM house_wants WHERE id=$1`, id).Scan(&w.Code, &w.Deal, &w.Kinds, &w.Places, &w.Budget, &w.Currency, &w.Beds, &w.Note, &w.AgentsOK,
		&out.Status, &customerID, &out.At, &out.Lang)
	if isNoRows(err) {
		out.Gone = true
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	deal := "求租"
	if w.Deal == "sale" {
		deal = "求购"
	}
	lines := []string{fmt.Sprintf("【%s】%s · 预算 %s", deal, strings.Join(w.Places, "、"), fmtMoney(w.Budget, w.Currency))}
	if w.Beds != nil {
		lines = append(lines, fmt.Sprintf("%d 室以上", *w.Beds))
	}
	if !w.AgentsOK {
		lines = append(lines, "不要中介联系")
	}
	if w.Note != "" {
		lines = append(lines, w.Note)
	}
	out.Body = strings.Join(lines, "\n")
	out.Link = "/homes/wanted/" + w.Code
	return customerID, nil
}

// houseWantReported folds a want that FoldReports people reported in 30 days.
func houseWantReported(ctx context.Context, tx pgx.Tx, t *modTarget, caseID int64) error {
	if t.Status != "published" {
		return nil
	}
	r, err := houseRules(ctx, tx)
	if err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT customer_id) FROM content_reports WHERE target_kind='house_want' AND target_id=$1
		AND created_at > now() - interval '30 days'`, t.ID).Scan(&n); err != nil {
		return err
	}
	if n < r.FoldReports {
		return nil
	}
	if err := setTargetStatus(ctx, tx, t, "folded"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE moderation_cases SET priority=1 WHERE id=$1`, caseID)
	return err
}

// HouseWantIDOf is the id of a want by its link, for a report.
func (a *App) HouseWantIDOf(ctx context.Context, code string) (int64, error) {
	if !houseCodeOK(code) {
		return 0, errHouseWantNotFound
	}
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM house_wants WHERE code=$1 AND status <> 'deleted'`, code).Scan(&id)
	if isNoRows(err) {
		return 0, errHouseWantNotFound
	}
	return id, err
}

// houseWantRound is the wants' part of the homes' round: those past their
// days end, those in their last 3 days ask whether one still looks (FY45),
// those deleted 90 days ago are forgotten.
func houseWantRound(ctx context.Context, tx pgx.Tx) (int, error) {
	n := 0
	tag, err := tx.Exec(ctx, `UPDATE house_wants SET phase='expired', updated_at=now() WHERE phase='open' AND expires_at <= now() AND status <> 'deleted'`)
	if err != nil {
		return 0, err
	}
	n += int(tag.RowsAffected())
	rows, err := tx.Query(ctx, `UPDATE house_wants SET reminded_at=now() WHERE phase='open' AND status='published' AND reminded_at IS NULL
		AND expires_at > now() AND expires_at <= now() + interval '3 days' RETURNING customer_id, code, deal`)
	if err != nil {
		return 0, err
	}
	type due struct {
		customer   int64
		code, deal string
	}
	soon, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.customer, &d.code, &d.deal)
	})
	if err != nil {
		return 0, err
	}
	for _, d := range soon {
		title, en, key := "还在找房吗？求租 3 天后到期", "Still looking? Your search ends in 3 days", "homes.want_ending_rent"
		if d.deal == "sale" {
			title, en, key = "还在找房吗？求购 3 天后到期", "Still looking? Your search ends in 3 days", "homes.want_ending_sale"
		}
		if err := tell(ctx, tx, d.customer, Message{Kind: "community", Title: title, TitleEn: en, Body: "", BodyEn: "",
			Link: "/homes/wanted/" + d.code + "?renew=1", Key: key}); err != nil {
			return 0, err
		}
	}
	n += len(soon)
	tag, err = tx.Exec(ctx, `DELETE FROM house_wants w WHERE w.status IN ('removed', 'deleted') AND w.updated_at < now() - interval '90 days'
		AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind='house_want' AND c.target_id = w.id AND c.status='open')`)
	if err != nil {
		return 0, err
	}
	return n + int(tag.RowsAffected()), nil
}

// HouseByCustomer and HouseByStore say who acts on homes and wants: a
// customer, or a store's member of staff (for the routes).
func HouseByCustomer(customerID int64) houseBy { return houseBy{CustomerID: customerID} }

func HouseByStore(branchID, userID int64) houseBy { return houseBy{BranchID: branchID, UserID: userID} }
