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
	report := func(who *client, outcome string) {
		who.want(200, "", "POST", "/help/tips", map[string]any{"tip": tip, "outcome": outcome, "day": day})
	}
	report(owner, "shown")
	report(owner, "ok")
	// a person counts once a day, whatever they send (review bea0966 B57a-2)
	for range 5 {
		report(owner, "shown")
		report(owner, "ignored")
	}
	if served(t, "merchant", tip) != true {
		t.Fatal("not yet")
	}
	second, third := login(t, newFixture(t).owner), login(t, newFixture(t).owner)
	report(second, "shown")
	report(second, "ignored")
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
	report(third, "shown")
	report(third, "ignored")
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

// TestHelperOwnTips: the platform's own tips and its holiday calendar
// (§12.9, 第四批下). A tip is picked from what is there (a page, the side's
// conditions, an entry with a page) and says at most 40 characters in
// Chinese; it is served with what it says, counted and paused like the
// files', and gone with its numbers. The files' holidays are turned off or
// given other countries; the platform's own come with their greeting.
func TestHelperOwnTips(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	owner := login(t, f.owner)
	mark := fmt.Sprintf("qzt%d", 1000+rand.Intn(9000))
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM helper_tips WHERE text->>'zh' LIKE '%' || $1 || '%'`, `DELETE FROM helper_holidays WHERE text->>'zh' LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_holiday_set WHERE holiday_id IN ('h.spring', 'h.diwali') AND $1 <> ''`} {
			if _, err := a.DB.Exec(ctx, q, mark); err != nil {
				t.Error(err)
			}
		}
		// the next ask reads it again
		_, _ = a.DB.Exec(ctx, `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
	})
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/own-tips?side=merchant", nil)

	form := admin.want(200, "", "GET", "/admin/helper/own-tips?side=merchant", nil)
	if !slices.ContainsFunc(list(form, "pages"), func(x any) bool { return x.(map[string]any)["page"] == "/merchant/menu" }) ||
		!slices.Contains(list(form, "conds"), any("used:menu_import")) || slices.Contains(list(form, "conds"), any("todo:guide")) ||
		!slices.ContainsFunc(list(form, "entries"), func(x any) bool { return x.(map[string]any)["id"] == "m.h.import_photo" }) || len(list(form, "kinds")) == 0 {
		t.Fatalf("what a tip can pick: %v", form)
	}
	good := func() map[string]any {
		return map[string]any{"side": "merchant", "kind": "trick", "page": "/merchant/menu", "unless": []string{"used:menu_import"},
			"text": map[string]string{"zh": mark + "：价目表拍一张照片就能建好商品", "en": mark + ": snap a price list to add items"}, "go": "m.h.import_photo"}
	}
	bad := func(k string, v any) {
		t.Helper()
		in := good()
		in[k] = v
		admin.want(422, "VALIDATION", "POST", "/admin/helper/own-tips", in)
	}
	bad("side", "admin")
	bad("kind", "todo")
	bad("page", "/merchant/nowhere")
	bad("unless", []string{"todo:guide"})
	bad("if", []string{"has:orders"})
	bad("text", map[string]string{"en": "no Chinese"})
	bad("text", map[string]string{"zh": mark + "这一句话写得实在是太长了已经超过了四十个字的上限所以不能保存下来的吧"})
	bad("text", map[string]string{"zh": mark + "还有{n}步"})
	bad("go", "m.f.no_perm")
	bad("go", "m.pf.1")
	bad("kinds", []string{"rich"})
	bad("from", "25/12")
	in := good()
	in["kind"] = "news"
	admin.want(422, "VALIDATION", "POST", "/admin/helper/own-tips", in)
	in["from"], in["until"] = "2027-01-02", "2027-01-01"
	admin.want(422, "VALIDATION", "POST", "/admin/helper/own-tips", in)

	// written: served with what it says
	tip := admin.want(200, "", "POST", "/admin/helper/own-tips", good())
	id := tip["tip_id"].(string)
	if s, n := help.PlatformTipN(id); s != "merchant" || n == 0 || tip["go_title"] == "" || tip["by"] == "" {
		t.Fatalf("written: %v", tip)
	}
	cat, _ := catalogETag(t, "merchant")
	var got map[string]any
	for _, x := range cat["tips"].([]any) {
		if x.(map[string]any)["id"] == id {
			got = x.(map[string]any)
		}
	}
	key := got["text"].(string)
	if got == nil || got["page"] != "/merchant/menu" || got["go"] != "m.h.import_photo" || cat["texts"].(map[string]any)[key].(map[string]any)["en"] != mark+": snap a price list to add items" {
		t.Fatalf("served: %v", got)
	}
	// changed into news for the stores that sell services, until a day
	ch := good()
	ch["kind"], ch["from"], ch["until"], ch["kinds"], ch["side"] = "news", "2026-12-25", "2027-02-01", []string{"services"}, "customer"
	ch2 := admin.want(200, "", "PUT", "/admin/helper/own-tips/"+fmt.Sprint(tip["id"]), ch)
	if ch2["side"] != "merchant" || ch2["kind"] != "news" || ch2["until"] != "2027-02-01" {
		t.Fatalf("changed, the side stays: %v", ch2)
	}
	cat, _ = catalogETag(t, "merchant")
	for _, x := range cat["tips"].([]any) {
		if x.(map[string]any)["id"] == id {
			got = x.(map[string]any)
		}
	}
	if got["until"] != "2027-02-01" || got["for"].(map[string]any)["kinds"].([]any)[0] != "services" {
		t.Fatalf("served changed: %v", got)
	}
	// counted like the files': a report of it is taken, the tab has it
	day := time.Now().Format("2006-01-02")
	owner.want(200, "", "POST", "/help/tips", map[string]any{"tip": id, "outcome": "shown", "day": day})
	owner.want(200, "", "POST", "/help/tips", map[string]any{"tip": id, "outcome": "clicked", "day": day})
	owner.want(422, "VALIDATION", "POST", "/help/tips", map[string]any{"tip": "t.m.pf.999999", "outcome": "shown", "day": day})
	var st map[string]any
	for _, x := range list(admin.want(200, "", "GET", "/admin/helper/tips?days=1&side=merchant", nil), "items") {
		if x.(map[string]any)["id"] == id {
			st = x.(map[string]any)
		}
	}
	if st == nil || st["own"] != true || st["shown"].(float64) != 1 || st["clicked"].(float64) != 1 || st["text"] != mark+"：价目表拍一张照片就能建好商品" {
		t.Fatalf("counted: %v", st)
	}
	admin.want(200, "", "POST", "/admin/helper/tips/"+id+"/pause", nil)
	if served(t, "merchant", id) {
		t.Fatal("paused")
	}
	// gone, with its numbers
	admin.want(200, "", "DELETE", "/admin/helper/own-tips/"+fmt.Sprint(tip["id"]), nil)
	admin.want(404, "NOT_FOUND", "DELETE", "/admin/helper/own-tips/"+fmt.Sprint(tip["id"]), nil)
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM helper_tip_daily WHERE tip_id = $1) + (SELECT count(*) FROM helper_tip_paused WHERE tip_id = $1)`, id).Scan(&left); err != nil || left != 0 {
		t.Fatalf("its numbers: %d %v", left, err)
	}

	// the calendar
	hols := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, x := range list(admin.want(200, "", "GET", "/admin/helper/holidays", nil), "holidays") {
			out[x.(map[string]any)["id"].(string)] = x.(map[string]any)
		}
		return out
	}
	h := hols()
	if h["h.eid"] == nil || !slices.Contains(h["h.eid"]["countries"].([]any), any("MY")) || h["h.christmas"]["text"].(map[string]any)["zh"] == "" || h["h.spring"]["next"] == "" {
		t.Fatalf("the files' holidays: %v", h["h.eid"])
	}
	admin.want(200, "", "PUT", "/admin/helper/holidays/h.spring", map[string]any{"countries": []string{"ph", "MY"}})
	admin.want(200, "", "PUT", "/admin/helper/holidays/h.diwali", map[string]any{"off": true})
	admin.want(422, "VALIDATION", "PUT", "/admin/helper/holidays/h.spring", map[string]any{"countries": []string{"PHL"}})
	admin.want(404, "NOT_FOUND", "PUT", "/admin/helper/holidays/h.nothing", map[string]any{"off": true})
	if h = hols(); h["h.spring"]["set"] != true || fmt.Sprint(h["h.spring"]["countries"]) != "[MY PH]" || h["h.diwali"]["off"] != true {
		t.Fatalf("set: %v %v", h["h.spring"], h["h.diwali"])
	}
	bh := func(in map[string]any) {
		t.Helper()
		admin.want(422, "VALIDATION", "POST", "/admin/helper/own-holidays", in)
	}
	bh(map[string]any{"days": []string{"13-01"}, "hat": "party", "text": map[string]string{"zh": mark}})
	bh(map[string]any{"days": []string{"06-12"}, "hat": "crown", "text": map[string]string{"zh": mark}})
	bh(map[string]any{"days": []string{"06-12"}, "hat": "party", "text": map[string]string{"en": mark}})
	bh(map[string]any{"days": []string{}, "hat": "party", "text": map[string]string{"zh": mark}})
	own := admin.want(200, "", "POST", "/admin/helper/own-holidays", map[string]any{"days": []string{"06-12", " "}, "hat": "party",
		"text": map[string]string{"zh": mark + "独立日快乐！", "en": "Happy Independence Day!"}, "countries": []string{"ph"}})
	oid := own["id"].(string)
	if own["own"] != true || fmt.Sprint(own["days"]) != "[06-12]" || fmt.Sprint(own["countries"]) != "[PH]" || own["next"] == "" {
		t.Fatalf("own: %v", own)
	}
	cat, _ = catalogETag(t, "customer")
	var spring, mine map[string]any
	for _, x := range cat["holidays"].([]any) {
		switch x.(map[string]any)["id"] {
		case "h.spring":
			spring = x.(map[string]any)
		case oid:
			mine = x.(map[string]any)
		case "h.diwali":
			t.Fatal("diwali is off")
		}
	}
	if spring == nil || fmt.Sprint(spring["countries"]) != "[MY PH]" || mine == nil || cat["texts"].(map[string]any)[mine["text"].(string)].(map[string]any)["zh"] != mark+"独立日快乐！" {
		t.Fatalf("served calendar: %v %v", spring, mine)
	}
	admin.want(200, "", "PUT", "/admin/helper/own-holidays/"+fmt.Sprint(own["n"]), map[string]any{"days": []string{"2027-06-12"}, "hat": "santa", "text": map[string]string{"zh": mark + "独立日快乐！"}})
	// back to the file's, and the own one gone
	admin.want(200, "", "PUT", "/admin/helper/holidays/h.spring", map[string]any{})
	admin.want(200, "", "PUT", "/admin/helper/holidays/h.diwali", map[string]any{})
	admin.want(200, "", "DELETE", "/admin/helper/own-holidays/"+fmt.Sprint(own["n"]), nil)
	admin.want(404, "NOT_FOUND", "DELETE", "/admin/helper/own-holidays/"+fmt.Sprint(own["n"]), nil)
	if h = hols(); h["h.spring"]["set"] == true || h["h.diwali"]["off"] == true || h[oid] != nil {
		t.Fatalf("back: %v", h["h.spring"])
	}
}
