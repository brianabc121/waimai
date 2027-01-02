package httpapi_test

import (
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

// The open API, batch 1 (docs/OPEN_API_DESIGN.md §5, §6.2, §8, §9): the
// owner's keys, the door and the stable reads.

// openCall calls /open/v1 with a key from an address.
type openCall struct {
	t     *testing.T
	ip    string
	token string
}

func newOpenCall(t *testing.T, token string) *openCall {
	t.Helper()
	return &openCall{t: t, ip: newClient(t).ip, token: token}
}

func (o *openCall) do(method, path string, headers ...string) (int, http.Header, map[string]any) {
	o.t.Helper()
	req, _ := http.NewRequest(method, server.URL+"/open/v1"+path, nil)
	req.Header.Set("X-Forwarded-For", o.ip)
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
	body, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(body, &out)
	return res.StatusCode, res.Header, out
}

func (o *openCall) want(status int, code, method, path string, headers ...string) (http.Header, map[string]any) {
	o.t.Helper()
	st, h, out := o.do(method, path, headers...)
	if st != status || errCode(out) != code {
		o.t.Fatalf("%s %s: want %d %q, got %d %q (%v)", method, path, status, code, st, errCode(out), out)
	}
	return h, out
}

// openAPIOn turns 商家 API on at every store of the store's merchant, which
// a store has off until its owner turns it on (GJ32); one switched already
// stays as it is.
func openAPIOn(t *testing.T, bid int64) {
	t.Helper()
	_, err := httpSrv.App.DB.Exec(context.Background(), `INSERT INTO branch_features (branch_id, feature, enabled, source)
		SELECT x.id, 'open_api', true, 'system' FROM branches x JOIN branches b ON b.merchant_id = x.merchant_id
		WHERE b.id = $1 ON CONFLICT DO NOTHING`, bid)
	noErr(t, err)
}

// twoStepOwner signs the owner in and turns two-step sign-in and 商家 API
// on, which making keys needs.
func twoStepOwner(t *testing.T, f *fixture) *client {
	t.Helper()
	openAPIOn(t, f.branchID)
	owner := login(t, f.owner)
	setup := owner.want(200, "", "POST", "/auth/two-step/new", nil)
	secret, err := app.ParseTOTPSecret(setup["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", "/auth/two-step/on", map[string]any{"secret": setup["secret"],
		"code": app.TOTPCode(secret, time.Now()), "password": "password1"})
	return owner
}

func newOpenKey(t *testing.T, owner *client, bid int64, in map[string]any) (id int64, token string) {
	t.Helper()
	openAPIOn(t, bid)
	in["password"] = "password1"
	if in["name"] == nil {
		in["name"] = uniq("erp")
	}
	if in["all_branches"] == nil && in["branch_ids"] == nil {
		in["all_branches"] = true
	}
	st, out := owner.do("POST", fmt.Sprintf("/merchant/branches/%d/open-keys", bid), in)
	if st != 201 {
		t.Fatalf("make a key: %d %v", st, out)
	}
	return int64(out["key"].(map[string]any)["id"].(float64)), out["token"].(string)
}

func TestOpenKeysAndReads(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	keys := "/merchant/branches/" + b + "/open-keys"

	// not before the owner turns 商家 API on (GJ32); then only the owner,
	// only with two-step sign-in, only with the password again
	owner := login(t, f.owner)
	owner.want(403, "FEATURE_OFF", "POST", keys, map[string]any{"name": "ERP", "all_branches": true, "password": "password1"})
	owner.want(200, "", "POST", "/merchant/branches/"+b+"/features/open_api", map[string]any{"on": true})
	owner.want(403, "TWO_STEP_REQUIRED", "POST", keys, map[string]any{"name": "ERP", "all_branches": true, "password": "password1"})
	login(t, f.cashier).want(403, "OWNER_ONLY", "POST", keys, map[string]any{"name": "ERP", "all_branches": true})
	login(t, other.owner).want(404, "NOT_FOUND", "GET", keys, nil)
	owner = twoStepOwner(t, f)
	owner.want(401, "BAD_PASSWORD", "POST", keys, map[string]any{"name": "ERP", "all_branches": true, "password": "nope-nope"})
	// a key gets no more than the owner could tick on a role, and never a role's own
	owner.want(422, "VALIDATION", "POST", keys, map[string]any{"name": "ERP", "all_branches": true, "password": "password1",
		"perms": []string{"no.such"}})

	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	if !strings.HasPrefix(token, "hm_live_") || len(token) != len("hm_live_")+40 {
		t.Fatalf("the key: %q", token)
	}
	if mode, ok := app.OpenKeyShape(token); !ok || mode != "live" {
		t.Fatalf("shape: %v %v", mode, ok)
	}
	list := owner.want(200, "", "GET", keys, nil)
	k0 := list["keys"].([]any)[0].(map[string]any)
	if k0["hint"] != "hm_live_…"+token[len(token)-4:] || k0["state"] != "active" || k0["can_manage"] != true {
		t.Fatalf("the list: %v", k0)
	}
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), token) {
		t.Fatal("the list shows the key")
	}
	var userKind string
	if err := a.DB.QueryRow(context.Background(), `SELECT u.kind FROM api_keys k JOIN users u ON u.id = k.user_id WHERE k.id=$1`,
		kid).Scan(&userKind); err != nil || userKind != "api" {
		t.Fatalf("the key's account: %q %v", userKind, err)
	}

	// signing in
	anon := newOpenCall(t, "")
	anon.want(401, "UNAUTHENTICATED", "GET", "/me")
	newOpenCall(t, "hm_live_nonsense").want(401, "KEY_INVALID", "GET", "/me")
	// a key's description is open; at the back office (batch 2) a key
	// without customers' contacts stays out of the orders
	if st, _, doc := anon.do("GET", "/openapi.json"); st != 200 || doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi.json: %d %v", st, doc)
	}
	c := newClient(t)
	c.want(403, "KEY_NOT_ALLOWED", "GET", "/merchant/branches/"+b+"/orders", nil, "Authorization", "Bearer "+token)

	// that call was the key's too: one read gone from its bucket
	erp := newOpenCall(t, token)
	h, me := erp.want(200, "", "GET", "/me")
	if h.Get("X-Request-Id") == "" || h.Get("Hippo-Api-Version") != "v1" ||
		!strings.Contains(h.Get("RateLimit-Policy"), `"read";q=20;w=2`) || !strings.Contains(h.Get("RateLimit"), `"read";r=18;`) {
		t.Fatalf("headers: %v", h)
	}
	key := me["data"].(map[string]any)["key"].(map[string]any)
	if key["id"] != fmt.Sprint(kid) || fmt.Sprint(key["store_ids"]) != "["+b+"]" || fmt.Sprint(key["permissions"]) != "[order.view]" {
		t.Fatalf("me: %v", me)
	}

	// stores and the catalog: its own only
	_, stores := erp.want(200, "", "GET", "/stores")
	if l := stores["data"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != b {
		t.Fatalf("stores: %v", stores)
	}
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d", other.branchID))
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/catalog", other.branchID))
	_, cat := erp.want(200, "", "GET", "/stores/"+b+"/catalog")
	item := cat["data"].(map[string]any)["categories"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
	if item["id"] != fmt.Sprint(f.itemID) || item["price"].(float64) != 6900 || item["currency"] != "PHP" {
		t.Fatalf("catalog: %v", item)
	}
	erp.want(200, "", "GET", fmt.Sprintf("/stores/%s/items/%d", b, f.itemID))
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%s/items/%d", b, other.itemID))

	// orders: the customer's contact details are cut unless the owner allowed them
	cust := verifiedCustomer(t)
	oid, _ := f.order(t, cust)
	otherOrder, _ := other.order(t, verifiedCustomer(t))
	_, page := erp.want(200, "", "GET", "/stores/"+b+"/orders")
	l := page["data"].([]any)
	if len(l) != 1 || page["next_cursor"] != nil {
		t.Fatalf("orders: %v", page)
	}
	o := l[0].(map[string]any)
	cu := o["customer"].(map[string]any)
	addr := o["address"].(map[string]any)
	if o["id"] != orderNo(t, oid) || o["status"] != "pending_acceptance" || cu["masked"] != true ||
		!strings.Contains(cu["phone"].(string), "•") || addr["line"] != nil {
		t.Fatalf("an order without contacts: %v", o)
	}
	amounts := o["amounts"].(map[string]any)
	if amounts["currency"] != "PHP" || amounts["subtotal"].(float64) != 6900 || o["lines"].([]any)[0].(map[string]any)["qty"].(float64) != 1 {
		t.Fatalf("amounts: %v", o)
	}
	erp.want(200, "", "GET", "/orders/"+orderNo(t, oid))
	erp.want(200, "", "GET", "/orders/"+orderNo(t, oid)+"/money-events")
	erp.want(404, "NOT_FOUND", "GET", "/orders/"+orderNo(t, otherOrder))
	// our running number is not an order here (docs/ORDER_NO_DESIGN.md §5.2)
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/orders/%d", oid))
	// the number is read with its spaces, as it is shown
	shown := orderNo(t, oid)
	erp.want(200, "", "GET", "/orders/"+shown[:8]+"%20"+shown[8:14]+"%20"+shown[14:])
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/orders", other.branchID))

	// a key without the permission is told which one it lacks
	_, bare := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuSoldOut}})
	_, out := newOpenCall(t, bare).want(403, "FORBIDDEN", "GET", "/stores/"+b+"/orders")
	if d := out["error"].(map[string]any)["details"].(map[string]any); fmt.Sprint(d["permissions"]) != "[order.view]" {
		t.Fatalf("what it lacks: %v", out)
	}

	// with customer contacts: all of it, and the reading is traced
	_, full := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}, "pii": true})
	_, one := newOpenCall(t, full).want(200, "", "GET", "/orders/"+orderNo(t, oid))
	fo := one["data"].(map[string]any)
	if fo["customer"].(map[string]any)["masked"] != false || fo["address"].(map[string]any)["line"] != "1 Main" {
		t.Fatalf("with contacts: %v", fo)
	}
	var traced int
	_ = a.DB.QueryRow(context.Background(), `SELECT count(*) FROM api_pii_reads WHERE kind='order' AND object_id=$1`, oid).Scan(&traced)
	if traced != 1 {
		t.Fatalf("pii reads traced: %d", traced)
	}

	// the address the key may be used from
	owner.want(200, "", "PUT", fmt.Sprintf("%s/%d", keys, kid), map[string]any{"name": "ERP", "all_branches": true,
		"perms": []string{app.PermOrderView}, "allowed_ips": []string{"10.9.9.0/24"}, "password": "password1"})
	erp.want(403, "IP_NOT_ALLOWED", "GET", "/me")
	owner.want(200, "", "PUT", fmt.Sprintf("%s/%d", keys, kid), map[string]any{"name": "ERP", "all_branches": true,
		"perms": []string{app.PermOrderView}, "allowed_ips": []string{erp.ip}, "password": "password1"})
	erp.want(200, "", "GET", "/me")

	// a new key: the old one still works for a day; revoked, neither does
	rot := owner.want(200, "", "POST", fmt.Sprintf("%s/%d/rotate", keys, kid), map[string]any{"password": "password1"})
	renewed := &openCall{t: t, ip: erp.ip, token: rot["token"].(string)}
	renewed.want(200, "", "GET", "/me")
	erp.want(200, "", "GET", "/me")
	owner.want(200, "", "POST", fmt.Sprintf("%s/%d/revoke", keys, kid), map[string]any{"reason": "test", "password": "password1"})
	renewed.want(401, "KEY_REVOKED", "GET", "/me")
	erp.want(401, "KEY_REVOKED", "GET", "/me")

	// guessing: ten wrong keys from one address lock it out for a while
	guess := newOpenCall(t, "hm_live_0000000000000000000000000000000000AAAAAA")
	for i := 0; i < 10; i++ {
		guess.want(401, "KEY_INVALID", "GET", "/me")
	}
	guess.token = full
	h, out = guess.want(429, "RATE_LIMITED", "GET", "/me")
	if out["error"].(map[string]any)["details"].(map[string]any)["limit"] != "auth" || h.Get("Retry-After") == "" {
		t.Fatalf("locked out: %v %v", h, out)
	}
}

func TestOpenLimitsAndRecords(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = a.DB.Exec(ctx, `DELETE FROM api_limit_rules WHERE (scope='key' AND scope_id=$1) OR (scope='merchant' AND scope_id=$2)`, kid, mid)
		_ = httpSrv.ReloadOpenLimits(ctx)
	}()
	rule := func(scope string, id int64, layer string, rate, burst int) {
		t.Helper()
		if err := a.SaveOpenLimitRule(ctx, app.AdminActor{}, app.OpenLimitRule{Scope: scope, ScopeID: id, Layer: layer, Rate: rate, Burst: burst}, false); err != nil {
			t.Fatal(err)
		}
		if err := httpSrv.ReloadOpenLimits(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// the key's reads: 1 a second, 2 at once
	rule("key", kid, "read", 1, 2)
	erp := newOpenCall(t, token)
	erp.want(200, "", "GET", "/me")
	erp.want(200, "", "GET", "/me")
	h, out := erp.want(429, "RATE_LIMITED", "GET", "/me")
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["limit"] != "read" || h.Get("Retry-After") != "1" {
		t.Fatalf("read limit: %v %v", h, out)
	}
	time.Sleep(1100 * time.Millisecond)
	erp.want(200, "", "GET", "/me")

	// the 15 minutes of the key: what it used, the refused not counted
	rule("key", kid, "read", 100, 100)
	time.Sleep(50 * time.Millisecond) // the bucket fills at the new rate
	q, _ := httpSrv.OpenStats.Used(kid, mid)
	rule("key", kid, "quarter", q+1, 0)
	erp.want(200, "", "GET", "/me")
	_, out = erp.want(429, "RATE_LIMITED", "GET", "/me")
	if out["error"].(map[string]any)["details"].(map[string]any)["limit"] != "15m" {
		t.Fatalf("quarter: %v", out)
	}
	// written and read back, the count stays
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if q2, _ := httpSrv.OpenStats.Used(kid, mid); q2 != q+1 {
		t.Fatalf("after writing: %d, want %d", q2, q+1)
	}
	rule("key", kid, "quarter", 100000, 0)

	// all the merchant's keys together
	_, second := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuSoldOut}})
	rule("merchant", mid, "merchant", 1, 1)
	time.Sleep(1100 * time.Millisecond)
	erp.want(200, "", "GET", "/me")
	_, out = newOpenCall(t, second).want(429, "RATE_LIMITED", "GET", "/me")
	if out["error"].(map[string]any)["details"].(map[string]any)["limit"] != "merchant" {
		t.Fatalf("merchant: %v", out)
	}
	rule("merchant", mid, "merchant", 100, 100)
	time.Sleep(50 * time.Millisecond)

	// a busy server turns the open API away first
	httpSrv.SetOpenBusy(true)
	h, _ = erp.want(503, "SERVER_BUSY", "GET", "/me")
	httpSrv.SetOpenBusy(false)
	if h.Get("Retry-After") != "5" {
		t.Fatalf("busy: %v", h)
	}
	erp.want(200, "", "GET", "/me")
	erp.want(422, "VALIDATION", "GET", fmt.Sprintf("/stores/%d/orders?limit=500", f.branchID))

	// every call is in the request log, never its body
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var calls, limited, busy, field int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status=429 AND limit_layer='read'),
		count(*) FILTER (WHERE status=503 AND limit_layer='busy'), count(*) FILTER (WHERE status=422 AND field='limit')
		FROM open_api_requests WHERE key_id=$1 AND merchant_id=$2 AND request_id <> ''`, kid, mid).Scan(&calls, &limited, &busy, &field); err != nil {
		t.Fatal(err)
	}
	if calls < 9 || limited != 1 || busy != 1 || field != 1 {
		t.Fatalf("request log: %d calls, %d limited, %d busy, %d field", calls, limited, busy, field)
	}
	var counted int
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(count), 0) FROM open_api_stats WHERE grain='m' AND key_id=$1`, kid).Scan(&counted); err != nil {
		t.Fatal(err)
	}
	if counted != calls {
		t.Fatalf("counted %d, logged %d", counted, calls)
	}
	if err := a.RollOpenStats(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOpenOrderPages(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	cust := verifiedCustomer(t)
	var ids []int64
	for i := 0; i < 3; i++ {
		id, _ := f.order(t, cust)
		ids = append(ids, id)
	}
	b := fmt.Sprint(f.branchID)
	erp := newOpenCall(t, token)
	base := "/stores/" + b + "/orders"

	// newest first, two a page
	_, p1 := erp.want(200, "", "GET", base+"?limit=2")
	if l := p1["data"].([]any); len(l) != 2 || l[0].(map[string]any)["id"] != orderNo(t, ids[2]) || p1["has_more"] != true {
		t.Fatalf("page 1: %v", p1)
	}
	_, p2 := erp.want(200, "", "GET", base+"?limit=2&cursor="+p1["next_cursor"].(string))
	if l := p2["data"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != orderNo(t, ids[0]) || p2["next_cursor"] != nil {
		t.Fatalf("page 2: %v", p2)
	}
	// what changed since: oldest change first; a change moves the order to the end
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	time.Sleep(10 * time.Millisecond)
	if _, err := a.DB.Exec(context.Background(), `UPDATE orders SET note = note WHERE id=$1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	_, ch := erp.want(200, "", "GET", base+"?updated_since="+since)
	l := ch["data"].([]any)
	if len(l) != 3 || l[2].(map[string]any)["id"] != orderNo(t, ids[0]) {
		t.Fatalf("changed since: %v", ch)
	}
	// a cursor of one list does not page another
	_, half := erp.want(200, "", "GET", base+"?limit=1&updated_since="+since)
	erp.want(422, "VALIDATION", "GET", base+"?limit=1&cursor="+half["next_cursor"].(string))
	_, rest := erp.want(200, "", "GET", base+"?limit=5&updated_since="+since+"&cursor="+half["next_cursor"].(string))
	if len(rest["data"].([]any)) != 2 {
		t.Fatalf("the rest: %v", rest)
	}

	// by status
	_, pend := erp.want(200, "", "GET", base+"?status=pending_acceptance,preparing")
	_, none := erp.want(200, "", "GET", base+"?status=delivered")
	if len(pend["data"].([]any)) != 3 || len(none["data"].([]any)) != 0 {
		t.Fatalf("by status: %v / %v", pend, none)
	}
	_, bad := erp.want(422, "VALIDATION", "GET", base+"?status=eaten")
	if bad["error"].(map[string]any)["details"].(map[string]any)["field"] != "status" {
		t.Fatalf("bad status: %v", bad)
	}
	// at most 31 days a time
	from := time.Now().Add(-40 * 24 * time.Hour).UTC().Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	erp.want(422, "RANGE_TOO_LONG", "GET", base+"?created_from="+from+"&created_to="+to)
	erp.want(422, "VALIDATION", "GET", base+"?created_from=yesterday")
}

// A key reaches the stores ticked, or all of the merchant's, new ones too;
// a store deleted drops out (§5.2).
func TestOpenKeyStores(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if err := a.EnsurePlatformAdmin(ctx, "admin-test", "password1"); err != nil {
		t.Fatal(err)
	}
	var adminID, mid int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username='admin-test'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	owner := twoStepOwner(t, f)
	everyID, every := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	b2, err := a.CreateBranch(ctx, app.AdminActor{ID: adminID}, mid, app.BranchInput{Name: "BGC", Slug: uniq("h2")})
	if err != nil {
		t.Fatal(err)
	}
	oneID, one := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView},
		"all_branches": false, "branch_ids": []int64{b2}})
	count := func(token string) int {
		t.Helper()
		_, out := newOpenCall(t, token).want(200, "", "GET", "/stores")
		return len(out["data"].([]any))
	}
	if n := count(every); n != 2 {
		t.Fatalf("all stores, the new one too: %d", n)
	}
	if n := count(one); n != 1 {
		t.Fatalf("the ticked store: %d", n)
	}
	newOpenCall(t, one).want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/orders", f.branchID))
	newOpenCall(t, one).want(200, "", "GET", fmt.Sprintf("/stores/%d/orders", b2))
	// a cashier of one store cannot be given a key, nor see the owner's
	login(t, f.cashier).want(403, "OWNER_ONLY", "GET", fmt.Sprintf("/merchant/branches/%d/open-keys", f.branchID), nil)
	// a store gone: the key that reached only it stops
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET deleted_at=now() WHERE id=$1`, b2); err != nil {
		t.Fatal(err)
	}
	// what the door remembers of a key lasts 10 seconds; the test does not wait
	httpSrv.ForgetOpenKey(oneID)
	httpSrv.ForgetOpenKey(everyID)
	newOpenCall(t, one).want(401, "KEY_REVOKED", "GET", "/me")
	if n := count(every); n != 1 {
		t.Fatalf("after the store went: %d", n)
	}
}
