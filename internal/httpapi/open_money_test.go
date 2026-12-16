package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API's money writes, batch 4 (docs/OPEN_API_DESIGN.md §6.6, rule
// KF6): refunds, voids, the discount at checkout, the platform's charges, a
// table's checkout and a manual order with a discount, on the stable API
// and at the back office's own routes; 动钱 off refuses them, the caller's
// expectations are held, a retry refunds once, every move counts against
// the key's cap and over it nothing stays. The money of every order is
// checked after every step (docs/PRICING_CHECK.md §5).
func TestOpenMoneyWrites(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	var cur string
	if err := a.DB.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, f.branchID).Scan(&cur); err != nil {
		t.Fatal(err)
	}
	owner := twoStepOwner(t, f)
	perms := []string{app.PermOrderView, app.PermOrderHandle, app.PermOrderAftersale, app.PermWalletRefund,
		app.PermCheckoutDiscount, app.PermOrderVoid, app.PermOrderPlatform, app.PermTableUse, app.PermOrderManual}
	// 顾客联系方式 too: the back office's order answers show the customer
	moneyID, moneyKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "money": true,
		"money_caps": map[string]any{cur: 1000000}, "pii": true})
	_, plainKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms})
	m, p := newOpenCall(t, moneyKey), newOpenCall(t, plainKey)
	w := func(oc *openCall, status int, code, method, path string, body any) map[string]any {
		t.Helper()
		_, out, _ := oc.write(status, code, method, path, body, "Idempotency-Key", uniq("idem"))
		if d, ok := out["data"].(map[string]any); ok {
			return d
		}
		return out
	}
	why := func(out map[string]any) any { return out["error"].(map[string]any)["details"].(map[string]any)["why"] }
	system := app.Actor{Type: "system"}
	// what the key moved, from its records
	moved := func() int64 {
		t.Helper()
		var v int64
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM api_money_moves WHERE key_id=$1`, moneyID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	var total int64

	// A: two teas picked up and paid
	cust := verifiedCustomer(t)
	aid := pickupOrder(t, f, cust)
	if _, err := a.Accept(ctx, aid, 0, system); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadyAll(ctx, aid, 1, system); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StaffHandoff(ctx, aid, system); err != nil {
		t.Fatal(err)
	}
	moneyOK(t, "A picked up", aid)
	_, ord := m.want(200, "", "GET", fmt.Sprintf("/orders/%d", aid))
	line := ord["data"].(map[string]any)["lines"].([]any)[0].(map[string]any)["id"].(string)
	refund := map[string]any{"lines": []map[string]any{{"line_id": line, "qty": 1}}, "reason": "凉了", "pay_type": "cash"}
	oid := fmt.Sprint(aid)

	// 动钱 off: nothing; another merchant's order is not there
	if out := w(p, 403, "KEY_NOT_ALLOWED", "POST", "/orders/"+oid+"/refunds/quote", refund); why(out) != "money_off" {
		t.Fatalf("money off: %v", out)
	}
	if out := w(p, 403, "KEY_NOT_ALLOWED", "POST", "/orders/"+oid+"/refunds", refund); why(out) != "money_off" {
		t.Fatalf("money off: %v", out)
	}
	theirs := pickupOrder(t, other, verifiedCustomer(t))
	w(m, 404, "NOT_FOUND", "POST", fmt.Sprintf("/orders/%d/refunds/quote", theirs), refund)

	// worked out, then refunded as expected; the same key again gives the
	// first answer and refunds nothing more
	q := w(m, 200, "", "POST", "/orders/"+oid+"/refunds/quote", refund)
	sug := int64(q["suggested"].(float64))
	if sug <= 0 || q["currency"] != cur || q["lines"].([]any)[0].(map[string]any)["line_id"] != line {
		t.Fatalf("quote: %v", q)
	}
	if out := w(m, 422, "VALIDATION", "POST", "/orders/"+oid+"/refunds", refund); out["error"].(map[string]any)["details"].(map[string]any)["field"] != "expect" {
		t.Fatalf("no expect: %v", out)
	}
	refund["expect"] = sug + 1
	w(m, 409, "QUOTE_CHANGED", "POST", "/orders/"+oid+"/refunds", refund)
	refund["expect"] = sug
	key := uniq("idem")
	h, first, raw := m.write(201, "", "POST", "/orders/"+oid+"/refunds", refund, "Idempotency-Key", key)
	_, _, again := m.write(201, "", "POST", "/orders/"+oid+"/refunds", refund, "Idempotency-Key", key)
	d := first["data"].(map[string]any)
	r := d["refund"].(map[string]any)
	if r["id"] == "" || int64(r["cash_part"].(float64)) != sug || string(again) != string(raw) ||
		len(d["order"].(map[string]any)["refunds"].([]any)) != 1 || h.Get("Idempotent-Replayed") != "" {
		t.Fatalf("refund: %s", raw)
	}
	var refunds int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM order_refunds WHERE order_id=$1`, aid).Scan(&refunds); err != nil || refunds != 1 {
		t.Fatalf("refunds %d %v", refunds, err)
	}
	moneyOK(t, "A refunded by the key", aid)
	if total += sug; moved() != total {
		t.Fatalf("moved %d, refunded %d", moved(), total)
	}
	// the owner sees what the key moved today
	for _, k := range owner.want(200, "", "GET", "/merchant/branches/"+b+"/open-keys", nil)["keys"].([]any) {
		k := k.(map[string]any)
		if int64(k["id"].(float64)) == moneyID && int64(k["money_today"].(map[string]any)[cur].(float64)) != total {
			t.Fatalf("money today: %v", k)
		}
	}

	// the back office's own refund with the key: the other tea, the last of
	// the order, counts too
	as := []string{"Authorization", "Bearer " + moneyKey, "X-Requested-With", ""}
	bo := keyed(t, moneyKey)
	bq := bo.want(200, "", "POST", "/merchant/orders/"+oid+"/refunds", map[string]any{"lines": []map[string]any{{"item_id": mustID(line), "qty": 1}},
		"dry": true}, as...)
	last := int64(bq["quote"].(map[string]any)["suggested"].(float64))
	bo.want(200, "", "POST", "/merchant/orders/"+oid+"/refunds", map[string]any{"lines": []map[string]any{{"item_id": mustID(line), "qty": 1}},
		"reason": "x", "method": "现金"}, append(as, "Idempotency-Key", uniq("bo"))...)
	moneyOK(t, "A refunded at the back office by the key", aid)
	if total += last; moved() != total {
		t.Fatalf("moved %d, hand-added %d", moved(), total)
	}

	// B: accepted, not paid; the key takes one tea off, then gives 10% off
	bid := pickupOrder(t, f, cust)
	if _, err := a.Accept(ctx, bid, 0, system); err != nil {
		t.Fatal(err)
	}
	ob := fmt.Sprint(bid)
	_, ord = m.want(200, "", "GET", "/orders/"+ob)
	bv := ord["data"].(map[string]any)
	bl := bv["lines"].([]any)[0].(map[string]any)["id"].(string)
	vq := w(m, 200, "", "POST", "/orders/"+ob+"/lines/"+bl+"/void/quote", map[string]any{"qty": 1})
	less := int64(vq["less"].(float64))
	if less <= 0 || vq["needs_void_permission"] != false {
		t.Fatalf("void quote: %v", vq)
	}
	w(m, 422, "VALIDATION", "POST", "/orders/"+ob+"/lines/"+bl+"/void", map[string]any{"qty": 1, "reason": "没货"})
	w(m, 404, "NOT_FOUND", "POST", fmt.Sprintf("/orders/%s/lines/%d/void", ob, mustID(line)), map[string]any{"qty": 1, "reason": "没货",
		"expected_version": bv["version"]})
	vd := w(m, 201, "", "POST", "/orders/"+ob+"/lines/"+bl+"/void", map[string]any{"qty": 1, "reason": "没货",
		"expected_version": bv["version"]})
	if int64(vd["void"].(map[string]any)["less"].(float64)) != less {
		t.Fatalf("void: %v", vd)
	}
	moneyOK(t, "B voided by the key", bid)
	if total += less; moved() != total {
		t.Fatalf("moved %d, hand-added %d", moved(), total)
	}
	off := map[string]any{"percent_bp": 1000}
	dq := w(m, 200, "", "POST", "/orders/"+ob+"/checkout-discount/quote", off)
	after, staff := int64(dq["total"].(float64)), int64(dq["staff_discount"].(float64))
	if staff <= 0 {
		t.Fatalf("discount quote: %v", dq)
	}
	w(m, 422, "VALIDATION", "PUT", "/orders/"+ob+"/checkout-discount", off)
	w(m, 409, "QUOTE_CHANGED", "PUT", "/orders/"+ob+"/checkout-discount", map[string]any{"percent_bp": 1000, "expect_total": after + 1})
	if out := w(p, 403, "KEY_NOT_ALLOWED", "PUT", "/orders/"+ob+"/checkout-discount", map[string]any{"percent_bp": 1000, "expect_total": after}); why(out) != "money_off" {
		t.Fatalf("money off: %v", out)
	}
	set := w(m, 200, "", "PUT", "/orders/"+ob+"/checkout-discount", map[string]any{"percent_bp": 1000, "expect_total": after})
	if int64(set["amounts"].(map[string]any)["total"].(float64)) != after {
		t.Fatalf("discount: %v", set)
	}
	moneyOK(t, "B discount by the key", bid)
	if total += staff; moved() != total {
		t.Fatalf("moved %d, hand-added %d", moved(), total)
	}

	// the kitchen made a table's goods
	made := func(orderID int64) {
		t.Helper()
		o, err := a.GetOrder(ctx, orderID)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range o.Items {
			if _, err := a.SetItemStatus(ctx, orderID, it.ID, "ready", system); err != nil {
				t.Fatal(err)
			}
		}
	}

	// a table: checkout with a discount needs 动钱; without it the guests'
	// payment needs only table.use
	tb, err := a.SaveTable(ctx, f.branchID, 0, app.TableInput{Name: "08", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	bill := w(m, 201, "", "POST", fmt.Sprintf("/stores/%s/tables/%d/open", b, tb), map[string]any{"guests": 2})
	sitting := bill["id"].(string)
	bill = w(m, 200, "", "POST", "/table-sessions/"+sitting+"/rounds", map[string]any{"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 2}}})
	to := bill["order"].(map[string]any)
	tid := mustID(to["id"].(string))
	made(tid)
	// the amount to pay with the round-off
	due := to["amounts"].(map[string]any)["total"].(float64) - 100
	pay := map[string]any{"expected_manifest_version": to["manifest_version"], "expected_total": due, "amount_received": due,
		"pay_type": "cash", "adjust": map[string]any{"mode": "round", "amount": 100}}
	if out := w(p, 403, "KEY_NOT_ALLOWED", "POST", "/table-sessions/"+sitting+"/checkout", pay); why(out) != "money_off" {
		t.Fatalf("money off: %v", out)
	}
	w(m, 422, "VALIDATION", "POST", "/table-sessions/"+sitting+"/checkout", map[string]any{"pay_type": "cash"})
	if bill = w(m, 200, "", "POST", "/table-sessions/"+sitting+"/checkout", pay); bill["status"] != "closed" ||
		int64(bill["order"].(map[string]any)["amounts"].(map[string]any)["round_off"].(float64)) != 100 {
		t.Fatalf("checkout: %v", bill)
	}
	moneyOK(t, "the table paid with a round-off by the key", tid)
	if total += 100; moved() != total {
		t.Fatalf("moved %d, hand-added %d", moved(), total)
	}
	bill = w(p, 201, "", "POST", fmt.Sprintf("/stores/%s/tables/%d/open", b, tb), map[string]any{"guests": 1})
	sitting = bill["id"].(string)
	bill = w(p, 200, "", "POST", "/table-sessions/"+sitting+"/rounds", map[string]any{"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 1}}})
	to = bill["order"].(map[string]any)
	made(mustID(to["id"].(string)))
	if bill = w(p, 200, "", "POST", "/table-sessions/"+sitting+"/checkout", map[string]any{"expected_manifest_version": to["manifest_version"],
		"expected_total": to["amounts"].(map[string]any)["total"], "amount_received": to["amounts"].(map[string]any)["total"],
		"pay_type": "cash"}); bill["status"] != "closed" {
		t.Fatalf("checkout without a discount: %v", bill)
	}
	moneyOK(t, "the table paid by the key without 动钱", mustID(to["id"].(string)))

	// an order the store takes with a discount at checkout
	desk := map[string]any{"service_type": "pickup", "accept": true,
		"member": map[string]any{"name": "Ben", "phone": fmt.Sprintf("+63918%07d", n*7907%10000000), "source": "wechat"},
		"items":  []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 1}}, "adjust": map[string]any{"mode": "round", "amount": 50}}
	if out := w(p, 403, "KEY_NOT_ALLOWED", "POST", "/stores/"+b+"/manual-orders", desk); why(out) != "money_off" {
		t.Fatalf("money off: %v", out)
	}
	placed := w(m, 201, "", "POST", "/stores/"+b+"/manual-orders", desk)
	moneyOK(t, "a manual order with a round-off by the key", mustID(placed["id"].(string)))
	if total += 50; moved() != total {
		t.Fatalf("moved %d, hand-added %d", moved(), total)
	}

	// the platform's charges on its order
	var grab int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "PUT", "/merchant/branches/"+b+"/platforms", map[string]any{"platforms": []map[string]any{{"platform_id": grab,
		"enabled": true, "own_markup_bp": 0, "own_commission_bp": 2500, "round_step": 0}}})
	po := login(t, f.cashier).want(200, "", "POST", "/merchant/branches/"+b+"/platform-orders", map[string]any{"platform_id": grab,
		"platform_no": uniq("GF-"), "items": []map[string]any{{"item_id": f.itemID, "qty": 2}}}, "Idempotency-Key", uniq("k"))
	pid := fmt.Sprint(int64(po["order"].(map[string]any)["id"].(float64)))
	w(m, 422, "VALIDATION", "POST", "/orders/"+pid+"/platform-fees", map[string]any{"reason": "广告"})
	w(m, 201, "", "POST", "/orders/"+pid+"/platform-fees", map[string]any{"amount": 500, "reason": "广告"})
	ded := w(m, 201, "", "POST", "/orders/"+pid+"/platform-deductions", map[string]any{"amount": 1000, "reason": "少了一杯"})
	if len(ded["refunds"].([]any)) != 1 {
		t.Fatalf("deduction: %v", ded)
	}
	moneyOK(t, "the platform's charges by the key", mustID(pid))
	if total += 1500; moved() != total {
		t.Fatalf("moved %d, hand-added %d", moved(), total)
	}

	// over the cap: refused, nothing stays
	if _, err := a.DB.Exec(ctx, `UPDATE api_keys SET money_caps=jsonb_build_object($2::text, $3::bigint) WHERE id=$1`, moneyID, cur, total+999); err != nil {
		t.Fatal(err)
	}
	out := w(m, 403, "API_MONEY_CAP", "POST", "/orders/"+pid+"/platform-deductions", map[string]any{"amount": 1000, "reason": "又少了一杯"})
	if dd := out["error"].(map[string]any)["details"].(map[string]any); int64(dd["used"].(float64)) != total || dd["currency"] != cur {
		t.Fatalf("over the cap: %v", out)
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM order_refunds WHERE order_id=$1`, mustID(pid)).Scan(&refunds); err != nil || refunds != 1 {
		t.Fatalf("over the cap left %d refunds (%v)", refunds, err)
	}
	moneyOK(t, "refused over the cap", mustID(pid))
	if moved() != total {
		t.Fatalf("moved %d after the refusal, hand-added %d", moved(), total)
	}

	// the description marks what moves money
	_, doc := m.want(200, "", "GET", "/openapi.json")
	paths := doc["paths"].(map[string]any)
	if paths["/orders/{order}/refunds"].(map[string]any)["post"].(map[string]any)["x-hippo-money"] != true ||
		paths["/orders/{order}/accept"].(map[string]any)["post"].(map[string]any)["x-hippo-money"] != nil {
		t.Fatalf("x-hippo-money: %v", paths["/orders/{order}/refunds"])
	}
}

// The stable API's stored value (batch 4 下, KF-B1): a top-up started by
// phone, confirmed with the code the customer reads out, a payback, an
// undone top-up at the back office; the cap counts what was taken in and
// what went back out; wallet.changed carries no phone.
func TestOpenStoredWrites(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}); err != nil {
		t.Fatal(err)
	}
	var ownerID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.owner).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	ownerActor := app.Actor{Type: "staff", ID: ownerID}
	if err := a.AcceptStoredTerms(ctx, f.branchID, ownerActor); err != nil {
		t.Fatal(err)
	}
	over := int64(200000)
	if _, err := a.SaveStoredCampaign(ctx, f.branchID, 0, app.StoredCampaignInput{Name: "充 1000 送 100", CustomOK: true, CustomMin: 10000,
		ApproveOver: &over, Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 10000}}}, ownerActor); err != nil {
		t.Fatal(err)
	}
	ov, err := a.StoredOverview(ctx, f.branchID)
	if err != nil {
		t.Fatal(err)
	}
	tier := fmt.Sprint(ov.Campaigns[0].Tiers[0].ID)
	owner := twoStepOwner(t, f)
	perms := []string{app.PermStoredTopup, app.PermStoredCashout, app.PermWalletView}
	moneyID, moneyKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "money": true,
		"money_caps": map[string]any{"PHP": 500000}})
	_, plainKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms})
	m, p := newOpenCall(t, moneyKey), newOpenCall(t, plainKey)
	w := func(oc *openCall, status int, code, method, path string, body any, idem string) map[string]any {
		t.Helper()
		_, out, _ := oc.write(status, code, method, path, body, "Idempotency-Key", idem)
		if d, ok := out["data"].(map[string]any); ok {
			return d
		}
		return out
	}
	moved := func() int64 {
		t.Helper()
		var v int64
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM api_money_moves WHERE key_id=$1`, moneyID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	phone := fmt.Sprintf("+63917%07d", time.Now().UnixNano()%1e7)
	start := map[string]any{"phone": phone, "tier_id": tier}

	// without 动钱 nothing starts
	out := w(p, 403, "KEY_NOT_ALLOWED", "POST", "/stores/"+b+"/topups", start, uniq("t"))
	if out["error"].(map[string]any)["details"].(map[string]any)["why"] != "money_off" {
		t.Fatalf("plain key: %v", out)
	}
	k1 := uniq("t")
	st := w(m, 201, "", "POST", "/stores/"+b+"/topups", start, k1)
	if st["status"] != "pending" || st["pay"] != float64(100000) || st["bonus"] != float64(10000) || st["verify_id"] == nil ||
		st["dev_code"] == "" || st["phone"] == phone {
		t.Fatalf("started: %v", st)
	}
	// the same key with another sum is another request
	w(m, 409, "IDEMPOTENCY_CONFLICT", "POST", "/stores/"+b+"/topups", map[string]any{"phone": phone, "amount": 200000}, k1)
	_, l := m.want(200, "", "GET", "/stores/"+b+"/topups?status=pending")
	if ts := l["data"].([]any); len(ts) != 1 || ts[0].(map[string]any)["id"] != st["id"] {
		t.Fatalf("pending: %v", l)
	}
	tid := st["id"].(string)
	confirm := map[string]any{"pay_type": "cash", "verify": map[string]any{"id": st["verify_id"], "code": st["dev_code"]}}
	w(m, 404, "NOT_FOUND", "POST", fmt.Sprintf("/stores/%d/topups/%s/confirm", other.branchID, tid), confirm, uniq("c"))
	ck := uniq("c")
	_, _, raw1 := m.write(200, "", "POST", "/stores/"+b+"/topups/"+tid+"/confirm", confirm, "Idempotency-Key", ck)
	_, _, raw2 := m.write(200, "", "POST", "/stores/"+b+"/topups/"+tid+"/confirm", confirm, "Idempotency-Key", ck)
	if string(raw1) != string(raw2) || !strings.Contains(string(raw1), `"status":"paid"`) {
		t.Fatalf("confirmed %s, again %s", raw1, raw2)
	}
	if moved() != 100000 {
		t.Fatalf("moved %d, hand-worked 100000", moved())
	}
	_, bal := m.want(200, "", "GET", "/stores/"+b+"/balances")
	cust := ""
	for _, r := range bal["data"].(map[string]any)["customers"].([]any) {
		r := r.(map[string]any)
		if r["stored_principal"] == float64(100000) && r["stored_bonus"] == float64(10000) {
			cust = r["customer_id"].(string)
		}
	}
	if cust == "" {
		t.Fatalf("balances: %v", bal)
	}

	// wallet.changed: the balance and stored value, never the phone
	if _, err := a.DB.Exec(ctx, `UPDATE open_events SET created_at = created_at - interval '5 seconds' WHERE branch_id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	publishEvents(t) // read once handed out (review a8647ba D-6)
	_, ev := m.want(200, "", "GET", "/events?types=wallet.changed")
	if es := ev["data"].([]any); len(es) != 1 {
		t.Fatalf("wallet events: %v", ev)
	} else if d := es[0].(map[string]any)["data"].(map[string]any); d["object_id"] != cust ||
		d["object"].(map[string]any)["stored_principal"] != float64(100000) || d["object"].(map[string]any)["phone"] != nil ||
		d["previous"].(map[string]any)["kind"] != "topup" {
		t.Fatalf("wallet.changed: %v", d)
	}

	// paying it back: what the customer sees, then the money
	path := "/stores/" + b + "/customers/" + cust + "/stored-cashout"
	_, qt := m.want(200, "", "GET", path+"?reason=customer")
	if q := qt["data"].(map[string]any); q["paid_out"] != float64(100000) || q["bonus"] != float64(10000) || q["phone"] != nil {
		t.Fatalf("payback quote: %v", qt)
	}
	pay := map[string]any{"reason": "customer", "pay_type": "cash", "consent": "in_person", "expect": 99999}
	w(m, 409, "STORED_CHANGED", "POST", path, pay, uniq("p"))
	pay["expect"] = 100000
	if d := w(m, 201, "", "POST", path, pay, uniq("p")); d["id"] == nil || d["paid_out"] != float64(100000) {
		t.Fatalf("paid back: %v", d)
	}
	m.want(409, "STORED_NONE", "GET", path+"?reason=customer")
	if moved() != 200000 {
		t.Fatalf("moved %d, hand-worked 1,000.00 in + 1,000.00 out = 200000", moved())
	}

	// 3,500.00 more: 2,000.00 + 3,500.00 > 5,000.00
	st2 := w(m, 201, "", "POST", "/stores/"+b+"/topups", map[string]any{"phone": phone, "amount": 350000}, uniq("t"))
	confirm2 := map[string]any{"pay_type": "cash", "verify": map[string]any{"id": st2["verify_id"], "code": st2["dev_code"]}}
	out = w(m, 403, "API_MONEY_CAP", "POST", "/stores/"+b+"/topups/"+st2["id"].(string)+"/confirm", confirm2, uniq("c"))
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["used"] != float64(200000) || d["amount"] != float64(350000) {
		t.Fatalf("over the cap: %v", out)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE api_keys SET money_caps='{"PHP": 2000000}' WHERE id=$1`, moneyID); err != nil {
		t.Fatal(err)
	}
	w(m, 200, "", "POST", "/stores/"+b+"/topups/"+st2["id"].(string)+"/confirm", confirm2, uniq("c"))

	// a top-up of 1,000.00 more, undone the same day on the stable API
	st3 := w(m, 201, "", "POST", "/stores/"+b+"/topups", map[string]any{"phone": phone, "amount": 100000}, uniq("t"))
	w(m, 200, "", "POST", "/stores/"+b+"/topups/"+st3["id"].(string)+"/confirm",
		map[string]any{"pay_type": "cash", "verify": map[string]any{"id": st3["verify_id"], "code": st3["dev_code"]}}, uniq("c"))
	if d := w(m, 200, "", "POST", "/stores/"+b+"/topups/"+st3["id"].(string)+"/revoke", map[string]any{"note": "输错了"}, uniq("r")); d["status"] != "revoked" {
		t.Fatalf("undone: %v", d)
	}
	if moved() != 750000 {
		t.Fatalf("moved %d, hand-worked 2,000.00 + 3,500.00 + 1,000.00 in + 1,000.00 out = 750000", moved())
	}

	// the 3,500.00 undone at the back office with another key (the back
	// office's answers show customers: 顾客联系方式 on); the plain key may not
	time.Sleep(2 * time.Second)
	boID, boKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "money": true,
		"money_caps": map[string]any{"PHP": 2000000}, "pii": true})
	_, plainBO := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "pii": true})
	rv := fmt.Sprintf("/merchant/branches/%s/topups/%s/revoke", b, st2["id"])
	out = keyed(t, plainBO).want(403, "KEY_NOT_ALLOWED", "POST", rv, map[string]any{"note": "x"},
		"Authorization", "Bearer "+plainBO, "X-Requested-With", "", "Idempotency-Key", uniq("r"))
	if out["error"].(map[string]any)["details"].(map[string]any)["why"] != "money_off" {
		t.Fatalf("plain key at the back office: %v", out)
	}
	keyed(t, boKey).want(200, "", "POST", rv, map[string]any{"note": "输错了"},
		"Authorization", "Bearer "+boKey, "X-Requested-With", "", "Idempotency-Key", uniq("r"))
	var boMoved int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM api_money_moves WHERE key_id=$1`, boID).Scan(&boMoved); err != nil || boMoved != 350000 {
		t.Fatalf("the back office key moved %d (%v), hand-worked 350000", boMoved, err)
	}
	if bad, err := a.CheckWallet(ctx); err != nil || len(bad) > 0 {
		t.Fatalf("wallet check: %v %v", bad, err)
	}

	// the description marks what moves money
	_, doc := m.want(200, "", "GET", "/openapi.json")
	paths := doc["paths"].(map[string]any)
	if paths["/stores/{store}/topups/{topup}/confirm"].(map[string]any)["post"].(map[string]any)["x-hippo-money"] != true {
		t.Fatalf("x-hippo-money: %v", paths["/stores/{store}/topups/{topup}/confirm"])
	}
}
