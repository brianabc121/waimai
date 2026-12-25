package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Code review R12 (main d70f746), batch 7: what the writing page asks of the
// server (F24).

// F24-1: the reviewer chooses when it goes out and how much it weighs, while
// the writer's page still holds the news; the writer's page, open since
// before, does not put the old ones back.
func TestReviewR12B7ReviewerChoosesWhen(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("晚上八点再发"))
	in.Sensitive = []string{"case"}
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	noErr(t, a.SubmitNews(ctx, d, id))
	_, err = a.LockNews(ctx, d, id, false) // the writer's page is open still
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)

	_, err = a.ApproveNewsAs(ctx, lead, id, app.NewsApproveIn{Rev: art.Rev, Weight: "huge"})
	wantCode(t, err, "VALIDATION")
	at := time.Now().Add(5 * time.Hour).Truncate(time.Second)
	st, err := a.ApproveNewsAs(ctx, lead, id, app.NewsApproveIn{Rev: art.Rev, Weight: "important", PublishAt: &at})
	noErr(t, err)
	now, err := a.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	if st != "scheduled" || now.Status != "scheduled" || now.Weight != "important" || now.PublishAt == nil || !now.PublishAt.Equal(at) {
		t.Fatalf("%s %s, weighs %s, at %v (want %v)", st, now.Status, now.Weight, now.PublishAt, at)
	}
	old := in
	old.Rev = art.Rev
	_, err = a.SaveNews(ctx, d, id, old)
	wantCode(t, err, "NEWS_CHANGED")

	// "now" takes off the time its writer had set
	two := newsReport(t, d, "local", cc, uniq("现在就发"))
	two.Sensitive, two.PublishAt = []string{"case"}, &at
	id, err = a.SaveNews(ctx, d, 0, two)
	noErr(t, err)
	noErr(t, a.SubmitNews(ctx, d, id))
	if st, err = a.ApproveNewsAs(ctx, lead, id, app.NewsApproveIn{Weight: "normal"}); err != nil || st != "published" {
		t.Fatalf("now: %s %v", st, err)
	}
}

// F24-9: AI helped with the change of a news out: the change is kept without
// the box ticked, readers of what is out are told nothing of it, and 更新
// asks for the box.
func TestReviewR12B7ChangeWithAIIsKept(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("用AI改短一段"))
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)

	in.Dek = "报到截止日期不变，换了个短说法"
	in.UsedAI = true
	if _, err = a.SaveNews(ctx, d, id, in); err != nil {
		t.Fatalf("the change is not kept: %v", err)
	}
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.UsedAI || art.Pending == nil || !art.Pending.UsedAI || art.Pending.Dek != in.Dek {
		t.Fatalf("out: AI %v; the change: %+v", art.UsedAI, art.Pending)
	}
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{})
	if m := errDetails(t, err, "NEWS_NOT_READY"); len(m["missing"].([]string)) != 1 || m["missing"].([]string)[0] != "checks" {
		t.Fatalf("更新 wants the box: %v", m)
	}
	// a box taken off is no reason either
	in.Checks = map[string]bool{"ai": true, "sources": true}
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{})
	wantCode(t, err, "NEWS_NOT_READY")
	in.Checks = map[string]bool{"ai": true, "sources": true, "no_names": true}
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{})
	noErr(t, err)
	v, err := a.NewsDetail(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, id)
	noErr(t, err)
	if v.Dek != in.Dek || !v.UsedAI {
		t.Fatalf("out now: %q, AI %v", v.Dek, v.UsedAI)
	}
	art, err = a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending != nil || !art.Checks["ai"] || !art.Checks["no_names"] {
		t.Fatalf("after: %+v, boxes %v", art.Pending, art.Checks)
	}
}

// F24-19: the first save of a new story sent again (the answer was lost), by
// then with more words: one story, with the last words. Another key is
// another story.
func TestReviewR12B7NewStoryOnce(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	title, key := uniq("没网时写的"), uniq("key")
	var wg sync.WaitGroup
	ids := make([]int64, 3)
	errs := make([]error, 3)
	for i := range ids {
		in := newsReport(t, d, "local", cc, title)
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], errs[i] = a.SaveNewsKeyed(ctx, d, 0, in, key)
		}()
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] != ids[0] {
			t.Fatalf("three tries: %v %v", ids, errs)
		}
	}
	in := newsReport(t, d, "local", cc, title)
	in.Dek = "又写了一句"
	again, err := a.SaveNewsKeyed(ctx, d, 0, in, key)
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, again)
	noErr(t, err)
	list, err := a.NewsDeskList(ctx, d, app.NewsDeskFilter{Q: title})
	noErr(t, err)
	if again != ids[0] || art.Dek != in.Dek || list.Total != 1 {
		t.Fatalf("%d → %d, says %q, %d stories", ids[0], again, art.Dek, list.Total)
	}
	other, err := a.SaveNewsKeyed(ctx, d, 0, in, uniq("key"))
	noErr(t, err)
	if other == again {
		t.Fatal("another story is another")
	}
}

// F24-35: a copy of a news out with a 修改稿 has the words the desk shows.
func TestReviewR12B7CopyTakesTheChange(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("复制有修改稿的"))
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)
	in.Dek = "修改稿里的导语"
	in.Facts = []app.NewsFact{{X: "修改稿", OK: true}}
	_, err = a.SaveNews(ctx, d, id, in)
	noErr(t, err)
	two, err := a.CopyNews(ctx, d, id)
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, two)
	noErr(t, err)
	if art.Dek != in.Dek || art.Status != "draft" || len(art.Facts) != 1 || art.Facts[0].OK {
		t.Fatalf("the copy says %q, facts %+v", art.Dek, art.Facts)
	}
}
