package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/help"
)

// The helper learns by itself (docs/HELPER_GROW_DESIGN.md §7–9, 第二批): the
// tests make their own merchants, staff and signs, so they run on a new
// database alone (docs/CI_GUIDE.md).

type learnFix struct {
	t   *testing.T
	a   *app.App
	ctx context.Context
}

func newLearnFix(t *testing.T) *learnFix {
	a := need(t)
	ctx := context.Background()
	actor := adminActor(t)
	_, err := a.AdminSaveSettings(ctx, actor, map[string]string{"HELPER_MODEL": "stub", "HELPER_LEARN_ON": "", "HELPER_LEARN_LIMITS": "", "HELPER_LEARN_KINDS": ""})
	noErr(t, err)
	t.Cleanup(func() {
		// a night writes a tip of what any of a test's questions come to: gone
		// after, the other packages' tests have the catalog as the files have it
		_, _ = a.DB.Exec(ctx, `DELETE FROM helper_learned WHERE kind = 'tip'`)
		_, _ = a.DB.Exec(ctx, `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
		_, _ = a.AdminSaveSettings(ctx, actor, map[string]string{"HELPER_MODEL": ""})
	})
	return &learnFix{t: t, a: a, ctx: ctx}
}

// learnWord: a phrase no one says yet, made new for the run: what an
// earlier run of the tests learned of it goes first.
func (f *learnFix) learnWord(w string) string {
	f.t.Helper()
	forget := func() error {
		for _, q := range []string{`DELETE FROM helper_learned WHERE phrase LIKE '%' || $1 || '%'`, `DELETE FROM helper_words WHERE word LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_asks WHERE text_veiled LIKE '%' || $1 || '%'`, `DELETE FROM helper_picks WHERE q_veiled LIKE '%' || $1 || '%'`,
			`DELETE FROM helper_tests WHERE q LIKE '%' || $1 || '%'`, `DELETE FROM helper_exp WHERE phrase LIKE '%' || $1 || '%'`,
			// every process reads what the platform added again
			`UPDATE helper_platform SET v = v + 1 WHERE id = 1 AND $1 <> ''`} {
			if _, err := f.a.DB.Exec(context.Background(), q, w); err != nil {
				return err
			}
		}
		return nil
	}
	noErr(f.t, forget())
	// and after: the other tests find the catalog as the files have it
	f.t.Cleanup(func() { _ = forget() })
	return w
}

// staff is a staff member of a merchant of their own (fresh: signed up
// today; else ten days ago), on a network of their own unless net is given.
func (f *learnFix) staff(fresh bool, merchant int64) (user, m int64) {
	f.t.Helper()
	if merchant == 0 {
		noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO merchants (name) VALUES ($1) RETURNING id`, uniq("学店")).Scan(&merchant))
	}
	at := "now() - interval '10 days'"
	if fresh {
		at = "now()"
	}
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO users (username, password_hash, display_name, created_at) VALUES ($1, 'x', $1, `+at+`) RETURNING id`, uniq("learn")).Scan(&user))
	return user, merchant
}

// taught: a staff member asked q, found nothing, then said 是 to the entry
// (ZS53, strong).
func (f *learnFix) taught(user, merchant int64, q, entry, answer, net string) int64 {
	f.t.Helper()
	if net == "" {
		net = uniq("net")
	}
	var id int64
	noErr(f.t, f.a.DB.QueryRow(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, taught, taught_entry, net)
		VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/menu', $3, 'model', 'none', $4, $5, $6) RETURNING id`, user, merchant, q, answer, entry, net).Scan(&id))
	return id
}

func (f *learnFix) run() *app.HelperLearnRun {
	f.t.Helper()
	r, err := f.a.HelperLearnNow(f.ctx)
	noErr(f.t, err)
	return r
}

func (f *learnFix) learned(kind, phrase string) (id int64, status, why string, red bool, entries []string) {
	f.t.Helper()
	err := f.a.DB.QueryRow(f.ctx, `SELECT id, status, why, red, entries FROM helper_learned WHERE side = 'merchant' AND kind = $1 AND phrase = $2 ORDER BY id DESC LIMIT 1`,
		kind, phrase).Scan(&id, &status, &why, &red, &entries)
	if err != nil && !strings.Contains(err.Error(), "no rows") {
		f.t.Fatal(err)
	}
	return
}

func (f *learnFix) ask(q string) *app.HelperAnswer {
	f.t.Helper()
	user, m := f.staff(false, 0)
	out, err := f.a.HelperAsk(f.ctx, app.HelperAsker{Kind: "staff", ID: user, MerchantID: m}, app.HelperAskIn{Side: "merchant", Q: q, Lang: "zh", Page: "/merchant/orders"})
	noErr(f.t, err)
	return out
}

// TestHelperLearn: three people of three merchants teach a word the same
// night: it is learned, the server's search knows it, it is a test sentence
// and experience; two people, one merchant, mostly new accounts, a word of
// another entry's are not; the platform withdraws (90 days), restores, and
// the 没找到的问题 say what became of each (ZS57, ZS65–ZS72, §12).
func TestHelperLearn(t *testing.T) {
	f := newLearnFix(t)
	const fees = "m.h.fees"
	if help.EntryOf("merchant", fees) == nil {
		t.Fatal("the catalog lost the entry this test teaches")
	}
	word := f.learnWord("盒子钱")
	q := word + "在哪改"
	phrase := help.PhraseOf(q, nil)
	if phrase == "" || !strings.Contains(phrase, "盒子钱") || strings.Contains(phrase, "在哪") {
		t.Fatalf("the core of %q: %q", q, phrase)
	}
	var asks []int64
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		asks = append(asks, f.taught(u, m, q, fees, "yes", ""))
	}
	// two people of two merchants: not yet, and nothing to record
	two := f.learnWord("纸袋钱")
	twoQ := two + "怎么设置"
	for i := 0; i < 2; i++ {
		u, m := f.staff(false, 0)
		f.taught(u, m, twoQ, fees, "yes", "")
	}
	// three people of one merchant (a chain's stores are one): held
	one := f.learnWord("打包钱")
	u1, m1 := f.staff(false, 0)
	f.taught(u1, m1, one, fees, "yes", "")
	for i := 0; i < 2; i++ {
		u, _ := f.staff(false, m1)
		f.taught(u, m1, one, fees, "yes", "")
	}
	// three merchants, but two of the accounts signed up today: held in red
	fresh := f.learnWord("餐具钱")
	for _, isNew := range []bool{true, true, false} {
		u, m := f.staff(isNew, 0)
		f.taught(u, m, fresh+"在哪", fees, "yes", "")
	}
	// a phrase another entry says already: not learned for this one
	other := help.SaysOf(nil, "merchant", "营业时间")
	if other == nil {
		t.Fatal("营业时间 leads somewhere")
	}
	target := ""
	for _, e := range []string{fees, "m.h.pause", "m.h.timing", "m.h.refund"} {
		if x := help.EntryOf("merchant", e); x != nil && e != other.ID && !help.Related(other, x) {
			target = e
			break
		}
	}
	f.learnWord("营业时间")
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		f.taught(u, m, "营业时间", target, "yes", "")
	}

	f.run()
	id, status, why, _, entries := f.learned("word", phrase)
	if status != "watch" || why != "" || !slices.Equal(entries, []string{fees}) {
		t.Fatalf("three people of three merchants: %s %s %v", status, why, entries)
	}
	var src string
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT src FROM helper_words WHERE learned_id = $1 AND word = $2 AND entry_id = $3`, id, phrase, fees).Scan(&src))
	if src != "auto" {
		t.Fatalf("with the platform's words, as learned: %s", src)
	}
	// the server's search knows it now (the browser's too: it is served with the catalog)
	if out := f.ask(q); len(out.Entries) == 0 || out.Entries[0] != fees {
		t.Fatalf("learned, the server finds it: %+v", out)
	}
	var tests, exp int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM helper_tests WHERE learned_id = $1 AND q = $2 AND want = $3),
		(SELECT count(*) FROM helper_exp WHERE phrase = $2 AND entry_id = $3)`, id, phrase, fees).Scan(&tests, &exp))
	if tests != 1 || exp != 1 {
		t.Fatalf("a live test sentence and experience: %d %d", tests, exp)
	}
	if _, st, _, _, _ := f.learned("word", help.PhraseOf(twoQ, nil)); st != "" {
		t.Fatalf("two people: nothing recorded, got %s", st)
	}
	if _, st, w, _, _ := f.learned("word", help.PhraseOf(one, nil)); st != "hold" || w != "stores" {
		t.Fatalf("one merchant: %s %s", st, w)
	}
	if _, st, w, red, _ := f.learned("word", help.PhraseOf(fresh+"在哪", nil)); st != "hold" || w != "suspect" || !red {
		t.Fatalf("mostly new accounts: %s %s %v", st, w, red)
	}
	oid, st, w, _, _ := f.learned("word", help.PhraseOf("营业时间", nil))
	if st != "hold" || w != other.ID {
		t.Fatalf("another entry's: %s %s", st, w)
	}
	if o, err := f.a.HelperLearnedOne(f.ctx, oid); err != nil || o.WhyEntry == nil || o.WhyEntry.ID != other.ID || o.WhyEntry.Title == "" {
		t.Fatalf("the entry it leads to already, by its title: %+v %v", o, err)
	}

	// the platform sees it, with where it came from: the same words asked by
	// the three are one example
	one1, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if one1.Count.People < 3 || one1.Count.Merchants != 3 || len(one1.Asked) != 1 || one1.Checks.Model != "yes" || one1.Checks.Regress != "ok" {
		t.Fatalf("where it came from: %+v", one1)
	}
	list, err := f.a.HelperLearnedOfAll(f.ctx, "merchant", "watch", "", "word")
	noErr(t, err)
	if !slices.ContainsFunc(list.Items, func(x app.HelperLearned) bool { return x.ID == id }) || list.Counts["watch"] < 1 {
		t.Fatalf("listed: %+v", list.Counts)
	}
	misses, err := f.a.HelperMisses(f.ctx, 7, "merchant", "")
	noErr(t, err)
	var learnt, short *app.HelperMissLearn
	for _, m := range misses {
		if strings.Contains(m.Text, word) {
			learnt = m.Learn
		}
		if strings.Contains(m.Text, two) {
			short = m.Learn
		}
	}
	if learnt == nil || learnt.Status != "watch" || learnt.Entry == nil || learnt.Entry.ID != fees {
		t.Fatalf("没找到的问题: learned: %+v", learnt)
	}
	if short == nil || short.Status != "" || short.Short < 0.99 || short.Short > 1.01 {
		t.Fatalf("没找到的问题: one more person: %+v", short)
	}

	// withdrawn by the platform: gone at once, not learned again for 90 days
	admin := adminActor(t)
	got, err := f.a.HelperLearnedAct(f.ctx, admin.ID, id, "withdraw")
	noErr(t, err)
	if got.Status != "withdrawn" || got.Why != "admin" || got.CoolUntil == nil || got.CoolUntil.Before(time.Now().Add(89*24*time.Hour)) {
		t.Fatalf("withdrawn: %+v", got.HelperLearned)
	}
	var words int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_words WHERE learned_id = $1`, id).Scan(&words))
	if words != 0 {
		t.Fatal("withdrawn: its word went with it")
	}
	f.run()
	if _, st, _, _, _ := f.learned("word", phrase); st != "withdrawn" {
		t.Fatalf("not learned again: %s", st)
	}
	_, err = f.a.HelperLearnedAct(f.ctx, admin.ID, id, "lock")
	wantCode(t, err, "VALIDATION")
	got, err = f.a.HelperLearnedAct(f.ctx, admin.ID, id, "restore")
	noErr(t, err)
	if got.Status != "watch" {
		t.Fatalf("restored: %+v", got.HelperLearned)
	}
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT src FROM helper_words WHERE learned_id = $1`, id).Scan(&src))

	// a word dropped on the 同义词和答案 tab is the platform's withdrawal too
	var wid int64
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT id FROM helper_words WHERE learned_id = $1`, id).Scan(&wid))
	noErr(t, f.a.HelperDropWord(f.ctx, admin.ID, wid))
	if _, st, w, _, _ := f.learned("word", phrase); st != "withdrawn" || w != "admin" {
		t.Fatalf("dropped: %s %s", st, w)
	}
}

// TestHelperWatch: a word in use that does badly twice in its watch is taken
// back by itself and cools 30 days; a second time is for good; one the
// platform locked stays (ZS75, ZS76).
func TestHelperWatch(t *testing.T) {
	f := newLearnFix(t)
	const fees = "m.h.fees"
	word := f.learnWord("塑料袋钱")
	q := word + "在哪里设置"
	phrase := help.PhraseOf(q, nil)
	for i := 0; i < 3; i++ {
		u, m := f.staff(false, 0)
		f.taught(u, m, q, fees, "yes", "")
	}
	f.run()
	id, status, _, _, _ := f.learned("word", phrase)
	if status != "watch" {
		t.Fatalf("learned: %s", status)
	}
	// it led there, and they said 不是这个
	bad := func() {
		u, m := f.staff(false, 0)
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, entries, feedback, wrong, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/menu', $3, 'model', 'answer', $4, 'down', 'not_this', $5)`, u, m, word+"在哪", []string{fees}, uniq("net"))
		noErr(t, err)
	}
	bad()
	f.run()
	if _, st, _, _, _ := f.learned("word", phrase); st != "watch" {
		t.Fatalf("one bad: still in use, %s", st)
	}
	// locked: not taken back by itself
	admin := adminActor(t)
	_, err := f.a.HelperLearnedAct(f.ctx, admin.ID, id, "lock")
	noErr(t, err)
	bad()
	f.run()
	if _, st, _, _, _ := f.learned("word", phrase); st != "watch" {
		t.Fatalf("locked: %s", st)
	}
	_, err = f.a.HelperLearnedAct(f.ctx, admin.ID, id, "unlock")
	noErr(t, err)
	f.run()
	got, err := f.a.HelperLearnedOne(f.ctx, id)
	noErr(t, err)
	if got.Status != "withdrawn" || got.Why != "bad" || got.Withdrawals != 1 || got.Bad < 2 || got.CoolUntil == nil ||
		got.CoolUntil.Before(time.Now().Add(29*24*time.Hour)) || got.CoolUntil.After(time.Now().Add(31*24*time.Hour)) {
		t.Fatalf("two bad: taken back, 30 days: %+v", got.HelperLearned)
	}
	var words int
	noErr(t, f.a.DB.QueryRow(f.ctx, `SELECT count(*) FROM helper_words WHERE learned_id = $1`, id).Scan(&words))
	if words != 0 {
		t.Fatal("its word went with it")
	}
	// cooled, with its teachers' signs still there and no one against: learned again;
	// the second withdrawal is for good
	_, err = f.a.DB.Exec(f.ctx, `DELETE FROM helper_asks WHERE wrong = 'not_this' AND text_veiled = $1`, word+"在哪")
	noErr(t, err)
	_, err = f.a.DB.Exec(f.ctx, `UPDATE helper_learned SET cool_until = now() - interval '1 minute' WHERE id = $1`, id)
	noErr(t, err)
	f.run()
	if _, st, _, _, _ := f.learned("word", phrase); st != "watch" {
		t.Fatalf("cooled: learned again, %s", st)
	}
	_, err = f.a.DB.Exec(f.ctx, `UPDATE helper_learned SET status = 'withdrawn', withdrawals = 2, cool_until = now() - interval '1 minute' WHERE id = $1`, id)
	noErr(t, err)
	f.run()
	if _, st, _, _, _ := f.learned("word", phrase); st != "withdrawn" {
		t.Fatalf("withdrawn twice: never again by itself, %s", st)
	}
}

// TestHelperLearnOrder: five people of a phrase that finds several entries
// chose the second: it goes first, among what the search finds (ZS58).
func TestHelperLearnOrder(t *testing.T) {
	f := newLearnFix(t)
	q := f.learnWord("退货")
	found := help.FindIn(nil, "merchant", q, "zh", "", 12)
	if len(found) < 2 {
		t.Fatalf("%s finds several: %v", q, found)
	}
	want := found[1].E.ID
	for i := 0; i < 5; i++ {
		u, m := f.staff(false, 0)
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_picks (side, account_kind, account_id, merchant_id, lang, page, q_veiled, entry_id, rank, taught, net)
			VALUES ('merchant', 'staff', $1, $2, 'zh', '/merchant/orders', $3, $4, 2, 'yes', $5)`, u, m, q, want, uniq("net"))
		noErr(t, err)
	}
	f.run()
	_, status, why, _, entries := f.learned("order", help.PhraseOf(q, nil))
	if status != "watch" || len(entries) < 2 || entries[0] != want {
		t.Fatalf("the order: %s %s %v", status, why, entries)
	}
	if out := f.ask(q); len(out.Entries) == 0 || out.Entries[0] != want {
		t.Fatalf("the server's search puts it first: %+v", out)
	}
}
