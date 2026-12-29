package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The 全部订单 page asks with all=1 and gets the dine-in bills too; without it
// the list is the delivery desk's.
func TestAllOrdersOverHTTP(t *testing.T) {
	f := newFixture(t)
	table, err := a.SaveTable(context.Background(), f.branchID, 0, app.TableInput{Name: "02", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	cashier := login(t, f.cashier)
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/tables/%d/open", table), map[string]any{"guests": 2})
	base := fmt.Sprintf("/merchant/branches/%d/orders", f.branchID)
	if o := list(cashier.want(200, "", "GET", base+"?scope=active", nil), "orders"); len(o) != 0 {
		t.Fatalf("the desk's list: %v", o)
	}
	o := list(cashier.want(200, "", "GET", base+"?all=1&scope=active", nil), "orders")
	if len(o) != 1 || o[0].(map[string]any)["service_type"] != "dine_in" || o[0].(map[string]any)["table_name"] != "02" ||
		o[0].(map[string]any)["table_id"] != float64(table) {
		t.Fatalf("every kind: %v", o)
	}
	login(t, f.rider).want(403, "FORBIDDEN", "GET", base+"?all=1", nil)
}
