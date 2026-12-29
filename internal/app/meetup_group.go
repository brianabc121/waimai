package app

// The meetup's group (docs/MEETUP_DESIGN.md HZ40–HZ43): a customer's meetup
// may have an own group (owngroups.go) of its host. Those going are in it
// unless they untick it when signing up, and are out of it once they are
// not going; nobody comes in by a link. It closes a week after the meetup
// ends, unless its host keeps it: then it is a plain own group of those who
// said they stay.
//
// Those who only want to come may be in it first (docs/MEETUP_GROUP_DESIGN.md
// HZ76–HZ91): straight in, or asking its host (group_join_requests, as an
// own group's); for the host's hours, or until sign-ups close, and let go
// then unless they signed up (going, waiting for a place or for the host).
// They do not write to its members in private, nor they to them (HZ86).
//
// A store's meetup's group is the brand's 粉丝群 of the meetup
// (meetup_group_store.go, HZ89): the same but for its keeping.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// meetupGroupFor: a meetup's group closes so long after the meetup ended (HZ42)
	meetupGroupFor = 7 * 24 * time.Hour
	// meetupGroupWarn: said in the group so long before it closes
	meetupGroupWarn = 24 * time.Hour
)

var (
	errMeetupGroupStore = Err(http.StatusConflict, "MEETUP_GROUP_STORE", "a store's meetup's group is the meetup's: no default, code or gift of the brand's")
	errMeetupGroupLink  = Err(http.StatusConflict, "MEETUP_GROUP_LINK", "a meetup's group takes in those going only")
	errMeetupGroupOwner = Err(http.StatusConflict, "MEETUP_GROUP_OWNER", "a meetup's group stays its host's while the meetup's")
	errMeetupGroupKeep  = Err(http.StatusConflict, "MEETUP_GROUP_KEEP", "the group is kept once the meetup is over, and before it closes")
	errMeetupGroupNone  = Err(http.StatusNotFound, "MEETUP_GROUP_NONE", "the meetup has no group")
	// before signing up (HZ84, HZ87)
	errMeetupPreOut  = Err(http.StatusConflict, "MEETUP_PRE_OUT", "you were let go from its group: sign up and you are in it again")
	errMeetupPreFull = Err(http.StatusConflict, "MEETUP_PRE_FULL", "its group has as many as it takes who did not sign up: sign up to come in")
)

const (
	// a meetup's group takes as many not signed up as it takes people, ten at least (HZ87)
	meetupPreMin = 10
	// one who came first into so many groups in an hour, or was let go by so
	// many hosts in 30 days, asks the host at the next (HZ88)
	meetupPreHour    = 10
	meetupPreRemoved = 3
	// a meetup's group closes so long after the meetup was called off (HZ90)
	meetupGroupOffFor = 3 * 24 * time.Hour
)

func errMeetupPreMany(limit int) *Error {
	e := Err(http.StatusConflict, "MEETUP_PRE_MANY", "you are in so many meetups' groups without signing up: sign up or leave one")
	e.Details = map[string]any{"limit": limit}
	return e
}

// OwnMeetupInfo is the meetup of a meetup's group, as its members see it.
type OwnMeetupInfo struct {
	ID    int64  `json:"id"`
	Code  string `json:"code"`
	Title string `json:"title"`
	// State live, keep (its host keeps it: who does not stay is let go)
	State string `json:"state"`
	// Until: it closes, or those who do not stay go, then (once the meetup is over)
	Until *time.Time `json:"until,omitempty"`
	// Stay: the member said they stay (keep); MayKeep: the host may keep it now
	Stay    bool `json:"stay,omitempty"`
	MayKeep bool `json:"may_keep,omitempty"`
	// before signing up (HZ85): PreUntil, the one looking is let go then
	// unless they sign up (theirs alone); Pre how many are not signed up,
	// Signed how many are (with its host); to its host, Asks how many wait
	// to come in, Private its address is not for those not signed up (HZ86)
	PreUntil *time.Time `json:"pre_until,omitempty"`
	Pre      int        `json:"pre"`
	Signed   int        `json:"signed"`
	Asks     int        `json:"asks,omitempty"`
	Private  bool       `json:"private,omitempty"`
}

func (a *App) ownMeetupInfo(ctx context.Context, g *chatGroup, customerID int64) (*OwnMeetupInfo, error) {
	o := &OwnMeetupInfo{State: g.MeetupState}
	var ended *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT m.id, m.code, m.title, m.ended_at,
			coalesce((SELECT x.meetup_stay FROM chat_group_members x WHERE x.group_id=$2 AND x.customer_id=$3), false)
		FROM meetups m WHERE m.id=$1`, g.MeetupID, g.ID, customerID).Scan(&o.ID, &o.Code, &o.Title, &ended, &o.Stay); err != nil {
		return nil, err
	}
	var status string
	if err := a.DB.QueryRow(ctx, `SELECT status FROM meetups WHERE id=$1`, g.MeetupID).Scan(&status); err != nil {
		return nil, err
	}
	if ended != nil {
		// called off, it closes sooner, as the clock closes it (HZ90; review d70f746 B47b-11)
		u := ended.Add(meetupGroupFor)
		if status == "cancelled" {
			u = ended.Add(meetupGroupOffFor)
		}
		o.Until = &u
	}
	o.MayKeep = customerID == g.OwnerID && g.MeetupState == "live" && ended != nil && time.Now().Before(ended.Add(meetupGroupFor)) &&
		status != "cancelled" && status != "removed"
	if g.MeetupState != "live" {
		return o, nil
	}
	var private bool
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE x.meetup_until IS NOT NULL), count(*) FILTER (WHERE x.meetup_until IS NULL),
			(SELECT m.place_kind = 'private' FROM meetups m WHERE m.id = $2),
			(SELECT x.meetup_until FROM chat_group_members x WHERE x.group_id = $1 AND x.customer_id = $3 AND x.left_at IS NULL)
		FROM chat_group_members x WHERE x.group_id = $1 AND x.left_at IS NULL`, g.ID, g.MeetupID, customerID).
		Scan(&o.Pre, &o.Signed, &private, &o.PreUntil); err != nil {
		return nil, err
	}
	if customerID == g.OwnerID {
		o.Private = private && o.Pre > 0
		rules, err := a.ownRules(ctx)
		if err != nil {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM group_join_requests WHERE group_id=$1 AND status='pending'
			AND created_at > now() - make_interval(hours => $2)`, g.ID, rules.RequestHours).Scan(&o.Asks); err != nil {
			return nil, err
		}
	}
	return o, nil
}

// groupStoreGone: the group (g) is of a store that was deleted.
const groupStoreGone = `EXISTS (SELECT 1 FROM branches gb WHERE gb.id = g.branch_id AND gb.deleted_at IS NOT NULL)`

// meetupGroupOf is the meetup's group while it is one; nil when none.
func meetupGroupOf(ctx context.Context, q Querier, meetupID int64, lock bool) (*chatGroup, error) {
	var id int64
	// one of a store that is gone is no group any more (loadGroup), closed by
	// the clock (review d70f746 B47b-1)
	err := q.QueryRow(ctx, `SELECT g.id FROM chat_groups g WHERE g.meetup_id=$1 AND g.status='active' AND g.meetup_state IN ('live', 'keep')
		AND NOT `+groupStoreGone, meetupID).Scan(&id)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return meetupGroupLoad(ctx, q, id, lock)
}

// openMeetupGroup makes the meetup's group (HZ40): its host owns it, those
// going are in it. A meetup has one at a time; a store's is the brand's
// (HZ89), byUser the staff who turned it on.
func (a *App) openMeetupGroup(ctx context.Context, tx pgx.Tx, m *meetupRow, byUser int64) error {
	if m.Status != "open" && m.Status != "on" {
		return errMeetupOver
	}
	if g, err := meetupGroupOf(ctx, tx, m.ID, true); err != nil || g != nil {
		return err
	}
	if m.HostKind != "customer" {
		return a.openStoreMeetupGroup(ctx, tx, m, byUser)
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	if mode, err := ownCountryMode(ctx, tx, m.Country); err != nil {
		return err
	} else if mode != "open" {
		return errGroupsOff
	}
	if blocked, until, err := ownBlock(ctx, tx, rules, m.CustomerID); err != nil {
		return err
	} else if blocked {
		return errOwnBlocked(until)
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO chat_groups (kind, owner_id, name, intro, country_code, speak, slow_secs, members,
			invite_by_members, meetup_id, meetup_state)
		VALUES ('own', $1, $2, '', $3, 'all', 0, 1, false, $4, 'live') RETURNING id`,
		m.CustomerID, clipRunes(m.Title, ownNameMax), m.Country, m.ID).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, source, role) VALUES ($1,$2,'create','owner')`,
		id, m.CustomerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE meetups SET group_on=true, updated_at=now() WHERE id=$1`, m.ID); err != nil {
		return err
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: id, CustomerID: m.CustomerID, Action: "own_create", ByCustomer: m.CustomerID,
		Detail: map[string]any{"name": m.Title, "country": m.Country, "meetup": m.ID}}); err != nil {
		return err
	}
	g, err := loadOwnGroup(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if err := a.ownSys(ctx, tx, g, m.CustomerID, ownSysLine{Type: "create", Who: m.CustomerID}); err != nil {
		return err
	}
	if err := notify(ctx, tx, Event{CustomerID: m.CustomerID}); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT customer_id FROM meetup_people WHERE meetup_id=$1 AND status='going' AND NOT no_group
		AND customer_id <> $2 ORDER BY updated_at, customer_id`, m.ID, m.CustomerID)
	if err != nil {
		return err
	}
	going, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	return a.meetupGroupSync(ctx, tx, m.ID, going...)
}

// closeMeetupGroup is its host turning the group off: it closes as an own
// group its owner closed, or a store's group its staff closed.
func (a *App) closeMeetupGroup(ctx context.Context, tx pgx.Tx, m *meetupRow, byUser int64) error {
	g, err := meetupGroupOf(ctx, tx, m.ID, true)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE meetups SET group_on=false, updated_at=now() WHERE id=$1`, m.ID); err != nil {
		return err
	}
	if g == nil {
		return nil
	}
	if !g.own() {
		return dissolveGroup(ctx, tx, g.ID, byUser, false, "")
	}
	return ownDissolve(ctx, tx, g, m.CustomerID, false, "")
}

// meetupGroupSync puts those of the meetup going in its group and takes the
// rest out (HZ40): after a sign-up, a leave, a host's yes or no, a place
// from the wait list. Its host stays. One in it before signing up who signs
// up (going, waiting for a place or for the host) stays with no time on
// them, and goes with a no from the host or no place at the deadline (HZ82);
// one who did not sign up yet stays on their time.
func (a *App) meetupGroupSync(ctx context.Context, tx pgx.Tx, meetupID int64, who ...int64) error {
	return a.meetupGroupSyncAs(ctx, tx, meetupID, "removed", who...)
}

// meetupGroupSyncAs is meetupGroupSync, one not let in going from the group
// as declined says: "removed" by the host's no, which counts among the hosts
// who put them out (HZ88), or "meetup" by the clock's, which nobody said
// (review bea0966 B46…B48-4).
func (a *App) meetupGroupSyncAs(ctx context.Context, tx pgx.Tx, meetupID int64, declined string, who ...int64) error {
	if len(who) == 0 {
		return nil
	}
	g, err := meetupGroupOf(ctx, tx, meetupID, true)
	if err != nil || g == nil {
		return err
	}
	changed := false
	for _, c := range who {
		if c == g.OwnerID || c == 0 {
			continue
		}
		var status string
		var noGroup bool
		err := tx.QueryRow(ctx, `SELECT status, no_group FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, meetupID, c).Scan(&status, &noGroup)
		if err != nil && !isNoRows(err) {
			return err
		}
		want := status == "going" && !noGroup && g.MeetupState == "live"
		signed := status == "going" || status == "pending" || status == "wait"
		m, err := loadMember(ctx, tx, g.ID, c)
		if err != nil {
			return err
		}
		in := m != nil && m.in()
		switch {
		case want && !in:
			// the platform stopped it, or takes nobody in for now: nor by a
			// sign-up. They come in from its page once it takes people again
			if err := meetupGroupTakes(ctx, tx, g); errors.As(err, new(*Error)) {
				continue
			} else if err != nil {
				return err
			}
			// kept out of the group, or of the brand's groups: not by their sign-up either
			if banned, err := meetupBanned(ctx, tx, g, c); err != nil {
				return err
			} else if banned {
				continue
			}
			if err := a.meetupGroupAdmit(ctx, tx, g, c); err != nil {
				return err
			}
			changed = true
		case in && m.MeetupUntil != nil && signed:
			if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET meetup_until=NULL, meetup_warned=false WHERE group_id=$1 AND customer_id=$2`,
				g.ID, c); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
				return err
			}
			changed = true
		case in && m.MeetupUntil != nil && status != "declined" && status != "missed" && status != "removed":
			// not signed up yet: on their time
		case in && (status == "pending" || status == "wait"):
			// in it before signing up, and signed up: stays while they wait
			// (HZ82; review bea0966 B46…B48-3, a group opened again put them out)
		case !want && in && status != "going":
			how := "self"
			switch status {
			case "removed":
				how = "removed"
			case "declined":
				how = declined
			}
			if err := meetupLeave(ctx, tx, g, c, how, 0); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
				return err
			}
			changed = true
		}
	}
	if changed {
		return groupNotify(ctx, tx, g)
	}
	return nil
}

// meetupGroupAdmit lets one going in, as a link would (ownAdmit), by their
// sign-up: the group's limits of links and new accounts are not theirs.
func (a *App) meetupGroupAdmit(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, source, read_seq, role)
		VALUES ($1,$2,'meetup',$3,'member')
		ON CONFLICT (group_id, customer_id) DO UPDATE SET left_at=NULL, left_how='', joined_at=now(), source='meetup', role='member',
			read_seq=greatest(chat_group_members.read_seq, $3), alert_seq=0, notice_seen_at=NULL, notify_mode='', invited_by=NULL, link_id=NULL,
			meetup_stay=false, meetup_until=NULL, meetup_warned=false`,
		g.ID, customerID, g.LastSeq); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET members = members + 1 WHERE id=$1`, g.ID); err != nil {
		return err
	}
	g.Members++
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, CustomerID: customerID, Action: "join", Source: "meetup",
		Detail: map[string]any{"meetup": g.MeetupID}}); err != nil {
		return err
	}
	if err := a.meetupSys(ctx, tx, g, customerID, ownSysLine{Type: "join", Who: customerID}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{CustomerID: customerID})
}

// SetMeetupGroup is its host turning the group on or off (HZ40).
func (a *App) SetMeetupGroup(ctx context.Context, customerID, id int64, on bool) error {
	return a.SetMeetupGroupWith(ctx, customerID, id, MeetupGroupSet{On: on})
}

// MeetupGroupSet is its host's group card (HZ76): on or off, and how it
// takes those not signed up (left out: as it is). Hours are for those who
// come in from now on.
type MeetupGroupSet struct {
	On    bool  `json:"on"`
	Ask   *bool `json:"ask"`
	Hours int   `json:"hours"`
}

// SetMeetupGroupWith turns the group on or off and sets how it takes those
// not signed up.
func (a *App) SetMeetupGroupWith(ctx context.Context, customerID, id int64, in MeetupGroupSet) error {
	return a.setMeetupGroup(ctx, asCustomer(customerID), id, in)
}

func (a *App) setMeetupGroup(ctx context.Context, h meetupHost, id int64, in MeetupGroupSet) error {
	if in.Hours != 0 && !slices.Contains(meetupGroupHours, in.Hours) {
		return ErrValidation("2, 6, 12, 24, 48 or 72 hours")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostOwn(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if in.Ask != nil || in.Hours != 0 {
			ask, hours := m.GroupAsk, m.GroupHours
			if in.Ask != nil {
				ask = *in.Ask
			}
			if in.Hours != 0 {
				hours = in.Hours
			}
			if _, err := tx.Exec(ctx, `UPDATE meetups SET group_ask=$2, group_hours=$3, updated_at=now() WHERE id=$1`, m.ID, ask, hours); err != nil {
				return err
			}
			m.GroupAsk, m.GroupHours = ask, hours
		}
		if in.On {
			return a.openMeetupGroup(ctx, tx, m, h.userID)
		}
		return a.closeMeetupGroup(ctx, tx, m, h.userID)
	})
}

// KeepMeetupGroup is its host keeping the group once the meetup is over
// (HZ42): each member is asked whether they stay; who did not say so is let
// go when the week is up, and it is a plain own group then.
func (a *App) KeepMeetupGroup(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if m.HostKind != "customer" || m.CustomerID != customerID {
			return errMeetupNotHost
		}
		g, err := meetupGroupOf(ctx, tx, m.ID, true)
		if err != nil {
			return err
		}
		if g == nil {
			return errMeetupGroupNone
		}
		// called off or taken down: it closes, not kept (HZ90)
		if m.Status == "cancelled" || m.Status == "removed" {
			return errMeetupGroupKeep
		}
		var ended *time.Time
		if err := tx.QueryRow(ctx, `SELECT ended_at FROM meetups WHERE id=$1`, m.ID).Scan(&ended); err != nil {
			return err
		}
		if g.MeetupState != "live" || ended == nil || !time.Now().Before(ended.Add(meetupGroupFor)) {
			return errMeetupGroupKeep
		}
		// kept, it counts as one of the host's groups (ZQ3). Told once that it
		// closes, its members are told anew that who does not stay goes (review
		// d70f746 B47b-17)
		q, _, _, err := a.ownQuota(ctx, tx, customerID, m.Country)
		if err != nil {
			return err
		}
		if q.Owned >= q.Max {
			return errOwnLimit("owned", q.Max, q.Newbie)
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET meetup_state='keep', meetup_warned_at=NULL WHERE id=$1`, g.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET meetup_stay = (customer_id = $2) WHERE group_id=$1 AND left_at IS NULL`,
			g.ID, customerID); err != nil {
			return err
		}
		g.MeetupState = "keep"
		if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, Action: "edit", ByCustomer: customerID,
			Detail: map[string]any{"meetup_keep": m.ID}}); err != nil {
			return err
		}
		if err := a.ownSys(ctx, tx, g, customerID, ownSysLine{Type: "meetup_keep", By: customerID}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND customer_id <> $2
			ORDER BY customer_id`, g.ID, customerID)
		if err != nil {
			return err
		}
		members, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, c := range members {
			if err := tell(ctx, tx, c, Message{Kind: "community", Title: "群主想留下这个群，你要留下吗：" + g.Name,
				TitleEn: "The owner keeps the group. Will you stay? " + g.Name, Body: g.Name, BodyEn: g.Name,
				Link: fmt.Sprintf("/groups/%d", g.ID), Key: "meetup.group_keep", Args: map[string]string{"name": g.Name}}); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{GroupID: g.ID})
	})
}

// StayInMeetupGroup is a member's answer to the host keeping the group: in
// it, they stay; out, they leave it now.
func (a *App) StayInMeetupGroup(ctx context.Context, customerID, groupID int64, stay bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, false, false)
		if err != nil {
			return err
		}
		if g.MeetupState != "keep" {
			return errMeetupGroupKeep
		}
		if !stay {
			return a.leaveOwnGroup(ctx, tx, g, customerID)
		}
		_, err = tx.Exec(ctx, `UPDATE chat_group_members SET meetup_stay=true WHERE group_id=$1 AND customer_id=$2`, groupID, customerID)
		if err != nil {
			return err
		}
		return notify(ctx, tx, Event{CustomerID: customerID})
	})
}

// meetupGroupsClock closes the groups of meetups over a week (HZ42), or
// keeps those its host kept with who stays, and says so the day before.
func (a *App) meetupGroupsClock(ctx context.Context) (int, error) {
	n := 0
	var failed []error
	// those of stores that are gone (review d70f746 B47b-1)
	rows, err := a.DB.Query(ctx, `SELECT g.id FROM chat_groups g WHERE g.meetup_id IS NOT NULL AND g.status='active' AND `+groupStoreGone+`
		ORDER BY g.id LIMIT 200`)
	if err != nil {
		return 0, err
	}
	gone, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	for _, id := range gone {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { return dissolveGroup(ctx, tx, id, 0, true, "店铺已删除") }); err != nil {
			failed = append(failed, fmt.Errorf("meetup group %d: %w", id, err))
			continue
		}
		n++
	}
	// a week after its end; three days after it was called off (HZ90)
	rows, err = a.DB.Query(ctx, `SELECT g.id, m.ended_at <= now() - make_interval(secs => CASE WHEN m.status = 'cancelled' THEN $3::float8 ELSE $1::float8 END)
		FROM chat_groups g JOIN meetups m ON m.id = g.meetup_id
		WHERE g.status='active' AND g.meetup_state IN ('live', 'keep') AND m.ended_at IS NOT NULL
			AND (m.ended_at <= now() - make_interval(secs => CASE WHEN m.status = 'cancelled' THEN $3::float8 ELSE $1::float8 END)
				OR g.meetup_warned_at IS NULL AND m.status <> 'cancelled' AND m.ended_at <= now() - make_interval(secs => $2))
		ORDER BY g.id LIMIT 200`, meetupGroupFor.Seconds(), (meetupGroupFor - meetupGroupWarn).Seconds(), meetupGroupOffFor.Seconds())
	if err != nil {
		return 0, err
	}
	type due struct {
		id  int64
		end bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.end)
	})
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			g, err := meetupGroupLoad(ctx, tx, d.id, true)
			if err != nil || !g.active() || !g.meetupLive() {
				return err
			}
			if !d.end {
				if _, err := tx.Exec(ctx, `UPDATE chat_groups SET meetup_warned_at=now() WHERE id=$1`, g.ID); err != nil {
					return err
				}
				t := "meetup_soon"
				if g.MeetupState == "keep" {
					t = "meetup_keep_soon"
				}
				return a.meetupSys(ctx, tx, g, g.OwnerID, ownSysLine{Type: t})
			}
			if g.MeetupState == "live" {
				return meetupDissolve(ctx, tx, g, "the meetup's group closes a week after it")
			}
			// kept: who did not say they stay go, and it is a plain own group
			rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND NOT meetup_stay
				AND customer_id <> $2 ORDER BY customer_id`, g.ID, g.OwnerID)
			if err != nil {
				return err
			}
			gone, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			for _, c := range gone {
				if err := ownLeave(ctx, tx, g, c, "meetup", 0); err != nil {
					return err
				}
				if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET meetup_state='kept' WHERE id=$1`, g.ID); err != nil {
				return err
			}
			g.MeetupState = "kept"
			if err := a.ownSys(ctx, tx, g, g.OwnerID, ownSysLine{Type: "meetup_kept"}); err != nil {
				return err
			}
			return notify(ctx, tx, Event{GroupID: g.ID})
		})
		if err != nil {
			// the others go on (review d70f746 B47b-1)
			failed = append(failed, fmt.Errorf("meetup group %d: %w", d.id, err))
			continue
		}
		n++
	}
	return n, errors.Join(failed...)
}

// ---- before signing up (docs/MEETUP_GROUP_DESIGN.md §5) ----

// MeetupGroupIn is one who wants to come asking into its group: the link's
// code for a meetup only for those with it, a line to its host where it asks.
type MeetupGroupIn struct {
	Code string `json:"code"`
	Note string `json:"note"`
}

// MeetupGroupJoined is where they are now: in it (until when, when they did
// not sign up), or asking its host.
type MeetupGroupJoined struct {
	GroupID int64      `json:"group_id,omitempty"`
	Until   *time.Time `json:"until,omitempty"`
	Asked   bool       `json:"asked,omitempty"`
}

// preUntil is when one coming in now is let go unless they sign up: after
// the host's hours, or when sign-ups close if that is sooner (HZ81).
func (m *meetupRow) preUntil(now time.Time) time.Time {
	u := now.Add(time.Duration(m.GroupHours) * time.Hour)
	if m.ClosesAt.Before(u) {
		u = m.ClosesAt
	}
	return u
}

// JoinMeetupGroup is "先进群聊聊" (HZ78, HZ79): one who may sign up comes
// into its group before signing up, or asks its host to (the host said so,
// or they came into many lately, or hosts let them go: HZ88). One signed up
// already comes in as anyone signed up does.
func (a *App) JoinMeetupGroup(ctx context.Context, customerID, id int64, in MeetupGroupIn) (*MeetupGroupJoined, error) {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > ownNoteMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d characters", ownNoteMax))
	}
	if in.Note != "" {
		chk, err := a.checkText(ctx, in.Note, true)
		if err != nil {
			return nil, err
		}
		if chk.Block {
			return nil, errBlocked(chk.BlockRule)
		}
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &MeetupGroupJoined{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one customer's at a time: their counts read once
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
			return err
		}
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
		g, err := meetupGroupOf(ctx, tx, m.ID, true)
		if err != nil {
			return err
		}
		if g == nil || g.MeetupState != "live" {
			return errMeetupGroupNone
		}
		me, err := loadMember(ctx, tx, g.ID, customerID)
		if err != nil {
			return err
		}
		if me.in() {
			out.GroupID, out.Until = g.ID, me.MeetupUntil
			return nil
		}
		if no, err := notLetIn(ctx, tx, m, s, customerID); err != nil {
			return err
		} else if no {
			return errMeetupNotLetIn
		}
		if err := meetupGroupTakes(ctx, tx, g); err != nil {
			return err
		}
		if banned, err := meetupBanned(ctx, tx, g, customerID); err != nil {
			return err
		} else if banned && g.own() {
			return errOwnBanned
		} else if banned {
			return errGroupBanned
		}
		// signed up already, the group unticked or left: in as those signed up are (HZ80)
		if s.in() {
			if _, err := tx.Exec(ctx, `UPDATE meetup_people SET no_group=false WHERE meetup_id=$1 AND customer_id=$2`, m.ID, customerID); err != nil {
				return err
			}
			if err := a.meetupGroupAdmit(ctx, tx, g, customerID); err != nil {
				return err
			}
			out.GroupID = g.ID
			return groupNotify(ctx, tx, g)
		}
		if !m.signing() {
			return errMeetupClosed
		}
		// let go once from it, by its time or by its host: by signing up only (HZ77, HZ84)
		if me != nil && (me.LeftHow == "meetup_pre" || me.LeftHow == "removed" || me.LeftHow == "banned") {
			return errMeetupPreOut
		}
		var pre, mine, lately, letGo int
		if err := tx.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND meetup_until IS NOT NULL),
				(SELECT count(*) FROM chat_group_members x JOIN chat_groups g ON g.id = x.group_id AND g.status='active'
					WHERE x.customer_id=$2 AND x.left_at IS NULL AND x.meetup_until IS NOT NULL),
				(SELECT count(*) FROM chat_group_log l WHERE l.customer_id=$2 AND l.action='join' AND l.source='meetup_pre' AND l.at > now() - interval '1 hour')
				+ (SELECT count(*) FROM group_join_requests r JOIN chat_groups g ON g.id = r.group_id AND g.meetup_id IS NOT NULL
					WHERE r.customer_id=$2 AND r.created_at > now() - interval '1 hour'),
				(SELECT count(DISTINCT coalesce(g.owner_id, -g.brand_id)) FROM chat_group_members x JOIN chat_groups g ON g.id = x.group_id AND g.meetup_id IS NOT NULL
					WHERE x.customer_id=$2 AND x.left_how IN ('removed', 'banned') AND x.left_at > now() - interval '30 days')`,
			g.ID, customerID).Scan(&pre, &mine, &lately, &letGo); err != nil {
			return err
		}
		if pre >= max(m.MaxPeople, meetupPreMin) {
			return errMeetupPreFull
		}
		most := mr.PreGroups
		if w.joined.After(time.Now().AddDate(0, 0, -mr.NewbieDays)) && !w.hasOrder {
			most = mr.PreGroupsNew
		}
		if mine >= most {
			return errMeetupPreMany(most)
		}
		if !m.GroupAsk && lately < meetupPreHour && letGo < meetupPreRemoved {
			// left by themselves and back again: the time runs from when they
			// first came in (HZ81), not anew each time
			var first *time.Time
			if err := tx.QueryRow(ctx, `SELECT min(at) FROM chat_group_log WHERE group_id=$1 AND customer_id=$2 AND action='join' AND source='meetup_pre'`,
				g.ID, customerID).Scan(&first); err != nil {
				return err
			}
			now := time.Now()
			until := m.preUntil(now)
			if first != nil {
				until = m.preUntil(*first)
			}
			if !until.After(now) {
				return errMeetupPreOut
			}
			if err := a.meetupPreAdmit(ctx, tx, g, customerID, until); err != nil {
				return err
			}
			out.GroupID, out.Until = g.ID, &until
			return nil
		}
		// its host says (ZQ12 as an own group's): once pending, not again soon after a no
		var pending bool
		var refused *time.Time
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='pending'
					AND created_at > now() - make_interval(hours => $3)),
				(SELECT max(decided_at) FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='rejected')`,
			g.ID, customerID, rules.RequestHours).Scan(&pending, &refused); err != nil {
			return err
		}
		out.Asked = true
		if pending {
			return nil
		}
		if wait := time.Duration(rules.RejectDays) * 24 * time.Hour; refused != nil && time.Since(*refused) < wait {
			return errJoinWait(int((wait-time.Since(*refused)).Hours()/24) + 1)
		}
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE group_id=$1 AND customer_id=$2 AND status='pending'`,
			g.ID, customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO group_join_requests (group_id, customer_id, note) VALUES ($1,$2,$3)`, g.ID, customerID, in.Note); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: customerID}); err != nil {
			return err
		}
		return a.meetupTellAdmins(ctx, tx, g)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// meetupGroupTakes: an own group the platform paused, or that takes nobody
// in for now, takes nobody of its meetup either (ZQ24, ZQ27, HZ41). A
// store's group the platform left to its staff takes people as the brand's
// others do: they read it.
func meetupGroupTakes(ctx context.Context, q Querier, g *chatGroup) error {
	if !g.own() {
		return nil
	}
	return ownTakes(ctx, q, g)
}

// WithdrawMeetupGroupAsk takes back one's asking into a meetup's group.
func (a *App) WithdrawMeetupGroupAsk(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := meetupGroupOf(ctx, tx, id, true)
		if err != nil || g == nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='withdrawn', decided_at=now() WHERE group_id=$1 AND customer_id=$2 AND status='pending'`,
			g.ID, customerID); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: customerID}); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// meetupPreAdmit puts one not signed up into a meetup's group until when
// they are let go unless they sign up (HZ81). The group says they came, as
// for anyone; they read from now on (ZQ13).
func (a *App) meetupPreAdmit(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID int64, until time.Time) error {
	if _, err := tx.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, source, read_seq, role, meetup_until)
		VALUES ($1,$2,'meetup_pre',$3,'member',$4)
		ON CONFLICT (group_id, customer_id) DO UPDATE SET left_at=NULL, left_how='', joined_at=now(), source='meetup_pre', role='member',
			read_seq=greatest(chat_group_members.read_seq, $3), alert_seq=0, notice_seen_at=NULL, notify_mode='', invited_by=NULL, link_id=NULL,
			meetup_stay=false, meetup_until=$4, meetup_warned=false`,
		g.ID, customerID, g.LastSeq, until); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET members = members + 1 WHERE id=$1`, g.ID); err != nil {
		return err
	}
	g.Members++
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, CustomerID: customerID, Action: "join", Source: "meetup_pre",
		Detail: map[string]any{"meetup": g.MeetupID, "until": until}}); err != nil {
		return err
	}
	if err := a.meetupSys(ctx, tx, g, customerID, ownSysLine{Type: "join", Who: customerID}); err != nil {
		return err
	}
	if err := notify(ctx, tx, Event{CustomerID: customerID}); err != nil {
		return err
	}
	return groupNotify(ctx, tx, g)
}

// meetupAskDecide is its host's yes or no to one asking into a meetup's
// group (HZ79), as DecideOwnRequest is for an own group's: yes lets them
// in from now on their time, while sign-ups are open; no is not explained.
func (a *App) meetupAskDecide(ctx context.Context, tx pgx.Tx, g *chatGroup, who int64, approve bool) error {
	m, err := loadMeetup(ctx, tx, g.MeetupID, true)
	if err != nil {
		return err
	}
	if !approve {
		return tellMeetup(ctx, tx, m.ID, nil, "meetup.group_no", "没能进活动群：%s", "Not let into the event's group: %s", who)
	}
	if mb, err := loadMember(ctx, tx, g.ID, who); err != nil {
		return err
	} else if mb.in() {
		return nil
	}
	if err := meetupGroupTakes(ctx, tx, g); err != nil {
		return err
	}
	// kept out since they asked (HZ89)
	if banned, err := meetupBanned(ctx, tx, g, who); err != nil {
		return err
	} else if banned {
		return errTheyBanned
	}
	var role string
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT status FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2), '')`, m.ID, who).
		Scan(&role); err != nil {
		return err
	}
	if role == "going" || role == "pending" || role == "wait" {
		// signed up meanwhile: in as those signed up are
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET no_group=false WHERE meetup_id=$1 AND customer_id=$2`, m.ID, who); err != nil {
			return err
		}
		if err := a.meetupGroupAdmit(ctx, tx, g, who); err != nil {
			return err
		}
	} else {
		if !m.signing() {
			return errMeetupClosed
		}
		var pre int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND meetup_until IS NOT NULL`,
			g.ID).Scan(&pre); err != nil {
			return err
		}
		if pre >= max(m.MaxPeople, meetupPreMin) {
			return errMeetupPreFull
		}
		if err := a.meetupPreAdmit(ctx, tx, g, who, m.preUntil(time.Now())); err != nil {
			return err
		}
	}
	return tellMeetupWith(ctx, tx, m.ID, nil, "meetup.group_in", "可以进活动群了：%s", "You are in the event's group: %s",
		map[string]string{"group": strconv.FormatInt(g.ID, 10)}, who)
}

// MeetupGroupAsks lists those asking into the meetup's group, to its host.
func (a *App) MeetupGroupAsks(ctx context.Context, customerID, id int64) ([]OwnRequest, error) {
	g, err := meetupGroupOf(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, errMeetupGroupNone
	}
	return a.OwnGroupRequests(ctx, customerID, g.ID)
}

// DecideMeetupGroupAsk is its host's answer from the meetup's page (HZ79).
func (a *App) DecideMeetupGroupAsk(ctx context.Context, customerID, id, requestID int64, approve bool) error {
	g, err := meetupGroupOf(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	if g == nil {
		return errMeetupGroupNone
	}
	return a.DecideOwnRequest(ctx, customerID, g.ID, requestID, approve)
}

// MeetupGroupPerson is one in a meetup's group as its host sees them on
// the meetup's page (HZ77): not signed up, with when they are let go.
type MeetupGroupPerson struct {
	Who      GroupWho   `json:"who"`
	JoinedAt time.Time  `json:"joined_at"`
	Until    *time.Time `json:"until,omitempty"`
}

// MeetupGroupPeople is the meetup's group by signed up or not, to its host.
type MeetupGroupPeople struct {
	GroupID int64               `json:"group_id"`
	Signed  int                 `json:"signed"`
	Pre     []MeetupGroupPerson `json:"pre"`
	Asks    int                 `json:"asks"`
}

// MeetupGroupPeopleOf is what the meetup's page shows its host of its group.
func (a *App) MeetupGroupPeopleOf(ctx context.Context, customerID, id int64) (*MeetupGroupPeople, error) {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if !asCustomer(customerID).hosts(m) {
		return nil, errMeetupNotHost
	}
	g, err := meetupGroupOf(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, errMeetupGroupNone
	}
	return a.meetupGroupPeople(ctx, g)
}

// meetupGroupPeople is the meetup's group by signed up or not.
func (a *App) meetupGroupPeople(ctx context.Context, g *chatGroup) (*MeetupGroupPeople, error) {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &MeetupGroupPeople{GroupID: g.ID, Pre: []MeetupGroupPerson{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE x.meetup_until IS NULL),
			(SELECT count(*) FROM group_join_requests WHERE group_id=$1 AND status='pending' AND created_at > now() - make_interval(hours => $2))
		FROM chat_group_members x WHERE x.group_id = $1 AND x.left_at IS NULL`, g.ID, rules.RequestHours).Scan(&out.Signed, &out.Asks); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT customer_id, joined_at, meetup_until FROM chat_group_members
		WHERE group_id=$1 AND left_at IS NULL AND meetup_until IS NOT NULL ORDER BY meetup_until, customer_id LIMIT 500`, g.ID)
	if err != nil {
		return nil, err
	}
	type row struct {
		id     int64
		joined time.Time
		until  *time.Time
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.joined, &x.until)
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i, x := range list {
		ids[i] = x.id
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	names, err := ownNames(ctx, a.DB, g.ID, ids)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		f := faces[x.id]
		name := f.Name
		if n := names[x.id].Nick; n != "" {
			name = n
		}
		out.Pre = append(out.Pre, MeetupGroupPerson{Who: GroupWho{Kind: "customer", Handle: f.Handle, Name: name, Avatar: f.Avatar},
			JoinedAt: x.joined, Until: x.until})
	}
	return out, nil
}

// meetupPreClock lets go those whose time is up, or all not signed up once
// sign-ups closed (HZ81, HZ84); tells those near it once (HZ83); and lets
// the asking lapse once sign-ups closed.
func (a *App) meetupPreClock(ctx context.Context) (int, error) {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	// near their time: told once, when their time was longer than that
	rows, err := a.DB.Query(ctx, `SELECT x.group_id, x.customer_id FROM chat_group_members x
			JOIN chat_groups g ON g.id = x.group_id AND g.status = 'active' AND g.meetup_state = 'live'
			JOIN meetups m ON m.id = g.meetup_id AND m.status IN ('open', 'on')
		WHERE x.left_at IS NULL AND x.meetup_until IS NOT NULL AND NOT x.meetup_warned
			AND x.meetup_until > now() AND x.meetup_until <= now() + make_interval(mins => $1)
			AND x.meetup_until - x.joined_at > make_interval(mins => $1)
			AND NOT EXISTS (SELECT 1 FROM meetup_people p WHERE p.meetup_id = m.id AND p.customer_id = x.customer_id
				AND p.status IN ('going', 'pending', 'wait'))
		ORDER BY x.meetup_until LIMIT 500`, mr.PreWarnMins)
	if err != nil {
		return 0, err
	}
	type who struct{ group, customer int64 }
	scan := func(r pgx.CollectableRow) (who, error) {
		var w who
		return w, r.Scan(&w.group, &w.customer)
	}
	soon, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return 0, err
	}
	for _, w := range soon {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			var meetupID int64
			var until time.Time
			err := tx.QueryRow(ctx, `UPDATE chat_group_members x SET meetup_warned=true FROM chat_groups g
				WHERE x.group_id=$1 AND x.customer_id=$2 AND g.id = x.group_id AND x.left_at IS NULL AND x.meetup_until IS NOT NULL AND NOT x.meetup_warned
				RETURNING g.meetup_id, x.meetup_until`, w.group, w.customer).Scan(&meetupID, &until)
			if isNoRows(err) {
				return nil
			}
			if err != nil {
				return err
			}
			left := int(time.Until(until).Round(time.Hour) / time.Hour)
			return tellMeetupWith(ctx, tx, meetupID, nil, "meetup.group_soon", "快到时间了，报名后留在活动群：%s",
				"Time is nearly up: sign up to stay in the event's group: %s", map[string]string{"hours": strconv.Itoa(max(left, 1))}, w.customer)
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("meetup group %d: %w", w.group, err))
			continue
		}
		n++
	}
	// their time is up, or sign-ups closed: let go unless they signed up.
	// Not while the meetup is called off: its group goes as it does (HZ90)
	rows, err = a.DB.Query(ctx, `SELECT x.group_id, x.customer_id FROM chat_group_members x
			JOIN chat_groups g ON g.id = x.group_id AND g.status = 'active' AND g.meetup_state = 'live'
			JOIN meetups m ON m.id = g.meetup_id AND m.status IN ('open', 'on')
		WHERE x.left_at IS NULL AND x.meetup_until IS NOT NULL AND (x.meetup_until <= now() OR m.closes_at <= now())
		ORDER BY x.meetup_until LIMIT 500`)
	if err != nil {
		return n, err
	}
	due, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return n, err
	}
	for _, w := range due {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			g, err := meetupGroupLoad(ctx, tx, w.group, true)
			if err != nil || !g.active() || !g.meetupLive() {
				return err
			}
			mb, err := loadMember(ctx, tx, g.ID, w.customer)
			if err != nil || !mb.in() || mb.MeetupUntil == nil {
				return err
			}
			// signed up a moment ago: the sign-up keeps them (meetupGroupSync)
			var role string
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT status FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2), '')`,
				g.MeetupID, w.customer).Scan(&role); err != nil {
				return err
			}
			if role == "going" || role == "pending" || role == "wait" {
				return a.meetupGroupSync(ctx, tx, g.MeetupID, w.customer)
			}
			if err := meetupLeave(ctx, tx, g, w.customer, "meetup_pre", 0); err != nil {
				return err
			}
			hours := int(mb.MeetupUntil.Sub(mb.JoinedAt).Round(time.Hour) / time.Hour)
			if err := tellMeetupWith(ctx, tx, g.MeetupID, nil, "meetup.group_out", "没报名，已移出活动群：%s。报名后会自动回到群里",
				"Not signed up, so out of the event's group: %s. Sign up and you are back in it", map[string]string{"hours": strconv.Itoa(max(hours, 1))},
				w.customer); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: w.customer}); err != nil {
				return err
			}
			return groupNotify(ctx, tx, g)
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("meetup group %d: %w", w.group, err))
			continue
		}
		n++
	}
	// asking into one whose sign-ups closed: lapsed (HZ79)
	if _, err := a.DB.Exec(ctx, `UPDATE group_join_requests r SET status='expired', decided_at=now() FROM chat_groups g JOIN meetups m ON m.id = g.meetup_id
		WHERE r.group_id = g.id AND r.status = 'pending' AND (m.closes_at <= now() OR m.status NOT IN ('open', 'on'))`); err != nil {
		return n, err
	}
	return n, errors.Join(failed...)
}

// meetupGroupOff is its group when the meetup is called off (HZ90): it says
// so and closes three days after, not to be kept; taken down by the
// platform, it closes now.
func (a *App) meetupGroupOff(ctx context.Context, tx pgx.Tx, meetupID int64, platform bool) error {
	g, err := meetupGroupOf(ctx, tx, meetupID, true)
	if err != nil || g == nil {
		return err
	}
	if platform && !g.own() {
		return dissolveGroup(ctx, tx, g.ID, 0, true, "活动被平台下架")
	}
	if platform {
		return ownDissolve(ctx, tx, g, 0, true, "活动被平台下架")
	}
	if g.MeetupState != "live" {
		return nil
	}
	if err := a.meetupSys(ctx, tx, g, g.OwnerID, ownSysLine{Type: "meetup_off"}); err != nil {
		return err
	}
	return groupNotify(ctx, tx, g)
}
