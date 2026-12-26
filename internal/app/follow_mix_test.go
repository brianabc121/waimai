package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// "动态 · 推荐" of a city mixes in what the accounts the reader follows wrote
// in the last 72 hours, wherever they are (docs/FOLLOW_DESIGN.md GS39–GS42,
// docs/PLAZA_RECO_DESIGN.md RC59): marked; those from past the city at the
// third and the sixth of any six, so never the first and at most two of
// six; one an account in a batch of ten; not in "附近", under a topic or a
// search, nor for one not signed in; nothing of a group's own; none once the
// platform sets the mix to 0.
func TestFollowMix(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.BrandPostsDay = 0, 0, 100, 100, 100
	})
	groupRules(t, noQuiet)
	// the reader's city, and one of another country
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	q := newPlace(t)
	far := newStore(t, false)
	q.in(t, far, 0)
	for range 2 {
		q.in(t, newStore(t, false), 0.01)
	}
	q.mode(t, "open", "")
	ann, eve, dan := eater(t, s), eater(t, s), eater(t, s)
	bob, cat := eater(t, far), eater(t, far)

	mk := func(who int64, at *store, body string, ago time.Duration) int64 {
		t.Helper()
		post, err := customerPost(t, who, at, body+" "+word("fm"))
		noErr(t, err)
		if post.Status != "published" {
			t.Fatalf("the post went out: %+v", post)
		}
		postAt(t, post.ID, ago)
		return post.ID
	}
	// the city's own: 24 of dan's, one of eve's
	var own []int64
	for i := range 24 {
		own = append(own, mk(dan, s, "本城的动态", time.Duration(i+1)*10*time.Minute))
	}
	eve1 := mk(eve, s, "本城的小伊", 5*time.Hour)
	// far away: two of bob's of the last 72 hours and one older, one of cat's, one of the store's
	bob1 := mk(bob, far, "远方的阿波一", 2*time.Hour)
	bob2 := mk(bob, far, "远方的阿波二", 30*time.Hour)
	bobOld := mk(bob, far, "远方的阿波三天前", 80*time.Hour)
	cat1 := mk(cat, far, "远方的小猫", time.Hour)
	farPost := storePost(t, far, "远方的店 "+word("fm"))
	postAt(t, farPost, 3*time.Hour)
	// a group's own of the far store, ann in the group
	gid, _, code := newGroup(t, far, userByLogin(t, far.ownerName), app.GroupIn{})
	joinGroup(t, ann, code)
	grp, err := groupPost(t, far, "群友先尝 "+word("fm"), app.PostIn{}, gid)
	noErr(t, err)

	// rec reads a batch of a list; cursor says where the next one goes on
	cursor := ""
	rec := func(v app.PostViewer, q app.PlazaQuery) (map[int64]int, []app.FeedPost) {
		t.Helper()
		page, err := a.PlazaFeed(ctx, v, plaza, q)
		noErr(t, err)
		cursor = page.Cursor
		at := map[int64]int{}
		for i, fp := range page.Posts {
			if _, twice := at[fp.ID]; twice {
				t.Fatalf("post %d twice on a page", fp.ID)
			}
			at[fp.ID] = i
		}
		return at, page.Posts
	}
	has := func(at map[int64]int, ids ...int64) int {
		n := 0
		for _, id := range ids {
			if _, ok := at[id]; ok {
				n++
			}
		}
		return n
	}
	me := app.PostViewer{CustomerID: ann}

	// following nobody: the city's own alone
	at, _ := rec(me, app.PlazaQuery{})
	if n := has(at, bob1, bob2, bobOld, cat1, farPost, grp); n != 0 {
		t.Fatalf("following nobody, %d from far away are in the city's 推荐: %v", n, at)
	}

	follow(t, ann, bob)
	_, err = a.FollowStore(ctx, ann, far.slug, "search", true)
	noErr(t, err)
	follow(t, ann, eve)

	at, posts := rec(me, app.PlazaQuery{})
	// the newest of each followed account: bob's of two hours ago, the far
	// store's, and eve's (of the city: mixed in ahead of its place there)
	if has(at, bob1, farPost, eve1) != 3 {
		t.Fatalf("the newest of each of the three followed is in 推荐: %v (bob %d, the store %d, eve %d)", at, bob1, farPost, eve1)
	}
	if n := has(at, bob2, bobOld, cat1, grp); n != 0 {
		t.Fatalf("a second of one account, one of three days ago, one not followed or a group's own is in 推荐: %v (bob2 %d, old %d, cat %d, group %d)",
			at, bob2, bobOld, cat1, grp)
	}
	if len(posts) != 10 {
		t.Fatalf("ten at a time: %d", len(posts))
	}
	for i, fp := range posts {
		// from past the city: in the followed's places alone
		if fp.Mix && fp.Far && i%6 != 2 && i%6 != 5 {
			t.Fatalf("a followed account's post from far away at place %d: neither the third nor the sixth of six", i+1)
		}
	}
	// eve's is of the city: it has its place among the city's own, the
	// second (dan's are newer, and never two of one writer in a row)
	if at[eve1] != 1 {
		t.Fatalf("eve's, of the city, is at place %d; want the second", at[eve1]+1)
	}
	for i := 0; i+6 <= len(posts); i++ {
		mixed, away := 0, 0
		for _, fp := range posts[i : i+6] {
			if fp.Mix {
				mixed++
			}
			if fp.Far {
				away++
			}
		}
		if mixed > 2 || away > 3 {
			t.Fatalf("%d followed and %d from afar of six at %d", mixed, away, i)
		}
	}
	for _, fp := range posts {
		switch fp.ID {
		case bob1, farPost:
			// 150 km off: not where it is from, nor how far (postPlaceKm)
			if !fp.Mix || !fp.Far || !fp.Followed || fp.Hot != "" || fp.Km != nil || fp.City != "" || fp.Area != "" {
				t.Fatalf("one followed from far away says so, and not where it is: %+v", fp)
			}
		case eve1:
			if !fp.Mix || fp.Far || !fp.Followed {
				t.Fatalf("one followed of the city is marked, and not as from afar: %+v", fp)
			}
		default:
			if fp.Mix || fp.Far || fp.Followed {
				t.Fatalf("the city's own of one not followed: %+v", fp)
			}
		}
	}
	// the next ten: more of the city's, and bob's second (one an account a
	// batch); then the rest. Each once
	at2, posts2 := rec(me, app.PlazaQuery{Cursor: cursor})
	for id := range at2 {
		if _, twice := at[id]; twice {
			t.Fatalf("post %d in both batches", id)
		}
	}
	if has(at2, bob2) != 1 || has(at2, bobOld, cat1, grp) != 0 {
		t.Fatalf("the second batch has bob's second and nothing else from afar: %v (bob2 %d)", at2, bob2)
	}
	at3, posts3 := rec(me, app.PlazaQuery{Cursor: cursor})
	for id := range at3 {
		_, first := at[id]
		if _, second := at2[id]; first || second {
			t.Fatalf("post %d in two batches", id)
		}
	}
	if got := len(posts) + len(posts2) + len(posts3); got != len(own)+1+3 {
		t.Fatalf("all three batches: %d posts, want the city's %d and the three followed from afar", got, len(own)+1+3)
	}

	// "附近", a topic, a search and one not signed in: the city's own alone
	for what, q := range map[string]app.PlazaQuery{"附近": {Tab: "new"}, "a topic": {Topic: "show"}, "a search": {Q: "动态"}} {
		if at, _ := rec(me, q); has(at, bob1, bob2, farPost) != 0 {
			t.Fatalf("%s mixes the followed in: %v", what, at)
		}
	}
	if at, _ := rec(app.PostViewer{}, app.PlazaQuery{}); has(at, bob1, bob2, farPost) != 0 {
		t.Fatalf("one not signed in reads what ann follows: %v", at)
	}
	// another reader of the city, following nobody
	if at, _ := rec(app.PostViewer{CustomerID: dan}, app.PlazaQuery{}); has(at, bob1, bob2, farPost) != 0 {
		t.Fatalf("dan, following nobody, reads what ann follows: %v", at)
	}

	// opened from the city's plaza it says why it is there (GS45); opened
	// from elsewhere, or by one who does not follow bob, it does not
	fp, err := a.PostDetailIn(ctx, me, bob1, plaza, nil)
	noErr(t, err)
	if !fp.Mix || !fp.Far || fp.Hot != "" || fp.Km != nil || fp.City != "" || fp.Area != "" {
		t.Fatalf("bob's post opened from ann's city: %+v", fp)
	}
	if fp, err = a.PostDetailIn(ctx, me, bob1, 0, nil); err != nil || fp.Mix || fp.Far {
		t.Fatalf("bob's post opened from no city: %+v, %v", fp, err)
	}
	if fp, err = a.PostDetailIn(ctx, app.PostViewer{CustomerID: dan}, bob1, plaza, nil); err != nil || fp.Mix || fp.Far {
		t.Fatalf("bob's post opened by one who does not follow him: %+v, %v", fp, err)
	}
	if fp, err = a.PostDetailIn(ctx, me, eve1, plaza, nil); err != nil || fp.Mix || fp.Far {
		t.Fatalf("eve's post of the city itself: %+v, %v", fp, err)
	}
	// in "关注" a post far from the city the reader reads does not say where
	// it is (postPlaceKm), one of the city does; read from where bob wrote,
	// it is the other way round
	areas := func(at *app.LatLng) (string, string) {
		t.Helper()
		page, err := a.Following(ctx, me, app.FollowingQuery{At: at})
		noErr(t, err)
		got := map[int64]string{bob1: "-", eve1: "-"}
		for _, fp := range page.Posts {
			if _, ok := got[fp.ID]; ok {
				got[fp.ID] = fp.Area
			}
		}
		return got[bob1], got[eve1]
	}
	if far, near := areas(nil); far != "" || near == "" || near == "-" {
		t.Fatalf("关注 read in ann's city: bob's post far away at %q, eve's of the city at %q", far, near)
	}
	if far, near := areas(&app.LatLng{q.lat, q.lng}); far == "" || far == "-" || near != "" {
		t.Fatalf("关注 read where bob is: his post at %q, eve's now far away at %q", far, near)
	}
	// "TA 的其他动态": the newest three of who wrote it, never the post
	// itself; a store's without what is a group's own; none of one whose
	// page is theirs alone
	others := func(v app.PostViewer, id int64) []int64 {
		t.Helper()
		list, err := a.PostOthers(ctx, v, id)
		noErr(t, err)
		ids := []int64{}
		for _, o := range list {
			ids = append(ids, o.ID)
		}
		return ids
	}
	if got := others(me, bob1); len(got) != 2 || got[0] != bob2 || got[1] != bobOld {
		t.Fatalf("bob's others under his newest: %v, want %d and %d", got, bob2, bobOld)
	}
	if got := others(app.PostViewer{}, own[0]); len(got) != 3 || got[0] != own[1] {
		t.Fatalf("dan's others for one not signed in: %v, want three from %d on", got, own[1])
	}
	if got := others(me, farPost); len(got) != 0 {
		t.Fatalf("the far store wrote nothing else in public (the group's own is %d): %v", grp, got)
	}
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET visibility = 'self' WHERE customer_id=$1`, cat)
	noErr(t, err)
	mk(cat, far, "小猫的第二条", 2*time.Hour)
	if _, err := a.PostOthers(ctx, me, cat1); err == nil {
		// the post itself is not to be read either, once the page is theirs alone
		if got := others(me, cat1); len(got) != 0 {
			t.Fatalf("others of one whose page is theirs alone: %v", got)
		}
	}

	// no longer followed: no longer mixed in
	unfollow(t, ann, bob)
	if at, _ := rec(me, app.PlazaQuery{}); has(at, bob1, bob2) != 0 || has(at, farPost) != 1 {
		t.Fatalf("after unfollowing bob: %v", at)
	}
	// the platform sets the mix to none
	followRules(t, `{"mix": 0}`)
	at, posts = rec(me, app.PlazaQuery{})
	if has(at, farPost) != 0 {
		t.Fatalf("with the mix at 0 the far store is in 推荐: %v", at)
	}
	for _, fp := range posts {
		if fp.Mix {
			t.Fatalf("with the mix at 0 a post is marked mixed in: %+v", fp)
		}
		// eve's is where the city's list has it, and says she is followed
		if fp.ID == eve1 && !fp.Followed {
			t.Fatalf("eve's of the city: %+v", fp)
		}
	}
}
