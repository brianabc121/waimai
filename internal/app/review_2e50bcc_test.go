package app_test

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// Review 2e50bcc H01: one who works at store A and store B as a cashier: A's
// manager or owner, who cannot manage them at B, cannot change the account
// (password, name, number, turning it off), which reaches B. What only
// concerns A still can; so can one who manages them at both stores, and the
// person themselves.
func TestAccountChangeNeedsEveryStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	storeA, storeB := newStore(t, true), newStore(t, true)
	xname := uniq("x")
	x, err := a.CreateStaff(ctx, storeA.branchID, app.NewUser{Username: xname, Password: "password1", DisplayName: "X", Role: "cashier"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'staff')`, x, storeB.branchID)
	noErr(t, err)
	mname := uniq("m")
	_, err = a.CreateStaff(ctx, storeA.branchID, app.NewUser{Username: mname, Password: "password1", DisplayName: "M", Role: "manager"})
	noErr(t, err)
	manager, ownerA := userByLogin(t, mname), userByLogin(t, storeA.ownerName)
	str := func(v string) *string { return &v }
	off := false

	for _, by := range []*app.User{manager, ownerA} {
		wantCode(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password9", by), "ELSEWHERE")
		wantCode(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{Active: &off}, by), "ELSEWHERE")
		wantCode(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{Phone: str("09170000001")}, by), "ELSEWHERE")
		wantCode(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{DisplayName: str("XX")}, by), "ELSEWHERE")
	}
	// the old password still signs in at both stores
	_, _, err = a.Login(ctx, xname, "password1")
	noErr(t, err)
	// what is only store A's: the posts there, the form saved unchanged
	b := staffOf(t, storeA.branchID, x)
	noErr(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{Username: str(b.Username), DisplayName: str(b.DisplayName),
		Phone: str(b.Phone), Posts: &[]app.PostInput{{Kind: "packing"}}}, manager))
	// the person changes their own
	self := userByLogin(t, xname)
	// (with the password they have now: review 5b80f72 B12a-7)
	noErr(t, a.ChangeOwnPassword(ctx, storeA.branchID, "password7", app.OwnPassword{Current: "password1"}, self))
	_, _, err = a.Login(ctx, xname, "password7")
	noErr(t, err)
	noErr(t, a.ChangeOwnPassword(ctx, storeA.branchID, "password1", app.OwnPassword{Current: "password7"}, self))

	// one who manages them at B too may: as B's manager (a cashier there
	// is theirs to manage) or as B's owner
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'manager')`, manager.ID, storeB.branchID)
	noErr(t, err)
	noErr(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password8", userByLogin(t, mname)))
	_, _, err = a.Login(ctx, xname, "password8")
	noErr(t, err)
	// a manager at B whom B's owner did not let manage staff may not
	_, err = a.DB.Exec(ctx, `INSERT INTO branch_role_perms (branch_id, role, perms) VALUES ($1, 'manager', '{order.view}')
		ON CONFLICT (branch_id, role) DO UPDATE SET perms = EXCLUDED.perms`, storeB.branchID)
	noErr(t, err)
	wantCode(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password6", userByLogin(t, mname)), "ELSEWHERE")
}

// Review 2e50bcc M01: one who works on some brands checks the online
// payments and removes the platform statements of those brands only; a batch
// with another brand's payment in it changes nothing.
func TestReconcileWritesKeepToBrands(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	gcash := payPH(t, s)
	main, err := a.MainBrandID(ctx, s.branchID)
	noErr(t, err)
	other, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("RW"), Delivery: true})
	noErr(t, err)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")

	paid := func(name string) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		bill, err := a.OpenTable(ctx, tbl, 1, nil, s.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 2}), s.staff)
		noErr(t, err)
		bill = finishKitchen(t, bill)
		bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: "online", PayChannelID: gcash,
			ExpectedManifest: bill.Order.ManifestVersion}, s.staff)
		noErr(t, err)
		return bill.Order
	}
	o1, o2 := paid("B1"), paid("B2")
	if o1.BrandID != main {
		t.Fatalf("the table's order is the main brand's: %d", o1.BrandID)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET brand_id=$2 WHERE id=$1`, o2.ID, other.ID)
	noErr(t, err)
	checks := func() map[int64]string {
		l, err := a.OnlinePayments(ctx, s.branchID, nil, today, today, 0, "")
		noErr(t, err)
		out := map[int64]string{}
		for _, p := range l {
			out[p.OrderID] = p.Status
		}
		return out
	}
	mine := []int64{other.ID}
	wantCode(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o1.ID}, "ok", "", s.staff, mine), "BRAND_FORBIDDEN")
	wantCode(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o2.ID, o1.ID}, "ok", "", s.staff, mine), "BRAND_FORBIDDEN")
	if c := checks(); c[o1.ID] != "" || c[o2.ID] != "" {
		t.Fatalf("a refused batch changed something: %v", c)
	}
	noErr(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o2.ID, o2.ID}, "ok", "", s.staff, mine))
	if c := checks(); c[o1.ID] != "" || c[o2.ID] != "ok" {
		t.Fatalf("their own brand's payment: %v", c)
	}
	// and taking a check back is a change like any other
	wantCode(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o1.ID}, "", "", s.staff, mine), "BRAND_FORBIDDEN")
	noErr(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o1.ID, o2.ID}, "ok", "", s.staff, nil))

	// a delivery platform's statement of the main brand
	grab := grabFor(t, s)
	amt := int64(10000)
	noErr(t, a.SavePlatformPayout(ctx, s.branchID, app.PlatformPayoutInput{PlatformID: grab, BrandID: main, From: today, To: today, Amount: &amt}, s.staff))
	var payout int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM platform_payouts WHERE branch_id=$1`, s.branchID).Scan(&payout))
	wantCode(t, a.DeletePlatformPayout(ctx, s.branchID, payout, s.staff, mine), "BRAND_FORBIDDEN")
	noErr(t, a.DeletePlatformPayout(ctx, s.branchID, payout, s.staff, []int64{main}))
	wantCode(t, a.DeletePlatformPayout(ctx, s.branchID, payout, s.staff, nil), "NOT_FOUND")

	// review 2e50bcc N2: another brand's order does not name its customer
	_, err = a.ChatCustomerOfOrder(ctx, s.branchID, o1.ID, mine)
	wantCode(t, err, "BRAND_FORBIDDEN")
	_, err = a.ChatCustomerOfOrder(ctx, s.branchID, o2.ID, mine)
	wantCode(t, err, "CHAT_NO_ACCOUNT")
}

// docs/PRICING_CHECK.md sample S35 (review 2e50bcc M03): the platform's
// monthly statement of a month the worker missed is written when it runs
// again. Three months ago: two pickups with platform coupons of 5.00 and
// 3.00; two months ago: one with 4.00, whose statement was written then and
// paid; fourteen months ago: one with 2.00, past the twelve months looked at.
//
//	three months ago: a new statement, 2 orders, 8.00 (5.00 + 3.00)
//	two months ago: the paid statement as it was, 1 order, 4.00, paid
//	fourteen months ago: none
//	run again: nothing more
func TestPricingSampleS35_MissedMonthWritten(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	// the middle of the store's month, n months before this one
	monthAgo := func(n int) string {
		return fmt.Sprintf(`((date_trunc('month', now() AT TIME ZONE '%[1]s') - interval '%[2]d months' + interval '10 days') AT TIME ZONE '%[1]s')`,
			b.Timezone, n)
	}
	completed := func(coupon int64, months int) int64 {
		t.Helper()
		cust, phone := customer(t)
		pf := s.give(t, cust, app.CouponPlatformFree, coupon, 0, 30)
		q := s.quoteAs(t, phone, "pickup", &[]int64{pf})
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		checked(t, fmt.Sprintf("S35 %d months ago", months), p.OrderID)
		_, err = a.DB.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', fulfillment_status='picked_up',
			completed_at=`+monthAgo(months)+`, created_at=LEAST(created_at, `+monthAgo(months)+`) WHERE id=$1`, p.OrderID)
		noErr(t, err)
		return p.OrderID
	}
	completed(500, 3)
	completed(300, 3)
	completed(400, 2)
	completed(200, 14)
	// what the worker wrote two months ago
	_, err = a.DB.Exec(ctx, `INSERT INTO platform_settlements (branch_id, month, currency, orders, amount)
		VALUES ($1, (date_trunc('month', now() AT TIME ZONE $2) - interval '2 months')::date, $3, 1, 400)`,
		s.branchID, b.Timezone, b.Currency)
	noErr(t, err)

	type row struct {
		ago            int
		orders, amount int64
		booked         bool
	}
	mine := func() []row {
		t.Helper()
		rows, err := a.DB.Query(ctx, `SELECT (extract(year FROM age(date_trunc('month', now() AT TIME ZONE $2)::date, month)) * 12
				+ extract(month FROM age(date_trunc('month', now() AT TIME ZONE $2)::date, month)))::int, orders, amount, booked_at IS NOT NULL
			FROM platform_settlements WHERE branch_id=$1 ORDER BY month`, s.branchID, b.Timezone)
		noErr(t, err)
		defer rows.Close()
		var out []row
		for rows.Next() {
			var r row
			noErr(t, rows.Scan(&r.ago, &r.orders, &r.amount, &r.booked))
			out = append(out, r)
		}
		noErr(t, rows.Err())
		return out
	}
	// neither is booked: a statement is the month's summary, and what the
	// coupons took off its orders is in the merchant's balance order by order
	// (docs/PLATFORM_FEE_DESIGN.md §13.7; the orders above, completed by hand,
	// are put there by this round of the worker)
	want := []row{{3, 2, 800, false}, {2, 1, 400, false}}
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	if got := mine(); !slices.Equal(got, want) {
		t.Fatalf("statements %+v, hand-worked %+v", got, want)
	}
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	if got := mine(); !slices.Equal(got, want) {
		t.Fatalf("run again: %+v, hand-worked %+v", got, want)
	}
}

// Review 2e50bcc M04: the cleaning of uploads runs in one worker at a time;
// and a worker that read a file before another moved it to the trash leaves
// the trash alone, so the file can still be brought back.
func TestUploadCleanupOneAtATime(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	m := useMem(t)
	url, err := a.AddImage(ctx, app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, realJPEG(t, 20, 20))
	noErr(t, err)
	tok := token(url)
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token=$1`, tok)
	noErr(t, err)
	inTrash := func() bool { return m.Has(storage.Private, "trash/public/p/"+tok+".jpg") }

	// another worker is cleaning: this one does nothing
	conn, err := a.DB.Acquire(ctx)
	noErr(t, err)
	_, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('upload_clean'))`)
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	if st := uploadState(t, tok); st != "ready" {
		t.Fatalf("cleaned while another worker was at it: %s", st)
	}
	_, err = conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('upload_clean'))`)
	noErr(t, err)
	conn.Release()

	// a second worker read the file before the first trashed it
	done, err := a.TrashUploadLate(ctx, tok, func() { noErr(t, a.CleanUploads(ctx)) })
	noErr(t, err)
	if done || uploadState(t, tok) != "trashed" || !inTrash() {
		t.Fatalf("the late worker: done %v, state %s, in the trash %v", done, uploadState(t, tok), inTrash())
	}
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM uploads WHERE token=$1`, tok).Scan(&id))
	noErr(t, a.RestoreUpload(ctx, id))
	if uploadState(t, tok) != "ready" || !m.Has(storage.Public, "p/"+tok+".jpg") {
		t.Fatal("the file did not come back from the trash")
	}
}

// Review 2e50bcc M06: a person's page kept for a while is made again once
// they change who may see it, or leave.
func TestPersonPageFollowsPrivacy(t *testing.T) {
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	open := app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true}
	_, err := a.SavePrivacy(ctx, cust, open)
	noErr(t, err)
	handle := handleOf(t, cust)
	h := pageAt(t, a, "/u/"+handle)
	if h.Status != 200 || !a.PageCurrent(ctx, h) {
		t.Fatalf("a page just made: %d %v", h.Status, a.PageCurrent(ctx, h))
	}
	// the same settings saved again: still current
	_, err = a.SavePrivacy(ctx, cust, open)
	noErr(t, err)
	if !a.PageCurrent(ctx, h) {
		t.Fatal("nothing changed, yet the page is made again")
	}
	shut := open
	shut.Visibility = "self"
	_, err = a.SavePrivacy(ctx, cust, shut)
	noErr(t, err)
	if a.PageCurrent(ctx, h) {
		t.Fatal("the page kept from before the person closed it is still served")
	}
	h = pageAt(t, a, "/u/"+handle)
	if !a.PageCurrent(ctx, h) || h.Robots != "noindex" {
		t.Fatalf("made again: %v %q", a.PageCurrent(ctx, h), h.Robots)
	}
	no := false
	_, err = a.SavePrivacy(ctx, cust, app.Privacy{Visibility: "self", Search: &no})
	noErr(t, err)
	if a.PageCurrent(ctx, h) {
		t.Fatal("search engines turned away, yet the page is current")
	}
	h = pageAt(t, a, "/u/"+handle)
	_, err = a.DB.Exec(ctx, `UPDATE customers SET closed_at=now() WHERE id=$1`, cust)
	noErr(t, err)
	if a.PageCurrent(ctx, h) {
		t.Fatal("the person left, yet the page is current")
	}
	if h := pageAt(t, a, "/u/"+handle); h.Status != 404 || !a.PageCurrent(ctx, h) {
		t.Fatalf("a person who left: %d", h.Status)
	}
	// pages that are not a person's are served as they were kept
	if !a.PageCurrent(ctx, pageAt(t, a, "/plaza")) {
		t.Fatal("the plaza's page")
	}
}

// Review 2e50bcc M07: a city the platform holds back (its state, closed, or
// kept out of search engines) is not merged by itself, in either direction;
// it is listed among the cities to merge, marked; merged by hand only into a
// city held back the same way.
func TestPlazaMergeKeepsRestrictions(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	admin := adminActor(t)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	big := plazaOf(t, s)
	near := newStore(t, false)
	p.cityAt(t, near, p.city+"-Held", 0.1)
	held := plazaOf(t, near)
	noErr(t, a.SetPlazaState(ctx, admin, held, app.PlazaStateIn{State: "readonly"}))
	// and a big one kept out of search engines, with a small one near it
	s2 := newStore(t, false)
	p.cityAt(t, s2, p.city+"-Off", 0.5)
	off := plazaOf(t, s2)
	for range 2 {
		x := newStore(t, false)
		p.cityAt(t, x, p.city+"-Off", 0.5)
	}
	small := newStore(t, false)
	p.cityAt(t, small, p.city+"-Small", 0.6)
	_, err := a.DB.Exec(ctx, `UPDATE plazas SET seo_plaza_off = true WHERE id=$1`, off)
	noErr(t, err)

	km := 30
	noErr(t, a.SavePlazaCountry(ctx, admin, p.cc, app.PlazaCountryIn{Mode: "open", MergeKm: &km}))
	if plazaOf(t, near) != held || plazaOf(t, small) == off {
		t.Fatal("a city held back merged by itself, or took another in")
	}
	if h := mergeHint(t, big, held); h == nil || !h.Restricted {
		t.Fatalf("the hint: %+v", h)
	}
	wantCode(t, a.MergePlazas(ctx, admin, big, []int64{held}), "PLAZA_MERGE_RESTRICTED")
	// the same state where it goes: merged, and the city stays read-only
	noErr(t, a.SetPlazaState(ctx, admin, big, app.PlazaStateIn{State: "readonly"}))
	noErr(t, a.MergePlazas(ctx, admin, big, []int64{held}))
	var state string
	noErr(t, a.DB.QueryRow(ctx, `SELECT state FROM plazas WHERE id=$1`, big).Scan(&state))
	if plazaOf(t, near) != big || state != "readonly" {
		t.Fatalf("merged by hand: %d %s", plazaOf(t, near), state)
	}
	// a state whose time is up holds nothing back: the small one goes in
	_, err = a.DB.Exec(ctx, `UPDATE plazas SET seo_plaza_off = false, state = 'strict', state_until = now() - interval '1 hour' WHERE id=$1`, off)
	noErr(t, err)
	_, err = a.AutoMergePlazas(ctx)
	noErr(t, err)
	if plazaOf(t, small) != off {
		t.Fatal("the city went back to normal but did not take the small one in")
	}
}

// Review 2e50bcc M08: a city's second-hand page lists what search engines
// are given by the same test as its counts and the sitemap: nothing of a
// city whose second-hand the platform kept out.
func TestSEOMarketCityKeepsCityOut(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.ListingsDay = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
		r.ListingsLive = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
	})
	for range 3 {
		cityStore(t, m.p, "chinese")
	}
	cc := strings.ToLower(m.p.cc)
	id, slug := citySlug(t, m.s)
	l := m.list(t, m.seller(t), "宜家三人沙发")
	c, err := a.MarketCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 1 || len(c.Listings) != 1 {
		t.Fatalf("one listing: %+v", c)
	}
	_, err = a.DB.Exec(ctx, `UPDATE plazas SET seo_market_off = true WHERE id=$1`, id)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE plazas SET seo_market_off = false WHERE id=$1`, id)
	})
	c, err = a.MarketCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 0 || len(c.Listings) != 0 {
		t.Fatalf("kept out, still listed: %+v", c)
	}
	if strings.Contains(pageAt(t, a, "/market/"+cc+"/"+slug).Body, fmt.Sprintf(`/market/%d"`, l.ID)) {
		t.Fatal("kept out, still on the page")
	}
}

// Review 2e50bcc L04: one rule for what is in a circle, the same in Go and
// in both SQL tests, across ±180° too.
func TestCircleOneRule(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	check := func(c, at app.LatLng, km float64, want bool) {
		t.Helper()
		known, row, goes, err := a.CircleHasAt(ctx, c, km, at)
		noErr(t, err)
		if known != want || row != want || goes != want {
			t.Fatalf("%v from %v, %v km: SQL %v, SQL by row %v, Go %v; want %v", at, c, km, known, row, goes, want)
		}
	}
	manila := app.LatLng{14.55, 121.0}
	cos := math.Cos(14.55 * math.Pi / 180)
	check(manila, app.LatLng{14.55, 121.0 + 99.9/111.32/cos}, 100, true)
	check(manila, app.LatLng{14.55, 121.0 + 100.1/111.32/cos}, 100, false)
	check(manila, app.LatLng{14.55 - 99.9/111.32, 121.0}, 100, true)
	check(manila, app.LatLng{14.55 - 100.1/111.32, 121.0}, 100, false)
	// Fiji: 0.7° of longitude across ±180° at 17° south is 0.7 × cos 17° × 111.32 = 74.5 km; 1.4° is 149 km
	check(app.LatLng{-17, 179.8}, app.LatLng{-17, -179.5}, 100, true)
	check(app.LatLng{-17, 179.8}, app.LatLng{-17, -178.8}, 100, false)
	check(app.LatLng{-17, -179.8}, app.LatLng{-17, 179.5}, 100, true)
	check(app.LatLng{-17, -179.8}, app.LatLng{-17, 178.8}, 100, false)
}

// Review 2e50bcc M10: the plaza measures a reader from a grid of about a
// kilometre, never from where they are to the metre.
func TestPlazaReaderOnGrid(t *testing.T) {
	for _, at := range []app.LatLng{{14.5547, 121.0244}, {-33.8688, 151.2093}, {64.1466, -21.9426}, {-17.0049, 179.9991}} {
		g := app.PlazaGrid(at)
		if math.Abs(g[0]*100-math.Round(g[0]*100)) > 1e-6 || g[1] < -180 || g[1] > 180 || metres(at[0], at[1], g[0], g[1]) > 800 {
			t.Fatalf("%v on the grid: %v (%.0f m)", at, g, metres(at[0], at[1], g[0], g[1]))
		}
		if h := app.PlazaGrid(g); math.Abs(h[0]-g[0]) > 1e-9 || math.Abs(h[1]-g[1]) > 1e-9 {
			t.Fatalf("a point of the grid is its own: %v %v", g, h)
		}
	}
	// two readers a few hundred metres apart in one cell: the same point
	if x, y := app.PlazaGrid(app.LatLng{14.5512, 121.0213}), app.PlazaGrid(app.LatLng{14.5488, 121.0181}); x != y {
		t.Fatalf("one cell, two points: %v %v", x, y)
	}
}

// Review 2e50bcc M09: what is past a city's circle is found however much is
// in it: the lists read the nearest past it, not the newest of the country.
func TestFarListsPastTheCap(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.ListingsDay = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
		r.ListingsLive = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
	})
	city := plazaOf(t, m.s)
	// a store some 155 km off in the same country, and what is there
	fs := cityStore(t, plazaPlace{cc: m.p.cc, city: m.p.city + "-Far", lat: m.p.lat + 1.4, lng: m.p.lng}, "chinese")
	ns := cityStore(t, m.p, "chinese")
	ann := m.seller(t)
	in := m.listingIn(t, ann, "远处的沙发")
	in.Lat = m.p.lat + 1.4
	farL, err := testApp.CreateListing(ctx, ann, in, uniq("k"))
	noErr(t, err)
	farJ := postJob(t, fs, waiterJob())
	// then more in the circle than a list reads (4 listings, 2 jobs)
	for i := range 5 {
		m.list(t, ann, fmt.Sprintf("近处的东西 %d", i))
	}
	for i := range 3 {
		j := waiterJob()
		j.Title = fmt.Sprintf("服务员 %d", i)
		postJob(t, ns, j)
	}
	defer app.SetCandidateCap(4)()

	lp, err := testApp.Listings(ctx, app.ListingQuery{PlazaID: city, Far: true})
	noErr(t, err)
	// the nearest past the circle first (earlier tests may have left more of the country's further off)
	if len(lp.Listings) == 0 || lp.Listings[0].ID != farL.ID {
		t.Fatalf("second-hand past the circle: %d listings, the far one %d", len(lp.Listings), farL.ID)
	}
	for _, l := range lp.Listings {
		if l.DistanceKm == nil || *l.DistanceKm <= 100 {
			t.Fatalf("in the circle, among what is past it: %d %v", l.ID, l.DistanceKm)
		}
	}
	jp, err := testApp.Jobs(ctx, app.JobQuery{PlazaID: city, Far: true})
	noErr(t, err)
	if len(jp.Jobs) == 0 || jp.Jobs[0].ID != farJ.ID {
		t.Fatalf("jobs past the circle: %d jobs, the far one %d", len(jp.Jobs), farJ.ID)
	}
	for _, j := range jp.Jobs {
		if j.DistanceM == nil || *j.DistanceM <= 100000 {
			t.Fatalf("in the circle, among what is past it: %d %v", j.ID, j.DistanceM)
		}
	}
}

// Review 2e50bcc M11 and L03: the three quick steps make a first card and
// never write over one made meanwhile; a kind of job the platform stopped
// offering stays on a card that has it, but a card cannot take it anew.
func TestSeekerCardFirstAndRetired(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	id, _ := customer(t)
	card := app.SeekerCard{Name: "小林", Wants: []string{"waiter"}, Experience: []app.SeekerExp{{Cat: "waiter", Span: "y1"}}}
	_, err := a.SaveSeekerCard(ctx, id, card, true)
	noErr(t, err)
	_, err = a.SaveSeekerCard(ctx, id, app.SeekerCard{Name: "别人", Wants: []string{"cook"}}, true)
	wantCode(t, err, "CARD_EXISTS")
	if c, err := a.SeekerCardOf(ctx, id); err != nil || c.Name != "小林" || len(c.Experience) != 1 {
		t.Fatalf("written over: %+v %v", c, err)
	}

	_, err = a.DB.Exec(ctx, `UPDATE hire_categories SET active = false WHERE code = 'waiter'`)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE hire_categories SET active = true WHERE code = 'waiter'`)
	})
	other, _ := customer(t)
	_, err = a.SaveSeekerCard(ctx, other, app.SeekerCard{Name: "新人", Wants: []string{"waiter"}}, false)
	wantCode(t, err, "VALIDATION")
	card.Intro = "做过一年服务员"
	c, err := a.SaveSeekerCard(ctx, id, card, false)
	noErr(t, err)
	if c.Intro != card.Intro || !slices.Equal(c.Wants, []string{"waiter"}) {
		t.Fatalf("the rest of a card with a retired kind: %+v", c)
	}
}

// Review 2e50bcc M13: what the translation service and the Chinese
// conversion made is of the text and of the language it was written in.
// Once either changes, customers read the original (or a person's own
// translation) until the job has made it again; rows made before the
// language counted are still taken while the text is the same.
func TestTranslationsFollowTheText(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, false)
	a := app.New(testApp.DB, "test-secret")
	a.Translator = &markTranslator{}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET notice='今天休息' WHERE id=$1`, s.branchID)
	noErr(t, err)
	var group, banner int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO queue_groups (branch_id, letter, label, min_people, max_people) VALUES ($1,'A','靠窗小桌',1,2) RETURNING id`,
		s.branchID).Scan(&group))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO mall_banners (title, subtitle, sort, active) VALUES ('新店开业', '', 98, true) RETURNING id`).Scan(&banner))
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM mall_banners WHERE id=$1`, banner) })
	noErr(t, a.TranslateMenu(ctx, s.branchID, false))
	noErr(t, a.TranslatePlatform(ctx, false))

	view := func(lang string) *app.Storefront {
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		noErr(t, a.LocalizeStorefront(ctx, sf, lang))
		return sf
	}
	label := func(lang string) string {
		m, err := a.Texts(ctx, lang, "queue_group", "label", []int64{group})
		noErr(t, err)
		return m[group]
	}
	bannerTitle := func(lang string) string {
		h, err := a.MallHome(ctx)
		noErr(t, err)
		noErr(t, a.LocalizeMallHome(ctx, h, lang))
		for _, b := range h.Banners {
			if b.ID == banner {
				return b.TitleTr
			}
		}
		t.Fatal("the banner is not on the mall's home")
		return ""
	}
	sf := view("th")
	if it := findItem(sf, s.chicken); it.NameTr != "th:chicken" || sf.Branch.NoticeTr != "th:今天休息" || !sf.MachineTranslated {
		t.Fatalf("before: %q / %q", it.NameTr, sf.Branch.NoticeTr)
	}
	if l, b := label("th"), bannerTitle("th"); l != "th:靠窗小桌" || b != "th:新店开业" {
		t.Fatalf("before: queue %q, banner %q", l, b)
	}

	// the texts change and the job has not run yet (no service, an error,
	// still waiting): the old wording's translation is not shown, a
	// person's own is
	noErr(t, a.SaveTranslation(ctx, s.branchID, app.TranslationEdit{Entity: "item", EntityID: s.tea, Field: "name",
		Lang: "th", Text: "ชา"}, s.staff))
	for _, q := range []string{`UPDATE menu_items SET name='chicken wings' WHERE id=$1`, `UPDATE menu_items SET name='green tea' WHERE id=$2`,
		`UPDATE branches SET notice='明天休息' WHERE id=$3`, `UPDATE queue_groups SET label='大桌' WHERE id=$4`,
		`UPDATE mall_banners SET title='周末特价' WHERE id=$5`} {
		_, err := a.DB.Exec(ctx, `WITH x AS (SELECT $1::bigint, $2::bigint, $3::bigint, $4::bigint, $5::bigint) `+q,
			s.chicken, s.tea, s.branchID, group, banner)
		noErr(t, err)
	}
	sf = view("th")
	if it := findItem(sf, s.chicken); it.NameTr != "" {
		t.Fatalf("the old name's translation is shown for the new one: %q", it.NameTr)
	}
	if it := findItem(sf, s.tea); it.NameTr != "ชา" {
		t.Fatalf("the merchant's own Thai: %q", it.NameTr)
	}
	if sf.Branch.NoticeTr != "" {
		t.Fatalf("the old notice's translation: %q", sf.Branch.NoticeTr)
	}
	if l, b := label("th"), bannerTitle("th"); l != "" || b != "" {
		t.Fatalf("old translations: queue %q, banner %q", l, b)
	}
	if it := findItem(view("zh-Hant"), s.chicken); it.NameTr == "chicken" {
		t.Fatal("the old conversion is shown")
	}

	// the job makes them again
	noErr(t, a.TranslateMenu(ctx, s.branchID, false))
	noErr(t, a.TranslatePlatform(ctx, false))
	sf = view("th")
	if it := findItem(sf, s.chicken); it.NameTr != "th:chicken wings" || sf.Branch.NoticeTr != "th:明天休息" {
		t.Fatalf("made again: %q / %q", it.NameTr, sf.Branch.NoticeTr)
	}
	if l, b := label("th"), bannerTitle("th"); l != "th:大桌" || b != "th:周末特价" {
		t.Fatalf("made again: queue %q, banner %q", l, b)
	}

	// a row from before the language counted: of the text alone
	_, err = a.DB.Exec(ctx, `UPDATE content_translations SET source_hash = md5('chicken wings')
		WHERE entity='item' AND entity_id=$1 AND field='name' AND lang='th'`, s.chicken)
	noErr(t, err)
	if it := findItem(view("th"), s.chicken); it.NameTr != "th:chicken wings" {
		t.Fatalf("a translation made before: %q", it.NameTr)
	}

	// the store says its catalog is written in English now: what was made
	// from Chinese is out of date until made again from English; a person's
	// own stays
	noErr(t, a.SaveTranslation(ctx, s.branchID, app.TranslationEdit{Entity: "item", EntityID: s.chicken, Field: "name",
		Lang: "fr", Text: "ailes de poulet"}, s.staff))
	noErr(t, a.SaveMenuLangs(ctx, s.branchID, "en", nil))
	sf = view("th")
	if it := findItem(sf, s.chicken); it.NameTr != "" || sf.Branch.NoticeTr != "" || sf.MachineTranslated {
		t.Fatalf("made from the language before: %q / %q", it.NameTr, sf.Branch.NoticeTr)
	}
	if it := findItem(view("fr"), s.chicken); it.NameTr != "ailes de poulet" {
		t.Fatalf("the merchant's own French: %q", it.NameTr)
	}
	if l := label("th"); l != "" {
		t.Fatalf("queue made from the language before: %q", l)
	}
	noErr(t, a.TranslateMenu(ctx, s.branchID, false))
	if it := findItem(view("th"), s.chicken); it.NameTr != "th:chicken wings" {
		t.Fatalf("made again from English: %q", it.NameTr)
	}
	// saving the same language again leaves them alone
	noErr(t, a.SaveMenuLangs(ctx, s.branchID, "en", []string{"fr"}))
	if it := findItem(view("th"), s.chicken); it.NameTr != "th:chicken wings" {
		t.Fatalf("the same language saved again: %q", it.NameTr)
	}
}

// Sample S36 (review 2e50bcc M02, rule P3, brian 2026-12-01 "按交钱那天算"):
// cash a rider takes in on one day and hands in on the next comes into the
// drawer on the day it was handed in; the day it was taken in stays as it
// was. A tea delivered cash on delivery is 161.34 (sample S17):
//
//	yesterday: rider collects 161.34 for order 1, keeps it
//	  collected 161.34, handed in 0, not handed in 161.34, drawer 0 — the same
//	  whether looked at before or after it was handed in today
//	today: order 1's 161.34 handed in; order 2 collected 161.34 and handed in
//	  collected 161.34, handed in 161.34 + 161.34 = 322.68 (of which taken in
//	  before today 161.34), not handed in 0, drawer 322.68
//	both days: collected 322.68, handed in 322.68, none taken in before,
//	  drawer 322.68 = 0 + 322.68
//
// Shifts the same way (the three shifts of S22, a tax-inclusive store: a tea
// delivered is 82.45 + 69.00 = 151.45): collected at 10:00 in 早班 and handed
// in at 18:00 in 中班, it is in 中班's drawer (167.45 + 151.45 = 318.90), not in
// 早班's (82.45); the day's drawer is 82.45 + 318.90 + 41.50 = 442.85.
func TestPricingSampleS36_RiderCashOnTheDayHandedIn(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	tea := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}
	cashOf := func(o *app.Order) *app.CashCollection {
		t.Helper()
		l, err := a.ListCash(ctx, s.branchID)
		noErr(t, err)
		for _, c := range l {
			if c.OrderID == o.ID {
				return c
			}
		}
		t.Fatal("no cash collection")
		return nil
	}
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	today := time.Now().In(loc).Format("2006-01-02")
	yesterday := time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	recon := func(from, to string) *app.Reconcile {
		t.Helper()
		rc, err := a.Reconciliation(ctx, s.branchID, nil, from, to)
		noErr(t, err)
		return rc
	}
	type riderWant struct{ cash, collected, returned, earlier, pending, drawer int64 }
	want := func(step string, rc *app.Reconcile, w riderWant) {
		t.Helper()
		got := riderWant{reconRow(rc, "cash"), rc.Cash.RiderCollected, rc.Cash.RiderReturned, rc.Cash.RiderEarlier,
			rc.Cash.RiderPending, rc.Cash.Expected}
		if got != w {
			t.Fatalf("%s:\n got  %+v\n want %+v", step, got, w)
		}
	}

	// yesterday: the rider takes in 161.34 and keeps it overnight
	o1 := deliverCollect(t, s, s.place(t, "delivery", tea), 16134)
	if o1.PaymentStatus != "paid" || o1.Totals.Total != 16134 {
		t.Fatalf("order 1: %s %+v", o1.PaymentStatus, o1.Totals)
	}
	c1 := cashOf(o1)
	tamper(t, `UPDATE orders SET created_at = created_at - interval '1 day', paid_at = paid_at - interval '1 day' WHERE id=$1`, o1.ID)
	tamper(t, `UPDATE cash_collections SET created_at = created_at - interval '1 day' WHERE id=$1`, c1.ID)
	checked(t, "S36 collected yesterday", o1.ID)
	before := recon(yesterday, yesterday)
	want("yesterday", before, riderWant{16134, 16134, 0, 0, 16134, 0})

	// today: handed in; yesterday stays as it was
	_, err = a.Reconcile(ctx, c1.ID, 16134, "", s.staff)
	noErr(t, err)
	checked(t, "S36 handed in today", o1.ID)
	after := recon(yesterday, yesterday)
	want("yesterday looked at again", after, riderWant{16134, 16134, 0, 0, 16134, 0})
	if after.Cash != before.Cash {
		t.Fatalf("yesterday changed: before %+v, after %+v", before.Cash, after.Cash)
	}
	want("today, order 1 handed in", recon(today, today), riderWant{0, 0, 16134, 16134, 0, 16134})

	// order 2 collected and handed in today
	o2 := deliverCollect(t, s, s.place(t, "delivery", tea), 16134)
	_, err = a.Reconcile(ctx, cashOf(o2).ID, 16134, "", s.staff)
	noErr(t, err)
	checked(t, "S36 order 2 handed in", o2.ID)
	want("today", recon(today, today), riderWant{16134, 16134, 32268, 16134, 0, 32268})
	want("both days", recon(yesterday, today), riderWant{32268, 32268, 32268, 0, 0, 32268})
	want("yesterday at the end", recon(yesterday, yesterday), riderWant{16134, 16134, 0, 0, 16134, 0})

	// shifts: taken in in 早班, handed in in 中班
	st := newShiftStory(t, threeShifts)
	o := deliverCollect(t, st.store, st.place(t, "delivery", []app.QuoteLineInput{{ItemID: st.tea, Qty: 1}}), 15145)
	if o.Totals.Total != 15145 {
		t.Fatalf("a tea delivered in a tax-inclusive store: %+v, hand-worked 15145", o.Totals)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders o SET created_at = $2::timestamp AT TIME ZONE b.timezone, paid_at = $2::timestamp AT TIME ZONE b.timezone
		FROM branches b WHERE b.id = o.branch_id AND o.id = $1`, o.ID, st.day+" 10:00")
	noErr(t, err)
	tamper(t, `UPDATE cash_collections c SET created_at = $2::timestamp AT TIME ZONE b.timezone
		FROM branches b WHERE b.id = c.branch_id AND c.order_id = $1`, o.ID, st.day+" 10:00")
	l, err := a.ListCash(ctx, st.branchID)
	noErr(t, err)
	_, err = a.Reconcile(ctx, l[0].ID, 15145, "", st.staff)
	noErr(t, err)
	tamper(t, `UPDATE cash_collections c SET reconciled_at = $2::timestamp AT TIME ZONE b.timezone
		FROM branches b WHERE b.id = c.branch_id AND c.order_id = $1`, o.ID, st.day+" 18:00")
	checked(t, "S36 shifts", o.ID)
	r, err := a.ShiftDay(ctx, st.branchID, nil, st.day)
	noErr(t, err)
	// 早班: A and B placed and the delivery (269.90 + 151.45 = 421.35); A and the delivery paid (82.45 + 151.45 = 233.90)
	wantShiftColumn(t, r.Shifts[0], shiftWant{"早班", 3, 0, 42135, 2, 23390, 0, 23390, 8245})
	wantShiftColumn(t, r.Shifts[1], shiftWant{"中班", 1, 0, 4150, 1, 18745, 2000, 16745, 31890})
	wantShiftColumn(t, r.Shifts[2], shiftWant{"晚班", 0, 1, 0, 1, 4150, 0, 4150, 4150})
	if k := r.Shifts[0].Takings.Cash; k.RiderCollected != 15145 || k.RiderPending != 15145 || k.RiderReturned != 0 {
		t.Fatalf("早班's rider cash: %+v", k)
	}
	if k := r.Shifts[1].Takings.Cash; k.RiderCollected != 0 || k.RiderReturned != 15145 || k.RiderEarlier != 15145 || k.RiderPending != 0 {
		t.Fatalf("中班's rider cash: %+v", k)
	}
	if k := r.Total.Takings.Cash; k.RiderCollected != 15145 || k.RiderReturned != 15145 || k.RiderEarlier != 0 || k.RiderPending != 0 ||
		k.Expected != 44285 {
		t.Fatalf("the day's rider cash: %+v, drawer hand-worked 44285", k)
	}
	shiftsAddUp(t, r)
}
