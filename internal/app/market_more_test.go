package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 二手闲置第三批 (docs/SECONDHAND_JOBS_DESIGN.md §6.3, §6.5–§6.7, §13): a
// store that is a place to meet, the reviews after a sale, those who want a
// listing hearing it got cheaper, the model's help, the cards and the
// numbers of the overview.

// A store says it is a place to meet; the card to meet suggests it near the listing.
func TestMarketMeetSpots(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	sofa := m.list(t, ann, "旧沙发")
	bob, _ := customer(t)
	st, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "还在吗？"})
	noErr(t, err)

	spots, err := testApp.MeetSpotsFor(ctx, bob, st.ID)
	noErr(t, err)
	for _, s := range spots {
		if s.ID == m.s.branchID {
			t.Fatal("a store that did not say so is suggested")
		}
	}
	// a store not on the map cannot say so
	far := newStore(t, false)
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET lat=NULL, lng=NULL WHERE id=$1`, far.branchID)
	noErr(t, err)
	wantCode(t, meetSpot(t, far.branchID, true), "MEET_SPOT_NO_PLACE")

	noErr(t, meetSpot(t, m.s.branchID, true))
	b, err := testApp.BranchByID(ctx, m.s.branchID)
	noErr(t, err)
	if !b.MeetSpot {
		t.Fatal("the store does not say it is a place to meet")
	}
	spots, err = testApp.MeetSpotsFor(ctx, bob, st.ID)
	noErr(t, err)
	if len(spots) == 0 || spots[0].ID != m.s.branchID || spots[0].Km > 5 {
		t.Fatalf("spots: %+v", spots)
	}
	// someone else's conversation shows nothing
	_, err = testApp.MeetSpotsFor(ctx, m.seller(t), st.ID)
	wantCode(t, err, "DEAL_NOT_FOUND")

	// the card names the store; its name is the place
	meet, err := testApp.ProposeMeet(ctx, bob, st.ID, app.MeetIn{At: time.Now().Add(3 * time.Hour), Spot: m.s.branchID})
	noErr(t, err)
	talk, err := testApp.ListingDealOf(ctx, bob, st.ID, 0)
	noErr(t, err)
	var card struct {
		Place string `json:"place"`
		Spot  struct {
			Slug string `json:"slug"`
		} `json:"spot"`
	}
	noErr(t, json.Unmarshal(talk.Messages[slices.IndexFunc(talk.Messages, func(x app.DealMessage) bool { return x.ID == meet.ID })].Data, &card))
	if card.Place != b.Name || card.Spot.Slug != b.Slug {
		t.Fatalf("card: %+v", card)
	}
	// where two people meet is kept sealed (docs/SECURITY_DESIGN.md §6.2.3)
	var kept string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT data::text FROM deal_messages WHERE id=$1`, meet.ID).Scan(&kept))
	if strings.Contains(kept, "place") || strings.Contains(kept, b.Slug) {
		t.Fatalf("the place is kept as it is: %s", kept)
	}
	// a store that is not a place to meet is not named
	_, err = testApp.ProposeMeet(ctx, bob, st.ID, app.MeetIn{At: time.Now().Add(3 * time.Hour), Spot: far.branchID})
	wantCode(t, err, "VALIDATION")
	noErr(t, meetSpot(t, m.s.branchID, false))
}

// meetSpot turns 见面点 on or off, as the store's owner does on the 进阶功能
// page (F30 of docs/MERCHANT_FEATURES_DESIGN.md)
func meetSpot(t *testing.T, branchID int64, on bool) error {
	t.Helper()
	_, err := testApp.SetFeature(context.Background(), &app.User{}, branchID, "meet_spot", on)
	return err
}

// Once it is sold to a buyer, each side reviews the other once, within 14 days.
func TestMarketReviews(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	sofa := m.list(t, ann, "皮沙发")
	bob, cara := m.seller(t), m.seller(t)
	st, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "还在吗？"})
	noErr(t, err)
	ct, err := testApp.StartListingDeal(ctx, cara, sofa.ID, app.DealIn{Body: "我也要"})
	noErr(t, err)

	// not sold yet: nothing to review
	_, err = testApp.ReviewDeal(ctx, bob, st.ID, app.ReviewIn{Rating: "good"})
	wantCode(t, err, "REVIEW_CLOSED")
	v, err := testApp.ListingDealOf(ctx, bob, st.ID, 0)
	noErr(t, err)
	if v.Review != nil || v.Buyer != nil {
		t.Fatalf("before the sale: %+v %+v", v.Review, v.Buyer)
	}
	noErr(t, testApp.SetListingPhase(ctx, ann, sofa.ID, app.ListingPhaseIn{Phase: "sold", SoldTo: st.ID}))

	// one who did not buy it reviews nothing
	_, err = testApp.ReviewDeal(ctx, cara, ct.ID, app.ReviewIn{Rating: "bad"})
	wantCode(t, err, "REVIEW_CLOSED")
	_, err = testApp.ReviewDeal(ctx, bob, st.ID, app.ReviewIn{Rating: "great"})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.ReviewDeal(ctx, bob, st.ID, app.ReviewIn{Rating: "good", Body: "加我微信 abc12345 下次再买"})
	wantCode(t, err, "CONTACT_FOUND")
	r, err := testApp.ReviewDeal(ctx, bob, st.ID, app.ReviewIn{Rating: "good", Body: "东西和描述一样，人很守时"})
	noErr(t, err)
	if r.Mine == nil || r.Can || r.Theirs != nil {
		t.Fatalf("bob's review: %+v", r)
	}
	_, err = testApp.ReviewDeal(ctx, bob, st.ID, app.ReviewIn{Rating: "bad"})
	wantCode(t, err, "REVIEWED")

	// the seller hears of it in the conversation, and still may write theirs
	sv, err := testApp.ListingDealOf(ctx, ann, st.ID, 0)
	noErr(t, err)
	if lastEvent(sv.Messages) != "reviewed" || sv.Review == nil || !sv.Review.Can || sv.Review.Theirs == nil || sv.Review.Theirs.Rating != "good" {
		t.Fatalf("seller's view: %+v", sv.Review)
	}
	if sv.Buyer == nil || sv.Buyer.Bought != 1 || sv.Buyer.Good+sv.Buyer.Ok+sv.Buyer.Bad != 0 {
		t.Fatalf("buyer's record: %+v", sv.Buyer)
	}
	_, err = testApp.ReviewDeal(ctx, ann, st.ID, app.ReviewIn{Rating: "ok", Body: "迟到了半小时"})
	noErr(t, err)
	// the buyer's record is for sellers: the buyer never sees one
	bv, err := testApp.ListingDealOf(ctx, bob, st.ID, 0)
	noErr(t, err)
	if bv.Buyer != nil || bv.Review == nil || bv.Review.Theirs == nil || bv.Review.Theirs.Rating != "ok" {
		t.Fatalf("buyer's view: %+v %+v", bv.Review, bv.Buyer)
	}
	sv, err = testApp.ListingDealOf(ctx, ann, st.ID, 0)
	noErr(t, err)
	if sv.Buyer.Ok != 1 {
		t.Fatalf("record after: %+v", sv.Buyer)
	}

	// the seller's card: sold 1 · good 1, the last reviews with the listing's name
	d, err := testApp.ListingOf(ctx, sofa.ID, cara, nil)
	noErr(t, err)
	if d.SellerAt.Reviews != 1 || d.SellerAt.Good != 1 || len(d.SellerAt.Recent) != 1 || d.SellerAt.Recent[0].Title != "皮沙发" ||
		d.SellerAt.Recent[0].From == nil {
		t.Fatalf("seller card: %+v", d.SellerAt)
	}

	// only the one it is about reports a review; the platform takes it down
	var reviewID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM market_reviews WHERE listing_id=$1 AND from_id=$2`, sofa.ID, bob).Scan(&reviewID))
	err = testApp.ReportHire(ctx, app.Reporter{CustomerID: cara}, app.ReportIn{Kind: "review", ID: reviewID, Reason: "untrue"})
	wantCode(t, err, "NOT_FOUND")
	err = testApp.ReportHire(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "review", ID: reviewID, Reason: "fee"})
	wantCode(t, err, "VALIDATION")
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "review", ID: reviewID, Reason: "untrue"}))
	mc, err := modContentOf(t, "review", reviewID)
	noErr(t, err)
	if !strings.Contains(mc.Body, "好评") || !strings.Contains(mc.Body, "皮沙发") || mc.Link != fmt.Sprintf("/market/%d", sofa.ID) {
		t.Fatalf("queue: %+v", mc)
	}
	decideLast(t, "review", reviewID, app.DecideIn{Decision: "remove", Rule: 1})
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM market_reviews WHERE id=$1`, reviewID).Scan(&status))
	if status != "removed" {
		t.Fatalf("review %s", status)
	}
	d, err = testApp.ListingOf(ctx, sofa.ID, cara, nil)
	noErr(t, err)
	if d.SellerAt.Reviews != 0 || len(d.SellerAt.Recent) != 0 {
		t.Fatalf("a removed review is counted: %+v", d.SellerAt)
	}

	// 14 days on, no more
	_, err = testApp.DB.Exec(ctx, `UPDATE market_listings SET sold_at = now() - interval '15 days' WHERE id=$1`, sofa.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `DELETE FROM market_reviews WHERE listing_id=$1 AND from_id=$2`, sofa.ID, ann)
	noErr(t, err)
	_, err = testApp.ReviewDeal(ctx, ann, st.ID, app.ReviewIn{Rating: "good"})
	wantCode(t, err, "REVIEW_CLOSED")
}

// Those who want it hear it got cheaper, at most once a day; a new price
// counts as an update.
func TestMarketCheaper(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	lamp := m.list(t, ann, "落地灯")
	bob, cara := m.seller(t), m.seller(t)
	_, err := testApp.WantListing(ctx, bob, lamp.ID, true)
	noErr(t, err)
	_, err = testApp.WantListing(ctx, cara, lamp.ID, true)
	noErr(t, err)
	// cara blocked the seller: she hears nothing of them
	_, err = testApp.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1, $2)`, cara, ann)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE market_listings SET expires_at = now() + interval '2 days', reminded_at = now() WHERE id=$1`, lamp.ID)
	noErr(t, err)

	in := m.listingIn(t, ann, "落地灯")
	in.Price = 120000 // from 1500.00 to 1200.00
	_, err = testApp.EditListing(ctx, ann, lamp.ID, in)
	noErr(t, err)
	count := func(who int64) int {
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key IN ('market.cheaper', 'market.free_now')`, who).Scan(&n))
		return n
	}
	if count(bob) != 1 || count(cara) != 0 || count(ann) != 0 {
		t.Fatalf("told: bob %d cara %d ann %d", count(bob), count(cara), count(ann))
	}
	key, link := lastMarketMessage(t, bob)
	if key != "market.cheaper" || link != fmt.Sprintf("/market/%d", lamp.ID) {
		t.Fatalf("message %s %s", key, link)
	}
	var was, now string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT msg_args->>'was', msg_args->>'now' FROM customer_messages WHERE customer_id=$1 AND msg_key='market.cheaper'`, bob).Scan(&was, &now))
	if !strings.Contains(strings.ReplaceAll(was, ",", ""), "1500") || !strings.Contains(strings.ReplaceAll(now, ",", ""), "1200") {
		t.Fatalf("was %q now %q", was, now)
	}
	// its days start again
	var days float64
	var reminded *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT extract(epoch FROM expires_at - now()) / 86400, reminded_at FROM market_listings WHERE id=$1`, lamp.ID).Scan(&days, &reminded))
	if days < 29 || reminded != nil {
		t.Fatalf("days left %.1f, reminded %v", days, reminded)
	}
	// cheaper again the same day, or dearer: nothing more
	in.Price = 100000
	_, err = testApp.EditListing(ctx, ann, lamp.ID, in)
	noErr(t, err)
	in.Price = 110000
	_, err = testApp.EditListing(ctx, ann, lamp.ID, in)
	noErr(t, err)
	if count(bob) != 1 {
		t.Fatalf("told %d times in a day", count(bob))
	}
	// a day on, given away: once more
	_, err = testApp.DB.Exec(ctx, `UPDATE market_listings SET cheaper_at = now() - interval '25 hours' WHERE id=$1`, lamp.ID)
	noErr(t, err)
	in.Price, in.Free = 0, true
	_, err = testApp.EditListing(ctx, ann, lamp.ID, in)
	noErr(t, err)
	if key, _ := lastMarketMessage(t, bob); key != "market.free_now" || count(bob) != 2 {
		t.Fatalf("free: %s %d", key, count(bob))
	}
}

// The model fills a listing in from its first picture: a draft, the
// customer's own picture, so many a day.
func TestMarketFill(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	ph := upload(t, ann, marketPic(t))
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "" })
	_, err := testApp.FillListing(ctx, ann, app.FillIn{Photo: ph.URL})
	wantCode(t, err, "AI_FILL_OFF")
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel = "stub" })
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.MarketFillDay = 0, 0, 1 })

	bob, _ := customer(t)
	_, err = testApp.FillListing(ctx, bob, app.FillIn{Photo: ph.URL})
	wantCode(t, err, "VALIDATION")
	d, err := testApp.FillListing(ctx, ann, app.FillIn{Photo: ph.URL})
	noErr(t, err)
	if d.Title == "" || d.Category == "" || d.Condition == "" || d.Body == "" {
		t.Fatalf("draft: %+v", d)
	}
	_, err = testApp.FillListing(ctx, ann, app.FillIn{Photo: ph.URL})
	wantCode(t, err, "AI_FILL_LIMIT")
	// nothing was listed
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM market_listings WHERE customer_id=$1`, ann).Scan(&n))
	if n != 0 {
		t.Fatal("filling in listed something")
	}
}

// A store has the model write a job's description, counted to the store.
func TestJobWrite(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIWriteModel, r.AIWriteDay = "stub", 30 })
	s := hiringStore(t, newHirePlace(), word("城"))
	u := hireOwner(t, s)
	in := app.JobWriteIn{JobIn: waiterJob(), Hint: "周末中午忙"}
	text, err := testApp.WriteJob(ctx, s.branchID, u.ID, u.DisplayName, in)
	noErr(t, err)
	if !strings.Contains(text, "周末服务员") || !strings.Contains(text, "周末中午忙") {
		t.Fatalf("text: %q", text)
	}
	_, err = testApp.WriteJob(ctx, s.branchID, u.ID, u.DisplayName, app.JobWriteIn{Hint: "随便写"})
	wantCode(t, err, "VALIDATION")
}

// A listing's card goes from a customer to a store or the platform; a
// job's from its store; each shows what its page shows.
func TestMarketCards(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	sofa := m.list(t, ann, "藤椅")
	cust, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", m.s.branchID)
	staff := fmt.Sprintf(`{"uid":%d}`, ownerID(t, m.s))
	chatText(t, cIM, bIM, "你好", "")
	_, err := chatCards(t, cIM, bIM, []app.CardRef{{K: "listing", ID: sofa.ID}}, "")
	noErr(t, err)
	vs, err := testApp.CardViews(ctx, app.CardViewer{Kind: "store", BranchID: m.s.branchID}, []app.CardRef{{K: "listing", ID: sofa.ID}}, "zh")
	noErr(t, err)
	if vs[0].State != "ok" || vs[0].Name != "藤椅" || vs[0].Pic == "" || vs[0].Where != "Legazpi Village" || vs[0].Price != 150000 {
		t.Fatalf("listing card: %+v", vs[0])
	}
	pt, err := testApp.PasteTargets(ctx, cust, app.CardRef{K: "listing", ID: sofa.ID})
	noErr(t, err)
	if len(pt) < 2 {
		t.Fatalf("paste targets: %+v", pt)
	}
	// a store does not send someone's listing
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "listing", ID: sofa.ID}}, staff)
	wantCode(t, err, "CARD_NOT_HERE")
	// sold: the card says so, and it is not sent again
	noErr(t, testApp.SetListingPhase(ctx, ann, sofa.ID, app.ListingPhaseIn{Phase: "sold"}))
	vs, err = testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, []app.CardRef{{K: "listing", ID: sofa.ID}}, "zh")
	noErr(t, err)
	if vs[0].State != "ended" {
		t.Fatalf("sold card: %+v", vs[0])
	}
	_, err = chatCards(t, cIM, bIM, []app.CardRef{{K: "listing", ID: sofa.ID}}, "")
	wantCode(t, err, "CARD_NOT_HERE")

	// a job: its store sends it; a customer does not
	hs := hiringStore(t, newHirePlace(), word("城"))
	job := postJob(t, hs, waiterJob())
	if job.Status != "published" {
		t.Fatalf("job %s", job.Status)
	}
	hIM := fmt.Sprintf("b_%d", hs.branchID)
	chatText(t, cIM, hIM, "你们招人吗", "")
	hstaff := fmt.Sprintf(`{"uid":%d}`, ownerID(t, hs))
	_, err = chatCards(t, hIM, cIM, []app.CardRef{{K: "job", ID: job.ID}}, hstaff)
	noErr(t, err)
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "job", ID: job.ID}}, staff)
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, cIM, hIM, []app.CardRef{{K: "job", ID: job.ID}}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	vs, err = testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, []app.CardRef{{K: "job", ID: job.ID}}, "zh")
	noErr(t, err)
	if vs[0].State != "ok" || vs[0].Name != "周末服务员" || vs[0].Price != 70000 || vs[0].Value != 85000 || vs[0].Unit != "day" || vs[0].JobKind != "part" || vs[0].Store == "" {
		t.Fatalf("job card: %+v", vs[0])
	}
	picks, err := testApp.StoreCardPicks(ctx, hs.branchID, 0, cust, "job", "zh")
	noErr(t, err)
	if len(picks) != 1 || picks[0].Card.ID != job.ID || picks[0].Why != "" {
		t.Fatalf("drawer: %+v", picks)
	}
	// a link to the listing or the job is its card
	u, err := testApp.UnfurlCard(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, fmt.Sprintf("https://order.example.com/jobs/%d", job.ID),
		[]string{"order.example.com"}, "zh")
	noErr(t, err)
	if u.Card.K != "job" || u.Card.ID != job.ID {
		t.Fatalf("unfurled: %+v", u)
	}

	// the overview counts the month's listings, sales and jobs
	ov, err := testApp.CommunityOverview(ctx, "")
	noErr(t, err)
	last := ov.Days[len(ov.Days)-1]
	if ov.Market.Listings < 1 || ov.Market.Sold < 1 || ov.Market.Jobs < 1 || last.Listings < 1 || last.Jobs < 1 {
		t.Fatalf("overview: %+v, today %+v", ov.Market, last)
	}
}
