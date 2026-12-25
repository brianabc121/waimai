package httpapi_test

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"testing"
	"time"
)

// 推广金 over HTTP (docs/MALL_ADS_DESIGN.md §9, §10, §12): the owner sends a
// transfer in with its photo and asks money back; those who see the bills
// read the page; nobody of another merchant does; the platform confirms,
// pays back and takes back, each once per key, and moves money in out of
// the merchant's balance with a note on each side.
//
//	120.00 sent and confirmed: 推广金 120.00; 20.00 asked back and sent: 100.00
//	the payment back taken back: 120.00
func TestTgWalletOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, admin := login(t, f.owner), login(t, f.cashier), adminClient(t)
	stranger := login(t, newFixture(t).owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	wallet := base + "/tg/wallet"
	var pic bytes.Buffer
	noErr(t, jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 24, 24)), nil))

	// the platform's ways to be paid are the fees' own
	acc := map[string]any{"country": "PH", "title": uniq("BDO"), "holder": "Hippo Order Inc.", "account_no": "0012 3456 7890", "active": true}
	accID := admin.want(200, "", "POST", "/admin/fees/pay-accounts", acc)["account"].(map[string]any)["id"].(float64)

	// who may: the bills read, the owner pays; the platform's pages are its own
	desk.want(403, "FORBIDDEN", "GET", wallet, nil)
	stranger.want(404, "NOT_FOUND", "GET", wallet, nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", wallet, nil)
	for _, c := range []*client{newClient(t), owner} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tg/wallets", nil)
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tg/topups", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tg/topups/1/confirm", map[string]any{}, "Idempotency-Key", uniq("k"))
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tg/refunds/1/pay", map[string]any{}, "Idempotency-Key", uniq("k"))
	}
	page := owner.want(200, "", "GET", wallet, nil)
	if page["currency"] != "PHP" || len(page["wallets"].([]any)) != 0 || len(page["lines"].([]any)) != 0 {
		t.Fatalf("an empty 推广金: %v", page)
	}

	st, out := owner.postFile(base+"/fees/proofs", pic.Bytes())
	if st != 200 {
		t.Fatalf("the photo of the transfer: %d %v", st, out)
	}
	top := map[string]any{"amount": 12000, "account_id": accID, "paid_at": time.Now().Add(-time.Hour).Format(time.RFC3339), "ref_tail": "7Q2W",
		"proof_id": out["id"]}
	desk.want(403, "OWNER_ONLY", "POST", base+"/tg/topups", top, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", base+"/tg/topups", top) // no key
	key := uniq("k")
	p := owner.want(200, "", "POST", base+"/tg/topups", top, "Idempotency-Key", key)["topup"].(map[string]any)
	again := owner.want(200, "", "POST", base+"/tg/topups", top, "Idempotency-Key", key)["topup"].(map[string]any)
	if p["status"] != "submitted" || p["amount"].(float64) != 12000 || again["id"] != p["id"] || p["proof"] != true {
		t.Fatalf("sent in: %v / %v", p, again)
	}
	owner.want(409, "TG_PROOF_USED", "POST", base+"/tg/topups", top, "Idempotency-Key", uniq("k"))
	pid := p["id"].(float64)
	proof := fmt.Sprintf("/tg/topups/%.0f/proof", pid)
	if st, _, body := owner.raw(base + proof); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the store reads its photo: %d", st)
	}
	if st, _, _ := stranger.raw(base + proof); st != 404 {
		t.Fatalf("another merchant reads the photo: %d", st)
	}

	// the platform confirms it, once
	wl := admin.want(200, "", "GET", "/admin/tg/topups?status=submitted", nil)
	if wl["waiting"].(float64) < 1 {
		t.Fatalf("the platform's list: %v", wl)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/tg/topups?status=x", nil)
	if st, _, body := admin.raw("/admin" + proof); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the platform reads the photo: %d", st)
	}
	confirm := fmt.Sprintf("/admin/tg/topups/%.0f/confirm", pid)
	admin.want(422, "VALIDATION", "POST", confirm, map[string]any{}) // no key
	ck := uniq("k")
	c := admin.want(200, "", "POST", confirm, map[string]any{}, "Idempotency-Key", ck)["topup"].(map[string]any)
	admin.want(200, "", "POST", confirm, map[string]any{}, "Idempotency-Key", ck)
	admin.want(409, "TG_TOPUP_DECIDED", "POST", confirm, map[string]any{}, "Idempotency-Key", uniq("k"))
	if c["status"] != "confirmed" || c["confirmed"].(float64) != 12000 || c["decided_by"] == "" {
		t.Fatalf("confirmed: %v", c)
	}
	owner.want(409, "TG_TOPUP_DECIDED", "POST", fmt.Sprintf("%s/tg/topups/%.0f/withdraw", base, pid), nil)
	holds := func(step string, want float64) {
		t.Helper()
		ws := owner.want(200, "", "GET", wallet, nil)["wallets"].([]any)
		if len(ws) != 1 || ws[0].(map[string]any)["available"].(float64) != want {
			t.Fatalf("%s: the store reads %v, want %v", step, ws, want)
		}
	}
	holds("confirmed", 12000)
	if tp := owner.want(200, "", "GET", wallet, nil)["topups"].(map[string]any)["topups"].([]any); tp[0].(map[string]any)["decided_by"] != nil {
		t.Fatalf("the store sees which administrator: %v", tp)
	}

	// asked back by the owner, sent by the platform, taken back
	ask := map[string]any{"amount": 2000, "send_to": "BDO 林某 0012 3456 7890"}
	desk.want(403, "OWNER_ONLY", "POST", base+"/tg/refunds", ask, "Idempotency-Key", uniq("k"))
	owner.want(409, "TG_SHORT", "POST", base+"/tg/refunds", map[string]any{"amount": 12001, "send_to": "BDO 林某"}, "Idempotency-Key", uniq("k"))
	r := owner.want(200, "", "POST", base+"/tg/refunds", ask, "Idempotency-Key", uniq("k"))["refund"].(map[string]any)
	rid := r["id"].(float64)
	owner.want(409, "TG_REFUND_WAITING", "POST", base+"/tg/refunds", ask, "Idempotency-Key", uniq("k"))
	if rl := admin.want(200, "", "GET", "/admin/tg/refunds?status=asked", nil); rl["waiting"].(float64) < 1 {
		t.Fatalf("the platform's requests: %v", rl)
	}
	pay := fmt.Sprintf("/admin/tg/refunds/%.0f/pay", rid)
	admin.want(422, "VALIDATION", "POST", pay, map[string]any{"paid_on": time.Now().Format("2006-01-02")}, "Idempotency-Key", uniq("k"))
	paid := admin.want(200, "", "POST", pay, map[string]any{"paid_on": time.Now().Format("2006-01-02"), "transfer_ref": "BDO-55"},
		"Idempotency-Key", uniq("k"))["refund"].(map[string]any)
	if paid["status"] != "paid" || paid["paid"].(float64) != 2000 {
		t.Fatalf("paid back: %v", paid)
	}
	holds("20.00 paid back", 10000)
	revoke := fmt.Sprintf("/admin/tg/refunds/%.0f/revoke", rid)
	admin.want(422, "VALIDATION", "POST", revoke, map[string]any{}, "Idempotency-Key", uniq("k"))
	admin.want(200, "", "POST", revoke, map[string]any{"note": "转账没出去"}, "Idempotency-Key", uniq("k"))
	holds("the payment back taken back", 12000)

	// the platform's board: the merchant, its book, what waits
	var mid float64
	for _, w := range admin.want(200, "", "GET", "/admin/tg/wallets", nil)["wallets"].([]any) {
		if w.(map[string]any)["merchant_name"] != nil && w.(map[string]any)["available"].(float64) == 12000 {
			mid = w.(map[string]any)["merchant_id"].(float64)
		}
	}
	if mid == 0 {
		t.Fatal("the platform's board does not list the merchant")
	}
	// moved in out of the merchant's balance: both notes, at most what it holds
	mw := fmt.Sprintf("/admin/merchant-balances/%.0f/withdraw", mid)
	admin.want(422, "VALIDATION", "POST", mw, map[string]any{"currency": "PHP", "kind": "tg", "amount": 100, "note": "用于充值推广金"},
		"Idempotency-Key", uniq("k"))
	admin.want(409, "MB_SHORT", "POST", mw, map[string]any{"currency": "PHP", "kind": "tg", "amount": 100, "note": "用于充值推广金",
		"tg_note": "商家余额转入"}, "Idempotency-Key", uniq("k"))
	board := admin.want(200, "", "GET", fmt.Sprintf("/admin/tg/wallets?merchant_id=%.0f&currency=PHP", mid), nil)
	if len(board["wallets"].([]any)) != 1 || len(board["lines"].([]any)) != 3 {
		t.Fatalf("one merchant's book: %v", board)
	}
	// money the platform got itself
	admin.want(422, "VALIDATION", "POST", fmt.Sprintf("/admin/tg/merchants/%.0f/receipt", mid),
		map[string]any{"currency": "PHP", "amount": 500, "method": "现金"}, "Idempotency-Key", uniq("k"))
	admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/merchants/%.0f/receipt", mid),
		map[string]any{"currency": "PHP", "amount": 500, "method": "现金", "note": "业务员当面收"}, "Idempotency-Key", uniq("k"))
	holds("5.00 in cash", 12500)
	lines := owner.want(200, "", "GET", wallet, nil)["lines"].([]any)
	if len(lines) != 4 || lines[0].(map[string]any)["kind"] != "tg_pay" || lines[0].(map[string]any)["after"].(float64) != 12500 ||
		lines[0].(map[string]any)["by"] != nil {
		t.Fatalf("the store's lines: %v", lines)
	}
}
