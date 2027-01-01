package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 5: a store's homes, their sheet, buildings, the
// feed, and cities merged (docs/HOMES_DESIGN.md).

// B51b-1, B51b-2: a sum with other words after it is no price; months of
// rent, a share of it, and a sum of millions are read as they are written.
func TestR13B5SheetSums(t *testing.T) {
	for s, want := range map[string]int64{"45000 PHP": 4500000, "￥45,000": 4500000, "18.5m": 1850000000, "₱1.2 万": 1200000} {
		if got, ok := app.HouseAmountForTest(s); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", s, got, ok, want)
		}
	}
	for _, s := range []string{"45000 monthly", "45000/month", "5%", "2 months", "45000-50000"} {
		if got, ok := app.HouseAmountForTest(s); ok {
			t.Errorf("%q read as %d", s, got)
		}
	}
	for s, want := range map[string]app.HouseAgentFee{
		"1个月租金": {How: "months", Tenths: 10}, "one month's rent": {How: "months", Tenths: 10}, "半个月": {How: "months", Tenths: 5},
		"5%": {How: "other", Note: "5%"}, "1 month + VAT": {How: "other", Note: "1 month + VAT"},
	} {
		if got, ok := app.HouseAgentFeeForTest(s); !ok || got != want {
			t.Errorf("agent fee %q: %+v %v, want %+v", s, got, ok, want)
		}
	}
}

// B51b-7, -8, -9, -11, -15: how a sheet's cells are written: how high in
// words, a space before the unit, a point the wrong way round, a presale of
// more pictures than those of what it will be; a landlord's own homes ask
// for no agent's licence. The page's language goes with the homes; a sheet
// out has how high, and the same home is known by it.
func TestR13B5SheetCells(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h.agentCountry(t) // asks agents for a licence; this store has none
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	srv, _ := picServer(t)
	pics := func(p string, n int) string {
		l := make([]string, n)
		for i := range l {
			l[i] = fmt.Sprintf("%s/%s%d.png", srv.URL, p, i)
		}
		return strings.Join(l, "\n")
	}
	at := fmt.Sprintf("%.6f, %.6f", h.p.lat+0.003, h.p.lng)
	head := []string{"租售", "种类", "标题", "价钱", "位置", "楼盘", "几房", "几卫", "面积(㎡)", "楼层", "家具", "预付月数", "押金月数", "中介费", "身份", "产权", "外国人能买", "交房年月", "预售许可号", "照片链接"}
	rent := func(place, floor, size, beds, role, photos string) []any {
		return []any{"出租", "整租", "Salcedo 看城景 " + word(""), "45000", place, word("Tower "), beds, "1 卫", size, floor, "全配", "1 个月", "2 个月", "不收", role, "", "", "", "", photos}
	}
	sheet := houseSheet(t, head, [][]any{
		rent(at, "高层", "78 sq.m.", "2 房", "自己的", pics("a", 3)),
		rent(at, "12楼", "40", "studio", "中介", pics("b", 3)),
		rent("121.024400, 14.554700", "3", "40", "1", "自己的", pics("c", 3)),
		{"出售", "期房", "Mandani 期房 送车位 " + word(""), "900万", at, word("Pre "), "1", "1", "30", "", "", "", "", "不收", "自己的", "合同", "不能", "2029-06", "LTS-" + word(""), pics("d", 13)},
	})
	out, err := a.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{Lang: "en"})
	noErr(t, err)
	if x := importRow(t, out, 2); x.Result != "new" || x.Beds != 2 || x.SizeSqm != 78 {
		t.Fatalf("a landlord's flat: %+v", x)
	}
	if x := importRow(t, out, 3); x.Code != "agent_no" {
		t.Fatalf("an agent without the number: %+v", x)
	}
	if x := importRow(t, out, 4); x.Code != "place" {
		t.Fatalf("a point the wrong way round: %+v", x)
	}
	if x := importRow(t, out, 5); x.Result != "new" || x.Photos != 13 {
		t.Fatalf("a presale of 13 pictures: %+v", x)
	}
	out, err = a.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{Apply: true, Lang: "en"})
	noErr(t, err)
	flat := importRow(t, out, 2).Home
	var band, lang string
	noErr(t, a.DB.QueryRow(ctx, `SELECT floor_band, lang FROM house_listings WHERE code=$1`, flat).Scan(&band, &lang))
	if band != "high" || lang != "en" || out.Left != 0 {
		t.Fatalf("listed: %q high up, in %q, %d left", band, lang, out.Left)
	}
	var renders, photos int
	noErr(t, a.DB.QueryRow(ctx, `SELECT jsonb_array_length(renders), jsonb_array_length(photos) FROM house_listings WHERE code=$1`, importRow(t, out, 5).Home).Scan(&renders, &photos))
	if renders != 10 || photos != 3 {
		t.Fatalf("the presale's pictures: %d of what it will be, %d of the place", renders, photos)
	}
	// the sheet out, read back: the homes the store has
	xl, err := a.ExportStoreHouses(ctx, bid, true)
	noErr(t, err)
	out, err = a.ImportStoreHouses(ctx, bid, owner, xl, app.HouseImportIn{})
	noErr(t, err)
	if out.Counts["same"] != 2 {
		t.Fatalf("the sheet out, read back: %+v %+v", out.Counts, out.Rows)
	}
}

// B51b-10, B51b-17: a row that could not go out has no picture fetched; a
// row answered before is not asked again.
func TestR13B5SheetNothingFetched(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.StoreDay = 0, 1 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	srv, asked := picServer(t)
	at := fmt.Sprintf("%.6f, %.6f", h.p.lat+0.003, h.p.lng)
	row := func(title string, i int) []any {
		return []any{"出租", "整租", title + word(""), "45000", at, word("Tower "), 1, 1, 40, "全配", 1, 2, "不收",
			fmt.Sprintf("%s/%da.png\n%s/%db.png\n%s/%dc.png", srv.URL, i, srv.URL, i, srv.URL, i)}
	}
	sheet := houseSheet(t, []string{"租售", "种类", "标题", "价钱", "位置", "楼盘", "几房", "几卫", "面积(㎡)", "家具", "预付月数", "押金月数", "中介费", "照片链接"},
		[][]any{row("可以日租 ", 1), row("看城景 ", 2), row("近地铁 ", 3)})
	out, err := a.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{Apply: true})
	noErr(t, err)
	if x := importRow(t, out, 2); x.Code != "HOUSE_BANNED" {
		t.Fatalf("by the day: %+v", x)
	}
	if x := importRow(t, out, 3); x.Result != "out" {
		t.Fatalf("the good one: %+v", x)
	}
	// one a day: the third's day is over
	if x := importRow(t, out, 4); x.Result != "error" || asked.Load() != 3 {
		t.Fatalf("past the day's: %+v, %d pictures fetched", x, asked.Load())
	}
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.StoreDay = 0, 9 })
	out, err = a.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{Apply: true, Skip: []int{2, 3}})
	noErr(t, err)
	if len(out.Rows) != 1 || out.Rows[0].Row != 4 || out.Rows[0].Result != "out" || asked.Load() != 6 {
		t.Fatalf("the rest of the sheet: %+v, %d pictures fetched", out.Rows, asked.Load())
	}
}

// B51b-3, B51b-18: a tower's shops to let and for sale are not one range of
// prices; its page gives sixty of each deal, and the rest when asked.
func TestR13B5BuildingPage(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.StoreLive, r.StoreDay = 0, 100, 100 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	tower := word("Mixed ")
	list := func(biz string, price int64) string {
		in := h.storeHomeIn(t)
		in.Building, in.Deal, in.Kind, in.Role, in.BizDeal, in.Beds, in.Furnish, in.Price = tower, "biz", "office", "property", biz, 0, "", price
		if biz == "sale" {
			in.TitleType, in.ForeignOK = "cct", "unsure"
		}
		in.FloorBand, in.Floor = map[string]string{"rent": "low", "sale": "mid"}[biz], nil
		out, err := a.CreateStoreHouse(ctx, bid, owner, in, uniq("k"))
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE house_listings SET status='published', first_published_at=coalesce(first_published_at, now()) WHERE code=$1`, out.Code)
		noErr(t, err)
		return out.Code
	}
	let, sold := list("rent", 8000000), list("sale", 1200000000)
	b := houseBuildingOf(t, let)
	if b == "" || houseBuildingOf(t, sold) != b {
		t.Fatal("the two are in one building")
	}
	m, err := a.HousesOnMap(ctx, app.HouseQuery{PlazaID: housePlaza(t, let), Tab: "biz"})
	noErr(t, err)
	i := slices.IndexFunc(m.Pins, func(p app.HouseMapPin) bool { return p.Building == b })
	if i < 0 || m.Pins[i].N != 2 || m.Pins[i].Min != 0 || m.Pins[i].Max != 0 {
		t.Fatalf("₱80,000 a month and ₱12,000,000 on one pin: %+v", m.Pins)
	}
	// a hundred and five more to let
	bidn := houseBuildingID(t, b)
	moreHomes(t, let, 105, `8000000 + g`, `interval '1 hour'`)
	_, err = a.DB.Exec(ctx, `UPDATE house_listings SET building_id=$2 WHERE title = 'many of ' || $1`, let, bidn)
	noErr(t, err)
	page, err := a.HouseBuildingOf(ctx, b, 0, "zh")
	noErr(t, err)
	n := 0
	for _, c := range page.Homes {
		if c.BizDeal == "rent" {
			n++
		}
	}
	if page.Biz != 107 || !slices.Contains(page.More, "biz") || len(page.Homes) != 60 {
		t.Fatalf("its page: %d offices, %d on it, more of %v", page.Biz, len(page.Homes), page.More)
	}
	rest, more, err := a.HouseBuildingHomes(ctx, b, 0, "biz", 60)
	noErr(t, err)
	if len(rest) != 47 || more {
		t.Fatalf("the rest: %d, more %v", len(rest), more)
	}
	for _, c := range rest {
		if slices.ContainsFunc(page.Homes, func(x *app.HouseCard) bool { return x.Code == c.Code }) {
			t.Fatalf("%s is on both", c.Code)
		}
	}
}

// M3-1, B51b-4, B51b-23, F26b: a home whose post was deleted may be sent
// again; its post keeps its card, and a line of 200 characters or none; the
// home forgotten, its post is not seen again.
func TestR13B5FeedOfAHome(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	h.p.mode(t, "open", "")
	houseRules(t, func(r *app.HouseRules) { r.NewDay, r.StoreNewHeld = 20, 0 })
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld = 0 })
	who := h.lister(t)
	home := h.listHome(t, who, h.homeIn(t, who))
	noErr(t, a.SavePlaza(ctx, adminActor(t), housePlaza(t, home.Code), app.PlazaIn{Name: h.p.city, Names: map[string]string{}, Open: "on"}))
	by := app.HouseByCustomer(who)
	one, err := a.HouseToFeed(ctx, by, home.Code, app.HouseFeedIn{Words: "周末看房 " + word("")})
	noErr(t, err)
	noErr(t, a.DeleteMyPost(ctx, who, one.PostID))
	_, err = a.DB.Exec(ctx, `UPDATE posts SET created_at = now() - interval '1 hour' WHERE id=$1`, one.PostID)
	noErr(t, err)
	page, err := a.HouseOf(ctx, home.Code, who, nil, "zh")
	noErr(t, err)
	if page.Mine == nil || page.Mine.PostID != 0 {
		t.Fatalf("its post deleted, it may be sent again: %+v", page.Mine)
	}
	two, err := a.HouseToFeed(ctx, by, home.Code, app.HouseFeedIn{Words: "平日看房 " + word("")})
	noErr(t, err)
	_, err = a.HouseToFeed(ctx, by, home.Code, app.HouseFeedIn{})
	wantCode(t, err, "HOUSE_FED")
	// deleted 91 days ago, the home is forgotten and its post with it
	setHouse(t, home.Code, `status='removed', gone_at = now() - interval '91 days'`)
	_, err = a.HouseSweep(ctx)
	noErr(t, err)
	var status string
	var houseID *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, house_id FROM posts WHERE id=$1`, two.PostID).Scan(&status, &houseID))
	if status != "deleted" || houseID != nil {
		t.Fatalf("the home forgotten, its post is %s", status)
	}

	bid, owner := h.s.branchID, storeOwner(t, h.s)
	flat, err := a.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	fed, err := a.HouseToFeed(ctx, app.HouseByStore(bid, owner), flat.Code, app.HouseFeedIn{Words: "新房源"})
	noErr(t, err)
	wantCode(t, a.EditPost(ctx, bid, fed.PostID, app.PostIn{Body: strings.Repeat("好", 201)}), "HOUSE_POST")
	noErr(t, a.EditPost(ctx, bid, fed.PostID, app.PostIn{Body: "今天可以看房"}))
	noErr(t, a.EditPost(ctx, bid, fed.PostID, app.PostIn{Body: ""}))
	list, err := a.StorePosts(ctx, bid, mainBrand(t, bid), nil, "", 0)
	noErr(t, err)
	i := slices.IndexFunc(list.Posts, func(p app.FeedPost) bool { return p.ID == fed.PostID })
	if i < 0 || !list.Posts[i].House || len(list.Posts[i].Cards) != 1 || list.Posts[i].Cards[0].Code != flat.Code {
		t.Fatalf("edited, it keeps its card: %+v", list.Posts)
	}
}

// B51b-12: sent to the feed while the platform had yet to look, its post is
// of the moment the home goes up. B51b-13, B51b-24: a home where homes are
// off is no card to open; a link in another language's page is its card.
func TestR13B5FeedOfAHeldHome(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	h.p.mode(t, "open", "")
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld = 0 })
	who := h.lister(t)
	in := h.homeIn(t, who)
	in.Intro = "看房前先交 2000 定金锁房"
	held := h.listHome(t, who, in)
	noErr(t, a.SavePlaza(ctx, adminActor(t), housePlaza(t, held.Code), app.PlazaIn{Name: h.p.city, Names: map[string]string{}, Open: "on"}))
	fed, err := a.HouseToFeed(ctx, app.HouseByCustomer(who), held.Code, app.HouseFeedIn{})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '4 days' WHERE id=$1`, fed.PostID)
	noErr(t, err)
	id, _, _ := houseRow(t, held.Code)
	decideLast(t, "house", id, app.DecideIn{Decision: "keep"})
	var at time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT publish_at FROM posts WHERE id=$1`, fed.PostID).Scan(&at))
	if time.Since(at) > time.Minute {
		t.Fatalf("up now, its post is of %v", at)
	}
	reader := app.CardViewer{Kind: "customer", CustomerID: h.lister(t)}
	u, err := a.UnfurlCard(ctx, reader, "https://order.example.test/en/homes/"+strings.ToLower(held.Code), []string{"order.example.test"}, "en")
	noErr(t, err)
	if u.Card.K != "house" || u.Card.ID != id {
		t.Fatalf("a link in English: %+v", u)
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO house_countries (country_code, mode) VALUES ($1, 'off') ON CONFLICT (country_code) DO UPDATE SET mode='off'`, h.p.cc)
	noErr(t, err)
	vs, err := a.CardViews(ctx, reader, []app.CardRef{{K: "house", ID: id}}, "zh")
	noErr(t, err)
	if len(vs) != 1 || vs[0].State != "off" || vs[0].Name != "" {
		t.Fatalf("homes are off there: %+v", vs)
	}
}

// B51b-25: 200 homes named by signs alone do not keep the others from their
// building.
func TestR13B5SweepPastSigns(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	who := h.lister(t)
	home := h.listHome(t, who, h.homeIn(t, who))
	setHouse(t, home.Code, `building_id = NULL`)
	moreHomes(t, home.Code, 210, `3000000 + g`, `interval '1 hour'`)
	// the signs come first
	_, err := a.DB.Exec(ctx, `UPDATE house_listings SET building='***' WHERE title = 'many of ' || $1`, home.Code)
	noErr(t, err)
	other := h.lister(t)
	last := h.listHome(t, other, h.homeIn(t, other))
	setHouse(t, last.Code, `building_id = NULL`)
	_, err = a.HouseSweep(ctx)
	noErr(t, err)
	if houseBuildingOf(t, last.Code) == "" {
		t.Fatal("the home after them is in no building")
	}
}

// M3-5: a city merged into another takes along the homes, wants and
// searches of it, its directory and its meetups: whoever kept a search there
// is told of homes in the city it went into.
func TestR13B5CityMerged(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	who, seeker := h.lister(t), h.lister(t)
	home := h.listHome(t, who, h.homeIn(t, who))
	from := housePlaza(t, home.Code)
	kept, err := a.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: from, Query: app.HouseAlertQuery{MaxPrice: 4000000}})
	noErr(t, err)
	want, err := a.CreateHouseWant(ctx, seeker, h.wantIn(from))
	noErr(t, err)
	var big int64 // the city it goes into
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO plazas (country_code, name) VALUES ($1, $2) RETURNING id`, h.p.cc, h.p.city+"-Big").Scan(&big))
	noErr(t, a.MergePlazas(ctx, adminActor(t), big, []int64{from}))
	var alertAt, wantAt, homeAt, buildingAt int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce((SELECT plaza_id FROM house_alerts WHERE id=$1), 0), coalesce((SELECT plaza_id FROM house_wants WHERE code=$2), 0),
		coalesce((SELECT plaza_id FROM house_listings WHERE code=$3), 0),
		coalesce((SELECT b.plaza_id FROM house_buildings b JOIN house_listings h ON h.building_id = b.id WHERE h.code=$3), 0)`, kept.ID, want.Code, home.Code).
		Scan(&alertAt, &wantAt, &homeAt, &buildingAt))
	if alertAt != big || wantAt != big || homeAt != big || buildingAt != big {
		t.Fatalf("merged into %d: the search %d, the want %d, the home %d, its building %d", big, alertAt, wantAt, homeAt, buildingAt)
	}
}

// F26b: what the store's and the platform's pages are given: which of a
// week's homes have ended, a shop's deal, and how many homes a country has
// when its rules are saved.
func TestR13B5PagesGiven(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	in := h.storeHomeIn(t)
	flat, err := a.CreateStoreHouse(ctx, bid, owner, in, uniq("k"))
	noErr(t, err)
	noErr(t, a.SetStoreHousePhase(ctx, bid, owner, flat.Code, app.HousePhaseIn{Phase: "done"}))
	st, err := a.StoreHouseStats(ctx, bid, 7)
	noErr(t, err)
	i := slices.IndexFunc(st.ByHome, func(x app.HouseHomeStats) bool { return x.Code == flat.Code })
	if i < 0 || (st.ByHome[i].Phase != "done" || st.ByHome[i].Status != "published") {
		t.Fatalf("rented: %+v", st.ByHome[i])
	}
	office := h.storeHomeIn(t)
	office.Deal, office.Kind, office.Role, office.BizDeal, office.Beds, office.Furnish = "biz", "office", "property", "rent", 0, ""
	o, err := a.CreateStoreHouse(ctx, bid, owner, office, uniq("k"))
	noErr(t, err)
	hs, err := a.AdminHouses(ctx, app.AdminHouseQuery{Country: h.p.cc})
	noErr(t, err)
	j := slices.IndexFunc(hs, func(x *app.AdminHouse) bool { return x.Code == o.Code })
	if j < 0 || hs[j].BizDeal != "rent" {
		t.Fatalf("an office to let, for the platform: %+v", hs)
	}
	var live int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM house_listings WHERE country_code=$1 AND status='published' AND phase IN ('open', 'talking') AND expires_at > now()`, h.p.cc).Scan(&live))
	c, err := a.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "open", AdvanceMax: 3, DepositMax: 3, AreaUnit: "sqft"})
	noErr(t, err)
	if c.Homes != live || live == 0 {
		t.Fatalf("saved, %d homes there, not %d", c.Homes, live)
	}
	list, err := a.Houses(ctx, app.HouseQuery{PlazaID: housePlaza(t, o.Code), Tab: "biz"})
	noErr(t, err)
	k := slices.IndexFunc(list.Homes, func(x *app.HouseCard) bool { return x.Code == o.Code })
	if k < 0 || list.Homes[k].AreaUnit != "sqft" {
		t.Fatalf("where homes are measured in square feet: %+v", list.Homes)
	}
}
