package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/config"
)

// Customers' details kept from the models (docs/SECURITY_DESIGN.md Q12,
// Q13): what the placeholders take and leave, and which lines may be sent
// customers' chats.

func TestVeilHides(t *testing.T) {
	v := newAIVeil([]veilWord{{"王小明", "NAME"}, {"Ayala Avenue 6750", "ADDR"}, {"Li", "NAME"}, {"Ann", "NAME"}, {"x", "ADDR"}})
	for _, c := range []struct{ in, want string }{
		{"我的电话 +63 917 123 4567，送到 Ayala Avenue 6750", "我的电话 [PHONE_1]，送到 [ADDR_1]"},
		{"打 13800138000 或 0917-123-4567", "打 [PHONE_2] 或 [PHONE_3]"},
		{"香港 9123 4567", "香港 [PHONE_4]"},
		{"邮箱 wang.xm+food@example.com.ph 谢谢", "邮箱 [EMAIL_1] 谢谢"},
		{"身份证110101199003071234，护照 E12345678", "身份证[ID_1]，护照 [ID_2]"},
		{"3栋2单元1203室 王小明收", "[ADDR_2] [NAME_1]收"},
		{"放 12楼1203室 门口", "放 [ADDR_3] 门口"},
		{"Unit 12-03 Tower One, #05-11", "[ADDR_4] Tower One, [ADDR_5]"},
		{"Ann said hi to Annual Li", "[NAME_2] said hi to Annual Li"},
		// what is not a detail stays as it is
		{"明天 2026-12-05 14:00 两位", "明天 2026-12-05 14:00 两位"},
		{"数量 10 20 30 40 50", "数量 10 20 30 40 50"},
		{"价钱 12.50 13.00 14.00，合计 1,250.00", "价钱 12.50 13.00 14.00，合计 1,250.00"},
		{"要一个 5层蛋糕，送到 3楼", "要一个 5层蛋糕，送到 3楼"},
		{"订单 S-1532、P-000231，快递 SF1234567890", "订单 S-1532、P-000231，快递 SF1234567890"},
		{"再打 13800138000", "再打 [PHONE_2]"},
	} {
		if got := v.hide(c.in); got != c.want {
			t.Errorf("hide(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if got := v.show("已记下 [PHONE_2]，送到 [ADDR_1]，[PHONE_9] 不认识", false); got != "已记下 13800138000，送到 Ayala Avenue 6750，[PHONE_9] 不认识" {
		t.Fatalf("show: %q", got)
	}
	q := newAIVeil([]veilWord{{`Tower "A" \ 5`, "ADDR"}})
	hidden := q.hide(`送到 Tower "A" \ 5`)
	out := q.show(`{"addr":"`+strings.TrimPrefix(hidden, "送到 ")+`"}`, true)
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil || got["addr"] != `Tower "A" \ 5` {
		t.Fatalf("a detail goes back into JSON as a string: %s %v", out, err)
	}
	// the request: system and text parts, the caller's own left alone
	parts := []aiPart{{Text: "电话 13800138000"}, {Data: []byte("13800138000"), MediaType: "image/png"}}
	req := newAIVeil(nil).cover(aiRequest{System: "店铺电话 0917-555-0000", Parts: parts})
	if !strings.HasPrefix(req.System, "店铺电话 [PHONE_1]") || !strings.Contains(req.System, "PRIVACY") || req.Parts[0].Text != "电话 [PHONE_2]" ||
		string(req.Parts[1].Data) != "13800138000" || parts[0].Text != "电话 13800138000" {
		t.Fatalf("cover: %+v", req)
	}
}

func TestPrivateLines(t *testing.T) {
	private := withAIUse(context.Background(), AIUse{Feature: "chat_assistant", BranchID: 5})
	plain := AIUse{Feature: "translate_menu"}
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Tier: 1}, lineSpec{RelayID: 2, KeyID: 21, Tier: 2, ChatOK: true})
	for i := 0; i < 20; i++ {
		l, _, err := g.pick(aiUseFrom(private), aiRequest{Model: "m"}, "realtime", 100, false, map[int]bool{}, map[int64]bool{})
		if err != nil || l.keyID != 21 {
			t.Fatalf("a customer's chat goes to the marked line only: %v %v", l, err)
		}
		if l, _, _ := g.pick(plain, aiRequest{Model: "m"}, "normal", 100, false, map[int]bool{}, map[int64]bool{}); l.keyID != 11 {
			t.Fatalf("other work keeps its main line: %v", l.keyID)
		}
	}
	if !g.chatOn() {
		t.Fatal("a marked line is on")
	}
	// a pinned request of a chat to a line that is not marked
	if _, _, err := g.pick(aiUseFrom(private), aiRequest{Model: "m", Line: 11}, "realtime", 1, false, map[int]bool{}, map[int64]bool{}); asAIError(err).Code != "no_line" {
		t.Fatalf("pinned: %v", err)
	}
	if l := g.BatchLine("m", true); l != nil {
		t.Fatalf("no line takes batches: %v", l)
	}
	// none marked: chats have no line, other work goes on
	g = testLines(t, lineSpec{RelayID: 1, KeyID: 11})
	_, _, err := g.pick(AIUse{Feature: "parcel_label"}, aiRequest{Model: "m"}, "normal", 1, false, map[int]bool{}, map[int64]bool{})
	if e := asAIError(err); e.Code != "no_line" || !strings.Contains(e.Msg, "customers' chats") || g.chatOn() {
		t.Fatalf("no marked line: %v", err)
	}
	if _, _, err := g.pick(plain, aiRequest{Model: "m"}, "normal", 1, false, map[int]bool{}, map[int64]bool{}); err != nil {
		t.Fatal(err)
	}
	// which uses are private
	for u, want := range map[AIUse]bool{{Feature: "support_assistant"}: true, {Feature: "chat_translate"}: true, {Feature: "assistant_debug"}: true,
		{Feature: "community_review", RefKind: "group"}: true, {Feature: "community_review", RefKind: "post"}: false, {Feature: "menu_image_read"}: false,
		{Feature: "translate_post"}: false} {
		if aiPrivate(u) != want {
			t.Errorf("aiPrivate(%+v) = %v", u, !want)
		}
	}
	// Anthropic itself, and the makers' own addresses from the environment
	if l, _ := newRelayLine(lineSpec{Kind: "anthropic"}); !l.chatOK {
		t.Fatal("Anthropic itself takes chats")
	}
	for base, want := range map[string]bool{"https://api.openai.com/v1": true, "https://api.anthropic.com": true, "https://relay.example.com": false} {
		s, ok, err := envLineSpec(config.Config{AIRelayBaseURL: base, AIRelayAPIKey: "sk-relay-test-123456", AIRelayProtocol: "openai"})
		if err != nil || !ok || s.ChatOK != want {
			t.Errorf("%s: chat %v, want %v (%v)", base, s.ChatOK, want, err)
		}
	}
	if s, _, _ := envLineSpec(config.Config{AIRelayBaseURL: "https://relay.example.com", AIRelayChatOK: true}); !s.ChatOK {
		t.Fatal("AI_RELAY_CHAT_OK marks the environment's relay")
	}
}

// TestVeilThroughGateway: the relay sees placeholders, the caller the details.
func TestVeilThroughGateway(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(name string, v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		}
		ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_1", "type": "message",
			"role": "assistant", "model": "m", "content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "text_delta", "text": "好的 [NAME_1]，我们打 [PHONE_1] 联系您"}})
		ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]any{"output_tokens": 2}})
		ev("message_stop", map[string]any{"type": "message_stop"})
	}))
	t.Cleanup(srv.Close)
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "k1", BaseURL: srv.URL, ChatOK: true})
	ctx := withAIVeil(withAIUse(context.Background(), AIUse{Feature: "chat_assistant"}), []veilWord{{"王小明", "NAME"}})
	res, err := g.Call(ctx, aiRequest{Model: "m", MaxTokens: 50, Parts: []aiPart{{Text: "我是王小明，电话 13800138000"}}})
	if err != nil || res.Text != "好的 王小明，我们打 13800138000 联系您" {
		t.Fatalf("answer: %v %+v", err, res)
	}
	// other work is sent as it is
	if _, err := g.Call(withAIUse(context.Background(), AIUse{Feature: "translate_menu"}), aiRequest{Model: "m", Parts: []aiPart{{Text: "电话 13800138000"}}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || strings.Contains(bodies[0], "13800138000") || strings.Contains(bodies[0], "王小明") ||
		!strings.Contains(bodies[0], "[PHONE_1]") || !strings.Contains(bodies[0], "[NAME_1]") || !strings.Contains(bodies[1], "13800138000") {
		t.Fatalf("sent: %v", bodies)
	}
}
