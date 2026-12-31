package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
)

// Review 5b80f72, batch 4 上 (permissions and privacy) over HTTP.

// postBytes sends a file's bytes as the body, as the pages send a small one.
func postBytes(t *testing.T, c *client, path string, body []byte) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", server.URL+"/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("X-Requested-With", "test")
	req.Header.Set("X-Forwarded-For", c.ip)
	req.Header.Set("Content-Type", "application/octet-stream")
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// B30-6: a workbench sign-in may sell out and restock, as the workbench
// does, but putting goods off sale or deleting them is the back office's,
// and is answered as every other menu edit is.
func TestWorkbenchCannotDeleteGoods(t *testing.T) {
	f := newFixture(t)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	ids := []int64{f.itemID}
	// a manager who also packs, signed in on the workbench (as the app always is)
	owner := login(t, f.owner)
	mgr := uniq("mg")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgr, "password": "password1", "display_name": "Chen",
		"role": "manager", "posts": []map[string]any{{"kind": "packing"}}})
	c := newClient(t)
	if me := c.want(200, "", "POST", "/auth/login", map[string]string{"username": mgr, "password": "password1", "entry": "work"}); me["entry"] != "work" {
		t.Fatalf("entry: %v", me["entry"])
	}
	c.want(200, "", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "sold_out"})
	for _, act := range []string{"unpublish", "archive"} {
		c.want(403, "WORK_SESSION", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": act})
	}
	c.want(403, "WORK_SESSION", "PATCH", fmt.Sprintf("%s/items/%d", base, f.itemID), map[string]any{"published": false})
	c.want(403, "WORK_SESSION", "PATCH", fmt.Sprintf("%s/items/%d", base, f.itemID), map[string]any{"archived": true})
	c.want(200, "", "PATCH", fmt.Sprintf("%s/items/%d", base, f.itemID), map[string]any{"sold_out": false})
	// still on sale, still there
	var published, archived bool
	if err := a.DB.QueryRow(t.Context(), `SELECT published, archived_at IS NOT NULL FROM menu_items WHERE id=$1`, f.itemID).Scan(&published, &archived); err != nil {
		t.Fatal(err)
	}
	if !published || archived {
		t.Fatalf("published %v archived %v", published, archived)
	}
	// from the back office the owner may
	owner.want(200, "", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "unpublish"})
}

// B30-7: "?via=desk" (a tick at the back office's computer, with no place)
// is taken only from a back-office sign-in; from a phone it is a tick on the
// workbench, and with no position it says so.
func TestChecklistDeskOnlyFromTheBackOffice(t *testing.T) {
	f := newFixture(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	list := map[string]any{"name": "关门检查", "status": "on", "split": "shared", "days_kind": "daily",
		"start_anchor": "fixed", "start_at": "00:00", "due_min": 1439, "close_min": 120, "grace_min": 10,
		"branches": []int64{f.branchID}, "targets": []map[string]any{{"kind": "all"}},
		"items": []map[string]any{{"name": "关煤气", "method": "tick"}, {"name": "关灯", "method": "tick"}}}
	owner.want(200, "", "POST", base+"/checklists", list)
	day := kitchen.want(200, "", "GET", fmt.Sprintf("/work/checklists?branch=%d", f.branchID), nil)
	runID := day["runs"].([]any)[0].(map[string]any)["id"]
	run := kitchen.want(200, "", "GET", fmt.Sprintf("/work/checklist-runs/%v", runID), nil)
	gas := run["marks"].([]any)[0].(map[string]any)["id"]
	kitchen.want(200, "", "POST", fmt.Sprintf("/work/checklist-marks/%v?via=desk", gas), map[string]any{})

	one := owner.want(200, "", "GET", fmt.Sprintf("%s/checklist-runs/%v", base, runID), nil)
	m := one["marks"].([]any)[0].(map[string]any)
	fl, _ := m["flags"].([]any)
	if m["via"] != "work" || len(fl) == 0 || fl[0] != "no_pos" {
		t.Fatalf("a phone's tick with ?via=desk: via %v flags %v", m["via"], m["flags"])
	}
}

// B30-3: the platform's read-only look at a store does not open a job
// application (which marks it read and tells the applicant so).
func TestPlatformViewDoesNotOpenApplications(t *testing.T) {
	f := newFixture(t)
	admin := adminClient(t)
	path := fmt.Sprintf("/merchant/branches/%d/hire/applications/999999999", f.branchID)
	admin.want(403, "READ_ONLY", "GET", path, nil)
	admin.want(403, "READ_ONLY", "GET", path+"/hire-draft", nil)
	// the store itself goes on to look the application up
	login(t, f.owner).want(404, "APPLICATION_NOT_FOUND", "GET", path, nil)
}

// B31-4: cooking progress is the kitchen's view of the orders: the
// customer's name, not where they live nor what they paid.
func TestProgressIsTheKitchensView(t *testing.T) {
	f := newFixture(t)
	cust := verifiedCustomer(t)
	orderID, _ := f.order(t, cust)
	cashier := login(t, f.cashier)
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", orderID), map[string]any{"expected_version": 1})
	prog := cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/progress", f.branchID), nil)
	po := prog["orders"].([]any)[0].(map[string]any)
	if po["customer_name"] != "Ann" {
		t.Fatalf("the name stays: %v", po["customer_name"])
	}
	if po["address_line"] != "" || po["dest_lat"] != nil {
		t.Fatalf("where the customer lives: %v %v", po["address_line"], po["dest_lat"])
	}
	if tot, _ := po["totals"].(map[string]any); tot["total"] != 0.0 || tot["subtotal"] != 0.0 {
		t.Fatalf("what was paid: %v", po["totals"])
	}
}

// B32-7: a training file sent as it is is not kept in the browser either.
func TestTrainingFilesAreNotKept(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	st, out := postBytes(t, owner, fmt.Sprintf("/merchant/branches/%d/training/bank/files?name=a.jpg", f.branchID), pic.Bytes())
	if st != 200 || out["id"] == nil {
		t.Fatalf("upload: %d %v", st, out)
	}
	code, head, body := owner.raw(fmt.Sprintf("/training/files/%v", out["id"]))
	if code != 200 || len(body) == 0 {
		t.Fatalf("the file: %d %d", code, len(body))
	}
	if cc := head.Get("Cache-Control"); !strings.Contains(cc, "no-store") || strings.Contains(cc, "max-age") {
		t.Fatalf("Cache-Control: %q", cc)
	}
}
