package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A key with head office work (docs/OPEN_API_DESIGN.md §5.2, §6.3): only
// the chain's boss gives it, it calls /api/v1/hq/… with what is ticked and
// no more, never people, roles, opening or closing stores, and not yet what
// moves money; the members need 顾客联系方式; a key of the stores only, or
// of a merchant with one store, finds no head office.
func TestOpenHQKeys(t *testing.T) {
	ctx := context.Background()
	f, single := newFixture(t), newFixture(t)
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	b2 := int64(admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid),
		map[string]any{"name": "Two", "slug": uniq("two")})["id"].(float64))
	base := fmt.Sprintf("/hq/%d", mid)
	boss := twoStepOwner(t, f)
	keys := fmt.Sprintf("/merchant/branches/%d/open-keys", f.branchID)

	// only the boss of a chain, and only the head office work a key may have
	boss.want(422, "VALIDATION", "POST", keys, map[string]any{"name": "x", "all_branches": true, "perms": []string{app.PermMenuEdit},
		"hq_perms": []string{app.PermHQStaff}, "password": "password1"})
	boss.want(422, "VALIDATION", "POST", keys, map[string]any{"name": "x", "all_branches": true, "perms": []string{app.PermMenuEdit},
		"hq_perms": []string{app.PermHQWallet}, "password": "password1"})
	one := twoStepOwner(t, single)
	one.want(403, "BOSS_ONLY", "POST", fmt.Sprintf("/merchant/branches/%d/open-keys", single.branchID), map[string]any{"name": "x",
		"all_branches": true, "perms": []string{app.PermMenuEdit}, "hq_perms": []string{app.PermHQItems}, "password": "password1"})

	goodsID, goodsKey := newOpenKey(t, boss, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit},
		"hq_perms": []string{app.PermHQItems, app.PermHQFinance, app.PermHQItems}})
	_, brandKey := newOpenKey(t, boss, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit}, "hq_perms": []string{app.PermHQBrands}})
	_, piiKey := newOpenKey(t, boss, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit}, "hq_perms": []string{app.PermHQBrands},
		"pii": true})
	_, twoKey := newOpenKey(t, boss, f.branchID, map[string]any{"branch_ids": []int64{b2}, "perms": []string{app.PermMenuEdit},
		"hq_perms": []string{app.PermHQFinance}})
	_, storeKey := newOpenKey(t, boss, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit}})
	_, singleKey := newOpenKey(t, one, single.branchID, map[string]any{"perms": []string{app.PermMenuEdit}})
	list := boss.want(200, "", "GET", keys, nil)
	for _, k := range list["keys"].([]any) {
		k := k.(map[string]any)
		if int64(k["id"].(float64)) == goodsID {
			if hp := fmt.Sprint(k["hq_perms"]); hp != "[hq.finance hq.items]" || k["can_manage"] != true {
				t.Fatalf("the key's head office work, once each: %v", k)
			}
		}
	}

	as := func(token string) []string {
		return []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	}
	c := keyed(t, goodsKey)
	notAllowed := func(token, method, path string, body any, why string) {
		t.Helper()
		// a write bucket holds ten: wait as a client would
		st, out := c.do(method, path, body, as(token)...)
		for i := 0; st == 429 && i < 5; i++ {
			time.Sleep(time.Second)
			st, out = c.do(method, path, body, as(token)...)
		}
		if st != 403 || errCode(out) != "KEY_NOT_ALLOWED" {
			t.Fatalf("%s %s: %d %v", method, path, st, out)
		}
		if d := out["error"].(map[string]any)["details"].(map[string]any); d["why"] != why {
			t.Fatalf("%s %s: why %v, want %s", method, path, d["why"], why)
		}
	}

	// the goods: a category, a good, the preview and the hand-down, as the
	// head office's goods page does them
	hc := c.want(200, "", "POST", base+"/item-categories", map[string]any{"name": "接口招牌"}, as(goodsKey)...)
	good := map[string]any{"category_id": hc["id"], "code": "API1", "name": "接口饭", "price": 12000, "pickup_available": true,
		"delivery_available": true, "scope": map[string]any{"all": true}}
	c.want(200, "", "POST", base+"/items", good, as(goodsKey)...)
	pv := c.want(200, "", "POST", base+"/publish/preview", map[string]any{}, as(goodsKey)...)
	if pv["items"].(float64) != 1 || pv["stores"].(float64) != 2 {
		t.Fatalf("preview: %v", pv)
	}
	for _, l := range pv["lines"].([]any) {
		// no price plan: 120.00 at both stores
		if ln := l.(map[string]any); ln["price"].(float64) != 12000 {
			t.Fatalf("line: %v", ln)
		}
	}
	idem := uniq("hq")
	pub := c.want(200, "", "POST", base+"/publish", map[string]any{}, append(as(goodsKey), "Idempotency-Key", idem)...)
	if again := c.want(200, "", "POST", base+"/publish", map[string]any{}, append(as(goodsKey), "Idempotency-Key", idem)...); again["id"] != pub["id"] {
		t.Fatalf("replayed: %v %v", pub, again)
	}
	for _, bid := range []int64{f.branchID, b2} {
		var price int64
		if err := a.DB.QueryRow(ctx, `SELECT price FROM menu_items WHERE branch_id=$1 AND name='接口饭'`,
			bid).Scan(&price); err != nil || price != 12000 {
			t.Fatalf("handed down to %d: %d %v", bid, price, err)
		}
	}
	var by string
	if err := a.DB.QueryRow(ctx, `SELECT u.display_name FROM hq_log l JOIN users u ON u.id = l.actor_id
		WHERE l.merchant_id=$1 ORDER BY l.id DESC LIMIT 1`, mid).Scan(&by); err != nil || !strings.HasPrefix(by, "接口：") {
		t.Fatalf("the head office's log: %q %v", by, err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	c.want(200, "", "GET", fmt.Sprintf("%s/sales?from=%s&to=%s", base, today, today), nil, as(goodsKey)...)
	c.want(200, "", "GET", fmt.Sprintf("%s/finance?from=%s&to=%s", base, today, today), nil, as(goodsKey)...)

	// what is not ticked, what a key never does, what moves money
	c.want(403, "FORBIDDEN", "GET", base+"/promotions", nil, as(goodsKey)...)
	c.want(403, "FORBIDDEN", "GET", base+"/brands", nil, as(goodsKey)...)
	notAllowed(goodsKey, "GET", base+"/roles", nil, "never")
	notAllowed(goodsKey, "POST", base+"/roles", map[string]any{"user_id": 1, "role": "boss"}, "never")
	notAllowed(goodsKey, "GET", base+"/people", nil, "never")
	notAllowed(goodsKey, "PUT", base+"/perms", map[string]any{}, "never")
	notAllowed(goodsKey, "POST", base+"/staff", map[string]any{}, "never")
	notAllowed(goodsKey, "POST", base+"/stores", map[string]any{"name": "x"}, "never")
	notAllowed(goodsKey, "POST", fmt.Sprintf("%s/stores/%d/close", base, b2), map[string]any{}, "never")
	notAllowed(goodsKey, "POST", base+"/image-imports", map[string]any{}, "never")
	notAllowed(goodsKey, "POST", base+"/interstore/settled", map[string]any{}, "money")
	notAllowed(goodsKey, "POST", base+"/wallet", map[string]any{}, "money")

	// the members show customers: only with 顾客联系方式
	c.want(200, "", "GET", base+"/brands", nil, as(brandKey)...)
	notAllowed(brandKey, "GET", base+"/members", nil, "customer_contacts")
	c.want(200, "", "GET", base+"/members", nil, as(piiKey)...)

	// a key of some stores sees those at the head office
	ov := c.want(200, "", "GET", base+"/overview?period=today", nil, as(twoKey)...)
	if s := ov["stores"].([]any); len(s) != 1 || int64(s[0].(map[string]any)["branch_id"].(float64)) != b2 {
		t.Fatalf("the key's stores: %v", ov["stores"])
	}

	// a key of the stores only, a merchant with one store, another merchant
	notAllowed(storeKey, "GET", base+"/items", nil, "not_back_office")
	notAllowed(singleKey, "GET", fmt.Sprintf("/hq/%d/items", mid), nil, "not_back_office")
	var other int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, single.branchID).Scan(&other); err != nil {
		t.Fatal(err)
	}
	c.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/hq/%d/items", other), nil, as(goodsKey)...)

	// the calls are in the key's records under the head office's routes
	httpSrv.OpenStats.Flush(ctx)
	var routes []string
	if err := a.DB.QueryRow(ctx, `SELECT array_agg(DISTINCT route ORDER BY route) FROM open_api_requests WHERE key_id=$1`,
		goodsID).Scan(&routes); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(routes, " "), "/api/v1/hq/:mid/publish") {
		t.Fatalf("records: %v", routes)
	}
}
