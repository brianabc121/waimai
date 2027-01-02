package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Service orders (docs/ORDER_KIND_DESIGN.md §5, docs/BOOKING_DESIGN.md,
// docs/SERVICE_DESIGN.md, 服务第一批): booked, moved, checked in, served,
// added to and paid, with every money step checked (PRICING_CHECK.md K5–K7,
// BK1–BK4, G1–G5).

// svcShop is a store that sells services and goods: tax 12% included, no
// service charge or packaging fee, open all day (the sample store of the
// design documents).
type svcShop struct {
	*store
	loc    *time.Location
	cat    int64
	levels map[string]int64
	staff  map[string]int64
	kinds  map[string]int64
	rooms  map[string]int64
	// tokens are the guests' links of the orders booked here
	tokens map[int64]string
}

func newSvcShop(t *testing.T) *svcShop {
	t.Helper()
	s := &svcShop{store: newStore(t, true), levels: map[string]int64{}, staff: map[string]int64{}, kinds: map[string]int64{},
		rooms: map[string]int64{}, tokens: map[int64]string{}}
	ctx, a := context.Background(), testApp
	_, err := a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", TaxRateBP: 1200, TaxInclusive: true,
		AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit", "pickup", "delivery"}, s.staff0())
	noErr(t, err)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	s.loc, err = time.LoadLocation(b.Timezone)
	noErr(t, err)
	s.cat, err = a.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "服务"})
	noErr(t, err)
	return s
}

func (s *svcShop) staff0() app.Actor { return s.store.staff }

func (s *svcShop) setLevels(t *testing.T, names ...string) {
	t.Helper()
	in := []app.StaffLevel{}
	for _, n := range names {
		in = append(in, app.StaffLevel{Name: n})
	}
	out, err := testApp.SaveStaffLevels(context.Background(), s.branchID, in, s.staff0())
	noErr(t, err)
	for _, l := range out {
		s.levels[l.Name] = l.ID
	}
}

func (s *svcShop) person(t *testing.T, name, level, gender string) int64 {
	t.Helper()
	in := app.ServiceStaffInput{Name: name, Gender: gender, Online: true}
	if level != "" {
		id := s.levels[level]
		in.LevelID = &id
	}
	id, err := testApp.SaveServiceStaff(context.Background(), s.branchID, 0, in, s.staff0())
	noErr(t, err)
	s.staff[name] = id
	return id
}

func (s *svcShop) roomKind(t *testing.T, name string, capacity int, fee int64, rooms ...string) int64 {
	t.Helper()
	in := app.ResourceKind{Name: name, Capacity: capacity, TidyMin: 10, Fee: fee}
	for _, r := range rooms {
		in.Resources = append(in.Resources, app.Resource{Name: r, Online: true, Active: true})
	}
	id, err := testApp.SaveResourceKind(context.Background(), s.branchID, 0, in, s.staff0())
	noErr(t, err)
	s.kinds[name] = id
	kinds, err := testApp.ResourceKinds(context.Background(), s.branchID)
	noErr(t, err)
	for _, k := range kinds {
		for _, r := range k.Resources {
			s.rooms[r.Name] = r.ID
		}
	}
	return id
}

// service saves a service (Service set) or goods in the store's category.
func (s *svcShop) service(t *testing.T, id int64, in app.ItemInput) int64 {
	t.Helper()
	in.CategoryID, in.Published = s.cat, true
	if in.Service == nil {
		in.PickupAvailable, in.DeliveryAvailable = true, true
	}
	id, err := testApp.SaveItem(context.Background(), s.branchID, id, in)
	noErr(t, err)
	return id
}

// inDaytime moves the store to a time zone where it is now between 08:00 and
// 18:00, for a test that books later today: run at 22:00 store time, an hour
// from now is tomorrow.
func (s *svcShop) inDaytime(t *testing.T) {
	t.Helper()
	for _, tz := range []string{"Asia/Manila", "Europe/London", "America/New_York", "America/Los_Angeles", "Pacific/Auckland"} {
		loc, err := time.LoadLocation(tz)
		noErr(t, err)
		if h := time.Now().In(loc).Hour(); h >= 8 && h < 18 {
			_, err = testApp.DB.Exec(context.Background(), `UPDATE branches SET timezone=$1 WHERE id=$2`, tz, s.branchID)
			noErr(t, err)
			s.loc = loc
			return
		}
	}
	t.Fatal("no time zone where it is day now")
}

// day is midnight of the store's day n days from today.
func (s *svcShop) day(n int) time.Time {
	y, m, d := time.Now().In(s.loc).AddDate(0, 0, n).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, s.loc)
}

func (s *svcShop) at(n, hh, mm int) time.Time {
	return s.day(n).Add(time.Duration(hh*60+mm) * time.Minute)
}

var bookSeq int

// book is a guest's own booking, read back as the store sees it.
func (s *svcShop) book(t *testing.T, phone string, start time.Time, lines ...app.ServiceLineInput) *app.Order {
	t.Helper()
	bookSeq++
	out, err := testApp.Book(context.Background(), s.slug, phone, fmt.Sprintf("bk-%d-%d", time.Now().UnixNano(), bookSeq),
		app.BookingInput{Start: start, Lines: lines, CustomerName: "顾客"})
	noErr(t, err)
	s.tokens[out.OrderID] = out.AccessToken
	return s.order(t, out.OrderID)
}

func (s *svcShop) order(t *testing.T, id int64) *app.Order {
	t.Helper()
	o, err := testApp.GetOrder(context.Background(), id)
	noErr(t, err)
	return o
}

func lineFor(t *testing.T, o *app.Order, itemID int64, guest int) *app.OrderItem {
	t.Helper()
	for i := range o.Items {
		it := &o.Items[i]
		if it.ItemID == itemID && it.Svc != nil && it.Svc.Guest == guest {
			return it
		}
	}
	t.Fatalf("order %s has no line of item %d for guest %d: %+v", o.PublicNo, itemID, guest, o.Items)
	return nil
}

func goodsLine(t *testing.T, o *app.Order, itemID int64) *app.OrderItem {
	t.Helper()
	for i := range o.Items {
		if o.Items[i].ItemID == itemID {
			return &o.Items[i]
		}
	}
	t.Fatalf("order %s has no line of item %d", o.PublicNo, itemID)
	return nil
}

func optionNames(it *app.OrderItem) []string {
	out := []string{}
	for _, o := range it.Options {
		out = append(out, fmt.Sprintf("%s%+d", o.Name, o.PriceDelta))
	}
	return out
}

// pay takes the bill in cash.
func (s *svcShop) pay(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	o = s.order(t, o.ID)
	total := o.Totals.Total
	noErr(t, testApp.PayService(context.Background(), o.ID, app.ServicePayInput{CloseInput: app.CloseInput{
		ExpectedManifest: o.ManifestVersion, AmountReceived: total, PayType: "cash", ExpectedTotal: &total}}, s.staff0()))
	o = s.order(t, o.ID)
	if o.Service.Status != app.SvcDone || o.PaymentStatus != "paid" {
		t.Fatalf("paid order %s: %s / %s", o.PublicNo, o.Service.Status, o.PaymentStatus)
	}
	return o
}

// hairShop is the sample hair salon (docs/BOOKING_DESIGN.md §14.3): cut 300.00
// (senior 380.00, director 450.00), colour 1,200.00 (1,500.00, 1,800.00), scalp
// care 280.00; Ken a director, Mia a senior stylist.
type hairShop struct {
	*svcShop
	cut, colour, scalp, shampoo int64
	cutIn                       app.ItemInput
}

func newHairShop(t *testing.T) *hairShop {
	t.Helper()
	s := &hairShop{svcShop: newSvcShop(t)}
	s.setLevels(t, "设计师", "首席", "总监")
	s.person(t, "Ken", "总监", "m")
	s.person(t, "Mia", "首席", "f")
	lp := func(senior, director int64) []app.LevelPrice {
		return []app.LevelPrice{{LevelID: s.levels["首席"], Price: senior}, {LevelID: s.levels["总监"], Price: director}}
	}
	s.cutIn = app.ItemInput{Name: "男士剪发", Price: 30000, Service: &app.ServiceSpec{DurDo: 45, StaffNeed: 1, OnlineBookable: true,
		LevelPrices: lp(38000, 45000)}}
	s.cut = s.service(t, 0, s.cutIn)
	s.colour = s.service(t, 0, app.ItemInput{Name: "染发", Price: 120000, Service: &app.ServiceSpec{DurDo: 40, DurWait: 35, DurDo2: 25,
		StaffNeed: 1, OnlineBookable: true, LevelPrices: lp(150000, 180000)}})
	s.scalp = s.service(t, 0, app.ItemInput{Name: "头皮护理", Price: 28000, Service: &app.ServiceSpec{DurDo: 30, StaffNeed: 1, OnlineBookable: true}})
	s.shampoo = s.service(t, 0, app.ItemInput{Name: "洗发水", Price: 38000})
	return s
}

// S40 BK-S1: a cut asked of Ken (director) and a colour by anyone (Mia, at
// the base price), with a service promotion "1,000 off 150", tax 12% included.
//
//	450.00 + 1,200.00 = 1,650.00 − 150.00 (40.91 / 109.09) = 1,500.00,
//	tax 1,500.00 × 12/112 = 160.71 (43.83 / 116.88)
func TestPricingSampleS40_DirectorAndAnyone(t *testing.T) {
	s := newHairShop(t)
	promo := s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减150", Kind: "amount_off", Threshold: 100000, Value: 15000})
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 15, 0),
		app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]},
		app.ServiceLineInput{Guest: 1, ItemID: s.colour})
	checked(t, "BK-S1 booked", o.ID)
	cut, colour := lineFor(t, o, s.cut, 1), lineFor(t, o, s.colour, 1)
	if o.Kind != app.KindService || o.Service.Status != app.SvcBooked || o.Totals.Total != 150000 || o.Totals.TaxAmount != 16071 ||
		o.Totals.Discount != 15000 || o.Totals.PromotionID != promo {
		t.Fatalf("BK-S1 order %s %+v totals %+v", o.Kind, o.Service, o.Totals)
	}
	if cut.UnitPrice != 45000 || !slices.Equal(optionNames(cut), []string{"总监+15000"}) || *cut.Svc.StaffID != s.staff["Ken"] ||
		!cut.Svc.StaffChosen || cut.DiscountShare != 4091 || cut.TaxShare != 4383 {
		t.Fatalf("BK-S1 cut %+v %+v %v", cut, cut.Svc, optionNames(cut))
	}
	if colour.UnitPrice != 120000 || len(colour.Options) != 0 || *colour.Svc.StaffID != s.staff["Mia"] || colour.Svc.StaffChosen ||
		colour.DiscountShare != 10909 || colour.TaxShare != 11688 {
		t.Fatalf("BK-S1 colour %+v %+v", colour, colour.Svc)
	}
	// the colour follows the cut, its wait in the middle
	if !colour.Svc.StartsAt.Equal(*cut.Svc.EndsAt) || colour.Svc.WaitFrom == nil || colour.Svc.EndsAt.Sub(*colour.Svc.StartsAt) != 100*time.Minute ||
		!o.Service.EndsAt.Equal(*colour.Svc.EndsAt) || o.PublicNo[:2] != "S-" {
		t.Fatalf("BK-S1 times %s: cut %v–%v, colour %v–%v (wait %v)", o.PublicNo, cut.Svc.StartsAt, cut.Svc.EndsAt,
			colour.Svc.StartsAt, colour.Svc.EndsAt, colour.Svc.WaitFrom)
	}
	ctx := context.Background()
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	checked(t, "BK-S1 arrived", o.ID)
	noErr(t, testApp.LineAction(ctx, o.ID, cut.ID, "start", 0, s.staff0()))
	noErr(t, testApp.LineAction(ctx, o.ID, cut.ID, "finish", 0, s.staff0()))
	noErr(t, testApp.LineAction(ctx, o.ID, colour.ID, "finish", 0, s.staff0()))
	o = s.order(t, o.ID)
	if o.Service.Status != app.SvcToPay || o.Totals.Total != 150000 {
		t.Fatalf("BK-S1 served: %s %+v", o.Service.Status, o.Totals)
	}
	checked(t, "BK-S1 served", o.ID)
	o = s.pay(t, o)
	if o.Totals.Total != 150000 || o.Totals.TaxAmount != 16071 {
		t.Fatalf("BK-S1 paid %+v", o.Totals)
	}
	checked(t, "BK-S1 paid", o.ID)
}

// S41 BK-S2: the quote and today's price, the lower; scalp care added at the
// store at today's price.
//
//	(a) cut quoted 300.00, now 350.00 → 300.00; + scalp 280.00 = 580.00,
//	    tax 62.14 (32.14 / 30.00)
//	(b) cut quoted 300.00, now 260.00 → 260.00; + 280.00 = 540.00, tax 57.86 (27.86 / 30.00)
func TestPricingSampleS41_QuoteOrToday(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	_, phone := customer(t)
	for _, c := range []struct {
		name          string
		now, cut, tax int64
		cutTax        int64
	}{{"(a)", 35000, 30000, 6214, 3214}, {"(b)", 26000, 26000, 5786, 2786}} {
		in := s.cutIn
		in.Price = 30000
		s.service(t, s.cut, in)
		o := s.book(t, phone, s.at(3, 11, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
		if lineFor(t, o, s.cut, 1).UnitPrice != 30000 || *lineFor(t, o, s.cut, 1).Svc.BookedUnit != 30000 {
			t.Fatalf("BK-S2 %s quote %+v", c.name, lineFor(t, o, s.cut, 1))
		}
		checked(t, "BK-S2 "+c.name+" booked", o.ID)
		in.Price = c.now
		s.service(t, s.cut, in)
		noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
		checked(t, "BK-S2 "+c.name+" arrived", o.ID)
		o = s.order(t, o.ID)
		noErr(t, testApp.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: s.scalp}},
			ExpectedVersion: o.Version}, s.staff0()))
		o = s.order(t, o.ID)
		checked(t, "BK-S2 "+c.name+" scalp care added", o.ID)
		cut, scalp := lineFor(t, o, s.cut, 1), lineFor(t, o, s.scalp, 1)
		if cut.UnitPrice != c.cut || scalp.UnitPrice != 28000 || o.Totals.Total != c.cut+28000 || o.Totals.TaxAmount != c.tax ||
			cut.TaxShare != c.cutTax || scalp.TaxShare != 3000 || scalp.Svc.BookedUnit != nil {
			t.Fatalf("BK-S2 %s: cut %d (tax %d), scalp %d (tax %d), totals %+v", c.name, cut.UnitPrice, cut.TaxShare,
				scalp.UnitPrice, scalp.TaxShare, o.Totals)
		}
		o = s.pay(t, o)
		checked(t, "BK-S2 "+c.name+" paid", o.ID)
	}
}

// massageShop is the sample spa (docs/SERVICE_DESIGN.md §10.3): full body
// 600.00 for 60 minutes, 90 minutes +300.00, senior therapist 700.00, the fee
// for asking for someone 50.00; foot massage 400.00; 30 more minutes 250.00
// (offline); oil +150.00. A double room (no fee), a hall (no fee) and private
// rooms (100.00; 104 is 200.00).
type massageShop struct {
	*svcShop
	body, foot, more int64
	min90, oil       int64
}

func newMassageShop(t *testing.T) *massageShop {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := &massageShop{svcShop: newSvcShop(t)}
	set, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.ChosenFee, set.Settings.GenderPick, set.Settings.RoomPick = 5000, true, true
	noErr(t, a.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	s.setLevels(t, "技师", "高级技师")
	s.person(t, "Lily", "高级技师", "f")
	s.person(t, "Mei", "技师", "f")
	s.person(t, "Tom", "技师", "m")
	hall := s.roomKind(t, "大厅", 1, 0, "大厅1", "大厅2")
	double := s.roomKind(t, "双人房", 2, 0, "双人房A")
	private := s.roomKind(t, "独立房间", 1, 10000, "101", "104")
	// 104 has a bath: 200.00
	kinds, err := a.ResourceKinds(ctx, s.branchID)
	noErr(t, err)
	for _, k := range kinds {
		if k.ID == private {
			k.Resources[1].Fee = i64(20000)
			_, err := a.SaveResourceKind(ctx, s.branchID, k.ID, *k, s.staff0())
			noErr(t, err)
		}
	}
	dur, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "时长", Title: "时长",
		Priced: true, Timed: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "60 分钟", Preset: true},
			{Name: "90 分钟", Price: 30000, ExtraMin: 30}}})
	noErr(t, err)
	extras, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "加项", Title: "加项",
		Priced: true, Items: []app.OptionItemInput{{Name: "精油", Price: 15000}}})
	noErr(t, err)
	tpl := []int64{dur, extras}
	rooms := []int64{hall, double, private}
	s.body = s.service(t, 0, app.ItemInput{Name: "全身推拿", Price: 60000, TemplateIDs: &tpl, Service: &app.ServiceSpec{DurDo: 60,
		StaffNeed: 1, OnlineBookable: true, RoomKinds: rooms, LevelPrices: []app.LevelPrice{{LevelID: s.levels["高级技师"], Price: 70000}}}})
	s.foot = s.service(t, 0, app.ItemInput{Name: "足底按摩", Price: 40000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true, RoomKinds: rooms}})
	s.more = s.service(t, 0, app.ItemInput{Name: "加钟 30 分钟", Price: 25000, Service: &app.ServiceSpec{DurDo: 30, StaffNeed: 1,
		RoomKinds: rooms}})
	g := findItem(mustStorefront(t, s.slug), s.body)
	s.min90, s.oil = optionOf(groupOf(g, "时长"), "90 分钟").ID, optionOf(groupOf(g, "加项"), "精油").ID
	return s
}

// S42 G-S1: two guests together in the double room: Ms Zhang asks for Lily
// (senior) for 90 minutes of full body and adds 30 minutes while served; her
// friend has a foot massage by anyone (Mei). "1,000 off 100", tax 12% included.
//
//	1,050.00 (600 + 300 + 100 + 50) + 250.00 + 400.00 = 1,700.00 − 100.00
//	(61.76 / 14.71 / 23.53) = 1,600.00, tax 171.43 (105.88 / 25.21 / 40.34)
func TestPricingSampleS42_TwoGuestsAndMoreTime(t *testing.T) {
	s := newMassageShop(t)
	ctx := context.Background()
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减100", Kind: "amount_off", Threshold: 100000, Value: 10000})
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 14, 0),
		app.ServiceLineInput{Guest: 1, ItemID: s.body, OptionIDs: []int64{s.min90}, StaffID: s.staff["Lily"], RoomKindID: s.kinds["双人房"]},
		app.ServiceLineInput{Guest: 2, GuestName: "朋友", ItemID: s.foot, Gender: "f", RoomKindID: s.kinds["双人房"]})
	checked(t, "G-S1 booked", o.ID)
	// the estimate before the 30 more minutes: 1,450.00 − 100.00
	if o.Totals.Subtotal != 145000 || o.Totals.Total != 135000 {
		t.Fatalf("G-S1 estimate %+v", o.Totals)
	}
	body, foot := lineFor(t, o, s.body, 1), lineFor(t, o, s.foot, 2)
	if body.UnitPrice != 105000 || !slices.Equal(optionNames(body), []string{"90 分钟+30000", "高级技师+10000", "点钟+5000"}) ||
		*body.Svc.StaffID != s.staff["Lily"] || !body.Svc.StaffChosen {
		t.Fatalf("G-S1 body %d %v %+v", body.UnitPrice, optionNames(body), body.Svc)
	}
	if foot.UnitPrice != 40000 || len(foot.Options) != 0 || *foot.Svc.StaffID != s.staff["Mei"] || foot.Svc.StaffChosen ||
		*body.Svc.ResourceID != s.rooms["双人房A"] || *foot.Svc.ResourceID != s.rooms["双人房A"] || !foot.Svc.StartsAt.Equal(*body.Svc.StartsAt) {
		t.Fatalf("G-S1 foot %d %+v / body room %v", foot.UnitPrice, foot.Svc, body.Svc.ResourceID)
	}
	noErr(t, testApp.LineAction(ctx, o.ID, body.ID, "start", 0, s.staff0()))
	checked(t, "G-S1 arrived and started", o.ID)
	o = s.order(t, o.ID)
	noErr(t, testApp.AddToService(ctx, o.ID, app.ServiceAddInput{ExtendLine: body.ID, ExtendItem: s.more, ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "G-S1 30 more minutes", o.ID)
	body, foot, more := lineFor(t, o, s.body, 1), lineFor(t, o, s.foot, 2), lineFor(t, o, s.more, 1)
	if more.UnitPrice != 25000 || len(more.Options) != 0 || *more.Svc.StaffID != s.staff["Lily"] || !more.Svc.StaffChosen ||
		more.Svc.ExtendsID == nil || *more.Svc.ExtendsID != body.ID || !more.Svc.StartsAt.Equal(*body.Svc.EndsAt) ||
		*more.Svc.ResourceID != s.rooms["双人房A"] {
		t.Fatalf("G-S1 more %d %v %+v", more.UnitPrice, optionNames(more), more.Svc)
	}
	if o.Totals.Subtotal != 170000 || o.Totals.Discount != 10000 || o.Totals.Total != 160000 || o.Totals.TaxAmount != 17143 ||
		body.DiscountShare != 6176 || more.DiscountShare != 1471 || foot.DiscountShare != 2353 ||
		body.TaxShare != 10588 || more.TaxShare != 2521 || foot.TaxShare != 4034 {
		t.Fatalf("G-S1 totals %+v; shares body %d/%d more %d/%d foot %d/%d", o.Totals, body.DiscountShare, body.TaxShare,
			more.DiscountShare, more.TaxShare, foot.DiscountShare, foot.TaxShare)
	}
	o = s.pay(t, o)
	checked(t, "G-S1 paid", o.ID)
}

// S43 G-S5: full body 90 minutes with oil in a private room (100.00), anyone,
// "1,000 off 100".
//
//	1,050.00 + room 100.00 = 1,150.00 − 100.00 (91.30 / 8.70) = 1,050.00,
//	tax 112.50 (102.72 / 9.78); moved by the store to the hall: 950.00, tax
//	101.79; upgraded by the store to 104 (200.00): the room stays 100.00
func TestPricingSampleS43_PrivateRoom(t *testing.T) {
	s := newMassageShop(t)
	ctx := context.Background()
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减100", Kind: "amount_off", Threshold: 100000, Value: 10000})
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 16, 0), app.ServiceLineInput{Guest: 1, ItemID: s.body, OptionIDs: []int64{s.min90, s.oil},
		RoomKindID: s.kinds["独立房间"]})
	checked(t, "G-S5 booked", o.ID)
	body := lineFor(t, o, s.body, 1)
	var room *app.OrderItem
	for i := range o.Items {
		if o.Items[i].LineKind == app.ItemFee {
			room = &o.Items[i]
		}
	}
	if body.UnitPrice != 105000 || room == nil || room.UnitPrice != 10000 || *room.Svc.ResourceID != s.rooms["101"] ||
		o.Totals.Subtotal != 115000 || o.Totals.Total != 105000 || o.Totals.TaxAmount != 11250 ||
		body.DiscountShare != 9130 || room.DiscountShare != 870 || body.TaxShare != 10272 || room.TaxShare != 978 {
		t.Fatalf("G-S5 body %d room %+v totals %+v", body.UnitPrice, room, o.Totals)
	}
	// the store upgrades the guest to 104 for nothing: the room stays at its quote
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Lines: []app.LineMove{{LineID: body.ID, ResourceID: s.rooms["104"]}},
		ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "G-S5 upgraded by the store", o.ID)
	if o.Totals.Total != 105000 || *lineFor(t, o, s.body, 1).Svc.ResourceID != s.rooms["104"] {
		t.Fatalf("G-S5 upgraded: totals %+v room %v", o.Totals, lineFor(t, o, s.body, 1).Svc.ResourceID)
	}
	// the store moves the guest to the hall: no room fee
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Lines: []app.LineMove{{LineID: body.ID, ResourceID: s.rooms["大厅1"]}},
		ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "G-S5 moved to the hall", o.ID)
	for _, it := range o.Items {
		if it.LineKind == app.ItemFee {
			t.Fatalf("G-S5 the hall still costs: %+v", it)
		}
	}
	if o.Totals.Subtotal != 105000 || o.Totals.Total != 95000 || o.Totals.TaxAmount != 10179 {
		t.Fatalf("G-S5 hall totals %+v", o.Totals)
	}
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	checked(t, "G-S5 arrived", o.ID)
	o = s.pay(t, o)
	checked(t, "G-S5 paid", o.ID)
}

// S44 K-S2: the estimate takes the promotion of the service's day (B, 150
// off on that day only); the store then raises the prices and stops B. At the
// store the line keeps its quote and the better of B (on its own terms) and A.
// A guest who moves it themselves gets the new day's promotion; a move by the
// store keeps B.
//
//	quote 600 + 300 + 150 = 1,050.00 − 150.00 = 900.00, tax 96.43;
//	moved by the guest: − 100.00 = 950.00, tax 101.79; by the store: 900.00
func TestPricingSampleS44_EstimateAndCheckIn(t *testing.T) {
	s := newMassageShop(t)
	ctx, a := context.Background(), testApp
	s.promo(t, app.PromotionInput{Scope: "service", Name: "A 满1000减100", Kind: "amount_off", Threshold: 100000, Value: 10000})
	friday := s.day(2)
	from, to := friday, friday.AddDate(0, 0, 1)
	b := s.promo(t, app.PromotionInput{Scope: "service", Name: "B 周五满1000减150", Kind: "amount_off", Threshold: 100000, Value: 15000,
		StartsAt: &from, EndsAt: &to})
	_, phone := customer(t)
	line := app.ServiceLineInput{Guest: 1, ItemID: s.body, OptionIDs: []int64{s.min90, s.oil}}
	est, err := a.EstimateBooking(ctx, s.slug, phone, app.BookingInput{Start: s.at(2, 15, 0), Lines: []app.ServiceLineInput{line},
		CustomerName: "x"})
	noErr(t, err)
	if est.Totals.Total != 90000 || est.Totals.PromotionID != b || est.Totals.TaxAmount != 9643 {
		t.Fatalf("K-S2 estimate %+v", est.Totals)
	}
	book := func() *app.Order {
		o := s.book(t, phone, s.at(2, 15, 0), line)
		if o.Totals.Total != 90000 || o.Totals.PromotionID != b || o.Totals.TaxAmount != 9643 || lineFor(t, o, s.body, 1).UnitPrice != 105000 {
			t.Fatalf("K-S2 booked %+v", o.Totals)
		}
		checked(t, "K-S2 booked", o.ID)
		return o
	}
	guest, store, here := book(), book(), book()
	// the store raises full body to 650.00 and oil to 180.00, and stops B
	noErr(t, a.SetPromotionStatus(ctx, s.branchID, b, "paused", s.staff0()))
	raise(t, s.svcShop, s.body, 65000)
	raiseOption(t, s.branchID, "精油", 18000)

	// at the store: 1,050.00 (not 1,130.00), and B's 150.00 beats A's 100.00
	noErr(t, a.ArriveService(ctx, here.ID, s.staff0()))
	here = s.order(t, here.ID)
	checked(t, "K-S2 arrived", here.ID)
	if lineFor(t, here, s.body, 1).UnitPrice != 105000 || here.Totals.Total != 90000 || here.Totals.PromotionID != b ||
		here.Totals.TaxAmount != 9643 {
		t.Fatalf("K-S2 at the store: line %d totals %+v", lineFor(t, here, s.body, 1).UnitPrice, here.Totals)
	}
	here = s.pay(t, here)
	checked(t, "K-S2 paid", here.ID)

	// the guest moves it to Saturday: the quote stays, the promotion is chosen again (A)
	noErr(t, a.CustomerMoveService(ctx, s.tokens[guest.ID], s.at(3, 15, 0)))
	guest = s.order(t, guest.ID)
	checked(t, "K-S2 moved by the guest", guest.ID)
	if lineFor(t, guest, s.body, 1).UnitPrice != 105000 || guest.Totals.Total != 95000 || guest.Totals.PromotionID == b ||
		guest.Totals.TaxAmount != 10179 {
		t.Fatalf("K-S2 moved by the guest: %+v", guest.Totals)
	}
	// the store moves it to Saturday: B stays
	start := s.at(3, 17, 0)
	noErr(t, a.MoveService(ctx, store.ID, app.MoveInput{Start: &start, ExpectedVersion: store.Version}, s.staff0()))
	store = s.order(t, store.ID)
	checked(t, "K-S2 moved by the store", store.ID)
	if store.Totals.Total != 90000 || store.Totals.PromotionID != b {
		t.Fatalf("K-S2 moved by the store: %+v", store.Totals)
	}
}

// raise sets a service's base price.
func raise(t *testing.T, s *svcShop, itemID, price int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE menu_items SET price=$2 WHERE id=$1`, itemID, price)
	noErr(t, err)
}

// raiseOption sets what a priced template's choice adds, on every item.
func raiseOption(t *testing.T, branchID int64, name string, price int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE options o SET price_delta=$3 FROM option_groups g, menu_items m
		WHERE g.id = o.group_id AND m.id = g.item_id AND m.branch_id=$1 AND o.name=$2`, branchID, name, price)
	noErr(t, err)
}

// K-S1 (b)(c) on real orders (S37): a service order takes the service
// promotion, the goods bought there count towards it.
//
//	(b) 1,200.00 + 280.00 + shampoo 380.00 = 1,860.00 − 150.00
//	    (96.77 / 22.58 / 30.65) = 1,710.00, tax 183.21 (118.20 / 27.58 / 37.43)
//	(c) without the shampoo: 1,480.00, no promotion, tax 158.57 (128.57 / 30.00)
func TestPricingSampleS37_ServiceOrders(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	s.promo(t, app.PromotionInput{Name: "满500减50", Kind: "amount_off", Threshold: 50000, Value: 5000})
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1500减150", Kind: "amount_off", Threshold: 150000, Value: 15000})
	_, phone := customer(t)
	for _, shampoo := range []bool{true, false} {
		o := s.book(t, phone, s.at(4, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.colour},
			app.ServiceLineInput{Guest: 1, ItemID: s.scalp})
		checked(t, "K-S1 booked", o.ID)
		noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
		o = s.order(t, o.ID)
		if shampoo {
			noErr(t, testApp.AddToService(ctx, o.ID, app.ServiceAddInput{Goods: []app.QuoteLineInput{{ItemID: s.shampoo, Qty: 1}},
				ExpectedVersion: o.Version}, s.staff0()))
			o = s.order(t, o.ID)
			checked(t, "K-S1 (b) shampoo sold", o.ID)
			colour, scalp, sh := lineFor(t, o, s.colour, 1), lineFor(t, o, s.scalp, 1), goodsLine(t, o, s.shampoo)
			if o.Totals.Total != 171000 || o.Totals.Discount != 15000 || o.Totals.TaxAmount != 18321 || o.Totals.PackagingFee != 0 ||
				colour.DiscountShare != 9677 || scalp.DiscountShare != 2258 || sh.DiscountShare != 3065 ||
				colour.TaxShare != 11820 || scalp.TaxShare != 2758 || sh.TaxShare != 3743 || sh.LineKind != app.ItemGoods || sh.NeedsPrep {
				t.Fatalf("K-S1 (b) totals %+v shampoo %+v", o.Totals, sh)
			}
		} else {
			colour, scalp := lineFor(t, o, s.colour, 1), lineFor(t, o, s.scalp, 1)
			if o.Totals.Total != 148000 || o.Totals.Discount != 0 || o.Totals.TaxAmount != 15857 ||
				colour.TaxShare != 12857 || scalp.TaxShare != 3000 {
				t.Fatalf("K-S1 (c) totals %+v", o.Totals)
			}
		}
		o = s.pay(t, o)
		checked(t, "K-S1 paid", o.ID)
	}
}

// K7: a cancelled or missed booking never was a sale: its people are free
// again, and it is in no promotion's count.
func TestCancelledBookingIsNoSale(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	promo := s.promo(t, app.PromotionInput{Scope: "service", Name: "满100减10", Kind: "amount_off", Threshold: 10000, Value: 1000,
		PerPhoneLimit: intPtr(1)})
	_, phone := customer(t)
	start := s.at(2, 10, 0)
	o := s.book(t, phone, start, app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	if o.Totals.PromotionID != promo {
		t.Fatalf("estimate without the promotion: %+v", o.Totals)
	}
	// Ken is taken at 10:00: another guest cannot have him
	_, phone2 := customer(t)
	_, err := a.Book(ctx, s.slug, phone2, "k7-a", app.BookingInput{Start: start, CustomerName: "y",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]}}})
	wantCode(t, err, "SLOT_TAKEN")
	noErr(t, a.CustomerCancelService(ctx, s.tokens[o.ID], "有事"))
	o = s.order(t, o.ID)
	if o.Service.Status != app.SvcCancelled || o.Service.CancelBy != "customer" {
		t.Fatalf("cancelled: %+v", o.Service)
	}
	checked(t, "K7 cancelled", o.ID)
	// free again, and the per-guest limit was never used
	o2 := s.book(t, phone, start, app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	if o2.Totals.PromotionID != promo {
		t.Fatalf("the cancelled booking used up the promotion: %+v", o2.Totals)
	}
	// 15 minutes after its start nobody came
	_, err = a.DB.Exec(ctx, `UPDATE orders SET starts_at = now() - interval '20 minutes' WHERE id=$1`, o2.ID)
	noErr(t, err)
	noErr(t, a.NoShowService(ctx, o2.ID, s.staff0()))
	checked(t, "K7 missed", o2.ID)
	// every list of sales (members' spending, groups, cards, shifts) leaves
	// out a cancelled order
	live := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE id IN ($1, $2)
			AND acceptance_status NOT IN ('rejected','cancelled')`, o.ID, o2.ID).Scan(&n))
		return
	}
	if n := live(); n != 0 {
		t.Fatalf("a cancelled and a missed booking count as sales: %d", n)
	}
	var sales int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM promotion_redemptions WHERE promotion_id=$1 AND status='applied'`, promo).Scan(&sales))
	if sales != 0 {
		t.Fatalf("claims of a promotion no booking paid: %d", sales)
	}
	// the store undoes the no-show: the order is booked again, Ken taken again
	noErr(t, a.UndoNoShow(ctx, o2.ID, s.staff0()))
	if st := s.order(t, o2.ID).Service.Status; st != app.SvcBooked {
		t.Fatalf("undone: %s", st)
	}
	_, err = a.Book(ctx, s.slug, phone2, "k7-b", app.BookingInput{Start: start, CustomerName: "y",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]}}})
	wantCode(t, err, "SLOT_TAKEN")
	// paid, it counts
	noErr(t, a.ArriveService(ctx, o2.ID, s.staff0()))
	o2 = s.pay(t, s.order(t, o2.ID))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM promotion_redemptions WHERE promotion_id=$1 AND status='applied'`, promo).Scan(&sales))
	if sales != 1 {
		t.Fatalf("claims after paying: %d", sales)
	}
	checked(t, "K7 paid", o2.ID)
	if n := live(); n != 1 {
		t.Fatalf("the paid booking is not a sale: %d", n)
	}
}

// Two guests trying for the same person at the same time: one gets them.
func TestBookingRace(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	start := s.at(5, 13, 0)
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		go func(i int) {
			_, phone := customer(t)
			_, err := a.Book(ctx, s.slug, phone, fmt.Sprintf("race-%d", i), app.BookingInput{Start: start, CustomerName: "x",
				Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Mia"]}}})
			errs <- err
		}(i)
	}
	ok := 0
	for i := 0; i < 6; i++ {
		if err := <-errs; err == nil {
			ok++
		} else if code := codeOf(err); code != "NO_TIME" && code != "SLOT_TAKEN" {
			t.Fatalf("race: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d guests got Mia at once", ok)
	}
}

// The day's list, the calendar and a person's own day.
func TestServiceDayAndBoard(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 9, 30), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Mia"]})
	day := s.day(1).Format("2006-01-02")
	d, err := a.ServiceDayOf(ctx, s.branchID, day, app.ServiceDayFilter{})
	noErr(t, err)
	if len(d.Orders) != 1 || d.Orders[0].ID != o.ID || d.Counts["booked"] != 1 || d.Orders[0].DisplayStatus != "svc_booked" {
		t.Fatalf("day %+v", d)
	}
	d, err = a.ServiceDayOf(ctx, s.branchID, day, app.ServiceDayFilter{StaffID: s.staff["Ken"]})
	noErr(t, err)
	if len(d.Orders) != 0 {
		t.Fatalf("Ken's day: %+v", d.Orders)
	}
	board, err := a.ServiceBoardOf(ctx, s.branchID, day, "zh")
	noErr(t, err)
	if len(board.Staff) != 2 || len(board.Orders) != 1 || len(board.Busy) != 1 || board.Busy[0].Kind != "do" ||
		*board.Busy[0].StaffID != s.staff["Mia"] || board.StaffWord != "服务人员" {
		t.Fatalf("board %+v", board)
	}
	// a lock takes Mia off; it shows on the calendar
	_, err = a.AddLock(ctx, s.branchID, app.Lock{StaffID: ptr(s.staff["Mia"]), From: s.at(1, 12, 0), To: s.at(1, 13, 0), Note: "午饭"},
		s.staff0())
	noErr(t, err)
	slots, err := a.BookingSlots(ctx, s.slug, app.SlotsInput{From: day, Days: 1,
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Mia"]}}})
	noErr(t, err)
	for _, x := range slots.Days[0].Times {
		if x >= "11:20" && x < "13:00" || x >= "09:00" && x < "10:15" {
			t.Fatalf("Mia offered at %s: %v", x, slots.Days[0].Times)
		}
	}
	// the customer's list: a service tab
	cust, err := customerID(t, phone)
	noErr(t, err)
	page, err := a.CustomerOrders(ctx, cust, "service", "", 0)
	noErr(t, err)
	if len(page.Orders) != 1 || page.Orders[0].Service == nil || page.Orders[0].Service.Staff[0] != "Mia" || !page.Services || page.Goods {
		t.Fatalf("customer page %+v", page)
	}
	page, err = a.CustomerOrders(ctx, cust, "all", "", 0)
	noErr(t, err)
	if len(page.Orders) != 0 {
		t.Fatalf("a service order among the goods orders: %+v", page.Orders)
	}
}

func customerID(t *testing.T, phone string) (int64, error) {
	t.Helper()
	var id int64
	err := testApp.DB.QueryRow(context.Background(), `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&id)
	return id, err
}

// The desk's bill before payment (a coupon, then 10% off at checkout) is
// what the payment takes.
func TestServiceCheckoutPreviewIsWhatIsPaid(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减150", Kind: "amount_off", Threshold: 100000, Value: 15000})
	cust, phone := customer(t)
	var batch, coupon int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, kind, source, name, currency, value,
		threshold, valid_days, order_kinds) VALUES ('store',$1,'store_free','manual','k',(SELECT currency FROM branches WHERE id=$1),
		5000,0,7,'{service}') RETURNING id`, s.branchID).Scan(&batch))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, currency,
		name, value, threshold, source, expires_at)
		SELECT id, $2, issuer, kind, branch_id, currency, name, value, threshold, source, now() + interval '7 days'
		FROM coupon_batches WHERE id=$1 RETURNING id`, batch, cust).Scan(&coupon))
	o := s.book(t, phone, s.at(2, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]},
		app.ServiceLineInput{Guest: 1, ItemID: s.colour})
	noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "preview arrived", o.ID)
	adj := &app.Adjust{PercentBP: 1000, Reason: "老顾客"}
	pv, err := a.PreviewServiceCheckout(ctx, o.ID, []int64{coupon}, adj)
	noErr(t, err)
	if len(pv.Applied) != 1 || pv.Applied[0].ID != coupon || pv.Totals.Total >= 145000 || pv.Totals.StaffDiscount == 0 {
		t.Fatalf("preview %+v", pv)
	}
	total := pv.Totals.Total
	noErr(t, a.PayService(ctx, o.ID, app.ServicePayInput{CouponIDs: []int64{coupon}, CloseInput: app.CloseInput{
		ExpectedManifest: o.ManifestVersion, AmountReceived: total, PayType: "cash", ExpectedTotal: &total, Adjust: adj}}, s.staff0()))
	o = s.order(t, o.ID)
	if o.Totals.Total != total || o.Service.Status != app.SvcDone {
		t.Fatalf("paid %d, previewed %d (%s)", o.Totals.Total, total, o.Service.Status)
	}
	checked(t, "preview paid", o.ID)
}
