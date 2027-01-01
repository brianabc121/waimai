package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/xlsx"
)

// The fifth batch's second half over HTTP (docs/INVENTORY_DESIGN.md §9.3,
// §19): the platform's starter sets and switch of reading delivery notes
// are the platform's alone; reading a note is for who takes goods in, and
// says so when it is off; the recipes sheet is for who manages stock; the
// platform's line of a store says whether stock is on and how many stock
// items there are, never a cost.
func TestStockToolsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	admin := adminClient(t)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)

	// the platform's page
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/stock-templates", nil)
	page := admin.want(200, "", "GET", "/admin/stock-templates", nil)
	if sets := page["sets"].([]any); len(sets) < 4 || page["platform"].(map[string]any)["invoice_on"] != true {
		t.Fatalf("the page: %v", page)
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/stock-platform", map[string]any{"invoice_on": true, "note_day": 501})
	on := admin.want(200, "", "PUT", "/admin/stock-platform", map[string]any{"invoice_on": true, "note_day": 40})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/stock-platform", map[string]any{"invoice_on": true, "note_day": 30})
	})
	if on["invoice_on"] != true || on["note_day"] != 40.0 || on["line"] != false {
		t.Fatalf("on, no picture model here: %v", on)
	}
	set := map[string]any{"name": "汽车美容", "types": []string{"car"}, "sort": 50,
		"cats": []map[string]any{{"key": "wash", "zh": "洗车用品", "en": "Wash supplies"}},
		"items": []map[string]any{{"key": "foam", "class": "supply", "zh": "洗车液", "en": "Car shampoo", "cat": "wash", "unit": "ml",
			"packs": []map[string]any{{"zh": "桶", "en": "drum", "factor": 20_000_000}}}}}
	admin.want(409, "STARTER_TYPE_TAKEN", "POST", "/admin/stock-templates", map[string]any{"name": "x", "types": []string{"tea"}})
	made := admin.want(200, "", "POST", "/admin/stock-templates", set)
	id := fmt.Sprint(made["id"])
	set["name"] = "洗车店"
	if got := admin.want(200, "", "PUT", "/admin/stock-templates/"+id, set); got["name"] != "洗车店" || len(got["items"].([]any)) != 1 {
		t.Fatalf("changed: %v", got)
	}
	owner.want(401, "UNAUTHENTICATED", "DELETE", "/admin/stock-templates/"+id, nil)
	admin.want(200, "", "DELETE", "/admin/stock-templates/"+id, nil)
	admin.want(404, "NOT_FOUND", "DELETE", "/admin/stock-templates/"+id, nil)

	// reading a note: who takes goods in; off here (no picture model)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	if ov := owner.want(200, "", "GET", base+"/stock", nil); ov["invoice_read"] != false {
		t.Fatalf("a note can be read with no picture model: %v", ov["invoice_read"])
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9, ' '}, "LINE=t-milk|2|box|95"...)
	st, ph := raw(t, owner, base+"/stock/photos", jpeg)
	if st != 200 {
		t.Fatalf("the photo: %d %v", st, ph)
	}
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/notes", map[string]any{"photo_ids": []any{ph["id"]}})
	desk.want(403, "FORBIDDEN", "GET", base+"/stock/notes", nil)
	owner.want(422, "VALIDATION", "POST", base+"/stock/notes", map[string]any{})
	owner.want(409, "NOTE_OFF", "POST", base+"/stock/notes", map[string]any{"photo_ids": []any{ph["id"]}})
	if st, _ := owner.do("GET", base+"/stock/notes", nil); st != 200 {
		t.Fatalf("no notes: %d", st)
	}
	owner.want(404, "NOT_FOUND", "GET", base+"/stock/notes/999999999", nil)
	owner.want(404, "NOT_FOUND", "POST", base+"/stock/notes/999999999/drop", nil)

	// the recipes sheet: who manages stock
	if st, _, _ := desk.raw(base + "/stock/recipes/sheet"); st != 403 {
		t.Fatalf("the order taker reads the recipes: %d", st)
	}
	st, h, body := owner.raw(base + "/stock/recipes/sheet")
	if st != 200 || h.Get("Content-Type") != xlsx.ContentType || len(body) == 0 {
		t.Fatalf("the recipes sheet: %d %v", st, h)
	}
	ov := owner.want(200, "", "GET", base+"/stock", nil)
	var stockName string
	for _, x := range ov["items"].([]any) {
		if m := x.(map[string]any); m["for_item"] == nil {
			stockName = m["name"].(string)
			break
		}
	}
	var itemName string
	if err := a.DB.QueryRow(context.Background(), `SELECT name FROM menu_items WHERE id=$1`, f.itemID).Scan(&itemName); err != nil {
		t.Fatal(err)
	}
	var sheet bytes.Buffer
	if err := xlsx.Write(&sheet, xlsx.Sheet{Name: "配方", Rows: [][]any{
		{"商品 Item", "用料 Stock item", "用量 Qty"}, {itemName, stockName, 2}}}); err != nil {
		t.Fatal(err)
	}
	if st, out := raw(t, desk, base+"/stock/recipes/sheet", sheet.Bytes()); st != 403 {
		t.Fatalf("the order taker takes a recipes sheet: %d %v", st, out)
	}
	st, pre := raw(t, owner, base+"/stock/recipes/sheet", sheet.Bytes())
	if st != 200 || pre["done"] != false || pre["items"] != 1.0 || pre["rows"].([]any)[0].(map[string]any)["result"] != "ok" {
		t.Fatalf("the preview: %d %v", st, pre)
	}
	st, done := raw(t, owner, base+"/stock/recipes/sheet?apply=1", sheet.Bytes())
	if st != 200 || done["done"] != true {
		t.Fatalf("taken: %d %v", st, done)
	}
	tab := owner.want(200, "", "GET", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), nil)
	if tab["mode"] != "recipe" || len(tab["lines"].([]any)) != 1 {
		t.Fatalf("the item's recipe: %v", tab)
	}

	// the platform's line of the store: stock on, how many stock items
	var merchantID int64
	if err := a.DB.QueryRow(context.Background(), `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchantID); err != nil {
		t.Fatal(err)
	}
	b := fmt.Sprint(admin.want(200, "", "GET", fmt.Sprintf("/admin/merchants/%d", merchantID), nil)["branches"])
	if !strings.Contains(b, "stock_on:true") || strings.Contains(b, "stock_items:0 ") {
		t.Fatalf("the platform's line: %v", b)
	}
}
