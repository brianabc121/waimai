package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 平台运营接口第四批上② (docs/OPS_API_DESIGN.md §11): the leads a key
// pushes into the inbox, the drafts it writes for an editor, the 修改稿 of
// the news it wrote, and the accounts' comments under the news.

func opsNewsKey(t *testing.T) *app.OpsKey {
	t.Helper()
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"news", "feed", "comment", "accounts"}})
	return k
}

// Leads go into the inbox as the feeds' do, marked as the key's: one
// address once, a title told alike in the event's lead, ninjs read for its
// headline, summary, page and language, a summary of the key's own words
// only; so many a day (YY71, YY77, YY79).
func TestOpsNewsLeads(t *testing.T) {
	need(t)
	ctx := context.Background()
	opsRules(t, nil)
	freshLeads(t)
	k := opsNewsKey(t)
	cc := newsCountry()
	src := newsSource(t, testApp, platformDesk(t), uniq("移民局"), "", cc)
	w := wordOf("x", 6)
	url := "https://immigration.example/news/" + w
	title := "Bureau of Immigration extends annual report deadline " + w
	at := time.Now().Add(-2 * time.Hour)
	out, err := testApp.OpsPushNewsLeads(ctx, k, []app.OpsNewsLeadIn{
		{SourceID: src, Title: title, URL: url, PublishedAt: &at, Lang: "en-PH", Summary: "The deadline moves to March 15."},
		{SourceID: src, Title: title + " again", URL: url + "-2"},
		{SourceID: src, Title: "something else entirely " + w, URL: url},
		{Title: "no source " + w, URL: url + "-3"},
		{SourceID: src, Title: "too long a summary " + w, URL: url + "-4", Summary: strings.Repeat("长", 301)},
		{SourceID: src, Ninjs: &app.OpsNinjs{URI: "urn:newsml:example:" + w, Language: "zh-Hant-TW", FirstCreated: &at,
			Headlines:    []app.OpsNinjsText{{Role: "main", Value: "<b>移民局</b>延長年度報到 " + w, ContentType: "text/html"}},
			Descriptions: []app.OpsNinjsText{{Role: "summary", Value: "截止日延到三月十五日。"}},
			Renditions:   []app.OpsNinjsRendition{{Name: "web", Href: url + "-n", ContentType: "text/html"}}}},
	})
	noErr(t, err)
	statuses := []string{}
	for _, o := range out {
		statuses = append(statuses, o.Status)
	}
	if want := []string{"new", "joined", "duplicate", "refused", "refused", "new"}; !slices.Equal(statuses, want) {
		t.Fatalf("leads %v, want %v: %+v", statuses, want, out)
	}
	if out[1].LeadID != out[0].LeadID || out[2].LeadID != out[0].LeadID || out[5].LeadID == out[0].LeadID {
		t.Fatalf("leads %+v", out)
	}
	if out[3].Error["code"] != "VALIDATION" || out[4].Error["code"] != "VALIDATION" || out[2].Error["code"] != "DUPLICATE" {
		t.Fatalf("errors %+v", out)
	}
	page, err := testApp.NewsInbox(ctx, app.NewsInboxFilter{Status: "all", Q: w})
	noErr(t, err)
	l := leadIn(t, page, out[0].LeadID)
	if len(l.Items) != 2 || l.Items[0].Ops != k.Name || l.Items[0].Lang != "en" || l.Items[0].Summary != "The deadline moves to March 15." {
		t.Fatalf("lead in the inbox %+v", l)
	}
	n := leadIn(t, page, out[5].LeadID)
	if it := n.Items[0]; it.URL != url+"-n" || it.Title != "移民局 延長年度報到 "+w || it.Lang != "zh-Hant" || it.Summary != "截止日延到三月十五日。" || it.Ops != k.Name {
		t.Fatalf("ninjs lead %+v", it)
	}

	// so many a day, every key together
	opsRules(t, func(r *app.OpsRules) { r.NewsLeadDay = 0 })
	_, err = testApp.OpsPushNewsLeads(ctx, k, []app.OpsNewsLeadIn{{SourceID: src, Title: "one more " + w, URL: url + "-5"}})
	if d := errDetailsOf(t, err, "OPS_LIMIT"); d["limit"] != "news_lead_day" {
		t.Fatalf("limit %+v", d)
	}
	opsRules(t, nil)
	_, err = testApp.OpsPushNewsLeads(ctx, k, nil)
	ypCodeIs(t, err, "VALIDATION")

	// a batch of leads goes as the single call does
	j, err := testApp.OpsCreateJob(ctx, k, app.OpsJobIn{Kind: "news_leads", Leads: []app.OpsNewsLeadIn{
		{SourceID: src, Title: "batch lead " + w, URL: url + "-b1"},
		{SourceID: src, Title: "a lead already in", URL: url},
	}}, false)
	noErr(t, err)
	runJobs(t)
	items, _, err := testApp.OpsJobItems(ctx, k, j.ID, "", 0)
	noErr(t, err)
	if len(items) != 2 || items[0].Status != "ok" || items[0].LeadID == nil || items[0].Code != "new" || items[1].Status != "duplicate" {
		t.Fatalf("batch items %+v", items)
	}
	// a key without news may not
	k2, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"post"}})
	_, err = testApp.OpsCreateJob(ctx, k2, app.OpsJobIn{Kind: "news_leads", Leads: []app.OpsNewsLeadIn{{SourceID: src, Title: "x", URL: url + "-z"}}}, false)
	ypCodeIs(t, err, "KEY_NOT_ALLOWED")
}

func ypCodeIs(t *testing.T, err error, code string) {
	t.Helper()
	if got := ypCode(t, err); got != code {
		t.Fatalf("want %s, got %s (%v)", code, got, err)
	}
}

// opsNewsDraft is a report as a key writes it for an editor: the words of
// newsReport, its cover sent through the key.
func opsNewsDraft(t *testing.T, k *app.OpsKey, d app.NewsDesk, editor, cc, title string) app.OpsNewsIn {
	t.Helper()
	img, err := testApp.OpsSaveNewsImage(context.Background(), k, opsPicture(t))
	noErr(t, err)
	r := newsReport(t, d, "local", cc, title)
	return app.OpsNewsIn{OpsNewsWords: app.OpsNewsWords{Title: r.Title, Dek: r.Dek, Body: r.Body, Impact: r.Impact,
		Cover: &app.NewsCover{URL: img.URL, W: img.W, H: img.H, CreditKind: "title"}, Sources: r.Sources},
		Kind: "report", Section: "local", Scope: "country", Country: cc, Editor: editor, Ref: uniq("news")}
}

// A draft waits for its editor (待我复核 · 来自接口, a note @-ing them):
// the key never publishes, ticks no box, changes it only while nobody on
// the desk saved it since; a news out takes a 修改稿, which the editor puts
// out; so many a day (YY72–YY78).
func TestOpsNewsDrafts(t *testing.T) {
	need(t)
	ctx := context.Background()
	opsRules(t, nil)
	k := opsNewsKey(t)
	d, u := newsEditor(t, false)
	cc := newsCountry()

	for _, c := range []struct {
		name  string
		mod   func(*app.OpsNewsIn)
		field string
	}{
		{"no editor", func(in *app.OpsNewsIn) { in.Editor = "nobody-" + wordOf("", 6) }, "editor"},
		{"no section", func(in *app.OpsNewsIn) { in.Section = "nowhere" }, "section"},
		{"a report of no source", func(in *app.OpsNewsIn) { in.Sources = nil }, "sources"},
		{"a cover from nowhere", func(in *app.OpsNewsIn) { in.Cover.CreditKind = "" }, "cover.credit_kind"},
		{"a picture from nowhere", func(in *app.OpsNewsIn) {
			in.Body = append(in.Body, app.NewsBlock{T: "img", URL: in.Cover.URL})
		}, "body[4].credit"},
		{"a link with a text", func(in *app.OpsNewsIn) { in.Kind, in.LinkURL = "link", "https://example.com/a" }, "body"},
		{"a licensed copy of no licence", func(in *app.OpsNewsIn) { in.Kind = "repost" }, "license_id"},
	} {
		in := opsNewsDraft(t, k, d, u.Username, cc, "接口草稿")
		c.mod(&in)
		_, err := testApp.OpsCreateNews(ctx, k, in)
		if f := errDetailsOf(t, err, "VALIDATION"); f["field"] != c.field {
			t.Fatalf("%s: field %v, want %s", c.name, f["field"], c.field)
		}
	}

	in := opsNewsDraft(t, k, d, u.Username, cc, "移民局延长年度报到")
	in.AI = true
	in.Facts = []string{"三月一日"}
	n, err := testApp.OpsCreateNews(ctx, k, in)
	noErr(t, err)
	if n.Status != "draft" || n.Editor != u.Username || n.Taken || !n.AI || !slices.Contains(n.Missing, "checks") || n.Existing {
		t.Fatalf("draft %+v", n)
	}
	again, err := testApp.OpsCreateNews(ctx, k, in)
	noErr(t, err)
	if again.ID != n.ID || !again.Existing {
		t.Fatalf("the same ref: %+v", again)
	}
	// the editor's: in their list, their menu, the article says whose
	list, err := testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "ops_me"})
	noErr(t, err)
	if len(list.Items) == 0 || list.Items[0].ID != n.ID || list.Items[0].Ops != k.Name || list.Counts["ops_me"] < 1 {
		t.Fatalf("待我复核 · 来自接口 %+v", list)
	}
	info, err := testApp.NewsDeskInfoOf(ctx, d)
	noErr(t, err)
	if info.Ops < 1 || info.Mentions < 1 {
		t.Fatalf("the editor's menu %+v", info)
	}
	art, err := testApp.NewsDeskArticleOf(ctx, d, n.ID)
	noErr(t, err)
	if art.Ops == nil || art.Ops.Key != k.Name || art.Ops.Taken || !art.UsedAI || len(art.Facts) != 1 || art.Facts[0].OK || len(art.Checks) != 0 {
		t.Fatalf("the editor's page %+v %+v", art.Ops, art)
	}
	// another key sees nothing of it
	other := opsNewsKey(t)
	_, err = testApp.OpsNewsOf(ctx, other, n.ID)
	ypCodeIs(t, err, "NEWS_NOT_FOUND")

	// the key changes it while it is its own
	in.Title = "移民局把年度报到延到三月"
	n2, err := testApp.OpsSaveNews(ctx, k, n.ID, in)
	noErr(t, err)
	if n2.Title != in.Title || n2.Rev <= n.Rev || n2.Taken {
		t.Fatalf("changed %+v", n2)
	}
	in.Rev = n.Rev
	_, err = testApp.OpsSaveNews(ctx, k, n.ID, in)
	ypCodeIs(t, err, "NEWS_CHANGED")
	in.Rev = 0
	// the editor saves it: theirs now
	mine := newsReport(t, d, "local", cc, "移民局把年度报到延到三月")
	mine.Cover, mine.Rev, mine.UsedAI = art.Cover, n2.Rev, true
	mine.Checks["ai"] = true
	_, err = testApp.SaveNews(ctx, d, n.ID, mine)
	noErr(t, err)
	_, err = testApp.OpsSaveNews(ctx, k, n.ID, in)
	ypCodeIs(t, err, "NEWS_TAKEN")
	got, err := testApp.OpsNewsOf(ctx, k, n.ID)
	noErr(t, err)
	if !got.Taken || got.Status != "draft" {
		t.Fatalf("taken %+v", got)
	}
	// the editor puts it out: the key never did
	_, err = testApp.PublishNews(ctx, d, n.ID)
	noErr(t, err)
	_, err = testApp.OpsSaveNews(ctx, k, n.ID, in)
	ypCodeIs(t, err, "NEWS_PUBLISHED")

	// a 修改稿: what is out stays until the editor puts it out
	up := app.OpsNewsUpdateIn{OpsNewsWords: in.OpsNewsWords, FactChanged: true}
	up.Title = mine.Title
	up.Body = mine.Body
	up.Dek = "年度报到截止日改到三月十五日"
	_, err = testApp.OpsUpdateNews(ctx, k, n.ID, up)
	if f := errDetailsOf(t, err, "VALIDATION"); f["field"] != "correction" {
		t.Fatalf("no correction: %+v", f)
	}
	same := up
	same.Dek, same.Correction = mine.Dek, "没改"
	same.Cover, same.Sources, same.Impact, same.LinkURL = mine.Cover, mine.Sources, mine.Impact, ""
	_, err = testApp.OpsUpdateNews(ctx, k, n.ID, same)
	ypCodeIs(t, err, "NO_CHANGE")
	up.Correction = "截止日是三月十五日，不是三月一日"
	up.Cover, up.Sources, up.Impact = mine.Cover, mine.Sources, mine.Impact
	u2, err := testApp.OpsUpdateNews(ctx, k, n.ID, up)
	noErr(t, err)
	if u2.Status != "published" || !u2.Pending || !u2.PendingOps || u2.Link == "" {
		t.Fatalf("修改稿 %+v", u2)
	}
	art, err = testApp.NewsDeskArticleOf(ctx, d, n.ID)
	noErr(t, err)
	if art.Dek == up.Dek || art.Pending == nil || art.Pending.Dek != up.Dek || art.Pending.OpsKey != k.ID || !art.Pending.FactChanged ||
		art.Pending.Correction != up.Correction || art.Ops.PendingKey != k.Name || art.Pending.By != k.Name {
		t.Fatalf("what is out %q, the 修改稿 %+v %+v", art.Dek, art.Pending, art.Ops)
	}
	list, err = testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "ops_me"})
	noErr(t, err)
	if !slices.ContainsFunc(list.Items, func(x app.NewsDeskRow) bool { return x.ID == n.ID && x.OpsPending }) {
		t.Fatalf("the 修改稿 waits for the editor: %+v", list.Items)
	}
	// the editor ticks its boxes (the key's mark stays) and puts it out
	fix := mine
	fix.Dek, fix.Rev = up.Dek, art.Rev
	_, err = testApp.SaveNews(ctx, d, n.ID, fix)
	noErr(t, err)
	art, err = testApp.NewsDeskArticleOf(ctx, d, n.ID)
	noErr(t, err)
	if art.Pending == nil || art.Pending.OpsKey != k.ID {
		t.Fatalf("the key's 修改稿, the editor's boxes: %+v", art.Pending)
	}
	st, err := testApp.UpdateNews(ctx, d, n.ID, app.NewsUpdateIn{FactChanged: true, Correction: up.Correction, Rev: art.Rev})
	noErr(t, err)
	art, err = testApp.NewsDeskArticleOf(ctx, d, n.ID)
	noErr(t, err)
	if st != "published" || art.Dek != up.Dek || art.Pending != nil || len(art.Corrections) != 1 {
		t.Fatalf("更新 %s: %q %+v %+v", st, art.Dek, art.Pending, art.Corrections)
	}
	list, err = testApp.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "ops_me"})
	noErr(t, err)
	if slices.ContainsFunc(list.Items, func(x app.NewsDeskRow) bool { return x.ID == n.ID }) {
		t.Fatalf("nothing waits now: %+v", list.Items)
	}
	// an editor's own 修改稿 is theirs to finish
	own := fix
	own.Dek, own.Rev = "移民局：年度报到三月十五日截止", art.Rev
	_, err = testApp.SaveNews(ctx, d, n.ID, own)
	noErr(t, err)
	up.Dek = "又一个说法"
	_, err = testApp.OpsUpdateNews(ctx, k, n.ID, up)
	ypCodeIs(t, err, "PENDING_EXISTS")

	notes, err := testApp.NewsNotes(ctx, d, n.ID)
	noErr(t, err)
	kinds := []string{}
	for _, x := range notes {
		if strings.HasPrefix(x.Kind, "ops_") {
			kinds = append(kinds, x.Kind)
			if x.Body != k.Name {
				t.Fatalf("note %+v", x)
			}
		}
	}
	if !slices.Equal(kinds, []string{"ops_create", "ops_edit", "ops_update"}) {
		t.Fatalf("notes %v", kinds)
	}

	// a lead written up once
	freshLeads(t)
	src := newsSource(t, testApp, platformDesk(t), uniq("来源"), "", cc)
	leads, err := testApp.OpsPushNewsLeads(ctx, k, []app.OpsNewsLeadIn{{SourceID: src, Title: "台风明天登陆 " + wordOf("t", 6),
		URL: "https://pagasa.example/" + wordOf("u", 8)}})
	noErr(t, err)
	li := opsNewsDraft(t, k, d, u.Username, cc, "台风明天登陆")
	li.LeadID = leads[0].LeadID
	ln, err := testApp.OpsCreateNews(ctx, k, li)
	noErr(t, err)
	lead, err := testApp.NewsInbox(ctx, app.NewsInboxFilter{Status: "written"})
	noErr(t, err)
	if l := leadIn(t, lead, li.LeadID); l.ArticleID != ln.ID || ln.LeadID != li.LeadID {
		t.Fatalf("lead %+v, news %+v", l, ln)
	}
	li.Ref = uniq("news")
	_, err = testApp.OpsCreateNews(ctx, k, li)
	ypCodeIs(t, err, "LEAD_WRITTEN")

	// so many a day
	opsRules(t, func(r *app.OpsRules) { r.NewsDraftDay = 0 })
	_, err = testApp.OpsCreateNews(ctx, k, opsNewsDraft(t, k, d, u.Username, cc, "再来一篇"))
	if f := errDetailsOf(t, err, "OPS_LIMIT"); f["limit"] != "news_draft_day" {
		t.Fatalf("limit %+v", f)
	}
	opsRules(t, nil)
	mineList, _, err := testApp.OpsNewsList(ctx, k, "", 0, 0)
	noErr(t, err)
	if len(mineList) != 2 || mineList[0].ID != ln.ID || mineList[1].ID != n.ID {
		t.Fatalf("the key's news %+v", mineList)
	}
}

// The accounts comment under the news as under posts (YY27–YY30): one of
// its own and three of all accounts under a news, answers only to one who
// answered it, a day's comments under posts and news together; the data
// page counts the readers' comments only (YY16).
func TestOpsNewsComments(t *testing.T) {
	need(t)
	ctx := context.Background()
	opsRules(t, nil)
	k := opsNewsKey(t)
	s, plaza := opsPlace(t)
	ed, _ := newsEditor(t, true)
	cc := newsCountry()
	id, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", cc, "运营号评论新闻"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	noErr(t, err)
	accts := []*app.OpsAccount{}
	for range 4 {
		accts = append(accts, opsAccount(t, k, plaza, app.OpsAccountIn{}))
	}
	say := func(i int, reply int64) (*app.SavedComment, error) {
		return testApp.OpsNewsComment(ctx, k, app.OpsNewsCommentIn{NewsID: id,
			OpsCommentIn: app.OpsCommentIn{AccountID: accts[i].ID, Body: "补充一点：可以在网上预约 " + wordOf("c", 6), Lang: "zh", ReplyTo: reply}})
	}
	c0, err := say(0, 0)
	noErr(t, err)
	_, err = say(0, 0)
	ypCodeIs(t, err, "OPS_ONE_HERE")
	_, err = say(1, 0)
	noErr(t, err)
	_, err = say(2, 0)
	noErr(t, err)
	_, err = say(3, 0)
	ypCodeIs(t, err, "OPS_ENOUGH_HERE")

	// a reader's comment: an account answers it only once it answered the account
	reader := eater(t, s)
	rc, err := testApp.AddNewsComment(ctx, reader, id, app.CommentIn{Body: "请问周六开门吗 " + word("q"), Lang: "zh"})
	noErr(t, err)
	_, err = say(3, rc.ID)
	ypCodeIs(t, err, "OPS_REPLY_RULE")
	ans, err := testApp.AddNewsComment(ctx, reader, id, app.CommentIn{Body: "谢谢 " + word("a"), Lang: "zh", ReplyTo: c0.ID})
	noErr(t, err)
	_, err = say(0, ans.ID)
	noErr(t, err)

	page, err := testApp.OpsNewsComments(ctx, k, id, accts[0].ID, 0, "zh")
	noErr(t, err)
	tagged := 0
	for _, c := range page.Items {
		if c.Author.Ops != nil {
			tagged++
		}
	}
	if tagged != 3 {
		t.Fatalf("the accounts' comments carry their tag: %+v", page.Items)
	}
	stats, err := testApp.NewsStats(ctx, ed, app.NewsStatsQuery{Days: 7})
	noErr(t, err)
	for _, x := range stats.Articles {
		if x.ID == id && x.Comments != 2 {
			t.Fatalf("the data page counts %d comments, the readers wrote 2", x.Comments)
		}
	}

	// a day's comments, under posts and the news together
	opsRules(t, func(r *app.OpsRules) { r.CommentDay = 2 })
	id2, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", cc, "运营号评论新闻二"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id2)
	noErr(t, err)
	_, err = testApp.OpsNewsComment(ctx, k, app.OpsNewsCommentIn{NewsID: id2,
		OpsCommentIn: app.OpsCommentIn{AccountID: accts[0].ID, Body: "又一条 " + wordOf("d", 6), Lang: "zh"}})
	if f := errDetailsOf(t, err, "OPS_LIMIT"); f["limit"] != "account_day" {
		t.Fatalf("limit %+v", f)
	}
	opsRules(t, nil)

	// taken back by the key; another key's accounts are not its
	other, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"comment"}, AccountIDs: []int64{accts[1].ID}})
	ypCodeIs(t, testApp.OpsDeleteNewsComment(ctx, other, c0.ID), "COMMENT_NOT_FOUND")
	noErr(t, testApp.OpsDeleteNewsComment(ctx, k, c0.ID))
}
