package app

import (
	"encoding/json"
	"testing"
	"time"
)

// Review 5b80f72, batch 10: the message assistant's own checks (B22a).

// B22a-5: the code's checks read every message since the last answer.
func TestReviewB10SinceAnswer(t *testing.T) {
	w := tierWorld(defaultAssistModels(""), "你好", "A:请问需要什么？", "我吃完食物中毒了", "怎么办")
	var texts []string
	for _, l := range w.customerSinceAnswer() {
		texts = append(texts, l.Text)
	}
	if len(texts) != 2 || texts[0] != "我吃完食物中毒了" || texts[1] != "怎么办" {
		t.Fatalf("since the answer: %v", texts)
	}
}

// B22a-6: the pay of the store's open jobs is an amount the facts gave.
func TestReviewB10JobPayAllowed(t *testing.T) {
	w := &assistWorld{jobs: []assistHireJob{{Title: "服务员", Pay: "₱600–₱800 / 天"}}}
	if why := w.assistBlocked(&assistOut{Reply: "本店在招服务员，₱600–₱800 / 天，点卡片投递。"}); why != "" {
		t.Fatalf("the job's pay held back: %s", why)
	}
	if why := w.assistBlocked(&assistOut{Reply: "本店在招服务员，₱900 / 天。"}); why != "money" {
		t.Fatalf("an amount of nowhere: %q", why)
	}
}

// B22a-7: a "？？" asks for an answer; an emoji alone does not.
func TestReviewB10PunctuationAsks(t *testing.T) {
	for _, s := range []string{"？？", "?", "!!", "？！"} {
		if isPleasantry(s) {
			t.Errorf("%q asks for an answer", s)
		}
	}
	for _, s := range []string{"👍", "🙏🙏", "……"} {
		if !isPleasantry(s) {
			t.Errorf("%q needs no answer", s)
		}
	}
}

// B22a-12: the assistant's own message come back late is still its own.
func TestReviewB10LateBotSignature(t *testing.T) {
	a := &App{Secret: []byte("test-secret")}
	at := time.Now().Add(-6 * time.Minute).Unix()
	ex := assistEx{Bot: true, Case: 3, Nonce: "n", At: at}
	ex.Sig = a.assistSig(3, "n", at, "b_1", "c_2", "好的，我帮你记下了", nil)
	b, _ := json.Marshal(ex)
	if ok, _ := a.assistBotEx(string(b), "b_1", "c_2", "好的，我帮你记下了"); ok {
		t.Fatal("too late to send as the assistant")
	}
	if !a.assistBotLate(string(b), "b_1", "c_2", "好的，我帮你记下了") {
		t.Fatal("signed by the assistant: its own, come back late")
	}
	if a.assistBotLate(string(b), "b_1", "c_2", "别的字") {
		t.Fatal("other words under the signature")
	}
	ex.At = time.Now().Unix()
	ex.Sig = a.assistSig(3, "n", ex.At, "b_1", "c_2", "好的", nil)
	b, _ = json.Marshal(ex)
	if a.assistBotLate(string(b), "b_1", "c_2", "好的") {
		t.Fatal("in time is not late")
	}
}

// B22a-13: "AI" as a word, not the letters inside "available".
func TestReviewB10GreetingSaysAI(t *testing.T) {
	for _, s := range []string{"Hi, Daisy here, available to help!", "Please wait, email us", "我们会尽快回复"} {
		if saysAI(s) {
			t.Errorf("%q does not say it is an AI", s)
		}
	}
	for _, s := range []string{"你好，我是本店的智能助手（AI）", "I'm the store's AI assistant", "AI助手小美为你服务", "(AI) here"} {
		if !saysAI(s) {
			t.Errorf("%q says it", s)
		}
	}
}

// B22b-23: a question with "对不对" or "what's wrong with" does not say
// the answer was wrong; "不对" and "that's wrong" do.
func TestReviewB10WrongWords(t *testing.T) {
	for text, want := range map[string]bool{
		"这样下单对不对？": false, "what's wrong with my order?": false, "我这样写错了吗": false,
		"不对，是晚上八点关门": true, "不对不对": true, "that's wrong": true, "你说错了": true,
	} {
		if got := saysWrong(text); got != want {
			t.Errorf("%q: says wrong %v, want %v", text, got, want)
		}
	}
}

// B22b-24: an answer names the customer by the whole of a nickname they
// chose, not by its first two characters, nor by "微信用户".
func TestReviewB10NicknameWhole(t *testing.T) {
	for _, c := range []struct {
		text, nick string
		want       bool
	}{
		{"可以用微信支付", "微信用户", false},
		{"可以用微信支付", "用户8812", false},
		{"张伟明您好，给您留了一份", "张伟明", true},
		{"张伟您好", "张伟明", false},
		{"we are always open on sundays", "Al", false},
		{"hi al, your table is ready", "Al", true},
	} {
		if got := namesCustomer(c.text, c.nick); got != c.want {
			t.Errorf("%q by %q: %v, want %v", c.text, c.nick, got, c.want)
		}
	}
}

// B22b-4: a product named like one deleted is on sale while one of that
// name is.
func TestReviewB10NamedOnSale(t *testing.T) {
	refs := []namedRef{{id: 1, name: "奶茶", ok: false}, {id: 2, name: "奶茶", ok: true}, {id: 3, name: "鱼头", ok: false}}
	if _, off := named(refs, "有奶茶吗"); off {
		t.Fatal("one of the name is on sale")
	}
	if _, off := named(refs, "还有鱼头吗"); !off {
		t.Fatal("none of the name is on sale")
	}
}

// B22b-6: a comparison's average leaves out what was not scored.
func TestReviewB10DebugTotalsScored(t *testing.T) {
	zero, four := 0, 4
	tot := debugTotals(1, []AssistDebugItem{{Results: []AssistDebugResult{{Cfg: 0, Judge: &zero}}}, {Results: []AssistDebugResult{{Cfg: 0, Judge: &four}}}})
	if tot[0].JudgeAvg == nil || *tot[0].JudgeAvg != 4 {
		t.Fatalf("the judge's average: %v", tot[0].JudgeAvg)
	}
}
