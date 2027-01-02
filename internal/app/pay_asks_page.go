package app

// 让 TA 帮忙付款 as its people see it (docs/PAY_FOR_ME_DESIGN.md §4, §6): the
// friend's page behind /pay/<code>, which shows no more of the order than
// §11 lists; what the order's own page says of who pays it; the orders a
// customer paid for others; and who is told what.

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// PayAskLine is a line of the bill besides the goods: packaging, delivery,
// service, tax, or off, all that was taken off.
type PayAskLine struct {
	Key    string `json:"key"`
	Amount int64  `json:"amount"`
}

// PayAskBalance is what the friend has at the store: Left after they pay
// with it; Enough: it pays all of it (DF7).
type PayAskBalance struct {
	Have   int64 `json:"have"`
	Left   int64 `json:"left"`
	Enough bool  `json:"enough"`
	// Frozen: the store froze it
	Frozen bool `json:"frozen,omitempty"`
}

// PayAskPage is the friend's page.
type PayAskPage struct {
	PayAskCard
	Lines []PayAskLine `json:"lines"`
	// Signed in says who reads is known; the rest is for them alone
	SignedIn bool           `json:"signed_in"`
	Balance  *PayAskBalance `json:"balance,omitempty"`
	// Ways are the store's codes to transfer to, for one who may pay now
	Ways []RunPayWay `json:"ways"`
	// Claim is the last transfer the reader said they sent
	Claim *PayClaim `json:"claim,omitempty"`
	// Late: how much the reader may still say they transferred, once it is
	// over (§8)
	Late int64 `json:"late,omitempty"`
	// Progress of the order, to who paid it: shop (not accepted yet),
	// making, ready (to be picked up), way, done, closed
	Progress string `json:"progress,omitempty"`
	// Pickup: it is picked up at the store, not delivered
	Pickup bool `json:"pickup,omitempty"`
	// Back is what came back to who paid, Owed what the store still has to
	// give back to them
	Back int64 `json:"back,omitempty"`
	Owed int64 `json:"owed,omitempty"`
	// Thanks of the one they paid for; Chat: the two's private chat
	Thanks string `json:"thanks,omitempty"`
	Chat   int64  `json:"chat,omitempty"`
	// Order is the order's own page, to the one who placed it alone: they
	// follow it and ask others there
	Order string `json:"order,omitempty"`
}

// payAskLines are the lines of an order's bill besides its goods: with them
// the goods come to the total.
func payAskLines(t Totals) []PayAskLine {
	out := []PayAskLine{}
	tax := int64(0)
	if !t.TaxInclusive {
		tax = t.TaxAmount
	}
	for _, l := range []PayAskLine{{"packaging", t.PackagingFee}, {"delivery", t.DeliveryFee}, {"service", t.ServiceCharge}, {"tax", tax},
		{"off", t.Total - t.Subtotal - t.PackagingFee - t.DeliveryFee - t.ServiceCharge - tax}} {
		if l.Amount != 0 {
			out = append(out, l)
		}
	}
	return out
}

// payAskBack is what came back of what a friend paid for an order, and what
// the store still owes them (DF12): a balance gets its money back as the
// order comes to less; a transfer is given back by the store (P6), or as a
// refund of goods.
func payAskBack(o *Order, how string, paid int64) (back, owed int64) {
	back = o.Refunded
	if how == "credit" {
		back += paid - o.CreditPaid
	} else {
		back += o.OverpaidBack
		owed = o.OverpaidOwed
	}
	return back, owed
}

// payAskProgress is how far an order is, in so many words.
func payAskProgress(o *Order) string {
	switch {
	case o.AcceptanceStatus == "rejected" || o.AcceptanceStatus == "cancelled":
		return "closed"
	case o.AcceptanceStatus == "pending":
		return "shop"
	}
	switch o.FulfillmentStatus {
	case "delivered", "picked_up":
		return "done"
	case "awaiting_pickup":
		return "ready"
	case "none", "awaiting_handoff", "":
		return "making"
	}
	return "way"
}

// payAskGone is what a page is told of a request that is over, when it was
// never theirs: whose and which store's, nothing of the order.
func (p *PayAskPage) gone() {
	p.Goods, p.Lines, p.Pieces, p.Note, p.Amount = []PayAskGood{}, []PayAskLine{}, 0, "", 0
}

// PayAskPageOf is the friend's page of a request. A customer signed in who
// looks at one is written down, for the one who asked (§4.1).
func (a *App) PayAskPageOf(ctx context.Context, code string, customerID int64) (*PayAskPage, error) {
	p, err := readPayAsk(ctx, a.DB, `p.code=$1`, payAskCode(code))
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrNotFound
	}
	if err := a.payAskLooked(ctx, p, customerID); err != nil {
		return nil, err
	}
	cards, err := payAskCards(ctx, a.DB, []int64{p.id}, customerID, true)
	if err != nil {
		return nil, err
	}
	c := cards[p.id]
	if c == nil {
		return nil, ErrNotFound
	}
	out := &PayAskPage{PayAskCard: *c, Lines: []PayAskLine{}, Ways: []RunPayWay{}, SignedIn: customerID != 0}
	o, err := loadOrder(ctx, a.DB, p.orderID)
	if err != nil {
		return nil, err
	}
	out.Lines = payAskLines(o.Totals)
	paid := p.paidBy != 0
	live := out.Status == "open" || out.Status == "paying" || out.Status == "checking"
	if !live && p.customerID != customerID && (!paid || p.paidBy != customerID) {
		out.gone()
	}
	if customerID != 0 && p.customerID == customerID {
		var nonce []byte
		err := a.DB.QueryRow(ctx, `SELECT token_nonce FROM orders WHERE id=$1`, p.orderID).Scan(&nonce)
		out.Order = a.orderToken(nonce)
		return out, err
	}
	if customerID == 0 {
		return out, nil
	}
	if out.Claim, err = scanPayClaim(a.DB.QueryRow(ctx, `SELECT `+payClaimCols+` FROM order_pay_claims c
		WHERE c.order_id=$1 AND c.customer_id=$2 ORDER BY c.id DESC LIMIT 1`, p.orderID, customerID)); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT id FROM deal_threads WHERE kind='member' AND last_sender <> ''
			AND least(customer_id, seller_id) = least($1::bigint, $2::bigint) AND greatest(customer_id, seller_id) = greatest($1::bigint, $2::bigint)), 0)`,
		customerID, p.customerID).Scan(&out.Chat); err != nil {
		return nil, err
	}
	if paid {
		if p.paidBy == customerID {
			out.Progress, out.Pickup = payAskProgress(o), o.ServiceType == "pickup"
			out.Back, out.Owed = payAskBack(o, p.paidHow, p.paidAmount)
			err = a.DB.QueryRow(ctx, `SELECT thanks FROM pay_asks WHERE id=$1`, p.id).Scan(&out.Thanks)
		}
		return out, err
	}
	if !live {
		lo, po, err := payAskRead(ctx, a.DB, p.orderID)
		if err != nil {
			return nil, err
		}
		if out.Late, err = p.lateAmount(ctx, a.DB, customerID, lo, po); err != nil || out.Late == 0 {
			return out, err
		}
	} else if out.Status != "open" && !out.Mine {
		return out, nil
	}
	if out.Ways, err = customerPayWays(ctx, a.DB, p.branchID); err != nil || !live {
		return out, err
	}
	bal, err := customerBalance(ctx, a.DB, p.branchID, customerID, out.Currency)
	if err != nil {
		return nil, err
	}
	have, err := customerCredit(ctx, a.DB, p.branchID, customerID, out.Currency)
	if err != nil {
		return nil, err
	}
	out.Balance = &PayAskBalance{Have: have, Enough: have >= out.Amount, Frozen: bal.Frozen}
	if out.Balance.Enough {
		out.Balance.Left = have - out.Amount
	}
	return out, nil
}

// payAskRead reads an order as the rules of paying it do, without its lock:
// for a page.
func payAskRead(ctx context.Context, q Querier, orderID int64) (*lockedOrder, *payAskOrder, error) {
	var o lockedOrder
	if err := q.QueryRow(ctx, `SELECT id, branch_id, kind, service_type, acceptance_status, fulfillment_status FROM orders WHERE id=$1`, orderID).
		Scan(&o.ID, &o.BranchID, &o.Kind, &o.ServiceType, &o.Acceptance, &o.Fulfillment); err != nil {
		return nil, nil, err
	}
	po, err := readPayAskOrder(ctx, q, orderID)
	return &o, po, err
}

// payAskLooked writes down that a friend looked at an open request, the
// first time; the one who asked sees it on the order's page.
func (a *App) payAskLooked(ctx context.Context, p *payAsk, customerID int64) error {
	if customerID == 0 || customerID == p.customerID || p.status != "open" {
		return nil
	}
	t, err := a.DB.Exec(ctx, `INSERT INTO pay_ask_looks (ask_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, p.id, customerID)
	if err != nil || t.RowsAffected() == 0 {
		return err
	}
	return notify(ctx, a.DB, Event{OrderID: p.orderID})
}

// DeclinePayAsk is a friend saying 这次不了: the one who asked is told, once,
// and nobody else ever is (§5). They may still pay it after all.
func (a *App) DeclinePayAsk(ctx context.Context, code string, customerID int64) error {
	return a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, _ *lockedOrder, po *payAskOrder) error {
		if p.status != "open" {
			return nil // over: there is nothing to say no to
		}
		if p.holder == customerID {
			if po.claim {
				return errRunPayWait
			}
			if err := p.release(ctx, tx); err != nil {
				return err
			}
		}
		t, err := tx.Exec(ctx, `INSERT INTO pay_ask_looks AS l (ask_id, customer_id, declined_at) VALUES ($1,$2,now())
			ON CONFLICT (ask_id, customer_id) DO UPDATE SET declined_at=now() WHERE l.declined_at IS NULL`, p.id, customerID)
		if err != nil || t.RowsAffected() == 0 {
			return err
		}
		if err := a.payAskTell(ctx, tx, p, p.customerID, customerID, "pay_ask_no", po.due); err != nil {
			return err
		}
		return payAskChanged(ctx, tx, p.id, p.branchID, p.orderID)
	})
}

// ---- the one who asked ----

// FriendPaySend is one the request went to: a friend, or a group.
type FriendPaySend struct {
	Friend *PostFace     `json:"friend,omitempty"`
	Chat   int64         `json:"chat,omitempty"`
	Group  *PayAskInside `json:"group,omitempty"`
	// GroupID of the group; the page opens it
	GroupID int64     `json:"group_id,omitempty"`
	At      time.Time `json:"at"`
	// Seen: the friend looked at it (SeenAt on its page), or read the chat;
	// Declined: 这次不了
	Seen     bool       `json:"seen,omitempty"`
	SeenAt   *time.Time `json:"seen_at,omitempty"`
	Declined bool       `json:"declined,omitempty"`
}

// PayAskInside is a group a request went to, by name and picture.
type PayAskInside struct {
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
}

// FriendPay is what an order's own page says of a friend paying it.
type FriendPay struct {
	// Can: a friend may be asked now; Need is what they would pay (DF6)
	Can  bool  `json:"can"`
	Need int64 `json:"need,omitempty"`
	// Ask is the open request, or the one paid; nil when none is
	Ask   *PayAsk   `json:"ask,omitempty"`
	Payer *PostFace `json:"payer,omitempty"`
	// Sends are who it went to, newest first, for who placed the order only
	Sends  []FriendPaySend `json:"sends"`
	Thanks string          `json:"thanks,omitempty"`
}

// FriendPayView adds to an order, for its own page, what a friend paying it
// is about, as customerID may see it.
func (a *App) FriendPayView(ctx context.Context, o *Order, customerID int64) error {
	var err error
	o.FriendPay, err = a.friendPayOf(ctx, o, customerID)
	return err
}

// FriendPayOffer says whether a friend may pay an order being placed first
// (§4.1): Until is when it is cancelled unless somebody did; Why not:
// no_time (too near closing, or the time it is for).
type FriendPayOffer struct {
	Until *time.Time `json:"until,omitempty"`
	Why   string     `json:"why,omitempty"`
}

// QuoteFriendPay adds the offer to a quote of a customer's own; nothing at a
// store where no friend may pay.
func (a *App) QuoteFriendPay(ctx context.Context, q *Quote) error {
	if q.ServiceType != "delivery" && q.ServiceType != "pickup" || q.Input.GroupRun != 0 || q.Totals.Total <= 0 {
		return nil
	}
	if err := payAskReady(ctx, a.DB, q.BranchID); err == errPayAskOff {
		return nil
	} else if err != nil {
		return err
	}
	b, err := readBranch(ctx, a.DB, q.BranchID)
	if err != nil {
		return err
	}
	until, err := payAskUntil(b, time.Now(), q.ScheduledFor)
	switch {
	case err == errPayAskNoTime:
		q.FriendPay = &FriendPayOffer{Why: "no_time"}
	case err != nil:
		return err
	default:
		q.FriendPay = &FriendPayOffer{Until: &until}
	}
	return nil
}

// friendPayOf reads an order's FriendPay as customerID (0: not signed in)
// may see it; nil when there is nothing to say.
func (a *App) friendPayOf(ctx context.Context, o *Order, customerID int64) (*FriendPay, error) {
	if o.Kind != KindGoods || o.ServiceType != "delivery" && o.ServiceType != "pickup" {
		return nil, nil
	}
	po, err := readPayAskOrder(ctx, a.DB, o.ID)
	if err != nil {
		return nil, err
	}
	lo := &lockedOrder{ID: o.ID, Kind: o.Kind, ServiceType: o.ServiceType, Acceptance: o.AcceptanceStatus, Fulfillment: o.FulfillmentStatus}
	out := &FriendPay{Sends: []FriendPaySend{}}
	mine := customerID != 0 && po.customer == customerID
	if !po.asked {
		if !mine || !po.can || !lo.atStore() || po.left <= 0 || po.claim {
			return nil, nil
		}
		if err := payAskReady(ctx, a.DB, o.BranchID); err == errPayAskOff {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		out.Can, out.Need = true, po.due
		return out, nil
	}
	p, err := readPayAsk(ctx, a.DB, `p.order_id=$1 AND `+payAskTellsSQL+`
		ORDER BY p.paid_by IS NOT NULL DESC, p.status = 'open' DESC, p.id DESC LIMIT 1`, o.ID)
	if err != nil || p == nil {
		return nil, err
	}
	cards, err := payAskCards(ctx, a.DB, []int64{p.id}, po.customer, false)
	if err != nil || cards[p.id] == nil {
		return nil, err
	}
	ask := cards[p.id].PayAsk
	out.Ask, out.Payer = &ask, cards[p.id].Payer
	if !mine {
		// whoever has the order's link sees that a friend pays it, not the
		// link to pay it with, nor what was written to them
		ask.Code, ask.Note = "", ""
		return out, nil
	}
	if err := a.DB.QueryRow(ctx, `SELECT thanks FROM pay_asks WHERE id=$1`, p.id).Scan(&out.Thanks); err != nil {
		return nil, err
	}
	out.Sends, err = a.friendPaySends(ctx, p.id)
	return out, err
}

func (a *App) friendPaySends(ctx context.Context, askID int64) ([]FriendPaySend, error) {
	out := []FriendPaySend{}
	friends, groups := []int64{}, []int64{}
	err := rowsEach(ctx, a.DB, `SELECT COALESCE(s.customer_id, l.customer_id, 0), COALESCE(s.thread_id, 0), COALESCE(s.group_id, 0), COALESCE(s.created_at, l.seen_at),
			l.seen_at IS NOT NULL OR COALESCE(CASE WHEN t.customer_id = s.customer_id THEN t.customer_read_id ELSE t.other_read_id END >= s.msg_id, false),
			l.seen_at, l.declined_at IS NOT NULL
		FROM (SELECT * FROM pay_ask_sends WHERE ask_id=$1) s
		LEFT JOIN deal_threads t ON t.id = s.thread_id
		FULL JOIN (SELECT * FROM pay_ask_looks WHERE ask_id=$1) l ON l.customer_id = s.customer_id
		ORDER BY 4 DESC LIMIT 50`, []any{askID}, func(r pgx.Rows) error {
		var x FriendPaySend
		var friend int64
		if err := r.Scan(&friend, &x.Chat, &x.GroupID, &x.At, &x.Seen, &x.SeenAt, &x.Declined); err != nil {
			return err
		}
		friends, groups = append(friends, friend), append(groups, x.GroupID)
		out = append(out, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, friends)
	if err != nil {
		return nil, err
	}
	names := map[int64]PayAskInside{}
	if err := rowsEach(ctx, a.DB, `SELECT id, name, avatar FROM chat_groups WHERE id = ANY($1)`, []any{groups}, func(r pgx.Rows) error {
		var id int64
		var f PayAskInside
		err := r.Scan(&id, &f.Name, &f.Avatar)
		names[id] = f
		return err
	}); err != nil {
		return nil, err
	}
	for i := range out {
		if g := groups[i]; g != 0 {
			f := names[g]
			out[i].Group = &f
		} else {
			f := faces[friends[i]]
			out[i].Friend = &f
		}
	}
	return out, nil
}

// NewPayAskLink gives the open request of a customer's order another link:
// the one before, sent to the wrong place, works no more (§6). The cards in
// the chats are of the request, and go on. Not while a friend is paying.
func (a *App) NewPayAskLink(ctx context.Context, token string, customerID int64) (string, error) {
	orderID, err := tokenOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return "", err
	}
	code := newPayAskCode()
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := payAskToSend(ctx, tx, orderID, customerID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pay_asks SET code=$2 WHERE id=$1`, p.id, code); err != nil {
			return err
		}
		if err := audit(ctx, tx, p.branchID, orderID, Actor{Type: "customer", ID: customerID}, "pay_ask.link", nil); err != nil {
			return err
		}
		return payAskChanged(ctx, tx, p.id, p.branchID, orderID)
	})
	return code, err
}

// ThankPayer is a word of thanks to the friend who paid the customer's
// order, on their page and among their messages; once.
func (a *App) ThankPayer(ctx context.Context, token string, customerID int64, words string) error {
	in := PayAskIn{Note: words}
	if err := in.clean(); err != nil {
		return err
	}
	if in.Note == "" {
		return ErrValidation("say something")
	}
	if err := a.payAskNoteOK(ctx, in.Note); err != nil {
		return err
	}
	orderID, err := tokenOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := readPayAsk(ctx, tx, `p.order_id=$1 AND p.paid_by IS NOT NULL ORDER BY p.id DESC LIMIT 1 FOR UPDATE`, orderID)
		if err != nil {
			return err
		}
		if p == nil {
			return ErrInvalidState("no friend paid this order")
		}
		t, err := tx.Exec(ctx, `UPDATE pay_asks SET thanks=$2 WHERE id=$1 AND thanks=''`, p.id, in.Note)
		if err != nil || t.RowsAffected() == 0 {
			return err
		}
		if err := a.payAskTell(ctx, tx, p, p.paidBy, customerID, "pay_ask_thanks", p.paidAmount, "words", in.Note); err != nil {
			return err
		}
		return payAskChanged(ctx, tx, p.id, p.branchID, orderID)
	})
}

// ---- the orders a friend may be asked for, and those one paid ----

// PayAskable is an order of the customer's a friend can pay, for the chats'
// 让 TA 付款.
type PayAskable struct {
	Token     string     `json:"token"`
	PublicNo  string     `json:"public_no"`
	Store     string     `json:"store"`
	Logo      string     `json:"logo,omitempty"`
	Goods     []CardItem `json:"goods"`
	Pieces    int        `json:"pieces"`
	Amount    int64      `json:"amount"`
	Currency  string     `json:"currency"`
	CreatedAt time.Time  `json:"created_at"`
	// Asked: its request is open; ExpiresAt when it waits for a friend
	Asked     bool       `json:"asked,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// PayAskables are the customer's orders a friend can be asked to pay now,
// the newest first.
func (a *App) PayAskables(ctx context.Context, customerID int64) ([]PayAskable, error) {
	out := []PayAskable{}
	orders, err := queryOrders(ctx, a.DB, `o.customer_id=$1 AND o.kind='goods' AND o.service_type IN ('delivery','pickup')
		AND o.acceptance_status IN ('pending','accepted') AND o.payer_customer_id IS NULL AND o.group_run_id IS NULL
		AND o.created_at > now() - interval '3 days'`, customerID)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		if len(out) >= 20 {
			break
		}
		f, err := a.friendPayOf(ctx, o, customerID)
		if err != nil {
			return nil, err
		}
		if f == nil || !f.Can && (f.Ask == nil || f.Ask.Status != "open") {
			continue
		}
		if err := a.CustomerOrderView(ctx, o); err != nil {
			return nil, err
		}
		x := PayAskable{PublicNo: o.PublicNo, Store: o.Store.Name, Logo: o.Store.LogoURL, Goods: []CardItem{}, Amount: f.Need,
			Currency: o.Currency, CreatedAt: o.CreatedAt}
		if f.Ask != nil {
			x.Asked, x.ExpiresAt, x.Amount = true, f.Ask.ExpiresAt, f.Ask.Amount
		}
		for _, it := range o.Items {
			if it.VoidReason != "" || it.LineKind == "fee" {
				continue
			}
			x.Pieces += it.Qty
			if len(x.Goods) < payAskFaces {
				x.Goods = append(x.Goods, CardItem{Name: it.Name, NameEn: it.NameEn, Qty: it.Qty, ImageURL: it.ImageURL})
			}
		}
		var nonce []byte
		if err := a.DB.QueryRow(ctx, `SELECT token_nonce FROM orders WHERE id=$1`, o.ID).Scan(&nonce); err != nil {
			return nil, err
		}
		x.Token = a.orderToken(nonce)
		out = append(out, x)
	}
	return out, nil
}

// PaidFor is an order the customer paid for a friend, in their list.
type PaidFor struct {
	PayAskCard
	Progress string `json:"progress"`
	Pickup   bool   `json:"pickup,omitempty"`
	Back     int64  `json:"back,omitempty"`
	Owed     int64  `json:"owed,omitempty"`
}

// PaidForPage is a page of them; Next is the cursor of the following one.
type PaidForPage struct {
	Orders []PaidFor `json:"orders"`
	Next   int64     `json:"next"`
}

// PaidForOthers lists the orders the customer paid for friends, newest first.
func (a *App) PaidForOthers(ctx context.Context, customerID, before int64) (*PaidForPage, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM pay_asks WHERE paid_by=$1 AND id < $2 ORDER BY id DESC LIMIT $3`, customerID, before, orderPageSize+1)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := &PaidForPage{Orders: []PaidFor{}}
	if len(ids) > orderPageSize {
		ids = ids[:orderPageSize]
		out.Next = ids[len(ids)-1]
	}
	cards, err := payAskCards(ctx, a.DB, ids, customerID, false)
	if err != nil {
		return nil, err
	}
	of := make([]int64, 0, len(ids))
	for _, c := range cards {
		of = append(of, c.order)
	}
	orders, err := queryOrders(ctx, a.DB, `o.id = ANY($1)`, of)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*Order{}
	for _, o := range orders {
		byID[o.ID] = o
	}
	for _, id := range ids {
		c := cards[id]
		if c == nil || byID[c.order] == nil {
			continue
		}
		x := PaidFor{PayAskCard: *c, Progress: payAskProgress(byID[c.order]), Pickup: byID[c.order].ServiceType == "pickup"}
		x.Back, x.Owed = payAskBack(byID[c.order], c.PaidHow, c.Amount)
		out.Orders = append(out.Orders, x)
	}
	return out, nil
}

// ---- who is told ----

// payAskTell tells one of the two (to) what happened with a request: in
// their messages, and on their phone. about is who the words name.
func (a *App) payAskTell(ctx context.Context, tx pgx.Tx, p *payAsk, to, about int64, event string, amount int64, args ...string) error {
	if to == 0 {
		return nil
	}
	var store, currency, code string
	var nonce []byte
	if err := tx.QueryRow(ctx, `SELECT CASE WHEN br.is_main THEN b.name ELSE br.name END, o.currency, o.token_nonce, p.code
		FROM pay_asks p JOIN orders o ON o.id = p.order_id JOIN branches b ON b.id = o.branch_id JOIN brands br ON br.id = o.brand_id WHERE p.id=$1`, p.id).
		Scan(&store, &currency, &nonce, &code); err != nil {
		return err
	}
	faces, err := customerFaces(ctx, tx, []int64{about})
	if err != nil {
		return err
	}
	// the one who asked reads it on their order, a friend on the page they pay on
	link := "/pay/" + code
	if to == p.customerID {
		link = "/o/" + a.orderToken(nonce)
	}
	sum := fmtMoney(amount, currency)
	args = append([]string{"name", faces[about].Name, "amount", sum}, args...)
	key := "sys.order." + event
	m := Message{Kind: "order", Title: a.sysTextIn(ctx, tx, "zh", key, args...), TitleEn: a.sysTextIn(ctx, tx, "en", key, args...),
		Body: store + " · " + sum, BodyEn: store + " · " + sum, Link: link, Key: "order." + event, Args: map[string]string{"store": store}}
	for i := 0; i+1 < len(args); i += 2 {
		m.Args[args[i]] = args[i+1]
	}
	if err := tell(ctx, tx, to, m); err != nil {
		return err
	}
	return enqueue(ctx, tx, "order_push", orderPushJob{CustomerID: to, Event: event, Args: args, Body: m.Body, URL: link})
}

// payerTold tells the friend who paid an order what the store did with it:
// closed it, took money off it, gave them money back. Nothing for any other
// order. How much it is now the page says, not the message.
func (a *App) payerTold(ctx context.Context, tx pgx.Tx, orderID int64, event string) error {
	p, err := readPayAsk(ctx, tx, `p.order_id=$1 AND p.paid_by IS NOT NULL ORDER BY p.id DESC LIMIT 1`, orderID)
	if err != nil || p == nil {
		return err
	}
	return a.payAskTell(ctx, tx, p, p.paidBy, p.customerID, event, p.paidAmount)
}

// payerNews is what of an order's news its payer hears too.
func payerNews(event string) bool {
	return event == "item_voided" || event == "refunded" || strings.HasPrefix(event, "delivery_closed")
}

// payAskChanged has every page that shows a request read it again: the
// cards in the chats, the order's own page, the store's.
func payAskChanged(ctx context.Context, tx pgx.Tx, askID, branchID, orderID int64) error {
	if err := payAskMoved(ctx, tx, askID); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
}
