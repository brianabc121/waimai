package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// What the plaza's lists send of a post is what its card shows, and no more
// (docs/PLAZA_PERF_DESIGN.md PF10): the first picture, the first lines, the
// store's name; who liked it, what was said, how many kept it and the
// products are the post's own page's. A platform account that reads the
// city through the open interface is given the posts whole.
func TestPlazaCardsOnly(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.BrandPostsDay = 0, 0, 100 })
	_, s, ann := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	bob := eater(t, s)

	// ann's: three pictures, the store and its tea, 260 characters
	var orderNo string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, ann).Scan(&orderNo))
	long := strings.Repeat("一锅好粥慢慢熬。", 32) + word("ab")
	var photos []app.PostPhoto
	for range 3 {
		photos = append(photos, upload(t, ann, marketPic(t)))
	}
	shown, err := testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: long, Topic: "show", OrderNo: orderNo, Items: []int64{s.tea}, Photos: photos}, uniq("k"))
	noErr(t, err)
	staysHome(t, []int64{shown.ID})
	// the store's: a product's card, a line of text
	out, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "新品上架 " + word("n"), Cards: []app.CardRef{{K: "item", ID: s.tea}}}, uniq("k"))
	noErr(t, err)
	stores := out.IDs[0]
	for _, id := range []int64{shown.ID, stores} {
		_, err = testApp.LikePost(ctx, bob, id, true)
		noErr(t, err)
		_, err = testApp.AddComment(ctx, bob, id, app.CommentIn{Body: "看着不错 " + word("c")})
		noErr(t, err)
	}
	_, err = testApp.SavePost(ctx, bob, shown.ID, true)
	noErr(t, err)

	card := func(where string, list []app.FeedPost) {
		t.Helper()
		i := slices.IndexFunc(list, func(p app.FeedPost) bool { return p.ID == shown.ID })
		if i < 0 {
			t.Fatalf("%s: ann's post is not there", where)
		}
		p := list[i]
		if n := len([]rune(p.Body)); n != 201 || !strings.HasSuffix(p.Body, "…") || !strings.HasPrefix(long, strings.TrimSuffix(p.Body, "…")) {
			t.Errorf("%s: %d characters of its words: %s", where, n, p.Body)
		}
		if len(p.Media) != 1 || p.Media[0].URL != photos[0].URL || p.Media[0].W == 0 {
			t.Errorf("%s: its first picture alone: %+v", where, p.Media)
		}
		if p.Tag == nil || p.Tag.Store.Name == "" || p.Tag.Store.Slug != "" || len(p.Tag.Items) != 0 {
			t.Errorf("%s: the store's name: %+v", where, p.Tag)
		}
		if p.Likes != 1 || !p.Liked || p.Comments != 1 || p.Author.Name == "" || p.City == "" {
			t.Errorf("%s: the numbers and who wrote it: %+v", where, p)
		}
		if len(p.Shown) != 0 || len(p.Likers) != 0 || p.Saves != 0 {
			t.Errorf("%s: what the card does not show: %+v", where, p)
		}
		if i = slices.IndexFunc(list, func(p app.FeedPost) bool { return p.ID == stores }); i >= 0 && (len(list[i].Cards) != 0 || list[i].Likes != 1) {
			t.Errorf("%s: the store's product has no place on the card: %+v", where, list[i])
		}
	}
	whole := func(where string, p *app.FeedPost) {
		t.Helper()
		if p.Body != long || len(p.Media) != 3 || p.Tag == nil || p.Tag.Store.Slug == "" || len(p.Tag.Items) != 1 || len(p.Likers) != 1 ||
			len(p.Shown) != 1 || p.Saves != 1 {
			t.Errorf("%s: the post whole: %+v", where, p)
		}
	}
	v := app.PostViewer{CustomerID: bob, Lang: "zh"}
	for _, tab := range []string{"rec", "new"} {
		page, err := testApp.PlazaFeed(ctx, v, home, app.PlazaQuery{Tab: tab, Sets: 2})
		noErr(t, err)
		card(tab, page.Posts)
		full, err := testApp.PlazaFeed(ctx, v, home, app.PlazaQuery{Tab: tab, Full: true})
		noErr(t, err)
		i := slices.IndexFunc(full.Posts, func(p app.FeedPost) bool { return p.ID == shown.ID })
		whole(tab+", asked whole", &full.Posts[i])
		// two posts of a page: a third lighter at least
		a, _ := json.Marshal(page.Posts)
		b, _ := json.Marshal(full.Posts)
		if len(page.Posts) == len(full.Posts) && len(a)*3 > len(b)*2 {
			t.Errorf("%s: %d bytes of cards, %d of the posts whole", tab, len(a), len(b))
		}
	}
	more, err := testApp.PostMore(ctx, v, stores, 0, home, nil)
	noErr(t, err)
	card("更多推荐", more.Posts)
	// opened, and on its writer's page
	one, err := testApp.PostDetail(ctx, v, shown.ID)
	noErr(t, err)
	whole("opened", one)
	// its writer may still change it from the card
	mine, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: ann}, home, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	if i := slices.IndexFunc(mine.Posts, func(p app.FeedPost) bool { return p.ID == shown.ID }); i < 0 || !mine.Posts[i].Mine || mine.Posts[i].EditUntil == nil {
		t.Errorf("ann's own: %+v", mine.Posts)
	}
}

// A page of "推荐" may bring two batches (PF11): the same posts in the same
// order as asked for one after the other, each batch mixed by the rules for
// ten; two at most.
func TestRecoTwoBatches(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	writers := append([]int64{eater(t, s)}, crowd(t, 24, false)...)
	first := recoPost(t, writers[0], s, "城里的动态", "")
	recoCopies(t, first, writers[1:])
	read := func(sets int) (ids []int64, sizes []int) {
		t.Helper()
		cursor := ""
		for range 10 {
			page, err := a.PlazaFeed(ctx, app.PostViewer{}, home, app.PlazaQuery{Cursor: cursor, Sets: sets})
			noErr(t, err)
			for _, p := range page.Posts {
				ids = append(ids, p.ID)
			}
			sizes = append(sizes, len(page.Posts))
			if cursor = page.Cursor; !page.More {
				return ids, sizes
			}
		}
		t.Fatal("the reading never ends")
		return nil, nil
	}
	want, by := read(0)
	if !slices.Equal(by, []int{10, 10, 5}) {
		t.Fatalf("ten at a time: %v", by)
	}
	for _, sets := range []int{2, 9} {
		if got, by := read(sets); !slices.Equal(by, []int{20, 5}) || !slices.Equal(got, want) {
			t.Errorf("%d batches at a time: pages of %v\n%v\n%v", sets, by, got, want)
		}
	}
}
