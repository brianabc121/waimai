package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// The delivery platforms' API (docs/OPEN_API_DESIGN.md §5.3, §5.4, §7):
// the platform's admin makes a partner, the owner hands it a binding code,
// the partner signs in, connects the store and pushes orders; its own
// limits, the busy door and the request log.

// platformCall calls /platform/v1 from an address with a token.
type platformCall struct {
	t     *testing.T
	ip    string
	token string
}

func newPlatformCall(t *testing.T) *platformCall {
	t.Helper()
	return &platformCall{t: t, ip: newClient(t).ip}
}

func (p *platformCall) raw(method, path string, body io.Reader, headers ...string) (int, http.Header, map[string]any) {
	p.t.Helper()
	req, _ := http.NewRequest(method, server.URL+"/platform/v1"+path, body)
	req.Header.Set("X-Forwarded-For", p.ip)
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return res.StatusCode, res.Header, out
}

func (p *platformCall) want(status int, code, method, path string, body any) (http.Header, map[string]any) {
	p.t.Helper()
	var rd io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	st, h, out := p.raw(method, path, rd, "Content-Type", "application/json")
	if st != status || errCode(out) != code {
		p.t.Fatalf("%s %s: want %d %q, got %d %q (%v)", method, path, status, code, st, errCode(out), out)
	}
	return h, out
}

func dataOf(out map[string]any) map[string]any {
	d, _ := out["data"].(map[string]any)
	return d
}

func TestPlatformPushAPI(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	bid := fmt.Sprint(f.branchID)
	var grab int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab); err != nil {
		t.Fatal(err)
	}
	c, m := 3000, 2000
	if _, err := a.SaveBranchPlatforms(ctx, f.branchID, 0, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
		OwnCommission: &c, OwnMarkup: &m, RoundStep: 100}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET code='T1' WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}

	// the platform's admin makes the partner; the secret is shown once
	admin := adminClient(t)
	admin.want(422, "VALIDATION", "POST", "/admin/open-api/partners", map[string]any{"name": "x", "platform_ids": []int64{}})
	out := admin.want(201, "", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("聚合"), "platform_ids": []int64{grab},
		"contact": "ops@example.com"})
	partner := out["partner"].(map[string]any)
	pid := int64(partner["id"].(float64))
	clientID, secret := partner["client_id"].(string), out["client_secret"].(string)
	list := admin.want(200, "", "GET", "/admin/open-api/partners", nil)
	if b, _ := json.Marshal(list); strings.Contains(string(b), secret) || !strings.Contains(string(b), clientID) {
		t.Fatal("the list shows the secret, or not the partner")
	}
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/admin/open-api/partners", nil)

	// the token: as a form, as Basic, as JSON; a wrong secret is 401
	pc := newPlatformCall(t)
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {secret}}
	st, _, tok := pc.raw("POST", "/oauth/token", strings.NewReader(form.Encode()), "Content-Type", "application/x-www-form-urlencoded")
	if st != 200 || tok["token_type"] != "Bearer" || tok["expires_in"].(float64) != 3600 {
		t.Fatalf("token: %d %v", st, tok)
	}
	pc.token = tok["access_token"].(string)
	req, _ := http.NewRequest("POST", server.URL+"/platform/v1/oauth/token", strings.NewReader("grant_type=client_credentials"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", pc.ip)
	req.SetBasicAuth(clientID, secret)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("Basic: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	bad := newPlatformCall(t)
	bad.want(401, "CLIENT_INVALID", "POST", "/oauth/token", map[string]any{"client_id": clientID, "client_secret": secret + "x"})
	bad.want(401, "UNAUTHENTICATED", "GET", "/stores/x/status", nil)
	bad.token = "hp_tok_" + strings.Repeat("a", 40)
	bad.want(401, "TOKEN_INVALID", "GET", "/stores/x/status", nil)
	// a merchant's key is not a partner's token
	bad.token = "hm_live_x"
	bad.want(401, "TOKEN_INVALID", "GET", "/stores/x/status", nil)

	// the owner makes a binding code: owner only, two-step, password again
	code := "/merchant/branches/" + bid + "/platform-bindings/code"
	login(t, f.cashier).want(403, "OWNER_ONLY", "POST", code, map[string]any{"platform_id": grab, "password": "password1"})
	owner := twoStepOwner(t, f)
	owner.want(401, "BAD_PASSWORD", "POST", code, map[string]any{"platform_id": grab, "password": "nope"})
	out = owner.want(201, "", "POST", code, map[string]any{"platform_id": grab, "password": "password1"})
	shop := uniq("GF-")
	pc.want(404, "BINDING_CODE_INVALID", "POST", "/bindings", map[string]any{"code": "ABCD-EFGH", "shop_ref": shop})
	pc.want(422, "VALIDATION", "POST", "/bindings", map[string]any{"code": out["code"], "shop_ref": "a/b"})
	_, bound := pc.want(201, "", "POST", "/bindings", map[string]any{"code": out["code"], "shop_ref": shop})
	if dataOf(bound)["shop_ref"] != shop || dataOf(bound)["platform"] != "Grab" {
		t.Fatalf("bound: %v", bound)
	}
	out = owner.want(200, "", "GET", "/merchant/branches/"+bid+"/platform-bindings", nil)
	if b, _ := json.Marshal(out); !strings.Contains(string(b), shop) {
		t.Fatalf("the owner's list: %v", out)
	}
	_, status := pc.want(200, "", "GET", "/stores/"+shop+"/status", nil)
	if dataOf(status)["status"] != "open" {
		t.Fatalf("status: %v", status)
	}

	// the push: 201, then 200 and the same order again
	no := uniq("GF-")
	push := map[string]any{"platform_order_no": no, "shop_ref": shop, "currency": "PHP",
		"items":         []map[string]any{{"ref": "g-1", "code": "T1", "name": "tea", "qty": 2, "unit_price": 8500}},
		"customer_paid": 17000, "customer": map[string]any{"name": "A***"}}
	_, r1 := pc.want(201, "", "POST", "/orders", push)
	_, r2 := pc.want(200, "", "POST", "/orders", push)
	d1, d2 := dataOf(r1), dataOf(r2)
	if d1["order_id"] != d2["order_id"] || d1["replayed"] != false || d2["replayed"] != true || d1["total"].(float64) != 17000 ||
		d1["amount_check"] != "ok" || d1["status"] != "accepted" {
		t.Fatalf("pushed: %v / %v", d1, d2)
	}
	// tax included 12%? the fixture has none: 170.00 paid, 30% of it 51.00
	if d1["commission"].(float64) != 5100 || d1["payout"].(float64) != 11900 {
		t.Fatalf("commission %v payout %v, hand-worked 5100 11900", d1["commission"], d1["payout"])
	}
	pc.want(422, "VALIDATION", "POST", "/orders", map[string]any{"platform_order_no": uniq("GF-"), "shop_ref": shop,
		"items": []map[string]any{{"name": "tea", "qty": 0, "unit_price": 100}}, "customer_paid": 100})
	pc.want(403, "STORE_NOT_BOUND", "POST", "/orders", map[string]any{"platform_order_no": uniq("GF-"), "shop_ref": "nope",
		"items": []map[string]any{{"name": "tea", "qty": 1, "unit_price": 100}}, "customer_paid": 100})
	_, got := pc.want(200, "", "GET", "/orders/"+no, nil)
	if dataOf(got)["order_id"] != d1["order_id"] {
		t.Fatalf("read back: %v", got)
	}
	_, got = pc.want(200, "", "POST", "/orders/"+no+"/rider", map[string]any{"status": "assigned", "rider_name": "Ben"})
	if dataOf(got)["rider_status"] != "assigned" {
		t.Fatalf("rider: %v", got)
	}
	pc.want(422, "VALIDATION", "POST", "/orders/"+no+"/rider", map[string]any{"status": "lost"})
	// the rider in full (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8): the platform's number of them, how to reach them,
	// the plate, when they are due; "unassigned", then another rider. The desk reads who comes now and who came
	// before, and may say it saw the change (nothing to see here: the bag is not packed, the call changes nothing).
	_, longPlate := pc.want(422, "VALIDATION", "POST", "/orders/"+no+"/rider", map[string]any{"status": "assigned", "plate": strings.Repeat("9", 21)})
	if d, _ := longPlate["error"].(map[string]any)["details"].(map[string]any); d["field"] != "plate" {
		t.Fatalf("a plate too long: %v", longPlate)
	}
	pc.want(200, "", "POST", "/orders/"+no+"/rider", map[string]any{"status": "assigned", "rider_ref": "R-7", "rider_name": "Ben",
		"rider_phone": "+639170000007", "plate": "NAB 1234", "eta": time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)})
	_, got = pc.want(200, "", "POST", "/orders/"+no+"/rider", map[string]any{"status": "unassigned"})
	if dataOf(got)["rider_status"] != "unassigned" {
		t.Fatalf("the rider dropped it: %v", got)
	}
	pc.want(200, "", "POST", "/orders/"+no+"/rider", map[string]any{"status": "assigned", "rider_ref": "R-9", "rider_name": "Juan", "plate": "XYZ 987"})
	var deskID int64
	if err := a.DB.QueryRow(ctx, `SELECT order_id FROM platform_pushes WHERE partner_id=$1 AND platform_order_no=$2`, pid, no).Scan(&deskID); err != nil {
		t.Fatal(err)
	}
	seenURL := "/merchant/orders/" + fmt.Sprint(deskID) + "/platform-rider/seen"
	newClient(t).want(401, "UNAUTHENTICATED", "POST", seenURL, map[string]any{})
	desk := login(t, f.cashier).want(200, "", "POST", seenURL, map[string]any{})
	dp, _ := desk["platform"].(map[string]any)["push"].(map[string]any)
	was, _ := dp["rider_was"].(map[string]any)
	steps, _ := dp["rider_log"].([]any)
	if dp["rider_ref"] != "R-9" || dp["rider_name"] != "Juan" || dp["rider_plate"] != "XYZ 987" || dp["rider_status"] != "assigned" ||
		was["ref"] != "R-7" || was["name"] != "Ben" || was["plate"] != "NAB 1234" || dp["rider_swapped_at"] != nil || len(steps) != 3 {
		t.Fatalf("the desk's rider: %v", dp)
	}
	if last, _ := steps[len(steps)-1].(map[string]any); last["rider_name"] != "Juan" || last["swapped"] != true {
		t.Fatalf("the rider's steps: %v", steps)
	}

	// the platform changes an order it pushed (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7.1, rule KF10): the whole order
	// again with its version number. Pushed 2 × 85.00 = 170.00 (commission 30% = 51.00, payout 119.00); changed to
	// 3 × 85.00 = 255.00: commission 30% × 255.00 = 76.50, payout 255.00 − 76.50 = 178.50
	chgNo := uniq("GF-")
	chg := map[string]any{"platform_order_no": chgNo, "shop_ref": shop, "currency": "PHP",
		"items":         []map[string]any{{"line_ref": "L1", "ref": "g-1", "code": "T1", "name": "tea", "qty": 2, "unit_price": 8500}},
		"customer_paid": 17000}
	_, got = pc.want(201, "", "POST", "/orders", chg)
	if dataOf(got)["revision"].(float64) != 1 {
		t.Fatalf("pushed at version: %v", got)
	}
	more := map[string]any{"revision": 2, "reason": "one more tea", "customer_paid": 25500,
		"items": []map[string]any{{"line_ref": "L1", "ref": "g-1", "code": "T1", "name": "tea", "qty": 3, "unit_price": 8500}}}
	_, got = pc.want(200, "", "PUT", "/orders/"+chgNo, more)
	if d := dataOf(got); d["revision"].(float64) != 2 || d["replayed"] != false || d["total"].(float64) != 25500 || d["amount_check"] != "ok" ||
		d["commission"].(float64) != 7650 || d["payout"].(float64) != 17850 {
		t.Fatalf("changed: %v, hand-worked 25500 7650 17850", d)
	}
	_, got = pc.want(200, "", "PUT", "/orders/"+chgNo, more)
	if d := dataOf(got); d["replayed"] != true || d["total"].(float64) != 25500 {
		t.Fatalf("the same version again: %v", d)
	}
	// said badly: the field is named; a line without its number, another who delivers, an order pushed without numbers
	_, said := pc.want(422, "VALIDATION", "PUT", "/orders/"+chgNo, map[string]any{"revision": 3, "customer_paid": 25500,
		"items": []map[string]any{{"line_ref": "L1", "ref": "g-1", "code": "T1", "name": "tea", "qty": 3, "unit_price": 8500}}})
	if d, _ := said["error"].(map[string]any)["details"].(map[string]any); d["field"] != "reason" {
		t.Fatalf("a change without its reason: %v", said)
	}
	_, said = pc.want(422, "LINE_REF_NEEDED", "PUT", "/orders/"+chgNo, map[string]any{"revision": 3, "reason": "x", "customer_paid": 25500,
		"items": []map[string]any{{"ref": "g-1", "code": "T1", "name": "tea", "qty": 3, "unit_price": 8500}}})
	if d, _ := said["error"].(map[string]any)["details"].(map[string]any); d["field"] != "items[0].line_ref" {
		t.Fatalf("a line without its number: %v", said)
	}
	more["revision"], more["delivery"] = 3, map[string]any{"by": "customer"}
	pc.want(422, "DELIVERY_BY_FIXED", "PUT", "/orders/"+chgNo, more)
	delete(more, "delivery")
	pc.want(422, "LINE_REF_NEEDED", "PUT", "/orders/"+no, more)
	pc.want(404, "ORDER_NOT_FOUND", "PUT", "/orders/"+uniq("GF-"), more)
	// the desk has it in red until someone says they saw it
	if err := a.DB.QueryRow(ctx, `SELECT order_id FROM platform_pushes WHERE partner_id=$1 AND platform_order_no=$2`, pid, chgNo).Scan(&deskID); err != nil {
		t.Fatal(err)
	}
	seenURL = "/merchant/orders/" + fmt.Sprint(deskID) + "/platform-change/seen"
	newClient(t).want(401, "UNAUTHENTICATED", "POST", seenURL, map[string]any{})
	desk = login(t, f.cashier).want(200, "", "POST", seenURL, map[string]any{})
	dp, _ = desk["platform"].(map[string]any)["push"].(map[string]any)
	revs, _ := dp["revisions"].([]any)
	if dp["revision"].(float64) != 2 || dp["revision_seen"].(float64) != 2 || len(revs) != 1 {
		t.Fatalf("the desk's change: %v", dp)
	}
	if v, _ := revs[0].(map[string]any); v["total_from"].(float64) != 17000 || v["total_to"].(float64) != 25500 || len(v["added"].([]any)) != 1 ||
		v["reason"] != "one more tea" {
		t.Fatalf("the change written down: %v", revs)
	}
	// the platform adds to what it owes the store for the order (§7.3, rule KF12): 20.00 under its number C1. The order
	// stays 255.00; payout 255.00 + 20.00 − 76.50 = 198.50. The number again is the same credit; with another amount,
	// or as a deduction, it is refused
	credit := map[string]any{"kind": "credit", "amount": 2000, "reason": "our mistake", "ref": "C1"}
	_, got = pc.want(200, "", "POST", "/orders/"+chgNo+"/adjustments", credit)
	if d := dataOf(got); d["total"].(float64) != 25500 || d["credited"].(float64) != 2000 || d["deducted"].(float64) != 0 ||
		d["commission"].(float64) != 7650 || d["payout"].(float64) != 19850 {
		t.Fatalf("credited: %v, hand-worked 25500 2000 7650 19850", d)
	}
	_, got = pc.want(200, "", "POST", "/orders/"+chgNo+"/adjustments", credit)
	if d := dataOf(got); d["credited"].(float64) != 2000 || d["payout"].(float64) != 19850 {
		t.Fatalf("the same credit again: %v", d)
	}
	credit["amount"] = 2500
	pc.want(409, "IDEMPOTENCY_CONFLICT", "POST", "/orders/"+chgNo+"/adjustments", credit)
	pc.want(409, "IDEMPOTENCY_CONFLICT", "POST", "/orders/"+chgNo+"/adjustments", map[string]any{"amount": 2000, "reason": "our mistake", "ref": "C1"})
	_, said = pc.want(422, "VALIDATION", "POST", "/orders/"+chgNo+"/adjustments", map[string]any{"kind": "gift", "amount": 2000, "reason": "x", "ref": "C2"})
	if d, _ := said["error"].(map[string]any)["details"].(map[string]any); d["field"] != "kind" {
		t.Fatalf("a kind we do not know: %v", said)
	}
	desk = login(t, f.cashier).want(200, "", "GET", "/merchant/orders/"+fmt.Sprint(deskID), nil)
	if dpl, _ := desk["platform"].(map[string]any); dpl["credited"].(float64) != 2000 || dpl["payout"].(float64) != 19850 ||
		len(dpl["credits"].([]any)) != 1 {
		t.Fatalf("the desk's credit: %v", dpl)
	}

	// an order the store delivers itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5): refused until the owner turns it
	// on for this shop (the owner only); then it comes with the address, the number to call and the fee
	shipNo := uniq("GF-")
	ship := map[string]any{"platform_order_no": shipNo, "shop_ref": shop, "currency": "PHP",
		"items": []map[string]any{{"ref": "g-1", "code": "T1", "name": "tea", "qty": 2, "unit_price": 8500}},
		"delivery": map[string]any{"by": "store", "address": map[string]any{"line": "Ayala Ave 6789, Makati", "unit": "12F"},
			"recipient": map[string]any{"name": "Ana", "phone": "+639171234567", "phone_pin": "8841"}, "fee": 4900},
		"customer_paid": 21900}
	_, refused := pc.want(422, "STORE_DELIVERY_OFF", "POST", "/orders", ship)
	if d, _ := refused["error"].(map[string]any)["details"].(map[string]any); d["field"] != "delivery.by" {
		t.Fatalf("refused: %v", refused)
	}
	if dataOf(status)["store_delivery"] != false {
		t.Fatalf("status before: %v", status)
	}
	shipBrand := fmt.Sprint(out["bindings"].([]any)[0].(map[string]any)["brand_id"])
	sw := "/merchant/branches/" + bid + "/platform-bindings/" + shipBrand + "/" + fmt.Sprint(grab) + "/store-delivery"
	login(t, f.cashier).want(403, "OWNER_ONLY", "PUT", sw, map[string]any{"on": true})
	out = owner.want(200, "", "PUT", sw, map[string]any{"on": true})
	if b := out["bindings"].([]any)[0].(map[string]any); b["store_delivery"] != true {
		t.Fatalf("turned on: %v", out)
	}
	_, status = pc.want(200, "", "GET", "/stores/"+shop+"/status", nil)
	if dataOf(status)["store_delivery"] != true {
		t.Fatalf("status after: %v", status)
	}
	// 2 × 85.00 + 49.00 the fee = 219.00, which the platform owes; its 30% is of the goods (KF9): 51.00; payout 168.00
	_, shipped := pc.want(201, "", "POST", "/orders", ship)
	sd := dataOf(shipped)
	if dl, _ := sd["delivery"].(map[string]any); sd["total"].(float64) != 21900 || sd["amount_check"] != "ok" || sd["commission"].(float64) != 5100 ||
		sd["payout"].(float64) != 16800 || dl["by"] != "store" || dl["fee"].(float64) != 4900 || dl["status"] != "waiting" {
		t.Fatalf("the store delivers: %v", sd)
	}
	pc.want(409, "NOT_PLATFORM_DELIVERY", "POST", "/orders/"+shipNo+"/rider", map[string]any{"status": "assigned"})
	// the platform changes where it goes (§6): the unit alone moves no money; another address with another fee does.
	// 2 × 85.00 + 69.00 = 239.00; the 30% is still of the goods, 51.00; payout 239.00 − 51.00 = 188.00
	pc.want(409, "NOT_STORE_DELIVERY", "PATCH", "/orders/"+no+"/delivery", map[string]any{"address": map[string]any{"unit": "3F"}})
	_, refused = pc.want(422, "VALIDATION", "PATCH", "/orders/"+shipNo+"/delivery", map[string]any{"reason": "x"})
	if d, _ := refused["error"].(map[string]any)["details"].(map[string]any); d["field"] != "address" {
		t.Fatalf("nothing to change: %v", refused)
	}
	_, refused = pc.want(422, "VALIDATION", "PATCH", "/orders/"+shipNo+"/delivery", map[string]any{"fee": 6900})
	if d, _ := refused["error"].(map[string]any)["details"].(map[string]any); d["field"] != "customer_paid" {
		t.Fatalf("a fee without what was paid: %v", refused)
	}
	_, moved := pc.want(200, "", "PATCH", "/orders/"+shipNo+"/delivery", map[string]any{"address": map[string]any{"unit": "15C"}})
	if md := dataOf(moved); md["total"].(float64) != 21900 || md["payout"].(float64) != 16800 || md["delivery"].(map[string]any)["changed_at"] == nil {
		t.Fatalf("the unit changed: %v", moved)
	}
	_, moved = pc.want(200, "", "PATCH", "/orders/"+shipNo+"/delivery", map[string]any{
		"address": map[string]any{"line": "Paseo de Roxas 8747", "unit": "3F"}, "recipient": map[string]any{"phone": "+639171230000"},
		"fee": 6900, "customer_paid": 23900, "reason": "the customer moved"})
	md := dataOf(moved)
	if dl, _ := md["delivery"].(map[string]any); md["total"].(float64) != 23900 || md["amount_check"] != "ok" || md["commission"].(float64) != 5100 ||
		md["payout"].(float64) != 18800 || dl["fee"].(float64) != 6900 {
		t.Fatalf("another address: %v", md)
	}
	_, got = pc.want(200, "", "GET", "/orders/"+shipNo, nil)
	if dataOf(got)["total"].(float64) != 23900 || dataOf(got)["payout"].(float64) != 18800 {
		t.Fatalf("read back after the change: %v", got)
	}
	// the older field may not say another thing; an address is needed
	ship["platform_order_no"], ship["pickup"] = uniq("GF-"), "customer"
	_, refused = pc.want(422, "VALIDATION", "POST", "/orders", ship)
	if d, _ := refused["error"].(map[string]any)["details"].(map[string]any); d["field"] != "delivery.by" {
		t.Fatalf("two ways said: %v", refused)
	}
	delete(ship, "pickup")
	ship["delivery"].(map[string]any)["address"] = map[string]any{"unit": "12F"}
	_, refused = pc.want(422, "VALIDATION", "POST", "/orders", ship)
	if d, _ := refused["error"].(map[string]any)["details"].(map[string]any); d["field"] != "delivery.address.line" {
		t.Fatalf("no address: %v", refused)
	}
	// the first order said nothing: the platform's rider collects it, as before
	if dl, _ := d1["delivery"].(map[string]any); dl["by"] != "platform" || dl["fee"].(float64) != 0 {
		t.Fatalf("the first order's delivery: %v", d1)
	}

	// another partner of Grab sees none of it
	out = admin.want(201, "", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("另一家"), "platform_ids": []int64{grab}})
	other := newPlatformCall(t)
	_, tok = other.want(200, "", "POST", "/oauth/token", map[string]any{"client_id": out["partner"].(map[string]any)["client_id"],
		"client_secret": out["client_secret"]})
	other.token = tok["access_token"].(string)
	other.want(404, "ORDER_NOT_FOUND", "GET", "/orders/"+no, nil)
	other.want(404, "ORDER_NOT_FOUND", "POST", "/orders/"+no+"/cancel", map[string]any{"reason": "x"})
	other.want(404, "ORDER_NOT_FOUND", "PATCH", "/orders/"+shipNo+"/delivery", map[string]any{"address": map[string]any{"unit": "9Z"}})
	other.want(403, "STORE_NOT_BOUND", "GET", "/stores/"+shop+"/status", nil)

	// a partner's layers are its own: a key's read is not one, nor a push a merchant's
	admin.want(422, "VALIDATION", "PUT", "/admin/open-limits", map[string]any{"scope": "partner", "scope_id": pid, "layer": "read", "rate": 1})
	admin.want(422, "VALIDATION", "PUT", "/admin/open-limits", map[string]any{"scope": "merchant", "scope_id": 1, "layer": "push", "rate": 1})
	admin.want(404, "NOT_FOUND", "PUT", "/admin/open-limits", map[string]any{"scope": "partner", "scope_id": 999999999, "layer": "push",
		"rate": 1})
	// the partner's 15 minutes stop its other calls, never its pushes (§7.9)
	admin.want(200, "", "PUT", "/admin/open-limits", map[string]any{"scope": "partner", "scope_id": pid, "layer": "quarter", "rate": 1})
	h, lim := pc.want(429, "RATE_LIMITED", "GET", "/orders/"+no, nil)
	if d, _ := lim["error"].(map[string]any)["details"].(map[string]any); d["limit"] != "15m" || h.Get("Retry-After") == "" {
		t.Fatalf("the 15 minutes: %v %v", lim, h)
	}
	push["platform_order_no"] = uniq("GF-")
	h, _ = pc.want(201, "", "POST", "/orders", push)
	if !strings.Contains(h.Get("RateLimit-Policy"), `"push";q=60`) {
		t.Fatalf("push policy %q", h.Get("RateLimit-Policy"))
	}
	// a store's minute: one push a minute, the second waits
	admin.want(200, "", "PUT", "/admin/open-limits", map[string]any{"scope": "partner", "scope_id": pid, "layer": "push_store",
		"rate": 1, "burst": 1})
	push["platform_order_no"] = uniq("GF-")
	pc.want(201, "", "POST", "/orders", push)
	push["platform_order_no"] = uniq("GF-")
	_, lim = pc.want(429, "RATE_LIMITED", "POST", "/orders", push)
	if d, _ := lim["error"].(map[string]any)["details"].(map[string]any); d["limit"] != "push_store" {
		t.Fatalf("the store's minute: %v", lim)
	}
	// raised again: the store's bucket fills at the new rate
	admin.want(200, "", "PUT", "/admin/open-limits", map[string]any{"scope": "partner", "scope_id": pid, "layer": "push_store",
		"rate": 6000, "burst": 100})
	admin.want(200, "", "DELETE", "/admin/open-limits?scope=partner&scope_id="+fmt.Sprint(pid)+"&layer=quarter", nil)
	time.Sleep(100 * time.Millisecond)
	out = admin.want(200, "", "GET", "/admin/open-limits", nil)
	if pd, _ := out["partner_defaults"].(map[string]any); pd == nil || pd["push"].(map[string]any)["rate"].(float64) != 30 {
		t.Fatalf("partner defaults: %v", out["partner_defaults"])
	}

	// busy: calls wait, pushes still come in; very busy: pushes too
	httpSrv.SetOpenBusy(true)
	pc.want(503, "SERVER_BUSY", "GET", "/orders/"+no, nil)
	push["platform_order_no"] = uniq("GF-")
	pc.want(201, "", "POST", "/orders", push)
	httpSrv.SetPushBusy(true)
	push["platform_order_no"] = uniq("GF-")
	h, _ = pc.want(503, "SERVER_BUSY", "POST", "/orders", push)
	httpSrv.SetPushBusy(false)
	httpSrv.SetOpenBusy(false)
	if h.Get("Retry-After") != "5" {
		t.Fatalf("Retry-After %q", h.Get("Retry-After"))
	}

	// Every connection of the database in use for a moment, as while a page of the back office loads: the pushed
	// order waits for one and comes in (one look at the pool turned it away: CI 2026-12-24, e2e/open_platform.cjs).
	// In use and staying so: 503 once it waited, the next told at once; free again, pushes come in.
	back := httpapi.SetPoolWaits(150*time.Millisecond, 300*time.Millisecond, 400*time.Millisecond)
	defer back()
	holdAll := func(d time.Duration) {
		t.Helper()
		var held []*pgxpool.Conn
		for i := 0; i < int(a.DB.Config().MaxConns); i++ {
			conn, err := a.DB.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, conn)
		}
		time.AfterFunc(d, func() {
			for _, conn := range held {
				conn.Release()
			}
		})
	}
	holdAll(100 * time.Millisecond)
	push["platform_order_no"] = uniq("GF-")
	pc.want(201, "", "POST", "/orders", push)
	holdAll(600 * time.Millisecond)
	push["platform_order_no"] = uniq("GF-")
	began := time.Now()
	h, _ = pc.want(503, "SERVER_BUSY", "POST", "/orders", push)
	if d := time.Since(began); h.Get("Retry-After") != "5" || d < 300*time.Millisecond || d > 550*time.Millisecond {
		t.Fatalf("very busy: Retry-After %q after %v", h.Get("Retry-After"), d)
	}
	began = time.Now()
	pc.want(503, "SERVER_BUSY", "POST", "/orders", push)
	if d := time.Since(began); d > 100*time.Millisecond {
		t.Fatalf("the next push waited %v to be told", d)
	}
	time.Sleep(700 * time.Millisecond)
	pc.want(201, "", "POST", "/orders", push)
	back()

	// the request log keeps the partner's calls with their store
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var pushes, stored int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE branch_id=$2) FROM open_api_requests
		WHERE partner_id=$1 AND route='/platform/v1/orders' AND method='POST' AND status IN (200, 201)`, pid, f.branchID).
		Scan(&pushes, &stored); err != nil {
		t.Fatal(err)
	}
	// (five as the platform's rider collects, one that its platform then changed, one the store delivers, two that
	// waited for a connection)
	if pushes != 9 || stored != 9 {
		t.Fatalf("logged %d pushes, %d with the store", pushes, stored)
	}

	// the platform cancels; then the owner disconnects: STORE_NOT_BOUND
	_, got = pc.want(200, "", "POST", "/orders/"+no+"/cancel", map[string]any{"reason": "顾客取消"})
	if dataOf(got)["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", got)
	}
	login(t, f.cashier).want(403, "OWNER_ONLY", "DELETE", fmt.Sprintf("/merchant/branches/%s/platform-bindings/0/%d", bid, grab), nil)
	var brand int64
	if err := a.DB.QueryRow(ctx, `SELECT brand_id FROM branch_platforms WHERE branch_id=$1 AND platform_id=$2`, f.branchID, grab).
		Scan(&brand); err != nil {
		t.Fatal(err)
	}
	st, _ = owner.do("DELETE", fmt.Sprintf("/merchant/branches/%s/platform-bindings/%d/%d", bid, brand, grab), nil)
	if st != 204 {
		t.Fatalf("disconnect: %d", st)
	}
	push["platform_order_no"] = uniq("GF-")
	pc.want(403, "STORE_NOT_BOUND", "POST", "/orders", push)

	// paused by the platform: at once, the token too
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/pause", pid), map[string]any{"reason": "对方系统出错"})
	pc.want(403, "PARTNER_PAUSED", "GET", "/orders/"+no, nil)
	pc.want(403, "PARTNER_PAUSED", "POST", "/oauth/token", map[string]any{"client_id": clientID, "client_secret": secret})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/resume", pid), map[string]any{"reason": "对方修好了"})
	pc.want(200, "", "GET", "/orders/"+no, nil)
	// a new secret: the old one works 24 hours more
	out = admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/secret", pid), nil)
	if out["client_secret"] == secret {
		t.Fatal("the same secret")
	}
	pc.want(200, "", "POST", "/oauth/token", map[string]any{"client_id": clientID, "client_secret": secret})
	pc.want(200, "", "POST", "/oauth/token", map[string]any{"client_id": clientID, "client_secret": out["client_secret"]})
}
