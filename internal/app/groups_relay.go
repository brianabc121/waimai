package app

// Pre-order relays (docs/CUSTOMER_GROUP_DESIGN.md §10.5): the store names a
// few goods, a deadline and the time the orders are for; each member who
// joins places their own ordinary scheduled order from the checkout page,
// priced by the engine like every order (§13). The relay only says no: when
// it ended, when the order is not for its time, when its goods are taken.

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	relayTitleMax = 40
	relayItemsMax = 6
	relayCapMax   = 999
	// relayLinesShown: the members see the first ones of the list
	relayLinesShown = 30
)

// PerkRelay is a relay as the store sets it.
type PerkRelay struct {
	Title   string  `json:"title"`
	Items   []int64 `json:"items"`
	Service string  `json:"service"` // delivery, pickup
	// EndsAt: no one joins after it; ServeAt: the time the orders are for
	EndsAt  time.Time `json:"ends_at"`
	ServeAt time.Time `json:"serve_at"`
	// Cap: at most this many of the goods in all (nil = no limit)
	Cap *int `json:"cap"`
}

// cleanRelay checks a relay as the store wrote it: goods of the brand that
// need no choices, a time the store takes scheduled orders for both now and
// at the deadline.
func (a *App) cleanRelay(ctx context.Context, q Querier, branchID int64, in *GroupPerkIn) error {
	r := in.Relay
	if r == nil {
		return ErrValidation("set the relay")
	}
	in.Coupon, in.Poll, in.StartsIn = nil, nil, 0
	r.Title = strings.TrimSpace(r.Title)
	if r.Title == "" || utf8.RuneCountInString(r.Title) > relayTitleMax {
		return ErrValidation("the title is 1 to 40 characters")
	}
	if err := a.groupTextOK(ctx, r.Title, relayTitleMax); err != nil {
		return err
	}
	r.Items = uniqIDs(r.Items)
	if len(r.Items) == 0 || len(r.Items) > relayItemsMax {
		return ErrValidation("a relay has 1 to 6 goods")
	}
	if r.Cap != nil && (*r.Cap < 1 || *r.Cap > relayCapMax) {
		return ErrValidation("the most it takes is 1 to 999")
	}
	b, err := scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return err
	}
	switch r.Service {
	case "delivery":
		if !b.DeliveryEnabled {
			return ErrValidation("the store does not deliver")
		}
	case "pickup":
		if !b.PickupEnabled {
			return ErrValidation("the store does not take pickup orders")
		}
	default:
		return ErrValidation("service must be delivery or pickup")
	}
	now := time.Now()
	r.EndsAt, r.ServeAt = r.EndsAt.Truncate(time.Minute), r.ServeAt.UTC().Truncate(time.Minute)
	if !r.EndsAt.After(now) {
		return Err(http.StatusUnprocessableEntity, "RELAY_TIME", "the deadline has passed")
	}
	// the last one to join must still be able to order for that time
	for _, at := range []time.Time{now, r.EndsAt} {
		if err := b.checkSchedule(at, r.ServeAt); err != nil {
			return err
		}
	}
	for _, id := range r.Items {
		var choose bool
		err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_groups g WHERE g.item_id = i.id AND g.min_select > 0)
			FROM menu_items i LEFT JOIN brands br ON br.id=$3
				LEFT JOIN brand_items bi ON bi.item_id=i.id AND bi.brand_id=br.id
			WHERE i.id=$1 AND i.branch_id=$2 AND NOT i.archived AND i.published
			  AND (NOT br.own_menu OR (bi.item_id IS NOT NULL AND bi.published))`, id, branchID, in.BrandID).Scan(&choose)
		if isNoRows(err) {
			return ErrValidation("the relay names goods the store does not sell")
		} else if err != nil {
			return err
		}
		if choose {
			return Err(http.StatusUnprocessableEntity, "RELAY_CHOICES", "goods with choices to make cannot be in a relay")
		}
	}
	return nil
}

// relayRow is what an order checks against.
type relayRow struct {
	id, brandID int64
	status      string
	endsAt      time.Time
	service     string
	serveAt     time.Time
	cap         *int
	groups      []int64
	items       []int64
}

func loadRelay(ctx context.Context, q Querier, branchID, relayID int64) (*relayRow, error) {
	r := relayRow{id: relayID}
	var opts []PollOption
	err := q.QueryRow(ctx, `SELECT brand_id, status, ends_at, service, serve_at, cap, group_ids, options FROM group_perks
		WHERE id=$1 AND branch_id=$2 AND kind='relay'`, relayID, branchID).
		Scan(&r.brandID, &r.status, &r.endsAt, &r.service, &r.serveAt, &r.cap, &r.groups, &opts)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "RELAY_NOT_FOUND", "the relay is not there")
	}
	if err != nil {
		return nil, err
	}
	for _, o := range opts {
		r.items = append(r.items, o.ItemID)
	}
	return &r, nil
}

func (r *relayRow) open(now time.Time) bool { return r.status == "active" && r.endsAt.After(now) }

// relayTaken is how many of the relay's goods its orders hold now: lines
// taken back, and orders cancelled or refused, no longer count.
func relayTaken(ctx context.Context, q Querier, relayID int64, items []int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT coalesce(sum(oi.qty), 0)::int FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.relay_id=$1 AND oi.item_id = ANY($2) AND NOT oi.is_gift AND `+liveLineSQL, relayID, items).Scan(&n)
	return n, err
}

// checkRelay lets lines join a relay: a new order (orderID 0) or lines added
// to an order of it. It never changes an amount (§13).
func checkRelay(ctx context.Context, q Querier, b *Branch, brandID, relayID int64, service string, at *time.Time, phone string,
	orderID int64, lines []QuoteLine) error {
	r, err := loadRelay(ctx, q, b.ID, relayID)
	if err != nil {
		return err
	}
	if r.brandID != brandID {
		return Err(http.StatusNotFound, "RELAY_NOT_FOUND", "the relay is not there")
	}
	want := 0
	for _, l := range lines {
		if !l.Gift && slices.Contains(r.items, l.ItemID) {
			want += l.Qty
		}
	}
	now := time.Now()
	if orderID == 0 {
		if !r.open(now) {
			return Err(http.StatusConflict, "RELAY_ENDED", "the relay has ended")
		}
		if service != r.service || at == nil || !at.Equal(r.serveAt) {
			return ErrD(http.StatusConflict, "RELAY_CHANGED", "a relay's orders are for its own time",
				map[string]any{"service": r.service, "serve_at": r.serveAt})
		}
		// phone is the signed-in customer's own (customerPhone at the quote
		// and the order): an order has no phone typed in at checkout
		var in bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers c JOIN chat_group_members m ON m.customer_id = c.id
			JOIN chat_groups g ON g.id = m.group_id WHERE c.phone=$1 AND m.left_at IS NULL AND g.status='active' AND m.group_id = ANY($2))`,
			phone, r.groups).Scan(&in); err != nil {
			return err
		}
		if !in {
			return Err(http.StatusForbidden, "GROUP_PERK_MEMBERS", "only the group's members can take part")
		}
		if want == 0 {
			return Err(http.StatusUnprocessableEntity, "RELAY_EMPTY", "the order has none of the relay's goods")
		}
	} else if want > 0 && !r.open(now) {
		return Err(http.StatusConflict, "RELAY_ENDED", "the relay has ended")
	}
	if want == 0 || r.cap == nil {
		return nil
	}
	// two orders at once cannot both take the last ones
	if tx, ok := q.(pgx.Tx); ok {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "group_relay:"+keyOf(r.id)); err != nil {
			return err
		}
	}
	taken, err := relayTaken(ctx, q, r.id, r.items)
	if err != nil {
		return err
	}
	if taken+want > *r.cap {
		return ErrD(http.StatusConflict, "RELAY_FULL", "the relay is full", map[string]any{"left": max(*r.cap-taken, 0)})
	}
	return nil
}

// checkOrderRelay is checkRelay for lines added to an order of a relay.
func checkOrderRelay(ctx context.Context, q Querier, b *Branch, orderID int64, lines []QuoteLine) error {
	var relay *int64
	var brandID int64
	if err := q.QueryRow(ctx, `SELECT relay_id, brand_id FROM orders WHERE id=$1`, orderID).Scan(&relay, &brandID); err != nil {
		return err
	}
	if relay == nil {
		return nil
	}
	return checkRelay(ctx, q, b, brandID, *relay, "", nil, "", orderID, lines)
}

// RelayLine is one order on a relay's list as the members see it: the first
// character of a name and the goods, never the address or the amount (Q9).
// Gone: the order was cancelled, or its goods were taken back.
type RelayLine struct {
	Who   string `json:"who"`
	Goods string `json:"goods"`
	Gone  bool   `json:"gone,omitempty"`
	Mine  bool   `json:"mine,omitempty"`
	// the store's side
	OrderID  int64  `json:"order_id,omitempty"`
	PublicNo string `json:"public_no,omitempty"`
	Name     string `json:"name,omitempty"`
	Status   string `json:"status,omitempty"`
	Qty      int    `json:"qty,omitempty"`
}

// relayList reads a relay's orders in the order they came. staff shows the
// orders themselves; a member sees their own marked.
func relayList(ctx context.Context, q Querier, r *perkRow, customerID int64, staff bool) ([]RelayLine, int, error) {
	items := []int64{}
	for _, o := range r.options {
		items = append(items, o.ItemID)
	}
	rows, err := q.Query(ctx, `SELECT o.id, o.public_no, o.customer_name, coalesce(c.nickname, ''), coalesce(o.customer_id, 0),
			o.acceptance_status, o.fulfillment_status, oi.name, oi.qty,
			(`+liveLineSQL+`) AS live
		FROM orders o LEFT JOIN customers c ON c.id = o.customer_id
			JOIN order_items oi ON oi.order_id = o.id AND oi.item_id = ANY($2) AND NOT oi.is_gift
		WHERE o.relay_id=$1 ORDER BY o.created_at, o.id, oi.id`, r.id, items)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	type one struct {
		line            RelayLine
		liveQty, allQty map[string]int
		names           []string
		customer        int64
	}
	var order []*one
	by := map[int64]*one{}
	for rows.Next() {
		var id, customer int64
		var no, name, nick, accept, fulfil, item string
		var qty int
		var live bool
		if err := rows.Scan(&id, &no, &name, &nick, &customer, &accept, &fulfil, &item, &qty, &live); err != nil {
			return nil, 0, err
		}
		o := by[id]
		if o == nil {
			who := nick
			if strings.TrimSpace(who) == "" {
				who = name
			}
			o = &one{line: RelayLine{Who: firstRunes(strings.TrimSpace(who), 1) + "**"}, liveQty: map[string]int{}, allQty: map[string]int{},
				customer: customer}
			if staff {
				o.line.OrderID, o.line.PublicNo, o.line.Name = id, no, name
				o.line.Status = accept
				if accept == "accepted" && fulfil != "none" {
					o.line.Status = fulfil
				}
			}
			by[id] = o
			order = append(order, o)
		}
		if _, seen := o.allQty[item]; !seen {
			o.names = append(o.names, item)
		}
		o.allQty[item] += qty
		if live {
			o.liveQty[item] += qty
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := []RelayLine{}
	taken := 0
	for _, o := range order {
		qty := o.liveQty
		n := 0
		for _, v := range o.liveQty {
			n += v
		}
		if n == 0 {
			qty, o.line.Gone = o.allQty, true
		}
		var parts []string
		for _, name := range o.names {
			if qty[name] > 0 {
				parts = append(parts, name+" ×"+strconv.Itoa(qty[name]))
			}
		}
		o.line.Goods = strings.Join(parts, "、")
		o.line.Mine = customerID != 0 && o.customer == customerID
		if staff {
			o.line.Qty = n
		}
		taken += n
		out = append(out, o.line)
	}
	return out, taken, nil
}

// RelayOrders lists the orders of one of the store's relays (§10.5): the
// desk opens each of them.
func (a *App) RelayOrders(ctx context.Context, branchID int64, u *User, perkID int64) ([]RelayLine, error) {
	p, err := a.storePerk(ctx, a.DB, branchID, u, perkID)
	if err != nil {
		return nil, err
	}
	if p.kind != "relay" {
		return nil, ErrNotFound
	}
	lines, _, err := relayList(ctx, a.DB, p, 0, true)
	return lines, err
}

// relayView fills in a relay as r sees it: the goods with their prices now,
// the time, what is taken and left, and the list.
func (a *App) relayView(ctx context.Context, r groupReader, p *perkRow, v *PerkView, now time.Time) error {
	v.Question, v.EndsAt, v.Service, v.ServeAt, v.Cap = p.question, p.endsAt, p.service, p.serveAt, p.cap
	var items []CardRef
	for _, o := range p.options {
		v.Options = append(v.Options, PollOptionView{Text: o.Text, ItemID: o.ItemID})
		items = append(items, CardRef{K: "item", ID: o.ItemID, B: p.brandID})
	}
	cs, err := a.cardViewsAll(ctx, CardViewer{Kind: "store", BranchID: p.branchID}, items, r.Lang)
	if err != nil {
		return err
	}
	for i := range v.Options {
		for _, c := range cs {
			if c.ID == v.Options[i].ItemID {
				v.Options[i].Pic, v.Options[i].Price, v.Options[i].Currency = c.Pic, c.Price, c.Currency
				if c.Name != "" {
					v.Options[i].Text = c.Name
				}
			}
		}
	}
	lines, taken, err := relayList(ctx, a.DB, p, r.CustomerID, r.staffSide())
	if err != nil {
		return err
	}
	v.Taken = taken
	if p.cap != nil {
		left := max(*p.cap-taken, 0)
		v.Left = &left
	}
	for _, l := range lines {
		if l.Mine && !l.Gone {
			v.Joined = true
		}
	}
	if !r.staffSide() && len(lines) > relayLinesShown {
		v.More, lines = len(lines)-relayLinesShown, lines[:relayLinesShown]
	}
	v.Lines = lines
	switch {
	case p.status == "ended" || p.endsAt != nil && !p.endsAt.After(now):
		v.State = "ended"
	case v.Left != nil && *v.Left == 0:
		v.State = "gone"
	}
	return nil
}
