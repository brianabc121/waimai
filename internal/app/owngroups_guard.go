package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Own groups, what guards them (docs/USER_GROUP_DESIGN.md §9): the brakes on
// a link and on one who joins group after group (ZQ17), the same words sent
// to group after group (ZQ20), reports that fold a message (ZQ23) and stop a
// group taking people in (ZQ24), and those the platform keeps from making
// groups (ZQ25). Nothing here reads a message for contacts, links or a
// swindle's words (brian, 2026-12-23).

func errOwnBlocked(until *time.Time) *Error {
	e := Err(http.StatusForbidden, "GROUP_BLOCKED", "you cannot make groups for now")
	if until != nil {
		e.Details = map[string]any{"until": until.UTC().Format(time.RFC3339)}
	}
	return e
}

// ownBlock says whether the customer may make no group now (ZQ25, ZQ27), and
// until when: nil is for good. The platform said so of them, or it closed
// BlockAfter of their groups (for BlockDays after the last) or more (for good).
func ownBlock(ctx context.Context, q Querier, r OwnRules, customerID int64) (bool, *time.Time, error) {
	var manual bool
	var manualUntil, lastClosed *time.Time
	var closed int
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM own_group_blocks WHERE customer_id=$1 AND (until IS NULL OR until > now())),
			(SELECT until FROM own_group_blocks WHERE customer_id=$1),
			(SELECT count(*) FROM chat_groups WHERE kind='own' AND owner_id=$1 AND status='dissolved' AND dissolved_how='platform'),
			(SELECT max(dissolved_at) FROM chat_groups WHERE kind='own' AND owner_id=$1 AND status='dissolved' AND dissolved_how='platform')`,
		customerID).Scan(&manual, &manualUntil, &closed, &lastClosed); err != nil {
		return false, nil, err
	}
	switch {
	case closed > r.BlockAfter, manual && manualUntil == nil:
		return true, nil, nil
	}
	var until *time.Time
	if closed == r.BlockAfter && lastClosed != nil {
		if t := lastClosed.Add(time.Duration(r.BlockDays) * 24 * time.Hour); t.After(time.Now()) {
			until = &t
		}
	}
	if manual && (until == nil || manualUntil.After(*until)) {
		until = manualUntil
	}
	return until != nil, until, nil
}

// ---- the brakes on coming in (ZQ17) ----

// ownJoinsLately: the own groups the customer came into in the last hour, by
// a link; a meetup's group they came into by signing up is not one of them
// (review d70f746 B48-13).
func ownJoinsLately(ctx context.Context, q Querier, customerID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM chat_group_log l JOIN chat_groups g ON g.id = l.group_id AND g.kind = 'own'
		WHERE l.customer_id=$1 AND l.action='join' AND l.source='link' AND l.at > now() - interval '1 hour'`, customerID).Scan(&n)
	return n, err
}

// ownLinkBrake stops a link by which LinkNewHour new accounts came in within
// the hour: it lets nobody in until the owner or an admin opens it again,
// and they are told.
func (a *App) ownLinkBrake(ctx context.Context, tx pgx.Tx, rules OwnRules, g *chatGroup, linkID int64) error {
	if linkID == 0 {
		return nil
	}
	var fresh int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_members m JOIN customers c ON c.id = m.customer_id
		WHERE m.group_id=$1 AND m.link_id=$2 AND m.joined_at > now() - interval '1 hour'
			AND c.created_at > now() - make_interval(days => $3)`, g.ID, linkID, max(rules.NewbieDays, 1)).Scan(&fresh); err != nil {
		return err
	}
	if fresh < rules.LinkNewHour {
		return nil
	}
	var whose int64
	err := tx.QueryRow(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='auto', reopened_at=NULL
		WHERE id=$1 AND revoked_at IS NULL RETURNING customer_id`, linkID).Scan(&whose)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, CustomerID: whose, Action: "link_stop", Platform: true,
		Detail: map[string]any{"link": linkID, "new_accounts": fresh}}); err != nil {
		return err
	}
	return a.ownTellKeepers(ctx, tx, g, Message{Kind: "community", Key: "own.link_stopped", Link: fmt.Sprintf("/groups/%d/members", g.ID),
		Title: "一个邀请链接已自动暂停", TitleEn: "An invitation link was stopped",
		Body:   fmt.Sprintf("群“%s”的一个邀请链接短时间进来很多新账号，已暂停。可以在成员名单里重新打开。", g.Name),
		BodyEn: fmt.Sprintf("Many new accounts came into “%s” by one link in a short time, so it was stopped. You can open it again in the list of members.", g.Name),
		Args:   map[string]string{"name": g.Name}})
}

// ownTellKeepers tells the group's owner and admins.
func (a *App) ownTellKeepers(ctx context.Context, tx pgx.Tx, g *chatGroup, m Message) error {
	rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND role <> 'member' ORDER BY customer_id`, g.ID)
	if err != nil {
		return err
	}
	keepers, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, c := range keepers {
		if err := tell(ctx, tx, c, m); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
			return err
		}
	}
	return nil
}

// ReopenOwnLink lets a member whose link the brake stopped have a link
// again: the owner's or an admin's word.
func (a *App) ReopenOwnLink(ctx context.Context, customerID, groupID int64, handle string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		who, _, err := ownTarget(ctx, tx, groupID, handle)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE group_links SET reopened_at=now() WHERE group_id=$1 AND customer_id=$2 AND revoked_how='auto' AND reopened_at IS NULL`,
			groupID, who)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: who, Action: "link_reopen", ByCustomer: customerID}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: who}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: g.ID})
	})
}

// ownLinkStopped: the brake stopped the member's link and nobody opened it again.
func ownLinkStopped(ctx context.Context, q Querier, groupID, customerID int64) (bool, error) {
	var stopped bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_links WHERE group_id=$1 AND customer_id=$2 AND revoked_how='auto' AND reopened_at IS NULL)`,
		groupID, customerID).Scan(&stopped)
	return stopped, err
}

// ---- the same thing to group after group (ZQ20) ----

// ownFloodMin: shorter words are what anyone says anywhere ("好的", "哈哈哈")
const ownFloodMin = 6

// ownFlood refuses words or a picture the customer sent to FloodGroups-1
// other own groups within the hour: the print is the words as the word list
// reads them, or the picture's bytes.
func ownFlood(ctx context.Context, q Querier, rules OwnRules, customerID, groupID int64, print string) error {
	if print == "" {
		return nil
	}
	var others int
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT m.group_id) FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id AND g.kind = 'own'
		WHERE m.customer_id=$1 AND m.author='customer' AND m.norm_hash=$2 AND m.group_id <> $3 AND m.created_at > now() - interval '1 hour'`,
		customerID, print, groupID).Scan(&others); err != nil {
		return err
	}
	if others >= rules.FloodGroups-1 {
		return errOwnFlood
	}
	return nil
}

// ---- reports (ZQ22–ZQ24) ----

// lockOwnGroupOf takes the own group of what is reported before the message
// itself, as everything that changes a group takes them. A fan group's is not
// taken: nothing of it changes by a report.
func lockOwnGroupOf(ctx context.Context, tx pgx.Tx, kind string, id int64) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM chat_groups WHERE kind='own' AND id = CASE WHEN $1 = 'group' THEN $2::bigint
		ELSE (SELECT group_id FROM chat_group_messages WHERE id=$2) END FOR UPDATE`, kind, id)
	return err
}

// ownReporters counts the customers who reported an own group, or something
// said in it, within the week; what the platform found nothing wrong with
// does not count again, nor what came before it last let the group take
// people in, or gave it back (review d70f746 B48-2).
func ownReporters(ctx context.Context, q Querier, groupID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(DISTINCT r.customer_id) FROM content_reports r
		WHERE r.created_at > now() - interval '7 days' AND r.customer_id IS NOT NULL AND r.outcome <> 'kept'
			AND r.created_at > coalesce((SELECT max(at) FROM chat_group_log WHERE group_id=$1 AND action IN ('joins_on', 'restore')), '-infinity')
			AND (r.target_kind = 'group' AND r.target_id = $1
				OR r.target_kind = 'gmsg' AND r.target_id IN (SELECT id FROM chat_group_messages WHERE group_id=$1))`, groupID).Scan(&n)
	return n, err
}

// ownStopAt: how many reporters stop a group taking people in (ZQ24):
// StopReports, or more than StopPct of its members where that is fewer; never
// one alone.
func ownStopAt(r OwnRules, members int) int {
	return min(r.StopReports, max(2, members*r.StopPct/100+1))
}

// ownReported is what a report of an own group, or of a message in it, sets
// off beyond its case: enough people reporting within the week and the group
// takes nobody in until the platform has looked (ZQ24).
func (a *App) ownReported(ctx context.Context, tx pgx.Tx, t *modTarget) error {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	g, err := loadOwnGroup(ctx, tx, t.PostID, true)
	if err == ErrNotFound || err == nil && (!g.active() || g.JoinsPausedAt != nil) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := ownReporters(ctx, tx, g.ID)
	if err != nil || n < ownStopAt(rules, g.Members) {
		return err
	}
	if err := a.ownJoinsOff(ctx, tx, g, "reports", map[string]any{"reporters": n}); err != nil {
		return err
	}
	// the group itself goes to the front of the platform's queue
	if _, err := openCase(ctx, tx, caseIn{Kind: "group", ID: g.ID, CustomerID: g.OwnerID, Source: "report", Priority: 1}); err != nil {
		return err
	}
	return a.ownTellKeepers(ctx, tx, g, Message{Kind: "community", Key: "own.joins_off", Link: fmt.Sprintf("/groups/%d", g.ID),
		Title: "你的群暂时不能进新人", TitleEn: "Your group takes nobody in for now",
		Body:   fmt.Sprintf("群“%s”最近被多人举报，邀请链接已暂停，群里照常聊天。平台处理后会恢复。", g.Name),
		BodyEn: fmt.Sprintf("Several people reported “%s” lately. Its invitation links are stopped until the platform has looked; the group goes on as before.", g.Name),
		Args:   map[string]string{"name": g.Name}})
}

// ownJoinsOff stops a group taking people in: its links let nobody through
// and those who asked wait. how is reports or platform.
func (a *App) ownJoinsOff(ctx context.Context, tx pgx.Tx, g *chatGroup, how string, detail map[string]any) error {
	now := time.Now()
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET joins_paused_at=now(), joins_paused_how=$2 WHERE id=$1`, g.ID, how); err != nil {
		return err
	}
	g.JoinsPausedAt, g.JoinsPausedHow = &now, how
	if detail == nil {
		detail = map[string]any{}
	}
	detail["how"] = how
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, Action: "joins_off", Platform: true, Detail: detail}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// ownJoinsOn lets a group take people in again.
func (a *App) ownJoinsOn(ctx context.Context, tx pgx.Tx, g *chatGroup) error {
	if g.JoinsPausedAt == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET joins_paused_at=NULL, joins_paused_how='' WHERE id=$1`, g.ID); err != nil {
		return err
	}
	g.JoinsPausedAt, g.JoinsPausedHow = nil, ""
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, Action: "joins_on", Platform: true}); err != nil {
		return err
	}
	if err := a.ownTellKeepers(ctx, tx, g, Message{Kind: "community", Key: "own.joins_on", Link: fmt.Sprintf("/groups/%d", g.ID),
		Title: "你的群可以进新人了", TitleEn: "Your group takes people in again",
		Body:   fmt.Sprintf("群“%s”的邀请链接恢复了。", g.Name),
		BodyEn: fmt.Sprintf("The invitation links of “%s” work again.", g.Name),
		Args:   map[string]string{"name": g.Name}}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{GroupID: g.ID})
}

// ReportOwnByLink is one who looks at a group's page by a link and reports
// the group without coming in (ZQ22): the page of a link that still shows
// the group, to one signed in.
func (a *App) ReportOwnByLink(ctx context.Context, customerID int64, code, reason, note string) error {
	l, err := ownLinkByCode(ctx, a.DB, code, false)
	if err != nil {
		return err
	}
	if l == nil {
		return ErrNotFound
	}
	g, err := loadOwnGroup(ctx, a.DB, l.GroupID, false)
	if err != nil {
		return err
	}
	m, err := loadMember(ctx, a.DB, g.ID, customerID)
	if err != nil {
		return err
	}
	if !m.in() {
		// a dead link says nothing of its group, and takes no report of it
		why, err := ownLinkOpen(ctx, a.DB, g, l)
		if err != nil {
			return err
		}
		if why == "gone" || why == "closed" {
			return ErrNotFound
		}
	}
	return a.Report(ctx, Reporter{CustomerID: customerID}, ReportIn{Kind: "group", ID: g.ID, Reason: reason, Note: note, byLink: true})
}

// ---- the platform closing a group, and giving it back ----

// setOwnGroupStatus is what a decision does to an own group: taken down, it
// is closed in the platform's name (ZQ25 counts it against its owner); put
// back, it is open again with those who were in it, where it can be
// (restoreOwnGroup): the decision stands undone all the same.
func (a *App) setOwnGroupStatus(ctx context.Context, tx pgx.Tx, t *modTarget, status string) error {
	g, err := loadOwnGroup(ctx, tx, t.PostID, true)
	if err == ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	switch status {
	case "removed":
		if err := ownDissolve(ctx, tx, g, 0, true, "平台处理举报"); err != nil {
			return err
		}
	case "published":
		if back, err := a.restoreOwnGroup(ctx, tx, g); err != nil || !back {
			return err
		}
	default:
		return nil
	}
	t.Status = status
	return nil
}

// restoreOwnGroup opens a group the platform closed again (an appeal that
// was right): those who were in it when it closed are back, up to what a
// group holds. Their links are new ones when they next ask for one. false:
// it stays as it is. One its owner closed stays closed, also when an appeal
// about an earlier decision is right later (§20.3, review d70f746 B48-12); a
// meetup's comes back only to a meetup still on, with its host in it and no
// other group since, and is the meetup's group again (B48-11).
func (a *App) restoreOwnGroup(ctx context.Context, tx pgx.Tx, g *chatGroup) (bool, error) {
	var ours bool
	if err := tx.QueryRow(ctx, `SELECT status='dissolved' AND dissolved_how='platform' FROM chat_groups WHERE id=$1`, g.ID).Scan(&ours); err != nil || !ours {
		return false, err
	}
	if g.meetupLive() {
		var on bool
		err := tx.QueryRow(ctx, `SELECT m.status IN ('open', 'on') AND EXISTS (SELECT 1 FROM chat_group_members o JOIN customers c ON c.id = o.customer_id
				WHERE o.group_id=$2 AND o.role='owner' AND o.left_how='dissolved' AND c.closed_at IS NULL
					AND NOT EXISTS (SELECT 1 FROM own_group_bans b WHERE b.group_id = o.group_id AND b.customer_id = o.customer_id))
			FROM meetups m WHERE m.id=$1 FOR UPDATE OF m`, g.MeetupID, g.ID).Scan(&on)
		if isNoRows(err) || err == nil && !on {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if other, err := meetupGroupOf(ctx, tx, g.MeetupID, true); err != nil || other != nil {
			return false, err
		}
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return false, err
	}
	at := time.Now()
	if g.DissolvedAt != nil {
		at = *g.DissolvedAt
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET status='active', dissolved_note='', dissolved_how='', dissolved_at=NULL,
		platform_staff_only=false, staff_only_note='', joins_paused_at=NULL, joins_paused_how='' WHERE id=$1`, g.ID); err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, `UPDATE chat_group_members u SET left_at=NULL, left_how='' WHERE u.group_id=$1 AND u.customer_id IN (
			SELECT m.customer_id FROM chat_group_members m JOIN customers c ON c.id = m.customer_id AND c.closed_at IS NULL
			WHERE m.group_id=$1 AND m.left_how='dissolved' AND m.left_at >= $2::timestamptz - interval '1 minute'
				AND NOT EXISTS (SELECT 1 FROM own_group_bans b WHERE b.group_id = m.group_id AND b.customer_id = m.customer_id)
			ORDER BY m.role = 'owner' DESC, m.joined_at, m.customer_id LIMIT $3)
		RETURNING u.customer_id`, g.ID, at, rules.MaxMembers)
	if err != nil {
		return false, err
	}
	back, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_groups SET members=$2 WHERE id=$1`, g.ID, len(back)); err != nil {
		return false, err
	}
	g.Status, g.Members, g.DissolvedAt, g.PlatformStaffOnly, g.JoinsPausedAt, g.JoinsPausedHow = "active", len(back), nil, false, nil, ""
	if err := groupLog(ctx, tx, groupLogIn{GroupID: g.ID, Action: "restore", Platform: true, Detail: map[string]any{"members": len(back)}}); err != nil {
		return false, err
	}
	if g.meetupLive() {
		if _, err := tx.Exec(ctx, `UPDATE meetups SET group_on=true, updated_at=now() WHERE id=$1`, g.MeetupID); err != nil {
			return false, err
		}
		// those who signed up or went while it was closed
		rows, err := tx.Query(ctx, `SELECT customer_id FROM meetup_people WHERE meetup_id=$1 ORDER BY updated_at, customer_id`, g.MeetupID)
		if err != nil {
			return false, err
		}
		people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return false, err
		}
		if err := a.meetupGroupSyncAs(ctx, tx, g.MeetupID, "meetup", people...); err != nil {
			return false, err
		}
	}
	if err := a.ownKeepOwner(ctx, tx, g); err != nil {
		return false, err
	}
	for _, c := range back {
		if err := notify(ctx, tx, Event{CustomerID: c}); err != nil {
			return false, err
		}
	}
	return g.active(), notify(ctx, tx, Event{GroupID: g.ID})
}

// ownNextOwner is who a group goes to when its owner (but) no longer is:
// the admin who came first, or else the member who came first; before the
// others, one who may speak and has not turned the community off: who never
// can looks after no group (§20.4, review d70f746 B48-10). may says the one
// found is such; 0 is nobody.
func ownNextOwner(ctx context.Context, tx pgx.Tx, groupID, but int64) (next int64, may bool, err error) {
	err = tx.QueryRow(ctx, `SELECT m.customer_id, `+ownMayOwn+` AS may
		FROM chat_group_members m LEFT JOIN community_profiles p ON p.customer_id = m.customer_id
		WHERE m.group_id=$1 AND m.left_at IS NULL AND m.customer_id <> $2
		ORDER BY may DESC, m.role = 'admin' DESC, m.joined_at, m.customer_id LIMIT 1`, groupID, but).Scan(&next, &may)
	if isNoRows(err) {
		return 0, false, nil
	}
	return next, may, err
}

// ownMayOwn: the person p (community_profiles) may look after a group: not
// muted for good, the community not turned off.
const ownMayOwn = `(p.off_at IS NULL AND (p.muted_until IS NULL OR p.muted_until < '9999-01-01'))`

// errOwnCannotOwn: the one offered the group may not look after one.
var errOwnCannotOwn = Err(http.StatusConflict, "CANNOT_OWN", "they cannot look after a group now")

// ownMayTake says whether the customer may be given a group.
func ownMayTake(ctx context.Context, q Querier, customerID int64) error {
	var may bool
	err := q.QueryRow(ctx, `SELECT `+ownMayOwn+` FROM community_profiles p WHERE p.customer_id=$1`, customerID).Scan(&may)
	if isNoRows(err) || err == nil && may {
		return nil
	}
	if err != nil {
		return err
	}
	return errOwnCannotOwn
}

// ownKeepOwner sees that a group with people in it has an owner (ZQ16): when
// its owner is no longer in it, the admin who came first is, or else the
// member who came first; the group says so in a grey line. An empty group is
// closed, and a meetup's too: it is nobody's but its host's (HZ40, review
// d70f746 B48-9).
func (a *App) ownKeepOwner(ctx context.Context, tx pgx.Tx, g *chatGroup) error {
	if !g.active() {
		return nil
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND role='owner')`, g.ID).
		Scan(&has); err != nil || has {
		return err
	}
	next, _, err := ownNextOwner(ctx, tx, g.ID, 0)
	switch {
	case err != nil:
		return err
	case next == 0:
		return ownDissolveAs(ctx, tx, g, "auto", "群里没有人了")
	case g.meetupLive():
		return a.ownHostGone(ctx, tx, g)
	}
	return a.ownHandOver(ctx, tx, g, g.OwnerID, next)
}

// ownDissolvedTell tells those who were in a group the platform closed, and
// why: the rule it broke. Its owner is told apart, with how to appeal.
func (a *App) ownDissolvedTell(ctx context.Context, tx pgx.Tx, groupID, ownerID int64, name string, rule int) error {
	rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_how='dissolved'
		AND left_at > now() - interval '1 minute' AND customer_id <> $2 ORDER BY customer_id`, groupID, ownerID)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	name = cutText(strings.TrimSpace(name), 30)
	for _, c := range people {
		if err := tell(ctx, tx, c, Message{Kind: "community", Key: "own.dissolved", Link: "/messages",
			Title: "一个群已被平台解散", TitleEn: "The platform closed a group you were in",
			Body:   fmt.Sprintf("群“%s”违反社区规范第 %d 条，已被平台解散。", name, rule),
			BodyEn: fmt.Sprintf("“%s” broke rule %d of the community and was closed by the platform.", name, rule),
			Args:   map[string]string{"name": name, "rule": fmt.Sprint(rule)}}); err != nil {
			return err
		}
	}
	return nil
}
