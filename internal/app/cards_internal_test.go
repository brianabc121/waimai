package app

import (
	"encoding/json"
	"testing"
	"time"
)

// The assistant's signature covers its cards (docs/CARD_MESSAGE_DESIGN.md
// §4, §11.3): the same text cannot go out as the assistant's under other cards.
func TestAssistSigCoversCards(t *testing.T) {
	a := &App{Secret: []byte("test-secret")}
	at := time.Now().Unix()
	mine := []CardRef{{K: "item", ID: 7}}
	ex := assistEx{Bot: true, Case: 3, Nonce: "n", At: at, C: mine}
	ex.Sig = a.assistSig(3, "n", at, "b_1", "c_2", "看看这个", mine)
	b, _ := json.Marshal(ex)
	if ok, c := a.assistBotEx(string(b), "b_1", "c_2", "看看这个"); !ok || c != 3 {
		t.Fatal("the assistant's own message")
	}
	ex.C = []CardRef{{K: "item", ID: 8}}
	b, _ = json.Marshal(ex)
	if ok, _ := a.assistBotEx(string(b), "b_1", "c_2", "看看这个"); ok {
		t.Fatal("other cards under the same signature")
	}
	ex.C = nil
	b, _ = json.Marshal(ex)
	if ok, _ := a.assistBotEx(string(b), "b_1", "c_2", "看看这个"); ok {
		t.Fatal("the cards taken off")
	}
}

// What a card message may hold (§5.3): one kind, six at most, each once; the
// price the browser says it was sent with is not taken.
func TestReadCards(t *testing.T) {
	refs, err := readCards([]CardRef{{K: "item", ID: 1, P: 5}, {K: "item", ID: 1}, {K: "item", ID: 1, B: 2}, {K: "coupon", ID: 1}})
	if err == nil {
		t.Fatalf("two kinds: %v", refs)
	}
	refs, err = readCards([]CardRef{{K: "item", ID: 1, P: 5}, {K: "item", ID: 1}, {K: "item", ID: 1, B: 2}})
	if err != nil || len(refs) != 2 || refs[0].P != 0 || refs[1].B != 2 {
		t.Fatalf("each once, per brand, no price: %v %v", refs, err)
	}
	if refs, _ = readCards([]CardRef{{K: "coupon", ID: 4, B: 9}}); refs[0].B != 0 {
		t.Fatalf("a coupon has no brand of its own: %v", refs)
	}
	for _, bad := range [][]CardRef{nil, {{K: "poll", ID: 1}}, {{K: "item", ID: 0}}, {{K: "item", ID: 1, B: -1}}} {
		if _, err := readCards(bad); err == nil {
			t.Fatalf("refused: %v", bad)
		}
	}
	seven := []CardRef{}
	for i := int64(1); i <= 7; i++ {
		seven = append(seven, CardRef{K: "item", ID: i})
	}
	if _, err := readCards(seven); err == nil {
		t.Fatal("seven cards")
	}
}
