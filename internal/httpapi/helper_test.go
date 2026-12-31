package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestHelperCatalog: every side's catalog is open to all, the platform's own
// to its administrators alone (review bea0966 B57a-16), says whether the
// platform switched the helper on there and what it looks like, and is asked
// again with its ETag (docs/HELPER_DESIGN.md §16.3, §16.4).
func TestHelperCatalog(t *testing.T) {
	anon, admin := newClient(t), adminClient(t)
	keepIntegrations(t)
	for _, side := range []string{"customer", "merchant", "hq", "work", "admin"} {
		who := anon
		if side == "admin" {
			anon.want(401, "UNAUTHENTICATED", "GET", "/help/catalog?side="+side, nil)
			who = admin
		}
		out := who.want(200, "", "GET", "/help/catalog?side="+side, nil)
		es, _ := out["entries"].([]any)
		if out["side"] != side || out["on"] != true || out["look"] != "pet" || len(es) < 8 || len(out["version"].(string)) != 12 {
			t.Fatalf("%s: %v %v %v %d entries, version %v", side, out["side"], out["on"], out["look"], len(es), out["version"])
		}
	}
	anon.want(422, "VALIDATION", "GET", "/help/catalog?side=kitchen", nil)
	etag := func(side, have string) (int, string) {
		req, _ := http.NewRequest("GET", server.URL+"/api/v1/help/catalog?side="+side, nil)
		if have != "" {
			req.Header.Set("If-None-Match", have)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("ETag")
	}
	st, tag := etag("customer", "")
	if st != 200 || !strings.HasPrefix(tag, `W/"`) {
		t.Fatalf("first: %d %q", st, tag)
	}
	if st, _ := etag("customer", tag); st != http.StatusNotModified {
		t.Fatalf("again with its ETag: %d", st)
	}
	// a page's own language (docs/MERCHANT_PERF_DESIGN.md SD6): its texts, the
	// English and the Chinese, and another ETag
	all := anon.want(200, "", "GET", "/help/catalog?side=merchant", nil)
	th := anon.want(200, "", "GET", "/help/catalog?side=merchant&lang=th", nil)
	texts := func(m map[string]any) map[string]any { x, _ := m["texts"].(map[string]any); return x }
	if len(texts(th)) != len(texts(all)) || len(texts(th)) < 100 || !reflect.DeepEqual(th["entries"], all["entries"]) {
		t.Fatalf("in Thai: %d texts of %d", len(texts(th)), len(texts(all)))
	}
	for k, v := range texts(th) {
		one, _ := v.(map[string]any)
		whole, _ := texts(all)[k].(map[string]any)
		if len(one) > 3 || one["th"] != whole["th"] || one["en"] != whole["en"] || one["zh"] != whole["zh"] {
			t.Fatalf("%s in Thai: %v of %v", k, one, whole)
		}
	}
	if len(texts(all)["fh.tip.m.import"].(map[string]any)) < 10 {
		t.Fatal("without lang= it is every language")
	}
	if st, tag2 := etag("customer&lang=th", tag); st != 200 || tag2 == tag {
		t.Fatalf("another language has its own ETag: %d %q", st, tag2)
	}
	// switched off on the customers' side, and the simple button for all: a new ETag
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_CUSTOMER_ON": "false", "HELPER_LOOK": "plain"}})
	if st, tag2 := etag("customer", tag); st != 200 || tag2 == tag {
		t.Fatalf("after the switch: %d %q", st, tag2)
	}
	if out := anon.want(200, "", "GET", "/help/catalog?side=customer", nil); out["on"] != false || out["look"] != "plain" {
		t.Fatalf("customers' side off: %v %v", out["on"], out["look"])
	}
	if out := anon.want(200, "", "GET", "/help/catalog?side=merchant", nil); out["on"] != true || out["look"] != "plain" {
		t.Fatalf("the back office stays on: %v %v", out["on"], out["look"])
	}
	// every page knows from /config whether to download the helper at all (§5)
	conf := anon.want(200, "", "GET", "/config", nil)
	if h, _ := conf["helper"].(map[string]any); h["customer"] != false || h["merchant"] != true || h["hq"] != true || h["work"] != true || h["admin"] != true {
		t.Fatalf("/config's helper: %v", h)
	}
	// and the look, for the first button before the catalog has come
	if conf["helper_look"] != "plain" {
		t.Fatalf("/config's helper_look: %v", conf["helper_look"])
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_WORK_ON": "yes"}})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_LOOK": "cat"}})
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_CUSTOMER_ON": "", "HELPER_LOOK": ""}})
	if out := anon.want(200, "", "GET", "/help/catalog?side=customer", nil); out["on"] != true || out["look"] != "pet" {
		t.Fatalf("back to the defaults: %v %v", out["on"], out["look"])
	}
}

// TestHelperPrefs: a person's switch, place and look (ZS7–ZS9): a customer's
// by their account, the staff's by theirs; "today off" comes back by itself;
// closing the account takes them away.
func TestHelperPrefs(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/helper", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/help/me", nil)
	cust := verifiedCustomer(t)
	if p := cust.want(200, "", "GET", "/customer/helper", nil); p["state"] != "on" || p["saved"] != false || p["side"] != "" || p["y"] != nil {
		t.Fatalf("never chose: %v", p)
	}
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"side": "left", "y": 0.4242, "look": "plain"}); p["side"] != "left" ||
		p["y"] != 0.424 || p["look"] != "plain" || p["state"] != "on" || p["saved"] != true {
		t.Fatalf("moved: %v", p)
	}
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"state": "today_off"})
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"state": "today_off", "off_until": time.Now().Add(48 * time.Hour)})
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"y": 1.5})
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"state": "maybe"})
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"state": "today_off", "off_until": time.Now().Add(5 * time.Hour)}); p["state"] != "today_off" ||
		p["off_until"] == nil || p["side"] != "left" {
		t.Fatalf("today off: %v", p)
	}
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if _, err := a.DB.Exec(ctx, `UPDATE helper_prefs SET off_until = now() - interval '1 minute' WHERE account_kind='customer' AND account_id=$1`, custID); err != nil {
		t.Fatal(err)
	}
	if p := cust.want(200, "", "GET", "/customer/helper", nil); p["state"] != "on" || p["off_until"] != nil {
		t.Fatalf("the next day: %v", p)
	}
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"state": "off", "clear_y": true}); p["state"] != "off" || p["y"] != nil || p["look"] != "plain" {
		t.Fatalf("off: %v", p)
	}

	// the staff: one row for the back office, the head office and the workbench
	owner := login(t, f.owner)
	if p := owner.want(200, "", "GET", "/help/me", nil); p["state"] != "on" || p["saved"] != false {
		t.Fatalf("the owner never chose: %v", p)
	}
	owner.want(200, "", "PUT", "/help/me", map[string]any{"look": "pet", "side": "right"})
	if p := login(t, f.owner).want(200, "", "GET", "/help/me", nil); p["look"] != "pet" || p["side"] != "right" {
		t.Fatalf("on another device: %v", p)
	}
	if p := login(t, f.cashier).want(200, "", "GET", "/help/me", nil); p["saved"] != false {
		t.Fatalf("each their own: %v", p)
	}

	// closing the account
	cust.want(200, "", "POST", "/customer/close", map[string]any{"confirm": "注销"})
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_prefs WHERE account_kind='customer' AND account_id=$1`, custID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("closed: %d rows, %v", left, err)
	}
}

// TestHelperTips: the hippo's tips (docs/HELPER_DESIGN.md §12): the catalog
// brings a side's tips and limits; a person's heard tips and day count are
// kept (ZS44, ZS45); three in a row nobody heard is a week of quiet, and
// 想听提示点这里 ends it (ZS46); the hello and 偶尔 / 多一点 / 安静 (ZS49, ZS50);
// the facts a tip may ask; the platform's limits.
func TestHelperTips(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	anon, admin := newClient(t), adminClient(t)
	keepIntegrations(t)
	out := anon.want(200, "", "GET", "/help/catalog?side=merchant", nil)
	tips, _ := out["tips"].([]any)
	lim, _ := out["tip_limits"].(map[string]any)
	if len(tips) < 10 || lim["on"] != true || lim["idle"] != 30.0 || lim["gap"] != 5.0 || lim["day"] != 5.0 {
		t.Fatalf("merchant tips: %d, %v", len(tips), lim)
	}
	if texts := out["texts"].(map[string]any); texts["fh.tip.m.import"] == nil || texts["rp.nav"] == nil || texts["fh.hol.christmas"] == nil {
		t.Fatal("the tips' texts, the buttons they name and the greetings come with the catalog")
	}
	if hol, _ := out["holidays"].([]any); len(hol) < 4 {
		t.Fatalf("the holidays come with the catalog: %v", out["holidays"])
	}
	if lim := anon.want(200, "", "GET", "/help/catalog?side=work", nil)["tip_limits"].(map[string]any); lim["idle"] != 45.0 || lim["day"] != 2.0 {
		t.Fatalf("work limits: %v", lim)
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_TIP_LIMITS": "idle:5"}})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_TIP_LIMITS": "nap:1,2,3"}})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_TIPS_ON": "maybe"}})
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_TIP_LIMITS": "idle:4,6,8 gap:0,0.5,1", "HELPER_TIPS_ON": "false"}})
	if lim := anon.want(200, "", "GET", "/help/catalog?side=customer", nil)["tip_limits"].(map[string]any); lim["on"] != false || lim["idle"] != 4.0 || lim["gap"] != 0.0 || lim["day"] != 3.0 {
		t.Fatalf("set by the platform: %v", lim)
	}
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_TIP_LIMITS": "", "HELPER_TIPS_ON": ""}})

	cust := verifiedCustomer(t)
	p := cust.want(200, "", "GET", "/customer/helper", nil)
	if p["tips"] != "" || p["intro_done"] != false || p["tips_today"] != 0.0 || len(p["seen"].(map[string]any)) != 0 || p["facts"] == nil {
		t.Fatalf("never heard one: %v", p)
	}
	if facts := p["facts"].([]any); len(facts) != 0 {
		t.Fatalf("no orders yet: %v", facts)
	}
	day := time.Now().Format("2006-01-02")
	cust.want(422, "VALIDATION", "POST", "/customer/helper/tips", map[string]any{"tip": "t.c.nothing", "outcome": "shown", "day": day})
	cust.want(422, "VALIDATION", "POST", "/customer/helper/tips", map[string]any{"tip": "t.c.any.ask", "outcome": "loved", "day": day})
	cust.want(422, "VALIDATION", "POST", "/customer/helper/tips", map[string]any{"tip": "t.c.any.ask", "outcome": "shown", "day": "2020-01-01"})
	p = cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": "t.c.any.ask", "outcome": "shown", "day": day})
	seen := p["seen"].(map[string]any)["t.c.any.ask"].(map[string]any)
	if p["tips_today"] != 1.0 || p["tips_day"] != day || p["last_tip_at"] == nil || seen["shown"] != 1.0 || seen["outcome"] != "" {
		t.Fatalf("one heard: %v", p)
	}
	p = cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": "t.c.any.ask", "outcome": "ok", "day": day})
	if p["seen"].(map[string]any)["t.c.any.ask"].(map[string]any)["outcome"] != "ok" || p["ignored_run"] != 0.0 {
		t.Fatalf("知道了: %v", p)
	}
	// three in a row nobody heard: quiet for a week
	for i, tip := range []string{"t.c.home.place", "t.c.me.push", "t.c.privacy.dm"} {
		cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": tip, "outcome": "shown", "day": day})
		p = cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": tip, "outcome": "ignored", "day": day})
		if i < 2 && (p["ignored_run"] != float64(i+1) || p["quiet_until"] != nil) {
			t.Fatalf("ignored %d: %v", i+1, p)
		}
	}
	q, _ := time.Parse(time.RFC3339Nano, p["quiet_until"].(string))
	if p["ignored_run"] != 0.0 || q.Before(time.Now().Add(6*24*time.Hour)) || p["tips_today"] != 4.0 {
		t.Fatalf("a week of quiet: %v", p)
	}
	if s := p["seen"].(map[string]any)["t.c.privacy.dm"].(map[string]any); s["ignored"] != 1.0 || s["outcome"] != "ignored" {
		t.Fatalf("ignored once: %v", s)
	}
	p = cust.want(200, "", "PUT", "/customer/helper", map[string]any{"clear_quiet": true, "tips": "more", "intro_done": true})
	if p["quiet_until"] != nil || p["tips"] != "more" || p["intro_done"] != true || p["tips_today"] != 4.0 {
		t.Fatalf("想听提示点这里: %v", p)
	}
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"tips": "loud"})
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"tips": "some"}); p["tips"] != "" {
		t.Fatalf("偶尔 is the default: %v", p)
	}

	// the staff's, and a store's facts
	owner := login(t, f.owner)
	if p := owner.want(200, "", "POST", "/help/tips", map[string]any{"tip": "t.m.menu.import", "outcome": "never", "day": day}); p["seen"].(map[string]any)["t.m.menu.import"].(map[string]any)["outcome"] != "never" {
		t.Fatalf("staff: %v", p)
	}
	// 找什么？问我 (ZS29) is a tip of the browser's own; one not in any file is not
	if p := owner.want(200, "", "POST", "/help/tips", map[string]any{"tip": "t.any.stuck", "outcome": "shown", "day": day}); p["seen"].(map[string]any)["t.any.stuck"].(map[string]any)["shown"] != 1.0 {
		t.Fatalf("stuck: %v", p)
	}
	owner.want(422, "VALIDATION", "POST", "/help/tips", map[string]any{"tip": "t.any.nothing", "outcome": "shown", "day": day})
	base := fmt.Sprintf("/merchant/branches/%d/help/facts", f.branchID)
	if facts := owner.want(200, "", "GET", base, nil)["facts"].([]any); len(facts) != 0 {
		t.Fatalf("no import yet: %v", facts)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO menu_imports (branch_id, filename) VALUES ($1, 'x.xlsx')`, f.branchID); err != nil {
		t.Fatal(err)
	}
	if facts := owner.want(200, "", "GET", base, nil)["facts"].([]any); len(facts) != 1 || facts[0] != "used:menu_import" {
		t.Fatalf("imported: %v", facts)
	}
	newClient(t).want(401, "UNAUTHENTICATED", "GET", base, nil)

	// closing the account takes the tips heard too
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cust.want(200, "", "POST", "/customer/close", map[string]any{"confirm": "注销"})
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_tip_seen WHERE account_kind='customer' AND account_id=$1`, custID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("closed: %d rows, %v", left, err)
	}
}

// TestHelperAsk: a question the browser is not sure of goes to the model
// (the stand-in), which only picks among the candidates (ZS21); the question
// is kept veiled (ZS26); each person has so many a day (ZS24); a sure one is
// only kept; what came of it is the asker's own to say (docs/HELPER_DESIGN.md §10).
func TestHelperAsk(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	anon, admin := newClient(t), adminClient(t)
	keepIntegrations(t)
	owner := login(t, f.owner)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_LIMITS": "staff:lots"}})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_MODEL": "claude-haiku-5-5"}})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_DAY_BUDGET": "-1"}})
	t.Cleanup(func() { set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": "", "HELPER_MODEL_ON": ""}) })

	// no line may take what people wrote: the browser's search alone
	q := map[string]any{"side": "merchant", "q": "为什么顾客看不到我的店？电话 0917 123 4567", "page": "/merchant/menu", "lang": "zh", "branch_id": f.branchID}
	if out := owner.want(200, "", "POST", "/help/ask", q); out["via"] != "local" || out["why"] != "off" || out["ask_id"] == nil {
		t.Fatalf("no model: %v", out)
	}
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": "staff:2 visitor:1"})
	q["local"] = []string{"m.f.no_perm", "m.nothing", "m.h.off_sale"}
	out := owner.want(200, "", "POST", "/help/ask", q)
	es, _ := out["entries"].([]any)
	if out["via"] != "model" || out["kind"] != "answer" || len(es) != 1 || es[0] != "m.f.no_perm" || out["say"] != "可以用{1}。" || out["left"] != 1.0 {
		t.Fatalf("answered: %v", out)
	}
	id := int64(out["ask_id"].(float64))
	var text, page, via string
	var merchant *int64
	if err := a.DB.QueryRow(ctx, `SELECT text_veiled, page, via, merchant_id FROM helper_asks WHERE id=$1`, id).Scan(&text, &page, &via, &merchant); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "4567") || !strings.Contains(text, "[PHONE_1]") || page != "/merchant/menu" || via != "model" || merchant == nil {
		t.Fatalf("kept veiled: %q %q %q %v", text, page, via, merchant)
	}
	var calls int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature='helper' AND ref_kind='helper_ask' AND ref_id=$1 AND branch_id=$2`, id, f.branchID).Scan(&calls); err != nil || calls != 1 {
		t.Fatalf("the usage page has it: %d %v", calls, err)
	}
	// a question about money back: which one (ZS13), going on from the first
	out = owner.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "怎么退钱给顾客", "lang": "zh", "follows": id, "branch_id": f.branchID})
	if es, _ := out["entries"].([]any); out["kind"] != "choose" || len(es) != 2 || out["left"] != 0.0 {
		t.Fatalf("choose: %v", out)
	}
	var follows *int64
	if err := a.DB.QueryRow(ctx, `SELECT follows FROM helper_asks WHERE id=$1`, int64(out["ask_id"].(float64))).Scan(&follows); err != nil || follows == nil || *follows != id {
		t.Fatalf("goes on from the first: %v %v", follows, err)
	}
	// the day's two are used: the browser's search alone
	if out := owner.want(200, "", "POST", "/help/ask", q); out["via"] != "local" || out["why"] != "limit" || out["left"] != nil {
		t.Fatalf("limit: %v", out)
	}
	// sure of it in the browser: only kept, takes nothing
	if out := owner.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "售罄", "lang": "zh", "sure": true, "local": []string{"m.h.sold_out"}}); out["via"] != "local" || out["why"] != "sure" {
		t.Fatalf("sure: %v", out)
	}
	owner.want(422, "VALIDATION", "POST", "/help/ask", map[string]any{"side": "customer", "q": "x"})
	owner.want(422, "VALIDATION", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "  "})
	// what came of it: forward only, and only the asker's
	base := fmt.Sprintf("/help/asks/%d/result", id)
	owner.want(200, "", "POST", base, map[string]any{"result": "clicked", "feedback": "up"})
	owner.want(200, "", "POST", base, map[string]any{"result": "found"})
	owner.want(200, "", "POST", base, map[string]any{"result": "clicked"})
	owner.want(422, "VALIDATION", "POST", base, map[string]any{"result": "loved"})
	login(t, f.cashier).want(404, "NOT_FOUND", "POST", base, map[string]any{"feedback": "down"})
	var result, fb string
	if err := a.DB.QueryRow(ctx, `SELECT result, feedback FROM helper_asks WHERE id=$1`, id).Scan(&result, &fb); err != nil || result != "found" || fb != "up" {
		t.Fatalf("what came of it: %q %q %v", result, fb, err)
	}

	// a visitor, by their device: one a day, then the browser's search
	vq := map[string]any{"side": "customer", "q": "下单后想改地址怎么办", "lang": "zh", "device": "dev-" + uniq("v"), "page": "/orders"}
	out = anon.want(200, "", "POST", "/customer/helper/ask", vq)
	if out["via"] != "model" || out["kind"] != "answer" || out["left"] != 0.0 {
		t.Fatalf("visitor: %v", out)
	}
	vid := int64(out["ask_id"].(float64))
	if out := anon.want(200, "", "POST", "/customer/helper/ask", vq); out["why"] != "limit" {
		t.Fatalf("visitor's limit: %v", out)
	}
	anon.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/customer/helper/asks/%d/result", vid), map[string]any{"result": "clicked", "device": "another"})
	anon.want(200, "", "POST", fmt.Sprintf("/customer/helper/asks/%d/result", vid), map[string]any{"result": "clicked", "device": vq["device"]})
	anon.want(422, "VALIDATION", "POST", "/customer/helper/ask", map[string]any{"side": "merchant", "q": "x"})
	// switched off by the platform
	set(map[string]string{"HELPER_MODEL_ON": "false"})
	if out := anon.want(200, "", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": "怎么改地址", "lang": "zh", "device": "dev-" + uniq("w")}); out["why"] != "off" {
		t.Fatalf("off: %v", out)
	}

	// after 30 days the words and who asked go, the numbers stay (ZS26)
	if _, err := a.DB.Exec(ctx, `UPDATE helper_asks SET created_at = now() - interval '31 days' WHERE id IN ($1, $2)`, id, vid); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_asks WHERE id IN ($1, $2) AND text_veiled = '' AND say = '' AND account_id IS NULL AND device = '' AND result <> ''`, id, vid).Scan(&left); err != nil || left != 2 {
		t.Fatalf("emptied: %d %v", left, err)
	}
}

// 问人工客服 (docs/HELPER_DESIGN.md ZS31): the question goes to the platform's
// support as a card of the person's own, once; the platform sees what was
// asked, where and what the helper gave; 👎 says what was wrong (ZS18).
func TestHelperSupport(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	anon, admin, cust, other := newClient(t), adminClient(t), verifiedCustomer(t), verifiedCustomer(t)
	keepIntegrations(t)
	owner := login(t, f.owner)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": ""})
	t.Cleanup(func() { set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": ""}) })
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	party := fmt.Sprintf("c_%d", custID)
	cards := func(where string) int {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM support_messages m JOIN support_threads t ON t.id = m.thread_id
			WHERE t.party = $1 AND m.kind = 'cards' AND m.body LIKE '%"helper"%'`, where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// a customer's question, answered by the model, then 👎 with what was wrong (veiled)
	out := cust.want(200, "", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": "下单后想改地址怎么办", "lang": "zh", "page": "/orders"})
	id := int64(out["ask_id"].(float64))
	res := fmt.Sprintf("/customer/helper/asks/%d/result", id)
	cust.want(200, "", "POST", res, map[string]any{"feedback": "down"})
	cust.want(200, "", "POST", res, map[string]any{"feedback": "down", "note": "  找不到按钮  我电话 0917 123 4567 "})
	var fb, note string
	if err := a.DB.QueryRow(ctx, `SELECT feedback, feedback_note FROM helper_asks WHERE id=$1`, id).Scan(&fb, &note); err != nil || fb != "down" ||
		strings.Contains(note, "4567") || !strings.HasPrefix(note, "找不到按钮 我电话 [PHONE_") {
		t.Fatalf("👎 and what was wrong: %q %q %v", fb, note, err)
	}

	// to a person: the card goes once, the question shows support
	anon.want(401, "LOGIN_REQUIRED", "POST", "/customer/helper/support", map[string]any{"side": "customer", "ask_id": id, "device": "x"})
	other.want(404, "NOT_FOUND", "POST", "/customer/helper/support", map[string]any{"side": "customer", "ask_id": id})
	for range 2 {
		if out := cust.want(200, "", "POST", "/customer/helper/support", map[string]any{"side": "customer", "ask_id": id}); out["to"] != "/me/support/chat" {
			t.Fatalf("where to: %v", out)
		}
	}
	var result string
	if err := a.DB.QueryRow(ctx, `SELECT result FROM helper_asks WHERE id=$1`, id).Scan(&result); err != nil || result != "support" || cards(party) != 1 {
		t.Fatalf("sent once: %q %d %v", result, cards(party), err)
	}
	// what was in the box, not asked yet: kept only, then sent
	out = cust.want(200, "", "POST", "/customer/helper/support", map[string]any{"side": "customer", "q": "优惠券过期了还能用吗", "lang": "zh", "page": "/me/coupons"})
	box := int64(out["ask_id"].(float64))
	var via, why string
	if err := a.DB.QueryRow(ctx, `SELECT via, local_why, result FROM helper_asks WHERE id=$1`, box).Scan(&via, &why, &result); err != nil ||
		via != "local" || why != "" || result != "support" || cards(party) != 2 {
		t.Fatalf("kept and sent: %q %q %q %d %v", via, why, result, cards(party), err)
	}
	// nothing asked, nothing in the box: only where the conversation is
	if out := cust.want(200, "", "POST", "/customer/helper/support", map[string]any{"side": "customer"}); out["to"] != "/me/support/chat" || out["ask_id"] != nil {
		t.Fatalf("only the way: %v", out)
	}

	// the card: the platform and the customer see the question; nobody else
	ref := map[string]any{"cards": []map[string]any{{"k": "helper", "id": id}}}
	v := list(admin.want(200, "", "POST", "/admin/chat-cards", ref), "cards")[0].(map[string]any)
	if v["state"] != "ok" || v["name"] != "下单后想改地址怎么办" || v["where"] == "" || v["where"] == "/orders" || v["text"] == "" ||
		v["vote"] != "down" || v["status"] != "support" || v["answer"] != "answer" || !strings.HasPrefix(v["note"].(string), "找不到按钮") {
		t.Fatalf("the platform's card: %v", v)
	}
	if v := list(cust.want(200, "", "POST", "/customer/chat-cards", ref), "cards")[0].(map[string]any); v["state"] != "ok" || v["name"] == nil {
		t.Fatalf("the customer's own: %v", v)
	}
	if v := list(other.want(200, "", "POST", "/customer/chat-cards", ref), "cards")[0].(map[string]any); v["state"] != "invalid" || v["name"] != nil {
		t.Fatalf("not another's: %v", v)
	}
	// the card is not sent from a page: not someone else's, not to a store
	other.want(403, "CARD_NOT_HERE", "POST", "/customer/im/p_1/messages", map[string]any{"data": fmt.Sprintf(`{"t":"cards","c":[{"k":"helper","id":%d}]}`, id)})
	cust.want(403, "CARD_NOT_HERE", "POST", fmt.Sprintf("/customer/im/b_%d/messages", f.branchID), map[string]any{"data": fmt.Sprintf(`{"t":"cards","c":[{"k":"helper","id":%d}]}`, id)})

	// a store's question goes to 平台消息, as the member of staff
	out = owner.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "为什么顾客看不到我的店", "lang": "zh", "page": "/merchant/menu",
		"branch_id": f.branchID, "local": []string{"m.f.no_perm"}})
	sid := int64(out["ask_id"].(float64))
	owner.want(422, "VALIDATION", "POST", "/help/support", map[string]any{"side": "merchant", "ask_id": sid})
	if out := owner.want(200, "", "POST", "/help/support", map[string]any{"side": "merchant", "ask_id": sid, "branch_id": f.branchID}); out["to"] != "/merchant/support" {
		t.Fatalf("the store's way: %v", out)
	}
	if n := cards(fmt.Sprintf("s_%d", f.branchID)); n != 1 {
		t.Fatalf("the store's card: %d", n)
	}
	sref := map[string]any{"cards": []map[string]any{{"k": "helper", "id": sid}}}
	if v := list(owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/support/cards", f.branchID), sref), "cards")[0].(map[string]any); v["state"] != "ok" || v["name"] == nil {
		t.Fatalf("the store's own card: %v", v)
	}
	if v := list(admin.want(200, "", "POST", "/admin/chat-cards", sref), "cards")[0].(map[string]any); v["where"] == "" || v["name"] == nil {
		t.Fatalf("the platform reads the store's: %v", v)
	}

	// the usage page: the call's question, its words and the cards by title
	var call int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM ai_calls WHERE ref_kind='helper_ask' AND ref_id=$1`, id).Scan(&call); err != nil {
		t.Fatal(err)
	}
	d := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai-usage/calls/%d", call), nil)
	h, _ := d["helper"].(map[string]any)
	if h == nil || h["text"] != "下单后想改地址怎么办" || h["page"] != "/orders" || h["page_title"] == "" || h["feedback"] != "down" || h["result"] != "support" {
		t.Fatalf("the usage page's question: %v", d["helper"])
	}
	if es, _ := h["entries"].([]any); len(es) == 0 || strings.Contains(h["say"].(string), "{1}") {
		t.Fatalf("the cards by title: %v", h)
	}

	// 👍 takes the note away; after 30 days it goes with the words
	cust.want(200, "", "POST", res, map[string]any{"feedback": "up"})
	if err := a.DB.QueryRow(ctx, `SELECT feedback_note FROM helper_asks WHERE id=$1`, id).Scan(&note); err != nil || note != "" {
		t.Fatalf("note gone with 👍: %q %v", note, err)
	}
	cust.want(200, "", "POST", res, map[string]any{"feedback": "down", "note": "还是不对"})
	if _, err := a.DB.Exec(ctx, `UPDATE helper_asks SET created_at = now() - interval '31 days' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if v := list(admin.want(200, "", "POST", "/admin/chat-cards", ref), "cards")[0].(map[string]any); v["state"] != "ended" || v["name"] != nil || v["note"] != nil {
		t.Fatalf("the card after 30 days: %v", v)
	}
}
