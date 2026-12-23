package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// What a delivery platform hears and reads (docs/OPEN_API_DESIGN.md §7.3,
// §7.4): callbacks signed as Standard Webhooks and tried again, the
// catalog once a minute a shop; the store's matching of the platform's
// items, and the platform's monitor of pushes.
func TestPartnerCallbacksAPI(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	tick := func() { httpSrv.Webhooks.Tick(ctx) }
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
	hook := newHookCatcher(t)

	// made with its address: the secret that signs is shown once
	admin := adminClient(t)
	admin.want(422, "VALIDATION", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("聚合"), "platform_ids": []int64{grab},
		"callback_url": "ftp://x"})
	out := admin.want(201, "", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("聚合"), "platform_ids": []int64{grab},
		"accept_mode": "store", "callback_url": hook.srv.URL + "/cb"})
	partner := out["partner"].(map[string]any)
	pid := int64(partner["id"].(float64))
	clientSecret := out["client_secret"].(string)
	sec, _ := partner["callback_secret"].(string)
	if !strings.HasPrefix(sec, "whsec_") || !strings.HasSuffix(partner["callback_hint"].(string), sec[len(sec)-4:]) {
		t.Fatalf("callback secret %q hint %v", sec, partner["callback_hint"])
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM partner_callbacks WHERE partner_id=$1`, pid)
	})
	got := admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/partners/%d", pid), nil)
	if b, _ := json.Marshal(got); strings.Contains(string(b), sec) {
		t.Fatal("the secret shown again")
	}

	// a test: signed, posted now
	out = admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/callback-test", pid), nil)
	if out["ok"] != true || out["code"].(float64) != 200 {
		t.Fatalf("test: %v", out)
	}
	g := onlyOf(t, hook.take(), "callback.test")
	signedBy(t, g, sec)

	// signed in and connected
	pc := newPlatformCall(t)
	_, tok := pc.want(200, "", "POST", "/oauth/token", map[string]any{"client_id": partner["client_id"], "client_secret": clientSecret})
	pc.token = tok["access_token"].(string)
	owner := twoStepOwner(t, f)
	code := owner.want(201, "", "POST", "/merchant/branches/"+bid+"/platform-bindings/code", map[string]any{"platform_id": grab,
		"password": "password1"})
	shop := uniq("GF-")
	pc.want(201, "", "POST", "/bindings", map[string]any{"code": code["code"], "shop_ref": shop})

	// the catalog: the tea at 69.00 × 1.2 = 82.80 → 83.00, once a minute
	_, cat := pc.want(200, "", "GET", "/stores/"+shop+"/catalog", nil)
	if b, _ := json.Marshal(cat); !strings.Contains(string(b), `"code":"T1"`) || !strings.Contains(string(b), `"price":8300`) ||
		!strings.Contains(string(b), fmt.Sprintf(`"id":"%d"`, f.itemID)) {
		t.Fatalf("catalog %s", b)
	}
	h, lim := pc.want(429, "RATE_LIMITED", "GET", "/stores/"+shop+"/catalog", nil)
	if d, _ := lim["error"].(map[string]any)["details"].(map[string]any); d["limit"] != "catalog" || h.Get("Retry-After") == "" {
		t.Fatalf("the catalog's minute: %v", lim)
	}
	pc.want(403, "STORE_NOT_BOUND", "GET", "/stores/nope/catalog", nil)

	// an order waiting for the store; accepted: order.accepted, signed
	no := uniq("GF-")
	push := map[string]any{"platform_order_no": no, "shop_ref": shop,
		"items": []map[string]any{{"ref": "g-1", "code": "T1", "name": "tea", "qty": 2, "unit_price": 8500},
			{"ref": "g-9", "name": "椰子冻", "qty": 1, "unit_price": 4500}},
		"customer_paid": 21500}
	_, r := pc.want(201, "", "POST", "/orders", push)
	// our order_id is the order's number (订单编号), never our running id
	oid := dataOf(r)["order_id"].(string)
	id := openOrderID(t, oid)
	if !orderno.Valid(oid) {
		t.Fatalf("order_id %q", oid)
	}
	hook.take()
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatalf("told of its own push: %v", l)
	}
	sys := app.Actor{Type: "system"}
	if _, err := a.Accept(ctx, id, 0, sys); err != nil {
		t.Fatal(err)
	}
	tick()
	g = onlyOf(t, hook.take(), "order.accepted")
	signedBy(t, g, sec)
	if d := g.body["data"].(map[string]any); d["order_id"] != oid || d["platform_order_no"] != no || d["status"] != "accepted" ||
		g.body["shop_ref"] != shop || g.body["platform"] != "Grab" || !strings.HasPrefix(g.id, "cb_") {
		t.Fatalf("accepted: %s", g.raw)
	}

	// the partner's server fails: tried again, the same message
	hook.status.Store(503)
	if _, err := a.ReadyAll(ctx, id, 1, sys); err != nil {
		t.Fatal(err)
	}
	tick()
	first := onlyOf(t, hook.take(), "order.ready")
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatal("tried again at once")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE partner_callbacks SET next_at = now() WHERE partner_id=$1 AND status='pending'`, pid); err != nil {
		t.Fatal(err)
	}
	hook.status.Store(204)
	tick()
	again := onlyOf(t, hook.take(), "order.ready")
	if again.id != first.id || string(again.raw) != string(first.raw) {
		t.Fatalf("not the same message: %s / %s", first.raw, again.raw)
	}
	out = admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/partners/%d/callbacks?status=ok", pid), nil)
	if l := out["callbacks"].([]any); len(l) != 2 {
		t.Fatalf("callbacks done: %v", out)
	}
	if w := out["waits_seconds"].([]any); len(w) != 7 || w[0].(float64) != 5 || w[5].(float64) != 3600 {
		t.Fatalf("waits %v", w)
	}

	// a new secret: both sign for a day
	out = admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/callback-secret", pid), nil)
	sec2 := out["partner"].(map[string]any)["callback_secret"].(string)
	if sec2 == sec || !strings.HasPrefix(sec2, "whsec_") {
		t.Fatalf("renewed %q", sec2)
	}
	yes := true
	if err := a.PatchItem(ctx, f.branchID, f.itemID, app.ItemPatch{SoldOut: &yes}, sys); err != nil {
		t.Fatal(err)
	}
	tick()
	g = onlyOf(t, hook.take(), "item.sold_out")
	signedBy(t, g, sec2, sec)
	if d := g.body["data"].(map[string]any); d["code"] != "T1" || d["sold_out"] != true {
		t.Fatalf("sold out: %s", g.raw)
	}

	// the store's 未对应商品: the owner matches g-9 to the tea, a cashier
	// may not
	unm := "/merchant/branches/" + bid + "/platform-unmatched"
	login(t, f.cashier).want(403, "FORBIDDEN", "GET", unm, nil)
	out = owner.want(200, "", "GET", unm, nil)
	l := out["unmatched"].([]any)
	if len(l) != 1 || l[0].(map[string]any)["ref"] != "g-9" || out["days"].(float64) != 30 {
		t.Fatalf("unmatched %v", out)
	}
	// how many there are is said with the list, and counted the same way
	// when the list is cut (review 21f1e0c F13-12)
	for _, what := range []string{"", "unmatched"} {
		pl := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/platform-pushes?what="+what, nil)
		n, err := a.PlatformPushTotal(ctx, f.branchID, what, "", "")
		if err != nil || n != 1 || pl["total"].(float64) != 1 || len(pl["pushes"].([]any)) != 1 {
			t.Fatalf("pushes %q: counted %d %v, listed %v", what, n, err, pl)
		}
	}
	brand := int64(l[0].(map[string]any)["brand_id"].(float64))
	maps := "/merchant/branches/" + bid + "/platform-item-maps"
	login(t, f.cashier).want(403, "FORBIDDEN", "POST", maps, map[string]any{"brand_id": brand, "platform_id": grab, "ref": "g-9",
		"item_id": f.itemID})
	out = owner.want(200, "", "POST", maps, map[string]any{"brand_id": brand, "platform_id": grab, "ref": "g-9", "item_id": f.itemID})
	if out["lines"].(float64) != 1 || out["orders"].(float64) != 1 {
		t.Fatalf("matched %v", out)
	}
	out = owner.want(200, "", "GET", maps, nil)
	if l := out["maps"].([]any); len(l) != 1 || l[0].(map[string]any)["ref"] != "g-9" {
		t.Fatalf("maps %v", out)
	}
	out = owner.want(200, "", "GET", "/merchant/branches/"+bid+"/platform-pushes?what=unmatched", nil)
	if l := out["pushes"].([]any); len(l) != 0 || out["from"] == "" {
		t.Fatalf("still unmatched: %v", out)
	}
	owner.want(422, "RANGE_TOO_LONG", "GET", "/merchant/branches/"+bid+"/platform-pushes?from=2026-01-01&to=2026-03-01", nil)
	st, _ := owner.do("DELETE", fmt.Sprintf("%s?brand_id=%d&platform_id=%d&ref=g-9", maps, brand, grab), nil)
	if st != 204 {
		t.Fatalf("forget: %d", st)
	}

	// the platform's monitor
	out = admin.want(200, "", "GET", "/admin/open-api/pushes/summary?hours=1", nil)
	var mine map[string]any
	for _, p := range out["partners"].([]any) {
		if int64(p.(map[string]any)["partner_id"].(float64)) == pid {
			mine = p.(map[string]any)
		}
	}
	if mine == nil || mine["pushed"].(float64) != 1 || mine["callbacks_ok"].(float64) != 3 {
		t.Fatalf("summary %v", mine)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/open-api/pushes?hours=5", nil)
	out = admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/pushes?partner_id=%d", pid), nil)
	if l := out["pushes"].([]any); len(l) != 1 || l[0].(map[string]any)["order_id"].(float64) != float64(id) {
		t.Fatalf("pushes %v", out)
	}
	out = admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/pushes/%d", id), nil) // the platform's pages keep our id (Q9)
	d := out["push"].(map[string]any)
	if d["accept_mode"] != "store" || len(d["lines"].([]any)) != 2 || d["body"] == nil {
		t.Fatalf("detail %v", d)
	}

	// the owner disconnects: the partner hears it
	st, _ = owner.do("DELETE", fmt.Sprintf("/merchant/branches/%s/platform-bindings/%d/%d", bid, brand, grab), nil)
	if st != 204 {
		t.Fatalf("disconnect: %d", st)
	}
	tick()
	g = onlyOf(t, hook.take(), "store.status_changed")
	if g.body["data"].(map[string]any)["status"] != "disconnected" {
		t.Fatalf("disconnected: %s", g.raw)
	}
	// paused: what it would hear is given up, and can be sent again
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/pause", pid), map[string]any{"reason": "对方系统出错"})
	if _, err := a.DB.Exec(ctx, `INSERT INTO partner_callbacks (partner_id, branch_id, platform_id, shop_ref, type, object_id)
		VALUES ($1, $2, $3, $4, 'store.status_changed', $2)`, pid, f.branchID, grab, shop); err != nil {
		t.Fatal(err)
	}
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatal("a paused partner was posted to")
	}
	out = admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/partners/%d/callbacks?status=failed", pid), nil)
	failed := out["callbacks"].([]any)
	if len(failed) != 1 {
		t.Fatalf("given up: %v", out)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/partners/%d/resume", pid), map[string]any{"reason": "对方修好了"})
	cid := int64(failed[0].(map[string]any)["id"].(float64))
	st, _ = admin.do("POST", fmt.Sprintf("/admin/open-api/partners/%d/callbacks/%d/resend", pid, cid), nil)
	if st != 204 {
		t.Fatalf("resend: %d", st)
	}
	time.Sleep(10 * time.Millisecond)
	tick()
	onlyOf(t, hook.take(), "store.status_changed")
}
