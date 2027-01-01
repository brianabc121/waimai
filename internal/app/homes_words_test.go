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
		// review 1184f67 B51a-1: a list refuses what is never listed, not how
		// the people are chosen
		{"不接日租，只租中国人。", false},
		{"No staycation, Chinese only", false},
		{"No POGO, no Filipinos.", false},
		{"不接博彩公司，不租本地人", false},
		{"No daily rent, female only", false},
		// B51a-2: a no that answers another field, or ends another line
		{"中介费：无\n日租1500", false},
		{"中介费：无\n只租中国人", false},
		{"中介费：无日租1500", false},
		{"中介费无 日租1500", false},
		{"宠物：不可 日租1500", false},
		{"Pets: no\nDaily rent 1500", false},
		{"Pets: no daily rent ok", false},
		{"押金全免 日租500", false},
		{"押金全免日租500", false},
		{"Deposit: no - daily rent ok", false},
		{"Rules: no POGO, no staycation", true},
		{"备注：不接 POGO", true},
		{"不接日租\n不接周租", true},
		// B51a-3: 谢绝 and the like that refuse what comes after them
		{"可日租 谢绝还价", false},
		{"可日租\n谢绝中介", false},
		{"只租华人 谢绝中介", false},
		{"可日租 免谈价格", false},
		{"日租 谢绝！", true},
		{"日租免谈", true},
		// B51a-4: please begins what comes next
		{"No POGO, daily rent please message me", false},
		{"No POGO, daily rent pls pm", false},
		{"No POGO, staycation please!", true},
		{"no pogo or staycation pls", true},
		// B51a-5: not Chinese only is for all; non Chinese only is not
		{"non Chinese only", false},
		{"not Chinese only, all are welcome", true},
		{"不只租中国人", true},
		{"non-POGO only", true},
		// review 1184f67 B51a-13: the no at the end of the words, a word
		// between it and them, and what comes after
		{"日租、周租不接", true},
		{"日租周租勿扰", true},
		{"不接任何日租", true},
		{"不做短期日租", true},
		{"不接日租，周租，长租优先", true},
		{"No POGO or staycation allowed", true},
		{"no daily or weekly rent", true},
		{"no daily/weekly rent, no POGO", true},
		{"we do not accept pogo", true},
		{"We don't accept POGO or staycation.", true},
		{"POGO and staycation are not allowed", true},
		{"No POGO, staycation allowed", false},
		{"可日租和周租不接", false},
		{"可日租，周租不接", false},
		{"不接博彩公司，日租，长租都可以", false},
		{"不接博彩公司，日租，1500 一晚", false},
		{"No pets. We accept daily rent.", false},
		{"Smoking not allowed daily rent 1500", false},
		{"daily or weekly rent", false},
		{"No smoking, daily or weekly rent OK", false},
	} {
		list := readList(r.withoutRefused(c.text))
		got := append(append(wordsIn(list, r.BannedWords), wordsIn(list, r.DiscrimWords)...), wordsIn(list, r.GenderWords)...)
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
		// review 1184f67 B51a-7, B51a-12
		{"2027-01-15~2028-01-14"}, {"2027-01-15至2028-01-14"}, {"2027-01-15 2027-02-15"}, {"2027-01-15/2027-02-15/2027-03-15"},
		{"20000-25000/25000-30000"}, {"1850000/2100000"}, {"月租 15.000.000"}, {"总价 18 500 000"}, {"15.000.000-18.000.000 đ"}, {"Rp 1.850.000.000"},
		{"租期 2027.01-2027.12"}, {"2027年1月-2027年12月"}, {"2027-01 至 2027-12"},
		{"价格咨询 25000-30000"}, {"total price 18500000"}, {"押金 2 个月，总价 81234000"}, {"1 car park, 1850000"},
	} {
		if got := houseContactIn(c...); got != "" {
			t.Errorf("%q: %q", c, got)
		}
	}
	for _, c := range []string{"0917 123 4567", "+63 917 123 4567", "电话 8123-4567", "call 09171234567", "9171234000", "wechat: abc12345", "https://x.co", "8812 3400-1500",
		"0917-123-4000", "63-9171234000",
		// review 1184f67 B51a-6: a number that ends in 000 after a word of
		// contact or the start of the number
		"call 81234000", "viber 81234000", "微信 81234000", "WhatsApp 91234000", "qq 123456000", "电话：81234000", "联系 81234000",
		"call 8.123.000", "微信 912 345 000", "电话 15.000.000", "+63 917 123 000", "917 123 456", "917.123.456", "1850000/0917 123 4567",
		"看房打 0917 1234000", "WhatsApp +63 917 1234000", "(02) 81234000", "+65 91234000", "微信 20000-25000", "call 917 1234000"} {
		if houseContactIn("两房一厅", c) == "" {
			t.Errorf("%q went out", c)
		}
	}
}
