package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋第二批③ (docs/HOMES_DESIGN.md §23.7): 同时发到动态, the home's card,
// what a brand's visits said, an agency in the directory and a home to rent
// sent from the directory to 房屋. No money here: prices are only shown.

func feedHas(t *testing.T, plaza, postID int64) *app.FeedPost {
	t.Helper()
	page, err := testApp.PlazaFeed(context.Background(), app.PostViewer{Lang: "zh"}, plaza, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	for i := range page.Posts {
		if page.Posts[i].ID == postID {
			return &page.Posts[i]
		}
	}
	return nil
}

// A home goes to the feed once, with its card; it leaves the feed with the
// home; its card goes into a chat and from a link.
func TestHouseFeed(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	h.p.mode(t, "open", "")
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld = 0 })
	owner := h.lister(t)
	in := h.homeIn(t, owner)
	flat := h.listHome(t, owner, in)
	plaza := housePlaza(t, flat.Code)
	noErr(t, testApp.SavePlaza(ctx, adminActor(t), plaza, app.PlazaIn{Name: h.p.city, Names: map[string]string{}, Open: "on"}))
	houseID, _, _ := houseRow(t, flat.Code)

	// someone else's home is not theirs to send; a number in the line is refused
	other := h.lister(t)
	_, err := testApp.HouseToFeed(ctx, app.HouseByCustomer(other), flat.Code, app.HouseFeedIn{})
	wantCode(t, err, "HOUSE_NOT_FOUND")
	_, err = testApp.HouseToFeed(ctx, app.HouseByCustomer(owner), flat.Code, app.HouseFeedIn{Words: "看房打 09171234567"})
	wantCode(t, err, "CONTACT_FOUND")

	fed, err := testApp.HouseToFeed(ctx, app.HouseByCustomer(owner), flat.Code, app.HouseFeedIn{Words: "周末可以看房 " + word(""), Lang: "zh"})
	noErr(t, err)
	if fed.PostID == 0 || fed.Status != "published" {
		t.Fatalf("sent: %+v", fed)
	}
	// once a home
	_, err = testApp.HouseToFeed(ctx, app.HouseByCustomer(owner), flat.Code, app.HouseFeedIn{})
	wantCode(t, err, "HOUSE_FED")
	page, err := testApp.HouseOf(ctx, flat.Code, owner, nil, "zh")
	noErr(t, err)
	if page.Mine == nil || page.Mine.PostID != fed.PostID || page.CardID != houseID {
		t.Fatalf("its lister sees it went, its card goes by its number: %+v %d", page.Mine, page.CardID)
	}

	// in the city's feed with the home's card: ₱38,000 a month, one bedroom
	p := feedHas(t, plaza, fed.PostID)
	if p == nil || len(p.Cards) != 1 {
		t.Fatalf("in the feed with its card: %+v", p)
	}
	c := p.Cards[0]
	if c.K != "house" || c.State != "ok" || c.Code != flat.Code || c.Name != in.Title || c.Price != 3800000 || c.Unit != "month" ||
		c.House == nil || c.House.Beds != 1 || c.House.Deal != "rent" || c.Pic == "" {
		t.Fatalf("the home's card: %+v %+v", c, c.House)
	}

	// its card goes into a chat: pasted to the platform, and from a link
	reader := h.lister(t)
	ts, err := testApp.PasteTargets(ctx, reader, app.CardRef{K: "house", ID: houseID})
	noErr(t, err)
	if len(ts) == 0 || ts[0].Kind != "support" {
		t.Fatalf("a home's card goes to the platform: %+v", ts)
	}
	u, err := testApp.UnfurlCard(ctx, app.CardViewer{Kind: "customer", CustomerID: reader},
		fmt.Sprintf("看看这套 https://order.example.test/homes/%s", flat.Code), []string{"order.example.test"}, "zh")
	noErr(t, err)
	if u.Card.K != "house" || u.Card.ID != houseID || u.View.Name != in.Title {
		t.Fatalf("a home's link: %+v", u)
	}
	// a store sends its own homes only
	vs, err := testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: reader}, []app.CardRef{{K: "house", ID: houseID}}, "zh")
	noErr(t, err)
	if len(vs) != 1 || vs[0].State != "ok" {
		t.Fatalf("read as a card: %+v", vs)
	}

	// rented: out of the feed, its card says so
	noErr(t, testApp.SetHousePhase(ctx, owner, flat.Code, app.HousePhaseIn{Phase: "done"}))
	if feedHas(t, plaza, fed.PostID) != nil {
		t.Fatal("a rented home's post leaves the feed")
	}
	vs, err = testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: reader}, []app.CardRef{{K: "house", ID: houseID}}, "zh")
	noErr(t, err)
	if vs[0].State != "ended" || vs[0].Status != "done" {
		t.Fatalf("a rented home's card: %+v", vs[0])
	}
}

// A store's home goes as its brand's post; its brand's page says what its
// visits said in 90 days (FY40).
func TestStoreHouseFeed(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	bid, owner, brand := h.s.branchID, storeOwner(t, h.s), mainBrand(t, h.s.branchID)
	flat, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	fed, err := testApp.HouseToFeed(ctx, app.HouseByStore(bid, owner), flat.Code, app.HouseFeedIn{})
	noErr(t, err)
	var author string
	var brandOf int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT author, brand_id FROM posts WHERE id=$1`, fed.PostID).Scan(&author, &brandOf))
	if author != "brand" || brandOf != brand {
		t.Fatalf("a store's home goes as its brand's post: %s %d", author, brandOf)
	}
	rows, err := testApp.StoreHouses(ctx, bid, app.StoreHouseQuery{Tab: "all", Q: flat.Code})
	noErr(t, err)
	if len(rows.Homes) != 1 || rows.Homes[0].PostID != fed.PostID {
		t.Fatalf("its row in 房源 says it went: %+v", rows.Homes)
	}
	// another store does not send it
	_, err = testApp.HouseToFeed(ctx, app.HouseByStore(newStore(t, false).branchID, owner), flat.Code, app.HouseFeedIn{})
	wantCode(t, err, "HOUSE_NOT_FOUND")

	// no visit: nothing said on the brand's page
	bh, err := testApp.BrandHouses(ctx, brand, 0, 0)
	noErr(t, err)
	if bh.Seen != nil {
		t.Fatalf("no visits, nothing said: %+v", bh.Seen)
	}
	// two visits came and went, one said as listed, one a bit different, one did not go:
	// 2 visits, of the two who said how it was 1 as listed = 50%
	for _, answer := range []string{"same", "differs", "missed"} {
		who := h.lister(t)
		st, err := testApp.AskHouseViewing(ctx, who, flat.Code, app.HouseViewingIn{At: time.Now().Add(48 * time.Hour), People: 1, ClientID: uniq("v")})
		noErr(t, err)
		var vid int64
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM house_viewings WHERE thread_id=$1`, st.ID).Scan(&vid))
		state := "confirmed"
		if answer == "missed" {
			state = "cancelled"
		}
		_, err = testApp.DB.Exec(ctx, `UPDATE house_viewings SET state=$2, at=now() - interval '3 hours' WHERE id=$1`, vid, state)
		noErr(t, err)
		said := app.HouseSaid{Answer: answer}
		if answer == "differs" {
			said.Differs = []string{"older"}
		}
		if answer == "missed" {
			_, err = testApp.DB.Exec(ctx, `INSERT INTO house_feedback (viewing_id, house_id, customer_id, answer, missed)
				SELECT id, house_id, customer_id, 'missed', 'me' FROM house_viewings WHERE id=$1`, vid)
			noErr(t, err)
			continue
		}
		noErr(t, testApp.SayHouseViewing(ctx, who, vid, said))
	}
	bh, err = testApp.BrandHouses(ctx, brand, 0, 0)
	noErr(t, err)
	if bh.Seen == nil || bh.Seen.Viewings != 2 || bh.Seen.Said != 2 || bh.Seen.SamePct != 50 {
		t.Fatalf("90 days of visits: %+v", bh.Seen)
	}
}

// A home to rent is listed in 房屋, not in the directory (HY50); an
// agency's entry says it rents and sells.
func TestYpHomesWords(t *testing.T) {
	need(t)
	c := ypCity(t)
	who := old(t)
	_, err := c.ypShop(t, who, func(in *app.YpIn) { in.Name = "Salcedo 房屋出租 " + wordOf("w", 4) })
	if ypCode(t, err) != "YP_GO_HOMES" {
		t.Fatalf("a home to rent goes to 房屋: %v", err)
	}
	_, err = c.ypShop(t, who, func(in *app.YpIn) { in.Intro = "condo for rent near Ayala, 2BR" })
	if ypCode(t, err) != "YP_GO_HOMES" {
		t.Fatalf("in English too: %v", err)
	}
	_, err = c.ypShop(t, old(t), func(in *app.YpIn) {
		in.Category, in.Name, in.Intro = "real-estate", "ABC Realty "+wordOf("w", 4), "房屋出租、出售，带看房"
	})
	noErr(t, err)
	// a layout alone offers no home: a mover says 两房一厅 too
	_, err = c.ypShop(t, old(t), func(in *app.YpIn) {
		in.Name, in.Tagline = "林记搬家 "+wordOf("w", 4), "两房一厅半天搬完"
	})
	noErr(t, err)
}
