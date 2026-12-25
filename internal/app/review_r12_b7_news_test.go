package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Code review R12 (main d70f746), batch 7: the desk of the news.

// outWithChange is a news out whose fact changed: its 修改稿 waits for a
// reviewer. It answers the news and what it said.
func outWithChange(t *testing.T, d, lead app.NewsDesk, cc string) (int64, app.NewsIn) {
	t.Helper()
	ctx := context.Background()
	in := newsReport(t, d, "local", cc, uniq("等复核的改动"))
	in.Sensitive = []string{"case"}
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, d, id))
	_, err = testApp.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)
	in.Dek = "外国人年度报到截止日期改到三月十五日"
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	st, err := testApp.UpdateNews(ctx, d, id, app.NewsUpdateIn{FactChanged: true, Correction: "截止日期由三月一日更正为三月十五日"})
	noErr(t, err)
	if st != "review" {
		t.Fatalf("a fact changed: %s", st)
	}
	return id, in
}

// B25…-1, -21: a news taken down while its change waited waits for nobody;
// one out whose change waits is in both lists, and counted in both.
func TestReviewR12B7TakenDownWhileItWaited(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	other, _ := newsEditor(t, true)
	before, err := a.NewsDeskList(ctx, other, app.NewsDeskFilter{Status: "published"})
	noErr(t, err)
	info, err := a.NewsDeskInfoOf(ctx, other)
	noErr(t, err)
	id, in := outWithChange(t, d, lead, cc)
	list, err := a.NewsDeskList(ctx, other, app.NewsDeskFilter{Status: "published"})
	noErr(t, err)
	if list.Total != before.Total+1 || list.Counts["published"] != list.Total || list.Counts["review"] != before.Counts["review"]+1 {
		t.Fatalf("published: %d in the list, %d on its tab; review %d → %d", list.Total, list.Counts["published"], before.Counts["review"], list.Counts["review"])
	}
	noErr(t, a.RemoveNews(ctx, lead, id, "来源撤回了"))
	list, err = a.NewsDeskList(ctx, other, app.NewsDeskFilter{Status: "review", Q: in.Title})
	noErr(t, err)
	mine, err := a.NewsDeskList(ctx, other, app.NewsDeskFilter{View: "review_me", Q: in.Title})
	noErr(t, err)
	now, err := a.NewsDeskInfoOf(ctx, other)
	noErr(t, err)
	if len(list.Items) != 0 || len(mine.Items) != 0 || list.Counts["review"] != before.Counts["review"] || now.Waiting != info.Waiting {
		t.Fatalf("taken down, it waits still: %d, %d, tab %d → %d, badge %d → %d", len(list.Items), len(mine.Items),
			before.Counts["review"], list.Counts["review"], info.Waiting, now.Waiting)
	}
}

// B25…-2, -3: what a reviewer passes is the change they read: neither the
// words it takes the place of are checked, nor one saved since goes out.
func TestReviewR12B7PassesWhatWasRead(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("罚款多少"))
	in.Sensitive = []string{"case"}
	in.Dek = "逾期罚款 18,000 比索"
	in.Refs = "移民局通告：逾期的罚款是 18,000 比索"
	in.Facts = []app.NewsFact{{X: "18,000", OK: true}}
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	noErr(t, a.SubmitNews(ctx, d, id))
	art, err := a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	// its writer saves once more while the reviewer reads
	in.Dek = "逾期罚款 18,000 比索，还没写完的"
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = a.ApproveNews(ctx, lead, id, art.Rev)
	if m := errDetails(t, err, "NEWS_CHANGED"); m["rev"] != art.Rev+1 {
		t.Fatalf("the save it is now: %v", m)
	}
	art, err = a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	_, err = a.ApproveNews(ctx, lead, id, art.Rev)
	noErr(t, err)

	// out: the source says another number now
	in.Dek = "逾期罚款 15,000 比索"
	in.Refs = "移民局更正：逾期的罚款是 15,000 比索"
	in.Facts = []app.NewsFact{{X: "15,000", OK: true}}
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{FactChanged: true, Correction: "罚款由 18,000 更正为 15,000 比索"})
	noErr(t, err)
	art, err = a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	in.Dek = "逾期罚款 15,000 比索，又改了一半"
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = a.ApproveNews(ctx, lead, id, art.Rev)
	wantCode(t, err, "NEWS_CHANGED")
	in.Dek = "逾期罚款 15,000 比索"
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	art, err = a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	if _, err = a.ApproveNews(ctx, lead, id, art.Rev); err != nil {
		t.Fatalf("the wrong number stays out: %v", err)
	}
	v, err := a.NewsDetail(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, id)
	noErr(t, err)
	if v.Dek != in.Dek || len(v.Corrections) != 1 {
		t.Fatalf("out: %q %+v", v.Dek, v.Corrections)
	}
}

// B25…-8: a long reason in Chinese is kept whole.
func TestReviewR12B7LongReasonIsKept(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("退回理由"))
	in.Sensitive = []string{"case"}
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	noErr(t, a.SubmitNews(ctx, d, id))
	why := strings.Repeat("改", 279) + "完"
	noErr(t, a.ReturnNews(ctx, lead, id, why))
	notes, err := a.NewsNotes(ctx, d, id)
	noErr(t, err)
	if last := notes[len(notes)-1]; last.Kind != "return" || last.Body != why {
		t.Fatalf("the reason: %d characters", len([]rune(last.Body)))
	}
	noErr(t, a.SubmitNews(ctx, d, id))
	_, err = a.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)
	in.Title += "（标点）"
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{Note: why})
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if i := slices.IndexFunc(art.Versions, func(v app.NewsVersion) bool { return v.Kind == "update" }); i < 0 || art.Versions[i].Note != why {
		t.Fatalf("the version's note: %+v", art.Versions)
	}
}

// B25…-9: a mark let be stays so: words that end in a space, a long sentence.
func TestReviewR12B7MarkLetBeStaysSo(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("这处不改"))
	in.Body = append(in.Body, app.NewsBlock{T: "p", X: "昨晚停电, 影响三个区。" + strings.Repeat("移民局说可以在网上预约也可以去办公室", 14) + "。"})
	styles := func(in app.NewsIn) (keys []string) {
		c, err := a.CheckNews(ctx, d, in)
		noErr(t, err)
		for _, m := range c.Marks {
			if m.Kind == "style" && (m.Rule == "punct" || m.Rule == "long") {
				keys = append(keys, m.Key)
			}
		}
		return keys
	}
	keys := styles(in)
	if len(keys) != 2 {
		t.Fatalf("a comma and a long sentence: %q", keys)
	}
	in.StyleSkip = keys
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	in.StyleSkip = art.StyleSkip
	for _, k := range styles(in) {
		if !slices.Contains(art.StyleSkip, k) {
			t.Errorf("marked again: %q, let be %q", k, art.StyleSkip)
		}
	}
}

// B25…-10, -11: a copy's facts are to be checked by its writer, and the time
// it holds until is its own; one that ended does not go out.
func TestReviewR12B7CopyStartsAgain(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	other, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("封路"))
	in.Kind, in.Impact, in.Body = "brief", nil, in.Body[:1]
	in.Facts = []app.NewsFact{{X: "三月一日", OK: true, How: "other", Basis: "打电话问过"}}
	soon := time.Now().Add(time.Hour)
	in.ExpiresAt = &soon
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)
	two, err := a.CopyNews(ctx, other, id)
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, other, two)
	noErr(t, err)
	if len(art.Facts) != 1 || art.Facts[0].X != "三月一日" || art.Facts[0].OK || art.Facts[0].By != "" || art.Facts[0].Basis != "" || art.ExpiresAt != nil {
		t.Fatalf("the copy: %+v, holds until %v", art.Facts, art.ExpiresAt)
	}

	// ended already, or before the time it goes out
	past, tomorrow := time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
	in.Title, in.Dek = uniq("昨天的封路"), "昨晚封过"
	in.ExpiresAt = &past
	late, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, late)
	if miss, _ := errDetails(t, err, "NEWS_NOT_READY")["missing"].([]string); !slices.Equal(miss, []string{"expires"}) {
		t.Fatalf("ended already: %v", miss)
	}
	in.ExpiresAt, in.PublishAt = &soon, &tomorrow
	c, err := a.CheckNews(ctx, d, in)
	noErr(t, err)
	if !slices.Contains(c.Missing, "expires") {
		t.Fatalf("over before it goes out: %v", c.Missing)
	}
	in.PublishAt = nil
	_, err = a.SaveNews(ctx, d, late, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, late)
	noErr(t, err)
	// out and over, what it says may still be put right
	_, err = a.DB.Exec(ctx, `UPDATE news_articles SET expires_at = now() - interval '1 minute' WHERE id=$1`, late)
	noErr(t, err)
	in.Title += "（更正）"
	in.ExpiresAt = &past
	_, err = a.SaveNews(ctx, d, late, in)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, late, app.NewsUpdateIn{})
	noErr(t, err)
}

// B25…-12, -13: a version gone back to does not write over a 修改稿 the page
// did not show, and brings back the address its link went to.
func TestReviewR12B7GoneBackTo(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, true)
	in := app.NewsIn{Kind: "link", Lang: "zh", Title: uniq("外链"), Dek: "移民局公布年度报到的时间。", SectionID: newsSectionID(t, "local"),
		Scope: "country", Country: cc, LinkURL: "https://immigration.gov.ph/one", Checks: map[string]bool{"sources": true},
		Sources: []app.NewsSourceRef{{Name: "菲律宾移民局", URL: "https://immigration.gov.ph/one", Use: "ref"}}}
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)
	two := in
	two.LinkURL, two.Title = "https://immigration.gov.ph/two", in.Title+"（新）"
	_, err = a.SaveNews(ctx, d, id, two)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{})
	noErr(t, err)
	page, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	first := page.Versions[len(page.Versions)-1].ID

	// another editor changes it after the page was read
	three := two
	three.Dek = "一个小时的改动"
	_, err = a.SaveNews(ctx, d, id, three)
	noErr(t, err)
	for _, rev := range []int{page.Rev, 0} {
		err = a.RestoreNewsVersion(ctx, d, id, first, rev)
		wantCode(t, err, "NEWS_CHANGED")
	}
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending == nil || art.Pending.Dek != three.Dek {
		t.Fatalf("the 修改稿 is gone: %+v", art.Pending)
	}
	noErr(t, a.RestoreNewsVersion(ctx, d, id, first, art.Rev))
	art, err = a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending == nil || art.Pending.LinkURL != in.LinkURL || art.Pending.Title != in.Title {
		t.Fatalf("the first version again: %+v", art.Pending)
	}
}

// B25…-14: a draft's preview is dated now, not the year 1.
func TestReviewR12B7PreviewIsDatedNow(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	id, err := a.SaveNews(ctx, d, 0, newsReport(t, d, "local", cc, uniq("预览日期")))
	noErr(t, err)
	l, err := a.NewsPreviewLink(ctx, d, id)
	noErr(t, err)
	v, err := a.NewsPreview(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, l.Path[len("/news/preview/"):])
	noErr(t, err)
	if since := time.Since(v.PublishedAt); since < 0 || since > time.Minute {
		t.Fatalf("dated %v", v.PublishedAt)
	}
}

// B25…-18: a save needs one connection: with a pool of one it goes through.
func TestReviewR12B7SaveNeedsOneConnection(t *testing.T) {
	need(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("一个连接"))
	in.Facts = []app.NewsFact{{X: "三月一日", OK: true}}
	a := poolOf(t, "1")
	id, err := a.SaveNews(ctx, d, 0, in)
	if err != nil {
		t.Fatalf("saved with one connection: %v", err)
	}
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if len(art.Facts) != 1 || art.Facts[0].By != deskName(t, d) {
		t.Fatalf("who checked it: %+v", art.Facts)
	}
	// held by its writer: a reviewer sees who, may not save, takes it over
	_, err = a.LockNews(ctx, d, id, false)
	noErr(t, err)
	h, err := a.LockNews(ctx, lead, id, false)
	noErr(t, err)
	if h.Mine || h.By != deskName(t, d) {
		t.Fatalf("held by %+v", h)
	}
	_, err = a.SaveNews(ctx, lead, id, in)
	wantCode(t, err, "NEWS_LOCKED")
	h, err = a.LockNews(ctx, lead, id, true)
	noErr(t, err)
	if !h.Mine {
		t.Fatalf("taken over: %+v", h)
	}
}

// B25…-19: a note that comes while the notes are read stays unread.
func TestReviewR12B7NoteThatCameMeanwhile(t *testing.T) {
	need(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a := testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	id, err := a.SaveNews(ctx, d, 0, newsReport(t, d, "local", cc, uniq("边看边来的备注")))
	noErr(t, err)
	one, err := a.AddNewsNote(ctx, d, id, app.NewsNoteIn{Body: "第一条", Mentions: []int64{lead.UserID}})
	noErr(t, err)
	// the list is read, marking it waits: then comes the second
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `LOCK TABLE news_note_reads IN SHARE MODE`)
	noErr(t, err)
	type answer struct {
		notes []app.NewsNote
		err   error
	}
	got := make(chan answer, 1)
	go func() {
		notes, err := a.NewsNotes(ctx, lead, id)
		got <- answer{notes, err}
	}()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'
			AND query LIKE 'UPDATE news_note_reads%')`).Scan(&waiting))
	}
	var two int64
	noErr(t, tx.QueryRow(ctx, `INSERT INTO news_notes (article_id, by_user, kind, body) VALUES ($1,$2,'note','第二条') RETURNING id`, id, d.UserID).Scan(&two))
	_, err = tx.Exec(ctx, `INSERT INTO news_note_reads (note_id, user_id) VALUES ($1,$2)`, two, lead.UserID)
	noErr(t, err)
	noErr(t, tx.Commit(ctx))
	r := <-got
	noErr(t, r.err)
	if len(r.notes) != 1 || r.notes[0].ID != one {
		t.Fatalf("the notes read: %+v", r.notes)
	}
	info, err := a.NewsDeskInfoOf(ctx, lead)
	noErr(t, err)
	if info.Mentions != 1 {
		t.Fatalf("the second was marked read unseen: %d", info.Mentions)
	}
	notes, err := a.NewsNotes(ctx, lead, id)
	noErr(t, err)
	if len(notes) != 2 || notes[0].Unread || !notes[1].Unread {
		t.Fatalf("then: %+v", notes)
	}
}

// B25…-20: the desk's search reads the text of a news, not the JSON it is
// kept in.
func TestReviewR12B7SearchReadsTheText(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("搜得到"))
	word := uniq("表格里")
	in.Body = append(in.Body, app.NewsBlock{T: "p", X: `他说"周六也开门"，不用请假`},
		app.NewsBlock{T: "table", Head: []string{"地点", "时间"}, Rows: [][]string{{word, "八点"}}})
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	has := func(q string) bool {
		p, err := a.NewsDeskList(ctx, d, app.NewsDeskFilter{View: "mine", Q: q})
		noErr(t, err)
		return slices.ContainsFunc(p.Items, func(r app.NewsDeskRow) bool { return r.ID == id })
	}
	for _, q := range []string{"items", "rows", `"t"`} {
		if has(q) {
			t.Errorf("%q is not in the text", q)
		}
	}
	for _, q := range []string{in.Title, "护照原件", `"周六也开门"`, word, "年度报到"} {
		if !has(q) {
			t.Errorf("%q is in the text", q)
		}
	}
}

// B25…-22: a lead sent out as a link that waits for a reviewer is counted,
// kept and noted as sent.
func TestReviewR12B7LinkSentIsKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIModel, r.AIWriteModel = "stub", "stub" })
	a := seoApp(t)
	a.NewsFetchLocal = true
	freshLeads(t)
	srv := newNewsFeedServer(t)
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	_, _, err := a.FetchNewsSourceNow(ctx, lead, newsSource(t, a, lead, uniq("src"), srv.URL+"/feed.xml", cc))
	noErr(t, err)
	var review int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM news_sections WHERE active AND review ORDER BY id LIMIT 1`).Scan(&review))
	id, st, err := a.LinkNewsLead(ctx, d, leadOf(t, a, srv.URL+"/a2"), app.NewsLinkIn{Title: "年度报到三月一日截止", Dek: "外国人记得去移民局。",
		SectionID: review, Scope: "country", Country: cc})
	noErr(t, err)
	if st != "review" {
		t.Fatalf("its section is reviewed: %s", st)
	}
	noErr(t, a.ReturnNews(ctx, lead, id, "标题写清楚哪一年"))
	noErr(t, a.SubmitNews(ctx, d, id))
	art, err := a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	notes, err := a.NewsNotes(ctx, lead, id)
	noErr(t, err)
	sent := 0
	for _, n := range notes {
		if n.Kind == "submit" {
			sent++
		}
	}
	kept := 0
	for _, v := range art.Versions {
		if v.Kind == "submit" {
			kept++
		}
	}
	if art.Submits != 2 || kept != 2 || sent != 2 {
		t.Fatalf("sent twice: %d times, %d kept, %d noted", art.Submits, kept, sent)
	}
}
