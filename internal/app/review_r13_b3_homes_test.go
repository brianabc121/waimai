package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy): homes.

// B51a-2: every line of a listing a reader sees is checked: the tower, the
// note of the agent's fee; a license to sell for its words only.
func TestR13HomeEveryLineChecked(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	who := h.lister(t)
	in := h.homeIn(t, who)
	in.Tower = "加微 hippo_rent88"
	_, err := a.CreateHouse(ctx, who, in, uniq("k"))
	wantCode(t, err, "CONTACT_FOUND")
	for name, mod := range map[string]func(*app.HouseIn){
		"the tower": func(in *app.HouseIn) { in.Tower = "09171234567" },
		"the agent fee's note": func(in *app.HouseIn) {
			in.Fees.AgentFee = app.HouseAgentFee{How: "other", Note: "打 09171234567 可免"}
		},
	} {
		in := h.storeHomeIn(t)
		mod(&in)
		_, err := a.CreateStoreHouse(ctx, h.s.branchID, storeOwner(t, h.s), in, uniq("k"))
		if err == nil || ypCode(t, err) != "CONTACT_FOUND" {
			t.Fatalf("%s: a number goes out: %v", name, err)
		}
	}
	// a license to sell is a number itself: it is looked at with the presale,
	// and what is never listed here is not in it
	presale := func(no string) (*app.SavedHouse, error) {
		in := h.storeHomeIn(t)
		in.Deal, in.Kind, in.Role, in.Advance, in.Deposit = "sale", "presale", "developer", nil, nil
		in.TitleType, in.ForeignOK = "contract", "yes"
		in.Fees, in.Handover, in.LicenseNo = app.HouseFees{AgentFee: app.HouseAgentFee{How: "none"}}, fmt.Sprintf("%d-06", time.Now().Year()+2), no
		return a.CreateStoreHouse(ctx, h.s.branchID, storeOwner(t, h.s), in, uniq("k"))
	}
	if out, err := presale("041-87321"); err != nil || out.Status != "pending" {
		t.Fatalf("a license's number is taken for a phone's: %v %+v", err, out)
	}
	_, err = presale("日租 041")
	wantCode(t, err, "HOUSE_BANNED")
}

// B51a-4 (= F26b-13): papers sent for one address are not decided for
// another: moved, the ones waiting go with the old place.
func TestR13HomePapersOfTheOldPlace(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	who := h.lister(t)
	in := h.homeIn(t, who)
	home := h.listHome(t, who, in)
	id, _, _ := houseRow(t, home.Code)
	waiting := func() int {
		return countOf(t, `SELECT count(*) FROM house_checks WHERE house_id = $1 AND status IN ('draft', 'pending')`, id)
	}
	var check int64
	send := func() {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO house_checks (house_id, customer_id, kind, status, sent_at)
			VALUES ($1, $2, 'title', 'pending', now()) RETURNING id`, id, who).Scan(&check))
	}
	send()
	// the words alone changed: the papers still wait
	in.Intro = "朝东，安静，近地铁。"
	_, err := a.EditHouse(ctx, who, home.Code, in)
	noErr(t, err)
	if n := waiting(); n != 1 {
		t.Fatalf("the words changed: %d papers wait", n)
	}
	in.Building, in.Tower = word("Residences "), "C"
	_, err = a.EditHouse(ctx, who, home.Code, in)
	noErr(t, err)
	if n := waiting(); n != 0 {
		t.Fatalf("another building: %d papers wait", n)
	}
	if err := a.DecideHouseCheck(ctx, adminActor(t), check, app.HouseCheckDecision{OK: true}); err == nil {
		t.Fatal("the papers of the old place were passed")
	}
	if n := countOf(t, `SELECT count(*) FROM house_listings WHERE id = $1 AND papers_ok_at IS NOT NULL`, id); n != 0 {
		t.Fatal("the new place is marked as checked")
	}
}

// B51a-5: a home the lists leave out does not open by its link, nor give its
// number, to others: its lister's community switched off, homes off in its
// country. Its lister still opens it.
func TestR13HomeLinkFollowsTheLists(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	who, reader := h.lister(t), h.lister(t)
	home := h.listHome(t, who, h.homeIn(t, who))
	opens := func(step string, want bool) {
		t.Helper()
		for _, viewer := range []int64{0, reader} {
			_, err := a.HouseOf(ctx, home.Code, viewer, nil, "zh")
			if want {
				noErr(t, err)
			} else {
				wantCode(t, err, "HOUSE_NOT_FOUND")
			}
		}
		if _, err := a.RevealHouse(ctx, reader, home.Code); (err == nil) != want {
			t.Fatalf("%s: the number: %v", step, err)
		}
		if _, err := a.HouseOf(ctx, home.Code, who, nil, "zh"); err != nil {
			t.Fatalf("%s: the lister: %v", step, err)
		}
	}
	opens("as it is", true)
	tamper(t, `UPDATE community_profiles SET off_at = now() WHERE customer_id = $1`, who)
	opens("the lister's community off", false)
	tamper(t, `UPDATE community_profiles SET off_at = NULL WHERE customer_id = $1`, who)
	_, err := a.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "off", AdvanceMax: 3, DepositMax: 3, AreaUnit: "sqm"})
	noErr(t, err)
	opens("homes off in the country", false)
	_, err = a.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "open", AdvanceMax: 3, DepositMax: 3, AreaUnit: "sqm"})
	noErr(t, err)
	opens("open again", true)
}

// B51a-13: a price put up and down again is no cut: 降 counts from the
// lowest price asked in the last 30 days.
func TestR13HomeCutFromTheLowest(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	who := h.lister(t)
	in := h.homeIn(t, who)
	home := h.listHome(t, who, in)
	id, _, _ := houseRow(t, home.Code)
	price := func(p int64) (was *int64) {
		t.Helper()
		in.Price = p
		_, err := a.EditHouse(ctx, who, home.Code, in)
		noErr(t, err)
		noErr(t, a.DB.QueryRow(ctx, `SELECT was_price FROM house_listings WHERE id = $1`, id).Scan(&was))
		return was
	}
	// ₱38,000, eight days on ₱42,000, the next minute ₱38,000: no cut
	age := func(days int) {
		tamper(t, `UPDATE house_prices SET at = at - make_interval(days => $2) WHERE house_id = $1`, id, days)
		tamper(t, `UPDATE house_listings SET price_at = price_at - make_interval(days => $2) WHERE id = $1`, id, days)
	}
	age(8)
	if was := price(4200000); was != nil {
		t.Fatalf("put up: was %d", *was)
	}
	if was := price(3800000); was != nil {
		t.Fatalf("back where it was: 降 from %d", *was)
	}
	// ₱36,000 is a cut, of ₱2,000 and not ₱6,000
	if was := price(3600000); was == nil || *was != 3800000 {
		t.Fatalf("cut: was %v", was)
	}
}

// B51b-5: a store's home goes to the plaza's feed by the rules of its posts: a
// new store's, or one's decided against lately, is looked at first. B51b-6: a
// customer's line with it is looked at first as a post of theirs is.
func TestR13HomesToTheFeedByTheRules(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	h.p.mode(t, "open", "")
	houseRules(t, func(r *app.HouseRules) { r.NewDay, r.StoreNewHeld = 20, 0 })
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld = 1 })
	who := h.lister(t)
	home := h.listHome(t, who, h.homeIn(t, who))
	noErr(t, a.SavePlaza(ctx, adminActor(t), housePlaza(t, home.Code), app.PlazaIn{Name: h.p.city, Names: map[string]string{}, Open: "on"}))
	fed, err := a.HouseToFeed(ctx, app.HouseByCustomer(who), home.Code, app.HouseFeedIn{Words: "周末可以看房 " + word("")})
	noErr(t, err)
	if st := postStatus(t, "post", fed.PostID); st != "pending" || fed.Status != "pending" {
		t.Fatalf("a newcomer's first: %s, told %s", st, fed.Status)
	}
	// one with no words, its home looked at first: one look lets both out
	waits := h.listHome(t, who, h.homeIn(t, who))
	tamper(t, `UPDATE house_listings SET status = 'pending' WHERE code = $1`, waits.Code)
	tamper(t, `UPDATE posts SET created_at = created_at - interval '1 hour' WHERE id = $1`, fed.PostID)
	fed, err = a.HouseToFeed(ctx, app.HouseByCustomer(who), waits.Code, app.HouseFeedIn{})
	noErr(t, err)
	if st := postStatus(t, "post", fed.PostID); st != "published" || fed.Status != "waiting" {
		t.Fatalf("a post of a home looked at first: %s, told %s", st, fed.Status)
	}
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld = 0 })
	second := h.listHome(t, who, h.homeIn(t, who))
	tamper(t, `UPDATE community_profiles SET muted_until = now() + interval '1 day' WHERE customer_id = $1`, who)
	if _, err = a.HouseToFeed(ctx, app.HouseByCustomer(who), second.Code, app.HouseFeedIn{}); err == nil {
		t.Fatal("one kept quiet in the community sends it")
	}

	// a store whose post was taken down last week: a person looks first
	bid, boss := h.s.branchID, storeOwner(t, h.s)
	tamper(t, `UPDATE branches SET opened_at = now() - interval '200 days' WHERE id = $1`, bid)
	feed := func() (plaza, status string) {
		t.Helper()
		x, err := a.CreateStoreHouse(ctx, bid, boss, h.storeHomeIn(t), uniq("k"))
		noErr(t, err)
		f, err := a.HouseToFeed(ctx, app.HouseByStore(bid, boss), x.Code, app.HouseFeedIn{})
		noErr(t, err)
		noErr(t, a.DB.QueryRow(ctx, `SELECT plaza, status FROM posts WHERE id = $1`, f.PostID).Scan(&plaza, &status))
		return plaza, status
	}
	if p, st := feed(); p != "in" || st != "published" {
		t.Fatalf("an old store's first of the day: %s %s", p, st)
	}
	tamper(t, `INSERT INTO moderation_actions (branch_id, kind, target_kind, target_id, rule) VALUES ($1, 'remove', 'post', 0, 1)`, bid)
	if p, _ := feed(); p != "held" {
		t.Fatalf("a store decided against last week: %s", p)
	}
}

// B51b-16: a building's page for search engines counts what it lists: a home
// kept from search engines is in none of its numbers.
func TestR13BuildingPageCountsWhatItLists(t *testing.T) {
	need(t)
	a := seoApp(t)
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	for range 2 {
		h.p.in(t, newStore(t, false), 0.01)
	}
	citySlug(t, h.s)
	tower := word("Count Tower ")
	var homes []*app.SavedHouse
	var shy int64
	for i, price := range []int64{3200000, 3600000, 9900000} {
		who := h.lister(t)
		in := h.homeIn(t, who)
		in.Building, in.Price = tower, price
		homes = append(homes, h.listHome(t, who, in))
		if i == 2 {
			shy = who
		}
	}
	page := "/homes/b/" + houseBuildingOf(t, homes[0].Code)
	if pg := pageAt(t, a, page); !strings.Contains(pg.Body, "$99,000") {
		t.Fatalf("all three: %s", pg.Body)
	}
	tamper(t, `UPDATE community_profiles SET search_ok = false WHERE customer_id = $1`, shy)
	pg := pageAt(t, seoApp(t), page)
	if strings.Contains(pg.Body, "$99,000") || strings.Contains(pg.Body, homes[2].Code) || !strings.Contains(pg.Body, "$32,000–$36,000/月") {
		t.Fatalf("one kept from search engines: %s", pg.Body)
	}
}

// B51c-1: a wrong code for "还在租" counts, five and it is no more; B51c-21:
// the code is texted for a home of theirs with the yellow bar only.
func TestR13HomeKeepCode(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	who := h.lister(t)
	home, plain := h.listHome(t, who, h.homeIn(t, who)), h.listHome(t, who, h.homeIn(t, who))
	id, _, _ := houseRow(t, home.Code)
	tamper(t, `UPDATE house_listings SET said_gone_at = now() WHERE id = $1`, id)
	for _, x := range []struct {
		who  int64
		code string
	}{{who, plain.Code}, {h.lister(t), home.Code}, {who, "ZZZZZZZZ"}, {who, "x"}} {
		_, err := a.HouseKeepCode(ctx, x.who, x.code, "127.0.0.1")
		wantCode(t, err, "HOUSE_NOT_FOUND")
	}
	code, err := a.HouseKeepCode(ctx, who, home.Code, "127.0.0.1")
	noErr(t, err)
	// another home of theirs, with the right code: it is not said whether it was right
	wantCode(t, a.KeepHouse(ctx, app.HouseByCustomer(who), plain.Code, code), "HOUSE_NOT_FOUND")
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for range 5 {
		wantCode(t, a.KeepHouse(ctx, app.HouseByCustomer(who), home.Code, wrong), "OTP_INVALID")
	}
	if err := a.KeepHouse(ctx, app.HouseByCustomer(who), home.Code, code); err == nil {
		t.Fatal("the right code after five wrong ones")
	}
}

// B51c-3, B51c-12: the reason a visit is called off for meets what a message
// does, and is kept in the conversation alone, sealed. B51c-13: what is said
// of a visit and what is answered show no number on the home's page.
func TestR13ViewingWords(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	visitor := h.lister(t)
	note, why := "带一只小狗方便吗 "+word(""), "那天要出差了 "+word("")
	out, err := a.AskHouseViewing(ctx, visitor, home.Code, app.HouseViewingIn{At: time.Now().Add(48 * time.Hour), People: 2, Note: note})
	noErr(t, err)
	var vid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM house_viewings WHERE thread_id = $1`, out.ID).Scan(&vid))
	banned := word("禁词")
	_, err = a.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: banned, Kind: "block", Rule: 1})
	noErr(t, err)
	wantCode(t, a.AnswerHouseViewing(ctx, app.DealParty{CustomerID: owner}, vid, app.HouseViewingAnswer{Do: "cancel", Note: banned}), "WORDS_BLOCKED")
	noErr(t, a.AnswerHouseViewing(ctx, app.DealParty{CustomerID: owner}, vid, app.HouseViewingAnswer{Do: "cancel", Note: why}))
	for _, q := range []string{`SELECT count(*) FROM house_viewings v WHERE to_jsonb(v)::text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM deal_messages m WHERE to_jsonb(m)::text LIKE '%' || $1 || '%'`} {
		for _, s := range []string{note, why} {
			if n := countOf(t, q, strings.TrimSpace(s)); n != 0 {
				t.Fatalf("%q is kept as it is: %s", s, q)
			}
		}
	}
	for _, who := range []int64{visitor, owner} {
		list, err := a.MyHouseViewings(ctx, who)
		noErr(t, err)
		if len(list) != 1 || list[0].Note != note || list[0].Reason != why {
			t.Fatalf("customer %d reads %+v", who, list)
		}
	}

	vid, _ = h.visit(t, owner, visitor, home.Code, 3*time.Hour)
	for _, s := range []string{"和照片一样，加微信 hippo_rent88", "和照片一样 09171234567", "和照片一样 https://rent.example.com"} {
		if err := a.SayHouseViewing(ctx, visitor, vid, app.HouseSaid{Answer: "same", Note: s}); err == nil {
			t.Fatalf("on the home's page: %s", s)
		}
	}
	noErr(t, a.SayHouseViewing(ctx, visitor, vid, app.HouseSaid{Answer: "differs", Differs: []string{"older"}, Note: "厨房旧一点"}))
	for _, s := range []string{"谢谢，加微信 hippo_rent88", "谢谢 09171234567", "更多房源 https://rent.example.com"} {
		if err := a.ReplyHouseSaid(ctx, app.HouseByCustomer(owner), vid, s); err == nil {
			t.Fatalf("answered on the home's page: %s", s)
		}
	}
	noErr(t, a.ReplyHouseSaid(ctx, app.HouseByCustomer(owner), vid, "谢谢，欢迎再来"))
}

// B51c-5: one who never used the community is stopped a day too, having
// looked at too many numbers.
func TestR13HomeRevealStopWithNoProfile(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.RevealsDay, r.RevealsHour, r.NewDay = 9, 2, 20 })
	who := h.lister(t)
	var codes []string
	for range 4 {
		codes = append(codes, h.listHome(t, who, h.homeIn(t, who)).Code)
	}
	reader, _ := customer(t)
	tamper(t, `DELETE FROM community_profiles WHERE customer_id = $1`, reader)
	for _, c := range codes[:2] {
		_, err := a.RevealHouse(ctx, reader, c)
		noErr(t, err)
	}
	_, err := a.RevealHouse(ctx, reader, codes[2])
	wantCode(t, err, "HOUSE_REVEAL_STOP")
	// an hour later: still, for the day
	tamper(t, `UPDATE house_reveals SET at = at - interval '2 hours' WHERE customer_id = $1`, reader)
	_, err = a.RevealHouse(ctx, reader, codes[3])
	wantCode(t, err, "HOUSE_REVEAL_STOP")
}

// B51c-6: a want is answered where one may ask about a home: homes open in
// the country, the home of the want's country, its owner in the community.
// B51c-22: its link opens as the lists show it.
func TestR13HouseWantDoors(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	wanter := h.lister(t)
	want, err := a.CreateHouseWant(ctx, wanter, h.wantIn(housePlaza(t, home.Code)))
	noErr(t, err)
	say := app.HouseWantAnswer{Home: home.Code, Body: "这套可以看看"}
	answer := func(code string) {
		t.Helper()
		_, err := a.AnswerHouseWant(ctx, app.HouseByCustomer(owner), want.Code, say)
		wantCode(t, err, code)
	}
	opens := func(viewer int64, ok bool) {
		t.Helper()
		_, err := a.HouseWantOf(ctx, viewer, want.Code)
		if ok {
			noErr(t, err)
		} else {
			wantCode(t, err, "HOUSE_WANT_NOT_FOUND")
		}
	}
	mode := func(m string) {
		t.Helper()
		_, err := a.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: m, AdvanceMax: 3, DepositMax: 3, AreaUnit: "sqm"})
		noErr(t, err)
	}
	opens(owner, true)
	mode("view")
	answer("HOUSE_VIEW_ONLY")
	mode("off")
	answer("HOUSE_OFF")
	opens(owner, false)
	opens(0, false)
	opens(wanter, true)
	mode("open")
	tamper(t, `UPDATE community_profiles SET off_at = now() WHERE customer_id = $1`, wanter)
	answer("HOUSE_WANT_NOT_FOUND")
	opens(owner, false)
	tamper(t, `UPDATE community_profiles SET off_at = NULL WHERE customer_id = $1`, wanter)
	tamper(t, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1, $2)`, wanter, owner)
	opens(owner, false)
	tamper(t, `DELETE FROM customer_blocks WHERE customer_id = $1`, wanter)
	// a home of another country
	far := newHomesCity(t)
	tamper(t, `UPDATE house_listings SET country_code = $2 WHERE code = $1`, home.Code, far.p.cc)
	answer("HOUSE_WANT_PLACE")
	tamper(t, `UPDATE house_listings SET country_code = $2 WHERE code = $1`, home.Code, h.p.cc)
	_, err = a.AnswerHouseWant(ctx, app.HouseByCustomer(owner), want.Code, say)
	noErr(t, err)
}
