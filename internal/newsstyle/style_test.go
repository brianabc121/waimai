package newsstyle

import (
	"reflect"
	"testing"
)

// one is what a rule marks in a piece of text: the words and what to write
// instead ("-" when the rule only says what is wrong).
type one struct{ text, fix string }

func marks(t *testing.T, s string, r Rules, rule string) []one {
	t.Helper()
	var out []one
	for _, m := range Check([]string{s}, r)[0] {
		if m.Rule != rule {
			continue
		}
		if string([]rune(s)[m.From:m.To]) != m.Text {
			t.Fatalf("%q: the mark %d–%d is %q, not its text %q", s, m.From, m.To, string([]rune(s)[m.From:m.To]), m.Text)
		}
		fix := "-"
		if m.Fix != nil {
			fix = *m.Fix
		}
		out = append(out, one{m.Text, fix})
	}
	return out
}

// Each rule with what it marks and what it lets be, written by hand.
func TestRules(t *testing.T) {
	cases := []struct {
		rule, text string
		want       []one
	}{
		// a space between Chinese and Latin letters or digits: the word with its two sides as one
		{"space", "下载官网和App上的优惠", []one{{"和App上", "和 App 上"}}},
		{"space", "12月23日停电", []one{{"12月23日", "12 月 23 日"}}},
		{"space", "共3户，第4区", []one{{"共3户", "共 3 户"}, {"第4区", "第 4 区"}}},
		{"space", "第3批 和 第 4 批", []one{{"第3批", "第 3 批"}}},
		{"space", "Meralco 说 12 月 23 日停电", nil},
		// a day said from when it was written
		{"date", "今天上午 8 点起，本周五和下周停水", []one{{"今天", "-"}, {"本周五", "-"}, {"下周", "-"}}},
		{"date", "12 月 23 日上午 8 点起", nil},
		// words that shout: the longest one at a place
		{"bait", "震惊！全网疯传的消息", []one{{"震惊", "-"}, {"全网疯传", "-"}}},
		{"bait", "移民局发布年度报告", nil},
		// it is said, by no one
		{"vague", "据悉，有消息称移民局会延长", []one{{"据悉", "-"}, {"有消息称", "-"}}},
		{"vague", "移民局发言人说", nil},
		// a little word written twice; the words that are so
		{"twice", "停电的的时间改了了", []one{{"的的", "的"}, {"了了", "了"}}},
		{"twice", "不了了之，受不了了，是是非非，的的确确，妈妈", nil},
		// the end of a word and the beginning of the next (review d70f746 B25…-24)
		{"twice", "为了了解情况，除了了解，那是我的的士，走了了", []one{{"了了", "了"}}},
		{"date", "三天后天气转晴，两周后天气转凉，后天停水", []one{{"后天", "-"}}},
		// the two brackets of a pair go together, or stay (B25…-25)
		{"punct", "菲律宾移民局(BI)。", []one{{"(", "（"}, {")", "）"}}},
		{"punct", "BI (Bureau of Immigration) says", nil},
		{"punct", "BI (移民局的总部) says", []one{{"(", "（"}, {") ", "）"}}},
		// Latin punctuation in Chinese; not in numbers, times or Latin
		{"punct", "停电,影响 3 个区.时间:上午", []one{{",", "，"}, {".", "。"}, {":", "："}}},
		{"punct", "停电, 影响", []one{{", ", "，"}}},
		{"punct", "电费 3.5 比索，10:30 开始，1,000 户，Meralco, Inc.", nil},
		{"punct", "电力公司(Meralco)说", []one{{"(", "（"}, {")", "）"}}},
		// a sentence of more than 80 runes
		{"long", "短句。" + rep("长", 81) + "。又一句", []one{{rep("长", 81), "-"}}},
		{"long", rep("长", 80) + "。", nil},
	}
	for _, c := range cases {
		got := marks(t, c.text, Rules{}, c.rule)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %q: got %v, want %v", c.rule, c.text, got, c.want)
		}
	}
}

func rep(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}

// A currency is written the way it was first, in all the pieces of a story.
func TestMoney(t *testing.T) {
	got := Check([]string{"电费涨到 ₱18,000", "每户多付 500 比索，约 9 美元", "PHPX 不是比索的写法；另付 USD 10"}, Rules{})
	var found [][3]any
	for i, ms := range got {
		for _, m := range ms {
			if m.Rule == "money" {
				found = append(found, [3]any{i, m.Text, m.Hint})
			}
		}
	}
	want := [][3]any{{1, "比索", "₱"}, {2, "比索", "₱"}, {2, "USD", "美元"}}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("money: got %v, want %v", found, want)
	}
}

// The list's words: a Latin one whole and in any case, not inside the way
// it is to be written.
func TestWords(t *testing.T) {
	r := Rules{Words: []Word{
		{ID: 1, Word: "王彬街", Suggest: "岷伦洛（Binondo）", Note: "地名统一写法"},
		{ID: 2, Word: "binondo", Suggest: "岷伦洛（Binondo）"},
		{ID: 3, Word: "菲币", Note: "写比索"},
	}}
	got := marks(t, "王彬街在 BINONDO，就是岷伦洛（Binondo）；Binondos 不算；菲币", r, "word")
	want := []one{{"王彬街", "岷伦洛（Binondo）"}, {"BINONDO", "岷伦洛（Binondo）"}, {"菲币", "-"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("words: got %v, want %v", got, want)
	}
	ms := Check([]string{"菲币"}, r)[0]
	if len(ms) != 1 || ms[0].Hint != "写比索" || ms[0].Word != 3 {
		t.Fatalf("a word's mark carries its reason and its id: %+v", ms)
	}
}

// A rule turned off marks nothing; the others go on.
func TestOff(t *testing.T) {
	r := Rules{Off: map[string]bool{"date": true, "money": true}}
	got := Check([]string{"今天下载App", "₱1 和 1 比索"}, r)
	for _, ms := range got {
		for _, m := range ms {
			if m.Rule == "date" || m.Rule == "money" {
				t.Fatalf("an off rule marked %+v", m)
			}
		}
	}
	if len(got[0]) != 1 || got[0][0].Rule != "space" {
		t.Fatalf("the space rule is on: %+v", got[0])
	}
}
