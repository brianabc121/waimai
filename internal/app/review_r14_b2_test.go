package app_test

// The second batch of the fixes of review R14 (1184f67): who reads what, and
// what is given away.

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/help"
)

// B50a-1, B50a-3, B50a-5: a head office person who looks after some of the
// stores reads the orders of those, each given to the last click at every
// store, and on the plans' page today's clicks and spend of those with no
// shows; and may stop the plan once the others are closed.
func TestR14TgHeadOfficeOfSomeStores(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	x := tgChainAt(t)
	x.fund(t, 20000)
	atS, atT := *x.scope, *x.scope
	atS.All, atS.Branches = false, []int64{x.s}
	atT.All, atT.Branches = false, []int64{x.t}

	// one customer: the card of S (₱2.10), then the card of T (free: the
	// same brand within a day), then an order at T; somebody else the card of
	// T (₱1.50)
	who, phone := customer(t)
	if r := tgClick(t, x.tokenAt(x.s, x.sMain, 210), app.TgClickInput{CustomerID: who}); !r.Charged {
		t.Fatalf("the click at S: %+v", r)
	}
	if r := tgClick(t, x.tokenAt(x.t, x.tMain, 150), app.TgClickInput{CustomerID: who}); !r.Counted || r.Charged {
		t.Fatalf("the click at T: %+v", r)
	}
	if r := tgClick(t, x.tokenAt(x.t, x.tMain, 150), app.TgClickInput{}); !r.Charged {
		t.Fatalf("another click at T: %+v", r)
	}
	if n, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{x.tokenAt(x.s, x.sMain, 210)}}); err != nil || n != 1 {
		t.Fatalf("a card seen: %d %v", n, err)
	}
	o := x.orderAs(t, phone, false, []app.QuoteLineInput{{ItemID: x.chicken, Qty: 1, OptionIDs: []int64{x.spiceMild}}})
	if o.Totals.Total <= 0 {
		t.Fatalf("the order: %+v", o.Totals)
	}
	for _, c := range []struct {
		name               string
		sc                 *app.HQScope
		spent              int64
		clicks, paid, seen int
		orders             int
		amount             int64
	}{
		{"every store", x.scope, 360, 3, 2, 1, 1, o.Totals.Total},
		{"S alone", &atS, 210, 1, 1, 0, 0, 0},
		{"T alone", &atT, 150, 2, 1, 0, 1, o.Totals.Total},
	} {
		d, err := a.HQTgData(ctx, c.sc, x.office, x.brand, "", "", "day", "")
		noErr(t, err)
		if d.Total.Spent != c.spent || d.Total.Clicks != c.clicks || d.Total.Orders != c.orders || d.Total.Amount != c.amount {
			t.Errorf("%s: the numbers %+v", c.name, d.Total)
		}
		p, err := a.HQTgPlans(ctx, c.sc, x.office)
		noErr(t, err)
		if len(p.Brands) != 1 || p.Brands[0].Plan == nil || p.Some == c.sc.All {
			t.Fatalf("%s: the plans' page %+v", c.name, p)
		}
		if g := p.Brands[0].Plan; g.Spent != c.spent || g.Clicks != c.clicks || g.Paid != c.paid || g.Shows != c.seen {
			t.Errorf("%s: today's ₱%d of %d clicks, %d paid, %d shows", c.name, g.Spent, g.Clicks, g.Paid, g.Shows)
		}
	}

	_, err := a.StopHQTgPlan(ctx, x.owner, &atT, x.office, x.brand)
	wantCode(t, err, "FORBIDDEN")
	tamper(t, `UPDATE branches SET deleted_at = now() WHERE id = $1`, x.s)
	p, err := a.StopHQTgPlan(ctx, x.owner, &atT, x.office, x.brand)
	noErr(t, err)
	if g := p.Brands[0].Plan; g.Active || g.Spent != 150 || !p.Some {
		t.Errorf("stopped by who looks after the only store left: %+v", g)
	}
	walletClean(t)
}

// B46-2: a landline of eight figures in two halves close to one another is
// no range of house numbers after a word of contact or the area code.
func TestR14MeetupLandlineInTwoHalves(t *testing.T) {
	need(t)
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 50, 50 })
	host := meetupHost(t)
	for _, place := range []string{"Tel 8123-8200", "02 8123-8200", "(02) 8123-8200", "球馆 电话：8123-8200", "+632 8123-8200"} {
		if _, err := c.start(t, host, func(in *app.MeetupIn) { in.PlaceName = place }); err == nil {
			t.Errorf("%q went out", place)
		} else {
			wantCode(t, err, "CONTACT_FOUND")
		}
	}
	for _, place := range []string{"1234-1236 Pasong Tamo", "Unit 3, 1234-1236 Pasong Tamo", "12-14 Jupiter St, Makati 1209"} {
		if _, err := c.start(t, host, func(in *app.MeetupIn) { in.PlaceName = place }); err != nil {
			t.Errorf("%q: %v", place, err)
		}
	}
}

// B46-7: the video of a store's home the model held is played by the
// store's people who list its homes, as its page lists it to them.
func TestR14HeldVideoOfAStoresHome(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	h := newHomesCity(t)
	communityRules(t, nil)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	bid, boss := h.s.branchID, userByLogin(t, h.s.ownerName)
	v := storeVideo(t, h.s, "tour.mov")
	token := strings.TrimPrefix(v.URL, "/api/v1/videos/")
	homes, hire := app.FileViewer{Staff: onlyPerms(boss, bid, app.PermHouseWrite)}, app.FileViewer{Staff: onlyPerms(boss, bid, app.PermHireManage)}
	plays := func(step string, v app.FileViewer, want bool) {
		t.Helper()
		for _, file := range []string{"", "poster"} {
			if _, err := a.VideoLocation(ctx, token, file, v); (err == nil) != want {
				t.Errorf("%s, %q: %v", step, file, err)
			}
		}
	}
	plays("in no home", homes, false)
	in := h.storeHomeIn(t)
	in.Videos = []app.HouseVideo{{ID: v.ID, Name: "tour"}}
	_, err := a.CreateStoreHouse(ctx, bid, storeOwner(t, h.s), in, uniq("k"))
	noErr(t, err)
	tamper(t, `UPDATE videos SET ai_verdict='suspect', cleared_at=NULL WHERE id=$1`, v.ID)
	plays("held, who lists homes", homes, true)
	plays("held, who hires", hire, false)
	plays("held, anybody", app.FileViewer{}, false)
}

// B51a-9: one who recommended a shop is not told that the owner who claimed
// it took it down, nor is their new one held for it.
func TestR14YpDeletedByItsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	adder, owner := old(t), old(t)
	num, name := ypNumber(), "老街面馆 "+wordOf("b", 5)
	list := func() (*app.SavedYp, error) {
		return c.ypShop(t, adder, func(in *app.YpIn) { in.Own, in.Name, in.Phones = false, name, []string{num} })
	}
	shop, err := list()
	noErr(t, err)
	dev := ypDev(t)(testApp.YpClaimCode(ctx, owner, shop.Code, 0, ""))
	_, err = testApp.ClaimYp(ctx, owner, shop.Code, app.YpClaimIn{Role: "owner", Code: dev})
	noErr(t, err)
	noErr(t, testApp.DeleteYp(ctx, owner, shop.Code))
	same := func(who int64) []app.YpSame {
		t.Helper()
		l, err := testApp.YpSameOf(ctx, who, app.YpSameIn{Name: name, Phones: []string{num}, Country: c.p.cc})
		noErr(t, err)
		return l
	}
	if l := same(owner); len(l) != 1 || !l[0].Deleted {
		t.Fatalf("the owner deleted it: %+v", l)
	}
	if l := same(adder); len(l) != 0 {
		t.Fatalf("the one who recommended it: %+v", l)
	}
	again, err := list()
	noErr(t, err)
	if again.Status != "live" {
		t.Fatalf("recommended again: %+v", again)
	}
}

// B52b-8: photos agreed before a number's complaint is looked at do not put
// that number back, as its WhatsApp.
func TestR14YpClaimLeavesAHeldNumber(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	theirs, now := ypNumber(), ypNumber()
	shop, err := c.ypShop(t, old(t), func(in *app.YpIn) {
		in.Own, in.Phones, in.Messengers = false, []string{theirs}, map[string]string{"whatsapp": theirs}
	})
	noErr(t, err)
	victim, owner := old(t), old(t)
	claim, err := testApp.AskYpClaim(ctx, owner, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "owner", Phone: now})
	noErr(t, err)
	dev := ypDev(t)(testApp.YpNumberCode(ctx, victim, shop.Code, 0, ""))
	noErr(t, testApp.ComplainYpNumber(ctx, victim, shop.Code, 0, dev))
	noErr(t, testApp.DecideYpClaim(ctx, admin, claim, true, ""))
	got, err := testApp.RevealYp(ctx, old(t), shop.Code)
	noErr(t, err)
	if !got.Held || len(got.Messengers) != 0 || len(got.Phones) != 0 {
		t.Fatalf("claimed while it is looked at: %+v", got)
	}
	id, _ := ypID(t, shop.Code)
	noErr(t, testApp.DecideYpNumber(ctx, admin, int64(countOf(t, `SELECT id FROM yp_number_complaints WHERE entry_id=$1`, id)), true, ""))
	got, err = testApp.RevealYp(ctx, old(t), shop.Code)
	noErr(t, err)
	if got.Held || len(got.Messengers) != 0 || len(got.Phones) != 1 || got.Phones[0] != now {
		t.Fatalf("looked at: %+v", got)
	}
}

// B57c-13: what is hidden is hidden before the text is cut: the half of a
// number left at the end is none any more.
func TestR14HelperHidesThenCuts(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	who := app.HelperAsker{Kind: "customer", ID: cid}
	lead := strings.Repeat("字", 33)
	n, err := a.HelperPicks(ctx, who, app.HelperPicksIn{Side: "customer", Picks: []app.HelperPickIn{
		{Q: lead + "09171234567", Lang: "zh", Page: "/"}, {Q: lead + "一二 09171234567", Lang: "zh", Page: "/"}, {Q: lead + "一二三四五六七八九", Lang: "zh", Page: "/"}}})
	if err != nil || n != 3 {
		t.Fatalf("kept %d: %v", n, err)
	}
	rows, err := a.DB.Query(ctx, `SELECT q_veiled FROM helper_picks WHERE account_kind='customer' AND account_id=$1 ORDER BY id`, cid)
	noErr(t, err)
	var got []string
	for rows.Next() {
		var q string
		noErr(t, rows.Scan(&q))
		got = append(got, q)
	}
	noErr(t, rows.Err())
	// 33 + [PHONE_1] is 42: the placeholder goes whole
	if len(got) != 3 || got[0] != lead || got[1] != lead+"一二" || got[2] != lead+"一二三四五六七" {
		t.Fatalf("kept: %q", got)
	}
	out, err := a.HelperAsk(ctx, who, app.HelperAskIn{Side: "customer", Q: strings.Repeat("字", 193) + "09171234567", Lang: "zh", Page: "/", Sure: true})
	noErr(t, err)
	var q string
	noErr(t, a.DB.QueryRow(ctx, `SELECT text_veiled FROM helper_asks WHERE id=$1`, out.AskID).Scan(&q))
	if q != strings.Repeat("字", 193) {
		t.Fatalf("the question kept: %q", q)
	}
}

// B57c-14: the experience and the live sentences keep no store's name, nor
// what is banned.
func TestR14HelperKeepsNoNames(t *testing.T) {
	f := newLearnFix(t)
	entry := "c.p.offers"
	if help.EntryOf("customer", entry) == nil {
		t.Fatalf("the catalog lost %s", entry)
	}
	name, word := f.learnWord("蓝鲸小馆"), f.learnWord("蓝鲸篮子")
	gone := f.learnWord("冰毒蓝鲸")
	_, err := f.a.DB.Exec(f.ctx, `INSERT INTO merchants (name) VALUES ($1)`, name)
	noErr(t, err)
	t.Cleanup(func() { _, _ = f.a.DB.Exec(f.ctx, `DELETE FROM merchants WHERE name = $1`, name) })
	for _, q := range []string{name, word, gone} {
		for range 2 {
			cid, _ := customer(t)
			tamper(t, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id = $1`, cid)
			_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, lang, page, text_veiled, via, kind, taught, taught_entry, net)
				VALUES ('customer', 'customer', $1, 'zh', '/', $2, 'model', 'none', 'yes', $3, $4)`, cid, q, entry, uniq("net"))
			noErr(t, err)
		}
	}
	f.run()
	for q, want := range map[string]int{name: 0, word: 1, gone: 0} {
		if n := countOf(t, `SELECT count(*) FROM helper_exp WHERE phrase = $1`, q); n != want {
			t.Errorf("experience of %q: %d", q, n)
		}
		if n := countOf(t, `SELECT count(*) FROM helper_tests WHERE q = $1`, q); n != want {
			t.Errorf("test sentences of %q: %d", q, n)
		}
	}
}

// B57d-6, B57d-7: the phrase of a wish has no store's name and nothing that
// was hidden; the title of its 没有 card is the phrase, or what the platform
// wrote, never what somebody asked.
func TestR14HelperWishSaysNothingOfAnyone(t *testing.T) {
	f := newLearnFix(t)
	admin := adminActor(t)
	wish := f.forgetAnswers("海狮对账表")
	ask := func(q, lang string, store string) {
		t.Helper()
		u, m := f.staff(false, 0)
		if store != "" {
			_, err := f.a.DB.Exec(f.ctx, `UPDATE merchants SET name = $2 WHERE id = $1`, m, store)
			noErr(t, err)
		}
		_, err := f.a.DB.Exec(f.ctx, `INSERT INTO helper_asks (side, account_kind, account_id, merchant_id, lang, page, text_veiled, via, kind, net)
			VALUES ('merchant', 'staff', $1, $2, $3, '/merchant/reports', $4, 'model', 'none', $5)`, u, m, lang, q, uniq("net"))
		noErr(t, err)
	}
	// the one asked most has a number hidden in it, the next a store's name
	for range 3 {
		ask("怎么导出"+wish+"给 [PHONE_1]", "zh", "")
	}
	for range 2 {
		ask("虎鲸三号店怎么导出"+wish, "zh", "虎鲸三号店")
	}
	f.run()
	ws, err := f.a.HelperWishesOf(f.ctx, "merchant", "new")
	noErr(t, err)
	var w *app.HelperWish
	for _, x := range ws {
		if strings.Contains(x.Phrase, wish) {
			w = x
		}
	}
	if w == nil || strings.Contains(w.Phrase, "虎鲸") || strings.Contains(strings.ToLower(w.Phrase), "phone") {
		t.Fatalf("the wish: %+v", w)
	}
	for _, bad := range []string{"导出给 0917 123 4567", "看 www.abc.com", "导出 [PHONE_1]"} {
		if _, err := f.a.HelperWishAct(f.ctx, admin.ID, w.ID, "none", bad); err == nil {
			t.Fatalf("a title everybody reads: %q", bad)
		}
	}
	got, err := f.a.HelperWishAct(f.ctx, admin.ID, w.ID, "none", "")
	noErr(t, err)
	if got.Card == nil || got.Card.Title != w.Phrase {
		t.Fatalf("the card: %+v, the phrase %q", got.Card, w.Phrase)
	}

	// asked in Burmese: the platform writes the title in Chinese
	tamper(t, `UPDATE helper_wishes SET status = 'new', card_id = NULL, lang = 'my' WHERE id = $1`, w.ID)
	if _, err := f.a.HelperWishAct(f.ctx, admin.ID, w.ID, "none", " "); err == nil {
		t.Fatal("a title in Burmese as the Chinese one")
	}
	got, err = f.a.HelperWishAct(f.ctx, admin.ID, w.ID, "none", "导出"+wish+"（别的格式）")
	noErr(t, err)
	if got.Card == nil || got.Card.Title != "导出"+wish+"（别的格式）" {
		t.Fatalf("the platform's title: %+v", got.Card)
	}
}

// B57d-23: a page somebody made up does not end the night's learning.
func TestR14HelperTipOfAMadeUpPage(t *testing.T) {
	f := newLearnFix(t)
	_, err := f.a.AdminSaveSettings(f.ctx, adminActor(t), map[string]string{"HELPER_LEARN_REVIEW": ""})
	noErr(t, err)
	const entry = "m.h.void"
	if e := help.EntryOf("merchant", entry); e == nil || e.Page == "" {
		t.Fatalf("the catalog lost %s", entry)
	}
	for _, page := range []string{"/" + strings.Repeat("abcdefgh/", 10), "/merchant/nosuchpage"} {
		mark := uniq("假页面")
		f.forgetGrow(mark)
		f.answered(entry, page, mark, 7)
		f.run()
		if id, _, _, at := f.tipOf(entry); id != 0 {
			t.Fatalf("a tip on %q", at)
		}
		tamper(t, `DELETE FROM helper_asks WHERE text_veiled = $1`, mark)
	}
}

// B57a-1: an answer that came and was paid for counts as one of the day's,
// whatever is wrong with it; so does one they left before.
func TestR14HelperPaidAnswersCount(t *testing.T) {
	need(t)
	stop, text := "refusal", ""
	relay := newFakeRelay(t, func(n int, _ relayReq, w http.ResponseWriter) {
		if stop == "slow" {
			time.Sleep(300 * time.Millisecond)
			anthropicStream(w, fmt.Sprintf("msg_help_r14_%d", n), "claude-haiku-5-5", `{"kind":"answer","entries":[1],"choices":[],"say":"可以用{1}。"}`, 900, 60, "end_turn")
			return
		}
		anthropicStream(w, fmt.Sprintf("msg_help_r14_%d", n), "claude-haiku-5-5", text, 900, 60, stop)
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true, HelperLimits: "customer:2 visitor:1"})
	ask := func(ctx context.Context, cid int64) (*app.HelperAnswer, error) {
		return a.HelperAsk(ctx, app.HelperAsker{Kind: "customer", ID: cid}, app.HelperAskIn{Side: "customer", Q: "下单后想改地址怎么办", Lang: "zh", Page: "/orders"})
	}
	for _, c := range []struct{ stop, text string }{{"refusal", ""}, {"max_tokens", `{"kind":"ans`}, {"end_turn", "我不太清楚"}} {
		stop, text = c.stop, c.text
		cid, _ := customer(t)
		for i, want := range []string{"dropped", "dropped", "limit"} {
			out, err := ask(context.Background(), cid)
			noErr(t, err)
			if out.Via != "local" || out.Why != want {
				t.Fatalf("%s, %d: %+v", c.stop, i, out)
			}
		}
	}
	// they left before it came: it counts, and what it cost is kept
	stop = "slow"
	cid, _ := customer(t)
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(150*time.Millisecond, cancel)
		_, _ = ask(ctx, cid)
		cancel()
	}
	if out, err := ask(context.Background(), cid); err != nil || out.Why != "limit" {
		t.Fatalf("left twice, then asked again: %+v %v", out, err)
	}
	if n := countOf(t, `SELECT count(*) FROM ai_calls c JOIN helper_asks h ON h.id = c.ref_id WHERE c.feature='helper' AND c.ref_kind='helper_ask'
		AND h.account_kind='customer' AND h.account_id=$1 AND c.output_tokens > 0`, cid); n != 2 {
		t.Fatalf("the calls they left: %d kept", n)
	}
}

// B57a-8: a closed account leaves nothing it asked the helper, typed or
// walked; the numbers stay.
func TestR14ClosedAccountAndTheHelper(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	who := app.HelperAsker{Kind: "customer", ID: cid, IP: "203.0.113.77"}
	out, err := a.HelperAsk(ctx, who, app.HelperAskIn{Side: "customer", Q: "我的订单在哪", Lang: "zh", Page: "/"})
	noErr(t, err)
	noErr(t, a.HelperAskResult(ctx, who, out.AskID, app.HelperAskResultIn{Feedback: "down", Wrong: "other", Note: "找不到"}))
	_, err = a.HelperPicks(ctx, who, app.HelperPicksIn{Side: "customer", Picks: []app.HelperPickIn{{Q: "订单", Lang: "zh", Page: "/"}}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO helper_walks (side, account_kind, account_id, entry_id, came, ended) VALUES ('customer', 'customer', $1, 'c.p.offers', 'pick', 'done')`, cid)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO helper_ask_quota (kind, who, day, n) VALUES ('c', $1::bigint::text, current_date, 1) ON CONFLICT DO NOTHING`, cid)
	noErr(t, err)
	noErr(t, a.CloseAccount(ctx, cid, "注销"))
	if n := countOf(t, `SELECT count(*) FROM helper_asks WHERE id=$1 AND text_veiled='' AND say='' AND feedback_note='' AND account_id IS NULL AND net='' AND feedback='down'`, out.AskID); n != 1 {
		t.Error("the question is kept")
	}
	for _, x := range []string{"helper_asks", "helper_picks", "helper_walks"} {
		if n := countOf(t, `SELECT count(*) FROM `+x+` WHERE account_kind='customer' AND account_id=$1`, cid); n != 0 {
			t.Errorf("%s: %d are theirs", x, n)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM helper_ask_quota WHERE kind='c' AND who=$1::bigint::text`, cid); n != 0 {
		t.Error("the day's count is kept")
	}
}

// B58-1: a table whose free drink is made, the dish that earned it not: who
// may not void made goods calls nothing off (ZT2), neither by 取消整桌 nor by
// deleting the bill; with the word for it both go, the drink a loss. 鸡 169.00,
// 茶 free: 169.00 + 5% service 8.45 = 177.45.
func TestR14TableWithAMadeGift(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	s.gift(t, s.chicken, s.tea, 1, "dine_in")
	tbl, _ := s.table(t, "G7")
	b, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}), s.staff)
	noErr(t, err)
	id := b.Order.ID
	for _, to := range []string{"start", "ready"} {
		_, err = a.SetItemStatus(ctx, id, itemByName(b.Order, "tea").ID, to, s.staff)
		noErr(t, err)
	}
	before, err := a.GetOrder(ctx, id)
	noErr(t, err)
	checked(t, "the drink is made", id)
	if giftQty(before) != 1 || before.Totals.Total != 17745 {
		t.Fatalf("ordered: %d free, %d; hand-worked 1, 169.00 + 8.45 = 177.45", giftQty(before), before.Totals.Total)
	}
	_, err = a.CancelTable(ctx, id, before.Version, "客人走了", s.staff, false)
	wantCode(t, err, "VOID_NEEDS_APPROVAL")
	_, err = a.DeleteTable(ctx, id, before.Version, "客人走了", s.staff, false)
	wantCode(t, err, "VOID_NEEDS_APPROVAL")
	x, err := a.GetOrder(ctx, id)
	noErr(t, err)
	if x.Version != before.Version || x.AcceptanceStatus != "accepted" || len(x.Voids) != 0 || len(live(x)) != 2 || x.Totals.Total != 17745 {
		t.Fatalf("refused, yet changed: version %d → %d, %s, %d voids, %d dishes", before.Version, x.Version, x.AcceptanceStatus, len(x.Voids), len(live(x)))
	}
	checked(t, "refused", id)
	x, err = a.CancelTable(ctx, id, before.Version, "客人走了", s.staff, true)
	noErr(t, err)
	checked(t, "called off", id)
	lost := map[string]bool{}
	for _, v := range x.Voids {
		lost[v.Name] = v.Wasted
	}
	if x.AcceptanceStatus != "cancelled" || x.Totals.Total != 0 || len(x.Voids) != 2 || lost["chicken"] || !lost["tea"] {
		t.Fatalf("called off: %s %d, %d voids, lost %v; hand-worked 0, the drink alone a loss", x.AcceptanceStatus, x.Totals.Total, len(x.Voids), lost)
	}
}

// B10-2: the riders to pick from on 骑手会话 are those of the brands one may see.
func TestR14RiderChatRidersByBrand(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	for brand, rider := range map[int64]int64{b.main: b.rider1, b.hcd: b.rider2} {
		o := b.staffOrder(t, brand, 1).Order
		cid, _ := customer(t) // the order of a customer who signed in
		_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2, order_type='web' WHERE id=$1`, o.ID, cid)
		noErr(t, err)
		_, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, b.staff)
		noErr(t, err)
		given, err := a.AssignRider(ctx, o.ID, rider, b.staff)
		noErr(t, err)
		_, err = checkedPickup(a, ctx, given.Delivery.ID, rider)
		noErr(t, err)
		_, err = a.RiderChatSend(ctx, app.RiderChatViewer{RiderID: rider}, o.ID, app.RiderChatInput{Kind: "text", Text: "在路上了"})
		noErr(t, err)
	}
	for _, c := range []struct {
		brands []int64
		want   []int64
	}{{nil, []int64{b.rider1, b.rider2}}, {[]int64{b.main}, []int64{b.rider1}}, {[]int64{b.hcd}, []int64{b.rider2}}, {[]int64{}, nil}} {
		l, err := a.StoreRiderChats(ctx, app.RiderChatFilter{BranchID: b.branchID, Brands: c.brands, Counts: true})
		noErr(t, err)
		var got []int64
		for _, r := range l.Riders {
			got = append(got, r.ID)
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) || l.Total != len(c.want) || l.Counts.Active != len(c.want) {
			t.Fatalf("brands %v: riders %v of %d conversations; want %v", c.brands, got, l.Total, c.want)
		}
	}
}

// B37-2: 派单并出发 with another store's order says there is none, and
// leaves nothing there: no word of its bag, no try kept, nothing checked.
func TestR14HandoffOfAnotherStoresOrder(t *testing.T) {
	a, ctx := need(t), context.Background()
	here, there := newStore(t, true), newStore(t, true)
	o := there.packed(t, there.rider1)
	mine := here.packed(t, here.rider1)
	tries := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM handoff_checks WHERE branch_id=$1) + (SELECT count(*) FROM audit_logs WHERE order_id=$2)`,
			there.branchID, o.ID).Scan(&n))
		return n
	}
	was := tries()
	for _, digits := range []string{"", tailOf(mine), tailOf(o)} {
		_, err := a.BatchAssign(ctx, here.branchID, uniq("k"), app.DispatchAssign{RiderID: there.rider1, Handoff: true,
			Orders: []app.DispatchPick{{ID: o.ID, Was: there.rider1, CheckDigits: digits}}}, here.staff)
		wantCode(t, err, "NOT_FOUND")
	}
	var checkedAt *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT checked_at FROM delivery_tasks WHERE order_id=$1`, o.ID).Scan(&checkedAt))
	if n := tries(); n != was || checkedAt != nil {
		t.Fatalf("at the other store: %d lines more, checked %v", n-was, checkedAt)
	}
	// its own goes as before
	_, err := a.BatchAssign(ctx, here.branchID, uniq("k"), app.DispatchAssign{RiderID: here.rider1, Handoff: true,
		Orders: []app.DispatchPick{{ID: mine.ID, Was: here.rider1, CheckDigits: tailOf(mine)}}}, here.staff)
	noErr(t, err)
}

// B37-3: no key reads the number of a rider who can come and take over.
func TestR14KeyReadsNoNumberToSwapTo(t *testing.T) {
	f := newJJTrip(t)
	f.trouble(t)
	a := mapsOn()
	_, err := a.DB.Exec(context.Background(), `UPDATE users SET phone='+639175550199' WHERE id=$1`, f.rider2)
	noErr(t, err)
	key := context.WithValue(context.Background(), app.StaffContactsOff, true)
	for who, ctx := range map[string]context.Context{"a person": context.Background(), "a key": key} {
		opts, err := a.SwapOptions(ctx, f.branchID, f.rider1, nil)
		noErr(t, err)
		if len(opts.Riders) != 1 || (opts.Riders[0].Phone != "") != (who == "a person") || opts.Riders[0].Name == "" {
			t.Fatalf("%s reads %+v", who, opts.Riders)
		}
	}
}

// B38-1: a page with a name that is no word is a page without one: all the
// streams are noted in one statement, and its name stopped it for everyone.
func TestR14PageNamedByNobody(t *testing.T) {
	a, ctx := need(t), context.Background()
	cid, _ := customer(t)
	other, _ := customer(t)
	seat, good := app.CustomerSeat(cid), app.CustomerSeat(other)
	for _, name := range []string{"\x00", "\xff", "a\x00b", "页", "p 1", "a/b", "A1", strings.Repeat("a", 41)} {
		if k := app.PageKey(seat, name); k != "" {
			t.Errorf("a page named %q: %q", name, k)
		}
		app.ForgetPresence()
		noErr(t, a.HereOn(ctx, []string{seat}, name, false))
	}
	app.ForgetPresence()
	noErr(t, a.HereOn(ctx, []string{good}, "k3xq8d2f0am5lq2c1b", false))
	_, err := a.DB.Exec(ctx, `UPDATE presence_pages SET seen_at = now() - interval '80 seconds' WHERE seat=$1`, good)
	noErr(t, err)
	var pages []string
	for _, k := range []string{app.PageKey(seat, "\x00"), app.PageKey(good, "k3xq8d2f0am5lq2c1b")} {
		if k != "" {
			pages = append(pages, k)
		}
	}
	noErr(t, a.StillHere(ctx, pages))
	var still bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT seen_at > now() - interval '10 seconds' FROM presence_pages WHERE seat=$1`, good).Scan(&still))
	if !still {
		t.Fatal("the other customer's stream no longer says they are there")
	}
}

// M3-11: who read too fast is forgotten after 30 days by the nightly
// cleaning, with nobody over since.
func TestR14BrowseOverKept30Days(t *testing.T) {
	a, ctx := need(t), context.Background()
	old, kept := "ip:"+uniq("old"), "ip:"+uniq("new")
	_, err := a.DB.Exec(ctx, `INSERT INTO browse_over (day, who, n) VALUES (now()::date - 31, $1, 3), (now()::date - 29, $2, 3)`, old, kept)
	noErr(t, err)
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM browse_over WHERE who IN ($1, $2)`, old, kept) })
	noErr(t, a.Cleanup(ctx))
	var left []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(who) FROM browse_over WHERE who IN ($1, $2)`, old, kept).Scan(&left))
	if !slices.Equal(left, []string{kept}) {
		t.Fatalf("kept: %v; 29 days alone", left)
	}
}
