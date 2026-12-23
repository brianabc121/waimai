package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c (R11), batch 8: what the pages of the last batch needed
// from the server.

// F13-1: a rate the page could not read ("5,000") came as null, which was
// read as 0, and 0 is "no limit" on the 15 minutes and on the merchant's
// day: one typing slip took the limit off. No number is refused; 0 written
// as 0 still means no limit.
func TestReviewR11B8LimitRateMustBeANumber(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	kid, _ := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	defer func() {
		_, _ = a.DB.Exec(ctx, `DELETE FROM api_limit_rules WHERE scope='key' AND scope_id=$1`, kid)
		_ = httpSrv.ReloadOpenLimits(ctx)
	}()
	rules := func() (n int) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM api_limit_rules WHERE scope='key' AND scope_id=$1`, kid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	admin := adminClient(t)
	for _, layer := range []string{"quarter", "merchant_daily", "read"} {
		admin.want(422, "VALIDATION", "PUT", "/admin/open-limits", map[string]any{"scope": "key", "scope_id": kid, "layer": layer, "rate": nil})
		admin.want(422, "VALIDATION", "PUT", "/admin/open-limits", map[string]any{"scope": "key", "scope_id": kid, "layer": layer})
	}
	if n := rules(); n != 0 {
		t.Fatalf("%d rules were made of no number", n)
	}
	// 0 said outright is "no limit" on the 15 minutes, as before
	admin.want(200, "", "PUT", "/admin/open-limits", map[string]any{"scope": "key", "scope_id": kid, "layer": "quarter", "rate": 0})
	var rate int
	if err := a.DB.QueryRow(ctx, `SELECT rate FROM api_limit_rules WHERE scope='key' AND scope_id=$1 AND layer='quarter'`, kid).Scan(&rate); err != nil || rate != 0 {
		t.Fatalf("the rule of 0: %d %v", rate, err)
	}
}

// F13-7: a line of the routes table is a method and a path, and its
// "see the requests" link listed every method's calls of that path. The log
// is asked by method too.
func TestReviewR11B8RequestsByMethod(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	erp := newOpenCall(t, token)
	erp.want(200, "", "GET", "/me")
	erp.want(200, "", "GET", "/me")
	// one POST, refused or not: it is in the log all the same
	if st, _, _ := erp.do("POST", "/orders/nope/refunds/quote"); st < 400 {
		t.Fatalf("a refund quote of no order: %d", st)
	}
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	admin := adminClient(t)
	count := func(q string) float64 {
		t.Helper()
		return admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/requests?key_id=%d%s", kid, q), nil)["total"].(float64)
	}
	if n := count(""); n != 3 {
		t.Fatalf("the key's calls: %v", n)
	}
	if n := count("&method=GET"); n != 2 {
		t.Fatalf("its GETs: %v", n)
	}
	for _, m := range []string{"POST", "post", "%20Post%20"} {
		l := admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/requests?key_id=%d&method=%s", kid, m), nil)
		if l["total"].(float64) != 1 || l["items"].([]any)[0].(map[string]any)["method"] != "POST" {
			t.Fatalf("its POSTs, asked as %q: %v", m, l)
		}
	}
	if n := count("&method=DELETE"); n != 0 {
		t.Fatalf("its DELETEs: %v", n)
	}
	admin.want(422, "VALIDATION", "GET", fmt.Sprintf("/admin/open-api/requests?key_id=%d&method=ABCDEFGHIJK", kid), nil)
}

// F13-12: the list of pushed orders holds the latest 500 and the page wrote
// "500 orders" over it whatever the true number. The answer says how many
// there are.
func TestReviewR11B8PushesSayHowMany(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := login(t, f.owner)
	out := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/platform-pushes", f.branchID), nil)
	if n, ok := out["total"].(float64); !ok || n != 0 || len(out["pushes"].([]any)) != 0 {
		t.Fatalf("a store nothing was pushed to: %v", out)
	}
	for _, what := range []string{"", "mismatch", "unmatched"} {
		if n, err := a.PlatformPushTotal(ctx, f.branchID, what, "", ""); err != nil || n != 0 {
			t.Fatalf("counted %q: %d %v", what, n, err)
		}
	}
	if _, err := a.PlatformPushTotal(ctx, f.branchID, "everything", "", ""); err == nil {
		t.Fatal("counted what cannot be asked for")
	}
}

// The settings of requests: an empty "claims above this go on to the owner"
// is not "no line": 1,000.00 holds (staff_request_approve.go), and the page
// wrote 不限 in the empty box. The answer says the line that holds.
func TestReviewR11B8OwnerOverDefault(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d/request-settings", f.branchID)
	set := owner.want(200, "", "GET", base, nil)
	// 1,000.00 in minor units
	if set["owner_over_default"] != 100000.0 {
		t.Fatalf("the line that holds: %v", set["owner_over_default"])
	}
	if set["owner_over"] != nil {
		t.Fatalf("a new store's own line: %v", set["owner_over"])
	}
	// set, the store's own line is the one; the default is still said
	set["owner_over"] = 50000
	got := owner.want(200, "", "PUT", base, set)
	if got["owner_over"] != 50000.0 || got["owner_over_default"] != 100000.0 {
		t.Fatalf("after setting it: %v", got)
	}
}
