package app

// The meetup's group (docs/MEETUP_DESIGN.md HZ40–HZ43): a customer's meetup
// may have an own group (owngroups.go) of its host. Those going are in it
// unless they untick it when signing up, and are out of it once they are
// not going; nobody comes in by a link. It closes a week after the meetup
// ends, unless its host keeps it: then it is a plain own group of those who
// said they stay.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// meetupGroupFor: a meetup's group closes so long after the meetup ended (HZ42)
	meetupGroupFor = 7 * 24 * time.Hour
	// meetupGroupWarn: said in the group so long before it closes
	meetupGroupWarn = 24 * time.Hour
)

var (
	errMeetupGroupStore = Err(http.StatusConflict, "MEETUP_GROUP_STORE", "a store's meetup has no group of its own: its fans' group is there")
	errMeetupGroupLink  = Err(http.StatusConflict, "MEETUP_GROUP_LINK", "a meetup's group takes in those going only")
	errMeetupGroupOwner = Err(http.StatusConflict, "MEETUP_GROUP_OWNER", "a meetup's group stays its host's while the meetup's")
	errMeetupGroupKeep  = Err(http.StatusConflict, "MEETUP_GROUP_KEEP", "the group is kept once the meetup is over, and before it closes")
	errMeetupGroupNone  = Err(http.StatusNotFound, "MEETUP_GROUP_NONE", "the meetup has no group")
)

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
}

func (a *App) ownMeetupInfo(ctx context.Context, g *chatGroup, customerID int64) (*OwnMeetupInfo, error) {
	o := &OwnMeetupInfo{State: g.MeetupState}
	var ended *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT m.id, m.code, m.title, m.ended_at,
			coalesce((SELECT x.meetup_stay FROM chat_group_members x WHERE x.group_id=$2 AND x.customer_id=$3), false)
		FROM meetups m WHERE m.id=$1`, g.MeetupID, g.ID, customerID).Scan(&o.ID, &o.Code, &o.Title, &ended, &o.Stay); err != nil {
		return nil, err
	}
	if ended != nil {
		u := ended.Add(meetupGroupFor)
		o.Until = &u
	}
	o.MayKeep = customerID == g.OwnerID && g.MeetupState == "live" && ended != nil && time.Now().Before(ended.Add(meetupGroupFor))
	return o, nil
}

// meetupGroupOf is the meetup's group while it is one; nil when none.
func meetupGroupOf(ctx context.Context, q Querier, meetupID int64, lock bool) (*chatGroup, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM chat_groups WHERE meetup_id=$1 AND status='active' AND meetup_state IN ('live', 'keep')`, meetupID).Scan(&id)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return loadOwnGroup(ctx, q, id, lock)
}

// openMeetupGroup makes the meetup's group (HZ40): its host owns it, those
// going are in it. A meetup has one at a time; a store's has none (HZ43).
func (a *App) openMeetupGroup(ctx context.Context, tx pgx.Tx, m *meetupRow) error {
	if m.HostKind != "customer" {
		return errMeetupGroupStore
	}
	if m.Status != "open" && m.Status != "on" {
		return errMeetupOver
	}
	if g, err := meetupGroupOf(ctx, tx, m.ID, true); err != nil || g != nil {
		return err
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
		m.CustomerID, cutText(m.Title, ownNameMax), m.Country, m.ID).Scan(&id); err != nil {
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
// group its owner closed.
func (a *App) closeMeetupGroup(ctx context.Context, tx pgx.Tx, m *meetupRow) error {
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
	return ownDissolve(ctx, tx, g, m.CustomerID, false, "")
}

// meetupGroupSync puts those of the meetup going in its group and takes the
// rest out (HZ40): after a sign-up, a leave, a host's yes or no, a place
// from the wait list. Its host stays.
func (a *App) meetupGroupSync(ctx context.Context, tx pgx.Tx, meetupID int64, who ...int64) error {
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
		m, err := loadMember(ctx, tx, g.ID, c)
		if err != nil {
			return err
		}
		in := m != nil && m.in()
		switch {
		case want && !in:
			if err := a.meetupGroupAdmit(ctx, tx, g, c); err != nil {
				return err
			}
			changed = true
		case !want && in && status != "going":
			how := "self"
			if status == "removed" || status == "declined" {
				how = "removed"
			}
			if err := ownLeave(ctx, tx, g, c, how, 0); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
				return err
			}
			changed = true
		}
	}
	if changed {
		return notify(ctx, tx, Event{GroupID: g.ID})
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
			meetup_stay=false`,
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
	if err := a.ownSys(ctx, tx, g, customerID, ownSysLine{Type: "join", Who: customerID}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{CustomerID: customerID})
}

// SetMeetupGroup is its host turning the group on or off (HZ40).
func (a *App) SetMeetupGroup(ctx context.Context, customerID, id int64, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostOwn(ctx, tx, asCustomer(customerID), id)
		if err != nil {
			return err
		}
		if on {
			return a.openMeetupGroup(ctx, tx, m)
		}
		return a.closeMeetupGroup(ctx, tx, m)
	})
}

// KeepMeetupGroup is its host keeping the group once the meetup is over
// (HZ42): each member is asked whether they stay; who did not say so is let
// go when the week is up, and it is a plain own group then.
func (a *App) KeepMeetupGroup(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// over, or called off: kept all the same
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
		var ended *time.Time
		if err := tx.QueryRow(ctx, `SELECT ended_at FROM meetups WHERE id=$1`, m.ID).Scan(&ended); err != nil {
			return err
		}
		if g.MeetupState != "live" || ended == nil || !time.Now().Before(ended.Add(meetupGroupFor)) {
			return errMeetupGroupKeep
		}
		// kept, it counts as one of the host's groups (ZQ3)
		q, _, _, err := a.ownQuota(ctx, tx, customerID, m.Country)
		if err != nil {
			return err
		}
		if q.Owned >= q.Max {
			return errOwnLimit("owned", q.Max, q.Newbie)
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET meetup_state='keep' WHERE id=$1`, g.ID); err != nil {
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
	rows, err := a.DB.Query(ctx, `SELECT g.id, m.ended_at <= now() - make_interval(secs => $1) FROM chat_groups g JOIN meetups m ON m.id = g.meetup_id
		WHERE g.status='active' AND g.meetup_state IN ('live', 'keep') AND m.ended_at IS NOT NULL
			AND (m.ended_at <= now() - make_interval(secs => $1) OR g.meetup_warned_at IS NULL AND m.ended_at <= now() - make_interval(secs => $2))
		ORDER BY g.id LIMIT 200`, meetupGroupFor.Seconds(), (meetupGroupFor - meetupGroupWarn).Seconds())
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
			g, err := loadOwnGroup(ctx, tx, d.id, true)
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
				return a.ownSys(ctx, tx, g, g.OwnerID, ownSysLine{Type: t})
			}
			if g.MeetupState == "live" {
				return ownDissolveAs(ctx, tx, g, "auto", "the meetup's group closes a week after it")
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
			return n, err
		}
		n++
	}
	return n, nil
}
