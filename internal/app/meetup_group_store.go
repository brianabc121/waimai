package app

// A store's meetup's group (docs/MEETUP_GROUP_DESIGN.md HZ89): the brand's,
// a 粉丝群 (kind fan) its staff speak in as the store, held by the meetup
// while it lives. As a customer's meetup's group: those going are in it,
// those who only want to come may be in it first on their time, it closes a
// week after the meetup; it is never kept. It is none of the brand's
// groups: its members are in it by the meetup (chat_group_members.brand_id
// empty, so one is in the brand's own 粉丝群 too), it has no code, no joining
// gift, no group coupons, and the brand's counts and lists leave it out.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// meetupGroupLoad is a meetup's group by its id, of either kind.
func meetupGroupLoad(ctx context.Context, q Querier, id int64, lock bool) (*chatGroup, error) {
	var kind string
	if err := q.QueryRow(ctx, `SELECT kind FROM chat_groups WHERE id=$1`, id).Scan(&kind); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if kind == "own" {
		return loadOwnGroup(ctx, q, id, lock)
	}
	return loadGroup(ctx, q, id, lock)
}

// meetupSys is a grey line in a meetup's group: of its host in a
// customer's, of the store (nobody's) in a store's.
func (a *App) meetupSys(ctx context.Context, tx pgx.Tx, g *chatGroup, actor int64, l ownSysLine) error {
	if g.own() {
		return a.ownSys(ctx, tx, g, actor, l)
	}
	b, _ := json.Marshal(l)
	in := GroupSendIn{Kind: "sys", Body: string(b)}
	if _, _, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: g.ID, Author: "staff", In: &in, Status: "published", Quiet: true}); err != nil {
		return err
	}
	return groupNotify(ctx, tx, g)
}

// meetupLeave takes one out of a meetup's group: how is self, removed,
// meetup (the meetup's change took them out) or meetup_pre (their time).
func meetupLeave(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID int64, how string, by int64) error {
	if g.own() {
		return ownLeave(ctx, tx, g, customerID, how, by)
	}
	if err := leaveGroup(ctx, tx, g.ID, customerID, how, by); err != nil {
		return err
	}
	g.Members = max(g.Members-1, 0)
	return nil
}

// meetupDissolve closes a meetup's group in nobody's name.
func meetupDissolve(ctx context.Context, tx pgx.Tx, g *chatGroup, note string) error {
	if g.own() {
		return ownDissolveAs(ctx, tx, g, "auto", note)
	}
	return dissolveGroup(ctx, tx, g.ID, 0, false, note)
}

// meetupTellAdmins says one asks into a meetup's group: to its owner and
// admins in a customer's, to the store in a store's (its pages at once).
func (a *App) meetupTellAdmins(ctx context.Context, tx pgx.Tx, g *chatGroup) error {
	if g.own() {
		return a.ownTellAdmins(ctx, tx, g)
	}
	return groupNotify(ctx, tx, g)
}

// meetupBanned: kept out by the group's owner, or of the brand's groups
// for a store's (chat_group_bans).
func meetupBanned(ctx context.Context, q Querier, g *chatGroup, customerID int64) (bool, error) {
	sql, id := `SELECT EXISTS (SELECT 1 FROM own_group_bans WHERE group_id=$1 AND customer_id=$2)`, g.ID
	if !g.own() {
		sql, id = `SELECT EXISTS (SELECT 1 FROM chat_group_bans WHERE brand_id=$1 AND customer_id=$2)`, g.BrandID
	}
	var banned bool
	err := q.QueryRow(ctx, sql, id, customerID).Scan(&banned)
	return banned, err
}

// openStoreMeetupGroup makes a store meetup's group (HZ89): the brand's,
// named as the meetup, with those going in it; byUser the staff who did.
func (a *App) openStoreMeetupGroup(ctx context.Context, tx pgx.Tx, m *meetupRow, byUser int64) error {
	var cc string
	if err := tx.QueryRow(ctx, `SELECT country_code FROM branches WHERE id=$1`, m.BranchID).Scan(&cc); err != nil {
		return err
	}
	country, err := groupCountryOf(ctx, tx, cc)
	if err != nil {
		return err
	}
	if country.Mode == "closed" {
		return errGroupsOff
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO chat_groups (branch_id, brand_id, name, intro, speak, slow_secs, members, meetup_id, meetup_state)
		VALUES ($1, $2, $3, '', 'all', 0, 0, $4, 'live') RETURNING id`,
		m.BranchID, m.BrandID, clipRunes(m.Title, groupNameMax), m.ID).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE meetups SET group_on=true, updated_at=now() WHERE id=$1`, m.ID); err != nil {
		return err
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "create", By: byUser,
		Detail: map[string]any{"name": m.Title, "meetup": m.ID}}); err != nil {
		return err
	}
	if err := notify(ctx, tx, Event{GroupBranch: m.BranchID}); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT customer_id FROM meetup_people WHERE meetup_id=$1 AND status='going' AND NOT no_group
		ORDER BY updated_at, customer_id`, m.ID)
	if err != nil {
		return err
	}
	going, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	return a.meetupGroupSync(ctx, tx, m.ID, going...)
}

// storeMeetupGroup is the store's meetup's group, to its staff.
func storeMeetupGroup(ctx context.Context, q Querier, branchID, id int64, lock bool) (*meetupRow, *chatGroup, error) {
	m, err := loadMeetup(ctx, q, id, lock)
	if err != nil {
		return nil, nil, err
	}
	if !asStore(branchID, 0).hosts(m) {
		return nil, nil, errMeetupNotHost
	}
	g, err := meetupGroupOf(ctx, q, m.ID, lock)
	if err != nil {
		return nil, nil, err
	}
	if g == nil {
		return nil, nil, errMeetupGroupNone
	}
	return m, g, nil
}

// SetStoreMeetupGroup is the store's group card of its meetup (HZ89): on
// or off, and how it takes those not signed up.
func (a *App) SetStoreMeetupGroup(ctx context.Context, branchID, userID, id int64, in MeetupGroupSet) error {
	return a.setMeetupGroup(ctx, asStore(branchID, userID), id, in)
}

// StoreMeetupGroupPeople is what the store's page of its meetup shows of its group.
func (a *App) StoreMeetupGroupPeople(ctx context.Context, branchID, id int64) (*MeetupGroupPeople, error) {
	_, g, err := storeMeetupGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return nil, err
	}
	return a.meetupGroupPeople(ctx, g)
}

// StoreMeetupGroupAsks lists those asking into a store meetup's group, the oldest first.
func (a *App) StoreMeetupGroupAsks(ctx context.Context, branchID, id int64) ([]OwnRequest, error) {
	_, g, err := storeMeetupGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return nil, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.customer_id, r.note, r.created_at,
			c.created_at > now() - make_interval(days => $3) AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id
				AND `+levelDoneSQL+`)
		FROM group_join_requests r JOIN customers c ON c.id = r.customer_id
		WHERE r.group_id=$1 AND r.status='pending' AND r.created_at > now() - make_interval(hours => $2)
		ORDER BY r.id LIMIT 200`, g.ID, rules.RequestHours, rules.NewbieDays)
	if err != nil {
		return nil, err
	}
	type row struct {
		OwnRequest
		who int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.ID, &x.who, &x.Note, &x.At, &x.New)
	})
	if err != nil {
		return nil, err
	}
	people := make([]int64, len(list))
	for i, x := range list {
		people[i] = x.who
	}
	faces, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	out := make([]OwnRequest, len(list))
	for i, x := range list {
		f := faces[x.who]
		x.Who = GroupWho{Kind: "customer", Handle: f.Handle, Name: f.Name, Avatar: f.Avatar}
		out[i] = x.OwnRequest
	}
	return out, nil
}

// StoreDecideMeetupGroupAsk is the store's yes or no to one asking into its
// meetup's group (HZ79, HZ89), as a customer host's on theirs.
func (a *App) StoreDecideMeetupGroupAsk(ctx context.Context, branchID, userID, id, requestID int64, approve bool) error {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	over := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		over = false
		_, g, err := storeMeetupGroup(ctx, tx, branchID, id, true)
		if err != nil {
			return err
		}
		var who int64
		var at time.Time
		var closed bool
		err = tx.QueryRow(ctx, `SELECT r.customer_id, r.created_at, c.closed_at IS NOT NULL
			FROM group_join_requests r JOIN customers c ON c.id = r.customer_id
			WHERE r.id=$1 AND r.group_id=$2 AND r.status='pending' FOR UPDATE OF r`, requestID, g.ID).Scan(&who, &at, &closed)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// gone before it was answered, and said so (review bea0966 B46…B48-9)
		if closed || time.Since(at) > time.Duration(rules.RequestHours)*time.Hour {
			over = true
			_, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE id=$1`, requestID)
			return err
		}
		if approve && g.PlatformStaffOnly {
			return errOwnPaused
		}
		if err := a.meetupAskDecide(ctx, tx, g, who, approve); err != nil {
			return err
		}
		status, action := "rejected", "reject"
		if approve {
			status, action = "approved", "approve"
		}
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status=$2, decided_at=now() WHERE id=$1`, requestID, status); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, CustomerID: who, Action: action, By: userID}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: who}); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
	if err == nil && over && approve {
		return errRequestOver
	}
	return err
}
