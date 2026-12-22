package httpapi_test

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c (R11), batch 3 over HTTP: permissions and privacy.

// B31+B32-3, -9, -10, -12, -15: a customer's store balance is asked by the
// store's people only, with the number in the body, 30 numbers a minute a
// person; a key does not ask it, nor a table's guests with a balance; the
// customer's pay code is limited like the other things a visitor writes;
// 自动扣 closed for a number with no account is no fault of the server's.
func TestReviewR11B3BalanceRoutes(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	cashier := login(t, f.cashier)
	owner := twoStepOwner(t, f)
	phone := fmt.Sprintf("+6392%08d", time.Now().UnixNano()%1e8)
	guest := newClient(t)
	sent := guest.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})
	guest.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": sent["dev_code"].(string)})
	look := "/merchant/branches/" + b + "/customer-balance"
	ask := map[string]any{"phone": phone}

	// a key that takes orders and reads customers' contacts
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{
		"perms": []string{app.PermOrderView, app.PermOrderHandle, app.PermOrderManual, app.PermTableUse}, "pii": true})
	key := newClient(t)
	bearer := []string{"Authorization", "Bearer " + token}
	key.want(200, "", "GET", "/merchant/branches/"+b+"/orders", nil, bearer...)
	key.want(403, "KEY_NOT_ALLOWED", "POST", look, ask, bearer...)
	tid := fmt.Sprint(int64(owner.want(200, "", "POST", "/merchant/branches/"+b+"/tables", map[string]any{"name": "09", "active": true})["id"].(float64)))
	bill := cashier.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	guests := "/merchant/table-sessions/" + fmt.Sprint(int64(bill["session_id"].(float64))) + "/credit-guests"
	cashier.want(200, "", "GET", guests, nil)
	key.want(403, "KEY_NOT_ALLOWED", "GET", guests, nil, bearer...)

	// the number is not in the address any more
	if st, _ := cashier.do("GET", look+"?phone="+url.QueryEscape(phone), nil); st != 404 && st != 405 {
		t.Fatalf("GET with the number in the address: %d", st)
	}
	// 自动扣 closed for a number nobody signed up with: answered as a number
	// with an account is (it was a fault of ours, 500, which also told the
	// desk which numbers are accounts); a store that is not there: not found
	stranger := map[string]any{"phone": fmt.Sprintf("+6393%08d", time.Now().UnixNano()%1e8)}
	cashier.want(200, "", "POST", "/merchant/branches/"+b+"/customer-auto/close", stranger)
	cashier.want(200, "", "POST", "/merchant/branches/"+b+"/customer-auto/close", ask)
	guest.want(404, "NOT_FOUND", "POST", "/customer/store-credits/999999999/pay-code", nil)
	guest.want(404, "NOT_FOUND", "GET", "/customer/store-credits/999999999/auto", nil)

	// 30 numbers a minute a person (closing 自动扣 is one asked too)
	ok, limited := 0, 0
	for range 45 {
		switch st, out := cashier.do("POST", look, ask); {
		case st == 200:
			ok++
		case st == 429 && errCode(out) == "RATE_LIMITED":
			limited++
		default:
			t.Fatalf("asking the balance: %d %v", st, out)
		}
	}
	if limited == 0 || ok > 32 {
		t.Fatalf("%d answered and %d refused of 45 asked at once; 30 a minute", ok, limited)
	}
	// another person of the store still asks
	owner.want(200, "", "POST", look, ask)

	// the customer's own pay code: no balance here, and not without end
	ok, limited = 0, 0
	for range 80 {
		switch st, out := guest.do("POST", "/customer/store-credits/"+b+"/pay-code", nil); {
		case st == 429 && errCode(out) == "RATE_LIMITED":
			limited++
		case st == 409 && errCode(out) == "CREDIT_NONE":
			ok++
		default:
			t.Fatalf("the pay code: %d %v", st, out)
		}
	}
	if limited == 0 {
		t.Fatalf("80 pay codes asked at once, none refused (%d answered)", ok)
	}
}

// B31+B32-5: the look of a brand's store page is its own to who works on
// that brand; the store's own look is the main brand's.
func TestReviewR11B3ThemeOfOnesBrands(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	br := owner.want(200, "", "POST", "/merchant/branches/"+b+"/brands",
		map[string]any{"name": "好吃党", "code": fmt.Sprintf("HT%05d", time.Now().UnixNano()/1000%100000), "delivery": true, "mall_visible": true})
	brand := fmt.Sprint(br["id"])
	var deskID string
	for _, s := range owner.want(200, "", "GET", "/merchant/branches/"+b+"/staff", nil)["staff"].([]any) {
		if m := s.(map[string]any); m["username"] == f.cashier {
			deskID = fmt.Sprint(m["id"])
		}
	}
	// a manager who may decorate the store, kept to the new brand
	tb := owner.want(200, "", "GET", "/merchant/branches/"+b+"/role-perms", nil)
	owner.want(200, "", "PUT", "/merchant/branches/"+b+"/role-perms",
		map[string]any{"cashier": tb["cashier"], "manager": append(tb["manager"].([]any), app.PermStoreDesign)})
	owner.want(200, "", "PATCH", "/merchant/branches/"+b+"/staff/"+deskID, map[string]any{"role": "manager"})
	owner.want(200, "", "PUT", "/merchant/branches/"+b+"/staff/"+deskID+"/brands", map[string]any{"brand_ids": []any{br["id"]}})

	themes := "/merchant/branches/" + b + "/themes"
	look := map[string]any{"theme": "classic", "preset": "violet"}
	// the store's own look (the main brand's), with no brand named: not theirs
	desk.want(403, "BRAND_FORBIDDEN", "GET", themes, nil)
	desk.want(403, "BRAND_FORBIDDEN", "PUT", themes+"/delivery", look)
	desk.want(403, "BRAND_FORBIDDEN", "POST", themes+"/delivery/publish", nil)
	desk.want(403, "BRAND_FORBIDDEN", "POST", themes+"/delivery/discard", nil)
	desk.want(403, "BRAND_FORBIDDEN", "GET", themes+"/delivery/history", nil)
	desk.want(403, "BRAND_FORBIDDEN", "GET", "/merchant/branches/"+b+"/theme-fit", nil)
	// their brand's look is theirs
	desk.want(200, "", "GET", themes+"?brand="+brand, nil)
	desk.want(200, "", "GET", themes+"/delivery/history?brand="+brand, nil)
	// the owner as before
	owner.want(200, "", "GET", themes, nil)
	owner.want(200, "", "GET", themes+"?brand="+brand, nil)
}

// B28a…B30-4: the platform looking at a store read-only does not open its
// customers' cards: the opening was counted as the store's own and left no
// line in the platform's log.
func TestReviewR11B3PlatformOpensNoCustomerCard(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	admin, owner := adminClient(t), login(t, f.owner)
	cust := verifiedCustomer(t)
	oid := pickupOrder(t, f, cust)
	var cid int64
	if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, oid).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	card := fmt.Sprintf("/merchant/branches/%s/customer-card/%d?from=order&ref=%d", b, cid, oid)
	posts := fmt.Sprintf("/merchant/branches/%s/customer-card/%d/posts?from=order&ref=%d", b, cid, oid)
	byOrder := fmt.Sprintf("/merchant/branches/%s/orders/%d/customer-card", b, oid)
	seen := func() (n int) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM merchant_profile_seen WHERE branch_id=$1`, f.branchID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	// the platform reads the store's orders, as before
	admin.want(200, "", "GET", "/merchant/branches/"+b+"/orders", nil)
	for _, path := range []string{card, posts, byOrder} {
		admin.want(403, "READ_ONLY", "GET", path, nil)
	}
	if seen() != 0 {
		t.Fatalf("the platform's look was counted as the store's: %d", seen())
	}
	// the store opens its customer's card
	owner.want(200, "", "GET", card, nil)
	owner.want(200, "", "GET", byOrder, nil)
}
