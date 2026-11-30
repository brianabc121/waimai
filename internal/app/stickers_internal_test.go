package app

import (
	"context"
	"slices"
	"testing"
	"time"
)

// StickerLinesForTest is how the assistant reads sticker messages.
func (a *App) StickerLinesForTest(ctx context.Context, bodies []string) map[string]string {
	return a.stickerLines(ctx, bodies)
}

// SyncStickerTrTermsForTest writes the words of the translations down again.
func (a *App) SyncStickerTrTermsForTest(ctx context.Context) error { return a.syncStickerTrTerms(ctx) }

// StickerPoliteForTest says whether a sticker message only says thanks and the like.
func (a *App) StickerPoliteForTest(ctx context.Context, body string) bool {
	return a.stickerPolite(ctx, body)
}

// The hot list (§11.2): pinned first, a new one in every tenth place, the
// short list filled with new ones.
func TestMixHot(t *testing.T) {
	ranked := []int64{}
	for i := int64(1); i <= 30; i++ {
		ranked = append(ranked, i)
	}
	got := mixHot([]int64{100, 101}, ranked, []int64{200, 5, 201}, 25)
	if len(got) != 25 || got[0] != 100 || got[1] != 101 {
		t.Fatalf("pinned first: %v", got)
	}
	// places 10 and 20 (counted from 1) are new ones
	if got[9] != 200 || got[19] != 201 {
		t.Fatalf("new ones: %v", got)
	}
	// 5 is new and ranked by itself: not placed twice
	if n := countOf(got, 5); n != 1 {
		t.Fatalf("5 placed %d times: %v", n, got)
	}
	// a short list: the new ones fill it
	got = mixHot(nil, []int64{1, 2}, []int64{7, 8}, 60)
	if !slices.Equal(got, []int64{1, 2, 7, 8}) {
		t.Fatalf("short: %v", got)
	}
	// a pinned one is never repeated
	got = mixHot([]int64{3}, []int64{3, 4}, []int64{3}, 60)
	if !slices.Equal(got, []int64{3, 4}) {
		t.Fatalf("pinned and ranked: %v", got)
	}
}

func countOf(ids []int64, id int64) int {
	n := 0
	for _, x := range ids {
		if x == id {
			n++
		}
	}
	return n
}

// The membership's state (§8.4): a chain of records without a gap, one that
// begins later, one stopped early.
func TestMembershipSpans(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	if st := stateOfSpans(nil, now); st.Status != "none" || st.Active {
		t.Fatalf("none: %+v", st)
	}
	spans := []memberSpan{
		{"trial", now.Add(-10 * day), now.Add(5 * day)},
		{"paid", now.Add(5 * day), now.Add(35 * day)},
		// a gap: not part of the membership now
		{"paid", now.Add(40 * day), now.Add(70 * day)},
	}
	st := stateOfSpans(spans, now)
	if !st.Active || st.Status != "trial" || !st.EndsAt.Equal(now.Add(35*day)) || st.DaysLeft != 35 || st.Soon {
		t.Fatalf("chain: %+v", st)
	}
	if end := chainEnd(spans, now); !end.Equal(now.Add(35 * day)) {
		t.Fatalf("chain end %v", end)
	}
	// ends within 7 days
	st = stateOfSpans([]memberSpan{{"paid", now.Add(-day), now.Add(36 * time.Hour)}}, now)
	if !st.Soon || st.DaysLeft != 2 || st.Status != "active" {
		t.Fatalf("soon: %+v", st)
	}
	// only one that begins later: not a member
	st = stateOfSpans([]memberSpan{{"paid", now.Add(day), now.Add(30 * day)}}, now)
	if st.Active || st.Status != "none" {
		t.Fatalf("later: %+v", st)
	}
	// ended
	st = stateOfSpans([]memberSpan{{"gift", now.Add(-30 * day), now.Add(-day)}}, now)
	if st.Active || st.Status != "ended" || !st.EndsAt.Equal(now.Add(-day)) {
		t.Fatalf("ended: %+v", st)
	}
}

// Search words (§10.1): kept lower case, half width, without spaces; pinyin
// and initials of the Chinese; traditional characters.
func TestStickerTerms(t *testing.T) {
	if got := stickerNorm(" Ｔｈａｎｋｓ  Boss "); got != "thanksboss" {
		t.Fatalf("norm %q", got)
	}
	full, ini := pinyinOf("谢谢老板")
	if full != "xiexielaoban" || ini != "xxlb" {
		t.Fatalf("pinyin %q %q", full, ini)
	}
	terms := stickerTermsOf("谢谢老板", "", []string{"感谢", "Thanks"}, []string{"🙏"}, []string{"感谢类"})
	want := map[string]string{"谢谢老板": "name", "xiexielaoban": "pinyin", "xxlb": "initials", "謝謝老闆": "hant", "感谢": "tag",
		"thanks": "tag", "🙏": "emoji", "感谢类": "category", "ganxie": "pinyin"}
	have := map[string]string{}
	for _, t := range terms {
		have[t.term] = t.source
	}
	for term, source := range want {
		if have[term] != source {
			t.Fatalf("term %q: want %s, have %q (%v)", term, source, have[term], have)
		}
	}
	if stickerNameOfFile(`C:\图\谢谢老板.gif`) != "谢谢老板" || stickerNameOfFile("a.b.webp") != "a.b" {
		t.Fatal("name of a file")
	}
	if likeness(0xff00ff00ff00ff00, 0xff00ff00ff00ff00) != 100 || likeness(0, ^uint64(0)) != 0 {
		t.Fatal("likeness")
	}
	if w, h := fitSide(720, 360, 360); w != 360 || h != 180 {
		t.Fatalf("fit %d %d", w, h)
	}
}
