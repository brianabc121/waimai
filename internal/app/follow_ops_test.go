package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// What the platform's accounts follow (docs/OPS_API_DESIGN.md YY16, YY17),
// in the pages of following (docs/FOLLOW_DESIGN.md): they are in the lists,
// marked, and the one followed is told as of anyone; they are in none of the
// numbers a store or the platform reads, are never suggested, make no
// account look as if it bought followers, and following each other with one
// opens no private chat.
func TestFollowOpsNotCounted(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	followRules(t, `{"suspect_day": 3, "suspect_share": 50, "suspect_ring": 2, "fake_days": 30}`)
	s, plaza := opsPlace(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.BrandPostsDay = 0, 0, 100 })
	k, _ := opsKey(t, app.OpsKeyInput{})
	ann, bob := eater(t, s), eater(t, s)
	annH := handleOf(t, ann)
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brand))

	// bob wrote something and follows ann: one real follower, to tell the two kinds apart
	post, err := customerPost(t, bob, s, "阿波的动态 "+word("fo"))
	noErr(t, err)
	postAt(t, post.ID, time.Hour)
	follow(t, bob, ann)
	_, err = a.FollowSweepAt(ctx, time.Now())
	noErr(t, err)
	_, err = a.FollowStore(ctx, bob, s.slug, "store", true)
	noErr(t, err)
	fans0, err := a.StoreFans(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	data0, err := a.FollowDataOf(ctx)
	noErr(t, err)

	// three accounts of the platform follow the store and ann. The first has
	// a post in the city and said something under the store's and bob's
	var accounts []*app.OpsAccount
	for range 3 {
		o := opsAccount(t, k, plaza, app.OpsAccountIn{})
		accounts = append(accounts, o)
		st, err := a.OpsFollowStore(ctx, k, o.ID, s.slug, true)
		noErr(t, err)
		if !st.Followed {
			t.Fatal("the account follows the store")
		}
		_, err = a.OpsFollowPerson(ctx, k, o.ID, annH, true)
		noErr(t, err)
	}
	first := accounts[0]
	theirs, err := customerPost(t, bob, s, "栏目的动态 "+word("fo"))
	noErr(t, err)
	postAt(t, theirs.ID, 2*time.Hour)
	_, err = a.DB.Exec(ctx, `UPDATE posts SET customer_id=$2 WHERE id=$1`, theirs.ID, first.ID)
	noErr(t, err)
	shop := storePost(t, s, fresh("给粉丝看的"))
	for _, id := range []int64{shop, post.ID} {
		_, err = a.OpsComment(ctx, k, id, app.OpsCommentIn{AccountID: first.ID, Body: fresh("已经收藏")})
		noErr(t, err)
	}

	// the store's page: three more in the list, marked; every number as it was
	fans, err := a.StoreFans(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	if fans.Followers != fans0.Followers || fans.Here != fans0.Here || fans.NewFans != fans0.NewFans || fans.New != fans0.New || fans.Gone != fans0.Gone {
		t.Fatalf("the store's numbers with three accounts of the platform following: %d %d %d %d %d, were %d %d %d %d %d",
			fans.Followers, fans.Here, fans.NewFans, fans.New, fans.Gone, fans0.Followers, fans0.Here, fans0.NewFans, fans0.New, fans0.Gone)
	}
	sum := func(p *app.StoreFans) (n int) {
		for _, x := range p.Sources {
			n += x.N
		}
		return
	}
	if sum(fans) != sum(fans0) || fans.Days[len(fans.Days)-1] != fans0.Days[len(fans0.Days)-1] {
		t.Fatalf("where they followed and today's line: %+v %+v, were %+v %+v", fans.Sources, fans.Days[len(fans.Days)-1],
			fans0.Sources, fans0.Days[len(fans0.Days)-1])
	}
	marked, plain := 0, 0
	for _, r := range fans.Rows {
		if r.Face.Ops != nil {
			marked++
		} else {
			plain++
		}
	}
	if marked != 3 || plain != len(fans0.Rows) || len(fans.Rows) != len(fans0.Rows)+3 {
		t.Fatalf("the list has them, marked: %d marked and %d not, of %d (were %d)", marked, plain, len(fans.Rows), len(fans0.Rows))
	}
	// one stops: nobody the store lost
	_, err = a.OpsFollowStore(ctx, k, accounts[2].ID, s.slug, false)
	noErr(t, err)
	if fans, err = a.StoreFans(ctx, s.branchID, 0, nil, "", 0); err != nil || fans.Gone != fans0.Gone || fans.Followers != fans0.Followers {
		t.Fatalf("an account of the platform let go of the store: %v, %+v", err, fans)
	}
	if n := storeFollowers(t, s); n != fans0.Here {
		t.Fatalf("the number kept: %d, want %d", n, fans0.Here)
	}

	// the platform's numbers
	data, err := a.FollowDataOf(ctx)
	noErr(t, err)
	if data.People != data0.People || data.Stores != data0.Stores || data.Followers != data0.Followers || data.StoreFollows != data0.StoreFollows ||
		data.Days[len(data.Days)-1] != data0.Days[len(data0.Days)-1] {
		t.Fatalf("the platform's numbers of following: %+v, were %+v", data, data0)
	}

	// ann is told, with the label where it shows everywhere, and her number is bob alone
	_, err = a.FollowSweepAt(ctx, time.Now())
	noErr(t, err)
	var key, name string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_key, coalesce(msg_args->>'a', msg_args->>'name', '') FROM customer_messages
		WHERE customer_id=$1 AND kind='community' AND msg_key LIKE 'fo.fan%' ORDER BY id DESC LIMIT 1`, ann).Scan(&key, &name))
	if !strings.HasPrefix(name, app.OpsLabelTexts[0]+" · ") {
		t.Fatalf("the notice names the account with its label: %s %q", key, name)
	}
	wantNumbers(t, "three accounts of the platform follow ann, and bob", ann, 1, 0)

	// three new followers in a day with nothing but an account, and a store's
	// the same: nobody bought anything
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	if sp := suspectOf(t, ann, 0); sp != nil {
		t.Fatalf("ann's followers of the platform look made up: %+v", sp)
	}
	if sp := suspectOf(t, 0, brand); sp != nil {
		t.Fatalf("the store's followers of the platform look made up: %+v", sp)
	}

	// suggested to ann: bob, who follows her and wrote; not the account that
	// does the same
	has := func() (person, account bool) {
		t.Helper()
		for round := range 4 {
			out, err := a.FollowSuggest(ctx, app.PostViewer{CustomerID: ann}, plaza, round)
			noErr(t, err)
			for _, r := range out.Rows {
				person = person || r.Face.Handle == handleOf(t, bob)
				for _, o := range accounts {
					account = account || r.Face.Handle == o.Handle
				}
			}
			if !out.More {
				break
			}
		}
		return
	}
	if p, o := has(); !p || o {
		t.Fatalf("bob is suggested to ann and no account of the platform: %v %v", p, o)
	}

	// ann follows two of them back: they follow each other, which makes no
	// ring and opens no private chat (the accounts are written to in a
	// conversation of their own kind, YY51)
	for _, o := range accounts[:2] {
		st, err := a.FollowPerson(ctx, ann, o.Handle, "page", true)
		noErr(t, err)
		if !st.Followed {
			t.Fatal("anyone may follow an account of the platform")
		}
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(msg_args->>'name', '') FROM customer_messages
		WHERE customer_id=$1 AND kind='community' AND msg_key = 'fo.mutual' ORDER BY id DESC LIMIT 1`, ann).Scan(&name))
	if !strings.HasPrefix(name, app.OpsLabelTexts[0]+" · ") {
		t.Fatalf("following each other is told with the label: %q", name)
	}
	_, err = a.StartDM(ctx, ann, first.Handle)
	wantCode(t, err, "DM_NO_GROUP")
	page, err := a.PersonPageOf(ctx, app.PostViewer{CustomerID: ann}, first.Handle, 0)
	noErr(t, err)
	if page.DM != nil || page.Ops == nil {
		t.Fatalf("the account's page: no private chat of group mates, and what it is: %+v %+v", page.DM, page.Ops)
	}
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	if sp := suspectOf(t, ann, 0); sp != nil {
		t.Fatalf("ann and the accounts are no ring: %+v", sp)
	}
	for _, o := range accounts {
		if sp := suspectOf(t, o.ID, 0); sp != nil {
			t.Fatalf("an account of the platform is no ring: %+v", sp)
		}
	}
	// her follows of them count as anyone's
	wantNumbers(t, "ann follows two accounts", ann, 1, 2)
	wantNumbers(t, "an account ann follows", first.ID, 1, 2)
	if n, err := a.FollowCountFaults(ctx); err != nil || n != 0 {
		t.Fatalf("the nightly check of the numbers: %d faults, %v", n, err)
	}
}

// What an account of the platform writes (docs/OPS_API_DESIGN.md YY36, YY39),
// for one who follows it from another city: mixed into 推荐 as anyone's they
// follow is (docs/FOLLOW_DESIGN.md GS39), with where it is from under its
// words, and on the page of following; of any five in 推荐 still one of the
// platform's accounts at most; one who does not follow it does not see it.
func TestFollowOpsPostsMixed(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CityPostDay, r.CheckDay = 10, 10, 0 })
	_, far := opsPlace(t)
	// the reader's city, of another country
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 100, 100 })
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, far, app.OpsAccountIn{})
	ann, dan := eater(t, s), eater(t, s)
	for i := range 12 {
		post, err := customerPost(t, dan, s, "本城的动态 "+word("fo"))
		noErr(t, err)
		postAt(t, post.ID, time.Duration(i+1)*10*time.Minute)
	}
	var theirs []int64
	for i := range 2 {
		saved, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("周末的夜市"), Source: app.OpsSourceRef{ID: ownSource(t)}})
		noErr(t, err)
		if saved.Status != "published" {
			t.Fatalf("the account's post went out: %+v", saved)
		}
		postAt(t, saved.ID, time.Duration(i+1)*time.Hour)
		theirs = append(theirs, saved.ID)
	}
	rec := func(who int64) (at []int, posts []app.FeedPost) {
		t.Helper()
		page, err := a.PlazaFeed(ctx, app.PostViewer{CustomerID: who}, plaza, app.PlazaQuery{})
		noErr(t, err)
		for i, fp := range page.Posts {
			if fp.ID == theirs[0] || fp.ID == theirs[1] {
				at = append(at, i)
			}
		}
		return at, page.Posts
	}
	if at, _ := rec(ann); len(at) != 0 {
		t.Fatalf("following nobody, nothing of the other city: %v", at)
	}
	_, err := a.FollowPerson(ctx, ann, o.Handle, "page", true)
	noErr(t, err)
	at, posts := rec(ann)
	if len(at) == 0 {
		t.Fatal("what the account she follows wrote is mixed in")
	}
	for i, n := range at {
		fp := posts[n]
		if !fp.Mix || fp.Src == nil || fp.Author.Ops == nil {
			t.Fatalf("mixed in for whom she follows, with where it is from and whose it is: %+v", fp)
		}
		if i > 0 && n-at[i-1] < 5 {
			t.Fatalf("of any five one of the platform's accounts at most: %v", at)
		}
	}
	if at, _ := rec(dan); len(at) != 0 {
		t.Fatalf("one who does not follow the account sees nothing of it: %v", at)
	}
	page, err := a.Following(ctx, app.PostViewer{CustomerID: ann}, app.FollowingQuery{})
	noErr(t, err)
	n := 0
	for _, fp := range page.Posts {
		if fp.ID == theirs[0] || fp.ID == theirs[1] {
			n++
			if fp.Src == nil {
				t.Fatalf("with where it is from on the page of following: %+v", fp)
			}
		}
	}
	if n != 2 {
		t.Fatalf("both of the account's on the page of following: %d", n)
	}
}
