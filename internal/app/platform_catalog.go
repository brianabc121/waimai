package app

import (
	"context"
	"time"
)

// 商品目录 for a platform (docs/OPEN_API_DESIGN.md §7.3, Q11): what a
// connected shop sells on the platform, at its prices there — the price set
// by hand on the platform, else the store's (or the brand's) with the
// shop's markup, rounded, the same pricer a platform order typed in by staff
// uses. Our item codes are what the platform pushes back as `code` (§7.5).
// Only what is on sale for takeout; sold out by hand or by its stock shows.

// CatalogOption is a choice of an item on the platform: its extra price
// there.
type CatalogOption struct {
	ID            int64  `json:"id,string"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	NameEn        string `json:"name_en"`
	NameLocalized string `json:"name_localized,omitempty"`
	Price         int64  `json:"price"`
	SoldOut       bool   `json:"sold_out"`
}

// CatalogGroup is an item's group of choices.
type CatalogGroup struct {
	ID            int64           `json:"id,string"`
	Name          string          `json:"name"`
	NameEn        string          `json:"name_en"`
	NameLocalized string          `json:"name_localized,omitempty"`
	MinSelect     int             `json:"min_select"`
	MaxSelect     int             `json:"max_select"`
	Quantities    bool            `json:"quantities"`
	Options       []CatalogOption `json:"options"`
}

// CatalogItem is an item at its price on the platform.
type CatalogItem struct {
	ID                   int64          `json:"id,string"`
	Code                 string         `json:"code"`
	Name                 string         `json:"name"`
	NameEn               string         `json:"name_en"`
	NameLocalized        string         `json:"name_localized,omitempty"`
	Description          string         `json:"description"`
	DescriptionLocalized string         `json:"description_localized,omitempty"`
	ImageURL             string         `json:"image_url"`
	Price                int64          `json:"price"`
	SoldOut              bool           `json:"sold_out"`
	Delivery             bool           `json:"delivery"`
	Pickup               bool           `json:"pickup"`
	OptionGroups         []CatalogGroup `json:"option_groups"`
}

// CatalogCategory is a category and its items.
type CatalogCategory struct {
	ID            int64         `json:"id,string"`
	Name          string        `json:"name"`
	NameEn        string        `json:"name_en"`
	NameLocalized string        `json:"name_localized,omitempty"`
	Items         []CatalogItem `json:"items"`
}

// PlatformCatalog is a connected shop's catalog.
type PlatformCatalog struct {
	ShopRef    string            `json:"shop_ref"`
	Platform   string            `json:"platform"`
	Currency   string            `json:"currency"`
	Categories []CatalogCategory `json:"categories"`
	At         time.Time         `json:"generated_at"`
}

// PartnerCatalog is the catalog of a shop the partner connected, in lang
// when set.
func (a *App) PartnerCatalog(ctx context.Context, p *OpenPartner, shopRef, lang string) (*PlatformCatalog, error) {
	shop, err := partnerShopIn(ctx, a.DB, p, 0, shopRef)
	if err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, shop.branchID)
	if err != nil {
		return nil, err
	}
	brand, err := loadBrand(ctx, a.DB, b.ID, shop.brandID)
	if err != nil {
		return nil, err
	}
	list, err := branchPlatforms(ctx, a.DB, b.ID, brand.ID, false)
	if err != nil {
		return nil, err
	}
	var bp *BranchPlatform
	for i := range list {
		if list[i].ID == shop.platformID {
			bp = &list[i]
		}
	}
	if bp == nil {
		return nil, ErrStoreNotBound
	}
	pp, err := loadPlatformPricer(ctx, a.DB, b.ID, bp.ID, bp.Markup, bp.RoundStep, brand.IsMain)
	if err != nil {
		return nil, err
	}
	cats, err := brandMenuCategories(ctx, a.DB, b.ID, brand, true)
	if err != nil {
		return nil, err
	}
	var loc *menuLocale
	if lang != "" {
		if loc, err = localeFor(ctx, a.DB, b, lang); err != nil {
			return nil, err
		}
	}
	out := &PlatformCatalog{ShopRef: shop.ShopRef, Platform: shop.Platform, Currency: b.Currency, Categories: []CatalogCategory{},
		At: time.Now().UTC()}
	for i := range cats {
		c := &cats[i]
		if loc != nil {
			entity := "category"
			if c.brand {
				entity = "brand_category"
			}
			c.NameTr = loc.text(entity, c.ID, "name", c.Name, c.NameEn)
		}
		cc := CatalogCategory{ID: c.ID, Name: c.Name, NameEn: c.NameEn, NameLocalized: c.NameTr, Items: []CatalogItem{}}
		for j := range c.Items {
			it := &c.Items[j]
			if it.Kind != ItemGoods || !it.Published || !(it.DeliveryAvailable || it.PickupAvailable) {
				continue
			}
			if loc != nil {
				loc.item(it)
			}
			ci := CatalogItem{ID: it.ID, Code: it.Code, Name: it.Name, NameEn: it.NameEn, NameLocalized: it.NameTr,
				Description: it.Description, DescriptionLocalized: it.DescriptionTr, ImageURL: it.ImageURL,
				Price: pp.dish(it.ID, it.Price), SoldOut: it.SoldOut || it.AutoOut, Delivery: it.DeliveryAvailable,
				Pickup: it.PickupAvailable, OptionGroups: []CatalogGroup{}}
			for _, g := range it.Groups {
				cg := CatalogGroup{ID: g.ID, Name: g.Name, NameEn: g.NameEn, NameLocalized: g.NameTr, MinSelect: g.MinSelect,
					MaxSelect: g.MaxSelect, Quantities: g.Qty, Options: []CatalogOption{}}
				for _, o := range g.Options {
					cg.Options = append(cg.Options, CatalogOption{ID: o.ID, Code: o.Code, Name: o.Name, NameEn: o.NameEn,
						NameLocalized: o.NameTr, Price: pp.option(o.PriceDelta), SoldOut: o.SoldOut || o.AutoOut})
				}
				ci.OptionGroups = append(ci.OptionGroups, cg)
			}
			cc.Items = append(cc.Items, ci)
		}
		if len(cc.Items) > 0 {
			out.Categories = append(out.Categories, cc)
		}
	}
	return out, nil
}
