package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// LS-S5 (rule LS9; review 21f1e0c B09+B10+B11+B12a-3): a store saving its
// own price of a head office good keeps the good's own price of a choice
// that was handed down, whatever the head office's draft says since.
//
//	the head office: 奶茶 120.00, template 加料: 珍珠 3.00, 椰果 2.00; on 奶茶
//	珍珠 is 5.00; handed down. The store sells 奶茶 at its own 125.00.
//	The head office takes the 5.00 out of its draft and hands nothing down.
//	The store makes its price 126.00: 珍珠 is still + 5.00:
//	  奶茶 + 珍珠 = 126.00 + 5.00 = 131.00 (before: + 3.00, 129.00)
func TestPricingSampleLSS5_StorePriceKeepsHandedDownChoice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3 := c.branchID
	add, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "加料", Title: "加料", Priced: true,
		Items: []app.OptionItemInput{{Name: "珍珠", Price: 300}, {Name: "椰果", Price: 200}}})
	noErr(t, err)
	tpls, err := a.HQOptionTemplates(ctx, boss)
	noErr(t, err)
	var pearlHQ int64
	for _, x := range tpls {
		if x.ID == add {
			for _, y := range x.Items {
				if y.Name == "珍珠" {
					pearlHQ = y.ID
				}
			}
		}
	}
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "奶茶"})
	noErr(t, err)
	p500 := int64(500)
	milk := app.HQItemInput{CategoryID: cat, Name: "奶茶", Price: 12000, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: app.HQItemScope{Stores: []int64{t3}}, Templates: []int64{add}, PriceRule: "free",
		OptionPrices: []app.OptionOverride{{TemplateItemID: pearlHQ, Price: &p500}}}
	milkID, err := a.HQSaveItem(ctx, boss, c.boss, 0, milk)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	m := hqCopy(t, t3, milkID)
	pearl, coco := hqOpt(m.HQ, "珍珠").ChoiceID, hqOpt(m.HQ, "椰果").ChoiceID
	// what the store's page sends: its price of the good, every choice, none typed
	save := func(price int64) {
		t.Helper()
		_, err := a.SetLocalPrice(ctx, t3, m.ID, app.LocalPriceInput{Price: &price,
			Options: &[]app.LocalOptionPrice{{ChoiceID: pearl}, {ChoiceID: coco}}}, c.staff)
		noErr(t, err)
	}
	delta := func(step string, want int64) {
		t.Helper()
		if o := optionOf(groupOf(hqCopy(t, t3, milkID), "加料"), "珍珠"); o == nil || o.PriceDelta != want {
			t.Fatalf("%s: 珍珠 %+v; hand-worked + %d", step, o, want)
		}
		hqClean(t)
	}
	delta("handed down", 500)
	save(12500)
	delta("the store's own 125.00", 500)
	// the head office's draft drops the good's own price of 珍珠; nothing is handed down
	milk.OptionPrices = nil
	_, err = a.HQSaveItem(ctx, boss, c.boss, milkID, milk)
	noErr(t, err)
	save(12600)
	delta("the store's own 126.00, the draft changed", 500)
	_, err = a.SaveSettings(ctx, t3, app.SettingsInput{Name: "T3", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	pearlOpt := optionOf(groupOf(hqCopy(t, t3, milkID), "加料"), "珍珠")
	o := c.place(t, "pickup", []app.QuoteLineInput{{ItemID: m.ID, Qty: 1, OptionIDs: []int64{pearlOpt.ID}}})
	if o.Totals.Subtotal != 13100 || o.Totals.Total != 13100 {
		t.Fatalf("奶茶 + 珍珠: %+v; hand-worked 126.00 + 5.00 = 131.00", o.Totals)
	}
	checked(t, "LS-S5 奶茶 + 珍珠 at the store's price", o.ID)
	// handed down now, 珍珠 is the template's 3.00: 126.00 + 3.00 = 129.00
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	delta("handed down again", 300)
	pearlOpt = optionOf(groupOf(hqCopy(t, t3, milkID), "加料"), "珍珠")
	o = c.place(t, "pickup", []app.QuoteLineInput{{ItemID: m.ID, Qty: 1, OptionIDs: []int64{pearlOpt.ID}}})
	if o.Totals.Total != 12900 {
		t.Fatalf("奶茶 + 珍珠 after the hand-down: %+v; hand-worked 126.00 + 3.00 = 129.00", o.Totals)
	}
	checked(t, "LS-S5 after the hand-down", o.ID)
}

// Review 21f1e0c B09+B10+B11+B12a-5: a parcel store opened with the
// settings copied has the extras of the store copied from; one offered on
// some lines only comes switched off (the lines are not copied), so that it
// is not charged on every line of the new store.
func TestReviewR11OpenStoreExtrasOfSomeLines(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, c.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO parcel_extras (branch_id, name, name_en, price, per, active, sort, line_ids) VALUES
		($1, '冷链', 'Cold chain', 1000, 'order', true, 0, '{424242}'), ($1, '木架', 'Crate', 5000, 'box', true, 1, '{}')`, c.branchID)
	noErr(t, err)
	place := app.SignupPlace{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Makati", Address: "1 Ayala Ave"}
	out, err := a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: uniq("新店"), Modes: []string{"pickup", "parcel"}, Place: place, From: c.branchID,
		Copy: app.HQCopy{Settings: true}})
	noErr(t, err)
	rows, err := a.DB.Query(ctx, `SELECT name, price, active, cardinality(line_ids) FROM parcel_extras WHERE branch_id=$1 ORDER BY sort, id`,
		out.BranchID)
	noErr(t, err)
	defer rows.Close()
	type extra struct {
		name   string
		price  int64
		active bool
		lines  int
	}
	var got []extra
	for rows.Next() {
		var e extra
		noErr(t, rows.Scan(&e.name, &e.price, &e.active, &e.lines))
		got = append(got, e)
	}
	noErr(t, rows.Err())
	want := []extra{{"冷链", 1000, false, 0}, {"木架", 5000, true, 0}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("the new store's extras: %+v; want 冷链 10.00 switched off (its line is the other store's), 木架 50.00 on", got)
	}
}
