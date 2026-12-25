package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 河马新闻 (docs/NEWS_DESIGN.md, first batch): the editors' desk, a news's
// way out, the channel, comments, forwarding and the search engines.

// newsEditor adds an editor and signs them in, as the platform's back office
// does; review gives them the right to review, push and run the sections.
func newsEditor(t *testing.T, review bool) (app.NewsDesk, *app.User) {
	t.Helper()
	ctx := context.Background()
	name := uniq("ed")
	e, pw, err := testApp.CreateNewsEditor(ctx, adminActor(t), app.NewsEditorIn{Username: name, Name: "编辑" + name[len(name)-4:],
		Slug: name, Bio: "测试编辑", Review: review})
	noErr(t, err)
	if pw == "" || e.Slug != name {
		t.Fatalf("editor %+v, password %q", e, pw)
	}
	u := platformSignIn(t, name, pw)
	d := app.NewsDeskOf(u, "203.0.113.7")
	if d == nil || d.Admin || d.Review != review {
		t.Fatalf("desk %+v", d)
	}
	return *d, u
}

// newsCountry is a country of its own for a test: the channel is open.
func newsCountry() string {
	n := seq.Add(1) + time.Now().UnixNano()
	return fmt.Sprintf("Q%c", 'A'+byte(n%26))
}

func newsSectionID(t *testing.T, code string) int64 {
	t.Helper()
	list, err := testApp.NewsSections(context.Background(), true)
	noErr(t, err)
	for _, s := range list {
		if s.Code == code {
			return s.ID
		}
	}
	t.Fatalf("no section %s", code)
	return 0
}

func newsCover(t *testing.T, d app.NewsDesk) *app.NewsCover {
	t.Helper()
	img, err := testApp.SaveNewsImage(context.Background(), d, app.Upload{Data: smallJPEG(t)}, 1200, 675)
	noErr(t, err)
	return &app.NewsCover{URL: img.URL, W: 1200, H: 675, CreditKind: "title"}
}

// newsReport is a report ready to go out.
func newsReport(t *testing.T, d app.NewsDesk, section, cc, title string) app.NewsIn {
	t.Helper()
	para := "菲律宾移民局今天宣布，在菲律宾工作的外国人年度报到的截止日期是三月一日，逾期每人罚款五百比索。"
	return app.NewsIn{Kind: "report", Title: title, Dek: "外国人年度报到三月一日截止，逾期要罚款",
		Body: []app.NewsBlock{{T: "p", X: para}, {T: "h", X: "要带什么"}, {T: "ul", Items: []string{"护照原件和复印件", "ACR I-Card"}},
			{T: "p", X: "移民局说，今年可以在网上预约，也可以直接去各地办公室办理。马尼拉总部周六也开门，时间是早上八点到下午五点。" + para}},
		Impact:    []string{"三月一日前去移民局报到", "带护照和 ACR I-Card"},
		Cover:     newsCover(t, d),
		SectionID: newsSectionID(t, section), Scope: "country", Country: cc,
		Sources: []app.NewsSourceRef{{Name: "菲律宾移民局", URL: "https://immigration.gov.ph/annual-report", Title: "Annual Report 2027", Lang: "en"}},
		Checks:  map[string]bool{"facts": true, "sources": true, "no_names": true}}
}

func errDetails(t *testing.T, err error, code string) map[string]any {
	t.Helper()
	var e *app.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
	m, _ := e.Details.(map[string]any)
	return m
}

func newsIDs(list []app.NewsCard) []int64 {
	ids := []int64{}
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return ids
}

// The way out (§6.3, §6.10): what a news lacks is named; a plain news goes
// out at once; a safety alert waits for another editor who may review,
// never its own writer; an editor changes only their own; a correction is
// shown at its end; a news taken down is gone (410).
func TestNewsDesk(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, u := newsEditor(t, false)
	lead, _ := newsEditor(t, true)

	// an editor is not the platform: no store's back office, no brand
	if u.PlatformView() || u.MayUseBrand(1, 1) || u.IsPlatformAdmin {
		t.Fatalf("editor looks like the platform: %+v", u)
	}

	// a draft with only a title cannot go out, and says what it lacks
	id, err := testApp.SaveNews(ctx, ed, 0, app.NewsIn{Title: "只有标题", SectionID: newsSectionID(t, "local"), Country: cc})
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string)
	for _, k := range []string{"body", "impact", "sources", "cover", "checks"} {
		if !slices.Contains(miss, k) {
			t.Fatalf("missing %v lacks %s", miss, k)
		}
	}
	// filled in, it goes out at once
	in := newsReport(t, ed, "local", cc, "外国人年度报到三月一日截止")
	_, err = testApp.SaveNews(ctx, ed, id, in)
	noErr(t, err)
	st, err := testApp.PublishNews(ctx, ed, id)
	noErr(t, err)
	if st != "published" {
		t.Fatalf("status %s", st)
	}
	home, err := testApp.NewsHome(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, app.NewsQuery{})
	noErr(t, err)
	if !home.On || !slices.Contains(append(newsIDs(home.Items), newsIDs(home.Flash)...), id) && (home.Top == nil || home.Top.ID != id) {
		t.Fatalf("channel %+v lacks %d", home, id)
	}
	// another country does not see it
	other, err := testApp.NewsHome(ctx, app.NewsViewer{Country: "ZZ", Lang: "zh"}, app.NewsQuery{})
	noErr(t, err)
	if slices.Contains(newsIDs(other.Items), id) {
		t.Fatal("a country's news shown in another")
	}
	v, err := testApp.NewsDetail(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, id)
	noErr(t, err)
	if v.Title != in.Title || len(v.Sources) != 1 || len(v.Impact) != 2 || v.Author.Name == "" {
		t.Fatalf("news %+v", v)
	}

	// another editor's news is not theirs to change or take down
	other2, err := testApp.SaveNews(ctx, lead, 0, newsReport(t, lead, "local", cc, "另一位编辑的新闻"))
	noErr(t, err)
	_, err = testApp.SaveNews(ctx, ed, other2, newsReport(t, ed, "local", cc, "改别人的新闻"))
	wantCode(t, err, "NEWS_NOT_YOURS")
	wantCode(t, testApp.RemoveNews(ctx, ed, other2, "不该删"), "NEWS_NOT_YOURS")

	// a safety alert waits for another editor who may review
	alert, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "safety", cc, "马尼拉暴雨红色预警"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, alert)
	wantCode(t, err, "NEEDS_REVIEW")
	noErr(t, testApp.SubmitNews(ctx, ed, alert))
	_, err = testApp.ApproveNews(ctx, ed, alert, 0)
	wantCode(t, err, "NEWS_REVIEWER_ONLY")
	st, err = testApp.ApproveNews(ctx, lead, alert, 0)
	noErr(t, err)
	if st != "published" {
		t.Fatalf("approved: %s", st)
	}
	// nobody approves their own
	own, err := testApp.SaveNews(ctx, lead, 0, newsReport(t, lead, "safety", cc, "台风接近吕宋岛"))
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, lead, own))
	_, err = testApp.ApproveNews(ctx, lead, own, 0)
	wantCode(t, err, "OWN_NEWS")
	// sent back with a reason, it is a draft again
	noErr(t, testApp.ReturnNews(ctx, lead, own, "再找一个来源"))
	da, err := testApp.NewsDeskArticleOf(ctx, lead, own)
	noErr(t, err)
	if da.Status != "draft" {
		t.Fatalf("returned: %s", da.Status)
	}

	// a correction of a published news shows at its end; its old text is
	// kept (the time it changed is shown a minute after it went out)
	_, err = testApp.DB.Exec(ctx, `UPDATE news_articles SET published_at = now() - interval '1 hour' WHERE id=$1`, id)
	noErr(t, err)
	fix := newsReport(t, ed, "local", cc, in.Title)
	fix.Cover = in.Cover
	fix.Impact = []string{"三月一日前去移民局报到", "带护照、ACR I-Card 和一张照片"}
	_, err = testApp.SaveNews(ctx, ed, id, fix)
	noErr(t, err)
	// it waits in the 修改稿 until 更新 (docs/NEWS_DESK_DESIGN.md §11.1)
	_, err = testApp.UpdateNews(ctx, ed, id, app.NewsUpdateIn{FactChanged: true, Correction: "要带的材料加了一张照片"})
	noErr(t, err)
	v, err = testApp.NewsDetail(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, id)
	noErr(t, err)
	if len(v.Corrections) != 1 || v.ModifiedAt == nil || v.Impact[1] != fix.Impact[1] {
		t.Fatalf("corrected: %+v", v)
	}
	da, err = testApp.NewsDeskArticleOf(ctx, ed, id)
	noErr(t, err)
	if len(da.Versions) != 1 {
		t.Fatalf("versions %d", len(da.Versions))
	}

	// taken down: gone, with its reason in the audit
	noErr(t, testApp.RemoveNews(ctx, ed, id, "来源撤回了公告"))
	_, err = testApp.NewsDetail(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, id)
	wantCode(t, err, "NEWS_GONE")

	// the desk's list: the editor's own, by state
	page, err := testApp.NewsDeskList(ctx, ed, app.NewsDeskFilter{Mine: true})
	noErr(t, err)
	if page.Total < 2 {
		t.Fatalf("mine: %+v", page)
	}
	for _, r := range page.Items {
		if !r.Mine {
			t.Fatalf("not mine in mine: %+v", r)
		}
	}
}

// Comments (§5.4): out at once from someone who may write; held for a news
// read first and for a new account without an order; the editor answers
// as 河马新闻 with the official mark, picks one, hides one; closed comments
// take no more.
func TestNewsComments(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, _ := newsEditor(t, true)
	s := newStore(t, false)
	writer := eater(t, s)

	id, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", cc, "本地新闻评论测试"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	noErr(t, err)

	c1, err := testApp.AddNewsComment(ctx, writer, id, app.CommentIn{Body: "谢谢提醒，我下周就去报到 " + word("w"), Lang: "zh"})
	noErr(t, err)
	if c1.Status != "published" {
		t.Fatalf("comment %+v", c1)
	}
	// a new account without an order: held, only they see it
	fresh, _ := customer(t)
	_, err = testApp.JoinCommunity(ctx, fresh, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	c2, err := testApp.AddNewsComment(ctx, fresh, id, app.CommentIn{Body: "请问可以网上办吗 " + word("q"), Lang: "zh"})
	noErr(t, err)
	if c2.Status != "pending" {
		t.Fatalf("new account's comment %+v", c2)
	}
	page, err := testApp.NewsComments(ctx, app.NewsViewer{CustomerID: writer, Lang: "zh"}, id, "", 0)
	noErr(t, err)
	if len(page.Items) != 1 || page.Items[0].ID != c1.ID {
		t.Fatalf("others see %+v", page.Items)
	}
	mine, err := testApp.NewsComments(ctx, app.NewsViewer{CustomerID: fresh, Lang: "zh"}, id, "", 0)
	noErr(t, err)
	if len(mine.Items) != 2 {
		t.Fatalf("the writer sees %d", len(mine.Items))
	}

	// the editor answers, as the desk with the official mark; the writer is told
	_, err = testApp.ReplyNews(ctx, ed, id, app.ReplyNewsCommentIn{Body: "可以，移民局官网有预约入口", ReplyTo: c1.ID})
	noErr(t, err)
	if key, link := lastMessage(t, writer); key != "nw.reply" || link != fmt.Sprintf("/news/%d", id) {
		t.Fatalf("message %s %s", key, link)
	}
	replies, err := testApp.NewsCommentReplies(ctx, app.NewsViewer{Lang: "zh"}, c1.ID)
	noErr(t, err)
	if len(replies) != 1 || replies[0].Author.Kind != "editor" || !strings.Contains(replies[0].Author.Name, "河马新闻") {
		t.Fatalf("replies %+v", replies)
	}
	// a new account's first comments are the platform's to let out, not an
	// editor's (R24); the platform's desk lets it out; the editor picks the first
	wantCode(t, testApp.ApproveNewsComment(ctx, ed, id, c2.ID), "NEWS_COMMENT_PLATFORM")
	noErr(t, testApp.ApproveNewsComment(ctx, platformDesk(t), id, c2.ID))
	noErr(t, testApp.PickNewsComment(ctx, ed, id, c1.ID, true))
	page, err = testApp.NewsComments(ctx, app.NewsViewer{Lang: "zh"}, id, "", 0)
	noErr(t, err)
	if len(page.Picked) != 1 || page.Picked[0].ID != c1.ID {
		t.Fatalf("picked %+v", page.Picked)
	}
	// hidden: gone from everyone's view
	noErr(t, testApp.HideNewsComment(ctx, ed, id, c2.ID))
	page, err = testApp.NewsComments(ctx, app.NewsViewer{Lang: "zh"}, id, "", 0)
	noErr(t, err)
	for _, c := range append(page.Items, page.Picked...) {
		if c.ID == c2.ID {
			t.Fatal("hidden comment shown")
		}
	}

	// a reader's report folds it in the platform's queue
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: fresh}, app.ReportIn{Kind: "news_comment", ID: c1.ID, Reason: "spam"}))

	// closed: no more
	noErr(t, testApp.SetNewsComments(ctx, ed, id, app.NewsCommentsIn{Mode: "off"}))
	_, err = testApp.AddNewsComment(ctx, writer, id, app.CommentIn{Body: "还能评论吗", Lang: "zh"})
	wantCode(t, err, "COMMENTS_CLOSED")
}

// Forwarding (§5.5): to the plaza with the news's card, which shows as the
// official 河马新闻; "有用" and "收藏" count once a customer.
func TestNewsForward(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, _ := newsEditor(t, false)
	s := newStore(t, false)
	writer := eater(t, s)
	id, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", cc, "转发测试新闻"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	noErr(t, err)

	n, err := testApp.LikeNews(ctx, writer, id, true)
	noErr(t, err)
	n2, err := testApp.LikeNews(ctx, writer, id, true)
	noErr(t, err)
	if n != 1 || n2 != 1 {
		t.Fatalf("likes %d %d", n, n2)
	}
	_, err = testApp.KeepNews(ctx, writer, id, true)
	noErr(t, err)
	saves, _, err := testApp.MyNewsSaves(ctx, writer, "zh", 0)
	noErr(t, err)
	if !slices.Contains(newsIDs(saves), id) {
		t.Fatal("not in my saves")
	}
	code, err := testApp.ShareNews(ctx, id, "link", "")
	noErr(t, err)
	if len(code) != 8 {
		t.Fatalf("share code %q", code)
	}

	// passed on to the plaza with no words: the post is the news's card
	p := newPlace(t)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	at := &app.LatLng{p.lat, p.lng}
	_, err = testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Topic: "show", At: at}, uniq("k"))
	if err == nil {
		t.Fatal("a post with nothing in it")
	}
	sp, err := testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{NewsID: id, At: at}, uniq("k"))
	noErr(t, err)
	fp, err := testApp.PostDetail(ctx, app.PostViewer{CustomerID: writer, Lang: "zh"}, sp.ID)
	noErr(t, err)
	if len(fp.Cards) != 1 || fp.Cards[0].K != "news" || fp.Cards[0].ID != id || fp.Topic != "" {
		t.Fatalf("the plaza post of a news %+v", fp)
	}

	// the card of a news, sent in a chat or pasted
	reader := app.CardViewer{Kind: "customer", CustomerID: writer}
	views, err := testApp.CardViews(ctx, reader, []app.CardRef{{K: "news", ID: id}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State != "ok" || !strings.Contains(views[0].Store, "河马新闻") {
		t.Fatalf("card %+v", views)
	}
	noErr(t, testApp.RemoveNews(ctx, ed, id, "测试下架"))
	views, err = testApp.CardViews(ctx, reader, []app.CardRef{{K: "news", ID: id}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State != "off" {
		t.Fatalf("card of a news taken down %+v", views)
	}
}

// The search engines (§7): the news's page has its whole text, NewsArticle,
// og:type article and large pictures; a brief too short is read, not
// listed; the news sitemap has the last two days'; taken down, 410.
func TestNewsSEO(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	cc := newsCountry()
	ed, _ := newsEditor(t, false)
	in := newsReport(t, ed, "local", cc, "搜索引擎测试新闻")
	id, err := a.SaveNews(ctx, ed, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, ed, id)
	noErr(t, err)

	h, err := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/news/%d", id), "zh")
	noErr(t, err)
	if h == nil || h.Status != http.StatusOK || h.Robots != "" || h.Canonical != fmt.Sprintf("https://order.test/zh/news/%d", id) {
		t.Fatalf("head %+v", h)
	}
	tags := h.Tags()
	for _, want := range []string{`og:type" content="article"`, `article:published_time`, `max-image-preview:large`, `"NewsArticle"`,
		"对你有什么影响", "菲律宾移民局"} {
		if !strings.Contains(tags+h.Body, want) {
			t.Fatalf("page lacks %s:\n%s\n%s", want, tags, h.Body)
		}
	}
	ld := ldScript.FindStringSubmatch(tags)
	var graph []map[string]any
	noErr(t, json.Unmarshal([]byte(ld[1]), &graph))
	if graph[0]["headline"] != in.Title || graph[0]["publisher"] == nil || graph[0]["isBasedOn"] == nil {
		t.Fatalf("NewsArticle %v", graph[0])
	}

	// the news sitemap has it; the index names the news sitemaps
	doc := sitemapDoc(t, a, "/sitemap-news.xml")
	if !strings.Contains(doc, fmt.Sprintf("/zh/news/%d<", id)) || !strings.Contains(doc, "<news:name>河马新闻</news:name>") {
		t.Fatalf("news sitemap:\n%s", doc)
	}
	if idx := sitemapDoc(t, a, "/sitemap.xml"); !strings.Contains(idx, "/sitemap-news.xml") || !strings.Contains(idx, "/sitemap-news-archive.xml?m=") {
		t.Fatalf("index:\n%s", idx)
	}
	month := time.Now().UTC().Format("2006-01")
	if doc := sitemapDoc(t, a, "/sitemap-news-archive.xml?m="+month); !strings.Contains(doc, fmt.Sprintf("/zh/news/%d<", id)) {
		t.Fatalf("archive %s:\n%s", month, doc)
	}

	// the channel's page and the policy page
	h, err = a.PageHead(ctx, "https://order.test", "order.test", "/news", "zh")
	noErr(t, err)
	if h == nil || h.Status != http.StatusOK || !strings.Contains(h.Body, in.Title) {
		t.Fatalf("channel page %+v", h)
	}
	h, err = a.PageHead(ctx, "https://order.test", "order.test", "/zh/news/policy", "zh")
	noErr(t, err)
	if h == nil || !strings.Contains(h.Body, "更正") {
		t.Fatalf("policy %+v", h)
	}

	// a short brief: read, not listed
	brief, err := a.SaveNews(ctx, ed, 0, app.NewsIn{Kind: "brief", Title: "今晚停电", Body: []app.NewsBlock{{T: "p", X: "马卡蒂部分地区今晚十点到明早六点停电，电力公司说是线路检修，请提前准备好照明。"}},
		SectionID: newsSectionID(t, "local"), Scope: "country", Country: cc,
		Sources: []app.NewsSourceRef{{Name: "Meralco", URL: "https://meralco.com.ph/advisory"}},
		Checks:  map[string]bool{"facts": true, "sources": true, "no_names": true}})
	noErr(t, err)
	_, err = a.PublishNews(ctx, ed, brief)
	noErr(t, err)
	h, err = a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/news/%d", brief), "zh")
	noErr(t, err)
	if h.Robots == "" {
		t.Fatal("a short brief is listed")
	}

	// taken down: 410
	noErr(t, a.RemoveNews(ctx, ed, id, "测试下架"))
	h, err = a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/news/%d", id), "zh")
	noErr(t, err)
	if h.Status != http.StatusGone {
		t.Fatalf("taken down: %d", h.Status)
	}
	if doc := sitemapDoc(t, a, "/sitemap-news.xml"); strings.Contains(doc, fmt.Sprintf("/zh/news/%d<", id)) {
		t.Fatal("taken down, still in the news sitemap")
	}
}

// A scheduled news goes out on its own: its writer's change after review,
// or one that makes it need review, sends it back to a draft
// (docs/SECURITY_REVIEW_NEW_MODULES.md R22).
func TestNewsScheduledChangeGoesBack(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	writer, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	status := func(id int64) string {
		var s string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM news_articles WHERE id=$1`, id).Scan(&s))
		return s
	}
	later := time.Now().Add(3 * time.Hour).Truncate(time.Minute)

	// a safety alert for tomorrow morning, looked at by the lead
	in := newsReport(t, writer, "safety", cc, "台风预警 定时")
	in.PublishAt = &later
	id, err := testApp.SaveNews(ctx, writer, 0, in)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, writer, id))
	st, err := testApp.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)
	if st != "scheduled" || status(id) != "scheduled" {
		t.Fatalf("approved for later: %s", st)
	}
	// its writer changes the title before it goes out: a draft again
	in.Title = "台风预警 改过的标题"
	_, err = testApp.SaveNews(ctx, writer, id, in)
	noErr(t, err)
	if s := status(id); s != "draft" {
		t.Fatalf("changed after review: %s", s)
	}
	// the lead's own change keeps it
	noErr(t, testApp.SubmitNews(ctx, writer, id))
	_, err = testApp.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)
	in.Dek = "台风预警，明早停课"
	_, err = testApp.SaveNews(ctx, lead, id, in)
	noErr(t, err)
	if s := status(id); s != "scheduled" {
		t.Fatalf("the lead's change: %s", s)
	}

	// a plain news scheduled by its writer, made sensitive: a draft again
	plain := newsReport(t, writer, "community", cc, "社区活动 定时")
	plain.PublishAt = &later
	pid, err := testApp.SaveNews(ctx, writer, 0, plain)
	noErr(t, err)
	st, err = testApp.PublishNews(ctx, writer, pid)
	noErr(t, err)
	if st != "scheduled" {
		t.Fatalf("plain news for later: %s", st)
	}
	plain.Dek = "社区活动，改了时间"
	_, err = testApp.SaveNews(ctx, writer, pid, plain)
	noErr(t, err)
	if s := status(pid); s != "scheduled" {
		t.Fatalf("a plain change: %s", s)
	}
	plain.Sensitive = []string{"politics"}
	_, err = testApp.SaveNews(ctx, writer, pid, plain)
	noErr(t, err)
	if s := status(pid); s != "draft" {
		t.Fatalf("made sensitive: %s", s)
	}
}

// platformDesk is a platform administrator at the news desk.
func platformDesk(t *testing.T) app.NewsDesk {
	t.Helper()
	ctx := context.Background()
	noErr(t, testApp.EnsurePlatformAdmin(ctx, "admin-apptest", "password1"))
	u := platformSignIn(t, "admin-apptest", "password1")
	d := app.NewsDeskOf(u, "203.0.113.9")
	if d == nil || !d.Admin {
		t.Fatalf("platform desk %+v", d)
	}
	return *d
}

// An editor lets out the comments a news reviews first, not what readers
// reported or the words caught (docs/SECURITY_REVIEW_NEW_MODULES.md R24).
func TestNewsEditorLetsOutOnlyReviewed(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, _ := newsEditor(t, false)
	s := newStore(t, false)
	writer, reader := eater(t, s), eater(t, s)
	in := newsReport(t, ed, "local", cc, "先审评论的新闻")
	in.CommentMode = "review"
	id, err := testApp.SaveNews(ctx, ed, 0, in)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	noErr(t, err)
	c, err := testApp.AddNewsComment(ctx, writer, id, app.CommentIn{Body: "这个消息很有用 " + word("r"), Lang: "zh"})
	noErr(t, err)
	if c.Status != "pending" {
		t.Fatalf("reviewed first: %+v", c)
	}
	noErr(t, testApp.ApproveNewsComment(ctx, ed, id, c.ID))
	// out, then reported enough to fold: the platform's
	_, err = testApp.DB.Exec(ctx, `UPDATE news_comments SET status='folded' WHERE id=$1`, c.ID)
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: reader}, app.ReportIn{Kind: "news_comment", ID: c.ID, Reason: "spam"}))
	wantCode(t, testApp.ApproveNewsComment(ctx, ed, id, c.ID), "NEWS_COMMENT_PLATFORM")
	noErr(t, testApp.ApproveNewsComment(ctx, platformDesk(t), id, c.ID))
}
