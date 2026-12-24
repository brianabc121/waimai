package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), first batch: each test
// here failed before its fix.

// sendText sends a body as it is written, with a key.
func sendText(t *testing.T, token, method, path, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+"/api/v1"+path, bytes.NewReader([]byte(body)))
	noErr(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Forwarded-For", newClient(t).ip)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	noErr(t, err)
	defer func() { _ = resp.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// B34-1, B34-2: a key without 动钱 pays nobody, however the body is
// written. The check read the whole body and saw no fields where anything
// followed the object, or where a later null took the place of a value that
// the handler keeps; the handler reads the first object and every field of
// it. A staff member's ask sent back to the supplier with the money on the
// spot is a return with a refund: money as well.
func TestReviewR12B1KeyBodyReadAsTheHandlerDoes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	b := fmt.Sprint(f.branchID)
	base := "/merchant/branches/" + b
	work := "/work/branches/" + b
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"enabled": true, "left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("r12-鲜奶"), "unit": "ml"})
	sup := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": "鲜奶行", "terms": "month", "terms_days": 30,
		"items": []map[string]any{{"stock_item_id": item["id"], "main": true}}})
	rk := owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": sup["id"],
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 5000000, "price": 10}}}, "Idempotency-Key", uniq("rk"))
	_, key := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermInventoryPurchase, app.PermInventoryReturnConfirm, app.PermHireManage, app.PermOrderHandle}, "pii": true})

	paid := func() (n int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM supplier_moves WHERE branch_id=$1 AND way = 'cash'`, f.branchID).Scan(&n))
		return n
	}
	before := paid()
	refused := func(path, body, why string) {
		t.Helper()
		st, out := sendText(t, key, "POST", path, body, "Idempotency-Key", uniq("b34"))
		if st != 403 || errCode(out) != "KEY_NOT_ALLOWED" || out["error"].(map[string]any)["details"].(map[string]any)["why"] != why {
			t.Fatalf("%s %s: %d %v", path, body, st, out)
		}
	}
	receipt := fmt.Sprintf(`{"supplier_id":%v,"lines":[{"stock_item_id":%v,"unit_qty":1000000,"price":10}],"pay":{"way":"cash","amount":1000}}`, sup["id"], item["id"])
	for _, tail := range []string{"", " x", " {}", "\n]"} {
		refused(base+"/stock/receipts", receipt+tail, "money")
	}
	// a number the handler keeps past a later null
	refused(base+"/staff-orders", `{"credit":100,"credit":null}`, "money_off")
	refused(fmt.Sprintf("%s/hire/applications/%d/hire", base, jobApplication(t, f, "周末服务员")),
		`{"add_staff":true,"add_staff":null,"staff":{"username":"r12","password":"password1","display_name":"x","role":"cashier"}} x`, "never")
	if n := paid(); n != before {
		t.Fatalf("a key without 动钱 paid a supplier: %d payments, were %d", n, before)
	}

	// an ask of the kitchen's, sent back with 1.00 on the spot
	var kid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.kitchen).Scan(&kid))
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%d", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)
	line := kitchen.want(200, "", "GET", work+"/stock/return-requests", nil)["receipts"].([]any)[0].(map[string]any)["lines"].([]any)[0].(map[string]any)
	_, ph := raw(t, kitchen, work+"/stock/photos", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 2000)...))
	ask := kitchen.want(200, "", "POST", work+"/stock/return-requests", map[string]any{"line_id": line["id"], "unit_qty": 1000000,
		"reason": "broken", "photo_ids": []any{ph["id"]}}, "Idempotency-Key", uniq("ra"))
	back := fmt.Sprintf("%s/stock/return-requests/%v/return", base, ask["id"])
	refused(back, `{"refund":{"way":"cash","amount":100}}`, "money")
	refused(back, `{"Refund":{"way":"cash","amount":100}} x`, "money")
	// without the money it is the key's, as the page sends it
	st, out := sendText(t, key, "POST", back, `{"refund":null}`, "Idempotency-Key", uniq("b34"))
	if st != 200 || out["status"] != "returned" {
		t.Fatalf("sent back without money: %d %v (goods-in %v)", st, out, rk["no"])
	}
}
