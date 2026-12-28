package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// Review bea0966, batch 8: meetups, their groups and the levels
// (docs/MEETUP_DESIGN.md, docs/MEETUP_GROUP_DESIGN.md, docs/LEVEL_DESIGN.md).

// B46…B48-2: house numbers, a postal code and a price on the next line are
// no phone number; a number to call is one still, wherever it is written.
func TestR13MeetupAddressIsNoNumber(t *testing.T) {
	need(t)
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 50, 50 })
	host := meetupHost(t)
	for name, mod := range map[string]func(*app.MeetupIn){
		"a range of house numbers":        func(in *app.MeetupIn) { in.PlaceName = "1234-1236 Pasong Tamo" },
		"a postal code, then the price":   func(in *app.MeetupIn) { in.PlaceName, in.FeeText = "Makati 1226", "200 pesos" },
		"a year, then a house number":     func(in *app.MeetupIn) { in.Intro, in.PlaceName = "一起跨年 2026", "1234 Ayala Ave" },
		"the line of a public place":      func(in *app.MeetupIn) { in.PlaceLine = "1234-1236 Pasong Tamo, Makati 1226" },
		"a range in Chinese with a price": func(in *app.MeetupIn) { in.PlaceName, in.FeeText = "帕松塔莫街 1234-1236 号", "约 200" },
	} {
		if _, err := c.start(t, host, mod); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, mod := range map[string]func(*app.MeetupIn){
		"in the place's name": func(in *app.MeetupIn) { in.PlaceName = "球馆 0917 123 4567" },
		"in the line":         func(in *app.MeetupIn) { in.PlaceLine = "到了打 0917-123-4567" },
		"in the price":        func(in *app.MeetupIn) { in.FeeText = "200，问 09171234567" },
		"in the introduction": func(in *app.MeetupIn) { in.Intro = "想来的联系 +63 917 123 4567" },
	} {
		if _, err := c.start(t, host, mod); err == nil {
			t.Errorf("a number to call %s went out", name)
		} else {
			wantCode(t, err, "CONTACT_FOUND")
		}
	}
}

// B46…B48-3: closed by the platform and given back, a meetup's group has
// all it had: those who wait for the host's yes or for a place as well.
func TestR13MeetupGroupBackWithAll(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	on, off := true, false
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group, in.GroupAsk, in.Approve, in.MaxPeople = &on, &off, true, 3 })
	noErr(t, err)
	going, waits, asks, only := old(t), old(t), old(t), old(t)
	var gid int64
	for _, who := range []int64{going, waits, asks, only} {
		j, err := a.JoinMeetupGroup(ctx, who, m.ID, app.MeetupGroupIn{})
		noErr(t, err)
		gid = j.GroupID
	}
	for _, who := range []int64{going, waits, asks} {
		_, err := a.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	noErr(t, a.MeetupDecide(ctx, host, m.ID, handleOf(t, going), "approve"))
	tamper(t, `UPDATE meetup_people SET status = 'wait' WHERE meetup_id=$1 AND customer_id=$2`, m.ID, waits)
	all := map[string]int64{"the host": host, "one going": going, "one waiting for a place": waits, "one waiting for a yes": asks, "one not signed up": only}
	for name, who := range all {
		if !inGroup(t, gid, who) {
			t.Fatalf("%s is in it", name)
		}
	}
	admin := adminActor(t)
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "看错了"}))
	noErr(t, a.ActOnOwnGroup(ctx, admin, gid, app.AdminOwnAction{Action: "restore"}))
	for name, who := range all {
		if !inGroup(t, gid, who) {
			t.Errorf("given back: %s is not in it", name)
		}
	}
}

// B46…B48-4: sign-ups the hosts never answered, declined by the clock, are
// no "let go by the host": the next group is come into as before.
func TestR13DeclinedByTheClock(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	on, off := true, false
	ann := old(t)
	start := func(approve bool) *app.SavedMeetup {
		t.Helper()
		m, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) { in.Group, in.GroupAsk, in.Approve = &on, &off, approve })
		noErr(t, err)
		return m
	}
	for range 3 {
		m := start(true)
		_, err := a.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
		noErr(t, err)
		_, err = a.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		tamper(t, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
	}
	_, err := a.RunMeetupClock(ctx)
	noErr(t, err)
	var declined, removed int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM meetup_people WHERE customer_id=$1 AND status='declined'),
		(SELECT count(*) FROM chat_group_members WHERE customer_id=$1 AND left_how='removed')`, ann).Scan(&declined, &removed))
	if declined != 3 || removed != 0 {
		t.Fatalf("closed: %d declined, %d written down as let go by the host; want 3 and 0", declined, removed)
	}
	j, err := a.JoinMeetupGroup(ctx, ann, start(false).ID, app.MeetupGroupIn{})
	noErr(t, err)
	if j.Asked || j.GroupID == 0 {
		t.Fatalf("the fourth group: %+v, want straight in", j)
	}
}

// B46…B48-5: a store's meetup held with two says nothing of how few it
// needs; with three or more, no more than there are.
func TestR13HeldWithTwo(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	six := 6
	for _, x := range []struct {
		people int
		want   int
	}{{2, 0}, {4, 4}} {
		m, err := c.storeStart(t, func(in *app.MeetupIn) { in.MinPeople = &six })
		noErr(t, err)
		for range x.people {
			_, err := a.JoinMeetup(ctx, old(t), m.ID, app.MeetupJoinIn{})
			noErr(t, err)
		}
		noErr(t, a.StoreGoAnyway(ctx, c.s.branchID, 0, m.ID))
		var status string
		var least int
		noErr(t, a.DB.QueryRow(ctx, `SELECT status, coalesce(min_people, 0) FROM meetups WHERE id=$1`, m.ID).Scan(&status, &least))
		if status != "on" || least != x.want {
			t.Fatalf("held with %d: %s, %d at least; want on, %d", x.people, status, least, x.want)
		}
	}
}

// B46…B48-6: a no-show the platform took back stays so, for one who was
// ticked as here since as well.
func TestR13NoShowAnswered(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, bob := meetupHost(t), old(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Checkin = &on })
	noErr(t, err)
	_, err = a.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	meetupAt(t, m.ID, -3*time.Hour)
	noErr(t, a.MeetupMark(ctx, host, m.ID, handleOf(t, bob), "noshow"))
	noErr(t, a.SayNoShow(ctx, bob, m.ID, "我到了"))
	noErr(t, a.DecideNoShow(ctx, adminActor(t), m.ID, bob, true, ""))
	noErr(t, a.MeetupMark(ctx, host, m.ID, handleOf(t, bob), "arrived"))
	if p := personIn(t, host, m.ID, bob); p == nil || p.ArrivedAt == nil || !p.NoShowDone {
		t.Fatalf("ticked as here after the platform took the mark back: %+v", p)
	}
	for _, what := range []string{"clear", "noshow"} {
		wantCode(t, a.MeetupMark(ctx, host, m.ID, handleOf(t, bob), what), "MEETUP_NOSHOW_DONE")
	}
	var state string
	noErr(t, a.DB.QueryRow(ctx, `SELECT noshow_state FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, bob).Scan(&state))
	if state != "lifted" {
		t.Fatalf("the platform's word: %q, want lifted", state)
	}
}

// B46…B48-7: rules that begin to count the last 12 months only in the
// middle of a month review nobody before the next month's 1st.
func TestR13LevelsRollingMidMonth(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	id := levelFallen(t)
	first := levelReviews(1)
	month := levels.Day(first)
	tamper(t, `DELETE FROM level_runs WHERE day >= $1::date AND kind <> 'manual'`, month)
	tamper(t, `INSERT INTO level_runs (kind, day, finished_at) VALUES ('daily', $1::date - 3, now()) ON CONFLICT DO NOTHING`, month)
	// the rules by the calendar until the 15th
	var log []int64
	put := func(window string, at time.Time) {
		t.Helper()
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO level_rule_log (version, rules, changes, created_at) VALUES (
			(SELECT coalesce(max(version), 0) + 1 FROM level_rule_log), jsonb_build_object('window', $1::text), '[]', $2) RETURNING id`, window, at).Scan(&id))
		log = append(log, id)
	}
	t.Cleanup(func() {
		_, err := testApp.DB.Exec(context.Background(), `DELETE FROM level_rule_log WHERE id = ANY($1)`, log)
		noErr(t, err)
	})
	put("year", first.AddDate(0, 0, -20))
	mid := first.AddDate(0, 0, 14)
	put("rolling", mid.Add(-12*time.Hour))
	res := levelRunAt(t, mid, id)
	if res.Warned != 0 || res.Downs != 0 {
		t.Fatalf("the night of the change: %+v; want nobody reviewed", res)
	}
	// had they been so before the 1st, the first run of the month reviews
	tamper(t, `DELETE FROM level_runs WHERE day >= $1::date AND kind <> 'manual'`, month)
	tamper(t, `UPDATE level_rule_log SET created_at = $2 WHERE id=$1`, log[1], first.AddDate(0, 0, -10))
	if res := levelRunAt(t, mid.AddDate(0, 0, 1), id); res.Warned < 1 {
		t.Fatalf("counted so since last month: %+v; want the review", res)
	}
}

// B46…B48-9: a store that says yes to one who asked too long ago is told it
// is over, and one who ate at the store is no new number.
func TestR13StoreAskOver(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	on := true
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group, in.GroupAsk = &on, &on })
	noErr(t, err)
	ann := eater(t, c.s)
	// her one order: at a table, paid and closed
	tamper(t, `UPDATE orders SET fulfillment_status = 'dined' WHERE customer_id=$1`, ann)
	j, err := a.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	if !j.Asked {
		t.Fatalf("she asks: %+v", j)
	}
	asks, err := a.StoreMeetupGroupAsks(ctx, c.s.branchID, m.ID)
	noErr(t, err)
	if len(asks) != 1 || asks[0].New {
		t.Fatalf("one asking, no new number: %+v", asks)
	}
	tamper(t, `UPDATE group_join_requests SET created_at = now() - interval '30 days' WHERE id=$1`, asks[0].ID)
	wantCode(t, a.StoreDecideMeetupGroupAsk(ctx, c.s.branchID, 0, m.ID, asks[0].ID, true), "REQUEST_OVER")
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM group_join_requests WHERE id=$1`, asks[0].ID).Scan(&status))
	if status != "expired" {
		t.Fatalf("the request: %s", status)
	}
}

// B46…B48-10: a seat in a class to come holds the account, however long ago
// it was booked.
func TestR13ClosingWithASeatToCome(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	x := newClassMeetup(t, soon(50*time.Hour), 10, 3)
	ann := old(t)
	j, err := a.JoinMeetup(ctx, ann, x.m.ID, app.MeetupJoinIn{Name: "学员"})
	noErr(t, err)
	tamper(t, `UPDATE orders SET created_at = now() - interval '35 days', acceptance_status = 'accepted' WHERE id=$1`, j.Seat.Order.OrderID)
	wantCode(t, a.CloseAccount(ctx, ann, "注销"), "ACCOUNT_HAS_ORDERS")
	if p := x.card(t, ann); p.Going != 1 {
		t.Fatalf("still going: %d", p.Going)
	}
}
