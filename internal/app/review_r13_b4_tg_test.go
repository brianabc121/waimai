package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The fourth batch of review bea0966 (docs/reviews/R13-bea0966.md §7.4): the
// rest of the stores' ads. The amounts are worked by hand in
// PRICING_CHECK.md (TG-S30 and TG-S31).

// tgNotes are the platform's messages about the ads queued for a store.
func tgNotes(t *testing.T, branch int64) []string {
	t.Helper()
	var out []string
	rows, err := testApp.DB.Query(context.Background(), `SELECT payload->>'text' FROM jobs WHERE kind = 'community_store_note'
		AND (payload->>'branch_id')::bigint = $1 ORDER BY id`, branch)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var s string
		noErr(t, rows.Scan(&s))
		if strings.Contains(s, "推广金") {
			out = append(out, s)
		}
	}
	noErr(t, rows.Err())
	return out
}

// What the platform does with a merchant's 推广金 is told once, with the
// change itself (B50a-4, B50a-17): said again with the same key, nothing
// more; a payment back is of a day that was (B50a-18).
func TestR13TgNotesOnce(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	want := func(step string, n int) {
		t.Helper()
		if got := tgNotes(t, s.branchID); len(got) != n {
			t.Fatalf("%s: %d messages, want %d: %v", step, len(got), n, got)
		}
	}
	in := app.TgReceiptInput{Currency: "PHP", Amount: 500000, Method: "现金", Note: "业务员当面收"}
	key := uniq("r")
	p, err := a.RecordTgReceipt(ctx, admin, s.merchantID, in, key)
	noErr(t, err)
	want("a receipt", 1)
	again, err := a.RecordTgReceipt(ctx, admin, s.merchantID, in, key)
	noErr(t, err)
	if again.ID != p.ID {
		t.Fatalf("the same key: %d, then %d", p.ID, again.ID)
	}
	want("the same key again", 1)
	_, err = a.RevokeTgTopup(ctx, admin, p.ID, "记错商户了", uniq("v"))
	noErr(t, err)
	want("taken back", 2)
	_, err = a.RecordTgReceipt(ctx, admin, s.merchantID, in, key)
	noErr(t, err)
	want("the receipt's key once more", 2)

	acc := feePayAccount(t)
	said := s.tgSay(t, s.owner, acc.ID, 20000, "A1B2")
	_, err = a.ConfirmTgTopup(ctx, admin, said.ID, 0, "", uniq("c"))
	noErr(t, err)
	want("confirmed", 3)
	r, err := a.AskTgRefund(ctx, s.owner, s.branchID, uniq("a"), app.TgRefundAsk{Amount: 5000, SendTo: "GCash 0917 555 0123 Ana", Note: "不投了"})
	noErr(t, err)
	day := func(back int) string {
		return time.Now().In(time.FixedZone("PHT", 8*3600)).AddDate(0, 0, -back).Format("2006-01-02")
	}
	pay := func(on string) error {
		_, err := a.PayTgRefund(ctx, admin, r.ID, app.TgRefundPay{Amount: 5000, PaidOn: on, TransferRef: "GC-7788"}, uniq("p"))
		return err
	}
	for _, on := range []string{day(-1), day(92), day(-20000)} {
		wantCode(t, pay(on), "MB_PAID_ON")
	}
	want("not paid back yet", 3)
	noErr(t, pay(day(0)))
	want("paid back", 4)
	s.tg(t, "at the end", tgAccts{Balance: 15000, Paid: -20000, Out: 5000})
	walletClean(t)
}

// The record of the 推广金 goes on past its first page, and so do the
// top-ups and the payments back a store reads (B50a-19).
func TestR13TgBookPages(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	for i := range 203 {
		_, err := a.RecordTgReceipt(ctx, admin, s.merchantID, app.TgReceiptInput{Currency: "PHP", Amount: int64(100 + i), Method: "现金", Note: "业务员当面收"},
			uniq("r"))
		noErr(t, err)
	}
	seen, last := map[int64]bool{}, int64(0)
	var before app.TgBefore
	pages := 0
	for more := true; more; pages++ {
		p, err := a.MerchantTg(ctx, s.branchID, "PHP", before)
		noErr(t, err)
		for _, l := range p.Lines {
			if seen[l.ID] || last != 0 && l.ID >= last {
				t.Fatalf("page %d: the line %d after %d again", pages+1, l.ID, last)
			}
			seen[l.ID], last = true, l.ID
		}
		if more = p.LinesMore; more && len(p.Lines) == 0 {
			t.Fatal("more, and nothing on the page")
		}
		before.Lines = last
	}
	if len(seen) != 203 || pages < 2 {
		t.Fatalf("%d lines in %d pages, want 203", len(seen), pages)
	}
	b, err := a.AdminTgWallets(ctx, "", s.merchantID, "PHP", 0)
	noErr(t, err)
	if !b.LinesMore || len(b.Lines) == 0 || len(b.Lines) >= 203 {
		t.Fatalf("the platform's page: %d lines, more %v", len(b.Lines), b.LinesMore)
	}
	next, err := a.AdminTgWallets(ctx, "", s.merchantID, "PHP", b.Lines[len(b.Lines)-1].ID)
	noErr(t, err)
	if len(b.Lines)+len(next.Lines) != 203 {
		t.Fatalf("the platform's two pages: %d and %d", len(b.Lines), len(next.Lines))
	}
}

// Two presses of the first save at once open one plan (B50a-11), and what
// is logged says as what the person did it (B50a-12).
func TestR13TgPlanSavedTwice(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	for round := range 5 {
		s := tgShopAt(t, tgSpot(), 100, nil)
		errs := make([]error, 4)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 10000, NearbyBid: int64(300 + i)})
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, save %d: %v", round, i, err)
			}
		}
		if round > 0 {
			continue
		}
		_, err := a.StopTgPlan(ctx, s.owner, s.branchID, s.brand)
		noErr(t, err)
		var saved, stopped int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action = 'tg.plan_saved'), count(*) FILTER (WHERE action = 'tg.plan_stopped')
			FROM audit_logs WHERE branch_id = $1 AND actor_type = 'staff' AND actor_role = 'owner'`, s.branchID).Scan(&saved, &stopped))
		if saved != 4 || stopped != 1 {
			t.Fatalf("logged as the owner: %d saved, %d stopped", saved, stopped)
		}
	}
}

// The platform finds a head office's plan by its brand's name (B50a-13),
// and reads what each kind of a channel is bid at.
func TestR13TgPlansFound(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	x := tgChainAt(t)
	name := "阿香米线" + uniq("")
	_, err := a.DB.Exec(ctx, `UPDATE chain_brands SET name = $2 WHERE id = $1`, x.brand, name)
	noErr(t, err)
	l, err := a.AdminTgPlans(ctx, "", 0, name, 0)
	noErr(t, err)
	if len(l.Plans) != 1 || l.Plans[0].ID != x.plan || l.Plans[0].BrandName != name {
		t.Fatalf("found by the head office brand's name: %+v", l.Plans)
	}
}

// What the platform said of a search word stands when the owner takes the
// word out and puts it back (B50b-2), refused or let be bought.
func TestR13TgWordStands(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.item(t, "冰咖啡")
	both := []app.TgWordInput{{Term: "咖啡", Bid: 300}, {Term: "火锅", Bid: 300}, {Term: "奶茶", Bid: 300}}
	ws := s.words(t, 10000, both...)
	if tgWordOf(ws, "咖啡").Status != "ok" || tgWordOf(ws, "火锅").Status != "review" {
		t.Fatalf("at first: %+v", ws)
	}
	for term, ok := range map[string]bool{"咖啡": false, "火锅": false, "奶茶": true} {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tg_bids WHERE plan_id = $1 AND term = $2`, s.plan, term).Scan(&id))
		_, err := a.LookAtTgWord(ctx, admin, id, ok, "看过了", uniq("w"))
		noErr(t, err)
	}
	s.words(t, 10000, app.TgWordInput{Term: "鸡饭", Bid: 300})
	ws = s.words(t, 10000, both...)
	for term, want := range map[string]string{"咖啡": "refused", "火锅": "refused", "奶茶": "ok"} {
		w := tgWordOf(ws, term)
		if w.Status != want || want == "refused" && (w.Why != "platform" || w.Note != "看过了") {
			t.Fatalf("%s taken out and put back: %+v", term, w)
		}
	}
	// one that waits still waits, and the platform's list names it once
	l, err := a.AdminTgWords(ctx, "refused", "PH", "")
	noErr(t, err)
	n := 0
	for _, w := range l.Words {
		if w.PlanID == s.plan {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("the platform's refused words of the plan: %d", n)
	}
}

// The words the platform looked at are listed by when it did, the last
// first, however old the word (B50b-7), page after page.
func TestR13TgWordsByWhenLookedAt(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	var words []app.TgWordInput
	for i := range 30 {
		words = append(words, app.TgWordInput{Term: fmt.Sprintf("特色%d号锅", i), Bid: 300})
	}
	s.words(t, 10000, words...)
	other := tgShopAt(t, tgSpot(), 100, nil)
	for i := range words {
		words[i].Term = fmt.Sprintf("招牌%d号面", i)
	}
	other.words(t, 10000, words...)
	// looked at in an order of its own: the last added first
	var ids []int64
	rows, err := a.DB.Query(ctx, `SELECT id FROM tg_bids WHERE plan_id = ANY($1) AND term <> '' ORDER BY id DESC`, []int64{s.plan, other.plan})
	noErr(t, err)
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	noErr(t, rows.Err())
	for _, id := range ids {
		_, err := a.LookAtTgWord(ctx, admin, id, false, "看过了", uniq("w"))
		noErr(t, err)
	}
	slices.Reverse(ids) // the last looked at first
	var got []int64
	next := ""
	for range 200 {
		l, err := a.AdminTgWords(ctx, "refused", "PH", next)
		noErr(t, err)
		for _, w := range l.Words {
			if w.PlanID == s.plan || w.PlanID == other.plan {
				got = append(got, w.ID)
			}
		}
		if next = l.Next; !l.More || len(got) >= len(ids) {
			break
		}
	}
	if !slices.Equal(got, ids) {
		t.Fatalf("by when looked at: %v\nwant %v", got, ids)
	}
	_, err = a.AdminTgWords(ctx, "refused", "PH", "12")
	wantCode(t, err, "VALIDATION")
}

// TG-S31 (TG51; B50b-3): an order is given to the last click before it,
// whatever stretch or channel is read. A customer clicks an ad on the 1st
// at 23:00 (₱2.01) and one on the 2nd at 09:00 (₱1.50), and orders on the
// 2nd at 10:00: 120.00 + packing 10.00 + delivery 49.00 = ₱179.00.
//
//	the 1st alone: 2.01 spent, no order; the 2nd alone, and both days:
//	  one order of 179.00, the 2nd's (179.00 ÷ 1.50 = 119.33); the two days
//	  read one by one add up to the one order too
//	the first click of a listing of 房屋 of the brand instead: read by
//	  channel 房屋 brought none, the mall the one
func TestR13TgOrderGivenOnce(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, func(in *app.SettingsInput) { in.PackagingFee = 1000 })
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	cust, phone := customer(t)
	loc := time.FixedZone("PHT", 8*3600)
	now := time.Now().In(loc)
	second := time.Date(now.Year(), now.Month(), now.Day()-2, 0, 0, 0, 0, loc)
	first := second.AddDate(0, 0, -1)
	d1, d2 := first.Format("2006-01-02"), second.Format("2006-01-02")
	var clicks []int64
	// as they were made, for the books' check
	t.Cleanup(func() {
		tamper(t, `UPDATE tg_clicks SET channel = 'mall', kind = 'nearby', target_kind = '', target_id = NULL, created_at = now(), day = (now() AT TIME ZONE 'Asia/Manila')::date
			WHERE id = ANY($1)`, clicks)
		walletClean(t)
	})
	for i, price := range []int64{201, 150} {
		if r := tgClick(t, s.token(price, 300, 0), app.TgClickInput{CustomerID: cust}); !r.Charged {
			t.Fatalf("a click: %+v", r)
		}
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM tg_clicks WHERE plan_id = $1`, s.plan).Scan(&id))
		clicks = append(clicks, id)
		at, day := first.Add(23*time.Hour), d1
		if i == 1 {
			at, day = second.Add(9*time.Hour), d2
		}
		tamper(t, `UPDATE tg_clicks SET created_at = $2, day = $3::date WHERE id = $1`, id, at, day)
	}
	o := s.orderAs(t, phone, false, []app.QuoteLineInput{{ItemID: s.rice, Qty: 1}})
	if o.Totals.Total != 17900 {
		t.Fatalf("the order: %+v", o.Totals)
	}
	tamper(t, `UPDATE orders SET created_at = $2 WHERE id = $1`, o.ID, second.Add(10*time.Hour))
	read := func(from, to, channel string) app.TgDataRow {
		t.Helper()
		d, err := a.MerchantTgData(ctx, s.branchID, 0, from, to, "day", channel)
		noErr(t, err)
		return d.Total
	}
	want := func(what string, r app.TgDataRow, spent int64, orders int, amount int64) {
		t.Helper()
		if r.Spent != spent || r.Orders != orders || r.Amount != amount {
			t.Fatalf("TG-S31 %s: %+v; hand-worked %d spent, %d orders, %d", what, r, spent, orders, amount)
		}
	}
	want("the 1st", read(d1, d1, ""), 201, 0, 0)
	want("the 2nd", read(d2, d2, ""), 150, 1, 17900)
	both := read(d1, d2, "")
	want("both days", both, 351, 1, 17900)
	if r := read(d2, d2, ""); r.Return == nil || *r.Return != 11933 {
		t.Fatalf("TG-S31 the return of the 2nd: %+v", r)
	}
	// the later click is of the brand's 房屋: the order is that channel's
	tamper(t, `UPDATE tg_clicks SET channel = 'homes', kind = 'homes_rent', target_kind = 'house', target_id = 1 WHERE id = $1`, clicks[0])
	want("房屋 alone", read(d1, d2, "homes"), 201, 0, 0)
	want("the mall alone", read(d1, d2, "mall"), 150, 1, 17900)
}

// TG-S30 (TG17, TG-S15; B50b-5): a bid below the floor shows nothing
// whatever its quality, so the page foretells nothing. The floor of a
// search ₱2.00, q 1.20 with a good of the name: ₱1.80 × 1.20 = 2.16, over
// the floor's 2.00 × 1.00, and still does not bid; at ₱2.00 there are
// clicks to have.
func TestR13TgEstimateBelowFloor(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot, city := tgSpot(), uniq("城")
	var shops []*tgShop
	for i := range 2 {
		s := tgShopAt(t, spot, float64(100*(i+1)), nil)
		_, err := a.DB.Exec(ctx, `UPDATE branches SET city = $2 WHERE id = $1`, s.branchID, city)
		noErr(t, err)
		s.fund(t, 50000)
		s.bid(t, 300, 20000)
		shops = append(shops, s)
	}
	shops[0].item(t, "椰子咖啡")
	shops[1].clickAt(t, "search", "咖啡", 1, 200, 100, 0, 200, 70)
	guess := func(bid int64) app.TgGuess {
		t.Helper()
		e, err := a.TgEstimate(ctx, shops[0].branchID, shops[0].brand, app.TgPlanInput{DailyBudget: 20000,
			Words: []app.TgWordInput{{Term: "咖啡", Bid: bid}}})
		noErr(t, err)
		for _, g := range e.Places {
			if g.Term == "咖啡" {
				return g
			}
		}
		t.Fatalf("no such place: %+v", e.Places)
		return app.TgGuess{}
	}
	if g := guess(180); g.Q != 120 || !g.Short || g.Low != 0 || g.High != 0 || g.SpendHigh != 0 {
		t.Fatalf("TG-S30 ₱1.80 below the floor of ₱2.00: %+v", g)
	}
	if g := guess(200); g.Short || g.High == 0 {
		t.Fatalf("TG-S30 at the floor: %+v", g)
	}
	_, err := a.SaveTgPlan(ctx, shops[0].owner, shops[0].branchID, shops[0].brand, app.TgPlanInput{Active: true, DailyBudget: 20000,
		Words: []app.TgWordInput{{Term: "咖啡", Bid: 180}}})
	wantCode(t, err, "TG_BID_LOW")
	walletClean(t)
}

// The platform's one-way buttons pressed again with the same key are
// answered as the first time, with another key refused (B50b-6); a word
// written when an appeal is let through is as long as any (B50b-8).
func TestR13TgSameKeySameAnswer(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 10000)
	s.bid(t, 300, 10000)
	twice := func(what, code string, f func(key string) error) {
		t.Helper()
		key := uniq("k")
		noErr(t, f(key))
		if err := f(key); err != nil {
			t.Fatalf("%s, the same key again: %v", what, err)
		}
		wantCode(t, f(uniq("k")), code)
	}
	tgClick(t, s.token(201, 300, 0), app.TgClickInput{})
	click := s.clicks(t)[0].ID
	twice("the appeal", "TG_APPEALED", func(key string) error {
		_, err := a.AppealTgClick(ctx, s.owner, s.branchID, click, "顾客说点错了", key)
		return err
	})
	l, err := a.AdminTgAppeals(ctx, "asked", s.merchantID, 0)
	noErr(t, err)
	if len(l.Appeals) != 1 {
		t.Fatalf("one appeal: %+v", l.Appeals)
	}
	_, err = a.DecideTgAppeal(ctx, admin, l.Appeals[0].ID, true, ".", uniq("k"))
	wantCode(t, err, "VALIDATION")
	twice("the appeal refused", "TG_DECIDED", func(key string) error {
		_, err := a.DecideTgAppeal(ctx, admin, l.Appeals[0].ID, false, "点击间隔正常", key)
		return err
	})
	// a person's card reported, a merchant kept off
	who, _ := customer(t)
	noErr(t, a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 0), CustomerID: who, Reason: "wrong"}))
	var report int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM tg_reports WHERE plan_id = $1`, s.plan).Scan(&report))
	twice("the report", "TG_DONE", func(key string) error { return a.DoneTgReport(ctx, admin, report, "看过，没问题", key) })
	b, err := a.BlockTgMerchant(ctx, admin, s.merchantID, app.TgBlockInput{Note: "刷自己的广告"})
	noErr(t, err)
	twice("the bar lifted", "TG_LIFTED", func(key string) error {
		_, err := a.LiftTgBlock(ctx, admin, b.ID, "说明白了", key)
		return err
	})
	// the same key for something else said is refused
	key := uniq("k")
	s.words(t, 10000, app.TgWordInput{Term: "火锅", Bid: 300})
	var word int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM tg_bids WHERE plan_id = $1 AND term = '火锅'`, s.plan).Scan(&word))
	_, err = a.LookAtTgWord(ctx, admin, word, true, "", key)
	noErr(t, err)
	if _, err = a.LookAtTgWord(ctx, admin, word, false, "改主意了", key); err == nil {
		t.Fatal("the same key for another answer")
	}
	walletClean(t)
}

// The floors to come are in the order they begin, whenever each was set,
// one set long before a hundred others too (B50b-9).
func TestR13TgFloorsToCome(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	clear := func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_floors WHERE country_code = 'BN'`)
	}
	clear()
	t.Cleanup(clear)
	add := func(floor int64, days, set int) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note, created_at)
			VALUES ('BN', 'nearby', 'BND', $1, 1000, now() + make_interval(days => $2), 'test', now() - make_interval(days => $3))`, floor, days, set)
		noErr(t, err)
	}
	add(40, 30, 200) // set first of all, begins last
	add(20, -1, 150)
	for i := range 100 {
		add(20, -1, 100-i)
	}
	add(30, 7, 0)
	r, err := a.AdminTgRules(ctx, "BN")
	noErr(t, err)
	var got []int64
	for _, f := range r.Coming["nearby"] {
		got = append(got, f.Floor)
	}
	if !slices.Equal(got, []int64{30, 40}) {
		t.Fatalf("to come: %v, want the next one first", got)
	}
}

// The platform's today is the day of the store a plan is of, as a click is
// written (B50b-10), not that of the store on the card.
func TestR13TgOverviewDay(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	x := tgChainAt(t)
	x.fund(t, 50000)
	// the office half the world ahead of the store on the card
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone = CASE WHEN id = $1 THEN 'Pacific/Kiritimati' ELSE 'Pacific/Pago_Pago' END WHERE id = ANY($2)`,
		x.office, []int64{x.t, x.s, x.office})
	noErr(t, err)
	store, outlet := x.t, x.tMain
	if x.office == x.t {
		store, outlet = x.s, x.sMain
	}
	today := func() (country, channel int) {
		t.Helper()
		o, err := a.AdminTgOverview(ctx)
		noErr(t, err)
		for _, c := range o.Countries {
			country += c.Clicks
		}
		for _, c := range o.Channels {
			if c.Channel == "mall" {
				channel += c.Clicks
			}
		}
		return
	}
	c0, h0 := today()
	if r := tgClick(t, x.tokenAt(store, outlet, 201), app.TgClickInput{}); !r.Charged {
		t.Fatalf("a click: %+v", r)
	}
	if c1, h1 := today(); c1 != c0+1 || h1 != h0+1 {
		t.Fatalf("today: %d and %d clicks, then %d and %d", c0, h0, c1, h1)
	}
	walletClean(t)
}

// F25b-18: only the places a plan bids at need a floor: where the platform
// set the search's and not yet 附近的店's, a plan of words is saved.
func TestR13TgOnlySearchFloor(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.item(t, "椰子咖啡")
	const cc = "QX"
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code = $2 WHERE id = $1`, s.branchID, cc)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note)
		VALUES ($1, 'search', 'PHP', 200, 5000, now() - interval '1 minute', 'test')`, cc)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_floors WHERE country_code = $1`, cc)
	})
	p, err := a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 20000,
		Words: []app.TgWordInput{{Term: "咖啡", Bid: 300}}})
	noErr(t, err)
	if p.Brands[0].Plan == nil || len(p.Brands[0].Plan.Words) != 1 {
		t.Fatalf("the plan of words: %+v", p.Brands[0].Plan)
	}
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 20000, NearbyBid: 300,
		Words: []app.TgWordInput{{Term: "咖啡", Bid: 300}}})
	wantCode(t, err, "TG_NOT_HERE")
}
