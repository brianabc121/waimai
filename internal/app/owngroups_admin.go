package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Own groups, the platform's side (docs/USER_GROUP_DESIGN.md §10, 效果图 07):
// the list of the groups customers made, one group with what was reported of
// it, and what the platform does: stopping it taking people in, pausing it,
// closing it, taking someone out, keeping its owner from making more.
//
// The platform does not read these groups (ZQ26). What a list or a group's
// page shows is what is no conversation: name, owner, numbers, its record,
// and the messages someone reported, which their reporter handed over. The
// messages around a reported one open only with a reason, which is kept
// (AdminOwnContext, behind the "looks" of view_logs.go).

// AdminOwnGroup is an own group in the platform's list.
type AdminOwnGroup struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	OwnerID     int64     `json:"owner_id"`
	Owner       string    `json:"owner"`
	OwnerHandle string    `json:"owner_handle,omitempty"`
	Country     string    `json:"country"`
	Members     int       `json:"members"`
	CreatedAt   time.Time `json:"created_at"`
	// the last 7 days: those who came in, and reports of it and of what was said in it
	Joined  int `json:"joined"`
	Reports int `json:"reports"`
	// Cases still open in the platform's queue
	Cases int `json:"cases"`
	// State: active, nojoin (takes nobody in), paused (by the platform), dissolved
	State string `json:"state"`
	// How it came to that: reports or platform (nojoin); owner, platform or auto (dissolved)
	How  string `json:"how,omitempty"`
	Note string `json:"note,omitempty"`
}

// AdminOwnStats are the four numbers over the list.
type AdminOwnStats struct {
	NewToday int `json:"new_today"`
	Active   int `json:"active"`
	Reports  int `json:"reports"`
	NoJoin   int `json:"no_join"`
}

// AdminOwnFilter narrows the list.
type AdminOwnFilter struct {
	Q     string
	State string // "", active, nojoin, paused, dissolved
	Pick  string // "", reported, new, growing
	ID    int64
}

const ownReportsOf = `(SELECT count(*) FROM content_reports r WHERE r.created_at > now() - interval '7 days' AND (r.target_kind = 'group' AND r.target_id = g.id
	OR r.target_kind = 'gmsg' AND r.target_id IN (SELECT id FROM chat_group_messages WHERE group_id = g.id)))`

const ownCasesOf = `(SELECT count(*) FROM moderation_cases mc WHERE mc.status = 'open' AND (mc.target_kind = 'group' AND mc.target_id = g.id
	OR mc.target_kind = 'gmsg' AND mc.target_id IN (SELECT id FROM chat_group_messages WHERE group_id = g.id)))`

// AdminOwnGroups lists the groups customers made: those reported most first.
func (a *App) AdminOwnGroups(ctx context.Context, f AdminOwnFilter) ([]AdminOwnGroup, error) {
	f.Q = strings.TrimSpace(f.Q)
	if !slices.Contains([]string{"", "active", "nojoin", "paused", "dissolved"}, f.State) || !slices.Contains([]string{"", "reported", "new", "growing"}, f.Pick) {
		return nil, ErrValidation("unknown filter")
	}
	rows, err := a.DB.Query(ctx, `WITH x AS (
			SELECT g.id, g.name, coalesce(g.owner_id, 0) owner_id, coalesce(nullif(c.nickname, ''), CASE WHEN g.owner_id IS NULL THEN '' ELSE '食客' END) owner,
				coalesce(p.handle, '') handle, g.country_code, g.members, g.created_at,
				(SELECT count(*) FROM chat_group_log l WHERE l.group_id = g.id AND l.action = 'join' AND l.at > now() - interval '7 days') joined,
				`+ownReportsOf+` reports, `+ownCasesOf+` cases,
				CASE WHEN g.status <> 'active' THEN 'dissolved' WHEN g.platform_staff_only THEN 'paused'
					WHEN g.joins_paused_at IS NOT NULL THEN 'nojoin' ELSE 'active' END state,
				CASE WHEN g.status <> 'active' THEN g.dissolved_how WHEN g.platform_staff_only THEN 'platform' ELSE g.joins_paused_how END how,
				CASE WHEN g.status <> 'active' THEN g.dissolved_note WHEN g.platform_staff_only THEN g.staff_only_note ELSE '' END note
			FROM chat_groups g LEFT JOIN customers c ON c.id = g.owner_id LEFT JOIN community_profiles p ON p.customer_id = g.owner_id
			WHERE g.kind = 'own' AND ($1::bigint = 0 OR g.id = $1)
				AND ($2 = '' OR g.name ILIKE '%' || $2 || '%' OR c.nickname ILIKE '%' || $2 || '%' OR p.handle = $2)
		)
		SELECT id, name, owner_id, owner, handle, country_code, members, created_at, joined, reports, cases, state, how, note FROM x
		WHERE ($3 = '' OR state = $3)
			AND CASE $4 WHEN 'reported' THEN reports > 0 OR cases > 0 WHEN 'new' THEN created_at > now() - interval '1 day'
				WHEN 'growing' THEN joined >= 10 ELSE true END
		ORDER BY state = 'dissolved', CASE WHEN $4 = 'growing' THEN joined ELSE 0 END DESC, cases DESC, reports DESC, id DESC LIMIT 300`,
		f.ID, f.Q, f.State, f.Pick)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminOwnGroup, error) {
		var x AdminOwnGroup
		err := r.Scan(&x.ID, &x.Name, &x.OwnerID, &x.Owner, &x.OwnerHandle, &x.Country, &x.Members, &x.CreatedAt, &x.Joined, &x.Reports, &x.Cases,
			&x.State, &x.How, &x.Note)
		return x, err
	})
}

// AdminOwnStatsOf are the numbers over the list: groups made in the last
// day, groups someone spoke in this week, reports that wait, and groups the
// reports stopped taking people in.
func (a *App) AdminOwnStatsOf(ctx context.Context) (*AdminOwnStats, error) {
	var s AdminOwnStats
	err := a.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM chat_groups WHERE kind = 'own' AND created_at > now() - interval '1 day'),
		(SELECT count(*) FROM chat_groups WHERE kind = 'own' AND status = 'active' AND last_at > now() - interval '7 days'),
		(SELECT count(*) FROM moderation_cases mc WHERE mc.status = 'open' AND (
			mc.target_kind = 'group' AND EXISTS (SELECT 1 FROM chat_groups g WHERE g.id = mc.target_id AND g.kind = 'own')
			OR mc.target_kind = 'gmsg' AND EXISTS (SELECT 1 FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id AND g.kind = 'own'
				WHERE m.id = mc.target_id))),
		(SELECT count(*) FROM chat_groups WHERE kind = 'own' AND status = 'active' AND joins_paused_how = 'reports')`).
		Scan(&s.NewToday, &s.Active, &s.Reports, &s.NoJoin)
	return &s, err
}

// AdminOwnPerson is the owner or an admin of a group, for the platform.
type AdminOwnPerson struct {
	CustomerID int64     `json:"customer_id"`
	Name       string    `json:"name"`
	Handle     string    `json:"handle,omitempty"`
	Role       string    `json:"role"`
	JoinedAt   time.Time `json:"joined_at"`
}

// AdminOwnReport is a report of the group or of a message in it, with the
// message reported: its reporter handed it to the platform.
type AdminOwnReport struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"` // group, gmsg
	Reason     string    `json:"reason"`
	Note       string    `json:"note"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
	CaseID     int64     `json:"case_id,omitempty"`
	CaseStatus string    `json:"case_status,omitempty"`
	Outcome    string    `json:"outcome,omitempty"`
	// the message
	Seq int64  `json:"seq,omitempty"`
	Who string `json:"who,omitempty"`
	// WhoHandle: its writer while they are in the group, to take them out of it
	WhoHandle string `json:"who_handle,omitempty"`
	MsgKind   string `json:"msg_kind,omitempty"`
	Body      string `json:"body,omitempty"`
	Image     string `json:"image,omitempty"`
	Voice     string `json:"voice,omitempty"`
	Status    string `json:"status,omitempty"`
}

// AdminOwnBlock is whether the group's owner may make groups (ZQ25, ZQ27).
type AdminOwnBlock struct {
	Blocked bool       `json:"blocked"`
	Until   *time.Time `json:"until,omitempty"`
	// Manual: the platform said so of them; Closed: their groups it closed
	Manual bool   `json:"manual"`
	Note   string `json:"note,omitempty"`
	Closed int    `json:"closed"`
}

// AdminOwnView is one own group for the platform. Nothing said in it but
// what was reported.
type AdminOwnView struct {
	AdminOwnGroup
	Intro           string           `json:"intro"`
	Notice          string           `json:"notice"`
	Speak           string           `json:"speak"`
	SlowSecs        int              `json:"slow_secs"`
	JoinApproval    bool             `json:"join_approval"`
	InviteByMembers bool             `json:"invite_by_members"`
	Left            int              `json:"left"`
	Keepers         []AdminOwnPerson `json:"keepers"`
	Reports         []AdminOwnReport `json:"report_list"`
	Log             []GroupLogLine   `json:"log"`
	Actions         []ModAction      `json:"actions"`
	OwnerBlock      AdminOwnBlock    `json:"owner_block"`
}

// AdminOwnGroupOf reads an own group for the platform.
func (a *App) AdminOwnGroupOf(ctx context.Context, id int64) (*AdminOwnView, error) {
	g, err := loadOwnGroup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	list, err := a.AdminOwnGroups(ctx, AdminOwnFilter{ID: id})
	if err != nil {
		return nil, err
	}
	if len(list) != 1 {
		return nil, ErrNotFound
	}
	out := &AdminOwnView{AdminOwnGroup: list[0], Intro: g.Intro, Notice: g.Notice, Speak: g.Speak, SlowSecs: g.SlowSecs,
		JoinApproval: g.JoinApproval, InviteByMembers: g.InviteByMembers, Reports: []AdminOwnReport{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_log WHERE group_id=$1 AND action IN ('leave', 'remove', 'ban') AND at > now() - interval '7 days'`, id).
		Scan(&out.Left); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.customer_id, coalesce(nullif(m.nick, ''), nullif(c.nickname, ''), '食客'), coalesce(p.handle, ''), m.role, m.joined_at
		FROM chat_group_members m JOIN customers c ON c.id = m.customer_id LEFT JOIN community_profiles p ON p.customer_id = m.customer_id
		WHERE m.group_id=$1 AND m.left_at IS NULL AND m.role <> 'member' ORDER BY m.role = 'owner' DESC, m.joined_at, m.customer_id`, id)
	if err != nil {
		return nil, err
	}
	if out.Keepers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminOwnPerson, error) {
		var x AdminOwnPerson
		return x, r.Scan(&x.CustomerID, &x.Name, &x.Handle, &x.Role, &x.JoinedAt)
	}); err != nil {
		return nil, err
	}
	// the reports of the last 90 days, the newest first, each with its message
	rrows, err := a.DB.Query(ctx, `SELECT r.id, r.target_kind, r.reason, r.note, coalesce(nullif(rc.nickname, ''), '食客'), r.created_at,
			coalesce(r.case_id, 0), coalesce(mc.status, ''), r.outcome,
			coalesce(m.id, 0), coalesce(m.seq, 0), coalesce(nullif(mm.nick, ''), nullif(mcu.nickname, ''), CASE WHEN m.id IS NULL THEN '' ELSE '食客' END),
			coalesce(m.kind, ''), coalesce(m.body, ''), coalesce(m.image, ''), coalesce(m.status, ''), m.sealed,
			CASE WHEN mm.left_at IS NULL AND mm.customer_id IS NOT NULL THEN coalesce(mp.handle, '') ELSE '' END,
			coalesce((SELECT f.token FROM chat_media f WHERE f.token = m.voice), '')
		FROM content_reports r LEFT JOIN customers rc ON rc.id = r.customer_id LEFT JOIN moderation_cases mc ON mc.id = r.case_id
			LEFT JOIN chat_group_messages m ON r.target_kind = 'gmsg' AND m.id = r.target_id
			LEFT JOIN customers mcu ON mcu.id = m.customer_id
			LEFT JOIN chat_group_members mm ON mm.group_id = m.group_id AND mm.customer_id = m.customer_id
			LEFT JOIN community_profiles mp ON mp.customer_id = m.customer_id
		WHERE r.created_at > now() - interval '90 days' AND (r.target_kind = 'group' AND r.target_id = $1 OR r.target_kind = 'gmsg' AND m.group_id = $1)
		ORDER BY r.created_at DESC, r.id DESC LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	defer rrows.Close()
	for rrows.Next() {
		var x AdminOwnReport
		var msgID int64
		var sealed []byte
		if err := rrows.Scan(&x.ID, &x.Kind, &x.Reason, &x.Note, &x.By, &x.At, &x.CaseID, &x.CaseStatus, &x.Outcome,
			&msgID, &x.Seq, &x.Who, &x.MsgKind, &x.Body, &x.Image, &x.Status, &sealed, &x.WhoHandle, &x.Voice); err != nil {
			return nil, err
		}
		if msgID != 0 {
			x.Body = a.words(ctx, "chat_group_messages", msgID, x.Body, sealed)
			if x.MsgKind == "sticker" {
				_, meaning := a.stickerStored(ctx, x.Body)
				x.Body = "[表情] " + meaning
			}
			if x.MsgKind == "poll" {
				x.Body = "[投票] " + pollWords(x.MsgKind, x.Body)
			}
			if x.MsgKind == "gorder" {
				x.Body = "[拼单] " + pollWords(x.MsgKind, x.Body)
			}
			if x.Image != "" {
				x.Image = groupImagePath + x.Image
			}
			// a voice message someone reported is the platform's to play (owngroups_voice.go)
			if x.Voice != "" {
				x.Voice = chatMediaPath + x.Voice
			}
		}
		out.Reports = append(out.Reports, x)
	}
	if err := rrows.Err(); err != nil {
		return nil, err
	}
	if out.Log, err = a.ownGroupLog(ctx, id, 0, 200); err != nil {
		return nil, err
	}
	if out.Actions, err = a.modActions(ctx, `m.target_kind = 'group' AND m.target_id = $1`, id); err != nil {
		return nil, err
	}
	if g.OwnerID != 0 {
		rules, err := a.ownRules(ctx)
		if err != nil {
			return nil, err
		}
		b := &out.OwnerBlock
		if b.Blocked, b.Until, err = ownBlock(ctx, a.DB, rules, g.OwnerID); err != nil {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM own_group_blocks WHERE customer_id=$1 AND (until IS NULL OR until > now())),
				coalesce((SELECT note FROM own_group_blocks WHERE customer_id=$1), ''),
				(SELECT count(*) FROM chat_groups WHERE kind='own' AND owner_id=$1 AND status='dissolved' AND dissolved_how='platform')`, g.OwnerID).
			Scan(&b.Manual, &b.Note, &b.Closed); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ownGroupLog is an own group's record: who came and went, and what its
// owner, its admins and the platform did (§8: the last 30 days are the
// group's own to read, the platform reads what is kept).
func (a *App) ownGroupLog(ctx context.Context, groupID int64, days, limit int) ([]GroupLogLine, error) {
	rows, err := a.DB.Query(ctx, `SELECT l.action, coalesce(nullif(m.nick, ''), nullif(c.nickname, ''), CASE WHEN l.customer_id IS NULL THEN '' ELSE '食客' END), l.source,
			coalesce(nullif(bm.nick, ''), nullif(bc.nickname, ''), CASE WHEN l.by_customer IS NULL THEN '' ELSE '食客' END), l.by_platform, l.detail, l.at
		FROM chat_group_log l LEFT JOIN customers c ON c.id = l.customer_id
			LEFT JOIN chat_group_members m ON m.group_id = l.group_id AND m.customer_id = l.customer_id
			LEFT JOIN customers bc ON bc.id = l.by_customer
			LEFT JOIN chat_group_members bm ON bm.group_id = l.group_id AND bm.customer_id = l.by_customer
		WHERE l.group_id=$1 AND ($3 = 0 OR l.at > now() - make_interval(days => $3)) ORDER BY l.at DESC, l.id DESC LIMIT $2`, groupID, limit, days)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupLogLine, error) {
		var x GroupLogLine
		var d []byte
		err := r.Scan(&x.Action, &x.Customer, &x.Source, &x.By, &x.Platform, &d, &x.At)
		_ = json.Unmarshal(d, &x.Detail)
		if x.Platform {
			x.By = ""
		}
		return x, err
	})
}

// ownContextSpan: the messages before and after a reported one the platform may open (ZQ26)
const ownContextSpan = 20

// AdminOwnContext are the messages around one that was reported, for the
// platform handling the report: opened with a reason that is kept (the
// route's "looks"). Only around a message someone reported; a picture shows
// only where it was itself reported.
func (a *App) AdminOwnContext(ctx context.Context, groupID, seq int64) ([]GroupAround, error) {
	if _, err := loadOwnGroup(ctx, a.DB, groupID, false); err != nil {
		return nil, err
	}
	var reported bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_messages m JOIN content_reports r ON r.target_kind = 'gmsg' AND r.target_id = m.id
		WHERE m.group_id=$1 AND m.seq=$2)`, groupID, seq).Scan(&reported); err != nil {
		return nil, err
	}
	if !reported {
		return nil, Err(http.StatusForbidden, "NOT_REPORTED", "only the messages around a reported one can be opened")
	}
	rows, err := a.DB.Query(ctx, `SELECT m.seq, coalesce(nullif(mm.nick, ''), nullif(cu.nickname, ''), '食客'), m.kind, m.body, m.status, m.created_at, m.id, m.sealed
		FROM chat_group_messages m LEFT JOIN customers cu ON cu.id = m.customer_id
			LEFT JOIN chat_group_members mm ON mm.group_id = m.group_id AND mm.customer_id = m.customer_id
		WHERE m.group_id=$1 AND m.seq BETWEEN $2::bigint - $3::int AND $2::bigint + $3::int AND m.kind <> 'sys' ORDER BY m.seq`, groupID, seq, ownContextSpan)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupAround, error) {
		var x GroupAround
		var msgID int64
		var sealed []byte
		err := r.Scan(&x.Seq, &x.Who, &x.Kind, &x.Body, &x.Status, &x.At, &msgID, &sealed)
		x.This = x.Seq == seq
		x.Body = cutText(pollWords(x.Kind, a.words(ctx, "chat_group_messages", msgID, x.Body, sealed)), 500)
		switch x.Kind {
		case "poll":
			x.Body = "[投票] " + x.Body
		case "gorder":
			x.Body = "[拼单] " + x.Body
		case "sticker":
			x.Body = "[表情]"
		case "image":
			x.Body = "[图片]"
		case "voice":
			x.Body = "[语音]"
		case "video":
			x.Body = "[视频]"
		case "cards":
			x.Body = "[卡片]"
		}
		return x, err
	})
}

// AdminOwnAction is what the platform does to an own group (ZQ27).
type AdminOwnAction struct {
	// Action: joins_off, joins_on, pause, resume, dissolve (Rule), restore,
	// remove_member (Handle), block_owner (Days: 30, or -1 for good), unblock_owner
	Action string `json:"action"`
	Rule   int    `json:"rule"`
	Days   int    `json:"days"`
	Handle string `json:"handle"`
	Note   string `json:"note"`
}

// ActOnOwnGroup does it, writes it in the group's record and the audit, and
// tells those it concerns.
func (a *App) ActOnOwnGroup(ctx context.Context, actor AdminActor, id int64, in AdminOwnAction) error {
	in.Note, in.Handle = strings.TrimSpace(in.Note), strings.TrimSpace(in.Handle)
	if utf8.RuneCountInString(in.Note) > 300 {
		return ErrValidation("the note is at most 300 characters")
	}
	if in.Action != "joins_on" && in.Action != "resume" && in.Action != "restore" && in.Action != "unblock_owner" && in.Note == "" {
		return ErrValidation("say why")
	}
	crules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := loadOwnGroup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		state := Err(http.StatusConflict, "GROUP_STATE", "the group is not in a state for this")
		link := fmt.Sprintf("/groups/%d", g.ID)
		switch in.Action {
		case "joins_off":
			if !g.active() || g.JoinsPausedAt != nil {
				return state
			}
			if err := a.ownJoinsOff(ctx, tx, g, "platform", map[string]any{"note": in.Note}); err != nil {
				return err
			}
			if err := a.ownTellKeepers(ctx, tx, g, Message{Kind: "community", Key: "own.joins_off_platform", Link: link,
				Title: "你的群暂时不能进新人", TitleEn: "Your group takes nobody in for now",
				Body:   fmt.Sprintf("平台暂停了群“%s”进新人，群里照常聊天。原因：%s", g.Name, in.Note),
				BodyEn: fmt.Sprintf("The platform stopped “%s” taking people in; the group goes on as before. Why: %s", g.Name, in.Note),
				Args:   map[string]string{"name": g.Name, "note": in.Note}}); err != nil {
				return err
			}
		case "joins_on":
			if !g.active() || g.JoinsPausedAt == nil {
				return state
			}
			if err := a.ownJoinsOn(ctx, tx, g); err != nil {
				return err
			}
		case "pause":
			if !g.active() || g.PlatformStaffOnly {
				return state
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET platform_staff_only=true, staff_only_note=$2 WHERE id=$1`, id, in.Note); err != nil {
				return err
			}
			if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "staff_only", Platform: true, Detail: map[string]any{"note": in.Note}}); err != nil {
				return err
			}
			if err := a.ownTellKeepers(ctx, tx, g, Message{Kind: "community", Key: "own.paused", Link: link,
				Title: "你的群被平台暂停了", TitleEn: "The platform paused your group",
				Body:   fmt.Sprintf("群“%s”暂时不能发消息、不能进新人。原因：%s", g.Name, in.Note),
				BodyEn: fmt.Sprintf("Nobody can speak in “%s” or come into it for now. Why: %s", g.Name, in.Note),
				Args:   map[string]string{"name": g.Name, "note": in.Note}}); err != nil {
				return err
			}
		case "resume":
			if !g.active() || !g.PlatformStaffOnly {
				return state
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET platform_staff_only=false, staff_only_note='' WHERE id=$1`, id); err != nil {
				return err
			}
			if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "open_up", Platform: true}); err != nil {
				return err
			}
			if err := a.ownTellKeepers(ctx, tx, g, Message{Kind: "community", Key: "own.resumed", Link: link,
				Title: "你的群恢复了", TitleEn: "Your group is open again",
				Body:   fmt.Sprintf("群“%s”可以照常发消息和进新人了。", g.Name),
				BodyEn: fmt.Sprintf("People can speak in “%s” and come into it again.", g.Name),
				Args:   map[string]string{"name": g.Name}}); err != nil {
				return err
			}
		case "dissolve":
			if !g.active() {
				return state
			}
			if in.Rule < 1 || in.Rule > 6 {
				return ErrValidation("say which rule it breaks")
			}
			t, err := a.loadTarget(ctx, tx, "group", id, true)
			if err != nil {
				return err
			}
			if err := a.setOwnGroupStatus(ctx, tx, t, "removed"); err != nil {
				return err
			}
			if err := a.ownDissolvedTell(ctx, tx, id, g.OwnerID, g.Name, in.Rule); err != nil {
				return err
			}
			// a decision like one of the queue's: counted against its owner, who is told and can appeal
			var caseID int64
			if err := tx.QueryRow(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), closed_by=$2, decision='remove', rule=$3, note=$4
				WHERE target_kind='group' AND target_id=$1 AND status='open' RETURNING id`, id, actor.ID, in.Rule, in.Note).Scan(&caseID); err != nil && !isNoRows(err) {
				return err
			}
			act, err := a.recordAction(ctx, tx, actionIn{CaseID: caseID, Kind: "remove", Target: t, Rule: in.Rule, Note: in.Note, By: actor.ID})
			if err != nil {
				return err
			}
			if t.CustomerID != 0 {
				if err := strike(ctx, tx, t.CustomerID); err != nil {
					return err
				}
				if err := a.noticeAction(ctx, tx, crules, act); err != nil {
					return err
				}
			}
			if err := a.tellReporters(ctx, tx, "group", id, "removed"); err != nil {
				return err
			}
		case "restore":
			// only what the platform closed: a group its owner closed stays closed
			var ours bool
			if err := tx.QueryRow(ctx, `SELECT status='dissolved' AND dissolved_how='platform' FROM chat_groups WHERE id=$1`, g.ID).Scan(&ours); err != nil {
				return err
			}
			if !ours {
				return state
			}
			if err := a.restoreOwnGroup(ctx, tx, g); err != nil {
				return err
			}
		case "remove_member":
			if !g.active() {
				return state
			}
			who, m, err := ownTarget(ctx, tx, id, in.Handle)
			if err != nil {
				return err
			}
			if !m.in() {
				return errNotMember
			}
			if err := ownLeaveAs(ctx, tx, g, who, "banned", 0, true); err != nil {
				return err
			}
			// out for good: by a link they would be back at once, or by what they asked before
			if _, err := tx.Exec(ctx, `INSERT INTO own_group_bans (group_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, who); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='rejected', decided_at=now() WHERE group_id=$1 AND customer_id=$2 AND status='pending'`,
				id, who); err != nil {
				return err
			}
			if err := tell(ctx, tx, who, Message{Kind: "community", Key: "own.removed_by_platform", Link: "/messages",
				Title: "你被平台移出了一个群", TitleEn: "The platform took you out of a group",
				Body:   fmt.Sprintf("你被平台移出了群“%s”。原因：%s", g.Name, in.Note),
				BodyEn: fmt.Sprintf("The platform took you out of “%s”. Why: %s", g.Name, in.Note),
				Args:   map[string]string{"name": g.Name, "note": in.Note}}); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: who}); err != nil {
				return err
			}
			// its owner taken out: the group goes to the next (ZQ16)
			if err := a.ownKeepOwner(ctx, tx, g); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{GroupID: id}); err != nil {
				return err
			}
		case "block_owner":
			if g.OwnerID == 0 {
				return state
			}
			if in.Days != 30 && in.Days != -1 {
				return ErrValidation("for 30 days, or for good")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO own_group_blocks (customer_id, until, note, by_admin)
				VALUES ($1, CASE WHEN $2 < 0 THEN NULL ELSE now() + make_interval(days => $2) END, $3, $4)
				ON CONFLICT (customer_id) DO UPDATE SET until=EXCLUDED.until, note=EXCLUDED.note, by_admin=EXCLUDED.by_admin, at=now()`,
				g.OwnerID, in.Days, in.Note, actor.ID); err != nil {
				return err
			}
			m := Message{Kind: "community", Key: "own.blocked", Link: "/me/community", Args: map[string]string{"days": fmt.Sprint(in.Days), "note": in.Note},
				Title: "你暂时不能建群", TitleEn: "You cannot make groups for now",
				Body:   fmt.Sprintf("%d 天内不能新建群聊，已有的群不受影响。原因：%s", in.Days, in.Note),
				BodyEn: fmt.Sprintf("You cannot make a new group for %d days; the groups you have stay. Why: %s", in.Days, in.Note)}
			if in.Days < 0 {
				m.Key, m.Title, m.TitleEn = "own.blocked_forever", "你不能再建群", "You can no longer make groups"
				m.Body, m.BodyEn = fmt.Sprintf("不能再新建群聊，已有的群不受影响。原因：%s", in.Note), fmt.Sprintf("You cannot make new groups; the groups you have stay. Why: %s", in.Note)
			}
			if err := tell(ctx, tx, g.OwnerID, m); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: g.OwnerID}); err != nil {
				return err
			}
		case "unblock_owner":
			if g.OwnerID == 0 {
				return state
			}
			if _, err := tx.Exec(ctx, `DELETE FROM own_group_blocks WHERE customer_id=$1`, g.OwnerID); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{CustomerID: g.OwnerID}); err != nil {
				return err
			}
		default:
			return ErrValidation("unknown action")
		}
		return adminAudit(ctx, tx, actor, "own_group."+in.Action, "chat_group", id, in)
	})
}

// ownKept: the platform looked at an own group's case and found nothing
// wrong: reports had stopped it taking people in, and it takes them again.
func (a *App) ownKept(ctx context.Context, tx pgx.Tx, groupID int64) error {
	g, err := loadOwnGroup(ctx, tx, groupID, true)
	if err == ErrNotFound || err == nil && g.JoinsPausedHow != "reports" {
		return nil
	}
	if err != nil {
		return err
	}
	return a.ownJoinsOn(ctx, tx, g)
}

// OwnCountryRow is a country of the own groups' switch (ZQ28).
type OwnCountryRow struct {
	CountryCode string `json:"country_code"`
	Name        string `json:"name"`
	Groups      int    `json:"groups"`
	OwnMode     string `json:"own_mode"`
}

// OwnGroupCountries lists the countries with stores or own groups, and
// those whose switch was set.
func (a *App) OwnGroupCountries(ctx context.Context) ([]OwnCountryRow, error) {
	rows, err := a.DB.Query(ctx, `WITH c AS (
			SELECT country_code cc, max(country) nm FROM branches WHERE deleted_at IS NULL AND country_code <> '' GROUP BY country_code
			UNION SELECT country_code, '' FROM chat_groups WHERE kind = 'own' AND country_code <> ''
			UNION SELECT country_code, '' FROM group_countries
		)
		SELECT c.cc, max(c.nm), (SELECT count(*) FROM chat_groups g WHERE g.kind = 'own' AND g.status = 'active' AND g.country_code = c.cc),
			coalesce((SELECT own_mode FROM group_countries gc WHERE gc.country_code = c.cc), 'open')
		FROM c GROUP BY c.cc ORDER BY 3 DESC, 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OwnCountryRow, error) {
		var x OwnCountryRow
		return x, r.Scan(&x.CountryCode, &x.Name, &x.Groups, &x.OwnMode)
	})
}
