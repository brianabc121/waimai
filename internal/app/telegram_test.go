package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/telegram"
)

// 聊天和 Telegram 互通 (docs/TELEGRAM_DESIGN.md): the Bot API played by a
// server of the test, and every rule of sending and receiving tried on it.

type teleCall struct {
	token, method string
	p             map[string]any
}

type teleFakeBot struct {
	id       int64
	username string
	manage   bool
	hook     string
	updates  []map[string]any
}

// teleFake is Telegram.
type teleFake struct {
	t     *testing.T
	url   string
	mu    sync.Mutex
	bots  map[string]*teleFakeBot
	files map[string][]byte
	calls []teleCall
	next  int64
	// answer: what a request gets instead of its answer; 0 as usual, -1 no answer at all
	answer func(c teleCall) (code int, desc string, retry int)
	// during: what happens here while a file is being fetched
	during func()
}

// teleApp is an app of the test's own that talks to a Telegram of its own.
func teleApp(t *testing.T) (*app.App, *teleFake) {
	t.Helper()
	need(t)
	ctx := context.Background()
	f := &teleFake{t: t, bots: map[string]*teleFakeBot{}, files: map[string][]byte{}, next: 500}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	// what the tests before left behind
	_, err := testApp.DB.Exec(ctx, `UPDATE telegram_bots SET state='off', token_sealed=NULL WHERE state <> 'off'`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE telegram_chats SET next_at=NULL WHERE next_at IS NOT NULL`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE telegram_messages SET file_state='' WHERE file_state='wait'`)
	noErr(t, err)
	reset := func() {
		_, _ = testApp.DB.Exec(ctx, `UPDATE telegram_settings SET customers_on=true, stores_on=true, countries_off='{}', manager_bot_id=0, manager_username='', manager_sealed=NULL, manager_error='', manager_update_id=0`)
	}
	reset()
	t.Cleanup(reset)
	a := app.New(testApp.DB, "test-secret")
	a.TelegramAPI, a.PublicBaseURL = f.url, "http://127.0.0.1:8000"
	return a, f
}

// bot is a new bot of Telegram's; its key.
func (f *teleFake) bot(prefix string) (token string, b *teleFakeBot) {
	n := seq.Add(1)
	id := time.Now().UnixNano()/1e6%1e9*100 + n%100
	b = &teleFakeBot{id: id, username: fmt.Sprintf("%s%d_bot", prefix, id)}
	token = fmt.Sprintf("%d:%s", id, strings.Repeat("Ab3_-", 7))
	f.mu.Lock()
	f.bots[token] = b
	f.mu.Unlock()
	return token, b
}

func (f *teleFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p, ok := strings.CutPrefix(r.URL.Path, "/file/bot"); ok {
		_, name, _ := strings.Cut(p, "/")
		if f.during != nil {
			f.during()
		}
		f.mu.Lock()
		b := f.files[name]
		f.mu.Unlock()
		if b == nil {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write(b)
		return
	}
	token, method, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	c := teleCall{token: token, method: method, p: map[string]any{}}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			f.t.Errorf("a form: %v", err)
		}
		for k, v := range r.MultipartForm.Value {
			c.p[k] = v[0]
		}
		for k, v := range r.MultipartForm.File {
			c.p["file:"+k] = v[0].Size
		}
	} else if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if err := json.Unmarshal(b, &c.p); err != nil {
			f.t.Errorf("a request: %v: %s", err, b)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
	say := func(code int, v map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	refuse := func(code int, desc string, retry int) {
		v := map[string]any{"ok": false, "error_code": code, "description": desc}
		if retry > 0 {
			v["parameters"] = map[string]any{"retry_after": retry}
		}
		say(code, v)
	}
	if f.answer != nil {
		if code, desc, retry := f.answer(c); code < 0 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		} else if code > 0 {
			refuse(code, desc, retry)
			return
		}
	}
	b := f.bots[token]
	if b == nil {
		refuse(401, "Unauthorized", 0)
		return
	}
	ok := func(v any) { say(200, map[string]any{"ok": true, "result": v}) }
	switch method {
	case "getMe":
		ok(map[string]any{"id": b.id, "is_bot": true, "first_name": "Bot " + b.username, "username": b.username, "can_manage_bots": b.manage})
	case "getWebhookInfo":
		ok(map[string]any{"url": b.hook})
	case "setWebhook":
		b.hook, _ = c.p["url"].(string)
		ok(true)
	case "deleteWebhook":
		b.hook = ""
		ok(true)
	case "getUpdates":
		if b.hook != "" {
			refuse(409, "Conflict: can't use getUpdates method while webhook is active", 0)
			return
		}
		from, _ := c.p["offset"].(float64)
		keep := b.updates[:0:0]
		for _, u := range b.updates {
			if int64(from) <= u["update_id"].(int64) {
				keep = append(keep, u)
			}
		}
		b.updates = keep
		ok(keep)
	case "getFile":
		id, _ := c.p["file_id"].(string)
		if f.files[id] == nil {
			refuse(400, "Bad Request: wrong file_id", 0)
			return
		}
		ok(map[string]any{"file_id": id, "file_size": len(f.files[id]), "file_path": id})
	case "getManagedBotToken":
		id := int64(c.p["user_id"].(float64))
		for t, x := range f.bots {
			if x.id == id {
				ok(t)
				return
			}
		}
		refuse(400, "Bad Request: bot not found", 0)
	case "sendMessage", "sendPhoto", "sendVoice", "sendVideo", "sendLocation", "sendVenue":
		f.next++
		ok(map[string]any{"message_id": f.next})
	default:
		ok(true)
	}
}

// sent are the requests that went out since the last look, of some methods.
func (f *teleFake) sent(methods ...string) []teleCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []teleCall
	for _, c := range f.calls {
		for _, m := range methods {
			if strings.HasPrefix(c.method, m) {
				out = append(out, c)
			}
		}
	}
	f.calls = nil
	return out
}

func (f *teleFake) update(b *teleFakeBot, u map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	u["update_id"] = f.next
	b.updates = append(b.updates, u)
}

// teleUser is somebody on Telegram who writes to a bot.
type teleUser struct {
	f    *teleFake
	b    *teleFakeBot
	id   int64
	name string
	last int64
}

func (f *teleFake) user(b *teleFakeBot, name string) *teleUser {
	return &teleUser{f: f, b: b, id: 7_000_000_000 + time.Now().UnixNano()/1e6%1e6*100 + seq.Add(1)%100, name: name}
}

func (u *teleUser) put(kind string, m map[string]any) {
	if m["message_id"] == nil {
		u.f.mu.Lock()
		u.f.next++
		u.last = u.f.next
		u.f.mu.Unlock()
		m["message_id"] = u.last
	}
	m["from"] = map[string]any{"id": u.id, "first_name": u.name, "username": "u" + fmt.Sprint(u.id), "language_code": "en-US"}
	m["chat"] = map[string]any{"id": u.id, "type": "private"}
	m["date"] = time.Now().Unix()
	u.f.update(u.b, map[string]any{kind: m})
}

func (u *teleUser) write(text string) { u.put("message", map[string]any{"text": text}) }

func (u *teleUser) stops(status string) {
	u.f.update(u.b, map[string]any{"my_chat_member": map[string]any{"from": map[string]any{"id": u.id}, "chat": map[string]any{"id": u.id, "type": "private"},
		"new_chat_member": map[string]any{"status": status}}})
}

// teleJoin connects a new bot for an account.
func teleJoin(t *testing.T, a *app.App, f *teleFake, o app.TelegramOwner) (int64, *teleFakeBot, string) {
	t.Helper()
	token, b := f.bot("t")
	noErr(t, a.ConnectTelegramBot(context.Background(), o, token, false))
	home, err := a.TelegramHomeOf(context.Background(), o, "en")
	noErr(t, err)
	if home.Bot == nil || home.Bot.State != "on" || home.Bot.Username != b.username {
		t.Fatalf("connected: %+v", home.Bot)
	}
	return home.Bot.ID, b, token
}

// hear has the bot ask for what was written to it.
func hear(t *testing.T, a *app.App, bot int64) {
	t.Helper()
	// twice: the second time says that the first was taken in
	for range 2 {
		_, err := a.TelePollOnce(context.Background(), bot)
		noErr(t, err)
	}
}

// goOut sends all that waits, without the second between two messages.
func goOut(t *testing.T, a *app.App) {
	t.Helper()
	ctx := context.Background()
	for range 50 {
		_, err := a.DB.Exec(ctx, `UPDATE telegram_chats SET next_at=now() - interval '1 second' WHERE next_at IS NOT NULL`)
		noErr(t, err)
		n, err := a.TeleSendDue(ctx)
		noErr(t, err)
		if n == 0 {
			return
		}
	}
}

func teleList(t *testing.T, a *app.App, o app.TelegramOwner, box string) []app.TelegramChat {
	t.Helper()
	l, err := a.TelegramChats(context.Background(), o, box, nil)
	noErr(t, err)
	return l
}

func teleOpen(t *testing.T, a *app.App, o app.TelegramOwner, id int64) *app.TelegramView {
	t.Helper()
	v, err := a.TelegramChatOf(context.Background(), o, id, 0, "zh")
	noErr(t, err)
	return v
}

func startCode(link string) string { _, c, _ := strings.Cut(link, "?start="); return c }

// Connecting: a key that is none, one of another system, one somebody else
// has; the bot is set up in Telegram, and its key shows nowhere.
func TestTelegramConnect(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	var logs strings.Builder
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	ann, bob := app.TelegramOwner{CustomerID: old(t)}, app.TelegramOwner{CustomerID: old(t)}

	home, err := a.TelegramHomeOf(ctx, ann, "zh")
	noErr(t, err)
	if !home.On || home.OneTap || home.Bot != nil || home.Greeting == "" {
		t.Fatalf("before: %+v", home)
	}
	_, err = a.CheckTelegramBot(ctx, ann, "hello")
	wantCode(t, err, "TG_BAD_TOKEN")
	_, err = a.CheckTelegramBot(ctx, ann, "123456:"+strings.Repeat("x", 35))
	wantCode(t, err, "TG_BAD_TOKEN")

	token, b := f.bot("ann")
	b.hook = "https://elsewhere.test/hook"
	// pasted with the words BotFather writes around it
	look, err := a.CheckTelegramBot(ctx, ann, "Use this token to access the HTTP API:\n"+token+"\nKeep it secure")
	noErr(t, err)
	if look.Username != b.username || !look.Elsewhere {
		t.Fatalf("the look: %+v", look)
	}
	wantCode(t, a.ConnectTelegramBot(ctx, ann, token, false), "TG_BOT_ELSEWHERE")
	f.sent("")
	noErr(t, a.ConnectTelegramBot(ctx, ann, token, true))
	if b.hook != "" {
		t.Fatal("it still sends to the other system")
	}
	set := f.sent("setMySettings", "setMyCommands")
	if len(set) < 2 || set[0].p["can_join_groups"] != false {
		t.Fatalf("set up: %+v", set)
	}
	home, err = a.TelegramHomeOf(ctx, ann, "zh")
	noErr(t, err)
	if home.Bot == nil || home.Bot.State != "on" || home.Bot.Strangers != "requests" || startCode(home.Bot.Link) == "" || !strings.Contains(home.Bot.InviteLink, "botinvite/"+b.username) {
		t.Fatalf("connected: %+v", home.Bot)
	}
	// somebody else's now, and one bot for an account
	_, err = a.CheckTelegramBot(ctx, bob, token)
	wantCode(t, err, "TG_BOT_TAKEN")
	other, _ := f.bot("ann")
	wantCode(t, a.ConnectTelegramBot(ctx, ann, other, false), "TG_HAVE_BOT")

	// Telegram does not answer
	f.answer = func(teleCall) (int, string, int) { return -1, "", 0 }
	err = a.ConnectTelegramBot(ctx, bob, other, false)
	wantCode(t, err, "TG_UNREACHABLE")
	f.answer = nil

	// the key is kept sealed and told nobody
	var plain bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT bool_or(t::text LIKE '%' || $1 || '%' OR position(convert_to($1, 'UTF8') IN coalesce(t.token_sealed, '')) > 0) FROM telegram_bots t`, strings.Repeat("Ab3_-", 7)).Scan(&plain))
	page, _ := json.Marshal(home)
	if plain || strings.Contains(string(page), "Ab3_-") || strings.Contains(err.Error(), "Ab3_-") || strings.Contains(logs.String(), "Ab3_-") {
		t.Fatalf("the key shows: db %v, page %s, error %v, log %s", plain, page, err, logs.String())
	}

	// off: the key is gone, the bot may be connected by somebody else
	noErr(t, a.DisconnectTelegram(ctx, ann))
	wantCode(t, a.DisconnectTelegram(ctx, ann), "TG_NO_BOT")
	home, err = a.TelegramHomeOf(ctx, ann, "zh")
	noErr(t, err)
	if home.Bot != nil || home.Before != b.username {
		t.Fatalf("after: %+v", home)
	}
	noErr(t, a.ConnectTelegramBot(ctx, bob, token, false))

	// switched off by the platform, for everybody or for a country
	off := false
	noErr(t, a.SaveTelegramSwitches(ctx, adminActor(t), app.TelegramSwitches{CustomersOn: &off}))
	wantCode(t, a.ConnectTelegramBot(ctx, ann, other, false), "TG_OFF")
}

// Receiving: where somebody came from decides where they are, each message
// comes in once, and what they change, delete or forbid is followed.
func TestTelegramReceive(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	ann := app.TelegramOwner{CustomerID: old(t)}
	bot, b, _ := teleJoin(t, a, f, ann)
	home, err := a.TelegramHomeOf(ctx, ann, "en")
	noErr(t, err)

	// found the bot by themselves: a stranger, who does not ring
	sam := f.user(b, "Sam")
	sam.write("/start")
	hear(t, a, bot)
	if l := teleList(t, a, ann, "strangers"); len(l) != 0 {
		t.Fatalf("only pressed start: %+v", l)
	}
	goOut(t, a)
	hi := f.sent("sendMessage")
	if len(hi) != 1 || !strings.Contains(hi[0].p["text"].(string), "/delete") || !strings.Contains(hi[0].p["text"].(string), "180") {
		t.Fatalf("the greeting: %+v", hi)
	}
	sam.write("hello <b>there</b>")
	hear(t, a, bot)
	l := teleList(t, a, ann, "strangers")
	if len(l) != 1 || l[0].Text != "hello <b>there</b>" || !l[0].Stranger || l[0].CameBy != "self" || l[0].Unread != 1 || l[0].Name != "Sam" {
		t.Fatalf("a stranger: %+v", l)
	}
	if n, err := a.TelegramUnread(ctx, ann); err != nil || n != 0 {
		t.Fatalf("strangers count: %d %v", n, err)
	}

	// by the link for anyone, and by one for a person, which is used once
	lin := f.user(b, "Lin Wei")
	lin.write("/start " + startCode(home.Bot.Link))
	lin.write("在吗")
	one, err := a.AddTelegramLink(ctx, ann, "表哥")
	noErr(t, err)
	max, eve := f.user(b, "Max"), f.user(b, "Eve")
	max.write("/start " + startCode(one.URL))
	max.write("yo")
	eve.write("/start " + startCode(one.URL))
	eve.write("hi")
	hear(t, a, bot)
	l = teleList(t, a, ann, "")
	if len(l) != 2 || l[0].Remark != "表哥" || l[0].Name != "表哥" || l[0].TgName != "Max" || l[1].CameBy != "link" {
		t.Fatalf("by the links: %+v", l)
	}
	if l := teleList(t, a, ann, "strangers"); len(l) != 2 {
		t.Fatalf("the second to use it is a stranger: %+v", l)
	}
	links, err := a.TelegramLinks(ctx, ann)
	noErr(t, err)
	if len(links) != 1 || links[0].UsedAt == nil || links[0].URL != "" || links[0].ChatID != l[0].ID {
		t.Fatalf("the link: %+v", links)
	}
	if n, err := a.TelegramUnread(ctx, ann); err != nil || n != 2 {
		t.Fatalf("unread: %d %v", n, err)
	}
	maxChat, linChat := l[0].ID, l[1].ID

	// a new code: whoever has the old one came by themselves
	noErr(t, a.ResetTelegramLink(ctx, ann))
	late := f.user(b, "Late")
	late.write("/start " + startCode(home.Bot.Link))
	late.write("x")
	hear(t, a, bot)
	if l := teleList(t, a, ann, "strangers"); len(l) != 3 {
		t.Fatalf("the old link: %+v", l)
	}

	// the same update again changes nothing
	noErr(t, a.TelegramUpdate(ctx, bot, telegram.Update{ID: 1, Message: &telegram.Message{ID: 9001, From: &telegram.User{ID: lin.id, FirstName: "Lin"}, Chat: telegram.Chat{ID: lin.id, Type: "private"}, Text: "twice"}}))
	noErr(t, a.TelegramUpdate(ctx, bot, telegram.Update{ID: 1, Message: &telegram.Message{ID: 9001, From: &telegram.User{ID: lin.id, FirstName: "Lin"}, Chat: telegram.Chat{ID: lin.id, Type: "private"}, Text: "twice"}}))
	if v := teleOpen(t, a, ann, linChat); len(v.Messages) != 3 || v.Messages[2].Body != "twice" || v.Messages[0].Auto != "greeting" {
		t.Fatalf("lin: %+v", v.Messages)
	}
	// a group is no conversation
	noErr(t, a.TelegramUpdate(ctx, bot, telegram.Update{ID: 2, Message: &telegram.Message{ID: 9, From: &telegram.User{ID: 42, FirstName: "G"}, Chat: telegram.Chat{ID: -100, Type: "supergroup"}, Text: "group"}}))

	// edited there, edited here
	max.put("edited_message", map[string]any{"message_id": max.last, "text": "yo, edited"})
	hear(t, a, bot)
	v := teleOpen(t, a, ann, maxChat)
	if m := v.Messages[len(v.Messages)-1]; m.Body != "yo, edited" || !m.Edited {
		t.Fatalf("edited: %+v", m)
	}
	if l := teleList(t, a, ann, ""); l[1].Text != "yo, edited" {
		t.Fatalf("the list after an edit: %+v", l)
	}

	// what cannot be shown says what it is
	max.put("message", map[string]any{"document": map[string]any{"file_id": "d", "file_name": "合同.pdf", "mime_type": "application/pdf"}})
	max.put("message", map[string]any{"location": map[string]any{"latitude": 14.55, "longitude": 121.02}})
	max.put("message", map[string]any{"video": map[string]any{"file_id": "v", "file_size": 30 << 20, "duration": 90}})
	max.put("message", map[string]any{"new_thing_of_2028": true})
	hear(t, a, bot)
	v = teleOpen(t, a, ann, maxChat)
	ms := v.Messages[len(v.Messages)-4:]
	if ms[0].Kind != "other" || ms[0].Type != "file" || ms[0].Body != "合同.pdf" || ms[1].Place == nil || ms[1].Place.Lat != 14.55 || ms[2].Kind != "video" || ms[2].FileWhy != "large" || ms[3].Type != "unknown" {
		t.Fatalf("other kinds: %+v", ms)
	}

	// a private look at the database finds none of their words
	var plain int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM telegram_messages m WHERE m::text LIKE '%edited%yo%' OR m.data::text LIKE '%14.55%'`).Scan(&plain))
	if plain != 0 {
		t.Fatal("words are kept in the open")
	}

	// read, marked unread
	noErr(t, a.ReadTelegram(ctx, ann, maxChat, 0))
	noErr(t, a.ReadTelegram(ctx, ann, linChat, 0))
	noErr(t, a.MarkTelegram(ctx, ann, linChat))
	if n, err := a.TelegramUnread(ctx, ann); err != nil || n != 1 {
		t.Fatalf("marked: %d %v", n, err)
	}
	wantCode(t, a.ReadTelegram(ctx, app.TelegramOwner{CustomerID: old(t)}, maxChat, 0), "NOT_FOUND")

	// /delete takes what they wrote
	f.sent("")
	max.write("/delete")
	hear(t, a, bot)
	goOut(t, a)
	v = teleOpen(t, a, ann, maxChat)
	for _, m := range v.Messages {
		if m.Sender == "them" {
			t.Fatalf("still there: %+v", m)
		}
	}
	if last := v.Messages[len(v.Messages)-1]; last.Sender != "system" || len(f.sent("sendMessage")) == 0 {
		t.Fatalf("both are told: %+v", last)
	}

	// a stranger let be, then one blocked: what they write does not come
	samChat := teleList(t, a, ann, "strangers")
	yes, no := true, false
	var samID int64
	for _, c := range samChat {
		if c.Name == "Sam" {
			samID = c.ID
		}
	}
	noErr(t, a.SaveTelegramChat(ctx, ann, samID, app.TelegramChatPatch{Take: &no}))
	if l := teleList(t, a, ann, "strangers"); len(l) != 2 {
		t.Fatalf("let be: %+v", l)
	}
	noErr(t, a.SaveTelegramChat(ctx, ann, samID, app.TelegramChatPatch{Take: &yes, Remark: ptr("山姆")}))
	noErr(t, a.SaveTelegramChat(ctx, ann, samID, app.TelegramChatPatch{Blocked: &yes}))
	sam.write("hello?")
	hear(t, a, bot)
	if l := teleList(t, a, ann, "blocked"); len(l) != 1 || l[0].Text != "hello <b>there</b>" || l[0].Name != "山姆" {
		t.Fatalf("blocked: %+v", l)
	}
	_, err = a.SendTelegram(ctx, ann, samID, app.TelegramSend{Kind: "text", Body: "x"})
	wantCode(t, err, "TG_BLOCKED")
	// what they wrote before is still theirs to delete; asked over and over,
	// the bot answers five times a minute at most
	goOut(t, a)
	f.sent("")
	for range 8 {
		sam.write("/delete")
	}
	hear(t, a, bot)
	goOut(t, a)
	for _, m := range teleOpen(t, a, ann, samID).Messages {
		if m.Sender == "them" {
			t.Fatalf("blocked, and what they wrote cannot be deleted: %+v", m)
		}
	}
	if n := len(f.sent("sendMessage")); n == 0 || n > 5 {
		t.Fatalf("/delete eight times: %d answers", n)
	}
	if l := teleList(t, a, ann, "blocked"); len(l) != 1 {
		t.Fatalf("still blocked: %+v", l)
	}

	// paused: told once a day
	noErr(t, a.SaveTelegram(ctx, ann, app.TelegramPatch{Paused: &yes}))
	f.sent("")
	lin.write("1")
	lin.write("2")
	hear(t, a, bot)
	goOut(t, a)
	if away := f.sent("sendMessage"); len(away) != 1 {
		t.Fatalf("away: %+v", away)
	}
	if v := teleOpen(t, a, ann, linChat); v.BotState != "paused" || v.Messages[len(v.Messages)-1].Auto != "away" {
		t.Fatalf("paused: %+v", v)
	}
	noErr(t, a.SaveTelegram(ctx, ann, app.TelegramPatch{Paused: &no}))

	// switched off: it waits at Telegram and comes later
	noErr(t, a.SaveTelegramSwitches(ctx, adminActor(t), app.TelegramSwitches{CustomersOn: &no}))
	lin.write("while it was off")
	if _, err := a.TelePollOnce(ctx, bot); err == nil {
		t.Fatal("switched off, and it asks")
	}
	noErr(t, a.SaveTelegramSwitches(ctx, adminActor(t), app.TelegramSwitches{CustomersOn: &yes}))
	hear(t, a, bot)
	if l := teleList(t, a, ann, ""); l[0].Text != "while it was off" {
		t.Fatalf("after it was off: %+v", l[0])
	}
}

// Sending: in order, once, and what goes wrong says so.
func TestTelegramSend(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	ann := app.TelegramOwner{CustomerID: old(t)}
	bot, b, token := teleJoin(t, a, f, ann)
	home, _ := a.TelegramHomeOf(ctx, ann, "en")
	lin := f.user(b, "Lin")
	lin.write("/start " + startCode(home.Bot.Link))
	lin.write("hi")
	hear(t, a, bot)
	goOut(t, a)
	f.sent("")
	id := teleList(t, a, ann, "")[0].ID
	say := func(body string) *app.TelegramMessage {
		t.Helper()
		m, err := a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "text", Body: body, ClientID: body})
		noErr(t, err)
		return m
	}
	state := func(m *app.TelegramMessage) string {
		t.Helper()
		for _, x := range teleOpen(t, a, ann, id).Messages {
			if x.ID == m.ID {
				return x.State + "/" + x.Why
			}
		}
		return "gone"
	}

	one, two := say("one"), say("two")
	if again := say("one"); again.ID != one.ID || one.State != "sending" {
		t.Fatalf("the same message twice: %+v %+v", one, again)
	}
	// one turn sends one: a second between two
	n, err := a.TeleSendDue(ctx)
	noErr(t, err)
	if got := f.sent("sendMessage"); n != 1 || len(got) != 1 || got[0].p["text"] != "one" || int64(got[0].p["chat_id"].(float64)) != lin.id {
		t.Fatalf("the first turn: %d %+v", n, got)
	}
	goOut(t, a)
	if got := f.sent("sendMessage"); len(got) != 1 || got[0].p["text"] != "two" || state(one) != "sent/" || state(two) != "sent/" {
		t.Fatalf("the second: %+v", got)
	}

	// an answer to one of theirs, and they to one of ours
	theirs := teleOpen(t, a, ann, id).Messages
	var hi int64
	for _, m := range theirs {
		if m.Body == "hi" {
			hi = m.ID
		}
	}
	_, err = a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "text", Body: "to that", Reply: hi})
	noErr(t, err)
	goOut(t, a)
	got := f.sent("sendMessage")
	if r, _ := got[0].p["reply_parameters"].(map[string]any); r == nil || int64(r["message_id"].(float64)) != lin.last {
		t.Fatalf("a quote: %+v", got)
	}

	// too many: the whole bot waits as long as it is told
	f.answer = func(c teleCall) (int, string, int) {
		if c.method == "sendMessage" {
			return 429, "Too Many Requests: retry after 7", 7
		}
		return 0, "", 0
	}
	slow := say("slow")
	goOut(t, a)
	if len(f.sent("sendMessage")) != 1 || state(slow) != "sending/" {
		t.Fatalf("429: %s", state(slow))
	}
	f.answer = nil
	goOut(t, a)
	if len(f.sent("sendMessage")) != 0 {
		t.Fatal("it did not wait")
	}
	_, err = a.DB.Exec(ctx, `UPDATE telegram_bots SET hold_until=NULL`)
	noErr(t, err)
	goOut(t, a)
	if state(slow) != "sent/" {
		t.Fatalf("after the wait: %s", state(slow))
	}

	// no answer: perhaps it came. Not sent again by itself; its writer may.
	f.answer = func(c teleCall) (int, string, int) {
		if c.method == "sendMessage" {
			return -1, "", 0
		}
		return 0, "", 0
	}
	f.sent("")
	lost := say("lost")
	goOut(t, a)
	goOut(t, a)
	if c := f.sent("sendMessage"); len(c) != 1 || state(lost) != "unsure/timeout" {
		t.Fatalf("no answer: %d requests, %s", len(c), state(lost))
	}
	f.answer = nil
	noErr(t, a.RetryTelegram(ctx, ann, id, lost.ID))
	goOut(t, a)
	if c := f.sent("sendMessage"); len(c) != 1 || state(lost) != "sent/" {
		t.Fatalf("sent again: %d %s", len(c), state(lost))
	}
	wantCode(t, a.RetryTelegram(ctx, ann, id, lost.ID), "NOT_FOUND")

	// a worker that died in the middle
	dead := say("dead")
	_, err = a.DB.Exec(ctx, `UPDATE telegram_messages SET tried_at=now() WHERE id=$1`, dead.ID)
	noErr(t, err)
	goOut(t, a)
	if c := f.sent("sendMessage"); len(c) != 0 || state(dead) != "unsure/timeout" {
		t.Fatalf("a dead worker's: %d %s", len(c), state(dead))
	}

	// refused, and Telegram's own trouble
	f.answer = func(c teleCall) (int, string, int) {
		switch {
		case c.p["text"] == "refused":
			return 400, "Bad Request: message text is empty", 0
		case c.p["text"] == "trouble":
			return 502, "Bad Gateway", 0
		}
		return 0, "", 0
	}
	refused, trouble, after := say("refused"), say("trouble"), say("after")
	for range 8 {
		goOut(t, a)
	}
	if state(refused) != "failed/refused" || state(trouble) != "failed/net" || state(after) != "sent/" {
		t.Fatalf("refused %s, trouble %s, after %s", state(refused), state(trouble), state(after))
	}
	// the owner is told of a bot that does not reach Telegram, not of one person's
	wrong := func() bool {
		home, err := a.TelegramHomeOf(ctx, ann, "en")
		noErr(t, err)
		return home.Bot.Trouble
	}
	if !wrong() {
		t.Fatal("nothing said of the trouble")
	}
	hear(t, a, bot)
	refused = say("refused")
	goOut(t, a)
	if state(refused) != "failed/refused" || wrong() {
		t.Fatalf("one message refused: %s %v", state(refused), wrong())
	}
	f.answer = nil

	// taken back: before it went, and after
	f.sent("")
	never := say("never")
	noErr(t, a.RecallTelegram(ctx, ann, id, never.ID, false))
	noErr(t, a.RecallTelegram(ctx, ann, id, two.ID, false))
	goOut(t, a)
	noErr(t, a.RunJobs(ctx))
	if c := f.sent("sendMessage", "deleteMessage"); len(c) != 1 || c[0].method != "deleteMessage" {
		t.Fatalf("taken back: %+v", c)
	}
	for _, m := range teleOpen(t, a, ann, id).Messages {
		if (m.ID == two.ID || m.ID == never.ID) && (!m.Recalled || m.Body != "") {
			t.Fatalf("taken back, and it shows: %+v", m)
		}
	}
	_, err = a.DB.Exec(ctx, `UPDATE telegram_messages SET sent_at=now() - interval '49 hours' WHERE id=$1`, one.ID)
	noErr(t, err)
	wantCode(t, a.RecallTelegram(ctx, ann, id, one.ID, false), "RECALL_LATE")

	// they stop the bot: what waits does not go, nothing more can be written
	w1 := say("w1")
	f.answer = func(c teleCall) (int, string, int) {
		if strings.HasPrefix(c.method, "send") {
			return 403, "Forbidden: bot was blocked by the user", 0
		}
		return 0, "", 0
	}
	w2 := say("w2")
	goOut(t, a)
	if state(w1) != "failed/gone" || state(w2) != "failed/gone" || len(f.sent("sendMessage")) != 1 || !teleOpen(t, a, ann, id).Gone {
		t.Fatalf("they stopped it: %s %s", state(w1), state(w2))
	}
	_, err = a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "text", Body: "x"})
	wantCode(t, err, "TG_GONE")
	f.answer = nil
	lin.stops("member")
	hear(t, a, bot)
	if teleOpen(t, a, ann, id).Gone {
		t.Fatal("they let it write again")
	}
	lin.stops("kicked")
	hear(t, a, bot)
	if !teleOpen(t, a, ann, id).Gone {
		t.Fatal("stopped, as Telegram says")
	}
	lin.write("back")
	hear(t, a, bot)

	// a new key was made in BotFather: nothing goes until it is pasted here
	f.mu.Lock()
	delete(f.bots, token)
	f.mu.Unlock()
	w3 := say("w3")
	goOut(t, a)
	home, err = a.TelegramHomeOf(ctx, ann, "en")
	noErr(t, err)
	if state(w3) != "failed/token" || home.Bot.State != "bad_token" {
		t.Fatalf("a dead key: %s %+v", state(w3), home.Bot)
	}
	_, err = a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "text", Body: "x"})
	wantCode(t, err, "TG_BOT_OFF")
	fresh := strings.Replace(token, "Ab3", "Zz9", 1)
	f.mu.Lock()
	f.bots[fresh] = b
	f.mu.Unlock()
	noErr(t, a.ConnectTelegramBot(ctx, ann, fresh, false))
	noErr(t, a.RetryTelegram(ctx, ann, id, w3.ID))
	goOut(t, a)
	if state(w3) != "sent/" {
		t.Fatalf("with the new key: %s", state(w3))
	}

	// off in the middle
	w4 := say("w4")
	noErr(t, a.DisconnectTelegram(ctx, ann))
	if state(w4) != "failed/off" || teleOpen(t, a, ann, id).BotState != "off" {
		t.Fatalf("disconnected: %s", state(w4))
	}
}

// Files both ways: a picture of theirs is fetched and kept sealed, one of
// ours goes out once.
func TestTelegramFiles(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	ann := app.TelegramOwner{CustomerID: old(t)}
	bot, b, _ := teleJoin(t, a, f, ann)
	home, _ := a.TelegramHomeOf(ctx, ann, "en")
	lin := f.user(b, "Lin")
	lin.write("/start " + startCode(home.Bot.Link))
	f.files["pic"] = realJPEG(t, 640, 480)
	f.files["junk"] = []byte("not a picture")
	lin.put("message", map[string]any{"caption": "看这个", "photo": []map[string]any{{"file_id": "small", "width": 90, "height": 60}, {"file_id": "pic", "width": 640, "height": 480}}})
	lin.put("message", map[string]any{"photo": []map[string]any{{"file_id": "junk", "width": 1, "height": 1}}})
	lin.put("message", map[string]any{"photo": []map[string]any{{"file_id": "lost", "width": 1, "height": 1}}})
	hear(t, a, bot)
	id := teleList(t, a, ann, "")[0].ID
	if m := teleOpen(t, a, ann, id).Messages; m[1].File != "wait" || m[1].Body != "看这个" {
		t.Fatalf("before the file: %+v", m[1])
	}
	_, err := a.TeleFilesDue(ctx)
	noErr(t, err)
	m := teleOpen(t, a, ann, id).Messages
	if m[1].Src == "" || m[1].Small == "" || m[1].W != 640 || m[2].FileWhy != "unreadable" || m[3].FileWhy != "gone" {
		t.Fatalf("the files: %+v", m)
	}
	token := strings.TrimPrefix(m[1].Src, "/api/v1/tg-files/")
	file, err := a.OpenTelegramFile(ctx, token, app.FileViewer{CustomerID: ann.CustomerID})
	noErr(t, err)
	got, err := io.ReadAll(file)
	noErr(t, err)
	if !strings.HasPrefix(http.DetectContentType(got), "image/jpeg") {
		t.Fatal("not the picture")
	}
	small, err := a.TelegramSmall(ctx, token, app.FileViewer{CustomerID: ann.CustomerID}, true)
	noErr(t, err)
	if len(small.Data) == 0 {
		t.Fatal("no small copy")
	}
	_, err = a.OpenTelegramFile(ctx, token, app.FileViewer{CustomerID: old(t)})
	if err == nil {
		t.Fatal("somebody else opens it")
	}
	_, err = a.OpenTelegramFile(ctx, token, app.FileViewer{Platform: true})
	if err == nil {
		t.Fatal("the platform opens what nobody reported")
	}
	// kept sealed
	var head []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT substring(content for 3) FROM telegram_files WHERE token=$1`, token).Scan(&head))
	if len(head) == 3 && head[0] == 0xff && head[1] == 0xd8 {
		t.Fatal("a picture in the open")
	}

	// one deleted while it was being fetched leaves no file behind
	lin.put("message", map[string]any{"photo": []map[string]any{{"file_id": "pic", "width": 640, "height": 480}}})
	hear(t, a, bot)
	f.during = func() {
		f.during = nil
		_, err := a.DB.Exec(ctx, `DELETE FROM telegram_messages WHERE chat_id=$1 AND file_state='wait'`, id)
		noErr(t, err)
	}
	_, err = a.TeleFilesDue(ctx)
	noErr(t, err)
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM telegram_files WHERE chat_id=$1`, id).Scan(&left))
	if f.during != nil || left != 1 {
		t.Fatalf("the file of a message that is gone: %d files", left)
	}

	// ours
	up, err := a.AddTelegramFile(ctx, ann, id, "image", realJPEG(t, 300, 200))
	noErr(t, err)
	_, err = a.AddTelegramFile(ctx, ann, id, "image", []byte("x"))
	wantCode(t, err, "VALIDATION")
	sent, err := a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "image", Token: up, Body: "the menu"})
	noErr(t, err)
	if sent.Src == "" || sent.W != 300 {
		t.Fatalf("ours: %+v", sent)
	}
	_, err = a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "image", Token: up})
	wantCode(t, err, "NOT_FOUND")
	goOut(t, a)
	c := f.sent("sendPhoto")
	if len(c) != 1 || c[0].p["caption"] != "the menu" || c[0].p["file:photo"] == nil {
		t.Fatalf("a picture goes out: %+v", c)
	}
	// a place
	_, err = a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "location", Lat: 14.5, Lng: 121, Name: "门口", Address: "Makati"})
	noErr(t, err)
	goOut(t, a)
	if c := f.sent("sendVenue"); len(c) != 1 || c[0].p["title"] != "门口" {
		t.Fatalf("a place: %+v", c)
	}
}

// A store's: whoever writes is a customer, the staff answer together, and a
// Telegram user says once which customer they are.
func TestTelegramStore(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	s := newStore(t, false)
	shop := app.TelegramOwner{BranchID: s.branchID, UserID: s.rider1}
	bot, b, _ := teleJoin(t, a, f, shop)
	sam := f.user(b, "Sam")
	sam.write("do you deliver?")
	hear(t, a, bot)
	l := teleList(t, a, shop, "")
	if len(l) != 1 || l[0].Stranger || l[0].Unread != 1 {
		t.Fatalf("a customer on Telegram: %+v", l)
	}
	id := l[0].ID
	if n, err := a.TelegramUnread(ctx, shop); err != nil || n != 1 {
		t.Fatalf("unread: %d %v", n, err)
	}
	noErr(t, a.RunJobs(ctx))
	m, err := a.SendTelegram(ctx, shop, id, app.TelegramSend{Kind: "text", Body: "yes"})
	noErr(t, err)
	if m.By == "" {
		t.Fatalf("who wrote it: %+v", m)
	}
	colleague := shop
	colleague.UserID = s.rider2
	wantCode(t, a.RecallTelegram(ctx, colleague, id, m.ID, false), "FORBIDDEN")
	noErr(t, a.RecallTelegram(ctx, colleague, id, m.ID, true))

	f.sent("")
	_, err = a.SendTelegram(ctx, shop, id, app.TelegramSend{Kind: "card"})
	noErr(t, err)
	goOut(t, a)
	c := f.sent("sendMessage")
	text := c[len(c)-1].p["text"].(string)
	_, code, ok := strings.Cut(text, "/tg/link/")
	if !ok {
		t.Fatalf("the store's link: %q", text)
	}
	code = strings.Fields(code)[0]
	who := old(t)
	in, err := a.TelegramLinkOf(ctx, code, who, "zh")
	noErr(t, err)
	if in.Slug != s.slug || in.TgName != "Sam" || in.Done {
		t.Fatalf("the page: %+v", in)
	}
	noErr(t, a.LinkTelegramCustomer(ctx, code, who))
	wantCode(t, a.LinkTelegramCustomer(ctx, code, old(t)), "NOT_FOUND")
	if v := teleOpen(t, a, shop, id); v.Linked != who {
		t.Fatalf("linked: %+v", v.TelegramChat)
	}
	in, err = a.TelegramLinkOf(ctx, code, who, "zh")
	noErr(t, err)
	if !in.Done {
		t.Fatalf("the page again: %+v", in)
	}
	_, err = a.TelegramLinkOf(ctx, code, old(t), "zh")
	wantCode(t, err, "NOT_FOUND")
	// not them after all: the link is gone with it, another is sent
	no := false
	noErr(t, a.SaveTelegramChat(ctx, shop, id, app.TelegramChatPatch{Linked: &no}))
	if v := teleOpen(t, a, shop, id); v.Linked != 0 {
		t.Fatalf("taken back: %+v", v.TelegramChat)
	}
	wantCode(t, a.LinkTelegramCustomer(ctx, code, who), "NOT_FOUND")
	_, err = a.SendTelegram(ctx, shop, id, app.TelegramSend{Kind: "card"})
	noErr(t, err)
	goOut(t, a)
	c = f.sent("sendMessage")
	_, code, _ = strings.Cut(c[len(c)-1].p["text"].(string), "/tg/link/")
	noErr(t, a.LinkTelegramCustomer(ctx, strings.Fields(code)[0], who))
	// of no other store
	_, err = a.TelegramChatOf(ctx, app.TelegramOwner{BranchID: newStore(t, false).branchID}, id, 0, "zh")
	wantCode(t, err, "NOT_FOUND")

	// the customer closes their account: the store no longer knows who it was
	noErr(t, a.CloseAccount(ctx, who, "close"))
	if v := teleOpen(t, a, shop, id); v.Linked != 0 {
		t.Fatalf("after the account is closed: %+v", v.TelegramChat)
	}
}

// 一键创建 (HT2): the code goes to the platform's bot and comes back with a
// bot that is connected.
func TestTelegramOneTap(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	ann := app.TelegramOwner{CustomerID: old(t)}
	_, err := a.StartTelegramSetup(ctx, ann, "zh")
	wantCode(t, err, "TG_NO_MANAGER")
	token, m := f.bot("helper")
	wantCode(t, a.SetTelegramManager(ctx, adminActor(t), token), "TG_NO_MANAGE")
	m.manage = true
	noErr(t, a.SetTelegramManager(ctx, adminActor(t), token))
	home, err := a.TelegramHomeOf(ctx, ann, "zh")
	noErr(t, err)
	if !home.OneTap {
		t.Fatal("no button")
	}
	// nobody connects the platform's own
	wantCode(t, a.ConnectTelegramBot(ctx, ann, token, false), "TG_BOT_TAKEN")

	setup, err := a.StartTelegramSetup(ctx, ann, "zh")
	noErr(t, err)
	if !strings.Contains(setup.URL, m.username+"?start=s_"+setup.Code) || setup.State != "new" {
		t.Fatalf("the code: %+v", setup)
	}
	me, thief := f.user(m, "Ann"), f.user(m, "Thief")
	f.sent("")
	me.write("/start s_" + setup.Code)
	noErr(t, a.TeleManagerOnce(ctx))
	thief.write("/start s_" + setup.Code)
	noErr(t, a.TeleManagerOnce(ctx))
	c := f.sent("sendMessage")
	if len(c) != 2 || c[0].p["reply_markup"].(map[string]any)["keyboard"] == nil || c[1].p["reply_markup"].(map[string]any)["keyboard"] != nil {
		t.Fatalf("the button, for the first who came: %+v", c)
	}
	key := c[0].p["reply_markup"].(map[string]any)["keyboard"].([]any)[0].([]any)[0].(map[string]any)["request_managed_bot"].(map[string]any)
	if u := key["suggested_username"].(string); !strings.HasSuffix(strings.ToLower(u), "bot") || len(u) > 32 {
		t.Fatalf("the name of the bot: %v", key)
	}
	_, made := f.bot("made")
	f.update(m, map[string]any{"managed_bot": map[string]any{"user": map[string]any{"id": me.id, "first_name": "Ann"},
		"bot": map[string]any{"id": made.id, "is_bot": true, "first_name": "Ann", "username": made.username}}})
	noErr(t, a.TeleManagerOnce(ctx))
	setup, err = a.TelegramSetupOf(ctx, ann, setup.Code)
	noErr(t, err)
	home, _ = a.TelegramHomeOf(ctx, ann, "zh")
	if setup.State != "done" || home.Bot == nil || home.Bot.Username != made.username || home.Bot.MadeBy != "managed" {
		t.Fatalf("made: %+v %+v", setup, home.Bot)
	}
	_, err = a.TelegramSetupOf(ctx, app.TelegramOwner{CustomerID: old(t)}, setup.Code)
	wantCode(t, err, "TG_SETUP_GONE")
}

// The platform: stop an account's, read what was reported and nothing else,
// keep somebody off; an account that is closed leaves nothing.
func TestTelegramPlatform(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	admin := adminActor(t)
	annID := old(t)
	ann := app.TelegramOwner{CustomerID: annID}
	bot, b, _ := teleJoin(t, a, f, ann)
	home, _ := a.TelegramHomeOf(ctx, ann, "en")
	lin := f.user(b, "Lin")
	lin.write("/start " + startCode(home.Bot.Link))
	lin.write("a secret")
	lin.write("a scam")
	hear(t, a, bot)
	id := teleList(t, a, ann, "")[0].ID
	ms := teleOpen(t, a, ann, id).Messages
	noErr(t, a.ReportTelegram(ctx, ann, id, app.TelegramReport{Reason: "fraud", Message: ms[len(ms)-1].ID}))
	reps, err := a.TelegramAdminReports(ctx, false)
	noErr(t, err)
	if len(reps) == 0 || len(reps[0].Messages) != 1 || reps[0].Messages[0].Body != "a scam" {
		t.Fatalf("the report: %+v", reps)
	}
	// what was reported stays until it is decided
	lin.write("/delete")
	hear(t, a, bot)
	reps, err = a.TelegramAdminReports(ctx, false)
	noErr(t, err)
	if len(reps[0].Messages) != 1 {
		t.Fatal("deleted with /delete")
	}
	noErr(t, a.CloseTelegramReport(ctx, admin, reps[0].ID, "ban"))
	lin.write("again")
	hear(t, a, bot)
	if l := teleList(t, a, ann, ""); l[0].Text == "again" {
		t.Fatal("kept off, and it came")
	}
	bans, err := a.TelegramBans(ctx)
	noErr(t, err)
	if len(bans) == 0 || bans[0].ID != lin.id {
		t.Fatalf("bans: %+v", bans)
	}
	noErr(t, a.UnbanTelegram(ctx, admin, lin.id))

	list, err := a.TelegramAdminBots(ctx, "", b.username, 0)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != bot {
		t.Fatalf("the bots: %+v", list)
	}
	over, err := a.TelegramAdminOf(ctx)
	noErr(t, err)
	if over.Customers < 1 || over.In < 1 {
		t.Fatalf("the numbers: %+v", over)
	}
	noErr(t, a.StopTelegramBot(ctx, admin, bot, true, "spam"))
	_, err = a.SendTelegram(ctx, ann, id, app.TelegramSend{Kind: "text", Body: "x"})
	wantCode(t, err, "TG_BOT_OFF")
	noErr(t, a.DisconnectTelegram(ctx, ann))
	other, _ := f.bot("x")
	wantCode(t, a.ConnectTelegramBot(ctx, ann, other, false), "TG_STOPPED")
	noErr(t, a.StopTelegramBot(ctx, admin, bot, false, ""))
	noErr(t, a.ConnectTelegramBot(ctx, ann, other, false))

	for _, q := range app.TelegramCleanup() {
		_, err := a.DB.Exec(ctx, q)
		noErr(t, err)
	}
	noErr(t, a.CloseAccount(ctx, annID, "close"))
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM telegram_chats WHERE customer_id=$1) + (SELECT count(*) FROM telegram_bots WHERE customer_id=$1 AND token_sealed IS NOT NULL)`, annID).Scan(&left))
	if left != 0 {
		t.Fatalf("%d left of a closed account", left)
	}
}

// With an address of its own, Telegram sends the messages there: only with
// the word that goes with it.
func TestTelegramHook(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	a.PublicBaseURL = "https://hippo.test"
	ann := app.TelegramOwner{CustomerID: old(t)}
	bot, b, _ := teleJoin(t, a, f, ann)
	key, ok := strings.CutPrefix(b.hook, "https://hippo.test/api/v1/telegram/")
	if !ok {
		t.Fatalf("the address: %q", b.hook)
	}
	var secret string
	noErr(t, a.DB.QueryRow(ctx, `SELECT hook_secret FROM telegram_bots WHERE id=$1`, bot).Scan(&secret))
	body := []byte(`{"update_id":77,"message":{"message_id":5,"from":{"id":991,"first_name":"Zoe"},"chat":{"id":991,"type":"private"},"text":"hi"}}`)
	wantCode(t, a.TelegramHook(ctx, key, "wrong", body), "NOT_FOUND")
	wantCode(t, a.TelegramHook(ctx, "nobody", secret, body), "NOT_FOUND")
	noErr(t, a.TelegramHook(ctx, key, secret, body))
	noErr(t, a.TelegramHook(ctx, key, secret, body))
	l := teleList(t, a, ann, "strangers")
	if len(l) != 1 || l[0].Unread != 1 {
		t.Fatalf("by the address: %+v", l)
	}
	// the site moved
	a.PublicBaseURL = "https://new.test"
	_, err := a.TeleHooksDue(ctx)
	noErr(t, err)
	if !strings.HasPrefix(b.hook, "https://new.test/") {
		t.Fatalf("the new address: %q", b.hook)
	}
}

// Someone on Telegram among the customer's other conversations: the list and
// its number, 陌生消息, the contacts, the search (telegram_inbox.go).
func TestTelegramInbox(t *testing.T) {
	ctx := context.Background()
	a, f := teleApp(t)
	who := old(t)
	ann := app.TelegramOwner{CustomerID: who}
	inbox := func() *app.Inbox {
		t.Helper()
		in, err := a.CustomerInbox(ctx, who, nil)
		noErr(t, err)
		return in
	}
	if in := inbox(); in.Telegram != "none" || in.Strangers != nil {
		t.Fatalf("no bot yet: %q %+v", in.Telegram, in.Strangers)
	}
	bot, b, token := teleJoin(t, a, f, ann)
	home, err := a.TelegramHomeOf(ctx, ann, "en")
	noErr(t, err)

	lin, sam, eve := f.user(b, "Lin"), f.user(b, "Sam"), f.user(b, "Eve")
	lin.write("/start " + startCode(home.Bot.Link))
	lin.write("the menu is at https://example.com/menu")
	sam.write("hello there")
	eve.write("hi")
	hear(t, a, bot)
	in := inbox()
	if in.Telegram != "has" || len(in.Rows) != 1 || in.Rows[0].Kind != app.InboxTelegram || in.Rows[0].Telegram.Name != "Lin" || !in.Rows[0].Red || in.Unread != 1 {
		t.Fatalf("the one from the link: %q %s", in.Telegram, inboxLines(in))
	}
	if s := in.Strangers; s == nil || s.N != 2 || s.New != 2 || !slices.Equal(s.Names, []string{"Eve", "Sam"}) {
		t.Fatalf("who found it by themselves: %+v", in.Strangers)
	}
	id := in.Rows[0].ID

	// found by words, by a link; what strangers wrote is not
	for _, c := range []struct {
		f app.ConvFind
		n int
	}{{app.ConvFind{Q: "MENU"}, 1}, {app.ConvFind{Type: "link"}, 1}, {app.ConvFind{Q: "menu", Kind: app.InboxTelegram, ID: id}, 1},
		{app.ConvFind{Q: "menu", Kind: app.InboxTelegram, ID: id + 1}, 0}, {app.ConvFind{Q: "hello"}, 0}, {app.ConvFind{Type: "photo"}, 0}} {
		got, err := a.FindInConvs(ctx, who, c.f)
		noErr(t, err)
		if len(got.Hits) != c.n || c.n == 1 && (got.Hits[0].Kind != app.InboxTelegram || got.Hits[0].ID != id || got.Hits[0].Mine) {
			t.Fatalf("looking for %+v: %+v", c.f, got.Hits)
		}
	}

	// muted, pinned; not somebody else's; all read at once
	yes, always := true, "always"
	noErr(t, a.SetInboxPref(ctx, who, app.InboxTelegram, id, app.InboxPrefIn{Mute: &always, Pin: &yes}))
	wantCode(t, a.SetInboxPref(ctx, old(t), app.InboxTelegram, id, app.InboxPrefIn{Pin: &yes}), "NOT_FOUND")
	if in := inbox(); in.Unread != 0 || !in.Rows[0].Muted || !in.Rows[0].Pinned {
		t.Fatalf("muted and pinned: %s", inboxLines(in))
	}
	if n, err := a.ReadAllInbox(ctx, who, nil, false); err != nil || n != 1 || inbox().Rows[0].Unread != 0 {
		t.Fatalf("read at once: %d %v", n, err)
	}

	// one taken in is a chat, and a contact when put there; the rest let be at once
	l := teleList(t, a, ann, "strangers")
	noErr(t, a.SaveTelegramChat(ctx, ann, l[1].ID, app.TelegramChatPatch{Contact: &yes}))
	if c := teleList(t, a, ann, "contacts"); len(c) != 1 || c[0].Name != "Sam" {
		t.Fatalf("the contacts: %+v", c)
	}
	if in := inbox(); len(in.Rows) != 2 || in.Strangers == nil || in.Strangers.N != 1 {
		t.Fatalf("one taken in: %s %+v", inboxLines(in), in.Strangers)
	}
	if n, err := a.LeaveAllStrangers(ctx, who); err != nil || n != 1 || inbox().Strangers != nil {
		t.Fatalf("the rest let be: %d %v %+v", n, err, inbox().Strangers)
	}
	inboxShaken(t, who, app.InboxTelegram)

	// its key no longer good: the page of messages says so (HT7)
	f.mu.Lock()
	delete(f.bots, token)
	f.mu.Unlock()
	_, _ = a.TelePollOnce(ctx, bot)
	if in := inbox(); in.Telegram != "bad_token" {
		t.Fatalf("a bad key: %q", in.Telegram)
	}
	noErr(t, a.DisconnectTelegram(ctx, ann))
	_, err = a.DB.Exec(ctx, `UPDATE telegram_settings SET customers_on=false`)
	noErr(t, err)
	if in := inbox(); in.Telegram != "" {
		t.Fatalf("switched off: %q", in.Telegram)
	}
}
