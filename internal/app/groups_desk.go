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

// Customer groups, third part: the store's desk (docs/CUSTOMER_GROUP_DESIGN.md
// §9): making groups and their settings need "管理客户群" (group.manage);
// talking, deleting, muting and removing need "回复顾客消息" (chat.reply).

// GroupDeskItem is a group in the store's list (§9.3).
type GroupDeskItem struct {
	ID        int64      `json:"id"`
	BrandID   int64      `json:"brand_id"`
	Name      string     `json:"name"`
	Intro     string     `json:"intro"`
	Notice    string     `json:"notice"`
	Welcome   string     `json:"welcome"`
	Members   int        `json:"members"`
	IsDefault bool       `json:"is_default"`
	Status    string     `json:"status"`
	Speak     string     `json:"speak"`
	SlowSecs  int        `json:"slow_secs"`
	Muted     *time.Time `json:"muted_until,omitempty"`
	LastKind  string     `json:"last_kind"`
	LastText  string     `json:"last_text"`
	LastAt    *time.Time `json:"last_at"`
	Unread    int        `json:"unread"`
	Ats       int        `json:"ats"`
	Reports   int        `json:"reports"`
	Code      string     `json:"code"`
	// the platform's: customers may not speak; no offers until then
	PlatformStaffOnly bool       `json:"platform_staff_only"`
	OffersPaused      *time.Time `json:"offers_paused_until,omitempty"`
	PausedNote        string     `json:"paused_note,omitempty"`
	StaffOnlyNote     string     `json:"staff_only_note,omitempty"`
	DissolvedNote     string     `json:"dissolved_note,omitempty"`
	NoticeCards       []CardRef  `json:"notice_cards"`
	WelcomeCards      []CardRef  `json:"welcome_cards"`
	CreatedAt         time.Time  `json:"created_at"`
	// NewsOn: members may pass the news on to the group (docs/NEWS_DESIGN.md §5.5)
	NewsOn bool `json:"news_on"`
	// Offers: what offers the group may still get today (§11.1)
	Offers OfferRoom `json:"offers"`
	// Posts: the store's own posts it may still get today
	// (docs/PROFILE_MOMENTS_DESIGN.md §7.4)
	Posts GroupPostRoom `json:"posts"`
	// Marked: someone at the store marked it unread; Waiting: its last
	// question to the store was seen and not answered (已读未回,
	// docs/READ_RECEIPT_DESIGN.md §6.2, §6.3, §7)
	Marked  *ReadMark `json:"marked,omitempty"`
	Waiting *DeskSeen `json:"waiting,omitempty"`
	// Meetup: a meetup's group (MEETUP_GROUP_DESIGN HZ89), under the
	// brand's 粉丝群 as "活动群 · its title"
	Meetup *DeskMeetup `json:"meetup,omitempty"`
}

// DeskMeetup is the meetup of a group on the store's desk: Pre how many are
// in it not signed up yet, Asks how many wait to come in.
type DeskMeetup struct {
	ID    int64  `json:"id"`
	Code  string `json:"code"`
	Title string `json:"title"`
	Pre   int    `json:"pre"`
	Asks  int    `json:"asks"`
}

// GroupDesk is the store's group page.
type GroupDesk struct {
	Groups []GroupDeskItem `json:"groups"`
	// BrandCodes: each brand's own code, by brand id
	BrandCodes  map[int64]string `json:"brand_codes"`
	Limits      groupLimits      `json:"limits"`
	Country     GroupCountry     `json:"country"`
	HistoryDays int              `json:"history_days"`
	SlowSteps   []int            `json:"slow_steps"`
	// the night hours of the store's day without offers (§11.1)
	QuietFrom int `json:"quiet_from"`
	QuietTo   int `json:"quiet_to"`
	MaxPolls  int `json:"max_polls"`
	// Timezone: the store's, so times on the plan page read in store time
	Timezone string `json:"timezone"`
	// Video: this server makes videos (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
	Video bool `json:"video,omitempty"`
	// ReceiptQR: the brands whose receipts print their group code (§16)
	ReceiptQR map[int64]bool `json:"receipt_qr"`
	// JoinGifts: the joining gift each brand gives someone new now, by brand
	// id; none for a brand without one, or with none left to give. What the
	// QR cards and the posters say (giftOffers)
	JoinGifts map[int64]*GiftOffer `json:"join_gifts"`
}

// StoreGroups lists the store's groups of the brands the person works on.
func (a *App) StoreGroups(ctx context.Context, branchID int64, u *User) (*GroupDesk, error) {
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &GroupDesk{Groups: []GroupDeskItem{}, BrandCodes: map[int64]string{}, ReceiptQR: map[int64]bool{}, JoinGifts: map[int64]*GiftOffer{}, HistoryDays: rules.HistoryDays, SlowSteps: groupSlowSteps,
		QuietFrom: rules.QuietFrom, QuietTo: rules.QuietTo, MaxPolls: rules.MaxPolls}
	_, out.Video = a.ChatMediaOn()
	if out.Limits, err = storeGroupLimits(ctx, a.DB, rules, branchID); err != nil {
		return nil, err
	}
	var cc string
	if err := a.DB.QueryRow(ctx, `SELECT country_code, timezone FROM branches WHERE id=$1`, branchID).Scan(&cc, &out.Timezone); err != nil {
		return nil, err
	}
	if out.Country, err = groupCountryOf(ctx, a.DB, cc); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+groupCols+`,
			(SELECT count(*) FROM chat_group_messages m WHERE m.group_id = g.id AND m.seq > g.store_read_seq AND m.author = 'customer'
				AND m.status IN ('published', 'folded')),
			(SELECT count(*) FROM chat_group_messages m WHERE m.group_id = g.id AND m.seq > g.store_read_seq AND m.at_store
				AND m.status IN ('published', 'folded')),
			(SELECT count(*) FROM moderation_cases c WHERE c.status = 'open' AND 'report' = ANY(c.sources) AND (c.target_kind = 'group' AND c.target_id = g.id
				OR c.target_kind = 'gmsg' AND c.target_id IN (SELECT id FROM chat_group_messages WHERE group_id = g.id))),
			coalesce((SELECT code FROM group_codes WHERE group_id = g.id), ''), g.news_on,
			g.store_marked_at, (SELECT COALESCE(NULLIF(mu.display_name,''), mu.username, '') FROM users mu WHERE mu.id = g.store_marked_by)
		`+groupFrom+` WHERE g.branch_id=$1 AND (g.meetup_id IS NULL OR g.status = 'active' OR g.dissolved_at > now() - interval '7 days')
		ORDER BY g.status = 'dissolved', g.brand_id, g.meetup_id IS NOT NULL, g.is_default DESC, g.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	brands := []int64{}
	var live []*chatGroup
	for rows.Next() {
		var g chatGroup
		var nc, wc []byte
		var it GroupDeskItem
		var mark markRow
		if err := rows.Scan(&g.ID, &g.BranchID, &g.BrandID, &g.Name, &g.Intro, &g.Notice, &nc, &g.NoticeAt, &g.Welcome, &wc,
			&g.Speak, &g.SlowSecs, &g.MutedUntil, &g.IsDefault, &g.Status, &g.DissolvedAt, &g.DissolvedNote, &g.PlatformStaffOnly,
			&g.OffersPausedUntil, &g.PausedNote, &g.StaffOnlyNote, &g.Members, &g.LastSeq, &g.LastAt, &g.LastKind, &g.LastText, &g.lastSealed, &g.StoreReadSeq, &g.CreatedAt,
			&g.Country, &g.Timezone, &g.MeetupID, &g.MeetupState, &it.Unread, &it.Ats, &it.Reports, &it.Code, &it.NewsOn, &mark.at, &mark.by); err != nil {
			return nil, err
		}
		if !u.MayUseBrand(branchID, g.BrandID) {
			continue
		}
		it.ID, it.BrandID, it.Name, it.Intro, it.Notice, it.Welcome = g.ID, g.BrandID, g.Name, g.Intro, g.Notice, g.Welcome
		it.Members, it.IsDefault, it.Status, it.Speak, it.SlowSecs = g.Members, g.IsDefault, g.Status, g.Speak, g.SlowSecs
		if g.allMuted() {
			it.Muted = g.MutedUntil
		}
		it.LastKind, it.LastText, it.LastAt = g.LastKind, a.lastWords(ctx, "chat_groups", g.ID, g.LastText, g.lastSealed), g.LastAt
		it.PlatformStaffOnly, it.PausedNote, it.DissolvedNote, it.CreatedAt = g.PlatformStaffOnly, g.PausedNote, g.DissolvedNote, g.CreatedAt
		it.StaffOnlyNote = g.StaffOnlyNote
		it.Marked = mark.mark()
		if g.offersPaused() {
			it.OffersPaused = g.OffersPausedUntil
		}
		it.NoticeCards, it.WelcomeCards = []CardRef{}, []CardRef{}
		_ = json.Unmarshal(nc, &it.NoticeCards)
		_ = json.Unmarshal(wc, &it.WelcomeCards)
		out.Groups = append(out.Groups, it)
		live = append(live, &g)
		if !slices.Contains(brands, g.BrandID) {
			brands = append(brands, g.BrandID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	var actives []int64
	for _, g := range live {
		if g.active() {
			actives = append(actives, g.ID)
		}
	}
	waiting, err := a.groupWaiting(ctx, b, actives)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	ownR, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	for i, g := range live {
		out.Groups[i].Waiting = waiting[g.ID]
		if g.MeetupID != 0 {
			d := &DeskMeetup{ID: g.MeetupID}
			if err := a.DB.QueryRow(ctx, `SELECT m.code, m.title,
					(SELECT count(*) FROM chat_group_members x WHERE x.group_id = $2 AND x.left_at IS NULL AND x.meetup_until IS NOT NULL),
					(SELECT count(*) FROM group_join_requests r WHERE r.group_id = $2 AND r.status = 'pending'
						AND r.created_at > now() - make_interval(hours => $3))
				FROM meetups m WHERE m.id = $1`, g.MeetupID, g.ID, ownR.RequestHours).Scan(&d.Code, &d.Title, &d.Pre, &d.Asks); err != nil {
				return nil, err
			}
			out.Groups[i].Meetup = d
		}
		if g.active() {
			if out.Groups[i].Offers, err = a.offerRoom(ctx, a.DB, g, rules, now); err != nil {
				return nil, err
			}
			if out.Groups[i].Posts, err = groupPostRoom(ctx, a.DB, g, now, 0); err != nil {
				return nil, err
			}
		}
	}
	cr, err := a.DB.Query(ctx, `SELECT brand_id, code FROM group_codes WHERE group_id IS NULL AND brand_id = ANY($1)`, brands)
	if err != nil {
		return nil, err
	}
	defer cr.Close()
	for cr.Next() {
		var id int64
		var code string
		if err := cr.Scan(&id, &code); err != nil {
			return nil, err
		}
		out.BrandCodes[id] = code
	}
	if err := cr.Err(); err != nil {
		return nil, err
	}
	qr, err := a.DB.Query(ctx, `SELECT id FROM brands WHERE id = ANY($1) AND group_receipt_qr`, brands)
	if err != nil {
		return nil, err
	}
	on, err := pgx.CollectRows(qr, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for _, id := range on {
		out.ReceiptQR[id] = true
	}
	if out.JoinGifts, err = giftOffers(ctx, a.DB, brands); err != nil {
		return nil, err
	}
	return out, nil
}

// GroupIn is a group's settings, made or changed (§9.2): fields left nil
// are kept.
type GroupIn struct {
	BrandID      int64      `json:"brand_id"`
	Name         *string    `json:"name"`
	Intro        *string    `json:"intro"`
	Speak        *string    `json:"speak"`
	SlowSecs     *int       `json:"slow_secs"`
	Welcome      *string    `json:"welcome"`
	WelcomeCards *[]CardRef `json:"welcome_cards"`
	Notice       *string    `json:"notice"`
	NoticeCards  *[]CardRef `json:"notice_cards"`
	IsDefault    *bool      `json:"is_default"`
	// NewsOn: members may pass the news on to it (docs/NEWS_DESIGN.md §5.5)
	NewsOn *bool `json:"news_on"`
}

const (
	groupNameMax  = 30
	groupIntroMax = 200
	groupNoteMax  = 500
	groupNoteCard = 1
)

// clean checks the words and cards of the settings given.
func (a *App) cleanGroupIn(ctx context.Context, q Querier, branchID, brandID int64, in *GroupIn) error {
	trim := func(p **string) {
		if *p != nil {
			v := strings.TrimSpace(**p)
			*p = &v
		}
	}
	trim(&in.Name)
	trim(&in.Intro)
	trim(&in.Welcome)
	trim(&in.Notice)
	if in.Name != nil {
		if *in.Name == "" {
			return ErrValidation("name the group")
		}
		if err := a.groupTextOK(ctx, *in.Name, groupNameMax); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		v   *string
		max int
	}{{in.Intro, groupIntroMax}, {in.Welcome, groupNoteMax}, {in.Notice, groupNoteMax}} {
		if f.v != nil {
			if err := a.groupTextOK(ctx, *f.v, f.max); err != nil {
				return err
			}
		}
	}
	if in.Speak != nil && !slices.Contains([]string{"all", "ordered", "staff"}, *in.Speak) {
		return ErrValidation("speak must be all, ordered or staff")
	}
	if in.SlowSecs != nil && !slices.Contains(groupSlowSteps, *in.SlowSecs) {
		return ErrValidation("slow mode must be off, 10 seconds, 30 seconds, 1 minute or 5 minutes")
	}
	g := &chatGroup{BranchID: branchID, BrandID: brandID}
	for _, cards := range []*[]CardRef{in.WelcomeCards, in.NoticeCards} {
		if cards == nil || len(*cards) == 0 {
			if cards != nil {
				*cards = []CardRef{}
			}
			continue
		}
		if len(*cards) > groupNoteCard {
			return ErrValidation("one card at most")
		}
		refs, err := readCards(*cards)
		if err != nil {
			return err
		}
		if refs, err = a.groupCardsOK(ctx, q, g, "store", 0, refs); err != nil {
			return err
		}
		*cards = refs
	}
	return nil
}

func groupMayUse(u *User, branchID, brandID int64) error {
	if u != nil && !u.MayUseBrand(branchID, brandID) {
		return ErrNotFound
	}
	return nil
}

// CreateGroup makes a group of one of the store's brands (§9.2). The
// brand's first group is its default, and the brand gets its code.
func (a *App) CreateGroup(ctx context.Context, branchID int64, u *User, in GroupIn) (int64, error) {
	rules, err := a.groupRules(ctx)
	if err != nil {
		return 0, err
	}
	br, err := loadBrand(ctx, a.DB, branchID, in.BrandID)
	if err != nil {
		return 0, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return 0, err
	}
	brandName := br.Name
	if br.IsMain {
		if err := a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, branchID).Scan(&brandName); err != nil {
			return 0, err
		}
	}
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		n := cutText(brandName+"粉丝福利群", groupNameMax)
		in.Name = &n
	}
	if err := a.cleanGroupIn(ctx, a.DB, branchID, br.ID, &in); err != nil {
		return 0, err
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	speak := "ordered"
	if in.Speak != nil {
		speak = *in.Speak
	}
	slow := rules.SlowDefault
	if in.SlowSecs != nil {
		slow = *in.SlowSecs
	}
	cards := func(p *[]CardRef) []byte {
		if p == nil {
			return []byte("[]")
		}
		b, _ := json.Marshal(*p)
		return b
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var cc string
		if err := tx.QueryRow(ctx, `SELECT country_code FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&cc); err != nil {
			return err
		}
		country, err := groupCountryOf(ctx, tx, cc)
		if err != nil {
			return err
		}
		if country.Mode == "closed" {
			return errGroupsOff
		}
		limits, err := storeGroupLimits(ctx, tx, rules, branchID)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE brand_id=$1 AND status='active' AND meetup_id IS NULL`, br.ID).Scan(&n); err != nil {
			return err
		}
		if n >= limits.MaxGroups {
			e := Err(http.StatusConflict, "GROUP_LIMIT", "this brand has as many groups as it may have")
			e.Details = map[string]any{"limit": limits.MaxGroups}
			return e
		}
		var noticeAt *time.Time
		if str(in.Notice) != "" {
			now := time.Now()
			noticeAt = &now
		}
		if err := tx.QueryRow(ctx, `INSERT INTO chat_groups (branch_id, brand_id, name, intro, notice, notice_cards, notice_at, welcome, welcome_cards,
				speak, slow_secs, is_default, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`, branchID, br.ID, *in.Name, str(in.Intro), str(in.Notice),
			cards(in.NoticeCards), noticeAt, str(in.Welcome), cards(in.WelcomeCards), speak, slow, n == 0, u.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := putGroupCode(ctx, tx, br.ID, id); err != nil {
			return err
		}
		if _, err := brandCode(ctx, tx, br.ID); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "create", By: u.ID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupBranch: branchID})
	})
	return id, err
}

// UpdateGroup changes a group's settings (§9.3 "群资料"). A new notice is
// shown as new to every member once.
func (a *App) UpdateGroup(ctx context.Context, branchID int64, u *User, id int64, in GroupIn) error {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return err
	}
	if err := a.cleanGroupIn(ctx, a.DB, branchID, g.BrandID, &in); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, true)
		if err != nil {
			return err
		}
		if !g.active() {
			return errGroupGone
		}
		sets := []string{}
		args := []any{id}
		set := func(col string, v any) {
			args = append(args, v)
			sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
		}
		changed := map[string]any{}
		if in.Name != nil && *in.Name != g.Name {
			set("name", *in.Name)
			changed["name"] = *in.Name
		}
		if in.Intro != nil && *in.Intro != g.Intro {
			set("intro", *in.Intro)
			changed["intro"] = true
		}
		if in.Speak != nil && *in.Speak != g.Speak {
			set("speak", *in.Speak)
			changed["speak"] = *in.Speak
		}
		if in.SlowSecs != nil && *in.SlowSecs != g.SlowSecs {
			set("slow_secs", *in.SlowSecs)
			changed["slow_secs"] = *in.SlowSecs
		}
		if in.NewsOn != nil {
			set("news_on", *in.NewsOn)
		}
		// the whole form is sent each time: only what differs from what is
		// kept counts as changed, the notice "new" for every member only
		// when its words or cards changed (review 5b80f72 B21-2)
		sameCards := func(a []CardRef, b *[]CardRef) bool {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(*b)
			return string(x) == string(y) || (len(a) == 0 && len(*b) == 0)
		}
		welcomeCards := in.WelcomeCards != nil && !sameCards(g.WelcomeCards, in.WelcomeCards)
		if in.Welcome != nil && (*in.Welcome != g.Welcome || welcomeCards) {
			set("welcome", *in.Welcome)
			changed["welcome"] = true
		}
		if welcomeCards {
			b, _ := json.Marshal(*in.WelcomeCards)
			set("welcome_cards", b)
			changed["welcome"] = true
		}
		noticeCards := in.NoticeCards != nil && !sameCards(g.NoticeCards, in.NoticeCards)
		if !noticeCards {
			in.NoticeCards = nil
		}
		notice := false
		if in.Notice != nil && (*in.Notice != g.Notice || noticeCards) {
			set("notice", *in.Notice)
			notice = true
			// the cards the notice keeps: the ones sent when they changed,
			// else the kept ones (review 21f1e0c B17a…B22a-2: the words
			// taken away and the cards left is still a notice)
			left := g.NoticeCards
			if in.NoticeCards != nil {
				left = *in.NoticeCards
			}
			if *in.Notice == "" && len(left) == 0 {
				sets = append(sets, "notice_at=NULL")
			} else {
				sets = append(sets, "notice_at=now()")
			}
		}
		if in.NoticeCards != nil {
			b, _ := json.Marshal(*in.NoticeCards)
			set("notice_cards", b)
		}
		if in.IsDefault != nil && *in.IsDefault && !g.IsDefault {
			if g.MeetupID != 0 {
				return errMeetupGroupStore
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_groups SET is_default=false WHERE brand_id=$1 AND is_default`, g.BrandID); err != nil {
				return err
			}
			sets = append(sets, "is_default=true")
			changed["default"] = true
		}
		if len(sets) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET `+strings.Join(sets, ", ")+` WHERE id=$1`, args...); err != nil {
			return err
		}
		if notice {
			if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "notice", By: u.ID}); err != nil {
				return err
			}
		}
		if len(changed) > 0 {
			if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "settings", By: u.ID, Detail: changed}); err != nil {
				return err
			}
		}
		return groupNotify(ctx, tx, g)
	})
}

// groupMuteSteps are the lengths of a mute, in minutes (§9.4); -1 is for ever.
var groupMuteSteps = []int{10, 60, 1440, -1}

// MuteAllGroup keeps every customer of the group quiet for a while (§6.2); 0 ends it.
func (a *App) MuteAllGroup(ctx context.Context, branchID int64, u *User, id int64, minutes int) error {
	if minutes != 0 && (minutes < 1 || minutes > 7*24*60) {
		return ErrValidation("mute everyone for 1 minute to 7 days")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, true)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		if !g.active() {
			return errGroupGone
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET muted_until = CASE WHEN $2 = 0 THEN NULL ELSE now() + make_interval(mins => $2) END
			WHERE id=$1`, id, minutes); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "mute_all", By: u.ID, Detail: map[string]any{"minutes": minutes}}); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// ResetGroupCode gives a group (id) or the brand (id 0, brandID) a new code:
// the old one stops working at once (§7.4).
func (a *App) ResetGroupCode(ctx context.Context, branchID int64, u *User, id, brandID int64) (string, error) {
	var code string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			g, err := storeGroup(ctx, tx, branchID, id, true)
			if err != nil {
				return err
			}
			if err := groupMayUse(u, branchID, g.BrandID); err != nil {
				return err
			}
			if g.MeetupID != 0 {
				return errMeetupGroupStore
			}
			if code, err = putGroupCode(ctx, tx, g.BrandID, id); err != nil {
				return err
			}
			return groupLog(ctx, tx, groupLogIn{GroupID: id, Action: "reset_code", By: u.ID})
		}
		br, err := loadBrand(ctx, tx, branchID, brandID)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, br.ID); err != nil {
			return err
		}
		code, err = putGroupCode(ctx, tx, br.ID, 0)
		return err
	})
	return code, err
}

// DissolveGroup closes one of the store's groups (§9.1).
func (a *App) DissolveGroup(ctx context.Context, branchID int64, u *User, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, true)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		return dissolveGroup(ctx, tx, id, u.ID, false, "")
	})
}

// ---- the desk's messages ----

// StoreGroupMessages reads a group for the store: everything but what the
// platform holds back; deleted messages as such (§9.3).
func (a *App) StoreGroupMessages(ctx context.Context, branchID int64, u *User, id, after, before int64, lang string) ([]GroupMsg, bool, error) {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return nil, false, err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return nil, false, err
	}
	cond := `m.group_id=$1 AND m.status <> 'pending' AND NOT m.never_out`
	var ms []*GroupMsg
	more := false
	if after > 0 {
		ms, err = a.queryGroupMsgs(ctx, a.DB, cond+` AND m.seq > $2 ORDER BY m.seq LIMIT `+fmt.Sprint(groupNewMax), id, after)
	} else {
		args := []any{id}
		if before > 0 {
			cond += ` AND m.seq < $2`
			args = append(args, before)
		}
		ms, err = a.queryGroupMsgs(ctx, a.DB, cond+` ORDER BY m.seq DESC LIMIT `+fmt.Sprint(groupPageSize+1), args...)
		if len(ms) > groupPageSize {
			more, ms = true, ms[:groupPageSize]
		}
		slices.Reverse(ms)
	}
	if err != nil {
		return nil, false, err
	}
	if err := a.dressGroupMsgs(ctx, g, groupReader{BranchID: branchID, Lang: lang}, ms); err != nil {
		return nil, false, err
	}
	if err := a.dressStoreReads(ctx, id, ms); err != nil {
		return nil, false, err
	}
	out := make([]GroupMsg, len(ms))
	for i, m := range ms {
		out[i] = *m
	}
	return out, more, nil
}

// StoreGroupDelete takes a message away for everyone (§9.4).
func (a *App) StoreGroupDelete(ctx context.Context, branchID int64, u *User, id, msgID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		var cid *int64
		var seq int64
		err = tx.QueryRow(ctx, `UPDATE chat_group_messages SET status='deleted', deleted_by='staff', gone_at=now()
			WHERE id=$1 AND group_id=$2 AND status IN ('published', 'folded') RETURNING customer_id, seq`, msgID, id).Scan(&cid, &seq)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var c int64
		if cid != nil {
			c = *cid
		}
		if err := groupLastGone(ctx, tx, msgID); err != nil {
			return err
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: id, CustomerID: c, Action: "delete", By: u.ID, Detail: map[string]any{"seq": seq}}); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// StoreGroupReport puts a customer's message before the platform (§9.4).
func (a *App) StoreGroupReport(ctx context.Context, branchID int64, u *User, id, msgID int64, reason, note string) error {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return err
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_messages WHERE id=$1 AND group_id=$2)`, msgID, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return a.Report(ctx, Reporter{BranchID: branchID}, ReportIn{Kind: "gmsg", ID: msgID, Reason: reason, Note: note})
}

// ---- members ----

// GroupMember is a member as the store sees them (§9.4): their community
// name and member number at the brand, never their phone.
type GroupMember struct {
	CustomerID  int64      `json:"customer_id"`
	Handle      string     `json:"handle"`
	Name        string     `json:"name"`
	Avatar      bool       `json:"avatar"`
	MemberNo    *int       `json:"member_no,omitempty"`
	Orders      int        `json:"orders"`
	LastOrderAt *time.Time `json:"last_order_at,omitempty"`
	JoinedAt    time.Time  `json:"joined_at"`
	Source      string     `json:"source"`
	MutedUntil  *time.Time `json:"muted_until,omitempty"`
	LeftAt      *time.Time `json:"left_at,omitempty"`
	LeftHow     string     `json:"left_how,omitempty"`
	// Removed and Muted: how often the store did so before, in this group
	Removed int `json:"removed"`
	Muted   int `json:"muted"`
	// Spoke: they @-ed the store or answered it in the last 48 hours, so it may write to them (§9.4)
	Spoke bool `json:"spoke"`
}

// GroupMembers lists a group's members (filter "") or those who left
// ("left"), searched by name or member number, newest first.
func (a *App) GroupMembers(ctx context.Context, branchID int64, u *User, id int64, q, filter string) ([]GroupMember, error) {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return nil, err
	}
	cond := `m.left_at IS NULL`
	switch filter {
	case "left":
		cond = `m.left_at IS NOT NULL`
	case "muted":
		cond = `m.left_at IS NULL AND m.muted_until > now()`
	}
	q = strings.TrimSpace(q)
	rows, err := a.DB.Query(ctx, `SELECT m.customer_id, coalesce(p.handle, ''), coalesce(nullif(c.nickname, ''), '食客'), c.avatar_at IS NOT NULL,
			sm.member_no, coalesce(o.n, 0), o.last, m.joined_at, m.source, CASE WHEN m.muted_until > now() THEN m.muted_until END, m.left_at, m.left_how,
			(SELECT count(*) FROM chat_group_log l WHERE l.group_id = m.group_id AND l.customer_id = m.customer_id AND l.action = 'remove'),
			(SELECT count(*) FROM chat_group_log l WHERE l.group_id = m.group_id AND l.customer_id = m.customer_id AND l.action = 'mute'),
			EXISTS (SELECT 1 FROM chat_group_messages x WHERE x.group_id = m.group_id AND x.customer_id = m.customer_id
				AND x.created_at > now() - interval '48 hours' AND (x.at_store OR x.reply_to IN
					(SELECT y.id FROM chat_group_messages y WHERE y.group_id = m.group_id AND y.author = 'staff')))
		FROM chat_group_members m JOIN customers c ON c.id = m.customer_id
		LEFT JOIN community_profiles p ON p.customer_id = m.customer_id
		LEFT JOIN LATERAL (SELECT member_no FROM store_members s WHERE s.brand_id = `+memberBrandSQL("$3")+` AND s.phone = c.phone
			AND s.status = 'active' AND $2::bigint > 0 ORDER BY s.id LIMIT 1) sm ON true
		LEFT JOIN LATERAL (SELECT count(*) n, max(created_at) last FROM orders WHERE customer_id = m.customer_id AND brand_id = $3
			AND fulfillment_status IN ('delivered', 'picked_up')) o ON true
		WHERE m.group_id=$1 AND `+cond+` AND ($4 = '' OR c.nickname ILIKE '%' || $4 || '%' OR sm.member_no::text = $4)
		ORDER BY coalesce(m.left_at, m.joined_at) DESC LIMIT 500`, id, branchID, g.BrandID, q)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupMember, error) {
		var x GroupMember
		err := r.Scan(&x.CustomerID, &x.Handle, &x.Name, &x.Avatar, &x.MemberNo, &x.Orders, &x.LastOrderAt, &x.JoinedAt, &x.Source,
			&x.MutedUntil, &x.LeftAt, &x.LeftHow, &x.Removed, &x.Muted, &x.Spoke)
		return x, err
	})
}

// groupTell leaves the customer a note of what the store did (§15).
func groupTell(ctx context.Context, q Querier, customerID int64, g *chatGroup, key, zh, en string, args map[string]string) error {
	if args == nil {
		args = map[string]string{}
	}
	args["group"] = g.Name
	return tell(ctx, q, customerID, Message{Kind: "community", Title: zh, TitleEn: en, Body: g.Name, BodyEn: g.Name,
		Link: fmt.Sprintf("/groups/%d", g.ID), Key: key, Args: args})
}

// MuteGroupMember keeps a member quiet in this group (§9.4): minutes from
// groupMuteSteps, 0 to end it.
func (a *App) MuteGroupMember(ctx context.Context, branchID int64, u *User, id, customerID int64, minutes int) error {
	if minutes != 0 && !slices.Contains(groupMuteSteps, minutes) {
		return ErrValidation("mute for 10 minutes, an hour, a day or for ever")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		var until *time.Time
		err = tx.QueryRow(ctx, `UPDATE chat_group_members SET muted_until = CASE WHEN $3 = 0 THEN NULL WHEN $3 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
				ELSE now() + make_interval(mins => $3) END
			WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL RETURNING muted_until`, id, customerID, minutes).Scan(&until)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		action := "mute"
		if minutes == 0 {
			action = "unmute"
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: id, CustomerID: customerID, Action: action, By: u.ID,
			Detail: map[string]any{"minutes": minutes}}); err != nil {
			return err
		}
		if minutes != 0 {
			args := map[string]string{}
			key := "grp.muted_forever"
			if until != nil && until.Year() < 9000 {
				key, args["until"] = "grp.muted", until.UTC().Format(time.RFC3339)
			}
			if err := groupTell(ctx, tx, customerID, g, key, "你在粉丝群被禁言了", "You were muted in a group", args); err != nil {
				return err
			}
		}
		return groupNotify(ctx, tx, g)
	})
}

// RemoveGroupMember takes a member out (§9.4): they can join again.
func (a *App) RemoveGroupMember(ctx context.Context, branchID int64, u *User, id, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		m, err := loadMember(ctx, tx, id, customerID)
		if err != nil {
			return err
		}
		if !m.in() {
			return ErrNotFound
		}
		if err := leaveGroup(ctx, tx, id, customerID, "removed", u.ID); err != nil {
			return err
		}
		if err := groupTell(ctx, tx, customerID, g, "grp.removed", "你被移出了粉丝群", "You were taken out of a group", nil); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// BanGroupMember takes a member out of every group of the brand and keeps
// them out (§9.4). Ordering and the one-to-one chat are not touched.
func (a *App) BanGroupMember(ctx context.Context, branchID int64, u *User, id, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$2)`, id, customerID).
			Scan(&known); err != nil {
			return err
		}
		if !known {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_group_bans (brand_id, customer_id, by_user) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
			g.BrandID, customerID, u.ID); err != nil {
			return err
		}
		// what they asked into is not let in any more
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests r SET status='rejected', decided_at=now() FROM chat_groups g
			WHERE g.id = r.group_id AND g.kind = 'fan' AND g.brand_id=$1 AND r.customer_id=$2 AND r.status='pending'`, g.BrandID, customerID); err != nil {
			return err
		}
		// out of the brand's groups, its meetups' too (HZ89)
		rows, err := tx.Query(ctx, `SELECT m.group_id FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id AND g.kind = 'fan'
			WHERE g.brand_id=$1 AND m.customer_id=$2 AND m.left_at IS NULL ORDER BY m.group_id`, g.BrandID, customerID)
		if err != nil {
			return err
		}
		in, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, gid := range in {
			if err := leaveGroup(ctx, tx, gid, customerID, "banned", u.ID); err != nil {
				return err
			}
		}
		if len(in) == 0 {
			if err := groupLog(ctx, tx, groupLogIn{GroupID: id, CustomerID: customerID, Action: "ban", By: u.ID}); err != nil {
				return err
			}
		}
		if err := groupTell(ctx, tx, customerID, g, "grp.banned", "你不能再加入这家店的粉丝群", "You can no longer join this store's groups", nil); err != nil {
			return err
		}
		// every group they were taken out of shows it, not only this one (B21-16)
		for _, gid := range in {
			if gid == g.ID {
				continue
			}
			if err := notify(ctx, tx, Event{GroupID: gid, GroupBranch: g.BranchID}); err != nil {
				return err
			}
		}
		return groupNotify(ctx, tx, g)
	})
}

// GroupBan is a customer kept out of a brand's groups.
type GroupBan struct {
	CustomerID int64     `json:"customer_id"`
	Name       string    `json:"name"`
	Handle     string    `json:"handle"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
}

func (a *App) GroupBans(ctx context.Context, branchID int64, u *User, brandID int64) ([]GroupBan, error) {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT b.customer_id, coalesce(nullif(c.nickname, ''), '食客'), coalesce(p.handle, ''),
			coalesce(nullif(us.display_name, ''), us.username, ''), b.at
		FROM chat_group_bans b JOIN customers c ON c.id = b.customer_id LEFT JOIN community_profiles p ON p.customer_id = b.customer_id
		LEFT JOIN users us ON us.id = b.by_user WHERE b.brand_id=$1 ORDER BY b.at DESC`, br.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupBan, error) {
		var x GroupBan
		err := r.Scan(&x.CustomerID, &x.Name, &x.Handle, &x.By, &x.At)
		return x, err
	})
}

// UnbanGroupMember lets a customer join the brand's groups again.
func (a *App) UnbanGroupMember(ctx context.Context, branchID int64, u *User, brandID, customerID int64) error {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM chat_group_bans WHERE brand_id=$1 AND customer_id=$2`, br.ID, customerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		var gid int64
		if err := tx.QueryRow(ctx, `SELECT id FROM chat_groups WHERE brand_id=$1 AND meetup_id IS NULL ORDER BY status='active' DESC, is_default DESC, id LIMIT 1`, br.ID).
			Scan(&gid); err != nil && !isNoRows(err) {
			return err
		}
		if gid == 0 {
			return nil
		}
		return groupLog(ctx, tx, groupLogIn{GroupID: gid, CustomerID: customerID, Action: "unban", By: u.ID})
	})
}

// GroupLogLine is one line of a group's record.
type GroupLogLine struct {
	Action   string         `json:"action"`
	Customer string         `json:"customer,omitempty"`
	Source   string         `json:"source,omitempty"`
	By       string         `json:"by,omitempty"`
	Platform bool           `json:"platform"`
	Detail   map[string]any `json:"detail"`
	At       time.Time      `json:"at"`
}

// GroupLogOf is who came and went and what was done (§9.4, §12.5).
func (a *App) GroupLogOf(ctx context.Context, branchID int64, u *User, id int64) ([]GroupLogLine, error) {
	if branchID != 0 {
		g, err := storeGroup(ctx, a.DB, branchID, id, false)
		if err != nil {
			return nil, err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return nil, err
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT l.action, coalesce(nullif(c.nickname, ''), CASE WHEN l.customer_id IS NULL THEN '' ELSE '食客' END), l.source,
			coalesce(nullif(us.display_name, ''), us.username, ''), l.by_platform, l.detail, l.at
		FROM chat_group_log l LEFT JOIN customers c ON c.id = l.customer_id LEFT JOIN users us ON us.id = l.by_user
		WHERE l.group_id=$1 ORDER BY l.at DESC, l.id DESC LIMIT 300`, id)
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

// GroupBadge is what the menu shows beside "客户群": unread and @s (§9.1).
type GroupBadge struct {
	Unread int `json:"unread"`
	Ats    int `json:"ats"`
}

func (a *App) StoreGroupBadge(ctx context.Context, branchID int64, u *User) (*GroupBadge, error) {
	var b GroupBadge
	brands := u.BrandsOf(branchID)
	// a group marked unread counts one, when nothing in it is (§6.3)
	err := a.DB.QueryRow(ctx, `SELECT
			coalesce(sum(greatest((SELECT count(*) FROM chat_group_messages m WHERE m.group_id = g.id AND m.seq > g.store_read_seq AND m.author = 'customer'
				AND m.status IN ('published', 'folded')), CASE WHEN g.store_marked_at IS NOT NULL THEN 1 ELSE 0 END)), 0),
			coalesce(sum((SELECT count(*) FROM chat_group_messages m WHERE m.group_id = g.id AND m.seq > g.store_read_seq AND m.at_store
				AND m.status IN ('published', 'folded'))), 0)
		FROM chat_groups g WHERE g.branch_id=$1 AND g.status='active' AND ($2::bigint[] IS NULL OR g.brand_id = ANY($2))`, branchID, brands).
		Scan(&b.Unread, &b.Ats)
	return &b, err
}
