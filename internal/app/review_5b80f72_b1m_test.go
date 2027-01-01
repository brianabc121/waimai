package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5/pgconn"
)

// Review 5b80f72, batch 1 (money), second part: the head office's hand-downs,
// services, tables by the hour and parcels. Each test is the finding's
// example on a real database.

// hqTplInput is a head office template as it is now, to save it changed.
func hqTplInput(t *testing.T, s *app.HQScope, id int64) app.OptionTemplateInput {
	t.Helper()
	tpls, err := testApp.HQOptionTemplates(context.Background(), s)
	noErr(t, err)
	for _, x := range tpls {
		if x.ID == id {
			in := app.OptionTemplateInput{Purpose: x.Purpose, Name: x.Name, Title: x.Title, Priced: x.Priced, MinSelect: x.MinSelect,
				MaxSelect: x.MaxSelect}
			for _, i := range x.Items {
				in.Items = append(in.Items, app.OptionItemInput{ID: i.ID, Name: i.Name, Price: i.Price})
			}
			return in
		}
	}
	t.Fatalf("no head office template %d", id)
	return app.OptionTemplateInput{}
}

// B09-1: a hand-down set for a time takes the goods sharing a changed
// template along as they were last handed down, not as their drafts are.
func TestHQScheduleLeavesOtherDraftsAtTheHeadOffice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	main := c.branchID
	_, err := a.SaveSettings(ctx, main, app.SettingsInput{Name: "总店", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"}) // no fees, no tax: an order is its goods
	noErr(t, err)
	add, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "加料", Title: "加料", Priced: true,
		Items: []app.OptionItemInput{{Name: "珍珠", Price: 1000}}})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "茶"})
	noErr(t, err)
	good := func(name string, price int64) app.HQItemInput {
		return app.HQItemInput{CategoryID: cat, Name: name, Price: price, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
			PickupAvailable: true, Scope: app.HQItemScope{All: true}, Templates: []int64{add}}
	}
	milk, tea := good("A奶茶", 12000), good("B红茶", 20000)
	milkID, err := a.HQSaveItem(ctx, boss, c.boss, 0, milk)
	noErr(t, err)
	teaID, err := a.HQSaveItem(ctx, boss, c.boss, 0, tea)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)

	// A奶茶 125.00 from a time on
	milk.Price = 12500
	_, err = a.HQSaveItem(ctx, boss, c.boss, milkID, milk)
	noErr(t, err)
	at := time.Now().Add(time.Hour)
	sch, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{milkID}, At: &at})
	noErr(t, err)
	// then the template gets 椰果 +8.00, B红茶 a draft price of 250.00, and C绿茶 99.00 is
	// written: none of it handed down
	tin := hqTplInput(t, boss, add)
	tin.Items = append(tin.Items, app.OptionItemInput{Name: "椰果", Price: 800})
	_, err = a.HQSaveOptionTemplate(ctx, boss, c.boss, add, tin)
	noErr(t, err)
	tea.Price = 25000
	_, err = a.HQSaveItem(ctx, boss, c.boss, teaID, tea)
	noErr(t, err)
	greenID, err := a.HQSaveItem(ctx, boss, c.boss, 0, good("C绿茶", 9900))
	noErr(t, err)

	// what it will do, as the record shows it: B红茶 follows the template at 200.00
	rec := hqRecord(t, boss, sch.ID)
	for _, l := range rec.Plan.Lines {
		if l.ItemID == teaID && l.Price != 20000 || l.ItemID == greenID {
			t.Fatalf("the plan of the one set: %+v", l)
		}
	}
	hqDue(t, sch.ID)
	for _, store := range []int64{main, c.b2} {
		m, r := hqCopy(t, store, milkID), hqCopy(t, store, teaID)
		if m.Price != 12500 || optionOf(groupOf(m, "加料"), "椰果") == nil {
			t.Fatalf("A奶茶 125.00 with 椰果 at store %d: %+v", store, m)
		}
		if r.Price != 20000 {
			t.Fatalf("B红茶 stays 200.00 at store %d, its draft 250.00 not handed down: %d", store, r.Price)
		}
		if o := optionOf(groupOf(r, "加料"), "椰果"); o == nil || o.PriceDelta != 800 {
			t.Fatalf("B红茶 follows the template at store %d: %+v", store, r.Groups)
		}
		if hqCopy(t, store, greenID) != nil {
			t.Fatalf("C绿茶 was never handed down, store %d must not sell it", store)
		}
	}
	hqClean(t)
	// only A奶茶 has a version of this hand-down; B红茶's draft is still to hand down
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM hq_publish_items WHERE publish_id=$1`, sch.ID).Scan(&n))
	if n != 1 {
		t.Fatalf("versions kept: %d", n)
	}
	hqOrder(t, c, hqCopy(t, main, teaID).ID, 20000, "B09-1 定时下发后 B红茶 1 × 200.00")
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if hqCopy(t, main, teaID).Price != 25000 || hqCopy(t, main, greenID) == nil {
		t.Fatal("the drafts go down when they are handed down")
	}
	hqClean(t)
}

// B09-2: a choice the head office took out of a template and has not handed
// down yet is no LS9 violation at the stores.
func TestHQChoiceTakenOutIsNoViolationBeforeTheHandDown(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	spice, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "辣度", Title: "辣度", Priced: true,
		Items: []app.OptionItemInput{{Name: "微辣"}, {Name: "特辣", Price: 500}}})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "面"})
	noErr(t, err)
	var ids []int64
	for _, name := range []string{"牛肉面", "鸡丝面"} {
		id, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Name: name, Price: 15000, NeedsPrep: true,
			DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}, Templates: []int64{spice}})
		noErr(t, err)
		ids = append(ids, id)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)

	tin := hqTplInput(t, boss, spice)
	tin.Items = tin.Items[:1] // 特辣 taken out, not handed down
	_, err = a.HQSaveOptionTemplate(ctx, boss, c.boss, spice, tin)
	noErr(t, err)
	hqClean(t) // two stores × two goods still sell 特辣 at the head office's 5.00
	m := hqCopy(t, c.branchID, ids[0])
	if o := optionOf(groupOf(m, "辣度"), "特辣"); o == nil || o.PriceDelta != 500 {
		t.Fatalf("the stores still sell 特辣 until the hand-down: %+v", m.Groups)
	}
	if tpls, err := a.HQOptionTemplates(ctx, boss); err != nil || len(hqTplInput(t, boss, spice).Items) != 1 || len(tpls) != 1 {
		t.Fatalf("the head office's template has one choice: %v", err)
	}
	// the hand-down takes it out of the stores' copies, and the head office forgets it
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{})
	noErr(t, err)
	if len(p.Lines) != 4 {
		t.Fatalf("two goods at two stores to bring in step: %+v", p.Lines)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)
	if m = hqCopy(t, c.branchID, ids[0]); optionOf(groupOf(m, "辣度"), "特辣") != nil {
		t.Fatalf("特辣 gone at the stores: %+v", m.Groups)
	}
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM hq_option_template_items WHERE template_id=$1`, spice).Scan(&left))
	if left != 1 {
		t.Fatalf("the choice taken out is forgotten once no copy has it: %d rows", left)
	}
}

// B09-4 (brian: 新店拿上次下发的版本): a store just opened gets the goods as
// they were last handed down, not the head office's drafts.
func TestNewStoreGetsWhatWasHandedDown(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	in := app.HQItemInput{CategoryID: cat, Name: "小炒黄牛肉", Price: 38000, NeedsPrep: true, DineInAvailable: true,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}}
	beef, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	// next month's price, a draft; and a good never handed down
	in.Price = 40000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	draft := in
	draft.Name, draft.Price = "新品试做", 9900
	fresh, err := a.HQSaveItem(ctx, boss, c.boss, 0, draft)
	noErr(t, err)

	b3, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Third", Slug: uniq("b")})
	noErr(t, err)
	m := hqCopy(t, b3, beef)
	if m == nil || m.Price != 38000 || hqCopy(t, c.branchID, beef).Price != 38000 {
		t.Fatalf("the new store sells 380.00 like the others: %+v", m)
	}
	if hqCopy(t, b3, fresh) != nil {
		t.Fatal("a good never handed down is not on sale at the new store")
	}
	hqClean(t)
	// the next hand-down brings both to every store
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	for _, store := range []int64{c.branchID, c.b2, b3} {
		if hqCopy(t, store, beef).Price != 40000 || hqCopy(t, store, fresh) == nil {
			t.Fatalf("store %d after the hand-down", store)
		}
	}
	hqClean(t)
}

// B09-13: the order of the price plans names every plan once.
func TestHQSortPlansRejectsAPlanListedTwice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	g1, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{c.branchID}})
	noErr(t, err)
	g2, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("商场店"), Branches: []int64{c.branchID}})
	noErr(t, err)
	p1, err := a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: g1, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	p2, err := a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: g2, PctBP: 500, RoundTo: 500})
	noErr(t, err)
	wantCode(t, a.HQSortPlans(ctx, boss, c.boss, []int64{p1, p1}), "VALIDATION")
	noErr(t, a.HQSortPlans(ctx, boss, c.boss, []int64{p2, p1}))
}

// B10-2: a store group with a price plan, goods, a promotion or a coupon set
// for it cannot be deleted: that would change those stores' prices and offers.
func TestStoreGroupInUseCannotBeDeleted(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{c.branchID}})
	noErr(t, err)
	plan, err := a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	set, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Name: "机场套餐", Price: 50000, DineInAvailable: true,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{Groups: []int64{airport}}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if hqCopy(t, c.branchID, set).Price != 57500 {
		t.Fatal("机场套餐 500.00 × 1.15 = 575.00 at the airport store")
	}
	// the plan and the good are set for the group: it stays, and so do the store's prices
	wantCode(t, a.DeleteStoreGroup(ctx, boss, airport), "GROUP_HAS_RULES")
	noErr(t, a.HQDeletePlan(ctx, boss, c.boss, plan))
	wantCode(t, a.DeleteStoreGroup(ctx, boss, airport), "GROUP_HAS_RULES")
	noErr(t, a.HQArchiveItem(ctx, boss, c.boss, set))
	// nothing is set for it any more
	noErr(t, a.DeleteStoreGroup(ctx, boss, airport))
}

// B10-4 (brian: 品牌价也守总部的锁价和浮动范围): the brand price a store writes
// for a head office good keeps to what the head office lets the store charge.
func TestStoreBrandPriceKeepsToTheHeadOfficeRule(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	mk := c.b2
	_, err := a.SaveSettings(ctx, mk, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	good := func(name string, price int64, rule string) (int64, app.HQItemInput) {
		in := app.HQItemInput{CategoryID: cat, Name: name, Price: price, PriceRule: rule, RangeBP: 1000, DineInAvailable: true,
			DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}}
		id, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
		noErr(t, err)
		return id, in
	}
	beef, beefIn := good("小炒黄牛肉", 38000, "range") // ±10%: 342.00–418.00
	rice, _ := good("米饭", 300, "locked")
	soup, _ := good("例汤", 1000, "free")
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	b2, err := a.CreateBrand(ctx, mk, c.staff, app.BrandInput{Name: "B2", Code: brandCode("BT"), Delivery: true})
	noErr(t, err)
	menu := func(beefPrice, ricePrice, soupPrice string) error {
		var in app.BrandMenuInput
		noErr(t, jsonInto(`{"own_menu": true, "categories": [], "items": [
			{"item_id": `+itoa(hqCopy(t, mk, beef).ID)+`, "price": `+beefPrice+`, "published": true},
			{"item_id": `+itoa(hqCopy(t, mk, rice).ID)+`, "price": `+ricePrice+`, "published": true},
			{"item_id": `+itoa(hqCopy(t, mk, soup).ID)+`, "price": `+soupPrice+`, "published": true}]}`, &in))
		_, err := a.SaveBrandMenu(ctx, mk, b2.ID, c.staff, in)
		return err
	}
	// 1.00 for a good the store may move ±10%, 99.00 for a locked 3.00 good: neither
	wantCode(t, menu("100", "null", "null"), "HQ_PRICE_RANGE")
	wantCode(t, menu("34100", "null", "null"), "HQ_PRICE_RANGE")
	wantCode(t, menu("null", "9900", "null"), "HQ_PRICE_LOCKED")
	// within the range, the locked good at its own price or none, a free good at any
	noErr(t, menu("34200", "300", "100"))
	noErr(t, menu("41800", "null", "5000"))
	hqClean(t)
	// B2 sells 小炒黄牛肉 at 418.00, 米饭 at the store's 3.00, 例汤 at 50.00
	out, err := a.PlaceStaffOrder(ctx, mk, c.staff, uniq("k"), app.StaffOrderInput{BrandID: b2.ID,
		Member: app.MemberInput{Phone: "+639171234567", Source: "wechat", Contact: "w1"}, ServiceType: "pickup", Items: []app.StaffLine{
			{ItemID: hqCopy(t, mk, beef).ID, Qty: 1}, {ItemID: hqCopy(t, mk, rice).ID, Qty: 1}, {ItemID: hqCopy(t, mk, soup).ID, Qty: 1}}})
	noErr(t, err)
	checked(t, "B10-4 品牌 B2 自取 418.00 + 3.00 + 50.00", out.Order.ID)
	if out.Order.Totals.Total != 47100 {
		t.Fatalf("418.00 + 3.00 + 50.00 = 471.00: %+v", out.Order.Totals)
	}
	// a brand price off the rule written behind the page's back is caught (LS13)
	_, err = a.DB.Exec(ctx, `UPDATE brand_items SET price=100 WHERE brand_id=$1 AND item_id=$2`, b2.ID, hqCopy(t, mk, beef).ID)
	noErr(t, err)
	if bad, err := a.CheckHQPrices(ctx); err != nil || len(bad) != 1 {
		t.Fatalf("LS13 catches the 1.00: %v %v", bad, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE brand_items SET price=41800 WHERE brand_id=$1 AND item_id=$2`, b2.ID, hqCopy(t, mk, beef).ID)
	noErr(t, err)
	hqClean(t)
	// the head office makes it 300.00 (270.00–330.00) and hands it down: the brand's 418.00
	// is no longer allowed and goes, B2 sells at the store's 300.00
	beefIn.Price = 30000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, beefIn)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)
	bm, err := a.GetBrandMenu(ctx, mk, b2.ID)
	noErr(t, err)
	for _, it := range bm.Items {
		if it.ItemID == hqCopy(t, mk, beef).ID && it.Price != nil || it.ItemID == hqCopy(t, mk, soup).ID && (it.Price == nil || *it.Price != 5000) {
			t.Fatalf("after the hand-down: %+v", it)
		}
	}
	checked(t, "B10-4 下发后旧单不变", out.Order.ID)
}

func feeLine(o *app.Order, guest int) *app.OrderItem {
	for i := range o.Items {
		if it := &o.Items[i]; it.LineKind == app.ItemFee && it.Svc != nil && it.Svc.Guest == guest {
			return it
		}
	}
	return nil
}

// B13-4: a guest asking for another room pays today's fee for it; the other
// guest's room costs what it was booked for, and the rota giving the first
// guest someone else is nobody asked for.
//
//	booked: 2 × 400.00 + 2 × 50.00 = 900.00
//	the kind goes up to 80.00 (V4 70.00); guest 1 asks for V4: 800.00 + 70.00 + 50.00 = 920.00
func TestRoomAskedForRepricesOnlyThatGuest(t *testing.T) {
	s := newMassageShop(t)
	ctx := context.Background()
	vip := s.roomKind(t, "贵宾房", 1, 5000, "V1", "V2", "V3", "V4")
	foot := s.service(t, 0, app.ItemInput{Name: "足底按摩（贵宾）", Price: 40000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true, RoomKinds: []int64{vip}}})
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 14, 0),
		app.ServiceLineInput{Guest: 1, ItemID: foot, RoomKindID: vip},
		app.ServiceLineInput{Guest: 2, GuestName: "朋友", ItemID: foot, RoomKindID: vip})
	checked(t, "B13-4 约好 2 × 400.00 + 2 × 50.00", o.ID)
	if o.Totals.Total != 90000 || feeLine(o, 1).UnitPrice != 5000 || feeLine(o, 2).UnitPrice != 5000 {
		t.Fatalf("booked: %+v", o.Totals)
	}
	// the rooms cost 80.00 from now on, V4 70.00
	kinds, err := testApp.ResourceKinds(ctx, s.branchID)
	noErr(t, err)
	for _, k := range kinds {
		if k.ID == vip {
			k.Fee = 8000
			for i := range k.Resources {
				if k.Resources[i].Name == "V4" {
					k.Resources[i].Fee = i64(7000)
				}
			}
			_, err := testApp.SaveResourceKind(ctx, s.branchID, k.ID, *k, s.staff0())
			noErr(t, err)
		}
	}
	one := lineFor(t, o, foot, 1)
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Lines: []app.LineMove{{LineID: one.ID, ResourceID: s.rooms["V4"], Reprice: true}},
		ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "B13-4 第 1 位要求换到 V4", o.ID)
	one = lineFor(t, o, foot, 1)
	if feeLine(o, 1).UnitPrice != 7000 || feeLine(o, 2).UnitPrice != 5000 || one.UnitPrice != 40000 || one.Svc.StaffChosen ||
		o.Totals.Total != 92000 {
		t.Fatalf("guest 1 pays 70.00 for V4, guest 2 still 50.00, nobody asked for: %d %d %d %+v", feeLine(o, 1).UnitPrice,
			feeLine(o, 2).UnitPrice, one.UnitPrice, o.Totals)
	}
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "B13-4 到店", o.ID)
	if feeLine(o, 2).UnitPrice != 5000 || o.Totals.Total != 92000 {
		t.Fatalf("checked in: guest 2's room is still its quote: %+v", o.Totals)
	}
}

// B13-5 (brian: 照预计金额收，签到保留级别价): the level kept when the store
// changed the person asked for stays at check-in. Cut 300.00, senior 380.00,
// director 450.00: asked of Ken (director), done by Mia (senior) → 380.00.
func TestCheckInKeepsTheLevelTheStoreLeft(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	for i, pair := range [][2]string{{"Ken", "Mia"}, {"Mia", "Ken"}} {
		_, phone := customer(t)
		o := s.book(t, phone, s.at(2+i, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff[pair[0]]})
		cut := lineFor(t, o, s.cut, 1)
		noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Lines: []app.LineMove{{LineID: cut.ID, StaffID: s.staff[pair[1]]}},
			ExpectedVersion: o.Version}, s.staff0()))
		o = s.order(t, o.ID)
		checked(t, "B13-5 店里换人 "+pair[0]+" → "+pair[1], o.ID)
		if cut = lineFor(t, o, s.cut, 1); cut.UnitPrice != 38000 || cut.Svc.StaffChosen || o.Totals.Total != 38000 {
			t.Fatalf("%v: the lower level, nobody asked for: %d %+v", pair, cut.UnitPrice, o.Totals)
		}
		noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
		o = s.order(t, o.ID)
		checked(t, "B13-5 到店 "+pair[0]+" → "+pair[1], o.ID)
		if cut = lineFor(t, o, s.cut, 1); cut.UnitPrice != 38000 || len(cut.Options) != 1 || o.Totals.Total != 38000 {
			t.Fatalf("%v: the bill is the estimate, 380.00: %d %v %+v", pair, cut.UnitPrice, optionNames(cut), o.Totals)
		}
	}
}

// B13-7: a guest asking now for the person the booking already gave them
// pays for asking: foot massage 400.00 + 50.00.
func TestAskingForThePersonAlreadyGivenCostsTheFee(t *testing.T) {
	s := newMassageShop(t)
	ctx := context.Background()
	// changed on the order
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 14, 0), app.ServiceLineInput{Guest: 1, ItemID: s.foot})
	foot := lineFor(t, o, s.foot, 1)
	if foot.UnitPrice != 40000 || foot.Svc.StaffChosen || foot.Svc.StaffID == nil {
		t.Fatalf("booked with anyone: %+v", foot.Svc)
	}
	who := *foot.Svc.StaffID
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Lines: []app.LineMove{{LineID: foot.ID, StaffID: who, Reprice: true}},
		ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "B13-7 点名原来派的那位", o.ID)
	if foot = lineFor(t, o, s.foot, 1); foot.UnitPrice != 45000 || !foot.Svc.StaffChosen || *foot.Svc.StaffID != who || o.Totals.Total != 45000 {
		t.Fatalf("asked for: 400.00 + 50.00: %d %+v %v", foot.UnitPrice, foot.Svc, optionNames(foot))
	}
	// asking again changes nothing
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Lines: []app.LineMove{{LineID: foot.ID, StaffID: who, Reprice: true}},
		ExpectedVersion: o.Version}, s.staff0()))
	if o = s.order(t, o.ID); o.Totals.Total != 45000 {
		t.Fatalf("asked twice: %+v", o.Totals)
	}
	// on the board, starting the service
	_, phone = customer(t)
	o2 := s.book(t, phone, s.at(3, 14, 0), app.ServiceLineInput{Guest: 1, ItemID: s.foot})
	foot = lineFor(t, o2, s.foot, 1)
	who = *foot.Svc.StaffID
	_, err := testApp.DeskStart(ctx, s.branchID, app.DeskStartInput{OrderID: o2.ID, LineID: foot.ID, StaffID: who, Reprice: true}, s.staff0())
	noErr(t, err)
	o2 = s.order(t, o2.ID)
	checked(t, "B13-7 排钟板上钟点名原来派的那位", o2.ID)
	if foot = lineFor(t, o2, s.foot, 1); foot.UnitPrice != 45000 || !foot.Svc.StaffChosen || *foot.Svc.StaffID != who {
		t.Fatalf("on the board: 400.00 + 50.00: %d %+v", foot.UnitPrice, foot.Svc)
	}
	// without the tick the same person costs nothing more
	_, phone = customer(t)
	o3 := s.book(t, phone, s.at(4, 14, 0), app.ServiceLineInput{Guest: 1, ItemID: s.foot})
	foot = lineFor(t, o3, s.foot, 1)
	_, err = testApp.DeskStart(ctx, s.branchID, app.DeskStartInput{OrderID: o3.ID, LineID: foot.ID, StaffID: *foot.Svc.StaffID}, s.staff0())
	noErr(t, err)
	if o3 = s.order(t, o3.ID); lineFor(t, o3, s.foot, 1).UnitPrice != 40000 || lineFor(t, o3, s.foot, 1).Svc.StaffChosen {
		t.Fatalf("no tick: %+v", lineFor(t, o3, s.foot, 1))
	}
	checked(t, "B13-7 不点名", o3.ID)
}

// B13-12: a card with no price per use written takes the base price of the
// service picked first, not of the one with the lowest id.
func TestPackPlanTakesTheFirstPickedServicesPrice(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	// 头皮护理 280.00 was saved after 男士剪发 300.00: picked first, it has the higher id
	id, err := testApp.SavePackPlan(ctx, s.branchID, 0, app.PackPlanInput{Name: "护理卡", ItemIDs: []int64{s.scalp, s.cut}, Uses: 10,
		Price: 250000, Status: "on"}, s.staff0())
	noErr(t, err)
	plans, err := testApp.PackPlans(ctx, s.branchID)
	noErr(t, err)
	for _, p := range plans {
		if p.ID == id && p.UnitValue != 28000 {
			t.Fatalf("a use is worth the first service's 280.00, got %d", p.UnitValue)
		}
	}
}

// tableService is the service made for a kind of table charged by the time.
func tableService(t *testing.T, kind int64) int64 {
	t.Helper()
	var item int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT i.id FROM menu_items i JOIN menu_item_resource_kinds x ON x.item_id = i.id
		WHERE x.kind_id=$1 AND i.book_shape='timed'`, kind).Scan(&item))
	return item
}

// stretches are an order's stretches, "table state reason", oldest first.
func stretches(t *testing.T, orderID int64) []string {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT resource_name || ' ' || state || ' ' || end_reason FROM timed_sessions
		WHERE order_id=$1 ORDER BY id`, orderID)
	noErr(t, err)
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		noErr(t, rows.Scan(&s))
		out = append(out, strings.TrimSpace(s))
	}
	return out
}

// B14-1: two guests booked at one table are one stretch and one estimate,
// the table opens when they arrive and is charged once.
func TestTwoGuestsAtOneTableAreTimedOnce(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	item := tableService(t, s.kind)
	_, phone := customer(t)
	out, err := testApp.StaffBook(ctx, s.branchID, uniq("sb"), app.BookingInput{Start: now.Add(3 * time.Hour), Force: true,
		Member: app.MemberInput{Phone: phone, Name: "Ken", Source: "phone"},
		Lines:  []app.ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: s.rooms["台球2"]}, {Guest: 2, ItemID: item}}}, s.staff0())
	noErr(t, err)
	o := s.order(t, out.OrderID)
	checked(t, "B14-1 两位约一张台", o.ID)
	// an hour at 90.00 a block: 180.00, not twice that
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000"}) || o.Totals.Total != 18000 ||
		!eqStrings(stretches(t, o.ID), []string{"台球2 planned"}) {
		t.Fatalf("booked: %v %+v %v", tableLines(o), o.Totals, stretches(t, o.ID))
	}
	for _, g := range []int{1, 2} {
		if l := lineFor(t, o, item, g); l.Svc.ResourceID == nil || *l.Svc.ResourceID != s.rooms["台球2"] {
			t.Fatalf("guest %d is at %+v", g, l.Svc)
		}
	}
	// they arrive: the table opens (it said TABLE_BUSY)
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "B14-1 到店开台", o.ID)
	if o.Service.Status != app.SvcInService || !eqStrings(stretches(t, o.ID), []string{"台球2 running"}) || len(tableLines(o)) != 0 {
		t.Fatalf("arrived: %s %v %v", o.Service.Status, stretches(t, o.ID), tableLines(o))
	}
	for _, g := range []int{1, 2} {
		if l := lineFor(t, o, item, g); l.Svc.Status != "in_service" {
			t.Fatalf("guest %d's line is %s", g, l.Svc.Status)
		}
	}
	// they move to table 3 together after 20 minutes, and stop 60 minutes later
	backdate(t, o.ID, now.Add(-20*time.Minute))
	noErr(t, s.timed(t, o, "switch", "台球3"))
	o = s.order(t, o.ID)
	for _, g := range []int{1, 2} {
		if l := lineFor(t, o, item, g); *l.Svc.ResourceID != s.rooms["台球3"] {
			t.Fatalf("guest %d stayed at table 2", g)
		}
	}
	backdate(t, o.ID, now.Add(-60*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "B14-1 停表", o.ID)
	// table 2: 20 minutes → 1 block; table 3: 60 minutes → 2 blocks; 270.00, and the bill is next
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×1@9000", "台费（30 分钟）×2@9000"}) || o.Totals.Total != 27000 ||
		o.Service.Status != app.SvcToPay {
		t.Fatalf("stopped: %v %+v %s", tableLines(o), o.Totals, o.Service.Status)
	}
	o = s.pay(t, o)
	checked(t, "B14-1 结账", o.ID)
	// the table is free for the next guests
	next := s.open(t, "台球3")
	noErr(t, s.timed(t, next, "undo", ""))
}

// B14-9: the grace is given once a visit. 34 minutes, a pause and 34 more
// are the 3 blocks 68 minutes are (270.00, it was 180.00); pausing and going
// on every 5 minutes is charged (it was free).
func TestTimedGraceOnceAVisit(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	o := s.open(t, "台球1")
	backdate(t, o.ID, now.Add(-34*time.Minute))
	noErr(t, s.timed(t, o, "pause", ""))
	noErr(t, s.timed(t, o, "resume", ""))
	backdate(t, o.ID, now.Add(-34*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "B14-9 34 分钟、暂停、34 分钟", o.ID)
	// 34 minutes: 1 block, 4 within the grace; going on 34 minutes with no grace: 2 blocks
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×1@9000", "台费（30 分钟）×2@9000"}) || o.Totals.Total != 27000 {
		t.Fatalf("34 + 34: %v %+v", tableLines(o), o.Totals)
	}
	s.pay(t, o)
	// 5 minutes, then a pause and 5 more five times over: the first 5 are the
	// grace, each stretch going on is a block: 5 × 90.00 (it was 0.00)
	o = s.open(t, "台球2")
	backdate(t, o.ID, now.Add(-5*time.Minute))
	for i := 0; i < 5; i++ {
		noErr(t, s.timed(t, o, "pause", ""))
		noErr(t, s.timed(t, o, "resume", ""))
		backdate(t, o.ID, now.Add(-5*time.Minute))
	}
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "B14-9 每 5 分钟暂停一次", o.ID)
	if o.Totals.Total != 45000 {
		t.Fatalf("paused every 5 minutes: %v %+v", tableLines(o), o.Totals)
	}
	// paused and gone on at once, then stopped at once: no time, nothing more
	o = s.open(t, "台球3")
	backdate(t, o.ID, now.Add(-40*time.Minute))
	noErr(t, s.timed(t, o, "pause", ""))
	noErr(t, s.timed(t, o, "resume", ""))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "B14-9 继续后马上结账", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000"}) || o.Totals.Total != 18000 {
		t.Fatalf("gone on for no time: %v %+v", tableLines(o), o.Totals)
	}
}

// B14-10: a booked table opens on a table of its own kind only; another
// kind's room was charged the booked kind's cheaper blocks.
func TestBookedTableOpensOnItsOwnKind(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	_, err := testApp.SaveResourceKind(ctx, s.branchID, 0, app.ResourceKind{Name: "小包厢", Capacity: 8,
		Resources: []app.Resource{{Name: "K1", Online: true, Active: true}, {Name: "K2", Online: true, Active: true}},
		Timed:     &app.TimedPlan{BlockMin: 60, Price: 30000, GraceMin: 10, MinBlocks: 1, Label: "包厢费"}}, s.staff0())
	noErr(t, err)
	kinds, err := testApp.ResourceKinds(ctx, s.branchID)
	noErr(t, err)
	for _, k := range kinds {
		for _, r := range k.Resources {
			s.rooms[r.Name] = r.ID
		}
	}
	item := tableService(t, s.kind)
	_, phone := customer(t)
	out, err := testApp.StaffBook(ctx, s.branchID, uniq("sb"), app.BookingInput{Start: now.Add(10 * time.Minute), Force: true,
		Member: app.MemberInput{Phone: phone, Name: "Ken", Source: "phone"},
		Lines:  []app.ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: s.rooms["台球2"]}}}, s.staff0())
	noErr(t, err)
	o := s.order(t, out.OrderID)
	wantCode(t, s.timed(t, o, "start", "K1"), "TABLE_KIND")
	if !eqStrings(stretches(t, o.ID), []string{"台球2 planned"}) {
		t.Fatalf("turned down, the stretch is %v", stretches(t, o.ID))
	}
	// another table of its kind is fine; once open, the guest can move to the room at the room's price
	noErr(t, s.timed(t, o, "start", "台球3"))
	backdate(t, o.ID, now.Add(-20*time.Minute))
	noErr(t, s.timed(t, o, "switch", "K1"))
	backdate(t, o.ID, now.Add(-60*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "B14-10 开台后换到包厢", o.ID)
	// 台球3 20 minutes: 90.00; K1 an hour: 300.00
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×1@9000", "包厢费（60 分钟）×1@30000"}) || o.Totals.Total != 39000 {
		t.Fatalf("moved to the room: %v %+v", tableLines(o), o.Totals)
	}
}

// B14-17: an order with its table paused is not billed until the table is
// stopped, which ticks its line off.
func TestPausedTableIsStoppedBeforeTheBill(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	o := s.open(t, "台球1")
	backdate(t, o.ID, now.Add(-40*time.Minute))
	noErr(t, s.timed(t, o, "pause", ""))
	o = s.order(t, o.ID)
	total := o.Totals.Total
	if total != 18000 {
		t.Fatalf("paused after 40 minutes: %+v", o.Totals)
	}
	err := testApp.PayService(ctx, o.ID, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion,
		AmountReceived: total, PayType: "cash", ExpectedTotal: &total}}, s.staff0())
	wantCode(t, err, "TIMER_RUNNING")
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "B14-17 暂停着先停表", o.ID)
	if o.Service.Status != app.SvcToPay || o.Totals.Total != 18000 || !eqStrings(stretches(t, o.ID), []string{"台球1 ended end"}) {
		t.Fatalf("stopped: %s %+v %v", o.Service.Status, o.Totals, stretches(t, o.ID))
	}
	o = s.pay(t, o)
	checked(t, "B14-17 结账", o.ID)
}

// B15a-1: a quote moved to another line takes the promotion of the line it
// moves to. 1.5 kg on air general: 300.00 + 120.00 + photos 20.00 = 440.00;
// on sea general the least 3 kg × 95.00 = 285.00 + 20.00 = 305.00, and
// "海运九折" (sea only) takes 30.50 → 274.50 (it stayed 305.00); back on
// air 440.00 with no promotion (it was 396.00, the sea promotion kept).
func TestParcelLineChangeTakesTheNewLinesPromotion(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	sea := s.promo(t, app.PromotionInput{Name: "海运九折", Scope: "parcel", Kind: "percent_off", Value: 1000, ParcelLines: []int64{s.sea}})
	c := s.join(t, "Lin")
	p := s.stored(t, c, 1500, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point, ExtraIDs: []int64{s.photo}})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}},
		Done: []int64{s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "air", o, 44000)
	if promoOf(t, o.ID) != 0 {
		t.Fatalf("air takes no promotion, got %d", promoOf(t, o.ID))
	}
	o, err = a.ChangeLine(ctx, o.ID, s.sea, app.Actor{Type: "customer"})
	noErr(t, err)
	wantTotal(t, "moved to sea", o, 27450)
	if promoOf(t, o.ID) != sea {
		t.Fatalf("sea takes its promotion, got %d", promoOf(t, o.ID))
	}
	checked(t, "B15a-1 空运换海运", o.ID)
	pv, err := a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, nil)
	noErr(t, err)
	if pv.Totals.Total != 27450 {
		t.Fatalf("to pay on sea: %+v", pv.Totals)
	}
	o, err = a.ChangeLine(ctx, o.ID, s.air, app.Actor{Type: "customer"})
	noErr(t, err)
	wantTotal(t, "back on air", o, 44000)
	if promoOf(t, o.ID) != 0 {
		t.Fatalf("air keeps the sea promotion %d", promoOf(t, o.ID))
	}
	checked(t, "B15a-1 海运换回空运", o.ID)
	total := int64(44000)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash", ExpectedTotal: &total}, s.staff)
	noErr(t, err)
	wantTotal(t, "paid", o, 44000)
	checked(t, "B15a-1 付款", o.ID)
	walletClean(t)
}

// B15a-2: a level deleted and another added in one save: the new level takes
// the number just freed, and the deleted level's members are on no level,
// not on the new one. 10.3 kg on sea general is charged 10.5 kg at 85.00:
// 892.50; at 金卡 90% 803.25; once 金卡 is gone 892.50 (it was 钻石's 714.00).
func TestParcelLevelDeletedAndAnotherAddedInOneSave(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.Levels = []app.ParcelLevel{{Name: "银卡", RateBP: 9500}, {Name: "金卡", RateBP: 9000}}
	set, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	gold, silver := s.join(t, "Gia"), s.join(t, "Sol")
	noErr(t, a.SetParcelLevel(ctx, s.branchID, gold.memberID, 2, s.owner))
	noErr(t, a.SetParcelLevel(ctx, s.branchID, silver.memberID, 1, s.owner))
	p := s.stored(t, gold, 10300, 0, 0)
	freight := func(step string, want int64) {
		t.Helper()
		est, err := a.EstimateParcels(ctx, s.slug, "", gold.phone, []int64{p})
		noErr(t, err)
		for _, e := range est {
			if e.LineID == s.sea && (e.ChargeG != 10500 || e.Freight != want) {
				t.Fatalf("%s: %+v, want %d", step, e, want)
			}
		}
	}
	freight("金卡", 80325)
	// as the settings page sends it: 金卡 taken out, 钻石 added with no number
	set.Levels = []app.ParcelLevel{{No: 1, Name: "银卡", RateBP: 9500}, {Name: "钻石", RateBP: 8000}}
	set, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	if len(set.Levels) != 2 || set.Levels[1].No != 2 || set.Levels[1].Name != "钻石" {
		t.Fatalf("the new level takes the number freed: %+v", set.Levels)
	}
	level := func(m int64) (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT parcel_level FROM store_members WHERE id=$1`, m).Scan(&n))
		return n
	}
	if level(gold.memberID) != 0 || level(silver.memberID) != 1 {
		t.Fatalf("金卡's member on %d (want none), 银卡's on %d (want 1)", level(gold.memberID), level(silver.memberID))
	}
	freight("金卡删了", 89250)
	placed, err := a.RequestPacking(ctx, s.slug, "", gold.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.sea,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 10300, L: 40, W: 30, H: 30}}}, s.staff)
	noErr(t, err)
	wantTotal(t, "no level", o, 89250)
	checked(t, "B15a-2 等级删了按原价", o.ID)
	// a level changed in place (it comes back with its number) keeps its members
	set.Levels = []app.ParcelLevel{{No: 1, Name: "银卡会员", RateBP: 9400}, {No: 2, Name: "钻石", RateBP: 8000}}
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	if level(silver.memberID) != 1 {
		t.Fatalf("银卡 renamed lost its member: %d", level(silver.memberID))
	}
}

// B15a-3: a quote whose promotion cannot be taken any more is priced again
// when it is paid, and the new amount is what the customer confirms. "九折"
// once a phone number; two quotes of 420.00 − 42.00 = 378.00 each: the first
// is paid; the second answered QUOTE_CHANGED at 378.00 for ever, now it is
// 420.00 with no promotion, and that is paid.
func TestParcelQuoteWhosePromotionIsUsedUpIsPricedAgain(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	once := 1
	promo := s.promo(t, app.PromotionInput{Name: "九折", Scope: "parcel", Kind: "percent_off", Value: 1000, PerPhoneLimit: &once})
	c := s.join(t, "Uno")
	quote := func() (*app.Order, string) {
		t.Helper()
		p := s.stored(t, c, 1500, 0, 0)
		placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
			How: "pickup", PointID: s.point})
		noErr(t, err)
		o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}}}, s.staff)
		noErr(t, err)
		wantTotal(t, "quoted with the promotion", o, 37800)
		if promoOf(t, o.ID) != promo {
			t.Fatalf("quoted with promotion %d", promoOf(t, o.ID))
		}
		return o, placed.AccessToken
	}
	first, _ := quote()
	second, token := quote()
	third, _ := quote()
	_, err := a.RecordParcelPay(ctx, s.branchID, first.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	checked(t, "B15a-3 第一张付了", first.ID)
	// the customer pays the second as they saw it
	saw := int64(37800)
	_, err = a.PayParcel(ctx, token, c.phone, app.ParcelPayInput{Way: "transfer", ChannelID: gcash(t), ExpectedTotal: &saw})
	wantCode(t, err, "QUOTE_CHANGED")
	var e *app.Error
	if !errors.As(err, &e) || e.Details.(map[string]any)["total"] != int64(42000) {
		t.Fatalf("the answer says the new amount: %+v", e)
	}
	o := s.shipment(t, token)
	wantTotal(t, "priced again", o, 42000)
	if promoOf(t, o.ID) != 0 || o.Parcel.Status != "quoted" {
		t.Fatalf("priced again: promotion %d, %s", promoOf(t, o.ID), o.Parcel.Status)
	}
	checked(t, "B15a-3 第二张重新算价", second.ID)
	pv, err := a.PreviewParcelPay(ctx, token, c.phone, nil)
	noErr(t, err)
	if pv.Totals.Total != 42000 {
		t.Fatalf("the preview: %+v", pv.Totals)
	}
	now := int64(42000)
	o, err = a.PayParcel(ctx, token, c.phone, app.ParcelPayInput{Way: "transfer", ChannelID: gcash(t), ExpectedTotal: &now})
	noErr(t, err)
	wantTotal(t, "claimed", o, 42000)
	checked(t, "B15a-3 第二张按新金额付", second.ID)
	// the store taking the third at its counter: the same, then at the new amount
	_, err = a.RecordParcelPay(ctx, s.branchID, third.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	wantCode(t, err, "QUOTE_CHANGED")
	o, err = a.RecordParcelPay(ctx, s.branchID, third.ID, app.ParcelStaffPay{Type: "cash", ExpectedTotal: &now}, s.staff)
	noErr(t, err)
	wantTotal(t, "the third at the counter", o, 42000)
	checked(t, "B15a-3 第三张柜台收", third.ID)
	var uses int
	noErr(t, a.DB.QueryRow(ctx, `SELECT used_count FROM promotions WHERE id=$1`, promo).Scan(&uses))
	if uses != 1 {
		t.Fatalf("the promotion was used %d times, want 1", uses)
	}
	walletClean(t)
}

// B15b-14: the customer's estimate counts the line's fee for a box over its
// weight, as the comparison does. Air general: over 30 kg a box 500.00. 16 kg
// and 15 kg: 31 kg charged, 300.00 + 60 × 120.00 = 7,500.00, and 500.00 →
// 8,000.00 (it said 7,500.00). A parcel heavier alone than the line takes
// cannot be asked on it.
func TestParcelEstimateCountsTheSurcharge(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Eve")
	ids := []int64{s.stored(t, c, 16000, 0, 0), s.stored(t, c, 15000, 0, 0)}
	on := func(line int64) app.ParcelEstimate {
		t.Helper()
		est, err := a.EstimateParcels(ctx, s.slug, "", c.phone, ids)
		noErr(t, err)
		for _, e := range est {
			if e.LineID == line {
				return e
			}
		}
		t.Fatalf("no estimate on line %d", line)
		return app.ParcelEstimate{}
	}
	if e := on(s.air); e.ChargeG != 31000 || e.Freight != 750000 || e.Surcharge != 50000 || e.Total != 800000 || e.Problem != "" {
		t.Fatalf("air: %+v", e)
	}
	// sea general has no such fee: 31 kg in "over 30 kg" at 75.00 = 2,325.00
	if e := on(s.sea); e.Freight != 232500 || e.Surcharge != 0 || e.Total != 232500 {
		t.Fatalf("sea: %+v", e)
	}
	// air takes 15 kg a box at most: the 16 kg parcel cannot go on it; 31 kg together still can on sea
	lines, err := a.ParcelLines(ctx, s.branchID)
	noErr(t, err)
	for _, l := range lines {
		if l.ID == s.air {
			l.Plan.MaxG = 15000
			_, err = a.SaveParcelLine(ctx, s.branchID, s.air, *l, s.owner)
			noErr(t, err)
		}
	}
	if e := on(s.air); e.Problem != "too_big" {
		t.Fatalf("air with a parcel over its limit: %+v", e)
	}
	if e := on(s.sea); e.Problem != "" {
		t.Fatalf("sea: %+v", e)
	}
}

// M2-2: a parcel order is in the sales of the shift it is paid in, like a
// service order: asked for three days ago, quoted and paid today (440.00),
// it is in today's shift, and the day it was asked for keeps its figures
// (it counted 1 order of 0.00 then, and 440.00 once quoted). One not paid
// is in no shift.
func TestParcelOrderIsInTheShiftItIsPaidIn(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	setFeature(t, s.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "上午", Start: "00:00", End: "12:00"}, {Name: "下午", Start: "12:00", End: "00:00"}}}, s.staff)
	noErr(t, err)
	movePlan(t, ws.Current.ID, time.Now().In(loc).AddDate(0, 0, -10).Format("2006-01-02"))
	asked := time.Now().Add(-72 * time.Hour)
	askedDay, today := asked.In(loc).Format("2006-01-02"), ws.Now.ShiftDay
	c := s.join(t, "Sam")
	ask := func() (int64, string) {
		t.Helper()
		p := s.stored(t, c, 1500, 0, 0)
		placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
			How: "pickup", PointID: s.point, ExtraIDs: []int64{s.photo}})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE orders SET created_at=$2 WHERE id=$1`, placed.OrderID, asked)
		noErr(t, err)
		return placed.OrderID, placed.AccessToken
	}
	shiftOf := func(id int64) (day string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(to_char(shift_day, 'YYYY-MM-DD'), '') FROM orders WHERE id=$1`, id).Scan(&day))
		return day
	}
	sales := func(day string) app.ShiftSales {
		t.Helper()
		r, err := a.ShiftDay(ctx, s.branchID, nil, day)
		noErr(t, err)
		return r.Total.Sales
	}
	paid, _ := ask()
	waiting, _ := ask()
	if shiftOf(paid) != "" || sales(askedDay).Orders != 0 {
		t.Fatalf("asked for, not paid: shift %q, the day's sales %+v", shiftOf(paid), sales(askedDay))
	}
	o, err := a.PackShipment(ctx, s.branchID, paid, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}},
		Done: []int64{s.photo}}, s.staff)
	noErr(t, err)
	wantTotal(t, "quoted", o, 44000)
	if shiftOf(paid) != "" || sales(askedDay).Total != 0 {
		t.Fatalf("quoted, not paid: shift %q, the day's sales %+v", shiftOf(paid), sales(askedDay))
	}
	o, err = a.RecordParcelPay(ctx, s.branchID, paid, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	checked(t, "M2-2 付款", o.ID)
	if shiftOf(paid) != today || o.ShiftName == "" {
		t.Fatalf("paid today: shift day %q (want %s), shift %q", shiftOf(paid), today, o.ShiftName)
	}
	if got := sales(today); got.Orders != 1 || got.Total != 44000 {
		t.Fatalf("today's sales: %+v", got)
	}
	if got := sales(askedDay); got.Orders != 0 || got.Total != 0 {
		t.Fatalf("the day it was asked for: %+v", got)
	}
	// the one still waiting for its quote is in no shift, and in nobody's count
	if shiftOf(waiting) != "" {
		t.Fatalf("not quoted: shift %q", shiftOf(waiting))
	}
	// a goods order stays in the shift it was placed in when it is paid later
	g := s.place(t, "pickup", s.cart())
	_, err = a.DB.Exec(ctx, `UPDATE orders SET created_at=$2 WHERE id=$1`, g.ID, asked)
	noErr(t, err)
	finishPickup(t, g, s.staff)
	if shiftOf(g.ID) != askedDay {
		t.Fatalf("a goods order moved to %q when paid", shiftOf(g.ID))
	}
}

// M2-1: a refund keeps the part given back to a card of uses, as it keeps
// its other amounts.
func TestRefundKeepsItsPackPart(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x", Method: "现金"},
		ownerOf(t, s.branchID))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE order_refunds SET pack_part = pack_part + 5000 WHERE order_id=$1`, o.ID)
	if err == nil || !strings.Contains(err.Error(), "a refund keeps its amounts") {
		t.Fatalf("the part given back to a card changed: %v", err)
	}
	checked(t, "M2-1", o.ID)
}

// M3-3: a head office row with one of its numbers missing is refused by the
// database (a CHECK that comes to NULL passes).
func TestHQRowsWithANumberMissingAreRefused(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ constraint, sql string }{
		// a head office brand price with no rounding: the sum was not checked
		{"brand_items_hq_price", `INSERT INTO brand_items (brand_id, item_id, price, hq, hq_price, pct_bp, round_to) VALUES (1, 1, 99999, true, 100, 0, NULL)`},
		// … or with no head office price
		{"brand_items_hq_price", `INSERT INTO brand_items (brand_id, item_id, price, hq, hq_price, pct_bp, round_to) VALUES (1, 1, 99999, true, NULL, 500, 1)`},
		// a store's own price of a choice with no head office price beside it
		{"menu_item_option_overrides_hq", `INSERT INTO menu_item_option_overrides (item_id, template_item_id, price, local_price) VALUES (1, 1, 500, 500)`},
		// the head office's top-up offer with no currency
		{"stored_campaigns_owner", `INSERT INTO stored_campaigns (name, merchant_id) VALUES ('x', 1)`},
	} {
		_, err := testApp.DB.Exec(ctx, c.sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != c.constraint {
			t.Fatalf("%s: want the check %s to refuse it, got %v", c.sql, c.constraint, err)
		}
	}
}
