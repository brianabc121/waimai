package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A fans' group's own posts and its home (docs/PROFILE_MOMENTS_DESIGN.md
// §7, §11.2, §11.5, third batch).

// groupPost writes a store's post to some of its groups.
func groupPost(t *testing.T, s *store, body string, in app.PostIn, groups ...int64) (int64, error) {
	t.Helper()
	in.Body, in.Audience, in.Groups = body, "groups", groups
	out, err := testApp.CreatePosts(context.Background(), s.branchID, 0, in, uniq("k"))
	if err != nil {
		return 0, err
	}
	return out.IDs[0], nil
}

// homePosts are the posts of a page of the home's 动态, the picks left out.
func homePosts(mo *app.GroupMoments) []app.FeedPost {
	var out []app.FeedPost
	for _, it := range mo.Items {
		if it.Post != nil {
			out = append(out, *it.Post)
		}
	}
	return out
}

// A group's own post is on its home for its members and the store, and on
// no public list: not the store's page or card, the plaza, the sitemap, a
// search engine's page, nor the join page; one who leaves sees it no more.
func TestGroupPostNeverPublic(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	groupRules(t, noQuiet)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)

	pubWord, grpWord := word("pub"), word("grp")
	pub := storePost(t, s, "公开的动态 "+pubWord)
	gp, err := groupPost(t, s, "群友先尝 "+grpWord, app.PostIn{Pin: true})
	if err == nil {
		t.Fatal("a group's post needs its groups")
	}
	gp, err = groupPost(t, s, "群友先尝 "+grpWord, app.PostIn{Pin: true}, gid)
	noErr(t, err)
	if st := postStatus(t, "post", gp); st != "published" {
		t.Fatalf("out at once: %s", st)
	}
	if st := plazaState(t, gp); st == "in" || st == "held" {
		t.Fatalf("never to the plaza: %s", st)
	}
	var pinned bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT pinned_at IS NOT NULL FROM posts WHERE id=$1`, gp).Scan(&pinned))
	if pinned {
		t.Fatal("not pinned on the store's page")
	}
	wantCode(t, testApp.PinPost(ctx, s.branchID, gp, true), "POST_NOT_FOUND")

	// told in the chat once: a line from the store that opens it
	var told int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='post' AND post_id=$2`, gid, gp).Scan(&told))
	if told != 1 {
		t.Fatalf("told in the chat: %d", told)
	}
	chat, err := testApp.GroupOf(ctx, ann, gid, 0, 0, "zh")
	noErr(t, err)
	if last := chat.Messages[len(chat.Messages)-1]; last.Kind != "post" || last.Post != gp || !strings.Contains(last.Body, grpWord) {
		t.Fatalf("the line in the chat: %+v", last)
	}

	// ---- the public lists: the public post only ----
	sf, err := testApp.StoreFeed(ctx, s.slug, 0, app.PostViewer{CustomerID: ann}, 0)
	noErr(t, err)
	if len(sf.Posts) != 1 || sf.Posts[0].ID != pub {
		t.Fatalf("the store's page: %+v", sf.Posts)
	}
	front, err := testApp.Storefront(ctx, s.slug)
	noErr(t, err)
	if front.Feed.Count != 1 {
		t.Fatalf("the store's count: %+v", front.Feed)
	}
	card, err := testApp.StoreCardOf(ctx, s.slug, 0, app.PostViewer{CustomerID: ann}, nil)
	noErr(t, err)
	if card.Posts != 1 || len(card.Thumbs) != 1 || card.Thumbs[0].ID != pub {
		t.Fatalf("the store's card: %+v", card)
	}
	plaza := plazaOf(t, s)
	for _, v := range []app.PostViewer{{}, {CustomerID: ann}, {CustomerID: bob}} {
		if ids := feedIDs(t, v, plaza, app.PlazaQuery{Tab: "new", Far: true}); has(ids, gp) {
			t.Fatalf("the plaza for %+v: %v", v, ids)
		}
	}
	seo := seoApp(t)
	if doc := sitemapDoc(t, seo, "/sitemap-plaza.xml"); strings.Contains(doc, fmt.Sprintf("/p/%d</loc>", gp)) ||
		!strings.Contains(doc, fmt.Sprintf("/p/%d</loc>", pub)) {
		t.Fatal("never in the sitemap")
	}
	page := func(uri string) *app.PageHead {
		t.Helper()
		h, err := seo.PageHead(ctx, "https://order.test", "order.test", uri, "zh")
		noErr(t, err)
		return h
	}
	if h := page(fmt.Sprintf("/p/%d", gp)); h.Status != http.StatusNotFound || strings.Contains(h.Body+h.Title+h.Description, grpWord) {
		t.Fatalf("its page for search engines: %d %q", h.Status, h.Title)
	}
	if h := page(fmt.Sprintf("/p/%d", pub)); h.Status != http.StatusOK {
		t.Fatalf("the public one's page: %d", h.Status)
	}
	if h := page("/s/" + s.slug); strings.Contains(h.Body+h.Description+h.Tags(), grpWord) {
		t.Fatal("the store's page for search engines")
	}

	// ---- one post by its number: the members, the store, the platform ----
	for _, v := range []app.PostViewer{{}, {CustomerID: bob}, {BranchID: newStore(t, false).branchID}} {
		_, err := testApp.PostDetail(ctx, v, gp)
		wantCode(t, err, "POST_NOT_FOUND")
	}
	_, err = testApp.TranslatePost(ctx, app.PostViewer{CustomerID: bob, Lang: "en"}, "post", gp)
	wantCode(t, err, "POST_NOT_FOUND")
	for _, v := range []app.PostViewer{{CustomerID: ann}, {BranchID: s.branchID}, {Platform: true}} {
		fp, err := testApp.PostDetail(ctx, v, gp)
		noErr(t, err)
		if fp.Audience != "groups" {
			t.Fatalf("marked a group's own: %+v", fp)
		}
	}
	_, err = testApp.LikePost(ctx, bob, gp, true)
	wantCode(t, err, "POST_NOT_FOUND")
	_, err = testApp.AddComment(ctx, bob, gp, app.CommentIn{Body: "我也要"})
	wantCode(t, err, "POST_NOT_FOUND")
	n, err := testApp.LikePost(ctx, ann, gp, true)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("likes: %d", n)
	}
	_, err = testApp.AddComment(ctx, ann, gp, app.CommentIn{Body: "我也要 " + word("c")})
	noErr(t, err)
	// muted in the group: a like still, no comment
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_group_members SET muted_until = now() + interval '1 hour' WHERE group_id=$1 AND customer_id=$2`, gid, ann)
	noErr(t, err)
	_, err = testApp.AddComment(ctx, ann, gp, app.CommentIn{Body: "再来 " + word("c")})
	wantCode(t, err, "GROUP_CANT_SPEAK")
	home, err := testApp.GroupHomeOf(ctx, ann, gid, "zh")
	noErr(t, err)
	if !home.Muted || home.Counts.Group != 1 || home.Counts.Public != 1 {
		t.Fatalf("the home: %+v", home)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_group_members SET muted_until = NULL WHERE group_id=$1 AND customer_id=$2`, gid, ann)
	noErr(t, err)

	// ---- the home: both posts for a member, the newest first; none for one outside ----
	mo, err := testApp.GroupMomentsOf(ctx, ann, gid, "posts", 0, "zh")
	noErr(t, err)
	if ps := homePosts(mo); len(ps) != 2 || ps[0].ID != gp || ps[1].ID != pub || ps[0].Likes != 1 || ps[0].Comments != 1 ||
		mo.Items[0].Kind != "group" || mo.Items[1].Kind != "public" {
		t.Fatalf("the home's posts: %+v", mo.Items)
	}
	_, err = testApp.GroupHomeOf(ctx, bob, gid, "zh")
	wantCode(t, err, "NOT_MEMBER")
	_, err = testApp.GroupMomentsOf(ctx, bob, gid, "posts", 0, "zh")
	wantCode(t, err, "NOT_MEMBER")

	// the join page: the public posts, how many of the group's own
	info, err := testApp.GroupJoinInfoOf(ctx, code, bob)
	noErr(t, err)
	if info.Preview == nil || len(info.Preview.Posts) != 1 || info.Preview.Posts[0].ID != pub || info.Preview.GroupPosts != 1 {
		t.Fatalf("the join page: %+v", info.Preview)
	}

	// one who left sees it no more
	noErr(t, testApp.LeaveGroup(ctx, ann, gid))
	_, err = testApp.PostDetail(ctx, app.PostViewer{CustomerID: ann}, gp)
	wantCode(t, err, "POST_NOT_FOUND")
	_, err = testApp.GroupHomeOf(ctx, ann, gid, "zh")
	wantCode(t, err, "NOT_MEMBER")
}

// A group takes 3 of the store's own posts a day and is told of one; one
// with a coupon is one of the group's offers of the day.
func TestGroupPostQuota(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.OffersDay = 1 })
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	g1, _, _ := newGroup(t, s, owner, app.GroupIn{})
	g2, _, _ := newGroup(t, s, owner, app.GroupIn{})
	posts := func(gid int64) (n, told int) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM post_groups WHERE group_id=$1),
			(SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='post')`, gid).Scan(&n, &told))
		return
	}

	// one with a coupon: the group's one offer of the day
	_, err := groupPost(t, s, "群专享券 "+word("q"), app.PostIn{Cards: []app.CardRef{{K: "coupon", ID: claimBatch(t, s)}}}, g1)
	noErr(t, err)
	_, err = groupPost(t, s, "又一张券 "+word("q"), app.PostIn{Cards: []app.CardRef{{K: "coupon", ID: claimBatch(t, s)}}}, g1, g2)
	wantCode(t, err, "GROUP_NO_OFFERS")
	if n, _ := posts(g2); n != 0 {
		t.Fatal("none of it written")
	}
	// no offer: two more to the first, told in the second only once
	no := false
	_, err = groupPost(t, s, "新品 "+word("n"), app.PostIn{}, g1, g2)
	noErr(t, err)
	_, err = groupPost(t, s, "上新 "+word("n"), app.PostIn{Ping: &no}, g1, g2)
	noErr(t, err)
	if n, told := posts(g1); n != 3 || told != 1 {
		t.Fatalf("the first group: %d posts, told %d", n, told)
	}
	if n, told := posts(g2); n != 2 || told != 1 {
		t.Fatalf("the second group: %d posts, told %d", n, told)
	}
	_, err = groupPost(t, s, "第四条 "+word("n"), app.PostIn{}, g2, g1)
	wantCode(t, err, "GROUP_POSTS_DAY")
	_, err = groupPost(t, s, "第三条 "+word("n"), app.PostIn{}, g2)
	noErr(t, err)
	if n, told := posts(g2); n != 3 || told != 1 {
		t.Fatalf("the second group, told once a day: %d posts, told %d", n, told)
	}

	// another store's group, groups of two brands, a group dissolved: no
	other := newStore(t, false)
	og, _, _ := newGroup(t, other, userByLogin(t, other.ownerName), app.GroupIn{})
	_, err = groupPost(t, s, "别家的群 "+word("n"), app.PostIn{}, og)
	wantCode(t, err, "GROUP_UNKNOWN")
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_groups SET status='dissolved' WHERE id=$1`, g2)
	noErr(t, err)
	_, err = groupPost(t, s, "解散了 "+word("n"), app.PostIn{}, g2)
	wantCode(t, err, "GROUP_GONE")
	_, err = testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "x", Audience: "fans"}, uniq("k"))
	wantCode(t, err, "VALIDATION")
}

// A newcomer sees all the group's posts, the chat's pictures from three
// days before they came and all the posts' pictures (§7.6, §7.8, Q9);
// 晒单 are customers' public posts about the brand, of anyone.
func TestGroupHomeNewMember(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	groupRules(t, noQuiet)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob, cat := eater(t, s), eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	_, err := testApp.DB.Exec(ctx, `UPDATE chat_group_members SET joined_at = now() - interval '30 days' WHERE group_id=$1 AND customer_id=$2`, gid, ann)
	noErr(t, err)

	// two pictures in the chat: ten days ago and now
	chatPic := func(mark string) *app.GroupMsg {
		t.Helper()
		up, err := testApp.CustomerGroupImage(ctx, ann, gid, app.Upload{Data: append(append([]byte{}, tinyJPEG...), []byte(mark)...),
			By: app.UploadActor{Type: "customer", ID: ann}})
		noErr(t, err)
		m, err := testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "image", Image: up.Token})
		noErr(t, err)
		return m
	}
	old, recent := chatPic(word("o")), chatPic(word("r"))
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '10 days' WHERE id=$1`, old.ID)
	noErr(t, err)
	// a post to the group with a picture, ten days ago
	pic, err := testApp.AddImage(ctx, app.UploadActor{Type: "staff"}, s.branchID, tinyJPEG)
	noErr(t, err)
	gp, err := groupPost(t, s, "上周的新品 "+word("g"), app.PostIn{Media: []app.PostMedia{{T: "image", URL: pic, W: 800, H: 600}}}, gid)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '10 days', created_at = now() - interval '10 days' WHERE id=$1`, gp)
	noErr(t, err)
	// a customer's post about the brand, by one not in the group
	sd, err := customerPost(t, cat, s, "晒一晒 "+word("s"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET tag_brand_id = (SELECT id FROM brands WHERE branch_id=$2 ORDER BY id LIMIT 1) WHERE id=$1`, sd.ID, s.branchID)
	noErr(t, err)

	joinGroup(t, bob, code)
	mo, err := testApp.GroupMomentsOf(ctx, bob, gid, "posts", 0, "zh")
	noErr(t, err)
	if ps := homePosts(mo); len(ps) != 1 || ps[0].ID != gp {
		t.Fatalf("a newcomer sees the group's posts from before: %+v", mo.Items)
	}
	photos := func(cid int64) (chat []int64, posts []int64) {
		t.Helper()
		mo, err := testApp.GroupMomentsOf(ctx, cid, gid, "photos", 0, "zh")
		noErr(t, err)
		for _, ph := range mo.Photos {
			if ph.Seq != 0 {
				chat = append(chat, ph.Seq)
			} else {
				posts = append(posts, ph.Post)
			}
		}
		return
	}
	if c, ps := photos(bob); len(c) != 1 || c[0] != recent.Seq || len(ps) != 1 || ps[0] != gp {
		t.Fatalf("a newcomer's photos: chat %v, posts %v", c, ps)
	}
	if c, ps := photos(ann); len(c) != 2 || c[0] != recent.Seq || c[1] != old.Seq || len(ps) != 1 {
		t.Fatalf("an old member's photos: chat %v, posts %v", c, ps)
	}
	sh, err := testApp.GroupMomentsOf(ctx, bob, gid, "shaidan", 0, "zh")
	noErr(t, err)
	if len(sh.Posts) != 1 || sh.Posts[0].ID != sd.ID {
		t.Fatalf("晒单: %+v", sh.Posts)
	}
	home, err := testApp.GroupHomeOf(ctx, bob, gid, "zh")
	noErr(t, err)
	if home.Counts.Group != 1 || home.Counts.Public != 0 || home.Counts.Shaidan != 1 || home.Code != code || home.Group.Name == "" {
		t.Fatalf("the home's head: %+v", home)
	}
	_, err = testApp.GroupMomentsOf(ctx, bob, gid, "files", 0, "zh")
	wantCode(t, err, "VALIDATION")
}
