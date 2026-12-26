package app

import (
	"reflect"
	"testing"
)

func recoTestTag(code, life string, words ...string) *RecoTag {
	t := &RecoTag{Code: code, Life: life, Words: words}
	for _, w := range words {
		t.norm = append(t.norm, recoNorm(w))
	}
	return t
}

// The rules of docs/PLAZA_RECO_DESIGN.md §6.2 and §8.1 (RC5, RC38, RC39,
// RC77), each case worked out by hand.
func TestRecoRules(t *testing.T) {
	tags := []*RecoTag{
		recoTestTag("eatout", "normal", "这家店", "好吃", "人均"),
		recoTestTag("cooking", "ever", "做法", "红烧"),
		recoTestTag("drinks", "normal", "奶茶", "咖啡"),
		recoTestTag("hotpot", "normal", "火锅", "毛肚"),
		recoTestTag("deals", "fast", "优惠", "折扣"),
		recoTestTag("ask", "fast", "求推荐"),
	}

	// how far (RC5 ①): what the rules say, and what they leave to the model
	for _, c := range []struct {
		name   string
		f      tagFacts
		travel string
		fixed  bool
	}{
		{"asking for a recommendation never leaves its city", tagFacts{author: "customer", topic: "ask"}, "local_only", true},
		{"a coupon on it: its city", tagFacts{author: "customer", topic: "show", cards: []CardRef{{K: "coupon", ID: 1}}}, "local", true},
		{"a 拼单 on it: its city", tagFacts{author: "customer", cards: []CardRef{{K: "gorder", ID: 1}}}, "local", true},
		{"a meetup's post: its city", tagFacts{author: "customer", meetup: true}, "local", true},
		{"a store's: its city", tagFacts{author: "brand"}, "local", true},
		{"a parcel agent's: its country", tagFacts{author: "brand", parcel: true}, "country", true},
		{"a parcel agent's offer: its city, the card first", tagFacts{author: "brand", parcel: true, cards: []CardRef{{K: "promo", ID: 1}}}, "local", true},
		{"a customer's post with a product card: the model says", tagFacts{author: "customer", topic: "show", cards: []CardRef{{K: "item", ID: 1}}}, "local", false},
		{"a customer's plain post: the model says", tagFacts{author: "customer", topic: "new"}, "local", false},
	} {
		if travel, fixed := ruleTravel(&c.f); travel != c.travel || fixed != c.fixed {
			t.Errorf("%s: %s %v, want %s %v", c.name, travel, fixed, c.travel, c.fixed)
		}
	}

	// the tags (RC39)
	for _, c := range []struct {
		name string
		f    tagFacts
		want []tagShare
	}{
		// 晒单 2 + 好吃 1 + 人均 1 = 4, kept as 3; 火锅 1 + 毛肚 1 = 2
		{"topic and words", tagFacts{author: "customer", topic: "show", text: "这家火锅店的毛肚真好吃，人均 500"}, []tagShare{{"eatout", 3}, {"hotpot", 2}}},
		// written in Traditional Chinese, found all the same: 火鍋 1 + 毛肚 1
		{"traditional", tagFacts{author: "customer", text: "週末的火鍋，毛肚新鮮"}, []tagShare{{"hotpot", 2}}},
		// a tea shop's post: its kind 2; 奶茶 1 more
		{"a store's kind", tagFacts{author: "brand", storeType: "tea", text: "新品上架"}, []tagShare{{"drinks", 2}}},
		{"a store's kind and a word", tagFacts{author: "brand", storeType: "tea", text: "新品奶茶上架"}, []tagShare{{"drinks", 3}}},
		// a customer naming a tea shop: its kind, not "eating out"
		{"the store it names", tagFacts{author: "customer", topic: "show", named: true, storeType: "tea", text: "排了半小时"}, []tagShare{{"drinks", 2}}},
		// the kind of a store a customer's post does not name says nothing
		{"no store named", tagFacts{author: "customer", topic: "show", storeType: "tea", text: "排了半小时"}, []tagShare{{"eatout", 2}}},
		// 求推荐 2 + 1; 火锅 1; 奶茶 1; 优惠 1: the three with the most, the table's order among equals
		{"three at most", tagFacts{author: "customer", topic: "ask", text: "求推荐火锅和奶茶，有优惠更好，做法也行"},
			[]tagShare{{"ask", 3}, {"cooking", 1}, {"drinks", 1}}},
		{"nothing found", tagFacts{author: "customer", text: "今天天气不错"}, nil},
	} {
		if got := ruleTags(&c.f, tags); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}

	// how long it stays useful
	for _, c := range []struct {
		name  string
		f     tagFacts
		first *RecoTag
		want  string
	}{
		{"a request", tagFacts{topic: "ask"}, tags[1], "fast"},
		{"an offer", tagFacts{topic: "deal"}, nil, "fast"},
		{"a meetup", tagFacts{meetup: true}, tags[1], "fast"},
		{"a recipe", tagFacts{topic: "show"}, tags[1], "ever"},
		{"no tag", tagFacts{topic: "show"}, nil, "normal"},
	} {
		if got := ruleLife(&c.f, c.first); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// the content score (RC39): 30, pictures 15 / 25, words 10 / 20 / 25, a store named 10
	pic := PostMedia{T: "image"}
	for _, c := range []struct {
		name string
		f    tagFacts
		want int
	}{
		{"two letters, no picture", tagFacts{text: "好吃"}, 30},
		// 12 letters: 30 + 15 + 10
		{"a picture and a line", tagFacts{text: "今天中午吃的烧鹅饭很不错", media: []PostMedia{pic}}, 55},
		// 47 letters: 30 + 25 + 20 + 10
		{"three pictures, a paragraph, a store", tagFacts{named: true, media: []PostMedia{pic, pic, pic},
			text: "这家店开了三年了每次来都要排队今天点了招牌烧鹅和叉烧饭皮脆肉嫩酱汁也调得刚好两个人吃一百五很值"}, 85},
		// spaces do not count: 9 letters
		{"spaces", tagFacts{text: "a b c d e f g h i"}, 30},
		// a video, 150 letters, a store's post with a card: 30 + 25 + 25 + 10
		{"a video and a long text", tagFacts{author: "brand", cards: []CardRef{{K: "item", ID: 1}}, media: []PostMedia{{T: "video"}},
			text: string(make150())}, 90},
	} {
		if got := ruleScore(&c.f); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}

	// keywords from the table (RC77): the longest first, a part of one found says nothing more
	got := ruleKeywords("周末去吃了重慶火鍋，毛肚很新鲜", []string{"火锅", "重庆火锅", "毛肚", "奶茶"})
	if want := []string{"重庆火锅", "毛肚"}; !reflect.DeepEqual(got, want) {
		t.Errorf("keywords: %v, want %v", got, want)
	}
	many := []string{"aa1", "bb2", "cc3", "dd4", "ee5", "ff6", "gg7"}
	if got := ruleKeywords("aa1 bb2 cc3 dd4 ee5 ff6 gg7", many); len(got) != recoKeywordsMax {
		t.Errorf("at most %d keywords: %v", recoKeywordsMax, got)
	}
}

func make150() []rune {
	out := make([]rune, 150)
	for i := range out {
		out[i] = '好'
	}
	return out
}

// A keyword is kept one way however it is written (RC77).
func TestRecoKeyword(t *testing.T) {
	for _, c := range []struct{ in, key, shown string }{
		{" 重慶火鍋 ", "重庆火锅", "重慶火鍋"},
		{"重庆火锅", "重庆火锅", "重庆火锅"},
		{"9G 签证", "9g签证", "9G 签证"},
		{"9g  簽證", "9g签证", "9g 簽證"},
		{"#毛肚", "毛肚", "毛肚"},
		{"Poblacion", "poblacion", "Poblacion"},
		{"a", "", ""},
		{"！！", "", ""},
		{"这是一个特别特别特别特别长长长长的关键词啊", "", ""},
	} {
		if key, shown := recoKeyword(c.in); key != c.key || shown != c.shown {
			t.Errorf("%q: %q %q, want %q %q", c.in, key, shown, c.key, c.shown)
		}
	}
}

// What the model says is taken with care: tags it made up are dropped,
// weights and the score kept in their range, "unsure" is no answer.
func TestRecoSaid(t *testing.T) {
	tags := []*RecoTag{recoTestTag("eatout", "normal"), recoTestTag("cooking", "ever"), recoTestTag("hotpot", "normal"), recoTestTag("deals", "fast")}
	var none *aiTagging
	if got := none.said(tags); got.Travel != "" || got.Tags != nil || got.Life != "" || got.Score != -1 {
		t.Fatalf("no answer: %+v", got)
	}
	g := &aiTagging{Travel: "unsure", Life: "forever", Score: 120, Keywords: []string{"毛肚"},
		Tags: []aiTag{{"hotpot", 9}, {"madeup", 3}, {"hotpot", 1}, {"eatout", 0}, {"cooking", 2}, {"deals", 1}}}
	got := g.said(tags)
	want := tagging{Tags: []tagShare{{"hotpot", 3}, {"eatout", 1}, {"cooking", 2}}, Keywords: []string{"毛肚"}, Score: -1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, want %+v", got, want)
	}
	g = &aiTagging{Travel: "any", Life: "ever", Score: 0}
	if got := g.said(tags); got.Travel != "any" || got.Life != "ever" || got.Score != 0 {
		t.Fatalf("%+v", got)
	}
	// the model is told every tag in use and may answer with none else
	schema := recoSchema(tags)
	props := schema["properties"].(map[string]any)
	enum := props["tags"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["tag"].(map[string]any)["enum"]
	if !reflect.DeepEqual(enum, []string{"eatout", "cooking", "hotpot", "deals"}) {
		t.Fatalf("the tags the model may give: %v", enum)
	}
	if len(schema["required"].([]string)) != len(props) {
		t.Fatal("every field is required")
	}
}

// Where a reader is, seen from a post (§16.1). A city at 10°N 120°E read
// 100 km around; one degree north is 111 km.
func TestSeenScope(t *testing.T) {
	z := &plazaInfo{ID: 1, Country: "XA", Center: &LatLng{10, 120}, RadiusKm: 100}
	for _, c := range []struct {
		name    string
		z       *plazaInfo
		plaza   int64
		country string
		at      *LatLng
		want    string
	}{
		{"no city told", nil, 2, "XA", &LatLng{10, 120}, ""},
		{"a post of no city", z, 0, "", nil, ""},
		{"the post's own city", z, 1, "XA", &LatLng{30, 120}, "city"},
		{"another city's post, 56 km off: in the reader's circle", z, 2, "XA", &LatLng{10.5, 120}, "city"},
		{"223 km off: near", z, 2, "XA", &LatLng{12, 120}, "near"},
		{"400 km off, the edge of near", z, 2, "XA", &LatLng{10 + 400/111.32, 120}, "near"},
		{"557 km off: the country", z, 2, "XA", &LatLng{15, 120}, "country"},
		{"no point: the country", z, 2, "XA", nil, "country"},
		{"across a border, however near", z, 2, "XB", &LatLng{10.1, 120}, "world"},
	} {
		if got := seenScope(c.z, c.plaza, c.country, c.at, 300); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
