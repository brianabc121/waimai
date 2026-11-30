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

// TestChatTranslate: in a store's chat and in support, what the other side
// wrote in another language gets a line in the reader's language, made once
// in the background (docs/IM_UX_DESIGN.md §6.13); the writer, a reader of
// the same language and a page that asks for none get none.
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
	tr := &tagTranslator{}
	was := a.Translator
	a.Translator = tr
	t.Cleanup(func() { a.Translator = was; set("") })
	ctx := context.Background()
	mine := "/customer/im/" + bIM + "/messages"
	desk := "/merchant/branches/" + bid + "/im/" + cIM + "/messages"
	if l := cust.want(200, "", "POST", "/customer/chats/login", nil); l["translate"] != true {
		t.Fatalf("the page may translate: %v", l)
	}

	// the customer's page is in Chinese, the desk reads English
	cust.want(200, "", "POST", mine+"?lang=zh", map[string]any{"text": "可以少放辣吗", "client_id": "t1"})
	last := func(c *client, path string) map[string]any {
		t.Helper()
		page := wire(t, c.want(200, "", "GET", path, nil))
		return page[len(page)-1]
	}
	if m := last(owner, desk+"?tl=en"); m["tr"] != nil {
		t.Fatalf("translated before the worker ran: %v", m)
	}
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if m := last(owner, desk+"?tl=en"); m["tr"] != "en:可以少放辣吗" {
		t.Fatalf("the desk's translation: %v", m)
	}
	// fetched again by itself, as a page does when told it changed
	if m := last(owner, desk+"?tl=en&id=t1"); m["tr"] != "en:可以少放辣吗" {
		t.Fatalf("one message: %v", m)
	}
	calls := tr.calls
	// once made, it is not made again; the writer, the other Chinese script and no tl get none
	if m := last(owner, desk+"?tl=en"); m["tr"] == nil || tr.calls != calls {
		t.Fatalf("made again: %d", tr.calls)
	}
	if m := last(cust, mine+"?tl=en"); m["tr"] != nil {
		t.Fatalf("the writer got a translation: %v", m)
	}
	if m := last(owner, desk+"?tl=zh-Hant"); m["tr"] != nil {
		t.Fatalf("between the Chinese scripts: %v", m)
	}
	if m := last(owner, desk); m["tr"] != nil {
		t.Fatalf("a page that asked for none: %v", m)
	}

	// the store answers in English; the customer reads Chinese
	owner.want(200, "", "POST", desk+"?lang=en", map[string]any{"text": "Sure, mild it is", "client_id": "t2"})
	last(cust, mine+"?tl=zh")
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if m := last(cust, mine+"?tl=zh"); m["tr"] != "zh:Sure, mild it is" {
		t.Fatalf("the customer's translation: %v", m)
	}

	// support: the platform reads English
	cust.want(200, "", "POST", "/customer/im/p_1/messages?lang=zh", map[string]any{"text": "我的券不见了"})
	last(admin, "/admin/support/"+cIM+"/messages?tl=en")
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if m := last(admin, "/admin/support/"+cIM+"/messages?tl=en"); m["tr"] != "en:我的券不见了" {
		t.Fatalf("support's translation: %v", m)
	}
}
