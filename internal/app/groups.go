package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Customer groups (docs/CUSTOMER_GROUP_DESIGN.md): a brand's groups of
// customers, "粉丝群" on the customer's pages and "客户群" in the back office.
// Customers join by themselves; the store's staff talk to them there.
//
// The messages are this system's own (tables, a send endpoint and the SSE
// hints) (§17.1): the list of members never leaves the
// server, and every rule of who may say what is checked here, once.
//
// This file: the platform's numbers, groups, their codes, joining and
// leaving. Messages are in groups_msg.go, the store's desk in
// groups_desk.go, the platform's pages in groups_admin.go.

// GroupRules are the platform's numbers (§6, §11): all can be changed in the
// back office; these are the defaults.
type GroupRules struct {
	// MaxGroups a brand may have, MaxMembers a group (a store may be given others)
	MaxGroups  int `json:"max_groups"`
	MaxMembers int `json:"max_members"`
	// PerCustomer: groups one customer is in at a time; JoinsPerDay new ones a day
	PerCustomer int `json:"per_customer"`
	JoinsPerDay int `json:"joins_per_day"`
	// JoinBurst: joins a minute into one group before the next must wait (§11.3)
	JoinBurst int `json:"join_burst"`
	// HistoryDays: what a new member sees from before they joined (Q14)
	HistoryDays int `json:"history_days"`
	// SlowDefault: the slow mode of a new group
	SlowDefault int `json:"slow_default"`
	// a customer's messages a day in one group; new and limited customers' (§11.2)
	CustomerDay int `json:"customer_day"`
	LimitedDay  int `json:"limited_day"`
	ImagesHour  int `json:"images_hour"`
	// RepeatMax: the same words this many times in a day, and the next is stopped
	RepeatMax int `json:"repeat_max"`
	// StaffMinute: a store's messages a minute in one group
	StaffMinute int `json:"staff_minute"`
	// NotifyGapMinutes: a member who wants every message is told at most this often (§8.6)
	NotifyGapMinutes int `json:"notify_gap_minutes"`
	// OffersDay: the store's offers a group gets a day; none from QuietFrom
	// to QuietTo o'clock of the store's day (§11.1)
	OffersDay int `json:"offers_day"`
	QuietFrom int `json:"quiet_from"`
	QuietTo   int `json:"quiet_to"`
	// MaxPolls: polls running in a group at once (§10.4)
	MaxPolls int `json:"max_polls"`
	// the brake (§11.5): more than BrakePct percent of a group, and at least
	// BrakeMin people, left or reported it in BrakeDays days, and its offers
	// stop for BrakeDays days
	BrakePct  int `json:"brake_pct"`
	BrakeMin  int `json:"brake_min"`
	BrakeDays int `json:"brake_days"`
}

func defaultGroupRules() GroupRules {
	return GroupRules{MaxGroups: 5, MaxMembers: 500, PerCustomer: 50, JoinsPerDay: 10, JoinBurst: 60, HistoryDays: 3,
		SlowDefault: 30, CustomerDay: 50, LimitedDay: 10, ImagesHour: 10, RepeatMax: 2, StaffMinute: 20, NotifyGapMinutes: 30,
		OffersDay: 3, QuietFrom: 21, QuietTo: 9, MaxPolls: 3, BrakePct: 10, BrakeMin: 10, BrakeDays: 7}
}

// groupSlowSteps are the slow modes a store can pick (§6.2).
var groupSlowSteps = []int{0, 10, 30, 60, 300}

func (r GroupRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(r.MaxGroups, 1, 50), !in(r.MaxMembers, 10, 2000), !in(r.PerCustomer, 1, 500), !in(r.JoinsPerDay, 1, 100),
		!in(r.JoinBurst, 5, 10000), !in(r.HistoryDays, 0, 30), !slices.Contains(groupSlowSteps, r.SlowDefault),
		!in(r.CustomerDay, 1, 1000), !in(r.LimitedDay, 1, 1000), !in(r.ImagesHour, 0, 100), !in(r.RepeatMax, 1, 20),
		!in(r.StaffMinute, 1, 200), !in(r.NotifyGapMinutes, 1, 1440), !in(r.OffersDay, 0, 20), !in(r.QuietFrom, 0, 23),
		!in(r.QuietTo, 0, 23), !in(r.MaxPolls, 1, 10), !in(r.BrakePct, 1, 100), !in(r.BrakeMin, 1, 1000), !in(r.BrakeDays, 1, 30):
		return ErrValidation("a number of the group rules is out of range")
	}
	return nil
}

var groupCache = struct {
	sync.Mutex
	at    time.Time
	rules GroupRules
}{}

func forgetGroupRules() {
	groupCache.Lock()
	groupCache.at = time.Time{}
	groupCache.Unlock()
}

// groupRules are the rules in force, read again every half minute.
func (a *App) groupRules(ctx context.Context) (GroupRules, error) {
	groupCache.Lock()
	if !groupCache.at.IsZero() && time.Since(groupCache.at) < communityCacheFor {
		r := groupCache.rules
		groupCache.Unlock()
		return r, nil
	}
	groupCache.Unlock()
	r, err := readGroupRules(ctx, a.DB)
	if err != nil {
		return r, err
	}
	groupCache.Lock()
	groupCache.rules, groupCache.at = r, time.Now()
	groupCache.Unlock()
	return r, nil
}

func readGroupRules(ctx context.Context, q Querier) (GroupRules, error) {
	r := defaultGroupRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules FROM group_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(raw, &r) // saved numbers over the defaults
	return r, nil
}

// groupLimits are a store's numbers: its own where the platform gave it some.
type groupLimits struct {
	MaxGroups  int `json:"max_groups"`
	MaxMembers int `json:"max_members"`
	OffersDay  int `json:"offers_day"`
}

func storeGroupLimits(ctx context.Context, q Querier, r GroupRules, branchID int64) (groupLimits, error) {
	l := groupLimits{MaxGroups: r.MaxGroups, MaxMembers: r.MaxMembers, OffersDay: r.OffersDay}
	var g, m, o *int
	err := q.QueryRow(ctx, `SELECT max_groups, max_members, offers_day FROM group_store_limits WHERE branch_id=$1`, branchID).Scan(&g, &m, &o)
	if err != nil && !isNoRows(err) {
		return l, err
	}
	if g != nil {
		l.MaxGroups = *g
	}
	if m != nil {
		l.MaxMembers = *m
	}
	if o != nil {
		l.OffersDay = *o
	}
	return l, nil
}

// GroupCountry is what the platform allows in a country (§12.6).
type GroupCountry struct {
	CountryCode string `json:"country_code"`
	Mode        string `json:"mode"` // open, staff, closed
	LocalOnly   bool   `json:"local_only"`
}

func groupCountryOf(ctx context.Context, q Querier, cc string) (GroupCountry, error) {
	c := GroupCountry{CountryCode: cc, Mode: "open"}
	err := q.QueryRow(ctx, `SELECT mode, local_only FROM group_countries WHERE country_code=$1`, cc).Scan(&c.Mode, &c.LocalOnly)
	if isNoRows(err) {
		return c, nil
	}
	return c, err
}

// ---- groups ----

// chatGroup is a group as the code works with it.
type chatGroup struct {
	ID, BranchID, BrandID int64
	Name, Intro           string
	Notice                string
	NoticeCards           []CardRef
	NoticeAt              *time.Time
	Welcome               string
	WelcomeCards          []CardRef
	Speak                 string
	SlowSecs              int
	MutedUntil            *time.Time
	IsDefault             bool
	Status                string
	DissolvedAt           *time.Time
	DissolvedNote         string
	PlatformStaffOnly     bool
	OffersPausedUntil     *time.Time
	PausedNote            string
	StaffOnlyNote         string
	Members               int
	LastSeq               int64
	LastAt                *time.Time
	LastKind              string
	LastText              string
	lastSealed            []byte // LastText of a text, sealed (chat_seal.go)
	StoreReadSeq          int64
	CreatedAt             time.Time
	// of the store
	Country  string
	Timezone string
	// Kind is fan (a store's) or own (one customers made, owngroups.go); the
	// rest is an own group's
	Kind            string
	OwnerID         int64
	Avatar          string
	JoinApproval    bool
	MembersHidden   bool
	NewSeeDays      int
	InviteByMembers bool
	LinkDays        int
	LinkMax         int
	TransferTo      int64
	TransferAt      *time.Time
	// JoinsPausedAt: nobody comes in for now (ZQ24); how: reports, platform
	JoinsPausedAt  *time.Time
	JoinsPausedHow string
	// MeetupID: the meetup it was made for; MeetupState live while it is that
	// meetup's, keep once its host asked to keep it, kept when it is a plain
	// own group since (meetup_group.go)
	MeetupID    int64
	MeetupState string
}

func (g *chatGroup) own() bool { return g.Kind == "own" }

// meetupLive: the group is a meetup's group still, whose members come and
// go with its sign-ups (HZ40)
func (g *chatGroup) meetupLive() bool { return g.MeetupState == "live" || g.MeetupState == "keep" }

const groupCols = `g.id, g.branch_id, g.brand_id, g.name, g.intro, g.notice, g.notice_cards, g.notice_at, g.welcome, g.welcome_cards,
	g.speak, g.slow_secs, g.muted_until, g.is_default, g.status, g.dissolved_at, g.dissolved_note, g.platform_staff_only,
	g.offers_paused_until, g.paused_note, g.staff_only_note, g.members, g.last_seq, g.last_at, g.last_kind, g.last_text, g.last_sealed, g.store_read_seq, g.created_at,
	b.country_code, b.timezone, coalesce(g.meetup_id, 0), g.meetup_state`

const groupFrom = ` FROM chat_groups g JOIN branches b ON b.id = g.branch_id `

func scanGroup(row pgx.Row) (*chatGroup, error) {
	var g chatGroup
	var nc, wc []byte
	err := row.Scan(&g.ID, &g.BranchID, &g.BrandID, &g.Name, &g.Intro, &g.Notice, &nc, &g.NoticeAt, &g.Welcome, &wc,
		&g.Speak, &g.SlowSecs, &g.MutedUntil, &g.IsDefault, &g.Status, &g.DissolvedAt, &g.DissolvedNote, &g.PlatformStaffOnly,
		&g.OffersPausedUntil, &g.PausedNote, &g.StaffOnlyNote, &g.Members, &g.LastSeq, &g.LastAt, &g.LastKind, &g.LastText, &g.lastSealed, &g.StoreReadSeq, &g.CreatedAt,
		&g.Country, &g.Timezone, &g.MeetupID, &g.MeetupState)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	g.Kind = "fan"
	_ = json.Unmarshal(nc, &g.NoticeCards)
	_ = json.Unmarshal(wc, &g.WelcomeCards)
	if g.NoticeCards == nil {
		g.NoticeCards = []CardRef{}
	}
	if g.WelcomeCards == nil {
		g.WelcomeCards = []CardRef{}
	}
	return &g, nil
}

// loadGroup is a store's group. A group customers made is none of them: it
// has no store, and every page of the stores and of the platform's fan
// groups finds nothing under its id (anyGroup reads both).
func loadGroup(ctx context.Context, q Querier, id int64, lock bool) (*chatGroup, error) {
	sql := `SELECT ` + groupCols + groupFrom + `WHERE g.id=$1 AND b.deleted_at IS NULL`
	if lock {
		sql += ` FOR UPDATE OF g`
	}
	return scanGroup(q.QueryRow(ctx, sql, id))
}

// storeGroup is one of a store's groups, or not found.
func storeGroup(ctx context.Context, q Querier, branchID, id int64, lock bool) (*chatGroup, error) {
	g, err := loadGroup(ctx, q, id, lock)
	if err != nil {
		return nil, err
	}
	if g.BranchID != branchID {
		return nil, ErrNotFound
	}
	return g, nil
}

func (g *chatGroup) active() bool { return g.Status == "active" }

// offersPaused says the group may not get offers now (§11.5): batch 2 reads it.
func (g *chatGroup) offersPaused() bool {
	return g.OffersPausedUntil != nil && g.OffersPausedUntil.After(time.Now())
}

func (g *chatGroup) allMuted() bool { return g.MutedUntil != nil && g.MutedUntil.After(time.Now()) }

var (
	errGroupGone   = Err(http.StatusGone, "GROUP_GONE", "this group was closed")
	errGroupsOff   = Err(http.StatusForbidden, "GROUPS_CLOSED", "groups are not available here")
	errGroupFull   = Err(http.StatusConflict, "GROUP_FULL", "the group is full")
	errGroupBanned = Err(http.StatusForbidden, "GROUP_BANNED", "you cannot join this store's groups")
	errNotMember   = Err(http.StatusForbidden, "NOT_MEMBER", "join the group first")
)

// ---- codes ----

const groupCodeLetters = "abcdefghjkmnpqrstuvwxyz23456789"

func newGroupCode() string {
	b := make([]byte, 8)
	for i := range b {
		b[i] = groupCodeLetters[rand.IntN(len(groupCodeLetters))]
	}
	return string(b)
}

// putGroupCode gives a brand (groupID 0) or a group a new code, taking the
// old one away.
func putGroupCode(ctx context.Context, tx pgx.Tx, brandID, groupID int64) (string, error) {
	if groupID == 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM group_codes WHERE brand_id=$1 AND group_id IS NULL`, brandID); err != nil {
			return "", err
		}
	} else if _, err := tx.Exec(ctx, `DELETE FROM group_codes WHERE group_id=$1`, groupID); err != nil {
		return "", err
	}
	for range 5 {
		code := newGroupCode()
		tag, err := tx.Exec(ctx, `INSERT INTO group_codes (code, brand_id, group_id) VALUES ($1,$2,nullif($3,0)) ON CONFLICT (code) DO NOTHING`,
			code, brandID, groupID)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() == 1 {
			return code, nil
		}
	}
	return "", fmt.Errorf("groups: no free code")
}

// brandCode is the brand's code, made the first time it is asked for.
func brandCode(ctx context.Context, tx pgx.Tx, brandID int64) (string, error) {
	var code string
	err := tx.QueryRow(ctx, `SELECT code FROM group_codes WHERE brand_id=$1 AND group_id IS NULL`, brandID).Scan(&code)
	if isNoRows(err) {
		return putGroupCode(ctx, tx, brandID, 0)
	}
	return code, err
}

// codeOf resolves /g/<code>: the brand, and the group when it is a group's code.
func codeOf(ctx context.Context, q Querier, code string) (brandID, groupID int64, err error) {
	code = strings.ToLower(strings.TrimSpace(code))
	var gid *int64
	err = q.QueryRow(ctx, `SELECT c.brand_id, c.group_id FROM group_codes c JOIN brands br ON br.id = c.brand_id
		JOIN branches b ON b.id = br.branch_id WHERE c.code=$1 AND b.deleted_at IS NULL`, code).Scan(&brandID, &gid)
	if isNoRows(err) {
		return 0, 0, ErrNotFound
	}
	if gid != nil {
		groupID = *gid
	}
	return brandID, groupID, err
}

// ---- what customers see of a group ----

// GroupFace is a group as a customer sees it before and after joining.
type GroupFace struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Intro   string   `json:"intro"`
	Members int      `json:"members"`
	Speak   string   `json:"speak"`
	Brand   PostFace `json:"brand"`
	BrandID int64    `json:"brand_id"`
	Status  string   `json:"status"`
	// Kind is "own" for a group customers made (owngroups.go): no brand, its
	// picture is Avatar or, without one, its first members' Faces
	Kind   string     `json:"kind,omitempty"`
	Avatar string     `json:"avatar,omitempty"`
	Faces  []PostFace `json:"faces,omitempty"`
}

func (a *App) groupFaces(ctx context.Context, q Querier, gs []*chatGroup) ([]GroupFace, error) {
	ids := []int64{}
	for _, g := range gs {
		ids = append(ids, g.BrandID)
	}
	faces, err := brandFaces(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]GroupFace, len(gs))
	for i, g := range gs {
		out[i] = GroupFace{ID: g.ID, Name: g.Name, Intro: g.Intro, Members: g.Members, Speak: g.Speak, Brand: faces[g.BrandID],
			BrandID: g.BrandID, Status: g.Status}
	}
	return out, nil
}

// brandGroups are a brand's open groups, the default first and then the oldest.
func brandGroups(ctx context.Context, q Querier, brandID int64, lock bool) ([]*chatGroup, error) {
	// a store meetup's group is the meetup's, none of the brand's groups (MEETUP_GROUP_DESIGN HZ89)
	sql := `SELECT ` + groupCols + groupFrom + `WHERE g.brand_id=$1 AND g.status='active' AND g.meetup_id IS NULL AND b.deleted_at IS NULL
		ORDER BY g.is_default DESC, g.id`
	if lock {
		// in the order of their ids first, as lockGroups takes them: a join
		// and a send to several groups at once do not wait on each other
		// (review 5b80f72 B21-6)
		if _, err := q.Exec(ctx, `SELECT 1 FROM chat_groups WHERE brand_id=$1 AND status='active' AND meetup_id IS NULL ORDER BY id FOR UPDATE`, brandID); err != nil {
			return nil, err
		}
		sql += ` FOR UPDATE OF g`
	}
	rows, err := q.Query(ctx, sql, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*chatGroup
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GroupJoinInfo is the page /g/<code> (§7.2).
type GroupJoinInfo struct {
	Code string `json:"code"`
	// Group is the group the code leads to now; Full: every group is full and
	// no new one can be made
	Group *GroupFace `json:"group,omitempty"`
	Full  bool       `json:"full"`
	// the customer looking, when signed in
	SignedIn bool `json:"signed_in"`
	// Mine is the group of this brand the customer is in already
	Mine   *GroupFace `json:"mine,omitempty"`
	Banned bool       `json:"banned"`
	// Closed: there are no groups in this country (§12.6)
	Closed bool   `json:"closed"`
	Store  string `json:"store"`
	Slug   string `json:"slug"`
	// Gift: the joining gift this customer would get (§10.1)
	Gift *GiftOffer `json:"gift,omitempty"`
	// Preview: what the group's home shows one not in it (PROFILE_MOMENTS_DESIGN §7.8)
	Preview *GroupJoinPreview `json:"preview,omitempty"`
}

// GroupJoinInfoOf answers the page of a code; customerID 0 is someone not signed in.
func (a *App) GroupJoinInfoOf(ctx context.Context, code string, customerID int64) (*GroupJoinInfo, error) {
	brandID, groupID, err := codeOf(ctx, a.DB, code)
	if err != nil {
		return nil, err
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &GroupJoinInfo{Code: strings.ToLower(strings.TrimSpace(code)), SignedIn: customerID != 0}
	var branchID int64
	var cc string
	if err := a.DB.QueryRow(ctx, `SELECT b.id, b.country_code, b.name, CASE WHEN br.is_main THEN b.slug ELSE br.slug END
		FROM brands br JOIN branches b ON b.id = br.branch_id WHERE br.id=$1`, brandID).Scan(&branchID, &cc, &out.Store, &out.Slug); err != nil {
		return nil, err
	}
	country, err := groupCountryOf(ctx, a.DB, cc)
	if err != nil {
		return nil, err
	}
	out.Closed = country.Mode == "closed"
	limits, err := storeGroupLimits(ctx, a.DB, rules, branchID)
	if err != nil {
		return nil, err
	}
	var target *chatGroup
	if groupID != 0 {
		g, err := loadGroup(ctx, a.DB, groupID, false)
		if err != nil {
			return nil, err
		}
		if !g.active() {
			return nil, errGroupGone
		}
		target, out.Full = g, g.Members >= limits.MaxMembers
	} else {
		gs, err := brandGroups(ctx, a.DB, brandID, false)
		if err != nil {
			return nil, err
		}
		if len(gs) == 0 {
			return nil, ErrNotFound
		}
		target = gs[0]
		for _, g := range gs {
			if g.Members < limits.MaxMembers {
				target = g
				break
			}
		}
		out.Full = target.Members >= limits.MaxMembers && len(gs) >= limits.MaxGroups
	}
	faces, err := a.groupFaces(ctx, a.DB, []*chatGroup{target})
	if err != nil {
		return nil, err
	}
	out.Group = &faces[0]
	if out.Gift, err = giftOffer(ctx, a.DB, brandID, customerID); err != nil {
		return nil, err
	}
	if out.Preview, err = a.groupJoinPreview(ctx, target, ""); err != nil {
		return nil, err
	}
	if customerID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_bans WHERE brand_id=$1 AND customer_id=$2)`,
			brandID, customerID).Scan(&out.Banned); err != nil {
			return nil, err
		}
		var mine int64
		err := a.DB.QueryRow(ctx, `SELECT group_id FROM chat_group_members WHERE brand_id=$1 AND customer_id=$2 AND left_at IS NULL`,
			brandID, customerID).Scan(&mine)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if mine != 0 {
			g, err := loadGroup(ctx, a.DB, mine, false)
			if err != nil {
				return nil, err
			}
			f, err := a.groupFaces(ctx, a.DB, []*chatGroup{g})
			if err != nil {
				return nil, err
			}
			out.Mine = &f[0]
		}
	}
	return out, nil
}

// GroupJoinIn is a customer joining by a code.
type GroupJoinIn struct {
	Code string `json:"code"`
	// Source is where the customer came from: store, order, qr, invite,
	// post, or share (a QR or link a member of the group passed on)
	Source string `json:"source"`
	// Move leaves the brand's other group for this one (§7.4)
	Move bool `json:"move"`
	// Device is the browser's own random mark and IP where the request came
	// from (set by the server): kept with a joining gift only (§12.5)
	Device string `json:"device"`
	IP     string `json:"-"`
}

var groupSources = []string{"store", "order", "qr", "invite", "post", "share"}

// GroupJoined is where the customer is now.
type GroupJoined struct {
	GroupID int64 `json:"group_id"`
	// Already: they were in it before
	Already bool `json:"already"`
	// Gift: the joining gift they got now (§10.1)
	Gift *GiftGot `json:"gift,omitempty"`
}

func errInOtherGroup(g *chatGroup) *Error {
	e := Err(http.StatusConflict, "IN_OTHER_GROUP", "you are in another group of this store")
	e.Details = map[string]any{"group_id": g.ID, "name": g.Name}
	return e
}

// JoinGroup puts a customer into the group of a code (§7.2–7.4). A brand's
// code fills its default group, then the next one with room, then makes a
// new one while the brand may have more.
func (a *App) JoinGroup(ctx context.Context, customerID int64, in GroupJoinIn) (*GroupJoined, error) {
	if !slices.Contains(groupSources, in.Source) {
		in.Source = "qr"
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &GroupJoined{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one customer's joins one at a time: limits counted twice would let two through
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
			return err
		}
		brandID, groupID, err := codeOf(ctx, tx, in.Code)
		if err != nil {
			return err
		}
		var branchID int64
		var cc, brandStatus, brandName string
		var phone string
		if err := tx.QueryRow(ctx, `SELECT b.id, b.country_code, br.status, CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END,
				(SELECT phone FROM customers WHERE id=$2)
			FROM brands br JOIN branches b ON b.id = br.branch_id WHERE br.id=$1`, brandID, customerID).
			Scan(&branchID, &cc, &brandStatus, &brandName, &phone); err != nil {
			return err
		}
		country, err := groupCountryOf(ctx, tx, cc)
		if err != nil {
			return err
		}
		if country.Mode == "closed" || brandStatus != "active" {
			return errGroupsOff
		}
		if groupID != 0 {
			var st string
			if err := tx.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, groupID).Scan(&st); err != nil {
				return err
			}
			if st != "active" {
				return errGroupGone
			}
		}
		var banned bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_bans WHERE brand_id=$1 AND customer_id=$2)`,
			brandID, customerID).Scan(&banned); err != nil {
			return err
		}
		if banned {
			return errGroupBanned
		}
		// in a group of this brand already
		var mine int64
		err = tx.QueryRow(ctx, `SELECT group_id FROM chat_group_members WHERE brand_id=$1 AND customer_id=$2 AND left_at IS NULL`,
			brandID, customerID).Scan(&mine)
		if err != nil && !isNoRows(err) {
			return err
		}
		if mine != 0 && (groupID == 0 || groupID == mine) {
			out.GroupID, out.Already = mine, true
			return nil
		}
		limits, err := storeGroupLimits(ctx, tx, rules, branchID)
		if err != nil {
			return err
		}
		var joinsToday, groupsNow int
		if err := tx.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM chat_group_log l JOIN chat_groups g ON g.id = l.group_id AND g.kind = 'fan' AND g.meetup_id IS NULL
					WHERE l.customer_id=$1 AND l.action='join' AND l.at > now() - interval '1 day'),
				(SELECT count(*) FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id AND g.kind = 'fan' AND g.meetup_id IS NULL
					WHERE m.customer_id=$1 AND m.left_at IS NULL)`, customerID).
			Scan(&joinsToday, &groupsNow); err != nil {
			return err
		}
		if joinsToday >= rules.JoinsPerDay {
			return errDailyLimit("joins", rules.JoinsPerDay)
		}
		if groupsNow >= rules.PerCustomer && mine == 0 {
			e := Err(http.StatusConflict, "GROUP_TOO_MANY", "you are in too many groups; leave one first")
			e.Details = map[string]any{"limit": rules.PerCustomer}
			return e
		}
		// the group: the code's own, or the first of the brand's with room
		var target *chatGroup
		if groupID != 0 {
			g, err := loadGroup(ctx, tx, groupID, true)
			if err != nil {
				return err
			}
			if !g.active() {
				return errGroupGone
			}
			if g.Members >= limits.MaxMembers {
				return errGroupFull
			}
			target = g
		} else {
			gs, err := brandGroups(ctx, tx, brandID, true)
			if err != nil {
				return err
			}
			for _, g := range gs {
				if g.Members < limits.MaxMembers {
					target = g
					break
				}
			}
			if target == nil {
				if len(gs) == 0 || len(gs) >= limits.MaxGroups {
					return errGroupFull
				}
				g, err := a.extraGroup(ctx, tx, gs[0], len(gs)+1, brandName)
				if err != nil {
					return err
				}
				target = g
			}
		}
		var lastMinute int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_log WHERE group_id=$1 AND action='join' AND at > now() - interval '1 minute'`,
			target.ID).Scan(&lastMinute); err != nil {
			return err
		}
		if lastMinute >= rules.JoinBurst {
			return Err(http.StatusTooManyRequests, "JOIN_BUSY", "many people are joining right now; try again in a minute")
		}
		if mine != 0 {
			if !in.Move {
				old, err := loadGroup(ctx, tx, mine, false)
				if err != nil {
					return err
				}
				return errInOtherGroup(old)
			}
			if err := leaveGroup(ctx, tx, mine, customerID, "moved", 0); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, brand_id, source, read_seq)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (group_id, customer_id) DO UPDATE SET left_at=NULL, left_how='', joined_at=now(), source=$4,
				read_seq=greatest(chat_group_members.read_seq, $5), notice_seen_at=now()`,
			target.ID, customerID, brandID, in.Source, target.LastSeq); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET members = members + 1 WHERE id=$1`, target.ID); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: target.ID, CustomerID: customerID, Action: "join", Source: in.Source}); err != nil {
			return err
		}
		if out.Gift, err = giveJoinGift(ctx, tx, brandID, customerID, target.ID, giftFrom{IP: in.IP, Device: in.Device}); err != nil {
			return err
		}
		out.GroupID = target.ID
		return notify(ctx, tx, Event{GroupBranch: target.BranchID})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// extraGroup makes the brand's next group when all are full (§7.4): its
// settings are the first group's.
func (a *App) extraGroup(ctx context.Context, tx pgx.Tx, first *chatGroup, n int, brandName string) (*chatGroup, error) {
	name := cutText(fmt.Sprintf("%s粉丝福利群 %d群", brandName, n), 30)
	nc, _ := json.Marshal(first.NoticeCards)
	wc, _ := json.Marshal(first.WelcomeCards)
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO chat_groups (branch_id, brand_id, name, intro, notice, notice_cards, notice_at, welcome, welcome_cards, speak, slow_secs)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, first.BranchID, first.BrandID, name, first.Intro, first.Notice, nc,
		first.NoticeAt, first.Welcome, wc, first.Speak, first.SlowSecs).Scan(&id)
	if err != nil {
		return nil, err
	}
	if _, err := putGroupCode(ctx, tx, first.BrandID, id); err != nil {
		return nil, err
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "create", Source: "auto"}); err != nil {
		return nil, err
	}
	return loadGroup(ctx, tx, id, true)
}

// leaveGroup takes a customer out of a group: how is self, removed, banned,
// moved or dissolved; by is the member of staff who did it.
func leaveGroup(ctx context.Context, tx pgx.Tx, groupID, customerID int64, how string, by int64) error {
	// one in a store meetup's group before signing up: signing up brings
	// them back (MEETUP_GROUP_DESIGN HZ84, HZ89)
	var pre bool
	err := tx.QueryRow(ctx, `UPDATE chat_group_members x SET left_at=now(), left_how=$3, notify=false, meetup_until=NULL, meetup_warned=false
		FROM chat_group_members was WHERE was.group_id = x.group_id AND was.customer_id = x.customer_id
			AND x.group_id=$1 AND x.customer_id=$2 AND x.left_at IS NULL
		RETURNING was.meetup_until IS NOT NULL`, groupID, customerID, how).Scan(&pre)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var meetupID int64
	if err := tx.QueryRow(ctx, `UPDATE chat_groups SET members = greatest(members - 1, 0) WHERE id=$1
		RETURNING CASE WHEN meetup_state = 'live' THEN coalesce(meetup_id, 0) ELSE 0 END`, groupID).Scan(&meetupID); err != nil {
		return err
	}
	// out of a store meetup's group, by themselves or the store: the
	// meetup's next change does not put them back (HZ40)
	if meetupID != 0 && !pre {
		if _, err := tx.Exec(ctx, `UPDATE meetup_people SET no_group=true WHERE meetup_id=$1 AND customer_id=$2`, meetupID, customerID); err != nil {
			return err
		}
	}
	action := map[string]string{"self": "leave", "moved": "move", "removed": "remove", "banned": "ban", "meetup": "leave", "meetup_pre": "leave"}[how]
	if action == "" {
		return nil // a dissolved group's members are logged once, as the group
	}
	return groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: customerID, Action: action, By: by})
}

// LeaveGroup is a customer leaving (§7.5). Nobody in the group is told.
func (a *App) LeaveGroup(ctx context.Context, customerID, groupID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := anyGroup(ctx, tx, groupID, true)
		if err != nil {
			return err
		}
		if g.own() {
			return a.leaveOwnGroup(ctx, tx, g, customerID)
		}
		if err := leaveGroup(ctx, tx, groupID, customerID, "self", 0); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupBranch: g.BranchID})
	})
}

// groupLogIn is one line of a group's record.
type groupLogIn struct {
	GroupID    int64
	CustomerID int64
	Action     string
	Source     string
	Detail     map[string]any
	By         int64
	Platform   bool
	// ByCustomer: the owner or admin of an own group who did it
	ByCustomer int64
}

func groupLog(ctx context.Context, q Querier, in groupLogIn) error {
	if in.Detail == nil {
		in.Detail = map[string]any{}
	}
	d, _ := json.Marshal(in.Detail)
	_, err := q.Exec(ctx, `INSERT INTO chat_group_log (group_id, customer_id, action, source, detail, by_user, by_platform, by_customer)
		VALUES ($1,nullif($2,0),$3,$4,$5,nullif($6,0),$7,nullif($8,0))`, in.GroupID, in.CustomerID, in.Action, in.Source, d, in.By, in.Platform, in.ByCustomer)
	return err
}

// ---- a customer's groups ----

// MyGroup is a group in the customer's list of conversations (§8.5).
type MyGroup struct {
	GroupFace
	LastKind string     `json:"last_kind"`
	LastText string     `json:"last_text"`
	LastAt   *time.Time `json:"last_at"`
	// Unread is shown grey and counts nowhere else; Alert ("at", "reply",
	// "rush") is shown red and counts in the badge.
	Unread    int    `json:"unread"`
	Alert     string `json:"alert,omitempty"`
	NewNotice bool   `json:"new_notice"`
	Notify    bool   `json:"notify"`
	// Requests: people waiting to be let into an own group, for its owner and admins
	Requests int `json:"requests,omitempty"`
	// NotifyMode, of an own group: what the member hears of it now (all,
	// mention, off), their choice or what the group's size says
	NotifyMode string `json:"notify_mode,omitempty"`
	// Role, of an own group: owner, admin, or nothing for a plain member
	Role string `json:"role,omitempty"`
	// Meetup: the group of an event (docs/MEETUP_GROUP_DESIGN.md)
	Meetup bool `json:"meetup,omitempty"`
}

// MyGroups lists the groups a customer is in, the newest message first; or
// only these.
func (a *App) MyGroups(ctx context.Context, customerID int64, only ...int64) ([]MyGroup, error) {
	return a.myGroupsOf(ctx, customerID, 100, only...)
}

// myGroupsOf is MyGroups with at most so many of the stores' groups.
func (a *App) myGroupsOf(ctx context.Context, customerID int64, most int, only ...int64) ([]MyGroup, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+groupCols+`, m.read_seq, m.alert_seq, m.notify,
			coalesce(g.notice_at > coalesce(m.notice_seen_at, m.joined_at), false),
			(SELECT count(*) FROM chat_group_messages x WHERE x.group_id = g.id AND x.seq > m.read_seq AND x.status = 'published' AND x.kind <> 'sys'
				AND x.customer_id IS DISTINCT FROM m.customer_id
				AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = g.id AND h.customer_id = m.customer_id AND h.hidden_id = x.customer_id)),
			coalesce((SELECT CASE WHEN m.customer_id = ANY(x.mentions) THEN 'at' ELSE 'reply' END FROM chat_group_messages x
				WHERE x.group_id = g.id AND x.seq = m.alert_seq), ''), m.rush_at IS NOT NULL
		`+groupFrom+` JOIN chat_group_members m ON m.group_id = g.id
		WHERE m.customer_id=$1 AND m.left_at IS NULL AND b.deleted_at IS NULL`+onlyThese("g.id", 2)+`
		ORDER BY coalesce(g.last_at, m.joined_at) DESC LIMIT $3`, customerID, only, most)
	if err != nil {
		return nil, err
	}
	var gs []*chatGroup
	var extra []MyGroup
	for rows.Next() {
		var g chatGroup
		var nc, wc []byte
		var mg MyGroup
		var readSeq, alertSeq int64
		var alert string
		var rush bool
		if err := rows.Scan(&g.ID, &g.BranchID, &g.BrandID, &g.Name, &g.Intro, &g.Notice, &nc, &g.NoticeAt, &g.Welcome, &wc,
			&g.Speak, &g.SlowSecs, &g.MutedUntil, &g.IsDefault, &g.Status, &g.DissolvedAt, &g.DissolvedNote, &g.PlatformStaffOnly,
			&g.OffersPausedUntil, &g.PausedNote, &g.StaffOnlyNote, &g.Members, &g.LastSeq, &g.LastAt, &g.LastKind, &g.LastText, &g.lastSealed, &g.StoreReadSeq, &g.CreatedAt,
			&g.Country, &g.Timezone, &g.MeetupID, &g.MeetupState, &readSeq, &alertSeq, &mg.Notify, &mg.NewNotice, &mg.Unread, &alert, &rush); err != nil {
			rows.Close()
			return nil, err
		}
		if alertSeq > readSeq {
			mg.Alert = alert
		}
		if rush && mg.Alert == "" {
			mg.Alert = "rush" // a rush they asked about started (§8.5)
		}
		mg.LastKind, mg.LastText, mg.LastAt = g.LastKind, a.lastWords(ctx, "chat_groups", g.ID, g.LastText, g.lastSealed), g.LastAt
		mg.Meetup = g.MeetupID != 0
		gs = append(gs, &g)
		extra = append(extra, mg)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	faces, err := a.groupFaces(ctx, a.DB, gs)
	if err != nil {
		return nil, err
	}
	out := make([]MyGroup, len(gs))
	for i := range gs {
		out[i] = extra[i]
		out[i].GroupFace = faces[i]
	}
	// and the groups customers made
	own, err := a.myOwnGroups(ctx, customerID, only...)
	if err != nil {
		return nil, err
	}
	if len(own) > 0 {
		out = append(out, own...)
		slices.SortStableFunc(out, func(x, y MyGroup) int {
			switch {
			case x.LastAt == nil && y.LastAt == nil:
				return 0
			case x.LastAt == nil:
				return 1
			case y.LastAt == nil:
				return -1
			}
			return y.LastAt.Compare(*x.LastAt)
		})
	}
	return out, nil
}

// GroupMemberCheck says whether the customer may hear the group's hints:
// they are in it.
func (a *App) GroupMemberCheck(ctx context.Context, customerID, groupID int64) error {
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return err
	}
	if !m.in() {
		return errNotMember
	}
	return nil
}

// SetGroupNotify switches pushes for every message of a group (§8.6).
func (a *App) SetGroupNotify(ctx context.Context, customerID, groupID int64, on bool) error {
	tag, err := a.DB.Exec(ctx, `UPDATE chat_group_members SET notify=$3 WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL`,
		groupID, customerID, on)
	if err == nil && tag.RowsAffected() == 0 {
		return errNotMember
	}
	return err
}

// groupTextOK checks a store's text of a group (its name, intro, notice,
// welcome) like its posts: its phone may be given, nothing else (§11.4).
func (a *App) groupTextOK(ctx context.Context, text string, max int) error {
	if utf8.RuneCountInString(text) > max {
		return ErrValidation(fmt.Sprintf("at most %d characters", max))
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	chk, err := a.checkText(ctx, text, true)
	if err != nil {
		return err
	}
	if chk.Contact != "" {
		return errContact(chk.Contact)
	}
	if chk.Block {
		return errBlocked(chk.BlockRule)
	}
	return nil
}

// GroupEntry is the line on a store's page and the card on an order (§7.1):
// the brand's code, how many are in its groups, and the group the customer
// is in already.
type GroupEntry struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Members int    `json:"members"`
	Mine    int64  `json:"mine,omitempty"`
}

// StoreGroupEntry answers nil when the brand has no open group, or groups
// are closed where the store is. brandID 0 is the brand the slug names.
func (a *App) StoreGroupEntry(ctx context.Context, slug string, brandID, customerID int64) (*GroupEntry, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	var br *Brand
	if brandID == 0 {
		br, err = brandBySlug(ctx, a.DB, b.ID, slug)
	} else {
		br, err = loadBrand(ctx, a.DB, b.ID, brandID)
	}
	if err != nil {
		return nil, err
	}
	country, err := groupCountryOf(ctx, a.DB, b.CountryCode)
	if err != nil || country.Mode == "closed" {
		return nil, err
	}
	gs, err := brandGroups(ctx, a.DB, br.ID, false)
	if err != nil || len(gs) == 0 {
		return nil, err
	}
	out := &GroupEntry{Name: gs[0].Name}
	for _, g := range gs {
		out.Members += g.Members
	}
	err = a.DB.QueryRow(ctx, `SELECT code FROM group_codes WHERE brand_id=$1 AND group_id IS NULL`, br.ID).Scan(&out.Code)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if customerID != 0 {
		err := a.DB.QueryRow(ctx, `SELECT group_id FROM chat_group_members WHERE brand_id=$1 AND customer_id=$2 AND left_at IS NULL`,
			br.ID, customerID).Scan(&out.Mine)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	return out, nil
}

// viewGroupCards shows the invitation cards of groups (§7.1): the group's
// name, intro and members under its brand, its code, and whether the
// customer looking is in it already (Claimed).
func (a *App) viewGroupCards(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	stores := cardBranches{}
	for _, c := range cs {
		g, err := loadGroup(ctx, a.DB, c.ID, false)
		if err == ErrNotFound {
			continue
		}
		if err != nil {
			return err
		}
		if v.Kind == "store" && v.BranchID != g.BranchID {
			continue
		}
		cb, err := stores.get(ctx, a, g.BranchID, g.BrandID)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		cb.dress(c)
		c.Name, c.Text, c.Members, c.Logo = g.Name, g.Intro, g.Members, cb.brand.LogoURL
		if c.Code, err = groupCode(ctx, a.DB, g.ID); err != nil {
			return err
		}
		c.State = "ok"
		country, err := groupCountryOf(ctx, a.DB, g.Country)
		if err != nil {
			return err
		}
		if !g.active() || country.Mode == "closed" {
			c.State, c.Code = "ended", ""
			continue
		}
		if v.Kind == "customer" && v.CustomerID != 0 {
			m, err := loadMember(ctx, a.DB, g.ID, v.CustomerID)
			if err != nil {
				return err
			}
			c.Claimed = m.in()
		}
	}
	return nil
}
