package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Sending cards to customers (docs/CARD_MESSAGE_DESIGN.md §7, §8): a member
// of staff ticks up to 20 customers ("pick"), or the owner or a manager
// sends to customers found by conditions ("target"). Each customer gets a
// message of their own in their conversation with the store, sent by this
// system as the store and signed, so that a browser cannot pass for it.
//
// Outside the window — the customer has not written for 48 hours — a
// product, an offer, a coupon or a top-up is one of the store's offers, and
// the limits of §8.2 hold: no more than one a week from a store, three a day
// from all stores, never to a customer who said no. Sending to conditions
// always counts as offers. Nothing here works out an amount: the results
// page adds up the totals orders already have (§10).

// ---- the platform's limits (§8.2, §8.4, §8.5) ----

type CardSendSettings struct {
	WindowHours int        `json:"window_hours"`
	StoreWeek   int        `json:"store_week"`
	PlatformDay int        `json:"platform_day"`
	StoreDay    int        `json:"store_day"`
	NewDay      int        `json:"new_day"`
	ReachDays   int        `json:"reach_days"`
	QuietFrom   int        `json:"quiet_from"`
	QuietTo     int        `json:"quiet_to"`
	BrakePct    int        `json:"brake_pct"`
	BrakeMin    int        `json:"brake_min"`
	BrakeDays   int        `json:"brake_days"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	UpdatedBy   string     `json:"updated_by,omitempty"`
}

func defaultCardSendSettings() *CardSendSettings {
	return &CardSendSettings{WindowHours: 48, StoreWeek: 1, PlatformDay: 3, StoreDay: 200, NewDay: 50, ReachDays: 90,
		QuietFrom: 21, QuietTo: 9, BrakePct: 5, BrakeMin: 5, BrakeDays: 7}
}

func readCardSendSettings(ctx context.Context, q Querier) (*CardSendSettings, error) {
	s := &CardSendSettings{}
	var at time.Time
	var by string
	err := q.QueryRow(ctx, `SELECT s.window_hours, s.store_week, s.platform_day, s.store_day, s.new_day, s.reach_days,
			s.quiet_from, s.quiet_to, s.brake_pct, s.brake_min, s.brake_days, s.updated_at, coalesce(nullif(u.display_name, ''), u.username, '')
		FROM card_send_settings s LEFT JOIN users u ON u.id = s.updated_by`).
		Scan(&s.WindowHours, &s.StoreWeek, &s.PlatformDay, &s.StoreDay, &s.NewDay, &s.ReachDays, &s.QuietFrom, &s.QuietTo,
			&s.BrakePct, &s.BrakeMin, &s.BrakeDays, &at, &by)
	if isNoRows(err) {
		return defaultCardSendSettings(), nil
	}
	if err != nil {
		return nil, err
	}
	s.UpdatedAt, s.UpdatedBy = &at, by
	return s, nil
}

func (s *CardSendSettings) clean() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	if !in(s.WindowHours, 1, 168) || !in(s.StoreWeek, 0, 20) || !in(s.PlatformDay, 0, 50) || !in(s.StoreDay, 0, 100000) ||
		!in(s.NewDay, 0, 100000) || !in(s.ReachDays, 7, 365) || !in(s.QuietFrom, 0, 23) || !in(s.QuietTo, 0, 23) ||
		!in(s.BrakePct, 1, 100) || !in(s.BrakeMin, 1, 10000) || !in(s.BrakeDays, 1, 90) {
		return ErrValidation("a number is out of range")
	}
	return nil
}

func (a *App) AdminCardSendSettings(ctx context.Context) (*CardSendSettings, error) {
	return readCardSendSettings(ctx, a.DB)
}

func (a *App) AdminSaveCardSendSettings(ctx context.Context, actor AdminActor, in CardSendSettings) (*CardSendSettings, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO card_send_settings (id) VALUES (true) ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE card_send_settings SET window_hours=$1, store_week=$2, platform_day=$3, store_day=$4,
			new_day=$5, reach_days=$6, quiet_from=$7, quiet_to=$8, brake_pct=$9, brake_min=$10, brake_days=$11, updated_by=$12, updated_at=now()`,
			in.WindowHours, in.StoreWeek, in.PlatformDay, in.StoreDay, in.NewDay, in.ReachDays, in.QuietFrom, in.QuietTo,
			in.BrakePct, in.BrakeMin, in.BrakeDays, actor.ID); err != nil {
			return err
		}
		in.UpdatedAt, in.UpdatedBy = nil, ""
		return adminAudit(ctx, tx, actor, "card_send.settings", "settings", 0, in)
	})
	if err != nil {
		return nil, err
	}
	return readCardSendSettings(ctx, a.DB)
}

// ---- who may get what (§8.1, §8.2) ----

// promoKinds are the cards that, outside the window, are one of the
// store's offers (§8.1). An order, the store's own card: never.
var promoKinds = map[string]bool{"item": true, "promo": true, "coupon": true, "tier": true}

func promoCards(refs []CardRef) bool { return len(refs) > 0 && promoKinds[refs[0].K] }

// The reasons a customer is left out, in the order the pages list them.
const (
	skipNoAccount = "no_account" // a phone number on an order, nobody signed in with it
	skipNoChat    = "no_chat"    // never talked, and no order in the last 7 days (picks)
	skipBlocked   = "blocked"    // the store blocked them
	skipMuted     = "muted"      // the platform took their messages away
	skipPromoOff  = "promo_off"  // they switched all stores' offers off
	skipOptedOut  = "opted_out"  // they said no more of this store's offers
	skipWeek      = "week"       // they had this store's offer within 7 days
	skipDay       = "day"        // they had the day's offers from all stores
	skipQuota     = "quota"      // the store's number for today is used up
	skipClosed    = "closed"     // the store's chat was closed meanwhile
	skipSend      = "send"       // it did not go out
	skipCard      = "card"       // the card cannot be sent any more
)

// cardReach is what decides whether a customer gets a store's cards.
type cardReach struct {
	ID          int64
	Name        string
	PhoneTail   string
	SaidAt      *time.Time
	InWindow    bool
	Thread      bool
	RecentOrder bool
	Blocked     bool
	Muted       bool
	PromoOff    bool
	OptedOut    bool
	Week, Day   int
}

// cardCustomerName is how the store calls a customer it may not have talked with yet.
const cardCustomerName = `COALESCE(NULLIF(c.nickname,''), (SELECT o.customer_name FROM orders o
	WHERE o.branch_id=$1 AND o.customer_id=c.id ORDER BY o.id DESC LIMIT 1), '')`

// reachOf reads these customers as seen from a store's brand; brand 0 is
// the brand each conversation is with (the main one when there is none).
func reachOf(ctx context.Context, q Querier, set *CardSendSettings, branchID, brandID int64, ids []int64) (map[int64]*cardReach, error) {
	out := map[int64]*cardReach{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT c.id, `+cardCustomerName+`, right(c.phone, 4), t.customer_said_at,
			COALESCE(t.customer_said_at > now() - make_interval(hours => $3), false), t.id IS NOT NULL,
			EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND o.created_at > now() - make_interval(days => $4)),
			EXISTS (SELECT 1 FROM chat_blocks k WHERE k.branch_id=$1 AND k.customer_id=c.id),
			c.chat_muted_at IS NOT NULL, c.promo_off_at IS NOT NULL,
			EXISTS (SELECT 1 FROM card_optouts x WHERE x.customer_id=c.id AND x.brand_id = COALESCE(NULLIF($2::bigint, 0), t.brand_id,
				(SELECT id FROM brands WHERE branch_id=$1 AND is_main))),
			(SELECT count(*) FROM card_promos p WHERE p.customer_id=c.id AND p.branch_id=$1 AND p.at > now() - interval '7 days'),
			(SELECT count(*) FROM card_promos p WHERE p.customer_id=c.id AND p.at > now() - interval '1 day')
		FROM customers c LEFT JOIN chat_threads t ON t.customer_id=c.id AND t.branch_id=$1
		WHERE c.id = ANY($5)`, branchID, brandID, set.WindowHours, chatReachDays, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r := &cardReach{}
		if err := rows.Scan(&r.ID, &r.Name, &r.PhoneTail, &r.SaidAt, &r.InWindow, &r.Thread, &r.RecentOrder, &r.Blocked,
			&r.Muted, &r.PromoOff, &r.OptedOut, &r.Week, &r.Day); err != nil {
			return nil, err
		}
		out[r.ID] = r
	}
	return out, rows.Err()
}

// promoSkip is why the customer may not get one more of the store's offers
// now; "" when they may.
func (r *cardReach) promoSkip(set *CardSendSettings) string {
	switch {
	case r.Blocked:
		return skipBlocked
	case r.Muted:
		return skipMuted
	case r.PromoOff:
		return skipPromoOff
	case r.OptedOut:
		return skipOptedOut
	case r.Week >= set.StoreWeek:
		return skipWeek
	case r.Day >= set.PlatformDay:
		return skipDay
	}
	return ""
}

// decide says whether a sending of this mode reaches the customer, and
// whether it counts as one of the store's offers.
func (r *cardReach) decide(set *CardSendSettings, mode string, promoKind bool) (promo bool, skip string) {
	if mode == "target" {
		return true, r.promoSkip(set)
	}
	// a pick: what a member of staff could send in the conversation by hand
	if !r.Thread && !r.RecentOrder {
		return false, skipNoChat
	}
	if r.InWindow || !promoKind {
		return false, ""
	}
	return true, r.promoSkip(set)
}

var (
	errPromoOptOut = Err(http.StatusForbidden, "CARD_PROMO_OPTOUT", "this customer takes no offers from this store")
	errPromoWeek   = Err(http.StatusTooManyRequests, "CARD_PROMO_WEEK", "this customer had this store's offer within 7 days")
	errPromoDay    = Err(http.StatusTooManyRequests, "CARD_PROMO_DAY", "this customer had enough offers today")
)

// promoAllowed is the check of a card message a member of staff sends in a
// conversation (chatCheck): outside the window an offer must keep to
// the limits. It reports whether the message is one of the store's offers.
func (a *App) promoAllowed(ctx context.Context, branchID, customerID int64, refs []CardRef) (bool, error) {
	if !promoCards(refs) {
		return false, nil
	}
	set, err := readCardSendSettings(ctx, a.DB)
	if err != nil {
		return false, err
	}
	rs, err := reachOf(ctx, a.DB, set, branchID, 0, []int64{customerID})
	if err != nil {
		return false, err
	}
	r := rs[customerID]
	if r == nil || r.InWindow {
		return false, nil
	}
	switch r.promoSkip(set) {
	case "":
		return true, nil
	case skipPromoOff, skipOptedOut:
		return true, errPromoOptOut
	case skipWeek:
		return true, errPromoWeek
	case skipDay:
		return true, errPromoDay
	}
	return true, nil // blocked and muted customers are the store's own business in a conversation
}

// ---- the server's own messages (§11.3) ----

// cardSendEx travels with a message this system sends for a sending: the
// checks know it by the signature, which covers what the message says.
type cardSendEx struct {
	Send  int64  `json:"send"`
	UID   int64  `json:"uid,omitempty"` // the member of staff who sent it
	Promo bool   `json:"promo,omitempty"`
	Nonce string `json:"n"`
	At    int64  `json:"at"`
	Sig   string `json:"sig"`
}

func (a *App) cardSendSig(e cardSendEx, from, to, kind, body string) string {
	m := hmac.New(sha256.New, a.Secret)
	fmt.Fprintf(m, "cardsend:%d:%d:%t:%s:%d:%s:%s:%s:", e.Send, e.UID, e.Promo, e.Nonce, e.At, from, to, kind)
	m.Write([]byte(body))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (a *App) signCardSend(send, uid int64, promo bool, from, to, kind, body string) string {
	nb := make([]byte, 8)
	_, _ = rand.Read(nb)
	e := cardSendEx{Send: send, UID: uid, Promo: promo, Nonce: hex.EncodeToString(nb), At: time.Now().Unix()}
	e.Sig = a.cardSendSig(e, from, to, kind, body)
	return string(jsonOf(e))
}

// cardSendOfEx reads a message's ex: the sending this system sent it for, a
// moment ago, from this account to that one, saying this.
func (a *App) cardSendOfEx(ex, from, to, kind, body string) (*cardSendEx, bool) {
	if !strings.Contains(ex, `"send"`) {
		return nil, false
	}
	var e cardSendEx
	if json.Unmarshal([]byte(ex), &e) != nil || e.Send <= 0 {
		return nil, true
	}
	if age := time.Since(time.Unix(e.At, 0)); age > assistSigFor || age < -time.Minute {
		return nil, true
	}
	if !hmac.Equal([]byte(e.Sig), []byte(a.cardSendSig(e, from, to, kind, body))) {
		return nil, true
	}
	return &e, true
}

// ---- a sending ----

// CardFilters are the conditions of a sending to conditions (§7.2); those
// not set do not narrow. Everyone is within reach_days of an order or a
// message to the store anyway (Q3).
type CardFilters struct {
	OrderDays int  `json:"order_days,omitempty"`
	ChatDays  int  `json:"chat_days,omitempty"`
	MinOrders int  `json:"min_orders,omitempty"`
	Stored    bool `json:"stored,omitempty"`
	Expiring  bool `json:"expiring,omitempty"`
}

func (f *CardFilters) clean(set *CardSendSettings) error {
	for _, d := range []int{f.OrderDays, f.ChatDays} {
		if d < 0 || d > set.ReachDays {
			return ErrValidation(fmt.Sprintf("within %d days at most", set.ReachDays))
		}
	}
	if f.MinOrders < 0 || f.MinOrders > 1000 {
		return ErrValidation("orders out of range")
	}
	return nil
}

type CardSendIn struct {
	Mode      string      `json:"mode"` // pick or target
	Cards     []CardRef   `json:"cards"`
	Note      string      `json:"note"`
	Customers []int64     `json:"customers"` // pick
	Filters   CardFilters `json:"filters"`   // target
	Brand     int64       `json:"brand"`     // target: this brand's customers; 0: the whole store's
	DryRun    bool        `json:"dry_run"`
}

// cardPickMax is how many customers one pick reaches (§7.1).
const cardPickMax = 20

type CardWho struct {
	CustomerID int64  `json:"customer_id,omitempty"`
	Name       string `json:"name"`
	PhoneTail  string `json:"phone_tail"`
}

type CardQuota struct {
	Limit int `json:"limit"`
	Used  int `json:"used"`
	Left  int `json:"left"`
}

type CardPause struct {
	Until time.Time `json:"until"`
	By    string    `json:"by"` // brake or platform
	Note  string    `json:"note,omitempty"`
}

type CardSendResult struct {
	CustomerID int64  `json:"customer_id"`
	Name       string `json:"name"`
	Status     string `json:"status"` // sent, skipped, failed
	Reason     string `json:"reason,omitempty"`
	Promo      bool   `json:"promo,omitempty"`
}

type CardSendOut struct {
	ID      int64                `json:"id,omitempty"`
	Matched int                  `json:"matched"`
	Send    int                  `json:"send"`
	Skipped map[string]int       `json:"skipped"`
	Who     map[string][]CardWho `json:"who,omitempty"` // a dry run: who each reason leaves out
	Quota   *CardQuota           `json:"quota,omitempty"`
	Pause   *CardPause           `json:"pause,omitempty"`
	Status  string               `json:"status,omitempty"`
	Results []CardSendResult     `json:"results,omitempty"` // a pick: each customer
	Rules   *CardRules           `json:"rules,omitempty"`
}

// CardRules are the platform's settings the store's pages put in words.
type CardRules struct {
	ReachDays int `json:"reach_days"`
	QuietFrom int `json:"quiet_from"`
	QuietTo   int `json:"quiet_to"`
}

func (s *CardSendSettings) rules() *CardRules {
	return &CardRules{ReachDays: s.ReachDays, QuietFrom: s.QuietFrom, QuietTo: s.QuietTo}
}

var errCardPaused = Err(http.StatusConflict, "CARD_SEND_PAUSED", "this store's sending to customers is paused")

// cardWhoMax is how many names a dry run gives for each reason.
const cardWhoMax = 50

func cardPauseOf(ctx context.Context, q Querier, branchID int64) (*CardPause, error) {
	var until *time.Time
	var by, note string
	if err := q.QueryRow(ctx, `SELECT card_send_paused_until, card_send_pause_by, card_send_pause_note FROM branches WHERE id=$1`,
		branchID).Scan(&until, &by, &note); err != nil {
		return nil, err
	}
	if until == nil || !until.After(time.Now()) {
		return nil, nil
	}
	return &CardPause{Until: *until, By: by, Note: note}, nil
}

// cardQuota is how many customers the store may still reach by conditions
// today, in its own time zone (§8.2).
func cardQuota(ctx context.Context, q Querier, set *CardSendSettings, branchID int64) (*CardQuota, error) {
	var day *int
	var tz string
	if err := q.QueryRow(ctx, `SELECT card_send_day, timezone FROM branches WHERE id=$1`, branchID).Scan(&day, &tz); err != nil {
		return nil, err
	}
	limit := set.StoreDay
	if day != nil {
		limit = *day
	} else if ns, err := newStoreOf(ctx, q, branchID); err != nil {
		return nil, err
	} else if ns != nil {
		limit = set.NewDay
	}
	qt := &CardQuota{Limit: limit}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM card_send_targets t JOIN card_sends s ON s.id = t.send_id
		WHERE s.branch_id=$1 AND s.mode='target' AND t.status IN ('pending','sent')
		  AND s.created_at >= (date_trunc('day', now() AT TIME ZONE $2) AT TIME ZONE $2)`, branchID, tz).Scan(&qt.Used); err != nil {
		return nil, err
	}
	qt.Left = max(0, qt.Limit-qt.Used)
	return qt, nil
}

// sendBrand is the brand a sending is from: the one asked for, of this store, or its main one.
func sendBrand(ctx context.Context, q Querier, branchID, brand int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND (id=$2 OR ($2 = 0 AND is_main)) AND status='active'`,
		branchID, brand).Scan(&id)
	if isNoRows(err) {
		return 0, ErrValidation("no such brand in this store")
	}
	return id, err
}

// cardCandidates finds the customers of a sending to conditions, and the
// phone numbers on orders nobody signed in with (who cannot get messages).
func cardCandidates(ctx context.Context, q Querier, set *CardSendSettings, branchID, brand int64, f CardFilters) ([]int64, []CardWho, error) {
	args := []any{branchID, brand, set.ReachDays}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	conds := ""
	if f.OrderDays > 0 {
		conds += ` AND EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND ($2 = 0 OR o.brand_id = $2)
			AND o.created_at > now() - make_interval(days => ` + arg(f.OrderDays) + `))`
	}
	if f.ChatDays > 0 {
		conds += ` AND EXISTS (SELECT 1 FROM chat_threads t WHERE t.branch_id=$1 AND t.customer_id=c.id
			AND t.customer_said_at > now() - make_interval(days => ` + arg(f.ChatDays) + `))`
	}
	if f.MinOrders > 0 {
		conds += ` AND (SELECT count(*) FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND ($2 = 0 OR o.brand_id = $2)
			AND o.acceptance_status NOT IN ('rejected','cancelled') AND o.created_at > now() - make_interval(days => $3)) >= ` + arg(f.MinOrders)
	}
	if f.Stored {
		conds += ` AND EXISTS (SELECT 1 FROM wallet_accounts w WHERE ` + inBook("w", "$1") + ` AND w.customer_id=c.id
			AND w.kind IN ('stored_principal','stored_bonus') AND w.balance > 0)`
	}
	if f.Expiring {
		conds += ` AND EXISTS (SELECT 1 FROM customer_coupons cc WHERE cc.customer_id=c.id AND cc.issuer='store' AND cc.branch_id=$1
			AND cc.status='unused' AND cc.expires_at > now() AND cc.expires_at < now() + interval '3 days')`
	}
	rows, err := q.Query(ctx, `SELECT c.id FROM customers c WHERE c.id IN (
			SELECT o.customer_id FROM orders o WHERE o.branch_id=$1 AND o.customer_id IS NOT NULL AND ($2 = 0 OR o.brand_id = $2)
			  AND o.created_at > now() - make_interval(days => $3)
			UNION SELECT t.customer_id FROM chat_threads t WHERE t.branch_id=$1 AND ($2 = 0 OR t.brand_id = $2)
			  AND t.customer_said_at > now() - make_interval(days => $3))`+conds+` ORDER BY c.id LIMIT 100000`, args...)
	if err != nil {
		return nil, nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// numbers on orders the store took for people without an account: only
	// the conditions an order can meet find them
	none := []CardWho{}
	if f.ChatDays > 0 || f.Stored || f.Expiring {
		return ids, none, nil
	}
	// as the customers': the orders counted over the reach, an order in the
	// last days asked a condition of its own (review 5b80f72 B20-13)
	rows, err = q.Query(ctx, `SELECT max(o.customer_name), right(o.customer_phone, 4) FROM orders o
		WHERE o.branch_id=$1 AND o.customer_id IS NULL AND o.customer_phone <> '' AND ($2 = 0 OR o.brand_id = $2)
		  AND o.created_at > now() - make_interval(days => $3)
		  AND NOT EXISTS (SELECT 1 FROM customers c WHERE c.phone = o.customer_phone)
		GROUP BY o.customer_phone
		HAVING count(*) FILTER (WHERE o.acceptance_status NOT IN ('rejected','cancelled')) >= $4
		  AND ($5 = 0 OR max(o.created_at) > now() - make_interval(days => $5))
		ORDER BY max(o.created_at) DESC LIMIT 100000`, branchID, brand, set.ReachDays, max(f.MinOrders, 0), f.OrderDays)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var w CardWho
		if err := rows.Scan(&w.Name, &w.PhoneTail); err != nil {
			return nil, nil, err
		}
		none = append(none, w)
	}
	return ids, none, rows.Err()
}

// cardPlan is who a sending reaches and who it leaves out.
type cardPlan struct {
	send    []int64
	promo   map[int64]bool
	skip    map[int64]string
	reach   map[int64]*cardReach
	none    []CardWho
	matched int
}

func (p *cardPlan) out() *CardSendOut {
	o := &CardSendOut{Matched: p.matched, Send: len(p.send), Skipped: map[string]int{}, Who: map[string][]CardWho{}}
	for id, why := range p.skip {
		o.Skipped[why]++
		if r := p.reach[id]; r != nil && len(o.Who[why]) < cardWhoMax {
			o.Who[why] = append(o.Who[why], CardWho{CustomerID: id, Name: r.Name, PhoneTail: r.PhoneTail})
		}
	}
	if len(p.none) > 0 {
		o.Skipped[skipNoAccount] = len(p.none)
		o.Who[skipNoAccount] = p.none[:min(len(p.none), cardWhoMax)]
	}
	for _, ws := range o.Who {
		slices.SortFunc(ws, func(a, b CardWho) int { return int(a.CustomerID - b.CustomerID) })
	}
	return o
}

// SendCards is "send to…": a dry run says what it would do; else the
// sending is made, a pick sent there and then, a sending to conditions left
// to the worker (§13.4). idem makes a repeated tap make one sending.
func (a *App) SendCards(ctx context.Context, branchID, userID int64, canTarget bool, in CardSendIn, idem string) (*CardSendOut, error) {
	refs, err := readCards(in.Cards)
	if err != nil {
		return nil, err
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > cardNoteMax {
		return nil, ErrValidation(fmt.Sprintf("the sentence has %d characters at most", cardNoteMax))
	}
	if in.Mode != "pick" && in.Mode != "target" {
		return nil, ErrValidation("pick or target")
	}
	if in.Mode == "target" && !canTarget {
		return nil, Err(http.StatusForbidden, "FORBIDDEN", "sending to conditions needs its permission")
	}
	// sent already with this key: that sending, though its cards or the
	// chat changed since (review 5b80f72 B20-14)
	if idem = strings.TrimSpace(idem); idem != "" && !in.DryRun {
		var id int64
		err := a.DB.QueryRow(ctx, `SELECT id FROM card_sends WHERE branch_id=$1 AND idem_key=$2`, branchID, idem).Scan(&id)
		if err == nil {
			return a.cardSendSummary(ctx, branchID, id)
		}
		if !isNoRows(err) {
			return nil, err
		}
	}
	if err := a.checkCards(ctx, a.DB, cardScope{Sender: "store", BranchID: branchID}, refs); err != nil {
		return nil, err
	}
	var enabled bool
	if err := a.DB.QueryRow(ctx, `SELECT chat_enabled AND deleted_at IS NULL FROM branches WHERE id=$1`, branchID).Scan(&enabled); err != nil {
		return nil, err
	}
	if !enabled {
		return nil, errChatClosed
	}
	set, err := readCardSendSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	// a pick is from the brand each conversation is with; to conditions,
	// from the brand chosen or the main one
	var brand int64
	if in.Mode == "target" {
		if brand, err = sendBrand(ctx, a.DB, branchID, in.Brand); err != nil {
			return nil, err
		}
	}
	plan := &cardPlan{promo: map[int64]bool{}, skip: map[int64]string{}}
	var ids []int64
	var quota *CardQuota
	var pause *CardPause
	switch in.Mode {
	case "pick":
		for _, id := range in.Customers {
			if id > 0 && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 || len(ids) > cardPickMax {
			return nil, ErrValidation(fmt.Sprintf("tick 1 to %d customers", cardPickMax))
		}
		// an order's card goes to the customer whose order it is (review
		// 5b80f72 B20-6)
		if refs[0].K == "order" {
			for _, id := range ids {
				if err := a.checkCards(ctx, a.DB, cardScope{Sender: "store", BranchID: branchID, CustomerID: id}, refs); err != nil {
					return nil, err
				}
			}
		}
	case "target":
		if refs[0].K == "order" {
			return nil, errCardNotHere
		}
		if err := in.Filters.clean(set); err != nil {
			return nil, err
		}
		if pause, err = cardPauseOf(ctx, a.DB, branchID); err != nil {
			return nil, err
		}
		if pause != nil && !in.DryRun {
			return nil, errCardPaused
		}
		if quota, err = cardQuota(ctx, a.DB, set, branchID); err != nil {
			return nil, err
		}
		if ids, plan.none, err = cardCandidates(ctx, a.DB, set, branchID, in.Brand, in.Filters); err != nil {
			return nil, err
		}
	}
	if plan.reach, err = reachOf(ctx, a.DB, set, branchID, brand, ids); err != nil {
		return nil, err
	}
	pk := promoCards(refs)
	for _, id := range ids {
		r := plan.reach[id]
		if r == nil {
			continue // no such customer
		}
		plan.matched++
		promo, skip := r.decide(set, in.Mode, pk)
		switch {
		case skip != "":
			plan.skip[id] = skip
		case quota != nil && len(plan.send) >= quota.Left:
			plan.skip[id] = skipQuota
		default:
			plan.send = append(plan.send, id)
			plan.promo[id] = promo
		}
	}
	plan.matched += len(plan.none)
	if in.DryRun {
		o := plan.out()
		o.Quota, o.Pause, o.Rules = quota, pause, set.rules()
		return o, nil
	}
	if in.Mode == "pick" && len(plan.reach) != len(ids) {
		return nil, ErrNotFound
	}
	if in.Mode == "target" && len(plan.send) == 0 {
		return nil, ErrValidation("nobody to send to")
	}
	var sendID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Mode == "target" {
			// two people sending at once each counted "500 left" before
			// either was saved: the day's count is taken again here, one
			// sending at a time per store, and what is over waits for
			// tomorrow (review 58fcf7d M8)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('card_quota:' || $1::bigint::text, 0))`, branchID); err != nil {
				return err
			}
			q, err := cardQuota(ctx, tx, set, branchID)
			if err != nil {
				return err
			}
			if len(plan.send) > q.Left {
				for _, id := range plan.send[q.Left:] {
					plan.skip[id] = skipQuota
					delete(plan.promo, id)
				}
				plan.send = plan.send[:q.Left]
			}
			if len(plan.send) == 0 {
				return ErrValidation("nobody to send to")
			}
		}
		o := plan.out()
		var key *string
		if idem != "" {
			key = &idem
		}
		var brandCol *int64
		if in.Mode == "target" && in.Brand != 0 {
			brandCol = &brand
		}
		if err := tx.QueryRow(ctx, `INSERT INTO card_sends (branch_id, brand_id, by_user_id, mode, cards, note, filters, matched, skipped, idem_key)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, branchID, brandCol, userID, in.Mode, cardsBody(refs), in.Note,
			string(jsonOf(in.Filters)), plan.matched, string(jsonOf(o.Skipped)), key).Scan(&sendID); err != nil {
			return err
		}
		for _, id := range plan.send {
			if _, err := tx.Exec(ctx, `INSERT INTO card_send_targets (send_id, customer_id, promo) VALUES ($1,$2,$3)`,
				sendID, id, plan.promo[id]); err != nil {
				return err
			}
		}
		for id, why := range plan.skip {
			if _, err := tx.Exec(ctx, `INSERT INTO card_send_targets (send_id, customer_id, status, reason) VALUES ($1,$2,'skipped',$3)`,
				sendID, id, why); err != nil {
				return err
			}
		}
		if in.Mode == "target" {
			return enqueue(ctx, tx, "card_send", cardSendJob{Send: sendID})
		}
		return nil
	})
	if isUnique(err, "card_sends_branch_id_idem_key_key") && idem != "" {
		// the same tap twice at once: the other one made it (the key's own
		// constraint: another one is not this, review 5b80f72 B20-14)
		var id int64
		if err := a.DB.QueryRow(ctx, `SELECT id FROM card_sends WHERE branch_id=$1 AND idem_key=$2`, branchID, idem).Scan(&id); err != nil {
			return nil, err
		}
		return a.cardSendSummary(ctx, branchID, id)
	}
	if err != nil {
		return nil, err
	}
	if in.Mode == "pick" {
		// a pick goes out now, one customer after another (20 at most)
		s, err := loadCardSend(ctx, a.DB, sendID)
		if err != nil {
			return nil, err
		}
		if err := a.cardSendChunk(ctx, s, set, cardPickMax); err != nil {
			return nil, err
		}
	}
	return a.cardSendSummary(ctx, branchID, sendID)
}

// cardSendSummary is what "send to…" answers once the sending is made.
func (a *App) cardSendSummary(ctx context.Context, branchID, sendID int64) (*CardSendOut, error) {
	o := &CardSendOut{ID: sendID, Skipped: map[string]int{}}
	var skipped []byte
	var mode string
	if err := a.DB.QueryRow(ctx, `SELECT status, matched, skipped, mode FROM card_sends WHERE id=$1 AND branch_id=$2`, sendID, branchID).
		Scan(&o.Status, &o.Matched, &skipped, &mode); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var at map[string]int
	_ = json.Unmarshal(skipped, &at)
	o.Skipped[skipNoAccount] = at[skipNoAccount]
	rows, err := a.DB.Query(ctx, `SELECT t.customer_id, `+cardCustomerName+`, t.status, t.reason, t.promo
		FROM card_send_targets t JOIN customers c ON c.id = t.customer_id
		WHERE t.send_id=$2 ORDER BY t.status, t.customer_id`, branchID, sendID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r CardSendResult
		if err := rows.Scan(&r.CustomerID, &r.Name, &r.Status, &r.Reason, &r.Promo); err != nil {
			return nil, err
		}
		switch r.Status {
		case "sent", "pending":
			o.Send++
		case "skipped", "failed":
			o.Skipped[r.Reason]++
		}
		if mode == "pick" {
			o.Results = append(o.Results, r)
		}
	}
	if o.Skipped[skipNoAccount] == 0 {
		delete(o.Skipped, skipNoAccount)
	}
	return o, rows.Err()
}

// ---- sending, a few at a time (§13.4) ----

type cardSendJob struct {
	Send int64 `json:"send"`
}

// cardSendRate is how many customers the worker reaches a second.
const cardSendRate = 5

type cardSend struct {
	ID       int64
	BranchID int64
	BrandID  int64 // 0: the store's main brand
	UserID   int64
	Mode     string
	Refs     []CardRef
	Note     string
	Status   string
}

func loadCardSend(ctx context.Context, q Querier, id int64) (*cardSend, error) {
	s := &cardSend{ID: id}
	var cards string
	var by *int64
	var brand *int64
	if err := q.QueryRow(ctx, `SELECT branch_id, brand_id, by_user_id, mode, cards::text, note, status FROM card_sends WHERE id=$1`, id).
		Scan(&s.BranchID, &brand, &by, &s.Mode, &cards, &s.Note, &s.Status); err != nil {
		return nil, err
	}
	if by != nil {
		s.UserID = *by
	}
	if brand != nil {
		s.BrandID = *brand
	}
	s.Refs = cardsOfBody(cards)
	return s, nil
}

// quietLeft is how long until the quiet hours of the store's day end;
// 0 outside them (§8.4).
func quietLeft(now time.Time, loc *time.Location, from, to int) time.Duration {
	if from == to {
		return 0
	}
	local := now.In(loc)
	h := local.Hour()
	quiet := (from < to && h >= from && h < to) || (from > to && (h >= from || h < to))
	if !quiet {
		return 0
	}
	end := time.Date(local.Year(), local.Month(), local.Day(), to, 0, 0, 0, loc)
	if !end.After(local) {
		end = end.AddDate(0, 0, 1)
	}
	return end.Sub(now)
}

// runCardSend sends the next few of a sending to conditions, then leaves
// the rest to the next turn a second later.
func (a *App) runCardSend(ctx context.Context, j cardSendJob) error {
	s, err := loadCardSend(ctx, a.DB, j.Send)
	if isNoRows(err) {
		return nil
	}
	if err != nil || s.Status != "sending" {
		return err
	}
	set, err := readCardSendSettings(ctx, a.DB)
	if err != nil {
		return err
	}
	if p, err := cardPauseOf(ctx, a.DB, s.BranchID); err != nil {
		return err
	} else if p != nil {
		_, err := a.DB.Exec(ctx, `UPDATE card_sends SET status='paused', paused_by=$2 WHERE id=$1 AND status='sending'`, s.ID, p.By)
		return err
	}
	var tz string
	if err := a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.BranchID).Scan(&tz); err != nil {
		return err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	if wait := quietLeft(time.Now(), loc, set.QuietFrom, set.QuietTo); wait > 0 {
		return a.inTx(ctx, func(tx pgx.Tx) error { return nextCardSend(ctx, tx, j, wait) })
	}
	if err := a.cardSendChunk(ctx, s, set, cardSendRate); err != nil {
		return err
	}
	var left bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM card_send_targets WHERE send_id=$1 AND status='pending')`, s.ID).Scan(&left); err != nil {
		return err
	}
	if left {
		return a.inTx(ctx, func(tx pgx.Tx) error { return nextCardSend(ctx, tx, j, time.Second) })
	}
	return nil
}

// nextCardSend queues the sending's next step unless one is queued already:
// a sending paused and resumed has one chain of steps, not one more for each
// resume (review 5b80f72 B20-3).
func nextCardSend(ctx context.Context, tx pgx.Tx, j cardSendJob, after time.Duration) error {
	var queued bool
	// (not this run's own row, which is pending while it runs)
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE kind='card_send' AND status='pending'
		AND (payload->>'send')::bigint=$1 AND (locked_until IS NULL OR locked_until < now()))`, j.Send).Scan(&queued); err != nil || queued {
		return err
	}
	return enqueueAfter(ctx, tx, "card_send", j, after)
}

// cardSendChunk sends to up to n customers of a sending still waiting, and
// closes the sending when nobody is left.
func (a *App) cardSendChunk(ctx context.Context, s *cardSend, set *CardSendSettings, n int) error {
	rows, err := a.DB.Query(ctx, `SELECT customer_id FROM card_send_targets WHERE send_id=$1 AND status='pending' ORDER BY customer_id LIMIT $2`, s.ID, n)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(ids) > 0 {
		var enabled bool
		if err := a.DB.QueryRow(ctx, `SELECT chat_enabled AND deleted_at IS NULL FROM branches WHERE id=$1`, s.BranchID).Scan(&enabled); err != nil {
			return err
		}
		// the cards still sendable, and their names (the pages do not show them).
		// The database failing once is not a card gone: the job tries again
		// (review 5b80f72 B20-2)
		cardOK := true
		if err := a.checkCards(ctx, a.DB, cardScope{Sender: "store", BranchID: s.BranchID}, s.Refs); err != nil {
			var ae *Error
			if !errors.As(err, &ae) {
				return err
			}
			cardOK = false
		}
		names := []map[string]string{}
		if vs, err := a.CardViews(ctx, CardViewer{Kind: "store", BranchID: s.BranchID}, s.Refs, ""); err == nil {
			for _, v := range vs {
				n := v.Name
				if n == "" {
					n = v.Text
				}
				names = append(names, map[string]string{"n": truncRunes(n, 40)})
			}
		}
		data := string(jsonOf(map[string]any{"t": "cards", "c": s.Refs, "s": names}))
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return err
			}
			switch {
			case !enabled:
				err = a.markCardTarget(ctx, s.ID, id, "skipped", skipClosed)
			case !cardOK:
				err = a.markCardTarget(ctx, s.ID, id, "skipped", skipCard)
			default:
				err = a.cardSendTo(ctx, s, set, id, data)
			}
			if err != nil {
				return err
			}
		}
	}
	_, err = a.DB.Exec(ctx, `UPDATE card_sends SET status='done', finished_at=now()
		WHERE id=$1 AND status='sending' AND NOT EXISTS (SELECT 1 FROM card_send_targets WHERE send_id=$1 AND status='pending')`, s.ID)
	return err
}

func (a *App) markCardTarget(ctx context.Context, sendID, customerID int64, status, reason string) error {
	_, err := a.DB.Exec(ctx, `UPDATE card_send_targets SET status=$3, reason=$4 WHERE send_id=$1 AND customer_id=$2`,
		sendID, customerID, status, reason)
	return err
}

// cardSendTo sends a sending's cards, and its sentence, to one customer.
// The limits are checked again first, under a lock on the customer, so that
// nobody gets more than the limits allow while sendings run side by side;
// the offer is counted before it is sent, and taken back if it does not go
// out. A customer gets a sending at most once.
func (a *App) cardSendTo(ctx context.Context, s *cardSend, set *CardSendSettings, customerID int64, data string) error {
	var promo bool
	var skip string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('card_promo:' || $1::bigint::text, 0))`, customerID); err != nil {
			return err
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM card_send_targets WHERE send_id=$1 AND customer_id=$2 FOR UPDATE`,
			s.ID, customerID).Scan(&status); err != nil || status != "pending" {
			skip = "-"
			return err
		}
		brand := s.BrandID
		if brand == 0 && s.Mode == "target" {
			// to conditions without a brand: from the store's main one
			if err := tx.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.BranchID).Scan(&brand); err != nil {
				return err
			}
		}
		rs, err := reachOf(ctx, tx, set, s.BranchID, brand, []int64{customerID})
		if err != nil {
			return err
		}
		r := rs[customerID]
		if r == nil {
			skip = skipNoChat
		} else {
			promo, skip = r.decide(set, s.Mode, promoCards(s.Refs))
		}
		if skip != "" {
			_, err := tx.Exec(ctx, `UPDATE card_send_targets SET status='skipped', reason=$3 WHERE send_id=$1 AND customer_id=$2`,
				s.ID, customerID, skip)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE card_send_targets SET status='sent', promo=$3, sent_at=now() WHERE send_id=$1 AND customer_id=$2`,
			s.ID, customerID, promo); err != nil {
			return err
		}
		if promo {
			if _, err := tx.Exec(ctx, `INSERT INTO card_promos (customer_id, branch_id, send_id) VALUES ($1,$2,$3)`,
				customerID, s.BranchID, s.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || skip != "" {
		return err
	}
	from, to := branchIM(s.BranchID), customerIM(customerID)
	if err := a.sendCustom(ctx, from, to, data, a.signCardSend(s.ID, s.UserID, promo, from, to, "cards", cardsBody(s.Refs))); err != nil {
		log.Printf("card send %d: customer %d: %v", s.ID, customerID, err)
		return a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE card_send_targets SET status='failed', reason=$3, sent_at=NULL WHERE send_id=$1 AND customer_id=$2`,
				s.ID, customerID, skipSend); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM card_promos WHERE send_id=$1 AND customer_id=$2 AND im_msg_id IS NULL`, s.ID, customerID)
			return err
		})
	}
	if s.Note != "" {
		if err := a.sendText(ctx, from, to, s.Note, a.signCardSend(s.ID, s.UserID, promo, from, to, "text", s.Note)); err != nil {
			log.Printf("card send %d: customer %d: the sentence: %v", s.ID, customerID, err)
		}
	}
	return nil
}

func truncRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// SetCardSend pauses, resumes or stops a store's sending.
func (a *App) SetCardSend(ctx context.Context, branchID, sendID int64, action string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status, by string
		err := tx.QueryRow(ctx, `SELECT status, paused_by FROM card_sends WHERE id=$1 AND branch_id=$2 FOR UPDATE`, sendID, branchID).Scan(&status, &by)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case action == "pause" && status == "sending":
			_, err = tx.Exec(ctx, `UPDATE card_sends SET status='paused', paused_by='store' WHERE id=$1`, sendID)
		case action == "resume" && status == "paused":
			p, err := cardPauseOf(ctx, tx, branchID)
			if err != nil {
				return err
			}
			if p != nil {
				return errCardPaused
			}
			if _, err := tx.Exec(ctx, `UPDATE card_sends SET status='sending', paused_by='' WHERE id=$1`, sendID); err != nil {
				return err
			}
			// the step queued before the pause (in a second, or after the
			// quiet hours) gives way to one now (review 5b80f72 B20-3)
			if _, err := tx.Exec(ctx, `DELETE FROM jobs WHERE kind='card_send' AND status='pending' AND (payload->>'send')::bigint=$1
				AND (locked_until IS NULL OR locked_until < now())`, sendID); err != nil {
				return err
			}
			return enqueue(ctx, tx, "card_send", cardSendJob{Send: sendID})
		case action == "stop" && (status == "sending" || status == "paused"):
			if _, err = tx.Exec(ctx, `UPDATE card_send_targets SET status='skipped', reason='stopped' WHERE send_id=$1 AND status='pending'`, sendID); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE card_sends SET status='stopped', finished_at=now() WHERE id=$1`, sendID)
		default:
			return ErrValidation("not now")
		}
		return err
	})
}

// ---- saying no (§8.3) ----

// cardBrake pauses a store's sending to conditions when, in 7 days, too many
// of the customers it reached said no more or reported it (§8.5). Only
// customers who had one of its offers in those 7 days count: a report in a
// conversation the customer started has nothing to do with offers.
func cardBrake(ctx context.Context, tx pgx.Tx, branchID int64) error {
	set, err := readCardSendSettings(ctx, tx)
	if err != nil {
		return err
	}
	var reached, bad int
	if err := tx.QueryRow(ctx, `WITH reached AS (
			SELECT DISTINCT customer_id FROM card_promos WHERE branch_id=$1 AND at > now() - interval '7 days')
		SELECT (SELECT count(*) FROM reached),
			(SELECT count(*) FROM reached WHERE customer_id IN (
				SELECT customer_id FROM card_optouts WHERE branch_id=$1 AND at > now() - interval '7 days'
				UNION SELECT t.customer_id FROM chat_reports r JOIN chat_threads t ON t.id = r.thread_id
				WHERE t.branch_id=$1 AND r.reported_by='customer' AND r.created_at > now() - interval '7 days'))`,
		branchID).Scan(&reached, &bad); err != nil {
		return err
	}
	if bad < set.BrakeMin || bad*100 <= set.BrakePct*reached {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE branches SET card_send_paused_until = now() + make_interval(days => $2), card_send_pause_by='brake',
			card_send_pause_note=$3
		WHERE id=$1 AND (card_send_paused_until IS NULL OR card_send_paused_until < now())`,
		branchID, set.BrakeDays, fmt.Sprintf("%d/%d", bad, reached))
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	log.Printf("card send: branch %d paused by the brake (%d of %d said no or reported)", branchID, bad, reached)
	_, err = tx.Exec(ctx, `UPDATE card_sends SET status='paused', paused_by='brake' WHERE branch_id=$1 AND status='sending'`, branchID)
	return err
}

// optOut records that the customer takes no more offers from the brand.
func optOut(ctx context.Context, tx pgx.Tx, customerID, branchID, brandID int64, via string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO card_optouts (customer_id, branch_id, brand_id, via) VALUES ($1,$2,$3,$4)
		ON CONFLICT (customer_id, brand_id) DO NOTHING`, customerID, branchID, brandID, via); err != nil {
		return err
	}
	return cardBrake(ctx, tx, branchID)
}

type CardOptOutOut struct {
	Store string `json:"store"`
}

// CardOptOut is "no more offers" under a store's message in the
// customer's conversation with it (slug): no more of that brand's offers.
func (a *App) CardOptOut(ctx context.Context, customerID int64, slug, msg string) (*CardOptOutOut, error) {
	msg = strings.TrimSpace(msg)
	if msg == "" || len(msg) > 80 {
		return nil, ErrValidation("which message")
	}
	bid, err := a.ChatBranch(ctx, slug)
	if err != nil {
		return nil, err
	}
	out := &CardOptOutOut{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var brand int64
		err := tx.QueryRow(ctx, `SELECT br.id, br.name FROM chat_messages m JOIN chat_threads t ON t.id = m.thread_id
			JOIN brands br ON br.id = COALESCE(m.brand_id, t.brand_id, (SELECT x.id FROM brands x WHERE x.branch_id = t.branch_id AND x.is_main))
			WHERE t.customer_id=$1 AND t.branch_id=$2 AND m.client_msg_id=$3 AND m.sender='store' LIMIT 1`, customerID, bid, msg).
			Scan(&brand, &out.Store)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return optOut(ctx, tx, customerID, bid, brand, "message")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// MessageSettings is "my → message settings" (§8.3).
type MessageSettings struct {
	PromoOn bool `json:"promo_on"`
	// PushPreview: reminders show the first words of the message
	// (docs/IM_UX_DESIGN.md §7.2, Q15).
	PushPreview bool `json:"push_preview"`
	// ShowOnline: stores, riders and other customers see whether the
	// customer is online, and since when not (docs/IM_UX_DESIGN.md §6.18)
	ShowOnline bool `json:"show_online"`
	// FansPush: new followers are pushed, once a day; StarPush: a new post
	// of an account marked "特别关注" is (docs/FOLLOW_DESIGN.md GS65)
	FansPush bool         `json:"fans_push"`
	StarPush bool         `json:"star_push"`
	OptOuts  []CardOptRow `json:"optouts"`
}

type CardOptRow struct {
	BrandID int64     `json:"brand_id"`
	Store   string    `json:"store"`
	Slug    string    `json:"slug"`
	At      time.Time `json:"at"`
}

func (a *App) MessageSettings(ctx context.Context, customerID int64) (*MessageSettings, error) {
	out := &MessageSettings{OptOuts: []CardOptRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT promo_off_at IS NULL, push_preview, NOT online_hidden, fans_push, star_push FROM customers WHERE id=$1`, customerID).
		Scan(&out.PromoOn, &out.PushPreview, &out.ShowOnline, &out.FansPush, &out.StarPush); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT x.brand_id, CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END, CASE WHEN br.is_main THEN b.slug ELSE br.slug END, x.at
		FROM card_optouts x JOIN brands br ON br.id = x.brand_id JOIN branches b ON b.id = x.branch_id
		WHERE x.customer_id=$1 AND b.deleted_at IS NULL ORDER BY x.at DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r CardOptRow
		if err := rows.Scan(&r.BrandID, &r.Store, &r.Slug, &r.At); err != nil {
			return nil, err
		}
		out.OptOuts = append(out.OptOuts, r)
	}
	return out, rows.Err()
}

// SetPromoOn switches all stores' offers on or off for the customer.
func (a *App) SetPromoOn(ctx context.Context, customerID int64, on bool) error {
	_, err := a.DB.Exec(ctx, `UPDATE customers SET promo_off_at = CASE WHEN $2 THEN NULL ELSE COALESCE(promo_off_at, now()) END WHERE id=$1`,
		customerID, on)
	return err
}

// SetPushPreview says whether the customer's reminders show what was written.
func (a *App) SetPushPreview(ctx context.Context, customerID int64, on bool) error {
	_, err := a.DB.Exec(ctx, `UPDATE customers SET push_preview=$2 WHERE id=$1`, customerID, on)
	return err
}

// CardOptIn takes the brand's offers again.
func (a *App) CardOptIn(ctx context.Context, customerID, brandID int64) error {
	_, err := a.DB.Exec(ctx, `DELETE FROM card_optouts WHERE customer_id=$1 AND brand_id=$2`, customerID, brandID)
	return err
}
