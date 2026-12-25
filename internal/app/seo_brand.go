package app

// A head office brand's page for search engines (docs/CHAIN_DESIGN.md §8.3,
// §24.14; docs/SEO_DESIGN.md §6): one address, /mall/b/<slug>, whose first
// screen lists the brand's outlets, each a link to its own page. Each outlet
// keeps its own address and its own structured data (SEO_DESIGN's store
// page, unchanged); the brand is an Organization with the outlets as its
// subOrganization, and an outlet's page names the brand as its
// parentOrganization. The outlets are those the mall lists (MallBrand),
// in a fixed order: the page does not change with the time of day.

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var brandPagePath = regexp.MustCompile(`^/mall/b/([a-z0-9-]+)/?$`)

// brandBase is a head office brand's page in the mall, without a language.
func (a *App) brandBase(reqOrigin, slug string) string {
	return a.mallOrigin(reqOrigin) + "/mall/b/" + url.PathEscape(slug)
}

// brandOutlet is an outlet on its brand's page: as the mall lists it, and
// what decides how search engines are given it.
type brandOutlet struct {
	s       *MallStore
	pb      pageBrand
	home    string
	country string
	changed *time.Time
}

// brandOutlets is a head office brand's page (MallBrand, nowhere in
// particular) and its outlets search engines may be given, by city, district
// and name. BRAND_UNKNOWN when there is no such brand.
func (a *App) brandOutlets(ctx context.Context, slug, reqOrigin, lang string) (*MallBrandPage, []brandOutlet, error) {
	bp, err := a.MallBrand(ctx, slug, nil, lang)
	if err != nil {
		return nil, nil, err
	}
	ids := []int64{}
	for i := range bp.Outlets {
		if s := &bp.Outlets[i]; s.brand != nil {
			ids = append(ids, s.brand.ID)
		}
	}
	found := map[int64]brandOutlet{}
	err = rowsEach(ctx, a.DB, `SELECT `+pageBrandSel+`, coalesce(b.country_code, ''),
			(SELECT c.changed_at FROM seo_page_changes c WHERE c.branch_id = b.id)
		`+pageBrandFrom+` WHERE br.id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var x brandOutlet
		if err := r.Scan(x.pb.dest(&x.country, &x.changed)...); err != nil {
			return err
		}
		if !x.pb.Main {
			x.pb.Domain = "" // as scanPageBrand
		}
		found[x.pb.ID] = x
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	var out []brandOutlet
	for i := range bp.Outlets {
		s := &bp.Outlets[i]
		if s.brand == nil {
			continue
		}
		x, ok := found[s.brand.ID]
		if !ok || !x.pb.indexable() || x.pb.HireOnly {
			continue
		}
		x.s, x.home = s, a.home(&x.pb, reqOrigin)
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(x, y brandOutlet) int {
		return strings.Compare(x.s.City+"\x00"+x.s.District+"\x00"+x.s.Store+x.s.Slug, y.s.City+"\x00"+y.s.District+"\x00"+y.s.Store+y.s.Slug)
	})
	return bp, out, nil
}

// brandMinOutlets is how many outlets a brand's page lists before search
// engines are given it: with one, the outlet's own page says it all.
const brandMinOutlets = 2

// chainBrand is a head office brand's page (§8.3).
func (p *page) chainBrand(slug string) (*PageHead, error) {
	a := p.a
	if p.site.OwnSite() {
		// a store's own site is the store: the mall's addresses lead home
		return redirect(p.local("/")), nil
	}
	bp, outlets, err := a.brandOutlets(p.ctx, slug, p.reqOrigin, p.lang)
	var ae *Error
	if errors.As(err, &ae) && ae.Code == "BRAND_UNKNOWN" {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	base := a.brandBase(p.reqOrigin, bp.Slug)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(base, p.urlLang), Lang: p.lang, Kind: "brand"}
	var countries []string
	for _, o := range outlets {
		if !slices.Contains(countries, o.country) {
			countries = append(countries, o.country)
		}
	}
	langs := indexLangs(countries, nil)
	switch {
	case len(outlets) < brandMinOutlets:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(base, langs)
	}

	name := bp.Name
	if p.lang != "zh" && p.lang != "zh-Hant" && bp.NameEn != "" {
		name = bp.NameEn
	}
	// an outlet by its store's own name (一品湘 has several 一品湘s), as the
	// brand page in the app shows them
	outletName := func(s *MallStore) string { return firstOf(s.Store, s.NameTr, s.Name) }
	names := []string{}
	for i, o := range outlets {
		if i < 6 {
			names = append(names, outletName(o.s))
		}
	}
	h.Title = p.t("sys.seo.brand_title", "brand", name)
	h.Description = seoClip(p.t("sys.seo.brand_desc", "brand", name, "outlets", strings.Join(names, p.t("sys.seo.sep"))), p.lang)
	h.SiteName = p.t("sys.seo.brand")
	logo, cover := p.abs(bp.LogoURL), p.abs(bp.CoverURL)
	h.OGTitle, h.OGDescription, h.OGURL, h.OGImage = name, h.Description, h.Canonical, firstOf(cover, logo)

	// the page itself: 商城 › the brand, then its outlets
	crumbs := []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}}
	sub := p.t("sys.seo.brand_count", "n", strconv.Itoa(len(outlets)))
	// a real average of enough reviews, never the default score (rating.go)
	if bp.Rating != nil && !bp.RatingDefault && bp.recent >= seoMinReviews {
		sub += fmt.Sprintf(" · ★%.1f (%d)", *bp.Rating, bp.recent)
	}
	v := fsBrand{Crumbs: crumbs, Logo: logo, Name: name, Sub: sub, Intro: bp.Intro, OutletsLabel: p.t("sys.seo.brand_outlets")}
	subs := []any{}
	for _, o := range outlets {
		br := o.s.branch
		home := langURL(o.home, p.urlLang)
		line := strings.Join(nonEmpty(strings.Join(nonEmpty(o.s.District, o.s.City), " · "), br.Address), " · ")
		v.Outlets = append(v.Outlets, fsOutlet{Name: outletName(o.s), Href: home, Line: line,
			Hours: strings.Join(nonEmpty(p.services(br.DeliveryEnabled, br.PickupEnabled), p.hours(br.OpenTime, br.CloseTime)), " · ")})
		kind := firstOf(ldStoreTypes[br.BusinessType], ldServiceTypes[br.BusinessType], "Restaurant")
		subs = append(subs, map[string]any{"@type": kind, "@id": home + "#store", "name": outletName(o.s), "url": home})
	}
	h.Body = render(fsBrandTpl, v)

	// the structured data: the brand, its outlets, where it is in the mall
	org := map[string]any{"@type": "Organization", "@id": base + "#brand", "name": name, "url": h.Canonical}
	// the other of its names: the Chinese one on a page in English too
	// (review 5b80f72 B28a-10)
	for _, alt := range []string{bp.Name, bp.NameEn} {
		if alt != "" && alt != name {
			org["alternateName"] = alt
			break
		}
	}
	if logo != "" {
		org["logo"] = logo
	}
	if bp.Intro != "" {
		org["description"] = oneLine(bp.Intro)
	}
	if len(subs) > 0 {
		org["subOrganization"] = subs
	}
	mall := a.mallOrigin(p.reqOrigin)
	wp := map[string]any{"@type": "WebPage", "@id": h.Canonical, "url": h.Canonical, "name": h.Title, "inLanguage": hreflang(p.lang),
		"about": map[string]any{"@id": base + "#brand"}}
	crumbLD := breadcrumbs([]fsLink{{Text: crumbs[0].Text, Href: mall + crumbs[0].Href}, {Text: name, Href: h.Canonical}})
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{org, wp, crumbLD}}
	return h, nil
}

// brandParent is what an outlet's page says of its head office brand
// (docs/CHAIN_DESIGN.md §8.3): a fact linking to the brand's page and the
// brand as the store's parentOrganization. Nothing when the store is not an
// outlet, or the brand has one outlet.
func (p *page) brandParent(sf *Storefront) (*fsFact, map[string]any) {
	c := sf.Chain
	if c == nil || c.Outlets < brandMinOutlets {
		return nil, nil
	}
	// the outlets the brand's page lists, not those selling: with fewer
	// than it takes, that page is not listed and the store does not point
	// at it (review 5b80f72 B28a-12)
	_, outlets, err := p.a.brandOutlets(p.ctx, c.Slug, p.reqOrigin, p.lang)
	if err != nil {
		var ae *Error
		if !errors.As(err, &ae) {
			log.Printf("seo: the outlets of brand %s: %v", c.Slug, err)
		}
		return nil, nil
	}
	if len(outlets) < brandMinOutlets {
		return nil, nil
	}
	n := len(outlets)
	name := c.Name
	if p.lang != "zh" && p.lang != "zh-Hant" && c.NameEn != "" {
		name = c.NameEn
	}
	base := p.a.brandBase(p.reqOrigin, c.Slug)
	href := langURL(base, p.urlLang)
	return &fsFact{Label: p.t("sys.seo.brand_of"), Text: name + " · " + p.t("sys.seo.brand_count", "n", strconv.Itoa(n)), Href: template.URL(href)},
		map[string]any{"@type": "Organization", "@id": base + "#brand", "name": name, "url": href}
}

// brandURLs are the head office brands' pages search engines are given
// (sitemap-stores.xml): those listing at least brandMinOutlets outlets.
func (a *App) brandURLs(ctx context.Context, reqOrigin string) ([]smURL, error) {
	var slugs []string
	err := rowsEach(ctx, a.DB, `SELECT c.slug FROM chain_brands c JOIN merchants m ON m.id = c.merchant_id
		WHERE c.status = 'active' AND m.deleted_at IS NULL AND m.status = 'active' ORDER BY c.id LIMIT 5000`, nil, func(r pgx.Rows) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		slugs = append(slugs, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var urls []smURL
	for _, slug := range slugs {
		_, outlets, err := a.brandOutlets(ctx, slug, reqOrigin, "en")
		// gone between the two reads; any other trouble is not hidden by
		// leaving the brand out (review 5b80f72 B28a-16)
		var ae *Error
		if errors.As(err, &ae) && ae.Code == "BRAND_UNKNOWN" {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(outlets) < brandMinOutlets {
			continue
		}
		var countries []string
		var changed *time.Time
		for _, o := range outlets {
			if !slices.Contains(countries, o.country) {
				countries = append(countries, o.country)
			}
			if o.changed != nil && (changed == nil || o.changed.After(*changed)) {
				changed = o.changed
			}
		}
		loc := a.brandBase(reqOrigin, slug)
		urls = append(urls, smURL{Loc: loc, LastMod: changed, Alts: alternates(loc, indexLangs(countries, nil))})
	}
	return urls, nil
}

type fsOutlet struct{ Name, Href, Line, Hours string }

type fsBrand struct {
	Crumbs                 []fsLink
	Logo, Name, Sub, Intro string
	OutletsLabel           string
	Outlets                []fsOutlet
}

var fsBrandTpl = fsTemplate("brand", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<header class="fs-head">
{{if .Logo}}<img class="fs-logo" src="{{.Logo}}"{{with small .Logo}} srcset="{{.}}" sizes="64px"{{end}} alt="" width="64" height="64">{{end}}
<div><h1>{{.Name}}</h1>
<p class="fs-sub">{{.Sub}}</p></div>
</header>
{{if .Intro}}<p class="fs-text">{{.Intro}}</p>{{end}}
<section><h2>{{.OutletsLabel}}</h2><ul class="fs-links">
{{range .Outlets}}<li><a href="{{.Href}}">{{.Name}}</a>{{if .Line}}<p>{{.Line}}</p>{{end}}{{if .Hours}}<p>{{.Hours}}</p>{{end}}</li>{{end}}
</ul></section>
</main>`)
