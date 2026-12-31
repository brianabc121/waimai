package app

// 活动召集 for search engines (docs/MEETUP_DESIGN.md §11, HZ67, HZ68,
// §20.5): a meetup's page with its first screen and schema.org Event, the
// meetups to come in a city, and their sitemap. Only meetups for everyone,
// without the host's yes, at a public place or a store are given to search
// engines; the others still get a first screen (a link shared in a chat
// shows its title) but say noindex.

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	meetupPagePath = regexp.MustCompile(`^/events/([A-Za-z0-9]{8})/?$`)
	eventsPath     = regexp.MustCompile(`^/events(/([a-z]{2})/([a-z0-9-]+))?/?$`)
)

// meetupSEOSQL: a meetup (m, its post p) search engines are given (HZ67,
// HZ68): for everyone, without the host's yes, at a public place or a
// store; its post out and not kept out of the plaza; a customer host who
// lets search engines show what they post, a store host whose page is
// listed (as postSEOSQL); not in a city whose plaza is kept out (SEO §13.2),
// nor a country with meetups off (HZ62); to come, or over within
// meetupSEODays.
var meetupSEOSQL = `m.audience = 'public' AND NOT m.approve AND m.place_kind <> 'private' AND m.status <> 'removed'
	AND p.status = 'published' AND NOT p.held AND p.plaza <> 'out'
	AND m.ends_at > now() - interval '` + strconv.Itoa(meetupSEODays) + ` days'
	AND (m.host_kind = 'customer' AND ` + writerOKSQL(false, "m.customer_id") + `
		OR m.host_kind = 'brand' AND EXISTS (SELECT 1 FROM brands hbr JOIN branches hb ON hb.id = hbr.branch_id AND hb.deleted_at IS NULL
			JOIN merchants hm ON hm.id = hb.merchant_id AND hm.deleted_at IS NULL
			WHERE hbr.id = m.brand_id AND hbr.status = 'active' AND hm.status <> 'suspended' AND (hb.opened_at IS NOT NULL OR 'hire' = ANY (hb.service_modes) OR 'homes' = ANY (hb.service_modes))))
	AND NOT EXISTS (SELECT 1 FROM plazas pz WHERE pz.id = m.plaza_id AND pz.seo_plaza_off)
	AND coalesce((SELECT pc.meetup_mode FROM plaza_countries pc WHERE pc.country_code = m.country_code), 'open') <> 'off'`

// meetupSEODays: a meetup over is given to search engines so many days
// more, as long as the channel's 往期 shows it
const meetupSEODays = 90

// meetupSEOSoon: the meetups to come a city page lists
const meetupSEOSoon = 30

func meetupLoc(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		return loc
	}
	return time.UTC
}

// meetupWhenLine is when a meetup is in its own clock: "2026-12-26 14:00–16:00",
// the end with its day when it ends on another.
func meetupWhenLine(starts, ends time.Time, tz string) string {
	loc := meetupLoc(tz)
	s, e := starts.In(loc), ends.In(loc)
	if s.Format("2006-01-02") == e.Format("2006-01-02") {
		return s.Format("2006-01-02 15:04") + "–" + e.Format("15:04")
	}
	return s.Format("2006-01-02 15:04") + " – " + e.Format("2006-01-02 15:04")
}

// feeNumber is the first amount in a fee's words ("每人 ₱1,200" → "1200"),
// for an Offer's price; false when there is none.
var feeNumberRe = regexp.MustCompile(`[0-9][0-9,]*(\.[0-9]+)?`)

func feeNumber(s string) (string, bool) {
	m := feeNumberRe.FindString(s)
	if m == "" {
		return "", false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", ""), 64)
	if err != nil || v <= 0 {
		return "", false
	}
	return strconv.FormatFloat(v, 'f', -1, 64), true
}

// meetupCity is the city of the plaza a meetup is in, when it has a page.
func (p *page) meetupCity(country string, plazaID int64) (*seoCity, error) {
	if plazaID == 0 {
		return nil, nil
	}
	all, err := p.a.seoCities(p.ctx, country)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		if c.ID == plazaID {
			return c, nil
		}
	}
	return nil, nil
}

// meetupHere is where a meetup is, as its page says it: a private place
// only by its area (HZ58).
func (p *page) meetupHere(m *meetupRow, store string) string {
	switch m.PlaceKind {
	case "private":
		return p.t("sys.seo.hz.area", "area", m.Area)
	case "store":
		return strings.Join(nonEmpty(firstOf(store, m.PlaceName), m.Area), " · ")
	}
	return strings.Join(nonEmpty(m.PlaceName, m.PlaceLine, m.Area), " · ")
}

// meetupFee is a meetup's fee in words: 免费, AA 制 · 约 250…
func (p *page) meetupFee(m *meetupRow) string {
	return strings.Join(nonEmpty(p.t("sys.seo.hz.fee."+m.FeeKind), m.FeeText), " · ")
}

// meetupItem is a meetup in a list of a page.
func (p *page) meetupItem(m *meetupRow) fsPlaceItem {
	loc := meetupLoc(m.TZ)
	where := m.Area
	if m.PlaceKind != "private" {
		where = firstOf(m.PlaceName, m.Area)
	}
	item := fsPlaceItem{Name: m.Title, Href: p.local("/events/" + m.Code),
		Line: strings.Join(nonEmpty(m.StartsAt.In(loc).Format("2006-01-02 15:04"), where, p.t("sys.seo.hz.cat."+m.Category)), " · ")}
	if len(m.Photos) > 0 {
		item.Img, item.W = p.abs(m.Photos[0].URL), "(min-width: 1024px) 300px, 130px"
	}
	return item
}

// seoMeetups are the meetups to come search engines are given, soonest
// first; more narrows them (with args from $1).
func (a *App) seoMeetups(ctx context.Context, more string, n int, args ...any) ([]*meetupRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+meetupCols+meetupFrom+` WHERE `+meetupSEOSQL+`
		AND m.status IN ('open', 'on') AND m.ends_at > now()`+more+` ORDER BY m.starts_at, m.id LIMIT `+strconv.Itoa(n), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanMeetup)
}

// eventCities counts the meetups to come search engines are given in each
// city of the plaza.
func (a *App) eventCities(ctx context.Context) (map[int64]int, error) {
	rows, err := a.DB.Query(ctx, `SELECT m.plaza_id, count(*)`+meetupFrom+` WHERE `+meetupSEOSQL+`
		AND m.status IN ('open', 'on') AND m.ends_at > now() AND m.plaza_id IS NOT NULL GROUP BY m.plaza_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// eventsListed are the cities whose page of meetups search engines are
// given (HZ68): the plaza's cities customers see, not kept out, with a
// meetup to come.
func (a *App) eventsListed(ctx context.Context) ([]*seoCity, error) {
	rules, err := a.seoRules(ctx)
	if err != nil || !rules.IndexPlaza {
		return nil, err
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	n, err := a.eventCities(ctx)
	if err != nil {
		return nil, err
	}
	all, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []*seoCity
	for _, c := range all {
		if shown[c.ID] && n[c.ID] > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// meetup is a meetup's page (HZ67): its first screen for everyone who may
// see it; schema.org Event, and listed, only when search engines are given it.
func (p *page) meetup(code string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return p.toMall(), nil
	}
	if up := strings.ToUpper(code); up != code {
		return redirect(p.local("/events/"+up) + p.query()), nil
	}
	var id int64
	var closed, listed bool
	var was []time.Time
	err := a.DB.QueryRow(ctx, `SELECT m.id, m.was_starts,
			coalesce((SELECT c.closed_at IS NOT NULL FROM customers c WHERE c.id = m.customer_id), false),
			EXISTS (SELECT 1 FROM posts p WHERE p.id = m.post_id AND `+meetupSEOSQL+`)
		FROM meetups m WHERE m.code=$1`, code).Scan(&id, &was, &closed, &listed)
	switch {
	case isNoRows(err):
		return gonePage(http.StatusNotFound), nil
	case err != nil:
		return nil, err
	}
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	switch {
	case m.Status == "removed" || m.PostStatus == "removed" || m.PostStatus == "deleted" || closed:
		return gonePage(http.StatusGone), nil
	case m.Audience == "groups" || m.PostStatus != "published":
		// only for its groups, or being checked, hidden after reports: not shown here
		return gonePage(http.StatusOK), nil
	}
	pg, err := a.meetupPage(ctx, CardViewer{Kind: "customer"}, m, code, p.lang, nil)
	if err == errMeetupNotFound || err == errMeetupGroups {
		return gonePage(http.StatusOK), nil
	}
	if err != nil {
		return nil, err
	}
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	lang := m.Lang
	if !IsLang(lang) {
		lang = ""
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/events/"+m.Code, lang), Lang: p.lang, Kind: "plaza"}
	if !rules.IndexPlaza || !listed {
		h.Robots = robotsNoIndex
	}
	city, err := p.meetupCity(m.Country, m.PlazaID)
	if err != nil {
		return nil, err
	}
	brand := p.t("sys.seo.brand")
	// the store it is at, and the store hosting it, with their pages
	var store, storeHref, storeHome string
	if pg.Store != nil {
		store = pg.Store.Name
		if pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, pg.Store.BrandID)); err == nil && pb.indexable() {
			storeHome = a.home(pb, p.reqOrigin)
			storeHref = langURL(storeHome, p.urlLang)
		} else if err != nil && err != ErrNotFound {
			return nil, err
		}
	}
	host := fsLink{Text: p.t("sys.seo.hz.host", "name", pg.Host.Name)}
	org := map[string]any{"@type": "Person", "name": pg.Host.Name}
	if m.HostKind == "brand" {
		org["@type"] = "Organization"
		if pg.Host.Slug != "" {
			if pb, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.slug=$1`, pg.Host.Slug)); err == nil && pb.indexable() {
				home := a.home(pb, p.reqOrigin)
				host.Href, org["url"] = langURL(home, p.urlLang), home
			} else if err != nil && err != ErrNotFound {
				return nil, err
			}
		}
	} else if pg.Host.Handle != "" {
		host.Href = p.local("/u/" + pg.Host.Handle)
		ok, err := a.personListed(ctx, pg.Host.Handle)
		if err != nil {
			return nil, err
		}
		if ok {
			org["url"] = mall + "/u/" + pg.Host.Handle
		}
	}

	when := meetupWhenLine(m.StartsAt, m.EndsAt, m.TZ)
	here := p.meetupHere(m, store)
	cat := p.t("sys.seo.hz.cat." + m.Category)
	h.Title = strings.Join(nonEmpty(m.Title, m.StartsAt.In(meetupLoc(m.TZ)).Format("2006-01-02"), firstOf(cityName(city, p.lang), m.Area)), " · ") + " - " + brand
	h.Description = seoClip(strings.Join(nonEmpty(when, here, oneLine(m.Intro)), " · "), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical

	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: p.t("sys.seo.hz.title"), Href: p.local("/events")}}
	if city != nil {
		crumbs = append(crumbs, fsLink{Text: city.nameIn(p.lang), Href: p.local(cityPath("events", city.Country, city.Slug, ""))})
	}
	people := p.t("sys.seo.hz.people", "n", strconv.Itoa(m.Going), "max", strconv.Itoa(m.MaxPeople))
	v := fsListing{Crumbs: crumbs, H1: m.Title, Price: when, Body: m.Intro, Seller: host,
		Facts: []fsFact{{Label: p.t("sys.seo.hz.f.where"), Text: here}, {Label: p.t("sys.seo.hz.f.kind"), Text: cat},
			{Label: p.t("sys.seo.hz.f.fee"), Text: p.meetupFee(m)}, {Label: p.t("sys.seo.hz.f.people"), Text: people}}}
	switch pg.Phase {
	case "cancelled":
		v.Notice = p.t("sys.seo.hz.cancelled")
	case "done":
		v.Notice = p.t("sys.seo.hz.done")
	default:
		if len(was) > 0 {
			v.Notice = p.t("sys.seo.hz.moved", "was", meetupWhenLine(was[len(was)-1], was[len(was)-1].Add(m.EndsAt.Sub(m.StartsAt)), m.TZ))
		}
	}
	for _, ph := range m.Photos {
		if len(v.Pics) == 6 {
			break
		}
		v.Pics = append(v.Pics, p.abs(ph.URL))
	}
	if len(v.Pics) > 0 {
		h.OGImage = v.Pics[0]
	} else if m.HostKind == "brand" && pg.Host.Logo != "" {
		h.OGImage = p.abs(pg.Host.Logo)
	}
	// more to come nearby: in its city, given to search engines too
	if m.PlazaID != 0 && rules.IndexPlaza {
		more, err := a.seoMeetups(ctx, ` AND m.plaza_id = $1 AND m.id <> $2`, 6, m.PlazaID, m.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range more {
			v.Similar = append(v.Similar, p.meetupItem(x))
		}
		if len(v.Similar) > 0 {
			v.SimilarLabel = p.t("sys.seo.hz.more")
		}
	}
	if m.PlaceKind == "store" && storeHref != "" {
		// a link of our own, to the store's page
		v.Facts[0].Href = template.URL(storeHref)
	}
	h.Body = render(fsListingTpl, v)
	if h.Robots != "" {
		return h, nil
	}

	// schema.org Event (HZ67)
	loc := meetupLoc(m.TZ)
	status := "EventScheduled"
	switch {
	case m.Status == "cancelled":
		status = "EventCancelled"
	case len(was) > 0:
		status = "EventRescheduled"
	}
	address := map[string]any{"@type": "PostalAddress", "streetAddress": firstOf(m.PlaceLine, m.PlaceName, store), "addressCountry": m.Country}
	if l := firstOf(cityName(city, p.lang), m.Area); l != "" {
		address["addressLocality"] = l
	}
	place := map[string]any{"@type": "Place", "name": firstOf(m.PlaceName, store), "address": address,
		"geo": map[string]any{"@type": "GeoCoordinates", "latitude": m.Lat, "longitude": m.Lng}}
	if m.PlaceKind == "store" && storeHome != "" {
		place["url"] = storeHome
	}
	ev := map[string]any{"@type": "Event", "name": m.Title, "url": h.Canonical,
		"startDate": m.StartsAt.In(loc).Format(time.RFC3339), "endDate": m.EndsAt.In(loc).Format(time.RFC3339),
		"eventStatus": "https://schema.org/" + status, "eventAttendanceMode": "https://schema.org/OfflineEventAttendanceMode",
		"location": place, "organizer": org, "maximumAttendeeCapacity": m.MaxPeople}
	if status == "EventRescheduled" {
		var before []string
		for _, w := range was {
			before = append(before, w.In(loc).Format(time.RFC3339))
		}
		ev["previousStartDate"] = before
	}
	if s := oneLine(m.Intro); s != "" {
		ev["description"] = ellipsis(s, 500)
	}
	var images []string
	for _, ph := range m.Photos {
		images = append(images, p.abs(ph.URL))
	}
	if len(images) > 0 {
		ev["image"] = images
	}
	if pg.Phase == "signing" || pg.Phase == "full" || pg.Phase == "closed" {
		ev["remainingAttendeeCapacity"] = max(0, m.MaxPeople-m.Going)
	}
	// what it costs: 免费 0, 到场付 its amount when its words give one; AA none
	price, priced := "", false
	switch m.FeeKind {
	case "free":
		price, priced = "0", true
	case "pay":
		price, priced = feeNumber(m.FeeText)
	}
	if priced {
		avail := "InStock"
		switch pg.Phase {
		case "full":
			avail = "SoldOut"
		case "closed", "started", "done", "cancelled":
			avail = "Discontinued"
		}
		offer := map[string]any{"@type": "Offer", "price": price, "url": h.Canonical, "availability": "https://schema.org/" + avail,
			"validFrom": m.CreatedAt.In(loc).Format(time.RFC3339)}
		if cur := CurrencyOf(m.Country); cur != "" {
			offer["priceCurrency"] = cur
		}
		ev["offers"] = offer
	}
	var ld []fsLink
	for _, x := range crumbs {
		ld = append(ld, fsLink{Text: x.Text, Href: mall + p.unlocal(x.Href)})
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	h.JSONLD = map[string]any{"@context": "https://schema.org", "@graph": []any{ev, bc}}
	return h, nil
}

func cityName(c *seoCity, lang string) string {
	if c == nil {
		return ""
	}
	return c.nameIn(lang)
}

// events is the channel's page for search engines (HZ68): with no city,
// the cities with meetups to come and the soonest of all; a city's, the
// meetups to come in its circle.
func (p *page) events(cc, slug string) (*PageHead, error) {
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
	title := p.t("sys.seo.hz.title")
	crumbs := []fsLink{{Text: p.t("sys.seo.pz.title"), Href: p.local("/plaza")}, {Text: title, Href: p.local("/events")}}
	listed, err := a.eventsListed(ctx)
	if err != nil {
		return nil, err
	}
	if cc == "" {
		h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+"/events", p.urlLang), Lang: p.lang, Kind: "plaza"}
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
			h.Alternates = alternates(mall+"/events", langs)
		}
		h.Title, h.Description = title+" - "+brand, seoClip(p.t("sys.seo.hz.desc"), p.lang)
		h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
		v := fsPlace{Everywhere: true, Crumbs: crumbs[:1], H1: title, Intro: h.Description, CitiesLabel: p.t("sys.seo.by_city")}
		for _, c := range listed {
			v.Cities = append(v.Cities, fsLink{Text: c.nameIn(p.lang), Href: p.local(cityPath("events", c.Country, c.Slug, ""))})
		}
		if rules.IndexPlaza {
			list, err := a.seoMeetups(ctx, "", meetupSEOSoon)
			if err != nil {
				return nil, err
			}
			for _, m := range list {
				v.Items = append(v.Items, p.meetupItem(m))
			}
		}
		if len(v.Items) == 0 {
			v.None = p.t("sys.seo.hz.none")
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
		return redirect(p.local(cityPath("events", cc, moved, "")) + p.query()), nil
	}
	shown, err := a.shownPlazas(ctx)
	if err != nil {
		return nil, err
	}
	path := cityPath("events", cc, city.Slug, "")
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang, Kind: "plaza"}
	name := city.nameIn(p.lang)
	h1 := p.t("sys.seo.hz.city_h1", "city", name)
	h.Title, h.Description = h1+" - "+brand, seoClip(p.t("sys.seo.hz.city_intro", "city", name), p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	crumbs = append(crumbs, fsLink{Text: name, Href: p.local(path)})
	v := fsPlace{Crumbs: crumbs, H1: h1, Intro: h.Description, CitiesLabel: p.t("sys.seo.cities_in", "country", countryName(cc, p.lang))}
	for _, x := range listed {
		if x.ID != city.ID && strings.EqualFold(x.Country, cc) {
			v.Cities = append(v.Cities, fsLink{Text: x.nameIn(p.lang), Href: p.local(cityPath("events", x.Country, x.Slug, ""))})
		}
	}
	var items []any
	if rules.IndexPlaza && shown[city.ID] {
		// those in the city's circle, as the channel shows them (PLAZA_RADIUS §10); with no middle yet, its own
		circle, err := circleOf(ctx, a.DB, city.ID)
		if err != nil {
			return nil, err
		}
		var list []*meetupRow
		if circle != nil {
			w, args := circle.circleWhere("m.lat", "m.lng", 2)
			list, err = a.seoMeetups(ctx, ` AND m.country_code = $1`+w, meetupSEOSoon, append([]any{circle.Country}, args...)...)
		} else {
			list, err = a.seoMeetups(ctx, ` AND m.plaza_id = $1`, meetupSEOSoon, city.ID)
		}
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			it := p.meetupItem(m)
			v.Items = append(v.Items, it)
			items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "url": mall + "/events/" + m.Code, "name": m.Title})
		}
	}
	langs := indexLangs([]string{city.Country}, nil)
	switch {
	case !rules.IndexPlaza || !shown[city.ID] || len(items) == 0:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if p.self()+p.query() == h.Canonical {
		h.Alternates = alternates(mall+path, langs)
	}
	if len(v.Items) == 0 {
		v.None = p.t("sys.seo.hz.none")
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

// eventURLs are the channel, its cities with meetups to come and the
// meetups search engines are given (HZ68).
func (a *App) eventURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil || !rules.IndexPlaza {
		return nil, err
	}
	listed, err := a.eventsListed(ctx)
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
		u := origin + "/events"
		urls = append(urls, smURL{Loc: u, Alts: alternates(u, indexLangs(cs, nil))})
		for _, c := range listed {
			u := origin + cityPath("events", c.Country, c.Slug, "")
			urls = append(urls, smURL{Loc: u, Alts: alternates(u, indexLangs([]string{c.Country}, nil))})
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT m.code, m.lang, m.updated_at`+meetupFrom+` WHERE `+meetupSEOSQL+`
		ORDER BY m.starts_at DESC, m.id DESC LIMIT 40000`)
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
		urls = append(urls, smURL{Loc: langURL(fmt.Sprintf("%s/events/%s", origin, code), lang), LastMod: &at})
	}
	return urls, rows.Err()
}
