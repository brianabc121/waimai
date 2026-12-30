package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// recoLast is what the reader's last reading of "推荐" was found by: when,
// and the posts.
func recoLast(t *testing.T, customerID int64) (found int64, ids []int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT (cands->>'f')::bigint, ARRAY(SELECT (c->>'i')::bigint FROM jsonb_array_elements(cands->'c') c ORDER BY 1)
		FROM reco_pools WHERE coalesce(customer_id, 0) = $1 ORDER BY made_at DESC LIMIT 1`, customerID).Scan(&found, &ids))
	return found, ids
}

// "推荐" opened again within ten minutes goes on with what was found: without
// what the reader saw of it, with what went out since and what those they
// began to follow wrote; the same posts otherwise as if it was found anew.
// What the reader or the platform changes by hand ends that, and so do ten
// minutes, other rules and another language (PF14).
func TestRecoOpenedAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	t.Cleanup(app.SetRecoAgainForTest(10 * time.Minute))
	b := newBusyCity(t, 400)
	// all there is is taken: what is found again is then to be the same
	recoRulesAs(t, `{"take":{"city":2000,"good":0}}`)
	v := app.PostViewer{CustomerID: b.bob}
	q := app.PlazaQuery{Tab: "rec", Lang: "zh"}
	open := func(q app.PlazaQuery) []int64 {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, v, b.home, q)
		noErr(t, err)
		ids := []int64{}
		for _, p := range page.Posts {
			ids = append(ids, p.ID)
		}
		return ids
	}
	// back has the reader's last reading be of so long ago
	back := func(by time.Duration) (found int64) {
		t.Helper()
		tamper(t, `UPDATE reco_pools SET made_at = made_at - make_interval(secs => $2), cands = jsonb_set(cands, '{f}', to_jsonb((cands->>'f')::bigint - $2::int))
			WHERE coalesce(customer_id, 0) = $1`, v.CustomerID, int(by.Seconds()))
		found, _ = recoLast(t, v.CustomerID)
		return found
	}
	first := open(q)
	if len(first) != 10 {
		t.Fatalf("the first batch: %v", first)
	}
	_, all := recoLast(t, b.bob)
	was := back(2 * time.Minute)

	// nothing seen, nothing new: the same batch, and nothing was looked for
	if again := open(q); !slices.Equal(again, first) {
		t.Errorf("opened again: %v, want %v", again, first)
	}
	if found, ids := recoLast(t, b.bob); found != was || !slices.Equal(ids, all) {
		t.Errorf("opened again: found at %d with %d posts, want %d with %d", found, len(ids), was, len(all))
	}

	// three seen and one opened are not shown again; what the store wrote
	// since is there, and what carl wrote is the followed's
	// (one's own posts are not counted as seen)
	first = slices.DeleteFunc(first, func(id int64) (mine bool) {
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT customer_id IS NOT DISTINCT FROM $2 FROM posts WHERE id = $1`, id, b.bob).Scan(&mine))
		return mine
	})
	noErr(t, testApp.RecordPostEvents(ctx, b.bob, app.PostEventsIn{City: b.home, Events: []app.PostEvent{{ID: first[0], K: "view", Src: "plaza", Via: "rec:city"},
		{ID: first[1], K: "view", Src: "plaza", Via: "rec:city"}, {ID: first[2], K: "view", Src: "plaza", Via: "rec:city"}, {ID: first[3], K: "open", Src: "plaza", Via: "rec:city"}}}))
	fresh := storePost(t, b.s, "刚发的 "+uniq("e"))
	_, err := testApp.FollowPerson(ctx, b.bob, handleOf(t, b.carl), "post", true)
	noErr(t, err)
	again := open(q)
	for _, id := range first[:4] {
		if slices.Contains(again, id) {
			t.Errorf("post %d was seen, and is shown again: %v", id, again)
		}
	}
	found, ids := recoLast(t, b.bob)
	want := append(slices.DeleteFunc(slices.Clone(all), func(id int64) bool { return slices.Contains(first[:4], id) }), fresh)
	slices.Sort(want)
	if found != was || !slices.Equal(ids, want) {
		t.Errorf("opened again: found at %d with %d posts, want %d with %d; the new one is there: %v", found, len(ids), was, len(want), slices.Contains(ids, fresh))
	}
	follows := func() (n int) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT cands FROM reco_pools WHERE customer_id = $1 ORDER BY made_at DESC LIMIT 1) x,
			jsonb_array_elements(x.cands->'c') c WHERE c->>'s' = 'follow'`, b.bob).Scan(&n))
		return n
	}
	if follows() == 0 {
		t.Error("nothing is marked as of someone followed")
	}
	_, err = testApp.FollowPerson(ctx, b.bob, handleOf(t, b.carl), "post", false)
	noErr(t, err)
	open(q)
	if n := follows(); n != 0 {
		t.Errorf("no longer followed, and %d are marked as of someone followed", n)
	}
	// as it is found anew: the three seen once may be shown once more then
	off := app.SetRecoAgainForTest(0)
	open(q)
	off()
	if _, anew := recoLast(t, b.bob); !slices.Equal(anew, slices.Sorted(slices.Values(append(slices.Clone(ids), first[:3]...)))) {
		t.Errorf("found anew there are %d posts, gone on with %d", len(anew), len(ids))
	}

	// what ends it
	for _, c := range []struct {
		what string
		do   func()
	}{
		{"不感兴趣", func() { noErr(t, testApp.PostFeedback(ctx, b.bob, again[5], "post", 0, true)) }},
		{"不感兴趣 taken back", func() { noErr(t, testApp.PostFeedback(ctx, b.bob, again[5], "post", 0, false)) }},
		{"interests picked", func() { _, err := testApp.RecoPick(ctx, b.bob, nil, "zh"); noErr(t, err) }},
		{"the settings", func() {
			mix := "wide"
			_, err := testApp.SaveRecoMine(ctx, b.bob, app.RecoMineIn{Mix: &mix}, "zh")
			noErr(t, err)
		}},
		{"cleared", func() { _, err := testApp.RecoClear(ctx, b.bob, "zh"); noErr(t, err) }},
		{"someone let back in", func() {
			noErr(t, testApp.Block(ctx, b.bob, handleOf(t, b.ann), true))
			noErr(t, testApp.Block(ctx, b.bob, handleOf(t, b.ann), false))
		}},
		{"the platform's own change", func() { noErr(t, testApp.RecoPoolsOver(ctx)) }},
		{"other rules", func() { recoRulesAs(t, `{"take":{"city":300}}`) }},
		{"ten minutes", func() { back(9 * time.Minute) }},
	} {
		open(q)
		was := back(2 * time.Minute)
		open(q)
		if found, _ := recoLast(t, b.bob); found != was {
			t.Errorf("before %s: found anew", c.what)
		}
		c.do()
		open(q)
		if found, _ := recoLast(t, b.bob); found == was || time.Since(time.Unix(found, 0)) > time.Minute {
			t.Errorf("after %s: not found anew", c.what)
		}
	}
	was = back(2 * time.Minute)
	open(app.PlazaQuery{Tab: "rec", Lang: "en"})
	if found, _ := recoLast(t, b.bob); found == was {
		t.Error("in another language: not found anew")
	}

	// those not signed in share what was found for a minute, and have what
	// went out since; one that came back from being taken down waits
	testApp.KeepPlaza(true)
	defer testApp.KeepPlaza(false)
	v = app.PostViewer{}
	guest := open(q)
	old := storePost(t, b.s, "放回来的 "+uniq("e"))
	newer := storePost(t, b.s, "又一条 "+uniq("e"))
	// (a store has so many a day in the plaza)
	tamper(t, `UPDATE posts SET plaza = 'in', publish_at = CASE WHEN id = $1 THEN now() - interval '3 hours' ELSE publish_at END WHERE id IN ($1, $2)`, old, newer)
	open(q)
	if _, ids := recoLast(t, 0); slices.Contains(ids, old) || !slices.Contains(ids, newer) {
		t.Errorf("not signed in: found anew %v, the new one is there %v", slices.Contains(ids, old), slices.Contains(ids, newer))
	}
	noErr(t, testApp.RecoPoolsOver(ctx))
	if open(q); len(guest) != 10 {
		t.Errorf("not signed in: %v", guest)
	}
	if _, ids := recoLast(t, 0); !slices.Contains(ids, old) || !slices.Contains(ids, newer) {
		t.Error("not signed in: not found anew after the platform's own change")
	}
}
