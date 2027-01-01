package httpapi_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// Taking goods in the new way (docs/INVENTORY_FORM_DESIGN.md §5–§6): the
// price a receipt starts from, what is given for nothing, a workbench person
// paying a cash supplier from the drawer (B-S42 over HTTP).
func TestStockReceiveCheckOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	milk := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	cups := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-杯子"), "unit": "pc"})
	cash := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": uniq("t-菜市场"), "terms": "cash"})

	// the reject reasons: the four the system gives, or the store's own
	if r := owner.want(200, "", "GET", base+"/stock/settings", nil)["reject_reasons"].([]any); len(r) != 4 || r[0] != "broken" {
		t.Fatalf("the reasons to refuse: %v", r)
	}
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5,
		"reject_reasons": []string{" 漏了 ", "broken", "漏了", ""}})
	if r := owner.want(200, "", "GET", base+"/stock/settings", nil)["reject_reasons"].([]any); len(r) != 2 || r[0] != "漏了" || r[1] != "broken" {
		t.Fatalf("the store's reasons: %v", r)
	}

	// 2,000 ml at ₱0.12 from the market: what the next receipt starts from
	owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": cash["id"],
		"lines": []map[string]any{{"stock_item_id": milk["id"], "unit_qty": 2000000, "price": 12}}}, "Idempotency-Key", uniq("kcr"))
	price := func(c *client, path string) map[string]any {
		t.Helper()
		for _, x := range c.want(200, "", "GET", path, nil)["prices"].([]any) {
			if m := x.(map[string]any); m["stock_item_id"] == milk["id"] {
				return m
			}
		}
		return nil
	}
	if p := price(owner, fmt.Sprintf("%s/stock/last-prices?supplier_id=%v", base, cash["id"])); p == nil || p["own"] != true ||
		p["amount"] != 24000.0 || p["qty"] != 2000000.0 {
		t.Fatalf("the market's last price: %v", p)
	}
	other := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": uniq("t-别家"), "terms": "cash"})
	if p := price(owner, fmt.Sprintf("%s/stock/last-prices?supplier_id=%v", base, other["id"])); p == nil || p["own"] != false ||
		p["amount"] != 24000.0 {
		t.Fatalf("another supplier starts from the store's last price: %v", p)
	}
	owner.want(422, "VALIDATION", "GET", base+"/stock/last-prices?supplier_id=x", nil)

	// the drawer limit: only a staff member who takes goods in
	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	staff := fmt.Sprintf("%s/staff/%v", base, kid)
	owner.want(422, "VALIDATION", "PATCH", staff, map[string]any{"stock_pay_limit": 200000})
	// paying from the drawer goes with 收货 (Q15)
	owner.want(200, "", "PATCH", staff, map[string]any{"stock_acts": []string{"view", "waste"}})
	owner.want(422, "VALIDATION", "PATCH", staff, map[string]any{"stock_pay_limit": 200000})
	owner.want(200, "", "PATCH", staff, map[string]any{"stock_acts": allStockActs})
	// the drawer's money is the owner's to hand out, not a manager's
	mgrName := uniq("t-mgr")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	login(t, mgrName).want(403, "OWNER_ONLY", "PATCH", staff, map[string]any{"stock_pay_limit": 200000})
	owner.want(200, "", "PATCH", staff, map[string]any{"stock_pay_limit": 200000})
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["id"] == kid && m["stock_pay_limit"] != 200000.0 {
			t.Fatalf("the limit on the staff page: %v", m)
		}
	}
	kitchen := login(t, f.kitchen)
	for _, r := range kitchen.want(200, "", "GET", "/auth/me", nil)["roles"].([]any) {
		if m := r.(map[string]any); m["branch_id"] == float64(f.branchID) && m["stock_pay_limit"] != 200000.0 {
			t.Fatalf("the role: %v", m)
		}
	}
	if ov := kitchen.want(200, "", "GET", work+"/stock", nil); ov["pay_limit"] != 200000.0 {
		t.Fatalf("the workbench's limit: %v", ov["pay_limit"])
	}
	if p := price(kitchen, fmt.Sprintf("%s/stock/last-prices?supplier_id=%v", work, cash["id"])); p == nil || p["amount"] != 24000.0 {
		t.Fatalf("the workbench's last price: %v", p)
	}

	// 1,000 ml at ₱0.13 and 50 cups given for nothing, ₱130.00 paid from
	// the drawer
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{6}, 2000)...)
	st, ph := raw(t, kitchen, work+"/stock/photos", jpeg)
	if st != 200 {
		t.Fatalf("the money's photo: %d %v", st, ph)
	}
	body := func(pay map[string]any) map[string]any {
		return map[string]any{"supplier_id": cash["id"], "pay": pay, "lines": []map[string]any{
			{"stock_item_id": milk["id"], "unit_qty": 1000000, "price": 13},
			{"stock_item_id": cups["id"], "unit_qty": 50000, "gift": true}}}
	}
	kitchen.want(422, "PAY_PHOTO", "POST", work+"/stock/receipts", body(map[string]any{"way": "cash", "amount": 13000}),
		"Idempotency-Key", uniq("kcr"))
	kitchen.want(409, "PAY_NOT_TOTAL", "POST", work+"/stock/receipts",
		body(map[string]any{"way": "cash", "amount": 12000, "photo_ids": []any{ph["id"]}}), "Idempotency-Key", uniq("kcr"))
	gift := body(map[string]any{"way": "cash", "amount": 13000, "photo_ids": []any{ph["id"]}})
	gift["lines"].([]map[string]any)[1]["price"] = 5
	kitchen.want(422, "VALIDATION", "POST", work+"/stock/receipts", gift, "Idempotency-Key", uniq("kcr"))
	key := uniq("kcr")
	ok := body(map[string]any{"way": "cash", "amount": 13000, "photo_ids": []any{ph["id"]}})
	d := kitchen.want(200, "", "POST", work+"/stock/receipts", ok, "Idempotency-Key", key)
	if again := kitchen.want(200, "", "POST", work+"/stock/receipts", ok, "Idempotency-Key", key); again["id"] != d["id"] {
		t.Fatalf("the same receipt twice: %v / %v", d["id"], again["id"])
	}
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/receipts/%v", base, d["id"]), nil)
	if one["total"] != 13000.0 || one["paid"] != 13000.0 {
		t.Fatalf("the receipt: %v", one)
	}
	for _, x := range one["lines"].([]any) {
		if l := x.(map[string]any); l["stock_item_id"] == cups["id"] && (l["gift"] != true || l["amount"] != 0.0) {
			t.Fatalf("the cups: %v", l)
		}
	}
	// the cups given for nothing set no price to start from
	for _, x := range owner.want(200, "", "GET", base+"/stock/last-prices", nil)["prices"].([]any) {
		if x.(map[string]any)["stock_item_id"] == cups["id"] {
			t.Fatalf("the cups have a last price: %v", x)
		}
	}
	if p := price(owner, fmt.Sprintf("%s/stock/last-prices?supplier_id=%v", base, cash["id"])); p["amount"] != 13000.0 || p["qty"] != 1000000.0 {
		t.Fatalf("the market's last price now: %v", p)
	}
	// clearing 收货 clears the limit
	owner.want(200, "", "PATCH", staff, map[string]any{"stock_acts": []string{"view", "waste", "count"}})
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["id"] == kid && m["stock_pay_limit"] != nil {
			t.Fatalf("the limit stays: %v", m)
		}
	}
}

// The back office's 收货入库 (docs/INVENTORY_FORM_DESIGN.md §7): looked at
// once, the photos sent to the supplier by a link anyone opens, how each
// supplier delivered this month.
func TestStockReceiptsPageOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	milk := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	dairy := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": uniq("t-乳业"), "terms": "month", "terms_days": 30})
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{8}, 2000)...)
	st, ph := raw(t, owner, base+"/stock/photos", jpeg)
	if st != 200 {
		t.Fatalf("the note's photo: %d %v", st, ph)
	}
	rk := owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": dairy["id"], "photo_ids": []any{ph["id"]},
		"lines": []map[string]any{{"stock_item_id": milk["id"], "unit_qty": 2000000, "price": 12}}}, "Idempotency-Key", uniq("kcr"))
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/receipts/%v", base, rk["id"]), nil)
	if one["due_on"] == nil || one["seen_at"] != nil {
		t.Fatalf("a month's supplier's receipt: due %v, seen %v", one["due_on"], one["seen_at"])
	}

	// looked at: the owner and whoever runs the stock, not the kitchen
	login(t, f.kitchen).want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/receipts/%v/seen", base, rk["id"]), nil)
	owner.want(200, "", "POST", fmt.Sprintf("%s/stock/receipts/%v/seen", base, rk["id"]), nil)
	owner.want(200, "", "POST", fmt.Sprintf("%s/stock/receipts/%v/seen", base, rk["id"]), nil)
	if one = owner.want(200, "", "GET", fmt.Sprintf("%s/stock/receipts/%v", base, rk["id"]), nil); one["seen_at"] == nil || one["seen_by"] == "" {
		t.Fatalf("looked at: %v %v", one["seen_at"], one["seen_by"])
	}
	owner.want(404, "NOT_FOUND", "POST", base+"/stock/receipts/999999999/seen", nil)

	// the note's photo by a link anyone opens; changed, it does not
	links := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/receipts/%v/links", base, rk["id"]), nil)["links"].(map[string]any)
	link, _ := links[fmt.Sprint(ph["id"])].(string)
	if len(links) != 1 || !strings.HasPrefix(link, "/api/v1/stock-photos/") {
		t.Fatalf("links %v", links)
	}
	anyone := newClient(t)
	if st, _, b := anyone.raw(strings.TrimPrefix(link, "/api/v1")); st != 200 || !bytes.Equal(b, jpeg) {
		t.Fatalf("the shared photo: %d (%d bytes)", st, len(b))
	}
	if st, _, _ := anyone.raw(strings.TrimPrefix(link, "/api/v1") + "x"); st != 404 {
		t.Fatalf("a changed link: %d", st)
	}

	// how each supplier delivered this month
	d := owner.want(200, "", "GET", base+"/stock/deliveries", nil)
	rows := d["suppliers"].([]any)
	if d["month"] == "" || len(rows) != 1 || rows[0].(map[string]any)["receipts"] != 1.0 || rows[0].(map[string]any)["off"] != 0.0 {
		t.Fatalf("deliveries %v", d)
	}
	owner.want(422, "VALIDATION", "GET", base+"/stock/deliveries?month=2026", nil)
}
