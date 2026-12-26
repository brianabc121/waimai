package app

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Own groups, third part (docs/USER_GROUP_DESIGN.md §7.2, §8): who is in a
// group, and how its owner and admins keep it: admins, muting, putting out,
// banning, deleting a message, handing the group over, closing it. People
// are named by the numbers of their community pages; nobody's customer id
// leaves the server.

// OwnMember is one of a group's members as another member sees them.
type OwnMember struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	Avatar bool   `json:"avatar,omitempty"`
	// Lv: their level, where others may see it (DJ37)
	Lv       int       `json:"lv,omitempty"`
	Role     string    `json:"role"` // owner, admin, member
	Me       bool      `json:"me,omitempty"`
	JoinedAt time.Time `json:"joined_at"`
	// for the owner and the admins only: until when they are muted, who
	// invited them, and whether the account is a few days old
	MutedUntil *time.Time `json:"muted_until,omitempty"`
	InvitedBy  string     `json:"invited_by,omitempty"`
	New        bool       `json:"new,omitempty"`
	// LinkStopped: the brake stopped their link (ZQ17) and nobody opened it again
	LinkStopped bool `json:"link_stopped,omitempty"`
	// in a meetup's group: Pre, not signed up yet; PreUntil, let go then
	// unless they sign up, to themselves and its owner (MEETUP_GROUP_DESIGN HZ85)
	Pre      bool       `json:"pre,omitempty"`
	PreUntil *time.Time `json:"pre_until,omitempty"`
}

// OwnMembers is the list of a group's members (ZQ14).
type OwnMembers struct {
	Members []OwnMember `json:"members"`
	Total   int         `json:"total"`
	// Hidden: the group hides its members, and the reader, a plain member,
	// gets its owner and admins
	Hidden bool   `json:"hidden"`
	Role   string `json:"role"`
	// Fixed: a meetup's group stays its host's, so nobody is offered it
	// (OfferOwnGroup refuses)
	Fixed bool `json:"fixed,omitempty"`
}

// OwnGroupMembers lists the members: the owner, the admins, then the rest
// as they came.
func (a *App) OwnGroupMembers(ctx context.Context, customerID, groupID int64) (*OwnMembers, error) {
	g, err := loadOwnGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	me, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if !me.in() {
		return nil, errNotMember
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &OwnMembers{Members: []OwnMember{}, Total: g.Members, Hidden: g.MembersHidden && !me.admin(), Role: me.Role, Fixed: g.meetupLive()}
	rows, err := a.DB.Query(ctx, `SELECT m.customer_id, m.role, m.nick, m.joined_at, m.muted_until, coalesce(m.invited_by, 0),
			c.created_at > now() - make_interval(days => $3) AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id
				AND `+levelDoneSQL+`),
			EXISTS (SELECT 1 FROM group_links l WHERE l.group_id = m.group_id AND l.customer_id = m.customer_id AND l.revoked_how = 'auto' AND l.reopened_at IS NULL),
			m.meetup_until
		FROM chat_group_members m JOIN customers c ON c.id = m.customer_id
		WHERE m.group_id=$1 AND m.left_at IS NULL AND ($2 OR m.role <> 'member')
		ORDER BY (m.role = 'owner') DESC, (m.role = 'admin') DESC, m.joined_at, m.customer_id LIMIT 600`, groupID, !out.Hidden, rules.NewbieDays)
	if err != nil {
		return nil, err
	}
	type row struct {
		OwnMember
		id, inviter int64
		nick        string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.Role, &x.nick, &x.JoinedAt, &x.MutedUntil, &x.inviter, &x.New, &x.LinkStopped, &x.PreUntil)
	})
	if err != nil {
		return nil, err
	}
	var people []int64
	for _, x := range list {
		people = append(people, x.id, x.inviter)
	}
	faces, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	nicks := map[int64]string{}
	for _, x := range list {
		nicks[x.id] = x.nick
	}
	for _, x := range list {
		f := faces[x.id]
		x.Handle, x.Name, x.Avatar, x.Lv, x.Me = f.Handle, f.Name, f.Avatar, f.Lv, x.id == customerID
		if x.nick != "" {
			x.Name = x.nick
		}
		if x.MutedUntil != nil && !x.MutedUntil.After(time.Now()) {
			x.MutedUntil = nil
		}
		x.Pre = x.PreUntil != nil
		if x.id != customerID && me.Role != "owner" {
			x.PreUntil = nil
		}
		if !me.admin() {
			x.MutedUntil, x.New, x.LinkStopped = nil, false, false
		} else if x.inviter != 0 {
			x.InvitedBy = faces[x.inviter].Name
			if n := nicks[x.inviter]; n != "" {
				x.InvitedBy = n
			}
		}
		out.Members = append(out.Members, x.OwnMember)
	}
	return out, nil
}

// ownTarget is the member of the group a handle names: their id and row.
func ownTarget(ctx context.Context, tx pgx.Tx, groupID int64, handle string) (int64, *groupMember, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&id)
	if isNoRows(err) {
		return 0, nil, ErrNotFound
	}
	if err != nil {
		return 0, nil, err
	}
	m, err := loadMember(ctx, tx, groupID, id)
	if err != nil {
		return 0, nil, err
	}
	if m == nil {
		return 0, nil, ErrNotFound
	}
	return id, m, nil
}

// ownMayManage: the owner keeps everyone, an admin the plain members (§8).
func ownMayManage(actor, target *groupMember) error {
	switch {
	case !actor.admin():
		return errGroupAdminOnly
	case target.in() && target.Role == "owner", target.in() && target.Role == "admin" && actor.Role != "owner":
		return errOutranked
	}
	return nil
}

// SetOwnRole makes a member an admin, or an admin a member again: the owner's alone.
func (a *App) SetOwnRole(ctx context.Context, customerID, groupID int64, handle, role string) error {
	if role != "admin" && role != "member" {
		return ErrValidation("admin or member")
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, true)
		if err != nil {
			return err
		}
		target, t, err := ownTarget(ctx, tx, groupID, handle)
		if err != nil {
			return err
		}
		if !t.in() {
			return ErrNotFound
		}
		if target == customerID || t.Role == role {
			return nil
		}
		action := "demote"
		if role == "admin" {
			action = "promote"
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND role='admin'`, groupID).
				Scan(&n); err != nil {
				return err
			}
			if n >= rules.Admins {
				e := Err(409, "ADMIN_LIMIT", "the group has all the admins it may")
				e.Details = map[string]any{"limit": rules.Admins}
				return e
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET role=$3 WHERE group_id=$1 AND customer_id=$2`, groupID, target, role); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: target, Action: action, ByCustomer: customerID}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: target}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: g.ID})
	})
}

// ownMuteSteps are how long a member can be muted (§8): an hour, a day, a
// week, for good (-1); 0 lets them speak again.
var ownMuteSteps = []int{0, 60, 1440, 10080, -1}

// MuteOwnMember stops a member speaking in the group for a while.
func (a *App) MuteOwnMember(ctx context.Context, customerID, groupID int64, handle string, minutes int) error {
	if !slices.Contains(ownMuteSteps, minutes) {
		return ErrValidation("an hour, a day, a week or for good")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, m, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		target, t, err := ownTarget(ctx, tx, groupID, handle)
		if err != nil {
			return err
		}
		if !t.in() {
			return ErrNotFound
		}
		if target == customerID {
			return ErrValidation("not yourself")
		}
		if err := ownMayManage(m, t); err != nil {
			return err
		}
		action := "mute"
		switch minutes {
		case 0:
			action = "unmute"
			_, err = tx.Exec(ctx, `UPDATE chat_group_members SET muted_until=NULL WHERE group_id=$1 AND customer_id=$2`, groupID, target)
		case -1:
			_, err = tx.Exec(ctx, `UPDATE chat_group_members SET muted_until='9999-12-31' WHERE group_id=$1 AND customer_id=$2`, groupID, target)
		default:
			_, err = tx.Exec(ctx, `UPDATE chat_group_members SET muted_until=now() + make_interval(mins => $3) WHERE group_id=$1 AND customer_id=$2`,
				groupID, target, minutes)
		}
		if err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: target, Action: action, ByCustomer: customerID,
			Detail: map[string]any{"minutes": minutes}}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

// RemoveOwnMember puts a member out: they may come back by a link, unless
// banned, which is for good (§8). Nobody in the group is told (§6.4).
func (a *App) RemoveOwnMember(ctx context.Context, customerID, groupID int64, handle string, ban bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, m, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		target, t, err := ownTarget(ctx, tx, groupID, handle)
		if err != nil {
			return err
		}
		if target == customerID {
			return ErrValidation("not yourself")
		}
		if err := ownMayManage(m, t); err != nil {
			return err
		}
		if !t.in() && !ban {
			return ErrNotFound
		}
		how := "removed"
		if ban {
			how = "banned"
			if _, err := tx.Exec(ctx, `INSERT INTO own_group_bans (group_id, customer_id, by_customer) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
				groupID, target, customerID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='rejected', decided_by=$3, decided_at=now()
				WHERE group_id=$1 AND customer_id=$2 AND status='pending'`, groupID, target, customerID); err != nil {
				return err
			}
		}
		if t.in() {
			if err := ownLeave(ctx, tx, g, target, how, customerID); err != nil {
				return err
			}
		} else if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: target, Action: "ban", ByCustomer: customerID}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: target}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

// OwnBan is one who may not come back into the group.
type OwnBan struct {
	Handle string    `json:"handle"`
	Name   string    `json:"name"`
	Avatar bool      `json:"avatar,omitempty"`
	At     time.Time `json:"at"`
}

// OwnGroupBans lists those banned from the group, for its owner and admins.
func (a *App) OwnGroupBans(ctx context.Context, customerID, groupID int64) ([]OwnBan, error) {
	if _, err := loadOwnGroup(ctx, a.DB, groupID, false); err != nil {
		return nil, err
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if !m.in() {
		return nil, errNotMember
	}
	if !m.admin() {
		return nil, errGroupAdminOnly
	}
	rows, err := a.DB.Query(ctx, `SELECT customer_id, at FROM own_group_bans WHERE group_id=$1 ORDER BY at DESC LIMIT 500`, groupID)
	if err != nil {
		return nil, err
	}
	type row struct {
		id int64
		at time.Time
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.at)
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
	out := make([]OwnBan, len(list))
	for i, x := range list {
		f := faces[x.id]
		out[i] = OwnBan{Handle: f.Handle, Name: f.Name, Avatar: f.Avatar, At: x.at}
	}
	return out, nil
}

// UnbanOwnMember lets someone banned come back by a link.
func (a *App) UnbanOwnMember(ctx context.Context, customerID, groupID int64, handle string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, _, err := ownActor(ctx, tx, groupID, customerID, true, false); err != nil {
			return err
		}
		var target int64
		err := tx.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&target)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM own_group_bans WHERE group_id=$1 AND customer_id=$2`, groupID, target)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: target, Action: "unban", ByCustomer: customerID})
	})
}

// DeleteOwnMsg takes a message of another member away (§8): the owner
// anyone's, an admin a plain member's.
func (a *App) DeleteOwnMsg(ctx context.Context, customerID, groupID, seq int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, m, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		var id int64
		var author *int64
		var status, kind string
		err = tx.QueryRow(ctx, `SELECT id, customer_id, status, kind FROM chat_group_messages WHERE group_id=$1 AND seq=$2 FOR UPDATE`, groupID, seq).
			Scan(&id, &author, &status, &kind)
		if isNoRows(err) || err == nil && (kind == "sys" || status == "removed" || status == "deleted") {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if author != nil && *author != customerID {
			t, err := loadMember(ctx, tx, groupID, *author)
			if err != nil {
				return err
			}
			if t != nil {
				if err := ownMayManage(m, t); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET status='deleted', deleted_by='admin', gone_at=now(), changed_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := groupLastGone(ctx, tx, id); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: deref(author), Action: "delete", ByCustomer: customerID,
			Detail: map[string]any{"seq": seq, "kind": kind}}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

// ---- leaving, handing over, closing ----

// ownLeave takes a member out of an own group: how is self, removed or
// banned, by the owner or admin who did it. Their link dies with it.
func ownLeave(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID int64, how string, by int64) error {
	return ownLeaveAs(ctx, tx, g, customerID, how, by, false)
}

// ownLeaveAs is ownLeave, in the platform's name when it took them out (ZQ27).
func ownLeaveAs(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID int64, how string, by int64, platform bool) error {
	// one in a meetup's group before signing up: signing up brings them back (MEETUP_GROUP_DESIGN HZ77, HZ84)
	var pre bool
	err := tx.QueryRow(ctx, `UPDATE chat_group_members x SET left_at=now(), left_how=$3, notify=false, role='member', meetup_until=NULL,
			meetup_warned=false
		FROM chat_group_members was WHERE was.group_id = x.group_id AND was.customer_id = x.customer_id
			AND x.group_id=$1 AND x.customer_id=$2 AND x.left_at IS NULL
		RETURNING was.meetup_until IS NOT NULL`, g.ID, customerID, how).Scan(&pre)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET members = greatest(members - 1, 0),
		transfer_to = CASE WHEN transfer_to = $2 THEN NULL ELSE transfer_to END,
		transfer_at = CASE WHEN transfer_to = $2 THEN NULL ELSE transfer_at END WHERE id=$1`, g.ID, customerID); err != nil {
		return err
	}
	g.Members = max(g.Members-1, 0)
	if _, err := tx.Exec(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='left' WHERE group_id=$1 AND customer_id=$2 AND revoked_at IS NULL`,
		g.ID, customerID); err != nil {
		return err
	}
	// out of a meetup's group, by themselves or its owner: the meetup's next change does not put them back (HZ40)
	if g.meetupLive() && !pre {
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET no_group=true WHERE meetup_id=$1 AND customer_id=$2`, g.MeetupID, customerID); err != nil {
			return err
		}
	}
	action := map[string]string{"self": "leave", "removed": "remove", "banned": "ban", "meetup": "leave", "meetup_pre": "leave"}[how]
	return groupLog(ctx, tx, groupLogIn{GroupID: g.ID, CustomerID: customerID, Action: action, ByCustomer: by, Platform: platform})
}

// leaveOwnGroup is a member leaving: nobody in the group is told. Its owner
// hands it over first, or closes it; alone in it, leaving closes it.
func (a *App) leaveOwnGroup(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID int64) error {
	m, err := loadMember(ctx, tx, g.ID, customerID)
	if err != nil {
		return err
	}
	if !m.in() {
		return nil
	}
	if m.Role == "owner" && g.active() {
		if g.Members > 1 {
			return errOwnerLeave
		}
		return ownDissolve(ctx, tx, g, customerID, false, "")
	}
	if err := ownLeave(ctx, tx, g, customerID, "self", 0); err != nil {
		return err
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// ownDissolve closes an own group: everyone is out, its links are dead, and
// those who were in it can read it for a while (§7.6).
func ownDissolve(ctx context.Context, tx pgx.Tx, g *chatGroup, by int64, platform bool, note string) error {
	how := "owner"
	if platform {
		how = "platform"
	}
	return ownClose(ctx, tx, g, by, how, note)
}

// ownDissolveAs closes a group in nobody's name: how is auto (left empty),
// idle (its owner alone and silent, ZQ16) or country (closed to own groups,
// ZQ28). The group keeps "auto" of all three; its record says which.
func ownDissolveAs(ctx context.Context, tx pgx.Tx, g *chatGroup, how, note string) error {
	return ownClose(ctx, tx, g, 0, how, note)
}

// ownClose: how is owner, platform (counted against its owner, ZQ25) or one
// of those nobody did (ownDissolveAs).
func ownClose(ctx context.Context, tx pgx.Tx, g *chatGroup, by int64, how, note string) error {
	if !g.active() {
		return nil
	}
	platform := how != "owner"
	kept := how
	if how != "owner" && how != "platform" {
		kept = "auto"
	}
	rows, err := tx.Query(ctx, `UPDATE chat_group_members SET left_at=now(), left_how='dissolved', notify=false
		WHERE group_id=$1 AND left_at IS NULL RETURNING customer_id`, g.ID)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET status='dissolved', dissolved_at=now(), dissolved_note=$2, dissolved_how=$3, members=0, muted_until=NULL,
		transfer_to=NULL, transfer_at=NULL, joins_paused_at=NULL, joins_paused_how='' WHERE id=$1`, g.ID, cutText(note, 300), kept); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='admin' WHERE group_id=$1 AND revoked_at IS NULL`, g.ID); err != nil {
		return err
	}
	// a meetup's group closed by its owner or the platform: the meetup has none now (HZ40)
	if g.meetupLive() {
		if _, err := tx.Exec(ctx, `UPDATE meetups SET group_on=false, updated_at=now() WHERE id=$1 AND group_on`, g.MeetupID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE group_id=$1 AND status='pending'`, g.ID); err != nil {
		return err
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, Action: "dissolve", ByCustomer: by, Platform: platform,
		Detail: map[string]any{"note": note, "members": len(people), "how": how}}); err != nil {
		return err
	}
	now := time.Now()
	g.Status, g.Members, g.DissolvedAt, g.JoinsPausedAt, g.JoinsPausedHow = "dissolved", 0, &now, nil, ""
	for _, c := range people {
		if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
			return err
		}
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// DissolveOwnGroup is the owner closing their group.
func (a *App) DissolveOwnGroup(ctx context.Context, customerID, groupID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, true)
		if err != nil {
			return err
		}
		return ownDissolve(ctx, tx, g, customerID, false, "")
	})
}

// ownHandOver makes another member the owner; the one before stays, a member.
func (a *App) ownHandOver(ctx context.Context, tx pgx.Tx, g *chatGroup, from, to int64) error {
	return a.ownHandOverBy(ctx, tx, g, from, to, "")
}

// ownHandOverBy is ownHandOver; with a why the group went on by itself
// (owner_muted: the platform muted its owner for good, ZQ16), which its
// record keeps in the platform's name.
func (a *App) ownHandOverBy(ctx context.Context, tx pgx.Tx, g *chatGroup, from, to int64, why string) error {
	// the old owner first: a group has one owner at any moment
	if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET role='member' WHERE group_id=$1 AND customer_id=$2`, g.ID, from); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET role='owner' WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL`, g.ID, to); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET owner_id=$2, transfer_to=NULL, transfer_at=NULL WHERE id=$1`, g.ID, to); err != nil {
		return err
	}
	g.OwnerID, g.TransferTo, g.TransferAt = to, 0, nil
	line := groupLogIn{GroupID: g.ID, CustomerID: to, Action: "transfer", ByCustomer: from}
	if why != "" {
		line.ByCustomer, line.Platform, line.Detail = 0, true, map[string]any{"why": why}
	}
	if err := groupLog(ctx, tx, line); err != nil {
		return err
	}
	if err := a.ownSys(ctx, tx, g, to, ownSysLine{Type: "owner", Who: to}); err != nil {
		return err
	}
	for _, c := range []int64{from, to} {
		if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
			return err
		}
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// OfferOwnGroup is the owner offering the group to a member (§8): it is
// theirs when they say yes. An empty handle takes the offer back.
func (a *App) OfferOwnGroup(ctx context.Context, customerID, groupID int64, handle string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, true)
		if err != nil {
			return err
		}
		if g.meetupLive() && handle != "" {
			return errMeetupGroupOwner
		}
		if handle == "" {
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET transfer_to=NULL, transfer_at=NULL WHERE id=$1`, groupID); err != nil {
				return err
			}
			return notify(ctx, tx, Event{GroupID: groupID})
		}
		target, t, err := ownTarget(ctx, tx, groupID, handle)
		if err != nil {
			return err
		}
		if !t.in() {
			return ErrNotFound
		}
		if target == customerID {
			return ErrValidation("not yourself")
		}
		if err := ownMayTake(ctx, tx, target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET transfer_to=$2, transfer_at=now() WHERE id=$1`, groupID, target); err != nil {
			return err
		}
		if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "transfer", CustomerID: target}, 0); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: target}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

// AnswerOwnOffer is the member offered the group taking it, or not.
func (a *App) AnswerOwnOffer(ctx context.Context, customerID, groupID int64, accept bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, false, false)
		if err != nil {
			return err
		}
		if g.TransferTo != customerID {
			return ErrNotFound
		}
		if !accept {
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET transfer_to=NULL, transfer_at=NULL WHERE id=$1`, groupID); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: g.OwnerID}); err != nil {
				return err
			}
			return notify(ctx, tx, Event{GroupID: groupID})
		}
		if err := ownMayTake(ctx, tx, customerID); err != nil {
			return err
		}
		return a.ownHandOver(ctx, tx, g, g.OwnerID, customerID)
	})
}

// ownGroupQuit takes a customer whose account closes out of a group
// customers made (ZQ16); false when the group is a store's. A group they
// own goes to its oldest admin, or its oldest member; one they are alone
// in closes.
func (a *App) ownGroupQuit(ctx context.Context, tx pgx.Tx, groupID, customerID int64) (bool, error) {
	g, err := loadOwnGroup(ctx, tx, groupID, true)
	if err == ErrNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m, err := loadMember(ctx, tx, groupID, customerID)
	if err != nil || !m.in() {
		return true, err
	}
	if m.Role == "owner" && g.meetupLive() {
		// a meetup's group goes nowhere else: it is its host's (HZ40)
		return true, ownDissolve(ctx, tx, g, customerID, false, "")
	}
	if m.Role == "owner" {
		next, _, err := ownNextOwner(ctx, tx, groupID, customerID)
		if err != nil {
			return true, err
		}
		if next == 0 {
			return true, ownDissolve(ctx, tx, g, customerID, false, "")
		}
		if err := a.ownHandOver(ctx, tx, g, customerID, next); err != nil {
			return true, err
		}
	}
	if err := ownLeave(ctx, tx, g, customerID, "self", 0); err != nil {
		return true, err
	}
	return true, notify(ctx, tx, Event{GroupID: groupID})
}
