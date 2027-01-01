package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 黄页第二批① (docs/YELLOW_PAGES_DESIGN.md §11, HY37, HY41, HY44–HY49):
// a store's own entry kept from its shop, what the store adds, its extra
// entries, the one someone else listed of it made one with its own, what
// its entries brought.

// ypStore is the city's first store, a restaurant with a number, in the
// directory.
func ypStore(t *testing.T, c *meetupCity) (*app.StoreYpPage, *app.StoreYp) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET business_type='full', phone=$2, name=$3, address='Jupiter St 1, Makati' WHERE id=$1`,
		c.s.branchID, ypNumber(), "川味小馆 "+wordOf("s", 4))
	noErr(t, err)
	page, err := testApp.StoreYps(ctx, c.s.branchID)
	noErr(t, err)
	for _, e := range page.Entries {
		if e.Auto {
			return page, e
		}
	}
	t.Fatalf("no entry of its own: %+v", page)
	return nil, nil
}

func storeYpOf(t *testing.T, branchID int64, code string) *app.StoreYp {
	t.Helper()
	page, err := testApp.StoreYps(context.Background(), branchID)
	noErr(t, err)
	for _, e := range page.Entries {
		if e.Code == code {
			return e
		}
	}
	return nil
}

func ypErrDetails(t *testing.T, err error) map[string]any {
	t.Helper()
	var e *app.Error
	if !errors.As(err, &e) {
		t.Fatalf("want an app error, got %v", err)
	}
	d, _ := e.Details.(map[string]any)
	return d
}

// A store that opened has one entry a brand, from its shop: its name,
// address, hours, number, its page in the mall; its post is the brand's
// and out of its feed; it follows the shop, paused when the shop is,
// folded while the store is closed (HY37, HY44, HY45).
func TestYpStoreEntry(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	s := c.s
	page, own := ypStore(t, c)
	if !page.Open || page.Mode != "open" || page.ExtrasMax != 3 || len(page.Brands) != 1 {
		t.Fatalf("the page: %+v", page)
	}
	if own.Category != "chinese-restaurant" || own.State != "live" || own.PostID == 0 || len(own.Phones) != 1 ||
		!slices.Contains(own.Marks, "store") || own.Hours.Mode != "24h" {
		t.Fatalf("its own entry: %+v", own)
	}
	// once: a second look makes no other
	again, err := testApp.StoreYps(ctx, s.branchID)
	noErr(t, err)
	if len(again.Entries) != 1 {
		t.Fatalf("one a brand: %+v", again.Entries)
	}
	reader := old(t)
	card := ypListed(t, app.YpQuery{Viewer: reader, PlazaID: c.plaza, Category: "chinese-restaurant"}, own.Code)
	if card == nil || card.Store == "" || card.Open.State != "open" {
		t.Fatalf("its card: %+v", card)
	}
	yp, err := testApp.YpByCode(ctx, reader, own.Code, "zh", nil)
	noErr(t, err)
	if yp.Name != own.Name || yp.Address != "Jupiter St 1, Makati" || yp.Post == nil {
		t.Fatalf("its page: %+v", yp)
	}
	// its post is the entry's, not the store's feed's
	posts, err := testApp.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	for _, p := range posts.Posts {
		if p.ID == own.PostID {
			t.Fatal("the entry's post in the store's posts")
		}
	}
	feed, err := testApp.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	for _, p := range feed.Posts {
		if p.ID == own.PostID {
			t.Fatal("the entry's post in the store's feed")
		}
	}

	// what the store adds; its name stays the shop's
	noErr(t, testApp.SetStoreYp(ctx, s.branchID, 0, own.Code, app.StoreYpIn{Name: "别的名字", Category: "chinese-restaurant",
		Tagline: "正宗川味二十年", Langs: []string{"zh", "en"}, PriceNote: "人均 300", Messengers: map[string]string{"wechat": "chuanwei88"}}))
	got := storeYpOf(t, s.branchID, own.Code)
	if got.Name != own.Name || got.Tagline != "正宗川味二十年" || len(got.Langs) != 2 || got.Messenger["wechat"] != "chuanwei88" {
		t.Fatalf("after the store's words: %+v", got)
	}
	// the shop's name, number and hours change: so does the entry
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET name=$2, open_time='10:00', close_time='22:00' WHERE id=$1`, s.branchID, "新川味 "+wordOf("n", 4))
	noErr(t, err)
	got = storeYpOf(t, s.branchID, own.Code)
	if got.Name == own.Name || got.Hours.Mode != "week" || got.Tagline != "正宗川味二十年" {
		t.Fatalf("after the shop changed: %+v", got)
	}
	// paused: the card says so
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET paused=true WHERE id=$1`, s.branchID)
	noErr(t, err)
	if got = storeYpOf(t, s.branchID, own.Code); !got.Paused {
		t.Fatalf("paused: %+v", got)
	}
	if card = ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, own.Code); card == nil || card.Open.State != "paused" {
		t.Fatalf("a paused store's card: %+v", card)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET paused=false WHERE id=$1`, s.branchID)
	noErr(t, err)
	// closed (back to 筹备中): folded, out of the lists; open again: back
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET opened_at=NULL WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	var st, why string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status, fold_why FROM yp_entries WHERE code=$1`, own.Code).Scan(&st, &why))
	if st != "folded" || why != "store" {
		t.Fatalf("a closed store's entry: %s %s", st, why)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, own.Code) != nil {
		t.Fatal("listed while the store is closed")
	}
	if _, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味宴会", Category: "catering"},
		uniq("k")); ypCode(t, err) != "YP_STORE_NOT_OPEN" {
		t.Fatalf("a closed store lists: %v", err)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET opened_at=now() WHERE id=$1`, s.branchID)
	noErr(t, err)
	if got = storeYpOf(t, s.branchID, own.Code); got.State != "live" {
		t.Fatalf("open again: %+v", got)
	}
	// switched off by the store, and on
	noErr(t, testApp.PauseStoreYp(ctx, s.branchID, 0, own.Code, true))
	if got = storeYpOf(t, s.branchID, own.Code); got.State != "paused" {
		t.Fatalf("switched off: %+v", got)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, own.Code) != nil {
		t.Fatal("listed while switched off")
	}
	noErr(t, testApp.PauseStoreYp(ctx, s.branchID, 0, own.Code, false))
	if err := testApp.DeleteStoreYp(ctx, s.branchID, 0, own.Code); ypCode(t, err) != "YP_STORE_OWN" {
		t.Fatalf("the brand's own deleted: %v", err)
	}
	// another store's entry is none of this one's
	if err := testApp.PauseStoreYp(ctx, c.stores[1].branchID, 0, own.Code, true); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("another store's: %v", err)
	}
}

// A brand lists up to three more of the same shop, each of another
// category, with its own name and words, the shop's address and number
// (HY25); deleted, not only switched off (HY45).
func TestYpStoreExtras(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	s := c.s
	_, own := ypStore(t, c)
	in := app.StoreYpIn{BrandID: own.BrandID, Name: "川味宴会外烩", Category: "catering", Tagline: "公司年会、生日宴，50 人起"}
	key := uniq("k")
	ex, err := testApp.CreateStoreYp(ctx, s.branchID, 0, in, key)
	noErr(t, err)
	if ex.Status != "live" || ex.Code == own.Code {
		t.Fatalf("an extra entry: %+v", ex)
	}
	// the same press again is the same entry
	again, err := testApp.CreateStoreYp(ctx, s.branchID, 0, in, key)
	noErr(t, err)
	if again.Code != ex.Code {
		t.Fatalf("pressed twice: %s %s", ex.Code, again.Code)
	}
	yp, err := testApp.YpByCode(ctx, old(t), ex.Code, "zh", nil)
	noErr(t, err)
	if yp.Name != "川味宴会外烩" || yp.Address != "Jupiter St 1, Makati" || yp.Category.Slug != "catering" {
		t.Fatalf("its page: %+v", yp)
	}
	// it keeps its name when the shop's changes
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET name=$2, address='Mars St 9, Makati' WHERE id=$1`, s.branchID, "改名 "+wordOf("n", 4))
	noErr(t, err)
	got := storeYpOf(t, s.branchID, ex.Code)
	if got.Name != "川味宴会外烩" || got.Address != "Mars St 9, Makati" {
		t.Fatalf("after the shop changed: %+v", got)
	}
	// each of another category
	for _, cat := range []string{"chinese-restaurant", "catering"} {
		if _, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "又一个 " + cat, Category: cat},
			uniq("k")); ypCode(t, err) != "YP_STORE_SAME_CATEGORY" {
			t.Fatalf("a second of %s: %v", cat, err)
		}
	}
	for _, cat := range []string{"food-wholesale", "bakery"} {
		_, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味 " + cat, Category: cat}, uniq("k"))
		noErr(t, err)
	}
	_, err = testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味奶茶", Category: "tea-coffee"}, uniq("k"))
	if ypCode(t, err) != "YP_STORE_EXTRAS" || ypErrDetails(t, err)["max"] != 3 {
		t.Fatalf("a fourth: %v", err)
	}
	if _, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: 999999999, Name: "没有的品牌", Category: "tea-coffee"},
		uniq("k")); ypCode(t, err) != "BRAND_UNKNOWN" {
		t.Fatalf("no such brand: %v", err)
	}
	page, err := testApp.StoreYps(ctx, s.branchID)
	noErr(t, err)
	if len(page.Entries) != 4 || page.Brands[0].Extras != 3 || !page.Entries[0].Auto {
		t.Fatalf("the page: %+v", page)
	}
	// deleted: its post goes too, and the brand may list another
	noErr(t, testApp.DeleteStoreYp(ctx, s.branchID, 0, ex.Code))
	if postStatus(t, "post", ex.PostID) != "deleted" {
		t.Fatal("its post stays")
	}
	if _, err := testApp.YpByCode(ctx, 0, ex.Code, "zh", nil); err == nil {
		t.Fatal("a deleted entry's page")
	}
	// a held category is looked at first, a store's as anyone's (HY38)
	held, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味签证咨询", Category: "visa"}, uniq("k"))
	noErr(t, err)
	if held.Status != "review" || postStatus(t, "post", held.PostID) != "pending" {
		t.Fatalf("a held category: %+v", held)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "visa"}, held.Code) != nil {
		t.Fatal("listed before it was looked at")
	}
}

// The platform says which category a shop of each kind goes in (HY59):
// every business type and mall category is on the map, a top category or
// one only it lists is not one to put them in, the default always has one.
func TestYpStoreMap(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	list, err := testApp.YpStoreMap(ctx)
	noErr(t, err)
	at := func(src string) string {
		for _, m := range list {
			if m.Source == src {
				return m.Category
			}
		}
		return "?"
	}
	if at("type:full") != "chinese-restaurant" || at("cat:drinks") != "tea-coffee" || at("default") != "other-business" || at("type:other") != "?" {
		t.Fatalf("the map: %+v", list)
	}
	noErr(t, testApp.SetYpStoreMap(ctx, admin, "type:full", "hotpot-bbq"))
	t.Cleanup(func() {
		noErr(t, testApp.SetYpStoreMap(context.Background(), admin, "type:full", "chinese-restaurant"))
	})
	c := ypCity(t)
	_, own := ypStore(t, c)
	if own.Category != "hotpot-bbq" {
		t.Fatalf("by the map: %+v", own)
	}
	if list, err = testApp.YpStoreMap(ctx); err != nil || at("type:full") != "hotpot-bbq" {
		t.Fatalf("after: %v %+v", err, list)
	}
	if err := testApp.SetYpStoreMap(ctx, admin, "type:full", "food"); ypCode(t, err) != "YP_CATEGORY" {
		t.Fatalf("a top category: %v", err)
	}
	if err := testApp.SetYpStoreMap(ctx, admin, "type:full", "embassy"); ypCode(t, err) != "YP_CATEGORY" {
		t.Fatalf("one only the platform lists: %v", err)
	}
	if err := testApp.SetYpStoreMap(ctx, admin, "default", ""); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("the default with none: %v", err)
	}
	if err := testApp.SetYpStoreMap(ctx, admin, "nope", "bakery"); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("no such source: %v", err)
	}
}

// An entry someone else listed of the shop is the store's to make one with
// its own: by the number, by the door with a name like the shop's, or one
// its own staff listed; the recommendations and talk join the brand's
// entry, what the shop does not say comes from the other, the other's link
// leads to the brand's and the one who listed it is thanked (HY41).
func TestYpStoreClaim(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	s := c.s
	_, own := ypStore(t, c)
	var phone string
	var at app.LatLng
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone, lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&phone, &at[0], &at[1]))

	// a neighbour lists the shop with its number, and words the store has not given
	neighbour := old(t)
	rec, err := c.ypShop(t, neighbour, func(in *app.YpIn) {
		in.Own, in.Phones, in.Name = false, []string{phone}, "川味馆子 "+wordOf("r", 4)
	})
	noErr(t, err)
	fan, talker := old(t), old(t)
	_, err = testApp.LikePost(ctx, fan, rec.PostID, true)
	noErr(t, err)
	_, err = testApp.LikePost(ctx, talker, own.PostID, true)
	noErr(t, err)
	_, err = testApp.AddComment(ctx, talker, rec.PostID, app.CommentIn{Body: "老板换人了吗？味道还是一样好 " + wordOf("c", 6)})
	noErr(t, err)

	// one by the door, named like the shop, with another number
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET name=$2 WHERE id=$1`, s.branchID, "Sichuan House "+wordOf("h", 4))
	noErr(t, err)
	var shopName string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, s.branchID).Scan(&shopName))
	near, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own, in.Name, in.At = false, shopName+" Makati", &at })
	noErr(t, err)
	// one far off with another name and number: not the shop's
	far, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own, in.Name = false, "Golden Noodle "+wordOf("g", 4) })
	noErr(t, err)
	// one a customer listed of their own business is theirs, not to be taken
	theirs, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Phones = []string{phone} })
	noErr(t, err)

	list, err := testApp.StoreYpClaimables(ctx, s.branchID, own.BrandID)
	noErr(t, err)
	why := map[string]string{}
	for _, e := range list {
		why[e.Code] = e.Why
	}
	if why[rec.Code] != "phone" || why[near.Code] != "near" || why[far.Code] != "" || why[theirs.Code] != "" {
		t.Fatalf("what it may claim: %+v", list)
	}
	if list[0].Code != rec.Code || list[0].Recs != 1 {
		t.Fatalf("by the number first, with its recommendations: %+v", list)
	}
	staff := s.staff.ID
	for _, code := range []string{far.Code, theirs.Code} {
		if _, err := testApp.ClaimYpForStore(ctx, s.branchID, staff, own.BrandID, code); ypCode(t, err) != "YP_CLAIM_NOT_SHOP" {
			t.Fatalf("claimed %s: %v", code, err)
		}
	}
	if _, err := testApp.ClaimYpForStore(ctx, c.stores[1].branchID, staff, own.BrandID, rec.Code); err == nil {
		t.Fatal("claimed by another store for this one's brand")
	}

	got, err := testApp.ClaimYpForStore(ctx, s.branchID, staff, own.BrandID, rec.Code)
	noErr(t, err)
	if got.Code != own.Code || got.PostID != own.PostID {
		t.Fatalf("made one with: %+v", got)
	}
	after := storeYpOf(t, s.branchID, own.Code)
	if after.Recs != 2 || after.Comments != 1 || after.Tagline != "正宗川味" || after.Intro != "水煮鱼、回锅肉，二十年老店" ||
		after.Name != shopName || len(after.Phones) != 1 {
		t.Fatalf("the brand's entry after: %+v", after)
	}
	if storeYpOf(t, s.branchID, rec.Code) != nil {
		t.Fatal("the claimed one is still the store's own")
	}
	if _, err := testApp.YpByCode(ctx, old(t), rec.Code, "zh", nil); ypCode(t, err) != "YP_MERGED" || ypErrDetails(t, err)["code"] != own.Code {
		t.Fatalf("the old link: %v", err)
	}
	if postStatus(t, "post", rec.PostID) != "deleted" {
		t.Fatal("the other's post stays")
	}
	var told int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='yp.claimed' AND link=$2`,
		neighbour, "/directory/"+own.Code).Scan(&told))
	if told != 1 {
		t.Fatalf("the one who listed it told %d times", told)
	}
	// once only
	if _, err := testApp.ClaimYpForStore(ctx, s.branchID, staff, own.BrandID, rec.Code); err == nil {
		t.Fatal("claimed twice")
	}
	// the one by the door is another, and stays
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM yp_entries WHERE code=$1 AND status='live'`, near.Code).Scan(&told))
	if told != 1 {
		t.Fatal("the one by the door went too")
	}
}

// What an entry brought (HY47): who opened it and went to the store from
// it (its post's marks), was shown its numbers, asked the way, asked the
// store; each person once a day, the keeper's own left out; the marks are
// forgotten after a month.
func TestYpStoreStats(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	_, own := ypStore(t, c)
	reader := old(t)
	device := "dev" + wordOf("d", 10)
	for range 2 {
		noErr(t, testApp.RecordPostEvents(ctx, reader, app.PostEventsIn{Events: []app.PostEvent{
			{ID: own.PostID, K: "open", Src: "detail"}, {ID: own.PostID, K: "enter", Src: "detail"}}}))
		noErr(t, testApp.RecordPostEvents(ctx, 0, app.PostEventsIn{Device: device, Events: []app.PostEvent{{ID: own.PostID, K: "open", Src: "detail"}}}))
		noErr(t, testApp.YpHit(ctx, reader, own.Code, app.YpHitIn{K: "nav"}))
		noErr(t, testApp.YpHit(ctx, 0, own.Code, app.YpHitIn{K: "ask", Device: device}))
	}
	_, err := testApp.RevealYp(ctx, reader, own.Code)
	noErr(t, err)
	// nobody to count, or no such mark: nothing
	noErr(t, testApp.YpHit(ctx, 0, own.Code, app.YpHitIn{K: "ask"}))
	noErr(t, testApp.YpHit(ctx, reader, own.Code, app.YpHitIn{K: "share"}))
	got := storeYpOf(t, c.s.branchID, own.Code)
	want := app.YpStats{Views: 2, Reveals: 1, Navs: 1, Asks: 1, Enters: 1}
	if got.Week != want || got.Month != want {
		t.Fatalf("the numbers: week %+v month %+v", got.Week, got.Month)
	}
	// the keeper's own marks on a customer's entry are not counted
	owner := old(t)
	shop, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	noErr(t, testApp.YpHit(ctx, owner, shop.Code, app.YpHitIn{K: "nav"}))
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM yp_hits WHERE entry_id=$1`, shop.ID).Scan(&n))
	if n != 0 {
		t.Fatalf("the keeper's own way asked: %d", n)
	}
	// a month on, the marks go
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_hits SET day = current_date - 40 WHERE entry_id=$1`, own.ID)
	noErr(t, err)
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM yp_hits WHERE entry_id=$1`, own.ID).Scan(&n))
	if n != 0 {
		t.Fatalf("marks kept after a month: %d", n)
	}
}
