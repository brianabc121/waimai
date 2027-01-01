package help

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// How the helper learns from people (docs/HELPER_GROW_DESIGN.md): the parts
// that need no database. The first batch only keeps the signals and counts
// them for the platform's page; the nights that learn from them come later.

// Strengths of a signal that a question meant an entry (ZS56).
const (
	// Against: said 不是, 👎 不是这个, asked again in other words at once, went to a person
	Against = -1
	// Weak: found it on their own after nothing was found, and was not asked
	// (or did not answer); typed and pressed it but did not walk there.
	// Three of them are one person, and they never teach alone.
	Weak = 1
	// Mid: pressed it and walked there to its end; pressed it, no 👎, and
	// asked nothing more for ten minutes
	Mid = 2
	// Strong: 是 to "刚才问的是这个吗？"; the platform's support said so;
	// picked it from 你想做哪个？ and walked there; walked there and 👍
	Strong = 3
)

// Signal is one person's sign that what they asked meant an entry.
type Signal struct {
	Who      string
	Entry    string
	Strength int
}

// Taught is how many people an entry has from the signals of one question
// (or a group of alike ones): People counts the strong and the mid ones, a
// third of the weak, less the against.
type Taught struct {
	Entry   string `json:"entry"`
	People  int    `json:"people"`
	Strong  int    `json:"strong"`
	Mid     int    `json:"mid"`
	Weak    int    `json:"weak"`
	Against int    `json:"against"`
}

// Tally counts each person once an entry: by their strongest sign, unless
// they also said it was not (宁可少学: their no wins). Entries the most
// people taught come first; none with nothing but against.
func Tally(ss []Signal) []Taught {
	type key struct{ who, entry string }
	best := map[key]int{}
	var order []key
	for _, s := range ss {
		if s.Who == "" || s.Entry == "" || s.Strength == 0 {
			continue
		}
		k := key{s.Who, s.Entry}
		was, ok := best[k]
		switch {
		case !ok:
			order = append(order, k)
			best[k] = s.Strength
		case was == Against:
		case s.Strength == Against || s.Strength > was:
			best[k] = s.Strength
		}
	}
	by := map[string]*Taught{}
	var entries []string
	for _, k := range order {
		t := by[k.entry]
		if t == nil {
			t = &Taught{Entry: k.entry}
			by[k.entry] = t
			entries = append(entries, k.entry)
		}
		switch best[k] {
		case Strong:
			t.Strong++
		case Mid:
			t.Mid++
		case Weak:
			t.Weak++
		case Against:
			t.Against++
		}
	}
	out := []Taught{}
	for _, e := range entries {
		t := by[e]
		t.People = max(0, t.Strong+t.Mid+t.Weak/3-t.Against)
		if t.Strong+t.Mid+t.Weak > 0 {
			out = append(out, *t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].People != out[j].People {
			return out[i].People > out[j].People
		}
		if out[i].Strong != out[j].Strong {
			return out[i].Strong > out[j].Strong
		}
		return out[i].Entry < out[j].Entry
	})
	return out
}

// Walk ends (ZS52) and the answers to "刚才问的是这个吗？" (ZS53) and to 👎
// (ZS54), as they are kept.
var (
	WalkCame  = []string{"ask", "pick", "tip", "other"}
	WalkEnded = []string{"done", "left", "esc", "timeout", "missing"}
	TaughtAs  = []string{"yes", "no", "seen"}
	WrongAs   = []string{"not_this", "no_button", "unclear", "other"}
)

const maxAnchor = 60

// AnchorOK: a place of a step as data-help names it (set-save, ord-card).
func AnchorOK(s string) bool {
	if s == "" || len(s) > maxAnchor {
		return false
	}
	for i, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '_' || r == '.')
		if !ok {
			return false
		}
	}
	return true
}

// ---- the second batch: what is learned at night (docs/HELPER_GROW_DESIGN.md §7–§9) ----

// What a question says around what it asks for, as the browser's search has
// it (web/src/help/search.ts FILL_ZH, FILL_JA, FILL_EN), and the doing words
// a phrase need not keep at its ends (改, change): "餐盒费在哪改" is 餐盒费.
var (
	fillZh = regexp.MustCompile(`目的|的士|了解|获得|獲得|取得|得分|吧台|吧檯|酒吧|网吧|網吧|需要怎么|应该怎么|该怎么|要怎么|要如何|怎么样|怎麼樣|怎么|怎麼|怎样|怎樣|如何|在哪里|在哪裡|在哪儿|在哪兒|在哪|哪里|哪裡|哪儿|哪兒|我想要|我想|我要|想要|能不能|可不可以|可以|能否|请问|請問|一下|一个|這個|这个|那个|那個|为什么|為什麼|是什么|是什麼|什么|什麼|在哪个|哪个|哪個|吗|嗎|呢|吧|啊|呀|的|了|得`)
	fillJa = regexp.MustCompile(`してほしい|したいです|したい|ほしい|ください|どうやって|どうすれば|どこで|どこ|ですか|ますか|です|ます|する|には|では|を|が|は|の|に|で|と|へ|も`)
	fillEn = map[string]bool{}
	// the doing words at a phrase's ends: they say what to do to the thing,
	// which the entry's steps say already
	edgeZh = []string{"修改", "更改", "设置", "设定", "查看", "打开", "找到", "改", "设", "弄", "搞", "找", "看", "查", "开", "用", "做", "办", "加", "去"}
	edgeEn = map[string]bool{}
	// wholeFill: words with a little word of fillZh in them, kept whole
	wholeFill = map[string]bool{}
	// wholeStart, wholeEnd: words that start (or end) with a doing word of
	// edgeZh and are about something (用户, 加盟, 费用); cutStart: where the
	// doing word is one after all (改价格, 开发票)
	wholeStart, wholeEnd, cutStart []string
	marker                         = regexp.MustCompile(`\[[A-Z]+(?:_[A-Z]+)*_\d+\]`)
	link                           = regexp.MustCompile(`(?i)https?:|www\.|\.(com|net|org|ph|cn)\b|@`)
	digits                         = regexp.MustCompile(`\d{3,}`)
)

func init() {
	for _, w := range strings.Fields(`how do does i to where is are the a an can my what why want please find of in on for me it this that there with at be am im was will would should could get got s t m ll d ve re didn don doesn won isn wasn aren cannot when
		le la les l un une des de du ma mon mes je j comment où est pour à au aux en que qu veux el los las una unos unas del mi mis tu su yo como cómo donde dónde quiero para por qué y al lo
		мой моя мои как где я мне хочу можно ли это в на и с к по tôi của sao thế nào ở đâu muốn cách này đó كيف أين أريد من في على إلى عن هل ما ماذا لي`) {
		fillEn[w] = true
	}
	for _, w := range strings.Fields(`目的 的士 了解 获得 獲得 取得 得分 吧台 吧檯 酒吧 网吧 網吧`) {
		wholeFill[w] = true
	}
	wholeStart = strings.Fields(`用户 用戶 用餐 用券 用法 用量 用品 用料 用工 用途 用语 加盟 加料 加单 加單 加价 加價 加班 加急 加密 加载 加热 加工 加购 加成
		开关 開關 开店 開店 开票 開票 开业 開業 开门 開門 开始 開始 开台 開台 开桌 开通 開通 开启 開啟 开户 开单 開單 开支 開支 开销 开放 开发 開發 开奖 开会
		查询 查詢 查账 查收 查重 看板 看台 找零 找钱 找不到 看不到 查不到 用不了 做法 做工 办公 辦公 办事 办卡 去向 去重 去皮 去掉 去除 去年 设备 设施 设计
		改价 改價 改期 改签 改名 改单 改單 改成 改为 改為 改版 改动`)
	wholeEnd = strings.Fields(`作用 费用 費用 使用 通用 专用 專用 试用 試用 信用 启用 啟用 停用 公用 共用 适用 適用 常用 商用 占用 食用 饮用 套用 引用 应用 應用 利用 备用 家用
		附加 增加 添加 参加 參加 叠加 疊加 追加 另加 外加 公开 公開 离开 分开 分開 展开 重开 补开 检查 檢查 审查 抽查 调查 核查 巡查 盘查 复查 自查
		代办 代辦 待办 待辦 主办 举办 补办 预设 预設 开设 假设 建设 现做 定做 代做 除去 过去 減去 减去 出去 进去 回去 寻找 查找`)
	cutStart = strings.Fields(`改价格 改價格 改单价 改單價 改名字 改名称 改名稱 改期限 加单价 开发票 開發票`)
	for _, w := range strings.Fields(`change set edit find open see view check use make turn add go`) {
		edgeEn[w] = true
	}
}

// Learning's sizes (ZS57): a phrase of a script written without spaces is 2
// to 20 characters, of the others 1 to 6 words.
const (
	phraseMinWide  = 2
	phraseMaxWide  = 20
	phraseMaxWords = 6
	// PhraseMax: no phrase kept is longer, of any script (helper_learned,
	// helper_exp, helper_tests)
	PhraseMax = 60
)

// PhraseOf is the core of a question (ZS57): what it asks about, without the
// words every question says, without the store's own names (its products,
// categories, store and brands: names), without the doing words at its ends.
// "" when nothing is left.
func PhraseOf(q string, names []string) string {
	if Veiled(q) {
		return "" // something of the person's was in it (ZS66)
	}
	keep := coreOf(q, names)
	// the doing words at the ends: of a spaced script as words, of the
	// others off the first and last piece
	edge := func(w string) bool { return edgeEn[w] || slices.Contains(edgeZh, w) }
	for len(keep) > 1 && edge(keep[0]) {
		keep = keep[1:]
	}
	for len(keep) > 1 && edge(keep[len(keep)-1]) {
		keep = keep[:len(keep)-1]
	}
	if len(keep) > 0 {
		keep[0] = trimEdge(keep[0], true)
		keep[len(keep)-1] = trimEdge(keep[len(keep)-1], false)
	}
	return strings.Join(strings.Fields(strings.Join(keep, " ")), " ")
}

// coreOf are the pieces of a question without the store's own names and the
// words every question says.
func coreOf(q string, names []string) []string {
	s := Plain(q)
	for _, n := range names {
		if n := Plain(n); n != "" && len([]rune(n)) >= 2 {
			s = dropName(s, n)
		}
	}
	s = fillZh.ReplaceAllStringFunc(s, func(m string) string {
		if wholeFill[m] {
			return m
		}
		return " "
	})
	s = fillJa.ReplaceAllString(s, " ")
	var keep []string
	for _, w := range strings.Fields(s) {
		if fillEn[w] || little[w] || isNumber(w) {
			continue
		}
		keep = append(keep, w)
	}
	return keep
}

// dropName takes a name out of a text. Where the name begins or ends with a
// letter of a spaced script it is a word of its own there: a store that
// sells "Ice" had "service price" cut to "serv pr" (review 1184f67 B57c-7).
func dropName(s, n string) string {
	first, _ := utf8.DecodeRuneInString(n)
	last, _ := utf8.DecodeLastRuneInString(n)
	var b strings.Builder
	prev := rune(' ')
	for {
		i := strings.Index(s, n)
		if i < 0 {
			break
		}
		if i > 0 {
			prev, _ = utf8.DecodeLastRuneInString(s[:i])
		}
		next := rune(' ')
		if rest := s[i+len(n):]; rest != "" {
			next, _ = utf8.DecodeRuneInString(rest)
		}
		if inWord(first) && inWord(prev) || inWord(last) && inWord(next) {
			// part of another word: on from its next letter
			k := i + utf8.RuneLen(first)
			b.WriteString(s[:k])
			prev, s = first, s[k:]
			continue
		}
		b.WriteString(s[:i])
		b.WriteByte(' ')
		prev, s = ' ', s[i+len(n):]
	}
	b.WriteString(s)
	return b.String()
}

// inWord: a letter or a digit of a script that writes its words apart.
func inWord(r rune) bool {
	return !wide(r) && (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r))
}

// ---- whether a question says a phrase ----

// Said is what a question says, as a phrase learned is looked for in it:
// without what every question says around it, as the phrase was taken out of
// one. "退款的记录在哪" taught "退款 记录", which its own words, as they are,
// never say (review 1184f67 B57c-5).
type Said []saidBit

// saidBit is a word of a spaced script, or a run of the others.
type saidBit struct {
	s    string
	wide bool
}

// SaidOf reads a question.
func SaidOf(q string) Said {
	var out Said
	for _, w := range coreOf(q, nil) {
		var run []rune
		on := false
		flush := func() {
			if len(run) == 0 {
				return
			}
			if n := len(out); on && n > 0 && out[n-1].wide {
				out[n-1].s += string(run) // what was between two of them is gone
			} else {
				out = append(out, saidBit{string(run), on})
			}
			run = run[:0]
		}
		for _, r := range w {
			if x := wide(r); x != on {
				flush()
				on = x
			}
			run = append(run, r)
		}
		flush()
	}
	return out
}

// Has says whether the question says the phrase: a word of a spaced script
// is a whole word of it, one or many ("tip" is not in "multiple",
// "order" is in "orders"; B57c-6), the others are anywhere in a run.
func (q Said) Has(phrase string) bool {
	p := phraseSaid(phrase)
	if len(p) == 0 {
		return false
	}
	for i := 0; i+len(p) <= len(q); i++ {
		ok := true
		for k := range p {
			a, b := p[k], q[i+k]
			switch {
			case a.wide != b.wide:
				ok = false
			case !a.wide:
				ok = sameWord(a.s, b.s)
			case len(p) == 1:
				ok = strings.Contains(b.s, a.s)
			case k == 0:
				ok = strings.HasSuffix(b.s, a.s)
			case k == len(p)-1:
				ok = strings.HasPrefix(b.s, a.s)
			default:
				ok = a.s == b.s
			}
			if !ok {
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// phraseSaid keeps how a phrase learned reads: each question is looked
// through for every order there is.
func phraseSaid(p string) Said {
	if x, ok := saidPhrases.Load(p); ok {
		return x.(Said)
	}
	x := SaidOf(p)
	saidPhrases.Store(p, x)
	return x
}

var saidPhrases sync.Map

// sameWord: a word of a phrase and one of a question: one or many of a
// thing are the same; of a script whose endings change more (Russian,
// Arabic) it may have two letters more.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	if r, _ := utf8.DecodeRuneInString(a); unicode.Is(unicode.Latin, r) {
		return oneOfMany(a) == oneOfMany(b)
	}
	n := utf8.RuneCountInString(a)
	return n >= 3 && strings.HasPrefix(b, a) && utf8.RuneCountInString(b)-n <= 2
}

// oneOfMany: fees and fee, branches and branch, categories and category.
func oneOfMany(w string) string {
	if len(w) < 4 || !strings.HasSuffix(w, "s") || strings.HasSuffix(w, "ss") || strings.HasSuffix(w, "us") || strings.HasSuffix(w, "is") {
		return w
	}
	if x, ok := strings.CutSuffix(w, "ies"); ok && len(x) >= 2 {
		return x + "y"
	}
	for _, e := range []string{"sses", "xes", "zes", "ches", "shes"} {
		if strings.HasSuffix(w, e) {
			return w[:len(w)-2]
		}
	}
	return w[:len(w)-1]
}

// Veiled: a question with one of the placeholders a person's details were
// hidden as ([PHONE_1]).
func Veiled(q string) bool { return marker.MatchString(q) }

func isNumber(w string) bool {
	for _, r := range w {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return w != ""
}

// trimEdge takes a doing word off the start (or the end) of a piece of
// Chinese, when two characters or more are left and it is not the start (or
// the end) of a word of its own: 用户名 is no 户名 (review 1184f67 B57c-21).
func trimEdge(w string, start bool) string {
	for changed := true; changed; {
		changed = false
		if wholeAt(w, start) {
			break
		}
		for _, v := range edgeZh {
			var rest string
			var ok bool
			if start {
				rest, ok = strings.CutPrefix(w, v)
			} else {
				rest, ok = strings.CutSuffix(w, v)
			}
			if ok && len([]rune(rest)) >= phraseMinWide {
				w, changed = rest, true
				break
			}
		}
	}
	return w
}

// wholeAt: a piece starts (or ends) with a word one of whose characters is a
// doing word.
func wholeAt(w string, start bool) bool {
	has := strings.HasPrefix
	ws := wholeStart
	if !start {
		has, ws = strings.HasSuffix, wholeEnd
	} else if slices.ContainsFunc(cutStart, func(x string) bool { return has(w, x) }) {
		return false
	}
	return slices.ContainsFunc(ws, func(x string) bool { return has(w, x) })
}

// PhraseWhy says why a phrase may not be learned (ZS66), "" when it may:
// a placeholder of something veiled in it, a link, an e-mail or an @, three
// digits or more in a row, only the words every question says, too long or
// too short. Names and banned words are the app's to check: it has the lists.
func PhraseWhy(p string) string {
	switch {
	case p == "":
		return "empty"
	case marker.MatchString(p):
		return "veiled"
	case link.MatchString(p):
		return "link"
	case digits.MatchString(p):
		return "digits"
	case utf8.RuneCountInString(p) > PhraseMax:
		return "long" // six long words; the tables keep no more (review 1184f67 B57c-1)
	}
	ws := strings.Fields(p)
	if len(ws) == 0 {
		return "empty"
	}
	wideN, spaced := 0, 0
	for _, w := range ws {
		if fillEn[w] || little[w] {
			continue
		}
		if wideWord(w) {
			wideN += len([]rune(w))
		} else {
			spaced++
		}
	}
	switch {
	case wideN == 0 && spaced == 0:
		return "little"
	case wideN > phraseMaxWide || spaced > phraseMaxWords:
		return "long"
	case spaced == 0 && wideN < phraseMinWide:
		return "short"
	}
	return ""
}

func wideWord(w string) bool {
	for _, r := range w {
		if wide(r) {
			return true
		}
	}
	return false
}

// SaysOf is the entry a phrase already leads to on a side, the one its words
// or its title say just so (ZS67: another entry's, a word is not learned for
// a second one); nil when none.
func SaysOf(o *Overlay, side, phrase string) *Entry {
	es, err := EntriesIn(o, side)
	if err != nil {
		return nil
	}
	n := Norm(Plain(phrase))
	for i := range es {
		e := &es[i]
		for _, ws := range e.Words {
			for _, w := range ws {
				if Norm(Plain(w)) == n {
					return e
				}
			}
		}
		for _, t := range titlesOf(e) {
			if Norm(Plain(t)) == n {
				return e
			}
		}
	}
	return nil
}

// titlesOf is an entry's title in every language.
func titlesOf(e *Entry) []string {
	var t Text
	switch {
	case e.Label != "":
		t = texts[e.Label]
	case e.Title.Key() != "":
		t = texts[e.Title.Key()]
	default:
		t = e.Title
	}
	out := make([]string, 0, len(t))
	for l, x := range t {
		if l != "key" {
			out = append(out, x)
		}
	}
	return out
}

// Related: two entries name each other (or one the other) in related: a
// phrase of both is learned as an order, not as a word (ZS67).
func Related(a, b *Entry) bool {
	return a != nil && b != nil && (slices.Contains(a.Related, b.ID) || slices.Contains(b.Related, a.ID))
}

// Order is what people pick first when a phrase finds several entries
// (ZS58): in a question that says the phrase, the entries found among these
// go in this order, in the places they had (nothing comes up that was not
// found).
type Order struct {
	Lang    string   `json:"lang"`
	Phrase  string   `json:"phrase"`
	Entries []string `json:"entries"`
}

// ordered puts the found in the orders a question says.
func ordered(out []Found, q string, orders []Order) {
	if len(orders) == 0 || len(out) < 2 {
		return
	}
	said := SaidOf(q)
	for _, o := range orders {
		if !said.Has(o.Phrase) {
			continue
		}
		var at []int
		var es []*Entry
		for i := range out {
			if slices.Contains(o.Entries, out[i].E.ID) {
				at = append(at, i)
				es = append(es, out[i].E)
			}
		}
		if len(at) < 2 {
			continue
		}
		sort.SliceStable(es, func(i, j int) bool {
			return slices.Index(o.Entries, es[i].ID) < slices.Index(o.Entries, es[j].ID)
		})
		for k, i := range at {
			out[i].E = es[k]
		}
	}
}

// ---- who taught (ZS65) ----

// Voice is one sign of one person that a phrase meant an entry, with what
// ZS65 needs of them.
type Voice struct {
	Who      string
	Strength int
	// Merchant: the store's merchant (a chain's stores are one); 0 a customer
	Merchant int64
	Device   string
	Net      string
	// Visitor: not signed in (two are one person); New: signed up less than
	// a day before; Support: the platform's support marked it (enough alone)
	Visitor bool
	New     bool
	Support bool
}

// Count is what the voices of one thing add up to.
type Count struct {
	People    float64 `json:"people"`
	Merchants int     `json:"merchants"`
	Devices   int     `json:"devices"`
	Nets      int     `json:"nets"`
	Strong    int     `json:"strong"`
	Mid       int     `json:"mid"`
	Weak      int     `json:"weak"`
	Against   int     `json:"against"`
	Support   bool    `json:"support"`
	// New: how many of those for it signed up a day before; SameNet: how
	// many of them (of the merchants, on a store's side: its staff share
	// its network) came from the one network most came from, of Units
	New     int `json:"new"`
	SameNet int `json:"same_net"`
	Units   int `json:"units"`
	For     int `json:"for"`
}

// CountVoices counts each person once by their strongest sign (their no
// wins, but not over the platform's support's mark on their question: that
// one is the support's word, review 1184f67 B57c-11), a visitor half, a weak
// sign a third, and of those signed up less than a day before one at most
// (ZS65). The order they come in changes nothing.
func CountVoices(vs []Voice) Count {
	best := map[string]Voice{}
	var order []string
	for _, v := range vs {
		if v.Who == "" || v.Strength == 0 {
			continue
		}
		was, ok := best[v.Who]
		switch {
		case !ok:
			order = append(order, v.Who)
			best[v.Who] = v
		case was.Support:
		case v.Support:
			best[v.Who] = v
		case was.Strength == Against:
		case v.Strength == Against || v.Strength > was.Strength:
			best[v.Who] = v
		}
	}
	var c Count
	merchants, devices, nets, units := map[int64]bool{}, map[string]bool{}, map[string]map[string]bool{}, map[string]bool{}
	newCounted := false
	for _, who := range order {
		v := best[who]
		if v.Support {
			c.Support = true
		}
		if v.Strength == Against {
			c.Against++
			continue
		}
		w := 1.0
		switch v.Strength {
		case Strong:
			c.Strong++
		case Mid:
			c.Mid++
		case Weak:
			c.Weak++
			w = 1.0 / 3
		}
		if v.Visitor {
			w /= 2
		}
		c.For++
		if v.New {
			c.New++
			if newCounted {
				w = 0
			}
			newCounted = true
		}
		c.People += w
		if v.Strength >= Mid {
			if v.Merchant > 0 {
				merchants[v.Merchant] = true
			}
			if v.Device != "" {
				devices[v.Device] = true
			}
		}
		unit := v.Who
		if v.Merchant > 0 {
			unit = strconv.FormatInt(v.Merchant, 10)
		}
		units[unit] = true
		if v.Net != "" {
			if nets[v.Net] == nil {
				nets[v.Net] = map[string]bool{}
			}
			nets[v.Net][unit] = true
		}
	}
	c.People -= float64(c.Against)
	if c.People < 0 {
		c.People = 0
	}
	c.Merchants, c.Devices, c.Nets = len(merchants), len(devices), len(nets)
	c.Units = len(units)
	for _, n := range nets {
		c.SameNet = max(c.SameNet, len(n))
	}
	return c
}

// Need is how many it takes (ZS65, the platform's HELPER_LEARN_LIMITS).
type Need struct {
	People int
	Stores int
}

// Enough says why the voices are not enough to learn from, "" when they
// are: the platform's support alone is; else so many people, from so many
// merchants (on the customers' side so many devices and networks), the
// against under a third of the for, and not mostly new accounts or one
// network (held: the platform sees those in red).
func Enough(c Count, side string, n Need) (why string, held bool) {
	if c.Against > 0 && float64(c.Against)*3 >= float64(c.Strong+c.Mid)+float64(c.Weak)/3 {
		return "against", false
	}
	if c.Support {
		return "", false
	}
	if c.For >= 2 && (c.New*2 > c.For || c.Units >= 2 && c.SameNet*2 > c.Units) {
		return "suspect", true
	}
	if c.People+1e-9 < float64(n.People) {
		return "people", false
	}
	if side == "customer" {
		if c.Devices < n.Stores || c.Nets < n.Stores {
			return "devices", false
		}
	} else if c.Merchants < n.Stores {
		return "stores", false
	}
	return "", false
}

// ---- the test sentences (ZS68) ----

// Within: a copy of what the platform added with more of it (a word learned,
// an order), to try before it is kept.
func (o *Overlay) Within(side, entry, lang, word string, order *Order) *Overlay {
	n := &Overlay{Version: "try", Entries: map[string][]Entry{}, Paused: map[string]bool{}, Words: map[string]map[string]map[string][]string{}, Order: map[string][]Order{}}
	if o != nil {
		n.Entries, n.Paused, n.Tips, n.Holidays, n.Texts = o.Entries, o.Paused, o.Tips, o.Holidays, o.Texts
		for s, m := range o.Words {
			n.Words[s] = m
		}
		for s, os := range o.Order {
			n.Order[s] = os
		}
	}
	if word != "" {
		m := map[string]map[string][]string{}
		for e, ls := range n.Words[side] {
			m[e] = ls
		}
		ls := map[string][]string{}
		for l, ws := range m[entry] {
			ls[l] = ws
		}
		ls[lang] = append(slices.Clone(ls[lang]), word)
		m[entry] = ls
		n.Words[side] = m
	}
	if order != nil {
		n.Order[side] = append(slices.Clone(n.Order[side]), *order)
	}
	return n
}

// Lost are the test sentences of a side that one of the first three found
// with before and not with after (ZS68), and how many each found.
func Lost(before, after *Overlay, side string, qs []Question) (lost []Question, was, now int) {
	for _, q := range qs {
		if q.Side != side {
			continue
		}
		a, b := top3(before, q), top3(after, q)
		if a {
			was++
		}
		if b {
			now++
		}
		if a && !b {
			lost = append(lost, q)
		}
	}
	return lost, was, now
}

// RankOf is where the first of the search's first three that a sentence
// wants is, from 1; 0 when none of them is.
func RankOf(o *Overlay, q Question) int {
	for i, f := range FindIn(o, q.Side, q.Q, q.Lang, "", 3) {
		if q.Wants(f.E) {
			return i + 1
		}
	}
	return 0
}

// Wants: an entry is one a sentence wants, or a card of the platform's (or
// the helper's) that points to one: that is how a question is mended, and a
// card that answers it was counted as the entry not found (review bea0966
// B57b-7, 1184f67 B57d-19).
func (q Question) Wants(e *Entry) bool {
	if e == nil {
		return false
	}
	return slices.Contains(q.Want, e.ID) ||
		slices.ContainsFunc(e.Related, func(r string) bool { return slices.Contains(q.Want, r) }) && EntryOf(q.Side, e.ID) == nil
}

func top3(o *Overlay, q Question) bool { return RankOf(o, q) > 0 }

// Without: a copy of what the platform added without the order of a phrase,
// to see how the search does by itself.
func (o *Overlay) Without(side, lang, phrase string) *Overlay {
	n := o.Within(side, "", lang, "", nil)
	n.Order[side] = slices.DeleteFunc(slices.Clone(n.Order[side]), func(x Order) bool { return x.Lang == lang && x.Phrase == phrase })
	return n
}

// Tried is how the test sentences of a side do with what the platform added,
// kept so that each thing tried runs again only the sentences it can
// change: those that share a piece with its phrase.
type Tried struct {
	side string
	qs   []Question
	hit  []bool
	was  int
}

// Try runs the sentences of a side once.
func Try(o *Overlay, side string, qs []Question) *Tried {
	t := &Tried{side: side}
	for _, q := range qs {
		if q.Side != side {
			continue
		}
		h := top3(o, q)
		t.qs, t.hit = append(t.qs, q), append(t.hit, h)
		if h {
			t.was++
		}
	}
	return t
}

// Lost are the sentences one of the first three found before and does not
// with after (ZS68), and how many were found before and after: only the
// sentences that share a piece with the phrase are run again (a word or an
// order of it changes no other's hits).
func (t *Tried) Lost(after *Overlay, phrase string) (lost []Question, was, now int) {
	ps := pieces(phrase)
	now = t.was
	for i, q := range t.qs {
		touched := SaidOf(q.Q).Has(phrase)
		for p := range pieces(q.Q) {
			if ps[p] {
				touched = true
				break
			}
		}
		if !touched {
			continue
		}
		if b := top3(after, q); t.hit[i] && !b {
			lost = append(lost, q)
			now--
		} else if !t.hit[i] && b {
			now++
		}
	}
	return lost, t.was, now
}
