package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.9), 第 9 批.

// B57a-7: NaN is no number of minutes; it went into every catalog, and no
// browser read one. B57a-11: a setting that does not read leaves the limits
// as they are without it, not half of it.
func TestR13B9HelperSettings(t *testing.T) {
	for _, v := range []string{"gap:NaN,5,10", "gap:1,nan,3", "gap:Inf,1,1", "gap:-1,5,10"} {
		if l, err := parseTipLimits(v); err == nil {
			t.Errorf("%s is taken: %+v", v, l)
		}
	}
	if l, err := parseTipLimits("gap:0,1.5,1440"); err != nil || l[1].Gap != 1.5 {
		t.Errorf("a minute and a half: %+v %v", l, err)
	}
	if l := helperLimitsFor("visitor:0 customer=20"); l != defaultHelperLimits {
		t.Errorf("half read: %+v", l)
	}
	if l := helperLimitsFor("visitor:0"); l.Visitor != 0 || l.Customer != defaultHelperLimits.Customer {
		t.Errorf("read: %+v", l)
	}
}

// B57a-18: what the database takes none of is left out of what people write.
// B57a-19: an answer that says how a detail of theirs was hidden is dropped.
func TestR13B9WhatIsSaid(t *testing.T) {
	for in, want := range map[string]string{"refund\x00": "refund", "a\x00b": "ab", "改\t地址\n在哪": "改 地址 在哪", "\xff怎么": "怎么", "👨‍👩‍👧 ok": "👨‍👩‍👧 ok"} {
		if got := noControls(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	cands := []*help.Entry{help.EntryOf("customer", "c.p.home")}
	for say, want := range map[string]string{
		"可以在{1}修改 [PHONE_1]。": "veil", "发到 [CARD_NO_2] 就行": "veil", "可以在{1}修改。": "", "看 [1] 就行": "",
	} {
		if got := checkHelperSaid(helperSaid{Kind: "answer", Entries: []int{1}, Say: say}, 1, "zh", cands); got != want {
			t.Errorf("%s: %q, want %q", say, got, want)
		}
	}
}

// B57b-14: 02-29 comes in a leap year, and days are the platform's.
func TestR13B9NextDay(t *testing.T) {
	at := func(d string) time.Time {
		x, err := time.Parse("2006-01-02", d)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, c := range []struct {
		days        []string
		today, want string
	}{
		{[]string{"02-29"}, "2026-12-28", "2028-02-29"},
		{[]string{"02-29"}, "2028-02-29", "2028-02-29"},
		{[]string{"02-29"}, "2096-03-01", "2104-02-29"}, // 2100 is none
		{[]string{"02-29", "06-12"}, "2026-12-28", "2027-06-12"},
		{[]string{"12-28"}, "2026-12-28", "2026-12-28"},
		{[]string{"12-27"}, "2026-12-28", "2027-12-27"},
		{[]string{"2026-01-01"}, "2026-12-28", ""},
	} {
		if got := nextDay(c.days, at(c.today)); got != c.want {
			t.Errorf("%v from %s: %s, want %s", c.days, c.today, got, c.want)
		}
	}
	if z := helperToday().Location().String(); z != opsZone {
		t.Errorf("today is %s's", z)
	}
}

// B57b-1, B57b-2: a translation is kept when the platform could have written
// it: not too long, with the Chinese's {k} and no other.
func TestR13B9TranslationHolds(t *testing.T) {
	tx := helperText{"text", map[string]string{"zh": "按 {k} 可以直接搜商品"}, 40}
	for s, want := range map[string]bool{
		"Press {k} to search items": true, "Press { k } to search": false, "Press to search": false, "กด {K} เพื่อค้นหา": false,
		"{k} {k} finds items": true, "": false, "Press {k} " + strings.Repeat("x", 40): false,
	} {
		if tx.holds(s) != want {
			t.Errorf("%q holds: %v", s, !want)
		}
	}
}

// B58-6: reading a sign-in that panics is that request's error, and not the
// end of the process. B58-7: it has nothing of the request it began for.
func TestR13B9SignInReadPanics(t *testing.T) {
	a := &App{users: &userCache{}} // no database: a nil pointer in the middle
	u, err := a.UserToRead(context.Background(), "token")
	if err == nil || u != nil || !strings.Contains(err.Error(), "panic") {
		t.Fatalf("%v, %v", u, err)
	}
	// asked again it reads again
	if _, err := a.UserToRead(context.Background(), "token"); err == nil {
		t.Fatal("kept")
	}
}
