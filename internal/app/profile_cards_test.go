package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Tapping a picture (docs/PROFILE_MOMENTS_DESIGN.md, first batch): the
// cards of a customer and of a store, the cover and the line of a page.

// photoPost writes a customer's post with one of their pictures.
func photoPost(t *testing.T, customerID int64, s *store, body string) (*app.SavedPost, string) {
	t.Helper()
	ctx := context.Background()
	ph, err := testApp.SavePostPhoto(ctx, customerID, app.Upload{Data: smallJPEG(t)}, 8, 8)
	noErr(t, err)
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&lat, &lng))
	out, err := testApp.CreateCustomerPost(ctx, customerID, app.CustomerPostIn{Body: body, Photos: []app.PostPhoto{*ph}, Topic: "show",
		At: &app.LatLng{lat, lng}}, uniq("k"))
	noErr(t, err)
	return out, ph.URL
}

// A customer's card shows what their page shows anyone: the last posts as
// squares, the city, the line; the last 30 days, nothing when only
// themselves or blocked; opened in a group, whether they are in it and
// hidden there, told to its members only.
func TestPersonCard(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	groupRules(t, nil)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	ann, bob := eater(t, s), eater(t, s)
	me, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	bobMe, err := testApp.CommunityOf(ctx, bob)
	noErr(t, err)

	// a word of its own: the same words thrice a day wait for review
	w := word("w")
	text, err := customerPost(t, ann, s, "  今天   的晚饭\n很好吃 "+w+"  ")
	noErr(t, err)
	pic, url := photoPost(t, ann, s, "带图的动态")
	for range 3 {
		_, err := customerPost(t, ann, s, "又一条")
		noErr(t, err)
	}
	card, err := testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, 0)
	noErr(t, err)
	if card.Hidden || card.Posts != 5 || len(card.Thumbs) != 4 || card.City == "" || card.Mine || card.Member {
		t.Fatalf("a card for everyone: %+v", card)
	}
	// the newest first: the two "又一条" and the picture, the text one left out
	if card.Thumbs[3].ID != pic.ID || card.Thumbs[3].T != "image" || card.Thumbs[3].URL != url || card.Thumbs[0].T != "text" ||
		card.Thumbs[0].Text != "又一条" {
		t.Fatalf("squares: %+v", card.Thumbs)
	}
	// a post of words: its start, the spaces made one
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() + interval '1 minute' WHERE id=$1`, text.ID)
	noErr(t, err)
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, 0)
	noErr(t, err)
	if card.Thumbs[0].ID != text.ID || card.Thumbs[0].Text != "今天 的晚饭 很好吃 "+w {
		t.Fatalf("words: %+v", card.Thumbs[0])
	}
	mine, err := testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: ann}, me.Handle, 0)
	noErr(t, err)
	if !mine.Mine || mine.Posts != 5 {
		t.Fatalf("their own: %+v", mine)
	}

	// the last 30 days; no city
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '40 days' WHERE customer_id=$1 AND id <> $2`, ann, pic.ID)
	noErr(t, err)
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "month", ShowCity: false})
	noErr(t, err)
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{}, me.Handle, 0)
	noErr(t, err)
	if card.Visibility != "month" || card.Posts != 1 || len(card.Thumbs) != 1 || card.City != "" {
		t.Fatalf("the last 30 days: %+v", card)
	}
	mine, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: ann}, me.Handle, 0)
	noErr(t, err)
	if mine.Visibility != "" || mine.Posts != 5 || mine.City == "" {
		t.Fatalf("their own, all of it: %+v", mine)
	}

	// only themselves: the line stays, nothing of the posts
	bio := "爱吃辣" + word("b")[:4]
	_, err = testApp.SaveLook(ctx, ann, app.Look{Bio: &bio})
	noErr(t, err)
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "self", ShowCity: true})
	noErr(t, err)
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, 0)
	noErr(t, err)
	if !card.Hidden || card.Posts != 0 || len(card.Thumbs) != 0 || card.City != "" || card.Bio != bio {
		t.Fatalf("only themselves: %+v", card)
	}
	// blocked, either way: not even the line
	noErr(t, testApp.Block(ctx, ann, bobMe.Handle, true))
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, 0)
	noErr(t, err)
	if !card.Hidden || card.Bio != "" || card.Blocked {
		t.Fatalf("blocked by them: %+v", card)
	}
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: ann}, bobMe.Handle, 0)
	noErr(t, err)
	if !card.Hidden || !card.Blocked {
		t.Fatalf("one they blocked: %+v", card)
	}
	noErr(t, testApp.Block(ctx, ann, bobMe.Handle, false))
	_, err = testApp.PersonCardOf(ctx, app.PostViewer{}, "nobody"+word("h"), 0)
	wantCode(t, err, "PERSON_NOT_FOUND")

	// in a group: told to its members only
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	joinGroup(t, ann, code)
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, gid)
	noErr(t, err)
	if card.Member {
		t.Fatal("not told to one outside the group")
	}
	joinGroup(t, bob, code)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO chat_group_hides (group_id, customer_id, hidden_id) VALUES ($1,$2,$3)`, gid, bob, ann)
	noErr(t, err)
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, gid)
	noErr(t, err)
	if !card.Member || !card.HiddenHere {
		t.Fatalf("in the group, hidden there: %+v", card)
	}
	noErr(t, testApp.UnhideInGroup(ctx, bob, gid, me.Handle))
	card, err = testApp.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, gid)
	noErr(t, err)
	if !card.Member || card.HiddenHere {
		t.Fatalf("shown again: %+v", card)
	}
}

// The line: 30 characters, the word list, 3 changes in 7 days; the cover:
// one of their own pictures. The model reads what changed; a page taken
// down loses both, and the line cannot change for 7 days; the cover's
// picture is not cleaned away.
func TestSaveLook(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	s := newStore(t, false)
	ann, bob := eater(t, s), eater(t, s)
	me, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	if me.BioLeft != 3 || me.Bio != "" || me.Cover != "" {
		t.Fatalf("a new page: %+v", me)
	}
	str := func(v string) *string { return &v }

	_, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str(strings.Repeat("长", 31))})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str("加我 0917 123 4567")})
	wantCode(t, err, "CONTACT_FOUND")
	// 30 characters, the spaces made one; the same again is no change
	got, err := testApp.SaveLook(ctx, ann, app.Look{Bio: str("  " + strings.Repeat("好", 15) + "   " + strings.Repeat("吃", 14) + " ")})
	noErr(t, err)
	if got.Bio != strings.Repeat("好", 15)+" "+strings.Repeat("吃", 14) || got.BioLeft != 2 {
		t.Fatalf("saved: %+v", got)
	}
	got, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str(got.Bio)})
	noErr(t, err)
	if got.BioLeft != 2 {
		t.Fatalf("the same line is no change: %+v", got)
	}
	for _, b := range []string{"第二次", "第三次"} {
		got, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str(b)})
		noErr(t, err)
	}
	if got.BioLeft != 0 {
		t.Fatalf("none left: %+v", got)
	}
	_, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str("第四次")})
	wantCode(t, err, "BIO_TOO_SOON")
	// a week on, three again
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET bio_at = now() - interval '8 days' WHERE customer_id=$1`, ann)
	noErr(t, err)
	got, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str("可疑测试 的签名")})
	noErr(t, err)
	if got.BioLeft != 2 {
		t.Fatalf("a week on: %+v", got)
	}

	// the cover: their own picture, not another's, not any address
	_, err = testApp.SaveLook(ctx, ann, app.Look{Cover: str("https://example.com/a.jpg")})
	wantCode(t, err, "VALIDATION")
	theirs, err := testApp.SavePostPhoto(ctx, bob, app.Upload{Data: smallJPEG(t)}, 8, 8)
	noErr(t, err)
	_, err = testApp.SaveLook(ctx, ann, app.Look{Cover: &theirs.URL})
	wantCode(t, err, "VALIDATION")
	own, err := testApp.SavePostPhoto(ctx, ann, app.Upload{Data: smallJPEG(t)}, 8, 8)
	noErr(t, err)
	got, err = testApp.SaveLook(ctx, ann, app.Look{Cover: &own.URL})
	noErr(t, err)
	if got.Cover != own.URL || got.BioLeft != 2 {
		t.Fatalf("the cover, the line's count kept: %+v", got)
	}
	page, err := testApp.PersonPageOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, 0)
	noErr(t, err)
	if page.Cover != own.URL || page.Bio != "可疑测试 的签名" {
		t.Fatalf("on the page: %+v", page)
	}

	// the model doubts the line: the page goes to the platform's queue
	noErr(t, testApp.RunJobs(ctx))
	var caseID int64
	var verdict string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id, ai_verdict FROM moderation_cases WHERE target_kind='person' AND target_id=$1 AND status='open'`,
		ann).Scan(&caseID, &verdict))
	if verdict == "" || verdict == "pass" {
		t.Fatalf("the model's word: %q", verdict)
	}
	// a week old, the cover's picture stays; the other is cleaned away
	_, err = testApp.DB.Exec(ctx, `UPDATE post_photos SET created_at = now() - interval '8 days' WHERE customer_id = ANY($1)`, []int64{ann, bob})
	noErr(t, err)
	_, err = testApp.PostPicturesClean(ctx)
	noErr(t, err)
	var left []string
	rows, err := testApp.DB.Query(ctx, `SELECT token FROM post_photos WHERE customer_id = ANY($1)`, []int64{ann, bob})
	noErr(t, err)
	for rows.Next() {
		var tok string
		noErr(t, rows.Scan(&tok))
		left = append(left, tok)
	}
	noErr(t, rows.Err())
	if len(left) != 1 || !strings.HasSuffix(own.URL, left[0]) {
		t.Fatalf("pictures left: %v", left)
	}

	// taken down: no cover, no line, and no new line for 7 days
	noErr(t, testApp.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	got, err = testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	if got.Bio != "" || got.Cover != "" || got.BioLeft != 0 {
		t.Fatalf("taken down: %+v", got)
	}
	_, err = testApp.SaveLook(ctx, ann, app.Look{Bio: str("新的")})
	wantCode(t, err, "BIO_TOO_SOON")
	// a cover may go back up, and is read again
	got, err = testApp.SaveLook(ctx, ann, app.Look{Cover: &own.URL})
	noErr(t, err)
	if got.Cover != own.URL {
		t.Fatalf("a cover again: %+v", got)
	}

	// muted: nothing changes
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = now() + interval '1 day' WHERE customer_id=$1`, bob)
	noErr(t, err)
	_, err = testApp.SaveLook(ctx, bob, app.Look{Bio: str("禁言中")})
	wantCode(t, err, "MUTED")
}

// A store's card: its brand, open or not, its rating, how far, its last
// posts, and its fans' group, the one the reader is in.
func TestStoreCard(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	groupRules(t, nil)
	s := newStore(t, false)
	newPlace(t).in(t, s, 0)
	ann := eater(t, s)
	card, err := testApp.StoreCardOf(ctx, s.slug, 0, app.PostViewer{CustomerID: ann}, nil)
	noErr(t, err)
	if card.BrandID == 0 || card.Store.Name == "" || card.Posts != 0 || len(card.Thumbs) != 0 || card.Km != nil || card.Group != nil {
		t.Fatalf("a store with nothing yet: %+v", card)
	}
	first := storePost(t, s, "第一条")
	for range 4 {
		storePost(t, s, "上新")
	}
	owner := userByLogin(t, s.ownerName)
	gid, brandCode, code := newGroup(t, s, owner, app.GroupIn{})
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&lat, &lng))
	card, err = testApp.StoreCardOf(ctx, s.slug, card.BrandID, app.PostViewer{CustomerID: ann}, &app.LatLng{lat + 0.009, lng})
	noErr(t, err)
	if card.Posts != 5 || len(card.Thumbs) != 4 || card.Thumbs[0].T != "text" || card.Thumbs[0].Text != "上新" {
		t.Fatalf("its posts: %+v", card)
	}
	if card.Km == nil || *card.Km != 1 {
		t.Fatalf("1 km: %v", card.Km)
	}
	// the brand's code: whoever comes by it is put in a group with room
	if card.Group == nil || card.Group.Code != brandCode || card.Group.Mine != 0 {
		t.Fatalf("its group: %+v", card.Group)
	}
	joinGroup(t, ann, code)
	card, err = testApp.StoreCardOf(ctx, s.slug, 0, app.PostViewer{CustomerID: ann}, nil)
	noErr(t, err)
	if card.Group == nil || card.Group.Mine != gid {
		t.Fatalf("the group they are in: %+v", card.Group)
	}
	// pinned first
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET pinned_at = now() WHERE id=$1`, first)
	noErr(t, err)
	card, err = testApp.StoreCardOf(ctx, s.slug, 0, app.PostViewer{}, nil)
	noErr(t, err)
	if card.Thumbs[0].ID != first {
		t.Fatalf("pinned first: %+v", card.Thumbs)
	}
	_, err = testApp.StoreCardOf(ctx, s.slug, card.BrandID+1_000_000, app.PostViewer{}, nil)
	wantCode(t, err, "BRAND_UNKNOWN")
}
