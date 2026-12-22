package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 河马新闻, the second batch (docs/NEWS_DESIGN.md §13): the sources' feeds
// read into the inbox, the same event as one lead, the model's tags; a lead
// written up, made a link, ignored or merged; licensed copies and their
// licences' end; topics and the lists of a place; complaints; "查看翻译" and
// Traditional Chinese; the AI's first draft.

// newsFeedServer is a site with feeds: an RSS that answers 304 to its
// ETag, an Atom, a path robots.txt keeps us out of, a feed too large and a
// redirect to another site. Its titles carry token, so that the events of
// other tests never look alike (three times: the token is most of a title's pairs of letters).
type newsFeedServer struct {
	*httptest.Server
	token string
	hits  atomic.Int32 // the RSS asked
	same  atomic.Int32 // ... and answered 304
}

func newNewsFeedServer(t *testing.T) *newsFeedServer {
	t.Helper()
	s := &newsFeedServer{token: uniq("tk")}
	now := time.Now().UTC()
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "User-agent: *\nDisallow: /private\n")
	})
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			s.same.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Local</title>
<item><title>Typhoon %[1]s Kristine reaches %[1]s Manila, classes %[1]s suspended</title><link>/a1</link>
  <description>&lt;p&gt;Schools &lt;b&gt;closed&lt;/b&gt; today&lt;/p&gt;&lt;script&gt;alert(1)&lt;/script&gt; &amp;lt;img src=x onerror=alert(2)&amp;gt;</description>
  <pubDate>%[2]s</pubDate></item>
<item><title>Immigration %[1]s annual report %[1]s deadline is %[1]s March 1</title><link>/a2</link><description>Foreigners must report by March 1.</description>
  <pubDate>%[2]s</pubDate></item>
<item><title>An old story %[1]s %[1]s</title><link>/old</link><pubDate>%[3]s</pubDate></item>
</channel></rss>`, s.token, now.Format(time.RFC1123Z), now.AddDate(0, 0, -10).Format(time.RFC1123Z))
	})
	mux.HandleFunc("/atom.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Other</title>
<entry><title>Typhoon %[1]s Kristine reaches %[1]s Manila; classes %[1]s suspended</title><link href="/b1"/><summary>Classes are off in Metro Manila.</summary>
  <published>%[2]s</published></entry>
<entry><title>Night market %[1]s opens %[1]s in Makati %[1]s this weekend</title><link rel="alternate" href="/b2"/><published>%[2]s</published></entry>
</feed>`, s.token, now.Format(time.RFC3339))
	})
	mux.HandleFunc("/private/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		t.Error("read a path robots.txt keeps us out of")
	})
	mux.HandleFunc("/big.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, `<rss version="2.0"><channel>`)
		pad := strings.Repeat("x", 1<<20)
		for i := 0; i < 3; i++ {
			fmt.Fprintf(w, "<item><title>big %d</title><description>%s</description></item>", i, pad)
		}
		fmt.Fprint(w, `</channel></rss>`)
	})
	s.Server = httptest.NewServer(mux)
	// to another site: localhost is not 127.0.0.1
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)+"/feed.xml", http.StatusFound)
	})
	t.Cleanup(s.Close)
	return s
}

func newsSource(t *testing.T, a *app.App, d app.NewsDesk, name, rss, cc string) int64 {
	t.Helper()
	id, err := a.SaveNewsSource(context.Background(), d, 0, app.NewsSourceRow{Name: name, URL: "https://example.com/" + name, RSS: rss, Kind: "local",
		Country: cc, Lang: "en", Use: "link", Trust: "normal", EveryMin: 15})
	noErr(t, err)
	return id
}

// freshLeads leaves the leads of other tests (and earlier runs) out of
// this test's events: they are older than the two days a lead takes in
// news of the same event, and read by the model already.
func freshLeads(t *testing.T) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE news_leads SET first_at = first_at - interval '3 days', ai_at = coalesce(ai_at, now())
		WHERE first_at > now() - interval '3 days' OR ai_at IS NULL`)
	noErr(t, err)
}

func leadOf(t *testing.T, a *app.App, url string) int64 {
	t.Helper()
	var id int64
	noErr(t, a.DB.QueryRow(context.Background(), `SELECT coalesce(lead_id, 0) FROM news_feed_items WHERE url=$1`, url).Scan(&id))
	return id
}

func leadIn(t *testing.T, page *app.NewsInboxPage, id int64) *app.NewsLead {
	t.Helper()
	for i := range page.Items {
		if page.Items[i].ID == id {
			return &page.Items[i]
		}
	}
	t.Fatalf("lead %d not in the inbox: %+v", id, page.Items)
	return nil
}

// Reading the feeds (§6.4, §10): what is new is kept once, each in the lead
// of its event (the same typhoon from two sources is one lead); the text is
// stripped of its markup; items of more than a week are left; robots.txt,
// the size and the site are kept to, and a source failing for a day turns
// red; an unchanged feed answers 304 to its ETag. The model (a stand-in
// here) puts the leads in Chinese with a section and a weight.
func TestNewsFeedFetch(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIModel, r.AIWriteModel = "stub", "stub" })
	a := app.New(testApp.DB, "test-secret")
	a.NewsFetchLocal = true
	freshLeads(t)
	srv := newNewsFeedServer(t)
	cc := newsCountry()
	d, _ := newsEditor(t, true)

	rss := newsSource(t, a, d, "rss-"+srv.token, srv.URL+"/feed.xml", cc)
	atom := newsSource(t, a, d, "atom-"+srv.token, srv.URL+"/atom.xml", cc)
	private := newsSource(t, a, d, "private-"+srv.token, srv.URL+"/private/feed.xml", cc)
	big := newsSource(t, a, d, "big-"+srv.token, srv.URL+"/big.xml", cc)
	hop := newsSource(t, a, d, "hop-"+srv.token, srv.URL+"/hop", cc)

	n, msg, err := a.FetchNewsSourceNow(ctx, d, rss)
	noErr(t, err)
	if n != 2 || msg != "" {
		t.Fatalf("rss: %d new, %q (the week-old item is left)", n, msg)
	}
	if n, _, err := a.FetchNewsSourceNow(ctx, d, rss); err != nil || n != 0 {
		t.Fatalf("read again: %d new, %v", n, err)
	}
	n, msg, err = a.FetchNewsSourceNow(ctx, d, atom)
	noErr(t, err)
	if n != 2 || msg != "" {
		t.Fatalf("atom: %d new, %q", n, msg)
	}
	typhoon, deadline, market := leadOf(t, a, srv.URL+"/a1"), leadOf(t, a, srv.URL+"/a2"), leadOf(t, a, srv.URL+"/b2")
	if typhoon == 0 || leadOf(t, a, srv.URL+"/b1") != typhoon || deadline == typhoon || market == typhoon || market == deadline {
		t.Fatalf("leads: typhoon %d (b1 %d), deadline %d, market %d", typhoon, leadOf(t, a, srv.URL+"/b1"), deadline, market)
	}
	var summary string
	noErr(t, a.DB.QueryRow(ctx, `SELECT summary FROM news_feed_items WHERE url=$1`, srv.URL+"/a1").Scan(&summary))
	if summary != "Schools closed today" || strings.ContainsAny(summary, "<>") || strings.Contains(summary, "alert") {
		t.Fatalf("summary %q", summary)
	}

	// kept out: robots.txt, 2 MB, another site; failing for a day turns red
	for _, x := range []struct {
		id   int64
		want string
	}{{private, "robots.txt"}, {big, "2 MB"}, {hop, "another site"}} {
		n, msg, err := a.FetchNewsSourceNow(ctx, d, x.id)
		noErr(t, err)
		if n != 0 || !strings.Contains(msg, x.want) {
			t.Fatalf("source %d: %d new, %q, want %q", x.id, n, msg, x.want)
		}
	}
	var fails int
	var status string
	var next time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT fails, status, next_fetch_at FROM news_sources WHERE id=$1`, big).Scan(&fails, &status, &next))
	if fails != 1 || status != "ok" || !next.After(time.Now().Add(10*time.Minute)) {
		t.Fatalf("after a failure: fails %d, %s, next %v", fails, status, next)
	}
	_, err = a.DB.Exec(ctx, `UPDATE news_sources SET error_since = now() - interval '25 hours' WHERE id=$1`, big)
	noErr(t, err)
	_, _, err = a.FetchNewsSourceNow(ctx, d, big)
	noErr(t, err)
	rows, err := a.NewsSources(ctx, srv.token)
	noErr(t, err)
	var bigRow, rssRow *app.NewsSourceRow
	for i := range rows {
		switch rows[i].ID {
		case big:
			bigRow = &rows[i]
		case rss:
			rssRow = &rows[i]
		}
	}
	if bigRow == nil || bigRow.Status != "error" || bigRow.ErrorSince == nil || !strings.Contains(bigRow.Error, "2 MB") {
		t.Fatalf("a day of failures: %+v", bigRow)
	}
	if rssRow == nil || rssRow.Leads7 != 2 || rssRow.FetchedAt == nil || rssRow.Error != "" {
		t.Fatalf("the RSS source: %+v", rssRow)
	}

	// the model's tags: the typhoon is urgent, in a section
	page, err := a.NewsInbox(ctx, app.NewsInboxFilter{Q: srv.token})
	noErr(t, err)
	if page.Total != 3 || !page.AI || page.Items[0].ID != typhoon {
		t.Fatalf("inbox: %d, ai %v, first %d", page.Total, page.AI, page.Items[0].ID)
	}
	ty := leadIn(t, page, typhoon)
	if ty.Weight != "urgent" || !ty.Read || ty.SectionID == 0 || len(ty.Items) != 2 || ty.Country != cc {
		t.Fatalf("typhoon lead %+v", ty)
	}
	if dl := leadIn(t, page, deadline); dl.Weight != "normal" || len(dl.Items) != 1 || dl.Items[0].Source != "rss-"+srv.token {
		t.Fatalf("deadline lead %+v", dl)
	}
	info, err := a.NewsDeskInfoOf(ctx, d)
	noErr(t, err)
	if info.Urgent < 1 || info.Inbox < 3 {
		t.Fatalf("desk counts: inbox %d, urgent %d", info.Inbox, info.Urgent)
	}

	// the worker's turn: the feed has not changed, and says so
	_, err = a.DB.Exec(ctx, `UPDATE news_sources SET next_fetch_at = CASE WHEN id = $1 THEN NULL ELSE now() + interval '1 day' END WHERE rss <> ''`, rss)
	noErr(t, err)
	before := srv.hits.Load()
	n, err = a.NewsFetch(ctx)
	noErr(t, err)
	if n != 0 || srv.hits.Load() != before+1 || srv.same.Load() != 1 {
		t.Fatalf("worker: %d new, %d asked, %d unchanged", n, srv.hits.Load()-before, srv.same.Load())
	}

	// a lead nobody took up in two days, with no new report, folds away;
	// taken back, it stays
	_, err = a.DB.Exec(ctx, `UPDATE news_leads SET updated_at = now() - interval '3 days' WHERE id = ANY($1)`, []int64{market, deadline})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE news_feed_items SET fetched_at = now() - interval '3 days' WHERE lead_id=$1`, market)
	noErr(t, err)
	_, err = a.NewsFetch(ctx)
	noErr(t, err)
	page, err = a.NewsInbox(ctx, app.NewsInboxFilter{Status: "all", Q: srv.token})
	noErr(t, err)
	if m, dl := leadIn(t, page, market), leadIn(t, page, deadline); m.Status != "ignored" || dl.Status != "new" {
		t.Fatalf("after two days: market %s, deadline (a report this week) %s", m.Status, dl.Status)
	}
	noErr(t, a.SetNewsLead(ctx, d, market, "reopen", 0))
	_, err = a.NewsFetch(ctx)
	noErr(t, err)
	page, err = a.NewsInbox(ctx, app.NewsInboxFilter{Status: "all", Q: srv.token})
	noErr(t, err)
	if m := leadIn(t, page, market); m.Status != "new" {
		t.Fatalf("taken back: %s", m.Status)
	}
}

// The inbox's ways (§6.4): "写成新闻" starts a draft with the lead's sources
// and what they said (asked again, the same draft); "设成外链" sends a link
// out at once, with no comments and no page of its own to list; a lead is
// ignored, taken back and put into another.
func TestNewsInboxWays(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIModel, r.AIWriteModel = "stub", "stub" })
	a := seoApp(t)
	a.NewsFetchLocal = true
	freshLeads(t)
	srv := newNewsFeedServer(t)
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	plain, _ := newsEditor(t, false)
	for _, p := range []string{"/feed.xml", "/atom.xml"} {
		_, _, err := a.FetchNewsSourceNow(ctx, d, newsSource(t, a, d, uniq("src"), srv.URL+p, cc))
		noErr(t, err)
	}
	typhoon, deadline, market := leadOf(t, a, srv.URL+"/a1"), leadOf(t, a, srv.URL+"/a2"), leadOf(t, a, srv.URL+"/b2")

	// 写成新闻
	id, err := a.WriteNewsLead(ctx, plain, deadline)
	noErr(t, err)
	again, err := a.WriteNewsLead(ctx, plain, deadline)
	noErr(t, err)
	if again != id {
		t.Fatalf("written twice: %d, %d", id, again)
	}
	art, err := a.NewsDeskArticleOf(ctx, plain, id)
	noErr(t, err)
	if art.Status != "draft" || art.Kind != "report" || len(art.Sources) != 1 || art.Sources[0].URL != srv.URL+"/a2" || art.Sources[0].SourceID == 0 ||
		!strings.Contains(art.Refs, "Foreigners must report by March 1.") || art.Country != cc {
		t.Fatalf("draft from a lead: %+v", art)
	}

	// 设成外链: out at once, no comments
	var b1 int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM news_feed_items WHERE url=$1`, srv.URL+"/b1").Scan(&b1))
	link, status, err := a.LinkNewsLead(ctx, d, typhoon, app.NewsLinkIn{ItemID: b1, Title: "台风逼近马尼拉，学校停课", Dek: "马尼拉今天全市停课，外出注意安全。",
		SectionID: newsSectionID(t, "local"), Scope: "country", Country: cc})
	noErr(t, err)
	if status != "published" {
		t.Fatalf("link: %s", status)
	}
	if _, _, err := a.LinkNewsLead(ctx, d, typhoon, app.NewsLinkIn{Title: "再来一次", Dek: "一句话"}); codeOf(err) != "LEAD_HANDLED" {
		t.Fatalf("linked twice: %v", err)
	}
	v, err := a.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, link)
	noErr(t, err)
	if v.Kind != "link" || v.LinkURL != srv.URL+"/b1" || v.Comment.Mode != "off" || len(v.Body) != 0 {
		t.Fatalf("link %+v", v)
	}
	home, err := a.NewsHome(ctx, app.NewsViewer{Lang: "zh", Country: cc}, app.NewsQuery{Section: "local"})
	noErr(t, err)
	found := false
	for _, c := range home.Items {
		if c.ID == link {
			found = c.Kind == "link" && c.Link == srv.URL+"/b1" && c.Source != ""
		}
	}
	if !found {
		t.Fatalf("the link in the channel: %+v", home.Items)
	}
	h, err := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/news/%d", link), "zh")
	noErr(t, err)
	if h.Robots == "" || !strings.Contains(h.Body, srv.URL+"/b1") {
		t.Fatalf("a link's page is not listed and leads to the original: %q\n%s", h.Robots, h.Body)
	}
	if doc := sitemapDoc(t, a, "/sitemap-news.xml"); strings.Contains(doc, fmt.Sprintf("/news/%d<", link)) {
		t.Fatal("a link in the news sitemap")
	}

	// 忽略, 放回, 合并
	noErr(t, a.SetNewsLead(ctx, plain, market, "ignore", 0))
	wantCode(t, a.SetNewsLead(ctx, plain, market, "ignore", 0), "NEWS_STATE")
	noErr(t, a.SetNewsLead(ctx, plain, market, "reopen", 0))
	wantCode(t, a.SetNewsLead(ctx, plain, typhoon, "merge", market), "NEWS_STATE")
	noErr(t, a.SetNewsLead(ctx, plain, market, "merge", deadline))
	if leadOf(t, a, srv.URL+"/b2") != deadline {
		t.Fatal("the merged lead's item is not in the other")
	}
	page, err := a.NewsInbox(ctx, app.NewsInboxFilter{Status: "all", Q: srv.token})
	noErr(t, err)
	if page.Total != 2 {
		t.Fatalf("merged leads are not listed: %d", page.Total)
	}
	if _, err := a.WriteNewsLead(ctx, plain, market); codeOf(err) != "LEAD_MERGED" {
		t.Fatalf("a merged lead written: %v", err)
	}
}

// Licensed copies (§4.1, §4.2): a copy needs a licence of the whole text in
// force, names its source, and is read but not listed unless the licence
// says so; a licence ending is shown 14 days ahead; ended, its copies go
// down by themselves (410) and the reports citing the source stay.
func TestNewsRepostLicense(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	plain, _ := newsEditor(t, false)
	src, err := a.SaveNewsSource(ctx, d, 0, app.NewsSourceRow{Name: uniq("商报"), URL: "https://shangbao.example/", Kind: "chinese", Country: cc, Lang: "zh",
		Use: "licensed", Trust: "major", EveryMin: 15})
	noErr(t, err)
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	if _, err := a.SaveNewsLicense(ctx, plain, 0, app.NewsLicenseIn{SourceID: src, StartsOn: day(-10)}); codeOf(err) != "NEWS_REVIEWER_ONLY" {
		t.Fatalf("a licence by an editor who may not review: %v", err)
	}
	full, err := a.SaveNewsLicense(ctx, d, 0, app.NewsLicenseIn{SourceID: src, Scope: "full", StartsOn: day(-10), EndsOn: day(5),
		Contact: "授权方 王编辑 +63 917 000 0000"})
	noErr(t, err)
	summary, err := a.SaveNewsLicense(ctx, d, 0, app.NewsLicenseIn{SourceID: src, Scope: "summary", StartsOn: day(-10)})
	noErr(t, err)
	lics, err := a.NewsLicenses(ctx, d, src)
	noErr(t, err)
	if len(lics) != 2 || !slices.ContainsFunc(lics, func(l app.NewsLicense) bool { return l.ID == full && l.Usable && l.Ending && !l.Ended }) {
		t.Fatalf("licences %+v", lics)
	}
	// an editor who may not review picks a licence without who to ask (R23)
	seen, err := a.NewsLicenses(ctx, plain, src)
	noErr(t, err)
	if !slices.ContainsFunc(lics, func(l app.NewsLicense) bool { return l.Contact != "" }) ||
		slices.ContainsFunc(seen, func(l app.NewsLicense) bool { return l.Contact != "" || l.Note != "" }) || len(seen) != 2 {
		t.Fatalf("the contact to an editor: %+v", seen)
	}
	info, err := a.NewsDeskInfoOf(ctx, d)
	noErr(t, err)
	if info.Ending < 1 {
		t.Fatal("a licence ending in 5 days is not counted")
	}

	body := []app.NewsBlock{{T: "p", X: "华人社团昨天在马尼拉举行中秋晚会，现场有舞狮、猜灯谜和月饼品尝，约三百人参加。主办方说明年还会继续举办。"}}
	copyOf := func(lic int64) app.NewsIn {
		return app.NewsIn{Kind: "repost", Title: "华社中秋晚会三百人同乐", Body: body, SectionID: newsSectionID(t, "local"), Scope: "country", Country: cc,
			LicenseID: lic, Sources: []app.NewsSourceRef{{SourceID: src, URL: "https://shangbao.example/2026/mid-autumn"}},
			Checks: map[string]bool{"sources": true, "no_names": true}}
	}
	// no licence, a licence of summaries only: not ready
	for _, lic := range []int64{0, summary} {
		id, err := a.SaveNews(ctx, d, 0, copyOf(lic))
		noErr(t, err)
		_, err = a.PublishNews(ctx, d, id)
		if miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string); !slices.Contains(miss, "license") {
			t.Fatalf("licence %d: missing %v", lic, miss)
		}
	}
	id, err := a.SaveNews(ctx, d, 0, copyOf(full))
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)
	v, err := a.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, id)
	noErr(t, err)
	if v.Repost == nil || v.Repost.SourceID != src || v.Repost.URL != "https://shangbao.example/2026/mid-autumn" || len(v.Sources) != 1 {
		t.Fatalf("copy %+v, sources %+v", v.Repost, v.Sources)
	}
	h, err := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/news/%d", id), "zh")
	noErr(t, err)
	if h.Robots == "" || !strings.Contains(h.Body, "授权转载") || !strings.Contains(h.Body, "https://shangbao.example/2026/mid-autumn") {
		t.Fatalf("a copy's page: robots %q\n%s", h.Robots, h.Body)
	}
	// a report citing the source stays when the licence ends
	rep := newsReport(t, d, "local", cc, "华社中秋晚会报道")
	rep.Sources = []app.NewsSourceRef{{SourceID: src, Name: "商报", URL: "https://shangbao.example/2026/mid-autumn"}}
	report, err := a.SaveNews(ctx, d, 0, rep)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, report)
	noErr(t, err)

	// the licence ended yesterday: the copy goes down by itself
	_, err = a.SaveNewsLicense(ctx, d, full, app.NewsLicenseIn{SourceID: src, Scope: "full", StartsOn: day(-10), EndsOn: day(-1)})
	noErr(t, err)
	n, err := a.NewsSweep(ctx)
	noErr(t, err)
	if n < 1 {
		t.Fatalf("sweep: %d", n)
	}
	_, err = a.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, id)
	wantCode(t, err, "NEWS_GONE")
	var reason string
	noErr(t, a.DB.QueryRow(ctx, `SELECT removed_reason FROM news_articles WHERE id=$1`, id).Scan(&reason))
	if reason != "授权到期" {
		t.Fatalf("taken down for %q", reason)
	}
	if _, err := a.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, report); err != nil {
		t.Fatalf("the report went too: %v", err)
	}
	if lics, _ := a.NewsLicenses(ctx, d, src); !slices.ContainsFunc(lics, func(l app.NewsLicense) bool { return l.ID == full && l.Ended && !l.Usable }) {
		t.Fatalf("the ended licence: %+v", lics)
	}

	// a licence that lets us be listed first
	indexed, err := a.SaveNewsLicense(ctx, d, 0, app.NewsLicenseIn{SourceID: src, Scope: "full", StartsOn: day(0), MayIndex: true})
	noErr(t, err)
	in := copyOf(indexed)
	in.Body = append(in.Body, app.NewsBlock{T: "p", X: "晚会由当地多个华人社团联合主办，现场还为社区里的老人准备了礼物，并邀请了附近学校的学生表演节目。"})
	listed, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, listed)
	noErr(t, err)
	h, err = a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/news/%d", listed), "zh")
	noErr(t, err)
	if h.Robots != "" {
		t.Fatalf("a copy the licence lets be listed: %q", h.Robots)
	}
}

// Topics and the lists of a place (§6.6, §7.1): a topic strings stories
// together and shows in the channel; a country's, a section's and a topic's
// lists have their pages for search engines (a topic from three stories),
// in Simplified and Traditional Chinese, and are in the sitemap.
func TestNewsTopicsAndLists(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	plain, _ := newsEditor(t, false)
	slug := uniq("annual")
	if _, err := a.SaveNewsTopic(ctx, plain, 0, app.NewsTopic{Slug: slug, Name: "年度报告", Active: true}); codeOf(err) != "NEWS_REVIEWER_ONLY" {
		t.Fatalf("a topic by an editor who may not review: %v", err)
	}
	topic, err := a.SaveNewsTopic(ctx, d, 0, app.NewsTopic{Slug: slug, Name: "年度报告怎么办", Names: map[string]string{"en": "Annual report"},
		Intro: "外国人年度报告的时间、地点和材料。", Active: true})
	noErr(t, err)
	if _, err := a.SaveNewsTopic(ctx, d, 0, app.NewsTopic{Slug: slug, Name: "重复", Active: true}); codeOf(err) != "TOPIC_SLUG_TAKEN" {
		t.Fatalf("the same address: %v", err)
	}
	thin := uniq("thin")
	thinID, err := a.SaveNewsTopic(ctx, d, 0, app.NewsTopic{Slug: thin, Name: "只有一篇", Active: true})
	noErr(t, err)

	var ids []int64
	for i, title := range []string{"年度报告三月一日截止", "年度报告可以网上预约", "年度报告要带的材料"} {
		in := newsReport(t, plain, "local", cc, title)
		in.TopicID = topic
		if i == 0 {
			in.TopicID = topic
		}
		id, err := a.SaveNews(ctx, plain, 0, in)
		noErr(t, err)
		_, err = a.PublishNews(ctx, plain, id)
		noErr(t, err)
		ids = append(ids, id)
	}
	one := newsReport(t, plain, "local", cc, "只有一篇的专题")
	one.TopicID = thinID
	oneID, err := a.SaveNews(ctx, plain, 0, one)
	noErr(t, err)
	_, err = a.PublishNews(ctx, plain, oneID)
	noErr(t, err)

	l, err := a.NewsList(ctx, "zh", app.NewsListQuery{Topic: slug})
	noErr(t, err)
	if l.Kind != "topic" || l.Topic == nil || l.Topic.Articles != 3 || len(l.Items) != 3 || l.Items[0].ID != ids[2] {
		t.Fatalf("topic list %+v", l)
	}
	if l, err := a.NewsList(ctx, "en", app.NewsListQuery{Topic: slug}); err != nil || l.Topic.Name != "Annual report" {
		t.Fatalf("in English: %+v, %v", l, err)
	}
	home, err := a.NewsHome(ctx, app.NewsViewer{Lang: "zh", Country: cc}, app.NewsQuery{})
	noErr(t, err)
	if !slices.ContainsFunc(home.Topics, func(x app.NewsTopicRef) bool { return x.Slug == slug && x.Articles == 3 }) {
		t.Fatalf("topics in the channel: %+v", home.Topics)
	}
	v, err := a.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, ids[0])
	noErr(t, err)
	if v.Topic == nil || v.Topic.Slug != slug || len(v.Related) < 2 || !slices.Contains(ids, v.Related[0].ID) {
		t.Fatalf("a news in a topic: %+v, related %v", v.Topic, newsIDs(v.Related))
	}

	// (the country may be another test's too: ours are among its news)
	low := strings.ToLower(cc)
	ours := append(slices.Clone(ids), oneID)
	has := func(l *app.NewsListPage) bool {
		got := newsIDs(l.Items)
		return !slices.ContainsFunc(ours, func(id int64) bool { return !slices.Contains(got, id) })
	}
	if l, err := a.NewsList(ctx, "zh", app.NewsListQuery{Place: low}); err != nil || l.Kind != "country" || !has(l) || l.Total < 4 {
		t.Fatalf("the country's list: %+v, %v", l, err)
	}
	if l, err := a.NewsList(ctx, "zh", app.NewsListQuery{Place: low, Sub: "local"}); err != nil || l.Kind != "section" || !has(l) {
		t.Fatalf("the section's list: %+v, %v", l, err)
	}
	if l, err := a.NewsList(ctx, "zh", app.NewsListQuery{Place: "china"}); err != nil || l.Kind != "global" || l.Section.Code != "china" {
		t.Fatalf("China: %+v, %v", l, err)
	}
	for _, q := range []app.NewsListQuery{{Place: low, Sub: "no-such"}, {Place: "china", Sub: "x"}, {Topic: "no-such-topic"}, {Place: "x1"}} {
		if _, err := a.NewsList(ctx, "zh", q); err == nil {
			t.Fatalf("%+v: a list", q)
		}
	}

	// the pages for search engines
	h, err := a.PageHead(ctx, "https://order.test", "order.test", "/news/topic/"+slug, "zh")
	noErr(t, err)
	if h.Status != http.StatusOK || h.Robots != "" || h.Canonical != "https://order.test/zh/news/topic/"+slug || !strings.Contains(h.Body, "年度报告可以网上预约") ||
		!strings.Contains(h.Tags(), `"CollectionPage"`) || !strings.Contains(h.Tags(), `"BreadcrumbList"`) {
		t.Fatalf("topic page %+v\n%s", h, h.Tags())
	}
	h, err = a.PageHead(ctx, "https://order.test", "order.test", "/zh-Hant/news/topic/"+slug, "zh-Hant")
	noErr(t, err)
	if h.Canonical != "https://order.test/zh-Hant/news/topic/"+slug || !strings.Contains(h.Body, "年度報告") ||
		!slices.ContainsFunc(h.Alternates, func(x app.PageAlt) bool { return x.Lang == "x-default" }) {
		t.Fatalf("in Traditional Chinese %+v\n%s", h, h.Body)
	}
	if h, err := a.PageHead(ctx, "https://order.test", "order.test", "/news/topic/"+thin, "zh"); err != nil || h.Robots == "" {
		t.Fatalf("a topic of one story is listed: %+v, %v", h, err)
	}
	if h, err := a.PageHead(ctx, "https://order.test", "order.test", "/news/"+low, "zh"); err != nil || h.Status != http.StatusOK || h.Robots != "" {
		t.Fatalf("the country's page %+v, %v", h, err)
	}
	if h, err := a.PageHead(ctx, "https://order.test", "order.test", "/news/"+low+"/no-such", "zh"); err != nil || h.Status != http.StatusNotFound {
		t.Fatalf("no such list: %+v, %v", h, err)
	}
	doc := sitemapDoc(t, a, "/sitemap-news-pages.xml")
	for _, want := range []string{"/zh/news/topic/" + slug + "<", "/zh-Hant/news/topic/" + slug + "<", "/zh/news/" + low + "<", "/zh/news/" + low + "/local<"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("the sitemap lacks %s", want)
		}
	}
	if strings.Contains(doc, "/news/topic/"+thin+"<") {
		t.Fatal("a topic of one story in the sitemap")
	}
}

// Complaints (§4.6, §6.9): anyone sends one with an email; a robot filling
// the hidden field is told all went well and nothing is kept; five an hour
// from one address; two working days, then late; corrected, the news says
// so at its end; a copyright complaint upheld takes the news down and counts
// on its source.
func TestNewsComplaints(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	plain, _ := newsEditor(t, false)
	src := newsSource(t, testApp, d, uniq("src"), "", cc)
	publish := func(title string) int64 {
		in := newsReport(t, plain, "local", cc, title)
		in.Sources = append(in.Sources, app.NewsSourceRef{SourceID: src, Name: "来源", URL: "https://example.com/x"})
		id, err := testApp.SaveNews(ctx, plain, 0, in)
		noErr(t, err)
		_, err = testApp.PublishNews(ctx, plain, id)
		noErr(t, err)
		return id
	}
	news := publish("投诉测试新闻")
	n := seq.Add(1)
	ip := fmt.Sprintf("198.51.%d.%d", n%250, (n/250+time.Now().UnixNano())%250)
	in := app.NewsComplaintIn{Reason: "false", Body: "第二段的日期写错了，应该是三月一日。", Email: "reader@example.com"}

	for _, bad := range []app.NewsComplaintIn{{Reason: "spam", Body: "x", Email: "a@example.com"}, {Reason: "false", Body: "", Email: "a@example.com"},
		{Reason: "false", Body: "x", Email: "not an email"}} {
		_, err := testApp.AddNewsComplaint(ctx, news, 0, ip, bad)
		wantCode(t, err, "VALIDATION")
	}
	robot := in
	robot.Website = "https://spam.example"
	if id, err := testApp.AddNewsComplaint(ctx, news, 0, ip, robot); err != nil || id != 0 {
		t.Fatalf("a robot: %d, %v", id, err)
	}
	first, err := testApp.AddNewsComplaint(ctx, news, 0, ip, in)
	noErr(t, err)
	for i := 0; i < 4; i++ {
		_, err := testApp.AddNewsComplaint(ctx, news, 0, ip, in)
		noErr(t, err)
	}
	_, err = testApp.AddNewsComplaint(ctx, news, 0, ip, in)
	wantCode(t, err, "COMPLAINT_LIMIT")

	// the readers' emails are for the editors who may review (R23)
	_, _, err = testApp.NewsComplaints(ctx, plain, "open", 1)
	wantCode(t, err, "NEWS_REVIEWER_ONLY")
	list, _, err := testApp.NewsComplaints(ctx, d, "open", 1)
	noErr(t, err)
	if !slices.ContainsFunc(list, func(c app.NewsComplaint) bool { return c.ID == first && !c.Overdue && c.Email == "reader@example.com" }) {
		t.Fatalf("open complaints %+v", list)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE news_complaints SET created_at = now() - interval '6 days' WHERE id=$1`, first)
	noErr(t, err)
	info, err := testApp.NewsDeskInfoOf(ctx, d)
	noErr(t, err)
	if info.Complain < 5 || info.Late < 1 {
		t.Fatalf("desk counts: %d open, %d late", info.Complain, info.Late)
	}

	act := app.NewsComplaintAction{Action: "correct", Result: "已核实，日期已更正。", Correction: "第二段日期由三月二日更正为三月一日。"}
	wantCode(t, testApp.HandleNewsComplaint(ctx, plain, first, act), "NEWS_REVIEWER_ONLY")
	noErr(t, testApp.HandleNewsComplaint(ctx, d, first, act))
	wantCode(t, testApp.HandleNewsComplaint(ctx, d, first, act), "COMPLAINT_DONE")
	v, err := testApp.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, news)
	noErr(t, err)
	if len(v.Corrections) != 1 || v.Corrections[0].Note != act.Correction {
		t.Fatalf("corrected: %+v", v.Corrections)
	}

	// copyright upheld: down, and counted on the source
	other := publish("版权投诉测试新闻")
	cp, err := testApp.AddNewsComplaint(ctx, other, 0, "203.0.113."+fmt.Sprint(n%250), app.NewsComplaintIn{Reason: "copyright",
		Body: "整篇照搬了我们的报道。", Email: "rights@example.com"})
	noErr(t, err)
	noErr(t, testApp.HandleNewsComplaint(ctx, d, cp, app.NewsComplaintAction{Action: "remove", Result: "已下架。"}))
	_, err = testApp.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: cc}, other)
	wantCode(t, err, "NEWS_GONE")
	var count int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT complaints FROM news_sources WHERE id=$1`, src).Scan(&count))
	if count != 1 {
		t.Fatalf("the source's complaints: %d", count)
	}
}

// "查看翻译" and Traditional Chinese (§5.8): a reader of another language is
// offered a translation, asked for once and kept; a reader of Traditional
// Chinese reads the news turned, on its own address listed beside the
// Simplified one, and not offered a translation.
func TestNewsTranslateAndHant(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	tr := &markTranslator{}
	a.Translator = tr
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, "移民局年度报告开始办理")
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)

	v, err := a.NewsDetail(ctx, app.NewsViewer{Lang: "en", Country: cc}, id)
	noErr(t, err)
	if !v.CanTranslate || v.Title != in.Title {
		t.Fatalf("an English reader: offered %v, %q", v.CanTranslate, v.Title)
	}
	got, err := a.TranslateNews(ctx, id, "en")
	noErr(t, err)
	if got.Title != "en:"+in.Title || got.Dek != "en:"+in.Dek || len(got.Body) != len(in.Body) || got.Body[0].X != "en:"+in.Body[0].X ||
		got.Body[2].Items[0] != "en:"+in.Body[2].Items[0] || got.Impact[0] != "en:"+in.Impact[0] {
		t.Fatalf("translation %+v", got)
	}
	if again, err := a.TranslateNews(ctx, id, "en"); err != nil || again.Title != got.Title || tr.calls != 1 {
		t.Fatalf("asked again: %v, %d calls", err, tr.calls)
	}
	if _, err := a.TranslateNews(ctx, id, "zh-Hant"); codeOf(err) != "VALIDATION" {
		t.Fatalf("translated into its own reading: %v", err)
	}
	a.Translator = nil
	if v, _ := a.NewsDetail(ctx, app.NewsViewer{Lang: "th", Country: cc}, id); v.CanTranslate {
		t.Fatal("offered without a translator")
	}

	v, err = a.NewsDetail(ctx, app.NewsViewer{Lang: "zh-Hant", Country: cc}, id)
	noErr(t, err)
	if !v.Hant || v.CanTranslate || !strings.Contains(v.Title, "報告") || !strings.Contains(v.Body[0].X, "菲律賓") {
		t.Fatalf("in Traditional Chinese: hant %v, offered %v, %q", v.Hant, v.CanTranslate, v.Title)
	}
	h, err := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/zh-Hant/news/%d", id), "zh-Hant")
	noErr(t, err)
	langs := []string{}
	for _, x := range h.Alternates {
		langs = append(langs, x.Lang)
	}
	if h.Robots != "" || h.Canonical != fmt.Sprintf("https://order.test/zh-Hant/news/%d", id) || !strings.Contains(h.Body, "年度報告") ||
		!slices.Equal(langs, []string{"zh-Hans", "zh-Hant", "x-default"}) {
		t.Fatalf("the Traditional page: %q %q %v\n%s", h.Robots, h.Canonical, langs, h.Body)
	}
	if h, _ := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/en/news/%d", id), "en"); h.Robots == "" {
		t.Fatal("the English page of a Chinese news is listed")
	}
	if doc := sitemapDoc(t, a, "/sitemap-news.xml"); !strings.Contains(doc, fmt.Sprintf("/zh-Hant/news/%d<", id)) {
		t.Fatal("the Traditional page is not in the news sitemap")
	}
}

// "AI 初稿" and the facts to check (§6.3): a draft from the notes, three
// titles to pick from; without a model, none; a news with a fact not
// ticked does not go out.
func TestNewsDraftAndFacts(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	refs := "Bureau of Immigration: all registered foreign nationals must report in person within the first 60 days of the year."
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "" })
	_, err := testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Refs: refs})
	wantCode(t, err, "AI_OFF")
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "stub" })
	_, err = testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Refs: "太短"})
	wantCode(t, err, "VALIDATION")
	dr, err := testApp.DraftNews(ctx, d, app.NewsDraftIn{Kind: "report", Refs: refs})
	noErr(t, err)
	if len(dr.Titles) != 3 || dr.Dek == "" || len(dr.Body) == 0 || len(dr.Impact) < 2 || len(dr.Facts) == 0 || dr.Facts[0].OK {
		t.Fatalf("draft %+v", dr)
	}

	in := newsReport(t, d, "local", cc, dr.Titles[0])
	in.Body, in.Impact, in.UsedAI, in.Refs = dr.Body, dr.Impact, true, refs
	in.Checks["ai"] = true
	in.Facts = dr.Facts
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, d, id)
	if miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string); !slices.Contains(miss, "facts") {
		t.Fatalf("missing %v", miss)
	}
	for i := range in.Facts {
		in.Facts[i].OK = true
	}
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	// the stand-in's 本周 and 年度报告 are not in the notes (English) nor the
	// source's name and title (菲律宾移民局：Annual Report 2027): ticked, they
	// are still red until another ground is written (docs/NEWS_DESK_DESIGN.md §6.2)
	_, err = testApp.PublishNews(ctx, d, id)
	if miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string); !slices.Equal(miss, []string{"nosrc"}) {
		t.Fatalf("missing %v", miss)
	}
	for i := range in.Facts {
		if in.Facts[i].X != "移民局" {
			in.Facts[i].How, in.Facts[i].Basis = "other", "移民局官网通知原文"
		}
	}
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, d, id)
	noErr(t, err)
	art, err := testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if !art.UsedAI || len(art.Facts) != len(dr.Facts) || !art.Facts[0].OK {
		t.Fatalf("kept: used AI %v, facts %+v", art.UsedAI, art.Facts)
	}
}
