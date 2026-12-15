package app_test

// Review 5b80f72, batch 6 (the head office): its categories, goods, option
// templates, import, and a chain closed down to one store.

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// B09-6: a new category needs a name, archived or not. B09-5: renaming one
// renames the stores' copies; a store's own English name stays while the
// name does, and goes with a new name; the stores hear of it.
func TestReviewB6HQCategory(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	_, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Archived: true})
	wantCode(t, err, "VALIDATION")
	var blank int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM hq_categories WHERE merchant_id=$1 AND name=''`, c.mid).Scan(&blank))
	if blank != 0 {
		t.Fatalf("%d categories with no name", blank)
	}

	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Name: "剁椒鱼头", Price: 68000, NeedsPrep: true,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	copyCat := func(branchID int64) (name, nameEn string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT name, name_en FROM menu_categories WHERE branch_id=$1 AND hq_category_id=$2`, branchID, cat).
			Scan(&name, &nameEn))
		return
	}
	// the store writes its own English name for the copy
	_, err = a.DB.Exec(ctx, `UPDATE menu_categories SET name_en='Signature' WHERE branch_id=$1 AND hq_category_id=$2`, c.b2, cat)
	noErr(t, err)
	var events0 int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM hq_log WHERE merchant_id=$1`, c.mid).Scan(&events0))

	// the head office moves it, the name the same and no English of its own: the store's stays
	_, err = a.HQSaveCategory(ctx, boss, c.boss, cat, app.HQCategoryInput{Name: "招牌", Sort: 3})
	noErr(t, err)
	if n, en := copyCat(c.b2); n != "招牌" || en != "Signature" {
		t.Fatalf("the store's own English name of the same name went: %q %q", n, en)
	}
	// renamed: the stores' copies follow, the old English goes with the old name
	_, err = a.HQSaveCategory(ctx, boss, c.boss, cat, app.HQCategoryInput{Name: "招牌菜"})
	noErr(t, err)
	if n, en := copyCat(c.b2); n != "招牌菜" || en != "" {
		t.Fatalf("renamed: %q %q", n, en)
	}
	if n, _ := copyCat(c.branchID); n != "招牌菜" {
		t.Fatalf("the other store's copy: %q", n)
	}
	// written down at the head office
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM hq_log WHERE merchant_id=$1 AND id > $2 AND action='items.category'`,
		c.mid, events0).Scan(&logged))
	if logged != 2 {
		t.Fatalf("the head office's log has %d category changes, want 2", logged)
	}
	// with an English name of its own, the head office's goes down
	_, err = a.HQSaveCategory(ctx, boss, c.boss, cat, app.HQCategoryInput{Name: "招牌菜", NameEn: "Specials"})
	noErr(t, err)
	if _, en := copyCat(c.b2); en != "Specials" {
		t.Fatalf("the head office's English: %q", en)
	}
}

// B09-7: a store's own price of a choice taken back leaves nothing waiting
// to be handed down. B09-9: a template renamed at the head office reaches
// the stores. B09-10: a store's own English name of a good stays when the
// head office has none.
func TestReviewB6HQGoodsPending(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3 := c.branchID
	add, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "加料", Title: "加料", Priced: true,
		Items: []app.OptionItemInput{{Name: "珍珠", Price: 1000}, {Name: "椰果", Price: 800}}})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "奶茶"})
	noErr(t, err)
	milk := app.HQItemInput{CategoryID: cat, Name: "珍珠奶茶", Price: 12000, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: app.HQItemScope{Stores: []int64{t3}}, Templates: []int64{add}, PriceRule: "free"}
	milkID, err := a.HQSaveItem(ctx, boss, c.boss, 0, milk)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	pending := func(step string) {
		t.Helper()
		items, _ := hqByName(t, boss)
		if it := items["珍珠奶茶"]; it.Pending != 0 {
			t.Fatalf("%s: 珍珠奶茶 waits to be handed down at %d stores: %+v", step, it.Pending, it.Stores)
		}
	}
	pending("handed down")
	m := hqCopy(t, t3, milkID)
	pearl := hqOpt(m.HQ, "珍珠").ChoiceID

	// B09-7: the store's own 珍珠 9.50, then the head office's again
	p950 := int64(950)
	_, err = a.SetLocalPrice(ctx, t3, m.ID, app.LocalPriceInput{Options: &[]app.LocalOptionPrice{{ChoiceID: pearl, Price: &p950}}}, c.staff)
	noErr(t, err)
	_, err = a.SetLocalPrice(ctx, t3, m.ID, app.LocalPriceInput{Options: &[]app.LocalOptionPrice{{ChoiceID: pearl}}}, c.staff)
	noErr(t, err)
	var rows int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_item_option_overrides WHERE item_id=$1`, m.ID).Scan(&rows))
	if rows != 0 {
		t.Fatalf("%d lines left of the store's own price taken back", rows)
	}
	if o := optionOf(groupOf(hqCopy(t, t3, milkID), "加料"), "珍珠"); o == nil || o.PriceDelta != 1000 {
		t.Fatalf("珍珠 back at the head office's 10.00: %+v", o)
	}
	pending("the store's own price taken back")
	hqClean(t)
	// sold now, hand-worked: 珍珠奶茶 120.00 + 珍珠 10.00 = 130.00 (no plan, tax or fees at T3)
	_, err = a.SaveSettings(ctx, t3, app.SettingsInput{Name: "T3", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	pearlOpt := optionOf(groupOf(hqCopy(t, t3, milkID), "加料"), "珍珠")
	o := c.place(t, "pickup", []app.QuoteLineInput{{ItemID: m.ID, Qty: 1, OptionIDs: []int64{pearlOpt.ID}}})
	if o.Totals.Subtotal != 13000 || o.Totals.Total != 13000 {
		t.Fatalf("珍珠奶茶 + 珍珠 at the head office's price: %+v", o.Totals)
	}
	checked(t, "珍珠 back at the head office's price", o.ID)

	// B09-10: the store writes its own English name; the head office has none
	noErr(t, a.SaveTranslation(ctx, t3, app.TranslationEdit{Entity: "item", EntityID: m.ID, Field: "name", Lang: "en", Text: "Pearl Milk Tea"},
		c.staff))
	pending("the store's own English name")
	// a change of the price goes down; the English name stays
	milk.Price = 12500
	_, err = a.HQSaveItem(ctx, boss, c.boss, milkID, milk)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if x := hqCopy(t, t3, milkID); x.Price != 12500 || x.NameEn != "Pearl Milk Tea" {
		t.Fatalf("after the hand-down: %d %q", x.Price, x.NameEn)
	}
	pending("handed down again")

	// B09-9: 加料 renamed 小料 at the head office
	tpls, err := a.HQOptionTemplates(ctx, boss)
	noErr(t, err)
	var keep []app.OptionItemInput
	for _, x := range tpls {
		if x.ID == add {
			for _, y := range x.Items {
				keep = append(keep, app.OptionItemInput{ID: y.ID, Name: y.Name, Price: y.Price})
			}
		}
	}
	_, err = a.HQSaveOptionTemplate(ctx, boss, c.boss, add, app.OptionTemplateInput{Purpose: "addon", Name: "小料", Title: "加料", Priced: true,
		Items: keep})
	noErr(t, err)
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.Action != "update" {
		t.Fatalf("the template renamed is something to hand down: %+v", p.Lines)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if storeTpl(t, t3, "小料") == nil || storeTpl(t, t3, "加料") != nil {
		t.Fatal("the store's copy of the template is still under its old name")
	}
	pending("the template renamed and handed down")
	hqClean(t)
}

// B09-8: two head office goods do not take over the same good of a store's
// own: one by its code, the other (with no code) by its name.
func TestReviewB6HQOneLinkEach(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	cebu := c.b2
	own, err := a.SaveCategory(ctx, cebu, 0, app.CategoryInput{Name: "本店"})
	noErr(t, err)
	fish, err := a.SaveItem(ctx, cebu, 0, app.ItemInput{CategoryID: own, Code: "X1", Name: "剁椒鱼", Price: 30000, Published: true, PickupAvailable: true})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	good := func(code, name string) int64 {
		id, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Code: code, Name: name, Price: 32000, NeedsPrep: true,
			DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{Stores: []int64{cebu}}})
		noErr(t, err)
		return id
	}
	byCode, byName := good("X1", "剁椒鱼（新）"), good("", "剁椒鱼")
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{})
	noErr(t, err)
	links, adds := 0, 0
	for _, l := range p.Lines {
		switch l.Action {
		case "link":
			links++
			if l.MenuItemID != fish {
				t.Fatalf("a link to another good: %+v", l)
			}
		case "add":
			adds++
		}
	}
	if links != 1 || adds != 1 {
		t.Fatalf("one takes the store's own good over, the other is added: %d links, %d added", links, adds)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	x, y := hqCopy(t, cebu, byCode), hqCopy(t, cebu, byName)
	if x == nil || y == nil || x.ID == y.ID {
		t.Fatalf("each head office good has its own copy: %+v %+v", x, y)
	}
	if x.ID != fish && y.ID != fish {
		t.Fatal("the store's own good was taken over by neither")
	}
	hqClean(t)
}

// B09-11: two lines of a sheet that are the same good (one by its name, one
// by its code): the second starts from what the first wrote.
func TestReviewB6HQImportSameGoodTwice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	x, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Code: "A01", Name: "鱼头", Price: 60000, NeedsPrep: true,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	head := []any{"分类 *", "商品名 *", "总部价（PHP） *", "编号", "规格", "选项模板", "适用门店", "门店改价", "必卖", "不参加价格方案", "各店价格", "上架", "工作台"}
	file := sheet(t, [][]any{head,
		{"招牌", "鱼头", 600, "", "", "", "", "", "是", "", "", "", ""},     // by its name: must sell now
		{"招牌", "剁椒鱼头", 680, "A01", "", "", "", "", "", "", "", "", ""}, // by its code: renamed, 必卖 left blank
	})
	m := runHQImport(t, boss, c.boss, file)
	if m.ValidRows != 2 {
		t.Fatalf("both lines taken: %+v %v", m, errorsByLine(m))
	}
	_, err = a.HQApplyMenuImport(ctx, boss, c.boss, m.ID)
	noErr(t, err)
	items, _ := hqByName(t, boss)
	it, ok := items["剁椒鱼头"]
	if !ok || it.ID != x || it.Price != 68000 || !it.MustSell {
		t.Fatalf("the second line undid the first's 必卖: %+v", it)
	}
}

// B10-3: a chain closed down to one store keeps its head office: the boss
// and finance still reach it, and the store's staff page does not take the
// head office's people away. B10-8: finance, at no store, is added to one.
func TestReviewB6ChainDownToOne(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	finName := uniq("fin")
	fin, err := a.SaveHQRole(ctx, boss, app.HQRoleInput{Role: app.HQFinance,
		New: &app.NewUser{Username: finName, Password: "password1", DisplayName: "Fin"}})
	noErr(t, err)
	// B10-8: finance is someone the boss may add to a store
	now := time.Now()
	_, err = a.HQAddToStore(ctx, boss, c.boss, fin, app.HQAddInput{BranchID: c.b2, Role: "cashier"}, now)
	noErr(t, err)
	if r, _, _ := roleRow(t, fin, c.b2); r != "cashier" {
		t.Fatalf("finance added to the second store: %q", r)
	}

	noErr(t, a.HQCloseStore(ctx, boss, c.b2))
	u := c.login(t, c.ownerName)
	if len(u.HQ) != 1 || u.HQ[0].Stores != 1 {
		t.Fatalf("the boss of a chain down to one store still has the head office: %+v", u.HQ)
	}
	if f := c.login(t, finName); len(f.HQ) != 1 || f.HQ[0].Role != app.HQFinance {
		t.Fatalf("finance still has the head office: %+v", f.HQ)
	}
	// the one store's staff page: a new cashier does not take finance's head office role away
	_, err = a.CreateStaff(ctx, c.branchID, app.NewUser{Username: uniq("c"), Password: "password1", DisplayName: "Ann", Role: "cashier"})
	noErr(t, err)
	var roles int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM merchant_roles WHERE merchant_id=$1 AND user_id=$2`, c.mid, fin).Scan(&roles))
	if roles != 1 {
		t.Fatal("the head office's finance went with a change on the store's staff page")
	}
	s := c.scope(t, u)
	if _, err := a.HQItems(ctx, s); err != nil {
		t.Fatalf("the head office's goods page: %v", err)
	}
}

// B10-7: a store opened later gets no ended head office promotion. B10-10:
// a parcel store opened with the settings copied has the extras. B10-11:
// not on the map, the store takes the clock of the store copied from in
// the same country, and in a country of several clocks it must be put on
// the map.
func TestReviewB6OpenStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	m60 := app.HQPromotionInput{PromotionInput: app.PromotionInput{Name: "满500减60", Kind: "amount_off", Threshold: 50000,
		Value: 6000, AppliesDelivery: true, AppliesPickup: true}, Stores: app.HQItemScope{All: true}, MainBrand: true}
	old, err := a.HQSavePromotion(ctx, boss, c.boss, 0, m60)
	noErr(t, err)
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, old, "active"))
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, old, "ended"))
	if p := hqPromoCopy(t, c.b2, old); p == nil || p.Status != "ended" {
		t.Fatalf("the store that ran it keeps it ended: %+v", p)
	}
	// the store copied from runs on another clock than the country's usual one
	_, err = a.DB.Exec(ctx, `UPDATE branches SET timezone='Asia/Shanghai', country_code='PH' WHERE id=$1`, c.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO parcel_extras (branch_id, name, name_en, price, per, active, sort) VALUES ($1, '木架', 'Crate', 5000, 'box', true, 0)`,
		c.branchID)
	noErr(t, err)
	noMap := app.SignupPlace{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Makati", Address: "1 Ayala Ave"}
	out, err := a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: uniq("新店"), Modes: []string{"pickup", "parcel"}, Place: noMap, From: c.branchID,
		Copy: app.HQCopy{Settings: true}})
	noErr(t, err)
	var tz string
	var extras []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone, ARRAY(SELECT name FROM parcel_extras WHERE branch_id=$1 ORDER BY sort, id)
		FROM branches WHERE id=$1`, out.BranchID).Scan(&tz, &extras))
	if tz != "Asia/Shanghai" {
		t.Fatalf("not on the map: the clock %q, want the copied store's", tz)
	}
	if len(extras) != 1 || extras[0] != "木架" {
		t.Fatalf("the parcel extras copied: %v", extras)
	}
	if p := hqPromoCopy(t, out.BranchID, old); p != nil {
		t.Fatalf("the store opened later has the ended promotion: %+v", p)
	}
	// a country of several clocks: on the map, or no store
	la := app.SignupPlace{CountryCode: "US", Country: "United States", Province: "California", City: "Los Angeles", Address: "1 Main St"}
	_, err = a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: uniq("LA"), Modes: []string{"pickup"}, Place: la, From: c.branchID})
	wantCode(t, err, "PLACE_NEEDED")
}
