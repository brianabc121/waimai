package app_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/app"
)

// The writing page as redone (docs/NEWS_DESK_DESIGN.md, first batch): each
// save says which save it read, and an older one is refused rather than
// written over another's; the AI helper writes one piece at a time.

// A page that saves itself every few seconds must not write over another
// editor's save (§10.3, §13.1): the save names the rev it read; the server
// counts the saves; a save that read an older one is NEWS_CHANGED, with the
// rev and the time of the one in its way; 0 does not ask.
func TestNewsRev(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("防覆盖"))
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	art, err := testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Rev != 1 {
		t.Fatalf("a new news is rev 1, got %d", art.Rev)
	}

	// the writer's page saves what it read: rev 2
	in.Rev = 1
	in.Dek = "第一次自动保存"
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	// a reviewer opened it at rev 2 and saves: rev 3
	mine := in
	mine.Rev, mine.Title = 2, in.Title+"（复核改）"
	_, err = testApp.SaveNews(ctx, lead, id, mine)
	noErr(t, err)
	// the writer's page still holds rev 2: refused, the reviewer's words stay
	in.Rev, in.Dek = 2, "第二次自动保存"
	_, err = testApp.SaveNews(ctx, d, id, in)
	det := errDetails(t, err, "NEWS_CHANGED")
	if rev, _ := det["rev"].(int); rev != 3 || det["at"] == nil {
		t.Fatalf("the save in the way: %+v", det)
	}
	art, err = testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Rev != 3 || art.Title != mine.Title || art.Dek != "第一次自动保存" {
		t.Fatalf("kept rev %d, %q, %q", art.Rev, art.Title, art.Dek)
	}
	// read again, it saves
	in.Rev, in.Title = art.Rev, art.Title
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	// a step is not a save of the words: the rev stays
	_, err = testApp.PublishNews(ctx, d, id)
	noErr(t, err)
	art, err = testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Rev != 4 || art.Dek != "第二次自动保存" || art.Status != "published" {
		t.Fatalf("after publishing: rev %d, %q, %s", art.Rev, art.Dek, art.Status)
	}
	// what does not ask (an older page, the API) is not refused
	in.Rev, in.Correction = 0, ""
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
}

// The AI helper's pieces (§8): three titles, a lead, "对你有什么影响", or one
// paragraph said shorter; from the editor's text so far and the notes; a
// paragraph to shorten has 20 characters at least; without a model, none.
func TestNewsDraftParts(t *testing.T) {
	need(t)
	ctx := context.Background()
	d, _ := newsEditor(t, false)
	refs := "Bureau of Immigration: all registered foreign nationals must report in person within the first 60 days of the year."
	so := "菲律宾移民局今天发布公告，2027 年度报告从一月二日开始办理，三月一日截止，逾期每人罚款五百比索。"
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "" })
	_, err := testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "titles", Refs: refs, Text: so})
	wantCode(t, err, "AI_OFF")
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "stub" })

	_, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "poem", Refs: refs})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "dek", Text: "太短"})
	wantCode(t, err, "VALIDATION")

	got, err := testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "titles", Refs: refs, Text: so})
	noErr(t, err)
	if len(got.Titles) != 3 || got.Dek != "" || len(got.Body) != 0 || len(got.Impact) != 0 || len(got.Facts) != 0 {
		t.Fatalf("titles only: %+v", got)
	}
	for _, x := range got.Titles {
		if utf8.RuneCountInString(x) > 40 {
			t.Fatalf("a title over 40: %q", x)
		}
	}
	// the editor's words alone are enough for a lead
	got, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "dek", Text: so})
	noErr(t, err)
	if got.Dek == "" || len(got.Titles) != 0 || utf8.RuneCountInString(got.Dek) > 80 {
		t.Fatalf("a lead only: %+v", got)
	}
	got, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "impact", Refs: refs, Text: so})
	noErr(t, err)
	if n := len(got.Impact); n < 2 || n > 5 || got.Dek != "" {
		t.Fatalf("what it means: %+v", got)
	}

	_, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "shorter", Refs: refs, Text: "逾期罚款五百比索。"})
	wantCode(t, err, "VALIDATION")
	got, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "shorter", Text: so})
	noErr(t, err)
	if len(got.Body) != 1 || got.Body[0].T != "p" || got.Body[0].X == "" || utf8.RuneCountInString(got.Body[0].X) >= utf8.RuneCountInString(so) {
		t.Fatalf("shorter: %+v", got.Body)
	}
}

// ---- the second batch: the checks in the text (§6, §12) ----

// newsMarkOf is a mark as the test writes it by hand.
type newsMarkOf struct {
	field       string
	block, item int
	from, to    int
	kind, rule  string
	text        string
}

func newsMarksOf(c *app.NewsCheck) []newsMarkOf {
	out := []newsMarkOf{}
	for _, m := range c.Marks {
		out = append(out, newsMarkOf{m.Field, m.Block, m.Item, m.From, m.To, m.Kind, m.Rule, m.Text})
	}
	return out
}

// The check as the page asks for it (§6.1, §6.2, §13.4): what keeps the
// story from going out, each fact in its place (to check, checked, not in
// the material), the words too like the material, the style marks; a place
// let be, a rule turned off and the word list; a fact's ground, and who
// checked it.
func TestNewsCheck(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	adm := d
	adm.Admin = true
	refs := "Meralco 公告：马卡蒂市三个区十二月二十三日全天停电，进行线路维修工作。"
	p0 := "据悉，马卡蒂市三个区十二月二十三日全天停电，进行线路维修。"
	in := newsReport(t, d, "local", cc, "马卡蒂三个区停电")
	in.Dek = "震惊！十二月二十三日停电"
	in.Refs = refs
	in.Sources = []app.NewsSourceRef{{Name: "Meralco", URL: "https://meralco.example/notice", Title: "停电通知"}}
	in.Body = []app.NewsBlock{{T: "p", X: p0}, {T: "p", X: "Meralco说每户补偿₱500。"}, {T: "quote", X: p0, By: "Meralco"},
		{T: "ul", Items: []string{"今天起网上预约", "带护照"}}}
	in.Facts = []app.NewsFact{{X: "马卡蒂市"}, {X: "₱500", OK: true}, {X: "Meralco", OK: true}, {X: "根本不在正文里"}}

	c, err := testApp.CheckNews(ctx, d, in)
	noErr(t, err)
	// the text is short of a report's 150; 马卡蒂市 is to check; ₱500 is not in
	// the material; the first paragraph says the notice's 24 characters
	if !slices.Equal(c.Missing, []string{"body", "facts", "nosrc", "similar"}) {
		t.Fatalf("missing %v", c.Missing)
	}
	src := refs
	wantFacts := []app.NewsFactState{{Found: true, InSrc: true, Src: src, Open: true}, {Found: true, Bad: true},
		{Found: true, InSrc: true, Src: src}, {}}
	if !reflect.DeepEqual(c.Facts, wantFacts) {
		t.Fatalf("facts %+v", c.Facts)
	}
	want := []newsMarkOf{
		{"dek", 0, -1, 0, 2, "style", "bait", "震惊"},
		{"body", 0, -1, 0, 2, "style", "vague", "据悉"},
		{"body", 0, -1, 3, 7, "fact", "", "马卡蒂市"},
		{"body", 0, -1, 3, 28, "similar", "", "马卡蒂市三个区十二月二十三日全天停电，进行线路维修"},
		{"body", 1, -1, 0, 7, "fact_ok", "", "Meralco"},
		{"body", 1, -1, 0, 8, "style", "space", "Meralco说"},
		{"body", 1, -1, 12, 16, "nosrc", "", "₱500"},
		// a quote is its speaker's words: only the facts in it
		{"body", 2, -1, 3, 7, "fact", "", "马卡蒂市"},
		{"body", 3, 0, 0, 2, "style", "date", "今天"},
	}
	if got := newsMarksOf(c); !reflect.DeepEqual(got, want) {
		t.Fatalf("marks\n got %v\nwant %v", got, want)
	}
	if c.Style != 4 || c.Review || c.AIStyle {
		t.Fatalf("style %d, review %v, ai %v", c.Style, c.Review, c.AIStyle)
	}
	if m := c.Marks[5]; m.Fix == nil || *m.Fix != "Meralco 说" || m.Key != "space||Meralco说" {
		t.Fatalf("the space mark: %+v", m)
	}

	// "这处不改" lets 据悉 be; the date rule turned off; a word of the list
	in.StyleSkip = []string{c.Marks[1].Key}
	noErr(t, testApp.SetNewsStyleRule(ctx, adm, "date", app.NewsStyleRuleIn{Active: false, Why: "快讯常写今天"}))
	t.Cleanup(func() { _ = testApp.SetNewsStyleRule(ctx, adm, "date", app.NewsStyleRuleIn{Active: true}) })
	_, err = testApp.SaveNewsStyleWord(ctx, d, 0, app.NewsStyleWordIn{Word: "补偿", Suggest: "赔偿"})
	wantCode(t, err, "NEWS_STYLE_ADMIN")
	wid, err := testApp.SaveNewsStyleWord(ctx, adm, 0, app.NewsStyleWordIn{Word: "补偿", Suggest: "赔偿", Note: "停电统一写赔偿"})
	noErr(t, err)
	t.Cleanup(func() { _ = testApp.DeleteNewsStyleWord(ctx, adm, wid) })
	c, err = testApp.CheckNews(ctx, d, in)
	noErr(t, err)
	var style []newsMarkOf
	for _, m := range newsMarksOf(c) {
		if m.kind == "style" {
			style = append(style, m)
		}
	}
	want = []newsMarkOf{{"dek", 0, -1, 0, 2, "style", "bait", "震惊"}, {"body", 1, -1, 0, 8, "style", "space", "Meralco说"},
		{"body", 1, -1, 10, 12, "style", "word", "补偿"}}
	if !reflect.DeepEqual(style, want) || c.Style != 3 {
		t.Fatalf("style marks\n got %v\nwant %v", style, want)
	}
	if m := c.Marks[slices.IndexFunc(c.Marks, func(m app.NewsMark) bool { return m.Rule == "word" })]; *m.Fix != "赔偿" || m.Hint != "停电统一写赔偿" || m.Word != wid {
		t.Fatalf("the word's mark: %+v", m)
	}

	// saved: going out asks the same; a fact's other ground, and who checked
	in.Facts[1].How = "other"
	_, err = testApp.SaveNews(ctx, d, 0, in)
	wantCode(t, err, "VALIDATION") // another ground, but not which
	in.Facts[1].How = "ok"
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, d, id)
	if miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string); !slices.Contains(miss, "nosrc") || !slices.Contains(miss, "facts") {
		t.Fatalf("missing %v", miss)
	}
	in.Facts[0].OK = true
	in.Facts[1].How, in.Facts[1].Basis = "other", "Meralco 客服电话确认每户补偿 500 比索"
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	art, err := testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	f := art.Facts[1]
	if !f.OK || f.How != "other" || f.ByID != d.UserID || f.By == "" || f.At == nil || art.Facts[0].How != "ok" || art.Facts[3].OK {
		t.Fatalf("checked facts %+v", art.Facts)
	}
	if !slices.Equal(art.StyleSkip, in.StyleSkip) {
		t.Fatalf("the places let be: %v", art.StyleSkip)
	}
	_, err = testApp.PublishNews(ctx, d, id)
	if miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string); slices.Contains(miss, "nosrc") || slices.Contains(miss, "facts") {
		t.Fatalf("missing %v", miss)
	}
	// saved again as it is, the check keeps who and when; the page's own are not taken
	at := *f.At
	in.Facts = art.Facts
	in.Facts[2].By, in.Facts[2].ByID = "别人", 1
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	art, err = testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if !art.Facts[1].At.Equal(at) || art.Facts[2].ByID != d.UserID {
		t.Fatalf("stamps %+v", art.Facts)
	}

	// "这条规则不对？" goes to the administrators; turning the rule off looks at it
	rid, err := testApp.ReportNewsStyle(ctx, d, app.NewsStyleReportIn{Rule: "space", Text: "Meralco说", Context: "Meralco说每户补偿", ArticleID: id})
	noErr(t, err)
	page, err := testApp.NewsStyle(ctx, d)
	noErr(t, err)
	if !slices.ContainsFunc(page.Reports, func(r app.NewsStyleReport) bool { return r.ID == rid && r.Title == "马卡蒂三个区停电" }) {
		t.Fatalf("the report is not listed: %+v", page.Reports)
	}
	if i := slices.IndexFunc(page.Rules, func(r app.NewsStyleRule) bool { return r.Rule == "date" }); i < 0 || page.Rules[i].Active || page.Rules[i].Why != "快讯常写今天" {
		t.Fatalf("rules %+v", page.Rules)
	}
	if r := page.Rules[len(page.Rules)-1]; r.Rule != "ai" || r.Active {
		t.Fatalf("the model's check is last and off: %+v", r)
	}
	noErr(t, testApp.DoneNewsStyleReport(ctx, adm, rid))
	page, err = testApp.NewsStyle(ctx, d)
	noErr(t, err)
	if slices.ContainsFunc(page.Reports, func(r app.NewsStyleReport) bool { return r.ID == rid }) {
		t.Fatal("a report looked at is still listed")
	}
}

// The model's style check (§6.3) is off until an administrator turns it on;
// what it says is only the words that are in the text.
func TestNewsStyleAI(t *testing.T) {
	need(t)
	ctx := context.Background()
	d, _ := newsEditor(t, false)
	adm := d
	adm.Admin = true
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "stub" })
	text := "移民局以经公布了今年年度报告的安排，大家可以先在网上预约。"
	_, err := testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "style", Text: text})
	wantCode(t, err, "STYLE_AI_OFF")
	noErr(t, testApp.SetNewsStyleRule(ctx, adm, "ai", app.NewsStyleRuleIn{Active: true}))
	t.Cleanup(func() { _ = testApp.SetNewsStyleRule(ctx, adm, "ai", app.NewsStyleRuleIn{Active: false}) })
	got, err := testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Part: "style", Text: text})
	noErr(t, err)
	if !reflect.DeepEqual(got.Style, []app.NewsAIStyle{{Text: "以经", Fix: "已经", Why: "错别字"}}) || len(got.Body) != 0 {
		t.Fatalf("style %+v", got)
	}
	c, err := testApp.CheckNews(ctx, d, app.NewsIn{Kind: "brief", Title: "x"})
	noErr(t, err)
	if !c.AIStyle {
		t.Fatal("the page is told the model's check may be asked for")
	}
}

// A brief may hold until a time (§12.3): after it, it leaves the channel's
// picks, its briefs and 今日要闻; its page stays, saying so, and so does
// its section's list; the desk lists it as out of date.
func TestNewsBriefExpire(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("封路快讯"))
	until := time.Now().Add(time.Hour)
	in.ExpiresAt = &until
	_, err := testApp.SaveNews(ctx, d, 0, in)
	wantCode(t, err, "VALIDATION") // a report holds
	in.Kind, in.Impact, in.Cover, in.Weight = "brief", nil, nil, "important"
	in.Body = []app.NewsBlock{{T: "p", X: "马卡蒂市 Ayala 大道今晚十点到明早五点封路施工，请绕行 EDSA 或 Buendia 大道。"}}
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, d, id)
	noErr(t, err)
	v := app.NewsViewer{Country: cc}
	shown := func() (flash, today, section bool) {
		home, err := testApp.NewsHome(ctx, v, app.NewsQuery{})
		noErr(t, err)
		flash = slices.Contains(newsIDs(home.Flash), id) || slices.Contains(newsIDs(home.Items), id)
		td, err := testApp.NewsToday(ctx, v)
		noErr(t, err)
		sec, err := testApp.NewsHome(ctx, v, app.NewsQuery{Section: "local"})
		noErr(t, err)
		return flash, slices.Contains(newsIDs(td), id), slices.Contains(newsIDs(sec.Items), id)
	}
	if f, td, s := shown(); !f || !td || !s {
		t.Fatalf("holding: in the briefs %v, today %v, the section %v", f, td, s)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE news_articles SET expires_at = now() - interval '1 minute' WHERE id=$1`, id)
	noErr(t, err)
	if f, td, s := shown(); f || td || !s {
		t.Fatalf("out of date: in the briefs %v, today %v, the section %v", f, td, s)
	}
	view, err := testApp.NewsDetail(ctx, v, id)
	noErr(t, err)
	if !view.Expired {
		t.Fatal("the page says it may be out of date")
	}
	list, err := testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{Kind: "brief", Q: "Buendia"})
	noErr(t, err)
	if i := slices.IndexFunc(list.Items, func(r app.NewsDeskRow) bool { return r.ID == id }); i < 0 || !list.Items[i].Expired {
		t.Fatalf("the desk's list, searched in the text: %+v", list.Items)
	}
}

// The desk's quick picks (§12.1): my drafts with what each lacks, the news
// waiting for me to review with since when.
func TestNewsDeskViews(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("我的草稿"))
	in.Cover = nil
	draft, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	in = newsReport(t, d, "local", cc, uniq("待复核"))
	in.Sensitive = []string{"case"}
	review, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, d, review))

	mine, err := testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "mine"})
	noErr(t, err)
	i := slices.IndexFunc(mine.Items, func(r app.NewsDeskRow) bool { return r.ID == draft })
	if i < 0 || !slices.Equal(mine.Items[i].Missing, []string{"cover"}) || slices.ContainsFunc(mine.Items, func(r app.NewsDeskRow) bool { return r.Status != "draft" || !r.Mine }) {
		t.Fatalf("my drafts: %+v", mine.Items)
	}
	if mine.Counts["mine"] != mine.Total || mine.Counts["mine"] < 1 {
		t.Fatalf("counts %v, total %d", mine.Counts, mine.Total)
	}
	// the writer does not review their own
	mr, err := testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "review_me"})
	noErr(t, err)
	if mr.Total != 0 || mr.Counts["review_me"] != 0 {
		t.Fatalf("a writer has none to review: %d", mr.Total)
	}
	lr, err := testApp.NewsDeskList(ctx, lead, app.NewsDeskFilter{View: "review_me"})
	noErr(t, err)
	i = slices.IndexFunc(lr.Items, func(r app.NewsDeskRow) bool { return r.ID == review })
	if i < 0 || lr.Items[i].SubmittedAt == nil || lr.Items[i].Missing != nil || lr.Counts["review_me"] != lr.Total {
		t.Fatalf("waiting for review: %+v", lr.Items)
	}
	_, err = testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "nobody"})
	wantCode(t, err, "VALIDATION")
}
