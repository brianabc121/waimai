package app

import (
	"context"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The customer's inbox (docs/IM_UX_DESIGN.md §5): every conversation they
// have, whatever it runs on (store chats and platform support on the chat
// server, the riders, groups, listings and job applications on our own), in
// one list with the latest on top, and the settings the customer gave each
// one (inbox_prefs). The conversations stay in their own tables; the inbox
// reads them with the lists each of them already has.
//
// What counts in the red number is decided here and nowhere else (§5.4): the
// "消息" tab, the mall's message button, /customer/unread and the profile
// all ask it: inboxCount, which reads what counts and nothing else, by the
// same rules (Inbox.add) and the same conditions as the lists. The two are
// held together by inboxSame (inbox_same_test.go).

// The kinds of conversation in the inbox, and the ids they go by.
const (
	InboxStore   = "store"   // chat_threads.id
	InboxSupport = "support" // 0: a customer has one conversation with the platform
	InboxRider   = "rider"   // orders.id
	InboxGroup   = "group"   // chat_groups.id
	InboxDeal    = "deal"    // deal_threads.id (a listing)
	InboxJob     = "job"     // hire_applications.id
	InboxHiring  = "hiring"  // hire_applications.id, the person who posted the job's side
	InboxDM      = "dm"      // deal_threads.id (two group mates in private, dm.go)
	InboxYp      = "yp"      // deal_threads.id (a 黄页 entry's conversation, yp_ask.go)
	InboxOps     = "ops"     // deal_threads.id (an account of the platform's private chat, ops_chat.go)
	InboxNotices = "notices" // 0: order updates, answers and wallet changes

	// telegram_chats.id (a Telegram user, through the customer's own bot, telegram_inbox.go)
	InboxTelegram = "telegram"
)

// InboxPinMax is how many conversations can be pinned (Q5).
const InboxPinMax = 3

// riderArchiveAfter: a rider's conversation goes into the archive a day
// after it closed (Q7).
const riderArchiveAfter = 24 * time.Hour

// InboxRow is one conversation in the inbox. Exactly one of Store, Rider,
// Group, Deal, Job and Notice is set: the conversation as its own list has it.
type InboxRow struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	// Key names a rider chat: its order's number, the customer knowing no
	// internal ids (docs/ORDER_NO_DESIGN.md §5.2); ID is then 0
	Key string    `json:"key,omitempty"`
	At  time.Time `json:"at"`
	// Unread is the number shown; Red says it counts in the badge (else it
	// is grey: a muted conversation, a group's everyday messages).
	Unread int  `json:"unread"`
	Red    bool `json:"red"`
	// Official marks the platform's own conversation: shown with a badge
	// nobody else can have, whatever they call themselves.
	Official   bool       `json:"official,omitempty"`
	Pinned     bool       `json:"pinned"`
	Muted      bool       `json:"muted"`
	MutedUntil *time.Time `json:"muted_until,omitempty"`
	Archived   bool       `json:"archived"`
	// Marked: the customer marked it unread for themselves
	Marked bool `json:"marked"`
	// Active: about an order under way (the "订单" filter)
	Active bool `json:"active"`
	Closed bool `json:"closed"`
	// Presence: whether the other side is online, or when they were (docs/IM_UX_DESIGN.md §6.18)
	Presence *Presence `json:"presence,omitempty"`

	Store  *ChatThread    `json:"store,omitempty"` // also the platform's (Kind support)
	Face   *PostFace      `json:"face,omitempty"`  // the store's brand: its picture and colour
	Rider  *RiderChatCard `json:"rider,omitempty"`
	Group  *MyGroup       `json:"group,omitempty"`
	Deal   *DealRow       `json:"deal,omitempty"`
	Job    *MyApplication `json:"job,omitempty"`
	Hiring *HiringConv    `json:"hiring,omitempty"`
	DM     *DMRow         `json:"dm,omitempty"`
	Yp     *YpAskRow      `json:"yp,omitempty"`
	Ops    *OpsChatRow    `json:"ops,omitempty"`
	Notice *Message       `json:"notice,omitempty"`
	// Telegram: someone on Telegram (docs/TELEGRAM_DESIGN.md HT8)
	Telegram *TelegramChat `json:"telegram,omitempty"`

	pinnedAt time.Time
	red      int   // what it adds to the red number
	conv     int64 // the conversation as this system keeps it: ID, or a rider chat's order
}

// Inbox is the customer's list and its numbers.
type Inbox struct {
	Rows []*InboxRow `json:"rows"`
	// Unread is the red number (the "消息" tab, the mall's button): what
	// waits outside the archive and the muted conversations.
	Unread int `json:"unread"`
	// ArchivedUnread is the number on the "archived" row.
	ArchivedUnread int `json:"archived_unread"`
	Pins           int `json:"pins"`
	// Strangers: who wrote and is no contact, on a line of their own and in
	// no number above (strangers.go); nil for none, and on a store's page
	Strangers *InboxStrangers `json:"strangers,omitempty"`
	// Telegram: what the page has to say of the customer's Telegram bot
	// (inboxTelegram); empty for nothing, and on a store's page
	Telegram string         `json:"telegram,omitempty"`
	parts    map[string]int // the red number by kind
}

// InboxScope narrows the inbox to a store's own page (§5.9, Q21): that store
// (brand), the riders of its orders, its groups, and the platform.
type InboxScope struct {
	BranchID, BrandID int64
}

// InboxScopeOf is the scope of the store page a slug names.
func (a *App) InboxScopeOf(ctx context.Context, slug string) (*InboxScope, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	return &InboxScope{BranchID: b.ID, BrandID: br.ID}, nil
}

type inboxPref struct {
	PinnedAt, MutedUntil, ArchivedAt, KeptAt *time.Time
	Marked                                   bool
}

func inboxKey(kind string, id int64) string { return kind + ":" + strconv.FormatInt(id, 10) }

func inboxPrefs(ctx context.Context, q Querier, customerID int64) (map[string]*inboxPref, error) {
	rows, err := q.Query(ctx, `SELECT kind, conv_id, pinned_at, muted_until, archived_at, kept_at, marked_unread
		FROM inbox_prefs WHERE customer_id=$1`, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*inboxPref{}
	for rows.Next() {
		var kind string
		var id int64
		p := &inboxPref{}
		if err := rows.Scan(&kind, &id, &p.PinnedAt, &p.MutedUntil, &p.ArchivedAt, &p.KeptAt, &p.Marked); err != nil {
			return nil, err
		}
		out[inboxKey(kind, id)] = p
	}
	return out, rows.Err()
}

// CustomerInbox puts together everything the customer talks in. A scope
// leaves out what does not belong to that store's own page.
func (a *App) CustomerInbox(ctx context.Context, customerID int64, scope *InboxScope) (*Inbox, error) {
	in, err := a.inboxOf(ctx, customerID, scope, nil)
	if err != nil || scope != nil {
		return in, err
	}
	if in.Strangers, err = a.inboxStrangers(ctx, customerID); err != nil {
		return nil, err
	}
	in.Telegram, err = a.inboxTelegram(ctx, customerID)
	return in, err
}

// InboxRowsOf is CustomerInbox with the rows of these conversations alone:
// the ones a hint said changed (docs/IM_PERF_DESIGN.md LT9). The numbers are
// of the whole list. One that is not in the answer is not on the list (any
// more).
func (a *App) InboxRowsOf(ctx context.Context, customerID int64, scope *InboxScope, convs []InboxConv) (*Inbox, error) {
	only := map[string][]int64{}
	for _, c := range convs {
		if !slices.Contains(only[c.Kind], c.ID) {
			only[c.Kind] = append(only[c.Kind], c.ID)
		}
	}
	in, err := a.inboxOf(ctx, customerID, scope, only)
	if err != nil {
		return nil, err
	}
	all, err := a.inboxCount(ctx, customerID, scope)
	if err != nil {
		return nil, err
	}
	all.Rows = in.Rows
	if scope == nil {
		if all.Strangers, err = a.inboxStrangers(ctx, customerID); err != nil {
			return nil, err
		}
		if all.Telegram, err = a.inboxTelegram(ctx, customerID); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// InboxConv is one conversation of the inbox: what kind, and the number it
// goes by there (a rider chat's is its order).
type InboxConv struct {
	Kind string
	ID   int64
}

// inboxOf builds the inbox, or with only the rows of those conversations.
func (a *App) inboxOf(ctx context.Context, customerID int64, scope *InboxScope, only map[string][]int64) (*Inbox, error) {
	// asked: this kind is read at all
	asked := func(kind string) bool { return only == nil || len(only[kind]) > 0 }
	var chats []ChatThread
	var support *ChatThread
	var riders []RiderChatCard
	var groups []MyGroup
	var err error
	if asked(InboxStore) {
		if chats, err = a.CustomerChats(ctx, customerID, only[InboxStore]...); err != nil {
			return nil, err
		}
	}
	if asked(InboxSupport) {
		if support, err = a.SupportThreadOf(ctx, CustomerParty(customerID)); err != nil {
			return nil, err
		}
	}
	if asked(InboxRider) {
		if riders, err = a.RiderChats(ctx, RiderChatViewer{CustomerID: customerID}, only[InboxRider]...); err != nil {
			return nil, err
		}
	}
	if asked(InboxGroup) {
		if groups, err = a.MyGroups(ctx, customerID, only[InboxGroup]...); err != nil {
			return nil, err
		}
	}
	var deals []*DealRow
	var jobs []*MyApplication
	var hiring []*HiringConv
	var dms []*DMRow
	var yps []*YpAskRow
	var opsChats []*OpsChatRow
	var teles []TelegramChat
	var notice *Message
	var notices int
	if scope == nil { // the mall's own: never on a store's page
		if asked(InboxDM) {
			if dms, err = a.MyDMs(ctx, customerID, only[InboxDM]...); err != nil {
				return nil, err
			}
		}
		if asked(InboxDeal) {
			if deals, err = a.MyDeals(ctx, customerID, 0, only[InboxDeal]...); err != nil {
				return nil, err
			}
		}
		if asked(InboxYp) {
			if yps, err = a.MyYpAsks(ctx, customerID, only[InboxYp]...); err != nil {
				return nil, err
			}
		}
		if asked(InboxOps) {
			if opsChats, err = a.MyOpsChats(ctx, customerID, only[InboxOps]...); err != nil {
				return nil, err
			}
		}
		if asked(InboxTelegram) {
			if teles, err = a.TelegramChats(ctx, TelegramOwner{CustomerID: customerID}, "", only[InboxTelegram]); err != nil {
				return nil, err
			}
		}
		if asked(InboxJob) {
			if jobs, err = a.MyJobApplications(ctx, customerID, only[InboxJob]...); err != nil {
				return nil, err
			}
		}
		if asked(InboxHiring) {
			if hiring, err = a.MyHiringConvs(ctx, customerID, only[InboxHiring]...); err != nil {
				return nil, err
			}
		}
		if asked(InboxNotices) {
			if notice, notices, err = a.latestNotice(ctx, customerID); err != nil {
				return nil, err
			}
		}
	}
	prefs, err := inboxPrefs(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	brandIDs := []int64{}
	for _, c := range chats {
		brandIDs = append(brandIDs, c.BrandID)
	}
	faces, err := brandFaces(ctx, a.DB, brandIDs)
	if err != nil {
		return nil, err
	}

	in := &Inbox{Rows: []*InboxRow{}, parts: map[string]int{}}
	now := time.Now()
	for i := range chats {
		c := &chats[i]
		if scope != nil && (c.BranchID != scope.BranchID || c.BrandID != scope.BrandID) {
			continue
		}
		r := &InboxRow{Kind: InboxStore, ID: c.ID, At: c.LastAt, Unread: c.Unread, red: c.Unread, Store: c,
			Active: c.Order != nil}
		if f, ok := faces[c.BrandID]; ok {
			r.Face = &f
		}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, nil, c.LastSender == "store")
	}
	if support != nil {
		r := &InboxRow{Kind: InboxSupport, ID: 0, At: support.LastAt, Unread: support.Unread, red: support.Unread, Store: support, Official: true}
		in.add(r, prefs[inboxKey(r.Kind, 0)], now, nil, false)
	}
	for i := range riders {
		c := &riders[i]
		if scope != nil && c.BranchID != scope.BranchID {
			continue
		}
		r := &InboxRow{Kind: InboxRider, Key: c.OrderNo, conv: c.conv, At: c.LastAt, Unread: c.Unread, red: c.Unread, Rider: c,
			Active: c.Open, Closed: !c.Open}
		var archiveAt *time.Time
		if c.ClosedAt != nil {
			t := c.ClosedAt.Add(riderArchiveAfter)
			archiveAt = &t
		}
		in.add(r, prefs[inboxKey(r.Kind, r.conv)], now, archiveAt, c.LastSender != "customer")
	}
	for i := range groups {
		g := &groups[i]
		if scope != nil && g.BrandID != scope.BrandID {
			continue
		}
		r := &InboxRow{Kind: InboxGroup, ID: g.ID, Unread: g.Unread, Group: g}
		if g.LastAt != nil {
			r.At = *g.LastAt
		}
		if g.Alert != "" { // an @, an answer, a rush they asked about: red (§8.5); the rest grey
			r.red = 1
		}
		// a group customers made, where the member hears of every message (a
		// small one, or by their choice): all of it counts, as friends' words do
		// (docs/USER_GROUP_DESIGN.md ZQ15)
		if g.Kind == "own" && g.NotifyMode == "all" && g.Unread > 0 {
			r.red = g.Unread
		}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, nil, false)
	}
	for _, d := range deals {
		r := &InboxRow{Kind: InboxDeal, ID: d.ID, At: d.LastAt, Unread: d.Unread, red: d.Unread, Deal: d, Closed: !d.Open}
		var archiveAt *time.Time
		if !d.Open {
			archiveAt = &d.LastAt
		}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, archiveAt, false)
	}
	for _, j := range jobs {
		if j.ThreadID == 0 { // nothing written yet
			continue
		}
		r := &InboxRow{Kind: InboxJob, ID: j.ID, At: j.LastAt, Unread: j.Unread, red: j.Unread, Job: j}
		var archiveAt *time.Time
		switch j.Status {
		case "rejected", "withdrawn", "closed":
			r.Closed, archiveAt = true, &j.LastAt
		}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, archiveAt, false)
	}
	for _, h := range hiring {
		r := &InboxRow{Kind: InboxHiring, ID: h.ID, At: h.LastAt, Unread: h.Unread, red: h.Unread, Hiring: h}
		var archiveAt *time.Time
		// hired stays on the list: the start and the details are settled here
		switch h.Status {
		case "rejected", "withdrawn", "closed":
			r.Closed, archiveAt = !h.Open, &h.LastAt
		}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, archiveAt, false)
	}
	for _, d := range dms {
		r := &InboxRow{Kind: InboxDM, ID: d.ID, At: d.LastAt, Unread: d.Unread, red: d.Unread, DM: d}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, nil, false)
	}
	for _, d := range yps {
		r := &InboxRow{Kind: InboxYp, ID: d.ID, At: d.LastAt, Unread: d.Unread, red: d.Unread, Yp: d, Closed: !d.Open}
		var archiveAt *time.Time
		if !d.Open {
			archiveAt = &d.LastAt
		}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, archiveAt, false)
	}
	for _, d := range opsChats {
		// the platform's account: never shown as online (it is no person at a phone)
		r := &InboxRow{Kind: InboxOps, ID: d.ID, At: d.LastAt, Unread: d.Unread, red: d.Unread, Ops: d, Closed: !d.Open}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, nil, false)
	}
	for i := range teles {
		// who is there is never known of someone on Telegram
		d := &teles[i]
		r := &InboxRow{Kind: InboxTelegram, ID: d.ID, At: *d.LastAt, Unread: d.Unread, red: d.Unread, Telegram: d}
		in.add(r, prefs[inboxKey(r.Kind, r.ID)], now, nil, false)
	}
	if notice != nil {
		r := &InboxRow{Kind: InboxNotices, At: notice.CreatedAt, Unread: notices, red: notices, Notice: notice}
		in.add(r, prefs[inboxKey(r.Kind, 0)], now, nil, false)
	}

	// pinned first, in the order they were pinned; then the latest
	sort.SliceStable(in.Rows, func(i, j int) bool {
		x, y := in.Rows[i], in.Rows[j]
		if x.Pinned != y.Pinned {
			return x.Pinned
		}
		if x.Pinned && !x.pinnedAt.Equal(y.pinnedAt) {
			return x.pinnedAt.Before(y.pinnedAt)
		}
		return x.At.After(y.At)
	})
	return in, a.inboxOnline(ctx, customerID, in.Rows)
}

// inboxOnline says on each row whether its other side is online, or when they
// were, where they may be seen (presence.go): a store's customers' desk, the platform, the order's rider,
// the other side of a deal or a job.
func (a *App) inboxOnline(ctx context.Context, customerID int64, rows []*InboxRow) error {
	seats := map[*InboxRow]string{}
	threads := map[int64][]*InboxRow{} // deal, job and hiring rows by their conversation
	for _, r := range rows {
		switch r.Kind {
		case InboxStore:
			seats[r] = StoreSeat(r.Store.BranchID, DeskChat)
		case InboxSupport:
			seats[r] = PlatformSeat
		case InboxRider:
			seats[r] = r.Rider.riderSeat
		case InboxDeal:
			threads[r.Deal.ID] = append(threads[r.Deal.ID], r)
		case InboxYp:
			if !r.Yp.Blocked {
				threads[r.Yp.ID] = append(threads[r.Yp.ID], r)
			}
		case InboxDM:
			// blocked either way, neither sees when the other is here; nor
			// does one whose chat the other has not taken (strangers.go)
			if !r.DM.Blocked && !r.DM.blockedMe && !r.DM.waits {
				threads[r.DM.ID] = append(threads[r.DM.ID], r)
			}
		case InboxJob:
			threads[r.Job.ThreadID] = append(threads[r.Job.ThreadID], r)
		case InboxHiring:
			threads[r.Hiring.ThreadID] = append(threads[r.Hiring.ThreadID], r)
		}
	}
	if len(seats) > 0 {
		// a store that blocked the customer is not shown to them
		rs, err := a.DB.Query(ctx, `SELECT branch_id FROM chat_blocks WHERE customer_id=$1`, customerID)
		if err != nil {
			return err
		}
		blocked, err := scanIDs(rs)
		if err != nil {
			return err
		}
		for r := range seats {
			if r.Kind == InboxStore && slices.Contains(blocked, r.Store.BranchID) {
				delete(seats, r)
			}
		}
	}
	custs := map[*InboxRow]int64{}
	if len(threads) > 0 {
		ids := make([]int64, 0, len(threads))
		for id := range threads {
			ids = append(ids, id)
		}
		rs, err := a.DB.Query(ctx, `SELECT id, kind, coalesce(application_id, 0), customer_id, coalesce(branch_id, 0), coalesce(seller_id, 0),
				customer_blocked_at IS NOT NULL, other_blocked_at IS NOT NULL FROM deal_threads WHERE id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		defer rs.Close()
		for rs.Next() {
			t := &dealThread{}
			if err := rs.Scan(&t.ID, &t.Kind, &t.ApplicationID, &t.CustomerID, &t.BranchID, &t.SellerID, &t.CustBlocked, &t.OtherBlocked); err != nil {
				return err
			}
			seat, cust := dealOther(t, t.sideOf(DealParty{CustomerID: customerID}))
			for _, r := range threads[t.ID] {
				if cust != 0 {
					custs[r] = cust
				} else if seat != "" {
					seats[r] = seat
				}
			}
		}
		if err := rs.Err(); err != nil {
			return err
		}
	}
	list := make([]string, 0, len(seats))
	for _, s := range seats {
		if s != "" {
			list = append(list, s)
		}
	}
	seen, err := a.presenceOf(ctx, list)
	if err != nil {
		return err
	}
	for r, s := range seats {
		r.Presence = seen[s]
	}
	ids := make([]int64, 0, len(custs))
	for _, id := range custs {
		ids = append(ids, id)
	}
	cs, err := a.customersPresence(ctx, ids, presenceViewer{customer: customerID})
	if err != nil {
		return err
	}
	for r, id := range custs {
		r.Presence = cs[id]
	}
	return nil
}

// add applies the customer's settings to a row and counts it. archiveAt is
// when a closed conversation goes into the archive by itself; fromThem says
// the last message came from the other side.
func (in *Inbox) add(r *InboxRow, p *inboxPref, now time.Time, archiveAt *time.Time, fromThem bool) {
	if r.Kind != InboxRider {
		r.conv = r.ID
	}
	if p == nil {
		p = &inboxPref{}
	}
	if p.PinnedAt != nil {
		r.Pinned, r.pinnedAt = true, *p.PinnedAt
		in.Pins++
	}
	if p.MutedUntil != nil && p.MutedUntil.After(now) {
		r.Muted, r.MutedUntil = true, p.MutedUntil
	}
	r.Marked = p.Marked
	switch {
	case p.ArchivedAt != nil:
		// a message about an order under way takes it out again (Q6)
		r.Archived = !(r.Active && fromThem && r.At.After(*p.ArchivedAt))
	case archiveAt != nil && now.After(*archiveAt):
		r.Archived = p.KeptAt == nil || p.KeptAt.Before(*archiveAt)
	}
	if r.Archived && r.Pinned {
		r.Pinned = false
		in.Pins--
	}
	n := r.red
	if r.Marked && n == 0 {
		n = 1
	}
	r.Red = n > 0 && !r.Muted
	switch {
	case !r.Red:
	case r.Archived:
		in.ArchivedUnread += n
	default:
		in.Unread += n
		in.parts[r.Kind] += n
	}
	in.Rows = append(in.Rows, r)
}

// latestNotice is the newest notice and how many are not read.
func (a *App) latestNotice(ctx context.Context, customerID int64) (*Message, int, error) {
	m := &Message{}
	var unread int
	err := a.DB.QueryRow(ctx, `SELECT id, kind, title, title_en, body, body_en, link, created_at, read_at IS NOT NULL, msg_key, msg_args,
			(SELECT count(*) FROM customer_messages u WHERE u.customer_id=$1 AND u.read_at IS NULL)
		FROM customer_messages WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, customerID).
		Scan(&m.ID, &m.Kind, &m.Title, &m.TitleEn, &m.Body, &m.BodyEn, &m.Link, &m.CreatedAt, &m.Read, &m.Key, &m.Args, &unread)
	if isNoRows(err) {
		return nil, 0, nil
	}
	return m, unread, err
}

// inboxCountSQL lists the conversations of customer $1 that count in some
// number of the inbox: with something not read, marked unread or pinned. The
// lists' own conditions and limits (what the list does not show does not
// count), without names, pictures, last words and who is online. Each branch
// gives: the kind, the conversation, when it was last written in, what it
// adds to the red number (Inbox.add), when it goes into the archive by
// itself, whether the other side wrote last, whether its order is under way,
// the store and the brand.
func inboxCountSQL(scoped bool) string {
	brand, brandJoin := `0::bigint`, ``
	if scoped {
		brand, brandJoin = `COALESCE(tb.id, 0)`, threadBrand
	}
	sql := `SELECT r.kind, r.id, r.at, r.n, r.archive_at,
		p.archived_at IS NOT NULL AND r.from_them AND CASE WHEN r.kind = '` + InboxStore + `' THEN EXISTS (SELECT 1 FROM chat_threads t JOIN orders o ON o.branch_id=t.branch_id AND o.customer_id=t.customer_id
			WHERE t.id = r.id AND o.channel <> 'dine_in' AND ` + openOrder("o") + `) ELSE r.open END,
		p.pinned_at, p.muted_until, p.archived_at, p.kept_at, coalesce(p.marked_unread, false)
	FROM (
		(SELECT '` + InboxStore + `' AS kind, t.id, t.last_at AS at, t.customer_unread::bigint AS n, NULL::timestamptz AS archive_at, t.last_sender = 'store' AS from_them, false AS open,
				t.branch_id, ` + brand + ` AS brand_id
			FROM chat_threads t JOIN branches b ON b.id=t.branch_id ` + brandJoin + ` WHERE ` + customerChatsWhere + ` ORDER BY t.last_at DESC LIMIT 200)
		UNION ALL
		(SELECT '` + InboxSupport + `', 0, t.last_at, t.party_unread, NULL, false, false, 0, 0 FROM support_threads t WHERE t.party=$2)
		UNION ALL
		(SELECT '` + InboxRider + `', t.order_id, t.last_at, t.customer_unread, t.ended_at + make_interval(secs => $3::float8 + $4::float8), t.last_sender <> 'customer',
				t.ended_at IS NULL OR t.ended_at + make_interval(secs => $3) > now(), t.branch_id, 0
			FROM rider_threads t WHERE t.customer_id=$1 AND ` + strings.ReplaceAll(riderChatsWhere, "$2", "$3") + ` ORDER BY t.last_at DESC LIMIT 50)
		UNION ALL
		(SELECT '` + InboxGroup + `', g.id, now(), CASE WHEN m.rush_at IS NOT NULL OR m.alert_seq > m.read_seq
					AND EXISTS (SELECT 1 FROM chat_group_messages x WHERE x.group_id = g.id AND x.seq = m.alert_seq) THEN 1 ELSE 0 END,
				NULL, false, false, g.branch_id, g.brand_id` + groupFrom + ` JOIN chat_group_members m ON m.group_id = g.id
			WHERE m.customer_id=$1 AND m.left_at IS NULL AND b.deleted_at IS NULL ORDER BY coalesce(g.last_at, m.joined_at) DESC LIMIT 100)`
	if !scoped {
		sql += `
		UNION ALL
		(SELECT '` + InboxGroup + `', g.id, now(), CASE WHEN m.left_at IS NOT NULL THEN 0 ELSE greatest(
					CASE WHEN m.notify_mode = 'all' OR m.notify_mode = '' AND g.members < $5 THEN ` + ownUnread + ` ELSE 0 END,
					CASE WHEN m.alert_seq > m.read_seq AND EXISTS (SELECT 1 FROM chat_group_messages x WHERE x.group_id = g.id AND x.seq = m.alert_seq AND x.status = 'published') THEN 1 ELSE 0 END) END,
				NULL, false, false, 0, 0 FROM chat_groups g JOIN chat_group_members m ON m.group_id = g.id
			WHERE ` + ownListed("$6") + ` ORDER BY coalesce(g.last_at, m.joined_at) DESC LIMIT $7)
		UNION ALL
		(SELECT '` + InboxDeal + `', t.id, t.last_at, ` + myUnread + `, CASE WHEN t.closes_at <= now() THEN t.last_at END, false, false, 0, 0
			FROM deal_threads t WHERE t.kind IN ('listing', 'house') AND (t.customer_id=$1 OR t.seller_id=$1) AND ` + dealListed + ` ORDER BY t.last_at DESC LIMIT 200)
		UNION ALL
		(SELECT '` + InboxDM + `', t.id, t.last_at, ` + myUnread + `, NULL, false, false, 0, 0
			FROM deal_threads t WHERE t.kind = 'member' AND (t.customer_id=$1 OR t.seller_id=$1) AND t.last_sender <> '' AND NOT ` + dmStranger + ` ORDER BY t.last_at DESC LIMIT 200)
		UNION ALL
		(SELECT '` + InboxOps + `', t.id, t.last_at, t.customer_unread, NULL, false, false, 0, 0
			FROM deal_threads t WHERE t.kind = 'ops' AND t.customer_id=$1 AND t.last_sender <> '' ORDER BY t.last_at DESC LIMIT 200)
		UNION ALL
		(SELECT '` + InboxTelegram + `', c.id, c.last_at, c.unread, NULL, false, false, 0, 0
			FROM telegram_chats c WHERE c.customer_id=$1 AND c.last_at IS NOT NULL AND ` + teleTaken + ` ORDER BY c.last_at DESC LIMIT ` + teleListMax + `)
		UNION ALL
		(SELECT '` + InboxYp + `', t.id, t.last_at, ` + myUnread + `, CASE WHEN NOT ` + ypAskOpen + ` THEN t.last_at END, false, false, 0, 0
			FROM deal_threads t JOIN yp_entries e ON e.id = t.yp_entry_id JOIN posts p ON p.id = e.post_id
			WHERE t.kind = 'yp' AND (t.customer_id=$1 OR t.seller_id=$1) AND ` + ypAskListed + ` ORDER BY t.last_at DESC LIMIT 200)
		UNION ALL
		(SELECT CASE WHEN t.id IS NULL THEN '' ELSE '` + InboxJob + `' END, x.id, t.last_at, t.customer_unread,
				CASE WHEN x.status IN ('rejected', 'withdrawn', 'closed') OR x.status = 'asking' AND t.closes_at IS NOT NULL THEN t.last_at END, false, false, 0, 0
			FROM hire_applications x LEFT JOIN deal_threads t ON t.application_id = x.id
			WHERE x.customer_id=$1 ORDER BY coalesce(t.last_at, x.created_at) DESC LIMIT 200)
		UNION ALL
		(SELECT '` + InboxHiring + `', x.id, t.last_at, t.other_unread, CASE WHEN x.status IN ('rejected', 'withdrawn', 'closed') OR x.status = 'asking' AND t.closes_at IS NOT NULL THEN t.last_at END, false, false, 0, 0
			FROM hire_applications x JOIN deal_threads t ON t.application_id = x.id
			WHERE x.poster_id=$1 AND ` + dealListed + ` ORDER BY t.last_at DESC LIMIT 200)
		UNION ALL
		(SELECT '` + InboxNotices + `', 0, now(), (SELECT count(*) FROM customer_messages u WHERE u.customer_id=$1 AND u.read_at IS NULL), NULL, false, false, 0, 0
			WHERE EXISTS (SELECT 1 FROM customer_messages u WHERE u.customer_id=$1))`
	}
	sql += `
	) r LEFT JOIN inbox_prefs p ON p.customer_id=$1 AND p.kind = r.kind AND p.conv_id = r.id
	WHERE r.kind <> '' AND (r.n > 0 OR p.marked_unread OR p.pinned_at IS NOT NULL)`
	if scoped {
		// a store's own page: that store's (brand's), and the platform
		sql += ` AND CASE r.kind WHEN '` + InboxStore + `' THEN r.branch_id = $5 AND r.brand_id = $6 WHEN '` + InboxRider + `' THEN r.branch_id = $5
			WHEN '` + InboxGroup + `' THEN r.brand_id = $6 ELSE true END`
	}
	return sql
}

// myUnread is what customer $1 has not read in a conversation (t) of two
// customers, whichever side they are.
const myUnread = `(CASE WHEN t.customer_id=$1 THEN t.customer_unread ELSE t.other_unread END)`

var inboxCountAll, inboxCountScoped = inboxCountSQL(false), inboxCountSQL(true)

// inboxCount is the inbox's numbers without its rows, in one query.
func (a *App) inboxCount(ctx context.Context, customerID int64, scope *InboxScope) (*Inbox, error) {
	sql, args := inboxCountAll, []any{customerID, CustomerParty(customerID), a.riderChatWindow().Seconds(), riderArchiveAfter.Seconds()}
	if scope != nil {
		sql, args = inboxCountScoped, append(args, scope.BranchID, scope.BrandID)
	} else {
		rules, err := a.ownRules(ctx)
		if err != nil {
			return nil, err
		}
		args = append(args, rules.NotifyAllMax, ownReadAfter.Seconds(), rules.MaxIn+ownListMore)
	}
	rows, err := a.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	in, now := &Inbox{Rows: []*InboxRow{}, parts: map[string]int{}}, time.Now()
	for rows.Next() {
		r, p := &InboxRow{}, &inboxPref{}
		var archiveAt *time.Time
		if err := rows.Scan(&r.Kind, &r.ID, &r.At, &r.red, &archiveAt, &r.Active, &p.PinnedAt, &p.MutedUntil, &p.ArchivedAt, &p.KeptAt, &p.Marked); err != nil {
			return nil, err
		}
		in.add(r, p, now, archiveAt, r.Active)
	}
	in.Rows = in.Rows[:0]
	return in, rows.Err()
}

// inboxUnread is what the badges count; with a scope, on that store's own page.
func (a *App) inboxUnread(ctx context.Context, customerID int64, scope *InboxScope) (*Unread, error) {
	in, err := a.inboxCount(ctx, customerID, scope)
	if err != nil {
		return nil, err
	}
	u := &Unread{Support: in.parts[InboxSupport], Riders: in.parts[InboxRider], Groups: in.parts[InboxGroup],
		Deals: in.parts[InboxDeal] + in.parts[InboxJob] + in.parts[InboxHiring] + in.parts[InboxYp], DMs: in.parts[InboxDM] + in.parts[InboxOps] + in.parts[InboxTelegram], Notices: in.parts[InboxNotices], Total: in.Unread}
	u.Chats = u.Total - u.Notices
	return u, nil
}

// ---- the customer's settings for a conversation ----

// InboxPrefIn changes what the customer set for a conversation; what is left
// out stays as it is.
type InboxPrefIn struct {
	Pin *bool `json:"pin"`
	// Mute: 8h, 1w, always; off takes it back
	Mute    *string `json:"mute"`
	Archive *bool   `json:"archive"`
	Unread  *bool   `json:"unread"`
	// Delete takes it off the list: a store's comes back with its next
	// message; a rider's, a listing's or an application's goes into the
	// archive, where it can be found when there is a dispute (§5.3).
	Delete bool `json:"delete"`
}

var errNotDeletable = Err(http.StatusUnprocessableEntity, "INBOX_KEEP", "this conversation cannot be deleted")

// SetInboxPref saves the customer's settings for one of their conversations.
func (a *App) SetInboxPref(ctx context.Context, customerID int64, kind string, convID int64, in InboxPrefIn) error {
	if err := a.inboxOwns(ctx, customerID, kind, convID); err != nil {
		return err
	}
	// a mute for a while does not cut short one for always (the store chat's
	// "quiet" switch is one): only "off" ends it (review 58fcf7d L38)
	muteSQL, always := "", false
	if in.Mute != nil {
		switch *in.Mute {
		case "8h":
			muteSQL = `muted_until=CASE WHEN muted_until >= '9999-01-01' THEN muted_until ELSE now() + interval '8 hours' END`
		case "1w":
			muteSQL = `muted_until=CASE WHEN muted_until >= '9999-01-01' THEN muted_until ELSE now() + interval '7 days' END`
		case "always":
			muteSQL, always = `muted_until='9999-12-31 00:00:00+00'`, true
		case "off":
			muteSQL = `muted_until=NULL`
		default:
			return ErrValidation("mute is 8h, 1w, always or off")
		}
	}
	if in.Delete && (kind == InboxSupport || kind == InboxGroup || kind == InboxNotices) {
		return errNotDeletable
	}
	if (in.Archive != nil || in.Delete) && kind == InboxNotices {
		return errNotDeletable
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one customer's settings change one at a time: the pin limit holds
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO inbox_prefs (customer_id, kind, conv_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
			customerID, kind, convID); err != nil {
			return err
		}
		set := func(sql string, args ...any) error {
			_, err := tx.Exec(ctx, `UPDATE inbox_prefs SET `+sql+`, updated_at=now() WHERE customer_id=$1 AND kind=$2 AND conv_id=$3`,
				append([]any{customerID, kind, convID}, args...)...)
			return err
		}
		if in.Pin != nil {
			if *in.Pin {
				// the pins the list shows: one gone into the archive by itself
				// (a rider's a day after the order), or no longer there, takes
				// no place (review 58fcf7d L39)
				list, err := a.CustomerInbox(ctx, customerID, nil)
				if err != nil {
					return err
				}
				n := 0
				for _, r := range list.Rows {
					if r.Pinned && !(r.Kind == kind && r.conv == convID) {
						n++
					}
				}
				if n >= InboxPinMax {
					return Err(http.StatusConflict, "INBOX_PIN_LIMIT", "at most 3 conversations are pinned")
				}
				// out of the archive and kept out, as "移出归档": one that went
				// there by itself would stay there, pin and all (review 5b80f72 B19-8)
				if err := set(`pinned_at=coalesce(pinned_at, now()), archived_at=NULL, kept_at=now()`); err != nil {
					return err
				}
			} else if err := set(`pinned_at=NULL`); err != nil {
				return err
			}
		}
		if in.Mute != nil {
			if err := set(muteSQL); err != nil {
				return err
			}
			switch kind {
			case InboxStore: // the store chat's own switch says the same: on for always, off for off
				if always || *in.Mute == "off" {
					if _, err := tx.Exec(ctx, `UPDATE chat_threads SET customer_quiet=$3 WHERE id=$2 AND customer_id=$1`, customerID, convID, always); err != nil {
						return err
					}
				}
			case InboxGroup: // muted: no pushes for every message either
				if *in.Mute != "off" {
					if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET notify=false WHERE group_id=$2 AND customer_id=$1`, customerID, convID); err != nil {
						return err
					}
				}
			}
		}
		if in.Archive != nil {
			sql := `archived_at=NULL, kept_at=now()`
			if *in.Archive {
				sql = `archived_at=now(), kept_at=NULL, pinned_at=NULL`
			}
			if err := set(sql); err != nil {
				return err
			}
		}
		if in.Unread != nil {
			if err := set(`marked_unread=$4`, *in.Unread); err != nil {
				return err
			}
		}
		if in.Delete {
			if kind == InboxStore {
				if _, err := tx.Exec(ctx, `UPDATE chat_threads SET customer_hidden_at=now(), customer_unread=0
					WHERE id=$2 AND customer_id=$1`, customerID, convID); err != nil {
					return err
				}
				return set(`pinned_at=NULL, archived_at=NULL, marked_unread=false`)
			}
			return set(`archived_at=now(), kept_at=NULL, pinned_at=NULL, marked_unread=false`)
		}
		return nil
	})
}

// inboxOwns says whether the conversation is the customer's.
func (a *App) inboxOwns(ctx context.Context, customerID int64, kind string, convID int64) error {
	var sql string
	args := []any{customerID, convID}
	switch kind {
	case InboxStore:
		sql = `SELECT EXISTS (SELECT 1 FROM chat_threads WHERE customer_id=$1 AND id=$2)`
	case InboxRider:
		sql = `SELECT EXISTS (SELECT 1 FROM rider_threads WHERE customer_id=$1 AND order_id=$2)`
	case InboxGroup:
		// and a group customers made that was closed, which stays on the list for a while to be read
		sql = `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE customer_id=$1 AND group_id=$2 AND (left_at IS NULL OR left_how = 'dissolved'))`
	case InboxDeal:
		sql = `SELECT EXISTS (SELECT 1 FROM deal_threads WHERE kind IN ('listing', 'house') AND id=$2 AND (customer_id=$1 OR seller_id=$1))`
	case InboxDM:
		sql = `SELECT EXISTS (SELECT 1 FROM deal_threads WHERE kind='member' AND id=$2 AND (customer_id=$1 OR seller_id=$1))`
	case InboxYp:
		sql = `SELECT EXISTS (SELECT 1 FROM deal_threads WHERE kind='yp' AND id=$2 AND (customer_id=$1 OR seller_id=$1))`
	case InboxOps:
		sql = `SELECT EXISTS (SELECT 1 FROM deal_threads WHERE kind='ops' AND id=$2 AND customer_id=$1)`
	case InboxTelegram:
		sql = `SELECT EXISTS (SELECT 1 FROM telegram_chats WHERE customer_id=$1 AND id=$2)`
	case InboxJob:
		sql = `SELECT EXISTS (SELECT 1 FROM hire_applications WHERE customer_id=$1 AND id=$2)`
	case InboxHiring:
		sql = `SELECT EXISTS (SELECT 1 FROM hire_applications WHERE poster_id=$1 AND id=$2)`
	case InboxSupport:
		sql, args = `SELECT $2::bigint = 0 AND EXISTS (SELECT 1 FROM support_threads WHERE party=$1)`, []any{CustomerParty(customerID), convID}
	case InboxNotices:
		sql = `SELECT $2::bigint = 0 AND $1::bigint > 0`
	default:
		return ErrValidation("unknown kind of conversation")
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, sql, args...).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// pushConv is pushCustomer for a message in one of the customer's
// conversations: nothing while they have it muted.
func (a *App) pushConv(ctx context.Context, customerID int64, kind string, convID int64, m PushMessage) error {
	muted, err := inboxMuted(ctx, a.DB, customerID, kind, convID)
	if err != nil || muted {
		return err
	}
	return a.pushCustomer(ctx, customerID, m)
}

// inboxMuted says whether the customer muted a conversation for now: no
// pushes then (§5.3).
func inboxMuted(ctx context.Context, q Querier, customerID int64, kind string, convID int64) (bool, error) {
	var muted bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox_prefs WHERE customer_id=$1 AND kind=$2 AND conv_id=$3 AND muted_until > now())`,
		customerID, kind, convID).Scan(&muted)
	return muted, err
}

// ReadAllInbox is "mark all read" on the customer's list
// (docs/READ_RECEIPT_DESIGN.md §9): every conversation on the list in view
// (the archive, or the rest) read to its last message, and the customer's
// own marks gone. On a store's own page, that page's list. It says how many.
func (a *App) ReadAllInbox(ctx context.Context, customerID int64, scope *InboxScope, archived bool) (int, error) {
	in, err := a.CustomerInbox(ctx, customerID, scope)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range in.Rows {
		if r.Archived != archived || r.Unread == 0 && !r.Marked {
			continue
		}
		if r.Unread > 0 {
			switch r.Kind {
			case InboxStore:
				_, err = a.ReadChat(ctx, "customer", r.Store.BranchID, customerID, 0, 0)
			case InboxSupport:
				_, err = a.ReadSupport(ctx, CustomerParty(customerID), false, 0, 0)
			case InboxRider:
				_, err = a.RiderChatRead(ctx, RiderChatViewer{CustomerID: customerID}, r.conv, 0)
			case InboxGroup:
				// the group's seq is kept to its last message
				err = a.ReadGroup(ctx, customerID, r.ID, math.MaxInt64)
			case InboxDeal, InboxDM, InboxYp, InboxOps:
				_, err = a.ReadDeal(ctx, DealParty{CustomerID: customerID}, r.ID, 0)
			case InboxJob:
				_, err = a.ReadDeal(ctx, DealParty{CustomerID: customerID}, r.Job.ThreadID, 0)
			case InboxHiring:
				_, err = a.ReadDeal(ctx, DealParty{CustomerID: customerID}, r.Hiring.ThreadID, 0)
			case InboxTelegram:
				err = a.ReadTelegram(ctx, TelegramOwner{CustomerID: customerID}, r.ID, 0)
			case InboxNotices:
				err = a.ReadMessages(ctx, customerID, 0)
			}
			if err != nil {
				return n, err
			}
		}
		if r.Marked {
			if _, err := a.DB.Exec(ctx, `UPDATE inbox_prefs SET marked_unread=false WHERE customer_id=$1 AND kind=$2 AND conv_id=$3`,
				customerID, r.Kind, r.conv); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}
