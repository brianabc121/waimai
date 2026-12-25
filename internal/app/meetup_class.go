package app

// A store's meetup whose sign-ups are the seats of one of its classes
// (docs/MEETUP_DESIGN.md HZ50–HZ52, HZ65): signing up books a seat of the
// session as the store's page does (bookSeat), a service order at the
// class's price, paid at the desk after checking in as any class's
// (PayService); full, one waits on the class's waitlist, given an order
// when moved up; leaving gives the seat up as the guest would there. The
// seat's state is the sign-up's: a trigger on class_seats (migration
// 00384) moves the sign-up with the seat, whoever moved it. Nothing here
// works out money.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// joinClassMeetup signs a customer up to a class's meetup (HZ51): a seat of
// the session, or its waitlist when they said they would wait (In.Wait).
// The class first, then the meetup: as a seat given up locks them.
func (a *App) joinClassMeetup(ctx context.Context, customerID int64, m0 *meetupRow, in MeetupJoinIn) (*MeetupJoined, error) {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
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
		var phone, nickname, lang string
		if err := tx.QueryRow(ctx, `SELECT phone, coalesce(nickname, ''), lang FROM customers WHERE id=$1`, customerID).
			Scan(&phone, &nickname, &lang); err != nil {
			return err
		}
		b, err := readBranch(ctx, tx, m0.BranchID)
		if err != nil {
			return err
		}
		if !b.SellsServices() {
			return errClassNotOnline
		}
		if err := a.forCustomers(b, ""); err != nil {
			return err
		}
		if !b.takesOrders() {
			return errStoreClosed
		}
		// the guest, the session, then the meetup (bookSeat takes them again)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, bookingScope(b.ID, phone)); err != nil {
			return err
		}
		if _, err := lockClass(ctx, tx, b.ID, m0.ClassID); err != nil {
			return err
		}
		m, s, err := meetupFor(ctx, tx, customerID, m0.ID, in.Code)
		if err != nil {
			return err
		}
		if s.in() {
			out.Status = s.role
			return nil
		}
		if slices.Contains([]string{"declined", "removed"}, s.role) {
			return Err(http.StatusForbidden, "MEETUP_NOT_LET_IN", "its host did not let you in")
		}
		switch {
		case !m.live():
			return errMeetupOver
		case !m.StartsAt.After(time.Now()):
			return errMeetupStarted
		case !m.signing():
			return errMeetupClosed
		}
		br, err := loadBrand(ctx, tx, b.ID, m.BrandID)
		if err != nil {
			return err
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = nickname
		}
		if name == "" {
			name = "食客"
		}
		if len([]rune(name)) > 80 {
			return ErrValidation("enter a name of up to 80 characters")
		}
		var seat SeatResult
		if err := a.bookSeat(ctx, tx, b, br, m.ClassID, phone, SeatInput{CustomerName: name, Lang: lang, Waitlist: in.Wait}, &seat); err != nil {
			return err
		}
		status := "going"
		if seat.Status == SeatWaitlist {
			status = "wait"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO meetup_people (meetup_id, customer_id, status, plus, hidden, asked_at, updated_at, seat_id, no_group)
			VALUES ($1,$2,$3,0,$4,now(),now(),$5,$6)
			ON CONFLICT (meetup_id, customer_id) DO UPDATE SET status=$3, plus=0, answers=NULL, hidden=$4, asked_at=now(),
				late_leave=false, seat_id=$5, no_group=$6, updated_at=now()`, m.ID, customerID, status, in.Hidden, seat.SeatID, in.NoGroup); err != nil {
			return err
		}
		if err := recountMeetup(ctx, tx, m.ID); err != nil {
			return err
		}
		// a seat or a place on the waitlist is a sign-up: into its group, or
		// no time on them in it (HZ89; review d70f746 B47b-2)
		if err := a.meetupGroupSync(ctx, tx, m.ID, customerID); err != nil {
			return err
		}
		out.Status, out.Seat = status, &seat
		if status == "going" {
			return tellMeetup(ctx, tx, m.ID, nil, "meetup.joined", "报名成功：%s", "You are going: %s", customerID)
		}
		return nil
	})
	return out, err
}

// joinGate: one signing up has the community on and said they are old enough (HZ59).
func joinGate(mr MeetupRules, w *writerState) error {
	switch {
	case w.off:
		return errCommunityOff
	case !w.ageOK || w.ageMin < mr.AgeMin:
		return errMeetupGate(mr.AgeMin, "age")
	}
	return nil
}

// errMeetupGate is errGate with the age asked, which the page has them say.
func errMeetupGate(ageMin int, need ...string) *Error {
	e := errGate(need...)
	e.Details = map[string]any{"need": need, "age_min": ageMin}
	return e
}

// leaveClassMeetup gives the seat up as the guest would on the store's
// page (a late one after the store's cut, its order cancelled as any
// class's), or leaves the waitlist; the sign-up goes with the seat.
func (a *App) leaveClassMeetup(ctx context.Context, customerID int64, m0 *meetupRow) error {
	var seatID int64
	var status string
	var orderID *int64
	err := a.DB.QueryRow(ctx, `SELECT x.id, x.status, x.order_id FROM meetup_people p JOIN class_seats x ON x.id = p.seat_id
		WHERE p.meetup_id=$1 AND p.customer_id=$2 AND p.status IN ('going', 'wait')`, m0.ID, customerID).Scan(&seatID, &status, &orderID)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	switch status {
	case SeatBooked, SeatWaitlist:
	case SeatAttended:
		// the desk checked them in already: their seat is not given up from
		// here, and it said it was (review d70f746 B47b-22)
		return errMeetupClassHere
	default:
		return nil
	}
	b, err := readBranch(ctx, a.DB, m0.BranchID)
	if err != nil {
		return err
	}
	if !time.Now().Before(m0.StartsAt) {
		return errMeetupStarted
	}
	who := Actor{Type: "customer", ID: customerID}
	if status == SeatWaitlist {
		if err := a.leaveWait(ctx, b.ID, seatID, who); err != nil {
			return err
		}
		return a.classGroupSync(ctx, m0.ID)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, *orderID)
		if err != nil {
			return err
		}
		if !changeOpen(b, s) {
			return errChangeClosed
		}
		if err := a.cancelService(ctx, tx, s, SvcCancelled, "customer", "", who); err != nil {
			return err
		}
		if err := a.meetupGroupSync(ctx, tx, m0.ID, customerID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// classGroupSync brings a class's meetup's group in step with its seats: a
// seat moved anywhere (given up at the desk, moved up from the waitlist,
// the waitlist closed) moves the sign-up by the trigger, which marks it
// group_due; the meetups' clock does the rest (review d70f746 B47b-2).
func (a *App) classGroupSync(ctx context.Context, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := loadMeetup(ctx, tx, id, true); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE meetup_people SET group_due=false WHERE meetup_id=$1 AND group_due RETURNING customer_id`, id)
		if err != nil {
			return err
		}
		who, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		slices.Sort(who)
		return a.meetupGroupSync(ctx, tx, id, who...)
	})
}

// classMeetupArrived: a seat checked in at the desk is the sign-up checked
// in (HZ51), which gives the meetup's coupon (HZ47). A meetup the platform
// took down, or that was called off, is over although its class goes on.
func (a *App) classMeetupArrived(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var id, who int64
	err := tx.QueryRow(ctx, `SELECT p.meetup_id, p.customer_id FROM class_seats x JOIN meetup_people p ON p.seat_id = x.id
			JOIN meetups m ON m.id = p.meetup_id
		WHERE x.order_id=$1 AND p.status = 'going' AND m.status NOT IN ('cancelled', 'removed')`, orderID).Scan(&id, &who)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return a.arrive(ctx, tx, id, who, "class")
}

// classMeetupOff calls a class's meetup off with its session (HZ52): those
// in it hear the class is off as its seats do, and the meetup's people too.
func (a *App) classMeetupOff(ctx context.Context, tx pgx.Tx, sessionID int64, reason string) error {
	if reason == "" {
		reason = "课程取消了"
	}
	rows, err := tx.Query(ctx, `UPDATE meetups SET status='cancelled', end_why='host', end_note=left($2, 200), ended_at=now(), updated_at=now()
		WHERE class_id=$1 AND status IN ('open', 'on') RETURNING id`, sessionID, reason)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := a.meetupGroupOff(ctx, tx, id, false); err != nil {
			return err
		}
		if err := tellMeetup(ctx, tx, id, []string{"interested"}, "meetup.cancelled", "活动取消了：%s", "The meetup was called off: %s"); err != nil {
			return err
		}
	}
	return nil
}

// classMeetupSeats: a class's meetup takes as many as its session's online seats.
func classMeetupSeats(ctx context.Context, tx pgx.Tx, sessionID int64, online int) error {
	_, err := tx.Exec(ctx, `UPDATE meetups SET max_people = least(greatest($2, 3), 500), updated_at=now()
		WHERE class_id=$1 AND status IN ('open', 'on')`, sessionID, online)
	return err
}
