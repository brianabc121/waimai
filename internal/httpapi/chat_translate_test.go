package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// tagTranslator "translates" by putting the language in front.
type tagTranslator struct{ calls int }

func (*tagTranslator) Name() string { return "tag" }
func (t *tagTranslator) Translate(_ context.Context, _, to string, texts []string) ([]string, error) {
	t.calls++
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = to + ":" + s
	}
	return out, nil
}

// TestChatTranslate: in a store's chat and in support nothing is translated
// by itself; as in WeChat, the reader asks for one message of the other
// side's ("translate" in its menu), it is made once in the background, and
// from then on that side reads it with the line in its language
// (docs/IM_UX_DESIGN.md §6.13). The writer, a reader of the same language and
// a page that asks for none get none.
func TestChatTranslate(t *testing.T) {
	f := newFixture(t)
	a.IM = nil
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	set := func(v string) {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": v}})
	}
	keepIntegrations(t)
	set("own")
	ctx := context.Background()
	// jobs waiting from before (a new store's catalog translation) go first, so
	// that what the translator is asked below is this test's alone
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	tr := &tagTranslator{}
	was := a.Translator
	a.Translator = tr
	t.Cleanup(func() { a.Translator = was; set("") })
	mine := "/customer/im/" + bIM + "/messages"
	desk := "/merchant/branches/" + bid + "/im/" + cIM + "/messages"
	if l := cust.want(200, "", "POST", "/customer/chats/login", nil); l["translate"] != true {
		t.Fatalf("the page may translate: %v", l)
	}
	last := func(c *client, path string) map[string]any {
		t.Helper()
		page := wire(t, c.want(200, "", "GET", path, nil))
		return page[len(page)-1]
	}
	run := func() {
		t.Helper()
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	into := func(lang string) map[string]any { return map[string]any{"lang": lang} }

	// the customer's page is in Chinese, the desk reads English: reading translates nothing
	cust.want(200, "", "POST", mine+"?lang=zh", map[string]any{"text": "可以少放辣吗", "client_id": "t1"})
	last(owner, desk+"?tl=en")
	run()
	var kept string
	if err := a.DB.QueryRow(ctx, `SELECT tr::text FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.customer_id=$1 AND t.branch_id=$2 AND m.client_msg_id='t1'`, custID, f.branchID).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if m := last(owner, desk+"?tl=en"); m["tr"] != nil || kept != "{}" || tr.calls != 0 {
		t.Fatalf("translated without being asked: %s %d %v", kept, tr.calls, m)
	}
	// the desk asks for it: made in the background, then there whenever the desk reads
	if st := owner.want(200, "", "POST", desk+"/t1/translate", into("en")); st["pending"] != true || st["tr"] != nil {
		t.Fatalf("asked: %v", st)
	}
	run()
	if m := last(owner, desk+"?tl=en"); m["tr"] != "en:可以少放辣吗" {
		t.Fatalf("the desk's translation: %v", m)
	}
	// fetched again by itself, as a page does when told it changed
	if m := last(owner, desk+"?tl=en&id=t1"); m["tr"] != "en:可以少放辣吗" {
		t.Fatalf("one message: %v", m)
	}
	calls := tr.calls
	// asked again, it is not made again
	if st := owner.want(200, "", "POST", desk+"/t1/translate", into("en")); st["tr"] != "en:可以少放辣吗" || st["pending"] != nil || tr.calls != calls {
		t.Fatalf("made again: %d %v", tr.calls, st)
	}
	// the writer may not ask for their own words; the other Chinese script needs none; no tl shows none
	cust.want(404, "NOT_FOUND", "POST", mine+"/t1/translate", into("en"))
	if st := owner.want(200, "", "POST", desk+"/t1/translate", into("zh-Hant")); len(st) != 0 {
		t.Fatalf("between the Chinese scripts: %v", st)
	}
	owner.want(422, "VALIDATION", "POST", desk+"/t1/translate", into("xx"))
	if m := last(owner, desk+"?tl=zh-Hant"); m["tr"] != nil {
		t.Fatalf("between the Chinese scripts: %v", m)
	}
	if m := last(owner, desk); m["tr"] != nil {
		t.Fatalf("a page that asked for none: %v", m)
	}

	// the store answers in English; the customer reads Chinese and asks
	owner.want(200, "", "POST", desk+"?lang=en", map[string]any{"text": "Sure, mild it is", "client_id": "t2"})
	run()
	if m := last(cust, mine+"?tl=zh"); m["tr"] != nil {
		t.Fatalf("translated without being asked: %v", m)
	}
	cust.want(200, "", "POST", mine+"/t2/translate", into("zh"))
	run()
	if m := last(cust, mine+"?tl=zh"); m["tr"] != "zh:Sure, mild it is" {
		t.Fatalf("the customer's translation: %v", m)
	}
	// a recalled message is not translated
	owner.want(200, "", "POST", desk+"?lang=en", map[string]any{"text": "Wrong chat", "client_id": "t3"})
	owner.want(200, "", "POST", desk+"/t3/recall", nil)
	cust.want(404, "NOT_FOUND", "POST", mine+"/t3/translate", into("zh"))

	// support: the platform reads English and asks
	cust.want(200, "", "POST", "/customer/im/p_1/messages?lang=zh", map[string]any{"text": "我的券不见了", "client_id": "t4"})
	run()
	if m := last(admin, "/admin/support/"+cIM+"/messages?tl=en"); m["tr"] != nil {
		t.Fatalf("translated without being asked: %v", m)
	}
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages/t4/translate", into("en"))
	run()
	if m := last(admin, "/admin/support/"+cIM+"/messages?tl=en"); m["tr"] != "en:我的券不见了" {
		t.Fatalf("support's translation: %v", m)
	}
}

// downTranslator fails every time.
type downTranslator struct{}

func (downTranslator) Name() string { return "down" }
func (downTranslator) Translate(context.Context, string, string, []string) ([]string, error) {
	return nil, fmt.Errorf("the translator is down")
}

// review 58fcf7d M25: when the last try to translate fails, the message is
// no longer "being translated": tapping "translate" orders it again.
func TestChatTranslateGivesUp(t *testing.T) {
	f := newFixture(t)
	a.IM = nil
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	set := func(v string) {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": v}})
	}
	keepIntegrations(t)
	set("own")
	ctx := context.Background()
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	was := a.Translator
	a.Translator = downTranslator{}
	t.Cleanup(func() { a.Translator = was; set("") })
	desk := "/merchant/branches/" + bid + "/im/" + fmt.Sprintf("c_%d", custID) + "/messages"
	cust.want(200, "", "POST", "/customer/im/b_"+bid+"/messages?lang=zh", map[string]any{"text": "能开发票吗", "client_id": "g1"})
	kept := func() string {
		t.Helper()
		var s string
		if err := a.DB.QueryRow(ctx, `SELECT tr::text FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
			WHERE t.customer_id=$1 AND t.branch_id=$2 AND m.client_msg_id='g1'`, custID, f.branchID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if st := owner.want(200, "", "POST", desk+"/g1/translate", map[string]any{"lang": "en"}); st["pending"] != true {
		t.Fatalf("asked: %v", st)
	}
	// the first try fails: it is tried again later, still "being made"
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if s := kept(); s != `{"en": ""}` {
		t.Fatalf("after one failure: %s", s)
	}
	// the last try fails too: the mark goes
	if _, err := a.DB.Exec(ctx, `UPDATE jobs SET attempts = 4, run_at = now() WHERE kind='chat_tr' AND status='pending'
		AND payload::text LIKE '%"en"%'`); err != nil {
		t.Fatal(err)
	}
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if s := kept(); s != "{}" {
		t.Fatalf("after the last try: %s", s)
	}
	// asked again: ordered again
	var before int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='chat_tr' AND status='pending'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", desk+"/g1/translate", map[string]any{"lang": "en"})
	var after int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='chat_tr' AND status='pending'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before+1 {
		t.Fatalf("asked again: %d jobs, were %d", after, before)
	}
}
