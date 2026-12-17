package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Option templates, 第二批 (docs/OPTION_TEMPLATE_DESIGN.md §8): a price set
// on one item (T3), choices hidden on an item, choices picked to start with,
// minutes, notes for the whole order and the industries' examples.

func groupOf(it *app.Item, name string) *app.OptionGroup {
	for i := range it.Groups {
		if it.Groups[i].Name == name {
			return &it.Groups[i]
		}
	}
	return nil
}

func optionOf(g *app.OptionGroup, name string) *app.Option {
	if g == nil {
		return nil
	}
	for i := range g.Options {
		if g.Options[i].Name == name {
			return &g.Options[i]
		}
	}
	return nil
}

// TestPricingSampleS39_ItemPrice is T-S2 (PRICING_CHECK.md S39): cheese foam
// tea sets its own large at +30.00, milk tea follows the template's +20.00,
// then 300 off 30.
func TestPricingSampleS39_ItemPrice(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", TaxRateBP: 1200, TaxInclusive: true,
		AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	size, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "杯型", Title: "杯型",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯", Preset: true}, {Name: "大杯", Price: 2000}}})
	noErr(t, err)
	x := tplItems(t, s.branchID, size)
	tpl := []int64{size}
	item := func(id int64, name string, price int64, over *[]app.OptionOverride) int64 {
		t.Helper()
		id, err := a.SaveItem(ctx, s.branchID, id, app.ItemInput{CategoryID: cat, Name: name, Price: price, Published: true,
			PickupAvailable: true, TemplateIDs: &tpl, TemplateOverrides: over})
		noErr(t, err)
		return id
	}
	p3000 := int64(3000)
	cheese := item(0, "芝士奶盖", 15000, &[]app.OptionOverride{{TemplateItemID: x["大杯"], Price: &p3000}})
	milk := item(0, "珍珠奶茶", 12000, nil)

	sf := mustStorefront(t, s.slug)
	cg, mg := groupOf(findItem(sf, cheese), "杯型"), groupOf(findItem(sf, milk), "杯型")
	if cg == nil || mg == nil || cg.TemplatePurpose != app.PurposeSpec || mg.TemplatePurpose != app.PurposeSpec {
		t.Fatalf("cup size template purpose: cheese %+v milk %+v", cg, mg)
	}
	if cb, mb, mm := optionOf(cg, "大杯"), optionOf(mg, "大杯"), optionOf(mg, "中杯"); cb == nil || mb == nil || mm == nil ||
		cb.PriceDelta != 3000 || !cb.PriceCustom || mb.PriceDelta != 2000 || mb.PriceCustom || !mm.Preset || mm.PriceDelta != 0 {
		t.Fatalf("cheese %+v milk %+v", cg, mg)
	}
	s.promo(t, app.PromotionInput{Kind: "amount_off", Threshold: 30000, Value: 3000})
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: cheese, Qty: 1, OptionIDs: []int64{optionOf(cg, "大杯").ID}},
		{ItemID: milk, Qty: 1, OptionIDs: []int64{optionOf(mg, "中杯").ID}}})
	if q.Lines[0].UnitPrice != 18000 || q.Lines[1].UnitPrice != 12000 || q.Totals.Subtotal != 30000 || q.Totals.Discount != 3000 ||
		q.Totals.TaxAmount != 2893 || q.Totals.Total != 27000 {
		t.Fatalf("T-S2 lines %+v totals %+v", q.Lines, q.Totals)
	}
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	var discs, taxes []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(discount_share ORDER BY id), array_agg(tax_share ORDER BY id) FROM order_items
		WHERE order_id=$1`, o.ID).Scan(&discs, &taxes))
	if o.Totals.Total != 27000 || !slices.Equal(discs, []int64{1800, 1200}) || !slices.Equal(taxes, []int64{1736, 1157}) {
		t.Fatalf("T-S2 order %+v discounts %v taxes %v", o.Totals, discs, taxes)
	}
	checked(t, "T-S2 cheese foam large at its own price, 300 off 30", o.ID)

	// the template's large goes to +25.00: the milk tea follows, the cheese
	// foam keeps +30.00 (T3), the order keeps its prices (T4)
	_, err = a.SaveOptionTemplate(ctx, s.branchID, size, app.OptionTemplateInput{Name: "杯型", Title: "杯型", Priced: true,
		MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{ID: x["中杯"], Name: "中杯", Preset: true},
			{ID: x["大杯"], Name: "大杯", Price: 2500}}})
	noErr(t, err)
	sf = mustStorefront(t, s.slug)
	if c, m := optionOf(groupOf(findItem(sf, cheese), "杯型"), "大杯"), optionOf(groupOf(findItem(sf, milk), "杯型"), "大杯"); c.PriceDelta != 3000 ||
		m.PriceDelta != 2500 {
		t.Fatalf("after the template changed: cheese %d milk %d", c.PriceDelta, m.PriceDelta)
	}
	o2, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o2.Totals.Total != 27000 || o2.Items[0].UnitPrice != 18000 {
		t.Fatalf("the order changed with the template: %+v", o2.Totals)
	}
	checked(t, "T-S2 after the template changed", o.ID)

	// back to the template's price; then the medium left off the cheese foam
	item(cheese, "芝士奶盖", 15000, &[]app.OptionOverride{})
	c := findItem(mustStorefront(t, s.slug), cheese)
	if b := optionOf(groupOf(c, "杯型"), "大杯"); b.PriceDelta != 2500 || b.PriceCustom {
		t.Fatalf("back to the template: %+v", b)
	}
	item(cheese, "芝士奶盖", 15000, &[]app.OptionOverride{{TemplateItemID: x["中杯"], Hidden: true}})
	c = findItem(mustStorefront(t, s.slug), cheese)
	if g := groupOf(c, "杯型"); len(g.Options) != 1 || g.Options[0].Name != "大杯" || g.MinSelect != 1 {
		t.Fatalf("medium hidden: %+v", g)
	}
	full, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	seen := false
	for _, ct := range full.Categories {
		for _, it := range ct.Items {
			if it.ID == cheese {
				seen = len(it.TemplateOverrides) == 1 && it.TemplateOverrides[0].Hidden
			}
		}
	}
	if !seen {
		t.Fatal("the back office does not see what the item changed")
	}
	// a choice must be picked: both sizes cannot be left off
	_, err = a.SaveItem(ctx, s.branchID, cheese, app.ItemInput{CategoryID: cat, Name: "芝士奶盖", Price: 15000, Published: true,
		PickupAvailable: true, TemplateOverrides: &[]app.OptionOverride{{TemplateItemID: x["中杯"], Hidden: true},
			{TemplateItemID: x["大杯"], Hidden: true}}})
	wantCode(t, err, "TEMPLATE_TOO_FEW")
	// only choices of the item's own priced templates
	free, err := a.SaveOptionTemplate(ctx, s.branchID, 0, flavor("甜度", false, "少糖"))
	noErr(t, err)
	_, err = a.SaveItem(ctx, s.branchID, cheese, app.ItemInput{CategoryID: cat, Name: "芝士奶盖", Price: 15000, Published: true,
		PickupAvailable: true, TemplateOverrides: &[]app.OptionOverride{{TemplateItemID: tplItems(t, s.branchID, free)["少糖"], Price: &p3000}}})
	if err == nil {
		t.Fatal("a free template's choice took a price on an item")
	}
}

func TestOrderNotesForTheWholeOrder(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	note, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeOrderNote, Name: "整单备注",
		Title: "备注", Modes: []string{"delivery", "pickup", "dine_in", "pickup"},
		Items: []app.OptionItemInput{{Name: "不要吸管"}, {Name: "不要袋子"}}})
	noErr(t, err)
	cutlery, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeOrderNote, Name: "餐具",
		Title: "餐具", MaxSelect: 1, Modes: []string{"manual"}, Items: []app.OptionItemInput{{Name: "不要餐具"}, {Name: "2 份"}}})
	noErr(t, err)
	n, c := tplItems(t, s.branchID, note), tplItems(t, s.branchID, cutlery)
	// a note for the whole order is never required and never costs
	_, err = a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeOrderNote, Name: "x", Title: "x",
		MinSelect: 1, Items: []app.OptionItemInput{{Name: "a"}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeOrderNote, Name: "y", Title: "y",
		Priced: true, Items: []app.OptionItemInput{{Name: "a", Price: 100}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeOrderNote, Name: "z", Title: "z",
		Modes: []string{"spaceship"}, Items: []app.OptionItemInput{{Name: "a"}}})
	wantCode(t, err, "VALIDATION")

	sf := mustStorefront(t, s.slug)
	if len(sf.OrderNotes) != 2 || sf.OrderNotes[0].Name != "备注" || !slices.Equal(sf.OrderNotes[0].Modes, []string{"delivery", "pickup", "dine_in"}) ||
		len(sf.OrderNotes[0].Tags) != 2 || sf.OrderNotes[1].Name != "餐具" || sf.OrderNotes[1].Multi {
		t.Fatalf("the store's notes for the whole order: %+v", sf.OrderNotes)
	}

	// checkout: tags of notes offered there, as many as allowed; never money (T2)
	lines := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}
	place := func(ids []int64) (*app.Order, error) {
		q := s.quote(t, "pickup", lines)
		p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
			Note: "放门口", NoteTagIDs: ids})
		if err != nil {
			return nil, err
		}
		return a.OrderByToken(ctx, p.AccessToken)
	}
	_, err = place([]int64{c["2 份"]})
	wantCode(t, err, "NOTE_TAGS_INVALID")
	_, err = place([]int64{s.tea})
	wantCode(t, err, "NOTE_TAGS_INVALID")
	o, err := place([]int64{n["不要袋子"], n["不要吸管"]})
	noErr(t, err)
	if len(o.NoteTags) != 2 || o.NoteTags[0].Name != "不要吸管" || o.NoteTags[0].Group != "备注" || o.Note != "放门口" ||
		o.Totals.Subtotal != 6900 {
		t.Fatalf("order notes %+v note %q totals %+v", o.NoteTags, o.Note, o.Totals)
	}
	checked(t, "order notes at checkout cost nothing", o.ID)
	plain, err := place(nil)
	noErr(t, err)
	// the same order without them costs the same (T2)
	if len(plain.NoteTags) != 0 || plain.Totals != o.Totals {
		t.Fatalf("without notes: %+v %+v", plain.NoteTags, plain.Totals)
	}

	// orders staff take: the notes offered there, one cutlery choice only
	staffOrder := func(ids []int64) (*app.StaffOrder, error) {
		return a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{Member: app.MemberInput{Phone: "+639170000002",
			Source: "wechat"}, ServiceType: "pickup", Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}, NoteTagIDs: ids})
	}
	_, err = staffOrder([]int64{c["不要餐具"], c["2 份"]})
	wantCode(t, err, "NOTE_TAGS_INVALID")
	_, err = staffOrder([]int64{n["不要吸管"]})
	wantCode(t, err, "NOTE_TAGS_INVALID")
	so, err := staffOrder([]int64{c["2 份"]})
	noErr(t, err)
	if len(so.Order.NoteTags) != 1 || so.Order.NoteTags[0].Name != "2 份" || so.Order.NoteTags[0].Group != "餐具" {
		t.Fatalf("staff order notes %+v", so.Order.NoteTags)
	}
	checked(t, "order notes on an order staff took", so.Order.ID)

	// at a table: the guest's rounds add their picks once; staff rounds keep
	// their own round notes
	tbl, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "N1", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	round := func(source string, ids []int64) *app.Bill {
		in := batch(app.QuoteLineInput{ItemID: s.water, Qty: 1})
		in.NoteTagIDs = ids
		b, err := a.AddBatch(ctx, bill.SessionID, source, uniq("k"), in, s.staff)
		noErr(t, err)
		return b
	}
	round("qr", []int64{n["不要吸管"]})
	round("qr", []int64{n["不要吸管"], n["不要袋子"]})
	b := round("staff", []int64{c["2 份"]})
	if tags := b.Order.NoteTags; len(tags) != 2 || tags[0].Name != "不要吸管" || tags[1].Name != "不要袋子" {
		t.Fatalf("table notes %+v", tags)
	}
	checked(t, "order notes at a table", b.Order.ID)
	in := batch(app.QuoteLineInput{ItemID: s.water, Qty: 1})
	in.NoteTagIDs = []int64{c["2 份"]}
	_, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"), in, s.staff)
	wantCode(t, err, "NOTE_TAGS_INVALID")
}

func TestTimedChoicesAndPresets(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	dur, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "时长", Title: "时长",
		Priced: true, Timed: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "60 分钟", Preset: true},
			{Name: "90 分钟", Price: 30000, ExtraMin: 30}}})
	noErr(t, err)
	// minutes only for sizes and extras; picked to start with only on priced
	// templates and no more than may be picked
	fl := flavor("力度", false, "轻", "重")
	fl.Timed, fl.Items[0].ExtraMin, fl.Items[0].Preset = true, 15, true
	pressure, err := a.SaveOptionTemplate(ctx, s.branchID, 0, fl)
	noErr(t, err)
	_, err = a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "x", Title: "x",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "a", Preset: true}, {Name: "b", Preset: true}}})
	wantCode(t, err, "TEMPLATE_PRESETS")
	_, err = a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "y", Title: "y",
		Priced: true, Timed: true, Items: []app.OptionItemInput{{Name: "a", ExtraMin: 601}}})
	wantCode(t, err, "VALIDATION")
	l, err := a.OptionTemplates(ctx, s.branchID)
	noErr(t, err)
	for _, x := range l {
		if x.ID == pressure && (x.Timed || x.Items[0].ExtraMin != 0 || x.Items[0].Preset) {
			t.Fatalf("a flavour kept minutes or a preset: %+v", x)
		}
		if x.ID == dur && (!x.Timed || x.Items[1].ExtraMin != 30 || !x.Items[0].Preset) {
			t.Fatalf("duration: %+v", x)
		}
	}
	tpl := []int64{dur, pressure}
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	massage, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "全身按摩", Price: 60000, Published: true,
		PickupAvailable: true, TemplateIDs: &tpl})
	noErr(t, err)
	g := groupOf(findItem(mustStorefront(t, s.slug), massage), "时长")
	if o60, o90 := optionOf(g, "60 分钟"), optionOf(g, "90 分钟"); !o60.Preset || o60.ExtraMin != 0 || o90.ExtraMin != 30 || o90.PriceDelta != 30000 {
		t.Fatalf("the item's duration: %+v", g)
	}
	// minutes are not money: 600.00 + 300.00
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: massage, Qty: 1, OptionIDs: []int64{optionOf(g, "90 分钟").ID}}})
	if q.Lines[0].UnitPrice != 90000 {
		t.Fatalf("90 minutes cost %d", q.Lines[0].UnitPrice)
	}
}

func TestIndustryExamples(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	st, err := a.StarterOptionTemplates(ctx, s.branchID)
	noErr(t, err)
	i := slices.IndexFunc(st.Sets, func(x app.StarterSet) bool { return x.Key == "massage" })
	if i < 0 || st.Sets[i].NoteTitle != "给技师的话" || len(st.Sets[i].NoteTags) != 3 {
		t.Fatalf("industries: %+v", st.Sets)
	}
	ids, err := a.AddStarterTemplates(ctx, s.branchID, st.Sets[i].Templates, "massage")
	noErr(t, err)
	again, err := a.AddStarterTemplates(ctx, s.branchID, st.Sets[i].Templates, "massage")
	noErr(t, err)
	if len(ids) != 5 || len(again) != 0 {
		t.Fatalf("added %v, again %v", ids, again)
	}
	_, err = a.AddStarterTemplates(ctx, s.branchID, []string{"nope"}, "")
	wantCode(t, err, "VALIDATION")
	l, err := a.OptionTemplates(ctx, s.branchID)
	noErr(t, err)
	byName := map[string]app.OptionTemplate{}
	for _, x := range l {
		byName[x.Name] = x
	}
	note := itemNote(t, s.branchID)
	if d := byName["时长"]; !d.Timed || d.MinSelect != 1 || !d.Items[0].Preset || d.Items[2].ExtraMin != 60 ||
		byName["按摩加项"].Title != "加项" || !byName["按摩加项"].AllowQty || !slices.Equal(byName["到店备注"].Modes, []string{"manual", "booking"}) ||
		note.Title != "给技师的话" || len(note.Items) != 3 || note.Items[1].Name != "怕痒" {
		t.Fatalf("massage examples: %+v / note %+v", byName, note)
	}

	// a store opened as a tea shop comes with its examples
	out := signup(t, signupInput(signupPhone()))
	l, err = a.OptionTemplates(ctx, out.BranchID)
	noErr(t, err)
	names := []string{}
	for _, x := range l {
		names = append(names, x.Name)
	}
	if len(l) != 6 || l[0].Purpose != app.PurposeItemNote || len(l[0].Items) != 3 || l[0].Items[0].Name != "Name on the cup" ||
		!slices.Contains(names, "Cup size") || !slices.Contains(names, "Order notes") {
		t.Fatalf("a new tea shop's templates: %v / %+v", names, l[0])
	}
}
