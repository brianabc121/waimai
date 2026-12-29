package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// TestHelperSignals: the first batch of "the helper grows"
// (docs/HELPER_GROW_DESIGN.md 第 6 节, 18 节 1.) keeps what people do once
// they looked something up, and learns nothing yet: what was typed and
// pressed, veiled (ZS51); where 带我去 ended (ZS52); "刚才问的是这个吗？"
// (ZS53); 👎 and what was wrong (ZS54); each the person's own. Their words
// and who they were go after 30 days. (What it learns of them, the second
// batch, is internal/app's TestHelperLearn.)
func TestHelperSignals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	anon, admin := newClient(t), adminClient(t)
	keepIntegrations(t)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": ""})
	t.Cleanup(func() { set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": "", "HELPER_ASK_TEACH": ""}) })

	// typed and pressed, typed and closed: a few at once, the words veiled and cut at 40
	dev := "dev-" + uniq("p")
	// words with no digits: a long run of them is veiled as a phone number
	mark := "餐盒" + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'a' + r - '0'
		}
		return 'x'
	}, uniq(""))
	picks := map[string]any{"side": "customer", "device": dev, "picks": []map[string]any{
		{"q": "怎么取消订单 0917 123 4567", "entry": "c.h.order_cancel", "rank": 2, "page": "/orders/abc123XYZ", "lang": "zh"},
		{"q": mark + strings.Repeat("长", 60), "entry": "", "page": "/me", "lang": "zh"},
		{"q": "  ", "entry": "c.h.refund"},
		{"q": "不在目录里的", "entry": "c.nothing.here"},
	}}
	if out := anon.want(200, "", "POST", "/customer/helper/picks", picks); out["kept"] != 2.0 {
		t.Fatalf("kept: %v", out)
	}
	var q, page, entry string
	var rank int
	var device, net string
	if err := a.DB.QueryRow(ctx, `SELECT q_veiled, page, entry_id, rank, device, net FROM helper_picks WHERE entry_id='c.h.order_cancel' AND device <> '' ORDER BY id DESC LIMIT 1`).
		Scan(&q, &page, &entry, &rank, &device, &net); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(q, "4567") || !strings.Contains(q, "[PHONE_1]") || page != "/orders/:id" || rank != 2 || device == "" || device == dev || net == "" {
		t.Fatalf("kept veiled, by the device's hash: %q %q %d %q %q", q, page, rank, device, net)
	}
	if err := a.DB.QueryRow(ctx, `SELECT q_veiled FROM helper_picks WHERE q_veiled LIKE $1 || '%'`, mark).Scan(&q); err != nil || len([]rune(q)) != 40 {
		t.Fatalf("cut at 40: %q %v", q, err)
	}
	anon.want(422, "VALIDATION", "POST", "/customer/helper/picks", map[string]any{"side": "merchant", "picks": []map[string]any{}})
	anon.want(422, "VALIDATION", "POST", "/customer/helper/picks", map[string]any{"side": "customer", "picks": []map[string]any{{"q": "x", "taught": "yes"}}})
	owner.want(422, "VALIDATION", "POST", "/help/picks", map[string]any{"side": "admin", "picks": []map[string]any{{"q": "x"}}})
	if out := owner.want(200, "", "POST", "/help/picks", map[string]any{"side": "merchant", "branch_id": f.branchID,
		"picks": []map[string]any{{"q": "暂停接单", "entry": "m.h.pause", "rank": 1, "page": "/merchant/settings", "lang": "zh"}}}); out["kept"] != 1.0 {
		t.Fatalf("the store's: %v", out)
	}
	var merchant *int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM helper_picks WHERE account_kind='staff' AND branch_id=$1 AND entry_id='m.h.pause' ORDER BY id DESC LIMIT 1`, f.branchID).
		Scan(&merchant); err != nil || merchant == nil {
		t.Fatalf("of the store's merchant: %v %v", merchant, err)
	}

	// a question the model found nothing for, then found on their own: 是 (ZS53)
	out := owner.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "stub-none " + mark, "lang": "zh", "page": "/merchant/menu", "branch_id": f.branchID})
	id := int64(out["ask_id"].(float64))
	if out["kind"] != "none" {
		t.Fatalf("nothing found: %v", out)
	}
	taught := fmt.Sprintf("/help/asks/%d/taught", id)
	owner.want(422, "VALIDATION", "POST", taught, map[string]any{"entry": "m.h.fees", "answer": "maybe"})
	owner.want(422, "VALIDATION", "POST", taught, map[string]any{"entry": "m.nothing", "answer": "yes"})
	cashier.want(404, "NOT_FOUND", "POST", taught, map[string]any{"entry": "m.h.fees", "answer": "yes"})
	owner.want(200, "", "POST", taught, map[string]any{"entry": "m.h.fees", "answer": "yes"})
	// a yes stays
	owner.want(200, "", "POST", taught, map[string]any{"entry": "m.h.pause", "answer": "seen"})
	var te, ta string
	if err := a.DB.QueryRow(ctx, `SELECT taught_entry, taught FROM helper_asks WHERE id=$1`, id).Scan(&te, &ta); err != nil || te != "m.h.fees" || ta != "yes" {
		t.Fatalf("taught: %q %q %v", te, ta, err)
	}

	// 带我去 of a question's card, as it ended; a place that is none of its steps is not kept
	walk := map[string]any{"side": "merchant", "entry": "m.h.fees", "came": "ask", "ask_id": id, "reached": 1, "ended": "missing", "anchor": "set-save",
		"page": "/merchant/settings", "branch_id": f.branchID}
	owner.want(200, "", "POST", "/help/walks", walk)
	walk["anchor"], walk["reached"] = "ord-print", 9
	cashier.want(200, "", "POST", "/help/walks", walk)
	var ask *int64
	var reached, steps int
	var anchor string
	if err := a.DB.QueryRow(ctx, `SELECT ask_id, reached, steps, anchor FROM helper_walks WHERE entry_id='m.h.fees' AND account_kind='staff' ORDER BY id DESC LIMIT 1`).
		Scan(&ask, &reached, &steps, &anchor); err != nil || ask != nil || reached != 2 || steps != 2 || anchor != "" {
		t.Fatalf("another's question, a place not of its steps: %v %d/%d %q %v", ask, reached, steps, anchor, err)
	}
	if err := a.DB.QueryRow(ctx, `SELECT ask_id, anchor FROM helper_walks WHERE ask_id=$1`, id).Scan(&ask, &anchor); err != nil || ask == nil || anchor != "set-save" {
		t.Fatalf("the asker's own: %v %q %v", ask, anchor, err)
	}
	owner.want(422, "VALIDATION", "POST", "/help/walks", map[string]any{"side": "merchant", "entry": "m.h.fees", "came": "ask", "ended": "lost"})
	owner.want(422, "VALIDATION", "POST", "/help/walks", map[string]any{"side": "merchant", "entry": "m.nothing", "came": "pick", "ended": "done"})
	anon.want(200, "", "POST", "/customer/helper/walks", map[string]any{"side": "customer", "entry": "c.h.order_cancel", "came": "pick", "reached": 2, "ended": "done", "device": dev})

	// 👎 and what was wrong at a tap (ZS54): only with 👎; another vote clears it
	out = owner.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "为什么顾客看不到我的店 " + mark, "lang": "zh", "branch_id": f.branchID, "local": []string{"m.f.no_perm"}})
	down := int64(out["ask_id"].(float64))
	res := fmt.Sprintf("/help/asks/%d/result", down)
	owner.want(422, "VALIDATION", "POST", res, map[string]any{"wrong": "not_this"})
	owner.want(422, "VALIDATION", "POST", res, map[string]any{"feedback": "down", "wrong": "ugly"})
	owner.want(200, "", "POST", res, map[string]any{"feedback": "down", "wrong": "not_this"})
	owner.want(200, "", "POST", res, map[string]any{"feedback": "down", "note": "要的是别的"})
	var wrong, note string
	if err := a.DB.QueryRow(ctx, `SELECT wrong, feedback_note FROM helper_asks WHERE id=$1`, down).Scan(&wrong, &note); err != nil || wrong != "not_this" || note != "要的是别的" {
		t.Fatalf("what was wrong: %q %q %v", wrong, note, err)
	}

	// the 没找到的问题 tab counts who showed what it meant; the 成长 tab the signals
	var group map[string]any
	for _, m := range list(admin.want(200, "", "GET", "/admin/helper/misses?days=1&side=merchant", nil), "items") {
		for _, x := range list(m.(map[string]any), "asks") {
			if x == float64(id) {
				group = m.(map[string]any)
			}
		}
	}
	if group == nil {
		t.Fatal("the question is not among 没找到的问题")
	}
	var fees map[string]any
	for _, x := range list(group, "taught") {
		if x.(map[string]any)["id"] == "m.h.fees" {
			fees = x.(map[string]any)
		}
	}
	// (one, unless a question alike from before was taught the same)
	if fees == nil || fees["people"].(float64) < 1 || fees["strong"].(float64) < 1 || fees["title"] == "m.h.fees" {
		t.Fatalf("taught by one: %v", group["taught"])
	}
	grow := admin.want(200, "", "GET", "/admin/helper/grow?side=merchant", nil)
	weeks := list(grow, "weeks")
	if len(weeks) != 12 || grow["learning"] != true || grow["learn_at"] != "03:00" || grow["since"] == nil {
		t.Fatalf("twelve weeks: %d %v %v", len(weeks), grow["learning"], grow["since"])
	}
	wk := weeks[11].(map[string]any)
	if wk["taught_yes"].(float64) < 1 || wk["walk_missing"].(float64) < 2 || wk["picks"].(float64) < 1 || wk["wrong"].(float64) < 1 || wk["cost_usd"] != nil {
		t.Fatalf("this week: %v", wk)
	}
	if b := list(grow, "broken"); len(b) == 0 {
		t.Fatalf("the walks that found no place: %v", grow["broken"])
	}
	admin.want(422, "VALIDATION", "GET", "/admin/helper/grow?side=kitchen", nil)
	if all := admin.want(200, "", "GET", "/admin/helper/grow", nil); list(all, "weeks")[11].(map[string]any)["cost_usd"] == nil {
		t.Fatalf("the cost of all sides: %v", list(all, "weeks")[11])
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/grow", nil)

	// "刚才问的是这个吗？" is the platform's switch, on unless off
	if out := anon.want(200, "", "GET", "/help/catalog?side=merchant", nil); out["teach"] != true {
		t.Fatalf("teach on: %v", out["teach"])
	}
	set(map[string]string{"HELPER_ASK_TEACH": "false"})
	if out := anon.want(200, "", "GET", "/help/catalog?side=merchant", nil); out["teach"] != false {
		t.Fatalf("teach off: %v", out["teach"])
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_ASK_TEACH": "maybe"}})

	// after 30 days the words, who and their network go; the rows stay
	if _, err := a.DB.Exec(ctx, `UPDATE helper_picks SET created_at = now() - interval '31 days' WHERE q_veiled LIKE $1 || '%'`, mark); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE helper_walks SET created_at = now() - interval '31 days' WHERE ask_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_picks WHERE q_veiled LIKE $1 || '%' OR (created_at < now() - interval '30 days' AND (device <> '' OR net <> '' OR account_id IS NOT NULL))`, mark).
		Scan(&left); err != nil || left != 0 {
		t.Fatalf("picks emptied: %d %v", left, err)
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_walks WHERE ask_id = $1 AND account_id IS NULL AND ended = 'missing'`, id).Scan(&left); err != nil || left != 1 {
		t.Fatalf("walk emptied, kept: %d %v", left, err)
	}
}

// TestHelperSupportAnswer: on the card of a question taken to the platform's
// support, the platform marks the answer: one to three entries of the side
// it was asked on, 系统没有这个功能, or 是故障 (docs/HELPER_GROW_DESIGN.md ZS55);
// only of that conversation's own questions.
func TestHelperSupportAnswer(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin, cust := adminClient(t), verifiedCustomer(t)
	keepIntegrations(t)
	owner := login(t, f.owner)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	party, store := fmt.Sprintf("c_%d", custID), fmt.Sprintf("s_%d", f.branchID)
	out := cust.want(200, "", "POST", "/customer/helper/support", map[string]any{"side": "customer", "q": "订单怎么取消 " + uniq("q"), "lang": "zh", "page": "/orders"})
	id := int64(out["ask_id"].(float64))
	answer := fmt.Sprintf("/admin/support/%s/helper-asks/%d/answer", party, id)

	owner.want(401, "UNAUTHENTICATED", "POST", answer, map[string]any{"entries": []string{"c.h.order_cancel"}})
	admin.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/admin/support/%s/helper-asks/%d/answer", store, id), map[string]any{"none": true})
	admin.want(422, "VALIDATION", "POST", answer, map[string]any{"entries": []string{"m.h.fees"}})
	admin.want(422, "VALIDATION", "POST", answer, map[string]any{"entries": []string{"c.h.order_cancel"}, "none": true})
	admin.want(422, "VALIDATION", "POST", answer, map[string]any{"entries": []string{"c.h.order_cancel", "c.h.refund", "c.h.review", "c.h.order_again"}})
	mk := admin.want(200, "", "POST", answer, map[string]any{"entries": []string{"c.h.order_cancel", "c.h.order_cancel", "c.h.refund"}})
	if es := list(mk, "entries"); mk["as"] != "entries" || len(es) != 2 || es[0].(map[string]any)["title"] == "c.h.order_cancel" {
		t.Fatalf("marked: %v", mk)
	}
	var as string
	var entries []string
	var by *int64
	if err := a.DB.QueryRow(ctx, `SELECT support_as, support_entries, support_by FROM helper_asks WHERE id=$1`, id).Scan(&as, &entries, &by); err != nil ||
		as != "entries" || len(entries) != 2 || by == nil {
		t.Fatalf("kept: %q %v %v %v", as, entries, by, err)
	}
	// the platform's card says it, and the side to pick from; the customer's does not
	ref := map[string]any{"cards": []map[string]any{{"k": "helper", "id": id}}}
	v := list(admin.want(200, "", "POST", "/admin/chat-cards", ref), "cards")[0].(map[string]any)
	h, _ := v["helper"].(map[string]any)
	if h == nil || h["side"] != "customer" || h["support_as"] != "entries" || len(list(h, "support")) != 2 {
		t.Fatalf("the platform's card: %v", v["helper"])
	}
	if v := list(cust.want(200, "", "POST", "/customer/chat-cards", ref), "cards")[0].(map[string]any); v["helper"] != nil {
		t.Fatalf("not on the customer's: %v", v["helper"])
	}
	if mk := admin.want(200, "", "POST", answer, map[string]any{"bug": true}); mk["as"] != "bug" || len(list(mk, "entries")) != 0 {
		t.Fatalf("a bug: %v", mk)
	}
	if mk := admin.want(200, "", "POST", answer, map[string]any{}); mk["as"] != "" {
		t.Fatalf("taken away: %v", mk)
	}
	if err := a.DB.QueryRow(ctx, `SELECT support_as, support_by FROM helper_asks WHERE id=$1`, id).Scan(&as, &by); err != nil || as != "" || by != nil {
		t.Fatalf("taken away: %q %v %v", as, by, err)
	}

	// a store's question, in the store's conversation
	out = owner.want(200, "", "POST", "/help/support", map[string]any{"side": "merchant", "q": "暂停接单在哪 " + uniq("s"), "lang": "zh", "branch_id": f.branchID})
	sid := int64(out["ask_id"].(float64))
	admin.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/admin/support/%s/helper-asks/%d/answer", party, sid), map[string]any{"none": true})
	if mk := admin.want(200, "", "POST", fmt.Sprintf("/admin/support/%s/helper-asks/%d/answer", store, sid), map[string]any{"entries": []string{"m.h.pause"}}); mk["as"] != "entries" {
		t.Fatalf("the store's: %v", mk)
	}
}

// TestHelperLearnedAPI: the platform's list of what the helper learned, one
// of them, what it does to one, and the night's learning at once (第二批,
// 第 12 节 1.); a store's staff cannot.
func TestHelperLearnedAPI(t *testing.T) {
	f := newFixture(t)
	admin, owner := adminClient(t), login(t, f.owner)
	keepIntegrations(t)
	run := admin.want(200, "", "POST", "/admin/helper/learn/run", nil)
	if run["id"] == nil || run["ended_at"] == nil || run["counts"] == nil {
		t.Fatalf("the learning at once: %v", run)
	}
	got := admin.want(200, "", "GET", "/admin/helper/learned?side=merchant&kind=word", nil)
	if got["items"] == nil || got["counts"] == nil {
		t.Fatalf("the list: %v", got)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/helper/learned?side=kitchen", nil)
	admin.want(404, "NOT_FOUND", "GET", "/admin/helper/learned/999999999", nil)
	admin.want(404, "NOT_FOUND", "POST", "/admin/helper/learned/999999999/withdraw", nil)
	if grow := admin.want(200, "", "GET", "/admin/helper/grow", nil); grow["last_run"] == nil {
		t.Fatalf("the last learning on the tab: %v", grow["last_run"])
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/learned", nil)
}

// TestHelperWeeklyAPI: 立刻体检一次, 看过了，继续学 and the list for the
// people who write the code (docs/HELPER_GROW_DESIGN.md ZS78, ZS64), the
// platform's only.
func TestHelperWeeklyAPI(t *testing.T) {
	f := newFixture(t)
	admin, owner := adminClient(t), login(t, f.owner)
	keepIntegrations(t)
	// no evaluation of its own beside the tests of the evaluation
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_MODEL_ON": "false"}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_MODEL_ON": ""}})
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM helper_learn_runs WHERE kind = 'weekly'`)
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM helper_fixes`)
	})
	w := admin.want(200, "", "POST", "/admin/helper/learn/weekly", nil)
	check, _ := w["check"].(map[string]any)
	if w["id"] == nil || check == nil || check["search"] == nil || check["hit"] != nil || check["model_why"] != "no_model" {
		t.Fatalf("the check at once: %v", w)
	}
	if grow := admin.want(200, "", "GET", "/admin/helper/grow", nil); grow["weekly"] == nil || grow["frozen"] != false {
		t.Fatalf("the check on the tab: %v %v", grow["weekly"], grow["frozen"])
	}
	admin.want(200, "", "POST", "/admin/helper/learn/resume", nil)
	if got := admin.want(200, "", "GET", "/admin/helper/fixes?side=merchant", nil); got["items"] == nil {
		t.Fatalf("the list: %v", got)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/helper/fixes/1/fixed", nil)
	admin.want(404, "NOT_FOUND", "POST", "/admin/helper/fixes/999999999/done", nil)
	owner.want(401, "UNAUTHENTICATED", "POST", "/admin/helper/learn/weekly", nil)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/fixes", nil)
}
