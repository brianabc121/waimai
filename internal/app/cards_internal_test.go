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

// No sending to conditions between 21:00 and 9:00 of the store's day (§8.4).
func TestQuietLeft(t *testing.T) {
	manila, _ := time.LoadLocation("Asia/Manila")
	at := func(h, m int) time.Time { return time.Date(2026, 11, 30, h, m, 0, 0, manila) }
	for _, c := range []struct {
		now  time.Time
		from int
		to   int
		want time.Duration
	}{
		{at(20, 59), 21, 9, 0},
		{at(21, 0), 21, 9, 12 * time.Hour},
		{at(23, 30), 21, 9, 9*time.Hour + 30*time.Minute},
		{at(8, 15), 21, 9, 45 * time.Minute},
		{at(9, 0), 21, 9, 0},
		{at(13, 0), 12, 14, time.Hour}, // a window within the day
		{at(14, 0), 12, 14, 0},
		{at(3, 0), 9, 9, 0}, // the same hour: never quiet
	} {
		if got := quietLeft(c.now.UTC(), manila, c.from, c.to); got != c.want {
			t.Errorf("%s %d–%d: %v, want %v", c.now.Format("15:04"), c.from, c.to, got, c.want)
		}
	}
}

// This system's messages for a sending (§11.3): the signature covers the
// sending, who sent it, whether it is an offer, both sides and what it says.
func TestCardSendSig(t *testing.T) {
	a := &App{Secret: []byte("test-secret")}
	body := `[{"k":"item","id":3}]`
	ex := a.signCardSend(5, 7, true, "b_1", "c_2", "cards", body)
	if e, claims := a.cardSendOfEx(ex, "b_1", "c_2", "cards", body); e == nil || !claims || e.Send != 5 || e.UID != 7 || !e.Promo {
		t.Fatalf("its own message: %+v", e)
	}
	for _, c := range []struct{ to, kind, body string }{
		{"c_3", "cards", body}, {"c_2", "cards", `[{"k":"item","id":4}]`}, {"c_2", "text", body},
	} {
		if e, claims := a.cardSendOfEx(ex, "b_1", c.to, c.kind, c.body); e != nil || !claims {
			t.Fatalf("taken for another message: %+v", c)
		}
	}
	var e cardSendEx
	_ = json.Unmarshal([]byte(ex), &e)
	e.Promo = false // an offer passed for an answer
	b, _ := json.Marshal(e)
	if got, _ := a.cardSendOfEx(string(b), "b_1", "c_2", "cards", body); got != nil {
		t.Fatal("the signature covers whether it is an offer")
	}
	if got, claims := a.cardSendOfEx(`{"uid":7}`, "b_1", "c_2", "cards", body); got != nil || claims {
		t.Fatal("a staff message claims nothing")
	}
}
