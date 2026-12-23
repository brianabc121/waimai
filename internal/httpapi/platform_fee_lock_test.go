package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// A merchant that owes the platform's fee up to its limit over HTTP
// (docs/PLATFORM_FEE_DESIGN.md §4.8–§4.11, §4.14, §13.3; FW12–FW14): its
// people and its keys read everything and write only what the gate leaves
// open, every other write is answered 402 FEE_LOCKED; customers find the
// store not taking orders; the platform sets the limits, lets it through
// and ends that; paid off, everything works again.
//
//	the merchant's own limit is 3.00; one mall order of 69.00 × 5% = 3.45 owed: stopped
//	the platform writes 3.45 received: 0 owed, working again
func TestPlatformFeeLockOverHTTP(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	ctx := context.Background()
	owner, desk, admin := twoStepOwner(t, f), login(t, f.cashier), adminClient(t)
	stranger := login(t, other.owner)
	b := fmt.Sprint(f.branchID)
	bo := "/merchant/branches/" + b
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchant))
	mURL := fmt.Sprintf("/admin/fees/merchants/%d", merchant)
	tableID, err := a.SaveTable(ctx, f.branchID, 0, app.TableInput{Name: "T1", Active: true})
	noErr(t, err)
	// a second store: the merchant has a head office
	admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", merchant), map[string]any{"name": "Two", "slug": uniq("two")})
	menuID, menuKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuEdit}})
	_, deskKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderHandle}})
	as := func(token string) []string {
		return []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	}
	cat := func() map[string]any { return map[string]any{"name": uniq("cat")} }

	// the limits are the platform's to set
	limit := map[string]any{"currency": "PHP", "limit": 300, "note": "新店先给低上限"}
	for _, c := range []*client{newClient(t), owner} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/fees/limits", nil)
		c.want(401, "UNAUTHENTICATED", "PUT", "/admin/fees/limits/MYR", map[string]any{"limit": 1})
		c.want(401, "UNAUTHENTICATED", "PUT", mURL+"/limit", limit)
		c.want(401, "UNAUTHENTICATED", "POST", mURL+"/pass", map[string]any{})
		c.want(401, "UNAUTHENTICATED", "DELETE", mURL+"/pass", nil)
	}
	admin.want(422, "VALIDATION", "PUT", mURL+"/limit", map[string]any{"currency": "PHP", "limit": 300})
	sum := admin.want(200, "", "PUT", mURL+"/limit", limit)
	if sum["locked"] != false || sum["stopped"] != false {
		t.Fatalf("a limit of its own, nothing owed: %v", sum)
	}
	// Malaysia's, which no store of these tests keeps its money in: so high
	// that nobody is stopped by it
	board := admin.want(200, "", "PUT", "/admin/fees/limits/myr", map[string]any{"limit": 100000000, "warn1_pct": 70, "warn2_pct": 90})
	found := false
	for _, x := range board["limits"].([]any) {
		l := x.(map[string]any)
		found = found || l["currency"] == "MYR" && l["limit"].(float64) == 100000000
	}
	if !found || admin.want(200, "", "GET", "/admin/fees/limits", nil)["missing"] == nil {
		t.Fatalf("the limits: %v", board)
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/fees/limits/MYR", map[string]any{"limit": 100, "warn1_pct": 90, "warn2_pct": 70})
	admin.want(409, "FEE_NOT_LOCKED", "POST", mURL+"/pass", map[string]any{"until": time.Now().Add(time.Hour), "note": "银行慢"})

	// working: the store writes as ever, the top of its pages says nothing
	owner.want(200, "", "POST", bo+"/categories", cat())
	st := owner.want(200, "", "GET", bo+"/fees/state", nil)
	if st["locked"] != false || st["stopped"] != false || len(st["books"].([]any)) != 0 {
		t.Fatalf("nothing owed: %v", st)
	}
	desk.want(403, "FORBIDDEN", "GET", bo+"/fees/state", nil)
	stranger.want(404, "NOT_FOUND", "GET", bo+"/fees/state", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", bo+"/fees/state", nil)
	// whether it is stopped anyone at the store may ask, and nobody else
	for _, c := range []*client{owner, desk} {
		if l := c.want(200, "", "GET", bo+"/fees/lock", nil); l["fee_lock"] != nil {
			t.Fatalf("nothing owed, asked by one of the store's: %v", l)
		}
	}
	stranger.want(404, "NOT_FOUND", "GET", bo+"/fees/lock", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", bo+"/fees/lock", nil)

	// 3.45 owed of 3.00: stopped
	_, _ = feeDelivered(t, f)
	st = owner.want(200, "", "GET", bo+"/fees/state", nil)
	book, _ := st["books"].([]any)
	if st["locked"] != true || st["stopped"] != true || len(book) != 1 {
		t.Fatalf("3.45 of 3.00: %v", st)
	}
	if k := book[0].(map[string]any); k["currency"] != "PHP" || k["due"].(float64) != 345 || k["limit"].(float64) != 300 || k["locked"] != true ||
		k["lock_why"] != "limit" {
		t.Fatalf("3.45 of 3.00: %v", k)
	}
	if hq := owner.want(200, "", "GET", fmt.Sprintf("/hq/%d/fees/state", merchant), nil); hq["locked"] != true {
		t.Fatalf("the head office reads: %v", hq)
	}
	// everyone of the merchant's reads it with who they are
	for _, c := range []*client{owner, desk} {
		lock, _ := c.want(200, "", "GET", "/auth/me", nil)["roles"].([]any)[0].(map[string]any)["fee_lock"].(map[string]any)
		if lock == nil || lock["currency"] != "PHP" || lock["due"].(float64) != 345 || lock["limit"].(float64) != 300 || lock["why"] != "limit" {
			t.Fatalf("who they are, at a stopped merchant: %v", lock)
		}
		// and asking again, as a page without a stream does now and then
		if now, _ := c.want(200, "", "GET", bo+"/fees/lock", nil)["fee_lock"].(map[string]any); now == nil || now["due"].(float64) != 345 ||
			now["limit"].(float64) != 300 || now["why"] != "limit" {
			t.Fatalf("asked whether it is stopped: %v", now)
		}
	}
	if r := stranger.want(200, "", "GET", "/auth/me", nil)["roles"].([]any)[0].(map[string]any); r["fee_lock"] != nil {
		t.Fatalf("another merchant's owner: %v", r)
	}

	// its people read, and write nothing but what is left open
	locked := func(c *client, method, path string, body any, headers ...string) {
		t.Helper()
		out := c.want(402, "FEE_LOCKED", method, path, body, headers...)
		d, _ := out["error"].(map[string]any)["details"].(map[string]any)
		if d == nil || d["currency"] != "PHP" || d["due"].(float64) != 345 || d["limit"].(float64) != 300 {
			t.Fatalf("%s %s: what the refusal says: %v", method, path, out)
		}
	}
	owner.want(200, "", "GET", bo+"/orders", nil)
	owner.want(200, "", "GET", bo+"/menu", nil)
	owner.want(200, "", "GET", bo+"/fees", nil)
	locked(owner, "POST", bo+"/categories", cat())
	locked(owner, "PUT", bo+"/settings", map[string]any{})
	locked(owner, "POST", bo+"/open-keys", map[string]any{"name": "x", "password": "password1"})
	locked(desk, "POST", fmt.Sprintf("/merchant/tables/%d/open", tableID), map[string]any{"guests": 2}) // names no store: all the cashier's stores are stopped
	locked(desk, "POST", "/work/shift", map[string]any{})
	locked(owner, "POST", fmt.Sprintf("/hq/%d/coupons", merchant), map[string]any{})
	if st, out := owner.do("POST", bo+"/chats/read-all", nil); st == 402 {
		t.Fatalf("marking the chats read at a stopped merchant: %d %v", st, out)
	}
	// its keys too, at the back office and at the stable API
	c := newClient(t)
	c.want(200, "", "GET", bo+"/menu", nil, as(menuKey)...)
	locked(c, "PATCH", fmt.Sprintf("%s/items/%d", bo, f.itemID), map[string]any{"sold_out": true}, as(menuKey)...)
	api, deskAPI := newOpenCall(t, menuKey), newOpenCall(t, deskKey)
	api.want(200, "", "GET", "/stores/"+b+"/catalog")
	_, out, _ := api.write(402, "FEE_LOCKED", "POST", "/stores/"+b+"/categories", cat(), "Idempotency-Key", uniq("k"))
	if d, _ := out["error"].(map[string]any)["details"].(map[string]any); d == nil || d["due"].(float64) != 345 {
		t.Fatalf("what the stable API's refusal says: %v", out)
	}
	deskAPI.write(402, "FEE_LOCKED", "POST", "/stores/"+b+"/manual-orders/quote", map[string]any{}, "Idempotency-Key", uniq("k"))
	// an order in hand is still handled with a key: no such order here
	deskAPI.write(404, "NOT_FOUND", "POST", "/orders/999999999/accept", map[string]any{}, "Idempotency-Key", uniq("k"))
	// another merchant is none of this
	stranger.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/categories", other.branchID), cat())
	// customers find the store not taking orders, and are not told why
	cust := verifiedCustomer(t)
	cust.want(409, "STORE_CLOSED", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup",
		"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	if sf := cust.want(200, "", "GET", "/stores/"+f.slug, nil)["branch"].(map[string]any); sf["paused"] != true || sf["fee_locked"] != nil {
		t.Fatalf("the storefront of a stopped merchant: %v", sf)
	}

	// every write its people may call: held back unless the gate names it
	var wrong []string
	held, open := 0, 0
	for _, r := range httpSrv.Router().Routes() {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			continue
		}
		path, isAPI := strings.CutPrefix(r.Path, "/api/v1")
		if !isAPI || !httpapi.FeeGatedRoute(r.Path) || strings.HasPrefix(path, "/kitchen/") || strings.HasPrefix(path, "/rider/") {
			continue // the screens and the riders sign in another way, and all they write is open
		}
		segs := strings.Split(path, "/")
		for i, seg := range segs {
			switch {
			case seg == ":bid":
				segs[i] = b
			case seg == ":mid" && strings.HasPrefix(path, "/hq/"):
				segs[i] = fmt.Sprint(merchant)
			case strings.HasPrefix(seg, ":"), strings.HasPrefix(seg, "*"):
				segs[i] = "999999999"
			}
		}
		st, out := owner.do(r.Method, strings.Join(segs, "/"), map[string]any{}, "Idempotency-Key", uniq("k"))
		refused := st == 402 && errCode(out) == "FEE_LOCKED"
		if isOpen := httpapi.FeeOpenRoute(r.Method, r.Path); isOpen {
			open++
			if refused {
				wrong = append(wrong, "open, and refused: "+r.Method+" "+r.Path)
			}
		} else if held++; !refused {
			wrong = append(wrong, fmt.Sprintf("not open, and answered %d %s: %s %s", st, errCode(out), r.Method, r.Path))
		}
	}
	if len(wrong) > 0 || held < 500 || open < 50 {
		t.Fatalf("the gate (%d held, %d open):\n  %s", held, open, strings.Join(wrong, "\n  "))
	}

	// let through by the platform: it works; ended: it does not
	admin.want(422, "FEE_PASS_LONG", "POST", mURL+"/pass", map[string]any{"until": time.Now().Add(8 * 24 * time.Hour), "note": "银行慢"})
	admin.want(422, "VALIDATION", "POST", mURL+"/pass", map[string]any{"until": time.Now().Add(time.Hour)})
	sum = admin.want(200, "", "POST", mURL+"/pass", map[string]any{"until": time.Now().Add(time.Hour), "note": "银行慢"})
	if sum["locked"] != false || sum["stopped"] != true || sum["pass_until"] == nil || sum["pass_note"] != "银行慢" {
		t.Fatalf("let through: %v", sum)
	}
	owner.want(200, "", "POST", bo+"/categories", cat())
	st = owner.want(200, "", "GET", bo+"/fees/state", nil)
	if st["locked"] != false || st["stopped"] != true || st["pass_until"] == nil {
		t.Fatalf("let through, as the store reads it: %v", st)
	}
	if mine := owner.want(200, "", "GET", bo+"/fees", nil); mine["pass_until"] == nil || mine["pass_note"] != nil || len(mine["events"].([]any)) < 2 {
		t.Fatalf("the fee page while let through: %v", mine)
	}
	sum = admin.want(200, "", "DELETE", mURL+"/pass", nil)
	if sum["locked"] != true || sum["pass_until"] != nil {
		t.Fatalf("no longer let through: %v", sum)
	}
	locked(owner, "POST", bo+"/categories", cat())

	// paid off: everything works again
	admin.want(200, "", "POST", mURL+"/receipt", map[string]any{"currency": "PHP", "amount": 345, "method": "bank", "note": "银行到账"},
		"Idempotency-Key", uniq("k"))
	st = owner.want(200, "", "GET", bo+"/fees/state", nil)
	if st["locked"] != false || st["stopped"] != false || len(st["books"].([]any)) != 0 {
		t.Fatalf("paid off: %v", st)
	}
	if l := desk.want(200, "", "GET", bo+"/fees/lock", nil); l["fee_lock"] != nil {
		t.Fatalf("paid off, asked by the cashier: %v", l)
	}
	owner.want(200, "", "POST", bo+"/categories", cat())
	// what was looked up of a key is kept ten seconds (openCallerTTL): a key
	// follows its merchant within that, here as if they had passed
	locked(c, "PATCH", fmt.Sprintf("%s/items/%d", bo, f.itemID), map[string]any{"sold_out": false}, as(menuKey)...)
	httpSrv.ForgetOpenKey(menuID)
	c.want(200, "", "PATCH", fmt.Sprintf("%s/items/%d", bo, f.itemID), map[string]any{"sold_out": false}, as(menuKey)...)
	cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup",
		"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	if r := owner.want(200, "", "GET", "/auth/me", nil)["roles"].([]any)[0].(map[string]any); r["fee_lock"] != nil {
		t.Fatalf("who the owner is, paid off: %v", r)
	}
	// whoever listens with a key was told each time (§4.14): stopped, let
	// through, stopped again, paid off. The event is written for each
	// store, and this key reaches both
	_, err = a.DB.Exec(ctx, `UPDATE open_events SET created_at = created_at - interval '5 seconds' WHERE merchant_id=$1`, merchant)
	noErr(t, err)
	publishEvents(t)
	_, ev := deskAPI.want(200, "", "GET", "/events?limit=100&types=merchant.fee_locked,merchant.fee_unlocked")
	var told []string
	for _, e := range ev["data"].([]any) {
		m := e.(map[string]any)
		told = append(told, m["type"].(string))
		if o, _ := m["data"].(map[string]any)["object"].(map[string]any); o == nil || o["fee_locked"] != false {
			t.Fatalf("the merchant as it is now, in the event: %v", m)
		}
	}
	if strings.Join(slices.Compact(slices.Clone(told)), " ") != "merchant.fee_locked merchant.fee_unlocked merchant.fee_locked merchant.fee_unlocked" ||
		len(told) != 8 {
		t.Fatalf("what a key was told: %v", told)
	}
	// a key or an address of the second store alone hears the same
	var stores, each int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), min(n) FROM (SELECT count(*) AS n FROM open_events
		WHERE merchant_id=$1 AND type IN ('merchant.fee_locked', 'merchant.fee_unlocked') GROUP BY branch_id) x`, merchant).Scan(&stores, &each))
	if stores != 2 || each != 4 {
		t.Fatalf("the events of the merchant's %d stores: %d each, want 2 stores and 4", stores, each)
	}
	if bad, err := a.CheckWallet(ctx); err != nil || len(bad) > 0 {
		t.Fatalf("the books after all this: %v %v", bad, err)
	}
}
