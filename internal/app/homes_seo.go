package app

// 房屋 for search engines and AI answers (docs/HOMES_DESIGN.md §15, FY73,
// FY74, FY75, §23.9): a home's page with its first screen and schema.org
// RealEstateListing, a building's page, the channel's cities, a city's homes
// to rent, for sale, shops and offices (to rent and for sale also by
// bedrooms), and their sitemap. Only homes out now, passed, without the
// yellow bar, from a customer who lets search engines show what they post or
// a store whose homes are on, in a city the platform does not keep out and a
// country with homes not off are given to search engines (houseSEOSQL); the
// others keep a first screen (a link shared in a chat shows its title) but
// say noindex. A lister's number, a door and a real name never go on these
// pages; a house is only where its area is.

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	housePagePath     = regexp.MustCompile(`^/homes/([A-Za-z0-9]{8})/?$`)
	houseBuildingPath = regexp.MustCompile(`^/homes/b/([A-Za-z0-9]{8})/?$`)
	homesPath         = regexp.MustCompile(`^/homes(/(rent|sale|biz)/([a-z]{2})/([a-z0-9-]+)(/(studio|1br|2br|3br))?)?/?$`)
)

// houseSEO: a home (h) search engines are given (FY74): out now (not
// rented, sold, put away or ended), passed, without the yellow bar of people
// saying it is gone; a customer's who lets search engines show what they
// post, a store's whose homes are on; not in a city whose plaza the
// platform keeps out (SEO §13.2), nor a country with homes off (FY72).
func houseSEO(many bool) string {
	const storeOK = `branches hb JOIN merchants hm ON hm.id = hb.merchant_id AND hm.deleted_at IS NULL
		WHERE hb.deleted_at IS NULL AND hm.status = 'active' AND (hb.house_off_until IS NULL OR hb.house_off_until <= now())`
	return `h.status = 'published' AND NOT h.held AND h.phase IN ('open', 'talking') AND h.expires_at > now() AND h.said_gone_at IS NULL
	AND (h.customer_id IS NULL OR ` + writerOKSQL(many, "h.customer_id") + `)
	AND (h.branch_id IS NULL OR ` + inSet(many, "h.branch_id", "hb.id", storeOK) + `
		AND ` + inSet(many, "h.brand_id", "hbr.id", `brands hbr WHERE hbr.status = 'active'`) + `)
	AND NOT ` + inSet(many, "h.plaza_id", "pz.id", `plazas pz WHERE pz.seo_plaza_off`) + `
	AND NOT ` + inSet(many, "h.country_code", "k.country_code", `house_countries k WHERE k.mode = 'off'`)
}

// houseSEOSQL is houseSEO of one home, housesSEOSQL of a list of them all
// (docs/PERFORMANCE_DESIGN.md P18).
var houseSEOSQL, housesSEOSQL = houseSEO(false), houseSEO(true)

const (
	// a city's page of a deal is given to search engines with so many homes,
	// a city's of some bedrooms and a building's with so many (fewer is a
	// thin page)
	houseSEOCityMin     = 3
	houseSEOBedsMin     = 2
	houseSEOBuildingMin = 2
	// what a city's page lists, a home's "more nearby", the channel's newest
	houseSEOCityList = 30
	houseSEOMore     = 6
	houseSEOLatest   = 20
	// the price groups a city's glance says, the buildings it links
	houseSEOGroups    = 6
	houseSEOBuildings = 10
)

// houseBedSlugs are the bedrooms of a city's page: /homes/rent/ph/makati/1br
// (3br: three and more, as the channel's filter).
var houseBedSlugs = []string{"studio", "1br", "2br", "3br"}

func houseBedsOf(slug string) int {
	for i, s := range houseBedSlugs {
		if s == slug {
			return i
		}
	}
	return -1
}

func houseBedsSlug(beds int) string { return houseBedSlugs[min(max(beds, 0), 3)] }

// houseMonthly: its price is a month's (rent, a shop's rent or handover).
func houseMonthly(deal, biz string) bool { return deal == "rent" || deal == "biz" && biz != "sale" }

// houseHasBeds: its kind is told by bedrooms (a whole home, one for sale).
func houseHasBeds(deal, kind string) bool { return deal != "biz" && kind != "room" && kind != "bed" }

// houseKindName is a home's kind in the page's language: 整租, 现房, 商铺出租…
func (p *page) houseKindName(deal, kind, biz string) string {
	k := p.t("sys.seo.fy.kind." + kind)
	if deal == "biz" && biz != "" {
		return p.t("sys.seo.fy.kind_biz", "kind", k, "biz", p.t("sys.seo.fy.biz."+biz))
	}
	return k
}

// houseBedsName is a count of bedrooms: 单间, 2 房, 3 房以上 (more true).
func (p *page) houseBedsName(beds int, more bool) string {
	switch {
	case beds <= 0:
		return p.t("sys.seo.fy.beds.0")
	case more && beds >= 3:
		return p.t("sys.seo.fy.beds.3")
	}
	return p.t("sys.seo.fy.beds_n", "n", strconv.Itoa(beds))
}

// houseRooms is its rooms and size: 1 房 1 卫 · 40㎡.
func (p *page) houseRooms(c *HouseCard) string {
	var rooms string
	if houseHasBeds(c.Deal, c.Kind) {
		rooms = p.houseBedsName(c.Beds, false)
		if c.Beds > 0 && c.Baths > 0 {
			rooms = p.t("sys.seo.fy.beds_baths", "b", strconv.Itoa(c.Beds), "w", strconv.Itoa(c.Baths))
		}
	}
	var size string
	if c.SizeSqm > 0 {
		size = p.t("sys.seo.fy.sqm", "n", strconv.FormatFloat(c.SizeSqm, 'f', -1, 64))
	}
	return strings.Join(nonEmpty(rooms, size), " · ")
}

// housePrice is its price as the page says it: ₱30,000/月, ₱8,500,000.
func (p *page) housePrice(price int64, currency, deal, biz string) string {
	m := offerMoney(price, currency)
	if houseMonthly(deal, biz) {
		return p.t("sys.seo.fy.per_month", "p", m)
	}
	return m
}

// houseRange is a range of prices: ₱30,000–₱38,000, one price alone.
func houseRange(lo, hi int64, currency string) string {
	if lo == hi {
		return offerMoney(lo, currency)
	}
	return offerMoney(lo, currency) + "–" + offerMoney(hi, currency)
}

// housePlace is where a home is as the page says it: its building, area and
// city; never a door.
func (p *page) housePlace(c *HouseCard, city *seoCity) string {
	return strings.Join(nonEmpty(c.Building, c.Area, cityName(city, p.lang)), " · ")
}

// houseItem is a home in a list of a page.
func (p *page) houseItem(c *HouseCard, city *seoCity) fsPlaceItem {
	it := fsPlaceItem{Name: c.Title, Href: p.local("/homes/" + c.Code), Price: p.housePrice(c.Price, c.Currency, c.Deal, c.BizDeal),
		Line: strings.Join(nonEmpty(p.houseKindName(c.Deal, c.Kind, c.BizDeal), p.houseRooms(c), p.housePlace(c, city)), " · ")}
	if c.Cover != nil && c.Cover.URL != "" {
		it.Img, it.W = p.abs(c.Cover.URL), "300px"
	}
	return it
}

// seoHouses are the homes search engines are given, the newest first; more
// narrows them (with args from $1).
func (a *App) seoHouses(ctx context.Context, more string, n int, args ...any) ([]*HouseCard, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+` FROM house_listings h WHERE `+housesSEOSQL+more+`
		ORDER BY coalesce(h.first_published_at, h.created_at) DESC, h.id DESC LIMIT `+strconv.Itoa(n), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanHouseCard)
	if err != nil {
		return nil, err
	}
	return list, dressHouses(ctx, a.DB, 0, list)
}

// houseGroup is what homes of one kind ask in a city (the glance, FY77 for
// a city): how many, the lowest and highest, the middle from three on.
type houseGroup struct {
	deal, kind, biz string
	beds            int // -1: not told by bedrooms
	n               int
	min, max, med   int64
}

// houseGroupsOf groups homes by kind (and bedrooms where they tell it), the
// most first.
func houseGroupsOf(rows []houseGroupRow) []houseGroup {
	byKey := map[string][]int64{}
	keys := map[string]houseGroup{}
	for _, r := range rows {
		g := houseGroup{deal: r.deal, kind: r.kind, biz: r.biz, beds: -1}
		if houseHasBeds(r.deal, r.kind) {
			g.beds = min(r.beds, 3)
		}
		k := fmt.Sprintf("%s|%s|%s|%d", g.deal, g.kind, g.biz, g.beds)
		keys[k] = g
		byKey[k] = append(byKey[k], r.price)
	}
	var out []houseGroup
	for k, g := range keys {
		ps := byKey[k]
		sort.Slice(ps, func(i, j int) bool { return ps[i] < ps[j] })
		g.n, g.min, g.max = len(ps), ps[0], ps[len(ps)-1]
		if g.n >= houseSameMin {
			g.med = medianOf(ps)
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		if out[i].kind != out[j].kind {
			return out[i].kind < out[j].kind
		}
		return out[i].beds < out[j].beds
	})
	return out
}

type houseGroupRow struct {
	deal, kind, biz string
	beds            int
	price           int64
}

// houseGroupName is a group's name: 1 房 · 整租, 合租单间, 商铺出租.
func (p *page) houseGroupName(g houseGroup) string {
	k := p.houseKindName(g.deal, g.kind, g.biz)
	if g.beds < 0 {
		return k
	}
	return p.houseBedsName(g.beds, true) + " · " + k
}

// houseGroupLine is a group in words: 12 套：₱18,000–₱45,000/月，中间价 ₱28,000.
func (p *page) houseGroupLine(g houseGroup, currency string) string {
	r := houseRange(g.min, g.max, currency)
	if houseMonthly(g.deal, g.biz) {
		r = p.t("sys.seo.fy.per_month", "p", r)
	}
	if g.med > 0 {
		return p.t("sys.seo.fy.group_med", "n", strconv.Itoa(g.n), "range", r, "median", offerMoney(g.med, currency))
	}
	return p.t("sys.seo.fy.group", "n", strconv.Itoa(g.n), "range", r)
}

// ---- a home's page ----

// fsHouse is a home's first screen.
type fsHouse struct {
	Crumbs       []fsLink
	Hero         string
	H1, Price    string
	Sub          string
	Glance       string
	Notice       string
	Facts        []fsFact
	Action       *fsLink
	Body         string
	Pics         []string
	Seller       fsLink
	Note         string
	SimilarLabel string
	Similar      []fsPlaceItem
}

var fsHouseTpl = fsTemplate("house", fsCrumbs+fsFacts+fsPics+`
<main class="fs">
{{template "crumbs" .Crumbs}}
{{if .Hero}}<img class="fs-hero" src="{{.Hero}}" alt="" width="1280" height="720" fetchpriority="high">{{end}}
<h1>{{.H1}}</h1>
<p class="fs-price">{{.Price}}</p>
<p class="fs-sub">{{.Sub}}</p>
{{if .Glance}}<p class="fs-text fs-glance">{{.Glance}}</p>{{end}}
{{if .Notice}}<p class="fs-notice">{{.Notice}}</p>{{end}}
{{template "facts" .Facts}}
{{with .Action}}<p class="fs-text"><a href="{{.Href}}">{{.Text}}</a></p>{{end}}
{{if .Body}}<p class="fs-text fs-pre">{{.Body}}</p>{{end}}
{{template "thumbs" .Pics}}
<p class="fs-sub">{{if .Seller.Href}}<a href="{{.Seller.Href}}">{{.Seller.Text}}</a>{{else}}{{.Seller.Text}}{{end}}</p>
{{if .Note}}<p class="fs-sub">{{.Note}}</p>{{end}}
{{if .Similar}}<section><h2>{{.SimilarLabel}}</h2><ul class="fs-cards">{{range $x := .Similar}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="{{$x.Shown}}"{{end}} alt="" width="56" height="56" loading="lazy">{{end}}
<a href="{{.Href}}"><h2>{{.Name}}</h2></a>{{if .Line}}<p>{{.Line}}</p>{{end}}{{if .Price}}<p class="fs-price">{{.Price}}</p>{{end}}</li>{{end}}</ul></section>{{end}}
</main>`)

// houseGlance is the paragraph an AI answer can quote (docs/GEO_DESIGN.md
// §6.2 for a home): made from what the home says, never a number to call,
// a door or a name.
func (p *page) houseGlance(d *HouseDetail, city *seoCity, country string) string {
	c := d.HouseCard
	place := firstOf(p.housePlace(c, city), countryName(country, p.lang))
	key := "sys.seo.fy.gl.sale"
	switch {
	case c.Deal == "biz":
		key = "sys.seo.fy.gl.biz"
	case c.Deal == "rent":
		key = "sys.seo.fy.gl.rent"
	}
	price := offerMoney(c.Price, c.Currency)
	if c.Deal == "biz" {
		price = p.housePrice(c.Price, c.Currency, c.Deal, c.BizDeal)
	}
	parts := []string{p.t(key, "title", c.Title, "kind", p.houseKindName(c.Deal, c.Kind, c.BizDeal), "place", place, "price", price)}
	if r := p.houseRooms(c); r != "" {
		parts = append(parts, p.t("sys.seo.fy.gl.rooms", "rooms", r))
	}
	if u := d.UpfrontOf; u != nil && u.Total > 0 && c.Deal == "rent" {
		parts = append(parts, p.t("sys.seo.fy.gl.upfront", "p", offerMoney(u.Total, c.Currency)))
	}
	if c.Deal == "rent" {
		if f := d.Furnish; f != "" {
			parts = append(parts, p.t("sys.seo.fy.gl.s", "s", p.t("sys.seo.fy.furnish."+f)))
		}
		parts = append(parts, p.t("sys.seo.fy.gl.s", "s", p.houseMove(c)))
	}
	if s := d.Same; s != nil {
		k := "sys.seo.fy.gl.same_sale"
		if houseMonthly(c.Deal, c.BizDeal) {
			k = "sys.seo.fy.gl.same_rent"
		}
		parts = append(parts, p.t(k, "n", strconv.Itoa(s.N), "range", houseRange(s.Min, s.Max, c.Currency), "median", offerMoney(s.Median, c.Currency)))
	}
	parts = append(parts, p.t("sys.seo.fy.gl.posted", "date", c.FirstAt.Format("2006-01-02"), "code", c.Code))
	return strings.Join(parts, glanceJoin(p.lang))
}

// houseMove is when one can move in: 现在能住, 2027-01-05 可住.
func (p *page) houseMove(c *HouseCard) string {
	if c.MoveIn == nil || !c.MoveIn.After(time.Now()) {
		return p.t("sys.seo.fy.move_now")
	}
	return p.t("sys.seo.fy.move_on", "d", c.MoveIn.Format("2006-01-02"))
}

// houseLDType is the kind of place a home is in schema.org's words (FY74).
func houseLDType(c *HouseCard) string {
	switch c.Kind {
	case "room", "bed":
		return "Room"
	case "shop", "office", "warehouse":
		return "Place"
	}
	switch {
	case c.Building != "":
		return "Apartment"
	case c.Deal == "sale":
		return "SingleFamilyResidence"
	}
	return "House"
}

// house is a home's page (FY74): its first screen for everyone who may see
// it; RealEstateListing, and listed, only when search engines are given it.
func (p *page) house(code string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	if up := strings.ToUpper(code); up != code {
		return redirect(p.local("/homes/"+up) + p.query()), nil
	}
	var id int64
	var status, country string
	var plaza *int64
	var listed, closed, off bool
	err := a.DB.QueryRow(ctx, `SELECT h.id, h.status, h.country_code, h.plaza_id, `+houseSEOSQL+`,
			coalesce((SELECT c.closed_at IS NOT NULL FROM customers c WHERE c.id = h.customer_id), false),
			EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = h.customer_id AND cp.off_at IS NOT NULL)
		FROM house_listings h WHERE h.code = $1`, code).Scan(&id, &status, &country, &plaza, &listed, &closed, &off)
	switch {
	case isNoRows(err):
		return gonePage(http.StatusNotFound), nil
	case err != nil:
		return nil, err
	case status == "deleted" || status == "removed" || closed:
		return gonePage(http.StatusGone), nil
	case status == "pending" || off:
		// being looked at, or its lister left the community: nothing here
		return gonePage(http.StatusOK), nil
	}
	d, err := a.HouseOf(ctx, code, 0, nil, p.lang)
	if err == errHouseNotFound {
		// a store stopped or gone: the app says so
		return gonePage(http.StatusOK), nil
	}
	if err != nil {
		return nil, err
	}
	c := d.HouseCard
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	listed = listed && rules.IndexPlaza && d.Ended == ""
	mall := a.mallOrigin(p.reqOrigin)
	lang := d.Lang
	if !IsLang(lang) {
		lang = ""
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/homes/"+c.Code, lang), Lang: p.lang, Kind: "plaza"}
	if !listed {
		h.Robots = robotsNoIndex
	}
	var plazaID int64
	if plaza != nil {
		plazaID = *plaza
	}
	city, err := p.meetupCity(country, plazaID)
	if err != nil {
		return nil, err
	}
	brand := p.t("sys.seo.brand")
	price := p.housePrice(c.Price, c.Currency, c.Deal, c.BizDeal)
	kind := p.houseKindName(c.Deal, c.Kind, c.BizDeal)
	place := p.housePlace(c, city)
	glance := p.houseGlance(d, city, country)
	h.Title = strings.Join(nonEmpty(c.Title, price, firstOf(cityName(city, p.lang), c.Area)), " · ") + " - " + brand
	h.Description = seoClip(glance, p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical

	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: p.t("sys.seo.fy.title"), Href: p.local("/homes")}}
	if city != nil {
		crumbs = append(crumbs, fsLink{Text: p.t("sys.seo.fy.city_h1."+c.Deal, "city", city.nameIn(p.lang)),
			Href: p.local(cityPath("homes/"+c.Deal, city.Country, city.Slug, ""))})
	}
	if c.BuildingCode != "" {
		crumbs = append(crumbs, fsLink{Text: c.Building, Href: p.local("/homes/b/" + c.BuildingCode)})
	}
	v := fsHouse{Crumbs: crumbs, H1: c.Title, Price: price, Sub: strings.Join(nonEmpty(kind, p.houseRooms(c), place), " · "),
		Glance: glance, Body: d.Intro, Note: p.t("sys.seo.fy.ask_note")}
	switch {
	case d.Ended == "done" && c.Deal == "sale" || d.Ended == "done" && c.BizDeal == "sale":
		v.Notice = p.t("sys.seo.fy.ended.done_sale")
	case d.Ended == "done":
		v.Notice = p.t("sys.seo.fy.ended.done_rent")
	case d.Ended != "":
		v.Notice = p.t("sys.seo.fy.ended." + d.Ended)
	case c.SaidGone:
		v.Notice = p.t("sys.seo.fy.said_gone")
	default:
		v.Notice = p.t("sys.seo.fy.safe")
	}

	// the facts: never a number to call, a door or the lister's name
	v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.kind"), Text: strings.Join(nonEmpty(p.t("sys.seo.fy.deal."+c.Deal), kind), " · ")})
	if r := p.houseRooms(c); r != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.rooms"), Text: r})
	}
	if place != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.where"), Text: place})
	}
	if u := d.UpfrontOf; u != nil && u.Total > 0 {
		adv, dep := 0, 0
		if c.Advance != nil {
			adv = *c.Advance
		}
		if c.Deposit != nil {
			dep = *c.Deposit
		}
		s := p.t("sys.seo.fy.upfront_of", "p", offerMoney(u.Total, c.Currency), "a", strconv.Itoa(adv), "d", strconv.Itoa(dep))
		if u.AgentFee > 0 {
			s = p.t("sys.seo.fy.upfront_of_agent", "p", offerMoney(u.Total, c.Currency), "a", strconv.Itoa(adv), "d", strconv.Itoa(dep),
				"f", offerMoney(u.AgentFee, c.Currency))
		}
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.upfront"), Text: s})
	}
	if c.Deal == "rent" && d.Furnish != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.furnish"), Text: p.t("sys.seo.fy.furnish." + d.Furnish)})
	}
	if houseMonthly(c.Deal, c.BizDeal) {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.move"), Text: p.houseMove(c)})
		if d.MinMonths != nil && *d.MinMonths > 0 {
			v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.min"), Text: p.t("sys.seo.fy.months", "n", strconv.Itoa(*d.MinMonths))})
		}
	}
	if c.Deal == "sale" && d.ForeignOK != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.foreign"), Text: p.t("sys.seo.fy.foreign." + d.ForeignOK)})
	}
	if d.Presale != nil {
		v.Facts = append(v.Facts, fsFact{Label: firstOf(d.Presale.Name, p.t("sys.seo.fy.f.presale")), Text: d.Presale.Number})
	}
	v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.fy.f.code"), Text: c.Code},
		fsFact{Label: p.t("sys.seo.fy.f.posted"), Text: c.FirstAt.Format("2006-01-02")})
	if c.BuildingCode != "" {
		v.Action = &fsLink{Text: p.t("sys.seo.fy.in_building", "name", c.Building), Href: p.local("/homes/b/" + c.BuildingCode)}
	}

	// who lists it: a store with its page; a customer by the name the
	// community knows, with their page when it is listed
	role := p.t("sys.seo.fy.role." + d.Role)
	v.Seller = fsLink{Text: strings.Join(nonEmpty(role, c.Lister.Face.Name), " · ")}
	org := map[string]any{"@type": "Person", "name": c.Lister.Face.Name}
	if c.Lister.Kind == "store" {
		org["@type"] = "RealEstateAgent"
		if c.Lister.Face.Slug != "" {
			pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.slug=$1`, c.Lister.Face.Slug))
			switch {
			case err == nil && pb.indexable():
				home := a.home(pb, p.reqOrigin)
				v.Seller.Href, org["url"] = langURL(home, p.urlLang), home
			case err != nil && err != ErrNotFound:
				return nil, err
			}
		}
	} else if c.Lister.Face.Handle != "" {
		ok, err := a.personListed(ctx, c.Lister.Face.Handle)
		if err != nil {
			return nil, err
		}
		if ok {
			v.Seller.Href = p.local("/u/" + c.Lister.Face.Handle)
			org["url"] = mall + "/u/" + c.Lister.Face.Handle
		}
	}

	var pics []string
	for _, ph := range slices.Concat(d.AllPhotos, d.Renders) {
		if len(pics) == 6 {
			break
		}
		pics = append(pics, p.abs(ph.URL))
	}
	if len(pics) > 0 {
		v.Hero, v.Pics = pics[0], pics[1:]
		h.Preload, h.OGImage = pics[0], pics[0]
	}
	// more of the same deal in its city, given to search engines too
	if plazaID != 0 && rules.IndexPlaza {
		more, err := a.seoHouses(ctx, ` AND h.plaza_id = $1 AND h.id <> $2 AND h.deal = $3`, houseSEOMore, plazaID, id, c.Deal)
		if err != nil {
			return nil, err
		}
		for _, x := range more {
			v.Similar = append(v.Similar, p.houseItem(x, city))
		}
		if len(v.Similar) > 0 {
			v.SimilarLabel = p.t("sys.seo.fy.more", "city", firstOf(cityName(city, p.lang), c.Area))
		}
	}
	h.Body = render(fsHouseTpl, v)
	if !listed {
		return h, nil
	}

	// schema.org RealEstateListing (FY74): its price and what is offered,
	// the address to the building or street, a point only for a building
	addr := map[string]any{"@type": "PostalAddress", "addressCountry": country}
	if l := firstOf(cityName(city, p.lang), c.Area); l != "" {
		addr["addressLocality"] = l
	}
	if s := firstOf(c.Building, d.Street); s != "" {
		addr["streetAddress"] = s
	}
	item := map[string]any{"@type": houseLDType(c), "name": c.Title, "address": addr}
	if d.Point.Circle == 0 {
		item["geo"] = map[string]any{"@type": "GeoCoordinates", "latitude": d.Point.Lat, "longitude": d.Point.Lng}
	}
	if houseHasBeds(c.Deal, c.Kind) {
		item["numberOfRooms"] = max(c.Beds, 1)
		item["numberOfBedrooms"] = c.Beds
	}
	if c.Baths > 0 {
		item["numberOfBathroomsTotal"] = c.Baths
	}
	if c.SizeSqm > 0 {
		item["floorSize"] = map[string]any{"@type": "QuantitativeValue", "value": c.SizeSqm, "unitCode": "MTK"}
	}
	amount := strconv.FormatFloat(float64(c.Price)/100, 'f', -1, 64)
	offer := map[string]any{"@type": "Offer", "price": amount, "priceCurrency": c.Currency, "url": h.Canonical,
		"availability": "https://schema.org/InStock", "businessFunction": "http://purl.org/goodrelations/v1#Sell", "itemOffered": item, "offeredBy": org}
	if houseMonthly(c.Deal, c.BizDeal) {
		offer["businessFunction"] = "http://purl.org/goodrelations/v1#LeaseOut"
		offer["priceSpecification"] = map[string]any{"@type": "UnitPriceSpecification", "price": amount, "priceCurrency": c.Currency,
			"unitCode": "MON", "referenceQuantity": map[string]any{"@type": "QuantitativeValue", "value": 1, "unitCode": "MON"}}
	}
	listing := map[string]any{"@type": "RealEstateListing", "@id": h.Canonical + "#listing", "url": h.Canonical, "name": c.Title,
		"datePosted": c.FirstAt.UTC().Format(time.RFC3339), "dateModified": c.UpdatedAt.UTC().Format(time.RFC3339),
		"inLanguage": hreflang(firstOf(lang, p.lang)), "offers": offer}
	if desc := ellipsis(oneLine(firstOf(d.Intro, glance)), 500); desc != "" {
		listing["description"] = desc
	}
	if len(pics) > 0 {
		listing["image"] = pics
	}
	// its first video for the search of videos, as a post's (FY74)
	if len(d.Videos) > 0 {
		f, err := a.pageVideo(ctx, d.Videos[0])
		if err != nil {
			return nil, err
		}
		if f != nil {
			m := d.Videos[0]
			listing["video"] = map[string]any{"@type": "VideoObject", "name": c.Title, "description": h.Description,
				"thumbnailUrl": []string{f.Poster}, "contentUrl": f.URL, "uploadDate": c.FirstAt.UTC().Format(time.RFC3339),
				"duration": fmt.Sprintf("PT%dM%dS", m.Secs/60, m.Secs%60), "width": m.W, "height": m.H}
		}
	}
	var ld []fsLink
	for _, x := range crumbs {
		ld = append(ld, fsLink{Text: x.Text, Href: mall + p.unlocal(x.Href)})
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{listing, bc}}
	return h, nil
}

// ---- a building's page ----

type fsBuilding struct {
	Crumbs      []fsLink
	H1, Alias   string
	Sub, Glance string
	RangesLabel string
	Ranges      []fsFact
	AskNote     string
	ItemsLabel  string
	Items       []fsPlaceItem
	None        string
	NearLabel   string
	Near        []fsPlaceItem
}

var fsBuildingTpl = fsTemplate("building", fsCrumbs+fsFacts+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
{{if .Alias}}<p class="fs-sub">{{.Alias}}</p>{{end}}
<p class="fs-sub">{{.Sub}}</p>
<p class="fs-text fs-glance">{{.Glance}}</p>
{{if .Ranges}}<section><h2>{{.RangesLabel}}</h2>{{template "facts" .Ranges}}<p class="fs-sub">{{.AskNote}}</p></section>{{end}}
<section><h2>{{.ItemsLabel}}</h2>{{if .Items}}<ul class="fs-cards">{{range $i, $x := .Items}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="{{$x.Shown}}"{{end}} alt="" width="56" height="56"{{if gt $i 3}} loading="lazy"{{end}}>{{end}}
<a href="{{.Href}}"><h2>{{.Name}}</h2></a>{{if .Line}}<p>{{.Line}}</p>{{end}}{{if .Price}}<p class="fs-price">{{.Price}}</p>{{end}}</li>{{end}}</ul>{{else}}<p class="fs-text">{{.None}}</p>{{end}}</section>
{{if .Near}}<section><h2>{{.NearLabel}}</h2><ul class="fs-links">{{range .Near}}<li><a href="{{.Href}}">{{.Name}}</a>{{if .Line}} · {{.Line}}{{end}}</li>{{end}}</ul></section>{{end}}
</main>`)

// houseBuilding is a building's page (FY75): its name, what each kind asks
// and its homes search engines are given; listed with a couple of them.
func (p *page) houseBuilding(code string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	if up := strings.ToUpper(code); up != code {
		return redirect(p.local("/homes/b/"+up) + p.query()), nil
	}
	// how many and what they cost, as the list below: not of a home whose
	// lister keeps out of search engines (review bea0966 B51b-16)
	b, err := a.houseBuildingOf(ctx, code, 0, p.lang, " AND "+housesSEOSQL)
	if err == errHouseBuildingNotFound {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	if b.Moved != "" {
		// merged into another (FY76): its link leads there
		return redirect(p.local("/homes/b/"+b.Moved) + p.query()), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	city, err := p.meetupCity(b.Country, b.PlazaID)
	if err != nil {
		return nil, err
	}
	var homes []*HouseCard
	if rules.IndexPlaza {
		var id int64
		if err := a.DB.QueryRow(ctx, `SELECT id FROM house_buildings WHERE code=$1`, b.Code).Scan(&id); err != nil {
			return nil, err
		}
		if homes, err = a.seoHouses(ctx, ` AND h.building_id = $1`, houseBuildingHomes, id); err != nil {
			return nil, err
		}
	}
	mall := a.mallOrigin(p.reqOrigin)
	path := "/homes/b/" + b.Code
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang, Kind: "plaza"}
	langs := indexLangs([]string{b.Country}, nil)
	switch {
	case !rules.IndexPlaza || len(homes) < houseSEOBuildingMin || b.PlazaID != 0 && !shown[b.PlazaID]:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if p.self()+p.query() == h.Canonical {
		h.Alternates = alternates(mall+path, langs)
	}
	brand := p.t("sys.seo.brand")
	place := strings.Join(nonEmpty(b.Area, cityName(city, p.lang)), " · ")
	glance := p.t("sys.seo.fy.b.glance", "name", b.Name, "place", firstOf(place, countryName(b.Country, p.lang)),
		"rent", strconv.Itoa(b.Rent), "sale", strconv.Itoa(b.Sale))
	h.Title = strings.Join(nonEmpty(b.Name, p.t("sys.seo.fy.b.label"), firstOf(cityName(city, p.lang), b.Area)), " · ") + " - " + brand
	h.SiteName, h.OGTitle, h.OGURL = brand, h.Title, h.Canonical

	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: p.t("sys.seo.fy.title"), Href: p.local("/homes")}}
	if city != nil {
		crumbs = append(crumbs, fsLink{Text: p.t("sys.seo.fy.city_h1.rent", "city", city.nameIn(p.lang)),
			Href: p.local(cityPath("homes/rent", city.Country, city.Slug, ""))})
	}
	crumbs = append(crumbs, fsLink{Text: b.Name, Href: p.local(path)})
	v := fsBuilding{Crumbs: crumbs, H1: b.Name, Alias: b.Alias, Sub: place, RangesLabel: p.t("sys.seo.fy.b.ranges"),
		AskNote: p.t("sys.seo.fy.ask_note"), ItemsLabel: p.t("sys.seo.fy.b.homes"), None: p.t("sys.seo.fy.none"), NearLabel: p.t("sys.seo.fy.b.near")}
	var lines []string
	for i, g := range b.Ranges {
		hg := houseGroup{deal: g.Deal, kind: g.Kind, biz: g.BizDeal, beds: -1, n: g.N, min: g.Min, max: g.Max, med: g.Median}
		if houseHasBeds(g.Deal, g.Kind) {
			hg.beds = g.Beds
		}
		name := p.houseGroupName(hg)
		if hg.beds >= 0 {
			name = p.houseBedsName(g.Beds, false) + " · " + p.houseKindName(g.Deal, g.Kind, g.BizDeal)
		}
		line := p.houseGroupLine(hg, b.Currency)
		v.Ranges = append(v.Ranges, fsFact{Label: name, Text: line})
		if i < houseSEOGroups {
			lines = append(lines, p.t("sys.seo.fy.gl.group", "name", name, "line", line))
		}
	}
	if len(lines) > 0 {
		glance += glanceJoin(p.lang) + strings.Join(lines, glanceJoin(p.lang)) + glanceJoin(p.lang) + p.t("sys.seo.fy.gl.ask")
	}
	v.Glance = glance
	h.Description = seoClip(glance, p.lang)
	h.OGDescription = h.Description
	var items []any
	for _, x := range homes {
		v.Items = append(v.Items, p.houseItem(x, city))
		items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "url": mall + "/homes/" + x.Code, "name": x.Title})
		if h.OGImage == "" && x.Cover != nil {
			h.OGImage = p.abs(x.Cover.URL)
		}
	}
	for _, n := range b.Near {
		v.Near = append(v.Near, fsPlaceItem{Name: n.Name, Href: p.local("/homes/b/" + n.Code),
			Line: p.t("sys.seo.fy.b.near_line", "km", p.t("sys.seo.fy.km", "n", strconv.FormatFloat(n.Km, 'f', 1, 64)), "n", strconv.Itoa(n.N))})
	}
	h.Body = render(fsBuildingTpl, v)
	if h.Robots != "" {
		return h, nil
	}
	addr := map[string]any{"@type": "PostalAddress", "addressCountry": b.Country}
	if l := firstOf(cityName(city, p.lang), b.Area); l != "" {
		addr["addressLocality"] = l
	}
	if b.Area != "" {
		addr["streetAddress"] = b.Area
	}
	complex := map[string]any{"@type": "ApartmentComplex", "@id": h.Canonical + "#building", "name": b.Name, "url": h.Canonical,
		"address": addr, "geo": map[string]any{"@type": "GeoCoordinates", "latitude": b.Lat, "longitude": b.Lng}, "description": ellipsis(glance, 500)}
	if b.Alias != "" {
		complex["alternateName"] = b.Alias
	}
	var ld []fsLink
	for _, x := range crumbs {
		ld = append(ld, fsLink{Text: x.Text, Href: mall + p.unlocal(x.Href)})
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{complex,
		map[string]any{"@type": "CollectionPage", "@id": h.Canonical + "#page", "url": h.Canonical, "name": h.Title, "inLanguage": hreflang(p.lang),
			"about": map[string]any{"@id": complex["@id"]}, "mainEntity": map[string]any{"@type": "ItemList", "numberOfItems": len(items), "itemListElement": items}},
		bc}}
	return h, nil
}

// ---- the channel and a city's homes ----

// houseSeen counts the homes search engines are given in each city of the
// plaza, those in its circle as its own page lists them (review bea0966
// B51b-19: counted by the city each was listed in, the sitemap gave pages
// that say they are not to be indexed): of each deal, and of each bedrooms
// (3: three and more) to rent and for sale; and when one last changed.
type houseSeen struct {
	deal map[int64]map[string]int
	beds map[int64]map[string]int // deal|slug
	last map[int64]time.Time
}

func (a *App) houseSeenByCity(ctx context.Context) (*houseSeen, error) {
	rows, err := a.DB.Query(ctx, `WITH z AS (`+plazaCircleSQL+`), at AS (
			SELECT z.id AS city, h.id FROM z JOIN house_listings h ON h.country_code = z.country_code AND `+circleHasSQL("h.shown_lat", "h.shown_lng")+` WHERE `+housesSEOSQL+`
			UNION ALL
			SELECT z.id, h.id FROM z JOIN house_listings h ON h.plaza_id = z.id WHERE z.lat IS NULL AND `+housesSEOSQL+`)
		SELECT at.city, h.deal, h.kind, h.beds, count(*), max(h.updated_at) FROM at JOIN house_listings h ON h.id = at.id GROUP BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &houseSeen{deal: map[int64]map[string]int{}, beds: map[int64]map[string]int{}, last: map[int64]time.Time{}}
	for rows.Next() {
		var plaza int64
		var deal, kind string
		var beds, n int
		var at time.Time
		if err := rows.Scan(&plaza, &deal, &kind, &beds, &n, &at); err != nil {
			return nil, err
		}
		if out.deal[plaza] == nil {
			out.deal[plaza], out.beds[plaza] = map[string]int{}, map[string]int{}
		}
		out.deal[plaza][deal] += n
		if deal != "biz" && houseHasBeds(deal, kind) {
			out.beds[plaza][deal+"|"+houseBedsSlug(beds)] += n
		}
		if at.After(out.last[plaza]) {
			out.last[plaza] = at
		}
	}
	return out, rows.Err()
}

// houseCitiesListed are the plaza's cities customers see with homes search
// engines are given.
func (a *App) houseCitiesListed(ctx context.Context, seen *houseSeen) ([]*seoCity, error) {
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	all, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []*seoCity
	for _, c := range all {
		if shown[c.ID] && len(seen.deal[c.ID]) > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// homes is the channel's page for search engines (FY73): with no city, the
// cities with homes and the newest; a city's, its homes of a deal (and of
// some bedrooms) in its circle, what each kind asks and its buildings.
func (p *page) homes(deal, cc, slug, beds string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	seen, err := a.houseSeenByCity(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := a.houseCitiesListed(ctx, seen)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	brand := p.t("sys.seo.brand")
	title := p.t("sys.seo.fy.title")
	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: title, Href: p.local("/homes")}}

	if cc == "" {
		h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/homes", p.urlLang), Lang: p.lang, Kind: "plaza"}
		var cs []string
		for _, c := range listed {
			if x := strings.ToLower(c.Country); !hasLang(cs, x) {
				cs = append(cs, x)
			}
		}
		langs := indexLangs(cs, nil)
		switch {
		case !rules.IndexPlaza || len(listed) == 0:
			h.Robots = robotsNoIndexFollow
		case p.urlLang != "" && !hasLang(langs, p.urlLang):
			h.Robots = robotsNoIndex
		}
		if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
			h.Alternates = alternates(mall+"/homes", langs)
		}
		h1 := p.t("sys.seo.fy.h1")
		h.Title, h.Description = h1+" - "+brand, seoClip(p.t("sys.seo.fy.desc"), p.lang)
		h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
		v := fsPlace{Everywhere: true, Crumbs: crumbs[:1], H1: h1, Intro: h.Description, CitiesLabel: p.t("sys.seo.by_city")}
		for _, c := range listed {
			for _, d := range houseDealKinds {
				if n := seen.deal[c.ID][d]; n >= houseSEOCityMin {
					v.Cities = append(v.Cities, fsLink{Text: p.t("sys.seo.fy.city_h1."+d, "city", c.nameIn(p.lang)) + " " + strconv.Itoa(n),
						Href: p.local(cityPath("homes/"+d, c.Country, c.Slug, ""))})
				}
			}
		}
		byID := map[int64]*seoCity{}
		for _, c := range listed {
			byID[c.ID] = c
		}
		if rules.IndexPlaza {
			list, err := a.seoHouses(ctx, "", houseSEOLatest)
			if err != nil {
				return nil, err
			}
			for _, x := range list {
				var c *seoCity
				if pl, err := a.housePlaza(ctx, x.Code); err == nil {
					c = byID[pl]
				}
				v.Items = append(v.Items, p.houseItem(x, c))
			}
		}
		if len(v.Items) == 0 {
			v.None = p.t("sys.seo.fy.none")
		}
		h.Body = render(fsPlaceTpl, v)
		return h, nil
	}

	city, _, moved, err := a.cityOf(ctx, cc, slug)
	if err == ErrNotFound {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	if moved != "" {
		return redirect(p.local(cityPath("homes/"+deal, cc, moved, beds)) + p.query()), nil
	}
	if deal == "biz" && beds != "" {
		return redirect(p.local(cityPath("homes/biz", cc, city.Slug, "")) + p.query()), nil
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	path := cityPath("homes/"+deal, cc, city.Slug, beds)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang, Kind: "plaza"}
	name := city.nameIn(p.lang)
	h1 := p.t("sys.seo.fy.city_h1."+deal, "city", name)
	if beds != "" {
		h1 = p.t("sys.seo.fy.beds_h1."+deal, "city", name, "beds", p.houseBedsName(houseBedsOf(beds), true))
	}
	crumbs = append(crumbs, fsLink{Text: p.t("sys.seo.fy.city_h1."+deal, "city", name), Href: p.local(cityPath("homes/"+deal, cc, city.Slug, ""))})
	if beds != "" {
		crumbs = append(crumbs, fsLink{Text: h1, Href: p.local(path)})
	}
	intro := p.t("sys.seo.fy.city_intro."+deal, "city", name)
	v := fsPlace{Crumbs: crumbs, H1: h1, CitiesLabel: p.t("sys.seo.cities_in", "country", countryName(cc, p.lang))}
	// the bedrooms of this deal, and the other deals here, with enough homes
	if deal != "biz" {
		for _, s := range houseBedSlugs {
			if n := seen.beds[city.ID][deal+"|"+s]; n >= houseSEOBedsMin && s != beds {
				v.Cats = append(v.Cats, fsLink{Text: p.houseBedsName(houseBedsOf(s), true) + " " + strconv.Itoa(n), Href: p.local(cityPath("homes/"+deal, cc, city.Slug, s))})
			}
		}
	}
	for _, d := range houseDealKinds {
		if n := seen.deal[city.ID][d]; d != deal && n >= houseSEOCityMin {
			v.Cats = append(v.Cats, fsLink{Text: p.t("sys.seo.fy.deal."+d) + " " + strconv.Itoa(n), Href: p.local(cityPath("homes/"+d, cc, city.Slug, ""))})
		}
	}
	for _, x := range listed {
		if x.ID != city.ID && strings.EqualFold(x.Country, cc) && seen.deal[x.ID][deal] >= houseSEOCityMin {
			v.Cities = append(v.Cities, fsLink{Text: x.nameIn(p.lang), Href: p.local(cityPath("homes/"+deal, x.Country, x.Slug, ""))})
		}
	}
	var items []any
	n := 0
	if rules.IndexPlaza && shown[city.ID] {
		// those in the city's circle, as the channel shows them (PLAZA_RADIUS §10); with no middle yet, its own
		where, args := ` AND h.deal = $1`, []any{deal}
		circle, err := circleOf(ctx, a.DB, city.ID)
		if err != nil {
			return nil, err
		}
		if circle != nil {
			w, more := circle.circleWhere("h.shown_lat", "h.shown_lng", 3)
			where += ` AND h.country_code = $2` + w
			args = append(args, circle.Country)
			args = append(args, more...)
		} else {
			where += ` AND h.plaza_id = $2`
			args = append(args, city.ID)
		}
		if b := houseBedsOf(beds); b >= 0 {
			where += ` AND h.kind NOT IN ('room', 'bed')`
			if b == 3 {
				where += ` AND h.beds >= 3`
			} else {
				where += fmt.Sprintf(` AND h.beds = %d`, b)
			}
		}
		list, err := a.seoHouses(ctx, where, houseSEOCityList, args...)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			v.Items = append(v.Items, p.houseItem(x, city))
			items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "url": mall + "/homes/" + x.Code, "name": x.Title})
		}
		// what each kind asks here (the glance): of all of them, not only those listed above
		rows, err := a.DB.Query(ctx, `SELECT h.deal, h.kind, h.biz_deal, h.beds, h.price, h.currency FROM house_listings h WHERE `+housesSEOSQL+where+` LIMIT 5000`, args...)
		if err != nil {
			return nil, err
		}
		var all []houseGroupRow
		currency := ""
		for rows.Next() {
			var r houseGroupRow
			var cur string
			if err := rows.Scan(&r.deal, &r.kind, &r.biz, &r.beds, &r.price, &cur); err != nil {
				rows.Close()
				return nil, err
			}
			if currency == "" {
				currency = cur
			}
			if cur == currency {
				all = append(all, r)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		n = len(all)
		if n > 0 {
			lines := []string{p.t("sys.seo.fy.gl.count."+deal, "place", h1, "n", strconv.Itoa(n))}
			for i, g := range houseGroupsOf(all) {
				if i == houseSEOGroups {
					break
				}
				lines = append(lines, p.t("sys.seo.fy.gl.group", "name", p.houseGroupName(g), "line", p.houseGroupLine(g, currency)))
			}
			lines = append(lines, p.t("sys.seo.fy.gl.ask"))
			v.Note = strings.Join(lines, glanceJoin(p.lang))
		}
		// its buildings with the most homes of this deal
		brows, err := a.DB.Query(ctx, `SELECT b.code, b.name, count(*) FROM house_listings h JOIN house_buildings b ON b.id = h.building_id
			WHERE `+housesSEOSQL+where+` AND b.merged_into IS NULL GROUP BY b.id ORDER BY count(*) DESC, b.name LIMIT `+strconv.Itoa(houseSEOBuildings), args...)
		if err != nil {
			return nil, err
		}
		var bl []fsPlaceItem
		for brows.Next() {
			var code, bname string
			var k int
			if err := brows.Scan(&code, &bname, &k); err != nil {
				brows.Close()
				return nil, err
			}
			bl = append(bl, fsPlaceItem{Name: bname, Href: p.local("/homes/b/" + code), Line: p.t("sys.seo.fy.b.n", "n", strconv.Itoa(k))})
		}
		brows.Close()
		if err := brows.Err(); err != nil {
			return nil, err
		}
		if len(bl) > 0 {
			v.Lists = append(v.Lists, fsRank{Title: p.t("sys.seo.fy.b.list"), Items: bl, Note: p.t("sys.seo.fy.ask_note")})
		}
	}
	v.Intro = intro
	h.Title = h1 + " - " + brand
	h.Description = seoClip(firstOf(v.Note, intro), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	least := houseSEOCityMin
	if beds != "" {
		least = houseSEOBedsMin
	}
	langs := indexLangs([]string{city.Country}, nil)
	switch {
	case !rules.IndexPlaza || !shown[city.ID] || n < least:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if p.self()+p.query() == h.Canonical {
		h.Alternates = alternates(mall+path, langs)
	}
	if len(v.Items) == 0 {
		v.None = p.t("sys.seo.fy.none")
	}
	h.Body = render(fsPlaceTpl, v)
	var ld []fsLink
	for _, x := range crumbs {
		ld = append(ld, fsLink{Text: x.Text, Href: mall + p.unlocal(x.Href)})
	}
	list := map[string]any{"@type": "ItemList", "numberOfItems": len(items)}
	if len(items) > 0 {
		list["itemListElement"] = items
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{
		map[string]any{"@type": "CollectionPage", "@id": h.Canonical + "#page", "url": h.Canonical, "name": h1,
			"description": h.Description, "inLanguage": hreflang(p.lang), "mainEntity": list},
		bc,
	}}
	return h, nil
}

// housePlaza is the city a home is in (0 none).
func (a *App) housePlaza(ctx context.Context, code string) (int64, error) {
	var id *int64
	err := a.DB.QueryRow(ctx, `SELECT plaza_id FROM house_listings WHERE code=$1`, code).Scan(&id)
	if err != nil || id == nil {
		return 0, err
	}
	return *id, nil
}

// ---- the sitemap ----

// houseURLs are the channel, its cities' pages of each deal and bedrooms
// with enough homes, the buildings with enough, and the homes search
// engines are given (FY73).
func (a *App) houseURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil || !rules.IndexPlaza {
		return nil, err
	}
	seen, err := a.houseSeenByCity(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := a.houseCitiesListed(ctx, seen)
	if err != nil {
		return nil, err
	}
	var urls []smURL
	if len(listed) > 0 {
		var cs []string
		for _, c := range listed {
			if x := strings.ToLower(c.Country); !hasLang(cs, x) {
				cs = append(cs, x)
			}
		}
		u := origin + "/homes"
		urls = append(urls, smURL{Loc: u, Alts: alternates(u, indexLangs(cs, nil))})
		for _, c := range listed {
			alts := indexLangs([]string{c.Country}, nil)
			last := seen.last[c.ID]
			for _, d := range houseDealKinds {
				if seen.deal[c.ID][d] >= houseSEOCityMin {
					u := origin + cityPath("homes/"+d, c.Country, c.Slug, "")
					urls = append(urls, smURL{Loc: u, Alts: alternates(u, alts), LastMod: &last})
				}
				if d == "biz" {
					continue
				}
				for _, s := range houseBedSlugs {
					if seen.beds[c.ID][d+"|"+s] >= houseSEOBedsMin {
						u := origin + cityPath("homes/"+d, c.Country, c.Slug, s)
						urls = append(urls, smURL{Loc: u, Alts: alternates(u, alts), LastMod: &last})
					}
				}
			}
		}
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	brows, err := a.DB.Query(ctx, `SELECT b.code, b.country_code, coalesce(b.plaza_id, 0), max(h.updated_at) FROM house_listings h
		JOIN house_buildings b ON b.id = h.building_id
		WHERE `+housesSEOSQL+` AND b.merged_into IS NULL GROUP BY b.id HAVING count(*) >= `+strconv.Itoa(houseSEOBuildingMin)+` LIMIT 20000`)
	if err != nil {
		return nil, err
	}
	for brows.Next() {
		var code, cc string
		var plaza int64
		var at time.Time
		if err := brows.Scan(&code, &cc, &plaza, &at); err != nil {
			brows.Close()
			return nil, err
		}
		if plaza != 0 && !shown[plaza] {
			continue
		}
		u := origin + "/homes/b/" + code
		urls = append(urls, smURL{Loc: u, Alts: alternates(u, indexLangs([]string{cc}, nil)), LastMod: &at})
	}
	brows.Close()
	if err := brows.Err(); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT h.code, h.lang, h.updated_at FROM house_listings h WHERE `+housesSEOSQL+`
		ORDER BY coalesce(h.first_published_at, h.created_at) DESC, h.id DESC LIMIT 40000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code, lang string
		var at time.Time
		if err := rows.Scan(&code, &lang, &at); err != nil {
			return nil, err
		}
		if !IsLang(lang) {
			lang = ""
		}
		urls = append(urls, smURL{Loc: langURL(origin+"/homes/"+code, lang), LastMod: &at})
	}
	return urls, rows.Err()
}

// ---- a real estate agent's page ----

// homesOnlyPage is the page of a store that only lists homes (FY55,
// §23.9): its card, its license and the homes search engines are given
// (FY74), in place of the products a store's page lists.
func (p *page) homesOnlyPage(h *PageHead, b *pageBrand, sf *Storefront, name, in string, here bool) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	br := sf.Branch
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.BrandHouses(ctx, b.ID, 0, 0)
	if err != nil {
		return nil, err
	}
	var homes []*HouseCard
	rent, sale := 0, 0
	if rules.IndexPlaza {
		if homes, err = a.seoHouses(ctx, ` AND h.brand_id = $1`, houseSEOCityList, b.ID); err != nil {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE h.deal = 'rent' OR h.deal = 'biz' AND h.biz_deal <> 'sale'), count(*) FILTER (WHERE h.deal = 'sale' OR h.biz_deal = 'sale')
			FROM house_listings h WHERE `+housesSEOSQL+` AND h.brand_id = $1`, b.ID).Scan(&rent, &sale); err != nil {
			return nil, err
		}
	}
	agent := p.t("sys.seo.fy.agent")
	h.Title = name + in + " · " + agent
	h.Description = p.t("sys.seo.fy.agent_desc", "store", name, "in", in, "rent", strconv.Itoa(rent), "sale", strconv.Itoa(sale))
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

	v := fsStore{Name: name, Place: strings.Join(nonEmpty(br.District, br.City), " · "), Kinds: agent, Hero: cover, Logo: logo,
		Glance: h.Description, Intro: firstOf(br.IntroTr, br.Intro)}
	var crumbs []fsLink // in the mall: 广场 › 房屋 › the agent
	if !p.site.OwnSite() {
		crumbs = []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: p.t("sys.seo.fy.title"), Href: p.local("/homes")}}
		v.Crumbs = crumbs
	}
	if l := out.StoreNo; l != nil {
		text := l.Number
		if l.Checked != nil {
			text += " · " + p.t("sys.seo.fy.license_ok")
		}
		v.Facts = append(v.Facts, fsFact{Label: firstOf(l.Name, p.t("sys.seo.fy.license")), Text: text})
	}
	if br.Address != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.address"), Text: br.Address})
	}
	v.JobsLabel = p.t("sys.seo.fy.agent_homes")
	for _, x := range homes {
		v.Jobs = append(v.Jobs, fsLink{Text: x.Title + " · " + p.housePrice(x.Price, x.Currency, x.Deal, x.BizDeal), Href: p.local("/homes/" + x.Code)})
	}
	h.Body = render(fsStoreTpl, v)

	switch {
	case here:
		org := map[string]any{"@type": "RealEstateAgent", "@id": h.Canonical + "#org", "name": name, "url": h.Canonical, "description": h.Description}
		if br.NameEn != "" && br.NameEn != name {
			org["alternateName"] = br.NameEn
		}
		if logo != "" {
			org["logo"], org["image"] = logo, firstOf(cover, logo)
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
		if l := out.StoreNo; l != nil {
			org["identifier"] = map[string]any{"@type": "PropertyValue", "name": firstOf(l.Name, p.t("sys.seo.fy.license")), "value": l.Number}
		}
		graph := []any{org}
		if len(homes) > 0 {
			mall := a.mallOrigin(p.reqOrigin)
			var items []any
			for _, x := range homes {
				items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "url": mall + "/homes/" + x.Code, "name": x.Title})
			}
			graph = append(graph, map[string]any{"@type": "ItemList", "@id": h.Canonical + "#homes", "name": v.JobsLabel, "numberOfItems": len(items), "itemListElement": items})
		}
		h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": graph}
	case !p.site.OwnSite():
		var ld []fsLink
		for _, c := range crumbs {
			ld = append(ld, fsLink{Text: c.Text, Href: a.mallOrigin(p.reqOrigin) + c.Href})
		}
		h.JSONLD = breadcrumbs(append(ld, fsLink{Text: name, Href: p.self()}))
	}
	return h, nil
}
