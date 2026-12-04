package app

// AI 搜索第二批“店铺事实” (docs/GEO_DESIGN.md §6): what a store's page says
// about it in sentences an AI answer can quote — the glance (速览), the
// extra lines of "本店资料" and the latest reviews with words. All of it is
// put together from the store's own details by templates in every language
// (systexts sys.geo.*), never written by a model; the first screen of the
// page (seo_page.go), the app's "商家" tab and the merchant's "搜索和 AI"
// tab show the same text. Prices are read as the page lists them, never
// worked out (§14).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// StaffLangs are the languages a store may say its staff speak, in the
// order the settings show them (migration 00160 has the same list).
var StaffLangs = []string{"zh", "yue", "nan", "teo", "hak", "en", "tl", "th", "vi", "ms", "id", "km", "my", "ja", "ko", "fr", "es", "ar", "ru"}

// staffLangsFirst are the ones every store sees first; the store country's
// own languages follow (countryStaffLangs), the rest under "more".
var staffLangsFirst = []string{"zh", "yue", "nan", "teo", "hak", "en"}

var countryStaffLangs = map[string][]string{
	"PH": {"tl"}, "TH": {"th"}, "VN": {"vi"}, "KH": {"km"}, "MM": {"my"}, "MY": {"ms"}, "SG": {"ms"}, "BN": {"ms"},
	"ID": {"id"}, "JP": {"ja"}, "KR": {"ko"}, "FR": {"fr"}, "BE": {"fr"}, "CA": {"fr"}, "ES": {"es"}, "MX": {"es"},
	"AR": {"es"}, "CL": {"es"}, "PE": {"es"}, "CO": {"es"}, "AE": {"ar"}, "SA": {"ar"}, "QA": {"ar"}, "EG": {"ar"},
	"RU": {"ru"}, "KZ": {"ru"},
}

// staffLangTags are the languages as structured data writes them (BCP 47):
// Teochew has no code of its own and is a kind of Southern Min.
var staffLangTags = map[string]string{"zh": "zh", "yue": "yue", "nan": "nan", "teo": "nan", "hak": "hak", "en": "en", "tl": "tl",
	"th": "th", "vi": "vi", "ms": "ms", "id": "id", "km": "km", "my": "my", "ja": "ja", "ko": "ko", "fr": "fr", "es": "es", "ar": "ar", "ru": "ru"}

// StoreFeatures are what a store may say it has; "none" alone says it has
// none of them (the settings' "都没有").
var StoreFeatures = []string{"halal", "vegetarian", "private_room", "parking", "kids_seat", "pets", "groups", "wifi", "accessible", "invoice", "buyout"}

// featureNamesEn are the features as the structured data names them (amenityFeature).
var featureNamesEn = map[string]string{"halal": "Halal", "vegetarian": "Vegetarian friendly", "private_room": "Private dining room",
	"parking": "Parking", "kids_seat": "High chairs for children", "pets": "Pets allowed", "groups": "Good for groups",
	"wifi": "Wi-Fi", "accessible": "Wheelchair accessible", "invoice": "Invoices available", "buyout": "Private events"}

const (
	// glanceRangeMin: fewer products than this and the glance gives no price range (§6.2)
	glanceRangeMin = 5
	// glanceFeatures: at most this many features in the glance; the facts list them all
	glanceFeatures = 3
	// factReviews: the latest reviews with words on the first screen (§6.3)
	factReviews = 5
)

// FactLine is one line of "本店资料": a label and what it says.
type FactLine struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
	// book: the line says the store takes bookings; the first screen links
	// it to the booking page
	book bool
}

// FactReview is a review on the page's first screen.
type FactReview struct {
	Name   string `json:"name"`
	Rating int    `json:"rating"`
	Date   string `json:"date"`
	Text   string `json:"text"`
}

// StoreFacts is what a store's page says about it, in one language.
type StoreFacts struct {
	Lang string `json:"lang"`
	// Glance is the paragraph under the store's name (§6.2).
	Glance string `json:"glance"`
	// Facts are the lines "本店资料" adds to hours, address and phone (§6.3).
	Facts []FactLine `json:"facts"`
	// Updated is when the store's page last changed (2006-01-02), "" when unknown.
	Updated string `json:"updated"`
	// PriceRange is the lowest to the highest price the page lists ("" under
	// five products): the glance and the structured data's priceRange.
	PriceRange string `json:"price_range"`
	// StaffLangs and Features are the codes the store picked.
	StaffLangs []string `json:"staff_langs"`
	Features   []string `json:"features"`

	// for the structured data
	priceLo, priceHi int64
	// svc: what a store that takes bookings says about them (service_search.go)
	svc       *svcFacts
	updatedAt *time.Time
	payEn     []string
	reviews   []FactReview
}

// factsRow is what the facts read from the store's row besides the storefront.
type factsRow struct {
	staffLangs, features []string
	chat, queue          bool
	changed, opened      *time.Time
	// svc: the store takes bookings (service_search.go)
	svc *svcFacts
}

// storeFacts are the facts of the storefront sf (already in the page's
// language) on page p. reviews: also read the latest reviews.
func (p *page) storeFacts(sf *Storefront, reviews bool) (*StoreFacts, error) {
	a, ctx := p.a, p.ctx
	br := sf.Branch
	var row factsRow
	var queue []byte
	err := a.DB.QueryRow(ctx, `SELECT b.staff_langs, b.features, b.chat_enabled, b.queue_settings, b.opened_at,
			(SELECT changed_at FROM seo_page_changes WHERE branch_id = b.id)
		FROM branches b WHERE b.id=$1`, br.ID).Scan(&row.staffLangs, &row.features, &row.chat, &queue, &row.opened, &row.changed)
	if err != nil {
		return nil, err
	}
	var qs QueueSettings
	if len(queue) > 0 {
		_ = json.Unmarshal(queue, &qs)
	}
	row.queue = qs.Restaurant
	pay, err := a.PayOptions(ctx, br.ID)
	if err != nil {
		return nil, err
	}
	kinds, _, err := a.storeKinds(ctx, br.ID, p.lang)
	if err != nil {
		return nil, err
	}
	if row.svc, err = a.serviceFacts(ctx, sf, p.lang); err != nil {
		return nil, err
	}
	f := p.factsOf(sf, row, pay, kinds)
	if reviews {
		if f.reviews, err = a.factReviews(ctx, br.ID, sf.Brand.ID, br.location()); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// factsOf puts the facts together; it reads nothing, so tests can try every
// case (storefacts_internal_test.go).
func (p *page) factsOf(sf *Storefront, row factsRow, pay *PayOptions, kinds []string) *StoreFacts {
	br := sf.Branch
	sep := p.t("sys.seo.sep")
	f := &StoreFacts{Lang: p.lang, Facts: []FactLine{}, StaffLangs: noNil(row.staffLangs), Features: noNil(row.features), svc: row.svc}
	name := firstOf(br.NameTr, br.Name)
	var parts []string

	// where it is and what it sells
	place := ""
	switch {
	case br.District != "" && br.City != "" && br.District != br.City:
		place = p.t("sys.geo.gl.place", "district", br.District, "city", br.City)
	default:
		place = firstOf(br.District, br.City)
	}
	kind := strings.Join(kinds, sep)
	switch {
	case place != "" && kind != "":
		parts = append(parts, p.t("sys.geo.gl.where_kinds", "store", name, "place", place, "kinds", kind))
	case place != "":
		parts = append(parts, p.t("sys.geo.gl.where", "store", name, "place", place))
	case kind != "":
		parts = append(parts, p.t("sys.geo.gl.kinds", "store", name, "kinds", kind))
	default:
		parts = append(parts, p.t("sys.geo.gl.store", "store", name))
	}

	// how to get it and when
	hours := p.hours(br.OpenTime, br.CloseTime)
	if services := p.services(br.DeliveryEnabled, br.PickupEnabled); services != "" {
		parts = append(parts, p.t("sys.geo.gl.services", "services", services, "hours", hours))
	} else {
		parts = append(parts, p.t("sys.geo.gl.hours", "hours", hours))
	}
	// what can be booked, by whom, where, and the next free time
	parts = append(parts, row.svc.glance(p, br.Currency)...)

	// the products: how many, their prices as the page lists them, the most ordered
	items := storeItems(sf)
	if len(items) > 0 {
		lo, hi, priced := int64(0), int64(0), 0
		for _, it := range items {
			if it.Price <= 0 {
				continue // a free line (cutlery …) says nothing about prices
			}
			if priced == 0 || it.Price < lo {
				lo = it.Price
			}
			if it.Price > hi {
				hi = it.Price
			}
			priced++
		}
		if len(items) >= glanceRangeMin && priced > 0 {
			f.priceLo, f.priceHi = lo, hi
			f.PriceRange = offerMoney(lo, br.Currency)
			if hi > lo {
				f.PriceRange += "–" + offerMoney(hi, br.Currency)
			}
			parts = append(parts, p.t("sys.geo.gl.menu_range", "n", fmt.Sprint(len(items)), "range", f.PriceRange))
		} else {
			parts = append(parts, p.t("sys.geo.gl.menu", "n", fmt.Sprint(len(items))))
		}
		if top, sold := glanceTop(items, 3); len(top) > 0 {
			key := "sys.geo.gl.top_menu"
			if sold {
				key = "sys.geo.gl.top_sold"
			}
			parts = append(parts, p.t(key, "items", strings.Join(top, sep)))
		}
	}

	// a store that only takes bookings: its services' prices as the page lists them
	if len(items) == 0 && row.svc != nil {
		lo, hi := int64(0), int64(0)
		for i, it := range row.svc.services {
			if i == 0 || it.Price < lo {
				lo = it.Price
			}
			hi = max(hi, it.Price)
		}
		// two are enough for a range of services: a salon lists a few
		if len(row.svc.services) >= 2 && lo > 0 {
			f.priceLo, f.priceHi = lo, hi
			f.PriceRange = offerMoney(lo, br.Currency)
			if hi > lo {
				f.PriceRange += "–" + offerMoney(hi, br.Currency)
			}
		}
	}

	// paying, speaking, what it has
	var payNames []string
	if pay != nil {
		if pay.Cash {
			payNames, f.payEn = append(payNames, p.t("sys.geo.pay.cash")), append(f.payEn, "Cash")
		}
		if pay.Card {
			payNames, f.payEn = append(payNames, p.t("sys.geo.pay.card")), append(f.payEn, "Credit Card")
		}
		for _, c := range pay.Channels {
			payNames = append(payNames, firstOf(c.Names[p.lang], c.Name))
			f.payEn = append(f.payEn, firstOf(c.Names["en"], c.Name))
		}
	}
	langs := p.staffLangNames(row.staffLangs)
	feats := p.featureNames(row.features)
	if len(payNames) > 0 {
		parts = append(parts, p.t("sys.geo.gl.pay", "methods", strings.Join(payNames, sep)))
	}
	if len(langs) > 0 {
		parts = append(parts, p.t("sys.geo.gl.staff", "langs", strings.Join(langs, sep)))
	}
	if len(feats) > 0 {
		parts = append(parts, p.t("sys.geo.gl.features", "features", strings.Join(feats[:min(len(feats), glanceFeatures)], sep)))
	}

	// what customers say, and when the page last changed
	if sf.Rating.Count >= 5 {
		parts = append(parts, p.t("sys.geo.gl.rating", "score", fmt.Sprintf("%.1f", sf.Rating.Average), "n", fmt.Sprint(sf.Rating.Count)))
	}
	f.updatedAt = row.changed
	if f.updatedAt == nil {
		f.updatedAt = row.opened
	}
	if f.updatedAt != nil {
		f.Updated = f.updatedAt.In(br.location()).Format("2006-01-02")
		parts = append(parts, p.t("sys.geo.gl.updated", "date", f.Updated))
	}
	f.Glance = strings.Join(parts, glanceJoin(p.lang))

	// 本店资料: the lines beside hours, address and phone
	if len(payNames) > 0 {
		f.Facts = append(f.Facts, FactLine{Label: p.t("sys.geo.f.pay"), Text: strings.Join(payNames, sep)})
	}
	if len(langs) > 0 {
		f.Facts = append(f.Facts, FactLine{Label: p.t("sys.geo.f.staff"), Text: strings.Join(langs, sep)})
	}
	if len(feats) > 0 {
		f.Facts = append(f.Facts, FactLine{Label: p.t("sys.geo.f.features"), Text: strings.Join(feats, sep)})
	}
	if br.DeliveryEnabled {
		if m, from := minOrderFrom(br, sf.Zones); m > 0 {
			text := offerMoney(m, br.Currency)
			if from {
				text = p.t("sys.geo.f.min_from", "amount", text)
			}
			f.Facts = append(f.Facts, FactLine{Label: p.t("sys.geo.f.min_order"), Text: text})
		}
	}
	if row.svc != nil {
		f.Facts = append(f.Facts, FactLine{Text: p.t("sys.geo.f.book"), book: true})
		if row.svc.home {
			f.Facts = append(f.Facts, FactLine{Text: p.t("sys.geo.f.home")})
		}
	}
	if br.SchedulingEnabled {
		f.Facts = append(f.Facts, FactLine{Text: p.t("sys.geo.f.schedule")})
	}
	if row.queue {
		f.Facts = append(f.Facts, FactLine{Text: p.t("sys.geo.f.queue")})
	}
	if row.chat {
		f.Facts = append(f.Facts, FactLine{Text: p.t("sys.geo.f.chat")})
	}
	return f
}

// glanceJoin is what goes between the glance's sentences: nothing after
// a Chinese or Japanese full stop, a space elsewhere.
func glanceJoin(lang string) string {
	if lang == "zh" || lang == "zh-Hant" || lang == "ja" {
		return ""
	}
	return " "
}

// glanceTop are the n products ordered most, when n of them were ordered at
// all; else the first n on the page (sold false: "招牌有"). A free line
// (cutlery …) is never one of them.
func glanceTop(items []*Item, n int) ([]string, bool) {
	var priced []*Item
	ordered := 0
	for _, it := range items {
		if it.Price <= 0 {
			continue
		}
		priced = append(priced, it)
		if it.Sold > 0 {
			ordered++
		}
	}
	if ordered >= n || ordered == len(priced) && ordered > 0 {
		return topItems(priced, n), true
	}
	var out []string
	for _, it := range priced[:min(n, len(priced))] {
		out = append(out, firstOf(it.NameTr, it.Name))
	}
	return out, false
}

// minOrderFrom is the store's minimum order as the mall's list shows it
// (mall.go MinOrderFrom): the lowest among its delivery areas, each no lower
// than the store's own; from says the areas differ. A setting, not worked out.
func minOrderFrom(br *Branch, zones []Zone) (int64, bool) {
	m, first, differ := br.MinOrderAmount, true, false
	for _, z := range zones {
		if len(z.Polygon) < minPolygonPoints || !z.Active {
			continue
		}
		v := max(br.MinOrderAmount, z.MinOrder)
		switch {
		case first:
			m, first = v, false
		case v != m:
			differ = true
			m = min(m, v)
		}
	}
	return m, differ
}

// staffLangNames are the languages in the page's language, in the list's order.
func (p *page) staffLangNames(codes []string) []string {
	var out []string
	for _, c := range StaffLangs {
		if slices.Contains(codes, c) {
			out = append(out, p.t("sys.seo.jb.lang."+c))
		}
	}
	return out
}

// featureNames are the features in the page's language, in the list's order.
func (p *page) featureNames(codes []string) []string {
	var out []string
	for _, c := range StoreFeatures {
		if slices.Contains(codes, c) {
			out = append(out, p.t("sys.geo.ft."+c))
		}
	}
	return out
}

// factReviews are the latest reviews with words, whatever their stars, as
// the reviews tab shows them.
func (a *App) factReviews(ctx context.Context, branchID, brandID int64, loc *time.Location) ([]FactReview, error) {
	rows, err := a.DB.Query(ctx, `SELECT display_name, rating, comment, created_at FROM reviews
		WHERE branch_id=$1 AND brand_id=$2 AND btrim(comment) <> '' ORDER BY created_at DESC, id DESC LIMIT $3`,
		branchID, brandID, factReviews)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FactReview, error) {
		var v FactReview
		var at time.Time
		err := r.Scan(&v.Name, &v.Rating, &v.Text, &at)
		v.Date, v.Text = at.In(loc).Format("2006-01-02"), ellipsis(oneLine(v.Text), 280)
		return v, err
	})
}

// StoreFactsOf are the facts of a store's page in lang: the brand the slug
// names, as its "商家" tab shows them.
func (a *App) StoreFactsOf(ctx context.Context, slug, lang string) (*StoreFacts, error) {
	sf, err := a.Storefront(ctx, slug)
	if err != nil {
		return nil, err
	}
	if !IsLang(lang) {
		lang = "en"
	}
	if err := a.LocalizeStorefront(ctx, sf, lang); err != nil {
		return nil, err
	}
	return (&page{a: a, ctx: ctx, lang: lang}).storeFacts(sf, false)
}

// FactOption is one choice of the settings' lists, in the merchant's language.
type FactOption struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	// More: shown under "更多语言"
	More bool `json:"more,omitempty"`
}

// BranchFacts is the settings card "给顾客和 AI 看的资料" (§6.4).
type BranchFacts struct {
	StaffLangs []string     `json:"staff_langs"`
	Features   []string     `json:"features"`
	Langs      []FactOption `json:"langs"`
	Feats      []FactOption `json:"feats"`
}

// BranchFactsOf is what the store picked, and the choices in lang.
func (a *App) BranchFactsOf(ctx context.Context, branchID int64, lang string) (*BranchFacts, error) {
	out := &BranchFacts{}
	var country string
	err := a.DB.QueryRow(ctx, `SELECT staff_langs, features, upper(country_code) FROM branches WHERE id=$1 AND deleted_at IS NULL`, branchID).
		Scan(&out.StaffLangs, &out.Features, &country)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !IsLang(lang) {
		lang = "en"
	}
	p := &page{a: a, ctx: ctx, lang: lang}
	first := append(slices.Clone(staffLangsFirst), countryStaffLangs[country]...)
	for _, c := range first {
		out.Langs = append(out.Langs, FactOption{Code: c, Label: p.t("sys.seo.jb.lang." + c)})
	}
	for _, c := range StaffLangs {
		if !slices.Contains(first, c) {
			out.Langs = append(out.Langs, FactOption{Code: c, Label: p.t("sys.seo.jb.lang." + c), More: true})
		}
	}
	for _, c := range StoreFeatures {
		out.Feats = append(out.Feats, FactOption{Code: c, Label: p.t("sys.geo.ft." + c)})
	}
	return out, nil
}

// BranchFactsInput is what the settings card saves.
type BranchFactsInput struct {
	StaffLangs []string `json:"staff_langs"`
	Features   []string `json:"features"`
}

// SaveBranchFacts keeps the store's languages and features: only codes from
// the lists, each once; "none" only alone.
func (a *App) SaveBranchFacts(ctx context.Context, branchID int64, in BranchFactsInput, actor Actor) error {
	langs, err := pickCodes(in.StaffLangs, StaffLangs)
	if err != nil {
		return err
	}
	feats, err := pickCodes(in.Features, append(slices.Clone(StoreFeatures), "none"))
	if err != nil {
		return err
	}
	if slices.Contains(feats, "none") && len(feats) > 1 {
		return ErrValidation(`"none" cannot go with a feature`)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET staff_langs=$2, features=$3 WHERE id=$1 AND deleted_at IS NULL`, branchID, langs, feats)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, actor, "store_facts.saved", BranchFactsInput{StaffLangs: langs, Features: feats})
	})
}

// pickCodes are the codes of in that the list has, in the list's order; an
// unknown one is refused.
func pickCodes(in, list []string) ([]string, error) {
	out := []string{}
	for _, c := range in {
		if !slices.Contains(list, c) {
			return nil, ErrValidation("unknown choice " + c)
		}
	}
	for _, c := range list {
		if slices.Contains(in, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

func noNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// descShare is the share (0–100) of the products the page lists that say
// something about themselves (the merchant's check "商品描述", §9.1).
func descShare(items []*Item) int {
	if len(items) == 0 {
		return 0
	}
	n := 0
	for _, it := range items {
		if utf8.RuneCountInString(strings.TrimSpace(it.Description)) >= 4 {
			n++
		}
	}
	return n * 100 / len(items)
}
