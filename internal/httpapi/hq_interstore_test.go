package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 店间往来 over HTTP (docs/CHAIN_DESIGN.md §9.3, §24.19): the report and its
// Excel, the month marked settled and the mark taken off; the area manager
// sees their stores only and may not mark, the platform only looks.
func TestHQInterStoreRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/hq/%d", mid)
	b := admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})
	b2 := int64(b["id"].(float64))
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE merchant_id=$1`, mid); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}); err != nil {
		t.Fatal(err)
	}
	owner := login(t, f.owner)
	day := time.Now().Format("2006-01-02")
	empty := owner.want(200, "", "GET", fmt.Sprintf("%s/interstore?from=%s&to=%s", base, day, day), nil)
	if len(empty["currencies"].([]any)) != 0 || len(empty["stores"].([]any)) != 0 {
		t.Fatalf("no shared wallet yet: %v", empty)
	}
	owner.want(200, "", "POST", base+"/wallet", map[string]any{"currency": "PHP", "mode": "chain"}, "Idempotency-Key", uniq("k"))
	var tz string
	if err := a.DB.QueryRow(ctx, `SELECT timezone FROM merchant_wallets WHERE merchant_id=$1`, mid).Scan(&tz); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(tz)
	now := time.Now().In(loc)
	day, month := now.Format("2006-01-02"), now.Format("2006-01")
	q := fmt.Sprintf("%s/interstore?currency=PHP&from=%s-01&to=%s", base, month, day)

	r := owner.want(200, "", "GET", q, nil)
	if r["currency"] != "PHP" || len(r["stores"].([]any)) != 2 || r["month"] != month || r["can_settle"] != true || r["settled"] != nil ||
		r["partial"] != false {
		t.Fatalf("the report: %v", r)
	}
	if code, h, body := owner.raw(q + "&format=xlsx&lang=zh"); code != 200 ||
		!strings.Contains(h.Get("Content-Type"), "spreadsheetml") || len(body) == 0 {
		t.Fatalf("the Excel: %d %s", code, h.Get("Content-Type"))
	}
	owner.want(422, "VALIDATION", "GET", fmt.Sprintf("%s/interstore?from=%s&to=x", base, day), nil)
	owner.want(422, "VALIDATION", "POST", base+"/interstore/settled", map[string]any{"currency": "PHP", "month": "12-2026", "settled": true})
	owner.want(200, "", "POST", base+"/interstore/settled", map[string]any{"currency": "PHP", "month": month, "settled": true})
	r = owner.want(200, "", "GET", q, nil)
	if s, _ := r["settled"].(map[string]any); s == nil || s["month"] != month || s["changed"] != false {
		t.Fatalf("marked: %v", r["settled"])
	}

	// the area manager: their store only, nothing added up, no mark
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	desk := login(t, f.cashier)
	r = desk.want(200, "", "GET", q, nil)
	if r["partial"] != true || len(r["stores"].([]any)) != 1 || r["can_settle"] != false {
		t.Fatalf("the area manager's report: %v", r)
	}
	desk.want(403, "FORBIDDEN", "POST", base+"/interstore/settled", map[string]any{"currency": "PHP", "month": month, "settled": false})
	admin.want(200, "", "GET", q, nil)
	admin.want(403, "READ_ONLY", "POST", base+"/interstore/settled", map[string]any{"currency": "PHP", "month": month, "settled": false})
	owner.want(200, "", "POST", base+"/interstore/settled", map[string]any{"currency": "PHP", "month": month, "settled": false})
	if r = owner.want(200, "", "GET", q, nil); r["settled"] != nil {
		t.Fatalf("the mark is off: %v", r["settled"])
	}
}
