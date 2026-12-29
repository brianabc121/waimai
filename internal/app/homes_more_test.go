package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋第二批②上 (docs/HOMES_DESIGN.md §23.5): 求租求购 and the homes sent to
// them, 约看房 and what visitors said, 有人说已经租出了, 找房提醒 and 降价提醒.
// No money is paid here: prices are only shown (§17.7).

func housePlaza(t *testing.T, code string) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT plaza_id FROM house_listings WHERE code=$1`, code).Scan(&id))
	return id
}

func toldKey(t *testing.T, customerID int64, key string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key=$2`, customerID, key).Scan(&n))
	return n
}

func (h *homesCity) wantIn(plaza int64) app.HouseWantIn {
	one := 1
	return app.HouseWantIn{Deal: "rent", Kinds: []string{"whole"}, Places: []string{"Legazpi Village", " Salcedo  Village "}, PlazaID: plaza,
		Budget: 4000000, Beds: &one, Note: "一家三口，想长租一年。" + word(""), AgentsOK: false}
}

// A want: one to rent at a time, no number in it, listed in the city; a
// home that fits finds it, and its lister sends the home; the want's
// owner hears it in the home's conversation; reported by three, folded.
func TestHouseWants(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	plaza := housePlaza(t, home.Code)
	wanter := h.lister(t)

	in := h.wantIn(plaza)
	in.Note = "联系我 0917 123 4567"
	_, err := testApp.CreateHouseWant(ctx, wanter, in)
	wantCode(t, err, "CONTACT_FOUND")
	in = h.wantIn(plaza)
	in.Places = nil
	_, err = testApp.CreateHouseWant(ctx, wanter, in)
	wantCode(t, err, "VALIDATION")
	want, err := testApp.CreateHouseWant(ctx, wanter, h.wantIn(plaza))
	noErr(t, err)
	if want.Phase != "open" || !want.Mine || len(want.Places) != 2 || want.Places[1] != "Salcedo Village" || want.Currency == "" {
		t.Fatalf("the want %+v", want)
	}
	_, err = testApp.CreateHouseWant(ctx, wanter, h.wantIn(plaza))
	wantCode(t, err, "HOUSE_WANT_ONE")

	page, err := testApp.HouseWants(ctx, app.HouseWantQuery{Viewer: app.HouseByCustomer(owner), PlazaID: plaza})
	noErr(t, err)
	if !slices.ContainsFunc(page.Wants, func(w *app.HouseWant) bool { return w.Code == want.Code && !w.Mine }) {
		t.Fatalf("the city's wants %+v", page.Wants)
	}
	// ₱38,000 for one bedroom fits ₱40,000 for one (FY44)
	fit, err := testApp.HouseWantsFor(ctx, app.HouseByCustomer(owner), home.Code)
	noErr(t, err)
	if len(fit) != 1 || fit[0].Code != want.Code {
		t.Fatalf("the wants the home fits %+v", fit)
	}
	// it asked no agents: a store does not answer (FY43)
	_, err = testApp.AnswerHouseWant(ctx, app.HouseByStore(h.s.branchID, storeOwner(t, h.s)), want.Code, app.HouseWantAnswer{Home: home.Code})
	wantCode(t, err, "HOUSE_WANT_NO_AGENTS")
	_, err = testApp.AnswerHouseWant(ctx, app.HouseByCustomer(wanter), want.Code, app.HouseWantAnswer{Home: home.Code})
	if err == nil {
		t.Fatal("answered with someone else's home")
	}

	out, err := testApp.AnswerHouseWant(ctx, app.HouseByCustomer(owner), want.Code, app.HouseWantAnswer{Home: home.Code, Body: "我这套一房在 Legazpi，周末可以看。"})
	noErr(t, err)
	var cust, wantID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT customer_id, coalesce(house_want_id, 0) FROM deal_threads WHERE id=$1`, out.ID).Scan(&cust, &wantID))
	if cust != wanter || wantID == 0 {
		t.Fatalf("the conversation is the wanter's (%d) of the want (%d)", cust, wantID)
	}
	again, err := testApp.AnswerHouseWant(ctx, app.HouseByCustomer(owner), want.Code, app.HouseWantAnswer{Home: home.Code, Body: "还在找吗？"})
	noErr(t, err)
	if again.ID != out.ID {
		t.Fatal("one conversation a home and wanter")
	}
	rows, err := testApp.MyDeals(ctx, wanter, 0)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Kind != "house" || rows[0].House.Code != home.Code || rows[0].Unread != 2 {
		t.Fatalf("the wanter's list %+v", rows)
	}
	mine, err := testApp.HouseWantOf(ctx, wanter, want.Code)
	noErr(t, err)
	if mine.Answers != 1 {
		t.Fatalf("answered by %d", mine.Answers)
	}
	theirs, err := testApp.HouseWantOf(ctx, owner, want.Code)
	noErr(t, err)
	if theirs.Answers != 0 || !slices.Contains(theirs.Answered, home.Code) {
		t.Fatalf("what the lister sees %+v", theirs)
	}

	// three people say it is not real: folded until the platform looks
	for i := range 3 {
		noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: h.lister(t)}, app.ReportIn{Kind: "house_want", ID: wantID, Reason: "fake"}))
		var status string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM house_wants WHERE id=$1`, wantID).Scan(&status))
		if want := map[bool]string{true: "folded", false: "published"}[i == 2]; status != want {
			t.Fatalf("after %d reports: %s", i+1, status)
		}
	}
	_, err = testApp.AnswerHouseWant(ctx, app.HouseByCustomer(owner), want.Code, app.HouseWantAnswer{Home: home.Code})
	wantCode(t, err, "HOUSE_WANT_NOT_FOUND")
	decideLast(t, "house_want", wantID, app.DecideIn{Decision: "keep"})

	// found: it goes; it cannot be renewed
	noErr(t, testApp.HouseWantPhase(ctx, wanter, want.Code, "found"))
	page, err = testApp.HouseWants(ctx, app.HouseWantQuery{Viewer: app.HouseByCustomer(owner), PlazaID: plaza})
	noErr(t, err)
	if slices.ContainsFunc(page.Wants, func(w *app.HouseWant) bool { return w.Code == want.Code }) {
		t.Fatal("a want found is still listed")
	}
	wantCode(t, testApp.HouseWantPhase(ctx, wanter, want.Code, "renew"), "HOUSE_WANT_ENDED")

	// another, past its days: the round ends it; three days before, it asks
	next, err := testApp.CreateHouseWant(ctx, wanter, h.wantIn(plaza))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_wants SET expires_at = now() + interval '2 days' WHERE code=$1`, next.Code)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	if toldKey(t, wanter, "homes.want_ending_rent") != 1 {
		t.Fatal("not asked whether still looking")
	}
	wantCode(t, testApp.HouseWantPhase(ctx, wanter, "ZZZZZZZZ", "renew"), "HOUSE_WANT_NOT_FOUND")
	noErr(t, testApp.HouseWantPhase(ctx, wanter, next.Code, "renew"))
	_, err = testApp.DB.Exec(ctx, `UPDATE house_wants SET expires_at = now() - interval '1 minute' WHERE code=$1`, next.Code)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	got, err := testApp.HouseWantOf(ctx, wanter, next.Code)
	noErr(t, err)
	if got.Phase != "expired" {
		t.Fatalf("past its days: %s", got.Phase)
	}
}

// visit is a visit asked for and confirmed, its time then put in the past.
func (h *homesCity) visit(t *testing.T, owner, who int64, code string, ago time.Duration) (viewing, thread int64) {
	t.Helper()
	ctx := context.Background()
	out, err := testApp.AskHouseViewing(ctx, who, code, app.HouseViewingIn{At: time.Now().Add(26 * time.Hour), People: 1})
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM house_viewings WHERE thread_id=$1 ORDER BY id DESC LIMIT 1`, out.ID).Scan(&viewing))
	noErr(t, testApp.AnswerHouseViewing(ctx, app.DealParty{CustomerID: owner}, viewing, app.HouseViewingAnswer{Do: "confirm"}))
	_, err = testApp.DB.Exec(ctx, `UPDATE house_viewings SET at = now() - $2::interval WHERE id=$1`, viewing, ago.String())
	noErr(t, err)
	return viewing, out.ID
}

// 约看房 (FY35): asked as a card, another time offered and taken, one open
// a conversation; two hours before both hear it, two after they are asked;
// what visitors said shows on the home, the worst goes to the platform;
// one who did not come too often asks no more for a while (FY38).
func TestHouseViewings(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	visitor := h.lister(t)

	_, err := testApp.AskHouseViewing(ctx, visitor, home.Code, app.HouseViewingIn{At: time.Now().Add(10 * time.Minute)})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.AskHouseViewing(ctx, owner, home.Code, app.HouseViewingIn{At: time.Now().Add(24 * time.Hour)})
	wantCode(t, err, "VALIDATION")
	sat := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	out, err := testApp.AskHouseViewing(ctx, visitor, home.Code, app.HouseViewingIn{At: sat, People: 2, Note: "周六上午方便吗"})
	noErr(t, err)
	var vid int64
	var state string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id, state FROM house_viewings WHERE thread_id=$1`, out.ID).Scan(&vid, &state))
	if state != "asked" {
		t.Fatalf("asked: %s", state)
	}
	var kind, cardState string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT m.kind, m.data->>'state' FROM deal_messages m JOIN house_viewings v ON v.message_id = m.id WHERE v.id=$1`, vid).
		Scan(&kind, &cardState))
	if kind != "viewing" || cardState != "asked" {
		t.Fatalf("the card %s %s", kind, cardState)
	}
	_, err = testApp.AskHouseViewing(ctx, visitor, home.Code, app.HouseViewingIn{At: sat.Add(time.Hour)})
	wantCode(t, err, "HOUSE_VIEWING_OPEN")
	// the visitor does not confirm their own; the owner offers Sunday, the visitor takes it
	wantCode(t, testApp.AnswerHouseViewing(ctx, app.DealParty{CustomerID: visitor}, vid, app.HouseViewingAnswer{Do: "confirm"}), "HOUSE_VIEWING_ANSWERED")
	sun := sat.Add(24 * time.Hour)
	noErr(t, testApp.AnswerHouseViewing(ctx, app.DealParty{CustomerID: owner}, vid, app.HouseViewingAnswer{Do: "offer", At: &sun}))
	noErr(t, testApp.AnswerHouseViewing(ctx, app.DealParty{CustomerID: visitor}, vid, app.HouseViewingAnswer{Do: "accept"}))
	var at time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT v.state, v.at, m.data->>'state' FROM house_viewings v JOIN deal_messages m ON m.id = v.message_id WHERE v.id=$1`, vid).
		Scan(&state, &at, &cardState))
	if state != "confirmed" || !at.Equal(sun) || cardState != "confirmed" {
		t.Fatalf("taken: %s %v %s", state, at, cardState)
	}
	// called off once confirmed: a reason is said
	wantCode(t, testApp.AnswerHouseViewing(ctx, app.DealParty{CustomerID: visitor}, vid, app.HouseViewingAnswer{Do: "cancel"}), "VALIDATION")
	list, err := testApp.MyHouseViewings(ctx, visitor)
	noErr(t, err)
	if len(list) != 1 || !list[0].Mine || list[0].House.Code != home.Code || list[0].State != "confirmed" || list[0].Note != "周六上午方便吗" {
		t.Fatalf("my visits %+v", list)
	}
	theirs, err := testApp.MyHouseViewings(ctx, owner)
	noErr(t, err)
	if len(theirs) != 1 || theirs[0].Mine || theirs[0].People != 2 {
		t.Fatalf("the owner's visits %+v", theirs)
	}
	page, err := testApp.HouseOf(ctx, home.Code, visitor, nil, "zh")
	noErr(t, err)
	if page.MyViewing == nil || page.MyViewing.ID != vid {
		t.Fatal("the page does not show my visit")
	}

	// in an hour and a half: both hear it once
	_, err = testApp.DB.Exec(ctx, `UPDATE house_viewings SET at = now() + interval '90 minutes' WHERE id=$1`, vid)
	noErr(t, err)
	for range 2 {
		_, err = testApp.HouseSweep(ctx)
		noErr(t, err)
	}
	if toldKey(t, visitor, "homes.viewing_soon") != 1 || toldKey(t, owner, "homes.viewing_soon") != 1 {
		t.Fatal("not reminded of the visit, or twice")
	}
	// too early to say how it went
	wantCode(t, testApp.SayHouseViewing(ctx, visitor, vid, app.HouseSaid{Answer: "same"}), "HOUSE_VIEWING_NOT_YET")
	// three hours ago: asked how it went, and whether they came
	_, err = testApp.DB.Exec(ctx, `UPDATE house_viewings SET at = now() - interval '3 hours' WHERE id=$1`, vid)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	if toldKey(t, visitor, "homes.viewing_how") != 1 || toldKey(t, owner, "homes.viewing_came") != 1 {
		t.Fatal("not asked after the visit")
	}
	wantCode(t, testApp.SayHouseViewing(ctx, visitor, vid, app.HouseSaid{Answer: "differs"}), "VALIDATION")
	noErr(t, testApp.SayHouseViewing(ctx, visitor, vid, app.HouseSaid{Answer: "same", Note: "和照片一样，很干净"}))
	wantCode(t, testApp.SayHouseViewing(ctx, visitor, vid, app.HouseSaid{Answer: "same"}), "HOUSE_SAID")
	page, err = testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Seen == nil || page.Seen.Total != 1 || page.Seen.Same != 1 || slices.Contains(page.Tags, "seen_same") {
		t.Fatalf("看过的人说 %+v, tags %v", page.Seen, page.Tags)
	}
	// three said it is as listed: the card says so, first (FY40, FY61)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET seen_same = 3 WHERE code=$1`, home.Code)
	noErr(t, err)
	page, err = testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if len(page.Tags) == 0 || page.Tags[0] != "seen_same" {
		t.Fatalf("three said the same, tags %v", page.Tags)
	}

	// another says it differs: the owner hears it and answers once
	other := h.lister(t)
	v2, _ := h.visit(t, owner, other, home.Code, 3*time.Hour)
	noErr(t, testApp.SayHouseViewing(ctx, other, v2, app.HouseSaid{Answer: "differs", Differs: []string{"older", "older"}}))
	if toldKey(t, owner, "homes.said_differs") != 1 {
		t.Fatal("the owner did not hear it differed")
	}
	noErr(t, testApp.ReplyHouseSaid(ctx, app.HouseByCustomer(owner), v2, "厨房上个月刚翻新过，照片是之前的"))
	wantCode(t, testApp.ReplyHouseSaid(ctx, app.HouseByCustomer(owner), v2, "再说一次"), "HOUSE_VIEWING_NOT_FOUND")
	seen, err := testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if seen.Seen.Total != 2 || seen.Seen.Same != 1 || seen.Seen.Said[0].Reply == "" || len(seen.Seen.Said[0].Differs) != 1 {
		t.Fatalf("看过的人说 %+v", seen.Seen.Said)
	}

	// a third: there is no such home. The platform hears it, the mark goes
	third := h.lister(t)
	v3, _ := h.visit(t, owner, third, home.Code, 3*time.Hour)
	noErr(t, testApp.SayHouseViewing(ctx, third, v3, app.HouseSaid{Answer: "fake"}))
	var reports, weight int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM content_reports r JOIN house_listings h ON h.id = r.target_id
			WHERE r.target_kind='house' AND h.code=$1 AND r.customer_id=$2 AND r.reason='fake'),
		(SELECT weight FROM house_gone g JOIN house_listings h ON h.id = g.house_id WHERE h.code=$1 AND g.customer_id=$2)`, home.Code, third).
		Scan(&reports, &weight))
	if reports != 1 || weight != 2 {
		t.Fatalf("reported %d, weighs %d", reports, weight)
	}
	card, err := testApp.HouseOf(ctx, home.Code, 0, nil, "zh")
	noErr(t, err)
	if slices.Contains(card.Tags, "seen_same") {
		t.Fatal("marked as seen though one said there is none")
	}

	// three no-shows in 30 days: no visit asked for a week
	houseRules(t, func(r *app.HouseRules) { r.ViewingNoShows = 2 })
	noErr(t, testApp.HouseViewingCame(ctx, app.HouseByCustomer(owner), v2, false))
	noErr(t, testApp.HouseViewingCame(ctx, app.HouseByCustomer(owner), v3, false))
	wantCode(t, testApp.HouseViewingCame(ctx, app.HouseByCustomer(visitor), v3, true), "HOUSE_VIEWING_NOT_FOUND")
	second := h.listHome(t, owner, h.homeIn(t, owner))
	// the one who came may ask again; one who did not twice may not
	noErr(t, testApp.HouseViewingCame(ctx, app.HouseByCustomer(owner), vid, true))
	_, err = testApp.AskHouseViewing(ctx, visitor, second.Code, app.HouseViewingIn{At: time.Now().Add(24 * time.Hour)})
	noErr(t, err)
	_, _ = h.visit(t, owner, other, second.Code, 3*time.Hour)
	var v4 int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT v.id FROM house_viewings v JOIN house_listings h ON h.id = v.house_id WHERE h.code=$1 AND v.customer_id=$2`,
		second.Code, other).Scan(&v4))
	noErr(t, testApp.HouseViewingCame(ctx, app.HouseByCustomer(owner), v4, false))
	third2 := h.listHome(t, owner, h.homeIn(t, owner))
	_, err = testApp.AskHouseViewing(ctx, other, third2.Code, app.HouseViewingIn{At: time.Now().Add(24 * time.Hour)})
	wantCode(t, err, "HOUSE_VIEWING_STOP")

	// a visit nobody answered, its time come: called off by itself
	late := h.lister(t)
	got, err := testApp.AskHouseViewing(ctx, late, third2.Code, app.HouseViewingIn{At: time.Now().Add(2 * time.Hour)})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_viewings SET at = now() - interval '1 minute' WHERE thread_id=$1`, got.ID)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT v.state, m.data->>'state' FROM house_viewings v JOIN deal_messages m ON m.id = v.message_id WHERE v.thread_id=$1`,
		got.ID).Scan(&state, &cardState))
	if state != "cancelled" || cardState != "lapsed" {
		t.Fatalf("not answered in time: %s %s", state, cardState)
	}
}

// 有人说已经租出了 (FY50): three people put up the yellow bar and the owner
// hears it; "还在租" with a code to their number takes it down; left for
// three days the home is put away, and "还在租" brings it back.
func TestHouseGone(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	say := func(n int) {
		t.Helper()
		for range n {
			noErr(t, testApp.SayHouseGone(ctx, h.lister(t), home.Code, "done"))
		}
	}
	saidGone := func() bool {
		t.Helper()
		var on bool
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT said_gone_at IS NOT NULL FROM house_listings WHERE code=$1`, home.Code).Scan(&on))
		return on
	}
	wantCode(t, testApp.SayHouseGone(ctx, owner, home.Code, "done"), "VALIDATION")
	wantCode(t, testApp.SayHouseGone(ctx, h.lister(t), home.Code, "sold"), "VALIDATION")
	say(2)
	if saidGone() {
		t.Fatal("two people put the bar up")
	}
	// one says it twice: once
	again := h.lister(t)
	noErr(t, testApp.SayHouseGone(ctx, again, home.Code, "done"))
	noErr(t, testApp.SayHouseGone(ctx, again, home.Code, "gone"))
	if !saidGone() || toldKey(t, owner, "homes.said_gone") != 1 {
		t.Fatal("three people did not put the bar up")
	}
	page, err := testApp.Houses(ctx, app.HouseQuery{PlazaID: housePlaza(t, home.Code)})
	noErr(t, err)
	if i := slices.IndexFunc(page.Homes, func(c *app.HouseCard) bool { return c.Code == home.Code }); i < 0 || !page.Homes[i].SaidGone {
		t.Fatal("the card has no yellow bar")
	}

	// 还在租: a code texted again, the wrong one turned back
	wantCode(t, testApp.KeepHouse(ctx, app.HouseByCustomer(owner), home.Code, "000000"), "OTP_INVALID")
	code, err := testApp.HouseKeepCode(ctx, owner, home.Code, "127.0.0.1")
	noErr(t, err)
	noErr(t, testApp.KeepHouse(ctx, app.HouseByCustomer(owner), home.Code, code))
	if saidGone() {
		t.Fatal("still the bar after 还在租")
	}
	// what was said before no longer counts
	say(1)
	if saidGone() {
		t.Fatal("the old words counted again")
	}
	// three more, left three days: put away; 还在租 brings it back
	say(2)
	if !saidGone() {
		t.Fatal("no bar after three new people")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET said_gone_at = now() - interval '4 days' WHERE code=$1`, home.Code)
	noErr(t, err)
	_, err = testApp.HouseSweep(ctx)
	noErr(t, err)
	if _, status, _ := houseRow(t, home.Code); status != "folded" || toldKey(t, owner, "homes.gone_folded") != 1 {
		t.Fatalf("left three days: %s", status)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes'`)
	noErr(t, err)
	code, err = testApp.HouseKeepCode(ctx, owner, home.Code, "127.0.0.1")
	noErr(t, err)
	noErr(t, testApp.KeepHouse(ctx, app.HouseByCustomer(owner), home.Code, code))
	if _, status, _ := houseRow(t, home.Code); status != "published" {
		t.Fatalf("还在租 after it was put away: %s", status)
	}
}

// 找房提醒 (FY9): five searches kept at most; a new home that fits is told
// once, not at night; a want hears of the new homes that fit it (FY44);
// those who keep a home hear it got cheaper, once in 7 days (FY49).
func TestHouseAlerts(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.AlertsMax = 2 })
	owner := h.lister(t)
	first := h.listHome(t, owner, h.homeIn(t, owner))
	plaza := housePlaza(t, first.Code)
	seeker := h.lister(t)

	alert, err := testApp.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: plaza, Query: app.HouseAlertQuery{Kinds: []string{"whole"}, MaxPrice: 4000000}})
	noErr(t, err)
	if alert.Query.Tab != "rent" || alert.New != 0 {
		t.Fatalf("kept %+v", alert)
	}
	_, err = testApp.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: plaza, Query: app.HouseAlertQuery{Tab: "sale"}})
	noErr(t, err)
	_, err = testApp.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: plaza, Query: app.HouseAlertQuery{Tab: "biz"}})
	wantCode(t, err, "HOUSE_ALERTS_FULL")
	_, err = testApp.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: plaza, Query: app.HouseAlertQuery{MinPrice: 9, MaxPrice: 1}})
	wantCode(t, err, "VALIDATION")
	one := 1
	want, err := testApp.CreateHouseWant(ctx, seeker, app.HouseWantIn{Deal: "rent", Places: []string{"Legazpi"}, PlazaID: plaza, Budget: 4000000, Beds: &one})
	noErr(t, err)

	// a new home that fits, and one too dear
	time.Sleep(10 * time.Millisecond)
	fits := h.listHome(t, owner, h.homeIn(t, owner))
	dear := h.homeIn(t, owner)
	dear.Price = 9000000
	h.listHome(t, owner, dear)
	list, err := testApp.HouseSearches(ctx, seeker)
	noErr(t, err)
	if len(list) != 2 || list[0].New != 1 {
		t.Fatalf("new to the search %+v", *list[0])
	}

	// at night in the city nothing is told; by day once
	var cc string
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT country_code, lat, lng FROM house_wants WHERE code=$1`, want.Code).Scan(&cc, &lat, &lng))
	night, day := time.Now(), time.Now()
	for !app.HouseQuietAt(night, cc, lat, lng) {
		night = night.Add(time.Hour)
	}
	for app.HouseQuietAt(day, cc, lat, lng) {
		day = day.Add(time.Hour)
	}
	_, err = testApp.HouseAlertRoundAt(ctx, night)
	noErr(t, err)
	if toldKey(t, seeker, "homes.alert") != 0 {
		t.Fatal("told at night")
	}
	_, err = testApp.HouseAlertRoundAt(ctx, day)
	noErr(t, err)
	_, err = testApp.HouseAlertRoundAt(ctx, day)
	noErr(t, err)
	if toldKey(t, seeker, "homes.alert") != 1 || toldKey(t, seeker, "homes.want_fit") != 1 {
		t.Fatalf("told %d searches, %d wants", toldKey(t, seeker, "homes.alert"), toldKey(t, seeker, "homes.want_fit"))
	}
	homes, err := testApp.HouseFitWant(ctx, seeker, want.Code)
	noErr(t, err)
	if !slices.ContainsFunc(homes, func(c *app.HouseCard) bool { return c.Code == fits.Code }) ||
		slices.ContainsFunc(homes, func(c *app.HouseCard) bool { return c.Price > 4000000 }) {
		t.Fatal("the homes that fit the want")
	}
	noErr(t, testApp.SeeHouseSearch(ctx, seeker, alert.ID))
	noErr(t, testApp.DropHouseSearch(ctx, seeker, alert.ID))
	wantCode(t, testApp.DropHouseSearch(ctx, seeker, alert.ID), "HOUSE_ALERT_NOT_FOUND")

	// 降价提醒: ₱38,000 → ₱36,000 told to who keeps it, not again within 7 days
	noErr(t, testApp.FavHouse(ctx, seeker, fits.Code, true))
	in := h.homeIn(t, owner)
	in.Price = 3600000
	_, err = testApp.EditHouse(ctx, owner, fits.Code, in)
	noErr(t, err)
	in.Price = 3500000
	_, err = testApp.EditHouse(ctx, owner, fits.Code, in)
	noErr(t, err)
	if toldKey(t, seeker, "homes.cheaper") != 1 || toldKey(t, owner, "homes.cheaper") != 0 {
		t.Fatal("not told of the cut once")
	}
	var args map[string]string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT msg_args FROM customer_messages WHERE customer_id=$1 AND msg_key='homes.cheaper'`, seeker).Scan(&args))
	if args["was"] == "" || args["was"] == args["now"] {
		t.Fatalf("the cut says %v", args)
	}
}
