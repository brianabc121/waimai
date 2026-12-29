package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// openedTable opens a table at the desk with one dish of the store on it,
// which the kitchen starts when started: the order's id and version.
func openedTable(t *testing.T, f *fixture, desk, kitchen *client, started bool) (id int64, version any) {
	t.Helper()
	table, err := a.SaveTable(context.Background(), f.branchID, 0, app.TableInput{Name: uniq("T"), Active: true})
	if err != nil {
		t.Fatal(err)
	}
	b := desk.want(200, "", "POST", fmt.Sprintf("/merchant/tables/%d/open", table), map[string]any{"guests": 2})
	b = desk.want(200, "", "POST", fmt.Sprintf("/merchant/table-sessions/%v/batches", b["session_id"]),
		map[string]any{"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}}, "Idempotency-Key", uniq("k"))
	o := b["order"].(map[string]any)
	id = int64(o["id"].(float64))
	if started {
		kitchen.want(200, "", "POST", fmt.Sprintf("/kitchen/items/%v/start", o["items"].([]any)[0].(map[string]any)["id"]), map[string]any{})
	}
	return id, desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil)["version"]
}

// A table is called off, or deleted, by who may cancel orders; with a dish
// the kitchen started, by who may void those too, or with a manager's
// approval for that (docs/ORDER_ACTIONS_DESIGN.md §12). A refusal costs no
// approval.
func TestCancelTableOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	for _, act := range []string{"cancel", "delete"} {
		end := func(c *client, status int, code string, id int64, version any, approval string) map[string]any {
			t.Helper()
			return c.want(status, code, "POST", fmt.Sprintf("/merchant/orders/%d/%s", id, act),
				map[string]any{"expected_version": version, "reason": "客人走了"}, "X-Approval", approval)
		}
		gone := func(o map[string]any) {
			t.Helper()
			if o["acceptance_status"] != "cancelled" || o["close_reason"] != "客人走了" || (o["deleted_at"] != nil) != (act == "delete") {
				t.Fatalf("%s: %v %v deleted %v", act, o["acceptance_status"], o["close_reason"], o["deleted_at"])
			}
		}
		// nothing started: the order taker's own permission to cancel
		id, v := openedTable(t, f, desk, owner, false)
		gone(end(desk, 200, "", id, v, ""))
		// started: not without the one to void made dishes; an approval to cancel is not that
		id, v = openedTable(t, f, desk, owner, true)
		end(desk, 403, "VOID_NEEDS_APPROVAL", id, v, "")
		end(desk, 403, "APPROVAL_INVALID", id, v, approvalFor(t, owner, desk, f.branchID, "order.cancel"))
		tok := approvalFor(t, owner, desk, f.branchID, "order.void")
		end(desk, 409, "VERSION_CONFLICT", id, 999, tok)
		gone(end(desk, 200, "", id, v, tok))
		// the owner needs nobody
		id, v = openedTable(t, f, desk, owner, true)
		gone(end(owner, 200, "", id, v, ""))
		// a rider has nothing to do with tables
		id, v = openedTable(t, f, desk, owner, false)
		end(login(t, f.rider), 403, "FORBIDDEN", id, v, "")
	}

	// an order taker who may not cancel: an approval to void covers it all
	tb := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), nil)
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != "order.cancel" {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), map[string]any{"cashier": cashier, "manager": tb["manager"]})
	for _, x := range []struct {
		started bool
		perm    string
	}{{false, "order.cancel"}, {true, "order.void"}} {
		id, v := openedTable(t, f, desk, owner, x.started)
		path, body := fmt.Sprintf("/merchant/orders/%d/cancel", id), map[string]any{"expected_version": v, "reason": "客人走了"}
		desk.want(403, "FORBIDDEN", "POST", path, body)
		desk.want(200, "", "POST", path, body, "X-Approval", approvalFor(t, owner, desk, f.branchID, x.perm))
	}
}
