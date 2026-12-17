package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API, batch 2 下 (docs/OPEN_API_DESIGN.md §6.2): dine-in, orders
// the store takes for a customer and add-ons, through the order desk's own
// functions; every order is checked after every step (docs/PRICING_CHECK.md).
func TestOpenDineInAndDesk(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	_, deskKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderManual,
		app.PermOrderHandle, app.PermTableUse}})
	_, viewKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	o, view := newOpenCall(t, deskKey), newOpenCall(t, viewKey)
	w := func(oc *openCall, status int, code, method, path string, body any) map[string]any {
		t.Helper()
		_, out, _ := oc.write(status, code, method, path, body, "Idempotency-Key", uniq("idem"))
		if d, ok := out["data"].(map[string]any); ok {
			return d
		}
		return out
	}
	store := "/stores/" + b
	t08, err := a.SaveTable(ctx, f.branchID, 0, app.TableInput{Name: "08", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	t09, err := a.SaveTable(ctx, f.branchID, 0, app.TableInput{Name: "09", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := a.SaveTable(ctx, other.branchID, 0, app.TableInput{Name: "01", Active: true})
	if err != nil {
		t.Fatal(err)
	}

	// the tables: never their QR codes
	_, tl := o.want(200, "", "GET", store+"/tables")
	if raw := fmt.Sprint(tl); strings.Contains(raw, "qr") || len(tl["data"].([]any)) != 2 {
		t.Fatalf("tables: %v", tl)
	}
	view.want(403, "FORBIDDEN", "GET", store+"/tables")
	w(view, 403, "FORBIDDEN", "POST", fmt.Sprintf("%s/tables/%d/open", store, t08), map[string]any{"guests": 2})

	// seat, a round (ids as strings), the same round again, guests, move
	bill := w(o, 201, "", "POST", fmt.Sprintf("%s/tables/%d/open", store, t08), map[string]any{"guests": 2})
	sitting := bill["id"].(string)
	if bill["status"] != "open" || bill["table"] != "08" || bill["guests"].(float64) != 2 {
		t.Fatalf("seated: %v", bill)
	}
	w(o, 409, "TABLE_OCCUPIED", "POST", fmt.Sprintf("%s/tables/%d/open", store, t08), map[string]any{"guests": 2})
	w(o, 404, "NOT_FOUND", "POST", fmt.Sprintf("%s/tables/%d/open", store, theirs), map[string]any{"guests": 2})
	round := map[string]any{"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 2}}, "expected_total": 13800}
	w(o, 409, "QUOTE_CHANGED", "POST", "/table-sessions/"+sitting+"/rounds",
		map[string]any{"items": round["items"], "expected_total": 1})
	key := uniq("idem")
	_, first, raw := o.write(200, "", "POST", "/table-sessions/"+sitting+"/rounds", round, "Idempotency-Key", key)
	_, _, again := o.write(200, "", "POST", "/table-sessions/"+sitting+"/rounds", round, "Idempotency-Key", key)
	bill = first["data"].(map[string]any)
	ord := bill["order"].(map[string]any)
	oid := openOrderID(t, ord["id"])
	if string(again) != string(raw) || len(ord["lines"].([]any)) != 1 || ord["amounts"].(map[string]any)["subtotal"].(float64) != 13800 {
		t.Fatalf("round: %s", raw)
	}
	moneyOK(t, "a round by the key", oid)
	if bill = w(o, 200, "", "PATCH", "/table-sessions/"+sitting, map[string]any{"guests": 3, "tags": []string{"生日"}}); bill["guests"].(float64) != 3 ||
		len(bill["tags"].([]any)) != 1 {
		t.Fatalf("guests: %v", bill)
	}
	w(o, 422, "VALIDATION", "POST", "/table-sessions/"+sitting+"/move", map[string]any{"table_id": fmt.Sprint(theirs)})
	if bill = w(o, 200, "", "POST", "/table-sessions/"+sitting+"/move", map[string]any{"table_id": fmt.Sprint(t09)}); bill["table"] != "09" || bill["moved_from"] != "08" {
		t.Fatalf("moved: %v", bill)
	}
	moneyOK(t, "moved by the key", oid)
	w(o, 409, "TABLE_HAS_ORDER", "POST", "/table-sessions/"+sitting+"/release", map[string]any{})
	_, tl = o.want(200, "", "GET", store+"/tables")
	for _, x := range tl["data"].([]any) {
		tv := x.(map[string]any)
		if (tv["name"] == "09") != (tv["sitting"] != nil) {
			t.Fatalf("who sits where: %v", tl)
		}
		// the table's order by its number, as GET /orders/{order} takes it
		if st, ok := tv["sitting"].(map[string]any); ok && st["order_id"] != orderNo(t, oid) {
			t.Fatalf("the sitting's order: %v", st)
		}
	}
	// seated at the free table and freed again: nothing was ordered
	empty := w(o, 201, "", "POST", fmt.Sprintf("%s/tables/%d/open", store, t08), map[string]any{"guests": 1})
	if freed := w(o, 200, "", "POST", "/table-sessions/"+empty["id"].(string)+"/release", map[string]any{}); freed["status"] == "open" {
		t.Fatalf("released: %v", freed)
	}
	_, got := o.want(200, "", "GET", "/table-sessions/"+sitting)
	if got["data"].(map[string]any)["table"] != "09" {
		t.Fatalf("bill: %v", got)
	}
	view.want(403, "FORBIDDEN", "GET", "/table-sessions/"+sitting)
	newOpenCall(t, func() string {
		ot := twoStepOwner(t, other)
		_, k := newOpenKey(t, ot, other.branchID, map[string]any{"perms": []string{app.PermTableUse}})
		return k
	}()).want(404, "NOT_FOUND", "GET", "/table-sessions/"+sitting)

	// an order the store takes for a customer: priced, placed, the phone
	// masked for a key without contacts
	phone := fmt.Sprintf("+63918%07d", n*7907%10000000)
	desk := map[string]any{"service_type": "pickup", "accept": true,
		"member": map[string]any{"name": "Ben", "phone": phone, "source": "wechat"},
		"items":  []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 1}}}
	q := w(o, 200, "", "POST", store+"/manual-orders/quote", desk)
	if q["amounts"].(map[string]any)["subtotal"].(float64) != 6900 || len(q["lines"].([]any)) != 1 {
		t.Fatalf("quote: %v", q)
	}
	desk["adjust"] = map[string]any{"percent_bp": 9000}
	// a discount at checkout needs checkout.discount (and 动钱: TestOpenMoneyWrites)
	if out := w(o, 403, "FORBIDDEN", "POST", store+"/manual-orders", desk); fmt.Sprint(out["error"].(map[string]any)["details"].(map[string]any)["permissions"]) != "["+app.PermCheckoutDiscount+"]" {
		t.Fatalf("adjust: %v", out)
	}
	delete(desk, "adjust")
	w(view, 403, "FORBIDDEN", "POST", store+"/manual-orders", desk)
	placed := w(o, 201, "", "POST", store+"/manual-orders", desk)
	mid := openOrderID(t, placed["id"])
	cust := placed["customer"].(map[string]any)
	if placed["channel"] != "staff" || placed["acceptance_status"] != "accepted" || cust["phone"] == phone ||
		!strings.HasSuffix(cust["phone"].(string), phone[len(phone)-4:]) {
		t.Fatalf("placed: %v", placed)
	}
	moneyOK(t, "placed by the key", mid)
	var by int64
	if err := a.DB.QueryRow(ctx, `SELECT placed_by FROM orders WHERE id=$1`, mid).Scan(&by); err != nil || by == 0 {
		t.Fatalf("placed by: %d %v", by, err)
	}
	var kind string
	if err := a.DB.QueryRow(ctx, `SELECT kind FROM users WHERE id=$1`, by).Scan(&kind); err != nil || kind != "api" {
		t.Fatalf("placed by %d: %q %v", by, kind, err)
	}

	// goods added: the quote first, then the add-on; no second fee
	add := map[string]any{"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 1}}}
	aq := w(o, 200, "", "POST", "/orders/"+orderNo(t, mid)+"/add-on/quote", add)
	if aq["subtotal"].(float64) != 6900 || aq["after"].(map[string]any)["subtotal"].(float64) != 13800 || aq["extra"].(float64) <= 0 {
		t.Fatalf("add-on quote: %v", aq)
	}
	after := w(o, 200, "", "POST", "/orders/"+orderNo(t, mid)+"/add-on", add)
	if after["amounts"].(map[string]any)["subtotal"].(float64) != 13800 {
		t.Fatalf("add-on: %v", after)
	}
	moneyOK(t, "added by the key", mid)
	w(view, 403, "FORBIDDEN", "POST", "/orders/"+orderNo(t, mid)+"/add-on", add)
	w(o, 404, "NOT_FOUND", "POST", "/orders/"+orderNo(t, mid)+"/add-ons/99/accept", map[string]any{})

	// the description has them
	_, doc := o.want(200, "", "GET", "/openapi.json")
	paths := doc["paths"].(map[string]any)
	for _, pth := range []string{"/stores/{store}/tables", "/table-sessions/{session}/rounds", "/stores/{store}/manual-orders",
		"/orders/{order}/add-on", "/orders/{order}/add-ons/{seq}/reject"} {
		if paths[pth] == nil {
			t.Fatalf("openapi.json has no %s", pth)
		}
	}
}
