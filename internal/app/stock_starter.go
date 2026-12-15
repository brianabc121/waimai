package app

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// The starter sets (docs/INVENTORY_DESIGN.md §19, the fifth batch): what a
// merchant gets the first time a store of it turns stock on, by its kind of
// store: categories, stock items with their packing units (and what one
// batch of a prepared item takes), and waste reasons of its own. The
// platform edits them on its 库存起步模板 page; they are written in Chinese
// and English and the store's menu language picks (Chinese for a Chinese
// menu, English otherwise). What a merchant got is its own: changing a set
// changes nobody's stock items. The platform sees no merchant's prices or
// costs here.

// StockStarterSet is one starter set.
type StockStarterSet struct {
	ID        int64                `json:"id"`
	Name      string               `json:"name"`
	Types     []string             `json:"types"`
	Cats      []StockStarterCat    `json:"cats"`
	Items     []StockStarterItem   `json:"items"`
	Reasons   []StockStarterReason `json:"reasons"`
	Sort      int                  `json:"sort"`
	Used      int                  `json:"used"`
	UpdatedAt time.Time            `json:"updated_at"`
}

type StockStarterCat struct {
	Key string `json:"key"`
	ZH  string `json:"zh"`
	EN  string `json:"en"`
}

// StockStarterItem is a stock item of a set: Unit a base unit (g, kg, ml, l,
// pc); Packs its packing units, the first the one bought by; a prepared
// item (semi) makes Batch (thousandths of its unit) from its Parts.
type StockStarterItem struct {
	Key   string             `json:"key"`
	Class string             `json:"class"`
	ZH    string             `json:"zh"`
	EN    string             `json:"en"`
	Cat   string             `json:"cat"`
	Unit  string             `json:"unit"`
	Packs []StockStarterPack `json:"packs"`
	Batch int64              `json:"batch,omitempty"`
	Parts []StockStarterPart `json:"parts,omitempty"`
	Stop  bool               `json:"stop,omitempty"`
}

type StockStarterPack struct {
	ZH     string `json:"zh"`
	EN     string `json:"en"`
	Factor int64  `json:"factor"`
}

type StockStarterPart struct {
	Key string `json:"key"`
	Qty int64  `json:"qty"`
}

// StockStarterReason is a waste reason of the set's own (the built-in ones
// every merchant has).
type StockStarterReason struct {
	ZH     string `json:"zh"`
	EN     string `json:"en"`
	Photo  bool   `json:"photo"`
	Wasted bool   `json:"wasted"`
}

type stockStarterBody struct {
	Cats    []StockStarterCat    `json:"cats"`
	Items   []StockStarterItem   `json:"items"`
	Reasons []StockStarterReason `json:"reasons"`
}

// Limits of a starter set.
const (
	starterCatsMax    = 20
	starterItemsMax   = 80
	starterReasonsMax = 10
	starterSetsMax    = 40
)

// StockStarterTypes are the kinds of store a set may be for, in the order the
// page lists them ("" is a store whose kind was never said).
var StockStarterTypes = []string{"", "quick", "full", "tea", "bakery", "mart", "other", "hair", "nails", "skin", "massage", "pet",
	"photo", "car", "venue", "fitness", "tutor", "service", "parcel"}

var starterKeyRe = regexp.MustCompile(`^[a-z0-9_]{1,24}$`)

var errStarterType = Err(http.StatusConflict, "STARTER_TYPE_TAKEN", "another set is for this kind of store already")

const starterCols = `id, name, types, body, sort, used, updated_at`

func scanStarter(r interface{ Scan(...any) error }) (StockStarterSet, error) {
	var s StockStarterSet
	var body []byte
	if err := r.Scan(&s.ID, &s.Name, &s.Types, &body, &s.Sort, &s.Used, &s.UpdatedAt); err != nil {
		return s, err
	}
	var b stockStarterBody
	if err := json.Unmarshal(body, &b); err != nil {
		return s, err
	}
	s.Cats, s.Items, s.Reasons = b.Cats, b.Items, b.Reasons
	if s.Cats == nil {
		s.Cats = []StockStarterCat{}
	}
	if s.Items == nil {
		s.Items = []StockStarterItem{}
	}
	if s.Reasons == nil {
		s.Reasons = []StockStarterReason{}
	}
	for i := range s.Items {
		if s.Items[i].Packs == nil {
			s.Items[i].Packs = []StockStarterPack{}
		}
	}
	return s, nil
}

// stockStarter gives a merchant with no stock items yet the starter set of
// its kind of store; a kind in no set gets the categories 耗材 and 商品. An
// item already limited by the piece (its own stock item) does not count.
func (a *App) stockStarter(ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	b, err := readBranch(ctx, tx, branchID)
	if err != nil {
		return err
	}
	// two stores of a merchant turning stock on at once: one writes the
	// starter, the other then finds it there (review 5b80f72 B06-15)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "stock_starter:"+strconv.FormatInt(b.MerchantID, 10)); err != nil {
		return err
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE merchant_id=$1 AND for_item IS NULL AND for_hq_item IS NULL)
		OR EXISTS (SELECT 1 FROM stock_categories WHERE merchant_id=$1)`, b.MerchantID).Scan(&has); err != nil {
		return err
	}
	if has {
		return nil
	}
	en := !strings.HasPrefix(b.MenuLang, "zh")
	pick := func(zh, enText string) string {
		if en && enText != "" {
			return enText
		}
		return zh
	}
	set, err := scanStarter(tx.QueryRow(ctx, `SELECT `+starterCols+` FROM stock_starter_sets WHERE $1 = ANY(types)
		ORDER BY sort, id LIMIT 1`, b.BusinessType))
	if isNoRows(err) {
		set = StockStarterSet{Cats: []StockStarterCat{{Key: "supply", ZH: "耗材", EN: "Supplies"}, {Key: "product", ZH: "商品", EN: "Products"}}}
	} else if err != nil {
		return err
	}
	cats := map[string]int64{}
	for i, c := range set.Cats {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO stock_categories (merchant_id, name, sort) VALUES ($1,$2,$3) RETURNING id`,
			b.MerchantID, pick(c.ZH, c.EN), i).Scan(&id); err != nil {
			return err
		}
		cats[c.Key] = id
	}
	ids := map[string]int64{}
	for _, it := range set.Items {
		var catID *int64
		if id, ok := cats[it.Cat]; ok {
			catID = &id
		}
		// kept by its expiry (§13): a grocery's and a bakery's, and dairy and
		// meat everywhere
		expiry := it.Class != "pack" && (b.BusinessType == "mart" || b.BusinessType == "bakery" || it.Cat == "dairy" || it.Cat == "meat")
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, category_id, unit, batch_qty, stop_default, created_by, expiry)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, b.MerchantID, it.Class, pick(it.ZH, it.EN), catID, it.Unit, it.Batch, it.Stop,
			nullID(actor.ID), expiry).Scan(&id); err != nil {
			return err
		}
		ids[it.Key] = id
		for j, u := range it.Packs {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_units (stock_item_id, name, factor, buy_default, sort) VALUES ($1,$2,$3,$4,$5)`,
				id, pick(u.ZH, u.EN), u.Factor, j == 0, j); err != nil {
				return err
			}
		}
	}
	for _, it := range set.Items {
		for j, p := range it.Parts {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_semi_parts (semi_id, part_id, qty, sort) VALUES ($1,$2,$3,$4)`,
				ids[it.Key], ids[p.Key], p.Qty, j); err != nil {
				return err
			}
		}
	}
	for i, r := range set.Reasons {
		if _, err := tx.Exec(ctx, `INSERT INTO waste_reasons (merchant_id, name, photo, wasted, sort) VALUES ($1,$2,$3,$4,$5)`,
			b.MerchantID, pick(r.ZH, r.EN), r.Photo, r.Wasted, 100+i); err != nil {
			return err
		}
	}
	if set.ID != 0 {
		if _, err := tx.Exec(ctx, `UPDATE stock_starter_sets SET used = used + 1 WHERE id=$1`, set.ID); err != nil {
			return err
		}
	}
	return nil
}

// ---- the platform's page ----

// StockTemplatesPage is the platform's 库存起步模板 page: the sets, the
// kinds of store, and the switch of reading delivery notes.
type StockTemplatesPage struct {
	Sets     []StockStarterSet `json:"sets"`
	Types    []string          `json:"types"`
	Platform StockPlatform     `json:"platform"`
}

func (a *App) AdminStockTemplates(ctx context.Context) (*StockTemplatesPage, error) {
	out := &StockTemplatesPage{Sets: []StockStarterSet{}, Types: StockStarterTypes}
	rows, err := a.DB.Query(ctx, `SELECT `+starterCols+` FROM stock_starter_sets ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		s, err := scanStarter(rows)
		if err != nil {
			return nil, err
		}
		out.Sets = append(out.Sets, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Platform, err = a.stockPlatform(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// checkStarter tidies a set and says what is wrong with it.
func checkStarter(in *StockStarterSet) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 {
		return ErrValidation("a set needs a name of up to 40 characters")
	}
	if len(in.Cats) > starterCatsMax || len(in.Items) > starterItemsMax || len(in.Reasons) > starterReasonsMax {
		return ErrValidation("a set has at most 20 categories, 80 stock items and 10 reasons")
	}
	types := []string{}
	for _, t := range in.Types {
		t = strings.TrimSpace(t)
		if !slices.Contains(StockStarterTypes, t) {
			return ErrValidation("no such kind of store")
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	in.Types = types
	words := func(s *string, n int) bool {
		*s = strings.TrimSpace(*s)
		return *s != "" && utf8.RuneCountInString(*s) <= n
	}
	cats := map[string]bool{}
	for i := range in.Cats {
		c := &in.Cats[i]
		c.Key = strings.TrimSpace(c.Key)
		if !starterKeyRe.MatchString(c.Key) || cats[c.Key] {
			return ErrValidation("every category needs a key of its own (a-z, 0-9, _)")
		}
		if !words(&c.ZH, 40) || !words(&c.EN, 40) {
			return ErrValidation("every category needs a Chinese and an English name of up to 40 characters")
		}
		cats[c.Key] = true
	}
	items := map[string]*StockStarterItem{}
	for i := range in.Items {
		it := &in.Items[i]
		it.Key = strings.TrimSpace(it.Key)
		if !starterKeyRe.MatchString(it.Key) || items[it.Key] != nil {
			return ErrValidation("every stock item needs a key of its own (a-z, 0-9, _)")
		}
		if !words(&it.ZH, stockNameMax) || !words(&it.EN, stockNameMax) {
			return ErrValidation("every stock item needs a Chinese and an English name of up to 60 characters")
		}
		if !slices.Contains(stockClasses, it.Class) {
			return ErrValidation("class is raw, pack, semi, product or supply")
		}
		if !slices.Contains(stockUnits, it.Unit) {
			return ErrValidation("the base unit is g, kg, ml, l or pc")
		}
		if it.Cat = strings.TrimSpace(it.Cat); it.Cat != "" && !cats[it.Cat] {
			return ErrValidation("a stock item's category must be one of the set's")
		}
		if len(it.Packs) > stockUnitsMax {
			return ErrValidation("at most 6 packing units")
		}
		seen := map[string]bool{}
		for j := range it.Packs {
			p := &it.Packs[j]
			if !words(&p.ZH, stockUnitMax) || !words(&p.EN, stockUnitMax) || p.Factor <= 0 || p.Factor > stockQtyMax ||
				seen[p.ZH] || seen["en:"+p.EN] || p.ZH == it.Unit || p.EN == it.Unit {
				return ErrValidation("every packing unit needs its own names and how many base units it is")
			}
			seen[p.ZH], seen["en:"+p.EN] = true, true
		}
		if it.Packs == nil {
			it.Packs = []StockStarterPack{}
		}
		if it.Class != "semi" {
			it.Parts, it.Batch = nil, 0
		} else if it.Batch < 0 || it.Batch > stockQtyMax || len(it.Parts) > 0 && it.Batch <= 0 {
			// with no parts too: a batch below 0 fails every merchant's turning
			// stock on with this set (review 5b80f72 B06-16)
			return ErrValidation("say how much one batch makes")
		}
		if len(it.Parts) > stockPartsMax {
			return ErrValidation("at most 20 parts")
		}
		items[it.Key] = it
	}
	for _, it := range in.Items {
		seen := map[string]bool{}
		for _, p := range it.Parts {
			if items[p.Key] == nil || p.Key == it.Key || seen[p.Key] || p.Qty <= 0 || p.Qty > stockQtyMax {
				return ErrValidation("every part is another stock item of the set, once, with how much of it")
			}
			seen[p.Key] = true
		}
	}
	// no prepared item made, through others, of itself
	state := map[string]int{}
	var loop func(k string) bool
	loop = func(k string) bool {
		switch state[k] {
		case 1:
			return true
		case 2:
			return false
		}
		state[k] = 1
		for _, p := range items[k].Parts {
			if loop(p.Key) {
				return true
			}
		}
		state[k] = 2
		return false
	}
	for k := range items {
		if loop(k) {
			return Err(http.StatusUnprocessableEntity, "STOCK_SEMI_LOOP", "a prepared item cannot be made of itself")
		}
	}
	// nor deeper than a sale takes apart (stock.MaxDepth, as stock.Loops
	// counts it): a prepared item of prepared items of raw ones, no further
	var deep func(k string, depth int) bool
	deep = func(k string, depth int) bool {
		it := items[k]
		if it == nil || len(it.Parts) == 0 {
			return false
		}
		if depth >= stock.MaxDepth {
			return true
		}
		for _, p := range it.Parts {
			if deep(p.Key, depth+1) {
				return true
			}
		}
		return false
	}
	for k := range items {
		if deep(k, 0) {
			return Err(http.StatusUnprocessableEntity, "STOCK_SEMI_LOOP", "a prepared item goes two levels deep at most")
		}
	}
	for i := range in.Reasons {
		r := &in.Reasons[i]
		if !words(&r.ZH, 20) || !words(&r.EN, 20) {
			return ErrValidation("every reason needs a Chinese and an English name of up to 20 characters")
		}
	}
	if in.Sort < 0 || in.Sort > 10000 {
		return ErrValidation("the order is 0 to 10000")
	}
	return nil
}

// AdminSaveStockTemplate adds a set (id 0) or changes one. A kind of store
// is in one set at most.
func (a *App) AdminSaveStockTemplate(ctx context.Context, actor AdminActor, id int64, in StockStarterSet) (*StockStarterSet, error) {
	if err := checkStarter(&in); err != nil {
		return nil, err
	}
	if in.Cats == nil {
		in.Cats = []StockStarterCat{}
	}
	if in.Items == nil {
		in.Items = []StockStarterItem{}
	}
	if in.Reasons == nil {
		in.Reasons = []StockStarterReason{}
	}
	body, _ := json.Marshal(stockStarterBody{Cats: in.Cats, Items: in.Items, Reasons: in.Reasons})
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE stock_starter_sets IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_starter_sets WHERE id <> $1 AND types && $2::text[])`,
			id, in.Types).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return errStarterType
		}
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM stock_starter_sets`).Scan(&n); err != nil {
				return err
			}
			if n >= starterSetsMax {
				return ErrValidation("at most 40 sets")
			}
			if err := tx.QueryRow(ctx, `INSERT INTO stock_starter_sets (name, types, body, sort, updated_by) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
				in.Name, in.Types, body, in.Sort, nullID(actor.ID)).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE stock_starter_sets SET name=$2, types=$3, body=$4, sort=$5, updated_at=now(), updated_by=$6 WHERE id=$1`,
				id, in.Name, in.Types, body, in.Sort, nullID(actor.ID))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		return adminAudit(ctx, tx, actor, "stock.template", "stock_starter_set", id,
			map[string]any{"name": in.Name, "types": in.Types, "items": len(in.Items)})
	})
	if err != nil {
		return nil, err
	}
	s, err := scanStarter(a.DB.QueryRow(ctx, `SELECT `+starterCols+` FROM stock_starter_sets WHERE id=$1`, id))
	return &s, err
}

// AdminDeleteStockTemplate drops a set; the merchants that got it keep
// what they got.
func (a *App) AdminDeleteStockTemplate(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `DELETE FROM stock_starter_sets WHERE id=$1 RETURNING name`, id).Scan(&name); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		return adminAudit(ctx, tx, actor, "stock.template_delete", "stock_starter_set", id, map[string]any{"name": name})
	})
}
