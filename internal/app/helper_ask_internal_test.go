package app

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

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
		"/orders":                 "/orders",
		"/o/:token":               "/o/:token",
		"/o/9f3cA81b27token":      "/o/:id",
		"/q/t/K7x-22":             "/q/t/:id",
		"/news/preview/abc123def": "/news/preview/:id",
		"/merchant/orders/1532":   "/merchant/orders/:id",
		"/merchant/item-promos":   "/merchant/item-promos",
		"/o/9f3c?next=/me":        "/o/:id",
		// the router's own, as the catalog names them: a part that may be left
		// out, a part with a pattern, a word with a digit (review 1184f67
		// B57a-7, -11, B57d-30)
		"/me/store-credit/:bid?":        "/me/store-credit/:bid?",
		"/homes/:tab(sale|biz)?":        "/homes/:tab?",
		"/homes/:code(H[0-9a-z]{6})":    "/homes/:code",
		"/mall/:cc([a-z]{2})/:city?":    "/mall/:cc/:city?",
		"/files/:path(.*)*":             "/files/:path*",
		"/admin/i18n":                   "/admin/i18n",
		"/admin/i18n/7":                 "/admin/i18n/:id",
		"/merchant/orders?order=9f3ca1": "/merchant/orders",
		"/":                             "/",
		"https://example.org/o/9f3c":    "",
		"/" + strings.Repeat("a", 200):  "",
	} {
		if got := helperPage(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// Where there are as many entries for the model as there may be, those that
// people who asked alike wanted go in place of the last of the search's own,
// one each (review 1184f67 B57d-28, B57a-3: each went to the last place, over
// the one before).
func TestR14CandsWith(t *testing.T) {
	c, err := help.Catalog("merchant")
	if err != nil {
		t.Fatal(err)
	}
	var cands []*help.Entry
	for i := 0; i < helperMaxCands; i++ {
		cands = append(cands, &c.Entries[i])
	}
	x := func(i int) helperExp { return helperExp{entry: c.Entries[i].ID} }
	ids := func(es []*help.Entry) (out []string) {
		for _, e := range es {
			out = append(out, e.ID)
		}
		return out
	}
	// the last of the search's own is wanted too: it stays
	got := ids(helperCandsWith(nil, "merchant", slices.Clone(cands), []helperExp{x(40), x(11), x(41)}))
	want := ids(cands)
	want[10], want[9] = c.Entries[40].ID, c.Entries[41].ID
	if !slices.Equal(got, want) {
		t.Errorf("twelve and two more:\n%v\n%v", got, want)
	}
	// room for them: after the search's own
	got = ids(helperCandsWith(nil, "merchant", slices.Clone(cands[:3]), []helperExp{x(40), x(1)}))
	if want := append(ids(cands[:3]), c.Entries[40].ID); !slices.Equal(got, want) {
		t.Errorf("three and one: %v", got)
	}
}

// What the platform added could not be read: the next to ask do not each wait
// for a read of their own, one behind the other; it is read again in a while,
// or once something is saved (review 1184f67 B57a-4).
func TestR14OverlayNotRead(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var tries atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			tries.Add(1)
			c.Close()
		}
	}()
	pool, err := pgxpool.New(context.Background(), "postgres://u:p@"+l.Addr().String()+"/x?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	a := &App{DB: pool, helper: &helperPlatform{}}
	if a.helperOverlay(context.Background()) != nil {
		t.Fatal("read from nowhere")
	}
	once := tries.Load()
	for i := 0; i < 5; i++ {
		a.helperOverlay(context.Background())
	}
	if n := tries.Load(); once == 0 || n != once {
		t.Errorf("read again by each: %d, then %d", once, n)
	}
	a.helperStale()
	a.helperOverlay(context.Background())
	if n := tries.Load(); n == once {
		t.Error("not read again once something is saved")
	}
}

// The model that checks a card reads what it wrote in both languages (review
// 1184f67 B57d-35: the English was shown without anybody having read it).
func TestR14CardCheckBoth(t *testing.T) {
	b, err := json.Marshal((&helperCardRow{}).toCheck(nil, helperCardSaid{TitleZh: "补打小票", SayZh: "先看{1}。", TitleEn: "Print again", SayEn: "See {1}."}))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"title":"补打小票"`, `"say":"先看{1}。"`, `"title_en":"Print again"`, `"say_en":"See {1}."`} {
		if !strings.Contains(string(b), w) {
			t.Errorf("%s is not in %s", w, b)
		}
	}
}
