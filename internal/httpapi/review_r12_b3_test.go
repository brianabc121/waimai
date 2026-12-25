package httpapi_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), third batch: what is
// read over HTTP by those it is not for. Each test here failed before its fix.

// B28a…-5: a key reads no phone and no sign-in name of a rider, on the list
// of the riders and on the dispatch desk, though it may read the customers'
// contacts; a person reads them as before.
func TestReviewR12B3KeyReadsNoRiderContacts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := twoStepOwner(t, f)
	_, err := a.DB.Exec(ctx, `UPDATE users SET phone='+639171234567' WHERE id=$1`, f.riderID)
	noErr(t, err)
	var login string
	noErr(t, a.DB.QueryRow(ctx, `SELECT username FROM users WHERE id=$1`, f.riderID).Scan(&login))
	b := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	riders := func(l map[string]any) string {
		t.Helper()
		list := l["riders"].([]any)
		if len(list) == 0 {
			t.Fatal("no rider on it")
		}
		return fmt.Sprint(list...)
	}
	// without 顾客联系方式 a key does not open these pages at all
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermRiderView, app.PermDeliveryDispatch}, "pii": true})
	for _, path := range []string{"/riders", "/dispatch"} {
		l := riders(keyed(t, token).want(200, "", "GET", b+path, nil, "Authorization", "Bearer "+token, "X-Requested-With", ""))
		if strings.Contains(l, "9171234567") || strings.Contains(l, login) {
			t.Fatalf("a key reads at %s: %s", path, l)
		}
	}
	for _, path := range []string{"/riders", "/dispatch"} {
		if l := riders(owner.want(200, "", "GET", b+path, nil)); !strings.Contains(l, "9171234567") {
			t.Fatalf("the owner at %s: %s", path, l)
		}
	}
}

// B34-12: a key hears of an export what it may read of it: one for the bills
// alone nothing of the reconciliation's, by the list of events and at its
// address.
func TestReviewR12B3ExportReadyFollowsTheKey(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	httpSrv.Webhooks.Tick(ctx)
	hook := newHookCatcher(t)
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	b := fmt.Sprint(f.branchID)
	_, booksKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermBills, app.PermReconcile}})
	_, billsKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermBills}})
	books, bills := newOpenCall(t, booksKey), newOpenCall(t, billsKey)
	bills.write(201, "", "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/k", "types": []string{"export.ready"},
		"store_ids": []string{b}}, "Idempotency-Key", uniq("w"))
	day := time.Now().Format("2006-01-02")
	ids := map[string]string{}
	for _, kind := range []string{"bills", "reconciliation"} {
		_, out, _ := books.write(202, "", "POST", "/stores/"+b+"/exports", map[string]any{"kind": kind, "from": day, "to": day}, "Idempotency-Key", uniq("x"))
		ids[out["data"].(map[string]any)["id"].(string)] = kind
	}
	_, err := httpSrv.BuildExports(ctx)
	noErr(t, err)
	publishEvents(t)
	heard := func(c *openCall) (kinds []string) {
		t.Helper()
		_, evs := c.want(200, "", "GET", "/events?types=export.ready&store_id="+b)
		for _, e := range evs["data"].([]any) {
			kinds = append(kinds, ids[e.(map[string]any)["data"].(map[string]any)["object_id"].(string)])
		}
		slices.Sort(kinds)
		return kinds
	}
	if k := heard(books); !slices.Equal(k, []string{"bills", "reconciliation"}) {
		t.Fatalf("a key for both: %v", k)
	}
	if k := heard(bills); !slices.Equal(k, []string{"bills"}) {
		t.Fatalf("a key for the bills: %v", k)
	}
	httpSrv.Webhooks.Tick(ctx)
	var sent []string
	for _, g := range hook.take() {
		sent = append(sent, ids[hookData(g)["object_id"].(string)])
	}
	if !slices.Equal(sent, []string{"bills"}) {
		t.Fatalf("sent to its address: %v", sent)
	}
	var waiting int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM webhook_deliveries d JOIN webhook_endpoints w ON w.id = d.endpoint_id
		WHERE w.url=$1 AND d.status='pending'`, hook.srv.URL+"/k").Scan(&waiting))
	if waiting != 0 {
		t.Fatalf("%d deliveries still wait", waiting)
	}
}

// B35…-4: who reads an order at the store reads how its change goes, not how
// much its customer still may keep, which says what they hold: 50,000.00 is
// the most one may, so a room of 42,000.00 is a balance of 8,000.00.
func TestReviewR12B3OrderHidesTheBalance(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		c := context.Background()
		if _, err := a.DB.Exec(c, `UPDATE cash_rules SET verified_at=NULL, verified_by=NULL WHERE country='PH'`); err != nil {
			t.Error(err)
		}
		if err := a.SaveStoredCountry(c, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH"}); err != nil {
			t.Error(err)
		}
	})
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	adminClient(t).want(200, "", "PUT", "/admin/cash-rules/PH", map[string]any{"notes": []int64{5000, 10000, 20000, 50000, 100000},
		"coins": []int64{100, 500, 1000, 2000}, "min_unit": 100, "rounding": "down", "big_notes": []int64{100000, 50000}, "habit": "",
		"verified": true, "change_credit": true, "change_max": 0, "change_notes": true})
	cust, cashier := verifiedCustomer(t), login(t, f.cashier)
	place := func() int64 {
		t.Helper()
		q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery", "zone_id": f.zoneID,
			"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
		if c := q["change"].(map[string]any); c["allowed"] != true || c["room"] != float64(5000000) {
			t.Fatalf("their own quote says what they may still keep: %v", c)
		}
		return placedID(t, cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann",
			"address_line": "1 Main", "cash_tender": 50000, "change_to": "credit"}, "Idempotency-Key", uniq("key")))
	}
	id := place()
	rule := func(o map[string]any) map[string]any {
		t.Helper()
		tc, _ := o["tender_change"].(map[string]any)
		if tc == nil || tc["store"] != float64(38100) {
			t.Fatalf("how the change goes: %v; hand-worked 500.00 − 119.00 = 381.00 stored", tc)
		}
		return tc["rule"].(map[string]any)
	}
	one := fmt.Sprintf("/merchant/orders/%d", id)
	if r := rule(cashier.want(200, "", "GET", one, nil)); r["room"] != nil || r["last"] != nil {
		t.Fatalf("the cashier reads what the customer may still keep: %v", r)
	}
	list := cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/orders", f.branchID), nil)["orders"].([]any)
	for _, o := range list {
		if o := o.(map[string]any); int64(o["id"].(float64)) == id && rule(o)["room"] != nil {
			t.Fatal("the list of orders says it")
		}
	}
}
