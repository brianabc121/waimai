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
		// +63 (917) 123-4567 as 639171234567
		phone := orderno.Digits(strings.NewReplacer("+", "", "(", "", ")", "").Replace(f.Phone))
		if strings.TrimSpace(f.Phone) != "" && len(phone) < 6 {
			return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "at least the last 6 digits of the phone",
				map[string]any{"field": "phone"})
		}
		if len(phone) > 10 {
			// +63 917 123 4567, 0917 123 4567 and 917 123 4567 alike
			phone = phone[len(phone)-10:]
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
			p := arg(phone)
			where = append(where, "(o.customer_phone LIKE '%' || "+p+" OR o.contact_phone LIKE '%' || "+p+")")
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

// AdminOrderCard is an order as the 订单查询 page shows it: the order with
// the customer's contacts cut, its store, and the conversations about it.
type AdminOrderCard struct {
	Order *Order          `json:"order"`
	Store AdminOrderStore `json:"store"`
	Chats AdminOrderChats `json:"chats"`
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

// cutContact is what is shown of a contact the platform has not asked to see.
func cutContact(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "••••"
}

// AdminOrder is an order for the 订单查询 page.
func (a *App) AdminOrder(ctx context.Context, id int64) (*AdminOrderCard, error) {
	o, err := a.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	o.CustomerPhone, o.ContactPhone = OpenMaskPhone(o.CustomerPhone), OpenMaskPhone(o.ContactPhone)
	o.ContactWechat, o.ContactTelegram = cutContact(o.ContactWechat), cutContact(o.ContactTelegram)
	o.ContactLine, o.ContactWhatsapp = cutContact(o.ContactLine), cutContact(o.ContactWhatsapp)
	out := &AdminOrderCard{Order: o}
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
