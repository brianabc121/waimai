package httpapi_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/xlsx"
)

// Inventory over HTTP (docs/INVENTORY_DESIGN.md §17, §21.2): who may see and
// change what; goods in once for one key; a manager sees no costs by default.

// allStockActs ticks everything a workbench person may do with the stock
// (docs/INVENTORY_FORM_DESIGN.md §12, Q15).
var allStockActs = []string{"view", "receive", "waste", "count", "make", "return"}

func TestStockOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)

	// the order taker has neither permission by default
	desk.want(403, "FORBIDDEN", "GET", base+"/stock", nil)
	desk.want(403, "FORBIDDEN", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})

	ov := owner.want(200, "", "GET", base+"/stock", nil)
	if ov["settings"].(map[string]any)["enabled"] != false || ov["can_cost"] != true {
		t.Fatalf("before it is on: %v", ov)
	}
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": "t-抹茶粉", "unit": "g",
		"units": []map[string]any{{"name": "罐", "factor": 500000, "buy_default": true}}})
	id := item["id"]
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, id), nil)
	unit := one["units"].([]any)[0].(map[string]any)["id"]

	// two tins at ₱250 a tin, sent twice with one key: taken in once
	body := map[string]any{"supplier_name": "t", "lines": []map[string]any{{"stock_item_id": id, "unit_id": unit, "unit_qty": 2000, "price": 25000}}}
	d1 := owner.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", "kc-http-1-"+uniq("k"))
	key := uniq("kc")
	d2 := owner.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", key)
	d3 := owner.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", key)
	if d2["id"] != d3["id"] || d1["id"] == d2["id"] || d1["total"] != 50000.0 {
		t.Fatalf("goods in: %v / %v / %v", d1, d2, d3)
	}
	one = owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, id), nil)
	lv := one["level"].(map[string]any)
	if lv["qty"] != 2000000.0 || lv["amount"] != 100000.0 || lv["avg_price"] != 50000.0 {
		t.Fatalf("four tins are 2000 g at ₱0.50 a gram: %v", lv)
	}

	// a manager may take goods in and manage, but sees no costs by default
	mgrName := uniq("mgr")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	mgr := login(t, mgrName)
	mov := mgr.want(200, "", "GET", base+"/stock", nil)
	if mov["can_cost"] != false || mov["amount"] != nil {
		t.Fatalf("a manager sees costs: %v", mov)
	}
	for _, x := range mov["items"].([]any) {
		l := x.(map[string]any)["level"].(map[string]any)
		if l["amount"] != nil || l["avg_price"] != nil || l["last_price"] != nil {
			t.Fatalf("a manager sees what %v cost: %v", x.(map[string]any)["name"], l)
		}
	}
	md := mgr.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", uniq("kc"))
	if md["total"] != nil {
		t.Fatalf("a manager sees the total of goods in: %v", md)
	}
	mgr.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 4})
	desk.want(403, "FORBIDDEN", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 1})

	// an item still in a recipe cannot be stopped
	owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "recipe",
		"lines": []map[string]any{{"stock_item_id": id, "qty": 5000}}})
	owner.want(409, "STOCK_ITEM_USED", "DELETE", fmt.Sprintf("%s/stock/items/%v", base, id), nil)
	tab := owner.want(200, "", "GET", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), nil)
	if tab["mode"] != "recipe" || len(tab["lines"].([]any)) != 1 {
		t.Fatalf("the item's stock: %v", tab)
	}
}

// 仍然卖 over HTTP (docs/INVENTORY_DESIGN.md §7.3): selling what sold out by
// its stock anyway takes the permission to set items sold out.
func TestStockForceOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 1})
	quote := func(force bool) map[string]any {
		return map[string]any{"service_type": "pickup", "force_stock": force,
			"items": []any{map[string]any{"item_id": f.itemID, "qty": 2}}}
	}
	desk := login(t, f.cashier)
	desk.want(409, "ITEM_UNAVAILABLE", "POST", base+"/staff-quotes", quote(false))
	q := desk.want(200, "", "POST", base+"/staff-quotes", quote(true))
	if q["total"] == nil && q["totals"] == nil {
		t.Fatalf("sold anyway, a quote: %v", q)
	}
	// without 设置售罄 the order taker cannot
	tb := owner.want(200, "", "GET", base+"/role-perms", nil)
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != "menu.soldout" {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", base+"/role-perms", map[string]any{"cashier": cashier, "manager": tb["manager"]})
	desk = login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-quotes", quote(true))
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-orders", map[string]any{"service_type": "pickup", "force_stock": true,
		"member": map[string]any{"phone": "+639171230001", "source": "wechat"},
		"items":  []any{map[string]any{"item_id": f.itemID, "qty": 2}}}, "Idempotency-Key", uniq("kc"))
}

// Excel 期初 over HTTP (docs/INVENTORY_DESIGN.md §5.6): only who manages the
// stock reads the template and takes a sheet; a preview takes nothing; the
// opening document is undone once, as a whole.
func TestStockOpeningOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})

	if st, h, body := owner.raw(base + "/stock/opening/template"); st != 200 || h.Get("Content-Type") != xlsx.ContentType || len(body) == 0 {
		t.Fatalf("the template: %d %v", st, h)
	}
	if st, _, _ := desk.raw(base + "/stock/opening/template"); st != 403 {
		t.Fatalf("the order taker reads the template: %d", st)
	}
	name := uniq("t-糖浆")
	var sheet bytes.Buffer
	if err := xlsx.Write(&sheet, xlsx.Sheet{Name: "期初", Rows: [][]any{
		{"名称 Name", "种类 Kind", "基本单位 Base unit", "包装单位 Packing units", "期初数量 Opening qty", "数量单位 Qty unit", "单价 Price"},
		{name, "原料", "ml", "瓶=750", 4, "瓶", 120}}}); err != nil {
		t.Fatal(err)
	}
	if st, out := raw(t, desk, base+"/stock/opening", sheet.Bytes()); st != 403 {
		t.Fatalf("the order taker takes a sheet: %d %v", st, out)
	}
	st, pre := raw(t, owner, base+"/stock/opening", sheet.Bytes())
	if st != 200 || pre["done"] != false || pre["total"] != 48000.0 || pre["rows"].([]any)[0].(map[string]any)["result"] != "new" {
		t.Fatalf("the preview: %d %v", st, pre)
	}
	if docs := owner.want(200, "", "GET", base+"/stock/openings", nil)["docs"].([]any); len(docs) != 0 {
		t.Fatalf("a preview took the sheet: %v", docs)
	}
	st, done := raw(t, owner, base+"/stock/opening?apply=1", sheet.Bytes())
	if st != 200 || done["done"] != true || done["doc"] == nil {
		t.Fatalf("taking the sheet: %d %v", st, done)
	}
	doc := done["doc"].(map[string]any)
	if doc["kind"] != "opening" || doc["total"] != 48000.0 || doc["undo_until"] == nil {
		t.Fatalf("the opening document: %v", doc)
	}
	docs := owner.want(200, "", "GET", base+"/stock/openings", nil)["docs"].([]any)
	if len(docs) != 1 || docs[0].(map[string]any)["id"] != doc["id"] {
		t.Fatalf("the openings: %v", docs)
	}
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/openings/%v/undo", base, doc["id"]), nil)
	undone := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/openings/%v/undo", base, doc["id"]), nil)
	if undone["status"] != "voided" || undone["voided_at"] == nil {
		t.Fatalf("undone: %v", undone)
	}
	owner.want(409, "DOC_UNDONE", "POST", fmt.Sprintf("%s/stock/openings/%v/undo", base, doc["id"]), nil)
}

// The workbench's 库存 over HTTP (docs/INVENTORY_DESIGN.md §15): a workbench
// person sees it once the owner ticks them, quantities only; goods taken in
// there go in once for one key; the ticking is for workbench people only.
func TestStockWorkbenchOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	kitchen := login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-牛奶"), "unit": "ml",
		"barcodes": []string{uniq("48")}})

	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock", nil)
	kitchen.want(403, "FORBIDDEN", "GET", base+"/stock", nil)
	var kid, deskID any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		m := x.(map[string]any)
		switch m["username"] {
		case f.kitchen:
			kid = m["id"]
		case f.cashier:
			deskID = m["id"]
		}
	}
	owner.want(422, "VALIDATION", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": []string{"waste", "pay"}})
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, deskID), map[string]any{"stock_acts": allStockActs})
	var ticked, deskTicked any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		m := x.(map[string]any)
		if m["id"] == kid {
			ticked = fmt.Sprint(m["stock_acts"])
		} else if m["id"] == deskID {
			deskTicked = fmt.Sprint(m["stock_acts"])
		}
	}
	// the order taker's role is the back office's: what it may do comes from there
	if ticked != "[view receive waste count make return]" || deskTicked != "[]" {
		t.Fatalf("ticked: the kitchen %v, the order taker %v", ticked, deskTicked)
	}
	kitchen = login(t, f.kitchen)
	me := kitchen.want(200, "", "GET", "/auth/me", nil)
	for _, r := range me["roles"].([]any) {
		if m := r.(map[string]any); m["branch_id"] == float64(f.branchID) && (m["stock_daily"] != true || len(m["stock_acts"].([]any)) != 6) {
			t.Fatalf("the workbench person's role: %v", m)
		}
	}
	// the back office stays closed to them
	kitchen.want(403, "FORBIDDEN", "GET", base+"/stock", nil)

	body := map[string]any{"supplier_name": "t", "lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 2000000, "price": 12}}}
	key := uniq("kcw")
	d1 := kitchen.want(200, "", "POST", work+"/stock/receipts", body, "Idempotency-Key", key)
	d2 := kitchen.want(200, "", "POST", work+"/stock/receipts", body, "Idempotency-Key", key)
	if d1["id"] != d2["id"] || d1["total"] != nil {
		t.Fatalf("goods in on the workbench: %v / %v", d1, d2)
	}
	ov := kitchen.want(200, "", "GET", work+"/stock", nil)
	if ov["can_cost"] != false || ov["amount"] != nil {
		t.Fatalf("the workbench shows costs: %v", ov)
	}
	for _, x := range ov["items"].([]any) {
		m := x.(map[string]any)
		if m["id"] != item["id"] {
			continue
		}
		l := m["level"].(map[string]any)
		if l["qty"] != 2000000.0 || l["amount"] != nil || l["avg_price"] != nil || l["last_price"] != nil {
			t.Fatalf("the milk on the workbench: %v", l)
		}
	}
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, item["id"]), nil)
	if l := one["level"].(map[string]any); l["amount"] != 24000.0 { // 2,000 ml at ₱0.12
		t.Fatalf("the owner sees what it cost: %v", l)
	}
	hit := kitchen.want(200, "", "GET", fmt.Sprintf("%s/stock/barcodes/%v", work, one["barcodes"].([]any)[0]), nil)
	if hit["stock_item_id"] != item["id"] {
		t.Fatalf("the code: %v", hit)
	}
	// even the owner sees no costs on the workbench
	ow := newClient(t)
	ow.want(200, "", "POST", "/auth/login", map[string]string{"username": f.owner, "password": "password1", "entry": "work"})
	if v := ow.want(200, "", "GET", work+"/stock", nil); v["can_cost"] != false || v["amount"] != nil {
		t.Fatalf("the owner's workbench shows costs: %v", v)
	}
	// only 报损 (Q15): no quantities, no counting, no taking goods in
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": []string{"waste"}})
	kitchen = login(t, f.kitchen)
	v := kitchen.want(200, "", "GET", work+"/stock", nil)
	if v["see_qty"] != false || len(v["items"].([]any)) == 0 || v["items"].([]any)[0].(map[string]any)["level"] != nil {
		t.Fatalf("报损 only sees how much is left: %v", v)
	}
	kitchen.want(200, "", "GET", work+"/stock/waste-quick", nil)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock/count-sheets", nil)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock/receipts", nil)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock/makes", nil)
	// 库存待办 (docs/INVENTORY_FORM_DESIGN.md §12): what 报损 alone has to do
	if v := kitchen.want(200, "", "GET", work+"/stock/todo", nil); v["enabled"] != true || v["n"] != float64(0) ||
		len(v["orders"].([]any)) != 0 || len(v["makes"].([]any)) != 0 {
		t.Fatalf("报损 only, the to-do: %v", v)
	}
	kitchen.want(403, "FORBIDDEN", "POST", work+"/stock/makes/enough/1", nil)
	// 查库存 and 盘点
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": []string{"count", "view"}})
	kitchen = login(t, f.kitchen)
	if v := kitchen.want(200, "", "GET", work+"/stock", nil); v["see_qty"] != true || v["items"].([]any)[0].(map[string]any)["level"] == nil {
		t.Fatalf("查库存 sees how much is left: %v", v)
	}
	kitchen.want(200, "", "GET", work+"/stock/count-sheets", nil)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock/waste-quick", nil)
	// 做了一批: 已经够了 for a semi-finished item made in batches only
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": []string{"make"}})
	kitchen = login(t, f.kitchen)
	kitchen.want(404, "NOT_FOUND", "POST", fmt.Sprintf("%s/stock/makes/enough/%v", work, item["id"]), nil)
	kitchen.want(404, "NOT_FOUND", "POST", work+"/stock/makes/enough/x", nil)
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": []string{}})
	kitchen = login(t, f.kitchen)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock", nil)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock/todo", nil)
}

// Counts over HTTP (docs/INVENTORY_DESIGN.md §10): the owner sets a count
// sheet for a workbench person; on the workbench it is counted blind and
// handed in; who manages sees the books, asks a line again and takes it;
// the order taker sees none of it.
func TestStockCountOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-糖"), "unit": "g"})
	// 1,000 g at ₱0.10 a gram
	owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_name": "t",
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 1000000, "price": 10}}}, "Idempotency-Key", uniq("kcc"))

	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)

	desk.want(403, "FORBIDDEN", "GET", base+"/stock/counts", nil)
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/count-sheets", map[string]any{"name": "x", "full": true})
	owner.want(422, "VALIDATION", "POST", base+"/stock/count-sheets", map[string]any{"name": "x"})
	sheet := owner.want(200, "", "POST", base+"/stock/count-sheets", map[string]any{"name": uniq("每天"),
		"item_ids": []any{item["id"]}, "user_ids": []any{kid}})
	if sheet["blind"] != true || sheet["items"] != 1.0 {
		t.Fatalf("the sheet: %v", sheet)
	}
	mine := kitchen.want(200, "", "GET", work+"/stock/count-sheets", nil)["sheets"].([]any)
	found := false
	for _, x := range mine {
		found = found || x.(map[string]any)["id"] == sheet["id"]
	}
	if !found {
		t.Fatalf("the workbench person's sheets: %v", mine)
	}

	// counted blind on the workbench
	c := kitchen.want(200, "", "POST", work+"/stock/counts", map[string]any{"sheet_id": sheet["id"]})
	again := kitchen.want(200, "", "POST", work+"/stock/counts", map[string]any{"sheet_id": sheet["id"]})
	if c["id"] != again["id"] || c["status"] != "counting" || c["see_book"] != false || c["can_check"] != false {
		t.Fatalf("the count: %v / %v", c, again)
	}
	line := fmt.Sprintf("%s/stock/counts/%v/lines/%v", work, c["id"], item["id"])
	kitchen.want(422, "VALIDATION", "PUT", line, map[string]any{"qty": -1})
	w := kitchen.want(200, "", "PUT", line, map[string]any{"qty": 900000, "typed": "900 g"})
	l := w["lines"].([]any)[0].(map[string]any)
	if l["qty"] != 900000.0 || l["book"] != nil || l["diff"] != nil || l["amount"] != nil {
		t.Fatalf("a blind line: %v", l)
	}
	// as Excel (27.17): a blind count being counted shows no book
	xl := func(cl *client, path string) string {
		st, h, body := cl.raw(path + "?format=xlsx&lang=zh")
		if st != 200 || h.Get("Content-Type") != xlsx.ContentType {
			t.Fatalf("the count as Excel: %d %v %s", st, h, body)
		}
		_, sh := sheets(t, body)
		return sh[0]
	}
	if s := xl(kitchen, fmt.Sprintf("%s/stock/counts/%v", work, c["id"])); !strings.Contains(s, "900 g") || !strings.Contains(s, "盘点中") ||
		strings.Contains(s, "写下时账面") || strings.Contains(s, "金额") {
		t.Fatalf("the blind count as Excel: %s", s)
	}
	w = kitchen.want(200, "", "POST", fmt.Sprintf("%s/stock/counts/%v/submit", work, c["id"]), nil)
	if w["status"] != "submitted" || w["see_book"] != false || w["lines"].([]any)[0].(map[string]any)["book"] != nil {
		t.Fatalf("handed in, on the workbench: %v", w)
	}
	kitchen.want(409, "COUNT_CLOSED", "PUT", line, map[string]any{"qty": 1})
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/counts/%v/post", base, c["id"]), nil)

	// the owner sees the books: 100 g short of 1,000 g, ₱10.00, 10%, over the line
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/counts/%v", base, c["id"]), nil)
	l = one["lines"].([]any)[0].(map[string]any)
	if one["see_book"] != true || one["over"] != 1.0 || one["loss"] != -1000.0 || one["gain"] != 0.0 || l["book"] != 1000000.0 || l["diff"] != -100000.0 ||
		l["amount"] != -1000.0 || l["pct"] != -100.0 || l["over"] != true {
		t.Fatalf("the owner's count: %v / %v", one, l)
	}
	if lim := one["limits"].(map[string]any); lim["amount"] != 50000.0 || lim["pct"] != 10.0 {
		t.Fatalf("the line: %v", lim)
	}
	// asked again of the same person: blind again, the first count kept
	owner.want(200, "", "POST", fmt.Sprintf("%s/stock/counts/%v/recount", base, c["id"]),
		map[string]any{"item_ids": []any{item["id"]}, "user_id": kid})
	w = kitchen.want(200, "", "GET", fmt.Sprintf("%s/stock/counts/%v", work, c["id"]), nil)
	l = w["lines"].([]any)[0].(map[string]any)
	if w["recounting"] != true || l["recount"] != true || l["qty"] != nil || l["first_qty"] != nil {
		t.Fatalf("asked again, on the workbench: %v", w)
	}
	kitchen.want(200, "", "PUT", line, map[string]any{"qty": 950000})
	kitchen.want(200, "", "POST", fmt.Sprintf("%s/stock/counts/%v/submit", work, c["id"]), nil)
	done := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/counts/%v/post", base, c["id"]), nil)
	l = done["lines"].([]any)[0].(map[string]any)
	if done["status"] != "posted" || done["loss"] != -500.0 || l["first_qty"] != 900000.0 || l["diff"] != -50000.0 {
		t.Fatalf("taken: %v", done)
	}
	if lv := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, item["id"]), nil)["level"].(map[string]any); lv["qty"] != 950000.0 ||
		lv["amount"] != 9500.0 {
		t.Fatalf("950 g at ₱0.10: %v", lv)
	}
	if s := xl(owner, fmt.Sprintf("%s/stock/counts/%v", base, c["id"])); !strings.Contains(s, "已生效") || !strings.Contains(s, "写下时账面") ||
		!strings.Contains(s, "金额") || !strings.Contains(s, "合计盘亏") || !strings.Contains(s, `<c r="A1" s="1" t="inlineStr"><is><t xml:space="preserve">位置`) {
		t.Fatalf("the taken count as Excel: %s", s)
	}
	owner.want(409, "COUNT_CLOSED", "POST", fmt.Sprintf("%s/stock/counts/%v/void", base, c["id"]), nil)
	list := owner.want(200, "", "GET", base+"/stock/counts", nil)["counts"].([]any)
	if b := list[0].(map[string]any); b["id"] != c["id"] || b["no"] == "" {
		t.Fatalf("the counts: %v", list)
	}
	// a count the workbench person started they may drop; ABC for who manages
	c2 := kitchen.want(200, "", "POST", work+"/stock/counts", map[string]any{"sheet_id": sheet["id"]})
	if v := kitchen.want(200, "", "POST", fmt.Sprintf("%s/stock/counts/%v/void", work, c2["id"]), nil); v["status"] != "voided" {
		t.Fatalf("dropped: %v", v)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/stock/abc", nil)
	owner.want(200, "", "GET", base+"/stock/abc", nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/stock/count-sheets/%v", base, sheet["id"]), nil)
}
