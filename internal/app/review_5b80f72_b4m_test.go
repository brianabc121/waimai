package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 4 (who may do and see what), the second part:
// services, parcels, staff, chat, groups, the message assistant.

// B14-12: "I'm here" on the store's page does not open a booked table: its
// time and its charge start at the desk.
func TestGuestDoesNotOpenABookedTable(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	var item int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT i.id FROM menu_items i JOIN menu_item_resource_kinds x ON x.item_id = i.id
		WHERE x.kind_id=$1 AND i.book_shape='timed'`, s.kind).Scan(&item))
	cid, phone := customer(t)
	out, err := testApp.StaffBook(ctx, s.branchID, uniq("sb"), app.BookingInput{Start: now.Add(150 * time.Minute), Force: true,
		Member: app.MemberInput{Phone: phone, Name: "Ken", Source: "phone"},
		Lines:  []app.ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: s.rooms["台球2"]}}}, s.staff0())
	noErr(t, err)
	o := s.order(t, out.OrderID)
	checked(t, "booked", o.ID)

	wantCode(t, testApp.CustomerArrive(ctx, s.slug, cid, o.ID), "TABLE_AT_DESK")
	var running int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM timed_sessions WHERE order_id=$1 AND state <> 'planned'`, o.ID).Scan(&running))
	if o = s.order(t, o.ID); o.Service.Status != app.SvcBooked || running != 0 {
		t.Fatalf("after the guest's tap: %s, %d stretches started", o.Service.Status, running)
	}
	// the desk opens it when the guest is there
	noErr(t, s.timed(t, o, "start", ""))
	checked(t, "opened at the desk", o.ID)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM timed_sessions WHERE order_id=$1 AND state='running'`, o.ID).Scan(&running))
	if running != 1 {
		t.Fatalf("opened at the desk: %d running", running)
	}
}

// B14-13: one taken off the store's people writes no more records of their
// old lines, nor takes the guests' photos away.
func TestFormerStaffCannotRewriteRecords(t *testing.T) {
	s := newHairShop(t)
	s.inDaytime(t)
	ctx := context.Background()
	_, phone := customer(t)
	o := s.book(t, phone, time.Now().Add(time.Hour).Truncate(15*time.Minute).Add(15*time.Minute), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	line := lineFor(t, o, s.cut, 1)
	if line.Svc == nil || line.Svc.StaffID == nil {
		t.Fatalf("no one on the line: %+v", line.Svc)
	}
	// the rider serves here too, as the one on the line
	_, err := testApp.DB.Exec(ctx, `UPDATE service_staff SET user_id=$2 WHERE id=$1`, *line.Svc.StaffID, s.rider1)
	noErr(t, err)
	_, err = testApp.StaffSaveMyRecord(ctx, s.rider1, line.ID, app.RecordInput{Note: "染发前", PhotoConsent: true})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE service_staff SET active=false WHERE id=$1`, *line.Svc.StaffID)
	noErr(t, err)
	_, err = testApp.StaffSaveMyRecord(ctx, s.rider1, line.ID, app.RecordInput{Note: "改掉", PhotoConsent: false})
	wantCode(t, err, "NOT_FOUND")
	_, err = testApp.StaffAddMyRecordPhoto(ctx, s.rider1, line.ID, "before", app.Upload{Data: []byte{0xFF, 0xD8, 0xFF}})
	wantCode(t, err, "NOT_FOUND")
}

// B14-16: an order's link reads and writes the cards on its own lines; all
// the number's cards at the store only when signed in with that number.
func TestOrderLinkReadsItsOwnCards(t *testing.T) {
	s := newSvcShop(t)
	ctx := context.Background()
	noErr(t, testApp.SetServiceIndustry(ctx, s.branchID, "pet"))
	s.person(t, "Ann", "", "f")
	bath := s.service(t, 0, app.ItemInput{Name: "洗澡", Price: 50000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1, OnlineBookable: true}})
	_, phone := customer(t)
	first := s.book(t, phone, s.at(1, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: bath, CardName: "豆豆"})
	second := s.book(t, phone, s.at(2, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: bath, CardName: "花花"})
	all, err := testApp.StaffOrderCards(ctx, first.ID)
	noErr(t, err)
	if len(all.Cards) != 2 {
		t.Fatalf("the store sees both: %d", len(all.Cards))
	}
	doudou := *all.Lines[0].CardID

	names := func(oc *app.OrderCards) []string {
		out := []string{}
		for _, c := range oc.Cards {
			out = append(out, c.Name)
		}
		return out
	}
	link := s.tokens[second.ID]
	oc, err := testApp.OrderCardsByToken(ctx, link, "")
	noErr(t, err)
	if !eqStrings(names(oc), []string{"花花"}) {
		t.Fatalf("by the link alone: %v", names(oc))
	}
	if oc, err = testApp.OrderCardsByToken(ctx, link, "+639000000000"); err != nil || len(oc.Cards) != 1 {
		t.Fatalf("signed in with another number: %v %v", err, oc)
	}
	if oc, err = testApp.OrderCardsByToken(ctx, link, phone); err != nil || len(oc.Cards) != 2 {
		t.Fatalf("signed in with the order's number: %v %v", err, oc)
	}
	line := second.Items[0].ID
	_, err = testApp.SaveOrderCardByToken(ctx, link, "", doudou, line, app.CardInput{})
	wantCode(t, err, "NOT_FOUND")
	_, err = testApp.SaveOrderCardByToken(ctx, link, phone, doudou, line, app.CardInput{})
	noErr(t, err)
	checked(t, "doudou on the second", second.ID)
}

// B15b-12: posts at two warehouses keep the person to both; a post at every
// warehouse to none, whichever comes first.
func TestParcelScopeOfSeveralPosts(t *testing.T) {
	w1, w2, p1 := int64(11), int64(12), int64(21)
	scope := func(posts ...app.Post) app.ParcelScope {
		u := &app.User{Roles: []app.BranchRole{{BranchID: 7, Role: "staff", Posts: posts}}}
		return u.ParcelScope(7)
	}
	if sc := scope(app.Post{Kind: app.PostWarehouse, WarehouseID: &w1}, app.Post{Kind: app.PostWarehouse, WarehouseID: &w2}); !eqInts(sc.WarehouseIDs, []int64{w1, w2}) ||
		!sc.InWarehouse(w1) || !sc.InWarehouse(w2) || sc.InWarehouse(99) {
		t.Fatalf("two warehouses: %+v", sc)
	}
	for _, posts := range [][]app.Post{
		{{Kind: app.PostWarehouse, WarehouseID: &w1}, {Kind: app.PostWarehouse}},
		{{Kind: app.PostWarehouse}, {Kind: app.PostWarehouse, WarehouseID: &w1}},
	} {
		if sc := scope(posts...); !sc.Warehouse || len(sc.WarehouseIDs) != 0 || !sc.InWarehouse(w2) {
			t.Fatalf("one warehouse and every one: %+v", sc)
		}
	}
	if sc := scope(app.Post{Kind: app.PostPickup, PointID: &p1}, app.Post{Kind: app.PostPickup}); len(sc.PointIDs) != 0 {
		t.Fatalf("one point and every one: %+v", sc)
	}
}

func eqInts(a, b []int64) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// B15b-16: the customer's parcels list the photos they may open, not the
// screenshot someone sent to claim the parcel.
func TestCustomerParcelsLeaveClaimPhotosOut(t *testing.T) {
	s := newParcelShop(t)
	ctx := context.Background()
	c := s.join(t, "Bea")
	p := s.stored(t, c, 900, 0, 0)
	for _, kind := range []string{"outside", "claim"} {
		_, err := testApp.DB.Exec(ctx, `INSERT INTO parcel_photos (branch_id, parcel_id, kind, image) VALUES ($1, $2, $3, '\xffd8ff')`,
			s.branchID, p, kind)
		noErr(t, err)
	}
	mine, err := testApp.MyParcels(ctx, s.slug, "", c.phone)
	noErr(t, err)
	for _, x := range mine.Parcels {
		if x.ID != p {
			continue
		}
		if len(x.Photos) != 1 || x.Photos[0].Kind != "outside" {
			t.Fatalf("the customer's photos: %+v", x.Photos)
		}
		return
	}
	t.Fatalf("the parcel is not listed: %+v", mine.Parcels)
}

// B16-10: where the store has the owner decide a kind, a manager filling
// one in for someone does not approve it: it waits for the owner.
func TestFiledRequestWaitsForTheOwner(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	sick := f.typeID(t, "sick")
	st, err := a.RequestSettingsOf(ctx, f.s.branchID)
	noErr(t, err)
	st.Kinds["leave"] = app.RequestKindSetting{On: true, Approver: "owner"}
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, *st)
	noErr(t, err)

	filed, err := a.NewRequest(ctx, f.mgr, app.RequestInput{BranchID: f.s.branchID, UserID: f.chengID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: f.day(0)}}, now)
	noErr(t, err)
	if filed.Status != "pending" || filed.FiledBy != "老王" {
		t.Fatalf("filed by the manager: %s by %q", filed.Status, filed.FiledBy)
	}
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, filed.ID, "approve", "", now)
	wantCode(t, err, "CANNOT_DECIDE")
	r, err := a.DecideRequest(ctx, f.owner, f.s.branchID, filed.ID, "approve", "", now)
	noErr(t, err)
	if r.Status != "approved" {
		t.Fatalf("the owner's: %s", r.Status)
	}
	// filled in by the owner: approved at once, as before
	own, err := a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: f.day(2)}}, now)
	noErr(t, err)
	if own.Status != "approved" {
		t.Fatalf("filed by the owner: %s", own.Status)
	}
}

// B16-11: giving a shift to someone who does not work at the store is
// refused as that, before anything is said of whether they are free then.
func TestGiveShiftOnlyToAColleague(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 1, Who: lin, Shifts: packDay}))
	m := f.monday(3).Format("2006-01-02")
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	_, err := a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)
	my, err := a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	noErr(t, err)
	monLin := mineOn(t, my, m)
	// someone of another store, with a shift of their own at the same time
	other := newStore(t, true)
	outsider := userByLogin(t, other.ownerName)
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, start_min, end_min, starts_at, ends_at)
		SELECT branch_id, monday, day, $2, start_min, end_min, starts_at, ends_at FROM rota_shifts WHERE id=$1`, monLin.ID, outsider.ID)
	noErr(t, err)
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: monLin.ID, To: outsider.ID}}, now)
	wantCode(t, err, "VALIDATION")
	var ae *app.Error
	if errors.As(err, &ae) && ae.Details != nil {
		t.Fatalf("told about the outsider: %+v", ae.Details)
	}
}

// B16-19: a bonus the owner has not confirmed is not the person's yet: not
// to sign for, nor its photos, nor its words in another language.
func TestUnconfirmedBonusStaysHidden(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	b, err := f.give(f.mgr, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Facts: "一个人顶了两个人的班",
		Amount: 1000, How: "payroll"}, now)
	noErr(t, err)
	if b.State != "confirm" {
		t.Fatalf("waits for the owner: %s", b.State)
	}
	var file int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO staff_action_files (action_id, branch_id, image) VALUES ($1, $2, '\xffd8ff') RETURNING id`,
		b.ID, f.s.branchID).Scan(&file))
	_, err = a.AckStaffAction(ctx, f.lin, b.ID, now)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.TranslateStaffAction(ctx, f.lin, b.ID, "en", now)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.StaffActionFileOf(ctx, f.lin, file)
	wantCode(t, err, "NOT_FOUND")
	var seen bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT seen_at IS NOT NULL FROM staff_actions WHERE id=$1`, b.ID).Scan(&seen))
	if seen {
		t.Fatal("marked seen before the owner confirmed it")
	}
	// confirmed, it is theirs
	_, err = a.ConfirmStaffAction(ctx, f.owner, f.s.branchID, b.ID, true, "", now)
	noErr(t, err)
	_, err = a.StaffActionFileOf(ctx, f.lin, file)
	noErr(t, err)
	_, err = a.AckStaffAction(ctx, f.lin, b.ID, now)
	noErr(t, err)
}

// B16-20: the doctor's note of a leave taken back goes after the store's
// days, as that of a leave decided does.
func TestProofOfAWithdrawnLeaveGoes(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	sick := f.typeID(t, "sick")
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: f.day(5), To: f.day(5)}}, now)
	noErr(t, err)
	_, err = a.AddRequestFile(ctx, f.lin, r.ID, app.Upload{Data: tinyJPEG})
	noErr(t, err)
	noErr(t, a.WithdrawRequest(ctx, f.lin, r.ID, now))
	purged := func() bool {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM staff_request_files WHERE request_id=$1 AND purged_at IS NOT NULL`, r.ID).Scan(&n))
		return n == 1
	}
	_, err = a.RemindRequestsAt(ctx, now.AddDate(0, 0, 89))
	noErr(t, err)
	if purged() {
		t.Fatal("gone before the store's 90 days")
	}
	_, err = a.RemindRequestsAt(ctx, now.AddDate(0, 0, 91))
	noErr(t, err)
	if !purged() {
		t.Fatal("kept after the store's 90 days")
	}
}

// B16-21: a manager reads the leave record of the store's staff, not of
// someone working at another store of the merchant, nor of a fellow
// manager; the owner reads the managers' too.
func TestLeaveRecordOfTheStoresStaff(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	_, err := a.LeaveRecord(ctx, f.mgr, f.s.branchID, f.linID)
	noErr(t, err)
	// another store of the merchant, and someone only there
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.s.branchID).Scan(&merchant))
	b2, err := a.CreateBranch(ctx, adminActor(t), merchant, app.BranchInput{Name: "二店", Slug: uniq("b2")})
	noErr(t, err)
	there, err := a.CreateStaff(ctx, b2, app.NewUser{Username: uniq("there"), Password: "password1", DisplayName: "二店小李", Role: "cashier"})
	noErr(t, err)
	_, err = a.LeaveRecord(ctx, f.mgr, f.s.branchID, there)
	wantCode(t, err, "NOT_FOUND")
	mgr2, err := a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: uniq("mgr2"), Password: "password1", DisplayName: "老李", Role: "manager"})
	noErr(t, err)
	_, err = a.LeaveRecord(ctx, f.mgr, f.s.branchID, mgr2)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.LeaveRecord(ctx, f.owner, f.s.branchID, mgr2)
	noErr(t, err)
	_, err = a.LeaveRecord(ctx, f.mgr, f.s.branchID, f.mgr.ID)
	noErr(t, err)
}

// B17b-3: a manual's or an exam's rules name the merchant's people and
// stations only; another's are refused, and named by no one.
func TestTrainingRulesNameTheMerchantsOwn(t *testing.T) {
	ctx, a := context.Background(), testApp
	ts := newTrainingStore(t)
	other := newTrainingStore(t)
	m, err := a.CreateTrainingManual(ctx, ts.owner, ts.branchID, app.NewTrainingInput{Title: "开店", Start: "steps"})
	noErr(t, err)
	stranger := []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(other.cook.ID, 10)}}
	alien := []app.TrainingRule{{Target: "post", Ref: "station:" + strconv.FormatInt(other.station, 10)}}
	for _, rules := range [][]app.TrainingRule{stranger, alien} {
		in := again(m)
		in.Rules = rules
		_, err = a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, in)
		wantCode(t, err, "VALIDATION")
		ein := examInput("考试", app.ExamScope{Manual: 0, N: 2})
		ein.Rules = rules
		_, err = a.SaveTrainingExam(ctx, ts.owner, ts.branchID, 0, ein)
		wantCode(t, err, "VALIDATION")
	}
	in := again(m)
	in.Rules = []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10)},
		{Target: "post", Ref: "station:" + strconv.FormatInt(ts.station, 10)}}
	m, err = a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, in)
	noErr(t, err)
	if len(m.Rules) != 2 || m.Rules[0].Name != ts.cook.DisplayName || m.Rules[1].Name != "炒锅" {
		t.Fatalf("the store's own: %+v", m.Rules)
	}
	// one saved before: named by no one
	_, err = a.DB.Exec(ctx, `UPDATE training_rules SET ref=$2 WHERE manual_id=$1 AND target='user'`, m.ID, strconv.FormatInt(other.cook.ID, 10))
	noErr(t, err)
	m, err = a.TrainingManual(ctx, ts.owner, ts.branchID, m.ID)
	noErr(t, err)
	for _, r := range m.Rules {
		if r.Target == "user" && r.Name != "" {
			t.Fatalf("another merchant's cook named: %q", r.Name)
		}
	}
}

// B19-13: someone of the store kept to some brands opens the pictures of
// those brands' groups only.
func TestGroupPicturesKeepToTheBrand(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	main, err := a.MainBrandID(ctx, s.branchID)
	noErr(t, err)
	hd, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("HD"), Delivery: true, MallVisible: true})
	noErr(t, err)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{BrandID: hd.ID, Speak: &everyone})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	pic, err := a.CustomerGroupImage(ctx, ann, gid, app.Upload{Data: append(slices.Clone(tinyJPEG), 'k'),
		By: app.UploadActor{Type: "customer", ID: ann}})
	noErr(t, err)
	name := uniq("c")
	cid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "收银", Role: "cashier"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET brand_ids=$3 WHERE branch_id=$1 AND user_id=$2`, s.branchID, cid, []int64{main})
	noErr(t, err)
	_, err = a.GroupImageFor(ctx, pic.Token, app.FileViewer{Staff: userByLogin(t, name)}, false)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET brand_ids=$3 WHERE branch_id=$1 AND user_id=$2`, s.branchID, cid, []int64{hd.ID})
	noErr(t, err)
	_, err = a.GroupImageFor(ctx, pic.Token, app.FileViewer{Staff: userByLogin(t, name)}, false)
	noErr(t, err)
	_, err = a.GroupImageFor(ctx, pic.Token, app.FileViewer{Staff: owner}, false)
	noErr(t, err)
}

// B20-7: a card its viewer may not see says nothing of what it is: an
// order's kind, a platform coupon's name, value and where it works.
func TestUnseenCardsSayNothing(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	stranger, _ := customer(t)
	other := newStore(t, false)
	for _, v := range []app.CardViewer{{Kind: "customer", CustomerID: stranger}, {Kind: "store", BranchID: other.branchID}} {
		cs, err := a.CardViews(ctx, v, []app.CardRef{{K: "order", N: o.OrderNo}}, "zh")
		noErr(t, err)
		if c := cs[0]; c.State != "invalid" || c.OrderKind != "" || c.PublicNo != "" || c.Total != 0 {
			t.Fatalf("%s sees someone else's order: %+v", v.Kind, c)
		}
	}
	admin := adminActor(t)
	prov := uniq("Province ")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', country='Philippines', province=$2 WHERE id=$1`, s.branchID, prov)
	noErr(t, err)
	batch, err := a.SavePlatformBatch(ctx, admin, 0, app.CouponBatchInput{Name: "补偿券", Value: 500, ValidDays: 7,
		Source: "manual", CountryCode: "PH", Province: prov, Budget: ptr(int64(1000))})
	noErr(t, err)
	defer func() { _ = a.SetPlatformBatchStatus(ctx, admin, batch, "ended") }()
	for _, v := range []app.CardViewer{{Kind: "customer", CustomerID: stranger}, {Kind: "store", BranchID: s.branchID}} {
		cs, err := a.CardViews(ctx, v, []app.CardRef{{K: "pcoupon", ID: batch}}, "zh")
		noErr(t, err)
		if c := cs[0]; c.State != "invalid" || c.Name != "" || c.Value != 0 || c.Where != "" {
			t.Fatalf("%s sees a coupon not theirs: %+v", v.Kind, c)
		}
	}
}

// B21-4: a scheduled message stays with the brand it was made for: moving
// it to another brand's groups is refused (it would run and be listed under
// the first, its offers checked against it).
func TestScheduleStaysWithItsBrand(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	hd, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("HD"), Delivery: true, MallVisible: true})
	noErr(t, err)
	mine, _, _ := newGroup(t, s, owner, app.GroupIn{})
	theirs, _, _ := newGroup(t, s, owner, app.GroupIn{BrandID: hd.ID})
	all := []int{1, 2, 3, 4, 5, 6, 7}
	id, err := a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{mine}, At: "10:00", Weekdays: all,
		What: app.ScheduleWhat{Kind: "text", Body: "早上好"}})
	noErr(t, err)
	_, err = a.SaveGroupSchedule(ctx, s.branchID, owner, id, app.GroupScheduleIn{BrandID: hd.ID, GroupIDs: []int64{theirs}, At: "10:00",
		Weekdays: all, What: app.ScheduleWhat{Kind: "text", Body: "早上好"}})
	wantCode(t, err, "VALIDATION")
	// the page sends no brand, or its own: changed as before
	_, err = a.SaveGroupSchedule(ctx, s.branchID, owner, id, app.GroupScheduleIn{GroupIDs: []int64{mine}, At: "11:00", Weekdays: all,
		What: app.ScheduleWhat{Kind: "text", Body: "中午好"}})
	noErr(t, err)
	var brand int64
	var groups []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT brand_id, group_ids FROM group_schedules WHERE id=$1`, id).Scan(&brand, &groups))
	if !slices.Equal(groups, []int64{mine}) {
		t.Fatalf("the schedule's groups: %v (brand %d)", groups, brand)
	}
}

// B21-8: one who left a group (or was put out) may report the group and
// what was said while they were in it, not what came after.
func TestLeftCustomerReportsOnlyWhatTheySaw(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	before := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "今天上新品"})
	noErr(t, a.LeaveGroup(ctx, ann, gid))
	after := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "明天也有"})
	wantCode(t, a.ReportInGroup(ctx, ann, gid, app.GroupReportIn{Seq: after.Seq, Reason: "spam"}), "NOT_MEMBER")
	noErr(t, a.ReportInGroup(ctx, ann, gid, app.GroupReportIn{Seq: before.Seq, Reason: "spam"}))
	noErr(t, a.ReportInGroup(ctx, ann, gid, app.GroupReportIn{Reason: "scam"}))
	noErr(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: after.Seq, Reason: "spam"}))
}

// B21-18: a customer @-ing the store is pushed to the staff of the group's
// brand, not to those who work on another brand only.
func TestGroupCallGoesToTheBrandsStaff(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	main, err := a.MainBrandID(ctx, s.branchID)
	noErr(t, err)
	hd, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("HD"), Delivery: true, MallVisible: true})
	noErr(t, err)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{BrandID: hd.ID, Speak: &everyone})
	// each on a phone of its own kind, to tell the pushes apart
	cashier := func(brand int64, platform string) {
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("c"), Password: "password1", DisplayName: "收银", Role: "cashier"})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET brand_ids=$3 WHERE branch_id=$1 AND user_id=$2`, s.branchID, id, []int64{brand})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, $2, $3)`, id, platform, uniq("tok"))
		noErr(t, err)
	}
	cashier(main, "android")
	cashier(hd.ID, "ios")
	ours, other := &fakePush{}, &fakePush{}
	a.Push = map[string]app.PushSender{"ios": ours, "android": other}
	defer func() { a.Push = nil }()
	ann := eater(t, s)
	joinGroup(t, ann, code)
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "老板在吗", AtStore: true})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='group_alert' AND status='pending' AND (payload->>'group_id')::bigint=$1`, gid)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	tag := fmt.Sprintf("grp-%d", gid)
	count := func(f *fakePush) int {
		return len(slices.DeleteFunc(f.take(), func(m app.PushMessage) bool { return m.Tag != tag }))
	}
	if o, x := count(ours), count(other); o != 1 || x != 0 {
		t.Fatalf("the call goes to the brand's staff: ours %d, the other brand's %d", o, x)
	}
}
