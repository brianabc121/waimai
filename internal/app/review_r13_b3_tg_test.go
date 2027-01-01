package app_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy): 竞价推广.

// B50a-5: a card's token shows nothing of what the store bids, whichever way
// it is read; changed anywhere, it is no token.
func TestR13TgCardIsSealed(t *testing.T) {
	need(t)
	a := testApp
	card := app.TgCardForTest{Plan: 912345, Merchant: 812345, Branch: 712345, Brand: 612345, Currency: "PHP", Term: "鸡饭", Slot: 2, Bid: 98765, Floor: 100,
		Price: 87654, Q: 110}
	tok := a.TgTokenForTest(card)
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	noErr(t, err)
	for _, part := range append(strings.Split(tok, "."), tok) {
		b, _ := base64.RawURLEncoding.DecodeString(part)
		for _, secret := range []string{"98765", "87654", "912345", "812345", "鸡饭", "{"} {
			if strings.Contains(string(b), secret) && len(secret) > 1 {
				t.Fatalf("the token shows %q", secret)
			}
		}
	}
	if again := a.TgTokenForTest(card); again == tok {
		t.Fatal("two cards of one ad have the same token")
	}
	for _, i := range []int{0, 13, len(raw) / 2, len(raw) - 1} {
		bad := slices.Clone(raw)
		bad[i] ^= 1
		if r := tgClick(t, base64.RawURLEncoding.EncodeToString(bad), app.TgClickInput{}); r.Counted {
			t.Fatalf("a token with byte %d changed is counted", i)
		}
	}
}

// B50a-14: a head office person who looks after some of the stores reads the
// clicks of those, may not appeal another's, and may not stop a plan that
// runs at the others too.
func TestR13TgHeadOfficeOfSomeStores(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	x := tgChainAt(t)
	x.fund(t, 20000)
	mine := tgClick(t, x.tokenAt(x.t, x.tMain, 150), app.TgClickInput{})
	other := tgClick(t, x.tokenAt(x.s, x.sMain, 210), app.TgClickInput{})
	if !mine.Charged || !other.Charged {
		t.Fatalf("clicks: %+v %+v", mine, other)
	}
	if n, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{x.tokenAt(x.s, x.sMain, 210)}}); err != nil || n != 1 {
		t.Fatalf("a card seen: %d %v", n, err)
	}
	some := *x.scope
	some.All, some.Branches = false, []int64{x.t}
	none := some
	none.Branches = nil
	for _, c := range []struct {
		name  string
		sc    *app.HQScope
		spent []int64
		shows int
		total int64
	}{{"every store", x.scope, []int64{210, 150}, 1, 360}, {"T alone", &some, []int64{150}, 0, 150}, {"no store", &none, nil, 0, 0}} {
		l, err := a.HQTgClicks(ctx, c.sc, x.brand, "", "", 0)
		noErr(t, err)
		var got []int64
		for _, k := range l.Clicks {
			got = append(got, k.Price)
		}
		if !slices.Equal(got, c.spent) {
			t.Fatalf("%s: clicks at %v, want %v", c.name, got, c.spent)
		}
		d, err := a.HQTgData(ctx, c.sc, x.office, x.brand, "", "", "day", "")
		noErr(t, err)
		if d.Total.Spent != c.total || d.Total.Shows != c.shows || d.Some == c.sc.All {
			t.Fatalf("%s: the numbers %+v", c.name, d.Total)
		}
		b, err := a.HQTgBill(ctx, c.sc, x.office, "")
		noErr(t, err)
		if b.Total.Spent != c.total || b.Total.Shows != c.shows || b.Some == c.sc.All {
			t.Fatalf("%s: the bill %+v", c.name, b.Total)
		}
	}
	all, err := a.HQTgClicks(ctx, x.scope, x.brand, "", "", 0)
	noErr(t, err)
	_, err = a.AppealHQTgClick(ctx, x.owner, &some, all.Clicks[0].ID, "不是真人点的", "")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.AppealHQTgClick(ctx, x.owner, &some, all.Clicks[1].ID, "不是真人点的", "")
	noErr(t, err)
	_, err = a.StopHQTgPlan(ctx, x.owner, &some, x.office, x.brand)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.StopHQTgPlan(ctx, x.owner, x.scope, x.office, x.brand)
	noErr(t, err)
	walletClean(t)
}

// B50a-15: the shows one network says it saw of a plan: 20 in ten minutes,
// 200 in a day. B50a-20: an IPv6 network is its line (/64), for the clicks
// too. B50b-4: reports of one person at once are one, and a network sends 5
// a day of a plan.
func TestR13TgOneNetwork(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	s := tgShopAt(t, tgSpot(), 100, nil)
	s.fund(t, 50000)
	s.bid(t, 300, 20000)
	line := func(i int) string { return fmt.Sprintf("2001:db8:77:%x::%x", s.plan%60000, i+1) }
	shows := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(shows), 0) FROM tg_shows WHERE plan_id = $1`, s.plan).Scan(&n))
		return n
	}
	see := func(ip string, n int) (got int) {
		t.Helper()
		for range n {
			k, err := a.SeeTgAds(ctx, app.TgShowsInput{Tokens: []string{s.token(201, 300, 0)}, IP: ip})
			noErr(t, err)
			got += k
		}
		return got
	}
	for i := range 25 {
		see(line(i), 1)
	}
	if n := shows(); n != 20 {
		t.Fatalf("25 shows of one line's addresses count %d", n)
	}
	if n := see("198.51.100.7", 1); n != 1 || shows() != 21 {
		t.Fatalf("another network's: %d, all %d", n, shows())
	}
	// the day: 20 each ten minutes, 200 at most
	for range 12 {
		tamper(t, `UPDATE tg_seen SET seen_at = seen_at - interval '11 minutes' WHERE ad = $1`, s.plan)
		see(line(1), 20)
	}
	// 25 seen before (5 of them not counted) and 175 more make the day's 200
	if n := shows(); n != 21+175 {
		t.Fatalf("a day's shows of one network count %d", n)
	}

	// the clicks: twenty in ten minutes, whichever address of the line
	for i := range 20 {
		if r := tgClick(t, s.token(100, 300, 0), app.TgClickInput{IP: line(i)}); !r.Charged {
			t.Fatalf("click %d: %+v", i+1, r)
		}
	}
	if r := tgClick(t, s.token(100, 300, 0), app.TgClickInput{IP: line(99)}); r.Charged {
		t.Fatalf("the line's 21st click: %+v", r)
	}

	// reports: one person's, eight at once
	cust, _ := customer(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	kept := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 0), Reason: "other", CustomerID: cust}) == nil {
				mu.Lock()
				kept++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if kept != 1 {
		t.Fatalf("one person's reports at once: %d kept", kept)
	}
	for i := range 6 {
		noErr(t, a.ReportTgAd(ctx, app.TgReportInput{Token: s.token(201, 300, 0), Reason: "other", Device: uniq("dev"), IP: line(i)}))
	}
	// one network's sixth does not count, and its sender is not told "you reported this today": they never did
	// (review 1184f67 B50a-6)
	if n := countOf(t, `SELECT count(*) FROM tg_reports WHERE plan_id = $1`, s.plan); n != 1+5 {
		t.Fatalf("%d reports kept of one person's and six of one network", n)
	}
	tgBookHour(t, s.merchantID)
	walletClean(t)
}

// B50b-1: what a merchant typed as a good's English name is an alias of the
// word for that merchant alone; a short one, a banned one and another
// store's name are aliases of nobody; a word banned later goes out of them.
func TestR13TgAliases(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	s, liar := tgShopAt(t, spot, 100, nil), tgShopAt(t, spot, 200, nil)
	term := fmt.Sprintf("藕丝%d", seq.Add(1))
	good := s.item(t, term)
	bad := liar.item(t, term)
	rival := "hippopalace" + wordOf("k", 5)
	tamper(t, `UPDATE brands SET name = $2 WHERE id = $1`, liar.brand, rival)
	tamper(t, `UPDATE menu_items SET name_en = $2 WHERE id = $1`, good, "Lotus Root Salad")
	tamper(t, `UPDATE menu_items SET name_en = $2 WHERE id = $1`, bad, "Milk Tea")
	for lang, text := range map[string]string{"en": rival, "fr": "ab", "es": "raices de loto"} {
		_, err := a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
			VALUES ('item', $1, 'name', $2, $3, $4, 'machine', 'x')`, good, lang, s.branchID, text)
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		VALUES ('item', $1, 'name', 'vi', $2, 'burger pizza', 'human', 'x')`, bad, liar.branchID)
	noErr(t, err)
	w := tgWordOf(s.words(t, 5000, app.TgWordInput{Term: term, Bid: 300}), term)
	if w.Status != "ok" || !slices.Contains(w.Alias, "lotus root salad") || !slices.Contains(w.Alias, "raices de loto") {
		t.Fatalf("the word: %+v", w)
	}
	for _, no := range []string{"milk tea", "burger pizza", strings.ToLower(rival), "ab"} {
		if slices.Contains(w.Alias, no) {
			t.Fatalf("%q is an alias of %s: %v", no, term, w.Alias)
		}
	}
	banned, err := a.BanTgWord(ctx, adminActor(t), "PH", "raices", "平台暂不开放")
	noErr(t, err)
	t.Cleanup(func() {
		for _, b := range banned {
			if b.Word == "raices" {
				_, _ = a.UnbanTgWord(context.Background(), adminActor(t), b.ID)
			}
		}
	})
	l, err := a.MerchantTgPlans(ctx, s.branchID)
	noErr(t, err)
	if w := tgWordOf(l.Brands[0].Plan.Words, term); w.Status != "ok" || slices.ContainsFunc(w.Alias, func(x string) bool { return strings.Contains(x, "raices") }) ||
		!slices.Contains(w.Alias, "lotus root salad") {
		t.Fatalf("banned since: %+v", w)
	}
	w = tgWordOf(s.words(t, 5000, app.TgWordInput{Term: term, Bid: 310}), term)
	if slices.Contains(w.Alias, "raices de loto") {
		t.Fatalf("saved again: %+v", w)
	}
}

// B50c-1: a directory entry the platform turned down at its last look is not
// promoted, whatever it said before; one being looked at again keeps the word
// it had. B50c-2: nor one that is listed in a category that may not be, as
// one of its other categories. M3-3: schools are looked at first.
func TestR13TgYpLookedAt(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	rules, err := a.AdminTgCatRules(ctx)
	noErr(t, err)
	for _, slug := range []string{"intl-school", "chinese-school", "study-abroad"} {
		i := slices.IndexFunc(rules, func(r app.TgCatRule) bool { return r.Slug == slug })
		if i < 0 || rules[i].Rule != "review" {
			t.Fatalf("%s is not looked at first: %+v", slug, rules)
		}
	}
	c := ypCity(t)
	tgChannelHere(t, c.p.cc, "yp", 100, 5000)
	var ad *app.StoreYp
	var branch int64
	var owner *app.User
	for i := range 6 {
		s := newStore(t, false)
		c.p.in(t, s, 0.002*float64(i+1))
		tamper(t, `UPDATE branches SET business_type='full', phone=$2, name=$3 WHERE id=$1`, s.branchID, ypNumber(), fmt.Sprintf("湘菜馆 %d %s", i, wordOf("s", 4)))
		page, err := a.StoreYps(ctx, s.branchID)
		noErr(t, err)
		if i > 0 {
			continue
		}
		ad = page.Entries[slices.IndexFunc(page.Entries, func(e *app.StoreYp) bool { return e.Auto })]
		branch, owner = s.branchID, hireOwner(t, s)
		tamper(t, `UPDATE yp_entries SET price_note = '人均 ₱350', intro = $2, langs = '{zh,en}' WHERE code = $1`, ad.Code,
			"正宗湘菜，剁椒鱼头、小炒肉都是招牌，可以订包间，中午有套餐。")
		var m int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, branch).Scan(&m))
		_, err = a.RecordTgReceipt(ctx, adminActor(t), m, app.TgReceiptInput{Currency: "PHP", Amount: 50000, Method: "现金", Note: "业务员当面收"}, uniq("r"))
		noErr(t, err)
		_, err = a.SaveTgChannelPlan(ctx, owner, branch, "yp", mainBrand(t, branch),
			app.TgChannelPlanInput{Active: true, DailyBudget: 10000, Bids: map[string]int64{"yp": 300}})
		noErr(t, err)
	}
	shown := func(step string, want bool) {
		t.Helper()
		l, err := a.YpEntries(ctx, app.YpQuery{PlazaID: c.plaza, At: &c.at, Category: ad.Category, Ads: true})
		noErr(t, err)
		if got := slices.ContainsFunc(l.Entries, func(e *app.YpCard) bool { return e.Ad != nil }); got != want {
			t.Fatalf("%s: an ad %v, want %v", step, got, want)
		}
		ch, err := a.MerchantTgChannel(ctx, branch, "yp")
		noErr(t, err)
		if on := len(ch.Items) == 1 && ch.Items[0].Why == ""; on != want {
			t.Fatalf("%s: the store's page %+v, want on %v", step, ch.Items, want)
		}
	}
	shown("as it is", true)
	// one of its other categories may not be promoted, or is looked at first
	var extra int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT c.id FROM yp_categories c JOIN yp_entries e ON e.code = $1 WHERE c.id <> e.category_id AND c.parent_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM tg_cat_rules r WHERE r.channel = 'yp' AND r.category_id IN (c.id, c.parent_id)) ORDER BY c.id LIMIT 1`, ad.Code).Scan(&extra))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM tg_cat_rules WHERE channel = 'yp' AND category_id = $1`, extra)
	})
	tamper(t, `UPDATE yp_entries SET extra_cats = ARRAY[$2::bigint] WHERE code = $1`, ad.Code, extra)
	shown("one more category", true)
	_, err = a.SetTgCatRule(ctx, adminActor(t), app.TgCatRule{Channel: "yp", CategoryID: extra, Rule: "no", Note: "test"})
	noErr(t, err)
	shown("the other category is not promoted", false)
	_, err = a.SetTgCatRule(ctx, adminActor(t), app.TgCatRule{Channel: "yp", CategoryID: extra, Rule: "review", Note: "test"})
	noErr(t, err)
	shown("the other category is looked at first", false)

	look := func(ok bool) {
		t.Helper()
		proof, err := a.AddFeeFile(ctx, "proof", branch, owner.ID, app.Upload{Data: shotJPEG(t)})
		noErr(t, err)
		_, err = a.AskTgReview(ctx, owner, branch, app.TgReviewAsk{Code: ad.Code, Files: []int64{proof}, Note: "营业执照"})
		noErr(t, err)
		var rid int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT v.id FROM tg_item_reviews v JOIN yp_entries e ON e.id = v.target_id AND v.target_kind = 'yp'
			WHERE e.code = $1 AND v.status = 'asked'`, ad.Code).Scan(&rid))
		if ok {
			shown("asked, not answered", false)
		} else {
			shown("asked again, the yes before still good", true)
		}
		why := ""
		if !ok {
			why = "执照过期了"
		}
		_, err = a.DecideTgReview(ctx, adminActor(t), rid, ok, why)
		noErr(t, err)
	}
	look(true)
	shown("passed", true)
	look(false)
	shown("turned down at the next look", false)
}

// B50d-16: a person's photos of transfers they sent with no top-up: ten at
// most, gone after a day; one a top-up was sent with stays.
func TestR13TgcLoosePhotos(t *testing.T) {
	m := tgMarket(t)
	ctx, a := context.Background(), testApp
	id := m.seller(t)
	var first int64
	for i := range 10 {
		f := tgcShot(t, id, nil)
		if i == 0 {
			first = f
		}
	}
	_, err := a.AddTgcProof(ctx, id, app.Upload{Data: shotJPEG(t)})
	wantCode(t, err, "TOO_MANY_REQUESTS")
	// another's do not count
	tgcShot(t, m.seller(t), nil)
	left := func() int { return countOf(t, `SELECT count(*) FROM fee_files WHERE customer_id = $1`, id) }
	noErr(t, a.Cleanup(ctx))
	if n := left(); n != 10 {
		t.Fatalf("today's: %d left", n)
	}
	// one of them is a top-up's
	at := time.Now().Add(-time.Hour)
	p, err := a.SubmitTgcTopup(ctx, id, uniq("tgc"), app.TgcTopupInput{Amount: 10000, AccountID: feePayAccount(t).ID, PaidAt: &at, RefTail: "A1B2",
		Payer: "Maya 0918-777-1357", ProofID: first})
	noErr(t, err)
	tamper(t, `UPDATE fee_files SET created_at = now() - interval '25 hours' WHERE customer_id = $1`, id)
	noErr(t, a.Cleanup(ctx))
	if n := left(); n != 1 {
		t.Fatalf("a day later: %d left", n)
	}
	tgcShot(t, id, nil)
	_, err = a.RejectTgcTopup(ctx, adminActor(t), p.ID, "没有收到")
	noErr(t, err)
}
