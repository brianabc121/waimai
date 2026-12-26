package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 收藏 (docs/PLAZA_RECO_DESIGN.md Q14): a customer keeps a post they can
// read, once; the post says how many keep it, and only the keeper sees
// their list. A post that is gone since can still be let go.
func TestPostSaves(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50
		r.LikesPerMinute = 4
	})
	_, s, writer := heatCity(t)
	post, err := customerPost(t, writer, s, "收藏测试 "+word("s"))
	noErr(t, err)
	other, err := customerPost(t, writer, s, "第二条 "+word("s"))
	noErr(t, err)
	store := storePost(t, s, "店里的新品 "+word("s"))
	ann, _ := customer(t)
	bob, _ := customer(t)

	n, err := a.SavePost(ctx, ann, post.ID, true)
	noErr(t, err)
	again, err := a.SavePost(ctx, ann, post.ID, true)
	noErr(t, err)
	both, err := a.SavePost(ctx, bob, post.ID, true)
	noErr(t, err)
	if n != 1 || again != 1 || both != 2 {
		t.Fatalf("kept: %d, again %d, by two %d", n, again, both)
	}
	_, err = a.SavePost(ctx, ann, store, true)
	noErr(t, err)
	// the reader sees their own mark, anyone the number
	d, err := a.PostDetail(ctx, app.PostViewer{CustomerID: ann}, post.ID)
	noErr(t, err)
	out, err := a.PostDetail(ctx, app.PostViewer{}, post.ID)
	noErr(t, err)
	un, err := a.PostDetail(ctx, app.PostViewer{CustomerID: ann}, other.ID)
	noErr(t, err)
	if !d.Saved || d.Saves != 2 || out.Saved || out.Saves != 2 || un.Saved || un.Saves != 0 {
		t.Fatalf("as read: %v %d, signed out %v %d, another post %v %d", d.Saved, d.Saves, out.Saved, out.Saves, un.Saved, un.Saves)
	}
	// "我的收藏": the last kept first
	list, err := a.MySaves(ctx, app.PostViewer{CustomerID: ann}, 0)
	noErr(t, err)
	if list.Total != 2 || len(list.Items) != 2 || list.More || list.Items[0].ID != store || list.Items[1].ID != post.ID ||
		list.Items[1].Post == nil || !list.Items[1].Post.Saved || list.Items[1].Post.Body == "" {
		t.Fatalf("the list: %+v", list)
	}
	if l, err := a.MySaves(ctx, app.PostViewer{CustomerID: writer}, 0); err != nil || l.Total != 0 {
		t.Fatalf("the writer kept nothing: %+v %v", l, err)
	}

	// no faster than liking: four a minute here (ann has two)
	_, err = a.SavePost(ctx, ann, other.ID, true)
	noErr(t, err)
	extra, err := customerPost(t, writer, s, "第三条 "+word("s"))
	noErr(t, err)
	_, err = a.SavePost(ctx, ann, extra.ID, true)
	noErr(t, err)
	last, err := customerPost(t, writer, s, "第四条 "+word("s"))
	noErr(t, err)
	_, err = a.SavePost(ctx, ann, last.ID, true)
	wantCode(t, err, "TOO_SOON")

	// let go: once, however often asked
	n, err = a.SavePost(ctx, ann, post.ID, false)
	noErr(t, err)
	again, err = a.SavePost(ctx, ann, post.ID, false)
	noErr(t, err)
	if n != 1 || again != 1 {
		t.Fatalf("let go: %d, again %d", n, again)
	}

	// what cannot be read cannot be kept: no such post, one not out, one of a writer who blocked the reader
	_, err = a.SavePost(ctx, bob, post.ID+100000000, true)
	wantCode(t, err, "POST_NOT_FOUND")
	var handle string
	_, err = a.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, bob).Scan(&handle))
	noErr(t, a.Block(ctx, writer, handle, true))
	_, err = a.SavePost(ctx, bob, other.ID, true)
	wantCode(t, err, "POST_NOT_FOUND")
	// what bob kept before is in his list without the post, and he can let it go
	list, err = a.MySaves(ctx, app.PostViewer{CustomerID: bob}, 0)
	noErr(t, err)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != post.ID || list.Items[0].Post != nil {
		t.Fatalf("blocked since: %+v", list)
	}
	n, err = a.SavePost(ctx, bob, post.ID, false)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("let go of a post he no longer reads: %d", n)
	}
	// a post deleted is gone from the list's posts; letting go of one that is no more says nothing
	noErr(t, a.DeleteMyPost(ctx, writer, other.ID))
	list, err = a.MySaves(ctx, app.PostViewer{CustomerID: ann}, 0)
	noErr(t, err)
	for _, it := range list.Items {
		if it.ID == other.ID && it.Post != nil {
			t.Fatal("a deleted post is shown")
		}
	}
	_, err = a.SavePost(ctx, ann, post.ID+100000000, false)
	noErr(t, err)
	// the writer's own post that is not out is nothing to keep
	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='pending' WHERE id=$1`, extra.ID)
	noErr(t, err)
	_, err = a.SavePost(ctx, writer, extra.ID, true)
	wantCode(t, err, "POST_NOT_FOUND")
}

// A careful read is kept as the other marks are, once a person a day, with
// where the reader was seen from the post (§16.1): in its city, near it,
// elsewhere in the country, abroad.
func TestPostReadsAndScopes(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	post, err := customerPost(t, writer, s, "认真看测试 "+word("s"))
	noErr(t, err)
	home := plazaOf(t, s)
	near, _ := reachCity(t, p, p.cc, 2) // 223 km north: past the circle, within 300 km of it
	far, _ := reachCity(t, p, p.cc, 6)  // 668 km north
	abroad, _ := reachCity(t, p, otherCountry(t, p), 1.5)
	scope := func(who int64, kind string) string {
		t.Helper()
		var sc string
		noErr(t, a.DB.QueryRow(ctx, `SELECT scope FROM post_seen WHERE post_id=$1 AND kind=$2 AND who = 'c:' || $3::bigint`, post.ID, kind, who).Scan(&sc))
		return sc
	}
	for city, want := range map[int64]string{home: "city", near: "near", far: "country", abroad: "world", 0: ""} {
		who, _ := customer(t)
		noErr(t, a.RecordPostEvents(ctx, who, app.PostEventsIn{City: city, Events: []app.PostEvent{
			{ID: post.ID, K: "view", Src: "plaza"}, {ID: post.ID, K: "read", Src: "detail"}, {ID: post.ID, K: "read", Src: "detail"}}}))
		if got := scope(who, "read"); got != want {
			t.Fatalf("read from city %d: %q, want %q", city, got, want)
		}
		if got := scope(who, "view"); got != want {
			t.Fatalf("seen from city %d: %q, want %q", city, got, want)
		}
	}
	// five people saw it; a careful read is no view and no opening of the store's numbers
	var views, opens, reads int
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(sum(views), 0), coalesce(sum(opens), 0) FROM post_stats_daily WHERE post_id=$1`, post.ID).Scan(&views, &opens))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM post_seen WHERE post_id=$1 AND kind='read'`, post.ID).Scan(&reads))
	if views != 5 || opens != 0 || reads != 5 {
		t.Fatalf("views %d opens %d reads %d", views, opens, reads)
	}
	// the writer's own read is not kept
	noErr(t, a.RecordPostEvents(ctx, writer, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: post.ID, K: "read", Src: "detail"}}}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM post_seen WHERE post_id=$1 AND kind='read'`, post.ID).Scan(&reads))
	if reads != 5 {
		t.Fatalf("the writer's own read counted: %d", reads)
	}
}
