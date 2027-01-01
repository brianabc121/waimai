package httpapi_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/xlsx"
)

// The 库存 → 报表 tab over HTTP (docs/INVENTORY_DESIGN.md §14.2, §16): who
// manages the stock reads 进销存, 理论 vs 实际 and 损耗, quantities only
// without 看进价和成本 (a manager by default); 商品成本和毛利 and 进货和进价
// are all money, so the owner's; the till sees none; each one downloads as
// Excel.
func TestStockReportsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鸡腿"), "unit": "pc"})
	owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_name": "菜市场",
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 20000, "amount": 36000}}}, "Idempotency-Key", uniq("r"))
	mgrName := uniq("m")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	mgr := login(t, mgrName)

	// the store's days: a store is in Asia/Manila unless set otherwise
	loc, _ := time.LoadLocation("Asia/Manila")
	day := time.Now().In(loc).Format("2006-01-02")
	q := "?from=" + day + "&to=" + day
	row := func(rows []any) map[string]any {
		for _, r := range rows {
			if m := r.(map[string]any); m["stock_item_id"] == item["id"] {
				return m
			}
		}
		return nil
	}
	of := owner.want(200, "", "GET", base+"/stock/report/flow"+q, nil)
	r := row(of["rows"].([]any))
	if r == nil || r["close"].(map[string]any)["amount"] != 36000.0 || r["cols"].(map[string]any)["in"].(map[string]any)["qty"] != 20000.0 {
		t.Fatalf("the owner's 进销存 of %s: %v", day, of)
	}
	mf := mgr.want(200, "", "GET", base+"/stock/report/flow"+q, nil)
	if r := row(mf["rows"].([]any)); r == nil || r["close"].(map[string]any)["amount"] != nil || mf["close"] != nil ||
		r["close"].(map[string]any)["qty"] != 20000.0 {
		t.Fatalf("the manager's 进销存 shows amounts: %v", mf)
	}
	if g := mgr.want(200, "", "GET", base+"/stock/report/gap", nil); len(g["rows"].([]any)) != 0 || g["sales"] != nil {
		t.Fatalf("理论 vs 实际 without counts: %v", g)
	}
	mgr.want(200, "", "GET", base+"/stock/report/waste"+q, nil)
	mgr.want(403, "FORBIDDEN", "GET", base+"/stock/report/margin"+q, nil)
	mgr.want(403, "FORBIDDEN", "GET", base+"/stock/report/buy"+q, nil)
	for _, p := range []string{"flow", "gap", "margin", "waste", "buy"} {
		desk.want(403, "FORBIDDEN", "GET", base+"/stock/report/"+p+q, nil)
	}
	owner.want(422, "VALIDATION", "GET", base+"/stock/report/flow?from="+day+"&to=2020-01-01", nil)
	owner.want(422, "VALIDATION", "GET", base+"/stock/report/flow?period=yesterday", nil)
	// no days: this week in the store's time; this month from the 1st
	if w := owner.want(200, "", "GET", base+"/stock/report/flow", nil); w["to"] != day {
		t.Fatalf("this week ends %v, not %s", w["to"], day)
	}
	if m := owner.want(200, "", "GET", base+"/stock/report/waste?period=this_month", nil); m["from_day"] != day[:8]+"01" || m["to_day"] != day {
		t.Fatalf("this month %v – %v", m["from_day"], m["to_day"])
	}
	if b := owner.want(200, "", "GET", base+"/stock/report/buy"+q, nil); len(b["items"].([]any)) != 1 || b["goods"] != 36000.0 {
		t.Fatalf("进货和进价 %v", b)
	}
	owner.want(200, "", "GET", base+"/stock/report/margin"+q, nil)
	for _, p := range []string{"flow", "gap", "margin", "waste", "buy"} {
		if st, h, body := owner.raw(base + "/stock/report/" + p + q + "&format=xlsx&lang=zh"); st != 200 ||
			h.Get("Content-Type") != xlsx.ContentType || len(body) == 0 {
			t.Fatalf("the %s sheet: %d %v", p, st, h)
		}
	}
}
