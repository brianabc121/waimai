package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 运营号私聊, the third batch's first part (docs/OPS_API_DESIGN.md
// YY50–YY60): an account writes to a person first, twice at most before
// they answer; one person once a week by all the accounts, and not after
// they left one unanswered; those who said no, blocked it or reported one
// are not written to; so many a day; the person asks for someone and the
// back office answers; what a model wrote says so.

func opsSay(t *testing.T, k *app.OpsKey, chat int64, body string, ai bool) (*app.OpsChatSent, error) {
	t.Helper()
	return testApp.OpsSendChat(context.Background(), k, chat, app.OpsChatMsgIn{Body: body, ClientID: uniq("c"), AI: ai})
}

func personSays(t *testing.T, who, chat int64, body string) *app.SentDeal {
	t.Helper()
	out, err := testApp.SendOpsChat(context.Background(), who, chat, app.DealIn{Body: body, ClientID: uniq("p")})
	noErr(t, err)
	return out
}

// opsEvents are the system's notes of a chat as the person reads it.
func opsEvents(t *testing.T, who, chat int64) []string {
	t.Helper()
	v, err := testApp.PersonOpsChatOf(context.Background(), who, chat, 0)
	noErr(t, err)
	var out []string
	for _, m := range v.Messages {
		if m.Sender == "system" && m.Kind == "event" {
			var d struct {
				Event string `json:"event"`
			}
			_ = json.Unmarshal(m.Data, &d)
			out = append(out, d.Event)
		}
	}
	return out
}

func TestOpsChat(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	_, _, err := a.AdminSetOpsWebhook(ctx, admin, k.ID, "https://hooks.example.com/ops", false, "password1")
	noErr(t, err)
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	o2 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann := eater(t, s)

	// not to another account, nor to nobody
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: o2.Handle, Body: fresh("你好")})
	wantCode(t, err, "VALIDATION")
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: "nobody-" + word("h"), Body: fresh("你好")})
	wantCode(t, err, "PERSON_NOT_FOUND")
	// words only: no link
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handleOf(t, ann), Body: "看这里 https://example.com/x"})
	wantCode(t, err, "LINK_BLOCKED")

	first, err := a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: "@" + handleOf(t, ann), Body: fresh("你好，我是小编"), ClientID: uniq("c")})
	noErr(t, err)
	if first.ChatID == 0 || first.MessageID == 0 {
		t.Fatalf("written: %+v", first)
	}
	chat := first.ChatID
	// a second, then wait for them
	_, err = opsSay(t, k, chat, fresh("想问问你"), false)
	noErr(t, err)
	_, err = opsSay(t, k, chat, fresh("在吗"), false)
	wantCode(t, err, "OPS_CHAT_WAIT")
	// the same handle again is the same chat
	again, err := a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handleOf(t, ann), Body: fresh("在吗")})
	if err == nil || again != nil {
		t.Fatalf("the same chat, and still waiting: %+v", again)
	}
	wantCode(t, err, "OPS_CHAT_WAIT")

	// another account, while ann did not answer: no
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o2.ID, Handle: handleOf(t, ann), Body: fresh("你好")})
	wantCode(t, err, "OPS_CHAT_UNANSWERED")

	// ann sees it in her messages, reads and answers
	in, err := a.CustomerInbox(ctx, ann, nil)
	noErr(t, err)
	var row *app.InboxRow
	for _, r := range in.Rows {
		if r.Kind == app.InboxOps && r.ID == chat {
			row = r
		}
	}
	if row == nil || row.Ops == nil || row.Unread != 2 || row.Ops.Other.Name != o.Name {
		t.Fatalf("ann's inbox: %+v", row)
	}
	if row.Presence != nil {
		t.Fatal("an account is not shown online")
	}
	v, err := a.PersonOpsChatOf(ctx, ann, chat, 0)
	noErr(t, err)
	if v.Kind != "ops" || !v.Open || v.Human {
		t.Fatalf("ann's view: %+v", v.DealView)
	}
	answer := personSays(t, ann, chat, fresh("你好呀"))
	// the key hears of it: which chat and message, never the words
	cbs := opsCallbacksOf(t, k.ID, "ops.chat.message")
	if len(cbs) != 1 || int64(cbs[0]["chat_id"].(float64)) != chat || int64(cbs[0]["message_id"].(float64)) != answer.ID {
		t.Fatalf("the callback: %+v", cbs)
	}
	if _, has := cbs[0]["body"]; has {
		t.Fatal("no words in a callback")
	}
	// the key's list: what ann wrote is unread till it reads the chat
	l, _, err := a.OpsChats(ctx, k, app.OpsChatFilter{Unread: true})
	noErr(t, err)
	found := false
	for _, x := range l {
		if x.ID == chat {
			found = x.Unread == 1 && x.Answered && x.FirstBy == "ops" && x.Person.Handle == handleOf(t, ann) && x.LastBy == "person"
		}
	}
	if !found {
		t.Fatalf("the key's unread: %+v", l)
	}
	cv, err := a.OpsChatOf(ctx, k, chat, 0)
	noErr(t, err)
	if !cv.CanWrite || cv.Chat.Unread != 0 || len(cv.Messages) != 3 {
		t.Fatalf("the key reads it: %+v", cv.Chat)
	}
	l, _, err = a.OpsChats(ctx, k, app.OpsChatFilter{Unread: true})
	noErr(t, err)
	for _, x := range l {
		if x.ID == chat {
			t.Fatal("read now")
		}
	}
	// answered: it writes on
	_, err = opsSay(t, k, chat, fresh("谢谢回复"), false)
	noErr(t, err)

	// a model writes: the first time it says so first, to ann
	ai, err := opsSay(t, k, chat, fresh("AI 回答"), true)
	noErr(t, err)
	_, err = opsSay(t, k, chat, fresh("AI 再回答"), true)
	noErr(t, err)
	if ev := opsEvents(t, ann, chat); len(ev) != 1 || ev[0] != "ops_ai" {
		t.Fatalf("one note of the AI: %v", ev)
	}
	v, err = a.PersonOpsChatOf(ctx, ann, chat, 0)
	noErr(t, err)
	for _, m := range v.Messages {
		if m.ID == ai.MessageID && string(m.Data) != `{"ai": true}` && string(m.Data) != `{"ai":true}` {
			t.Fatalf("marked a model's: %s", m.Data)
		}
	}

	// ann asks for someone: the key only reads it, the back office answers
	personSays(t, ann, chat, "请帮我转人工")
	if ev := opsEvents(t, ann, chat); len(ev) != 2 || ev[1] != "ops_human" {
		t.Fatalf("handed over: %v", ev)
	}
	if n := len(opsCallbacksOf(t, k.ID, "ops.chat.message")); n != 1 {
		t.Fatalf("the script does not hear of what is the back office's: %d", n)
	}
	_, err = opsSay(t, k, chat, fresh("我来回答"), false)
	wantCode(t, err, "OPS_CHAT_HUMAN")
	cv, err = a.OpsChatOf(ctx, k, chat, 0)
	noErr(t, err)
	if cv.CanWrite || !cv.Chat.Human || cv.Chat.HumanWhy != "asked" {
		t.Fatalf("the key sees it handed over: %+v", cv.Chat)
	}
	hl, _, err := a.AdminOpsChats(ctx, app.OpsChatFilter{Human: "yes", AccountID: o.ID})
	noErr(t, err)
	if len(hl) != 1 || hl[0].ID != chat || hl[0].Unread != 1 {
		t.Fatalf("the back office's: %d %+v", len(hl), hl[0])
	}
	av, err := a.AdminOpsChat(ctx, chat, 0)
	noErr(t, err)
	if !av.CanWrite || av.Chat.Unread != 0 {
		t.Fatalf("the back office reads it: %+v", av.Chat)
	}
	_, err = a.AdminOpsChatSend(ctx, admin, chat, app.OpsChatMsgIn{Body: fresh("您好，我是平台的同事"), ClientID: uniq("a")})
	noErr(t, err)
	noErr(t, a.AdminOpsChatHandback(ctx, admin, chat))
	_, err = opsSay(t, k, chat, fresh("脚本接着回"), false)
	noErr(t, err)
	// the script hands one over too
	noErr(t, a.OpsChatHandoff(ctx, k, chat))
	cv, err = a.OpsChatOf(ctx, k, chat, 0)
	noErr(t, err)
	if cv.Chat.HumanWhy != "script" {
		t.Fatalf("handed over by the script: %+v", cv.Chat)
	}
	noErr(t, a.AdminOpsChatHandback(ctx, admin, chat))

	// a week: another account writes to ann first then
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o2.ID, Handle: handleOf(t, ann), Body: fresh("你好")})
	wantCode(t, err, "OPS_CHAT_RECENT")
	_, err = a.DB.Exec(ctx, `UPDATE ops_chats SET created_at = now() - interval '8 days' WHERE thread_id=$1`, chat)
	noErr(t, err)
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o2.ID, Handle: handleOf(t, ann), Body: fresh("你好")})
	noErr(t, err)

	// a key that does not reach the account sees nothing of it
	k2, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{o2.ID}})
	_, err = a.OpsChatOf(ctx, k2, chat, 0)
	wantCode(t, err, "CHAT_NOT_FOUND")
	_, err = opsSay(t, k2, chat, fresh("你好"), false)
	wantCode(t, err, "CHAT_NOT_FOUND")
	l, _, err = a.OpsChats(ctx, k2, app.OpsChatFilter{})
	noErr(t, err)
	for _, x := range l {
		if x.AccountID != o2.ID {
			t.Fatalf("only its account's: %+v", x)
		}
	}

	// ann blocks the account: it writes no more there
	noErr(t, a.BlockOpsChat(ctx, ann, chat, true))
	_, err = opsSay(t, k, chat, fresh("你好"), false)
	wantCode(t, err, "DEAL_BLOCKED")
	noErr(t, a.BlockOpsChat(ctx, ann, chat, false))
}

// Who is not written to first, and so many a day.
func TestOpsChatRefused(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.ChatDay = 1 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	o2 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	bob, cat, dan, eve := eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	start := func(as int64, who int64) (*app.OpsChatSent, error) {
		return a.OpsStartChat(ctx, k, app.OpsChatIn{As: as, Handle: handleOf(t, who), Body: fresh("你好")})
	}

	// a day: one an account
	c, err := start(o.ID, bob)
	noErr(t, err)
	_, err = start(o.ID, cat)
	wantCode(t, err, "OPS_LIMIT")

	// cat said no to the accounts
	no := false
	_, err = a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, OpsOK: &no})
	noErr(t, err)
	_, err = start(o2.ID, cat)
	wantCode(t, err, "OPS_TURNED_OFF")

	// bob reports its message as harassment: no account writes to him first for 90 days
	noErr(t, a.ReportHire(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "deal", ID: c.MessageID, Reason: "harass"}))
	_, err = a.DB.Exec(ctx, `UPDATE ops_chats SET created_at = now() - interval '40 days' WHERE thread_id=$1`, c.ChatID)
	noErr(t, err)
	_, err = start(o2.ID, bob)
	wantCode(t, err, "OPS_CHAT_NO")

	// dan blocked the account (from anywhere): it does not find him
	_, err = a.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1, $2)`, dan, o2.ID)
	noErr(t, err)
	_, err = start(o2.ID, dan)
	wantCode(t, err, "PERSON_NOT_FOUND")

	// dan said no after it wrote first: it writes no more where it began
	opsRules(t, nil)
	c2, err := start(o2.ID, eve)
	noErr(t, err)
	_, err = a.SavePrivacy(ctx, eve, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, OpsOK: &no})
	noErr(t, err)
	_, err = opsSay(t, k, c2.ChatID, fresh("你好"), false)
	wantCode(t, err, "OPS_TURNED_OFF")

	// one who comes to the account: its own chat, which counts in nothing
	id, err := a.StartOpsChat(ctx, eve, o.Handle)
	noErr(t, err)
	again, err := a.StartOpsChat(ctx, eve, o.Handle)
	noErr(t, err)
	if id.ID == 0 || again.ID != id.ID {
		t.Fatalf("one chat: %+v %+v", id, again)
	}
	if _, err := a.StartOpsChat(ctx, eve, handleOf(t, dan)); err == nil {
		t.Fatal("only an account's page begins one here")
	}
	// nothing written: not on her list
	in, err := a.CustomerInbox(ctx, eve, nil)
	noErr(t, err)
	for _, r := range in.Rows {
		if r.Kind == app.InboxOps && r.ID == id.ID {
			t.Fatal("nothing written yet")
		}
	}
	personSays(t, eve, id.ID, fresh("你们是谁"))
	// she said no to them, but she came: it answers
	_, err = opsSay(t, k, id.ID, fresh("我们是平台的运营号"), false)
	noErr(t, err)
	var first string
	noErr(t, a.DB.QueryRow(ctx, `SELECT first_by FROM ops_chats WHERE thread_id=$1`, id.ID).Scan(&first))
	if first != "person" {
		t.Fatalf("she began it: %s", first)
	}
	// the platform's numbers: 0 to 5 before an answer
	r, err := a.OpsRulesOf(ctx)
	noErr(t, err)
	r.ChatFirst = 0
	_, err = a.AdminSaveOpsRules(ctx, opsAdmin(t), r)
	wantCode(t, err, "VALIDATION")

	inboxShaken(t, eve, app.InboxOps)
}
