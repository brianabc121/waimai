package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72 batch 5 (pages): the small server parts the pages needed.

// F02-19, F02-38: a number asked for again with the same Idempotency-Key
// (the guest's answer was lost, the desk's print pressed twice) is the number
// given then, not a second one in the line.
func TestReviewB5fQueueTakeOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	_, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "Q4", Active: true, Seats: 4})
	noErr(t, err)
	set, err := a.QueueSettings(ctx, s.branchID)
	noErr(t, err)
	set.Restaurant = true
	_, err = a.SaveQueueSettings(ctx, s.branchID, set, s.staff)
	noErr(t, err)

	guest := app.Actor{Type: "customer"}
	first, err := a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 2, Source: "qr", Client: "c-once", Key: "take-1"}, guest)
	noErr(t, err)
	again, err := a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 2, Source: "qr", Client: "c-once", Key: "take-1"}, guest)
	noErr(t, err)
	if again.ID != first.ID || again.Number != first.Number || again.Token != first.Token {
		t.Fatalf("the same key took another number: %s then %s", first.Number, again.Number)
	}
	// the desk's paper numbers: each press without the key is a new number,
	// the same press sent again is not
	desk := s.staff
	p1, err := a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 3, Source: "paper", Key: "print-1"}, desk)
	noErr(t, err)
	p1b, err := a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 3, Source: "paper", Key: "print-1"}, desk)
	noErr(t, err)
	p2, err := a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 3, Source: "paper", Key: "print-2"}, desk)
	noErr(t, err)
	if p1b.ID != p1.ID || p2.ID == p1.ID {
		t.Fatalf("paper numbers: %s, again %s, next %s", p1.Number, p1b.Number, p2.Number)
	}
	// the same key with other answers is refused, not handed someone else's number
	_, err = a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 4, Source: "paper", Key: "print-1"}, desk)
	if err == nil {
		t.Fatal("a key used for 3 people took a number for 4")
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM queue_tickets WHERE branch_id=$1`, s.branchID).Scan(&n))
	if n != 3 {
		t.Fatalf("numbers in the line: %d, want 3", n)
	}
}

// F02-13: the log says which of the store's days it lists, for the page's
// arrows to step from.
func TestReviewB5fQueueLogDay(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='Asia/Shanghai' WHERE id=$1`, s.branchID)
	noErr(t, err)
	day, _, err := a.QueueLogDay(ctx, s.branchID, "")
	noErr(t, err)
	if _, err := time.Parse("2006-01-02", day); err != nil {
		t.Fatalf("today's log says %q", day)
	}
	day, _, err = a.QueueLogDay(ctx, s.branchID, "2026-12-13")
	noErr(t, err)
	if day != "2026-12-13" {
		t.Fatalf("the 13th's log says %q", day)
	}
	_, _, err = a.QueueLogDay(ctx, s.branchID, "13/12/2026")
	wantCode(t, err, "VALIDATION")
}

// F03-14: the bill summary says the store's time zone, as the order list does.
// F02-37: members and their orders carry it too, for their times.
func TestReviewB5fTimezones(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='Asia/Bangkok' WHERE id=$1`, s.branchID)
	noErr(t, err)
	sum, err := a.BillSummary(ctx, s.branchID, nil, "2026-12-01", "2026-12-15")
	noErr(t, err)
	if sum.Timezone != "Asia/Bangkok" {
		t.Fatalf("summary time zone %q", sum.Timezone)
	}
	_, err = a.SaveMember(ctx, s.branchID, 0, 0, app.MemberInput{No: 1, Phone: "+66 81 555 0101", Source: "wechat"})
	noErr(t, err)
	l, err := a.ListMembers(ctx, app.MemberFilter{BranchID: s.branchID})
	noErr(t, err)
	if len(l.Items) == 0 || l.Items[0].Timezone != "Asia/Bangkok" {
		t.Fatalf("members: %+v", l.Items)
	}
}
