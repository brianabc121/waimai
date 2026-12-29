package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"
)

// 个人推广金 over HTTP (docs/LISTING_ADS_DESIGN.md §8.2, §9.2): a person
// sends a transfer in with its photo and the account they paid from, and
// asks what is left back; nobody else reads it; the platform confirms, opens
// the account paid from, pays back and takes back, each once per key.
//
//	150.00 sent and confirmed: 150.00; all of it asked back and sent: 0
func TestTgcWalletOverHTTP(t *testing.T) {
	me, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	var pic bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(3, 5, color.RGBA{uint8(time.Now().UnixNano()), uint8(time.Now().UnixNano() >> 8), 7, 255})
	noErr(t, jpeg.Encode(&pic, img, &jpeg.Options{Quality: 100}))
	acc := map[string]any{"country": "PH", "title": uniq("GCash"), "holder": "Hippo Order Inc.", "account_no": "0917 000 1234", "active": true}
	accID := admin.want(200, "", "POST", "/admin/fees/pay-accounts", acc)["account"].(map[string]any)["id"].(float64)

	// who may: the person themself, signed in by phone; the platform's pages are its own
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/tg/wallet", nil)
	for _, c := range []*client{newClient(t), me} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tgc/wallets", nil)
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tgc/topups", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tgc/topups/1/confirm", map[string]any{}, "Idempotency-Key", uniq("k"))
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tgc/topups/1/payer", nil)
	}
	page := me.want(200, "", "GET", "/customer/tg/wallet", nil)
	if page["currency"] != "PHP" || len(page["wallets"].([]any)) != 0 || page["limits"].(map[string]any)["cap"].(float64) != 2000000 {
		t.Fatalf("an empty 个人推广金: %v", page)
	}

	st, out := me.postFile("/customer/tg/files", pic.Bytes())
	if st != 200 {
		t.Fatalf("the photo of the transfer: %d %v", st, out)
	}
	top := map[string]any{"amount": 15000, "account_id": accID, "paid_at": time.Now().Add(-time.Hour).Format(time.RFC3339), "ref_tail": "6620",
		"payer": "Maya 0918-777-1357", "proof_id": out["id"]}
	me.want(422, "VALIDATION", "POST", "/customer/tg/topups", top) // no key
	other.want(422, "VALIDATION", "POST", "/customer/tg/topups", top, "Idempotency-Key", uniq("k"))
	key := uniq("k")
	p := me.want(200, "", "POST", "/customer/tg/topups", top, "Idempotency-Key", key)["topup"].(map[string]any)
	again := me.want(200, "", "POST", "/customer/tg/topups", top, "Idempotency-Key", key)["topup"].(map[string]any)
	if p["status"] != "submitted" || p["amount"].(float64) != 15000 || again["id"] != p["id"] || p["payer_tail"] != "1357" {
		t.Fatalf("sent in: %v / %v", p, again)
	}
	if _, has := p["payer"]; has {
		t.Fatalf("the account paid from comes back in the clear: %v", p)
	}
	me.want(409, "TG_SHOT_USED", "POST", "/customer/tg/topups", top, "Idempotency-Key", uniq("k"))
	pid := p["id"].(float64)
	proof := fmt.Sprintf("/tg/topups/%.0f/proof", pid)
	if st, _, body := me.raw("/customer" + proof); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the person reads their photo: %d", st)
	}
	if st, _, _ := other.raw("/customer" + proof); st != 404 {
		t.Fatalf("another person reads the photo: %d", st)
	}

	// the platform confirms it once, and opens the account paid from
	if wl := admin.want(200, "", "GET", "/admin/tgc/topups?status=submitted", nil); wl["waiting"].(float64) < 1 {
		t.Fatalf("the platform's list: %v", wl)
	}
	if st, _, body := admin.raw("/admin/tgc" + proof[3:]); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the platform reads the photo: %d", st)
	}
	if payer := admin.want(200, "", "GET", fmt.Sprintf("/admin/tgc/topups/%.0f/payer", pid), nil); payer["payer"] != "Maya 0918-777-1357" {
		t.Fatalf("the account paid from: %v", payer)
	}
	confirm := fmt.Sprintf("/admin/tgc/topups/%.0f/confirm", pid)
	admin.want(422, "VALIDATION", "POST", confirm, map[string]any{}) // no key
	ck := uniq("k")
	c := admin.want(200, "", "POST", confirm, map[string]any{}, "Idempotency-Key", ck)["topup"].(map[string]any)
	admin.want(200, "", "POST", confirm, map[string]any{}, "Idempotency-Key", ck)
	admin.want(409, "TG_TOPUP_DECIDED", "POST", confirm, map[string]any{}, "Idempotency-Key", uniq("k"))
	if c["status"] != "confirmed" || c["confirmed"].(float64) != 15000 {
		t.Fatalf("confirmed: %v", c)
	}
	holds := func(step string, want float64) {
		t.Helper()
		ws := me.want(200, "", "GET", "/customer/tg/wallet", nil)["wallets"].([]any)
		if len(ws) != 1 || ws[0].(map[string]any)["available"].(float64) != want {
			t.Fatalf("%s: the person reads %v, want %v", step, ws, want)
		}
	}
	holds("confirmed", 15000)
	if theirs := other.want(200, "", "GET", "/customer/tg/wallet", nil); len(theirs["wallets"].([]any)) != 0 {
		t.Fatalf("another person's page: %v", theirs)
	}
	// the month's bill (个人的月账单): one's own; the platform's by whom
	bill := me.want(200, "", "GET", "/customer/tg/bill?currency=PHP", nil)
	if book := bill["book"].(map[string]any); book["paid"].(float64) != 15000 || book["after"].(float64) != 15000 || book["journals"].(float64) != 1 {
		t.Fatalf("the person's bill: %v", bill)
	}
	if theirs := other.want(200, "", "GET", "/customer/tg/bill?currency=PHP", nil); theirs["book"].(map[string]any)["journals"].(float64) != 0 {
		t.Fatalf("another person's bill: %v", theirs)
	}
	me.want(422, "VALIDATION", "GET", "/customer/tg/bill?month=12-2026", nil)
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/tg/bill", nil)
	me.want(401, "UNAUTHENTICATED", "GET", "/admin/tgc/bill?customer_id=1", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/tgc/bill", nil)

	// all of it asked back, to the account paid from, sent by the platform
	me.want(409, "TG_SHORT", "POST", "/customer/tg/refunds", map[string]any{"currency": "PHP", "amount": 15001}, "Idempotency-Key", uniq("k"))
	r := me.want(200, "", "POST", "/customer/tg/refunds", map[string]any{"currency": "PHP"}, "Idempotency-Key", uniq("k"))["refund"].(map[string]any)
	if r["amount"].(float64) != 15000 || r["payer_tail"] != "1357" || r["status"] != "asked" {
		t.Fatalf("asked back: %v", r)
	}
	me.want(409, "TG_REFUND_WAITING", "POST", "/customer/tg/refunds", map[string]any{"currency": "PHP", "amount": 100}, "Idempotency-Key", uniq("k"))
	if rl := admin.want(200, "", "GET", "/admin/tgc/refunds?status=asked", nil); rl["waiting"].(float64) < 1 {
		t.Fatalf("the platform's requests: %v", rl)
	}
	pay := fmt.Sprintf("/admin/tgc/refunds/%.0f/pay", r["id"].(float64))
	admin.want(422, "VALIDATION", "POST", pay, map[string]any{"paid_on": time.Now().Format("2006-01-02")}, "Idempotency-Key", uniq("k"))
	paid := admin.want(200, "", "POST", pay, map[string]any{"paid_on": time.Now().Format("2006-01-02"), "transfer_ref": "GC-77"},
		"Idempotency-Key", uniq("k"))["refund"].(map[string]any)
	if paid["status"] != "paid" || paid["paid"].(float64) != 15000 {
		t.Fatalf("paid back: %v", paid)
	}
	holds("all of it paid back", 0)
	lines := me.want(200, "", "GET", "/customer/tg/wallet", nil)["lines"].([]any)
	if len(lines) != 2 || lines[0].(map[string]any)["kind"] != "tgc_refund" || lines[1].(map[string]any)["kind"] != "tgc_pay" {
		t.Fatalf("the person's lines: %v", lines)
	}
	// the platform's limits: a top-up within them, the cap at least one
	admin.want(422, "VALIDATION", "PUT", "/admin/tgc/limits", map[string]any{"currency": "PHP", "topup_min": 500, "topup_max": 100, "cap": 100,
		"min_daily": 2000})
}

// 推一推 over HTTP (§9.2, §9.4): the person's own pages and the platform's,
// each to whom it is; one not of the person's is not found; a 推一推 asks
// an Idempotency-Key; the platform's lists and its categories of 二手.
func TestTgBoostsOverHTTP(t *testing.T) {
	me, admin := verifiedCustomer(t), adminClient(t)
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/tg/boosts", nil)
	for _, c := range []*client{newClient(t), me} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tgc/boosts", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tgc/blocks", map[string]any{})
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tgc/clicks/1/back", map[string]any{"note": "无效"}, "Idempotency-Key", uniq("k"))
		c.want(401, "UNAUTHENTICATED", "PUT", "/admin/tg/market-cats", map[string]any{})
	}
	if l := me.want(200, "", "GET", "/customer/tg/boosts", nil); len(l["boosts"].([]any)) != 0 || l["more"] != false {
		t.Fatalf("no 推一推 yet: %v", l)
	}
	if l := me.want(200, "", "GET", "/customer/tg/clicks", nil); len(l["clicks"].([]any)) != 0 {
		t.Fatalf("no clicks yet: %v", l)
	}
	me.want(404, "NOT_FOUND", "GET", "/customer/tg/boosts/offer?target_kind=market&ref=999999999", nil)
	// a job may be promoted since the third batch: one not theirs is not found; a store is no listing
	me.want(404, "NOT_FOUND", "GET", "/customer/tg/boosts/offer?target_kind=job&ref=999999999", nil)
	me.want(422, "VALIDATION", "GET", "/customer/tg/boosts/offer?target_kind=store&ref=1", nil)
	in := map[string]any{"target_kind": "market", "ref": "999999999", "daily": 2000, "days": 3, "bid": 80}
	me.want(422, "VALIDATION", "POST", "/customer/tg/boosts", in) // no key
	me.want(404, "NOT_FOUND", "POST", "/customer/tg/boosts", in, "Idempotency-Key", uniq("k"))
	me.want(404, "NOT_FOUND", "POST", "/customer/tg/boosts/999999999/stop", map[string]any{})
	me.want(404, "NOT_FOUND", "POST", "/customer/tg/clicks/999999999/appeal", map[string]any{"note": "点错了"})

	admin.want(200, "", "GET", "/admin/tgc/boosts", nil)
	admin.want(200, "", "GET", "/admin/tgc/clicks", nil)
	admin.want(200, "", "GET", "/admin/tgc/appeals", nil)
	admin.want(200, "", "GET", "/admin/tgc/blocks", nil)
	// who it is, before they are barred (review bea0966 F25a-27)
	c0 := newClient(t)
	c0.want(401, "UNAUTHENTICATED", "GET", "/admin/tgc/people/1", nil)
	admin.want(404, "NOT_FOUND", "GET", "/admin/tgc/people/999999999", nil)
	var cid int64
	noErr(t, a.DB.QueryRow(context.Background(), `SELECT max(id) FROM customers`).Scan(&cid))
	if p := admin.want(200, "", "GET", fmt.Sprintf("/admin/tgc/people/%d", cid), nil)["person"].(map[string]any); p["id"].(float64) != float64(cid) ||
		p["barred"] != false || !strings.Contains(p["phone"].(string), "•") {
		t.Fatalf("the person: %v", p)
	}
	// limits only in a currency the platform is in (review bea0966 F25a-30)
	admin.want(422, "TGC_CURRENCY", "PUT", "/admin/tgc/limits", map[string]any{"currency": "XQQ", "topup_min": 100, "topup_max": 1000, "cap": 10000,
		"min_daily": 100})
	admin.want(404, "NOT_FOUND", "POST", "/admin/tgc/clicks/999999999/back", map[string]any{"note": "无效点击"}, "Idempotency-Key", uniq("k"))
	cats := admin.want(200, "", "PUT", "/admin/tg/market-cats", map[string]any{"category": "furniture", "rule": "no", "note": "测试"})["cats"].([]any)
	found := false
	for _, c := range cats {
		if x := c.(map[string]any); x["category"] == "furniture" && x["rule"] == "no" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the categories: %v", cats)
	}
	admin.want(200, "", "PUT", "/admin/tg/market-cats", map[string]any{"category": "furniture", "rule": "ok"})
	admin.want(422, "VALIDATION", "PUT", "/admin/tg/market-cats", map[string]any{"category": "no-such-thing", "rule": "no"})
}
