package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Customer groups and the platform's queue (docs/CUSTOMER_GROUP_DESIGN.md
// §12): a group's message or the group itself is a case like a post or a
// comment (moderation.go asks here for what is particular to them).

// GroupAround is a message next to the one a case is about, for its context.
type GroupAround struct {
	Seq    int64     `json:"seq"`
	Who    string    `json:"who"`
	Staff  bool      `json:"staff"`
	Kind   string    `json:"kind"`
	Body   string    `json:"body"`
	Status string    `json:"status"`
	This   bool      `json:"this"`
	At     time.Time `json:"at"`
}

// groupCleanup is part of the daily clean-up (§6.5): words are kept 180
// days and pictures 90, like the one-to-one chat; what was reported is
// kept until the platform dealt with it, and 90 days more; a pick (精华) as
// long as it is one and its group lives (docs/PROFILE_MOMENTS_DESIGN.md §7.5).
var groupCleanup = []string{
	fmt.Sprintf(`DELETE FROM chat_group_images i WHERE i.created_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM chat_groups g WHERE g.id = i.group_id AND g.avatar = i.token)
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id
			WHERE m.image = i.token AND (c.status = 'open' OR c.closed_at > now() - interval '%d days'))
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m WHERE m.image = i.token AND `+groupPickKept+`)`, chatImageKeepDays, chatReportKeepDays),
	fmt.Sprintf(`DELETE FROM chat_group_messages m WHERE m.created_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'gmsg' AND c.target_id = m.id
			AND (c.status = 'open' OR c.closed_at > now() - interval '%d days'))
		AND NOT `+groupPickKept+`
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages r WHERE r.reply_to = m.id AND r.created_at >= now() - interval '%d days')`,
		chatKeepDays, chatReportKeepDays, chatKeepDays),
	`DELETE FROM chat_group_images WHERE NOT used AND created_at < now() - interval '1 day'`,
	`DELETE FROM chat_group_log WHERE at < now() - interval '400 days'`,
	// a group customers made (docs/USER_GROUP_DESIGN.md ZQ12): a request to
	// come in that nobody answered lapses; links long dead go
	`UPDATE group_join_requests SET status='expired', decided_at=now() WHERE status='pending'
		AND created_at < now() - make_interval(hours => coalesce((SELECT (own_rules->>'request_hours')::int FROM group_settings), 48))`,
	`DELETE FROM group_join_requests WHERE status <> 'pending' AND created_at < now() - interval '90 days'`,
	`DELETE FROM group_links WHERE revoked_at < now() - interval '90 days'`,
	// an own group closed 30 days ago (§7.6, §14.5): nobody reads it any
	// more, so what was said in it goes, but for what was reported
	fmt.Sprintf(`DELETE FROM chat_group_images i USING chat_groups g WHERE g.id = i.group_id AND g.kind = 'own' AND g.status = 'dissolved'
		AND g.dissolved_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id
			WHERE m.image = i.token AND (c.status = 'open' OR c.closed_at > now() - interval '%d days'))
		AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'group' AND c.target_id = g.id AND c.status = 'open')`,
		ownGoneDays, chatReportKeepDays),
	fmt.Sprintf(`DELETE FROM chat_media f USING chat_groups g WHERE f.peer = 'g_' || g.id::text AND g.kind = 'own' AND g.status = 'dissolved'
		AND g.dissolved_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id
			WHERE (m.voice = f.token OR m.video = f.token) AND (c.status = 'open' OR c.closed_at > now() - interval '%d days'))
		AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'group' AND c.target_id = g.id AND c.status = 'open')`,
		ownGoneDays, chatReportKeepDays),
	fmt.Sprintf(`DELETE FROM chat_group_messages m USING chat_groups g WHERE g.id = m.group_id AND g.kind = 'own' AND g.status = 'dissolved'
		AND g.dissolved_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'gmsg' AND c.target_id = m.id
			AND (c.status = 'open' OR c.closed_at > now() - interval '%d days'))
		AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'group' AND c.target_id = g.id AND c.status = 'open')`,
		ownGoneDays, chatReportKeepDays),
	// a group order goes with its message, unless it was placed: the order,
	// who added what to it, what each one owes and who paid stay, as the
	// order does (docs/USER_GROUP_DESIGN.md §12, HD2; review d70f746 B42-6)
	`DELETE FROM group_carts WHERE group_id IS NOT NULL AND msg_id IS NULL AND status <> 'ordered'`,
	fmt.Sprintf(`UPDATE chat_groups SET last_kind='', last_text='', last_sealed=NULL WHERE kind = 'own' AND status = 'dissolved'
		AND dissolved_at < now() - interval '%d days' AND (last_text <> '' OR last_sealed IS NOT NULL)`, ownGoneDays),
}

// ownGoneDays: what was said in an own group goes this long after it closed
// (ownReadAfter: as long as those who were in it can read it).
const ownGoneDays = 30

// groupPickKept: the message m is a live group's pick, kept past its days.
const groupPickKept = `EXISTS (SELECT 1 FROM group_picks k JOIN chat_groups g ON g.id = k.group_id AND g.status = 'active'
	WHERE k.msg_id = m.id AND k.undone_at IS NULL)`

// groupLastGone: a message dealt with that was the last one said in the group
// (last_msg_seq: a grey line since, or one held, is not what the lists show)
// is no longer what the lists show of it, as one recalled (review 5b80f72
// B21-3, d70f746 B48-7).
func groupLastGone(ctx context.Context, q Querier, msgID int64) error {
	_, err := q.Exec(ctx, `UPDATE chat_groups g SET last_kind='deleted', last_text='', last_sealed=NULL
		FROM chat_group_messages m WHERE m.id=$1 AND g.id=m.group_id AND g.last_msg_seq=m.seq`, msgID)
	return err
}

// groupLastBack writes a group's last line again from a message that is out
// again, when it is still the group's last one: folding it or taking it down
// had made the lists say "deleted" (review 21f1e0c B17a…B22a-3).
func (a *App) groupLastBack(ctx context.Context, tx pgx.Tx, msgID int64) error {
	var gid, seq int64
	var kind, body string
	var sealed []byte
	err := tx.QueryRow(ctx, `SELECT m.group_id, m.seq, m.kind, m.body, m.sealed FROM chat_group_messages m
		JOIN chat_groups g ON g.id = m.group_id WHERE m.id=$1 AND m.status='published' AND m.kind <> 'sys' AND m.seq >= g.last_msg_seq FOR UPDATE OF g`, msgID).
		Scan(&gid, &seq, &kind, &body, &sealed)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// as putGroupMsg wrote it; a perk's own line (its question or title) is
	// not kept with the message, its note stands in
	lastKind, lastText := kind, cutText(pollLast(kind, a.words(ctx, "chat_group_messages", msgID, body, sealed)), 80)
	if kind == "sticker" {
		lastKind, lastText = a.stickerStored(ctx, body)
	}
	lastText, lastSealed, err := a.keptLast(ctx, "chat_groups", gid, lastKind, lastText)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE chat_groups SET last_kind=$2, last_text=$3, last_sealed=$4, last_msg_seq=$5 WHERE id=$1`,
		gid, lastKind, lastText, lastSealed, seq)
	return err
}

// setGroupMsgStatus moves a group's message: out, folded, taken down.
func setGroupMsgStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	extra := ""
	switch status {
	case "published":
		// put back as it was: a later delete by its author reads as theirs
		// (B21-13); changed, so that the page of its sender, which showed it
		// held, reads it out now (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
		extra = ", gone_at=NULL, deleted_by='', never_out=false, changed_at=now()"
	case "removed":
		extra = ", gone_at=now(), deleted_by='platform'"
	case "deleted":
		extra = ", gone_at=now(), deleted_by=CASE WHEN deleted_by = '' THEN 'self' ELSE deleted_by END"
	case "folded":
		extra = ", gone_at=now()"
	}
	if _, err := q.Exec(ctx, `UPDATE chat_group_messages SET status=$2`+extra+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	if status != "published" {
		if err := groupLastGone(ctx, q, t.ID); err != nil {
			return err
		}
	}
	t.Status = status
	return notify(ctx, q, Event{GroupID: t.PostID, GroupBranch: t.BranchID})
}

// setGroupStatus is what a decision on a group does: taking it down closes it.
func setGroupStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	if t.Own {
		return fmt.Errorf("an own group is closed and given back by setOwnGroupStatus")
	}
	switch status {
	case "removed":
		if err := dissolveGroup(ctx, q, t.PostID, 0, true, "平台处理举报"); err != nil {
			return err
		}
	case "published":
		// a store's meetup's group stays closed (HZ89): so does what is shown of it
		if back, err := restoreGroup(ctx, q, t.PostID, 0, true, true); err != nil || !back {
			return err
		}
	default:
		return nil
	}
	t.Status = status
	return nil
}

// dissolveGroup closes a group (§9.1, §12.5): its members are out, its
// messages are kept for the platform until they expire.
func dissolveGroup(ctx context.Context, q Querier, groupID, by int64, platform bool, note string) error {
	var branchID, brandID, meetupID int64
	var wasDefault bool
	err := q.QueryRow(ctx, `SELECT branch_id, brand_id, is_default, CASE WHEN meetup_state = 'live' THEN coalesce(meetup_id, 0) ELSE 0 END
		FROM chat_groups WHERE id=$1 AND kind='fan' AND status='active' FOR UPDATE`, groupID).
		Scan(&branchID, &brandID, &wasDefault, &meetupID)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE chat_groups SET status='dissolved', dissolved_at=now(), dissolved_note=$2, members=0,
		is_default=false, muted_until=NULL WHERE id=$1`, groupID, cutText(note, 300)); err != nil {
		return err
	}
	rows, err := q.Query(ctx, `UPDATE chat_group_members SET left_at=now(), left_how='dissolved', notify=false WHERE group_id=$1 AND left_at IS NULL
		RETURNING customer_id`, groupID)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	// a store meetup's group closed: the meetup has none now (MEETUP_GROUP_DESIGN HZ89)
	if meetupID != 0 {
		if _, err := q.Exec(ctx, `UPDATE meetups SET group_on=false, updated_at=now() WHERE id=$1 AND group_on`, meetupID); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE group_id=$1 AND status='pending'`, groupID); err != nil {
			return err
		}
		for _, c := range people {
			if err := notify(ctx, q, Event{CustomerID: c}); err != nil {
				return err
			}
		}
	}
	if wasDefault {
		if err := nextDefault(ctx, q, brandID); err != nil {
			return err
		}
	}
	// its scheduled sends leave it; one left with no group is cancelled (§9.5)
	if _, err := q.Exec(ctx, `UPDATE group_schedules SET group_ids = array_remove(group_ids, $1), updated_at = now(),
		status = CASE WHEN cardinality(array_remove(group_ids, $1)) = 0 THEN 'cancelled' ELSE status END
		WHERE status = 'active' AND $1 = ANY(group_ids)`, groupID); err != nil {
		return err
	}
	if err := groupLog(ctx, q, groupLogIn{GroupID: groupID, Action: "dissolve", By: by, Platform: platform, Detail: map[string]any{"note": note}}); err != nil {
		return err
	}
	return notify(ctx, q, Event{GroupID: groupID, GroupBranch: branchID})
}

// nextDefault makes the brand's oldest open group its default when it has none.
func nextDefault(ctx context.Context, q Querier, brandID int64) error {
	_, err := q.Exec(ctx, `UPDATE chat_groups SET is_default=true WHERE id = (SELECT id FROM chat_groups WHERE brand_id=$1 AND status='active'
		AND meetup_id IS NULL ORDER BY id LIMIT 1) AND NOT EXISTS (SELECT 1 FROM chat_groups WHERE brand_id=$1 AND status='active' AND is_default)`, brandID)
	return err
}

// restoreGroup opens a dissolved group again (§12.5): those who were in it
// when it closed are back, unless they joined another group of the brand since.
func restoreGroup(ctx context.Context, q Querier, groupID, by int64, platform, pastLimit bool) (bool, error) {
	var branchID, brandID int64
	var at time.Time
	// a meetup's group is not opened again: the meetup makes a new one (HZ89)
	err := q.QueryRow(ctx, `SELECT branch_id, brand_id, coalesce(dissolved_at, now()) FROM chat_groups WHERE id=$1 AND kind='fan' AND status='dissolved'
		AND meetup_id IS NULL FOR UPDATE`, groupID).Scan(&branchID, &brandID, &at)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// within the store's numbers like a new group (review 5b80f72 B21-21):
	// not past the brand's groups, and back only as many as a group may have
	rules, err := readGroupRules(ctx, q)
	if err != nil {
		return false, err
	}
	limits, err := storeGroupLimits(ctx, q, rules, branchID)
	if err != nil {
		return false, err
	}
	if _, err := q.Exec(ctx, `SELECT 1 FROM chat_groups WHERE brand_id=$1 AND status='active' AND meetup_id IS NULL ORDER BY id FOR UPDATE`, brandID); err != nil {
		return false, err
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE brand_id=$1 AND status='active' AND meetup_id IS NULL`, brandID).Scan(&n); err != nil {
		return false, err
	}
	// pastLimit: a review's decision gives back a group that should not have
	// been closed, also when the brand has opened another in its place since;
	// the brand then opens no new one until it is under its number again
	// (review 21f1e0c B17a…B22a-4: the decision itself failed with GROUP_LIMIT)
	if n >= limits.MaxGroups && !pastLimit {
		e := Err(http.StatusConflict, "GROUP_LIMIT", "this brand has as many groups as it may have")
		e.Details = map[string]any{"limit": limits.MaxGroups}
		return false, e
	}
	if _, err := q.Exec(ctx, `UPDATE chat_groups SET status='active', dissolved_note='' WHERE id=$1`, groupID); err != nil {
		return false, err
	}
	if _, err := q.Exec(ctx, `UPDATE chat_group_members u SET left_at=NULL, left_how='' WHERE u.group_id=$1 AND u.customer_id IN (
		SELECT m.customer_id FROM chat_group_members m WHERE m.group_id=$1 AND m.left_how='dissolved'
		AND m.left_at >= $2::timestamptz - interval '1 minute'
		AND NOT EXISTS (SELECT 1 FROM chat_group_members o WHERE o.brand_id = m.brand_id AND o.customer_id = m.customer_id AND o.left_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM chat_group_bans b WHERE b.brand_id = m.brand_id AND b.customer_id = m.customer_id)
		ORDER BY m.joined_at, m.customer_id LIMIT $3)`, groupID, at, limits.MaxMembers); err != nil {
		return false, err
	}
	if _, err := q.Exec(ctx, `UPDATE chat_groups SET members = (SELECT count(*) FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL)
		WHERE id=$1`, groupID); err != nil {
		return false, err
	}
	if err := nextDefault(ctx, q, brandID); err != nil {
		return false, err
	}
	if err := groupLog(ctx, q, groupLogIn{GroupID: groupID, Action: "restore", By: by, Platform: platform}); err != nil {
		return false, err
	}
	return true, notify(ctx, q, Event{GroupID: groupID, GroupBranch: branchID})
}

type groupModOut struct {
	content                       *ModContent
	customerID, brandID, branchID int64
}

// groupModContent reads a group's message, or a group, for the platform,
// with the messages around it (§12.3).
func (a *App) groupModContent(ctx context.Context, kind string, id int64) (*groupModOut, error) {
	out := &groupModOut{content: &ModContent{Media: []PostMedia{}, Cards: []CardView{}}}
	c := out.content
	// a group customers made, or a message in one: the message reported and
	// nothing around it (docs/USER_GROUP_DESIGN.md ZQ26: what is around opens
	// with a reason, on the group's page of the platform)
	if own, err := a.ownModContent(ctx, kind, id, out); err != nil || own {
		return out, err
	}
	var groupID, seq int64
	var cards []byte
	switch kind {
	case "gmsg":
		var author, image, msgKind string
		var sealed []byte
		err := a.DB.QueryRow(ctx, `SELECT m.status, m.body, m.lang, m.image, m.cards, m.created_at, m.author, coalesce(m.customer_id, 0),
				g.brand_id, g.branch_id, g.id, g.name, m.seq, b.name, m.kind, m.sealed
			FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id JOIN branches b ON b.id = g.branch_id WHERE m.id=$1`, id).
			Scan(&c.Status, &c.Body, &c.Lang, &image, &cards, &c.At, &author, &out.customerID, &out.brandID, &out.branchID,
				&groupID, &c.GroupName, &seq, &c.Store, &msgKind, &sealed)
		if isNoRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		c.Body = a.words(ctx, "chat_group_messages", id, c.Body, sealed)
		if msgKind == "sticker" {
			_, meaning := a.stickerStored(ctx, c.Body)
			c.Body = "[表情] " + meaning
		}
		if author == "customer" {
			out.brandID = 0
		} else {
			out.customerID = 0
		}
		if image != "" {
			c.Media = append(c.Media, PostMedia{T: "image", URL: groupImagePath + image})
		}
		if msgKind == "video" {
			// the platform plays the one it looks at (videos_group.go)
			if c.Body, err = "[视频]", a.groupVideoMedia(ctx, id, c); err != nil {
				return nil, err
			}
		}
		var refs []CardRef
		_ = json.Unmarshal(cards, &refs)
		if len(refs) > 0 {
			views, err := a.cardViewsAll(ctx, CardViewer{Kind: "platform"}, refs, "zh")
			if err != nil {
				return nil, err
			}
			c.Cards = views
		}
	case "group":
		var status string
		err := a.DB.QueryRow(ctx, `SELECT g.status, concat_ws(E'\n', g.intro, nullif(g.notice, '')), g.created_at, g.brand_id, g.branch_id, g.id, g.name,
				g.last_seq + 1, b.name
			FROM chat_groups g JOIN branches b ON b.id = g.branch_id WHERE g.id=$1`, id).
			Scan(&status, &c.Body, &c.At, &out.brandID, &out.branchID, &groupID, &c.GroupName, &seq, &c.Store)
		if isNoRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		c.Status = map[string]string{"active": "published", "dissolved": "removed"}[status]
	}
	c.GroupID = groupID
	// five before and five after, or the last ten of a group; the grey lines
	// are nobody's words (review d70f746 B09…B23-14)
	rows, err := a.DB.Query(ctx, `SELECT m.seq, CASE WHEN m.author = 'staff' THEN m.staff_name ELSE coalesce(nullif(cu.nickname, ''), '食客') END,
			m.author = 'staff', m.kind, m.body, m.status, m.created_at, m.id, m.sealed
		FROM chat_group_messages m LEFT JOIN customers cu ON cu.id = m.customer_id
		WHERE m.group_id=$1 AND m.seq BETWEEN $2 - 10 AND $2 + 5 AND m.kind <> 'sys' ORDER BY m.seq`, groupID, seq)
	if err != nil {
		return nil, err
	}
	around, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupAround, error) {
		var x GroupAround
		var msgID int64
		var sealed []byte
		err := r.Scan(&x.Seq, &x.Who, &x.Staff, &x.Kind, &x.Body, &x.Status, &x.At, &msgID, &sealed)
		x.This = x.Seq == seq
		x.Body = cutText(a.words(ctx, "chat_group_messages", msgID, x.Body, sealed), 200)
		if x.Kind == "sticker" {
			x.Body = "[表情]"
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	// keep five before the message itself
	for len(around) > 0 && kind == "gmsg" && around[0].Seq < seq-5 {
		around = around[1:]
	}
	c.Around = around
	return out, nil
}

// ownModContent fills in out for an own group's message or the group
// itself, and says whether it was one: its writer, or its owner, is the
// customer the case is about.
func (a *App) ownModContent(ctx context.Context, kind string, id int64, out *groupModOut) (bool, error) {
	c := out.content
	c.Own = true
	switch kind {
	case "gmsg":
		var image, msgKind, voice string
		var cards, sealed []byte
		err := a.DB.QueryRow(ctx, `SELECT m.status, m.body, m.lang, m.image, m.cards, m.created_at, coalesce(m.customer_id, 0), g.id, g.name, m.kind, m.sealed, m.seq,
				CASE WHEN EXISTS (SELECT 1 FROM chat_media f WHERE f.token = m.voice) THEN m.voice ELSE '' END
			FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id AND g.kind = 'own' WHERE m.id=$1`, id).
			Scan(&c.Status, &c.Body, &c.Lang, &image, &cards, &c.At, &out.customerID, &c.GroupID, &c.GroupName, &msgKind, &sealed, &c.Seq, &voice)
		if isNoRows(err) {
			c.Own = false
			return false, nil
		}
		if err != nil {
			return true, err
		}
		c.Body = a.words(ctx, "chat_group_messages", id, c.Body, sealed)
		if msgKind == "sticker" {
			_, meaning := a.stickerStored(ctx, c.Body)
			c.Body = "[表情] " + meaning
		}
		if image != "" {
			c.Media = append(c.Media, PostMedia{T: "image", URL: groupImagePath + image})
		}
		if msgKind == "poll" {
			// what it asks and its answers; who chose what is nobody's to read here
			c.Body = "[投票] " + pollWords(msgKind, c.Body)
		}
		if msgKind == "gorder" {
			// its store and its starter's words; who added what is nobody's to read here
			c.Body = "[拼单] " + pollWords(msgKind, c.Body)
		}
		if msgKind == "voice" {
			// the one reported is the platform's to play (owngroups_voice.go)
			c.Body = "[语音]"
			if voice != "" {
				c.Media = append(c.Media, PostMedia{T: "voice", URL: chatMediaPath + voice})
			}
		}
		if msgKind == "video" {
			// the platform plays the one it looks at (videos_group.go)
			if c.Body, err = "[视频]", a.groupVideoMedia(ctx, id, c); err != nil {
				return true, err
			}
		}
		var refs []CardRef
		_ = json.Unmarshal(cards, &refs)
		if len(refs) > 0 {
			views, err := a.cardViewsAll(ctx, CardViewer{Kind: "platform"}, refs, "zh")
			if err != nil {
				return true, err
			}
			c.Cards = views
		}
	case "group":
		var status string
		err := a.DB.QueryRow(ctx, `SELECT g.status, concat_ws(E'\n', g.intro, nullif(g.notice, '')), g.created_at, coalesce(g.owner_id, 0), g.id, g.name
			FROM chat_groups g WHERE g.id=$1 AND g.kind = 'own'`, id).Scan(&status, &c.Body, &c.At, &out.customerID, &c.GroupID, &c.GroupName)
		if isNoRows(err) {
			c.Own = false
			return false, nil
		}
		if err != nil {
			return true, err
		}
		c.Status = map[string]string{"active": "published", "dissolved": "removed"}[status]
	default:
		c.Own = false
		return false, nil
	}
	return true, nil
}
