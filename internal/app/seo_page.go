package app

// The head and the first screen of a public page (docs/SEO_DESIGN.md §5–§7):
// its status (404, 410, 301), the address search engines should know it by,
// whether to index it, its title and description in the page's language,
// its addresses in the other languages (hreflang), what chat apps show, the
// structured data, and the page itself in plain HTML, which the app replaces
// when its scripts are in. Everyone gets the same page: people, search
// engines, AI crawlers that run no script, chat apps.
//
// Prices are read, never worked out: the brand's price of each product, as
// the store page shows it, from StorefrontOf (§7.3; AGENTS.md).

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// PageHead is what the server says about a public page.
type PageHead struct {
	Status int
	// Location is where a 301 sends the visitor: a path on this host or
	// another host's address.
	Location string
	// Canonical is the address search engines should know the page by.
	Canonical string
	// Robots is "" (index) or what the page asks of search engines.
	Robots string
	// Lang is the language the page is in; Title and Description are for
	// search results; Alternates are the page in the other languages
	// search engines are given, and the one without a language.
	Lang        string
	Title       string
	Description string
	Alternates  []PageAlt
	// What chat apps and social sites show for a link (Open Graph).
	OGTitle, OGDescription, OGImage, OGURL, SiteName string
	// JSONLD is the structured data; Body the page's first screen, and
	// Preload its largest picture, fetched before the scripts.
	JSONLD  any
	Body    string
	Preload string
	// Verify are the codes Google and Bing check the site by (on the
	// mall's home only, §9.3): meta name → code.
	Verify map[string]string
	// OGType is og:type ("" is "website"); Article its times and section
	// when the page is a news article; LargeImages asks search engines to
	// show its pictures large (news pages, NEWS_DESIGN §10).
	OGType      string
	Article     *OGArticle
	LargeImages bool
	// Kind is what sort of page it is (store, mall, city, jobs, job,
	// market, plaza, post, news) and BrandID the store's brand on a store's
	// page: what AI visits and crawler reads are counted by (GEO_DESIGN §5).
	Kind    string
	BrandID int64
	// Facts are what a store's page says about it (docs/GEO_DESIGN.md §6):
	// the merchant's "AI 读到的本店资料" shows them.
	Facts *StoreFacts
	// person is the handle of a person's page, and privacy what their
	// settings were when it was made: a page kept for a while is made again
	// once they change (review 2e50bcc M06; PageCurrent).
	person, privacy string
	// now: the page is never kept, it is made again each time (a payment
	// link, which its owner may change at any moment)
	now bool
}

// OGArticle is what a news page tells chat apps and search engines about
// when it was written and changed.
type OGArticle struct {
	Published time.Time
	Modified  *time.Time
	Section   string
}

// personPrivacySQL is what decides what a person's page shows: who may see
// it, whether search engines may, what is shown, and whether the person left.
const personPrivacySQL = `SELECT concat_ws('|', p.visibility, p.search_ok, p.show_city, p.show_stores, p.off_at IS NOT NULL,
		c.closed_at IS NOT NULL, c.nickname, c.avatar_at)
	FROM community_profiles p JOIN customers c ON c.id = p.customer_id WHERE p.handle = $1`

// personPrivacy is a person's settings as personPrivacySQL reads them; ""
// when there is no such person.
func (a *App) personPrivacy(ctx context.Context, handle string) (string, error) {
	var out string
	err := a.DB.QueryRow(ctx, personPrivacySQL, handle).Scan(&out)
	if isNoRows(err) {
		return "", nil
	}
	return out, err
}

// PageCurrent says whether a page kept since it was made may still be
// served: a person's page only while their settings are as they were then, a
// payment link never.
// It reads the database, so every server of the site agrees.
func (a *App) PageCurrent(ctx context.Context, h *PageHead) bool {
	if h == nil || h.person == "" {
		return h == nil || !h.now
	}
	now, err := a.personPrivacy(ctx, h.person)
	return err == nil && now == h.privacy
}

const (
	robotsNoIndex       = "noindex"
	robotsNoIndexFollow = "noindex, follow"
)

var (
	jobPath  = regexp.MustCompile(`^/jobs/([0-9]+)/?$`)
	postPath = regexp.MustCompile(`^/p/([0-9]+)/?$`)
	// publicPagePath are the pages PageHead answers, with or without a
	// language; deploy/nginx.conf sends the same ones to /__page.
	publicPagePath = regexp.MustCompile(`^(/(zh-Hant|zh|en|th|vi|fr|ar|es|ru|ja|my|km))?(/((mall/)?s/[^/]+(/offers)?|offers|jobs(/[0-9]+)?|p/[0-9]+|mall/[a-z]{2}(/[a-z0-9-]+(/[a-z0-9_-]+)?)?|mall/b/[a-z0-9-]+|jobs/[a-z]{2}/[a-z0-9-]+(/[a-z0-9_-]+)?|market(/[0-9]+|/[a-z]{2}/[a-z0-9-]+(/[a-z0-9_-]+)?)?|plaza(/[a-z]{2}/[a-z0-9-]+)?|u/[a-z0-9]{3,40}|pay/[a-z0-9]{16}|news(/[0-9]+|/author/[a-z0-9-]+|/about|/policy|/topic/[a-z0-9-]+|/china|/world|/[a-z]{2}(/[a-z0-9-]+)?)?|ship(/[a-z]{2})?|services|events(/[A-Za-z0-9]{8}|/[a-z]{2}/[a-z0-9-]+)?|homes(/[A-Za-z0-9]{8}|/b/[A-Za-z0-9]{8}|/(rent|sale|biz)/[a-z]{2}/[a-z0-9-]+(/(studio|1br|2br|3br))?)?|rates(/about|/[a-zA-Z]{3}-[a-zA-Z]{3})?|directory(/[A-Za-z0-9]{8}|/[a-z]{2}/[a-z0-9-]+(/[a-z][a-z0-9-]{1,30})?)?)?/?)?$`)
	// shipPath is 寄快递, the comparison of forwarders (docs/PARCEL_DESIGN.md §4.1), for a country or all
	shipPath = regexp.MustCompile(`^/ship(/([a-z]{2}))?/?$`)
)

// IsPublicPage says whether the server answers the page at path with its
// head and first screen (PageHead).
func IsPublicPage(path string) bool { return publicPagePath.MatchString(path) }

// page is one request for a public page.
type page struct {
	a         *App
	ctx       context.Context
	site      *Site
	host      string
	reqOrigin string
	origin    string // the address this host's pages are known by
	u         *url.URL
	urlLang   string // the language in the address; "" for none
	rest      string // the path without it
	lang      string // the language the page is shown in
	unsaid    bool   // nothing said which: a chat app reading a link, mostly
}

// PageHead is the head of the public page at uri (a path with its query) on
// host: a store's page and its offers page, the old link /s/<slug>, the
// mall's home, the jobs channel, a job, a store's post; each also with a
// language in front (/th/…). nil for anything else. reqOrigin is the
// request's scheme and host; visitorLang the language the visitor reads (for
// an address without one).
func (a *App) PageHead(ctx context.Context, reqOrigin, host, uri, visitorLang string) (*PageHead, error) {
	ctx = withCityMemo(ctx)
	u, err := url.Parse(uri)
	if err != nil {
		return nil, nil
	}
	urlLang, rest := splitLang(u.Path)
	m := linkPagePath.FindStringSubmatch(rest)
	jm := jobPath.FindStringSubmatch(rest)
	pm := postPath.FindStringSubmatch(rest)
	jobs := strings.TrimSuffix(rest, "/") == "/jobs"
	mp := mallPlacePath.FindStringSubmatch(rest)
	jp := jobsPlacePath.FindStringSubmatch(rest)
	// what customers write (fourth batch)
	market := strings.TrimSuffix(rest, "/") == "/market"
	kp := marketPlacePath.FindStringSubmatch(rest)
	lm := listingPath.FindStringSubmatch(rest)
	zp := plazaPath.FindStringSubmatch(rest)
	up := personPath.FindStringSubmatch(rest)
	nw := newsPagePath.FindStringSubmatch(rest)
	sp := shipPath.FindStringSubmatch(rest)
	services := strings.TrimSuffix(rest, "/") == "/services"
	bm := brandPagePath.FindStringSubmatch(rest)
	// 活动召集 (docs/MEETUP_DESIGN.md §11)
	ep := meetupPagePath.FindStringSubmatch(rest)
	ec := eventsPath.FindStringSubmatch(rest)
	// 汇率 (docs/EXCHANGE_RATE_DESIGN.md §14; fx_seo.go)
	xr := fxPagePath.FindStringSubmatch(rest)
	// 黄页 (docs/YELLOW_PAGES_DESIGN.md §14)
	yp := ypPagePath.FindStringSubmatch(rest)
	yd := ypDirPath.FindStringSubmatch(rest)
	// 让 TA 帮忙付款 (docs/PAY_FOR_ME_DESIGN.md §4; pay_asks_seo.go)
	fp := payAskPagePath.FindStringSubmatch(rest)
	// 房屋 (docs/HOMES_DESIGN.md §15; homes_seo.go)
	hp := housePagePath.FindStringSubmatch(rest)
	hb := houseBuildingPath.FindStringSubmatch(rest)
	hc := homesPath.FindStringSubmatch(rest)
	if m == nil && jm == nil && pm == nil && !jobs && mp == nil && jp == nil && !market && kp == nil && lm == nil && zp == nil && up == nil && nw == nil && sp == nil && !services && bm == nil &&
		ep == nil && ec == nil && xr == nil && yp == nil && yd == nil && hp == nil && hb == nil && hc == nil && fp == nil {
		return nil, nil
	}
	site, err := a.SiteFor(ctx, host)
	if err != nil {
		return nil, err
	}
	p := &page{a: a, ctx: ctx, site: site, host: host, reqOrigin: reqOrigin, origin: a.hostOrigin(site, host, reqOrigin),
		u: u, urlLang: urlLang, rest: rest, lang: urlLang}
	if p.lang == "" {
		p.lang = visitorLang
	}
	p.unsaid = p.lang == ""
	if !IsLang(p.lang) {
		p.lang = "en"
	}
	var h *PageHead
	kind := ""
	switch {
	case m != nil:
		kind = "store"
		h, err = p.store(m[1])
	case jobs:
		kind = "jobs"
		h, err = p.jobs()
	case jm != nil:
		kind = "job"
		id, _ := strconv.ParseInt(jm[1], 10, 64)
		h, err = p.job(id)
	case mp != nil:
		kind = "city"
		h, err = p.placePage("mall", mp)
	case jp != nil:
		kind = "jobs"
		h, err = p.placePage("jobs", jp)
	case market:
		kind = "market"
		h, err = p.marketHome()
	case kp != nil:
		kind = "market"
		h, err = p.placePage("market", kp)
	case lm != nil:
		kind = "market"
		id, _ := strconv.ParseInt(lm[1], 10, 64)
		h, err = p.listing(id)
	case zp != nil:
		kind = "plaza"
		h, err = p.plaza(zp[1], zp[2])
	case up != nil:
		kind = "plaza"
		h, err = p.person(up[1])
	case nw != nil:
		kind = "news"
		h, err = p.news(nw)
	case sp != nil:
		kind = "ship"
		h, err = p.ship(sp[2])
	case services:
		kind = "services"
		h, err = p.serviceList()
	case bm != nil:
		kind = "brand"
		h, err = p.chainBrand(bm[1])
	case ep != nil:
		kind = "plaza"
		h, err = p.meetup(ep[1])
	case ec != nil:
		kind = "plaza"
		h, err = p.events(ec[2], ec[3])
	case xr != nil:
		kind = "rates"
		h, err = p.fxPage(xr)
	case yp != nil:
		kind = "plaza"
		h, err = p.ypEntryPage(yp[1])
	case yd != nil:
		kind = "plaza"
		h, err = p.ypDirPage(yd[2], yd[3], yd[5])
	case fp != nil:
		kind = "other"
		h, err = p.payAsk(fp[1])
	case hp != nil:
		kind = "plaza"
		h, err = p.house(hp[1])
	case hb != nil:
		kind = "plaza"
		h, err = p.houseBuilding(hb[1])
	case hc != nil:
		kind = "plaza"
		h, err = p.homes(hc[2], hc[3], hc[4], hc[6])
	default:
		kind = "post"
		id, _ := strconv.ParseInt(pm[1], 10, 64)
		h, err = p.post(id)
	}
	if err != nil || h == nil {
		return h, err
	}
	if h.Kind == "" {
		h.Kind = kind
	}
	if a.SiteNoIndex() {
		h.Robots = robotsNoIndex
	}
	if h.Robots != "" {
		h.Alternates = nil
	}
	h.Body, err = a.onlyMadeSmalls(ctx, h.Body)
	return h, err
}

func (p *page) t(key string, args ...string) string { return p.a.sysText(p.ctx, p.lang, key, args...) }

// local is a path on this host in the address's language: /th/jobs.
func (p *page) local(path string) string {
	if p.urlLang == "" {
		return path
	}
	if path == "/" {
		return "/" + p.urlLang + "/"
	}
	return "/" + p.urlLang + path
}

// unlocal is a path p.local made, without the language again: the one in
// the structured data, which names the canonical page. With no language in
// the address, the path is as it is (its "/" stays; review 5b80f72 B28a-1).
func (p *page) unlocal(href string) string {
	if p.urlLang == "" {
		return href
	}
	rest, ok := strings.CutPrefix(href, "/"+p.urlLang)
	switch {
	case !ok:
		return href
	case rest == "":
		return "/"
	case rest[0] == '/' || rest[0] == '?':
		return rest
	}
	return href
}

// query is the address's query with its "?", or "".
func (p *page) query() string {
	if p.u.RawQuery == "" {
		return ""
	}
	return "?" + p.u.RawQuery
}

// self is this page's own address, without its query.
func (p *page) self() string { return p.origin + p.u.EscapedPath() }

func (p *page) abs(s string) string {
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return p.origin + s
	}
	return s
}

func gonePage(status int) *PageHead { return &PageHead{Status: status, Robots: robotsNoIndex} }

func redirect(to string) *PageHead {
	return &PageHead{Status: http.StatusMovedPermanently, Location: to}
}

// ---- a store ----

func (p *page) store(slug string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	offers := strings.HasSuffix(strings.TrimSuffix(p.rest, "/"), "/offers")
	old := slug != "" && !strings.HasPrefix(p.rest, "/mall/") // the old link /s/<slug>
	tail := "/"
	if offers {
		tail = "/offers"
	}
	if p.site.OwnSite() {
		if slug != "" {
			// the mall's addresses are not on a store's own page: its home
			if old {
				return redirect(p.local(tail) + p.query()), nil
			}
			return redirect(p.local("/")), nil
		}
		b, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, p.site.Store.BrandID))
		if err == ErrNotFound {
			return gonePage(http.StatusGone), nil
		}
		if err != nil {
			return nil, err
		}
		// its main brand switched off: gone, as in the mall (review 5b80f72 B28a-8)
		if !b.Active {
			return gonePage(http.StatusGone), nil
		}
		return p.storePage(b, offers)
	}
	if slug == "" {
		// a store's number page whose store is gone shows the mall
		if no, ok := storeNoOf(normHost(p.host), a.siteDomain()); ok {
			var was bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE store_no=$1)`, no).Scan(&was); err != nil {
				return nil, err
			}
			if was {
				return gonePage(http.StatusGone), nil
			}
			return gonePage(http.StatusNotFound), nil
		}
		if offers {
			// only a store's own page has /offers
			return &PageHead{Status: http.StatusOK, Robots: robotsNoIndexFollow}, nil
		}
		return p.mallHome()
	}
	b, moved, wasThere, err := a.slugTarget(ctx, slug)
	if err != nil {
		return nil, err
	}
	switch {
	case moved != "":
		to := strings.Replace(p.u.Path, "/s/"+slug, "/s/"+url.PathEscape(moved), 1)
		return redirect(to + p.query()), nil
	case b == nil && wasThere:
		return gonePage(http.StatusGone), nil
	case b == nil:
		return gonePage(http.StatusNotFound), nil
	case !b.Active:
		// a brand the store stopped (§5.4)
		return gonePage(http.StatusGone), nil
	}
	if old {
		// the link merchants used to share: their own page, or the store in
		// the mall while the platform has no domain for those pages; adding
		// to an order stays in the mall (web/src/router.ts oldStoreLink)
		if !p.u.Query().Has("append") {
			if home := a.home(b, p.reqOrigin); !strings.Contains(home, "/mall/s/") {
				return redirect(strings.TrimSuffix(langURL(home, p.urlLang), "/") + tail + p.query()), nil
			}
		}
		to := "/mall/s/" + url.PathEscape(b.Slug)
		if offers {
			to += "/offers"
		}
		return redirect(p.local(to) + p.query()), nil
	}
	return p.storePage(b, offers)
}

// storePage is a brand's page (§6.2, §7.1, §7.2): on its own site, or in the
// mall pointing at it.
func (p *page) storePage(b *pageBrand, offers bool) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	home := a.home(b, p.reqOrigin)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(home, p.urlLang), Lang: p.lang, Kind: "store", BrandID: b.ID}
	sf, err := a.StorefrontOf(ctx, b.Slug, b.ID)
	if err != nil {
		return nil, err
	}
	if err := a.LocalizeStorefront(ctx, sf, p.lang); err != nil {
		return nil, err
	}
	br := sf.Branch
	langs := indexLangs([]string{br.CountryCode}, br.MenuLangsOff)
	switch {
	case offers:
		// changes with the offers and needs signing in to use (§5.1)
		h.Canonical, h.Robots = "", robotsNoIndexFollow
	case !b.indexable() || p.u.Query().Has("try"):
		h.Robots = robotsNoIndex
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		// a language search engines are not given for this store (§5.3)
		h.Robots = robotsNoIndex
	}
	here := h.Canonical != "" && strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/")
	if here {
		h.Alternates = alternates(home, langs)
	}

	name := firstOf(br.NameTr, br.Name)
	in := ""
	if place := firstOf(br.District, br.City); place != "" {
		in = p.t("sys.seo.store_in", "place", place)
	}
	if b.HireOnly {
		return p.hireOnlyPage(h, b, sf, name, in, here)
	}
	if b.HomesOnly {
		// a real estate agent (docs/HOMES_DESIGN.md §23.9; homes_seo.go)
		return p.homesOnlyPage(h, b, sf, name, in, here)
	}
	services := p.services(br.DeliveryEnabled, br.PickupEnabled)
	hours := p.hours(br.OpenTime, br.CloseTime)
	items := storeItems(sf)
	switch {
	case services != "":
		h.Title = p.t("sys.seo.store_title", "store", name, "in", in, "services", services)
		h.Description = p.t("sys.seo.store_desc", "store", name, "in", in, "services", services, "hours", hours)
	case br.SellsServices():
		// a store that only takes bookings (docs/BOOKING_DESIGN.md §13)
		h.Title = p.t("sys.seo.svc_title", "store", name, "in", in)
		h.Description = p.t("sys.seo.svc_desc", "store", name, "in", in, "hours", hours)
		items = svcItems(sf)
	default:
		h.Title = name + in
		h.Description = p.t("sys.seo.store_desc_plain", "store", name, "in", in, "hours", hours)
	}
	if top := topItems(items, 3); len(top) > 0 {
		h.Description += " " + p.t("sys.seo.top", "items", strings.Join(top, p.t("sys.seo.sep")))
	}
	h.Description = seoClip(h.Description, p.lang)
	h.SiteName = name
	if !p.site.OwnSite() {
		h.SiteName = p.t("sys.seo.brand")
	}

	// what chat apps show: the store, or the product the link is about
	h.OGTitle, h.OGDescription, h.OGURL = name, h.Description, firstOf(h.Canonical, p.self())
	prev, err := a.LinkPreview(ctx, p.origin, p.host, p.rest+p.query(), p.lang)
	if err != nil {
		return nil, err
	}
	if prev != nil {
		h.OGTitle, h.OGDescription, h.OGImage = prev.Title, prev.Description, prev.Image
		if p.u.Query().Has("item") && prev.Title != name {
			// a product's link: its name and price, here and in the title
			h.Title, h.Description, h.OGURL = prev.Title, prev.Description, p.origin+p.u.RequestURI()
		}
	}

	kinds, cuisine, err := a.storeKinds(ctx, br.ID, p.lang)
	if err != nil {
		return nil, err
	}
	posts, err := a.pagePosts(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	jobs, err := a.StoreJobs(ctx, b.Slug)
	if err != nil {
		return nil, err
	}
	logo, cover := p.abs(sf.Logo), p.abs(sf.Cover)
	// the picture at the top of the page is the one the slides open with: a
	// video's cover, else the first promotional picture (a video itself is not
	// one), else the store's cover (review 5b80f72 B28a-11, P11)
	hero := cover
	for _, m := range sf.Media {
		if m.PosterURL != "" {
			hero = p.abs(m.PosterURL)
			break
		}
		if m.Kind == "image" || m.Kind == "gif" {
			hero = p.abs(m.URL)
			break
		}
	}
	h.Preload = hero

	// the page itself
	v := fsStore{Name: name, Place: strings.Join(nonEmpty(br.District, br.City), " · "), Kinds: strings.Join(kinds, " · "),
		Hero: hero, Logo: logo, Notice: firstOf(br.NoticeTr, br.Notice), Intro: firstOf(br.IntroTr, br.Intro), SoldOut: p.t("sys.seo.mx.sold_out")}
	var crumbs []fsLink // in the mall: 商城 › 马卡蒂 › the store
	if !p.site.OwnSite() {
		crumbs = []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}}
		city, err := a.branchCity(ctx, br.ID)
		if err != nil {
			return nil, err
		}
		rules, err := a.seoRules(ctx)
		if err != nil {
			return nil, err
		}
		if city != nil && city.listed(rules) {
			crumbs = append(crumbs, fsLink{Text: city.nameIn(p.lang), Href: p.local(cityPath("mall", city.Country, city.Slug, ""))})
		}
		v.Crumbs = crumbs
	}
	if sf.Rating.forSEO() {
		v.Rating = fmt.Sprintf("★%.1f (%d)", sf.Rating.Average, sf.Rating.Recent)
	}
	// the glance, the facts and what customers wrote (GEO_DESIGN §6.2, §6.3)
	facts, err := p.storeFacts(sf, true)
	if err != nil {
		return nil, err
	}
	h.Facts, v.Glance = facts, facts.Glance
	v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.hours"), Text: hours})
	if services != "" {
		v.Facts = append(v.Facts, fsFact{Text: services})
	}
	if br.Address != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.address"), Text: br.Address})
	}
	if br.Phone != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.phone"), Text: phoneShown(br.Phone, br.PhoneExt, p.lang), Href: telHref(br.Phone)})
	}
	// an outlet: its head office brand's page (docs/CHAIN_DESIGN.md §8.3)
	brandFact, parent := p.brandParent(sf)
	if brandFact != nil {
		v.Facts = append(v.Facts, *brandFact)
	}
	// its entry in the directory, the two linking each other (docs/YELLOW_PAGES_DESIGN.md HY64)
	if code, err := a.storeYpCode(ctx, b.ID); err != nil {
		return nil, err
	} else if code != "" {
		v.Facts = append(v.Facts, p.ypStoreFact(code))
	}
	for _, f := range facts.Facts {
		x := fsFact{Label: f.Label, Text: f.Text}
		if f.book {
			// the booking page, beside the store's page
			x.Href = bookHref(firstOf(h.Canonical, p.self()))
		}
		v.Facts = append(v.Facts, x)
	}
	if len(facts.reviews) > 0 {
		v.ReviewsLabel = p.t("sys.geo.reviews")
		for _, r := range facts.reviews {
			stars := max(1, min(5, r.Rating))
			v.Reviews = append(v.Reviews, fsReview{Stars: strings.Repeat("★", stars) + strings.Repeat("☆", 5-stars),
				Name: r.Name, Date: r.Date, Text: r.Text})
		}
	}
	from := p.t("sys.seo.cm.from")
	pics := 0
	for _, c := range sf.Categories {
		sec := fsSection{Name: firstOf(c.NameTr, c.Name)}
		for i := range c.Items {
			it := &c.Items[i]
			svc := facts.svc != nil && bookable(it)
			if !it.DeliveryAvailable && !it.PickupAvailable && !svc {
				continue
			}
			x := fsItem{Name: firstOf(it.NameTr, it.Name), Price: offerMoney(it.Price, br.Currency), Desc: oneLine(firstOf(it.DescriptionTr, it.Description)), SoldOut: it.SoldOut}
			if m := svcMinutes(it); svc && m > 0 {
				x.Desc = strings.Join(nonEmpty(p.t("sys.seo.minutes", "n", fmt.Sprint(m)), x.Desc), " · ")
			}
			if priceFrom(it) || svc && svcFrom(it) {
				x.Price += " " + from
			}
			if it.ImageURL != "" && pics < 6 {
				x.Img, pics = p.abs(it.ImageURL), pics+1
			}
			sec.Items = append(sec.Items, x)
		}
		if len(sec.Items) > 0 {
			v.Sections = append(v.Sections, sec)
		}
	}
	if len(posts) > 0 {
		v.PostsLabel = p.t("sys.seo.ps.nav")
		for _, x := range posts {
			v.Posts = append(v.Posts, fsLink{Text: ellipsis(oneLine(x.body), 60), Href: p.local(fmt.Sprintf("/p/%d", x.id))})
		}
	}
	if len(jobs) > 0 {
		v.JobsLabel = p.t("sys.seo.jb.store_jobs")
		for _, j := range jobs {
			v.Jobs = append(v.Jobs, fsLink{Text: j.Title + " · " + p.pay(j.PayMin, j.PayMax, j.PayUnit, j.Currency), Href: p.local(fmt.Sprintf("/jobs/%d", j.ID))})
		}
	}
	h.Body = render(fsStoreTpl, v)

	// the structured data: the store on its address; in the mall, where it is
	switch {
	case offers:
	case here:
		h.JSONLD = p.storeLD(h, b, sf, facts, cuisine, logo, cover, parent)
	case !p.site.OwnSite():
		var ld []fsLink
		for _, c := range crumbs {
			ld = append(ld, fsLink{Text: c.Text, Href: a.mallOrigin(p.reqOrigin) + c.Href})
		}
		h.JSONLD = breadcrumbs(append(ld, fsLink{Text: name, Href: p.self()}))
	}
	return h, nil
}

// hireOnlyPage is the small page of a merchant who only hires
// (docs/OPEN_HIRING_DESIGN.md §5.3, §10): its name, industry and district,
// what it says of itself and the jobs it has out; no hours, no goods. Its
// structured data is the organization; the jobs carry JobPosting.
func (p *page) hireOnlyPage(h *PageHead, b *pageBrand, sf *Storefront, name, in string, here bool) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	br := sf.Branch
	jobs, err := a.StoreJobs(ctx, b.Slug)
	if err != nil {
		return nil, err
	}
	industry := p.t("sys.seo.ind." + IndustryOf(br.BusinessType))
	h.Title = name + in + " · " + p.t("sys.seo.ho.hiring")
	titles := make([]string, 0, 3)
	for _, j := range jobs {
		if len(titles) < 3 {
			titles = append(titles, j.Title)
		}
	}
	h.Description = p.t("sys.seo.ho.desc", "store", name, "in", in, "industry", industry)
	if len(titles) > 0 {
		h.Description += " " + p.t("sys.seo.ho.jobs", "jobs", strings.Join(titles, p.t("sys.seo.sep")))
	}
	if intro := oneLine(firstOf(br.IntroTr, br.Intro)); intro != "" {
		h.Description += " " + intro
	}
	h.Description = seoClip(h.Description, p.lang)
	h.SiteName = name
	if !p.site.OwnSite() {
		h.SiteName = p.t("sys.seo.brand")
	}
	logo, cover := p.abs(sf.Logo), p.abs(sf.Cover)
	h.OGTitle, h.OGDescription, h.OGURL, h.OGImage = name, h.Description, firstOf(h.Canonical, p.self()), firstOf(cover, logo)
	h.Preload = cover

	v := fsStore{Name: name, Place: strings.Join(nonEmpty(br.District, br.City), " · "), Kinds: industry,
		Hero: cover, Logo: logo, Intro: firstOf(br.IntroTr, br.Intro)}
	var crumbs []fsLink // in the mall: 招聘 › the merchant
	if !p.site.OwnSite() {
		crumbs = []fsLink{{Text: p.t("sys.seo.jb.title"), Href: p.local("/jobs")}}
		v.Crumbs = crumbs
	}
	v.Facts = append(v.Facts, fsFact{Text: p.t("sys.seo.ho.merchant")})
	if br.Address != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.address"), Text: br.Address})
	}
	v.JobsLabel = p.t("sys.seo.jb.store_jobs")
	for _, j := range jobs {
		v.Jobs = append(v.Jobs, fsLink{Text: j.Title + " · " + p.pay(j.PayMin, j.PayMax, j.PayUnit, j.Currency), Href: p.local(fmt.Sprintf("/jobs/%d", j.ID))})
	}
	h.Body = render(fsStoreTpl, v)

	switch {
	case here:
		org := map[string]any{"@type": "Organization", "@id": h.Canonical + "#org", "name": name, "url": h.Canonical}
		if br.NameEn != "" && br.NameEn != name {
			org["alternateName"] = br.NameEn
		}
		if logo != "" {
			org["logo"] = logo
		}
		if same, err := a.brandSameAs(ctx, b.ID); err == nil && len(same) > 0 {
			org["sameAs"] = same
		}
		addr := map[string]any{"@type": "PostalAddress"}
		for k, v := range map[string]string{"streetAddress": br.Address, "addressLocality": br.City, "addressRegion": br.Province,
			"postalCode": br.PostalCode, "addressCountry": br.CountryCode} {
			if v != "" {
				addr[k] = v
			}
		}
		if len(addr) > 1 {
			org["address"] = addr
		}
		h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{org}}
	case !p.site.OwnSite():
		var ld []fsLink
		for _, c := range crumbs {
			ld = append(ld, fsLink{Text: c.Text, Href: a.mallOrigin(p.reqOrigin) + c.Href})
		}
		h.JSONLD = breadcrumbs(append(ld, fsLink{Text: name, Href: p.self()}))
	}
	return h, nil
}

// services is "Delivery & Pickup", "Delivery", "Pickup" or "".
func (p *page) services(delivery, pickup bool) string {
	switch {
	case delivery && pickup:
		return p.t("sys.seo.both", "a", p.t("sys.seo.delivery"), "b", p.t("sys.seo.pickup"))
	case delivery:
		return p.t("sys.seo.delivery")
	case pickup:
		return p.t("sys.seo.pickup")
	}
	return ""
}

// hours are the store's opening hours, every day: all day when they are the
// same, to the next day when the store closes after midnight.
func (p *page) hours(open, close string) string {
	if open == close {
		return p.t("sys.seo.all_day")
	}
	if close < open {
		close = p.t("sys.seo.sf.next_day") + close
	}
	return p.t("sys.seo.sf.daily", "from", open, "to", close)
}

// pay is a job's pay as its page shows it: ₱18,000–22,000/mo.
func (p *page) pay(lo, hi int64, unit, currency string) string {
	s := offerMoney(lo, currency)
	if hi > lo {
		s += "–" + strings.TrimLeftFunc(offerMoney(hi, currency), func(r rune) bool { return r < '0' || r > '9' })
	}
	return s + p.t("sys.seo.jb.per."+unit)
}

// priceFrom says the price is the lowest of the product's choices: a choice
// it must have costs more (the share card's rule, CardViews).
func priceFrom(it *Item) bool {
	for _, g := range it.Groups {
		if g.MinSelect > 0 {
			for _, o := range g.Options {
				if o.PriceDelta > 0 {
					return true
				}
			}
		}
	}
	return false
}

// svcItems are the services a store's page lists for booking.
func svcItems(sf *Storefront) []*Item {
	var out []*Item
	for i := range sf.Categories {
		for j := range sf.Categories[i].Items {
			if it := &sf.Categories[i].Items[j]; bookable(it) {
				out = append(out, it)
			}
		}
	}
	return out
}

// storeItems are the products the page lists: those for delivery or pickup.
func storeItems(sf *Storefront) []*Item {
	var out []*Item
	for i := range sf.Categories {
		for j := range sf.Categories[i].Items {
			it := &sf.Categories[i].Items[j]
			if it.DeliveryAvailable || it.PickupAvailable {
				out = append(out, it)
			}
		}
	}
	return out
}

// topItems are the names of the n products ordered most, else the first n.
func topItems(items []*Item, n int) []string {
	list := append([]*Item(nil), items...)
	sort.SliceStable(list, func(i, j int) bool { return list[i].Sold > list[j].Sold })
	var out []string
	for _, it := range list {
		if len(out) == n {
			break
		}
		out = append(out, firstOf(it.NameTr, it.Name))
	}
	return out
}

// storeKinds are the store's kinds in the mall (中餐, 饮品…) in the page's
// language, and in English for the structured data.
func (a *App) storeKinds(ctx context.Context, branchID int64, lang string) (shown, en []string, err error) {
	rows, err := a.DB.Query(ctx, `SELECT c.name, c.name_en FROM branch_categories bc JOIN store_categories c ON c.id = bc.category_id
		WHERE bc.branch_id=$1 AND c.active ORDER BY c.sort, c.id`, branchID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var zh, e string
		if err := rows.Scan(&zh, &e); err != nil {
			return nil, nil, err
		}
		if lang == "zh" || lang == "zh-Hant" {
			shown = append(shown, zh)
		} else {
			shown = append(shown, firstOf(e, zh))
		}
		en = append(en, firstOf(e, zh))
	}
	return shown, en, rows.Err()
}

type pagePost struct {
	id   int64
	body string
}

// pagePosts are the brand's three latest posts.
func (a *App) pagePosts(ctx context.Context, brandID int64) ([]pagePost, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, body FROM posts p WHERE brand_id=$1 AND author='brand' AND status='published' AND `+brandPublicSQL+`
		ORDER BY pinned_at DESC NULLS LAST, publish_at DESC, id DESC LIMIT 3`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pagePost
	for rows.Next() {
		var x pagePost
		if err := rows.Scan(&x.id, &x.body); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- the mall ----

// mallHome is the mall's home (§8.4): the channels, then the stores by
// country and city, each a link to the store's page.
func (p *page) mallHome() (*PageHead, error) {
	a, ctx := p.a, p.ctx
	mall := a.mallOrigin(p.reqOrigin)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/", p.urlLang), Lang: p.lang, Kind: "mall"}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+pageBrandSel+`, coalesce(pc.plaza_id, 0), br.name, br.name_en
		`+pageBrandFrom+` LEFT JOIN `+plazaCityOf+` ORDER BY br.id LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	type store struct{ name, home string }
	byCity := map[int64][]store{}
	for rows.Next() {
		var b pageBrand
		var s store
		var plaza int64
		var nameEn string
		if err := rows.Scan(b.dest(&plaza, &s.name, &nameEn)...); err != nil {
			rows.Close()
			return nil, err
		}
		if !b.Main {
			b.Domain = ""
		}
		if !b.indexable() || plaza == 0 || !b.sells() {
			continue // the mall's stores sell (a merchant who only hires is in the jobs)
		}
		if p.lang != "zh" && p.lang != "zh-Hant" && nameEn != "" {
			s.name = nameEn
		}
		s.home = langURL(a.home(&b, p.reqOrigin), p.urlLang)
		byCity[plaza] = append(byCity[plaza], s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var cs []string
	for _, c := range cities {
		if len(byCity[c.ID]) > 0 && (len(cs) == 0 || cs[len(cs)-1] != c.Country) {
			cs = append(cs, c.Country)
		}
	}
	langs := indexLangs(cs, nil)
	if p.urlLang != "" && !hasLang(langs, p.urlLang) {
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(mall+"/", langs)
	}
	brand := p.t("sys.seo.brand")
	h1 := p.t("sys.seo.mall_h1")
	h.Title, h.Description = brand+" - "+h1, seoClip(p.t("sys.seo.mall_desc"), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	if rules.GoogleVerify != "" || rules.BingVerify != "" {
		h.Verify = map[string]string{"google-site-verification": rules.GoogleVerify, "msvalidate.01": rules.BingVerify}
	}

	v := fsMall{H1: h1, Intro: h.Description, Channels: []fsLink{
		{Text: p.t("sys.seo.jb.title"), Href: p.local("/jobs")},
		{Text: p.t("sys.seo.xz.title"), Href: p.local("/market")},
		{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")},
	}}
	// the cities with the most stores first, each with six of its stores
	// and, when it has its page, a link to it (§8.4)
	for _, c := range cities {
		list := byCity[c.ID]
		if len(list) == 0 {
			continue
		}
		n := len(v.Countries)
		if n == 0 || v.Countries[n-1].code != c.Country {
			v.Countries = append(v.Countries, fsCountry{code: c.Country, Name: countryName(c.Country, p.lang)})
			n++
		}
		country := &v.Countries[n-1]
		city := fsCity{Name: c.nameIn(p.lang)}
		if c.listed(rules) {
			city.Href = p.local(cityPath("mall", c.Country, c.Slug, ""))
			country.Href = p.local(cityPath("mall", c.Country, "", ""))
		}
		for i, s := range list {
			if i < 6 {
				city.Stores = append(city.Stores, fsLink{Text: s.name, Href: s.home})
			}
		}
		country.Cities = append(country.Cities, city)
	}
	h.Body = render(fsMallTpl, v)
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{
		map[string]any{"@type": "WebSite", "@id": mall + "/#website", "url": mall + "/", "name": brand, "inLanguage": hreflang(p.lang),
			"publisher": map[string]any{"@id": p.platformOrgID()}},
		p.platformOrg(),
	}}
	return h, nil
}

// The platform's names (docs/GEO_DESIGN.md §11.1, Q2): the same everywhere,
// on the company website too (site/src/brand.ts).
const platformNameEn = "Hippo Order"

var platformNames = map[string]string{"zh": "河马点餐系统", "zh-Hant": "河馬點餐系統"}

// platformOrgID is the platform as one organisation (§11.2): the company
// website's #org when there is one (SITE_URL), so the website, the mall
// and the news are one thing to search engines and AI; the mall's otherwise.
func (p *page) platformOrgID() string {
	if p.a.SiteURL != "" {
		return p.a.SiteURL + "/#org"
	}
	return p.a.mallOrigin(p.reqOrigin) + "/#org"
}

// platformOrg is the platform's Organization: its names, its logo, and the
// pages that are also it — the mall, when the website is its home, and the
// platform's other pages the platform lists (SEORules.SameAs).
func (p *page) platformOrg() map[string]any {
	a := p.a
	mall := a.mallOrigin(p.reqOrigin)
	name := firstOf(platformNames[p.lang], platformNameEn)
	alt := []string{}
	for _, n := range []string{"河马点餐", "河马点餐系统", platformNameEn} {
		if n != name {
			alt = append(alt, n)
		}
	}
	home := mall + "/"
	if a.SiteURL != "" {
		home = a.SiteURL + "/"
	}
	org := map[string]any{"@type": "Organization", "@id": p.platformOrgID(), "name": name, "alternateName": alt, "url": home,
		"logo": map[string]any{"@type": "ImageObject", "url": mall + "/icons/hippo-512.png", "width": 512, "height": 512}}
	same := []string{}
	if a.SiteURL != "" {
		same = append(same, mall+"/")
	}
	if rules, err := a.seoRules(p.ctx); err == nil {
		same = append(same, rules.SameAs...)
	}
	if len(same) > 0 {
		org["sameAs"] = same
	}
	return org
}

// ---- jobs ----

// jobs is the jobs channel (§8.9): the jobs open now, newest first, each a
// link to its page. Cities and kinds of job get pages of their own later.
func (p *page) jobs() (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		// the channel is the mall's; the store's own page shows its jobs
		return redirect(p.local("/")), nil
	}
	mall := a.mallOrigin(p.reqOrigin)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/jobs", p.urlLang), Lang: p.lang}
	list, err := a.candidateJobs(ctx, "")
	if err != nil {
		return nil, err
	}
	if len(list) > 50 {
		list = list[:50]
	}
	if err := a.dressJobs(ctx, list); err != nil {
		return nil, err
	}
	var countries []string
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT c), '{}') FROM (SELECT CASE WHEN j.poster = 'person' THEN j.country_code ELSE b.country_code END c
		FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id WHERE j.status = 'published' AND j.phase = 'open') x WHERE coalesce(c, '') <> ''`).
		Scan(&countries); err != nil {
		return nil, err
	}
	langs := indexLangs(countries, nil)
	switch {
	case len(list) < 3:
		// too few to be worth a search result (§8.9)
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(mall+"/jobs", langs)
	}
	brand := p.t("sys.seo.brand")
	h1 := p.t("sys.seo.jobs_h1")
	h.Title, h.Description = h1+" - "+brand, seoClip(p.t("sys.seo.jobs_desc"), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	v := fsJobs{H1: h1, Intro: h.Description, Crumbs: []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}},
		CitiesLabel: p.t("sys.seo.by_city")}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, c := range cities {
		if c.jobsListed(rules) {
			v.Cities = append(v.Cities, fsLink{Text: c.nameIn(p.lang) + " " + strconv.Itoa(c.Jobs), Href: p.local(cityPath("jobs", c.Country, c.Slug, ""))})
		}
	}
	for _, j := range list {
		v.Jobs = append(v.Jobs, fsJob{Title: j.Title, Href: p.local(fmt.Sprintf("/jobs/%d", j.ID)), Store: j.Store.Name,
			Kind: p.t("sys.seo.jb.kind." + j.Kind), Pay: p.pay(j.PayMin, j.PayMax, j.PayUnit, j.Currency),
			Place: strings.Join(nonEmpty(j.Store.District, j.Store.City), " · ")})
	}
	h.Body = render(fsJobsTpl, v)
	return h, nil
}

// job is one job's page (§7.6, §8.9). It is the mall's: on a store's own
// site it points at the mall's address, in the language the store wrote it.
func (p *page) job(id int64) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	d, err := a.jobOf(ctx, id, 0, nil, nil, false)
	if err == errJobNotFound {
		var status string
		err = a.DB.QueryRow(ctx, `SELECT status FROM hire_posts WHERE id=$1`, id).Scan(&status)
		if isNoRows(err) || status == "pending" || status == "folded" {
			return gonePage(http.StatusNotFound), nil
		}
		if err != nil {
			return nil, err
		}
		return gonePage(http.StatusGone), nil
	}
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	jl := d.Lang
	if !IsLang(jl) {
		jl = ""
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+fmt.Sprintf("/jobs/%d", id), jl), Lang: p.lang}
	open := d.Phase == "open"
	if !open {
		// filled, closed or out of date: shown, not listed, no JobPosting (§5.4)
		h.Robots = robotsNoIndex
	}
	if d.Store.Person {
		return p.personJob(h, d)
	}
	br, err := a.BranchByID(ctx, d.branchID)
	if err != nil {
		return nil, err
	}
	if err := localizeBranch(ctx, a.DB, br, p.lang); err != nil {
		return nil, err
	}
	store := firstOf(d.Store.Brand.Name, d.Store.Name)
	in := ""
	if place := firstOf(br.District, br.City); place != "" {
		in = p.t("sys.seo.store_in", "place", place)
	}
	pay := p.pay(d.PayMin, d.PayMax, d.PayUnit, d.Currency)
	kind := p.t("sys.seo.jb.kind." + d.Kind)
	h.Title = p.t("sys.seo.job_title", "title", d.Title, "store", store, "in", in)
	h.Description = seoClip(strings.Join(nonEmpty(kind, pay, strings.Join(nonEmpty(br.District, br.City), " · "), oneLine(d.Body)), " · "), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = p.t("sys.seo.brand"), h.Title, h.Description, h.Canonical
	if len(d.Photos) > 0 {
		h.OGImage = p.abs(d.Photos[0].URL)
	} else {
		h.OGImage = p.abs(d.Store.Brand.Logo)
	}

	var perks, langs []string
	for _, k := range d.Perks {
		perks = append(perks, p.t("sys.seo.jb.perk."+k))
	}
	for _, l := range d.Langs {
		langs = append(langs, p.t("sys.seo.jb.lang."+l.Code)+" ("+p.t("sys.seo.jb.level."+l.Level)+")")
	}
	var hours []string
	if d.DaysWeek > 0 {
		hours = append(hours, p.t("sys.seo.jb.days_week", "n", strconv.Itoa(d.DaysWeek)))
	}
	if d.HoursWeek > 0 {
		hours = append(hours, p.t("sys.seo.jb.hours_week", "n", strconv.Itoa(d.HoursWeek)))
	}
	for _, s := range d.Shifts {
		hours = append(hours, s.Name+" "+s.Start+"–"+s.End)
	}
	// a one-off job: its days (docs/OPEN_HIRING_DESIGN.md §6.2)
	for _, g := range d.GigDates {
		hours = append(hours, g.Date+" "+g.Start+"–"+g.End)
	}
	if d.HoursNote != "" {
		hours = append(hours, d.HoursNote)
	}
	sep := p.t("sys.seo.sep")
	storeHref := ""
	if pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, d.brandID)); err == nil {
		storeHref = langURL(a.home(pb, p.reqOrigin), p.urlLang)
	} else if err != ErrNotFound {
		return nil, err
	}
	crumbs, more, err := p.jobPlace(d, br)
	if err != nil {
		return nil, err
	}
	v := fsJobPage{Title: d.Title, Store: fsLink{Text: store, Href: storeHref},
		Line:    strings.Join(nonEmpty(kind, p.t("sys.seo.jb.headcount", "n", strconv.Itoa(d.Headcount))), " · "),
		Pay:     pay + suffix(" · ", d.PayNote),
		Crumbs:  crumbs,
		BodyTag: p.t("sys.seo.jb.body"), Body: d.Body}
	if len(more) > 0 {
		v.MoreLabel, v.More = more[0].Text, more[1:]
	}
	add := func(label, text string) {
		if text != "" {
			v.Facts = append(v.Facts, fsFact{Label: label, Text: text})
		}
	}
	add(p.t("sys.seo.jb.place"), strings.Join(nonEmpty(br.Address, br.District, br.City), ", "))
	add(p.t("sys.seo.jb.hours"), strings.Join(hours, sep))
	add(p.t("sys.seo.jb.perks"), strings.Join(perks, sep))
	add(p.t("sys.seo.jb.langs"), strings.Join(langs, sep))
	add(p.t("sys.seo.jb.experience"), p.t("sys.seo.jb.exp."+d.Experience))
	add(p.t("sys.seo.jb.permit"), p.t("sys.seo.jb.permit."+d.Permit))
	v.Facts = append(v.Facts, fsFact{Text: p.t("sys.seo.jb.expires", "day", d.Expires.In(br.location()).Format("2006-01-02"))})
	for i, ph := range d.Photos {
		if i < 3 {
			v.Photos = append(v.Photos, p.abs(ph.URL))
		}
	}
	h.Body = render(fsJobTpl, v)
	if open {
		h.JSONLD = p.jobLD(d, br, store, storeHref, perks, langs, hours)
	}
	return h, nil
}

// personJob is the page of a job a person posted (docs/OPEN_HIRING_DESIGN.md
// §10): listed like the others, but with the area only, no link to the
// poster and no JobPosting (there is no company to name).
func (p *page) personJob(h *PageHead, d *JobDetail) (*PageHead, error) {
	place := strings.Join(nonEmpty(d.Store.District, d.Store.City), " · ")
	in := ""
	if pl := firstOf(d.Store.District, d.Store.City); pl != "" {
		in = p.t("sys.seo.store_in", "place", pl)
	}
	pay := p.pay(d.PayMin, d.PayMax, d.PayUnit, d.Currency)
	kind := p.t("sys.seo.jb.kind." + d.Kind)
	h.Title = p.t("sys.seo.job_title", "title", d.Title, "store", d.Store.Name, "in", in)
	h.Description = seoClip(strings.Join(nonEmpty(kind, pay, place, oneLine(d.Body)), " · "), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = p.t("sys.seo.brand"), h.Title, h.Description, h.Canonical
	if len(d.Photos) > 0 {
		h.OGImage = p.abs(d.Photos[0].URL)
	}
	var perks, langs, hours []string
	for _, k := range d.Perks {
		perks = append(perks, p.t("sys.seo.jb.perk."+k))
	}
	for _, l := range d.Langs {
		langs = append(langs, p.t("sys.seo.jb.lang."+l.Code)+" ("+p.t("sys.seo.jb.level."+l.Level)+")")
	}
	if d.DaysWeek > 0 {
		hours = append(hours, p.t("sys.seo.jb.days_week", "n", strconv.Itoa(d.DaysWeek)))
	}
	if d.HoursWeek > 0 {
		hours = append(hours, p.t("sys.seo.jb.hours_week", "n", strconv.Itoa(d.HoursWeek)))
	}
	for _, g := range d.GigDates {
		hours = append(hours, g.Date+" "+g.Start+"–"+g.End)
	}
	if d.HoursNote != "" {
		hours = append(hours, d.HoursNote)
	}
	sep := p.t("sys.seo.sep")
	v := fsJobPage{Title: d.Title, Store: fsLink{Text: d.Store.Name + " · " + p.t("sys.seo.jb.person")},
		Line:    strings.Join(nonEmpty(kind, p.t("sys.seo.jb.headcount", "n", strconv.Itoa(d.Headcount))), " · "),
		Pay:     pay + suffix(" · ", d.PayNote),
		Crumbs:  []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}, {Text: p.t("sys.seo.jb.title"), Href: p.local("/jobs")}},
		BodyTag: p.t("sys.seo.jb.body"), Body: d.Body}
	add := func(label, text string) {
		if text != "" {
			v.Facts = append(v.Facts, fsFact{Label: label, Text: text})
		}
	}
	add(p.t("sys.seo.jb.place"), place)
	add(p.t("sys.seo.jb.hours"), strings.Join(hours, sep))
	add(p.t("sys.seo.jb.perks"), strings.Join(perks, sep))
	add(p.t("sys.seo.jb.langs"), strings.Join(langs, sep))
	add(p.t("sys.seo.jb.experience"), p.t("sys.seo.jb.exp."+d.Experience))
	add(p.t("sys.seo.jb.permit"), p.t("sys.seo.jb.permit."+d.Permit))
	v.Facts = append(v.Facts, fsFact{Text: p.t("sys.seo.jb.expires", "day", d.Expires.UTC().Format("2006-01-02"))})
	for i, ph := range d.Photos {
		if i < 3 {
			v.Photos = append(v.Photos, p.abs(ph.URL))
		}
	}
	h.Body = render(fsJobTpl, v)
	return h, nil
}

// ---- a post ----

// post is a store's post or a customer's (§8.5, §8.7). A customer's is
// listed when it passed the checks, says something and its writer lets
// search engines show it; one taken down is gone (410).
func (p *page) post(id int64) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	var author, status string
	var held, closed bool
	var customerID int64
	err := a.DB.QueryRow(ctx, `SELECT p.author, p.status, p.held, coalesce(p.customer_id, 0),
			coalesce((SELECT c.closed_at IS NOT NULL FROM customers c WHERE c.id = p.customer_id), false)
		FROM posts p WHERE p.id=$1`, id).Scan(&author, &status, &held, &customerID, &closed)
	switch {
	case isNoRows(err):
		return gonePage(http.StatusNotFound), nil
	case err != nil:
		return nil, err
	case status == "deleted" || status == "removed" || closed:
		return gonePage(http.StatusGone), nil
	case author == "customer" && (status != "published" || held):
		// being checked, hidden after reports (§5.4): shown to its writer, not listed
		return gonePage(http.StatusOK), nil
	}
	fp, err := a.PostDetail(ctx, PostViewer{Lang: p.lang}, id)
	if err == errPostNotFound {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	pl := fp.Lang
	if !IsLang(pl) {
		pl = ""
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+fmt.Sprintf("/p/%d", id), pl), Lang: p.lang}
	name := fp.Author.Name
	if fp.Author.Kind == "brand" && p.lang != "zh" && p.lang != "zh-Hant" && fp.Author.NameEn != "" {
		name = fp.Author.NameEn
	}
	text := oneLine(fp.Body)
	h.Title = firstOf(ellipsis(text, 30), name) + " - " + name
	h.Description = seoClip(firstOf(text, name), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = p.t("sys.seo.brand"), h.Title, h.Description, h.Canonical
	v := fsPost{Author: fsLink{Text: name}, At: fp.At.Format("2006-01-02"), Body: fp.Body,
		Likes: p.t("sys.seo.fd.like") + " " + strconv.Itoa(fp.Likes), Comments: p.t("sys.seo.ps.comments", "n", strconv.Itoa(fp.Comments))}
	ldAuthor := map[string]any{"@type": "Person", "name": name}
	// the same rule as the sitemap and the city's page: a store's while its
	// page is listed (review 5b80f72 B28a-5), a customer's when they allow
	// it and it says something
	var listed bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts p WHERE p.id=$1 AND `+postSEOSQL+`)`, id).Scan(&listed); err != nil {
		return nil, err
	}
	if fp.Author.Kind == "brand" {
		if !listed {
			h.Robots = robotsNoIndex
		}
		ldAuthor["@type"] = "Organization"
		if fp.Author.Slug != "" {
			if pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.slug=$1`, fp.Author.Slug)); err == nil {
				home := a.home(pb, p.reqOrigin)
				v.Author.Href = langURL(home, p.urlLang)
				ldAuthor["url"] = home
			} else if err != ErrNotFound {
				return nil, err
			}
		}
	} else {
		// a customer's (§8.5, §8.7)
		if !rules.IndexPlaza || !listed {
			h.Robots = robotsNoIndex
		}
		if fp.Author.Handle != "" {
			v.Author.Href = p.local("/u/" + fp.Author.Handle)
			listed, err := a.personListed(ctx, fp.Author.Handle)
			if err != nil {
				return nil, err
			}
			if listed {
				ldAuthor["url"] = mall + "/u/" + fp.Author.Handle
			}
		}
	}
	// the store a customer's post is about (晒单): a link to its page
	var about map[string]any
	if fp.Tag != nil && fp.Tag.Store.ID != 0 {
		if pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, fp.Tag.Store.ID)); err == nil && pb.indexable() {
			home := a.home(pb, p.reqOrigin)
			v.About = &fsLink{Text: fp.Tag.Store.Name, Href: langURL(home, p.urlLang)}
			about = map[string]any{"@type": "Restaurant", "name": fp.Tag.Store.Name, "url": home}
		} else if err != nil && err != ErrNotFound {
			return nil, err
		}
	}
	for _, m := range fp.Media {
		if len(v.Pics) == 4 {
			break
		}
		if m.T == "image" {
			v.Pics = append(v.Pics, p.abs(m.URL))
		} else if v.Video, err = a.pageVideo(ctx, m); err != nil {
			return nil, err
		} else if v.Video != nil {
			v.Pics = append(v.Pics, v.Video.Poster)
		} else if m.Poster != "" {
			v.Pics = append(v.Pics, p.abs(m.Poster))
		}
	}
	if len(v.Pics) > 0 {
		h.OGImage = v.Pics[0]
	} else if fp.Author.Kind == "brand" {
		h.OGImage = p.abs(fp.Author.Logo)
	}
	h.Body = render(fsPostTpl, v)
	var film map[string]any
	if v.Video != nil {
		// shared, the card says it is a video and how long
		h.OGDescription = "▶ " + videoClock(float64(fp.Media[0].Secs)) + " · " + h.Description
		film = videoLD(fp, v.Video, h, ldAuthor)
	}
	if h.Robots == "" {
		h.JSONLD = p.postLD(h, fp, ldAuthor, about, v.Pics, film)
	}
	return h, nil
}

// ---- structured data (§7.2, §7.6) ----

// ldStoreTypes are schema.org's kinds of the business types an owner picks.
var ldStoreTypes = map[string]string{"quick": "FastFoodRestaurant", "full": "Restaurant", "tea": "CafeOrCoffeeShop",
	"bakery": "Bakery", "mart": "GroceryStore", "other": "FoodEstablishment"}

func (p *page) storeLD(h *PageHead, b *pageBrand, sf *Storefront, facts *StoreFacts, cuisine []string, logo, cover string, parent map[string]any) any {
	br := sf.Branch
	url := h.Canonical
	name := firstOf(br.NameTr, br.Name)
	kind := ldStoreTypes[br.BusinessType]
	if kind == "" {
		kind = ldServiceTypes[br.BusinessType]
	}
	switch {
	case kind != "":
	case facts.svc != nil && !br.DeliveryEnabled && !br.PickupEnabled:
		kind = "LocalBusiness"
	default:
		kind = "Restaurant"
	}
	st := map[string]any{"@type": kind, "@id": url + "#store", "name": name, "url": url,
		"currenciesAccepted": br.Currency}
	if br.NameEn != "" && br.NameEn != name {
		st["alternateName"] = br.NameEn
	}
	if imgs := nonEmpty(cover, logo); len(imgs) > 0 {
		st["image"] = imgs
	}
	// its pages elsewhere, which the owner gave (§13.1)
	if same, err := p.a.brandSameAs(p.ctx, b.ID); err == nil && len(same) > 0 {
		st["sameAs"] = same
	}
	if br.Phone != "" {
		st["telephone"] = telExt(br.Phone, br.PhoneExt)
	}
	if parent != nil {
		st["parentOrganization"] = parent
	}
	addr := map[string]any{"@type": "PostalAddress"}
	for k, v := range map[string]string{"streetAddress": br.Address, "addressLocality": br.City, "addressRegion": br.Province,
		"postalCode": br.PostalCode, "addressCountry": br.CountryCode} {
		if v != "" {
			addr[k] = v
		}
	}
	if len(addr) > 1 {
		st["address"] = addr
	}
	if br.Lat != nil && br.Lng != nil {
		st["geo"] = map[string]any{"@type": "GeoCoordinates", "latitude": *br.Lat, "longitude": *br.Lng}
	}
	opens, closes := br.OpenTime, br.CloseTime
	if opens == closes {
		opens, closes = "00:00", "23:59"
	}
	st["openingHoursSpecification"] = []any{map[string]any{"@type": "OpeningHoursSpecification",
		"dayOfWeek": []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}, "opens": opens, "closes": closes}}
	if len(cuisine) > 0 {
		st["servesCuisine"] = cuisine
	}
	// what the glance and the facts say (docs/GEO_DESIGN.md §6.5): the same lists, the same price range
	if len(facts.payEn) > 0 {
		st["paymentAccepted"] = strings.Join(facts.payEn, ", ")
	}
	if facts.PriceRange != "" {
		st["priceRange"] = facts.PriceRange
	}
	var tags []string
	for _, c := range StaffLangs {
		if t := staffLangTags[c]; slices.Contains(facts.StaffLangs, c) && !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	if len(tags) > 0 {
		st["knowsLanguage"] = tags
	}
	var amenities []any
	for _, c := range StoreFeatures {
		if slices.Contains(facts.Features, c) {
			amenities = append(amenities, map[string]any{"@type": "LocationFeatureSpecification", "name": featureNamesEn[c], "value": true})
		}
	}
	if len(amenities) > 0 {
		st["amenityFeature"] = amenities
	}
	if sf.Rating.forSEO() {
		st["aggregateRating"] = map[string]any{"@type": "AggregateRating", "ratingValue": math.Round(sf.Rating.Average*10) / 10,
			"reviewCount": sf.Rating.Recent, "bestRating": 5}
	}
	// its followers, the number its page shows (docs/FOLLOW_DESIGN.md GS86);
	// a store nobody follows yet says nothing
	if fo, err := p.a.StoreFollowOf(p.ctx, 0, b.ID); err == nil && fo.Followers > 0 {
		st["interactionStatistic"] = map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/FollowAction",
			"userInteractionCount": fo.Followers}
	}
	// the menu: what is sold for delivery or pickup, at the brand's price, at most 300
	var sections []any
	n := 0
	for _, c := range sf.Categories {
		var list []any
		for i := range c.Items {
			it := &c.Items[i]
			if (!it.DeliveryAvailable && !it.PickupAvailable) || n >= 300 {
				continue
			}
			n++
			mi := map[string]any{"@type": "MenuItem", "name": firstOf(it.NameTr, it.Name)}
			if d := oneLine(firstOf(it.DescriptionTr, it.Description)); d != "" {
				mi["description"] = d
			}
			if it.ImageURL != "" {
				mi["image"] = p.abs(it.ImageURL)
			}
			offer := map[string]any{"@type": "Offer", "price": ldPrice(it.Price, br.Currency), "priceCurrency": br.Currency}
			if priceFrom(it) {
				offer = map[string]any{"@type": "AggregateOffer", "lowPrice": ldPrice(it.Price, br.Currency), "priceCurrency": br.Currency}
			}
			if it.SoldOut {
				offer["availability"] = "https://schema.org/OutOfStock"
			}
			mi["offers"] = offer
			list = append(list, mi)
		}
		if len(list) > 0 {
			sections = append(sections, map[string]any{"@type": "MenuSection", "name": firstOf(c.NameTr, c.Name), "hasMenuItem": list})
		}
	}
	if len(sections) > 0 {
		st["hasMenu"] = map[string]any{"@type": "Menu", "inLanguage": hreflang(p.lang), "hasMenuSection": sections}
	}
	var modes []string
	if br.DeliveryEnabled {
		modes = append(modes, "http://purl.org/goodrelations/v1#DeliveryModeOwnFleet")
	}
	if br.PickupEnabled {
		modes = append(modes, "http://purl.org/goodrelations/v1#DeliveryModePickUp")
	}
	if len(modes) > 0 && b.indexable() && !br.OnlineOff {
		st["potentialAction"] = map[string]any{"@type": "OrderAction", "deliveryMethod": modes,
			"target": map[string]any{"@type": "EntryPoint", "urlTemplate": url,
				"actionPlatform": []string{"https://schema.org/DesktopWebPlatform", "https://schema.org/MobileWebPlatform"}}}
	}
	// what a store that takes bookings offers, and where to book (service_search.go)
	facts.svc.serviceLD(p, st, bookURLOf(url), br.Currency, br.City, b.indexable())
	site := map[string]any{"@type": "WebSite", "@id": url + "#website", "url": url, "name": name, "inLanguage": hreflang(p.lang)}
	if br.NameEn != "" && br.NameEn != name {
		site["alternateName"] = br.NameEn
	}
	// the page itself: about the store, and when it last changed (§6.5)
	wp := map[string]any{"@type": "WebPage", "@id": url, "url": url, "name": h.Title, "inLanguage": hreflang(p.lang),
		"isPartOf": map[string]any{"@id": url + "#website"}, "mainEntity": map[string]any{"@id": url + "#store"}}
	if facts.updatedAt != nil {
		wp["dateModified"] = facts.updatedAt.UTC().Format(time.RFC3339)
	}
	return map[string]any{"@context": "https://schema.org", "@graph": []any{site, st, wp}}
}

// ldPrice is a price as structured data writes it: 280.00, or 3000 in a
// money without cents. Read as it is, never worked out.
func ldPrice(minor int64, currency string) string {
	if s, ok := offerTexts.Money[currency]; ok {
		if d, ok := s[1].(float64); ok && d == 0 {
			return strconv.FormatInt(minor/100, 10)
		}
	}
	return fmt.Sprintf("%d.%02d", minor/100, minor%100)
}

var jobKinds = map[string]string{"full": "FULL_TIME", "part": "PART_TIME", "hourly": "PART_TIME", "gig": "TEMPORARY"}

// payUnits are schema.org's units of pay; pay by the job has none, and the
// job's page then says it in words only.
var payUnits = map[string]string{"hour": "HOUR", "day": "DAY", "month": "MONTH"}

func (p *page) jobLD(d *JobDetail, br *Branch, store, storeHref string, perks, langs, hours []string) any {
	var desc strings.Builder
	for _, para := range strings.Split(strings.TrimSpace(d.Body), "\n") {
		if para = strings.TrimSpace(para); para != "" {
			desc.WriteString("<p>" + html.EscapeString(para) + "</p>")
		}
	}
	if len(langs) > 0 {
		desc.WriteString("<p>" + html.EscapeString(p.t("sys.seo.jb.langs")+": "+strings.Join(langs, ", ")) + "</p>")
	}
	if desc.Len() == 0 {
		desc.WriteString("<p>" + html.EscapeString(d.Title) + "</p>")
	}
	org := map[string]any{"@type": "Organization", "name": store}
	if storeHref != "" {
		org["sameAs"] = storeHref
	}
	if d.Store.Brand.Logo != "" {
		org["logo"] = p.abs(d.Store.Brand.Logo)
	}
	addr := map[string]any{"@type": "PostalAddress"}
	for k, v := range map[string]string{"streetAddress": br.Address, "addressLocality": br.City, "addressRegion": br.Province,
		"postalCode": br.PostalCode, "addressCountry": br.CountryCode} {
		if v != "" {
			addr[k] = v
		}
	}
	jp := map[string]any{"@context": "https://schema.org", "@type": "JobPosting", "title": d.Title, "description": desc.String(),
		"datePosted": d.At.In(br.location()).Format("2006-01-02"), "validThrough": d.Expires.In(br.location()).Format(time.RFC3339),
		"employmentType": jobKinds[d.Kind], "hiringOrganization": org,
		"jobLocation":      map[string]any{"@type": "Place", "address": addr},
		"directApply":      true,
		"identifier":       map[string]any{"@type": "PropertyValue", "name": store, "value": strconv.FormatInt(d.ID, 10)},
		"totalJobOpenings": d.Headcount}
	if unit := payUnits[d.PayUnit]; unit != "" {
		value := map[string]any{"@type": "QuantitativeValue", "minValue": float64(d.PayMin) / 100, "unitText": unit}
		if d.PayMax > d.PayMin {
			value["maxValue"] = float64(d.PayMax) / 100
		}
		jp["baseSalary"] = map[string]any{"@type": "MonetaryAmount", "currency": d.Currency, "value": value}
	}
	if len(hours) > 0 {
		jp["workHours"] = strings.Join(hours, ", ")
	}
	if len(perks) > 0 {
		jp["jobBenefits"] = strings.Join(perks, ", ")
	}
	return jp
}

func breadcrumbs(links []fsLink) any {
	var items []any
	for i, l := range links {
		items = append(items, map[string]any{"@type": "ListItem", "position": i + 1, "name": l.Text, "item": l.Href})
	}
	return map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": items}
}

// ---- the head in index.html ----

var htmlTag = regexp.MustCompile(`<html[^>]*>`)

// InPage puts the page into the built index.html: its language, its head
// in place of the title, and its first screen in the app's empty element.
func (h *PageHead) InPage(index string) string {
	if h.Lang != "" {
		dir := "ltr"
		if h.Lang == "ar" {
			dir = "rtl"
		}
		index = htmlTag.ReplaceAllLiteralString(index, `<html lang="`+htmlLang(h.Lang)+`" dir="`+dir+`">`)
	}
	if t := h.Tags(); t != "" {
		start, end := strings.Index(index, "<title>"), strings.Index(index, "</title>")
		if h.Title != "" && start >= 0 && end > start {
			index = index[:start] + t + index[end+len("</title>"):]
		} else {
			index = strings.Replace(index, "</head>", t+"</head>", 1)
		}
	}
	if h.Body != "" {
		index = strings.Replace(index, `<div id="app"></div>`, `<div id="app">`+h.Body+`</div>`, 1)
	}
	return index
}

// Tags are the head's tags. data-p marks those of this page only, which the
// app takes out when it goes on to another page.
func (h *PageHead) Tags() string {
	e := html.EscapeString
	var b strings.Builder
	if h.Title != "" {
		fmt.Fprintf(&b, "<title>%s</title>\n", e(h.Title))
	}
	meta := func(attr, key, v string) {
		if v != "" {
			fmt.Fprintf(&b, "<meta %s=\"%s\" content=\"%s\" data-p />\n", attr, key, e(v))
		}
	}
	meta("name", "description", h.Description)
	if h.Canonical != "" {
		fmt.Fprintf(&b, "<link rel=\"canonical\" href=\"%s\" data-p />\n", e(h.Canonical))
	}
	robots := h.Robots
	if robots == "" && h.LargeImages {
		robots = "max-image-preview:large"
	}
	meta("name", "robots", robots)
	for _, k := range []string{"google-site-verification", "msvalidate.01"} {
		meta("name", k, h.Verify[k])
	}
	for _, x := range h.Alternates {
		fmt.Fprintf(&b, "<link rel=\"alternate\" hreflang=\"%s\" href=\"%s\" data-p />\n", e(x.Lang), e(x.URL))
	}
	if h.OGTitle != "" {
		meta("property", "og:type", firstOf(h.OGType, "website"))
		meta("property", "og:site_name", h.SiteName)
		meta("property", "og:title", h.OGTitle)
		meta("property", "og:description", h.OGDescription)
		meta("property", "og:url", h.OGURL)
		meta("property", "og:image", h.OGImage)
		meta("property", "og:locale", ogLocales[h.Lang])
		card := "summary"
		if h.OGImage != "" {
			card = "summary_large_image"
		}
		meta("name", "twitter:card", card)
		if a := h.Article; a != nil {
			meta("property", "article:published_time", a.Published.UTC().Format(time.RFC3339))
			if a.Modified != nil {
				meta("property", "article:modified_time", a.Modified.UTC().Format(time.RFC3339))
			}
			meta("property", "article:section", a.Section)
		}
	}
	if h.JSONLD != nil {
		if j, err := json.Marshal(h.JSONLD); err == nil {
			// json.Marshal writes <, > and & as <…: nothing ends the script early
			fmt.Fprintf(&b, "<script type=\"application/ld+json\" data-p>%s</script>\n", j)
		}
	}
	if h.Preload != "" {
		fmt.Fprintf(&b, "<link rel=\"preload\" as=\"image\" href=\"%s\" fetchpriority=\"high\" data-p />\n", e(h.Preload))
	}
	if h.Body != "" {
		b.WriteString(fsStyle)
	}
	return b.String()
}

// ---- words ----

func nonEmpty(s ...string) []string {
	var out []string
	for _, x := range s {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func suffix(sep, s string) string {
	if s == "" {
		return ""
	}
	return sep + s
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func ellipsis(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// seoClip keeps a description to what search results show (§7.1): 75
// characters of Chinese or Japanese, 150 of the others.
func seoClip(s, lang string) string {
	n := 155
	if lang == "zh" || lang == "zh-Hant" || lang == "ja" {
		n = 80
	}
	return ellipsis(oneLine(s), n)
}
