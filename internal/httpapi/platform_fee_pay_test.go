package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// feeDelivered places the fixture's tea in the mall and takes it to the
// door: 69.00 × 5% = 3.45 of platform fee owed by the store's merchant.
func feeDelivered(t *testing.T, f *fixture) (orderID, merchantID int64) {
	t.Helper()
	return feeDeliveredTo(t, f, verifiedCustomer(t))
}

// feeDeliveredTo is feeDelivered for a customer the caller signed in.
func feeDeliveredTo(t *testing.T, f *fixture, c *client) (orderID, merchantID int64) {
	t.Helper()
	ctx := context.Background()
	id, _ := f.order(t, c)
	staff := app.Actor{Type: "staff", ID: 1}
	o, err := a.Accept(ctx, id, 0, staff)
	noErr(t, err)
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, id, 1, o.ManifestVersion, staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.riderID, staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, f.riderID)
	noErr(t, err)
	_, err = checkedHandoff(a, ctx, id, staff)
	noErr(t, err)
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, f.riderID, o.Totals.Total)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchantID))
	return id, merchantID
}

// Paying the platform's fees over HTTP (docs/PLATFORM_FEE_DESIGN.md §4.7):
// the owner sends a payment in with its photo, those who see the bills read
// it, nobody of another merchant does; the platform confirms, takes back,
// writes its own receipts and changes, each once per key.
//
//	owed 3.45; 3.45 sent and confirmed: 0
//	the platform writes 10.00 in cash: −10.00 (paid ahead); pays 4.00 back: −6.00; corrects by +1.00: −5.00
//	the first payment taken back: −5.00 + 3.45 = −1.55
func TestPlatformFeePayOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, admin := login(t, f.owner), login(t, f.cashier), adminClient(t)
	stranger := login(t, newFixture(t).owner)
	orderID, merchant := feeDelivered(t, f)
	base := fmt.Sprintf("/merchant/branches/%d/fees", f.branchID)
	mURL := fmt.Sprintf("/admin/fees/merchants/%d", merchant)
	due := func(step string, want float64) {
		t.Helper()
		if got := owner.want(200, "", "GET", base, nil)["books"].([]any)[0].(map[string]any)["due"].(float64); got != want {
			t.Fatalf("%s: the store reads %v owed, want %v", step, got, want)
		}
	}
	due("delivered", 345)
	var pic bytes.Buffer
	noErr(t, jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 24, 24)), nil))

	// the platform sets where it is paid; nobody else does
	acc := map[string]any{"country": "PH", "title": uniq("GCash"), "holder": "Hippo Order Inc.", "account_no": "0917 000 0000", "active": true}
	for _, c := range []*client{newClient(t), owner} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/fees/pay-accounts", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/fees/pay-accounts", acc)
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/fees/payments", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/fees/payments/1/confirm", map[string]any{}, "Idempotency-Key", uniq("k"))
		c.want(401, "UNAUTHENTICATED", "POST", mURL+"/waive", map[string]any{}, "Idempotency-Key", uniq("k"))
		c.want(401, "UNAUTHENTICATED", "POST", mURL+"/receipt", map[string]any{}, "Idempotency-Key", uniq("k"))
		if st, _ := c.postFile("/admin/fees/files", pic.Bytes()); st != 401 {
			t.Fatalf("a picture put on the platform by someone else: %d", st)
		}
	}
	accID := admin.want(200, "", "POST", "/admin/fees/pay-accounts", acc)["account"].(map[string]any)["id"].(float64)
	st, out := admin.postFile("/admin/fees/files", pic.Bytes())
	if st != 200 {
		t.Fatalf("the code's picture: %d %v", st, out)
	}
	acc["qr_file"] = out["id"]
	saved := admin.want(200, "", "POST", fmt.Sprintf("/admin/fees/pay-accounts/%.0f", accID), acc)["account"].(map[string]any)
	if saved["qr"] != true || saved["currency"] != "PHP" {
		t.Fatalf("the account with its code: %v", saved)
	}
	if st, _, body := admin.raw(fmt.Sprintf("/admin/fees/pay-accounts/%.0f/qr", accID)); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the platform reads the code: %d", st)
	}
	if st, _, _ := admin.raw(fmt.Sprintf("/admin/fees/files/%.0f", out["id"].(float64))); st != 200 {
		t.Fatalf("the platform reads the picture it put: %d", st)
	}
	if l := admin.want(200, "", "GET", "/admin/fees/pay-accounts", nil)["accounts"].([]any); len(l) < 1 {
		t.Fatalf("the platform's accounts: %v", l)
	}

	// the store: those who see the bills read; the owner pays
	for _, url := range []string{base + "/pay-accounts", base + "/payments", base + "/statements"} {
		desk.want(403, "FORBIDDEN", "GET", url, nil)
		stranger.want(404, "NOT_FOUND", "GET", url, nil)
		newClient(t).want(401, "UNAUTHENTICATED", "GET", url, nil)
	}
	shown := owner.want(200, "", "GET", base+"/pay-accounts", nil)["accounts"].([]any)
	var found bool
	for _, x := range shown {
		found = found || x.(map[string]any)["id"].(float64) == accID
	}
	if !found {
		t.Fatalf("the store is not shown the account: %v", shown)
	}
	if st, _, body := owner.raw(fmt.Sprintf("%s/pay-accounts/%.0f/qr", base, accID)); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the store reads the code: %d", st)
	}
	if st, _ := desk.postFile(base+"/proofs", pic.Bytes()); st != 403 {
		t.Fatalf("a cashier put a photo of a transfer: %d", st)
	}
	if st, o := owner.postFile(base+"/proofs", []byte("not a picture")); st != 422 {
		t.Fatalf("a photo that is none: %d %v", st, o)
	}
	st, out = owner.postFile(base+"/proofs", pic.Bytes())
	if st != 200 {
		t.Fatalf("the photo of the transfer: %d %v", st, out)
	}
	pay := map[string]any{"amount": 345, "account_id": accID, "paid_at": time.Now().Add(-time.Hour).Format(time.RFC3339), "ref_tail": "9F3K",
		"proof_id": out["id"]}
	desk.want(403, "OWNER_ONLY", "POST", base+"/payments", pay, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", base+"/payments", pay) // no key
	key := uniq("k")
	p := owner.want(200, "", "POST", base+"/payments", pay, "Idempotency-Key", key)["payment"].(map[string]any)
	again := owner.want(200, "", "POST", base+"/payments", pay, "Idempotency-Key", key)["payment"].(map[string]any)
	pid := p["id"].(float64)
	if p["status"] != "submitted" || p["amount"].(float64) != 345 || p["due_then"].(float64) != 345 || again["id"] != p["id"] || p["proof"] != true {
		t.Fatalf("sent in: %v / %v", p, again)
	}
	due("sent in, not booked", 345)
	if b := owner.want(200, "", "GET", base, nil)["books"].([]any)[0].(map[string]any); b["waiting"].(float64) != 1 || b["waiting_amount"].(float64) != 345 {
		t.Fatalf("the page while it waits: %v", b)
	}
	if l := owner.want(200, "", "GET", base+"/payments", nil)["payments"].([]any); len(l) != 1 || l[0].(map[string]any)["decided_by"] != nil {
		t.Fatalf("the store's payments: %v", l)
	}
	proof := fmt.Sprintf("/payments/%.0f/proof", pid)
	if st, _, body := owner.raw(base + proof); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the store reads its photo: %d", st)
	}
	if st, _, _ := stranger.raw(base + proof); st != 404 {
		t.Fatalf("another merchant reads the photo: %d", st)
	}

	// the platform decides
	wl := admin.want(200, "", "GET", fmt.Sprintf("/admin/fees/payments?status=submitted&merchant_id=%d", merchant), nil)
	if l := wl["payments"].([]any); len(l) != 1 || l[0].(map[string]any)["id"].(float64) != pid || wl["waiting"].(float64) < 1 {
		t.Fatalf("the platform's list: %v", wl)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/fees/payments?status=x", nil)
	if st, _, body := admin.raw("/admin/fees" + proof); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the platform reads the photo: %d", st)
	}
	confirm := fmt.Sprintf("/admin/fees/payments/%.0f/confirm", pid)
	admin.want(422, "VALIDATION", "POST", confirm, map[string]any{}) // no key
	ck := uniq("k")
	c := admin.want(200, "", "POST", confirm, map[string]any{}, "Idempotency-Key", ck)["payment"].(map[string]any)
	admin.want(200, "", "POST", confirm, map[string]any{}, "Idempotency-Key", ck)
	admin.want(409, "FEE_PAY_DECIDED", "POST", confirm, map[string]any{}, "Idempotency-Key", uniq("k"))
	if c["status"] != "confirmed" || c["confirmed"].(float64) != 345 || c["decided_by"] == "" {
		t.Fatalf("confirmed: %v", c)
	}
	due("confirmed", 0)
	owner.want(409, "FEE_PAY_DECIDED", "POST", fmt.Sprintf("%s/payments/%.0f/withdraw", base, pid), nil)
	lines := owner.want(200, "", "GET", base+"/lines", nil)["lines"].([]any)
	if len(lines) != 2 || lines[0].(map[string]any)["kind"] != "fee_pay" || lines[0].(map[string]any)["amount"].(float64) != -345 ||
		lines[0].(map[string]any)["due_after"].(float64) != 0 {
		t.Fatalf("the lines after the payment: %v", lines)
	}
	sts := owner.want(200, "", "GET", base+"/statements", nil)["statements"].([]any)
	if s0 := sts[0].(map[string]any); len(sts) != 1 || s0["charged"].(float64) != 345 || s0["paid"].(float64) != 345 || s0["closing"].(float64) != 0 || s0["open"] != true {
		t.Fatalf("the month's statement: %v", sts)
	}

	// the platform's own hand: a receipt, part of it paid back, a correction
	change := func(what string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return admin.want(status, code, "POST", mURL+"/"+what, body, "Idempotency-Key", uniq("k"))
	}
	admin.want(422, "VALIDATION", "POST", mURL+"/receipt", map[string]any{"currency": "PHP", "amount": 1000, "method": "现金", "note": "业务员收的"})
	rc := change("receipt", map[string]any{"currency": "PHP", "amount": 1000, "method": "现金", "note": "业务员收的"}, 200, "")["payment"].(map[string]any)
	if rc["source"] != "platform" || rc["status"] != "confirmed" {
		t.Fatalf("the platform's receipt: %v", rc)
	}
	due("10.00 in cash", -1000)
	change("waive", map[string]any{"currency": "PHP", "amount": 1, "note": "预存的不用减"}, 409, "FEE_WAIVE_OVER")
	change("refund", map[string]any{"currency": "PHP", "amount": 400}, 422, "VALIDATION") // no reason
	change("refund", map[string]any{"currency": "PHP", "amount": 1001, "note": "多退"}, 409, "FEE_REFUND_OVER")
	after := change("refund", map[string]any{"currency": "PHP", "amount": 400, "note": "商户要回一部分"}, 200, "")
	if after["books"].([]any)[0].(map[string]any)["due"].(float64) != -600 {
		t.Fatalf("after 4.00 was paid back: %v", after)
	}
	change("adjust", map[string]any{"currency": "PHP", "amount": 100, "note": "一张单漏记"}, 200, "")
	due("corrected by 1.00", -500)
	change("adjust", map[string]any{"currency": "PHP", "amount": -446, "note": "冲得比记的还多"}, 409, "FEE_ADJUST_OVER")
	admin.want(404, "NOT_FOUND", "POST", "/admin/fees/merchants/999999999/waive", map[string]any{"currency": "PHP", "amount": 1, "note": "没有这个商户"},
		"Idempotency-Key", uniq("k"))
	if ast := admin.want(200, "", "GET", mURL+"/statements?currency=PHP", nil)["statements"].([]any); len(ast) != 1 ||
		ast[0].(map[string]any)["closing"].(float64) != -500 || ast[0].(map[string]any)["adjusted"].(float64) != 100 {
		t.Fatalf("the platform reads the month: %v", ast)
	}

	// the first payment was confirmed by mistake: taken back, once, with why
	revoke := fmt.Sprintf("/admin/fees/payments/%.0f/revoke", pid)
	admin.want(422, "VALIDATION", "POST", revoke, map[string]any{}, "Idempotency-Key", uniq("k"))
	rk := uniq("k")
	r := admin.want(200, "", "POST", revoke, map[string]any{"note": "是别家的转账"}, "Idempotency-Key", rk)["payment"].(map[string]any)
	admin.want(200, "", "POST", revoke, map[string]any{"note": "是别家的转账"}, "Idempotency-Key", rk)
	if r["status"] != "revoked" {
		t.Fatalf("taken back: %v", r)
	}
	due("the payment taken back", -155)

	// one sent back by the platform, one withdrawn by the owner: neither is booked
	send := func() float64 {
		t.Helper()
		st, out := owner.postFile(base+"/proofs", pic.Bytes())
		if st != 200 {
			t.Fatalf("a photo: %d %v", st, out)
		}
		pay["proof_id"] = out["id"]
		return owner.want(200, "", "POST", base+"/payments", pay, "Idempotency-Key", uniq("k"))["payment"].(map[string]any)["id"].(float64)
	}
	p2 := send()
	admin.want(422, "VALIDATION", "POST", fmt.Sprintf("/admin/fees/payments/%.0f/reject", p2), map[string]any{})
	if j := admin.want(200, "", "POST", fmt.Sprintf("/admin/fees/payments/%.0f/reject", p2), map[string]any{"note": "没有这笔转账"})["payment"].(map[string]any); j["status"] != "rejected" {
		t.Fatalf("sent back: %v", j)
	}
	p3 := send()
	stranger.want(404, "NOT_FOUND", "POST", fmt.Sprintf("%s/payments/%.0f/withdraw", base, p3), nil)
	desk.want(403, "OWNER_ONLY", "POST", fmt.Sprintf("%s/payments/%.0f/withdraw", base, p3), nil)
	if w := owner.want(200, "", "POST", fmt.Sprintf("%s/payments/%.0f/withdraw", base, p3), nil)["payment"].(map[string]any); w["status"] != "withdrawn" {
		t.Fatalf("withdrawn: %v", w)
	}
	due("sent back and withdrawn", -155)
	admin.want(404, "NOT_FOUND", "POST", "/admin/fees/payments/999999999/confirm", map[string]any{}, "Idempotency-Key", uniq("k"))

	if bad, err := a.CheckOrderMoney(ctx, orderID); err != nil || bad != nil {
		t.Fatalf("the order after it all: %v %v", bad, err)
	}
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	for _, b := range bad {
		if bytes.Contains([]byte(b), []byte(fmt.Sprintf("merchant %d's platform fees", merchant))) || bytes.Contains([]byte(b), []byte("W65")) ||
			bytes.Contains([]byte(b), []byte("W67")) {
			t.Fatalf("the books after it all: %v", b)
		}
	}
}
