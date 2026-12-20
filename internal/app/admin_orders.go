package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/orderno"
)

// The platform's 订单查询 page (docs/ORDER_NO_DESIGN.md §6.3, Q10): support
// pastes the number a customer or a store reads out and the order opens,
// read only. A tail (the last 6 digits) is the same on several orders a day
// over the platform, so it needs the day, the store or the phone too.

// AdminOrderFind is what support typed: Q the order number, its tail or the
// store's own number (Hippo-5); Date the store's day (2026-12-15); Store a
// store's or merchant's name or its slug; Phone the customer's or the
// contact's phone, or its last digits.
type AdminOrderFind struct {
	Q, Date, Store, Phone string
}

// AdminOrderHit is an order found on the 订单查询 page.
type AdminOrderHit struct {
	OrderHit
	BranchID   int64  `json:"branch_id"`
	Store      string `json:"store"`
	MerchantID int64  `json:"merchant_id"`
	Merchant   string `json:"merchant"`
	// Phone is the customer's, cut (+63••••••0123)
	Phone string `json:"phone"`
}

// adminOrderDays is how far back a tail, a store's number or a phone is
// looked for when no day is given; a whole number finds an order of any day.
const adminOrderDays = 31

// adminOrderHits is the most the page lists.
const adminOrderHits = 50

// ErrOrderNeedMore: a tail or a store's number alone names several orders.
var ErrOrderNeedMore = Err(http.StatusUnprocessableEntity, "ORDER_NEED_MORE",
	"the last digits or the store's number need the day, the store or the phone too")

// AdminFindOrders finds orders over the platform: a whole order number on
// any day; its last 6 digits, or a store's own number, with the day, the
// store or the phone; a phone alone. The newest first, at most 50.
func (a *App) AdminFindOrders(ctx context.Context, f AdminOrderFind) ([]AdminOrderHit, error) {
	kind, d := orderno.Read(f.Q)
	q := strings.TrimSpace(f.Q)
	where := []string{}
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	switch kind {
	case orderno.Wrong:
		return nil, ErrOrderNoWrong
	case orderno.Whole:
		where = append(where, "o.order_no = "+arg(d))
	default:
		date, store := strings.TrimSpace(f.Date), strings.TrimSpace(f.Store)
		// +63 (917) 123-4567 (or +63 0917…) as 639171234567; dialled at
		// home, 0917 123 4567 as 9171234567 (docs/PHONE_CHECK_DESIGN.md §10)
		phone := phoneSearch(f.Phone)
		if strings.TrimSpace(f.Phone) != "" && len(phone) < ledgerPhoneMin {
			// the hits show the phone's last 4 digits: by any ending the
			// hidden ones were found one at a time, ten tries each, with no
			// reason asked and nothing in the log (review 4985cb9 D-1), so
			// only the whole number finds its orders
			return nil, ErrD(http.StatusUnprocessableEntity, "PHONE_WHOLE", "type the whole phone number",
				map[string]any{"field": "phone"})
		}
		switch {
		case kind == orderno.Tail:
			where = append(where, "o.order_no LIKE '%' || "+arg(d))
		case q != "":
			where = append(where, "lower(o.public_no) = lower("+arg(q)+")")
		case phone == "":
			return nil, ErrValidation("say the order number, its last 6 digits, or the phone")
		}
		if date == "" && store == "" && phone == "" {
			return nil, ErrOrderNeedMore
		}
		if date != "" {
			day, err := time.Parse("2006-01-02", date)
			if err != nil {
				return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the day as 2026-12-15", map[string]any{"field": "date"})
			}
			// the number starts with the store's own day
			p := day.Format("20060102")
			where = append(where, "o.order_no BETWEEN "+arg(p+"000000000000")+" AND "+arg(p+"999999999999"))
		} else {
			where = append(where, "o.created_at > now() - make_interval(days => "+arg(adminOrderDays)+")")
		}
		if store != "" {
			s := arg(like(store))
			where = append(where, "(b.name ILIKE "+s+" OR m.name ILIKE "+s+" OR b.slug = lower("+arg(store)+"))")
		}
		if phone != "" {
			// the whole number as kept (+639171234567), or without the
			// country's code (9171234567): what is left in front of it is
			// a code of 1 to 3 digits
			p := arg(phone)
			where = append(where, "("+phoneWholeSQL("o.customer_phone", p)+" OR "+phoneWholeSQL("o.contact_phone", p)+")")
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.kind, o.order_type, o.service_type,
			o.acceptance_status, o.fulfillment_status, o.total, o.currency, o.created_at, b.timezone,
			b.id, b.name, m.id, m.name, o.customer_phone
		FROM orders o JOIN branches b ON b.id = o.branch_id JOIN merchants m ON m.id = b.merchant_id
		WHERE `+strings.Join(where, " AND ")+` ORDER BY o.created_at DESC, o.id DESC LIMIT `+fmt.Sprint(adminOrderHits), args...)
	if err != nil {
		return nil, wrap("admin order lookup", err)
	}
	defer rows.Close()
	out := []AdminOrderHit{}
	for rows.Next() {
		var h AdminOrderHit
		var acceptance, fulfillment, phone string
		if err := rows.Scan(&h.ID, &h.OrderNo, &h.PublicNo, &h.Kind, &h.OrderType, &h.ServiceType, &acceptance, &fulfillment,
			&h.Total, &h.Currency, &h.CreatedAt, &h.Timezone, &h.BranchID, &h.Store, &h.MerchantID, &h.Merchant, &phone); err != nil {
			return nil, err
		}
		h.Status = DisplayStatus(acceptance, fulfillment)
		h.Phone = OpenMaskPhone(phone)
		out = append(out, h)
	}
	return out, rows.Err()
}

// phoneWholeSQL says the phone in col is the number p (its digits): the same
// digits, or p after a country's code of 1 to 3 digits or a 0 dialled at
// home.
func phoneWholeSQL(col, p string) string {
	d := `regexp_replace(` + col + `, '\D', '', 'g')`
	return `(` + d + ` = ` + p + ` OR (length(` + d + `) - length(` + p + `) BETWEEN 1 AND 3 AND right(` + d + `, length(` + p + `)) = ` + p + `))`
}

// AdminOrderCard is an order as the 订单查询 page shows it: the order with
// the customer's contacts cut, its store, and the conversations about it.
type AdminOrderCard struct {
	Order *AdminOrderView `json:"order"`
	Store AdminOrderStore `json:"store"`
	Chats AdminOrderChats `json:"chats"`
}

// AdminOrderView is the order on the 订单查询 card: only the fields listed
// here, so that nothing of the customer goes with it unless it is put here
// on purpose (review 4985cb9 F1-2, D-2: the whole order carried a change's
// phones and accounts before and after, the customer's request to change
// them, and a parcel's claim and packages with the customer's phone, all
// whole, past the reason asked for the contacts and its log). The phones
// are cut; the address is the store's to deliver to, as before.
type AdminOrderView struct {
	ID            int64  `json:"id"`
	OrderNo       string `json:"order_no"`
	PublicNo      string `json:"public_no"`
	DaySeq        *int   `json:"day_seq,omitempty"`
	Kind          string `json:"kind"`
	OrderType     string `json:"order_type"`
	ServiceType   string `json:"service_type"`
	DisplayStatus string `json:"display_status"`
	PaymentStatus string `json:"payment_status"`
	CloseReason   string `json:"close_reason"`
	CustomerName  string `json:"customer_name"`
	// CustomerPhone and ContactPhone are cut (+63••••••0123): whole only
	// through AdminOrderContactsOf, with a reason
	CustomerPhone string `json:"customer_phone"`
	ContactPhone  string `json:"contact_phone"`
	AddressLine   string `json:"address_line"`
	AddressUnit   string `json:"address_unit"`
	Currency      string `json:"currency"`
	Timezone      string `json:"timezone"`
	Totals        Totals `json:"totals"`
	CreditPaid    int64  `json:"credit_paid"`
	Due           int64  `json:"due"`
	Refunded      int64  `json:"refunded"`

	CreatedAt        time.Time  `json:"created_at"`
	ScheduledFor     *time.Time `json:"scheduled_for"`
	AcceptedAt       *time.Time `json:"accepted_at"`
	PackedAt         *time.Time `json:"packed_at"`
	HandedOffAt      *time.Time `json:"handed_off_at"`
	DetailsChangedAt *time.Time `json:"details_changed_at"`
	CompletedAt      *time.Time `json:"completed_at"`
	ClosedAt         *time.Time `json:"closed_at"`

	Items    []AdminOrderLine    `json:"items"`
	Delivery *AdminOrderDelivery `json:"delivery"`
	Refunds  []AdminOrderRefund  `json:"refunds"`
}

// AdminOrderLine is a line of the order.
type AdminOrderLine struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Qty        int    `json:"qty"`
	PrepStatus string `json:"prep_status"`
	LineTotal  int64  `json:"line_total"`
}

// AdminOrderDelivery is when the rider took the order and brought it.
type AdminOrderDelivery struct {
	RiderName   string     `json:"rider_name"`
	Status      string     `json:"status"`
	PickedUpAt  *time.Time `json:"picked_up_at"`
	DeliveredAt *time.Time `json:"delivered_at"`
}

// AdminOrderRefund is a refund: when, how much and why.
type AdminOrderRefund struct {
	At     time.Time `json:"at"`
	Amount int64     `json:"amount"`
	Reason string    `json:"reason"`
}

// adminOrderView copies the listed fields of the order.
func adminOrderView(o *Order) *AdminOrderView {
	v := &AdminOrderView{ID: o.ID, OrderNo: o.OrderNo, PublicNo: o.PublicNo, DaySeq: o.DaySeq, Kind: o.Kind,
		OrderType: o.OrderType, ServiceType: o.ServiceType, DisplayStatus: o.DisplayStatus, PaymentStatus: o.PaymentStatus,
		CloseReason: o.CloseReason, CustomerName: o.CustomerName,
		CustomerPhone: OpenMaskPhone(o.CustomerPhone), ContactPhone: OpenMaskPhone(o.ContactPhone),
		AddressLine: o.AddressLine, AddressUnit: o.AddressUnit, Currency: o.Currency, Timezone: o.Timezone,
		Totals: o.Totals, CreditPaid: o.CreditPaid, Due: o.Due, Refunded: o.Refunded,
		CreatedAt: o.CreatedAt, ScheduledFor: o.ScheduledFor, AcceptedAt: o.AcceptedAt, PackedAt: o.PackedAt,
		HandedOffAt: o.HandedOffAt, DetailsChangedAt: o.DetailsChangedAt, CompletedAt: o.CompletedAt, ClosedAt: o.ClosedAt,
		Items: []AdminOrderLine{}, Refunds: []AdminOrderRefund{}}
	for _, it := range o.Items {
		v.Items = append(v.Items, AdminOrderLine{ID: it.ID, Name: it.Name, Qty: it.Qty, PrepStatus: it.PrepStatus, LineTotal: it.LineTotal})
	}
	if d := o.Delivery; d != nil {
		v.Delivery = &AdminOrderDelivery{RiderName: d.RiderName, Status: d.Status, PickedUpAt: d.PickedUpAt, DeliveredAt: d.DeliveredAt}
	}
	for _, r := range o.Refunds {
		v.Refunds = append(v.Refunds, AdminOrderRefund{At: r.At, Amount: r.Amount, Reason: r.Reason})
	}
	return v
}

// AdminOrderStore is the store that has the order and its merchant.
type AdminOrderStore struct {
	BranchID   int64  `json:"branch_id"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	MerchantID int64  `json:"merchant_id"`
	Merchant   string `json:"merchant"`
}

// AdminOrderChats are the conversations the order is in, as the platform's
// pages open them: the customer and the store (a chat_threads id), the
// customer and the platform (the support party), the customer and the
// rider (the order's id). 0 or "" where there is none.
type AdminOrderChats struct {
	StoreChat int64  `json:"store_chat"`
	Support   string `json:"support"`
	Rider     int64  `json:"rider"`
}

// AdminOrderContacts are an order's customer contacts, whole: seen only
// once the platform said why (admin_view_logs, kind order).
type AdminOrderContacts struct {
	Phone    string `json:"phone"`
	Contact  string `json:"contact_phone"`
	Wechat   string `json:"wechat"`
	Telegram string `json:"telegram"`
	Line     string `json:"line"`
	Whatsapp string `json:"whatsapp"`
}

// AdminOrder is an order for the 订单查询 page.
func (a *App) AdminOrder(ctx context.Context, id int64) (*AdminOrderCard, error) {
	o, err := a.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &AdminOrderCard{Order: adminOrderView(o)}
	err = a.DB.QueryRow(ctx, `SELECT b.id, b.name, b.slug, m.id, m.name,
			COALESCE((SELECT t.id FROM chat_threads t WHERE t.branch_id = o.branch_id AND t.customer_id = o.customer_id
				ORDER BY (t.brand_id IS NOT DISTINCT FROM o.brand_id) DESC, t.last_at DESC LIMIT 1), 0),
			COALESCE((SELECT s.party FROM support_threads s WHERE s.party = 'c_' || o.customer_id), ''),
			COALESCE((SELECT r.order_id FROM rider_threads r WHERE r.order_id = o.id), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id JOIN merchants m ON m.id = b.merchant_id WHERE o.id=$1`, id).
		Scan(&out.Store.BranchID, &out.Store.Name, &out.Store.Slug, &out.Store.MerchantID, &out.Store.Merchant, &out.Chats.StoreChat, &out.Chats.Support, &out.Chats.Rider)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return out, err
}

// AdminOrderContactsOf are an order's customer contacts, whole. The caller
// has noted why the platform looks (LogView, ViewOrder).
func (a *App) AdminOrderContactsOf(ctx context.Context, id int64) (*AdminOrderContacts, error) {
	var c AdminOrderContacts
	err := a.DB.QueryRow(ctx, `SELECT customer_phone, contact_phone, contact_wechat, contact_telegram, contact_line, contact_whatsapp
		FROM orders WHERE id=$1`, id).Scan(&c.Phone, &c.Contact, &c.Wechat, &c.Telegram, &c.Line, &c.Whatsapp)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &c, err
}
