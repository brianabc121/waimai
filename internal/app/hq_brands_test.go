package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestChainBrands is brands up to the head office (docs/CHAIN_DESIGN.md
// §8.1, §9.1, §24.11, rule LS5, sample LS-S3): T's brand becomes the head
// office's 一品湘 and its first outlet, members and numbers as they were; S
// opens it as the store itself, and S's own members join the brand's list —
// the one with the phone of T's 000112 becomes that member, the other is
// numbered on from 113 and keeps the old number for the old order; a store
// the head office opens from T is an outlet too. Staff orders number with
// the brand's code over every outlet: 000112 at S, -2 at the third store the
// same day, plain again at T the next day. A second brand opened as one more
// outlet in S has its own list. Every order is checked (D15).
func TestChainBrands(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	tt, s := c.branchID, c.b2
	for _, b := range []int64{tt, s} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	var sName string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, s).Scan(&sName))
	// the head office's 酸梅汤, at every store
	drinks, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "饮品"})
	noErr(t, err)
	plum, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: drinks, Code: "D01", Name: "酸梅汤", Price: 8000,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)

	phoneA, phoneB, phoneC := "+639170001112", "+639170001105", "+639170002202"
	staffOrder := func(step string, branchID, brandID int64, no int, phone string) *app.StaffOrder {
		t.Helper()
		item := hqCopy(t, branchID, plum)
		out, err := a.PlaceStaffOrder(ctx, branchID, c.staff, uniq("k"), app.StaffOrderInput{BrandID: brandID,
			Member:      app.MemberInput{No: no, Phone: phone, Source: "wechat", Contact: "w" + phone[len(phone)-4:]},
			ServiceType: "pickup", Items: []app.StaffLine{{ItemID: item.ID, Qty: 1}}})
		noErr(t, err)
		checked(t, step, out.Order.ID)
		// 1 × 酸梅汤 80.00, no tax, fees or offers: the brand changes the number, never the money
		if out.Order.Totals.Total != 8000 {
			t.Fatalf("%s: total %d, want 8000", step, out.Order.Totals.Total)
		}
		return out
	}

	// before: T's members 000005 and 000112 (with an order); S's own 000001 (phone A) and 000002 (phone C), each with an order
	_, err = a.SaveMember(ctx, tt, 0, 0, app.MemberInput{No: 5, Phone: phoneB, Source: "wechat"})
	noErr(t, err)
	t112 := staffOrder("T 的会员 000112", tt, 0, 112, phoneA)
	s1 := staffOrder("S 自己的会员 000001", s, 0, 1, phoneA)
	s2 := staffOrder("S 自己的会员 000002", s, 0, 2, phoneC)
	tMain, err := a.MainBrandID(ctx, tt)
	noErr(t, err)
	sMain, err := a.MainBrandID(ctx, s)
	noErr(t, err)

	// T's brand up to the head office: the first outlet, its members the brand's
	code := brandCode("Y")
	in := app.ChainBrandInput{Name: "一品湘", NameEn: uniq("Yi Pin"), Code: code, Color: "#a02c20", FromBrandID: tMain}
	staffScope := c.scope(t, c.login(t, c.ownerName))
	staffScope.Perms = []string{app.PermHQFinance}
	_, err = a.SaveChainBrand(ctx, staffScope, 0, in)
	wantCode(t, err, "FORBIDDEN")
	ypx, err := a.SaveChainBrand(ctx, boss, 0, in)
	noErr(t, err)
	br, err := a.BrandOf(ctx, tt, tMain)
	noErr(t, err)
	if br.ChainBrandID == nil || *br.ChainBrandID != ypx || br.Code != code {
		t.Fatalf("T's brand is the first outlet: %+v", br)
	}
	m112, err := a.GetMember(ctx, tt, 0, 112)
	noErr(t, err)
	if m112.Phone != phoneA || m112.BrandID != tMain {
		t.Fatalf("T's members are the brand's, numbers as they were: %+v", m112)
	}
	// today's staff order count goes with the brand: 000112 ordered at T today, so its next order is -2 at any outlet
	var seq int
	noErr(t, a.DB.QueryRow(ctx, `SELECT seq FROM order_counters WHERE branch_id=$1 AND kind=$2 AND period = (SELECT biz_date FROM orders WHERE id=$3)`,
		tt, "staff:c"+itoa(ypx)+":000112", t112.Order.ID).Scan(&seq))
	if seq != 1 {
		t.Fatalf("000112's count today goes with the brand: %d", seq)
	}
	// the brand again from another of T's brands, or taken by another brand: refused
	_, err = a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "X", Code: code, FromBrandID: tMain})
	wantCode(t, err, "CHAIN_OUTLET")
	_, err = a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "X", Code: code})
	wantCode(t, err, "BRAND_CODE_TAKEN")

	// S opens it as the store itself: of S's two members, the one with T's 000112's phone becomes 000112, the other 000113
	pv, err := a.OutletPreviewOf(ctx, boss, ypx, s)
	noErr(t, err)
	if pv.Members != 2 || pv.Merge != 1 || pv.Renumber != 1 || pv.First || pv.NextNo != 113 {
		t.Fatalf("what opening at S does to its members: %+v", pv)
	}
	sOutletName := "一品湘（" + sName + "）"
	_, err = a.OpenChainOutlet(ctx, boss, ypx, app.OutletInput{BranchID: s, How: "main", Name: sOutletName, DineIn: true, Delivery: true})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, ypx, app.OutletInput{BranchID: s, How: "new", Name: "again", Delivery: true})
	wantCode(t, err, "OUTLET_TAKEN")
	sb, err := a.BrandOf(ctx, s, sMain)
	noErr(t, err)
	if sb.ChainBrandID == nil || *sb.ChainBrandID != ypx || sb.Code != code || sb.Name != sOutletName || !sb.IsMain {
		t.Fatalf("S itself is the outlet: %+v", sb)
	}
	formerOf := func(no int) (int64, []int32) {
		t.Helper()
		var id int64
		var former []int32
		noErr(t, a.DB.QueryRow(ctx, `SELECT id, former_nos FROM store_members WHERE brand_id=$1 AND member_no=$2`, tMain, no).Scan(&id, &former))
		return id, former
	}
	id112, f112 := formerOf(112)
	id113, f113 := formerOf(113)
	if id112 != m112.ID || !slices.Equal(f112, []int32{1}) || !slices.Equal(f113, []int32{2}) {
		t.Fatalf("merged and numbered on: 112 %d %v, 113 %d %v", id112, f112, id113, f113)
	}
	var sLeft int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM store_members WHERE brand_id=$1`, sMain).Scan(&sLeft))
	o1, err := a.OrderByToken(ctx, s1.AccessToken)
	noErr(t, err)
	o2, err := a.OrderByToken(ctx, s2.AccessToken)
	noErr(t, err)
	if sLeft != 0 || o1.MemberNo == nil || *o1.MemberNo != 112 || o2.MemberNo == nil || *o2.MemberNo != 113 {
		t.Fatalf("S's orders follow their members: left %d, %v %v", sLeft, o1.MemberNo, o2.MemberNo)
	}
	// the old orders keep their old numbers and still hold (D15 with former_nos)
	checked(t, "S 的旧单并号后", s1.Order.ID)
	checked(t, "S 的旧单改号后", s2.Order.ID)
	checked(t, "T 的旧单", t112.Order.ID)

	// a store the head office opens from T is an outlet too: 一品湘（Ortigas 店）
	noErr(t, a.AdminSetChain(ctx, adminActor(t), c.mid, app.AdminChainInput{SelfOpen: true}))
	opened, err := a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: "Ortigas 店", Modes: []string{"pickup", "delivery"}, Place: manila(), From: tt})
	noErr(t, err)
	u := opened.BranchID
	if opened.Brand != "一品湘" {
		t.Fatalf("the new store's brand: %+v", opened)
	}
	_, err = a.SaveSettings(ctx, u, app.SettingsInput{Name: "Ortigas 店", AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET opened_at = now() WHERE id=$1`, u)
	noErr(t, err)
	ub, err := a.BrandOf(ctx, u, 0)
	noErr(t, err)
	if ub.ChainBrandID == nil || *ub.ChainBrandID != ypx || ub.Name != "一品湘（Ortigas 店）" || ub.Code != code {
		t.Fatalf("the new store is an outlet: %+v", ub)
	}
	boss = c.scope(t, c.login(t, c.ownerName))

	// the brand's counts a day back. In two steps: in one, a count of today
	// moved onto yesterday's before that one moved on fails on the key,
	// whenever the table hands today's first
	dayBack := func() {
		t.Helper()
		for _, d := range []int{-100000, 99999} {
			_, err := a.DB.Exec(ctx, `UPDATE order_counters SET period = period + $2::int WHERE kind LIKE $1`, "staff:c"+itoa(ypx)+":%", d)
			noErr(t, err)
		}
	}
	// LS-S3 starts on a day with no order yet (the counts a day back)
	dayBack()
	// LS-S3: one number over the brand; the second order that day is -2 whichever outlet took the first
	n1 := staffOrder("LS-S3 BGC 店代客单", s, 0, 112, phoneA)
	n2 := staffOrder("LS-S3 Ortigas 店同一天", u, 0, 112, phoneA)
	if n1.Order.PublicNo != code+"000112" || n2.Order.PublicNo != code+"000112-2" || n1.Member.ID != m112.ID || n2.Member.ID != m112.ID {
		t.Fatalf("LS-S3 the same day: %s %s", n1.Order.PublicNo, n2.Order.PublicNo)
	}
	// the next day (the brand's count a day back) at T: plain again
	dayBack()
	n3 := staffOrder("LS-S3 第二天马卡蒂店", tt, 0, 112, phoneA)
	if n3.Order.PublicNo != code+"000112" {
		t.Fatalf("LS-S3 the next day: %s", n3.Order.PublicNo)
	}

	// any outlet finds the member and their orders everywhere (Q14); the next number follows the brand's
	m, err := a.GetMember(ctx, u, 0, 112)
	noErr(t, err)
	if m.ID != m112.ID || m.Stats.Orders != 5 {
		t.Fatalf("000112 at Ortigas: %+v %+v", m, m.Stats)
	}
	found, err := a.SearchMembers(ctx, u, 0, "0001112")
	noErr(t, err)
	if len(found) != 1 || found[0].No != 112 {
		t.Fatalf("search by phone at another outlet: %+v", found)
	}
	hist, err := a.MemberOrderHistory(ctx, m112.ID, app.Page{})
	noErr(t, err)
	stores := map[int64]int{}
	for _, o := range hist.Items {
		stores[o.BranchID]++
	}
	if hist.Total != 5 || stores[tt] != 2 || stores[s] != 2 || stores[u] != 1 || hist.Items[0].StoreName == "" {
		t.Fatalf("000112's orders at every outlet: %+v", hist)
	}
	// a key of one outlet sees the orders there only (review a8647ba B-2)
	mine, err := a.MemberOrderHistoryIn(ctx, m112.ID, []int64{u}, app.Page{})
	noErr(t, err)
	if mine.Total != 1 || len(mine.Items) != 1 || mine.Items[0].BranchID != u {
		t.Fatalf("000112's orders through a key of Ortigas: %+v", mine)
	}
	nm, err := a.NewMember(ctx, u, 0, 0)
	noErr(t, err)
	if nm.No != 114 || nm.BrandID != tMain {
		t.Fatalf("the next number at Ortigas: %+v", nm)
	}
	list, err := a.ListMembers(ctx, app.MemberFilter{BranchID: u, Sort: "no"})
	noErr(t, err)
	if list.Total != 4 {
		t.Fatalf("Ortigas lists the brand's members: %d", list.Total)
	}
	hm, err := a.HQMembersOf(ctx, boss, app.HQMemberFilter{ChainBrandID: ypx, Q: "0001112"})
	noErr(t, err)
	if hm.Total != 1 || hm.Items[0].No != 112 || hm.Items[0].Orders != 5 || hm.Items[0].LastID != tt || hm.Items[0].UsualID != tt {
		t.Fatalf("the head office's members: %+v", hm)
	}
	_, err = a.SettleMemberTotals(ctx) // where they ordered last, by the worker's last turn
	noErr(t, err)
	hm, err = a.HQMembersOf(ctx, boss, app.HQMemberFilter{ChainBrandID: ypx, LastStore: s})
	noErr(t, err)
	if hm.Total != 1 || hm.Items[0].No != 113 {
		t.Fatalf("members last at S: %+v", hm)
	}

	// a second brand, one more outlet in S: its own code and members
	hcd, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "好吃党", NameEn: uniq("Hao Chi"), Code: brandCode("H"), Color: "#e07a10"})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: s, How: "main", Name: "好吃党（S）", Delivery: true})
	wantCode(t, err, "MAIN_IS_OUTLET")
	_, err = a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: s, How: "new", Name: "好吃党（S）", DineIn: true, Delivery: true})
	wantCode(t, err, "DINE_BRAND_TAKEN")
	hS, err := a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: s, How: "new", Name: "好吃党（S）", Delivery: true})
	noErr(t, err)
	var hCode string
	noErr(t, a.DB.QueryRow(ctx, `SELECT code FROM chain_brands WHERE id=$1`, hcd).Scan(&hCode))
	h1 := staffOrder("好吃党第一位会员", s, hS, 0, phoneA)
	if h1.Member.No != 1 || h1.Member.BrandID != hS || h1.Order.PublicNo != hCode+"000001" {
		t.Fatalf("好吃党's own list: %+v %s", h1.Member, h1.Order.PublicNo)
	}

	// the head office changes the brand: every outlet carries the new code and colour
	newCode := brandCode("Z")
	_, err = a.SaveChainBrand(ctx, boss, ypx, app.ChainBrandInput{Name: "一品湘", NameEn: in.NameEn, Code: hCode, Color: "#2463a6"})
	wantCode(t, err, "BRAND_CODE_TAKEN")
	_, err = a.SaveChainBrand(ctx, boss, ypx, app.ChainBrandInput{Name: "一品湘", NameEn: in.NameEn, Code: newCode, Color: "#2463a6"})
	noErr(t, err)
	var outlets, same int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE code=$2 AND color='#2463a6') FROM brands WHERE chain_brand_id=$1`,
		ypx, newCode).Scan(&outlets, &same))
	if outlets != 3 || same != 3 {
		t.Fatalf("every outlet carries the brand's: %d of %d", same, outlets)
	}
	n4 := staffOrder("改代码以后", s, 0, 113, phoneC)
	if n4.Order.PublicNo != newCode+"000113" {
		t.Fatalf("the new code: %s", n4.Order.PublicNo)
	}
	// a store's own brand cannot take a head office brand's code; the store sets only an outlet's hours and pause
	_, err = a.CreateBrand(ctx, u, c.staff, app.BrandInput{Name: "X", Code: newCode, Delivery: true})
	wantCode(t, err, "BRAND_CODE_TAKEN")
	got, err := a.UpdateBrand(ctx, s, sMain, c.staff, app.BrandInput{Name: "改名", Code: "ABC", Color: "#000000", DineIn: true, Delivery: true,
		OpenTime: "11:00", CloseTime: "21:00", Paused: true, MallVisible: true})
	noErr(t, err)
	if got.Name != sOutletName || got.Code != newCode || got.OpenTime != "11:00" || !got.Paused {
		t.Fatalf("the store changes its outlet's hours and pause only: %+v", got)
	}
	// the head office changes the outlet; the store itself cannot be switched off
	noErr(t, a.SaveChainOutlet(ctx, boss, ypx, sMain, app.OutletInput{Name: "一品湘（BGC 店）", DineIn: true, Delivery: true, Status: "active"}))
	err = a.SaveChainOutlet(ctx, boss, ypx, sMain, app.OutletInput{Name: "一品湘（BGC 店）", DineIn: true, Delivery: true, Status: "disabled"})
	wantCode(t, err, "MAIN_BRAND")
	noErr(t, a.SaveChainOutlet(ctx, boss, hcd, hS, app.OutletInput{Name: "好吃党（BGC 店）", Delivery: true, Status: "disabled"}))
	page, err := a.HQBrandsOf(ctx, boss)
	noErr(t, err)
	if len(page.Brands) != 2 || len(page.Brands[0].Outlets) != 3 || page.Brands[0].Members != 4 || page.Brands[1].Outlets[0].Status != "disabled" {
		t.Fatalf("the brands page: %+v", page.Brands)
	}
	for _, o := range page.Brands[0].Outlets {
		if o.BranchID == s && (o.Name != "一品湘（BGC 店）" || o.Paused || !o.IsMain) {
			t.Fatalf("S's outlet: %+v", o)
		}
	}

	// a parcel store's members go by its marks: it cannot take a head office brand
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = array_append(service_modes, 'parcel') WHERE id=$1`, u)
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: u, How: "new", Name: "好吃党（Ortigas）", Delivery: true})
	wantCode(t, err, "CHAIN_BRAND_PARCEL")
}
