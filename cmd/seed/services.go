package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Two stores that sell services (docs/BOOKING_DESIGN.md, docs/SERVICE_DESIGN.md):
// a hair salon whose stylists are priced by level and asked for by name, and
// a foot spa with rooms and beds, made from the industry's examples, that
// takes walk-ins in the queue and asks its guests the health questions. Each
// has a person who signs in to the work app ("my day") and a booking tomorrow.
// And a billiard hall whose tables are charged by the time (§5.10), one of
// them open now with drinks on it; and a cleaning service that only comes to
// homes (§5.9), with a visit later today. And a yoga studio with a weekly
// timetable of classes (§5.11), one of them tomorrow with seats taken.
func seedServiceStores(ctx context.Context, a *app.App) {
	seedSalon(ctx, a)
	seedSpa(ctx, a)
	seedPool(ctx, a)
	seedClean(ctx, a)
	seedYoga(ctx, a)
}

// serviceStore opens a store that only takes bookings; false when it is there already.
func serviceStore(ctx context.Context, a *app.App, slug, name, nameEn, owner, kind, address string, lat, lng float64) (int64, bool) {
	m, err := a.CreateMerchant(ctx, app.NewMerchant{
		MerchantName: name, BranchName: name, BranchNameEn: nameEn, Slug: slug,
		Timezone: "Asia/Manila", Currency: "PHP",
		Owner: app.NewUser{Username: owner, Password: demoPassword, DisplayName: "店长 " + owner},
	})
	var ae *app.Error
	if errors.As(err, &ae) && (ae.Code == "SLUG_TAKEN" || ae.Code == "USERNAME_TAKEN") {
		log.Printf("store %s already exists, skipping", slug)
		return 0, false
	}
	must(err)
	bid := m.BranchID
	_, err = a.SaveSettings(ctx, bid, app.SettingsInput{
		Name: name, NameEn: nameEn, Address: address, Phone: "+63 2 8765 4321",
		TaxRateBP: 1200, TaxInclusive: true, AcceptTimeoutMinutes: 10,
		OpenTime: "10:00", CloseTime: "21:00",
		Intro: strp(name + "，可以在线预约，到店付款。"),
	})
	must(err)
	_, err = a.SaveLocation(ctx, bid, app.LocationInput{Lat: lat, Lng: lng, Address: address,
		Region: &app.Region{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Makati"}})
	must(err)
	_, err = a.SaveModes(ctx, bid, []string{"visit"}, app.Actor{Type: "system"})
	must(err)
	must(a.SetServiceIndustry(ctx, bid, kind))
	return bid, true
}

// tomorrowAt is hh:mm tomorrow in Manila.
func tomorrowAt(hh, mm int) time.Time {
	loc, err := time.LoadLocation("Asia/Manila")
	must(err)
	y, m, d := time.Now().In(loc).AddDate(0, 0, 1).Date()
	return time.Date(y, m, d, hh, mm, 0, 0, loc)
}

func seedSalon(ctx context.Context, a *app.App) {
	bid, ok := serviceStore(ctx, a, "salon", "BGC 发型屋", "BGC Hair Studio", "owner10", "hair",
		"5th Ave, BGC, Taguig", 14.5509, 121.0503)
	if !ok {
		return
	}
	sys := app.Actor{Type: "system"}
	levels, err := a.SaveStaffLevels(ctx, bid, []app.StaffLevel{{Name: "设计师", NameEn: "Stylist"},
		{Name: "首席", NameEn: "Senior stylist"}, {Name: "总监", NameEn: "Director"}}, sys)
	must(err)
	lv := map[string]int64{}
	for _, l := range levels {
		lv[l.Name] = l.ID
	}
	// Amy signs in to the work app and sees her own day there
	amyUser, err := a.CreateStaff(ctx, bid, app.NewUser{Username: "stylist1", Password: demoPassword, DisplayName: "发型师 Amy", Role: "staff"})
	must(err)
	person := func(name, level, gender string, user *int64, tags ...string) int64 {
		l := lv[level]
		id, err := a.SaveServiceStaff(ctx, bid, 0, app.ServiceStaffInput{UserID: user, Name: name, LevelID: &l, Gender: gender,
			Online: true, Tags: tags}, sys)
		must(err)
		return id
	}
	amy := person("Amy", "总监", "f", &amyUser, "短发", "染发")
	person("Ben", "首席", "m", nil, "男士")
	person("Cici", "设计师", "f", nil)

	cat, err := a.SaveCategory(ctx, bid, 0, app.CategoryInput{Name: "服务项目", NameEn: "Services"})
	must(err)
	service := func(name, en string, price int64, spec app.ServiceSpec, levelPrices map[string]int64) int64 {
		for l, p := range levelPrices {
			spec.LevelPrices = append(spec.LevelPrices, app.LevelPrice{LevelID: lv[l], Price: p})
		}
		spec.OnlineBookable, spec.StaffNeed = true, 1
		id, err := a.SaveItem(ctx, bid, 0, app.ItemInput{CategoryID: cat, Name: name, NameEn: en, Price: price, Published: true, Service: &spec})
		must(err)
		return id
	}
	cut := service("男士剪发", "Men's haircut", 30000, app.ServiceSpec{DurDo: 45, Buffer: 5},
		map[string]int64{"首席": 40000, "总监": 50000})
	service("女士洗剪吹", "Women's cut and blow-dry", 45000, app.ServiceSpec{DurDo: 60, Buffer: 5},
		map[string]int64{"首席": 60000, "总监": 80000})
	service("染发", "Colour", 120000, app.ServiceSpec{DurDo: 40, DurWait: 35, DurDo2: 25, Buffer: 10, PriceFrom: true}, nil)

	// asking for someone by name costs ₱50 (点钟费)
	setup, err := a.BookingSetupOf(ctx, bid)
	must(err)
	setup.Settings.ChosenFee = 5000
	setup.Settings.Notice = "迟到 15 分钟以上算爽约，请提前改约。"
	must(a.SaveBookingSetup(ctx, bid, *setup, sys))

	_, err = a.Book(ctx, "salon", "+639170000101", fmt.Sprintf("seed-salon-%d", time.Now().UnixNano()), app.BookingInput{
		Start: tomorrowAt(11, 0), CustomerName: "Paolo", Lines: []app.ServiceLineInput{{Guest: 1, ItemID: cut, StaffID: amy}}})
	if err != nil {
		log.Printf("salon: no booking tomorrow: %v", err)
	}
}

func seedSpa(ctx context.Context, a *app.App) {
	bid, ok := serviceStore(ctx, a, "spa", "马卡蒂足道", "Makati Foot Spa", "owner11", "massage",
		"88 Jupiter St, Makati", 14.5636, 121.0284)
	if !ok {
		return
	}
	sys := app.Actor{Type: "system"}
	// the industry's choices first, lengths (60, 90, 120 minutes) and add-ons, which its example services take
	_, err := a.AddStarterTemplates(ctx, bid, []string{"duration", "massage_extras"}, "")
	must(err)
	// the industry's examples: single and double rooms, foot spa chairs, the services
	for _, what := range []string{"levels", "rooms", "services"} {
		_, err := a.AddServiceExamples(ctx, bid, what, sys)
		must(err)
	}
	lilyUser, err := a.CreateStaff(ctx, bid, app.NewUser{Username: "therapist1", Password: demoPassword, DisplayName: "技师 Lily", Role: "staff"})
	must(err)
	for _, p := range []app.ServiceStaffInput{
		{UserID: &lilyUser, Name: "Lily", Gender: "f", Online: true, Tags: []string{"足底", "肩颈"}},
		{Name: "Mark", Gender: "m", Online: true, Tags: []string{"推拿"}},
		{Name: "Nina", Gender: "f", Online: true},
	} {
		_, err := a.SaveServiceStaff(ctx, bid, 0, p, sys)
		must(err)
	}
	// walk-ins take a number for a service (到店服务排队), called on the service board
	qs, err := a.QueueSettings(ctx, bid)
	must(err)
	qs.Service = true
	_, err = a.SaveQueueSettings(ctx, bid, qs, sys)
	must(err)
	// the industry's health questions, filled in by guests after booking
	forms, err := a.ProfileForms(ctx, bid)
	must(err)
	for _, f := range forms {
		if f.Subject == "person" && len(f.Questions) > 0 {
			_, err := a.SaveProfileForm(ctx, bid, "person", app.ProfileFormInput{Questions: f.Questions, Consent: f.Consent, Ask: true, On: true}, sys)
			must(err)
		}
	}
	var first int64
	must(a.DB.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND kind='service' AND NOT archived ORDER BY sort, id LIMIT 1`,
		bid).Scan(&first))
	// an hour of it, the length it starts with
	var hour []int64
	must(a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(o.id), '{}') FROM option_groups g JOIN options o ON o.group_id=g.id
		WHERE g.item_id=$1 AND g.min_select=1 AND o.preset`, first).Scan(&hour))
	_, err = a.Book(ctx, "spa", "+639170000102", fmt.Sprintf("seed-spa-%d", time.Now().UnixNano()), app.BookingInput{
		Start: tomorrowAt(15, 0), CustomerName: "Grace", Lines: []app.ServiceLineInput{{Guest: 1, ItemID: first, OptionIDs: hour}}})
	if err != nil {
		log.Printf("spa: no booking tomorrow: %v", err)
	}
}

func seedPool(ctx context.Context, a *app.App) {
	bid, ok := serviceStore(ctx, a, "pool", "马卡蒂台球俱乐部", "Makati Cue Club", "owner12", "venue",
		"12 Kalayaan Ave, Makati", 14.5650, 121.0300)
	if !ok {
		return
	}
	sys := app.Actor{Type: "system"}
	// the industry's examples: six billiard tables by the half hour, three karaoke rooms by the hour
	_, err := a.AddServiceExamples(ctx, bid, "rooms", sys)
	must(err)
	cat, err := a.SaveCategory(ctx, bid, 0, app.CategoryInput{Name: "饮料零食", NameEn: "Drinks and snacks"})
	must(err)
	var cola int64
	for _, g := range []struct {
		name, en string
		price    int64
	}{{"可乐", "Cola", 6000}, {"啤酒", "Beer", 9000}, {"薯片", "Chips", 5000}} {
		id, err := a.SaveItem(ctx, bid, 0, app.ItemInput{CategoryID: cat, Name: g.name, NameEn: g.en, Price: g.price, Published: true})
		must(err)
		if cola == 0 {
			cola = id
		}
	}
	// table 1 has been playing since a moment ago, with two colas
	var table int64
	must(a.DB.QueryRow(ctx, `SELECT r.id FROM resources r JOIN resource_kinds k ON k.id = r.kind_id
		WHERE r.branch_id=$1 AND k.timed IS NOT NULL ORDER BY k.sort, r.sort LIMIT 1`, bid).Scan(&table))
	out, err := a.OpenVenueTable(ctx, bid, fmt.Sprintf("seed-pool-%d", time.Now().UnixNano()), app.OpenVenueInput{ResourceID: table, Guests: 2}, sys)
	if err != nil {
		log.Printf("pool: no table open: %v", err)
		return
	}
	o, err := a.GetOrder(ctx, out.OrderID)
	must(err)
	if err := a.AddToService(ctx, o.ID, app.ServiceAddInput{Goods: []app.QuoteLineInput{{ItemID: cola, Qty: 2}}, ExpectedVersion: o.Version}, sys); err != nil {
		log.Printf("pool: no drinks: %v", err)
	}
}

// seedClean is a cleaning service that only comes to homes (上门, §5.9): its
// area is drawn on the map (the fee for coming is the area's), Rosa and Joy
// go to homes and sign in to the work app (cleaner1, cleaner2), and a guest
// has a cleaning at home later today.
func seedClean(ctx context.Context, a *app.App) {
	bid, ok := serviceStore(ctx, a, "clean", "马卡蒂家政", "Makati Home Cleaning", "owner13", "domestic",
		"30 Paseo de Roxas, Makati", 14.5560, 121.0230)
	if !ok {
		return
	}
	sys := app.Actor{Type: "system"}
	_, err := a.SaveModes(ctx, bid, []string{"home"}, sys)
	must(err)
	_, err = a.SaveZone(ctx, bid, 0, app.ZoneInput{Name: "马卡蒂", NameEn: "Makati", Fee: 10000, Active: true, Color: "#2a78d6",
		Polygon: app.Polygon{{14.5800, 121.0000}, {14.5800, 121.0500}, {14.5350, 121.0500}, {14.5350, 121.0000}}})
	must(err)
	_, err = a.AddServiceExamples(ctx, bid, "services", sys)
	must(err)
	var rosa int64
	for i, p := range []struct{ user, name, display string }{{"cleaner1", "Rosa", "阿姨 Rosa"}, {"cleaner2", "Joy", "阿姨 Joy"}} {
		u, err := a.CreateStaff(ctx, bid, app.NewUser{Username: p.user, Password: demoPassword, DisplayName: p.display, Role: "staff"})
		must(err)
		id, err := a.SaveServiceStaff(ctx, bid, 0, app.ServiceStaffInput{UserID: &u, Name: p.name, Gender: "f", Online: true, HomeOK: true}, sys)
		must(err)
		if i == 0 {
			rosa = id
		}
	}
	var first int64
	must(a.DB.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND kind='service' AND NOT archived ORDER BY sort, id LIMIT 1`,
		bid).Scan(&first))
	// later today if the day has room, else tomorrow morning
	loc, err := time.LoadLocation("Asia/Manila")
	must(err)
	start := time.Now().In(loc).Add(3 * time.Hour).Truncate(30 * time.Minute)
	if start.Hour() < 10 || start.Hour() >= 18 {
		start = tomorrowAt(10, 0)
	}
	lat, lng := 14.5590, 121.0260
	_, err = a.StaffBook(ctx, bid, fmt.Sprintf("seed-clean-%d", time.Now().UnixNano()), app.BookingInput{
		Start: start, CustomerName: "Maria", Lines: []app.ServiceLineInput{{Guest: 1, ItemID: first, StaffID: rosa}},
		Member: app.MemberInput{Phone: "+639170000103", Name: "Maria", Source: "phone"},
		Where:  "home", AddressLine: "Salcedo Towers, 140 H.V. Dela Costa St", AddressUnit: "12F-1203", AddressNote: "门卫处登记",
		Lat: &lat, Lng: &lng, Force: true}, sys)
	if err != nil {
		log.Printf("clean: no home visit: %v", err)
	}
}

// seedYoga is a yoga studio (课程名额, §5.11) made from the industry's
// examples: two studios, flow yoga and pilates classes by the session, and
// private lessons by the time. Ana and Ben teach and sign in to the work app
// (yogi1, yogi2). Flow yoga with Ana is on tomorrow at 10:30 and pilates
// with Ben tomorrow at 7 pm, each the same time weekly for four weeks; two
// members have seats in tomorrow's flow yoga.
func seedYoga(ctx context.Context, a *app.App) {
	bid, ok := serviceStore(ctx, a, "yoga", "马卡蒂瑜伽馆", "Makati Yoga Studio", "owner14", "fitness",
		"8 Jupiter St, Makati", 14.5620, 121.0290)
	if !ok {
		return
	}
	sys := app.Actor{Type: "system"}
	for _, what := range []string{"rooms", "services"} {
		_, err := a.AddServiceExamples(ctx, bid, what, sys)
		must(err)
	}
	teachers := map[string]int64{}
	for _, p := range []struct{ user, name, display, gender string }{{"yogi1", "Ana", "教练 Ana", "f"}, {"yogi2", "Ben", "教练 Ben", "m"}} {
		u, err := a.CreateStaff(ctx, bid, app.NewUser{Username: p.user, Password: demoPassword, DisplayName: p.display, Role: "staff"})
		must(err)
		id, err := a.SaveServiceStaff(ctx, bid, 0, app.ServiceStaffInput{UserID: &u, Name: p.name, Gender: p.gender, Online: true}, sys)
		must(err)
		teachers[p.name] = id
	}
	var flow, pilates int64
	must(a.DB.QueryRow(ctx, `SELECT
		(SELECT id FROM menu_items WHERE branch_id=$1 AND book_shape='class' AND NOT archived ORDER BY sort, id LIMIT 1),
		(SELECT id FROM menu_items WHERE branch_id=$1 AND book_shape='class' AND NOT archived ORDER BY sort, id OFFSET 1 LIMIT 1)`,
		bid).Scan(&flow, &pilates))
	var rooms []int64
	rows, err := a.DB.Query(ctx, `SELECT r.id FROM resources r JOIN resource_kinds k ON k.id = r.kind_id
		WHERE r.branch_id=$1 ORDER BY k.sort, r.sort, r.id`, bid)
	must(err)
	for rows.Next() {
		var id int64
		must(rows.Scan(&id))
		rooms = append(rooms, id)
	}
	rows.Close()
	must(rows.Err())
	if len(rooms) < 2 {
		log.Printf("yoga: no studios")
		return
	}
	ana, ben := teachers["Ana"], teachers["Ben"]
	tomorrow, err := a.SaveClass(ctx, bid, 0, app.ClassInput{ItemID: flow, StaffID: &ana, ResourceID: &rooms[0], Start: tomorrowAt(10, 30),
		Seats: 10, OnlineSeats: 8, Weeks: 4, Note: "请自带瑜伽垫"}, sys)
	must(err)
	_, err = a.SaveClass(ctx, bid, 0, app.ClassInput{ItemID: pilates, StaffID: &ben, ResourceID: &rooms[1], Start: tomorrowAt(19, 0),
		Seats: 8, OnlineSeats: 6, Weeks: 4}, sys)
	must(err)
	for i, m := range []struct{ phone, name string }{{"+639170000104", "Grace"}, {"+639170000105", "Leo"}} {
		if _, err := a.StaffAddSeat(ctx, bid, tomorrow, fmt.Sprintf("seed-yoga-%d-%d", i, time.Now().UnixNano()),
			app.SeatInput{Member: app.MemberInput{Phone: m.phone, Name: m.name, Source: "phone"}}, sys); err != nil {
			log.Printf("yoga: no seat for %s: %v", m.name, err)
		}
	}
}
