package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/orderno"
)

// Card messages (docs/CARD_MESSAGE_DESIGN.md). A card message points at
// things of a store by kind and number only: products, offers, coupons to
// claim, top-up tiers, the store, an order, a customer's own coupon. Whoever
// opens it sees them as they are now and in their own language (CardViews);
// what the sender's browser wrote about them is never shown. Before such a
// message goes out, checkCards makes sure the sender may send these
// cards in this conversation (§11).
//
// Cards only show prices and offers, in the pages' words: nothing here works
// out what an order costs (§10).

// CardRef is one card of a message.
type CardRef struct {
	K  string `json:"k"`
	ID int64  `json:"id"`
	// N is an order card's order number: an order goes by it and never by
	// our running number, which is 0 on its card (docs/ORDER_NO_DESIGN.md §5.2)
	N string `json:"n,omitempty"`
	// B is the brand a product or a store is shown as; 0 is the store's main one.
	B int64 `json:"b,omitempty"`
	// P is a product's price when the message was sent: kept with the
	// stored message (cardsStored), never taken from the browser.
	P int64 `json:"p,omitempty"`
	// D is when a booking card's free times start from ("2006-01-02" or
	// "2006-01-02 15:04" in the store's time), when it was sent for a day
	// (the assistant's free times, assist_times.go); "" from now.
	D string `json:"d,omitempty"`
}

// cardDay keeps a booking card's day (and time) when it is one; other
// cards have none.
// cardOK says a card names something: an order by its order number, every
// other card by its id.
func cardOK(r CardRef) bool {
	if r.K == "order" {
		return orderno.Valid(r.N)
	}
	return r.ID > 0
}

// cardTidy keeps only what a card of its kind has: an order card its number,
// a meetup's card the code of its link (HZ32), a home's the code of its page
// (HOMES_DESIGN FY18), the others no number.
func cardTidy(r *CardRef) {
	switch {
	case r.K == "order":
		r.ID, r.B = 0, 0
	case r.K == "meetup" || r.K == "house":
		if !meetupCodeOK(r.N) {
			r.N = ""
		}
	default:
		r.N = ""
	}
}

func cardDay(r *CardRef) {
	if r.K != "svc" {
		r.D = ""
		return
	}
	if _, err := time.Parse("2006-01-02", r.D); err == nil {
		return
	}
	if _, err := time.Parse("2006-01-02 15:04", r.D); err != nil {
		r.D = ""
	}
}

const (
	// cardMax is how many cards one message holds (Q12).
	cardMax = 6
	// cardNoteMax is the sentence sent with cards (§5.3).
	cardNoteMax = 200
)

// cardKinds are the cards this system knows.
var cardKinds = map[string]bool{
	"item": true, "promo": true, "coupon": true, "tier": true, "store": true, "order": true, "mycoupon": true,
	"pcoupon": true, "loc": true, "group": true, "listing": true, "job": true, "news": true,
	// a booking card (docs/BOOKING_DESIGN.md §13): a service, with the
	// person (B) when the store means them, and its next free times
	"svc": true,
	// a meetup (docs/MEETUP_DESIGN.md HZ31), read as it is now
	"meetup": true,
	// an entry of the directory (docs/YELLOW_PAGES_DESIGN.md HY16): on its
	// post, and passed on by a customer in a chat or one of their groups
	"yp": true,
	// a home (docs/HOMES_DESIGN.md FY18): copied from its page into a chat,
	// a store's own sent by it, and on its post in the feed (FY29)
	"house": true,
	// a 商家拼单 and a 顾客拼单 on a post in the plaza
	// (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC7): never sent in a chat
	"run": true, "gorder": true,
	// a question of the helper taken to the platform's support
	// (docs/HELPER_DESIGN.md ZS31): the person's own, there only
	"helper": true,
	// a pair of the rates page on a post of an account of the platform
	// (docs/OPS_API_DESIGN.md YY35): its two currencies in its number
	// (ratePairID), never a price (HL45); never sent in a chat
	"fx": true,
}

// ratePairID is a pair of currencies as a card's number: each one's three
// letters a number below 26³.
func ratePairID(base, quote string) int64 {
	code := func(s string) int64 {
		n := int64(0)
		for _, r := range s {
			n = n*26 + int64(r-'A')
		}
		return n
	}
	return code(base)*17576 + code(quote) + 1
}

// ratePairOf is the pair of a card's number, "" when it is none.
func ratePairOf(id int64) (string, string) {
	if id <= 0 || id > 17576*17576 {
		return "", ""
	}
	id--
	letters := func(n int64) string {
		b := []byte{0, 0, 0}
		for i := 2; i >= 0; i-- {
			b[i] = byte('A' + n%26)
			n /= 26
		}
		return string(b)
	}
	base, quote := letters(id/17576), letters(id%17576)
	if base == quote {
		return "", ""
	}
	return base, quote
}

// cardsFor says which cards each side may send (§5.1): a customer their
// own things and what they read on a store's page; a store and the platform
// what a store sells; the platform also a platform coupon it has just
// given the customer (§7.4).
var cardsFor = map[string][]string{
	"customer": {"item", "coupon", "mycoupon", "order", "loc", "listing", "news", "meetup", "yp", "house", "helper"},
	"store":    {"item", "promo", "coupon", "tier", "store", "order", "group", "job", "svc", "meetup", "house", "helper"},
	"platform": {"item", "promo", "coupon", "tier", "store", "order", "pcoupon", "listing", "job", "news", "svc", "meetup", "house"},
}

// readCards checks a message's cards have the shape this system knows: 1 to
// 6 of one kind, each once.
func readCards(in []CardRef) ([]CardRef, error) {
	if len(in) == 0 {
		return nil, ErrValidation("a card message has no cards")
	}
	if len(in) > cardMax {
		return nil, ErrValidation(fmt.Sprintf("a message holds %d cards at most", cardMax))
	}
	out := make([]CardRef, 0, len(in))
	for _, c := range in {
		if !cardKinds[c.K] || !cardOK(c) || c.B < 0 {
			return nil, ErrValidation("unknown card")
		}
		cardTidy(&c)
		if c.K != in[0].K {
			return nil, ErrValidation("a message holds cards of one kind")
		}
		if c.K != "item" && c.K != "store" && c.K != "svc" {
			c.B = 0
		}
		c.P = 0
		cardDay(&c)
		if slices.ContainsFunc(out, func(x CardRef) bool { return x.K == c.K && x.ID == c.ID && x.N == c.N && x.B == c.B && x.D == c.D }) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// cardsBody is how a message's cards are kept: their JSON.
func cardsBody(refs []CardRef) string {
	b, _ := json.Marshal(refs)
	return string(b)
}

// cardsOfBody reads the cards kept with a message.
func cardsOfBody(body string) []CardRef {
	var refs []CardRef
	if json.Unmarshal([]byte(body), &refs) != nil {
		return nil
	}
	return refs
}

// cardScope is a conversation a card message is sent in, from the sender's side.
type cardScope struct {
	Sender string // customer, store or platform
	// BranchID: the store of a store's chat, or the store writing to the
	// platform; 0 in a customer's conversation with the platform.
	BranchID int64
	// CustomerID: the customer of the conversation; 0 when a store and the platform talk.
	CustomerID int64
	// AnyStore: products, offers and stores of any store may be sent (the
	// platform's support, §5.1); orders and coupons are still the
	// conversation's own.
	AnyStore bool
	// Support: the conversation is with the platform's support (a helper's
	// question goes there only)
	Support bool
}

var errCardNotHere = Err(http.StatusForbidden, "CARD_NOT_HERE", "this card cannot be sent in this conversation")

// checkCards says whether the sender may send these cards here now: they are
// of this store (and brand), on sale or running, and the sender's own when
// they are an order or a coupon (§11).
func (a *App) checkCards(ctx context.Context, q Querier, s cardScope, refs []CardRef) error {
	refs, err := readCards(refs)
	if err != nil {
		return err
	}
	if !slices.Contains(cardsFor[s.Sender], refs[0].K) {
		return errCardNotHere
	}
	for _, r := range refs {
		ok, err := a.cardSendable(ctx, q, s, r)
		if err != nil {
			return err
		}
		if !ok {
			return errCardNotHere
		}
	}
	return nil
}

// branchMatch is the condition "the thing is this store's", when the
// conversation is with a store; with the platform anything goes.
func branchMatch(col string, n int) string {
	return fmt.Sprintf("($%d::bigint = 0 OR %s = $%d)", n, col, n)
}

func (a *App) cardSendable(ctx context.Context, q Querier, s cardScope, r CardRef) (bool, error) {
	var ok bool
	var err error
	// a customer writing to the platform, and the platform, may name any store's things
	scope := s.BranchID
	if s.AnyStore {
		scope = 0
	}
	switch r.K {
	case "item":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_items i JOIN branches b ON b.id=i.branch_id
			LEFT JOIN brands br ON br.id = NULLIF($3::bigint, 0)
			LEFT JOIN brand_items bi ON bi.item_id=i.id AND bi.brand_id=br.id
			WHERE i.id=$1 AND `+branchMatch("i.branch_id", 2)+` AND NOT i.archived AND i.published AND b.deleted_at IS NULL
			  AND ($3 = 0 OR (br.branch_id = i.branch_id AND (NOT br.own_menu OR (bi.item_id IS NOT NULL AND bi.published)))))`,
			r.ID, scope, r.B).Scan(&ok)
	case "promo":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM promotions p WHERE p.id=$1 AND `+branchMatch("p.branch_id", 2)+`
			AND p.status='active' AND p.scope='delivery' AND (p.starts_at IS NULL OR p.starts_at <= now()) AND (p.ends_at IS NULL OR p.ends_at > now()))`,
			r.ID, scope).Scan(&ok)
	case "coupon":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coupon_batches b WHERE b.id=$1 AND `+branchMatch("b.branch_id", 2)+`
			AND b.source='claim' AND b.status='active' AND (b.total_quota IS NULL OR b.issued_count < b.total_quota))`,
			r.ID, scope).Scan(&ok)
	case "tier":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stored_tiers t JOIN stored_campaigns c ON c.id=t.campaign_id
			WHERE t.id=$1 AND `+branchMatch("c.branch_id", 2)+` AND NOT t.removed AND c.status='active'
			  AND (c.starts_at IS NULL OR c.starts_at <= now()) AND (c.ends_at IS NULL OR c.ends_at > now()))`,
			r.ID, scope).Scan(&ok)
	case "store":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands br JOIN branches b ON b.id=br.branch_id
			WHERE br.id=$1 AND `+branchMatch("br.branch_id", 2)+` AND br.status='active' AND b.deleted_at IS NULL)`,
			r.ID, scope).Scan(&ok)
	case "order":
		// a customer's own order; in a store's chat, one placed with that store
		switch {
		case s.CustomerID != 0:
			err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE order_no=$1 AND customer_id=$2 AND `+branchMatch("branch_id", 3)+`)`,
				r.N, s.CustomerID, s.BranchID).Scan(&ok)
		case s.BranchID != 0:
			err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE order_no=$1 AND branch_id=$2)`, r.N, s.BranchID).Scan(&ok)
		}
	case "mycoupon":
		// only the customer sends their coupon: to the platform, or to a store where it works
		if s.Sender != "customer" || s.CustomerID == 0 {
			return false, nil
		}
		where := `c.id=$1 AND c.customer_id=$2`
		args := []any{r.ID, s.CustomerID}
		if s.BranchID != 0 {
			args = append(args, s.BranchID)
			where += ` AND ((c.issuer='store' AND c.branch_id=$3) OR (c.issuer='platform' AND ` + platformCouponAt("c", "$3") + `)
				OR (c.issuer='hq' AND ` + hqCouponAt("c", "$3") + `))`
		}
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_coupons c WHERE `+where+`)`, args...).Scan(&ok)
	case "loc":
		ok, err = locationSendable(ctx, q, s, r.ID)
	case "group":
		// a store's own open group (docs/CUSTOMER_GROUP_DESIGN.md §7.1)
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_groups g JOIN branches b ON b.id = g.branch_id
			WHERE g.id=$1 AND `+branchMatch("g.branch_id", 2)+` AND g.status='active' AND b.deleted_at IS NULL AND g.meetup_id IS NULL
			AND coalesce((SELECT mode FROM group_countries WHERE country_code = b.country_code), 'open') <> 'closed')`, r.ID, scope).Scan(&ok)
	case "listing": // cards_market.go
		err = q.QueryRow(ctx, listingSendableSQL, r.ID).Scan(&ok)
	case "house": // homes_feed.go: anyone's that is out; a store its own
		var store int64
		if s.Sender == "store" {
			store = s.BranchID
		}
		err = q.QueryRow(ctx, houseSendableSQL, r.ID, store).Scan(&ok)
	case "job":
		err = q.QueryRow(ctx, jobSendableSQL, r.ID, scope).Scan(&ok)
	case "news": // news_read.go
		err = q.QueryRow(ctx, newsSendableSQL, r.ID).Scan(&ok)
	case "svc": // a service on sale, and the person when named (cards_service.go)
		err = q.QueryRow(ctx, svcSendableSQL, r.ID, scope, r.B).Scan(&ok)
	case "meetup": // meetups.go
		err = q.QueryRow(ctx, meetupSendableSQL, r.ID, r.N).Scan(&ok)
	case "yp": // yp_ask.go
		err = q.QueryRow(ctx, ypSendableSQL, s.CustomerID, r.ID).Scan(&ok)
	case "run": // a store's run still taking orders, on its post (plaza_runs.go)
		err = q.QueryRow(ctx, runSendableSQL, r.ID, scope).Scan(&ok)
	case "helper": // helper_support.go
		ok, err = helperCardSendable(ctx, q, s, r.ID)
	case "pcoupon":
		// the platform tells a customer about a coupon of a manual batch it
		// gave them (GivePlatformCoupon): the card never gives one itself
		if s.Sender != "platform" || s.CustomerID == 0 {
			return false, nil
		}
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coupon_batches b JOIN customer_coupons c ON c.batch_id = b.id
			WHERE b.id=$1 AND b.issuer='platform' AND b.source='manual' AND c.customer_id=$2)`, r.ID, s.CustomerID).Scan(&ok)
	}
	if isNoRows(err) {
		return false, nil
	}
	return ok, err
}

// platformCouponAt is the condition that a platform coupon (alias c) works at
// the store with the id in branch, as CustomerCoupon.worksAt says: its
// currency, country and province, and the stores it names or leaves out.
func platformCouponAt(c, branch string) string {
	return `EXISTS (SELECT 1 FROM branches pb WHERE pb.id = ` + branch + ` AND pb.currency = ` + c + `.currency
		AND (` + c + `.country_code = '' OR upper(pb.country_code) = upper(` + c + `.country_code))
		AND (` + c + `.province = '' OR lower(pb.province) = lower(` + c + `.province))
		AND CASE ` + c + `.scope WHEN 'only' THEN pb.id = ANY(` + c + `.scope_branch_ids)
			WHEN 'except' THEN NOT (pb.id = ANY(` + c + `.scope_branch_ids)) ELSE true END)`
}

// ---- how a card looks to whoever opens it ----

// CardViewer is who opens a card message: a customer, a store's desk or the platform.
type CardViewer struct {
	Kind       string // customer, store, platform
	CustomerID int64
	BranchID   int64
}

// CardView is one card as its viewer sees it now. State says whether it can
// still be used: ok, off (no longer sold), sold_out, paused (the store takes
// no orders now), early (not started yet), ended, gone (all claimed),
// used, expired, or invalid (nothing to show this viewer).
// unseen takes back what was read of a card the viewer may not see: it is
// invalid, as one of nothing (review 5b80f72 B20-7: an order's card kept
// its kind, a platform coupon's its name, value and where it works).
func (c *CardView) unseen() {
	*c = CardView{K: c.K, ID: c.ID, N: c.N, B: c.B, D: c.D, State: "invalid"}
}

type CardView struct {
	K     string `json:"k"`
	ID    int64  `json:"id"`
	N     string `json:"n,omitempty"` // an order card's order number (CardRef.N)
	B     int64  `json:"b,omitempty"`
	D     string `json:"d,omitempty"` // a booking card's first day (CardRef.D)
	State string `json:"state"`

	Name     string `json:"name,omitempty"`
	Pic      string `json:"pic,omitempty"`
	Price    int64  `json:"price,omitempty"`
	From     bool   `json:"from,omitempty"` // the price is the lowest of its choices
	Currency string `json:"currency,omitempty"`
	// Tag is a product's own offer ("第二件半价"); Text an offer in the pages' words.
	Tag   string `json:"tag,omitempty"`
	Text  string `json:"text,omitempty"`
	For   string `json:"for,omitempty"` // both, delivery, pickup
	Hours string `json:"hours,omitempty"`

	StartsAt  *time.Time `json:"starts_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// coupons: the kind and the numbers the page draws the coupon with
	CouponKind string `json:"coupon_kind,omitempty"`
	Value      int64  `json:"value,omitempty"`
	Threshold  int64  `json:"threshold,omitempty"`
	ValidDays  int    `json:"valid_days,omitempty"`
	Left       *int   `json:"left,omitempty"`
	// Claimed: the customer looking has one of these coupons; MineID is it
	Claimed bool   `json:"claimed,omitempty"`
	MineID  int64  `json:"mine_id,omitempty"`
	Issuer  string `json:"issuer,omitempty"`
	// top-up tiers
	Pay   int64 `json:"pay,omitempty"`
	Bonus int64 `json:"bonus,omitempty"`
	// a store
	Logo    string  `json:"logo,omitempty"`
	Cover   string  `json:"cover,omitempty"`
	Rating  float64 `json:"rating,omitempty"`
	Reviews int     `json:"reviews,omitempty"`
	Open    bool    `json:"open,omitempty"`
	Hours2  string  `json:"open_time,omitempty"`
	Pickup  bool    `json:"pickup,omitempty"`
	Deliver bool    `json:"delivery,omitempty"`
	Book    bool    `json:"book,omitempty"` // the store takes bookings
	// Where a platform coupon works: its country and province, or the stores it names
	Where string `json:"where,omitempty"`
	// a customer's location (§9): gone once cleared, CreatedAt says when it was sent
	Loc *ChatLocation `json:"loc,omitempty"`
	// a listing (Where is its area, Status its phase) and a job (Price to
	// Value a Unit, JobKind full, part or hourly)
	Free    bool   `json:"free,omitempty"`
	Unit    string `json:"unit,omitempty"`
	JobKind string `json:"job_kind,omitempty"`
	// an order
	PublicNo  string     `json:"public_no,omitempty"`
	Status    string     `json:"status,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	Total     int64      `json:"total,omitempty"`
	Token     string     `json:"token,omitempty"` // opens the order's page: the customer's own only
	// where it leads: the store's (brand's) slug, its name and colour
	Slug       string `json:"slug,omitempty"`
	Store      string `json:"store,omitempty"`
	BrandColor string `json:"brand_color,omitempty"`
	// a customer group: how many are in it and the code that joins it
	Members int    `json:"members,omitempty"`
	Code    string `json:"code,omitempty"`
	// a service order (OrderKind service, StartsAt its time, Name its
	// services) and a booking card (Staff the person, Minutes how long,
	// Slots the next free times to tap)
	OrderKind string    `json:"order_kind,omitempty"`
	Staff     string    `json:"staff,omitempty"`
	Minutes   int       `json:"minutes,omitempty"`
	Slots     []SlotDay `json:"slots,omitempty"`
	// Class: the service is a class; Slots are its sessions with places,
	// and a tap opens the store's timetable on the day
	Class bool `json:"class,omitempty"`
	// a meetup (meetup_card.go)
	Meetup *MeetupCard `json:"meetup,omitempty"`
	// an entry of the directory (yp_read.go), Code its page's
	Yp *YpCard `json:"yp,omitempty"`
	// a home (homes_feed.go): Code its page's, Unit "month" for a rent,
	// Status its phase (open, talking, done, off, expired)
	House *HouseCardBit `json:"house,omitempty"`
	// a group order in the plaza (plaza_runs.go): a 商家拼单 as the fan
	// groups' card shows it, a 顾客拼单 with nothing of who owes what;
	// StoreNo builds the store's own address its link is on
	Run     *PerkRun    `json:"run,omitempty"`
	GOrder  *GOrderCard `json:"gorder,omitempty"`
	StoreNo int         `json:"store_no,omitempty"`
	// a question of the helper (helper_support.go): Name its words, Where its
	// page, Text the cards it gave, Answer how the model answered (answer,
	// choose, none or "" when only the browser's search did), Vote 👍👎 and
	// Note what was wrong, Status what came of it
	Answer string `json:"answer,omitempty"`
	Vote   string `json:"vote,omitempty"`
	Note   string `json:"note,omitempty"`
	// and for the platform's support: the side, what was wrong, its own mark
	// of the answer (docs/HELPER_GROW_DESIGN.md ZS55)
	Helper *HelperCardBit `json:"helper,omitempty"`
}

// cardViewMax is how many cards one look-up reads (a page of messages).
const cardViewMax = 120

// CardViews looks up cards for whoever opens them, in their language. Each
// card comes back once, in the order asked, with State "invalid" when there
// is nothing to show.
func (a *App) CardViews(ctx context.Context, v CardViewer, refs []CardRef, lang string) ([]CardView, error) {
	if len(refs) > cardViewMax {
		refs = refs[:cardViewMax]
	}
	return a.cardViewsAll(ctx, v, refs, lang)
}

// cardViewsAll is CardViews without the cap: the store's own drawer.
func (a *App) cardViewsAll(ctx context.Context, v CardViewer, refs []CardRef, lang string) ([]CardView, error) {
	out := make([]CardView, 0, len(refs))
	idx := map[CardRef]int{}
	for _, r := range refs {
		if !cardKinds[r.K] || !cardOK(r) {
			continue
		}
		cardTidy(&r)
		if r.K != "item" && r.K != "store" && r.K != "svc" {
			r.B = 0
		}
		r.P = 0
		cardDay(&r)
		if _, ok := idx[r]; ok {
			continue
		}
		idx[r] = len(out)
		out = append(out, CardView{K: r.K, ID: r.ID, N: r.N, B: r.B, D: r.D, State: "invalid"})
	}
	byKind := map[string][]*CardView{}
	for i := range out {
		byKind[out[i].K] = append(byKind[out[i].K], &out[i])
	}
	steps := []struct {
		k  string
		fn func(context.Context, CardViewer, []*CardView, string) error
	}{
		{"item", a.viewItems}, {"promo", a.viewPromos}, {"coupon", a.viewClaims}, {"tier", a.viewTiers},
		{"store", a.viewStores}, {"order", a.viewOrders}, {"mycoupon", a.viewMyCoupons}, {"pcoupon", a.viewPlatformCoupons}, {"loc", a.viewLocations},
		{"group", a.viewGroupCards}, {"listing", a.viewListings}, {"job", a.viewJobs}, {"news", a.viewNews},
		{"svc", a.viewServiceCards}, {"meetup", a.viewMeetups}, {"yp", a.viewYps}, {"house", a.viewHouses}, {"run", a.viewRunCards}, {"gorder", a.viewGOrderCards},
		{"helper", a.viewHelperCards},
		{"fx", viewRatePairs},
	}
	for _, s := range steps {
		if cs := byKind[s.k]; len(cs) > 0 {
			if err := s.fn(ctx, v, cs, lang); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// cardBranch is a store looked up once for the cards of one look-up, dressed as one of its brands.
type cardBranch struct {
	b     *Branch
	brand *Brand
}

type cardBranches map[[2]int64]*cardBranch

// get loads a store as a brand (0: its main brand); nil when it is gone.
func (cb cardBranches) get(ctx context.Context, a *App, branchID, brandID int64) (*cardBranch, error) {
	key := [2]int64{branchID, brandID}
	if c, ok := cb[key]; ok {
		return c, nil
	}
	b, err := a.BranchByID(ctx, branchID)
	if err == ErrNotFound || isNoRows(err) {
		cb[key] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err == ErrNotFound {
		cb[key] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.forBrand(br)
	a.forCustomer(b)
	c := &cardBranch{b: b, brand: br}
	cb[key] = c
	return c, nil
}

func (c *cardBranch) dress(v *CardView) {
	v.Slug, v.Store, v.BrandColor, v.Currency = c.brand.Slug, c.brand.Name, c.brand.Color, c.b.Currency
	if c.brand.Slug == "" {
		v.Slug = c.b.Slug
	}
	if c.brand.IsMain {
		v.Store = c.b.Name
	}
}

func (a *App) viewItems(ctx context.Context, _ CardViewer, cs []*CardView, lang string) error {
	ids := make([]int64, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	// which store each product is of
	branchOf := map[int64]int64{}
	rows, err := a.DB.Query(ctx, `SELECT id, branch_id FROM menu_items WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, b int64
		if err := rows.Scan(&id, &b); err != nil {
			rows.Close()
			return err
		}
		branchOf[id] = b
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	stores := cardBranches{}
	type menu struct {
		items map[int64]*Item
		tags  map[int64]string
	}
	menus := map[[2]int64]*menu{}
	for _, c := range cs {
		bid := branchOf[c.ID]
		if bid == 0 {
			c.State = "off"
			continue
		}
		cb, err := stores.get(ctx, a, bid, c.B)
		if err != nil {
			return err
		}
		if cb == nil {
			c.State = "off"
			continue
		}
		key := [2]int64{bid, cb.brand.ID}
		m := menus[key]
		if m == nil {
			items, _, err := brandItems(ctx, a.DB, bid, cb.brand, false)
			if err != nil {
				return err
			}
			m = &menu{items: map[int64]*Item{}, tags: map[int64]string{}}
			loc, err := localeFor(ctx, a.DB, cb.b, lang)
			if err != nil {
				return err
			}
			for _, it := range items {
				if loc != nil {
					loc.item(it)
				}
				m.items[it.ID] = it
			}
			// each product's own offer running now, in the pages' words
			ps, err := livePromotions(ctx, a.DB, cb.b, cb.brand.ID, "delivery")
			if err != nil {
				return err
			}
			tr := a.offerTrIn(ctx, a.DB, lang)
			for _, p := range ps {
				if r := promoRules[p.Kind]; !r.dish {
					continue
				}
				for _, id := range p.ItemIDs {
					if _, ok := m.tags[id]; !ok {
						m.tags[id] = offerDishTag(p.Kind, p.Value, p.MaxDiscount, cb.b.Currency, tr)
					}
				}
			}
			menus[key] = m
		}
		cb.dress(c)
		it := m.items[c.ID]
		if it == nil {
			c.State = "off"
			continue
		}
		c.Name, c.Pic, c.Price, c.Tag = it.Name, it.ImageURL, it.Price, m.tags[c.ID]
		if it.NameTr != "" {
			c.Name = it.NameTr
		}
		for _, g := range it.Groups {
			if g.MinSelect > 0 && slices.ContainsFunc(g.Options, func(o Option) bool { return o.PriceDelta > 0 }) {
				c.From = true
			}
		}
		switch {
		case !it.Published:
			c.State = "off"
		case it.SoldOut || it.AutoOut:
			c.State = "sold_out"
		case !cb.b.takesOrders():
			c.State = "paused"
		default:
			c.State = "ok"
		}
	}
	return nil
}

func (a *App) viewPromos(ctx context.Context, _ CardViewer, cs []*CardView, lang string) error {
	tr := a.offerTrIn(ctx, a.DB, lang)
	stores := cardBranches{}
	for _, c := range cs {
		var bid int64
		if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM promotions WHERE id=$1`, c.ID).Scan(&bid); isNoRows(err) {
			continue
		} else if err != nil {
			return err
		}
		ps, err := loadPromotions(ctx, a.DB, bid, `p.id=`+fmt.Sprint(c.ID), "")
		if err != nil {
			return err
		}
		if len(ps) == 0 {
			continue
		}
		p := ps[0]
		brand := int64(0)
		if len(p.BrandIDs) == 1 {
			brand = p.BrandIDs[0]
		}
		cb, err := stores.get(ctx, a, bid, brand)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		cb.dress(c)
		c.Name = p.Name
		if p.NameEn != "" && lang != "zh" && lang != "zh-Hant" {
			c.Name = p.NameEn
		}
		c.StartsAt, c.ExpiresAt = p.StartsAt, p.EndsAt
		c.Hours = offerHours(p.DailyStart, p.DailyEnd, tr)
		switch {
		case p.AppliesDelivery && p.AppliesPickup && p.Kind != "free_delivery":
			c.For = "both"
		case p.AppliesDelivery || p.Kind == "free_delivery":
			c.For = "delivery"
		default:
			c.For = "pickup"
		}
		r := promoRules[p.Kind]
		switch {
		case r.gift && p.GiftItemID != nil:
			names, err := itemNames(ctx, a, bid, cb.brand.ID, []Promotion{p})
			if err != nil {
				return err
			}
			c.Text = offerGiftText(names[*p.GiftItemID], int(p.Value), tr)
		case r.dish || r.limit != "" || r.gift:
			c.Text = offerDishTag(p.Kind, p.Value, p.MaxDiscount, cb.b.Currency, tr)
			names, err := itemNames(ctx, a, bid, cb.brand.ID, []Promotion{p})
			if err != nil {
				return err
			}
			for _, id := range p.ItemIDs {
				if n := names[id]; n != "" {
					c.Name = n // the product the offer is on
					break
				}
			}
		default:
			c.Text = offerPromoText(p.Kind, p.Threshold, p.Value, p.MaxDiscount, cb.b.Currency, tr)
		}
		now := time.Now()
		switch {
		case p.Status != "active" || p.Scope != "delivery" || (p.EndsAt != nil && !p.EndsAt.After(now)):
			c.State = "ended"
		case p.StartsAt != nil && p.StartsAt.After(now):
			c.State = "early"
		case p.TotalQuota != nil && p.UsedCount >= *p.TotalQuota:
			c.State = "gone"
		default:
			c.State = "ok"
		}
	}
	return nil
}

func (a *App) viewClaims(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	tr := a.offerTrIn(ctx, a.DB, lang)
	stores := cardBranches{}
	for _, c := range cs {
		var bid, brand int64
		var status, name, nameEn string
		var quota *int
		var issued int
		err := a.DB.QueryRow(ctx, `SELECT branch_id, COALESCE(brand_id, 0), status, kind, name, name_en, value, threshold, valid_days, total_quota, issued_count
			FROM coupon_batches WHERE id=$1 AND source='claim' AND issuer='store'`, c.ID).
			Scan(&bid, &brand, &status, &c.CouponKind, &name, &nameEn, &c.Value, &c.Threshold, &c.ValidDays, &quota, &issued)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		cb, err := stores.get(ctx, a, bid, brand)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		cb.dress(c)
		c.Name, c.Text = name, offerCouponText(c.CouponKind, c.Value, c.Threshold, cb.b.Currency, tr)
		if nameEn != "" && lang != "zh" && lang != "zh-Hant" {
			c.Name = nameEn
		}
		if quota != nil {
			left := max(*quota-issued, 0)
			c.Left = &left
		}
		if v.Kind == "customer" && v.CustomerID != 0 {
			// claimed: as many as one customer may have (the store's page says the same)
			var mine *int64
			if err := a.DB.QueryRow(ctx, `SELECT max(c.id) FILTER (WHERE c.status='unused'),
					count(c.id) >= (SELECT COALESCE(per_customer, 1) FROM coupon_batches WHERE id=$1)
				FROM customer_coupons c WHERE c.batch_id=$1 AND c.customer_id=$2`, c.ID, v.CustomerID).Scan(&mine, &c.Claimed); err != nil {
				return err
			}
			if mine != nil {
				c.MineID = *mine
			}
		}
		switch {
		case status != "active":
			c.State = "ended"
		case c.Left != nil && *c.Left == 0:
			c.State = "gone"
		default:
			c.State = "ok"
		}
	}
	return nil
}

func (a *App) viewTiers(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	tr := a.offerTrIn(ctx, a.DB, lang)
	stores := cardBranches{}
	for _, c := range cs {
		var bid int64
		var brands []int64
		var t StoredTier
		var removed, running bool
		var name string
		// a head office offer's tier (no store, hq_stored.go) is not sent as a card
		err := a.DB.QueryRow(ctx, `SELECT c.branch_id, c.brand_ids, c.name, t.pay, t.bonus, t.coupon_kind, t.coupon_value, t.coupon_min, t.coupon_qty, t.removed,
				c.status='active' AND (c.starts_at IS NULL OR c.starts_at <= now()) AND (c.ends_at IS NULL OR c.ends_at > now())
			FROM stored_tiers t JOIN stored_campaigns c ON c.id=t.campaign_id WHERE t.id=$1 AND c.branch_id IS NOT NULL`, c.ID).
			Scan(&bid, &brands, &name, &t.Pay, &t.Bonus, &t.CouponKind, &t.CouponValue, &t.CouponMin, &t.CouponQty, &removed, &running)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		brand := int64(0)
		if len(brands) == 1 {
			brand = brands[0]
		}
		cb, err := stores.get(ctx, a, bid, brand)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		cb.dress(c)
		c.Name, c.Pay, c.Bonus = name, t.Pay, t.Bonus
		c.Text = offerTierText(t.Pay, t.Bonus, t.CouponKind, t.CouponValue, t.CouponMin, t.CouponQty, cb.b.Currency, tr)
		c.State = "ok"
		if removed || !running {
			c.State = "ended"
		}
	}
	return nil
}

func (a *App) viewStores(ctx context.Context, _ CardViewer, cs []*CardView, lang string) error {
	stores := cardBranches{}
	for _, c := range cs {
		var bid int64
		if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM brands WHERE id=$1`, c.ID).Scan(&bid); isNoRows(err) {
			continue
		} else if err != nil {
			return err
		}
		cb, err := stores.get(ctx, a, bid, c.ID)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		if err := localizeBranch(ctx, a.DB, cb.b, lang); err != nil {
			return err
		}
		cb.dress(c)
		c.Name = c.Store
		c.Logo, c.Cover = cb.b.LogoURL, cb.b.CoverURL
		if cb.brand.LogoURL != "" {
			c.Logo = cb.brand.LogoURL
		}
		if cb.brand.CoverURL != "" {
			c.Cover = cb.brand.CoverURL
		}
		rs, err := reviewSummary(ctx, a.DB, bid, cb.brand.ID)
		if err != nil {
			return err
		}
		c.Rating, c.Reviews = rs.Average, rs.Count
		c.Open, c.Hours2 = cb.b.takesOrders() && cb.b.isOpen(time.Now()), cb.b.OpenTime+"–"+cb.b.CloseTime
		// a store that only takes bookings delivers nothing (docs/ORDER_KIND_DESIGN.md §9)
		c.Deliver, c.Pickup = cb.brand.Delivery && cb.b.SellsGoods(), cb.b.PickupEnabled && cb.b.SellsGoods()
		c.Book = cb.b.SellsServices()
		c.State = "ok"
		if !cb.b.takesOrders() {
			c.State = "paused"
		}
	}
	return nil
}

func (a *App) viewOrders(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	for _, c := range cs {
		var bid int64
		var brand, customer *int64
		var acc, ful, store string
		var nonce []byte
		var at time.Time
		var svcStatus *string
		var starts *time.Time
		var services []string
		err := a.DB.QueryRow(ctx, `SELECT o.branch_id, o.brand_id, o.customer_id, o.public_no, o.acceptance_status, o.fulfillment_status, o.created_at,
				o.total, o.currency, o.token_nonce, COALESCE(br.name, b.name), COALESCE(br.slug, b.slug), COALESCE(br.color, ''),
				o.kind, o.service_status, o.starts_at,
				COALESCE((SELECT array_agg(i.name ORDER BY i.id) FROM order_items i WHERE i.order_id = o.id AND o.kind = 'service'
					AND i.line_kind = 'service' AND i.prep_status <> 'cancelled'), '{}')
			FROM orders o JOIN branches b ON b.id=o.branch_id LEFT JOIN brands br ON br.id=o.brand_id WHERE o.order_no=$1`, c.N).
			Scan(&bid, &brand, &customer, &c.PublicNo, &acc, &ful, &at, &c.Total, &c.Currency, &nonce, &store, &c.Slug, &c.BrandColor,
				&c.OrderKind, &svcStatus, &starts, &services)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		// an order is seen by its customer, its store and the platform only
		switch v.Kind {
		case "customer":
			if customer == nil || *customer != v.CustomerID {
				c.unseen()
				continue
			}
			c.Token = a.orderToken(nonce)
		case "store":
			if bid != v.BranchID {
				c.unseen()
				continue
			}
		}
		c.Store, c.Status, c.CreatedAt, c.State = store, DisplayStatus(acc, ful), &at, "ok"
		if c.OrderKind == KindService && svcStatus != nil {
			c.Status, c.StartsAt, c.Name = "svc_"+*svcStatus, starts, strings.Join(services, " + ")
		}
	}
	return nil
}

func (a *App) viewMyCoupons(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	tr := a.offerTrIn(ctx, a.DB, lang)
	for _, c := range cs {
		list, err := queryCoupons(ctx, a.DB, `c.id=$1`, c.ID)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			continue
		}
		cp := list[0]
		var owner int64
		if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM customer_coupons WHERE id=$1`, c.ID).Scan(&owner); err != nil {
			return err
		}
		// a coupon is seen by its customer, a store the customer talks to where it works, and the platform
		switch v.Kind {
		case "customer":
			if owner != v.CustomerID {
				continue
			}
		case "store":
			var ok bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_coupons c WHERE c.id=$1
				AND ((c.issuer='store' AND c.branch_id=$2) OR (c.issuer='platform' AND `+platformCouponAt("c", "$2")+`)
					OR (c.issuer='hq' AND `+hqCouponAt("c", "$2")+`)))
				AND EXISTS (SELECT 1 FROM chat_threads t WHERE t.branch_id=$2 AND t.customer_id=$3)`, c.ID, v.BranchID, owner).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		c.Name, c.Issuer, c.CouponKind, c.Value, c.Threshold, c.Currency = cp.Name, cp.Issuer, cp.Kind, cp.Value, cp.Threshold, cp.Currency
		if cp.NameEn != "" && lang != "zh" && lang != "zh-Hant" {
			c.Name = cp.NameEn
		}
		c.Text = offerCouponText(cp.Kind, cp.Value, cp.Threshold, cp.Currency, tr)
		exp := cp.ExpiresAt
		c.ExpiresAt, c.Store, c.Slug, c.State = &exp, cp.StoreName, cp.StoreSlug, cp.Status
		if c.State == "available" {
			c.State = "ok"
		}
	}
	return nil
}

// ---- the sentence a list shows for a card message ----

// cardsPreview is what a conversation list shows for a card message: the
// names of the cards, looked up here, never what the sender wrote.
func (a *App) cardsPreview(ctx context.Context, refs []CardRef) string {
	vs, err := a.CardViews(ctx, CardViewer{Kind: "platform"}, refs, "")
	if err != nil {
		return ""
	}
	return cardsPreviewOf(vs)
}

func cardsPreviewOf(vs []CardView) string {
	names := []string{}
	for _, v := range vs {
		switch {
		case v.K == "helper":
			// only "[功能助手]": the question's words go after 30 days, the
			// conversation list's copy would not (helper_support.go)
		case v.K == "order" && v.PublicNo != "":
			names = append(names, "#"+v.PublicNo)
		case v.K == "pcoupon" && v.Name != "":
			names = append(names, v.Name) // as the platform named the batch
		case v.Text != "" && v.K != "item" && v.K != "store":
			names = append(names, v.Text)
		case v.Name != "":
			names = append(names, v.Name)
		}
	}
	return cutText(strings.Join(names, "、"), chatPreview)
}

// viewRatePairs names a rates card's two currencies, "CNY-PHP" in N: the
// page draws it with its own names of them and links to /rates/cny-php.
func viewRatePairs(_ context.Context, _ CardViewer, cs []*CardView, _ string) error {
	for _, c := range cs {
		if base, quote := ratePairOf(c.ID); base != "" {
			c.N, c.Name, c.State = base+"-"+quote, base+" / "+quote, "ok"
		}
	}
	return nil
}
