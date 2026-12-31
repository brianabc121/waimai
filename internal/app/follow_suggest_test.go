package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Whom to follow (docs/FOLLOW_DESIGN.md §11): who follows the reader first,
// then where they ordered, whose posts they liked, the city's new stores and
// who writes there, each with its reason; five a round; never one followed,
// one said "不感兴趣" to, one who chose not to be suggested or one who wrote
// nothing public. One not signed in gets the city's alone. A search finds
// people and stores by name (GS47).
func TestFollowSuggestAndSearch(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.BrandPostsDay = 0, 0, 100, 100, 100
	})
	p := newPlace(t)
	s, n1, n2 := newStore(t, false), newStore(t, false), newStore(t, false)
	p.in(t, s, 0)
	p.in(t, n1, 0.01)
	p.in(t, n2, 0.01)
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	// the reader ordered at s alone; the others at n1
	ann := eater(t, s)
	bob, cat, dan, eve := eater(t, n1), eater(t, n1), eater(t, n1), eater(t, n1)
	// n2 is no new store
	_, err := a.DB.Exec(ctx, `UPDATE branches SET opened_at = now() - interval '90 days' WHERE id=$1`, n2.branchID)
	noErr(t, err)
	mk := func(who int64, body string) int64 {
		t.Helper()
		post, err := customerPost(t, who, s, body+" "+word("fs"))
		noErr(t, err)
		postAt(t, post.ID, time.Hour)
		return post.ID
	}
	mk(bob, "阿波的动态")
	mk(cat, "小猫的动态")
	evePost := mk(eve, "小伊的动态")
	// dan wrote nothing; bob follows ann; ann liked eve's post
	follow(t, bob, ann)
	_, err = a.LikePost(ctx, ann, evePost, true)
	noErr(t, err)

	me := app.PostViewer{CustomerID: ann}
	ask := func(v app.PostViewer, round int) (map[string]string, *app.FollowSuggestions) {
		t.Helper()
		out, err := a.FollowSuggest(ctx, v, plaza, round)
		noErr(t, err)
		why := map[string]string{}
		for _, r := range out.Rows {
			key := r.Face.Handle
			if r.Face.Kind == "brand" {
				key = r.Face.Slug
			}
			if key == "" || why[key] != "" {
				t.Fatalf("a suggestion with no address, or twice: %+v", r)
			}
			if r.Followed || r.Can != "yes" {
				t.Fatalf("a suggestion can be followed, and is not yet: %+v", r)
			}
			why[key] = r.Why
		}
		return why, out
	}
	bobH, catH, danH, eveH := handleOf(t, bob), handleOf(t, cat), handleOf(t, dan), handleOf(t, eve)

	why, out := ask(me, 0)
	// five in all: bob (fan), s (ordered), eve (liked), n1 (new), cat (city); n2 is old and wrote nothing
	if len(out.Rows) != 5 || out.More {
		t.Fatalf("five, and no more: %+v", why)
	}
	if out.Rows[0].Face.Handle != bobH || out.Rows[0].Why != "fan" || !out.Rows[0].FollowsMe {
		t.Fatalf("who follows the reader comes first: %+v", out.Rows[0])
	}
	if why[s.slug] != "ordered" || why[eveH] != "liked" || why[n1.slug] != "new" || why[catH] != "city" {
		t.Fatalf("each with its reason: %+v (s %s, eve %s, n1 %s, cat %s)", why, s.slug, eveH, n1.slug, catH)
	}
	if why[danH] != "" || why[n2.slug] != "" {
		t.Fatalf("one who wrote nothing, or an old store that wrote nothing, is suggested: %+v", why)
	}
	// a store that writes in the city is the city's
	postAt(t, storePost(t, n2, "老店的动态 "+word("fs")), time.Hour)
	why, out = ask(me, 0)
	if len(out.Rows) != 5 || !out.More || why[bobH] != "fan" {
		t.Fatalf("the first round of six: %+v", why)
	}
	why2, _ := ask(me, 1)
	if len(why2) != 5 || why2[bobH] != "" || (why2[n2.slug] != "city" && why2[catH] != "city") {
		t.Fatalf("the next round is five too, the last of the six among them: %+v", why2)
	}

	// followed, said "不感兴趣" to, chose not to be suggested: gone
	follow(t, ann, bob)
	noErr(t, a.FollowSuggestSkip(ctx, ann, "store", s.slug))
	noErr(t, a.FollowSuggestSkip(ctx, ann, "person", eveH))
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET suggest_ok = false WHERE customer_id=$1`, cat)
	noErr(t, err)
	why, out = ask(me, 0)
	if len(why) != 2 || why[n1.slug] != "new" || why[n2.slug] != "city" || out.More {
		t.Fatalf("what is left: %+v", why)
	}
	if err := a.FollowSuggestSkip(ctx, ann, "person", "no-such-page"); err == nil {
		t.Fatal("不感兴趣 on nobody is taken")
	}
	// an old "不感兴趣" no longer holds
	_, err = a.DB.Exec(ctx, `UPDATE follow_skips SET created_at = now() - interval '91 days' WHERE customer_id=$1 AND kind = 'person'`, ann)
	noErr(t, err)
	if why, _ = ask(me, 0); why[eveH] != "liked" {
		t.Fatalf("after 90 days eve is suggested again: %+v", why)
	}

	// one not signed in: the city's alone
	why, _ = ask(app.PostViewer{}, 0)
	for k, w := range why {
		if w != "city" && w != "new" {
			t.Fatalf("one not signed in is suggested %s for %q", k, w)
		}
	}
	if why[bobH] != "city" || why[eveH] != "city" || why[catH] != "" || why[n1.slug] != "new" {
		t.Fatalf("the city's own for one not signed in: %+v", why)
	}

	// ---- the search ----
	name := word("阿波")
	_, err = a.DB.Exec(ctx, `UPDATE customers SET nickname = $2 WHERE id=$1`, bob, name)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE customers SET nickname = $2 WHERE id = ANY($1)`, []int64{cat, dan}, name+"二")
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET visibility = 'self' WHERE customer_id=$1`, dan)
	noErr(t, err)
	found, err := a.FollowSearch(ctx, me, " "+name+" ")
	noErr(t, err)
	// bob by his whole name; not cat (not to be suggested) nor dan (a page of his own)
	if len(found.People) != 1 || found.People[0].Face.Handle != bobH || !found.People[0].Followed || !found.People[0].FollowsMe || found.People[0].Can != "yes" {
		t.Fatalf("the search for %q finds bob alone, followed both ways: %+v", name, found.People)
	}
	// a name of its own: every test store is called the same
	storeName := word("小馆")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET name = $2 WHERE id=$1`, n1.branchID, storeName)
	noErr(t, err)
	found, err = a.FollowSearch(ctx, me, storeName)
	noErr(t, err)
	seen := false
	for _, r := range found.Stores {
		if r.Face.Slug == n1.slug {
			seen = true
			if r.Followed || r.Can != "yes" || r.Open == nil {
				t.Fatalf("the store found: %+v", r)
			}
		}
	}
	if !seen {
		t.Fatalf("the search for %q does not find the store %s: %+v", storeName, n1.slug, found.Stores)
	}
	if found, err = a.FollowSearch(ctx, app.PostViewer{}, ""); err != nil || len(found.People)+len(found.Stores) != 0 {
		t.Fatalf("a search for nothing: %+v, %v", found, err)
	}
}

// Who writes in a city, and its new stores, are looked for once in ten
// minutes (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP13), and say what looking
// anew says; what the reader or the one suggested does shows at once.
func TestFollowSuggestKept(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 100, 100 })
	p := newPlace(t)
	s, other, third := newStore(t, false), newStore(t, false), newStore(t, false)
	p.in(t, s, 0)
	p.in(t, third, 0.01)
	p.in(t, other, 0.01)
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET opened_at = now() - interval '90 days' WHERE id = ANY($1)`, []int64{s.branchID, third.branchID})
	noErr(t, err)
	write := func(likes int) int64 {
		t.Helper()
		who := eater(t, s)
		post, err := customerPost(t, who, s, "城里的动态 "+word("fk"))
		noErr(t, err)
		postAt(t, post.ID, time.Hour)
		tamper(t, `UPDATE posts SET likes = $2 WHERE id = $1`, post.ID, likes)
		return who
	}
	bob, cat, dan, eve := write(9), write(7), write(5), write(3)
	reader := eater(t, other)
	ask := func(v app.PostViewer) string {
		t.Helper()
		out, err := a.FollowSuggest(ctx, v, plaza, 0)
		noErr(t, err)
		var keys []string
		for _, r := range out.Rows {
			keys = append(keys, r.Why+" "+r.Face.Handle+r.Face.Slug)
		}
		return fmt.Sprint(keys)
	}
	me, guest := app.PostViewer{CustomerID: reader}, app.PostViewer{}
	mine, theirs := ask(me), ask(guest)
	if !strings.HasPrefix(theirs, "[city "+handleOf(t, bob)+" new "+other.slug+" city "+handleOf(t, cat)) {
		t.Fatalf("the city's own, a person and a store in turn: %s", theirs)
	}
	keptChannels(t)
	if got := ask(me); got != mine {
		t.Fatalf("kept %s, anew %s", got, mine)
	}
	if got := ask(guest); got != theirs {
		t.Fatalf("kept %s, anew %s", got, theirs)
	}
	// followed, blocked, "不感兴趣", chose not to be suggested: gone at once
	follow(t, reader, bob)
	noErr(t, a.Block(ctx, reader, handleOf(t, cat), true))
	noErr(t, a.FollowSuggestSkip(ctx, reader, "person", handleOf(t, dan)))
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET suggest_ok = false WHERE customer_id = $1`, eve)
	noErr(t, err)
	for _, who := range []int64{bob, cat, dan, eve} {
		if got := ask(me); strings.Contains(got, handleOf(t, who)) {
			t.Errorf("still suggested to the reader: %d in %s", who, got)
		}
	}
	if got := ask(guest); !strings.Contains(got, handleOf(t, bob)) || strings.Contains(got, handleOf(t, eve)) {
		t.Errorf("to one not signed in: %s", got)
	}
	// one who writes now waits for the ten minutes
	late := write(20)
	if got := ask(guest); strings.Contains(got, handleOf(t, late)) {
		t.Errorf("looked for anew: %s", got)
	}
	a.KeepPlaza(true)
	if got := ask(guest); !strings.Contains(got, handleOf(t, late)) {
		t.Errorf("not looked for anew: %s", got)
	}
}
