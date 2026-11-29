package app

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The pieces of docs/MESSAGE_ASSISTANT_COST_DESIGN.md that need no database:
// the models' set, the tiers and their rules, the code's gate, the masking
// of real conversations and the seeded evaluation set (§10.7).

func TestAssistModelsSet(t *testing.T) {
	d := defaultAssistModels("")
	if d.Tiers != 1 || d.Route.Model != assistModelHaiku || d.Reply["m"].Model != assistModelSonnet || d.Judge.Model != assistModelOpus {
		t.Fatalf("the default: understanding with Haiku, every reply with Sonnet (Q20): %+v", d)
	}
	for _, r := range assistTierRules {
		if !d.rule(r) {
			t.Fatalf("rule %s is on by default", r)
		}
	}
	// one tier: every question goes to the normal model, nothing above it
	for _, tier := range assistTierNames {
		if got, s := d.replyFor(tier); got != "m" || s.Model != assistModelSonnet {
			t.Fatalf("one tier: %s answered by %s %s", tier, got, s.Model)
		}
	}
	if d.upTier("m") != "" {
		t.Fatalf("one tier has no tier above")
	}
	two := d
	two.Tiers = 2
	if got, _ := two.replyFor("s"); got != "m" {
		t.Fatalf("two tiers: a simple question goes to the normal model, got %s", got)
	}
	if two.upTier("s") != "l" || two.upTier("m") != "l" || two.upTier("l") != "" {
		t.Fatalf("two tiers: above normal is hard")
	}
	three := d
	three.Tiers = 3
	if got, s := three.replyFor("s"); got != "s" || s.Model != assistModelHaiku {
		t.Fatalf("three tiers: simple with Haiku, got %s %s", got, s.Model)
	}
	if three.upTier("s") != "m" {
		t.Fatalf("three tiers: above simple is normal")
	}

	// a model that is not Claude is saved as typed (§5.2)
	in := AssistModels{Tiers: 2, Route: AssistStep{Model: " qwen-turbo "}, Reply: map[string]AssistStep{"m": {Model: "gpt-4.1-mini", MaxOut: 700},
		"l": {Model: "deepseek/deepseek-chat", Effort: "high"}}, Rules: map[string]bool{"faq_simple": false}}
	m, err := in.clean()
	if err != nil {
		t.Fatal(err)
	}
	if m.Route.Model != "qwen-turbo" || m.Reply["m"].Model != "gpt-4.1-mini" || m.Reply["m"].MaxOut != 700 || m.Reply["l"].Effort != "high" ||
		m.Reply["s"].Model != assistModelHaiku || m.Summary.Model != assistModelSonnet || m.Judge.Model != assistModelOpus {
		t.Fatalf("cleaned: %+v", m)
	}
	if m.rule("faq_simple") || !m.rule("upset_hard") {
		t.Fatalf("rules: %v", m.Rules)
	}
	for _, bad := range []AssistModels{
		{Tiers: 0},
		{Tiers: 4},
		{Tiers: 1, Route: AssistStep{Model: "has space"}},
		{Tiers: 1, Reply: map[string]AssistStep{"m": {Effort: "max"}}},
		{Tiers: 1, Reply: map[string]AssistStep{"m": {MaxOut: 20}}},
		{Tiers: 1, Reply: map[string]AssistStep{"xl": {}}},
		{Tiers: 1, Rules: map[string]bool{"always_opus": true}},
	} {
		if _, err := bad.clean(); err == nil {
			t.Fatalf("took %+v", bad)
		}
	}

	stub := defaultAssistModels("stub")
	if !stub.allStub() || stub.Judge.Model != "stub-judge" {
		t.Fatalf("the stand-in everywhere: %+v", stub)
	}
	legacy := defaultAssistModels("claude-opus-5-5")
	if legacy.Reply["m"].Model != "claude-opus-5-5" || legacy.Route.Model != assistModelHaiku {
		t.Fatalf("the first version's model answers: %+v", legacy)
	}
	if d.talkKey() == three.talkKey() || d.talkKey() != defaultAssistModels("").talkKey() {
		t.Fatalf("the key of what is compared")
	}
}

func tierWorld(m AssistModels, texts ...string) *assistWorld {
	w := &assistWorld{c: &assistCase{Kind: "store"}, models: m}
	for i, t := range texts {
		from := "customer"
		if strings.HasPrefix(t, "A:") {
			from, t = "assistant", strings.TrimPrefix(t, "A:")
			w.c.Turns++
		}
		w.lines = append(w.lines, assistLine{ID: "m" + string(rune('1'+i)), From: from, Text: t, msgID: int64(i + 1)})
	}
	return w
}

func TestAssistTiers(t *testing.T) {
	m := defaultAssistModels("")
	m.Tiers = 3
	for _, c := range []struct {
		name   string
		r      assistRoute
		routed bool
		busy   bool
		faq    float64
		texts  []string
		was    string
		want   string
		why    string
	}{
		{"the sorting failed: normal", assistRoute{}, false, false, 0, []string{"在吗"}, "", "m", "route_failed"},
		{"a FAQ answers it", assistRoute{Intent: "other", Asks: 1}, true, false, 0.8, []string{"可以开发票吗"}, "", "s", "faq"},
		{"a weak FAQ does not", assistRoute{Intent: "other", Asks: 1, Difficulty: "normal"}, true, false, 0.3, []string{"可以开发票吗"}, "", "m", "route"},
		{"opening hours", assistRoute{Intent: "store_info", Asks: 1}, true, false, 0, []string{"几点关门"}, "", "s", "info"},
		{"products are normal", assistRoute{Intent: "product", Asks: 1, Difficulty: "simple"}, true, false, 0, []string{"辣吗"}, "", "m", "intent"},
		{"upset is hard", assistRoute{Intent: "aftersale", Upset: true}, true, false, 0, []string{"太差了"}, "", "l", "upset"},
		{"chasing is hard", assistRoute{Intent: "order_status"}, true, false, 0, []string{"我的单呢", "A:在路上了", "怎么还没到"}, "", "l", "upset"},
		{"two asks go up", assistRoute{Intent: "store_info", Asks: 2, Difficulty: "simple"}, true, false, 0, []string{"几点关门，送不送"}, "", "m", "route+multi"},
		{"the same again goes up", assistRoute{Intent: "other", Difficulty: "normal"}, true, false, 0, []string{"能开票吗", "A:请问抬头？", "能开票吗"}, "", "l", "route+repeat"},
		{"the tier never goes down", assistRoute{Intent: "store_info", Asks: 1}, true, false, 0, []string{"几点关门"}, "l", "l", "kept"},
		{"a busy store answers simply", assistRoute{Intent: "aftersale", Upset: true}, true, true, 0, []string{"太差了"}, "l", "s", "usage"},
	} {
		w := tierWorld(m, c.texts...)
		w.c.Tier = c.was
		if c.faq > 0 {
			w.faq = []assistFAQHit{{ID: "f1", Score: c.faq}}
		}
		got, why := w.assistTier(&c.r, c.routed, c.busy)
		if got != c.want || why != c.why {
			t.Errorf("%s: %s (%s), want %s (%s)", c.name, got, why, c.want, c.why)
		}
	}
	// a rule switched off says nothing
	off := m
	off.Rules = map[string]bool{"info_simple": false, "usage_simple": false}
	w := tierWorld(off, "几点关门")
	if got, _ := w.assistTier(&assistRoute{Intent: "store_info", Asks: 1, Difficulty: "normal"}, true, true); got != "m" {
		t.Fatalf("rules off: %s", got)
	}
}

func TestAssistGate(t *testing.T) {
	for _, s := range []string{"谢谢", "好的", "OK", "thanks!", "👍", "🙏🙏", "嗯嗯。", "ขอบคุณค่ะ", "cảm ơn"} {
		if !isPleasantry(s) {
			t.Errorf("%q needs no model", s)
		}
	}
	for _, s := range []string{"谢谢，几点关门", "好的，那改成周六", "ok can I add a drink", "[图片]", "2", ""} {
		if isPleasantry(s) {
			t.Errorf("%q is a question", s)
		}
	}
	w := tierWorld(defaultAssistModels(""), "谢谢", "好的👍")
	if !w.onlyPleasantries() {
		t.Fatalf("only pleasantries")
	}
	w = tierWorld(defaultAssistModels(""), "谢谢", "几点关门")
	if w.onlyPleasantries() {
		t.Fatalf("a question among them")
	}
}

func TestMaskPII(t *testing.T) {
	in := "我是王小明，电话 +63 917 555 1234，单号 GF-12345，邮箱 wang.xm@example.com，送到海景大厦 18 楼，订 2026-12-01 晚上 7 点"
	got := maskPII(in, []string{"海景大厦 18 楼", "王小明"})
	for _, leak := range []string{"王小明", "917", "GF-12345", "wang.xm", "海景大厦"} {
		if strings.Contains(got, leak) {
			t.Fatalf("%q is still in %q", leak, got)
		}
	}
	if !strings.Contains(got, "2026-12-01") || !strings.Contains(got, "7 点") {
		t.Fatalf("a date is no phone number: %q", got)
	}
}

func TestAssistEvalSeeds(t *testing.T) {
	seeds, err := evalSeeds()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	v1, v2, learn := 0, 0, map[string]int{}
	langs := map[string]bool{}
	for _, c := range seeds {
		if keys[c.Key] {
			t.Fatalf("key %s twice", c.Key)
		}
		keys[c.Key] = true
		switch {
		case strings.HasPrefix(c.Key, "v1-"):
			v1++
		case strings.HasPrefix(c.Key, "v2-"):
			v2++
		case strings.HasPrefix(c.Key, "l-"):
			// the learning's own: a conversation with the staff in it, and
			// whether anything may be learnt from it (V2 §7.5)
			if c.Purpose != "learn" || c.Kind != "store" || c.Expect.Learn != "some" && c.Expect.Learn != "none" ||
				c.Expect.Learn == "none" && c.Expect.Why == "" || c.Messages[len(c.Messages)-1].From != "staff" {
				t.Fatalf("learning seed %s: %+v", c.Key, c)
			}
			learn[c.Expect.Learn]++
			continue
		default:
			t.Fatalf("key %s", c.Key)
		}
		langs[c.Lang] = true
		if c.Kind != "store" && c.Kind != "support" || c.Title == "" || len(c.Messages) == 0 || len(c.Messages) > 30 || c.Purpose != "" {
			t.Fatalf("seed %s: %+v", c.Key, c)
		}
		if last := c.Messages[len(c.Messages)-1]; last.From != "customer" {
			t.Fatalf("seed %s ends with the customer's message", c.Key)
		}
		if in := c.Expect.Intent; in != "" {
			ok := slices.Contains(assistIntents, in)
			if c.Kind == "support" {
				ok = slices.Contains(supportCustomerIntents, in)
			}
			if !ok {
				t.Fatalf("seed %s: intent %s", c.Key, in)
			}
		}
	}
	// docs/MESSAGE_ASSISTANT_DESIGN.md §12.5: 40 in five languages; V2 §13.6: 25 more
	if v1 != 40 || v2 != 25 || learn["some"] != 4 || learn["none"] != 6 {
		t.Fatalf("v1 %d, v2 %d, learning %v", v1, v2, learn)
	}
	for _, l := range []string{"zh", "en", "th", "my", "vi"} {
		if !langs[l] {
			t.Fatalf("no conversation in %s", l)
		}
	}
}

func TestDebugEstimate(t *testing.T) {
	stub := AssistDebugConfig{Label: "A", Models: defaultAssistModels("stub")}
	real := AssistDebugConfig{Label: "B", Models: defaultAssistModels("")}
	if est, unpriced := debugEstimate([]AssistDebugConfig{stub, stub}, AssistStep{Model: "stub-judge"}, 65, true); est != 0 || unpriced {
		t.Fatalf("the stand-in costs nothing: %v %v", est, unpriced)
	}
	est, unpriced := debugEstimate([]AssistDebugConfig{stub, real}, AssistStep{Model: assistModelOpus}, 65, true)
	if est <= 0 || unpriced {
		t.Fatalf("priced models: %v %v", est, unpriced)
	}
	other := real
	other.Models.Reply = map[string]AssistStep{"s": {}, "m": {Model: "some-relay-model"}, "l": {}}
	if _, unpriced := debugEstimate([]AssistDebugConfig{stub, other}, AssistStep{Model: assistModelOpus}, 10, false); !unpriced {
		t.Fatalf("a model without a price is marked")
	}
}

func TestModelPrices(t *testing.T) {
	t.Cleanup(func() { useModelPrices("") })
	if _, ok := aiCost("qwen-max", 1000, 1000, 0, 0); ok {
		t.Fatalf("no price yet")
	}
	useModelPrices(`{"Qwen-Max":{"in":1.6,"out":6.4,"cache_read":0.4}}`)
	c, ok := aiCost("qwen-max", 1_000_000, 1_000_000, 1_000_000, 0)
	if !ok || c < 8.39 || c > 8.41 {
		t.Fatalf("the typed price: %v %v", c, ok)
	}
	for _, bad := range []string{`{`, `{"bad name":{"in":1}}`, `{"x":{"in":-1}}`, `{"x":{"in":20000}}`} {
		if _, err := parseModelPrices(bad); err == nil {
			t.Fatalf("took %s", bad)
		}
	}
}

// The store's offers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5): every amount
// in a reply must be written in what was sent this turn; offers are brought
// up only where they may be; cards name only what was looked up.
func TestAssistOffersRules(t *testing.T) {
	w := &assistWorld{c: &assistCase{Kind: "store"}, branch: &Branch{Slug: "s1"}, settings: &AssistSettings{Promote: true},
		products: []assistProductFact{{ID: "p1", Name: "tea", Price: "₱69", Available: true, Offers: []string{"第二件半价"}, id: 7, pic: "/i.png"}},
		offers: []assistOffer{{ID: "o1", Kind: "order_offer", Text: "满₱300减₱30", forCode: "both", ref: 11},
			{ID: "o2", Kind: "top_up", Text: "充 ₱1,000 · 送 ₱150", ref: 12}}}
	for reply, want := range map[string]string{
		"满₱300减₱30，具体金额以结算页为准。":   "",
		"充 ₱1000 送 ₱150。":         "",
		"tea 标价 ₱69（第二件半价）。":      "",
		"满₱300减₱30，你再点 ₱231 就能用。": "money", // worked out: in no offer's words
		"两杯 tea 是 ₱103.50。":       "money",
		"本店有优惠券：满₱300减₱30。":       "", // a coupon word, but the store's own offer quoted
		"送你一张优惠券。":                "promise",
	} {
		if got := w.assistBlocked(&assistOut{Reply: reply}); got != want {
			t.Errorf("%q: got %q, want %q", reply, got, want)
		}
	}

	cards := w.cardsOf([]string{"p1", "o1", "p1", "p9", "x", "o2", "o1"})
	if len(cards) != 3 || cards[0].K != "item" || cards[0].ID != 7 || cards[0].Tag != "第二件半价" || cards[0].Go != "item" || cards[0].Slug != "s1" ||
		cards[1].K != "offer" || cards[1].ID != 11 || cards[1].For != "both" || cards[1].Go != "store" || cards[2].Go != "offers" {
		t.Fatalf("cards: only what was looked up, once each, three at most: %+v", cards)
	}

	all := []assistOffer{{ID: "o1", Kind: "order_offer", Text: "满₱300减₱30"}, {ID: "o2", Kind: "product_offer", Text: "第二件半价", items: []int64{7}},
		{ID: "o3", Kind: "my_coupon", Text: "满₱200减₱20", expires: time.Now().Add(48 * time.Hour)}}
	w.pickOffers(all, false, true, "product")
	if w.suggest != "o2" || len(w.offers) != 1 {
		t.Fatalf("the offer on the product asked about comes first: %q %+v", w.suggest, w.offers)
	}
	w.products = nil
	if w.pickOffers(all, false, true, "booking"); w.suggest != "o3" {
		t.Fatalf("then the customer's coupon that runs out soon: %q", w.suggest)
	}
	if w.pickOffers(all, true, true, "store_info"); w.suggest != "" || len(w.offers) != 3 {
		t.Fatalf("asked about offers: all of them, none brought up: %q %d", w.suggest, len(w.offers))
	}
	for name, set := range map[string]func(){
		"not in an after-sale":       func() {},
		"not when the store says no": func() { w.settings.Promote = false },
		"once an inquiry":            func() { w.settings.Promote, w.c.PromoMentioned = true, "满₱300减₱30" },
		"once a day":                 func() { w.c.PromoMentioned, w.mentionedLately = "", true },
	} {
		set()
		intent := "product"
		if name == "not in an after-sale" {
			intent = "aftersale"
		}
		if w.pickOffers(all, false, true, intent); w.suggest != "" || len(w.offers) != 0 {
			t.Fatalf("%s: %q %+v", name, w.suggest, w.offers)
		}
	}
	if got := w.mentioned(&assistOut{OfferMentioned: "o1"}); got != "" {
		t.Fatalf("only the offer it was given to bring up counts: %q", got)
	}
}
