package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 11: the news (B26).

// b11PublishedNews puts a news out on the desk of d.
func b11PublishedNews(t *testing.T, a *app.App, d app.NewsDesk, in app.NewsIn) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)
	return id
}

// B26-5: the 头条 is left out of every page of the recommended list, so
// that the second page neither repeats the first's last card nor shows it.
func TestReviewB11NewsTopOnEveryPage(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	lead, _ := newsEditor(t, true)
	base := newsReport(t, lead, "local", cc, "分页测试")
	for i := range 21 {
		in := base
		in.Title = fmt.Sprintf("分页测试新闻 %s %d", word("p"), i)
		b11PublishedNews(t, testApp, lead, in)
	}
	top := base
	top.Title, top.Weight = "分页测试头条 "+word("t"), "top"
	topID := b11PublishedNews(t, testApp, lead, top)

	v := app.NewsViewer{Lang: "zh", Country: cc}
	p1, err := testApp.NewsHome(ctx, v, app.NewsQuery{})
	noErr(t, err)
	if p1.Top == nil || p1.Top.ID != topID || !p1.More {
		t.Fatalf("the first page: top %+v, more %v", p1.Top, p1.More)
	}
	p2, err := testApp.NewsHome(ctx, v, app.NewsQuery{Offset: len(p1.Items)})
	noErr(t, err)
	if p2.Top != nil {
		t.Fatalf("the second page has a top: %+v", p2.Top)
	}
	seen := map[int64]bool{}
	for _, c := range append(p1.Items, p2.Items...) {
		if c.ID == topID || seen[c.ID] {
			t.Fatalf("card %d twice (top %d): %v / %v", c.ID, topID, newsIDs(p1.Items), newsIDs(p2.Items))
		}
		seen[c.ID] = true
	}
}

// B26-6: comments opened on a news out with them off close when the days
// say, not never.
func TestReviewB11NewsCommentsOpenedClose(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	lead, _ := newsEditor(t, true)
	in := newsReport(t, lead, "local", cc, "评论开关测试 "+word("c"))
	in.CommentMode = "off"
	id := b11PublishedNews(t, testApp, lead, in)
	var until *time.Time
	var out time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT comments_until, published_at FROM news_articles WHERE id=$1`, id).Scan(&until, &out))
	if until != nil {
		t.Fatalf("comments off, closing at %v", until)
	}
	in.CommentMode = "open"
	_, err := testApp.SaveNews(ctx, lead, id, in)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT comments_until FROM news_articles WHERE id=$1`, id).Scan(&until))
	if until == nil || until.Sub(out) != 7*24*time.Hour {
		t.Fatalf("opened: closing at %v (out %v)", until, out)
	}
}

// B26-7: who complained is told the result: by email, and in their
// messages when they were signed in.
func TestReviewB11NewsComplaintAnswered(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	news := b11PublishedNews(t, testApp, d, newsReport(t, d, "local", cc, "投诉结果测试 "+word("r")))
	reader, _ := customer(t)
	email := word("rd") + "@example.com"
	n := seq.Add(1)
	ip := fmt.Sprintf("198.18.%d.%d", n%250, (n/250+time.Now().UnixNano())%250)
	cid, err := testApp.AddNewsComplaint(ctx, news, reader, ip, app.NewsComplaintIn{Reason: "false", Body: "日期写错了，应该是三月一日。", Email: email})
	noErr(t, err)
	noErr(t, testApp.HandleNewsComplaint(ctx, d, cid, app.NewsComplaintAction{Action: "reject", Result: "核对过原文，日期没有写错。"}))
	var to, subject, body string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT payload->>'to', payload->>'subject', payload->>'body' FROM jobs WHERE kind='email' AND payload->>'to'=$1`,
		email).Scan(&to, &subject, &body))
	if !strings.Contains(body, "核对过原文，日期没有写错。") || !strings.Contains(body, "没有成立") || subject == "" {
		t.Fatalf("the email: %q %q", subject, body)
	}
	if key, link := lastMessage(t, reader); key != "nw.complaint" || link != fmt.Sprintf("/news/%d", news) {
		t.Fatalf("the reader's message: %s %s", key, link)
	}
}

// B26-10, B26-15: an answer under a comment its writer deleted is not
// counted; a comment the desk hid is still its writer's to see.
func TestReviewB11NewsCommentsCountAndHidden(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, _ := newsEditor(t, true)
	s := newStore(t, false)
	writer, other, third := eater(t, s), eater(t, s), eater(t, s)
	id := b11PublishedNews(t, testApp, ed, newsReport(t, ed, "local", cc, "评论计数测试 "+word("n")))

	c1, err := testApp.AddNewsComment(ctx, writer, id, app.CommentIn{Body: "谢谢提醒 " + word("a"), Lang: "zh"})
	noErr(t, err)
	r1, err := testApp.AddNewsComment(ctx, other, id, app.CommentIn{Body: "同感 " + word("b"), Lang: "zh", ReplyTo: c1.ID})
	noErr(t, err)
	if c1.Status != "published" || r1.Status != "published" {
		t.Fatalf("comments %+v %+v", c1, r1)
	}
	count := func() int {
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT comments FROM news_articles WHERE id=$1`, id).Scan(&n))
		return n
	}
	if n := count(); n != 2 {
		t.Fatalf("two comments counted %d", n)
	}
	noErr(t, testApp.DeleteMyNewsComment(ctx, writer, c1.ID))
	if n := count(); n != 0 {
		t.Fatalf("the comment deleted, its answer still counted: %d", n)
	}

	c2, err := testApp.AddNewsComment(ctx, third, id, app.CommentIn{Body: "我也去过了 " + word("c"), Lang: "zh"})
	noErr(t, err)
	noErr(t, testApp.HideNewsComment(ctx, ed, id, c2.ID))
	mine, err := testApp.NewsComments(ctx, app.NewsViewer{CustomerID: third, Lang: "zh"}, id, "", 0)
	noErr(t, err)
	if !slices.ContainsFunc(mine.Items, func(c app.NewsComment) bool { return c.ID == c2.ID }) {
		t.Fatalf("its writer does not see the hidden comment: %+v", mine.Items)
	}
	others, err := testApp.NewsComments(ctx, app.NewsViewer{CustomerID: other, Lang: "zh"}, id, "", 0)
	noErr(t, err)
	if slices.ContainsFunc(others.Items, func(c app.NewsComment) bool { return c.ID == c2.ID }) {
		t.Fatal("others see the hidden comment")
	}
}

// b11EditingTranslator changes the news while it translates, as an editor
// saving a correction meanwhile.
type b11EditingTranslator struct{ during func() }

func (*b11EditingTranslator) Name() string { return "editing" }

func (e *b11EditingTranslator) Translate(_ context.Context, _, to string, texts []string) ([]string, error) {
	e.during()
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = to + ":" + s
	}
	return out, nil
}

// B26-11: a translation of the words before a change is not kept.
func TestReviewB11NewsTranslationOfOldWords(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, "翻译期间改稿 "+word("x"))
	id := b11PublishedNews(t, a, d, in)
	changed := in
	changed.Title = "翻译期间改稿（已更正） " + word("y")
	a.Translator = &b11EditingTranslator{during: func() {
		_, err := a.SaveNews(ctx, d, id, changed)
		noErr(t, err)
	}}
	got, err := a.TranslateNews(ctx, id, "en")
	noErr(t, err)
	if got.Title != "en:"+in.Title {
		t.Fatalf("the reader's translation: %q", got.Title)
	}
	var kept bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT tr ? 'en' FROM news_articles WHERE id=$1`, id).Scan(&kept))
	if kept {
		t.Fatal("the translation of the old words was kept")
	}
}

// B26-12: a reader of Traditional Chinese reads a table's head and cells
// and the sources' names turned too.
func TestReviewB11NewsHantTables(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, "繁体表格测试 "+word("h"))
	in.Body = append(in.Body, app.NewsBlock{T: "table", X: "价格对比", Head: []string{"店铺", "价格"}, Rows: [][]string{{"鸡肉饭专门店", "120"}}},
		app.NewsBlock{T: "bars", X: "满意度", Rows: [][]string{{"满意", "80"}, {"不满意", "20"}}})
	id := b11PublishedNews(t, testApp, d, in)
	v, err := testApp.NewsDetail(ctx, app.NewsViewer{Lang: "zh-Hant", Country: cc}, id)
	noErr(t, err)
	var table, bars *app.NewsBlock
	for i := range v.Body {
		switch v.Body[i].T {
		case "table":
			table = &v.Body[i]
		case "bars":
			bars = &v.Body[i]
		}
	}
	if table == nil || bars == nil {
		t.Fatalf("body %+v", v.Body)
	}
	if table.X != "價格對比" || table.Head[0] != "店鋪" || table.Head[1] != "價格" || table.Rows[0][0] != "雞肉飯專門店" || table.Rows[0][1] != "120" {
		t.Fatalf("the table: %q %v %v", table.X, table.Head, table.Rows)
	}
	if bars.Rows[1][0] != "不滿意" || bars.Rows[1][1] != "20" {
		t.Fatalf("the bars: %v", bars.Rows)
	}
	if v.Sources[0].Name != "菲律賓移民局" {
		t.Fatalf("the source: %q", v.Sources[0].Name)
	}
}

// B26-13: a list's page past its end is not one for a search engine.
func TestReviewB11NewsListPastEnd(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	base := newsReport(t, d, "local", cc, "列表翻页测试")
	for i := range 3 {
		in := base
		in.Title = fmt.Sprintf("列表翻页测试 %s %d", word("l"), i)
		b11PublishedNews(t, a, d, in)
	}
	path := "/zh/news/" + strings.ToLower(cc) + "/local"
	h, err := a.PageHead(ctx, "https://order.test", "order.test", path, "zh")
	noErr(t, err)
	if h.Status != 200 || h.Robots != "" {
		t.Fatalf("the first page: %d %q", h.Status, h.Robots)
	}
	h, err = a.PageHead(ctx, "https://order.test", "order.test", path+"?page=90", "zh")
	noErr(t, err)
	if h.Status == 200 && h.Robots == "" {
		t.Fatalf("an empty page 90 is listed:\n%s", h.Body)
	}
}

// B26-16: a wrong country code or day is a validation error, not a 500.
func TestReviewB11NewsBadCodesAndDays(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	_, err := testApp.SaveNewsSource(ctx, d, 0, app.NewsSourceRow{Name: uniq("src"), URL: "https://example.com/x", Kind: "local",
		Country: "P1", Lang: "en", Use: "link", Trust: "normal", EveryMin: 15})
	wantCode(t, err, "VALIDATION")
	in := newsReport(t, d, "local", cc, "错误国家代码 "+word("q"))
	in.Scope, in.PlazaID, in.Country = "city", 0, "PHL"
	_, err = testApp.SaveNews(ctx, d, 0, in)
	wantCode(t, err, "VALIDATION")
	src := newsSource(t, testApp, d, uniq("src"), "", cc)
	_, err = testApp.SaveNewsLicense(ctx, d, 0, app.NewsLicenseIn{SourceID: src, StartsOn: "2026-01-01", EndsOn: "2026-13-45"})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SaveNewsTopic(ctx, d, 0, app.NewsTopic{Name: "错误日期", Slug: word("tp"), StartsOn: "2026-02-30", Active: true})
	wantCode(t, err, "VALIDATION")
}

// B26-14: the desk's comments are not asked for by "deleted".
func TestReviewB11NewsDeskNoDeleted(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	id := b11PublishedNews(t, testApp, d, newsReport(t, d, "local", cc, "编辑台评论筛选 "+word("f")))
	_, err := testApp.NewsDeskComments(ctx, d, id, "deleted")
	wantCode(t, err, "VALIDATION")
	_, err = testApp.NewsDeskComments(ctx, d, id, "folded")
	noErr(t, err)
}

// B26-18: a reader gets two safety alerts on their own day at most, a
// world alert counted on it too, not on the world's (UTC) day.
func TestReviewB11NewsAlertsOnReadersDay(t *testing.T) {
	need(t)
	ctx := context.Background()
	lead, _ := newsEditor(t, true)
	other, _ := newsEditor(t, true)
	const cc = "BN" // UTC+8
	reader := newsReader(t, cc, true, false)
	// 23:30 UTC: 07:30 of the next day in Brunei, before its morning news
	now := time.Now().UTC()
	at := time.Date(now.Year(), now.Month(), now.Day(), 23, 30, 0, 0, time.UTC).AddDate(0, 0, -1)
	push := func() {
		for range 10 {
			_, err := testApp.NewsPushAt(ctx, at)
			noErr(t, err)
			var open int
			noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM news_push_log WHERE done_at IS NULL`).Scan(&open))
			if open == 0 {
				return
			}
		}
	}
	first := pushedNews(t, lead, other, cc, "文莱停水通知 一 "+word("w"))
	second := pushedNews(t, lead, other, cc, "文莱停水通知 二 "+word("w"))
	push()
	if !slices.Contains(pushedTo(t, first), reader) || !slices.Contains(pushedTo(t, second), reader) {
		t.Fatalf("the country's alerts: %v, %v", pushedTo(t, first), pushedTo(t, second))
	}
	fresh := newsReader(t, cc, true, false)

	in := newsReport(t, lead, "world", "", "全球安全提醒 "+word("g"))
	in.Scope, in.Country, in.Push = "global", "", true
	world, err := testApp.SaveNews(ctx, lead, 0, in)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, lead, world))
	st, err := testApp.ApproveNews(ctx, other, world, 0)
	noErr(t, err)
	if st != "published" {
		t.Fatalf("approved: %s", st)
	}
	push()
	got := pushedTo(t, world)
	if slices.Contains(got, reader) {
		t.Fatalf("a third alert on the reader's day (%d): %v", reader, got)
	}
	if !slices.Contains(got, fresh) {
		t.Fatalf("the world alert did not reach a reader with none that day (%d): %v", fresh, got)
	}
}

// B26-19: the sitemap lists a country's section only where it is shown,
// as its page does.
func TestReviewB11NewsSitemapShownSections(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	cc := newsCountry()
	lead, _ := newsEditor(t, true)
	code := word("sec")
	sec := app.NewsSection{Code: code, Name: "限国家栏目", Scope: "country", CommentMode: "open", InFeed: true, Active: true}
	sid, err := a.SaveNewsSection(ctx, lead, 0, sec)
	noErr(t, err)
	base := newsReport(t, lead, "local", cc, "栏目国家测试")
	base.SectionID = sid
	for i := range 3 {
		in := base
		in.Title = fmt.Sprintf("栏目国家测试 %s %d", word("s"), i)
		b11PublishedNews(t, a, lead, in)
	}
	url := "/news/" + strings.ToLower(cc) + "/" + code + "<"
	if doc := sitemapDoc(t, a, "/sitemap-news-pages.xml"); !strings.Contains(doc, url) {
		t.Fatalf("the section's list is not in the sitemap:\n%s", doc)
	}
	sec.Countries = []string{"Z" + cc[1:]}
	_, err = a.SaveNewsSection(ctx, lead, sid, sec)
	noErr(t, err)
	h, err := a.PageHead(ctx, "https://order.test", "order.test", "/zh/news/"+strings.ToLower(cc)+"/"+code, "zh")
	noErr(t, err)
	if h.Status != 404 {
		t.Fatalf("the section not shown in %s: %d", cc, h.Status)
	}
	if doc := sitemapDoc(t, a, "/sitemap-news-pages.xml"); strings.Contains(doc, url) {
		t.Fatalf("a section not shown in %s is in the sitemap", cc)
	}
}

// B26-20: a lead folded by itself is one again when a new report of the
// same event comes in; one an editor ignored stays ignored.
func TestReviewB11NewsFoldedLeadReopens(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIModel, r.AIWriteModel = "stub", "stub" })
	a := seoApp(t)
	a.NewsFetchLocal = true
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	for _, byEditor := range []bool{false, true} {
		freshLeads(t)
		srv := newNewsFeedServer(t)
		_, _, err := a.FetchNewsSourceNow(ctx, d, newsSource(t, a, d, uniq("src"), srv.URL+"/feed.xml", cc))
		noErr(t, err)
		lead := leadOf(t, a, srv.URL+"/a1")
		if byEditor {
			noErr(t, a.SetNewsLead(ctx, d, lead, "ignore", 0))
		} else {
			_, err = a.DB.Exec(ctx, `UPDATE news_leads SET status='ignored', handled_by=NULL WHERE id=$1`, lead)
			noErr(t, err)
		}
		_, _, err = a.FetchNewsSourceNow(ctx, d, newsSource(t, a, d, uniq("src"), srv.URL+"/atom.xml", cc))
		noErr(t, err)
		if got := leadOf(t, a, srv.URL+"/b1"); got != lead {
			t.Fatalf("the same typhoon in another lead: %d, %d", got, lead)
		}
		var status string
		noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM news_leads WHERE id=$1`, lead).Scan(&status))
		if want := map[bool]string{false: "new", true: "ignored"}[byEditor]; status != want {
			t.Fatalf("ignored by an editor %v: %s, want %s", byEditor, status, want)
		}
	}
}

// B26-21: the leads a deleted draft was written from are leads again.
func TestReviewB11NewsDraftLeadBack(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	plain, _ := newsEditor(t, false)
	var lead int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO news_leads (title, country, ai_at) VALUES ($1, $2, now()) RETURNING id`,
		"线索草稿测试 "+word("d"), cc).Scan(&lead))
	id, err := testApp.WriteNewsLead(ctx, plain, lead)
	noErr(t, err)
	noErr(t, testApp.DeleteNewsDraft(ctx, plain, id))
	var status string
	var article *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status, article_id FROM news_leads WHERE id=$1`, lead).Scan(&status, &article))
	if status != "new" || article != nil {
		t.Fatalf("the lead after its draft went: %s %v", status, article)
	}
}
