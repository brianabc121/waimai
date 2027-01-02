package app

// 让 TA 帮忙付款 in the chats (docs/PAY_FOR_ME_DESIGN.md §4.4, §5; brian
// 2027-01-02: “可以直接把付款申请通过im端发给他的朋友”): the request goes as a
// card into a friend's private chat or a group customers made. The card keeps
// which request it is and nothing else: the store, the goods, the amount and
// how it stands are read whenever it is shown, so nobody can make one up, and
// every card sent changes by itself once it is paid or over.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// payAskFaces: so many goods have their picture on a card.
const payAskFaces = 3

// PayAskGood is a product of the order as a friend reads it: what and how
// many, never the note with it.
type PayAskGood struct {
	Name   string `json:"name"`
	NameEn string `json:"name_en,omitempty"`
	Pic    string `json:"pic,omitempty"`
	Qty    int    `json:"qty"`
	Amount int64  `json:"amount"`
}

// PayAskCard is a request to pay as one who got it, or sent it, sees it in
// a chat and on its page. What is here is all a friend is told of the order
// (§11): never the address, the phone, the notes or the rider.
type PayAskCard struct {
	PayAsk
	Asker  PostFace     `json:"asker"`
	Store  string       `json:"store"`
	Logo   string       `json:"logo,omitempty"`
	Goods  []PayAskGood `json:"goods"`
	Pieces int          `json:"pieces"`
	// Payer: who is paying it now, whose transfer is looked at, who paid;
	// for those signed in
	Payer *PostFace `json:"payer,omitempty"`
	// Role of the one looking: asker, friend, "" nobody signed in
	Role string `json:"role"`
	// Declined: the one looking said 这次不了
	Declined bool `json:"declined,omitempty"`
	id       int64
	order    int64
	branch   int64
}

// payAskCards reads requests as the customer (0: nobody signed in) sees
// them now. In a card the goods are the first few.
func payAskCards(ctx context.Context, q Querier, ids []int64, viewer int64, all bool) (map[int64]*PayAskCard, error) {
	out := map[int64]*PayAskCard{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT p.id, p.order_id, p.branch_id, p.customer_id, p.code, p.timing, p.status, p.end_reason, p.note,
			CASE WHEN p.paid_by IS NULL THEN o.total ELSE p.paid_amount END, o.currency, p.expires_at, p.hold_until, COALESCE(p.paid_how, ''), p.paid_at,
			COALESCE(p.paid_by, p.holder_id, 0), COALESCE(p.hold_until > clock_timestamp(), false), p.status = 'open' AND `+runPayWaitsSQL+`,
			CASE WHEN br.is_main THEN b.name ELSE br.name END, COALESCE(NULLIF(br.logo_url, ''), b.logo_url),
			EXISTS (SELECT 1 FROM pay_ask_looks l WHERE l.ask_id = p.id AND l.customer_id = $2 AND l.declined_at IS NOT NULL)
		FROM pay_asks p JOIN orders o ON o.id = p.order_id JOIN branches b ON b.id = o.branch_id JOIN brands br ON br.id = o.brand_id
		WHERE p.id = ANY($1)`, ids, viewer)
	if err != nil {
		return nil, err
	}
	people := []int64{}
	asker, payer, byOrder := map[int64]int64{}, map[int64]int64{}, map[int64][]*PayAskCard{}
	for rows.Next() {
		c := &PayAskCard{Goods: []PayAskGood{}}
		var who, paying int64
		var hold *time.Time
		var held, claim bool
		if err := rows.Scan(&c.id, &c.order, &c.branch, &who, &c.Code, &c.Timing, &c.Status, &c.EndReason, &c.Note, &c.Amount, &c.Currency, &c.ExpiresAt,
			&hold, &c.PaidHow, &c.PaidAt, &paying, &held, &claim, &c.Store, &c.Logo, &c.Declined); err != nil {
			rows.Close()
			return nil, err
		}
		switch {
		case c.PaidAt != nil:
		case claim:
			c.Status = "checking"
		case c.Status == "open" && held:
			c.Status, c.HoldUntil = "paying", hold
		default:
			paying = 0
		}
		switch viewer {
		case 0:
		case who:
			c.Role = "asker"
		default:
			c.Role = "friend"
		}
		asker[c.id] = who
		people = append(people, who)
		if viewer != 0 && paying != 0 {
			c.Mine = paying == viewer
			payer[c.id] = paying
			people = append(people, paying)
		}
		out[c.id] = c
		byOrder[c.order] = append(byOrder[c.order], c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, q, people)
	if err != nil {
		return nil, err
	}
	for id, c := range out {
		c.Asker = faces[asker[id]]
		if who := payer[id]; who != 0 {
			f := faces[who]
			c.Payer = &f
		}
	}
	orders := make([]int64, 0, len(byOrder))
	for id := range byOrder {
		orders = append(orders, id)
	}
	// a closed order still shows what was ordered (as CustomerOrdersAt)
	err = rowsEach(ctx, q, `SELECT i.order_id, i.name, i.name_en, COALESCE(m.image_url, ''), i.qty, i.line_total
		FROM order_items i JOIN orders o ON o.id = i.order_id LEFT JOIN menu_items m ON m.id = i.item_id
		WHERE i.order_id = ANY($1) AND i.void_reason = '' AND i.line_kind <> 'fee'
			AND (i.prep_status <> 'cancelled' OR o.acceptance_status IN ('cancelled', 'rejected'))
		ORDER BY i.id`, []any{orders}, func(r pgx.Rows) error {
		var id int64
		var g PayAskGood
		if err := r.Scan(&id, &g.Name, &g.NameEn, &g.Pic, &g.Qty, &g.Amount); err != nil {
			return err
		}
		for _, c := range byOrder[id] {
			c.Pieces += g.Qty
			if all || len(c.Goods) < payAskFaces {
				c.Goods = append(c.Goods, g)
			}
		}
		return nil
	})
	return out, err
}

// payAskShownSQL: the request p was sent where the customer $2 reads it, is
// theirs, or they opened its link: nobody reads one by counting its number.
const payAskShownSQL = `(p.customer_id = $2 OR p.paid_by = $2 OR p.holder_id = $2
	OR EXISTS (SELECT 1 FROM pay_ask_looks l WHERE l.ask_id = p.id AND l.customer_id = $2)
	OR EXISTS (SELECT 1 FROM pay_ask_sends s WHERE s.ask_id = p.id AND (s.customer_id = $2
		OR EXISTS (SELECT 1 FROM chat_group_members m WHERE m.group_id = s.group_id AND m.customer_id = $2 AND m.left_at IS NULL))))`

// viewPayAsks is the card of a request in a group customers made.
func (a *App) viewPayAsks(ctx context.Context, v CardViewer, cs []*CardView, _ string) error {
	if v.Kind == "store" || v.Kind == "customer" && v.CustomerID == 0 {
		return nil
	}
	ids := make([]int64, 0, len(cs))
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	if v.Kind == "customer" {
		rows, err := a.DB.Query(ctx, `SELECT p.id FROM pay_asks p WHERE p.id = ANY($1) AND `+payAskShownSQL, ids, v.CustomerID)
		if err != nil {
			return err
		}
		if ids, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return err
		}
	}
	asks, err := payAskCards(ctx, a.DB, ids, v.CustomerID, false)
	if err != nil {
		return err
	}
	for _, c := range cs {
		p := asks[c.ID]
		if p == nil {
			continue
		}
		c.Name, c.Ask, c.State = p.Store, p, "ended"
		switch p.Status {
		case "open", "paying", "checking":
			c.State = "ok"
		}
	}
	return nil
}

// payAskRef is what a private chat's message of a request keeps.
type payAskRef struct {
	Ask int64 `json:"ask"`
}

// dressPayAsks reads the requests among a private chat's messages as the
// reader sees them now: the card, and the grey line once one is paid.
func (a *App) dressPayAsks(ctx context.Context, viewer int64, list []DealMessage) error {
	at := map[int]int64{}
	ids := []int64{}
	for i := range list {
		if list[i].Kind != "payask" {
			continue
		}
		var r payAskRef
		if json.Unmarshal(list[i].Data, &r) == nil && r.Ask != 0 {
			at[i] = r.Ask
			ids = append(ids, r.Ask)
		}
		list[i].Data = json.RawMessage(`{}`)
	}
	asks, err := payAskCards(ctx, a.DB, ids, viewer, false)
	if err != nil {
		return err
	}
	for i, id := range at {
		if c := asks[id]; c != nil {
			b, err := json.Marshal(c)
			if err != nil {
				return err
			}
			list[i].Data = b
		}
	}
	return nil
}

// ---- who it can go to (Q5) ----

// PayAskFriend is someone a request can be sent to.
type PayAskFriend struct {
	PostFace
	// Mutual: the two follow each other; LastAt when they last wrote in private
	Mutual bool       `json:"mutual"`
	LastAt *time.Time `json:"last_at,omitempty"`
}

// PayAskPeople are the friends and the groups a customer may ask: who they
// follow and who follows them back, who wrote to them in private, and the
// groups customers made they are in.
type PayAskPeople struct {
	Friends []PayAskFriend `json:"friends"`
	Groups  []PayAskGroup  `json:"groups"`
}

// PayAskGroup is a group a request can be sent to.
type PayAskGroup struct {
	GroupFace
	LastAt *time.Time `json:"last_at,omitempty"`
}

// payAskFriendSQL are the ones customer $1 may ask, last the newest first:
// never an account of the platform, which pays nothing, nor one who took the
// customer off their contacts: to them the chat is a stranger's, where only
// words go (strangers.go).
const payAskFriendSQL = `SELECT f.other, bool_or(f.mutual) mutual, max(f.at) at FROM (
		SELECT x.target_id other, true mutual, NULL::timestamptz at FROM customer_follows x
			JOIN customer_follows y ON y.follower_id = x.target_id AND y.target_id = x.follower_id
			WHERE x.follower_id = $1 AND NOT x.by_ops AND NOT y.by_ops
				AND NOT EXISTS (SELECT 1 FROM customer_contacts h WHERE h.owner_id = x.target_id AND h.person_id = $1 AND h.state = 'hidden')
		UNION ALL
		SELECT CASE WHEN t.customer_id = $1 THEN t.seller_id ELSE t.customer_id END,
			false, t.last_at FROM deal_threads t WHERE t.kind = 'member' AND (t.customer_id = $1 OR t.seller_id = $1)
			AND EXISTS (SELECT 1 FROM deal_messages m WHERE m.thread_id = t.id AND m.sender = CASE WHEN t.customer_id = $1 THEN 'other' ELSE 'customer' END)) f
	JOIN customers c ON c.id = f.other AND c.closed_at IS NULL AND c.ops_at IS NULL
	WHERE NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $1 AND k.blocked_id = f.other) OR (k.customer_id = f.other AND k.blocked_id = $1))
	GROUP BY f.other`

// PayAskPeopleOf lists whom a customer may send a request to.
func (a *App) PayAskPeopleOf(ctx context.Context, customerID int64) (*PayAskPeople, error) {
	out := &PayAskPeople{Friends: []PayAskFriend{}, Groups: []PayAskGroup{}}
	ids := []int64{}
	if err := rowsEach(ctx, a.DB, payAskFriendSQL+` ORDER BY at DESC NULLS LAST, other DESC LIMIT 200`, []any{customerID}, func(r pgx.Rows) error {
		var id int64
		var f PayAskFriend
		if err := r.Scan(&id, &f.Mutual, &f.LastAt); err != nil {
			return err
		}
		ids, out.Friends = append(ids, id), append(out.Friends, f)
		return nil
	}); err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		out.Friends[i].PostFace = faces[id]
	}
	// one without a page yet cannot be named to SendPayAsk
	out.Friends = slices.DeleteFunc(out.Friends, func(f PayAskFriend) bool { return f.Handle == "" })
	groups, err := a.MyGroups(ctx, customerID)
	if err != nil {
		return nil, err
	}
	met, err := meetupGroups(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if g.Kind == "own" && g.Status == "active" && !met[g.ID] {
			out.Groups = append(out.Groups, PayAskGroup{GroupFace: g.GroupFace, LastAt: g.LastAt})
		}
	}
	return out, nil
}

// meetupGroups are the groups made for meetups that a customer is in: no
// request goes there (ownGroupSend).
func meetupGroups(ctx context.Context, q Querier, customerID int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	err := rowsEach(ctx, q, `SELECT g.id FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id
		WHERE m.customer_id=$1 AND m.left_at IS NULL AND g.meetup_id IS NOT NULL`, []any{customerID}, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		out[id] = true
		return err
	})
	return out, err
}

// ---- sending (DF2, DF14) ----

var errPayAskStranger = Err(http.StatusForbidden, "PAY_ASK_STRANGER", "only friends can be asked here: who you follow and follows you, or who wrote to you; send others the link")

// PayAskSendIn is where a request goes: a friend, by their page's number, or
// a group; with the words, which are the request's from then on.
type PayAskSendIn struct {
	Handle string  `json:"handle"`
	Group  int64   `json:"group"`
	Note   *string `json:"note"`
}

// PayAskSent says where the card went.
type PayAskSent struct {
	Thread int64 `json:"thread,omitempty"`
	Group  int64 `json:"group,omitempty"`
}

// payAskNoteOK checks the words of a request before anything is written.
func (a *App) payAskNoteOK(ctx context.Context, note string) error {
	if note == "" {
		return nil
	}
	c, err := a.checkText(ctx, note, true)
	if err != nil {
		return err
	}
	if c.Block {
		return errBlocked(c.BlockRule)
	}
	return nil
}

// payAskToSend is the open request of an order of the customer's, locked, to
// be sent to one more: not while somebody is paying it (§4.3).
func payAskToSend(ctx context.Context, tx pgx.Tx, orderID, customerID int64) (*payAsk, error) {
	p, err := openPayAsk(ctx, tx, orderID)
	if err != nil {
		return nil, err
	}
	if p == nil || p.customerID != customerID || p.late {
		return nil, errPayAskOver
	}
	return p, payAskIdle(ctx, tx, p)
}

// SendPayAsk sends the request of a customer's order to a friend or a group:
// one card to each; the same one again says where it is.
func (a *App) SendPayAsk(ctx context.Context, token string, customerID int64, in PayAskSendIn) (*PayAskSent, error) {
	if (in.Handle == "") == (in.Group == 0) {
		return nil, ErrValidation("a friend or a group")
	}
	words := PayAskIn{}
	if in.Note != nil {
		words.Note = *in.Note
		if err := words.clean(); err != nil {
			return nil, err
		}
		if err := a.payAskNoteOK(ctx, words.Note); err != nil {
			return nil, err
		}
	}
	orderID, err := tokenOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return nil, err
	}
	post := &payAskPost{order: orderID, customer: customerID}
	if in.Note != nil {
		post.note = &words.Note
	}
	if in.Group != 0 {
		if own, err := isOwnGroup(ctx, a.DB, in.Group); err != nil {
			return nil, err
		} else if !own {
			return nil, errCardNotHere
		}
		if _, err := a.ownGroupSend(ctx, customerID, in.Group, GroupSendIn{Kind: "cards", ask: post}); err != nil {
			return nil, err
		}
		return &PayAskSent{Group: in.Group}, nil
	}
	return a.sendPayAskTo(ctx, in.Handle, post)
}

// sendPayAskTo sends a request into the private chat with a friend.
func (a *App) sendPayAskTo(ctx context.Context, handle string, post *payAskPost) (*PayAskSent, error) {
	var other int64
	err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&other)
	if isNoRows(err) {
		return nil, errPersonNotFound
	} else if err != nil {
		return nil, err
	}
	var friend bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM (`+payAskFriendSQL+`) x WHERE x.other = $2)`, post.customer, other).Scan(&friend); err != nil {
		return nil, err
	}
	if !friend {
		return nil, errPayAskStranger
	}
	chat, err := a.StartDM(ctx, post.customer, handle)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &PayAskSent{Thread: chat.ID}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := post.begin(ctx, tx, other, 0)
		if err != nil || p == nil {
			return err
		}
		side, t, err := memberThread(ctx, tx, post.customer, chat.ID, true)
		if err != nil {
			return err
		}
		sent := &SentDeal{Tips: []string{}}
		if err := a.sendDealIn(ctx, tx, rules, side, t, dealMsg{Kind: "payask", Data: payAskRef{Ask: p.id}, AlertKey: "payask"}, nil, sent); err != nil {
			return err
		}
		return post.sent(ctx, tx, p, other, chat.ID, 0, sent.ID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// payAskPost is a request on its way into a chat.
type payAskPost struct {
	order, customer int64
	note            *string
	// there: the message of the card that is there already
	there int64
}

// begin locks the request and says whether it may go to one more; nil when
// it is there already.
func (s *payAskPost) begin(ctx context.Context, tx pgx.Tx, friend, group int64) (*payAsk, error) {
	p, err := payAskToSend(ctx, tx, s.order, s.customer)
	if err != nil {
		return nil, err
	}
	if s.note != nil && *s.note != p.note {
		if _, err := tx.Exec(ctx, `UPDATE pay_asks SET note=$2 WHERE id=$1`, p.id, *s.note); err != nil {
			return nil, err
		}
	}
	// a card taken back is there no more: it may go again
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT s.msg_id FROM pay_ask_sends s
			LEFT JOIN deal_messages d ON d.id = s.msg_id AND s.customer_id IS NOT NULL
			LEFT JOIN chat_group_messages g ON g.id = s.msg_id AND s.group_id IS NOT NULL
		WHERE s.ask_id=$1 AND (s.customer_id=NULLIF($2::bigint, 0) OR s.group_id=NULLIF($3::bigint, 0))
			AND COALESCE(d.id, g.id) IS NOT NULL AND COALESCE(d.recalled_at, g.recalled_at) IS NULL), 0)`,
		p.id, friend, group).Scan(&s.there); err != nil || s.there != 0 {
		return nil, err
	}
	if friend == 0 {
		return p, nil
	}
	set, err := readPayAskSettings(ctx, tx)
	if err != nil {
		return nil, err
	}
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM pay_ask_sends s JOIN pay_asks x ON x.id = s.ask_id
		WHERE s.customer_id=$1 AND x.customer_id=$2 AND s.created_at > now() - interval '1 day'`, friend, s.customer).Scan(&today); err != nil {
		return nil, err
	}
	if today >= set.Rules.ToOne {
		return nil, ErrD(http.StatusConflict, "PAY_ASK_LIMIT", "too many requests to pay", map[string]any{"why": "one", "max": set.Rules.ToOne})
	}
	return p, nil
}

// sent writes down where the request went, and the page of who asked reads it.
func (s *payAskPost) sent(ctx context.Context, tx pgx.Tx, p *payAsk, friend, thread, group, msg int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO pay_ask_sends (ask_id, customer_id, thread_id, group_id, msg_id)
		VALUES ($1, NULLIF($2::bigint, 0), NULLIF($3::bigint, 0), NULLIF($4::bigint, 0), $5)
		ON CONFLICT DO NOTHING`, p.id, friend, thread, group, msg); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE pay_ask_sends SET thread_id=NULLIF($3::bigint, 0), msg_id=$5, created_at=now()
		WHERE ask_id=$1 AND (customer_id=NULLIF($2::bigint, 0) OR group_id=NULLIF($4::bigint, 0)) AND msg_id <> $5`, p.id, friend, thread, group, msg); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: p.branchID, OrderID: p.orderID})
}

// ---- every card sent, as it goes (§5) ----

// payAskMoved has every page that shows the request's card read it again,
// in the same transaction that changed it.
func payAskMoved(ctx context.Context, tx pgx.Tx, askID int64) error {
	type send struct{ thread, group, msg int64 }
	rows, err := tx.Query(ctx, `SELECT COALESCE(thread_id, 0), COALESCE(group_id, 0), msg_id FROM pay_ask_sends WHERE ask_id=$1 ORDER BY id`, askID)
	if err != nil {
		return err
	}
	sends, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (send, error) {
		var s send
		return s, r.Scan(&s.thread, &s.group, &s.msg)
	})
	if err != nil {
		return err
	}
	for _, s := range sends {
		if s.thread != 0 {
			t := &dealThread{ID: s.thread, Kind: "member"}
			if err := tx.QueryRow(ctx, `SELECT customer_id, seller_id FROM deal_threads WHERE id=$1`, s.thread).Scan(&t.CustomerID, &t.SellerID); err != nil {
				return err
			}
			if err := dealNotify(ctx, tx, t); err != nil {
				return err
			}
		}
		if s.group != 0 {
			if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET changed_at = now() WHERE id=$1`, s.msg); err != nil {
				return err
			}
			if err := groupNotify(ctx, tx, &chatGroup{ID: s.group}); err != nil {
				return err
			}
		}
	}
	return nil
}

// payAskSaid leaves the grey line “阿杰帮小周付了 ₱469” where the request
// was sent: in every group, and in the private chat with who paid.
func (a *App) payAskSaid(ctx context.Context, tx pgx.Tx, p *payAsk, payer, amount int64, currency string) error {
	rows, err := tx.Query(ctx, `SELECT COALESCE(s.thread_id, 0), COALESCE(s.group_id, 0) FROM pay_ask_sends s LEFT JOIN chat_groups g ON g.id = s.group_id
		WHERE s.ask_id=$1 AND (s.customer_id=$2 AND s.thread_id IS NOT NULL OR g.status='active') ORDER BY s.id`, p.id, payer)
	if err != nil {
		return err
	}
	to, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]int64, error) {
		var x [2]int64
		return x, r.Scan(&x[0], &x[1])
	})
	if err != nil {
		return err
	}
	for _, x := range to {
		if x[1] != 0 {
			g, err := loadOwnGroup(ctx, tx, x[1], false)
			if err != nil {
				return err
			}
			if err := a.ownSys(ctx, tx, g, payer, ownSysLine{Type: "payask_paid", By: payer, Who: p.customerID, Text: fmtMoney(amount, currency)}); err != nil {
				return err
			}
			if err := groupNotify(ctx, tx, g); err != nil {
				return err
			}
			continue
		}
		t, err := loadDealThread(ctx, tx, x[0], true)
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "payask", Data: payAskRef{Ask: p.id}}); err != nil {
			return err
		}
	}
	return nil
}
