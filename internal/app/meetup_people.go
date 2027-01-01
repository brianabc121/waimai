package app

// Signing up to a meetup (HZ15–HZ20): going, waiting for its host, waiting
// for a place, interested; leaving, the waiting list moving up, the host
// letting people in or not.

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

// MeetupJoinIn is a sign-up: the link's code for a meetup only for those
// with it, friends brought, answers to its host's questions, kept off its list.
type MeetupJoinIn struct {
	Code    string   `json:"code"`
	Plus    int      `json:"plus"`
	Answers []string `json:"answers"`
	Hidden  bool     `json:"hidden"`
	// NoGroup: unticked “进活动群” (HZ40)
	NoGroup bool `json:"no_group"`
	// a class's (HZ51): the name the seat is booked in (their community
	// name when none), Wait on its waitlist when it is full. A meetup's
	// page is the platform's: its seats are the mall's bookings
	Name string `json:"name"`
	Wait bool   `json:"wait"`
}

// MeetupJoined is where the sign-up stands: going, pending (the host
// decides), wait (for a place).
type MeetupJoined struct {
	Status string `json:"status"`
	// Seat: a class's seat, booked (with its order) or waiting (HZ51)
	Seat *SeatResult `json:"seat,omitempty"`
}

// meetupAnswers are one's answers to a meetup's questions, each with its
// question as it was asked, sealed together.
type meetupAnswers struct {
	Asked   []string `json:"q"`
	Answers []string `json:"a"`
}

func answersWhat(meetupID, customerID int64) string {
	return fmt.Sprintf("meetup_people.answers:%d:%d", meetupID, customerID)
}

// recountMeetup counts who goes (its host, those going and their friends)
// and who is interested.
func recountMeetup(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE meetups m SET
			going = CASE m.host_kind WHEN 'customer' THEN 1 ELSE 0 END
				+ coalesce((SELECT sum(1 + x.plus) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'going'), 0),
			interested = (SELECT count(*) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'interested'),
			updated_at = now()
		WHERE m.id = $1`, id)
	return err
}

// meetupFor loads a meetup for one signing up: locked, seen by them, its
// sign-ups open.
func meetupFor(ctx context.Context, tx pgx.Tx, customerID, id int64, code string) (*meetupRow, *meetupSeen, error) {
	m, err := loadMeetup(ctx, tx, id, true)
	if err != nil {
		return nil, nil, err
	}
	s, err := seesMeetup(ctx, tx, m, CardViewer{Kind: "customer", CustomerID: customerID}, strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return nil, nil, err
	}
	if !s.ok {
		if m.Audience == "groups" && m.PostStatus == "published" {
			return nil, nil, errMeetupGroups
		}
		return nil, nil, errMeetupNotFound
	}
	return m, s, nil
}

var errMeetupNotLetIn = Err(http.StatusForbidden, "MEETUP_NOT_LET_IN", "its host did not let you in")

// notLetIn: its host said no to them or took them off; or one of the two
// blocked the other since. One who was in it once still sees it to the end
// (seesMeetup), but does not come in again: a private place's address is for
// those its host lets in (HZ58).
func notLetIn(ctx context.Context, q Querier, m *meetupRow, s *meetupSeen, customerID int64) (bool, error) {
	if s.role == "declined" || s.role == "removed" {
		return true, nil
	}
	if m.HostKind != "customer" {
		return false, nil
	}
	return blockedEither(ctx, q, m.CustomerID, customerID)
}

// JoinMeetup signs the customer up (HZ15, HZ16): going while there is room,
// else waiting for a place (HZ19); waiting for its host when it asks for
// that, or when they signed up to many in an hour (HZ63).
func (a *App) JoinMeetup(ctx context.Context, customerID, id int64, in MeetupJoinIn) (*MeetupJoined, error) {
	// a class's: a seat of its session (meetup_class.go)
	if m, err := loadMeetup(ctx, a.DB, id, false); err != nil {
		return nil, err
	} else if m.ClassID != 0 {
		return a.joinClassMeetup(ctx, customerID, m, in)
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	answers := []string{}
	for _, x := range in.Answers {
		x = strings.TrimSpace(x)
		if utf8.RuneCountInString(x) > meetupAnswerMax {
			return nil, ErrValidation(fmt.Sprintf("an answer is %d characters at most", meetupAnswerMax))
		}
		answers = append(answers, x)
	}
	out := &MeetupJoined{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		w, err := a.writer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if err := joinGate(mr, w); err != nil {
			return err
		}
		m, s, err := meetupFor(ctx, tx, customerID, id, in.Code)
		if err != nil {
			return err
		}
		if s.host {
			return Err(http.StatusConflict, "MEETUP_HOST", "you host it")
		}
		if s.in() {
			out.Status = s.role
			return nil
		}
		if no, err := notLetIn(ctx, tx, m, s, customerID); err != nil {
			return err
		} else if no {
			return errMeetupNotLetIn
		}
		if !m.live() {
			return errMeetupOver
		}
		if !m.StartsAt.After(time.Now()) {
			return errMeetupStarted
		}
		if !m.signing() {
			return errMeetupClosed
		}
		if in.Plus < 0 || in.Plus > m.PlusMax {
			return ErrValidation(fmt.Sprintf("bring %d friends at most", m.PlusMax))
		}
		if len(answers) > len(m.Questions) {
			answers = answers[:len(m.Questions)]
		}
		for i := range m.Questions {
			if i >= len(answers) || answers[i] == "" {
				return Err(http.StatusUnprocessableEntity, "MEETUP_ANSWERS", "answer its host's questions")
			}
		}
		// many sign-ups in an hour: the host says for the next (HZ63)
		var lastHour int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM meetup_people WHERE customer_id=$1 AND status IN ('going', 'pending', 'wait')
			AND asked_at > now() - interval '1 hour'`, customerID).Scan(&lastHour); err != nil {
			return err
		}
		// missed many lately: the host says too (HZ36)
		var probation bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT meetup_ask_until > now() FROM community_profiles WHERE customer_id=$1), false)`,
			customerID).Scan(&probation); err != nil {
			return err
		}
		// asked of them, whatever the meetup asks of others: kept on their
		// sign-up, for a place that comes free (fillPlaces)
		mustAsk := lastHour >= mr.JoinsHour || probation
		ask := m.Approve || mustAsk
		// those waiting who fit the room there is have it first; a group it
		// cannot take whole is passed over (HZ19), so one waiting does not
		// keep a place empty (review d70f746 B47a-19)
		if err := a.fillPlaces(ctx, tx, m.ID); err != nil {
			return err
		}
		var pendingNeed int
		if err := tx.QueryRow(ctx, `SELECT m.going, coalesce((SELECT sum(1 + x.plus) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'pending'), 0)
			FROM meetups m WHERE m.id=$1`, m.ID).Scan(&m.Going, &pendingNeed); err != nil {
			return err
		}
		need := 1 + in.Plus
		status := "going"
		switch {
		case m.Going+need > m.MaxPeople || ask && m.Going+pendingNeed+need > m.MaxPeople:
			status = "wait"
		case ask:
			status = "pending"
		}
		var sealed []byte
		if len(answers) > 0 {
			if sealed, err = a.sealJSON(ctx, "form", answersWhat(m.ID, customerID), meetupAnswers{Asked: m.Questions, Answers: answers}); err != nil {
				return err
			}
		}
		// one signing up after a move signed up for it as it is now: nothing to ask them (HZ20)
		var movedOK *bool
		if m.Moves > 0 {
			movedOK = new(bool)
			*movedOK = true
		}
		// their own check-in code (HZ34), kept when they sign up again
		pass, err := meetupPass(ctx, tx, m.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO meetup_people (meetup_id, customer_id, status, plus, answers, hidden, asked_at, updated_at, moved_ok, pass, no_group, must_ask)
			VALUES ($1,$2,$3,$4,$5,$6,now(),now(),$7,nullif($8,''),$9,$10)
			ON CONFLICT (meetup_id, customer_id) DO UPDATE SET status=$3, plus=$4, answers=$5, hidden=$6, asked_at=now(),
				late_leave=false, moved_ok=$7, pass=coalesce(meetup_people.pass, EXCLUDED.pass), no_group=$9, must_ask=$10, updated_at=now()`,
			m.ID, customerID, status, in.Plus, sealed, in.Hidden, movedOK, pass, in.NoGroup, mustAsk); err != nil {
			return err
		}
		if err := recountMeetup(ctx, tx, m.ID); err != nil {
			return err
		}
		out.Status = status
		// in its group already, signed up now: no time on them any more,
		// going, asked for or waiting (HZ82; review d70f746 B47a-23)
		if err := a.meetupGroupSync(ctx, tx, m.ID, customerID); err != nil {
			return err
		}
		switch status {
		case "going":
			if err := tellMeetup(ctx, tx, m.ID, nil, "meetup.joined", "报名成功：%s", "You are going: %s", customerID); err != nil {
				return err
			}
			return fewLeft(ctx, tx, m.ID)
		case "pending":
			return tellMeetup(ctx, tx, m.ID, nil, "meetup.ask", "有人申请报名：%s", "Someone asks to join: %s", m.CustomerID)
		}
		return nil
	})
	return out, err
}

// fewLeft tells those interested, once, that only a few places are left (HZ23).
func fewLeft(ctx context.Context, tx pgx.Tx, id int64) error {
	tag, err := tx.Exec(ctx, `UPDATE meetups SET told = array_append(told, 'few')
		WHERE id=$1 AND max_people - going BETWEEN 1 AND 3 AND NOT ('few' = ANY(told)) AND closes_at > now()`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return tellMeetup(ctx, tx, id, []string{"interested"}, "meetup.few", "只剩几个名额了：%s", "A few places left: %s")
}

// InterestMeetup marks the meetup "感兴趣", or takes the mark off (HZ15).
func (a *App) InterestMeetup(ctx context.Context, customerID, id int64, code string, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := communityProfile(ctx, tx, customerID); err != nil {
			return err
		}
		m, s, err := meetupFor(ctx, tx, customerID, id, code)
		if err != nil {
			return err
		}
		switch {
		case s.host, s.in():
			return nil
		case !on:
			if s.role == "interested" {
				// one who had signed up and left is that again: the late leave
				// stays on the host's list (HZ18; review d70f746 B47a-36)
				if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status='left', updated_at=now()
					WHERE meetup_id=$1 AND customer_id=$2 AND late_leave`, m.ID, customerID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2 AND status='interested'`, m.ID, customerID); err != nil {
					return err
				}
			}
		case !m.live():
			return errMeetupOver
		case s.role == "declined" || s.role == "removed":
			return nil
		default:
			if _, err := tx.Exec(ctx, `INSERT INTO meetup_people (meetup_id, customer_id, status) VALUES ($1,$2,'interested')
				ON CONFLICT (meetup_id, customer_id) DO UPDATE SET status='interested', plus=0, answers=NULL, updated_at=now()`, m.ID, customerID); err != nil {
				return err
			}
		}
		return recountMeetup(ctx, tx, m.ID)
	})
}

// LeaveMeetup is leaving before it starts (HZ18): after its deadline, or
// within two hours of its start, it is a late one; the place goes to the
// first waiting (HZ19).
func (a *App) LeaveMeetup(ctx context.Context, customerID, id int64) error {
	// a class's: the seat is given up (meetup_class.go)
	if m, err := loadMeetup(ctx, a.DB, id, false); err != nil {
		return err
	} else if m.ClassID != 0 {
		return a.leaveClassMeetup(ctx, customerID, m)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		var status string
		var movedOK *bool
		err = tx.QueryRow(ctx, `SELECT status, moved_ok FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2 FOR UPDATE`, id, customerID).Scan(&status, &movedOK)
		if isNoRows(err) || err == nil && !slices.Contains([]string{"going", "pending", "wait"}, status) {
			return nil
		}
		if err != nil {
			return err
		}
		if !m.StartsAt.After(time.Now()) {
			return errMeetupStarted
		}
		// after its deadline or near its start it is a late one, unless it is
		// the answer to its moving (HZ20)
		answering := status == "going" && m.Moves > 0 && movedOK == nil
		late := status == "going" && !answering && (!m.ClosesAt.After(time.Now()) || time.Until(m.StartsAt) < meetupLeaveLate)
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status='left', late_leave=$3, moved_ok=CASE WHEN $4 THEN false ELSE moved_ok END,
			updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, customerID, late, answering); err != nil {
			return err
		}
		if err := recountMeetup(ctx, tx, id); err != nil {
			return err
		}
		if err := a.meetupGroupSync(ctx, tx, id, customerID); err != nil {
			return err
		}
		return a.fillPlaces(ctx, tx, id)
	})
}

// AnswerMove is the answer to "活动改了，还去吗？" (HZ20): stay, or leave
// with no late mark. Leaving is LeaveMeetup's: it knows who was asked and
// did not answer yet, so one never asked, or who said yes, leaves as anyone
// does (review d70f746 B47a-16), and a class's seat goes with them (B47a-17).
func (a *App) AnswerMove(ctx context.Context, customerID, id int64, stay bool) error {
	if !stay {
		return a.LeaveMeetup(ctx, customerID, id)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if !m.live() || !m.StartsAt.After(time.Now()) {
			return errMeetupStarted
		}
		_, err = tx.Exec(ctx, `UPDATE meetup_people SET moved_ok=true, updated_at=now() WHERE meetup_id=$1 AND customer_id=$2 AND status='going'`, id, customerID)
		return err
	})
}

// leaveAllMeetups takes one whose account closes out of the meetups still
// to start (CloseAccount): their places go to those waiting, whom the host
// could not have given them, a closed account being nobody's to take off
// (review d70f746 B47a-21). Not late: nobody is there to be told.
func (a *App) leaveAllMeetups(ctx context.Context, tx pgx.Tx, customerID int64) error {
	rows, err := tx.Query(ctx, `SELECT x.meetup_id FROM meetup_people x JOIN meetups m ON m.id = x.meetup_id
		WHERE x.customer_id=$1 AND x.status IN ('going', 'pending', 'wait', 'interested') AND m.status IN ('open', 'on') AND m.starts_at > now()
		ORDER BY x.meetup_id`, customerID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		// a class's: waiting for a seat they have no order; one with a seat
		// has, and their account does not close before it is done
		if _, err := tx.Exec(ctx, `UPDATE class_seats SET status='cancelled', changed_at=now()
			WHERE status='waitlist' AND id = (SELECT seat_id FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2)`, id, customerID); err != nil {
			return err
		}
		if _, err := loadMeetup(ctx, tx, id, true); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2 AND status='interested'`, id, customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status='left', answers=NULL, updated_at=now()
			WHERE meetup_id=$1 AND customer_id=$2 AND status IN ('going', 'pending', 'wait')`, id, customerID); err != nil {
			return err
		}
		if err := recountMeetup(ctx, tx, id); err != nil {
			return err
		}
		if err := a.meetupGroupSync(ctx, tx, id, customerID); err != nil {
			return err
		}
		if err := a.fillPlaces(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// fillPlaces moves the waiting up into the room there is (HZ19), first
// come first: a group the room cannot take whole is passed over for the
// next. Asked for the host's yes, they wait for it then: where the meetup
// asks it of all, or of one who missed many or signed up to many (must_ask,
// HZ36, HZ63; review d70f746 B47a-20). A class's line is its waitlist's.
func (a *App) fillPlaces(ctx context.Context, tx pgx.Tx, id int64) error {
	m, err := loadMeetup(ctx, tx, id, false)
	if err != nil {
		return err
	}
	if !m.live() || m.ClassID != 0 || !m.ClosesAt.After(time.Now()) {
		return nil
	}
	var pendingNeed int
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(1 + plus), 0) FROM meetup_people WHERE meetup_id=$1 AND status='pending'`, id).Scan(&pendingNeed); err != nil {
		return err
	}
	room := m.MaxPeople - m.Going - pendingNeed
	if room <= 0 {
		return nil
	}
	// one its host blocked while they waited, or who blocked its host, waits on
	rows, err := tx.Query(ctx, `SELECT x.customer_id, x.plus, x.must_ask FROM meetup_people x WHERE x.meetup_id=$1 AND x.status='wait'
			AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = x.customer_id AND k.blocked_id = $2)
				OR (k.customer_id = $2 AND k.blocked_id = x.customer_id))
		ORDER BY x.asked_at, x.customer_id`, id, m.CustomerID)
	if err != nil {
		return err
	}
	type one struct {
		id   int64
		plus int
		ask  bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
		var o one
		return o, r.Scan(&o.id, &o.plus, &o.ask)
	})
	if err != nil {
		return err
	}
	moved, asks := false, false
	var in []int64
	for _, o := range list {
		if 1+o.plus > room {
			continue
		}
		room -= 1 + o.plus
		to := "going"
		if m.Approve || o.ask {
			to, asks = "pending", true
		}
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status=$3, updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, o.id, to); err != nil {
			return err
		}
		if to == "going" {
			if err := tellMeetup(ctx, tx, id, nil, "meetup.in", "候补补上了：%s", "A place came free for you: %s", o.id); err != nil {
				return err
			}
			in = append(in, o.id)
		}
		moved = true
		if room <= 0 {
			break
		}
	}
	if !moved {
		return nil
	}
	if err := recountMeetup(ctx, tx, id); err != nil {
		return err
	}
	if asks {
		if err := tellMeetup(ctx, tx, id, nil, "meetup.ask", "有人申请报名：%s", "Someone asks to join: %s", m.CustomerID); err != nil {
			return err
		}
	}
	return a.meetupGroupSync(ctx, tx, id, in...)
}

// ---- the host's list ----

// MeetupPerson is one in a meetup, as its host sees them (HZ17).
type MeetupPerson struct {
	PostFace
	Status string `json:"status"`
	Plus   int    `json:"plus"`
	// Asked: the questions they answered, as they were asked then: the host
	// may have changed them since (review d70f746 F20-19)
	Asked     []string  `json:"asked"`
	Answers   []string  `json:"answers"`
	Hidden    bool      `json:"hidden"`
	AskedAt   time.Time `json:"asked_at"`
	LateLeave bool      `json:"late_leave,omitempty"`
	MovedOK   *bool     `json:"moved_ok,omitempty"`
	// the day and after (HZ34, HZ35): here (how: scan, pass, list), marked 没来
	ArrivedAt  *time.Time `json:"arrived_at,omitempty"`
	ArrivedHow string     `json:"arrived_how,omitempty"`
	NoShowAt   *time.Time `json:"noshow_at,omitempty"`
	// NoShowDone: the platform answered what they said of it: the mark is
	// its business now, the host neither takes it back nor makes it again
	NoShowDone bool `json:"noshow_done,omitempty"`
	// NoShows: one waiting for the host who missed so many lately (HZ36),
	// shown to the host there alone
	NoShows int `json:"noshows,omitempty"`
}

// MeetupPeople is its host's list: going, waiting for them, waiting for a
// place, and those who left or were not let in.
func (a *App) MeetupPeople(ctx context.Context, customerID, id int64) ([]MeetupPerson, error) {
	return a.meetupPeople(ctx, asCustomer(customerID), id)
}

func (a *App) meetupPeople(ctx context.Context, h meetupHost, id int64) ([]MeetupPerson, error) {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if !h.hosts(m) {
		return nil, errMeetupNotHost
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	// one who left late and is interested now is still one who left late
	rows, err := a.DB.Query(ctx, `SELECT customer_id, status, plus, answers, hidden, asked_at, late_leave, moved_ok, arrived_at, arrived_how, noshow_at,
			noshow_state IN ('kept', 'lifted')
		FROM (SELECT customer_id, CASE WHEN status='interested' THEN 'left' ELSE status END AS status, plus, answers, hidden, asked_at, late_leave,
				moved_ok, arrived_at, arrived_how, noshow_at, noshow_state
			FROM meetup_people WHERE meetup_id=$1 AND (status <> 'interested' OR late_leave)) x
		ORDER BY array_position(ARRAY['pending', 'going', 'wait', 'left', 'declined', 'removed', 'missed'], status), asked_at, customer_id`, id)
	if err != nil {
		return nil, err
	}
	type one struct {
		MeetupPerson
		id     int64
		sealed []byte
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
		var o one
		return o, r.Scan(&o.id, &o.Status, &o.Plus, &o.sealed, &o.Hidden, &o.AskedAt, &o.LateLeave, &o.MovedOK, &o.ArrivedAt, &o.ArrivedHow, &o.NoShowAt, &o.NoShowDone)
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i, o := range list {
		ids[i] = o.id
	}
	fs, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	out := make([]MeetupPerson, 0, len(list))
	for _, o := range list {
		p := o.MeetupPerson
		p.PostFace, p.Asked, p.Answers = fs[o.id], []string{}, []string{}
		if p.Status == "pending" {
			if err := a.DB.QueryRow(ctx, noShowsSQL, o.id, mr.NoShowDays).Scan(&p.NoShows); err != nil {
				return nil, err
			}
		}
		if o.sealed != nil {
			var s meetupAnswers
			if err := a.openJSON(ctx, answersWhat(id, o.id), o.sealed, &s); err != nil && !sealUnreadable(err) {
				return nil, err
			}
			if len(s.Asked) == len(s.Answers) && len(s.Answers) > 0 {
				p.Asked, p.Answers = s.Asked, s.Answers
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// MeetupDecide is its host letting one in (approve), not (decline, said
// without a reason, HZ23), or taking one off the list (remove).
func (a *App) MeetupDecide(ctx context.Context, customerID, id int64, handle, what string) error {
	return a.meetupDecide(ctx, asCustomer(customerID), id, handle, what)
}

func (a *App) meetupDecide(ctx context.Context, h meetupHost, id int64, handle, what string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostMeetup(ctx, tx, h, id)
		if err != nil {
			return err
		}
		// a class's seats are the class's: given up or cancelled at the desk (HZ51)
		if m.ClassID != 0 {
			return errMeetupClassDesk
		}
		var who int64
		var status string
		var plus int
		err = tx.QueryRow(ctx, `SELECT x.customer_id, x.status, x.plus FROM meetup_people x JOIN community_profiles p ON p.customer_id = x.customer_id
			WHERE x.meetup_id=$1 AND p.handle=$2 FOR UPDATE OF x`, id, handle).Scan(&who, &status, &plus)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "MEETUP_PERSON", "they are not in this meetup")
		}
		if err != nil {
			return err
		}
		switch what {
		case "approve":
			if status != "pending" {
				return nil
			}
			if m.Going+1+plus > m.MaxPeople {
				return Err(http.StatusConflict, "MEETUP_FULL", "it is full; take more people first")
			}
			if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status='going', updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, who); err != nil {
				return err
			}
			if err := recountMeetup(ctx, tx, id); err != nil {
				return err
			}
			if err := tellMeetup(ctx, tx, id, nil, "meetup.approved", "发起人同意了你的报名：%s", "You are in: %s", who); err != nil {
				return err
			}
			if err := a.meetupGroupSync(ctx, tx, id, who); err != nil {
				return err
			}
			return fewLeft(ctx, tx, id)
		case "decline":
			if status != "pending" && status != "wait" {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status='declined', by_clock=false, updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, who); err != nil {
				return err
			}
			// out of its group with it (HZ82)
			if err := a.meetupGroupSync(ctx, tx, id, who); err != nil {
				return err
			}
			if err := tellMeetup(ctx, tx, id, nil, "meetup.declined", "报名没有通过：%s", "Your sign-up was not taken: %s", who); err != nil {
				return err
			}
			// the place held for them goes to the first waiting (review
			// d70f746 B47a-18)
			return a.fillPlaces(ctx, tx, id)
		case "remove":
			if status != "going" {
				return nil
			}
			if !m.StartsAt.After(time.Now()) {
				return errMeetupStarted
			}
			if _, err := tx.Exec(ctx, `UPDATE meetup_people SET status='removed', updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, who); err != nil {
				return err
			}
			if err := recountMeetup(ctx, tx, id); err != nil {
				return err
			}
			if err := tellMeetup(ctx, tx, id, nil, "meetup.removed_you", "发起人把你移出了活动：%s", "The host took you off: %s", who); err != nil {
				return err
			}
			if err := a.meetupGroupSync(ctx, tx, id, who); err != nil {
				return err
			}
			return a.fillPlaces(ctx, tx, id)
		}
		return ErrValidation("approve, decline or remove")
	})
}

// SetMeetupHidden is "不在名单上显示我" (HZ17) for one in it.
func (a *App) SetMeetupHidden(ctx context.Context, customerID, id int64, hidden bool) error {
	_, err := a.DB.Exec(ctx, `UPDATE meetup_people SET hidden=$3, updated_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, customerID, hidden)
	return err
}
