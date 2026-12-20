package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// 在线和多久前在线 (docs/IM_UX_DESIGN.md §6.18). A page of the site that is in
// front of its person says so every 45 seconds, and once more when it goes
// out of view; the other side of a one-to-one conversation then sees "在线",
// or how long ago they were. Who is behind a page is a seat (the presence
// table, migration 00306):
//
//	c<id>          a customer
//	u<id>          a member of staff, a rider, an administrator
//	b<id>.<desk>   a store, as one of its desks: chat (its customers'
//	               conversations), support (its messages with the platform),
//	               hire (those who applied for its jobs). Online while someone
//	               who may answer there has the back office in view.
//	p.support      the platform, while an administrator has its back office in view
//
// A store's and the platform's seats are shared by their people: one of them
// putting the page away does not make the store away; nobody saying anything
// for PresenceOnline does.
//
// What a side may see: a customer may hide theirs (消息设置, customers.
// online_hidden): stores, riders and other customers then see nothing, and
// they see no other customer's either; the platform's support still sees it.
// Someone who blocked the other side is not shown to them. Groups and the
// read-only pages show none.

// PresenceOnline is how long a page that said it is in view counts as there:
// pages say so every 45 seconds.
const PresenceOnline = 90 * time.Second

// presenceGap: a seat that stays the same is written at most this often.
const presenceGap = 20 * time.Second

// The desks a store's seat can be of.
const (
	DeskChat    = "chat"
	DeskSupport = "support"
	DeskHire    = "hire"
)

// PlatformSeat is the platform, as those who write to it see it.
const PlatformSeat = "p.support"

func CustomerSeat(id int64) string { return "c" + idStr(id) }
func UserSeat(id int64) string     { return "u" + idStr(id) }
func StoreSeat(branchID int64, desk string) string {
	return "b" + idStr(branchID) + "." + desk
}

// personalSeat: one person's own, which goes away when their page does.
func personalSeat(s string) bool { return strings.HasPrefix(s, "c") || strings.HasPrefix(s, "u") }

// Presence is what one side sees of the other: online now, or when last
// seen. A side the viewer may not see, or that was never seen, has none.
type Presence struct {
	Online bool      `json:"online"`
	SeenAt time.Time `json:"seen_at"`
	Who    string    `json:"who,omitempty"` // "store" or "support": someone of theirs, not one person
}

type presenceMark struct {
	at   time.Time
	away bool
}

var presenceWrote sync.Map // seat -> presenceMark: what this server last wrote

// Here notes that the person behind these seats has a page in view (away
// false), or just put it away. Only a person's own seats go away.
func (a *App) Here(ctx context.Context, seats []string, away bool) error {
	now := time.Now()
	var write []string
	for _, s := range seats {
		if s == "" || (away && !personalSeat(s)) {
			continue
		}
		if v, ok := presenceWrote.Load(s); ok {
			if m := v.(presenceMark); m.away == away && now.Sub(m.at) < presenceGap {
				continue
			}
		}
		presenceWrote.Store(s, presenceMark{at: now, away: away})
		write = append(write, s)
	}
	if len(write) == 0 {
		return nil
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO presence (seat, seen_at, away) SELECT unnest($1::text[]), now(), $2
		ON CONFLICT (seat) DO UPDATE SET seen_at = now(), away = EXCLUDED.away`, write, away)
	if err != nil {
		for _, s := range write {
			presenceWrote.Delete(s)
		}
	}
	return err
}

// presenceOf answers the seats that were ever seen.
func (a *App) presenceOf(ctx context.Context, seats []string) (map[string]*Presence, error) {
	out := map[string]*Presence{}
	if len(seats) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT seat, seen_at, NOT away AND seen_at > now() - make_interval(secs => $2)
		FROM presence WHERE seat = ANY($1)`, seats, PresenceOnline.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		p := &Presence{}
		if err := rows.Scan(&s, &p.SeenAt, &p.Online); err != nil {
			return nil, err
		}
		switch {
		case s == PlatformSeat:
			p.Who = "support"
		case strings.HasPrefix(s, "b"):
			p.Who = "store"
		}
		out[s] = p
	}
	return out, rows.Err()
}

// seatPresence is one seat: a store's desk, the platform, a rider.
func (a *App) seatPresence(ctx context.Context, seat string) (*Presence, error) {
	m, err := a.presenceOf(ctx, []string{seat})
	return m[seat], err
}

// presenceViewer is who looks at customers: the platform sees them all; a
// customer who hides their own sees no other customer's (Viewer 0: a store
// or a rider).
type presenceViewer struct {
	platform bool
	customer int64
}

// customersPresence is what the viewer may see of these customers.
func (a *App) customersPresence(ctx context.Context, ids []int64, v presenceViewer) (map[int64]*Presence, error) {
	out := map[int64]*Presence{}
	if len(ids) == 0 {
		return out, nil
	}
	if v.customer != 0 {
		var hidden bool
		if err := a.DB.QueryRow(ctx, `SELECT online_hidden FROM customers WHERE id=$1`, v.customer).Scan(&hidden); err != nil {
			return nil, err
		}
		if hidden {
			return out, nil
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, p.seen_at, NOT p.away AND p.seen_at > now() - make_interval(secs => $2)
		FROM customers c JOIN presence p ON p.seat = 'c' || c.id
		WHERE c.id = ANY($1) AND ($3 OR NOT c.online_hidden)`, ids, PresenceOnline.Seconds(), v.platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		p := &Presence{}
		if err := rows.Scan(&id, &p.SeenAt, &p.Online); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// customerPresence is one customer, as the viewer may see them.
func (a *App) customerPresence(ctx context.Context, id int64, v presenceViewer) (*Presence, error) {
	if id == 0 {
		return nil, nil
	}
	m, err := a.customersPresence(ctx, []int64{id}, v)
	return m[id], err
}

// StaffSeats are the seats a member of staff who has the store's back office
// in view keeps: their own, and the desks they may answer at.
func StaffSeats(userID, branchID int64, chat, support, hire bool) []string {
	out := []string{UserSeat(userID)}
	if chat {
		out = append(out, StoreSeat(branchID, DeskChat))
	}
	if support {
		out = append(out, StoreSeat(branchID, DeskSupport))
	}
	if hire {
		out = append(out, StoreSeat(branchID, DeskHire))
	}
	return out
}

// SetShowOnline says whether stores, riders and other customers see whether the
// customer is online (消息设置, §6.18).
func (a *App) SetShowOnline(ctx context.Context, customerID int64, on bool) error {
	_, err := a.DB.Exec(ctx, `UPDATE customers SET online_hidden = NOT $2 WHERE id=$1`, customerID, on)
	return err
}

// dealOther is the seat of the other side of a second-hand deal or a job's
// conversation for one of its sides, "" when they may not be seen (they
// blocked the viewer); customer is set when it is a customer.
func dealOther(t *dealThread, side string) (seat string, customer int64) {
	if side == "other" { // the seller, the store or the person hiring looks at the buyer or applicant
		if t.CustBlocked {
			return "", 0
		}
		return CustomerSeat(t.CustomerID), t.CustomerID
	}
	if t.OtherBlocked {
		return "", 0
	}
	if t.BranchID != 0 {
		return StoreSeat(t.BranchID, DeskHire), 0
	}
	return CustomerSeat(t.SellerID), t.SellerID
}

// dealPresence is what one side of a deal or job conversation sees of the other.
func (a *App) dealPresence(ctx context.Context, t *dealThread, p DealParty) (*Presence, error) {
	seat, cust := dealOther(t, t.sideOf(p))
	switch {
	case seat == "":
		return nil, nil
	case cust != 0:
		return a.customerPresence(ctx, cust, presenceViewer{customer: p.CustomerID})
	}
	return a.seatPresence(ctx, seat)
}

// applicantsPresence says on a poster's list of applications whether each
// applicant is online, or when they were: a store sees them as a store sees
// its customers, a person hiring as one customer sees another. An applicant
// who blocked the poster is not shown to them.
func (a *App) applicantsPresence(ctx context.Context, p Poster, list []*StoreApplication) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	for i, s := range list {
		ids[i] = s.ID
	}
	rows, err := a.DB.Query(ctx, `SELECT x.id, x.customer_id FROM hire_applications x
		LEFT JOIN deal_threads t ON t.application_id = x.id
		WHERE x.id = ANY($1) AND t.customer_blocked_at IS NULL`, ids)
	if err != nil {
		return err
	}
	who := map[int64]int64{} // application -> applicant
	var custs []int64
	for rows.Next() {
		var app, cust int64
		if err := rows.Scan(&app, &cust); err != nil {
			rows.Close()
			return err
		}
		who[app] = cust
		custs = append(custs, cust)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	seen, err := a.customersPresence(ctx, custs, presenceViewer{customer: p.CustomerID})
	if err != nil {
		return err
	}
	for _, s := range list {
		if c, ok := who[s.ID]; ok {
			s.Presence = seen[c]
		}
	}
	return nil
}

// OrderCustomer is the customer of an order as the order popup shows them
// beside "联系顾客": whether they have an account (an order placed without
// one has nobody to write to), and online or when they were.
type OrderCustomer struct {
	Registered bool      `json:"registered"`
	Presence   *Presence `json:"presence,omitempty"`
}

// OrderCustomerPresence answers for an order of the store; brands as in
// ChatCustomerOfOrder. The store sees its customers as in its chats.
func (a *App) OrderCustomerPresence(ctx context.Context, branchID, orderID int64, brands []int64) (*OrderCustomer, error) {
	id, err := a.ChatCustomerOfOrder(ctx, branchID, orderID, brands)
	var ae *Error
	if errors.As(err, &ae) && ae.Code == "CHAT_NO_ACCOUNT" {
		return &OrderCustomer{}, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := a.customerPresence(ctx, id, presenceViewer{})
	return &OrderCustomer{Registered: true, Presence: p}, err
}
