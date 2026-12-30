package app

// Search engines, fifth batch (docs/SEO_DESIGN.md §10, §13.1, §13.2, §14):
// the merchant's "搜索引擎" tab — how complete the store's details are, what
// a search result looks like, the link for its Google Business Profile and
// its pages elsewhere (sameAs); where its customers came from; the
// platform keeping a city's second-hand or plaza out.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// SameAsKeys are a brand's pages elsewhere, in the order the tab shows them.
var SameAsKeys = []string{"facebook", "instagram", "tiktok", "google_maps"}

// sameAsHosts are the hosts each may be on.
var sameAsHosts = map[string]*regexp.Regexp{
	"facebook":    regexp.MustCompile(`^(www\.|m\.|web\.)?(facebook\.com|fb\.com|fb\.me)$`),
	"instagram":   regexp.MustCompile(`^(www\.)?instagram\.com$`),
	"tiktok":      regexp.MustCompile(`^(www\.|vm\.|vt\.)?tiktok\.com$`),
	"google_maps": regexp.MustCompile(`^(www\.|maps\.)?google\.[a-z.]{2,6}$|^(maps\.app\.)?goo\.gl$|^g\.page$`),
}

// CameFrom are where an order's customer came from (§14); ai is an AI
// assistant, the order's came_ai saying which (docs/GEO_DESIGN.md §5.1).
var CameFrom = []string{"search", "gbp", "social", "direct", "ai"}

// cameFrom is what the page said, or "" when it is not one of them.
func cameFrom(s string) string {
	if slices.Contains(CameFrom, s) {
		return s
	}
	return ""
}

// SEOCheck is one line of "资料完整度" (§13.1).
type SEOCheck struct {
	Key string `json:"key"`
	OK  bool   `json:"ok"`
	// N is a number to show with it (the share of products with a picture)
	N int `json:"n,omitempty"`
}

// SEOPreview is what a search result for the store looks like in a language.
type SEOPreview struct {
	Lang        string `json:"lang"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Listed      bool   `json:"listed"`
	// Glance and Facts are what AI reads about the store in this language
	// (docs/GEO_DESIGN.md §9.2): the page's first paragraph and "本店资料".
	Glance string     `json:"glance"`
	Facts  []FactLine `json:"facts"`
}

// MerchantSEOBrand is a brand of the store with a page of its own.
type MerchantSEOBrand struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Main bool   `json:"main"`
}

// MerchantSEO is the store's "搜索引擎" tab.
type MerchantSEO struct {
	Brands  []MerchantSEOBrand `json:"brands"`
	BrandID int64              `json:"brand_id"`
	// Home is the address search engines know the brand's page by.
	Home     string       `json:"home"`
	Listed   bool         `json:"listed"`
	Checks   []SEOCheck   `json:"checks"`
	Previews []SEOPreview `json:"previews"`
	// GBP is the link for the Google Business Profile's "在线点餐" and "菜单"
	GBP string `json:"gbp"`
	// Book is the link for its "预约" (booking) link, when the store takes
	// bookings online (docs/BOOKING_DESIGN.md §13)
	Book string `json:"book,omitempty"`
	// NAP: the name, address, phone and hours, to check the profile against
	NAP    string            `json:"nap"`
	SameAs map[string]string `json:"same_as"`
	// From counts the last 30 days' orders by where the customer came from
	From map[string]int `json:"from"`
	// AI is "AI 助手来过" (docs/GEO_DESIGN.md §9.3)
	AI *MerchantGeo `json:"ai"`
	// Mentions is "在 AI 回答里被提到" (§9.4), nil while the platform's AI
	// check is off
	Mentions *GeoMentions `json:"mentions"`
}

// MerchantSEOOf is the tab for one brand of the store (0: its main brand).
func (a *App) MerchantSEOOf(ctx context.Context, branchID, brandID int64, reqOrigin string) (*MerchantSEO, error) {
	out := &MerchantSEO{Brands: []MerchantSEOBrand{}, Checks: []SEOCheck{}, Previews: []SEOPreview{}, SameAs: map[string]string{},
		From: map[string]int{}}
	rows, err := a.DB.Query(ctx, `SELECT id, name, is_main FROM brands WHERE branch_id=$1 AND status='active' ORDER BY is_main DESC, id`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b MerchantSEOBrand
		if err := rows.Scan(&b.ID, &b.Name, &b.Main); err != nil {
			rows.Close()
			return nil, err
		}
		out.Brands = append(out.Brands, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out.Brands) == 0 {
		return nil, ErrNotFound
	}
	out.BrandID = out.Brands[0].ID
	if brandID != 0 {
		if !slices.ContainsFunc(out.Brands, func(b MerchantSEOBrand) bool { return b.ID == brandID }) {
			return nil, ErrNotFound
		}
		out.BrandID = brandID
	}
	pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, out.BrandID))
	if err != nil {
		return nil, err
	}
	out.Home = a.home(pb, reqOrigin)
	out.Listed = pb.indexable()
	var raw []byte
	if err := a.DB.QueryRow(ctx, `SELECT same_as FROM brands WHERE id=$1`, out.BrandID).Scan(&raw); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &out.SameAs)

	sf, err := a.StorefrontOf(ctx, pb.Slug, pb.ID)
	if err != nil {
		return nil, err
	}
	br := sf.Branch
	var items, pics int
	services := svcItems(sf)
	for _, c := range sf.Categories {
		for _, it := range c.Items {
			// what the page lists: products for delivery or pickup, services to book
			if !it.DeliveryAvailable && !it.PickupAvailable && !(br.SellsServices() && bookable(&it)) {
				continue
			}
			items++
			if it.ImageURL != "" {
				pics++
			}
		}
	}
	share := 0
	if items > 0 {
		share = pics * 100 / items
	}
	// what AI is asked about (docs/GEO_DESIGN.md §9.1)
	var staff, feats []string
	if err := a.DB.QueryRow(ctx, `SELECT staff_langs, features FROM branches WHERE id=$1`, br.ID).Scan(&staff, &feats); err != nil {
		return nil, err
	}
	pay, err := a.PayOptions(ctx, br.ID)
	if err != nil {
		return nil, err
	}
	descs := descShare(storeItems(sf))
	if br.SellsServices() && len(services) > 0 {
		descs = descShare(append(storeItems(sf), services...))
	}
	out.Checks = []SEOCheck{
		{Key: "pictures", OK: sf.Cover != "" && sf.Logo != ""},
		{Key: "place", OK: br.Lat != nil && br.Lng != nil},
		{Key: "hours_phone", OK: br.OpenTime != "" && br.Phone != ""},
		{Key: "name_en", OK: strings.TrimSpace(br.NameEn) != ""},
		{Key: "items", OK: items >= 10, N: items},
		{Key: "intro", OK: utf8.RuneCountInString(strings.TrimSpace(br.Intro)) >= 30},
		{Key: "item_pics", OK: items > 0 && share >= 60, N: share},
		{Key: "same_as", OK: len(out.SameAs) > 0},
		{Key: "open", OK: !br.Preparing},
		{Key: "staff_langs", OK: len(staff) > 0},
		{Key: "features", OK: len(feats) > 0},
		{Key: "payment", OK: pay.Cash || pay.Card || len(pay.Channels) > 0},
		{Key: "item_desc", OK: items > 0 && descs >= 50, N: descs},
	}
	if !pb.sells() {
		// a merchant who only hires sells nothing and never opens (docs/OPEN_HIRING_DESIGN.md §10),
		// nor does a real estate agent (docs/HOMES_DESIGN.md §23.9)
		out.Checks = slices.DeleteFunc(out.Checks, func(c SEOCheck) bool {
			return slices.Contains([]string{"hours_phone", "items", "item_pics", "open"}, c.Key)
		})
	}

	// what a search shows, in the languages it is given (§5.3), the store's own first
	u, err := url.Parse(out.Home)
	if err != nil {
		return nil, err
	}
	langs := indexLangs([]string{br.CountryCode}, br.MenuLangsOff)
	if first := br.MenuLang; first != "" && slices.Contains(langs, first) {
		langs = append([]string{first}, slices.DeleteFunc(slices.Clone(langs), func(l string) bool { return l == first })...)
	}
	for _, l := range langs {
		h, err := a.PageHead(ctx, u.Scheme+"://"+u.Host, u.Host, langURL(u.Path, l), l)
		if err != nil {
			return nil, err
		}
		if h == nil || h.Status != 200 {
			continue
		}
		pv := SEOPreview{Lang: l, Title: h.Title, URL: firstOf(h.Canonical, langURL(out.Home, l)),
			Description: h.Description, Listed: h.Robots == "", Facts: []FactLine{}}
		if h.Facts != nil {
			pv.Glance, pv.Facts = h.Facts.Glance, h.Facts.Facts
		}
		out.Previews = append(out.Previews, pv)
	}

	// the link the Google Business Profile points at, marked so its orders are known (§10)
	out.GBP = out.Home + "?utm_source=google&utm_medium=gbp"
	if br.SellsServices() && len(services) > 0 {
		out.Book = bookURLOf(out.Home) + "?utm_source=google&utm_medium=gbp"
	}
	hours := br.OpenTime + "–" + br.CloseTime
	if br.OpenTime == br.CloseTime {
		hours = "24h"
	}
	out.NAP = strings.Join(nonEmpty(br.Name, br.Address, phoneShown(br.Phone, br.PhoneExt, ""), hours), " · ")

	// an order of the main brand may name no brand
	rows, err = a.DB.Query(ctx, `SELECT came_from, count(*) FROM orders
		WHERE branch_id=$1 AND coalesce(brand_id, (SELECT id FROM brands WHERE branch_id=$1 AND is_main)) = $2
			AND created_at > now() - $3::interval AND came_from <> '' GROUP BY came_from`, branchID, out.BrandID, seoSince.String())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.From[k] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.AI, err = a.merchantGeo(ctx, branchID, out.BrandID); err != nil {
		return nil, err
	}
	if out.Mentions, err = a.geoMentionsOf(ctx, branchID, out.BrandID); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveSameAs keeps a brand's pages elsewhere; an empty one is taken off.
func (a *App) SaveSameAs(ctx context.Context, branchID, brandID int64, in map[string]string) (map[string]string, error) {
	clean := map[string]string{}
	for k, v := range in {
		v = strings.TrimSpace(v)
		re, ok := sameAsHosts[k]
		if !ok {
			return nil, ErrValidation("unknown page " + k)
		}
		if v == "" {
			continue
		}
		if !strings.Contains(v, "://") {
			v = "https://" + v
		}
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || len(v) > 300 || !re.MatchString(strings.ToLower(u.Hostname())) {
			return nil, Err(400, "SAME_AS_BAD", fmt.Sprintf("not a %s address", k))
		}
		u.Scheme = "https"
		clean[k] = u.String()
	}
	raw, _ := json.Marshal(clean)
	tag, err := a.DB.Exec(ctx, `UPDATE brands SET same_as=$3 WHERE id=$2 AND branch_id=$1`, branchID, brandID, raw)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return clean, nil
}

// brandSameAs are a brand's pages elsewhere, for its structured data.
func (a *App) brandSameAs(ctx context.Context, brandID int64) ([]string, error) {
	var raw []byte
	if err := a.DB.QueryRow(ctx, `SELECT same_as FROM brands WHERE id=$1`, brandID).Scan(&raw); err != nil {
		return nil, err
	}
	m := map[string]string{}
	_ = json.Unmarshal(raw, &m)
	var out []string
	for _, k := range SameAsKeys {
		if v := m[k]; v != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

// ---- the platform: a city kept out (§13.2) ----

// SEOCityIn keeps a city's second-hand or plaza out of search engines.
type SEOCityIn struct {
	MarketOff bool `json:"market_off"`
	PlazaOff  bool `json:"plaza_off"`
}

// SaveSEOCity keeps a city's second-hand or plaza out (when ads or scams
// show up there), or lets it in again; what changed is told to search
// engines on the next run.
func (a *App) SaveSEOCity(ctx context.Context, actor AdminActor, plazaID int64, in SEOCityIn) error {
	defer a.PlazaChanged()
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var market, plaza bool
		err := tx.QueryRow(ctx, `SELECT seo_market_off, seo_plaza_off FROM plazas WHERE id=$1 FOR UPDATE`, plazaID).Scan(&market, &plaza)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plazas SET seo_market_off=$2, seo_plaza_off=$3 WHERE id=$1`, plazaID, in.MarketOff, in.PlazaOff); err != nil {
			return err
		}
		if market != in.MarketOff {
			if _, err := tx.Exec(ctx, `UPDATE market_listings SET seo_at=now() WHERE plaza_id=$1 AND status='published'`, plazaID); err != nil {
				return err
			}
		}
		if plaza != in.PlazaOff {
			if _, err := tx.Exec(ctx, `UPDATE posts SET seo_at=now() WHERE plaza_id=$1 AND author='customer' AND status='published'`, plazaID); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "seo.city", "plazas", plazaID, in)
	})
}

// seoSince is how far back the platform's page counts orders by where
// their customers came from.
const seoSince = 30 * 24 * time.Hour
