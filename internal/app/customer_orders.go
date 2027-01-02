package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/orderno"
	"github.com/jackc/pgx/v5"
)

// The logged-in customer's own orders: the list, ordering the same again,
// and after-sales requests.

// OrderStore is the store of an order as its customer sees it.
type OrderStore struct {
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	NameEn  string `json:"name_en"`
	NameTr  string `json:"name_tr,omitempty"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
	LogoURL string `json:"logo_url"`
	// main: the store's main brand, whose name the store's translations are of
	main bool
}

// OrderCard is one order in the customer's list.
type OrderCard struct {
	branchID int64
	Token    string `json:"token"`
	// OrderNo is the platform-wide order number (docs/ORDER_NO_DESIGN.md §6.1).
	OrderNo       string     `json:"order_no"`
	PublicNo      string     `json:"public_no"`
	Store         OrderStore `json:"store"`
	ServiceType   string     `json:"service_type"`
	DisplayStatus string     `json:"display_status"`
	CreatedAt     time.Time  `json:"created_at"`
	Timezone      string     `json:"timezone"`
	Total         int64      `json:"total"`
	Currency      string     `json:"currency"`
	// ItemCount is how many dishes, counting quantities.
	ItemCount int        `json:"item_count"`
	Items     []CardItem `json:"items"`
	CanReview bool       `json:"can_review"`
	Reviewed  bool       `json:"reviewed"`
	// ReviewRating is the stars of its review (0 without one); ReviewDaysLeft
	// how many days it can still be reviewed, while it can; ReviewRemoved:
	// its review was deleted, so it is not reviewed again
	// (docs/STORE_REVIEW_DESIGN.md §4.5).
	ReviewRating   int  `json:"review_rating,omitempty"`
	ReviewDaysLeft int  `json:"review_days_left,omitempty"`
	ReviewRemoved  bool `json:"review_removed,omitempty"`
	// Aftersale is the state of the after-sales request: "", open, resolved or declined.
	Aftersale string `json:"aftersale"`
	// Kind is goods or service; Service is a service order's booking.
	Kind    string       `json:"kind"`
	Service *ServiceCard `json:"service,omitempty"`
	// GroupOrder: the order is a group order the customer placed for a group
	// of theirs (docs/USER_GROUP_DESIGN.md §11.2), GroupName that group's name
	GroupOrder int64  `json:"group_order,omitempty"`
	GroupName  string `json:"group_name,omitempty"`
	// AwaitingPayer: it waits for a friend to pay, and the store does not
	// have it yet (docs/PAY_FOR_ME_DESIGN.md DF3)
	AwaitingPayer bool `json:"awaiting_payer,omitempty"`
	// Parcel is a parcel order's shipment (docs/PARCEL_DESIGN.md §4.9).
	Parcel *ParcelCard `json:"parcel,omitempty"`
	id     int64
	// done: when the order was completed, for a shipment's review window
	done *time.Time
}

// ParcelCard is a parcel order as the customer's list shows it: the line,
// how many parcels and boxes, and the pickup code once it is in.
type ParcelCard struct {
	Line       string `json:"line"`
	LineEn     string `json:"line_en"`
	Parcels    int    `json:"parcels"`
	Boxes      int    `json:"boxes"`
	PickupCode string `json:"pickup_code,omitempty"`
	// Kind is ship or return (退回卖家); Claim the state of its latest
	// claim (open, paid, refused, withdrawn), "" for none.
	Kind  string `json:"kind"`
	Claim string `json:"claim,omitempty"`
}

// ServiceCard is a service order as the customer's list shows it
// (docs/ORDER_KIND_DESIGN.md §7.2): when, who and its state.
type ServiceCard struct {
	Status   string    `json:"status"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Guests   int       `json:"guests"`
	// Staff are the people serving, in order, each once.
	Staff []string `json:"staff"`
}

type CardItem struct {
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	NameTr   string `json:"name_tr,omitempty"`
	Qty      int    `json:"qty"`
	ImageURL string `json:"image_url"`
}

type OrderCardPage struct {
	Orders []OrderCard `json:"orders"`
	// Next is the cursor of the following page, 0 when this is the last.
	Next int64 `json:"next"`
	// Goods and Services say the customer has orders of each kind (the
	// "商品 | 服务" switch shows only when both are there).
	Goods    bool `json:"goods"`
	Services bool `json:"services"`
	Parcels  bool `json:"parcels"`
	// PaidFor: the customer paid orders of friends (PaidForOthers); not said on a store's own page
	PaidFor bool `json:"paid_for"`
}

const orderPageSize = 20

const inProgress = `(o.acceptance_status = 'pending' OR (o.acceptance_status = 'accepted'
	AND o.fulfillment_status NOT IN ('delivered','picked_up')))`

// CustomerOrders lists a customer's delivery and pickup orders, newest first.
// tab is all, active (still on the way), review (finished, not reviewed yet
// and its review not deleted) or aftersale; search matches the store's or a dish's name; before is the
// cursor a previous page returned.
func (a *App) CustomerOrders(ctx context.Context, customerID int64, tab, search string, before int64) (*OrderCardPage, error) {
	return a.CustomerOrdersAt(ctx, customerID, 0, 0, tab, search, before)
}

// CustomerOrdersAt is CustomerOrders of one store (branchID > 0): on a store's
// own page the customer sees only the orders of that store.
// With a brand (brandID > 0, a brand's own page), its orders only.
func (a *App) CustomerOrdersAt(ctx context.Context, customerID, branchID, brandID int64, tab, search string, before int64) (*OrderCardPage, error) {
	cond := "o.kind = 'goods'"
	switch tab {
	case "", "all":
	case "active":
		cond += " AND " + inProgress
	case "review":
		cond += ` AND o.acceptance_status = 'accepted' AND o.fulfillment_status IN ('delivered','picked_up')
			AND o.completed_at > now() - interval '30 days' AND NOT EXISTS (SELECT 1 FROM reviews r WHERE r.order_id = o.id)
			AND NOT EXISTS (SELECT 1 FROM review_removals x WHERE x.order_id = o.id)`
	case "aftersale":
		cond += ` AND s.id IS NOT NULL`
	case "service":
		// the service orders (docs/ORDER_KIND_DESIGN.md §7.2)
		cond = "o.kind = 'service'"
	case "parcel":
		// the parcel orders (docs/PARCEL_DESIGN.md §4.9)
		cond = "o.kind = 'parcel'"
	default:
		return nil, ErrValidation("tab must be all, active, review, aftersale, service or parcel")
	}
	search = strings.TrimSpace(search)
	if len([]rune(search)) > 50 {
		return nil, ErrValidation("search is too long")
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search) + "%"
	// the order number, whole or its last 6 digits, in any digits and groups (docs/ORDER_NO_DESIGN.md §4.6)
	noLike := ""
	switch kind, d := orderno.Read(search); kind {
	case orderno.Whole, orderno.Wrong:
		noLike = d
	case orderno.Tail:
		noLike = "%" + d
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.token_nonce, o.order_no, o.public_no, o.service_type, o.acceptance_status,
		o.fulfillment_status, o.release_at, o.completed_at, o.created_at, o.total, o.currency,
		br.slug, br.name, br.name_en, b.phone, b.address, b.timezone, COALESCE(NULLIF(br.logo_url, ''), b.logo_url),
		COALESCE((SELECT r.rating FROM reviews r WHERE r.order_id = o.id), 0), COALESCE(s.status, ''), CASE WHEN br.is_main THEN b.id ELSE 0 END,
		o.kind, o.service_status, o.starts_at, o.ends_at, o.guests, EXISTS (SELECT 1 FROM review_removals x WHERE x.order_id = o.id),
		COALESCE(o.group_cart_id, 0), COALESCE((SELECT g.name FROM group_carts gc JOIN chat_groups g ON g.id = gc.group_id
			WHERE gc.id = o.group_cart_id), ''), o.awaiting_payer
		FROM orders o JOIN branches b ON b.id = o.branch_id JOIN brands br ON br.id = o.brand_id
		LEFT JOIN order_aftersales s ON s.order_id = o.id
		WHERE o.customer_id = $1 AND o.service_type <> 'dine_in' AND (`+cond+`)
		AND ($2 = '' OR br.name ILIKE $3 OR br.name_en ILIKE $3 OR o.public_no ILIKE $3 OR ($8 <> '' AND o.order_no LIKE $8)
			OR EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id AND (i.name ILIKE $3 OR i.name_en ILIKE $3)))
		AND ($4 = 0 OR o.id < $4) AND ($6 = 0 OR o.branch_id = $6) AND ($7 = 0 OR o.brand_id = $7) ORDER BY o.id DESC LIMIT $5`,
		customerID, search, like, before, orderPageSize+1, branchID, brandID, noLike)
	if err != nil {
		return nil, wrap("customer orders", err)
	}
	out := &OrderCardPage{Orders: []OrderCard{}}
	idx := map[int64]int{}
	ids := []int64{}
	for rows.Next() {
		c := OrderCard{Items: []CardItem{}}
		var nonce []byte
		var acceptance, fulfillment string
		var releaseAt, completedAt *time.Time
		var svcStatus *string
		var svcFrom, svcTo *time.Time
		var guests int
		if err := rows.Scan(&c.id, &nonce, &c.OrderNo, &c.PublicNo, &c.ServiceType, &acceptance, &fulfillment, &releaseAt,
			&completedAt, &c.CreatedAt, &c.Total, &c.Currency, &c.Store.Slug, &c.Store.Name, &c.Store.NameEn,
			&c.Store.Phone, &c.Store.Address, &c.Timezone, &c.Store.LogoURL, &c.ReviewRating, &c.Aftersale, &c.branchID,
			&c.Kind, &svcStatus, &svcFrom, &svcTo, &guests, &c.ReviewRemoved, &c.GroupOrder, &c.GroupName, &c.AwaitingPayer); err != nil {
			rows.Close()
			return nil, err
		}
		if len(out.Orders) == orderPageSize {
			out.Next = out.Orders[orderPageSize-1].id
			continue
		}
		c.Token = a.orderToken(nonce)
		c.DisplayStatus = DisplayStatus(acceptance, fulfillment)
		if c.DisplayStatus == "preparing" && releaseAt != nil && releaseAt.After(time.Now()) {
			c.DisplayStatus = "scheduled"
		}
		c.Reviewed = c.ReviewRating > 0
		c.CanReview = !c.Reviewed && !c.ReviewRemoved && (c.DisplayStatus == "delivered" || c.DisplayStatus == "picked_up") &&
			completedAt != nil && time.Since(*completedAt) < reviewWindow
		if c.CanReview {
			c.ReviewDaysLeft = reviewDaysLeft(completedAt)
		}
		c.done = completedAt
		if svcStatus != nil && svcFrom != nil && svcTo != nil {
			c.Service = &ServiceCard{Status: *svcStatus, StartsAt: *svcFrom, EndsAt: *svcTo, Guests: guests, Staff: []string{}}
			c.DisplayStatus = "svc_" + *svcStatus
			c.CanReview, c.ReviewDaysLeft = false, 0
		}
		idx[c.id] = len(out.Orders)
		ids = append(ids, c.id)
		out.Orders = append(out.Orders, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// which kinds the customer has, for the switch (on this store's or brand's page, there)
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id=$1 AND o.kind='goods'
			AND o.service_type <> 'dine_in' AND ($2 = 0 OR o.branch_id = $2) AND ($3 = 0 OR o.brand_id = $3)),
		EXISTS (SELECT 1 FROM orders o WHERE o.customer_id=$1 AND o.kind='service' AND ($2 = 0 OR o.branch_id = $2)
			AND ($3 = 0 OR o.brand_id = $3)),
		EXISTS (SELECT 1 FROM orders o WHERE o.customer_id=$1 AND o.kind='parcel' AND ($2 = 0 OR o.branch_id = $2)
			AND ($3 = 0 OR o.brand_id = $3)),
		$2 = 0 AND $3 = 0 AND EXISTS (SELECT 1 FROM pay_asks p WHERE p.paid_by=$1)`, customerID, branchID, brandID).
		Scan(&out.Goods, &out.Services, &out.Parcels, &out.PaidFor); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	if err := a.parcelCards(ctx, out, idx, ids); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT i.order_id, i.name, i.name_en, i.qty, COALESCE(m.image_url, ''), i.name_customer,
		i.line_kind, COALESCE((SELECT st.name FROM service_staff st WHERE st.id = i.staff_id), '')
		FROM order_items i JOIN orders o ON o.id = i.order_id LEFT JOIN menu_items m ON m.id = i.item_id
		WHERE i.order_id = ANY($1) AND i.void_reason = '' AND i.line_kind <> 'fee'
			-- a closed order's lines are all "cancelled": it still shows what was
			-- ordered (review 5b80f72 B02-2); a line taken off has its reason
			AND (i.prep_status <> 'cancelled' OR o.acceptance_status IN ('cancelled', 'rejected'))
		ORDER BY i.guest_no, i.starts_at NULLS LAST, i.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var it CardItem
		var kind, staff string
		if err := rows.Scan(&orderID, &it.Name, &it.NameEn, &it.Qty, &it.ImageURL, &it.NameTr, &kind, &staff); err != nil {
			return nil, err
		}
		c := &out.Orders[idx[orderID]]
		if c.Service != nil && staff != "" && !slices.Contains(c.Service.Staff, staff) {
			c.Service.Staff = append(c.Service.Staff, staff)
		}
		c.ItemCount += it.Qty
		c.Items = append(c.Items, it)
	}
	return out, rows.Err()
}

// CustomerOrderView adds to an order what only its customer's page shows:
// the store and the dishes' pictures.
// LocalizeOrderCards names the stores of an order list in the customer's language.
func (a *App) LocalizeOrderCards(ctx context.Context, p *OrderCardPage, lang string) error {
	ids := []int64{}
	for _, c := range p.Orders {
		ids = append(ids, c.branchID)
	}
	names, err := storeNames(ctx, a.DB, lang, ids)
	if err != nil {
		return err
	}
	for i := range p.Orders {
		p.Orders[i].Store.NameTr = names[p.Orders[i].branchID]
	}
	return nil
}

// LocalizeOrderStore names an order's store in the customer's language.
func (a *App) LocalizeOrderStore(ctx context.Context, o *Order, lang string) error {
	if o.Store == nil {
		return nil
	}
	if !o.Store.main {
		return nil
	}
	names, err := storeNames(ctx, a.DB, lang, []int64{o.BranchID})
	o.Store.NameTr = names[o.BranchID]
	return err
}

func (a *App) CustomerOrderView(ctx context.Context, o *Order) error {
	st := OrderStore{}
	var online bool
	err := a.DB.QueryRow(ctx, `SELECT br.slug, br.name, br.name_en, b.phone, b.address,
			COALESCE(NULLIF(br.logo_url, ''), b.logo_url), br.is_main, `+onlineOrdersSQL+`
		FROM branches b JOIN brands br ON br.id = (SELECT brand_id FROM orders WHERE id = $2)
		WHERE b.id = $1`, o.BranchID, o.ID).Scan(&st.Slug, &st.Name, &st.NameEn, &st.Phone, &st.Address, &st.LogoURL, &st.main, &online)
	if err != nil {
		return err
	}
	o.Store = &st
	// with 客户端下单 off the customer adds nothing to it; the staff still do
	if o.Addon != nil && !online {
		o.Addon.CustomerLeft = 0
	}
	if err := changeOpenOf(ctx, a.DB, o); err != nil {
		return err
	}
	if o.GroupRunID != 0 {
		if o.RunPay, err = runPayOf(ctx, a.DB, o.ID); err != nil {
			return err
		}
		r, err := loadRun(ctx, a.DB, o.GroupRunID, false)
		if err != nil {
			return err
		}
		o.Run = r.brief()
	}
	ids := make([]int64, len(o.Items))
	for i, it := range o.Items {
		ids[i] = it.ItemID
	}
	rows, err := a.DB.Query(ctx, `SELECT id, image_url FROM menu_items WHERE id = ANY($1) AND image_url <> ''`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	img := map[int64]string{}
	for rows.Next() {
		var id int64
		var u string
		if err := rows.Scan(&id, &u); err != nil {
			return err
		}
		img[id] = u
	}
	for i := range o.Items {
		o.Items[i].ImageURL = img[o.Items[i].ItemID]
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if o.Service != nil {
		// the guest may still move or cancel it here (§5.2)
		b, err := readBranch(ctx, a.DB, o.BranchID)
		if err != nil {
			return err
		}
		o.Service.ChangeOpen = changeOpen(b, &lockedService{Status: o.Service.Status, StartsAt: o.Service.StartsAt, ClassID: o.Service.ClassID})
		if o.Service.ClassID != nil {
			set := b.booking()
			late := o.Service.StartsAt.Add(-time.Duration(set.ClassLateMin) * time.Minute)
			o.Service.LateFrom, o.Service.LateDeduct = &late, set.ClassDeduct
		}
	}
	return nil
}

// ---- order the same again ----

// ReorderLine is one line for the cart, written against today's menu.
type ReorderLine struct {
	ItemID    int64   `json:"item_id"`
	Qty       int     `json:"qty"`
	OptionIDs []int64 `json:"option_ids"`
	Note      string  `json:"note"`
	// NoteTagIDs are the flavour notes still offered; the ones that are not
	// any more are written into Note.
	NoteTagIDs []int64 `json:"note_tag_ids"`
	Basket     int     `json:"basket"`
}

type Reorder struct {
	Slug        string        `json:"slug"`
	ServiceType string        `json:"service_type"`
	Lines       []ReorderLine `json:"lines"`
	// Missing are the dishes that are no longer sold, or whose options changed.
	Missing []ReviewItem `json:"missing"`
}

// Reorder turns an earlier order into cart lines. The order kept the names of
// the chosen options, not their ids, so they are matched by name against the
// dish as it is sold now; a dish that cannot be matched is reported as missing.
func (a *App) Reorder(ctx context.Context, token string) (*Reorder, error) {
	o, err := a.OrderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if o.ServiceType == "dine_in" {
		return nil, ErrNotFound
	}
	out := &Reorder{ServiceType: o.ServiceType, Lines: []ReorderLine{}, Missing: []ReviewItem{}}
	// the order's brand: its page, and what it sells now (review 5b80f72
	// B02-3: another brand's order went to the store's main page)
	brand, err := loadBrand(ctx, a.DB, o.BranchID, o.BrandID)
	if err != nil {
		return nil, err
	}
	out.Slug = brand.Slug
	sold, _, err := brandItems(ctx, a.DB, o.BranchID, brand, true)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, it := range sold {
		if slices.ContainsFunc(o.Items, func(x OrderItem) bool { return x.ItemID == it.ID }) {
			ids = append(ids, it.ID)
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, g.name, p.name, p.id FROM menu_items m
		LEFT JOIN option_groups g ON g.item_id = m.id LEFT JOIN options p ON p.group_id = g.id
		WHERE m.id = ANY($1) AND m.branch_id = $2`, ids, o.BranchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct{ group, name string }
	menu := map[int64]map[key]int64{}
	for rows.Next() {
		var id int64
		var group, name *string
		var optID *int64
		if err := rows.Scan(&id, &group, &name, &optID); err != nil {
			return nil, err
		}
		if menu[id] == nil {
			menu[id] = map[key]int64{}
		}
		if optID != nil {
			menu[id][key{*group, *name}] = *optID
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	live, err := liveNoteTags(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	// the words go into the item note, as long as it takes
	noteMax := 200
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(max(max_chars), 200) FROM option_templates
		WHERE branch_id=$1 AND purpose='item_note'`, o.BranchID).Scan(&noteMax); err != nil {
		return nil, err
	}
lines:
	for _, it := range o.Items {
		// a gift is given again by its promotion when the new order earns it;
		// copied as a line it would be charged (review 58fcf7d J6)
		if it.VoidReason != "" || it.Gift {
			continue
		}
		opts, ok := menu[it.ItemID]
		gone := ReviewItem{Name: it.Name, NameEn: it.NameEn}
		if !ok {
			out.Missing = append(out.Missing, gone)
			continue
		}
		l := ReorderLine{ItemID: it.ItemID, Qty: it.Qty, OptionIDs: []int64{}, Note: it.Note, Basket: max(it.Basket, 1)}
		l.NoteTagIDs, l.Note = carryNotes(it, live[it.ItemID], noteMax)
		for _, op := range it.Options {
			id, ok := opts[key{op.Group, op.Name}]
			if !ok {
				out.Missing = append(out.Missing, gone)
				continue lines
			}
			l.OptionIDs = append(l.OptionIDs, id)
		}
		out.Lines = append(out.Lines, l)
	}
	return out, nil
}

// ---- after-sales ----

type Aftersale struct {
	ID        int64      `json:"id"`
	Reason    string     `json:"reason"`
	Detail    string     `json:"detail"`
	Status    string     `json:"status"`
	Reply     string     `json:"reply"`
	CreatedAt time.Time  `json:"created_at"`
	HandledAt *time.Time `json:"handled_at"`
}

const aftersaleCols = `id, reason, detail, status, reply, created_at, handled_at`

type AftersaleInput struct {
	Reason string `json:"reason"`
	Detail string `json:"detail"`
}

var aftersaleReasons = map[string]bool{"wrong_item": true, "missing_item": true, "quality": true,
	"late": true, "not_received": true, "changed_mind": true, "other": true}

// aftersaleWindow is how long after ordering a request can still be made.
const aftersaleWindow = 7 * 24 * time.Hour

// RequestAftersale records the customer's request on an order the store has
// accepted. An order still waiting for the store is simply cancelled instead.
func (a *App) RequestAftersale(ctx context.Context, token string, in AftersaleInput) (*Order, error) {
	in.Detail = strings.TrimSpace(in.Detail)
	if !aftersaleReasons[in.Reason] {
		return nil, ErrValidation("unknown reason")
	}
	if len([]rune(in.Detail)) > 500 {
		return nil, ErrValidation("the description must be at most 500 characters")
	}
	if in.Reason == "other" && in.Detail == "" {
		return nil, ErrValidation("describe what happened")
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var created time.Time
		var service string
		if err := tx.QueryRow(ctx, `SELECT id, created_at, service_type FROM orders WHERE access_token_hash=$1`,
			hashToken(token)).Scan(&id, &created, &service); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		// Only goods orders: the store's order desk lists goods orders alone, so
		// a request on a service or parcel order would sit there unseen.
		if o.Acceptance != "accepted" || service == "dine_in" || o.Kind != KindGoods {
			return Err(http.StatusConflict, "AFTERSALE_NOT_ALLOWED", "this order cannot have an after-sales request")
		}
		if time.Since(created) > aftersaleWindow {
			return Err(http.StatusConflict, "AFTERSALE_TOO_LATE", "after-sales requests are taken for 7 days after ordering")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO order_aftersales (order_id, branch_id, reason, detail) VALUES ($1,$2,$3,$4)
			ON CONFLICT (order_id) DO NOTHING`, id, o.BranchID, in.Reason, in.Detail)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "AFTERSALE_EXISTS", "this order already has an after-sales request")
		}
		if err := bump(ctx, tx, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, id, Actor{Type: "customer"}, "order.aftersale_requested",
			map[string]any{"reason": in.Reason}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: id})
	})
	if err != nil {
		return nil, wrap("request aftersale", err)
	}
	return loadOrder(ctx, a.DB, id)
}

// HandleAftersale records how the store settled a request: resolved (agreed
// and dealt with) or declined, with a word to the customer.
func (a *App) HandleAftersale(ctx context.Context, orderID int64, status, reply string, actor Actor) (*Order, error) {
	reply = strings.TrimSpace(reply)
	if status != "resolved" && status != "declined" {
		return nil, ErrValidation("status must be resolved or declined")
	}
	if len([]rune(reply)) > 500 {
		return nil, ErrValidation("the reply must be at most 500 characters")
	}
	if status == "declined" && reply == "" {
		return nil, ErrValidation("say why the request is declined")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		tag, err := tx.Exec(ctx, `UPDATE order_aftersales SET status=$2, reply=$3, handled_by=NULLIF($4::bigint, 0),
			handled_at=now() WHERE order_id=$1 AND status='open'`, orderID, status, reply, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("there is no open after-sales request on this order")
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, orderID, actor, "order.aftersale_"+status, nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: orderID})
	})
}

// parcelCards puts their shipments on the parcel orders of a list.
func (a *App) parcelCards(ctx context.Context, out *OrderCardPage, idx map[int64]int, ids []int64) error {
	rows, err := a.DB.Query(ctx, `SELECT s.order_id, s.status, s.pay_claim IS NOT NULL,
			s.status = 'quoted' AND s.committed_at IS NULL AND s.quote_until < now(),
			COALESCE(s.line_snap->>'name', l.name, ''), COALESCE(s.line_snap->>'name_en', l.name_en, ''), s.pickup_code,
			(SELECT count(*) FROM parcels p WHERE p.shipment_id = s.order_id),
			(SELECT count(*) FROM parcel_boxes x WHERE x.order_id = s.order_id),
			o.acceptance_status, o.fulfillment_status, s.kind,
			COALESCE((SELECT c.status FROM parcel_claims c WHERE c.order_id = s.order_id ORDER BY c.status IN ('open', 'paid') DESC, c.id DESC LIMIT 1), ''),
			EXISTS (SELECT 1 FROM parcel_claims c WHERE c.order_id = s.order_id AND c.kind = 'lost' AND c.status = 'paid')
		FROM parcel_shipments s JOIN orders o ON o.id = s.order_id LEFT JOIN parcel_lines l ON l.id = s.line_id
		WHERE s.order_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var status, acceptance, fulfillment string
		var claimed, expired, lost bool
		pc := ParcelCard{}
		if err := rows.Scan(&id, &status, &claimed, &expired, &pc.Line, &pc.LineEn, &pc.PickupCode, &pc.Parcels,
			&pc.Boxes, &acceptance, &fulfillment, &pc.Kind, &pc.Claim, &lost); err != nil {
			return err
		}
		c := &out.Orders[idx[id]]
		c.Parcel = &pc
		c.DisplayStatus = parcelStatus(acceptance, fulfillment, status, claimed, expired)
		if lost {
			c.DisplayStatus = "parcel_lost"
		}
		// a shipment taken is reviewed for speed, packing and service (§4.8)
		c.CanReview = !c.Reviewed && !c.ReviewRemoved && c.DisplayStatus == "parcel_done" && c.done != nil && time.Since(*c.done) < reviewWindow
		c.ReviewDaysLeft = 0
		if c.CanReview {
			c.ReviewDaysLeft = reviewDaysLeft(c.done)
		}
		if c.DisplayStatus != "parcel_at_point" {
			pc.PickupCode = ""
		}
	}
	return rows.Err()
}
