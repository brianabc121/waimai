package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// What the assistant may say about a store's offers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
// §5): promotions, product offers, coupons to claim, the customer's own
// coupons and top-up tiers, looked up now, in the pages' words
// (offer_text.go). Only what applies to this customer goes in: the online
// store's offers (not dine-in), of the brand they wrote to, not used up, not
// used up by them. Nothing is worked out: what an order would cost is the
// checkout's (§5.2).

// assistOffer is one offer as the reply's model reads it.
type assistOffer struct {
	ID   string `json:"id"`   // o1, o2…: what cards and offer_mentioned name
	Kind string `json:"kind"` // order_offer, product_offer, coupon_to_claim, my_coupon, top_up, fan_group
	Text string `json:"text"` // the pages' words: "满₱300减₱30"
	Name string `json:"name,omitempty"`
	// For: delivery and pickup, delivery only, pickup only.
	For      string   `json:"for,omitempty"`
	Hours    string   `json:"daily_hours,omitempty"`
	NotNow   bool     `json:"not_running_now,omitempty"`
	Products []string `json:"products,omitempty"`
	Limited  bool     `json:"limited_places,omitempty"`
	Expires  string   `json:"expires,omitempty"`
	Valid    string   `json:"valid_after_claiming,omitempty"`
	Where    string   `json:"where,omitempty"`

	ref     int64 // the promotion, batch, coupon or tier
	items   []int64
	expires time.Time
	forCode string // what a card says: both, delivery, pickup
}

// assistCard is a card under the assistant's message, written by the code
// from what was looked up (§5.4): the model only names which.
type assistCard struct {
	K     string `json:"k"` // item, offer
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Price string `json:"price,omitempty"`
	Pic   string `json:"pic,omitempty"`
	Tag   string `json:"tag,omitempty"` // the product's offer: "第二件半价"
	Off   bool   `json:"off,omitempty"` // not available now
	Text  string `json:"text,omitempty"`
	For   string `json:"for,omitempty"` // both, delivery, pickup
	Hours string `json:"hours,omitempty"`
	// Go is where the card leads: the store's page (with the product open) or its offers page.
	Go   string `json:"go"`
	Slug string `json:"slug"`
	// B and D: a booking card's person (0 anyone) and the day its times start from
	B int64  `json:"b,omitempty"`
	D string `json:"d,omitempty"`
	// ref is the card as a message carries it (docs/CARD_MESSAGE_DESIGN.md §6.5).
	ref CardRef
}

// assistOfferCard is the card kind of an offer of the assistant's.
var assistOfferCard = map[string]string{
	"order_offer": "promo", "product_offer": "promo", "coupon_to_claim": "coupon", "my_coupon": "mycoupon", "top_up": "tier",
	"fan_group": "group",
}

// cardRefsOf is what an assistant's message carries of its cards: kinds and
// numbers, looked up by whoever opens them.
func cardRefsOf(cs []assistCard) []CardRef {
	out := []CardRef{}
	for _, c := range cs {
		if c.ref.K != "" {
			out = append(out, c.ref)
		}
	}
	return out
}

const (
	assistMaxOrderOffers   = 5
	assistMaxProductOffers = 5
	assistMaxCoupons       = 3
	assistMaxTiers         = 4
	assistMaxCards         = 3
)

// assistOffersOf reads the offers that apply to the customer, and the
// product offers on the products looked up.
func (a *App) assistOffersOf(ctx context.Context, w *assistWorld) ([]assistOffer, error) {
	b, c := w.branch, w.c
	if c.Kind != "store" || b == nil {
		return nil, nil
	}
	tr := a.offerTrIn(ctx, a.DB, w.lang())
	brand := c.BrandID
	if brand == 0 {
		id, err := a.MainBrandID(ctx, b.ID)
		if err != nil {
			return nil, err
		}
		brand = id
	}
	phone := ""
	if c.CustomerID != 0 {
		_ = a.DB.QueryRow(ctx, `SELECT COALESCE(phone,'') FROM customers WHERE id=$1`, c.CustomerID).Scan(&phone)
	}
	ps, err := loadPromotions(ctx, a.DB, b.ID, `p.status='active' AND p.scope='delivery' AND `+brandPromoSQL(brand)+`
		AND (p.starts_at IS NULL OR p.starts_at <= now()) AND (p.ends_at IS NULL OR p.ends_at > now())`, phone)
	if err != nil {
		return nil, err
	}
	now, loc := time.Now(), b.location()
	names, err := itemNames(ctx, a, b.ID, brand, ps)
	if err != nil {
		return nil, err
	}
	var order, product []assistOffer
	for i := range ps {
		p := &ps[i]
		if p.TotalQuota != nil && p.UsedCount >= *p.TotalQuota || p.PerPhoneLimit != nil && p.phoneUsed >= *p.PerPhoneLimit {
			continue
		}
		o := assistOffer{Kind: "order_offer", Name: p.Name, Hours: offerHours(p.DailyStart, p.DailyEnd, tr), NotNow: !p.inWindow(now, loc),
			Limited: p.TotalQuota != nil || p.PerPhoneLimit != nil, ref: p.ID, items: p.ItemIDs}
		switch {
		case p.AppliesDelivery && p.AppliesPickup && p.Kind != "free_delivery":
			o.For, o.forCode = "delivery and pickup", "both"
		case p.AppliesDelivery || p.Kind == "free_delivery":
			o.For, o.forCode = "delivery only", "delivery"
		case p.AppliesPickup:
			o.For, o.forCode = "pickup only", "pickup"
		default:
			continue
		}
		if p.Kind == "free_delivery" && !p.AppliesDelivery {
			continue
		}
		if r := promoRules[p.Kind]; r.dish || r.limit != "" || r.gift {
			o.Kind = "product_offer"
			if r.gift {
				if p.GiftItemID == nil || names[*p.GiftItemID] == "" {
					continue // the gift is not on the menu: the order goes on without it
				}
				o.Text = offerGiftText(names[*p.GiftItemID], int(p.Value), tr)
			} else {
				o.Text = offerDishTag(p.Kind, p.Value, p.MaxDiscount, b.Currency, tr)
			}
			for _, id := range p.ItemIDs {
				if n := names[id]; n != "" && len(o.Products) < 3 {
					o.Products = append(o.Products, n)
				}
			}
			if len(o.Products) == 0 {
				continue
			}
			if len(p.ItemIDs) > len(o.Products) {
				o.Products = append(o.Products, "…")
			}
			product = append(product, o)
			continue
		}
		o.Text = offerPromoText(p.Kind, p.Threshold, p.Value, p.MaxDiscount, b.Currency, tr)
		order = append(order, o)
	}
	out := append(capOffers(order, assistMaxOrderOffers), capOffers(product, assistMaxProductOffers)...)

	// coupons to claim on the store's page
	rows, err := a.DB.Query(ctx, `SELECT id, kind, name, value, threshold, valid_days FROM coupon_batches b
		WHERE branch_id=$1 AND brand_id=$2 AND source='claim' AND status='active'
		  AND (total_quota IS NULL OR issued_count < total_quota)
		  AND ($3 = 0 OR (SELECT count(*) FROM customer_coupons c WHERE c.batch_id = b.id AND c.customer_id = $3) < COALESCE(per_customer, 1))
		ORDER BY value DESC, id LIMIT $4`, b.ID, brand, c.CustomerID, assistMaxCoupons)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var o assistOffer
		var kind string
		var value, threshold int64
		var days int
		if err := rows.Scan(&o.ref, &kind, &o.Name, &value, &threshold, &days); err != nil {
			rows.Close()
			return nil, err
		}
		o.Kind, o.Text, o.Where = "coupon_to_claim", offerCouponText(kind, value, threshold, b.Currency, tr), "the store's offers page"
		if days > 0 {
			o.Valid = fmt.Sprintf("%d days", days)
		}
		out = append(out, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// the customer's own coupons here, unused and not expired, the soonest first
	if c.CustomerID != 0 {
		cs, err := queryCoupons(ctx, a.DB, `c.customer_id=$1 AND c.issuer='store' AND c.branch_id=$2 AND (c.brand_id IS NULL OR c.brand_id=$3)
			AND c.status NOT IN ('used','void') AND c.expires_at > now() ORDER BY c.expires_at, c.id LIMIT `+fmt.Sprint(assistMaxCoupons),
			c.CustomerID, b.ID, brand)
		if err != nil {
			return nil, err
		}
		for _, cp := range cs {
			out = append(out, assistOffer{Kind: "my_coupon", Text: offerCouponText(cp.Kind, cp.Value, cp.Threshold, cp.Currency, tr), Name: cp.Name,
				Expires: cp.ExpiresAt.In(loc).Format("2006-01-02"), Where: "the customer's coupons, used at checkout", ref: cp.ID, expires: cp.ExpiresAt})
		}
	}

	// top up and get more, when the store runs it
	on, _, err := storedRules(ctx, a.DB, b)
	if err != nil {
		return nil, err
	}
	var terms *time.Time
	if on {
		if err := a.DB.QueryRow(ctx, `SELECT stored_terms_at FROM branches WHERE id=$1`, b.ID).Scan(&terms); err != nil {
			return nil, err
		}
	}
	if on && terms != nil {
		camp, err := runningCampaign(ctx, a.DB, b.ID, brand)
		if err != nil {
			return nil, err
		}
		for i := 0; camp != nil && i < len(camp.Tiers) && i < assistMaxTiers; i++ {
			t := camp.Tiers[i]
			if c.CustomerID != 0 {
				if _, closed, err := tierOpen(ctx, a.DB, b.ID, c.CustomerID, &t, 0); err != nil {
					return nil, err
				} else if closed != "" {
					continue
				}
			}
			out = append(out, assistOffer{Kind: "top_up", Text: offerTierText(t.Pay, t.Bonus, t.CouponKind, t.CouponValue, t.CouponMin, t.CouponQty, b.Currency, tr),
				Name: camp.Name, Limited: t.Quota != nil, Where: "the store's offers page; paid at the counter", ref: t.ID})
		}
	}
	// the brand's fan group, for one not in it yet: only where the store lets
	// the assistant bring offers up (docs/CUSTOMER_GROUP_DESIGN.md §9.7, Q25)
	if w.settings != nil && w.settings.Promote {
		o, err := a.fanGroupOffer(ctx, b, brand, c.CustomerID, tr)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out = append(out, *o)
		}
	}
	for i := range out {
		out[i].ID = fmt.Sprintf("o%d", i+1)
	}
	return out, nil
}

// fanGroupOffer is the brand's open group with room, when groups are open
// where the store is and the customer is in none of the brand's: its text
// is the joining gift they would get, or the group's name.
func (a *App) fanGroupOffer(ctx context.Context, b *Branch, brandID, customerID int64, tr offerTr) (*assistOffer, error) {
	country, err := groupCountryOf(ctx, a.DB, b.CountryCode)
	if err != nil || country.Mode == "closed" {
		return nil, err
	}
	if customerID != 0 {
		var in bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE brand_id=$1 AND customer_id=$2 AND left_at IS NULL)`,
			brandID, customerID).Scan(&in); err != nil || in {
			return nil, err
		}
	}
	gs, err := brandGroups(ctx, a.DB, brandID, false)
	if err != nil || len(gs) == 0 {
		return nil, err
	}
	g := gs[0]
	o := &assistOffer{Kind: "fan_group", Name: g.Name, Text: g.Name, ref: g.ID,
		Where: "the store's page, its fan group (粉丝群) entry; joining is free and leaving any time"}
	gift, err := giftOffer(ctx, a.DB, brandID, customerID)
	if err != nil {
		return nil, err
	}
	if gift != nil {
		o.Text = offerCouponText(gift.Kind, gift.Value, gift.Threshold, gift.Currency, tr)
		o.Where += "; this coupon is given on joining, once"
	}
	return o, nil
}

// capOffers keeps the first n, those running now first.
func capOffers(in []assistOffer, n int) []assistOffer {
	slices.SortStableFunc(in, func(x, y assistOffer) int {
		switch {
		case x.NotNow == y.NotNow:
			return 0
		case !x.NotNow:
			return -1
		}
		return 1
	})
	if len(in) > n {
		in = in[:n]
	}
	return in
}

// itemNames are the names of the products the promotions are on, and of
// their gifts, on the brand's menu now (published, not archived).
func itemNames(ctx context.Context, a *App, branchID, brandID int64, ps []Promotion) (map[int64]string, error) {
	ids := []int64{}
	for _, p := range ps {
		ids = append(ids, p.ItemIDs...)
		if p.GiftItemID != nil {
			ids = append(ids, *p.GiftItemID)
		}
	}
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT i.id, COALESCE(NULLIF(bi.name,''), i.name) FROM menu_items i
		LEFT JOIN brand_items bi ON bi.item_id=i.id AND bi.brand_id=$2
		LEFT JOIN brands br ON br.id=$2
		WHERE i.branch_id=$1 AND i.id = ANY($3) AND NOT i.archived AND i.published
		  AND (NOT COALESCE(br.own_menu, false) OR (bi.item_id IS NOT NULL AND bi.published))`, branchID, brandID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// tagProducts puts each product's own offers on it (they are part of the
// product: "第二件半价", "买就送 白米饭 ×1", "每单限购 2 件").
func (w *assistWorld) tagProducts(all []assistOffer) {
	for i := range w.products {
		p := &w.products[i]
		p.Offers = nil
		for _, o := range all {
			if o.Kind == "product_offer" && !o.NotNow && slices.Contains(o.items, p.id) && !slices.Contains(p.Offers, o.Text) {
				p.Offers = append(p.Offers, o.Text)
			}
		}
	}
}

// mayMention says whether the assistant may bring an offer up itself this
// turn (§5.3): the store lets it, the customer asks about products or a
// booking, and no offer was brought up in this inquiry yet, nor in this
// conversation in the last day (a quick new question is no new chance to
// advertise).
func (w *assistWorld) mayMention(intent string) bool {
	return w.c.Kind == "store" && w.settings != nil && w.settings.Promote && w.c.PromoMentioned == "" && !w.mentionedLately &&
		(intent == "product" || intent == "booking")
}

// mentionedLately: an offer was brought up in this conversation in the last day.
func (a *App) mentionedLately(ctx context.Context, c *assistCase) bool {
	if c.Kind != "store" || c.ThreadID == 0 {
		return false
	}
	var yes bool
	_ = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assist_cases WHERE kind='store' AND thread_id=$1
		AND promo_mentioned_at > now() - interval '1 day')`, c.ThreadID).Scan(&yes)
	return yes
}

// suggestOffer is the one offer worth bringing up: one on a product asked
// about, then the customer's coupon that runs out within a week, then an
// offer of the whole store; all running now.
func (w *assistWorld) suggestOffer(all []assistOffer) *assistOffer {
	for _, o := range all {
		if o.Kind == "product_offer" && !o.NotNow && slices.ContainsFunc(w.products, func(p assistProductFact) bool { return slices.Contains(o.items, p.id) }) {
			return &o
		}
	}
	for _, o := range all {
		if o.Kind == "my_coupon" && time.Until(o.expires) < 7*24*time.Hour {
			return &o
		}
	}
	for _, o := range all {
		if o.Kind == "order_offer" && !o.NotNow {
			return &o
		}
	}
	return nil
}

// pickOffers decides what of the store's offers the reply's model reads:
// all of them when the customer asks about offers (or the sorting failed),
// else only the one it may bring up, else none.
func (w *assistWorld) pickOffers(all []assistOffer, asked, routed bool, intent string) {
	w.offers, w.suggest = []assistOffer{}, ""
	switch {
	case asked || !routed:
		w.offers = append(w.offers, all...)
	case w.mayMention(intent):
		if o := w.suggestOffer(all); o != nil {
			w.offers, w.suggest = []assistOffer{*o}, o.ID
		}
	}
}

// cardsOf turns the ids the model named into cards: only products looked up
// this turn (this store and brand, on sale) and offers sent this turn.
func (w *assistWorld) cardsOf(ids []string) []assistCard {
	out := []assistCard{}
	if w.branch == nil {
		return out
	}
	slug, seen := w.branch.Slug, map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if len(out) >= assistMaxCards || seen[id] {
			continue
		}
		seen[id] = true
		if i := slices.IndexFunc(w.products, func(p assistProductFact) bool { return p.ID == id }); i >= 0 {
			p := w.products[i]
			out = append(out, assistCard{K: "item", ID: p.id, Name: p.Name, Price: p.Price, Pic: p.pic, Tag: strings.Join(p.Offers, " · "),
				Off: !p.Available, Go: "item", Slug: slug, ref: CardRef{K: "item", ID: p.id, B: w.c.BrandID}})
			continue
		}
		if t := w.times; t != nil && t.ID == id {
			out = append(out, t.card(slug))
			continue
		}
		if i := slices.IndexFunc(w.jobs, func(j assistHireJob) bool { return j.ID == id }); i >= 0 {
			j := w.jobs[i]
			out = append(out, assistCard{K: "job", ID: j.id, Name: j.Title, Price: j.Pay, Go: "job", Slug: slug, ref: CardRef{K: "job", ID: j.id}})
			continue
		}
		if i := slices.IndexFunc(w.offers, func(o assistOffer) bool { return o.ID == id }); i >= 0 {
			o := w.offers[i]
			g := "store"
			if o.Kind == "coupon_to_claim" || o.Kind == "top_up" || o.Kind == "my_coupon" {
				g = "offers"
			}
			out = append(out, assistCard{K: "offer", ID: o.ref, Name: o.Name, Text: o.Text, For: o.forCode, Hours: o.Hours, Go: g, Slug: slug,
				ref: CardRef{K: assistOfferCard[o.Kind], ID: o.ref}})
		}
	}
	// free times always come with their booking card: the customer books there
	if t := w.times; t != nil && len(t.Times) > 0 && !seen[t.ID] && len(out) < assistMaxCards {
		out = append(out, t.card(slug))
	}
	return out
}

// mentioned is the offer the reply brought up itself, in its words: only the
// one it was given to bring up counts.
func (w *assistWorld) mentioned(out *assistOut) string {
	if w.suggest == "" || strings.TrimSpace(out.OfferMentioned) != w.suggest {
		return ""
	}
	for _, o := range w.offers {
		if o.ID == w.suggest {
			return cutText(o.Text, 200)
		}
	}
	return ""
}
