package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The tags growing by themselves (docs/PLAZA_RECO_DESIGN.md §25.11): what a
// proposal of the model is held against before it becomes a tag. No
// database: the posts are made up here.

func growTagOf(id int, code, zh, en string, off bool, words ...string) *RecoTag {
	return &RecoTag{ID: id, Code: code, Group: "food", Life: "normal", Names: map[string]string{"zh": zh, "en": en}, Words: words, Off: off, find: recoWords(words)}
}

func growPostOf(id int64, writer, said string, loose bool) *growPost {
	return &growPost{id: id, writer: writer, lang: "zh", said: said, text: newRecoText(said), loose: loose}
}

func TestGrowCheck(t *testing.T) {
	tags := []*RecoTag{
		growTagOf(1, "hotpot", "火锅烧烤", "Hot pot & BBQ", false, "火锅", "烧烤"),
		growTagOf(2, "oldone", "试过的", "Tried once", true, "旧词"),
	}
	// 20 posts. Six with no tag by four writers say 匹克球 or pickleball;
	// twelve say 今天 (more than a fifth of all, and more than ten); one has
	// the word but a tag already.
	var posts []*growPost
	add := func(writer, said string, loose bool) {
		posts = append(posts, growPostOf(int64(len(posts)+1), writer, said, loose))
	}
	add("customer:1", "周末去打匹克球，场地不错", true)
	add("customer:1", "又约了一场匹克球 pickleball", true) // two of its words
	add("customer:2", "有人一起打匹克球吗", true)
	add("customer:3", "Anyone up for pickleball this Sunday?", true)
	add("customer:3", "匹克球拍哪里买", true)
	add("brand:9", "本店新到匹克球拍", true)
	add("customer:4", "今天打了匹克球，然后吃火锅", false) // 火锅 is a tag's word: it has a tag
	for i := 0; i < 12; i++ {
		add(fmt.Sprintf("customer:%d", 10+i), fmt.Sprintf("今天也是普通的一天 %d", i), true)
	}
	add("customer:30", "没什么可说的", true)

	good := func() *growProposal {
		return &growProposal{Code: " Pickleball ", Group: "fun", Life: "forever", Why: "好几个人在约球",
			Names: map[string]string{"zh": " 匹克球 ", "en": "Pickleball", "xx": "no such language", "th": ""},
			// 匹克球场 holds 匹克球; 火锅 is a tag's; 球 is too short; 减肥 is of
			// what no tag is about; 今天 is said of everything; the second
			// 匹克球 is the first again
			Words: []string{"匹克球", "pickleball", "匹克球场", "火锅", "球", "减肥", "今天", "匹克球"}}
	}
	p := good()
	fit, writers, why := growCheck(p, tags, posts)
	if why != "" || len(fit) != 6 || writers != 4 {
		t.Fatalf("a tag people write about: %q, %d posts by %d", why, len(fit), writers)
	}
	if p.Code != "pickleball" || p.Life != "normal" || len(p.Names) != 2 || p.Names["zh"] != "匹克球" || strings.Join(p.Words, ",") != "匹克球,pickleball" {
		t.Fatalf("as cleaned: %+v", p)
	}
	// the post with both words counts two points, the others one
	for _, f := range fit {
		if want := map[int64]int{2: 2}[f.post.id]; f.n != max(want, 1) {
			t.Fatalf("post %d counts %d", f.post.id, f.n)
		}
	}

	// too few posts, or too few writers
	for name, cut := range map[string]func(){
		"five posts":    func() { posts[5].loose = false },
		"three writers": func() { posts[5].writer = "customer:3" },
	} {
		cut()
		if fit, writers, why := growCheck(good(), tags, posts); why != "thin" {
			t.Fatalf("%s: %q, %d posts by %d", name, why, len(fit), writers)
		}
		posts[5].loose, posts[5].writer = true, "brand:9"
	}

	for name, c := range map[string]struct {
		mod  func(p *growProposal)
		want string
	}{
		"a code in use":              {func(p *growProposal) { p.Code = "hotpot" }, "taken"},
		"the code of one tried":      {func(p *growProposal) { p.Code = "oldone" }, "taken"},
		"a name in use, Traditional": {func(p *growProposal) { p.Names["zh"] = "火鍋燒烤" }, "taken"},
		"an English name in use":     {func(p *growProposal) { p.Names["en"] = "hot pot & bbq" }, "taken"},
		"no code":                    {func(p *growProposal) { p.Code = "Bad Code" }, "name"},
		"no group":                   {func(p *growProposal) { p.Group = "nope" }, "group"},
		"no Chinese name":            {func(p *growProposal) { delete(p.Names, "zh") }, "name"},
		"a name too long":            {func(p *growProposal) { p.Names["zh"] = strings.Repeat("长", 41) }, "name"},
		"politics":                   {func(p *growProposal) { p.Names["zh"] = "政治讨论" }, "sensitive"},
		"a party":                    {func(p *growProposal) { p.Names["zh"] = "民主党的支持者" }, "sensitive"},
		"religion":                   {func(p *growProposal) { p.Names["zh"] = "宗教活动" }, "sensitive"},
		"health, in English":         {func(p *growProposal) { p.Names["en"] = "Mental health tips" }, "sensitive"},
		"debt":                       {func(p *growProposal) { p.Names["zh"] = "网贷和欠债" }, "sensitive"},
		"orientation, in Thai":       {func(p *growProposal) { p.Names["th"] = "LGBT ไทย" }, "sensitive"},
		"no word left":               {func(p *growProposal) { p.Words = []string{"火锅", "球", "减肥", "今天"} }, "few_words"},
	} {
		p := good()
		c.mod(p)
		if _, _, why := growCheck(p, tags, posts); why != c.want {
			t.Fatalf("%s: %q, want %q", name, why, c.want)
		}
	}

	// a word said in a great share of the posts stays while they are few
	// (ten at most say it)
	few := posts[:6]
	p = &growProposal{Code: "ball", Group: "fun", Names: map[string]string{"zh": "打球"}, Words: []string{"匹克球", "pickleball"}}
	if fit, writers, why := growCheck(p, tags, few); why != "" || len(fit) != 6 || writers != 4 {
		t.Fatalf("with few posts: %q, %d by %d", why, len(fit), writers)
	}
}

func TestGrowSensitiveWords(t *testing.T) {
	for _, s := range []string{"抑郁了怎么办", "去教堂做礼拜", "支持哪个候选人", "出柜的故事", "网贷催收", "My Cancer journey", "the Opposition Party", "ศาสนา", "chính trị"} {
		if !sensitive(s) {
			t.Fatalf("%q is of what no tag is about", s)
		}
	}
	// what the tags are about, and news as a subject
	for _, s := range []string{"时事新闻", "国际", "财经", "匹克球", "露营", "手冲咖啡", "International news", "Camping", "二手车"} {
		if sensitive(s) {
			t.Fatalf("%q is no sensitive subject", s)
		}
	}
}

func TestGrowSamplesAndAsk(t *testing.T) {
	var posts []*growPost
	// one writer's many posts: three of them are shown
	for i := 0; i < 5; i++ {
		posts = append(posts, growPostOf(int64(i+1), "customer:1", fmt.Sprintf("周末去打匹克球，第 %d 次", i), true))
	}
	posts = append(posts,
		growPostOf(6, "customer:2", "好吃", true),                    // says too little
		growPostOf(7, "customer:3", "这条已经有分类了，不用看", false),         // has a tag
		growPostOf(8, "customer:4", "第一行\n第二行   隔得很开 的一条动态", true), // shown on one line
	)
	got := growSamples(posts)
	if len(got) != 4 || got[0].id != 1 || got[2].id != 3 || got[3].id != 8 {
		t.Fatalf("the posts shown: %d", len(got))
	}
	// never more than the model is to read
	var many []*growPost
	for i := 0; i < 300; i++ {
		many = append(many, growPostOf(int64(i), fmt.Sprintf("customer:%d", i), "一条说了点什么的动态", true))
	}
	if n := len(growSamples(many)); n != recoGrowSamples {
		t.Fatalf("%d posts shown, the most is %d", n, recoGrowSamples)
	}

	tags := []*RecoTag{growTagOf(1, "hotpot", "火锅烧烤", "Hot pot & BBQ", false, "火锅"), growTagOf(2, "oldone", "试过的", "Tried once", true)}
	ask := growAsk(tags, got, []RecoGrowHot{{ID: 5, Word: "匹克球", Posts: 7, Writers: 4}})
	for _, want := range []string{
		"Tags in use:\nhotpot: 火锅烧烤 (Hot pot & BBQ)\n",
		"not to be proposed again:\noldone: 试过的\n",
		"1. [zh] 周末去打匹克球，第 0 次\n",
		"4. [zh] 第一行 第二行 隔得很开 的一条动态\n",
		"匹克球 (7, 4)\n",
	} {
		if !strings.Contains(ask, want) {
			t.Fatalf("the model is not shown %q:\n%s", want, ask)
		}
	}
	if strings.Contains(ask, "customer:") || strings.Contains(ask, "这条已经有分类了") {
		t.Fatalf("the model is shown who wrote, or a post with a tag:\n%s", ask)
	}
	// a long post is cut
	long := growPostOf(9, "customer:5", strings.Repeat("很长的一条动态", 60), true)
	if line := growAsk(nil, []*growPost{long}, nil); !strings.Contains(line, "…") || len([]rune(line)) > 400 {
		t.Fatalf("a long post as shown: %d characters", len([]rune(line)))
	}

	// the model's stand-in: a tag of each busy keyword marked for it
	stub := stubGrow([]RecoGrowHot{{ID: 7, Word: "毛肚", Posts: 9, Writers: 5}, {ID: 8, Word: "StubTagBall", Posts: 6, Writers: 4}})
	if len(stub) != 1 || stub[0].Code != "kw8" || !slices.Equal(stub[0].Words, []string{"StubTagBall"}) {
		t.Fatalf("the stand-in proposes: %+v", stub)
	}
	// the prompt says what no tag is about, and that politics is news
	for _, want := range []string{"health or illness", "religion", "political views", "sexual orientation", "income or debt", "a party, a politician", `news about politics is the tag "news"`} {
		if !strings.Contains(growPrompt, want) {
			t.Fatalf("the model is not told: %s", want)
		}
	}
}
