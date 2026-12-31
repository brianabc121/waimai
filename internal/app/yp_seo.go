package app

// 黄页 for search engines and AI answers (docs/YELLOW_PAGES_DESIGN.md §14,
// HY63, HY64, §22.6): an entry's page with its first screen and schema.org
// structured data (a business or an institution as the closest kind of
// LocalBusiness, a person's services as a Service without their number),
// the directory's cities and a city's categories, and their sitemap. Only
// entries kept by the one they are of, out, not looked at first, without
// the yellow bar are given to search engines (ypSEOSQL); the others still
// get a first screen (a link shared in a chat shows its name) but say
// noindex, and never show a number.

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

var (
	ypPagePath = regexp.MustCompile(`^/directory/([A-Za-z0-9]{8})/?$`)
	ypDirPath  = regexp.MustCompile(`^/directory(/([a-z]{2})/([a-z0-9-]+)(/([a-z][a-z0-9-]{1,30}))?)?/?$`)
)

// ypSEO: an entry (e, its post p) search engines are given (HY64): out
// and passed; kept by the one it is of (登我自己的, claimed, a store's, the
// platform's, one the platform put in once a person checked it, YY68),
// never one someone else recommended and nobody claimed;
// without the yellow bar; a customer's who lets search engines show what
// they post, a store's whose page is listed (as meetupSEOSQL); not in a city
// whose plaza the platform keeps out (SEO §13.2), nor a country with the
// directory off (HY62).
func ypSEO(many bool) string {
	const brandOK = `brands ybr JOIN branches yb ON yb.id = ybr.branch_id AND yb.deleted_at IS NULL
			JOIN merchants ym ON ym.id = yb.merchant_id AND ym.deleted_at IS NULL
		WHERE ybr.status = 'active' AND ym.status <> 'suspended' AND (yb.opened_at IS NOT NULL OR 'hire' = ANY (yb.service_modes) OR 'homes' = ANY (yb.service_modes))`
	return `e.status = 'live' AND p.status = 'published' AND NOT p.held
	AND (e.customer_id IS NOT NULL AND e.added_by IS NULL OR e.claimed_at IS NOT NULL OR e.branch_id IS NOT NULL OR e.by_admin IS NOT NULL
		OR e.ops_src IS NOT NULL AND e.verified)
	AND (e.flag_until IS NULL OR e.flag_until <= now() OR e.flag_reason = '')
	AND (e.customer_id IS NULL OR ` + writerOKSQL(many, "e.customer_id") + `)
	AND (e.branch_id IS NULL OR ` + inSet(many, `e.brand_id`, `ybr.id`, brandOK) + `)
	AND NOT ` + inSet(many, `e.plaza_id`, `pz.id`, `plazas pz WHERE pz.seo_plaza_off`) + `
	AND NOT ` + inSet(many, `e.country_code`, `y.country_code`, `yp_countries y WHERE y.mode = 'off'`)
}

// ypSEOSQL is ypSEO of one entry or a few, ypsSEOSQL of a list of them all
// (docs/PERFORMANCE_DESIGN.md P18).
var ypSEOSQL, ypsSEOSQL = ypSEO(false), ypSEO(true)

const (
	// a city's page is given to search engines with so many entries, a
	// city's category with so many (fewer is a thin page)
	ypSEOCityMin = 3
	ypSEOCatMin  = 2
	// what a city's page, a category's and an entry's "nearby" list
	ypSEOCityList = 30
	ypSEOCatList  = 50
	ypSEOMore     = 6
)

// ldYpTypes are schema.org's kinds of the directory's categories (HY64):
// the closest kind of LocalBusiness; institutions an office or an
// organisation. A category the platform adds takes its first level's.
var ldYpTypes = map[string]string{
	"food": "Restaurant", "chinese-restaurant": "Restaurant", "hotpot-bbq": "Restaurant", "tea-coffee": "CafeOrCoffeeShop",
	"bakery": "Bakery", "snacks": "FastFoodRestaurant", "catering": "FoodEstablishment", "food-wholesale": "WholesaleStore",
	"shopping": "Store", "chinese-grocery": "GroceryStore", "convenience": "ConvenienceStore", "phones-digital": "ElectronicsStore",
	"furniture": "FurnitureStore", "clothes-baby": "ClothingStore", "gifts-flowers": "Florist",
	"services": "LocalBusiness", "cleaning": "HomeAndConstructionBusiness", "nanny": "ChildCare", "movers": "MovingCompany",
	"appliance-repair": "HomeAndConstructionBusiness", "aircon": "HVACBusiness", "plumbing-electric": "Plumber", "locksmith": "Locksmith",
	"drain": "Plumber", "laundry": "DryCleaningOrLaundry", "pets": "LocalBusiness", "photo": "ProfessionalService", "wedding": "LocalBusiness",
	"renovation": "GeneralContractor", "interior": "HomeAndConstructionBusiness", "rewiring": "Electrician", "custom-furniture": "FurnitureStore",
	"hardware": "HardwareStore", "curtains-lights": "HomeGoodsStore",
	"auto": "AutomotiveBusiness", "airport-transfer": "AutomotiveBusiness", "car-rental": "AutoRental", "car-repair": "AutoRepair",
	"driving-school": "AutomotiveBusiness", "motorbike": "AutomotiveBusiness",
	"housing": "RealEstateAgent", "real-estate": "RealEstateAgent", "hotels": "LodgingBusiness", "property-mgmt": "RealEstateAgent",
	"education": "LocalBusiness", "chinese-school": "School", "intl-school": "School", "tutoring": "LocalBusiness", "language": "LocalBusiness",
	"arts": "LocalBusiness", "study-abroad": "ProfessionalService",
	"health": "MedicalBusiness", "clinic": "MedicalClinic", "dentist": "Dentist", "tcm": "MedicalClinic", "pharmacy": "Pharmacy",
	"checkup": "MedicalClinic", "counselling": "MedicalBusiness",
	"beauty": "BeautySalon", "hair": "HairSalon", "nails": "NailSalon", "skincare": "BeautySalon", "massage": "DaySpa", "fitness": "ExerciseGym",
	"business": "ProfessionalService", "visa": "ProfessionalService", "translation": "ProfessionalService", "accounting": "AccountingService",
	"company-setup": "ProfessionalService", "lawyer": "LegalService", "printing": "ProfessionalService", "courier": "LocalBusiness",
	"forwarding": "LocalBusiness", "insurance": "InsuranceAgency", "remittance": "FinancialService",
	"community": "Organization", "embassy": "GovernmentOffice", "government": "GovernmentOffice", "hometown": "Organization",
	"chamber": "Organization", "association": "Organization", "religion": "PlaceOfWorship", "media": "Organization",
	"leisure": "EntertainmentBusiness", "ktv": "EntertainmentBusiness", "sports-venue": "SportsActivityLocation", "travel": "TravelAgency",
	"outdoor": "SportsActivityLocation", "board-games": "EntertainmentBusiness",
}

// ldYpType is the kind an entry of a category is (HY64); place says it is a
// place too, with a point and hours (an organisation is not).
func ldYpType(cats map[int64]*YpCategory, catID int64, kind string) (t string, place bool) {
	if c := cats[catID]; c != nil {
		t = ldYpTypes[c.Slug]
		if top := cats[c.ParentID]; t == "" && top != nil {
			t = ldYpTypes[top.Slug]
		}
	}
	if t == "" {
		t = "LocalBusiness"
		if kind == "org" {
			t = "Organization"
		}
	}
	return t, t != "Organization"
}

// ypCatName is a category's name in the page's language: the platform's own
// in every language, one it added in the two it wrote.
func (p *page) ypCatName(c *YpCategory) string {
	if c == nil {
		return ""
	}
	if _, ok := sysTexts["sys.seo.yp.cat."+c.Slug]; ok {
		return p.t("sys.seo.yp.cat." + c.Slug)
	}
	if strings.HasPrefix(p.lang, "zh") {
		return firstOf(c.Names["zh"], c.Names["en"], c.Slug)
	}
	return firstOf(c.Names["en"], c.Names["zh"], c.Slug)
}

// ypHours is an entry's hours in words: 周一–周五 09:00–18:00；周六 10:00–14:00；周日 休息.
func (p *page) ypHours(h YpHours) string {
	switch h.Mode {
	case "24h":
		return p.t("sys.seo.yp.h24")
	case "ask":
		return p.t("sys.seo.yp.ask")
	case "week":
	default:
		return ""
	}
	if len(h.Days) != 7 {
		return ""
	}
	sep := "; "
	if glanceJoin(p.lang) == "" {
		sep = "；"
	}
	var parts []string
	for i := 0; i < 7; {
		j := i
		for j+1 < 7 && slices.Equal(h.Days[j+1], h.Days[i]) {
			j++
		}
		days := p.t("sys.seo.yp.d" + strconv.Itoa(i))
		if j > i {
			days += "–" + p.t("sys.seo.yp.d"+strconv.Itoa(j))
		}
		spans := p.t("sys.seo.yp.closed")
		if len(h.Days[i]) > 0 {
			var s []string
			for _, x := range h.Days[i] {
				s = append(s, x[0]+"–"+x[1])
			}
			spans = strings.Join(s, ", ")
		}
		parts = append(parts, days+" "+spans)
		i = j + 1
	}
	return strings.Join(parts, sep)
}

var ldDays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// ypHoursLD is an entry's hours as structured data: the days of each span.
func ypHoursLD(h YpHours) []any {
	switch {
	case h.Mode == "24h":
		return []any{map[string]any{"@type": "OpeningHoursSpecification", "dayOfWeek": ldDays, "opens": "00:00", "closes": "23:59"}}
	case h.Mode != "week" || len(h.Days) != 7:
		return nil
	}
	var spans [][2]string
	days := map[[2]string][]string{}
	for i, d := range h.Days {
		for _, s := range d {
			if s[1] == "24:00" {
				s[1] = "23:59"
			}
			if days[s] == nil {
				spans = append(spans, s)
			}
			days[s] = append(days[s], ldDays[i])
		}
	}
	var out []any
	for _, s := range spans {
		out = append(out, map[string]any{"@type": "OpeningHoursSpecification", "dayOfWeek": days[s], "opens": s[0], "closes": s[1]})
	}
	return out
}

// ypLangNames are the languages an entry speaks in the page's language.
func (p *page) ypLangNames(codes []string) []string {
	var out []string
	for _, c := range codes {
		if _, ok := sysTexts["sys.seo.jb.lang."+c]; ok {
			out = append(out, p.t("sys.seo.jb.lang."+c))
		}
	}
	return out
}

// ypWhere is where an entry is as its page says it: its area, in its city.
func (p *page) ypWhere(e *ypRow, city *seoCity) string {
	c := cityName(city, p.lang)
	switch {
	case e.Area == "" || strings.EqualFold(e.Area, c):
		return c
	case c == "":
		return e.Area
	}
	return p.t("sys.geo.gl.place", "district", e.Area, "city", c)
}

// ypReach is how far one who goes to people goes, or online.
func (p *page) ypReach(e *ypRow) string {
	switch e.PlaceMode {
	case "visit":
		if e.VisitKm != nil {
			return p.t("sys.seo.yp.visit_km", "n", strconv.Itoa(*e.VisitKm))
		}
		return p.t("sys.seo.yp.visit_city")
	case "online":
		return p.t("sys.seo.yp.online")
	}
	return ""
}

// ypMarkNames are its marks in words (HY9).
func (p *page) ypMarkNames(e *ypRow) []string {
	var out []string
	for _, m := range e.marks() {
		out = append(out, p.t("sys.seo.yp.mark."+m))
	}
	return out
}

// ypGlance is the paragraph an AI answer can quote (docs/GEO_DESIGN.md
// §6.2, 店铺事实 for the directory): made from what the entry says, never
// its numbers.
func (p *page) ypGlance(e *ypRow, cat string, city *seoCity, hours string, langs []string) string {
	sep := p.t("sys.seo.sep")
	where := p.ypWhere(e, city)
	var parts []string
	switch {
	case e.PlaceMode == "visit":
		parts = append(parts, p.t("sys.seo.yp.gl.visit", "name", e.Name, "cat", cat, "area", strings.Join(nonEmpty(where, p.ypReach(e)), " · ")))
	case e.PlaceMode == "online":
		parts = append(parts, p.t("sys.seo.yp.gl.online", "name", e.Name, "cat", cat, "country", countryName(e.Country, p.lang)))
	case e.Address != "":
		parts = append(parts, p.t("sys.seo.yp.gl.shop", "name", e.Name, "cat", cat, "place", firstOf(where, countryName(e.Country, p.lang)), "address", e.Address))
	default:
		parts = append(parts, p.t("sys.seo.yp.gl.place", "name", e.Name, "cat", cat, "place", firstOf(where, countryName(e.Country, p.lang))))
	}
	if hours != "" {
		parts = append(parts, p.t("sys.geo.gl.hours", "hours", hours))
	}
	if len(langs) > 0 {
		parts = append(parts, p.t("sys.seo.yp.gl.langs", "langs", strings.Join(langs, sep)))
	}
	if e.PriceNote != "" {
		parts = append(parts, p.t("sys.seo.yp.gl.price", "price", oneLine(e.PriceNote)))
	}
	if m := p.ypMarkNames(e); len(m) > 0 {
		parts = append(parts, p.t("sys.seo.yp.gl.marks", "marks", strings.Join(m, sep)))
	}
	if e.Likes > 0 {
		parts = append(parts, p.t("sys.seo.yp.gl.recs", "n", strconv.Itoa(e.Likes)))
	}
	if e.BranchID == 0 {
		parts = append(parts, p.t("sys.seo.yp.gl.confirmed", "date", e.ConfirmedAt.In(meetupLoc(e.TZ)).Format("2006-01-02")))
	}
	return strings.Join(parts, glanceJoin(p.lang))
}

// seoYps are the entries search engines are given, the most recommended
// first; more narrows them (with args from $1).
func (a *App) seoYps(ctx context.Context, more string, n int, args ...any) ([]*ypRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE `+ypsSEOSQL+more+`
		ORDER BY coalesce(p.likes, 0) DESC, e.id DESC LIMIT `+strconv.Itoa(n), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanYp)
}

// ypItem is an entry in a list of a page: never its numbers.
func (p *page) ypItem(e *ypRow, cats map[int64]*YpCategory, city *seoCity) fsPlaceItem {
	line := []string{p.ypCatName(cats[e.CategoryID]), firstOf(p.ypWhere(e, city), e.Area), p.ypReach(e)}
	if e.Likes > 0 {
		line = append(line, p.t("sys.seo.yp.recs", "n", strconv.Itoa(e.Likes)))
	}
	if m := p.ypMarkNames(e); len(m) > 0 {
		line = append(line, m[0])
	}
	it := fsPlaceItem{Name: e.Name, Href: p.local("/directory/" + e.Code), Line: strings.Join(nonEmpty(line...), " · ")}
	if e.Tagline != "" {
		it.Price = e.Tagline
	}
	for _, m := range e.Photos {
		if m.T == "image" {
			it.Img, it.W = p.abs(m.URL), "64px"
			break
		}
	}
	if it.Img == "" && e.Logo != "" {
		it.Img, it.W = p.abs(e.Logo), "64px"
	}
	return it
}

// fsYp is an entry's first screen.
type fsYp struct {
	Crumbs       []fsLink
	Hero, Logo   string
	Name, Sub    string
	Marks        string
	Glance       string
	Notice       string
	Facts        []fsFact
	Action       *fsLink
	Body         string
	Pics         []string
	Recs         string
	Note         string
	SimilarLabel string
	Similar      []fsPlaceItem
}

var fsYpTpl = fsTemplate("yp", fsCrumbs+fsFacts+fsPics+`
<main class="fs">
{{template "crumbs" .Crumbs}}
{{if .Hero}}<img class="fs-hero" src="{{.Hero}}" alt="" width="1280" height="720" fetchpriority="high">{{end}}
<header class="fs-head">
{{if .Logo}}<img class="fs-logo" src="{{.Logo}}"{{with small .Logo}} srcset="{{.}}" sizes="64px"{{end}} alt="" width="64" height="64">{{end}}
<div><h1>{{.Name}}</h1><p class="fs-sub">{{.Sub}}</p></div>
</header>
{{if .Marks}}<p class="fs-sub">{{.Marks}}</p>{{end}}
{{if .Glance}}<p class="fs-text fs-glance">{{.Glance}}</p>{{end}}
{{if .Notice}}<p class="fs-notice">{{.Notice}}</p>{{end}}
{{template "facts" .Facts}}
{{with .Action}}<p class="fs-text"><a href="{{.Href}}">{{.Text}}</a></p>{{end}}
{{if .Body}}<p class="fs-text fs-pre">{{.Body}}</p>{{end}}
{{template "thumbs" .Pics}}
<p class="fs-sub">{{.Recs}}</p>
{{if .Note}}<p class="fs-sub">{{.Note}}</p>{{end}}
{{if .Similar}}<section><h2>{{.SimilarLabel}}</h2><ul class="fs-cards">{{range $x := .Similar}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="{{$x.Shown}}"{{end}} alt="" width="56" height="56" loading="lazy">{{end}}
<a href="{{.Href}}"><h2>{{.Name}}</h2></a>{{if .Line}}<p>{{.Line}}</p>{{end}}{{if .Price}}<p>{{.Price}}</p>{{end}}</li>{{end}}</ul></section>{{end}}
</main>`)

// ypEntryPage is an entry's page (HY64): its first screen for everyone who
// may see it; structured data, its numbers and listed only when search
// engines are given it.
func (p *page) ypEntryPage(code string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	if up := strings.ToUpper(code); up != code {
		return redirect(p.local("/directory/"+up) + p.query()), nil
	}
	e, err := loadYp(ctx, a.DB, `e.code = $1`, code, false)
	if err == errYpNotFound {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	if e.MergedInto != 0 {
		// made one with a store's (HY41): its link leads there
		var to string
		err := a.DB.QueryRow(ctx, `SELECT code FROM yp_entries WHERE id=$1 AND status <> 'deleted'`, e.MergedInto).Scan(&to)
		if err == nil {
			return redirect(p.local("/directory/"+to) + p.query()), nil
		}
		if !isNoRows(err) {
			return nil, err
		}
		return gonePage(http.StatusGone), nil
	}
	var listed, off bool
	var lang string
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1`+ypFrom+` WHERE e.id = $1 AND `+ypSEOSQL+`),
			coalesce((SELECT p.lang FROM posts p WHERE p.id = $2), ''),
			EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = $3 AND cp.off_at IS NOT NULL)
			OR EXISTS (SELECT 1 FROM customers c WHERE c.id = $3 AND c.closed_at IS NOT NULL)
			OR EXISTS (SELECT 1 FROM yp_countries y WHERE y.country_code = $4 AND y.mode = 'off')`, e.ID, e.PostID, e.CustomerID, e.Country).Scan(&listed, &lang, &off); err != nil {
		return nil, err
	}
	switch st := e.state(); {
	case st == "deleted" || st == "removed":
		return gonePage(http.StatusGone), nil
	case st != "live" || off:
		// being looked at, paused, put away: the app says so, nothing here
		return gonePage(http.StatusOK), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	listed = listed && rules.IndexPlaza
	mall := a.mallOrigin(p.reqOrigin)
	if !IsLang(lang) {
		lang = ""
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/directory/"+e.Code, lang), Lang: p.lang, Kind: "plaza"}
	if !listed {
		h.Robots = robotsNoIndex
	}
	city, err := p.meetupCity(e.Country, e.PlazaID)
	if err != nil {
		return nil, err
	}
	cat := cats[e.CategoryID]
	catName := p.ypCatName(cat)
	sep := p.t("sys.seo.sep")
	brand := p.t("sys.seo.brand")
	where := p.ypWhere(e, city)
	hours := p.ypHours(e.Hours)
	langs := p.ypLangNames(e.Langs)
	glance := p.ypGlance(e, catName, city, hours, langs)
	h.Title = strings.Join(nonEmpty(e.Name, catName, firstOf(cityName(city, p.lang), e.Area)), " · ") + " - " + brand
	h.Description = seoClip(strings.Join(nonEmpty(e.Tagline, glance), glanceJoin(p.lang)), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical

	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: p.t("sys.seo.yp.title"), Href: p.local("/directory")}}
	if city != nil {
		crumbs = append(crumbs, fsLink{Text: city.nameIn(p.lang), Href: p.local(cityPath("directory", city.Country, city.Slug, ""))})
		if cat != nil {
			crumbs = append(crumbs, fsLink{Text: catName, Href: p.local(cityPath("directory", city.Country, city.Slug, cat.Slug))})
		}
	}
	v := fsYp{Crumbs: crumbs, Name: e.Name, Sub: strings.Join(nonEmpty(p.t("sys.seo.yp.kind."+e.Kind), catName, where), " · "),
		Glance: glance, Body: e.Intro, Note: p.t("sys.seo.yp.mark_note")}
	if m := p.ypMarkNames(e); len(m) > 0 {
		v.Marks = strings.Join(m, " · ")
	} else if !e.own() {
		v.Marks = p.t("sys.seo.yp.unclaimed")
	}
	switch {
	case e.StorePaused:
		v.Notice = p.t("sys.seo.yp.store_paused")
	case e.stale(yr):
		v.Notice = p.t("sys.seo.yp.stale")
	case e.Kind == "person":
		v.Notice = p.t("sys.seo.yp.safe")
	}

	// the facts: a person's numbers never; anyone else's only when listed
	names := []string{catName}
	for _, id := range e.ExtraCats {
		if n := p.ypCatName(cats[id]); n != "" {
			names = append(names, n)
		}
	}
	v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.yp.f.cat"), Text: strings.Join(nonEmpty(names...), sep)})
	if e.PlaceMode == "shop" && e.Address != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.address"), Text: e.Address})
	} else if r := p.ypReach(e); r != "" {
		v.Facts = append(v.Facts, fsFact{Text: strings.Join(nonEmpty(where, r), " · ")})
	}
	if hours != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.hours"), Text: hours})
	}
	if len(langs) > 0 {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.yp.f.langs"), Text: strings.Join(langs, sep)})
	}
	if e.PriceNote != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.yp.f.price"), Text: e.PriceNote})
	}
	var phones []string
	switch {
	case e.HeldAt != nil:
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.phone"), Text: p.t("sys.seo.yp.held")})
	case listed && e.Kind != "person" && e.PhonesShown:
		for _, n := range phoneKeys(e.Phones) {
			phones = append(phones, n)
			v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.phone"), Text: phone.International(n), Href: telHref(n)})
		}
	}
	if listed && e.Website != "" {
		v.Facts = append(v.Facts, fsFact{Label: p.t("sys.seo.yp.f.web"), Text: e.Website})
	}
	if e.BranchID == 0 {
		v.Facts = append(v.Facts, fsFact{Text: p.t("sys.seo.yp.confirmed", "d", e.ConfirmedAt.In(meetupLoc(e.TZ)).Format("2006-01-02"))})
	}
	v.Recs = strings.Join([]string{p.t("sys.seo.yp.recs", "n", strconv.Itoa(e.Likes)), p.t("sys.seo.yp.comments", "n", strconv.Itoa(e.Comments))}, " · ")

	// a store's: its page in the mall, the two linking each other (HY64)
	var storeHome string
	if e.BranchID != 0 {
		pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, e.BrandID))
		switch {
		case err == nil && pb.indexable():
			storeHome = a.home(pb, p.reqOrigin)
			text := p.t("sys.seo.yp.order")
			switch {
			case e.StoreHire:
				text = p.t("sys.seo.yp.jobs")
			case e.StoreHomes:
				text = p.t("sys.seo.yp.homes")
			}
			v.Action = &fsLink{Text: text, Href: langURL(storeHome, p.urlLang)}
		case err != nil && err != ErrNotFound:
			return nil, err
		}
	}

	// its pictures; a store's cover and logo
	var pics []string
	for _, m := range e.Photos {
		if m.T == "image" && len(pics) < 6 {
			pics = append(pics, p.abs(m.URL))
		}
	}
	if len(pics) == 0 && e.Cover != "" {
		pics = append(pics, p.abs(e.Cover))
	}
	if len(pics) > 0 {
		v.Hero, v.Pics = pics[0], pics[1:]
		h.Preload, h.OGImage = pics[0], pics[0]
	}
	if e.Logo != "" {
		v.Logo = p.abs(e.Logo)
		h.OGImage = firstOf(h.OGImage, v.Logo)
	}

	// more of its category in its city, given to search engines too
	if e.PlazaID != 0 && rules.IndexPlaza {
		more, err := a.seoYps(ctx, ` AND e.plaza_id = $1 AND e.id <> $2 AND (e.category_id = $3 OR $3 = ANY (e.extra_cats))`, ypSEOMore,
			e.PlazaID, e.ID, e.CategoryID)
		if err != nil {
			return nil, err
		}
		for _, x := range more {
			v.Similar = append(v.Similar, p.ypItem(x, cats, city))
		}
		if len(v.Similar) > 0 {
			v.SimilarLabel = p.t("sys.seo.yp.more", "cat", catName)
		}
	}
	h.Body = render(fsYpTpl, v)
	if !listed {
		return h, nil
	}

	// structured data (HY64): no stars (we keep none), a person's number never
	var ld []fsLink
	for _, x := range crumbs {
		ld = append(ld, fsLink{Text: x.Text, Href: mall + p.unlocal(x.Href)})
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	desc := ellipsis(oneLine(strings.Join(nonEmpty(e.Tagline, e.Intro), " ")), 500)
	var main map[string]any
	if e.Kind == "person" {
		// one's own services: what, where, by whom; never where they live
		prov := map[string]any{"@type": "Person", "name": e.Name}
		if tags := ypLangTags(e.Langs); len(tags) > 0 {
			prov["knowsLanguage"] = tags
		}
		main = map[string]any{"@type": "Service", "@id": h.Canonical + "#service", "name": e.Name, "serviceType": catName,
			"url": h.Canonical, "provider": prov}
		if where != "" {
			main["areaServed"] = map[string]any{"@type": "Place", "name": where}
		}
	} else {
		kind, place := ldYpType(cats, e.CategoryID, e.Kind)
		main = map[string]any{"@type": kind, "@id": h.Canonical + "#place", "name": e.Name, "url": h.Canonical}
		if storeHome != "" {
			// the store's own page is where it is known
			main["url"] = storeHome
		}
		addr := map[string]any{"@type": "PostalAddress", "addressCountry": e.Country}
		if l := firstOf(cityName(city, p.lang), e.Area); l != "" {
			addr["addressLocality"] = l
		}
		if e.PlaceMode == "shop" && e.Address != "" {
			addr["streetAddress"] = e.Address
		}
		main["address"] = addr
		if e.PlaceMode == "shop" && place {
			main["geo"] = map[string]any{"@type": "GeoCoordinates", "latitude": e.Lat, "longitude": e.Lng}
		}
		switch e.PlaceMode {
		case "visit":
			main["areaServed"] = map[string]any{"@type": "Place", "name": strings.Join(nonEmpty(where, p.ypReach(e)), " · ")}
		case "online":
			main["areaServed"] = map[string]any{"@type": "Country", "name": e.Country}
		}
		if len(phones) > 0 {
			main["telephone"] = phones[0]
		}
		if spec := ypHoursLD(e.Hours); place && len(spec) > 0 {
			main["openingHoursSpecification"] = spec
		}
		if e.PriceNote != "" && place {
			// Google asks for a price range under 100 characters; the note is at most that
			main["priceRange"] = oneLine(e.PriceNote)
		}
		if tags := ypLangTags(e.Langs); len(tags) > 0 {
			main["knowsLanguage"] = tags
		}
	}
	if desc != "" {
		main["description"] = desc
	}
	if len(pics) > 0 {
		main["image"] = pics
	}
	webPage := map[string]any{"@type": "WebPage", "@id": h.Canonical + "#page", "url": h.Canonical, "name": h.Title,
		"inLanguage": hreflang(firstOf(lang, p.lang)), "dateModified": e.UpdatedAt.UTC().Format(time.RFC3339), "mainEntity": map[string]any{"@id": main["@id"]}}
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{main, webPage, bc}}
	return h, nil
}

// ypLangTags are the languages as structured data writes them (BCP 47).
func ypLangTags(codes []string) []string {
	var out []string
	for _, c := range codes {
		if t := staffLangTags[c]; t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// ypSeen is what search engines are given of the directory by city: each
// city's entries and each category's (its own and its first level's),
// those online not, for a city is where one goes. A city's are those its
// page lists (ypDirPage): in its circle, or, with no middle yet, its own;
// counted by the city an entry is kept under, a city beside another listed
// 40 and said none (review bea0966 B52b-17).
type ypSeen struct {
	total map[int64]int
	cats  map[int64]map[int64]int
	last  map[int64]time.Time
}

func (a *App) ypSeenByCity(ctx context.Context, cats map[int64]*YpCategory) (*ypSeen, error) {
	all, err := allPlazas(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	round, own := map[string][]*plazaInfo{}, map[int64]bool{}
	for _, p := range all {
		if p.Center == nil {
			own[p.ID] = true
		} else {
			round[p.Country] = append(round[p.Country], p)
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT coalesce(e.plaza_id, 0), e.country_code, e.lat, e.lng, e.category_id, e.extra_cats, e.updated_at`+ypFrom+` WHERE `+ypsSEOSQL+`
		AND e.place_mode <> 'online' LIMIT 100000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &ypSeen{total: map[int64]int{}, cats: map[int64]map[int64]int{}, last: map[int64]time.Time{}}
	for rows.Next() {
		var plaza, cat int64
		var cc string
		var where LatLng
		var extra []int64
		var at time.Time
		if err := rows.Scan(&plaza, &cc, &where[0], &where[1], &cat, &extra, &at); err != nil {
			return nil, err
		}
		var in []int64
		if own[plaza] {
			in = append(in, plaza)
		}
		for _, p := range round[cc] {
			if p.holds(where) {
				in = append(in, p.ID)
			}
		}
		if len(in) == 0 {
			continue
		}
		ids := ypCatsOf(cats, append([]int64{cat}, extra...))
		for _, plaza := range in {
			out.total[plaza]++
			if at.After(out.last[plaza]) {
				out.last[plaza] = at
			}
			if out.cats[plaza] == nil {
				out.cats[plaza] = map[int64]int{}
			}
			for id := range ids {
				out.cats[plaza][id]++
			}
		}
	}
	return out, rows.Err()
}

// ypCatsOf are an entry's categories and their first levels, each once.
func ypCatsOf(cats map[int64]*YpCategory, ids []int64) map[int64]bool {
	out := map[int64]bool{}
	for _, id := range ids {
		if c := cats[id]; c != nil {
			out[c.ID] = true
			if c.ParentID != 0 {
				out[c.ParentID] = true
			}
		}
	}
	return out
}

// ypCitiesListed are the cities the directory's pages are given for: the
// plaza's cities customers see, not kept out, with entries search engines
// are given (at least one; ypSEOCityMin for the city's own page).
func (a *App) ypCitiesListed(ctx context.Context, seen *ypSeen) ([]*seoCity, error) {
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
		if shown[c.ID] && seen.total[c.ID] > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// ypDirPage is the directory for search engines (HY63): with no city, its
// cities and the newest entries; a city's, its categories with how many and
// its entries; a city's category, its entries.
func (p *page) ypDirPage(cc, slug, catSlug string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	tops, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	seen, err := a.ypSeenByCity(ctx, cats)
	if err != nil {
		return nil, err
	}
	listed, err := a.ypCitiesListed(ctx, seen)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	brand := p.t("sys.seo.brand")
	title := p.t("sys.seo.yp.title")
	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: title, Href: p.local("/directory")}}

	if cc == "" {
		h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/directory", p.urlLang), Lang: p.lang, Kind: "plaza"}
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
			h.Alternates = alternates(mall+"/directory", langs)
		}
		h.Title, h.Description = title+" - "+brand, seoClip(p.t("sys.seo.yp.desc"), p.lang)
		h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
		v := fsPlace{Everywhere: true, Crumbs: crumbs[:1], H1: title, Intro: h.Description, CitiesLabel: p.t("sys.seo.by_city")}
		for _, c := range listed {
			v.Cities = append(v.Cities, fsLink{Text: c.nameIn(p.lang), Href: p.local(cityPath("directory", c.Country, c.Slug, ""))})
		}
		if rules.IndexPlaza {
			rows, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE `+ypsSEOSQL+` ORDER BY e.created_at DESC, e.id DESC LIMIT 20`)
			if err != nil {
				return nil, err
			}
			list, err := pgx.CollectRows(rows, scanYp)
			if err != nil {
				return nil, err
			}
			byID := map[int64]*seoCity{}
			for _, c := range listed {
				byID[c.ID] = c
			}
			for _, e := range list {
				v.Items = append(v.Items, p.ypItem(e, cats, byID[e.PlazaID]))
			}
		}
		if len(v.Items) == 0 {
			v.None = p.t("sys.seo.yp.none")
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
		return redirect(p.local(cityPath("directory", cc, moved, catSlug)) + p.query()), nil
	}
	var cat *YpCategory
	if catSlug != "" {
		for _, c := range cats {
			if c.Slug == catSlug {
				cat = c
			}
		}
		if cat == nil {
			return gonePage(http.StatusNotFound), nil
		}
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	path := cityPath("directory", cc, city.Slug, catSlug)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang, Kind: "plaza"}
	name := city.nameIn(p.lang)
	crumbs = append(crumbs, fsLink{Text: name, Href: p.local(cityPath("directory", cc, city.Slug, ""))})
	var h1, intro string
	n := seen.total[city.ID]
	if cat != nil {
		catName := p.ypCatName(cat)
		n = seen.cats[city.ID][cat.ID]
		if top := cats[cat.ParentID]; top != nil {
			crumbs = append(crumbs, fsLink{Text: p.ypCatName(top), Href: p.local(cityPath("directory", cc, city.Slug, top.Slug))})
		}
		crumbs = append(crumbs, fsLink{Text: catName, Href: p.local(path)})
		h1 = p.t("sys.seo.yp.cat_h1", "city", name, "cat", catName)
		intro = p.t("sys.seo.yp.cat_intro", "city", name, "cat", catName, "n", strconv.Itoa(n))
	} else {
		h1 = p.t("sys.seo.yp.city_h1", "city", name)
		intro = p.t("sys.seo.yp.city_intro", "city", name)
	}
	h.Title, h.Description = h1+" - "+brand, seoClip(intro, p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	v := fsPlace{Crumbs: crumbs[:len(crumbs)-1], H1: h1, Intro: intro, CitiesLabel: p.t("sys.seo.cities_in", "country", countryName(cc, p.lang))}
	if cat == nil {
		v.Crumbs = crumbs
	}
	// the categories with entries, the most first: a city's all; a category's, its own level's
	counts := seen.cats[city.ID]
	var chips []*YpCategory
	for _, t := range tops {
		for _, s := range t.Subs {
			if counts[s.ID] == 0 || s.ID == catIDOf(cat) {
				continue
			}
			if cat == nil || s.ParentID == cat.ID || s.ParentID == cat.ParentID {
				chips = append(chips, s)
			}
		}
	}
	sort.SliceStable(chips, func(i, j int) bool { return counts[chips[i].ID] > counts[chips[j].ID] })
	for _, c := range chips {
		v.Cats = append(v.Cats, fsLink{Text: p.ypCatName(c) + " " + strconv.Itoa(counts[c.ID]), Href: p.local(cityPath("directory", cc, city.Slug, c.Slug))})
	}
	for _, x := range listed {
		if x.ID != city.ID && strings.EqualFold(x.Country, cc) {
			v.Cities = append(v.Cities, fsLink{Text: x.nameIn(p.lang), Href: p.local(cityPath("directory", x.Country, x.Slug, catSlug))})
		}
	}
	var items []any
	if rules.IndexPlaza && shown[city.ID] {
		// those in the city's circle, as the channel shows them; with no middle yet, its own
		circle, err := circleOf(ctx, a.DB, city.ID)
		if err != nil {
			return nil, err
		}
		where, args := ` AND e.place_mode <> 'online' AND e.plaza_id = $1`, []any{city.ID}
		if circle != nil {
			var w string
			w, args = circle.circleWhere("e.lat", "e.lng", 2)
			where, args = ` AND e.place_mode <> 'online' AND e.country_code = $1`+w, append([]any{circle.Country}, args...)
		}
		size := ypSEOCityList
		if cat != nil {
			ids := []int64{cat.ID}
			for _, c := range cats {
				if c.ParentID == cat.ID {
					ids = append(ids, c.ID)
				}
			}
			args = append(args, ids)
			k := fmt.Sprintf("$%d", len(args))
			where += ` AND (e.category_id = ANY(` + k + `) OR e.extra_cats && ` + k + `::bigint[])`
			size = ypSEOCatList
		}
		list, err := a.seoYps(ctx, where, size, args...)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			v.Items = append(v.Items, p.ypItem(e, cats, city))
			items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "url": mall + "/directory/" + e.Code, "name": e.Name})
		}
	}
	least := ypSEOCityMin
	if cat != nil {
		least = ypSEOCatMin
	}
	langs := indexLangs([]string{city.Country}, nil)
	switch {
	case !rules.IndexPlaza || !shown[city.ID] || len(items) < least:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if p.self()+p.query() == h.Canonical {
		h.Alternates = alternates(mall+path, langs)
	}
	if len(v.Items) == 0 {
		v.None = p.t("sys.seo.yp.none")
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

func catIDOf(c *YpCategory) int64 {
	if c == nil {
		return 0
	}
	return c.ID
}

// ypURLs are the directory, its cities and their categories with entries
// enough, and the entries search engines are given (HY63).
func (a *App) ypURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil || !rules.IndexPlaza {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	seen, err := a.ypSeenByCity(ctx, cats)
	if err != nil {
		return nil, err
	}
	listed, err := a.ypCitiesListed(ctx, seen)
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
		u := origin + "/directory"
		urls = append(urls, smURL{Loc: u, Alts: alternates(u, indexLangs(cs, nil))})
		var subs []*YpCategory
		for _, c := range cats {
			if c.ParentID != 0 {
				subs = append(subs, c)
			}
		}
		sort.Slice(subs, func(i, j int) bool { return subs[i].ID < subs[j].ID })
		for _, c := range listed {
			if seen.total[c.ID] < ypSEOCityMin {
				continue
			}
			langs := indexLangs([]string{c.Country}, nil)
			last := seen.last[c.ID]
			u := origin + cityPath("directory", c.Country, c.Slug, "")
			urls = append(urls, smURL{Loc: u, LastMod: &last, Alts: alternates(u, langs)})
			for _, s := range subs {
				if seen.cats[c.ID][s.ID] >= ypSEOCatMin {
					u := origin + cityPath("directory", c.Country, c.Slug, s.Slug)
					urls = append(urls, smURL{Loc: u, Alts: alternates(u, langs)})
				}
			}
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT e.code, coalesce(p.lang, ''), e.updated_at`+ypFrom+` WHERE `+ypsSEOSQL+`
		ORDER BY e.id DESC LIMIT 40000`)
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
		urls = append(urls, smURL{Loc: langURL(origin+"/directory/"+code, lang), LastMod: &at})
	}
	return urls, rows.Err()
}

// storeYpCode is the brand's own entry of the directory search engines are
// given, for its page to link to (HY64); "" for none.
func (a *App) storeYpCode(ctx context.Context, brandID int64) (string, error) {
	var code string
	err := a.DB.QueryRow(ctx, `SELECT e.code`+ypFrom+` WHERE e.brand_id = $1 AND e.auto AND `+ypSEOSQL+` LIMIT 1`, brandID).Scan(&code)
	if isNoRows(err) {
		return "", nil
	}
	return code, err
}

// ypStoreFact is the line of a store's page that links to its entry: in
// the mall, on a store's own address too.
func (p *page) ypStoreFact(code string) fsFact {
	href := p.local("/directory/" + code)
	if p.site.OwnSite() {
		href = langURL(p.a.mallOrigin(p.reqOrigin)+"/directory/"+code, p.urlLang)
	}
	return fsFact{Label: p.t("sys.seo.yp.f.dir"), Text: p.t("sys.seo.yp.dir_link"), Href: template.URL(href)}
}
