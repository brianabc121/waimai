package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// noteKeys are the lines "发布了…" of a page, as kind:id in their order.
func noteKeys(ns []app.FollowNote) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = fmt.Sprintf("%s:%d", n.Kind, n.ID)
	}
	return strings.Join(out, " ")
}

// "发布了…" on the page 关注 (docs/FOLLOW_DESIGN.md GS32, §23.8): what a
// followed person has up in the market is told to their followers; their
// home, job and yellow page only once they say so; a followed store's job
// is told as the store's. The lines are those of the time a page's posts
// span, the newest first; without them when the reader turned them off;
// gone when the thing is no longer up.
func TestFollowNotes(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 100, 100
	})
	h := newHomesCity(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.PersonJobsLive, r.PersonJobsDay, r.PersonJobsHeld = 10, 10, 0
	})
	_, err := a.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: h.p.cc, JobsOn: true, Market: "open", MarketAge: 16, ApplyAge: 18,
		HirePerson: true})
	noErr(t, err)
	plazaOf(t, h.s)
	ann, bob := h.seller(t), h.lister(t)
	bobH := handleOf(t, bob)
	notes := func(q app.FollowingQuery) []app.FollowNote {
		t.Helper()
		return followingPage(t, ann, q).Notes
	}
	ago := func(table, col string, id int64, d time.Duration) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE `+table+` SET `+col+` = now() - make_interval(secs => $2) WHERE id=$1`, id, d.Seconds())
		noErr(t, err)
	}
	tell := func(on bool) {
		t.Helper()
		_, err := a.SavePrivacy(ctx, bob, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, TellPosted: &on})
		noErr(t, err)
	}

	// bob has a thing in the market, a home, a job and a yellow page up
	thing := h.list(t, bob, "九成新电饭煲 "+word("fo"))
	if st, ph := listingState(t, thing.ID); st != "published" || ph != "selling" {
		t.Fatalf("the thing is up: %s %s", st, ph)
	}
	ago("market_listings", "published_at", thing.ID, 40*time.Minute)
	home := h.listHome(t, bob, h.homeIn(t, bob))
	homeID, st, _ := houseRow(t, home.Code)
	if st != "published" {
		_, err := a.DB.Exec(ctx, `UPDATE house_listings SET status='published', published_at=now(), first_published_at=now() WHERE id=$1`, homeID)
		noErr(t, err)
	}
	ago("house_listings", "first_published_at", homeID, 30*time.Minute)
	noErr(t, a.TakeHireRules(ctx, bob))
	job := postHome(t, h.market, bob, h.homeJob("钟点工阿姨 "+word("fo")))
	if st, _ := jobStatus(t, job.ID); st != "published" {
		_, err := a.DB.Exec(ctx, `UPDATE hire_posts SET status='published', published_at=now() WHERE id=$1`, job.ID)
		noErr(t, err)
	}
	ago("hire_posts", "published_at", job.ID, 20*time.Minute)

	// nobody followed, nothing told
	if got := notes(app.FollowingQuery{}); len(got) != 0 {
		t.Fatalf("following nobody: %v", noteKeys(got))
	}
	follow(t, ann, bob)
	// what is in the market is on bob's page already: told. The home and
	// the job are not, until bob says so
	got := notes(app.FollowingQuery{})
	if noteKeys(got) != fmt.Sprintf("market:%d", thing.ID) {
		t.Fatalf("the market alone: %v", noteKeys(got))
	}
	if n := got[0]; !strings.HasPrefix(n.Title, "九成新电饭煲") || n.By.Kind != "customer" || n.By.Handle != bobH || n.Code != "" {
		t.Fatalf("the line: %+v", n)
	}
	if pv, err := a.PrivacyOf(ctx, bob); err != nil || pv.TellPosted == nil || *pv.TellPosted {
		t.Fatalf("off unless they say so: %+v %v", pv, err)
	}
	tell(true)
	want := fmt.Sprintf("job:%d house:%d market:%d", job.ID, homeID, thing.ID)
	if got = notes(app.FollowingQuery{}); noteKeys(got) != want {
		t.Fatalf("told, the newest first: %v, want %v", noteKeys(got), want)
	}
	if got[1].Code != home.Code || got[1].By.Handle != bobH || got[0].By.Handle != bobH {
		t.Fatalf("the home by its code, both bob's: %+v", got[:2])
	}
	// the reader's own switch, and the page's filters
	if got = notes(app.FollowingQuery{NoNotes: true}); len(got) != 0 {
		t.Fatalf("turned off by the reader: %v", noteKeys(got))
	}
	if got = notes(app.FollowingQuery{Filter: "stores"}); len(got) != 0 {
		t.Fatalf("stores alone: %v", noteKeys(got))
	}
	if got = notes(app.FollowingQuery{Filter: "people"}); noteKeys(got) != want {
		t.Fatalf("people alone: %v", noteKeys(got))
	}
	if got = notes(app.FollowingQuery{Who: "u:" + bobH}); noteKeys(got) != want {
		t.Fatalf("bob alone: %v", noteKeys(got))
	}

	// a followed store's job is the store's
	_, err = a.DB.Exec(ctx, `UPDATE branches SET address='1 Rizal St', district='D', opened_at=now() - interval '90 days',
		created_at=now() - interval '90 days' WHERE id=$1`, h.s.branchID)
	noErr(t, err)
	sj := postJob(t, h.s, waiterJob())
	if st, _ := jobStatus(t, sj.ID); st != "published" {
		_, err := a.DB.Exec(ctx, `UPDATE hire_posts SET status='published', published_at=now() WHERE id=$1`, sj.ID)
		noErr(t, err)
	}
	ago("hire_posts", "published_at", sj.ID, 10*time.Minute)
	if got = notes(app.FollowingQuery{}); noteKeys(got) != want {
		t.Fatalf("the store is not followed: %v", noteKeys(got))
	}
	_, err = a.FollowStore(ctx, ann, h.s.slug, "store", true)
	noErr(t, err)
	want = fmt.Sprintf("job:%d ", sj.ID) + want
	if got = notes(app.FollowingQuery{}); noteKeys(got) != want {
		t.Fatalf("with the store's job: %v, want %v", noteKeys(got), want)
	}
	if n := got[0]; n.By.Kind != "brand" || n.By.Slug != h.s.slug || n.Title != "周末服务员" {
		t.Fatalf("the store's line: %+v", n)
	}
	if got = notes(app.FollowingQuery{Filter: "stores"}); noteKeys(got) != fmt.Sprintf("job:%d", sj.ID) {
		t.Fatalf("stores alone: %v", noteKeys(got))
	}

	// the lines of a page are those of the time its posts span: 21 posts of
	// bob's, a minute apart from 1 to 21 minutes ago, make two pages; the
	// store's job (10 minutes and a half) and bob's job (15 and a half) are
	// of the first, the home (30) and the thing (40) of the second
	for range 2 { // a city takes three stores before customers write there
		h.p.in(t, newStore(t, false), 0.01)
	}
	h.p.mode(t, "open", "")
	for i := 1; i <= 21; i++ {
		post, err := customerPost(t, bob, h.s, fmt.Sprintf("阿波的第 %d 条 %s", i, word("fo")))
		noErr(t, err)
		if post.Status != "published" {
			t.Fatalf("the post went out: %+v", post)
		}
		postAt(t, post.ID, time.Duration(i)*time.Minute)
	}
	// writing took a while: the times again, from now
	ago("hire_posts", "published_at", sj.ID, 10*time.Minute+30*time.Second)
	ago("hire_posts", "published_at", job.ID, 15*time.Minute+30*time.Second)
	ago("house_listings", "first_published_at", homeID, 30*time.Minute)
	ago("market_listings", "published_at", thing.ID, 40*time.Minute)
	first := followingPage(t, ann, app.FollowingQuery{})
	if len(first.Posts) != 20 || first.Next == "" || noteKeys(first.Notes) != fmt.Sprintf("job:%d job:%d", sj.ID, job.ID) {
		t.Fatalf("the first page: %d posts, next %q, lines %v", len(first.Posts), first.Next, noteKeys(first.Notes))
	}
	second := followingPage(t, ann, app.FollowingQuery{After: first.Next})
	if len(second.Posts) != 1 || second.Next != "" || noteKeys(second.Notes) != fmt.Sprintf("house:%d market:%d", homeID, thing.ID) {
		t.Fatalf("the second page: %d posts, next %q, lines %v", len(second.Posts), second.Next, noteKeys(second.Notes))
	}

	// no longer up, no longer told: the thing sold, the home taken down, bob
	// not telling any more; the store's job stays
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET phase='sold', sold_at=now() WHERE id=$1`, thing.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE house_listings SET status='deleted', gone_at=now() WHERE id=$1`, homeID)
	noErr(t, err)
	second = followingPage(t, ann, app.FollowingQuery{After: first.Next})
	if len(second.Notes) != 0 {
		t.Fatalf("sold and taken down: %v", noteKeys(second.Notes))
	}
	tell(false)
	if got = notes(app.FollowingQuery{}); noteKeys(got) != fmt.Sprintf("job:%d", sj.ID) {
		t.Fatalf("bob tells no more: %v", noteKeys(got))
	}
	// older than the days the page reads: not told
	ago("hire_posts", "published_at", sj.ID, 31*24*time.Hour)
	if got = notes(app.FollowingQuery{Filter: "stores"}); len(got) != 0 {
		t.Fatalf("older than the page reads: %v", noteKeys(got))
	}
}

// A yellow page a followed person keeps is told to their followers once
// they say so, by its code; one that is deleted is told no more.
func TestFollowNotesYellowPage(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := ypCity(t)
	owner, reader := old(t), old(t)
	shop, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	if shop.Status != "live" {
		t.Fatalf("listed: %+v", shop)
	}
	follow(t, reader, owner)
	if got := followingPage(t, reader, app.FollowingQuery{}).Notes; len(got) != 0 {
		t.Fatalf("not told unless they say so: %v", noteKeys(got))
	}
	on := true
	_, err = a.SavePrivacy(ctx, owner, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, TellPosted: &on})
	noErr(t, err)
	got := followingPage(t, reader, app.FollowingQuery{}).Notes
	if len(got) != 1 || got[0].Kind != "yp" || got[0].Code != shop.Code || !strings.HasPrefix(got[0].Title, "老王川菜") || got[0].By.Handle != handleOf(t, owner) {
		t.Fatalf("the yellow page: %+v", got)
	}
	_, err = a.DB.Exec(ctx, `UPDATE yp_entries SET status='deleted' WHERE code=$1`, shop.Code)
	noErr(t, err)
	if got := followingPage(t, reader, app.FollowingQuery{}).Notes; len(got) != 0 {
		t.Fatalf("deleted, told no more: %v", noteKeys(got))
	}
}
