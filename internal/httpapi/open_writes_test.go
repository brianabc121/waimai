package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API, batch 2 上 (docs/OPEN_API_DESIGN.md §6.1, §6.3, §6.5, §6.7):
// a key at the back office's own routes, and the stable order writes held
// to their Idempotency-Key.

// send calls /open/v1 with a JSON body.
func (o *openCall) send(method, path string, body any, headers ...string) (int, http.Header, []byte) {
	o.t.Helper()
	var rd io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, server.URL+"/open/v1"+path, rd)
	req.Header.Set("X-Forwarded-For", o.ip)
	req.Header.Set("Content-Type", "application/json")
	if o.token != "" {
		req.Header.Set("Authorization", "Bearer "+o.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		o.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, raw
}

func (o *openCall) write(status int, code, method, path string, body any, headers ...string) (http.Header, map[string]any, []byte) {
	o.t.Helper()
	st, h, raw := o.send(method, path, body, headers...)
	// a write bucket holds ten: a test writing faster waits as a client would
	for i := 0; st == http.StatusTooManyRequests && status != st && i < 5; i++ {
		time.Sleep(time.Second)
		st, h, raw = o.send(method, path, body, headers...)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	if st != status || errCode(out) != code {
		o.t.Fatalf("%s %s: want %d %q, got %d %q (%s)", method, path, status, code, st, errCode(out), raw)
	}
	return h, out, raw
}

// pickupOrder is a customer's pickup order of the fixture's tea, pending.
func pickupOrder(t *testing.T, f *fixture, c *client) int64 {
	t.Helper()
	q := c.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup",
		"items": []map[string]any{{"item_id": f.itemID, "qty": 2}}})
	out := c.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann"},
		"Idempotency-Key", uniq("key"))
	return int64(out["order_id"].(float64))
}

// moneyOK is docs/PRICING_CHECK.md's check of one order (app's checked).
func moneyOK(t *testing.T, step string, id int64) {
	t.Helper()
	bad, err := a.CheckOrderMoney(context.Background(), id)
	if err != nil || bad != nil {
		t.Fatalf("%s: order %d: %v %v", step, id, bad, err)
	}
}

// keyed is a client of the back office signed in with a key only: no
// cookie, and none of the header a page sends against CSRF.
func keyed(t *testing.T, token string) *client {
	t.Helper()
	return newClient(t)
}

func TestOpenBackOffice(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	menuID, menuKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit}})
	_, deskKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderHandle},
		"pii": true})
	as := func(token string) []string {
		return []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	}
	c := keyed(t, menuKey)
	cust := verifiedCustomer(t)
	oid := fmt.Sprint(pickupOrder(t, f, cust))

	// the menu, as the back office's menu page reads and changes it; no
	// cookie and no X-Requested-With: a key is not a browser (CSRF)
	menu := c.want(200, "", "GET", "/merchant/branches/"+b+"/menu", nil, as(menuKey)...)
	if len(menu["categories"].([]any)) != 1 {
		t.Fatalf("menu: %v", menu)
	}
	c.want(200, "", "PATCH", fmt.Sprintf("/merchant/branches/%s/items/%d", b, f.itemID), map[string]any{"sold_out": true}, as(menuKey)...)
	var soldOut bool
	if err := a.DB.QueryRow(ctx, `SELECT sold_out FROM menu_items WHERE id=$1`, f.itemID).Scan(&soldOut); err != nil || !soldOut {
		t.Fatalf("sold out: %v %v", soldOut, err)
	}
	c.want(200, "", "PATCH", fmt.Sprintf("/merchant/branches/%s/items/%d", b, f.itemID), map[string]any{"sold_out": false}, as(menuKey)...)

	// where a key never goes, what moves money, what shows customers'
	// contacts to a key that may not see them, a manager's code
	notAllowed := func(token, method, path string, body any, why string, more ...string) {
		t.Helper()
		out := c.want(403, "KEY_NOT_ALLOWED", method, path, body, append(as(token), more...)...)
		if d := out["error"].(map[string]any)["details"].(map[string]any); d["why"] != why {
			t.Fatalf("%s %s: why %v, want %s", method, path, d["why"], why)
		}
	}
	notAllowed(menuKey, "GET", "/admin/overview", nil, "not_back_office")
	notAllowed(menuKey, "GET", "/auth/two-step", nil, "not_back_office")
	notAllowed(menuKey, "GET", "/merchant/branches/"+b+"/open-keys", nil, "never")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/staff", map[string]any{"username": "x"}, "never")
	notAllowed(menuKey, "GET", "/merchant/branches/"+b+"/events", nil, "never")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/hire/write", map[string]any{}, "never")
	notAllowed(menuKey, "GET", "/merchant/branches/"+b+"/orders", nil, "customer_contacts")
	notAllowed(menuKey, "GET", "/merchant/branches/"+b+"/members", nil, "customer_contacts")
	// money a key may move needs 动钱 on it; the rest it never moves (§6.6)
	notAllowed(deskKey, "POST", "/merchant/orders/"+oid+"/refunds", map[string]any{}, "money_off")
	notAllowed(deskKey, "POST", "/merchant/branches/"+b+"/topups", map[string]any{}, "money_off")
	notAllowed(deskKey, "POST", "/merchant/branches/"+b+"/staff-orders", map[string]any{"adjust": map[string]any{"percent_bp": 9000}}, "money_off")
	notAllowed(deskKey, "PUT", "/merchant/orders/"+oid+"/payment", map[string]any{}, "money")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/stock/receipts", map[string]any{"pay": map[string]any{"way": "cash", "amount": 100}}, "money")
	// a field is the handler's whatever its case, as the binding reads it
	// (review a8647ba B-1: "Pay" paid the supplier 100.00 from the till)
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/stock/receipts", map[string]any{"Pay": map[string]any{"way": "cash", "amount": 100}}, "money")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/stock/receipts", map[string]any{"pay": nil, "PAY": map[string]any{"way": "cash"}}, "money")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/stock/receipts", map[string]any{"Staff_Request_ID": 1}, "money")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/stock/returns", map[string]any{"Refund": map[string]any{"way": "cash"}}, "money")
	notAllowed(menuKey, "POST", "/merchant/branches/"+b+"/parcel/shipments/1/hand-over", map[string]any{"ADJUST": map[string]any{"percent_bp": 9000}}, "money")
	notAllowed(deskKey, "POST", "/merchant/branches/"+b+"/staff-orders", map[string]any{"Adjust": map[string]any{"percent_bp": 9000}}, "money_off")
	notAllowed(deskKey, "POST", "/merchant/orders/"+oid+"/accept", map[string]any{}, "approval", "X-Approval", "123456")

	// what the key's permissions allow, and no more; another merchant's
	// store is not there
	l := c.want(200, "", "GET", "/merchant/branches/"+b+"/orders", nil, as(deskKey)...)
	if raw, _ := json.Marshal(l); !strings.Contains(string(raw), oid) {
		t.Fatalf("the desk's orders: %s", raw)
	}
	c.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/cancel", map[string]any{"reason": "x"}, as(deskKey)...)
	c.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/merchant/branches/%d/orders", other.branchID), nil, as(deskKey)...)
	c.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b+"/stock", nil, as(menuKey)...)
	o := c.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{}, as(deskKey)...)
	if o["acceptance_status"] != "accepted" {
		t.Fatalf("accepted at the back office: %v", o)
	}
	moneyOK(t, "accepted by a key at the back office", mustID(oid))
	var by string
	if err := a.DB.QueryRow(ctx, `SELECT u.display_name FROM audit_logs x JOIN users u ON u.id = x.actor_id
		WHERE x.order_id=$1 AND x.action='order.accepted'`, mustID(oid)).Scan(&by); err != nil || !strings.HasPrefix(by, "接口：") {
		t.Fatalf("accepted by %q %v", by, err)
	}

	// a cookie of a person does not lend its rights to a key's call
	person := login(t, f.owner)
	person.want(403, "KEY_NOT_ALLOWED", "GET", "/merchant/branches/"+b+"/orders", nil, "Authorization", "Bearer "+menuKey)

	// the calls are the key's, in its records, under the back office's routes
	httpSrv.OpenStats.Flush(ctx)
	var routes []string
	if err := a.DB.QueryRow(ctx, `SELECT array_agg(DISTINCT route ORDER BY route) FROM open_api_requests WHERE key_id=$1`,
		menuID).Scan(&routes); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(routes, " "), "/api/v1/merchant/branches/:bid/items/:id") {
		t.Fatalf("records: %v", routes)
	}
}

func mustID(s string) int64 {
	var id int64
	fmt.Sscan(s, &id)
	return id
}

func TestOpenOrderWritesHTTP(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderHandle, app.PermOrderCancel}})
	_, viewer := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	erp := newOpenCall(t, token)
	cust := verifiedCustomer(t)
	id := pickupOrder(t, f, cust)
	path := fmt.Sprintf("/orders/%d", id)

	// every write needs its Idempotency-Key
	erp.write(422, "VALIDATION", "POST", path+"/accept", map[string]any{})
	erp.write(422, "VALIDATION", "POST", path+"/accept", map[string]any{}, "Idempotency-Key", strings.Repeat("k", 101))
	// a key without the permission is told which it lacks
	_, out, _ := newOpenCall(t, viewer).write(403, "FORBIDDEN", "POST", path+"/accept", map[string]any{}, "Idempotency-Key", uniq("k"))
	if fmt.Sprint(out["error"].(map[string]any)["details"]) != "map[permissions:[order.handle]]" {
		t.Fatalf("lacks: %v", out)
	}
	newOpenCall(t, token).write(404, "NOT_FOUND", "POST", fmt.Sprintf("/orders/%d/accept", pickupOrder(t, other, cust)), map[string]any{},
		"Idempotency-Key", uniq("k"))

	// accepted once; the same key again answers the same, marked replayed;
	// the same key with another body is a mistake
	k1 := uniq("k")
	h, out, raw := erp.write(200, "", "POST", path+"/accept", map[string]any{"expected_version": 0}, "Idempotency-Key", k1)
	d := out["data"].(map[string]any)
	if d["acceptance_status"] != "accepted" || d["id"] != fmt.Sprint(id) || h.Get("Idempotent-Replayed") != "" {
		t.Fatalf("accepted: %s", raw)
	}
	moneyOK(t, "accepted", id)
	h2, _, raw2 := erp.write(200, "", "POST", path+"/accept", map[string]any{"expected_version": 0}, "Idempotency-Key", k1)
	if h2.Get("Idempotent-Replayed") != "true" || !bytes.Equal(raw, raw2) {
		t.Fatalf("replayed: %s / %s", h2, raw2)
	}
	erp.write(409, "IDEMPOTENCY_CONFLICT", "POST", path+"/accept", map[string]any{"expected_version": 3}, "Idempotency-Key", k1)
	// another route keeps its own keys
	_, rej, _ := erp.write(409, "INVALID_STATE", "POST", path+"/reject", map[string]any{"reason": "忙"}, "Idempotency-Key", k1)
	// what was refused once is answered the same, without trying again
	h3, rej2, _ := erp.write(409, "INVALID_STATE", "POST", path+"/reject", map[string]any{"reason": "忙"}, "Idempotency-Key", k1)
	if h3.Get("Idempotent-Replayed") != "true" || fmt.Sprint(rej) != fmt.Sprint(rej2) {
		t.Fatalf("a 409 again: %v", rej2)
	}

	// ready: a body that is not right is not kept, so the key can be used
	// with the right one
	k2 := uniq("k")
	erp.write(422, "VALIDATION", "POST", path+"/ready", map[string]any{"bags": 51}, "Idempotency-Key", k2)
	_, out, raw = erp.write(200, "", "POST", path+"/ready", map[string]any{"bags": 2}, "Idempotency-Key", k2)
	d = out["data"].(map[string]any)
	if d["packing_status"] != "packed" || d["fulfillment_status"] != "awaiting_pickup" {
		t.Fatalf("ready: %s", raw)
	}
	for _, l := range d["lines"].([]any) {
		if st := l.(map[string]any)["prep_status"]; st != nil && st != "ready" {
			t.Fatalf("a line not ready: %s", raw)
		}
	}
	moneyOK(t, "ready", id)
	_, out, _ = erp.write(200, "", "POST", path+"/handoff", nil, "Idempotency-Key", uniq("k"))
	if d = out["data"].(map[string]any); d["fulfillment_status"] != "picked_up" || d["payment_status"] != "paid" {
		t.Fatalf("picked up: %v", d)
	}
	moneyOK(t, "picked up", id)

	// another order: cancelled with a reason, rejected with one
	id2 := pickupOrder(t, f, cust)
	p2 := fmt.Sprintf("/orders/%d", id2)
	erp.write(422, "VALIDATION", "POST", p2+"/reject", map[string]any{}, "Idempotency-Key", uniq("k"))
	erp.write(200, "", "POST", p2+"/accept", nil, "Idempotency-Key", uniq("k"))
	erp.write(422, "VALIDATION", "POST", p2+"/cancel", map[string]any{"reason": " "}, "Idempotency-Key", uniq("k"))
	_, out, _ = erp.write(200, "", "POST", p2+"/cancel", map[string]any{"reason": "没货了"}, "Idempotency-Key", uniq("k"))
	if d = out["data"].(map[string]any); d["acceptance_status"] != "cancelled" || d["close_reason"] != "没货了" {
		t.Fatalf("cancelled: %v", d)
	}
	moneyOK(t, "cancelled", id2)
	id3 := pickupOrder(t, f, cust)
	_, out, _ = erp.write(200, "", "POST", fmt.Sprintf("/orders/%d/reject", id3), map[string]any{"reason": "太忙"}, "Idempotency-Key", uniq("k"))
	if d = out["data"].(map[string]any); d["acceptance_status"] != "rejected" {
		t.Fatalf("rejected: %v", d)
	}
	moneyOK(t, "rejected", id3)

	// the records say which call was a replay
	httpSrv.OpenStats.Flush(context.Background())
	var replays int
	if err := a.DB.QueryRow(context.Background(), `SELECT count(*) FROM open_api_requests WHERE idem_key=$1 AND replayed`, k1).
		Scan(&replays); err != nil || replays != 2 {
		t.Fatalf("replays: %d %v", replays, err)
	}

	// the description has the writes with their key and body
	_, _, doc := newOpenCall(t, "").do("GET", "/openapi.json")
	op := doc["paths"].(map[string]any)["/orders/{order}/cancel"].(map[string]any)["post"].(map[string]any)
	if op["requestBody"] == nil || !strings.Contains(fmt.Sprint(op["parameters"]), "Idempotency-Key") ||
		fmt.Sprint(op["x-hippo-permissions"]) != "[order.cancel]" {
		t.Fatalf("openapi: %v", op)
	}
}
