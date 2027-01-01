package app_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/help"
)

// The review of 1184f67, batch 3 (docs/reviews/R14-1184f67.md 7.3): what the
// helper learns at night. Each test makes its own merchants, staff and
// questions (docs/CI_GUIDE.md).

const r14Fees, r14Pause = "m.h.fees", "m.h.pause"

// teach: so many people, of a merchant of their own each, asked q and said 是
// to the entry.
func (f *learnFix) teach(n int, q, entry string) (users []int64) {
	f.t.Helper()
	for i := 0; i < n; i++ {
		u, m := f.staff(false, 0)
		f.taught(u, m, q, entry, "yes", "")
		users = append(users, u)
	}
	return users
}

type r14Ask struct {
	user, merchant            int64
	kind, q, result, feedback string
	entries                   []string
	clicked                   string
	ago                       time.Duration
	account                   string
	support                   []string
}

func (f *learnFix) put(x r14Ask) int64 {
	f.t.Helper()
	if x.user == 0 {
		x.user, x.merchant = f.staff(false, 0)
	}
	if x.account == "" {
		x.account = "staff"
	}
	if x.entries == nil {
		x.entries = []string{}
	}
	if x.kind == "" {
		x.kind = "answer"
	}
	as := ""
	if len(x.support) > 0 {
		as = "entries"
	} else {
		x.support = []string{}
	}
	var id int64
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, entries, result, feedback, clicked_entry, support_as, support_entries, net, created_at)
		VALUES ('merchant', $1, $2, $3, 'zh', '/merchant/menu', $4, 'model', $5, $6, $7, $8, $9, $10, $11, $12, now() - $13::interval) RETURNING id`,
		x.account, x.user, x.merchant, x.q, x.kind, x.entries, x.result, x.feedback, x.clicked, as, x.support, uniq("net"), x.ago.String()).Scan(&id))
	return id
}

func (f *learnFix) setting(kv map[string]string) {
	f.t.Helper()
	actor := adminActor(f.t)
	_, err := f.a.AdminSaveSettings(f.ctx, actor, kv)
	noErr(f.t, err)
	f.t.Cleanup(func() {
		for k := range kv {
			kv[k] = ""
		}
		_, _ = f.a.AdminSaveSettings(f.ctx, actor, kv)
	})
}

func (f *learnFix) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.a.DB.Exec(f.ctx, sql, args...)
	noErr(f.t, err)
}

func (f *learnFix) lastCounts() (c map[string]int) {
	f.t.Helper()
	var b []byte
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `SELECT counts FROM helper_learn_runs WHERE kind = 'night' ORDER BY day DESC LIMIT 1`).Scan(&b))
	noErr(f.t, json.Unmarshal(b, &c))
	return c
}

// B57c-1: a question six long words long ended the night.
func TestR14LearnLongQuestion(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("长句旁边词")
	long := "reservations administrators troubleshooting synchronization misconfiguration"
	f.learnWord(long)
	f.put(r14Ask{q: long, kind: "none", support: []string{r14Fees}}) // one mark of the support's is enough
	f.teach(1, long+" x", r14Fees)
	f.teach(3, w, r14Fees)
	f.run()
	if _, st, _, _, _ := f.learned("word", w); st != "watch" {
		t.Fatalf("the others of the night are learned: %q", st)
	}
	var n int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM helper_learned WHERE phrase LIKE 'reservations%') + (SELECT count(*) FROM helper_exp WHERE phrase LIKE 'reservations%')
		+ (SELECT count(*) FROM helper_tests WHERE q LIKE 'reservations%')`).Scan(&n))
	if n != 0 {
		t.Fatalf("the long one is not kept: %d", n)
	}
}

// B57c-2: what waits for a model nobody asked is taken on again; what a
// batch is out for waits.
func TestR14LearnLeftChecking(t *testing.T) {
	f := newLearnFix(t)
	left, out := f.learnWord("停在核对"), f.learnWord("批量在外")
	f.teach(3, left, r14Fees)
	f.teach(3, out, r14Fees)
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, thing, entries, status) SELECT 'merchant', 'zh', 'word', p, $2, ARRAY[$2], 'checking' FROM unnest($1::text[]) p`, []string{left, out}, r14Fees)
	id, _, _, _, _ := f.learned("word", out)
	var batch int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO ai_batches (kind, external_id, model, status, items, checked_at) VALUES ('helper_learn', 'r14-none', 'm', 'sent', $1, now() + interval '1 day') RETURNING id`,
		fmt.Sprintf(`[{"id": "l%d", "use": {}, "ref": {"id": %d}}]`, id, id)).Scan(&batch))
	t.Cleanup(func() { f.exec(`DELETE FROM ai_batches WHERE id = $1`, batch) })
	f.run()
	if _, st, why, _, _ := f.learned("word", left); st != "watch" {
		t.Fatalf("left waiting: asked again: %s %s", st, why)
	}
	if _, st, _, _, _ := f.learned("word", out); st != "checking" {
		t.Fatalf("its batch is out: %s", st)
	}
}

// B57c-3: a night that stopped halfway is tried again the same day, three
// times at most; one that ended is not.
func TestR14LearnTriedAgain(t *testing.T) {
	f := newLearnFix(t)
	f.setting(map[string]string{"HELPER_LEARN_AT": "00:00"})
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format(time.DateOnly)
	state := func(tries int, ended bool) {
		f.exec(`DELETE FROM helper_learn_runs WHERE kind = 'night' AND day = $1`, day)
		f.exec(`INSERT INTO helper_learn_runs (kind, day, tries, ended_at) VALUES ('night', $1, $2, CASE WHEN $3 THEN now() END)`, day, tries, ended)
	}
	due := func() (tries int, ended bool) {
		_, err := f.a.HelperLearnDue(f.ctx)
		noErr(t, err)
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT tries, ended_at IS NOT NULL FROM helper_learn_runs WHERE kind = 'night' AND day = $1`, day).Scan(&tries, &ended))
		return
	}
	w := f.learnWord("半路停下")
	f.teach(3, w, r14Fees)
	state(1, true)
	if n, _ := due(); n != 1 {
		t.Fatalf("it ended: not again: %d", n)
	}
	state(1, false)
	// somebody is learning now: left to them, no try used up
	conn, err := f.a.DB.Acquire(f.ctx)
	noErr(t, err)
	_, err = conn.Exec(f.ctx, `SELECT pg_advisory_lock(hashtextextended('helper_learn', 0))`)
	noErr(t, err)
	n, ended := due()
	_, err = conn.Exec(f.ctx, `SELECT pg_advisory_unlock(hashtextextended('helper_learn', 0))`)
	conn.Release()
	noErr(t, err)
	if n != 1 || ended {
		t.Fatalf("somebody else is at it: %d %v", n, ended)
	}
	if n, ended := due(); n != 2 || !ended {
		t.Fatalf("it stopped halfway: again: %d %v", n, ended)
	}
	if _, st, _, _, _ := f.learned("word", w); st != "watch" {
		t.Fatalf("and it learned: %q", st)
	}
	state(3, false)
	if n, ended := due(); n != 3 || ended {
		t.Fatalf("three times at most: %d %v", n, ended)
	}
}

// B57c-4: an order in use is not "chosen by nobody" because those who chose
// so taught enough this week.
func TestR14OrderTaughtOut(t *testing.T) {
	f := newLearnFix(t)
	q := f.learnWord("退货")
	found := help.FindIn(nil, "merchant", q, "zh", "", 12)
	if len(found) < 2 {
		t.Fatalf("%s finds several: %v", q, found)
	}
	var who []string
	for i := 0; i < 5; i++ {
		u, m := f.staff(false, 0)
		who = append(who, fmt.Sprintf("staff:%d", u))
		f.exec(`INSERT INTO helper_picks (side, account_kind, account_id, merchant_id, lang, page, q_veiled, entry_id, rank, taught, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/orders', $3, $4, 2, 'yes', $5)`, u, m, q, found[1].E.ID, uniq("net"))
	}
	f.run()
	id, st, _, _, _ := f.learned("order", q)
	if st != "watch" {
		t.Fatalf("learned: %s", st)
	}
	// and two words of theirs the same week: three things with the order
	a, b := f.learnWord("一周教满甲"), f.learnWord("一周教满乙")
	ev, _ := json.Marshal(map[string]any{"who": who})
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, thing, entries, status, live_at, watch_until, evidence)
		SELECT 'merchant', 'zh', 'word', p, $2, ARRAY[$2], 'watch', now(), now() + interval '9 days', $3 FROM unnest($1::text[]) p`, []string{a, b}, r14Fees, ev)
	f.run()
	if got, err := f.a.HelperLearnedOne(f.ctx, id); err != nil || got.Status != "watch" || got.People != 5 {
		t.Fatalf("five still choose so: %+v %v", got, err)
	}
}

// watched: a word of q learned from three people, an hour ago.
func (f *learnFix) watched(q, entry string) (int64, string) {
	f.t.Helper()
	p := help.PhraseOf(q, nil)
	f.teach(3, q, entry)
	f.run()
	id, st, why, _, _ := f.learned("word", p)
	if st != "watch" {
		f.t.Fatalf("%q learned: %s %s", p, st, why)
	}
	f.exec(`UPDATE helper_asks SET created_at = now() - interval '2 hours' WHERE side = 'merchant' AND text_veiled = $1`, q)
	f.exec(`UPDATE helper_learned SET live_at = now() - interval '1 hour' WHERE id = $1`, id)
	return id, p
}

func (f *learnFix) after(id int64) *app.HelperLearnedOf {
	f.t.Helper()
	f.run()
	x, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(f.t, err)
	return x
}

// B57c-5: the question that taught a word says it, little words between: two
// bad ones take it back.
func TestR14WatchLittleWords(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("糖纸")
	id, p := f.watched(w+"的明细在哪", r14Fees)
	if p != w+" 明细" {
		t.Fatalf("the phrase: %q", p)
	}
	for i := 0; i < 2; i++ {
		f.put(r14Ask{q: w + "的明细在哪里看", entries: []string{r14Fees}, feedback: "down"})
	}
	if x := f.after(id); x.Status != "withdrawn" || x.Why != "bad" || x.Bad != 2 {
		t.Fatalf("two bad: %s %s bad %d", x.Status, x.Why, x.Bad)
	}
}

// B57c-10: asking about something else a minute later says nothing against
// the answer before; the same in other words, with nothing pressed, does.
func TestR14AskedAgain(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("餐巾纸钱")
	f.learnWord("员工排班怎么看")
	id, _ := f.watched(w+"在哪改", r14Fees)
	for i := 0; i < 2; i++ {
		u, m := f.staff(false, 0)
		f.put(r14Ask{user: u, merchant: m, q: w + "在哪改", entries: []string{r14Fees}, result: "clicked", ago: 5 * time.Minute})
		f.put(r14Ask{user: u, merchant: m, q: "员工排班怎么看", entries: []string{r14Pause}, ago: 4 * time.Minute})
	}
	u, m := f.staff(false, 0)
	f.put(r14Ask{user: u, merchant: m, q: w + "在哪改", entries: []string{r14Fees}, ago: 5 * time.Minute})
	f.put(r14Ask{user: u, merchant: m, q: "员工排班怎么看", entries: []string{r14Pause}, ago: 4 * time.Minute})
	if x := f.after(id); x.Status != "watch" || x.Bad != 0 || x.Count.Against != 0 || x.Good != 2 {
		t.Fatalf("something else: %s bad %d good %d", x.Status, x.Bad, x.Good)
	}
	// pressed, and asked about something else: a middling sign for it
	w2 := f.learnWord("打包绳钱")
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		f.put(r14Ask{user: u, merchant: m, q: w2, entries: []string{r14Fees}, result: "found", ago: 5 * time.Minute})
		f.put(r14Ask{user: u, merchant: m, q: "员工排班怎么看", entries: []string{r14Pause}, ago: 4 * time.Minute})
	}
	f.run()
	if _, st, why, _, _ := f.learned("word", w2); st != "watch" {
		t.Fatalf("three walked there: learned: %s %s", st, why)
	}
	for i := 0; i < 2; i++ {
		u, m := f.staff(false, 0)
		f.put(r14Ask{user: u, merchant: m, q: w + "在哪改", entries: []string{r14Fees}, ago: 5 * time.Minute})
		f.put(r14Ask{user: u, merchant: m, q: w + "怎么设成零", entries: []string{r14Pause}, ago: 4 * time.Minute})
	}
	if x := f.after(id); x.Status != "withdrawn" || x.Bad != 2 {
		t.Fatalf("the same in other words: %s bad %d", x.Status, x.Bad)
	}
}

// B57c-11, B57c-12: the support's mark on a question is theirs: the one who
// asked and asked again does not undo it, in the watch neither, and its test
// sentence stays when the word learned of it is taken back.
func TestR14SupportMark(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("保鲜膜钱")
	u, m := f.staff(false, 0)
	// walked there, asked the same again within two minutes, then went to a person
	f.put(r14Ask{user: u, merchant: m, q: w + "在哪改", entries: []string{r14Fees}, result: "found", ago: 5 * time.Minute, support: []string{r14Fees}})
	f.put(r14Ask{user: u, merchant: m, q: w + "怎么改", entries: []string{r14Fees}, result: "support", ago: 4 * time.Minute, support: []string{r14Fees}})
	f.run()
	id, st, why, _, _ := f.learned("word", w)
	if st != "watch" {
		t.Fatalf("one mark of the support's is enough: %s %s", st, why)
	}
	test := func() (n int, src string) {
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*), COALESCE(min(src), '') FROM helper_tests WHERE q = $1 AND want = $2`, w, r14Fees).Scan(&n, &src))
		return
	}
	if n, src := test(); n != 1 || src != "support" {
		t.Fatalf("the support's sentence: %d %s", n, src)
	}
	for i := 0; i < 2; i++ {
		f.put(r14Ask{q: w + "在哪改", entries: []string{r14Fees}, result: "support", support: []string{r14Fees}})
	}
	if x := f.after(id); x.Status != "watch" || x.Bad != 0 {
		t.Fatalf("the support said it is this one: %s bad %d", x.Status, x.Bad)
	}
	_, err := f.a.HelperLearnedAct(f.ctx, adminActor(t).ID, id, "withdraw")
	noErr(t, err)
	if n, src := test(); n != 1 || src != "support" {
		t.Fatalf("the word taken back, the support's sentence stays: %d %s", n, src)
	}
}

// B57c-9: an order with a card of the platform's own keeps it, and who chose.
func TestR14OrderWithCard(t *testing.T) {
	f := newLearnFix(t)
	w := f.forgetAnswers("平台写的卡")
	c, err := f.a.HelperSaveCard(f.ctx, adminActor(t).ID, 0, app.HelperCardIn{Side: "merchant", Kind: "answer", Title: map[string]string{"zh": w},
		Say: map[string]string{"zh": "看这里。"}, Related: []string{r14Fees}})
	noErr(t, err)
	f.setting(map[string]string{"HELPER_LEARN_KINDS": "word"}) // orders are not looked at: only the tidying is
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, entries, status, live_at, watch_until, evidence)
		VALUES ('merchant', 'zh', 'order', $1, $2, 'watch', now(), now() + interval '9 days', '{"count": {"people": 5}}')`, w, []string{c.EntryID, r14Fees})
	id, _, _, _, _ := f.learned("order", w)
	if x := f.after(id); x.Status != "watch" || x.People != 5 || len(x.Entries) != 2 || x.Entries[0].ID != c.EntryID {
		t.Fatalf("as it was: %+v", x.HelperLearned)
	}
	// gone for real: it goes, who chose stays
	noErr(t, f.a.HelperDropCard(f.ctx, adminActor(t).ID, c.ID))
	if x := f.after(id); x.Status != "watch" || x.People != 5 || len(x.Entries) != 1 || x.Entries[0].ID != r14Fees {
		t.Fatalf("without the card: %+v", x.HelperLearned)
	}
}

// B57c-8, B57c-22, B57c-25: what the model says yes to a day later is
// counted, a second learning of the day takes nothing away, and a thing
// held is counted once, not each night.
func TestR14LearnCounts(t *testing.T) {
	f := newLearnFix(t)
	grow := func() app.HelperGrowWeek {
		g, err := f.a.HelperGrowOf(f.ctx, "")
		noErr(t, err)
		return g.Weeks[len(g.Weeks)-1]
	}
	f.run()
	was, week := f.lastCounts(), grow()
	w, one := f.learnWord("数一数甲"), f.learnWord("数一数乙")
	f.teach(3, w, r14Fees)
	u, m := f.staff(false, 0)
	f.taught(u, m, one, r14Fees, "yes", "")
	for i := 0; i < 2; i++ {
		u, _ := f.staff(false, m)
		f.taught(u, m, one, r14Fees, "yes", "")
	}
	r := f.run()
	if r.Counts["word"] != 1 {
		t.Fatalf("learned tonight: %v", r.Counts)
	}
	if r := f.run(); r.Counts["word"] != 0 {
		t.Fatalf("nothing more: %v", r.Counts)
	}
	f.run()
	if c := f.lastCounts(); c["word"] != was["word"]+1 {
		t.Fatalf("the day's: %v, was %v", c, was)
	}
	if now := grow(); now.Learned != week.Learned+1 || now.Held != week.Held+1 {
		t.Fatalf("learned %d → %d, held %d → %d", week.Learned, now.Learned, week.Held, now.Held)
	}
	// the model's yes, and its no, as they come later
	yes, no := f.learnWord("模型后来说是"), f.learnWord("模型后来说不")
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, thing, entries, status) SELECT 'merchant', 'zh', 'word', p, $2, ARRAY[$2], 'checking' FROM unnest($1::text[]) p`, []string{yes, no}, r14Fees)
	for p, a := range map[string]string{yes: "yes", no: "no"} {
		id, _, _, _, _ := f.learned("word", p)
		noErr(t, f.a.HelperLearnAnswered(f.ctx, id, a))
	}
	if now := grow(); now.Learned != week.Learned+2 || now.Held != week.Held+2 {
		t.Fatalf("the model's later: learned %d → %d, held %d → %d", week.Learned, now.Learned, week.Held, now.Held)
	}
}

// B57c-16: who taught a thing learned a second time counts for their week,
// however long ago the first was.
func TestR14RelearnedWho(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("重学的说法")
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, thing, entries, status, live_at, created_at, updated_at, evidence)
		VALUES ('merchant', 'zh', 'word', $1, $2, ARRAY[$2], 'checking', now() - interval '40 days', now() - interval '41 days', now(), '{"who": ["staff:1"]}')`, w, r14Fees)
	id, _, _, _, _ := f.learned("word", w)
	var batch int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `INSERT INTO ai_batches (kind, external_id, model, status, items, checked_at) VALUES ('helper_learn', 'r14-none2', 'm', 'sent', $1, now() + interval '1 day') RETURNING id`,
		fmt.Sprintf(`[{"id": "l%d", "use": {}, "ref": {"id": %d}}]`, id, id)).Scan(&batch))
	t.Cleanup(func() { f.exec(`DELETE FROM ai_batches WHERE id = $1`, batch) })
	f.run()
	var who bool
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT evidence ? 'who' FROM helper_learned WHERE id = $1`, id).Scan(&who))
	if !who {
		t.Fatal("who taught it went the same night")
	}
}

// B57c-17: what the platform did while the night was at work stays.
func TestR14LearnPlatformMeanwhile(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	id, p := f.watched(f.learnWord("平台先动手"), r14Fees)
	if n, err := f.a.HelperLearnHeldAs(f.ctx, "merchant", "zh", p, r14Fees, "stores"); err != nil || n != 0 {
		t.Fatalf("in use since: %d %v", n, err)
	}
	if _, st, _, _, _ := f.learned("word", p); st != "watch" {
		t.Fatalf("still in use: %s", st)
	}
	_, err := f.a.HelperLearnedAct(f.ctx, admin.ID, id, "withdraw")
	noErr(t, err)
	// the model's yes to one taken back meanwhile does not put it in use
	noErr(t, f.a.HelperLearnAnswered(f.ctx, id, "yes"))
	if n, err := f.a.HelperLearnHeldAs(f.ctx, "merchant", "zh", p, r14Fees, "stores"); err != nil || n != 0 {
		t.Fatalf("cooling: %d %v", n, err)
	}
	if _, st, why, _, _ := f.learned("word", p); st != "withdrawn" || why != "admin" {
		t.Fatalf("taken back stays so: %s %s", st, why)
	}
}

// B57c-18: a platform administrator trying a word out takes nothing back.
func TestR14WatchAdmin(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("管理员试试")
	id, _ := f.watched(w, r14Fees)
	admin := adminActor(t)
	for i := 0; i < 2; i++ {
		f.put(r14Ask{user: admin.ID, merchant: 0, account: "admin", q: w + "在哪", entries: []string{r14Fees}, feedback: "down"})
	}
	if x := f.after(id); x.Status != "watch" || x.Uses != 0 || x.Bad != 0 {
		t.Fatalf("%s uses %d bad %d", x.Status, x.Uses, x.Bad)
	}
}

// B57c-19: of an answer with three entries, the one pressed on is the one
// they meant; with none told, none.
func TestR14ClickedEntry(t *testing.T) {
	f := newLearnFix(t)
	w, none := f.learnWord("三选一甲"), f.learnWord("三选一乙")
	all := []string{"m.h.timing", r14Pause, r14Fees}
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		id := f.put(r14Ask{user: u, merchant: m, q: w, entries: all, ago: 11 * time.Minute})
		asker := app.HelperAsker{Kind: "staff", ID: u, MerchantID: m}
		noErr(t, f.a.HelperAskResult(f.ctx, asker, id, app.HelperAskResultIn{Result: "clicked", Entry: r14Fees}))
		// not one of the answer's: not kept
		noErr(t, f.a.HelperAskResult(f.ctx, asker, id, app.HelperAskResultIn{Result: "clicked", Entry: "m.h.nobody"}))
		wantCode(t, f.a.HelperAskResult(f.ctx, asker, id, app.HelperAskResultIn{Result: "found", Entry: r14Fees}), "VALIDATION")
		f.put(r14Ask{q: none, entries: all, result: "clicked", ago: 11 * time.Minute})
	}
	f.run()
	if _, st, why, _, es := f.learned("word", w); st != "watch" || !slices.Equal(es, []string{r14Fees}) {
		t.Fatalf("the third: %s %s %v", st, why, es)
	}
	if _, st, _, _, es := f.learned("word", none); st != "" {
		t.Fatalf("nobody knows which: %s %v", st, es)
	}
}

// B57c-23: as many say one entry as another: the same one each time.
func TestR14LearnTie(t *testing.T) {
	f := newLearnFix(t)
	a, b := min(r14Fees, r14Pause), max(r14Fees, r14Pause)
	if help.Related(help.EntryOf("merchant", a), help.EntryOf("merchant", b)) {
		t.Fatal("two that do not go together")
	}
	var ws []string
	for _, x := range []string{"甲", "乙", "丙", "丁", "戊"} {
		w := f.learnWord("一样多人说" + x)
		ws = append(ws, w)
		f.teach(3, w, b)
		f.teach(3, w, a)
	}
	f.run()
	for _, w := range ws {
		var st, entry, other string
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT status, entries[1] FROM helper_learned WHERE phrase = $1 AND status = 'watch'`, w).Scan(&st, &entry))
		noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT why FROM helper_learned WHERE phrase = $1 AND status = 'hold'`, w).Scan(&other))
		if entry != a || other != a {
			t.Fatalf("%s: %s, the other held for %s", w, entry, other)
		}
	}
}

// B57c-24: a question of Manila's Monday morning is this week's.
func TestR14GrowWeek(t *testing.T) {
	f := newLearnFix(t)
	zone := time.FixedZone("PHT", 8*3600)
	now := time.Now().In(zone)
	monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, zone)
	w := f.learnWord("周一早上问的")
	asks := func() (int, int) {
		g, err := f.a.HelperGrowOf(f.ctx, "merchant")
		noErr(t, err)
		n := len(g.Weeks)
		if g.Weeks[n-1].Week != monday.Format(time.DateOnly) {
			t.Fatalf("this week: %s, want %s", g.Weeks[n-1].Week, monday.Format(time.DateOnly))
		}
		return g.Weeks[n-2].Asks, g.Weeks[n-1].Asks
	}
	before, this := asks()
	f.put(r14Ask{q: w, ago: time.Since(monday.Add(time.Second))})
	f.put(r14Ask{q: w, ago: time.Since(monday.Add(-time.Second))})
	if b, n := asks(); b != before+1 || n != this+1 {
		t.Fatalf("the week before %d → %d, this one %d → %d", before, b, this, n)
	}
}

// B57c-26, B57c-27, F31-17: a word another entry has now is not put back, and
// its days of cooling stay; what holds it is said by its name.
func TestR14RestoreTaken(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	// (learned without its 了: forgotten after by what it is learned as)
	id, p := f.watched(f.learnWord("被别人占")+"了", r14Fees)
	_, err := f.a.HelperLearnedAct(f.ctx, admin.ID, id, "withdraw")
	noErr(t, err)
	wd, err := f.a.HelperAddWord(f.ctx, admin.ID, app.HelperWordIn{Side: "merchant", Entry: r14Pause, Lang: "zh", Word: p})
	noErr(t, err)
	_, err = f.a.HelperLearnedAct(f.ctx, admin.ID, id, "restore")
	wantCode(t, err, "HELPER_WORD_TAKEN")
	x, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if x.Status != "withdrawn" || x.CoolUntil == nil || x.CoolUntil.Before(time.Now().Add(89*24*time.Hour)) {
		t.Fatalf("as it was: %s %v", x.Status, x.CoolUntil)
	}
	// the model says yes to one given to another meanwhile: held, by its name
	late := f.learnWord("模型晚了一步")
	_, err = f.a.HelperAddWord(f.ctx, admin.ID, app.HelperWordIn{Side: "merchant", Entry: r14Pause, Lang: "zh", Word: late})
	noErr(t, err)
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, thing, entries, status) VALUES ('merchant', 'zh', 'word', $1, $2, ARRAY[$2], 'checking')`, late, r14Fees)
	lid, _, _, _, _ := f.learned("word", late)
	noErr(t, f.a.HelperLearnAnswered(f.ctx, lid, "yes"))
	l, err := f.a.HelperLearnedOne(f.ctx, lid)
	noErr(t, err)
	if l.Status != "hold" || l.WhyEntry == nil || l.WhyEntry.ID != r14Pause || l.WhyEntry.Title == "" {
		t.Fatalf("which entry has it: %+v", l.HelperLearned)
	}
	// and the card an answer says again
	same := f.learnWord("说的是同一件事")
	f.exec(`INSERT INTO helper_learned (side, lang, kind, phrase, entries, status, why, checks) VALUES ('merchant', 'zh', 'card', $1, ARRAY[$2], 'hold', 'same', jsonb_build_object('same', $2::text))`, same, r14Fees)
	sid, _, _, _, _ := f.learned("card", same)
	if s, err := f.a.HelperLearnedOne(f.ctx, sid); err != nil || s.WhyEntry == nil || s.WhyEntry.ID != r14Fees || s.WhyEntry.Title == "" || s.WhyEntry.Title == r14Fees {
		t.Fatalf("which card says it: %+v %v", s, err)
	}
	// free again: put back, and it may be learned afresh after it
	noErr(t, f.a.HelperDropWord(f.ctx, admin.ID, wd.ID))
	x, err = f.a.HelperLearnedAct(f.ctx, admin.ID, id, "restore")
	noErr(t, err)
	if x.Status != "watch" || x.CoolUntil != nil || x.By == "" {
		t.Fatalf("put back: %+v", x.HelperLearned)
	}
}

// B57c-28: a look-up and the question of the same words with it are one use.
func TestR14OneSearchOneUse(t *testing.T) {
	f := newLearnFix(t)
	w := f.learnWord("一次算两次")
	id, _ := f.watched(w, r14Fees)
	for i := 0; i < 2; i++ {
		u, m := f.staff(false, 0)
		f.put(r14Ask{user: u, merchant: m, q: w + "在哪", entries: []string{r14Fees}, ago: time.Minute})
		f.exec(`INSERT INTO helper_picks (side, account_kind, account_id, merchant_id, lang, page, q_veiled, entry_id, rank, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/orders', $3, $4, 1, $5)`, u, m, w+"在哪", r14Fees, uniq("net"))
	}
	// typed and pressed without asking: one of its own
	u, m := f.staff(false, 0)
	f.exec(`INSERT INTO helper_picks (side, account_kind, account_id, merchant_id, lang, page, q_veiled, entry_id, rank, net)
		VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/orders', $3, $4, 1, $5)`, u, m, w, r14Fees, uniq("net"))
	if x := f.after(id); x.Uses != 3 || x.Good != 3 || x.Bad != 0 {
		t.Fatalf("three searches: %d uses, %d good, %d bad", x.Uses, x.Good, x.Bad)
	}
}

// B57c-15: found in six places, each by one: no answer is written, and none
// is held for it.
func TestR14CardOfNothing(t *testing.T) {
	f := newLearnFix(t)
	w := f.forgetAnswers("六个地方都有人找到")
	es, err := help.EntriesIn(nil, "merchant")
	noErr(t, err)
	var ids []string
	for _, e := range es {
		if e.Kind == help.KHowTo && len(ids) < 6 {
			ids = append(ids, e.ID)
		}
	}
	for _, e := range ids {
		f.teach(1, w+"怎么办呢", e)
	}
	f.run()
	var n int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_learned WHERE kind IN ('card', 'choose') AND phrase LIKE '%' || $1 || '%'`, strings.Fields(help.PhraseOf(w+"怎么办呢", nil))[0]).Scan(&n))
	if n != 0 {
		t.Fatalf("an answer with nowhere to go: %d", n)
	}
}
