package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const quoteTTL = 10 * time.Minute

type QuoteLineInput struct {
	ItemID    int64   `json:"item_id"`
	Qty       int     `json:"qty"`
	OptionIDs []int64 `json:"option_ids"`
	Note      string  `json:"note"`
	// NoteTagIDs are the chosen tags of free option templates and the item
	// note (option_templates.go).
	NoteTagIDs []int64 `json:"note_tag_ids,omitempty"`
	// Basket is 1 to 4; 0 means the first.
	Basket int `json:"basket,omitempty"`
	// repeat lets an option be named more than once, for as many of it
	// (two portions of extra beef). Only orders placed by staff use it: the
	// order desk, a staff add-on, a platform order and a table's round sent
	// by staff.
	repeat bool
	// force: staff sell it although it sold out by its stock (仍然卖,
	// docs/INVENTORY_DESIGN.md §7.3); the caller checked who may.
	force bool
}

type QuoteInput struct {
	ServiceType string `json:"service_type"`
	ZoneID      *int64 `json:"zone_id"`
	// Lat/Lng is where the customer dropped the pin. Stores in map mode
	// decide the zone from it and ignore ZoneID.
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
	// AddressID is one of the customer's saved addresses. Its pin is used
	// instead of Lat/Lng, and the order is sent to it.
	AddressID *int64           `json:"address_id"`
	Items     []QuoteLineInput `json:"items"`
	// ScheduledFor is nil for "as soon as possible".
	ScheduledFor *time.Time `json:"scheduled_for"`
	// CouponIDs are the coupons to use. nil lets the system choose the best
	// ones; an empty list uses none. A stored quote always has the list.
	CouponIDs *[]int64 `json:"coupon_ids"`
	// Lang is the customer's language: the lines are named in it as well, and
	// the order keeps those names (docs/I18N_DESIGN.md §6.4).
	Lang string `json:"lang"`
	// OwnSite is set by the server when the customer orders on the store's
	// own page (docs/ORDER_TYPES_DESIGN.md §3.2): the order is an Online- one
	// and platform coupons do not apply (§9.4). What the browser sends is
	// replaced.
	OwnSite bool `json:"own_site,omitempty"`
	// BrandID is the brand ordered from (docs/MULTI_BRAND_DESIGN.md), 0 =
	// the main brand; set by the server, never taken from the browser.
	BrandID int64 `json:"brand_id,omitempty"`
	// Try is the store's link to try ordering while it gets ready
	// (docs/MERCHANT_SIGNUP_DESIGN.md §7.5); nothing else changes with it.
	Try string `json:"try,omitempty"`
	// GroupCart: the order is this group order of a group customers made
	// (docs/USER_GROUP_DESIGN.md §11.2, group_orders.go), placed by the one
	// who started it. Its lines are the cart's, read again each time it is
	// priced, whatever Items says; the amounts are worked out as for any
	// other order (HD1).
	GroupCart int64 `json:"group_cart,omitempty"`
	// GroupRun: the order is one of this 商家拼单 (group_runs_order.go): its
	// way of serving, time, and for a drop its place and fee are the run's,
	// whatever the browser sent (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ19,
	// SJ35); the amounts are worked out as for any other order (SJ34).
	GroupRun int64 `json:"group_run,omitempty"`
	// feeOverride replaces the zone's delivery fee (an order placed by
	// staff, an order of a run to its place).
	feeOverride *int64
}

// lineNoteMax is how long the note of one line (商品备注) may be.
const lineNoteMax = 200

type LineOption struct {
	// OptionID is the menu option chosen (lines from before it was kept have 0).
	OptionID   int64  `json:"option_id,omitempty"`
	Group      string `json:"group"`
	GroupEn    string `json:"group_en"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	PriceDelta int64  `json:"price_delta"`
	// Qty is how many of it, when more than one (staff orders, and templates
	// that allow several portions such as 珍珠 ×2);
	// PriceDelta is then for all of them and the name says "× n".
	Qty int `json:"qty,omitempty"`
	// In the customer's language, when it differs.
	GroupTr string `json:"group_tr,omitempty"`
	NameTr  string `json:"name_tr,omitempty"`
	// Topping marks an extra the customer pays for on top of the item: a
	// choice of an optional priced template (加料, 加项), or a priced choice in
	// an optional group. Receipts and the customer's pages list them apart
	// from the specs, under their group's title.
	Topping bool `json:"topping,omitempty"`
	// System marks what the store adds to a service line itself
	// (docs/BOOKING_DESIGN.md BK2, docs/SERVICE_DESIGN.md G2): "level" is
	// the price of the level of the person asked for, "chosen" the fee for
	// asking for someone. They are kept with the line like any option.
	System string `json:"system,omitempty"`
}

// maxOptionPortions is how many of one option a staff line may hold.
const maxOptionPortions = 20

// isTopping says whether a chosen option is an extra, as LineOption.Topping.
func isTopping(g OptionGroup, o Option) bool {
	return g.MinSelect == 0 && (g.TemplateID != nil || o.PriceDelta > 0)
}

type QuoteLine struct {
	ItemID    int64         `json:"item_id"`
	Name      string        `json:"name"`
	NameEn    string        `json:"name_en"`
	NameTr    string        `json:"name_tr,omitempty"`
	UnitPrice int64         `json:"unit_price"`
	Qty       int           `json:"qty"`
	LineTotal int64         `json:"line_total"`
	Options   []LineOption  `json:"options"`
	Note      string        `json:"note"`
	NoteTags  []LineNoteTag `json:"note_tags"`
	NeedsPrep bool          `json:"needs_prep"`
	Basket    int           `json:"basket"`
	// CategoryID is only used while pricing, to check required categories.
	CategoryID int64 `json:"-"`
	// BaseName is the store's name of the dish when the brand sells it under
	// another (docs/MULTI_BRAND_DESIGN.md §5): what the kitchen knows it by.
	BaseName string `json:"base_name,omitempty"`
	// Gift marks a line given away with another (gifts.go): free, added by
	// the server. GiftFor is the line that earned it (its place in the
	// lines, from 1), GiftPer how many come with one bought, GiftValue what
	// one of it sells for.
	Gift        bool  `json:"gift,omitempty"`
	GiftPromoID int64 `json:"gift_promo_id,omitempty"`
	GiftFor     int   `json:"gift_for,omitempty"`
	GiftPer     int   `json:"gift_per,omitempty"`
	GiftValue   int64 `json:"gift_value,omitempty"`
	// AddedBy: in a group order, the customer who added the line (HD2). It
	// takes no part in any amount, and no page is told it: Who says it there.
	AddedBy int64 `json:"-"`
	// Who: in a group order, whose line it is: the place of the one who
	// added it among its people, from 1 (the starter).
	Who int `json:"who,omitempty"`
	// force: staff sell it although it sold out by its stock (仍然卖)
	force bool
}

// anyForced: staff sell one of the lines although it sold out by its stock.
func anyForced(lines []QuoteLine) bool {
	for _, l := range lines {
		if l.force {
			return true
		}
	}
	return false
}

type Quote struct {
	ID          string `json:"id"`
	BranchID    int64  `json:"branch_id"`
	Currency    string `json:"currency"`
	ServiceType string `json:"service_type"`
	ZoneID      *int64 `json:"zone_id"`
	ZoneName    string `json:"zone_name"`
	ZoneColor   string `json:"zone_color"`
	// ZoneDistanceM is set when the pin is outside the zone's outline and was
	// matched by tolerance.
	ZoneDistanceM *int        `json:"zone_distance_m"`
	ScheduledFor  *time.Time  `json:"scheduled_for"`
	Lines         []QuoteLine `json:"lines"`
	Totals        Totals      `json:"totals"`
	// DeliveryDiscount is the delivery part of Totals.Discount shown on staff quotes.
	DeliveryDiscount int64 `json:"delivery_discount,omitempty"`
	// Desk, on staff quotes: what the customer's balance pays and what is
	// left to collect.
	Desk *DeskMoney `json:"desk,omitempty"`
	// Coupons are the coupons used; CouponChoices are all of the customer's
	// coupons that work at this store, for the picker.
	Coupons []AppliedCoupon `json:"coupons"`
	// DishDiscounts are the dish promotions applied (part of Totals.Discount).
	DishDiscounts []DishDiscount `json:"dish_discounts"`
	CouponChoices []CouponChoice `json:"coupon_choices"`
	// StoreCredit is what the logged-in customer holds in their balance at
	// this store, and Credit how much of it would pay this order
	// (docs/REFUND_BALANCE_DESIGN.md §5.2). Neither changes the amount.
	StoreCredit int64 `json:"store_credit"`
	Credit      int64 `json:"credit"`
	// StoreCreditBonus is the part of StoreCredit that is stored-value
	// bonus; the rest is the cash part (docs/BALANCE_FIRST_DESIGN.md §4.1).
	StoreCreditBonus int64 `json:"store_credit_bonus"`
	// CreditChain: the balance is the chain's shared wallet, good at all its
	// stores (CHAIN_DESIGN §9.2)
	CreditChain *ChainWallet `json:"credit_chain,omitempty"`
	// Change, on a delivery's quote: whether the change of a note the
	// customer pays the rider with may go into their balance at the store,
	// and the country's notes and the most one order stores, by which the
	// page works out each way (docs/CHANGE_TO_BALANCE_DESIGN.md §4.1, LQ14).
	Change    *ChangeRule `json:"change,omitempty"`
	ExpiresAt time.Time   `json:"expires_at"`
	Input     QuoteInput  `json:"input"`
	// Group: of a group order, what each of its people would owe the one who
	// orders it, were it placed as quoted (group_orders.go)
	Group *QuoteGroup `json:"group,omitempty"`
	// FriendPay: a friend may pay this order first (QuoteFriendPay)
	FriendPay *FriendPayOffer `json:"friend_pay,omitempty"`
	// Run: of an order of a 商家拼单, the run it is for (group_runs_order.go)
	Run *GroupRunBrief `json:"run,omitempty"`
	// address is the saved address named by Input.AddressID, as it is now.
	address *Address
	// promo is the promotion applied, nil when none; pr the engine's pricing.
	promo *Promotion
	pr    *priced
}

// computeQuote validates the cart against the live menu and prices it. It is
// used both when quoting and again, inside the order transaction, to detect
// changes since the quote was issued.
// phone is the verified customer when known; it only matters for promotions
// with a per-customer limit.
func computeQuote(ctx context.Context, q Querier, b *Branch, in QuoteInput, phone string) (*Quote, error) {
	if !b.takesOrders() {
		return nil, errStoreClosed
	}
	var run *runRow
	if in.GroupRun != 0 {
		var err error
		if run, err = runQuote(ctx, q, b, &in); err != nil {
			return nil, err
		}
	}
	if run != nil {
		// the run's time was checked with it (runQuote)
	} else if in.ScheduledFor != nil {
		at := in.ScheduledFor.UTC().Truncate(time.Minute)
		in.ScheduledFor = &at
		// A scheduled order may be placed while the store is closed, as long
		// as it is open at the chosen time.
		if err := b.checkSchedule(time.Now(), *in.ScheduledFor); err != nil {
			return nil, err
		}
	} else if !b.isOpen(time.Now()) {
		return nil, Err(http.StatusConflict, "STORE_CLOSED", "the store is closed")
	}
	switch in.ServiceType {
	case "delivery":
		if !b.DeliveryEnabled {
			return nil, Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "delivery is not available")
		}
	case "pickup":
		if !b.PickupEnabled {
			return nil, Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "pickup is not available")
		}
	default:
		return nil, ErrValidation("service_type must be delivery or pickup")
	}

	quote := &Quote{BranchID: b.ID, Currency: b.Currency, ServiceType: in.ServiceType, Input: in, Lines: []QuoteLine{},
		ScheduledFor: in.ScheduledFor}
	var deliveryFee, minOrder int64
	if in.ServiceType == "delivery" {
		lat, lng := in.Lat, in.Lng
		if in.AddressID != nil {
			// The address is read again each time: it may have been moved or
			// deleted since the quote.
			ad, err := addressOf(ctx, q, phone, *in.AddressID)
			if err != nil {
				return nil, err
			}
			quote.address, lat, lng = ad, ad.Lat, ad.Lng
		}
		var z Zone
		if b.ZoneMode == "map" {
			// The zone comes from the pin, never from the browser's zone_id.
			if lat == nil || lng == nil {
				return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the delivery address on the map")
			}
			loc, err := locate(ctx, q, b, LatLng{*lat, *lng})
			if err != nil {
				return nil, err
			}
			if loc.Zone == nil && in.feeOverride == nil {
				return nil, ErrD(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this location is outside the delivery area",
					map[string]any{"nearest": loc.Nearest})
			}
			// Staff may still deliver outside the areas, at a fee they set.
			if loc.Zone != nil {
				z = *loc.Zone
			}
			if loc.DistanceM > 0 {
				quote.ZoneDistanceM = &loc.DistanceM
			}
		} else if in.ZoneID == nil && run != nil {
			// a run's place has the run's fee, in an area or in none (SJ35)
		} else {
			if in.ZoneID == nil {
				return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "choose a delivery area")
			}
			err := q.QueryRow(ctx, `SELECT id, name, name_en, fee, min_order, color FROM delivery_zones
				WHERE id=$1 AND branch_id=$2 AND active`, *in.ZoneID, b.ID).Scan(&z.ID, &z.Name, &z.NameEn, &z.Fee, &z.MinOrder, &z.Color)
			if isNoRows(err) {
				return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this area is not served")
			} else if err != nil {
				return nil, err
			}
		}
		if z.ID != 0 {
			quote.ZoneID, quote.ZoneName, quote.ZoneColor = &z.ID, z.Name, z.Color
		}
		deliveryFee = z.Fee
		if in.feeOverride != nil {
			deliveryFee = *in.feeOverride
		}
		minOrder = max(b.MinOrderAmount, z.MinOrder)
	}
	// a run to one place or at the counter has its own minimum (SJ36)
	if run != nil {
		quote.Run = run.brief()
		if run.mode != "own" {
			minOrder = run.minOrder
		}
	}

	brand, err := orderBrand(ctx, q, b.ID, in.BrandID)
	if err != nil {
		return nil, err
	}
	in.BrandID = brand.ID
	quote.Input.BrandID = brand.ID
	// a group order's lines are its cart's as it is now (group_orders.go):
	// only its starter orders it, and who added each line stays next to it
	var addedBy []int64
	if in.GroupCart != 0 {
		if in.Items, addedBy, err = gorderQuote(ctx, q, in.GroupCart, phone, b.ID, brand.ID, in.ServiceType); err != nil {
			return nil, err
		}
		quote.Input.Items = in.Items
	}
	lines, subtotal, err := priceLinesOn(ctx, q, b.ID, brand, in.ServiceType, in.Items, nil)
	if err != nil {
		return nil, err
	}
	// one line for each of the cart's, in its order
	for i := range addedBy {
		lines[i].AddedBy = addedBy[i]
	}
	if !b.BasketsEnabled {
		for i := range lines {
			lines[i].Basket = 1
		}
	}
	if err := localizeLines(ctx, q, b, in.Lang, lines); err != nil {
		return nil, err
	}
	quote.Lines = lines
	// a brand's own menu has no required categories
	if !brand.OwnMenu {
		if err := checkRequired(ctx, q, b.ID, in.ServiceType, lines); err != nil {
			return nil, err
		}
	}
	if subtotal < minOrder {
		return nil, ErrD(http.StatusUnprocessableEntity, "BELOW_MINIMUM", "order is below the minimum amount",
			map[string]any{"minimum": minOrder, "subtotal": subtotal})
	}
	if err := checkItemLimits(ctx, q, b, brand.ID, in.ServiceType, phone, 0, lines); err != nil {
		return nil, err
	}
	// an order of a run: one each, of its goods, while there are some (SJ20, SJ40); it only says no
	if run != nil {
		if err := checkRun(ctx, q, run, phone, 0, lines); err != nil {
			return nil, err
		}
	}
	// what the lines come with for free: lines of their own at 0, after the
	// minimum, the required categories and the limits were checked on what
	// is bought
	if lines, err = withGifts(ctx, q, b, brand.ID, brand, in.ServiceType, in.Lang, lines); err != nil {
		return nil, err
	}
	// what comes free with a line is whose line it is
	for i := range lines {
		if f := lines[i].GiftFor; in.GroupCart != 0 && lines[i].Gift && f >= 1 && f <= len(lines) {
			lines[i].AddedBy = lines[f-1].AddedBy
		}
	}
	quote.Lines = lines
	promos, err := loadPromotions(ctx, q, b.ID, "p.status='active' AND "+notLimitSQL+" AND p.scope='delivery' AND "+brandPromoSQL(brand.ID), phone)
	if err != nil {
		return nil, err
	}
	// dish promotions first; a promotion on the whole order then counts what
	// the dishes cost after them
	now := time.Now()
	dish := dishOnly(promos, now, b, in.ServiceType, subtotal)
	dishAdj := dishAdjustments(dish, quoteDishLines(lines))
	promo, d := bestPromotion(promos, now, b.location(), in.ServiceType, subtotal-dishOff(dishAdj), deliveryFee)
	wallet, err := walletFor(ctx, q, phone, b, brand.ID, in.OwnSite)
	if err != nil {
		return nil, err
	}
	if err := applyCoupons(quote, wallet, b.taxConfig(), dish, dishAdj, promo, deliveryFee, d); err != nil {
		return nil, err
	}
	return quote, nil
}

// Location is the answer to "can you deliver here?".
type Location struct {
	// Zone is nil when the point is out of range.
	Zone *Zone `json:"zone"`
	// DistanceM is 0 inside the zone, otherwise the metres outside its outline
	// (within the store's tolerance).
	DistanceM int `json:"distance_m"`
	// Nearest is set when out of range and at least one zone is drawn.
	Nearest *NearestZone `json:"nearest"`
}

type NearestZone struct {
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	DistanceM int    `json:"distance_m"`
}

func locate(ctx context.Context, q Querier, b *Branch, at LatLng) (*Location, error) {
	if !validLatLng(at) {
		return nil, ErrValidation("invalid coordinates")
	}
	zones, err := loadZones(ctx, q, b.ID, true)
	if err != nil {
		return nil, err
	}
	hit, nearest := matchZone(zones, at, b.ZoneToleranceM)
	out := &Location{}
	if hit != nil {
		z := *hit.Zone
		z.Polygon = nil // the caller already has the outlines
		out.Zone, out.DistanceM = &z, hit.DistanceM
	} else if nearest != nil {
		out.Nearest = &NearestZone{Name: nearest.Zone.Name, NameEn: nearest.Zone.NameEn, DistanceM: nearest.DistanceM}
	}
	return out, nil
}

// Locate tells a customer which zone a pin falls in before they build a quote.
func (a *App) Locate(ctx context.Context, slug string, lat, lng float64) (*Location, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	return locate(ctx, a.DB, b, LatLng{lat, lng})
}

const maxBaskets = 4

// checkRequired refuses a cart that has nothing from a required category.
// A required category with nothing on sale right now is not enforced.
func checkRequired(ctx context.Context, q Querier, branchID int64, service string, lines []QuoteLine) error {
	// what its stock sold out counts as not on sale (docs/INVENTORY_DESIGN.md §8)
	out := []int64{}
	var stocked bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id
		JOIN menu_categories c ON c.id = i.category_id WHERE i.branch_id=$1 AND c.required)`, branchID).Scan(&stocked); err != nil {
		return err
	}
	if stocked {
		var err error
		if out, err = stockOutIDs(ctx, q, branchID, service); err != nil {
			return err
		}
	}
	rows, err := q.Query(ctx, `SELECT c.id, c.name, c.name_en FROM menu_categories c
		WHERE c.branch_id=$1 AND c.required AND NOT c.archived AND EXISTS (
			SELECT 1 FROM menu_items i WHERE i.category_id = c.id AND NOT i.archived AND i.published AND NOT i.sold_out
				AND NOT (i.id = ANY($3))
				AND CASE $2 WHEN 'delivery' THEN i.delivery_available WHEN 'dine_in' THEN i.dine_in_available ELSE i.pickup_available END)
		ORDER BY c.sort, c.id`, branchID, service, out)
	if err != nil {
		return err
	}
	defer rows.Close()
	have := map[int64]bool{}
	for _, l := range lines {
		have[l.CategoryID] = true
	}
	type missing struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		NameEn string `json:"name_en"`
	}
	var miss []missing
	for rows.Next() {
		var m missing
		if err := rows.Scan(&m.ID, &m.Name, &m.NameEn); err != nil {
			return err
		}
		if !have[m.ID] {
			miss = append(miss, m)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(miss) > 0 {
		return ErrD(http.StatusUnprocessableEntity, "REQUIRED_MISSING", "choose something from every required category",
			map[string]any{"categories": miss})
	}
	return nil
}

// priceLines validates cart lines against the live menu and prices them. It is
// shared by delivery/pickup quotes and dine-in batches.
func priceLines(ctx context.Context, q Querier, branchID int64, service string, in []QuoteLineInput) ([]QuoteLine, int64, error) {
	return priceLinesOn(ctx, q, branchID, nil, service, in, nil)
}

// priceLinesOn is priceLines at a delivery platform's prices when pp is set
// (docs/ORDER_TYPES_DESIGN.md §9.3): the dish's platform price, and each
// option's extra price with the markup. A brand with its own menu sells
// only the dishes it picked, at its names and prices (brand_menu.go); nil is
// the store's menu as it is.
func priceLinesOn(ctx context.Context, q Querier, branchID int64, brand *Brand, service string, in []QuoteLineInput, pp *platformPricer) ([]QuoteLine, int64, error) {
	if len(in) == 0 {
		return nil, 0, ErrValidation("cart is empty")
	}
	if len(in) > 100 {
		return nil, 0, ErrValidation("too many lines")
	}
	lines := []QuoteLine{}
	items, _, err := brandItems(ctx, q, branchID, brand, true)
	if err != nil {
		return nil, 0, err
	}
	byID := map[int64]*Item{}
	for _, it := range items {
		it.stockFor(service) // what its stock allows sold this way (KC8)
		byID[it.ID] = it
	}

	var unavailable []int64
	wanted := map[int64]int{}
	var subtotal int64
	for _, line := range in {
		if line.Qty < 1 || line.Qty > 99 {
			return nil, 0, ErrValidation("qty must be between 1 and 99")
		}
		// characters, as the pages count them: a service line's note goes
		// through here too (review 5b80f72 B14-21)
		if len([]rune(line.Note)) > lineNoteMax {
			return nil, 0, ErrValidation("note too long")
		}
		if line.Basket < 0 || line.Basket > maxBaskets {
			return nil, 0, ErrValidation("basket must be between 1 and 4")
		}
		it, ok := byID[line.ItemID]
		avail := ok && it.available(service)
		if ok && !avail && line.force && it.AutoOut {
			// sold out by its stock only: staff sell it anyway
			cp := *it
			cp.AutoOut = false
			avail = cp.available(service)
		}
		if !avail {
			unavailable = append(unavailable, line.ItemID)
			continue
		}
		wanted[it.ID] += line.Qty
		if it.Left != nil && int64(wanted[it.ID]) > *it.Left && !line.force {
			unavailable = append(unavailable, line.ItemID)
			continue
		}
		ql := QuoteLine{ItemID: it.ID, Name: it.Name, NameEn: it.NameEn, Qty: line.Qty, Note: line.Note,
			NeedsPrep: it.NeedsPrep, Options: []LineOption{}, Basket: max(1, line.Basket), CategoryID: it.CategoryID,
			BaseName: it.BaseName, force: line.force}
		unit := it.Price
		if pp != nil {
			unit = pp.dish(it.ID, it.Price)
		}
		// one choice more than once: staff lines, and a template that allows
		// it (珍珠 ×2)
		qtyOK := map[int64]bool{}
		for _, g := range it.Groups {
			for _, o := range g.Options {
				qtyOK[o.ID] = line.repeat || g.Qty
			}
		}
		chosen := map[int64]int{}
		for _, id := range line.OptionIDs {
			if chosen[id] > 0 && !qtyOK[id] {
				return nil, 0, ErrValidation("duplicate option")
			}
			chosen[id]++
		}
		matched := 0
		optionGone := false
		for _, g := range it.Groups {
			// n counts the kinds chosen: a group's min and max are about how
			// many different options, so staff may add two portions of one
			// topping (up to maxOptionPortions) without using up the group.
			n := 0
			for _, o := range g.Options {
				k := chosen[o.ID]
				if k == 0 {
					continue
				}
				if k > maxOptionPortions {
					return nil, 0, ErrD(http.StatusUnprocessableEntity, "OPTIONS_INVALID", "too many portions of one option",
						map[string]any{"item_id": it.ID, "group_id": g.ID})
				}
				matched++
				n++
				if o.SoldOut || (o.AutoOut && !line.force) {
					optionGone = true
				}
				delta := o.PriceDelta
				if pp != nil {
					delta = pp.option(delta)
				}
				unit += delta * int64(k)
				lo := LineOption{OptionID: o.ID, Group: g.Name, GroupEn: g.NameEn, Name: o.Name, NameEn: o.NameEn, PriceDelta: delta,
					Topping: isTopping(g, o)}
				if k > 1 {
					lo.Qty, lo.PriceDelta = k, delta*int64(k)
					lo.Name, lo.NameEn = fmt.Sprintf("%s ×%d", o.Name, k), ""
					if o.NameEn != "" {
						lo.NameEn = fmt.Sprintf("%s ×%d", o.NameEn, k)
					}
				}
				ql.Options = append(ql.Options, lo)
			}
			if n < g.MinSelect || n > g.MaxSelect {
				return nil, 0, ErrD(http.StatusUnprocessableEntity, "OPTIONS_INVALID",
					"required options are missing or too many were chosen",
					map[string]any{"item_id": it.ID, "group_id": g.ID})
			}
		}
		if matched != len(chosen) {
			return nil, 0, ErrD(http.StatusUnprocessableEntity, "OPTIONS_INVALID", "option does not belong to this item",
				map[string]any{"item_id": it.ID})
		}
		if optionGone {
			unavailable = append(unavailable, line.ItemID)
			continue
		}
		if ql.NoteTags, err = pickNotes(it, line.NoteTagIDs, line.Note); err != nil {
			return nil, 0, err
		}
		ql.UnitPrice = unit
		ql.LineTotal = unit * int64(line.Qty)
		subtotal += ql.LineTotal
		lines = append(lines, ql)
	}
	if len(unavailable) > 0 {
		return nil, 0, ErrD(http.StatusConflict, "ITEM_UNAVAILABLE", "some items are no longer available",
			map[string]any{"item_ids": unavailable})
	}
	return lines, subtotal, nil
}

// CreateQuote prices a cart and stores the result for confirmation.
func (a *App) CreateQuote(ctx context.Context, slug string, in QuoteInput, phone string) (*Quote, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	// the brand is the one whose page the customer orders on
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	in.BrandID = br.ID
	if b.OnlineOff {
		return nil, errOnlineOff
	}
	if err := a.forCustomers(b, in.Try); err != nil {
		return nil, err
	}
	quote, err := computeQuote(ctx, a.DB, a.forCustomer(b.forBrand(br)), in, phone)
	if err != nil {
		return nil, err
	}
	if quote.StoreCredit, quote.StoreCreditBonus, err = storeCreditParts(ctx, a.DB, b.ID, phone, b.Currency); err != nil {
		return nil, err
	}
	quote.Credit = min(quote.StoreCredit, quote.Totals.Total)
	if quote.CreditChain, err = chainWalletOf(ctx, a.DB, b.ID); err != nil {
		return nil, err
	}
	if in.GroupCart != 0 {
		if quote.Group, err = a.gorderQuoted(ctx, quote); err != nil {
			return nil, err
		}
	}
	if quote.ServiceType == "delivery" {
		if quote.Change, err = quoteChange(ctx, a.DB, b.ID, phone); err != nil {
			return nil, err
		}
	}
	quote.ExpiresAt = time.Now().Add(quoteTTL).UTC().Truncate(time.Second)
	payload, _ := json.Marshal(quote)
	err = a.DB.QueryRow(ctx, `INSERT INTO quotes (id, branch_id, payload, total, expires_at)
		VALUES (gen_random_uuid(), $1, $2, $3, $4) RETURNING id::text`,
		b.ID, payload, quote.Totals.Total, quote.ExpiresAt).Scan(&quote.ID)
	if err != nil {
		return nil, wrap("insert quote", err)
	}
	return quote, nil
}

// quoteChange is the rule of change kept as a balance for the customer with
// this phone at the store: nobody logged in stores none.
func quoteChange(ctx context.Context, q Querier, branchID int64, phone string) (*ChangeRule, error) {
	cust, err := customerOfPhone(ctx, q, phone)
	if err != nil {
		return nil, err
	}
	r, err := changeRuleOf(ctx, q, branchID, cust, false)
	if err != nil {
		return nil, err
	}
	if phone == "" && r.Allowed {
		r.Allowed, r.Why = false, "customer"
	}
	return r, nil
}

// quoteDishLines is a quote's lines as the dish rules see them, keyed by index.
func quoteDishLines(lines []QuoteLine) []dishLine {
	out := make([]dishLine, 0, len(lines))
	for i, l := range lines {
		dl := dishLine{Key: keyOf(int64(i)), ItemID: l.ItemID, Qty: l.Qty}
		if l.Qty > 0 {
			dl.Unit = l.LineTotal / int64(l.Qty)
		}
		out = append(out, dl)
	}
	return out
}

// sameQuote reports whether a re-priced quote still matches what the customer confirmed.
func sameQuote(old, cur *Quote) bool {
	// of a 商家拼单: its place, its time and its way of paying, too, are what
	// they ordered on (SJ12; review d70f746 B43-1)
	if a, b := old.Run, cur.Run; a != nil && b != nil && (a.Mode != b.Mode || a.PlaceName != b.PlaceName || a.Pay != b.Pay ||
		!a.ServeAt.Equal(b.ServeAt)) {
		return false
	}
	if old.Totals != cur.Totals || len(old.Lines) != len(cur.Lines) || len(old.Coupons) != len(cur.Coupons) {
		return false
	}
	for i := range old.Coupons {
		if old.Coupons[i] != cur.Coupons[i] {
			return false
		}
	}
	for i := range old.Lines {
		if old.Lines[i].UnitPrice != cur.Lines[i].UnitPrice || old.Lines[i].Qty != cur.Lines[i].Qty ||
			old.Lines[i].ItemID != cur.Lines[i].ItemID || old.Lines[i].Basket != cur.Lines[i].Basket ||
			old.Lines[i].Gift != cur.Lines[i].Gift {
			return false
		}
	}
	return true
}
