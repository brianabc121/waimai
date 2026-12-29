package app

import (
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/help"
)

// TestHelperSaidChecked: what the model says is dropped whole when it names
// anything but the candidates, a link, a number, an amount or a promise
// (docs/HELPER_DESIGN.md §10.2, ZS22).
func TestHelperSaidChecked(t *testing.T) {
	cands := []*help.Entry{help.EntryOf("merchant", "m.h.sold_out"), help.EntryOf("merchant", "m.h.off_sale"), help.EntryOf("merchant", "m.h.refund")}
	for _, c := range cands {
		if c == nil {
			t.Fatal("the catalog lost an entry this test names")
		}
	}
	ans := func(say string, es ...int) helperSaid { return helperSaid{Kind: "answer", Entries: es, Say: say} }
	for _, c := range []struct {
		s    helperSaid
		lang string
		bad  string
	}{
		{ans("今天卖完了用{1}，以后都不卖用{2}。", 1, 2), "zh", ""},
		{ans("点「售罄」就行，分 3 步。", 1), "zh", ""},
		{ans("Use {1} for today, {2} for good.", 1, 2), "en", ""},
		{helperSaid{Kind: "choose", Choices: []int{1, 3}, Say: "你想做哪个？"}, "zh", ""},
		{helperSaid{Kind: "none", Say: "没找到能做这件事的地方。"}, "zh", ""},
		{ans("用{1}。", 4), "zh", "entries"},
		{ans("用{1}。", 1, 1), "zh", "entries"},
		{ans("用{1}。"), "zh", "entries"},
		{ans("用{1}。", 1, 2, 3, 1), "zh", "entries"},
		{helperSaid{Kind: "choose", Choices: []int{1}, Say: "哪个？"}, "zh", "choices"},
		{helperSaid{Kind: "none", Entries: []int{1}, Say: "没有。"}, "zh", "entries"},
		{helperSaid{Kind: "maybe", Say: "嗯"}, "zh", "kind"},
		{ans("", 1), "zh", "say"},
		{ans("用{2}。", 1), "zh", "mark"},
		{ans("看 https://x.example 吧", 1), "zh", "link"},
		{ans("Go to hippo.com and use {1}", 1), "en", "link"},
		{ans("打 09171234567 问我们", 1), "zh", "number"},
		{ans("满 100 送 20", 1), "zh", "number"},
		{ans("每单收 ₱5", 1), "zh", "money"},
		{ans("退回 5 元", 1), "zh", "money"},
		{ans("用{1}，保证马上好", 1), "zh", "promise"},
		{ans("{1} is free of charge", 1), "en", "promise"},
		{ans("去「营业报表」看看", 1), "zh", "name"},
		{ans("这是一句特别特别长的话，长到超过六十个字，模型本来应该只说一句短短的话，可是它写了很多很多字，一直写一直写，还没有停下来的意思呢", 1), "zh", "long"},
	} {
		if got := checkHelperSaid(c.s, len(cands), c.lang, cands); got != c.bad {
			t.Errorf("%+v: %q, want %q", c.s, got, c.bad)
		}
	}
}

// TestHelperLimitsRead: HELPER_LIMITS, and what it leaves out.
func TestHelperLimitsRead(t *testing.T) {
	l, err := parseHelperLimits("customer:7 store:0")
	if err != nil || l != (HelperLimits{Visitor: 5, Customer: 7, Staff: 50, Store: 0}) {
		t.Fatalf("%+v %v", l, err)
	}
	for _, v := range []string{"customer", "customer:-1", "guest:3", "staff:20000"} {
		if _, err := parseHelperLimits(v); err == nil {
			t.Errorf("%q: no error", v)
		}
	}
	if helperBudget("") != 10 || helperBudget("2.5") != 2.5 || helperBudget("x") != 10 {
		t.Fatal("the budget")
	}
}

// TestStubHelper: the stand-in the tests and the e2e lean on.
func TestStubHelper(t *testing.T) {
	two := helperAsk{Lang: "zh", Candidates: []helperCand{{N: 1}, {N: 2}}}
	two.Question = "怎么退钱"
	if s := stubHelper(two); s.Kind != "choose" || len(s.Choices) != 2 {
		t.Fatalf("money back: %+v", s)
	}
	two.Question = "怎么改价格"
	if s := stubHelper(two); s.Kind != "answer" || s.Entries[0] != 1 || s.Say != "可以用{1}。" {
		t.Fatalf("answer: %+v", s)
	}
	two.Question, two.Lang = "stub-none please", "en"
	if s := stubHelper(two); s.Kind != "none" || checkHelperSaid(s, 2, "en", nil) != "" {
		t.Fatalf("none: %+v", s)
	}
}

// TestHelperPageKept: the page a question was asked on is kept and sent as
// its route; an order's own link, a ticket's and a draft's never are (review
// bea0966 B57a-1).
func TestHelperPageKept(t *testing.T) {
	for in, want := range map[string]string{
		"/orders":                      "/orders",
		"/o/:token":                    "/o/:token",
		"/o/9f3cA81b27token":           "/o/:id",
		"/q/t/K7x-22":                  "/q/t/:id",
		"/news/preview/abc123def":      "/news/preview/:id",
		"/merchant/orders/1532":        "/merchant/orders/:id",
		"/merchant/item-promos":        "/merchant/item-promos",
		"/o/9f3c?next=/me":             "/o/:id",
		"/":                            "/",
		"https://example.org/o/9f3c":   "",
		"/" + strings.Repeat("a", 200): "",
	} {
		if got := helperPage(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
