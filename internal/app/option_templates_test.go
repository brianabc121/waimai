package app_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/xuri/excelize/v2"
)

// Option templates (docs/OPTION_TEMPLATE_DESIGN.md, 第一批).

func flavor(name string, multi bool, tags ...string) app.OptionTemplateInput {
	in := app.OptionTemplateInput{Purpose: app.PurposeFlavor, Name: name, Title: name}
	if !multi {
		in.MaxSelect = 1
	}
	for _, x := range tags {
		in.Items = append(in.Items, app.OptionItemInput{Name: x})
	}
	return in
}

func tplItems(t *testing.T, branchID, id int64) map[string]int64 {
	t.Helper()
	l, err := testApp.OptionTemplates(context.Background(), branchID)
	noErr(t, err)
	out := map[string]int64{}
	for _, x := range l {
		if x.ID == id {
			for _, i := range x.Items {
				out[i.Name] = i.ID
			}
		}
	}
	return out
}

// itemNote is the store's item note template.
func itemNote(t *testing.T, branchID int64) app.OptionTemplate {
	t.Helper()
	l, err := testApp.OptionTemplates(context.Background(), branchID)
	noErr(t, err)
	if len(l) == 0 || l[0].Purpose != app.PurposeItemNote {
		t.Fatalf("the item note is not first: %+v", l)
	}
	return l[0]
}

// milkTea adds sweetness, temperature and a pick-any template, all free, and
// puts them on tea.
func (s *store) milkTea(t *testing.T) ([]int64, map[string]int64) {
	t.Helper()
	ctx, a := context.Background(), testApp
	ids := []int64{}
	tags := map[string]int64{}
	for _, in := range []app.OptionTemplateInput{flavor("甜度", false, "少糖", "无糖"), flavor("温度", false, "去冰", "热"),
		flavor("其他", true, "打包分开装", "不要吸管")} {
		id, err := a.SaveOptionTemplate(ctx, s.branchID, 0, in)
		noErr(t, err)
		noErr(t, a.SetOptionTemplateItems(ctx, s.branchID, id, []int64{s.tea}))
		ids = append(ids, id)
		for k, v := range tplItems(t, s.branchID, id) {
			tags[k] = v
		}
	}
	return ids, tags
}

// Free templates: tags under the template's title, never in the money (T2);
// the order keeps them as they were (T4).
func TestFreeTemplatesOnOrders(t *testing.T) {
	need(t)
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	tpls, tags := s.milkTea(t)

	// the storefront shows the item's templates and the item note last
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	tea := findItem(sf, s.tea)
	if len(tea.Notes) != 4 || tea.Notes[0].Name != "甜度" || len(tea.Notes[0].Tags) != 2 || tea.Notes[0].Multi || !tea.Notes[2].Multi ||
		!tea.Notes[3].Free || tea.Notes[3].Name != "备注" || tea.Notes[3].MaxChars != 50 || len(tea.TemplateIDs) != 3 || tea.TemplateIDs[0] != tpls[0] {
		t.Fatalf("notes on the menu: %+v", tea.Notes)
	}
	if w := findItem(sf, s.water); len(w.Notes) != 1 || !w.Notes[0].Free {
		t.Fatalf("water has the item note only: %+v", w.Notes)
	}

	// two from a pick-one template, a tag of another item, a tag twice: refused
	for _, ids := range [][]int64{{tags["少糖"], tags["无糖"]}, {tags["少糖"], 99999999}, {tags["热"], tags["热"]}} {
		_, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
			Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, NoteTagIDs: ids}}}, "")
		if err == nil {
			t.Fatalf("tags %v were taken", ids)
		}
	}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: s.water, Qty: 1, NoteTagIDs: []int64{tags["热"]}}}}, "")
	wantCode(t, err, "NOTE_TAGS_INVALID")

	// the order keeps the tags in the item's order under their titles, the
	// typed words beside them; the price is untouched
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, Note: "珍珠多一点",
		NoteTagIDs: []int64{tags["打包分开装"], tags["热"], tags["少糖"], tags["不要吸管"]}}})
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	it := o.Items[0]
	if it.UnitPrice != 6900 || it.Note != "珍珠多一点" || len(it.NoteTags) != 4 || it.NoteTags[0].Name != "少糖" ||
		it.NoteTags[0].Group != "甜度" || it.NoteTags[1].Name != "热" || it.NoteTags[2].Name != "打包分开装" || it.NoteTags[2].Group != "其他" {
		t.Fatalf("order line: %+v", it)
	}
	checked(t, "free tags on a pickup order", o.ID)

	// renaming a tag and dropping another keeps the ids of the rest; the order stays
	_, err = a.SaveOptionTemplate(ctx, s.branchID, tpls[0], app.OptionTemplateInput{Name: "甜度", Title: "糖", MaxSelect: 1,
		Items: []app.OptionItemInput{{ID: tags["少糖"], Name: "少少糖"}, {ID: tags["无糖"], Name: "无糖"}}})
	noErr(t, err)
	_, err = a.SaveOptionTemplate(ctx, s.branchID, tpls[1], app.OptionTemplateInput{Name: "温度", Title: "温度", MaxSelect: 1,
		Items: []app.OptionItemInput{{ID: tags["去冰"], Name: "去冰"}}})
	noErr(t, err)
	if got := tplItems(t, s.branchID, tpls[0]); got["少少糖"] != tags["少糖"] {
		t.Fatalf("after edit: %v", got)
	}
	got, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if got.Items[0].NoteTags[0].Name != "少糖" || got.Items[0].NoteTags[0].Group != "甜度" {
		t.Fatal("the order changed with the template")
	}

	// again: the tags still offered by id, the one dropped as words
	r, err := a.Reorder(ctx, p.AccessToken)
	noErr(t, err)
	if len(r.Lines) != 1 || len(r.Lines[0].NoteTagIDs) != 3 || r.Lines[0].Note != "热 珍珠多一点" {
		t.Fatalf("reorder: %+v", r.Lines)
	}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, NoteTagIDs: []int64{tags["热"]}}}}, "")
	wantCode(t, err, "NOTE_TAGS_INVALID")

	// a template customers must choose from
	_, err = a.SaveOptionTemplate(ctx, s.branchID, tpls[0], app.OptionTemplateInput{Name: "甜度", Title: "糖", MinSelect: 1, MaxSelect: 1,
		Items: []app.OptionItemInput{{ID: tags["少糖"], Name: "少少糖"}, {ID: tags["无糖"], Name: "无糖"}}})
	noErr(t, err)
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}}, "")
	wantCode(t, err, "NOTE_TAGS_INVALID")

	// an item uses at most ten templates; deleting one takes it off
	for i := 0; i < 8; i++ {
		id, err := a.SaveOptionTemplate(ctx, s.branchID, 0, flavor(string(rune('A'+i)), false, "x"))
		noErr(t, err)
		err = a.SetOptionTemplateItems(ctx, s.branchID, id, []int64{s.tea})
		if i == 7 {
			wantCode(t, err, "ITEM_TEMPLATES_FULL")
		} else {
			noErr(t, err)
		}
	}
	noErr(t, a.DeleteOptionTemplate(ctx, s.branchID, tpls[0]))
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	tea = findItem(sf, s.tea)
	if len(tea.TemplateIDs) != 9 || tea.TemplateIDs[0] != tpls[1] {
		t.Fatalf("after delete: %v", tea.TemplateIDs)
	}
	// the item form replaces the item's templates in its order; left out it keeps them
	two := []int64{tea.TemplateIDs[1], tea.TemplateIDs[0]}
	_, err = a.SaveItem(ctx, s.branchID, s.water, app.ItemInput{CategoryID: tea.CategoryID, Name: "water", Price: 3000,
		Published: true, PickupAvailable: true, TemplateIDs: &two})
	noErr(t, err)
	_, err = a.SaveItem(ctx, s.branchID, s.water, app.ItemInput{CategoryID: tea.CategoryID, Name: "water", Price: 3000,
		Published: true, PickupAvailable: true})
	noErr(t, err)
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if w := findItem(sf, s.water); len(w.TemplateIDs) != 2 || w.TemplateIDs[0] != two[0] || w.Notes[0].ID != two[0] {
		t.Fatalf("water templates: %v", w.TemplateIDs)
	}
	// a template's choices are free unless it says they cost
	_, err = a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeFlavor, Name: "y", Title: "y",
		Items: []app.OptionItemInput{{Name: "z", Price: 100}}})
	wantCode(t, err, "TEMPLATE_FREE")
	_, err = a.DB.Exec(ctx, `UPDATE option_template_items SET price=100 WHERE id=$1`, tags["去冰"])
	if err == nil {
		t.Fatal("the database let a free choice cost")
	}
}

// Priced templates are option groups of the items using them (T1): codes,
// several portions, edits in place, the item form, taking it off.
func TestPricedTemplates(t *testing.T) {
	need(t)
	s := newStore(t, false)
	ctx, a := context.Background(), testApp

	for _, in := range []app.OptionTemplateInput{
		{Purpose: app.PurposeAddon, Name: "", Title: "加料", Priced: true, Items: []app.OptionItemInput{{Name: "上海青", Price: 2000}}},
		{Purpose: app.PurposeAddon, Name: "麻辣烫", Title: "加料", Priced: true},
		{Purpose: app.PurposeAddon, Name: "麻辣烫", Title: "", Priced: true, Items: []app.OptionItemInput{{Name: "上海青"}}},
		{Purpose: app.PurposeAddon, Name: "麻辣烫", Title: "加料", Priced: true, Items: []app.OptionItemInput{{Code: "AC02", Name: "上海青"}, {Code: "ac02", Name: "油麦菜"}}},
		{Purpose: app.PurposeAddon, Name: "麻辣烫", Title: "加料", Priced: true, Items: []app.OptionItemInput{{Name: "上海青", Price: -1}}},
		{Purpose: app.PurposeItemNote, Name: "麻辣烫", Title: "加料", Items: []app.OptionItemInput{{Name: "上海青"}}},
		{Purpose: "topping", Name: "麻辣烫", Title: "加料", Items: []app.OptionItemInput{{Name: "上海青"}}},
	} {
		if _, err := a.SaveOptionTemplate(ctx, s.branchID, 0, in); err == nil {
			t.Fatalf("template %+v was taken", in)
		}
	}

	tpl, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "麻辣烫", Title: "加菜",
		Priced: true, AllowQty: true, Items: []app.OptionItemInput{{Code: "ac02", Name: "上海青", Price: 2000}, {Code: "AC03", Name: "油麦菜", Price: 3000}}})
	noErr(t, err)
	noErr(t, a.SetOptionTemplateItems(ctx, s.branchID, tpl, []int64{s.tea}))
	group := func() *app.OptionGroup {
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		it := findItem(sf, s.tea)
		for i, g := range it.Groups {
			if g.TemplateID != nil && *g.TemplateID == tpl {
				return &it.Groups[i]
			}
		}
		return nil
	}
	g := group()
	if g == nil || g.TemplatePurpose != app.PurposeAddon || g.Name != "加菜" || g.MinSelect != 0 || g.MaxSelect != 2 || !g.Qty || len(g.Options) != 2 ||
		g.Options[0].Code != "AC02" || g.Options[0].PriceDelta != 2000 {
		t.Fatalf("template group on the item: %+v", g)
	}
	keep, keepItem := g.Options[0].ID, tplItems(t, s.branchID, tpl)["上海青"]

	// two portions of one choice and one of the other: 69.00 + 20.00 × 2 + 30.00 = 139.00
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 2, OptionIDs: []int64{g.Options[0].ID, g.Options[0].ID, g.Options[1].ID}}}}, "")
	noErr(t, err)
	if q.Lines[0].UnitPrice != 13900 || q.Totals.Subtotal != 27800 {
		t.Fatalf("unit %d subtotal %d", q.Lines[0].UnitPrice, q.Totals.Subtotal)
	}
	for _, o := range q.Lines[0].Options {
		if !o.Topping || o.Group != "加菜" {
			t.Fatalf("option %+v is not an extra under its title", o)
		}
	}

	// editing the template follows on the item; kept choices keep their ids
	_, err = a.SaveOptionTemplate(ctx, s.branchID, tpl, app.OptionTemplateInput{Name: "麻辣烫", Title: "加料", MaxSelect: 1, Priced: true,
		Items: []app.OptionItemInput{{ID: keepItem, Code: "AC02", Name: "上海青", Price: 2500, SoldOut: true}, {Code: "AC04", Name: "金针菇", Price: 1500}}})
	noErr(t, err)
	g = group()
	if g.Name != "加料" || g.MaxSelect != 1 || g.Qty || len(g.Options) != 2 || g.Options[0].ID != keep || g.Options[0].PriceDelta != 2500 ||
		!g.Options[0].SoldOut || g.Options[1].Name != "金针菇" {
		t.Fatalf("after editing: %+v", g)
	}
	// without several portions, one choice twice is refused
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, OptionIDs: []int64{g.Options[1].ID, g.Options[1].ID}}}}, "")
	wantCode(t, err, "VALIDATION")

	// saving the item form keeps template groups out of its own groups
	sf, _ := a.Storefront(ctx, s.slug)
	tea := findItem(sf, s.tea)
	_, err = a.SaveItem(ctx, s.branchID, s.tea, app.ItemInput{CategoryID: tea.CategoryID, Name: tea.Name, Price: tea.Price,
		Published: true, PickupAvailable: true, Groups: []app.OptionGroupInput{{Name: "杯型", MinSelect: 1, MaxSelect: 1,
			Options: []app.OptionInput{{Name: "中杯"}, {Name: "大杯", PriceDelta: 500}}}}})
	noErr(t, err)
	sf, _ = a.Storefront(ctx, s.slug)
	tea = findItem(sf, s.tea)
	if len(tea.Groups) != 2 || tea.Groups[0].Name != "杯型" || group().Options[0].ID != keep || len(tea.TemplateIDs) != 1 {
		t.Fatalf("after the item form: %+v", tea.Groups)
	}

	// a template that stops costing: its prices go to 0 and its group goes,
	// its choices become tags
	_, err = a.SaveOptionTemplate(ctx, s.branchID, tpl, app.OptionTemplateInput{Name: "麻辣烫", Title: "加料",
		Items: []app.OptionItemInput{{ID: keepItem, Code: "AC02", Name: "上海青", Price: 0}}})
	noErr(t, err)
	if group() != nil {
		t.Fatal("the group stayed after the template stopped costing")
	}
	sf, _ = a.Storefront(ctx, s.slug)
	if n := findItem(sf, s.tea).Notes; len(n) != 2 || n[0].Tags[0].ID != keepItem {
		t.Fatalf("tags of the free template: %+v", n)
	}
	_, err = a.SaveOptionTemplate(ctx, s.branchID, tpl, app.OptionTemplateInput{Name: "麻辣烫", Title: "加料", Priced: true,
		Items: []app.OptionItemInput{{ID: keepItem, Code: "AC02", Name: "上海青", Price: 2000}}})
	noErr(t, err)

	// the item form can take the template off
	_, err = a.SaveItem(ctx, s.branchID, s.tea, app.ItemInput{CategoryID: tea.CategoryID, Name: tea.Name, Price: tea.Price,
		Published: true, PickupAvailable: true, TemplateIDs: &[]int64{}})
	noErr(t, err)
	if group() != nil {
		t.Fatal("the template group stayed after taking the template off")
	}

	// deleting the template removes its group from every item
	noErr(t, a.SetOptionTemplateItems(ctx, s.branchID, tpl, []int64{s.tea, s.water}))
	noErr(t, a.DeleteOptionTemplate(ctx, s.branchID, tpl))
	sf, _ = a.Storefront(ctx, s.slug)
	for _, id := range []int64{s.tea, s.water} {
		for _, g := range findItem(sf, id).Groups {
			if g.TemplateID != nil {
				t.Fatalf("group left after delete: %+v", g)
			}
		}
	}
}

// The item note (Q64, T6): every item has it, it is last and cannot be taken
// off; the store changes its title, hint, tags and length; different notes
// are different lines whose money adds up as one line.
func TestItemNote(t *testing.T) {
	need(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	n := itemNote(t, s.branchID)
	if n.Title != "备注" || n.MaxChars != 50 || n.Placeholder == "" || !n.FreeText {
		t.Fatalf("a new store's item note: %+v", n)
	}
	wantCode(t, a.DeleteOptionTemplate(ctx, s.branchID, n.ID), "ITEM_NOTE_STAYS")
	wantCode(t, a.SetOptionTemplateItems(ctx, s.branchID, n.ID, []int64{s.tea}), "ITEM_NOTE_STAYS")
	_, err := a.SaveItem(ctx, s.branchID, s.tea, app.ItemInput{CategoryID: findItem(mustStorefront(t, s.slug), s.tea).CategoryID,
		Name: "tea", Price: 6900, Published: true, PickupAvailable: true, TemplateIDs: &[]int64{n.ID}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, n.ID, app.OptionTemplateInput{Name: n.Name, Title: "给技师的话", MaxChars: 300})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, n.ID, app.OptionTemplateInput{Name: n.Name, Title: "给技师的话", MaxChars: 10,
		Placeholder: "想说什么", Priced: true, MinSelect: 1, Items: []app.OptionItemInput{{Name: "怕痒"}, {Name: "不想聊天"}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, n.ID, app.OptionTemplateInput{Name: n.Name, Title: "给技师的话", MaxChars: 10,
		Placeholder: "想说什么", Priced: true, Items: []app.OptionItemInput{{Name: "怕痒"}, {Name: "不想聊天"}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, n.ID, app.OptionTemplateInput{Name: n.Name, Title: "给技师的话", MaxChars: 10,
		Placeholder: "想说什么", Items: []app.OptionItemInput{{Name: "怕痒"}, {Name: "不想聊天"}}})
	noErr(t, err)
	n = itemNote(t, s.branchID)
	if n.Title != "给技师的话" || n.Priced || n.MaxChars != 10 || len(n.Items) != 2 {
		t.Fatalf("after edit: %+v", n)
	}
	tags := tplItems(t, s.branchID, n.ID)

	// a new item has it too
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	newItem, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "新品", Price: 1000, Published: true, PickupAvailable: true})
	noErr(t, err)
	if it := findItem(mustStorefront(t, s.slug), newItem); len(it.Notes) != 1 || it.Notes[0].Name != "给技师的话" || len(it.Notes[0].Tags) != 2 {
		t.Fatalf("a new item's notes: %+v", it.Notes)
	}

	// too many words are refused; tags and words go on the line
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, Note: "一二三四五六七八九十一"}}}, "")
	wantCode(t, err, "NOTE_TOO_LONG")
	// tax 12% included: two teas 138.00, tax 138.00 × 12/112 = 14.785 → 14.79,
	// one line or two lines with different notes, the same 138.00 (T6)
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, Note: "轻一点", NoteTagIDs: []int64{tags["怕痒"]}},
		{ItemID: s.tea, Qty: 1}})
	one := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	if len(q.Lines) != 2 || q.Totals.Subtotal != 13800 || q.Totals.Subtotal != one.Totals.Subtotal || q.Totals.Total != one.Totals.Total {
		t.Fatalf("two lines %+v, one line %+v", q.Totals, one.Totals)
	}
	if x := q.Lines[0].NoteTags; len(x) != 1 || x[0].Group != "给技师的话" || !x[0].Note || q.Lines[0].Note != "轻一点" {
		t.Fatalf("the line's note: %+v", q.Lines[0])
	}
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "two lines with different notes", o.ID)

	// a store made now has its item note, in its menu's language
	m, err := a.CreateMerchant(ctx, app.NewMerchant{MerchantName: "T", BranchName: "T", Slug: uniq("s"),
		Owner: app.NewUser{Username: uniq("owner"), Password: "password1", DisplayName: "Owner"}})
	noErr(t, err)
	if n := itemNote(t, m.BranchID); n.Title != "备注" {
		t.Fatalf("a new store's note: %+v", n)
	}
}

func mustStorefront(t *testing.T, slug string) *app.Storefront {
	t.Helper()
	sf, err := testApp.Storefront(context.Background(), slug)
	noErr(t, err)
	return sf
}

func TestStarterTemplatesAndTranslation(t *testing.T) {
	need(t)
	s := newStore(t, false)
	ctx := context.Background()
	a := app.New(testApp.DB, "test-secret")
	a.Translator = &markTranslator{}
	st, err := a.StarterOptionTemplates(ctx, s.branchID)
	noErr(t, err)
	if len(st.Starters) != len(app.StarterTemplates) || st.Starters[1].Name != "甜度" || st.Starters[1].Added ||
		len(st.Sets) != len(app.StarterSets) {
		t.Fatalf("starters: %+v", st.Starters[1])
	}
	ids, err := a.AddStarterTemplates(ctx, s.branchID, []string{"sweetness", "ice", "toppings"}, "")
	noErr(t, err)
	again, err := a.AddStarterTemplates(ctx, s.branchID, []string{"sweetness"}, "")
	noErr(t, err)
	if len(ids) != 3 || len(again) != 0 {
		t.Fatalf("added %v, again %v", ids, again)
	}
	noErr(t, a.SetOptionTemplateItems(ctx, s.branchID, ids[0], []int64{s.tea}))
	noErr(t, a.SetOptionTemplateItems(ctx, s.branchID, ids[1], []int64{s.tea}))
	noErr(t, a.SetOptionTemplateItems(ctx, s.branchID, ids[2], []int64{s.tea}))
	noErr(t, a.TranslateMenu(ctx, s.branchID, false))
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	noErr(t, a.LocalizeStorefront(ctx, sf, "th"))
	tea := findItem(sf, s.tea)
	if tea.Notes[0].NameTr != "th:甜度" || tea.Notes[0].Tags[1].NameTr != "th:少糖" || tea.Notes[2].NameTr != "th:备注" ||
		tea.Notes[2].PlaceholderTr != "th:其他要求，如：分开装" {
		t.Fatalf("thai: %+v", tea.Notes)
	}
	var top *app.OptionGroup
	for i := range tea.Groups {
		if tea.Groups[i].TemplateID != nil {
			top = &tea.Groups[i]
		}
	}
	if top == nil || top.NameTr != "th:加料" || top.Options[0].NameTr != "th:珍珠" || top.Options[0].PriceDelta != 1500 || !top.Qty {
		t.Fatalf("toppings in Thai: %+v", top)
	}
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	noErr(t, a.LocalizeStorefront(ctx, sf, "en"))
	if tea := findItem(sf, s.tea); tea.Notes[1].Tags[2].NameTr != "No ice" {
		t.Fatalf("english: %+v", tea.Notes[1].Tags)
	}
	// an order in English keeps the tag's English beside the Chinese
	tag := tea.Notes[0].Tags[1].ID
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Lang: "en",
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, NoteTagIDs: []int64{tag}}}}, "")
	noErr(t, err)
	if x := q.Lines[0].NoteTags[0]; x.Name != "少糖" || x.NameTr != "Less sugar" || x.GroupTr != "Sweetness" {
		t.Fatalf("line tag: %+v", x)
	}
}

// The 选项模板 column of the menu sheet: names of the store's templates in
// order; an unknown name is a row error, "无" takes them off, a blank cell
// keeps them; the exported sheet lists them.
func TestTemplatesInMenuImport(t *testing.T) {
	need(t)
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	tpls, _ := s.milkTea(t)
	top, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "奶茶加料", Title: "加料",
		Priced: true, Items: []app.OptionItemInput{{Name: "珍珠", Price: 1500}}})
	noErr(t, err)
	head := []any{"分类 *", "菜名 *", "价格 *", "选项模板"}
	m := runImport(t, s.branchID, sheet(t, [][]any{head,
		{"C", "奶盖", 90, "甜度，奶茶加料"},
		{"C", "water", 30, "甜度, 没有这个"},
		{"C", "tea", 69, "无"},
		{"C", "chicken", 169, ""},
	}))
	if m.Status != "parsed" || m.ValidRows != 3 || m.Rows[1].Errors[0] != "template_unknown:没有这个" {
		t.Fatalf("parsed: %+v", m.Rows)
	}
	_, err = a.ApplyMenuImport(ctx, s.branchID, m.ID, app.Actor{Type: "staff"})
	noErr(t, err)
	items := itemsByName(t, s.branchID)
	if ids := items["奶盖"].TemplateIDs; len(ids) != 2 || ids[0] != tpls[0] || ids[1] != top {
		t.Fatalf("new item: %v", ids)
	}
	if g := items["奶盖"].Groups; len(g) != 1 || g[0].TemplateID == nil || g[0].Options[0].PriceDelta != 1500 {
		t.Fatalf("new item's topping group: %+v", g)
	}
	if len(items["tea"].TemplateIDs) != 0 || len(items["water"].TemplateIDs) != 0 {
		t.Fatalf("tea %v water %v", items["tea"].TemplateIDs, items["water"].TemplateIDs)
	}
	b, err := a.MenuTemplate(ctx, s.branchID, true)
	noErr(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(b))
	noErr(t, err)
	rows, err := f.GetRows("商品")
	noErr(t, err)
	found := false
	for _, r := range rows {
		if len(r) > 1 && r[1] == "奶盖" && r[len(r)-1] == "甜度，奶茶加料" {
			found = true
		}
	}
	if !found || rows[0][len(rows[0])-1] != "选项模板" {
		t.Fatalf("export: %v", rows)
	}
}

// S38 T-S1 (docs/OPTION_TEMPLATE_DESIGN.md §6.2): milk tea 120.00, a spec
// template "杯型" (大杯 +20.00), a topping template "加料" with several
// portions (珍珠 +15.00 × 2, 椰果 +15.00), free sweetness and ice, the item
// note on one cup. Tax 12% included, no service charge or packaging.
//
//	one cup 120.00 + 20.00 + 15.00 × 2 + 15.00 = 185.00; two lines (one with
//	the note) 185.00 + 185.00 = 370.00; tax 370.00 × 12/112 = 39.642 → 39.64,
//	19.82 / 19.82; payable 370.00
func TestPricingSampleS38_OptionTemplates(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", TaxRateBP: 1200, TaxInclusive: true,
		AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	tea, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "珍珠奶茶", Price: 12000, Published: true, PickupAvailable: true})
	noErr(t, err)
	size, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "杯型", Title: "杯型",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯"}, {Name: "大杯", Price: 2000}}})
	noErr(t, err)
	top, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "加料", Title: "加料",
		Priced: true, AllowQty: true, Items: []app.OptionItemInput{{Name: "珍珠", Price: 1500}, {Name: "椰果", Price: 1500}}})
	noErr(t, err)
	sweet, err := a.SaveOptionTemplate(ctx, s.branchID, 0, flavor("甜度", false, "少糖", "无糖"))
	noErr(t, err)
	ice, err := a.SaveOptionTemplate(ctx, s.branchID, 0, flavor("冰量", false, "少冰", "去冰"))
	noErr(t, err)
	order := []int64{size, sweet, ice, top}
	_, err = a.SaveItem(ctx, s.branchID, tea, app.ItemInput{CategoryID: cat, Name: "珍珠奶茶", Price: 12000, Published: true,
		PickupAvailable: true, TemplateIDs: &order})
	noErr(t, err)
	it := findItem(mustStorefront(t, s.slug), tea)
	if len(it.Groups) != 2 || it.Groups[0].Name != "杯型" || it.Groups[0].MinSelect != 1 || it.Groups[1].Name != "加料" ||
		len(it.Notes) != 3 || it.Notes[0].Name != "甜度" || it.Notes[0].Pos <= it.Groups[0].Pos || it.Notes[1].Pos >= it.Groups[1].Pos {
		t.Fatalf("the item's choices in the template order: %+v / %+v", it.Groups, it.Notes)
	}
	big, pearl, coco := it.Groups[0].Options[1].ID, it.Groups[1].Options[0].ID, it.Groups[1].Options[1].ID
	tags := map[string]int64{}
	for _, g := range it.Notes {
		for _, x := range g.Tags {
			tags[x.Name] = x.ID
		}
	}
	// the size must be chosen
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: tea, Qty: 1}}}, "")
	wantCode(t, err, "OPTIONS_INVALID")
	line := func(note string) app.QuoteLineInput {
		return app.QuoteLineInput{ItemID: tea, Qty: 1, OptionIDs: []int64{big, pearl, pearl, coco},
			NoteTagIDs: []int64{tags["少糖"], tags["去冰"]}, Note: note}
	}
	q := s.quote(t, "pickup", []app.QuoteLineInput{line("珍珠分开装"), line("")})
	if len(q.Lines) != 2 || q.Lines[0].UnitPrice != 18500 || q.Lines[1].UnitPrice != 18500 || q.Totals.Subtotal != 37000 ||
		q.Totals.TaxAmount != 3964 || q.Totals.Total != 37000 {
		t.Fatalf("T-S1 lines %+v totals %+v", q.Lines, q.Totals)
	}
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000003", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != 37000 || o.Totals.TaxAmount != 3964 || o.Items[0].Note != "珍珠分开装" || len(o.Items[0].NoteTags) != 2 {
		t.Fatalf("T-S1 order %+v items %+v", o.Totals, o.Items)
	}
	var taxes []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(tax_share ORDER BY id) FROM order_items WHERE order_id=$1`, o.ID).Scan(&taxes))
	if len(taxes) != 2 || taxes[0] != 1982 || taxes[1] != 1982 {
		t.Fatalf("T-S1 tax per line %v", taxes)
	}
	checked(t, "T-S1 two cups, one with the note", o.ID)
	// changing the template later changes neither the order nor its money (T4)
	_, err = a.SaveOptionTemplate(ctx, s.branchID, top, app.OptionTemplateInput{Name: "加料", Title: "加料", Priced: true, AllowQty: true,
		Items: []app.OptionItemInput{{ID: tplItems(t, s.branchID, top)["珍珠"], Name: "珍珠", Price: 2000}}})
	noErr(t, err)
	o2, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o2.Totals.Total != 37000 || o2.Items[0].UnitPrice != 18500 {
		t.Fatalf("the order changed with the template: %+v", o2.Totals)
	}
	checked(t, "T-S1 after the template changed", o.ID)
}
