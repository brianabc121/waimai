package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// The head office's brand menus (docs/CHAIN_DESIGN.md §8.2, §24.12, rule
// LS13 of docs/PRICING_CHECK.md §2.2h). A store's brand menu picks the
// store's goods and gives them the brand's names and prices (brand_menu.go);
// for a head office brand the head office may write it once for every
// outlet: head office goods, the brand's names, pictures and prices. Handing
// it down writes each outlet's brand menu from the store's copies of those
// goods, the rows locked at the store. A brand price goes through the price
// plan the store's copy of the good was last handed down with (its
// percentage and rounding, LS1), never a price the plan writes for the good:
// that is the store's price, not the brand's. A good with no brand price
// sells at the store's price. Orders keep their snapshots (LS7).

// HQBrandItem is a head office good on a brand's menu; empty name, picture
// and a nil price mean the good's own (the price: each store's).
type HQBrandItem struct {
	HQItemID   int64  `json:"hq_item_id"`
	CategoryID *int64 `json:"category_id"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	ImageURL   string `json:"image_url"`
	Price      *int64 `json:"price"`
	Published  bool   `json:"published"`
}

// brandMenuLive is a head office brand's menu: the draft the page edits, or
// what was last handed down (chain_brands.menu_live).
type brandMenuLive struct {
	OwnMenu     bool            `json:"own_menu"`
	OutletLocal bool            `json:"outlet_local"`
	Categories  []BrandCategory `json:"categories"`
	Items       []HQBrandItem   `json:"items"`
}

func (m *brandMenuLive) same(o *brandMenuLive) bool {
	if m == nil || o == nil {
		return m == o
	}
	a, _ := json.Marshal(m)
	b, _ := json.Marshal(o)
	return string(a) == string(b)
}

// HQBrandGood is a head office good the brand menu page offers.
type HQBrandGood struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Category string `json:"category"`
	ImageURL string `json:"image_url"`
	Price    int64  `json:"price"`
	NoPlan   bool   `json:"no_plan"`
	// Published: handed down at least once (only then do stores have it)
	Published bool `json:"published"`
}

// HQBrandMenu is a head office brand's menu as its page edits it.
type HQBrandMenu struct {
	ChainBrandID int64           `json:"chain_brand_id"`
	Brand        string          `json:"brand"`
	OwnMenu      bool            `json:"own_menu"`
	OutletLocal  bool            `json:"outlet_local"`
	Categories   []BrandCategory `json:"categories"`
	Items        []HQBrandItem   `json:"items"`
	ChangedAt    *time.Time      `json:"changed_at"`
	PublishedAt  *time.Time      `json:"published_at"`
	// Unpublished: the draft is not what the outlets have.
	Unpublished bool          `json:"unpublished"`
	Currency    string        `json:"currency"`
	Goods       []HQBrandGood `json:"goods"`
	Outlets     []ChainOutlet `json:"outlets"`
}

var errHQBrandMenu = Err(http.StatusConflict, "HQ_BRAND_MENU", "the head office writes this brand's menu")

// loadBrandDraft reads a head office brand's draft menu; goods the head
// office has switched off are not on it.
func loadBrandDraft(ctx context.Context, q Querier, chainID int64) (*brandMenuLive, error) {
	m := &brandMenuLive{Categories: []BrandCategory{}, Items: []HQBrandItem{}}
	if err := q.QueryRow(ctx, `SELECT own_menu, outlet_local FROM chain_brands WHERE id=$1`, chainID).
		Scan(&m.OwnMenu, &m.OutletLocal); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT id, name, name_en, sort FROM hq_brand_categories WHERE chain_brand_id=$1 ORDER BY sort, id`,
		[]any{chainID}, func(r pgx.Rows) error {
			var c BrandCategory
			if err := r.Scan(&c.ID, &c.Name, &c.NameEn, &c.Sort); err != nil {
				return err
			}
			m.Categories = append(m.Categories, c)
			return nil
		}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, q, `SELECT bi.hq_item_id, bi.category_id, bi.name, bi.name_en, bi.image_url, bi.price, bi.published
		FROM hq_brand_items bi JOIN hq_items i ON i.id = bi.hq_item_id
		WHERE bi.chain_brand_id=$1 AND NOT i.archived ORDER BY bi.sort, bi.hq_item_id`, []any{chainID}, func(r pgx.Rows) error {
		var it HQBrandItem
		if err := r.Scan(&it.HQItemID, &it.CategoryID, &it.Name, &it.NameEn, &it.ImageURL, &it.Price, &it.Published); err != nil {
			return err
		}
		m.Items = append(m.Items, it)
		return nil
	})
	return m, err
}

// liveBrandMenu is what a head office brand last handed down (nil: never).
func liveBrandMenu(ctx context.Context, q Querier, chainID int64) (*brandMenuLive, error) {
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT menu_live FROM chain_brands WHERE id=$1`, chainID).Scan(&raw); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if raw == nil {
		return nil, nil
	}
	var m brandMenuLive
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// unpublished says whether handing the draft down would change anything the
// outlets were given.
func unpublished(draft, live *brandMenuLive) bool {
	if live == nil {
		return draft.OwnMenu
	}
	return !draft.same(live)
}

// HQBrandMenuOf reads a head office brand's menu for its page.
func (a *App) HQBrandMenuOf(ctx context.Context, s *HQScope, chainID int64) (*HQBrandMenu, error) {
	if !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	c, err := loadChainBrand(ctx, a.DB, s.MerchantID, chainID, false)
	if err != nil {
		return nil, err
	}
	draft, err := loadBrandDraft(ctx, a.DB, chainID)
	if err != nil {
		return nil, err
	}
	live, err := liveBrandMenu(ctx, a.DB, chainID)
	if err != nil {
		return nil, err
	}
	out := &HQBrandMenu{ChainBrandID: chainID, Brand: c.Name, OwnMenu: draft.OwnMenu, OutletLocal: draft.OutletLocal,
		Categories: draft.Categories, Items: draft.Items, Unpublished: unpublished(draft, live), Goods: []HQBrandGood{}}
	if err := a.DB.QueryRow(ctx, `SELECT menu_changed_at, menu_published_at FROM chain_brands WHERE id=$1`, chainID).
		Scan(&out.ChangedAt, &out.PublishedAt); err != nil {
		return nil, err
	}
	if out.Currency, err = hqCurrency(ctx, a.DB, s.MerchantID); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT i.id, i.code, i.name, i.name_en, c.name, i.image_url, i.price, i.no_plan, i.published_at IS NOT NULL
		FROM hq_items i JOIN hq_categories c ON c.id = i.category_id
		WHERE i.merchant_id=$1 AND NOT i.archived ORDER BY c.sort, c.id, i.sort, i.id`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var g HQBrandGood
		if err := r.Scan(&g.ID, &g.Code, &g.Name, &g.NameEn, &g.Category, &g.ImageURL, &g.Price, &g.NoPlan, &g.Published); err != nil {
			return err
		}
		out.Goods = append(out.Goods, g)
		return nil
	}); err != nil {
		return nil, err
	}
	if out.Outlets, err = brandOutlets(ctx, a.DB, chainID); err != nil {
		return nil, err
	}
	return out, nil
}

// brandOutlets lists a head office brand's outlets, store by store.
func brandOutlets(ctx context.Context, q Querier, chainID int64) ([]ChainOutlet, error) {
	out := []ChainOutlet{}
	err := rowsEach(ctx, q, `SELECT br.id, br.branch_id, b.name, br.name, br.is_main, br.delivery, br.status
		FROM brands br JOIN branches b ON b.id = br.branch_id
		WHERE br.chain_brand_id=$1 AND b.deleted_at IS NULL ORDER BY b.id`, []any{chainID}, func(r pgx.Rows) error {
		var o ChainOutlet
		if err := r.Scan(&o.BrandID, &o.BranchID, &o.StoreName, &o.Name, &o.IsMain, &o.Delivery, &o.Status); err != nil {
			return err
		}
		o.Platforms = []string{}
		out = append(out, o)
		return nil
	})
	return out, err
}

// HQBrandMenuInput replaces a head office brand's draft menu. A category
// already saved keeps its key "c<id>"; a new one has a key of its own.
type HQBrandMenuInput struct {
	OwnMenu     bool `json:"own_menu"`
	OutletLocal bool `json:"outlet_local"`
	Categories  []struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		NameEn string `json:"name_en"`
	} `json:"categories"`
	Items []struct {
		HQItemID    int64  `json:"hq_item_id"`
		CategoryKey string `json:"category_key"`
		Name        string `json:"name"`
		NameEn      string `json:"name_en"`
		ImageURL    string `json:"image_url"`
		Price       *int64 `json:"price"`
		Published   bool   `json:"published"`
	} `json:"items"`
}

func (in *HQBrandMenuInput) clean() error {
	if len(in.Categories) > 100 || len(in.Items) > 2000 {
		return ErrValidation("too many categories or goods")
	}
	keys := map[string]bool{}
	for i := range in.Categories {
		c := &in.Categories[i]
		c.Name, c.NameEn = strings.TrimSpace(c.Name), strings.TrimSpace(c.NameEn)
		if c.Name == "" || len([]rune(c.Name)) > 40 || len(c.NameEn) > 80 {
			return ErrValidation("a category needs a name of up to 40 characters")
		}
		if c.Key == "" || keys[c.Key] {
			return ErrValidation("each category needs its own key")
		}
		keys[c.Key] = true
	}
	seen := map[int64]bool{}
	for i := range in.Items {
		it := &in.Items[i]
		it.Name, it.NameEn, it.ImageURL = strings.TrimSpace(it.Name), strings.TrimSpace(it.NameEn), strings.TrimSpace(it.ImageURL)
		if seen[it.HQItemID] {
			return ErrValidation("a good is on the menu twice")
		}
		seen[it.HQItemID] = true
		if len([]rune(it.Name)) > 80 || len(it.NameEn) > 160 || len(it.ImageURL) > 500 {
			return ErrValidation("name or picture too long")
		}
		// a picture as a head office good's must be (review 5b80f72 B09-14)
		if it.ImageURL != "" && !validImageRef(it.ImageURL) {
			return ErrValidation("picture must be an uploaded image or an https link")
		}
		if it.Price != nil && (*it.Price < 0 || *it.Price > 100_000_000) {
			return ErrValidation("price out of range")
		}
		if it.CategoryKey != "" && !keys[it.CategoryKey] {
			return ErrValidation("unknown category")
		}
	}
	if in.OwnMenu && len(in.Items) == 0 {
		return Err(http.StatusUnprocessableEntity, "BRAND_MENU_EMPTY", "pick at least one good")
	}
	return nil
}

// HQSaveBrandMenu saves a head office brand's draft menu: nothing reaches
// the outlets until it is handed down.
func (a *App) HQSaveBrandMenu(ctx context.Context, s *HQScope, chainID int64, in HQBrandMenuInput) (*HQBrandMenu, error) {
	if s.ReadOnly || !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	if err := in.clean(); err != nil {
		return nil, err
	}
	pics := make([]*string, len(in.Items))
	for i := range in.Items {
		pics[i] = &in.Items[i].ImageURL
	}
	if err := a.hqImageLinks(ctx, s.MerchantID, pics); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := loadChainBrand(ctx, tx, s.MerchantID, chainID, true); err != nil {
			return err
		}
		ids := make([]int64, 0, len(in.Items))
		for _, it := range in.Items {
			ids = append(ids, it.HQItemID)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE merchant_id=$1 AND id = ANY($2) AND NOT archived`,
			s.MerchantID, ids).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return Err(http.StatusUnprocessableEntity, "ITEM_UNKNOWN", "a good is not in the head office's goods")
		}
		// categories: the ones kept are updated in place (the outlets' copies follow them)
		have := map[int64]bool{}
		if err := rowsEach(ctx, tx, `SELECT id FROM hq_brand_categories WHERE chain_brand_id=$1`, []any{chainID}, func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			have[id] = true
			return nil
		}); err != nil {
			return err
		}
		catID := map[string]int64{}
		kept := []int64{}
		for i, c := range in.Categories {
			if id, err := strconv.ParseInt(strings.TrimPrefix(c.Key, "c"), 10, 64); err == nil && strings.HasPrefix(c.Key, "c") && have[id] {
				if _, err := tx.Exec(ctx, `UPDATE hq_brand_categories SET name=$2, name_en=$3, sort=$4 WHERE id=$1`,
					id, c.Name, c.NameEn, i); err != nil {
					return err
				}
				catID[c.Key] = id
				kept = append(kept, id)
				continue
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO hq_brand_categories (chain_brand_id, name, name_en, sort) VALUES ($1,$2,$3,$4) RETURNING id`,
				chainID, c.Name, c.NameEn, i).Scan(&id); err != nil {
				return err
			}
			catID[c.Key] = id
			kept = append(kept, id)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hq_brand_items WHERE chain_brand_id=$1`, chainID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hq_brand_categories WHERE chain_brand_id=$1 AND NOT (id = ANY($2))`, chainID, kept); err != nil {
			return err
		}
		for i, it := range in.Items {
			var cat *int64
			if id, ok := catID[it.CategoryKey]; ok {
				cat = &id
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hq_brand_items (chain_brand_id, hq_item_id, category_id, name, name_en, image_url, price, published, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, chainID, it.HQItemID, cat, it.Name, it.NameEn, it.ImageURL, it.Price, it.Published, i); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE chain_brands SET own_menu=$2, outlet_local=$3, menu_changed_at=now(), updated_at=now() WHERE id=$1`,
			chainID, in.OwnMenu, in.OutletLocal); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "brand.menu", map[string]any{"chain_brand_id": chainID, "own_menu": in.OwnMenu,
			"categories": len(in.Categories), "items": len(in.Items)})
	})
	if err != nil {
		return nil, wrap("save head office brand menu", err)
	}
	return a.HQBrandMenuOf(ctx, s, chainID)
}

// HQBrandMenuDraft is an outlet's brand menu as a draft for the head office:
// the store's copies of head office goods on it, under the outlet's names,
// pictures and prices. Skipped counts the store's own goods on it, which the
// head office's menu cannot hold.
type HQBrandMenuDraft struct {
	Categories []BrandCategory `json:"categories"`
	Items      []HQBrandItem   `json:"items"`
	Skipped    int             `json:"skipped"`
}

// HQBrandMenuFromOutlet reads one outlet's brand menu (the store's, as it
// was before the head office wrote it) for the head office to start from.
// The categories keep the outlet's ids: the page gives them keys of their own.
func (a *App) HQBrandMenuFromOutlet(ctx context.Context, s *HQScope, chainID, brandID int64) (*HQBrandMenuDraft, error) {
	if !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	if _, err := loadChainBrand(ctx, a.DB, s.MerchantID, chainID, false); err != nil {
		return nil, err
	}
	var branchID int64
	var own bool
	err := a.DB.QueryRow(ctx, `SELECT branch_id, own_menu FROM brands WHERE id=$1 AND chain_brand_id=$2`, brandID, chainID).Scan(&branchID, &own)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	out := &HQBrandMenuDraft{Categories: []BrandCategory{}, Items: []HQBrandItem{}}
	if !own {
		// the outlet sells the store's whole menu: its head office goods, in the store's categories
		cats := map[int64]int{}
		err = rowsEach(ctx, a.DB, `SELECT i.hq_item_id, i.category_id, c.name, c.name_en
			FROM menu_items i JOIN menu_categories c ON c.id = i.category_id JOIN hq_items h ON h.id = i.hq_item_id AND NOT h.archived
			WHERE i.branch_id=$1 AND NOT i.archived AND i.hq_item_id IS NOT NULL ORDER BY c.sort, c.id, i.sort, i.id`, []any{branchID},
			func(r pgx.Rows) error {
				var it HQBrandItem
				var cat int64
				var name, nameEn string
				if err := r.Scan(&it.HQItemID, &cat, &name, &nameEn); err != nil {
					return err
				}
				if _, ok := cats[cat]; !ok {
					cats[cat] = len(out.Categories)
					out.Categories = append(out.Categories, BrandCategory{ID: cat, Name: name, NameEn: nameEn, Sort: len(out.Categories)})
				}
				c := cat
				it.CategoryID, it.Published = &c, true
				out.Items = append(out.Items, it)
				return nil
			})
		if err != nil {
			return nil, err
		}
		return out, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE branch_id=$1 AND NOT archived AND hq_item_id IS NULL`,
			branchID).Scan(&out.Skipped)
	}
	m, err := loadBrandMenu(ctx, a.DB, brandID)
	if err != nil {
		return nil, err
	}
	out.Categories = m.Categories
	hqOf := map[int64]int64{}
	if err := rowsEach(ctx, a.DB, `SELECT i.id, i.hq_item_id FROM menu_items i JOIN hq_items h ON h.id = i.hq_item_id AND NOT h.archived
		WHERE i.branch_id=$1 AND i.hq_item_id IS NOT NULL`, []any{branchID}, func(r pgx.Rows) error {
		var id, hq int64
		if err := r.Scan(&id, &hq); err != nil {
			return err
		}
		hqOf[id] = hq
		return nil
	}); err != nil {
		return nil, err
	}
	for _, bi := range m.Items {
		hq, ok := hqOf[bi.ItemID]
		if !ok {
			out.Skipped++
			continue
		}
		price := bi.Price
		if price != nil && bi.HQ && bi.HQPrice != nil {
			// a row the head office handed down: its price before the plan
			price = bi.HQPrice
		}
		out.Items = append(out.Items, HQBrandItem{HQItemID: hq, CategoryID: bi.CategoryID, Name: bi.Name, NameEn: bi.NameEn,
			ImageURL: bi.ImageURL, Price: price, Published: bi.Published})
	}
	return out, nil
}

// ---- handing down ----

// brandRow is one row of an outlet's brand menu the head office hands down.
type brandRow struct {
	itemID, hqItemID int64
	hqCat            *int64
	name, nameEn     string
	img              string
	hqPrice          *int64
	pct, roundTo     *int64
	price            *int64
	published        bool
	// what the store sells the good for, and calls it
	storePrice int64
	storeName  string
}

// effective is what the outlet sells the row for.
func (r *brandRow) effective() int64 {
	if r.price != nil {
		return *r.price
	}
	return r.storePrice
}

func (r *brandRow) label() string {
	if r.name != "" {
		return r.name
	}
	return r.storeName
}

// storeCopies reads a store's live copies of head office goods with the
// price plan each was last handed down with (LS1).
type goodCopy struct {
	id, price    int64
	name         string
	pct, roundTo int64
}

func storeCopies(ctx context.Context, q Querier, branchID int64) (map[int64]goodCopy, error) {
	out := map[int64]goodCopy{}
	err := rowsEach(ctx, q, `SELECT i.id, i.hq_item_id, i.price, i.name,
			COALESCE((l.after->>'pct_bp')::bigint, 0), COALESCE((l.after->>'round_to')::bigint, 1)
		FROM menu_items i
		LEFT JOIN LATERAL (SELECT after FROM hq_publish_lines WHERE menu_item_id = i.id AND action IN ('add', 'link', 'update') ORDER BY id DESC LIMIT 1) l ON true
		WHERE i.branch_id=$1 AND i.hq_item_id IS NOT NULL AND NOT i.archived`, []any{branchID}, func(r pgx.Rows) error {
		var c goodCopy
		var hq int64
		if err := r.Scan(&c.id, &hq, &c.price, &c.name, &c.pct, &c.roundTo); err != nil {
			return err
		}
		if c.roundTo < 1 {
			c.roundTo = 1
		}
		out[hq] = c
		return nil
	})
	return out, err
}

// brandRows works out an outlet's rows from a menu: the goods the store has,
// in the menu's order, each at its brand price through the store's plan; and
// the names of the goods the store does not have.
func brandRows(m *brandMenuLive, copies map[int64]goodCopy, goodName map[int64]string) ([]brandRow, []string) {
	rows := []brandRow{}
	missing := []string{}
	for _, it := range m.Items {
		cp, ok := copies[it.HQItemID]
		if !ok {
			n := it.Name
			if n == "" {
				n = goodName[it.HQItemID]
			}
			missing = append(missing, n)
			continue
		}
		r := brandRow{itemID: cp.id, hqItemID: it.HQItemID, hqCat: it.CategoryID, name: it.Name, nameEn: it.NameEn,
			img: it.ImageURL, published: it.Published, storePrice: cp.price, storeName: cp.name}
		if it.Price != nil {
			hp, pct, rt := *it.Price, cp.pct, cp.roundTo
			p := pricing.PlanPrice(hp, pct, rt, nil)
			r.hqPrice, r.pct, r.roundTo, r.price = &hp, &pct, &rt, &p
		}
		rows = append(rows, r)
	}
	return rows, missing
}

// outletRows reads the rows the head office handed down to an outlet before.
func outletRows(ctx context.Context, q Querier, brandID int64) (map[int64]brandRow, error) {
	out := map[int64]brandRow{}
	err := rowsEach(ctx, q, `SELECT bi.item_id, i.hq_item_id, bi.name, bi.price, bi.published, i.price, i.name
		FROM brand_items bi JOIN menu_items i ON i.id = bi.item_id WHERE bi.brand_id=$1 AND bi.hq`, []any{brandID},
		func(r pgx.Rows) error {
			var x brandRow
			var hq *int64
			if err := r.Scan(&x.itemID, &hq, &x.name, &x.price, &x.published, &x.storePrice, &x.storeName); err != nil {
				return err
			}
			if hq != nil {
				x.hqItemID = *hq
			}
			out[x.itemID] = x
			return nil
		})
	return out, err
}

// BrandMenuChange is what a hand-down does to one good of an outlet's menu.
type BrandMenuChange struct {
	Item   string `json:"item"`
	Action string `json:"action"` // add, remove, update
	From   *int64 `json:"from,omitempty"`
	To     *int64 `json:"to,omitempty"`
	// Name: the name changes (update) to Item from FromName
	FromName string `json:"from_name,omitempty"`
}

// BrandMenuOutletPlan is what handing a brand's menu down does at one outlet.
type BrandMenuOutletPlan struct {
	BrandID  int64  `json:"brand_id"`
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Store    string `json:"store"`
	// Off: the head office stops writing the menu, the outlet sells the store's menu again
	Off     bool              `json:"off"`
	Changes []BrandMenuChange `json:"changes"`
	// Missing: goods of the menu the store does not sell (not in its scope,
	// another currency, not handed down yet)
	Missing []string `json:"missing"`
	Items   int      `json:"items"`
}

// BrandMenuPlan is the preview of handing a brand's menu down.
type BrandMenuPlan struct {
	Outlets []BrandMenuOutletPlan `json:"outlets"`
	// Changes counts the outlets' changed goods; Menu says the menu itself
	// differs from what was handed down (categories, order, the switch).
	Changes int  `json:"changes"`
	Menu    bool `json:"menu"`
}

// brandMenuPlan works out what handing menu m down does at every outlet.
func brandMenuPlan(ctx context.Context, q Querier, chainID int64, m *brandMenuLive) (*BrandMenuPlan, error) {
	outlets, err := brandOutlets(ctx, q, chainID)
	if err != nil {
		return nil, err
	}
	goodName := map[int64]string{}
	ids := make([]int64, 0, len(m.Items))
	for _, it := range m.Items {
		ids = append(ids, it.HQItemID)
	}
	if err := rowsEach(ctx, q, `SELECT id, name FROM hq_items WHERE id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var n string
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		goodName[id] = n
		return nil
	}); err != nil {
		return nil, err
	}
	p := &BrandMenuPlan{Outlets: []BrandMenuOutletPlan{}}
	for _, o := range outlets {
		op := BrandMenuOutletPlan{BrandID: o.BrandID, BranchID: o.BranchID, Name: o.Name, Store: o.StoreName,
			Changes: []BrandMenuChange{}, Missing: []string{}}
		before, err := outletRows(ctx, q, o.BrandID)
		if err != nil {
			return nil, err
		}
		if !m.OwnMenu {
			op.Off = len(before) > 0
			for _, b := range before {
				x := b.effective()
				op.Changes = append(op.Changes, BrandMenuChange{Item: b.label(), Action: "remove", From: &x})
			}
		} else {
			copies, err := storeCopies(ctx, q, o.BranchID)
			if err != nil {
				return nil, err
			}
			rows, missing := brandRows(m, copies, goodName)
			op.Missing, op.Items = missing, len(rows)
			now := map[int64]bool{}
			for _, r := range rows {
				now[r.itemID] = true
				to := r.effective()
				b, ok := before[r.itemID]
				if !ok {
					op.Changes = append(op.Changes, BrandMenuChange{Item: r.label(), Action: "add", To: &to})
					continue
				}
				from := b.effective()
				if from != to || b.label() != r.label() || b.published != r.published {
					c := BrandMenuChange{Item: r.label(), Action: "update", From: &from, To: &to}
					if b.label() != r.label() {
						c.FromName = b.label()
					}
					op.Changes = append(op.Changes, c)
				}
			}
			for id, b := range before {
				if !now[id] {
					x := b.effective()
					op.Changes = append(op.Changes, BrandMenuChange{Item: b.label(), Action: "remove", From: &x})
				}
			}
		}
		slices.SortStableFunc(op.Changes, func(a, b BrandMenuChange) int { return strings.Compare(a.Action, b.Action) })
		p.Changes += len(op.Changes)
		p.Outlets = append(p.Outlets, op)
	}
	return p, nil
}

// HQBrandMenuPreview says what handing the draft down would do.
func (a *App) HQBrandMenuPreview(ctx context.Context, s *HQScope, chainID int64) (*BrandMenuPlan, error) {
	if !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	if _, err := loadChainBrand(ctx, a.DB, s.MerchantID, chainID, false); err != nil {
		return nil, err
	}
	draft, err := loadBrandDraft(ctx, a.DB, chainID)
	if err != nil {
		return nil, err
	}
	live, err := liveBrandMenu(ctx, a.DB, chainID)
	if err != nil {
		return nil, err
	}
	p, err := brandMenuPlan(ctx, a.DB, chainID, draft)
	if err != nil {
		return nil, err
	}
	p.Menu = unpublished(draft, live)
	return p, nil
}

// HQBrandMenuPublished is what a hand-down of a brand's menu did.
type HQBrandMenuPublished struct {
	Outlets int `json:"outlets"`
	Changes int `json:"changes"`
}

// HQPublishBrandMenu hands a head office brand's draft menu down to every
// outlet, now: each outlet's brand menu is written from the store's copies
// of the goods (LS13). Past orders keep their snapshots (LS7).
func (a *App) HQPublishBrandMenu(ctx context.Context, s *HQScope, key string, chainID int64) (*HQBrandMenuPublished, error) {
	if s.ReadOnly || !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	out := &HQBrandMenuPublished{}
	scope := fmt.Sprintf("hq_brand_menu:%d", chainID)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if _, err := loadChainBrand(ctx, tx, s.MerchantID, chainID, true); err != nil {
			return err
		}
		replayed, err := idemBegin(ctx, tx, scope, key, hashJSON(chainID), out)
		if err != nil || replayed {
			return err
		}
		draft, err := loadBrandDraft(ctx, tx, chainID)
		if err != nil {
			return err
		}
		live, err := liveBrandMenu(ctx, tx, chainID)
		if err != nil {
			return err
		}
		p, err := brandMenuPlan(ctx, tx, chainID, draft)
		if err != nil {
			return err
		}
		if p.Changes == 0 && !unpublished(draft, live) {
			return Err(http.StatusConflict, "NOTHING_TO_PUBLISH", "the outlets already have this menu")
		}
		if _, err := tx.Exec(ctx, `UPDATE chain_brands SET menu_live=$2, menu_published_at=now() WHERE id=$1`, chainID, jsonOf(draft)); err != nil {
			return err
		}
		for _, o := range p.Outlets {
			if err := applyBrandMenu(ctx, tx, o.BrandID, o.BranchID, draft, live); err != nil {
				return err
			}
		}
		out.Outlets, out.Changes = len(p.Outlets), p.Changes
		if err := hqLog(ctx, tx, s.MerchantID, s.UserID, "brand.menu.publish", map[string]any{"chain_brand_id": chainID,
			"own_menu": draft.OwnMenu, "items": len(draft.Items), "outlets": out.Outlets, "changes": out.Changes}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, key, out)
	})
	if err != nil {
		return nil, wrap("hand down brand menu", err)
	}
	return out, nil
}

// applyBrandMenu writes an outlet's brand menu from the head office's menu
// m (was: the one handed down before, nil none): its categories updated in
// place, its rows written anew from the store's copies of the goods, the
// store's own goods and categories after them (kept while the head office
// lets the outlets add them). When the head office stops writing the menu
// the outlet sells the store's menu again.
func applyBrandMenu(ctx context.Context, tx pgx.Tx, brandID, branchID int64, m, was *brandMenuLive) error {
	before, err := brandCategoryNames(ctx, tx, brandID)
	if err != nil {
		return err
	}
	if !m.OwnMenu {
		if was == nil || !was.OwnMenu {
			return nil // the outlet's own menu, as the store wrote it
		}
		if _, err := tx.Exec(ctx, `DELETE FROM brand_items WHERE brand_id=$1 AND hq`, brandID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM brand_categories WHERE brand_id=$1 AND hq_category_id IS NOT NULL`, brandID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE brands SET own_menu=false WHERE id=$1`, brandID); err != nil {
			return err
		}
		return brandMenuDone(ctx, tx, brandID, branchID, before)
	}
	copies, err := storeCopies(ctx, tx, branchID)
	if err != nil {
		return err
	}
	rows, _ := brandRows(m, copies, nil)
	// the head office's categories, in its order, updated in place
	catID := map[int64]int64{}
	keep := []int64{}
	for i, c := range m.Categories {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO brand_categories (brand_id, name, name_en, sort, hq_category_id) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (brand_id, hq_category_id) WHERE hq_category_id IS NOT NULL
			DO UPDATE SET name=excluded.name, name_en=excluded.name_en, sort=excluded.sort RETURNING id`,
			brandID, c.Name, c.NameEn, i, c.ID).Scan(&id); err != nil {
			return err
		}
		catID[c.ID] = id
		keep = append(keep, c.ID)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM brand_categories WHERE brand_id=$1 AND hq_category_id IS NOT NULL AND NOT (hq_category_id = ANY($2))`,
		brandID, keep); err != nil {
		return err
	}
	// the rows anew: the head office's, and none of the store's own rows on a
	// head office good (only the head office puts those on the menu)
	if _, err := tx.Exec(ctx, `DELETE FROM brand_items bi USING menu_items i WHERE bi.brand_id=$1 AND i.id = bi.item_id
		AND (bi.hq OR i.hq_item_id IS NOT NULL OR NOT $2)`, brandID, m.OutletLocal); err != nil {
		return err
	}
	if !m.OutletLocal {
		if _, err := tx.Exec(ctx, `DELETE FROM brand_categories WHERE brand_id=$1 AND hq_category_id IS NULL`, brandID); err != nil {
			return err
		}
	}
	for i, r := range rows {
		var cat *int64
		if r.hqCat != nil {
			if id, ok := catID[*r.hqCat]; ok {
				cat = &id
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO brand_items (brand_id, item_id, category_id, name, name_en, image_url, price, published, sort,
				hq, hq_price, pct_bp, round_to)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,true,$10,$11,$12)`, brandID, r.itemID, cat, r.name, r.nameEn, r.img, r.price,
			r.published, i, r.hqPrice, r.pct, r.roundTo); err != nil {
			return err
		}
	}
	// the store's own goods and categories after the head office's
	if _, err := tx.Exec(ctx, `UPDATE brand_items b SET sort = $2 + x.n FROM (SELECT item_id, row_number() OVER (ORDER BY sort, item_id) n
		FROM brand_items WHERE brand_id=$1 AND NOT hq) x WHERE b.brand_id=$1 AND b.item_id = x.item_id`, brandID, len(rows)); err != nil {
		return err
	}
	// the store's own categories left empty (its head office goods moved to the head office's) go
	if _, err := tx.Exec(ctx, `DELETE FROM brand_categories c WHERE c.brand_id=$1 AND c.hq_category_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM brand_items bi WHERE bi.brand_id=$1 AND bi.category_id = c.id)`, brandID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE brand_categories c SET sort = $2 + x.n FROM (SELECT id, row_number() OVER (ORDER BY sort, id) n
		FROM brand_categories WHERE brand_id=$1 AND hq_category_id IS NULL) x WHERE c.id = x.id`, brandID, len(m.Categories)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE brands SET own_menu=true WHERE id=$1`, brandID); err != nil {
		return err
	}
	return brandMenuDone(ctx, tx, brandID, branchID, before)
}

// brandMenuDone carries the translations of the outlet's categories, drops
// those of names it no longer has, and asks for the store's menu to be
// translated and shown anew.
func brandMenuDone(ctx context.Context, tx pgx.Tx, brandID, branchID int64, before []optionNames) error {
	if err := carryBrandTranslations(ctx, tx, brandID, before); err != nil {
		return err
	}
	if err := queueTranslateTx(ctx, tx, branchID); err != nil {
		return err
	}
	return branchChanged(ctx, tx, branchID)
}

// syncOutletMenus writes the brand menus of the stores' outlets again from
// what their head office brands last handed down, after the stores' copies
// of head office goods changed (a hand-down, a new store, a new outlet): the
// goods the stores have now, at the brand prices through the plans the
// copies now have.
func syncOutletMenus(ctx context.Context, tx pgx.Tx, branchIDs []int64) error {
	if len(branchIDs) == 0 {
		return nil
	}
	type outlet struct {
		brandID, branchID int64
		raw               []byte
	}
	var list []outlet
	if err := rowsEach(ctx, tx, `SELECT br.id, br.branch_id, c.menu_live FROM brands br JOIN chain_brands c ON c.id = br.chain_brand_id
		WHERE br.branch_id = ANY($1) AND c.menu_live IS NOT NULL ORDER BY br.id`, []any{branchIDs}, func(r pgx.Rows) error {
		var o outlet
		if err := r.Scan(&o.brandID, &o.branchID, &o.raw); err != nil {
			return err
		}
		list = append(list, o)
		return nil
	}); err != nil {
		return err
	}
	for _, o := range list {
		var m brandMenuLive
		if err := json.Unmarshal(o.raw, &m); err != nil {
			return err
		}
		if !m.OwnMenu {
			continue
		}
		if err := applyBrandMenu(ctx, tx, o.brandID, o.branchID, &m, &m); err != nil {
			return err
		}
	}
	return nil
}

// queueTranslateTx is QueueTranslate inside a transaction.
func queueTranslateTx(ctx context.Context, tx pgx.Tx, branchID int64) error {
	p, _ := json.Marshal(translateJob{BranchID: branchID})
	_, err := tx.Exec(ctx, `INSERT INTO jobs (kind, payload, run_at)
		SELECT 'translate_menu', $1::jsonb, now() + interval '3 seconds'
		WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE kind='translate_menu' AND status='pending' AND attempts=0
			AND payload = $1::jsonb)`, p)
	return err
}

// outletMenuHQ says whether the head office writes an outlet's brand menu
// (it handed down a menu of its own), and whether the store may add its own
// goods to it.
func outletMenuHQ(ctx context.Context, q Querier, brandID int64) (hq, local bool, at *time.Time, err error) {
	var raw []byte
	err = q.QueryRow(ctx, `SELECT c.menu_live, c.menu_published_at FROM brands br JOIN chain_brands c ON c.id = br.chain_brand_id
		WHERE br.id=$1`, brandID).Scan(&raw, &at)
	if isNoRows(err) || err == nil && raw == nil {
		return false, true, nil, nil
	} else if err != nil {
		return false, false, nil, err
	}
	var m brandMenuLive
	if err := json.Unmarshal(raw, &m); err != nil {
		return false, false, nil, err
	}
	return m.OwnMenu, m.OutletLocal, at, nil
}

// checkBrandMenus checks rule LS13 over every outlet's rows the head office
// handed down: each is on a store's copy of a head office good that is on
// its brand's handed-down menu, with the brand price that menu gives it, and
// sells at that price through the plan the copy was last handed down with
// (pricing.PlanPrice; none: the store's price).
func (a *App) checkBrandMenus(ctx context.Context) ([]string, error) {
	bad := []string{}
	lives := map[int64]map[int64]*HQBrandItem{}
	err := rowsEach(ctx, a.DB, `SELECT bi.brand_id, bi.item_id, i.name, bi.price, bi.hq_price, bi.pct_bp::bigint, bi.round_to,
			i.hq_item_id, br.chain_brand_id, c.menu_live,
			COALESCE((l.after->>'pct_bp')::bigint, 0), COALESCE((l.after->>'round_to')::bigint, 1)
		FROM brand_items bi JOIN menu_items i ON i.id = bi.item_id JOIN brands br ON br.id = bi.brand_id
		LEFT JOIN chain_brands c ON c.id = br.chain_brand_id
		LEFT JOIN LATERAL (SELECT after FROM hq_publish_lines WHERE menu_item_id = i.id AND action IN ('add', 'link', 'update') ORDER BY id DESC LIMIT 1) l ON true
		WHERE bi.hq ORDER BY bi.brand_id, bi.item_id`, nil, func(r pgx.Rows) error {
		var brandID, itemID, wantPct, wantRound int64
		var name string
		var price, hqPrice, pct, roundTo, hqItem, chainID *int64
		var raw []byte
		if err := r.Scan(&brandID, &itemID, &name, &price, &hqPrice, &pct, &roundTo, &hqItem, &chainID, &raw, &wantPct, &wantRound); err != nil {
			return err
		}
		say := func(f string, args ...any) {
			bad = append(bad, fmt.Sprintf("LS13 outlet %d item %d (%s): ", brandID, itemID, name)+fmt.Sprintf(f, args...))
		}
		if hqItem == nil || chainID == nil || raw == nil {
			say("not a head office good of a head office brand's handed-down menu")
			return nil
		}
		live, ok := lives[*chainID]
		if !ok {
			var m brandMenuLive
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			live = map[int64]*HQBrandItem{}
			if m.OwnMenu {
				for i := range m.Items {
					live[m.Items[i].HQItemID] = &m.Items[i]
				}
			}
			lives[*chainID] = live
		}
		it, ok := live[*hqItem]
		if !ok {
			say("not on its brand's handed-down menu")
			return nil
		}
		switch {
		case it.Price == nil && hqPrice == nil:
		case it.Price == nil || hqPrice == nil || *it.Price != *hqPrice:
			say("brand price %v, the brand's menu gives %v", ptrText(hqPrice), ptrText(it.Price))
		case pct == nil || roundTo == nil || *pct != wantPct || *roundTo != wantRound:
			say("worked out with %v bp up to %v, the store's copy was handed down with %d bp up to %d", ptrText(pct), ptrText(roundTo), wantPct, wantRound)
		case price == nil || *price != pricing.PlanPrice(*hqPrice, *pct, *roundTo, nil):
			say("sells at %v, %d %+d bp up to %d is %d", ptrText(price), *hqPrice, *pct, *roundTo, pricing.PlanPrice(*hqPrice, *pct, *roundTo, nil))
		}
		return nil
	})
	if err != nil {
		return bad, err
	}
	// the rows the stores wrote themselves: a head office good's brand price is
	// one the head office lets the store charge (brandPriceOK)
	err = rowsEach(ctx, a.DB, `SELECT bi.brand_id, bi.item_id, i.name, bi.price, i.plan_price, i.price_rule, i.range_bp::bigint
		FROM brand_items bi JOIN menu_items i ON i.id = bi.item_id
		WHERE NOT bi.hq AND bi.price IS NOT NULL AND i.hq_item_id IS NOT NULL AND NOT i.archived
		ORDER BY bi.brand_id, bi.item_id`, nil, func(r pgx.Rows) error {
		var brandID, itemID, price, plan, rangeBP int64
		var name, rule string
		if err := r.Scan(&brandID, &itemID, &name, &price, &plan, &rule, &rangeBP); err != nil {
			return err
		}
		if !brandPriceOK(rule, plan, rangeBP, price) {
			bad = append(bad, fmt.Sprintf("LS13 brand %d item %d (%s): the store's brand price %d is not allowed (%s, plan %d, range %d bp)",
				brandID, itemID, name, price, rule, plan, rangeBP))
		}
		return nil
	})
	return bad, err
}

func ptrText(p *int64) string {
	if p == nil {
		return "none"
	}
	return strconv.FormatInt(*p, 10)
}
