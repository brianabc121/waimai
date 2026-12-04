package app

// 消息助手查空档 (docs/BOOKING_DESIGN.md §13, docs/SERVICE_DESIGN.md §12
// 第五批): a customer asks a store that takes bookings "明天下午 Ken 有空吗";
// the code looks the free times up the way the booking page does
// (freeTimes, never the model's guess), and the reply offers up to three of
// them with the booking card. The customer books on the booking page; the
// assistant never books, moves or cancels a booking: that goes to the staff.

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// assistTimesMax: the free times a reply offers
	assistTimesMax = 3
	// assistTimesMore: the days looked at after the day asked about, when it is full
	assistTimesMore = 3
	// assistBookServicesMax: the services the store's facts list
	assistBookServicesMax = 20
)

// assistFreeTimes is what the reply's model reads of the free times.
type assistFreeTimes struct {
	ID      string `json:"id"` // t1: the booking card
	Service string `json:"service"`
	Price   string `json:"list_price"`
	Minutes int    `json:"minutes,omitempty"`
	// Guessed: the customer named no service; the times are this one's
	Guessed bool `json:"service_guessed,omitempty"`
	// Class: a class on a timetable; the times are its sessions with places
	Class  bool   `json:"class,omitempty"`
	Person string `json:"person,omitempty"` // the person asked for; "" anyone
	// NoPerson: a name the customer asked for that is not one of the
	// store's people taking bookings; the times are anyone's
	NoPerson string `json:"person_not_found,omitempty"`
	// NotTheirs: the person asked for does not do the service; anyone's times
	NotTheirs bool   `json:"person_does_not_do_it,omitempty"`
	Today     string `json:"store_today"` // "2026-12-04 Fri"
	Day       string `json:"day_asked,omitempty"`
	Part      string `json:"day_part,omitempty"`
	// Times are at most three, "2026-12-05 14:00" in the store's time;
	// none: no free time then
	Times []string `json:"times"`
	// Later: none on the day asked; these are the next days'
	Later bool `json:"times_on_later_days,omitempty"`
	// Home: the store comes to homes only: the booking page asks the address
	// and checks the person can come there
	Home bool `json:"at_home,omitempty"`

	item, staff int64
	from        string // the day the card's times start from
}

// assistBookFacts is what the store's facts say of its bookings.
type assistBookFacts struct {
	Services []assistBookService `json:"services"`
	People   []string            `json:"people,omitempty"`
	Visit    bool                `json:"at_the_store"`
	Home     bool                `json:"comes_to_homes"`
}

type assistBookService struct {
	Name    string `json:"name"`
	Price   string `json:"list_price"`
	Minutes int    `json:"minutes,omitempty"`
	Class   bool   `json:"class,omitempty"`
}

// timeWords: the customer asks when they can come or whether someone is free.
var timeWords = []string{"有空", "空档", "空位", "有位", "几点可以", "什么时候可以", "能约", "可以约", "约得到", "预约", "排队吗", "有没有时间",
	"available", "free time", "any time", "slot", "appointment", "book a", "booking", "when can i",
	"ว่าง", "จอง", "còn trống", "đặt lịch", "disponible", "rendez-vous", "cita", "hueco", "свобод", "запис", "空き", "予約"}

func asksTimes(text string) bool { return containsAny(strings.ToLower(text), timeWords) }

// dayWords are the days a customer names, in days from today.
var dayWords = []struct {
	words []string
	in    int
}{
	{[]string{"大后天"}, 3},
	{[]string{"后天", "day after tomorrow"}, 2},
	{[]string{"明天", "明日", "tomorrow", "พรุ่งนี้", "ngày mai", "mañana", "demain", "завтра"}, 1},
	{[]string{"今天", "今日", "today", "tonight", "วันนี้", "hôm nay", "hoy", "aujourd'hui", "сегодня"}, 0},
}

// partWords are the parts of a day.
var partWords = []struct {
	words []string
	part  string
}{
	{[]string{"上午", "早上", "早晨", "morning", "ตอนเช้า", "buổi sáng", "matin", "утр", "午前"}, "morning"},
	{[]string{"中午", "下午", "afternoon", "ตอนบ่าย", "buổi chiều", "après-midi", "tarde", "днём", "午後"}, "afternoon"},
	{[]string{"晚上", "傍晚", "evening", "tonight", "ตอนเย็น", "buổi tối", "soir", "noche", "вечер", "夜"}, "evening"},
}

// inPart says a time "15:04" is in the part of the day.
func inPart(hm, part string) bool {
	switch part {
	case "morning":
		return hm < "12:00"
	case "afternoon":
		return hm >= "12:00" && hm < "18:00"
	case "evening":
		return hm >= "18:00"
	}
	return true
}

// spread picks n times out of a day's, from the first to the last.
func spread(times []string, n int) []string {
	if len(times) <= n {
		return times
	}
	out := []string{}
	for i := range n {
		out = append(out, times[i*(len(times)-1)/(n-1)])
	}
	return out
}

// assistBookFactsOf lists what the store takes bookings for, for its facts.
func (a *App) assistBookFactsOf(ctx context.Context, b *Branch) (*assistBookFacts, []*Item, []bookPerson, error) {
	if !b.SellsServices() {
		return nil, nil, nil, nil
	}
	items, err := loadItems(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, nil, nil, err
	}
	items = slices.DeleteFunc(items, func(it *Item) bool { return !bookable(it) })
	if len(items) == 0 {
		return nil, nil, nil, nil
	}
	people, err := bookPeople(ctx, a.DB, b.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	f := &assistBookFacts{Services: []assistBookService{}, Visit: b.SellsVisit(), Home: b.SellsHome()}
	for _, it := range items[:min(len(items), assistBookServicesMax)] {
		f.Services = append(f.Services, assistBookService{Name: it.Name, Price: assistSvcPrice(it, b.Currency), Minutes: svcMinutes(it),
			Class: it.Service.BookShape == ShapeClass})
	}
	for _, p := range people {
		f.People = append(f.People, p.name)
	}
	return f, items, people, nil
}

// assistSvcPrice is a service's list price as the store's page shows it,
// "from" where it may grow (svcFrom).
func assistSvcPrice(it *Item, currency string) string {
	s := offerMoney(it.Price, currency)
	if svcFrom(it) {
		s += " (from)"
	}
	return s
}

type bookPerson struct {
	id   int64
	name string
}

// bookPeople are the store's people guests may book online.
func bookPeople(ctx context.Context, q Querier, branchID int64) ([]bookPerson, error) {
	out := []bookPerson{}
	err := rowsEach(ctx, q, `SELECT id, name FROM service_staff WHERE branch_id=$1 AND active AND online ORDER BY sort, id`,
		[]any{branchID}, func(r pgx.Rows) error {
			var p bookPerson
			if err := r.Scan(&p.id, &p.name); err != nil {
				return err
			}
			out = append(out, p)
			return nil
		})
	return out, err
}

// assistTimes looks the free times up when the customer asks for them: the
// service, the person and the day the sorting model named (or the
// customer's words name), anyone and today when they name none.
func (a *App) assistTimes(ctx context.Context, w *assistWorld, r *assistRoute, routed bool) error {
	w.times = nil
	if w.c.Kind != "store" || w.branch == nil || w.bookItems == nil {
		return nil
	}
	l := w.lastCustomer()
	if l == nil {
		return nil
	}
	if !(routed && r.FreeTimes) && !asksTimes(l.Text) {
		return nil
	}
	b := w.branch
	text := strings.ToLower(w.customerText())
	loc := b.location()
	now := time.Now().In(loc)
	today := now.Format("2006-01-02")
	t := &assistFreeTimes{ID: "t1", Today: now.Format("2006-01-02 Mon"), Times: []string{}, Home: !b.SellsVisit()}

	// the person: as the sorting model wrote the name, else a name in the words
	var person *bookPerson
	if name := strings.TrimSpace(r.Person); name != "" {
		if i := slices.IndexFunc(w.bookPeople, func(p bookPerson) bool { return strings.EqualFold(p.name, name) }); i >= 0 {
			person = &w.bookPeople[i]
		} else if i := slices.IndexFunc(w.bookPeople, func(p bookPerson) bool { return namedIn(strings.ToLower(name), p.name) }); i >= 0 {
			person = &w.bookPeople[i]
		} else {
			t.NoPerson = cutText(name, 40)
		}
	}
	if person == nil && t.NoPerson == "" {
		if i := slices.IndexFunc(w.bookPeople, func(p bookPerson) bool { return namedIn(text, p.name) }); i >= 0 {
			person = &w.bookPeople[i]
		}
	}
	does := func(it *Item) bool {
		return person == nil || len(it.Service.StaffIDs) == 0 || slices.Contains(it.Service.StaffIDs, person.id)
	}

	// the service: one named, else the first the person does
	var svc *Item
	for _, name := range r.Services {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if i := slices.IndexFunc(w.bookItems, func(it *Item) bool {
			n := strings.ToLower(it.Name)
			return n == name || strings.Contains(n, name) || strings.Contains(name, n)
		}); i >= 0 {
			svc = w.bookItems[i]
			break
		}
	}
	if svc == nil {
		// the longest name in the customer's words ("染发" before "发")
		for _, it := range w.bookItems {
			if namedIn(text, it.Name) && (svc == nil || utf8.RuneCountInString(it.Name) > utf8.RuneCountInString(svc.Name)) {
				svc = it
			}
		}
	}
	if svc == nil {
		t.Guessed = true
		for _, it := range w.bookItems {
			if it.Service.BookShape != ShapeClass && does(it) {
				svc = it
				break
			}
		}
		if svc == nil {
			svc = w.bookItems[0]
		}
	}
	if person != nil && !does(svc) {
		t.NotTheirs, person = true, nil
	}
	t.Service, t.Price, t.Minutes, t.item = svc.Name, assistSvcPrice(svc, b.Currency), svcMinutes(svc), svc.ID
	t.Class = svc.Service.BookShape == ShapeClass
	if person != nil {
		t.Person, t.staff = person.name, person.id
	}

	// the day: the one the sorting model worked out, else one the words name
	day := ""
	if d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(r.Day), loc); err == nil && d.Format("2006-01-02") >= today {
		day = d.Format("2006-01-02")
	}
	if day == "" {
		for _, dw := range dayWords {
			if containsAny(text, dw.words) {
				day = now.AddDate(0, 0, dw.in).Format("2006-01-02")
				break
			}
		}
	}
	part := r.DayPart
	if part != "morning" && part != "afternoon" && part != "evening" {
		part = ""
		for _, pw := range partWords {
			if containsAny(text, pw.words) {
				part = pw.part
				break
			}
		}
	}
	t.Day, t.Part = day, part

	// look: the day asked about, then the next days; or the coming week
	from, days := day, assistTimesMore
	if day == "" {
		from, days = today, svcNextDays
	} else {
		days = 1
	}
	list, err := a.assistFree(ctx, w, t, from, days, part)
	if err != nil {
		return err
	}
	if len(list) == 0 && day != "" {
		next, _ := time.ParseInLocation("2006-01-02", day, loc)
		if list, err = a.assistFree(ctx, w, t, next.AddDate(0, 0, 1).Format("2006-01-02"), assistTimesMore, part); err != nil {
			return err
		}
		t.Later = len(list) > 0
	}
	t.Times = list
	// the card's times start where the reply's do
	t.from = firstOf(day, today)
	if len(list) > 0 {
		t.from = list[0]
	}
	w.times = t
	return nil
}

// assistFree are up to three free times from the day for so many days, in
// the part of the day: spread over the first day that has any, the next
// days' after when it has fewer.
func (a *App) assistFree(ctx context.Context, w *assistWorld, t *assistFreeTimes, from string, days int, part string) ([]string, error) {
	type dayTimes struct {
		day   string
		times []string
	}
	var all []dayTimes
	if t.Class {
		sd, err := a.classDays(ctx, w.branch, t.item, t.staff, from, days)
		if err != nil {
			if _, ok := err.(*Error); ok {
				return nil, nil
			}
			return nil, err
		}
		for _, d := range sd {
			all = append(all, dayTimes{day: d.Day, times: d.Times})
		}
	} else {
		sd, err := a.freeTimes(ctx, w.branch, t.item, t.staff, from, days, !t.Home)
		if err != nil {
			return nil, err
		}
		for _, d := range sd {
			all = append(all, dayTimes{day: d.Day, times: d.Times})
		}
	}
	out := []string{}
	for _, d := range all {
		in := slices.DeleteFunc(slices.Clone(d.times), func(hm string) bool { return !inPart(hm, part) })
		if len(out) == 0 {
			in = spread(in, assistTimesMax)
		}
		for _, hm := range in {
			if len(out) < assistTimesMax {
				out = append(out, d.day+" "+hm)
			}
		}
		if len(out) >= assistTimesMax {
			break
		}
	}
	return out, nil
}

// namedIn says a name is in the (lower-case) text: whole for a short one.
func namedIn(text, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if utf8.RuneCountInString(name) < 2 {
		return false
	}
	return strings.Contains(text, name)
}

// card is the booking card of the free times: the service with the person
// asked for, its times from the day they start on.
func (t *assistFreeTimes) card(slug string) assistCard {
	return assistCard{K: "svc", ID: t.item, Name: t.Service, Price: t.Price, Go: "book", Slug: slug, B: t.staff, D: t.from,
		ref: CardRef{K: "svc", ID: t.item, B: t.staff, D: t.from}}
}
