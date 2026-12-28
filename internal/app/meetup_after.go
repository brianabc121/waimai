package app

// The day and after (docs/MEETUP_DESIGN.md §8.1, §8.2): check-in from an
// hour before its start to a day after its end, by the host's code that
// changes every minute, by one's own code the host takes, or ticked on the
// list (HZ34); 没来 marked by the host within a day of its end, explained
// within 7 days, the platform deciding (HZ35); missed 3 in 90 days, one's
// sign-ups wait for the hosts for 30 days (HZ36); photos after, 晒一晒 (HZ37).

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// check-in opens an hour before its start and shuts a day after its end (HZ34)
	meetupCheckinBefore = time.Hour
	meetupCheckinAfter  = 24 * time.Hour
	// the host's code changes every minute; the one before still does for a minute
	meetupCodeStep = 60
	// no-shows are marked within a day of its end; the one marked says why within 7 days (HZ35)
	meetupNoShowFor     = 24 * time.Hour
	meetupNoShowSayDays = 7
	meetupNoShowNoteMax = 300
	// 晒一晒 within 30 days of its end (HZ37)
	meetupShotFor = 30 * 24 * time.Hour
	// so many posts of photos of one meetup are one person's
	meetupShotsMax = 5
	// shots on its page
	meetupShotsShown = 60
)

var (
	errCheckinShut = Err(http.StatusConflict, "MEETUP_CHECKIN_SHUT", "check-in is from an hour before its start to a day after its end")
	errCheckinOff  = Err(http.StatusConflict, "MEETUP_CHECKIN_OFF", "its host holds it without check-in")
	errCheckinCode = Err(http.StatusUnprocessableEntity, "MEETUP_CHECKIN_CODE", "this code is old or not this meetup's: scan the host's code again")
	errNotGoing    = Err(http.StatusConflict, "MEETUP_NOT_GOING", "only those going check in")
	errNoShowShut  = Err(http.StatusConflict, "MEETUP_NOSHOW_SHUT", "没来 is marked within a day of its end")
	// check-in stays on once anyone checked in, and while a coupon is given for it (HZ69, HZ73)
	errCheckinTaken  = Err(http.StatusConflict, "MEETUP_CHECKIN_TAKEN", "people checked in already: check-in stays on")
	errCheckinCoupon = Err(http.StatusConflict, "MEETUP_COUPON_CHECKIN", "its coupon is given at check-in: take the coupon off first")
)

// checkinMayStop: check-in may be turned off, nobody having checked in (HZ69).
func checkinMayStop(ctx context.Context, q Querier, id int64) error {
	var any bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetup_people WHERE meetup_id=$1 AND arrived_at IS NOT NULL)`, id).Scan(&any); err != nil {
		return err
	}
	if any {
		return errCheckinTaken
	}
	return nil
}

// SetMeetupCheckin is its host turning check-in on or off (HZ69): until
// check-in would shut, a day after its end; not off once anyone checked in
// or while its coupon is given for it (HZ73); a class's is its desk's.
// Those in it are not told: the page says.
func (a *App) SetMeetupCheckin(ctx context.Context, customerID, id int64, on bool) error {
	return a.setMeetupCheckin(ctx, asCustomer(customerID), id, on)
}

func (a *App) setMeetupCheckin(ctx context.Context, h meetupHost, id int64, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostOwn(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if m.ClassID != 0 {
			return errCheckinClass
		}
		if !time.Now().Before(m.EndsAt.Add(meetupCheckinAfter)) {
			return errCheckinShut
		}
		if on == m.Checkin {
			return nil
		}
		if !on {
			if m.CouponBatch != 0 {
				return errCheckinCoupon
			}
			if err := checkinMayStop(ctx, tx, m.ID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE meetups SET checkin=$2, updated_at=now() WHERE id=$1`, m.ID, on)
		return err
	})
}

// wentSQL is one of x (meetup_people) of m (meetups) who went (HZ71):
// checked in where check-in was held; else going, and not marked 没来
// (or the platform lifted it).
const wentSQL = `x.status = 'going' AND (x.arrived_at IS NOT NULL OR NOT m.checkin AND (x.noshow_at IS NULL OR x.noshow_state = 'lifted'))`

// checkinOpen: check-in is taken now (HZ34).
func (m *meetupRow) checkinOpen(now time.Time) bool {
	return m.Checkin && (m.Status == "open" || m.Status == "on" || m.Status == "done") &&
		!now.Before(m.StartsAt.Add(-meetupCheckinBefore)) && now.Before(m.EndsAt.Add(meetupCheckinAfter))
}

// noShowOpen: its host marks 没来 now (HZ35), check-in held or not (HZ72).
func (m *meetupRow) noShowOpen(now time.Time) bool {
	return (m.Status == "on" || m.Status == "done" || m.Status == "open") &&
		!now.Before(m.EndsAt) && now.Before(m.EndsAt.Add(meetupNoShowFor))
}

// checkinToken is the host's code of a minute (step): signed with the
// server's secret, so a photo of it is good for a minute or two at most.
func (a *App) checkinToken(id, step int64) string {
	h := hmac.New(sha256.New, a.Secret)
	fmt.Fprintf(h, "meetup-checkin:%d:%d", id, step)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// checkinTokenOK: the code of this minute or the one before.
func (a *App) checkinTokenOK(id int64, token string, now time.Time) bool {
	step := now.Unix() / meetupCodeStep
	for _, s := range []int64{step, step - 1} {
		if hmac.Equal([]byte(token), []byte(a.checkinToken(id, s))) {
			return true
		}
	}
	return false
}

// meetupPass draws one's own check-in code: four digits no one else in the
// meetup has (the meetup is locked by the caller).
func meetupPass(ctx context.Context, tx pgx.Tx, id int64) (string, error) {
	for range 40 {
		p := fmt.Sprintf("%04d", 1000+rand.IntN(9000))
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetup_people WHERE meetup_id=$1 AND pass=$2)`, id, p).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return p, nil
		}
	}
	return "", nil // so many in it: no code, the host ticks them on the list
}

// hostOwn loads a meetup of the host's own, locked, whatever its time:
// not one called off or taken down.
func hostOwn(ctx context.Context, tx pgx.Tx, h meetupHost, id int64) (*meetupRow, error) {
	m, err := loadMeetup(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if !h.hosts(m) {
		return nil, errMeetupNotHost
	}
	if m.Status == "cancelled" || m.Status == "removed" {
		return nil, errMeetupOver
	}
	return m, nil
}

// MeetupCheckinCode is the host's code now (HZ34): the page's address with
// it, which the phone's camera opens; Left seconds until the next.
type MeetupCheckinCode struct {
	Token   string `json:"token"`
	Path    string `json:"path"`
	Left    int    `json:"left"`
	Arrived int    `json:"arrived"`
	Going   int    `json:"going"`
}

// CheckinCode is the host's code of this minute, and how many are here.
func (a *App) CheckinCode(ctx context.Context, customerID, id int64) (*MeetupCheckinCode, error) {
	return a.checkinCode(ctx, asCustomer(customerID), id)
}

func (a *App) checkinCode(ctx context.Context, h meetupHost, id int64) (*MeetupCheckinCode, error) {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if !h.hosts(m) {
		return nil, errMeetupNotHost
	}
	if !m.Checkin {
		return nil, errCheckinOff
	}
	if m.ClassID != 0 {
		return nil, errCheckinClass
	}
	now := time.Now()
	if !m.checkinOpen(now) {
		return nil, errCheckinShut
	}
	step := now.Unix() / meetupCodeStep
	out := &MeetupCheckinCode{Token: a.checkinToken(id, step), Left: int((step+1)*meetupCodeStep - now.Unix())}
	out.Path = "/events/" + m.Code + "?ci=" + out.Token
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE arrived_at IS NOT NULL), count(*) FROM meetup_people WHERE meetup_id=$1 AND status='going'`,
		id).Scan(&out.Arrived, &out.Going); err != nil {
		return nil, err
	}
	return out, nil
}

// arrive marks one going here, and not a no-show; a store's meetup gives
// its coupon now, once (HZ47). how: scan, pass, list, or class (checked in
// at the store's desk for the class, HZ51).
func (a *App) arrive(ctx context.Context, tx pgx.Tx, id, who int64, how string) error {
	if _, err := tx.Exec(ctx, `UPDATE meetup_people SET arrived_at = coalesce(arrived_at, now()),
			arrived_how = CASE WHEN arrived_at IS NULL THEN $3 ELSE arrived_how END,
			noshow_at = CASE WHEN noshow_state = 'lifted' THEN noshow_at END,
			noshow_note = CASE WHEN noshow_state = 'lifted' THEN noshow_note ELSE '' END,
			noshow_said_at = CASE WHEN noshow_state = 'lifted' THEN noshow_said_at END,
			noshow_state = CASE WHEN noshow_state = 'lifted' THEN noshow_state ELSE '' END, updated_at = now()
		WHERE meetup_id=$1 AND customer_id=$2`, id, who, how); err != nil {
		return err
	}
	return a.meetupCoupon(ctx, tx, id, who)
}

// CheckIn is "我到了" (HZ34): one going, with the host's code of this minute.
func (a *App) CheckIn(ctx context.Context, customerID, id int64, token string) error {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if !m.Checkin {
			return errCheckinOff
		}
		if m.ClassID != 0 {
			return errCheckinClass
		}
		if !m.checkinOpen(time.Now()) {
			return errCheckinShut
		}
		if !a.checkinTokenOK(id, strings.TrimSpace(token), time.Now()) {
			return errCheckinCode
		}
		var status string
		var noshow bool
		err = tx.QueryRow(ctx, `SELECT status, noshow_at IS NOT NULL FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, id, customerID).
			Scan(&status, &noshow)
		if isNoRows(err) || err == nil && status != "going" {
			return errNotGoing
		}
		if err != nil {
			return err
		}
		if err := a.arrive(ctx, tx, id, customerID, "scan"); err != nil {
			return err
		}
		if noshow {
			return meetupProbation(ctx, tx, mr, customerID)
		}
		return nil
	})
}

// MeetupPassed is the one whose code the host took.
type MeetupPassed struct {
	PostFace
	Plus int `json:"plus"`
}

// CheckInPass is the host taking one's own code (HZ34), scanned or typed.
func (a *App) CheckInPass(ctx context.Context, customerID, id int64, pass string) (*MeetupPassed, error) {
	return a.checkInPass(ctx, asCustomer(customerID), id, pass)
}

func (a *App) checkInPass(ctx context.Context, h meetupHost, id int64, pass string) (*MeetupPassed, error) {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &MeetupPassed{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostOwn(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if !m.Checkin {
			return errCheckinOff
		}
		if m.ClassID != 0 {
			return errCheckinClass
		}
		if !m.checkinOpen(time.Now()) {
			return errCheckinShut
		}
		var who int64
		var noshow bool
		err = tx.QueryRow(ctx, `SELECT customer_id, plus, noshow_at IS NOT NULL FROM meetup_people WHERE meetup_id=$1 AND pass=$2 AND status='going'`,
			id, strings.TrimSpace(pass)).Scan(&who, &out.Plus, &noshow)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "MEETUP_PASS", "no one going has this code")
		}
		if err != nil {
			return err
		}
		if err := a.arrive(ctx, tx, id, who, "pass"); err != nil {
			return err
		}
		fs, err := customerFaces(ctx, tx, []int64{who})
		if err != nil {
			return err
		}
		out.PostFace = fs[who]
		if noshow {
			return meetupProbation(ctx, tx, mr, who)
		}
		return nil
	})
	return out, err
}

// MeetupMark is its host ticking one on the list (HZ34, HZ35): arrived
// while check-in is open; noshow within a day of its end, of one going who
// did not check in, or of anyone going where check-in was not held (HZ72);
// clear takes either back while it could be marked.
func (a *App) MeetupMark(ctx context.Context, customerID, id int64, handle, what string) error {
	return a.meetupMark(ctx, asCustomer(customerID), id, handle, what)
}

func (a *App) meetupMark(ctx context.Context, h meetupHost, id int64, handle, what string) error {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostOwn(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if !m.Checkin && what == "arrived" {
			return errCheckinOff
		}
		if m.ClassID != 0 {
			return errCheckinClass
		}
		var who int64
		var status string
		var arrived, noshow, decided bool
		err = tx.QueryRow(ctx, `SELECT x.customer_id, x.status, x.arrived_at IS NOT NULL, x.noshow_at IS NOT NULL, x.noshow_state IN ('lifted', 'kept')
			FROM meetup_people x JOIN community_profiles p ON p.customer_id = x.customer_id
			WHERE x.meetup_id=$1 AND p.handle=$2 FOR UPDATE OF x`, id, handle).Scan(&who, &status, &arrived, &noshow, &decided)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "MEETUP_PERSON", "they are not in this meetup")
		}
		if err != nil {
			return err
		}
		if status != "going" {
			return errNotGoing
		}
		// the platform read what they said and answered (HZ35): the mark is
		// not the host's to take back and make again, whether they were
		// ticked as arrived since or not (review bea0966 B46…B48-6)
		now := time.Now()
		if decided && (what == "noshow" || what == "clear") && m.noShowOpen(now) {
			return errNoShowDone
		}
		switch what {
		case "arrived":
			if !m.checkinOpen(now) {
				return errCheckinShut
			}
			if err := a.arrive(ctx, tx, id, who, "list"); err != nil {
				return err
			}
			if noshow {
				return meetupProbation(ctx, tx, mr, who)
			}
			return nil
		case "noshow":
			if !m.noShowOpen(now) {
				return errNoShowShut
			}
			if arrived {
				return Err(http.StatusConflict, "MEETUP_ARRIVED", "they checked in")
			}
			if noshow {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE meetup_people SET noshow_at=now(), noshow_state='', noshow_note='', noshow_said_at=NULL, updated_at=now()
				WHERE meetup_id=$1 AND customer_id=$2`, id, who); err != nil {
				return err
			}
			if err := tellMeetup(ctx, tx, id, nil, "meetup.noshow", "发起人标了你“没来”：%s。7 天内可以说明", "The host marked you as not there: %s. You may say why within 7 days", who); err != nil {
				return err
			}
			return meetupProbation(ctx, tx, mr, who)
		case "clear":
			switch {
			case noshow && m.noShowOpen(now):
				if _, err := tx.Exec(ctx, `UPDATE meetup_people SET noshow_at=NULL, noshow_state='', noshow_note='', noshow_said_at=NULL, updated_at=now()
					WHERE meetup_id=$1 AND customer_id=$2`, id, who); err != nil {
					return err
				}
				return meetupProbation(ctx, tx, mr, who)
			case arrived && m.checkinOpen(now):
				_, err := tx.Exec(ctx, `UPDATE meetup_people SET arrived_at=NULL, arrived_how='', updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, who)
				return err
			case noshow:
				return errNoShowShut
			case arrived:
				return errCheckinShut
			}
			return nil
		}
		return ErrValidation("arrived, noshow or clear")
	})
}

var errNoShowDone = Err(http.StatusConflict, "MEETUP_NOSHOW_DONE", "the platform answered already")

// noShowsSQL counts one's ($1) no-shows in so many days ($2), those the
// platform lifted not counted.
const noShowsSQL = `SELECT count(*) FROM meetup_people WHERE customer_id=$1 AND noshow_at > now() - make_interval(days => $2) AND noshow_state <> 'lifted'`

// meetupProbation: one marked 没来 so many times in so many days has their
// sign-ups wait for the hosts for a while after the last (HZ36); fewer
// again (taken back, lifted), no longer.
func meetupProbation(ctx context.Context, tx pgx.Tx, mr MeetupRules, customerID int64) error {
	var n int
	var last *time.Time
	if err := tx.QueryRow(ctx, `SELECT count(*), max(noshow_at) FROM meetup_people WHERE customer_id=$1
		AND noshow_at > now() - make_interval(days => $2) AND noshow_state <> 'lifted'`, customerID, mr.NoShowDays).Scan(&n, &last); err != nil {
		return err
	}
	if n >= mr.NoShowMax && last != nil {
		_, err := tx.Exec(ctx, `UPDATE community_profiles SET meetup_ask_until = $2::timestamptz + make_interval(days => $3) WHERE customer_id=$1`,
			customerID, *last, mr.AskDays)
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE community_profiles SET meetup_ask_until = NULL WHERE customer_id=$1 AND meetup_ask_until IS NOT NULL`, customerID)
	return err
}

// SayNoShow is the one marked 没来 saying why, once, within 7 days (HZ35):
// the platform reads it in the community desk.
func (a *App) SayNoShow(ctx context.Context, customerID, id int64, note string) error {
	note = strings.TrimSpace(note)
	if note == "" || utf8.RuneCountInString(note) > meetupNoShowNoteMax {
		return ErrValidation(fmt.Sprintf("say why in 1 to %d characters", meetupNoShowNoteMax))
	}
	tag, err := a.DB.Exec(ctx, `UPDATE meetup_people SET noshow_note=$3, noshow_said_at=now(), noshow_state='said', updated_at=now()
		WHERE meetup_id=$1 AND customer_id=$2 AND noshow_at IS NOT NULL AND noshow_state = '' AND noshow_at > now() - make_interval(days => $4)`,
		id, customerID, note, meetupNoShowSayDays)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return Err(http.StatusConflict, "MEETUP_NOSHOW_SAID", "nothing to say why for: said already, or 7 days went by")
	}
	return nil
}

// ---- the platform: what those marked 没来 said (HZ35) ----

// AdminNoShow is one marked 没来 who said why.
type AdminNoShow struct {
	MeetupID   int64      `json:"meetup_id"`
	Code       string     `json:"code"`
	Title      string     `json:"title"`
	StartsAt   time.Time  `json:"starts_at"`
	EndsAt     time.Time  `json:"ends_at"`
	TZ         string     `json:"tz"`
	CustomerID int64      `json:"customer_id"`
	Who        PostFace   `json:"who"`
	Host       PostFace   `json:"host"`
	NoShowAt   time.Time  `json:"noshow_at"`
	Note       string     `json:"note"`
	SaidAt     *time.Time `json:"said_at"`
	State      string     `json:"state"`
	// Count: their no-shows in the days the rules count
	Count int `json:"count"`
}

// AdminNoShows lists those who said why: waiting (said) first, oldest
// first; or the ones the platform answered (done).
func (a *App) AdminNoShows(ctx context.Context, tab string, offset int) ([]AdminNoShow, bool, error) {
	if offset < 0 || offset > 5000 {
		return nil, false, ErrValidation("offset out of range")
	}
	where, order := `x.noshow_state = 'said'`, `x.noshow_said_at, x.meetup_id, x.customer_id`
	if tab == "done" {
		where, order = `x.noshow_state IN ('kept', 'lifted')`, `x.updated_at DESC, x.meetup_id, x.customer_id`
	} else if tab != "" && tab != "said" {
		return nil, false, ErrValidation("said or done")
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, false, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.code, m.title, m.starts_at, m.ends_at, m.tz, x.customer_id, coalesce(m.customer_id, 0), coalesce(m.brand_id, 0),
			x.noshow_at, x.noshow_note, x.noshow_said_at, x.noshow_state
		FROM meetup_people x JOIN meetups m ON m.id = x.meetup_id WHERE `+where+` ORDER BY `+order+
		fmt.Sprintf(` LIMIT %d OFFSET %d`, meetupPageSize+1, offset))
	if err != nil {
		return nil, false, err
	}
	type one struct {
		AdminNoShow
		host, brand int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
		var o one
		return o, r.Scan(&o.MeetupID, &o.Code, &o.Title, &o.StartsAt, &o.EndsAt, &o.TZ, &o.CustomerID, &o.host, &o.brand, &o.NoShowAt, &o.Note, &o.SaidAt, &o.State)
	})
	if err != nil {
		return nil, false, err
	}
	more := len(list) > meetupPageSize
	if more {
		list = list[:meetupPageSize]
	}
	ids, brands := []int64{}, []int64{}
	for _, o := range list {
		ids = append(ids, o.CustomerID, o.host)
		if o.brand != 0 {
			brands = append(brands, o.brand)
		}
	}
	fs, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, false, err
	}
	// a store's: the brand that holds it (review d70f746 B47b-15)
	bs, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, false, err
	}
	out := make([]AdminNoShow, 0, len(list))
	for _, o := range list {
		r := o.AdminNoShow
		r.Who, r.Host = fs[o.CustomerID], fs[o.host]
		if o.brand != 0 {
			r.Host = bs[o.brand]
		}
		if err := a.DB.QueryRow(ctx, noShowsSQL, o.CustomerID, mr.NoShowDays).Scan(&r.Count); err != nil {
			return nil, false, err
		}
		out = append(out, r)
	}
	return out, more, nil
}

// DecideNoShow is the platform's answer to one who said why: lifted (not
// counted, their sign-ups wait no longer if it was the third) or kept.
func (a *App) DecideNoShow(ctx context.Context, actor AdminActor, meetupID, customerID int64, lift bool, note string) error {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > meetupNoteMax {
		return ErrValidation(fmt.Sprintf("a note is at most %d characters", meetupNoteMax))
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var state string
		err := tx.QueryRow(ctx, `SELECT noshow_state FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2 AND noshow_at IS NOT NULL FOR UPDATE`,
			meetupID, customerID).Scan(&state)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "MEETUP_NOSHOW", "no such 没来")
		}
		if err != nil {
			return err
		}
		if state != "said" {
			return errNoShowDone
		}
		to := "kept"
		if lift {
			to = "lifted"
		}
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET noshow_state=$3, updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`,
			meetupID, customerID, to); err != nil {
			return err
		}
		if lift {
			if err := meetupProbation(ctx, tx, mr, customerID); err != nil {
				return err
			}
			if err := tellMeetup(ctx, tx, meetupID, nil, "meetup.noshow_lifted", "平台看了你的说明，撤销了“没来”：%s",
				"The platform read what you said and took back 没来: %s", customerID); err != nil {
				return err
			}
		} else if err := tellMeetup(ctx, tx, meetupID, nil, "meetup.noshow_kept", "平台看了你的说明，“没来”保留：%s",
			"The platform read what you said; 没来 stays: %s", customerID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "meetup.noshow", "customer", customerID, map[string]any{"meetup_id": meetupID, "lift": lift, "note": note})
	})
}

// ---- 晒一晒 (HZ37) ----

// MeetupShotIn is a 晒一晒: pictures and a line; ToFeed sends it to the
// plaza's feed too, with the meetup's card, as a post of the day.
type MeetupShotIn struct {
	Body   string      `json:"body"`
	Photos []PostPhoto `json:"photos"`
	ToFeed bool        `json:"to_feed"`
	Lang   string      `json:"lang"`
	Anyway bool        `json:"anyway"`
}

// MeetupShot is one on its page.
type MeetupShot struct {
	PostID int64       `json:"post_id"`
	Face   PostFace    `json:"face"`
	Body   string      `json:"body"`
	Media  []PostMedia `json:"media"`
	At     time.Time   `json:"at"`
	// Status published, or pending / checking to its writer
	Status string `json:"status"`
	InFeed bool   `json:"in_feed,omitempty"`
	// Folded by the host: seen by them and its writer alone
	Folded bool `json:"folded,omitempty"`
	Mine   bool `json:"mine,omitempty"`
}

// shotsFrom: the host, or one who went (HZ71), within 30 days of its end.
func (m *meetupRow) shotsOpen(now time.Time) bool {
	return (m.Status == "done" || m.Status == "on" || m.Status == "open") && !now.Before(m.EndsAt) && now.Before(m.EndsAt.Add(meetupShotFor))
}

// mayShoot: the one looking may post a 晒一晒 of it now.
func (m *meetupRow) mayShoot(s *meetupSeen, now time.Time) bool {
	if !m.shotsOpen(now) || m.PostStatus == "removed" {
		return false
	}
	return s.host || s.role == "going" && (s.arrivedAt != nil || !m.Checkin && (s.noshowAt == nil || s.noshowState == "lifted"))
}

// ShootMeetup writes a 晒一晒 (HZ37): a post of the customer's about it,
// checked as posts are; in the feed when they said and the meetup is
// public, else on its page alone.
func (a *App) ShootMeetup(ctx context.Context, customerID, id int64, in MeetupShotIn, idemKey string) (*SavedPost, error) {
	in.Body = strings.TrimSpace(in.Body)
	if utf8.RuneCountInString(in.Body) > postBodyMax {
		return nil, ErrValidation(fmt.Sprintf("a post is at most %d characters", postBodyMax))
	}
	if len(in.Photos) == 0 || len(in.Photos) > postImagesMax {
		return nil, ErrValidation(fmt.Sprintf("add 1 to %d pictures", postImagesMax))
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	chk, err := a.checkText(ctx, in.Body, false)
	if err != nil {
		return nil, err
	}
	out := &SavedPost{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("meetup_shot:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		s, err := seesMeetup(ctx, tx, m, CardViewer{Kind: "customer", CustomerID: customerID}, "")
		if err != nil {
			return err
		}
		if !m.mayShoot(s, time.Now()) {
			return Err(http.StatusForbidden, "MEETUP_NO_SHOT", "those who went and its host post photos within 30 days of its end")
		}
		feed := in.ToFeed && m.Audience == "public" && m.PostStatus == "published"
		kind := "meetup"
		if feed {
			kind = "post"
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, kind, 0)
		if err != nil {
			return err
		}
		heldPlace := false
		if feed && m.PlazaID != 0 {
			pl, err := loadPlaza(ctx, tx, m.PlazaID)
			if err != nil {
				return err
			}
			if !pl.shown(rules) {
				return errPlazaClosedOut
			}
			pc, err := a.checkPlace(ctx, tx, rules, w, customerID, pl, "post", true)
			if err != nil {
				return err
			}
			heldPlace = pc.held
		}
		switch {
		case chk.Contact != "":
			return errContact(chk.Contact)
		case chk.Block:
			return errBlocked(chk.BlockRule)
		case chk.Rude && !in.Anyway:
			return errKindness
		}
		// so many of one meetup are one's, or one alone fills its page
		var mine int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM posts WHERE shot_of=$1 AND customer_id=$2 AND status <> 'deleted'`, m.ID, customerID).Scan(&mine); err != nil {
			return err
		}
		if mine >= meetupShotsMax {
			e := Err(http.StatusConflict, "MEETUP_SHOTS", fmt.Sprintf("%d posts of photos of one meetup at most", meetupShotsMax))
			e.Details = map[string]any{"max": meetupShotsMax}
			return e
		}
		media, _, err := readPhotos(ctx, tx, customerID, in.Photos)
		if err != nil {
			return err
		}
		src := ""
		switch {
		case chk.Held || chk.Rude:
			src = "words"
		case heldPlace:
			src = "strict"
		case w.level(rules) == "limited", w.posts < rules.NewHeld, w.heldNoOrder(rules):
			src = "prereview"
		}
		status := "published"
		switch {
		case src != "":
			status = "pending"
		case a.aiReviewOn(rules):
			status = "checking"
		}
		pt := LatLng{m.Lat, m.Lng}
		if m.PlaceKind == "private" {
			pt[0], pt[1] = a.blurPoint(fmt.Sprintf("meetup:%d", m.ID), pt[0], pt[1])
		}
		plaza := ""
		if feed {
			plaza = "in"
		}
		mediaJSON, _ := json.Marshal(media)
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, customer_id, body, lang, media, status, held, plaza_id, plaza, topic,
				tag_items, same_key, lat, lng, area, cards, shot_of)
			VALUES ('customer',$1,$2,$3,$4,$5,$6,nullif($7,0),$8,'meetup','[]','',$9,$10,left($11, 80),$12,$13) RETURNING id`,
			customerID, in.Body, in.Lang, mediaJSON, status, src != "", m.PlazaID, plaza, pt[0], pt[1], m.Area,
			cardsBody([]CardRef{{K: "meetup", ID: m.ID, N: m.Code}}), m.ID).Scan(&out.ID); err != nil {
			return err
		}
		out.Status = status
		if err := a.afterCustomerPost(ctx, tx, rules, out.ID, customerID, status, src, chk); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// FoldShot is the host folding a 晒一晒 on the page, or showing it again.
func (a *App) FoldShot(ctx context.Context, customerID, id, postID int64, folded bool) error {
	return a.foldShot(ctx, asCustomer(customerID), id, postID, folded)
}

func (a *App) foldShot(ctx context.Context, h meetupHost, id, postID int64, folded bool) error {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	if !h.hosts(m) {
		return errMeetupNotHost
	}
	tag, err := a.DB.Exec(ctx, `UPDATE posts SET shot_folded=$3 WHERE id=$2 AND shot_of=$1`, id, postID, folded)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errPostNotFound
	}
	return nil
}

// meetupShots are its 晒一晒, newest first: those out, and the one
// looking's own waiting ones; folded ones to the host and their writer.
func meetupShots(ctx context.Context, q Querier, id, viewer int64, host bool) ([]MeetupShot, error) {
	rows, err := q.Query(ctx, `SELECT p.id, p.customer_id, p.body, p.media, p.created_at, p.status, p.plaza = 'in', p.shot_folded
		FROM posts p WHERE p.shot_of=$1 AND p.author='customer'
			AND (p.status = 'published' OR p.customer_id = $2 AND p.status IN ('pending', 'checking'))
			AND (NOT p.shot_folded OR $3 OR p.customer_id = $2)
		ORDER BY p.created_at DESC, p.id DESC LIMIT `+fmt.Sprint(meetupShotsShown), id, viewer, host)
	if err != nil {
		return nil, err
	}
	type one struct {
		MeetupShot
		who   int64
		media []byte
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
		var o one
		return o, r.Scan(&o.PostID, &o.who, &o.Body, &o.media, &o.At, &o.Status, &o.InFeed, &o.Folded)
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i, o := range list {
		ids[i] = o.who
	}
	fs, err := customerFaces(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]MeetupShot, 0, len(list))
	for _, o := range list {
		s := o.MeetupShot
		s.Face, s.Mine, s.Media = fs[o.who], o.who == viewer && viewer != 0, []PostMedia{}
		_ = json.Unmarshal(o.media, &s.Media)
		out = append(out, s)
	}
	return out, nil
}
