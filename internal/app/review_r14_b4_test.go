package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/help"
)

// The review of 1184f67, batch 4 (docs/reviews/R14-1184f67.md 7.4): the
// answers the helper writes, its weekly check, what it asks the model and its
// tips. Each test makes its own merchants, staff and questions.

const r14Print, r14Station = "m.h.order_print", "m.h.station"

// cards: what became of the answers learned of a word, by id.
func (f *learnFix) cards(word string) (out []string) {
	f.t.Helper()
	rows, err := f.a.DB.Query(f.ctx, `SELECT status FROM helper_learned WHERE kind IN ('card', 'choose') AND phrase LIKE '%' || $1 || '%' ORDER BY id`, word)
	noErr(f.t, err)
	defer rows.Close()
	for rows.Next() {
		var s string
		noErr(f.t, rows.Scan(&s))
		out = append(out, s)
	}
	noErr(f.t, rows.Err())
	return out
}

// group: five people of three merchants asked of a word alike, and found the
// printing and the station after: an answer of both.
func (f *learnFix) group(tok string) {
	f.t.Helper()
	f.taughtBy([]string{tok + "打不出单", tok + "怎么打不出单", "为什么" + tok + "打不出单", tok + "老是打不出单", tok + "一直打不出单"},
		[]string{r14Print, r14Print, r14Station, r14Print, r14Station})
}

func (f *learnFix) wishes(word string) (n int) {
	f.t.Helper()
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_wishes WHERE phrase LIKE '%' || $1 || '%'`, word).Scan(&n))
	return n
}

// r14Weekly: a weekly check that stopped the learning so long ago.
func (f *learnFix) frozen(ago string) int64 {
	f.t.Helper()
	var id int64
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_learn_runs (kind, day, ended_at, checks, frozen, frozen_at) VALUES ('weekly', current_date - 14, now(), '{"worse": ["model_right"]}', true, now() - $1::interval) RETURNING id`, ago).Scan(&id))
	return id
}

// B57d-1: a trial counts from when it began, not the 👎 of the one before
// (taken back, and learned again after its days).
func TestR14TrialAfresh(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("土拨鼠铺")
	f.group(tok)
	f.run()
	id := f.learnedOf("card", tok)
	f.trialAsks(id, "a", 3, 1, 2)
	f.run()
	if st, why, _, _, _ := f.card(id); st != "withdrawn" || why != "trial_bad" {
		t.Fatalf("two bad: %s %s", st, why)
	}
	// its 30 days are over
	f.exec(`UPDATE helper_learned SET cool_until = now() - interval '1 hour' WHERE id = $1`, id)
	f.exec(`UPDATE helper_asks SET created_at = created_at - interval '31 days' WHERE trial_card = $1`, id)
	f.run()
	if st, _, _, _, _ := f.card(id); st != "trial" {
		t.Fatalf("learned again: %s", st)
	}
	f.run()
	if st, why, _, _, _ := f.card(id); st != "trial" {
		t.Fatalf("the 👎 of the trial before count again: %s %s", st, why)
	}
	// two of this one do
	f.trialAsks(id, "a", 2, 0, 2)
	f.run()
	if st, why, _, _, _ := f.card(id); st != "withdrawn" || why != "trial_bad" {
		t.Fatalf("two bad of this trial: %s %s", st, why)
	}
}

// B57d-13: the platform's own people are given no answer in trial, and what
// they said of one (an admin looking at a store) does not count.
func TestR14TrialAdmin(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("水獭小铺")
	f.group(tok)
	f.run()
	id := f.learnedOf("card", tok)
	admin := adminActor(t)
	for i := 0; i < 2; i++ {
		got, err := f.a.HelperAsk(f.ctx, app.HelperAsker{Kind: "admin", ID: admin.ID}, app.HelperAskIn{Side: "merchant", Q: tok + "打不出单", Lang: "zh", Page: "/merchant/orders"})
		noErr(t, err)
		var card *int64
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT trial_card FROM helper_asks WHERE id = $1`, got.AskID).Scan(&card))
		if card != nil || got.Via == "card" {
			t.Fatalf("an admin's question is in the trial: %+v", got)
		}
	}
	f.trialAsks(id, "a", 2, 0, 2)
	f.exec(`UPDATE helper_asks SET account_kind = 'admin', account_id = $2 WHERE trial_card = $1`, id, admin.ID)
	f.run()
	if st, why, _, _, _ := f.card(id); st != "trial" {
		t.Fatalf("an admin's 👎 took it back: %s %s", st, why)
	}
}

// B57d-2: an answer of the customers' side does not stand in the way of one
// of the stores'.
func TestR14AnswerOtherSide(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("树袋熊店")
	_, err := f.a.HelperSaveCard(f.ctx, adminActor(t).ID, 0, app.HelperCardIn{Side: "customer", Kind: "answer", Title: map[string]string{"zh": tok + "打不出单"},
		Say: map[string]string{"zh": "先看{1}。"}, Related: []string{"c.h.order_cancel"}})
	noErr(t, err)
	f.group(tok)
	f.run()
	if got := f.cards(tok); !slices.Equal(got, []string{"trial"}) {
		t.Fatalf("the stores' answer: %v", got)
	}
}

// B57d-3: taken back, an answer is not written again while it cools because
// most ask it in other words today.
func TestR14AnswerTakenBack(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("食蚁兽铺")
	f.group(tok)
	f.run()
	id := f.learnedOf("card", tok)
	_, err := f.a.HelperLearnedAct(f.ctx, adminActor(t).ID, id, "withdraw")
	noErr(t, err)
	// three more ask the same, in the words of one of them now the most said
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		f.taught(u, m, tok+"老是打不出单", r14Print, "yes", "")
	}
	f.run()
	if got := f.cards(tok); !slices.Equal(got, []string{"withdrawn"}) {
		t.Fatalf("written again in other words: %v", got)
	}
	// its days over, it is the same one again: its times taken back count
	f.exec(`UPDATE helper_learned SET cool_until = now() - interval '1 hour' WHERE id = $1`, id)
	f.run()
	if got := f.cards(tok); !slices.Equal(got, []string{"trial"}) {
		t.Fatalf("after its days: %v", got)
	}
}

// B57d-4: two groups of other words that found the same entries are one
// answer the same night.
func TestR14AnswerOnceANight(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	a, b := f.forgetAnswers("雪貂小票"), f.forgetAnswers("蜥蜴厨房")
	f.taughtBy([]string{a + "打不出来", a + "怎么打不出来", "为什么" + a + "打不出来", a + "一直打不出来", a + "总是打不出来"}, []string{r14Print, r14Print, r14Station, r14Print, r14Station})
	f.taughtBy([]string{b + "收不到东西", b + "怎么收不到东西", "为什么" + b + "收不到东西", b + "一直收不到东西", b + "总是收不到东西"}, []string{r14Print, r14Print, r14Station, r14Print, r14Station})
	f.run()
	if got := append(f.cards(a), f.cards(b)...); !slices.Equal(got, []string{"trial"}) {
		t.Fatalf("answers of the same: %v", got)
	}
}

// B57d-5, -24, -25: somebody found it, so it is not a thing the app has not
// got: also who taught their three of the week already, also with a phone
// number in the question, also an answer of the platform's. B57d-26: and the
// wish it was before goes, but for one the support said.
func TestR14FoundIsNoWish(t *testing.T) {
	f := newLearnFix(t)
	// 5: the same three people teach four things in a night
	mark := f.forgetAnswers("穿山甲")
	var us, ms []int64
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		us, ms = append(us, u), append(ms, m)
	}
	for _, w := range []string{"餐盒甲", "火锅乙", "奶盖丙", "凉茶丁"} {
		for i := range us {
			f.taught(us[i], ms[i], mark+w+"在哪改", r14Fees, "yes", "")
		}
	}
	// 24: a phone number in what they asked
	phone := f.forgetAnswers("长臂猿卡")
	f.teach(3, "[PHONE_1]"+phone+"怎么充值", r14Fees)
	for i := 0; i < 3; i++ { // the same without one, and nothing pressed
		u, m := f.staff(false, 0)
		f.put(r14Ask{user: u, merchant: m, q: phone + "怎么充值", kind: "none"})
	}
	// 25: the platform's own answer
	own := f.forgetAnswers("金丝雀单")
	c, err := f.a.HelperSaveCard(f.ctx, adminActor(t).ID, 0, app.HelperCardIn{Side: "merchant", Kind: "answer", Title: map[string]string{"zh": "发票" + own},
		Say: map[string]string{"zh": "先看{1}。"}, Related: []string{r14Fees}})
	noErr(t, err)
	f.teach(3, own+"抬头怎么填写", help.PlatformID("merchant", c.ID))
	// 26: nobody found these a while ago; they do now
	later := f.forgetAnswers("猫头鹰表")
	f.exec(`INSERT INTO helper_wishes (side, lang, phrase, people, stores, support, status) VALUES ('merchant', 'zh', $1, 3, 3, false, 'new'), ('merchant', 'zh', $2, 3, 3, true, 'new'), ('merchant', 'zh', $3, 3, 3, false, 'planned')`,
		later+"怎么导出", later+"怎么打印", later+"怎么发送")
	f.teach(3, later+"怎么导出", r14Fees)
	f.teach(3, later+"怎么打印", r14Fees)
	f.teach(3, later+"怎么发送", r14Fees)
	f.run()
	for w, want := range map[string]int{mark: 0, phone: 0, own: 0, later + "怎么导出": 0, later + "怎么打印": 1, later + "怎么发送": 1} {
		if n := f.wishes(w); n != want {
			t.Errorf("wishes of %s: %d, want %d", w, n, want)
		}
	}
}

// B57d-27: what the model would not pass is not written again every night,
// and does not take the night's places from the others; it is after a week,
// or once people find other entries.
func TestR14AnswerRefused(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": "", "HELPER_LEARN_LIMITS": "cards:1"})
	tok, other := f.forgetAnswers("犀牛小馆"), f.forgetAnswers("蜂鸟快餐")
	f.group(tok)
	f.teach(3, tok+"打不出单", r14Print) // the most asked: it comes first
	f.teach(2, tok+"打不出单", r14Station)
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, entries, status, why, evidence) VALUES ('merchant', 'zh', 'card', $1, $2, 'hold', 'model_no', $3)`,
		help.PhraseOf(tok+"打不出单", nil), []string{r14Print, r14Station}, fmt.Sprintf(`{"words": ["%s打不出单"]}`, tok))
	f.taughtBy([]string{other + "价格改不了", other + "怎么价格改不了", "为什么" + other + "价格改不了", other + "一直价格改不了", other + "总是价格改不了"},
		[]string{"m.h.photo", "m.h.photo", "m.h.price", "m.h.photo", "m.h.price"})
	f.run()
	if got := f.cards(tok); !slices.Equal(got, []string{"hold"}) {
		t.Fatalf("the one refused: %v", got)
	}
	if got := f.cards(other); !slices.Equal(got, []string{"trial"}) {
		t.Fatalf("the one behind it: %v", got)
	}
	f.exec(`UPDATE helper_learned SET updated_at = now() - interval '8 days' WHERE kind = 'card' AND phrase LIKE '%' || $1 || '%'`, tok)
	f.run()
	if got := f.cards(tok); len(got) == 0 || got[len(got)-1] != "trial" {
		t.Fatalf("a week after: %v", got)
	}
}

// B57d-34: five asked, and two of them found two entries each: two people,
// not four.
func TestR14AnswerTwoPeople(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("鸭嘴兽店")
	for i, q := range []string{tok + "打不出单", tok + "怎么打不出单", tok + "老是打不出单"} {
		u, m := f.staff(false, 0)
		if i == 2 {
			f.put(r14Ask{user: u, merchant: m, q: q, kind: "none"})
			break
		}
		f.taught(u, m, q, r14Print, "yes", "")
		f.taught(u, m, "为什么"+q, r14Station, "yes", "")
	}
	for i := 0; i < 2; i++ {
		f.put(r14Ask{q: tok + "一直打不出单", kind: "none"})
	}
	f.run()
	if got := f.cards(tok); len(got) != 0 {
		t.Fatalf("two people made an answer: %v", got)
	}
	// the third
	f.teach(1, tok+"打不出单", r14Print)
	f.run()
	if got := f.cards(tok); !slices.Equal(got, []string{"trial"}) {
		t.Fatalf("three did: %v", got)
	}
}

// B57d-8 (repaired in batch 3): an answer whose writing was never read is
// taken on again.
func TestR14AnswerLeftChecking(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("浣熊小屋")
	f.group(tok)
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, entries, status, updated_at) VALUES ('merchant', 'zh', 'card', $1, $2, 'checking', now() - interval '3 days')`,
		help.PhraseOf(tok+"打不出单", nil), []string{r14Print, r14Station})
	f.run()
	if got := f.cards(tok); len(got) == 0 || got[len(got)-1] != "trial" {
		t.Fatalf("left being written: %v", got)
	}
}

// B57d-9: what waited 14 days for the platform's 用上 goes, and is not in the
// line again the same night.
func TestR14WaitOver(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": "true"})
	w, tok := f.learnWord("等用上词"), f.forgetAnswers("河狸小厨")
	f.teach(3, w, r14Fees)
	f.group(tok)
	f.run()
	if _, st, _, _, _ := f.learned("word", w); st != "waiting" {
		t.Fatalf("the word: %s", st)
	}
	f.exec(`UPDATE helper_learned SET wait_until = now() - interval '1 minute' WHERE status = 'waiting' AND (phrase = $1 OR phrase LIKE '%' || $2 || '%')`, w, tok)
	for i := 0; i < 2; i++ {
		f.run()
		if _, st, why, _, _ := f.learned("word", w); st != "hold" || why != "unused" {
			t.Fatalf("the word, night %d: %s %s", i, st, why)
		}
		if got := f.cards(tok); !slices.Equal(got, []string{"hold"}) {
			t.Fatalf("the answer, night %d: %v", i, got)
		}
	}
	// 30 days after it may
	f.exec(`UPDATE helper_learned SET cool_until = now() - interval '1 minute' WHERE phrase = $1`, w)
	f.run()
	if _, st, _, _, _ := f.learned("word", w); st != "waiting" {
		t.Fatalf("after its days: %s", st)
	}
}

// B57d-10: while the learning is stopped no answer in trial is given, what a
// batch brings is held and not used, and the trial has its days back after.
func TestR14FrozenTrial(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	f.forgetGrow(uniq("停学试用"))
	tok := f.forgetAnswers("白鼬小吃")
	f.group(tok)
	f.run()
	id := f.learnedOf("card", tok)
	f.exec(`UPDATE helper_learned SET trial_from = now() - interval '5 days', trial_until = now() + interval '9 days' WHERE id = $1`, id)
	f.frozen("3 days")
	for i := 0; i < 2; i++ {
		got := f.ask(tok + "打不出单")
		var card *int64
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT trial_card FROM helper_asks WHERE id = $1`, got.AskID).Scan(&card))
		if card != nil {
			t.Fatalf("given while stopped: %+v", got)
		}
	}
	// a batch asked before comes back: a word, an answer
	w, late := f.learnWord("停学回来词"), f.forgetAnswers("黑猩猩铺")
	var wid, cid int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_learned (side, lang, kind, phrase, thing, entries, status) VALUES ('merchant', 'zh', 'word', $1, $2, ARRAY[$2], 'checking') RETURNING id`, w, r14Fees).Scan(&wid))
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_learned (side, lang, kind, phrase, entries, status) VALUES ('merchant', 'zh', 'card', $1, $2, 'checking') RETURNING id`, late+"打不出单", []string{r14Print, r14Station}).Scan(&cid))
	noErr(t, f.a.HelperLearnAnswered(f.ctx, wid, "yes"))
	noErr(t, f.a.HelperCardWrittenNow(f.ctx, cid))
	if _, st, why, _, _ := f.learned("word", w); st != "hold" || why != "frozen" {
		t.Errorf("a word that came while stopped: %s %s", st, why)
	}
	if st, why, _, _, _ := f.card(cid); st != "hold" || why != "frozen" {
		t.Errorf("an answer that came while stopped: %s %s", st, why)
	}
	// 9 days left when it stopped 3 days ago were 12: they are again
	noErr(t, f.a.HelperLearnResume(f.ctx, adminActor(t).ID))
	var left float64
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT extract(epoch FROM trial_until - now()) / 86400 FROM helper_learned WHERE id = $1`, id).Scan(&left))
	if left < 11.9 || left > 12.1 {
		t.Errorf("days left of the trial: %.2f, want 12", left)
	}
	if got := f.ask(tok + "打不出单"); got.AskID > 0 {
		var card *int64
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT trial_card FROM helper_asks WHERE id = $1`, got.AskID).Scan(&card))
		if card == nil {
			t.Error("not given after 继续学")
		}
	}
}

// B57d-11, F31-12: 没有 taken back takes its card away, and it can be said
// again. B57a-12: and the card dropped on the other tab takes it back. B57d-12:
// said by several at once it makes one card.
func TestR14WishNone(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	mark := f.forgetAnswers("蓝鲸导出")
	var id int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_wishes (side, lang, phrase, people, stores) VALUES ('merchant', 'zh', $1, 3, 2) RETURNING id`, mark).Scan(&id))
	cards := func() (n int) {
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_cards WHERE title->>'zh' = $1`, mark).Scan(&n))
		return n
	}
	w, err := f.a.HelperWishAct(f.ctx, admin.ID, id, "none", "")
	noErr(t, err)
	if w.Status != "none_card" || w.Card == nil || cards() != 1 {
		t.Fatalf("none: %+v, %d cards", w, cards())
	}
	w, err = f.a.HelperWishAct(f.ctx, admin.ID, id, "new", "")
	noErr(t, err)
	if w.Status != "new" || w.Card != nil || cards() != 0 {
		t.Fatalf("taken back: %+v, %d cards", w, cards())
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = f.a.HelperWishAct(f.ctx, admin.ID, id, "none", "")
		}()
	}
	wg.Wait()
	if cards() != 1 {
		t.Fatalf("four at once: %d cards", cards())
	}
	var card int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT card_id FROM helper_wishes WHERE id = $1 AND status = 'none_card'`, id).Scan(&card))
	noErr(t, f.a.HelperDropCard(f.ctx, admin.ID, card))
	var st string
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT status FROM helper_wishes WHERE id = $1`, id).Scan(&st))
	if st != "new" {
		t.Fatalf("its card dropped: %s", st)
	}
	// the platform wrote another thing on the card since: it is its own
	w, err = f.a.HelperWishAct(f.ctx, admin.ID, id, "none", "")
	noErr(t, err)
	_, err = f.a.HelperSaveCard(f.ctx, admin.ID, help.PlatformN("merchant", w.Card.ID), app.HelperCardIn{Side: "merchant", Kind: "answer", Title: map[string]string{"zh": mark},
		Say: map[string]string{"zh": "先看{1}。"}, Related: []string{r14Fees}})
	noErr(t, err)
	w, err = f.a.HelperWishAct(f.ctx, admin.ID, id, "planned", "")
	noErr(t, err)
	if w.Card != nil || cards() != 1 {
		t.Fatalf("the platform's answer: %+v, %d cards", w, cards())
	}
}

// B57d-36, B57a-9: the lists are read with one connection each: with every
// one held by such a page, they all stood still.
func TestR14ListsOneConnection(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	tok := f.forgetAnswers("狐獴列表")
	f.group(tok)
	f.run()
	f.exec(`INSERT INTO helper_wishes (side, lang, phrase, people, stores, asks) SELECT 'merchant', 'zh', $1 || n, 3, 2, ARRAY(SELECT id FROM helper_asks WHERE text_veiled LIKE '%' || $1 || '%') FROM generate_series(1, 3) n`, tok)
	cfg := f.a.DB.Config()
	cfg.MaxConns, cfg.MinConns, cfg.MinIdleConns = 1, 0, 0
	pool, err := pgxpool.NewWithConfig(f.ctx, cfg)
	noErr(t, err)
	defer pool.Close()
	one := *f.a //nolint:govet // a copy of the tests' own, with one connection
	one.DB = pool
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	ws, err := one.HelperWishesOf(ctx, "merchant", "new")
	if err != nil {
		t.Fatalf("the wishes: %v", err)
	}
	if i := slices.IndexFunc(ws, func(w *app.HelperWish) bool { return strings.HasPrefix(w.Phrase, tok) }); i < 0 || len(ws[i].Asked) != 5 {
		t.Errorf("how they asked: %+v", ws)
	}
	if _, err := one.HelperLearnedOfAll(ctx, "merchant", "", "", ""); err != nil {
		t.Fatalf("what was learned: %v", err)
	}
}

// B57d-29: an entry taken back is no example for the model any more, at once.
func TestR14WithdrawnExample(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("撤回例子词")
	f.teach(3, w, r14Fees)
	f.run()
	id, st, _, _, _ := f.learned("word", w)
	n := func() (n int) {
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_exp WHERE phrase = $1`, w).Scan(&n))
		return n
	}
	if st != "watch" || n() != 1 {
		t.Fatalf("learned: %s, %d examples", st, n())
	}
	_, err := f.a.HelperLearnedAct(f.ctx, adminActor(t).ID, id, "withdraw")
	noErr(t, err)
	if n() != 0 {
		t.Fatal("still an example for the model")
	}
}

// B57d-14: a Monday that finds a learning at work, or that did not end, is
// done later that day; 立刻体检一次 then leaves the week's check as it was.
func TestR14WeeklyLater(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_MODEL_ON": "false"})
	f.forgetGrow(uniq("体检再来"))
	row := func() (n, tries int, ended bool) {
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*), COALESCE(max(tries), 0), COALESCE(bool_and(ended_at IS NOT NULL), false) FROM helper_learn_runs WHERE kind = 'weekly'`).Scan(&n, &tries, &ended))
		return
	}
	at := time.Now().AddDate(0, 0, 1) // past any Monday 04:00 but the one just now
	for at.Weekday() == time.Monday || at.Weekday() == time.Sunday {
		at = at.AddDate(0, 0, 1)
	}
	noErr(t, f.a.HelperLearnWhile(f.ctx, func() {
		if _, err := f.a.HelperWeeklyDueAt(f.ctx, at); err != nil {
			t.Errorf("a learning at work: %v", err)
		}
	}))
	if n, _, _ := row(); n != 0 {
		t.Fatal("the week is marked as checked")
	}
	_, err := f.a.HelperWeeklyDueAt(f.ctx, at)
	noErr(t, err)
	if n, _, ended := row(); n != 1 || !ended {
		t.Fatalf("not checked after it: %d %v", n, ended)
	}
	// the server went down in the middle
	f.exec(`UPDATE helper_learn_runs SET ended_at = NULL WHERE kind = 'weekly'`)
	_, err = f.a.HelperWeeklyDueAt(f.ctx, at)
	noErr(t, err)
	if n, tries, ended := row(); n != 1 || !ended || tries != 2 {
		t.Fatalf("begun again: %d %d %v", n, tries, ended)
	}
	// three times at most
	f.exec(`UPDATE helper_learn_runs SET ended_at = NULL, tries = 3 WHERE kind = 'weekly'`)
	_, err = f.a.HelperWeeklyDueAt(f.ctx, at)
	noErr(t, err)
	if _, _, ended := row(); ended {
		t.Fatal("a fourth time")
	}
	f.exec(`DELETE FROM helper_learn_runs WHERE kind = 'weekly'`)
	w, err := f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	noErr(t, f.a.HelperLearnWhile(f.ctx, func() {
		_, err := f.a.HelperWeeklyNow(f.ctx)
		wantCode(t, err, "HELPER_LEARNING")
	}))
	if g, err := f.a.HelperGrowOf(f.ctx, ""); err != nil || g.Weekly == nil || g.Weekly.ID != w.ID || g.Weekly.Ended == nil {
		t.Errorf("the week's check after a 409: %+v %v", g.Weekly, err)
	}
}

// weekAgo makes the check just done last week's.
func (f *learnFix) weekAgo(id int64) {
	f.t.Helper()
	f.exec(`UPDATE helper_learn_runs SET day = day - 7, started_at = now() - interval '1 minute' WHERE id = $1`, id)
}

// B57d-15: thirty live sentences nothing finds yet are added in the week:
// the search is as good as it was on the sentences both weeks have.
// B57d-22: and six that wanted an entry there is no more are not lost ones.
// B57d-32: checked again the same week, the list's new things are still so.
func TestR14WeeklySameSentences(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_MODEL_ON": "false"})
	mark := uniq("新句子")
	f.forgetGrow(mark)
	f.exec(`INSERT INTO helper_tests (side, lang, q, want, src) SELECT 'merchant', 'zh', $1 || '旧' || n, 'm.h.r14_gone', 'support' FROM generate_series(1, 6) n`, mark)
	w, err := f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	var left int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_tests WHERE want = 'm.h.r14_gone'`).Scan(&left))
	if left != 0 {
		t.Errorf("sentences of an entry there is no more: %d", left)
	}
	// as if they had been found then
	f.exec(`UPDATE helper_learn_runs SET checks = jsonb_set(checks, '{hit}', (checks->'hit') || (SELECT jsonb_object_agg('merchant|zh|' || $2 || '旧' || n || '|m.h.r14_gone', 1) FROM generate_series(1, 6) n)) WHERE id = $1`, w.ID, mark)
	f.weekAgo(w.ID)
	f.exec(`INSERT INTO helper_tests (side, lang, q, want, src) SELECT 'merchant', 'zh', $1 || '完全搜不到' || n, $2, 'strong' FROM generate_series(1, 30) n`, mark, r14Fees)
	f.exec(`INSERT INTO helper_tests (side, lang, q, want, src) SELECT 'merchant', 'zh', $1 || '旧' || n, 'm.h.r14_gone', 'support' FROM generate_series(1, 6) n`, mark)
	w, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	c := w.Check
	if w.Frozen || len(c.Worse) != 0 || c.LostN != 0 || c.Same == nil || c.Before == nil || *c.Same != *c.Before || c.New == nil || c.New.N != 30 || c.Search.N != c.Same.N+30 {
		t.Fatalf("thirty new ones: frozen %v, worse %v, lost %d, %+v %+v %+v", w.Frozen, c.Worse, c.LostN, c.Before, c.Same, c.New)
	}
	// the 20 newest of the thirty are put on the list; again the same day, none is new, and still 20 of the week's are
	if c.Fixes < 20 {
		t.Fatalf("the list: %d", c.Fixes)
	}
	again, err := f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	if again.Check.Fixes != c.Fixes {
		t.Errorf("checked again: %d new, want %d", again.Check.Fixes, c.Fixes)
	}
}

// B57d-20: an answer in use that takes a test sentence's place is found as
// what lost it, and so is an order put another way this week. F31-8: taken
// back, the check says so.
func TestR14WeeklyCulprits(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_MODEL_ON": "false"})
	mark := uniq("挤掉")
	f.forgetGrow(mark)
	f.forgetAnswers(mark)
	w, err := f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	f.weekAgo(w.ID)
	qs, err := help.Questions()
	noErr(t, err)
	// a sentence whose entry is the third of the search's: one answer before it is enough; and another for the order
	var q, o help.Question
	var others []string
	for _, x := range qs {
		if x.Side != "merchant" || len(x.Want) != 1 {
			continue
		}
		fs := help.FindIn(nil, x.Side, x.Q, x.Lang, "", 20)
		at := slices.IndexFunc(fs, func(y help.Found) bool { return y.E.ID == x.Want[0] })
		if at == 2 && q.Q == "" {
			q = x
		} else if at >= 0 && at < 2 && len(fs) >= 4 && o.Q == "" && x.Lang == "zh" {
			o = x
			for _, y := range fs {
				if y.E.ID != x.Want[0] && len(others) < 3 {
					others = append(others, y.E.ID)
				}
			}
		}
	}
	if q.Q == "" || o.Q == "" {
		t.Fatal("no sentence to lose")
	}
	var card int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_learned (side, lang, kind, phrase, entries, status, live_at) VALUES ('merchant', $3, 'card', $1, $2, 'live', now()) RETURNING id`, mark, []string{"m.p.meetups"}, q.Lang).Scan(&card))
	f.exec(`INSERT INTO helper_cards (side, kind, title, say, words, related, src, learned_id) VALUES ('merchant', 'answer', jsonb_build_object('zh', $1::text, 'en', $1::text), '{"zh": "{1}", "en": "{1}"}', jsonb_build_object($5::text, jsonb_build_array($2::text)), $3, 'auto', $4)`,
		mark, q.Q, []string{"m.p.meetups"}, card, q.Lang)
	// the order was in use long before, and is another since the week began
	order := f.lose(o, others)
	f.exec(`UPDATE helper_learned SET live_at = now() - interval '40 days' WHERE id = $1`, order)
	w, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	by := map[string][]int64{}
	for _, l := range w.Check.Lost {
		for _, c := range l.Culprits {
			by[l.Q] = append(by[l.Q], c.ID)
		}
	}
	if !slices.Equal(by[q.Q], []int64{card}) || !slices.Equal(by[o.Q], []int64{order}) {
		t.Fatalf("what lost %q (%d) and %q (%d): %v", q.Q, card, o.Q, order, by)
	}
	_, err = f.a.HelperLearnedAct(f.ctx, adminActor(t).ID, card, "withdraw")
	noErr(t, err)
	g, err := f.a.HelperGrowOf(f.ctx, "")
	noErr(t, err)
	for _, l := range g.Weekly.Check.Lost {
		for _, c := range l.Culprits {
			if c.ID == card && c.Status != "withdrawn" {
				t.Errorf("taken back, the check says %s", c.Status)
			}
		}
	}
}

// r14Eval: an evaluation of 100 sentences, of a week's check so many weeks
// ago.
func (f *learnFix) evalOf(weeks, right, wrong, failed int) int64 {
	f.t.Helper()
	var rs []map[string]any
	for i := 0; i < 100; i++ {
		kind, ok := "answer", i < right
		if i >= right+wrong {
			kind = "none"
			if i < right+wrong+failed {
				kind = "failed"
			}
		}
		rs = append(rs, map[string]any{"n": i + 1, "side": "merchant", "lang": "zh", "q": fmt.Sprint("r14 eval ", i), "want": []string{r14Fees}, "kind": kind, "right": ok})
	}
	b, _ := json.Marshal(rs)
	var id int64
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_evals (status, model, n, done, right_n, choose_n, none_n, wrong_n, failed_n, results, auto, finished_at)
		VALUES ('done', 'stub', 100, 100, $1, 0, $2, $3, $4, $5, true, now()) RETURNING id`, right, 100-right-wrong-failed, wrong, failed, b).Scan(&id))
	if weeks >= 0 {
		f.exec(`INSERT INTO helper_learn_runs (kind, day, ended_at, checks, eval_id) VALUES ('weekly', current_date - 7 * $1::int, now(), '{"worse": []}', $2)
			ON CONFLICT (kind, day) DO UPDATE SET eval_id = EXCLUDED.eval_id`, weeks, id)
	}
	return id
}

func (f *learnFix) weekCheck() (ch app.HelperWeekCheck, frozen bool) {
	f.t.Helper()
	var b []byte
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `SELECT checks, frozen FROM helper_learn_runs WHERE kind = 'weekly' ORDER BY day DESC LIMIT 1`).Scan(&b, &frozen))
	noErr(f.t, json.Unmarshal(b, &ch))
	return ch, frozen
}

// B57d-16: a relay that was down is not a model that got worse, and is not
// what next week is compared with; a few without an answer count neither way.
// B57d-17: the week's second evaluation is compared with last week's, not with
// that morning's.
func TestR14WeeklyModel(t *testing.T) {
	f := newLearnFix(t)
	f.forgetGrow(uniq("模型这周"))
	good := f.evalOf(2, 90, 5, 0)
	down := f.evalOf(1, 8, 0, 92)
	noErr(t, f.a.HelperEvalWeeklyNow(f.ctx, down))
	if ch, frozen := f.weekCheck(); frozen || ch.Model != nil || ch.ModelWhy != "errors" || len(ch.Worse) != 0 {
		t.Fatalf("the relay was down: %v %+v", frozen, ch)
	}
	// ten points fewer than two weeks ago
	bad := f.evalOf(0, 80, 5, 0)
	noErr(t, f.a.HelperEvalWeeklyNow(f.ctx, bad))
	worse := []string{"model_right", "model_lost"}
	if ch, frozen := f.weekCheck(); !frozen || !slices.Equal(ch.Worse, worse) || ch.ModelBefore == nil || ch.ModelBefore.EvalID != good || ch.Model.Lost != 10 {
		t.Fatalf("against the last good one: %v %+v", frozen, ch)
	}
	// pressed again the same day, as bad
	again := f.evalOf(0, 80, 5, 0)
	noErr(t, f.a.HelperEvalWeeklyNow(f.ctx, again))
	if ch, _ := f.weekCheck(); !slices.Equal(ch.Worse, worse) || ch.ModelBefore == nil || ch.ModelBefore.EvalID != good || ch.Model.EvalID != again {
		t.Fatalf("again the same week: %+v", ch)
	}
	// told twice, it says the same
	noErr(t, f.a.HelperEvalWeeklyNow(f.ctx, again))
	if ch, _ := f.weekCheck(); !slices.Equal(ch.Worse, worse) {
		t.Fatalf("told twice: %v", ch.Worse)
	}
	// F31-18: the next week is fine; what stopped it is still said
	f.exec(`UPDATE helper_learn_runs SET day = day - 1 WHERE kind = 'weekly' AND day = current_date`)
	f.exec(`INSERT INTO helper_learn_runs (kind, day, ended_at, checks) VALUES ('weekly', current_date, now(), '{"worse": []}')`)
	g, err := f.a.HelperGrowOf(f.ctx, "")
	noErr(t, err)
	if !g.Frozen || !slices.Equal(g.FrozenWhy, worse) {
		t.Errorf("why it stopped: %v %v", g.Frozen, g.FrozenWhy)
	}
	// 15 of 100 had no answer: 77 right of 85 are 90.6%, 90 of 100 were 90%
	f.exec(`DELETE FROM helper_learn_runs WHERE kind = 'weekly' AND day >= current_date - 1`)
	some := f.evalOf(0, 77, 4, 15)
	noErr(t, f.a.HelperEvalWeeklyNow(f.ctx, some))
	if ch, frozen := f.weekCheck(); frozen || ch.Model == nil || ch.Model.Lost != 4 || len(ch.Worse) != 0 {
		t.Fatalf("a few without an answer: %v %+v %+v", frozen, ch.Worse, ch.Model)
	}
}

// B57d-18, B57a-5: an evaluation cut off by a restart is told to its week, and
// begun again, three times that week at most.
func TestR14WeeklyEvalCut(t *testing.T) {
	f := newLearnFix(t)
	f.forgetGrow(uniq("评测打断"))
	f.exec(`UPDATE helper_evals SET status = 'failed', error = 'stopped' WHERE status = 'running'`)
	at := time.Now().AddDate(0, 0, 1)
	for at.Weekday() == time.Monday || at.Weekday() == time.Sunday {
		at = at.AddDate(0, 0, 1)
	}
	run := f.a // the week's check, its evaluation begun three hours ago and not ended
	f.setting(map[string]string{"HELPER_MODEL_ON": "false"})
	w, err := run.HelperWeeklyDueAt(f.ctx, at)
	noErr(t, err)
	_ = w
	var id, eval int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_evals (status, model, n, auto, created_at) VALUES ('running', 'stub', 100, true, now() - interval '3 hours') RETURNING id`).Scan(&eval))
	noErr(t, f.a.DB.QueryRow(f.ctx, `UPDATE helper_learn_runs SET eval_id = $1, eval_tries = 1, checks = checks - 'model_why' WHERE kind = 'weekly' RETURNING id`, eval).Scan(&id))
	_, err = f.a.HelperEvalsOf(f.ctx)
	noErr(t, err)
	if ch, _ := f.weekCheck(); ch.ModelWhy != "stopped" {
		t.Fatalf("cut off: %q", ch.ModelWhy)
	}
	now := func() (ev int64, tries int, status string) {
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT r.eval_id, r.eval_tries, e.status FROM helper_learn_runs r JOIN helper_evals e ON e.id = r.eval_id WHERE r.id = $1`, id).Scan(&ev, &tries, &status))
		return
	}
	f.setting(map[string]string{"HELPER_MODEL_ON": ""})
	_, err = f.a.HelperWeeklyDueAt(f.ctx, at)
	noErr(t, err)
	ev, tries, st := now()
	if ev == eval || tries != 2 {
		t.Fatalf("begun again: %d %d", ev, tries)
	}
	for i := 0; i < 600 && st == "running"; i++ {
		time.Sleep(100 * time.Millisecond)
		_, _, st = now()
	}
	var ch app.HelperWeekCheck
	for i := 0; i < 50 && ch.Model == nil; i++ {
		ch, _ = f.weekCheck()
		time.Sleep(20 * time.Millisecond)
	}
	if st != "done" || ch.Model == nil || ch.ModelWhy != "" {
		t.Fatalf("its end: %s %+v", st, ch)
	}
	// mostly without an answer, begun an hour and more ago: not a fourth
	f.exec(`UPDATE helper_learn_runs SET checks = (checks - 'model') || '{"model_why": "errors"}', eval_tries = 3 WHERE id = $1`, id)
	f.exec(`UPDATE helper_evals SET created_at = now() - interval '2 hours' WHERE id = $1`, ev)
	_, err = f.a.HelperWeeklyDueAt(f.ctx, at)
	noErr(t, err)
	if ev2, tries, _ := now(); ev2 != ev || tries != 3 {
		t.Fatalf("a fourth: %d %d", ev2, tries)
	}
}

// B57d-21: marked 改好了, a way that broke or a wish is listed again for what
// happened after only. B57d-31: what was ignored keeps nobody from the list,
// nor a sentence the file has. B57d-33: nor the platform's own answers among
// the hardest.
func TestR14FixesAgain(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_MODEL_ON": "false"})
	mark := uniq("再出现")
	f.forgetGrow(mark)
	f.forgetAnswers(mark)
	fix := func(kind, key string) (id int64, status string, again bool) {
		t.Helper()
		err := f.a.DB.QueryRow(f.ctx, `SELECT id, status, again FROM helper_fixes WHERE kind = $1 AND key = $2 ORDER BY week DESC, id DESC LIMIT 1`, kind, key).Scan(&id, &status, &again)
		if err != nil && !strings.Contains(err.Error(), "no rows") {
			t.Fatal(err)
		}
		return
	}
	breaks := func() {
		for i := 0; i < 3; i++ {
			u, m := f.staff(false, 0)
			f.exec(`INSERT INTO helper_walks (side, account_kind, account_id, merchant_id, entry_id, came, reached, steps, ended, anchor, page)
				VALUES ('merchant', 'staff', $1, $2, $3, 'ask', 1, 3, 'missing', 'od.print', '/merchant/' || $4)`, u, m, r14Print, mark)
		}
	}
	breaks()
	// eleven wishes, the eleventh the least wanted
	f.exec(`INSERT INTO helper_wishes (side, lang, phrase, people, stores, last_at) SELECT 'merchant', 'zh', $1 || '功能' || n, 900 - n, 3, now() - interval '1 hour' FROM generate_series(1, 11) n`, mark)
	wish := func(n int) string {
		var id int64
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT id FROM helper_wishes WHERE phrase = $1`, fmt.Sprint(mark, "功能", n)).Scan(&id))
		return itoa(id)
	}
	// a live sentence the file has already, and an answer of the platform's people ask for
	qs, err := help.Questions()
	noErr(t, err)
	i := slices.IndexFunc(qs, func(q help.Question) bool { return q.Side == "merchant" && q.Lang == "zh" })
	f.exec(`DELETE FROM helper_tests WHERE side = 'merchant' AND q = $1`, qs[i].Q)
	var has int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_tests (side, lang, q, want, src) VALUES ('merchant', 'zh', $1, $2, 'strong') RETURNING id`, qs[i].Q, qs[i].Want[0]).Scan(&has))
	t.Cleanup(func() { f.exec(`DELETE FROM helper_tests WHERE id = $1`, has) })
	c, err := f.a.HelperSaveCard(f.ctx, adminActor(t).ID, 0, app.HelperCardIn{Side: "merchant", Kind: "answer", Title: map[string]string{"zh": mark}, Say: map[string]string{"zh": "先看{1}。"}, Related: []string{r14Fees}})
	noErr(t, err)
	own := help.PlatformID("merchant", c.ID)
	f.answered(own, "/merchant/menu", mark, 6)
	f.answered(r14Pause, "/merchant/menu", mark, 6)

	_, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	key := r14Print + "|od.print"
	walk, st, _ := fix("broken_step", key)
	w1, w1st, _ := fix("wish", wish(1))
	if st != "new" || w1st != "new" {
		t.Fatalf("the list: %q %q", st, w1st)
	}
	if id, _, _ := fix("wish", wish(11)); id != 0 {
		t.Fatal("eleven wishes of ten")
	}
	if id, _, _ := fix("test", itoa(has)); id != 0 {
		t.Error("a sentence the file has")
	}
	if id, _, _ := fix("hard", own); id != 0 {
		t.Error("the platform's own answer as a button to move")
	}
	hard, hst, _ := fix("hard", r14Pause)
	if hst != "new" {
		t.Errorf("the hardest: %q", hst)
	}
	// a week on: three marked done, and nothing since
	noErr(t, f.a.HelperFixAct(f.ctx, 0, walk, "done"))
	noErr(t, f.a.HelperFixAct(f.ctx, 0, w1, "done"))
	noErr(t, f.a.HelperFixAct(f.ctx, 0, hard, "done"))
	for n := 2; n <= 10; n++ {
		id, _, _ := fix("wish", wish(n))
		noErr(t, f.a.HelperFixAct(f.ctx, 0, id, "ignored"))
	}
	f.exec(`UPDATE helper_fixes SET week = week - 7`)
	_, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	for _, x := range [][2]string{{"broken_step", key}, {"wish", wish(1)}, {"hard", r14Pause}} {
		if id, st, again := fix(x[0], x[1]); st != "done" || again {
			t.Errorf("%s with nothing since: %d %s %v", x[0], id, st, again)
		}
	}
	if _, st, _ := fix("wish", wish(11)); st != "new" {
		t.Errorf("the eleventh, the nine before it ignored: %q", st)
	}
	// and it broke again, and was asked for again
	breaks()
	f.answered(r14Pause, "/merchant/menu", mark, 6)
	f.exec(`UPDATE helper_wishes SET last_at = now() WHERE id = $1::bigint`, wish(1))
	_, err = f.a.HelperWeeklyNow(f.ctx)
	noErr(t, err)
	for _, x := range [][2]string{{"broken_step", key}, {"wish", wish(1)}, {"hard", r14Pause}} {
		if id, st, again := fix(x[0], x[1]); st != "new" || !again {
			t.Errorf("%s again: %d %s %v", x[0], id, st, again)
		}
	}
}

// B57d-37, -38: no tip tells people to go where they are, nor says what a tip
// of the page says already, even one the platform paused.
func TestR14TipsNeedless(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_REVIEW": ""})
	mark := uniq("多余提示")
	f.forgetGrow(mark)
	f.answered("m.p.messages", "/merchant/messages", mark, 6) // the page itself
	f.answered(r14Print, "/merchant/orders", mark, 6)         // t.m.orders.print says it there
	f.answered("m.h.photo", "/merchant/menu", mark, 6)        // on its own page, whose tips say other things
	f.exec(`INSERT INTO helper_tip_paused (tip_id, auto, shown, ignored) VALUES ('t.m.orders.print', false, 0, 0) ON CONFLICT DO NOTHING`)
	t.Cleanup(func() { f.exec(`DELETE FROM helper_tip_paused WHERE tip_id = 't.m.orders.print'`) })
	f.run()
	for _, e := range []string{"m.p.messages", r14Print} {
		if id, st, _, page := f.tipOf(e); id != 0 {
			t.Errorf("a tip of %s on %s: %s", e, page, st)
		}
	}
	id, st, _, _ := f.tipOf("m.h.photo")
	if st != "watch" {
		t.Fatalf("a how-to asked for on its own page: %q", st)
	}
	l, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if !strings.Contains(l.Tip, "我带你去") || !strings.Contains(f.catalog(), l.Tip) {
		t.Errorf("what it says on its own page: %q", l.Tip)
	}
}

// B57a-2: what the night's learning cost is not people's questions'.
// B57a-10: and a question an answer in trial answered is counted as that.
func TestR14OverviewCounts(t *testing.T) {
	f := newLearnFix(t)
	before, err := f.a.HelperOverview(f.ctx, 1)
	noErr(t, err)
	mark := uniq("r14-cost")
	f.exec(`INSERT INTO ai_calls (started_at, feature, source, model, status, cost_usd, ref_kind) VALUES (now(), 'helper', 'relay', $1, 'ok', 1.5, 'helper_learn'), (now(), 'helper', 'relay', $1, 'ok', 0.25, 'helper_ask')`, mark)
	f.exec(`INSERT INTO helper_asks (side, lang, page, via, kind, text_veiled) VALUES ('merchant', 'zh', '/merchant/orders', 'card', 'answer', $1)`, mark)
	t.Cleanup(func() {
		f.exec(`DELETE FROM ai_calls WHERE model = $1`, mark)
		f.exec(`DELETE FROM helper_asks WHERE text_veiled = $1`, mark)
	})
	after, err := f.a.HelperOverview(f.ctx, 1)
	noErr(t, err)
	if d := after.Periods[0].CostUSD - before.Periods[0].CostUSD; d < 0.2499 || d > 0.2501 {
		t.Errorf("the day's cost went up by %v, want 0.25", d)
	}
	if after.Periods[0].Card != before.Periods[0].Card+1 || after.Periods[0].Asks != before.Periods[0].Asks+1 {
		t.Errorf("answered by one in trial: %+v, before %+v", after.Periods[0], before.Periods[0])
	}
}
