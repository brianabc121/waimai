package app_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// A post in each of the platform's twelve languages, worked out by the rules
// alone (docs/PLAZA_RECO_DESIGN.md §25.9): the words of the tags are found in
// each language the way that language is written. The numbers are worked out
// by hand from the lists of migration 00535: a topic counts 2 (晒单, of no
// store with a kind of its own, counts 2 for 探店), every word of a tag found
// 1, a tag 3 at most; the three tags with the most, the first of the table
// first where two have the same.
//
// The content score is 30, and 10 for ten letters or more, 20 for forty or
// more (spaces not counted): each post ends in a made-up word of 8 letters.
func TestRecoWordsOfTwelveLanguages(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	_, s, writer := heatCity(t)
	plaza := plazaOf(t, s)

	samples := []struct {
		lang, topic, body string
		travel, life      string
		score             int
		tags              map[string]float64
		keywords          []string
	}{
		// Traditional Chinese is read as Simplified. 家常做法: 下厨, 红烧,
		// 做法, 食谱 = 4, kept as 3; 探店: 晒单 2; 周末去哪: 周末 1. 3/6, 2/6, 1/6.
		// A recipe stays useful. 21 + 8 letters.
		{"zh-Hant", "show", "週末自己下廚，分享一個紅燒排骨的做法和食譜", "local", "ever", 40,
			map[string]float64{"cooking": 0.5, "eatout": 0.333, "weekend": 0.167}, nil},
		// 求推荐: the topic 2 + "any recommendations" 1 + "looking for" 1 = 4,
		// kept as 3; 运动健身: gym, yoga = 2. 3/5, 2/5. "classes" is no word
		// of a list. Its keywords are the words of the table found in it.
		{"en", "ask", "Any recommendations for a good gym near BGC? Looking for yoga classes too", "local_only", "fast", 50,
			map[string]float64{"ask": 0.6, "fitness": 0.4}, []string{"gym", "yoga"}},
		// Thai is written without spaces, and "ซื้อ 1 แถม 1" with them.
		// 优惠: the topic 2 + โปรโมชั่น + ซื้อ1แถม1 + 1แถม1 = 5, kept as 3;
		// 探店: รีวิวร้าน, อร่อย = 2; 奶茶咖啡甜品: ชานมไข่มุก, ชานม = 2; 本地新鲜事:
		// เปิดใหม่ = 1, the fourth, left out. 3/7, 2/7, 2/7.
		{"th", "deal", "รีวิวร้านชานมไข่มุกเปิดใหม่ อร่อยมาก มีโปรโมชั่นซื้อ 1 แถม 1", "local", "fast", 50,
			map[string]float64{"deals": 0.429, "eatout": 0.286, "drinks": 0.286}, nil},
		// Vietnamese typed without its marks. 奶茶咖啡甜品: trà sữa, cà phê, quán
		// cà phê = 3; 探店: 晒单 2; 职场: đồng nghiệp 1. 3/6, 2/6, 1/6.
		{"vi", "show", "hom nay di uong tra sua voi dong nghiep, quan ca phe nay ngon lam", "local", "normal", 50,
			map[string]float64{"drinks": 0.5, "eatout": 0.333, "career": 0.167}, nil},
		// 租房安家: appartement, colocation, loyer = 3; 求推荐: the topic 2 + "je
		// cherche" 1 = 3: half each, 租房安家 first in the table. "cat" (宠物) is
		// in "colocation" and is not found: only whole words are.
		{"fr", "ask", "Je cherche un appartement en colocation, le loyer est trop cher ici", "local_only", "fast", 50,
			map[string]float64{"housing": 0.5, "ask": 0.5}, nil},
		// Arabic joins "the" to its word: مطار is found in المطار. 求推荐:
		// the topic 2 + أبحث عن 1 = 3; 探店: مطعم, لذيذ = 2; 交通出行: مطار 1.
		// 3/6, 2/6, 1/6. 26 + 8 letters.
		{"ar", "ask", "أبحث عن مطعم لذيذ قريب من المطار", "local_only", "fast", 40,
			map[string]float64{"ask": 0.5, "eatout": 0.333, "transit": 0.167}, nil},
		// 求推荐: the topic 2 + "dónde comprar" 1 = 3; 二手好物: "segunda mano"
		// 1; 家居: muebles 1; 问路问事: "alguien sabe" 1, the fourth, left out.
		// 3/5, 1/5, 1/5.
		{"es", "ask", "¿Alguien sabe dónde comprar muebles de segunda mano? Me acabo de mudar", "local_only", "fast", 50,
			map[string]float64{"ask": 0.6, "used": 0.2, "home": 0.2}, nil},
		// Russian words change their endings: скидка is found in скидками.
		// 求推荐: the topic 2 + подскажите 1 + "где купить" 1 = 4, kept as 3;
		// 超市好物: продукты, супермаркет = 2; 优惠: скидка 1. 3/6, 2/6, 1/6.
		{"ru", "ask", "Подскажите, где купить продукты подешевле? Ищу супермаркет со скидками", "local_only", "fast", 50,
			map[string]float64{"ask": 0.5, "mart": 0.333, "deals": 0.167}, nil},
		// Japanese: 探店: 晒单 2 + 美味しい 1 = 3; 火锅烧烤: 焼肉 1; 周末去哪: 週末,
		// read as 周末, 1. 3/5, 1/5, 1/5. 33 + 8 letters.
		{"ja", "show", "週末は友達と焼肉を食べに行きました。お店の雰囲気も良くて美味しい！", "local", "normal", 50,
			map[string]float64{"eatout": 0.6, "hotpot": 0.2, "weekend": 0.2}, nil},
		// Burmese: 探店: 晒单 2; 奶茶咖啡甜品: လက်ဖက်ရည်, ကော်ဖီ = 2; 找工作: အလုပ်ရှာ 1.
		// 2/5, 2/5, 1/5, 探店 first in the table.
		{"my", "show", "ဒီနေ့ လက်ဖက်ရည်ဆိုင်မှာ ကော်ဖီသောက်ရင်း အလုပ်ရှာနေတယ်", "local", "normal", 50,
			map[string]float64{"eatout": 0.4, "drinks": 0.4, "jobs": 0.2}, nil},
		// Khmer: 求推荐: the topic 2 + សូមណែនាំ 1 = 3; 超市好物: ផ្សារទំនើប 1; 租房安家:
		// ជួលផ្ទះ 1. 3/5, 1/5, 1/5. 40 + 8 letters.
		{"km", "ask", "ខ្ញុំចង់ជួលផ្ទះនៅជិតផ្សារទំនើប សូមណែនាំផង", "local_only", "fast", 50,
			map[string]float64{"ask": 0.6, "mart": 0.2, "housing": 0.2}, nil},
		// 签证办事: 工作签, 出入境, 入境, 领事馆 = 4, kept as 3; 本地新鲜事: the
		// topic 2. 3/5, 2/5. How to get a visa stays useful. 23 + 8 letters.
		{"zh", "new", "终于拿到工作签了，分享一下出入境和领事馆的流程", "local", "ever", 40,
			map[string]float64{"visa": 0.6, "local_news": 0.4}, nil},
	}
	if len(samples) != 12 {
		t.Fatalf("a post in each of the twelve languages: %d", len(samples))
	}
	ids := make([]int64, len(samples))
	for i, sm := range samples {
		post, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: sm.body + " " + wordOf("zq", 8), Topic: sm.topic, PlazaID: plaza,
			Lang: sm.lang}, uniq("k"))
		noErr(t, err)
		if post.Status != "published" {
			t.Fatalf("%s: the post is %s", sm.lang, post.Status)
		}
		ids[i] = post.ID
	}
	tagNow(t)
	for i, sm := range samples {
		recoOf(t, ids[i]).is(t, sm.lang, sm.travel, "rule", sm.life, sm.score, sm.tags, sm.keywords...)
	}
	// no model read them: the score is the rules'
	if look, err := a.RecoPostOf(ctx, ids[0], "zh"); err != nil || look.TagsBy != "rule" || look.ScoreBy != "rule" {
		t.Fatalf("who said what of a post no model read: %+v, %v", look, err)
	}
}

// brandNamed gives the store's brands a name of the test's own.
func brandNamed(t *testing.T, s *store, name string) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE brands SET name=$2 WHERE branch_id=$1`, s.branchID, name)
	noErr(t, err)
}

// The keywords of a post no model read (docs/PLAZA_RECO_DESIGN.md §25.9,
// RC77): the store a customer's post names, the words of the table found in
// what it says and in the names of the products it shows, the cities of the
// plaza it speaks of. The rules make no keyword out of what people write.
func TestRecoKeywordsByRule(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	// a tea shop with a name, and its tea has one too
	tail := wordOf("zq", 8)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET business_type='tea' WHERE id=$1`, s.branchID)
	noErr(t, err)
	brandNamed(t, s, "椰林小馆 "+strings.ToUpper(tail))
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET name='招牌珍珠奶茶' WHERE id=$1`, s.tea)
	noErr(t, err)
	writer := eater(t, s)
	plaza := plazaOf(t, s)
	// the city by two names
	city, cityEn := "椰城"+wordOf("zq", 6), "Zqtown"+wordOf("zq", 6)
	_, err = a.DB.Exec(ctx, `UPDATE plazas SET name=$2, names=jsonb_build_object('en', $3::text) WHERE id=$1`, plaza, city, cityEn)
	noErr(t, err)

	// a 晒单 of the store: the words say nothing, the product they had does
	var orderNo string
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE customer_id = $1`, writer).Scan(&orderNo))
	show, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "第二次来了 " + wordOf("zq", 8), Topic: "show", OrderNo: orderNo,
		Items: []int64{s.tea}}, uniq("k"))
	noErr(t, err)
	// the store's own post
	own := storePost(t, s, "今天的毛肚到货了 "+wordOf("zq", 8))
	// the city by its own name, by its other name, and inside another word
	moving, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "下个月要搬去" + city + "了，有没有同城的朋友 " + wordOf("zq", 8),
		Topic: "new", PlazaID: plaza}, uniq("k"))
	noErr(t, err)
	flying, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "Flying to " + cityEn + " next week, any tips? " + wordOf("zq", 8),
		Topic: "new", PlazaID: plaza}, uniq("k"))
	noErr(t, err)
	inside, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "Flying to " + cityEn + "ish next week, any tips? " + wordOf("zq", 8),
		Topic: "new", PlazaID: plaza}, uniq("k"))
	noErr(t, err)
	// a word of their own, with a # before it: no word of the table
	made := "椰丝糕" + wordOf("zq", 6)
	coined, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "今天学会了一个新词 #" + made + " " + wordOf("zq", 8), Topic: "new",
		PlazaID: plaza}, uniq("k"))
	noErr(t, err)
	tagNow(t)

	// 奶茶咖啡甜品 alone: the store's kind 2 + 珍珠奶茶 and 奶茶 in the product's
	// name = 4. The keywords: the store, and 珍珠奶茶 (奶茶 is inside it and
	// says nothing more). 30, 10 for 13 letters, 10 for naming the store.
	recoOf(t, show.ID).is(t, "a 晒单 of a store", "local", "rule", "normal", 50, map[string]float64{"drinks": 1},
		"椰林小馆"+tail, "珍珠奶茶")
	// its kind 2, 毛肚 1 for 火锅烧烤: 2/3 and 1/3. The store's name is no
	// keyword of the store's own posts: all of them would have it.
	recoOf(t, own).is(t, "the store's own", "local", "rule", "normal", 40, map[string]float64{"drinks": 0.667, "hotpot": 0.333}, "毛肚")
	// the city is one keyword, whichever of its names the post has; the
	// topic alone says what they are about. 24 + 8 letters; 37 + 8.
	recoOf(t, moving.ID).is(t, "the city by its name", "local", "rule", "fast", 40, map[string]float64{"local_news": 1}, city)
	recoOf(t, flying.ID).is(t, "the city by its other name", "local", "rule", "fast", 50, map[string]float64{"local_news": 1}, city)
	recoOf(t, inside.ID).is(t, "its name inside another word", "local", "rule", "fast", 50, map[string]float64{"local_news": 1})
	recoOf(t, coined.ID).is(t, "a word of their own", "local", "rule", "fast", 40, map[string]float64{"local_news": 1})
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM reco_keywords WHERE word = $1`, made).Scan(&n))
	if n != 0 {
		t.Fatalf("the rules made a keyword of what was written: %d", n)
	}
	var posts int
	var shown string
	noErr(t, a.DB.QueryRow(ctx, `SELECT posts, shown FROM reco_keywords WHERE word = $1`, city).Scan(&posts, &shown))
	if posts != 2 || shown != city {
		t.Fatalf("the city's keyword: %d posts, shown %q", posts, shown)
	}

	// the platform merges the store's name into another word and switches
	// 毛肚 off: worked out again, the 晒单 has the other word, the store's
	// post none
	admin := adminActor(t)
	id := func(word string) (out int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM reco_keywords WHERE word = $1`, word).Scan(&out))
		return out
	}
	other := "椰林" + wordOf("zq", 6)
	_, err = a.DB.Exec(ctx, `INSERT INTO reco_keywords (word, shown) VALUES ($1, $1)`, other)
	noErr(t, err)
	noErr(t, a.MergeRecoKeyword(ctx, admin, id("椰林小馆"+tail), id(other)))
	tripe := id("毛肚")
	noErr(t, a.SetRecoKeyword(ctx, admin, tripe, true))
	t.Cleanup(func() {
		if err := a.SetRecoKeyword(context.Background(), admin, tripe, false); err != nil {
			t.Errorf("毛肚 back on: %v", err)
		}
	})
	_, err = a.DB.Exec(ctx, `UPDATE posts SET tagged_at = NULL WHERE id = ANY($1)`, []int64{show.ID, own})
	noErr(t, err)
	tagNow(t)
	recoOf(t, show.ID).is(t, "after the merge", "local", "rule", "normal", 50, map[string]float64{"drinks": 1}, other, "珍珠奶茶")
	recoOf(t, own).is(t, "its word switched off", "local", "rule", "normal", 40, map[string]float64{"drinks": 0.667, "hotpot": 0.333})
}

// tagIDs are the ids of tags by their codes, in the order given.
func tagIDs(t *testing.T, codes ...string) []int32 {
	t.Helper()
	out := make([]int32, len(codes))
	for i, c := range codes {
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM reco_tags WHERE code = $1`, c).Scan(&out[i]))
	}
	return out
}

// tagChecked is what is kept of a post the model read: the model's tags and
// the rules', and whether anything is kept.
func tagChecked(t *testing.T, postID int64) (ai, rule []int32, kept bool) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT ai_tags, rule_tags FROM post_tag_checks WHERE post_id = $1`, postID).Scan(&ai, &rule)
	if err != nil && strings.Contains(err.Error(), "no rows") {
		return nil, nil, false
	}
	noErr(t, err)
	return ai, rule, true
}

// The rules beside the model (docs/PLAZA_RECO_DESIGN.md §25.9): of every
// post the model read, what the rules would have said is kept beside what
// the model said, and the platform's page counts how often they agree. With
// "分类按规则来" the model is asked only how far a post may travel and how
// good it is: the list of tags is not sent, and the rules say the rest.
func TestRecoRulesBesideModel(t *testing.T) {
	need(t)
	ctx := context.Background()
	answer := ""
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, fmt.Sprintf("msg_rules_%d", n), "claude-haiku-5-5", answer, 900, 40, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-rules"})
	// no model reads as the posts are written (the tests' own app has no
	// model service): the relay's app reads them below
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	_, s, writer := heatCity(t)
	plaza := plazaOf(t, s)
	post := func(lang, topic, body string) int64 {
		t.Helper()
		p, err := testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: body + " " + wordOf("zq", 8), Topic: topic, PlazaID: plaza, Lang: lang},
			uniq("k"))
		noErr(t, err)
		if p.Status != "published" {
			t.Fatalf("the post is %s", p.Status)
		}
		return p.ID
	}
	// the rules: 探店 (晒单) 2, 奶茶咖啡甜品 (奶茶) 1, 周末去哪 (周末) 1
	tea := post("zh", "show", "周末和朋友去喝奶茶")
	// the rules: 本地新鲜事 (the topic) 2, 失物招领 ("lost my") 1
	lost := post("en", "new", "Lost my wallet near the station")
	// a store of no kind, and no word of a list: the rules find nothing
	sausage := storePost(t, s, "朋友从老家带来的腊肠，太香了 "+wordOf("zq", 8))
	// the rules: 探店 (晒单) 2, 运动健身 (健身) 1
	gym := post("zh", "show", "新开的健身房环境不错，办卡还送私教课")
	unsure := post("zh", "show", "今天也是普通的一天")
	staysHome(t, []int64{tea, lost, sausage, gym, unsure})

	read := func(postID int64, off bool, says string) relayReq {
		t.Helper()
		communityRules(t, func(r *app.CommunityRules) {
			r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50
			r.AIOn, r.AIModel, r.AITagsOff = true, "claude-haiku-5-5", off
		})
		answer = says
		was := relay.count()
		noErr(t, a.RunCommunityReviewOf(ctx, "post", postID))
		if relay.count() != was+1 {
			t.Fatalf("asked the model once: %d", relay.count()-was)
		}
		return relay.req(relay.count())
	}
	before, err := testApp.RecoTagsOf(ctx)
	noErr(t, err)
	said := func(travel, tags string, score int) string {
		return fmt.Sprintf(`{"verdict":"pass","rule":0,"reason":"","travel":%q,"tags":[%s],"keywords":[],"life":"normal","score":%d}`, travel, tags, score)
	}

	// the model's first tag is the rules' second: they have a tag in common
	full := read(tea, false, said("local", `{"tag":"drinks","w":3},{"tag":"weekend","w":1}`, 60))
	// the model's first tag is the rules' first
	read(lost, false, said("local", `{"tag":"local_news","w":2},{"tag":"lost","w":2}`, 55))
	// the rules found nothing
	read(sausage, false, said("local", `{"tag":"hometown","w":3}`, 50))
	// the model gave no tag: nothing to hold the rules against
	read(unsure, false, said("unsure", ``, 45))

	// the model was sent the tags to choose from, and asked for keywords
	if !strings.Contains(full.RawBody, "hometown: ") || !strings.Contains(full.RawBody, `"keywords"`) || full.Body["max_tokens"] != float64(700) {
		t.Fatalf("asked what the post is about: %v tokens, %s", full.Body["max_tokens"], full.RawBody)
	}
	recoOf(t, tea).is(t, "read by the model", "local", "ai", "normal", 60, map[string]float64{"drinks": 0.75, "weekend": 0.25})
	if r := recoOf(t, tea); r.taggedBy != "ai" {
		t.Fatalf("worked out by the model: %+v", r)
	}
	for _, c := range []struct {
		what     string
		id       int64
		ai, rule []int32
	}{
		{"tea", tea, tagIDs(t, "drinks", "weekend"), tagIDs(t, "eatout", "drinks", "weekend")},
		{"lost", lost, tagIDs(t, "local_news", "lost"), tagIDs(t, "local_news", "lost")},
		{"sausage", sausage, tagIDs(t, "hometown"), []int32{}},
		{"unsure", unsure, []int32{}, tagIDs(t, "eatout")},
	} {
		ai, rule, kept := tagChecked(t, c.id)
		if !kept || !slices.Equal(ai, c.ai) || !slices.Equal(rule, c.rule) {
			t.Fatalf("%s: kept %v, the model's %v, the rules' %v; want %v and %v", c.what, kept, ai, rule, c.ai, c.rule)
		}
	}

	// the platform's page: three more posts the model gave a tag; the first
	// tags the same in one (lost), a tag in common in two (tea, lost), the
	// rules without a tag in one (sausage)
	after, err := testApp.RecoTagsOf(ctx)
	noErr(t, err)
	b, c := before.Agree, after.Agree
	if c.Days != 30 || c.Posts-b.Posts != 3 || c.SameFirst-b.SameFirst != 1 || c.Share-b.Share != 2 || c.None-b.None != 1 {
		t.Fatalf("the rules beside the model: %+v, before %+v", c, b)
	}
	// by the language of the posts: one more in English, with a tag in common
	lang := func(a app.RecoAgree, l string) (out app.RecoAgreeLang) {
		for _, x := range a.ByLang {
			if x.Lang == l {
				out = x
			}
		}
		return out
	}
	if b, c := lang(b, "en"), lang(c, "en"); c.Posts-b.Posts != 1 || c.Share-b.Share != 1 {
		t.Fatalf("the posts in English: %+v, before %+v", c, b)
	}
	// by the model's first tag: how many it gave, and in how many of them
	// the rules found that tag too
	tagOf := func(p *app.RecoTagsPage, code string) app.RecoTag {
		for _, tg := range p.Tags {
			if tg.Code == code {
				return *tg
			}
		}
		t.Fatalf("no tag %s", code)
		return app.RecoTag{}
	}
	for _, w := range []struct {
		code          string
		model, byRule int
	}{{"drinks", 1, 1}, {"local_news", 1, 1}, {"hometown", 1, 0}, {"eatout", 0, 0}} {
		b, c := tagOf(before, w.code), tagOf(after, w.code)
		if c.ByModel-b.ByModel != w.model || c.ByRule-b.ByRule != w.byRule {
			t.Fatalf("%s: %d by the model, %d of them by the rules too; before %d and %d", w.code, c.ByModel, c.ByRule, b.ByModel, b.ByRule)
		}
	}

	// "分类按规则来": the model is asked how far the post may travel and how
	// good it is, and nothing about tags: neither the list of them nor the
	// keywords are in what it is sent, and it is given fewer tokens to answer
	lite := read(gym, true, `{"verdict":"pass","rule":0,"reason":"","travel":"any","score":77}`)
	if strings.Contains(lite.RawBody, "hometown: ") || strings.Contains(lite.RawBody, `"keywords"`) || strings.Contains(lite.RawBody, `"tags"`) ||
		lite.Body["max_tokens"] != float64(400) {
		t.Fatalf("asked only how far and how good: %v tokens, %s", lite.Body["max_tokens"], lite.RawBody)
	}
	if len(lite.RawBody)+2000 > len(full.RawBody) {
		t.Fatalf("what is sent is %d bytes, with the tags %d", len(lite.RawBody), len(full.RawBody))
	}
	// the rules say what it is about (探店 2/3, 运动健身 1/3) and its
	// keywords (健身房 of the table; 健身 is inside it); the model how far it
	// goes and how good it is
	recoOf(t, gym).is(t, "the rules' tags, the model's reach", "any", "ai", "normal", 77, map[string]float64{"eatout": 0.667, "fitness": 0.333}, "健身房")
	if r := recoOf(t, gym); r.taggedBy != "rule" {
		t.Fatalf("worked out by the rules: %+v", r)
	}
	if _, _, kept := tagChecked(t, gym); kept {
		t.Fatal("the rules are held against nothing where the model gave no tag of its own")
	}
	// the platform's look at the post says who said what
	if look, err := testApp.RecoPostOf(ctx, gym, "zh"); err != nil || look.TagsBy != "rule" || look.TravelBy != "ai" || look.ScoreBy != "ai" || look.LifeBy != "rule" {
		t.Fatalf("who said what of the post: %+v, %v", look, err)
	}
	if look, err := testApp.RecoPostOf(ctx, lost, "zh"); err != nil || look.TagsBy != "ai" || look.ScoreBy != "ai" {
		t.Fatalf("who said what of a post the model tagged: %+v, %v", look, err)
	}
	// a model that answers more than it was asked: its tags are not taken
	read(gym, true, `{"verdict":"pass","rule":0,"reason":"","travel":"country","tags":[{"tag":"hometown","w":3}],"keywords":["腊肠"],"life":"ever","score":70}`)
	recoOf(t, gym).is(t, "more than asked", "country", "ai", "normal", 70, map[string]float64{"eatout": 0.667, "fitness": 0.333}, "健身房")

	// read again with the switch on, a post the model had tagged is the
	// rules' now, and nothing of it is held against the model any more
	read(tea, true, `{"verdict":"pass","rule":0,"reason":"","travel":"local","score":60}`)
	// 探店 2, 奶茶咖啡甜品 1, 周末去哪 1; 奶茶 is a word of the table
	recoOf(t, tea).is(t, "the rules' now", "local", "ai", "normal", 60, map[string]float64{"eatout": 0.5, "drinks": 0.25, "weekend": 0.25}, "奶茶")
	if _, _, kept := tagChecked(t, tea); kept {
		t.Fatal("kept beside the model's what the model no longer said")
	}
	last, err := testApp.RecoTagsOf(ctx)
	noErr(t, err)
	if last.Agree.Posts-b.Posts != 2 || last.Agree.Share-b.Share != 1 {
		t.Fatalf("after the switch: %+v, before %+v", last.Agree, b)
	}
}

// The stand-in model with "分类按规则来": the same division, in the jobs that
// read a post as it is written.
func TestRecoRulesTagStub(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50
		r.AIOn, r.AIModel, r.AITagsOff = true, "stub", true
	})
	_, s, writer := heatCity(t)
	made := "椰丝糕" + wordOf("zq", 6)
	// the stand-in model: "stubany" is of use anywhere; the word after # would
	// be its keyword, were it asked for keywords
	post, err := customerPost(t, writer, s, "周末做了红烧肉 stubany #"+made+" "+wordOf("zq", 8))
	noErr(t, err)
	staysHome(t, []int64{post.ID})
	noErr(t, a.RunJobs(ctx))
	// 探店: 晒单 2; 家常做法: 红烧 1; 周末去哪: 周末 1. 红烧肉 is a word of the table.
	// 30 + 10 for its 30-odd letters.
	recoOf(t, post.ID).is(t, "the stand-in, asked less", "any", "ai", "normal", 40, map[string]float64{"eatout": 0.5, "cooking": 0.25, "weekend": 0.25}, "红烧肉")
	if r := recoOf(t, post.ID); r.taggedBy != "rule" {
		t.Fatalf("worked out by the rules: %+v", r)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM reco_keywords WHERE word = $1`, made).Scan(&n))
	if n != 0 {
		t.Fatalf("a keyword of the stand-in's, not asked for: %d", n)
	}
}

// Keywords the rules found add to how well a post fits a reader and never
// take from it; keywords the model gave count as the design has them
// (docs/PLAZA_RECO_DESIGN.md §8.2, §25.9). By hand, for a reader who picked
// 火锅烧烤 (a strength of 0.8) and has met neither word, of two posts that
// are all 火锅烧烤, nobody alike known:
//
//	the rules' words   0 says less than 0.8: left out    fit 0.8   liking 0.6 + 1.6 × 0.8 = 1.88
//	the model's words  (0.5 × 0.8 + 0.3 × 0) ÷ 0.8       fit 0.5   liking 0.6 + 1.6 × 0.5 = 1.4
//
// and of a post with no keyword, as it always was: 0.8 and 1.88.
func TestRecoRuleWordsOnlyAdd(t *testing.T) {
	need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	actor := adminActor(t)
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	w1, w2, w3 := eater(t, s), eater(t, s), eater(t, s)
	byRules := recoPost(t, w1, s, "巷子里的铜锅涮肉", "")
	facets(t, byRules, map[string]float64{"hotpot": 1}, word("tongguo"))
	tamper(t, `UPDATE posts SET tagged_by='rule' WHERE id=$1`, byRules)
	byModel := recoPost(t, w2, s, "江边的柴火烤鱼", "")
	facets(t, byModel, map[string]float64{"hotpot": 1}, word("kaoyu"))
	tamper(t, `UPDATE posts SET tagged_by='ai' WHERE id=$1`, byModel)
	plain := recoPost(t, w3, s, "周五晚上的烧烤摊", "")
	facets(t, plain, map[string]float64{"hotpot": 1})
	tamper(t, `UPDATE posts SET tagged_by='rule' WHERE id=$1`, plain)

	ann, _ := customer(t)
	_, err := testApp.RecoPick(ctx, ann, []int{int(tagID(t, "hotpot"))}, "zh")
	noErr(t, err)
	got, err := testApp.RecoReaderOf(ctx, actor, ann, home, "zh")
	noErr(t, err)
	if got.Page == nil || len(got.Page.Rows) != 3 {
		t.Fatalf("her page: %+v", got.Page)
	}
	for _, c := range []struct {
		name      string
		id        int64
		fit, like float64
	}{{"the rules' words", byRules, 0.8, 1.88}, {"the model's words", byModel, 0.5, 1.4}, {"no word", plain, 0.8, 1.88}} {
		if r, at := tryRow(*got.Page, c.id); at < 0 || !about(r.Fit, c.fit) || !about(r.Like, c.like) {
			t.Errorf("%s: at %d, fits %v, liked %v; want %v, %v", c.name, at, r.Fit, r.Like, c.fit, c.like)
		}
	}
	// the post the model read is behind the two the rules read
	if _, at := tryRow(*got.Page, byModel); at != 2 {
		t.Errorf("the post of the model's words is at %d, want last of three", at)
	}
}

// The eighteen tags added on 2026-12-28 (docs/PLAZA_RECO_DESIGN.md §25.10,
// the group 时事 among them), by the rules alone: what a post is about by the
// words in it, and the everyday phrases that are not taken for a tag. A post
// about politics is 时事新闻 like any other news (RC37: no tag for a side).
// A customer's post has a topic: these are under 新鲜事, which says 本地新鲜事
// (2) of each.
func TestRecoMoreTags(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	_, s, writer := heatCity(t)
	plaza := plazaOf(t, s)

	samples := []struct {
		lang, body string
		tags       map[string]float64 // the tags and their shares, where all are said
		not        []string           // or the tags it must not have
	}{
		// 时事新闻: 总统, 大选, 法案 = 3 (国会 is not of the list: 去泰国会不会
		// holds it); 本地新鲜事: the topic 2. 3/5, 2/5.
		{"zh", "总统大选结果出来了，国会明天表决新法案", map[string]float64{"news": 0.6, "local_news": 0.4}, nil},
		// 时事新闻: "breaking news", senate, "new law" = 3; 国际: tariff (found
		// in "tariffs") = 1; the topic 2. 3/6, 2/6, 1/6.
		{"en", "Breaking news: the Senate passed a new law on tariffs", map[string]float64{"news": 0.5, "local_news": 0.333, "world": 0.167}, nil},
		// 财经: 加息, 股市, 比特币 = 3; the topic 2. 3/5, 2/5.
		{"zh", "美联储又加息了，股市大跌，比特币也跟着跌", map[string]float64{"economy": 0.6, "local_news": 0.4}, nil},
		// 摄影: カメラ, 交換レンズ, ポートレート, 撮影 = 4, kept as 3; the topic
		// 2; 周末去哪: 週末, read as 周末, = 1. 3/6, 2/6, 1/6.
		{"ja", "新しいカメラと交換レンズを買いました。週末はポートレート撮影に行きます", map[string]float64{"photo": 0.5, "local_news": 0.333, "weekend": 0.167}, nil},
		// 体育赛事: torneo, campeonato, "la liga" = 3; the topic 2. 3/5, 2/5.
		{"es", "Mañana empieza el torneo y el campeonato de la liga", map[string]float64{"sports": 0.6, "local_news": 0.4}, nil},
		// 科技数码: ноутбук, наушники, смартфон = 3; the topic 2. 3/5, 2/5.
		{"ru", "Купили новый ноутбук и наушники, смартфон тоже пора менять", map[string]float64{"tech": 0.6, "local_news": 0.4}, nil},
		// 情感: มีแฟน, แต่งงาน = 2; the topic 2. Half each.
		{"th", "มีแฟนแล้วค่ะ ปีหน้าจะแต่งงาน", map[string]float64{"love": 0.5, "local_news": 0.5}, nil},
		// 情感: حفل زفاف, خطوبة = 2; the topic 2. Half each.
		{"ar", "حفل زفاف أختي الشهر القادم بعد خطوبة قصيرة", map[string]float64{"love": 0.5, "local_news": 0.5}, nil},

		// Not taken for a tag. What people say of other things: 经济实惠 is a
		// price, good news is no headline, a fan page is no sweetheart, سعيد
		// (happy) holds عيد and a birthday is no feast of the calendar, a
		// school is not the world.
		{"zh", "经济实惠的午市套餐，今天才 99", nil, []string{"economy"}},
		{"en", "Good news! We are open again this weekend", nil, []string{"news"}},
		{"th", "กดไลก์แฟนเพจของร้านเราได้เลย", nil, []string{"love"}},
		{"ar", "عيد ميلاد سعيد يا صديقي", nil, []string{"festival"}},
		{"en", "The international school fair is on Saturday", nil, []string{"world"}},
		// A word two neighbours make between them, in the writing without
		// spaces: 新法|式 and 全国|连锁 (国連, read as 国连), 早上|分享, 泰国|会,
		// 小米辣 and 香水柠檬, 交房|租 and 现金|价, 新机|场; メニュー|スタート and
		// アップ|デート; มะพร้าว|น้ำหอม and ดอกเบี้ย of an instalment; الرئيس|ي (the
		// main dish) and الحب|وب (the grains).
		{"zh", "新法式餐厅开业了，全国连锁品牌", nil, []string{"news", "world"}},
		{"zh", "早上分享一下今天的早餐，去泰国会不会也有这么好吃的", nil, []string{"games", "news"}},
		{"zh", "小米辣炒肉配香水柠檬茶", nil, []string{"tech", "beauty"}},
		{"zh", "下个月要交房租了，现金价能再便宜点吗", nil, []string{"property", "economy"}},
		{"zh", "新机场离市区很近，历史低价，下单还能领红包", nil, []string{"tech", "culture", "festival"}},
		{"ja", "新メニュースタート！アプリをアップデートしてください。写真はイメージです", nil, []string{"news", "love", "photo"}},
		{"th", "มะพร้าวน้ำหอมสดๆ ผ่อน 0% ไม่มีดอกเบี้ย", nil, []string{"beauty", "economy"}},
		{"ar", "الطبق الرئيسي اليوم مع الحبوب الكاملة", nil, []string{"news", "love"}},
		// And in the writing with spaces: new stocks of a store and its
		// anniversary, steamed fish and economy rice, a master bedroom and a
		// couple of days; an ice cream's parfums and a rupture de stock; fruit
		// juice (nước hoa quả) at a giá kinh tế; unas (uñas without its mark)
		// and what is de moda; made с любовью, and the фотографии of dishes.
		{"en", "New stocks arrived for our 5th anniversary sale", nil, []string{"economy", "love"}},
		{"en", "Steam fish and economy rice, master bedroom for rent in a couple of days", nil, []string{"games", "economy", "study", "love"}},
		{"fr", "Glace trois parfums au choix, attention rupture de stock", nil, []string{"beauty", "love"}},
		{"vi", "Nước hoa quả tươi mỗi ngày, giá kinh tế", nil, []string{"beauty", "economy"}},
		{"es", "Unas cervezas con los amigos y el postre de moda", nil, []string{"beauty"}},
		{"ru", "Сделано с любовью, смотрите фотографии наших блюд", nil, []string{"love", "photo"}},
		// The same look found five words in the first tags' lists: 以上|学历,
		// 双|休日, 加|入管|理, 当|面接|收, 新规|格.
		{"zh", "招聘店员，大专以上学历，每周双休日，请加入管理群，货品当面接收，新规格上市", nil, []string{"kids", "weekend", "visa", "local_news"}},
	}
	ids := make([]int64, len(samples))
	for i, sm := range samples {
		// what must not be taken for a tag is said under 晒单, whose own tag
		// (探店) none of them is held against; 本地新鲜事 is one of them
		topic := "new"
		if sm.tags == nil {
			topic = "show"
		}
		post, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: sm.body + " " + wordOf("zq", 8), Topic: topic, PlazaID: plaza, Lang: sm.lang}, uniq("k"))
		noErr(t, err)
		if post.Status != "published" {
			t.Fatalf("%s: the post is %s", sm.body, post.Status)
		}
		ids[i] = post.ID
	}
	tagNow(t)
	for i, sm := range samples {
		got := recoOf(t, ids[i]).tags
		for _, c := range sm.not {
			if _, has := got[c]; has {
				t.Fatalf("%q is taken for %s: %v", sm.body, c, got)
			}
		}
		if sm.tags == nil {
			continue
		}
		if len(got) != len(sm.tags) {
			t.Fatalf("%q: tags %v, want %v", sm.body, got, sm.tags)
		}
		for c, w := range sm.tags {
			if got[c] != w {
				t.Fatalf("%q: tags %v, want %v", sm.body, got, sm.tags)
			}
		}
	}

	// the table: nine groups, 时事 with its five, and forty-nine tags the
	// platform starts with (ids under 100)
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	if strings.Join(page.Groups, ",") != "food,shop,life,work,family,fun,people,news,help" {
		t.Fatalf("the groups: %v", page.Groups)
	}
	var news []string
	seeded := 0
	for _, tg := range page.Tags {
		if tg.ID < 100 {
			seeded++
		}
		if tg.Group == "news" && tg.ID < 100 {
			news = append(news, tg.Code)
		}
		if tg.ID >= 32 && tg.ID < 100 && (len(tg.Names) != 12 || len(tg.Words) < 30) {
			t.Fatalf("%s: %d names, %d words", tg.Code, len(tg.Names), len(tg.Words))
		}
	}
	if seeded != 49 || strings.Join(news, ",") != "local_news,news,world,china,economy" {
		t.Fatalf("%d tags the platform starts with, 时事: %v", seeded, news)
	}
}
