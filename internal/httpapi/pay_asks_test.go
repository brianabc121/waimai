package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 让 TA 帮忙付款, the store's and the platform's side over HTTP
// (docs/PAY_FOR_ME_DESIGN.md §7, §15.2): who takes orders looks at a friend's
// screenshot and says whether it came; the platform's page of the rules.
func TestPayAskDeskOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	was := app.PayAskOn
	app.PayAskOn = true
	t.Cleanup(func() { app.PayAskOn = was })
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
