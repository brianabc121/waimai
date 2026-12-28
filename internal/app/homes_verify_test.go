package app_test

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 产权核验 and 执照核对 (docs/HOMES_DESIGN.md FY56, FY59, §23.10).

func checkedHomes(t *testing.T, h *homesCity, tab string) []string {
	t.Helper()
	list, err := testApp.Houses(context.Background(), app.HouseQuery{PlazaID: plazaOf(t, h.s), Tab: tab, Checked: true})
	noErr(t, err)
	var codes []string
	for _, c := range list.Homes {
		codes = append(codes, c.Code)
	}
	return codes
}

func adminCheckOf(t *testing.T, status, code string) *app.AdminHouseCheck {
	t.Helper()
	list, err := testApp.AdminHouseChecks(context.Background(), status, 0)
	noErr(t, err)
	for _, x := range list {
		if x.Code == code {
			return x
		}
	}
	return nil
}

// A person sends the papers of a home one photo at a time, then all at
// once; the platform looks at each, sealed, every look written down; no,
// with why; yes, the home is 产权已核验 (or for a sublet 转租已核验) for 180
// days, till it moves; the papers are deleted 30 days after.
func TestHouseChecks(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	in := h.homeIn(t, owner)
	home := h.listHome(t, owner, in)
	admin := adminActor(t)

	c, err := testApp.HouseCheckOf(ctx, owner, home.Code)
	noErr(t, err)
	if c.Status != "none" || !slices.Equal(c.Kinds, []string{"title", "lease"}) || c.Max != 8 || c.Papers != nil {
		t.Fatalf("nothing sent %+v", c)
	}
	// another's home is no one's to send
	other := h.lister(t)
	_, err = testApp.HouseCheckOf(ctx, other, home.Code)
	wantCode(t, err, "HOUSE_NOT_FOUND")
	_, err = testApp.AddHouseCheckFile(ctx, other, home.Code, app.Upload{Data: realJPEG(t, 40, 30)})
	wantCode(t, err, "HOUSE_NOT_FOUND")

	// nothing to send yet; a photo is a JPEG
	_, err = testApp.SendHouseCheck(ctx, owner, home.Code, app.HouseCheckIn{Kind: "title"})
	wantCode(t, err, "HOUSE_CHECK_EMPTY")
	_, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: []byte("not a photo")})
	wantCode(t, err, "VALIDATION")
	deed := realJPEG(t, 60, 40)
	c, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: deed})
	noErr(t, err)
	_, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: realJPEG(t, 50, 40)})
	noErr(t, err)
	c, err = testApp.DropHouseCheckFile(ctx, owner, home.Code, 2)
	noErr(t, err)
	if c.Status != "draft" || !slices.Equal(c.Files, []int{1}) {
		t.Fatalf("a draft %+v", c)
	}
	// eight at most, a place taken out given again
	for range 7 {
		c, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: realJPEG(t, 30, 30)})
		noErr(t, err)
	}
	if !slices.Equal(c.Files, []int{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("eight %v", c.Files)
	}
	_, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: realJPEG(t, 30, 30)})
	wantCode(t, err, "HOUSE_CHECK_FULL")
	for n := 3; n <= 8; n++ {
		_, err = testApp.DropHouseCheckFile(ctx, owner, home.Code, n)
		noErr(t, err)
	}
	// sealed where it is kept: not the photo as it was sent
	var kept []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT f.image FROM house_check_files f JOIN house_checks c ON c.id = f.check_id
		JOIN house_listings h ON h.id = c.house_id WHERE h.code=$1 AND f.n=1`, home.Code).Scan(&kept))
	if len(kept) == 0 || bytes.Contains(kept, deed[:64]) {
		t.Fatal("the papers are kept as they were sent")
	}

	// a person sends the title or a lease, not a store's mandate
	_, err = testApp.SendHouseCheck(ctx, owner, home.Code, app.HouseCheckIn{Kind: "mandate"})
	wantCode(t, err, "VALIDATION")
	c, err = testApp.SendHouseCheck(ctx, owner, home.Code, app.HouseCheckIn{Kind: "title", Note: " 产权证在我妈名下，附了她的委托 "})
	noErr(t, err)
	if c.Status != "pending" || c.SentAt == nil || c.Note != "产权证在我妈名下，附了她的委托" {
		t.Fatalf("sent %+v", c)
	}
	// while it waits it is not changed
	_, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: realJPEG(t, 30, 30)})
	wantCode(t, err, "HOUSE_CHECK_WAITING")
	mine, err := testApp.MyHouses(ctx, owner, "")
	noErr(t, err)
	if len(mine) == 0 || mine[0].Code != home.Code || mine[0].Check != "pending" {
		t.Fatalf("my homes %+v", mine)
	}

	// the platform's list: the home beside its photos; a look is written down
	x := adminCheckOf(t, "pending", home.Code)
	if x == nil || x.Kind != "title" || !slices.Equal(x.Files, []int{1, 2}) || x.Building != in.Building || x.Customer != owner || x.Before != 0 {
		t.Fatalf("the platform's %+v", x)
	}
	f, err := testApp.AdminHouseCheckFile(ctx, admin, x.ID, 1)
	noErr(t, err)
	if !bytes.Equal(f.Data, deed) {
		t.Fatal("the photo is not the one sent")
	}
	var looks int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='house.check_file_viewed' AND target_id=$1`, x.ID).Scan(&looks))
	if looks != 1 {
		t.Fatalf("%d looks written down", looks)
	}
	_, err = testApp.AdminHouseCheckFile(ctx, admin, x.ID, 5)
	wantCode(t, err, "NOT_FOUND")

	// no, with why; the lister hears it
	wantCode(t, testApp.DecideHouseCheck(ctx, admin, x.ID, app.HouseCheckDecision{}), "VALIDATION")
	noErr(t, testApp.DecideHouseCheck(ctx, admin, x.ID, app.HouseCheckDecision{Reason: "产权证上的地址是 12 楼，房源写的是 20 楼"}))
	wantCode(t, testApp.DecideHouseCheck(ctx, admin, x.ID, app.HouseCheckDecision{OK: true}), "HOUSE_CHECK_DECIDED")
	if toldKey(t, owner, "homes.check_refused") != 1 {
		t.Fatal("the lister was not told no")
	}
	c, err = testApp.HouseCheckOf(ctx, owner, home.Code)
	noErr(t, err)
	if c.Status != "refused" || c.Reason == "" || c.Papers != nil || len(c.Files) != 2 {
		t.Fatalf("refused %+v", c)
	}
	if slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("refused papers are a mark")
	}

	// again, a sublet's lease: yes
	_, err = testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: realJPEG(t, 30, 30)})
	noErr(t, err)
	_, err = testApp.SendHouseCheck(ctx, owner, home.Code, app.HouseCheckIn{Kind: "lease"})
	noErr(t, err)
	x = adminCheckOf(t, "pending", home.Code)
	if x == nil || x.Before != 1 || !slices.Equal(x.Files, []int{1}) {
		t.Fatalf("again %+v", x)
	}
	noErr(t, testApp.DecideHouseCheck(ctx, admin, x.ID, app.HouseCheckDecision{OK: true}))
	if toldKey(t, owner, "homes.check_ok") != 1 {
		t.Fatal("the lister was not told yes")
	}
	page, err := testApp.HouseOf(ctx, home.Code, other, nil, "zh")
	noErr(t, err)
	if page.Papers == nil || page.Papers.Kind != "lease" || page.Papers.Until.Sub(page.Papers.At).Hours() != 180*24 {
		t.Fatalf("the mark %+v", page.Papers)
	}
	if !slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("a checked home is not in 已核验")
	}
	// 180 days on, no mark
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET papers_ok_at = now() - interval '181 days' WHERE code=$1`, home.Code)
	noErr(t, err)
	page, err = testApp.HouseOf(ctx, home.Code, other, nil, "zh")
	noErr(t, err)
	if page.Papers != nil || slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("a mark of 181 days ago")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET papers_ok_at = now() WHERE code=$1`, home.Code)
	noErr(t, err)
	// changed, but where it is: still; moved to another building: gone
	in.Intro = "近地铁和超市，阳台朝东，刚换了新冰箱。"
	_, err = testApp.EditHouse(ctx, owner, home.Code, in)
	noErr(t, err)
	if page, _ = testApp.HouseOf(ctx, home.Code, owner, nil, "zh"); page.Papers == nil {
		t.Fatal("an edit of its words took the mark")
	}
	in.Building = word("Other Residences ")
	_, err = testApp.EditHouse(ctx, owner, home.Code, in)
	noErr(t, err)
	if page, _ = testApp.HouseOf(ctx, home.Code, owner, nil, "zh"); page.Papers != nil {
		t.Fatal("a home moved keeps its mark")
	}

	// 30 days after the platform decided, the papers are deleted
	_, err = testApp.DB.Exec(ctx, `UPDATE house_checks SET decided_at = now() - interval '31 days' WHERE id=$1`, x.ID)
	noErr(t, err)
	// a draft left a day goes too
	second := h.homeIn(t, owner)
	second.Beds = 2
	two := h.listHome(t, owner, second)
	_, err = testApp.AddHouseCheckFile(ctx, owner, two.Code, app.Upload{Data: realJPEG(t, 30, 30)})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_checks c SET created_at = now() - interval '25 hours' FROM house_listings h WHERE h.id = c.house_id AND h.code=$1`, two.Code)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	_, err = testApp.AdminHouseCheckFile(ctx, admin, x.ID, 1)
	wantCode(t, err, "HOUSE_CHECK_FILES_GONE")
	var files int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM house_check_files WHERE check_id=$1`, x.ID).Scan(&files))
	if files != 0 {
		t.Fatalf("%d photos kept", files)
	}
	if c, _ = testApp.HouseCheckOf(ctx, owner, two.Code); c.Status != "none" {
		t.Fatalf("an old draft %+v", c)
	}
	if ok := adminCheckOf(t, "ok", home.Code); ok == nil || !ok.FilesGone {
		t.Fatalf("decided %+v", ok)
	}

	// taken back while it waits: deleted at once
	_, err = testApp.AddHouseCheckFile(ctx, owner, two.Code, app.Upload{Data: realJPEG(t, 30, 30)})
	noErr(t, err)
	_, err = testApp.SendHouseCheck(ctx, owner, two.Code, app.HouseCheckIn{Kind: "title"})
	noErr(t, err)
	c, err = testApp.DropHouseCheck(ctx, owner, two.Code)
	noErr(t, err)
	if c.Status != "none" || adminCheckOf(t, "pending", two.Code) != nil {
		t.Fatalf("taken back %+v", c)
	}
	_, err = testApp.DropHouseCheck(ctx, owner, two.Code)
	wantCode(t, err, "HOUSE_CHECK_NOT_FOUND")
}

// A store sends its exclusive mandate; the platform checks the numbers the
// stores wrote (FY56): a store's checked number is a mark of its homes, for
// a year, and a changed number is not checked.
func TestStoreHouseChecks(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h.agentCountry(t)
	bid, owner, brand := h.s.branchID, storeOwner(t, h.s), mainBrand(t, h.s.branchID)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: word("REB ")}))
	agent, err := testApp.CreateStaff(ctx, bid, app.NewUser{Username: uniq("agent"), Password: "password1", DisplayName: "Ana Cruz", Role: "manager"})
	noErr(t, err)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{UserID: agent, Number: word("PRC ")}))
	in := h.storeHomeIn(t)
	in.AgentID = agent
	home, err := testApp.CreateStoreHouse(ctx, bid, owner, in, uniq("k"))
	noErr(t, err)
	admin := adminActor(t)

	c, err := testApp.StoreHouseCheckOf(ctx, bid, home.Code)
	noErr(t, err)
	if !slices.Equal(c.Kinds, []string{"title", "mandate"}) {
		t.Fatalf("a store's %+v", c)
	}
	// another store's home is not this one's
	stranger := newStore(t, false)
	_, err = testApp.StoreHouseCheckOf(ctx, stranger.branchID, home.Code)
	wantCode(t, err, "HOUSE_NOT_FOUND")
	_, err = testApp.AddStoreHouseCheckFile(ctx, bid, agent, home.Code, app.Upload{Data: realJPEG(t, 30, 30)})
	noErr(t, err)
	_, err = testApp.SendStoreHouseCheck(ctx, bid, agent, home.Code, app.HouseCheckIn{Kind: "lease"})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SendStoreHouseCheck(ctx, bid, agent, home.Code, app.HouseCheckIn{Kind: "mandate"})
	noErr(t, err)
	x := adminCheckOf(t, "pending", home.Code)
	if x == nil || x.BranchID != bid || x.Staff != "Ana Cruz" || x.Customer != 0 {
		t.Fatalf("a store's asking %+v", x)
	}
	noErr(t, testApp.DecideHouseCheck(ctx, admin, x.ID, app.HouseCheckDecision{OK: true}))
	list, err := testApp.StoreHouses(ctx, bid, app.StoreHouseQuery{Tab: "all"})
	noErr(t, err)
	if len(list.Homes) == 0 || list.Homes[0].Code != home.Code || list.Homes[0].Check != "ok" || list.Homes[0].Papers == nil || list.Homes[0].Papers.Kind != "mandate" {
		t.Fatalf("the store's list %+v", list.Homes)
	}

	// the numbers: both wait to be checked
	lic, err := testApp.AdminHouseLicenses(ctx, app.AdminHouseLicenseQuery{Todo: true, Country: h.p.cc})
	noErr(t, err)
	var store, person *app.AdminHouseLicense
	for _, l := range lic {
		if l.BranchID == bid && l.Of == "brand" {
			store = l
		}
		if l.BranchID == bid && l.Of == "staff" {
			person = l
		}
	}
	if store == nil || person == nil || store.NoName != "PRC REB" || person.NoName != "PRC" || store.CheckURL != "https://example.org/verify" ||
		person.Person != "Ana Cruz" || store.Homes != 1 || person.Homes != 1 || store.Fresh {
		t.Fatalf("the numbers %+v %+v", store, person)
	}
	noErr(t, testApp.CheckHouseLicense(ctx, admin, store.ID, store.Number, true))
	lic, err = testApp.AdminHouseLicenses(ctx, app.AdminHouseLicenseQuery{Todo: true, Country: h.p.cc})
	noErr(t, err)
	for _, l := range lic {
		if l.ID == store.ID {
			t.Fatal("a checked number still to do")
		}
	}
	page, err := testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Lister.StoreNo == nil || page.Lister.StoreNo.Checked == nil {
		t.Fatalf("the store's number %+v", page.Lister.StoreNo)
	}
	var audits int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='house.license_checked' AND target_id=$1`, store.ID).Scan(&audits))
	if audits != 1 {
		t.Fatalf("%d written down", audits)
	}
	// without the papers' mark the number alone is 已核验
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET papers_ok_at = NULL, papers_kind = '' WHERE code=$1`, home.Code)
	noErr(t, err)
	if !slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("a home of a checked store is not in 已核验")
	}
	// the same number written again stays checked; another is not
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: store.Number}))
	if !slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("the same number written again is no longer checked")
	}
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: word("REB ")}))
	if slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("a changed number is still checked")
	}
	// the number the platform looked up is no longer the store's: not marked
	// (review bea0966 F26b-14)
	wantCode(t, testApp.CheckHouseLicense(ctx, admin, store.ID, store.Number, true), "LICENSE_CHANGED")
	if slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("a number nobody looked up is checked")
	}
	var number string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT number FROM house_licenses WHERE id=$1`, store.ID).Scan(&number))
	// taken back
	noErr(t, testApp.CheckHouseLicense(ctx, admin, store.ID, number, true))
	noErr(t, testApp.CheckHouseLicense(ctx, admin, store.ID, "", false))
	if slices.Contains(checkedHomes(t, h, "rent"), home.Code) {
		t.Fatal("a number no longer checked is a mark")
	}
	wantCode(t, testApp.CheckHouseLicense(ctx, admin, 0, "", true), "NOT_FOUND")
}

// A presale's license to sell the platform found in the official list: the
// page says 平台查过 beside the number; the number changed, it is not (FY58).
func TestHousePresaleChecked(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h.agentCountry(t)
	bid, owner, brand := h.s.branchID, storeOwner(t, h.s), mainBrand(t, h.s.branchID)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: word("REB ")}))
	pre := h.storeHomeIn(t)
	pre.Deal, pre.Kind, pre.Role, pre.Price, pre.Advance, pre.Deposit = "sale", "presale", "developer", 1250000000, nil, nil
	pre.Handover, pre.TitleType, pre.ForeignOK, pre.LicenseNo = "2028-06", "contract", "yes", word("LTS No. ")
	home, err := testApp.CreateStoreHouse(ctx, bid, owner, pre, uniq("k"))
	noErr(t, err)
	id, _, _ := houseRow(t, home.Code)
	decideLast(t, "house", id, app.DecideIn{Decision: "keep"})
	admin := adminActor(t)

	// on 执照核对 with the presales, not with the stores' numbers
	todo := func() []*app.AdminHouseLicense {
		t.Helper()
		l, err := testApp.AdminHouseLicenses(ctx, app.AdminHouseLicenseQuery{Todo: true, Presale: true, Country: h.p.cc, Q: home.Code})
		noErr(t, err)
		return l
	}
	l := todo()
	if len(l) != 1 || l[0].ID != id || l[0].Of != "presale" || l[0].Number != pre.LicenseNo || l[0].Code != home.Code || l[0].Fresh || l[0].Store == "" {
		t.Fatalf("the presale to look up %+v", l)
	}
	stores, err := testApp.AdminHouseLicenses(ctx, app.AdminHouseLicenseQuery{Country: h.p.cc})
	noErr(t, err)
	for _, x := range stores {
		if x.Of == "presale" {
			t.Fatal("a presale among the stores' numbers")
		}
	}
	page, err := testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Presale == nil || page.Presale.Number != pre.LicenseNo || page.Presale.Checked != nil {
		t.Fatalf("not looked up yet %+v", page.Presale)
	}

	noErr(t, testApp.CheckHousePresale(ctx, admin, id, pre.LicenseNo, true))
	if len(todo()) != 0 {
		t.Fatal("a presale looked up is still to do")
	}
	page, err = testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Presale == nil || page.Presale.Checked == nil {
		t.Fatalf("平台查过 %+v", page.Presale)
	}
	var audits int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='house.presale_checked' AND target_id=$1`, id).Scan(&audits))
	if audits != 1 {
		t.Fatalf("%d written down", audits)
	}

	// the store writes it again as it was: still looked up; another number:
	// not (an edited presale waits for the platform again: read the row)
	looked := func() bool {
		t.Helper()
		var on bool
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT license_checked_at IS NOT NULL FROM house_listings WHERE id=$1`, id).Scan(&on))
		return on
	}
	again, err := testApp.StoreHouseOf(ctx, bid, home.Code)
	noErr(t, err)
	again.Intro += " 样板间可以看。"
	_, err = testApp.EditStoreHouse(ctx, bid, owner, home.Code, *again)
	noErr(t, err)
	if !looked() {
		t.Fatal("the same number written again is no longer looked up")
	}
	again.LicenseNo = word("LTS No. ")
	_, err = testApp.EditStoreHouse(ctx, bid, owner, home.Code, *again)
	noErr(t, err)
	if looked() {
		t.Fatal("a new number is looked up")
	}

	// taken back; not a presale's
	wantCode(t, testApp.CheckHousePresale(ctx, admin, id, pre.LicenseNo, true), "LICENSE_CHANGED")
	noErr(t, testApp.CheckHousePresale(ctx, admin, id, again.LicenseNo, true))
	noErr(t, testApp.CheckHousePresale(ctx, admin, id, "", false))
	if len(todo()) != 1 {
		t.Fatal("taken back, it is to do again")
	}
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{UserID: owner, Number: word("PRC ")}))
	rent, err := testApp.CreateStoreHouse(ctx, bid, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	rid, _, _ := houseRow(t, rent.Code)
	wantCode(t, testApp.CheckHousePresale(ctx, admin, rid, "", true), "NOT_FOUND")
}
