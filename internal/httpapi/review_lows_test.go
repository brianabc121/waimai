package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/SECURITY_REVIEW_NEW_MODULES.md R19: the warehouses are the merchant's,
// for all its stores: a manager does not add or change them.
func TestParcelWarehousesOwnersOnly(t *testing.T) {
	f := newFixture(t)
	user := uniq("m")
	if _, err := a.CreateStaff(context.Background(), f.branchID, app.NewUser{Username: user, Password: "password1", DisplayName: "M",
		Role: "manager"}); err != nil {
		t.Fatal(err)
	}
	m := login(t, user)
	b := fmt.Sprint(f.branchID)
	m.want(403, "OWNER_ONLY", "POST", "/merchant/branches/"+b+"/parcel/warehouses", map[string]any{"name": "仓"})
	m.want(403, "OWNER_ONLY", "PUT", "/merchant/branches/"+b+"/parcel/warehouses/1", map[string]any{"name": "仓"})
}

// R37: a customer's cards are looked up with the number in the body, out of
// the addresses the access logs keep.
func TestPackLookupByBody(t *testing.T) {
	f := newFixture(t)
	o := login(t, f.owner)
	b := fmt.Sprint(f.branchID)
	out := o.want(200, "", "POST", "/merchant/branches/"+b+"/pack-lookup", map[string]any{"phone": "+639170000123"})
	if items, ok := out["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("a number with no cards: %v", out)
	}
	o.want(200, "", "GET", "/merchant/branches/"+b+"/packs", nil)
}
