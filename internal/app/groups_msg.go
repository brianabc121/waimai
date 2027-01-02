package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Customer groups, second part: the messages (docs/CUSTOMER_GROUP_DESIGN.md
// §6.2–6.5, §8, §12.1). A message goes out after the checks of §12.1, in
// that order; the pages hear of it through an SSE hint and read it.

const (
	groupTextMax      = 500
	groupImagePath    = "/api/v1/group-images/"
	groupPageSize     = 50
	groupNewMax       = 200
	groupAlertAfter   = 20 * time.Second
	groupStaffNameMax = 40
)

// GroupWho is who wrote a message: a customer by their community name, or
// the store's staff under the brand.
type GroupWho struct {
	Kind   string `json:"kind"` // customer, staff
	Handle string `json:"handle,omitempty"`
	Name   string `json:"name"`
	Avatar bool   `json:"avatar,omitempty"`
	Owner  bool   `json:"owner,omitempty"`
	// Role, in a group customers made: owner or admin ("" a member)
	Role string `json:"role,omitempty"`
	// CustomerID is given to the store's desk and the platform, never to customers
	CustomerID int64 `json:"customer_id,omitempty"`
}

// GroupQuote is the message a message answers.
type GroupQuote struct {
	Seq  int64  `json:"seq"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// GroupMsg is one message as its reader sees it.
type GroupMsg struct {
	ID       int64        `json:"id"`
	Seq      int64        `json:"seq"`
	Who      GroupWho     `json:"who"`
	Mine     bool         `json:"mine,omitempty"`
	Kind     string       `json:"kind"` // text, sticker, image, cards, perk, deleted
	Body     string       `json:"body,omitempty"`
	Sticker  *StickerView `json:"sticker,omitempty"`
	Image    string       `json:"image,omitempty"`
	Cards    []CardView   `json:"cards,omitempty"`
	Reply    *GroupQuote  `json:"reply,omitempty"`
	Mentions []string     `json:"mentions,omitempty"` // the names the staff @-ed
	AtMe     bool         `json:"at_me,omitempty"`
	AtStore  bool         `json:"at_store,omitempty"`
	// Status: published; pending (a picture the platform looks at: its sender
	// alone sees it); folded (reported: hidden from other customers)
	Status    string    `json:"status"`
	DeletedBy string    `json:"deleted_by,omitempty"`
	ClientID  string    `json:"client_id,omitempty"`
	Reports   int       `json:"reports,omitempty"`
	SentAt    time.Time `json:"sent_at"`
	// Perk: a perk's card (kind perk); Offer: one of the store's offers of the day (§11.1)
	Perk  *PerkView `json:"perk,omitempty"`
	Offer bool      `json:"offer,omitempty"`
	// Recalled: its sender took it back (docs/IM_UX_DESIGN.md §6.9); Reacts:
	// how many reacted with each emoji, never who (§6.8)
	Recalled bool         `json:"recalled,omitempty"`
	Reacts   []GroupReact `json:"reacts,omitempty"`
	// Post: the store's post a line of kind post says came out (§7.4)
	Post int64 `json:"post,omitempty"`
	// Picked: the store keeps it on the group's home (精华, docs/PROFILE_MOMENTS_DESIGN.md §7.5)
	Picked bool `json:"picked,omitempty"`
	// in a group customers made: AtAll, the owner or an admin @-ed everyone;
	// Sys, what a grey line (kind sys) says
	AtAll bool      `json:"at_all,omitempty"`
	Sys   *GroupSys `json:"sys,omitempty"`
	// Voice: a voice message (kind voice) of a group customers made (owngroups_voice.go)
	Voice *GroupVoice `json:"voice,omitempty"`
	// Video: a video (kind video), which the server sent for its sender (videos_group.go)
	Video *GroupVideo `json:"video,omitempty"`
	// Poll: a poll (kind poll) of a group customers made (owngroups_poll.go)
	Poll *OwnPollView `json:"poll,omitempty"`
	// GOrder: a group order (kind gorder) of a group customers made (group_orders.go)
	GOrder *GOrderCard `json:"gorder,omitempty"`
	// the store's desk alone (docs/READ_RECEIPT_DESIGN.md §7): Views, of the
	// store's message, how many members read it; ReadAt and ReadBy, of a
	// customer's, when it was first seen at the store and by whom (§6.1)
	Views  *GroupViews `json:"views,omitempty"`
	ReadAt *time.Time  `json:"read_at,omitempty"`
	ReadBy string      `json:"read_by,omitempty"`

	customerID, userID, replyID, perkID int64
	voice                               string
	voiceSec                            int
	video                               string
	videoInfo                           []byte
	mentionIDs                          []int64
	cardRefs                            []CardRef
	sealed                              []byte
}

const groupMsgCols = `m.id, m.seq, m.author, coalesce(m.customer_id, 0), coalesce(m.user_id, 0), m.staff_name, m.staff_owner,
	m.kind, m.body, m.image, m.cards, coalesce(m.reply_to, 0), m.mentions, m.at_store, m.client_id, m.status, m.deleted_by, m.created_at,
	(SELECT count(*) FROM content_reports r WHERE r.target_kind = 'gmsg' AND r.target_id = m.id), coalesce(m.perk_id, 0), m.offer,
	m.recalled_at IS NOT NULL, m.sealed, coalesce(m.post_id, 0), m.at_all, m.voice,
	CASE WHEN m.kind = 'voice' THEN coalesce((SELECT f.sec FROM chat_media f WHERE f.token = m.voice), -1) ELSE 0 END, m.video,
	CASE WHEN m.kind = 'video' THEN (SELECT json_build_object('sec', f.sec, 'size', f.size, 'w', f.width, 'h', f.height) FROM chat_media f WHERE f.token = m.video) END`

func scanGroupMsg(row pgx.Row) (*GroupMsg, error) {
	var m GroupMsg
	var cards []byte
	err := row.Scan(&m.ID, &m.Seq, &m.Who.Kind, &m.customerID, &m.userID, &m.Who.Name, &m.Who.Owner, &m.Kind, &m.Body, &m.Image,
		&cards, &m.replyID, &m.mentionIDs, &m.AtStore, &m.ClientID, &m.Status, &m.DeletedBy, &m.SentAt, &m.Reports, &m.perkID, &m.Offer, &m.Recalled,
		&m.sealed, &m.Post, &m.AtAll, &m.voice, &m.voiceSec, &m.video, &m.videoInfo)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(cards, &m.cardRefs)
	return &m, nil
}

// queryGroupMsgs reads messages, a text's words opened (chat_seal.go).
func (a *App) queryGroupMsgs(ctx context.Context, q Querier, where string, args ...any) ([]*GroupMsg, error) {
	rows, err := q.Query(ctx, `SELECT `+groupMsgCols+` FROM chat_group_messages m WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*GroupMsg
	for rows.Next() {
		m, err := scanGroupMsg(rows)
		if err != nil {
			return nil, err
		}
		m.Body = a.words(ctx, "chat_group_messages", m.ID, m.Body, m.sealed)
		out = append(out, m)
	}
	return out, rows.Err()
}

// groupReader is who reads a group's messages.
type groupReader struct {
	CustomerID int64 // a member
	BranchID   int64 // the store's desk
	Platform   bool
	Lang       string
}

func (r groupReader) staffSide() bool { return r.BranchID != 0 || r.Platform }

// dressGroupMsgs fills in who wrote, what they answer, whom they @-ed and
// the cards as the reader sees them now.
func (a *App) dressGroupMsgs(ctx context.Context, g *chatGroup, r groupReader, ms []*GroupMsg) error {
	if len(ms) == 0 {
		return nil
	}
	people := []int64{}
	quotes := []int64{}
	var refs []CardRef
	var stickers, perks []int64
	for _, m := range ms {
		if m.perkID != 0 && m.Status != "removed" && m.Status != "deleted" {
			perks = append(perks, m.perkID)
		}
		if m.customerID != 0 {
			people = append(people, m.customerID)
		}
		people = append(people, m.mentionIDs...)
		if m.replyID != 0 {
			quotes = append(quotes, m.replyID)
		}
		if m.Status != "removed" && m.Status != "deleted" {
			refs = append(refs, m.cardRefs...)
			if m.Kind == "sticker" {
				if id, err := strconv.ParseInt(m.Body, 10, 64); err == nil && id > 0 {
					stickers = append(stickers, id)
				}
			}
		}
	}
	quoted := map[int64]*GroupMsg{}
	// those the reader hid are not shown in a quote either (review 5b80f72 B21-17)
	hidden := map[int64]bool{}
	if len(quotes) > 0 && r.CustomerID != 0 {
		rows, err := a.DB.Query(ctx, `SELECT hidden_id FROM chat_group_hides WHERE group_id=$1 AND customer_id=$2`, g.ID, r.CustomerID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			hidden[id] = true
		}
	}
	if len(quotes) > 0 {
		qs, err := a.queryGroupMsgs(ctx, a.DB, `m.id = ANY($1)`, quotes)
		if err != nil {
			return err
		}
		for _, q := range qs {
			quoted[q.ID] = q
			if q.customerID != 0 {
				people = append(people, q.customerID)
			}
		}
	}
	// a grey line names people too; a 粉丝群 has them of a 商家拼单 sent to it
	// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ23, SJ29), naming no one
	sys := map[int64]*ownSysLine{}
	polls := map[int64]*ownPoll{}
	gorders := map[int64]*GOrderCard{}
	for _, m := range ms {
		if m.Kind == "sys" {
			l := readOwnSys(m.Body)
			sys[m.ID] = l
			people = append(people, l.By, l.Who)
		}
	}
	if g.own() {
		var pollMsgs []int64
		for _, m := range ms {
			if m.Kind == "poll" && m.Status != "removed" && m.Status != "deleted" {
				pollMsgs = append(pollMsgs, m.ID)
				refs = append(refs, readOwnPoll(m.Body).cards()...)
			}
		}
		// a poll names those who chose each answer, and its reader may keep the group
		var err error
		if polls, err = loadOwnPolls(ctx, a.DB, pollMsgs, r); err != nil {
			return err
		}
		// a group order's card: its store, how far it is, what the reader owes
		var gorderMsgs []int64
		kept := map[int64]string{}
		for _, m := range ms {
			if m.Kind == "gorder" && m.Status != "removed" && m.Status != "deleted" {
				gorderMsgs = append(gorderMsgs, m.ID)
				kept[m.ID] = m.Body
			}
		}
		if gorders, err = a.gorderCards(ctx, a.DB, gorderMsgs, r, func(id int64) string { return kept[id] }); err != nil {
			return err
		}
		for _, p := range polls {
			people = append(people, p.people()...)
		}
		if len(polls) > 0 && r.CustomerID != 0 {
			people = append(people, r.CustomerID)
		}
	}
	faces, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return err
	}
	brand := map[int64]PostFace{}
	roles := map[int64]ownName{}
	if g.own() {
		if roles, err = ownNames(ctx, a.DB, g.ID, people); err != nil {
			return err
		}
	} else if brand, err = brandFaces(ctx, a.DB, []int64{g.BrandID}); err != nil {
		return err
	}
	nameOf := func(id int64) string {
		if n := roles[id].Nick; n != "" {
			return n
		}
		return faces[id].Name
	}
	who := func(m *GroupMsg) GroupWho {
		if g.own() {
			f := faces[m.customerID]
			return GroupWho{Kind: "customer", Handle: f.Handle, Name: nameOf(m.customerID), Avatar: f.Avatar, Role: roles[m.customerID].Role}
		}
		if m.Who.Kind == "staff" {
			name := brand[g.BrandID].Name
			if m.Who.Name != "" {
				name += " · " + m.Who.Name
			}
			return GroupWho{Kind: "staff", Name: name, Owner: m.Who.Owner}
		}
		f := faces[m.customerID]
		w := GroupWho{Kind: "customer", Handle: f.Handle, Name: f.Name, Avatar: f.Avatar}
		if r.staffSide() {
			w.CustomerID = m.customerID
		}
		return w
	}
	viewer := CardViewer{Kind: "customer", CustomerID: r.CustomerID}
	if r.BranchID != 0 {
		viewer = CardViewer{Kind: "store", BranchID: r.BranchID}
	} else if r.Platform {
		viewer = CardViewer{Kind: "platform"}
	}
	stickerViews := map[int64]StickerView{}
	if len(stickers) > 0 {
		side := StickerSide{Kind: "customer", CustomerID: r.CustomerID, Lang: r.Lang}
		if r.BranchID != 0 {
			side = StickerSide{Kind: "store", BranchID: r.BranchID, Lang: r.Lang}
		} else if r.Platform {
			side = StickerSide{Kind: "platform", Lang: r.Lang}
		}
		if stickerViews, err = a.stickerViews(ctx, side, uniqIDs(stickers)); err != nil {
			return err
		}
	}
	perkViews, err := a.perkViews(ctx, r, perks)
	if err != nil {
		return err
	}
	views := map[string]CardView{}
	if len(refs) > 0 {
		vs, err := a.cardViewsAll(ctx, viewer, refs, r.Lang)
		if err != nil {
			return err
		}
		for _, v := range vs {
			views[fmt.Sprintf("%s:%d:%d", v.K, v.ID, v.B)] = v
		}
	}
	reacts, err := groupReacts(ctx, a.DB, r, ms)
	if err != nil {
		return err
	}
	picked, err := pickedOf(ctx, a.DB, ms)
	if err != nil {
		return err
	}
	// the reader's own videos that the model would not let out (先看画面)
	held, err := heldGroupVideos(ctx, a.DB, r, ms)
	if err != nil {
		return err
	}
	for _, m := range ms {
		m.Who = who(m)
		m.Reacts = reacts[m.ID]
		m.Mine = r.CustomerID != 0 && m.customerID == r.CustomerID
		if !m.Mine {
			// new only to the message's writer (docs/READ_RECEIPT_DESIGN.md §9)
			for i := range m.Reacts {
				m.Reacts[i].New = 0
			}
		}
		if !m.Mine && !r.staffSide() {
			m.ClientID = ""
		}
		if !r.staffSide() {
			m.Reports = 0
		}
		if m.Status == "removed" || m.Status == "deleted" {
			if m.DeletedBy == "" {
				m.DeletedBy = "platform"
			}
			m.Kind, m.Body, m.Image, m.Cards, m.Reply, m.Mentions, m.Reacts = "deleted", "", "", nil, nil, nil, nil
			m.AtAll = false
			continue
		}
		// reported by enough of an own group: the others read that it waits
		// for the platform, in its place (USER_GROUP_DESIGN ZQ23)
		if m.Status == "folded" && g.own() && !m.Mine && !r.staffSide() {
			m.Kind, m.Body, m.Image, m.Cards, m.Reply, m.Mentions, m.Reacts = "deleted", "", "", nil, nil, nil, nil
			m.DeletedBy, m.AtAll, m.Sticker = "reported", false, nil
			continue
		}
		if l := sys[m.ID]; l != nil {
			m.Sys, m.Body, m.Reacts = &GroupSys{Type: l.Type, Text: l.Text}, "", nil
			if l.By != 0 {
				m.Sys.By = nameOf(l.By)
			}
			if l.Who != 0 {
				m.Sys.Who = nameOf(l.Who)
			}
			continue
		}
		if m.AtAll && !m.Mine {
			m.AtMe = true
		}
		m.Picked = picked[m.ID] && !m.Recalled
		if m.Image != "" {
			m.Image = groupImagePath + m.Image
		}
		if m.Kind == "voice" {
			m.Voice = groupVoiceOf(m.voice, m.voiceSec)
		}
		if m.Kind == "video" {
			m.Video = groupVideoOf(m.video, m.videoInfo, held[m.ID])
		}
		if m.Kind == "poll" {
			if p := polls[m.ID]; p != nil {
				keeper := roles[r.CustomerID].Role == "owner" || roles[r.CustomerID].Role == "admin"
				m.Poll = p.view(m.Body, r, keeper, views, func(id int64) OwnPollVoter {
					f := faces[id]
					return OwnPollVoter{Handle: f.Handle, Name: nameOf(id), Avatar: f.Avatar}
				})
			}
			m.Body = ""
		}
		if m.Kind == "gorder" {
			m.GOrder, m.Body = gorders[m.ID], ""
		}
		if !r.staffSide() {
			m.Offer = false
		}
		if m.perkID != 0 {
			m.Perk = perkViews[m.perkID]
		}
		if m.Kind == "sticker" {
			id, _ := strconv.ParseInt(m.Body, 10, 64)
			if v, ok := stickerViews[id]; ok {
				m.Sticker = &v
			} else {
				m.Sticker = &StickerView{ID: id, Kind: "static", Gone: true}
			}
		}
		for _, c := range m.cardRefs {
			if v, ok := views[fmt.Sprintf("%s:%d:%d", c.K, c.ID, c.B)]; ok {
				m.Cards = append(m.Cards, v)
			}
		}
		for _, id := range m.mentionIDs {
			m.Mentions = append(m.Mentions, nameOf(id))
			if id == r.CustomerID {
				m.AtMe = true
			}
		}
		if q, ok := quoted[m.replyID]; ok {
			qt := &GroupQuote{Seq: q.Seq, Name: who(q).Name, Kind: q.Kind, Text: cutText(pollLast(q.Kind, q.Body), 60)}
			if q.Kind == "sticker" {
				qt.Text = ""
			}
			if q.Status == "removed" || q.Status == "deleted" || (q.Status != "published" && !r.staffSide() && q.customerID != r.CustomerID) {
				qt.Kind, qt.Text = "deleted", ""
			}
			if q.customerID != 0 && hidden[q.customerID] {
				qt.Name, qt.Kind, qt.Text = "", "deleted", ""
			}
			m.Reply = qt
			// an answer to the reader's words: the store's in its group, anyone's in an own group
			if q.customerID == r.CustomerID && r.CustomerID != 0 && (m.Who.Kind == "staff" || g.own() && !m.Mine) {
				m.AtMe = true
			}
		}
	}
	return nil
}

// ---- a member ----

type groupMember struct {
	JoinedAt     time.Time
	LeftAt       *time.Time
	LeftHow      string
	MutedUntil   *time.Time
	ReadSeq      int64
	AlertSeq     int64
	Notify       bool
	LastSpokeAt  *time.Time
	NoticeSeenAt *time.Time
	// in a group customers made
	Role       string // member, admin, owner
	NotifyMode string // "", all, mention, off
	Nick       string
	InvitedBy  int64
	// MeetupUntil: in a meetup's group before signing up, let go then (HZ81)
	MeetupUntil *time.Time
}

// admin: the owner or an admin of an own group.
func (m *groupMember) admin() bool { return m.in() && (m.Role == "owner" || m.Role == "admin") }

// loadMember is the customer's row in the group; nil when they never joined.
func loadMember(ctx context.Context, q Querier, groupID, customerID int64) (*groupMember, error) {
	var m groupMember
	err := q.QueryRow(ctx, `SELECT joined_at, left_at, left_how, muted_until, read_seq, alert_seq, notify, last_spoke_at, notice_seen_at,
			role, notify_mode, nick, coalesce(invited_by, 0), meetup_until
		FROM chat_group_members WHERE group_id=$1 AND customer_id=$2`, groupID, customerID).
		Scan(&m.JoinedAt, &m.LeftAt, &m.LeftHow, &m.MutedUntil, &m.ReadSeq, &m.AlertSeq, &m.Notify, &m.LastSpokeAt, &m.NoticeSeenAt,
			&m.Role, &m.NotifyMode, &m.Nick, &m.InvitedBy, &m.MeetupUntil)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if m.MutedUntil != nil && !m.MutedUntil.After(time.Now()) {
		m.MutedUntil = nil
	}
	return &m, nil
}

func (m *groupMember) in() bool { return m != nil && m.LeftAt == nil }

// GroupMe is the reader's place in a group (§8.1): whether they can speak
// now and, when not, why.
type GroupMe struct {
	Member   bool       `json:"member"`
	CanSend  bool       `json:"can_send"`
	Why      string     `json:"why,omitempty"`
	Until    *time.Time `json:"until,omitempty"`
	SlowSecs int        `json:"slow_secs"`
	WaitSecs int        `json:"wait_secs"`
	// Gate: what they say once before their first words (age, rules), as in the community
	Gate     []string   `json:"gate,omitempty"`
	Nickname string     `json:"nickname"`
	Notify   bool       `json:"notify"`
	JoinedAt *time.Time `json:"joined_at,omitempty"`
	LeftHow  string     `json:"left_how,omitempty"`
	ReadSeq  int64      `json:"read_seq"`
}

// speakState says why a member may not speak now, "" when they may (§12.1 step 1).
func (a *App) speakState(ctx context.Context, q Querier, g *chatGroup, m *groupMember, customerID int64, w *writerState) (string, *time.Time, error) {
	if !g.active() {
		return "dissolved", nil, nil
	}
	if !m.in() {
		return "left", nil, nil
	}
	country, err := groupCountryOf(ctx, q, g.Country)
	if err != nil {
		return "", nil, err
	}
	switch {
	case country.Mode == "closed":
		return "country_closed", nil, nil
	case country.Mode == "staff":
		return "country_staff", nil, nil
	case g.PlatformStaffOnly:
		return "platform", nil, nil
	case g.Speak == "staff":
		return "staff", nil, nil
	}
	if country.LocalOnly {
		var phone string
		if err := q.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&phone); err != nil {
			return "", nil, err
		}
		if !phoneIn(phone, country.CountryCode) {
			return "local_only", nil, nil
		}
	}
	switch {
	case w.off:
		return "community_off", nil, nil
	case w.muted != nil:
		return "community_muted", w.muted, nil
	case g.allMuted():
		return "all_muted", g.MutedUntil, nil
	case m.MutedUntil != nil:
		return "muted", m.MutedUntil, nil
	}
	if g.Speak == "ordered" {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE customer_id=$1 AND brand_id=$2
			AND fulfillment_status IN ('delivered', 'picked_up'))`, customerID, g.BrandID).Scan(&ok); err != nil {
			return "", nil, err
		}
		if !ok {
			return "need_order", nil, nil
		}
	}
	return "", nil, nil
}

func errCantSpeak(why string, until *time.Time) *Error {
	e := Err(http.StatusForbidden, "GROUP_CANT_SPEAK", "you cannot speak in this group now")
	d := map[string]any{"why": why}
	if until != nil {
		if until.Year() >= 9000 {
			d["forever"] = true
		} else {
			d["until"] = until
		}
	}
	e.Details = d
	return e
}

// ---- reading ----

// GroupNote is the notice or the welcome: words with a card or two.
type GroupNote struct {
	Text  string     `json:"text"`
	Cards []CardView `json:"cards"`
	At    *time.Time `json:"at,omitempty"`
}

// GroupView is the group's page for a customer (§8.1).
type GroupView struct {
	Group    GroupFace  `json:"group"`
	Code     string     `json:"code"`
	Notice   *GroupNote `json:"notice,omitempty"`
	Welcome  *GroupNote `json:"welcome,omitempty"`
	Me       GroupMe    `json:"me"`
	Messages []GroupMsg `json:"messages"`
	// More: older messages can still be read; Gone: messages taken away lately
	More bool    `json:"more"`
	Gone []int64 `json:"gone"`
	// Folded: of an own group, those of Gone that wait for the platform (ZQ23)
	Folded      []int64    `json:"folded,omitempty"`
	Hidden      []GroupWho `json:"hidden"`
	HistoryDays int        `json:"history_days"`
	Slug        string     `json:"slug"`
	// State changes with everything on the page but its messages: the group's
	// settings and the customer's place in it (GroupNews)
	State string `json:"state"`
	// Changed: messages the page has that were recalled or reacted to since
	// it last read; Now: the page's next "since" (GroupChanged)
	Changed []GroupMsg `json:"changed,omitempty"`
	Now     int64      `json:"now"`
	// Gift is the joining gift the customer got from the brand (§10.1), shown with the welcome
	Gift *GiftGot `json:"gift,omitempty"`
	// JoinGift is the brand's joining gift as a friend who has had none gets
	// it now: the member's QR card says so (§7.6)
	JoinGift *GiftOffer `json:"join_gift,omitempty"`
	// HomeNew: the group's home has 动态 the member has not seen, a dot on
	// the group's picture (docs/PROFILE_MOMENTS_DESIGN.md §7.9)
	HomeNew bool `json:"home_new,omitempty"`
	// StoreRead: the store's desk saw up to this message: the member's own
	// up to it are ✓✓ "店员看过" (docs/READ_RECEIPT_DESIGN.md §7)
	StoreRead int64 `json:"store_read"`
	// Own: the rest of a group customers made (owngroups.go)
	Own *OwnGroupInfo `json:"own,omitempty"`
	// Meetup: a store's group of its meetup, for now (MEETUP_GROUP_DESIGN
	// HZ89): what a customer meetup's group has under Own
	Meetup *OwnMeetupInfo `json:"meetup,omitempty"`
	// Video: this server makes videos, so "视频" is in the "+" (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
	Video bool `json:"video,omitempty"`
}

// GroupNews is what a member's page fetches on each hint (§17.6): the new
// messages, those taken away, and the State; when the State is not the one
// the page has, the page reads the whole group again. Five hundred members
// fetch on every message, so this reads the little it must.
type GroupNews struct {
	Messages []GroupMsg `json:"messages"`
	Gone     []int64    `json:"gone"`
	Folded   []int64    `json:"folded,omitempty"`
	State    string     `json:"state"`
	Changed  []GroupMsg `json:"changed,omitempty"`
	Now      int64      `json:"now"`
	// StoreRead: as GroupView's
	StoreRead int64 `json:"store_read"`
}

// groupState is the stamp of a group's settings and a member's place in it;
// the member count and the last message are left out, as they change with
// every join and every message.
func groupState(ctx context.Context, q Querier, groupID, customerID int64) (string, error) {
	var st string
	// the platform's rules of the store's country too: a page open when they
	// change reads itself again (review 5b80f72 B21-5)
	// and of a group customers made: its settings, who owns it, the member's
	// role, and for its owner and admins how many wait to come in
	err := q.QueryRow(ctx, `SELECT md5(concat_ws('|', g.name, g.intro, g.notice, g.notice_cards::text, g.notice_at, g.speak, g.slow_secs,
			g.muted_until, g.status, g.platform_staff_only, g.offers_paused_until, m.left_at, m.left_how, m.muted_until, m.notify,
			gc.mode, gc.local_only, gc.own_mode, g.avatar, g.join_approval, g.members_hidden, g.new_see_days, g.invite_by_members,
			g.link_days, g.link_max, g.owner_id, g.transfer_to, m.role, m.notify_mode, m.nick, m.meetup_until, g.meetup_state,
			CASE WHEN m.role <> 'member' THEN (SELECT count(*) FROM group_join_requests r WHERE r.group_id = g.id AND r.status = 'pending') END,
			CASE WHEN g.kind = 'own' THEN (SELECT string_agg(x.customer_id::text, ',' ORDER BY x.customer_id) FROM chat_group_members x
				WHERE x.group_id = g.id AND x.left_at IS NULL AND x.role = 'admin') END))
		FROM chat_groups g JOIN chat_group_members m ON m.group_id = g.id AND m.customer_id = $2
			LEFT JOIN branches b ON b.id = g.branch_id LEFT JOIN group_countries gc ON gc.country_code = coalesce(b.country_code, g.country_code)
		WHERE g.id = $1`, groupID, customerID).Scan(&st)
	if isNoRows(err) {
		return "", errNotMember
	}
	return st, err
}

// goneSince lists the messages up to a seq that were taken away in the last
// two hours, for a page to take them off: deleted, removed, and folded ones
// but the customer's own.
func goneSince(ctx context.Context, q Querier, groupID, after, customerID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT seq FROM chat_group_messages WHERE group_id=$1 AND seq <= $2
		AND gone_at > now() - interval '2 hours' AND (status IN ('removed', 'deleted') AND (NOT never_out OR customer_id = $3) OR (status = 'folded' AND customer_id IS DISTINCT FROM $3))`,
		groupID, after, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// GroupNews answers a member's page after a hint: three or four reads where
// the whole page takes a dozen.
func (a *App) GroupNews(ctx context.Context, customerID, groupID, after int64, lang string) (*GroupNews, error) {
	st, err := groupState(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	out := &GroupNews{Messages: []GroupMsg{}, Gone: []int64{}, State: st}
	// one who left, was removed or banned reads nothing new: the state tells
	// the page to show "join again", as GroupOf does (review 58fcf7d H3)
	if m, err := loadMember(ctx, a.DB, groupID, customerID); err != nil {
		return nil, err
	} else if !m.in() {
		return out, nil
	}
	g, err := anyGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	out.StoreRead = g.StoreReadSeq
	days, err := a.historyDays(ctx, g)
	if err != nil {
		return nil, err
	}
	sees := customerSees(days)
	if g.own() {
		sees = ownSees(days)
	}
	ms, err := a.queryGroupMsgs(ctx, a.DB, sees+` AND m.seq > $3 ORDER BY m.seq LIMIT `+fmt.Sprint(groupNewMax),
		groupID, customerID, after)
	if err != nil {
		return nil, err
	}
	if out.Gone, err = goneSince(ctx, a.DB, groupID, after, customerID); err != nil {
		return nil, err
	}
	if g.own() {
		if out.Folded, err = foldedSince(ctx, a.DB, groupID, after, customerID); err != nil {
			return nil, err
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

func (a *App) groupNote(ctx context.Context, v CardViewer, text string, refs []CardRef, at *time.Time, lang string) (*GroupNote, error) {
	if strings.TrimSpace(text) == "" && len(refs) == 0 {
		return nil, nil
	}
	n := &GroupNote{Text: text, Cards: []CardView{}, At: at}
	if len(refs) > 0 {
		vs, err := a.cardViewsAll(ctx, v, refs, lang)
		if err != nil {
			return nil, err
		}
		n.Cards = vs
	}
	return n, nil
}

// groupCode is the group's own code.
func groupCode(ctx context.Context, q Querier, groupID int64) (string, error) {
	var code string
	err := q.QueryRow(ctx, `SELECT code FROM group_codes WHERE group_id=$1`, groupID).Scan(&code)
	if isNoRows(err) {
		return "", nil
	}
	return code, err
}

// customerSees is the condition on m (and $1 the group, $2 the customer)
// for what a member reads: from a few days before they joined (Q14), not
// what the platform looks at or folded unless it is theirs, nor what never
// was out (never_out: deleted or taken down while it was held, it leaves no
// line that says so, review bea0966 B49-7), nobody they hid.
func customerSees(days int) string {
	return fmt.Sprintf(`m.group_id = $1 AND m.created_at >= (SELECT joined_at FROM chat_group_members WHERE group_id=$1 AND customer_id=$2) - interval '%d days'
		AND (m.status IN ('published', 'removed', 'deleted') AND NOT m.never_out OR m.customer_id = $2)
		AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = $1 AND h.customer_id = $2 AND h.hidden_id = m.customer_id)`, days)
}

// ownSees is customerSees for a group customers made: what was reported by
// enough people stays in its place, as a line that says so (ZQ23).
func ownSees(days int) string {
	return strings.Replace(customerSees(days), `('published', 'removed', 'deleted')`, `('published', 'removed', 'deleted', 'folded')`, 1)
}

// foldedSince lists the messages of others up to a seq that were folded in
// the last two hours: an own group's page puts the line in their place.
func foldedSince(ctx context.Context, q Querier, groupID, after, customerID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT seq FROM chat_group_messages WHERE group_id=$1 AND seq <= $2
		AND gone_at > now() - interval '2 hours' AND status = 'folded' AND customer_id IS DISTINCT FROM $3`, groupID, after, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// GroupOf is a customer's page of a group: after gives the messages after a
// seq, before older ones, neither the newest page.
func (a *App) GroupOf(ctx context.Context, customerID, groupID, after, before int64, lang string) (*GroupView, error) {
	g, err := anyGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	if g.own() {
		return a.ownGroupOf(ctx, g, customerID, after, before, lang)
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errNotMember
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	faces, err := a.groupFaces(ctx, a.DB, []*chatGroup{g})
	if err != nil {
		return nil, err
	}
	out := &GroupView{Group: faces[0], Messages: []GroupMsg{}, Gone: []int64{}, Hidden: []GroupWho{}, HistoryDays: rules.HistoryDays,
		Slug: faces[0].Brand.Slug, StoreRead: g.StoreReadSeq}
	_, out.Video = a.ChatMediaOn()
	if out.State, err = groupState(ctx, a.DB, groupID, customerID); err != nil {
		return nil, err
	}
	if out.Code, err = groupCode(ctx, a.DB, groupID); err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	out.Me = GroupMe{Member: m.in(), SlowSecs: g.SlowSecs, Nickname: w.nickname, Notify: m.Notify, ReadSeq: m.ReadSeq, LeftHow: m.LeftHow}
	if !w.ageOK {
		out.Me.Gate = append(out.Me.Gate, "age")
	}
	if !w.rulesOK {
		out.Me.Gate = append(out.Me.Gate, "rules")
	}
	why, until, err := a.speakState(ctx, a.DB, g, m, customerID, w)
	if err != nil {
		return nil, err
	}
	out.Me.CanSend, out.Me.Why, out.Me.Until = why == "", why, until
	if why == "" && g.SlowSecs > 0 && m.LastSpokeAt != nil {
		if left := time.Duration(g.SlowSecs)*time.Second - time.Since(*m.LastSpokeAt); left > 0 {
			out.Me.WaitSecs = int(left.Seconds() + 0.999)
		}
	}
	if !m.in() {
		return out, nil // left: the page offers to join again
	}
	joined := m.JoinedAt
	out.Me.JoinedAt = &joined
	viewer := CardViewer{Kind: "customer", CustomerID: customerID}
	if out.Notice, err = a.groupNote(ctx, viewer, g.Notice, g.NoticeCards, g.NoticeAt, lang); err != nil {
		return nil, err
	}
	if out.Welcome, err = a.groupNote(ctx, viewer, g.Welcome, g.WelcomeCards, &joined, lang); err != nil {
		return nil, err
	}
	if g.MeetupID != 0 {
		// the meetup's: no gift of the brand's with it, none to pass on (HZ89)
		if g.meetupLive() {
			if out.Meetup, err = a.ownMeetupInfo(ctx, g, customerID); err != nil {
				return nil, err
			}
		}
	} else {
		if out.Gift, err = giftGot(ctx, a.DB, g.BrandID, customerID); err != nil {
			return nil, err
		}
		if out.JoinGift, err = giftOffer(ctx, a.DB, g.BrandID, 0); err != nil {
			return nil, err
		}
	}
	if after == 0 && before == 0 {
		if out.HomeNew, err = homeNew(ctx, a.DB, g, customerID); err != nil {
			return nil, err
		}
	}
	sees := customerSees(rules.HistoryDays)
	var ms []*GroupMsg
	switch {
	case after > 0:
		ms, err = a.queryGroupMsgs(ctx, a.DB, sees+` AND m.seq > $3 ORDER BY m.seq LIMIT `+fmt.Sprint(groupNewMax), groupID, customerID, after)
		if err != nil {
			return nil, err
		}
		if out.Gone, err = goneSince(ctx, a.DB, groupID, after, customerID); err != nil {
			return nil, err
		}
	default:
		cond := sees
		args := []any{groupID, customerID}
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
		if before == 0 {
			if _, err := a.DB.Exec(ctx, `UPDATE chat_group_members SET notice_seen_at=now(), rush_at=NULL WHERE group_id=$1 AND customer_id=$2`,
				groupID, customerID); err != nil {
				return nil, err
			}
		}
		// the people the customer hides, to show them again
		rows, err := a.DB.Query(ctx, `SELECT hidden_id FROM chat_group_hides WHERE group_id=$1 AND customer_id=$2`, groupID, customerID)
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

// ReadGroup notes what the customer has seen.
func (a *App) ReadGroup(ctx context.Context, customerID, groupID, seq int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE chat_group_members m SET read_seq = greatest(m.read_seq, least($3, g.last_seq))
		FROM chat_groups g WHERE g.id = m.group_id AND m.group_id=$1 AND m.customer_id=$2 AND m.left_at IS NULL`, groupID, customerID, seq)
	return err
}

// ---- sending ----

// GroupSendIn is a message to a group.
type GroupSendIn struct {
	Kind  string `json:"kind"` // text, image, cards
	Body  string `json:"body"`
	Image string `json:"image"` // the token of a picture uploaded for this group
	// Voice: the token of a voice message recorded for this group (one customers made)
	Voice string    `json:"voice"`
	Cards []CardRef `json:"cards"`
	// Poll: the poll a member of a group customers made starts (kind poll)
	Poll *OwnPollIn `json:"poll"`
	// GOrder: the group order a member of a group customers made starts (kind gorder)
	GOrder *GOrderIn `json:"gorder"`
	// ReplyTo is the seq of the message answered
	ReplyTo int64 `json:"reply_to"`
	// AtStore: a customer @-ing the store; Mentions: the customers the staff @
	AtStore  bool    `json:"at_store"`
	Mentions []int64 `json:"mentions"`
	ClientID string  `json:"client_id"`
	Lang     string  `json:"lang"`
	// in a group customers made: At, the members @-ed, by their pages'
	// numbers; AtAll, everyone (its owner and admins only)
	At    []string `json:"at"`
	AtAll bool     `json:"at_all"`
	// video: a video the server sends for its sender (videos_group.go); a
	// page never sends one itself
	video *groupVideoSend
	// ask: the request to pay an order that goes as a card (pay_asks_chat.go);
	// SendPayAsk sends it, never a page by the card's number
	ask *payAskPost
}

func (in *GroupSendIn) clean() error {
	in.Body = strings.TrimSpace(in.Body)
	if utf8.RuneCountInString(in.Body) > groupTextMax {
		return ErrValidation(fmt.Sprintf("a message is at most %d characters", groupTextMax))
	}
	if len(in.ClientID) > 64 {
		return ErrValidation("client id too long")
	}
	switch in.Kind {
	case "text":
		if in.Body == "" {
			return ErrValidation("write something")
		}
		in.Image, in.Cards = "", nil
	case "sticker":
		if id, err := strconv.ParseInt(in.Body, 10, 64); err != nil || id <= 0 {
			return ErrValidation("unreadable sticker")
		}
		in.Image, in.Cards = "", nil
	case "image":
		if in.Image == "" {
			return ErrValidation("no picture")
		}
		in.Cards = nil
	case "voice":
		if in.Voice == "" {
			return ErrValidation("no recording")
		}
		in.Body, in.Image, in.Cards = "", "", nil
	case "video":
		if in.video == nil {
			return ErrValidation("unknown kind")
		}
		in.Body, in.Image, in.Cards, in.Voice = "", "", nil, ""
	case "cards":
		refs, err := readCards(in.Cards)
		if err != nil {
			return err
		}
		in.Cards, in.Image = refs, ""
		if utf8.RuneCountInString(in.Body) > cardNoteMax {
			return ErrValidation("the words with the cards are too long")
		}
	case "poll":
		if err := in.Poll.clean(); err != nil {
			return err
		}
		// a poll answers nothing and @-s nobody; its words are made when it is kept
		in.Body, in.Image, in.Cards = "", "", nil
		in.ReplyTo, in.At, in.AtAll = 0, nil, false
	case "gorder":
		if err := in.GOrder.clean(); err != nil {
			return err
		}
		// like a poll: it answers nothing, @-s nobody, and its words are made when it is kept
		in.Body, in.Image, in.Cards = "", "", nil
		in.ReplyTo, in.At, in.AtAll = 0, nil, false
	default:
		return ErrValidation("unknown kind")
	}
	if in.Kind != "voice" {
		in.Voice = ""
	}
	if in.Kind != "poll" {
		in.Poll = nil
	}
	if in.Kind != "gorder" {
		in.GOrder = nil
	}
	if len(in.Lang) > 12 {
		in.Lang = ""
	}
	return nil
}

// normHash: the same words again, without keeping a plain fingerprint of
// them next to the sealed words (keyed, so it cannot be guessed back).
func (a *App) normHash(s string) string {
	n := normText(s)
	if n == "" {
		return ""
	}
	return a.derive("group-words:", []byte(n))
}

// groupCardsOK checks the cards of a message: a customer only the brand's
// goods, the staff what the brand sells and its offers (§6.4).
func (a *App) groupCardsOK(ctx context.Context, q Querier, g *chatGroup, sender string, customerID int64, refs []CardRef) ([]CardRef, error) {
	var isMain bool
	if err := q.QueryRow(ctx, `SELECT is_main FROM brands WHERE id=$1`, g.BrandID).Scan(&isMain); err != nil {
		return nil, err
	}
	for i := range refs {
		r := &refs[i]
		if r.K == "order" || r.K == "mycoupon" || r.K == "loc" || r.K == "pcoupon" {
			return nil, errCardNotHere
		}
		if sender == "customer" && r.K != "item" && r.K != "news" {
			return nil, errCardNotHere
		}
		if r.K == "news" {
			// a member passing the news on (docs/NEWS_DESIGN.md §5.5), where the owner lets them;
			// never the store's, so not in a notice or welcome of a group not made yet (B21-14)
			if sender != "customer" {
				return nil, errGroupNoNews
			}
			var on bool
			if err := q.QueryRow(ctx, `SELECT news_on FROM chat_groups WHERE id=$1`, g.ID).Scan(&on); err != nil {
				return nil, err
			}
			if !on || sender != "customer" {
				return nil, errGroupNoNews
			}
		}
		if r.K == "item" || r.K == "store" {
			if r.B == 0 && !isMain || r.B != 0 && r.B != g.BrandID {
				return nil, errCardNotHere
			}
		}
	}
	scope := cardScope{Sender: "store", BranchID: g.BranchID}
	if sender == "customer" {
		scope = cardScope{Sender: "customer", BranchID: g.BranchID, CustomerID: customerID}
	}
	if err := a.checkCards(ctx, q, scope, refs); err != nil {
		return nil, err
	}
	stored, _, _ := a.cardsStored(ctx, cardsBody(refs))
	return cardsOfBody(stored), nil
}

// groupDayLeft refuses one more message of a member in a store's group once
// they said a day's worth there.
func groupDayLeft(ctx context.Context, q Querier, rules GroupRules, crules CommunityRules, groupID, customerID int64, w *writerState) error {
	limit := rules.CustomerDay
	if w.level(crules) != "normal" {
		limit = min(limit, rules.LimitedDay)
	}
	var today int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND customer_id=$2
		AND created_at > now() - interval '1 day'`, groupID, customerID).Scan(&today); err != nil {
		return err
	}
	if today >= limit {
		return errDailyLimit("group_messages", limit)
	}
	return nil
}

// groupReplyTo finds the message answered: one that is still there, and that
// the member answering (0: the store) reads: what is quoted of it is shown to
// them, so not one from before what they see (sees: customerSees, ownSees;
// ZQ13), nor a grey line, which nobody wrote.
func groupReplyTo(ctx context.Context, q Querier, groupID, customerID, seq int64, sees string) (id, author int64, err error) {
	if seq <= 0 {
		return 0, 0, nil
	}
	args := []any{groupID, customerID, seq}
	if customerID == 0 {
		sees = `m.group_id = $1 AND $2::bigint = 0`
	}
	err = q.QueryRow(ctx, `SELECT m.id, coalesce(m.customer_id, 0) FROM chat_group_messages m
		WHERE `+sees+` AND m.seq = $3 AND m.status IN ('published', 'folded') AND m.kind <> 'sys'`, args...).Scan(&id, &author)
	if isNoRows(err) {
		return 0, 0, ErrValidation("the message answered is gone")
	}
	return id, author, err
}

// putGroupMsg writes a message and moves the group on.
type groupMsgRow struct {
	GroupID            int64
	Author             string
	CustomerID, UserID int64
	StaffName          string
	StaffOwner         bool
	In                 *GroupSendIn
	Cards              []CardRef
	ReplyID            int64
	Mentions           []int64
	Status             string
	Hash               string
	// LastKind and LastText: what the lists show of a sticker or a perk
	LastKind, LastText string
	// PerkID: the perk of a perk's message; Offer: an offer of the store's (§11.1)
	PerkID int64
	Offer  bool
	// PostID: the store's post a line of kind post says came out
	PostID int64
	// AtAll: everyone is @-ed; Quiet: a grey line, which the lists do not show as the last message
	AtAll, Quiet bool
}

func (a *App) putGroupMsg(ctx context.Context, tx pgx.Tx, r groupMsgRow) (id, seq int64, err error) {
	lastKind, lastText := r.In.Kind, cutText(r.In.Body, 80)
	if r.LastKind != "" {
		lastKind, lastText = r.LastKind, r.LastText
	}
	// a text's words and the lists' preview of them are kept sealed (chat_seal.go)
	if id, err = nextID(ctx, tx, "chat_group_messages"); err != nil {
		return 0, 0, err
	}
	body, sealed, err := a.keptWords(ctx, "chat_group_messages", id, r.In.Kind, r.In.Body)
	if err != nil {
		return 0, 0, err
	}
	lastText, lastSealed, err := a.keptLast(ctx, "chat_groups", r.GroupID, lastKind, lastText)
	if err != nil {
		return 0, 0, err
	}
	setLast := `, last_at=now(), last_kind=$2, last_text=$3, last_sealed=$4, last_msg_seq = last_seq + 1`
	if r.Status != "published" || r.Quiet {
		setLast = ``
	}
	q := `UPDATE chat_groups SET last_seq = last_seq + 1` + setLast + ` WHERE id=$1 RETURNING last_seq`
	args := []any{r.GroupID}
	if setLast != "" {
		args = append(args, lastKind, lastText, lastSealed)
	}
	if err := tx.QueryRow(ctx, q, args...).Scan(&seq); err != nil {
		return 0, 0, err
	}
	cards := r.Cards
	if cards == nil {
		cards = []CardRef{}
	}
	cb, _ := json.Marshal(cards)
	mentions := r.Mentions
	if mentions == nil {
		mentions = []int64{}
	}
	video := ""
	if r.In.video != nil {
		video = r.In.video.token
	}
	_, err = tx.Exec(ctx, `INSERT INTO chat_group_messages (id, group_id, seq, author, customer_id, user_id, staff_name, staff_owner, kind, body,
			image, cards, reply_to, mentions, at_store, norm_hash, lang, client_id, status, never_out, perk_id, offer, sealed, has_link, post_id, at_all, voice, video)
		VALUES ($21,$1,$2,$3,nullif($4,0),nullif($5,0),$6,$7,$8,$9,$10,$11,nullif($12,0),$13,$14,$15,$16,$17,$18,$18='pending',nullif($19,0),$20,$22,$23,nullif($24,0),$25,$26,$27)`,
		r.GroupID, seq, r.Author, r.CustomerID, r.UserID, r.StaffName, r.StaffOwner, r.In.Kind, body, r.In.Image, cb, r.ReplyID,
		mentions, r.In.AtStore, r.Hash, r.In.Lang, r.In.ClientID, r.Status, r.PerkID, r.Offer, id, sealed, r.In.Kind == "text" && hasLink(r.In.Body), r.PostID, r.AtAll, r.In.Voice,
		video)
	return id, seq, err
}

// groupAlertJob tells someone not looking that a message wants them (§15):
// the store about an @, a customer about an @ or an answer, or the members
// who asked for every message.
type groupAlertJob struct {
	GroupID    int64  `json:"group_id"`
	To         string `json:"to"` // store, customer, notify
	CustomerID int64  `json:"customer_id,omitempty"`
	Seq        int64  `json:"seq"`
	// Author: who wrote, so they are not told of their own message
	Author int64 `json:"author,omitempty"`
}

// notHidden is the condition on a member m that they did not hide who wrote
// (author, an argument: the customer, 0 for the store): what one does not see
// calls nobody to the group.
func notHidden(author string) string {
	return `NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = m.group_id AND h.customer_id = m.customer_id AND h.hidden_id = ` + author + `)`
}

// queueNotify asks the job to tell the members who want every message, when
// any of them are due one.
func queueNotify(ctx context.Context, tx pgx.Tx, groupID, seq, author int64, gapMinutes int) error {
	var due bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members m WHERE m.group_id=$1 AND m.notify AND m.left_at IS NULL
		AND m.customer_id IS DISTINCT FROM $2 AND `+notHidden("$2")+` AND (m.notified_at IS NULL OR m.notified_at < now() - make_interval(mins => $3)))`,
		groupID, author, gapMinutes).Scan(&due); err != nil || !due {
		return err
	}
	return enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "notify", Seq: seq, Author: author}, groupAlertAfter)
}

func groupNotify(ctx context.Context, q Querier, g *chatGroup) error {
	return notify(ctx, q, Event{GroupID: g.ID, GroupBranch: g.BranchID})
}

// GroupSend is a customer's message (§12.1): who may speak, how much, what
// leads off the platform, the word list, the picture's check.
func (a *App) GroupSend(ctx context.Context, customerID, groupID int64, in GroupSendIn) (*GroupMsg, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	if own, err := isOwnGroup(ctx, a.DB, groupID); err != nil {
		return nil, err
	} else if own {
		return a.ownGroupSend(ctx, customerID, groupID, in)
	}
	// a store's group: no member @s another, nor everyone, no voice messages,
	// and its polls are the store's (groups_perks.go)
	in.At, in.AtAll = nil, false
	if in.Kind == "voice" || in.Kind == "poll" || in.Kind == "gorder" {
		return nil, ErrValidation("unknown kind")
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	crules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	var chk *TextCheck
	var stickerKind, stickerText string
	if in.Kind == "sticker" {
		if err := a.checkStickerSend(ctx, "customer", 0, in.Body); err != nil {
			return nil, err
		}
		stickerKind, stickerText = a.stickerStored(ctx, in.Body)
	} else if in.Body != "" {
		if chk, err = a.checkText(ctx, in.Body, false); err != nil {
			return nil, err
		}
		if chk.Contact != "" {
			return nil, errContact(chk.Contact)
		}
		if chk.Block {
			return nil, errBlocked(chk.BlockRule)
		}
	}
	var msgID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		g, err := loadGroup(ctx, tx, groupID, false)
		if err != nil {
			return err
		}
		if in.ClientID != "" {
			err := tx.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND author='customer' AND customer_id=$2 AND client_id=$3`,
				groupID, customerID, in.ClientID).Scan(&msgID)
			if err == nil {
				return nil // sent before: the same message again
			}
			if !isNoRows(err) {
				return err
			}
		}
		m, err := loadMember(ctx, tx, groupID, customerID)
		if err != nil {
			return err
		}
		if !m.in() {
			return errNotMember
		}
		w, err := a.writer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		why, until, err := a.speakState(ctx, tx, g, m, customerID, w)
		if err != nil {
			return err
		}
		if why != "" {
			return errCantSpeak(why, until)
		}
		var need []string
		if !w.ageOK {
			need = append(need, "age")
		}
		if !w.rulesOK {
			need = append(need, "rules")
		}
		if len(need) > 0 {
			return errGate(need...)
		}
		if gap := time.Duration(g.SlowSecs) * time.Second; gap > 0 && m.LastSpokeAt != nil && time.Since(*m.LastSpokeAt) < gap {
			return errTooSoon(gap - time.Since(*m.LastSpokeAt))
		}
		if err := groupDayLeft(ctx, tx, rules, crules, groupID, customerID, w); err != nil {
			return err
		}
		hash := ""
		if in.Body != "" && in.Kind != "sticker" {
			hash = a.normHash(in.Body)
			var again int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE customer_id=$1 AND norm_hash=$2
				AND created_at > now() - interval '1 day'`, customerID, hash).Scan(&again); err != nil {
				return err
			}
			if hash != "" && again >= rules.RepeatMax {
				return Err(http.StatusTooManyRequests, "REPEATED", "you sent the same words several times today")
			}
		}
		status := "published"
		var review, note string
		if in.Kind == "image" {
			var used bool
			err := tx.QueryRow(ctx, `SELECT review, review_note, used FROM chat_group_images WHERE token=$1 AND group_id=$2 AND customer_id=$3 FOR UPDATE`,
				in.Image, groupID, customerID).Scan(&review, &note, &used)
			if isNoRows(err) || err == nil && (used || review == "violation") {
				return ErrValidation("send the picture again")
			}
			if err != nil {
				return err
			}
			if review == "suspect" {
				status = "pending"
			}
		}
		if in.Kind == "video" {
			if err := groupVideoSent(ctx, tx, in.video, customerIM(customerID), groupID); err != nil {
				return err
			}
		}
		var cards []CardRef
		if in.Kind == "cards" {
			if cards, err = a.groupCardsOK(ctx, tx, g, "customer", customerID, in.Cards); err != nil {
				return err
			}
		}
		replyID, _, err := groupReplyTo(ctx, tx, groupID, customerID, in.ReplyTo, customerSees(rules.HistoryDays))
		if err != nil {
			return err
		}
		id, seq, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: groupID, Author: "customer", CustomerID: customerID, In: &in,
			Cards: cards, ReplyID: replyID, Status: status, Hash: hash, LastKind: stickerKind, LastText: stickerText})
		if err != nil {
			return err
		}
		msgID = id
		if len(cards) > 0 && cards[0].K == "news" {
			// the news passed on, counted where it went (docs/NEWS_DESIGN.md §5.5)
			if _, err := a.newsShared(ctx, tx, cards[0].ID, "group", ""); err != nil {
				return err
			}
		}
		if in.Kind == "sticker" {
			if err := noteStickerSent(ctx, tx, StickerSide{Kind: "customer", CustomerID: customerID}, in.Body, time.Now()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET last_spoke_at=now(), read_seq=greatest(read_seq, $3) WHERE group_id=$1 AND customer_id=$2`,
			groupID, customerID, seq); err != nil {
			return err
		}
		if in.Kind == "image" {
			if _, err := tx.Exec(ctx, `UPDATE chat_group_images SET used=true WHERE token=$1`, in.Image); err != nil {
				return err
			}
		}
		if status == "pending" {
			caseID, err := openCase(ctx, tx, caseIn{Kind: "gmsg", ID: id, CustomerID: customerID, BranchID: g.BranchID, Source: "ai", Priority: 2})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET ai_verdict='suspect', ai_reason=$2 WHERE id=$1`, caseID, cutText(note, 300)); err != nil {
				return err
			}
			return nil // the sender alone sees it until the platform decides
		}
		if in.Kind == "video" && in.video.doubt() {
			// out, and the platform looks at it after (先看画面: the model was not sure)
			if err := groupVideoCase(ctx, tx, in.video, id, customerID, g.BranchID); err != nil {
				return err
			}
		} else if chk != nil && chk.Held {
			if _, err := openCase(ctx, tx, caseIn{Kind: "gmsg", ID: id, CustomerID: customerID, BranchID: g.BranchID, Source: "words",
				Priority: 3, Words: chk.Hits}); err != nil {
				return err
			}
		} else if sampled(crules) {
			if _, err := openCase(ctx, tx, caseIn{Kind: "gmsg", ID: id, CustomerID: customerID, BranchID: g.BranchID, Source: "sample", Priority: 3}); err != nil {
				return err
			}
		}
		if in.AtStore {
			if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "store", Seq: seq}, groupAlertAfter); err != nil {
				return err
			}
		}
		if err := queueNotify(ctx, tx, groupID, seq, customerID, rules.NotifyGapMinutes); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
	if err != nil {
		return nil, err
	}
	return a.groupMsgFor(ctx, groupReader{CustomerID: customerID, Lang: in.Lang}, groupID, msgID)
}

// groupMsgFor reads back one message for its reader.
func (a *App) groupMsgFor(ctx context.Context, r groupReader, groupID, id int64) (*GroupMsg, error) {
	g, err := anyGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	ms, err := a.queryGroupMsgs(ctx, a.DB, `m.id=$1 AND m.group_id=$2`, id, groupID)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	if err := a.dressGroupMsgs(ctx, g, r, ms); err != nil {
		return nil, err
	}
	return ms[0], nil
}

// staffName is how a member of staff signs in a group: their name, and whether they own the store.
func staffName(ctx context.Context, q Querier, branchID int64, u *User) (string, bool, error) {
	name := strings.TrimSpace(u.DisplayName)
	if name == "" {
		name = u.Username
	}
	owner := false
	for _, r := range u.Roles {
		if r.BranchID == branchID && r.Role == "owner" {
			owner = true
		}
	}
	return cutText(name, groupStaffNameMax), owner, nil
}

// GroupStaffSend is the store's message (§6.4, §12.1): staff are not slowed
// and their pictures are not read by the model, but what leads off the
// platform and the word list hold for them too.
func (a *App) GroupStaffSend(ctx context.Context, branchID int64, u *User, groupID int64, in GroupSendIn) (*GroupMsg, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	if in.Kind == "voice" || in.Kind == "poll" || in.Kind == "gorder" {
		return nil, ErrValidation("unknown kind")
	}
	in.AtStore = false
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	var stickerKind, stickerText string
	if in.Kind == "sticker" {
		if err := a.checkStickerSend(ctx, "store", branchID, in.Body); err != nil {
			return nil, err
		}
		stickerKind, stickerText = a.stickerStored(ctx, in.Body)
	} else if in.Body != "" {
		chk, err := a.checkText(ctx, in.Body, true)
		if err != nil {
			return nil, err
		}
		if chk.Contact != "" {
			return nil, errContact(chk.Contact)
		}
		if chk.Block {
			return nil, errBlocked(chk.BlockRule)
		}
	}
	var msgID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, groupID, false)
		if err != nil {
			return err
		}
		if !u.MayUseBrand(branchID, g.BrandID) {
			return ErrNotFound
		}
		if !g.active() {
			return errGroupGone
		}
		country, err := groupCountryOf(ctx, tx, g.Country)
		if err != nil {
			return err
		}
		if country.Mode == "closed" {
			return errGroupsOff
		}
		if in.ClientID != "" {
			// one sender's retries wait for each other (B21-11): the second
			// finds the first one's message instead of hitting the index
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('group_staff_send:' || $1::bigint::text || ':' || $2::bigint::text || ':' || $3, 0))`,
				groupID, u.ID, in.ClientID); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND author='staff' AND user_id=$2 AND client_id=$3`,
				groupID, u.ID, in.ClientID).Scan(&msgID)
			if err == nil {
				return nil
			}
			if !isNoRows(err) {
				return err
			}
		}
		var lastMinute int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND author='staff'
			AND created_at > now() - interval '1 minute'`, groupID).Scan(&lastMinute); err != nil {
			return err
		}
		if lastMinute >= rules.StaffMinute {
			return Err(http.StatusTooManyRequests, "TOO_FAST", "too many messages in a minute; wait a little")
		}
		if in.Kind == "image" {
			var used bool
			err := tx.QueryRow(ctx, `SELECT used FROM chat_group_images WHERE token=$1 AND group_id=$2 AND customer_id IS NULL FOR UPDATE`,
				in.Image, groupID).Scan(&used)
			if isNoRows(err) || err == nil && used {
				return ErrValidation("send the picture again")
			}
			if err != nil {
				return err
			}
		}
		if in.Kind == "video" {
			if err := groupVideoSent(ctx, tx, in.video, branchIM(branchID), groupID); err != nil {
				return err
			}
		}
		var cards []CardRef
		if in.Kind == "cards" {
			if cards, err = a.groupCardsOK(ctx, tx, g, "store", 0, in.Cards); err != nil {
				return err
			}
		}
		// an offer counts against the group's day, and none at night (§11.1)
		offer := cardsAreOffer(cards)
		if offer {
			if err := lockGroups(ctx, tx, []int64{groupID}); err != nil {
				return err
			}
			room, err := a.offerRoom(ctx, tx, g, rules, time.Now())
			if err != nil {
				return err
			}
			if room.Why != "" {
				return errNoOffers(room)
			}
		}
		replyID, replyCustomer, err := groupReplyTo(ctx, tx, groupID, 0, in.ReplyTo, "")
		if err != nil {
			return err
		}
		mentions := []int64{}
		if len(in.Mentions) > 0 {
			rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND customer_id = ANY($2) AND left_at IS NULL
				ORDER BY customer_id LIMIT 20`, groupID, in.Mentions)
			if err != nil {
				return err
			}
			if mentions, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
				return err
			}
		}
		name, owner, err := staffName(ctx, tx, branchID, u)
		if err != nil {
			return err
		}
		id, seq, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: groupID, Author: "staff", UserID: u.ID, StaffName: name, StaffOwner: owner,
			In: &in, Cards: cards, ReplyID: replyID, Mentions: mentions, Status: "published", LastKind: stickerKind, LastText: stickerText,
			Offer: offer})
		if err != nil {
			return err
		}
		msgID = id
		if in.Kind == "sticker" {
			if err := noteStickerSent(ctx, tx, StickerSide{Kind: "store", BranchID: branchID}, in.Body, time.Now()); err != nil {
				return err
			}
		}
		// who writes read what came before (READ_RECEIPT_DESIGN §12.1): the
		// message's hint tells the members' pages, their ✓✓ with it
		if _, _, _, err := groupStoreRead(ctx, tx, groupID, seq, u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET store_marked_at=NULL, store_marked_by=NULL WHERE id=$1 AND store_marked_at IS NOT NULL`, groupID); err != nil {
			return err
		}
		if in.Kind == "image" {
			if _, err := tx.Exec(ctx, `UPDATE chat_group_images SET used=true WHERE token=$1`, in.Image); err != nil {
				return err
			}
		}
		told := map[int64]bool{}
		alert := append(slices.Clone(mentions), replyCustomer)
		for _, c := range alert {
			if c == 0 || told[c] {
				continue
			}
			told[c] = true
			tag, err := tx.Exec(ctx, `UPDATE chat_group_members SET alert_seq=$3 WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL`, groupID, c, seq)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "customer", CustomerID: c, Seq: seq}, groupAlertAfter); err != nil {
				return err
			}
		}
		if err := queueNotify(ctx, tx, groupID, seq, 0, rules.NotifyGapMinutes); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{CustomerID: 0, GroupID: g.ID, GroupBranch: g.BranchID}); err != nil {
			return err
		}
		// the customers told about it hear of it wherever they are on the site
		for c := range told {
			if err := notify(ctx, tx, Event{CustomerID: c, Conv: inboxKey(InboxGroup, groupID)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.groupMsgFor(ctx, groupReader{BranchID: branchID, Lang: in.Lang}, groupID, msgID)
}

// runGroupAlert sends the push of a message that is still unread. A push
// never carries what was written.
func (a *App) runGroupAlert(ctx context.Context, j groupAlertJob) error {
	g, err := anyGroup(ctx, a.DB, j.GroupID, false)
	if err == ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	if !g.active() {
		return nil
	}
	if g.own() && j.Seq == 0 {
		// not about a message: someone asks to come in, or is offered the group
		return a.runOwnAlert(ctx, g, j, fmt.Sprintf("grp-%d", g.ID), fmt.Sprintf("/groups/%d", g.ID))
	}
	// a message deleted, taken back or taken down in the wait tells no one (B21-19)
	var status string
	if err := a.DB.QueryRow(ctx, `SELECT status FROM chat_group_messages WHERE group_id=$1 AND seq=$2`, g.ID, j.Seq).Scan(&status); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	if status != "published" {
		return nil
	}
	tag := fmt.Sprintf("grp-%d", g.ID)
	url := fmt.Sprintf("/groups/%d", g.ID)
	if g.own() {
		return a.runOwnAlert(ctx, g, j, tag, url)
	}
	switch j.To {
	case "store":
		if g.StoreReadSeq >= j.Seq {
			return nil
		}
		// whoever works on the group's brand, as the back office has it
		// (ownBrandIDs): an owner whose row still carried the limit of the
		// role they had saw the other brands' groups and was not told of
		// them (review 21f1e0c B09…B12a-11)
		rows, err := a.DB.Query(ctx, `SELECT DISTINCT r.user_id FROM user_branch_roles r JOIN users u ON u.id=r.user_id
			WHERE r.branch_id=$1 AND u.active AND r.role IN ('owner','manager','cashier')
			  AND ((`+ownBrandIDs+`) IS NULL OR $2 = ANY(`+ownBrandIDs+`))
			  AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id=r.user_id)`, g.BranchID, g.BrandID)
		if err != nil {
			return err
		}
		users, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		m := PushMessage{TitleKey: "sys.push.grp.store_title", Body: g.Name, Tag: tag, URL: fmt.Sprintf("/merchant/groups?g=%d", g.ID)}
		for _, u := range users {
			if err := a.sendPush(ctx, pushJob{UserID: u, Message: m}); err != nil {
				log.Printf("groups: reminder to user %d: %v", u, err)
			}
		}
		return nil
	case "customer":
		m, err := loadMember(ctx, a.DB, g.ID, j.CustomerID)
		if err != nil || !m.in() || m.ReadSeq >= j.Seq {
			return err
		}
		return a.pushConv(ctx, j.CustomerID, InboxGroup, g.ID, PushMessage{Title: g.Name, BodyKey: "sys.push.grp.wants_you", Tag: tag, URL: url})
	case "notify":
		rules, err := a.groupRules(ctx)
		if err != nil {
			return err
		}
		rows, err := a.DB.Query(ctx, `UPDATE chat_group_members m SET notified_at=now() WHERE m.group_id=$1 AND m.notify AND m.left_at IS NULL
			AND m.customer_id IS DISTINCT FROM $2 AND `+notHidden("$2")+` AND m.read_seq < $3
			AND (m.notified_at IS NULL OR m.notified_at < now() - make_interval(mins => $4))
			RETURNING m.customer_id`, g.ID, j.Author, j.Seq, rules.NotifyGapMinutes)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, c := range ids {
			if err := a.pushConv(ctx, c, InboxGroup, g.ID, PushMessage{Title: g.Name, BodyKey: "sys.push.grp.new", Tag: tag, URL: url}); err != nil {
				log.Printf("groups: push to customer %d: %v", c, err)
			}
		}
	}
	return nil
}

// ---- pictures ----

// GroupImage is a picture kept for a message, and what the check said.
type GroupImage struct {
	Token  string `json:"token"`
	Review string `json:"review"` // pass, suspect
}

var errImageRefused = Err(http.StatusUnprocessableEntity, "IMAGE_REFUSED", "this picture cannot be sent: it breaks the community rules")

// CustomerGroupImage keeps a customer's picture after the model looked at it
// (§12.1 step 5): one that breaks the rules is refused, one it is unsure of
// waits for the platform.
func (a *App) CustomerGroupImage(ctx context.Context, customerID, groupID int64, up Upload) (*GroupImage, error) {
	if up.Token != "" {
		return nil, errChatFileHere
	}
	if !isJPEG(up.Data, ImageMaxBytes) {
		return nil, ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	g, err := anyGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	if g.own() {
		return a.ownGroupImage(ctx, g, customerID, up, false)
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	why, until, err := a.speakState(ctx, a.DB, g, m, customerID, w)
	if err != nil {
		return nil, err
	}
	if why != "" {
		return nil, errCantSpeak(why, until)
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_images WHERE customer_id=$1 AND created_at > now() - interval '1 hour'`,
		customerID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= rules.ImagesHour {
		return nil, errDailyLimit("group_images", rules.ImagesHour)
	}
	crules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &GroupImage{Token: hex.EncodeToString(randomBytes(16)), Review: "pass"}
	note := ""
	if a.aiReviewOn(crules) {
		v := a.reviewGroupImage(ctx, crules, g, customerID, up.Data)
		switch v.Verdict {
		case "violation":
			e := *errImageRefused
			e.Details = map[string]any{"rule": v.Rule}
			return nil, &e
		case "suspect", "error":
			out.Review, note = "suspect", v.Reason
		}
	}
	// sealed (file_seal.go), once looked at
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return nil, err
	}
	f, err := a.keepChatPicture(ctx, k, "chat", up, 0, "chat_group_images", out.Token)
	if err != nil {
		return nil, err
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_group_images (token, group_id, customer_id, content, object, review, review_note, sealed_key, small, small_object)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, out.Token, groupID, customerID, f.File.Data, f.File.Object, out.Review, note, k.id, f.Small.Data, f.Small.Object); err != nil {
		return nil, err
	}
	return out, nil
}

// StaffGroupImage keeps a picture the store is about to send.
func (a *App) StaffGroupImage(ctx context.Context, branchID int64, u *User, groupID int64, up Upload) (*GroupImage, error) {
	if up.Token != "" {
		return nil, errChatFileHere
	}
	if !isJPEG(up.Data, ImageMaxBytes) {
		return nil, ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	g, err := storeGroup(ctx, a.DB, branchID, groupID, false)
	if err != nil {
		return nil, err
	}
	if !u.MayUseBrand(branchID, g.BrandID) {
		return nil, ErrNotFound
	}
	if !g.active() {
		return nil, errGroupGone
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_images WHERE group_id=$1 AND customer_id IS NULL
		AND created_at > now() - interval '1 hour'`, groupID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= chatImagesPerHour*2 {
		return nil, Err(http.StatusTooManyRequests, "TOO_FAST", "too many pictures, wait a while")
	}
	out := &GroupImage{Token: hex.EncodeToString(randomBytes(16)), Review: "pass"}
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return nil, err
	}
	f, err := a.keepChatPicture(ctx, k, "chat", up, 0, "chat_group_images", out.Token)
	if err != nil {
		return nil, err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_group_images (token, group_id, user_id, content, object, sealed_key, small, small_object) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		out.Token, groupID, u.ID, f.File.Data, f.File.Object, k.id, f.Small.Data, f.Small.Object)
	return out, err
}

// GroupImageFile reads a group's picture by its token: the token is the
// permission, given only to those who see the message.
func (a *App) GroupImageFile(ctx context.Context, token string) (File, error) {
	return a.groupImageFile(ctx, token, false)
}

// groupImageFile is GroupImageFile, or the picture's small copy (pictureCols).
func (a *App) groupImageFile(ctx context.Context, token string, small bool) (File, error) {
	return a.chatFileBy(ctx, `SELECT `+pictureCols("chat_group_images", small)+` FROM chat_group_images WHERE token=$1`, token)
}

const groupImagePrompt = `You check a picture a customer is about to send in a restaurant's customer group on a food ordering app. Most pictures are fine: food, drinks, the shop, a receipt with nothing private on it, a funny picture.

Say whether the picture breaks one of these rules:
1. illegal content, sex, violence, gambling, drugs, hate or discrimination
2. someone else's personal details (phone number, address, plate number, secret photos)
3. sending people off the platform: QR codes, phone numbers, WeChat, Telegram, WhatsApp or other accounts, links
5. spam or advertising for something else
6. buying and selling that has nothing to do with food or the shop

Answer "pass" when it breaks no rule, "suspect" when a person should look at it, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass) and one short reason in Simplified Chinese.`

// reviewGroupImage asks the model about a picture (§12.1 step 5).
func (a *App) reviewGroupImage(ctx context.Context, r CommunityRules, g *chatGroup, customerID int64, data []byte) aiVerdict {
	return a.reviewGroupImageBy(ctx, r, g, customerID, data, groupImagePrompt)
}

// reviewGroupImageBy asks with the rules of the kind of group: a store's, or
// one customers made (ownImagePrompt).
func (a *App) reviewGroupImageBy(ctx context.Context, r CommunityRules, g *chatGroup, customerID int64, data []byte, prompt string) aiVerdict {
	ctx = withAIUse(ctx, AIUse{Feature: "community_review", BranchID: g.BranchID, BrandID: g.BrandID, ActorKind: "system",
		RefKind: "group", RefID: g.ID, Detail: fmt.Sprintf("group %d picture of customer %d", g.ID, customerID)})
	if isStubModel(r.AIModel) {
		// the stand-in of the tests reads words hidden in the file
		s := strings.ToLower(string(data))
		a.aiGateway().recordStub(ctx, r.AIModel, 1200, 30, false)
		switch {
		case strings.Contains(s, "stubviolation"):
			return aiVerdict{Verdict: "violation", Rule: 3, Reason: "测试：违规"}
		case strings.Contains(s, "stubsuspect"):
			return aiVerdict{Verdict: "suspect", Rule: 2, Reason: "测试：可疑"}
		case strings.Contains(s, "stuberror"):
			return aiVerdict{Verdict: "error", Reason: "stub failure"}
		}
		return aiVerdict{Verdict: "pass", Reason: "stub"}
	}
	if len(data) == 0 {
		return aiVerdict{Verdict: "error", Reason: "读不到图片"}
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: r.AIModel, System: prompt,
		Parts: []aiPart{{Data: data, MediaType: "image/jpeg"}}, MaxTokens: 200, Schema: reviewSchema, SchemaName: "review", Retries: 1, CacheSystem: true})
	if err != nil {
		return aiVerdict{Verdict: "error", Reason: cutText(err.Error(), 200)}
	}
	if res.Stop == "refusal" {
		return aiVerdict{Verdict: "suspect", Reason: "模型拒绝回答"}
	}
	var v aiVerdict
	if err := json.Unmarshal([]byte(replyJSON(res.Text)), &v); err != nil || !slices.Contains([]string{"pass", "suspect", "violation"}, v.Verdict) {
		return aiVerdict{Verdict: "error", Reason: "读不懂模型的回答"}
	}
	v.Reason = cutText(v.Reason, 300)
	return v
}

// ---- hiding and reporting ----

// groupMsgBySeq is a message of the group a customer can see.
func groupMsgBySeq(ctx context.Context, q Querier, groupID, seq int64) (id, customerID int64, err error) {
	err = q.QueryRow(ctx, `SELECT id, coalesce(customer_id, 0) FROM chat_group_messages WHERE group_id=$1 AND seq=$2
		AND status IN ('published', 'folded')`, groupID, seq).Scan(&id, &customerID)
	if isNoRows(err) {
		return 0, 0, ErrNotFound
	}
	return id, customerID, err
}

// HideInGroup stops showing the customer what the writer of a message says
// in this group (§8.7). The writer does not know.
func (a *App) HideInGroup(ctx context.Context, customerID, groupID, seq int64) error {
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return err
	}
	if !m.in() {
		return errNotMember
	}
	_, author, err := groupMsgBySeq(ctx, a.DB, groupID, seq)
	if err != nil {
		return err
	}
	if author == 0 || author == customerID {
		return ErrValidation("only another customer's messages can be hidden")
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_group_hides (group_id, customer_id, hidden_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		groupID, customerID, author)
	return err
}

// UnhideInGroup shows someone hidden again.
func (a *App) UnhideInGroup(ctx context.Context, customerID, groupID int64, handle string) error {
	_, err := a.DB.Exec(ctx, `DELETE FROM chat_group_hides WHERE group_id=$1 AND customer_id=$2
		AND hidden_id = (SELECT customer_id FROM community_profiles WHERE handle=$3)`, groupID, customerID, handle)
	return err
}

// GroupReportIn is a customer's report of a message (Seq) or of the group (Seq 0).
type GroupReportIn struct {
	Seq    int64  `json:"seq"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

// ReportInGroup puts a report into the platform's queue (§8.7, §12.3).
func (a *App) ReportInGroup(ctx context.Context, customerID, groupID int64, in GroupReportIn) error {
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return err
	}
	if m == nil {
		return errNotMember
	}
	if in.Seq == 0 {
		return a.Report(ctx, Reporter{CustomerID: customerID}, ReportIn{Kind: "group", ID: groupID, Reason: in.Reason, Note: in.Note})
	}
	id, _, err := groupMsgBySeq(ctx, a.DB, groupID, in.Seq)
	if err != nil {
		return err
	}
	return a.Report(ctx, Reporter{CustomerID: customerID}, ReportIn{Kind: "gmsg", ID: id, Reason: in.Reason, Note: in.Note})
}

// groupReportable: a customer reports a group, or a message of it, they are
// or were in. One who left or was put out may still report the group, and
// what they saw while in it: not what was said after (they cannot see it).
func groupReportable(ctx context.Context, q Querier, customerID int64, kind string, id int64) error {
	groupID := id
	var at time.Time
	if kind == "gmsg" {
		if err := q.QueryRow(ctx, `SELECT group_id, created_at FROM chat_group_messages WHERE id=$1`, id).Scan(&groupID, &at); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
	}
	m, err := loadMember(ctx, q, groupID, customerID)
	if err != nil {
		return err
	}
	if m == nil || kind == "gmsg" && !m.in() && at.After(*m.LeftAt) {
		return errNotMember
	}
	return nil
}
