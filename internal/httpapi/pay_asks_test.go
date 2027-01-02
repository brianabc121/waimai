package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 让 TA 帮忙付款, the store's and the platform's side over HTTP
// (docs/PAY_FOR_ME_DESIGN.md §7, §15.2): who takes orders looks at a friend's
// screenshot and says whether it came; the platform's page of the rules.
func TestPayAskDeskOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID)
	noErr(t, err)
	var gcash int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM pay_channels WHERE country='PH' AND name='GCash'`).Scan(&gcash))
	var pic bytes.Buffer
	noErr(t, jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 24, 24)), nil))
	codes := fmt.Sprintf("/merchant/branches/%d/pay-codes", f.branchID)
	_, up := owner.postFile(codes+"/files", pic.Bytes())
	owner.want(200, "", "PUT", fmt.Sprintf("%s/%d", codes, gcash), map[string]any{"file_id": up["id"], "holder": "河马小馆"})

	// 小周 asks at checkout, 阿杰 transfers
	person := func(name string) (int64, string) {
		var id int64
		phone := newPhone()
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO customers (phone, nickname) VALUES ($1, $2) RETURNING id`, phone, name).Scan(&id))
		return id, phone
	}
	_, zhou := person("小周")
	jie, _ := person("阿杰")
	q, err := a.CreateQuote(ctx, f.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: f.itemID, Qty: 2}}}, zhou)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, f.slug, zhou, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周", PayAsk: &app.PayAskIn{Note: "请我喝奶茶"}})
	noErr(t, err)
	page := fmt.Sprintf("/merchant/orders/%d", placed.OrderID)
	ask := func(c *client) map[string]any {
		t.Helper()
		p, _ := c.want(200, "", "GET", page, nil)["pay_ask"].(map[string]any)
		return p
	}
	if p := ask(cashier); p == nil || p["status"] != "waiting" {
		t.Fatalf("it waits: %v", p)
	}
	cashier.want(409, "PAY_ASK_WAITS", "POST", page+"/accept", map[string]any{})
	_, err = a.TakePayAsk(ctx, placed.PayCode, jie)
	noErr(t, err)
	proof, err := a.AddPayAskProof(ctx, placed.PayCode, jie, app.Upload{Data: pic.Bytes()})
	noErr(t, err)
	_, err = a.ClaimPayAsk(ctx, placed.PayCode, jie, app.RunPayIn{ChannelID: gcash, ProofID: proof, Ref: "GC-9"})
	noErr(t, err)

	p := ask(cashier)
	claim, _ := p["claim"].(map[string]any)
	if p["status"] != "checking" || p["payer"] != "阿杰" || p["amount"] != float64(13800) || claim == nil { // 2 × 69.00
		t.Fatalf("to look at: %v", p)
	}
	file := fmt.Sprintf("/merchant/branches/%d/pay-files/%.0f", f.branchID, claim["file_id"])
	if st, _, body := cashier.raw(file); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the screenshot to who takes orders: %d", st)
	}
	if st, _, _ := kitchen.raw(file); st != 403 {
		t.Fatalf("the kitchen read the screenshot: %d", st)
	}
	// 接单 waits for the word on the money
	cashier.want(409, "PAY_ASK_UNSEEN", "POST", page+"/accept", map[string]any{})
	say := page + "/pay-ask"
	kitchen.want(403, "FORBIDDEN", "POST", say, map[string]any{"ok": true, "claim": claim["id"]})
	cashier.want(422, "VALIDATION", "POST", say, map[string]any{"claim": claim["id"]})
	cashier.want(409, "RUN_PAY_OTHER", "POST", say, map[string]any{"ok": true, "claim": 1 << 40})
	o := cashier.want(200, "", "POST", say, map[string]any{"ok": true, "claim": claim["id"]})
	if p := o["pay_ask"].(map[string]any); o["acceptance_status"] != "accepted" || o["payment_status"] != "paid" || p["status"] != "paid" || p["how"] != "transfer" {
		t.Fatalf("it came: %v %v %v", o["acceptance_status"], o["payment_status"], p)
	}
	rows := list(cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/orders?all=1&scope=active", f.branchID), nil), "orders")
	if len(rows) != 1 || rows[0].(map[string]any)["pay_ask"].(map[string]any)["payer"] != "阿杰" {
		t.Fatalf("on 全部订单: %v", rows)
	}
	if bad, err := a.CheckOrderMoney(ctx, placed.OrderID); err != nil || len(bad) > 0 {
		t.Fatalf("its amounts: %v %v", bad, err)
	}

	// the platform's rules
	adm := adminClient(t)
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM pay_ask_settings`) })
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/pay-ask-settings", nil)
	s := adm.want(200, "", "GET", "/admin/pay-ask-settings", nil)
	rules := s["rules"].(map[string]any)
	if rules["open"] != float64(3) || rules["to_one"] != float64(3) || len(s["countries_off"].([]any)) != 0 {
		t.Fatalf("out of the box: %v", s)
	}
	rules["day"] = 8
	s = adm.want(200, "", "PUT", "/admin/pay-ask-settings", map[string]any{"rules": rules, "countries_off": []string{"VN"}})
	if s["rules"].(map[string]any)["day"] != float64(8) || fmt.Sprint(s["countries_off"]) != "[VN]" {
		t.Fatalf("saved: %v", s)
	}
	rules["open"] = 0
	adm.want(422, "VALIDATION", "PUT", "/admin/pay-ask-settings", map[string]any{"rules": rules})
}

// TestPayAskOverHTTP is the customers' side of it: asking from the order's
// page, the friend's page with nobody signed in and signed in, paying, the
// list of what one paid for others. What that page tells is a list of its
// own (§11): no address, no number, no note, no rider, no link to the order.
func TestPayAskOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := login(t, f.owner)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID)
	noErr(t, err)
	var gcash int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM pay_channels WHERE country='PH' AND name='GCash'`).Scan(&gcash))
	var pic bytes.Buffer
	noErr(t, jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 24, 24)), nil))
	codes := fmt.Sprintf("/merchant/branches/%d/pay-codes", f.branchID)
	_, up := owner.postFile(codes+"/files", pic.Bytes())
	owner.want(200, "", "PUT", fmt.Sprintf("%s/%d", codes, gcash), map[string]any{"file_id": up["id"], "holder": "河马小馆"})

	zhou, phone := verifiedPhone(t)
	jie, _ := verifiedPhone(t)
	lines := []map[string]any{{"item_id": f.itemID, "qty": 2, "note": "不要辣"}}
	q := zhou.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup", "items": lines})
	if offer, _ := q["friend_pay"].(map[string]any); offer == nil || offer["until"] == nil {
		t.Fatalf("the checkout offers it: %v", q["friend_pay"])
	}
	placed := zhou.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "周小姐",
		"note": "放门口的柜子", "pay_ask": map[string]any{"note": "请我喝奶茶"}}, "Idempotency-Key", uniq("k"))
	code, _ := placed["pay_code"].(string)
	token := placed["access_token"].(string)
	if len(code) != 16 {
		t.Fatalf("the link's code: %q", code)
	}

	// the page with nobody signed in
	anyone := newClient(t)
	status, _, body := anyone.raw("/pay/" + code)
	if status != 200 {
		t.Fatalf("the friend's page: %d %s", status, body)
	}
	var page map[string]any
	noErr(t, json.Unmarshal(body, &page))
	allowed := []string{"code", "timing", "status", "note", "amount", "currency", "expires_at", "asker", "store", "logo", "goods", "pieces", "role", "lines",
		"signed_in", "ways"}
	for k := range page {
		if !slices.Contains(allowed, k) {
			t.Errorf("the friend's page tells %q", k)
		}
	}
	for k := range page["goods"].([]any)[0].(map[string]any) {
		if !slices.Contains([]string{"name", "name_en", "pic", "qty", "amount"}, k) {
			t.Errorf("of the goods the friend's page tells %q", k)
		}
	}
	for _, x := range []string{phone, phone[3:], "周小姐", "放门口的柜子", "不要辣", token, fmt.Sprint(placed["order_no"])} {
		if x == "" || strings.Contains(string(body), x) {
			t.Errorf("the friend's page tells %q", x)
		}
	}
	if len(page["ways"].([]any)) != 0 {
		t.Errorf("the store's codes, to nobody signed in: %v", page["ways"])
	}
	for _, x := range []string{"/take", "/leave", "/no", "/claim", "/balance", "/report"} {
		anyone.want(403, "PHONE_NOT_VERIFIED", "POST", "/pay/"+code+x, map[string]any{})
	}
	anyone.want(404, "NOT_FOUND", "GET", "/pay/aaaaaaaaaaaaaaaa", nil)

	// one's own request is not one's own to pay
	zhou.want(409, "PAY_ASK_OWN", "POST", "/pay/"+code+"/take", map[string]any{})
	// it leads them, and only them, to the order; whose list says what it waits for
	if p := zhou.want(200, "", "GET", "/pay/"+code, nil); p["role"] != "asker" || p["order"] != token {
		t.Fatalf("to who asked: %v %v", p["role"], p["order"])
	}
	mine := zhou.want(200, "", "GET", "/customer/orders", nil)
	if l := list(mine, "orders"); len(l) != 1 || l[0].(map[string]any)["awaiting_payer"] != true || mine["paid_for"] == true {
		t.Fatalf("their orders: %v", mine)
	}
	o := "/customer/orders/" + token
	jie.want(403, "NOT_YOURS", "POST", o+"/pay-ask/end", map[string]any{"how": "self"})
	if fp, _ := jie.want(200, "", "GET", o, nil)["friend_pay"].(map[string]any); fp == nil || fp["ask"].(map[string]any)["code"] != "" {
		t.Fatalf("the order's page to another: %v", fp)
	}

	// the link goes to jie instead; the old one is no more
	link := zhou.want(200, "", "POST", o+"/pay-ask/link", map[string]any{})
	anyone.want(404, "NOT_FOUND", "GET", "/pay/"+code, nil)
	code = link["code"].(string)
	if p := jie.want(200, "", "GET", "/pay/"+code, nil); p["role"] != "friend" || len(p["ways"].([]any)) != 1 || p["balance"] == nil || p["order"] != nil {
		t.Fatalf("signed in: %v", p)
	}
	jie.want(200, "", "POST", "/pay/"+code+"/no", map[string]any{})
	p := jie.want(200, "", "POST", "/pay/"+code+"/take", map[string]any{})
	if p["status"] != "paying" || p["mine"] != true || p["declined"] != nil {
		t.Fatalf("taken: %v", p)
	}
	jie.want(409, "CREDIT_SHORT", "POST", "/pay/"+code+"/balance", map[string]any{"amount": p["amount"]}, "Idempotency-Key", uniq("k"))
	if s, _, b := jie.raw(fmt.Sprintf("/pay/%s/codes/%d", code, gcash)); s != 200 || len(b) == 0 {
		t.Fatalf("the store's code: %d", s)
	}
	_, proof := jie.postFile("/pay/"+code+"/proofs", pic.Bytes())
	p = jie.want(200, "", "POST", "/pay/"+code+"/claim", map[string]any{"channel_id": gcash, "proof_id": proof["id"], "amount": p["amount"]})
	if p["status"] != "checking" {
		t.Fatalf("sent: %v", p)
	}
	claim := p["claim"].(map[string]any)["id"]
	var orderID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_id FROM pay_asks WHERE code=$1`, code).Scan(&orderID))
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/pay-ask", orderID), map[string]any{"ok": true, "claim": claim})
	if p = jie.want(200, "", "GET", "/pay/"+code, nil); p["status"] != "paid" || p["mine"] != true || p["progress"] != "making" {
		t.Fatalf("paid: %v", p)
	}
	zhou.want(200, "", "POST", o+"/pay-ask/thank", map[string]any{"words": "谢谢！"})
	paid := jie.want(200, "", "GET", "/customer/paid-for", nil)["orders"].([]any)
	if len(paid) != 1 || paid[0].(map[string]any)["store"] == "" || paid[0].(map[string]any)["pickup"] != true || paid[0].(map[string]any)["order"] != nil {
		t.Fatalf("what jie paid for others: %v", paid)
	}
	if p := jie.want(200, "", "GET", "/customer/orders", nil); p["paid_for"] != true {
		t.Fatalf("their orders have a tab of those: %v", p)
	}
	zhou.want(200, "", "GET", "/customer/pay-ask/people", nil)
	zhou.want(200, "", "GET", "/customer/pay-ask/orders", nil)
	jie.want(200, "", "POST", "/pay/"+code+"/report", map[string]any{"reason": "scam", "note": "不认识"})
	anyone.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/paid-for", nil)
}
