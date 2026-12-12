package app_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/brianabc121/waimai/internal/app"
)

func runHQImport(t *testing.T, s *app.HQScope, by *app.User, file []byte) *app.MenuImport {
	t.Helper()
	ctx := context.Background()
	id, err := testApp.HQCreateMenuImport(ctx, s, by, "hq.xlsx", file)
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	m, err := testApp.HQGetMenuImport(ctx, s, id)
	noErr(t, err)
	if m.Status != "parsed" {
		t.Fatalf("parsed: %+v", m)
	}
	return m
}

// hqByName is the head office's goods by name.
func hqByName(t *testing.T, s *app.HQScope) (map[string]app.HQItem, *app.HQItemsView) {
	t.Helper()
	v, err := testApp.HQItems(context.Background(), s)
	noErr(t, err)
	out := map[string]app.HQItem{}
	for _, it := range v.Items {
		out[it.Name] = it
	}
	return out, v
}

// sheetRows reads a sheet's 商品 rows by the 商品名 column.
func sheetRows(t *testing.T, file []byte) (head []string, rows map[string][]string, all [][]string) {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(file))
	noErr(t, err)
	defer f.Close()
	all, err = f.GetRows("商品")
	noErr(t, err)
	head, rows = all[0], map[string][]string{}
	for _, r := range all[1:] {
		for len(r) < len(head) {
			r = append(r, "")
		}
		rows[r[1]] = r
	}
	return head, rows, all
}

func errorsByLine(m *app.MenuImport) map[int]string {
	out := map[int]string{}
	for _, r := range m.Rows {
		if len(r.Errors) > 0 {
			out[r.Line] = strings.Join(r.Errors, ",")
		}
	}
	return out
}

// TestHQImport is LS-S1d of docs/PRICING_CHECK.md §4 on a real database: the
// head office's goods by Excel (§7.1): a sheet with the head office's
// columns (编号, 适用门店, 门店改价, 必卖, 不参加价格方案) and a store's (上架,
// 工作台, skipped), its rows checked before anything is written, the goods
// written and nothing at the stores before the hand-down, the stores' prices
// after it hand-worked, the export with each store's price, the export
// imported back changing nothing, a change by code (renamed, new price) whose
// hand-down keeps a store's own price within the new range, a code that is
// another good's; and a store's own import pages never see the head office's.
// Every order is checked (LS7).
func TestHQImport(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3, second := c.branchID, c.b2
	for b, name := range map[int64]string{t3: uniq("T3 店"), second: uniq("Second 店")} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: name, AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
			OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	var t3Name, secondName string
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT name FROM branches WHERE id=$1), (SELECT name FROM branches WHERE id=$2)`, t3, second).
		Scan(&t3Name, &secondName))
	airportName := uniq("机场店")
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: airportName, Branches: []int64{t3}})
	noErr(t, err)
	south, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("宿务区"), Branches: []int64{second}})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: south, PctBP: -500, RoundTo: 500})
	noErr(t, err)
	on := true
	size, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "spec", Name: "杯型", Title: "杯型", Priced: true,
		MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯", Active: &on}, {Name: "大杯", Price: 500}}})
	noErr(t, err)

	// the sheet: three goods, and six rows with something wrong
	head := []any{"分类 *", "商品名 *", "总部价（PHP） *", "编号", "规格", "选项模板", "适用门店", "门店改价", "必卖", "不参加价格方案", "各店价格", "上架", "工作台"}
	file := sheet(t, [][]any{head,
		{"招牌", "小炒黄牛肉", 380, "a02", "加料[多选]：加蛋+10", "", "全部门店", "±10%", "是", "否", "随便写", "否", "不存在的台"},
		{"主食", "米饭", 25, "D01", "", "", airportName + "，" + secondName, "不能改", "否", "是", "", "", ""},
		{"饮品", "酸梅汤", 80, "", "", "杯型", "", "随便改", "", "", "", "", ""},
		{"饮品", "柠檬茶", 60, "", "", "", "", "abc", "", "", "", "", ""},
		{"饮品", "冬瓜茶", 60, "", "", "", "火星店", "", "", "", "", "", ""},
		{"招牌", "剁椒鱼头", 680, "A02", "", "", "", "", "", "", "", "", ""},
		{"招牌", "口味鸭", 450, "A 9", "", "", "", "", "", "", "", "", ""},
		{"招牌", "酸菜鱼", 560, "", "", "", "", "", "也许", "", "", "", ""},
		{"饮品", "奶茶", 30, "", "", "没有的模板", "", "", "", "", "", "", ""},
	})
	m := runHQImport(t, boss, c.boss, file)
	errs := errorsByLine(m)
	if m.TotalRows != 9 || m.ValidRows != 3 || errs[5] != "price_rule_invalid" || errs[6] != "scope_unknown:火星店" ||
		errs[7] != "duplicate_of_line:2" || errs[8] != "code_invalid" || errs[9] != "yes_no_invalid" || errs[10] != "template_unknown:没有的模板" {
		t.Fatalf("the rows checked: %+v %v", m, errs)
	}
	if r := m.Rows[0]; r.Action != "create" || !r.NewCategory || r.Code != "A02" || !r.ScopeAll || r.PriceRule != "range" || r.RangeBP != 1000 ||
		r.MustSell == nil || !*r.MustSell || r.Published != nil || r.Station != "" {
		t.Fatalf("小炒黄牛肉 previewed: %+v", r)
	}
	if r := m.Rows[1]; r.Action != "create" || !slices.Equal(r.Scope, []string{airportName, secondName}) || r.PriceRule != "locked" {
		t.Fatalf("米饭 previewed: %+v", r)
	}
	// a store's own pages never see the head office's import (it is kept with T3, its first store)
	_, err = a.GetMenuImport(ctx, t3, m.ID)
	wantCode(t, err, "NOT_FOUND")
	list, err := a.ListMenuImports(ctx, t3)
	noErr(t, err)
	hist, err := a.ImportHistory(ctx, app.StoreImports(t3))
	noErr(t, err)
	for _, x := range list {
		if x.ID == m.ID {
			t.Fatal("not on T3's import list")
		}
	}
	for _, x := range hist {
		if x.ID == m.ID {
			t.Fatal("not in T3's import history")
		}
	}
	// an area manager does not change the head office's goods
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, second, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{south}})
	noErr(t, err)
	_, err = a.HQListMenuImports(ctx, c.scope(t, c.login(t, areaName)))
	wantCode(t, err, "FORBIDDEN")

	m, err = a.HQApplyMenuImport(ctx, boss, c.boss, m.ID)
	noErr(t, err)
	if m.Status != "applied" || m.CreatedCount != 3 || m.UpdatedCount != 0 {
		t.Fatalf("applied: %+v", m)
	}
	_, err = a.HQApplyMenuImport(ctx, boss, c.boss, m.ID)
	wantCode(t, err, "INVALID_STATE")
	goods, v := hqByName(t, boss)
	beef, rice, plum := goods["小炒黄牛肉"], goods["米饭"], goods["酸梅汤"]
	if beef.Code != "A02" || beef.Price != 38000 || !beef.Scope.All || beef.PriceRule != "range" || beef.RangeBP != 1000 || !beef.MustSell ||
		beef.NoPlan || len(beef.Groups) != 1 || beef.Groups[0].MaxSelect != 1 || beef.Groups[0].Options[0].PriceDelta != 1000 {
		t.Fatalf("小炒黄牛肉: %+v", beef.HQItemInput)
	}
	if rice.Scope.All || !slices.Equal(rice.Scope.Groups, []int64{airport}) || !slices.Equal(rice.Scope.Stores, []int64{second}) ||
		rice.PriceRule != "locked" || !rice.NoPlan || rice.MustSell {
		t.Fatalf("米饭: %+v", rice.HQItemInput)
	}
	if !slices.Equal(plum.Templates, []int64{size}) || plum.PriceRule != "free" || !plum.Scope.All {
		t.Fatalf("酸梅汤: %+v", plum.HQItemInput)
	}
	if len(v.Categories) != 3 || v.Pending != 3 {
		t.Fatalf("three new categories, three goods waiting: %+v", v)
	}
	if hqCopy(t, t3, beef.ID) != nil || hqCopy(t, second, rice.ID) != nil {
		t.Fatal("nothing reaches a store before the hand-down")
	}

	// the hand-down, hand-worked: T3 440.00, 25.00, 95.00; Second 365.00, 25.00, 80.00
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)
	want := map[[2]int64]int64{{t3, beef.ID}: 44000, {t3, rice.ID}: 2500, {t3, plum.ID}: 9500,
		{second, beef.ID}: 36500, {second, rice.ID}: 2500, {second, plum.ID}: 8000}
	for k, p := range want {
		if x := hqCopy(t, k[0], k[1]); x == nil || x.Price != p {
			t.Fatalf("store %d good %d: want %d, got %+v", k[0], k[1], p, x)
		}
	}
	beefT3, riceT3 := hqCopy(t, t3, beef.ID), hqCopy(t, t3, rice.ID)
	q, err := a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: beefT3.ID, Qty: 1},
		{ItemID: riceT3.ID, Qty: 2}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Total != 49000 {
		t.Fatalf("440.00 + 2 × 25.00 = 490.00: %+v", q.Totals)
	}
	placed, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
	noErr(t, err)
	checked(t, "LS-S1d 导入的商品下单", placed.OrderID)
	firstOrder := placed.OrderID

	// T3 sells 小炒黄牛肉 at its own 470.00 (within 396.00–484.00); the export says so
	p470 := int64(47000)
	_, err = a.SetLocalPrice(ctx, t3, beefT3.ID, app.LocalPriceInput{Price: &p470}, c.staff)
	noErr(t, err)
	out, err := a.HQMenuTemplate(ctx, boss, true)
	noErr(t, err)
	cols, rows, _ := sheetRows(t, out)
	at := func(r []string, name string) string {
		i := slices.IndexFunc(cols, func(h string) bool { return strings.HasPrefix(h, name) })
		if i < 0 {
			t.Fatalf("no column %s in %v", name, cols)
		}
		return r[i]
	}
	if r := rows["小炒黄牛肉"]; at(r, "编号") != "A02" || at(r, "总部价") != "380" || at(r, "适用门店") != "全部门店" || at(r, "门店改价") != "±10%" ||
		at(r, "必卖") != "是" || at(r, "规格") != "加料[可选]：加蛋+10" || at(r, "各店价格") != t3Name+" 470（本店价）；"+secondName+" 365" {
		t.Fatalf("小炒黄牛肉 exported: %v", r)
	}
	if r := rows["米饭"]; at(r, "适用门店") != airportName+"，"+secondName || at(r, "门店改价") != "不能改" || at(r, "不参加价格方案") != "是" ||
		at(r, "各店价格") != t3Name+" 25；"+secondName+" 25" {
		t.Fatalf("米饭 exported: %v", r)
	}
	if r := rows["酸梅汤"]; at(r, "选项模板") != "杯型" || at(r, "门店改价") != "随便改" || at(r, "各店价格") != t3Name+" 95；"+secondName+" 80" {
		t.Fatalf("酸梅汤 exported: %v", r)
	}
	// imported back as it is: every row is one of the goods, nothing changes, nothing waits
	m = runHQImport(t, boss, c.boss, out)
	if m.ValidRows != 3 || m.Rows[0].Action != "update" || *m.Rows[0].OldPrice != 38000 {
		t.Fatalf("the export imported back: %+v", m)
	}
	m, err = a.HQApplyMenuImport(ctx, boss, c.boss, m.ID)
	noErr(t, err)
	if m.UpdatedCount != 0 || m.CreatedCount != 0 {
		t.Fatalf("nothing changed: %+v", m)
	}
	if _, v = hqByName(t, boss); v.Pending != 0 {
		t.Fatalf("nothing waits for a hand-down: %d", v.Pending)
	}

	// by code: 小炒黄牛肉 renamed at 400.00, 酸梅汤 ±5%; a code that is another good's than the name's
	m = runHQImport(t, boss, c.boss, sheet(t, [][]any{{"分类", "商品名", "总部价", "编号", "门店改价"},
		{"招牌", "小炒黄牛肉（新）", 400, "A02", ""},
		{"饮品", "酸梅汤", 80, "", "±5%"},
		{"饮品", "酸梅汤", 80, "D01", ""},
	}))
	if errs := errorsByLine(m); m.ValidRows != 2 || m.Rows[0].Action != "update" || errs[4] != "duplicate_of_line:3" {
		t.Fatalf("by code: %+v %v", m.Rows, errs)
	}
	m = runHQImport(t, boss, c.boss, sheet(t, [][]any{{"分类", "商品名", "总部价", "编号"}, {"饮品", "酸梅汤", 80, "D01"}}))
	if errs := errorsByLine(m); errs[2] != "code_conflict" {
		t.Fatalf("D01 is 米饭's: %v", errs)
	}
	m = runHQImport(t, boss, c.boss, sheet(t, [][]any{{"分类", "商品名", "总部价", "编号", "门店改价"},
		{"招牌", "小炒黄牛肉（新）", 400, "A02", ""},
		{"饮品", "酸梅汤", 80, "", "±5%"},
	}))
	m, err = a.HQApplyMenuImport(ctx, boss, c.boss, m.ID)
	noErr(t, err)
	if m.UpdatedCount != 2 {
		t.Fatalf("two goods changed: %+v", m)
	}
	goods, _ = hqByName(t, boss)
	if g := goods["小炒黄牛肉（新）"]; g.ID != beef.ID || g.Price != 40000 || !g.MustSell || len(g.Groups) != 1 {
		t.Fatalf("renamed by its code, the rest kept: %+v", g.HQItemInput)
	}
	if g := goods["酸梅汤"]; g.PriceRule != "range" || g.RangeBP != 500 || !slices.Equal(g.Templates, []int64{size}) {
		t.Fatalf("酸梅汤 ±5%%: %+v", g.HQItemInput)
	}
	// handed down: T3 400.00 × 1.15 = 460.00, its own 470.00 within 414.00–506.00 stays; Second 380.00
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{beef.ID}})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.PlanPrice != 46000 || l.Price != 47000 {
		t.Fatalf("T3 keeps its own price: %+v", l)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef.ID}})
	noErr(t, err)
	hqClean(t)
	if x := hqCopy(t, t3, beef.ID); x == nil || x.Name != "小炒黄牛肉（新）" || x.Price != 47000 || x.HQ.PlanPrice != 46000 {
		t.Fatalf("T3: %+v", x)
	}
	if x := hqCopy(t, second, beef.ID); x == nil || x.Price != 38000 {
		t.Fatalf("Second: %+v", x)
	}
	q, err = a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: beefT3.ID, Qty: 1}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Total != 47000 {
		t.Fatalf("T3's own 470.00: %+v", q.Totals)
	}
	placed, err = a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
	noErr(t, err)
	checked(t, "LS-S1d 改价下发后下单", placed.OrderID)
	checked(t, "LS-S1d 第一张单重放", firstOrder)

	// the blank template is the head office's: its example goods are for every store
	blank, err := a.HQMenuTemplate(ctx, boss, false)
	noErr(t, err)
	if cols, rows, _ := sheetRows(t, blank); len(rows) != 3 || !slices.Contains(cols, "各店价格") || rows["米饭"][15] != "全部门店" {
		t.Fatalf("the blank template: %v %v", cols, rows)
	}
}
