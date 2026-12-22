package app_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c (R11), batch 3: permissions and privacy. Each test is the
// case its finding gives, failing before the fix.

func errCode(err error) string {
	var ae *app.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	if err == nil {
		return ""
	}
	return "fault: " + err.Error()
}

// wrongCodes are n different six-digit codes, none of them code.
func wrongCodes(code string, n int) []string {
	var out []string
	for i := 0; len(out) < n; i++ {
		c := fmt.Sprintf("%06d", 100000+i*7919)
		if c != code {
			out = append(out, c)
		}
	}
	return out
}

// atOnce runs f n times at once and gives what each answered.
func atOnce(n int, f func(i int) error) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f(i)
		}()
	}
	wg.Wait()
	return errs
}

// B02+B03+B04-2: the customer's balance pay code locks after five wrong
// tries, however they are sent. 24 different wrong codes at once on 24
// orders: five are compared, the rest find the codes locked, and none hangs
// (each wrote its wrong try on a second connection while holding one).
//
//	the customer holds 200.00 + 40.00 before and after
func TestReviewR11B3PayCodeGuessedTogether(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	a := testApp
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	order := func(v *app.CreditVerify) error {
		_, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
			Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}}, Credit: v})
		return err
	}
	noErr(t, order(nil)) // the member is there before the guesses
	pc, err := a.MyPayCode(ctx, cust, s.branchID)
	noErr(t, err)

	const n = 24
	codes := wrongCodes(pc.Code, n)
	compared, locked := 0, 0
	for i, err := range atOnce(n, func(i int) error { return order(&app.CreditVerify{PayCode: codes[i]}) }) {
		switch errCode(err) {
		case "OTP_INVALID":
			compared++
		case "PAY_CODE_LOCKED":
			locked++
		default:
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if compared != 5 || locked != n-5 {
		t.Fatalf("%d guesses were compared and %d found the codes locked; five may be compared", compared, locked)
	}
	var tries int
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(sum(attempts), 0) FROM wallet_pay_codes WHERE customer_id=$1`, cust).Scan(&tries))
	if tries != 5 {
		t.Fatalf("%d wrong tries counted, want 5", tries)
	}
	wantCode(t, order(&app.CreditVerify{PayCode: pc.Code}), "PAY_CODE_LOCKED")
	holdsStored(t, "after the guesses", cust, s.branchID, 20000, 4000)
	walletClean(t)
}

// B02+B03+B04-4: a texted code is void after five wrong tries, however they
// are sent: the code the desk sends before the order is placed, and the one
// of an order.
//
//	the customer holds 200.00 + 40.00 before and after
func TestReviewR11B3TextedCodeGuessedTogether(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	a := testApp
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	in := app.StaffOrderInput{ServiceType: "pickup", Accept: true, Member: app.MemberInput{Phone: phone, Source: "wechat"},
		Items: []app.StaffLine{{ItemID: rice, Qty: 1}}}
	first, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	tries := func(id int64) (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT attempts FROM wallet_verifications WHERE id=$1`, id).Scan(&n))
		return
	}
	const n = 24

	// the desk's code, the order not placed yet
	sent, err := a.RequestDeskCreditCode(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	codes := wrongCodes(sent.DevCode, n)
	place := func(code string) error {
		with := in
		with.Credit = &app.CreditVerify{ID: sent.ID, Code: code}
		_, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), with)
		return err
	}
	for i, err := range atOnce(n, func(i int) error { return place(codes[i]) }) {
		if errCode(err) != "OTP_INVALID" {
			t.Fatalf("guess %d of the desk's code: %v", i, err)
		}
	}
	if got := tries(sent.ID); got != 5 {
		t.Fatalf("the desk's code: %d wrong tries were compared, five may be", got)
	}
	wantCode(t, place(sent.DevCode), "OTP_INVALID") // void: the right one pays nothing

	// the code of an order (a minute after the desk's: one code a minute)
	o := first.Order
	tamper(t, `UPDATE wallet_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone)
	sp, err := a.RequestCreditCode(ctx, o.ID, phone, "spend", s.staff)
	noErr(t, err)
	codes = wrongCodes(sp.DevCode, n)
	spend := func(code string) error {
		_, err := a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: code}, uniq("k"), s.staff)
		return err
	}
	for i, err := range atOnce(n, func(i int) error { return spend(codes[i]) }) {
		if errCode(err) != "OTP_INVALID" {
			t.Fatalf("guess %d of the order's code: %v", i, err)
		}
	}
	if got := tries(sp.ID); got != 5 {
		t.Fatalf("the order's code: %d wrong tries were compared, five may be", got)
	}
	wantCode(t, spend(sp.DevCode), "OTP_INVALID")
	if journals(t, o.ID) != 0 {
		t.Fatal("a guess took something")
	}
	checked(t, "after the guesses", o.ID)
	holdsStored(t, "after the guesses", cust, s.branchID, 20000, 4000)
	walletClean(t)
}

// B02+B03+B04-9: 常写的 offers what staff wrote, never a customer's own
// words: the rounds a customer adds to an order the desk took are theirs.
func TestReviewR11B3UsualNotesNotTheCustomersAddOns(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	for i := range 2 {
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
			Member:      app.MemberInput{Phone: fmt.Sprintf("+63917000%04d", 4100+i), Source: "wechat", AddressLine: "1 Test St"},
			ServiceType: "delivery", ZoneID: &s.zoneID,
			Items: []app.StaffLine{{ItemID: s.tea, Qty: 1, Note: "少冰"}}})
		noErr(t, err)
		// the customer adds a round with words of their own
		_, err = a.CustomerAddon(ctx, out.AccessToken, uniq("k"), app.AddonInput{
			Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 1, Note: "到了找阿强"}}})
		noErr(t, err)
		// the staff add one with theirs
		_, err = a.StaffAddon(ctx, out.Order.ID, uniq("k"), app.StaffAddonInput{
			Items: []app.StaffLine{{ItemID: s.tea, Qty: 1, Note: "去冰"}}}, s.staff)
		noErr(t, err)
	}
	u, err := a.UsualNotes(ctx, s.branchID)
	noErr(t, err)
	got := map[string]int{}
	for _, n := range u[s.tea] {
		got[n.Text] = n.N
	}
	if len(got) != 2 || got["少冰"] != 2 || got["去冰"] != 2 {
		t.Fatalf("the tea's usual notes: %v; the customer's 到了找阿强 is not the staff's", u[s.tea])
	}
}

// B38-4: a group takes 3 of the store's posts and one reminder on the day
// they go out, whenever they were written; a waiting post moved to a full
// day is refused; the reminder is asked again as it is sent.
func TestReviewR11B3GroupPostsByTheDayTheyGoOut(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.OffersDay = 1 })
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	g, _, _ := newGroup(t, s, owner, app.GroupIn{})
	var zone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&zone))
	loc, err := time.LoadLocation(zone)
	noErr(t, err)
	now := time.Now().In(loc)
	noon := time.Date(now.Year(), now.Month(), now.Day()+3, 12, 0, 0, 0, loc)
	at := func(d time.Duration) *time.Time { x := noon.Add(d); return &x }
	told := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='post'`, g).Scan(&n))
		return
	}

	// three for that noon, written on other days
	var ids []int64
	for i := range 3 {
		id, err := groupPost(t, s, "预告 "+word("n"), app.PostIn{PublishAt: at(time.Duration(i) * time.Hour)}, g)
		noErr(t, err)
		ids = append(ids, id)
		tamper(t, `UPDATE post_groups SET created_at = created_at - make_interval(days => $2) WHERE post_id=$1`, id, i+1)
	}
	_, err = groupPost(t, s, "第四条 "+word("n"), app.PostIn{PublishAt: at(3 * time.Hour)}, g)
	wantCode(t, err, "GROUP_POSTS_DAY")
	// the day after has room, and one of its posts cannot be moved to the full day
	next, err := groupPost(t, s, "后天的 "+word("n"), app.PostIn{PublishAt: at(24 * time.Hour)}, g)
	noErr(t, err)
	err = a.EditPost(ctx, s.branchID, next, app.PostIn{Body: "后天的，改到前一天", Audience: "groups", PublishAt: at(4 * time.Hour)})
	wantCode(t, err, "GROUP_POSTS_DAY")
	var still time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT publish_at FROM posts WHERE id=$1`, next).Scan(&still))
	if !still.Equal(noon.Add(24 * time.Hour)) {
		t.Fatalf("the refused move was kept: %v", still)
	}
	// one of the three holds that day's reminder
	var pings int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM post_groups WHERE group_id=$1 AND ping AND post_id = ANY($2)`, g, ids).Scan(&pings))
	if pings != 1 {
		t.Fatalf("%d of the three hold the day's reminder, want 1", pings)
	}

	// their time comes; were each promised a reminder (as posts written
	// before this fix were), the group is still told once
	tamper(t, `UPDATE post_groups SET ping = true WHERE post_id = ANY($1)`, ids)
	tamper(t, `UPDATE posts SET publish_at = now() WHERE id = ANY($1)`, ids)
	_, err = a.PublishDuePosts(ctx)
	noErr(t, err)
	var out int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM posts WHERE id = ANY($1) AND status='published'`, ids).Scan(&out))
	if out != 3 || told() != 1 {
		t.Fatalf("%d of the three went out, the group was told %d times; want 3 and 1", out, told())
	}
	// and today is full with them
	_, err = groupPost(t, s, "今天第四条 "+word("n"), app.PostIn{}, g)
	wantCode(t, err, "GROUP_POSTS_DAY")
}

// B34+B35-4: a key or an address for every store whose setter owns no store
// any more reaches none. Every owner sees it then, marked, and may take it
// away (and nothing else): it was nobody's to see, and held one of the
// merchant's 20 keys and 10 addresses.
func TestReviewR11B3StrandedKeyIsAnyOwnersToRevoke(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	mid, _ := merchantOf(t, s.branchID)
	boss := ownerUser(t, s.ownerName)
	boss.TwoStep = true
	cName, c := ownerAt(t, s.branchID)
	k, _, err := a.CreateOpenKey(ctx, c, s.branchID, app.OpenKeyInput{Name: uniq("全部"), AllBranches: true,
		Perms: []string{"order.view"}, Password: "password1"})
	noErr(t, err)
	var wid int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO webhook_endpoints (merchant_id, url, secret, secret_last4, types, all_branches, created_by)
		VALUES ($1, 'https://example.com/h', '\x00', 'abcd', '{order.created}', true, $2) RETURNING id`, mid, c.ID).Scan(&wid))
	keyOf := func(u *app.User) *app.OpenKey {
		t.Helper()
		l, err := a.OpenKeys(ctx, u, s.branchID)
		noErr(t, err)
		for _, x := range l {
			if x.ID == k.ID {
				return x
			}
		}
		return nil
	}
	hookOf := func(u *app.User) *app.WebhookEndpoint {
		t.Helper()
		l, err := a.Webhooks(ctx, u, s.branchID)
		noErr(t, err)
		for _, x := range l {
			if x.ID == wid {
				return x
			}
		}
		return nil
	}
	// while C owns the store it is C's and the boss's as before, not marked
	if x := keyOf(boss); x == nil || x.Stranded {
		t.Fatalf("the boss's list while C owns the store: %+v", x)
	}
	if x := hookOf(boss); x == nil || x.Stranded {
		t.Fatalf("the boss's addresses while C owns the store: %+v", x)
	}

	// the boss makes C a manager: the key and the address reach no store
	tamper(t, `UPDATE user_branch_roles SET role='manager' WHERE user_id=$1`, c.ID)
	c = userByLogin(t, cName)
	x := keyOf(boss)
	if x == nil || !x.Stranded || x.CanManage || len(x.Reach) != 0 {
		t.Fatalf("the boss's list after: %+v; the key that reaches no store is shown, marked", x)
	}
	w := hookOf(boss)
	if w == nil || !w.Stranded || w.CanEdit {
		t.Fatalf("the boss's addresses after: %+v", w)
	}
	// it is only to take away: no new value, no change; the manager nothing
	_, _, err = a.RotateOpenKey(ctx, boss, s.branchID, k.ID, "password1")
	wantCode(t, err, "OWNER_ONLY")
	_, err = a.UpdateOpenKey(ctx, boss, s.branchID, k.ID, app.OpenKeyInput{Name: "改名", AllBranches: true,
		Perms: []string{"order.view"}, Password: "password1"})
	wantCode(t, err, "OWNER_ONLY")
	wantCode(t, a.RevokeOpenKey(ctx, c, s.branchID, k.ID, "不用了", "password1"), "OWNER_ONLY")
	noErr(t, a.RevokeOpenKey(ctx, boss, s.branchID, k.ID, "设它的人不是店主了", "password1"))
	noErr(t, a.DeleteWebhook(ctx, app.WebhookActor{User: boss, BranchID: s.branchID}, wid, "password1"))
	var keys, hooks int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM api_keys WHERE merchant_id=$1 AND revoked_at IS NULL),
		(SELECT count(*) FROM webhook_endpoints WHERE merchant_id=$1 AND deleted_at IS NULL)`, mid).Scan(&keys, &hooks))
	if keys != 0 || hooks != 0 {
		t.Fatalf("%d keys and %d addresses still hold a place", keys, hooks)
	}
}

// B12b…B16-6: a store's rota shows the leave of its own people approved at
// another of the merchant's stores, not the leave of people who only work
// there.
func TestReviewR11B3LeaveOfTheOtherStoresPeople(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.s.branchID).Scan(&mid))
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "二店", Slug: uniq("b")})
	noErr(t, err)
	tamper(t, `UPDATE branches SET country_code='PH', timezone='Asia/Manila' WHERE id=$1`, b2)
	// 小林 works at both stores, 阿成 at the first only
	tamper(t, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'staff')`, f.linID, b2)
	owner := userByLogin(t, f.s.ownerName)
	sat := f.wd(f.monday(3), 5)
	personal := f.typeID(t, "personal")
	for _, u := range []*app.User{f.lin, f.cheng} {
		r, err := a.NewRequest(ctx, u, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
			Leave: &app.LeaveAsk{TypeID: personal, Unit: "day", From: sat, To: sat}}, now)
		noErr(t, err)
		_, err = a.DecideRequest(ctx, owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
	}
	who := func(l []app.RotaLeave) string {
		out := ""
		for _, x := range l {
			out += x.Who + " "
		}
		return out
	}
	first, err := a.RotaWeekOf(ctx, owner, f.s.branchID, sat, "zh", now)
	noErr(t, err)
	if len(first.Leaves) != 2 {
		t.Fatalf("the first store's week: %s; both asked there", who(first.Leaves))
	}
	w, err := a.RotaWeekOf(ctx, owner, b2, sat, "zh", now)
	noErr(t, err)
	if len(w.Leaves) != 1 || w.Leaves[0].Who != lin {
		t.Fatalf("the second store's week: %s; want only %s, who works there (%s does not)", who(w.Leaves), lin, cheng)
	}
	my, err := a.MyRotaOf(ctx, userByLogin(t, f.lin.Username), b2, sat, "zh", now)
	noErr(t, err)
	if len(my.Leaves) != 1 || my.Leaves[0].Who != lin {
		t.Fatalf("the second store's rota as its staff read it: %s", who(my.Leaves))
	}
}

// B22b…B27-10 (brian chose, 2026-12-22): a customer the platform stopped
// for ever may close the account; the stop stays with the number and is on
// the account that signs up with it next. A stop with an end still waits.
func TestReviewR11B3StoppedForEverClosesAndTheStopStays(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	s := newStore(t, false)
	admin := adminActor(t)
	forEver := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	kept := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM phone_stops`).Scan(&n))
		return
	}
	before := kept()

	ann := eater(t, s)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, ann).Scan(&phone))
	noErr(t, a.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: -1, Rule: 2}))
	tamper(t, `UPDATE customers SET hire_off_until=$2 WHERE id=$1`, ann, forEver)
	// for ever muted, and off the jobs for three more days: waits for the days
	bob := eater(t, s)
	noErr(t, a.MuteCustomer(ctx, admin, bob, app.MuteIn{Days: -1, Rule: 2}))
	tamper(t, `UPDATE customers SET hire_off_until = now() + interval '3 days' WHERE id=$1`, bob)
	wantCode(t, a.CloseAccount(ctx, bob, "注销"), "ACCOUNT_STOPPED")

	noErr(t, a.CloseAccount(ctx, ann, "注销"))
	if kept() != before+1 {
		t.Fatalf("%d stops kept by number, want one more than %d", kept(), before)
	}
	// only a keyed hash of the number is kept
	var plain int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM phone_stops WHERE encode(phone_hash, 'escape') LIKE '%' || $1 || '%'`,
		phone[1:]).Scan(&plain))
	if plain != 0 {
		t.Fatal("the number itself is kept")
	}

	// the number signs up again: a new account, stopped as the old one was
	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	token, _, err := a.VerifyOTP(ctx, phone, code)
	noErr(t, err)
	c, err := a.CustomerBySession(ctx, token)
	noErr(t, err)
	if c.ID == ann {
		t.Fatal("the closed account came back")
	}
	var muted, hire *time.Time
	var rule int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT muted_until FROM community_profiles WHERE customer_id=$1),
		(SELECT hire_off_until FROM customers WHERE id=$1),
		coalesce((SELECT rule FROM moderation_actions WHERE customer_id=$1 AND kind='mute' AND days=-1 ORDER BY id DESC LIMIT 1), 0)`,
		c.ID).Scan(&muted, &hire, &rule))
	if muted == nil || !muted.Equal(forEver) || hire == nil || !hire.Equal(forEver) || rule != 2 {
		t.Fatalf("the new account: muted until %v, off the jobs until %v, the mute on record for rule %d; want for ever, rule 2", muted, hire, rule)
	}
	if kept() != before {
		t.Fatalf("the stop was moved to the account: %d still kept by number, want %d", kept(), before)
	}
	// and may close again, the stop kept again
	noErr(t, a.CloseAccount(ctx, c.ID, "注销"))
	if kept() != before+1 {
		t.Fatalf("closed again: %d kept, want %d", kept(), before+1)
	}
}

// B09+B10+B11+B12a-14: a login code the SMS gateway refused is still one
// its address asked for that day, and a number is tried ten times a day at
// most; such a code is not the number's (no minute to wait).
func TestReviewR11B3UnsentCodesCount(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	old, echo := a.SMS, a.OTPDevEcho
	const never = 1 << 30
	down := &fakeSMS{fail: never}
	a.SMS, a.OTPDevEcho = down, false
	t.Cleanup(func() { a.SMS, a.OTPDevEcho = old, echo })
	tried := func() int { return never - down.fail }

	ip := fmt.Sprintf("198.51.%d.%d", time.Now().UnixNano()%250, time.Now().UnixNano()/250%250)
	for i := 0; i < app.OTPDailyPerIP; i++ {
		_, err := a.RequestOTP(ctx, fmt.Sprintf("+6395%08d", (time.Now().UnixNano()+int64(i))%1e8), ip)
		wantCode(t, err, "SMS_FAILED")
	}
	_, err := a.RequestOTP(ctx, freshPhone(), ip)
	wantCode(t, err, "OTP_DAILY_LIMIT")
	if tried() != app.OTPDailyPerIP {
		t.Fatalf("the gateway was asked %d times from one address, the day's most is %d", tried(), app.OTPDailyPerIP)
	}

	// one number the gateway refuses: asked again at once, ten times a day
	phone := freshPhone()
	for i := 0; i < app.OTPDailyPerPhone; i++ {
		_, err := a.RequestOTP(ctx, phone, "")
		wantCode(t, err, "SMS_FAILED")
	}
	_, err = a.RequestOTP(ctx, phone, "")
	wantCode(t, err, "OTP_DAILY_LIMIT")
	if tried() != app.OTPDailyPerIP+app.OTPDailyPerPhone {
		t.Fatalf("the gateway was asked %d times in all", tried())
	}
	// none of them is a code sent today
	var sent int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM phone_verifications WHERE phone=$1 AND NOT unsent`, phone).Scan(&sent))
	if sent != 0 {
		t.Fatalf("%d codes counted as sent to the number", sent)
	}
}

// B37-1: the store tells a breakdown for its own rider. A store the rider
// does not ride for is told nothing (it was given the other store's
// breakdown: where the rider is, the customers' addresses, the tickets'
// digits); a store the rider rides for too, that another store arranges it.
func TestReviewR11B3TroubleOfAnotherStore(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	ask := app.TroubleInput{Kind: "vehicle", PlaceNote: "x"}

	other := newStore(t, false) // another merchant's
	_, err := a.StaffTrouble(ctx, other.branchID, f.rider1, uniq("k"), ask, other.staff)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.StaffTrouble(ctx, other.branchID, f.rider1, "", ask, other.staff)
	wantCode(t, err, "NOT_FOUND")

	// the merchant's second store, where Jun rides too
	mid, _ := merchantOf(t, g.branchID)
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "二店", Slug: uniq("b")})
	noErr(t, err)
	tamper(t, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'staff')`, f.rider1, b2)
	tamper(t, `INSERT INTO staff_posts (user_id, branch_id, kind) VALUES ($1, $2, 'rider')`, f.rider1, b2)
	_, err = a.StaffTrouble(ctx, b2, f.rider1, uniq("k"), ask, g.staff)
	wantCode(t, err, "TROUBLE_ELSEWHERE")

	// the store whose orders they carry is answered as before
	again, err := a.StaffTrouble(ctx, g.branchID, f.rider1, uniq("k"), ask, g.staff)
	noErr(t, err)
	if again.ID != tr.ID {
		t.Fatalf("the rider's own store: breakdown %d, told as %d", again.ID, tr.ID)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM rider_troubles WHERE rider_id=$1`, f.rider1).Scan(&n))
	if n != 1 {
		t.Fatalf("%d breakdowns written, want the one", n)
	}
}

// B37-5: wrong digits sent with a step kept without signal are tries like
// any other: the fifth makes the rider wait a minute, and a wait is not put
// out by trying that way.
func TestReviewR11B3OfflineGuessesWait(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	wrong := notTail(o)
	for range 5 {
		_, err := a.RiderPickupChecked(ctx, o.Delivery.ID, s.rider1, wrong)
		wantCode(t, err, "CHECK_WRONG")
	}
	// waiting now: the right digits too, either way
	_, err := a.RiderPickupChecked(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	wantCode(t, err, "CHECK_WAIT")
	res, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	noErr(t, err)
	if res.OK || !res.Waiting {
		t.Fatalf("typed while waiting: %+v", res)
	}
	var tries int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM handoff_checks WHERE order_id=$1`, o.ID).Scan(&tries))
	if tries != 5 {
		t.Fatalf("%d tries kept, want the five (none while waiting)", tries)
	}

	// a wait made by typing is not put out by a wrong try sent the other way
	o2 := s.packed(t, s.rider2)
	wrong = notTail(o2)
	for range 5 {
		_, err := a.RiderCheck(ctx, s.rider2, wrong)
		noErr(t, err)
	}
	_, err = a.RiderPickupChecked(ctx, o2.Delivery.ID, s.rider2, wrong)
	wantCode(t, err, "CHECK_WAIT")
	res, err = a.RiderCheckTask(ctx, o2.Delivery.ID, s.rider2, tailOf(o2))
	noErr(t, err)
	if res.OK || !res.Waiting {
		t.Fatalf("after a wrong try sent the other way: %+v; still waiting", res)
	}
	// a minute later the bag goes out
	tamper(t, `UPDATE handoff_checks SET created_at = created_at - interval '61 seconds' WHERE actor_type='rider' AND actor_id = ANY($1)`,
		[]int64{s.rider1, s.rider2})
	got, err := a.RiderPickupChecked(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	noErr(t, err)
	if got.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("after the minute: %s", got.FulfillmentStatus)
	}
}

// B38-3: a rider who was replaced has what was sent while the order was
// theirs, and no more: not the voice message the customer sent the next
// rider (they marked it played), not the receipts of that rider's messages
// (when the customer read them), not the reactions to them.
func TestReviewR11B3ReplacedRiderAfterTheSwap(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, customer := riderChatOrder(t, s)
	cu, r1, r2 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{RiderID: s.rider2}
	voice := func() (id int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO rider_messages (order_id, sender, kind, token, sec) VALUES ($1, 'customer', 'voice', $2, 3)
			RETURNING id`, o.ID, uniq("v")).Scan(&id))
		return
	}
	heardBy := func(id int64) (by int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(heard_by, 0) FROM rider_messages WHERE id=$1 AND heard_at IS NOT NULL
			UNION ALL SELECT -1 FROM rider_messages WHERE id=$1 AND heard_at IS NULL`, id).Scan(&by))
		return
	}
	_, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "门口等"})
	noErr(t, err)
	before := voice()
	o, err = a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	after := voice()
	mine, err := a.RiderChatSend(ctx, r2, o.ID, app.RiderChatInput{Kind: "text", Text: "我来送"})
	noErr(t, err)
	_, err = a.RiderChatRead(ctx, cu, o.ID, 0)
	noErr(t, err)
	noErr(t, a.RiderChatReact(ctx, cu, o.ID, mine.ID, "👍"))
	unseen := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM msg_reactions WHERE kind='rider' AND msg_id=$1 AND seen_at IS NULL`, mine.ID).Scan(&n))
		return
	}

	// the rider before: nothing of what came after
	noErr(t, a.RiderChatHeard(ctx, r1, o.ID, after))
	if heardBy(after) != -1 {
		t.Fatal("the replaced rider marked the next rider's voice message played")
	}
	_, err = a.RiderReceipt(ctx, r1, o.ID, mine.ID)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderReceipt(ctx, r1, o.ID, after)
	wantCode(t, err, "NOT_FOUND")
	noErr(t, a.RiderReactsSeen(ctx, r1, o.ID, []int64{mine.ID}))
	if unseen() != 1 {
		t.Fatal("the replaced rider cleared the reaction to the next rider's message")
	}
	// what was sent while the order was theirs is still theirs
	noErr(t, a.RiderChatHeard(ctx, r1, o.ID, before))
	if heardBy(before) != s.rider1 {
		t.Fatalf("the voice message sent to the first rider: played by %d", heardBy(before))
	}

	// the rider who has the order now
	noErr(t, a.RiderChatHeard(ctx, r2, o.ID, after))
	if heardBy(after) != s.rider2 {
		t.Fatalf("the voice message sent to the new rider: played by %d", heardBy(after))
	}
	rc, err := a.RiderReceipt(ctx, r2, o.ID, mine.ID)
	noErr(t, err)
	if !rc.Mine || !rc.Read {
		t.Fatalf("the new rider's receipt: %+v", rc)
	}
	noErr(t, a.RiderReactsSeen(ctx, r2, o.ID, []int64{mine.ID}))
	if unseen() != 0 {
		t.Fatal("the new rider saw the reaction: still marked new")
	}
}

// B31+B32-4: 店铺统计 · 概况 adds up the brands a person works on, as the
// takings page does.
//
//	一品湘 (the store's own brand): 小炒肉 58.00, collected and paid
//	好吃党: 辣椒炒肉 52.00, collected and paid
//	the owner: 2 orders, 58.00 + 52.00 = 110.00, 2 of the goods
//	a manager of 好吃党 only: 1 order, 52.00, 1 of the goods
func TestReviewR11B3OverviewOfOnesBrands(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	for i, brand := range []int64{b.main, b.hcd} {
		out, err := a.PlaceStaffOrder(ctx, b.branchID, b.staff, uniq("k"), app.StaffOrderInput{BrandID: brand,
			Member:      app.MemberInput{Phone: fmt.Sprintf("+63945000%04d", 7700+i), Source: "wechat"},
			ServiceType: "pickup", Items: []app.StaffLine{{ItemID: b.pork, Qty: 1}}})
		noErr(t, err)
		o := pickupDone(t, out.Order)
		if want := []int64{5800, 5200}[i]; o.Totals.Total != want || o.PaymentStatus != "paid" {
			t.Fatalf("order %d: %d %s, hand-worked %d paid", i+1, o.Totals.Total, o.PaymentStatus, want)
		}
		checked(t, "collected", o.ID)
	}
	name := uniq("mgr")
	id, err := a.CreateStaff(ctx, b.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "好吃党店长", Role: "manager"})
	noErr(t, err)
	tamper(t, `UPDATE user_branch_roles SET brand_ids=$3 WHERE user_id=$1 AND branch_id=$2`, id, b.branchID, []int64{b.hcd})
	mgr := userByLogin(t, name)
	var today string // the store's day
	noErr(t, a.DB.QueryRow(ctx, `SELECT ((now() AT TIME ZONE timezone)::date)::text FROM branches WHERE id=$1`, b.branchID).Scan(&today))
	look := func(who string, u *app.User, count int, total int64, goods int) {
		t.Helper()
		v, err := a.StoreOverview(ctx, u, b.branchID, "custom", today, today)
		noErr(t, err)
		qty := 0
		for _, it := range v.Items {
			qty += it.Qty
		}
		var got int64 = -1
		if v.Total != nil {
			got = *v.Total
		}
		if v.Count != count || got != total || qty != goods {
			t.Fatalf("%s: %d orders, %d, %d of the goods; hand-worked %d orders, %d, %d", who, v.Count, got, qty, count, total, goods)
		}
	}
	look("the owner", userByLogin(t, b.ownerName), 2, 11000, 2)
	look("the manager of 好吃党", mgr, 1, 5200, 1)
}
