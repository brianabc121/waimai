package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review a8647ba of the open API, second batch: permissions and privacy
// (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 2 批”). Each of these
// failed before the fix.

// twoStepUser signs a person in and turns two-step sign-in on.
func twoStepUser(t *testing.T, name string) *client {
	t.Helper()
	c := login(t, name)
	setup := c.want(200, "", "POST", "/auth/two-step/new", nil)
	secret, err := app.ParseTOTPSecret(setup["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	c.want(200, "", "POST", "/auth/two-step/on", map[string]any{"secret": setup["secret"],
		"code": app.TOTPCode(secret, time.Now()), "password": "password1"})
	return c
}

// secondStore is another store of the fixture's merchant (the boss owns
// it) with goods of its own.
func secondStore(t *testing.T, f *fixture) (branchID, itemID int64) {
	t.Helper()
	ctx := context.Background()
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
	b2, err := a.CreateBranch(ctx, app.AdminActor{ID: adminID}, mid, app.BranchInput{Name: "BGC", Slug: uniq("h2")})
	if err != nil {
		t.Fatal(err)
	}
	cat, err := a.SaveCategory(ctx, b2, 0, app.CategoryInput{Name: "C"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := a.SaveItem(ctx, b2, 0, app.ItemInput{CategoryID: cat, Name: "milk tea", Price: 7900, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	return b2, item
}

// D-1, D-8: an owner of one store of the merchant adds and changes
// addresses for that store only, and does not see the addresses of the
// stores they do not own.
func TestReviewA8647bOwnerWebhookReach(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	hook := newHookCatcher(t)
	f := newFixture(t)
	b2, _ := secondStore(t, f)
	boss := twoStepOwner(t, f)
	// U: the owner of the second store only
	uName := uniq("u")
	uid, err := a.CreateStaff(ctx, b2, app.NewUser{Username: uName, Password: "password1", DisplayName: "U", Role: "manager"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE user_branch_roles SET role='owner' WHERE user_id=$1 AND branch_id=$2`, uid, b2); err != nil {
		t.Fatal(err)
	}
	u := twoStepUser(t, uName)
	theirs := fmt.Sprintf("/merchant/branches/%d/webhooks", b2)
	in := func(extra map[string]any) map[string]any {
		m := map[string]any{"url": hook.srv.URL + "/u", "types": []string{"order.created"}, "pii": true, "password": "password1"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// the boss's address for the first store only
	boss.want(201, "", "POST", fmt.Sprintf("/merchant/branches/%d/webhooks", f.branchID),
		map[string]any{"url": hook.srv.URL + "/boss", "types": []string{"order.created"}, "branch_ids": []int64{f.branchID}, "password": "password1"})

	// D-1: not the store U does not own, nor every store
	u.want(422, "VALIDATION", "POST", theirs, in(map[string]any{"branch_ids": []int64{f.branchID}}))
	u.want(403, "FORBIDDEN", "POST", theirs, in(map[string]any{"all_branches": true}))
	made := u.want(201, "", "POST", theirs, in(map[string]any{"branch_ids": []int64{b2}}))
	wid := int64(made["webhook"].(map[string]any)["id"].(float64))
	u.ip = newClient(t).ip
	u.want(422, "VALIDATION", "PUT", fmt.Sprintf("%s/%d", theirs, wid), in(map[string]any{"branch_ids": []int64{f.branchID}}))
	u.want(403, "FORBIDDEN", "PUT", fmt.Sprintf("%s/%d", theirs, wid), in(map[string]any{"all_branches": true}))
	var stores []int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_ids FROM webhook_endpoints WHERE id=$1`, wid).Scan(&stores); err != nil {
		t.Fatal(err)
	}
	if len(stores) != 1 || stores[0] != b2 {
		t.Fatalf("U's address reaches %v", stores)
	}

	// D-8: U's list has U's own address, not the boss's for the first store
	l := u.want(200, "", "GET", theirs, nil)["webhooks"].([]any)
	if len(l) != 1 || int64(l[0].(map[string]any)["id"].(float64)) != wid {
		t.Fatalf("U's list: %v", l)
	}
	// the boss owns both: both
	if l := boss.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/webhooks", f.branchID), nil)["webhooks"].([]any); len(l) != 2 {
		t.Fatalf("the boss's list: %d", len(l))
	}

	// an order at the first store goes to the boss's address only
	httpSrv.Webhooks.Tick(ctx)
	hook.take()
	pickupOrder(t, f, verifiedCustomer(t))
	httpSrv.Webhooks.Tick(ctx)
	got := hook.take()
	if len(got) != 1 || got[0].body["type"] != "order.created" {
		t.Fatalf("the first store's order went to %d addresses", len(got))
	}
}

// D-2: an address a key made follows the key as it is now: narrowed with
// it (stores, contacts), and silent once the key no longer works.
func TestReviewA8647bKeyWebhookFollowsKey(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	tick := func() { httpSrv.Webhooks.Tick(ctx) }
	tick()
	hook := newHookCatcher(t)
	f := newFixture(t)
	b2, item2 := secondStore(t, f)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView},
		"branch_ids": []int64{f.branchID, b2}, "pii": true})
	oc := newOpenCall(t, token)
	_, w, _ := oc.write(201, "", "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/k", "types": []string{"order.created", "item.sold_out"},
		"store_ids": []string{fmt.Sprint(f.branchID), fmt.Sprint(b2)}}, "Idempotency-Key", uniq("w"))
	wid := mustID(w["data"].(map[string]any)["id"].(string))
	cust := verifiedCustomer(t)
	customer := func(g hookGot) map[string]any {
		return hookData(g)["object"].(map[string]any)["customer"].(map[string]any)
	}

	// with contacts: the number whole
	pickupOrder(t, f, cust)
	tick()
	if c := customer(onlyOf(t, hook.take(), "order.created")); c["masked"] == true {
		t.Fatalf("with contacts: %v", c)
	}

	// the key narrowed to the first store, contacts off: its address too
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/open-keys/%d", f.branchID, kid), map[string]any{"name": "erp",
		"branch_ids": []int64{f.branchID}, "perms": []string{app.PermOrderView}, "pii": false, "password": "password1"})
	httpSrv.ForgetOpenKey(kid)
	var pii bool
	var stores []int64
	if err := a.DB.QueryRow(ctx, `SELECT pii, branch_ids FROM webhook_endpoints WHERE id=$1`, wid).Scan(&pii, &stores); err != nil {
		t.Fatal(err)
	}
	if pii || len(stores) != 1 || stores[0] != f.branchID {
		t.Fatalf("the key's address after the key narrowed: pii %v, stores %v", pii, stores)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=true WHERE id=$1`, item2); err != nil {
		t.Fatal(err)
	}
	pickupOrder(t, f, cust)
	tick()
	if c := customer(onlyOf(t, hook.take(), "order.created")); c["masked"] != true {
		t.Fatalf("contacts off: %v", c)
	}

	// handed to the address, then the key runs out: nothing goes
	pickupOrder(t, f, cust)
	if _, err := a.FanOutEvents(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE api_keys SET expires_at = now() - interval '1 minute' WHERE id=$1`, kid); err != nil {
		t.Fatal(err)
	}
	httpSrv.ForgetOpenKey(kid)
	tick()
	pickupOrder(t, f, cust)
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatalf("sent for an expired key: %d", len(l))
	}
	var waiting int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM webhook_deliveries WHERE endpoint_id=$1 AND status = 'pending'`,
		wid).Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	if waiting != 0 {
		t.Fatalf("deliveries of an expired key still waiting: %d", waiting)
	}
}

// B-3: without the customers' contacts a member is found by name and
// number only: not by pieces of the phone, the address, the contact or
// the note.
func TestReviewA8647bMemberSearchNameOnly(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	phone := fmt.Sprintf("+63917%07d", time.Now().UnixNano()%1e7)
	m := owner.want(200, "", "PUT", "/merchant/branches/"+b+"/members/0", map[string]any{"phone": phone, "source": "wechat",
		"name": "Lisa Tan", "note": "VIP floor9", "address_line": "IT Park Tower 2", "contact": "wx lisa_tan88"})
	no := fmt.Sprint(m["no"])
	// four digits of the phone that are no part of the member's number
	piece := ""
	for i := 3; i+4 <= len(phone); i++ {
		if p := phone[i : i+4]; !strings.Contains(no, p) {
			piece = p
			break
		}
	}
	if piece == "" {
		t.Skip("every piece of the phone is in the member's number")
	}
	_, plainKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMemberView}})
	_, fullKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMemberView}, "pii": true})
	plain, full := newOpenCall(t, plainKey), newOpenCall(t, fullKey)
	found := func(oc *openCall, q string) int {
		t.Helper()
		_, l := oc.want(200, "", "GET", "/stores/"+b+"/members?q="+q)
		return len(l["data"].([]any))
	}
	for _, q := range []string{piece, "Tower", "lisa_tan88", "floor9"} {
		if n := found(plain, q); n != 0 {
			t.Fatalf("without contacts q=%s found %d", q, n)
		}
		if n := found(full, q); n != 1 {
			t.Fatalf("with contacts q=%s found %d", q, n)
		}
	}
	if found(plain, "Lisa") != 1 {
		t.Fatal("by name")
	}
}

// C2-4, B-4, B-8: numbers read whole (top-ups, balances, a table's bill)
// leave a trace; /balances gives the number whole or cut the open API's
// way.
func TestReviewA8647bCustomerReadsTraced(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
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
	if _, err := a.SaveStoredCampaign(ctx, f.branchID, 0, app.StoredCampaignInput{Name: "充 1000 送 100", CustomOK: true, CustomMin: 10000,
		Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 10000}}}, ownerActor); err != nil {
		t.Fatal(err)
	}
	ov, err := a.StoredOverview(ctx, f.branchID)
	if err != nil {
		t.Fatal(err)
	}
	owner := twoStepOwner(t, f)
	moneyID, moneyKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermStoredTopup, app.PermWalletView},
		"money": true, "money_caps": map[string]any{"PHP": 500000}, "pii": true})
	m := newOpenCall(t, moneyKey)
	traced := func(key int64, kind string) int {
		t.Helper()
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM api_pii_reads WHERE key_id=$1 AND kind=$2`, key, kind).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	phone := fmt.Sprintf("+63917%07d", time.Now().UnixNano()%1e7)

	// C2-4: starting one is the caller's own number; the list and the
	// confirmation are read
	_, st, _ := m.write(201, "", "POST", "/stores/"+b+"/topups", map[string]any{"phone": phone, "tier_id": fmt.Sprint(ov.Campaigns[0].Tiers[0].ID)},
		"Idempotency-Key", uniq("t"))
	top := st["data"].(map[string]any)
	if n := traced(moneyID, "customer"); n != 0 {
		t.Fatalf("traced on start: %d", n)
	}
	_, l := m.want(200, "", "GET", "/stores/"+b+"/topups?status=pending")
	if ts := l["data"].([]any); len(ts) != 1 || ts[0].(map[string]any)["phone"] != phone {
		t.Fatalf("pending: %v", l)
	}
	if n := traced(moneyID, "customer"); n != 1 {
		t.Fatalf("the list read whole, traced %d", n)
	}
	m.write(200, "", "POST", "/stores/"+b+"/topups/"+top["id"].(string)+"/confirm", map[string]any{"pay_type": "cash",
		"verify": map[string]any{"id": top["verify_id"], "code": top["dev_code"]}}, "Idempotency-Key", uniq("c"))
	if n := traced(moneyID, "customer"); n != 1 {
		t.Fatalf("one a customer a day: %d", n)
	}

	// B-4, B-8: the balances give the number whole, or cut to the country
	// code and last four; whole, traced
	fullID, fullKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermWalletView}, "pii": true})
	_, plainKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermWalletView}})
	holder := func(token string) map[string]any {
		t.Helper()
		_, out := newOpenCall(t, token).want(200, "", "GET", "/stores/"+b+"/balances")
		rows := out["data"].(map[string]any)["customers"].([]any)
		if len(rows) != 1 {
			t.Fatalf("balances: %v", out)
		}
		return rows[0].(map[string]any)
	}
	if h := holder(fullKey); h["phone"] != phone || h["stored_principal"] != float64(100000) || h["stored_bonus"] != float64(10000) {
		t.Fatalf("with contacts: %v", h)
	}
	if n := traced(fullID, "customer"); n != 1 {
		t.Fatalf("balances read whole, traced %d", n)
	}
	if h := holder(plainKey); h["phone"] != "+63••••••"+phone[len(phone)-4:] {
		t.Fatalf("without contacts: %v", h["phone"])
	}

	// C2-4: a table's bill carries its order, read whole: traced
	table, err := a.SaveTable(ctx, f.branchID, 0, app.TableInput{Name: "08", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	deskID, deskKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderManual,
		app.PermOrderHandle, app.PermTableUse}, "pii": true})
	desk := newOpenCall(t, deskKey)
	_, seat, _ := desk.write(201, "", "POST", fmt.Sprintf("/stores/%s/tables/%d/open", b, table), map[string]any{"guests": 2},
		"Idempotency-Key", uniq("s"))
	sitting := seat["data"].(map[string]any)["id"].(string)
	_, round, _ := desk.write(200, "", "POST", "/table-sessions/"+sitting+"/rounds", map[string]any{"items": []map[string]any{
		{"item_id": fmt.Sprint(f.itemID), "qty": 1}}, "expected_total": 6900}, "Idempotency-Key", uniq("r"))
	oid := mustID(round["data"].(map[string]any)["order"].(map[string]any)["id"].(string))
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM api_pii_reads WHERE key_id=$1 AND kind='order' AND object_id=$2`, deskID, oid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("the table's bill read whole, traced %d", n)
	}
	moneyOK(t, "C2-4 table round", oid)
}

// A-12, F-5: the country of a call is the CDN's only where the site says
// the CDN is in front (CF_IPCOUNTRY_TRUSTED) and the call came through our
// own proxy; otherwise none, whatever the caller sends.
func TestReviewA8647bCountryOnlyFromTheCDN(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	erp := newOpenCall(t, token)
	erp.want(200, "", "GET", "/me", "CF-IPCountry", "sg")
	httpSrv.Cfg.CFCountryTrusted = true
	t.Cleanup(func() { httpSrv.Cfg.CFCountryTrusted = false })
	erp.want(200, "", "GET", "/me", "CF-IPCountry", "jp")
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var got []string
	rows, err := a.DB.Query(ctx, `SELECT country FROM open_api_requests WHERE key_id=$1 ORDER BY id`, kid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	if len(got) != 2 || got[0] != "" || !strings.EqualFold(got[1], "jp") {
		t.Fatalf("countries %q", got)
	}
}
