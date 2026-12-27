package app

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// What the checks of the two channels read in a job and in a conversation
// (docs/SECONDHAND_JOBS_DESIGN.md §7.2, §7.6, §8.3, §8.4). The community's
// word list (community_words) applies on top: these are the patterns of the
// scams the channels are about, kept with the code so that they work from
// the first day.

// hireFeeWords: a job asking the applicant for money (§8.3: blocked).
var hireFeeWords = []string{
	"押金", "保证金", "培训费", "服装费", "工服费", "工装费", "体检费", "介绍费", "中介费", "开号费", "报名费", "办证费",
	"入职费", "管理费", "先交钱", "先交费", "交钱上岗",
	"deposit", "training fee", "uniform fee", "medical fee", "placement fee", "registration fee", "agency fee", "processing fee",
}

// hireDiscrimWords: what a job may not ask for (§7.2, Q18): age, sex,
// looks, marriage and children, birthplace, people, religion. Languages are
// allowed ("会说普通话"), a people is not ("限华人").
var hireDiscrimWords = []string{
	"限女", "限男", "只招女", "只招男", "只要女", "只要男", "女性优先", "男性优先", "女生优先", "男生优先", "限女性", "限男性",
	"未婚", "已婚", "已育", "未育", "无子女", "形象好", "气质佳", "颜值", "相貌", "五官端正", "身材", "身高",
	"限华人", "只要华人", "只招华人", "华人优先", "限中国人", "只要中国人", "籍贯", "民族", "宗教", "信教", "汉族",
	"年龄", "岁以下", "岁以上", "周岁以下", "周岁以内", "岁以内",
	"female only", "male only", "women only", "men only", "good looking", "single only", "chinese only", "age limit", "years old below", "underage",
}

// hireDiscrimOK are what reads like the words above and means the opposite.
var hireDiscrimOK = []string{"年龄不限", "不限年龄", "性别不限", "不限性别", "男女不限", "不限男女", "男女皆可", "any age", "all ages", "any gender"}

// hireAgeRe: an age, "18-35岁", "35 岁", "under 30 years old", "aged
// 18-35". A number of years alone is not one: "over 10 years" of
// experience is asked of anyone (review 5b80f72 B25-8).
var hireAgeRe = regexp.MustCompile(`\d{2}\s*(?:-|~|至|到)?\s*\d{0,2}\s*(?:岁|周岁)` +
	`|\b(?:under|below|over|above|between)\s*\d{2}\s*(?:(?:-|~|to|and)\s*\d{2}\s*)?(?:years?\s*old|yrs?\s*old|y\s*/?\s*o\b)` +
	`|\bage[ds]?\s*(?:under|below|over|above|between|from)?\s*\d{2}\b`)

// hireAgeOK: the age of work of the law ("满 18 岁", "年满16周岁") is not
// a condition of the store. Nor in English: "minimum age 18", "legal age
// of 18", "aged 18 and above", "age 18+", "over 18 years old" (16, 18, and
// 21 where drink is served). A range or a top ("aged 18-35", "age 35") is
// still one (review 21f1e0c B22b…B27-7: "minimum age 18 required by law"
// was sent back as an age asked for).
var hireAgeOK = regexp.MustCompile(`(?:满|年满)\s*1[68]\s*(?:岁|周岁)` +
	`|\b(?:minimum|min\.?|legal|lawful)\s+(?:working\s+|drinking\s+)?age\s*(?:of|is|:)?\s*(?:1[68]|21)\b(?:\s*(?:\+|years?\s*old|yrs?\s*old))?` +
	`|\bage[ds]?\s*(?:1[68]|21)\s*(?:\+|(?:years?\s*old\s*)?(?:and|or)\s*(?:above|over|older|up)\b)` +
	`|\b(?:over|above)\s*(?:1[68]|21)\s*(?:years?\s*old|yrs?\s*old|y\s*/?\s*o\b)`)

// hireAgeTop: what makes the age of the law the bottom of a range, after
// it: "18-35", "18, maximum 30", "and above, up to 30". A number of
// something else is not one: "up to 30 hours".
var hireAgeTop = regexp.MustCompile(`^\s*(?:years?\s*old|yrs?\s*old|y\s*/?\s*o)?\s*(?:(?:and|or)\s*(?:above|over|older|up)\b)?[\s,;.(]*(?:but\s+|and\s+)?` +
	`(?:-|–|—|~|to\b|until\b|up\s*to\b|(?:maximum|max\.?)(?:\s+age)?(?:\s+(?:of|is))?|(?:not|no)\s+(?:older|over|more)(?:\s+than)?|under\b|below\b)` +
	`\s*:?\s*\d{2}\s*(?:$|[.,;:)/!\n]|years?\b|yrs?\b|y\s*/?\s*o\b|only\b|old\b|and\b|or\b|for\b|preferred\b)`)

// withoutLegalAge takes the age of work of the law out of a text; one with a
// top after it is an age asked for, answered as it is written (review
// d70f746 B25…-16).
func withoutLegalAge(s string) (rest, asked string) {
	var b strings.Builder
	at := 0
	for _, m := range hireAgeOK.FindAllStringIndex(s, -1) {
		if top := hireAgeTop.FindString(s[m[1]:]); top != "" && asked == "" {
			asked = strings.TrimRight(s[m[0]:m[1]]+top, " .,;:)/!\n")
		}
		b.WriteString(s[at:m[0]])
		at = m[1]
	}
	b.WriteString(s[at:])
	return b.String(), asked
}

// hireAbroadWords: a place of work somewhere else (§8.3: blocked).
var hireAbroadWords = []string{
	"出国", "海外工作", "海外岗位", "境外工作", "境外岗位", "外派", "包机票", "报销机票", "机票报销", "包签证", "代办签证", "代办护照",
	"异地培训", "外地培训", "去柬埔寨", "去缅甸", "去迪拜", "去老挝", "去泰国", "去菲律宾工作",
	"abroad", "overseas job", "work overseas", "air ticket", "flight ticket", "free flight",
}

// hireBannedWords are the work the channel does not take
// (docs/OPEN_HIRING_DESIGN.md §7.1), by the number of its rule: a job
// saying one is sent back. 9, work abroad, is hireAbroadWords.
var hireBannedWords = map[int][]string{
	// orders faked, likes, "tasks" paid back
	1: {"刷单", "刷好评", "刷信誉", "点赞返现", "点赞赚钱", "做任务返利", "做任务赚钱", "充值解锁", "垫付任务", "垫付返款",
		"click farm", "like and earn", "task commission", "brushing orders"},
	// work from home, online, a phone is all it takes
	2: {"在家兼职", "居家兼职", "居家办公", "线上兼职", "网上兼职", "网络兼职", "打字员", "手机就能做", "手机兼职", "足不出户",
		"work from home", "work at home", "home based job", "online job", "typing job"},
	// money or parcels passed on, a bank card lent
	3: {"代收款", "代收货款转", "代转账", "借银行卡", "出借银行卡", "租银行卡", "出租账户", "出租银行卡", "收包裹转寄", "代收包裹",
		"money mule", "rent your account", "lend your card", "reshipping"},
	// gambling, online scams
	4: {"博彩", "网赌", "菠菜", "pogo", "线上赌场", "网上赌场", "赌场客服", "海外客服", "online casino", "online gambling"},
	// hostesses, escorts, "massage" of another kind
	5: {"陪酒", "陪聊", "伴游", "夜场公主", "私密按摩", "特殊服务", "包夜", "escort service", "escort girl", "hostess bar", "sugar daddy", "happy ending"},
	// pyramid schemes, paying to join
	6: {"招商加盟", "发展下线", "团队计酬", "交钱入会", "入会费", "买产品上岗", "拉人头", "mlm", "pyramid scheme", "recruit downline", "joining fee"},
	// lending, trading calls
	7: {"放贷", "炒币带单", "外汇喊单", "带单老师", "资金盘", "crypto signals", "forex signals", "loan shark"},
	// the body, cheating, false papers
	8: {"代孕", "卖卵", "捐卵", "有偿捐精", "卖肾", "代考", "办假证", "假证件", "surrogacy", "surrogate mother", "egg donor", "sperm donor", "fake id"},
	// hiring for others
	10: {"代招", "帮别的公司招", "劳务派遣", "人力外包", "代理招聘", "manpower agency", "outsourced labor", "recruitment agency"},
}

// hireBannedOrder is the order the rules are read in.
var hireBannedOrder = []int{1, 2, 3, 4, 5, 6, 7, 8, 10}

// hireHoldWords are what is often fine and often a scam (§7.1): the job
// waits for the platform's look.
var hireHoldWords = []string{
	"日结", "网店运营", "远程办公", "远程工作", "游戏公司", "娱乐公司", "游戏客服", "模特", "按摩", "推拿", "销售代理", "业务代理", "代理商",
	"催收", "贷款顾问", "试药", "临床试验", "药物试验", "办证", "中介",
	"daily pay", "remote work", "remote job", "gaming company", "model", "massage", "sales agent", "debt collector", "debt collection", "debt collecting",
	"loan officer", "clinical trial",
}

// hireLiveInWords: a job where the worker lives in the employer's home. A
// person's such job waits for the platform's look each time, whether or not
// the box "住家" was ticked (docs/SECURITY_REVIEW_NEW_MODULES.md R35).
var hireLiveInWords = []string{
	"住家", "包住", "包吃住", "管吃住", "管住", "提供住宿", "住雇主家", "同吃同住", "吃住在家", "住在家里",
	// "live-in" is one word; written apart it is read with what follows
	// ("live in maid"), since "live in Makati" is no such job. They were
	// still written together when the lists went to whole words, and "live
	// in maid, stay in" went out unread (review 21f1e0c B22b…B27-2).
	"livein", "live in helper", "live in maid", "live in nanny", "live in yaya", "live in caregiver", "live in housekeeper",
	"stay in", "stays in", "accommodation provided", "free accommodation", "board and lodging",
}

// hireLiveInOK is English that says nothing of where one lives (review
// d70f746 B25…-17).
var hireLiveInOK = []string{
	"stay in touch", "stays in touch", "stay in contact", "stay in shape", "stay in line", "stay in the loop", "stay in the area",
	"stay in the company", "stay in the team", "stay in the role", "stay in the job", "stay in the position",
}

// hireCheck is what the checks of a job found (§7.2: the list beside the form).
type hireCheck struct {
	Fee     []string
	Discrim []string
	Abroad  []string
	Contact string
	// Banned: work the channel does not take, Rule the first rule it breaks;
	// Hold: what makes the platform look first
	Banned []string
	Rule   int
	Hold   []string
	// LiveIn: words of living in (a person's job is held for them)
	LiveIn []string
}

func (c *hireCheck) blocked() bool {
	return len(c.Fee) > 0 || len(c.Discrim) > 0 || len(c.Abroad) > 0 || c.Contact != "" || len(c.Banned) > 0
}

// listText is a text as the word lists read it (review 5b80f72 B25-1,
// B25-8). A word of the lists in Chinese and the like is found anywhere in
// flat, the text without spaces nor marks; one in Latin letters only as
// whole words of toks, so that "hammock" holds no "ammo" and "a broad
// menu" no "abroad". A word of several ("sleeping pills") is found written
// apart, together or with a hyphen, and each with an "s" or "es" after.
type listText struct {
	flat string
	toks []string
}

func readList(text string) listText {
	t := listText{flat: normText(text)}
	rs := []rune(halfWidth(text))
	latin := func(r rune) bool { return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	var cur []rune
	for i, r := range rs {
		switch {
		case latin(r):
			cur = append(cur, r)
		case r == '-' && len(cur) > 0 && i+1 < len(rs) && latin(rs[i+1]):
			// "live-in", "e-cig": one word
		case len(cur) > 0:
			t.toks = append(t.toks, string(cur))
			cur = nil
		}
	}
	if len(cur) > 0 {
		t.toks = append(t.toks, string(cur))
	}
	return t
}

// listLatin: a word of the lists in Latin letters and digits.
func listLatin(w string) bool {
	for _, r := range w {
		if r >= 0x80 || !(r == ' ' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return w != ""
}

// run finds w among the words from i: the length of words it takes, 0 when
// it is not there.
func (t listText) run(w string, i int) int {
	joined := strings.ReplaceAll(w, " ", "")
	multi := joined != w
	got := ""
	for j := i; j < len(t.toks); j++ {
		// the gap where words were taken out (without): nothing joins
		// across it (review 21f1e0c B22b…B27-13: "female, any gender, only
		// weekends" read "female only")
		if t.toks[j] == "" {
			break
		}
		got += t.toks[j]
		if got == joined || got == joined+"s" || got == joined+"es" {
			return j - i + 1
		}
		if !multi || len(got) >= len(joined)+2 {
			break
		}
	}
	return 0
}

func (t listText) has(w string) bool {
	if !listLatin(w) {
		n := normText(w)
		return n != "" && strings.Contains(t.flat, n)
	}
	for i := range t.toks {
		if t.run(w, i) > 0 {
			return true
		}
	}
	return false
}

// without takes out what reads like the words of a list and means the
// opposite ("年龄不限", "any age").
func (t listText) without(oks []string) listText {
	out := listText{flat: t.flat}
	for _, ok := range oks {
		if !listLatin(ok) {
			out.flat = strings.ReplaceAll(out.flat, normText(ok), "")
		}
	}
	for i := 0; i < len(t.toks); i++ {
		n := 0
		for _, ok := range oks {
			if listLatin(ok) {
				if n = t.run(ok, i); n > 0 {
					break
				}
			}
		}
		if n > 0 {
			// a gap, so that the words on either side do not join
			out.toks = append(out.toks, "")
			i += n - 1
			continue
		}
		out.toks = append(out.toks, t.toks[i])
	}
	return out
}

func wordsIn(t listText, words []string) []string {
	var out []string
	for _, w := range words {
		if t.has(w) && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// checkJobText reads a job's words. Contacts of any kind are out: the
// applicant and the store talk in the application's conversation (§7.2).
func checkJobText(text string) *hireCheck {
	out := &hireCheck{Contact: contactIn(text, false)}
	n := readList(text)
	out.Fee = wordsIn(n, hireFeeWords)
	out.Abroad = wordsIn(n, hireAbroadWords)
	out.Discrim = wordsIn(n.without(hireDiscrimOK), hireDiscrimWords)
	s, asked := withoutLegalAge(halfWidth(text))
	if asked != "" {
		out.Discrim = append(out.Discrim, asked)
	} else if m := hireAgeRe.FindString(s); m != "" {
		out.Discrim = append(out.Discrim, strings.TrimSpace(m))
	}
	for _, rule := range hireBannedOrder {
		if found := wordsIn(n, hireBannedWords[rule]); len(found) > 0 {
			if out.Rule == 0 {
				out.Rule = rule
			}
			out.Banned = append(out.Banned, found...)
		}
	}
	out.Hold = wordsIn(n, hireHoldWords)
	out.LiveIn = wordsIn(n.without(hireLiveInOK), hireLiveInWords)
	return out
}

// dealRiskWords are the scams of a conversation (§6.4, §7.6), by what the
// warning says.
var dealRiskWords = map[string][]string{
	// money first: a deposit, a "guarantee" link, paying before meeting
	"money": {"定金", "订金", "押金", "保证金", "担保链接", "担保交易", "先付款", "先转账", "先打款", "转账给我", "汇款", "gcash转", "运费先付", "先付运费", "代付",
		"deposit", "down payment", "pay first", "send money", "transfer first", "shipping fee"},
	// the fake buyer of a listing: "I paid, collect it", a courier, customs, paid too much (§6.4)
	"fakebuyer": {"平台收款", "收款链接", "激活收款", "确认收款", "已付款截图", "付款截图", "多付了", "多转了", "退我差价", "退回差价", "海关", "快递代收", "代收货款",
		"快递上门取", "escrow", "payment link", "overpaid", "refund the difference", "customs", "courier pickup"},
	// a code from a text message: the account is being taken
	"otp": {"验证码", "校验码", "动态码", "otp", "verification code", "sms code"},
	// a store asking for money (§7.6)
	"fee": {"培训费", "服装费", "工服费", "体检费", "介绍费", "中介费", "开号费", "报名费", "办证费", "入职费", "training fee", "uniform fee", "placement fee"},
	// the passport or the papers handed over
	"papers": {"护照", "身份证原件", "证件原件", "押证件", "扣证件", "passport", "original id"},
	// a home's scam (docs/HOMES_DESIGN.md FY39): a fee to view it, the
	// owner abroad who sends the keys once paid
	"abroad": {"看房费", "预约费", "带看费", "占房费", "诚意金", "人在国外", "我在国外", "人不在菲律宾", "寄钥匙", "快递钥匙", "钥匙寄给你", "钥匙快递",
		"viewing fee", "reservation fee", "holding fee", "i am abroad", "i'm abroad", "out of the country", "mail the keys", "send the keys",
		"courier the keys"},
	// meeting somewhere else than the store, or a job in another country
	"place": {"换个地方面试", "换地方面试", "不在店里面试", "去别的地方", "到外地", "出国", "海外工作", "包机票", "机票报销", "abroad", "overseas"},
}

// dealRiskOrder is the order of the warnings.
var dealRiskOrder = []string{"contact", "otp", "money", "fakebuyer", "abroad", "fee", "papers", "place"}

// dealKindTags are the warnings that mean something in a kind of
// conversation: a store asks no shipping, a buyer no training fee.
var dealKindTags = map[string][]string{
	"application": {"contact", "otp", "money", "fee", "papers", "place"},
	"listing":     {"contact", "otp", "money", "fakebuyer", "papers"},
	"house":       {"contact", "otp", "money", "fakebuyer", "abroad", "papers"},
	// 黄页 站内咨询 (docs/YELLOW_PAGES_DESIGN.md HY13): a deposit before the work, a code, papers
	"yp": {"contact", "otp", "money", "papers"},
	// 运营号私聊 (docs/OPS_API_DESIGN.md YY54): the platform asks no money, no code, no papers
	"ops": {"contact", "otp", "money", "papers"},
}

// dealKindOnly are warnings only the kinds that list them give: one asked
// to pay to see a home, or told the keys come by courier.
var dealKindOnly = []string{"abroad"}

// dealTagsFor keeps the warnings of the kind of conversation.
func dealTagsFor(kind string, tags []string) []string {
	keep := dealKindTags[kind]
	var out []string
	for _, t := range tags {
		if keep == nil && slices.Contains(dealKindOnly, t) {
			continue
		}
		if keep == nil || slices.Contains(keep, t) {
			out = append(out, t)
		}
	}
	return out
}

// dealRisk says what a message looks like (§8.4): its tags, and the contact
// it holds (a link is never sent; a contact is sent with a warning).
func dealRisk(text string) (tags []string, link bool) {
	s := halfWidth(text)
	link = postLinkRe.MatchString(s)
	if contactIn(text, false) != "" {
		tags = append(tags, "contact")
	}
	n := readList(text)
	for _, k := range dealRiskOrder {
		if len(wordsIn(n, dealRiskWords[k])) > 0 && !slices.Contains(tags, k) {
			tags = append(tags, k)
		}
	}
	return tags, link
}
