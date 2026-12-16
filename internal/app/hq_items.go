package app

// The head office's goods (总部商品库) and handing them down to the stores
// (下发): docs/CHAIN_DESIGN.md §7, chain stores second batch, first half.
//
// A head office good is written once (hq_items). Handing it down writes a copy
// into each store's own menu (menu_items.hq_item_id): the pricing engine, the
// order snapshots, the kitchen, stock and the brand menus go on reading the
// store's menu as before (Q5). Nothing reaches a store until the head office
// hands it down; the preview shows store by store what the hand-down will do.
//
// The price a store sells a good for (rule LS1 of docs/PRICING_CHECK.md
// §2.2h): the head office's price, moved by the price plan of the store's
// group and rounded up (pricing.PlanPrice), then the store's own price where
// the head office allows it (pricing.LocalPriceOK). A store's own price stays
// when the head office hands down again (Q9) unless the boss overrides it
// this once, the price became locked, or it is outside the new range.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

var (
	errHQItem = func(name string) error {
		return ErrD(http.StatusConflict, "HQ_ITEM", "this good comes from the head office: the store changes only its price, on sale and sold out",
			map[string]any{"name": name})
	}
	errHQLocalOff = Err(http.StatusConflict, "HQ_LOCAL_OFF", "the head office lets the stores sell only its goods")
	errHQMustSell = Err(http.StatusConflict, "HQ_MUST_SELL", "the head office says every store sells this good")
	errHQOff      = func(name string) error {
		return ErrD(http.StatusConflict, "HQ_OFF", "the head office took this good off sale at this store; it puts it back",
			map[string]any{"name": name})
	}
)

// HQCategory is a category of the head office's goods.
type HQCategory struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Sort   int    `json:"sort"`
	Items  int    `json:"items"`
}

// HQItemScope is the stores a good is for: every store, or some groups and stores.
type HQItemScope struct {
	All    bool    `json:"all"`
	Groups []int64 `json:"groups"`
	Stores []int64 `json:"stores"`
}

// HQItemInput is a head office good as the head office writes it.
type HQItemInput struct {
	CategoryID        int64              `json:"category_id"`
	Code              string             `json:"code"`
	Name              string             `json:"name"`
	NameEn            string             `json:"name_en"`
	Description       string             `json:"description"`
	ImageURL          string             `json:"image_url"`
	Photos            []string           `json:"photos"`
	Details           string             `json:"details"`
	NeedsPrep         bool               `json:"needs_prep"`
	DineInAvailable   bool               `json:"dine_in_available"`
	DeliveryAvailable bool               `json:"delivery_available"`
	PickupAvailable   bool               `json:"pickup_available"`
	Groups            []OptionGroupInput `json:"groups"`
	// Templates are the head office's option templates the good uses, in
	// order; OptionPrices what it changes of their choices (单品改价, §7.6).
	Templates    []int64          `json:"template_ids"`
	OptionPrices []OptionOverride `json:"template_overrides"`
	// Stock is what it takes from stock (用料, §7.7), locked at the stores.
	Stock     HQStock     `json:"stock"`
	Price     int64       `json:"price"`
	NoPlan    bool        `json:"no_plan"`
	PriceRule string      `json:"price_rule"`
	RangeBP   int64       `json:"range_bp"`
	MustSell  bool        `json:"must_sell"`
	Scope     HQItemScope `json:"scope"`
	// PlanPrices are prices written for the good in some price plans, by
	// plan id, instead of the plan's percentage (§7.4); nil keeps them.
	PlanPrices *map[int64]int64 `json:"plan_prices"`
	Sort       int              `json:"sort"`
}

// HQItem is a head office good with what each store makes of it.
type HQItem struct {
	ID int64 `json:"id"`
	HQItemInput
	PlanPrices  map[int64]int64 `json:"plan_prices"`
	Currency    string          `json:"currency"`
	ChangedAt   time.Time       `json:"changed_at"`
	PublishedAt *time.Time      `json:"published_at"`
	// Stores: every store in reach, with its price and what the next
	// hand-down does there.
	Stores []HQItemStore `json:"stores"`
	// Pending is how many stores the next hand-down changes; Local how many
	// sell at their own price.
	Pending int `json:"pending"`
	Local   int `json:"local"`
}

// HQItemStore is one store's side of a head office good.
type HQItemStore struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	// In: the good is for this store (in scope, same currency).
	In       bool   `json:"in"`
	Currency string `json:"currency"`
	PlanID   int64  `json:"plan_id"`
	PlanName string `json:"plan_name"`
	PctBP    int64  `json:"pct_bp"`
	RoundTo  int64  `json:"round_to"`
	Fixed    *int64 `json:"fixed"`
	// PlanPrice is what the next hand-down gives the store; Price what the
	// store will sell for then (its own price where it stays).
	PlanPrice int64 `json:"plan_price"`
	Price     int64 `json:"price"`
	// Now is the store's copy as it is, nil when there is none.
	Now *HQStoreCopy `json:"now"`
	// Action is what the next hand-down does: "" nothing, add, link, update,
	// off; "currency" when the store is in scope with another currency.
	Action string `json:"action"`
}

// HQStoreCopy is a store's copy of a head office good.
type HQStoreCopy struct {
	ItemID     int64  `json:"item_id"`
	Price      int64  `json:"price"`
	PlanPrice  int64  `json:"plan_price"`
	LocalPrice *int64 `json:"local_price"`
	Published  bool   `json:"published"`
	SoldOut    bool   `json:"sold_out"`
	Archived   bool   `json:"archived"`
	// HQOff: the head office took it off sale at this store (在门店下架,
	// docs/BULK_OFFSALE_DESIGN.md §6.3); Published is false meanwhile.
	HQOff bool `json:"hq_off"`
}

// HQPlan is a price plan: a store group's percentage and rounding.
type HQPlan struct {
	ID        int64   `json:"id"`
	GroupID   int64   `json:"group_id"`
	GroupName string  `json:"group_name"`
	PctBP     int64   `json:"pct_bp"`
	RoundTo   int64   `json:"round_to"`
	Sort      int     `json:"sort"`
	Stores    []int64 `json:"stores"`
}

// HQItemsStore is a store as the goods pages show it.
type HQItemsStore struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Currency string  `json:"currency"`
	Groups   []int64 `json:"groups"`
}

// HQItemsView is the head office's goods page.
type HQItemsView struct {
	Currency    string          `json:"currency"`
	LocalItems  bool            `json:"local_items"`
	PublishedAt *time.Time      `json:"published_at"`
	Categories  []HQCategory    `json:"categories"`
	Items       []HQItem        `json:"items"`
	Plans       []HQPlan        `json:"plans"`
	Stores      []HQItemsStore  `json:"stores"`
	Groups      []StoreGroupRef `json:"groups"`
	// Pending is how many goods the next hand-down changes somewhere.
	Pending int `json:"pending"`
	// Scheduled: the hand-downs set for a time that has not come (§7.5).
	Scheduled []HQScheduledRef `json:"scheduled"`
}

// StoreGroupRef names a store group.
type StoreGroupRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ---- what the head office has and what the stores have, read at once ----

type hqCopyRow struct {
	HQStoreCopy
	branchID, hqItemID, categoryID int64
	hqCategoryID                   int64
	name, nameEn, code, desc, img  string
	photos                         []string
	details                        string
	needsPrep, dineIn, deliv, pick bool
	rule                           string
	rangeBP                        int64
	mustSell                       bool
	groups                         []OptionGroupInput
	tpls                           []int64          // the store's templates it uses
	ovs                            map[int64]copyOv // by the store's choice
	hqStock                        string           // what the head office handed down of its 用料
	stock                          hqStockAt        // how the store takes it from stock
}

type hqLocalRow struct {
	id, branchID       int64
	code, name         string
	price              int64
	published, soldOut bool
}

type hqBook struct {
	merchantID int64
	currency   string
	localItems bool
	published  *time.Time
	cats       []HQCategory
	items      []HQItem
	plans      []HQPlan
	stores     []HQItemsStore
	groups     []StoreGroupRef
	members    map[int64][]int64 // group → stores
	copies     map[[2]int64]*hqCopyRow
	locals     map[int64][]hqLocalRow // store → its own goods
	// taken: the stores' own goods a hand-down being worked out already
	// takes over, so a second head office good does not take the same one
	// (review 5b80f72 B09-8)
	taken map[int64]bool
	// the head office's option templates, the stores' copies of them (by
	// head office template and store, and by the copy's id), and the copies
	// a hand-down has brought in step
	tpls        map[int64]*OptionTemplate
	tplList     []OptionTemplate
	tplCopies   map[[2]int64]*tplCopy
	tplCopyByID map[int64]*tplCopy
	copyDone    map[[2]int64]*copyDone
	// 用料 (§7.7): what the head office's template choices take, each
	// choice's template, the stores managing inventory, the goods' own
	// stock items (sold by the piece)
	tplStock  map[int64][]OptionStockRow
	choiceTpl map[int64]int64
	invOn     map[int64]bool
	ownStock  map[int64]int64
}

// hqCurrency is the head office's currency: its goods' when it has some,
// otherwise its first store's.
func hqCurrency(ctx context.Context, q Querier, merchantID int64) (string, error) {
	var cur string
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT currency FROM hq_items WHERE merchant_id=$1 ORDER BY id LIMIT 1),
		(SELECT currency FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id LIMIT 1), '')`, merchantID).Scan(&cur)
	return cur, err
}

func loadHQBook(ctx context.Context, q Querier, merchantID int64) (*hqBook, error) {
	b := &hqBook{merchantID: merchantID, members: map[int64][]int64{},
		copies: map[[2]int64]*hqCopyRow{}, locals: map[int64][]hqLocalRow{}, copyDone: map[[2]int64]*copyDone{}}
	var err error
	if b.currency, err = hqCurrency(ctx, q, merchantID); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT local_items, items_published_at FROM merchants WHERE id=$1`, merchantID).
		Scan(&b.localItems, &b.published); err != nil {
		return nil, err
	}
	b.cats = []HQCategory{}
	if err := rowsEach(ctx, q, `SELECT c.id, c.name, c.name_en, c.sort,
			(SELECT count(*) FROM hq_items i WHERE i.category_id = c.id AND NOT i.archived)
		FROM hq_categories c WHERE c.merchant_id=$1 AND NOT c.archived ORDER BY c.sort, c.id`, []any{merchantID}, func(r pgx.Rows) error {
		var c HQCategory
		if err := r.Scan(&c.ID, &c.Name, &c.NameEn, &c.Sort, &c.Items); err != nil {
			return err
		}
		b.cats = append(b.cats, c)
		return nil
	}); err != nil {
		return nil, err
	}
	b.groups = []StoreGroupRef{}
	if err := rowsEach(ctx, q, `SELECT id, name FROM store_groups WHERE merchant_id=$1 ORDER BY position, id`, []any{merchantID},
		func(r pgx.Rows) error {
			var g StoreGroupRef
			if err := r.Scan(&g.ID, &g.Name); err != nil {
				return err
			}
			b.groups = append(b.groups, g)
			return nil
		}); err != nil {
		return nil, err
	}
	b.stores = []HQItemsStore{}
	if err := rowsEach(ctx, q, `SELECT b.id, b.name, b.currency,
			COALESCE((SELECT array_agg(m.group_id ORDER BY m.group_id) FROM store_group_members m WHERE m.branch_id = b.id), '{}')
		FROM branches b WHERE b.merchant_id=$1 AND b.deleted_at IS NULL ORDER BY b.id`, []any{merchantID}, func(r pgx.Rows) error {
		var s HQItemsStore
		if err := r.Scan(&s.ID, &s.Name, &s.Currency, &s.Groups); err != nil {
			return err
		}
		for _, g := range s.Groups {
			b.members[g] = append(b.members[g], s.ID)
		}
		b.stores = append(b.stores, s)
		return nil
	}); err != nil {
		return nil, err
	}
	b.plans = []HQPlan{}
	if err := rowsEach(ctx, q, `SELECT p.id, p.group_id, g.name, p.pct_bp, p.round_to, p.sort
		FROM price_plans p JOIN store_groups g ON g.id = p.group_id WHERE p.merchant_id=$1 ORDER BY p.sort, p.id`, []any{merchantID},
		func(r pgx.Rows) error {
			var p HQPlan
			if err := r.Scan(&p.ID, &p.GroupID, &p.GroupName, &p.PctBP, &p.RoundTo, &p.Sort); err != nil {
				return err
			}
			p.Stores = append([]int64{}, b.members[p.GroupID]...)
			b.plans = append(b.plans, p)
			return nil
		}); err != nil {
		return nil, err
	}
	if b.items, err = hqItemsWhere(ctx, q, merchantID, false, nil); err != nil {
		return nil, err
	}
	// the stores' copies, archived ones too (a good back in scope takes its old copy)
	if err := rowsEach(ctx, q, `SELECT i.id, i.branch_id, i.hq_item_id, i.category_id, COALESCE(c.hq_category_id, 0), i.name, i.name_en, i.code,
			i.description, i.image_url, i.photos, i.details, i.needs_prep, i.dine_in_available, i.delivery_available, i.pickup_available,
			i.price, i.plan_price, i.local_price, i.published, i.sold_out, i.archived, i.hq_off, i.price_rule, i.range_bp, i.must_sell, i.hq_stock
		FROM menu_items i JOIN menu_categories c ON c.id = i.category_id JOIN branches b ON b.id = i.branch_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND i.hq_item_id IS NOT NULL`, []any{merchantID}, func(r pgx.Rows) error {
		var c hqCopyRow
		if err := r.Scan(&c.ItemID, &c.branchID, &c.hqItemID, &c.categoryID, &c.hqCategoryID, &c.name, &c.nameEn, &c.code,
			&c.desc, &c.img, &c.photos, &c.details, &c.needsPrep, &c.dineIn, &c.deliv, &c.pick,
			&c.Price, &c.PlanPrice, &c.LocalPrice, &c.Published, &c.SoldOut, &c.Archived, &c.HQOff, &c.rule, &c.rangeBP, &c.mustSell, &c.hqStock); err != nil {
			return err
		}
		if c.photos == nil {
			c.photos = []string{}
		}
		b.copies[[2]int64{c.hqItemID, c.branchID}] = &c
		return nil
	}); err != nil {
		return nil, err
	}
	// every copy's own option groups in one read, not one each (review 5b80f72 B09-12)
	ids := make([]int64, 0, len(b.copies))
	for _, c := range b.copies {
		ids = append(ids, c.ItemID)
	}
	groups, err := ownGroupsOf(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range b.copies {
		c.groups = groups[c.ItemID]
		if c.groups == nil {
			c.groups = []OptionGroupInput{}
		}
	}
	if b.tplList, err = loadHQTemplates(ctx, q, merchantID); err != nil {
		return nil, err
	}
	b.tpls = hqTemplateMap(b.tplList)
	if b.tplCopies, b.tplCopyByID, err = loadTplCopies(ctx, q, merchantID); err != nil {
		return nil, err
	}
	if err := loadCopyOptions(ctx, q, b); err != nil {
		return nil, err
	}
	if b.tplStock, err = loadHQChoiceStock(ctx, q, merchantID); err != nil {
		return nil, err
	}
	b.choiceTpl = map[int64]int64{}
	for _, t := range b.tplList {
		for _, x := range t.Items {
			b.choiceTpl[x.ID] = t.ID
		}
	}
	if err := loadCopyStock(ctx, q, b); err != nil {
		return nil, err
	}
	// the stores' own goods a hand-down may take over (关联)
	if err := rowsEach(ctx, q, `SELECT i.id, i.branch_id, i.code, i.name, i.price, i.published, i.sold_out
		FROM menu_items i JOIN branches b ON b.id = i.branch_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND i.hq_item_id IS NULL AND NOT i.archived AND i.kind = 'goods'
		ORDER BY i.id`, []any{merchantID}, func(r pgx.Rows) error {
		var l hqLocalRow
		if err := r.Scan(&l.id, &l.branchID, &l.code, &l.name, &l.price, &l.published, &l.soldOut); err != nil {
			return err
		}
		b.locals[l.branchID] = append(b.locals[l.branchID], l)
		return nil
	}); err != nil {
		return nil, err
	}
	return b, nil
}

// ownGroupsOf reads items' own option groups (not their templates') as the
// item form writes them, by item.
func ownGroupsOf(ctx context.Context, q Querier, itemIDs []int64) (map[int64][]OptionGroupInput, error) {
	out := map[int64][]OptionGroupInput{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	idx := map[int64]int{}
	err := rowsEach(ctx, q, `SELECT g.item_id, g.id, g.name, g.name_en, g.min_select, g.max_select, o.name, o.name_en, o.price_delta, o.sold_out
		FROM option_groups g LEFT JOIN options o ON o.group_id = g.id
		WHERE g.item_id = ANY($1) AND g.template_id IS NULL ORDER BY g.item_id, g.sort, g.id, o.sort, o.id`, []any{itemIDs}, func(r pgx.Rows) error {
		var item, gid int64
		var g OptionGroupInput
		var on, oe *string
		var od *int64
		var os *bool
		if err := r.Scan(&item, &gid, &g.Name, &g.NameEn, &g.MinSelect, &g.MaxSelect, &on, &oe, &od, &os); err != nil {
			return err
		}
		i, ok := idx[gid]
		if !ok {
			g.Options = []OptionInput{}
			out[item] = append(out[item], g)
			i = len(out[item]) - 1
			idx[gid] = i
		}
		if on != nil {
			out[item][i].Options = append(out[item][i].Options, OptionInput{Name: *on, NameEn: *oe, PriceDelta: *od, SoldOut: *os})
		}
		return nil
	})
	return out, err
}

func (b *hqBook) item(id int64) *HQItem {
	for i := range b.items {
		if b.items[i].ID == id {
			return &b.items[i]
		}
	}
	return nil
}

func (b *hqBook) category(id int64) *HQCategory {
	for i := range b.cats {
		if b.cats[i].ID == id {
			return &b.cats[i]
		}
	}
	return nil
}

func (b *hqBook) inScope(it *HQItem, s *HQItemsStore) bool {
	if it.Scope.All || slices.Contains(it.Scope.Stores, s.ID) {
		return true
	}
	for _, g := range it.Scope.Groups {
		if slices.Contains(s.Groups, g) {
			return true
		}
	}
	return false
}

// planOf is the price plan a store takes: the first in order among its groups'.
func (b *hqBook) planOf(storeID int64) *HQPlan {
	for i := range b.plans {
		if slices.Contains(b.plans[i].Stores, storeID) {
			return &b.plans[i]
		}
	}
	return nil
}

// hqAfter is what a store's price was worked out from, kept on the
// hand-down's line so the check (LS1) can work it out again.
type hqAfter struct {
	HQPrice   int64  `json:"hq_price"`
	PlanID    int64  `json:"plan_id"`
	PctBP     int64  `json:"pct_bp"`
	RoundTo   int64  `json:"round_to"`
	Fixed     *int64 `json:"fixed"`
	PlanPrice int64  `json:"plan_price"`
	Local     *int64 `json:"local_price"`
	Price     int64  `json:"price"`
	Rule      string `json:"price_rule"`
	RangeBP   int64  `json:"range_bp"`
	MustSell  bool   `json:"must_sell"`
	// Options: what each choice of its priced templates sells for (LS9).
	Options []hqOptAfter `json:"options"`
	// Stock: how the store takes it from stock (§7.7).
	Stock *hqStockAt `json:"stock,omitempty"`
}

// HQChange is one thing a hand-down changes at a store.
type HQChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// HQPublishLine is what a hand-down does to one good at one store.
type HQPublishLine struct {
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	ItemID   int64  `json:"item_id"`
	Item     string `json:"item"`
	// Action: add, link (takes over the store's own good of the same code or
	// name), update, off (out of scope or archived: off sale, kept), currency
	// (in scope but another currency: not handed down).
	Action     string     `json:"action"`
	MenuItemID int64      `json:"menu_item_id"`
	LinkName   string     `json:"link_name,omitempty"`
	Changes    []HQChange `json:"changes"`
	PlanName   string     `json:"plan_name"`
	PlanPrice  int64      `json:"plan_price"`
	Price      int64      `json:"price"`
	OldPrice   *int64     `json:"old_price"`
	// Local is the store's own price now; LocalNext what becomes of it:
	// keep (stays, Q9), override (the boss ticked it this once), locked (the
	// price is locked now), range (outside the new range).
	Local     *int64 `json:"local"`
	LocalNext string `json:"local_next,omitempty"`
	// OptKept and OptReset: the store's own prices of choices that stay and
	// go (as Local does, §7.6).
	OptKept  int `json:"opt_kept,omitempty"`
	OptReset int `json:"opt_reset,omitempty"`
	after    hqAfter
	copy     *hqCopyRow
	link     *hqLocalRow
	item     *HQItem
}

// HQOverride is a store's own price the boss overrides this once.
type HQOverride struct {
	BranchID int64 `json:"branch_id"`
	ItemID   int64 `json:"item_id"`
}

// HQPublishInput picks the goods to hand down (none: every good) and the
// stores' own prices to override.
type HQPublishInput struct {
	ItemIDs   []int64      `json:"item_ids"`
	Overrides []HQOverride `json:"overrides"`
	// At: hand down then instead of now (定时下发, §7.5).
	At *time.Time `json:"at"`
}

// HQPublishPlan is the preview of a hand-down (§7.5, 效果图 06).
type HQPublishPlan struct {
	Lines  []HQPublishLine `json:"lines"`
	Items  int             `json:"items"`
	Stores int             `json:"stores"`
	// Kept: stores' own prices that stay; Reset: those that go.
	Kept  int `json:"kept"`
	Reset int `json:"reset"`
}

// line works out what handing good it down to store s does.
func (b *hqBook) line(it *HQItem, s *HQItemsStore, override bool) HQPublishLine {
	ln := HQPublishLine{BranchID: s.ID, Store: s.Name, ItemID: it.ID, Item: it.Name, Changes: []HQChange{}, item: it}
	cp := b.copies[[2]int64{it.ID, s.ID}]
	ln.copy = cp
	in := b.inScope(it, s)
	if in && s.Currency != it.Currency {
		if cp != nil && !cp.Archived {
			ln.Action, ln.MenuItemID = "off", cp.ItemID
			return ln
		}
		ln.Action = "currency"
		return ln
	}
	if !in {
		if cp != nil && !cp.Archived {
			ln.Action, ln.MenuItemID = "off", cp.ItemID
		}
		return ln
	}
	// the price (LS1)
	a := hqAfter{HQPrice: it.Price, RoundTo: 1, Rule: it.PriceRule, RangeBP: it.RangeBP, MustSell: it.MustSell}
	if p := b.planOf(s.ID); p != nil && !it.NoPlan {
		a.PlanID, a.PctBP, a.RoundTo = p.ID, p.PctBP, p.RoundTo
		ln.PlanName = p.GroupName
		if v, ok := it.PlanPrices[p.ID]; ok {
			a.Fixed = &v
		}
	}
	a.PlanPrice = pricing.PlanPrice(a.HQPrice, a.PctBP, a.RoundTo, a.Fixed)
	if cp != nil && cp.LocalPrice != nil {
		ln.Local = cp.LocalPrice
		switch {
		case it.PriceRule == "locked":
			ln.LocalNext = "locked"
		case !pricing.LocalPriceOK(it.PriceRule, a.PlanPrice, it.RangeBP, *cp.LocalPrice):
			ln.LocalNext = "range"
		case override:
			ln.LocalNext = "override"
		default:
			ln.LocalNext = "keep"
			v := *cp.LocalPrice
			a.Local = &v
		}
	}
	a.Price = a.PlanPrice
	if a.Local != nil {
		a.Price = *a.Local
	}
	opts, optChanged, optKept, optReset := b.optionsLine(it, s, cp, override)
	a.Options = opts
	ln.OptKept, ln.OptReset = optKept, optReset
	st, stockChanged := b.stockLine(it, s, cp)
	a.Stock = &st
	ln.PlanPrice, ln.Price, ln.after = a.PlanPrice, a.Price, a
	cat := b.category(it.CategoryID)
	catName := ""
	if cat != nil {
		catName = cat.Name
	}
	if cp == nil {
		ln.Action = "add"
		// a good of the store's own with the same code (or name, without a
		// code) is taken over instead of a second one (关联, §7.2)
		for i, l := range b.locals[s.ID] {
			if b.taken[l.id] {
				continue
			}
			if it.Code != "" && strings.EqualFold(l.code, it.Code) || it.Code == "" && l.name == it.Name {
				ln.Action, ln.MenuItemID, ln.LinkName = "link", l.id, l.name
				ln.link = &b.locals[s.ID][i]
				if b.taken != nil {
					b.taken[l.id] = true
				}
				old := l.price
				ln.OldPrice = &old
				if old != a.Price {
					ln.Changes = append(ln.Changes, HQChange{Field: "price", From: old, To: a.Price})
				}
				if l.name != it.Name {
					ln.Changes = append(ln.Changes, HQChange{Field: "name", From: l.name, To: it.Name})
				}
				break
			}
		}
		return ln
	}
	ln.MenuItemID = cp.ItemID
	old := cp.Price
	ln.OldPrice = &old
	ch := func(field string, from, to any) {
		ln.Changes = append(ln.Changes, HQChange{Field: field, From: from, To: to})
	}
	if cp.name != it.Name {
		ch("name", cp.name, it.Name)
	}
	// without an English name of the head office's, the store's own English
	// stays while the name does (review 5b80f72 B09-10)
	if it.NameEn != "" && cp.nameEn != it.NameEn {
		ch("name_en", cp.nameEn, it.NameEn)
	}
	if !strings.EqualFold(cp.code, it.Code) {
		ch("code", cp.code, it.Code)
	}
	if cp.hqCategoryID != it.CategoryID {
		ch("category", "", catName)
	}
	if cp.desc != it.Description || cp.details != it.Details {
		ch("details", "", "")
	}
	if cp.img != it.ImageURL || !slices.Equal(cp.photos, it.Photos) {
		ch("image", "", "")
	}
	if cp.needsPrep != it.NeedsPrep || cp.dineIn != it.DineInAvailable || cp.deliv != it.DeliveryAvailable || cp.pick != it.PickupAvailable {
		ch("supply", "", "")
	}
	if !sameGroups(cp.groups, it.Groups) || optChanged {
		ch("options", "", "")
	}
	if stockChanged {
		ch("stock", "", "")
	}
	if cp.Price != a.Price {
		ch("price", cp.Price, a.Price)
	} else if cp.PlanPrice != a.PlanPrice {
		ch("plan_price", cp.PlanPrice, a.PlanPrice)
	}
	if cp.rule != it.PriceRule || cp.rangeBP != it.RangeBP || cp.mustSell != it.MustSell {
		ch("rules", "", "")
	}
	if cp.Archived {
		ch("back", "", "")
	}
	if len(ln.Changes) > 0 || ln.LocalNext == "locked" || ln.LocalNext == "range" || ln.LocalNext == "override" || ln.OptReset > 0 {
		ln.Action = "update"
	}
	return ln
}

// sameGroups compares option groups as the head office writes them: a
// store's options sold out are the store's own and do not count.
func sameGroups(a, b []OptionGroupInput) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Name != y.Name || x.NameEn != y.NameEn || x.MinSelect != y.MinSelect || x.MaxSelect != y.MaxSelect || len(x.Options) != len(y.Options) {
			return false
		}
		for j := range x.Options {
			if x.Options[j].Name != y.Options[j].Name || x.Options[j].NameEn != y.Options[j].NameEn || x.Options[j].PriceDelta != y.Options[j].PriceDelta {
				return false
			}
		}
	}
	return true
}

// plan works out a hand-down of the picked goods (every good when none is
// picked) and of the goods archived since, store by store, leaving out what
// would change nothing.
func (b *hqBook) plan(in HQPublishInput, reach func(int64) bool) *HQPublishPlan {
	over := map[[2]int64]bool{}
	for _, o := range in.Overrides {
		over[[2]int64{o.ItemID, o.BranchID}] = true
	}
	out := &HQPublishPlan{Lines: []HQPublishLine{}}
	items, stores := map[int64]bool{}, map[int64]bool{}
	b.taken = map[int64]bool{}
	defer func() { b.taken = nil }()
	picked := b.widen(in.ItemIDs, reach)
	for i := range b.items {
		it := &b.items[i]
		if len(picked) > 0 && !slices.Contains(picked, it.ID) {
			continue
		}
		for j := range b.stores {
			s := &b.stores[j]
			if !reach(s.ID) {
				continue
			}
			ln := b.line(it, s, over[[2]int64{it.ID, s.ID}])
			if ln.Action == "" {
				continue
			}
			out.Lines = append(out.Lines, ln)
			if ln.Action != "currency" {
				items[it.ID], stores[s.ID] = true, true
			}
			switch ln.LocalNext {
			case "keep":
				out.Kept++
			case "locked", "range", "override":
				out.Reset++
			}
			out.Kept += ln.OptKept
			out.Reset += ln.OptReset
		}
	}
	out.Items, out.Stores = len(items), len(stores)
	return out
}

// archivedLines takes the stores' copies of archived goods off sale.
func archivedLines(ctx context.Context, q Querier, merchantID int64, picked []int64) ([]HQPublishLine, error) {
	out := []HQPublishLine{}
	err := rowsEach(ctx, q, `SELECT i.id, i.branch_id, b.name, h.id, h.name FROM menu_items i
		JOIN hq_items h ON h.id = i.hq_item_id JOIN branches b ON b.id = i.branch_id
		WHERE h.merchant_id=$1 AND h.archived AND NOT i.archived AND b.deleted_at IS NULL
			AND (COALESCE(cardinality($2::bigint[]), 0) = 0 OR h.id = ANY($2))
		ORDER BY h.id, i.branch_id`, []any{merchantID, picked}, func(r pgx.Rows) error {
		var ln HQPublishLine
		if err := r.Scan(&ln.MenuItemID, &ln.BranchID, &ln.Store, &ln.ItemID, &ln.Item); err != nil {
			return err
		}
		ln.Action, ln.Changes = "off", []HQChange{}
		out = append(out, ln)
		return nil
	})
	return out, err
}

// ---- the head office's pages ----

// HQItems is the head office's goods page: every good with each store's price
// and what the next hand-down would do there.
func (a *App) HQItems(ctx context.Context, s *HQScope) (*HQItemsView, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	b, err := loadHQBook(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	out := &HQItemsView{Currency: b.currency, LocalItems: b.localItems, PublishedAt: b.published, Categories: b.cats,
		Items: b.items, Plans: b.plans, Stores: []HQItemsStore{}, Groups: b.groups}
	for _, st := range b.stores {
		if s.All || s.Has(st.ID) {
			out.Stores = append(out.Stores, st)
		}
	}
	b.taken = map[int64]bool{} // as the hand-down would take the stores' own goods over
	for i := range out.Items {
		it := &out.Items[i]
		it.Stores = []HQItemStore{}
		for j := range out.Stores {
			st := &out.Stores[j]
			ln := b.line(it, st, false)
			row := HQItemStore{BranchID: st.ID, Name: st.Name, Currency: st.Currency, In: b.inScope(it, st) && st.Currency == it.Currency,
				PlanName: ln.PlanName, PlanID: ln.after.PlanID, PctBP: ln.after.PctBP, RoundTo: ln.after.RoundTo, Fixed: ln.after.Fixed,
				PlanPrice: ln.PlanPrice, Price: ln.Price, Action: ln.Action}
			if cp := b.copies[[2]int64{it.ID, st.ID}]; cp != nil {
				c := cp.HQStoreCopy
				row.Now = &c
				if !cp.Archived && cp.LocalPrice != nil {
					it.Local++
				}
			}
			if ln.Action != "" && ln.Action != "currency" {
				it.Pending++
			}
			it.Stores = append(it.Stores, row)
		}
		if it.Pending > 0 {
			out.Pending++
		}
	}
	gone, err := archivedLines(ctx, a.DB, s.MerchantID, nil)
	if err != nil {
		return nil, err
	}
	if out.Scheduled, err = hqScheduled(ctx, a.DB, s.MerchantID); err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	for _, ln := range gone {
		if (s.All || s.Has(ln.BranchID)) && !seen[ln.ItemID] {
			seen[ln.ItemID] = true
			out.Pending++
		}
	}
	return out, nil
}

func (in *HQItemInput) clean() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return ErrValidation("name is required")
	}
	if in.Price < 0 || in.Price > 1_000_000_000_00 {
		return ErrValidation("price must not be negative")
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if len([]rune(in.Code)) > 12 || strings.ContainsAny(in.Code, " \t") {
		return ErrValidation("the code must be at most 12 characters without spaces")
	}
	in.ImageURL = strings.TrimSpace(in.ImageURL)
	if in.ImageURL != "" && !validImageRef(in.ImageURL) {
		return ErrValidation("image_url must be an https:// link or a picture uploaded here")
	}
	photos := []string{}
	for _, p := range in.Photos {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if !validImageRef(p) {
			return ErrValidation("a photo must be an https:// link or a picture uploaded here")
		}
		photos = append(photos, p)
	}
	if len(photos) > maxItemPhotos {
		return ErrValidation(fmt.Sprintf("at most %d more photos", maxItemPhotos))
	}
	in.Photos = photos
	if len([]rune(in.Details)) > maxItemDetails {
		return ErrValidation(fmt.Sprintf("the details must be at most %d characters", maxItemDetails))
	}
	if in.Groups == nil {
		in.Groups = []OptionGroupInput{}
	}
	for _, g := range in.Groups {
		if strings.TrimSpace(g.Name) == "" || len(g.Options) == 0 {
			return ErrValidation("every option group needs a name and at least one option")
		}
		if g.MinSelect < 0 || g.MaxSelect < 1 || g.MinSelect > g.MaxSelect || g.MinSelect > len(g.Options) {
			return ErrValidation("option group min/max selection is invalid")
		}
		for _, o := range g.Options {
			if strings.TrimSpace(o.Name) == "" || o.PriceDelta < 0 {
				return ErrValidation("every option needs a name and a non-negative price")
			}
		}
	}
	for gi := range in.Groups {
		for oi := range in.Groups[gi].Options {
			in.Groups[gi].Options[oi].SoldOut = false // sold out is the store's
		}
	}
	switch in.PriceRule {
	case "":
		in.PriceRule, in.RangeBP = "range", 1000
	case "locked", "free":
		in.RangeBP = 0
	case "range":
		if in.RangeBP < 1 || in.RangeBP > 9000 {
			return ErrValidation("the range is 0.01% to 90%")
		}
	default:
		return ErrValidation("price_rule is locked, range or free")
	}
	if in.Scope.Groups == nil {
		in.Scope.Groups = []int64{}
	}
	if in.Scope.Stores == nil {
		in.Scope.Stores = []int64{}
	}
	if in.Scope.All {
		in.Scope.Groups, in.Scope.Stores = []int64{}, []int64{}
	} else if len(in.Scope.Groups) == 0 && len(in.Scope.Stores) == 0 {
		return ErrValidation("pick the stores the good is for")
	}
	if in.PlanPrices != nil {
		for _, v := range *in.PlanPrices {
			if v < 0 {
				return ErrValidation("a plan's price must not be negative")
			}
		}
	}
	return nil
}

// HQSaveItem creates (id 0) or changes a head office good. The stores see the
// change only when the head office hands it down.
func (a *App) HQSaveItem(ctx context.Context, s *HQScope, by *User, id int64, in HQItemInput) (int64, error) {
	if !s.Can(PermHQItems) {
		return 0, errHQForbidden
	}
	if err := in.clean(); err != nil {
		return 0, err
	}
	if err := a.hqImageLinks(ctx, s.MerchantID, []*string{&in.ImageURL}, in.Photos); err != nil {
		return 0, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var err error
		id, err = saveHQItemTx(ctx, tx, s.MerchantID, by.ID, id, in, false)
		return err
	})
	return id, err
}

// saveHQItemTx writes a head office good (id 0: a new one) that clean has
// checked. back: a stopped good may be written, and is no longer stopped
// (going back to a version before, 退回上一版).
func saveHQItemTx(ctx context.Context, tx pgx.Tx, merchantID, byID, id int64, in HQItemInput, back bool) (int64, error) {
	groups, _ := json.Marshal(in.Groups)
	err := func() error {
		if err := cleanHQOptions(ctx, tx, merchantID, &in); err != nil {
			return err
		}
		if err := cleanHQStock(ctx, tx, merchantID, id, &in); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_categories WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
			in.CategoryID, merchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("category not found")
		}
		if in.Code != "" {
			var taken string
			err := tx.QueryRow(ctx, `SELECT name FROM hq_items WHERE merchant_id=$1 AND upper(code)=$2 AND id<>$3 AND NOT archived LIMIT 1`,
				merchantID, in.Code, id).Scan(&taken)
			if err == nil {
				return ErrD(http.StatusConflict, "CODE_TAKEN", "another good already has this code", map[string]any{"name": taken})
			} else if !isNoRows(err) {
				return err
			}
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM store_groups WHERE merchant_id=$1 AND id = ANY($2)`,
			merchantID, in.Scope.Groups).Scan(&n); err != nil {
			return err
		}
		if n != len(in.Scope.Groups) {
			return ErrValidation("a group is not this merchant's")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($2)`,
			merchantID, in.Scope.Stores).Scan(&n); err != nil {
			return err
		}
		if n != len(in.Scope.Stores) {
			return ErrValidation("a store is not this merchant's")
		}
		if id == 0 {
			cur, err := hqCurrency(ctx, tx, merchantID)
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `INSERT INTO hq_items (merchant_id, category_id, code, name, name_en, description, image_url, photos, details,
					needs_prep, dine_in_available, delivery_available, pickup_available, groups, currency, price, no_plan, price_rule, range_bp,
					must_sell, scope_all, sort, updated_by, template_ids, option_prices, stock)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26) RETURNING id`,
				merchantID, in.CategoryID, in.Code, in.Name, in.NameEn, in.Description, in.ImageURL, in.Photos, in.Details,
				in.NeedsPrep, in.DineInAvailable, in.DeliveryAvailable, in.PickupAvailable, groups, cur, in.Price, in.NoPlan, in.PriceRule,
				in.RangeBP, in.MustSell, in.Scope.All, in.Sort, byID, in.Templates, jsonOf(in.OptionPrices), jsonOf(in.Stock)).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE hq_items SET category_id=$3, code=$4, name=$5, name_en=$6, description=$7, image_url=$8,
					photos=$9, details=$10, needs_prep=$11, dine_in_available=$12, delivery_available=$13, pickup_available=$14, groups=$15,
					price=$16, no_plan=$17, price_rule=$18, range_bp=$19, must_sell=$20, scope_all=$21, sort=$22, updated_by=$23, changed_at=now(),
					template_ids=$25, option_prices=$26, stock=$27
				WHERE id=$1 AND merchant_id=$2 AND (NOT archived OR $24)`,
				id, merchantID, in.CategoryID, in.Code, in.Name, in.NameEn, in.Description, in.ImageURL, in.Photos, in.Details,
				in.NeedsPrep, in.DineInAvailable, in.DeliveryAvailable, in.PickupAvailable, groups, in.Price, in.NoPlan, in.PriceRule,
				in.RangeBP, in.MustSell, in.Scope.All, in.Sort, byID, back, in.Templates, jsonOf(in.OptionPrices), jsonOf(in.Stock))
			if err != nil {
				return err
			}
			if back {
				if _, err := tx.Exec(ctx, `UPDATE hq_items SET archived=false WHERE id=$1`, id); err != nil {
					return err
				}
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		// the good's own stock item (by the piece) is named as the good; made when it is first sold so
		if in.Stock.Mode == "count" && in.Stock.StockItemID == 0 {
			if _, err := ownHQStock(ctx, tx, merchantID, id, in.Name, byID); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE stock_items SET name=$2, updated_at=now() WHERE for_hq_item=$1 AND name <> $2`,
			id, clipRunes(in.Name, stockNameMax)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hq_item_scopes WHERE hq_item_id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hq_item_scopes (hq_item_id, group_id) SELECT $1, unnest($2::bigint[])`, id, in.Scope.Groups); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hq_item_scopes (hq_item_id, branch_id) SELECT $1, unnest($2::bigint[])`, id, in.Scope.Stores); err != nil {
			return err
		}
		if in.PlanPrices != nil {
			if _, err := tx.Exec(ctx, `DELETE FROM price_plan_items WHERE hq_item_id=$1`, id); err != nil {
				return err
			}
			for plan, price := range *in.PlanPrices {
				tag, err := tx.Exec(ctx, `INSERT INTO price_plan_items (plan_id, hq_item_id, price)
					SELECT id, $2, $3 FROM price_plans WHERE id=$1 AND merchant_id=$4`, plan, id, price, merchantID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return ErrValidation("a price plan is not this merchant's")
				}
			}
		}
		return hqLog(ctx, tx, merchantID, byID, "items.save", map[string]any{"id": id, "name": in.Name, "price": in.Price, "back": back})
	}()
	return id, err
}

// HQArchiveItem takes a good out of the head office's goods; the next
// hand-down takes the stores' copies off sale (they stay for the old orders).
func (a *App) HQArchiveItem(ctx context.Context, s *HQScope, by *User, id int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `UPDATE hq_items SET archived=true, changed_at=now(), updated_by=$3
			WHERE id=$1 AND merchant_id=$2 AND NOT archived RETURNING name`, id, s.MerchantID, by.ID).Scan(&name)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "items.archive", map[string]any{"id": id, "name": name})
	})
}

// HQCategoryInput is a category of the head office's goods.
type HQCategoryInput struct {
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Sort   int    `json:"sort"`
	// Archived takes an empty category away.
	Archived bool `json:"archived"`
}

func (a *App) HQSaveCategory(ctx context.Context, s *HQScope, by *User, id int64, in HQCategoryInput) (int64, error) {
	if !s.Can(PermHQItems) {
		return 0, errHQForbidden
	}
	in.Name = strings.TrimSpace(in.Name)
	// a new category always has a name, archived or not (review 5b80f72 B09-6)
	if in.Name == "" && (!in.Archived || id == 0) {
		return 0, ErrValidation("name is required")
	}
	saved := id
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO hq_categories (merchant_id, name, name_en, sort) VALUES ($1,$2,$3,$4) RETURNING id`,
				s.MerchantID, in.Name, in.NameEn, in.Sort).Scan(&saved); err != nil {
				return err
			}
			return hqLog(ctx, tx, s.MerchantID, by.ID, "items.category", map[string]any{"id": saved, "name": in.Name})
		}
		if in.Archived {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE category_id=$1 AND NOT archived`, id).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return Err(http.StatusConflict, "NOT_EMPTY", "move or delete the goods in this category first")
			}
			tag, err := tx.Exec(ctx, `UPDATE hq_categories SET archived=true WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
			return hqLog(ctx, tx, s.MerchantID, by.ID, "items.category", map[string]any{"id": id, "archived": true})
		}
		tag, err := tx.Exec(ctx, `UPDATE hq_categories SET name=$3, name_en=$4, sort=$5 WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
			id, s.MerchantID, in.Name, in.NameEn, in.Sort)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// the stores' copies of the category follow at once: only the name.
		// The stores hear of it and their other languages are done again; an
		// empty English name of the head office keeps a store's own one while
		// the name stays the same (review 5b80f72 B09-5).
		rows, err := tx.Query(ctx, `UPDATE menu_categories SET name=$2,
			name_en = CASE WHEN $3 <> '' THEN $3 WHEN name = $2 THEN name_en ELSE '' END
			WHERE hq_category_id=$1 RETURNING branch_id`, id, in.Name, in.NameEn)
		if err != nil {
			return err
		}
		branches, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		slices.Sort(branches)
		branches = slices.Compact(branches)
		for _, b := range branches {
			if err := branchChanged(ctx, tx, b); err != nil {
				return err
			}
			if err := queueTranslateTx(ctx, tx, b); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "items.category", map[string]any{"id": id, "name": in.Name, "stores": len(branches)})
	})
	if err != nil {
		return 0, err
	}
	return saved, nil
}

// HQItemsSettingsInput: whether the stores may add goods of their own (Q6).
type HQItemsSettingsInput struct {
	LocalItems bool `json:"local_items"`
}

func (a *App) HQSaveItemsSettings(ctx context.Context, s *HQScope, by *User, in HQItemsSettingsInput) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE merchants SET local_items=$2 WHERE id=$1`, s.MerchantID, in.LocalItems); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "items.local", map[string]any{"local_items": in.LocalItems})
	})
}

// ---- price plans (§7.4) ----

// HQPlanInput is a store group's price plan.
type HQPlanInput struct {
	GroupID int64 `json:"group_id"`
	PctBP   int64 `json:"pct_bp"`
	RoundTo int64 `json:"round_to"`
}

func (a *App) HQSavePlan(ctx context.Context, s *HQScope, by *User, id int64, in HQPlanInput) (int64, error) {
	if !s.Can(PermHQItems) {
		return 0, errHQForbidden
	}
	if in.PctBP < -9000 || in.PctBP > 100000 {
		return 0, ErrValidation("the percentage is −90% to +1000%")
	}
	if in.RoundTo == 0 {
		in.RoundTo = 1
	}
	if in.RoundTo < 1 || in.RoundTo > 100000 {
		return 0, ErrValidation("round_to is 1 to 100000 minor units")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_groups WHERE id=$1 AND merchant_id=$2)`, in.GroupID, s.MerchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("group not found")
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO price_plans (merchant_id, group_id, pct_bp, round_to, sort)
				VALUES ($1,$2,$3,$4,(SELECT COALESCE(max(sort), 0) + 1 FROM price_plans WHERE merchant_id=$1)) RETURNING id`,
				s.MerchantID, in.GroupID, in.PctBP, in.RoundTo).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE price_plans SET group_id=$3, pct_bp=$4, round_to=$5 WHERE id=$1 AND merchant_id=$2 RETURNING id`,
				id, s.MerchantID, in.GroupID, in.PctBP, in.RoundTo).Scan(&id)
		}
		if isNoRows(err) {
			return ErrNotFound
		} else if isUnique(err, "") {
			return Err(http.StatusConflict, "PLAN_TAKEN", "this group already has a price plan")
		} else if err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "plans.save", map[string]any{"id": id, "group_id": in.GroupID, "pct_bp": in.PctBP, "round_to": in.RoundTo})
	})
	return id, err
}

func (a *App) HQDeletePlan(ctx context.Context, s *HQScope, by *User, id int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM price_plans WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "plans.delete", map[string]any{"id": id})
	})
}

// HQSortPlans puts the plans in order: a store in two groups with plans
// takes the first.
func (a *App) HQSortPlans(ctx context.Context, s *HQScope, by *User, ids []int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM price_plans WHERE merchant_id=$1`, s.MerchantID).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return ErrValidation("list every plan once")
		}
		// a plan listed twice would leave another where it was (review 5b80f72 B09-13)
		seen := map[int64]bool{}
		for _, id := range ids {
			if seen[id] {
				return ErrValidation("list every plan once")
			}
			seen[id] = true
		}
		for i, id := range ids {
			tag, err := tx.Exec(ctx, `UPDATE price_plans SET sort=$3 WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID, i+1)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrValidation("list every plan once")
			}
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "plans.sort", map[string]any{"ids": ids})
	})
}

// ---- handing down (§7.2, §7.5) ----

// HQPublishPreview shows what a hand-down would do, store by store.
func (a *App) HQPublishPreview(ctx context.Context, s *HQScope, in HQPublishInput) (*HQPublishPlan, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	b, err := loadHQBook(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	return a.hqPlanWith(ctx, a.DB, b, s, in)
}

func (a *App) hqPlanWith(ctx context.Context, q Querier, b *hqBook, s *HQScope, in HQPublishInput) (*HQPublishPlan, error) {
	reach := func(id int64) bool { return s.All || s.Has(id) }
	p := b.plan(in, reach)
	gone, err := archivedLines(ctx, q, s.MerchantID, in.ItemIDs)
	if err != nil {
		return nil, err
	}
	items, stores := map[int64]bool{}, map[int64]bool{}
	for _, ln := range p.Lines {
		if ln.Action != "currency" {
			items[ln.ItemID], stores[ln.BranchID] = true, true
		}
	}
	for _, ln := range gone {
		if reach(ln.BranchID) {
			p.Lines = append(p.Lines, ln)
			items[ln.ItemID], stores[ln.BranchID] = true, true
		}
	}
	p.Items, p.Stores = len(items), len(stores)
	sort.SliceStable(p.Lines, func(i, j int) bool {
		if p.Lines[i].BranchID != p.Lines[j].BranchID {
			return p.Lines[i].BranchID < p.Lines[j].BranchID
		}
		return p.Lines[i].ItemID < p.Lines[j].ItemID
	})
	return p, nil
}

// storeCategory finds (or makes) the store's copy of a head office category.
func storeCategory(ctx context.Context, tx pgx.Tx, b *hqBook, branchID, hqCat int64, memo map[[2]int64]int64) (int64, error) {
	if id, ok := memo[[2]int64{branchID, hqCat}]; ok {
		return id, nil
	}
	c := b.category(hqCat)
	if c == nil {
		return 0, ErrValidation("category not found")
	}
	var id int64
	err := tx.QueryRow(ctx, `UPDATE menu_categories SET archived=false, name=$3, name_en=$4
		WHERE branch_id=$1 AND hq_category_id=$2 RETURNING id`, branchID, hqCat, c.Name, c.NameEn).Scan(&id)
	if isNoRows(err) {
		err = tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort, hq_category_id)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, branchID, c.Name, c.NameEn, c.Sort, hqCat).Scan(&id)
	}
	if err != nil {
		return 0, err
	}
	memo[[2]int64{branchID, hqCat}] = id
	return id, nil
}

// carrySoldOut keeps the store's options sold out across a hand-down, by
// group and option name.
func carrySoldOut(now, next []OptionGroupInput) []OptionGroupInput {
	out := make([]OptionGroupInput, len(next))
	for i, g := range next {
		g.Options = slices.Clone(g.Options)
		for j := range g.Options {
			for _, h := range now {
				if h.Name != g.Name {
					continue
				}
				for _, o := range h.Options {
					if o.Name == g.Options[j].Name && o.SoldOut {
						g.Options[j].SoldOut = true
					}
				}
			}
		}
		out[i] = g
	}
	return out
}

func applyHQLine(ctx context.Context, tx pgx.Tx, b *hqBook, ln *HQPublishLine, cats map[[2]int64]int64, publishID int64) error {
	var before, after any
	switch ln.Action {
	case "off":
		var price int64
		// 从门店删除: off the store's list; taken off sale by the head office
		// before or not, a copy back in scope later is on sale again
		if err := tx.QueryRow(ctx, `UPDATE menu_items SET archived=true, published=false,
				hq_off=false, hq_off_prev=NULL, hq_off_at=NULL, hq_off_by=NULL, updated_at=now()
			WHERE id=$1 AND branch_id=$2 RETURNING price`, ln.MenuItemID, ln.BranchID).Scan(&price); err != nil {
			return err
		}
		before = map[string]any{"price": price}
	case "add", "link", "update":
		it, a := ln.item, ln.after
		catID, err := storeCategory(ctx, tx, b, ln.BranchID, it.CategoryID, cats)
		if err != nil {
			return err
		}
		groups := it.Groups
		switch ln.Action {
		case "add":
			// a new copy is on sale at once, in the store's last place of its category
			if err := tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, description, image_url, price, published,
					sold_out, needs_prep, delivery_available, pickup_available, sort, photos, details, dine_in_available, code,
					hq_item_id, plan_price, local_price, price_rule, range_bp, must_sell)
				VALUES ($1,$2,$3,$4,$5,$6,$7,true,false,$8,$9,$10,
					(SELECT COALESCE(max(sort), 0) + 1 FROM menu_items WHERE category_id=$2),$11,$12,$13,$14,$15,$16,NULL,$17,$18,$19)
				RETURNING id`,
				ln.BranchID, catID, it.Name, it.NameEn, it.Description, it.ImageURL, a.Price, it.NeedsPrep, it.DeliveryAvailable,
				it.PickupAvailable, it.Photos, it.Details, it.DineInAvailable, it.Code, it.ID, a.PlanPrice, a.Rule, a.RangeBP, a.MustSell).
				Scan(&ln.MenuItemID); err != nil {
				return err
			}
		default:
			if ln.Action == "link" {
				before = map[string]any{"price": ln.link.price, "name": ln.link.name, "code": ln.link.code}
			} else {
				before = map[string]any{"price": ln.copy.Price, "plan_price": ln.copy.PlanPrice, "local_price": ln.copy.LocalPrice}
				groups = carrySoldOut(ln.copy.groups, it.Groups)
			}
			// a copy back in scope is on sale again; one the stores must sell is
			// on sale; one the head office took off sale at this store stays off
			// (docs/BULK_OFFSALE_DESIGN.md §6.3), must-sell or not
			tag, err := tx.Exec(ctx, `UPDATE menu_items SET category_id=$3, name=$4,
					name_en = CASE WHEN $5 <> '' THEN $5 WHEN name = $4 THEN name_en ELSE '' END, description=$6, image_url=$7,
					price=$8, needs_prep=$9, delivery_available=$10, pickup_available=$11, photos=$12, details=$13, dine_in_available=$14,
					code=$15, hq_item_id=$16, plan_price=$17, local_price=$18, price_rule=$19, range_bp=$20, must_sell=$21,
					published = NOT hq_off AND (published OR archived OR $21 OR $22), archived=false, updated_at=now()
				WHERE id=$1 AND branch_id=$2`,
				ln.MenuItemID, ln.BranchID, catID, it.Name, it.NameEn, it.Description, it.ImageURL, a.Price, it.NeedsPrep,
				it.DeliveryAvailable, it.PickupAvailable, it.Photos, it.Details, it.DineInAvailable, it.Code, it.ID, a.PlanPrice, a.Local,
				a.Rule, a.RangeBP, a.MustSell, ln.Action == "link")
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrInvalidState("a store's good changed while handing down; please try again")
			}
		}
		if ln.Action != "update" || !sameGroups(ln.copy.groups, it.Groups) {
			if err := writeGroups(ctx, tx, ln.MenuItemID, groups); err != nil {
				return err
			}
		}
		if err := applyOptions(ctx, tx, b, ln); err != nil {
			return err
		}
		if err := applyStock(ctx, tx, b, ln); err != nil {
			return err
		}
		if err := syncItemTemplates(ctx, tx, ln.MenuItemID); err != nil {
			return err
		}
		if err := renameItemStock(ctx, tx, ln.MenuItemID, it.Name); err != nil {
			return err
		}
		after = a
	}
	_, err := tx.Exec(ctx, `INSERT INTO hq_publish_lines (publish_id, branch_id, hq_item_id, menu_item_id, action, before, after)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, publishID, ln.BranchID, ln.ItemID, ln.MenuItemID, ln.Action, jsonOrNil(before), jsonOrNil(after))
	return err
}

func jsonOrNil(v any) []byte {
	if v == nil {
		return nil
	}
	b, _ := json.Marshal(v)
	return b
}

// HQMediaStore is the store the head office's pictures are kept with: its
// first store that is still there.
func (a *App) HQMediaStore(ctx context.Context, merchantID int64) (int64, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id LIMIT 1`, merchantID).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}
