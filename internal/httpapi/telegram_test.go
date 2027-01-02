package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The routes of 聊天和 Telegram 互通 (docs/TELEGRAM_DESIGN.md): who may do
// what; the rules themselves are tested in internal/app/telegram_test.go.
func TestTelegramOverHTTP(t *testing.T) {
	ctx := context.Background()
	num := time.Now().UnixNano() / 1e6 % 1e10
	token := fmt.Sprintf("%d:%s", num, strings.Repeat("Qw8_-", 7))
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = true
		switch {
		case !strings.Contains(r.URL.Path, token):
			w.WriteHeader(401)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
			return
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			out = map[string]any{"id": num, "is_bot": true, "first_name": "B", "username": fmt.Sprintf("b%d_bot", num)}
		case strings.HasSuffix(r.URL.Path, "/getWebhookInfo"):
			out = map[string]any{"url": ""}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": out})
	}))
	defer tg.Close()
	api, base := a.TelegramAPI, a.PublicBaseURL
	a.TelegramAPI, a.PublicBaseURL = tg.URL, "https://hippo.test"
	defer func() { a.TelegramAPI, a.PublicBaseURL = api, base }()

	anon, ann, bob := newClient(t), verifiedCustomer(t), verifiedCustomer(t)
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/telegram", nil)
	home := ann.want(200, "", "GET", "/customer/telegram?lang=zh", nil)
	if home["on"] != true || home["bot"] != nil {
		t.Fatalf("before: %v", home)
	}
	ann.want(422, "TG_BAD_TOKEN", "POST", "/customer/telegram/check", map[string]any{"token": "x"})
	ann.want(200, "", "POST", "/customer/telegram/check", map[string]any{"token": token})
	ann.want(200, "", "POST", "/customer/telegram/connect", map[string]any{"token": token})
	bob.want(409, "TG_BOT_TAKEN", "POST", "/customer/telegram/check", map[string]any{"token": token})
	home = ann.want(200, "", "GET", "/customer/telegram", nil)
	if s := fmt.Sprint(home); strings.Contains(s, "Qw8") || strings.Contains(s, "hook") {
		t.Fatalf("the key shows: %s", s)
	}
	ann.want(200, "", "PUT", "/customer/telegram", map[string]any{"greeting": "在的"})
	ann.want(200, "", "POST", "/customer/telegram/links", map[string]any{"remark": "表哥"})
	if l := ann.want(200, "", "GET", "/customer/telegram/links", nil)["links"].([]any); len(l) != 1 {
		t.Fatalf("links: %v", l)
	}
	ann.want(409, "TG_NO_MANAGER", "POST", "/customer/telegram/setup", nil)

	// Telegram writes: without our header, with its own
	var key, secret string
	if err := a.DB.QueryRow(ctx, `SELECT hook_key, hook_secret FROM telegram_bots WHERE bot_user_id=$1`, num).Scan(&key, &secret); err != nil {
		t.Fatal(err)
	}
	hook := func(at, word string, id int) int {
		t.Helper()
		body := fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"from":{"id":5551,"first_name":"Zoe"},"chat":{"id":5551,"type":"private"},"text":"hello"}}`, id, id)
		r, _ := http.NewRequest("POST", server.URL+"/api/v1/telegram/"+at, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", word)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if a, b, c := hook(key, "no", 1), hook("nobody", secret, 1), hook("manager", secret, 1); a != 404 || b != 404 || c != 404 {
		t.Fatalf("anybody writes: %d %d %d", a, b, c)
	}
	if st := hook(key, secret, 1); st != 200 {
		t.Fatalf("Telegram writes: %d", st)
	}
	l := ann.want(200, "", "GET", "/customer/telegram/chats?box=strangers", nil)["chats"].([]any)
	if len(l) != 1 || l[0].(map[string]any)["text"] != "hello" {
		t.Fatalf("who wrote: %v", l)
	}
	at := fmt.Sprintf("/customer/telegram/chats/%d", int64(l[0].(map[string]any)["id"].(float64)))
	bob.want(404, "NOT_FOUND", "GET", at, nil)
	bob.want(404, "NOT_FOUND", "POST", at+"/messages", map[string]any{"kind": "text", "body": "x"})
	ann.want(200, "", "POST", at+"/read", map[string]any{})
	m := ann.want(200, "", "POST", at+"/messages", map[string]any{"kind": "text", "body": "hi", "client_id": "1"})["message"].(map[string]any)
	ann.want(200, "", "PATCH", at, map[string]any{"remark": "佐伊", "contact": true})
	ann.want(200, "", "POST", at+"/mark", nil)
	if v := ann.want(200, "", "GET", at+"?lang=zh", nil); v["name"] != "佐伊" || v["bot_state"] != "on" {
		t.Fatalf("the conversation: %v", v)
	}
	ann.want(200, "", "POST", fmt.Sprintf("%s/messages/%d/recall", at, int64(m["id"].(float64))), nil)
	ann.want(200, "", "POST", at+"/report", map[string]any{"reason": "fraud"})
	anon.want(404, "NOT_FOUND", "GET", "/tg-files/nothing", nil)
	anon.want(404, "NOT_FOUND", "GET", "/telegram-link/nothing-at-all", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/telegram-link/nothing-at-all", nil)

	// a store: who answers the chat reads, who sets it up connects
	f := newFixture(t)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	p := fmt.Sprintf("/merchant/branches/%d/telegram", f.branchID)
	cashier.want(200, "", "GET", p, nil)
	cashier.want(200, "", "GET", p+"/chats", nil)
	kitchen.want(403, "FORBIDDEN", "GET", p+"/chats", nil)
	cashier.want(403, "FORBIDDEN", "POST", p+"/check", map[string]any{"token": token})
	cashier.want(403, "FORBIDDEN", "DELETE", p, nil)
	owner.want(409, "TG_BOT_TAKEN", "POST", p+"/check", map[string]any{"token": token})
	if b := cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/badges?parts=chat", f.branchID), nil); b["chat"].(map[string]any)["telegram_unread"].(float64) != 0 {
		t.Fatalf("the badge: %v", b)
	}

	// the platform
	admin := adminClient(t)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/telegram", nil)
	admin.want(403, "FORBIDDEN", "GET", p+"/chats", nil)
	if v := admin.want(200, "", "GET", "/admin/telegram", nil); v["hook"] != true {
		t.Fatalf("the platform's page: %v", v)
	}
	admin.want(200, "", "PUT", "/admin/telegram", map[string]any{"stores_on": true})
	admin.want(422, "TG_BAD_TOKEN", "PUT", "/admin/telegram/manager", map[string]any{"token": "x"})
	if l := admin.want(200, "", "GET", "/admin/telegram/bots?q="+fmt.Sprintf("b%d_bot", num), nil)["bots"].([]any); len(l) != 1 || strings.Contains(fmt.Sprint(l), "Qw8") {
		t.Fatalf("the bots: %v", l)
	}
	reps := admin.want(200, "", "GET", "/admin/telegram/reports", nil)["reports"].([]any)
	admin.want(200, "", "POST", fmt.Sprintf("/admin/telegram/reports/%d/close", int64(reps[0].(map[string]any)["id"].(float64))), map[string]any{"result": "ban"})
	admin.want(200, "", "GET", "/admin/telegram/bans", nil)
	admin.want(200, "", "DELETE", "/admin/telegram/bans/5551", nil)
	ann.want(200, "", "DELETE", "/customer/telegram", nil)
	if st := hook(key, secret, 2); st != 404 {
		t.Fatalf("after it is off: %d", st)
	}
}
