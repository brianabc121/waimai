package app

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Own groups, second part (docs/USER_GROUP_DESIGN.md §6): nobody is put
// into a group (ZQ8). A member who may invite has a link of their own,
// /j/<code>; whoever opens it sees the group's page first and comes in
// themselves, or asks to where the group looks at who comes (ZQ12).

// OwnLink is a member's link into a group.
type OwnLink struct {
	Code      string     `json:"code"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	MaxUses   int        `json:"max_uses"`
	Uses      int        `json:"uses"`
}

type ownLinkRow struct {
	ID, GroupID, CustomerID int64
	OwnLink
	RevokedAt *time.Time
}

// live: the link still lets people in.
func (l *ownLinkRow) live() bool {
	return l.RevokedAt == nil && (l.ExpiresAt == nil || l.ExpiresAt.After(time.Now())) && (l.MaxUses == 0 || l.Uses < l.MaxUses)
}

const ownLinkCols = `l.id, l.group_id, l.customer_id, l.code, l.expires_at, l.max_uses, l.uses, l.revoked_at`

func scanOwnLink(row pgx.Row) (*ownLinkRow, error) {
	var l ownLinkRow
	err := row.Scan(&l.ID, &l.GroupID, &l.CustomerID, &l.Code, &l.ExpiresAt, &l.MaxUses, &l.Uses, &l.RevokedAt)
	if isNoRows(err) {
		return nil, nil
	}
	return &l, err
}

func newOwnCode() string {
	b := make([]byte, 12)
	for i := range b {
		b[i] = groupCodeLetters[rand.IntN(len(groupCodeLetters))]
	}
	return string(b)
}

// OwnGroupLink is the member's own link (ZQ9), made the first time it is
// asked for and again when the old one ran out.
func (a *App) OwnGroupLink(ctx context.Context, customerID, groupID int64) (*OwnLink, error) {
	var out *OwnLink
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		g, m, err := ownActor(ctx, tx, groupID, customerID, false, false)
		if err != nil {
			return err
		}
		if g.meetupLive() {
			return errMeetupGroupLink
		}
		if !m.admin() && !g.InviteByMembers {
			return errInviteOff
		}
		if mode, err := ownCountryMode(ctx, tx, g.Country); err != nil {
			return err
		} else if mode == "closed" {
			return errGroupsOff
		}
		if g.PlatformStaffOnly {
			return errOwnPaused
		}
		// stopped by the brake (ZQ17): no new one until the owner or an admin says so; their own they open by asking
		if stopped, err := ownLinkStopped(ctx, tx, groupID, customerID); err != nil {
			return err
		} else if stopped {
			if !m.admin() {
				return errLinkStopped
			}
			if _, err := tx.Exec(ctx, `UPDATE group_links SET reopened_at=now() WHERE group_id=$1 AND customer_id=$2 AND revoked_how='auto' AND reopened_at IS NULL`,
				groupID, customerID); err != nil {
				return err
			}
		}
		l, err := scanOwnLink(tx.QueryRow(ctx, `SELECT `+ownLinkCols+` FROM group_links l
			WHERE l.group_id=$1 AND l.customer_id=$2 AND l.revoked_at IS NULL FOR UPDATE`, groupID, customerID))
		if err != nil {
			return err
		}
		if l != nil && !l.live() {
			if _, err := tx.Exec(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='expired' WHERE id=$1`, l.ID); err != nil {
				return err
			}
			l = nil
		}
		if l == nil {
			for range 5 {
				l, err = scanOwnLink(tx.QueryRow(ctx, `INSERT INTO group_links AS l (code, group_id, customer_id, expires_at, max_uses)
					VALUES ($1,$2,$3, CASE WHEN $4 = 0 THEN NULL ELSE now() + make_interval(days => $4) END, $5)
					ON CONFLICT (code) DO NOTHING RETURNING `+ownLinkCols, newOwnCode(), groupID, customerID, g.LinkDays, g.LinkMax))
				if err != nil {
					return err
				}
				if l != nil {
					break
				}
			}
			if l == nil {
				return fmt.Errorf("own groups: no free code")
			}
		}
		out = &l.OwnLink
		return nil
	})
	return out, err
}

// ResetOwnLinks ends every link of the group at once (ZQ10): the old ones
// stop working, and each member's next is a new one.
func (a *App) ResetOwnLinks(ctx context.Context, customerID, groupID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, _, err := ownActor(ctx, tx, groupID, customerID, true, false); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='reset' WHERE group_id=$1 AND revoked_at IS NULL`, groupID)
		if err != nil {
			return err
		}
		return groupLog(ctx, tx, groupLogIn{GroupID: groupID, Action: "link_reset", ByCustomer: customerID,
			Detail: map[string]any{"links": tag.RowsAffected()}})
	})
}

// RevokeOwnLink ends one member's link (ZQ9); they can ask for another.
func (a *App) RevokeOwnLink(ctx context.Context, customerID, groupID int64, handle string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, m, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		target, t, err := ownTarget(ctx, tx, groupID, handle)
		if err != nil {
			return err
		}
		if target != customerID {
			if err := ownMayManage(m, t); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='admin' WHERE group_id=$1 AND customer_id=$2 AND revoked_at IS NULL`,
			groupID, target); err != nil {
			return err
		}
		return groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: target, Action: "link_revoke", ByCustomer: customerID})
	})
}

// ---- the page of a link ----

// OwnJoinInfo is the page /j/<code> (ZQ11): the group before one is in it.
type OwnJoinInfo struct {
	Code string `json:"code"`
	// State: ok; gone (the link is dead or the group closed); full; closed
	// (no groups in this country); paused; nojoin (it takes nobody in for
	// now); banned; member; pending (they asked and wait); wait (refused lately)
	State    string        `json:"state"`
	SignedIn bool          `json:"signed_in"`
	Group    *OwnJoinGroup `json:"group,omitempty"`
	// GroupID: theirs to open, when they are in it
	GroupID  int64 `json:"group_id,omitempty"`
	WaitDays int   `json:"wait_days,omitempty"`
}

// OwnJoinGroup is what the page says of the group: nothing said in it.
type OwnJoinGroup struct {
	Name    string     `json:"name"`
	Intro   string     `json:"intro"`
	Avatar  string     `json:"avatar,omitempty"`
	Faces   []PostFace `json:"faces,omitempty"`
	Members int        `json:"members"`
	Max     int        `json:"max"`
	// Days since it was made; Fresh: made less than a day ago, said in red
	Days     int    `json:"days"`
	Fresh    bool   `json:"fresh"`
	Owner    string `json:"owner"`
	Inviter  string `json:"inviter"`
	Approval bool   `json:"approval"`
	// Reported: someone reported the group, or something said in it, this week (said in red)
	Reported bool `json:"reported,omitempty"`
}

// ownLinkByCode finds a link by what /j/ carries.
func ownLinkByCode(ctx context.Context, q Querier, code string, lock bool) (*ownLinkRow, error) {
	sql := `SELECT ` + ownLinkCols + ` FROM group_links l WHERE l.code=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scanOwnLink(q.QueryRow(ctx, sql, strings.ToLower(strings.TrimSpace(code))))
}

// ownLinkOpen says why a link lets nobody in now, "" when it does: its own
// state, its member's (in the group still, and allowed to invite), and the
// group's.
func ownLinkOpen(ctx context.Context, q Querier, g *chatGroup, l *ownLinkRow) (string, error) {
	if !g.active() || !l.live() {
		return "gone", nil
	}
	im, err := loadMember(ctx, q, g.ID, l.CustomerID)
	if err != nil {
		return "", err
	}
	if !im.in() || !(im.admin() || g.InviteByMembers) {
		return "gone", nil
	}
	mode, err := ownCountryMode(ctx, q, g.Country)
	if err != nil {
		return "", err
	}
	switch {
	case mode == "closed":
		return "closed", nil
	case g.PlatformStaffOnly:
		return "paused", nil
	case g.JoinsPausedAt != nil:
		return "nojoin", nil
	}
	return "", nil
}

// OwnJoinInfoOf answers the page of a link; customerID 0 is someone not signed in.
func (a *App) OwnJoinInfoOf(ctx context.Context, code string, customerID int64) (*OwnJoinInfo, error) {
	out := &OwnJoinInfo{Code: strings.ToLower(strings.TrimSpace(code)), SignedIn: customerID != 0, State: "gone"}
	l, err := ownLinkByCode(ctx, a.DB, code, false)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, ErrNotFound
	}
	g, err := loadOwnGroup(ctx, a.DB, l.GroupID, false)
	if err == ErrNotFound {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	if customerID != 0 {
		m, err := loadMember(ctx, a.DB, g.ID, customerID)
		if err != nil {
			return nil, err
		}
		if m.in() && g.active() {
			out.State, out.GroupID = "member", g.ID
		}
	}
	if out.State != "member" {
		if out.State, err = ownLinkOpen(ctx, a.DB, g, l); err != nil {
			return nil, err
		}
		// a dead link says nothing of the group it led to
		if out.State == "gone" || out.State == "closed" {
			return out, nil
		}
	}
	most, err := ownMaxMembers(ctx, a.DB, rules, g)
	if err != nil {
		return nil, err
	}
	people := []int64{g.OwnerID, l.CustomerID}
	faces, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	names, err := ownNames(ctx, a.DB, g.ID, people)
	if err != nil {
		return nil, err
	}
	nameOf := func(id int64) string {
		if n := names[id].Nick; n != "" {
			return n
		}
		return faces[id].Name
	}
	age := time.Since(g.CreatedAt)
	out.Group = &OwnJoinGroup{Name: g.Name, Intro: g.Intro, Avatar: ownAvatar(g), Members: g.Members, Max: most,
		Days: int(age.Hours() / 24), Fresh: age < 24*time.Hour, Owner: nameOf(g.OwnerID), Inviter: nameOf(l.CustomerID), Approval: g.JoinApproval}
	// the group's picture, when it has none of its own: its owner and the one who invites (both named on the page)
	if g.Avatar == "" {
		out.Group.Faces = []PostFace{faces[g.OwnerID]}
		if l.CustomerID != g.OwnerID {
			out.Group.Faces = append(out.Group.Faces, faces[l.CustomerID])
		}
	}
	if n, err := ownReporters(ctx, a.DB, g.ID); err != nil {
		return nil, err
	} else if n > 0 {
		out.Group.Reported = true
	}
	if out.State != "" {
		return out, nil
	}
	out.State = "ok"
	if g.Members >= most {
		out.State = "full"
	}
	if customerID == 0 {
		return out, nil
	}
	var banned, pending bool
	var refused *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM own_group_bans WHERE group_id=$1 AND customer_id=$2),
			EXISTS (SELECT 1 FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='pending' AND created_at > now() - make_interval(hours => $3)),
			(SELECT max(decided_at) FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='rejected')`,
		g.ID, customerID, rules.RequestHours).Scan(&banned, &pending, &refused); err != nil {
		return nil, err
	}
	switch {
	case banned:
		out.State, out.Group = "banned", nil
	case pending:
		out.State = "pending"
	case refused != nil && time.Since(*refused) < time.Duration(rules.RejectDays)*24*time.Hour:
		out.State = "wait"
		out.WaitDays = int((time.Duration(rules.RejectDays)*24*time.Hour-time.Since(*refused)).Hours()/24) + 1
	}
	return out, nil
}

// ---- coming in ----

// OwnJoinIn is a customer opening a link and saying "join".
type OwnJoinIn struct {
	Code string `json:"code"`
	// Note: a line to the owner, where the group looks at who comes
	Note string `json:"note"`
}

// OwnJoined is where the customer is now.
type OwnJoined struct {
	GroupID int64 `json:"group_id,omitempty"`
	Already bool  `json:"already,omitempty"`
	// Pending: they asked, and the owner or an admin will say
	Pending bool `json:"pending,omitempty"`
}

func errJoinWait(days int) *Error {
	e := Err(http.StatusConflict, "JOIN_WAIT", "you asked lately; try again later")
	e.Details = map[string]any{"days": days}
	return e
}

// ownJoinLimits checks how many own groups the customer is in and came into
// today (ZQ3); a meetup's group is neither (review d70f746 B48-13).
func ownJoinLimits(ctx context.Context, q Querier, rules OwnRules, customerID int64) error {
	var inNow, today int
	if err := q.QueryRow(ctx, `SELECT (`+ownInCount+`),
			(SELECT count(*) FROM chat_group_log l JOIN chat_groups g ON g.id = l.group_id AND g.kind = 'own'
				WHERE l.customer_id=$1 AND l.action='join' AND l.source='link' AND l.at > now() - interval '1 day')`, customerID).Scan(&inNow, &today); err != nil {
		return err
	}
	if today >= rules.JoinsPerDay {
		return errDailyLimit("joins", rules.JoinsPerDay)
	}
	if inNow >= rules.MaxIn {
		e := Err(http.StatusConflict, "GROUP_TOO_MANY", "you are in too many groups; leave one first")
		e.Details = map[string]any{"limit": rules.MaxIn}
		return e
	}
	return nil
}

// JoinOwnGroup lets a customer into the group of a link, or notes that they
// ask to come in (§6).
func (a *App) JoinOwnGroup(ctx context.Context, customerID int64, in OwnJoinIn) (*OwnJoined, error) {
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
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &OwnJoined{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one customer's joins one at a time: limits counted twice would let two through
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
			return err
		}
		// the group before its link, as everything that changes a group takes them
		peek, err := ownLinkByCode(ctx, tx, in.Code, false)
		if err != nil {
			return err
		}
		if peek == nil {
			return errLinkGone
		}
		g, err := loadOwnGroup(ctx, tx, peek.GroupID, true)
		if err == ErrNotFound {
			return errLinkGone
		}
		if err != nil {
			return err
		}
		l, err := ownLinkByCode(ctx, tx, in.Code, true)
		if err != nil {
			return err
		}
		if l == nil {
			return errLinkGone
		}
		m, err := loadMember(ctx, tx, g.ID, customerID)
		if err != nil {
			return err
		}
		if m.in() && g.active() {
			out.GroupID, out.Already = g.ID, true
			return nil
		}
		why, err := ownLinkOpen(ctx, tx, g, l)
		if err != nil {
			return err
		}
		switch why {
		case "gone":
			return errLinkGone
		case "closed":
			return errGroupsOff
		case "paused":
			return errOwnPaused
		case "nojoin":
			return errJoinsPaused
		}
		var banned bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM own_group_bans WHERE group_id=$1 AND customer_id=$2)`, g.ID, customerID).
			Scan(&banned); err != nil {
			return err
		}
		if banned {
			return errOwnBanned
		}
		w, err := a.writer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if w.off {
			return errCommunityOff
		}
		if err := ownJoinLimits(ctx, tx, rules, customerID); err != nil {
			return err
		}
		most, err := ownMaxMembers(ctx, tx, rules, g)
		if err != nil {
			return err
		}
		if g.Members >= most {
			return errGroupFull
		}
		// one who came into group after group within the hour asks at the next, whatever the group (ZQ17)
		lately, err := ownJoinsLately(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if !g.JoinApproval && lately < rules.JoinsHour {
			out.GroupID = g.ID
			if err := a.ownAdmit(ctx, tx, g, customerID, l.CustomerID, l.ID); err != nil {
				return err
			}
			return a.ownLinkBrake(ctx, tx, rules, g, l.ID)
		}
		// the group looks at who comes: they ask once a day, and not for a while after a no (ZQ12)
		var pending bool
		var refused, asked *time.Time
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='pending'
					AND created_at > now() - make_interval(hours => $3)),
				(SELECT max(decided_at) FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='rejected'),
				(SELECT max(created_at) FROM group_join_requests WHERE group_id=$1 AND customer_id=$2)`,
			g.ID, customerID, rules.RequestHours).Scan(&pending, &refused, &asked); err != nil {
			return err
		}
		out.Pending = true
		if pending {
			return nil
		}
		if wait := time.Duration(rules.RejectDays) * 24 * time.Hour; refused != nil && time.Since(*refused) < wait {
			return errJoinWait(int((wait-time.Since(*refused)).Hours()/24) + 1)
		}
		if asked != nil && time.Since(*asked) < 24*time.Hour {
			return errDailyLimit("join_requests", 1)
		}
		// one left waiting past its hours makes room for the next
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE group_id=$1 AND customer_id=$2 AND status='pending'`,
			g.ID, customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO group_join_requests (group_id, customer_id, link_id, note) VALUES ($1,$2,$3,$4)`,
			g.ID, customerID, l.ID, in.Note); err != nil {
			return err
		}
		return a.ownTellAdmins(ctx, tx, g)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ownTellAdmins tells the group's owner and admins that someone waits to
// come in: their pages at once, a push once an hour for a group (ZQ12).
func (a *App) ownTellAdmins(ctx context.Context, tx pgx.Tx, g *chatGroup) error {
	rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND role <> 'member'`, g.ID)
	if err != nil {
		return err
	}
	admins, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, c := range admins {
		if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE chat_groups SET requests_told_at=now() WHERE id=$1
		AND (requests_told_at IS NULL OR requests_told_at < now() - interval '1 hour')`, g.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: g.ID, To: "request"}, groupAlertAfter); err != nil {
			return err
		}
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// ownAdmit puts a customer into the group: by a link (inviter its member),
// straight or after the owner's yes. The group says who came, and by whom (§6.4).
func (a *App) ownAdmit(ctx context.Context, tx pgx.Tx, g *chatGroup, customerID, inviter, linkID int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, source, read_seq, role, invited_by, link_id)
		VALUES ($1,$2,'link',$3,'member',nullif($4,0),nullif($5,0))
		ON CONFLICT (group_id, customer_id) DO UPDATE SET left_at=NULL, left_how='', joined_at=now(), source='link', role='member',
			read_seq=greatest(chat_group_members.read_seq, $3), alert_seq=0, notice_seen_at=NULL, notify_mode='',
			invited_by=nullif($4,0), link_id=nullif($5,0)`,
		g.ID, customerID, g.LastSeq, inviter, linkID); err != nil {
		return err
	}
	// in now: what they asked for is had, and does not wait to let them in
	// again once they are out (review d70f746 B48-4)
	if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE group_id=$1 AND customer_id=$2 AND status='pending'`,
		g.ID, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET members = members + 1 WHERE id=$1`, g.ID); err != nil {
		return err
	}
	g.Members++
	if linkID != 0 {
		if _, err := tx.Exec(ctx, `UPDATE group_links SET uses = uses + 1 WHERE id=$1`, linkID); err != nil {
			return err
		}
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, CustomerID: customerID, Action: "join", Source: "link", ByCustomer: inviter,
		Detail: map[string]any{"link": linkID}}); err != nil {
		return err
	}
	// the one who invited is named while they are still in the group
	by := inviter
	if im, err := loadMember(ctx, tx, g.ID, inviter); err != nil {
		return err
	} else if !im.in() {
		by = 0
	}
	if err := a.ownSys(ctx, tx, g, customerID, ownSysLine{Type: "join", By: by, Who: customerID}); err != nil {
		return err
	}
	if err := notify(ctx, tx, Event{CustomerID: customerID}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// ---- those who ask to come in ----

// OwnRequest is one who waits to be let in, as the owner and admins see them.
type OwnRequest struct {
	ID   int64    `json:"id"`
	Who  GroupWho `json:"who"`
	Note string   `json:"note"`
	// Inviter: whose link they used; New: an account of a few days
	Inviter string    `json:"inviter"`
	New     bool      `json:"new"`
	At      time.Time `json:"at"`
}

// OwnGroupRequests lists those who wait, the oldest first.
func (a *App) OwnGroupRequests(ctx context.Context, customerID, groupID int64) ([]OwnRequest, error) {
	g, err := loadOwnGroup(ctx, a.DB, groupID, false)
	if err != nil {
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
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.customer_id, r.note, coalesce(l.customer_id, 0), r.created_at,
			c.created_at > now() - make_interval(days => $3) AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id
				AND `+levelDoneSQL+`)
		FROM group_join_requests r JOIN customers c ON c.id = r.customer_id AND c.closed_at IS NULL LEFT JOIN group_links l ON l.id = r.link_id
		WHERE r.group_id=$1 AND r.status='pending' AND r.created_at > now() - make_interval(hours => $2)
		ORDER BY r.id LIMIT 200`, g.ID, rules.RequestHours, rules.NewbieDays)
	if err != nil {
		return nil, err
	}
	type row struct {
		OwnRequest
		who, inviter int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.ID, &x.who, &x.Note, &x.inviter, &x.At, &x.New)
	})
	if err != nil {
		return nil, err
	}
	var people []int64
	for _, x := range list {
		people = append(people, x.who, x.inviter)
	}
	faces, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	names, err := ownNames(ctx, a.DB, g.ID, people)
	if err != nil {
		return nil, err
	}
	out := make([]OwnRequest, len(list))
	for i, x := range list {
		f := faces[x.who]
		x.Who = GroupWho{Kind: "customer", Handle: f.Handle, Name: f.Name, Avatar: f.Avatar}
		if x.inviter != 0 {
			x.Inviter = faces[x.inviter].Name
			if n := names[x.inviter].Nick; n != "" {
				x.Inviter = n
			}
		}
		out[i] = x.OwnRequest
	}
	return out, nil
}

// ownTakes says a group customers made takes people in now: not one the
// platform paused or stopped taking people in, nor one of a closed country.
func ownTakes(ctx context.Context, q Querier, g *chatGroup) error {
	switch {
	case g.PlatformStaffOnly:
		return errOwnPaused
	case g.JoinsPausedAt != nil:
		return errJoinsPaused
	}
	if mode, err := ownCountryMode(ctx, q, g.Country); err != nil {
		return err
	} else if mode == "closed" {
		return errGroupsOff
	}
	return nil
}

// ownBanned: taken out for good, by its owner, an admin or the platform.
func ownBanned(ctx context.Context, q Querier, groupID, customerID int64) (is bool, err error) {
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM own_group_bans WHERE group_id=$1 AND customer_id=$2)`, groupID, customerID).Scan(&is)
	return is, err
}

// errTheyBanned is said to the one letting them in
var errTheyBanned = Err(http.StatusConflict, "THEY_BANNED", "they were taken out of the group for good")

// errRequestOver: they asked too long ago, or closed their account since
var errRequestOver = Err(http.StatusConflict, "REQUEST_OVER", "this request is over; they can ask again")

// DecideOwnRequest lets one who asked in, or says no; they are not told why.
// One that waited past its time lets nobody in, and it says so (review
// d70f746 B48-20).
func (a *App) DecideOwnRequest(ctx context.Context, customerID, groupID, requestID int64, approve bool) error {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	over := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		var who int64
		var linkID, inviter *int64
		var at time.Time
		var closed bool
		err = tx.QueryRow(ctx, `SELECT r.customer_id, r.link_id, l.customer_id, r.created_at, c.closed_at IS NOT NULL
			FROM group_join_requests r JOIN customers c ON c.id = r.customer_id
			LEFT JOIN group_links l ON l.id = r.link_id WHERE r.id=$1 AND r.group_id=$2 AND r.status='pending' FOR UPDATE OF r`,
			requestID, groupID).Scan(&who, &linkID, &inviter, &at, &closed)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if closed || time.Since(at) > time.Duration(rules.RequestHours)*time.Hour {
			over = true
			_, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE id=$1`, requestID)
			return err
		}
		status, action := "rejected", "reject"
		if approve {
			status, action = "approved", "approve"
		}
		if approve {
			// those who asked wait on while the group takes nobody in, or its
			// country is closed (USER_GROUP_DESIGN §20.3, ZQ24, ZQ28)
			if err := ownTakes(ctx, tx, g); err != nil {
				return err
			}
			if banned, err := ownBanned(ctx, tx, groupID, who); err != nil {
				return err
			} else if banned {
				return errTheyBanned
			}
		}
		if g.meetupLive() {
			// into a meetup's group before signing up (MEETUP_GROUP_DESIGN HZ79)
			if err := a.meetupAskDecide(ctx, tx, g, who, approve); err != nil {
				return err
			}
		} else if approve {
			most, err := ownMaxMembers(ctx, tx, rules, g)
			if err != nil {
				return err
			}
			if g.Members >= most {
				return errGroupFull
			}
			var inNow int
			if err := tx.QueryRow(ctx, ownInCount, who).Scan(&inNow); err != nil {
				return err
			}
			if inNow >= rules.MaxIn {
				return Err(http.StatusConflict, "THEY_TOO_MANY", "they are in too many groups now")
			}
			if m, err := loadMember(ctx, tx, groupID, who); err != nil {
				return err
			} else if !m.in() {
				if err := a.ownAdmit(ctx, tx, g, who, deref(inviter), deref(linkID)); err != nil {
					return err
				}
				if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "joined", CustomerID: who}, 0); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status=$2, decided_by=$3, decided_at=now() WHERE id=$1`,
			requestID, status, customerID); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: who, Action: action, ByCustomer: customerID}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: who}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
	if err == nil && over && approve {
		return errRequestOver
	}
	return err
}
