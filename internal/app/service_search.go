package app

// 让搜索和 AI 带客，服务第五批 (docs/SERVICE_DESIGN.md §12 第五批,
// docs/BOOKING_DESIGN.md §13): what a store that takes bookings says about
// them where search engines and AI answers read it. The store's page (its
// first screen, its glance and facts, its structured data) says it can be
// booked online, which services at what price, how many people, whether it
// comes to homes or runs classes, and the next free time, looked up now by
// the same code as the booking page (never guessed). Nothing here works out
// money: prices are read as the page lists them.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// svcGlanceTop: the services the glance names
	svcGlanceTop = 3
	// svcNextDays: how far the next free time is looked for
	svcNextDays = 7
)

// svcFacts is what a store that takes bookings says about them.
type svcFacts struct {
	services []*Item // online bookable, on sale, in the page's order
	people   int     // people guests may book online
	word     string  // what the store calls them, in Chinese ("" in other languages)
	home     bool    // comes to homes
	visit    bool    // takes guests at the store
	classes  bool    // has classes on a timetable
	// next is the next free time of the first service booked by the time,
	// "2006-01-02 15:04" in the store's time; "" when none in a week
	next string
}

// bookable says the item is a service guests may book themselves.
func bookable(it *Item) bool {
	return it.Kind == "service" && it.Service != nil && it.Service.OnlineBookable && it.Published && !it.SoldOut
}

// serviceFacts reads what a store says about its bookings; nil when it
// takes none. The next free time is looked up now.
func (a *App) serviceFacts(ctx context.Context, sf *Storefront, lang string) (*svcFacts, error) {
	br := sf.Branch
	if !br.SellsServices() {
		return nil, nil
	}
	f := &svcFacts{home: br.SellsHome(), visit: br.SellsVisit()}
	for i := range sf.Categories {
		for j := range sf.Categories[i].Items {
			if it := &sf.Categories[i].Items[j]; bookable(it) {
				f.services = append(f.services, it)
				if it.Service.BookShape == ShapeClass {
					f.classes = true
				}
			}
		}
	}
	if len(f.services) == 0 {
		return nil, nil
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM service_staff WHERE branch_id=$1 AND active AND online`, br.ID).Scan(&f.people); err != nil {
		return nil, err
	}
	// the store's own word (发型师, 技师) is written in Chinese; other
	// languages say people
	if lang == "zh" || lang == "zh-Hant" {
		f.word = staffWord(br, lang)
	}
	for _, it := range f.services {
		if it.Service.BookShape == ShapeClass {
			continue
		}
		next, err := a.nextFree(ctx, br, it.ID, 0, f.visit)
		if err != nil {
			return nil, err
		}
		f.next = next
		break
	}
	return f, nil
}

// nextFree is the first time a guest may book the service (with the person,
// 0 anyone) in the coming week, "2006-01-02 15:04" in the store's time;
// "" when none. visit: at the store, else at home.
func (a *App) nextFree(ctx context.Context, br *Branch, itemID, staffID int64, visit bool) (string, error) {
	days, err := a.freeTimes(ctx, br, itemID, staffID, "", svcNextDays, visit)
	if err != nil {
		return "", err
	}
	for _, d := range days {
		if len(d.Times) > 0 {
			return d.Day + " " + d.Times[0], nil
		}
	}
	return "", nil
}

// freeTimes are the free times a guest may book the service at (with the
// person, 0 anyone) from the day ("" today) for so many days, as the booking
// page lists them. A service that cannot be booked so (a class, a person who
// does not do it) has none: that is not an error here.
func (a *App) freeTimes(ctx context.Context, br *Branch, itemID, staffID int64, from string, days int, visit bool) ([]SlotDay, error) {
	if from == "" {
		from = time.Now().In(br.location()).Format("2006-01-02")
	}
	where := "visit"
	if !visit {
		where = "home"
	}
	out, err := a.slots(ctx, a.DB, br, SlotsInput{From: from, Days: days, Where: where,
		Lines: []ServiceLineInput{{Guest: 1, ItemID: itemID, StaffID: staffID}}}, true)
	if err != nil {
		if _, ok := err.(*Error); ok {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

// glance are the sentences the store's glance says about its bookings
// (docs/GEO_DESIGN.md §6.2): what can be booked at what price, how many
// people, at home or in classes, the next free time.
func (f *svcFacts) glance(p *page, currency string) []string {
	if f == nil {
		return nil
	}
	sep := p.t("sys.seo.sep")
	var names []string
	for _, it := range f.services[:min(svcGlanceTop, len(f.services))] {
		names = append(names, firstOf(it.NameTr, it.Name)+" "+svcPrice(p, it, currency))
	}
	out := []string{p.t("sys.geo.gl.book", "items", strings.Join(names, sep))}
	if f.people > 0 {
		if f.word != "" {
			out = append(out, p.t("sys.geo.gl.people_as", "n", fmt.Sprint(f.people), "word", f.word))
		} else {
			out = append(out, p.t("sys.geo.gl.people", "n", fmt.Sprint(f.people)))
		}
	}
	if f.home {
		key := "sys.geo.gl.home"
		if !f.visit {
			key = "sys.geo.gl.home_only"
		}
		out = append(out, p.t(key))
	}
	if f.classes {
		out = append(out, p.t("sys.geo.gl.classes"))
	}
	if f.next != "" {
		out = append(out, p.t("sys.geo.gl.next", "when", f.next))
	}
	return out
}

// svcPrice is a service's price as the page lists it: "₱300", "₱300 起".
func svcPrice(p *page, it *Item, currency string) string {
	s := offerMoney(it.Price, currency)
	if svcFrom(it) {
		s += " " + p.t("sys.seo.cm.from")
	}
	return s
}

// svcFrom says a service's price is where it starts, as the store's page
// says it (StoreServices.vue): set so at the store, higher for a senior
// person, or a required choice that costs more.
func svcFrom(it *Item) bool {
	if priceFrom(it) {
		return true
	}
	if it.Service == nil {
		return false
	}
	return it.Service.PriceFrom || slices.ContainsFunc(it.Service.LevelPrices, func(l LevelPrice) bool { return l.Price > it.Price })
}

// svcMinutes is how long a service takes as the page says it.
func svcMinutes(it *Item) int {
	if it.Service == nil {
		return 0
	}
	return it.Service.length()
}

// ldServiceTypes are schema.org's kinds of the service businesses an owner
// picks (docs/BOOKING_DESIGN.md §13): the closest local business kind.
var ldServiceTypes = map[string]string{"hair": "HairSalon", "nails": "NailSalon", "skin": "BeautySalon", "massage": "DaySpa",
	"pet": "LocalBusiness", "photo": "ProfessionalService", "car": "AutoWash", "venue": "EntertainmentBusiness",
	"fitness": "ExerciseGym", "tutor": "LocalBusiness", "domestic": "HomeAndConstructionBusiness",
	"repair": "HomeAndConstructionBusiness", "service": "LocalBusiness"}

// serviceLD adds what a store that takes bookings says to its structured
// data: the services it offers at the page's prices (makesOffer) and where
// to book them (ReserveAction).
func (f *svcFacts) serviceLD(p *page, st map[string]any, bookURL, currency, city string, indexable bool) {
	if f == nil {
		return
	}
	var offers []any
	for _, it := range f.services {
		svc := map[string]any{"@type": "Service", "name": firstOf(it.NameTr, it.Name)}
		if d := oneLine(firstOf(it.DescriptionTr, it.Description)); d != "" {
			svc["description"] = d
		}
		offer := map[string]any{"@type": "Offer", "itemOffered": svc, "price": ldPrice(it.Price, currency), "priceCurrency": currency}
		if svcFrom(it) {
			offer = map[string]any{"@type": "Offer", "itemOffered": svc, "priceCurrency": currency,
				"priceSpecification": map[string]any{"@type": "PriceSpecification", "minPrice": ldPrice(it.Price, currency), "priceCurrency": currency}}
		}
		offers = append(offers, offer)
		if len(offers) >= 100 {
			break
		}
	}
	st["makesOffer"] = offers
	// a store that only comes to homes serves its city rather than its address
	if f.home && !f.visit && city != "" {
		st["areaServed"] = map[string]any{"@type": "City", "name": city}
	}
	if !indexable {
		return
	}
	reserve := map[string]any{"@type": "ReserveAction",
		"target": map[string]any{"@type": "EntryPoint", "urlTemplate": bookURL,
			"actionPlatform": []string{"https://schema.org/DesktopWebPlatform", "https://schema.org/MobileWebPlatform"}},
		"result": map[string]any{"@type": "Reservation", "name": p.t("sys.geo.f.book")}}
	// a store that also takes orders keeps its OrderAction beside
	if order, ok := st["potentialAction"]; ok {
		st["potentialAction"] = []any{order, reserve}
	} else {
		st["potentialAction"] = reserve
	}
}

// bookURLOf is the store's booking page beside its page's address.
func bookURLOf(storeURL string) string { return strings.TrimSuffix(storeURL, "/") + "/book" }

// hasClasses says some of the services are classes.
func hasClasses(items []*Item) bool {
	return slices.ContainsFunc(items, func(it *Item) bool { return it.Service != nil && it.Service.BookShape == ShapeClass })
}
