package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Customer groups, fourth part: the platform (docs/CUSTOMER_GROUP_DESIGN.md
// §12.5–12.6): every group with how it is doing, reading one, pausing its
// offers, keeping its customers quiet, closing it; the numbers, the
// countries and a store's own limits.

// AdminGroup is a group in the platform's list.
type AdminGroup struct {
	ID       int64  `json:"id"`
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	Brand    string `json:"brand"`
	Country  string `json:"country"`
	City     string `json:"city"`
	Name     string `json:"name"`
	Members  int    `json:"members"`
	// the last 7 days
	Joined   int     `json:"joined"`
	Left     int     `json:"left"`
	LeftRate float64 `json:"left_rate"`
	Messages int     `json:"messages"`
	Reports  int     `json:"reports"`
	// Status: active, paused (no offers), staff (customers quiet), dissolved
	Status            string     `json:"status"`
	PlatformStaffOnly bool       `json:"platform_staff_only"`
	OffersPaused      *time.Time `json:"offers_paused_until,omitempty"`
	PausedNote        string     `json:"paused_note,omitempty"`
	StaffOnlyNote     string     `json:"staff_only_note,omitempty"`
	DissolvedNote     string     `json:"dissolved_note,omitempty"`
	Speak             string     `json:"speak"`
	CreatedAt         time.Time  `json:"created_at"`
}

// AdminGroupFilter narrows the list.
type AdminGroupFilter struct {
	Country string
	Q       string
	Status  string // "", active, paused, staff, dissolved
	// ID reads one group (its page)
	ID int64
}

// AdminGroups lists the groups, those losing members or reported most first.
func (a *App) AdminGroups(ctx context.Context, f AdminGroupFilter) ([]AdminGroup, error) {
	f.Country = strings.ToUpper(strings.TrimSpace(f.Country))
	f.Q = strings.TrimSpace(f.Q)
	rows, err := a.DB.Query(ctx, `SELECT g.id, g.branch_id, b.name, CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END, b.country_code,
			coalesce(nullif(b.city, ''), b.province, ''), g.name, g.members,
			(SELECT count(*) FROM chat_group_log l WHERE l.group_id = g.id AND l.action = 'join' AND l.at > now() - interval '7 days'),
			(SELECT count(*) FROM chat_group_log l WHERE l.group_id = g.id AND l.action IN ('leave', 'move', 'remove', 'ban') AND l.at > now() - interval '7 days'),
			(SELECT count(*) FROM chat_group_messages m WHERE m.group_id = g.id AND m.created_at > now() - interval '7 days'),
			(SELECT count(*) FROM content_reports r WHERE r.created_at > now() - interval '7 days' AND (r.target_kind = 'group' AND r.target_id = g.id
				OR r.target_kind = 'gmsg' AND r.target_id IN (SELECT id FROM chat_group_messages WHERE group_id = g.id))),
			g.status, g.platform_staff_only, g.offers_paused_until, g.paused_note, g.staff_only_note, g.dissolved_note, g.speak, g.created_at
		FROM chat_groups g JOIN branches b ON b.id = g.branch_id JOIN brands br ON br.id = g.brand_id
		WHERE b.deleted_at IS NULL AND ($1 = '' OR b.country_code = $1)
			AND ($2 = '' OR g.name ILIKE '%' || $2 || '%' OR b.name ILIKE '%' || $2 || '%' OR br.name ILIKE '%' || $2 || '%')
			AND ($3::bigint = 0 OR g.id = $3)
			AND CASE $4 WHEN '' THEN true
				WHEN 'dissolved' THEN g.status = 'dissolved'
				WHEN 'staff' THEN g.status = 'active' AND g.platform_staff_only
				WHEN 'paused' THEN g.status = 'active' AND NOT g.platform_staff_only AND g.offers_paused_until > now()
				ELSE g.status = 'active' AND NOT g.platform_staff_only AND (g.offers_paused_until IS NULL OR g.offers_paused_until <= now()) END
		ORDER BY g.status = 'dissolved', g.id DESC LIMIT 500`, f.Country, f.Q, f.ID, f.Status)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminGroup, error) {
		var x AdminGroup
		var city string
		err := r.Scan(&x.ID, &x.BranchID, &x.Store, &x.Brand, &x.Country, &city, &x.Name, &x.Members, &x.Joined, &x.Left, &x.Messages,
			&x.Reports, &x.Status, &x.PlatformStaffOnly, &x.OffersPaused, &x.PausedNote, &x.StaffOnlyNote, &x.DissolvedNote, &x.Speak, &x.CreatedAt)
		x.City = city
		if x.OffersPaused != nil && !x.OffersPaused.After(time.Now()) {
			x.OffersPaused = nil
		}
		if x.Status == "active" {
			switch {
			case x.PlatformStaffOnly:
				x.Status = "staff"
			case x.OffersPaused != nil:
				x.Status = "paused"
			}
		}
		if start := x.Members + x.Left - x.Joined; start > 0 {
			x.LeftRate = float64(x.Left) / float64(start)
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	// the status is chosen in the query, before the 500 (review 58fcf7d
	// M37); what is read here says the same
	if f.Status != "" {
		list = slices.DeleteFunc(list, func(x AdminGroup) bool { return x.Status != f.Status })
	}
	// the ones to look at first: many leaving or reports
	slices.SortStableFunc(list, func(x, y AdminGroup) int {
		if (x.Status == "dissolved") != (y.Status == "dissolved") {
			if x.Status == "dissolved" {
				return 1
			}
			return -1
		}
		sx, sy := x.LeftRate*10+float64(x.Reports), y.LeftRate*10+float64(y.Reports)
		switch {
		case sx > sy:
			return -1
		case sx < sy:
			return 1
		}
		return 0
	})
	return list, nil
}

// AdminGroupView is one group for the platform: its settings, record and messages.
type AdminGroupView struct {
	AdminGroup
	Intro    string         `json:"intro"`
	Notice   string         `json:"notice"`
	Welcome  string         `json:"welcome"`
	SlowSecs int            `json:"slow_secs"`
	Messages []GroupMsg     `json:"messages_list"`
	More     bool           `json:"more"`
	Log      []GroupLogLine `json:"log"`
}

// AdminGroupOf reads a group, its messages before a seq (0: the newest), read only.
func (a *App) AdminGroupOf(ctx context.Context, id, before int64) (*AdminGroupView, error) {
	g, err := loadGroup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	// read by its id: an old group is past the list's 500 (review 58fcf7d M37)
	list, err := a.AdminGroups(ctx, AdminGroupFilter{ID: id})
	if err != nil {
		return nil, err
	}
	out := &AdminGroupView{Intro: g.Intro, Notice: g.Notice, Welcome: g.Welcome, SlowSecs: g.SlowSecs, Messages: []GroupMsg{}}
	for _, x := range list {
		if x.ID == id {
			out.AdminGroup = x
		}
	}
	if out.ID == 0 {
		return nil, ErrNotFound
	}
	cond, args := `m.group_id=$1`, []any{id}
	if before > 0 {
		cond += ` AND m.seq < $2`
		args = append(args, before)
	}
	ms, err := a.queryGroupMsgs(ctx, a.DB, cond+` ORDER BY m.seq DESC LIMIT `+fmt.Sprint(groupPageSize+1), args...)
	if err != nil {
		return nil, err
	}
	if len(ms) > groupPageSize {
		out.More, ms = true, ms[:groupPageSize]
	}
	slices.Reverse(ms)
	// the platform reads what was taken down too
	keep := map[int64]GroupMsg{}
	for _, m := range ms {
		keep[m.ID] = GroupMsg{Kind: m.Kind, Body: m.Body, Image: m.Image}
	}
	if err := a.dressGroupMsgs(ctx, g, groupReader{Platform: true, Lang: "zh"}, ms); err != nil {
		return nil, err
	}
	for _, m := range ms {
		if m.Kind == "deleted" {
			k := keep[m.ID]
			m.Kind, m.Body = k.Kind, k.Body
			if k.Image != "" {
				m.Image = groupImagePath + k.Image
			}
		}
		out.Messages = append(out.Messages, *m)
	}
	if out.Log, err = a.GroupLogOf(ctx, 0, nil, id); err != nil {
		return nil, err
	}
	return out, nil
}

// AdminGroupAction is what the platform does to a group (§12.5).
type AdminGroupAction struct {
	// Action: pause (offers, Days 7 or 30), unpause, staff_only, open_up, dissolve, restore
	Action string `json:"action"`
	Days   int    `json:"days"`
	Note   string `json:"note"`
}

// ActOnGroup does it, writes it in the group's record and the audit, and
// tells the store.
func (a *App) ActOnGroup(ctx context.Context, actor AdminActor, id int64, in AdminGroupAction) error {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 300 {
		return ErrValidation("the note is at most 300 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := loadGroup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		// only what changes something is done, told and written (B21-12)
		var fits bool
		switch in.Action {
		case "restore":
			fits = g.Status == "dissolved"
		case "unpause":
			fits = g.active() && g.OffersPausedUntil != nil
		case "open_up":
			fits = g.active() && g.PlatformStaffOnly
		default:
			fits = g.active()
		}
		if !fits && in.Action != "" {
			switch in.Action {
			case "pause", "unpause", "staff_only", "open_up", "dissolve", "restore":
				return Err(http.StatusConflict, "GROUP_STATE", "the group is not in a state for this")
			}
		}
		var text string
		switch in.Action {
		case "pause":
			if in.Days != 7 && in.Days != 30 {
				return ErrValidation("pause for 7 or 30 days")
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET offers_paused_until = now() + make_interval(days => $2), paused_note=$3, paused_by='platform' WHERE id=$1`,
				id, in.Days, in.Note); err != nil {
				return err
			}
			text = fmt.Sprintf("平台暂停了客户群“%s”发优惠 %d 天。店员可以正常说话。原因：%s", g.Name, in.Days, orDash(in.Note))
		case "unpause":
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET offers_paused_until=NULL, paused_note='', paused_by='' WHERE id=$1`, id); err != nil {
				return err
			}
			text = fmt.Sprintf("客户群“%s”可以发优惠了。", g.Name)
		case "staff_only":
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET platform_staff_only=true, staff_only_note=$2 WHERE id=$1`, id, in.Note); err != nil {
				return err
			}
			text = fmt.Sprintf("平台把客户群“%s”设为只有店员能说话。原因：%s", g.Name, orDash(in.Note))
		case "open_up":
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET platform_staff_only=false, staff_only_note='' WHERE id=$1`, id); err != nil {
				return err
			}
			text = fmt.Sprintf("客户群“%s”的顾客又可以说话了。", g.Name)
		case "dissolve":
			if in.Note == "" {
				return ErrValidation("say why the group is closed")
			}
			if err := dissolveGroup(ctx, tx, id, 0, true, in.Note); err != nil {
				return err
			}
			text = fmt.Sprintf("平台解散了客户群“%s”。原因：%s。有疑问请联系平台客服。", g.Name, in.Note)
		case "restore":
			// one that is open, or a store's meetup's (HZ89), is not given back,
			// and nobody is told it was (review d70f746 B09…B23-4)
			if back, err := restoreGroup(ctx, tx, id, 0, true, false); err != nil {
				return err
			} else if !back {
				return Err(http.StatusConflict, "GROUP_STATE", "the group is not in a state for this")
			}
			text = fmt.Sprintf("客户群“%s”已恢复。", g.Name)
		default:
			return ErrValidation("unknown action")
		}
		if in.Action != "dissolve" && in.Action != "restore" {
			if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: in.Action, Platform: true,
				Detail: map[string]any{"days": in.Days, "note": in.Note}}); err != nil {
				return err
			}
			if err := groupNotify(ctx, tx, g); err != nil {
				return err
			}
		}
		if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: g.BranchID, Text: text}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "group."+in.Action, "chat_group", id, in)
	})
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ---- the numbers ----

func (a *App) GroupRulesOf(ctx context.Context) (GroupRules, error) { return readGroupRules(ctx, a.DB) }

func (a *App) SaveGroupRules(ctx context.Context, actor AdminActor, r GroupRules) (GroupRules, error) {
	if err := r.check(); err != nil {
		return r, err
	}
	b, _ := json.Marshal(r)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO group_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=$1, updated_at=now(), updated_by=$2`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "group.rules", "group_settings", 0, r)
	})
	if err != nil {
		return r, err
	}
	forgetGroupRules()
	return r, nil
}

// GroupCountryRow is a country of the countries page: its stores and groups.
type GroupCountryRow struct {
	GroupCountry
	Name   string `json:"name"`
	Stores int    `json:"stores"`
	Groups int    `json:"groups"`
	Set    bool   `json:"set"` // a row of its own; otherwise open
}

// GroupCountries lists the countries with stores, and those set apart.
func (a *App) GroupCountries(ctx context.Context) ([]GroupCountryRow, error) {
	rows, err := a.DB.Query(ctx, `WITH c AS (
			SELECT country_code cc, max(country) nm, count(*) stores FROM branches WHERE deleted_at IS NULL AND country_code <> '' GROUP BY country_code
		)
		SELECT coalesce(c.cc, gc.country_code), coalesce(c.nm, ''), coalesce(c.stores, 0),
			(SELECT count(*) FROM chat_groups g JOIN branches b ON b.id = g.branch_id WHERE g.status = 'active' AND b.country_code = coalesce(c.cc, gc.country_code)),
			coalesce(gc.mode, 'open'), coalesce(gc.local_only, false), gc.country_code IS NOT NULL
		FROM c FULL JOIN group_countries gc ON gc.country_code = c.cc ORDER BY 3 DESC, 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupCountryRow, error) {
		var x GroupCountryRow
		err := r.Scan(&x.CountryCode, &x.Name, &x.Stores, &x.Groups, &x.Mode, &x.LocalOnly, &x.Set)
		return x, err
	})
}

// SetGroupCountry sets what a country allows (§12.6).
func (a *App) SetGroupCountry(ctx context.Context, actor AdminActor, c GroupCountry) error {
	c.CountryCode = strings.ToUpper(strings.TrimSpace(c.CountryCode))
	if len(c.CountryCode) != 2 || !slices.Contains([]string{"open", "staff", "closed"}, c.Mode) {
		return ErrValidation("a country code and open, staff or closed")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO group_countries (country_code, mode, local_only, updated_at, updated_by) VALUES ($1,$2,$3,now(),$4)
			ON CONFLICT (country_code) DO UPDATE SET mode=$2, local_only=$3, updated_at=now(), updated_by=$4`,
			c.CountryCode, c.Mode, c.LocalOnly, actor.ID); err != nil {
			return err
		}
		// the pages of the country's groups read again
		rows, err := tx.Query(ctx, `SELECT g.id, g.branch_id FROM chat_groups g JOIN branches b ON b.id = g.branch_id
			WHERE b.country_code=$1 AND g.status='active'`, c.CountryCode)
		if err != nil {
			return err
		}
		type gb struct{ g, b int64 }
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (gb, error) {
			var x gb
			return x, r.Scan(&x.g, &x.b)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			if err := notify(ctx, tx, Event{GroupID: x.g, GroupBranch: x.b}); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "group.country", "group_countries", 0, c)
	})
}

// GroupStoreLimits is a store's own numbers; nil keeps the platform's.
type GroupStoreLimits struct {
	MaxGroups  *int `json:"max_groups"`
	MaxMembers *int `json:"max_members"`
	OffersDay  *int `json:"offers_day"`
}

func (a *App) GroupStoreLimitsOf(ctx context.Context, branchID int64) (*GroupStoreLimits, error) {
	var l GroupStoreLimits
	err := a.DB.QueryRow(ctx, `SELECT max_groups, max_members, offers_day FROM group_store_limits WHERE branch_id=$1`, branchID).
		Scan(&l.MaxGroups, &l.MaxMembers, &l.OffersDay)
	if isNoRows(err) {
		return &l, nil
	}
	return &l, err
}

func (a *App) SetGroupStoreLimits(ctx context.Context, actor AdminActor, branchID int64, l GroupStoreLimits) error {
	if l.MaxGroups != nil && (*l.MaxGroups < 1 || *l.MaxGroups > 50) || l.MaxMembers != nil && (*l.MaxMembers < 10 || *l.MaxMembers > 2000) ||
		l.OffersDay != nil && (*l.OffersDay < 0 || *l.OffersDay > 20) {
		return ErrValidation("groups 1 to 50, members 10 to 2000, offers a day 0 to 20")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerBranchExists(ctx, tx, branchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO group_store_limits (branch_id, max_groups, max_members, offers_day, updated_at, updated_by)
			VALUES ($1,$2,$3,$4,now(),$5)
			ON CONFLICT (branch_id) DO UPDATE SET max_groups=$2, max_members=$3, offers_day=$4, updated_at=now(), updated_by=$5`,
			branchID, l.MaxGroups, l.MaxMembers, l.OffersDay, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "group.limits", "branch", branchID, l)
	})
}

func customerBranchExists(ctx context.Context, q Querier, branchID int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL)`, branchID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}
