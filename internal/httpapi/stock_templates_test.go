package httpapi_test

import (
	"fmt"
	"net/url"
	"testing"
)

// Templates over HTTP (docs/INVENTORY_FORM_DESIGN.md §13): the owner keeps
// one; the workbench sees it, fills a receipt from it and takes the goods
// in with it; 照上次 by the name the goods came from; the workbench keeps
// none; taken away, it is not listed.
func TestStockTemplatesOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	rice := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-米"), "unit": "g"})
	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)

	market := uniq("t-菜市场")
	tpl := owner.want(200, "", "POST", base+"/stock/templates", map[string]any{"kind": "receive", "name": "早上", "supplier_name": market,
		"lines": []map[string]any{{"stock_item_id": rice["id"], "how": "fixed", "unit_qty": 5000000}}})
	owner.want(422, "VALIDATION", "POST", base+"/stock/templates", map[string]any{"kind": "receive", "name": "", "lines": []any{}})
	owner.want(422, "TEMPLATE_PAR", "POST", base+"/stock/templates", map[string]any{"kind": "receive", "name": "x",
		"lines": []map[string]any{{"stock_item_id": rice["id"], "how": "par"}}})

	list := kitchen.want(200, "", "GET", work+"/stock/templates", nil)["templates"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != tpl["id"] {
		t.Fatalf("the workbench's templates %v", list)
	}
	fill := kitchen.want(200, "", "GET", fmt.Sprintf("%s/stock/templates/%v/fill", work, tpl["id"]), nil)
	l := fill["lines"].([]any)[0].(map[string]any)
	if fill["supplier_name"] != market || l["unit_qty"] != 5000000.0 || l["how"] != "fixed" {
		t.Fatalf("the fill %v", fill)
	}
	rk := kitchen.want(200, "", "POST", work+"/stock/receipts", map[string]any{"supplier_name": market, "template_id": tpl["id"],
		"lines": []map[string]any{{"stock_item_id": rice["id"], "unit_qty": 5000000, "amount": 25000}}}, "Idempotency-Key", uniq("kct"))
	last := kitchen.want(200, "", "GET", work+"/stock/last?kind=receive&supplier="+url.QueryEscape(market), nil)
	if last["from"] != rk["no"] {
		t.Fatalf("照上次 %v", last)
	}
	again := owner.want(200, "", "GET", base+"/stock/templates?kind=receive", nil)["templates"].([]any)
	if m := again[0].(map[string]any); m["uses"] != 1.0 || m["used_at"] == nil {
		t.Fatalf("used %v", m)
	}
	// the workbench keeps none
	kitchen.want(403, "FORBIDDEN", "POST", base+"/stock/templates", map[string]any{"kind": "waste", "name": "x",
		"lines": []map[string]any{{"stock_item_id": rice["id"], "how": "blank"}}})
	owner.want(404, "NOT_FOUND", "GET", work+"/stock/last?kind=waste", nil)

	owner.want(200, "", "PUT", fmt.Sprintf("%s/stock/templates/%v", base, tpl["id"]), map[string]any{"name": "早上 · 菜市场", "supplier_name": market,
		"lines": []map[string]any{{"stock_item_id": rice["id"], "how": "blank"}}})
	// 到订货日提醒: nothing yet; who does not buy does not see it
	if d := owner.want(200, "", "GET", base+"/stock/order-dues", nil)["dues"].([]any); len(d) != 0 {
		t.Fatalf("order dues %v", d)
	}
	kitchen.want(403, "FORBIDDEN", "GET", base+"/stock/order-dues", nil)
	// 存成模板？ and 复制到别的店: who keeps templates
	if s := owner.want(200, "", "GET", base+"/stock/template-suggestions", nil)["suggestions"].([]any); len(s) != 0 {
		t.Fatalf("suggestions %v", s)
	}
	kitchen.want(403, "FORBIDDEN", "GET", base+"/stock/template-suggestions", nil)
	// a merchant of one store has no head office's templates to keep
	if m := owner.want(200, "", "GET", base+"/stock/templates?manage=1", nil); m["hq"] != nil {
		t.Fatalf("the head office's at one store %v", m["hq"])
	}
	owner.want(200, "", "POST", base+"/stock/template-suggestions/dismiss", map[string]any{"kind": "receive", "target": "n:" + market})
	owner.want(422, "VALIDATION", "POST", base+"/stock/template-suggestions/dismiss", map[string]any{"kind": "count", "target": "x"})
	owner.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/stock/templates/%v/copy", base, tpl["id"]), map[string]any{"branches": []int64{}})
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/templates/%v/copy", base, tpl["id"]), map[string]any{"branches": []int64{1}})
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/stock/templates/%v", base, tpl["id"]), nil)
	if n := len(owner.want(200, "", "GET", base+"/stock/templates", nil)["templates"].([]any)); n != 0 {
		t.Fatalf("taken away, still %d", n)
	}
}
