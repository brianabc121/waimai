package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋 (docs/HOMES_DESIGN.md, 第一批上): people list their own homes to
// rent or to sell; others find them, look at the number one home at a time
// and ask in the home's conversation; the exact place of a house never
// leaves the server; the checks, the counts, the platform's decisions and
// the worker's round. Money here is only shown, never paid (§17.7).

// The money a home's page works out, by hand (FY14, FY16): 入住先付 is the
// months ahead and of deposit at the rent, and the agent's fee; a price a
// square metre is rounded to the minor unit.
func TestHouseMoney(t *testing.T) {
	one, two, three := 1, 2, 3
	// ₱38,000 a month, one ahead and two of deposit: 38,000 + 76,000 = ₱114,000
	u := app.HouseUpfrontOf(3800000, &one, &two, app.HouseAgentFee{How: "none"})
	if u.Advance != 3800000 || u.Deposit != 7600000 || u.AgentFee != 0 || u.Total != 11400000 {
		t.Fatalf("upfront %+v", u)
	}
	// ₱25,000, three and three, half a month to the agent: 75,000 + 75,000 + 12,500 = ₱162,500
	u = app.HouseUpfrontOf(2500000, &three, &three, app.HouseAgentFee{How: "months", Tenths: 5})
	if u.Advance != 7500000 || u.Deposit != 7500000 || u.AgentFee != 1250000 || u.Total != 16250000 {
		t.Fatalf("upfront with a fee %+v", u)
	}
	// not said: the line is not counted; a fee of ₱5,000 as it is
	u = app.HouseUpfrontOf(1800000, nil, &two, app.HouseAgentFee{How: "amount", Amount: 500000})
	if u.Advance != 0 || u.Deposit != 3600000 || u.AgentFee != 500000 || u.Total != 4100000 {
		t.Fatalf("upfront not said %+v", u)
	}
	// ₱18,500,000 for 52 ㎡: 18,500,000 ÷ 52 = ₱355,769.23… a square metre
	if n := app.HousePerSqmOf(1850000000, 52); n != 35576923 {
		t.Fatalf("per sqm %d", n)
	}
	// ₱6,200,000 for 24.5 ㎡: ₱253,061.22…
	if n := app.HousePerSqmOf(620000000, 24.5); n != 25306122 {
		t.Fatalf("per sqm of a half %d", n)
	}
}

// homesCity is a city with a store in it, homes open in its (fake) country.
type homesCity struct{ *market }

func newHomesCity(t *testing.T) *homesCity {
	t.Helper()
	h := &homesCity{newMarket(t)}
	houseRules(t, nil)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM house_countries WHERE country_code=$1`, h.p.cc)
	})
	return h
}

// houseRules sets the rules of homes for a test, and puts them back.
func houseRules(t *testing.T, mod func(*app.HouseRules)) {
	t.Helper()
	ctx := context.Background()
	r, err := testApp.HouseRulesOf(ctx)
	noErr(t, err)
	was := r
	if mod != nil {
		mod(&r)
	}
	_, err = testApp.SaveHouseRules(ctx, adminActor(t), r)
	noErr(t, err)
	t.Cleanup(func() { _, _ = testApp.SaveHouseRules(context.Background(), adminActor(t), was) })
}

// lister is a customer who may list homes: an order, 18, the rules, a name.
func (h *homesCity) lister(t *testing.T) int64 {
	t.Helper()
	id := eater(t, h.s)
	_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true, AgeMin: 18, Nickname: word("房东")})
	noErr(t, err)
	withFace(t, id)
	return id
}

// withFace gives a customer a picture of their own (FY20 asks one).
func withFace(t *testing.T, id int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET avatar_at = now() WHERE id=$1`, id)
	noErr(t, err)
}

// homeIn is a flat of a building of its own to rent: ₱38,000, one and two.
func (h *homesCity) homeIn(t *testing.T, who int64) app.HouseIn {
	t.Helper()
	one, two := 1, 2
	photos := make([]app.PostPhoto, 3)
	for i := range photos {
		photos[i] = upload(t, who, marketPic(t))
	}
	return app.HouseIn{Deal: "rent", Kind: "whole", Role: "owner", Building: word("Residences "), Tower: "A", FloorBand: "mid",
		Area: "Legazpi Village", Lat: h.p.lat + 0.002, Lng: h.p.lng, Beds: 1, Baths: 1, SizeSqm: 52, Furnish: "full",
		Items: []string{"aircon", "fridge"}, Price: 3800000, Advance: &one, Deposit: &two,
		Title: "一房一厅 拎包入住 " + word(""), Intro: "近地铁和超市，阳台朝东。", Photos: photos, NotesOK: true,
		Phone: "+639171234567", ShowPhone: true, Msgrs: app.HouseMsgrsMap{"viber": "+639171234567"}}
}

func (h *homesCity) listHome(t *testing.T, who int64, in app.HouseIn) *app.SavedHouse {
	t.Helper()
	out, err := testApp.CreateHouse(context.Background(), who, in, uniq("k"))
	noErr(t, err)
	return out
}

func houseRow(t *testing.T, code string) (id int64, status, phase string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id, status, phase FROM house_listings WHERE code=$1`, code).Scan(&id, &status, &phase))
	return
}

// Who may list; what a home may say; the same home once; the point of a
// house blurred, the number never on the page.
func TestHouseListing(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)

	// the notes first (发布须知, FY67)
	in := h.homeIn(t, owner)
	in.NotesOK = false
	_, err := testApp.CreateHouse(ctx, owner, in, uniq("k"))
	wantCode(t, err, "HOUSE_NOTES")
	in.NotesOK = true
	flat := h.listHome(t, owner, in)
	if flat.Status != "published" || len(flat.Flags) != 0 {
		t.Fatalf("a flat of one who ordered goes out: %+v", flat)
	}
	// the notes are asked once
	again := h.homeIn(t, owner)
	again.NotesOK = false
	again.Beds = 2

	// the same home again: one listing of an account (FY26)
	same := h.homeIn(t, owner)
	same.Building, same.Tower, same.FloorBand, same.SizeSqm = in.Building, in.Tower, in.FloorBand, 53.5
	_, err = testApp.CreateHouse(ctx, owner, same, uniq("k"))
	wantCode(t, err, "HOUSE_REPEAT")
	// another floor of the building is another home
	same.FloorBand = "high"
	h.listHome(t, owner, same)
	h.listHome(t, owner, again)

	// what is never listed, never written, a number in the text (FY28, FY66)
	bad := h.homeIn(t, owner)
	bad.Intro = "可以日租，也可以月租"
	_, err = testApp.CreateHouse(ctx, owner, bad, uniq("k"))
	wantCode(t, err, "HOUSE_BANNED")
	bad = h.homeIn(t, owner)
	bad.Intro = "只租中国人，安静"
	_, err = testApp.CreateHouse(ctx, owner, bad, uniq("k"))
	wantCode(t, err, "HOUSE_DISCRIM")
	bad = h.homeIn(t, owner)
	bad.Title = "整套出租 限女生 " + word("")
	_, err = testApp.CreateHouse(ctx, owner, bad, uniq("k"))
	wantCode(t, err, "HOUSE_GENDER")
	bad = h.homeIn(t, owner)
	bad.Intro = "看房打 09171234567"
	_, err = testApp.CreateHouse(ctx, owner, bad, uniq("k"))
	wantCode(t, err, "CONTACT_FOUND")
	bad = h.homeIn(t, owner)
	bad.Photos = bad.Photos[:2]
	_, err = testApp.CreateHouse(ctx, owner, bad, uniq("k"))
	wantCode(t, err, "HOUSE_PHOTOS")
	bad = h.homeIn(t, owner)
	bad.Price = 0
	_, err = testApp.CreateHouse(ctx, owner, bad, uniq("k"))
	wantCode(t, err, "VALIDATION")

	// a room "for women only" is fine (FY12)
	room := h.homeIn(t, owner)
	room.Kind, room.Role, room.Building, room.Street = "room", "roommate", "", word("Street ")
	room.Title = "合租单间 限女生 " + word("")
	room.Roommates = &app.HouseRoommates{People: 2, Gender: "female", Bath: "shared"}
	r := h.listHome(t, owner, room)

	// a house: its point moves 300–500 m and the page says a circle (FY8);
	// the number is a yes until looked at (FY34)
	reader := h.lister(t)
	page, err := testApp.HouseOf(ctx, r.Code, reader, nil, "zh")
	noErr(t, err)
	d := metres(page.Point.Lat, page.Point.Lng, room.Lat, room.Lng)
	if d < 250 || d > 550 || page.Point.Circle != 500 {
		t.Fatalf("a house's point is %0.f m off in a circle of %d", d, page.Point.Circle)
	}
	b, _ := json.Marshal(page)
	if strings.Contains(string(b), "9171234567") || !page.Phone || !slices.Equal(page.Messenger, []string{"viber"}) || page.Mine != nil {
		t.Fatalf("the page gives the number away: %s", b)
	}
	// a building is a public place: its point as it is
	page, err = testApp.HouseOf(ctx, flat.Code, reader, nil, "zh")
	noErr(t, err)
	if page.Point.Circle != 0 || metres(page.Point.Lat, page.Point.Lng, in.Lat, in.Lng) > 1 {
		t.Fatalf("a building's point %+v", page.Point)
	}
	if page.UpfrontOf == nil || page.UpfrontOf.Total != 11400000 || page.Upfront == nil || *page.Upfront != 11400000 {
		t.Fatalf("入住先付 %+v", page.UpfrontOf)
	}
	// the list has it, from the city
	list, err := testApp.Houses(ctx, app.HouseQuery{Viewer: reader, At: h.at(0)})
	noErr(t, err)
	if !hasHouse(list.Homes, flat.Code) || !hasHouse(list.Homes, r.Code) {
		t.Fatalf("the city's list: %d homes", len(list.Homes))
	}
	list, err = testApp.Houses(ctx, app.HouseQuery{Viewer: reader, At: h.at(0), Kinds: []string{"room"}})
	noErr(t, err)
	if hasHouse(list.Homes, flat.Code) || !hasHouse(list.Homes, r.Code) {
		t.Fatal("a room only")
	}
	// the owner sees more; the reader's visit was counted
	page, err = testApp.HouseOf(ctx, flat.Code, owner, nil, "zh")
	noErr(t, err)
	if page.Mine == nil || page.Mine.Views != 1 {
		t.Fatalf("the owner's view %+v", page.Mine)
	}
}

func hasHouse(list []*app.HouseCard, code string) bool {
	return slices.ContainsFunc(list, func(c *app.HouseCard) bool { return c.Code == code })
}

// What waits for the platform (FY31), and what it decides (FY70).
func TestHouseHeld(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)

	// money asked before seeing the home
	in := h.homeIn(t, owner)
	in.Intro = "看房前先交 2000 定金锁房"
	held := h.listHome(t, owner, in)
	if held.Status != "pending" || !slices.Contains(held.Flags, "words") {
		t.Fatalf("held %+v", held)
	}
	id, _, _ := houseRow(t, held.Code)
	reader := h.lister(t)
	_, err := testApp.HouseOf(ctx, held.Code, reader, nil, "zh")
	wantCode(t, err, "HOUSE_NOT_FOUND")
	decideLast(t, "house", id, app.DecideIn{Decision: "keep"})
	if _, status, _ := houseRow(t, held.Code); status != "published" {
		t.Fatalf("passed: %s", status)
	}
	var told int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND link=$2 AND msg_key='homes.passed'`, owner, "/homes/"+held.Code).Scan(&told))
	if told != 1 {
		t.Fatalf("the owner heard %d times", told)
	}

	// a new account's first homes (FY27): one up at a time, and they wait
	newbie, _ := customer(t)
	newName := word("新人")
	_, err = testApp.JoinCommunity(ctx, newbie, app.CommunityJoin{AgeOK: true, RulesOK: true, AgeMin: 18, Nickname: newName})
	noErr(t, err)
	// no picture of their own yet: not yet (FY20)
	_, err = testApp.CreateHouse(ctx, newbie, h.homeIn(t, newbie), uniq("k"))
	wantCode(t, err, "COMMUNITY_GATE")
	withFace(t, newbie)
	first := h.listHome(t, newbie, h.homeIn(t, newbie))
	if first.Status != "pending" || !slices.Contains(first.Flags, "new_seller") {
		t.Fatalf("a new account's first %+v", first)
	}
	// the platform's list: waiting, with its lister and its case
	rows, err := testApp.AdminHouses(ctx, app.AdminHouseQuery{Status: "pending", Q: first.Code})
	noErr(t, err)
	if len(rows) != 1 || rows[0].Code != first.Code || rows[0].Nickname != newName || rows[0].CaseID == 0 || rows[0].Photos == 0 ||
		!slices.Contains(rows[0].Flags, "new_seller") {
		t.Fatalf("the platform's list %+v", rows)
	}
	_, err = testApp.CreateHouse(ctx, newbie, h.homeIn(t, newbie), uniq("k"))
	wantCode(t, err, "HOUSE_TOO_MANY")
	// under 18 said: not yet
	young, _ := customer(t)
	_, err = testApp.JoinCommunity(ctx, young, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: word("年轻")})
	noErr(t, err)
	withFace(t, young)
	_, err = testApp.CreateHouse(ctx, young, h.homeIn(t, young), uniq("k"))
	wantCode(t, err, "COMMUNITY_GATE")

	// far under the middle price of five like it (FY31)
	for range 5 {
		x := h.lister(t)
		h.listHome(t, x, h.homeIn(t, x))
	}
	cheap := h.homeIn(t, owner)
	cheap.Price = 1500000
	low := h.listHome(t, owner, cheap)
	if low.Status != "pending" || !slices.Contains(low.Flags, "low_price") {
		t.Fatalf("a bait price %+v", low)
	}

	// another account's pictures (同图)
	thief := h.lister(t)
	copyIn := h.homeIn(t, thief)
	var token string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT photos->0->>'url' FROM house_listings WHERE code=$1`, held.Code).Scan(&token))
	pic := testPhotoBytes(t, token)
	copyIn.Photos[0] = upload(t, thief, pic)
	copied := h.listHome(t, thief, copyIn)
	if copied.Status != "pending" || !slices.Contains(copied.Flags, "same_photo") {
		t.Fatalf("pictures of another's home %+v", copied)
	}
}

// testPhotoBytes reads a picture a customer uploaded, by its address.
func testPhotoBytes(t *testing.T, url string) []byte {
	t.Helper()
	var b []byte
	tok := url[strings.LastIndex(url, "/")+1:]
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT image FROM post_photos WHERE token=$1`, tok).Scan(&b))
	return b
}

// How many, the country's caps on months, a price that goes up (FY23,
// FY27, FY30).
func TestHouseLimits(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	var codes []string
	for range 5 {
		codes = append(codes, h.listHome(t, owner, h.homeIn(t, owner)).Code)
	}
	_, err := testApp.CreateHouse(ctx, owner, h.homeIn(t, owner), uniq("k"))
	wantCode(t, err, "HOUSE_TOO_MANY")
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Details.(map[string]any)["agent"] != true {
		t.Fatalf("past five, an agent's: %v", err)
	}
	// rented: one more may go up
	noErr(t, testApp.SetHousePhase(ctx, owner, codes[0], app.HousePhaseIn{Phase: "done"}))
	h.listHome(t, owner, h.homeIn(t, owner))

	// the Philippines' law up to ₱10,000 a month: one ahead and two of deposit
	_, err = testApp.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "open", AdvanceMax: 3, DepositMax: 3,
		RentLine: 1000000, LineAdvance: 1, LineDeposit: 2, AreaUnit: "sqm"})
	noErr(t, err)
	other := h.lister(t)
	in := h.homeIn(t, other)
	three := 3
	// three bedrooms: none like it near, no middle price to be under
	in.Price, in.Deposit, in.Beds = 900000, &three, 3
	_, err = testApp.CreateHouse(ctx, other, in, uniq("k"))
	wantCode(t, err, "HOUSE_CAPS")
	in.Price = 1000100 // ₱10,001: past the line, three and three
	cheap := h.listHome(t, other, in)
	if cheap.Status != "published" {
		t.Fatalf("past the line %+v", cheap)
	}

	// up only a week after it last changed; down at once, and it shows
	in.Price = 1200000
	_, err = testApp.EditHouse(ctx, other, cheap.Code, in)
	wantCode(t, err, "HOUSE_PRICE_UP")
	in.Price = 950000
	_, err = testApp.EditHouse(ctx, other, cheap.Code, in)
	wantCode(t, err, "HOUSE_CAPS") // ₱9,500 is under the line again: two of deposit at most
	two := 2
	in.Deposit = &two
	_, err = testApp.EditHouse(ctx, other, cheap.Code, in)
	noErr(t, err)
	page, err := testApp.HouseOf(ctx, cheap.Code, owner, nil, "zh")
	noErr(t, err)
	if page.WasPrice == nil || *page.WasPrice != 1000100 || len(page.Prices) != 2 {
		t.Fatalf("降价 %+v %v", page.WasPrice, page.Prices)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET price_at = now() - interval '8 days' WHERE code=$1`, cheap.Code)
	noErr(t, err)
	in.Price, in.Deposit = 1200000, &three
	_, err = testApp.EditHouse(ctx, other, cheap.Code, in)
	noErr(t, err)
}

// A home deleted and listed again within a month keeps the day it first
// went out (FY48); renewing does not move it up.
func TestHouseRelist(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	owner := h.lister(t)
	in := h.homeIn(t, owner)
	first := h.listHome(t, owner, in)
	_, err := testApp.DB.Exec(ctx, `UPDATE house_listings SET first_published_at = now() - interval '10 days' WHERE code=$1`, first.Code)
	noErr(t, err)
	noErr(t, testApp.DeleteHouse(ctx, owner, first.Code))
	in.Photos = h.homeIn(t, owner).Photos
	again := h.listHome(t, owner, in)
	var was, now time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT first_published_at FROM house_listings WHERE code=$1),
		(SELECT first_published_at FROM house_listings WHERE code=$2)`, first.Code, again.Code).Scan(&was, &now))
	if !was.Equal(now) {
		t.Fatalf("listed again: first out %v, was %v", now, was)
	}
	// renewed early: not yet
	wantCode(t, testApp.RenewHouse(ctx, owner, again.Code), "TOO_EARLY")
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET expires_at = now() + interval '2 days' WHERE code=$1`, again.Code)
	noErr(t, err)
	noErr(t, testApp.RenewHouse(ctx, owner, again.Code))
	var left time.Duration
	var after time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT expires_at, first_published_at FROM house_listings WHERE code=$1`, again.Code).Scan(&after, &now))
	left = time.Until(after)
	if left < 29*24*time.Hour || !now.Equal(was) {
		t.Fatalf("renewed: %v left, first out %v", left, now)
	}
}

// The number, one home at a time (FY34): so many a day, too many in an hour
// and none for a while.
func TestHouseReveal(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.RevealsDay, r.RevealsHour, r.NewDay = 3, 2, 20 })
	owner := h.lister(t)
	var codes []string
	for range 4 {
		codes = append(codes, h.listHome(t, owner, h.homeIn(t, owner)).Code)
	}
	// the owner's own: always
	n, err := testApp.RevealHouse(ctx, owner, codes[0])
	noErr(t, err)
	if n.Phone != "+639171234567" || n.Messengers["viber"] == "" {
		t.Fatalf("own number %+v", n)
	}
	reader := h.lister(t)
	n, err = testApp.RevealHouse(ctx, reader, codes[0])
	noErr(t, err)
	if n.Phone != "+639171234567" || n.Left == nil || *n.Left != 2 {
		t.Fatalf("a number %+v", n)
	}
	// the same one again that day is free
	n, err = testApp.RevealHouse(ctx, reader, codes[0])
	noErr(t, err)
	if *n.Left != 2 {
		t.Fatalf("again %d left", *n.Left)
	}
	_, err = testApp.RevealHouse(ctx, reader, codes[1])
	noErr(t, err)
	// a third in the hour: none for a day
	_, err = testApp.RevealHouse(ctx, reader, codes[2])
	wantCode(t, err, "HOUSE_REVEAL_STOP")
	var stop *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT house_reveal_stop FROM community_profiles WHERE customer_id=$1`, reader).Scan(&stop))
	if stop == nil || time.Until(*stop) < 23*time.Hour {
		t.Fatalf("stopped until %v", stop)
	}
	_, err = testApp.RevealHouse(ctx, reader, codes[0])
	noErr(t, err) // seen today already
	_, err = testApp.RevealHouse(ctx, reader, codes[3])
	wantCode(t, err, "HOUSE_REVEAL_STOP")

	// the day's count, spread over the day
	slow := h.lister(t)
	for _, c := range codes[:3] {
		_, err = testApp.RevealHouse(ctx, slow, c)
		noErr(t, err)
		_, err = testApp.DB.Exec(ctx, `UPDATE house_reveals SET at = at - interval '2 hours' WHERE customer_id=$1`, slow)
		noErr(t, err)
	}
	_, err = testApp.RevealHouse(ctx, slow, codes[3])
	wantCode(t, err, "HOUSE_REVEAL_LIMIT")
	var reveals int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reveals FROM house_listings WHERE code=$1`, codes[0]).Scan(&reveals))
	if reveals != 2 {
		t.Fatalf("looked at by %d", reveals)
	}
	// no number given: nothing to look at
	in := h.homeIn(t, owner)
	in.ShowPhone, in.Phone, in.Msgrs = false, "", nil
	quiet := h.listHome(t, owner, in)
	_, err = testApp.RevealHouse(ctx, reader, quiet.Code)
	wantCode(t, err, "HOUSE_NOT_FOUND")
}

// 聊一聊 (FY33): the home's conversation in the list of conversations, the
// warning under a message that asks money first, keeping, reporting.
func TestHouseChat(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	asker := h.lister(t)

	_, err := testApp.StartHouseDeal(ctx, owner, home.Code, app.DealIn{Body: "我自己的"})
	wantCode(t, err, "VALIDATION")
	out, err := testApp.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "你好，周六可以看房吗？"})
	noErr(t, err)
	if out.ID == 0 || len(out.Tips) != 0 {
		t.Fatalf("started %+v", out)
	}
	// the owner answers like a scammer: the asker is warned
	sent, err := testApp.SendDeal(ctx, app.DealParty{CustomerID: owner}, out.ID, app.DealIn{Body: "我人在国外，先付定金，钥匙寄给你"})
	noErr(t, err)
	if !slices.Contains(sent.Tips, "abroad") || !slices.Contains(sent.Tips, "money") {
		t.Fatalf("warned of %v", sent.Tips)
	}
	again, err := testApp.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "好的"})
	noErr(t, err)
	if again.ID != out.ID {
		t.Fatal("one conversation a home and asker")
	}
	view, err := testApp.ListingDealOf(ctx, asker, out.ID, 0)
	noErr(t, err)
	if view.Kind != "house" || view.House == nil || view.House.Code != home.Code || view.Side != "buyer" {
		t.Fatalf("the conversation %+v", view)
	}
	rows, err := testApp.MyDeals(ctx, owner, 0)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Kind != "house" || rows[0].House.Code != home.Code || rows[0].Side != "seller" || rows[0].Unread != 1 {
		t.Fatalf("the owner's list %+v", rows)
	}
	// no card to meet in a home's conversation (that is a listing's)
	_, err = testApp.ProposeMeet(ctx, asker, out.ID, app.MeetIn{At: time.Now().Add(24 * time.Hour), Place: "SM Makati"})
	if err == nil {
		t.Fatal("a card to meet in a home's conversation")
	}
	page, err := testApp.HouseOf(ctx, home.Code, asker, nil, "zh")
	noErr(t, err)
	if page.MyThread != out.ID {
		t.Fatalf("my conversation %d", page.MyThread)
	}

	// kept, let go
	noErr(t, testApp.FavHouse(ctx, asker, home.Code, true))
	noErr(t, testApp.FavHouse(ctx, asker, home.Code, true))
	favs, err := testApp.MyHouseFavs(ctx, asker)
	noErr(t, err)
	if len(favs) != 1 || favs[0].Code != home.Code {
		t.Fatalf("kept %d", len(favs))
	}
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT favs FROM house_listings WHERE code=$1`, home.Code).Scan(&n))
	if n != 1 {
		t.Fatalf("kept by %d", n)
	}
	noErr(t, testApp.FavHouse(ctx, asker, home.Code, false))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT favs FROM house_listings WHERE code=$1`, home.Code).Scan(&n))
	if n != 0 {
		t.Fatalf("let go, kept by %d", n)
	}

	// three people say it does not exist: folded until the platform looks (FY63)
	id, _, _ := houseRow(t, home.Code)
	wantCode(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: owner}, app.ReportIn{Kind: "house", ID: id, Reason: "fake"}), "NOT_FOUND")
	for i := range 3 {
		who := asker
		if i > 0 {
			who = h.lister(t)
		}
		noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: who}, app.ReportIn{Kind: "house", ID: id, Reason: "fake"}))
		_, status, _ := houseRow(t, home.Code)
		if want := map[bool]string{true: "folded", false: "published"}[i == 2]; status != want {
			t.Fatalf("after %d reports: %s", i+1, status)
		}
	}
	_, err = testApp.EditHouse(ctx, owner, home.Code, h.homeIn(t, owner))
	wantCode(t, err, "HOUSE_FOLDED")
	_, err = testApp.StartHouseDeal(ctx, h.lister(t), home.Code, app.DealIn{Body: "还在吗"})
	wantCode(t, err, "HOUSE_ENDED")
	// the platform finds it real: back
	decideLast(t, "house", id, app.DecideIn{Decision: "keep"})
	if _, status, _ := houseRow(t, home.Code); status != "published" {
		t.Fatalf("kept by the platform: %s", status)
	}
}

// 停用房屋 (FY68): the platform stops a lister; what they had up comes off
// and their conversations end; let go early, they list again.
func TestHouseOff(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	asker := h.lister(t)
	out, err := testApp.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "可以养猫吗"})
	noErr(t, err)

	noErr(t, testApp.HouseOffCustomer(ctx, adminActor(t), owner, app.MuteIn{Days: 7, Rule: 3, Note: "假房源"}))
	if _, _, phase := houseRow(t, home.Code); phase != "off" {
		t.Fatalf("stopped, the home is %s", phase)
	}
	var closes *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT closes_at FROM deal_threads WHERE id=$1`, out.ID).Scan(&closes))
	if closes == nil {
		t.Fatal("its conversations end")
	}
	_, err = testApp.CreateHouse(ctx, owner, h.homeIn(t, owner), uniq("k"))
	wantCode(t, err, "HOUSE_STOPPED")
	p, err := testApp.CommunityPersonOf(ctx, owner)
	noErr(t, err)
	if p.HouseOff == nil || p.Houses != 1 {
		t.Fatalf("the platform's page of them %+v %d", p.HouseOff, p.Houses)
	}
	noErr(t, testApp.HouseOnCustomer(ctx, adminActor(t), owner))
	h.listHome(t, owner, h.homeIn(t, owner))

	// a message of the home's conversation taken down with a mute: 停用房屋, not 二手
	sent, err := testApp.SendDeal(ctx, app.DealParty{CustomerID: asker}, out.ID, app.DealIn{Body: "你这个是假的吧 " + word("")})
	noErr(t, err)
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: owner}, app.ReportIn{Kind: "deal", ID: sent.ID, Reason: "harass"}))
	decideLast(t, "deal", sent.ID, app.DecideIn{Decision: "remove", Rule: 2, MuteDays: 1})
	var house, market *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT house_off_until, market_off_until FROM community_profiles WHERE customer_id=$1`, asker).Scan(&house, &market))
	if house == nil || market != nil {
		t.Fatalf("a home's conversation stops homes: %v %v", house, market)
	}
}

// The worker's round (FY46–FY49): "还在租吗" three days before, the end,
// 谈着呢 back to open.
func TestHouseSweep(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	soon := h.listHome(t, owner, h.homeIn(t, owner))
	past := h.listHome(t, owner, h.homeIn(t, owner))
	talking := h.listHome(t, owner, h.homeIn(t, owner))
	noErr(t, testApp.SetHousePhase(ctx, owner, talking.Code, app.HousePhaseIn{Phase: "talking"}))
	_, err := testApp.DB.Exec(ctx, `UPDATE house_listings SET expires_at = CASE code WHEN $1 THEN now() + interval '2 days' ELSE now() - interval '1 minute' END
		WHERE code IN ($1, $2)`, soon.Code, past.Code)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET talking_until = now() - interval '1 minute' WHERE code=$1`, talking.Code)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	if _, _, phase := houseRow(t, past.Code); phase != "expired" {
		t.Fatalf("past its days: %s", phase)
	}
	if _, _, phase := houseRow(t, talking.Code); phase != "open" {
		t.Fatalf("谈着呢 past its days: %s", phase)
	}
	var reminded *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reminded_at FROM house_listings WHERE code=$1`, soon.Code).Scan(&reminded))
	if reminded == nil {
		t.Fatal("还在租吗")
	}
	var keys []string
	rows, err := testApp.DB.Query(ctx, `SELECT msg_key FROM customer_messages WHERE customer_id=$1 ORDER BY id`, owner)
	noErr(t, err)
	for rows.Next() {
		var k string
		noErr(t, rows.Scan(&k))
		keys = append(keys, k)
	}
	noErr(t, rows.Err())
	for _, k := range []string{"homes.ending_rent", "homes.expired", "homes.open_again"} {
		if !slices.Contains(keys, k) {
			t.Fatalf("the owner heard %v, not %s", keys, k)
		}
	}
	// the ended one comes back by renewing, as a new one
	noErr(t, testApp.RenewHouse(ctx, owner, past.Code))
	if _, _, phase := houseRow(t, past.Code); phase != "open" {
		t.Fatalf("renewed: %s", phase)
	}
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	n := 0
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='homes.ending_rent'`, owner).Scan(&n))
	if n != 1 {
		t.Fatalf("asked %d times", n)
	}
}
