package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 运营号私聊商家 (docs/OPS_API_DESIGN.md YY51, YY52, YY56): an account
// writes to a store in the store's chat, twice at most before someone at
// the store answers; a store once a week by all the accounts, not after it
// left one unanswered; the store sees the account's tag, no number, and
// the key hears of the store's answers.
func TestOpsStoreChat(t *testing.T) {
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
	owner := userByLogin(t, s.ownerName)
	storeSays := func(to int64, text string) {
		t.Helper()
		_, err := a.ChatSend(ctx, app.StoreChatParty(s.branchID), fmt.Sprintf("c_%d", to), &app.ChatStaff{ID: owner.ID, Name: "店长"},
			app.ChatSendIn{Text: text, ClientID: uniq("s")})
		noErr(t, err)
	}

	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: "no-such-store-" + word("s"), Body: fresh("你好")})
	wantCode(t, err, "STORE_NOT_FOUND")
	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: s.slug, Body: "看 https://example.com/x"})
	wantCode(t, err, "LINK_BLOCKED")
	first, err := a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: s.slug, Body: fresh("老板好，我是平台的小编"), ClientID: uniq("c")})
	noErr(t, err)
	chat := first.ChatID
	if chat == 0 || first.MessageID == 0 {
		t.Fatalf("written: %+v", first)
	}
	_, err = a.OpsSendStoreChat(ctx, k, chat, app.OpsChatMsgIn{Body: fresh("想问问新品"), AI: true})
	noErr(t, err)
	_, err = a.OpsSendStoreChat(ctx, k, chat, app.OpsChatMsgIn{Body: fresh("在吗")})
	wantCode(t, err, "OPS_CHAT_WAIT")
	again, err := a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: s.slug, Body: fresh("在吗")})
	if again != nil {
		t.Fatalf("the same chat, still waiting: %+v", again)
	}
	wantCode(t, err, "OPS_CHAT_WAIT")
	// another account, while the store did not answer
	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o2.ID, Store: s.slug, Body: fresh("你好")})
	wantCode(t, err, "OPS_CHAT_UNANSWERED")

	// the store sees the account's tag, and no number
	chats, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{})
	noErr(t, err)
	var row *app.ChatThread
	for i := range chats {
		if chats[i].ID == chat {
			row = &chats[i]
		}
	}
	if row == nil || !row.Ops || row.PhoneTail != "" || row.Unread != 2 {
		t.Fatalf("the store's list: %+v", row)
	}
	with, err := a.StoreChatWith(ctx, s.branchID, o.ID, nil)
	noErr(t, err)
	if !with.Ops || with.Phone != "" {
		t.Fatalf("the store's pane: %+v", with)
	}
	card, err := a.CustomerCardOf(ctx, s.branchID, o.ID, app.CardFrom{From: "chat"}, "zh")
	noErr(t, err)
	if card.Ops == nil {
		t.Fatalf("the store's card of it: %+v", card)
	}

	// the store answers: the key hears, reads it, writes on
	storeSays(o.ID, fresh("你好，新品是芒果茶"))
	cbs := opsCallbacksOf(t, k.ID, "ops.chat.message")
	if len(cbs) != 1 || int64(cbs[0]["chat_id"].(float64)) != chat || cbs[0]["with"] != "store" {
		t.Fatalf("the callback: %+v", cbs)
	}
	l, _, err := a.OpsStoreChats(ctx, k, app.OpsChatFilter{Unread: true})
	noErr(t, err)
	found := false
	for _, x := range l {
		found = found || x.ID == chat && x.Unread == 1 && x.Answered && x.Store.Slug == s.slug && x.LastBy == "store"
	}
	if !found {
		t.Fatalf("the key's unread: %+v", l)
	}
	v, err := a.OpsStoreChatOf(ctx, k, chat, 0)
	noErr(t, err)
	if len(v.Messages) != 3 || v.Messages[0].Sender != "account" || !v.Messages[1].AI || v.Messages[2].Sender != "store" || !v.CanWrite {
		t.Fatalf("the key reads it: %+v", v)
	}
	l, _, err = a.OpsStoreChats(ctx, k, app.OpsChatFilter{Unread: true})
	noErr(t, err)
	for _, x := range l {
		if x.ID == chat {
			t.Fatal("read now")
		}
	}
	_, err = a.OpsSendStoreChat(ctx, k, chat, app.OpsChatMsgIn{Body: fresh("谢谢老板")})
	noErr(t, err)

	// a week: another account then
	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o2.ID, Store: s.slug, Body: fresh("你好")})
	wantCode(t, err, "OPS_CHAT_RECENT")
	_, err = a.DB.Exec(ctx, `UPDATE ops_store_chats SET created_at = now() - interval '8 days' WHERE thread_id=$1`, chat)
	noErr(t, err)
	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o2.ID, Store: s.slug, Body: fresh("你好")})
	noErr(t, err)

	// a key that does not reach the account
	k2, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{o2.ID}})
	_, err = a.OpsStoreChatOf(ctx, k2, chat, 0)
	wantCode(t, err, "CHAT_NOT_FOUND")
	_, err = a.OpsSendStoreChat(ctx, k2, chat, app.OpsChatMsgIn{Body: fresh("你好")})
	wantCode(t, err, "CHAT_NOT_FOUND")

	// the store blocks the account; a store that closed its chat
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_blocks (branch_id, customer_id) VALUES ($1, $2)`, s.branchID, o.ID)
	noErr(t, err)
	_, err = a.OpsSendStoreChat(ctx, k, chat, app.OpsChatMsgIn{Body: fresh("你好")})
	wantCode(t, err, "CHAT_BLOCKED")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET chat_enabled=false WHERE id=$1`, s.branchID)
	noErr(t, err)
	o3 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o3.ID, Store: s.slug, Body: fresh("你好")})
	wantCode(t, err, "CHAT_CLOSED")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET chat_enabled=true WHERE id=$1`, s.branchID)
	noErr(t, err)
}

// The first ones a day count people and stores together.
func TestOpsStoreChatLimit(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.ChatDay = 1 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann := eater(t, s)
	_, err := a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: s.slug, Body: fresh("你好")})
	noErr(t, err)
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handleOf(t, ann), Body: fresh("你好")})
	wantCode(t, err, "OPS_LIMIT")
	// nothing sent, nothing on the store's list
	opsRules(t, func(r *app.OpsRules) { r.ChatDay = 5 })
	s2, _ := opsPlace(t)
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_blocks (branch_id, customer_id) VALUES ($1, $2)`, s2.branchID, o.ID)
	noErr(t, err)
	_, err = a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: s2.slug, Body: fresh("你好")})
	wantCode(t, err, "CHAT_BLOCKED")
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s2.branchID, o.ID).Scan(&n))
	if n != 0 {
		t.Fatalf("no conversation of nothing: %d", n)
	}
}
