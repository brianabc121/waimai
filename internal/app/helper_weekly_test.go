package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/help"
)

// The tips the helper writes, the weekly check and the list for the people
// who write the code (docs/HELPER_GROW_DESIGN.md ZS61, ZS78, ZS79, ZS64,
// 第三批下). The tests make their own merchants, staff and questions, and
// take away what they leave (docs/CI_GUIDE.md).

// forgetGrow: what an earlier run left of the tips the helper wrote, the
// weekly checks and the list, before and after.
func (f *learnFix) forgetGrow(mark string) {
	f.t.Helper()
	forget := func() error {
		for _, q := range []string{`DELETE FROM helper_asks WHERE text_veiled = $1`, `DELETE FROM helper_walks WHERE page = '/merchant/' || $1`,
			`DELETE FROM helper_tip_daily WHERE tip_id LIKE 't.%auto.%' AND $1 <> ''`, `DELETE FROM helper_tip_paused WHERE tip_id LIKE 't.%auto.%' AND $1 <> ''`,
			`DELETE FROM helper_tip_counted WHERE tip_id LIKE 't.%auto.%' AND $1 <> ''`, `DELETE FROM helper_learned WHERE kind = 'tip' AND $1 <> ''`,
			`DELETE FROM helper_learn_runs WHERE kind = 'weekly' AND $1 <> ''`, `DELETE FROM helper_fixes WHERE $1 <> ''`,
			`DELETE FROM helper_wishes WHERE phrase LIKE '%' || $1 || '%'`, `DELETE FROM helper_tests WHERE q LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_evals WHERE auto AND $1 <> ''`,
			`UPDATE helper_platform SET v = v + 1 WHERE id = 1 AND $1 <> ''`} {
			if _, err := f.a.DB.Exec(context.Background(), q, mark); err != nil {
				return err
			}
		}
		return nil
	}
	noErr(f.t, forget())
	f.t.Cleanup(func() { _ = forget() })
}

// answered: so many staff (two to a merchant) asked on a page, and the
// model's first card was the entry.
func (f *learnFix) answered(entry, page, mark string, n int) {
	f.t.Helper()
	var m int64
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			m = 0
		}
		u, mm := f.staff(false, m)
		m = mm
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, entries, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', $3, $4, 'model', 'answer', $5, $6)`, u, m, page, mark, []string{entry}, uniq("net"))
		noErr(f.t, err)
	}
}

func (f *learnFix) tipOf(entry string) (id int64, status, why, page string) {
	f.t.Helper()
	err := f.a.DB.QueryRow(f.ctx, `SELECT id, status, why, phrase FROM helper_learned WHERE kind = 'tip' AND side = 'merchant' AND thing = $1 ORDER BY id DESC LIMIT 1`, entry).
		Scan(&id, &status, &why, &page)
	if err != nil && !strings.Contains(err.Error(), "no rows") {
		f.t.Fatal(err)
	}
	return
}

func (f *learnFix) catalog() string {
	f.t.Helper()
	b, _, err := f.a.HelperCatalog(f.ctx, "merchant", "")
	noErr(f.t, err)
	return string(b)
}

// TestHelperAutoTip: seven staff of four merchants had to ask where
// 补打一张小票 is, six of them on the messages (the order list has a tip of
// the files that says it): a tip is written for the messages, in the
// catalog's own words, and said there; nobody hears it,
// ZS47 pauses it, and it is taken back; an entry asked for on many pages
// gets none (ZS61).
func TestHelperAutoTip(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	_, err := f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_LEARN_REVIEW": ""})
	noErr(t, err)
	const print, menu = "m.h.order_print", "m.h.photo"
	for _, e := range []string{print, menu} {
		if x := help.EntryOf("merchant", e); x == nil || x.Page == "" {
			t.Fatalf("the catalog lost %s, or its page", e)
		}
	}
	mark := uniq("自动提示")
	f.forgetGrow(mark)
	// 6 of 7 on the messages (6 > 7 × 0.5), one on the menu
	f.answered(print, "/merchant/messages", mark, 6)
	f.answered(print, "/merchant/menu", mark, 1)
	// the photos: 3 on the menu, 3 on the items, 1 elsewhere: no page has
	// more than half (3 of 7)
	f.answered(menu, "/merchant/menu", mark, 3)
	f.answered(menu, "/merchant/items", mark, 3)
	f.answered(menu, "/merchant/messages", mark, 1)

	r := f.run()
	if r.Counts["tip"] < 1 {
		t.Fatalf("no tip was written: %v %v", r.Counts, r.Held)
	}
	id, st, why, page := f.tipOf(print)
	if st != "watch" || why != "" || page != "/merchant/messages" {
		t.Fatalf("the tip: %q %q %q", st, why, page)
	}
	if id2, _, _, _ := f.tipOf(menu); id2 != 0 {
		t.Error("a tip for an entry asked for on many pages")
	}
	tip := help.AutoTipID("merchant", id)
	// 找「补打一张小票」？在 订单列表 › 全部订单。: the catalog's title and place
	const say = "找「补打一张小票」？在 订单列表 › 全部订单。"
	if cat := f.catalog(); !strings.Contains(cat, `"`+tip+`"`) || !strings.Contains(cat, say) {
		t.Fatalf("the catalog does not serve %s", tip)
	}
	l, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if l.Tip != say || l.TipID != tip {
		t.Errorf("the tip as the platform reads it: %q %q", l.Tip, l.TipID)
	}
	// one tip a page: another night writes no second one
	r = f.run()
	var n int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_learned WHERE kind = 'tip' AND side = 'merchant' AND phrase = '/merchant/messages'`).Scan(&n))
	if n != 1 || r.Counts["tip"] != 0 {
		t.Errorf("tips on the page: %d, written %d", n, r.Counts["tip"])
	}

	// staff hear it: it is the platform's tip like any other
	u, _ := f.staff(false, 0)
	_, err = f.a.HelperTipSeen(f.ctx, "staff", u, app.TipSeenIn{Tip: tip, Outcome: "shown", Day: time.Now().UTC().Format(time.DateOnly)})
	noErr(t, err)
	tips, err := f.a.HelperTips(f.ctx, 7, "merchant")
	noErr(t, err)
	i := slices.IndexFunc(tips, func(x app.HelperTipStats) bool { return x.ID == tip })
	if i < 0 || tips[i].Learned != id || tips[i].Shown != 1 {
		t.Fatalf("the tips tab: %+v", tips)
	}

	// nobody hears it (ZS47 paused it): taken back, cooled; the catalog has it no more
	_, err = f.a.DB.Exec(f.ctx, `INSERT INTO helper_tip_paused (tip_id, auto, shown, ignored) VALUES ($1, true, 201, 190)`, tip)
	noErr(t, err)
	r = f.run()
	if _, st, why, _ := f.tipOf(print); st != "withdrawn" || why != "tip_paused" {
		t.Fatalf("a tip nobody heard: %q %q", st, why)
	}
	if strings.Contains(f.catalog(), say) {
		t.Error("the catalog still says a tip taken back")
	}
	// 30 days cool: the next night does not write it again
	f.run()
	if _, st, _, _ := f.tipOf(print); st != "withdrawn" {
		t.Errorf("a tip taken back came again at once: %q", st)
	}
}

// TestHelperAutoTipDone: a tip in use 30 days whose entry is no longer asked
// for on its page is put away, not as a bad one: it may come again (ZS61).
func TestHelperAutoTipDone(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	_, err := f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_LEARN_REVIEW": ""})
	noErr(t, err)
	const print = "m.h.order_print"
	mark := uniq("提示用完")
	f.forgetGrow(mark)
	f.answered(print, "/merchant/messages", mark, 5)
	f.run()
	id, st, _, _ := f.tipOf(print)
	if st != "watch" {
		t.Fatalf("the tip: %q", st)
	}
	// 31 days in use, and the people who asked asked 31 days ago
	_, err = f.a.DB.Exec(f.ctx, `UPDATE helper_learned SET status = 'live', live_at = now() - interval '31 days' WHERE id = $1`, id)
	noErr(t, err)
	_, err = f.a.DB.Exec(f.ctx, `UPDATE helper_asks SET created_at = now() - interval '31 days' WHERE text_veiled = $1`, mark)
	noErr(t, err)
	r := f.run()
	var cool *string
	_, st, why, _ := f.tipOf(print)
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT cool_until::text FROM helper_learned WHERE id = $1`, id).Scan(&cool))
	if st != "withdrawn" || why != "tip_done" || cool != nil || r.Counts["faded"] != 1 {
		t.Fatalf("a tip no longer wanted: %q %q %v %v", st, why, cool, r.Counts)
	}
	// asked for again: the same tip, learned again, counted afresh
	f.answered(print, "/merchant/messages", mark, 5)
	f.run()
	if id2, st, _, _ := f.tipOf(print); id2 != id || st != "watch" {
		t.Errorf("the tip asked for again: %d %q", id2, st)
	}
}

// lose: an order learned for a test sentence that puts three other entries
// before the one it wants (its first three of the server's search), so
// the search no longer finds it among the first three.
func (f *learnFix) lose(q help.Question, others []string) int64 {
	f.t.Helper()
	var id int64
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_learned (side, lang, kind, phrase, entries, status, live_at, watch_until)
		VALUES ($1, $2, 'order', $3, $4, 'watch', now(), now() + interval '14 days') RETURNING id`, q.Side, q.Lang, q.Q, append(slices.Clone(others), q.Want[0])).Scan(&id))
	f.t.Cleanup(func() { _, _ = f.a.DB.Exec(context.Background(), `DELETE FROM helper_learned WHERE id = $1`, id) })
	_, err := f.a.DB.Exec(f.ctx, `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
	noErr(f.t, err)
	return id
}

// TestHelperWeekly: the first Monday is only counted; a week later five
// sentences found a week ago are not, each lost by an order learned since:
// the learning stops (先停一停), the night only watches, the 成长 tab says so
// in red with the sentences and what lost them; 看过了，继续学 and the night
// learns again, and a check again that week does not stop it (ZS78, ZS79).
func TestHelperWeekly(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	_, err := f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_LEARN_REVIEW": "", "HELPER_MODEL_ON": "false"})
	noErr(t, err)
	t.Cleanup(func() { _, _ = f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_MODEL_ON": ""}) })
	mark := uniq("体检")
	f.forgetGrow(mark)

	w, err := f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	qs, err := help.Questions()
	noErr(t, err)
	if w.Frozen || w.Check.Before != nil || len(w.Check.Worse) != 0 || w.Check.Search.N < len(qs) || w.Check.Search.Top3 == 0 || w.Check.ModelWhy != "no_model" || w.Check.Hit != nil {
		t.Fatalf("the first check: %+v", w)
	}
	// it was a week ago
	_, err = f.a.DB.Exec(f.ctx, `UPDATE helper_learn_runs SET day = day - 7, started_at = now() - interval '1 minute' WHERE id = $1`, w.ID)
	noErr(t, err)

	// five sentences of the code's set, the one entry they want among the
	// search's first three, said by no other sentence
	var lost []help.Question
	var culprits []int64
	for _, q := range qs {
		if len(lost) == 5 {
			break
		}
		if q.Side != "merchant" || len(q.Want) != 1 || slices.ContainsFunc(qs, func(o help.Question) bool {
			return o.Q != q.Q && strings.Contains(" "+help.Plain(o.Q)+" ", help.Plain(q.Q))
		}) {
			continue
		}
		at, others := -1, []string{}
		for i, x := range help.FindIn(nil, q.Side, q.Q, q.Lang, "", 20) {
			if x.E.ID == q.Want[0] {
				at = i
			} else if len(others) < 3 {
				others = append(others, x.E.ID)
			}
		}
		if at < 0 || at > 2 || len(others) < 3 {
			continue
		}
		lost = append(lost, q)
		culprits = append(culprits, f.lose(q, others))
	}
	if len(lost) < 5 {
		t.Fatalf("only %d sentences to lose", len(lost))
	}

	w, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	// 5 of 330 and more are 1.5 points: only the five lost stop it
	if !w.Frozen || w.ResumedAt != nil || !slices.Equal(w.Check.Worse, []string{"lost"}) || w.Check.LostN != 5 || len(w.Check.Lost) != 5 || w.Check.Before == nil {
		t.Fatalf("the second check: %+v", w.Check)
	}
	for _, l := range w.Check.Lost {
		i := slices.IndexFunc(lost, func(q help.Question) bool { return q.Q == l.Q })
		if i < 0 || len(l.Culprits) != 1 || l.Culprits[0].ID != culprits[i] || l.Culprits[0].Kind != "order" || slices.ContainsFunc(l.Top, func(e app.HelperEntryRef) bool { return e.ID == lost[i].Want[0] }) {
			t.Errorf("a sentence lost: %+v", l)
		}
	}
	g, err := f.a.HelperGrowOf(f.ctx, "merchant")
	noErr(t, err)
	if !g.Frozen || g.Weekly == nil || g.Weekly.ID != w.ID {
		t.Errorf("the 成长 tab: frozen %v, %+v", g.Frozen, g.Weekly)
	}

	// the night while it stops: a word three people taught is not learned
	word := f.learnWord("纸碗钱")
	q := word + "在哪改"
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		f.taught(u, m, q, "m.h.fees", "yes", "")
	}
	r := f.run()
	if r.Counts["frozen"] != 1 {
		t.Fatalf("the night did not stop: %v", r.Counts)
	}
	if _, st, _, _, _ := f.learned("word", help.PhraseOf(q, nil)); st != "" {
		t.Fatalf("learned while stopped: %q", st)
	}

	// 看过了，继续学 (the model checks what is learned again; the checks
	// below keep from starting an evaluation of their own)
	noErr(t, f.a.HelperLearnResume(f.ctx, admin.ID))
	_, err = f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_MODEL_ON": ""})
	noErr(t, err)
	r = f.run()
	_, err = f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_MODEL_ON": "false"})
	noErr(t, err)
	if r.Counts["frozen"] != 0 {
		t.Fatalf("the night still stops: %v", r.Counts)
	}
	if _, st, why, _, _ := f.learned("word", help.PhraseOf(q, nil)); st != "watch" {
		t.Errorf("the word after 继续学: %q %q", st, why)
	}
	// checked again the same week, as bad: the platform said to go on
	w, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	if !w.Frozen || w.ResumedAt == nil || w.ResumedBy == "" {
		t.Errorf("checked again: frozen %v, resumed %v by %q", w.Frozen, w.ResumedAt, w.ResumedBy)
	}
	if g, err := f.a.HelperGrowOf(f.ctx, "merchant"); err != nil || g.Frozen {
		t.Errorf("the 成长 tab after 继续学: %v %v", g, err)
	}
}

// TestHelperWeeklyModel: the model's evaluation of the week, once done, is
// compared with the one of the week before (ZS78): by hand, 90 of 100 right
// or among the choices a week ago and 85 now is 5 points fewer (≥ 2), 5
// wrong and 8 is 3 points more (≥ 2), and 6 right a week ago are not now
// (≥ 5): all three, and the learning stops.
func TestHelperWeeklyModel(t *testing.T) {
	f := newLearnFix(t)
	mark := uniq("模型体检")
	f.forgetGrow(mark)
	results := func(right bool) []byte {
		var rs []map[string]any
		for i := 0; i < 6; i++ {
			rs = append(rs, map[string]any{"n": i + 1, "side": "merchant", "lang": "zh", "q": mark + string(rune('a'+i)), "want": []string{"m.h.fees"}, "right": right})
		}
		b, _ := json.Marshal(rs)
		return b
	}
	eval := func(right, choose, wrong int, rs []byte) int64 {
		var id int64
		noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_evals (status, model, n, done, right_n, choose_n, none_n, wrong_n, results, auto, finished_at)
			VALUES ('done', 'stub', 100, 100, $1, $2, $3, $4, $5, true, now()) RETURNING id`, right, choose, 100-right-choose-wrong, wrong, rs).Scan(&id))
		return id
	}
	was := eval(80, 10, 5, results(true))
	now := eval(75, 10, 8, results(false))
	_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_learn_runs (kind, day, ended_at, checks, eval_id) VALUES ('weekly', current_date - 7, now(), '{"worse": []}', $1)`, was)
	noErr(t, err)
	var run int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_learn_runs (kind, day, ended_at, checks, eval_id) VALUES ('weekly', current_date, now(), '{"worse": []}', $1) RETURNING id`, now).Scan(&run))
	noErr(t, f.a.HelperEvalWeeklyNow(f.ctx, now))
	var frozen bool
	var b []byte
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT frozen, checks FROM helper_learn_runs WHERE id = $1`, run).Scan(&frozen, &b))
	var ch app.HelperWeekCheck
	noErr(t, json.Unmarshal(b, &ch))
	if !frozen || !slices.Equal(ch.Worse, []string{"model_right", "model_wrong", "model_lost"}) || ch.Model == nil || ch.Model.Lost != 6 || ch.ModelBefore == nil || ch.ModelBefore.EvalID != was {
		t.Fatalf("the model's week: frozen %v, %s", frozen, b)
	}
}

// TestHelperFixes: the list for the people who write the code (ZS64): a way
// three people walked that broke at one step, a button three people said is
// not there, a sentence to copy into the test set, a wish; marked done, a
// sentence is copied; ignored, it is listed no more; done and here again a
// week later, listed again.
func TestHelperFixes(t *testing.T) {
	f := newLearnFix(t)
	_, err := f.a.AdminSaveSettings(f.ctx, adminActor(t), map[string]string{"HELPER_MODEL_ON": "false"})
	noErr(t, err)
	t.Cleanup(func() { _, _ = f.a.AdminSaveSettings(f.ctx, adminActor(t), map[string]string{"HELPER_MODEL_ON": ""}) })
	mark := uniq("改进单")
	f.forgetGrow(mark)
	const print, station = "m.h.order_print", "m.h.station"
	breaks := func(u, m int64) {
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_walks (side, account_kind, account_id, merchant_id, entry_id, came, reached, steps, ended, anchor, page)
			VALUES ('merchant', 'staff', $1, $2, $3, 'ask', 1, 3, 'missing', 'od.print', '/merchant/' || $4)`, u, m, print, mark)
		noErr(t, err)
	}
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		breaks(u, m)
		_, err = f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, entries, wrong, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/menu', $3, 'model', 'answer', $4, 'no_button', $5)`, u, m, mark, []string{station}, uniq("net"))
		noErr(t, err)
	}
	var test, wish int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_tests (side, lang, q, want, src) VALUES ('merchant', 'zh', $1, $2, 'strong') RETURNING id`, mark+"打不出单", station).Scan(&test))
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_wishes (side, lang, phrase, people, stores) VALUES ('merchant', 'zh', $1, 4, 2) RETURNING id`, "导出"+mark).Scan(&wish))

	w, err := f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	if w.Check.Fixes < 4 {
		t.Fatalf("the list put down %d", w.Check.Fixes)
	}
	find := func(kind, key string) *app.HelperFix {
		t.Helper()
		list, err := f.a.HelperFixesOf(f.ctx, "merchant")
		noErr(t, err)
		var out *app.HelperFix
		for i := range list {
			if x := &list[i]; x.Kind == kind && x.Key == key && (out == nil || x.ID > out.ID) {
				out = x
			}
		}
		return out
	}
	broken, nobtn := find("broken_step", print+"|od.print"), find("no_button", station)
	tf, wf := find("test", itoa(test)), find("wish", itoa(wish))
	switch {
	case broken == nil || broken.People != 3 || broken.Title != "补打一张小票" || broken.Detail["anchor"] != "od.print":
		t.Fatalf("a way that broke: %+v", broken)
	case nobtn == nil || nobtn.People != 3 || nobtn.Status != "new":
		t.Fatalf("a button not there: %+v", nobtn)
	case tf == nil || tf.Detail["q"] != mark+"打不出单" || tf.Entry != station:
		t.Fatalf("a sentence: %+v", tf)
	case wf == nil || wf.People != 4 || wf.Detail["phrase"] != "导出"+mark:
		t.Fatalf("a wish: %+v", wf)
	}
	if hard := find("hard", station); hard == nil || len(hard.Asked) == 0 || hard.Asked[0] != mark {
		t.Errorf("the hardest: %+v", hard)
	}

	noErr(t, f.a.HelperFixAct(f.ctx, 0, tf.ID, "done"))
	var inFile bool
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT in_file FROM helper_tests WHERE id = $1`, test).Scan(&inFile))
	if !inFile {
		t.Error("a sentence marked done is not in the file")
	}
	noErr(t, f.a.HelperFixAct(f.ctx, 0, wf.ID, "ignored"))
	noErr(t, f.a.HelperFixAct(f.ctx, 0, broken.ID, "done"))
	if err := f.a.HelperFixAct(f.ctx, 0, broken.ID, "fixed"); err == nil {
		t.Error("an act of no kind")
	}
	// a week later: the way still breaks, for three more people
	for i := 0; i < 3; i++ {
		breaks(f.staff(false, 0))
	}
	_, err = f.a.DB.Exec(f.ctx, `UPDATE helper_fixes SET week = week - 7 WHERE id = $1`, broken.ID)
	noErr(t, err)
	_, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	if b := find("broken_step", print+"|od.print"); b == nil || b.ID == broken.ID || !b.Again || b.Status != "new" {
		t.Errorf("a way done that broke again: %+v", b)
	}
	if n := find("no_button", station); n == nil || n.ID != nobtn.ID || n.Status != "new" {
		t.Errorf("a button still not there, listed twice: %+v", n)
	}
	if x := find("wish", itoa(wish)); x == nil || x.ID != wf.ID || x.Status != "ignored" {
		t.Errorf("a wish ignored came again: %+v", x)
	}
	var tests int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_fixes WHERE kind = 'test' AND key = $1`, itoa(test)).Scan(&tests))
	if tests != 1 {
		t.Errorf("a sentence in the file listed again: %d", tests)
	}
}
