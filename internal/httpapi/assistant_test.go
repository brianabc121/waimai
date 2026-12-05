package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The message assistant (docs/MESSAGE_ASSISTANT_DESIGN.md §12.5) with the
// stand-in model (ASSISTANT_MODEL=stub) and the stand-in chat server.

// assistOn switches the assistant on for one test and back off after it.
func assistOn(t *testing.T, admin *client, extra map[string]string) {
	t.Helper()
	values := map[string]string{"ASSISTANT_ON": "true", "SUPPORT_ASSISTANT_ON": "true", "ASSISTANT_MODEL": "stub"}
	for k, v := range extra {
		values[k] = v
	}
	// Saving settings rebuilds the services from them; the shared test App
	// was not built from a configuration, so what it had is put back.
	sms, push, router, mapsOff, tr := a.SMS, a.Push, a.Router, a.MapsOff, a.Translator
	restore := func() { a.SMS, a.Push, a.Router, a.MapsOff, a.Translator = sms, push, router, mapsOff, tr }
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": values})
	restore()
	t.Cleanup(func() {
		defer restore()
		off := map[string]string{}
		for _, k := range []string{"ASSISTANT_ON", "SUPPORT_ASSISTANT_ON", "ASSISTANT_MODEL", "ASSISTANT_DAILY_CASES", "ASSISTANT_DAILY_TOKENS",
			"ASSISTANT_MONTHLY_TOKENS", "ASSISTANT_MAX_TURNS"} {
			off[k] = ""
		}
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": off})
	})
}

// assistDue runs the assistant's waiting work as if its time had come.
func assistDue(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind IN ('assist_reply','assist_summary','assist_idle') AND status='pending'`); err != nil {
			t.Fatal(err)
		}
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// talk is sayEx with the sender's own message id, as the chat pages send it.
func talk(t *testing.T, from, to, text, ex, clientID string) string {
	t.Helper()
	msgSeq++
	time.Sleep(3 * time.Millisecond)
	content, _ := json.Marshal(map[string]string{"content": text})
	body := map[string]any{"sendID": from, "recvID": to, "contentType": 101, "sessionType": 1, "content": string(content),
		"serverMsgID": fmt.Sprintf("a-%d-%d", time.Now().UnixNano(), msgSeq), "clientMsgID": clientID, "sendTime": time.Now().UnixMilli()}
	if ex != "" {
		body["ex"] = ex
	}
	_, out := hook(t, "hook-key", "callbackBeforeSendSingleMsgCommand", body)
	if out["nextCode"].(float64) != 0 {
		return out["errMsg"].(string)
	}
	if st, out := hook(t, "hook-key", "callbackAfterSendSingleMsgCommand", body); st != 200 {
		t.Fatalf("after hook: %d %v", st, out)
	}
	return ""
}

type assistCaseRow struct {
	id                     int64
	status, reason, intent string
	urgent                 bool
	turns                  int
	confirmed              *bool
	fields                 []map[string]any
	hasSummary             bool
	thread                 int64
	takenBy                *int64
}

func caseOf(t *testing.T, kind string, thread int64) *assistCaseRow {
	t.Helper()
	c := &assistCaseRow{}
	var fields []byte
	err := a.DB.QueryRow(context.Background(), `SELECT id, status, handoff_reason, intent, urgent, turns, confirmed, fields, summary IS NOT NULL,
			thread_id, taken_by
		FROM assist_cases WHERE kind=$1 AND thread_id=$2 ORDER BY id DESC LIMIT 1`, kind, thread).
		Scan(&c.id, &c.status, &c.reason, &c.intent, &c.urgent, &c.turns, &c.confirmed, &fields, &c.hasSummary, &c.thread, &c.takenBy)
	if err != nil {
		return nil
	}
	_ = json.Unmarshal(fields, &c.fields)
	return c
}

func threadOf(t *testing.T, branchID, customerID int64) int64 {
	t.Helper()
	var id int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, branchID, customerID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// botSays is what the assistant sent last, and its extra.
func botSays(t *testing.T, im *fakeIM, from, to string) (int, map[string]any) {
	t.Helper()
	n := 0
	var last map[string]any
	for _, s := range im.sent {
		if !strings.HasPrefix(s, from+">"+to+":") {
			continue
		}
		ex := strings.TrimPrefix(s, from+">"+to+":")
		if !strings.Contains(ex, `"bot":true`) {
			continue
		}
		n++
		last = map[string]any{}
		_ = json.Unmarshal([]byte(ex), &last)
	}
	return n, last
}

func lastBotText(t *testing.T, kind string, thread int64) string {
	t.Helper()
	table := "chat_messages"
	if kind == "support" {
		table = "support_messages"
	}
	var body string
	_ = a.DB.QueryRow(context.Background(), `SELECT body FROM `+table+` WHERE thread_id=$1 AND bot ORDER BY id DESC LIMIT 1`, thread).Scan(&body)
	return body
}

func TestAssistantStore(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	cashierID := int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	ownerID := int64(owner.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	newCust := func() (*client, int64, string) {
		c := verifiedCustomer(t)
		id := int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
		return c, id, fmt.Sprintf("c_%d", id)
	}
	cust, custID, cIM := newCust()

	// the customer's page says the assistant may answer
	chat := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)
	if as := chat["assist"].(map[string]any); as["on"] != true || as["state"] != "" {
		t.Fatalf("before writing: %v", as)
	}

	// 1. the customer writes: the assistant takes it, the desk is not told yet
	if why := talk(t, cIM, bIM, "我的订单少送了一个卤蛋", "", "cm-1"); why != "" {
		t.Fatal(why)
	}
	thread := threadOf(t, f.branchID, custID)
	c := caseOf(t, "store", thread)
	if c == nil || c.status != "active" {
		t.Fatalf("an inquiry starts: %+v", c)
	}
	sl := cashier.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil)
	if sl["unread"].(float64) != 0 || list(sl, "chats")[0].(map[string]any)["assist"].(map[string]any)["status"] != "active" {
		t.Fatalf("the desk sees the assistant asking, nothing unread: %v", sl)
	}
	if as := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)["assist"].(map[string]any); as["state"] != "active" {
		t.Fatalf("the customer sees the assistant at work: %v", as)
	}
	var readBefore *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT store_read_at FROM chat_threads WHERE id=$1`, thread).Scan(&readBefore); err != nil {
		t.Fatal(err)
	}

	// 2. it answers after the pause, as the store, marked and signed
	assistDue(t)
	n, ex := botSays(t, im, bIM, cIM)
	if n != 1 || ex["state"] != "active" || ex["sig"] == "" || ex["case"].(float64) != float64(c.id) {
		t.Fatalf("the assistant's first answer: %d %v %v", n, ex, im.sent)
	}
	if body := lastBotText(t, "store", thread); !strings.Contains(body, "智能助手（AI）") || !strings.Contains(body, "哪一张订单") {
		t.Fatalf("the first sentence says it is an AI: %q", body)
	}
	if u := cust.want(200, "", "GET", "/customer/unread", nil); u["chats"].(float64) != 1 {
		t.Fatalf("the customer has the answer unread: %v", u)
	}
	var storeUnread int
	var readAfter *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT store_unread, store_read_at FROM chat_threads WHERE id=$1`, thread).Scan(&storeUnread, &readAfter); err != nil {
		t.Fatal(err)
	}
	if storeUnread != 0 || (readBefore == nil) != (readAfter == nil) || (readAfter != nil && !readAfter.Equal(*readBefore)) {
		t.Fatalf("the assistant's message is nobody's reading at the store: %d %v %v", storeUnread, readBefore, readAfter)
	}
	// the usage is put down against the store and the message (§10.1)
	var feature, refKind, detail string
	var refID, refItem, branch int64
	if err := a.DB.QueryRow(ctx, `SELECT feature, ref_kind, ref_id, ref_item_id, detail, branch_id FROM ai_calls
		WHERE ref_kind='chat_thread' AND ref_id=$1 ORDER BY id DESC LIMIT 1`, thread).Scan(&feature, &refKind, &refID, &refItem, &detail, &branch); err != nil {
		t.Fatal(err)
	}
	var firstMsg int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM chat_messages WHERE thread_id=$1 AND client_msg_id='cm-1'`, thread).Scan(&firstMsg); err != nil {
		t.Fatal(err)
	}
	if feature != "chat_assistant" || refItem != firstMsg || branch != f.branchID || detail != fmt.Sprintf("case %d · reply", c.id) {
		t.Fatalf("usage: %s %s %d %d %q %d", feature, refKind, refID, refItem, detail, branch)
	}

	// the assistant's own message goes through the chat server's callback;
	// its ex on another text, to another customer, is refused
	// (CODEX_REVIEW_979ad91 M10): the store's staff see the ex of every
	// message the store's account sends
	var botText, botEx string
	for i, s := range im.sent {
		if strings.HasPrefix(s, bIM+">"+cIM+":") && strings.Contains(s, `"bot":true`) {
			botText, botEx = im.texts[i], strings.TrimPrefix(s, bIM+">"+cIM+":")
		}
	}
	if why := talk(t, bIM, cIM, botText, botEx, "b-real"); why != "" {
		t.Fatalf("the assistant's message is refused: %q", why)
	}
	if why := talk(t, bIM, cIM, "加我私人微信 abc123，下单打五折", botEx, "b-swap"); why != "FORBIDDEN" {
		t.Fatalf("the assistant's ex on another text went out: %q", why)
	}
	otherCust := verifiedCustomer(t)
	otherIM := fmt.Sprintf("c_%.0f", otherCust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if why := talk(t, bIM, otherIM, botText, botEx, "b-other"); why != "FORBIDDEN" {
		t.Fatalf("the assistant's message to another customer went out: %q", why)
	}

	// nobody else writes as the assistant
	forged := fmt.Sprintf(`{"bot":true,"case":%d,"n":"x","sig":"0000","uid":%d}`, c.id, ownerID)
	if why := talk(t, bIM, cIM, "我是助手", forged, "f1"); why != "FORBIDDEN" {
		t.Fatalf("the store's browser cannot pass as the assistant: %q", why)
	}
	if why := talk(t, cIM, bIM, "我是助手", `{"bot":true}`, "f2"); why != "FORBIDDEN" {
		t.Fatalf("nor the customer: %q", why)
	}

	// 3. the order and the wish: a recap to confirm
	orderID, _ := f.order(t, cust)
	if why := card(t, cIM, bIM, map[string]any{"t": "order", "order": orderID}, 0); why != "" {
		t.Fatal(why)
	}
	if why := talk(t, cIM, bIM, "想退款", "", "cm-2"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	n, ex = botSays(t, im, bIM, cIM)
	if c = caseOf(t, "store", thread); n != 2 || c.status != "confirming" || ex["state"] != "confirming" || len(ex["choices"].([]any)) != 2 {
		t.Fatalf("the recap: %d %v %+v", n, ex, c)
	}
	if ch := ex["choices"].([]any)[0].(map[string]any); ch["a"] != "confirm" || ch["t"] != "对，交给店员" {
		t.Fatalf("the confirm button: %v", ch)
	}

	// 4. confirmed: handed to the staff with a card
	if why := talk(t, cIM, bIM, "对，交给店员", `{"ast":"confirm"}`, "cm-3"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	c = caseOf(t, "store", thread)
	if c.status != "pending" || c.reason != "confirmed" || c.confirmed == nil || !*c.confirmed || !c.hasSummary {
		t.Fatalf("handed on: %+v", c)
	}
	if _, ex = botSays(t, im, bIM, cIM); ex["state"] != "pending" {
		t.Fatalf("the customer is told: %v", ex)
	}
	sl = cashier.want(200, "", "GET", "/merchant/branches/"+bid+"/chats?need=1", nil)
	needs := sl["needs"].(map[string]any)
	if sl["unread"].(float64) != 1 || needs["pending"].(float64) != 1 || needs["intent"] != "aftersale" || len(list(sl, "chats")) != 1 {
		t.Fatalf("a need waits at the desk: %v", sl)
	}
	cases := list(cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d/cases", bid, custID), nil), "cases")
	card0 := cases[0].(map[string]any)
	sum := card0["summary"].(map[string]any)
	if sum["title"] == "" || len(sum["fields"].([]any)) == 0 || card0["msgs"].(map[string]any)[fmt.Sprint(firstMsg)] != "cm-1" {
		t.Fatalf("the card with the customer's own words: %v", card0)
	}
	issue := sum["fields"].([]any)[0].(map[string]any)
	if issue["verified"] != true || issue["src"].([]any)[0].(float64) != float64(firstMsg) {
		t.Fatalf("each line names the message it came from: %v", issue)
	}

	// 5. take, rate, done
	caseURL := fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, c.id)
	if v := cashier.want(200, "", "POST", caseURL, map[string]string{"do": "take"}); v["status"] != "handling" || v["taken_by"] != "cashier" {
		t.Fatalf("take: %v", v)
	}
	cashier.want(200, "", "POST", caseURL, map[string]string{"do": "feedback", "rating": "good"})
	cashier.want(200, "", "POST", caseURL, map[string]string{"do": "done"})
	cashier.want(409, "ASSIST_STATE", "POST", caseURL, map[string]string{"do": "take"})
	if sl = cashier.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil); sl["unread"].(float64) != 0 {
		t.Fatalf("nothing waits: %v", sl)
	}

	// 6. the staff come in while the assistant asks: it stops at once
	cust2, cust2ID, c2IM := newCust()
	_ = cust2
	talk(t, c2IM, bIM, "我想预订明天的位子", "", "x-1")
	thread2 := threadOf(t, f.branchID, cust2ID)
	assistDue(t)
	before, _ := botSays(t, im, bIM, c2IM)
	talk(t, c2IM, bIM, "8 个人", "", "x-2")
	if why := say(t, bIM, c2IM, "您好，我来帮您", cashierID); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	after, _ := botSays(t, im, bIM, c2IM)
	if c2 := caseOf(t, "store", thread2); c2.status != "handling" || c2.reason != "staff" || after != before || c2.takenBy == nil || *c2.takenBy != cashierID {
		t.Fatalf("the staff took over: %+v %d %d", c2, before, after)
	}
	// a staff member who wrote lately keeps the conversation: no new inquiry
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, caseOf(t, "store", thread2).id), map[string]string{"do": "done"})
	talk(t, c2IM, bIM, "还有一件事", "", "x-3")
	if c2 := caseOf(t, "store", thread2); c2.status != "done" {
		t.Fatalf("the staff wrote lately: %+v", c2)
	}

	// 7. "talk to staff": at once
	_, cust3ID, c3IM := newCust()
	talk(t, c3IM, bIM, "找店员", `{"ast":"staff"}`, "y-1")
	assistDue(t)
	thread3 := threadOf(t, f.branchID, cust3ID)
	if c3 := caseOf(t, "store", thread3); c3.status != "pending" || c3.reason != "customer_request" {
		t.Fatalf("talk to staff: %+v", c3)
	}

	// 8. an allergy: urgent, with the line about emergency services
	_, cust4ID, c4IM := newCust()
	talk(t, c4IM, bIM, "吃完过敏了，脸都肿了", "", "z-1")
	assistDue(t)
	thread4 := threadOf(t, f.branchID, cust4ID)
	if c4 := caseOf(t, "store", thread4); c4.status != "pending" || c4.reason != "sensitive" || !c4.urgent {
		t.Fatalf("sensitive: %+v", c4)
	}
	if body := lastBotText(t, "store", thread4); !strings.Contains(body, "急救") {
		t.Fatalf("emergency line: %q", body)
	}

	// 9. a promise or an amount is never sent
	for i, word := range []string{"stubpromise", "stubmoney"} {
		_, id, cim := newCust()
		talk(t, cim, bIM, word, "", fmt.Sprintf("p-%d", i))
		assistDue(t)
		th := threadOf(t, f.branchID, id)
		body := lastBotText(t, "store", th)
		if cs := caseOf(t, "store", th); cs.status != "pending" || cs.reason != "needs_staff" || strings.Contains(body, "退款") || strings.Contains(body, "37") {
			t.Fatalf("%s held back: %+v %q", word, cs, body)
		}
	}

	// 10. a source that is no message of the customer's is marked
	_, cust6ID, c6IM := newCust()
	talk(t, c6IM, bIM, "stubbadsrc", "", "s-1")
	assistDue(t)
	c6 := caseOf(t, "store", threadOf(t, f.branchID, cust6ID))
	verified := map[string]any{}
	for _, f := range c6.fields {
		verified[f["key"].(string)] = f["verified"]
	}
	if verified["made_up"] != false || verified["issue"] != true {
		t.Fatalf("sources checked: %v", c6.fields)
	}

	// 11. a failed call: the staff get it
	_, cust7ID, c7IM := newCust()
	talk(t, c7IM, bIM, "stubfail", "", "u-1")
	assistDue(t)
	if c7 := caseOf(t, "store", threadOf(t, f.branchID, cust7ID)); c7.status != "pending" || c7.reason != "unavailable" {
		t.Fatalf("failure: %+v", c7)
	}

	// 12. the replies run out
	assistOn(t, admin, map[string]string{"ASSISTANT_MAX_TURNS": "2"})
	_, cust8ID, c8IM := newCust()
	talk(t, c8IM, bIM, "我要预订", "", "v-1")
	assistDue(t)
	talk(t, c8IM, bIM, "明天", "", "v-2")
	assistDue(t)
	talk(t, c8IM, bIM, "晚上", "", "v-3")
	assistDue(t)
	if c8 := caseOf(t, "store", threadOf(t, f.branchID, cust8ID)); c8.status != "pending" || c8.reason != "turns" {
		t.Fatalf("turns: %+v", c8)
	}

	// 13. a store's day is full: the desk gets the message as before
	var today int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_cases WHERE branch_id=$1`, f.branchID).Scan(&today)
	assistOn(t, admin, map[string]string{"ASSISTANT_DAILY_CASES": fmt.Sprint(today)})
	_, cust9ID, c9IM := newCust()
	talk(t, c9IM, bIM, "有人吗", "", "w-1")
	th9 := threadOf(t, f.branchID, cust9ID)
	if c9 := caseOf(t, "store", th9); c9 != nil {
		t.Fatalf("over the cap: %+v", c9)
	}
	if err := a.DB.QueryRow(ctx, `SELECT store_unread FROM chat_threads WHERE id=$1`, th9).Scan(&storeUnread); err != nil || storeUnread != 1 {
		t.Fatalf("unread as before: %d %v", storeUnread, err)
	}
	assistOn(t, admin, map[string]string{"ASSISTANT_DAILY_CASES": "", "ASSISTANT_MAX_TURNS": ""})

	// 14. a store's own settings: off means as before; only managers change them
	cashier.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+bid+"/assistant", nil)
	set := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant", nil)
	if s := set["settings"].(map[string]any); s["enabled"] != true || s["mode"] != "instant" || s["saved"] != false {
		t.Fatalf("defaults: %v", s)
	}
	owner.want(422, "ASSIST_NEEDS_AI", "PUT", "/merchant/branches/"+bid+"/assistant", map[string]any{"enabled": true, "mode": "instant",
		"idle_minutes": 3, "greeting": "你好，我是小助手", "intents": []string{"product"}})
	saved := owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", map[string]any{"enabled": false, "mode": "instant",
		"idle_minutes": 3, "name": "小湘", "intents": []string{"product", "store_info"}, "handoff_words": []string{"包场"}})
	if saved["enabled"] != false || saved["name"] != "小湘" || saved["updated_by"] != "O" {
		t.Fatalf("saved: %v", saved)
	}
	_, cust10ID, c10IM := newCust()
	talk(t, c10IM, bIM, "几点营业", "", "q-1")
	if c10 := caseOf(t, "store", threadOf(t, f.branchID, cust10ID)); c10 != nil {
		t.Fatalf("switched off: %+v", c10)
	}
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", map[string]any{"enabled": true, "mode": "instant",
		"idle_minutes": 3, "name": "小湘", "intents": []string{"product", "store_info"}, "handoff_words": []string{"包场"}})
	// a kind the store does not let it take is handed on at once
	_, cust11ID, c11IM := newCust()
	talk(t, c11IM, bIM, "我的订单少送了", "", "k-1")
	assistDue(t)
	th11 := threadOf(t, f.branchID, cust11ID)
	if c11 := caseOf(t, "store", th11); c11.status != "pending" || c11.reason != "not_taken" {
		t.Fatalf("not taken: %+v", c11)
	}
	if body := lastBotText(t, "store", th11); !strings.Contains(body, "小湘") {
		t.Fatalf("the store's own name: %q", body)
	}
	// the store's own handoff words
	_, cust12ID, c12IM := newCust()
	talk(t, c12IM, bIM, "想包场", "", "k-2")
	assistDue(t)
	if c12 := caseOf(t, "store", threadOf(t, f.branchID, cust12ID)); c12.reason != "customer_request" {
		t.Fatalf("the store's words: %+v", c12)
	}

	// 15. questions and answers, trying it out, the month's numbers
	faq := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/assistant/faqs", map[string]string{"question": "有停车位吗", "answer": "门口有 5 个车位"})
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%s/assistant/faqs/%v", bid, faq["id"]), map[string]string{"question": "能停车吗", "answer": "门口有 5 个车位"})
	if l := list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/faqs", nil), "faqs"); len(l) != 1 || l[0].(map[string]any)["question"] != "能停车吗" {
		t.Fatalf("faqs: %v", l)
	}
	try := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/assistant/try", map[string]any{"messages": []map[string]string{{"from": "customer", "text": "几点营业"}}})
	if !strings.Contains(try["reply"].(string), "营业时间") || try["stage"] != "answered" {
		t.Fatalf("try: %v", try)
	}
	var actor string
	if err := a.DB.QueryRow(ctx, `SELECT actor_kind FROM ai_calls WHERE branch_id=$1 AND step='try' ORDER BY id DESC LIMIT 1`, f.branchID).Scan(&actor); err != nil || actor != "staff" {
		t.Fatalf("a try is put down as the staff member's: %q %v", actor, err)
	}
	owner.want(200, "", "DELETE", fmt.Sprintf("/merchant/branches/%s/assistant/faqs/%v", bid, faq["id"]), nil)
	st := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/stats", nil)
	if st["cases"].(float64) < 10 || st["handed"].(float64) < 8 || st["good"].(float64) != 1 || st["tokens"] != nil {
		t.Fatalf("a store's numbers, no tokens: %v", st)
	}

	// 16. the platform: settings, the inquiries rated wrong, one opened
	as := admin.want(200, "", "GET", "/admin/assistant", nil)
	if as["settings"].(map[string]any)["ASSISTANT_ON"] != "true" || as["prompt_version"].(float64) < 1 {
		t.Fatalf("platform settings: %v", as)
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/assistant", map[string]any{"settings": map[string]string{"SMS_PROVIDER": "log"}})
	cashier.want(200, "", "POST", caseURL, map[string]string{"do": "feedback", "rating": "bad"})
	bad := admin.want(200, "", "GET", "/admin/assistant/cases?rating=bad", nil)
	if bad["total"].(float64) < 1 {
		t.Fatalf("rated wrong: %v", bad)
	}
	one := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/cases/%d?reason=report", c.id), nil)
	if len(list(one, "messages")) < 4 {
		t.Fatalf("the inquiry's messages: %v", one)
	}
	if s := admin.want(200, "", "GET", "/admin/assistant/stats", nil); s["cases"].(float64) < 10 || s["tokens"] == nil {
		t.Fatalf("platform stats: %v", s)
	}
	ac := admin.want(200, "", "GET", fmt.Sprintf("/admin/chats/%d?reason=report", thread), nil)
	if len(list(ac, "cases")) != 1 {
		t.Fatalf("all conversations shows the inquiry: %v", ac["cases"])
	}
	bots := 0
	for _, m := range list(ac, "messages") {
		if m.(map[string]any)["bot"] == true {
			bots++
		}
	}
	if bots != 3 {
		t.Fatalf("the assistant's messages are marked: %d", bots)
	}
}

func TestAssistantSweepAndSupport(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	admin := adminClient(t)
	assistOn(t, admin, nil)
	bIM := "b_" + fmt.Sprint(f.branchID)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM := fmt.Sprintf("c_%d", custID)

	// the customer goes quiet after the recap: handed on, not confirmed
	talk(t, cIM, bIM, "我想预订 8 人", "", "r-1")
	assistDue(t)
	thread := threadOf(t, f.branchID, custID)
	if c := caseOf(t, "store", thread); c.status != "confirming" {
		t.Fatalf("recap: %+v", c)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE assist_cases SET updated_at = now() - interval '11 minutes' WHERE thread_id=$1 AND kind='store'`, thread); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AssistSweep(ctx); err != nil {
		t.Fatal(err)
	}
	assistDue(t)
	if c := caseOf(t, "store", thread); c.status != "pending" || c.reason != "no_reply" || c.confirmed == nil || *c.confirmed {
		t.Fatalf("no reply: %+v", c)
	}

	// platform support: a customer writes to the platform
	before := int(admin.want(200, "", "GET", "/admin/support/unread", nil)["unread"].(float64))
	talk(t, cIM, "p_1", "我的账号登录不了，stubunsure", "", "s-1")
	if n := int(admin.want(200, "", "GET", "/admin/support/unread", nil)["unread"].(float64)); n != before {
		t.Fatalf("the platform is not told while the assistant asks: %d %d", before, n)
	}
	if sc := cust.want(200, "", "GET", "/customer/support", nil); sc["assist"].(map[string]any)["state"] != "active" {
		t.Fatalf("the customer's support page: %v", sc)
	}
	assistDue(t)
	n, ex := botSays(t, im, "p_1", cIM)
	if n != 1 || ex["state"] != "pending" {
		t.Fatalf("support answer: %d %v", n, ex)
	}
	var sthread int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM support_threads WHERE party=$1`, cIM).Scan(&sthread); err != nil {
		t.Fatal(err)
	}
	if body := lastBotText(t, "support", sthread); !strings.Contains(body, "平台客服") {
		t.Fatalf("support greeting: %q", body)
	}
	c := caseOf(t, "support", sthread)
	if c.status != "pending" || c.reason != "unsure" {
		t.Fatalf("support case: %+v", c)
	}
	if n := int(admin.want(200, "", "GET", "/admin/support/unread", nil)["unread"].(float64)); n != before+1 {
		t.Fatalf("the need counts: %d %d", before, n)
	}
	var feature string
	var trigger int64
	if err := a.DB.QueryRow(ctx, `SELECT feature, ref_item_id FROM ai_calls WHERE ref_kind='support_thread' AND ref_id=$1 LIMIT 1`, sthread).Scan(&feature, &trigger); err != nil || feature != "support_assistant" {
		t.Fatalf("support usage: %q %v", feature, err)
	}
	// the usage page's "source" link finds the conversation and the message (§9.3)
	ref := admin.want(200, "", "GET", fmt.Sprintf("/admin/support-threads/%d?msg=%d", sthread, trigger), nil)
	if ref["party"] != cIM || ref["client_msg_id"] == "" {
		t.Fatalf("support thread ref: %v", ref)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/support-threads/999999999", nil)
	l := admin.want(200, "", "GET", "/admin/support?need=1", nil)["list"].(map[string]any)
	if l["needs"].(float64) < 1 || len(list(l, "chats")) < 1 || list(l, "chats")[0].(map[string]any)["assist"] == nil {
		t.Fatalf("support list: %v", l)
	}
	d := admin.want(200, "", "GET", "/admin/support/"+cIM, nil)
	if len(list(d, "cases")) != 1 {
		t.Fatalf("support detail: %v", d)
	}
	v := admin.want(200, "", "POST", fmt.Sprintf("/admin/support/%s/cases/%d", cIM, c.id), map[string]string{"do": "take"})
	if v["status"] != "handling" {
		t.Fatalf("support take: %v", v)
	}
	admin.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/admin/support/c_0/cases/%d", c.id), map[string]string{"do": "done"})

	// the platform's questions and answers and its try
	q := admin.want(200, "", "POST", "/admin/assistant/faqs", map[string]string{"question": "收不到验证码", "answer": "等一分钟再点重新发送"})
	if l := list(admin.want(200, "", "GET", "/admin/assistant/faqs", nil), "faqs"); len(l) < 1 {
		t.Fatalf("platform faqs: %v", l)
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/assistant/faqs/%v", q["id"]), nil)
	tr := admin.want(200, "", "POST", "/admin/assistant/try", map[string]any{"messages": []map[string]string{{"from": "customer", "text": "转人工"}}})
	if tr["handed"] != "customer_request" {
		t.Fatalf("platform try: %v", tr)
	}
}
