package app

import (
	"strings"
	"testing"
)

// Code review R12 (main d70f746), batch 7: the words of a job and the facts
// of a news.

// B25…-16: the age of the law with a top after it is an age asked for.
func TestReviewR12B7LegalAgeWithATop(t *testing.T) {
	for _, text := range []string{"Waitress, minimum age 18-35", "minimum age 18, maximum 30", "aged 18 and above, up to 30",
		"Min. age 18 - 30 years old", "legal age of 18 up to 35 years old", "over 18 years old but not older than 40", "Age 18+ max. 30."} {
		if c := checkJobText(text); len(c.Discrim) == 0 {
			t.Errorf("%q is an age asked for", text)
		}
	}
	for _, text := range []string{"Minimum age 18, up to 40 hours a week", "aged 18 and above, up to 30 kg to lift", "Minimum age 18 - 2 shifts a day",
		"Must be 18: legal age of 18, maximum 10 orders", "Minimum age 18. 40 hours"} {
		if c := checkJobText(text); len(c.Discrim) > 0 {
			t.Errorf("%q: %v", text, c.Discrim)
		}
	}
	if c := checkJobText("Waitress, minimum age 18, maximum 30, Makati"); len(c.Discrim) != 1 || c.Discrim[0] != "minimum age 18, maximum 30" {
		t.Errorf("said as it is written: %q", c.Discrim)
	}
}

// B25…-17: "stay in touch" is no job of living in.
func TestReviewR12B7StayInTouch(t *testing.T) {
	for _, text := range []string{"We will stay in touch by chat", "A teacher who stays in touch with parents", "Stay in the loop"} {
		if c := checkJobText(text); len(c.LiveIn) > 0 {
			t.Errorf("%q: %v", text, c.LiveIn)
		}
	}
	for _, text := range []string{"Stay in, own room. We stay in touch", "Must stay in the house of the family"} {
		if c := checkJobText(text); len(c.LiveIn) == 0 {
			t.Errorf("%q: not seen as a live-in job", text)
		}
	}
}

// B25…-7: a fact is in the material as it is, not as a piece of a longer
// number.
func TestReviewR12B7FactNumbers(t *testing.T) {
	in := func(fact, refs string) bool {
		n := NewsIn{Title: "说 " + fact + " 的", Facts: []NewsFact{{X: fact}}}
		return newsFactStates(&n, refs)[0].InSrc
	}
	for _, c := range [][2]string{
		{"1.5万", "一共 15 万人"}, {"5%", "2025 年的计划"}, {"5%", "一共 5 户"}, {"18", "罚款 18,000 比索"}, {"000", "罚款 18,000 比索"},
		{"15", "一共 15 万人"}, {"五万", "一共十五万人"}, {"3.5", "电费 13.5 比索"}, {"5", "电费 3.5 比索"}, {"3", "电费 3.5 比索"}, {"5", "涨了 5%"},
	} {
		if in(c[0], c[1]) {
			t.Errorf("%q is not in %q", c[0], c[1])
		}
	}
	for _, c := range [][2]string{
		{"₱18,000", "罚款 18000 比索。"}, {"18000", "罚款 ₱18,000。"}, {"17:00", "时间 8:00-17:00，周六也开"}, {"3 月 1 日", "截止日期是2027年3月1日。"},
		{"5%", "涨了 5％。"}, {"1.5 万", "一共1.5万人"}, {"Bureau of Immigration", "The bureau of  immigration said"}, {"15 万人", "一共 15 万人"},
		{"8888 1234", "电话 8888-1234"}, {"10-15 人", "每组 10–15 人"}, {"三月一日", "截止日期是三月一日"},
	} {
		if !in(c[0], c[1]) {
			t.Errorf("%q is in %q", c[0], c[1])
		}
	}
}

// B25…-6: a quotation mark that is never closed leaves nothing unread.
func TestReviewR12B7QuoteNeverClosed(t *testing.T) {
	copied := strings.Repeat("移民局今天宣布外国人年度报到的截止日期是三月一日", 2)
	refs := "别的话。" + copied + "。别的话"
	same := func(x string) int { return len(newsSimilar(refs, []NewsBlock{{T: "p", X: x}})) }
	for _, x := range []string{`"` + copied, "“" + copied, `一根 5" 的管子，` + copied, `一根 5" 的管子，` + copied + `，他说"好"`} {
		if same(x) == 0 {
			t.Errorf("copied, and not said so: %s", x)
		}
	}
	for _, x := range []string{`他说："` + copied + `"`, "他说：“" + copied + "”，还说“好”", `2027"` + copied + `"`} {
		if same(x) != 0 {
			t.Errorf("a quote is the source's own words: %s", x)
		}
	}
}

// B25…-15: a long text's answer has room.
func TestReviewR12B7RoomForTheAnswer(t *testing.T) {
	if n := newsPartTokens("style", strings.Repeat("长", 5000)); n < 4000 {
		t.Errorf("twenty places to put right in %d tokens", n)
	}
	if n := newsPartTokens("shorter", strings.Repeat("长", 2000)); n < 2000 {
		t.Errorf("a long paragraph said shorter in %d tokens", n)
	}
	if n := newsPartTokens("dek", strings.Repeat("长", 5000)); n != 1200 {
		t.Errorf("a lead in %d tokens", n)
	}
}
