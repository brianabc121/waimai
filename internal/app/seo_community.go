package app

// Search engines and what customers write (docs/SEO_DESIGN.md §8.5–§8.8,
// fourth batch): second-hand by city and kind, and one listing; the plaza
// by city, and one post; a person's page. Search engines are given only
// what passed the platform's checks, from people who let them show it, with
// enough in it (§8.5); never a place closer than the area a listing shows,
// never a phone number, a chat or a sale.

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// postMinRunes: a post shorter than this with no picture is not listed (§8.5 point 4)
	postMinRunes = 10
	// soldKeepDays: a sold listing's page stays this long, then it is gone (§8.6, Q10)
	soldKeepDays = 30
	// personMinPosts: a person's page is listed with this many listed posts (§8.8)
	personMinPosts = 3
	// plazaFirstScreen: the posts a plaza page shows in its first screen
	plazaFirstScreen = 30
)

// inSet: col is one of the keys a FROM … WHERE … (rest) gives. For one row
// (many false) that key is looked up; for a list of thousands (many) the set
// is read once and each row checked against it. Written the first way,
// PostgreSQL counts a look-up a row, and at that price compiles the query
// first (docs/PERFORMANCE_DESIGN.md P18).
func inSet(many bool, col, key, rest string) string {
	if many {
		return `coalesce(` + col + ` IN (SELECT ` + key + ` FROM ` + rest + `), false)`
	}
	return `EXISTS (SELECT 1 FROM ` + rest + ` AND ` + key + ` = ` + col + `)`
}

// writerOKSQL: the customer (col) lets search engines show what they write
// and still has the community (§8.5 point 3); someone with no profile row
// never turned anything off.
func writerOKSQL(many bool, col string) string {
	return `NOT ` + inSet(many, col, `cp.customer_id`, `community_profiles cp WHERE (NOT cp.search_ok OR cp.off_at IS NOT NULL)`) + `
	AND NOT ` + inSet(many, col, `cx.id`, `customers cx WHERE cx.closed_at IS NOT NULL`)
}

// listingSEOSQL: a listing (l) search engines are given (§8.6): for sale or
// reserved, passed, with a picture, from someone who allows it, in a city
// whose second-hand the platform did not keep out (§13.2).
var listingSEOSQL = listingLiveSQL + ` AND NOT l.held AND jsonb_array_length(l.photos) > 0 AND ` + writerOKSQL(false, "l.customer_id") +
	` AND NOT EXISTS (SELECT 1 FROM plazas pz WHERE pz.id = l.plaza_id AND pz.seo_market_off)`

// postSEO: a post (p) search engines are given (§8.7): out and passed;
// a store's while its page is listed (pageBrand.indexable: the brand on,
// the store not gone nor only being got ready, the merchant not suspended;
// review 5b80f72 B28a-5), a customer's with something in it, from someone
// who allows it, in a city whose plaza the platform did not keep out (§13.2).
// A meetup's post is not: its meetup's page is (docs/MEETUP_DESIGN.md HZ67);
// nor an entry's of the directory (docs/YELLOW_PAGES_DESIGN.md HY30).
func postSEO(many bool) string {
	const brandOK = `brands pbr JOIN branches pb ON pb.id = pbr.branch_id AND pb.deleted_at IS NULL
			JOIN merchants pm ON pm.id = pb.merchant_id AND pm.deleted_at IS NULL
		WHERE pbr.status = 'active' AND pm.status <> 'suspended' AND (pb.opened_at IS NOT NULL OR 'hire' = ANY (pb.service_modes) OR 'homes' = ANY (pb.service_modes))`
	return `p.status = 'published' AND p.audience = 'public' AND NOT p.held AND p.publish_at <= now() AND p.news_id IS NULL AND ` + meetupOutSQL + `
	AND p.meetup_id IS NULL AND p.yp_id IS NULL
	AND ((p.author = 'brand' AND (` + inSet(many, `p.brand_id`, `pbr.id`, brandOK) + `
			OR (p.brand_id IS NULL AND ` + inSet(many, `p.branch_id`, `pbr.branch_id`, brandOK+` AND pbr.is_main`) + `)))
		OR (p.author = 'customer' AND (char_length(p.body) >= ` + strconv.Itoa(postMinRunes) + ` OR jsonb_array_length(p.media) > 0)
		AND ` + writerOKSQL(many, "p.customer_id") + `
		AND NOT ` + inSet(many, `p.plaza_id`, `pz.id`, `plazas pz WHERE pz.seo_plaza_off`) + `))`
}

// postSEOSQL is postSEO of one post or a few, postsSEOSQL of all there are.
var postSEOSQL, postsSEOSQL = postSEO(false), postSEO(true)

// personSEO: a person (cp) whose page search engines are given (§8.8).
func personSEO(many bool) string {
	ok := `cp.visibility = 'all' AND cp.search_ok AND cp.off_at IS NULL
	AND NOT ` + inSet(many, `cp.customer_id`, `cx.id`, `customers cx WHERE cx.closed_at IS NOT NULL`)
	if many {
		return ok + `
	AND cp.customer_id IN (SELECT p.customer_id FROM posts p WHERE p.author = 'customer' AND ` + postsSEOSQL + `
		GROUP BY p.customer_id HAVING count(*) >= ` + strconv.Itoa(personMinPosts) + `)`
	}
	return ok + `
	AND (SELECT count(*) FROM posts p WHERE p.customer_id = cp.customer_id AND p.author = 'customer' AND ` + postSEOSQL + `) >= ` + strconv.Itoa(personMinPosts)
}

// shownPlazas are the cities whose plaza customers see (FEED_PLAZA_DESIGN
// §10.2) and the platform did not keep out of search engines (§13.2).
func (a *App) shownPlazas(ctx context.Context) (map[int64]bool, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+plazaInfoCols+plazaInfoFrom)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanPlaza)
	if err != nil {
		return nil, err
	}
	var off []int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(id), '{}') FROM plazas WHERE seo_plaza_off`).Scan(&off); err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, p := range list {
		if p.shown(rules) && !slices.Contains(off, p.ID) {
			out[p.ID] = true
		}
	}
	return out, nil
}

// ---- second-hand by city ----

// cityMarketKinds counts the things for sale of each kind in a city (0: every city).
func (a *App) cityMarketKinds(ctx context.Context, plazaID int64) (map[int64]map[string]catCount, error) {
	off, err := a.marketOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	// those in the city's circle, in its country (docs/PLAZA_RADIUS_DESIGN.md §10); a city with no middle yet: its own
	rows, err := a.DB.Query(ctx, `WITH z AS (`+plazaCircleSQL+` WHERE $2::bigint = 0 OR p.id = $2)
		SELECT z.id, l.category, count(*), max(l.seo_at)
		FROM market_listings l JOIN customers c ON c.id = l.customer_id AND c.closed_at IS NULL
		JOIN z ON CASE WHEN z.lat IS NULL THEN l.plaza_id = z.id
			ELSE l.country_code = z.country_code AND `+circleHasSQL("l.shown_lat", "l.shown_lng")+` END
		WHERE `+listingSEOSQL+` AND l.country_code <> ALL($1)
		GROUP BY z.id, l.category`, off, plazaID)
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

// MarketCityPage is a city's things for sale, or those of one kind, newest
// first and the reserved ones after, page by page (§8.6).
func (a *App) MarketCityPage(ctx context.Context, country, slug, cat string, page int, lang string) (*CityPage, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	c := a.newCityPage(ctx, "market", country, lang)
	lang = c.lang
	t := func(k string, args ...string) string { return a.sysText(ctx, lang, k, args...) }
	city, all, moved, err := a.cityOf(ctx, country, slug)
	if err != nil {
		return nil, err
	}
	if moved != "" {
		c.Moved = cityPath("market", country, moved, cat)
		return c, nil
	}
	c.city = city
	c.fillCities(all, rules, lang)
	kinds, err := a.cityMarketKinds(ctx, city.ID)
	if err != nil {
		return nil, err
	}
	for _, code := range MarketCategoryCodes {
		n := kinds[city.ID][code]
		x := CityCat{Code: code, Name: t("sys.seo.xz.cat." + code), N: n.N, Listed: city.marketListed(rules) && n.N >= rules.MarketCity,
			Path: cityPath("market", country, city.Slug, code)}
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
	c.Path = cityPath("market", country, city.Slug, cat)
	// the listings search engines are given: what the page shows them is what it shows people
	// those in the city's circle (docs/PLAZA_RADIUS_DESIGN.md §10); with no middle yet, its own
	// the same test as the counts and the sitemap: not of a city kept out (review 2e50bcc M08)
	where, args := ` AND `+listingSEOSQL, []any{}
	circle, err := circleOf(ctx, a.DB, city.ID)
	if err != nil {
		return nil, err
	}
	if circle != nil {
		w, x := circle.circleWhere("l.shown_lat", "l.shown_lng", 4)
		where, args = where+` AND l.country_code = $3`+w, append([]any{circle.Country}, x...)
	} else {
		where, args = where+` AND l.plaza_id = $3`, []any{city.ID}
	}
	if cat != "" {
		args = append(args, cat)
		where += fmt.Sprintf(` AND l.category = $%d`, len(args)+2)
	}
	list, err := a.candidateListings(ctx, where, args...)
	if err != nil {
		return nil, err
	}
	// for sale first, then reserved; the newest first
	slices.SortStableFunc(list, func(x, y *ListingCard) int {
		if (x.Phase == "reserved") != (y.Phase == "reserved") {
			if y.Phase == "reserved" {
				return -1
			}
			return 1
		}
		return y.At.Compare(x.At)
	})
	from, to, ok := c.paged(len(list), page)
	if !ok {
		return nil, errCityPage
	}
	byPlace := map[string]int{}
	for _, l := range list {
		if l.Area != "" {
			byPlace[l.Area]++
		}
	}
	c.places = topPlaces(byPlace, 4)
	c.Listings = list[from:to]
	if err := dressListings(ctx, a.DB, c.Listings); err != nil {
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
		c.H1 = t("sys.seo.market_city_cat_h1", "city", cityName, "cat", c.Cat.Name)
		c.Intro = t("sys.seo.market_city_cat_intro", "city", cityName, "cat", c.Cat.Name, "n", n, "in", in)
	} else {
		c.Listed = city.marketListed(rules)
		c.H1 = t("sys.seo.market_city_h1", "city", cityName)
		c.Intro = t("sys.seo.market_city_intro", "city", cityName, "n", n, "in", in)
	}
	if c.Total == 0 {
		c.Listed = false
	}
	c.pageText(t)
	return c, nil
}

// listingPrice is a listing's price as its page says it.
func (p *page) listingPrice(l *ListingCard) string {
	if l.Free {
		return p.t("sys.seo.xz.free")
	}
	return offerMoney(l.Price, l.Currency)
}

// listingLine is a listing's condition, area and state, for a list.
func (p *page) listingLine(l *ListingCard) string {
	line := []string{p.t("sys.seo.xz.cond." + l.Condition), l.Area}
	if l.Phase == "reserved" {
		line = append(line, p.t("sys.seo.xz.ph.reserved"))
	}
	return strings.Join(nonEmpty(line...), " · ")
}

// ---- the head and the first screen ----

var (
	// marketPlacePath: /market/ph/makati, /market/ph/makati/furniture
	marketPlacePath = regexp.MustCompile(`^/market/([a-z]{2})/([a-z0-9-]+)(?:/([a-z0-9_-]+))?/?$`)
	listingPath     = regexp.MustCompile(`^/market/([0-9]+)/?$`)
	// plazaPath: /plaza, /plaza/ph/makati
	plazaPath  = regexp.MustCompile(`^/plaza(?:/([a-z]{2})/([a-z0-9-]+))?/?$`)
	personPath = regexp.MustCompile(`^/u/([a-z0-9]{3,40})/?$`)
)

// toMall sends a page of the mall's opened on a store's own site to the mall.
func (p *page) toMall() *PageHead {
	return redirect(langURL(p.a.mallOrigin(p.reqOrigin)+p.rest, p.urlLang) + p.query())
}

// marketHome is the second-hand channel (§8.6): its cities, and the newest
// things search engines are given.
func (p *page) marketHome() (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/market", p.urlLang), Lang: p.lang}
	list, err := a.candidateListings(ctx, ` AND `+listingSEOSQL)
	if err != nil {
		return nil, err
	}
	countries := map[string]bool{}
	for _, l := range list {
		countries[l.country] = true
	}
	var cs []string
	for c := range countries {
		cs = append(cs, c)
	}
	slices.Sort(cs)
	langs := indexLangs(cs, nil)
	switch {
	case !rules.IndexMarket || len(list) < rules.MarketCity:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(mall+"/market", langs)
	}
	brand := p.t("sys.seo.brand")
	h1 := p.t("sys.seo.xz.title")
	h.Title, h.Description = h1+" - "+brand, seoClip(p.t("sys.seo.market_desc"), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	v := fsPlace{Everywhere: true, Crumbs: []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}}, H1: h1, Intro: h.Description,
		CitiesLabel: p.t("sys.seo.by_city")}
	cities, err := a.ListedCities(ctx, "market", p.lang)
	if err != nil {
		return nil, err
	}
	for _, c := range cities {
		for _, x := range c.Cities {
			v.Cities = append(v.Cities, fsLink{Text: x.Name + " " + strconv.Itoa(x.Market), Href: p.local(x.Path)})
		}
	}
	if len(list) > plazaFirstScreen {
		list = list[:plazaFirstScreen]
	}
	for _, l := range list {
		item := fsPlaceItem{Name: l.Title, Href: p.local(fmt.Sprintf("/market/%d", l.ID)), Line: p.listingLine(l), Price: p.listingPrice(l)}
		if l.Cover != nil {
			item.Img, item.W = p.abs(l.Cover.URL), "230px"
		}
		v.Items = append(v.Items, item)
	}
	h.Body = render(fsPlaceTpl, v)
	return h, nil
}

// ldConditions are schema.org's conditions of a listing's (§8.6).
var ldConditions = map[string]string{"new": "NewCondition", "like_new": "UsedCondition", "light": "UsedCondition",
	"worn": "UsedCondition", "broken": "DamagedCondition"}

// listing is one listing's page (§8.6): the title, the price, the
// condition, the area (never a point), the words and the pictures; sold,
// the similar ones nearby.
func (p *page) listing(id int64) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	var status, phase string
	var held, closed, listed bool
	var soldAt *time.Time
	var plazaID int64
	err = a.DB.QueryRow(ctx, `SELECT l.status, l.held, l.phase, l.sold_at, coalesce(l.plaza_id, 0), c.closed_at IS NOT NULL, `+listingSEOSQL+`
		FROM market_listings l JOIN customers c ON c.id = l.customer_id WHERE l.id=$1`, id).
		Scan(&status, &held, &phase, &soldAt, &plazaID, &closed, &listed)
	switch {
	case isNoRows(err):
		return gonePage(http.StatusNotFound), nil
	case err != nil:
		return nil, err
	case status == "removed" || status == "deleted" || closed,
		phase == "sold" && soldAt != nil && time.Since(*soldAt) > soldKeepDays*24*time.Hour:
		return gonePage(http.StatusGone), nil
	case status != "published" || held:
		// being checked or hidden after reports (§5.4)
		return gonePage(http.StatusOK), nil
	}
	d, err := a.ListingOf(ctx, id, 0, nil)
	if err == errListingNotFound {
		// taken off or out of date: shown as it is, not listed
		return gonePage(http.StatusOK), nil
	}
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	lang := d.Lang
	if !IsLang(lang) {
		lang = ""
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(fmt.Sprintf("%s/market/%d", mall, id), lang), Lang: p.lang}
	// the same rule as the sitemap and the city's page
	if !rules.IndexMarket || !listed || d.Market == "off" {
		h.Robots = robotsNoIndex
	}
	// the city it is in, and its page
	var city *seoCity
	if plazaID != 0 {
		var all []*seoCity
		if all, err = a.seoCities(ctx, d.country); err != nil {
			return nil, err
		}
		for _, c := range all {
			if c.ID == plazaID {
				city = c
			}
		}
	}
	place := d.Area
	if city != nil {
		place = city.nameIn(p.lang)
	}
	price := p.listingPrice(&d.ListingCard)
	brand := p.t("sys.seo.brand")
	h.Title = p.t("sys.seo.listing_title", "title", d.Title, "price", price, "place", place) + " - " + brand
	cond := p.t("sys.seo.xz.cond." + d.Condition)
	where := strings.Join(nonEmpty(d.Area, place), " · ")
	if d.Area == place {
		where = place
	}
	h.Description = seoClip(strings.Join(nonEmpty(cond, where, oneLine(d.Body)), " · "), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical

	crumbs := []fsLink{{Text: p.t("sys.seo.xz.title"), Href: p.local("/market")}}
	if city != nil {
		crumbs = append(crumbs, fsLink{Text: place, Href: p.local(cityPath("market", city.Country, city.Slug, ""))},
			fsLink{Text: p.t("sys.seo.xz.cat." + d.Category), Href: p.local(cityPath("market", city.Country, city.Slug, d.Category))})
	}
	how := p.t("sys.seo.xz.face")
	if d.Deliver {
		how = p.t("sys.seo.xz.deliver_any")
	}
	v := fsListing{Crumbs: crumbs, H1: d.Title, Price: price, Body: d.Body,
		Facts:  []fsFact{{Label: p.t("sys.seo.xz.f.cond"), Text: cond}, {Label: p.t("sys.seo.xz.where"), Text: where}, {Label: p.t("sys.seo.xz.how"), Text: how}},
		Seller: fsLink{Text: p.t("sys.seo.seller", "name", d.Seller.Name)}}
	if d.Haggle && !d.Free {
		v.Price += " · " + p.t("sys.seo.xz.haggle")
	}
	if d.Seller.Handle != "" {
		v.Seller.Href = p.local("/u/" + d.Seller.Handle)
	}
	switch d.Phase {
	case "sold":
		v.Notice = p.t("sys.seo.sold_note")
	case "reserved":
		v.Notice = p.t("sys.seo.xz.ph.reserved")
	}
	for _, ph := range d.PhotoList {
		if len(v.Pics) == 6 {
			break
		}
		v.Pics = append(v.Pics, p.abs(ph.URL))
	}
	if len(v.Pics) > 0 {
		h.OGImage = v.Pics[0]
	}
	if plazaID != 0 {
		similar, err := a.candidateListings(ctx, ` AND `+listingSEOSQL+` AND l.plaza_id = $3 AND l.category = $4 AND l.id <> $5`, plazaID, d.Category, id)
		if err != nil {
			return nil, err
		}
		for _, l := range similar {
			if len(v.Similar) == 6 {
				break
			}
			item := fsPlaceItem{Name: l.Title, Href: p.local(fmt.Sprintf("/market/%d", l.ID)), Line: p.listingLine(l), Price: p.listingPrice(l)}
			if l.Cover != nil {
				item.Img, item.W = p.abs(l.Cover.URL), "230px"
			}
			v.Similar = append(v.Similar, item)
		}
		if len(v.Similar) > 0 {
			v.SimilarLabel = p.t("sys.seo.similar")
		}
	}
	h.Body = render(fsListingTpl, v)
	if h.Robots == "" {
		avail := "InStock"
		if d.Phase == "reserved" {
			avail = "LimitedAvailability"
		}
		offer := map[string]any{"@type": "Offer", "price": ldPrice(d.Price, d.Currency), "priceCurrency": d.Currency,
			"itemCondition": "https://schema.org/" + ldConditions[d.Condition], "availability": "https://schema.org/" + avail,
			"url": h.Canonical, "seller": map[string]any{"@type": "Person", "name": d.Seller.Name}}
		if d.Free {
			offer["price"] = "0"
		}
		if where != "" {
			offer["areaServed"] = map[string]any{"@type": "Place", "name": where}
		}
		var images []string
		for _, ph := range d.PhotoList {
			images = append(images, p.abs(ph.URL))
		}
		var ld []fsLink
		for _, x := range crumbs {
			ld = append(ld, fsLink{Text: x.Text, Href: mall + p.unlocal(x.Href)})
		}
		product := map[string]any{"@type": "Product", "name": d.Title, "image": images, "category": p.t("sys.seo.xz.cat." + d.Category),
			"offers": offer, "url": h.Canonical}
		if s := oneLine(d.Body); s != "" {
			product["description"] = ellipsis(s, 500)
		}
		bc := breadcrumbs(ld).(map[string]any)
		delete(bc, "@context")
		h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{product, bc}}
	}
	return h, nil
}

// ---- the plaza ----

// plazaPost is a post as a plaza page lists it.
type plazaPost struct {
	ID       int64
	Author   PostFace
	Body     string
	Pic      string
	At       time.Time
	Likes    int
	Comments int
}

// listedPosts are the newest posts search engines are given, in a city of
// the plaza (0: every city), or of one person.
func (a *App) listedPosts(ctx context.Context, plazaID, customerID int64, n int) ([]plazaPost, error) {
	where := ` AND p.plaza = 'in'`
	args := []any{n}
	switch {
	case customerID != 0:
		where = ` AND p.customer_id = $2`
		args = append(args, customerID)
	case plazaID != 0:
		// the posts in the city's circle, of its country (docs/PLAZA_RADIUS_DESIGN.md §10); with no middle yet, its own
		circle, err := circleOf(ctx, a.DB, plazaID)
		if err != nil {
			return nil, err
		}
		if circle == nil {
			where += ` AND p.plaza_id = $2`
			args = append(args, plazaID)
			break
		}
		w, x := circle.circleWhere("p.lat", "p.lng", 3)
		where += ` AND p.plaza_id IN (SELECT x.id FROM plazas x WHERE x.country_code = $2)` + w
		args = append(append(args, circle.Country), x...)
	}
	rows, err := a.DB.Query(ctx, `SELECT p.id, coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), p.body, p.media, p.publish_at, p.likes, p.comments
		FROM posts p WHERE `+postsSEOSQL+where+` ORDER BY p.publish_at DESC, p.id DESC LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	var out []plazaPost
	var brands, people []int64
	var authors [][2]int64
	for rows.Next() {
		var x plazaPost
		var b, c int64
		var media []PostMedia
		if err := rows.Scan(&x.ID, &b, &c, &x.Body, &media, &x.At, &x.Likes, &x.Comments); err != nil {
			rows.Close()
			return nil, err
		}
		for _, m := range media {
			if m.T == "image" {
				x.Pic = m.URL
			} else if m.Poster != "" {
				x.Pic = m.Poster
			}
			if x.Pic != "" {
				break
			}
		}
		if b != 0 {
			brands = append(brands, b)
		} else {
			people = append(people, c)
		}
		authors = append(authors, [2]int64{b, c})
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	cf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if b := authors[i][0]; b != 0 {
			out[i].Author = bf[b]
		} else {
			out[i].Author = cf[authors[i][1]]
		}
	}
	return out, nil
}

// postItem is a post in a plaza page's list.
func (p *page) postItem(x plazaPost) fsPlaceItem {
	name := x.Author.Name
	if x.Author.Kind == "brand" && p.lang != "zh" && p.lang != "zh-Hant" && x.Author.NameEn != "" {
		name = x.Author.NameEn
	}
	title := ellipsis(oneLine(x.Body), 40)
	if title == "" {
		title = name
	}
	item := fsPlaceItem{Name: title, Href: p.local(fmt.Sprintf("/p/%d", x.ID)),
		Line: strings.Join([]string{name, x.At.Format("2006-01-02"), p.t("sys.seo.fd.like") + " " + strconv.Itoa(x.Likes)}, " · ")}
	if x.Pic != "" {
		item.Img, item.W = p.abs(x.Pic), "190px"
	}
	return item
}

// plaza is the plaza's page (§8.7): with no city, its cities; a city's,
// its newest posts.
func (p *page) plaza(cc, slug string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	brand := p.t("sys.seo.brand")
	title := p.t("sys.seo.pz.title")
	crumbs := []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}, {Text: title, Href: p.local("/plaza")}}
	if cc == "" {
		h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/plaza", p.urlLang), Lang: p.lang}
		cities, err := a.ListedCities(ctx, "plaza", p.lang)
		if err != nil {
			return nil, err
		}
		var cs []string
		for _, c := range cities {
			cs = append(cs, c.Code)
		}
		langs := indexLangs(cs, nil)
		switch {
		case !rules.IndexPlaza || len(cities) == 0:
			h.Robots = robotsNoIndexFollow
		case p.urlLang != "" && !hasLang(langs, p.urlLang):
			h.Robots = robotsNoIndex
		}
		if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
			h.Alternates = alternates(mall+"/plaza", langs)
		}
		h.Title, h.Description = title+" - "+brand, seoClip(p.t("sys.seo.plaza_desc"), p.lang)
		h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
		v := fsPlace{Everywhere: true, Crumbs: crumbs[:1], H1: title, Intro: h.Description, CitiesLabel: p.t("sys.seo.by_city")}
		for _, c := range cities {
			for _, x := range c.Cities {
				v.Cities = append(v.Cities, fsLink{Text: x.Name, Href: p.local(x.Path)})
			}
		}
		if rules.IndexPlaza {
			posts, err := a.listedPosts(ctx, 0, 0, plazaFirstScreen)
			if err != nil {
				return nil, err
			}
			for _, x := range posts {
				v.Items = append(v.Items, p.postItem(x))
			}
		}
		h.Body = render(fsPlaceTpl, v)
		return h, nil
	}
	city, all, moved, err := a.cityOf(ctx, cc, slug)
	if err == ErrNotFound {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	if moved != "" {
		return redirect(p.local(cityPath("plaza", cc, moved, "")) + p.query()), nil
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	path := cityPath("plaza", cc, city.Slug, "")
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang}
	langs := indexLangs([]string{city.Country}, nil)
	switch {
	case !rules.IndexPlaza || !shown[city.ID]:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if p.self()+p.query() == h.Canonical {
		h.Alternates = alternates(mall+path, langs)
	}
	name := city.nameIn(p.lang)
	h1 := p.t("sys.seo.plaza_city_h1", "city", name)
	h.Title, h.Description = h1+" - "+brand, seoClip(p.t("sys.seo.plaza_city_intro", "city", name), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	crumbs = append(crumbs, fsLink{Text: name, Href: p.local(path)})
	v := fsPlace{Crumbs: crumbs, H1: h1, Intro: h.Description, CitiesLabel: p.t("sys.seo.cities_in", "country", countryName(cc, p.lang))}
	for _, x := range all {
		if x.ID != city.ID && shown[x.ID] {
			v.Cities = append(v.Cities, fsLink{Text: x.nameIn(p.lang), Href: p.local(cityPath("plaza", cc, x.Slug, ""))})
		}
	}
	var items []any
	if rules.IndexPlaza && shown[city.ID] {
		posts, err := a.listedPosts(ctx, city.ID, 0, plazaFirstScreen)
		if err != nil {
			return nil, err
		}
		for _, x := range posts {
			it := p.postItem(x)
			v.Items = append(v.Items, it)
			items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "url": fmt.Sprintf("%s/p/%d", mall, x.ID), "name": it.Name})
		}
	}
	if len(v.Items) == 0 {
		v.None = p.t("sys.seo.plaza_none")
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

// ---- a person's page ----

// avatarURL is a customer's picture, when they have one.
func (p *page) avatarURL(f PostFace) string {
	if f.Kind != "customer" || !f.Avatar || f.Handle == "" {
		return ""
	}
	return p.a.mallOrigin(p.reqOrigin) + "/api/v1/people/" + f.Handle + "/avatar"
}

// personListed says search engines are given a person's page (§8.8).
func (a *App) personListed(ctx context.Context, handle string) (bool, error) {
	rules, err := a.seoRules(ctx)
	if err != nil || !rules.IndexPeople || !rules.IndexPlaza {
		return false, err
	}
	var ok bool
	err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.handle = $1 AND `+personSEO(false)+`)`, handle).Scan(&ok)
	return ok, err
}

// person is a customer's page (§8.8): their name and picture, what they
// posted; listed with the page open to all, the switch on and enough posts.
func (p *page) person(handle string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	// read first: a change made while the page is made shows on the next visit
	privacy, err := a.personPrivacy(ctx, handle)
	if err != nil {
		return nil, err
	}
	pp, err := a.PersonPageOf(ctx, PostViewer{Lang: p.lang}, handle, 0)
	if err == errPersonNotFound {
		g := gonePage(http.StatusNotFound)
		g.person, g.privacy = handle, privacy
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	// a person writes in any language: one address
	h := &PageHead{Status: http.StatusOK, Canonical: mall + "/u/" + handle, Lang: p.lang, person: handle, privacy: privacy}
	listed, err := a.personListed(ctx, handle)
	if err != nil {
		return nil, err
	}
	if !listed || pp.Hidden {
		h.Robots = robotsNoIndex
	}
	brand := p.t("sys.seo.brand")
	h.Title = p.t("sys.seo.person_title", "name", pp.Name) + " - " + p.t("sys.seo.pz.title") + " - " + brand
	h.SiteName, h.OGTitle, h.OGURL = brand, h.Title, h.Canonical
	if pp.Hidden {
		return h, nil
	}
	h.Description = seoClip(p.t("sys.seo.person_desc", "name", pp.Name, "n", strconv.Itoa(pp.Posts)), p.lang)
	// an account of the platform says so on its page, whichever label it has (docs/OPS_API_DESIGN.md YY13)
	if pp.Ops != nil {
		h.Description = seoClip(p.t("sys.seo.ops_note")+" "+h.Description, p.lang)
	}
	h.OGDescription = h.Description
	face := PostFace{Kind: "customer", Handle: handle, Avatar: pp.Avatar, Name: pp.Name}
	h.OGImage = p.avatarURL(face)
	intro := strings.Join(nonEmpty(pp.City, p.t("sys.seo.pz.posts_n")+" "+strconv.Itoa(pp.Posts), p.t("sys.seo.pz.likes_n")+" "+strconv.Itoa(pp.Likes)), " · ")
	if pp.Ops != nil {
		intro = p.t("sys.seo.ops_note") + " " + intro
	}
	v := fsPlace{Crumbs: []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}, {Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}},
		H1: pp.Name, Intro: intro}
	var customerID int64
	if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&customerID); err != nil {
		return nil, err
	}
	posts, err := a.listedPosts(ctx, 0, customerID, plazaFirstScreen)
	if err != nil {
		return nil, err
	}
	for _, x := range posts {
		if pp.Visibility == "month" && time.Since(x.At) > 30*24*time.Hour {
			continue
		}
		v.Items = append(v.Items, p.postItem(x))
	}
	h.Body = render(fsPlaceTpl, v)
	if h.Robots == "" {
		// the numbers as Google's ProfilePage reads them: what others did to
		// them (their followers, the likes they got) and what they did (their
		// posts, whom they follow). docs/FOLLOW_DESIGN.md GS86
		counter := func(kind string, n int) any {
			return map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/" + kind, "userInteractionCount": n}
		}
		got, did := []any{counter("LikeAction", pp.Likes)}, []any{counter("WriteAction", pp.Posts)}
		if pp.Follow != nil {
			got = append([]any{counter("FollowAction", pp.Follow.Followers)}, got...)
			did = append(did, counter("FollowAction", pp.Follow.Following))
		}
		person := map[string]any{"@type": "Person", "name": pp.Name, "identifier": handle, "url": h.Canonical,
			"interactionStatistic": got, "agentInteractionStatistic": did}
		if img := p.avatarURL(face); img != "" {
			person["image"] = img
		}
		h.JSONLD = map[string]any{"@context": "https://schema.org", "@type": "ProfilePage", "url": h.Canonical, "mainEntity": person}
	}
	return h, nil
}

// ---- a post ----

// postLD is a post as a discussion (§8.7): its writer, its words and
// pictures, the store it is about, its likes and comments; not the comments.
func (p *page) postLD(h *PageHead, fp *FeedPost, author map[string]any, about map[string]any, pics []string, film map[string]any) any {
	text := oneLine(fp.Body)
	ld := map[string]any{"@context": "https://schema.org", "@type": "DiscussionForumPosting", "url": h.Canonical,
		"datePublished": fp.At.Format(time.RFC3339), "author": author, "inLanguage": hreflang(firstOf(fp.Lang, p.lang)),
		"interactionStatistic": []any{
			map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/LikeAction", "userInteractionCount": fp.Likes},
			map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/CommentAction", "userInteractionCount": fp.Comments},
		}}
	if text != "" {
		ld["text"] = fp.Body
		ld["headline"] = ellipsis(text, 60)
	} else {
		ld["headline"] = author["name"]
	}
	if fp.Edited {
		ld["dateModified"] = fp.At.Format(time.RFC3339)
	}
	if len(pics) > 0 {
		ld["image"] = pics
	}
	if film != nil {
		ld["video"] = film
	}
	if about != nil {
		ld["about"] = about
	}
	if !IsLang(fp.Lang) {
		ld["inLanguage"] = hreflang(p.lang)
	}
	return ld
}

// pageVideo is where a post's long video and its cover are kept: straight
// from the file storage, as search engines are kept out of /api/. nil: the
// entry is not one, or its files are not there.
func (a *App) pageVideo(ctx context.Context, m PostMedia) (*fsVideo, error) {
	token, ok := strings.CutPrefix(m.URL, videoPath)
	if !ok || m.T != "video" || m.Secs == 0 {
		return nil, nil
	}
	out := &fsVideo{}
	for file, to := range map[string]*string{"": &out.URL, "poster": &out.Poster} {
		url, err := a.VideoLocation(ctx, token, file, FileViewer{})
		if err == errVideoNotFound {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		*to = url
	}
	return out, nil
}

// videoLD is a post's video for the search of videos (docs/
// PLAZA_VIDEO_DESIGN.md §9): what it is called, its cover, when it went out,
// how long it is and its file.
func videoLD(fp *FeedPost, f *fsVideo, h *PageHead, author map[string]any) map[string]any {
	secs := fp.Media[0].Secs
	return map[string]any{"@type": "VideoObject", "name": firstOf(ellipsis(oneLine(fp.Body), 60), h.Title), "description": h.Description,
		"thumbnailUrl": []string{f.Poster}, "contentUrl": f.URL, "uploadDate": fp.At.Format(time.RFC3339),
		"duration": fmt.Sprintf("PT%dM%dS", secs/60, secs%60), "width": fp.Media[0].W, "height": fp.Media[0].H, "author": author,
		"interactionStatistic": map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/LikeAction", "userInteractionCount": fp.Likes}}
}

// ---- the sitemaps ----

// later is the later of two times, either missing.
func later(x, y *time.Time) *time.Time {
	if x == nil || (y != nil && y.After(*x)) {
		return y
	}
	return x
}

// marketURLs are the second-hand channel, its cities' pages and kinds, and
// the listings search engines are given (§8.6), each in the language it
// was written in.
func (a *App) marketURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil || !rules.IndexMarket {
		return nil, err
	}
	off, err := a.marketOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT l.id, l.lang, l.seo_at, l.country_code FROM market_listings l
		WHERE `+listingSEOSQL+` AND l.country_code <> ALL($1) ORDER BY l.id DESC LIMIT 40000`, off)
	if err != nil {
		return nil, err
	}
	var items []smURL
	var latest *time.Time
	countries := map[string]bool{}
	for rows.Next() {
		var id int64
		var lang, country string
		var at time.Time
		if err := rows.Scan(&id, &lang, &at, &country); err != nil {
			rows.Close()
			return nil, err
		}
		if !IsLang(lang) {
			lang = ""
		}
		latest = later(latest, &at)
		countries[country] = true
		items = append(items, smURL{Loc: langURL(fmt.Sprintf("%s/market/%d", origin, id), lang), LastMod: &at})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var urls []smURL
	if len(items) >= rules.MarketCity {
		var cs []string
		for c := range countries {
			cs = append(cs, c)
		}
		slices.Sort(cs)
		u := origin + "/market"
		urls = append(urls, smURL{Loc: u, LastMod: latest, Alts: alternates(u, indexLangs(cs, nil))})
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	kinds, err := a.cityMarketKinds(ctx, 0)
	if err != nil {
		return nil, err
	}
	for _, c := range cities {
		if !c.marketListed(rules) {
			continue
		}
		langs := indexLangs([]string{c.Country}, nil)
		var at *time.Time
		for _, n := range kinds[c.ID] {
			at = later(at, n.Changed)
		}
		u := origin + cityPath("market", c.Country, c.Slug, "")
		urls = append(urls, smURL{Loc: u, LastMod: at, Alts: alternates(u, langs)})
		for _, code := range MarketCategoryCodes {
			if n := kinds[c.ID][code]; n.N >= rules.MarketCity {
				u := origin + cityPath("market", c.Country, c.Slug, code)
				urls = append(urls, smURL{Loc: u, LastMod: n.Changed, Alts: alternates(u, langs)})
			}
		}
	}
	return append(urls, items...), nil
}

// plazaURLs are the plaza, its cities, the posts and the people's pages
// search engines are given (§8.7, §8.8). A store's posts are listed with
// the rest; they are the store's own words.
func (a *App) plazaURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	var urls []smURL
	if rules.IndexPlaza {
		cities, err := a.ListedCities(ctx, "plaza", "en")
		if err != nil {
			return nil, err
		}
		var cs []string
		for _, c := range cities {
			cs = append(cs, c.Code)
		}
		if len(cities) > 0 {
			u := origin + "/plaza"
			urls = append(urls, smURL{Loc: u, Alts: alternates(u, indexLangs(cs, nil))})
		}
		for _, c := range cities {
			langs := indexLangs([]string{c.Code}, nil)
			for _, x := range c.Cities {
				u := origin + x.Path
				urls = append(urls, smURL{Loc: u, Alts: alternates(u, langs)})
			}
		}
	}
	// the posts: a store's always, a customer's while the plaza is listed
	rows, err := a.DB.Query(ctx, `SELECT p.id, p.lang, p.seo_at FROM posts p
		WHERE `+postsSEOSQL+` AND ($1 OR p.author = 'brand') ORDER BY p.id DESC LIMIT 40000`, rules.IndexPlaza)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var lang string
		var at time.Time
		if err := rows.Scan(&id, &lang, &at); err != nil {
			rows.Close()
			return nil, err
		}
		if !IsLang(lang) {
			lang = ""
		}
		urls = append(urls, smURL{Loc: langURL(fmt.Sprintf("%s/p/%d", origin, id), lang), LastMod: &at})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !rules.IndexPlaza || !rules.IndexPeople {
		return urls, nil
	}
	rows, err = a.DB.Query(ctx, `SELECT cp.handle, cp.seo_at FROM community_profiles cp WHERE `+personSEO(true)+` ORDER BY cp.customer_id LIMIT 10000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var handle string
		var at time.Time
		if err := rows.Scan(&handle, &at); err != nil {
			return nil, err
		}
		urls = append(urls, smURL{Loc: origin + "/u/" + handle, LastMod: &at})
	}
	return urls, rows.Err()
}
