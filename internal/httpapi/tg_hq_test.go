package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The head office's 竞价推广 over HTTP (docs/MALL_ADS_DESIGN.md §18.7): its
// head office brands' plans, read by those who see the stores' bills there
// and the platform (a store's cook has no head office: not found), opened and changed by the boss only; a store's own page
// refuses the outlet; the clicks, the data, the bill (and its Excel) and the
// merchant's one 推广金 at the head office.
func TestTgHQOverHTTP(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	ctx := context.Background()
	owner, admin := twoStepOwner(t, f), adminClient(t)
	stranger, cook := login(t, other.owner), login(t, f.kitchen)
	admin.want(200, "", "PUT", "/admin/tg/setup", map[string]any{"enabled": true})
	admin.want(200, "", "PUT", "/admin/tg/countries/PH", map[string]any{"enabled": true})
	var merchant, cashier, main int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchant))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, f.branchID).Scan(&main))
	hq := fmt.Sprintf("/hq/%d", merchant)
	b2 := int64(admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", merchant),
		map[string]any{"name": "Two", "slug": uniq("two")})["id"].(float64))
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code = 'PH', currency = 'PHP' WHERE merchant_id = $1`, merchant)
	noErr(t, err)
	// the cashier of the first store is the area manager of the second
	g := owner.want(200, "", "POST", hq+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	owner.want(200, "", "POST", hq+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	area := login(t, f.cashier)
	// the store's brand up to the head office
	code := fmt.Sprintf("TG%05d", time.Now().UnixNano()/1000%100000)
	brand := int64(owner.want(200, "", "POST", hq+"/brands", map[string]any{"name": "一品湘", "code": code, "from_brand_id": main})["id"].(float64))
	tg := hq + "/tg"
	plan := map[string]any{"active": true, "daily_budget": 5000, "nearby_bid": 300, "words": []any{}, "hours": []any{}}

	// who reaches it: the boss, the area manager and the platform read; a
	// cook and another merchant's owner do not; only the boss changes
	reads := []string{tg + "/plans", tg + "/clicks", tg + "/data", tg + "/bill", tg + "/rules", tg + "/wallet", tg + "/ideas"}
	for _, c := range []*client{owner, area, admin} {
		for _, p := range reads {
			c.want(200, "", "GET", p, nil)
		}
	}
	for _, p := range reads {
		cook.want(404, "NOT_FOUND", "GET", p, nil)
		stranger.want(404, "NOT_FOUND", "GET", p, nil)
		newClient(t).want(401, "UNAUTHENTICATED", "GET", p, nil)
	}
	area.want(403, "BOSS_ONLY", "PUT", fmt.Sprintf("%s/plans/%d", tg, brand), plan)
	admin.want(403, "READ_ONLY", "PUT", fmt.Sprintf("%s/plans/%d", tg, brand), plan)
	area.want(403, "BOSS_ONLY", "POST", tg+"/topups", map[string]any{"currency": "PHP", "amount": 10000}, "Idempotency-Key", uniq("k"))
	page := owner.want(200, "", "GET", tg+"/plans", nil)
	bs := page["brands"].([]any)
	if len(bs) != 1 || int64(bs[0].(map[string]any)["brand_id"].(float64)) != brand || bs[0].(map[string]any)["plan"] != nil {
		t.Fatalf("the head office's brands: %v", page)
	}
	// the store's own page: its outlet is the head office's
	store := fmt.Sprintf("/merchant/branches/%d/tg", f.branchID)
	owner.want(409, "TG_CHAIN_HQ", "PUT", fmt.Sprintf("%s/plans/%d", store, main), plan)
	page = owner.want(200, "", "PUT", fmt.Sprintf("%s/plans/%d", tg, brand), plan)
	p := page["brands"].([]any)[0].(map[string]any)["plan"].(map[string]any)
	if int64(p["brand_id"].(float64)) != brand || int64(p["chain_brand_id"].(float64)) != brand || p["nearby_bid"].(float64) != 300 {
		t.Fatalf("the head office brand's plan: %v", p)
	}
	owner.want(404, "NOT_FOUND", "PUT", fmt.Sprintf("%s/plans/%d", tg, brand+100000), plan)
	if g := area.want(200, "", "POST", fmt.Sprintf("%s/plans/%d/estimate", tg, brand), plan); g["places"] == nil {
		t.Fatalf("the estimate: %v", g)
	}
	// the area manager stops it, as a store's manager may, when every store of
	// the brand is theirs (review bea0966 B50a-14)
	area.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/plans/%d/stop", tg, brand), nil)
	first := owner.want(200, "", "POST", hq+"/groups", map[string]any{"name": "一店", "branches": []int64{f.branchID}})
	owner.want(200, "", "POST", hq+"/roles", map[string]any{"user_id": cashier, "role": "area",
		"group_ids": []int64{int64(g["id"].(float64)), int64(first["id"].(float64))}})
	page = area.want(200, "", "POST", fmt.Sprintf("%s/plans/%d/stop", tg, brand), nil)
	if p := page["brands"].([]any)[0].(map[string]any)["plan"].(map[string]any); p["active"] != false {
		t.Fatalf("stopped: %v", p)
	}
	// the bill as Excel
	code2, h, _ := owner.raw(tg + "/bill?format=xlsx")
	if code2 != 200 || !strings.Contains(h.Get("Content-Type"), "spreadsheet") {
		t.Fatalf("the bill's file: %d %s", code2, h.Get("Content-Type"))
	}
	owner.want(404, "NOT_FOUND", "POST", tg+"/clicks/999999999/appeal", map[string]any{"note": "连点"})
}
