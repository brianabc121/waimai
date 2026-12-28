package app

import "testing"

// What a home says it does not take is no offer of it (review bea0966
// B51a-6), and an offer beside it still is.
func TestHouseRefused(t *testing.T) {
	r := defaultHouseRules()
	for _, c := range []struct {
		text string
		ok   bool
	}{
		{"Long-term lease only. No POGO, no staycation.", true},
		{"长租，不接日租。", true},
		{"不收看房费。", true},
		{"不限国籍，都欢迎。", true},
		{"No daily rent, long stay only.", true},
		{"no POGO, staycation or daily rent.", true},
		{"不接日租、周租和钟点房。", true},
		{"谢绝博彩公司", true},
		{"博彩公司勿扰，长租优先", true},
		{"Staycation is not allowed", true},
		{"日租不接。", true},
		{"no per night bookings", true},
		{"没有会员费", true},
		{"No POGO, daily rent OK", false},
		{"不接博彩公司，日租可以", false},
		{"日租不收押金", false},
		{"日租周租都可以", false},
		{"Staycation and weekly rent", false},
		{"只租中国人，不租本地人", false},
		{"no filipinos", false},
		{"No smoking. Daily rent.", false},
		{"不抽烟，限华人", false},
	} {
		list := readList(r.withoutRefused(c.text))
		got := append(wordsIn(list, r.BannedWords), wordsIn(list, r.DiscrimWords)...)
		if (len(got) == 0) != c.ok {
			t.Errorf("%q: %v, may go out %v", c.text, got, c.ok)
		}
	}
	// a platform that keeps no words
	if got := (HouseRules{}).withoutRefused("不接日租"); got != "不接日租" {
		t.Errorf("no words: %q", got)
	}
}

// Days, prices and the figures of two lines are no phone number (review
// bea0966 B51a-7); a number still is.
func TestHouseContactIn(t *testing.T) {
	for _, c := range [][]string{
		{"2027-01-15 起可入住"}, {"2027.1.15 起可入住"}, {"2027 年 1 月 15 日起"}, {"15/01/2027"}, {"2027-01-15"},
		{"租金 25000-30000 可谈"}, {"月租25000", "52平，朝南"}, {"BGC 1634", "19-21 weekdays"}, {"总价 18500000"}, {"₱1850000"},
		{"2027-01-15 到 2028-01-14"},
	} {
		if got := houseContactIn(c...); got != "" {
			t.Errorf("%q: %q", c, got)
		}
	}
	for _, c := range []string{"0917 123 4567", "+63 917 123 4567", "电话 8123-4567", "call 09171234567", "9171234000", "wechat: abc12345", "https://x.co", "8812 3400-1500",
		"0917-123-4000", "63-9171234000"} {
		if houseContactIn("两房一厅", c) == "" {
			t.Errorf("%q went out", c)
		}
	}
}
