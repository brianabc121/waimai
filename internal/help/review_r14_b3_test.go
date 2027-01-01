package help

import (
	"slices"
	"strings"
	"testing"
)

// The review of 1184f67, batch 3 (docs/reviews/R14-1184f67.md 7.3): what the
// nights learn from, the parts that touch no database.

func TestR14PhraseOfNames(t *testing.T) {
	for _, c := range []struct {
		q     string
		names []string
		want  string
	}{
		// a name in Latin letters is a word of its own (B57c-7)
		{"change service price notice manager", []string{"Ice", "An"}, "service price notice manager"},
		{"where is the ice price", []string{"Ice"}, "price"},
		{"ice的价格在哪改", []string{"Ice"}, "价格"},
		{"spice的价格在哪改", []string{"Ice"}, "spice 价格"},
		{"an iced tea and ice ice fee", []string{"Ice"}, "iced tea fee"},
		// of the others it is taken out wherever it is, as before
		{"珍珠奶茶怎么下架", []string{"珍珠奶茶"}, "下架"},
		// a doing word inside a word is not one (B57c-21)
		{"用户名怎么改", nil, "用户名"},
		{"加盟商在哪看", nil, "加盟商"},
		{"开关店怎么弄", nil, "开关店"},
		{"目的地怎么改", nil, "目的地"},
		{"外卖费用怎么改", nil, "外卖费用"},
		{"去掉服务费", nil, "去掉服务费"},
		// and one that is goes, as before
		{"改营业时间", nil, "营业时间"},
		{"改价格在哪", nil, "价格"},
		{"开发票在哪", nil, "发票"},
		{"营业时间修改", nil, "营业时间"},
		{"怎么设置营业时间？", nil, "营业时间"},
		{"改加料", nil, "加料"},
	} {
		if got := PhraseOf(c.q, c.names); got != c.want {
			t.Errorf("PhraseOf(%q, %v) = %q, want %q", c.q, c.names, got, c.want)
		}
	}
}

// TestR14SaidHas: a question says what it taught, its little words between
// (B57c-5); a short word is not found inside another (B57c-6).
func TestR14SaidHas(t *testing.T) {
	for _, q := range []string{"退款的记录在哪", "how to change the delivery fee for a branch", "注文の履歴はどこ", "grab上的价格怎么改", "餐盒费在哪改", "fees and taxes"} {
		if p := PhraseOf(q, nil); !SaidOf(q).Has(p) {
			t.Errorf("%q taught %q and does not say it", q, p)
		}
	}
	for _, c := range []struct {
		q, p string
		want bool
	}{
		{"退款记录在哪里看", "退款 记录", true},
		{"退款的历史记录", "退款 记录", false},
		{"multiple branches", "tip", false},
		{"where is the tip", "tip", true},
		{"how to reorder", "order", false},
		{"border color", "order", false},
		{"my orders", "order", true},
		{"my order", "orders", true},
		{"branch categories", "category", true},
		{"all branches", "branch", true},
		{"bus stop", "bu", false},
		{"外卖配送费设置", "配送费", true},
		{"grab上的价格", "grab", true},
		{"grab上的价格", "上 价格", true},
		{"где заказы", "заказ", true},
		{"где заказчик", "заказ", false},
		{"餐盒费", "", false},
		{"", "餐盒费", false},
	} {
		if got := SaidOf(c.q).Has(c.p); got != c.want {
			t.Errorf("%q says %q: %v", c.q, c.p, got)
		}
	}
}

// TestR14OrderSaid: the order learned from a question is used for it.
func TestR14OrderSaid(t *testing.T) {
	q := "退款的记录在哪"
	base := FindIn(nil, "merchant", "退款 记录 退货", "zh", "", 12)
	if len(base) < 2 {
		t.Skip("finds one only")
	}
	out := slices.Clone(base)
	o := Order{Lang: "zh", Phrase: PhraseOf(q, nil), Entries: []string{base[1].E.ID, base[0].E.ID}}
	ordered(out, q, []Order{o})
	if out[0].E.ID != base[1].E.ID {
		t.Fatalf("%q does not use the order of %q", q, o.Phrase)
	}
	out = slices.Clone(base)
	ordered(out, "multiple branches", []Order{{Lang: "en", Phrase: "tip", Entries: o.Entries}})
	if out[0].E.ID != base[0].E.ID {
		t.Fatal("tip is not in multiple")
	}
}

func TestR14PhraseTooLong(t *testing.T) {
	q := "How can our newly hired cashier reopen yesterday's cancelled delivery order and print the kitchen receipt again please"
	for _, p := range []string{PhraseOf(q, nil), strings.Repeat("x", PhraseMax+1), "reservations administrators troubleshooting synchronization misconfiguration"} {
		if len([]rune(p)) <= PhraseMax || PhraseWhy(p) != "long" {
			t.Errorf("%d characters: %q", len([]rune(p)), PhraseWhy(p))
		}
	}
}

// TestR14Support: the support's mark is not undone by the signs of the one
// who asked, whichever comes first (B57c-11).
func TestR14Support(t *testing.T) {
	mark := Voice{Who: "staff:1", Strength: Strong, Merchant: 1, Support: true}
	no := Voice{Who: "staff:1", Strength: Against, Merchant: 1}
	need := Need{People: 3, Stores: 2}
	for _, vs := range [][]Voice{{mark, no}, {no, mark}, {no, mark, no}} {
		c := CountVoices(vs)
		if !c.Support || c.Strong != 1 || c.Against != 0 || c.People != 1 {
			t.Fatalf("%+v", c)
		}
		if why, _ := Enough(c, "merchant", need); why != "" {
			t.Fatalf("the support's mark is enough: %s", why)
		}
	}
	// another person's no still is
	if c := CountVoices([]Voice{mark, {Who: "staff:2", Strength: Against, Merchant: 2}}); c.Against != 1 {
		t.Fatalf("%+v", c)
	}
}

// TestR14CardShape: found in many places, each by few, is no answer (B57c-15).
func TestR14CardShape(t *testing.T) {
	if kind, es := CardShape(map[string]float64{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1, "f": 1}); kind != "" || es != nil {
		t.Fatalf("%q %v", kind, es)
	}
	if kind, es := CardShape(map[string]float64{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1}); kind != "answer" || len(es) != 3 {
		t.Fatalf("five, a fifth each: %q %v", kind, es)
	}
}
