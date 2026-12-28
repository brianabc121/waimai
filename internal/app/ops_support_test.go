package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 平台客服由程序接着回 (docs/OPS_API_DESIGN.md YY49, YY50): a key with
// "support" reads the platform's conversations and answers as the
// platform; a model's words say so, the first of them first; the customer
// asks for someone, the script hands over, an administrator answers: the
// key only reads it, till handed back or marked dealt with.
func TestOpsSupport(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"support"}})
	_, _, err := a.AdminSetOpsWebhook(ctx, admin, k.ID, "https://hooks.example.com/support", false, "password1")
	noErr(t, err)
	ann, _ := customer(t)
	party := fmt.Sprintf("c_%d", ann)
	annSays := func(text string) {
		t.Helper()
		_, err := a.ChatSend(ctx, party, app.PlatformParty, nil, app.ChatSendIn{Text: text, ClientID: uniq("p")})
		noErr(t, err)
	}
	annSays(fresh("退款还没到"))
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM support_threads WHERE party=$1`, party).Scan(&thread))
	heard := func() int {
		n := 0
		for _, d := range opsCallbacksOf(t, k.ID, "support.message") {
			if int64(d["thread_id"].(float64)) == thread {
				n++
			}
		}
		return n
	}
	if heard() != 1 {
		t.Fatalf("the key hears of it: %d", heard())
	}

	l, _, err := a.OpsSupportThreads(ctx, app.OpsSupportFilter{Unread: true})
	noErr(t, err)
	found := false
	for _, x := range l {
		found = found || x.ID == thread && x.Kind == "customer" && x.Unread == 1 && !x.Human
	}
	if !found {
		t.Fatalf("the key's list: %+v", l)
	}
	_, _, err = a.OpsSupportThreads(ctx, app.OpsSupportFilter{Status: "sideways"})
	wantCode(t, err, "VALIDATION")
	v, err := a.OpsSupportOf(ctx, thread, 0)
	noErr(t, err)
	if !v.CanWrite || len(v.Messages) != 1 || v.Messages[0].Sender != "customer" || v.Thread.Unread != 0 {
		t.Fatalf("the key reads it: %+v", v)
	}

	// a model answers twice: the first says it is one
	first, err := a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: fresh("退款一般三个工作日到账"), AI: true, ClientID: uniq("a")})
	noErr(t, err)
	second, err := a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: fresh("还有别的问题吗"), AI: true})
	noErr(t, err)
	exOf := func(id int64) map[string]any {
		var b []byte
		noErr(t, a.DB.QueryRow(ctx, `SELECT ex FROM support_messages WHERE id=$1`, id).Scan(&b))
		m := map[string]any{}
		_ = json.Unmarshal(b, &m)
		return m
	}
	if e := exOf(first.MessageID); e["ai"] != true || e["ai_first"] != true || e["api"] != true {
		t.Fatalf("the first: %v", e)
	}
	if e := exOf(second.MessageID); e["ai"] != true || e["ai_first"] != nil {
		t.Fatalf("the second: %v", e)
	}
	_, err = a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: "  "})
	wantCode(t, err, "VALIDATION")
	_, err = a.OpsSupportSend(ctx, k, 999999999999, app.OpsSupportIn{Body: "你好"})
	wantCode(t, err, "THREAD_NOT_FOUND")

	// ann asks for someone: the key only reads it, and does not hear of it
	annSays("转人工")
	_, err = a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: fresh("我来回答")})
	wantCode(t, err, "SUPPORT_HUMAN")
	if heard() != 1 {
		t.Fatalf("what is the people's is not the script's: %d", heard())
	}
	v, err = a.OpsSupportOf(ctx, thread, 0)
	noErr(t, err)
	if v.CanWrite || !v.Thread.Human || v.Thread.HumanWhy != "asked" || v.Thread.Unread != 1 {
		t.Fatalf("handed over, and still unread for the people: %+v", v.Thread)
	}
	hl, _, err := a.OpsSupportThreads(ctx, app.OpsSupportFilter{Human: "yes"})
	noErr(t, err)
	found = false
	for _, x := range hl {
		found = found || x.ID == thread
	}
	if !found {
		t.Fatal("the people's list")
	}
	noErr(t, a.AdminSupportHandback(ctx, admin, thread))
	_, err = a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: fresh("您好")})
	noErr(t, err)

	// an administrator answers: theirs from then on; marked dealt with, the script's again
	_, err = a.ChatSend(ctx, app.PlatformParty, party, &app.ChatStaff{ID: admin.ID, Name: "客服"}, app.ChatSendIn{Text: fresh("我是客服小王"), ClientID: uniq("s")})
	noErr(t, err)
	_, err = a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: fresh("您好")})
	wantCode(t, err, "SUPPORT_HUMAN")
	noErr(t, a.AdminResolveSupport(ctx, admin, party, true))
	_, err = a.OpsSupportSend(ctx, k, thread, app.OpsSupportIn{Body: fresh("还有问题随时说")})
	noErr(t, err)
	// the script hands one over
	noErr(t, a.OpsSupportHandoff(ctx, k, thread))
	v, err = a.OpsSupportOf(ctx, thread, 0)
	noErr(t, err)
	if v.Thread.HumanWhy != "script" {
		t.Fatalf("handed over by the script: %+v", v.Thread)
	}
	// the back office's page says so while a key may answer support
	d, err := a.AdminSupportChat(ctx, party)
	noErr(t, err)
	if d.APIHuman != "script" {
		t.Fatalf("the back office sees it handed over: %q", d.APIHuman)
	}
	sl, err := a.AdminSupport(ctx, app.SupportFilter{Q: annName(t, ann)})
	noErr(t, err)
	if !sl.API {
		t.Fatal("a key answers support")
	}
	noErr(t, a.AdminSupportHandback(ctx, admin, thread))
	d, err = a.AdminSupportChat(ctx, party)
	noErr(t, err)
	if d.APIHuman != "" {
		t.Fatalf("handed back: %q", d.APIHuman)
	}
	wantCode(t, a.OpsSupportHandoff(ctx, k, 999999999999), "THREAD_NOT_FOUND")
}

// annName is how the platform's list finds a customer: their number.
func annName(t *testing.T, id int64) string {
	t.Helper()
	var phone string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT phone FROM customers WHERE id=$1`, id).Scan(&phone))
	return phone
}
