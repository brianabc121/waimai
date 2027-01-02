package app

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strings"
)

// 到店服务 for search engines (docs/MALL_LISTS_DESIGN.md §2, docs/SEO_DESIGN.md):
// /services with the stores people write about most, each a link to its
// page. A crawler is nowhere, so the stores are of every city and no free
// time is looked up.

const seoServiceMax = 30

// serviceStores are the n stores with the most reviews, with their lines
// and names, and the countries the service stores are in.
func (a *App) serviceStores(ctx context.Context, n int, lang string) (list []*MallService, countries []string, err error) {
	list, err = a.mallServiceFind(ctx, MallServiceQuery{anywhere: true, Lang: lang}, &MallServiceList{})
	if err != nil {
		return nil, nil, err
	}
	for _, s := range list {
		if c := s.branch.CountryCode; !slices.Contains(countries, c) {
			countries = append(countries, c)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Reviews > list[j].Reviews })
	if len(list) > n {
		list = list[:n]
	}
	if len(list) == 0 {
		return nil, countries, nil
	}
	if list, err = a.mallServiceItems(ctx, list); err != nil {
		return nil, nil, err
	}
	return list, countries, a.mallServiceNames(ctx, list, lang)
}

func (p *page) serviceList() (*PageHead, error) {
	if p.site.OwnSite() {
		return redirect(p.local("/")), nil
	}
	list, countries, err := p.a.serviceStores(p.ctx, seoServiceMax, p.lang)
	if err != nil {
		return nil, err
	}
	base := p.a.mallOrigin(p.reqOrigin) + "/services"
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(base, p.urlLang), Lang: p.lang}
	v := fsPlace{H1: p.t("sys.seo.services_h1"), Intro: p.t("sys.seo.services_desc"),
		Crumbs: []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}}}
	zh := p.lang == "zh" || p.lang == "zh-Hant"
	name := func(tr, own, en string) string {
		if !zh && tr == "" && en != "" {
			return en
		}
		return firstOf(tr, own)
	}
	for _, s := range list {
		// the first service, and its own price: the page has the others
		l := s.Lines[0]
		v.Items = append(v.Items, fsPlaceItem{Name: name(s.NameTr, s.Name, s.NameEn), Href: p.local("/mall/s/" + s.Slug), Img: firstOf(s.LogoURL, s.CoverURL),
			Line: strings.Trim(s.City+" · "+name(l.NameTr, l.Name, l.NameEn), " ·"), Price: offerMoney(l.Price, s.Currency)})
	}
	langs := indexLangs(countries, nil)
	switch {
	case len(list) == 0:
		v.None = p.t("sys.seo.services_none")
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(base, langs)
	}
	brand := p.t("sys.seo.brand")
	h.Title, h.Description = v.H1+" - "+brand, seoClip(v.Intro, p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	h.Body = render(fsPlaceTpl, v)
	return h, nil
}
