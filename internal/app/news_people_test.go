package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 新闻写稿页改版第三批 (docs/NEWS_DESK_DESIGN.md §9–§11).

// One editor at a time (§10.4): the first page to hold a news writes it;
// another reads and is refused a save until it takes over, which the notes
// say; the one before reads then. A page closed lets it go.
func TestNewsLock(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("一次一个人改"))
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)

	e, err := testApp.LockNews(ctx, d, id, false)
	noErr(t, err)
	if !e.Mine {
		t.Fatalf("the first page holds it: %+v", e)
	}
	// kept up by the same editor: still theirs
	if e, err = testApp.LockNews(ctx, d, id, false); err != nil || !e.Mine {
		t.Fatalf("kept: %+v %v", e, err)
	}
	dName := deskName(t, d)
	e, err = testApp.LockNews(ctx, lead, id, false)
	noErr(t, err)
	if e.Mine || e.By != dName || e.At == nil {
		t.Fatalf("the reviewer reads, told who writes: %+v", e)
	}
	art, err := testApp.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	if art.Editing == nil || art.Editing.By != dName {
		t.Fatalf("the page says who writes: %+v", art.Editing)
	}
	mine := in
	mine.Dek = "复核人想改导语"
	_, err = testApp.SaveNews(ctx, lead, id, mine)
	if det := errDetails(t, err, "NEWS_LOCKED"); det["by"] != dName {
		t.Fatalf("the save says who writes: %+v", det)
	}
	// the list shows who writes it to the others
	list, err := testApp.NewsDeskList(ctx, lead, app.NewsDeskFilter{Q: in.Title})
	noErr(t, err)
	if len(list.Items) != 1 || list.Items[0].Editing != dName {
		t.Fatalf("the list: %+v", list.Items)
	}

	// 接手编辑: the reviewer writes, the writer reads
	e, err = testApp.LockNews(ctx, lead, id, true)
	noErr(t, err)
	if !e.Mine {
		t.Fatalf("taken over: %+v", e)
	}
	_, err = testApp.SaveNews(ctx, lead, id, mine)
	noErr(t, err)
	e, err = testApp.LockNews(ctx, d, id, false)
	noErr(t, err)
	if e.Mine || e.By != deskName(t, lead) {
		t.Fatalf("the writer reads now: %+v", e)
	}
	in.Dek = "作者还想改"
	_, err = testApp.SaveNews(ctx, d, id, in)
	wantCode(t, err, "NEWS_LOCKED")
	notes, err := testApp.NewsNotes(ctx, d, id)
	noErr(t, err)
	if len(notes) != 1 || notes[0].Kind != "takeover" || notes[0].Body != dName || notes[0].ByID != lead.UserID {
		t.Fatalf("the notes say who took over: %+v", notes)
	}
	// the reviewer's page closes: the writer may again
	noErr(t, testApp.UnlockNews(ctx, lead, id))
	_, err = testApp.SaveNews(ctx, d, id, in)
	noErr(t, err)
	// gone 90 seconds: free
	noErr(t, testApp.UnlockNews(ctx, d, id))
	_, err = testApp.LockNews(ctx, lead, id, false)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE news_articles SET editing_at = now() - interval '91 seconds' WHERE id=$1`, id)
	noErr(t, err)
	if e, err = testApp.LockNews(ctx, d, id, false); err != nil || !e.Mine {
		t.Fatalf("a page gone 90 seconds lets it go: %+v %v", e, err)
	}
}

// 备注 (§10.1): a note @-s someone on the desk, who sees it in the menu and
// the list until they open the news; sent back, the reason stays in the
// notes, the next reason does not write over it; submitted twice, twice.
func TestNewsNotes(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("备注"))
	in.Sensitive = []string{"case"}
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)

	info, err := testApp.NewsDeskInfoOf(ctx, d)
	noErr(t, err)
	if !slices.ContainsFunc(info.People, func(p app.NewsPerson) bool { return p.ID == lead.UserID }) {
		t.Fatalf("the reviewer is on the desk to @: %+v", info.People)
	}
	before, err := testApp.NewsDeskInfoOf(ctx, lead)
	noErr(t, err)
	_, err = testApp.AddNewsNote(ctx, d, id, app.NewsNoteIn{Body: "第二段的日期帮我看一下", Quote: "截止日期是三月一日", Mentions: []int64{lead.UserID}})
	noErr(t, err)
	_, err = testApp.AddNewsNote(ctx, d, id, app.NewsNoteIn{Body: "  "})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.AddNewsNote(ctx, d, id, app.NewsNoteIn{Body: "@一个顾客", Mentions: []int64{1 << 40}})
	wantCode(t, err, "VALIDATION")
	after, err := testApp.NewsDeskInfoOf(ctx, lead)
	noErr(t, err)
	if after.Mentions != before.Mentions+1 {
		t.Fatalf("the menu's number: %d → %d", before.Mentions, after.Mentions)
	}
	list, err := testApp.NewsDeskList(ctx, lead, app.NewsDeskFilter{Q: in.Title})
	noErr(t, err)
	if len(list.Items) != 1 || !list.Items[0].Mentioned {
		t.Fatalf("the list says @你: %+v", list.Items)
	}
	notes, err := testApp.NewsNotes(ctx, lead, id)
	noErr(t, err)
	if len(notes) != 1 || !notes[0].Unread || notes[0].Quote != "截止日期是三月一日" || len(notes[0].Mentions) != 1 || notes[0].Mentions[0].ID != lead.UserID {
		t.Fatalf("the note: %+v", notes)
	}
	// opened: read
	if after, err = testApp.NewsDeskInfoOf(ctx, lead); err != nil || after.Mentions != before.Mentions {
		t.Fatalf("read: %d %v", after.Mentions, err)
	}

	// submitted, sent back twice: both reasons kept, two submissions
	noErr(t, testApp.SubmitNews(ctx, d, id))
	noErr(t, testApp.ReturnNews(ctx, lead, id, "再找一个来源"))
	noErr(t, testApp.SubmitNews(ctx, d, id))
	noErr(t, testApp.ReturnNews(ctx, lead, id, "标题太长"))
	notes, err = testApp.NewsNotes(ctx, d, id)
	noErr(t, err)
	var kinds []string
	for _, n := range notes {
		kinds = append(kinds, n.Kind+":"+n.Body)
	}
	if !slices.Equal(kinds, []string{"note:第二段的日期帮我看一下", "submit:", "return:再找一个来源", "submit:", "return:标题太长"}) {
		t.Fatalf("the notes: %v", kinds)
	}
	art, err := testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	subs := 0
	for _, v := range art.Versions {
		if v.Kind == "submit" {
			subs++
		}
	}
	if art.Submits != 2 || subs != 2 || art.ReviewNote != "标题太长" {
		t.Fatalf("submitted %d, kept %d, %q", art.Submits, subs, art.ReviewNote)
	}
	// approved: said so
	noErr(t, testApp.SubmitNews(ctx, d, id))
	_, err = testApp.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)
	notes, err = testApp.NewsNotes(ctx, d, id)
	noErr(t, err)
	if last := notes[len(notes)-1]; last.Kind != "approve" || last.ByID != lead.UserID {
		t.Fatalf("approved: %+v", last)
	}
}

// 修改稿 and 更新 (§11): a published news changed waits in its 修改稿, what
// readers see stays; 更新 with a fact changed needs the correction, which
// shows at its end; only the writing changed, none; thrown away, nothing
// changes. A news that is reviewed, with a fact changed, waits for a
// reviewer (never the one who changed it) and stays as it was meanwhile;
// sent back, the 修改稿 is the writer's again.
func TestNewsPending(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("修改稿"))
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, d, id)
	noErr(t, err)
	viewer := app.NewsViewer{Country: cc, Lang: "zh"}

	ch := in
	ch.Impact = []string{"三月一日前去移民局报到", "带护照、ACR I-Card 和一张照片"}
	ch.Weight = "important"
	_, err = testApp.SaveNews(ctx, d, id, ch)
	noErr(t, err)
	v, err := testApp.NewsDetail(ctx, viewer, id)
	noErr(t, err)
	if v.Impact[1] != in.Impact[1] {
		t.Fatalf("readers still see what is out: %v", v.Impact)
	}
	art, err := testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending == nil || art.Pending.Impact[1] != ch.Impact[1] || art.Weight != "important" || art.Pending.By == "" || art.PendingAt == nil {
		t.Fatalf("the 修改稿 holds the words, the setting is out: %+v %s", art.Pending, art.Weight)
	}
	_, err = testApp.UpdateNews(ctx, d, id, app.NewsUpdateIn{FactChanged: true})
	wantCode(t, err, "VALIDATION")
	st, err := testApp.UpdateNews(ctx, d, id, app.NewsUpdateIn{FactChanged: true, Correction: "要带的材料加了一张照片"})
	noErr(t, err)
	v, err = testApp.NewsDetail(ctx, viewer, id)
	noErr(t, err)
	if st != "published" || v.Impact[1] != ch.Impact[1] || len(v.Corrections) != 1 {
		t.Fatalf("updated: %s %v %+v", st, v.Impact, v.Corrections)
	}
	art, err = testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending != nil || len(art.Versions) != 1 || art.Versions[0].Kind != "update" || !art.Versions[0].FactChanged ||
		art.Versions[0].Impact[1] != in.Impact[1] || art.Versions[0].Cover == nil {
		t.Fatalf("the version before: %+v", art.Versions)
	}
	_, err = testApp.UpdateNews(ctx, d, id, app.NewsUpdateIn{})
	wantCode(t, err, "NO_PENDING")

	// only the writing: no correction
	ch.Dek = "外国人年度报到三月一日截止，晚了要罚款"
	_, err = testApp.SaveNews(ctx, d, id, ch)
	noErr(t, err)
	_, err = testApp.UpdateNews(ctx, d, id, app.NewsUpdateIn{Correction: "不该出现", Note: "改了导语的说法"})
	noErr(t, err)
	v, err = testApp.NewsDetail(ctx, viewer, id)
	noErr(t, err)
	if v.Dek != ch.Dek || len(v.Corrections) != 1 {
		t.Fatalf("writing only: %q %+v", v.Dek, v.Corrections)
	}
	// thrown away
	ch.Title = in.Title + "（不要了）"
	_, err = testApp.SaveNews(ctx, d, id, ch)
	noErr(t, err)
	noErr(t, testApp.DiscardNewsPending(ctx, d, id))
	art, err = testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending != nil || art.Title != in.Title {
		t.Fatalf("thrown away: %+v %q", art.Pending, art.Title)
	}
	// back to the words that are out: no 修改稿
	ch.Title = in.Title
	_, err = testApp.SaveNews(ctx, d, id, ch)
	noErr(t, err)
	if art, err = testApp.NewsDeskArticleOf(ctx, d, id); err != nil || art.Pending != nil {
		t.Fatalf("the same as out: %+v %v", art.Pending, err)
	}

	// 恢复成这版: the first version is the 修改稿
	noErr(t, testApp.RestoreNewsVersion(ctx, d, id, art.Versions[len(art.Versions)-1].ID, 0))
	art, err = testApp.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending == nil || art.Pending.Impact[1] != in.Impact[1] || art.Pending.Dek != in.Dek || art.Impact[1] != ch.Impact[1] {
		t.Fatalf("restored as the 修改稿: %+v", art.Pending)
	}
	noErr(t, testApp.DiscardNewsPending(ctx, d, id))

	// a news that is reviewed: a fact changed waits for a reviewer
	rin := newsReport(t, d, "local", cc, uniq("要复核的修改稿"))
	rin.Sensitive = []string{"case"}
	rid, err := testApp.SaveNews(ctx, d, 0, rin)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, d, rid))
	_, err = testApp.ApproveNews(ctx, lead, rid, 0)
	noErr(t, err)
	rch := rin
	rch.Dek = "外国人年度报到截止日期改到三月十五日"
	_, err = testApp.SaveNews(ctx, d, rid, rch)
	noErr(t, err)
	st, err = testApp.UpdateNews(ctx, d, rid, app.NewsUpdateIn{FactChanged: true, Correction: "截止日期由三月一日更正为三月十五日"})
	noErr(t, err)
	v, err = testApp.NewsDetail(ctx, viewer, rid)
	noErr(t, err)
	if st != "review" || v.Dek != rin.Dek {
		t.Fatalf("waits for a reviewer, out as it was: %s %q", st, v.Dek)
	}
	_, err = testApp.UpdateNews(ctx, d, rid, app.NewsUpdateIn{FactChanged: true, Correction: "再来一次"})
	wantCode(t, err, "PENDING_REVIEW")
	lr, err := testApp.NewsDeskList(ctx, lead, app.NewsDeskFilter{View: "review_me", Q: rin.Title})
	noErr(t, err)
	if len(lr.Items) != 1 || !lr.Items[0].PendingReview || lr.Items[0].SubmittedAt == nil || lr.Items[0].Submits != 2 {
		t.Fatalf("the reviewer's list: %+v", lr.Items)
	}
	// sent back: the writer's again, still not out
	noErr(t, testApp.ReturnNews(ctx, lead, rid, "日期要有移民局的通知"))
	art, err = testApp.NewsDeskArticleOf(ctx, d, rid)
	noErr(t, err)
	if art.PendingReview || art.Pending == nil || art.Pending.Correction == "" || art.ReviewNote != "日期要有移民局的通知" || art.Status != "published" {
		t.Fatalf("sent back: %+v", art)
	}
	st, err = testApp.UpdateNews(ctx, d, rid, app.NewsUpdateIn{FactChanged: true, Correction: "截止日期由三月一日更正为三月十五日"})
	noErr(t, err)
	if st != "review" {
		t.Fatalf("again to review: %s", st)
	}
	_, err = testApp.ApproveNews(ctx, d, rid, 0)
	wantCode(t, err, "NEWS_REVIEWER_ONLY")
	_, err = testApp.ApproveNews(ctx, lead, rid, 0)
	noErr(t, err)
	v, err = testApp.NewsDetail(ctx, viewer, rid)
	noErr(t, err)
	if v.Dek != rch.Dek || len(v.Corrections) != 1 || v.Corrections[0].Note != "截止日期由三月一日更正为三月十五日" {
		t.Fatalf("approved, out: %q %+v", v.Dek, v.Corrections)
	}
	// nobody reviews their own change, a reviewer neither
	other, _ := newsEditor(t, true)
	rch.Dek = "外国人年度报到截止日期是三月十五日（周六也办）"
	_, err = testApp.SaveNews(ctx, other, rid, rch)
	noErr(t, err)
	if st, err = testApp.UpdateNews(ctx, other, rid, app.NewsUpdateIn{FactChanged: true, Correction: "加了周六也办"}); err != nil || st != "review" {
		t.Fatalf("a reviewer's own change: %s %v", st, err)
	}
	_, err = testApp.ApproveNews(ctx, other, rid, 0)
	wantCode(t, err, "OWN_NEWS")
	_, err = testApp.ApproveNews(ctx, lead, rid, 0)
	noErr(t, err)
	// only the writing of a reviewed news: out at once
	rch.Title = rin.Title + "（标点）"
	_, err = testApp.SaveNews(ctx, other, rid, rch)
	noErr(t, err)
	if st, err = testApp.UpdateNews(ctx, other, rid, app.NewsUpdateIn{}); err != nil || st != "published" {
		t.Fatalf("writing only: %s %v", st, err)
	}
}

// 预览链接 (§9): 24 hours, the 修改稿 as it will read, marked a preview;
// ended, it says so.
func TestNewsPreviewLink(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("预览链接"))
	id, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	l, err := testApp.NewsPreviewLink(ctx, d, id)
	noErr(t, err)
	token := l.Path[len("/news/preview/"):]
	if len(token) < 20 || l.ExpiresAt.Sub(time.Now()) < 23*time.Hour || l.ExpiresAt.Sub(time.Now()) > 25*time.Hour {
		t.Fatalf("the link: %+v", l)
	}
	// a token in its address: search engines keep out (robots.txt and the header)
	if !app.PrivatePage(l.Path) || !app.PrivatePage("/th"+l.Path) || app.PrivatePage("/news/1") {
		t.Fatalf("the preview page is not private: %s", l.Path)
	}
	viewer := app.NewsViewer{Country: cc, Lang: "zh"}
	v, err := testApp.NewsPreview(ctx, viewer, token)
	noErr(t, err)
	if !v.Preview || v.Title != in.Title {
		t.Fatalf("a draft's preview: %+v", v)
	}
	// a draft is not out
	_, err = testApp.NewsDetail(ctx, viewer, id)
	wantCode(t, err, "NEWS_NOT_FOUND")
	_, err = testApp.PublishNews(ctx, d, id)
	noErr(t, err)
	ch := in
	ch.Title = in.Title + "（修改稿）"
	_, err = testApp.SaveNews(ctx, d, id, ch)
	noErr(t, err)
	if v, err = testApp.NewsPreview(ctx, viewer, token); err != nil || v.Title != ch.Title {
		t.Fatalf("the 修改稿 as it will read: %+v %v", v, err)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE news_preview_links SET expires_at = now() - interval '1 second' WHERE token=$1`, token)
	noErr(t, err)
	_, err = testApp.NewsPreview(ctx, viewer, token)
	wantCode(t, err, "PREVIEW_GONE")
}

// deskName is an editor's name as the desk says it.
func deskName(t *testing.T, d app.NewsDesk) string {
	t.Helper()
	info, err := testApp.NewsDeskInfoOf(context.Background(), d)
	noErr(t, err)
	return info.Editor.Name
}
