package httpapi_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 附近的店的广告 over HTTP (docs/MALL_ADS_DESIGN.md §5–§8, §11, §12): the
// platform turns ads on and sets floors; the owner opens a plan, those who
// see the bills read it and its clicks (never who clicked); a customer's
// browser gets the ad in the mall's list, reports it seen and clicked; the
// store's own people's clicks cost nothing; the platform pauses a plan and
// gives a click back, once per key.
//
//	five stores deliver to the spot; the 4th bids ₱3.00 alone: the 2nd place,
//	  the floor ₱1.00 a click; ₱100.00 of 推广金
//	a customer's click: ₱1.00, available ₱99.00; the owner's: nothing
//	given back: ₱100.00 available again
func TestTgAdsOverHTTP(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	for _, c := range []*client{newClient(t), login(t, newFixture(t).owner)} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tg/setup", nil)
		c.want(401, "UNAUTHENTICATED", "PUT", "/admin/tg/setup", map[string]any{"enabled": true})
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tg/plans", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tg/clicks/1/back", map[string]any{"note": "无效点击"}, "Idempotency-Key", uniq("k"))
	}
	admin.want(200, "", "PUT", "/admin/tg/setup", map[string]any{"enabled": true})
	admin.want(422, "VALIDATION", "PUT", "/admin/tg/countries/P1", map[string]any{"enabled": true})
	setup := admin.want(200, "", "PUT", "/admin/tg/countries/PH", map[string]any{"enabled": true})
	var ph map[string]any
	for _, c := range setup["countries"].([]any) {
		if c.(map[string]any)["country_code"] == "PH" {
			ph = c.(map[string]any)
		}
	}
	if setup["enabled"] != true || ph == nil || ph["enabled"] != true || ph["currency"] != "PHP" {
		t.Fatalf("ads on in the Philippines: %v", setup)
	}
	// a higher floor: 7 days ahead at the soonest
	admin.want(409, "FLOOR_NOTICE", "POST", "/admin/tg/floors", map[string]any{"country_code": "PH", "kind": "services", "floor": 120,
		"min_daily": 5000, "starts_at": time.Now().Add(time.Hour).Format(time.RFC3339), "note": "涨底价"})
	admin.want(422, "VALIDATION", "POST", "/admin/tg/floors", map[string]any{"country_code": "PH", "kind": "services", "floor": 120,
		"min_daily": 100, "note": "x"})

	// five stores at sea, 100 m to 500 m away, delivering to the spot
	spot := app.LatLng{-40 - float64(time.Now().UnixNano()%1000)/1000, -120 + float64(time.Now().UnixNano()%100000)/10000}
	dLat, dLng := 3000/111320.0, 3000/(111320.0*math.Cos(spot[0]*math.Pi/180))
	square := app.Polygon{{spot[0] - dLat, spot[1] - dLng}, {spot[0] - dLat, spot[1] + dLng}, {spot[0] + dLat, spot[1] + dLng},
		{spot[0] + dLat, spot[1] - dLng}}
	var fs []*fixture
	for i := range 5 {
		f := newFixture(t)
		_, err := a.DB.Exec(ctx, `UPDATE branches SET mall_listed = true, mall_hidden = false, opened_at = coalesce(opened_at, now()),
			lat = $2, lng = $3, country_code = 'PH', currency = 'PHP' WHERE id = $1`, f.branchID, spot[0]+float64(100*(i+1))/111320.0, spot[1])
		noErr(t, err)
		_, err = a.SaveSettings(ctx, f.branchID, app.SettingsInput{Name: "H", AcceptTimeoutMinutes: 10, DeliveryEnabled: true,
			PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
		_, err = a.SaveZone(ctx, f.branchID, 0, app.ZoneInput{Name: "sea", Fee: 4900, Active: true, Polygon: square})
		noErr(t, err)
		fs = append(fs, f)
	}
	f := fs[3]
	var mid, brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.merchant_id, r.id FROM branches b JOIN brands r ON r.branch_id = b.id AND r.is_main
		WHERE b.id = $1`, f.branchID).Scan(&mid, &brand))
	owner, desk := login(t, f.owner), login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d/tg", f.branchID)
	plan := fmt.Sprintf("%s/plans/%d", base, brand)

	// the owner opens the plan; the desk may not; another merchant sees nothing
	desk.want(403, "FORBIDDEN", "GET", base+"/plans", nil)
	login(t, fs[0].owner).want(404, "NOT_FOUND", "GET", base+"/plans", nil)
	page := owner.want(200, "", "GET", base+"/plans", nil)
	if page["on"] != true || page["currency"] != "PHP" || page["floor"].(map[string]any)["floor"].(float64) != 100 ||
		len(page["brands"].([]any)) != 1 || page["brands"].([]any)[0].(map[string]any)["plan"] != nil {
		t.Fatalf("the plans before: %v", page)
	}
	desk.want(403, "OWNER_ONLY", "PUT", plan, map[string]any{"active": true, "daily_budget": 10000, "nearby_bid": 300})
	owner.want(422, "TG_BID_LOW", "PUT", plan, map[string]any{"active": true, "daily_budget": 10000, "nearby_bid": 50})
	owner.want(422, "TG_BUDGET_LOW", "PUT", plan, map[string]any{"active": true, "daily_budget": 1000, "nearby_bid": 300})
	owner.want(422, "VALIDATION", "PUT", plan, map[string]any{"active": true, "daily_budget": 10000, "nearby_bid": 300,
		"hours": [][]string{{"14:00", "11:00"}}})
	page = owner.want(200, "", "PUT", plan, map[string]any{"active": true, "daily_budget": 10000, "nearby_bid": 300})
	p := page["brands"].([]any)[0].(map[string]any)["plan"].(map[string]any)
	if p["active"] != true || p["nearby_bid"].(float64) != 300 || p["daily_budget"].(float64) != 10000 {
		t.Fatalf("the plan: %v", p)
	}
	planID := p["id"].(float64)

	// no 推广金 yet: no ad; ₱100.00 received, the ad at the 2nd place
	list := func() []any {
		t.Helper()
		return newClient(t).want(200, "", "GET", fmt.Sprintf("/mall/stores?lat=%f&lng=%f", spot[0], spot[1]), nil)["stores"].([]any)
	}
	adAt := func() (int, string) {
		t.Helper()
		at, token := 0, ""
		for i, c := range list() {
			if ad, ok := c.(map[string]any)["ad"].(map[string]any); ok {
				if at != 0 {
					t.Fatal("two ads in five stores")
				}
				at, token = i+1, ad["token"].(string)
			}
		}
		return at, token
	}
	if at, _ := adAt(); at != 0 {
		t.Fatalf("an ad with no 推广金, at %d", at)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/merchants/%d/receipt", mid), map[string]any{"currency": "PHP", "amount": 10000,
		"method": "现金", "note": "业务员当面收"}, "Idempotency-Key", uniq("k"))
	at, token := adAt()
	if at != 2 || token == "" {
		t.Fatalf("the ad: at %d", at)
	}
	if n := newClient(t).want(200, "", "POST", "/mall/tg/shows", map[string]any{"tokens": []string{token, token}})["seen"]; n.(float64) != 1 {
		t.Fatalf("seen: %v", n)
	}

	// a customer's browser clicks; the owner's browser clicks; nobody's
	newClient(t).want(422, "VALIDATION", "POST", "/mall/tg/click", map[string]any{"token": token})
	r := newClient(t).want(200, "", "POST", "/mall/tg/click", map[string]any{"token": token, "device": uniq("dev")})
	if r["counted"] != true || r["charged"] != true {
		t.Fatalf("a customer's click: %v", r)
	}
	if r := newClient(t).want(200, "", "POST", "/mall/tg/click", map[string]any{"token": token, "device": uniq("dev")}); r["counted"] != false {
		t.Fatalf("the token again: %v", r)
	}
	_, token = adAt()
	if r := owner.want(200, "", "POST", "/mall/tg/click", map[string]any{"token": token, "device": uniq("dev")}); r["charged"] != false {
		t.Fatalf("the owner's own click: %v", r)
	}
	if w := owner.want(200, "", "GET", base+"/wallet", nil)["wallets"].([]any)[0].(map[string]any); w["available"].(float64) != 9900 ||
		w["pending"].(float64) != 100 {
		t.Fatalf("the 推广金 after a click: %v", w)
	}

	// the clicks: the merchant's without who clicked, the platform's with
	desk.want(403, "FORBIDDEN", "GET", base+"/clicks", nil)
	cs := owner.want(200, "", "GET", base+"/clicks", nil)["clicks"].([]any)
	if len(cs) != 2 || cs[0].(map[string]any)["reason"] != "staff" || cs[1].(map[string]any)["price"].(float64) != 100 {
		t.Fatalf("the merchant's clicks: %v", cs)
	}
	for _, c := range cs {
		if _, ok := c.(map[string]any)["viewer"]; ok {
			t.Fatalf("the merchant reads who clicked: %v", c)
		}
	}
	pcs := admin.want(200, "", "GET", fmt.Sprintf("/admin/tg/clicks?merchant_id=%d", mid), nil)["clicks"].([]any)
	if len(pcs) != 2 || pcs[1].(map[string]any)["viewer"] == "" {
		t.Fatalf("the platform's clicks: %v", pcs)
	}
	paid := pcs[1].(map[string]any)["id"].(float64)
	back := fmt.Sprintf("/admin/tg/clicks/%.0f/back", paid)
	admin.want(422, "VALIDATION", "POST", back, map[string]any{"note": "同一网段刷的"}) // no key
	key := uniq("k")
	c := admin.want(200, "", "POST", back, map[string]any{"note": "同一网段刷的"}, "Idempotency-Key", key)["click"].(map[string]any)
	admin.want(200, "", "POST", back, map[string]any{"note": "同一网段刷的"}, "Idempotency-Key", key)
	admin.want(409, "TG_NOT_PAID", "POST", back, map[string]any{"note": "同一网段刷的"}, "Idempotency-Key", uniq("k"))
	if c["back_note"] != "同一网段刷的" || c["backed_at"] == nil {
		t.Fatalf("given back: %v", c)
	}
	if w := owner.want(200, "", "GET", base+"/wallet", nil)["wallets"].([]any)[0].(map[string]any); w["available"].(float64) != 10000 {
		t.Fatalf("the 推广金 given back: %v", w)
	}

	// the platform pauses the plan, with why: no ad; resumed: the ad again
	pl := admin.want(200, "", "GET", fmt.Sprintf("/admin/tg/plans?merchant_id=%d", mid), nil)["plans"].([]any)
	if len(pl) != 1 || pl[0].(map[string]any)["id"].(float64) != planID {
		t.Fatalf("the platform's plans: %v", pl)
	}
	pause := fmt.Sprintf("/admin/tg/plans/%.0f/pause", planID)
	admin.want(422, "VALIDATION", "POST", pause, map[string]any{"note": ""})
	if p := admin.want(200, "", "POST", pause, map[string]any{"note": "核实店铺资料"})["plan"].(map[string]any); p["paused"] != true {
		t.Fatalf("paused: %v", p)
	}
	if at, _ := adAt(); at != 0 {
		t.Fatalf("a paused plan's ad at %d", at)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/plans/%.0f/resume", planID), nil)
	if at, _ := adAt(); at != 2 {
		t.Fatalf("resumed: the ad at %d", at)
	}

	// the owner's people who read the bills may stop it; only the owner changes it
	owner.want(200, "", "POST", plan+"/stop", nil)
	if at, _ := adAt(); at != 0 {
		t.Fatalf("a stopped plan's ad at %d", at)
	}
}
