package httpapi_test

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// TestHelperAdminSide: the platform's back office has a helper too (Q4,
// docs/HELPER_DESIGN.md 第四批下之二): its catalog, its switch, its
// questions (a platform admin's only); the questions people asked that the
// platform mended come out as lines of the test set; the model evaluation
// runs the test set once at a time, and keeps what came of each question.
func TestHelperAdminSide(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin, anon := adminClient(t), newClient(t)
	owner := login(t, f.owner)
	keepIntegrations(t)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": ""})
	mark := fmt.Sprintf("qza%d", 1000+rand.Intn(9000))
	t.Cleanup(func() {
		set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": "", "HELPER_ADMIN_ON": "", "HELPER_MODEL_ON": ""})
		for _, q := range []string{`DELETE FROM helper_words WHERE word LIKE '%' || $1 || '%'`, `DELETE FROM helper_cards WHERE title->>'zh' LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_asks WHERE text_veiled LIKE '%' || $1 || '%'`, `DELETE FROM helper_evals WHERE model = 'stub' OR model = $1`} {
			if _, err := a.DB.Exec(ctx, q, mark); err != nil {
				t.Error(err)
			}
		}
		// the next catalog reads what the platform added again
		_, _ = a.DB.Exec(ctx, `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
	})

	// its catalog: the pages of the side menu, by their names there
	anon.want(401, "UNAUTHENTICATED", "GET", "/help/catalog?side=admin", nil)
	owner.want(401, "UNAUTHENTICATED", "GET", "/help/catalog?side=admin", nil)
	cat := admin.want(200, "", "GET", "/help/catalog?side=admin", nil)
	if e := entryOf(cat, "a.p.rates"); e == nil || e["page"] != "/admin/rates" || cat["texts"].(map[string]any)["ad.fx.nav"].(map[string]any)["zh"] != "汇率" {
		t.Fatalf("the catalog: %v", e)
	}
	if cat["tip_limits"].(map[string]any)["on"] != false || len(list(cat, "tips")) != 0 {
		t.Fatalf("no tips on the platform's side: %v", cat["tip_limits"])
	}
	if anon.want(200, "", "GET", "/config", nil)["helper"].(map[string]any)["admin"] != true {
		t.Fatal("on by default")
	}
	set(map[string]string{"HELPER_ADMIN_ON": "false"})
	if anon.want(200, "", "GET", "/config", nil)["helper"].(map[string]any)["admin"] != false {
		t.Fatal("switched off")
	}
	set(map[string]string{"HELPER_ADMIN_ON": ""})

	// its settings and questions: a platform admin's
	admin.want(200, "", "PUT", "/help/me", map[string]any{"side": "left"})
	if admin.want(200, "", "GET", "/help/me", nil)["side"] != "left" {
		t.Fatal("the admin's own settings")
	}
	admin.want(200, "", "PUT", "/help/me", map[string]any{"side": ""})
	owner.want(422, "VALIDATION", "POST", "/help/ask", map[string]any{"side": "admin", "q": "汇率在哪改", "lang": "zh"})
	if out := admin.want(200, "", "POST", "/help/ask", map[string]any{"side": "admin", "q": mark + " 汇率在哪改", "lang": "zh", "page": "/admin/dashboard"}); out["via"] != "model" || out["entries"].([]any)[0] != "a.p.rates" {
		t.Fatalf("asked: %v", out)
	}
	miss := admin.want(200, "", "POST", "/help/ask", map[string]any{"side": "admin", "q": "stub-none " + mark + "外币兑换比例", "lang": "zh"})
	other := admin.want(200, "", "POST", "/help/ask", map[string]any{"side": "admin", "q": "stub-none " + mark + "谁动了平台设置", "lang": "zh"})
	ignored := admin.want(200, "", "POST", "/help/ask", map[string]any{"side": "admin", "q": "stub-none " + mark + "无关的一句", "lang": "zh"})
	if miss["kind"] != "none" {
		t.Fatalf("not found: %v", miss)
	}

	// mended, they are lines for the test set: with the entry the word went
	// to, or the entries of the answer; not one ignored, nor one already there
	word := admin.want(200, "", "POST", "/admin/helper/words", map[string]any{"side": "admin", "entry": "a.p.rates", "lang": "zh", "word": mark + "兑换比例", "asks": []any{miss["ask_id"]}})
	card := admin.want(200, "", "POST", "/admin/helper/cards", map[string]any{"side": "admin", "kind": "answer",
		"title": map[string]string{"zh": "谁改了" + mark, "en": "Who changed " + mark}, "say": map[string]string{"zh": "操作记录里能看到。"},
		"related": []string{"a.p.audit", "a.p.settings"}, "asks": []any{other["ask_id"]}})
	admin.want(200, "", "POST", "/admin/helper/misses/ignore", map[string]any{"asks": []any{ignored["ask_id"]}})
	got := map[string][]any{}
	for _, x := range list(admin.want(200, "", "GET", "/admin/helper/questions", nil), "questions") {
		q := x.(map[string]any)
		if s, _ := q["q"].(string); len(s) > 0 && q["side"] == "admin" {
			got[s] = q["want"].([]any)
			if q["from"] != "asked" || q["lang"] != "zh" || q["ask"] == nil {
				t.Fatalf("a line: %v", q)
			}
		}
	}
	if w := got["stub-none "+mark+"外币兑换比例"]; len(w) != 1 || w[0] != "a.p.rates" {
		t.Fatalf("the word's: %v", got)
	}
	if w := got["stub-none "+mark+"谁动了平台设置"]; len(w) != 2 || w[0] != "a.p.audit" {
		t.Fatalf("the answer's: %v", got)
	}
	if _, ok := got["stub-none "+mark+"无关的一句"]; ok {
		t.Fatal("ignored")
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/helper/questions", nil)
	// what the platform added on its own side is in its catalog, and goes again
	cat = admin.want(200, "", "GET", "/help/catalog?side=admin", nil)
	if entryOf(cat, card["entry_id"].(string)) == nil {
		t.Fatalf("the answer in the catalog: %v", card["entry_id"])
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/helper/words/%v", word["id"]), nil)
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/helper/cards/%v", card["id"]), nil)
	if len(list(admin.want(200, "", "GET", "/admin/helper/added?side=admin", nil), "words")) != 0 {
		t.Fatal("gone again")
	}

	// the evaluation: one at a time, none without a model
	qs, err := help.Questions()
	if err != nil {
		t.Fatal(err)
	}
	page := admin.want(200, "", "GET", "/admin/helper/evals", nil)
	if page["model"] != "stub" || int(page["questions"].(float64)) != len(qs) || page["real"].(float64) < 2 {
		t.Fatalf("the page: %v", page)
	}
	set(map[string]string{"HELPER_MODEL_ON": "false"})
	admin.want(422, "HELPER_NO_MODEL", "POST", "/admin/helper/evals", nil)
	set(map[string]string{"HELPER_MODEL_ON": ""})
	var busy int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO helper_evals (model) VALUES ($1) RETURNING id`, mark).Scan(&busy); err != nil {
		t.Fatal(err)
	}
	admin.want(409, "HELPER_EVAL_RUNNING", "POST", "/admin/helper/evals", nil)
	// one cut off by a restart is let go after two hours
	if _, err := a.DB.Exec(ctx, `UPDATE helper_evals SET created_at = now() - interval '3 hours' WHERE id = $1`, busy); err != nil {
		t.Fatal(err)
	}
	run := admin.want(202, "", "POST", "/admin/helper/evals", nil)
	if run["status"] != "running" || int(run["n"].(float64)) != len(qs) || run["model"] != "stub" || run["catalog"] == "" {
		t.Fatalf("started: %v", run)
	}
	var e map[string]any
	for end := time.Now().Add(90 * time.Second); ; {
		e = admin.want(200, "", "GET", fmt.Sprintf("/admin/helper/evals/%v", run["id"]), nil)
		if e["status"] != "running" || time.Now().After(end) {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	n := int(e["n"].(float64))
	count := func(k string) int { return int(e[k].(float64)) }
	if e["status"] != "done" || count("done") != n || len(list(e, "results")) != n ||
		count("right")+count("choose")+count("none")+count("wrong")+count("failed") != n || count("top3") < count("top1") || count("in_cands") < count("top3") || count("top3") < n/2 {
		t.Fatalf("done: %v", map[string]any{"status": e["status"], "done": e["done"], "top1": e["top1"], "top3": e["top3"], "in": e["in_cands"], "right": e["right"], "wrong": e["wrong"], "error": e["error"]})
	}
	// the stub takes the first candidate (the first two for money back): right
	// where the server's first is
	if count("right") > count("top1") || count("right")+count("choose") < count("top1") || count("calls") == 0 {
		t.Fatalf("the model's: right %d top1 %d calls %d", count("right"), count("top1"), count("calls"))
	}
	t.Logf("the server's search and the stub: first %d, first three %d, candidates %d; right %d, choices %d, none %d, wrong %d, failed %d of %d",
		count("top1"), count("top3"), count("in_cands"), count("right"), count("choose"), count("none"), count("wrong"), count("failed"), n)
	r0 := list(e, "results")[0].(map[string]any)
	if r0["n"].(float64) != 1 || r0["q"] != qs[0].Q || r0["side"] != qs[0].Side || r0["kind"] == "" {
		t.Fatalf("a question's: %v", r0)
	}
	var was string
	if err := a.DB.QueryRow(ctx, `SELECT status FROM helper_evals WHERE id = $1`, busy).Scan(&was); err != nil || was != "failed" {
		t.Fatalf("cut off: %q %v", was, err)
	}
	if runs := list(admin.want(200, "", "GET", "/admin/helper/evals", nil), "runs"); runs[0].(map[string]any)["id"] != run["id"] || runs[0].(map[string]any)["results"] != nil {
		t.Fatalf("the runs: %v", runs[0])
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/helper/evals/999999999", nil)
}
