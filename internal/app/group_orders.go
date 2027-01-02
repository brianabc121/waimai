package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Own groups, the second batch (docs/USER_GROUP_DESIGN.md §11.2, §12): a
// group order. A member picks a store and a time; the others put their goods
// into one cart; the one who started it then places one ordinary order and
// pays the store, and the page says how much each of them owes that person.
//
// A group order is a message of kind gorder with a cart behind it
// (group_carts, group_cart_items). Its money is the order's and nothing
// else: the order is priced by the engine like any other (HD1), each of its
// lines only remembers who added it (order_items.added_by, HD2), and what
// each one owes is read from the order's own lines (pricing.GroupSplit, HD3
// to HD7). The platform neither takes nor pays what they owe each other.

const (
	// a group order takes goods for half an hour when its starter names no
	// time, two hours at most
	gorderMinutes    = 30
	gorderMinMinutes = 5
	gorderMaxMinutes = 120
	// gorderPeople: so many people put goods into one group order (ZQ29)
	gorderPeople = 20
	// lines one person adds, and lines of the whole cart (what a quote takes)
	gorderLinesEach = 30
	gorderLines     = 100
	gorderNoteMax   = 60
	// gorderGraceMin: so many minutes after it stops taking goods the
	// starter has to order; then it is void (ZQ29)
	gorderGraceMin = 30
)

var (
	errGOrderClosed = Err(http.StatusConflict, "GORDER_CLOSED", "the group order no longer takes goods")
	errGOrderOver   = Err(http.StatusConflict, "GORDER_OVER", "the group order is over")
	errGOrderFull   = Err(http.StatusConflict, "GORDER_FULL", fmt.Sprintf("a group order takes %d people at most", gorderPeople))
	errGOrderStart  = Err(http.StatusForbidden, "GORDER_STARTER", "only the one who started the group order does this")
	// errGOrderOut: its starter put the reader out of it (FX7)
	errGOrderOut = Err(http.StatusForbidden, "GORDER_OUT", "the starter took you out of this group order")
	// errGOrderLinkOff: its starter turned its link off (FX4)
	errGOrderLinkOff = Err(http.StatusForbidden, "GORDER_LINK_OFF", "the group order's link is off")
)

// GOrderIn is the group order a member starts, in a group or on a store's
// page (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX1).
type GOrderIn struct {
	// Store is the store ordered from, as its card names it (a brand's id)
	Store       int64  `json:"store"`
	ServiceType string `json:"service_type"`
	// AddressID: one of the starter's own addresses, where a delivery goes
	AddressID *int64 `json:"address_id"`
	// Minutes it takes goods for (0: half an hour)
	Minutes int    `json:"minutes"`
	Note    string `json:"note"`
	// Treat: the starter pays for everyone, nobody owes them anything (FX9);
	// Cap, the most each of the others may add, at the prices the goods are
	// added at (0: no cap)
	Treat bool  `json:"treat"`
	Cap   int64 `json:"cap"`
	// Cart: sending a group order started on a store's page to a group
	// (FX3 发到我的群聊): its message is its card there; nothing else is given
	Cart int64 `json:"cart"`
	// Code: started from the store's 拼单码 (SJ31), counted for its desk
	Code string `json:"code"`
	// the store's, found as it starts; name is the store as the starter reads
	// it, read before the transaction (gorderNamed)
	branchID int64
	name     string
}

// gorderCapMax: the most a cap can be, in the smallest unit of money
const gorderCapMax = 100_000_000

func (p *GOrderIn) clean() error {
	if p == nil {
		return ErrValidation("no group order")
	}
	if p.Cart < 0 {
		return ErrNotFound
	}
	if p.Cart > 0 {
		*p = GOrderIn{Cart: p.Cart}
		return nil
	}
	switch {
	case !p.Treat:
		p.Cap = 0
	case p.Cap < 0 || p.Cap > gorderCapMax:
		return ErrValidation("the most each one adds is out of range")
	}
	if p.Store <= 0 {
		return ErrValidation("choose a store")
	}
	switch p.ServiceType {
	case "delivery":
		if p.AddressID == nil || *p.AddressID <= 0 {
			return ErrValidation("choose where it is sent")
		}
	case "pickup":
		p.AddressID = nil
	default:
		return ErrValidation("service_type must be delivery or pickup")
	}
	switch {
	case p.Minutes == 0:
		p.Minutes = gorderMinutes
	case p.Minutes < gorderMinMinutes || p.Minutes > gorderMaxMinutes:
		return ErrValidation(fmt.Sprintf("a group order takes goods for %d to %d minutes", gorderMinMinutes, gorderMaxMinutes))
	}
	p.Note = strings.TrimSpace(p.Note)
	if utf8.RuneCountInString(p.Note) > gorderNoteMax {
		return ErrValidation(fmt.Sprintf("the words with a group order are at most %d characters", gorderNoteMax))
	}
	return nil
}

// gorderKept is a group order message's words as they are kept (sealed):
// the store's name when it started, and what its starter wrote with it.
type gorderKept struct {
	S string `json:"s"`
	N string `json:"n,omitempty"`
}

func readGOrder(body string) *gorderKept {
	var k gorderKept
	_ = json.Unmarshal([]byte(body), &k)
	return &k
}

// groupCart is a group order as the tables keep it. groupID and msgID are 0
// for one started on a store's page and not sent to a group (FX1); msgID
// alone is 0 once the daily clean-up took a placed one's message away with
// the group's old words (groupCleanup).
type groupCart struct {
	id, groupID, msgID, starter int64
	branchID, brandID           int64
	service                     string
	addressID                   *int64
	closesAt                    time.Time
	status                      string
	orderID                     int64
	// msgGone: its message was taken back or deleted (one started in a group)
	msgGone bool
	// code: its link (/go/<code>), which lets people in while linkOn (FX3, FX4)
	code   string
	linkOn bool
	// treat: its starter pays for everyone; cap, the most each other one adds (0: none)
	treat bool
	cap   int64
	// origin: group (started in a group) or store (on a store's page)
	origin string
	// the store's name and the starter's words, kept on the cart when it was
	// started in no group (one started in a group keeps them on its message)
	storeName, note string
	// now is the database's clock as it was read, which closes_at is written
	// by: this server's own, behind it, kept a closed one open (review
	// d70f746 B42-19)
	now time.Time
}

// state is what the group order is now: open (it takes goods), closed (it
// takes none, its starter is to order), ordered, cancelled, or void (its
// starter did not order in time).
func (c *groupCart) state() string {
	switch {
	case c.status != "open":
		return c.status
	case c.msgGone && c.origin == "group":
		return "cancelled"
	case c.now.Sub(c.closesAt) > gorderGraceMin*time.Minute:
		return "void"
	case !c.closesAt.After(c.now):
		return "closed"
	}
	return "open"
}

// live: not ordered yet and not over.
func (c *groupCart) live() bool { s := c.state(); return s == "open" || s == "closed" }

const groupCartCols = `c.id, coalesce(c.group_id, 0), coalesce(c.msg_id, 0), c.customer_id, c.branch_id, c.brand_id, c.service_type, c.address_id,
	c.closes_at, c.status, coalesce(c.order_id, 0),
	c.msg_id IS NOT NULL AND coalesce((SELECT m.status IN ('removed', 'deleted') FROM chat_group_messages m WHERE m.id = c.msg_id), true),
	c.code, c.link_on, c.treat, coalesce(c.cap, 0), c.origin, c.store_name, c.note, clock_timestamp()`

func (c *groupCart) dest() []any {
	return []any{&c.id, &c.groupID, &c.msgID, &c.starter, &c.branchID, &c.brandID, &c.service, &c.addressID,
		&c.closesAt, &c.status, &c.orderID, &c.msgGone, &c.code, &c.linkOn, &c.treat, &c.cap, &c.origin, &c.storeName, &c.note, &c.now}
}

func loadGroupCart(ctx context.Context, q Querier, id int64, lock bool) (*groupCart, error) {
	sql := `SELECT ` + groupCartCols + ` FROM group_carts c WHERE c.id = $1`
	if lock {
		sql += ` FOR UPDATE OF c`
	}
	var c groupCart
	err := q.QueryRow(ctx, sql, id).Scan(c.dest()...)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &c, err
}

// gorderTidy ends the group orders that are over without anyone saying so:
// void when their starter did not order in time (ZQ29), cancelled when one
// started in a group lost its message or its group closed (one started on a
// store's page and sent to a group later goes on by its link). groupID 0 is
// every group. It gives how many it ended.
func gorderTidy(ctx context.Context, q Querier, groupID int64) (int, error) {
	// one started on a store's page goes on by its link when its message is
	// gone from the group, and no longer takes the group's one place: nobody
	// there sees it, and nobody could start another (review d70f746 B42-5)
	if _, err := q.Exec(ctx, `UPDATE group_carts c SET apart = true
		WHERE c.status = 'open' AND NOT c.apart AND c.origin = 'store' AND ($1 = 0 OR c.group_id = $1)
			AND EXISTS (SELECT 1 FROM chat_group_messages m WHERE m.id = c.msg_id AND m.status IN ('removed', 'deleted'))`, groupID); err != nil {
		return 0, err
	}
	tag, err := q.Exec(ctx, `UPDATE group_carts c SET ended_at = now(),
			status = CASE WHEN c.closes_at < now() - make_interval(mins => $2) THEN 'void' ELSE 'cancelled' END
		WHERE c.status = 'open' AND ($1 = 0 OR c.group_id = $1)
			AND (c.closes_at < now() - make_interval(mins => $2)
				OR c.origin = 'group' AND EXISTS (SELECT 1 FROM chat_group_messages m WHERE m.id = c.msg_id AND m.status IN ('removed', 'deleted'))
				OR c.origin = 'group' AND EXISTS (SELECT 1 FROM chat_groups g WHERE g.id = c.group_id AND g.status <> 'active'))`, groupID, gorderGraceMin)
	return int(tag.RowsAffected()), err
}

// gorderTidyMine ends a customer's own group orders in no group whose time
// passed, before counting the ones they have open (FX2).
func gorderTidyMine(ctx context.Context, q Querier, customerID int64) error {
	_, err := q.Exec(ctx, `UPDATE group_carts SET ended_at = now(), status = 'void'
		WHERE customer_id = $1 AND group_id IS NULL AND status = 'open' AND closes_at < now() - make_interval(mins => $2)`, customerID, gorderGraceMin)
	return err
}

// GroupOrderSweep ends the group orders whose time has passed (§14.5).
func (a *App) GroupOrderSweep(ctx context.Context) (int, error) { return gorderTidy(ctx, a.DB, 0) }

// gorderStore is the store a group order is ordered from, dressed as its
// brand like the store's page.
func (a *App) gorderStore(ctx context.Context, q Querier, branchID, brandID int64) (*Branch, *Brand, error) {
	b, err := readBranch(ctx, q, branchID)
	if err != nil {
		return nil, nil, err
	}
	br, err := orderBrand(ctx, q, branchID, brandID)
	if err != nil {
		return nil, nil, err
	}
	return a.forCustomer(b.forBrand(br)), br, nil
}

// gorderStart is the part of sending a message that is a group order's own,
// before the message is written: one open in a group at a time (ZQ29), a
// store anyone can open that takes such an order now, an address of the
// starter's own that the store sends to, and the words as they are kept. A
// group order started on a store's page and sent to the group (FX3) is
// checked as it is: its starter's, open, and in no group yet.
func (a *App) gorderStart(ctx context.Context, tx pgx.Tx, customerID, groupID int64, in *GroupSendIn) error {
	p := in.GOrder
	if _, err := gorderTidy(ctx, tx, groupID); err != nil {
		return err
	}
	if err := gorderOpenIn(ctx, tx, groupID); err != nil {
		return err
	}
	var kept gorderKept
	if p.Cart > 0 {
		c, err := loadGroupCart(ctx, tx, p.Cart, true)
		if err != nil {
			return err
		}
		if c.starter != customerID {
			return errGOrderStart
		}
		if c.groupID != 0 {
			return errGOrderSent
		}
		switch c.state() {
		case "open":
		case "closed":
			return errGOrderClosed
		default:
			return errGOrderOver
		}
		kept = gorderKept{S: c.storeName, N: c.note}
		if p.name != "" {
			kept.S = p.name
		}
	} else {
		if err := a.gorderCheck(ctx, tx, customerID, p); err != nil {
			return err
		}
		kept = gorderKept{S: p.name, N: p.Note}
	}
	body, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	in.Body = string(body)
	return nil
}

// errGOrderSent: the group order is in a group already
var errGOrderSent = Err(http.StatusConflict, "GORDER_SENT", "the group order is in a group already")

// gorderOpenIn refuses another group order while the group has one open.
func gorderOpenIn(ctx context.Context, q Querier, groupID int64) error {
	var open int64
	err := q.QueryRow(ctx, `SELECT id FROM group_carts WHERE group_id = $1 AND status = 'open' AND NOT apart`, groupID).Scan(&open)
	if err == nil {
		return ErrD(http.StatusConflict, "GORDER_OPEN", "the group has a group order open; finish or cancel it first", map[string]any{"id": open})
	}
	if isNoRows(err) {
		return nil
	}
	return err
}

// gorderTwice: two of a group started one at the same moment, and the other
// was first. It is said like any second one (review d70f746 B42-12: a bare
// 500).
func (a *App) gorderTwice(ctx context.Context, groupID int64, err error) error {
	if !isUnique(err, "group_carts_one_open") {
		return err
	}
	if open := gorderOpenIn(ctx, a.DB, groupID); open != nil {
		return open
	}
	return Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

// gorderNamed reads the store's name as the starter reads it into p, before
// the transaction that starts the group order. Read inside it, it took a
// second connection of the pool, and as many starting at once as the pool
// has waited for each other (review d70f746 B42-8). "" where the store
// cannot be opened, or nothing is known of it: the start says so.
func (a *App) gorderNamed(ctx context.Context, customerID int64, p *GOrderIn, lang string) error {
	p.name = ""
	brand := p.Store
	if p.Cart > 0 {
		if err := a.DB.QueryRow(ctx, `SELECT brand_id FROM group_carts WHERE id = $1`, p.Cart).Scan(&brand); isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
	}
	vs, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer", CustomerID: customerID}, []CardRef{{K: "store", ID: brand}}, lang)
	if err != nil {
		return err
	}
	if len(vs) > 0 {
		p.name = vs[0].Name
	}
	return nil
}

// gorderCheck is what starting a group order asks of the store and of where
// it goes, in a group or on the store's page (FX1): a store anyone can open
// that takes such an order now, and for a delivery an address of the
// starter's own that the store sends to. The store's name as the starter
// reads it is on p already (gorderNamed); where it is not, its own.
func (a *App) gorderCheck(ctx context.Context, tx pgx.Tx, customerID int64, p *GOrderIn) error {
	ref := CardRef{K: "store", ID: p.Store}
	ok, err := a.cardSendable(ctx, tx, cardScope{Sender: "customer", AnyStore: true}, ref)
	if err != nil {
		return err
	}
	if !ok {
		return errCardNotHere
	}
	err = tx.QueryRow(ctx, `SELECT branch_id FROM brands WHERE id = $1`, p.Store).Scan(&p.branchID)
	if isNoRows(err) {
		return errCardNotHere
	}
	if err != nil {
		return err
	}
	b, _, err := a.gorderStore(ctx, tx, p.branchID, p.Store)
	if err != nil {
		return err
	}
	if b.OnlineOff {
		return errOnlineOff
	}
	if err := a.forCustomers(b, ""); err != nil {
		return err
	}
	if !b.takesOrders() {
		return errStoreClosed
	}
	if !b.isOpen(time.Now()) {
		return Err(http.StatusConflict, "STORE_CLOSED", "the store is closed")
	}
	if p.ServiceType == "pickup" {
		if !b.PickupEnabled {
			return Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "pickup is not available")
		}
	} else {
		if !b.DeliveryEnabled {
			return Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "delivery is not available")
		}
		phone, err := customerPhone(ctx, tx, customerID)
		if err != nil {
			return err
		}
		ad, err := addressOf(ctx, tx, phone, *p.AddressID)
		if err != nil {
			return err
		}
		// where the store draws its areas on the map, the address is in one;
		// the quote looks again when the starter orders
		if b.ZoneMode == "map" {
			if ad.Lat == nil || ad.Lng == nil {
				return Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the delivery address on the map")
			}
			loc, err := locate(ctx, tx, b, LatLng{*ad.Lat, *ad.Lng})
			if err != nil {
				return err
			}
			if loc.Zone == nil {
				return ErrD(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this location is outside the delivery area",
					map[string]any{"nearest": loc.Nearest})
			}
		}
	}
	if p.name == "" {
		p.name = b.Name
	}
	return nil
}

// gorderStarted keeps the group order of the message just written. Its
// starter is its first person from the start, whatever they add. One started
// on a store's page becomes the group's from now on (its link goes on).
func gorderStarted(ctx context.Context, tx pgx.Tx, customerID, groupID, msgID int64, p *GOrderIn) error {
	if p.Cart > 0 {
		tag, err := tx.Exec(ctx, `UPDATE group_carts SET group_id = $2, msg_id = $3 WHERE id = $1 AND group_id IS NULL`, p.Cart, groupID, msgID)
		if err == nil && tag.RowsAffected() == 0 {
			err = errGOrderSent
		}
		return err
	}
	// the store's name is on it too: what growth lines are titled with, the
	// message's own words being sealed (review d70f746 B42-21)
	_, err := gorderInsert(ctx, tx, customerID, groupID, msgID, p, p.name, "")
	return err
}

// gorderInsert writes a new group order and its starter as its first person,
// with a link of its own (FX3). groupID and msgID 0: started on a store's
// page, its store's name and its words kept on it.
func gorderInsert(ctx context.Context, tx pgx.Tx, customerID, groupID, msgID int64, p *GOrderIn, storeName, note string) (int64, error) {
	origin := "group"
	if groupID == 0 {
		origin = "store"
	}
	var cap *int64
	if p.Treat && p.Cap > 0 {
		cap = &p.Cap
	}
	var id int64
	for tries := 0; ; tries++ {
		// no store's run has it either (review d70f746 B42-18)
		code, err := newRunCode(ctx, tx)
		if err != nil {
			return 0, err
		}
		err = tx.QueryRow(ctx, `INSERT INTO group_carts (group_id, msg_id, customer_id, branch_id, brand_id, service_type, address_id, closes_at,
				code, treat, cap, origin, store_name, note)
			VALUES (nullif($1, 0), nullif($2, 0), $3, $4, $5, $6, $7, now() + make_interval(mins => $8), $9, $10, $11, $12, $13, $14)
			ON CONFLICT (code) DO NOTHING RETURNING id`,
			groupID, msgID, customerID, p.branchID, p.Store, p.ServiceType, p.AddressID, p.Minutes, code, p.Treat, cap, origin,
			cutText(storeName, 200), note).Scan(&id)
		if err == nil {
			break
		}
		if !isNoRows(err) {
			return 0, err
		}
		if tries >= 5 {
			return 0, Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO group_cart_payers (cart_id, customer_id, pos) VALUES ($1, $2, 0)`, id, customerID)
	return id, err
}

// newGoCode is a link's code, /go/<code> (FX3): 8 letters and digits that
// are not mistaken for one another.
func newGoCode() string {
	b := make([]byte, 8)
	for i := range b {
		b[i] = groupCodeLetters[rand.IntN(len(groupCodeLetters))]
	}
	return string(b)
}

// gorderAlone: so many group orders in no group one customer has open (FX2)
const gorderAlone = 2

// gorderOpen is one of a customer's own group orders still open: which, and
// of which store.
type gorderOpen struct {
	ID    int64  `json:"id"`
	Store string `json:"store"`
}

// GroupOrderStart is a customer starting a group order on a store's page
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX1): the same as in a group, but in
// none; its starter sends its link to whom they like (FX3), or sends it to
// one of their groups later. One has two such open at most (FX2).
func (a *App) GroupOrderStart(ctx context.Context, customerID int64, in GOrderIn, lang string) (*GOrderView, error) {
	in.Cart = 0
	if err := in.clean(); err != nil {
		return nil, err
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
	if err := a.gorderNamed(ctx, customerID, &in, lang); err != nil {
		return nil, err
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('gorder:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		if err := gorderTidyMine(ctx, tx, customerID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, store_name FROM group_carts WHERE customer_id = $1 AND group_id IS NULL AND status = 'open'
			ORDER BY id`, customerID)
		if err != nil {
			return err
		}
		open, err := pgx.CollectRows(rows, pgx.RowToStructByPos[gorderOpen])
		if err != nil {
			return err
		}
		if n := len(open); n >= gorderAlone {
			// which ones they are: their pages are where they are ordered or
			// cancelled, and nothing else led to them (review d70f746 B42-14)
			return ErrD(http.StatusConflict, "GORDER_MANY", fmt.Sprintf("you have %d group orders open; order or cancel one first", n),
				map[string]any{"limit": gorderAlone, "open": open})
		}
		if err := a.gorderCheck(ctx, tx, customerID, &in); err != nil {
			return err
		}
		if id, err = gorderInsert(ctx, tx, customerID, 0, 0, &in, in.name, in.Note); err != nil {
			return err
		}
		return fromRunCode(ctx, tx, id, in.Code)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, id, lang)
}

// ---- who stands where in a group order ----

// cartPerson is one of a group order's people as group_cart_people keeps
// them: how they came in (its link, or its group), the name they took for
// it, and whether its starter put them out (FX5–FX7).
type cartPerson struct {
	via, nick string
	out       bool
}

// gorderSeat is a reader of a group order and where they stand in it.
type gorderSeat struct {
	c  *groupCart
	g  *chatGroup // its group; nil while it is in none
	me int64
	// member: in its group now; payer: put goods into it
	member, payer bool
	p             *cartPerson
}

func (s *gorderSeat) starter() bool { return s.me != 0 && s.c.starter == s.me }
func (s *gorderSeat) out() bool     { return s.p != nil && s.p.out }

// linked: came in by its link, and is not put out
func (s *gorderSeat) linked() bool { return s.p != nil && s.p.via == "link" && !s.p.out }

// in: may put goods into it while it takes them: a member of its active
// group, one who came in by its link, or its starter when it was started on
// a store's page; never one put out of it.
func (s *gorderSeat) in() bool {
	if s.out() {
		return false
	}
	return s.member && s.g != nil && s.g.active() || s.linked() || s.starter() && s.c.origin == "store"
}

// sees: may read its page (FX8): its starter, a member of its group, one who
// put goods into it, and one who came in by its link until it is ordered.
func (s *gorderSeat) sees() bool {
	return !s.out() && (s.starter() || s.member || s.payer || s.linked() && s.c.status != "ordered")
}

func (a *App) gorderSeatOf(ctx context.Context, q Querier, customerID int64, c *groupCart) (*gorderSeat, error) {
	s := &gorderSeat{c: c, me: customerID}
	if c.groupID != 0 {
		g, err := loadOwnGroup(ctx, q, c.groupID, false)
		if err != nil {
			return nil, err
		}
		s.g = g
		if customerID != 0 {
			m, err := loadMember(ctx, q, c.groupID, customerID)
			if err != nil {
				return nil, err
			}
			s.member = m.in()
		}
	}
	if customerID == 0 {
		return s, nil
	}
	var p cartPerson
	var have bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_cart_payers WHERE cart_id = $1 AND customer_id = $2),
			coalesce(x.via, ''), coalesce(x.nick, ''), x.out_at IS NOT NULL, x.cart_id IS NOT NULL
		FROM (SELECT 1) one LEFT JOIN group_cart_people x ON x.cart_id = $1 AND x.customer_id = $2`, c.id, customerID).
		Scan(&s.payer, &p.via, &p.nick, &p.out, &have); err != nil {
		return nil, err
	}
	if have {
		s.p = &p
	}
	return s, nil
}

// gorderFor is the group order for one who looks at it or acts on it: its
// starter, a member of its group, one who came in by its link (until it is
// ordered), or one who put goods into it (who may have left the group since
// and still owes for them). One its starter put out learns that (FX7);
// anyone else learns nothing of it, not even that it is there.
func (a *App) gorderFor(ctx context.Context, q Querier, customerID, cartID int64, lock bool) (*gorderSeat, error) {
	c, err := loadGroupCart(ctx, q, cartID, lock)
	if err != nil {
		return nil, err
	}
	s, err := a.gorderSeatOf(ctx, q, customerID, c)
	if err != nil {
		return nil, err
	}
	if s.out() {
		return nil, errGOrderOut
	}
	if !s.sees() {
		return nil, ErrNotFound
	}
	return s, nil
}

// gorderTouch has the pages of the group read the group order's card again
// (one in no group has no card: its page reads it again by itself).
func gorderTouch(ctx context.Context, tx pgx.Tx, s *gorderSeat) error {
	if s.c.msgID == 0 || s.g == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET changed_at = now() WHERE id = $1`, s.c.msgID); err != nil {
		return err
	}
	return groupNotify(ctx, tx, s.g)
}

// GroupOrderMine puts a member's goods into a group order: the lines given
// are all of theirs from now on, none takes them out of it. Each one changes
// their own lines only, while it takes goods (§11.2).
func (a *App) GroupOrderMine(ctx context.Context, customerID, cartID int64, items []QuoteLineInput, lang string) (*GOrderView, error) {
	if len(items) > gorderLinesEach {
		return nil, ErrValidation(fmt.Sprintf("one person adds %d lines at most", gorderLinesEach))
	}
	for i := range items {
		// the baskets are the starter's to set as they order
		items[i].Basket = 0
	}
	// a line's note is read by everyone of it, and by whoever opens its link,
	// like the note for the whole of it (review d70f746 B42-15). Looked at
	// before the transaction: the words are read by a connection of their own,
	// and with many adding at once each held one and waited for another
	// (review bea0966 B34…B44-3)
	for _, it := range items {
		if err := a.ownTextOK(ctx, it.Note, lineNoteMax, false); err != nil {
			return nil, err
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderFor(ctx, tx, customerID, cartID, true)
		if err != nil {
			return err
		}
		c := st.c
		if !st.in() {
			if st.member && st.g != nil && !st.g.active() {
				return errGroupGone
			}
			return errNotMember
		}
		switch c.state() {
		case "open":
		case "closed":
			return errGOrderClosed
		default:
			return errGOrderOver
		}
		// each line as the store sells it now: what is sold out, or chosen
		// wrongly, is said to the one adding it
		var lines []QuoteLine
		if len(items) > 0 {
			b, br, err := a.gorderStore(ctx, tx, c.branchID, c.brandID)
			if err != nil {
				return err
			}
			if lines, _, err = priceLinesOn(ctx, tx, b.ID, br, c.service, items, nil); err != nil {
				return err
			}
		}
		// what one may put in on a starter's treat, at the goods' own prices
		// with their options; it stops a line and changes no money (FX9, HD8)
		if c.treat && c.cap > 0 && customerID != c.starter {
			var sum int64
			for _, l := range lines {
				sum += l.LineTotal
			}
			if sum > c.cap {
				return ErrD(http.StatusConflict, "GORDER_CAP", "that is more than the starter treats each one to",
					map[string]any{"cap": c.cap})
			}
		}
		var payer bool
		var people, others int
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_cart_payers WHERE cart_id = $1 AND customer_id = $2),
				(SELECT count(*) FROM group_cart_payers WHERE cart_id = $1),
				(SELECT count(*) FROM group_cart_items WHERE cart_id = $1 AND customer_id <> $2)`, cartID, customerID).
			Scan(&payer, &people, &others); err != nil {
			return err
		}
		if len(items) > 0 && !payer && people >= gorderPeople {
			return errGOrderFull
		}
		if others+len(items) > gorderLines {
			return ErrValidation(fmt.Sprintf("a group order has %d lines at most", gorderLines))
		}
		if _, err := tx.Exec(ctx, `DELETE FROM group_cart_items WHERE cart_id = $1 AND customer_id = $2`, cartID, customerID); err != nil {
			return err
		}
		for i, it := range items {
			shown, _ := json.Marshal(lines[i])
			if _, err := tx.Exec(ctx, `INSERT INTO group_cart_items (cart_id, customer_id, item_id, qty, option_ids, note, note_tag_ids, line)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, cartID, customerID, it.ItemID, it.Qty, int64s(it.OptionIDs), it.Note,
				int64s(it.NoteTagIDs), shown); err != nil {
				return err
			}
		}
		switch {
		case len(items) > 0 && !payer:
			// a number is one person's for good: given again to the next one, an
			// older page or a request sent twice put the wrong one out
			// (review d70f746 B42-1)
			if _, err := tx.Exec(ctx, `WITH n AS (UPDATE group_carts SET next_pos = next_pos + 1 WHERE id = $1 RETURNING next_pos - 1 AS pos)
				INSERT INTO group_cart_payers (cart_id, customer_id, pos) SELECT $1, $2, pos FROM n`, cartID, customerID); err != nil {
				return err
			}
		case len(items) == 0 && payer && c.starter != customerID:
			// one who took everything out again is no person of it (HD7);
			// the starter can still put them out (GOrderView.Came)
			if err := gorderKeep(ctx, tx, cartID, customerID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM group_cart_payers WHERE cart_id = $1 AND customer_id = $2`, cartID, customerID); err != nil {
				return err
			}
		}
		return gorderTouch(ctx, tx, st)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

func int64s(v []int64) []int64 {
	if v == nil {
		return []int64{}
	}
	return v
}

// gorderStarter is the group order for what only its starter does.
func (a *App) gorderStarter(ctx context.Context, tx pgx.Tx, customerID, cartID int64) (*gorderSeat, error) {
	s, err := a.gorderFor(ctx, tx, customerID, cartID, true)
	if err != nil {
		return nil, err
	}
	if !s.starter() {
		return nil, errGOrderStart
	}
	return s, nil
}

// GroupOrderClose stops a group order taking goods before its time: its
// starter goes to order (§11.2 step 4).
func (a *App) GroupOrderClose(ctx context.Context, customerID, cartID int64, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		c := st.c
		switch c.state() {
		case "closed":
			return nil // closed already: the same again
		case "open":
		default:
			return errGOrderOver
		}
		if _, err := tx.Exec(ctx, `UPDATE group_carts SET closes_at = now() WHERE id = $1`, cartID); err != nil {
			return err
		}
		return gorderTouch(ctx, tx, st)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// GroupOrderCancel is its starter calling a group order off before it is
// ordered. Once ordered it is an order like any other, cancelled as one.
func (a *App) GroupOrderCancel(ctx context.Context, customerID, cartID int64, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		c := st.c
		switch c.state() {
		case "cancelled", "void":
			return nil
		case "ordered":
			return ErrInvalidState("the group order was placed; cancel the order itself")
		}
		if _, err := tx.Exec(ctx, `UPDATE group_carts SET status = 'cancelled', ended_at = now() WHERE id = $1`, cartID); err != nil {
			return err
		}
		return gorderTouch(ctx, tx, st)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// GroupOrderRemove is the starter taking a line out of a group order not
// ordered yet, anyone's: what sold out since, or what they will not pay for
// (ZQ30).
func (a *App) GroupOrderRemove(ctx context.Context, customerID, cartID, lineID int64, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		c := st.c
		if !c.live() {
			return errGOrderOver
		}
		var whose int64
		err = tx.QueryRow(ctx, `DELETE FROM group_cart_items WHERE id = $1 AND cart_id = $2 RETURNING customer_id`, lineID, cartID).Scan(&whose)
		if isNoRows(err) {
			return nil // gone already
		}
		if err != nil {
			return err
		}
		if whose != c.starter {
			if err := gorderKeep(ctx, tx, cartID, whose); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM group_cart_payers p WHERE p.cart_id = $1 AND p.customer_id = $2
				AND NOT EXISTS (SELECT 1 FROM group_cart_items i WHERE i.cart_id = p.cart_id AND i.customer_id = p.customer_id)`, cartID, whose); err != nil {
				return err
			}
		}
		return gorderTouch(ctx, tx, st)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// gorderKeep writes down one of a group order who came without its link (a
// member of its group), so that its starter can put them out when nothing of
// theirs is in it.
func gorderKeep(ctx context.Context, tx pgx.Tx, cartID, customerID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO group_cart_people (cart_id, customer_id, via) VALUES ($1, $2, 'group')
		ON CONFLICT (cart_id, customer_id) DO NOTHING`, cartID, customerID)
	return err
}

// GroupOrderPaid is the starter noting that one of the people gave them
// their part, or taking the note back. It is a note and nothing more: the
// platform never holds that money (§11.2 step 5).
func (a *App) GroupOrderPaid(ctx context.Context, customerID, cartID int64, pos int, paid bool, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		if st.c.status != "ordered" {
			return ErrInvalidState("the group order is not placed yet")
		}
		if st.c.treat {
			return ErrInvalidState("nobody owes anything on a treat")
		}
		tag, err := tx.Exec(ctx, `UPDATE group_cart_payers p SET paid_at = CASE WHEN $4 THEN coalesce(p.paid_at, now()) END
			WHERE p.cart_id = $1 AND p.customer_id <> $2 AND p.pos = $3`, cartID, customerID, pos, paid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// ---- what each one owes ----

// gorderSplit is what each person of a group order owes its starter now
// (docs/USER_GROUP_DESIGN.md §12, docs/PRICING_CHECK.md HD3–HD7), read
// from nothing but the order's own lines, its total and its refunds.
type gorderSplit struct {
	// total: what the order comes to now, its amount to pay less what was
	// refunded since
	total int64
	// who: the people, the starter first, then as they came into it
	who    []int64
	people []pricing.GroupPerson
	due    []int64
	whole  int64
	// dead: the order was refused or cancelled, nobody owes anything
	dead bool
	// treat: its starter treats everyone (FX9): due is then what each one's
	// part comes to, and nobody owes it (HD8)
	treat bool
	// refunds: how each refund came off whose goods (HD6)
	refunds []gorderRefund
}

// owes is what each person owes the starter now (the starter: their own
// part of the order), in the order of who: their part as the split reads
// it, or on a treat the whole order for the starter and nothing for the
// others (HD8). It adds up to total either way (HD5).
func (s *gorderSplit) owes() []int64 {
	if !s.treat {
		return s.due
	}
	return pricing.GroupTreat(s.total, len(s.who))
}

func (s *gorderSplit) of(customerID int64) int {
	for i, id := range s.who {
		if id == customerID {
			return i
		}
	}
	return -1
}

// gorderRefund is a refund of a group order's order as the split reads it
// (HD6): the lines it gave portions of back, what those portions came to in
// the order, and what of the refund came off each.
type gorderRefund struct {
	id, amount           int64
	lines, portions, off []int64
}

// gorderLineSQL reads the lines of a group order's order that are still on
// it: who added each (nobody named: its starter), what the whole line comes
// to in the order (its amount, less the discounts shared onto it, plus its
// share of the service charge and, where tax is on top, of the tax), and how
// many portions it has.
const gorderLineSQL = `SELECT i.id, coalesce(i.added_by, 0), i.line_total - i.discount_share + i.service_share
		+ CASE WHEN o.tax_inclusive THEN 0 ELSE i.tax_share END, i.qty, i.is_gift
	FROM order_items i JOIN orders o ON o.id = i.order_id
	WHERE i.order_id = $1 AND i.prep_status <> 'cancelled' ORDER BY i.id`

func gorderSplitOf(ctx context.Context, q Querier, cartID, orderID int64) (*gorderSplit, error) {
	var s gorderSplit
	var status string
	if err := q.QueryRow(ctx, `SELECT o.total - coalesce((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = o.id), 0),
		o.acceptance_status, coalesce((SELECT c.treat FROM group_carts c WHERE c.id = $2), false)
		FROM orders o WHERE o.id = $1`, orderID, cartID).Scan(&s.total, &status, &s.treat); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT customer_id FROM group_cart_payers WHERE cart_id = $1 ORDER BY pos`, cartID)
	if err != nil {
		return nil, err
	}
	if s.who, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
		return nil, err
	}
	s.people, s.due = make([]pricing.GroupPerson, len(s.who)), make([]int64, len(s.who))
	if s.dead = status == "rejected" || status == "cancelled"; s.dead || len(s.who) == 0 {
		s.total = 0
		return &s, nil
	}
	type line struct {
		id, share int64
		qty, left int
		gift      bool
		k         int // whose it is, among the people
	}
	var lines []*line
	byID := map[int64]*line{}
	rows, err = q.Query(ctx, gorderLineSQL, orderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l line
		var by int64
		if err := rows.Scan(&l.id, &by, &l.share, &l.qty, &l.gift); err != nil {
			rows.Close()
			return nil, err
		}
		// a line nobody is named for is the starter's: what they added
		// themselves, and what they added to the order afterwards
		l.k, l.left = max(0, s.of(by)), l.qty
		lines, byID[l.id] = append(lines, &l), &l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the refunds in the order they were made (HD6): each comes off the
	// portions it gave back, and what it did not give back for them stays
	// with those who added them
	rows, err = q.Query(ctx, `SELECT id, amount, lines FROM order_refunds WHERE order_id = $1 ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r gorderRefund
		var raw []byte
		if err := rows.Scan(&r.id, &r.amount, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var back []RefundLine
		_ = json.Unmarshal(raw, &back)
		slices.SortFunc(back, func(a, b RefundLine) int { return cmp.Compare(a.ItemID, b.ItemID) })
		for _, x := range back {
			l := byID[x.ItemID]
			if l == nil || x.Qty <= 0 {
				continue
			}
			before := pricing.GroupLineGoods(l.share, l.qty, l.left)
			l.left = max(0, l.left-x.Qty)
			r.lines = append(r.lines, l.id)
			r.portions = append(r.portions, before-pricing.GroupLineGoods(l.share, l.qty, l.left))
		}
		r.off, _ = pricing.GroupRefund(r.amount, r.portions)
		for i, id := range r.lines {
			s.people[byID[id].k].Goods += r.portions[i] - r.off[i]
		}
		s.refunds = append(s.refunds, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, l := range lines {
		s.people[l.k].Goods += pricing.GroupLineGoods(l.share, l.qty, l.left)
		// a gift comes with a line bought: by itself it makes nobody a head
		if l.left > 0 && !l.gift {
			s.people[l.k].Head = true
		}
	}
	s.due, s.whole = pricing.GroupSplit(s.total, s.people)
	return &s, nil
}

// gorderPlaced is the group order's part of placing its order, in the
// order's transaction after its lines and their shares are written: the cart
// is the order's from now on, and what each one owes now is kept as what
// they owed when it was placed (the pages' "原来").
func gorderPlaced(ctx context.Context, tx pgx.Tx, cartID, orderID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE orders SET group_cart_id = $2 WHERE id = $1`, orderID, cartID); err != nil {
		return wrap("group order", err)
	}
	var groupID, msgID int64
	if err := tx.QueryRow(ctx, `UPDATE group_carts SET status = 'ordered', order_id = $2, ended_at = now(), closes_at = least(closes_at, now())
		WHERE id = $1 AND status = 'open' RETURNING coalesce(group_id, 0), coalesce(msg_id, 0)`, cartID, orderID).Scan(&groupID, &msgID); err != nil {
		return wrap("group order", err)
	}
	s, err := gorderSplitOf(ctx, tx, cartID, orderID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE group_cart_payers p SET owed = x.due
		FROM unnest($2::bigint[], $3::bigint[]) AS x(id, due) WHERE p.cart_id = $1 AND p.customer_id = x.id`, cartID, s.who, s.owes()); err != nil {
		return wrap("group order", err)
	}
	if msgID == 0 {
		// in no group: its page reads it again by itself
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET changed_at = now() WHERE id = $1`, msgID); err != nil {
		return err
	}
	return notify(ctx, tx, Event{GroupID: groupID})
}

// gorderQuote is a group order's cart as the lines of its starter's quote:
// the people in the order they came, each one's lines as they added them,
// and next to every line who added it. Only its starter orders it, from the
// store it was started for, the way it was started for, once it takes no
// more goods.
func gorderQuote(ctx context.Context, q Querier, cartID int64, phone string, branchID, brandID int64, service string) ([]QuoteLineInput, []int64, error) {
	c, err := loadGroupCart(ctx, q, cartID, false)
	if err == ErrNotFound {
		return nil, nil, errGOrderOver
	}
	if err != nil {
		return nil, nil, err
	}
	var starter string
	if err := q.QueryRow(ctx, `SELECT phone FROM customers WHERE id = $1`, c.starter).Scan(&starter); err != nil {
		return nil, nil, err
	}
	if phone == "" || starter != phone {
		return nil, nil, errGOrderStart
	}
	switch c.state() {
	case "closed":
	case "open":
		return nil, nil, Err(http.StatusConflict, "GORDER_TAKING", "the group order still takes goods; close it before ordering")
	default:
		return nil, nil, errGOrderOver
	}
	if c.branchID != branchID || c.brandID != brandID {
		return nil, nil, ErrValidation("the group order is for another store")
	}
	if c.service != service {
		return nil, nil, ErrValidation("the group order was started for " + c.service)
	}
	rows, err := q.Query(ctx, `SELECT i.customer_id, i.item_id, i.qty, i.option_ids, i.note, i.note_tag_ids
		FROM group_cart_items i JOIN group_cart_payers p ON p.cart_id = i.cart_id AND p.customer_id = i.customer_id
		WHERE i.cart_id = $1 ORDER BY p.pos, i.id`, cartID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items, by := []QuoteLineInput{}, []int64{}
	for rows.Next() {
		var who int64
		var it QuoteLineInput
		if err := rows.Scan(&who, &it.ItemID, &it.Qty, &it.OptionIDs, &it.Note, &it.NoteTagIDs); err != nil {
			return nil, nil, err
		}
		// as a quote keeps them: nothing chosen is no list
		if len(it.OptionIDs) == 0 {
			it.OptionIDs = nil
		}
		if len(it.NoteTagIDs) == 0 {
			it.NoteTagIDs = nil
		}
		items, by = append(items, it), append(by, who)
	}
	return items, by, rows.Err()
}

// ---- reading ----

// GOrderCard is a group order on its message, as the reader sees it now.
type GOrderCard struct {
	ID          int64  `json:"id"`
	Store       string `json:"store"`
	Logo        string `json:"logo,omitempty"`
	ServiceType string `json:"service_type"`
	Note        string `json:"note,omitempty"`
	// State: open, closed (it takes no more goods, its starter is to
	// order), ordered, cancelled, void
	State    string    `json:"state"`
	ClosesAt time.Time `json:"closes_at"`
	// People: how many put goods into it; Mine: the reader is one of them;
	// Starter: the reader started it
	People  int  `json:"people"`
	Mine    bool `json:"mine,omitempty"`
	Starter bool `json:"starter,omitempty"`
	// Currency: the store's (the order's, once ordered)
	Currency string `json:"currency,omitempty"`
	// once ordered: the order's number, and what the reader owes the starter
	// now (the starter: what the others owe them together)
	OrderNo string `json:"order_no,omitempty"`
	Due     *int64 `json:"due,omitempty"`
	// Treat: its starter treats everyone, nobody owes them (FX9, FX10)
	Treat bool `json:"treat,omitempty"`
}

// GOrderView is a group order's page.
type GOrderView struct {
	GOrderCard
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
	// Slug: the store's page, where goods are added
	Slug string `json:"slug,omitempty"`
	// VoidAt: when it is void unless its starter orders (open and closed)
	VoidAt *time.Time `json:"void_at,omitempty"`
	// CanAdd: the reader may put goods into it now
	CanAdd bool           `json:"can_add,omitempty"`
	People []GOrderPerson `json:"people_list"`
	// Came: who is of it with no goods in it, for its starter to put out
	// (FX7): each came in by its link or took a name in it
	Came []GOrderGuest `json:"came,omitempty"`
	// MyItems: the reader's own lines as a cart holds them, to change
	MyItems []QuoteLineInput `json:"my_items"`
	// Subtotal: what the goods in it come to at the prices they were added
	// at (before it is ordered; the order's own amounts after)
	Subtotal int64 `json:"subtotal"`
	// AddressID: where the starter said it goes (the starter alone); Place,
	// the name of that place, for everyone of it (FX5)
	AddressID *int64 `json:"address_id,omitempty"`
	Place     string `json:"place,omitempty"`
	// Origin: group (started in a group) or store (on a store's page, FX1)
	Origin string `json:"origin"`
	// StarterName: the name its starter goes by in it; MyNick, the reader's (FX6)
	StarterName string `json:"starter_name"`
	MyNick      string `json:"my_nick,omitempty"`
	// Cap: on a treat, the most each other one may add (0: no cap)
	Cap int64 `json:"cap,omitempty"`
	// Code: its link's code, and whether the link lets people in (the starter alone, FX3, FX4)
	Code   string `json:"code,omitempty"`
	LinkOn bool   `json:"link_on,omitempty"`
	// once ordered
	Order *GOrderOrder `json:"order,omitempty"`
}

// GOrderGuest is one of a group order who has put nothing into it (or whose
// goods are all gone): ID names them to the starter's button, and nothing
// else does.
type GOrderGuest struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// GOrderPerson is one who put goods into a group order.
type GOrderPerson struct {
	// Pos: where they stand in it (0 is its starter), to name them to the
	// starter's buttons; Handle, their community page (to its group alone)
	Pos     int          `json:"pos"`
	Handle  string       `json:"handle,omitempty"`
	Name    string       `json:"name"`
	Avatar  bool         `json:"avatar,omitempty"`
	Me      bool         `json:"me,omitempty"`
	Starter bool         `json:"starter,omitempty"`
	Lines   []GOrderLine `json:"lines"`
	// Lv: their level, to its group alone like their page (DJ37)
	Lv int `json:"lv,omitempty"`
	// Subtotal: their lines at the prices they were added at (not ordered yet)
	Subtotal int64 `json:"subtotal"`
	// once ordered (HD3–HD5): Goods, their lines in the order after the
	// discounts shared onto them; Share, their part of what is on nobody's
	// lines (the fees); Due = Goods + Share, what they owe the starter now
	// (the starter: their own part of the order); Was, what it was when the
	// order was placed, when it changed since (HD6)
	Goods int64  `json:"goods"`
	Share int64  `json:"share"`
	Due   int64  `json:"due"`
	Was   *int64 `json:"was,omitempty"`
	// Paid: the starter noted their part as received (the starter and they
	// themselves see it, nobody else)
	Paid *bool `json:"paid,omitempty"`
	// Spent: on a treat, what their part came to (HD3–HD7), which nobody
	// owes: the starter alone sees it (FX10, HD8)
	Spent *int64 `json:"spent,omitempty"`
}

// GOrderLine is a line of a group order: in the cart as it was added, in
// the order as the order has it.
type GOrderLine struct {
	// ID: the cart's line, for the starter to take out (not ordered yet)
	ID        int64         `json:"id,omitempty"`
	ItemID    int64         `json:"item_id"`
	Name      string        `json:"name"`
	NameEn    string        `json:"name_en,omitempty"`
	Qty       int           `json:"qty"`
	UnitPrice int64         `json:"unit_price"`
	LineTotal int64         `json:"line_total"`
	Options   []LineOption  `json:"options"`
	Note      string        `json:"note,omitempty"`
	NoteTags  []LineNoteTag `json:"note_tags,omitempty"`
	Gift      bool          `json:"gift,omitempty"`
	// once ordered: Back, how many portions were refunded; Gone, the line
	// was taken off the order
	Back int  `json:"back,omitempty"`
	Gone bool `json:"gone,omitempty"`
}

// GOrderOrder is the order of a group order as its people follow it: how
// far it is, never where the rider is or how to reach the starter.
type GOrderOrder struct {
	PublicNo string `json:"public_no"`
	// Status: how far it is, as the customer's own order list says it
	// (DisplayStatus)
	Status string `json:"status"`
	// AwaitingPayer: a friend was asked to pay it first (docs/PAY_FOR_ME_DESIGN.md DF3)
	AwaitingPayer bool      `json:"awaiting_payer,omitempty"`
	PlacedAt      time.Time `json:"placed_at"`
	// Total: the order's amount to pay; Refunded: what was given back since
	Total    int64 `json:"total"`
	Refunded int64 `json:"refunded,omitempty"`
	// Whole: the part of it on nobody's lines, shared by head (HD4)
	Whole int64 `json:"whole"`
	// Token opens the order's page: the starter's alone
	Token string `json:"token,omitempty"`
}

// gorderCards reads the cards of the group orders of these messages for the
// reader, by message. words gives a message's kept words.
func (a *App) gorderCards(ctx context.Context, q Querier, msgIDs []int64, r groupReader, words func(msgID int64) string) (map[int64]*GOrderCard, error) {
	out := map[int64]*GOrderCard{}
	if len(msgIDs) == 0 {
		return out, nil
	}
	cards, err := a.gorderCardsWhere(ctx, q, `c.msg_id = ANY($1)`, msgIDs, r, words)
	if err != nil {
		return nil, err
	}
	for _, x := range cards {
		out[x.c.msgID] = x.v
	}
	return out, nil
}

type gorderCardOf struct {
	c *groupCart
	v *GOrderCard
}

// gorderCardsWhere reads the cards of the group orders the condition picks
// (on $1) for the reader. A group order started in a group keeps its store's
// name and its words on its message (words reads them), one started on a
// store's page on itself.
func (a *App) gorderCardsWhere(ctx context.Context, q Querier, where string, arg any, r groupReader, words func(msgID int64) string) ([]gorderCardOf, error) {
	rows, err := q.Query(ctx, `SELECT `+groupCartCols+`,
			(SELECT count(*) FROM group_cart_payers p WHERE p.cart_id = c.id
				AND (c.status = 'ordered' OR EXISTS (SELECT 1 FROM group_cart_items i WHERE i.cart_id = c.id AND i.customer_id = p.customer_id))),
			EXISTS (SELECT 1 FROM group_cart_items i WHERE i.cart_id = c.id AND i.customer_id = $2)
				OR c.status = 'ordered' AND c.customer_id <> $2 AND EXISTS (SELECT 1 FROM group_cart_payers p WHERE p.cart_id = c.id AND p.customer_id = $2),
			coalesce(o.public_no, ''), coalesce(o.currency, (SELECT b.currency FROM branches b WHERE b.id = c.branch_id), ''),
			coalesce((SELECT br.name FROM brands br WHERE br.id = c.brand_id), '')
		FROM group_carts c LEFT JOIN orders o ON o.id = c.order_id WHERE `+where+` ORDER BY c.id`, arg, r.CustomerID)
	if err != nil {
		return nil, err
	}
	var out []gorderCardOf
	var brands []CardRef
	var named []string
	for rows.Next() {
		c := &groupCart{}
		v := &GOrderCard{}
		var brand string
		if err := rows.Scan(append(c.dest(), &v.People, &v.Mine, &v.OrderNo, &v.Currency, &brand)...); err != nil {
			rows.Close()
			return nil, err
		}
		v.ID, v.Store, v.Note, v.ServiceType, v.State, v.ClosesAt = c.id, c.storeName, c.note, c.service, c.state(), c.closesAt
		v.Starter = r.CustomerID != 0 && c.starter == r.CustomerID
		v.Treat = c.treat
		out, brands, named = append(out, gorderCardOf{c, v}), append(brands, CardRef{K: "store", ID: c.brandID}), append(named, brand)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the store and the note a group's order was started with are in its
	// message, which words may read by a query of its own: after the rows,
	// not while they hold a connection
	for i, x := range out {
		if x.c.origin != "group" {
			continue
		}
		k := &gorderKept{}
		if x.c.msgID != 0 {
			k = readGOrder(words(x.c.msgID))
		}
		if k.S == "" {
			// its message is gone with the group's old words
			k.S = named[i]
		}
		x.v.Store, x.v.Note = k.S, k.N
	}
	if len(out) == 0 {
		return out, nil
	}
	// the store as it is named and pictured now, where its card still opens
	views, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer", CustomerID: r.CustomerID}, brands, r.Lang)
	if err != nil {
		return nil, err
	}
	store := map[int64]CardView{}
	for _, cv := range views {
		store[cv.ID] = cv
	}
	for _, x := range out {
		c, v := x.c, x.v
		if cv, ok := store[c.brandID]; ok {
			v.Logo = cv.Logo
			if cv.Name != "" {
				v.Store = cv.Name
			}
		}
		if c.status != "ordered" || r.CustomerID == 0 {
			continue
		}
		// what the reader owes now; the starter, what the others owe them
		// (on a treat nobody owes anything, and the card says none, FX10)
		s, err := gorderSplitOf(ctx, q, c.id, c.orderID)
		if err != nil {
			return nil, err
		}
		if s.dead {
			v.State = "cancelled"
			continue
		}
		i := s.of(r.CustomerID)
		if i < 0 || s.treat {
			continue
		}
		due := s.due[i]
		if v.Starter {
			due = s.total - s.due[i]
		}
		v.Due = &due
	}
	return out, nil
}

// gorderNames are the names the people of a group order go by in it (FX6):
// the name each took for it, else their name in its group, else their
// community name. The name one has in a group is the group's: only a reader
// who is of it (ofGroup) gets it, one who came by the link reads the
// community name (FX5; review d70f746 B42-10).
func gorderNames(ctx context.Context, q Querier, c *groupCart, ids []int64, faces map[int64]PostFace, ofGroup bool) (map[int64]string, error) {
	out := map[int64]string{}
	for _, id := range ids {
		out[id] = faces[id].Name
	}
	if c.groupID != 0 && ofGroup {
		nicks, err := ownNames(ctx, q, c.groupID, ids)
		if err != nil {
			return nil, err
		}
		for id, n := range nicks {
			if n.Nick != "" {
				out[id] = n.Nick
			}
		}
	}
	rows, err := q.Query(ctx, `SELECT customer_id, nick FROM group_cart_people WHERE cart_id = $1 AND customer_id = ANY($2) AND nick <> ''`, c.id, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var nick string
		if err := rows.Scan(&id, &nick); err != nil {
			return nil, err
		}
		out[id] = nick
	}
	return out, rows.Err()
}

// gorderPlace is where a group order goes as anyone of it may read it: the
// place's name alone, never its unit or the line under it (FX5).
func gorderPlace(ctx context.Context, q Querier, c *groupCart) (string, error) {
	var place string
	if c.orderID != 0 {
		// where the order goes: its starter may have picked another address
		// as they ordered (review d70f746 B42-11)
		err := q.QueryRow(ctx, `SELECT place_name FROM orders WHERE id = $1`, c.orderID).Scan(&place)
		return place, err
	}
	if c.addressID == nil {
		return "", nil
	}
	err := q.QueryRow(ctx, `SELECT place_name FROM customer_addresses WHERE id = $1`, *c.addressID).Scan(&place)
	if isNoRows(err) {
		return "", nil
	}
	return place, err
}

// GroupOrder is a group order's page as the reader sees it: who put what
// into it, and once ordered how far the order is and what each one owes its
// starter. They see each other's goods and amounts; never the address, a
// phone number, or whether another paid (§13). One who is not of its group
// sees no group, and nobody's community page (FX5). On a treat only its
// starter sees amounts (HD8; review d70f746 B42-7): before it is ordered
// each other one still sees their own, which the cap is on (FX9).
func (a *App) GroupOrder(ctx context.Context, customerID, cartID int64, lang string) (*GOrderView, error) {
	st, err := a.gorderFor(ctx, a.DB, customerID, cartID, false)
	if err != nil {
		return nil, err
	}
	return a.gorderPage(ctx, st, lang)
}

func (a *App) gorderPage(ctx context.Context, st *gorderSeat, lang string) (*GOrderView, error) {
	c, customerID, cartID := st.c, st.me, st.c.id
	r := groupReader{CustomerID: customerID, Lang: lang}
	cards, err := a.gorderCardsWhere(ctx, a.DB, `c.id = $1`, cartID, r, func(msgID int64) string {
		var body string
		var sealed []byte
		if err := a.DB.QueryRow(ctx, `SELECT body, sealed FROM chat_group_messages WHERE id = $1`, msgID).Scan(&body, &sealed); err != nil {
			return ""
		}
		return a.words(ctx, "chat_group_messages", msgID, body, sealed)
	})
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return nil, ErrNotFound
	}
	card := cards[0].v
	v := &GOrderView{GOrderCard: *card, People: []GOrderPerson{}, MyItems: []QuoteLineInput{}, Origin: c.origin, Cap: c.cap}
	// only who is of its group sees which group it is in
	ofGroup := st.g != nil && st.member
	if ofGroup {
		v.GroupID, v.GroupName = st.g.ID, st.g.Name
	}
	if err := a.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id = $1`, c.brandID).Scan(&v.Slug); err != nil && !isNoRows(err) {
		return nil, err
	}
	if c.live() {
		t := c.closesAt.Add(gorderGraceMin * time.Minute)
		v.VoidAt = &t
	}
	v.CanAdd = v.State == "open" && st.in()
	hidden := c.treat && !v.Starter
	if v.Starter {
		v.AddressID = c.addressID
		v.Code, v.LinkOn = c.code, c.linkOn
	}
	if v.Place, err = gorderPlace(ctx, a.DB, c); err != nil {
		return nil, err
	}
	// the people in the order they came
	type payer struct {
		id   int64
		pos  int
		owed *int64
		paid bool
	}
	rows, err := a.DB.Query(ctx, `SELECT customer_id, pos, owed, paid_at IS NOT NULL FROM group_cart_payers WHERE cart_id = $1 ORDER BY pos`, cartID)
	if err != nil {
		return nil, err
	}
	payers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (payer, error) {
		var p payer
		err := row.Scan(&p.id, &p.pos, &p.owed, &p.paid)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(payers))
	at := map[int64]int{}
	for i, p := range payers {
		ids[i], at[p.id] = p.id, i
	}
	faces, err := customerFaces(ctx, a.DB, append(slices.Clone(ids), c.starter, customerID))
	if err != nil {
		return nil, err
	}
	names, err := gorderNames(ctx, a.DB, c, append(slices.Clone(ids), c.starter, customerID), faces, ofGroup)
	if err != nil {
		return nil, err
	}
	v.StarterName = names[c.starter]
	if customerID != 0 {
		v.MyNick = names[customerID]
	}
	people := make([]GOrderPerson, len(payers))
	for i, p := range payers {
		f := faces[p.id]
		people[i] = GOrderPerson{Pos: p.pos, Name: names[p.id], Me: p.id == customerID, Starter: p.id == c.starter, Lines: []GOrderLine{}}
		if ofGroup {
			people[i].Handle, people[i].Avatar, people[i].Lv = f.Handle, f.Avatar, f.Lv
		}
	}
	if c.status != "ordered" {
		// the cart: each line as it was when it was added
		rows, err := a.DB.Query(ctx, `SELECT id, customer_id, item_id, qty, option_ids, note, note_tag_ids, line FROM group_cart_items
			WHERE cart_id = $1 ORDER BY id`, cartID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, who int64
			var in QuoteLineInput
			var shown []byte
			if err := rows.Scan(&id, &who, &in.ItemID, &in.Qty, &in.OptionIDs, &in.Note, &in.NoteTagIDs, &shown); err != nil {
				return nil, err
			}
			var l QuoteLine
			_ = json.Unmarshal(shown, &l)
			if who == customerID {
				v.MyItems = append(v.MyItems, in)
			}
			i, ok := at[who]
			if !ok {
				continue
			}
			line := GOrderLine{ItemID: in.ItemID, Name: l.Name, NameEn: l.NameEn, Qty: in.Qty, UnitPrice: l.UnitPrice,
				LineTotal: l.LineTotal, Options: l.Options, Note: in.Note, NoteTags: l.NoteTags}
			if hidden && who != customerID {
				line.noMoney()
				l.LineTotal = 0
			}
			if v.Starter || who == customerID {
				line.ID = id
			}
			if line.Options == nil {
				line.Options = []LineOption{}
			}
			people[i].Lines = append(people[i].Lines, line)
			people[i].Subtotal += l.LineTotal
			v.Subtotal += l.LineTotal
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if hidden {
			v.Subtotal = 0
		}
		if v.Starter && c.live() {
			if v.Came, err = gorderCame(ctx, a.DB, c, ofGroup); err != nil {
				return nil, err
			}
		}
		// the starter stands first whatever they added; another who added nothing is not listed
		for i, p := range people {
			if len(p.Lines) > 0 || p.Starter {
				v.People = append(v.People, people[i])
			}
		}
		return v, nil
	}

	// the order: its lines by who added them, and what each one owes
	var o GOrderOrder
	var nonce []byte
	var acceptance, fulfillment string
	if err := a.DB.QueryRow(ctx, `SELECT o.public_no, o.acceptance_status, o.fulfillment_status, o.created_at, o.total,
			coalesce((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = o.id), 0), o.token_nonce, o.subtotal, o.awaiting_payer
		FROM orders o WHERE o.id = $1`, c.orderID).Scan(&o.PublicNo, &acceptance, &fulfillment, &o.PlacedAt, &o.Total, &o.Refunded,
		&nonce, &v.Subtotal, &o.AwaitingPayer); err != nil {
		return nil, err
	}
	o.Status = DisplayStatus(acceptance, fulfillment)
	if v.Starter {
		o.Token = a.orderToken(nonce)
	}
	s, err := gorderSplitOf(ctx, a.DB, cartID, c.orderID)
	if err != nil {
		return nil, err
	}
	o.Whole = s.whole
	if hidden {
		v.Subtotal, o.Total, o.Refunded, o.Whole = 0, 0, 0, 0
	}
	v.Order = &o
	lrows, err := a.DB.Query(ctx, `SELECT coalesce(i.added_by, 0), coalesce(i.item_id, 0), i.name, i.name_en, i.qty, i.unit_price, i.line_total, i.options,
			i.note, i.note_tags, i.is_gift, i.prep_status = 'cancelled',
			coalesce((SELECT sum((l->>'qty')::int) FROM order_refunds r, jsonb_array_elements(r.lines) l
				WHERE r.order_id = i.order_id AND (l->>'item_id')::bigint = i.id), 0)
		FROM order_items i WHERE i.order_id = $1 ORDER BY i.id`, c.orderID)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var by int64
		var l GOrderLine
		var opts, tags []byte
		if err := lrows.Scan(&by, &l.ItemID, &l.Name, &l.NameEn, &l.Qty, &l.UnitPrice, &l.LineTotal, &opts, &l.Note, &tags, &l.Gift, &l.Gone, &l.Back); err != nil {
			return nil, err
		}
		l.Options = []LineOption{}
		_ = json.Unmarshal(opts, &l.Options)
		_ = json.Unmarshal(tags, &l.NoteTags)
		if hidden {
			l.noMoney()
		}
		if i := max(0, at[by]); i < len(people) {
			people[i].Lines = append(people[i].Lines, l)
		}
	}
	if err := lrows.Err(); err != nil {
		return nil, err
	}
	owes := s.owes()
	for i, p := range payers {
		k := s.of(p.id)
		if k < 0 {
			continue
		}
		pp := &people[i]
		if s.treat {
			// a treat (FX10, HD8): nobody owes anything; the starter alone
			// sees what each one's part came to
			if v.Starter {
				spent := s.due[k]
				pp.Spent = &spent
				if pp.Starter {
					pp.Due = owes[k]
				}
			}
			continue
		}
		pp.Goods, pp.Due = s.people[k].Goods, owes[k]
		pp.Share = pp.Due - pp.Goods
		if p.owed != nil && *p.owed != pp.Due {
			pp.Was = p.owed
		}
		// whether one paid is theirs and the starter's to see
		if !pp.Starter && (v.Starter || pp.Me) {
			paid := p.paid
			pp.Paid = &paid
		}
	}
	v.People = people
	return v, nil
}

// noMoney takes what a line costs off it: on a treat the others see what was
// ordered, not what it came to (HD8).
func (l *GOrderLine) noMoney() {
	l.UnitPrice, l.LineTotal = 0, 0
	opts := make([]LineOption, len(l.Options))
	for i, o := range l.Options {
		o.PriceDelta = 0
		opts[i] = o
	}
	l.Options = opts
}

// gorderCame are the people of a group order with nothing in it (GOrderView.Came).
func gorderCame(ctx context.Context, q Querier, c *groupCart, ofGroup bool) ([]GOrderGuest, error) {
	rows, err := q.Query(ctx, `SELECT p.id, p.customer_id FROM group_cart_people p
		WHERE p.cart_id = $1 AND p.customer_id <> $2 AND p.out_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM group_cart_payers x WHERE x.cart_id = p.cart_id AND x.customer_id = p.customer_id)
		ORDER BY p.joined_at, p.id`, c.id, c.starter)
	if err != nil {
		return nil, err
	}
	type came struct{ id, who int64 }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (came, error) {
		var x came
		return x, r.Scan(&x.id, &x.who)
	})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	who := make([]int64, len(list))
	for i, x := range list {
		who[i] = x.who
	}
	faces, err := customerFaces(ctx, q, who)
	if err != nil {
		return nil, err
	}
	names, err := gorderNames(ctx, q, c, who, faces, ofGroup)
	if err != nil {
		return nil, err
	}
	out := make([]GOrderGuest, len(list))
	for i, x := range list {
		out[i] = GOrderGuest{ID: x.id, Name: names[x.who]}
	}
	return out, nil
}

// GroupOrderCards are group orders of a group as a member sees them now, by
// their ids: the page asks again while one it shows is not over, so that the
// card moves as people add to it.
func (a *App) GroupOrderCards(ctx context.Context, customerID, groupID int64, ids []int64, lang string) ([]*GOrderCard, error) {
	out := []*GOrderCard{}
	if len(ids) == 0 {
		return out, nil
	}
	if len(ids) > 20 {
		ids = ids[:20]
	}
	g, err := loadOwnGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if !m.in() {
		return nil, ErrNotFound
	}
	days, err := a.historyDays(ctx, g)
	if err != nil {
		return nil, err
	}
	// the messages the member reads, and their words
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.body, m.sealed FROM chat_group_messages m JOIN group_carts c ON c.msg_id = m.id
		WHERE `+ownSees(days)+` AND c.id = ANY($3) AND (m.status = 'published' OR m.customer_id = $2) ORDER BY m.id`, groupID, customerID, ids)
	if err != nil {
		return nil, err
	}
	words := map[int64]string{}
	var msgs []int64
	for rows.Next() {
		var id int64
		var body string
		var sealed []byte
		if err := rows.Scan(&id, &body, &sealed); err != nil {
			rows.Close()
			return nil, err
		}
		words[id] = a.words(ctx, "chat_group_messages", id, body, sealed)
		msgs = append(msgs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cards, err := a.gorderCards(ctx, a.DB, msgs, groupReader{CustomerID: customerID, Lang: lang}, func(id int64) string { return words[id] })
	if err != nil {
		return nil, err
	}
	for _, id := range msgs {
		if c := cards[id]; c != nil {
			out = append(out, c)
		}
	}
	return out, nil
}

// QuoteGroup is, on the quote of a group order, what each of its people
// would owe the one who orders it, were it placed as quoted: the same sums
// as once it is placed (gorderSplitOf), on the lines as the engine priced
// them for this quote.
type QuoteGroup struct {
	People []GOrderPerson `json:"people"`
	// Whole: the part of the amount to pay that is on nobody's lines (HD4)
	Whole int64 `json:"whole"`
	// Treat: its starter treats everyone; each one's Spent is their part,
	// and nobody but the starter owes anything (FX10, HD8)
	Treat bool `json:"treat,omitempty"`
}

// gorderQuoted works out a quote's QuoteGroup and says on each line whose it is.
func (a *App) gorderQuoted(ctx context.Context, quote *Quote) (*QuoteGroup, error) {
	c, err := loadGroupCart(ctx, a.DB, quote.Input.GroupCart, false)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT customer_id, pos FROM group_cart_payers WHERE cart_id = $1 ORDER BY pos`, c.id)
	if err != nil {
		return nil, err
	}
	// pos: where each one stands in it, as its page has it and its starter's
	// buttons send it (review d70f746 B42-20: their place in this list)
	var who []int64
	var pos []int
	var one int64
	var p int
	if _, err := pgx.ForEachRow(rows, []any{&one, &p}, func() error {
		who, pos = append(who, one), append(pos, p)
		return nil
	}); err != nil {
		return nil, err
	}
	at := map[int64]int{}
	for i, id := range who {
		at[id] = i
	}
	// each line as the engine priced it: its amount, less the discounts
	// shared onto it, plus its service charge and (on top) its tax
	share := map[int]int64{}
	if quote.pr != nil {
		for _, l := range quote.pr.Result.Lines {
			i := 0
			if _, err := fmt.Sscanf(l.Key, "%d", &i); err != nil {
				continue
			}
			share[i] = l.Amount - l.Discount + l.Service
			if !quote.Totals.TaxInclusive {
				share[i] += l.Tax
			}
		}
	}
	people := make([]pricing.GroupPerson, len(who))
	for i := range quote.Lines {
		l := &quote.Lines[i]
		k := at[l.AddedBy]
		l.Who = k + 1
		if len(people) == 0 {
			continue
		}
		people[k].Goods += share[i]
		if !l.Gift {
			people[k].Head = true
		}
	}
	due, whole := pricing.GroupSplit(quote.Totals.Total, people)
	faces, err := customerFaces(ctx, a.DB, who)
	if err != nil {
		return nil, err
	}
	names, err := gorderNames(ctx, a.DB, c, who, faces, c.groupID != 0)
	if err != nil {
		return nil, err
	}
	out := &QuoteGroup{Whole: whole, People: []GOrderPerson{}, Treat: c.treat}
	owes := due
	if c.treat {
		owes = pricing.GroupTreat(quote.Totals.Total, len(who))
	}
	for i, id := range who {
		f := faces[id]
		p := GOrderPerson{Pos: pos[i], Name: names[id], Starter: id == c.starter, Me: id == c.starter, Lines: []GOrderLine{}, Due: owes[i]}
		if c.groupID != 0 {
			p.Handle, p.Avatar, p.Lv = f.Handle, f.Avatar, f.Lv
		}
		if c.treat {
			spent := due[i]
			p.Spent = &spent
		} else {
			p.Goods, p.Share = people[i].Goods, due[i]-people[i].Goods
		}
		out.People = append(out.People, p)
	}
	return out, nil
}
