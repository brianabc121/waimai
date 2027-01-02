package app_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The plaza (docs/FEED_PLAZA_DESIGN.md, second part): cities, the stores'
// posts of the day, customers' posts, the city states and the country
// rules, the same again, blocking, people's pages, closing an account.

// plazaPlace is a country and a city no other test uses, far from any store.
type plazaPlace struct {
	cc, city string
	lat, lng float64
}

func newPlace(t *testing.T) plazaPlace {
	t.Helper()
	// fake countries (X?) so the rules of a country are the test's own; XK
	// is Kosovo, a real one with its own money (EUR, since #845): a home
	// there was priced in euros and TestR13BuildingPageCountsWhatItLists,
	// which looks for "$", failed one run in 26
	cc := fmt.Sprintf("X%c", 'A'+byte(seq.Add(1)%26))
	for app.CurrencyOf(cc) != "" {
		cc = fmt.Sprintf("X%c", 'A'+byte(seq.Add(1)%26))
	}
	// somewhere in the southern ocean, a new spot each run: old runs' stores stay in the database.
	// Away from the stores already in the country: an earlier test's city
	// 100 km off was in this one's circle and its jobs were counted here.
	p := plazaPlace{cc: cc, city: uniq("City")}
	for try := 0; ; try++ {
		p.lat, p.lng = -65+rand.Float64()*40, -175+rand.Float64()*50
		if !p.storesNear(t, cc) || try == 200 {
			break
		}
	}
	// The 26 codes come round again: a hot post an earlier test left in this
	// country, read in the whole of it, was in this test's feed as well.
	_, err := testApp.DB.Exec(context.Background(), `UPDATE posts SET reach_km = 0, reach_mode = 'auto'
		WHERE reach_km > 0 AND plaza_id IN (SELECT id FROM plazas WHERE country_code = $1)`, cc)
	noErr(t, err)
	// the country's rules as a new one's, but its cities merge only when a test says (docs/PLAZA_RADIUS_DESIGN.md §5.3)
	_, err = testApp.DB.Exec(context.Background(), `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0)
		ON CONFLICT (country_code) DO UPDATE SET mode='open', age_min=NULL, phone_prefix='', radius_km=100, merge_km=0`, cc)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	return p
}

// storesNear says whether a country has a store some 400 km around the place.
func (p plazaPlace) storesNear(t *testing.T, cc string) bool {
	t.Helper()
	var near bool
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM branches WHERE country_code=$1
		AND abs(lat - $2) < 4 AND abs(lng - $3) < 6)`, cc, p.lat, p.lng).Scan(&near))
	return near
}

// in puts a store in the place, open and listed in the mall.
func (p plazaPlace) in(t *testing.T, s *store, dLat float64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5,
		opened_at=coalesce(opened_at, now()), mall_listed=true, mall_hidden=false WHERE id=$1`, s.branchID, p.cc, p.city, p.lat+dLat, p.lng)
	noErr(t, err)
}

func (p plazaPlace) mode(t *testing.T, mode, prefix string) {
	t.Helper()
	noErr(t, testApp.SavePlazaCountry(context.Background(), adminActor(t), p.cc, app.PlazaCountryIn{Mode: mode, PhonePrefix: prefix}))
}

// plazaOf is the city of the plaza the store is in, open whatever its count.
func plazaOf(t *testing.T, s *store) int64 {
	t.Helper()
	ctx := context.Background()
	list, err := testApp.PlazaCities(ctx, 0, nil, "zh")
	noErr(t, err)
	_ = list
	var id int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT pc.plaza_id FROM branches b JOIN plaza_cities pc ON pc.country_code = upper(b.country_code)
		AND pc.province = b.province AND pc.city = b.city WHERE b.id=$1`, s.branchID).Scan(&id))
	return id
}

func feedIDs(t *testing.T, v app.PostViewer, plazaID int64, q app.PlazaQuery) []int64 {
	t.Helper()
	page, err := testApp.PlazaFeed(context.Background(), v, plazaID, q)
	noErr(t, err)
	var ids []int64
	for _, p := range page.Posts {
		ids = append(ids, p.ID)
	}
	return ids
}

func has(ids []int64, id int64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func plazaState(t *testing.T, postID int64) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT plaza FROM posts WHERE id=$1`, postID).Scan(&s))
	return s
}

// Cities come from the stores' addresses; one opens with three stores, or
// when the platform says; merged cities are one; a country closed has none.
func TestPlazaCities(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	admin := adminActor(t)
	p := newPlace(t)
	a1, a2 := newStore(t, false), newStore(t, false)
	p.in(t, a1, 0)
	p.in(t, a2, 0.01)
	id := plazaOf(t, a1)
	if plazaOf(t, a2) != id {
		t.Fatal("two stores of a city are in one city of the plaza")
	}
	city := func(at *app.LatLng) *app.PlazaCity {
		list, err := testApp.PlazaCities(ctx, 0, at, "zh")
		noErr(t, err)
		for _, c := range list.Countries {
			for _, x := range c.Cities {
				if x.ID == id {
					return &x
				}
			}
		}
		return nil
	}
	if c := city(nil); c == nil || c.Open || c.Stores != 2 || c.Mode != "open" {
		t.Fatalf("two stores: listed as coming soon, customers may write (the default): %+v", c)
	}
	a3 := newStore(t, false)
	p.in(t, a3, 0.02)
	if c := city(nil); c == nil || !c.Open {
		t.Fatalf("three stores open the city: %+v", c)
	}
	// named for one language: the only city of the addresses in it has that name too
	noErr(t, testApp.SavePlaza(ctx, admin, id, app.PlazaIn{Name: p.city, Names: map[string]string{"en": p.city, "th": "เมือง"}, Open: "auto"}))
	if l, err := testApp.PlazaCities(ctx, 0, &app.LatLng{p.lat, p.lng}, "th"); err != nil || l.Here == nil || l.Here.Name != "เมือง" || l.Here.City != p.city || l.Here.Stores != 3 {
		t.Fatalf("its name in Thai: %+v %v", l.Here, err)
	}
	// where the customer is: the city of the nearest store
	list, err := testApp.PlazaCities(ctx, 0, &app.LatLng{p.lat + 0.005, p.lng}, "en")
	noErr(t, err)
	if list.Current == nil || list.Current.ID != id || list.By != "position" {
		t.Fatalf("current city by position: %+v", list.Current)
	}
	// another city of the addresses, merged into this one under a Chinese name
	b := newStore(t, false)
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now() WHERE id=$1`,
		b.branchID, p.cc, p.city+"-2", p.lat+0.1, p.lng)
	noErr(t, err)
	other := plazaOf(t, b)
	if other == id {
		t.Fatal("another city of the addresses is a city of its own")
	}
	noErr(t, testApp.MergePlazas(ctx, admin, id, []int64{other}))
	if plazaOf(t, b) != id {
		t.Fatal("merged")
	}
	noErr(t, testApp.SavePlaza(ctx, admin, id, app.PlazaIn{Name: "大马尼拉", Names: map[string]string{"en": "Metro Manila"}, Open: "auto"}))
	if c := city(nil); c == nil || c.Name != "大马尼拉" || c.Stores != 4 {
		t.Fatalf("named and merged: %+v", c)
	}
	// each city of the addresses by its province with its own stores, the
	// busiest first; the plaza's name is none of theirs (§14.4)
	if c := city(nil); len(c.Spots) != 2 || c.Spots[0] != (app.PlazaSpot{Province: "P", City: p.city, Name: p.city, Stores: 3}) ||
		c.Spots[1] != (app.PlazaSpot{Province: "P", City: p.city + "-2", Name: p.city + "-2", Stores: 1}) {
		t.Fatalf("the cities of the addresses: %+v", c.Spots)
	}
	// the one the customer is in, by the nearest store
	list, err = testApp.PlazaCities(ctx, 0, &app.LatLng{p.lat + 0.101, p.lng}, "zh")
	noErr(t, err)
	if list.Here == nil || list.Here.City != p.city+"-2" || list.Current == nil || list.Current.ID != id || len(list.Current.Spots) != 2 {
		t.Fatalf("the city of the addresses they are in: %+v of %+v", list.Here, list.Current)
	}
	list, err = testApp.PlazaCities(ctx, 0, nil, "en")
	noErr(t, err)
	if list.Here != nil {
		t.Fatalf("nobody's position known: %+v", list.Here)
	}
	found := false
	for _, c := range list.Countries {
		for _, x := range c.Cities {
			found = found || x.ID == id && x.Name == "Metro Manila"
		}
	}
	if !found {
		t.Fatal("the English name")
	}
	// split one out again
	newID, err := testApp.SplitPlaza(ctx, admin, id, app.PlazaPlaceIn{Country: p.cc, Province: "P", City: p.city + "-2"})
	noErr(t, err)
	if plazaOf(t, b) != newID {
		t.Fatal("split")
	}
	// a country closed has no plaza
	p.mode(t, "closed", "")
	if c := city(nil); c != nil {
		t.Fatalf("closed country listed: %+v", c)
	}
	_, err = testApp.PlazaFeed(ctx, app.PostViewer{}, id, app.PlazaQuery{})
	wantCode(t, err, "PLAZA_CLOSED")
}

// A store's post goes to the plaza once a day, all its brands together; a
// new store's is held first; kept out, it stays on the store page.
func TestStorePostsInPlaza(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	admin := adminActor(t)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	plaza := plazaOf(t, s)
	br, err := testApp.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "第二品牌", Code: brandCode("PB"), Delivery: true, MallVisible: true})
	noErr(t, err)
	out, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "今天上新", BrandIDs: []int64{0, br.ID}}, uniq("k"))
	noErr(t, err)
	first, second := out.IDs[0], out.IDs[1]
	if plazaState(t, first) != "in" || plazaState(t, second) != "out" {
		t.Fatalf("one a store a day: %s %s", plazaState(t, first), plazaState(t, second))
	}
	no := false
	quiet, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "只在店铺页", Plaza: &no}, uniq("k"))
	noErr(t, err)
	if plazaState(t, quiet.IDs[0]) != "" {
		t.Fatal("not asked to go to the plaza")
	}
	ids := feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"})
	if !has(ids, first) || has(ids, second) || has(ids, quiet.IDs[0]) {
		t.Fatalf("the plaza shows the post of the day: %v", ids)
	}
	// deleted, the next one takes its place
	noErr(t, testApp.DeletePost(ctx, s.branchID, first))
	next := storePost(t, s, "补一条")
	if plazaState(t, next) != "in" {
		t.Fatal("the day's post was deleted: the next goes in")
	}

	// a new store's post is held before the plaza; kept, it goes in
	n := newStore(t, false)
	p.in(t, n, 0.02)
	_, err = testApp.DB.Exec(ctx, `UPDATE merchants SET source='self', reviewed_at=NULL, new_until=now() + interval '30 days'
		WHERE id = (SELECT merchant_id FROM branches WHERE id=$1)`, n.branchID)
	noErr(t, err)
	held := storePost(t, n, "新店开业")
	if plazaState(t, held) != "held" || postStatus(t, "post", held) != "published" {
		t.Fatal("a new store: out on its page, held before the plaza")
	}
	if has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), held) {
		t.Fatal("held is not in the plaza")
	}
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'
		AND 'plaza' = ANY(sources)`, held).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "keep"}))
	if plazaState(t, held) != "in" {
		t.Fatal("kept: in the plaza")
	}
	// "不进广场": out of the plaza, on the store page; the appeal puts it back
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "post", ID: held, Reason: "spam"}))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, held).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "out", Rule: 5}))
	if plazaState(t, held) != "out" || postStatus(t, "post", held) != "published" {
		t.Fatal("kept out of the plaza, still on the store page")
	}
	var act int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE kind='plaza_out' AND target_id=$1`, held).Scan(&act))
	noErr(t, testApp.Appeal(ctx, app.Reporter{BranchID: n.branchID}, act, app.AppealIn{Text: "是真的新店"}))
	noErr(t, testApp.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	if plazaState(t, held) != "in" {
		t.Fatal("overturned: back in the plaza")
	}
	// a store kept out of the plaza for a while: its posts leave the plaza, its page stays
	noErr(t, testApp.PausePlazaStore(ctx, admin, n.branchID, app.PausePlazaIn{Days: 7, Rule: 5}))
	if has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), held) {
		t.Fatal("a store kept out")
	}
	var pause int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE kind='plaza_pause' AND branch_id=$1`, n.branchID).Scan(&pause))
	list, err := testApp.AdminPlazas(ctx)
	noErr(t, err)
	listed := false
	for _, x := range list.Pauses {
		listed = listed || x.ID == pause && x.BranchID == n.branchID && x.Rule == 5
	}
	if !listed {
		t.Fatalf("the platform sees the store kept out: %+v", list.Pauses)
	}
	noErr(t, testApp.LiftPlazaPause(ctx, admin, pause))
	if !has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), held) {
		t.Fatal("lifted")
	}
}

// customerPost writes a customer's post where the store is.
func customerPost(t *testing.T, customerID int64, s *store, body string) (*app.SavedPost, error) {
	t.Helper()
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&lat, &lng))
	return testApp.CreateCustomerPost(context.Background(), customerID, app.CustomerPostIn{Body: body, Topic: "show", At: &app.LatLng{lat, lng}}, uniq("k"))
}

// Customers write where their country lets them, in the city they are in,
// about a store they ordered from; a new customer's first posts are held.
func TestCustomerPosts(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 1, 20 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	plaza := plazaOf(t, s)
	ann := eater(t, s)
	p.mode(t, "stores", "")
	_, err := customerPost(t, ann, s, "好吃")
	wantCode(t, err, "PLAZA_STORES_ONLY")
	p.mode(t, "open", "")
	first, err := customerPost(t, ann, s, "第一条晒单")
	noErr(t, err)
	if first.Status != "pending" {
		t.Fatalf("a new customer's first post is held: %s", first.Status)
	}
	if !has(feedIDs(t, app.PostViewer{CustomerID: ann}, plaza, app.PlazaQuery{Tab: "new"}), first.ID) ||
		has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), first.ID) {
		t.Fatal("held: its writer sees it, nobody else")
	}
	// held until the platform lets it out ("发言少于 N 条": the posts that went out)
	var firstCase int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, first.ID).Scan(&firstCase))
	noErr(t, testApp.DecideCase(ctx, adminActor(t), firstCase, app.DecideIn{Decision: "keep"}))
	second, err := customerPost(t, ann, s, "第二条")
	noErr(t, err)
	if second.Status != "published" || !has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), second.ID) {
		t.Fatal("then out straight away")
	}
	// a contact is taken out first
	_, err = customerPost(t, ann, s, "加我微信 abc12345")
	wantCode(t, err, "CONTACT_FOUND")
	// looking at a city they are not in: it goes where they are (PLAZA_RADIUS_DESIGN §7)
	other := newPlace(t)
	far := newStore(t, false)
	other.in(t, far, 0)
	away, err := testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "外地", Topic: "ask",
		At: &app.LatLng{p.lat, p.lng}, PlazaID: plazaOf(t, far)}, uniq("k"))
	noErr(t, err)
	if !has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), away.ID) ||
		has(feedIDs(t, app.PostViewer{}, plazaOf(t, far), app.PlazaQuery{Tab: "new"}), away.ID) {
		t.Fatal("written where they are, not in the city they look at")
	}

	// tagging a store: an order of their own, and its products
	var orderID int64
	var orderNo string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id, order_no FROM orders WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, ann).Scan(&orderID, &orderNo))
	orders, err := testApp.TagOrders(ctx, ann)
	noErr(t, err)
	if len(orders) == 0 || orders[0].OrderID != orderID || orders[0].OrderNo != orderNo || len(orders[0].Items) != 1 || orders[0].Items[0].ID != s.tea {
		t.Fatalf("orders to tag: %+v", orders)
	}
	tagged, err := testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "奶茶不错", Topic: "show", OrderNo: orderNo,
		Items: []int64{s.tea}}, uniq("k"))
	noErr(t, err)
	detail, err := testApp.PostDetail(ctx, app.PostViewer{Lang: "zh"}, tagged.ID)
	noErr(t, err)
	if detail.Tag == nil || len(detail.Tag.Items) != 1 || detail.Tag.Items[0].ID != s.tea || detail.Tag.Store.Slug == "" || detail.Topic != "show" {
		t.Fatalf("the store and \"同款\": %+v", detail.Tag)
	}
	bob := eater(t, s)
	_, err = testApp.CreateCustomerPost(ctx, bob, app.CustomerPostIn{Body: "别人的单", Topic: "show", OrderNo: orderNo}, uniq("k"))
	wantCode(t, err, "TAG_NOT_YOURS")
	_, err = testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "不是这单的", Topic: "show", OrderNo: orderNo,
		Items: []int64{s.chicken}}, uniq("k"))
	wantCode(t, err, "VALIDATION")

	// changed within 15 minutes; deleted at any time
	_, err = testApp.EditCustomerPost(ctx, ann, second.ID, app.CustomerPostIn{Body: "第二条（改）", Topic: "ask"})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET created_at = now() - interval '16 minutes' WHERE id=$1`, second.ID)
	noErr(t, err)
	_, err = testApp.EditCustomerPost(ctx, ann, second.ID, app.CustomerPostIn{Body: "太晚了", Topic: "ask"})
	wantCode(t, err, "EDIT_LATE")
	noErr(t, testApp.DeleteMyPost(ctx, ann, second.ID))
	if postStatus(t, "post", second.ID) != "deleted" {
		t.Fatal("deleted")
	}
	// the writer may take down a comment under their own post
	cm, err := testApp.AddComment(ctx, bob, tagged.ID, app.CommentIn{Body: "真的吗"})
	noErr(t, err)
	noErr(t, testApp.DeleteCommentOnMyPost(ctx, ann, cm.ID))
	if postStatus(t, "comment", cm.ID) != "deleted" {
		t.Fatal("the writer of the post took the comment down")
	}
	err = testApp.DeleteCommentOnMyPost(ctx, bob, cm.ID)
	wantCode(t, err, "COMMENT_NOT_FOUND")
}

// The country's rules, the city's state and the platform's switch (§12.4,
// §12.5, §13.3).
func TestPlazaStatesAndCountries(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	admin := adminActor(t)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	plaza := plazaOf(t, s)
	ann := eater(t, s)
	store := storePost(t, s, "店铺动态")
	// only numbers of the country write (Q28): posts and comments
	p.mode(t, "open", "+84")
	_, err := customerPost(t, ann, s, "越南")
	wantCode(t, err, "PLAZA_PHONE")
	_, err = testApp.AddComment(ctx, ann, store, app.CommentIn{Body: "评论"})
	wantCode(t, err, "PLAZA_PHONE")
	p.mode(t, "open", "")
	// an age above the platform's
	noErr(t, testApp.SavePlazaCountry(ctx, admin, p.cc, app.PlazaCountryIn{Mode: "open", AgeMin: 18}))
	_, err = customerPost(t, ann, s, "年龄")
	wantCode(t, err, "COMMUNITY_GATE")
	_, err = testApp.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true, AgeMin: 18})
	noErr(t, err)
	_, err = customerPost(t, ann, s, "满 18 了")
	noErr(t, err)
	// read-only: no customer writes; the stores' posts go on
	noErr(t, testApp.SetPlazaState(ctx, admin, plaza, app.PlazaStateIn{State: "readonly", Hours: 24}))
	_, err = customerPost(t, ann, s, "只读")
	wantCode(t, err, "PLAZA_READONLY")
	_, err = testApp.AddComment(ctx, ann, store, app.CommentIn{Body: "只读评论"})
	wantCode(t, err, "PLAZA_READONLY")
	storePost(t, s, "商家照常")
	// strict: held
	noErr(t, testApp.SetPlazaState(ctx, admin, plaza, app.PlazaStateIn{State: "strict"}))
	held, err := customerPost(t, ann, s, "严格")
	noErr(t, err)
	if held.Status != "pending" {
		t.Fatal("strict: everything held")
	}
	cm, err := testApp.AddComment(ctx, ann, store, app.CommentIn{Body: "严格评论"})
	noErr(t, err)
	if cm.Status != "pending" {
		t.Fatal("strict: comments held")
	}
	// slow: one post in 30 minutes
	noErr(t, testApp.SetPlazaState(ctx, admin, plaza, app.PlazaStateIn{State: "slow"}))
	bob := eater(t, s)
	_, err = testApp.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true, AgeMin: 18})
	noErr(t, err)
	_, err = customerPost(t, bob, s, "慢速第一条")
	noErr(t, err)
	_, err = customerPost(t, bob, s, "慢速")
	wantCode(t, err, "TOO_SOON")
	// a state for some hours is normal again after them
	_, err = testApp.DB.Exec(ctx, `UPDATE plazas SET state='readonly', state_until=now() - interval '1 minute' WHERE id=$1`, plaza)
	noErr(t, err)
	_, err = testApp.AddComment(ctx, ann, store, app.CommentIn{Body: "恢复了"})
	noErr(t, err)
	// the platform's switch: nobody writes
	noErr(t, testApp.SetCommunityPause(ctx, admin, true))
	t.Cleanup(func() { _ = testApp.SetCommunityPause(context.Background(), admin, false) })
	_, err = testApp.AddComment(ctx, eater(t, s), store, app.CommentIn{Body: "暂停"})
	wantCode(t, err, "COMMUNITY_PAUSED")
	// saving the settings does not turn it off
	r, err := testApp.CommunityRulesOf(ctx)
	noErr(t, err)
	r.Paused = false
	_, err = testApp.SaveCommunityRules(ctx, admin, r)
	noErr(t, err)
	if r, _ := testApp.CommunityRulesOf(ctx); !r.Paused {
		t.Fatal("the switch is turned off by itself only")
	}
	storePost(t, s, "暂停时商家照常")
	noErr(t, testApp.SetCommunityPause(ctx, admin, false))
}

// The same text a third time in a day is held as "疑似刷屏", and cleaned
// away in one go (§12.3); so is the same picture.
func TestSameAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	admin := adminActor(t)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	text := "全场五折快来" + word("x")
	var last *app.SavedPost
	for i := range 3 {
		out, err := customerPost(t, eater(t, s), s, text)
		noErr(t, err)
		if want := map[bool]string{true: "pending", false: "published"}[i == 2]; out.Status != want {
			t.Fatalf("post %d: %s", i+1, out.Status)
		}
		last = out
	}
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND 'dupe' = ANY(sources)`,
		last.ID).Scan(&caseID))
	n, err := testApp.CleanSame(ctx, admin, caseID, 5)
	noErr(t, err)
	if n != 3 || postStatus(t, "post", last.ID) != "removed" {
		t.Fatalf("cleaned %d", n)
	}

	// the same picture, saved again: blocks of grey of this run's own
	pic := func() []byte {
		var grey [9][8]uint8
		for i := range grey {
			for j := range grey[i] {
				grey[i][j] = uint8(rand.IntN(256))
			}
		}
		img := image.NewRGBA(image.Rect(0, 0, 90, 80))
		for y := range 80 {
			for x := range 90 {
				g := grey[x/10][y/10]
				img.Set(x, y, color.RGBA{g, g, g, 255})
			}
		}
		var b bytes.Buffer
		noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}))
		return b.Bytes()
	}()
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&lat, &lng))
	for i := range 3 {
		who := eater(t, s)
		ph, err := testApp.SavePostPhoto(ctx, who, app.Upload{Data: pic, By: app.UploadActor{Type: "customer", ID: who}}, 90, 80)
		noErr(t, err)
		out, err := testApp.CreateCustomerPost(ctx, who, app.CustomerPostIn{Body: fmt.Sprintf("图 %d %s", i, word("p")), Topic: "show",
			Photos: []app.PostPhoto{*ph}, At: &app.LatLng{lat, lng}}, uniq("k"))
		noErr(t, err)
		if want := map[bool]string{true: "pending", false: "published"}[i == 2]; out.Status != want {
			t.Fatalf("picture %d: %s", i+1, out.Status)
		}
		if i == 0 {
			// someone else's picture is not theirs to post
			_, err := testApp.CreateCustomerPost(ctx, eater(t, s), app.CustomerPostIn{Body: "偷图", Topic: "show",
				Photos: []app.PostPhoto{*ph}, At: &app.LatLng{lat, lng}}, uniq("k"))
			wantCode(t, err, "VALIDATION")
		}
	}
}

// Blocking hides each from the other, both ways, and the blocked cannot
// comment; a page shows what its owner allows; a reported name is reset.
func TestBlocksAndPages(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	admin := adminActor(t)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	ann, bob := eater(t, s), eater(t, s)
	post, err := customerPost(t, ann, s, "安的动态")
	noErr(t, err)
	me, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	bobMe, err := testApp.CommunityOf(ctx, bob)
	noErr(t, err)
	noErr(t, testApp.Block(ctx, ann, bobMe.Handle, true))
	if has(feedIDs(t, app.PostViewer{CustomerID: bob}, plaza, app.PlazaQuery{Tab: "new"}), post.ID) {
		t.Fatal("the blocked does not see the post")
	}
	_, err = testApp.PostDetail(ctx, app.PostViewer{CustomerID: bob}, post.ID)
	wantCode(t, err, "POST_NOT_FOUND")
	_, err = testApp.AddComment(ctx, bob, post.ID, app.CommentIn{Body: "看不到"})
	wantCode(t, err, "POST_NOT_FOUND")
	page, err := testApp.PersonPageOf(ctx, app.PostViewer{CustomerID: bob}, me.Handle, 0)
	noErr(t, err)
	if !page.Hidden || len(page.Grid) != 0 {
		t.Fatal("the page of one who blocked you shows nothing")
	}
	list, err := testApp.Blocks(ctx, ann)
	noErr(t, err)
	if len(list.People) != 1 || list.People[0].Handle != bobMe.Handle {
		t.Fatalf("the block list: %+v", list)
	}
	noErr(t, testApp.Block(ctx, ann, bobMe.Handle, false))
	if !has(feedIDs(t, app.PostViewer{CustomerID: bob}, plaza, app.PlazaQuery{Tab: "new"}), post.ID) {
		t.Fatal("block taken off")
	}
	// the page: everyone, the last 30 days, or only themselves; the posts stay in the plaza
	page, err = testApp.PersonPageOf(ctx, app.PostViewer{}, me.Handle, 0)
	noErr(t, err)
	if page.Hidden || len(page.Grid) != 1 || page.City == "" || len(page.Stores) != 0 {
		t.Fatalf("a page for everyone, the city shown, the stores not: %+v", page)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '40 days' WHERE id=$1`, post.ID)
	noErr(t, err)
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "month", ShowCity: false, ShowStores: true})
	noErr(t, err)
	page, err = testApp.PersonPageOf(ctx, app.PostViewer{}, me.Handle, 0)
	noErr(t, err)
	if len(page.Grid) != 0 || page.City != "" || len(page.Stores) != 1 {
		t.Fatalf("the last 30 days, no city, the stores: %+v", page)
	}
	mine, err := testApp.PersonPageOf(ctx, app.PostViewer{CustomerID: ann}, me.Handle, 0)
	noErr(t, err)
	if !mine.Mine || len(mine.Grid) != 1 {
		t.Fatal("their own page shows all")
	}
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "self"})
	noErr(t, err)
	page, err = testApp.PersonPageOf(ctx, app.PostViewer{}, me.Handle, 0)
	noErr(t, err)
	if !page.Hidden {
		t.Fatal("only themselves")
	}
	// "不看这家店"
	brand := storePost(t, s, "店铺")
	var brandID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT brand_id FROM posts WHERE id=$1`, brand).Scan(&brandID))
	noErr(t, testApp.HideBrand(ctx, bob, brandID, true))
	if has(feedIDs(t, app.PostViewer{CustomerID: bob}, plaza, app.PlazaQuery{Tab: "new"}), brand) {
		t.Fatal("a hidden store")
	}
	// a page reported: the name and picture are reset
	_, err = testApp.SaveNickname(ctx, ann, "坏名字"+word("n"))
	noErr(t, err)
	_, err = testApp.SaveNickname(ctx, ann, "又改"+word("n"))
	wantCode(t, err, "NAME_TOO_SOON")
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "person", Handle: me.Handle, Reason: "harass"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='person' AND target_id=$1 AND status='open'`, ann).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	var nick string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT nickname FROM customers WHERE id=$1`, ann).Scan(&nick))
	if !strings.HasPrefix(nick, "食客 ") {
		t.Fatalf("name reset: %q", nick)
	}
	if key, _ := lastMessage(t, ann); key != "community.removed.person" {
		t.Fatalf("told: %s", key)
	}
}

// Closing an account takes down what they wrote and frees the number.
func TestCloseAccount(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	ann := eater(t, s)
	post, err := customerPost(t, ann, s, "要注销了")
	noErr(t, err)
	store := storePost(t, s, "店铺")
	_, err = testApp.LikePost(ctx, ann, store, true)
	noErr(t, err)
	var phone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, ann).Scan(&phone))
	noErr(t, testApp.CloseAccount(ctx, ann, "注销"))
	if postStatus(t, "post", post.ID) != "deleted" {
		t.Fatal("their posts are taken down")
	}
	var likes int
	var closedPhone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT likes FROM posts WHERE id=$1`, store).Scan(&likes))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, ann).Scan(&closedPhone))
	if likes != 0 || closedPhone == phone {
		t.Fatalf("likes %d, phone %q", likes, closedPhone)
	}
	var free bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM customers WHERE phone=$1)`, phone).Scan(&free))
	if !free {
		t.Fatal("the number signs up again as a new account")
	}
	err = testApp.CloseAccount(ctx, ann, "注销")
	wantCode(t, err, "NOT_FOUND")
}

// Of six posts in a row at most three are stores' (Q6), and the stores'
// follow once the customers' run out.
func TestPlazaMix(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	p := newPlace(t)
	var stores []*store
	for i := range 6 {
		s := newStore(t, false)
		p.in(t, s, float64(i)*0.01)
		stores = append(stores, s)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, stores[0])
	var storeIDs []int64
	for _, s := range stores {
		storeIDs = append(storeIDs, storePost(t, s, "店铺 "+word("m")))
	}
	c1, err := customerPost(t, eater(t, stores[0]), stores[0], "顾客一 "+word("c"))
	noErr(t, err)
	c2, err := customerPost(t, eater(t, stores[1]), stores[1], "顾客二 "+word("c"))
	noErr(t, err)
	page, err := testApp.PlazaFeed(ctx, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	if len(page.Posts) != 8 {
		t.Fatalf("all eight: %d", len(page.Posts))
	}
	kinds := ""
	for _, x := range page.Posts {
		kinds += map[string]string{"brand": "S", "customer": "C"}[x.Author.Kind]
	}
	// newest first: the two customers' first, then three stores, then the rest of the stores
	if kinds != "CCSSSSSS" {
		t.Fatalf("order %s", kinds)
	}
	_ = c1
	_ = c2
	// with the stores' newest: no more than three of any six until the customers' run out
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '1 hour' WHERE id = ANY($1)`, []int64{c1.ID, c2.ID})
	noErr(t, err)
	page, err = testApp.PlazaFeed(ctx, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	kinds = ""
	for _, x := range page.Posts {
		kinds += map[string]string{"brand": "S", "customer": "C"}[x.Author.Kind]
	}
	if kinds != "SSSCCSSS" {
		t.Fatalf("order %s", kinds)
	}
	// "推荐" and the topics answer too (of the city's own: what other cities
	// of its country may send it is none of this test's)
	ownOnly(t, plaza)
	rec, err := testApp.PlazaFeed(ctx, app.PostViewer{}, plaza, app.PlazaQuery{At: &app.LatLng{p.lat, p.lng}})
	noErr(t, err)
	if len(rec.Posts) != 8 {
		t.Fatalf("推荐: %d", len(rec.Posts))
	}
	if ids := feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Topic: "store"}); len(ids) != 6 {
		t.Fatalf("商家动态: %v", ids)
	}
	if ids := feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Topic: "show"}); len(ids) != 2 {
		t.Fatalf("晒单: %v", ids)
	}
	if ids := feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Q: "顾客一"}); len(ids) != 1 || ids[0] != c1.ID {
		t.Fatalf("search: %v", ids)
	}
	_ = storeIDs
}
