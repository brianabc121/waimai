package app_test

// Review 5b80f72, batch 7: the goods catalogue, its imports and
// translations, and the staff accounts.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// B11-1: a picture import of a store with head office goods goes ahead when
// none of its rows changes one; one that would is named.
func TestReviewB7ImageImportHQ(t *testing.T) {
	a, ctx := need(t), context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	drinks, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "饮品"})
	noErr(t, err)
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: drinks, Name: "酸梅汤", Price: 8000,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{
		"b7.jpg": {Items: []app.ReadItem{ri("", "饮品", "酸梅汤", "90"), ri("", "早餐", "豆浆", "35")}}}})
	m := readPictures(t, c.branchID, "b7.jpg")
	own := app.StoreImports(c.branchID)
	plum := rowByName(t, m, "酸梅汤")
	if plum.Match == nil {
		t.Fatalf("酸梅汤 is not matched: %+v", plum)
	}
	m, err = a.SaveImportRows(ctx, own, m.ID, app.RowsPatch{Edit: []app.RowEdit{{ID: plum.ID, Decision: str("update")}}})
	noErr(t, err)
	_, err = a.ApplyImageImport(ctx, own, m.ID, true, c.staff)
	wantCode(t, err, "HQ_ITEM")
	var ae *app.Error
	if errors.As(err, &ae); fmt.Sprint(ae.Details) != "map[name:酸梅汤]" {
		t.Fatalf("the head office's good is not named: %v", ae.Details)
	}
	m, err = a.SaveImportRows(ctx, own, m.ID, app.RowsPatch{Edit: []app.RowEdit{{ID: plum.ID, Decision: str("skip")}}})
	noErr(t, err)
	m, err = a.ApplyImageImport(ctx, own, m.ID, true, c.staff)
	noErr(t, err)
	if m.Status != "applied" || m.CreatedCount != 1 {
		t.Fatalf("applied: %+v", m)
	}
}

// B11-3: a merchant's English name the same as the machine's translation
// stays theirs.
func TestReviewB7EnglishNameKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, false)
	a := app.New(testApp.DB, "test-secret")
	a.Translator = &markTranslator{}
	noErr(t, a.TranslateMenu(ctx, s.branchID, false))
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET name_en='en:water' WHERE id=$1`, s.water)
	noErr(t, err)
	noErr(t, a.TranslateMenu(ctx, s.branchID, false))
	var en, status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT i.name_en, t.status FROM menu_items i JOIN content_translations t
		ON t.entity='item' AND t.entity_id=i.id AND t.field='name' AND t.lang='en' WHERE i.id=$1`, s.water).Scan(&en, &status))
	if en != "en:water" || status != "human" {
		t.Fatalf("the merchant's English name: %q (%s)", en, status)
	}
}

// B11-4: a sheet brought back keeps a sold out option sold out, and a
// changed one keeps the ones it still has; B11-15: the platform's import
// is the platform's in the sale log.
func TestReviewB7SheetSoldOut(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE options SET sold_out = true WHERE name = 'hot'
		AND group_id IN (SELECT id FROM option_groups WHERE item_id=$1)`, s.chicken)
	noErr(t, err)
	soldOut := func() map[string]bool {
		out := map[string]bool{}
		for _, o := range itemsByName(t, s.branchID)["chicken"].Groups[0].Options {
			out[o.Name] = o.SoldOut
		}
		return out
	}
	file, err := a.MenuTemplate(ctx, s.branchID, true)
	noErr(t, err)
	m := runImport(t, s.branchID, file)
	_, err = a.ApplyMenuImport(ctx, s.branchID, m.ID, app.Actor{Type: "staff"})
	noErr(t, err)
	if so := soldOut(); !so["hot"] || so["mild"] {
		t.Fatalf("after its own export: %v", so)
	}
	head := []any{"分类 *", "菜名 *", "价格（PHP） *", "规格", "上架"}
	m = runImport(t, s.branchID, sheet(t, [][]any{head, {"C", "chicken", 169, "spice：mild，hot+10，extra+20", ""},
		{"C", "B7 soup", 99, "", "是"}}))
	admin := adminActor(t)
	_, err = a.AdminApplyMenuImport(ctx, admin, s.branchID, m.ID)
	noErr(t, err)
	if so := soldOut(); !so["hot"] || so["mild"] || so["extra"] || len(so) != 3 {
		t.Fatalf("after a changed sheet: %v", so)
	}
	var via string
	var by *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT l.via, l.by_user FROM item_sale_log l JOIN menu_items i ON i.id = l.item_id
		WHERE i.branch_id=$1 AND i.name='B7 soup' ORDER BY l.id DESC LIMIT 1`, s.branchID).Scan(&via, &by))
	if via != "platform" || by == nil || *by != admin.ID {
		t.Fatalf("the platform's import in the sale log: %q %v", via, by)
	}
}

// B11-7: a sheet row naming the head office's template is that row's
// error; the rest come in.
func TestReviewB7SheetHQTemplate(t *testing.T) {
	a, ctx := need(t), context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	sweet, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "flavor", Name: "甜度", Title: "甜度",
		Items: []app.OptionItemInput{{Name: "少糖"}, {Name: "去冰"}}})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "奶茶"})
	noErr(t, err)
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Name: "珍珠奶茶", Price: 12000, NeedsPrep: true,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}, Templates: []int64{sweet}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if storeTpl(t, c.branchID, "甜度") == nil {
		t.Fatal("the store has no copy of 甜度")
	}
	head := []any{"分类 *", "菜名 *", "价格 *", "选项模板"}
	m := runImport(t, c.branchID, sheet(t, [][]any{head, {"C", "本地奶茶", 90, "甜度"}, {"C", "本地柠檬", 80, ""}}))
	if m.Status != "parsed" || m.ErrorRows != 1 || m.ValidRows != 1 {
		t.Fatalf("parsed: %s valid=%d errors=%d %+v", m.Status, m.ValidRows, m.ErrorRows, m.Rows)
	}
	m, err = a.ApplyMenuImport(ctx, c.branchID, m.ID, c.staff)
	noErr(t, err)
	if m.CreatedCount != 1 {
		t.Fatalf("applied: %+v", m)
	}
}

// B11-8: an order that cannot be closed does not keep the others open past
// their time.
func TestReviewB7ExpireStuck(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	stuck := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	other := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	_, err := a.DB.Exec(ctx, `UPDATE orders SET accept_deadline = now() - CASE WHEN id=$1 THEN interval '2 minutes'
		ELSE interval '1 minute' END WHERE id = ANY($2)`, stuck.ID, []int64{stuck.ID, other.ID})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION zz_b7_stuck() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.id = %d AND NEW.acceptance_status <> 'pending' THEN RAISE EXCEPTION 'stuck'; END IF;
			RETURN NEW;
		END $$`, stuck.ID))
	noErr(t, err)
	drop := func() {
		_, _ = a.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS zz_b7_stuck ON orders`)
		_, _ = a.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS zz_b7_stuck()`)
	}
	defer drop()
	_, err = a.DB.Exec(ctx, `CREATE TRIGGER zz_b7_stuck BEFORE UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION zz_b7_stuck()`)
	noErr(t, err)
	_, err = a.ExpirePendingOrders(ctx)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprint(stuck.ID)) {
		t.Fatalf("the stuck order is not told: %v", err)
	}
	o, err := a.GetOrder(ctx, other.ID)
	noErr(t, err)
	if o.DisplayStatus != "cancelled" || o.CloseReason != "accept_timeout" {
		t.Fatalf("the other order: %s %s", o.DisplayStatus, o.CloseReason)
	}
	drop()
	_, err = a.ExpirePendingOrders(ctx)
	noErr(t, err)
	o, err = a.GetOrder(ctx, stuck.ID)
	noErr(t, err)
	if o.DisplayStatus != "cancelled" {
		t.Fatalf("the stuck order once it can close: %s", o.DisplayStatus)
	}
}

// B11-16: a fee item and a deleted good are not put on sale from the
// catalogue; B11-17: a good taken off at its station and sold out and back
// meanwhile is still offered ticked to put back.
func TestReviewB7PatchHidden(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	var feeCat, fee int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort, archived)
		VALUES ($1, '房费', 'Room fees', 9999, true) RETURNING id`, s.branchID).Scan(&feeCat))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, price, published, archived, kind,
		needs_prep, delivery_available, pickup_available, dine_in_available, staff_need)
		VALUES ($1, $2, '房费', 'Room fee', 0, false, true, 'fee', false, false, false, false, 0) RETURNING id`, s.branchID, feeCat).Scan(&fee))
	yes, no := true, false
	wantCode(t, a.PatchItem(ctx, s.branchID, fee, app.ItemPatch{Archived: &no}, s.staff), "NOT_FOUND")
	wantCode(t, a.PatchItem(ctx, s.branchID, fee, app.ItemPatch{Published: &yes}, s.staff), "NOT_FOUND")
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{Archived: &yes}, s.staff))
	wantCode(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{Published: &yes}, s.staff), "NOT_FOUND")
	wantCode(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{SoldOut: &yes}, s.staff), "NOT_FOUND")
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{Archived: &no}, s.staff))

	grill, err := a.SaveStation(ctx, s.branchID, 0, app.StationInput{Name: "烧烤台", Active: true, Sort: 1})
	noErr(t, err)
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	wings, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "烤鸡翅", Price: 5000, Published: true,
		NeedsPrep: true, PickupAvailable: true, DeliveryAvailable: true, StationID: &grill})
	noErr(t, err)
	_, err = a.StationSale(ctx, s.branchID, []int64{wings}, []int64{grill}, "unpublish", s.staff)
	noErr(t, err)
	noErr(t, a.PatchItem(ctx, s.branchID, wings, app.ItemPatch{SoldOut: &yes}, s.staff))
	noErr(t, a.PatchItem(ctx, s.branchID, wings, app.ItemPatch{SoldOut: &no}, s.staff))
	v, err := a.StationGoods(ctx, s.branchID, []int64{grill})
	noErr(t, err)
	if len(v.Goods) != 1 || !v.Goods[0].OffHere {
		t.Fatalf("烤鸡翅 not offered to put back: %+v", v.Goods)
	}
}

// B11-20: an option renamed in its place does not show its old name's
// translation; the merchant's own is kept to offer back.
func TestReviewB7RenamedOption(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	chicken := itemsByName(t, s.branchID)["chicken"]
	hot := chicken.Groups[0].Options[1]
	noErr(t, a.SaveTranslation(ctx, s.branchID, app.TranslationEdit{Entity: "option", EntityID: hot.ID, Field: "name",
		Lang: "th", Text: "เผ็ด"}, s.staff))
	_, err := a.SaveItem(ctx, s.branchID, s.chicken, app.ItemInput{CategoryID: chicken.CategoryID, Name: "chicken", Price: chicken.Price,
		NeedsPrep: true, Published: true, DeliveryAvailable: true, PickupAvailable: true, Groups: []app.OptionGroupInput{
			{Name: "spice", MinSelect: 1, MaxSelect: 1, Options: []app.OptionInput{{Name: "mild"}, {Name: "sweet", PriceDelta: 1000}}}}})
	noErr(t, err)
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	noErr(t, a.LocalizeStorefront(ctx, sf, "th"))
	it := findItem(sf, s.chicken)
	sweet := it.Groups[0].Options[1]
	if sweet.Name != "sweet" || sweet.NameTr == "เผ็ด" {
		t.Fatalf("the renamed option reads %q", sweet.NameTr)
	}
	var prev string
	noErr(t, a.DB.QueryRow(ctx, `SELECT prev_text FROM content_translations WHERE entity='option' AND entity_id=$1 AND lang='th'`,
		sweet.ID).Scan(&prev))
	if prev != "เผ็ด" {
		t.Fatalf("the merchant's own is not kept to offer back: %q", prev)
	}
}

// B12a-5: a person on a delivery at one store is not turned off from
// another. B12a-10: a number typed in is kept as a number and the change
// is in the staff log.
func TestReviewB7StaffAccount(t *testing.T) {
	a, ctx := need(t), context.Background()
	c := newChain(t)
	o := c.place(t, "delivery", []app.QuoteLineInput{{ItemID: c.tea, Qty: 1}})
	o, err := a.Accept(ctx, o.ID, o.Version, c.staff)
	noErr(t, err)
	o = readyPack(t, o, c.staff)
	_, err = a.AssignRider(ctx, o.ID, c.rider1, c.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'staff')`, c.rider1, c.b2)
	noErr(t, err)
	off := false
	wantCode(t, a.UpdateStaff(ctx, c.b2, c.rider1, app.StaffPatch{Active: &off}, c.boss), "STAFF_HAS_DELIVERIES")

	bad, typed := "call me", "0917 123 4567"
	wantCode(t, a.UpdateStaff(ctx, c.b2, c.rider1, app.StaffPatch{Phone: &bad}, c.boss), "PHONE_NOT_NUMBER")
	noErr(t, a.UpdateStaff(ctx, c.b2, c.rider1, app.StaffPatch{Phone: &typed}, c.boss))
	var phone string
	var detail []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.phone, (SELECT detail FROM audit_logs WHERE branch_id=$2 AND action='staff.update'
		ORDER BY id DESC LIMIT 1) FROM users u WHERE u.id=$1`, c.rider1, c.b2).Scan(&phone, &detail))
	var logged map[string]any
	noErr(t, json.Unmarshal(detail, &logged))
	if phone != "+639171234567" || logged["phone"] == nil || strings.Contains(fmt.Sprint(logged["phone"]), "1234567") {
		t.Fatalf("number %q, logged %v", phone, logged)
	}
}
