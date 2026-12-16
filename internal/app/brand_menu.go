package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// Brand menus (docs/MULTI_BRAND_DESIGN.md §5). The store's dishes are one
// list, the kitchen's: options, toppings, notes, stations, stock and sold-out
// all stay on the dish. A brand with its own menu picks dishes from that list
// into its own categories and may give each its own name, picture and price.
// The brand price is only what a line starts from: the order keeps it in its
// own snapshot (order_items.unit_price) like any price, so the pricing engine
// does not change.

// BrandCategory is a category of a brand's own menu.
type BrandCategory struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Sort   int    `json:"sort"`
	// HQ: an outlet's category the head office handed down (locked)
	HQ bool `json:"hq,omitempty"`
}

// BrandItem is a dish on a brand's own menu; empty name, picture and a nil
// price mean the dish's own.
type BrandItem struct {
	ItemID     int64  `json:"item_id"`
	CategoryID *int64 `json:"category_id"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	ImageURL   string `json:"image_url"`
	Price      *int64 `json:"price"`
	Published  bool   `json:"published"`
	Sort       int    `json:"sort"`
	// HQ: a row the head office handed down (locked); HQPrice the head
	// office's brand price its price was worked out from (LS13)
	HQ      bool   `json:"hq,omitempty"`
	HQPrice *int64 `json:"hq_price,omitempty"`
}

// BrandMenu is a brand's own menu as the back office edits it.
type BrandMenu struct {
	BrandID    int64           `json:"brand_id"`
	OwnMenu    bool            `json:"own_menu"`
	Categories []BrandCategory `json:"categories"`
	Items      []BrandItem     `json:"items"`
	// HQ: the head office writes this outlet's menu (§8.2); OutletLocal: the
	// store may add its own goods to it; PublishedAt: when it last handed it down
	HQ          bool       `json:"hq"`
	OutletLocal bool       `json:"outlet_local"`
	PublishedAt *time.Time `json:"published_at"`
}

func loadBrandMenu(ctx context.Context, q Querier, brandID int64) (*BrandMenu, error) {
	m := &BrandMenu{BrandID: brandID, Categories: []BrandCategory{}, Items: []BrandItem{}}
	if err := q.QueryRow(ctx, `SELECT own_menu FROM brands WHERE id=$1`, brandID).Scan(&m.OwnMenu); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT id, name, name_en, sort, hq_category_id IS NOT NULL FROM brand_categories WHERE brand_id=$1 ORDER BY sort, id`, brandID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c BrandCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.NameEn, &c.Sort, &c.HQ); err != nil {
			rows.Close()
			return nil, err
		}
		m.Categories = append(m.Categories, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT bi.item_id, bi.category_id, bi.name, bi.name_en, bi.image_url, bi.price, bi.published, bi.sort,
			bi.hq, bi.hq_price
		FROM brand_items bi JOIN menu_items i ON i.id = bi.item_id
		WHERE bi.brand_id=$1 AND NOT i.archived ORDER BY bi.sort, bi.item_id`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it BrandItem
		if err := rows.Scan(&it.ItemID, &it.CategoryID, &it.Name, &it.NameEn, &it.ImageURL, &it.Price, &it.Published, &it.Sort,
			&it.HQ, &it.HQPrice); err != nil {
			return nil, err
		}
		m.Items = append(m.Items, it)
	}
	return m, rows.Err()
}

// GetBrandMenu is a brand's own menu for the back office.
func (a *App) GetBrandMenu(ctx context.Context, branchID, brandID int64) (*BrandMenu, error) {
	if _, err := loadBrand(ctx, a.DB, branchID, brandID); err != nil {
		return nil, err
	}
	return backOfficeBrandMenu(ctx, a.DB, brandID)
}

// backOfficeBrandMenu is loadBrandMenu with what the head office says of it.
func backOfficeBrandMenu(ctx context.Context, q Querier, brandID int64) (*BrandMenu, error) {
	m, err := loadBrandMenu(ctx, q, brandID)
	if err != nil {
		return nil, err
	}
	if m.HQ, m.OutletLocal, m.PublishedAt, err = outletMenuHQ(ctx, q, brandID); err != nil {
		return nil, err
	}
	return m, nil
}

// BrandMenuInput replaces a brand's own menu. Categories are matched to
// items by Key (a new category has none yet).
type BrandMenuInput struct {
	OwnMenu    bool `json:"own_menu"`
	Categories []struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		NameEn string `json:"name_en"`
	} `json:"categories"`
	Items []struct {
		ItemID      int64  `json:"item_id"`
		CategoryKey string `json:"category_key"`
		Name        string `json:"name"`
		NameEn      string `json:"name_en"`
		ImageURL    string `json:"image_url"`
		Price       *int64 `json:"price"`
		Published   bool   `json:"published"`
	} `json:"items"`
}

// SaveBrandMenu replaces a brand's own menu: its categories, in order, and
// its dishes, in order.
func (a *App) SaveBrandMenu(ctx context.Context, branchID, brandID int64, actor Actor, in BrandMenuInput) (*BrandMenu, error) {
	if len(in.Categories) > 100 || len(in.Items) > 2000 {
		return nil, ErrValidation("too many categories or dishes")
	}
	keys := map[string]bool{}
	for i := range in.Categories {
		c := &in.Categories[i]
		c.Name, c.NameEn = strings.TrimSpace(c.Name), strings.TrimSpace(c.NameEn)
		if c.Name == "" || len([]rune(c.Name)) > 40 || len(c.NameEn) > 80 {
			return nil, ErrValidation("a category needs a name of up to 40 characters")
		}
		if c.Key == "" || keys[c.Key] {
			return nil, ErrValidation("each category needs its own key")
		}
		keys[c.Key] = true
	}
	seen := map[int64]bool{}
	for i := range in.Items {
		it := &in.Items[i]
		it.Name, it.NameEn, it.ImageURL = strings.TrimSpace(it.Name), strings.TrimSpace(it.NameEn), strings.TrimSpace(it.ImageURL)
		if seen[it.ItemID] {
			return nil, ErrValidation("a dish is on the menu twice")
		}
		seen[it.ItemID] = true
		if len([]rune(it.Name)) > 80 || len(it.NameEn) > 160 || len(it.ImageURL) > 500 {
			return nil, ErrValidation("dish name or picture too long")
		}
		if it.ImageURL != "" && !validImageRef(it.ImageURL) {
			return nil, ErrValidation("picture must be an uploaded image or an https link")
		}
		if it.Price != nil && (*it.Price < 0 || *it.Price > 100_000_000) {
			return nil, ErrValidation("price out of range")
		}
		if it.CategoryKey != "" && !keys[it.CategoryKey] {
			return nil, ErrValidation("unknown category")
		}
	}
	pics := make([]*string, len(in.Items))
	for i := range in.Items {
		pics[i] = &in.Items[i].ImageURL
	}
	if err := a.keepImageLinks(ctx, branchID, pics); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND id=$2 FOR UPDATE`, branchID, brandID); err != nil {
			return err
		}
		if _, err := loadBrand(ctx, tx, branchID, brandID); err != nil {
			return err
		}
		ids := make([]int64, 0, len(in.Items))
		for _, it := range in.Items {
			ids = append(ids, it.ItemID)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE branch_id=$1 AND id = ANY($2) AND NOT archived`,
			branchID, ids).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return Err(http.StatusUnprocessableEntity, "ITEM_UNKNOWN", "a dish is not on the store's menu")
		}
		if hq, local, _, err := outletMenuHQ(ctx, tx, brandID); err != nil {
			return err
		} else if hq {
			return saveOutletOwnRows(ctx, tx, branchID, brandID, actor, in, local)
		}
		if in.OwnMenu && len(ids) == 0 {
			return Err(http.StatusUnprocessableEntity, "BRAND_MENU_EMPTY", "pick at least one dish")
		}
		prices := map[int64]int64{}
		for _, it := range in.Items {
			if it.Price != nil {
				prices[it.ItemID] = *it.Price
			}
		}
		if err := brandPricesAllowed(ctx, tx, branchID, prices); err != nil {
			return err
		}
		catsBefore, err := brandCategoryNames(ctx, tx, brandID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM brand_items WHERE brand_id=$1`, brandID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM brand_categories WHERE brand_id=$1`, brandID); err != nil {
			return err
		}
		catID := map[string]int64{}
		for i, c := range in.Categories {
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO brand_categories (brand_id, name, name_en, sort) VALUES ($1,$2,$3,$4) RETURNING id`,
				brandID, c.Name, c.NameEn, i).Scan(&id); err != nil {
				return err
			}
			catID[c.Key] = id
		}
		for i, it := range in.Items {
			var cat *int64
			if id, ok := catID[it.CategoryKey]; ok {
				cat = &id
			}
			if _, err := tx.Exec(ctx, `INSERT INTO brand_items (brand_id, item_id, category_id, name, name_en, image_url, price, published, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, brandID, it.ItemID, cat, it.Name, it.NameEn, it.ImageURL, it.Price, it.Published, i); err != nil {
				return err
			}
		}
		if err := carryBrandTranslations(ctx, tx, brandID, catsBefore); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE brands SET own_menu=$2 WHERE id=$1`, brandID, in.OwnMenu); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "brand.menu", map[string]any{"brand_id": brandID, "own_menu": in.OwnMenu,
			"categories": len(in.Categories), "items": len(in.Items)})
	})
	if err != nil {
		return nil, wrap("save brand menu", err)
	}
	return backOfficeBrandMenu(ctx, a.DB, brandID)
}

// brandPriceOK says whether a store may sell a head office good under a
// brand at price: the good's plan price, or a price the head office lets the
// store charge for it (LS1's rule for the store's own price: locked, none
// other; range, within it; free, any). Rule LS13 of docs/PRICING_CHECK.md
// §2.2h (review 5b80f72 B10-4, brian: 品牌价也守总部的锁价和浮动范围).
func brandPriceOK(rule string, plan, rangeBP, price int64) bool {
	return price == plan || pricing.LocalPriceOK(rule, plan, rangeBP, price)
}

// brandPricesAllowed holds the brand prices a store writes (by the store's
// good) to brandPriceOK for the goods that are the head office's.
func brandPricesAllowed(ctx context.Context, q Querier, branchID int64, prices map[int64]int64) error {
	if len(prices) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(prices))
	for id := range prices {
		ids = append(ids, id)
	}
	var bad error
	err := rowsEach(ctx, q, `SELECT id, name, plan_price, price_rule, range_bp::bigint FROM menu_items
		WHERE branch_id=$1 AND id = ANY($2) AND hq_item_id IS NOT NULL ORDER BY id`, []any{branchID, ids}, func(r pgx.Rows) error {
		var id, plan, rangeBP int64
		var name, rule string
		if err := r.Scan(&id, &name, &plan, &rule, &rangeBP); err != nil {
			return err
		}
		if bad != nil || brandPriceOK(rule, plan, rangeBP, prices[id]) {
			return nil
		}
		if rule == "range" {
			low, high := pricing.PriceRange(plan, rangeBP)
			bad = ErrD(http.StatusConflict, "HQ_PRICE_RANGE", "the brand price of "+name+" is outside what the head office allows",
				map[string]any{"low": low, "high": high, "item_id": id, "item": name})
		} else {
			bad = ErrD(http.StatusConflict, "HQ_PRICE_LOCKED", "the head office does not let the stores change the price of "+name,
				map[string]any{"item_id": id, "item": name})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return bad
}

// dropBrandPrices takes away the brand prices these stores wrote for head
// office goods that a hand-down no longer allows (the rule, the range or the
// plan price changed): the good sells at the store's price under that brand
// again, as the store's own price of the good goes back (Q9, LS13).
func dropBrandPrices(ctx context.Context, tx pgx.Tx, stores []int64) error {
	if len(stores) == 0 {
		return nil
	}
	var gone [][2]int64
	if err := rowsEach(ctx, tx, `SELECT bi.brand_id, bi.item_id, bi.price, i.plan_price, i.price_rule, i.range_bp::bigint
		FROM brand_items bi JOIN menu_items i ON i.id = bi.item_id
		WHERE i.branch_id = ANY($1) AND i.hq_item_id IS NOT NULL AND NOT bi.hq AND bi.price IS NOT NULL
		ORDER BY bi.brand_id, bi.item_id`, []any{stores}, func(r pgx.Rows) error {
		var brand, item, price, plan, rangeBP int64
		var rule string
		if err := r.Scan(&brand, &item, &price, &plan, &rule, &rangeBP); err != nil {
			return err
		}
		if !brandPriceOK(rule, plan, rangeBP, price) {
			gone = append(gone, [2]int64{brand, item})
		}
		return nil
	}); err != nil {
		return err
	}
	for _, g := range gone {
		if _, err := tx.Exec(ctx, `UPDATE brand_items SET price=NULL WHERE brand_id=$1 AND item_id=$2`, g[0], g[1]); err != nil {
			return err
		}
	}
	return nil
}

// saveOutletOwnRows saves the store's part of an outlet's menu the head
// office writes (§8.2, §24.12): the head office's categories and rows stay
// as they are (whatever the page sends for them); the store's own goods
// (never a head office good) and categories are written anew after them, as
// long as the head office lets the outlets add their own.
func saveOutletOwnRows(ctx context.Context, tx pgx.Tx, branchID, brandID int64, actor Actor, in BrandMenuInput, local bool) error {
	hqRows := map[int64]bool{}
	hqCats := map[string]int64{}
	if err := rowsEach(ctx, tx, `SELECT item_id FROM brand_items WHERE brand_id=$1 AND hq`, []any{brandID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		hqRows[id] = true
		return nil
	}); err != nil {
		return err
	}
	if err := rowsEach(ctx, tx, `SELECT id FROM brand_categories WHERE brand_id=$1 AND hq_category_id IS NOT NULL`, []any{brandID},
		func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			hqCats[fmt.Sprintf("c%d", id)] = id
			return nil
		}); err != nil {
		return err
	}
	own := in.Items[:0:0]
	for _, it := range in.Items {
		if !hqRows[it.ItemID] {
			own = append(own, it)
		}
	}
	ids := make([]int64, 0, len(own))
	for _, it := range own {
		ids = append(ids, it.ItemID)
	}
	var hqGoods int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE branch_id=$1 AND id = ANY($2) AND hq_item_id IS NOT NULL`,
		branchID, ids).Scan(&hqGoods); err != nil {
		return err
	}
	if hqGoods > 0 {
		return Err(http.StatusConflict, "HQ_BRAND_MENU", "the head office puts its goods on this brand's menu")
	}
	ownCats := in.Categories[:0:0]
	for _, c := range in.Categories {
		if _, ok := hqCats[c.Key]; !ok {
			ownCats = append(ownCats, c)
		}
	}
	if !local && (len(own) > 0 || len(ownCats) > 0) {
		return Err(http.StatusConflict, "HQ_BRAND_MENU", "the head office lets this brand's outlets sell only its menu")
	}
	catsBefore, err := brandCategoryNames(ctx, tx, brandID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM brand_items WHERE brand_id=$1 AND NOT hq`, brandID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM brand_categories WHERE brand_id=$1 AND hq_category_id IS NULL`, brandID); err != nil {
		return err
	}
	catID := map[string]int64{}
	for k, id := range hqCats {
		catID[k] = id
	}
	for i, c := range ownCats {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO brand_categories (brand_id, name, name_en, sort) VALUES ($1,$2,$3,$4) RETURNING id`,
			brandID, c.Name, c.NameEn, len(hqCats)+1+i).Scan(&id); err != nil {
			return err
		}
		catID[c.Key] = id
	}
	for i, it := range own {
		var cat *int64
		if id, ok := catID[it.CategoryKey]; ok {
			cat = &id
		}
		if _, err := tx.Exec(ctx, `INSERT INTO brand_items (brand_id, item_id, category_id, name, name_en, image_url, price, published, sort)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, brandID, it.ItemID, cat, it.Name, it.NameEn, it.ImageURL, it.Price, it.Published,
			len(hqRows)+1+i); err != nil {
			return err
		}
	}
	if err := carryBrandTranslations(ctx, tx, brandID, catsBefore); err != nil {
		return err
	}
	return audit(ctx, tx, branchID, 0, actor, "brand.menu", map[string]any{"brand_id": brandID, "hq": true,
		"categories": len(ownCats), "items": len(own)})
}

// brandItems is the store's dishes as the brand sells them: all of them as
// they are when the brand has no menu of its own, else the ones it picked
// (published ones only when publishedOnly), under its names and prices.
func brandItems(ctx context.Context, q Querier, branchID int64, brand *Brand, publishedOnly bool) ([]*Item, map[int64]*int64, error) {
	items, err := loadItems(ctx, q, branchID, publishedOnly)
	if err != nil || brand == nil || !brand.OwnMenu {
		return items, nil, err
	}
	m, err := loadBrandMenu(ctx, q, brand.ID)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]*Item, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	out := make([]*Item, 0, len(m.Items))
	cats := map[int64]*int64{}
	for _, bi := range m.Items {
		it, ok := byID[bi.ItemID]
		if !ok || (publishedOnly && !bi.Published) {
			continue
		}
		if bi.Name != "" && bi.Name != it.Name {
			it.BaseName = it.Name
			it.brandKey = brandItemKey(brand.ID, it.ID)
			it.Name, it.NameEn = bi.Name, bi.NameEn
			// the store's translations are of the store's name
			it.NameTr = ""
		} else if bi.NameEn != "" {
			it.NameEn = bi.NameEn
		}
		if bi.ImageURL != "" {
			it.ImageURL = bi.ImageURL
		}
		if bi.Price != nil {
			it.Price = *bi.Price
		}
		it.Published = it.Published && bi.Published
		it.Sort = bi.Sort
		cats[it.ID] = bi.CategoryID
		out = append(out, it)
	}
	return out, cats, nil
}

// brandMenuCategories is the menu a brand shows: the store's own when the
// brand has none, else the brand's categories, then "More" for dishes it put
// in none.
func brandMenuCategories(ctx context.Context, q Querier, branchID int64, brand *Brand, publishedOnly bool) ([]Category, error) {
	if brand == nil || !brand.OwnMenu {
		return loadMenu(ctx, q, branchID, publishedOnly)
	}
	items, catOf, err := brandItems(ctx, q, branchID, brand, publishedOnly)
	if err != nil {
		return nil, err
	}
	m, err := loadBrandMenu(ctx, q, brand.ID)
	if err != nil {
		return nil, err
	}
	cats := make([]Category, 0, len(m.Categories)+1)
	idx := map[int64]int{}
	for _, c := range m.Categories {
		idx[c.ID] = len(cats)
		cats = append(cats, Category{ID: c.ID, Name: c.Name, NameEn: c.NameEn, Sort: c.Sort, Items: []Item{}, brand: true})
	}
	more := -1
	for _, it := range items {
		if c := catOf[it.ID]; c != nil {
			if i, ok := idx[*c]; ok {
				cats[i].Items = append(cats[i].Items, *it)
				continue
			}
		}
		if more < 0 {
			more = len(cats)
			cats = append(cats, Category{ID: -1, Name: "其他", NameEn: "More", Sort: len(cats), Items: []Item{}, brand: true})
		}
		cats[more].Items = append(cats[more].Items, *it)
	}
	return cats, nil
}

// brandOfOrder is the brand an order was placed under.
func brandOfOrder(ctx context.Context, q Querier, orderID int64) (*Brand, error) {
	return scanBrand(q.QueryRow(ctx, `SELECT `+brandCols+` FROM brands WHERE id = (SELECT brand_id FROM orders WHERE id=$1)`, orderID))
}
