package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/help"
)

// The helper writes answers and hands on what it cannot learn
// (docs/HELPER_GROW_DESIGN.md ZS59, ZS63, ZS71, ZS74, ZS80, 第三批上). The
// tests make their own merchants, staff and questions (docs/CI_GUIDE.md).

// forgetAnswers: what an earlier run left of a word, cards and wishes too.
func (f *learnFix) forgetAnswers(w string) string {
	f.t.Helper()
	forget := func() error {
		for _, q := range []string{`DELETE FROM helper_cards WHERE title::text LIKE '%' || $1 || '%'`, `DELETE FROM helper_wishes WHERE phrase LIKE '%' || $1 || '%'`,
			`UPDATE helper_platform SET v = v + 1 WHERE id = 1 AND $1 <> ''`} {
			if _, err := f.a.DB.Exec(context.Background(), q, w); err != nil {
				return err
			}
		}
		return nil
	}
	noErr(f.t, forget())
	f.t.Cleanup(func() { _ = forget() })
	return f.learnWord(w)
}

// taughtBy: so many staff of three merchants asked qs (one each, in turn)
// and said 是 to the entries, in turn.
func (f *learnFix) taughtBy(qs []string, entries []string) {
	f.t.Helper()
	var ms [3]int64
	for i, q := range qs {
		u, m := f.staff(false, ms[i%3])
		ms[i%3] = m
		f.taught(u, m, q, entries[i], "yes", "")
	}
}

func (f *learnFix) card(id int64) (status, why, kind string, entries []string, say string) {
	f.t.Helper()
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `SELECT l.status, l.why, l.kind, l.entries, COALESCE(c.say->>'zh', '') FROM helper_learned l
		LEFT JOIN helper_cards c ON c.learned_id = l.id WHERE l.id = $1`, id).Scan(&status, &why, &kind, &entries, &say))
	return
}

func (f *learnFix) learnedOf(kind, word string) int64 {
	f.t.Helper()
	var id int64
	err := f.a.DB.QueryRow(f.ctx, `SELECT id FROM helper_learned WHERE side = 'merchant' AND kind = $1 AND phrase LIKE '%' || $2 || '%' ORDER BY id DESC LIMIT 1`, kind, word).Scan(&id)
	if err != nil && !strings.Contains(err.Error(), "no rows") {
		f.t.Fatal(err)
	}
	return id
}

// trialAsks: n questions of one half of a trial, found of them so many,
// bad (👎) so many.
func (f *learnFix) trialAsks(id int64, arm string, n, found, bad int) {
	f.t.Helper()
	for i := 0; i < n; i++ {
		result, feedback := "", ""
		if i < found {
			result = "found"
		} else if i < found+bad {
			feedback = "down"
		}
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, lang, page, via, trial_card, trial_arm, result, feedback, device) VALUES ('merchant', 'zh', '/merchant/orders', 'local', $1, $2, $3, $4, 'trial-test')`,
			id, arm, result, feedback)
		noErr(f.t, err)
	}
}

// TestHelperAnswers: five people of three merchants asked alike and later
// found three entries, none the most: a 你想做哪个？ card is written, tried
// on the odd questions (the even get what they would have), everyone's
// once A did no worse than B; a question about refunds gets none (ZS71);
// three people found nothing: a wish, the helper says it noted it, and the
// platform makes it a 没有 card (ZS63).
func TestHelperAnswers(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	_, err := f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_LEARN_REVIEW": ""})
	noErr(t, err)
	photo, channels, price := "m.h.photo", "m.h.channels", "m.h.price"
	for _, e := range []string{photo, channels, price, "m.h.refund", "m.h.void"} {
		if help.EntryOf("merchant", e) == nil {
			t.Fatalf("the catalog lost %s", e)
		}
	}
	tok := f.forgetAnswers("河豚小站")
	f.taughtBy([]string{tok + "怎么不见了", "为什么" + tok + "不见了", tok + "不见了怎么办", tok + "突然不见了", "我的" + tok + "不见了"},
		[]string{photo, channels, photo, channels, price})
	// about refunds: words maybe, never an answer
	refund := f.forgetAnswers("企鹅外卖")
	f.taughtBy([]string{refund + "退款在哪看", refund + "退款去哪看", "怎么看" + refund + "退款", refund + "退款在哪里看", refund + "退款记录在哪看"},
		[]string{"m.h.refund", "m.h.refund", "m.h.void", "m.h.refund", "m.h.void"})
	// nobody found anything
	wish := f.forgetAnswers("海豹报表")
	for i, q := range []string{"怎么导出" + wish, "导出" + wish + "在哪", wish + "怎么导出"} {
		u, m := f.staff(false, 0)
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/reports', $3, 'model', 'none', $4)`, u, m, q, uniq("net")+string(rune('a'+i)))
		noErr(t, err)
	}

	f.run()
	id := f.learnedOf("choose", tok)
	if id == 0 {
		t.Fatal("no answer was written for the group")
	}
	st, why, kind, entries, say := f.card(id)
	// 2 of 5 found the photos, 2 the channels, 1 the price: 40%, 40%, 20%
	if st != "trial" || kind != "choose" || !slices.Equal(entries, []string{channels, photo, price}) || say != "你想做哪个？" {
		t.Fatalf("the answer: %s %s %s %v %q", st, why, kind, entries, say)
	}
	// 3 of 5 refunds, 2 voids: an answer, held
	if st, why, _, _, _ := f.card(f.learnedOf("card", refund)); st != "hold" || why != "money" {
		t.Fatalf("the refunds' answer: %s %s", st, why)
	}
	if f.learnedOf("choose", refund) != 0 {
		t.Fatal("an answer about refunds")
	}

	// in trial it is not served: the odd questions get it, the even not
	added, err := f.a.HelperAdded(f.ctx, "merchant")
	noErr(t, err)
	if slices.ContainsFunc(added.Cards, func(c *app.HelperCard) bool { return c.LearnedID == id }) {
		t.Fatal("a card in trial with the platform's")
	}
	var a, b bool
	for i := 0; i < 6 && !(a && b); i++ {
		got := f.ask("为什么" + tok + "不见了")
		var arm string
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT trial_arm FROM helper_asks WHERE id = $1`, got.AskID).Scan(&arm))
		if got.AskID%2 == 1 {
			a = true
			if got.Via != "card" || got.Kind != "choose" || !slices.Equal(got.Entries, entries) || arm != "a" {
				t.Fatalf("A: %+v %s", got, arm)
			}
		} else {
			b = true
			if got.Via == "card" || arm != "b" {
				t.Fatalf("B: %+v %s", got, arm)
			}
		}
	}
	// 20 of A, 12 found (60%); 20 of B, 10 found (50%), one bad of A: everyone's
	f.trialAsks(id, "a", 20, 12, 1)
	f.trialAsks(id, "b", 20, 10, 0)
	f.run()
	if st, why, _, _, _ := f.card(id); st != "watch" {
		t.Fatalf("after its trial: %s %s", st, why)
	}
	added, err = f.a.HelperAdded(f.ctx, "merchant")
	noErr(t, err)
	if !slices.ContainsFunc(added.Cards, func(c *app.HelperCard) bool { return c.LearnedID == id && c.Src == "auto" }) {
		t.Fatal("the card is not served once everyone's")
	}
	one, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if one.Card == nil || one.Card.Say["zh"] != "你想做哪个？" || one.Trial == nil || one.Trial.A < 20 || one.Trial.AFound != 12 || one.Trial.B < 20 {
		t.Fatalf("where it came from: %+v %+v", one.Card, one.Trial)
	}

	// the wish: noted, and the platform says the app has none
	if got := f.ask("怎么导出" + wish); !got.Noted {
		t.Fatalf("not noted: %+v", got)
	}
	ws, err := f.a.HelperWishesOf(f.ctx, "merchant", "new")
	noErr(t, err)
	n := slices.IndexFunc(ws, func(w *app.HelperWish) bool { return strings.Contains(w.Phrase, wish) })
	if n < 0 || ws[n].People < 3 || ws[n].Stores < 3 || len(ws[n].Asked) == 0 {
		t.Fatalf("the wishes: %+v", ws)
	}
	w, err := f.a.HelperWishAct(f.ctx, admin.ID, ws[n].ID, "none", "")
	noErr(t, err)
	if w.Status != "none_card" || w.Card == nil {
		t.Fatalf("made none: %+v", w)
	}
	if got := f.ask("怎么导出" + wish); got.Noted {
		t.Fatal("noted after the platform said none: its card says so")
	}
	if _, err := f.a.HelperWishAct(f.ctx, admin.ID, ws[n].ID, "none", ""); err == nil {
		t.Fatal("a second 没有 card")
	}
	if _, err := f.a.HelperWishAct(f.ctx, admin.ID, ws[n].ID, "later", ""); err == nil {
		t.Fatal("an act there is not")
	}

	// the platform changes the helper's card: it is the platform's
	c := added.Cards[slices.IndexFunc(added.Cards, func(c *app.HelperCard) bool { return c.LearnedID == id })]
	_, err = f.a.HelperSaveCard(f.ctx, admin.ID, c.ID, app.HelperCardIn{Side: "merchant", Kind: "answer", Title: c.Title, Say: map[string]string{"zh": "先看{1}。"},
		Related: entries[:1]})
	noErr(t, err)
	if st, why, _, _, _ := f.card(id); st != "merged" || why != "admin" {
		t.Fatalf("after the platform changed it: %s %s", st, why)
	}
}

// TestHelperAnswerReview: with 先给我看再用 on, what passed waits for 用上
// (ZS80); an answer in trial that does badly twice is taken back (ZS74),
// and the platform taking back the helper's card keeps it to restore.
func TestHelperAnswerReview(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	_, err := f.a.AdminSaveSettings(f.ctx, admin, map[string]string{"HELPER_LEARN_REVIEW": "true"})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = f.a.AdminSaveSettings(context.Background(), admin, map[string]string{"HELPER_LEARN_REVIEW": ""})
	})
	printing, station := "m.h.order_print", "m.h.station"
	tok := f.forgetAnswers("海狸小铺")
	f.taughtBy([]string{tok + "打不出单", tok + "怎么打不出单", "为什么" + tok + "打不出单", tok + "老是打不出单", tok + "一直打不出单"},
		[]string{printing, printing, station, printing, station})
	f.run()
	id := f.learnedOf("card", tok)
	if id == 0 {
		t.Fatal("no answer was written")
	}
	// 3 of 5 printed (60%): not under 60%, an answer of both
	st, why, kind, entries, say := f.card(id)
	if st != "waiting" || kind != "card" || !slices.Equal(entries, []string{printing, station}) || say != "可以先看{1}。" {
		t.Fatalf("the answer: %s %s %s %v %q", st, why, kind, entries, say)
	}
	one, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if one.WaitUntil == nil {
		t.Fatal("no day it waits till")
	}
	if got := f.ask(tok + "打不出单"); got.Via == "card" {
		t.Fatal("an answer waiting is given")
	}
	got, err := f.a.HelperLearnedAct(f.ctx, admin.ID, id, "use")
	noErr(t, err)
	if got.Status != "trial" || got.TrialUntil == nil {
		t.Fatalf("used: %s %v", got.Status, got.TrialUntil)
	}
	if _, err := f.a.HelperLearnedAct(f.ctx, admin.ID, id, "use"); err == nil {
		t.Fatal("used twice")
	}
	// two bad of A: back
	f.trialAsks(id, "a", 3, 1, 2)
	f.run()
	if st, why, _, _, _ := f.card(id); st != "withdrawn" || why != "trial_bad" {
		t.Fatalf("after two bad: %s %s", st, why)
	}
	// the platform puts it back: watched at once, no second trial
	got, err = f.a.HelperLearnedAct(f.ctx, admin.ID, id, "restore")
	noErr(t, err)
	if got.Status != "watch" {
		t.Fatalf("restored: %s", got.Status)
	}
	var card int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT id FROM helper_cards WHERE learned_id = $1`, id).Scan(&card))
	noErr(t, f.a.HelperDropCard(f.ctx, admin.ID, card))
	if st, why, _, _, _ := f.card(id); st != "withdrawn" || why != "admin" {
		t.Fatalf("the platform took it back: %s %s", st, why)
	}
}
