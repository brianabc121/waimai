package app

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/orderno"
	"github.com/jackc/pgx/v5"
)

// Card messages in conversations (docs/CARD_MESSAGE_DESIGN.md): what a stored
// card message keeps, the look-up a page of messages makes, what a customer
// did with the cards, the links a pasted text names, and where a card the
// customer copied can be pasted (§6.6).

// cardsStored is how a card message is kept: its cards with the price each
// product has now, which the pages show as "sent at ₱180" once it changes
// (Q13); and what the conversation lists show for it.
func (a *App) cardsStored(ctx context.Context, body string) (stored, lastKind, lastText string) {
	refs := cardsOfBody(body)
	if len(refs) == 0 {
		return body, "cards", ""
	}
	lastKind = "card:" + refs[0].K
	vs, err := a.CardViews(ctx, CardViewer{Kind: "platform"}, refs, "")
	if err != nil {
		return body, lastKind, ""
	}
	price := map[CardRef]int64{}
	for _, v := range vs {
		if v.K == "item" {
			price[CardRef{K: v.K, ID: v.ID, B: v.B}] = v.Price
		}
	}
	for i, r := range refs {
		refs[i].P = price[CardRef{K: r.K, ID: r.ID, B: r.B}]
	}
	return cardsBody(refs), lastKind, cardsPreviewOf(vs)
}

// CardLook is what a page of messages asks: the cards on it, and the
// messages (their client ids) whose cards they are.
type CardLook struct {
	Cards []CardRef `json:"cards"`
	Msgs  []string  `json:"msgs"`
}

// CardMsg is what one card message has beside its cards: the prices its
// products were sent with, and — for the store or the platform that sent it
// — whether the customer opened them, claimed a coupon from them (Q15).
type CardMsg struct {
	// Promo: one of the store's offers (card_sends.go); the customer can say no more under it
	Promo   bool      `json:"promo,omitempty"`
	Sent    []CardRef `json:"sent,omitempty"`
	Opened  []CardRef `json:"opened,omitempty"`
	Claimed []CardRef `json:"claimed,omitempty"`
}

type CardLookOut struct {
	Cards []CardView         `json:"cards"`
	Msgs  map[string]CardMsg `json:"msgs"`
}

// LookCards answers a page of messages: its cards as the viewer sees them
// now, and for the messages of the viewer's own conversations the prices
// they were sent with and what the customer did.
func (a *App) LookCards(ctx context.Context, v CardViewer, in CardLook, lang string) (*CardLookOut, error) {
	views, err := a.CardViews(ctx, v, in.Cards, lang)
	if err != nil {
		return nil, err
	}
	out := &CardLookOut{Cards: views, Msgs: map[string]CardMsg{}}
	ids := []string{}
	for _, m := range in.Msgs {
		if m = strings.TrimSpace(m); m != "" && len(m) <= 80 && len(ids) < cardViewMax {
			ids = append(ids, m)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	// the messages of the viewer's own conversations
	var chatWhere, supportWhere string
	args := []any{ids}
	switch v.Kind {
	case "customer":
		chatWhere, supportWhere = `t.customer_id = $2`, `t.customer_id = $2`
		args = append(args, v.CustomerID)
	case "store":
		chatWhere, supportWhere = `t.branch_id = $2`, `t.branch_id = $2`
		args = append(args, v.BranchID)
	default:
		chatWhere, supportWhere = `true`, `true`
	}
	rows, err := a.DB.Query(ctx, `SELECT 'chat', m.client_msg_id, m.body, m.thread_id, m.promo FROM chat_messages m JOIN chat_threads t ON t.id = m.thread_id
			WHERE m.kind = 'cards' AND m.client_msg_id = ANY($1) AND `+chatWhere+`
		UNION ALL SELECT 'support', m.client_msg_id, m.body, m.thread_id, false FROM support_messages m JOIN support_threads t ON t.id = m.thread_id
			WHERE m.kind = 'cards' AND m.client_msg_id = ANY($1) AND `+supportWhere, args...)
	if err != nil {
		return nil, err
	}
	type held struct {
		chat   string
		thread int64
	}
	mine := map[string]held{}
	for rows.Next() {
		var chat, id, body string
		var thread int64
		var promo bool
		if err := rows.Scan(&chat, &id, &body, &thread, &promo); err != nil {
			rows.Close()
			return nil, err
		}
		cm := out.Msgs[id]
		cm.Promo = promo
		for _, r := range cardsOfBody(body) {
			if r.P > 0 {
				cm.Sent = append(cm.Sent, r)
			}
		}
		out.Msgs[id] = cm
		mine[id] = held{chat, thread}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if v.Kind == "customer" {
		return out, nil // what the customer did is for the store to see (§11.4)
	}
	// the events of the messages that are the viewer's: a store sees its
	// chats', the platform its support's
	evs, err := a.DB.Query(ctx, `SELECT chat, thread_id, client_msg_id, k, card_id, event FROM card_events WHERE client_msg_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer evs.Close()
	for evs.Next() {
		var chat, id, k, ev string
		var thread, card int64
		if err := evs.Scan(&chat, &thread, &id, &k, &card, &ev); err != nil {
			return nil, err
		}
		h, ok := mine[id]
		if !ok || h.chat != chat || h.thread != thread || (v.Kind == "store" && chat != "chat") {
			continue
		}
		cm := out.Msgs[id]
		r := CardRef{K: k, ID: card}
		if ev == "open" {
			cm.Opened = append(cm.Opened, r)
		} else {
			cm.Claimed = append(cm.Claimed, r)
		}
		out.Msgs[id] = cm
	}
	return out, evs.Err()
}

// CardEvent is a customer opening a card of a message, or claiming its
// coupon: in a store's chat (Slug names it) or in the platform's support.
type CardEvent struct {
	Chat string `json:"chat"` // chat or support
	Slug string `json:"slug,omitempty"`
	Msg  string `json:"msg"`
	K    string `json:"k"`
	ID   int64  `json:"id"`
}

// NoteCardEvent keeps what a customer did with a card, once. Only a
// conversation of the customer's own counts; nothing else is checked, as it
// tells the store only about the customer's own doing.
func (a *App) NoteCardEvent(ctx context.Context, customerID int64, ev CardEvent, what string) error {
	ev.Msg = strings.TrimSpace(ev.Msg)
	if ev.K == "order" {
		return nil // a customer opening their own order tells the store nothing
	}
	if ev.Msg == "" || len(ev.Msg) > 80 || !cardKinds[ev.K] || ev.ID <= 0 || (what != "open" && what != "claim") {
		return ErrValidation("unknown card")
	}
	var thread int64
	var err error
	switch ev.Chat {
	case "chat":
		var bid int64
		if bid, err = a.ChatBranch(ctx, ev.Slug); err != nil {
			return err
		}
		err = a.DB.QueryRow(ctx, `SELECT id FROM chat_threads WHERE customer_id=$1 AND branch_id=$2`, customerID, bid).Scan(&thread)
	case "support":
		err = a.DB.QueryRow(ctx, `SELECT id FROM support_threads WHERE party=$1`, customerIM(customerID)).Scan(&thread)
	default:
		return ErrValidation("unknown conversation")
	}
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO card_events (chat, thread_id, client_msg_id, k, card_id, customer_id, event)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, ev.Chat, thread, ev.Msg, ev.K, ev.ID, customerID, what)
	return err
}

// ---- links pasted into a conversation (§6.3) ----

var (
	mallStoreRe = regexp.MustCompile(`^/mall/s/([A-Za-z0-9_-]+)(/offers)?/?$`)
	oldStoreRe  = regexp.MustCompile(`^/s/([A-Za-z0-9_-]+)/?$`)
	// the links a text names: ours are found by their host afterwards
	linkRe = regexp.MustCompile(`https?://[^\s<>"'，。、）)]+`)
)

// Unfurled is the card a pasted link is.
type Unfurled struct {
	Card CardRef  `json:"card"`
	View CardView `json:"view"`
}

// UnfurlCard reads a link pasted into a conversation: a store's page, a
// product on it, its offers page and a coupon there, a customer's coupon or
// order (only for that customer). ownHosts are the hosts that are this
// system (the one the page was opened at); a store's own page is found by
// its host. Anything else is not a card: ErrNotFound.
func (a *App) UnfurlCard(ctx context.Context, v CardViewer, raw string, ownHosts []string, lang string) (*Unfurled, error) {
	raw = strings.TrimSpace(raw)
	if m := linkRe.FindString(raw); m != "" {
		raw = m
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || len(raw) > 600 {
		return nil, ErrNotFound
	}
	host := normHost(u.Host)
	q := u.Query()
	num := func(k string) int64 {
		n, _ := strconv.ParseInt(q.Get(k), 10, 64)
		return n
	}
	path := strings.TrimSuffix(u.Path, "/")
	var slug, page string // page: "" the store's, "offers"
	own := false
	for _, h := range ownHosts {
		if normHost(h) == host {
			own = true
		}
	}
	site, err := a.SiteFor(ctx, host)
	if err != nil {
		return nil, err
	}
	switch {
	case site.OwnSite():
		// a store's own page: / and /offers
		slug = site.Store.Slug
		switch path {
		case "":
		case "/offers":
			page = "offers"
		default:
			if !strings.HasPrefix(path, "/me/coupons") && path != "/orders" {
				return nil, ErrNotFound
			}
		}
	case !own:
		return nil, ErrNotFound
	default:
		if m := mallStoreRe.FindStringSubmatch(path); m != nil {
			slug = m[1]
			if m[2] != "" {
				page = "offers"
			}
		} else if m := oldStoreRe.FindStringSubmatch(path); m != nil {
			slug = m[1]
		}
	}
	var ref CardRef
	mk, isMarket := marketLinkCard(path)
	hk, isHouse := houseLinkCard(ctx, a.DB, path)
	switch {
	case isMarket && own && !site.OwnSite():
		ref = mk
	case isHouse && own && !site.OwnSite():
		ref = hk
	case path == "/me/coupons" && num("c") > 0:
		ref = CardRef{K: "mycoupon", ID: num("c")}
	case path == "/orders" && q.Get("no") != "":
		if v.Kind != "customer" {
			return nil, ErrNotFound
		}
		// the link names the order number (docs/ORDER_NO_DESIGN.md §6.1)
		var no string
		err := a.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE order_no=$1 AND customer_id=$2`,
			orderno.Digits(q.Get("no")), v.CustomerID).Scan(&no)
		if isNoRows(err) {
			return nil, Err(http.StatusNotFound, "CARD_NOT_YOURS", "this order is not yours")
		}
		if err != nil {
			return nil, err
		}
		ref = CardRef{K: "order", N: no}
	case slug != "":
		b, err := branchBySlug(ctx, a.DB, slug)
		if isNoRows(err) || err == ErrNotFound {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		br, err := brandBySlug(ctx, a.DB, b.ID, slug)
		if err != nil {
			return nil, err
		}
		switch {
		case page == "" && num("item") > 0:
			ref = CardRef{K: "item", ID: num("item"), B: br.ID}
			if br.IsMain {
				ref.B = 0
			}
		case page == "offers" && num("coupon") > 0:
			ref = CardRef{K: "coupon", ID: num("coupon")}
		default:
			ref = CardRef{K: "store", ID: br.ID}
		}
	default:
		return nil, ErrNotFound
	}
	views, err := a.CardViews(ctx, v, []CardRef{ref}, lang)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 || views[0].State == "invalid" {
		if ref.K == "mycoupon" || ref.K == "order" {
			return nil, Err(http.StatusNotFound, "CARD_NOT_YOURS", "this is someone else's")
		}
		return nil, ErrNotFound
	}
	// a product of another store named in the link is not this store's
	if ref.K == "item" || ref.K == "coupon" {
		var bid int64
		tbl := map[string]string{"item": "menu_items", "coupon": "coupon_batches"}[ref.K]
		if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM `+tbl+` WHERE id=$1`, ref.ID).Scan(&bid); err != nil {
			return nil, ErrNotFound
		}
		b, _ := branchBySlug(ctx, a.DB, slug)
		if b == nil || b.ID != bid {
			return nil, ErrNotFound
		}
	}
	return &Unfurled{Card: ref, View: views[0]}, nil
}

// ---- where a copied card can be pasted (§6.6.3, §6.6.5) ----

// PasteTarget is a conversation of the customer's that takes the card.
type PasteTarget struct {
	Kind string `json:"kind"` // store or support
	Slug string `json:"slug,omitempty"`
	// New: the card's store, which the customer has not talked to yet
	New  bool   `json:"new,omitempty"`
	Name string `json:"name,omitempty"`
}

// PasteTargets says which of the customer's conversations a card can go to:
// the server checks again when it is sent (§11). A rider's never does (Q23).
func (a *App) PasteTargets(ctx context.Context, customerID int64, card CardRef) ([]PasteTarget, error) {
	refs, err := readCards([]CardRef{card})
	if err != nil {
		return nil, err
	}
	card = refs[0]
	out := []PasteTarget{}
	if !(card.K == "item" || card.K == "coupon" || card.K == "mycoupon" || card.K == "order" || card.K == "store" || card.K == "listing" || card.K == "news" || card.K == "house") {
		return out, nil
	}
	// the platform takes every card a customer may send it
	if ok, err := a.cardSendable(ctx, a.DB, cardScope{Sender: "customer", CustomerID: customerID, AnyStore: true}, card); err != nil {
		return nil, err
	} else if ok && card.K != "store" {
		out = append(out, PasteTarget{Kind: "support"})
	}
	// a store that closed its chat since is no place to paste to, as a new
	// one is not (review 5b80f72 B20-17)
	rows, err := a.DB.Query(ctx, `SELECT t.branch_id, b.slug, b.name FROM chat_threads t JOIN branches b ON b.id=t.branch_id
		WHERE t.customer_id=$1 AND b.deleted_at IS NULL AND b.chat_enabled ORDER BY t.last_at DESC LIMIT 50`, customerID)
	if err != nil {
		return nil, err
	}
	type thread struct {
		id         int64
		slug, name string
	}
	ts := []thread{}
	for rows.Next() {
		var t thread
		if err := rows.Scan(&t.id, &t.slug, &t.name); err != nil {
			rows.Close()
			return nil, err
		}
		ts = append(ts, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	talked := map[int64]bool{}
	for _, t := range ts {
		talked[t.id] = true
		ok, err := a.cardSendable(ctx, a.DB, cardScope{Sender: "customer", BranchID: t.id, CustomerID: customerID}, card)
		if err != nil {
			return nil, err
		}
		if ok && card.K != "store" {
			out = append(out, PasteTarget{Kind: "store", Slug: t.slug, Name: t.name})
		}
	}
	// the card's own store, when the customer has not talked to it yet
	var bid int64
	switch card.K {
	case "item":
		err = a.DB.QueryRow(ctx, `SELECT branch_id FROM menu_items WHERE id=$1`, card.ID).Scan(&bid)
	case "coupon":
		err = a.DB.QueryRow(ctx, `SELECT branch_id FROM coupon_batches WHERE id=$1 AND issuer='store'`, card.ID).Scan(&bid)
	case "mycoupon":
		err = a.DB.QueryRow(ctx, `SELECT COALESCE(branch_id, 0) FROM customer_coupons WHERE id=$1 AND customer_id=$2 AND issuer IN ('store', 'hq')`, card.ID, customerID).Scan(&bid)
	case "order":
		err = a.DB.QueryRow(ctx, `SELECT branch_id FROM orders WHERE order_no=$1 AND customer_id=$2`, card.N, customerID).Scan(&bid)
	}
	if isNoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if bid != 0 && !talked[bid] {
		ok, err := a.cardSendable(ctx, a.DB, cardScope{Sender: "customer", BranchID: bid, CustomerID: customerID}, card)
		if err != nil {
			return nil, err
		}
		var slug, name string
		var chatOn bool
		if err := a.DB.QueryRow(ctx, `SELECT b.slug, b.name, b.chat_enabled FROM branches b WHERE b.id=$1 AND b.deleted_at IS NULL`, bid).
			Scan(&slug, &name, &chatOn); err != nil && !isNoRows(err) {
			return nil, err
		}
		if ok && chatOn && slug != "" {
			out = append(out, PasteTarget{Kind: "store", Slug: slug, New: true, Name: name})
		}
	}
	return out, nil
}

// ---- the store's card drawer (§6.1) ----

// CardPick is one row of the store's card drawer: what it is, as the
// customer would see it, and why it cannot be sent when it cannot.
type CardPick struct {
	Card CardRef  `json:"card"`
	View CardView `json:"view"`
	// Group: mentioned (the customer just named it), recent (sent lately), all
	Group    string `json:"group,omitempty"`
	Category string `json:"category,omitempty"`
	Code     string `json:"code,omitempty"`
	// Why it cannot be sent: dine_in (dine-in only), early, gone, off, sold_out
	Why string `json:"why,omitempty"`
	// Staff: who does a service (the booking tab), to name one on the card
	Staff []CardPickStaff `json:"staff,omitempty"`
}

// cardPickMentioned is how many of the customer's latest messages the
// drawer reads for the products they named.
const (
	cardPickMentioned = 3
	cardPickRecent    = 6
	cardPickRecentFor = 7 * 24 * time.Hour
)

// StoreCardPicks fills the store's drawer: products (those the customer just
// named, those sent most lately, then all), offers (running, claimable
// coupons, top-up tiers, with why one cannot go), and the store's brands.
func (a *App) StoreCardPicks(ctx context.Context, branchID, brandID, customerID int64, tab, lang string) ([]CardPick, error) {
	out := []CardPick{}
	switch tab {
	case "item":
		br, err := loadBrand(ctx, a.DB, branchID, brandID)
		if err != nil {
			return nil, err
		}
		cats, err := brandMenuCategories(ctx, a.DB, branchID, br, false)
		if err != nil {
			return nil, err
		}
		bref := br.ID
		if br.IsMain {
			bref = 0
		}
		refs := []CardRef{}
		byID := map[int64]*Item{}
		catName := map[int64]string{}
		for ci := range cats {
			for ii := range cats[ci].Items {
				it := &cats[ci].Items[ii]
				if byID[it.ID] == nil {
					byID[it.ID], catName[it.ID] = it, cats[ci].Name
					refs = append(refs, CardRef{K: "item", ID: it.ID, B: bref})
				}
			}
		}
		if len(refs) > cardViewMax*4 {
			refs = refs[:cardViewMax*4]
		}
		views, err := a.cardViewsAll(ctx, CardViewer{Kind: "store", BranchID: branchID}, refs, lang)
		if err != nil {
			return nil, err
		}
		// what the customer named in their latest messages, matched by name in code
		var said []string
		if customerID != 0 {
			rows, err := a.DB.Query(ctx, `SELECT m.id, m.body, m.sealed FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
				WHERE t.branch_id=$1 AND t.customer_id=$2 AND m.sender='customer' AND m.kind='text' ORDER BY m.id DESC LIMIT $3`,
				branchID, customerID, cardPickMentioned)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var id int64
				var s string
				var sealed []byte
				if err := rows.Scan(&id, &s, &sealed); err != nil {
					rows.Close()
					return nil, err
				}
				said = append(said, strings.ToLower(a.words(ctx, "chat_messages", id, s, sealed)))
			}
			rows.Close()
		}
		// sent most in the last seven days
		recent := map[int64]int{}
		rows, err := a.DB.Query(ctx, `SELECT m.body FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
			WHERE t.branch_id=$1 AND m.sender='store' AND m.kind='cards' AND m.sent_at > $2 ORDER BY m.id DESC LIMIT 300`,
			branchID, time.Now().Add(-cardPickRecentFor))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return nil, err
			}
			for _, r := range cardsOfBody(s) {
				if r.K == "item" {
					recent[r.ID]++
				}
			}
		}
		rows.Close()
		top := topCounts(recent, cardPickRecent)
		for i, v := range views {
			it := byID[v.ID]
			if it == nil {
				continue
			}
			p := CardPick{Card: refs[i], View: v, Group: "all", Code: it.Code, Category: catName[it.ID]}
			names := []string{strings.ToLower(it.Name), strings.ToLower(it.NameEn), strings.ToLower(v.Name)}
			for _, s := range said {
				for _, n := range names {
					if len([]rune(n)) >= 2 && strings.Contains(s, n) {
						p.Group = "mentioned"
					}
				}
			}
			if p.Group == "all" && top[v.ID] {
				p.Group = "recent"
			}
			switch v.State {
			case "off", "sold_out":
				p.Why = v.State
			}
			if !it.DeliveryAvailable && !it.PickupAvailable {
				p.Why = "dine_in"
			}
			out = append(out, p)
		}
	case "offer":
		refs := []CardRef{}
		rows, err := a.DB.Query(ctx, `SELECT 'promo', id FROM promotions WHERE branch_id=$1 AND status='active' AND scope='delivery'
				AND (ends_at IS NULL OR ends_at > now()) AND ($2::bigint = 0 OR cardinality(brand_ids) = 0 OR $2 = ANY(brand_ids))
			UNION ALL SELECT 'coupon', id FROM coupon_batches WHERE branch_id=$1 AND source='claim' AND status='active' AND ($2::bigint = 0 OR brand_id = $2)
			UNION ALL SELECT 'tier', t.id FROM stored_tiers t JOIN stored_campaigns c ON c.id=t.campaign_id
				WHERE c.branch_id=$1 AND c.status='active' AND NOT t.removed AND (c.ends_at IS NULL OR c.ends_at > now())
				AND ($2::bigint = 0 OR cardinality(c.brand_ids) = 0 OR $2 = ANY(c.brand_ids))`, branchID, brandID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var r CardRef
			if err := rows.Scan(&r.K, &r.ID); err != nil {
				rows.Close()
				return nil, err
			}
			refs = append(refs, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		views, err := a.CardViews(ctx, CardViewer{Kind: "store", BranchID: branchID}, refs, lang)
		if err != nil {
			return nil, err
		}
		for i, v := range views {
			p := CardPick{Card: refs[i], View: v}
			if v.State != "ok" {
				p.Why = v.State
			}
			out = append(out, p)
		}
	case "job": // cards_market.go
		return a.storeJobPicks(ctx, branchID, lang)
	case "svc": // cards_service.go
		return a.storeServicePicks(ctx, branchID, lang)
	case "store":
		rows, err := a.DB.Query(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND status='active' ORDER BY is_main DESC, sort, id`, branchID)
		if err != nil {
			return nil, err
		}
		refs := []CardRef{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			refs = append(refs, CardRef{K: "store", ID: id})
		}
		rows.Close()
		views, err := a.CardViews(ctx, CardViewer{Kind: "store", BranchID: branchID}, refs, lang)
		if err != nil {
			return nil, err
		}
		for i, v := range views {
			out = append(out, CardPick{Card: refs[i], View: v})
		}
	case "group":
		// a meetup's group takes in those going only (HZ89): no card of it
		rows, err := a.DB.Query(ctx, `SELECT id FROM chat_groups WHERE branch_id=$1 AND status='active' AND ($2::bigint = 0 OR brand_id = $2)
			AND meetup_id IS NULL ORDER BY brand_id, is_default DESC, id`, branchID, brandID)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, err
		}
		refs := make([]CardRef, len(ids))
		for i, id := range ids {
			refs[i] = CardRef{K: "group", ID: id}
		}
		views, err := a.CardViews(ctx, CardViewer{Kind: "store", BranchID: branchID}, refs, lang)
		if err != nil {
			return nil, err
		}
		for i, v := range views {
			p := CardPick{Card: refs[i], View: v}
			if v.State != "ok" {
				p.Why = v.State
			}
			out = append(out, p)
		}
	default:
		return nil, ErrValidation("unknown tab")
	}
	return out, nil
}

// topCounts is the n keys counted most, ties by the smaller key.
func topCounts(m map[int64]int, n int) map[int64]bool {
	type kv struct {
		k int64
		v int
	}
	l := make([]kv, 0, len(m))
	for k, v := range m {
		l = append(l, kv{k, v})
	}
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && (l[j].v > l[j-1].v || l[j].v == l[j-1].v && l[j].k < l[j-1].k); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
	out := map[int64]bool{}
	for i := 0; i < len(l) && i < n; i++ {
		out[l[i].k] = true
	}
	return out
}
