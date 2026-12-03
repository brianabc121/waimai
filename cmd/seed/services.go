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
func seedServiceStores(ctx context.Context, a *app.App) {
	seedSalon(ctx, a)
	seedSpa(ctx, a)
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
	_, err = a.Book(ctx, "spa", "+639170000102", fmt.Sprintf("seed-spa-%d", time.Now().UnixNano()), app.BookingInput{
		Start: tomorrowAt(15, 0), CustomerName: "Grace", Lines: []app.ServiceLineInput{{Guest: 1, ItemID: first}}})
	if err != nil {
		log.Printf("spa: no booking tomorrow: %v", err)
	}
}
