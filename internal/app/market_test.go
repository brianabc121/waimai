package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 二手闲置 (docs/SECONDHAND_JOBS_DESIGN.md §6, second part): customers who
// have had an order list their own things near them; others find them, talk
// in the conversation of a listing and meet; the exact place never leaves
// the server; the platform's checks, reports, decisions and rounds.

// market is a city of its own where the market is open, with a store in it.
type market struct {
	p plazaPlace
	s *store
}

func newMarket(t *testing.T) *market {
	t.Helper()
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 0 })
	m := &market{p: newPlace(t), s: newStore(t, false)}
	m.p.in(t, m.s, 0)
	_, err := testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: m.p.cc, JobsOn: true, Market: "open", MarketAge: 16, ApplyAge: 18})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM channel_countries WHERE country_code=$1`, m.p.cc)
	})
	return m
}

// seller is a customer who may list: an order at the store, the rules, a name.
func (m *market) seller(t *testing.T) int64 {
	t.Helper()
	id := eater(t, m.s)
	_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: word("卖家")})
	noErr(t, err)
	return id
}

func (m *market) at(dLat float64) *app.LatLng { return &app.LatLng{m.p.lat + dLat, m.p.lng} }

// marketPic is a picture of its own: blocks of grey drawn at random.
func marketPic(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 90, 80))
	var grey [9][8]uint8
	for i := range grey {
		for j := range grey[i] {
			grey[i][j] = uint8(rand.IntN(256))
		}
	}
	for y := range 80 {
		for x := range 90 {
			g := grey[x/10][y/10]
			img.Set(x, y, color.RGBA{g, g, g, 255})
		}
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}))
	return b.Bytes()
}

func upload(t *testing.T, who int64, pic []byte) app.PostPhoto {
	t.Helper()
	ph, err := testApp.SavePostPhoto(context.Background(), who, app.Upload{Data: pic, By: app.UploadActor{Type: "customer", ID: who}}, 90, 80)
	noErr(t, err)
	return *ph
}

func (m *market) listingIn(t *testing.T, who int64, title string) app.ListingIn {
	t.Helper()
	return app.ListingIn{Category: "furniture", Title: title, Body: "九成新，搬家带不走", Condition: "light", Price: 150000,
		Photos: []app.PostPhoto{upload(t, who, marketPic(t))}, Lat: m.p.lat + 0.002, Lng: m.p.lng, Area: "Legazpi Village"}
}

func (m *market) list(t *testing.T, who int64, title string) *app.SavedListing {
	t.Helper()
	out, err := testApp.CreateListing(context.Background(), who, m.listingIn(t, who, title), uniq("k"))
	noErr(t, err)
	return out
}

func listingState(t *testing.T, id int64) (status, phase string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, phase FROM market_listings WHERE id=$1`, id).Scan(&status, &phase))
	return
}

// decideLast decides the open case of a target.
func decideLast(t *testing.T, kind string, id int64, in app.DecideIn) {
	t.Helper()
	var caseID int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM moderation_cases WHERE target_kind=$1 AND target_id=$2 AND status='open'
		ORDER BY id DESC LIMIT 1`, kind, id).Scan(&caseID))
	noErr(t, testApp.DecideCase(context.Background(), adminActor(t), caseID, in))
}

// Who may list, where; what a listing may say; how many; the first ones wait.
func TestMarketListing(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 1
		r.ListingsDay = app.ChannelLevel{New: 4, Normal: 10, Limited: 1}
	})

	// only those who had an order, said their age, took the rules and have a name
	stranger, _ := customer(t)
	_, err := testApp.CreateListing(ctx, stranger, m.listingIn(t, stranger, "沙发"), uniq("k"))
	wantCode(t, err, "COMMUNITY_GATE")
	nameless := eater(t, m.s)
	_, err = testApp.DB.Exec(ctx, `UPDATE customers SET nickname='' WHERE id=$1`, nameless)
	noErr(t, err)
	_, err = testApp.CreateListing(ctx, nameless, m.listingIn(t, nameless, "沙发"), uniq("k"))
	wantCode(t, err, "COMMUNITY_GATE")
	_, err = testApp.JoinCommunity(ctx, stranger, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: "路人"})
	noErr(t, err)
	_, err = testApp.CreateListing(ctx, stranger, m.listingIn(t, stranger, "沙发"), uniq("k"))
	wantCode(t, err, "NEED_ORDER")
	form, err := testApp.MarketFormOf(ctx, stranger, m.at(0))
	noErr(t, err)
	if !slices.Contains(form.Need, "order") || form.Country != m.p.cc || form.Market != "open" {
		t.Fatalf("form: %+v", form)
	}

	ann := m.seller(t)
	// a country where the market is only to read
	_, err = testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: m.p.cc, Market: "view", MarketAge: 16, ApplyAge: 18})
	noErr(t, err)
	_, err = testApp.CreateListing(ctx, ann, m.listingIn(t, ann, "沙发"), uniq("k"))
	wantCode(t, err, "MARKET_VIEW_ONLY")
	_, err = testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: m.p.cc, Market: "open", MarketAge: 16, ApplyAge: 18})
	noErr(t, err)

	// a price or given away, never "ask me" (Q12)
	in := m.listingIn(t, ann, "沙发")
	in.Price = 0
	_, err = testApp.CreateListing(ctx, ann, in, uniq("k"))
	wantCode(t, err, "VALIDATION")
	// no contacts, no links, nothing of the list not to sell
	in = m.listingIn(t, ann, "沙发")
	in.Body = "加我微信 abc12345 详聊"
	_, err = testApp.CreateListing(ctx, ann, in, uniq("k"))
	wantCode(t, err, "CONTACT_FOUND")
	in = m.listingIn(t, ann, "沙发")
	in.Body = "图片看 https://example.com/x"
	_, err = testApp.CreateListing(ctx, ann, in, uniq("k"))
	wantCode(t, err, "CONTACT_FOUND")
	in = m.listingIn(t, ann, "电子烟 全新")
	_, err = testApp.CreateListing(ctx, ann, in, uniq("k"))
	wantCode(t, err, "LISTING_BANNED")
	// someone else's picture is not theirs
	in = m.listingIn(t, ann, "沙发")
	in.Photos = []app.PostPhoto{upload(t, stranger, marketPic(t))}
	_, err = testApp.CreateListing(ctx, ann, in, uniq("k"))
	wantCode(t, err, "VALIDATION")

	// the first waits for the platform; the key gives the same answer again
	in = m.listingIn(t, ann, "宜家三人沙发")
	key := uniq("k")
	first, err := testApp.CreateListing(ctx, ann, in, key)
	noErr(t, err)
	again, err := testApp.CreateListing(ctx, ann, in, key)
	noErr(t, err)
	if first.Status != "pending" || !slices.Contains(first.Flags, "new_seller") || again.ID != first.ID {
		t.Fatalf("first: %+v again %+v", first, again)
	}
	bob, _ := customer(t)
	_, err = testApp.ListingOf(ctx, first.ID, bob, nil)
	wantCode(t, err, "LISTING_NOT_FOUND")
	decideLast(t, "listing", first.ID, app.DecideIn{Decision: "keep"})
	if st, _ := listingState(t, first.ID); st != "published" {
		t.Fatalf("let out: %s", st)
	}
	if key, _ := lastMarketMessage(t, ann); key != "market.passed" {
		t.Fatalf("the seller hears it passed: %s", key)
	}
	// the same thing again within a day is turned back, deleted or not
	_, err = testApp.CreateListing(ctx, ann, m.listingIn(t, ann, "宜家三人沙发"), uniq("k"))
	wantCode(t, err, "LISTING_REPEAT")
	// the next goes out at once
	second := m.list(t, ann, "落地灯")
	if second.Status != "published" {
		t.Fatalf("second: %+v", second)
	}

	// where it is: the area and a point 300–500 m off; never the real one (§10)
	d, err := testApp.ListingOf(ctx, first.ID, bob, m.at(0.002))
	noErr(t, err)
	off := metres(d.Lat, d.Lng, in.Lat, in.Lng)
	if off < 290 || off > 510 || d.Area != "Legazpi Village" {
		t.Fatalf("shown %.0f m off", off)
	}
	if d.DistanceKm == nil || *d.DistanceKm < 0.5 {
		t.Fatalf("never under half a kilometre: %v", d.DistanceKm)
	}
	raw, _ := json.Marshal(d)
	for _, x := range []string{fmt.Sprint(in.Lat), fmt.Sprint(in.Lng)} {
		if strings.Contains(string(raw), x) {
			t.Fatalf("the exact place is out: %s in %s", x, raw)
		}
	}
	// rounded, both: a point moved 300–500 m due east or west keeps the
	// latitude's five places now and then (a CI run's -33.63598), the place
	// is not out by that alone
	if lat, lng := fmt.Sprintf("%.5f", in.Lat), fmt.Sprintf("%.5f", in.Lng); strings.Contains(string(raw), lat) && strings.Contains(string(raw), lng) {
		t.Fatalf("the exact place is out, rounded: %s, %s in %s", lat, lng, raw)
	}
	page, err := testApp.Listings(ctx, app.ListingQuery{Viewer: bob, At: m.at(0)})
	noErr(t, err)
	raw, _ = json.Marshal(page)
	if !strings.Contains(string(raw), "宜家三人沙发") || strings.Contains(string(raw), fmt.Sprintf("%.5f", in.Lat)) {
		t.Fatalf("channel: %s", raw)
	}
	// moved more than 50 m, it is moved again; else the shown point stays
	in.Lat += 0.0001
	_, err = testApp.EditListing(ctx, ann, first.ID, in)
	noErr(t, err)
	d2, err := testApp.ListingOf(ctx, first.ID, bob, nil)
	noErr(t, err)
	if d2.Lat != d.Lat || d2.Lng != d.Lng {
		t.Fatal("a small change moved the shown point")
	}

	// the counts of a day (§9): new, four a day here
	m.list(t, ann, "书桌")
	m.list(t, ann, "台灯")
	_, err = testApp.CreateListing(ctx, ann, m.listingIn(t, ann, "电饭煲"), uniq("k"))
	wantCode(t, err, "DAILY_LIMIT")

	// wanting, seeing, the seller's own list
	n, err := testApp.WantListing(ctx, bob, second.ID, true)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("wants %d", n)
	}
	_, err = testApp.WantListing(ctx, bob, second.ID, true)
	noErr(t, err)
	mine, err := testApp.MyListings(ctx, ann, "selling")
	noErr(t, err)
	var got *app.MyListing
	for i := range mine {
		if mine[i].ID == second.ID {
			got = &mine[i]
		}
	}
	if got == nil || got.Wants != 1 || len(mine) != 4 {
		t.Fatalf("mine: %+v", mine)
	}
	// reserved, back to selling, sold; renewing only near the end
	noErr(t, testApp.SetListingPhase(ctx, ann, second.ID, app.ListingPhaseIn{Phase: "reserved"}))
	err = testApp.RenewListing(ctx, ann, second.ID)
	wantCode(t, err, "TOO_EARLY")
	noErr(t, testApp.SetListingPhase(ctx, ann, second.ID, app.ListingPhaseIn{Phase: "sold"}))
	err = testApp.SetListingPhase(ctx, ann, second.ID, app.ListingPhaseIn{Phase: "selling"})
	wantCode(t, err, "LISTING_ENDED")
	// "回国清仓": all off at once
	off2, err := testApp.TakeAllOff(ctx, ann)
	noErr(t, err)
	if off2 != 3 {
		t.Fatalf("took off %d", off2)
	}
	pg, err := testApp.PersonPageOf(ctx, app.PostViewer{CustomerID: bob}, handleOf(t, ann), 0)
	noErr(t, err)
	if pg.Selling != 0 {
		t.Fatalf("selling %d", pg.Selling)
	}
}

func metres(lat1, lng1, lat2, lng2 float64) float64 {
	dLat := (lat2 - lat1) * 111320
	dLng := (lng2 - lng1) * 111320 * math.Cos(lat1*math.Pi/180)
	return math.Sqrt(dLat*dLat + dLng*dLng)
}

func handleOf(t *testing.T, customerID int64) string {
	t.Helper()
	var h string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT handle FROM community_profiles WHERE customer_id=$1`, customerID).Scan(&h))
	return h
}

func lastMarketMessage(t *testing.T, customerID int64) (key, link string) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT msg_key, link FROM customer_messages WHERE customer_id=$1 AND kind='market'
		ORDER BY id DESC LIMIT 1`, customerID).Scan(&key, &link)
	if err != nil {
		return "", ""
	}
	return key, link
}

// What holds a listing for the platform (§8.2): the same picture on another
// account, a price far under the city's, a price above the line.
func TestMarketChecks(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann, bob := m.seller(t), m.seller(t)

	pic := marketPic(t)
	in := m.listingIn(t, ann, "九成新 iPhone 13")
	in.Category, in.Price, in.Photos = "phones", 30000, []app.PostPhoto{upload(t, ann, pic)}
	out, err := testApp.CreateListing(ctx, ann, in, uniq("k"))
	noErr(t, err)
	if out.Status != "published" {
		t.Fatalf("first phone: %+v", out)
	}
	for i := range 2 {
		in := m.listingIn(t, ann, fmt.Sprintf("手机 %d %s", i, word("p")))
		in.Category, in.Price = "phones", 30000
		_, err := testApp.CreateListing(ctx, ann, in, uniq("k"))
		noErr(t, err)
	}
	// the same picture, on another account
	in = m.listingIn(t, bob, "iPhone 13 便宜出")
	in.Category, in.Price, in.Photos = "phones", 28000, []app.PostPhoto{upload(t, bob, pic)}
	same, err := testApp.CreateListing(ctx, bob, in, uniq("k"))
	noErr(t, err)
	if same.Status != "pending" || !slices.Contains(same.Flags, "same_photo") {
		t.Fatalf("same picture: %+v", same)
	}
	// a phone at a fifth of the city's middle price
	in = m.listingIn(t, bob, "全新手机 "+word("p"))
	in.Category, in.Price = "phones", 6000
	low, err := testApp.CreateListing(ctx, bob, in, uniq("k"))
	noErr(t, err)
	if low.Status != "pending" || !slices.Contains(low.Flags, "low_price") {
		t.Fatalf("low price: %+v", low)
	}
	// above some 2,000 US dollars (a made-up country pays in dollars)
	in = m.listingIn(t, bob, "钢琴 "+word("p"))
	in.Price = 250000
	high, err := testApp.CreateListing(ctx, bob, in, uniq("k"))
	noErr(t, err)
	if high.Status != "pending" || !slices.Contains(high.Flags, "high_price") {
		t.Fatalf("high price: %+v", high)
	}
	// the queue shows why
	c, err := modContentOf(t, "listing", low.ID)
	noErr(t, err)
	if !slices.Contains(c.Flags, "low_price") || !strings.Contains(c.Body, "全新手机") || c.Link != fmt.Sprintf("/market/%d", low.ID) {
		t.Fatalf("content: %+v", c)
	}
}

// The conversation of a listing (§6.4): from a listing only, the first message
// opens it; no links; a scam's words warn the other side; a picture, the card
// to meet; sold to one of them; blocking both ways.
func TestMarketDeals(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	ann := m.seller(t)
	sofa := m.list(t, ann, "布艺沙发")
	lamp := m.list(t, ann, "落地灯")
	desk := m.list(t, ann, "书桌")
	bob, _ := customer(t) // signed in, never ordered

	_, err := testApp.StartListingDeal(ctx, ann, sofa.ID, app.DealIn{Body: "自己"})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "看这里 https://bit.ly/x"})
	wantCode(t, err, "LINK_BLOCKED")
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM deal_threads WHERE listing_id=$1`, sofa.ID).Scan(&n))
	if n != 0 {
		t.Fatal("a refused first message opened a conversation")
	}
	st, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)
	// the same again is the same conversation
	st2, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "能便宜点吗", ClientID: "c2"})
	noErr(t, err)
	if st2.ID != st.ID {
		t.Fatal("two conversations of one listing and buyer")
	}
	unread, err := testApp.DealUnread(ctx, ann)
	noErr(t, err)
	if unread != 2 {
		t.Fatalf("the seller has %d unread", unread)
	}
	list, err := testApp.MyDeals(ctx, ann, 0)
	noErr(t, err)
	if len(list) != 1 || list[0].Side != "seller" || list[0].Listing.ID != sofa.ID || list[0].Unread != 2 {
		t.Fatalf("seller's list: %+v", list)
	}

	// the seller asks for a deposit: the buyer reads a warning under it, the seller does not
	sent, err := testApp.SendDeal(ctx, app.DealParty{CustomerID: ann}, st.ID, app.DealIn{Body: "可以，先付定金 200 我给你留着"})
	noErr(t, err)
	if !slices.Contains(sent.Tips, "money") {
		t.Fatalf("tips: %+v", sent)
	}
	bv, err := testApp.ListingDealOf(ctx, bob, st.ID, 0)
	noErr(t, err)
	sv, err := testApp.ListingDealOf(ctx, ann, st.ID, 0)
	noErr(t, err)
	if !hasTip(bv.Messages) || hasTip(sv.Messages) || bv.Side != "buyer" || sv.Side != "seller" || bv.Listing.Title != "布艺沙发" {
		t.Fatalf("buyer %+v seller %+v", bv, sv)
	}
	// a fake buyer's words are a warning to the seller; a job's warnings are not a listing's
	sent, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: bob}, st.ID, app.DealIn{Body: "我已付款，快递代收，你点收款链接确认"})
	noErr(t, err)
	if !slices.Contains(sent.Tips, "fakebuyer") {
		t.Fatalf("fake buyer: %+v", sent)
	}
	sent, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: bob}, st.ID, app.DealIn{Body: "要交培训费吗"})
	noErr(t, err)
	if len(sent.Tips) != 0 {
		t.Fatalf("a job's warning in a listing: %+v", sent)
	}

	// a picture of a detail: the sender's own upload only
	ph := upload(t, bob, marketPic(t))
	_, err = testApp.SendDealPhoto(ctx, ann, st.ID, app.DealPhotoIn{Photo: ph})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SendDealPhoto(ctx, bob, st.ID, app.DealPhotoIn{Photo: ph})
	noErr(t, err)

	// the card to meet: the other side answers it
	at := time.Now().Add(2 * time.Hour)
	meet, err := testApp.ProposeMeet(ctx, bob, st.ID, app.MeetIn{At: at, Place: "Greenbelt 3 门口"})
	noErr(t, err)
	err = testApp.ReplyMeet(ctx, bob, st.ID, meet.ID, true)
	wantCode(t, err, "VALIDATION")
	noErr(t, testApp.ReplyMeet(ctx, ann, st.ID, meet.ID, true))
	err = testApp.ReplyMeet(ctx, ann, st.ID, meet.ID, false)
	wantCode(t, err, "MEET_ANSWERED")
	var state string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT data->>'state' FROM deal_messages WHERE id=$1`, meet.ID).Scan(&state))
	if state != "ok" {
		t.Fatalf("meet %s", state)
	}
	// an hour before, both hear it once
	_, err = testApp.DB.Exec(ctx, `UPDATE deal_messages SET data = jsonb_set(data, '{at}', to_jsonb(now() + interval '50 minutes')) WHERE id=$1`, meet.ID)
	noErr(t, err)
	_, err = testApp.MarketSweep(ctx)
	noErr(t, err)
	_, err = testApp.MarketSweep(ctx)
	noErr(t, err)
	for _, who := range []int64{ann, bob} {
		var k int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='market.meet_soon'`, who).Scan(&k))
		if k != 1 {
			t.Fatalf("meet reminders: %d", k)
		}
	}

	// no order: two conversations a day
	_, err = testApp.StartListingDeal(ctx, bob, lamp.ID, app.DealIn{Body: "灯还在吗"})
	noErr(t, err)
	_, err = testApp.StartListingDeal(ctx, bob, desk.ID, app.DealIn{Body: "桌子还在吗"})
	wantCode(t, err, "DAILY_LIMIT")

	// sold to bob: his conversation says so; the others' say it was sold
	cara := m.seller(t)
	ct, err := testApp.StartListingDeal(ctx, cara, sofa.ID, app.DealIn{Body: "我也要"})
	noErr(t, err)
	noErr(t, testApp.SetListingPhase(ctx, ann, sofa.ID, app.ListingPhaseIn{Phase: "sold", SoldTo: st.ID}))
	bv, err = testApp.ListingDealOf(ctx, bob, st.ID, 0)
	noErr(t, err)
	cv, err := testApp.ListingDealOf(ctx, cara, ct.ID, 0)
	noErr(t, err)
	if !bv.Listing.SoldToMe || cv.Listing.SoldToMe || lastEvent(bv.Messages) != "sold_you" || lastEvent(cv.Messages) != "sold" || bv.ClosesAt == nil {
		t.Fatalf("sold: bob %+v cara %+v", bv.Listing, cv.Listing)
	}
	_, err = testApp.StartListingDeal(ctx, m.seller(t), sofa.ID, app.DealIn{Body: "还有吗"})
	wantCode(t, err, "LISTING_ENDED")

	// a conversation is no one else's
	_, err = testApp.ListingDealOf(ctx, cara, st.ID, 0)
	wantCode(t, err, "DEAL_NOT_FOUND")

	// blocked: no more messages, and neither sees the other's listings
	lt, err := testApp.StartListingDeal(ctx, cara, lamp.ID, app.DealIn{Body: "灯多少钱"})
	noErr(t, err)
	noErr(t, testApp.BlockListingDeal(ctx, ann, lt.ID, true))
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: cara}, lt.ID, app.DealIn{Body: "在吗"})
	wantCode(t, err, "DEAL_BLOCKED")
	_, err = testApp.ListingOf(ctx, desk.ID, cara, nil)
	wantCode(t, err, "LISTING_NOT_FOUND")
	page, err := testApp.Listings(ctx, app.ListingQuery{Viewer: cara, At: m.at(0)})
	noErr(t, err)
	for _, l := range page.Listings {
		if l.ID == desk.ID {
			t.Fatal("a blocked seller's listing in the channel")
		}
	}
	_, err = testApp.StartListingDeal(ctx, cara, desk.ID, app.DealIn{Body: "桌子"})
	wantCode(t, err, "LISTING_NOT_FOUND")
	noErr(t, testApp.BlockListingDeal(ctx, ann, lt.ID, false))
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: cara}, lt.ID, app.DealIn{Body: "在吗"})
	noErr(t, err)

	// a report on a message of the other side reaches the platform with the conversation
	var msg int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM deal_messages WHERE thread_id=$1 AND sender='other' AND kind='text' ORDER BY id LIMIT 1`, st.ID).Scan(&msg))
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "deal", ID: msg, Reason: "scam"}))
	err = testApp.ReportHire(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "deal", ID: msg, Reason: "scam"})
	wantCode(t, err, "NOT_FOUND")
	c, err := modContentOf(t, "deal", msg)
	noErr(t, err)
	if len(c.Thread) < 4 || c.Link != fmt.Sprintf("/market/%d", sofa.ID) || c.Author.Name == "" {
		t.Fatalf("the platform's view: %+v", c)
	}
}

// modContentOf is what the platform sees of the open case of a thing.
func modContentOf(t *testing.T, kind string, id int64) (*app.ModContent, error) {
	t.Helper()
	var caseID int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM moderation_cases WHERE target_kind=$1 AND target_id=$2 AND status='open'
		ORDER BY id DESC LIMIT 1`, kind, id).Scan(&caseID))
	d, err := testApp.ModCaseDetail(context.Background(), caseID)
	if err != nil {
		return nil, err
	}
	if d.Content == nil {
		t.Fatalf("case %d without its content", caseID)
	}
	return d.Content, nil
}

func hasTip(list []app.DealMessage) bool {
	for _, m := range list {
		if m.Kind == "tip" {
			return true
		}
	}
	return false
}

func lastEvent(list []app.DealMessage) string {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Kind == "event" {
			var d struct {
				Event string `json:"event"`
			}
			_ = json.Unmarshal(list[i].Data, &d)
			return d.Event
		}
	}
	return ""
}

// An account that looks like a scammer waits for the platform before it
// opens another conversation (§8.4); the platform stops a seller's market,
// and an appeal undoes it (§8.6).
func TestMarketRiskAndDecisions(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld, r.MarketFoldScore = 0, 0, 2
		// a removal is a strike: a limited account still lists here
		r.ListingsDay = app.ChannelLevel{New: 10, Normal: 10, Limited: 10}
	})
	ann := m.seller(t)
	a1, a2 := m.list(t, ann, "婴儿车"), m.list(t, ann, "儿童座椅")

	// a new account's first message gives a number elsewhere
	eve, _ := customer(t)
	sent, err := testApp.StartListingDeal(ctx, eve, a1.ID, app.DealIn{Body: "加我 WhatsApp 09171234567 聊"})
	noErr(t, err)
	if !slices.Contains(sent.Tips, "contact") {
		t.Fatalf("tips %+v", sent)
	}
	_, err = testApp.StartListingDeal(ctx, eve, a2.ID, app.DealIn{Body: "还在吗"})
	wantCode(t, err, "DEAL_PAUSED")
	// writing in the conversation it has goes on
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: eve}, sent.ID, app.DealIn{Body: "在吗"})
	noErr(t, err)
	decideLast(t, "deal", sent.SentDeal.ID, app.DecideIn{Decision: "keep"})
	_, err = testApp.StartListingDeal(ctx, eve, a2.ID, app.DealIn{Body: "还在吗"})
	noErr(t, err)

	// reports hide a listing; the platform takes it down and stops the seller for 7 days
	for range 2 {
		noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: m.seller(t)}, app.ReportIn{Kind: "listing", ID: a1.ID, Reason: "fake"}))
	}
	if s, _ := listingState(t, a1.ID); s != "folded" {
		t.Fatalf("after reports: %s", s)
	}
	err = testApp.ReportHire(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "listing", ID: a2.ID, Reason: "fake"})
	wantCode(t, err, "NOT_FOUND")
	decideLast(t, "listing", a1.ID, app.DecideIn{Decision: "remove", Rule: 3, MuteDays: 7})
	if s, _ := listingState(t, a1.ID); s != "removed" {
		t.Fatalf("decided: %s", s)
	}
	if _, ph := listingState(t, a2.ID); ph != "off" {
		t.Fatalf("what they had up: %s", ph)
	}
	_, err = testApp.CreateListing(ctx, ann, m.listingIn(t, ann, "童车"), uniq("k"))
	wantCode(t, err, "MARKET_STOPPED")
	// ordering and the community go on
	me, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	if me.Muted != nil {
		t.Fatal("a stop of the market muted the community")
	}
	// the conversation of the removed listing can still be read
	v, err := testApp.ListingDealOf(ctx, eve, sent.ID, 0)
	noErr(t, err)
	if !v.Listing.Gone || v.Listing.Cover != nil {
		t.Fatalf("gone listing: %+v", v.Listing)
	}
	var action int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE customer_id=$1 AND kind='market_off'`, ann).Scan(&action))
	if key, _ := lastMarketMessage(t, ann); key != "community.market_off" {
		t.Fatalf("notice %s", key)
	}
	noErr(t, testApp.Appeal(ctx, app.Reporter{CustomerID: ann}, action, app.AppealIn{Text: "我没有卖假货"}))
	noErr(t, testApp.DecideAppeal(ctx, adminActor(t), action, app.AppealDecision{Overturn: true}))
	m.list(t, ann, "童车")

	// the person's page for the platform shows it
	p, err := testApp.CommunityPersonOf(ctx, ann)
	noErr(t, err)
	if p.Listings < 3 || p.MarketOff != nil {
		t.Fatalf("person: %+v", p)
	}
	noErr(t, testApp.MarketOffCustomer(ctx, adminActor(t), ann, app.MuteIn{Days: -1, Rule: 3}))
	p, err = testApp.CommunityPersonOf(ctx, ann)
	noErr(t, err)
	if !p.MarketNo {
		t.Fatalf("for ever: %+v", p)
	}
	noErr(t, testApp.MarketOnCustomer(ctx, adminActor(t), ann))
	// a mute for ever is noted too (it could not be read back before)
	noErr(t, testApp.MuteCustomer(ctx, adminActor(t), eve, app.MuteIn{Days: -1, Rule: 3}))
	p, err = testApp.CommunityPersonOf(ctx, eve)
	noErr(t, err)
	if !p.Forever {
		t.Fatalf("muted for ever: %+v", p)
	}
}

// The round of the worker: three days before the end, "还在卖吗？"; past
// its days, it ends and can come back; closing the account takes it all.
func TestMarketSweepAndClose(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	a := m.list(t, ann, "微波炉")
	b := m.list(t, ann, "电风扇")
	_, err := testApp.DB.Exec(ctx, `UPDATE market_listings SET expires_at = now() + interval '2 days' WHERE id=$1`, a.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE market_listings SET expires_at = now() - interval '1 minute' WHERE id=$1`, b.ID)
	noErr(t, err)
	_, err = testApp.MarketSweep(ctx)
	noErr(t, err)
	if _, ph := listingState(t, b.ID); ph != "expired" {
		t.Fatalf("past its days: %s", ph)
	}
	var keys []string
	rows, err := testApp.DB.Query(ctx, `SELECT msg_key FROM customer_messages WHERE customer_id=$1 AND kind='market' ORDER BY id`, ann)
	noErr(t, err)
	for rows.Next() {
		var k string
		noErr(t, rows.Scan(&k))
		keys = append(keys, k)
	}
	if !slices.Contains(keys, "market.ending") || !slices.Contains(keys, "market.expired") {
		t.Fatalf("messages %v", keys)
	}
	noErr(t, testApp.RenewListing(ctx, ann, a.ID))
	noErr(t, testApp.RenewListing(ctx, ann, b.ID))
	if _, ph := listingState(t, b.ID); ph != "selling" {
		t.Fatalf("renewed: %s", ph)
	}

	bob, _ := customer(t)
	_, err = testApp.StartListingDeal(ctx, bob, a.ID, app.DealIn{Body: "还在吗"})
	noErr(t, err)
	noErr(t, testApp.CloseAccount(ctx, ann, "注销"))
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM market_listings WHERE customer_id=$1) + (SELECT count(*) FROM deal_threads WHERE seller_id=$1)`,
		ann).Scan(&n))
	if n != 0 {
		t.Fatalf("left after closing: %d", n)
	}
}
