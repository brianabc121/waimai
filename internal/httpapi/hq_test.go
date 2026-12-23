package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The head office over HTTP (docs/CHAIN_DESIGN.md §5, §18.2): it shows from
// the second store on, the boss gives roles, others find nothing, a
// workbench sign-in does not reach it and the platform only looks.
func TestHQRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/hq/%d", mid)
	owner := login(t, f.owner)
	if me := owner.want(200, "", "GET", "/auth/me", nil); len(me["hq"].([]any)) != 0 {
		t.Fatalf("one store, no head office: %v", me["hq"])
	}
	owner.want(404, "NOT_FOUND", "GET", base+"/overview", nil)

	b := admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})
	b2 := int64(b["id"].(float64))
	owner = login(t, f.owner)
	me := owner.want(200, "", "GET", "/auth/me", nil)
	hq := me["hq"].([]any)
	if len(hq) != 1 || hq[0].(map[string]any)["role"] != "boss" {
		t.Fatalf("the boss of two stores: %v", hq)
	}
	ov := owner.want(200, "", "GET", base+"/overview?period=today", nil)
	if len(ov["stores"].([]any)) != 2 {
		t.Fatalf("overview: %v", ov)
	}
	owner.want(422, "VALIDATION", "GET", base+"/overview?period=year", nil)
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	gid := int64(g["id"].(float64))
	st := owner.want(200, "", "GET", base+"/stores", nil)
	if len(st["stores"].([]any)) != 2 || len(st["groups"].([]any)) != 1 {
		t.Fatalf("stores: %v", st)
	}

	// the cashier: nothing at the head office until the boss gives a role
	desk := login(t, f.cashier)
	desk.want(404, "NOT_FOUND", "GET", base+"/overview", nil)
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	cands := owner.want(200, "", "GET", base+"/roles/candidates?q=cash", nil)
	if len(cands["people"].([]any)) != 1 {
		t.Fatalf("candidates: %v", cands)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{gid}})
	if c := owner.want(200, "", "GET", base+"/roles/candidates?q=cash", nil); len(c["people"].([]any)) != 0 {
		t.Fatalf("someone with a head office role is no candidate: %v", c)
	}
	desk = login(t, f.cashier)
	ov = desk.want(200, "", "GET", base+"/overview", nil)
	if s := ov["stores"].([]any); len(s) != 1 || int64(s[0].(map[string]any)["branch_id"].(float64)) != b2 {
		t.Fatalf("the area manager's stores: %v", ov["stores"])
	}
	// what only the boss does, and what the area manager may not
	desk.want(403, "BOSS_ONLY", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "boss"})
	desk.want(403, "BOSS_ONLY", "GET", base+"/roles/candidates", nil)
	desk.want(403, "FORBIDDEN", "PUT", fmt.Sprintf("%s/groups/%d", base, gid), map[string]any{"name": "x", "branches": []int64{}})
	desk.want(200, "", "GET", base+"/roles", nil)
	// the store's staff page leaves the head office's role alone
	owner.want(409, "HQ_ROLE", "PATCH", fmt.Sprintf("/merchant/branches/%d/staff/%d", b2, cashier), map[string]any{"role": "staff"})

	// a workbench sign-in does not reach the head office
	work := newClient(t)
	work.want(200, "", "POST", "/auth/login", map[string]string{"username": f.owner, "password": "password1", "entry": "work"})
	work.want(403, "WORK_SESSION", "GET", base+"/overview", nil)

	// the platform looks, read only
	admin.want(200, "", "GET", base+"/stores", nil)
	admin.want(403, "READ_ONLY", "POST", base+"/groups", map[string]any{"name": "y", "branches": []int64{}})

	// opening a store (§6.3): the boss does, the area manager may not; the
	// platform can stop it; closing asks first what is still open (§6.4)
	open := map[string]any{"name": "Three", "modes": []string{"pickup"}, "from": f.branchID,
		"place": map[string]any{"country_code": "PH", "country": "Philippines", "city": "Makati", "address": "1 Ayala Ave",
			"lat": 14.5547, "lng": 121.0244},
		"copy": map[string]any{"settings": true, "items": true, "perms": true}}
	desk.want(403, "FORBIDDEN", "POST", base+"/stores", open)
	admin.want(403, "READ_ONLY", "POST", base+"/stores", open)
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/merchants/%d/chain", mid), map[string]any{"self_open": false})
	owner.want(403, "SELF_OPEN_OFF", "POST", base+"/stores", open)
	admin.want(422, "VALIDATION", "PUT", fmt.Sprintf("/admin/merchants/%d/chain", mid), map[string]any{"self_open": true, "max_stores": 0})
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/merchants/%d/chain", mid), map[string]any{"self_open": true, "max_stores": 3})
	opened := owner.want(200, "", "POST", base+"/stores", open)
	b3 := int64(opened["branch_id"].(float64))
	if opened["items"].(float64) < 1 {
		t.Fatalf("opened: %v", opened)
	}
	owner.want(409, "MAX_STORES", "POST", base+"/stores", open)
	md := admin.want(200, "", "GET", fmt.Sprintf("/admin/merchants/%d", mid), nil)
	if ch := md["chain"].(map[string]any); ch["stores"].(float64) != 3 || ch["max_stores"].(float64) != 3 {
		t.Fatalf("the platform's chain block: %v", ch)
	}
	if blk := owner.want(200, "", "GET", fmt.Sprintf("%s/stores/%d/close", base, b3), nil); blk["orders"].(float64) != 0 {
		t.Fatalf("close check: %v", blk)
	}
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stores/%d/close", base, b3), nil)
	owner.want(200, "", "POST", fmt.Sprintf("%s/stores/%d/close", base, b3), nil)
	owner.want(404, "NOT_FOUND", "POST", fmt.Sprintf("%s/stores/%d/close", base, b3), nil)
	if st := owner.want(200, "", "GET", base+"/stores", nil); len(st["closed"].([]any)) != 1 {
		t.Fatalf("closed stores: %v", st["closed"])
	}

	// the people page (§11.1): a new account at one store, then moved to
	// the other; the area manager reaches their store only; the platform looks
	ppl := owner.want(200, "", "GET", base+"/staff", nil)
	if len(ppl["people"].([]any)) < 3 || len(ppl["stores"].([]any)) != 2 {
		t.Fatalf("people: %v", ppl)
	}
	nu := owner.want(200, "", "POST", base+"/staff", map[string]any{"branch_id": f.branchID, "role": "staff", "posts": []string{"rider"},
		"new": map[string]any{"username": uniq("joy"), "password": "password1", "display_name": "Joy"}})
	joy := int64(nu["user_id"].(float64))
	owner.want(422, "VALIDATION", "POST", base+"/staff", map[string]any{"branch_id": f.branchID, "role": "staff"})
	owner.want(200, "", "POST", fmt.Sprintf("%s/staff/%d/stores", base, joy), map[string]any{"branch_id": b2, "role": "staff",
		"posts": []string{"rider"}, "move_from": f.branchID})
	owner.want(409, "ALREADY_THERE", "POST", fmt.Sprintf("%s/staff/%d/stores", base, joy), map[string]any{"branch_id": b2, "role": "staff"})
	desk.want(404, "NOT_FOUND", "POST", fmt.Sprintf("%s/staff/%d/stores", base, joy), map[string]any{"branch_id": f.branchID, "role": "staff"})
	admin.want(200, "", "GET", base+"/staff", nil)
	admin.want(403, "READ_ONLY", "POST", fmt.Sprintf("%s/staff/%d/stores", base, joy), map[string]any{"branch_id": f.branchID, "role": "staff"})

	// the store role permissions from the head office (§11.3): the store
	// cannot change its own while the boss keeps it
	pt := owner.want(200, "", "GET", base+"/perms", nil)
	if pt["set"] != false || len(pt["stores"].([]any)) != 2 {
		t.Fatalf("perms page: %v", pt)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/perms", nil)
	owner.want(200, "", "PUT", base+"/perms", map[string]any{"cashier": pt["cashier"], "manager": pt["manager"], "store_own": false})
	rp := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), nil)
	if h, _ := rp["hq"].(map[string]any); h == nil || h["locked"] != true {
		t.Fatalf("the store's table says the head office keeps it: %v", rp["hq"])
	}
	owner.want(409, "HQ_PERMS", "PUT", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID),
		map[string]any{"cashier": rp["cashier"], "manager": rp["manager"]})

	// reconciliation and bills together (§12.3)
	today := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	fin := owner.want(200, "", "GET", fmt.Sprintf("%s/finance?from=%s&to=%s", base, today, today), nil)
	if len(fin["stores"].([]any)) != 2 || len(fin["sums"].([]any)) != 1 {
		t.Fatalf("finance: %v", fin)
	}
	if one := owner.want(200, "", "GET", fmt.Sprintf("%s/finance?from=%s&to=%s&stores=%d", base, today, today, b2), nil); len(one["stores"].([]any)) != 1 {
		t.Fatalf("one store: %v", one)
	}
	if code, h, body := owner.raw(fmt.Sprintf("%s/finance?from=%s&to=%s&format=xlsx", base, today, today)); code != 200 ||
		!strings.Contains(h.Get("Content-Type"), "spreadsheet") || len(body) < 100 {
		t.Fatalf("finance export: %d %s", code, h.Get("Content-Type"))
	}
	work.want(403, "WORK_SESSION", "GET", base+"/finance", nil)

	// the sales report (§12.2): the same stores, by good, by channel, by hour, and its Excel
	sales := owner.want(200, "", "GET", fmt.Sprintf("%s/sales?from=%s&to=%s&channel=pickup", base, today, today), nil)
	if len(sales["stores"].([]any)) != 2 || len(sales["sums"].([]any)) != 1 || sales["channel"] != "pickup" || sales["items"] == nil ||
		sales["hours"] == nil || sales["channels"] == nil {
		t.Fatalf("sales: %v", sales)
	}
	owner.want(422, "VALIDATION", "GET", fmt.Sprintf("%s/sales?from=%s&to=%s&channel=drone", base, today, today), nil)
	if code, h, body := owner.raw(fmt.Sprintf("%s/sales?from=%s&to=%s&format=xlsx", base, today, today)); code != 200 ||
		!strings.Contains(h.Get("Content-Type"), "spreadsheet") || len(body) < 100 {
		t.Fatalf("sales export: %d %s", code, h.Get("Content-Type"))
	}
	work.want(403, "WORK_SESSION", "GET", base+"/sales", nil)

	// the head office's goods (§7): a category, a good, a plan, the preview,
	// the hand-down; the store sets its own price within the range; the
	// area manager may not; the platform looks
	desk.want(403, "FORBIDDEN", "GET", base+"/items", nil)
	hc := owner.want(200, "", "POST", base+"/item-categories", map[string]any{"name": "招牌"})
	good := map[string]any{"category_id": hc["id"], "code": "HQ1", "name": "总部饭", "price": 10000, "pickup_available": true,
		"delivery_available": true, "scope": map[string]any{"all": true}}
	hi := owner.want(200, "", "POST", base+"/items", good)
	hid := hi["id"].(float64)
	owner.want(409, "CODE_TAKEN", "POST", base+"/items", good)
	groupPlan := owner.want(200, "", "POST", base+"/price-plans", map[string]any{"group_id": gid, "pct_bp": 1000, "round_to": 100})["id"]
	owner.want(409, "PLAN_TAKEN", "POST", base+"/price-plans", map[string]any{"group_id": gid, "pct_bp": 500})
	pv := owner.want(200, "", "POST", base+"/publish/preview", map[string]any{})
	if pv["items"].(float64) != 1 || pv["stores"].(float64) != 2 {
		t.Fatalf("preview: %v", pv)
	}
	for _, l := range pv["lines"].([]any) {
		ln := l.(map[string]any)
		// 100.00 at the first store, 100.00 × 1.10 = 110.00 at the second
		if want := map[float64]float64{float64(f.branchID): 10000, float64(b2): 11000}[ln["branch_id"].(float64)]; ln["price"].(float64) != want {
			t.Fatalf("line: %v", ln)
		}
	}
	admin.want(403, "READ_ONLY", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", uniq("p"))
	key := uniq("p")
	pub := owner.want(200, "", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", key)
	if again := owner.want(200, "", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", key); again["id"] != pub["id"] {
		t.Fatalf("replayed: %v %v", pub, again)
	}
	owner.want(409, "NOTHING_TO_PUBLISH", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", uniq("p"))
	if recs := owner.want(200, "", "GET", base+"/publishes", nil); len(recs["publishes"].([]any)) != 1 {
		t.Fatalf("records: %v", recs)
	}
	owner.want(200, "", "GET", fmt.Sprintf("%s/publishes/%v", base, pub["id"]), nil)

	// a hand-down at a set time, called off; one now, and going back on it (§7.6)
	good["price"] = 10500
	owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%v", base, hid), good)
	owner.want(422, "VALIDATION", "POST", base+"/publish", map[string]any{"at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)},
		"Idempotency-Key", uniq("p"))
	sch := owner.want(200, "", "POST", base+"/publish", map[string]any{"at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)},
		"Idempotency-Key", uniq("p"))
	if sch["status"] != "scheduled" || sch["lines"].(float64) != 2 {
		t.Fatalf("scheduled: %v", sch)
	}
	if rec := owner.want(200, "", "GET", fmt.Sprintf("%s/publishes/%v", base, sch["id"]), nil); rec["plan"] == nil || rec["status"] != "scheduled" {
		t.Fatalf("the scheduled record shows what it will do: %v", rec)
	}
	if it := owner.want(200, "", "GET", base+"/items", nil); len(it["scheduled"].([]any)) != 1 {
		t.Fatalf("the goods page shows the time: %v", it["scheduled"])
	}
	if menu := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/menu", b2), nil); len(menu["hq"].(map[string]any)["upcoming"].([]any)) != 1 {
		t.Fatalf("the store sees what is coming: %v", menu["hq"])
	}
	cancel := fmt.Sprintf("%s/publishes/%v/cancel", base, sch["id"])
	admin.want(403, "READ_ONLY", "POST", cancel, nil)
	owner.want(200, "", "POST", cancel, nil)
	owner.want(409, "NOT_SCHEDULED", "POST", cancel, nil)
	pub2 := owner.want(200, "", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", uniq("p"))
	back := owner.want(200, "", "POST", fmt.Sprintf("%s/publishes/%v/rollback/preview", base, pub2["id"]), map[string]any{})
	if bs := back["back"].([]any); len(bs) != 1 || bs[0].(map[string]any)["price"].(float64) != 10500 || bs[0].(map[string]any)["back"].(float64) != 10000 {
		t.Fatalf("going back: %v", back)
	}
	owner.want(409, "NOT_DONE", "POST", fmt.Sprintf("%s/publishes/%v/rollback", base, sch["id"]), map[string]any{}, "Idempotency-Key", uniq("r"))
	rk := uniq("r")
	rb := owner.want(200, "", "POST", fmt.Sprintf("%s/publishes/%v/rollback", base, pub2["id"]), map[string]any{}, "Idempotency-Key", rk)
	if again := owner.want(200, "", "POST", fmt.Sprintf("%s/publishes/%v/rollback", base, pub2["id"]), map[string]any{}, "Idempotency-Key", rk); again["id"] != rb["id"] {
		t.Fatalf("replayed: %v %v", rb, again)
	}
	if rec := owner.want(200, "", "GET", fmt.Sprintf("%s/publishes/%v", base, rb["id"]), nil); rec["rollback_of"] != pub2["id"] {
		t.Fatalf("the record says what it went back on: %v", rec)
	}
	if hi := owner.want(200, "", "GET", base+"/items", nil); hi["items"].([]any)[0].(map[string]any)["price"].(float64) != 10000 {
		t.Fatalf("the head office price is back: %v", hi["items"])
	}
	admin.want(200, "", "GET", base+"/items", nil)
	var copyID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND hq_item_id=$2`, b2, int64(hid)).Scan(&copyID); err != nil {
		t.Fatal(err)
	}
	menu := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/menu", b2), nil)
	if h, _ := menu["hq"].(map[string]any); h == nil || h["local_items"] != true {
		t.Fatalf("the store's menu says what comes from the head office: %v", menu["hq"])
	}
	lp := fmt.Sprintf("/merchant/branches/%d/items/%d/local-price", b2, copyID)
	owner.want(409, "HQ_PRICE_RANGE", "PUT", lp, map[string]any{"price": 13000}) // over 121.00
	if h := owner.want(200, "", "PUT", lp, map[string]any{"price": 12000}); h["local_price"].(float64) != 12000 {
		t.Fatalf("own price: %v", h)
	}
	owner.want(409, "HQ_ITEM", "PUT", fmt.Sprintf("/merchant/branches/%d/items/%d", b2, copyID), map[string]any{"name": "x", "price": 1})
	// and through the stable API, as a key of the store sets it
	_, lpKey := newOpenKey(t, twoStepOwner(t, f), b2, map[string]any{"perms": []string{"menu.edit"}})
	_, lpOut, _ := newOpenCall(t, lpKey).write(200, "", "PUT", fmt.Sprintf("/stores/%d/items/%d/local-price", b2, copyID),
		map[string]any{"price": 11500}, "Idempotency-Key", uniq("lp"))
	if d, _ := lpOut["data"].(map[string]any); d == nil || d["id"] != fmt.Sprint(copyID) {
		t.Fatalf("own price by a key: %v", lpOut)
	}
	owner.want(200, "", "PUT", lp, map[string]any{"price": 12000})

	// the head office's option templates (§7.6): written at the head office, put on
	// the good, handed down; the store's copy is locked; the platform looks
	desk.want(403, "FORBIDDEN", "GET", base+"/option-templates", nil)
	tplIn := map[string]any{"purpose": "addon", "name": "加料", "title": "加料", "priced": true,
		"items": []map[string]any{{"name": "蛋", "price": 1500}}}
	tpl := owner.want(200, "", "POST", base+"/option-templates", tplIn)
	tid := tpl["id"].(float64)
	owner.want(200, "", "PUT", fmt.Sprintf("%s/option-templates/%v", base, tid), tplIn)
	admin.want(403, "READ_ONLY", "POST", base+"/option-templates", tplIn)
	owner.want(200, "", "PUT", fmt.Sprintf("%s/option-templates/%v/items", base, tid), map[string]any{"item_ids": []float64{hid}})
	// what the template's choices take from stock (§7.7), from the merchant's stock items
	tsURL := fmt.Sprintf("%s/option-templates/%v/stock", base, tid)
	ts := owner.want(200, "", "GET", tsURL, nil)
	chs, _ := ts["choices"].([]any)
	if len(chs) != 1 || ts["items"] == nil {
		t.Fatalf("the template's 用料: %v", ts)
	}
	cid := chs[0].(map[string]any)["id"]
	owner.want(422, "VALIDATION", "PUT", tsURL, map[string]any{"choices": []map[string]any{{"id": cid,
		"lines": []map[string]any{{"stock_item_id": 999999999, "mode": "add", "qty": 1000}}}}})
	admin.want(403, "READ_ONLY", "PUT", tsURL, map[string]any{"choices": []map[string]any{}})
	owner.want(200, "", "PUT", tsURL, map[string]any{"choices": []map[string]any{{"id": cid, "lines": []any{}}}})
	desk.want(403, "FORBIDDEN", "GET", base+"/stock-picks", nil)
	if p := owner.want(200, "", "GET", base+"/stock-picks", nil); p["items"] == nil {
		t.Fatalf("the stock items a good can take: %v", p)
	}
	// the head office's goods by Excel (§7.1): the sheet with every good, uploaded back, read in the
	// background, applied; kept with the first store but never on its pages; the platform looks
	code, hdr, sheetB := owner.raw(base + "/menu-imports/template?with=menu")
	if code != 200 || !strings.Contains(hdr.Get("Content-Disposition"), "hq-goods-") {
		t.Fatalf("the head office's sheet: %d %v", code, hdr)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/menu-imports", nil)
	if code, out := admin.postFile(base+"/menu-imports?filename=hq.xlsx", sheetB); code != 403 || errCode(out) != "READ_ONLY" {
		t.Fatalf("the platform reads only: %d %v", code, out)
	}
	code, up := owner.postFile(base+"/menu-imports?filename=hq.xlsx", sheetB)
	if code != 200 {
		t.Fatalf("upload: %d %v", code, up)
	}
	impURL := fmt.Sprintf("%s/menu-imports/%v", base, up["id"])
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if m := owner.want(200, "", "GET", impURL, nil); m["status"] != "parsed" || m["valid_rows"].(float64) != 1 {
		t.Fatalf("read: %v", m)
	}
	owner.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/merchant/branches/%d/menu-imports/%v", f.branchID, up["id"]), nil)
	if m := owner.want(200, "", "POST", impURL+"/apply", nil); m["status"] != "applied" {
		t.Fatalf("applied: %v", m)
	}
	if l := admin.want(200, "", "GET", base+"/menu-imports", nil)["imports"].([]any); len(l) != 1 {
		t.Fatalf("the head office's imports: %v", l)
	}
	// and from pictures (§24.9): a store's routes with the head office's goods; the history has the
	// sheet too; no reading service here, so a new picture import says so
	if v := owner.want(200, "", "GET", base+"/imports", nil); len(v["imports"].([]any)) != 1 || v["vision"].(map[string]any)["enabled"] != false {
		t.Fatalf("the head office's import history: %v", v)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/imports", nil)
	admin.want(200, "", "GET", base+"/imports", nil)
	admin.want(403, "READ_ONLY", "POST", base+"/image-imports", nil)
	owner.want(503, "VISION_OFF", "POST", base+"/image-imports", nil)
	owner.want(404, "NOT_FOUND", "GET", base+"/image-imports/999999999", nil)
	owner.want(200, "", "PUT", base+"/option-template-order", map[string]any{"ids": []float64{tid}})
	if l := admin.want(200, "", "GET", base+"/option-templates", nil)["templates"].([]any); len(l) != 1 ||
		len(l[0].(map[string]any)["item_ids"].([]any)) != 1 {
		t.Fatalf("the template on the good: %v", l)
	}
	owner.want(200, "", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", uniq("p"))
	var copyTpl int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM option_templates WHERE branch_id=$1 AND hq_template_id=$2`, b2, int64(tid)).Scan(&copyTpl); err != nil {
		t.Fatal(err)
	}
	owner.want(409, "HQ_TEMPLATE", "DELETE", fmt.Sprintf("/merchant/branches/%d/option-templates/%d", b2, copyTpl), nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/option-templates/%v", base, tid), nil)
	owner.want(200, "", "PUT", base+"/items-settings", map[string]any{"local_items": false})
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/items/%v", base, hid), nil)

	// the head office's brands (§8.1, §24.11): the first store's brand goes
	// up, the second opens it as itself; one list of members; the area
	// manager may not, the workbench does not reach it, the platform looks
	desk.want(403, "FORBIDDEN", "GET", base+"/brands", nil)
	var mainBrand int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, f.branchID).Scan(&mainBrand); err != nil {
		t.Fatal(err)
	}
	bcode := fmt.Sprintf("HB%05d", time.Now().UnixNano()/1000%100000)
	chain := map[string]any{"name": "总部牌", "name_en": "Zong Bu Pai", "code": bcode, "color": "#a02c20", "from_brand_id": mainBrand}
	admin.want(403, "READ_ONLY", "POST", base+"/brands", chain)
	chb := owner.want(200, "", "POST", base+"/brands", chain)
	chainID := int64(chb["id"].(float64))
	owner.want(409, "CHAIN_OUTLET", "POST", base+"/brands", chain)
	work.want(403, "WORK_SESSION", "GET", base+"/brands", nil)
	if pv := owner.want(200, "", "GET", fmt.Sprintf("%s/brands/%d/preview?branch_id=%d", base, chainID, b2), nil); pv["first"] != false {
		t.Fatalf("outlet preview: %v", pv)
	}
	outlet := map[string]any{"branch_id": b2, "how": "main", "name": "总部牌（二店）", "delivery": true, "open_time": "09:00", "close_time": "21:00"}
	ob := owner.want(200, "", "POST", fmt.Sprintf("%s/brands/%d/outlets", base, chainID), outlet)
	owner.want(409, "OUTLET_TAKEN", "POST", fmt.Sprintf("%s/brands/%d/outlets", base, chainID), outlet)
	outlet["name"], outlet["paused"] = "总部牌 二店", true
	owner.want(200, "", "PUT", fmt.Sprintf("%s/brands/%d/outlets/%v", base, chainID, ob["brand_id"]), outlet)
	bl := admin.want(200, "", "GET", base+"/brands", nil)
	if l := bl["brands"].([]any); len(l) != 1 || len(l[0].(map[string]any)["outlets"].([]any)) != 2 || len(bl["stores"].([]any)) != 2 {
		t.Fatalf("the brands page: %v", bl)
	}
	chain["name"], chain["color"] = "总部牌二", "#1f6f50"
	owner.want(200, "", "PUT", fmt.Sprintf("%s/brands/%d", base, chainID), chain)
	owner.want(409, "BRAND_CODE_TAKEN", "POST", fmt.Sprintf("/merchant/branches/%d/brands", b2),
		map[string]any{"name": "撞号", "code": bcode, "delivery": true})
	if ms := owner.want(200, "", "GET", fmt.Sprintf("%s/members?brand_id=%d&q=zz", base, chainID), nil); ms["total"].(float64) != 0 {
		t.Fatalf("members: %v", ms)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/members", nil)

	// the brand's menu the head office writes and hands down (§8.2, §24.12): the outlet's row
	// locked at the store; the platform looks
	g2 := owner.want(200, "", "POST", base+"/items", map[string]any{"category_id": hc["id"], "code": "HQ2", "name": "总部面", "price": 8000,
		"pickup_available": true, "delivery_available": true, "scope": map[string]any{"all": true}})
	owner.want(200, "", "POST", base+"/publish", map[string]any{}, "Idempotency-Key", uniq("p"))

	// 在门店下架 / 上架 and 停用 several (docs/BULK_OFFSALE_DESIGN.md §6): the
	// area manager may not, the platform only looks, the store sees the lock
	sale := map[string]any{"item_ids": []any{g2["id"]}, "scope": map[string]any{"stores": []int64{b2}}}
	desk.want(403, "FORBIDDEN", "POST", base+"/items/store-off", sale)
	admin.want(403, "READ_ONLY", "POST", base+"/items/store-off", sale)
	owner.want(422, "VALIDATION", "POST", base+"/items/store-off", map[string]any{"item_ids": []any{}, "scope": map[string]any{"all": true}})
	if r := owner.want(200, "", "POST", base+"/items/store-off", sale); r["changed"].(float64) != 1 || r["kind"] != "store_off" || r["id"].(float64) == 0 {
		t.Fatalf("store off: %v", r)
	}
	var g2Copy int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND hq_item_id=$2`, b2, int64(g2["id"].(float64))).Scan(&g2Copy); err != nil {
		t.Fatal(err)
	}
	owner.want(409, "HQ_OFF", "PATCH", fmt.Sprintf("/merchant/branches/%d/items/%d", b2, g2Copy), map[string]any{"published": true})
	if m := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/menu", b2), nil); len(m["hq"].(map[string]any)["off"].([]any)) != 1 {
		t.Fatalf("the line on top of the store's menu: %v", m["hq"])
	}
	if r := owner.want(200, "", "POST", base+"/items/store-on", sale); r["changed"].(float64) != 1 || r["kind"] != "store_on" {
		t.Fatalf("store on: %v", r)
	}
	if l := owner.want(200, "", "GET", base+"/publishes", nil)["publishes"].([]any); l[0].(map[string]any)["kind"] != "store_on" ||
		l[1].(map[string]any)["kind"] != "store_off" {
		t.Fatalf("the records: %v", l[:2])
	}
	desk.want(403, "FORBIDDEN", "POST", base+"/items/stop", map[string]any{"item_ids": []any{hid}})
	admin.want(403, "READ_ONLY", "POST", base+"/items/stop", map[string]any{"item_ids": []any{hid}})
	owner.want(404, "NOT_FOUND", "POST", base+"/items/stop", map[string]any{"item_ids": []any{999999999}})
	if r := owner.want(200, "", "POST", base+"/items/stop", map[string]any{"item_ids": []any{hid}}); len(r["ids"].([]any)) != 0 || r["same"].(float64) != 1 {
		t.Fatalf("stopped already: %v", r)
	}
	menuURL := fmt.Sprintf("%s/brands/%d/menu", base, chainID)
	desk.want(403, "FORBIDDEN", "GET", menuURL, nil)
	bmenu := map[string]any{"own_menu": true, "outlet_local": true, "categories": []any{map[string]any{"key": "a", "name": "招牌"}},
		"items": []any{map[string]any{"hq_item_id": g2["id"], "category_key": "a", "name": "品牌面", "price": 7000, "published": true}}}
	admin.want(403, "READ_ONLY", "PUT", menuURL, bmenu)
	if m := owner.want(200, "", "PUT", menuURL, bmenu); m["unpublished"] != true || len(m["goods"].([]any)) != 1 || len(m["outlets"].([]any)) != 2 {
		t.Fatalf("the brand's menu: %v", m)
	}
	if pv := owner.want(200, "", "POST", menuURL+"/preview", nil); pv["changes"].(float64) != 2 || pv["menu"] != true {
		t.Fatalf("the brand menu's preview: %v", pv)
	}
	admin.want(403, "READ_ONLY", "POST", menuURL+"/publish", nil, "Idempotency-Key", uniq("bm"))
	if out := owner.want(200, "", "POST", menuURL+"/publish", nil, "Idempotency-Key", uniq("bm")); out["outlets"].(float64) != 2 {
		t.Fatalf("handed down: %v", out)
	}
	owner.want(409, "NOTHING_TO_PUBLISH", "POST", menuURL+"/publish", nil, "Idempotency-Key", uniq("bm"))
	sm := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/brands/%v/menu", b2, ob["brand_id"]), nil)
	if l := sm["items"].([]any); sm["hq"] != true || len(l) != 1 || l[0].(map[string]any)["hq"] != true || l[0].(map[string]any)["name"] != "品牌面" {
		t.Fatalf("the outlet's menu at the store: %v", sm)
	}
	if d := owner.want(200, "", "GET", fmt.Sprintf("%s/from/%v", menuURL, ob["brand_id"]), nil); len(d["items"].([]any)) != 1 {
		t.Fatalf("the outlet's menu as a draft: %v", d)
	}
	admin.want(200, "", "GET", menuURL, nil)

	// the boss's own role cannot be taken away by themselves
	var boss int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.owner).Scan(&boss); err != nil {
		t.Fatal(err)
	}
	owner.want(422, "VALIDATION", "DELETE", fmt.Sprintf("%s/roles/%d", base, boss), nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/roles/%d", base, cashier), nil)
	// a group with a price plan of its own stays until the plan is gone (review
	// 5b80f72 B10-2)
	owner.want(409, "GROUP_HAS_RULES", "DELETE", fmt.Sprintf("%s/groups/%d", base, gid), nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/price-plans/%v", base, groupPlan), nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/groups/%d", base, gid), nil)
}
