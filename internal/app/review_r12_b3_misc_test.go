package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review d70f746, batch 3 (permissions and privacy): what is left of it:
// codes, tickets, statistics, a run's transfers, closed accounts, news,
// templates.

// B37-6: wrong digits sent at once are one after the other: five of them and
// the person waits, whoever sent how many at once.
func TestReviewR12B3WrongDigitsAtOnce(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	wrong := notTail(o)
	var wg sync.WaitGroup
	var mu sync.Mutex
	told, waiting := 0, 0
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, wrong)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				t.Errorf("a try: %v", err)
			case res.Waiting:
				waiting++
			case !res.OK:
				told++
			}
		}()
	}
	wg.Wait()
	if n, _ := checks(t, o.ID); n != 5 || told != 5 || waiting != 7 {
		t.Fatalf("12 wrong at once: %d kept, %d told they are wrong, %d told to wait; want 5, 5, 7", n, told, waiting)
	}
	// the right ones wait too
	res, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	noErr(t, err)
	if res.OK || !res.Waiting || res.WaitUntil == nil {
		t.Fatalf("while they wait: %+v", res)
	}
}

// B34-9: the platform gave Pedro's order to Ben, of whom it said nothing but
// the name: Pedro's plate goes after 30 days all the same.
func TestReviewR12B3PlateOfTheRiderBefore(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	id, ref := pushedOrder(t, r.OrderID), app.PushRef{No: no}
	now := time.Now()
	for i, in := range []app.PushRiderInput{
		{Status: "assigned", RiderRef: "R-20931", RiderName: "Pedro S.", Plate: "TRK 5567"},
		{Status: "assigned", RiderName: "Ben"},
	} {
		at := now.Add(time.Duration(i-5) * time.Minute)
		in.OccurredAt = &at
		_, err := a.PushRider(ctx, f.partner, ref, in)
		noErr(t, err)
	}
	was := func() (phone, plate, before string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT rider_phone, rider_plate, rider_was_plate FROM platform_pushes WHERE order_id=$1`, id).Scan(&phone, &plate, &before))
		return
	}
	if p, q, b := was(); p != "" || q != "" || b != "TRK 5567" {
		t.Fatalf("Ben after Pedro: %q %q, before %q", p, q, b)
	}
	_, err = a.PushCancel(ctx, f.partner, ref, "顾客取消", nil)
	noErr(t, err)
	tamper(t, `UPDATE orders SET closed_at = now() - interval '31 days' WHERE id=$1`, id)
	_, err = a.MaskPushContacts(ctx)
	noErr(t, err)
	if _, _, b := was(); b != "" {
		t.Fatalf("31 days on the plate of the rider before is still kept: %q", b)
	}
}

// B04…-1: "auto" is the customer's yes for paying; sent with a texted code
// for a top-up it goes past nothing: each wrong try counts, and after five
// the right code is refused too.
func TestReviewR12B3AutoIsNoWayPastTheCount(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	st, err := a.StartStaffTopup(ctx, s.branchID, app.TopupInput{TierID: s.big, Phone: phone}, s.staff)
	noErr(t, err)
	try := func(code string) error {
		_, err := a.ConfirmTopup(ctx, s.branchID, st.Topup.ID, app.TopupConfirm{PayType: "cash",
			Verify: &app.CreditVerify{ID: st.Verify.ID, Code: code, Auto: true}}, s.staff)
		return err
	}
	for range 5 {
		wantCode(t, try(otherCode(st.Verify.DevCode)), "OTP_INVALID")
	}
	var tries int
	noErr(t, a.DB.QueryRow(ctx, `SELECT attempts FROM wallet_verifications WHERE id=$1`, st.Verify.ID).Scan(&tries))
	if tries != 5 {
		t.Fatalf("5 wrong codes sent with auto: %d counted", tries)
	}
	if err := try(st.Verify.DevCode); err == nil {
		t.Fatal("after five wrong tries the code was still taken")
	}
	if b := storedAt(t, cust, s.branchID); b.Balance != 0 {
		t.Fatalf("nothing topped up: %+v", b)
	}
	walletClean(t)
}

// B04…-4, -5: a number that kept no money here is not told apart: neither
// by the desk's look at a balance, nor by a wrong pay code.
func TestReviewR12B3WhoHasAnAccount(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	bal, err := a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if bal.CustomerID != 0 || bal.Balance != 0 {
		t.Fatalf("a customer of the platform with no money here: %+v", bal)
	}
	nobody := phone[:len(phone)-4] + "0000"
	if nobody == phone {
		nobody = phone[:len(phone)-4] + "0001"
	}
	rice := s.goods(t, "饭", 28100)
	pay := func(phone string) (string, string) {
		_, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
			Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}},
			Credit: &app.CreditVerify{PayCode: "123456"}})
		var e *app.Error
		if !errors.As(err, &e) {
			t.Fatalf("a made-up pay code of %s: %v", phone, err)
		}
		return e.Code, e.Message
	}
	c1, m1 := pay(phone)
	c2, m2 := pay(nobody)
	if c1 != c2 || m1 != m2 || c1 != "OTP_INVALID" {
		t.Fatalf("a number with an account answers %s %q, one without %s %q", c1, m1, c2, m2)
	}
	s.topupByCode(t, cust, s.big)
	bal, err = a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if bal.CustomerID != cust || bal.Balance != 24000 {
		t.Fatalf("with money here: %+v; hand-worked 200.00 + 40.00", bal)
	}
}

// B37-5: a store keeping no stock, rice 159.00. A of its first brand failed
// and closed: 2 portions, 318.00; B of its second brand: 3 portions, 477.00.
// Who works for the second alone counts 1 order, 3 portions, 477.00; who
// may not see takings gets no amounts.
func TestReviewR12B3WastePageOfABrand(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	hcd, err := a.CreateBrand(ctx, g.branchID, g.staff, app.BrandInput{Name: "第二品牌", Code: brandCode("HD"), Delivery: true, MallVisible: true})
	noErr(t, err)
	second := hcd.ID
	for i, qty := range []int{2, 3} {
		o := g.readyAndOut(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.rice, Qty: qty}))
		o, err := a.StaffFail(ctx, o.ID, app.FailInput{Code: "unreachable"}, g.staff)
		noErr(t, err)
		_, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "unreachable", Fault: "customer", ExpectPaid: i64(0)}, g.staff)
		noErr(t, err)
		checked(t, fmt.Sprintf("closed %d", i), o.ID)
		if i == 1 {
			// the page's question alone: put back after, its member is of the
			// first brand (D15, which every order is checked for at the end)
			first := o.BrandID
			tamper(t, `UPDATE orders SET brand_id=$2 WHERE id=$1`, o.ID, second)
			t.Cleanup(func() { tamper(t, `UPDATE orders SET brand_id=$2 WHERE id=$1`, o.ID, first) })
		}
	}
	tz := ""
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, g.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	today := time.Now().In(loc)
	from, to := today.AddDate(0, 0, -1).Format("2006-01-02"), today.AddDate(0, 0, 1).Format("2006-01-02")
	name := uniq("m")
	id, err := a.CreateStaff(ctx, g.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "Mia", Role: "manager"})
	noErr(t, err)
	goods := func(u *app.User) *app.StatsGoods {
		t.Helper()
		w, err := a.StoreWasteStats(ctx, u, g.branchID, "custom", from, to)
		noErr(t, err)
		if w.Goods == nil {
			t.Fatal("no goods for a store without stock")
		}
		return w.Goods
	}
	if v := goods(userByLogin(t, name)); v.FailOrders != 2 || v.FailPortions != 5 || v.FailValue == nil || *v.FailValue != 79500 {
		t.Fatalf("the whole store: %+v; hand-worked 2 orders, 5 portions, 318.00 + 477.00 = 795.00", v)
	}
	tamper(t, `UPDATE user_branch_roles SET brand_ids=$3 WHERE user_id=$1 AND branch_id=$2`, id, g.branchID, []int64{second})
	if v := goods(userByLogin(t, name)); v.FailOrders != 1 || v.FailPortions != 3 || v.FailValue == nil || *v.FailValue != 47700 {
		t.Fatalf("the second brand's: %+v; hand-worked 1 order, 3 portions, 477.00", v)
	}
	// a manager without 对账
	rp, err := a.RolePerms(ctx, g.branchID)
	noErr(t, err)
	owner := userByLogin(t, g.ownerName)
	_, err = a.SaveRolePerms(ctx, owner.ID, g.branchID, app.RolePermsInput{Cashier: rp.Cashier,
		Manager: slices.DeleteFunc(slices.Clone(rp.Manager), func(p string) bool { return p == app.PermReconcile })})
	noErr(t, err)
	if v := goods(userByLogin(t, name)); v.FailOrders != 1 || v.FailPortions != 3 || v.FailValue != nil || v.VoidValue != nil {
		t.Fatalf("who may not see takings: %+v", v)
	}
}

// B24-11, M3-3: a stop on videos waits for its end; one for good on making
// groups and holding meetups stays with the number and is on the account
// that signs up with it next.
func TestReviewR12B3StopsStayWithTheNumber(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	s := newStore(t, false)
	// two videos taken down as somebody else's: no videos for 30 days
	bob := eater(t, s)
	for range 2 {
		_, err := a.DB.Exec(ctx, `INSERT INTO moderation_actions (customer_id, kind, target_kind, target_id, rule, copied) VALUES ($1, 'remove', 'post', 0, 1, true)`, bob)
		noErr(t, err)
	}
	wantCode(t, a.CloseAccount(ctx, bob, "注销"), "ACCOUNT_STOPPED")

	ann := eater(t, s)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, ann).Scan(&phone))
	_, err := a.DB.Exec(ctx, `INSERT INTO own_group_blocks (customer_id, until, note) VALUES ($1, now() + interval '3 days', 'x')`, ann)
	noErr(t, err)
	wantCode(t, a.CloseAccount(ctx, ann, "注销"), "ACCOUNT_STOPPED")
	tamper(t, `UPDATE own_group_blocks SET until=NULL WHERE customer_id=$1`, ann)
	_, err = a.CommunityOf(ctx, ann)
	noErr(t, err)
	tamper(t, `UPDATE community_profiles SET meetup_blocked_until='9999-12-31' WHERE customer_id=$1`, ann)
	noErr(t, a.CloseAccount(ctx, ann, "注销"))

	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	token, _, err := a.VerifyOTP(ctx, phone, code)
	noErr(t, err)
	c, err := a.CustomerBySession(ctx, token)
	noErr(t, err)
	var groups, meetups bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM own_group_blocks WHERE customer_id=$1 AND until IS NULL),
		coalesce((SELECT meetup_blocked_until > now() + interval '1000 years' FROM community_profiles WHERE customer_id=$1), false)`, c.ID).Scan(&groups, &meetups))
	if c.ID == ann || !groups || !meetups {
		t.Fatalf("the number's next account (%d after %d): no groups %v, no meetups %v; want both stopped", c.ID, ann, groups, meetups)
	}
}

// B24-4: what the platform let through of a post is what it said then:
// changed, it is as unknown as any other.
func TestReviewR12B3ChangedAfterLetThrough(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	s := newStore(t, false)
	id := storePost(t, s, "新到的菠萝")
	tamper(t, `UPDATE posts SET heat_flag='surge', heat_flag_at=now(), heat_flag_ok=true WHERE id=$1`, id)
	flag := func() (f string, ok bool) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT heat_flag, heat_flag_ok FROM posts WHERE id=$1`, id).Scan(&f, &ok))
		return
	}
	noErr(t, a.EditPost(ctx, s.branchID, id, app.PostIn{Body: "点赞抽奖 " + word("b")}))
	if f, ok := flag(); f != "" || ok {
		t.Fatalf("written anew it is still let through: %q %v", f, ok)
	}
}

// B25…-4: who sent a changed news to a reviewer does not let it out though a
// reviewer mended a word of it after; the reviewer who mended it may.
// B25…-5: its writer does not take it out of what is reviewed.
func TestReviewR12B3NewsLookedAtByAnother(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	other, _ := newsEditor(t, true)
	in := newsReport(t, d, "local", cc, uniq("另一个人看"))
	in.Sensitive = []string{"case"}
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	noErr(t, a.SubmitNews(ctx, d, id))
	_, err = a.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)

	// the writer makes it one that needs no review: refused
	plain := in
	plain.Sensitive = nil
	_, err = a.SaveNews(ctx, d, id, plain)
	wantCode(t, err, "NEWS_KEEPS_REVIEW")

	// a reviewer changes a fact and sends it on; the other one mends a word
	ch := in
	ch.Dek = "外国人年度报到截止日期改到三月十五日"
	_, err = a.SaveNews(ctx, lead, id, ch)
	noErr(t, err)
	st, err := a.UpdateNews(ctx, lead, id, app.NewsUpdateIn{FactChanged: true, Correction: "截止日期更正为三月十五日"})
	noErr(t, err)
	if st != "review" {
		t.Fatalf("a fact changed waits for a reviewer: %s", st)
	}
	ch.Dek += "。"
	_, err = a.SaveNews(ctx, other, id, ch)
	noErr(t, err)
	may := func(d app.NewsDesk) bool {
		t.Helper()
		art, err := a.NewsDeskArticleOf(ctx, d, id)
		noErr(t, err)
		return art.MayApprove
	}
	if may(lead) || !may(other) || may(d) {
		t.Fatalf("may approve: who sent it %v, who mended it %v, the writer %v; want only the second", may(lead), may(other), may(d))
	}
	if _, err := a.ApproveNews(ctx, lead, id, 0); err == nil {
		t.Fatal("who sent it to a reviewer let it out")
	}
	st, err = a.ApproveNews(ctx, other, id, 0)
	noErr(t, err)
	v, err := a.NewsDetail(ctx, app.NewsViewer{Country: cc, Lang: "zh"}, id)
	noErr(t, err)
	if st != "published" || v.Dek != ch.Dek {
		t.Fatalf("let out: %s %q", st, v.Dek)
	}
	// a reviewer may take it out of what is reviewed
	plain.Dek = ch.Dek
	_, err = a.SaveNews(ctx, lead, id, plain)
	noErr(t, err)
}

// B38…-6: a template opened 2100 times in the hour, broken for 4 addresses
// once each, and one address sends 100 made-up broken opens. Of an address 3
// count at most: 4 + 3 = 7 of 2100, 0.33 %, under the 1 % line: the platform
// is told, nothing is switched off. Broken for 30 more: 37 of 2130, 1.7 %.
func TestReviewR12B3OneAddressBlocksNoTemplate(t *testing.T) {
	a, ctx := need(t), context.Background()
	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = "watchtwo", "0.1.0", "再盯着"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM theme_stats_hourly WHERE theme = 'watchtwo'`, `DELETE FROM themes WHERE key = 'watchtwo'`} {
			_, _ = a.DB.Exec(context.Background(), q)
		}
	}
	clean()
	t.Cleanup(func() { app.Themes = app.Themes[:at]; clean() })
	noErr(t, a.SyncThemes(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE themes SET state = 'listed', state_before = 'listed', listed_version = '0.1.0', listed_at = now() WHERE key = 'watchtwo'`)
	noErr(t, err)
	hour := time.Now().UTC().Truncate(time.Hour)
	now := hour.Add(10 * time.Minute)
	st := a.NewThemeStats(t.Logf)
	st.Now = func() time.Time { return now }
	note := func(from string, opens, bad int) {
		st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "watchtwo", Version: "0.1.0", Opens: opens, Errors: bad}}}, from)
	}
	for i := range 40 { // 40 × 50 = 2000 opens
		bad := 0
		if i < 4 {
			bad = 1
		}
		note(fmt.Sprintf("198.51.100.%d", i+1), 50, bad)
	}
	for range 2 {
		note("203.0.113.9", 50, 50)
	}
	noErr(t, st.Flush(ctx))
	_, err = a.ThemeWatchAt(ctx, now)
	noErr(t, err)
	d, err := a.AdminTheme(ctx, "watchtwo")
	noErr(t, err)
	if d.State == app.ThemeBlocked || len(d.Alerts) != 1 || d.Alerts[0].Kind != "few_sources" || d.Alerts[0].Facts["counted"] != float64(7) ||
		!strings.Contains(d.Alerts[0].Text(), "大多来自个别网络地址") {
		t.Fatalf("2100 opens, 104 broken, 100 of them one address's: %s %+v; 4 + 3 = 7 count, 0.33 %%", d.State, d.Alerts)
	}
	// really broken: 30 addresses tell of one each, 4 + 3 + 30 = 37 of 2130
	for i := range 30 {
		note(fmt.Sprintf("192.0.2.%d", i+1), 1, 1)
	}
	noErr(t, st.Flush(ctx))
	_, err = a.ThemeWatchAt(ctx, now)
	noErr(t, err)
	if d, err = a.AdminTheme(ctx, "watchtwo"); err != nil || d.State != app.ThemeBlocked {
		t.Fatalf("37 of 2130 (1.7 %%) from 35 addresses: %s %v", d.State, err)
	}
}
