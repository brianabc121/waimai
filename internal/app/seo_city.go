package app

// The city pages (docs/SEO_DESIGN.md §8.1–§8.4, §8.9): a country's cities,
// a city's stores and its stores of one kind, a city's jobs and its jobs of
// one kind. A city is the plaza's (one thing in the plaza, the mall and the
// search engines), known by its slug in its country: /mall/ph/makati,
// /jobs/ph/makati/cook. Search engines are given a city once it has enough
// open stores, or the platform opened it; a kind of store, or the city's
// jobs, once there are enough of them (SEORules). The others are shown, not
// indexed.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

const cityPageSize = 30

// cityStoreFrom and cityStoreSQL are the stores (b) a city page lists: those
// the mall lists by city, with a brand the mall shows.
const cityStoreFrom = `branches b JOIN merchants m ON m.id = b.merchant_id
	LEFT JOIN channel_templates t ON t.branch_id = b.id AND t.channel = 'delivery'`

const cityStoreSQL = `b.lat IS NOT NULL AND ` + mallListedSQL + `
	AND EXISTS (SELECT 1 FROM brands br WHERE br.branch_id = b.id AND br.status = 'active' AND br.delivery AND br.mall_visible)`

// seoCity is a city of the plaza with what decides whether search engines
// are given its pages.
type seoCity struct {
	ID      int64
	Country string // upper case, as the plaza keeps it
	Slug    string
	Name    string
	Names   map[string]string
	Open    string // auto, on, off
	Stores  int    // the stores its page lists
	Jobs    int    // the jobs open there
	Market  int    // the things for sale there (docs/SEO_DESIGN.md §8.6)
	// MarketOff, PlazaOff: the platform keeps its second-hand, its plaza out (§13.2)
	MarketOff, PlazaOff bool
	// Changed is when a page of its stores last changed (lastmod).
	Changed *time.Time
}

func (c *seoCity) nameIn(lang string) string {
	return (&plazaInfo{Name: c.Name, Names: c.Names}).nameIn(lang)
}

// listed says search engines are given the city's page (§8.3): the
// platform opened it, or it has enough open stores; never one closed.
func (c *seoCity) listed(r SEORules) bool {
	switch c.Open {
	case "on":
		return c.Stores > 0
	case "off":
		return false
	}
	return c.Stores >= r.CityStores
}

// jobsListed says they are given its jobs page (§8.9).
func (c *seoCity) jobsListed(r SEORules) bool { return c.listed(r) && c.Jobs >= r.JobsCity }

// marketListed says they are given its second-hand page (§8.6).
func (c *seoCity) marketListed(r SEORules) bool {
	return r.IndexMarket && !c.MarketOff && c.listed(r) && c.Market >= r.MarketCity
}

// seoCities are the cities of a country ("" for all), the busiest first.
func (a *App) seoCities(ctx context.Context, country string) ([]*seoCity, error) {
	// a page, a sitemap reads them once (review 5b80f72 B28a-16)
	memo, _ := ctx.Value(cityMemoKey{}).(*cityMemo)
	key := strings.ToUpper(country)
	if memo != nil {
		memo.mu.Lock()
		got, ok := memo.m[key]
		memo.mu.Unlock()
		if ok {
			return copyCities(got), nil
		}
	}
	out, err := a.seoCitiesNow(ctx, country)
	if err == nil && memo != nil {
		memo.mu.Lock()
		memo.m[key] = copyCities(out)
		memo.mu.Unlock()
	}
	return out, err
}

// cityMemo keeps the cities for one page or sitemap, which asks for them
// from several places (the store's city, the job's, the listing's).
type cityMemo struct {
	mu sync.Mutex
	m  map[string][]*seoCity
}

type cityMemoKey struct{}

// withCityMemo is ctx keeping the cities read in it.
func withCityMemo(ctx context.Context) context.Context {
	if _, ok := ctx.Value(cityMemoKey{}).(*cityMemo); ok {
		return ctx
	}
	return context.WithValue(ctx, cityMemoKey{}, &cityMemo{m: map[string][]*seoCity{}})
}

// copyCities: each caller its own (they are changed by some)
func copyCities(in []*seoCity) []*seoCity {
	out := make([]*seoCity, len(in))
	for i, c := range in {
		x := *c
		out[i] = &x
	}
	return out
}

func (a *App) seoCitiesNow(ctx context.Context, country string) ([]*seoCity, error) {
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	// the stores are the city's own (its page lists them by city, docs/PLAZA_RADIUS_DESIGN.md §10);
	// its jobs and things for sale are those in its circle
	rows, err := a.DB.Query(ctx, `SELECT p.id, p.country_code, p.slug, p.name, p.names, p.open, coalesce(s.n, 0),
			s.changed, p.seo_market_off, p.seo_plaza_off
		FROM plazas p
		LEFT JOIN (SELECT pc.plaza_id, count(DISTINCT b.id) n, max(c.changed_at) changed
			FROM `+cityStoreFrom+` JOIN `+plazaCityOf+`
			LEFT JOIN seo_page_changes c ON c.branch_id = b.id
			WHERE `+cityStoreSQL+` GROUP BY pc.plaza_id) s ON s.plaza_id = p.id
		WHERE $1 = '' OR p.country_code = $1
		ORDER BY p.country_code, coalesce(s.n, 0) DESC, p.id`, strings.ToUpper(country))
	if err != nil {
		return nil, err
	}
	var out []*seoCity
	for rows.Next() {
		c := &seoCity{}
		var names []byte
		if err := rows.Scan(&c.ID, &c.Country, &c.Slug, &c.Name, &names, &c.Open, &c.Stores, &c.Changed,
			&c.MarketOff, &c.PlazaOff); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(names, &c.Names)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	jobs, err := a.cityJobKinds(ctx, 0)
	if err != nil {
		return nil, err
	}
	market, err := a.cityMarketKinds(ctx, 0)
	if err != nil {
		return nil, err
	}
	for _, c := range out {
		for _, n := range jobs[c.ID] {
			c.Jobs += n.N
		}
		for _, n := range market[c.ID] {
			c.Market += n.N
		}
	}
	// the busiest first: stores, then jobs
	sort.SliceStable(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.Country != y.Country {
			return x.Country < y.Country
		}
		if x.Stores != y.Stores {
			return x.Stores > y.Stores
		}
		return x.Jobs > y.Jobs
	})
	return out, nil
}

// cityOf finds the city an address names, with the other cities of its
// country. moved is its slug now when the address has an old one.
func (a *App) cityOf(ctx context.Context, country, slug string) (c *seoCity, all []*seoCity, moved string, err error) {
	all, err = a.seoCities(ctx, country)
	if err != nil {
		return nil, nil, "", err
	}
	for _, x := range all {
		if x.Slug == slug {
			return x, all, "", nil
		}
	}
	err = a.DB.QueryRow(ctx, `SELECT p.slug FROM plaza_slug_history h JOIN plazas p ON p.id = h.plaza_id
		WHERE h.country_code = $1 AND h.slug = $2`, strings.ToUpper(country), slug).Scan(&moved)
	if isNoRows(err) {
		return nil, all, "", ErrNotFound
	}
	return nil, all, moved, err
}

// catCount is how many stores or jobs of one kind a city has.
type catCount struct {
	N       int
	Changed *time.Time
}

// cityStoreKinds counts the stores of each kind in a city (0: every city).
func (a *App) cityStoreKinds(ctx context.Context, plazaID int64) (map[int64]map[string]catCount, error) {
	rows, err := a.DB.Query(ctx, `SELECT pc.plaza_id, k.code, count(DISTINCT b.id), max(c.changed_at)
		FROM `+cityStoreFrom+` JOIN `+plazaCityOf+`
		JOIN branch_categories bc ON bc.branch_id = b.id JOIN store_categories k ON k.id = bc.category_id AND k.active
		LEFT JOIN seo_page_changes c ON c.branch_id = b.id
		WHERE ($1 = 0 OR pc.plaza_id = $1) AND `+cityStoreSQL+` GROUP BY pc.plaza_id, k.code`, plazaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]catCount{}
	for rows.Next() {
		var id int64
		var code string
		var n catCount
		if err := rows.Scan(&id, &code, &n.N, &n.Changed); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]catCount{}
		}
		out[id][code] = n
	}
	return out, rows.Err()
}

// cityJobKinds counts the open jobs of each kind in a city (0: every city):
// those in its circle (docs/PLAZA_RADIUS_DESIGN.md §10).
func (a *App) cityJobKinds(ctx context.Context, plazaID int64) (map[int64]map[string]catCount, error) {
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	// the jobs in the city's circle, in its country (docs/PLAZA_RADIUS_DESIGN.md §10); a city with no middle yet: its own stores'
	rows, err := a.DB.Query(ctx, `WITH z AS (`+plazaCircleSQL+` WHERE $2::bigint = 0 OR p.id = $2)
		SELECT z.id, j.category, count(*), max(j.seo_at)`+jobFromSQL+`JOIN z ON CASE WHEN z.lat IS NULL
			THEN EXISTS (SELECT 1 FROM plaza_cities pc WHERE `+plazaCityMatch+` AND pc.plaza_id = z.id)
			ELSE `+jobCountrySQL+` = z.country_code AND `+circleHasSQL(jobLatSQL, jobLngSQL)+` END
		WHERE `+jobLiveSQL+` GROUP BY z.id, j.category`, off, plazaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]catCount{}
	for rows.Next() {
		var id int64
		var code string
		var n catCount
		if err := rows.Scan(&id, &code, &n.N, &n.Changed); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]catCount{}
		}
		out[id][code] = n
	}
	return out, rows.Err()
}

// jobCodes are the kinds of job, in the platform's order.
func (a *App) jobCodes(ctx context.Context) ([]string, error) {
	var out []string
	err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(code ORDER BY sort, code), '{}') FROM hire_categories WHERE active`).Scan(&out)
	return out, err
}

// countryName is a country's name in a language: 菲律宾, Philippines.
func countryName(code, lang string) string {
	r, err := language.ParseRegion(code)
	if err != nil {
		return strings.ToUpper(code)
	}
	if n := display.Regions(language.Make(lang)).Name(r); n != "" {
		return n
	}
	return strings.ToUpper(code)
}

// cityPath is a city page's address, without a language: /mall/ph/makati/chinese.
func cityPath(kind, country, slug, cat string) string {
	s := "/" + kind + "/" + strings.ToLower(country)
	if slug != "" {
		s += "/" + slug
		if cat != "" {
			s += "/" + cat
		}
	}
	return s
}

// CityLink is a city a page links to.
type CityLink struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Stores int    `json:"stores"`
	Jobs   int    `json:"jobs"`
	Market int    `json:"market"`
	Path   string `json:"path"`
	Listed bool   `json:"listed"`
}

// CityCat is a kind of store, or of job, in a city.
type CityCat struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Icon   string `json:"icon,omitempty"`
	N      int    `json:"n"`
	Listed bool   `json:"listed"`
	Path   string `json:"path"`
}

// CityPage is a page of the cities (§8.2): what the app shows, and what
// the first screen is made of. Its words are in its language.
type CityPage struct {
	Kind        string `json:"kind"`    // mall, jobs
	Country     string `json:"country"` // lower case, as in the address
	CountryName string `json:"country_name"`
	// City is nil on a country's page; Cat is the kind of store or job.
	City *CityLink `json:"city"`
	Cat  *CityCat  `json:"cat"`
	// Listed: search engines are given the page.
	Listed bool `json:"listed"`
	// Moved is the page's address now, when the city's slug changed.
	Moved string `json:"moved,omitempty"`
	// Path is the page's address without a language or page number.
	Path   string      `json:"path"`
	H1     string      `json:"h1"`
	Intro  string      `json:"intro"`
	Cities []CityLink  `json:"cities"`
	Cats   []CityCat   `json:"cats"`
	Stores []MallStore `json:"stores"`
	Jobs   []*JobCard  `json:"jobs"`
	// Listings are a city's things for sale (§8.6)
	Listings []*ListingCard `json:"listings"`
	// Lists are a city's lists of stores, on the first page (docs/GEO_DESIGN.md §6.7)
	Lists []CityRank `json:"lists"`
	// Report is the city's latest monthly data the news published (§7)
	Report *CityReport `json:"report"`
	Total  int         `json:"total"`
	Page   int         `json:"page"`
	Pages  int         `json:"pages"`
	// Texts are the page's other words, in its language.
	Texts map[string]string `json:"texts"`

	lang   string
	city   *seoCity
	places []string // the districts with the most stores or jobs
}

// errCityPage is a page past the last one.
var errCityPage = Err(http.StatusNotFound, "NOT_FOUND", "no such page")

func (a *App) newCityPage(ctx context.Context, kind, country, lang string) *CityPage {
	if !IsLang(lang) {
		lang = "en"
	}
	t := func(k string, args ...string) string { return a.sysText(ctx, lang, k, args...) }
	return &CityPage{Kind: kind, Country: strings.ToLower(country), CountryName: countryName(country, lang), lang: lang,
		Cities: []CityLink{}, Cats: []CityCat{}, Stores: []MallStore{}, Jobs: []*JobCard{}, Listings: []*ListingCard{}, Lists: []CityRank{}, Page: 1, Pages: 1,
		Texts: map[string]string{
			"mall": t("sys.seo.ot.t.mall"), "jobs": t("sys.seo.jb.title"), "all": t("sys.seo.all"),
			"region_note": t("sys.seo.ml.region_note"), "near_me": t("sys.seo.near_me"), "prev": t("sys.seo.prev"),
			"next": t("sys.seo.next"), "cities": t("sys.seo.cities_in", "country", countryName(country, lang)),
			"none": t("sys.seo.city_none"), "jobs_none": t("sys.seo.jobs_none"),
			"market": t("sys.seo.xz.title"), "market_none": t("sys.seo.market_none"),
			"data": t("sys.geo.rk.data"),
		}}
}

// paged keeps one page of n things; it says whether the page is there.
func (c *CityPage) paged(n, page int) (from, to int, ok bool) {
	c.Total, c.Pages = n, max(1, int(math.Ceil(float64(n)/cityPageSize)))
	if page < 1 || page > c.Pages {
		return 0, 0, false
	}
	c.Page = page
	from = (page - 1) * cityPageSize
	return from, min(n, from+cityPageSize), true
}

// MallCityPage is a country's cities (slug ""), a city's stores or a
// city's stores of one kind (cat), page by page (§8.2).
func (a *App) MallCityPage(ctx context.Context, country, slug, cat string, page int, lang string) (*CityPage, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	c := a.newCityPage(ctx, "mall", country, lang)
	lang = c.lang
	t := func(k string, args ...string) string { return a.sysText(ctx, lang, k, args...) }
	if slug == "" {
		all, err := a.seoCities(ctx, country)
		if err != nil {
			return nil, err
		}
		stores := 0
		for _, x := range all {
			if x.Stores == 0 {
				continue
			}
			l := CityLink{Slug: x.Slug, Name: x.nameIn(lang), Stores: x.Stores, Path: cityPath("mall", country, x.Slug, ""), Listed: x.listed(rules)}
			c.Cities = append(c.Cities, l)
			stores += x.Stores
			c.Listed = c.Listed || l.Listed
		}
		if len(c.Cities) == 0 || page != 1 {
			return nil, ErrNotFound
		}
		c.Path, c.Total = cityPath("mall", country, "", ""), len(c.Cities)
		c.H1 = t("sys.seo.country_h1", "country", c.CountryName)
		c.Intro = t("sys.seo.country_intro", "country", c.CountryName, "n", strconv.Itoa(len(c.Cities)), "stores", strconv.Itoa(stores),
			"brand", t("sys.seo.brand"))
		return c, nil
	}
	city, all, moved, err := a.cityOf(ctx, country, slug)
	if err != nil {
		return nil, err
	}
	if moved != "" {
		c.Moved = cityPath("mall", country, moved, cat)
		return c, nil
	}
	c.city = city
	c.fillCities(all, rules, lang)
	kinds, err := a.cityStoreKinds(ctx, city.ID)
	if err != nil {
		return nil, err
	}
	cats, err := mallCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	loc, err := loadPlatformLocale(ctx, a.DB, lang)
	if err != nil {
		return nil, err
	}
	for _, k := range cats {
		n := kinds[city.ID][k.Code]
		if n.N == 0 && k.Code != cat {
			continue
		}
		name := firstOf(loc.text("mall_category", k.ID, "name", k.Name, k.NameEn), k.Name)
		if lang == "zh" {
			name = k.Name
		}
		x := CityCat{Code: k.Code, Name: name, Icon: k.Icon, N: n.N, Listed: city.listed(rules) && n.N >= rules.CityStores,
			Path: cityPath("mall", country, city.Slug, k.Code)}
		if k.Code == cat {
			c.Cat = &x
		}
		if x.N > 0 {
			c.Cats = append(c.Cats, x)
		}
	}
	if cat != "" && c.Cat == nil {
		return nil, ErrNotFound
	}
	c.Path = cityPath("mall", country, city.Slug, cat)
	list, err := a.MallStores(ctx, MallQuery{PlazaID: city.ID, Category: cat, Lang: lang, Sort: "rating", All: true})
	if err != nil {
		return nil, err
	}
	from, to, ok := c.paged(len(list.Stores), page)
	if !ok {
		return nil, errCityPage
	}
	c.Stores = list.Stores[from:to]
	if c.Page == 1 {
		// the lists and the monthly data, above the stores (docs/GEO_DESIGN.md §6.7, §7)
		kinds := map[string]string{}
		for _, k := range c.Cats {
			kinds[k.Code] = k.Name
		}
		if c.Lists, err = a.cityLists(ctx, city.ID, cat, list.Stores, kinds, lang); err != nil {
			return nil, err
		}
		if c.Report, err = a.cityReport(ctx, city.ID); err != nil {
			return nil, err
		}
	}
	byPlace := map[string]int{}
	for _, s := range list.Stores {
		if s.District != "" {
			byPlace[s.District]++
		}
	}
	c.places = topPlaces(byPlace, 4)
	cityName := city.nameIn(lang)
	in := ""
	if len(c.places) > 0 {
		in = t("sys.seo.city_in", "places", strings.Join(c.places, t("sys.seo.sep")))
	}
	n := strconv.Itoa(c.Total)
	if c.Cat != nil {
		c.Listed = c.Cat.Listed
		c.H1 = t("sys.seo.city_cat_h1", "city", cityName, "cat", c.Cat.Name)
		c.Intro = t("sys.seo.city_cat_intro", "city", cityName, "cat", c.Cat.Name, "n", n, "in", in, "brand", t("sys.seo.brand"))
	} else {
		c.Listed = city.listed(rules)
		c.H1 = t("sys.seo.city_h1", "city", cityName)
		c.Intro = t("sys.seo.city_intro", "city", cityName, "n", n, "in", in, "brand", t("sys.seo.brand"))
	}
	if c.Total == 0 {
		c.Listed = false
	}
	c.pageText(t)
	return c, nil
}

// JobsCityPage is a city's open jobs, or its jobs of one kind (§8.9).
func (a *App) JobsCityPage(ctx context.Context, country, slug, cat string, page int, lang string) (*CityPage, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	c := a.newCityPage(ctx, "jobs", country, lang)
	lang = c.lang
	t := func(k string, args ...string) string { return a.sysText(ctx, lang, k, args...) }
	city, all, moved, err := a.cityOf(ctx, country, slug)
	if err != nil {
		return nil, err
	}
	if moved != "" {
		c.Moved = cityPath("jobs", country, moved, cat)
		return c, nil
	}
	c.city = city
	c.fillCities(all, rules, lang)
	kinds, err := a.cityJobKinds(ctx, city.ID)
	if err != nil {
		return nil, err
	}
	codes, err := a.jobCodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, code := range codes {
		n := kinds[city.ID][code]
		x := CityCat{Code: code, Name: t("sys.seo.jb.cat." + code), N: n.N, Listed: city.jobsListed(rules) && n.N >= rules.JobsCity,
			Path: cityPath("jobs", country, city.Slug, code)}
		if code == cat {
			c.Cat = &x
		}
		if x.N > 0 {
			c.Cats = append(c.Cats, x)
		}
	}
	if cat != "" && c.Cat == nil {
		return nil, ErrNotFound
	}
	c.Path = cityPath("jobs", country, city.Slug, cat)
	// the jobs in the city's circle (docs/PLAZA_RADIUS_DESIGN.md §10); with no middle yet, its stores'
	where, args := ` AND EXISTS (SELECT 1 FROM plaza_cities pc WHERE `+plazaCityMatch+` AND pc.plaza_id = $2)`, []any{city.ID}
	circle, err := circleOf(ctx, a.DB, city.ID)
	if err != nil {
		return nil, err
	}
	if circle != nil {
		w, x := circle.circleWhere(jobLatSQL, jobLngSQL, 3)
		where, args = ` AND `+jobCountrySQL+` = $2`+w, append([]any{circle.Country}, x...)
	}
	if cat != "" {
		args = append(args, cat)
		where += fmt.Sprintf(` AND j.category = $%d`, len(args)+1)
	}
	list, err := a.candidateJobs(ctx, nil, where, args...)
	if err != nil {
		return nil, err
	}
	from, to, ok := c.paged(len(list), page)
	if !ok {
		return nil, errCityPage
	}
	byPlace := map[string]int{}
	for _, j := range list {
		if j.Store.District != "" {
			byPlace[j.Store.District]++
		}
	}
	c.places = topPlaces(byPlace, 4)
	c.Jobs = list[from:to]
	if err := a.dressJobs(ctx, c.Jobs); err != nil {
		return nil, err
	}
	cityName := city.nameIn(lang)
	in := ""
	if len(c.places) > 0 {
		in = t("sys.seo.city_in", "places", strings.Join(c.places, t("sys.seo.sep")))
	}
	n := strconv.Itoa(c.Total)
	if c.Cat != nil {
		c.Listed = c.Cat.Listed
		c.H1 = t("sys.seo.jobs_city_cat_h1", "city", cityName, "cat", c.Cat.Name)
		c.Intro = t("sys.seo.jobs_city_cat_intro", "city", cityName, "cat", c.Cat.Name, "n", n, "in", in)
	} else {
		c.Listed = city.jobsListed(rules)
		c.H1 = t("sys.seo.jobs_city_h1", "city", cityName)
		c.Intro = t("sys.seo.jobs_city_intro", "city", cityName, "n", n, "in", in)
	}
	if c.Total == 0 {
		c.Listed = false
	}
	c.pageText(t)
	return c, nil
}

// fillCities names the page's city and lists the country's others that
// have stores (the mall) or open jobs (the jobs).
func (c *CityPage) fillCities(all []*seoCity, r SEORules, lang string) {
	for _, x := range all {
		l := CityLink{Slug: x.Slug, Name: x.nameIn(lang), Stores: x.Stores, Jobs: x.Jobs, Market: x.Market, Path: cityPath(c.Kind, c.Country, x.Slug, "")}
		switch c.Kind {
		case "mall":
			l.Listed = x.listed(r)
		case "jobs":
			l.Listed = x.jobsListed(r)
		default:
			l.Listed = x.marketListed(r)
		}
		if x.ID == c.city.ID {
			c.City = &l
			continue
		}
		if (c.Kind == "mall" && x.Stores > 0) || (c.Kind == "jobs" && x.Jobs > 0) || (c.Kind == "market" && x.Market > 0) {
			c.Cities = append(c.Cities, l)
		}
	}
}

// pageText says which page this is ("第 2 页"), after the first.
func (c *CityPage) pageText(t func(string, ...string) string) {
	if c.Page > 1 {
		c.Texts["page"] = t("sys.seo.page_n", "n", strconv.Itoa(c.Page))
	}
}

// topPlaces are the n places with the most, the most first.
func topPlaces(by map[string]int, n int) []string {
	var out []string
	for k := range by {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if by[out[i]] != by[out[j]] {
			return by[out[i]] > by[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// ---- the head and the first screen ----

var (
	// mallPlacePath: /mall/ph, /mall/ph/makati, /mall/ph/makati/chinese
	mallPlacePath = regexp.MustCompile(`^/mall/([a-z]{2})(?:/([a-z0-9-]+)(?:/([a-z0-9_-]+))?)?/?$`)
	// jobsPlacePath: /jobs/ph/makati, /jobs/ph/makati/cook
	jobsPlacePath = regexp.MustCompile(`^/jobs/([a-z]{2})/([a-z0-9-]+)(?:/([a-z0-9_-]+))?/?$`)
)

// placePage is a city page (§8.2): its head, its first screen, and the
// list of what is on it as structured data.
func (p *page) placePage(kind string, m []string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	mall := a.mallOrigin(p.reqOrigin)
	if p.site.OwnSite() {
		// the mall's page
		return redirect(langURL(mall+p.rest, p.urlLang) + p.query()), nil
	}
	pg := 1
	if s := p.u.Query().Get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return gonePage(http.StatusNotFound), nil
		}
		pg = n
	}
	var c *CityPage
	var err error
	switch kind {
	case "mall":
		c, err = a.MallCityPage(ctx, m[1], m[2], m[3], pg, p.lang)
	case "jobs":
		c, err = a.JobsCityPage(ctx, m[1], m[2], m[3], pg, p.lang)
	default:
		c, err = a.MarketCityPage(ctx, m[1], m[2], m[3], pg, p.lang)
	}
	if err == ErrNotFound || err == errCityPage {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	if c.Moved != "" {
		return redirect(p.local(c.Moved) + p.query()), nil
	}
	base := mall + c.Path
	canon := base
	if c.Page > 1 {
		// page 2 on is its own page (§8.2)
		canon += "?page=" + strconv.Itoa(c.Page)
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(canon, p.urlLang), Lang: p.lang}
	langs := indexLangs([]string{c.Country}, nil)
	switch {
	case !c.Listed:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if p.self()+p.query() == langURL(canon, p.urlLang) || (c.Page == 1 && p.self() == h.Canonical) {
		h.Alternates = alternates(canon, langs)
	}
	brand := p.t("sys.seo.brand")
	h.Title = c.H1 + suffix(" · ", c.Texts["page"]) + " - " + brand
	h.Description = seoClip(c.Intro, p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical

	// where the page is: 商城 › 菲律宾 › 马卡蒂 › 中餐
	crumbs := []fsLink{{Text: c.Texts["mall"], Href: p.local("/")}}
	switch kind {
	case "jobs":
		crumbs = append(crumbs, fsLink{Text: c.Texts["jobs"], Href: p.local("/jobs")})
	case "market":
		crumbs = append(crumbs, fsLink{Text: c.Texts["market"], Href: p.local("/market")})
	default:
		crumbs = append(crumbs, fsLink{Text: c.CountryName, Href: p.local(cityPath("mall", c.Country, "", ""))})
	}
	if c.City != nil {
		crumbs = append(crumbs, fsLink{Text: c.City.Name, Href: p.local(c.City.Path)})
	}
	if c.Cat != nil {
		crumbs = append(crumbs, fsLink{Text: c.Cat.Name, Href: p.local(c.Cat.Path)})
	}
	v := fsPlace{Crumbs: crumbs, H1: c.H1 + suffix(" · ", c.Texts["page"]), Intro: c.Intro, CitiesLabel: c.Texts["cities"]}
	if kind == "mall" && c.City != nil {
		v.Note = c.Texts["region_note"]
	}
	if c.City != nil {
		v.Cats = append(v.Cats, fsLink{Text: c.Texts["all"], Href: p.local(c.City.Path)})
		for _, k := range c.Cats {
			v.Cats = append(v.Cats, fsLink{Text: k.Name + " " + strconv.Itoa(k.N), Href: p.local(k.Path)})
		}
	}
	for _, x := range c.Cities {
		n := x.Stores
		switch kind {
		case "jobs":
			n = x.Jobs
		case "market":
			n = x.Market
		}
		v.Cities = append(v.Cities, fsLink{Text: x.Name + " " + strconv.Itoa(n), Href: p.local(x.Path)})
	}
	// the lists (docs/GEO_DESIGN.md §6.7): each a heading, the stores in
	// order and how they are ranked; the first is also an ordered ItemList
	var ranked map[string]any
	for _, l := range c.Lists {
		cards := make([]MallStore, len(l.Items))
		for i, it := range l.Items {
			cards[i] = it.card
		}
		homes, err := a.cardHomes(ctx, cards, p.reqOrigin)
		if err != nil {
			return nil, err
		}
		fl := fsRank{Title: l.Title, Note: l.Note}
		var els []any
		for i, it := range l.Items {
			line := nonEmpty(it.Place, it.Metric)
			if it.Rating != nil {
				line = append(line, fmt.Sprintf("★%.1f", *it.Rating))
			}
			fl.Items = append(fl.Items, fsPlaceItem{Name: it.Name, Href: langURL(homes[i], p.urlLang), Line: strings.Join(line, " · ")})
			els = append(els, map[string]any{"@type": "ListItem", "position": i + 1, "url": homes[i], "name": it.Name})
		}
		v.Lists = append(v.Lists, fl)
		if l.Key == "top" {
			ranked = map[string]any{"@type": "ItemList", "name": c.H1 + " · " + l.Title, "description": l.Note,
				"itemListOrder": "https://schema.org/ItemListOrderDescending", "numberOfItems": len(els), "itemListElement": els}
		}
	}
	if c.Report != nil {
		v.ReportLabel = c.Texts["data"]
		v.Report = &fsLink{Text: c.Report.Title, Href: p.local(c.Report.Path)}
	}
	var items []any
	add := func(name, href string) {
		items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1 + (c.Page-1)*cityPageSize, "url": href, "name": name})
	}
	if kind == "mall" {
		homes, err := a.cardHomes(ctx, c.Stores, p.reqOrigin)
		if err != nil {
			return nil, err
		}
		kindNames := map[string]string{}
		for _, k := range c.Cats {
			kindNames[k.Code] = k.Name
		}
		sep := p.t("sys.seo.sep")
		for i, s := range c.Stores {
			var kinds []string
			for _, k := range s.Categories {
				if kindNames[k] != "" {
					kinds = append(kinds, kindNames[k])
				}
			}
			line := []string{s.District, strings.Join(kinds, sep)}
			if s.Rating != nil {
				line = append(line, fmt.Sprintf("★%.1f", *s.Rating))
			}
			href := langURL(homes[i], p.urlLang)
			name := firstOf(s.NameTr, s.Name)
			v.Items = append(v.Items, fsPlaceItem{Name: name, Href: href, Img: p.abs(firstOf(s.LogoURL, s.CoverURL)),
				Line: strings.Join(nonEmpty(line...), " · ")})
			add(name, homes[i])
		}
		if c.City == nil {
			for _, x := range c.Cities {
				add(x.Name, mall+x.Path)
			}
		}
	} else if kind == "market" {
		for _, l := range c.Listings {
			href := p.local(fmt.Sprintf("/market/%d", l.ID))
			item := fsPlaceItem{Name: l.Title, Href: href, Line: p.listingLine(l), Price: p.listingPrice(l)}
			if l.Cover != nil {
				item.Img = p.abs(l.Cover.URL)
			}
			v.Items = append(v.Items, item)
			add(l.Title, mall+fmt.Sprintf("/market/%d", l.ID))
		}
	} else {
		for _, j := range c.Jobs {
			href := p.local(fmt.Sprintf("/jobs/%d", j.ID))
			v.Items = append(v.Items, fsPlaceItem{Name: j.Title, Href: href,
				Line:  strings.Join(nonEmpty(firstOf(j.Store.Brand.Name, j.Store.Name), p.t("sys.seo.jb.kind."+j.Kind), j.Store.District), " · "),
				Price: p.pay(j.PayMin, j.PayMax, j.PayUnit, j.Currency)})
			add(j.Title, mall+fmt.Sprintf("/jobs/%d", j.ID))
		}
	}
	if len(v.Items) == 0 && c.City != nil {
		v.None = c.Texts["none"]
		switch kind {
		case "jobs":
			v.None = c.Texts["jobs_none"]
		case "market":
			v.None = c.Texts["market_none"]
		}
	}
	if c.Page > 1 {
		v.Prev = &fsLink{Text: c.Texts["prev"], Href: p.local(c.Path) + pageQuery(c.Page-1)}
	}
	if c.Page < c.Pages {
		v.Next = &fsLink{Text: c.Texts["next"], Href: p.local(c.Path) + pageQuery(c.Page+1)}
	}
	h.Body = render(fsPlaceTpl, v)
	var ld []fsLink
	for _, x := range crumbs {
		ld = append(ld, fsLink{Text: x.Text, Href: mall + x.Href})
	}
	list := map[string]any{"@type": "ItemList", "numberOfItems": c.Total}
	if len(items) > 0 {
		list["itemListElement"] = items
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	graph := []any{
		map[string]any{"@type": "CollectionPage", "@id": h.Canonical + "#page", "url": h.Canonical, "name": c.H1,
			"description": h.Description, "inLanguage": hreflang(p.lang), "mainEntity": list},
		bc,
	}
	if ranked != nil {
		graph = append(graph, ranked)
	}
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": graph}
	return h, nil
}

func pageQuery(n int) string {
	if n <= 1 {
		return ""
	}
	return "?page=" + strconv.Itoa(n)
}

// cardHomes are the addresses search engines know the stores on the cards
// by (§5.2), in the cards' order.
func (a *App) cardHomes(ctx context.Context, cards []MallStore, reqOrigin string) ([]string, error) {
	ids := make([]int64, 0, len(cards))
	for _, s := range cards {
		if s.brand != nil {
			ids = append(ids, s.brand.ID)
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT `+pageBrandCols+` WHERE br.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]*pageBrand{}
	for rows.Next() {
		b, err := scanPageBrand(rows)
		if err != nil {
			return nil, err
		}
		byID[b.ID] = b
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, len(cards))
	mall := a.mallOrigin(reqOrigin)
	for i, s := range cards {
		out[i] = mall + "/mall/s/" + s.Slug
		if s.brand != nil && byID[s.brand.ID] != nil {
			out[i] = a.home(byID[s.brand.ID], reqOrigin)
		}
	}
	return out, nil
}

// branchCity is a store's city, nil for a store with none yet.
func (a *App) branchCity(ctx context.Context, branchID int64) (*seoCity, error) {
	var id int64
	var country string
	err := a.DB.QueryRow(ctx, `SELECT pc.plaza_id, pc.country_code FROM branches b JOIN `+plazaCityOf+` WHERE b.id=$1`, branchID).Scan(&id, &country)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	all, err := a.seoCities(ctx, country)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, nil
}

// jobPlace is where a job's page sits (商城 › 招聘 › 马卡蒂 › 厨师) and up
// to six other open jobs of its kind in its city, the first link naming
// them (§8.9).
func (p *page) jobPlace(d *JobDetail, br *Branch) (crumbs, more []fsLink, err error) {
	a, ctx := p.a, p.ctx
	crumbs = []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}, {Text: p.t("sys.seo.jb.title"), Href: p.local("/jobs")}}
	city, err := a.branchCity(ctx, br.ID)
	if err != nil || city == nil {
		return crumbs, nil, err
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	cityName, catName := city.nameIn(p.lang), p.t("sys.seo.jb.cat."+d.Category)
	if city.jobsListed(rules) {
		crumbs = append(crumbs, fsLink{Text: cityName, Href: p.local(cityPath("jobs", city.Country, city.Slug, ""))})
		kinds, err := a.cityJobKinds(ctx, city.ID)
		if err != nil {
			return nil, nil, err
		}
		if kinds[city.ID][d.Category].N >= rules.JobsCity {
			crumbs = append(crumbs, fsLink{Text: catName, Href: p.local(cityPath("jobs", city.Country, city.Slug, d.Category))})
		}
	}
	list, err := a.candidateJobs(ctx, nil, ` AND j.category = $2 AND j.id <> $3
		AND EXISTS (SELECT 1 FROM plaza_cities pc WHERE `+plazaCityMatch+` AND pc.plaza_id = $4)`, d.Category, d.ID, city.ID)
	if err != nil || len(list) == 0 {
		return crumbs, nil, err
	}
	more = []fsLink{{Text: p.t("sys.seo.jb.more", "city", cityName, "cat", catName)}}
	for i, j := range list {
		if i == 6 {
			break
		}
		more = append(more, fsLink{Text: strings.Join(nonEmpty(j.Title, j.Store.Name, p.pay(j.PayMin, j.PayMax, j.PayUnit, j.Currency)), " · "),
			Href: p.local(fmt.Sprintf("/jobs/%d", j.ID))})
	}
	return crumbs, more, nil
}

// CityCountry is a country's cities that have their page.
type CityCountry struct {
	Code   string     `json:"code"` // lower case, as in the address
	Name   string     `json:"name"`
	Cities []CityLink `json:"cities"`
}

// CityList is the "按城市看" at the foot of the mall and of the jobs
// channel (§8.2, §8.4): the words, and the cities by country.
type CityList struct {
	Label     string        `json:"label"`
	Countries []CityCountry `json:"countries"`
}

// CitiesList is ListedCities with its words.
func (a *App) CitiesList(ctx context.Context, kind, lang string) (*CityList, error) {
	l, err := a.ListedCities(ctx, kind, lang)
	if err != nil {
		return nil, err
	}
	if !IsLang(lang) {
		lang = "en"
	}
	return &CityList{Label: a.sysText(ctx, lang, "sys.seo.by_city"), Countries: l}, nil
}

// ListedCities are the cities whose mall (kind "mall"), jobs, second-hand
// (market) or plaza page search engines are given, by country.
func (a *App) ListedCities(ctx context.Context, kind, lang string) ([]CityCountry, error) {
	if !IsLang(lang) {
		lang = "en"
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	all, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	var shown map[int64]bool
	if kind == "plaza" {
		if shown, err = a.shownPlazas(ctx); err != nil {
			return nil, err
		}
	}
	out := []CityCountry{}
	for _, c := range all {
		var ok bool
		switch kind {
		case "jobs":
			ok = c.jobsListed(rules)
		case "market":
			ok = c.marketListed(rules)
		case "plaza":
			ok = rules.IndexPlaza && shown[c.ID]
		default:
			kind, ok = "mall", c.listed(rules)
		}
		if !ok {
			continue
		}
		cc := strings.ToLower(c.Country)
		if n := len(out); n == 0 || out[n-1].Code != cc {
			out = append(out, CityCountry{Code: cc, Name: countryName(cc, lang), Cities: []CityLink{}})
		}
		x := &out[len(out)-1]
		x.Cities = append(x.Cities, CityLink{Slug: c.Slug, Name: c.nameIn(lang), Stores: c.Stores, Jobs: c.Jobs, Market: c.Market,
			Path: cityPath(kind, cc, c.Slug, ""), Listed: true})
	}
	return out, nil
}
