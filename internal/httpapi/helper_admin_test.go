package httpapi_test

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// TestHelperAdmin: the platform's page of the helper (docs/HELPER_DESIGN.md
// §13, 第四批上). The questions not found come alike together and go once
// done with; a word the platform adds reaches the browser's catalog and the
// server's own pick; its own answer is an entry people can be given; the
// entries asked for most; a tip nobody hears is paused by ZS47 and said
// again from the day it is let go.
func TestHelperAdmin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	anon, admin, cust := newClient(t), adminClient(t), verifiedCustomer(t)
	keepIntegrations(t)
	owner := login(t, f.owner)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": ""})
	mark := fmt.Sprintf("qzk%d", 1000+rand.Intn(9000))
	t.Cleanup(func() {
		set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": ""})
		for _, q := range []string{`DELETE FROM helper_words WHERE word LIKE '%' || $1 || '%'`, `DELETE FROM helper_cards WHERE title->>'zh' LIKE '%' || $1 || '%'`} {
			if _, err := a.DB.Exec(ctx, q, mark); err != nil {
				t.Error(err)
			}
		}
	})
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/overview", nil)
	anon.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/misses", nil)

	ask := func(q string, more map[string]any) map[string]any {
		body := map[string]any{"side": "customer", "q": q, "lang": "zh", "page": "/orders"}
		for k, v := range more {
			body[k] = v
		}
		return cust.want(200, "", "POST", "/customer/helper/ask", body)
	}
	before := admin.want(200, "", "GET", "/admin/helper/overview?days=1", nil)
	asksOf := func(o map[string]any) float64 { return o["periods"].([]any)[0].(map[string]any)["asks"].(float64) }

	// two alike questions the model found nothing for, one other
	ask("stub-none 怎么把"+mark+"海报打印出来", nil)
	ask("stub-none "+mark+"海报怎么打印", nil)
	other := ask("stub-none 我想要"+mark+"会员积分兑换礼品", nil)
	group := func(text string) map[string]any {
		for _, m := range list(admin.want(200, "", "GET", "/admin/helper/misses?days=1&side=customer&lang=zh", nil), "items") {
			g := m.(map[string]any)
			if s, _ := g["text"].(string); s == text {
				return g
			}
			for _, x := range g["also"].([]any) {
				if x == text {
					return g
				}
			}
		}
		return nil
	}
	g := group("stub-none " + mark + "海报怎么打印")
	if g == nil || g["n"].(float64) != 2 || g["why"].(map[string]any)["none"].(float64) != 2 || g["people"].(float64) != 1 || len(g["asks"].([]any)) != 2 {
		t.Fatalf("alike together: %v", g)
	}
	if o := group("stub-none 我想要" + mark + "会员积分兑换礼品"); o == nil || o["n"].(float64) != 1 {
		t.Fatalf("the other on its own: %v", o)
	}

	// the platform adds a word from them: the questions are done with, and
	// the word is in the catalog and in the server's pick
	_, etag0 := catalogETag(t, "customer")
	word := map[string]any{"side": "customer", "entry": "c.p.home", "lang": "zh", "word": mark + "海报", "asks": g["asks"]}
	w := admin.want(200, "", "POST", "/admin/helper/words", word)
	if w["title"] != "商城首页" || w["by"] == "" {
		t.Fatalf("the word: %v", w)
	}
	admin.want(409, "HELPER_WORD_THERE", "POST", "/admin/helper/words", word)
	admin.want(422, "VALIDATION", "POST", "/admin/helper/words", map[string]any{"side": "customer", "entry": "c.p.nobody", "lang": "zh", "word": "x"})
	if group("stub-none "+mark+"海报怎么打印") != nil {
		t.Fatal("done with")
	}
	cat, etag1 := catalogETag(t, "customer")
	if etag1 == etag0 || !slices.Contains(entryOf(cat, "c.p.home")["words"].(map[string]any)["zh"].([]any), any(mark+"海报")) {
		t.Fatalf("in the catalog: %s %s", etag0, etag1)
	}
	if out := ask(mark+"海报在哪", nil); out["via"] != "model" || out["entries"].([]any)[0] != "c.p.home" {
		t.Fatalf("the server's pick: %v", out)
	}

	// its own answer: an entry of the catalog, which may be given
	admin.want(422, "VALIDATION", "POST", "/admin/helper/cards", map[string]any{"side": "customer", "kind": "answer", "title": map[string]string{"zh": "为什么" + mark}, "say": map[string]string{"zh": "看这里"}})
	card := admin.want(200, "", "POST", "/admin/helper/cards", map[string]any{"side": "customer", "kind": "answer",
		"title": map[string]string{"zh": "为什么" + mark + "店看不到", "en": "Why " + mark}, "say": map[string]string{"zh": "可能店铺休息了，看看这家店的营业时间。"},
		"words": map[string][]string{"zh": {mark + "看不到店", " "}}, "related": []string{"c.p.home"}, "asks": []any{other["ask_id"]}})
	eid := card["entry_id"].(string)
	if eid == "" || card["related"].([]any)[0].(map[string]any)["title"] != "商城首页" || len(card["words"].(map[string]any)["zh"].([]any)) != 1 {
		t.Fatalf("the card: %v", card)
	}
	if group("stub-none 我想要"+mark+"会员积分兑换礼品") != nil {
		t.Fatal("the card's question is done with")
	}
	cat, _ = catalogETag(t, "customer")
	if e := entryOf(cat, eid); e == nil || e["kind"] != "faq" || e["title"].(map[string]any)["zh"] != "为什么"+mark+"店看不到" {
		t.Fatalf("served: %v", e)
	}
	ask(mark+"店怎么看不到", map[string]any{"sure": true, "local": []string{eid}})
	ask(mark+"首页在哪", map[string]any{"sure": true, "local": []string{"c.p.home"}})
	added := admin.want(200, "", "GET", "/admin/helper/added?side=customer", nil)
	var asked float64 = -1
	for _, c := range list(added, "cards") {
		if c.(map[string]any)["entry_id"] == eid {
			asked = c.(map[string]any)["asked"].(float64)
		}
	}
	if asked != 1 || len(list(added, "entries")) < 50 || len(list(added, "words")) == 0 {
		t.Fatalf("the platform's own: asked %v", asked)
	}
	card["title"].(map[string]any)["zh"] = "为什么" + mark + "店找不到"
	changed := admin.want(200, "", "PUT", fmt.Sprintf("/admin/helper/cards/%v", card["id"]), map[string]any{"side": "customer", "kind": "none",
		"title": card["title"], "say": map[string]string{"zh": "现在没有。"}})
	if changed["kind"] != "none" || changed["entry_id"] != eid {
		t.Fatalf("changed: %v", changed)
	}

	// the hardest: who had to ask, and how
	var home map[string]any
	for _, h := range list(admin.want(200, "", "GET", "/admin/helper/hardest?days=1&side=customer", nil), "items") {
		if h.(map[string]any)["entry"] == "c.p.home" {
			home = h.(map[string]any)
		}
	}
	if home == nil || home["people"].(float64) < 1 || home["title"] != "商城首页" {
		t.Fatalf("hardest: %v", home)
	}
	how := list(admin.want(200, "", "GET", "/admin/helper/hardest/asked?days=1&side=customer&entry=c.p.home", nil), "items")
	if !slices.Contains(how, any(mark+"首页在哪")) {
		t.Fatalf("how they asked: %v", how)
	}
	// the overview counts them
	after := admin.want(200, "", "GET", "/admin/helper/overview?days=1", nil)
	if asksOf(after)-asksOf(before) < 6 || len(list(after, "sides")) == 0 || after["model"] != true {
		t.Fatalf("overview: %v → %v", asksOf(before), asksOf(after))
	}
	// one ignored
	ig := ask("stub-none "+mark+"不知道说什么好呢", nil)
	if n := admin.want(200, "", "POST", "/admin/helper/misses/ignore", map[string]any{"asks": []any{ig["ask_id"]}}); n["ignored"].(float64) != 1 ||
		group("stub-none "+mark+"不知道说什么好呢") != nil {
		t.Fatalf("ignored: %v", n)
	}
	// gone
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/helper/cards/%v", card["id"]), nil)
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/helper/words/%v", w["id"]), nil)
	admin.want(404, "NOT_FOUND", "DELETE", fmt.Sprintf("/admin/helper/words/%v", w["id"]), nil)
	if cat, _ := catalogETag(t, "customer"); entryOf(cat, eid) != nil {
		t.Fatal("the card is gone from the catalog")
	}

	// ZS47: a tip shown over 200 times, over 80% heard by nobody, is paused
	tips, _ := help.TipsOf("merchant")
	tip := tips[len(tips)-1].ID
	t.Cleanup(func() {
		// let go through the page, so the server reads it at once
		admin.want(200, "", "POST", "/admin/helper/tips/"+tip+"/resume", nil)
		for _, q := range []string{`DELETE FROM helper_tip_daily WHERE tip_id = $1`, `DELETE FROM helper_tip_counted WHERE tip_id = $1`} {
			_, _ = a.DB.Exec(ctx, q, tip)
		}
	})
	if _, err := a.DB.Exec(ctx, `INSERT INTO helper_tip_daily (day, tip_id, shown, ignored) VALUES (current_date - 1, $1, 250, 205)`, tip); err != nil {
		t.Fatal(err)
	}
	day := time.Now().Format("2006-01-02")
	report := func(outcome string) {
		owner.want(200, "", "POST", "/help/tips", map[string]any{"tip": tip, "outcome": outcome, "day": day})
	}
	report("shown")
	report("ok")
	if served(t, "merchant", tip) != true {
		t.Fatal("not yet")
	}
	report("shown")
	report("ignored")
	stat := func() map[string]any {
		for _, x := range list(admin.want(200, "", "GET", "/admin/helper/tips?days=7&side=merchant", nil), "items") {
			if x.(map[string]any)["id"] == tip {
				return x.(map[string]any)
			}
		}
		return nil
	}
	if s := stat(); s == nil || s["auto"] != true || s["paused"] != true || s["shown"].(float64) != 252 || s["ok"].(float64) != 1 || served(t, "merchant", tip) {
		t.Fatalf("paused by ZS47: %v", s)
	}
	// let go: counted from today, so the next one nobody hears does not pause it
	admin.want(200, "", "POST", "/admin/helper/tips/"+tip+"/resume", nil)
	report("shown")
	report("ignored")
	if s := stat(); s["paused"] == true || !served(t, "merchant", tip) {
		t.Fatalf("let go: %v", s)
	}
	admin.want(200, "", "POST", "/admin/helper/tips/"+tip+"/pause", nil)
	if s := stat(); s["paused"] != true || s["auto"] == true || s["paused_by"] == "" || served(t, "merchant", tip) {
		t.Fatalf("paused by hand: %v", s)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/helper/tips/t.m.nothing/pause", nil)
}

// catalogETag is a side's catalog as a browser gets it, and its ETag.
func catalogETag(t *testing.T, side string) (map[string]any, string) {
	t.Helper()
	c := newClient(t)
	out := c.want(200, "", "GET", "/help/catalog?side="+side, nil)
	_, h, _ := c.raw("/help/catalog?side=" + side)
	return out, h.Get("ETag")
}

func entryOf(cat map[string]any, id string) map[string]any {
	for _, e := range cat["entries"].([]any) {
		if e.(map[string]any)["id"] == id {
			return e.(map[string]any)
		}
	}
	return nil
}

// served: the tip is in its side's catalog.
func served(t *testing.T, side, tip string) bool {
	cat, _ := catalogETag(t, side)
	for _, x := range cat["tips"].([]any) {
		if x.(map[string]any)["id"] == tip {
			return true
		}
	}
	return false
}
