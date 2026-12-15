package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The rest of batch 1's reads (docs/OPEN_API_DESIGN.md §6.2, §14.1):
// members cut unless the owner allowed contacts, balances, stock,
// promotions and coupons, staff without phones, attendance and reports.
func TestOpenMoreReads(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	m := owner.want(200, "", "PUT", "/merchant/branches/"+b+"/members/0", map[string]any{"phone": "+639175550123",
		"source": "wechat", "name": "Lisa Tan", "note": "VIP", "address_line": "IT Park Tower 2", "address_unit": "4001",
		"lat": 10.33024, "lng": 123.90027})
	no := fmt.Sprint(m["no"])
	memberID := int64(m["id"].(float64))
	login(t, other.owner).want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/members/0", other.branchID),
		map[string]any{"phone": "+639175550124", "source": "wechat", "name": "Other"})
	all := []string{app.PermMemberView, app.PermWalletView, app.PermInventoryDaily, app.PermPromo, app.PermStaffView,
		app.PermStaffAttend, app.PermReconcile}
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": all})
	erp := newOpenCall(t, token)
	base := "/stores/" + b

	// members: the phone cut to its country code and last four, no note,
	// the address only as rounded coordinates
	_, l := erp.want(200, "", "GET", base+"/members")
	if l["total"].(float64) != 1 || l["next_cursor"] != nil {
		t.Fatalf("members: %v", l)
	}
	m0 := l["data"].([]any)[0].(map[string]any)
	if m0["no"] != m["no"] || m0["name"] != "Lisa Tan" || m0["masked"] != true || m0["phone"] != "+63••••••0123" || m0["note"] != nil {
		t.Fatalf("a member without contacts: %v", m0)
	}
	_, one := erp.want(200, "", "GET", base+"/members/"+no)
	addr := one["data"].(map[string]any)["addresses"].([]any)[0].(map[string]any)
	if addr["line"] != nil || addr["unit"] != nil || addr["lat"].(float64) != 10.33 || addr["lng"].(float64) != 123.90 {
		t.Fatalf("an address without contacts: %v", addr)
	}
	// without contacts a phone number finds nobody: it is refused
	erp.want(403, "CUSTOMER_CONTACTS_OFF", "GET", base+"/members?q=5550123")
	erp.want(200, "", "GET", base+"/members?q=Lisa")
	erp.want(422, "VALIDATION", "GET", base+"/members?sort=nope")
	erp.want(404, "NOT_FOUND", "GET", base+"/members/99999999")
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/members", other.branchID))
	_, h := erp.want(200, "", "GET", base+"/members/"+no+"/orders")
	if h["total"].(float64) != 0 {
		t.Fatalf("a member's orders: %v", h)
	}
	var traced int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM api_pii_reads WHERE kind='member' AND object_id=$1`, memberID).Scan(&traced)
	if traced != 0 {
		t.Fatalf("masked reads traced: %d", traced)
	}

	// with contacts: all of it, a phone finds the member, and the reading is
	// traced once a key, member and day
	_, full := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMemberView}, "pii": true})
	fc := newOpenCall(t, full)
	_, found := fc.want(200, "", "GET", base+"/members?q=5550123")
	if d := found["data"].([]any); len(d) != 1 || d[0].(map[string]any)["phone"] != "+639175550123" || d[0].(map[string]any)["note"] != "VIP" {
		t.Fatalf("with contacts: %v", found)
	}
	_, one = fc.want(200, "", "GET", base+"/members/"+no)
	addr = one["data"].(map[string]any)["addresses"].([]any)[0].(map[string]any)
	if addr["line"] != "IT Park Tower 2" || addr["unit"] != "4001" || addr["lat"].(float64) != 10.33024 {
		t.Fatalf("an address with contacts: %v", addr)
	}
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM api_pii_reads WHERE kind='member' AND object_id=$1`, memberID).Scan(&traced)
	if traced != 1 {
		t.Fatalf("reads traced: %d", traced)
	}

	// pages by number carry their own cursor
	for i := 0; i < 2; i++ {
		owner.want(200, "", "PUT", "/merchant/branches/"+b+"/members/0", map[string]any{"phone": fmt.Sprintf("+63917555020%d", i),
			"source": "wechat", "name": fmt.Sprintf("P%d", i)})
	}
	_, p1 := erp.want(200, "", "GET", base+"/members?limit=2")
	cur, _ := p1["next_cursor"].(string)
	if len(p1["data"].([]any)) != 2 || cur == "" {
		t.Fatalf("page one: %v", p1)
	}
	_, p2 := erp.want(200, "", "GET", base+"/members?limit=2&cursor="+cur)
	if len(p2["data"].([]any)) != 1 || p2["next_cursor"] != nil {
		t.Fatalf("page two: %v", p2)
	}
	_, out := erp.want(422, "VALIDATION", "GET", base+"/stock/moves?cursor="+cur)
	if out["error"].(map[string]any)["details"].(map[string]any)["field"] != "cursor" {
		t.Fatalf("a cursor of another list: %v", out)
	}

	// balances, stock, promotions and coupons: their own shapes
	_, bal := erp.want(200, "", "GET", base+"/balances")
	if d := bal["data"].(map[string]any); d["currency"] != "PHP" || d["customers"] == nil {
		t.Fatalf("balances: %v", bal)
	}
	_, st := erp.want(200, "", "GET", base+"/stock")
	if d := st["data"].(map[string]any); d["items"] == nil || d["categories"] == nil {
		t.Fatalf("stock: %v", st)
	}
	erp.want(200, "", "GET", base+"/stock/moves")
	erp.want(200, "", "GET", base+"/stock/receipts")
	erp.want(200, "", "GET", base+"/promotions")
	erp.want(200, "", "GET", base+"/coupon-batches")

	// staff: never a phone or a sign-in name
	_, staff := erp.want(200, "", "GET", base+"/staff")
	raw, _ := json.Marshal(staff)
	if len(staff["data"].([]any)) < 4 || strings.Contains(string(raw), f.cashier) || strings.Contains(string(raw), "phone") {
		t.Fatalf("staff: %s", raw)
	}
	_, att := erp.want(200, "", "GET", base+"/attendance")
	if d := att["data"].(map[string]any); d["timezone"] == nil || d["clock_ins"] == nil {
		t.Fatalf("attendance: %v", att)
	}

	// reports: by day and by item, at most 31 days
	cust := verifiedCustomer(t)
	f.order(t, cust) // not paid: not on the takings page
	paidPickup(t, f, cust)
	var today string
	_ = a.DB.QueryRow(ctx, `SELECT (now() AT TIME ZONE timezone)::date::text FROM branches WHERE id=$1`, f.branchID).Scan(&today)
	_, items := erp.want(200, "", "GET", base+"/reports/items?from="+today+"&to="+today)
	il := items["data"].(map[string]any)["items"].([]any)
	if len(il) != 1 || il[0].(map[string]any)["item_id"] != fmt.Sprint(f.itemID) || il[0].(map[string]any)["qty"].(float64) != 1 ||
		il[0].(map[string]any)["amount"].(float64) != 6161 { // 69.00 with 12% VAT in it: 6900 × 100 / 112 = 6160.7
		t.Fatalf("items sold: %v", items)
	}
	_, daily := erp.want(200, "", "GET", base+"/reports/daily")
	dd := daily["data"].(map[string]any)
	days := dd["days"].([]any)
	if dd["currency"] != "PHP" || dd["orders"].(float64) != 1 || dd["takings"].(float64) != 6900 || len(days) != 1 ||
		days[0].(map[string]any)["business_date"] != today || days[0].(map[string]any)["takings"].(float64) != 6900 {
		t.Fatalf("daily: %v", daily)
	}
	erp.want(422, "RANGE_TOO_LONG", "GET", base+"/reports/items?from=2026-01-01&to=2026-03-01")
	erp.want(422, "VALIDATION", "GET", base+"/reports/daily?from=yesterday")

	// the catalog of a brand: the main one, another store's is not found
	var mainBrand, otherBrand int64
	_ = a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, f.branchID).Scan(&mainBrand)
	_ = a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, other.branchID).Scan(&otherBrand)
	_, menuKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermMenuSoldOut}})
	mk := newOpenCall(t, menuKey)
	_, cat := mk.want(200, "", "GET", fmt.Sprintf("%s/catalog?brand_id=%d", base, mainBrand))
	if cat["data"].(map[string]any)["brand_id"] != fmt.Sprint(mainBrand) {
		t.Fatalf("a brand's catalog: %v", cat)
	}
	mk.want(404, "NOT_FOUND", "GET", fmt.Sprintf("%s/catalog?brand_id=%d", base, otherBrand))
	// and a key without the permissions is told which ones it lacks
	_, out = mk.want(403, "FORBIDDEN", "GET", base+"/reports/daily")
	if d := out["error"].(map[string]any)["details"].(map[string]any); fmt.Sprint(d["permissions"]) != "[reconcile]" {
		t.Fatalf("what it lacks: %v", out)
	}
	mk.want(403, "FORBIDDEN", "GET", base+"/members")
	mk.want(403, "FORBIDDEN", "GET", base+"/stock")
}

// paidPickup is a pickup order of the fixture's tea, taken and paid at the
// counter.
func paidPickup(t *testing.T, f *fixture, c *client) int64 {
	t.Helper()
	ctx, staff := context.Background(), app.Actor{Type: "staff", ID: 1}
	q := c.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup",
		"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	out := c.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann"},
		"Idempotency-Key", uniq("key"))
	id := int64(out["order_id"].(float64))
	o, err := a.Accept(ctx, id, 0, staff)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range o.Items {
		if o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"}); err != nil {
			t.Fatal(err)
		}
	}
	if o, err = a.Pack(ctx, id, 1, o.ManifestVersion, staff); err != nil {
		t.Fatal(err)
	}
	if o, err = a.StaffHandoff(ctx, id, staff); err != nil || o.PaymentStatus != "paid" {
		t.Fatalf("handed over: %v %v", o, err)
	}
	return id
}
