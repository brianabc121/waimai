package httpapi_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// Who is signed in is answered from memory for ten seconds to a request that
// only reads (docs/PERFORMANCE_DESIGN.md P8). Nobody may do anything with
// what they no longer may, and nobody stopped here goes on looking.
func TestWhoAsksFromMemory(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	uid := fmt.Sprint(int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64)))
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	setRole := func(role string) {
		t.Helper()
		sql(`UPDATE user_branch_roles SET role=$2 WHERE user_id=$1`, uid, role)
	}

	// A change behind this process's back, and its hint lost: they see on
	// for a while, the write and the question who they are read it afresh.
	id, _ := f.order(t, verifiedCustomer(t))
	accept := fmt.Sprintf("/merchant/orders/%d/accept", id)
	cashier.want(200, "", "GET", b+"/orders?scope=active", nil)
	setRole("staff")
	cashier.want(200, "", "GET", b+"/orders?scope=active", nil)
	if role := cashier.want(200, "", "GET", "/auth/me", nil)["roles"].([]any)[0].(map[string]any)["role"]; role != "staff" {
		t.Fatalf("/auth/me says %v", role)
	}
	cashier.want(403, "FORBIDDEN", "POST", accept, map[string]any{})
	// and the write made the process forget what it knew of them
	cashier.want(403, "FORBIDDEN", "GET", b+"/orders?scope=active", nil)

	// the hint another process sends
	setRole("cashier")
	sql(`SELECT pg_notify('waimai_events', json_build_object('b', $1::bigint, 'ra', json_build_array($2::bigint))::text)`, f.branchID, uid)
	until(t, "the hint of a changed role", func() bool {
		st, _ := cashier.do("GET", b+"/orders?scope=active", nil)
		return st == 200
	})

	// somebody else of the store changes something: nothing old afterwards
	setRole("staff")
	cashier.want(200, "", "GET", b+"/orders?scope=active", nil)
	owner.want(200, "", "POST", accept, map[string]any{})
	cashier.want(403, "FORBIDDEN", "GET", b+"/orders?scope=active", nil)
	setRole("cashier")
	owner.want(200, "", "PATCH", b+"/staff/"+uid, map[string]any{"display_name": "Cara"})
	cashier.want(200, "", "GET", b+"/orders?scope=active", nil)

	// stopped by the owner: at once, for what they look at too
	owner.want(200, "", "PATCH", b+"/staff/"+uid, map[string]any{"active": false})
	cashier.want(401, "UNAUTHENTICATED", "GET", b+"/orders?scope=active", nil)

	// signed out: the cookie that somebody kept is worth nothing
	kept := newClient(t)
	for k, v := range owner.cookies {
		kept.cookies[k] = v
	}
	kept.want(200, "", "GET", b+"/orders?scope=active", nil)
	owner.want(200, "", "POST", "/auth/logout", nil)
	kept.want(401, "UNAUTHENTICATED", "GET", b+"/orders?scope=active", nil)
}

// A page's requests come together, while others of the store write (-race).
func TestWhoAsksTogether(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	uid := fmt.Sprint(int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64)))
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for range 10 {
				if st, out := cashier.do("GET", b+"/orders?scope=active", nil); st != 200 {
					t.Errorf("%d %v", st, out)
				}
			}
		})
	}
	for i := range 5 {
		owner.want(200, "", "PATCH", b+"/staff/"+uid, map[string]any{"display_name": fmt.Sprint("C", i)})
	}
	wg.Wait()
	owner.want(200, "", "PATCH", b+"/staff/"+uid, map[string]any{"active": false})
	cashier.want(401, "UNAUTHENTICATED", "GET", b+"/orders?scope=active", nil)
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited 5 seconds for %s", what)
}
