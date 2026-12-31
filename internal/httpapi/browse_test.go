package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
)

// The plaza's pages are read so often a minute (docs/PLAZA_CHANNELS_PERF_DESIGN.md
// SP15): one signed in by their account, another by their address. Who is
// over is only written down for the first seven days, then refused; the
// platform sees who, and says from when.
func TestBrowseLimit(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	put := func(blocking bool) map[string]any {
		t.Helper()
		return admin.want(200, "", "PUT", "/admin/browse-limit", map[string]any{"blocking": blocking})
	}
	t.Cleanup(func() { put(false); _, _ = a.DB.Exec(ctx, `DELETE FROM browse_over`) })
	if out := put(false); out["blocking"] != false {
		t.Fatalf("only written down: %v", out)
	}
	// one account reads on until it is over: still answered, but written down
	cust, other := verifiedCustomer(t), verifiedCustomer(t)
	id := int64(cust.want(200, "", "GET", "/customer/session", nil)["customer_id"].(float64))
	over := func() (n int) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(n), 0)::int FROM browse_over WHERE who = $1`, fmt.Sprintf("c:%d", id)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := 0; over() == 0; i++ {
		if i > 1000 {
			t.Fatal("never over")
		}
		for range 20 {
			cust.want(200, "", "GET", "/yp/categories", nil)
		}
	}
	out := admin.want(200, "", "GET", "/admin/browse-limit", nil)
	most, _ := out["most"].([]any)
	if out["accounts"] != 1.0 || out["addresses"] != 0.0 || len(most) != 1 || most[0].(map[string]any)["customer_id"] != float64(id) || out["n"] != 1.0 {
		t.Fatalf("who was over: %v", out)
	}
	// from now on refused, on every page of the plaza's; another account at
	// the same address is not, nor anybody anywhere else
	put(true)
	// (five a second still pass, so ask until one is refused)
	for _, path := range []string{"/yp/categories", "/news/today"} {
		status, out := 0, map[string]any(nil)
		for i := 0; i < 50 && status != http.StatusTooManyRequests; i++ {
			status, out = cust.do("GET", path, nil)
		}
		if status != http.StatusTooManyRequests || errCode(out) != "RATE_LIMITED" {
			t.Fatalf("%s is not refused: %d %v", path, status, out)
		}
	}
	other.want(200, "", "GET", "/yp/categories", nil)
	newClient(t).want(200, "", "GET", "/yp/categories", nil)
	cust.want(200, "", "GET", "/customer/session", nil)
	// written down again for seven days
	if out := put(false); out["blocking"] != false {
		t.Fatalf("only written down again: %v", out)
	}
	cust.want(200, "", "GET", "/yp/categories", nil)
	// the platform's own
	cust.want(401, "UNAUTHENTICATED", "GET", "/admin/browse-limit", nil)
}
