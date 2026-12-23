package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API, batch 2 中 (docs/OPEN_API_DESIGN.md §6.2): the stable
// writes of the store's hours, the catalogue, members, promotions and coupon
// batches. Each is the back office's own function, so the test looks at what
// the key may do and what it answers; the amounts are checked on an order of
// a promotion the key made.

func TestOpenStableWrites2(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	_, menuKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit, app.PermSettings,
		app.PermMemberView, app.PermMemberEdit, app.PermPromo}})
	_, soldKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuSoldOut}})
	_, piiKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMemberView, app.PermMemberEdit},
		"pii": true})
	o, sold, pii := newOpenCall(t, menuKey), newOpenCall(t, soldKey), newOpenCall(t, piiKey)
	w := func(oc *openCall, status int, code, method, path string, body any) map[string]any {
		t.Helper()
		_, out, _ := oc.write(status, code, method, path, body, "Idempotency-Key", uniq("idem"))
		if d, ok := out["data"].(map[string]any); ok {
			return d
		}
		return out
	}
	store := "/stores/" + b

	// the store: pause and hours, what is not sent stays
	var open0, close0 string
	if err := a.DB.QueryRow(ctx, `SELECT open_time, close_time FROM branches WHERE id=$1`, f.branchID).Scan(&open0, &close0); err != nil {
		t.Fatal(err)
	}
	o.write(422, "VALIDATION", "PATCH", store, map[string]any{"paused": true})
	w(o, 422, "VALIDATION", "PATCH", store, map[string]any{"open_time": "8am"})
	st := w(o, 200, "", "PATCH", store, map[string]any{"paused": true, "open_time": "08:00"})
	if st["paused"] != true || st["open_time"] != "08:00" || st["close_time"] != close0 {
		t.Fatalf("store: %v", st)
	}
	if st = w(o, 200, "", "PATCH", store, map[string]any{"paused": false}); st["paused"] != false || st["open_time"] != "08:00" {
		t.Fatalf("resume: %v", st)
	}
	w(sold, 403, "FORBIDDEN", "PATCH", store, map[string]any{"paused": true})
	w(o, 200, "", "PATCH", store, map[string]any{"open_time": open0}) // open again for the order below
	w(o, 404, "NOT_FOUND", "PATCH", "/stores/"+fmt.Sprint(other.branchID), map[string]any{"paused": true})

	// a category and an item, ids sent as the reads write them (strings)
	cat := w(o, 201, "", "POST", store+"/categories", map[string]any{"name": "Snacks"})
	catID := cat["id"].(string)
	if cat = w(o, 200, "", "PUT", store+"/categories/"+catID, map[string]any{"name": "Snacks & more"}); cat["name"] != "Snacks & more" {
		t.Fatalf("category: %v", cat)
	}
	item := map[string]any{"category_id": catID, "name": "Fries", "price": 8000, "published": true,
		"delivery_available": true, "pickup_available": true}
	key := uniq("idem")
	_, first, raw := o.write(201, "", "POST", store+"/items", item, "Idempotency-Key", key)
	it := first["data"].(map[string]any)
	itemID := it["id"].(string)
	if it["price"].(float64) != 8000 || it["category_id"] != catID || it["published"] != true {
		t.Fatalf("item: %v", it)
	}
	// sent again: the same answer, one item
	h, _, again := o.write(201, "", "POST", store+"/items", item, "Idempotency-Key", key)
	if string(again) != string(raw) || h.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %s / %s", again, raw)
	}
	var fries int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE branch_id=$1 AND name='Fries'`, f.branchID).Scan(&fries); err != nil || fries != 1 {
		t.Fatalf("fries: %d %v", fries, err)
	}
	item["price"] = 9000
	if it = w(o, 200, "", "PUT", store+"/items/"+itemID, item); it["price"].(float64) != 9000 {
		t.Fatalf("new price: %v", it)
	}
	w(o, 404, "NOT_FOUND", "PUT", store+"/items/"+fmt.Sprint(other.itemID), item)
	// a store price is a head office good's (TestHQRoutes sets one through the same function)
	w(o, 422, "VALIDATION", "PUT", store+"/items/"+itemID+"/local-price", map[string]any{"price": 8500})
	w(o, 422, "VALIDATION", "PATCH", store+"/items/"+itemID, map[string]any{})

	// sold out is the sold-out permission's, on or off sale the menu editor's
	if it = w(sold, 200, "", "PATCH", store+"/items/"+itemID, map[string]any{"sold_out": true}); it["sold_out"] != true {
		t.Fatalf("sold out: %v", it)
	}
	w(sold, 403, "FORBIDDEN", "PATCH", store+"/items/"+itemID, map[string]any{"published": false})
	w(sold, 403, "FORBIDDEN", "PUT", store+"/items/"+itemID, item)
	if it = w(o, 200, "", "PATCH", store+"/items/"+itemID, map[string]any{"sold_out": false, "published": false}); it["published"] != false || it["sold_out"] != false {
		t.Fatalf("off sale: %v", it)
	}
	// the list of on and off sale says the key did it
	var byKey int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM item_sale_log l JOIN users u ON u.id = l.by_user
		WHERE l.item_id=$1 AND u.kind='api' AND l.change IN ('sold_out', 'in_stock', 'off')`, mustID(itemID)).Scan(&byKey); err != nil || byKey != 3 {
		t.Fatalf("sale log by the key: %d %v", byKey, err)
	}
	w(o, 200, "", "PATCH", store+"/items/"+itemID, map[string]any{"published": true})

	// the order of the menu: every category and item once
	var cats []struct {
		ID    int64
		Items []int64
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, array_remove(array_agg(i.id ORDER BY i.id), NULL) FROM menu_categories c
		LEFT JOIN menu_items i ON i.category_id = c.id AND NOT i.archived WHERE c.branch_id=$1 AND NOT c.archived GROUP BY c.id ORDER BY c.id DESC`, f.branchID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c struct {
			ID    int64
			Items []int64
		}
		if err := rows.Scan(&c.ID, &c.Items); err != nil {
			t.Fatal(err)
		}
		cats = append(cats, c)
	}
	rows.Close()
	order := []map[string]any{}
	for _, c := range cats {
		ids := []string{}
		for _, i := range c.Items {
			ids = append(ids, fmt.Sprint(i))
		}
		order = append(order, map[string]any{"id": fmt.Sprint(c.ID), "item_ids": ids})
	}
	w(o, 422, "VALIDATION", "PUT", store+"/catalog-order", map[string]any{"categories": order[:1]})
	w(o, 200, "", "PUT", store+"/catalog-order", map[string]any{"categories": order})
	var first0 int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY sort, id LIMIT 1`,
		f.branchID).Scan(&first0); err != nil || first0 != cats[0].ID {
		t.Fatalf("first category: %d, want %d (%v)", first0, cats[0].ID, err)
	}

	// members: made with what is sent, changed by what is sent; a key that
	// may not see contacts gets the phone masked, one that may is noted
	phone := fmt.Sprintf("+63917%07d", n*7919%10000000)
	w(o, 422, "PHONE_EMPTY", "POST", store+"/members", map[string]any{"name": "Ben"})
	mem := w(o, 201, "", "POST", store+"/members", map[string]any{"name": "Ben", "phone": phone, "source": "wechat",
		"address_line": "1 Ayala Ave", "lat": 14.5547, "lng": 121.0244})
	no := fmt.Sprint(mem["no"])
	if mem["masked"] != true || mem["phone"] == phone || !strings.HasSuffix(mem["phone"].(string), phone[len(phone)-4:]) {
		t.Fatalf("member: %v", mem)
	}
	mem = w(o, 200, "", "PATCH", store+"/members/"+no, map[string]any{"note": "VIP"})
	if mem["name"] != "Ben" {
		t.Fatalf("patched member: %v", mem)
	}
	var gotPhone, note, pin string
	if err := a.DB.QueryRow(ctx, `SELECT phone, note, pin_source FROM store_members WHERE branch_id=$1 AND member_no=$2`,
		f.branchID, mem["no"]).Scan(&gotPhone, &note, &pin); err != nil || gotPhone != phone || note != "VIP" || pin != "staff" {
		t.Fatalf("member row: %q %q %q %v", gotPhone, note, pin, err)
	}
	mem = w(pii, 200, "", "PATCH", store+"/members/"+no, map[string]any{"name": "Ben Cruz"})
	if mem["phone"] != phone || mem["masked"] != false || mem["note"] != "VIP" {
		t.Fatalf("member with contacts: %v", mem)
	}
	var noted int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM api_pii_reads WHERE kind='member' AND object_id=$1`, mustID(mem["id"].(string))).Scan(&noted); err != nil || noted != 1 {
		t.Fatalf("contacts read noted: %d %v", noted, err)
	}
	w(o, 404, "NOT_FOUND", "PATCH", store+"/members/99999999", map[string]any{"note": "x"})
	w(sold, 403, "FORBIDDEN", "POST", store+"/members", map[string]any{"name": "Ann", "phone": phone, "source": "wechat"})

	// a promotion the key makes and starts prices the next order
	body := map[string]any{"name": "满100减15", "kind": "amount_off", "threshold": 10000, "value": 1500,
		"applies_delivery": true, "applies_pickup": true}
	p := w(o, 201, "", "POST", store+"/promotions", body)
	if p["status"] != "draft" || p["value"].(float64) != 1500 {
		t.Fatalf("promotion: %v", p)
	}
	pid := p["id"].(string)
	w(o, 422, "VALIDATION", "POST", store+"/promotions/"+pid+"/status", map[string]any{"status": "nonsense"})
	if p = w(o, 200, "", "POST", store+"/promotions/"+pid+"/status", map[string]any{"status": "active"}); p["status"] != "active" || p["live_now"] != true {
		t.Fatalf("started: %v", p)
	}
	w(sold, 403, "FORBIDDEN", "POST", store+"/promotions", body)
	w(o, 404, "NOT_FOUND", "POST", "/stores/"+fmt.Sprint(other.branchID)+"/promotions", body)

	cust := verifiedCustomer(t)
	oid := pickupOrder(t, f, cust) // two teas, 138.00
	var discount int64
	if err := a.DB.QueryRow(ctx, `SELECT discount FROM orders WHERE id=$1`, oid).Scan(&discount); err != nil || discount != 1500 {
		t.Fatalf("the key's promotion: %d %v", discount, err)
	}
	moneyOK(t, "the key's promotion", oid)
	if p = w(o, 200, "", "PUT", store+"/promotions/"+pid, map[string]any{"name": "满100减20", "kind": "amount_off",
		"threshold": 10000, "value": 2000, "applies_delivery": true, "applies_pickup": true}); p["value"].(float64) != 2000 {
		t.Fatalf("changed promotion: %v", p)
	}
	// the order keeps what it was priced with
	moneyOK(t, "the promotion changed after", oid)
	w(o, 200, "", "POST", store+"/promotions/"+pid+"/status", map[string]any{"status": "paused"})

	// a coupon batch customers claim: on at once, as on the page; paused
	cb := w(o, 201, "", "POST", store+"/coupon-batches", map[string]any{"name": "新客 5 元", "kind": "store_free", "value": 500,
		"valid_days": 7, "per_customer": 1})
	if cb["status"] != "active" || cb["value"].(float64) != 500 || cb["issued"].(float64) != 0 || cb["source"] != "claim" {
		t.Fatalf("batch: %v", cb)
	}
	if cb = w(o, 200, "", "POST", store+"/coupon-batches/"+cb["id"].(string)+"/status", map[string]any{"status": "paused"}); cb["status"] != "paused" {
		t.Fatalf("batch paused: %v", cb)
	}
	// replaced whole, as the page saves it
	if cb = w(o, 200, "", "PUT", store+"/coupon-batches/"+cb["id"].(string), map[string]any{"name": "新客 8 元", "kind": "store_free", "value": 800,
		"valid_days": 7, "per_customer": 1}); cb["value"].(float64) != 800 || cb["name"] != "新客 8 元" {
		t.Fatalf("batch changed: %v", cb)
	}
	w(o, 404, "NOT_FOUND", "POST", "/stores/"+fmt.Sprint(other.branchID)+"/coupon-batches", map[string]any{"name": "x"})

	// the description has them, each with its key and body
	_, doc := o.want(200, "", "GET", "/openapi.json")
	paths := doc["paths"].(map[string]any)
	for _, pth := range []string{"/stores/{store}", "/stores/{store}/items/{item}", "/stores/{store}/members/{no}",
		"/stores/{store}/catalog-order", "/stores/{store}/coupon-batches/{batch}/status", "/stores/{store}/items/{item}/local-price"} {
		if paths[pth] == nil {
			t.Fatalf("openapi.json has no %s", pth)
		}
	}
}
