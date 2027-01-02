package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Groups customers make themselves (docs/USER_GROUP_DESIGN.md): "群聊" on
// the customer's pages, 自建群 in the back office. They share the fan
// groups' tables and their messages, and are told apart by chat_groups.kind:
// an own group has no store, its owner is a customer, people come in by a
// member's link and never by being added, and its owner and up to five
// admins keep it.
//
// The border with the stores' groups is loadGroup: it finds fan groups only,
// so nothing of a store's desk or of the platform's pages of fan groups
// reaches an own group by its id. What is a customer's own in both kinds
// (reading, sending, taking back, reacting, pictures, leaving) asks anyGroup
// and goes the kind's way.
//
// brian, 2026-12-23: nothing here looks for contacts, links or the words of
// a swindle, and nobody is muted by a machine (ZQ18 and ZQ19 are not done).
// A text is read against the community's words that never go out, a picture
// for sex and violence, and that is all.
//
// This file: the platform's numbers, a group and its settings, the
// customer's list and page. Links and joining are in owngroups_links.go,
// members and their keeping in owngroups_members.go, messages in
// owngroups_msg.go.

// OwnRules are the platform's numbers for own groups (ZQ2–ZQ5, ZQ12, ZQ14,
// ZQ15, ZQ21): kept apart from the fan groups' rules.
type OwnRules struct {
	// MaxMembers a group holds
	MaxMembers int `json:"max_members"`
	// a new account (younger than NewbieDays and with no finished order) may
	// make NewbieGroups groups of NewbieMembers people
	NewbieDays    int `json:"newbie_days"`
	NewbieGroups  int `json:"newbie_groups"`
	NewbieMembers int `json:"newbie_members"`
	// MaxOwned groups one customer made and still has; MaxIn own groups they
	// are in at a time; JoinsPerDay new ones a day
	MaxOwned    int `json:"max_owned"`
	MaxIn       int `json:"max_in"`
	JoinsPerDay int `json:"joins_per_day"`
	// Admins a group may have; AtAllDay times a day everyone is @-ed in it
	Admins   int `json:"admins"`
	AtAllDay int `json:"at_all_day"`
	// PerMinute messages of one member in one group; ImagesHour pictures of one member
	PerMinute  int `json:"per_minute"`
	ImagesHour int `json:"images_hour"`
	// RequestHours a request to come in waits; RejectDays before one refused may ask again
	RequestHours int `json:"request_hours"`
	RejectDays   int `json:"reject_days"`
	// HideFrom: a group of this many may hide its list of members
	HideFrom int `json:"hide_from"`
	// NotifyAllMax: a smaller group pushes every message unless a member says otherwise
	NotifyAllMax int `json:"notify_all_max"`
	// the brakes (ZQ17): LinkNewHour new accounts by one link in an hour stop
	// the link; one who came into JoinsHour groups in an hour asks at the next
	LinkNewHour int `json:"link_new_hour"`
	JoinsHour   int `json:"joins_hour"`
	// FloodGroups (ZQ20): the same words or picture sent to this many groups
	// in an hour are stopped at this one
	FloodGroups int `json:"flood_groups"`
	// FoldReports people reporting a message fold it (ZQ23); StopReports
	// reporting a group in a week, or more than StopPct of its members if
	// that is fewer, stop it taking people in (ZQ24)
	FoldReports int `json:"fold_reports"`
	StopReports int `json:"stop_reports"`
	StopPct     int `json:"stop_pct"`
	// BlockAfter groups of one owner closed by the platform keep them from
	// making another for BlockDays; one more, for good (ZQ25)
	BlockAfter int `json:"block_after"`
	BlockDays  int `json:"block_days"`
	// 群友私聊 (dm.go): DMFirst messages before the other answers; a new
	// account writes to DMNewDay new people a day
	DMFirst  int `json:"dm_first"`
	DMNewDay int `json:"dm_new_day"`
}

func defaultOwnRules() OwnRules {
	return OwnRules{MaxMembers: 200, NewbieDays: 7, NewbieGroups: 1, NewbieMembers: 20, MaxOwned: 10, MaxIn: 50, JoinsPerDay: 10,
		Admins: 5, AtAllDay: 3, PerMinute: 10, ImagesHour: 20, RequestHours: 48, RejectDays: 7, HideFrom: 50, NotifyAllMax: 50,
		LinkNewHour: 10, JoinsHour: 5, FloodGroups: 3, FoldReports: 3, StopReports: 5, StopPct: 10, BlockAfter: 2, BlockDays: 30,
		DMFirst: 3, DMNewDay: 5}
}

func (r OwnRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(r.MaxMembers, 3, 500), !in(r.NewbieDays, 0, 90), !in(r.NewbieGroups, 0, 50), !in(r.NewbieMembers, 3, 500),
		!in(r.MaxOwned, 1, 100), !in(r.MaxIn, 1, 500), !in(r.JoinsPerDay, 1, 100), !in(r.Admins, 0, 20), !in(r.AtAllDay, 0, 50),
		!in(r.PerMinute, 1, 120), !in(r.ImagesHour, 0, 200), !in(r.RequestHours, 1, 720), !in(r.RejectDays, 0, 90),
		!in(r.HideFrom, 2, 500), !in(r.NotifyAllMax, 0, 500),
		!in(r.LinkNewHour, 2, 500), !in(r.JoinsHour, 1, 100), !in(r.FloodGroups, 2, 50), !in(r.FoldReports, 1, 50),
		!in(r.StopReports, 2, 100), !in(r.StopPct, 1, 100), !in(r.BlockAfter, 1, 20), !in(r.BlockDays, 1, 365),
		!in(r.DMFirst, 1, 50), !in(r.DMNewDay, 0, 200):
		return ErrValidation("a number of the own groups' rules is out of range")
	}
	return nil
}

var ownCache = struct {
	sync.Mutex
	at    time.Time
	rules OwnRules
}{}

// ownRules are the rules in force, read again every half minute.
func (a *App) ownRules(ctx context.Context) (OwnRules, error) {
	ownCache.Lock()
	if !ownCache.at.IsZero() && time.Since(ownCache.at) < communityCacheFor {
		r := ownCache.rules
		ownCache.Unlock()
		return r, nil
	}
	ownCache.Unlock()
	r, err := readOwnRules(ctx, a.DB)
	if err != nil {
		return r, err
	}
	ownCache.Lock()
	ownCache.rules, ownCache.at = r, time.Now()
	ownCache.Unlock()
	return r, nil
}

func readOwnRules(ctx context.Context, q Querier) (OwnRules, error) {
	r := defaultOwnRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT own_rules FROM group_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(raw, &r) // saved numbers over the defaults
	return r, nil
}

func (a *App) OwnGroupRulesOf(ctx context.Context) (OwnRules, error) { return readOwnRules(ctx, a.DB) }

func (a *App) SaveOwnGroupRules(ctx context.Context, actor AdminActor, r OwnRules) (OwnRules, error) {
	if err := r.check(); err != nil {
		return r, err
	}
	b, _ := json.Marshal(r)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO group_settings (id, own_rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET own_rules=$1, updated_at=now(), updated_by=$2`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "group.own_rules", "group_settings", 0, r)
	})
	if err != nil {
		return r, err
	}
	ownCache.Lock()
	ownCache.at = time.Time{}
	ownCache.Unlock()
	return r, nil
}

// ownCountryMode is the platform's switch of own groups in a country (ZQ28):
// open, join_only (none may be made) or closed.
func ownCountryMode(ctx context.Context, q Querier, cc string) (string, error) {
	mode := "open"
	err := q.QueryRow(ctx, `SELECT own_mode FROM group_countries WHERE country_code=$1`, cc).Scan(&mode)
	if isNoRows(err) {
		return "open", nil
	}
	return mode, err
}

// SetOwnGroupCountry sets the switch of a country; the fan groups' own
// switch of the same country stays as it is.
func (a *App) SetOwnGroupCountry(ctx context.Context, actor AdminActor, cc, mode string) error {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if _, ok := dialCodes[cc]; !ok || !slices.Contains([]string{"open", "join_only", "closed"}, mode) {
		return ErrValidation("a country code and open, join_only or closed")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// own_closed_at: from when the country's groups are only read; 30 days on they close (ZQ28, OwnGroupSweep)
		if _, err := tx.Exec(ctx, `INSERT INTO group_countries (country_code, own_mode, own_closed_at, updated_at, updated_by)
			VALUES ($1, $2, CASE WHEN $2 = 'closed' THEN now() END, now(), $3)
			ON CONFLICT (country_code) DO UPDATE SET own_mode=$2, updated_at=now(), updated_by=$3,
				own_closed_at = CASE WHEN $2 <> 'closed' THEN NULL WHEN group_countries.own_mode = 'closed' THEN coalesce(group_countries.own_closed_at, now()) ELSE now() END`,
			cc, mode, actor.ID); err != nil {
			return err
		}
		// the open pages of the country's groups read again
		rows, err := tx.Query(ctx, `SELECT id FROM chat_groups WHERE kind='own' AND country_code=$1 AND status='active'`, cc)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := notify(ctx, tx, Event{GroupID: id}); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "group.own_country", "group_countries", 0, map[string]any{"country_code": cc, "own_mode": mode})
	})
}

// phoneCountry is the country of a number's calling code: the longest code
// that begins it. Codes several countries share go to the largest of them.
func phoneCountry(phone string) string {
	shared := map[string]string{"1": "US", "7": "RU", "39": "IT", "599": "CW"}
	best, bestCC := "", ""
	for cc, d := range dialCodes {
		if !strings.HasPrefix(phone, "+"+d) || len(d) < len(best) {
			continue
		}
		if len(d) > len(best) || cc < bestCC {
			best, bestCC = d, cc
		}
	}
	if cc, ok := shared[best]; ok {
		return cc
	}
	return bestCC
}

// ---- a group ----

const ownGroupCols = `g.id, g.name, g.intro, g.notice, g.notice_at, g.speak, g.slow_secs, g.muted_until, g.status, g.dissolved_at, g.dissolved_note,
	g.platform_staff_only, g.members, g.last_seq, g.last_at, g.last_kind, g.last_text, g.last_sealed, g.created_at,
	coalesce(g.owner_id, 0), g.country_code, g.avatar, g.join_approval, g.members_hidden, g.new_see_days, g.invite_by_members,
	g.link_days, g.link_max, coalesce(g.transfer_to, 0), g.transfer_at, g.joins_paused_at, g.joins_paused_how,
	coalesce(g.meetup_id, 0), g.meetup_state`

// ownGroupDest is where a row of ownGroupCols goes.
func ownGroupDest(g *chatGroup) []any {
	return []any{&g.ID, &g.Name, &g.Intro, &g.Notice, &g.NoticeAt, &g.Speak, &g.SlowSecs, &g.MutedUntil, &g.Status, &g.DissolvedAt, &g.DissolvedNote,
		&g.PlatformStaffOnly, &g.Members, &g.LastSeq, &g.LastAt, &g.LastKind, &g.LastText, &g.lastSealed, &g.CreatedAt,
		&g.OwnerID, &g.Country, &g.Avatar, &g.JoinApproval, &g.MembersHidden, &g.NewSeeDays, &g.InviteByMembers,
		&g.LinkDays, &g.LinkMax, &g.TransferTo, &g.TransferAt, &g.JoinsPausedAt, &g.JoinsPausedHow,
		&g.MeetupID, &g.MeetupState}
}

func ownGroupTidy(g *chatGroup) {
	g.Kind, g.Timezone, g.NoticeCards, g.WelcomeCards = "own", "UTC", []CardRef{}, []CardRef{}
	// an offer of the group nobody took in a week is no offer
	if g.TransferAt == nil || time.Since(*g.TransferAt) > ownTransferFor {
		g.TransferTo, g.TransferAt = 0, nil
	}
}

// loadOwnGroup is a group customers made.
func loadOwnGroup(ctx context.Context, q Querier, id int64, lock bool) (*chatGroup, error) {
	sql := `SELECT ` + ownGroupCols + ` FROM chat_groups g WHERE g.id=$1 AND g.kind='own'`
	if lock {
		sql += ` FOR UPDATE`
	}
	var g chatGroup
	err := q.QueryRow(ctx, sql, id).Scan(ownGroupDest(&g)...)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ownGroupTidy(&g)
	return &g, nil
}

// anyGroup is a group of either kind: for what a customer does in both.
func anyGroup(ctx context.Context, q Querier, id int64, lock bool) (*chatGroup, error) {
	g, err := loadGroup(ctx, q, id, lock)
	if err == ErrNotFound {
		return loadOwnGroup(ctx, q, id, lock)
	}
	return g, err
}

// isOwnGroup says whether the id is a group customers made.
func isOwnGroup(ctx context.Context, q Querier, id int64) (bool, error) {
	var own bool
	err := q.QueryRow(ctx, `SELECT kind = 'own' FROM chat_groups WHERE id=$1`, id).Scan(&own)
	if isNoRows(err) {
		return false, ErrNotFound
	}
	return own, err
}

// historyDays is what a new member reads from before they joined: the
// platform's days in a store's group (Q14); in an own group nothing, or the
// three days its owner allowed (ZQ13).
func (a *App) historyDays(ctx context.Context, g *chatGroup) (int, error) {
	if g.own() {
		return g.NewSeeDays, nil
	}
	rules, err := a.groupRules(ctx)
	return rules.HistoryDays, err
}

const (
	ownNameMax     = 30
	ownIntroMax    = 200
	ownNoticeMax   = 500
	ownNickMax     = 20
	ownNoteMax     = 50
	ownTransferFor = 7 * 24 * time.Hour
	// ownReadAfter: how long those of a closed group can still read it (§7.6)
	ownReadAfter = 30 * 24 * time.Hour
	// ownListMore: the groups on a customer's list beyond how many they may be
	// in, meetups' and those closed over them (review d70f746 B48-21)
	ownListMore = 100
)

var (
	errGroupOwnerOnly = Err(http.StatusForbidden, "OWNER_ONLY", "only the group's owner can do this")
	errGroupAdminOnly = Err(http.StatusForbidden, "ADMIN_ONLY", "only the group's owner and admins can do this")
	errOutranked      = Err(http.StatusForbidden, "OUTRANKED", "an admin cannot do this to the owner or another admin")
	errOwnerNotes     = Err(http.StatusForbidden, "OWNER_NOTES", "read what a group's owner answers for first")
	errOwnerLeave     = Err(http.StatusConflict, "OWNER_LEAVE", "hand the group over or close it first")
	errLinkGone       = Err(http.StatusGone, "LINK_GONE", "this link no longer works")
	errInviteOff      = Err(http.StatusForbidden, "INVITE_OFF", "the owner keeps inviting to the owner and admins")
	errOwnBanned      = Err(http.StatusForbidden, "GROUP_BANNED", "you cannot join this group")
	errOwnPaused      = Err(http.StatusConflict, "GROUP_PAUSED", "the platform paused this group")
	// reporting an own group and what is said in it comes with the platform's pages of own groups
	errJoinsPaused = Err(http.StatusConflict, "GROUP_NO_JOIN", "this group takes nobody in for now")
	errLinkStopped = Err(http.StatusConflict, "LINK_STOPPED", "too many new accounts came by your link; the owner or an admin can open it again")
	errOwnFlood    = Err(http.StatusTooManyRequests, "GROUP_FLOOD", "you sent the same to other groups just now")
	// ownReservedNames are in no group's name or member's name in a group
	// (ZQ6): they would pass for the platform's or a store's people.
	ownReservedNames = []string{"官方", "客服", "平台", "河马", "河馬", "管理员", "管理員", "official", "support"}
)

func errOwnLimit(what string, n int, newbie bool) *Error {
	e := Err(http.StatusConflict, "OWN_GROUP_LIMIT", "that is as many groups as you can have")
	e.Details = map[string]any{"what": what, "limit": n, "newbie": newbie}
	return e
}

// ownTextOK reads a name, an introduction or a notice of an own group: its
// length and the words that never go out. Contacts and links are let be.
func (a *App) ownTextOK(ctx context.Context, text string, max int, reserved bool) error {
	if utf8.RuneCountInString(text) > max {
		return ErrValidation(fmt.Sprintf("at most %d characters", max))
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if reserved {
		n := normText(text)
		for _, r := range ownReservedNames {
			if strings.Contains(n, r) {
				return errNameReserved
			}
		}
	}
	chk, err := a.checkText(ctx, text, true)
	if err != nil {
		return err
	}
	if chk.Block {
		return errBlocked(chk.BlockRule)
	}
	return nil
}

// ownNewbie: an account the limits of new ones hold for (ZQ2).
func ownNewbie(r OwnRules, joined time.Time, hasOrder bool) bool {
	return !hasOrder && time.Since(joined) < time.Duration(r.NewbieDays)*24*time.Hour
}

// ownMaxMembers is how many the group holds now: fewer while its owner is a
// new account.
func ownMaxMembers(ctx context.Context, q Querier, r OwnRules, g *chatGroup) (int, error) {
	var joined time.Time
	var hasOrder bool
	err := q.QueryRow(ctx, `SELECT c.created_at, EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id
		AND `+levelDoneSQL+`) FROM customers c WHERE c.id=$1`, g.OwnerID).Scan(&joined, &hasOrder)
	if isNoRows(err) {
		return r.MaxMembers, nil
	}
	if err != nil {
		return 0, err
	}
	if ownNewbie(r, joined, hasOrder) {
		return min(r.NewbieMembers, r.MaxMembers), nil
	}
	return r.MaxMembers, nil
}

// OwnGroupIn is a new group.
type OwnGroupIn struct {
	Name  string `json:"name"`
	Intro string `json:"intro"`
	// Country: where the customer's pages are set (ZQ28); without it, their number's
	Country string `json:"country"`
	// NotesOK: they read what an owner answers for (ZQ4), asked once
	NotesOK bool `json:"notes_ok"`
	// Anyway: make it though its name reads like a store's (ZQ6)
	Anyway bool `json:"anyway"`
}

// OwnQuota is what the "new group" page shows before anything is typed.
type OwnQuota struct {
	// Why it cannot be made now: "", gate, muted, off, closed, blocked, limit
	Why   string   `json:"why,omitempty"`
	Gate  []string `json:"gate,omitempty"`
	Owned int      `json:"owned"`
	Max   int      `json:"max"`
	// Newbie: a new account, with its smaller numbers
	Newbie     bool `json:"newbie"`
	MaxMembers int  `json:"max_members"`
	// NeedNotes: the owner's notes were not read yet
	NeedNotes bool `json:"need_notes"`
	// BlockedUntil: why is "blocked" until then; without it, for good (ZQ25)
	BlockedUntil *time.Time `json:"blocked_until,omitempty"`
}

// ownQuota answers what the customer may make; the transaction of a
// creation asks it again under its lock.
func (a *App) ownQuota(ctx context.Context, q Querier, customerID int64, country string) (*OwnQuota, *writerState, string, error) {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	w, err := a.writer(ctx, q, customerID)
	if err != nil {
		return nil, nil, "", err
	}
	out := &OwnQuota{}
	if !w.ageOK {
		out.Gate = append(out.Gate, "age")
	}
	if !w.rulesOK {
		out.Gate = append(out.Gate, "rules")
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	if _, ok := dialCodes[country]; !ok {
		country = phoneCountry(w.phone)
	}
	mode, err := ownCountryMode(ctx, q, country)
	if err != nil {
		return nil, nil, "", err
	}
	var notes bool
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_groups WHERE kind='own' AND owner_id=$1 AND status='active' AND meetup_state IN ('', 'kept')),
			coalesce((SELECT group_owner_ok_at IS NOT NULL FROM community_profiles WHERE customer_id=$1), false)`, customerID).
		Scan(&out.Owned, &notes); err != nil {
		return nil, nil, "", err
	}
	out.NeedNotes = !notes
	blocked, until, err := ownBlock(ctx, q, rules, customerID)
	if err != nil {
		return nil, nil, "", err
	}
	out.Newbie = ownNewbie(rules, w.joined, w.hasOrder)
	out.Max, out.MaxMembers = rules.MaxOwned, rules.MaxMembers
	if out.Newbie {
		out.Max, out.MaxMembers = min(rules.NewbieGroups, rules.MaxOwned), min(rules.NewbieMembers, rules.MaxMembers)
	}
	switch {
	case w.off:
		out.Why = "off"
	case len(out.Gate) > 0:
		out.Why = "gate"
	case w.muted != nil:
		out.Why = "muted"
	case mode != "open":
		out.Why = "closed"
	case blocked:
		out.Why, out.BlockedUntil = "blocked", until
	case out.Owned >= out.Max:
		out.Why = "limit"
	}
	return out, w, country, nil
}

func (a *App) OwnGroupQuota(ctx context.Context, customerID int64, country string) (*OwnQuota, error) {
	out, _, _, err := a.ownQuota(ctx, a.DB, customerID, country)
	return out, err
}

// CreateOwnGroup makes a group (ZQ1–ZQ7): its maker is its owner and its
// first member.
func (a *App) CreateOwnGroup(ctx context.Context, customerID int64, in OwnGroupIn) (int64, error) {
	in.Name, in.Intro = strings.TrimSpace(in.Name), strings.TrimSpace(in.Intro)
	if in.Name == "" {
		return 0, ErrValidation("give the group a name")
	}
	if err := a.ownTextOK(ctx, in.Name, ownNameMax, true); err != nil {
		return 0, err
	}
	if err := a.ownTextOK(ctx, in.Intro, ownIntroMax, false); err != nil {
		return 0, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one customer's groups one at a time: limits counted twice would let two through
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
			return err
		}
		q, w, country, err := a.ownQuota(ctx, tx, customerID, in.Country)
		if err != nil {
			return err
		}
		switch q.Why {
		case "off":
			return errCommunityOff
		case "gate":
			return errGate(q.Gate...)
		case "muted":
			return errMuted(*w.muted)
		case "closed":
			return errGroupsOff
		case "blocked":
			return errOwnBlocked(q.BlockedUntil)
		case "limit":
			return errOwnLimit("owned", q.Max, q.Newbie)
		}
		if q.NeedNotes && !in.NotesOK {
			return errOwnerNotes
		}
		var inNow int
		if err := tx.QueryRow(ctx, ownInCount, customerID).Scan(&inNow); err != nil {
			return err
		}
		if inNow >= rules.MaxIn {
			e := Err(http.StatusConflict, "GROUP_TOO_MANY", "you are in too many groups; leave one first")
			e.Details = map[string]any{"limit": rules.MaxIn}
			return e
		}
		if !in.Anyway {
			if err := notLikeBrand(ctx, tx, in.Name); err != nil {
				return err
			}
		}
		if q.NeedNotes {
			if _, err := tx.Exec(ctx, `UPDATE community_profiles SET group_owner_ok_at=now() WHERE customer_id=$1`, customerID); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO chat_groups (kind, owner_id, name, intro, country_code, speak, slow_secs, members)
			VALUES ('own', $1, $2, $3, $4, 'all', 0, 1) RETURNING id`, customerID, in.Name, in.Intro, country).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, source, role) VALUES ($1,$2,'create','owner')`,
			id, customerID); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: id, CustomerID: customerID, Action: "own_create", ByCustomer: customerID,
			Detail: map[string]any{"name": in.Name, "country": country}}); err != nil {
			return err
		}
		g, err := loadOwnGroup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := a.ownSys(ctx, tx, g, customerID, ownSysLine{Type: "create", Who: customerID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{CustomerID: customerID})
	})
	return id, err
}

// ownInCount counts the own groups a customer ($1) is in; a meetup's group
// is none of them while it is one (HZ42).
const ownInCount = `SELECT count(*) FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id AND g.kind = 'own'
	AND g.meetup_state IN ('', 'kept') WHERE m.customer_id=$1 AND m.left_at IS NULL`

// OwnGroupPatch changes a group's settings; what is left out stays. Its
// owner and admins change the first lot, its owner alone the second (§8).
type OwnGroupPatch struct {
	Name         *string `json:"name"`
	Intro        *string `json:"intro"`
	Notice       *string `json:"notice"`
	Speak        *string `json:"speak"` // all, admins
	SlowSecs     *int    `json:"slow_secs"`
	JoinApproval *bool   `json:"join_approval"`
	LinkDays     *int    `json:"link_days"`
	LinkMax      *int    `json:"link_max"`
	NoAvatar     *bool   `json:"no_avatar"` // back to the members' faces

	MembersHidden   *bool `json:"members_hidden"`
	NewSeeDays      *int  `json:"new_see_days"`
	InviteByMembers *bool `json:"invite_by_members"`

	// Anyway: the new name reads like a store's, and it is meant (ZQ6)
	Anyway bool `json:"anyway"`
}

// notLikeBrand asks once about a name that reads like a store's, made or
// changed to: it goes on when they say so (ZQ6; review d70f746 F21-13: a
// group renamed was not asked).
func notLikeBrand(ctx context.Context, q Querier, name string) error {
	var brand string
	err := q.QueryRow(ctx, `SELECT x.name FROM (
			SELECT br.name FROM brands br JOIN branches b ON b.id = br.branch_id WHERE b.deleted_at IS NULL AND br.status = 'active'
			UNION SELECT b.name FROM branches b WHERE b.deleted_at IS NULL) x
		WHERE char_length(x.name) >= 2 AND position(lower(x.name) in lower($1)) > 0 ORDER BY char_length(x.name) DESC LIMIT 1`, name).Scan(&brand)
	if err != nil && !isNoRows(err) {
		return err
	}
	if brand != "" {
		e := Err(http.StatusConflict, "LIKE_BRAND", "the name reads like a store's group")
		e.Details = map[string]any{"brand": brand}
		return e
	}
	return nil
}

// ownActor reads the group under a lock and the member doing something in
// it; admin says they must be its owner or an admin, owner its owner.
func ownActor(ctx context.Context, tx pgx.Tx, groupID, customerID int64, admin, owner bool) (*chatGroup, *groupMember, error) {
	g, err := loadOwnGroup(ctx, tx, groupID, true)
	if err != nil {
		return nil, nil, err
	}
	m, err := loadMember(ctx, tx, groupID, customerID)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case !m.in():
		return nil, nil, errNotMember
	case !g.active():
		return nil, nil, errGroupGone
	case owner && m.Role != "owner":
		return nil, nil, errGroupOwnerOnly
	case admin && !m.admin():
		return nil, nil, errGroupAdminOnly
	}
	return g, m, nil
}

// UpdateOwnGroup changes a group's settings.
func (a *App) UpdateOwnGroup(ctx context.Context, customerID, groupID int64, in OwnGroupPatch) error {
	for _, t := range []struct {
		s        *string
		max      int
		reserved bool
	}{{in.Name, ownNameMax, true}, {in.Intro, ownIntroMax, false}, {in.Notice, ownNoticeMax, false}} {
		if t.s == nil {
			continue
		}
		*t.s = strings.TrimSpace(*t.s)
		if err := a.ownTextOK(ctx, *t.s, t.max, t.reserved); err != nil {
			return err
		}
	}
	switch {
	case in.Name != nil && *in.Name == "":
		return ErrValidation("give the group a name")
	case in.Speak != nil && *in.Speak != "all" && *in.Speak != "admins":
		return ErrValidation("all or admins")
	case in.SlowSecs != nil && !slices.Contains(groupSlowSteps, *in.SlowSecs):
		return ErrValidation("unknown slow mode")
	case in.LinkDays != nil && !slices.Contains([]int{0, 1, 7, 30}, *in.LinkDays):
		return ErrValidation("a link lasts 1, 7 or 30 days, or always")
	case in.LinkMax != nil && !slices.Contains([]int{0, 10, 50, 100}, *in.LinkMax):
		return ErrValidation("a link lets in 10, 50 or 100 people, or any number")
	case in.NewSeeDays != nil && *in.NewSeeDays != 0 && *in.NewSeeDays != 3:
		return ErrValidation("new members read nothing from before, or 3 days")
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		ownerOnly := in.MembersHidden != nil || in.NewSeeDays != nil || in.InviteByMembers != nil
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, ownerOnly)
		if err != nil {
			return err
		}
		if in.MembersHidden != nil && *in.MembersHidden && !g.MembersHidden && g.Members < rules.HideFrom {
			e := Err(http.StatusConflict, "GROUP_TOO_SMALL", "a group this small shows its members")
			e.Details = map[string]any{"from": rules.HideFrom}
			return e
		}
		changed := map[string]any{}
		set := func(col string, old, val any) error {
			if old == val {
				return nil
			}
			changed[col] = val
			_, err := tx.Exec(ctx, `UPDATE chat_groups SET `+col+`=$2 WHERE id=$1`, groupID, val)
			return err
		}
		renamed := in.Name != nil && *in.Name != g.Name
		if renamed && !in.Anyway {
			if err := notLikeBrand(ctx, tx, *in.Name); err != nil {
				return err
			}
		}
		for _, c := range []struct {
			col      string
			old, val any
			given    bool
		}{
			{"name", g.Name, deref(in.Name), in.Name != nil}, {"intro", g.Intro, deref(in.Intro), in.Intro != nil},
			{"speak", g.Speak, deref(in.Speak), in.Speak != nil}, {"slow_secs", g.SlowSecs, deref(in.SlowSecs), in.SlowSecs != nil},
			{"join_approval", g.JoinApproval, deref(in.JoinApproval), in.JoinApproval != nil},
			{"link_days", g.LinkDays, deref(in.LinkDays), in.LinkDays != nil}, {"link_max", g.LinkMax, deref(in.LinkMax), in.LinkMax != nil},
			{"members_hidden", g.MembersHidden, deref(in.MembersHidden), in.MembersHidden != nil},
			{"new_see_days", g.NewSeeDays, deref(in.NewSeeDays), in.NewSeeDays != nil},
			{"invite_by_members", g.InviteByMembers, deref(in.InviteByMembers), in.InviteByMembers != nil},
		} {
			if !c.given {
				continue
			}
			if err := set(c.col, c.old, c.val); err != nil {
				return err
			}
		}
		if in.Notice != nil && *in.Notice != g.Notice {
			changed["notice"] = true
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET notice=$2, notice_at=CASE WHEN $2 = '' THEN NULL ELSE now() END WHERE id=$1`,
				groupID, *in.Notice); err != nil {
				return err
			}
		}
		if in.NoAvatar != nil && *in.NoAvatar && g.Avatar != "" {
			changed["avatar"] = ""
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET avatar='' WHERE id=$1`, groupID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM chat_group_images WHERE token=$1 AND group_id=$2`, g.Avatar, groupID); err != nil {
				return err
			}
		}
		if len(changed) == 0 {
			return nil
		}
		// every link of the group lasts and lets in what the group says now
		// (ZQ10); one run out already is dead and stays so (§20.1)
		if _, ok := changed["link_days"]; ok {
			if _, err := tx.Exec(ctx, `UPDATE group_links SET revoked_at=now(), revoked_how='expired'
				WHERE group_id=$1 AND revoked_at IS NULL AND expires_at <= now()`, groupID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE group_links SET expires_at = CASE WHEN $2 = 0 THEN NULL ELSE now() + make_interval(days => $2) END
				WHERE group_id=$1 AND revoked_at IS NULL`, groupID, *in.LinkDays); err != nil {
				return err
			}
		}
		if _, ok := changed["link_max"]; ok {
			if _, err := tx.Exec(ctx, `UPDATE group_links SET max_uses=$2 WHERE group_id=$1 AND revoked_at IS NULL`, groupID, *in.LinkMax); err != nil {
				return err
			}
		}
		// a group that stops looking at who comes: those who waited open
		// their link again and are in; their requests lapse
		if v, ok := changed["join_approval"]; ok && v == false {
			if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE group_id=$1 AND status='pending'`, groupID); err != nil {
				return err
			}
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, Action: "edit", ByCustomer: customerID, Detail: changed}); err != nil {
			return err
		}
		if renamed {
			if err := a.ownSys(ctx, tx, g, customerID, ownSysLine{Type: "name", By: customerID, Text: *in.Name}); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// OwnMuteAll stops everyone but the owner and the admins from speaking for
// some minutes (§7.4); 0 lets them speak again.
func (a *App) OwnMuteAll(ctx context.Context, customerID, groupID int64, minutes int) error {
	if !slices.Contains([]int{0, 60, 480, 1440}, minutes) {
		return ErrValidation("1, 8 or 24 hours")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, _, err := ownActor(ctx, tx, groupID, customerID, true, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET muted_until = CASE WHEN $2 = 0 THEN NULL ELSE now() + make_interval(mins => $2) END WHERE id=$1`,
			groupID, minutes); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, Action: "mute_all", ByCustomer: customerID, Detail: map[string]any{"minutes": minutes}}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

// ---- how a group looks ----

// ownFaces are the first nine members of each group, its owner first: the
// group's picture when it has none of its own. A group that hides its
// members shows its owner and admins.
func ownFaces(ctx context.Context, q Querier, ids []int64) (map[int64][]PostFace, error) {
	out := map[int64][]PostFace{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT x.group_id, x.customer_id, x.nick FROM (
			SELECT m.group_id, m.customer_id, m.nick, row_number() OVER (PARTITION BY m.group_id
				ORDER BY (m.role = 'owner') DESC, (m.role = 'admin') DESC, m.joined_at, m.customer_id) n
			FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id
			WHERE m.group_id = ANY($1) AND m.left_at IS NULL AND (NOT g.members_hidden OR m.role <> 'member')) x
		WHERE x.n <= 9 ORDER BY x.group_id, x.n`, ids)
	if err != nil {
		return nil, err
	}
	type gm struct {
		g, c int64
		nick string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (gm, error) {
		var x gm
		return x, r.Scan(&x.g, &x.c, &x.nick)
	})
	if err != nil {
		return nil, err
	}
	people := make([]int64, len(list))
	for i, x := range list {
		people[i] = x.c
	}
	faces, err := customerFaces(ctx, q, people)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		f := faces[x.c]
		// what they go by in this group, as its member list says
		if x.nick != "" {
			f.Name = x.nick
		}
		out[x.g] = append(out[x.g], f)
	}
	return out, nil
}

func ownAvatar(g *chatGroup) string {
	if g.Avatar == "" {
		return ""
	}
	return groupImagePath + g.Avatar
}

func ownGroupFaces(ctx context.Context, q Querier, gs []*chatGroup) ([]GroupFace, error) {
	ids := make([]int64, len(gs))
	for i, g := range gs {
		ids[i] = g.ID
	}
	faces, err := ownFaces(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]GroupFace, len(gs))
	for i, g := range gs {
		out[i] = GroupFace{ID: g.ID, Name: g.Name, Intro: g.Intro, Members: g.Members, Speak: g.Speak, Status: g.Status,
			Kind: "own", Avatar: ownAvatar(g), Faces: faces[g.ID]}
	}
	return out, nil
}

// ownUnread is how many messages of a group customers made (g) a member (m)
// has not read, and ownListed which of customer $1's are on their list: the
// ones they are in, and one that was closed for as long as it can be read
// (after, the parameter with those seconds).
const ownUnread = `(SELECT count(*) FROM chat_group_messages x WHERE x.group_id = g.id AND x.seq > m.read_seq AND x.status = 'published' AND x.kind <> 'sys'
	AND x.customer_id IS DISTINCT FROM m.customer_id AND x.created_at >= m.joined_at - make_interval(days => g.new_see_days)
	AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = g.id AND h.customer_id = m.customer_id AND h.hidden_id = x.customer_id))`

func ownListed(after string) string {
	return `g.kind = 'own' AND m.customer_id=$1
		AND (m.left_at IS NULL OR (m.left_how = 'dissolved' AND g.dissolved_at > now() - make_interval(secs => ` + after + `)))`
}

// myOwnGroups are the own groups on a customer's list: those they are in,
// and for a while those that were closed over them, to be read.
func (a *App) myOwnGroups(ctx context.Context, customerID int64, only ...int64) ([]MyGroup, error) {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+ownGroupCols+`, m.read_seq, m.alert_seq, m.notify_mode, m.left_at IS NOT NULL, m.role, m.joined_at,
			coalesce(g.notice_at > coalesce(m.notice_seen_at, m.joined_at), false),
			`+ownUnread+`,
			coalesce((SELECT CASE WHEN m.customer_id = ANY(x.mentions) OR x.at_all THEN 'at' ELSE 'reply' END FROM chat_group_messages x
				WHERE x.group_id = g.id AND x.seq = m.alert_seq AND x.status = 'published'), ''),
			CASE WHEN m.role <> 'member' AND m.left_at IS NULL THEN (SELECT count(*) FROM group_join_requests r
				WHERE r.group_id = g.id AND r.status = 'pending' AND r.created_at > now() - make_interval(hours => $2)) ELSE 0 END
		FROM chat_groups g JOIN chat_group_members m ON m.group_id = g.id
		WHERE `+ownListed("$3")+onlyThese("g.id", 5)+`
		ORDER BY coalesce(g.last_at, m.joined_at) DESC LIMIT $4`, customerID, rules.RequestHours, ownReadAfter.Seconds(), rules.MaxIn+ownListMore, only)
	if err != nil {
		return nil, err
	}
	var gs []*chatGroup
	var out []MyGroup
	for rows.Next() {
		var g chatGroup
		var mg MyGroup
		var readSeq, alertSeq int64
		var mode, alert string
		var left bool
		var joined time.Time
		if err := rows.Scan(append(ownGroupDest(&g), &readSeq, &alertSeq, &mode, &left, &mg.Role, &joined, &mg.NewNotice, &mg.Unread, &alert, &mg.Requests)...); err != nil {
			rows.Close()
			return nil, err
		}
		ownGroupTidy(&g)
		if alertSeq > readSeq {
			mg.Alert = alert
		}
		if left {
			mg.Unread, mg.Alert, mg.NewNotice = 0, "", false
		}
		if left || mg.Role == "member" {
			mg.Role = ""
		}
		mg.Meetup = g.MeetupID != 0
		mg.NotifyMode = ownNotifyMode(rules, &g, mode)
		mg.Notify = mg.NotifyMode != "off"
		at := joined
		if g.LastAt != nil {
			at = *g.LastAt
		}
		mg.LastKind, mg.LastText, mg.LastAt = g.LastKind, a.lastWords(ctx, "chat_groups", g.ID, g.LastText, g.lastSealed), &at
		gs = append(gs, &g)
		out = append(out, mg)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	faces, err := ownGroupFaces(ctx, a.DB, gs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].GroupFace = faces[i]
	}
	return out, nil
}

// ownNotifyMode is how a member is told of a group's messages (ZQ15): what
// they chose, or by the group's size: all of a small one, their own
// mentions of a large one.
func ownNotifyMode(r OwnRules, g *chatGroup, mode string) string {
	if mode != "" {
		return mode
	}
	if g.Members < r.NotifyAllMax {
		return "all"
	}
	return "mention"
}

// OwnGroupInfo is the rest of an own group's page: what the member is in it
// and what its owner set.
type OwnGroupInfo struct {
	Role            string    `json:"role"` // owner, admin, member
	Owner           GroupWho  `json:"owner"`
	CreatedAt       time.Time `json:"created_at"`
	MaxMembers      int       `json:"max_members"`
	JoinApproval    bool      `json:"join_approval"`
	MembersHidden   bool      `json:"members_hidden"`
	NewSeeDays      int       `json:"new_see_days"`
	InviteByMembers bool      `json:"invite_by_members"`
	LinkDays        int       `json:"link_days"`
	LinkMax         int       `json:"link_max"`
	// SlowSecs is the group's pause between a plain member's messages (the
	// member's own, none for its owner and admins, is the page's me.slow_secs)
	SlowSecs int `json:"slow_secs"`
	// CanInvite: the member has a link of their own; CanHide: the group is
	// large enough to hide its members
	CanInvite bool `json:"can_invite"`
	CanHide   bool `json:"can_hide"`
	// NotifyMode is the member's choice ("" none), NotifyDefault what none means in a group this size
	NotifyMode    string `json:"notify_mode"`
	NotifyDefault string `json:"notify_default"`
	Nick          string `json:"nick"`
	// Voice: the page may record voice messages (owngroups_voice.go)
	Voice bool `json:"voice,omitempty"`
	// for the owner and the admins: Requests waiting; AtAllLeft @everyone left today
	Requests  int `json:"requests"`
	AtAllLeft int `json:"at_all_left"`
	Admins    int `json:"admins"`
	MaxAdmins int `json:"max_admins"`
	// MutedAll: nobody but the owner and the admins speaks until then
	MutedAll *time.Time `json:"muted_all,omitempty"`
	// Transfer: the owner offered the group, as the owner and the one offered see it
	Transfer *OwnTransfer `json:"transfer,omitempty"`
	// NoJoin: the group takes nobody in for now (ZQ24): reports, platform.
	// LinkStopped: the brake stopped the member's own link (ZQ17)
	NoJoin      string `json:"no_join,omitempty"`
	LinkStopped bool   `json:"link_stopped,omitempty"`
	// Meetup: the group is a meetup's, for now (HZ40–HZ42)
	Meetup *OwnMeetupInfo `json:"meetup,omitempty"`
}

// OwnTransfer is the owner's offer of the group to a member.
type OwnTransfer struct {
	ToMe bool      `json:"to_me"`
	Name string    `json:"name"` // who is offered it, or to them who offers
	At   time.Time `json:"at"`
}

// ownSpeakState says why a member may not speak in an own group now, ""
// when they may (§7.4).
func ownSpeakState(ctx context.Context, q Querier, g *chatGroup, m *groupMember, w *writerState) (string, *time.Time, error) {
	if !g.active() {
		return "dissolved", nil, nil
	}
	if !m.in() {
		return "left", nil, nil
	}
	mode, err := ownCountryMode(ctx, q, g.Country)
	if err != nil {
		return "", nil, err
	}
	switch {
	case mode == "closed":
		// read until the day the country's groups close (ZQ28)
		until, err := ownCountryCloses(ctx, q, g.Country)
		return "country_closed", until, err
	case g.PlatformStaffOnly:
		return "platform", nil, nil
	case w.off:
		return "community_off", nil, nil
	case w.muted != nil:
		return "community_muted", w.muted, nil
	case m.admin():
		return "", nil, nil
	case g.Speak == "admins":
		return "admins", nil, nil
	case g.allMuted():
		return "all_muted", g.MutedUntil, nil
	case m.MutedUntil != nil:
		return "muted", m.MutedUntil, nil
	}
	return "", nil, nil
}

// ownGroupOf is a member's page of an own group, as GroupOf's of a store's.
func (a *App) ownGroupOf(ctx context.Context, g *chatGroup, customerID, after, before int64, lang string) (*GroupView, error) {
	m, err := loadMember(ctx, a.DB, g.ID, customerID)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errNotMember
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	faces, err := ownGroupFaces(ctx, a.DB, []*chatGroup{g})
	if err != nil {
		return nil, err
	}
	out := &GroupView{Group: faces[0], Messages: []GroupMsg{}, Gone: []int64{}, Hidden: []GroupWho{}, HistoryDays: g.NewSeeDays}
	_, out.Video = a.ChatMediaOn()
	if out.State, err = groupState(ctx, a.DB, g.ID, customerID); err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	out.Me = GroupMe{Member: m.in(), SlowSecs: g.SlowSecs, Nickname: w.nickname, ReadSeq: m.ReadSeq, LeftHow: m.LeftHow}
	out.Me.Notify = ownNotifyMode(rules, g, m.NotifyMode) != "off"
	if !w.ageOK {
		out.Me.Gate = append(out.Me.Gate, "age")
	}
	if !w.rulesOK {
		out.Me.Gate = append(out.Me.Gate, "rules")
	}
	why, until, err := ownSpeakState(ctx, a.DB, g, m, w)
	if err != nil {
		return nil, err
	}
	out.Me.CanSend, out.Me.Why, out.Me.Until = why == "", why, until
	if m.admin() {
		out.Me.SlowSecs = 0 // the slow mode is not theirs
	} else if why == "" && g.SlowSecs > 0 && m.LastSpokeAt != nil {
		if left := time.Duration(g.SlowSecs)*time.Second - time.Since(*m.LastSpokeAt); left > 0 {
			out.Me.WaitSecs = int(left.Seconds() + 0.999)
		}
	}
	// one who left reads nothing; those of a group closed over them read it for a while
	closedOver := !m.in() && m.LeftHow == "dissolved" && g.DissolvedAt != nil && time.Since(*g.DissolvedAt) < ownReadAfter
	if !m.in() && !closedOver {
		return out, nil
	}
	joined := m.JoinedAt
	out.Me.JoinedAt = &joined
	if strings.TrimSpace(g.Notice) != "" {
		out.Notice = &GroupNote{Text: g.Notice, Cards: []CardView{}, At: g.NoticeAt}
	}
	if out.Own, err = a.ownInfo(ctx, rules, g, m, customerID); err != nil {
		return nil, err
	}
	sees := ownSees(g.NewSeeDays)
	var ms []*GroupMsg
	switch {
	case after > 0:
		ms, err = a.queryGroupMsgs(ctx, a.DB, sees+` AND m.seq > $3 ORDER BY m.seq LIMIT `+fmt.Sprint(groupNewMax), g.ID, customerID, after)
		if err != nil {
			return nil, err
		}
		if out.Gone, err = goneSince(ctx, a.DB, g.ID, after, customerID); err != nil {
			return nil, err
		}
		if out.Folded, err = foldedSince(ctx, a.DB, g.ID, after, customerID); err != nil {
			return nil, err
		}
	default:
		cond := sees
		args := []any{g.ID, customerID}
		if before > 0 {
			cond += ` AND m.seq < $3`
			args = append(args, before)
		}
		ms, err = a.queryGroupMsgs(ctx, a.DB, cond+` ORDER BY m.seq DESC LIMIT `+fmt.Sprint(groupPageSize+1), args...)
		if err != nil {
			return nil, err
		}
		if len(ms) > groupPageSize {
			out.More, ms = true, ms[:groupPageSize]
		}
		slices.Reverse(ms)
		if before == 0 && m.in() {
			if _, err := a.DB.Exec(ctx, `UPDATE chat_group_members SET notice_seen_at=now() WHERE group_id=$1 AND customer_id=$2`,
				g.ID, customerID); err != nil {
				return nil, err
			}
		}
		rows, err := a.DB.Query(ctx, `SELECT hidden_id FROM chat_group_hides WHERE group_id=$1 AND customer_id=$2`, g.ID, customerID)
		if err != nil {
			return nil, err
		}
		hid, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, err
		}
		hf, err := customerFaces(ctx, a.DB, hid)
		if err != nil {
			return nil, err
		}
		for _, id := range hid {
			f := hf[id]
			out.Hidden = append(out.Hidden, GroupWho{Kind: "customer", Handle: f.Handle, Name: f.Name, Avatar: f.Avatar})
		}
	}
	if err := a.dressGroupMsgs(ctx, g, groupReader{CustomerID: customerID, Lang: lang}, ms); err != nil {
		return nil, err
	}
	for _, x := range ms {
		out.Messages = append(out.Messages, *x)
	}
	return out, nil
}

// ownInfo fills in an own group's page for one of its members.
func (a *App) ownInfo(ctx context.Context, rules OwnRules, g *chatGroup, m *groupMember, customerID int64) (*OwnGroupInfo, error) {
	most, err := ownMaxMembers(ctx, a.DB, rules, g)
	if err != nil {
		return nil, err
	}
	o := &OwnGroupInfo{Role: m.Role, CreatedAt: g.CreatedAt, MaxMembers: most, JoinApproval: g.JoinApproval, MembersHidden: g.MembersHidden,
		NewSeeDays: g.NewSeeDays, InviteByMembers: g.InviteByMembers, LinkDays: g.LinkDays, LinkMax: g.LinkMax, SlowSecs: g.SlowSecs,
		CanInvite: m.in() && g.active() && !g.meetupLive() && (m.admin() || g.InviteByMembers), CanHide: g.Members >= rules.HideFrom || g.MembersHidden,
		NotifyMode: m.NotifyMode, NotifyDefault: ownNotifyMode(rules, g, ""), Nick: m.Nick, MaxAdmins: rules.Admins,
		Voice: a.OwnVoiceOn()}
	if g.allMuted() {
		o.MutedAll = g.MutedUntil
	}
	// what stops inviting: the group takes nobody in, or the brake stopped this member's link
	if g.active() && g.JoinsPausedAt != nil {
		o.NoJoin = g.JoinsPausedHow
	}
	if o.CanInvite {
		if o.LinkStopped, err = ownLinkStopped(ctx, a.DB, g.ID, customerID); err != nil {
			return nil, err
		}
	}
	people := []int64{g.OwnerID}
	if g.TransferTo != 0 {
		people = append(people, g.TransferTo)
	}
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
	if f, ok := faces[g.OwnerID]; ok {
		o.Owner = GroupWho{Kind: "customer", Handle: f.Handle, Name: nameOf(g.OwnerID), Avatar: f.Avatar, Role: "owner"}
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND role='admin'`, g.ID).
		Scan(&o.Admins); err != nil {
		return nil, err
	}
	if m.admin() {
		var atAll int
		if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM group_join_requests WHERE group_id=$1 AND status='pending'
					AND created_at > now() - make_interval(hours => $2)),
				(SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND at_all AND created_at > now() - interval '1 day')`,
			g.ID, rules.RequestHours).Scan(&o.Requests, &atAll); err != nil {
			return nil, err
		}
		o.AtAllLeft = max(rules.AtAllDay-atAll, 0)
	}
	if g.meetupLive() {
		if o.Meetup, err = a.ownMeetupInfo(ctx, g, customerID); err != nil {
			return nil, err
		}
	}
	if g.TransferTo != 0 && g.TransferAt != nil {
		switch customerID {
		case g.OwnerID:
			o.Transfer = &OwnTransfer{Name: nameOf(g.TransferTo), At: *g.TransferAt}
		case g.TransferTo:
			o.Transfer = &OwnTransfer{ToMe: true, Name: nameOf(g.OwnerID), At: *g.TransferAt}
		}
	}
	return o, nil
}

// ownName is a member's role and the name they go by in the group.
type ownName struct{ Role, Nick string }

// ownNames reads the roles and the group names of some people of a group;
// a plain member's role is "", and so is that of one who left.
func ownNames(ctx context.Context, q Querier, groupID int64, ids []int64) (map[int64]ownName, error) {
	out := map[int64]ownName{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT customer_id, CASE WHEN left_at IS NULL AND role <> 'member' THEN role ELSE '' END, nick
		FROM chat_group_members WHERE group_id=$1 AND customer_id = ANY($2)`, groupID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n ownName
		if err := rows.Scan(&id, &n.Role, &n.Nick); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// SetOwnNick sets the name a member goes by in one group ("" their own again).
func (a *App) SetOwnNick(ctx context.Context, customerID, groupID int64, nick string) error {
	nick = strings.TrimSpace(noInvisible(nick))
	if err := a.ownTextOK(ctx, nick, ownNickMax, true); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, _, err := ownActor(ctx, tx, groupID, customerID, false, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET nick=$3 WHERE group_id=$1 AND customer_id=$2`, groupID, customerID, nick); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
}

// SetOwnNotify sets how a member is told of a group's messages (ZQ15): all,
// mention, off, or "" for what its size says.
func (a *App) SetOwnNotify(ctx context.Context, customerID, groupID int64, mode string) error {
	if !slices.Contains([]string{"", "all", "mention", "off"}, mode) {
		return ErrValidation("all, mention or off")
	}
	tag, err := a.DB.Exec(ctx, `UPDATE chat_group_members m SET notify_mode=$3 FROM chat_groups g
		WHERE g.id = m.group_id AND g.kind = 'own' AND m.group_id=$1 AND m.customer_id=$2 AND m.left_at IS NULL`, groupID, customerID, mode)
	if err == nil && tag.RowsAffected() == 0 {
		return errNotMember
	}
	return err
}
