package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// What the evaluation of the merchants' open API at main 96a6f25
// (2026-12-23) found, fixed: each test here failed before its fix.

// jobApplication is a job of the store with one application to it.
func jobApplication(t *testing.T, f *fixture, title string) int64 {
	t.Helper()
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=14.6, lng=120.98, address='1 Rizal St', country_code='PH', city=$2, district='D',
		opened_at=now() - interval '90 days', created_at=now() - interval '90 days' WHERE id=$1`, f.branchID, uniq("city"))
	noErr(t, err)
	job, err := a.CreateJob(ctx, f.branchID, 0, app.JobIn{Category: "waiter", Title: title, Kind: "part", Headcount: 2,
		PayMin: 70000, PayMax: 85000, PayUnit: "day", Perks: []string{"meals"}, Langs: []app.JobLang{{Code: "zh", Level: "speak"}},
		Experience: "any", Permit: "have", Body: "周六周日中午，招待客人、上菜、收台。"}, uniq("k"))
	noErr(t, err)
	// out now, whatever the platform's rules hold a new store's job for
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET status='published', phase='open' WHERE id=$1`, job.ID)
	noErr(t, err)
	cid := customerID(t, verifiedCustomer(t))
	_, err = a.SaveSeekerCard(ctx, cid, app.SeekerCard{Name: "小林", Wants: []string{"waiter"}, Kinds: []string{"part"},
		Days: []int{6, 7}, Parts: []string{"noon"}, Area: "Binondo", Langs: []app.JobLang{{Code: "zh", Level: "fluent"}},
		Experience: []app.SeekerExp{{Cat: "waiter", Span: "y1"}}, Intro: "做过一年服务员", AgeOK: true}, false)
	noErr(t, err)
	out, err := a.Apply(ctx, cid, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	return out.ID
}

// A key marks an applicant hired, and never makes the member of staff's
// account with it: staff accounts are people's to make
// (docs/OPEN_API_DESIGN.md §6.3). The hire page's own switch for that
// (add_staff) made one for a key, signed in like any cashier and out of the
// key's reach to stop.
func TestEvalKeyHireMakesNoStaffAccount(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{
		"perms": []string{app.PermHireManage, app.PermStaffView, app.PermStaffManage}, "pii": true})
	as := []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	c := keyed(t, token)
	users := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM user_branch_roles WHERE branch_id=$1`, f.branchID).Scan(&n))
		return
	}
	before := users()

	id := jobApplication(t, f, "周末服务员")
	path := fmt.Sprintf("/merchant/branches/%d/hire/applications/%d/hire", f.branchID, id)
	name := uniq("hired")
	staff := map[string]any{"username": name, "password": "password1", "display_name": "小林", "role": "cashier"}
	// however the field is spelled, as the binding reads it
	for _, field := range []string{"add_staff", "Add_Staff", "ADD_STAFF"} {
		out := c.want(403, "KEY_NOT_ALLOWED", "POST", path, map[string]any{field: true, "staff": staff}, as...)
		if d := out["error"].(map[string]any)["details"].(map[string]any); d["why"] != "never" {
			t.Fatalf("%s: %v", field, d)
		}
	}
	c.want(403, "KEY_NOT_ALLOWED", "POST", path, map[string]any{"add_staff": false, "Add_Staff": true, "staff": staff}, as...)
	if n := users(); n != before {
		t.Fatalf("a key made staff: %d, were %d", n, before)
	}
	newClient(t).want(401, "BAD_CREDENTIALS", "POST", "/auth/login", map[string]string{"username": name, "password": "password1"})
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM hire_applications WHERE id=$1`, id).Scan(&status))
	if status == "hired" {
		t.Fatal("a refused hire marked the application")
	}

	// the function refuses a key too, whatever route reaches it
	caller, err := a.OpenCallerByKey(ctx, token)
	noErr(t, err)
	_, err = a.Hire(ctx, f.branchID, caller.User, id, app.HireIn{AddStaff: true,
		Staff: app.NewUser{Username: name, Password: "password1", DisplayName: "小林", Role: "cashier"}})
	var e *app.Error
	if !errors.As(err, &e) || e.Code != "KEY_NOT_ALLOWED" {
		t.Fatalf("the function with a key: %v", err)
	}

	// hired without an account is a key's, as the page sends it
	c.want(200, "", "POST", path, map[string]any{"add_staff": false}, as...)
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM hire_applications WHERE id=$1`, id).Scan(&status))
	if status != "hired" || users() != before {
		t.Fatalf("hired by a key: %s, staff %d (were %d)", status, users(), before)
	}

	// a person with the staff page still hires with an account
	id2 := jobApplication(t, f, "平日晚班服务员")
	out := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/hire/applications/%d/hire", f.branchID, id2),
		map[string]any{"add_staff": true, "staff": staff})
	if out["user_id"] == nil || users() != before+1 {
		t.Fatalf("hired by the owner: %v, staff %d (were %d)", out, users(), before)
	}
}

// A write of the back office is a key's only when it was sorted as one
// (keyWrites): the rest are refused, where every write that was not on a
// list of refusals used to go through. The owner's own, a device paired at
// a table or a queue screen, a person's word to the platform's reviewers
// and a person's own stickers are never a key's. The back office itself
// goes on as before.
func TestEvalKeyWritesClosedUnlessSorted(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{
		"perms": []string{app.PermMenuEdit, app.PermQueueManage, app.PermStaffView}, "pii": true})
	as := []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	c := keyed(t, token)
	refused := func(method, path string, body any, why string) {
		t.Helper()
		out := c.want(403, "KEY_NOT_ALLOWED", method, path, body, as...)
		if d := out["error"].(map[string]any)["details"].(map[string]any); d["why"] != why {
			t.Fatalf("%s %s: why %v, want %s", method, path, d["why"], why)
		}
	}
	soldOut := func() (v bool) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT sold_out FROM menu_items WHERE id=$1`, f.itemID).Scan(&v))
		return
	}
	item := fmt.Sprintf("/merchant/branches/%s/items/%d", b, f.itemID)

	// a write that was sorted as a key's
	c.want(200, "", "PATCH", item, map[string]any{"sold_out": true}, as...)
	if !soldOut() {
		t.Fatal("a sorted write did nothing")
	}

	// the same write when nobody has sorted it: refused, nothing done; a
	// read beside it and the back office's own page go on
	httpapi.KeyWriteOff(t, "PATCH /api/v1/merchant/branches/:bid/items/:id")
	refused("PATCH", item, map[string]any{"sold_out": false}, "unlisted")
	if !soldOut() {
		t.Fatal("a refused write was made")
	}
	c.want(200, "", "GET", "/merchant/branches/"+b+"/menu", nil, as...)
	owner.want(200, "", "PATCH", item, map[string]any{"sold_out": false})
	if soldOut() {
		t.Fatal("the back office's own write")
	}

	// never a key's: the owner's own, a device paired, a person's word and
	// a person's own
	var screens int
	countScreens := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM queue_screens WHERE branch_id=$1`, f.branchID).Scan(&n))
		return
	}
	screens = countScreens()
	refused("POST", "/merchant/branches/"+b+"/open", map[string]any{}, "never")
	refused("PUT", "/merchant/branches/"+b+"/modes", map[string]any{}, "never")
	refused("POST", "/merchant/branches/"+b+"/platform-bindings/code", map[string]any{}, "never")
	refused("POST", "/merchant/branches/"+b+"/queue/screens", map[string]any{"name": "门口", "mode": "restaurant"}, "never")
	refused("POST", "/merchant/tables/1/devices", map[string]any{"name": "平板"}, "never")
	refused("POST", "/merchant/branches/"+b+"/training/signoffs/1/1", map[string]any{"ok": true}, "never")
	refused("POST", "/merchant/branches/"+b+"/post-comments/1/report", map[string]any{"reason": "spam"}, "never")
	refused("POST", "/merchant/branches/"+b+"/stickers/picked", map[string]any{"id": 1}, "never")
	if n := countScreens(); n != screens {
		t.Fatalf("a key paired a screen: %d, were %d", n, screens)
	}
	// a person with the queue's page still pairs one
	out := owner.want(200, "", "POST", "/merchant/branches/"+b+"/queue/screens", map[string]any{"name": "门口", "mode": "restaurant"})
	if out["code"] == nil || countScreens() != screens+1 {
		t.Fatalf("the owner's screen: %v", out)
	}
}

// A key reads who works in the store without their phones and the names
// they sign in with, at the back office's staff list as at /open/v1; a
// person reads them as before.
func TestEvalKeyReadsNoStaffContacts(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	name := uniq("cashier")
	owner.want(200, "", "POST", "/merchant/branches/"+b+"/staff", map[string]any{"username": name, "password": "password1",
		"display_name": "阿梅", "role": "cashier", "phone": "+639171234567"})
	list := func(l map[string]any) (names, users, phones []string) {
		for _, m := range l["staff"].([]any) {
			m := m.(map[string]any)
			names = append(names, fmt.Sprint(m["display_name"]))
			users = append(users, fmt.Sprint(m["username"]))
			phones = append(phones, fmt.Sprint(m["phone"]))
		}
		return
	}
	// with 顾客联系方式 and without: the staff's are not the customers'
	for _, pii := range []bool{false, true} {
		_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermStaffView}, "pii": pii})
		l := keyed(t, token).want(200, "", "GET", "/merchant/branches/"+b+"/staff", nil,
			"Authorization", "Bearer "+token, "X-Requested-With", "")
		names, users, phones := list(l)
		if !slices.Contains(names, "阿梅") {
			t.Fatalf("pii %v: the staff a key reads: %v", pii, names)
		}
		for i := range users {
			if users[i] != "" || phones[i] != "" {
				t.Fatalf("pii %v: a key read a sign-in name or a phone: %v %v", pii, users, phones)
			}
		}
	}
	_, users, phones := list(owner.want(200, "", "GET", "/merchant/branches/"+b+"/staff", nil))
	if !slices.Contains(users, name) || !slices.Contains(phones, "+639171234567") {
		t.Fatalf("the owner's staff list: %v %v", users, phones)
	}
}

// A manual order over the stable API paid from the customer's balance at
// the store moves money: without 动钱 on the key it is refused and the
// balance stays, as the back office's route has it (评估 96a6f25 第 2 批:
// a key with 动钱 off and the right to take orders spent the ₱50.00 of a
// customer who had said yes to paying from their balance).
func TestEvalKeyManualOrderBalanceNeedsMoney(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := twoStepOwner(t, f)
	b := fmt.Sprint(f.branchID)
	// a customer with ₱50.00 at the store (a refund to their balance), who
	// said yes to orders the store takes for them being paid from it
	cust := verifiedCustomer(t)
	id, _ := f.order(t, cust)
	staff := app.Actor{Type: "staff", ID: 1}
	o, err := a.Accept(ctx, id, 0, staff)
	noErr(t, err)
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, id, 1, o.ManifestVersion, staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.riderID, staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, f.riderID)
	noErr(t, err)
	_, err = checkedHandoff(a, ctx, id, staff)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, f.riderID, o.Totals.Total)
	noErr(t, err)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/refunds", id), map[string]any{
		"lines": []map[string]any{{"item_id": o.Items[0].ID, "qty": 1}}, "reason": "凉了",
		"to_credit": true, "consent": "in_person", "amount": 5000}, "Idempotency-Key", uniq("idem"))
	cust.want(200, "", "PUT", "/customer/store-credits/"+b+"/auto", map[string]any{"on": true, "cap": 100000})
	balance := func() float64 {
		t.Helper()
		items := cust.want(200, "", "GET", "/customer/store-credits", nil)["items"].([]any)
		if len(items) == 0 {
			return 0
		}
		return items[0].(map[string]any)["balance"].(float64)
	}
	if got := balance(); got != 5000 {
		t.Fatalf("the customer starts with %v, not 5000", got)
	}
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1`, id).Scan(&phone))
	orders := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1`, f.branchID).Scan(&n))
		return n
	}
	before := orders()

	var cur string
	noErr(t, a.DB.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, f.branchID).Scan(&cur))
	perms := []string{app.PermOrderView, app.PermOrderManual}
	_, plainKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "pii": true})
	_, moneyKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "pii": true, "money": true,
		"money_caps": map[string]any{cur: 1000000}})
	plain, money := newOpenCall(t, plainKey), newOpenCall(t, moneyKey)
	order := func(credit any) map[string]any {
		return map[string]any{"member": map[string]any{"phone": phone, "source": "wechat"}, "service_type": "pickup",
			"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 1}}, "credit": credit}
	}
	place := "/stores/" + b + "/manual-orders"

	// 动钱 off: refused before anything is placed, the balance as it was
	_, out, _ := plain.write(403, "KEY_NOT_ALLOWED", "POST", place, order(map[string]any{"auto": true}), "Idempotency-Key", uniq("k"))
	if why := out["error"].(map[string]any)["details"].(map[string]any)["why"]; why != "money_off" {
		t.Fatalf("why %v, want money_off", why)
	}
	if got := balance(); got != 5000 || orders() != before {
		t.Fatalf("a key with 动钱 off spent the customer's balance: %v left of 5000, %d orders more", got, orders()-before)
	}
	// the same order paid at the counter is no money of the key's
	_, out, _ = plain.write(201, "", "POST", place, order(nil), "Idempotency-Key", uniq("k"))
	if got := balance(); got != 5000 {
		t.Fatalf("an order paid at the counter took the balance: %v left of 5000", got)
	}
	moneyOK(t, "paid at the counter", openOrderID(t, out["data"].(map[string]any)["id"]))

	// 动钱 on: the balance pays what it holds, ₱50.00 of the ₱69.00
	_, out, _ = money.write(201, "", "POST", place, order(map[string]any{"auto": true}), "Idempotency-Key", uniq("k"))
	paid := out["data"].(map[string]any)["amounts"].(map[string]any)
	if got := balance(); got != 0 || paid["total"].(float64) != 6900 || paid["balance_paid"].(float64) != 5000 || paid["due"].(float64) != 1900 {
		t.Fatalf("with 动钱 on: %v left of 5000, the order %v", got, paid)
	}
	moneyOK(t, "paid from the balance", openOrderID(t, out["data"].(map[string]any)["id"]))
	if bad, err := a.CheckWallet(ctx); err != nil || len(bad) > 0 {
		t.Fatalf("the wallet after: %v %v", bad, err)
	}
}

// The routes of the stable API no other test got a yes from: one store, a
// key's webhook address from made to removed, and what a customer added to
// an order turned down and taken. Their answers' fields are in
// open_shapes.txt with every other route's (open_shapes_test.go).
func TestEvalOpenRoutesAnswer(t *testing.T) {
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{
		"perms": []string{app.PermOrderView, app.PermOrderHandle}, "pii": true})
	oc := newOpenCall(t, token)
	data := func(out map[string]any) map[string]any {
		t.Helper()
		d, _ := out["data"].(map[string]any)
		if d == nil {
			t.Fatalf("no data: %v", out)
		}
		return d
	}
	write := func(status int, method, path string, body any) map[string]any {
		t.Helper()
		_, out, _ := oc.write(status, "", method, path, body, "Idempotency-Key", uniq("k"))
		return out
	}

	_, st := oc.want(200, "", "GET", "/stores/"+b)
	if data(st)["id"] != b {
		t.Fatalf("the store: %v", st)
	}

	// an address: made, read, changed, its secret changed, tried, a
	// delivery sent again, off and on, removed
	hook := newHookCatcher(t)
	wh := data(write(201, "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/k", "types": []string{"order.created"}, "store_ids": []string{b}}))
	wid := "/webhooks/" + fmt.Sprint(wh["id"])
	_, one := oc.want(200, "", "GET", wid)
	if data(one)["id"] != wh["id"] {
		t.Fatalf("the address: %v", one)
	}
	changed := data(write(200, "PUT", wid, map[string]any{"url": hook.srv.URL + "/k2", "types": []string{"order.created", "order.cancelled"}, "store_ids": []string{b}}))
	if len(changed["types"].([]any)) != 2 {
		t.Fatalf("the address changed: %v", changed)
	}
	if rotated := data(write(200, "POST", wid+"/rotate-secret", nil)); rotated["secret"] == wh["secret"] || rotated["secret"] == nil {
		t.Fatalf("a new secret: %v", rotated)
	}
	write(200, "POST", wid+"/test", nil)
	// an order comes in: its event is delivered to the address
	cust := verifiedCustomer(t)
	id, tok := f.order(t, cust)
	publishEvents(t)
	httpSrv.Webhooks.Tick(context.Background())
	_, dl := oc.want(200, "", "GET", wid+"/deliveries")
	list, _ := dl["data"].([]any)
	if len(list) == 0 {
		t.Fatalf("the order's delivery: %v", dl)
	}
	write(200, "POST", wid+"/deliveries/"+fmt.Sprint(list[0].(map[string]any)["id"])+"/resend", nil)
	if off := data(write(200, "POST", wid+"/disable", nil)); off["status"] == wh["status"] {
		t.Fatalf("off: %v", off)
	}
	if on := data(write(200, "POST", wid+"/enable", map[string]any{})); on["status"] != wh["status"] {
		t.Fatalf("on again: %v", on)
	}
	write(200, "DELETE", wid, nil)
	oc.want(404, "NOT_FOUND", "GET", wid)

	// what the customer adds after the store took the order waits for the
	// store: turned down, then taken
	no := orderNo(t, id)
	write(200, "POST", "/orders/"+no+"/accept", map[string]any{})
	more := app.AddonInput{Items: []app.QuoteLineInput{{ItemID: f.itemID, Qty: 1}}}
	_, err := a.CustomerAddon(context.Background(), tok, uniq("k"), more)
	noErr(t, err)
	total := data(write(200, "POST", "/orders/"+no+"/add-ons/2/reject", map[string]any{"reason": "卖完了"}))["amounts"].(map[string]any)["total"]
	_, err = a.CustomerAddon(context.Background(), tok, uniq("k"), more)
	noErr(t, err)
	after := data(write(200, "POST", "/orders/"+no+"/add-ons/3/accept", map[string]any{}))
	if after["amounts"].(map[string]any)["total"].(float64) <= total.(float64) {
		t.Fatalf("the add-on taken: %v, was %v", after["amounts"], total)
	}
	moneyOK(t, "a customer's add-on taken by a key", id)
}

// openapi.json says what every route answers with and what the writes that
// take a whole form take: it said "OK" of the first and "as the back
// office's form sends it" of the second (评估 96a6f25 第 3 批).
func TestEvalOpenAPISaysFields(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	_, doc := newOpenCall(t, token).want(200, "", "GET", "/openapi.json")
	m := func(v any) map[string]any {
		x, _ := v.(map[string]any)
		return x
	}
	schemas := m(m(doc["components"])["schemas"])
	ops := 0
	for path, item := range m(doc["paths"]) {
		for method, v := range m(item) {
			ops++
			op, at := m(v), strings.ToUpper(method)+" "+path
			// the answer of a call that went through, with its fields
			var yes map[string]any
			for code, r := range m(op["responses"]) {
				if strings.HasPrefix(code, "2") {
					yes = m(m(m(m(r)["content"])["application/json"])["schema"])
				}
			}
			if len(m(yes["properties"])) == 0 {
				t.Errorf("%s: openapi.json does not say what it answers with", at)
			}
			// a write's body by its fields
			if body := m(op["requestBody"]); body != nil {
				if schema := m(m(m(body["content"])["application/json"])["schema"]); schema["properties"] == nil {
					t.Errorf("%s: openapi.json does not say the fields of its body: %v", at, schema)
				}
			}
		}
	}
	if ops < 98 {
		t.Fatalf("openapi.json has %d operations", ops)
	}
	body := func(path, method string) map[string]any {
		t.Helper()
		schema := m(m(m(m(m(m(m(doc["paths"])[path])[method])["requestBody"])["content"])["application/json"])["schema"])
		if schema == nil {
			t.Fatalf("%s %s has no body", method, path)
		}
		return schema
	}
	// a field of a schema, through the things said once ($ref) on the way
	prop := func(schema map[string]any, names ...string) map[string]any {
		for _, n := range names {
			for i := 0; i < 4; i++ {
				if any, _ := schema["anyOf"].([]any); len(any) > 0 {
					schema = m(any[0])
				}
				if ref, _ := schema["$ref"].(string); ref != "" {
					schema = m(schemas[strings.TrimPrefix(ref, "#/components/schemas/")])
				}
			}
			if n == "[]" {
				schema = m(schema["items"])
			} else {
				schema = m(m(schema["properties"])[n])
			}
		}
		return schema
	}
	// ids go in as strings, as they come out; a field the stable API
	// refuses is not offered
	manual := body("/stores/{store}/manual-orders", "post")
	if prop(manual, "items", "[]", "item_id")["type"] != "string" || prop(manual, "items", "[]", "qty")["type"] != "integer" ||
		prop(manual, "member", "phone")["type"] != "string" || prop(manual, "expected_total")["description"] == nil ||
		fmt.Sprint(manual["required"]) != "[items]" {
		t.Fatalf("the manual order's body: %v", manual)
	}
	if fmt.Sprint(body("/stores/{store}/manual-orders/quote", "post")) != fmt.Sprint(manual) {
		t.Fatal("the quote takes another body than the order")
	}
	receipt := body("/stores/{store}/stock/receipts", "post")
	if prop(receipt, "lines", "[]", "stock_item_id")["type"] != "string" || prop(receipt, "lines", "[]", "unit_qty")["type"] != "integer" ||
		prop(receipt, "pay") != nil || prop(receipt, "staff_request_id") != nil {
		t.Fatalf("the receipt's body: %v", receipt)
	}
	batch := body("/stores/{store}/coupon-batches", "post")
	if prop(batch, "valid_days")["type"] != "integer" || prop(batch, "budget") != nil || prop(batch, "country_code") != nil {
		t.Fatalf("the coupon batch's body: %v", batch)
	}
	for _, w := range [][2]string{{"/stores/{store}/items", "post"}, {"/stores/{store}/items/{item}", "put"},
		{"/stores/{store}/promotions", "post"}, {"/stores/{store}/promotions/{promotion}", "put"},
		{"/stores/{store}/coupon-batches/{batch}", "put"}, {"/stores/{store}/stock/wastes", "post"},
		{"/stores/{store}/stock/transfers", "post"}, {"/stores/{store}/stock/transfers/{transfer}/receive", "post"}} {
		if b := body(w[0], w[1]); len(m(b["properties"])) < 3 || b["description"] == nil {
			t.Fatalf("%s %s: the body %v", w[1], w[0], b)
		}
	}
	if body("/stores/{store}/items", "post")["required"] == nil || prop(body("/stores/{store}/items", "post"), "price")["type"] != "integer" {
		t.Fatal("an item's body does not say its name is needed or its price a number")
	}
	// an order is said once and the reads point at it; a write that makes
	// something says 201
	order := m(schemas["order"])
	if prop(order, "id")["type"] != "string" || prop(order, "amounts", "total")["type"] != "integer" || prop(order, "lines", "[]", "name")["type"] != "string" ||
		m(m(order["properties"])["amounts"])["$ref"] != "#/components/schemas/amounts" {
		t.Fatalf("the order: %v", order)
	}
	one := m(m(m(m(m(m(m(m(doc["paths"])["/orders/{order}"])["get"])["responses"])["200"])["content"])["application/json"])["schema"])
	if prop(one, "data")["$ref"] != "#/components/schemas/order" {
		t.Fatalf("GET /orders/{order} answers %v", one)
	}
	made := m(m(m(m(doc["paths"])["/stores/{store}/manual-orders"])["post"])["responses"])
	if made["201"] == nil || made["200"] != nil {
		t.Fatalf("a manual order answers %v", made)
	}
	// an event: object is the thing as it is when the message is sent
	event := m(schemas["Event"])
	if d := fmt.Sprint(prop(event, "data", "object")["description"]); !strings.Contains(d, "when the message is sent") {
		t.Fatalf("an event's object: %s", d)
	}
}

// 第 5 批. /open/v1 is frozen and says since when; an endpoint on its way
// out says so on every answer (Deprecation, RFC 9745; Sunset, RFC 8594; a
// link to the developers' page) and in openapi.json, and cannot be given
// less than 12 months (§6.4).
func TestEvalOpenRetiringSaysSo(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermStaffView, app.PermOrderView}})
	call := newOpenCall(t, token)
	m := func(v any) map[string]any {
		x, _ := v.(map[string]any)
		return x
	}
	staffOp := func() map[string]any {
		_, doc := call.want(200, "", "GET", "/openapi.json")
		if got := m(doc["info"])["x-hippo-frozen-since"]; got != "2026-12-23" {
			t.Fatalf("frozen since %v", got)
		}
		return m(m(m(doc["paths"])["/stores/{store}/staff"])["get"])
	}
	// nothing is on its way out: no header, nothing marked
	h, _ := call.want(200, "", "GET", "/stores/"+b+"/staff")
	if h.Get("Deprecation") != "" || h.Get("Sunset") != "" || h.Get("Link") != "" {
		t.Fatalf("an endpoint that stays: %v", h)
	}
	if op := staffOp(); op["deprecated"] != nil {
		t.Fatalf("marked deprecated: %v", op)
	}

	// what cannot be marked: less than 12 months, no such endpoint, no day, nothing instead
	const route = "GET /stores/:store/staff"
	for _, bad := range [][4]string{
		{route, "2027-01-01", "2027-12-31", "GET /stores/{store}/people"},
		{"GET /stores/:store/nothing", "2027-01-01", "2028-01-01", "GET /stores/{store}/people"},
		{route, "2027-01-01", "next year", "GET /stores/{store}/people"},
		{route, "2027-13-01", "2028-01-01", "GET /stores/{store}/people"},
		{route, "2027-01-01", "2028-01-01", " "},
	} {
		if err := httpSrv.OpenRetiring(t, bad[0], bad[1], bad[2], bad[3]); err == nil {
			t.Fatalf("marked: %v", bad)
		}
	}
	if h, _ := call.want(200, "", "GET", "/stores/"+b+"/staff"); h.Get("Deprecation") != "" {
		t.Fatal("a refused mark left its header")
	}

	// since 2027-01-01, gone 2028-01-01: every answer says so, a refusal too
	noErr(t, httpSrv.OpenRetiring(t, route, "2027-01-01", "2028-01-01", "GET /stores/{store}/people"))
	check := func(h http.Header, what string) {
		t.Helper()
		// 2027-01-01T00:00:00Z is 1798761600; 2028-01-01 is a Saturday
		if h.Get("Deprecation") != "@1798761600" || h.Get("Sunset") != "Sat, 01 Jan 2028 00:00:00 GMT" ||
			h.Get("Link") != `</developers#op-get-stores-store-staff>; rel="deprecation"; type="text/html"` {
			t.Fatalf("%s: Deprecation %q, Sunset %q, Link %q", what, h.Get("Deprecation"), h.Get("Sunset"), h.Get("Link"))
		}
	}
	h, out := call.want(200, "", "GET", "/stores/"+b+"/staff")
	check(h, "the answer")
	if _, ok := out["data"].([]any); !ok {
		t.Fatalf("it answers as before: %v", out)
	}
	h, _ = newOpenCall(t, "").want(401, "UNAUTHENTICATED", "GET", "/stores/"+b+"/staff")
	check(h, "without a key")
	if h, _ := call.want(200, "", "GET", "/stores/"+b+"/orders"); h.Get("Deprecation") != "" || h.Get("Sunset") != "" {
		t.Fatalf("another endpoint: %v", h)
	}
	op := staffOp()
	if op["deprecated"] != true || op["x-hippo-deprecated-since"] != "2027-01-01" || op["x-hippo-sunset"] != "2028-01-01" ||
		op["x-hippo-instead"] != "GET /stores/{store}/people" {
		t.Fatalf("openapi.json: %v", op)
	}
}

// 第 6 批. A read-only key reads and changes nothing, whatever its
// permissions, at the stable API and at the back office's routes; it
// cannot have 动钱 on; made to write again, it writes.
func TestEvalReadOnlyKey(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	var cur string
	noErr(t, a.DB.QueryRow(context.Background(), `SELECT currency FROM branches WHERE id=$1`, f.branchID).Scan(&cur))
	perms := []string{app.PermOrderView, app.PermOrderManual, app.PermMenuSoldOut, app.PermMenuEdit}
	// 动钱 and read-only together: refused, the field named
	st, out := owner.do("POST", "/merchant/branches/"+b+"/open-keys", map[string]any{"name": uniq("ro"), "all_branches": true, "perms": perms,
		"read_only": true, "money": true, "money_caps": map[string]any{cur: 100000}, "password": "password1"})
	if d, _ := out["error"].(map[string]any); st != 422 || errCode(out) != "VALIDATION" || fmt.Sprint(d["details"]) != "map[field:read_only]" {
		t.Fatalf("a read-only key that moves money: %d %v", st, out)
	}
	id, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "read_only": true})
	call := newOpenCall(t, token)
	why := func(out map[string]any) any {
		d, _ := out["error"].(map[string]any)["details"].(map[string]any)
		return d["why"]
	}
	// it says so of itself, and reads
	_, me := call.want(200, "", "GET", "/me")
	if got := me["data"].(map[string]any)["key"].(map[string]any)["read_only"]; got != true {
		t.Fatalf("/me read_only: %v", got)
	}
	call.want(200, "", "GET", "/stores/"+b+"/orders")
	back := keyed(t, token)
	back.want(200, "", "GET", "/merchant/branches/"+b+"/menu", nil, "Authorization", "Bearer "+token, "X-Requested-With", "")

	// a write of the stable API, one it has the permission for: refused at the door
	order := map[string]any{"service_type": "pickup", "member": map[string]any{"phone": "+639171230066", "source": "wechat"},
		"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 1}}}
	orders := func() (n int) {
		noErr(t, a.DB.QueryRow(context.Background(), `SELECT count(*) FROM orders WHERE branch_id=$1`, f.branchID).Scan(&n))
		return n
	}
	before := orders()
	_, out, _ = call.write(403, "KEY_NOT_ALLOWED", "POST", "/stores/"+b+"/manual-orders", order, "Idempotency-Key", uniq("k"))
	if why(out) != "read_only" || orders() != before {
		t.Fatalf("a read-only key's order: why %v, %d orders more", why(out), orders()-before)
	}
	// a quote changes nothing and is refused all the same: the key sends GET only
	_, out, _ = call.write(403, "KEY_NOT_ALLOWED", "POST", "/stores/"+b+"/manual-orders/quote", order, "Idempotency-Key", uniq("k"))
	if why(out) != "read_only" {
		t.Fatalf("a read-only key's quote: why %v", why(out))
	}
	// and a write of the back office's
	item := fmt.Sprintf("/merchant/branches/%s/items/%d", b, f.itemID)
	out = back.want(403, "KEY_NOT_ALLOWED", "PATCH", item, map[string]any{"sold_out": true}, "Authorization", "Bearer "+token, "X-Requested-With", "")
	if why(out) != "read_only" {
		t.Fatalf("a read-only key at the back office: why %v", why(out))
	}

	// the owner lets it write: it does; the list says which it is
	keys := owner.want(200, "", "GET", "/merchant/branches/"+b+"/open-keys", nil)
	found := false
	for _, k := range keys["keys"].([]any) {
		if k := k.(map[string]any); int64(k["id"].(float64)) == id {
			found = k["read_only"] == true
		}
	}
	if !found {
		t.Fatalf("the list does not mark the read-only key: %v", keys)
	}
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%s/open-keys/%d", b, id), map[string]any{"name": uniq("rw"), "all_branches": true,
		"perms": perms, "read_only": false, "password": "password1"})
	call.write(201, "", "POST", "/stores/"+b+"/manual-orders", order, "Idempotency-Key", uniq("k"))
	if orders() != before+1 {
		t.Fatalf("made to write again: %d orders more", orders()-before)
	}
}

// 第 6 批. A body that does not fit says which field, with its place in a
// list, and what it should have been (§6.4).
func TestEvalBodyErrorsNameTheField(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderManual}})
	call := newOpenCall(t, token)
	place := "/stores/" + b + "/manual-orders"
	item := fmt.Sprint(f.itemID)
	details := func(body any) (map[string]any, string) {
		t.Helper()
		_, out, _ := call.write(422, "VALIDATION", "POST", place, body, "Idempotency-Key", uniq("k"))
		e := out["error"].(map[string]any)
		d, _ := e["details"].(map[string]any)
		return d, fmt.Sprint(e["message"])
	}
	order := func(items ...map[string]any) map[string]any {
		return map[string]any{"service_type": "pickup", "member": map[string]any{"phone": "+639171230067", "source": "wechat"}, "items": items}
	}
	// the second line's quantity is a word
	d, msg := details(order(map[string]any{"item_id": item, "qty": 1}, map[string]any{"item_id": item, "qty": "two"}))
	if d["field"] != "items[1].qty" || d["expected"] != "integer" || d["got"] != "string" ||
		msg != "invalid JSON body: items[1].qty must be an integer, not a string" {
		t.Fatalf("a quantity that is a word: %v %q", d, msg)
	}
	// an id that is no string of digits: ids are strings here
	d, msg = details(order(map[string]any{"item_id": "abc", "qty": 1}))
	if d["field"] != "items[0].item_id" || d["expected"] != "id" || !strings.Contains(msg, "must be an id (a string of digits)") {
		t.Fatalf("an id that is a word: %v %q", d, msg)
	}
	// a list where an object goes, deeper
	d, _ = details(map[string]any{"service_type": "pickup", "member": []string{"x"}, "items": []map[string]any{{"item_id": item, "qty": 1}}})
	if d["field"] != "member" || d["expected"] != "object" || d["got"] != "array" {
		t.Fatalf("a list for the member: %v", d)
	}
	// the log of calls names the field too (调用记录)
	noErr(t, httpSrv.OpenStats.Flush(context.Background()))
	var field string
	noErr(t, a.DB.QueryRow(context.Background(), `SELECT field FROM open_api_requests WHERE key_id=$1 AND code='VALIDATION'
		ORDER BY id DESC LIMIT 1`, kid).Scan(&field))
	if field != "member" {
		t.Fatalf("the log's field: %q", field)
	}
}

// 第 6 批. The RateLimit header names what is left as the IETF draft now
// does (a, w), beside the names it had from the first day (r, t).
func TestEvalRateLimitNames(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	h, _ := newOpenCall(t, token).want(200, "", "GET", "/me")
	// "read";r=19;t=1;a=19;w=1, "15m";r=4999;t=…;a=4999;w=…
	re := regexp.MustCompile(`^"read";r=(\d+);t=(\d+);a=(\d+);w=(\d+), "15m";r=(\d+);t=(\d+);a=(\d+);w=(\d+)$`)
	m := re.FindStringSubmatch(h.Get("RateLimit"))
	if m == nil || m[1] != m[3] || m[2] != m[4] || m[5] != m[7] || m[6] != m[8] {
		t.Fatalf("RateLimit: %q", h.Get("RateLimit"))
	}
	if !strings.HasPrefix(h.Get("RateLimit-Policy"), `"read";q=`) {
		t.Fatalf("RateLimit-Policy: %q", h.Get("RateLimit-Policy"))
	}
}

// 第 6 批. What the stable API's description says in English it says in
// Chinese too: every endpoint's summary, every parameter's note and every
// field's note of a write's body carries its Chinese beside it, and the table
// of them (open_zh.go) holds no sentence the description no longer says.
func TestEvalOpenDocsInChinese(t *testing.T) {
	_, doc := newOpenCall(t, "").want(200, "", "GET", "/openapi.json")
	m := func(v any) map[string]any {
		x, _ := v.(map[string]any)
		return x
	}
	chinese := regexp.MustCompile(`\p{Han}`)
	said := map[string]bool{}
	missing := []string{}
	// has checks one thing that carries a sentence under key
	has := func(where string, thing map[string]any, key string) {
		en, _ := thing[key].(string)
		if en == "" {
			return
		}
		said[en] = true
		if zh, _ := thing["x-hippo-"+key+"-zh"].(string); !chinese.MatchString(zh) {
			missing = append(missing, fmt.Sprintf("%s: %q", where, en))
		}
	}
	var fields func(where string, schema map[string]any)
	fields = func(where string, schema map[string]any) {
		has(where, schema, "description")
		for name, p := range m(schema["properties"]) {
			fields(where+"."+name, m(p))
		}
		if items := m(schema["items"]); items != nil {
			fields(where+"[]", items)
		}
	}
	ops := 0
	for path, item := range m(doc["paths"]) {
		for method, v := range m(item) {
			op := m(v)
			where := strings.ToUpper(method) + " " + path
			ops++
			if s, _ := op["summary"].(string); s == "" {
				t.Fatalf("%s has no summary", where)
			}
			has(where, op, "summary")
			params, _ := op["parameters"].([]any)
			for _, p := range params {
				has(where+" "+fmt.Sprint(m(p)["name"]), m(p), "description")
			}
			body := m(op["requestBody"])
			has(where+" body", body, "description")
			fields(where+" body", m(m(m(body["content"])["application/json"])["schema"]))
		}
	}
	if ops != len(httpSrv.OpenRouteList()) || ops < 98 {
		t.Fatalf("%d endpoints described, %d routes", ops, len(httpSrv.OpenRouteList()))
	}
	// an event, which the webhooks send
	fields("Event", m(m(m(doc["components"])["schemas"])["Event"]))
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("%d sentences of the description have no Chinese in open_zh.go:\n%s", len(missing), strings.Join(missing, "\n"))
	}
	stale := []string{}
	for en := range httpapi.OpenZh() {
		if !said[en] {
			stale = append(stale, en)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("%d sentences in open_zh.go that the description no longer says:\n%s", len(stale), strings.Join(stale, "\n"))
	}
	// two of them, as written
	me := m(m(m(doc["paths"])["/me"])["get"])
	if me["summary"] != "The key: its stores, permissions and limits" || me["x-hippo-summary-zh"] != "这把密钥：能碰的门店、权限和额度" {
		t.Fatalf("GET /me: %v / %v", me["summary"], me["x-hippo-summary-zh"])
	}
	accept := m(m(m(m(m(m(m(m(doc["paths"])["/orders/{order}/accept"])["post"])["requestBody"])["content"])["application/json"])["schema"])["properties"])
	if v := m(accept["expected_version"]); v["x-hippo-description-zh"] != "你看到的订单版本；这之后订单又变过就回 409 VERSION_CONFLICT。0 或不填不检查" {
		t.Fatalf("expected_version: %v", v)
	}
}

// 第 6 批. A caller that asks for Chinese (Accept-Language) reads the open
// API's own errors in Chinese, the English after it in brackets; without the
// header, and for a code that is a call's own business, the message is as it
// was (§6.4).
func TestEvalOpenErrorsInChinese(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderManual}, "read_only": true})
	call := newOpenCall(t, token)
	msg := func(out map[string]any) string {
		e, _ := out["error"].(map[string]any)
		return fmt.Sprint(e["message"])
	}
	han := regexp.MustCompile(`\p{Han}`)

	// a permission the key lacks: in English as ever, in Chinese when asked
	_, out := call.want(403, "FORBIDDEN", "GET", "/stores/"+b+"/members")
	en := msg(out)
	if en == "" || han.MatchString(en) {
		t.Fatalf("without Accept-Language: %q", en)
	}
	for _, lang := range []string{"zh-CN,zh;q=0.9,en;q=0.8", "zh-TW", "zh"} {
		_, out = call.want(403, "FORBIDDEN", "GET", "/stores/"+b+"/members", "Accept-Language", lang)
		if got := msg(out); got != "密钥没勾这项权限，或者碰不到这家店（"+en+"）" {
			t.Fatalf("Accept-Language %s: %q", lang, got)
		}
	}
	// English first: English
	_, out = call.want(403, "FORBIDDEN", "GET", "/stores/"+b+"/members", "Accept-Language", "en-US,zh;q=0.5")
	if msg(out) != en {
		t.Fatalf("English asked first: %q", msg(out))
	}
	// a code answered for several reasons says which (details.why)
	st, _, out := call.do("POST", "/stores/"+b+"/manual-orders/quote", "Accept-Language", "zh-CN", "Idempotency-Key", uniq("k"))
	if st != 403 || errCode(out) != "KEY_NOT_ALLOWED" ||
		msg(out) != "这把密钥是只读的：只能读（GET），不能改任何东西（this key is read-only: it reads (GET) and changes nothing）" {
		t.Fatalf("a read-only key's write in Chinese: %d %q", st, msg(out))
	}
	// no key at all
	_, out = newOpenCall(t, "").want(401, "UNAUTHENTICATED", "GET", "/me", "Accept-Language", "zh")
	if !strings.HasPrefix(msg(out), "没带 Authorization 头（") {
		t.Fatalf("no key, in Chinese: %q", msg(out))
	}
	// the back office reached with a key speaks Chinese too; a person signed in there reads what they always did
	back := keyed(t, token)
	out = back.want(403, "KEY_NOT_ALLOWED", "PATCH", fmt.Sprintf("/merchant/branches/%s/items/%d", b, f.itemID), map[string]any{"sold_out": true},
		"Authorization", "Bearer "+token, "X-Requested-With", "", "Accept-Language", "zh-CN")
	if !strings.HasPrefix(msg(out), "这把密钥是只读的：") {
		t.Fatalf("a key at the back office, in Chinese: %q", msg(out))
	}
	st, out = owner.do("GET", "/merchant/branches/999999999/menu", nil, "Accept-Language", "zh-CN")
	if st < 400 || han.MatchString(msg(out)) {
		t.Fatalf("a person at the back office: %d %q", st, msg(out))
	}

	// by code, by reason, and none for a call's own business
	for _, c := range []struct {
		code    string
		details any
		en, zh  string
	}{
		{"VALIDATION", map[string]any{"field": "items[1].qty"}, "invalid JSON body: items[1].qty must be an integer, not a string",
			"参数不对（invalid JSON body: items[1].qty must be an integer, not a string）"},
		{"KEY_NOT_ALLOWED", map[string]any{"why": "money_off"}, "this moves money: the owner turns on 动钱 on the key",
			"这个接口动钱：要店主先在密钥上打开“动钱”（this moves money: the owner turns on 动钱 on the key）"},
		{"KEY_NOT_ALLOWED", map[string]any{"why": "something new"}, "x", "密钥现在不能调这个接口（x）"},
		{"KEY_NOT_ALLOWED", nil, "", "密钥现在不能调这个接口"},
		{"PHONE_TOO_SHORT", map[string]any{"field": "member.phone"}, "the number is too short", "号码写得不对（the number is too short）"},
		{"RATE_LIMITED", map[string]any{"limit": "read"}, "too many calls", "超过额度：按 Retry-After 等（too many calls）"},
		{"SOLD_OUT", nil, "an item is sold out", ""},
		{"STORED_CHANGED", map[string]any{"why": "read_only"}, "the amount changed", ""},
	} {
		if got := httpapi.OpenErrorZhOf(c.code, c.details, c.en); got != c.zh {
			t.Fatalf("%s %v: %q, want %q", c.code, c.details, got, c.zh)
		}
	}
}
