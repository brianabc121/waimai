package app

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// Buy an item, get another free (商品营销: 买赠). A gift promotion is set up
// like the other item promotions (its items, dates, daily hours, scope and
// brands): every one bought of a chosen item comes with Value of the gift
// item.
//
// A gift takes no money off. It is a line of its own on the order, at a
// price of 0, marked as a gift and tied to the line that earned it; the
// pricing engine sees a line of 0, which carries no discount, service charge
// or tax, and counts toward no threshold (docs/PRICING_CHECK.md D16). The
// order keeps the gift it was placed with: a promotion changed or ended
// afterwards does not touch it. When the line that earned it is voided, the
// gift goes with it, portion for portion (voids.go).
const (
	KindGift = "dish_gift"

	// unpricedKindsSQL are the item promotions that take no money off:
	// purchase limits and gifts.
	unpricedKindsSQL = "('dish_limit_order','dish_limit_day','dish_gift')"

	maxGiftPer = 9 // gifts for one bought
)

// checkGift checks a gift promotion's settings: how many, of which item, for
// buying which items.
func checkGift(in *PromotionInput) error {
	if in.Value < 1 || in.Value > maxGiftPer {
		return ErrValidation("the number of gifts must be between 1 and 9")
	}
	if in.GiftItemID == nil || *in.GiftItemID <= 0 {
		return ErrValidation("choose the item to give")
	}
	if err := checkDishes(in); err != nil {
		return err
	}
	// a gift comes with the item whatever the order is worth
	in.Threshold = 0
	return nil
}

func (p *Promotion) isGift() bool { return p.Kind == KindGift }

// ItemGift is what buying an item comes with, as the storefront shows it.
type ItemGift struct {
	ItemID      int64 `json:"item_id"`
	GiftItemID  int64 `json:"gift_item_id"`
	Qty         int   `json:"qty"`
	PromotionID int64 `json:"promotion_id"`
}

// liveGifts are the gift promotions of b's brand that run at at for an
// order of service, oldest first.
func liveGifts(ctx context.Context, q Querier, b *Branch, brandID int64, service string, at time.Time) ([]Promotion, error) {
	scope := promoScope(service)
	ps, err := loadPromotions(ctx, q, b.ID, "p.status='active' AND p.kind='dish_gift' AND p.scope="+
		scopeSQL(scope)+" AND "+brandPromoSQL(brandID), "")
	if err != nil {
		return nil, err
	}
	out := ps[:0]
	for _, p := range ps {
		if p.GiftItemID != nil && p.why(at, b.location(), service, 0) == "" {
			out = append(out, p)
		}
	}
	return out, nil
}

// storeGifts is liveGifts as the storefront shows it, in item order.
// service is delivery (which stands for pickup too) or dine_in.
func storeGifts(ctx context.Context, q Querier, b *Branch, brandID int64, service string) ([]ItemGift, error) {
	ps, err := liveGifts(ctx, q, b, brandID, service, time.Now())
	if err != nil {
		return nil, err
	}
	out := []ItemGift{}
	for _, p := range ps {
		for _, id := range p.ItemIDs {
			out = append(out, ItemGift{ItemID: id, GiftItemID: *p.GiftItemID, Qty: int(p.Value), PromotionID: p.ID})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ItemID < out[j].ItemID })
	return out, nil
}

// giftable says whether it can be given away as it is: on sale for service,
// and with nothing the customer would have to choose.
func giftable(it *Item, service string) bool {
	if it == nil || !it.available(service) {
		return false
	}
	for _, g := range it.Groups {
		if g.MinSelect > 0 {
			return false
		}
	}
	return true
}

// giftLines are the gifts the lines earn under the gift promotions running
// at at: for each line of a chosen item, one gift line of Value × its
// quantity, free, right after the lines. A gift that is not on sale, or of
// which not enough is in stock besides what the lines bought take, is left
// out (the order goes on without it; D16, KC8). menu is the brand whose menu
// the lines were priced on (nil = the store's).
func giftLines(ctx context.Context, q Querier, b *Branch, brandID int64, menu *Brand, service string, at time.Time, lines []QuoteLine) ([]QuoteLine, error) {
	ps, err := liveGifts(ctx, q, b, brandID, service, at)
	if err != nil || len(ps) == 0 {
		return nil, err
	}
	items, _, err := brandItems(ctx, q, b.ID, menu, true)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*Item{}
	for _, it := range items {
		// what its stock allows given this way, as the lines were priced
		// (KC8): a table's gift is not held back by what only a takeaway
		// uses up (review 5b80f72 B01-3)
		it.stockFor(service)
		byID[it.ID] = it
	}
	books, err := newGiftBooks(ctx, q, b.ID, service, lines, ps)
	if err != nil {
		return nil, err
	}
	var out []QuoteLine
	for i, l := range lines {
		if l.Gift || l.Qty <= 0 {
			continue
		}
		for _, p := range ps {
			if !containsID(p.ItemIDs, l.ItemID) {
				continue
			}
			it := byID[*p.GiftItemID]
			if !giftable(it, service) {
				continue
			}
			n := l.Qty * int(p.Value)
			if !books.give(it.ID, n) {
				continue
			}
			out = append(out, QuoteLine{ItemID: it.ID, Name: it.Name, NameEn: it.NameEn, Qty: n, Options: []LineOption{},
				NoteTags: []LineNoteTag{}, NeedsPrep: it.NeedsPrep, Basket: max(1, l.Basket), CategoryID: it.CategoryID,
				BaseName: it.BaseName, Gift: true, GiftPromoID: p.ID, GiftFor: i + 1, GiftPer: int(p.Value), GiftValue: it.Price})
		}
	}
	return out, nil
}

// giftBooks is what the books can still give away: what stops selling when
// it runs out (卖完就停, KC8) less what the lines bought take — counted
// through the recipes, so a cup the bought tea and the gift water both use
// is counted once for each — and less the gifts given so far (codex review
// 08d6ec0 M02). nil when nothing the order could take is stocked.
type giftBooks struct {
	m       *stockModel
	levels  map[int64]levelInfo
	takeout bool
	used    map[int64]int64
}

func newGiftBooks(ctx context.Context, q Querier, branchID int64, service string, lines []QuoteLine, ps []Promotion) (*giftBooks, error) {
	var items, optIDs []int64
	for _, l := range lines {
		items = append(items, l.ItemID)
		for _, o := range l.Options {
			if o.OptionID != 0 {
				optIDs = append(optIDs, o.OptionID)
			}
		}
	}
	for _, p := range ps {
		if p.GiftItemID != nil {
			items = append(items, *p.GiftItemID)
		}
	}
	m, err := loadStockModel(ctx, q, branchID, items)
	if err != nil || len(m.modes) == 0 {
		return nil, err
	}
	levels, err := readLevels(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	choiceOf, err := optionChoices(ctx, q, optIDs)
	if err != nil {
		return nil, err
	}
	g := &giftBooks{m: m, levels: levels, takeout: takeout(service), used: map[int64]int64{}}
	for _, l := range lines {
		if !l.Gift && l.Qty > 0 {
			g.take(m.need(l.ItemID, lineChoices(l.Options, l.NoteTags, choiceOf), g.takeout), l.Qty)
		}
	}
	return g, nil
}

func (g *giftBooks) take(need map[int64]int64, n int) {
	for id, q := range need {
		g.used[id] += q * int64(n)
	}
}

// give says whether n of a gift item fit what is left, and takes them if so.
func (g *giftBooks) give(itemID int64, n int) bool {
	if g == nil {
		return true
	}
	need := g.m.need(itemID, nil, g.takeout)
	for id, q := range need {
		if l, ok := g.levels[id]; ok && l.Stop && q > 0 && g.used[id]+q*int64(n) > l.Avail() {
			return false
		}
	}
	g.take(need, n)
	return true
}

func containsID(ids []int64, id int64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// withGifts is lines followed by the gifts they earn, named in lang as well
// when the customer orders in another language.
func withGifts(ctx context.Context, q Querier, b *Branch, brandID int64, menu *Brand, service, lang string, lines []QuoteLine) ([]QuoteLine, error) {
	gifts, err := giftLines(ctx, q, b, brandID, menu, service, time.Now(), lines)
	if err != nil || len(gifts) == 0 {
		return lines, err
	}
	if lang != "" {
		if err := localizeLines(ctx, q, b, lang, gifts); err != nil {
			return nil, err
		}
	}
	return append(lines, gifts...), nil
}

// markGifts marks the gift lines among lines, inserted as ids (same order),
// with the promotion they came from and the line that earned them.
func markGifts(ctx context.Context, tx pgx.Tx, lines []QuoteLine, ids []int64) error {
	for i, l := range lines {
		if !l.Gift {
			continue
		}
		var of *int64
		if l.GiftFor >= 1 && l.GiftFor <= len(ids) {
			of = &ids[l.GiftFor-1]
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET is_gift=true, gift_promo_id=$2, gift_for=$3, gift_per=$4,
			gift_value=$5 WHERE id=$1 AND unit_price=0`, ids[i], l.GiftPromoID, of, max(1, l.GiftPer), l.GiftValue); err != nil {
			return wrap("mark gift line", err)
		}
	}
	return nil
}

// giftExcess are the gift lines tied to line that now hold more than the
// line earns with left of it still on the order: line id → portions over.
func giftExcess(ctx context.Context, tx pgx.Tx, line int64, left int) (map[int64]int, error) {
	rows, err := tx.Query(ctx, `SELECT id, qty, gift_per FROM order_items WHERE gift_for=$1 AND is_gift
		AND prep_status <> 'cancelled' ORDER BY id`, line)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var qty, per int
		if err := rows.Scan(&id, &qty, &per); err != nil {
			return nil, err
		}
		if over := qty - left*per; over > 0 {
			out[id] = over
		}
	}
	return out, rows.Err()
}
