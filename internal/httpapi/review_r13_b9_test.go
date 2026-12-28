package httpapi_test

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.9), 第 9 批: the helper's
// requests, and the pages kept in memory.

// helperStub sets the stand-in model for a test, and clears what the test
// writes on the platform's pages by its mark.
func helperStub(t *testing.T, admin *client, mark string) {
	t.Helper()
	keepIntegrations(t)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": ""})
	t.Cleanup(func() {
		set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": ""})
		for _, q := range []string{`DELETE FROM helper_words WHERE word LIKE '%' || $1 || '%'`, `DELETE FROM helper_cards WHERE title->>'zh' LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_tips WHERE text->>'zh' LIKE '%' || $1 || '%'`, `DELETE FROM helper_holidays WHERE text->>'zh' LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_asks WHERE text_veiled LIKE '%' || $1 || '%'`} {
			if _, err := a.DB.Exec(context.Background(), q, mark); err != nil {
				t.Error(err)
			}
		}
		_, _ = a.DB.Exec(context.Background(), `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
	})
}

func one(t *testing.T, sql string, args ...any) (n int64) {
	t.Helper()
	if err := a.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// B57a-4: a card sent to support says it ended, to the one who sent it too,
// once its words are gone. B57a-8: a question asked before signing in goes
// with the card. B57a-10: the same words taken to a person twice are one card.
func TestR13B9QuestionsToAPerson(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	anon, admin, cust, other := newClient(t), adminClient(t), verifiedCustomer(t), verifiedCustomer(t)
	mark := fmt.Sprintf("qzb%d", 1000+rand.Intn(9000))
	helperStub(t, admin, mark)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cards := func(party string) int64 {
		return one(t, `SELECT count(*) FROM support_messages m JOIN support_threads t ON t.id = m.thread_id
			WHERE t.party = $1 AND m.kind = 'cards' AND m.body LIKE '%"helper"%'`, party)
	}
	mine := fmt.Sprintf("c_%d", custID)

	// asked as a visitor, then signed in, in the same browser
	dev := "dev-" + uniq("b9")
	ask := anon.want(200, "", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": mark + " 退款多久到账", "lang": "zh", "device": dev})["ask_id"]
	to := func(c *client, code int, device string) {
		t.Helper()
		c.want(code, map[int]string{404: "NOT_FOUND"}[code], "POST", "/customer/helper/support", map[string]any{"side": "customer", "ask_id": ask, "device": device})
	}
	to(cust, 404, "dev-of-somebody-else")
	to(cust, 404, "")
	to(cust, 200, dev)
	to(cust, 200, dev)
	to(other, 404, dev) // theirs by now
	if n := cards(mine); n != 1 {
		t.Fatalf("%d cards of the visitor's question", n)
	}

	// what is in the box, pressed twice
	box := map[string]any{"side": "customer", "q": mark + " 我的退款在哪", "lang": "zh", "page": "/me/orders"}
	ids := map[any]bool{}
	for range 3 {
		ids[cust.want(200, "", "POST", "/customer/helper/support", box)["ask_id"]] = true
	}
	if n := cards(mine); n != 2 || len(ids) != 1 {
		t.Fatalf("%d cards, %d questions", n, len(ids))
	}
	box["q"] = mark + " 我的券在哪"
	cust.want(200, "", "POST", "/customer/helper/support", box)
	if n := cards(mine); n != 3 {
		t.Fatalf("another question: %d cards", n)
	}

	// a store's, whose card its other staff see
	owner := login(t, f.owner)
	sid := owner.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": mark + " 顾客看不到我的店", "lang": "zh", "branch_id": f.branchID})["ask_id"]
	owner.want(200, "", "POST", "/help/support", map[string]any{"side": "merchant", "ask_id": sid, "branch_id": f.branchID})

	state := func(c *client, path string, id any) string {
		t.Helper()
		v := list(c.want(200, "", "POST", path, map[string]any{"cards": []map[string]any{{"k": "helper", "id": id}}}), "cards")[0].(map[string]any)
		// the platform still reads what the helper gave, not what was asked
		if v["state"] != "ok" && c != admin && (v["name"] != nil && v["name"] != "" || v["text"] != nil && v["text"] != "") {
			t.Fatalf("it says something: %v", v)
		}
		return v["state"].(string)
	}
	store := fmt.Sprintf("/merchant/branches/%d/support/cards", f.branchID)
	if s := state(cust, "/customer/chat-cards", ask); s != "ok" {
		t.Fatalf("the customer's now: %s", s)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE helper_asks SET created_at = now() - interval '31 days' WHERE id = ANY($1::bigint[])`, []int64{int64(ask.(float64)), int64(sid.(float64))}); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	for who, s := range map[string]string{"the customer": state(cust, "/customer/chat-cards", ask), "the platform": state(admin, "/admin/chat-cards", ask), "the store": state(owner, store, sid)} {
		if s != "ended" {
			t.Errorf("after 30 days, %s: %s", who, s)
		}
	}
}

// B57a-5: "这条别再说" stays, whatever another device of theirs tells later.
// B57a-18: a NUL in what they write is no fault of the server's.
func TestR13B9NeverIsNever(t *testing.T) {
	cust, admin := verifiedCustomer(t), adminClient(t)
	mark := fmt.Sprintf("qzn%d", 1000+rand.Intn(9000))
	helperStub(t, admin, mark)
	day := time.Now().Format("2006-01-02")
	tell := func(outcome string) map[string]any {
		t.Helper()
		return cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": "t.any.stuck", "outcome": outcome, "day": day})
	}
	tell("shown")
	tell("never")
	for _, o := range []string{"ignored", "ok", "clicked", "ignored"} {
		p := tell(o)
		if s := p["seen"].(map[string]any)["t.any.stuck"].(map[string]any); s["outcome"] != "never" || s["ignored"] != 0.0 || p["ignored_run"] != 0.0 {
			t.Fatalf("told %s after never: %v", o, p)
		}
	}
	out := cust.want(200, "", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": mark + "退款\x00在哪", "lang": "zh", "page": "/me\x00"})
	id := int64(out["ask_id"].(float64))
	cust.want(200, "", "POST", fmt.Sprintf("/customer/helper/asks/%d/result", id), map[string]any{"feedback": "down", "note": "不\x00对"})
	if n := one(t, `SELECT count(*) FROM helper_asks WHERE id=$1 AND text_veiled LIKE '%退款在哪' AND feedback_note='不对'`, id); n != 1 {
		t.Fatal("kept as written, without the NUL")
	}
	cust.want(422, "VALIDATION", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": "\x00 \x00", "lang": "zh"})
}

// b9Translator says what it was asked in brackets, and what the test tells it
// to for a language.
type b9Translator struct{ say map[string]string }

func (b9Translator) Name() string { return "b9" }

func (tr b9Translator) Translate(_ context.Context, _, target string, texts []string) ([]string, error) {
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = target + "[" + s + "]"
		if x, ok := tr.say[target]; ok {
			out[i] = x
		}
	}
	return out, nil
}

// B57b-1, B57b-2: a translation that is too long, or lost the {k}, is not
// kept, and what is kept can be saved again. B57b-8: the Chinese changed,
// what was translated from it is translated anew, and what somebody wrote
// stays.
func TestR13B9TranslationsOfThePlatforms(t *testing.T) {
	admin := adminClient(t)
	mark := fmt.Sprintf("qzt%d", 1000+rand.Intn(9000))
	helperStub(t, admin, mark)
	was := a.Translator
	t.Cleanup(func() { a.Translator = was })
	a.Translator = b9Translator{say: map[string]string{"fr": strings.Repeat("très long ", 50), "ru": strings.Repeat("я", 60)}}
	langs := func(v any) map[string]any { m, _ := v.(map[string]any); return m }

	in := map[string]any{"side": "customer", "kind": "answer", "title": map[string]any{"zh": "怎么" + mark, "ja": "手で書いた"},
		"say": map[string]any{"zh": "看这里。"}, "related": []string{"c.p.home"}}
	card := admin.want(200, "", "POST", "/admin/helper/cards", in)
	title, say := langs(card["title"]), langs(card["say"])
	if title["en"] != "en[怎么"+mark+"]" || title["ja"] != "手で書いた" || title["fr"] != nil || title["ru"] == nil || say["en"] != "en[看这里。]" || say["fr"] != nil {
		t.Fatalf("filled: %v %v", title, say)
	}
	path := fmt.Sprintf("/admin/helper/cards/%v", card["id"])
	put := func(title, say map[string]any) map[string]any {
		t.Helper()
		return admin.want(200, "", "PUT", path, map[string]any{"side": "customer", "kind": "answer", "title": title, "say": say, "related": []string{"c.p.home"}})
	}
	// saved as the form has it: the same
	card = put(title, say)
	if fmt.Sprint(card["title"]) != fmt.Sprint(title) {
		t.Fatalf("saved again: %v, was %v", card["title"], title)
	}
	// somebody writes the Thai, and changes the Chinese
	title = langs(card["title"])
	title["zh"], title["th"] = "怎么开"+mark, "เขียนเอง"
	card = put(title, langs(card["say"]))
	if now := langs(card["title"]); now["en"] != "en[怎么开"+mark+"]" || now["ja"] != "手で書いた" || now["th"] != "เขียนเอง" || now["vi"] != "vi[怎么开"+mark+"]" {
		t.Fatalf("the title after the Chinese changed: %v", now)
	}
	if now := langs(card["say"]); now["en"] != "en[看这里。]" {
		t.Fatalf("what it says did not change: %v", now)
	}
	// no service now: what says the old Chinese goes rather than stays
	a.Translator = nil
	title = langs(card["title"])
	title["zh"] = "怎么关" + mark
	if now := langs(put(title, langs(card["say"]))["title"]); now["en"] != nil || now["ja"] != "手で書いた" || now["th"] != "เขียนเอง" {
		t.Fatalf("without a service: %v", now)
	}

	// a tip's {k}
	a.Translator = b9Translator{say: map[string]string{"th": "กด { k }", "ar": "بدون"}}
	tip := map[string]any{"side": "merchant", "kind": "trick", "text": map[string]any{"zh": mark + "按 {k} 搜"}}
	got := admin.want(200, "", "POST", "/admin/helper/own-tips", tip)
	text := langs(got["text"])
	if text["en"] != "en["+mark+"按 {k} 搜]" || text["th"] != nil || text["ar"] != nil {
		t.Fatalf("the tip: %v", text)
	}
	tip["text"] = text
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/helper/own-tips/%v", got["id"]), tip)
	// a holiday's greeting
	hol := map[string]any{"days": []string{"06-12"}, "hat": "party", "text": map[string]any{"zh": mark + "快乐"}}
	h := admin.want(200, "", "POST", "/admin/helper/own-holidays", hol)
	text = langs(h["text"])
	text["zh"] = mark + "节日快乐"
	hol["text"] = text
	if now := langs(admin.want(200, "", "PUT", fmt.Sprintf("/admin/helper/own-holidays/%v", h["n"]), hol)["text"]); now["en"] != "en["+mark+"节日快乐]" {
		t.Fatalf("the greeting: %v", now)
	}
	admin.want(404, "NOT_FOUND", "PUT", "/admin/helper/own-holidays/999999999", hol)
}

// B57b-3: a tip paused by itself today and let go today counts from then on.
func TestR13B9LetGoTheSameDay(t *testing.T) {
	admin := adminClient(t)
	tips, _ := help.TipsOf("merchant")
	tip := tips[0].ID
	ctx := context.Background()
	clean := func() {
		for _, q := range []string{`DELETE FROM helper_tip_daily WHERE tip_id=$1`, `DELETE FROM helper_tip_counted WHERE tip_id=$1`, `DELETE FROM helper_tip_paused WHERE tip_id=$1`} {
			if _, err := a.DB.Exec(ctx, q, tip); err != nil {
				t.Error(err)
			}
		}
		_, _ = a.DB.Exec(ctx, `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
	}
	clean()
	t.Cleanup(clean)
	if _, err := a.DB.Exec(ctx, `INSERT INTO helper_tip_daily (day, tip_id, shown, ignored) VALUES (current_date, $1, 300, 270)`, tip); err != nil {
		t.Fatal(err)
	}
	day := time.Now().Format("2006-01-02")
	nobody := func() {
		t.Helper()
		c := login(t, newFixture(t).owner)
		for _, o := range []string{"shown", "ignored"} {
			c.want(200, "", "POST", "/help/tips", map[string]any{"tip": tip, "outcome": o, "day": day})
		}
	}
	nobody()
	if served(t, "merchant", tip) {
		t.Fatal("not paused by itself")
	}
	admin.want(200, "", "POST", "/admin/helper/tips/"+tip+"/resume", nil)
	nobody()
	if !served(t, "merchant", tip) {
		t.Fatal("paused again by the next one")
	}
	// it is paused again once it is as bad again from here
	if _, err := a.DB.Exec(ctx, `UPDATE helper_tip_daily SET shown = shown + 250, ignored = ignored + 240 WHERE tip_id=$1`, tip); err != nil {
		t.Fatal(err)
	}
	nobody()
	if served(t, "merchant", tip) {
		t.Fatal("not paused after another 250")
	}
}

// B57b-4: two press "跑一次" at once: one runs. B57b-9: what it cost is not
// among what people's questions cost. B57b-7: answered with the platform's
// own card that points to the entry, a question is right.
func TestR13B9Evaluation(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	mark := fmt.Sprintf("qze%d", 1000+rand.Intn(9000))
	helperStub(t, admin, mark)
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM helper_evals WHERE model='stub'`) })
	qs, err := help.Questions()
	if err != nil {
		t.Fatal(err)
	}
	// a question of the set that the platform answers with a card of its own
	var q help.Question
	for _, x := range qs {
		if x.Side == "merchant" && x.Lang == "zh" && len(x.Want) > 0 && !strings.Contains(x.Q, "退") {
			q = x
			break
		}
	}
	card := admin.want(200, "", "POST", "/admin/helper/cards", map[string]any{"side": "merchant", "kind": "answer", "title": map[string]string{"zh": q.Q, "en": mark},
		"say": map[string]string{"zh": "看这里。"}, "related": []string{q.Want[0]}, "words": map[string][]string{"zh": {q.Q}}})
	t.Cleanup(func() { admin.want(200, "", "DELETE", fmt.Sprintf("/admin/helper/cards/%v", card["id"]), nil) })
	v := one(t, `SELECT v FROM helper_platform WHERE id = 1`)
	spent := func() float64 {
		return admin.want(200, "", "GET", "/admin/helper/overview?days=1", nil)["periods"].([]any)[0].(map[string]any)["cost_usd"].(float64)
	}
	codes := make([]int, 4)
	admins := []*client{adminClient(t), adminClient(t), adminClient(t), adminClient(t)}
	var all sync.WaitGroup
	for i, c := range admins {
		all.Go(func() { codes[i], _ = c.do("POST", "/admin/helper/evals", nil) })
	}
	all.Wait()
	slices.Sort(codes)
	if fmt.Sprint(codes) != "[202 409 409 409]" {
		t.Fatalf("pressed four times at once: %v", codes)
	}
	run := list(admin.want(200, "", "GET", "/admin/helper/evals", nil), "runs")[0].(map[string]any)
	if int64(run["platform_v"].(float64)) != v {
		t.Fatalf("of version %v, the platform's is %d", run["platform_v"], v)
	}
	last := 0.0
	var e map[string]any
	for end := time.Now().Add(90 * time.Second); ; {
		e = admin.want(200, "", "GET", fmt.Sprintf("/admin/helper/evals/%v", run["id"]), nil)
		if e["done"].(float64) < last {
			t.Fatalf("it went back from %v to %v", last, e["done"])
		}
		last = e["done"].(float64)
		if e["status"] != "running" || time.Now().After(end) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if e["status"] != "done" {
		t.Fatalf("%v", e["error"])
	}
	for _, x := range list(e, "results") {
		r := x.(map[string]any)
		if r["q"] == q.Q && r["side"] == "merchant" {
			if top := r["top"].([]any); len(top) == 0 || top[0] != card["entry_id"] || r["right"] != true {
				t.Fatalf("answered with the platform's card: %v", r)
			}
		}
	}
	before := spent()
	if _, err := a.DB.Exec(ctx, `INSERT INTO ai_calls (feature, ref_kind, ref_id, model, source, status, cost_usd, started_at) VALUES ('helper', 'helper_eval', $1, 'r13b9', 'relay', 'ok', 3, now())`,
		int64(run["id"].(float64))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM ai_calls WHERE model='r13b9'`) })
	if now := spent(); now != before {
		t.Fatalf("an evaluation is in what people's questions cost: %v, was %v", now, before)
	}
}

// B57b-6: a question the platform's own card answered is not one not found.
// B57b-15: what an answer from a question not found points to at first can
// be saved.
func TestR13B9AnsweredByTheirOwnCard(t *testing.T) {
	admin, cust := adminClient(t), verifiedCustomer(t)
	mark := fmt.Sprintf("qzc%d", 1000+rand.Intn(9000))
	helperStub(t, admin, mark)
	card := admin.want(200, "", "POST", "/admin/helper/cards", map[string]any{"side": "customer", "kind": "answer", "title": map[string]string{"zh": mark + "能开发票吗", "en": "Invoice " + mark},
		"say": map[string]string{"zh": "请店家开。"}, "related": []string{"c.p.home"}, "words": map[string][]string{"zh": {mark + "发票"}}})
	eid := card["entry_id"]
	ask := func(q string) map[string]any {
		t.Helper()
		out := cust.want(200, "", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": q, "lang": "zh"})
		if es, _ := out["entries"].([]any); out["via"] != "model" || len(es) == 0 || es[0] != eid {
			t.Fatalf("answered: %v", out)
		}
		return out
	}
	find := func() map[string]any {
		t.Helper()
		for _, m := range list(admin.want(200, "", "GET", "/admin/helper/misses?days=1&side=customer&lang=zh", nil), "items") {
			if g := m.(map[string]any); strings.Contains(g["text"].(string), mark) {
				return g
			}
		}
		return nil
	}
	ask(mark + "发票怎么开")
	if g := find(); g != nil {
		t.Fatalf("not found, though its own card said it: %v", g)
	}
	// said to be wrong, it is
	out := ask(mark + "发票能开吗")
	cust.want(200, "", "POST", fmt.Sprintf("/customer/helper/asks/%v/result", out["ask_id"]), map[string]any{"feedback": "down"})
	g := find()
	if g == nil || g["gave"].([]any)[0].(map[string]any)["id"] != eid {
		t.Fatalf("voted down: %v", g)
	}
	var related []string
	for _, r := range g["related"].([]any) {
		related = append(related, r.(map[string]any)["id"].(string))
	}
	if !slices.Equal(related, []string{"c.p.home"}) {
		t.Fatalf("it points to %v", related)
	}
	admin.want(200, "", "POST", "/admin/helper/cards", map[string]any{"side": "customer", "kind": "answer", "title": map[string]string{"zh": mark + "发票找谁", "en": "Who " + mark},
		"say": map[string]string{"zh": "找店家。"}, "related": related, "asks": g["asks"]})
	if g := find(); g != nil {
		t.Fatalf("done with: %v", g)
	}
}

// B58-5: a change by a store's people is told to the other processes too, and
// one whose address names no store, an order's, clears the pages of the
// store's others. Where a rider is does not.
func TestR13B9KeptPagesOfTheStore(t *testing.T) {
	f := newFixture(t)
	desk, owner := login(t, f.cashier), login(t, f.owner)
	oneSrv, two := keepingServer(t), keepingServer(t)
	at(t, oneSrv)
	page := fmt.Sprintf("/merchant/branches/%d/customer-addresses", f.branchID)
	read := func(c *client) time.Time {
		t.Helper()
		st, h, b := c.raw(page)
		when, err := time.Parse(time.RFC3339, h.Get("X-Kept-At"))
		if st != http.StatusOK || err != nil {
			t.Fatalf("%d %v %s", st, err, b)
		}
		return when
	}
	newer := func(what string, c *client, than time.Time) time.Time {
		t.Helper()
		for i := 0; ; i++ {
			if now := read(c); now.After(than) {
				return now
			}
			if i == 60 {
				t.Fatalf("%s: still the page of before", what)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	order, _ := f.order(t, verifiedCustomer(t))
	at(t, two)
	was := read(owner)
	time.Sleep(1100 * time.Millisecond) // the header has whole seconds
	at(t, oneSrv)
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", order), nil)
	at(t, two)
	was = newer("an order accepted in the other process", owner, was)

	time.Sleep(1100 * time.Millisecond)
	at(t, oneSrv)
	desk.want(200, "", "POST", "/help/tips", map[string]any{"tip": "t.any.stuck", "outcome": "shown", "day": time.Now().Format("2006-01-02")})
	at(t, two)
	time.Sleep(300 * time.Millisecond)
	if now := read(owner); !now.Equal(was) {
		t.Fatal("a tip heard by one of them cleared the store's page")
	}
}
