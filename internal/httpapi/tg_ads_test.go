package httpapi_test

import (
	"context"
	"fmt"
	"math"
	"strings"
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
	// the brands with a plan of any channel, the channels' floors too, and
	// no pay-back waiting (review bea0966 F25b-2, -4, -5)
	if ad := page["advertised"].([]any); len(ad) != 1 || ad[0].(map[string]any)["brand_id"].(float64) != float64(brand) || page["refunding"] != false {
		t.Fatalf("advertised: %v, refunding %v", page["advertised"], page["refunding"])
	}
	for _, k := range []string{"nearby", "search", "services", "homes", "yp", "jobs"} {
		if _, ok := page["floors"].(map[string]any)[k]; !ok {
			t.Fatalf("the floors: no %s in %v", k, page["floors"])
		}
	}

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
	// those paid for, and those not; how many there are of each whatever is
	// asked for (review bea0966 F25b-11)
	for paid, reason := range map[string]string{"1": "", "0": "staff"} {
		l := owner.want(200, "", "GET", base+"/clicks?paid="+paid, nil)
		if x := l["clicks"].([]any); len(x) != 1 || x[0].(map[string]any)["reason"] != any(reason) && x[0].(map[string]any)["reason"] != nil ||
			l["all"].(float64) != 2 || l["paid"].(float64) != 1 {
			t.Fatalf("the clicks, paid %s: %v", paid, l)
		}
	}
	owner.want(422, "VALIDATION", "GET", base+"/clicks?paid=yes", nil)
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

	// the third batch's last part (§18.6): a customer reports the card; the
	// platform marks it done
	_, token = adAt()
	newClient(t).want(422, "VALIDATION", "POST", "/mall/tg/report", map[string]any{"token": token, "reason": "wrong"}) // no device
	dev := uniq("dev")
	newClient(t).want(200, "", "POST", "/mall/tg/report", map[string]any{"token": token, "device": dev, "reason": "wrong", "detail": "不是这家店"})
	newClient(t).want(409, "TG_REPORTED", "POST", "/mall/tg/report", map[string]any{"token": token, "device": dev, "reason": "other"})
	var report float64
	for _, r := range admin.want(200, "", "GET", "/admin/tg/reports", nil)["reports"].([]any) {
		if r := r.(map[string]any); r["merchant_id"].(float64) == float64(mid) {
			report = r["id"].(float64)
		}
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/reports/%.0f/done", report), map[string]any{"note": "核对过，店名一致"})
	admin.want(409, "TG_DONE", "POST", fmt.Sprintf("/admin/tg/reports/%.0f/done", report), map[string]any{"note": "核对过，店名一致"})

	// the merchant appeals a paid click; the platform lets it through
	if r := newClient(t).want(200, "", "POST", "/mall/tg/click", map[string]any{"token": token, "device": uniq("dev")}); r["charged"] != true {
		t.Fatalf("a click to appeal: %v", r)
	}
	cs = owner.want(200, "", "GET", base+"/clicks", nil)["clicks"].([]any)
	appeal := fmt.Sprintf("%s/clicks/%.0f/appeal", base, cs[0].(map[string]any)["id"].(float64))
	desk.want(403, "FORBIDDEN", "POST", appeal, map[string]any{"note": "同一个人连点"})
	c = owner.want(200, "", "POST", appeal, map[string]any{"note": "同一个人连点"})["click"].(map[string]any)
	if c["appeal"].(map[string]any)["status"] != "asked" || c["can_appeal"] != false {
		t.Fatalf("appealed: %v", c)
	}
	aps := admin.want(200, "", "GET", fmt.Sprintf("/admin/tg/appeals?merchant_id=%d", mid), nil)["appeals"].([]any)
	if len(aps) != 1 {
		t.Fatalf("the appeals: %v", aps)
	}
	ok := fmt.Sprintf("/admin/tg/appeals/%.0f/ok", aps[0].(map[string]any)["id"].(float64))
	admin.want(422, "VALIDATION", "POST", ok, map[string]any{}) // no key
	if a := admin.want(200, "", "POST", ok, map[string]any{}, "Idempotency-Key", uniq("k"))["appeal"].(map[string]any); a["status"] != "backed" {
		t.Fatalf("let through: %v", a)
	}

	// the numbers and the month's bill, and their files
	desk.want(403, "FORBIDDEN", "GET", base+"/data", nil)
	d := owner.want(200, "", "GET", base+"/data", nil)
	if rows := d["rows"].([]any); len(rows) != 7 || d["total"].(map[string]any)["clicks"].(float64) != 3 {
		t.Fatalf("the numbers: %v", d)
	}
	owner.want(422, "VALIDATION", "GET", base+"/data?by=hour", nil)
	// by channel: the mall's only, the clicks say so (docs/LISTING_ADS_DESIGN.md §9.3)
	if rows := owner.want(200, "", "GET", base+"/data?by=channel", nil)["rows"].([]any); len(rows) != 1 || rows[0].(map[string]any)["channel"] != "mall" {
		t.Fatalf("the numbers by channel: %v", rows)
	}
	if d := owner.want(200, "", "GET", base+"/data?channel=homes", nil); d["total"].(map[string]any)["clicks"].(float64) != 0 || d["channel"] != "homes" {
		t.Fatalf("the numbers of homes: %v", d)
	}
	owner.want(404, "TG_CHANNEL", "GET", base+"/data?channel=market", nil)
	b := owner.want(200, "", "GET", base+"/bill", nil)
	if t0 := b["total"].(map[string]any); t0["clicks"].(float64) != 3 || t0["taken"].(float64) != 200 || t0["back"].(float64) != 200 {
		t.Fatalf("the bill: %v", b)
	}
	for _, path := range []string{base + "/data?by=place&format=xlsx&lang=zh", base + "/data?by=item&format=xlsx&lang=zh", base + "/bill?format=xlsx&lang=zh"} {
		if st, hdr, body := owner.raw(path); st != 200 || !strings.Contains(hdr.Get("Content-Type"), "spreadsheet") || len(body) < 100 {
			t.Fatalf("%s: %d %v", path, st, hdr)
		}
	}

	// the platform keeps the merchant off: no ad, the owner reads why; lifted, back
	block := admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/merchants/%d/block", mid), map[string]any{"note": "广告图片和店不符"})["block"].(map[string]any)
	if at, _ := adAt(); at != 0 {
		t.Fatalf("kept off, the ad at %d", at)
	}
	if k := owner.want(200, "", "GET", base+"/plans", nil)["blocked"].(map[string]any); k["note"] != "广告图片和店不符" || k["by"] != nil {
		t.Fatalf("the owner reads: %v", k)
	}
	if bs := admin.want(200, "", "GET", fmt.Sprintf("/admin/tg/blocks?merchant_id=%d", mid), nil)["blocks"].([]any); len(bs) != 1 {
		t.Fatalf("the blocks: %v", bs)
	}
	if o := admin.want(200, "", "GET", "/admin/tg/overview", nil); o["enabled"] != true || o["blocks"].(float64) < 1 {
		t.Fatalf("the overview: %v", o)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/blocks/%.0f/lift", block["id"].(float64)), map[string]any{"note": "商家换了图片"})
	if at, _ := adAt(); at != 2 {
		t.Fatalf("lifted: the ad at %d", at)
	}

	// the owner's people who read the bills may stop it; only the owner changes it
	owner.want(200, "", "POST", plan+"/stop", nil)
	if at, _ := adAt(); at != 0 {
		t.Fatalf("a stopped plan's ad at %d", at)
	}
}

// The search's words over HTTP (the third batch, §7.2, §18.4): ideas for
// the owner; a word of its own goods may be bought at once, another waits
// for the platform, which says yes, or no with why; the platform keeps a
// word off and lets it go. In a search of four stores that sell tea, the
// 4th bids for "tea" at ₱3.00: the 1st place, nobody next, the search's
// floor ₱2.00.
func TestTgWordsOverHTTP(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	admin.want(200, "", "PUT", "/admin/tg/setup", map[string]any{"enabled": true})
	admin.want(200, "", "PUT", "/admin/tg/countries/PH", map[string]any{"enabled": true})
	for _, c := range []*client{newClient(t), login(t, newFixture(t).owner)} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/tg/words", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/tg/banned", map[string]any{"word": "x", "note": "y"})
	}
	spot := app.LatLng{-45 - float64(time.Now().UnixNano()%1000)/1000, -125 + float64(time.Now().UnixNano()%100000)/10000}
	dLat, dLng := 3000/111320.0, 3000/(111320.0*math.Cos(spot[0]*math.Pi/180))
	square := app.Polygon{{spot[0] - dLat, spot[1] - dLng}, {spot[0] - dLat, spot[1] + dLng}, {spot[0] + dLat, spot[1] + dLng},
		{spot[0] + dLat, spot[1] - dLng}}
	var fs []*fixture
	for i := range 4 {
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

	desk.want(403, "FORBIDDEN", "GET", base+"/ideas", nil)
	if ideas := owner.want(200, "", "GET", base+"/ideas", nil)["ideas"].([]any); len(ideas) != 2 || ideas[0] != "c" || ideas[1] != "tea" {
		t.Fatalf("ideas: %v", ideas)
	}
	owner.want(422, "TG_BID_LOW", "PUT", plan, map[string]any{"active": true, "daily_budget": 10000,
		"words": []map[string]any{{"term": "tea", "bid": 150}}})
	page := owner.want(200, "", "PUT", plan, map[string]any{"active": true, "daily_budget": 10000,
		"words": []map[string]any{{"term": "Tea", "bid": 300}, {"term": "火锅", "bid": 300}}})
	p := page["brands"].([]any)[0].(map[string]any)["plan"].(map[string]any)
	words := map[string]string{}
	for _, w := range p["words"].([]any) {
		words[w.(map[string]any)["term"].(string)] = w.(map[string]any)["status"].(string)
	}
	if p["nearby_bid"].(float64) != 0 || words["tea"] != "ok" || words["火锅"] != "review" || page["floors"].(map[string]any)["search"] == nil {
		t.Fatalf("the plan with words: %v", page)
	}
	var hot float64
	for _, w := range admin.want(200, "", "GET", "/admin/tg/words?country=PH", nil)["words"].([]any) {
		if x := w.(map[string]any); x["term"] == "火锅" && x["merchant_id"].(float64) == float64(mid) {
			hot = x["id"].(float64)
		}
	}
	if hot == 0 {
		t.Fatal("火锅 is not waiting for the platform")
	}
	admin.want(422, "VALIDATION", "POST", fmt.Sprintf("/admin/tg/words/%.0f/refuse", hot), map[string]any{"note": ""})
	if w := admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/words/%.0f/refuse", hot), map[string]any{"note": "店里没有火锅"})["word"].(map[string]any); w["status"] != "refused" || w["why"] != "platform" {
		t.Fatalf("refused: %v", w)
	}
	banned := admin.want(200, "", "POST", "/admin/tg/banned", map[string]any{"country": "PH", "word": uniq("禁词"), "note": "平台暂不开放"})["banned"].([]any)
	id := banned[len(banned)-1].(map[string]any)["id"]
	for _, b := range banned {
		if b.(map[string]any)["country"] == "PH" {
			id = b.(map[string]any)["id"]
		}
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/tg/banned/%.0f", id), nil)
	admin.want(404, "NOT_FOUND", "DELETE", fmt.Sprintf("/admin/tg/banned/%.0f", id), nil)

	// ₱100.00 of 推广金: the ad in the search for tea, the 1st place
	admin.want(200, "", "POST", fmt.Sprintf("/admin/tg/merchants/%d/receipt", mid), map[string]any{"currency": "PHP", "amount": 10000,
		"method": "现金", "note": "业务员当面收"}, "Idempotency-Key", uniq("k"))
	stores := newClient(t).want(200, "", "GET", fmt.Sprintf("/mall/stores?lat=%f&lng=%f&q=tea", spot[0], spot[1]), nil)["stores"].([]any)
	if len(stores) != 4 || stores[0].(map[string]any)["slug"] != f.slug || stores[0].(map[string]any)["ad"] == nil {
		t.Fatalf("the search for tea: %v", stores)
	}
	token := stores[0].(map[string]any)["ad"].(map[string]any)["token"].(string)
	if r := newClient(t).want(200, "", "POST", "/mall/tg/click", map[string]any{"token": token, "device": uniq("dev")}); r["charged"] != true {
		t.Fatalf("the search's ad clicked: %v", r)
	}
	cs := owner.want(200, "", "GET", base+"/clicks", nil)["clicks"].([]any)
	if c := cs[0].(map[string]any); c["kind"] != "search" || c["term"] != "tea" || c["price"].(float64) != 200 || c["slot"].(float64) != 1 {
		t.Fatalf("the click: %v", c)
	}
	owner.want(200, "", "POST", plan+"/stop", nil)
}
