package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家发房源 (docs/HOMES_DESIGN.md §11, 第二批①上): a store lists in the
// name of its brand, each home with the member of staff who handles it;
// the numbers the country asks of an agent and of a home not built yet;
// shops and offices, handed over with their fee; the store's list, its
// numbers and its conversations; the platform stopping a store; a real
// estate agent signing up to list homes only. Money is only shown (§17.7).

// storeOwner is the user who owns the store.
func storeOwner(t *testing.T, s *store) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT user_id FROM user_branch_roles WHERE branch_id=$1 AND role='owner' ORDER BY user_id LIMIT 1`,
		s.branchID).Scan(&id))
	return id
}

// storeHomeIn is a flat an agent lets for its owner: ₱45,000, one and two,
// half a month to the agent, three pictures the store uploaded.
func (h *homesCity) storeHomeIn(t *testing.T) app.HouseIn {
	t.Helper()
	one, two := 1, 2
	photos := make([]app.PostPhoto, 3)
	for i := range photos {
		url, err := testApp.AddImage(context.Background(), app.UploadActor{Type: "staff"}, h.s.branchID, marketPic(t))
		noErr(t, err)
		photos[i] = app.PostPhoto{URL: url, W: 90, H: 80}
	}
	return app.HouseIn{Deal: "rent", Kind: "whole", Role: "agent", Building: word("Tower "), Tower: "B", FloorBand: "high",
		Area: "Salcedo Village", Lat: h.p.lat + 0.003, Lng: h.p.lng, Beds: 2, Baths: 2, SizeSqm: 78, Furnish: "full",
		Items: []string{"aircon"}, Price: 4500000, Advance: &one, Deposit: &two,
		Title: "两房两卫 高层 看城景 " + word(""), Intro: "业主委托出租，随时看房。", Photos: photos, NotesOK: true,
		Phone: "+639181112222", ShowPhone: true, Fees: app.HouseFees{AgentFee: app.HouseAgentFee{How: "months", Tenths: 5}}}
}

// agentCountry asks an agent's numbers and a home not built yet's (as the Philippines).
func (h *homesCity) agentCountry(t *testing.T) {
	t.Helper()
	_, err := testApp.SaveHouseCountry(context.Background(), adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "open", AdvanceMax: 3, DepositMax: 3,
		LineAdvance: 1, LineDeposit: 2, AreaUnit: "sqm", AgentNoName: "PRC REB", StaffNoName: "PRC", AgentNoRequired: true,
		AgentCheckURL: "https://example.org/verify", PresaleNoName: "DHSUD LTS", PresaleNoRequired: true, PresaleCheckURL: "https://example.org/lts"})
	noErr(t, err)
}

func TestStoreHouseListing(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h.agentCountry(t)
	bid, owner, brand := h.s.branchID, storeOwner(t, h.s), mainBrand(t, h.s.branchID)

	// an agent's numbers first: the store's, then who handles it (FY56)
	_, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	wantCode(t, err, "HOUSE_AGENT_NO")
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: " reb  0012345 "}))
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	wantCode(t, err, "HOUSE_STAFF_NO")
	agent, err := testApp.CreateStaff(ctx, bid, app.NewUser{Username: uniq("agent"), Password: "password1", DisplayName: "Ana Cruz", Role: "manager"})
	noErr(t, err)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{UserID: agent, Number: "0098765"}))
	lic, err := testApp.StoreHouseLicensesOf(ctx, bid)
	noErr(t, err)
	if lic.AgentNoName != "PRC REB" || !lic.Required || len(lic.Brands) == 0 || lic.Brands[0].No != "REB 0012345" {
		t.Fatalf("numbers %+v", lic)
	}

	// someone who does not work at the store does not handle its homes
	stranger := newStore(t, false)
	in := h.storeHomeIn(t)
	in.AgentID = storeOwner(t, stranger)
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, in, uniq("k"))
	wantCode(t, err, "HOUSE_AGENT")
	// a store says how it lists it: not as a person
	in = h.storeHomeIn(t)
	in.Role = "owner"
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, in, uniq("k"))
	wantCode(t, err, "VALIDATION")
	// another store's pictures are not this one's
	in = h.storeHomeIn(t)
	in.AgentID = agent
	url, err := testApp.AddImage(ctx, app.UploadActor{Type: "staff"}, stranger.branchID, marketPic(t))
	noErr(t, err)
	in.Photos[0].URL = url
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, in, uniq("k"))
	wantCode(t, err, "VALIDATION")

	in = h.storeHomeIn(t)
	in.AgentID = agent
	key := uniq("k")
	rent, err := testApp.CreateStoreHouse(ctx, bid, owner, in, key)
	noErr(t, err)
	if rent.Status != "published" {
		t.Fatalf("an agent's flat %+v", rent)
	}
	// the same key is the same home (a tap twice)
	again, err := testApp.CreateStoreHouse(ctx, bid, owner, in, key)
	noErr(t, err)
	if again.Code != rent.Code {
		t.Fatalf("twice: %s and %s", rent.Code, again.Code)
	}

	// its page: the brand, who handles it, both numbers and where to check them
	page, err := testApp.HouseOf(ctx, rent.Code, 0, nil, "zh")
	noErr(t, err)
	l := page.Lister
	if l.Kind != "store" || l.Role != "agent" || l.Face.Name == "" || l.Agent == nil || l.Agent.Name != "Ana Cruz" ||
		l.StoreNo == nil || l.StoreNo.Number != "REB 0012345" || l.StoreNo.Name != "PRC REB" || l.StoreNo.URL != "https://example.org/verify" ||
		l.Agent.No == nil || l.Agent.No.Number != "0098765" || l.Agent.No.Name != "PRC" {
		t.Fatalf("the lister %+v (agent %+v)", l, l.Agent)
	}
	// a changed number is no longer the one the platform checked
	_, err = testApp.DB.Exec(ctx, `UPDATE house_licenses SET checked_at=now() WHERE brand_id=$1`, brand)
	noErr(t, err)
	page, err = testApp.HouseOf(ctx, rent.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Lister.StoreNo.Checked == nil {
		t.Fatal("checked by the platform")
	}
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: "REB 0012399"}))
	page, err = testApp.HouseOf(ctx, rent.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Lister.StoreNo.Checked != nil || page.Lister.StoreNo.Number != "REB 0012399" {
		t.Fatalf("a new number %+v", page.Lister.StoreNo)
	}

	// a home not built yet: its license to sell, its month, waits (FY58)
	pre := h.storeHomeIn(t)
	pre.Deal, pre.Kind, pre.Role, pre.Price, pre.Advance, pre.Deposit = "sale", "presale", "developer", 1250000000, nil, nil
	pre.Handover, pre.TitleType, pre.ForeignOK = "2028-06", "contract", "yes"
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, pre, uniq("k"))
	wantCode(t, err, "HOUSE_PRESALE_NO")
	pre.LicenseNo = "LTS No. 041234"
	presale, err := testApp.CreateStoreHouse(ctx, bid, owner, pre, uniq("k"))
	noErr(t, err)
	if presale.Status != "pending" || !slices.Contains(presale.Flags, "presale") {
		t.Fatalf("a home not built yet %+v", presale)
	}
	bad := pre
	bad.Handover = "2020-01"
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, bad, uniq("k"))
	wantCode(t, err, "VALIDATION")
	// a person does not list one (FY20, FY58), nor a shop
	person := h.lister(t)
	mine := h.homeIn(t, person)
	mine.Deal, mine.Kind = "sale", "presale"
	_, err = testApp.CreateHouse(ctx, person, mine, uniq("k"))
	wantCode(t, err, "HOUSE_PRESALE_STORE")
	mine = h.homeIn(t, person)
	mine.Deal, mine.Kind, mine.BizDeal = "biz", "shop", "rent"
	_, err = testApp.CreateHouse(ctx, person, mine, uniq("k"))
	wantCode(t, err, "HOUSE_BIZ_STORE")

	// a shop handed over: its fee, and it waits (FY17, FY31)
	shop := h.storeHomeIn(t)
	shop.Deal, shop.Kind, shop.Role, shop.BizDeal, shop.Beds, shop.Baths, shop.Furnish = "biz", "shop", "own", "transfer", 0, 1, ""
	shop.Price = 6000000
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, shop, uniq("k"))
	wantCode(t, err, "VALIDATION")
	fee := int64(80000000)
	shop.TransferFee = &fee
	handed, err := testApp.CreateStoreHouse(ctx, bid, owner, shop, uniq("k"))
	noErr(t, err)
	if handed.Status != "pending" || !slices.Contains(handed.Flags, "transfer") {
		t.Fatalf("a shop handed over %+v", handed)
	}
	office := h.storeHomeIn(t)
	office.Deal, office.Kind, office.Role, office.BizDeal, office.Beds, office.Baths, office.Furnish = "biz", "office", "property", "rent", 0, 2, ""
	street := true
	office.Frontage, office.Langs = &street, []string{"zh", "en"}
	leased, err := testApp.CreateStoreHouse(ctx, bid, owner, office, uniq("k"))
	noErr(t, err)
	if leased.Status != "published" {
		t.Fatalf("an office to rent %+v", leased)
	}

	// the channel: the offices' tab; rented by the month
	list, err := testApp.Houses(ctx, app.HouseQuery{PlazaID: plazaOf(t, h.s), Tab: "biz", BizDeal: "rent"})
	noErr(t, err)
	if !slices.ContainsFunc(list.Homes, func(c *app.HouseCard) bool { return c.Code == leased.Code }) ||
		slices.ContainsFunc(list.Homes, func(c *app.HouseCard) bool { return c.Code == rent.Code }) {
		t.Fatalf("the offices %d", len(list.Homes))
	}
	// a shop's marks are a shop's; a store's people speak Chinese (FY4, FY17)
	if c := list.Homes[slices.IndexFunc(list.Homes, func(c *app.HouseCard) bool { return c.Code == leased.Code })]; !slices.Equal(c.Tags, []string{"frontage", "zh_store"}) {
		t.Fatalf("an office's marks %v", c.Tags)
	}

	// the store's list: tabs, who handles each, what is missing (FY53)
	mineList, err := testApp.StoreHouses(ctx, bid, app.StoreHouseQuery{Tab: "live"})
	noErr(t, err)
	if mineList.Tabs["live"] != 2 || mineList.Tabs["pending"] != 2 {
		t.Fatalf("tabs %v", mineList.Tabs)
	}
	i := slices.IndexFunc(mineList.Homes, func(x *app.StoreHouse) bool { return x.Code == rent.Code })
	if i < 0 || mineList.Homes[i].AgentID != agent || mineList.Homes[i].AgentName != "Ana Cruz" ||
		!slices.Contains(mineList.Homes[i].Missing, "video") || !slices.Contains(mineList.Homes[i].Missing, "photos") {
		t.Fatalf("the list %+v", mineList.Homes)
	}
	byAgent, err := testApp.StoreHouses(ctx, bid, app.StoreHouseQuery{Tab: "all", AgentID: agent})
	noErr(t, err)
	if len(byAgent.Homes) != 1 || byAgent.Homes[0].Code != rent.Code {
		t.Fatalf("the agent's %d", len(byAgent.Homes))
	}
	// the brand's page shows what is out, with its number
	bh, err := testApp.BrandHouses(ctx, brand, 0, 0)
	noErr(t, err)
	if bh.Total != 2 || bh.StoreNo == nil || bh.StoreNo.Number != "REB 0012399" {
		t.Fatalf("the brand's page %+v", bh)
	}

	// renewed too early, taken off: one at a time, each says why
	out, err := testApp.BulkStoreHouses(ctx, bid, owner, app.HouseBulkIn{Codes: []string{rent.Code, leased.Code, "NOPE0000"}, Action: "off"})
	noErr(t, err)
	if len(out.Done) != 2 || out.Failed["NOPE0000"] == "" {
		t.Fatalf("bulk %+v", out)
	}
	// taken off is ended, as a person's
	wantCode(t, testApp.SetStoreHousePhase(ctx, bid, owner, rent.Code, app.HousePhaseIn{Phase: "open"}), "HOUSE_ENDED")
	if _, _, phase := houseRow(t, rent.Code); phase != "off" {
		t.Fatalf("taken off: %s", phase)
	}
	// another store does not open it
	_, err = testApp.StoreHouseOf(ctx, stranger.branchID, rent.Code)
	wantCode(t, err, "HOUSE_NOT_FOUND")
}

// The store's first homes wait for the platform (FY31): new to listing.
func TestStoreHouseNew(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 1 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	first, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	if first.Status != "pending" || !slices.Contains(first.Flags, "new_seller") {
		t.Fatalf("the first %+v", first)
	}
	id, _, _ := houseRow(t, first.Code)
	decideLast(t, "house", id, app.DecideIn{Decision: "keep"})
	second, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	if second.Status != "published" {
		t.Fatalf("the second %+v", second)
	}
	// the store's counts (FY27): as many up as it may, then no more
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.StoreLive = 0, 2 })
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	wantCode(t, err, "HOUSE_TOO_MANY")
}

// People ask a store's home; the store answers in its back office; the
// conversation in the person's list is in the brand's name (FY54).
func TestStoreHouseTalk(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	home, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	asker := h.lister(t)

	started, err := testApp.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "你好，这套周末能看吗？"})
	noErr(t, err)
	talks, err := testApp.StoreHouseTalks(ctx, bid, "", 0)
	noErr(t, err)
	if len(talks) != 1 || talks[0].ID != started.ID || talks[0].Unread != 1 || talks[0].House.Code != home.Code {
		t.Fatalf("the store's conversations %+v", talks)
	}
	badge, err := testApp.StoreHouseBadge(ctx, bid)
	noErr(t, err)
	if badge.Unread != 1 {
		t.Fatalf("the menu's number %+v", badge)
	}
	thread, err := testApp.StoreHouseThread(ctx, bid, started.ID)
	noErr(t, err)
	// another store does not open it
	_, err = testApp.StoreHouseThread(ctx, newStore(t, false).branchID, started.ID)
	wantCode(t, err, "DEAL_NOT_FOUND")
	view, err := testApp.StoreHouseTalkOf(ctx, bid, owner, thread, 0)
	noErr(t, err)
	if view.House.Code != home.Code || len(view.Messages) == 0 {
		t.Fatalf("the conversation %+v", view)
	}
	_, err = testApp.SendDeal(ctx, app.DealParty{BranchID: bid, UserID: owner}, thread, app.DealIn{Body: "可以，周六上午十点在大堂见。"})
	noErr(t, err)
	rows, err := testApp.MyDeals(ctx, asker, 0)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Kind != "house" || rows[0].Other.Name == "" || rows[0].Unread != 1 || rows[0].Side != "buyer" {
		t.Fatalf("the asker's list %+v", rows)
	}
	n, err := testApp.ReadAllStoreHouseTalks(ctx, bid, owner)
	noErr(t, err)
	if n < 0 {
		t.Fatalf("read %d", n)
	}
	// the number, looked at: counted in the store's numbers (FY57)
	num, err := testApp.RevealHouse(ctx, asker, home.Code)
	noErr(t, err)
	if num == nil {
		t.Fatal("no number")
	}
	stats, err := testApp.StoreHouseStats(ctx, bid, 7)
	noErr(t, err)
	if stats.Total.Chats != 1 || stats.Total.Reveals != 1 || len(stats.ByHome) != 1 {
		t.Fatalf("the numbers %+v", stats)
	}
}

// 停用房源 of a store (FY68): what it had up comes off, it lists nothing
// until the platform lets it, ordering goes on.
func TestStoreHouseOff(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	bid, owner := h.s.branchID, storeOwner(t, h.s)
	home, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	asker := h.lister(t)
	_, err = testApp.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "还在租吗？"})
	noErr(t, err)

	wantCode(t, testApp.HouseOffStore(ctx, adminActor(t), bid, app.MuteIn{Days: 3, Rule: 2}), "VALIDATION")
	noErr(t, testApp.HouseOffStore(ctx, adminActor(t), bid, app.MuteIn{Days: 7, Rule: 2, Note: "诱饵房源"}))
	if _, _, phase := houseRow(t, home.Code); phase != "off" {
		t.Fatalf("taken off: %s", phase)
	}
	_, err = testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	wantCode(t, err, "HOUSE_STORE_OFF")
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Details.(map[string]any)["until"] == nil {
		t.Fatalf("till when: %v", err)
	}
	acts, err := testApp.StoreHouseActions(ctx, bid)
	noErr(t, err)
	if len(acts) != 1 || acts[0].Kind != "house_off" || acts[0].Removed != 1 {
		t.Fatalf("the store's decisions %+v", acts)
	}
	// a stopped store's homes are not shown at all
	_, err = testApp.StartHouseDeal(ctx, h.lister(t), home.Code, app.DealIn{Body: "还在吗"})
	wantCode(t, err, "HOUSE_NOT_FOUND")

	noErr(t, testApp.HouseOnStore(ctx, adminActor(t), bid))
	// the store's page no longer says it is stopped
	acts, err = testApp.StoreHouseActions(ctx, bid)
	noErr(t, err)
	if len(acts) != 1 || !acts[0].Lifted {
		t.Fatalf("lifted %+v", acts)
	}
	again, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	if again.Status != "published" {
		t.Fatalf("let go %+v", again)
	}
	if _, _, phase := houseRow(t, home.Code); phase != "off" {
		t.Fatalf("what was taken off stays off: %s", phase)
	}
}

// A real estate agent signs up to list homes only (FY55): it never opens,
// its guide is the agent's, and its back office has the homes.
func TestHomesOnlyMerchant(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)

	in := signupInput(signupPhone())
	in.StoreName, in.BusinessType, in.Modes = "Manila Homes 马尼拉置业", "food", []string{"homes", "pickup"}
	_, err := a.Signup(ctx, in, "", "")
	wantCode(t, err, "VALIDATION")

	// a country where homes are closed
	var had bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_countries WHERE country_code='TH')`).Scan(&had))
	if had {
		t.Skip("homes are set in Thailand in this database")
	}
	_, err = a.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: "TH", Mode: "view", AdvanceMax: 3, DepositMax: 3, LineAdvance: 1, LineDeposit: 2,
		AreaUnit: "sqm"})
	noErr(t, err)
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM house_countries WHERE country_code='TH'`) })
	off := signupInput(signupPhone())
	off.StoreName, off.Modes = "Manila Homes 马尼拉置业", []string{"homes"}
	code, err := a.SignupOTP(ctx, off.Phone, "", "")
	noErr(t, err)
	off.Code = code
	_, err = a.Signup(ctx, off, "", "")
	wantCode(t, err, "HOMES_ONLY_CLOSED")
	_, err = a.DB.Exec(ctx, `DELETE FROM house_countries WHERE country_code='TH'`)
	noErr(t, err)

	ok := signupInput(signupPhone())
	ok.StoreName, ok.BusinessType, ok.Modes, ok.From = "Manila Homes 马尼拉置业", "food", []string{"homes"}, "homes"
	out := signup(t, ok)
	var from string
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.signup_from FROM merchants m JOIN branches b ON b.merchant_id = m.id WHERE b.id = $1`, out.BranchID).Scan(&from))
	if from != "homes" { // from the homes' own page (review bea0966 F02+F03+F04-10)
		t.Fatalf("came from %q", from)
	}
	if len(out.User.Roles) != 1 || !out.User.Roles[0].HomesOnly || out.User.Roles[0].Goods || out.User.Roles[0].HireOnly {
		t.Fatalf("roles %+v", out.User.Roles)
	}
	b, err := a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	if !b.HomesOnly() || b.BusinessType != "real_estate" || !b.Preparing {
		t.Fatalf("branch %+v", b)
	}
	// it never opens, sells nothing: no way of selling to add
	_, err = a.OpenStore(ctx, out.BranchID, false, app.Actor{Type: "user", ID: out.User.ID})
	wantCode(t, err, "HOMES_ONLY")
	g, err := a.Onboarding(ctx, out.BranchID, out.User.ID)
	noErr(t, err)
	var keys []string
	for _, s := range g.Steps {
		keys = append(keys, s.Key)
	}
	if !g.HomesOnly || !slices.Equal(keys, []string{"account", "place", "house_no", "house", "staff", "images"}) || !g.Pinned || g.Next != "house_no" {
		t.Fatalf("guide %+v", g)
	}
}
