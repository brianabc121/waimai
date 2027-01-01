package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// AdminMenu is the back-office view: drafts, stock and inactive zones included.
type AdminMenu struct {
	Branch     *Branch    `json:"branch"`
	Zones      []Zone     `json:"zones"`
	Stations   []Station  `json:"stations"`
	Categories []Category `json:"categories"`
	// Platforms are the delivery platforms the store sells on; each dish
	// carries its hand-set prices on them (docs/ORDER_TYPES_DESIGN.md §6).
	Platforms []BranchPlatform `json:"platforms"`
	// HQ: the store's menu comes partly from the head office (§7.8).
	HQ *StoreHQMenu `json:"hq,omitempty"`
}

func (a *App) AdminMenu(ctx context.Context, branchID int64) (*AdminMenu, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	zones, err := loadZones(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	cats, err := loadMenu(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	stations, err := a.ListStations(ctx, branchID)
	if err != nil {
		return nil, err
	}
	platforms, err := a.BranchPlatforms(ctx, a.DB, branchID, 0, true)
	if err != nil {
		return nil, err
	}
	own, err := itemPlatformPrices(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for ci := range cats {
		for ii := range cats[ci].Items {
			it := &cats[ci].Items[ii]
			it.PlatformPrices = own[it.ID]
			// what each platform charges when no price is set by hand
			for _, p := range platforms {
				if it.PlatformAuto == nil {
					it.PlatformAuto = map[int64]int64{}
				}
				it.PlatformAuto[p.ID] = p.PlatformPrice(it.Price, nil)
			}
		}
	}
	out := &AdminMenu{Branch: b, Zones: zones, Stations: stations, Categories: cats, Platforms: platforms}
	if out.HQ, err = storeHQMenu(ctx, a.DB, branchID, out.Categories); err != nil {
		return nil, err
	}
	return out, nil
}

func branchChanged(ctx context.Context, q Querier, branchID int64) error {
	return notify(ctx, q, Event{BranchID: branchID})
}

type CategoryInput struct {
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Sort   int    `json:"sort"`
	// Required is left as it is when nil.
	Required *bool `json:"required"`
}

// SaveCategory creates (id == 0) or updates a category.
func (a *App) SaveCategory(ctx context.Context, branchID, id int64, in CategoryInput) (int64, error) {
	if strings.TrimSpace(in.Name) == "" {
		return 0, ErrValidation("name is required")
	}
	if id != 0 {
		// a category from the head office keeps its name (§7.3)
		var hqName *string
		if err := a.DB.QueryRow(ctx, `SELECT CASE WHEN hq_category_id IS NOT NULL THEN name END FROM menu_categories
			WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&hqName); err != nil && !isNoRows(err) {
			return 0, err
		}
		if hqName != nil && *hqName != in.Name {
			return 0, errHQItem(*hqName)
		}
	}
	var err error
	if id == 0 {
		err = a.DB.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort, required)
			VALUES ($1,$2,$3,$4,coalesce($5, false)) RETURNING id`, branchID, in.Name, in.NameEn, in.Sort, in.Required).Scan(&id)
	} else {
		err = a.DB.QueryRow(ctx, `UPDATE menu_categories SET name=$3, name_en=$4, sort=$5, required=coalesce($6, required)
			WHERE id=$1 AND branch_id=$2 AND NOT archived RETURNING id`, id, branchID, in.Name, in.NameEn, in.Sort, in.Required).Scan(&id)
	}
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

type OptionInput struct {
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	PriceDelta int64  `json:"price_delta"`
	SoldOut    bool   `json:"sold_out"`
}

type OptionGroupInput struct {
	Name      string        `json:"name"`
	NameEn    string        `json:"name_en"`
	MinSelect int           `json:"min_select"`
	MaxSelect int           `json:"max_select"`
	Options   []OptionInput `json:"options"`
}

type ItemInput struct {
	// By and Via: who saves it and from where, for 上下架记录 (menu_salelog.go)
	By          int64  `json:"-"`
	Via         string `json:"-"`
	CategoryID  int64  `json:"category_id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	NameEn      string `json:"name_en"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url"`
	// Photos are more pictures for the dish page, after the main one.
	Photos []string `json:"photos"`
	// Details is the longer text on the dish page.
	Details           string `json:"details"`
	Price             int64  `json:"price"`
	Published         bool   `json:"published"`
	SoldOut           bool   `json:"sold_out"`
	NeedsPrep         bool   `json:"needs_prep"`
	DeliveryAvailable bool   `json:"delivery_available"`
	PickupAvailable   bool   `json:"pickup_available"`
	// DineInAvailable left out keeps the dish as it is (offered, for a new one).
	DineInAvailable *bool              `json:"dine_in_available"`
	Sort            int                `json:"sort"`
	StationID       *int64             `json:"station_id"`
	Groups          []OptionGroupInput `json:"groups"`
	// TemplateIDs are the option templates the item uses, in order; nil
	// keeps them. Groups are the item's own groups only: template groups
	// follow the templates. The item note is on every item.
	TemplateIDs *[]int64 `json:"template_ids"`
	// TemplateOverrides are what this item changes of its priced templates'
	// choices (T3): its own price, or a choice left off; nil keeps them.
	TemplateOverrides *[]OptionOverride `json:"template_overrides"`
	// PlatformPrices are the prices set by hand on delivery platforms, by
	// platform id; a platform left out takes the store price with its markup.
	// nil keeps them.
	PlatformPrices *map[int64]int64 `json:"platform_prices"`
	// Service makes the item a service (docs/BOOKING_DESIGN.md §5.1): its
	// length, levels' prices, who does it and the rooms it takes; nil is goods.
	Service *ServiceSpec `json:"service"`
}

// The dish page holds the main picture and up to this many more.
const (
	maxItemPhotos  = 8
	maxItemDetails = 2000
)

// SaveItem creates (id == 0) or updates an item and replaces its option
// groups. Editing never touches past orders: they keep their own snapshot.
func (a *App) SaveItem(ctx context.Context, branchID, id int64, in ItemInput) (int64, error) {
	if strings.TrimSpace(in.Name) == "" {
		return 0, ErrValidation("name is required")
	}
	if in.Price < 0 {
		return 0, ErrValidation("price must not be negative")
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if len([]rune(in.Code)) > 12 || strings.ContainsAny(in.Code, " \t") {
		return 0, ErrValidation("the code must be at most 12 characters without spaces")
	}
	in.ImageURL = strings.TrimSpace(in.ImageURL)
	if in.ImageURL != "" && !validImageRef(in.ImageURL) {
		return 0, ErrValidation("image_url must be an https:// link or a picture uploaded here")
	}
	photos := []string{}
	for _, p := range in.Photos {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !validImageRef(p) {
			return 0, ErrValidation("a photo must be an https:// link or a picture uploaded here")
		}
		photos = append(photos, p)
	}
	if len(photos) > maxItemPhotos {
		return 0, ErrValidation(fmt.Sprintf("at most %d more photos", maxItemPhotos))
	}
	if len([]rune(in.Details)) > maxItemDetails {
		return 0, ErrValidation(fmt.Sprintf("the details must be at most %d characters", maxItemDetails))
	}
	if in.Service != nil {
		if err := cleanServiceSpec(in.Service); err != nil {
			return 0, err
		}
		// a table's time is charged by its kind's plan (G6), the service itself is free
		if in.Service.BookShape == ShapeTimed && in.Price != 0 {
			return 0, ErrValidation("a table's price is its kind's time plan: the service is 0")
		}
	}
	for _, g := range in.Groups {
		if strings.TrimSpace(g.Name) == "" || len(g.Options) == 0 {
			return 0, ErrValidation("every option group needs a name and at least one option")
		}
		if g.MinSelect < 0 || g.MaxSelect < 1 || g.MinSelect > g.MaxSelect || g.MinSelect > len(g.Options) {
			return 0, ErrValidation("option group min/max selection is invalid")
		}
		for _, o := range g.Options {
			if strings.TrimSpace(o.Name) == "" || o.PriceDelta < 0 {
				return 0, ErrValidation("every option needs a name and a non-negative price")
			}
		}
	}
	if in.Service != nil {
		if err := a.checkServiceWords(ctx, branchID, in.Name, in.NameEn, in.Description, in.Details); err != nil {
			return 0, err
		}
	}
	// pictures on other sites: a copy is kept here (image_links.go)
	if err := a.keepImageLinks(ctx, branchID, []*string{&in.ImageURL}, photos); err != nil {
		return 0, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// a good from the head office changes only at the head office; the
		// store sets its price, on sale and sold out (docs/CHAIN_DESIGN.md §7.3)
		if err := storeItemFree(ctx, tx, branchID, id); err != nil {
			return err
		}
		via := in.Via // 上下架记录 (menu_salelog.go)
		if via == "" {
			via = "form"
		}
		if err := saleMark(ctx, tx, in.By, via); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_categories WHERE id=$1 AND branch_id=$2 AND NOT archived)`,
			in.CategoryID, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("category not found")
		}
		if in.Code != "" {
			var taken string
			err := tx.QueryRow(ctx, `SELECT name FROM menu_items WHERE branch_id=$1 AND upper(code)=$2 AND id<>$3 AND NOT archived LIMIT 1`,
				branchID, in.Code, id).Scan(&taken)
			if err == nil {
				return ErrD(http.StatusConflict, "CODE_TAKEN", "another dish already has this code", map[string]any{"name": taken})
			} else if !isNoRows(err) {
				return err
			}
		}
		if in.StationID != nil {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kitchen_stations WHERE id=$1 AND branch_id=$2 AND active)`,
				*in.StationID, branchID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("station not found or inactive")
			}
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, description,
				image_url, price, published, sold_out, needs_prep, delivery_available, pickup_available, sort, station_id, photos, details, dine_in_available, code)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,COALESCE($17, true),$18) RETURNING id`,
				branchID, in.CategoryID, in.Name, in.NameEn, in.Description, in.ImageURL, in.Price, in.Published,
				in.SoldOut, in.NeedsPrep, in.DeliveryAvailable, in.PickupAvailable, in.Sort, in.StationID, photos, in.Details,
				in.DineInAvailable, in.Code).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE menu_items SET category_id=$3, name=$4, name_en=$5, description=$6,
				image_url=$7, price=$8, published=$9, sold_out=$10, needs_prep=$11,
				delivery_available=$12, pickup_available=$13, sort=$14, station_id=$15, photos=$16, details=$17,
				dine_in_available=COALESCE($18, dine_in_available), code=$19, updated_at=now()
				WHERE id=$1 AND branch_id=$2 AND NOT archived AND kind <> 'fee' RETURNING id`,
				id, branchID, in.CategoryID, in.Name, in.NameEn, in.Description, in.ImageURL, in.Price, in.Published,
				in.SoldOut, in.NeedsPrep, in.DeliveryAvailable, in.PickupAvailable, in.Sort, in.StationID, photos, in.Details,
				in.DineInAvailable, in.Code).Scan(&id)
		}
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := renameItemStock(ctx, tx, id, in.Name); err != nil {
			return err
		}
		// the same writing as the Excel and picture imports (codex review 979ad91 L1)
		if err := writeGroups(ctx, tx, id, in.Groups); err != nil {
			return err
		}
		if in.Service != nil {
			if err := saveServiceSpec(ctx, tx, branchID, id, in.Service); err != nil {
				return err
			}
		} else if err := clearServiceSpec(ctx, tx, id); err != nil {
			return err
		}
		if in.PlatformPrices != nil {
			if err := setItemPlatformPrices(ctx, tx, id, *in.PlatformPrices); err != nil {
				return err
			}
		}
		if in.TemplateIDs != nil {
			if err := setItemTemplates(ctx, tx, branchID, id, *in.TemplateIDs); err != nil {
				return err
			}
		}
		if in.TemplateOverrides != nil {
			if err := setItemOverrides(ctx, tx, id, *in.TemplateOverrides); err != nil {
				return err
			}
		}
		if err := syncItemTemplates(ctx, tx, id); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return id, err
}

// ItemPatch is the quick toggle used from the menu list.
type ItemPatch struct {
	SoldOut   *bool `json:"sold_out"`
	Published *bool `json:"published"`
	Archived  *bool `json:"archived"`
	// LimitSet: Limit sets how many are left by the piece (限量, an item
	// taken from stock by the piece, docs/INVENTORY_DESIGN.md §6.4); nil
	// takes the limit off. Without LimitSet the limit stays.
	LimitSet bool   `json:"limit_set"`
	Limit    *int64 `json:"limit"`
}

func (a *App) PatchItem(ctx context.Context, branchID, id int64, p ItemPatch, actor Actor) error {
	var by int64
	if actor.Type == "staff" {
		by = actor.ID
	}
	return a.patchItem(ctx, branchID, id, p, actor, by)
}

// patchItem is PatchItem with who deletes (by, kept for 已删除). A good
// brought back is off sale until it is checked (docs/BULK_OFFSALE_DESIGN.md §4.4).
func (a *App) patchItem(ctx context.Context, branchID, id int64, p ItemPatch, actor Actor, by int64) error {
	if p.LimitSet && p.Limit != nil && (*p.Limit < 0 || *p.Limit > 1_000_000) {
		return ErrValidation("the limit is a number of pieces from 0")
	}
	// a dish brought back from the archive keeps its code only while no
	// dish on sale has taken it meanwhile (review 58fcf7d L18)
	if p.Archived != nil && !*p.Archived {
		var taken string
		err := a.DB.QueryRow(ctx, `SELECT o.name FROM menu_items i JOIN menu_items o ON o.branch_id = i.branch_id AND o.id <> i.id
			AND NOT o.archived AND upper(o.code) = upper(i.code)
			WHERE i.id=$1 AND i.branch_id=$2 AND i.archived AND i.code <> '' LIMIT 1`, id, branchID).Scan(&taken)
		if err == nil {
			return ErrD(http.StatusConflict, "CODE_TAKEN", "another dish already has this code", map[string]any{"name": taken})
		} else if !isNoRows(err) {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		via := "item" // 上下架记录 (menu_salelog.go)
		if actor.Type != "staff" {
			via = "platform"
		}
		if err := saleMark(ctx, tx, by, via); err != nil {
			return err
		}
		// a fee item (房费) is not a good of the catalogue, nor the hidden
		// 未对应商品; a deleted good is only brought back, not put on or off
		// sale (review 5b80f72 B11-16)
		var hq, mustSell, hqOff, wasGone bool
		var name string
		if err := tx.QueryRow(ctx, `SELECT hq_item_id IS NOT NULL, must_sell, hq_off, name, archived FROM menu_items
			WHERE id=$1 AND branch_id=$2 AND kind <> 'fee' AND NOT placeholder FOR UPDATE`,
			id, branchID).Scan(&hq, &mustSell, &hqOff, &name, &wasGone); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if wasGone && (p.Archived == nil || *p.Archived) && (p.SoldOut != nil || p.Published != nil || p.LimitSet) {
			return ErrNotFound
		}
		// the head office's goods: the store takes them off sale unless it
		// must sell them, never deletes them (§7.3)
		if hq && p.Archived != nil {
			return errHQItem(name)
		}
		// a deleted good of the store's own comes back only where the store
		// may add goods of its own (review 5b80f72 B11-21)
		if p.Archived != nil && !*p.Archived {
			var gone bool
			if err := tx.QueryRow(ctx, `SELECT archived FROM menu_items WHERE id=$1`, id).Scan(&gone); err != nil {
				return err
			}
			if gone {
				if err := storeItemFree(ctx, tx, branchID, 0); err != nil {
					return err
				}
			}
		}
		if hq && mustSell && !hqOff && p.Published != nil && !*p.Published {
			return errHQMustSell
		}
		// taken off sale here by the head office: it puts it back (§6.3)
		if hqOff && p.Published != nil && *p.Published {
			return errHQOff(name)
		}
		tag, err := tx.Exec(ctx, `UPDATE menu_items SET
			sold_out  = coalesce($3::bool, sold_out),
			published = CASE WHEN archived AND $5::bool IS FALSE THEN false ELSE coalesce($4::bool, published) END,
			archived_at = CASE WHEN $5::bool IS NULL OR $5::bool = archived THEN archived_at WHEN $5 THEN now() END,
			archived_by = CASE WHEN $5::bool IS NULL OR $5::bool = archived THEN archived_by WHEN $5 THEN NULLIF($6::bigint, 0) END,
			archived  = coalesce($5::bool, archived),
			updated_at = now()
			WHERE id=$1 AND branch_id=$2`, id, branchID, p.SoldOut, p.Published, p.Archived, by)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if p.Archived != nil && !*p.Archived {
			if _, err := tx.Exec(ctx, `UPDATE menu_categories c SET archived = false FROM menu_items i
				WHERE i.id=$1 AND c.id = i.category_id AND c.archived`, id); err != nil {
				return err
			}
		}
		if p.LimitSet {
			if err := setItemLimit(ctx, tx, branchID, id, p.Limit, actor); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
}

type ZoneInput struct {
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Fee      int64  `json:"fee"`
	MinOrder int64  `json:"min_order"`
	Active   bool   `json:"active"`
	Sort     int    `json:"sort"`
	// Polygon nil keeps a zone without an outline (list mode only).
	Polygon Polygon `json:"polygon"`
	// Color is the area's colour on the map and on every tag that names it
	// (docs/MAP_ZONES_DESIGN.md §11). '' gives a new area the first colour of
	// ZonePalette no other area of the store has, and keeps an area's own.
	Color      string `json:"color"`
	EtaMinutes *int   `json:"eta_minutes"`
}

var zoneColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ZonePalette is the colours the delivery map page offers, in the order a new
// area is given them. Keep in step with ZONE_COLORS in web/src/zoneColor.ts
// (and migration 00308, which coloured the areas that had none).
var ZonePalette = []string{"#2a78d6", "#18794e", "#7c3aed", "#c2255c", "#e0a100", "#0b7285",
	"#e8590c", "#e03131", "#66a80f", "#364fc7", "#8d5a3b", "#495057"}

// freeZoneColor is the first colour of ZonePalette no area of the branch
// has; when all are taken, they go round again.
func freeZoneColor(ctx context.Context, q Querier, branchID int64) (string, error) {
	rows, err := q.Query(ctx, `SELECT lower(color) FROM delivery_zones WHERE branch_id=$1`, branchID)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	n := 0
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return "", err
		}
		used[c] = true
		n++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	for _, c := range ZonePalette {
		if !used[c] {
			return c, nil
		}
	}
	return ZonePalette[n%len(ZonePalette)], nil
}

// SaveZone creates (id 0) or replaces a delivery zone. A new zone goes to the
// end of the priority order unless Sort says otherwise; ReorderZones moves it.
func (a *App) SaveZone(ctx context.Context, branchID, id int64, in ZoneInput) (int64, error) {
	return saveZone(ctx, a.DB, branchID, id, in)
}

// ZoneChange is one zone in a ZoneBatch: ID 0 creates a zone.
type ZoneChange struct {
	ID int64 `json:"id"`
	ZoneInput
}

// ZoneBatch changes several zones as one. Cutting an overlap out of a zone
// reshapes two or more zones at once (and may split one in two); they must
// all be saved or none, or the map would be left with a hole or an overlap.
type ZoneBatch struct {
	Zones  []ZoneChange `json:"zones"`
	Delete []int64      `json:"delete"`
}

// SaveZones applies a batch in one transaction and returns the zones' ids in
// the order they were given.
func (a *App) SaveZones(ctx context.Context, branchID int64, in ZoneBatch) ([]int64, error) {
	if len(in.Zones)+len(in.Delete) == 0 || len(in.Zones)+len(in.Delete) > 50 {
		return nil, ErrValidation("a batch changes 1 to 50 zones")
	}
	ids := make([]int64, 0, len(in.Zones))
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		for _, z := range in.Zones {
			id, err := saveZone(ctx, tx, branchID, z.ID, z.ZoneInput)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		for _, id := range in.Delete {
			tag, err := tx.Exec(ctx, `DELETE FROM delivery_zones WHERE id=$1 AND branch_id=$2`, id, branchID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func saveZone(ctx context.Context, q Querier, branchID, id int64, in ZoneInput) (int64, error) {
	if strings.TrimSpace(in.Name) == "" || in.Fee < 0 || in.MinOrder < 0 {
		return 0, ErrValidation("zone needs a name and non-negative amounts")
	}
	if in.Color != "" && !zoneColorRe.MatchString(in.Color) {
		return 0, ErrValidation("color must look like #2a78d6")
	}
	if in.EtaMinutes != nil && (*in.EtaMinutes < 1 || *in.EtaMinutes > 600) {
		return 0, ErrValidation("estimated minutes must be 1 to 600")
	}
	var poly any // SQL NULL when the zone has no outline
	if len(in.Polygon) > 0 {
		b, err := scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
		if err != nil {
			return 0, err
		}
		if err := checkPolygon(in.Polygon, b.latLng()); err != nil {
			return 0, err
		}
		raw, _ := json.Marshal(in.Polygon)
		poly = string(raw)
	}
	var err error
	if id == 0 && in.Color == "" {
		if in.Color, err = freeZoneColor(ctx, q, branchID); err != nil {
			return 0, err
		}
	}
	if id == 0 {
		err = q.QueryRow(ctx, `INSERT INTO delivery_zones (branch_id, name, name_en, fee, min_order, active, sort,
			polygon, color, eta_minutes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10) RETURNING id`,
			branchID, in.Name, in.NameEn, in.Fee, in.MinOrder, in.Active, in.Sort, poly, in.Color,
			in.EtaMinutes).Scan(&id)
	} else {
		err = q.QueryRow(ctx, `UPDATE delivery_zones SET name=$3, name_en=$4, fee=$5, min_order=$6, active=$7, sort=$8,
			polygon=$9::jsonb, color=COALESCE(NULLIF($10::text, ''), color), eta_minutes=$11 WHERE id=$1 AND branch_id=$2 RETURNING id`,
			id, branchID, in.Name, in.NameEn, in.Fee, in.MinOrder, in.Active, in.Sort, poly, in.Color,
			in.EtaMinutes).Scan(&id)
	}
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// DeleteZone removes a zone. Orders keep the zone's name and fee as they were
// when placed, so history is unaffected.
func (a *App) DeleteZone(ctx context.Context, branchID, id int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM delivery_zones WHERE id=$1 AND branch_id=$2`, id, branchID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ReorderZones sets the priority order: where outlines overlap, the earlier
// zone wins. ids must be exactly the branch's zones.
func (a *App) ReorderZones(ctx context.Context, branchID int64, ids []int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM delivery_zones WHERE branch_id=$1`, branchID).Scan(&n); err != nil {
			return err
		}
		seen := map[int64]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		if len(ids) != n || len(seen) != n {
			return ErrValidation("ids must list every zone of the store exactly once")
		}
		for i, id := range ids {
			tag, err := tx.Exec(ctx, `UPDATE delivery_zones SET sort=$3 WHERE id=$1 AND branch_id=$2`, id, branchID, i)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrValidation("ids must list every zone of the store exactly once")
			}
		}
		return nil
	})
}

// Region is where a point is, in words, as the map's geocoder tells it.
type Region struct {
	CountryCode string `json:"country_code"`
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
	District    string `json:"district"`
	PostalCode  string `json:"postal_code"`
}

type LocationInput struct {
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Address string  `json:"address"`
	// Region is what the merchant's map made of the point. Without it the
	// stored one is kept while the store stays put, and dropped when it moves.
	Region *Region `json:"region"`
}

// regionStaysM: a location saved without a region this close to the old one
// keeps the old one's region.
const regionStaysM = 50

func (r *Region) clean() error {
	r.CountryCode = strings.ToUpper(strings.TrimSpace(r.CountryCode))
	if r.CountryCode != "" && (len(r.CountryCode) != 2 || strings.Trim(r.CountryCode, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "") {
		return ErrValidation("country_code must be two letters")
	}
	for _, f := range []*string{&r.Country, &r.Province, &r.City, &r.District, &r.PostalCode} {
		*f = strings.TrimSpace(*f)
		if len(*f) > 120 {
			return ErrValidation("region name is too long")
		}
	}
	return nil
}

// SaveLocation sets where the store is. Zone outlines do not move with it.
func (a *App) SaveLocation(ctx context.Context, branchID int64, in LocationInput) (*Branch, error) {
	if !validLatLng(LatLng{in.Lat, in.Lng}) {
		return nil, ErrValidation("invalid coordinates")
	}
	in.Address = strings.TrimSpace(in.Address)
	if len(in.Address) > 300 {
		return nil, ErrValidation("address is too long")
	}
	old, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	reg := Region{}
	if in.Region != nil {
		reg = *in.Region
		if err := reg.clean(); err != nil {
			return nil, err
		}
	} else if at := old.latLng(); at != nil {
		if p := newPlanar(*at).pt(LatLng{in.Lat, in.Lng}); math.Hypot(p.x, p.y) <= regionStaysM {
			reg = Region{old.CountryCode, old.Country, old.Province, old.City, old.District, old.PostalCode}
		}
	}
	// the staff's money is kept in one currency: none changes while it is open (W44)
	if err := checkCurrencyChange(ctx, a.DB, branchID, old.Currency, CurrencyOf(reg.CountryCode)); err != nil {
		return nil, err
	}
	tag, err := a.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3, address=CASE WHEN $4 = '' THEN address ELSE $4 END,
		country_code=$5, country=$6, province=$7, city=$8, district=$9, postal_code=$10,
		currency=CASE WHEN $11 = '' THEN currency ELSE $11 END
		WHERE id=$1`, branchID, in.Lat, in.Lng, in.Address,
		reg.CountryCode, reg.Country, reg.Province, reg.City, reg.District, reg.PostalCode, CurrencyOf(reg.CountryCode))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	// The currency may have followed the country: open pages reload.
	if err := branchChanged(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	return a.BranchByID(ctx, branchID)
}

type ZoneModeInput struct {
	ZoneMode       string `json:"zone_mode"`
	ZoneToleranceM int    `json:"zone_tolerance_m"`
}

// SaveZoneMode sets the tolerance outside the outlines. The area of a
// delivery always follows the address's pin now; "list" (the customer picks
// an area by name) can no longer be chosen. It is only what a platform
// without a map key falls back to (forCustomer).
func (a *App) SaveZoneMode(ctx context.Context, branchID int64, in ZoneModeInput) (*Branch, error) {
	if in.ZoneMode != "" && in.ZoneMode != "map" {
		return nil, ErrValidation("zone_mode can only be map")
	}
	in.ZoneMode = "map"
	if in.ZoneToleranceM < 0 || in.ZoneToleranceM > 500 {
		return nil, ErrValidation("tolerance must be 0 to 500 metres")
	}
	tag, err := a.DB.Exec(ctx, `UPDATE branches SET zone_mode=$2, zone_tolerance_m=$3 WHERE id=$1`,
		branchID, in.ZoneMode, in.ZoneToleranceM)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return a.BranchByID(ctx, branchID)
}

type SettingsInput struct {
	Name    string `json:"name"`
	NameEn  string `json:"name_en"`
	Address string `json:"address"`
	Phone   string `json:"phone"`
	// PhoneExt is the phone's extension; it may also be typed in Phone ("… 转 12")
	PhoneExt             string `json:"phone_ext"`
	TaxRateBP            int    `json:"tax_rate_bp"`
	TaxInclusive         bool   `json:"tax_inclusive"`
	ServiceChargeBP      int    `json:"service_charge_bp"`
	PackagingFee         int64  `json:"packaging_fee"`
	MinOrderAmount       int64  `json:"min_order_amount"`
	AcceptTimeoutMinutes int    `json:"accept_timeout_minutes"`
	DeliveryEnabled      bool   `json:"delivery_enabled"`
	PickupEnabled        bool   `json:"pickup_enabled"`
	Paused               bool   `json:"paused"`
	OpenTime             string `json:"open_time"`
	CloseTime            string `json:"close_time"`
	NotifySMS            bool   `json:"notify_sms"`
	// SchedulingEnabled turns 预约单 on or off (a feature, F4 of
	// docs/MERCHANT_FEATURES_DESIGN.md); nil keeps it.
	SchedulingEnabled *bool `json:"scheduling_enabled"`
	PrepMinutes       int   `json:"prep_minutes"` // 0 = keep the default of 30
	// 0 keeps what is set for these three.
	KitchenSlowMinutes int `json:"kitchen_slow_minutes"`
	DetourPercent      int `json:"detour_percent"`
	DetourMeters       int `json:"detour_meters"`
	// AddonConfirmMinutes: 0 keeps what is set.
	AddonConfirmMinutes int `json:"addon_confirm_minutes"`
	// CookTargetMinutes: 0 keeps what is set.
	CookTargetMinutes int `json:"cook_target_minutes"`
	// The store page's notice, introduction and baskets (分购物篮, the
	// feature F5); nil keeps what is set.
	Notice         *string `json:"notice"`
	Intro          *string `json:"intro"`
	BasketsEnabled *bool   `json:"baskets_enabled"`
	// Which of ContactFields the address form asks for; nil keeps what is set.
	ContactFields *[]string `json:"contact_fields"`
	// ActorID: who saves, for the features' record
	ActorID int64 `json:"-"`
}

var hhmmRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func (a *App) SaveSettings(ctx context.Context, branchID int64, in SettingsInput) (*Branch, error) {
	if strings.TrimSpace(in.Name) == "" {
		return nil, ErrValidation("name is required")
	}
	if in.TaxRateBP < 0 || in.TaxRateBP > 5000 || in.ServiceChargeBP < 0 || in.ServiceChargeBP > 5000 {
		return nil, ErrValidation("tax and service charge must be between 0% and 50%")
	}
	if in.PackagingFee < 0 || in.MinOrderAmount < 0 {
		return nil, ErrValidation("amounts must not be negative")
	}
	if in.AcceptTimeoutMinutes < 1 || in.AcceptTimeoutMinutes > 120 {
		return nil, ErrValidation("accept timeout must be 1 to 120 minutes")
	}
	// the store's number as kept, its extension apart (docs/PHONE_CHECK_DESIGN.md §8)
	cc, err := storeCountry(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if in.Phone, in.PhoneExt, err = bizPhone(in.Phone, in.PhoneExt, cc); err != nil {
		return nil, err
	}
	if !hhmmRe.MatchString(in.OpenTime) || !hhmmRe.MatchString(in.CloseTime) {
		return nil, ErrValidation("opening hours must be HH:MM")
	}
	// a licence may limit the hours (docs/SERVICE_DESIGN.md §9)
	if err := checkLicenceHours(ctx, a.DB, branchID, in.OpenTime, in.CloseTime); err != nil {
		return nil, err
	}
	// a parcel forwarder's introduction sells no grey clearance (docs/PARCEL_DESIGN.md §6.3)
	if in.Intro != nil {
		var parcel bool
		if err := a.DB.QueryRow(ctx, `SELECT 'parcel' = ANY (service_modes) FROM branches WHERE id=$1`, branchID).Scan(&parcel); err != nil {
			return nil, wrap("read modes", err)
		}
		if parcel {
			if err := a.checkParcelWords(ctx, *in.Intro, in.Name); err != nil {
				return nil, err
			}
		}
	}
	if in.PrepMinutes == 0 {
		in.PrepMinutes = 30
	}
	if in.PrepMinutes < 5 || in.PrepMinutes > 240 {
		return nil, ErrValidation("preparation time must be 5 to 240 minutes")
	}
	if in.KitchenSlowMinutes != 0 && (in.KitchenSlowMinutes < 1 || in.KitchenSlowMinutes > 120) {
		return nil, ErrValidation("a slow dish must be 1 to 120 minutes")
	}
	if in.DetourPercent != 0 && (in.DetourPercent < 5 || in.DetourPercent > 300) {
		return nil, ErrValidation("the detour share must be 5% to 300%")
	}
	if in.DetourMeters != 0 && (in.DetourMeters < 100 || in.DetourMeters > 20000) {
		return nil, ErrValidation("the detour distance must be 0.1 to 20 km")
	}
	if in.AddonConfirmMinutes != 0 && (in.AddonConfirmMinutes < 1 || in.AddonConfirmMinutes > 60) {
		return nil, ErrValidation("the add-on confirmation time must be 1 to 60 minutes")
	}
	if in.CookTargetMinutes != 0 && (in.CookTargetMinutes < 5 || in.CookTargetMinutes > 90) {
		return nil, ErrValidation("the cooking target must be 5 to 90 minutes")
	}
	for _, t := range []*string{in.Notice, in.Intro} {
		if t != nil {
			*t = strings.TrimSpace(*t)
		}
	}
	if in.Notice != nil && len([]rune(*in.Notice)) > 300 {
		return nil, ErrValidation("the notice must be at most 300 characters")
	}
	if in.Intro != nil && len([]rune(*in.Intro)) > 500 {
		return nil, ErrValidation("the introduction must be at most 500 characters")
	}
	var contactFields any
	if in.ContactFields != nil {
		asked := []string{}
		for _, f := range ContactFields {
			if slices.Contains(*in.ContactFields, f) {
				asked = append(asked, f)
			}
		}
		for _, f := range *in.ContactFields {
			if !slices.Contains(ContactFields, f) {
				return nil, ErrValidation("contact_fields can hold wechat, telegram, line and whatsapp")
			}
		}
		contactFields = asked
	}
	// the settings the head office locks stay as it handed them (docs/CHAIN_DESIGN.md §13, LS14)
	var tag pgconn.CommandTag
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		if err := checkHQLocks(ctx, tx, branchID, settingsInputVals(in)); err != nil {
			return err
		}
		var err error
		tag, err = tx.Exec(ctx, `UPDATE branches SET name=$2, name_en=$3, address=$4, phone=$5, tax_rate_bp=$6,
		tax_inclusive=$7, service_charge_bp=$8, packaging_fee=$9, min_order_amount=$10, accept_timeout_minutes=$11,
		delivery_enabled=$12, pickup_enabled=$13, paused=$14, open_time=$15, close_time=$16, notify_sms=$17,
		prep_minutes=$18, kitchen_slow_minutes=coalesce(nullif($19, 0), kitchen_slow_minutes),
		detour_percent=coalesce(nullif($20, 0), detour_percent), detour_meters=coalesce(nullif($21, 0), detour_meters),
		notice=coalesce($22, notice), intro=coalesce($23, intro),
		contact_fields=coalesce($24::text[], contact_fields),
		addon_confirm_minutes=coalesce(nullif($25, 0), addon_confirm_minutes),
		cook_target_minutes=coalesce(nullif($26, 0), cook_target_minutes), phone_ext=$27 WHERE id=$1`,
			branchID, in.Name, in.NameEn, in.Address, in.Phone, in.TaxRateBP, in.TaxInclusive, in.ServiceChargeBP,
			in.PackagingFee, in.MinOrderAmount, in.AcceptTimeoutMinutes, in.DeliveryEnabled, in.PickupEnabled,
			in.Paused, in.OpenTime, in.CloseTime, in.NotifySMS, in.PrepMinutes,
			in.KitchenSlowMinutes, in.DetourPercent, in.DetourMeters, in.Notice, in.Intro, contactFields, in.AddonConfirmMinutes,
			in.CookTargetMinutes, in.PhoneExt)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// 预约单 and 分购物篮 are features (docs/MERCHANT_FEATURES_DESIGN.md GJ21)
		for key, on := range map[string]*bool{"scheduled": in.SchedulingEnabled, "baskets": in.BasketsEnabled} {
			if on == nil {
				continue
			}
			if err := a.switchFeature(ctx, tx, branchID, key, *on, in.ActorID, "owner"); err != nil && err != ErrNotFound {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return a.BranchByID(ctx, branchID)
}

// ---- background jobs (run by cmd/worker) ----

// ReleaseScheduled tells kitchen screens that a scheduled order has reached
// its preparation time. The kitchen board itself filters by time, so a missed
// run only delays the push, never the order.
func (a *App) ReleaseScheduled(ctx context.Context) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE orders SET release_notified = true
			WHERE release_at <= now() AND NOT release_notified AND acceptance_status='accepted'
			RETURNING id, branch_id`)
		if err != nil {
			return err
		}
		var evs []Event
		for rows.Next() {
			var e Event
			if err := rows.Scan(&e.OrderID, &e.BranchID); err != nil {
				rows.Close()
				return err
			}
			evs = append(evs, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, e := range evs {
			if err := notify(ctx, tx, e); err != nil {
				return err
			}
		}
		n = len(evs)
		return nil
	})
	return n, err
}

// ExpirePendingOrders cancels orders the store did not accept in time and
// returns how many were cancelled. SKIP LOCKED keeps it from waiting behind a
// clerk who is accepting the same order right now.
func (a *App) ExpirePendingOrders(ctx context.Context) (int, error) {
	n := 0
	// an order that cannot be closed is passed over this run and the rest
	// are closed; the errors come back together (review 5b80f72 B11-8)
	failed := []int64{}
	var errs []error
	for {
		done := false
		var id int64
		// counted once the closing is kept: counted in the transaction, an
		// order whose transaction was run again was counted twice, and one
		// that could not be kept was among the closed and the failed both
		// (review 21f1e0c B09…B12a-13)
		closed := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			done, closed = false, false
			// a 商家拼单's orders wait for its deadline (SJ23), then the clock
			// accepts or refuses them together (group_runs_clock.go)
			err := tx.QueryRow(ctx, `SELECT id FROM orders o WHERE acceptance_status='pending' AND accept_deadline < now()
				AND NOT (id = ANY($1)) AND NOT `+runWaitingSQL+` ORDER BY accept_deadline LIMIT 1 FOR UPDATE SKIP LOCKED`, failed).Scan(&id)
			if isNoRows(err) {
				done = true
				return nil
			} else if err != nil {
				return err
			}
			o, err := lockOrder(ctx, tx, id)
			if err != nil {
				return err
			}
			if o.Acceptance != "pending" {
				return nil
			}
			if err := a.closeOrder(ctx, tx, o, "cancelled", "accept_timeout", Actor{Type: "system"}); err != nil {
				return err
			}
			closed = true
			return nil
		})
		if err != nil {
			if id == 0 {
				return n, errors.Join(append(errs, err)...)
			}
			failed = append(failed, id)
			errs = append(errs, fmt.Errorf("order %d: %w", id, err))
			continue
		}
		if closed {
			n++
		}
		if done {
			return n, errors.Join(errs...)
		}
	}
}

// Cleanup removes expired sessions, verification codes, quotes and old
// idempotency records. A step that fails does not keep the others from
// running: the errors are reported together at the end (review 2e50bcc M03).
func (a *App) Cleanup(ctx context.Context) error {
	var errs []error
	for _, q := range append([]string{
		`DELETE FROM sessions WHERE expires_at < now()`,
		`DELETE FROM customer_sessions WHERE expires_at < now()`,
		`DELETE FROM phone_verifications WHERE created_at < now() - interval '1 day'`,
		`DELETE FROM idempotency_records WHERE created_at < now() - interval '48 hours'`,
		`DELETE FROM quotes WHERE used_order_id IS NULL AND expires_at < now() - interval '1 hour'`,
		`DELETE FROM jobs WHERE status <> 'pending' AND finished_at < now() - interval '14 days'`,
		`DELETE FROM worker_instances WHERE last_beat_at < now() - interval '1 day'`,
		`DELETE FROM api_instances WHERE last_seen_at < now() - interval '1 day'`,
		`DELETE FROM api_metrics WHERE bucket < now() - interval '7 days'`,
		`DELETE FROM api_errors WHERE at < now() - interval '7 days'`,
		// who read the plaza's pages too fast, addresses among them
		browseCleanup,
		`DELETE FROM rider_tracks WHERE at < now() - interval '7 days'`,
		`DELETE FROM delivery_proofs WHERE created_at < now() - interval '30 days'`,
		// door photos of addresses the customer deleted a month ago
		`DELETE FROM customer_address_photos p USING customer_addresses ad
			WHERE ad.id = p.address_id AND ad.deleted_at < now() - interval '30 days'`,
		purgeUnusedImages,
		// 上下架记录: the newest 5000 a store (menu_salelog.go)
		saleLogCleanup,
		// the open API's events and their sending (docs/OPEN_API_DESIGN.md §6.8)
		`DELETE FROM webhook_deliveries WHERE created_at < now() - interval '30 days'`,
		`DELETE FROM open_events WHERE created_at < now() - interval '30 days'`,
	}, append(append(append(append(append(chatCleanup, supportCleanup...), imageImportCleanup...), riderChatCleanup...), append(assistCleanup, communityCleanup...)...),
		append(append(append(append(stickerCleanup, groupCleanup...), chatMediaCleanup...), newsCleanup...), append(append(append(newsLeadCleanup, newsStatsCleanup...), geoCleanup...), append(append(append(append(append(append(twoStepCleanup, viewLogCleanup...), pasteCleanup...), noteMemoryCleanup...), readCleanup...), append(runProofCleanup, tgcProofCleanup...)...), helperCleanup...)...)...)...)...) {
		if _, err := a.DB.Exec(ctx, q); err != nil {
			errs = append(errs, err)
		}
	}
	for _, step := range []func(context.Context) error{a.forgetOldTripPaths, a.clearOldLocations, a.cleanVideos, a.CleanUploads, a.dropSmalls, a.dropOldRows,
		func(ctx context.Context) error { return recycleMembers(ctx, a.DB, 0) },
		func(ctx context.Context) error { _, err := a.RemindExpiringCoupons(ctx); return err },
		a.endLongShifts,
		// the words of messages recalled a month ago (chat_seal.go)
		a.clearRecalled,
		// the data keys of months past keeping (vault.go), after the
		// messages past keeping went
		func(ctx context.Context) error { _, err := a.destroyDataKeys(ctx, time.Now()); return err }} {
		if err := step(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// MenuOrderCategory is one category of the menu as the menu page arranged it:
// its dishes in order. A dish listed under another category moves there.
type MenuOrderCategory struct {
	ID      int64   `json:"id"`
	ItemIDs []int64 `json:"item_ids"`
}

// ReorderMenu stores the order of the store's categories and of the dishes in
// each, as dragged on the menu page. Every category and dish of the store
// (removed ones aside) is listed exactly once.
func (a *App) ReorderMenu(ctx context.Context, branchID int64, cats []MenuOrderCategory) error {
	bad := ErrValidation("the order must list every category and dish of the store exactly once")
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var nCats, nItems int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM menu_categories WHERE branch_id=$1 AND NOT archived),
			(SELECT count(*) FROM menu_items i JOIN menu_categories c ON c.id = i.category_id
			 WHERE i.branch_id=$1 AND NOT i.archived AND NOT c.archived)`, branchID).Scan(&nCats, &nItems); err != nil {
			return err
		}
		seenCat, seenItem := map[int64]bool{}, map[int64]bool{}
		for _, c := range cats {
			if seenCat[c.ID] {
				return bad
			}
			seenCat[c.ID] = true
			for _, id := range c.ItemIDs {
				if seenItem[id] {
					return bad
				}
				seenItem[id] = true
			}
		}
		if len(seenCat) != nCats || len(seenItem) != nItems {
			return bad
		}
		for ci, c := range cats {
			tag, err := tx.Exec(ctx, `UPDATE menu_categories SET sort=$3 WHERE id=$1 AND branch_id=$2 AND NOT archived`, c.ID, branchID, ci)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return bad
			}
			for ii, id := range c.ItemIDs {
				// the store orders the head office's goods but keeps them in their category (§7.3)
				var name string
				err := tx.QueryRow(ctx, `SELECT name FROM menu_items WHERE id=$1 AND branch_id=$2 AND hq_item_id IS NOT NULL AND category_id<>$3`,
					id, branchID, c.ID).Scan(&name)
				if err == nil {
					return errHQItem(name)
				} else if !isNoRows(err) {
					return err
				}
				tag, err := tx.Exec(ctx, `UPDATE menu_items SET sort=$4, category_id=$3 WHERE id=$1 AND branch_id=$2 AND NOT archived`, id, branchID, c.ID, ii)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return bad
				}
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
}
