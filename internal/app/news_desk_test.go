package app_test

import (
	"context"
	"testing"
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
