package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// Waste over HTTP (docs/INVENTORY_DESIGN.md §11): the workbench writes one
// with a photo and sees no amounts; over the store's line it waits; a
// manager approves, sends back or undoes; who may do what.
func TestStockWasteOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	// 2,000 ml at ₱0.10 a ml: 200.00
	owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_name": "t",
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 2000000, "price": 10}}}, "Idempotency-Key", uniq("kcw"))
	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)
	send := func(c *client, path string, body []byte) (int, map[string]any) {
		req, _ := http.NewRequest("POST", server.URL+"/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("X-Requested-With", "test")
		req.Header.Set("X-Forwarded-For", c.ip)
		req.Header.Set("Content-Type", "application/octet-stream")
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{5}, 2000)...)
	level := func(qty, amt float64) {
		t.Helper()
		if lv := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, item["id"]), nil)["level"].(map[string]any); lv["qty"] != qty ||
			lv["amount"] != amt {
			t.Fatalf("the milk: %v, want %v / %v", lv, qty, amt)
		}
	}

	desk.want(403, "FORBIDDEN", "GET", base+"/stock/wastes", nil)
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/wastes", map[string]any{})
	reason := map[string]float64{}
	for _, x := range kitchen.want(200, "", "GET", work+"/stock/waste-reasons", nil)["reasons"].([]any) {
		m := x.(map[string]any)
		reason[m["code"].(string)] = m["id"].(float64)
	}
	milk := func(ml int, code string, photos ...any) map[string]any {
		return map[string]any{"reason_id": reason[code], "lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": ml * 1000}},
			"photo_ids": photos}
	}
	// the workbench: what it takes, no amounts; a photo is a must for 过期
	p := kitchen.want(200, "", "POST", work+"/stock/wastes/preview", milk(300, "expired"))
	if p["total"] != nil || p["wait"] != false || p["lines"].([]any)[0].(map[string]any)["amount"] != nil {
		t.Fatalf("the workbench's preview: %v", p)
	}
	if p := owner.want(200, "", "POST", base+"/stock/wastes/preview", milk(300, "expired")); p["total"] != 3000.0 || p["limit"] != 50000.0 {
		t.Fatalf("the owner's preview: %v", p)
	}
	kitchen.want(422, "PHOTO_REQUIRED", "POST", work+"/stock/wastes", milk(300, "expired"), "Idempotency-Key", uniq("w"))
	if st, _ := send(kitchen, work+"/stock/waste-photos", []byte("GIF89a")); st != 422 {
		t.Fatalf("a GIF: %d", st)
	}
	st, ph := send(kitchen, work+"/stock/waste-photos", jpeg)
	if st != 200 {
		t.Fatalf("the photo: %d %v", st, ph)
	}
	key := uniq("w")
	w := kitchen.want(200, "", "POST", work+"/stock/wastes", milk(300, "expired", ph["id"]), "Idempotency-Key", key)
	again := kitchen.want(200, "", "POST", work+"/stock/wastes", milk(300, "expired", ph["id"]), "Idempotency-Key", key)
	if w["id"] != again["id"] || w["status"] != "posted" || w["total"] != nil || w["mine"] != true || len(w["photos"].([]any)) != 1 {
		t.Fatalf("the waste: %v / %v", w, again)
	}
	if st, _, b := kitchen.raw(fmt.Sprintf("%s/stock/waste-photos/%v", work, ph["id"])); st != 200 || !bytes.Equal(b, jpeg) {
		t.Fatalf("the photo on the workbench: %d", st)
	}
	if st, _, _ := desk.raw(fmt.Sprintf("%s/stock/waste-photos/%v", base, ph["id"])); st != 403 {
		t.Fatalf("the photo to the desk: %d", st)
	}
	if st, _, _ := owner.raw(fmt.Sprintf("%s/stock/waste-photos/%v", base, ph["id"])); st != 200 {
		t.Fatalf("the photo to the owner: %d", st)
	}
	level(1700000, 17000)

	// the line at ₱50.00: 500 ml (50.00) is not over it, 600 ml and 700 ml wait
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5, "waste_approve": 5000})
	at := kitchen.want(200, "", "POST", work+"/stock/wastes", milk(500, "botched"), "Idempotency-Key", uniq("w"))
	w6 := kitchen.want(200, "", "POST", work+"/stock/wastes", milk(600, "botched"), "Idempotency-Key", uniq("w"))
	w7 := kitchen.want(200, "", "POST", work+"/stock/wastes", milk(700, "botched"), "Idempotency-Key", uniq("w"))
	if at["status"] != "posted" || w6["status"] != "waiting" || w7["status"] != "waiting" {
		t.Fatalf("the line: %v / %v / %v", at["status"], w6["status"], w7["status"])
	}
	level(1200000, 12000)
	list := owner.want(200, "", "GET", base+"/stock/wastes", nil)
	if list["waiting"] != 2.0 || len(list["wastes"].([]any)) != 4 {
		t.Fatalf("the list: %v", list)
	}
	mine := kitchen.want(200, "", "GET", work+"/stock/wastes", nil)["wastes"].([]any)
	if len(mine) != 4 || mine[0].(map[string]any)["total"] != nil {
		t.Fatalf("the workbench's own: %v", mine)
	}
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/wastes/%v/approve", base, w7["id"]), nil)
	owner.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/stock/wastes/%v/reject", base, w6["id"]), map[string]any{})
	if v := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/wastes/%v/reject", base, w6["id"]), map[string]any{"note": "重报"}); v["status"] != "rejected" ||
		v["reject_note"] != "重报" {
		t.Fatalf("sent back: %v", v)
	}
	kitchen.want(409, "WASTE_CLOSED", "POST", fmt.Sprintf("%s/stock/wastes/%v/drop", work, w6["id"]), nil)
	if v := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/wastes/%v/approve", base, w7["id"]), nil); v["status"] != "posted" ||
		v["total"] != 7000.0 {
		t.Fatalf("approved: %v", v)
	}
	level(500000, 5000)
	// the one who wrote it off undoes it on the workbench within ten minutes
	// (docs/INVENTORY_FORM_DESIGN.md Q8); someone else may not; then it is undone
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/wastes/%v/undo", base, at["id"]), nil)
	if v := kitchen.want(200, "", "POST", fmt.Sprintf("%s/stock/wastes/%v/undo", work, at["id"]), nil); v["status"] != "voided" {
		t.Fatalf("undone: %v", v)
	}
	owner.want(409, "DOC_UNDONE", "POST", fmt.Sprintf("%s/stock/wastes/%v/undo", base, at["id"]), nil)
	level(1000000, 10000)
	// this week: 30.00 + 70.00 (the 50.00 undone)
	if r := owner.want(200, "", "GET", base+"/stock/waste-report", nil); r["total"] != 10000.0 || r["waiting"] != 0.0 || r["purchases"] != 20000.0 {
		t.Fatalf("the report: %v", r)
	}
	if p := owner.want(200, "", "GET", base+"/stock/waste-products", nil)["products"].([]any); len(p) != 0 {
		t.Fatalf("products: %v", p)
	}

	// the merchant's reasons: whoever manages the stock
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/waste-reasons", map[string]any{"name": "停电"})
	r := owner.want(200, "", "POST", base+"/stock/waste-reasons", map[string]any{"name": "停电", "photo": true, "wasted": true})
	owner.want(200, "", "PUT", fmt.Sprintf("%s/stock/waste-reasons/%v", base, r["id"]), map[string]any{"name": "停电了", "photo": false, "wasted": true})
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/stock/waste-reasons/%v", base, r["id"]), nil)
	all := owner.want(200, "", "GET", base+"/stock/waste-reasons?all=1", nil)["reasons"].([]any)
	if last := all[len(all)-1].(map[string]any); len(all) != 9 || last["name"] != "停电了" || last["archived"] != true {
		t.Fatalf("the reasons: %v", all)
	}
}
