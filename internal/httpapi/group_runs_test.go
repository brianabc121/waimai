package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"testing"
	"time"
)

// 商家拼单 over HTTP (docs/MERCHANT_GROUP_ORDER_DESIGN.md §14.3): the store
// starts one, anyone reads it by its link, a customer orders on it as on the
// store's page with group_run, the store closes it and the order is accepted.
func TestGroupRunOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, cashier, anon, cust := login(t, f.owner), login(t, f.cashier), newClient(t), verifiedCustomer(t)
	base := fmt.Sprintf("/merchant/branches/%d/group-runs", f.branchID)
	serve := time.Now().Add(3 * time.Hour).Truncate(time.Minute).UTC().Format(time.RFC3339)
	start := map[string]any{"mode": "pickup", "serve_at": serve, "min_order": 0, "note": "十二点取", "on_page": true}
	cashier.want(403, "FORBIDDEN", "POST", base, start)
	key := uniq("k")
	run := owner.want(200, "", "POST", base, start, "Idempotency-Key", key)
	again := owner.want(200, "", "POST", base, start, "Idempotency-Key", key)
	id, code := int64(run["id"].(float64)), run["code"].(string)
	if again["id"] != run["id"] || run["status"] != "open" || run["mode"] != "pickup" || len(code) != 8 {
		t.Fatalf("started: %v / %v", run, again)
	}
	if l := list(owner.want(200, "", "GET", base, nil), "runs"); len(l) != 1 {
		t.Fatalf("the store's runs: %v", l)
	}
	one := fmt.Sprintf("%s/%d", base, id)

	// its link, signed in or not
	l := anon.want(200, "", "GET", "/go-links/"+code, nil)
	if lr := l["run"].(map[string]any); l["seat"] != "run" || lr["note"] != "十二点取" || lr["slug"] != f.slug || lr["id"] != float64(id) || lr["my_token"] != nil {
		t.Fatalf("the run's link: %v", l)
	}
	// on the store's page (SJ17)
	if s := list(anon.want(200, "", "GET", "/stores/"+f.slug+"/runs", nil), "runs"); len(s) != 1 || s[0].(map[string]any)["code"] != code ||
		s[0].(map[string]any)["mode"] != "pickup" {
		t.Fatalf("the store's page: %v", s)
	}

	// an order on it
	q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"group_run": id, "service_type": "delivery", "zone_id": f.zoneID,
		"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})
	if q["service_type"] != "pickup" || q["run"].(map[string]any)["code"] != code {
		t.Fatalf("the quote of the run: %v", q)
	}
	placed := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann"}, "Idempotency-Key", uniq("k"))
	tok := placed["access_token"].(string)
	// the link takes them to their order; the order's page says which run and its number (SJ20, SJ21)
	if lr := cust.want(200, "", "GET", "/go-links/"+code, nil)["run"].(map[string]any); lr["my_token"] != tok || lr["my_run_no"] != 1.0 {
		t.Fatalf("the run's link to its customer: %v", lr)
	}
	if o := cust.want(200, "", "GET", "/customer/orders/"+tok, nil); o["run_no"] != 1.0 || o["run"].(map[string]any)["code"] != code ||
		o["run"].(map[string]any)["status"] != "open" || o["run_pay"] != nil {
		t.Fatalf("the order's page: run_no %v run %v run_pay %v", o["run_no"], o["run"], o["run_pay"])
	}
	if o := list(owner.want(200, "", "GET", one+"/orders", nil), "orders"); len(o) != 1 || o[0].(map[string]any)["run_no"] != 1.0 ||
		o[0].(map[string]any)["status"] != "pending" {
		t.Fatalf("the run's orders: %v", o)
	}
	cust.want(409, "RUN_ORDERED", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"group_run": id,
		"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})

	// the store closes it now: accepted
	owner.want(422, "VALIDATION", "POST", one+"/cancel", map[string]any{"reason": ""})
	if v := owner.want(200, "", "POST", one+"/close", nil); v["status"] != "closed" || v["orders"] != 1.0 {
		t.Fatalf("closed: %v", v)
	}
	if o := list(owner.want(200, "", "GET", one+"/orders", nil), "orders"); o[0].(map[string]any)["status"] != "accepted" {
		t.Fatalf("after closing: %v", o)
	}
	if s := list(anon.want(200, "", "GET", "/stores/"+f.slug+"/runs", nil), "runs"); len(s) != 0 {
		t.Fatalf("a closed run on the store's page: %v", s)
	}
	if o := cust.want(200, "", "GET", "/customer/orders/"+tok, nil); o["run"].(map[string]any)["status"] != "closed" {
		t.Fatalf("the order's page after closing: %v", o["run"])
	}
	owner.want(409, "RUN_CLOSED", "POST", one+"/close", nil)
	owner.want(409, "RUN_CLOSED", "PATCH", one, start)
}

// A run paid first over HTTP (SJ42–SJ47): the store puts up its GCash code,
// the customer reads it on the order's link, sends a screenshot, and the
// store says the transfer came.
func TestGroupRunPayOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, cashier, cust, other := login(t, f.owner), login(t, f.cashier), verifiedCustomer(t), verifiedCustomer(t)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID)
	noErr(t, err)
	var gcash int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM pay_channels WHERE country='PH' AND name='GCash'`).Scan(&gcash))
	var pic bytes.Buffer
	noErr(t, jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 24, 24)), nil))
	codes := fmt.Sprintf("/merchant/branches/%d/pay-codes", f.branchID)
	if st, _ := cashier.postFile(codes+"/files", pic.Bytes()); st != 403 {
		t.Fatalf("a cashier put up a code: %d", st)
	}
	st, up := owner.postFile(codes+"/files", pic.Bytes())
	if st != 200 {
		t.Fatalf("the code's picture: %d %v", st, up)
	}
	saved := owner.want(200, "", "PUT", fmt.Sprintf("%s/%d", codes, gcash), map[string]any{"file_id": up["id"], "holder": "河马小馆"})
	if c := list(saved, "codes"); len(c) == 0 {
		t.Fatalf("the codes: %v", saved)
	}
	if st, _, body := owner.raw(fmt.Sprintf("/merchant/branches/%d/pay-files/%.0f", f.branchID, up["id"])); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the code's picture back: %d", st)
	}

	base := fmt.Sprintf("/merchant/branches/%d/group-runs", f.branchID)
	serve := time.Now().Add(3 * time.Hour).Truncate(time.Minute).UTC().Format(time.RFC3339)
	run := owner.want(200, "", "POST", base, map[string]any{"mode": "pickup", "serve_at": serve, "pay": "first"}, "Idempotency-Key", uniq("k"))
	id := int64(run["id"].(float64))
	if run["pay"] != "first" {
		t.Fatalf("started: %v", run)
	}
	q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"group_run": id,
		"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})
	if q["run"].(map[string]any)["pay"] != "first" {
		t.Fatalf("the quote: %v", q["run"])
	}
	out := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann"}, "Idempotency-Key", uniq("k"))
	tok := out["access_token"].(string)
	o := cust.want(200, "", "GET", "/customer/orders/"+tok, nil)
	rp, _ := o["run_pay"].(map[string]any)
	if rp == nil || rp["due"] != o["totals"].(map[string]any)["total"] || len(rp["ways"].([]any)) != 1 {
		t.Fatalf("the order's link: %v", o["run_pay"])
	}
	pay := "/customer/orders/" + tok + "/run-pay"
	if st, _, body := cust.raw(fmt.Sprintf("%s/codes/%d", pay, gcash)); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the code on the order's link: %d", st)
	}
	if st, _, _ := other.raw(fmt.Sprintf("%s/codes/%d", pay, gcash)); st != 403 {
		t.Fatalf("someone else read the code: %d", st)
	}
	st, shot := cust.postFile(pay+"/proofs", pic.Bytes())
	if st != 200 {
		t.Fatalf("the screenshot: %d %v", st, shot)
	}
	o = cust.want(200, "", "POST", pay, map[string]any{"channel_id": gcash, "proof_id": shot["id"], "ref": "GC-1", "amount": rp["due"]})
	if c := o["run_pay"].(map[string]any)["claim"].(map[string]any); c["status"] != "submitted" || c["method"] != "GCash" {
		t.Fatalf("sent: %v", c)
	}
	rows := list(owner.want(200, "", "GET", fmt.Sprintf("%s/%d/orders", base, id), nil), "orders")
	row := rows[0].(map[string]any)
	claim := row["claim"].(map[string]any)
	if st, _, body := owner.raw(fmt.Sprintf("/merchant/branches/%d/pay-files/%.0f", f.branchID, claim["file_id"])); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the screenshot to the store: %d", st)
	}
	oid := int64(row["order_id"].(float64))
	cashier.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/%d/orders/%d/pay", base, id, oid), map[string]any{"ok": true})
	// the word is of the transfer looked at: which one goes with it
	owner.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/%d/orders/%d/pay", base, id, oid), map[string]any{"ok": true})
	owner.want(409, "RUN_PAY_OTHER", "POST", fmt.Sprintf("%s/%d/orders/%d/pay", base, id, oid), map[string]any{"ok": true, "claim": 1 << 40})
	after := list(owner.want(200, "", "POST", fmt.Sprintf("%s/%d/orders/%d/pay", base, id, oid), map[string]any{"ok": true, "claim": claim["id"]}), "orders")
	if r := after[0].(map[string]any); r["paid"] != true || r["claim"].(map[string]any)["status"] != "confirmed" {
		t.Fatalf("seen: %v", r)
	}
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/%d", codes, gcash), nil)
}
