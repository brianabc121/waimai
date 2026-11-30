package app_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Customer groups, second part (docs/CUSTOMER_GROUP_DESIGN.md §9.5, §9.6,
// §10, §11.1, §11.5): the joining gift, group coupons, rushes and polls,
// the offers a day and the night hours, the brake, scheduled messages and
// the numbers. The money of the coupons is checked in groups_money_test.go.

// noQuiet: no night hours, so that a test does not depend on the time it runs.
func noQuiet(r *app.GroupRules) { r.QuietFrom, r.QuietTo = 0, 0 }

// storeHour is the hour of the store's day now.
func storeHour(t *testing.T, branchID int64) int {
	t.Helper()
	var tz string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT timezone FROM branches WHERE id=$1`, branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	return time.Now().In(loc).Hour()
}

func perkCoupon(value int64, total *int) *app.PerkCoupon {
	return &app.PerkCoupon{Kind: "store_free", Value: value, ValidDays: 7, Total: total}
}

func sendPerk(t *testing.T, s *store, u *app.User, in app.GroupPerkIn) *app.GroupPerkOut {
	t.Helper()
	out, err := testApp.SendGroupPerk(context.Background(), s.branchID, u, in)
	noErr(t, err)
	return out
}

// perkMsg is the perk's message on a member's page.
func perkMsg(t *testing.T, customerID, groupID, perkID int64) *app.GroupMsg {
	t.Helper()
	v := groupPage(t, customerID, groupID)
	for i := range v.Messages {
		if m := &v.Messages[i]; m.Kind == "perk" && m.Perk != nil && m.Perk.ID == perkID {
			return m
		}
	}
	t.Fatalf("perk %d is not on the page of group %d", perkID, groupID)
	return nil
}

func blockedWhy(t *testing.T, err error) []string {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "GROUP_PERK_BLOCKED" {
		t.Fatalf("want GROUP_PERK_BLOCKED, got %v", err)
	}
	var out []string
	for _, c := range ae.Details.(map[string]any)["checks"].([]app.PerkCheck) {
		out = append(out, c.Why)
	}
	return out
}

// The joining gift: once in a lifetime of the brand, as many as set, and
// shown on the code's page before joining (§10.1, Q6).
func TestGroupJoinGift(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)

	g, err := a.GroupGiftOf(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if g.On || g.Kind != "store_free" || g.Value != 1000 || g.ValidDays != 7 || g.Currency != "PHP" {
		t.Fatalf("the gift never set: %+v", g)
	}
	two := 2
	bad := app.GroupGiftIn{On: true, Kind: "store_free", Value: 0, ValidDays: 7}
	wantCode(t, a.SaveGroupGift(ctx, s.branchID, owner, bad), "VALIDATION")
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 500, ValidDays: 7, Total: &two}))

	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	first, _ := customer(t)
	info, err := a.GroupJoinInfoOf(ctx, brand, first)
	noErr(t, err)
	if info.Gift == nil || info.Gift.Value != 500 {
		t.Fatalf("the gift before joining: %+v", info.Gift)
	}
	joined, err := a.JoinGroup(ctx, first, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if joined.Gift == nil || joined.Gift.Value != 500 || joined.Gift.Status != "unused" || joined.Gift.CouponID == 0 {
		t.Fatalf("the gift on joining: %+v", joined.Gift)
	}
	if v := groupPage(t, first, id); v.Gift == nil || v.Gift.CouponID != joined.Gift.CouponID {
		t.Fatalf("the gift with the welcome: %+v", v.Gift)
	}
	// leaving and coming back gives nothing more
	noErr(t, a.LeaveGroup(ctx, first, id))
	info, err = a.GroupJoinInfoOf(ctx, brand, first)
	noErr(t, err)
	if info.Gift != nil {
		t.Fatalf("a second gift offered: %+v", info.Gift)
	}
	again, err := a.JoinGroup(ctx, first, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if again.Gift != nil {
		t.Fatalf("a second gift: %+v", again.Gift)
	}
	var mine int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE customer_id=$1`, first).Scan(&mine))
	if mine != 1 {
		t.Fatalf("%d coupons after coming back", mine)
	}
	// two set: the third gets none, and is not offered one
	second, _ := customer(t)
	if j, err := a.JoinGroup(ctx, second, app.GroupJoinIn{Code: brand}); err != nil || j.Gift == nil {
		t.Fatalf("the second gift: %+v %v", j, err)
	}
	third, _ := customer(t)
	if info, err = a.GroupJoinInfoOf(ctx, brand, third); err != nil || info.Gift != nil {
		t.Fatalf("none left, still offered: %+v %v", info, err)
	}
	if j, err := a.JoinGroup(ctx, third, app.GroupJoinIn{Code: brand}); err != nil || j.Gift != nil {
		t.Fatalf("none left, still given: %+v %v", j, err)
	}
	g, err = a.GroupGiftOf(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if !g.On || g.Given != 2 || g.Used != 0 || *g.Total != 2 {
		t.Fatalf("how the gift went: %+v", g)
	}
	// fewer than given cannot be set; off pauses it and the coupons stay
	one := 1
	wantCode(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 500, ValidDays: 7, Total: &one}),
		"VALIDATION")
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: false}))
	g, err = a.GroupGiftOf(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if g.On || g.Given != 2 {
		t.Fatalf("the gift off: %+v", g)
	}
	var unused int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_coupons c JOIN chat_group_gifts x ON x.coupon_id = c.id
		WHERE x.group_id=$1 AND c.status='unused'`, id).Scan(&unused))
	if unused != 2 {
		t.Fatalf("%d gifts still usable", unused)
	}
	// the log and the audit
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_log WHERE group_id=$1 AND action='gift'`, id).Scan(&logged))
	if logged != 2 {
		t.Fatalf("%d gifts in the log", logged)
	}
}

// A coupon only the groups can claim (§10.2, Q7): members only, once each,
// sent again with the same key it is the same; the store sees how it went.
func TestGroupPerkCoupon(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	member, _ := customer(t)
	joinGroup(t, member, brand)
	outsider, _ := customer(t)

	_, err := a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "rush", GroupIDs: []int64{id}, Coupon: perkCoupon(1000, nil), StartsIn: 5})
	wantCode(t, err, "VALIDATION") // a rush needs a number
	dry := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(1000, nil), DryRun: true})
	if dry.PerkID != 0 || len(dry.Checks) != 1 || !dry.Checks[0].OK || dry.Checks[0].Left != 3 {
		t.Fatalf("dry run: %+v", dry)
	}
	in := app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(1000, nil), Note: "粉丝专享", Key: uniq("k")}
	out := sendPerk(t, s, owner, in)
	if out.PerkID == 0 || !slices.Equal(out.Sent, []int64{id}) || out.Again {
		t.Fatalf("sent: %+v", out)
	}
	if again := sendPerk(t, s, owner, in); !again.Again || again.PerkID != out.PerkID {
		t.Fatalf("the same key again: %+v", again)
	}
	m := perkMsg(t, member, id, out.PerkID)
	if m.Body != "粉丝专享" || m.Offer || m.Perk.State != "ok" || m.Perk.Name != "粉丝群专享券" || m.Perk.Value != 1000 || m.Perk.Claimed ||
		m.Perk.Claims != 0 || m.Perk.Groups != nil {
		t.Fatalf("the member's card: %+v %+v", m, m.Perk)
	}

	_, err = a.ClaimGroupPerk(ctx, outsider, out.PerkID)
	wantCode(t, err, "GROUP_PERK_MEMBERS")
	c, err := a.ClaimGroupPerk(ctx, member, out.PerkID)
	noErr(t, err)
	if c.Value != 1000 || c.Status != "available" || c.Source != "group" {
		t.Fatalf("the coupon: %+v", c)
	}
	_, err = a.ClaimGroupPerk(ctx, member, out.PerkID)
	wantCode(t, err, "COUPON_UNAVAILABLE")
	if m := perkMsg(t, member, id, out.PerkID); !m.Perk.Claimed || m.Perk.MineID != c.ID {
		t.Fatalf("claimed: %+v", m.Perk)
	}
	// the store's page claim does not take group coupons
	_, err = a.ClaimCoupon(ctx, s.slug, *batchOfPerk(t, out.PerkID), outsider)
	if err == nil {
		t.Fatal("a group coupon claimed from the store's page")
	}

	ps, err := a.StoreGroupPerks(ctx, s.branchID, owner, 0, "zh")
	noErr(t, err)
	if len(ps) != 1 || ps[0].Claims != 1 || !slices.Equal(ps[0].Groups, []int64{id}) || ps[0].BatchID == 0 {
		t.Fatalf("the store's list: %+v", ps)
	}
	// the marketing page lists it as a group coupon, and may pause it
	rows, err := a.ListStoreBatches(ctx, s.branchID)
	noErr(t, err)
	if len(rows) != 1 || rows[0].ID != ps[0].BatchID || rows[0].Source != "group" || rows[0].IssuedCount != 1 {
		t.Fatalf("the marketing list: %+v", rows)
	}
	noErr(t, a.SetStoreBatchStatus(ctx, s.branchID, ps[0].BatchID, "paused", s.staff))
	paused, _ := customer(t)
	joinGroup(t, paused, brand)
	_, err = a.ClaimGroupPerk(ctx, paused, out.PerkID)
	wantCode(t, err, "COUPON_UNAVAILABLE")
	noErr(t, a.SetStoreBatchStatus(ctx, s.branchID, ps[0].BatchID, "active", s.staff))
	_, err = a.ClaimGroupPerk(ctx, paused, out.PerkID)
	noErr(t, err)
	_, err = a.SaveStoreBatch(ctx, s.branchID, ps[0].BatchID, app.CouponBatchInput{Name: "x", Kind: "store_free", Value: 100, ValidDays: 7}, s.staff)
	wantCode(t, err, "NOT_FOUND") // set in the groups, not here
	// ended early: no more claims, the coupon claimed stays
	noErr(t, a.EndGroupPerk(ctx, s.branchID, owner, out.PerkID))
	late, _ := customer(t)
	joinGroup(t, late, brand)
	_, err = a.ClaimGroupPerk(ctx, late, out.PerkID)
	wantCode(t, err, "COUPON_UNAVAILABLE")
	if m := perkMsg(t, late, id, out.PerkID); m.Perk.State != "ended" {
		t.Fatalf("ended: %+v", m.Perk)
	}
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM customer_coupons WHERE id=$1`, c.ID).Scan(&st))
	if st != "unused" {
		t.Fatalf("the claimed coupon after the end: %s", st)
	}
	// a member who left cannot claim any more (Q7)
	in2 := app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)}
	out2 := sendPerk(t, s, owner, in2)
	noErr(t, a.LeaveGroup(ctx, late, id))
	_, err = a.ClaimGroupPerk(ctx, late, out2.PerkID)
	wantCode(t, err, "GROUP_PERK_MEMBERS")

	// a tap on it counts once
	noErr(t, a.TapGroupMsg(ctx, member, id, m.Seq))
	noErr(t, a.TapGroupMsg(ctx, member, id, m.Seq))
	noErr(t, a.TapGroupMsg(ctx, outsider, id, m.Seq)) // not a member: nothing
	var taps int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_taps WHERE group_id=$1`, id).Scan(&taps))
	if taps != 1 {
		t.Fatalf("%d taps", taps)
	}
}

func batchOfPerk(t *testing.T, perkID int64) *int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT batch_id FROM group_perks WHERE id=$1`, perkID).Scan(&id))
	return &id
}

// The offers a day and the night hours (§11.1): coupons, rushes and offer
// cards count, words and goods do not; deleting one gives no room back;
// the platform's pause and the brake stop them too.
func TestGroupOffersADay(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.OffersDay = 2 })
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	second := "二群"
	other, _, _ := newGroup(t, s, owner, app.GroupIn{Name: &second})

	staffSay(t, s, owner, id, app.GroupSendIn{Body: "大家好"}) // words are no offer
	first := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})
	promo := s.promo(t, app.PromotionInput{Name: "满100减10", Kind: "amount_off", Threshold: 10000, Value: 1000})
	card := staffSay(t, s, owner, id, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "promo", ID: promo}}})
	if !card.Offer {
		t.Fatalf("a promotion card is an offer: %+v", card)
	}
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	for _, g := range desk.Groups {
		if g.ID == id && (g.Offers.Sent != 2 || g.Offers.Left != 0 || g.Offers.Why != "day_limit" || g.Offers.Until == nil) {
			t.Fatalf("the desk's count: %+v", g.Offers)
		}
	}
	// a third is refused for every group named, and nothing goes
	_, err = a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id, other}, Coupon: perkCoupon(500, nil)})
	if why := blockedWhy(t, err); !slices.Equal(why, []string{"day_limit", ""}) {
		t.Fatalf("why: %v", why)
	}
	_, err = a.GroupStaffSend(ctx, s.branchID, owner, id, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "promo", ID: promo}}})
	wantCode(t, err, "GROUP_NO_OFFERS")
	// goods and a poll still go
	staffSay(t, s, owner, id, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "item", ID: s.tea}}})
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "poll", GroupIDs: []int64{id}, Poll: &app.PerkPoll{Question: "明天吃什么", Hours: 1,
		Options: []app.PollOption{{Text: "面"}, {Text: "饭"}}}})
	// deleting the coupon's message gives no room back
	m := perkMsg(t, mustMember(t, brand, id), id, first.PerkID)
	noErr(t, a.StoreGroupDelete(ctx, s.branchID, owner, id, m.ID))
	_, err = a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})
	if why := blockedWhy(t, err); !slices.Equal(why, []string{"day_limit"}) {
		t.Fatalf("after deleting: %v", why)
	}
	// the store's own number
	five := 5
	noErr(t, a.SetGroupStoreLimits(ctx, admin, s.branchID, app.GroupStoreLimits{OffersDay: &five}))
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})

	// the night: none
	h := storeHour(t, s.branchID)
	groupRules(t, func(r *app.GroupRules) { r.QuietFrom, r.QuietTo = h, (h+2)%24 })
	_, err = a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{other}, Coupon: perkCoupon(500, nil)})
	if why := blockedWhy(t, err); !slices.Equal(why, []string{"quiet"}) {
		t.Fatalf("at night: %v", why)
	}
	groupRules(t, noQuiet)

	// the platform's pause
	noErr(t, a.ActOnGroup(ctx, admin, other, app.AdminGroupAction{Action: "pause", Days: 7, Note: "太多优惠"}))
	_, err = a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{other}, Coupon: perkCoupon(500, nil)})
	if why := blockedWhy(t, err); !slices.Equal(why, []string{"paused"}) {
		t.Fatalf("paused: %v", why)
	}
	noErr(t, a.ActOnGroup(ctx, admin, other, app.AdminGroupAction{Action: "unpause"}))
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{other}, Coupon: perkCoupon(500, nil)})
}

// mustMember is a new member who joins by the code, into the group.
func mustMember(t *testing.T, code string, groupID int64) int64 {
	t.Helper()
	c, _ := customer(t)
	if got := joinGroup(t, c, code); got != groupID {
		t.Fatalf("joined %d, not %d", got, groupID)
	}
	return c
}

// A rush (§10.3): not before it starts; those who asked hear of it a
// minute before and see it red in their list; when all are taken it is gone.
func TestGroupRush(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	asker, _ := customer(t)
	joinGroup(t, asker, brand)
	other, _ := customer(t)
	joinGroup(t, other, brand)

	two := 2
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "rush", GroupIDs: []int64{id}, Coupon: perkCoupon(800, &two), StartsIn: 30})
	m := perkMsg(t, asker, id, out.PerkID)
	if m.Perk.State != "early" || m.Perk.StartsAt == nil || *m.Perk.Left != 2 || m.Perk.Name != "粉丝群限时抢券" {
		t.Fatalf("before the start: %+v", m.Perk)
	}
	_, err := a.ClaimGroupPerk(ctx, asker, out.PerkID)
	wantCode(t, err, "RUSH_NOT_STARTED")
	noErr(t, a.RemindGroupPerk(ctx, asker, out.PerkID, true))
	if m := perkMsg(t, asker, id, out.PerkID); !m.Perk.Reminded {
		t.Fatalf("reminded: %+v", m.Perk)
	}
	// the clock: nothing yet
	_, err = a.RunGroupPerkClock(ctx)
	noErr(t, err)
	var reminded, started *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT reminded_at, started_at FROM group_perks WHERE id=$1`, out.PerkID).Scan(&reminded, &started))
	if reminded != nil || started != nil {
		t.Fatal("the clock ran early")
	}
	// half a minute before: the reminder
	_, err = a.DB.Exec(ctx, `UPDATE coupon_batches SET starts_at = now() + interval '30 seconds' WHERE id=$1`, *batchOfPerk(t, out.PerkID))
	noErr(t, err)
	_, err = a.RunGroupPerkClock(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT reminded_at, started_at FROM group_perks WHERE id=$1`, out.PerkID).Scan(&reminded, &started))
	if reminded == nil || started != nil {
		t.Fatalf("a minute before: %v %v", reminded, started)
	}
	// started: red for the one who asked, not the other
	_, err = a.DB.Exec(ctx, `UPDATE coupon_batches SET starts_at = now() - interval '1 second' WHERE id=$1`, *batchOfPerk(t, out.PerkID))
	noErr(t, err)
	_, err = a.RunGroupPerkClock(ctx)
	noErr(t, err)
	alert := func(c int64) string {
		gs, err := a.MyGroups(ctx, c)
		noErr(t, err)
		for _, g := range gs {
			if g.ID == id {
				return g.Alert
			}
		}
		return "none"
	}
	if alert(asker) != "rush" || alert(other) == "rush" {
		t.Fatalf("the lists: %q %q", alert(asker), alert(other))
	}
	groupPage(t, asker, id) // opening the group clears it
	if alert(asker) == "rush" {
		t.Fatal("still red after opening")
	}
	wantCode(t, a.RemindGroupPerk(ctx, other, out.PerkID, true), "INVALID_STATE")

	_, err = a.ClaimGroupPerk(ctx, asker, out.PerkID)
	noErr(t, err)
	_, err = a.ClaimGroupPerk(ctx, other, out.PerkID)
	noErr(t, err)
	third := mustMember(t, brand, id)
	_, err = a.ClaimGroupPerk(ctx, third, out.PerkID)
	wantCode(t, err, "COUPON_UNAVAILABLE")
	if m := perkMsg(t, third, id, out.PerkID); m.Perk.State != "gone" || *m.Perk.Left != 0 {
		t.Fatalf("all taken: %+v", m.Perk)
	}
	ps, err := a.StoreGroupPerks(ctx, s.branchID, owner, 0, "zh")
	noErr(t, err)
	if len(ps) != 1 || ps[0].Claims != 2 || ps[0].GoneSecs < 1 {
		t.Fatalf("how the rush went: %+v", ps)
	}
}

// Many at once: no more coupons than set, each member one.
func TestGroupRushAtOnce(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.JoinBurst = 10000 })
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	var people []int64
	for range 100 {
		c, _ := customer(t)
		joinGroup(t, c, brand)
		people = append(people, c)
	}
	thirty := 30
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "rush", GroupIDs: []int64{id}, Coupon: perkCoupon(1000, &thirty), StartsIn: 1})
	_, err := a.DB.Exec(ctx, `UPDATE coupon_batches SET starts_at = now() WHERE id=$1`, *batchOfPerk(t, out.PerkID))
	noErr(t, err)
	var wg sync.WaitGroup
	errs := make([]error, len(people)*2)
	for i, c := range people {
		for k := range 2 { // each taps twice
			wg.Add(1)
			go func(n int, c int64) {
				defer wg.Done()
				_, errs[n] = a.ClaimGroupPerk(ctx, c, out.PerkID)
			}(i*2+k, c)
		}
	}
	wg.Wait()
	got := 0
	for _, err := range errs {
		if err == nil {
			got++
		} else if code := codeOf(err); code != "COUPON_UNAVAILABLE" {
			t.Fatalf("a claim: %v", err)
		}
	}
	var issued, coupons, holders int
	var value int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.issued_count, count(c.id), count(DISTINCT c.customer_id), coalesce(sum(c.value), 0)
		FROM coupon_batches b LEFT JOIN customer_coupons c ON c.batch_id = b.id WHERE b.id=$1 GROUP BY b.issued_count`,
		*batchOfPerk(t, out.PerkID)).Scan(&issued, &coupons, &holders, &value))
	if got != 30 || issued != 30 || coupons != 30 || holders != 30 || value != 30*1000 {
		t.Fatalf("claimed %d, issued %d, coupons %d, holders %d, worth %d", got, issued, coupons, holders, value)
	}
	var gone *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT gone_at FROM group_perks WHERE id=$1`, out.PerkID).Scan(&gone))
	if gone == nil {
		t.Fatal("gone_at not set")
	}
}

func codeOf(err error) string {
	var ae *app.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// A poll (§10.4, Q10): one answer (or more), changed once; the results only
// after voting, or at the end; at most a few running in a group.
func TestGroupPoll(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.MaxPolls = 1 })
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	voter, _ := customer(t)
	joinGroup(t, voter, brand)
	quiet, _ := customer(t)
	joinGroup(t, quiet, brand)
	outsider, _ := customer(t)

	poll := func(p app.PerkPoll) error {
		_, err := a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "poll", GroupIDs: []int64{id}, Poll: &p})
		return err
	}
	wantCode(t, poll(app.PerkPoll{Question: "吃什么", Hours: 1, Options: []app.PollOption{{Text: "面"}}}), "VALIDATION")
	wantCode(t, poll(app.PerkPoll{Question: "吃什么", Hours: 1, Options: []app.PollOption{{Text: "面"}, {Text: "面"}}}), "VALIDATION")
	wantCode(t, poll(app.PerkPoll{Question: "吃什么", Hours: 200, Options: []app.PollOption{{Text: "面"}, {Text: "饭"}}}), "VALIDATION")
	wantCode(t, poll(app.PerkPoll{Question: "", Hours: 1, Options: []app.PollOption{{Text: "面"}, {Text: "饭"}}}), "VALIDATION")
	wantCode(t, poll(app.PerkPoll{Question: "吃什么", Hours: 1, Options: []app.PollOption{{ItemID: 999999999}, {Text: "饭"}}}), "VALIDATION")
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "poll", GroupIDs: []int64{id}, Poll: &app.PerkPoll{Question: "下周上新哪个？", Hours: 2,
		Options: []app.PollOption{{ItemID: s.tea}, {Text: "芒果冰"}, {Text: "杨枝甘露"}}}})
	// one running is the most here
	if why := blockedWhy(t, poll(app.PerkPoll{Question: "再问一个", Hours: 1, Options: []app.PollOption{{Text: "好"}, {Text: "不好"}}})); !slices.Equal(why, []string{"polls"}) {
		t.Fatalf("a second poll: %v", why)
	}

	m := perkMsg(t, voter, id, out.PerkID)
	if m.Perk.Question != "下周上新哪个？" || len(m.Perk.Options) != 3 || m.Perk.Options[0].Text == "" || m.Perk.Options[0].ItemID != s.tea ||
		m.Perk.Options[0].Count != nil || m.Perk.Voters != nil || m.Perk.State != "ok" {
		t.Fatalf("before voting: %+v", m.Perk)
	}
	_, err := a.VoteGroupPoll(ctx, outsider, out.PerkID, []int{0}, "zh")
	wantCode(t, err, "GROUP_PERK_MEMBERS")
	_, err = a.VoteGroupPoll(ctx, voter, out.PerkID, []int{0, 1}, "zh")
	wantCode(t, err, "VALIDATION") // one answer
	_, err = a.VoteGroupPoll(ctx, voter, out.PerkID, []int{3}, "zh")
	wantCode(t, err, "VALIDATION")
	v, err := a.VoteGroupPoll(ctx, voter, out.PerkID, []int{1}, "zh")
	noErr(t, err)
	if !slices.Equal(v.Voted, []int{1}) || *v.Options[1].Count != 1 || *v.Voters != 1 || v.ChangesLeft != 1 {
		t.Fatalf("after voting: %+v", v)
	}
	if m := perkMsg(t, quiet, id, out.PerkID); m.Perk.Options[1].Count != nil {
		t.Fatalf("one who did not vote sees the results: %+v", m.Perk)
	}
	v, err = a.VoteGroupPoll(ctx, voter, out.PerkID, []int{2}, "zh")
	noErr(t, err)
	if *v.Options[1].Count != 0 || *v.Options[2].Count != 1 || v.ChangesLeft != 0 {
		t.Fatalf("changed: %+v", v)
	}
	_, err = a.VoteGroupPoll(ctx, voter, out.PerkID, []int{0}, "zh")
	wantCode(t, err, "POLL_CHANGED")
	// the store sees the counts, never who
	ps, err := a.StoreGroupPerks(ctx, s.branchID, owner, 0, "zh")
	noErr(t, err)
	if len(ps) != 1 || *ps[0].Voters != 1 || *ps[0].Options[2].Count != 1 {
		t.Fatalf("the store's view: %+v", ps)
	}
	wantCode(t, a.PostPollResult(ctx, s.branchID, owner, out.PerkID, "zh"), "INVALID_STATE")

	// the clock closes it at its time
	_, err = a.DB.Exec(ctx, `UPDATE group_perks SET ends_at = now() - interval '1 second' WHERE id=$1`, out.PerkID)
	noErr(t, err)
	_, err = a.RunGroupPerkClock(ctx)
	noErr(t, err)
	_, err = a.VoteGroupPoll(ctx, quiet, out.PerkID, []int{0}, "zh")
	wantCode(t, err, "POLL_ENDED")
	if m := perkMsg(t, quiet, id, out.PerkID); m.Perk.State != "ended" || *m.Perk.Options[2].Count != 1 {
		t.Fatalf("ended: everyone sees the results: %+v", m.Perk)
	}
	before := groupPage(t, quiet, id)
	noErr(t, a.PostPollResult(ctx, s.branchID, owner, out.PerkID, "zh"))
	after := groupPage(t, quiet, id)
	last := after.Messages[len(after.Messages)-1]
	if len(after.Messages) != len(before.Messages)+1 || last.Perk == nil || last.Perk.ID != out.PerkID || last.Body != "投票结果" {
		t.Fatalf("the results posted: %+v", last)
	}
	// a poll that ended leaves room for the next
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "poll", GroupIDs: []int64{id}, Poll: &app.PerkPoll{Question: "再问一个", Hours: 1, Multi: true,
		Options: []app.PollOption{{Text: "好"}, {Text: "不好"}}}})
}

// The brake (§11.5): more than a share of a group, and at least a few,
// left or reported it in the last days: no offers for a while. What
// happened before the platform lifted it does not count again.
func TestGroupBrake(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.BrakeMin = 3; r.BrakePct = 20 })
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	var people []int64
	for range 10 {
		c, _ := customer(t)
		joinGroup(t, c, brand)
		people = append(people, c)
	}
	paused := func() string {
		var by string
		noErr(t, a.DB.QueryRow(ctx, `SELECT paused_by FROM chat_groups WHERE id=$1 AND offers_paused_until > now()`, id).Scan(&by))
		return by
	}
	pausedNow := func() bool {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE id=$1 AND offers_paused_until > now()`, id).Scan(&n))
		return n == 1
	}
	// two left: 2 of 10 is not more than 20%, and fewer than 3
	noErr(t, a.LeaveGroup(ctx, people[0], id))
	noErr(t, a.LeaveGroup(ctx, people[1], id))
	_, err := a.GroupBrake(ctx)
	noErr(t, err)
	if pausedNow() {
		t.Fatal("braked at 2 of 10")
	}
	// one reports the group, one of those who left reports it too: 3 of 10
	noErr(t, a.ReportInGroup(ctx, people[2], id, app.GroupReportIn{Reason: "spam"}))
	_, err = a.GroupBrake(ctx)
	noErr(t, err)
	if !pausedNow() || paused() != "auto" {
		t.Fatal("not braked at 3 of 10")
	}
	_, err = a.SendGroupPerk(ctx, s.branchID, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})
	if why := blockedWhy(t, err); !slices.Equal(why, []string{"auto_paused"}) {
		t.Fatalf("braked: %v", why)
	}
	staffSay(t, s, owner, id, app.GroupSendIn{Body: "店员照常说话"})
	var note string
	noErr(t, a.DB.QueryRow(ctx, `SELECT paused_note FROM chat_groups WHERE id=$1`, id).Scan(&note))
	if note == "" {
		t.Fatal("no reason written")
	}
	// the platform lifts it: what came before does not brake it again
	noErr(t, a.ActOnGroup(ctx, admin, id, app.AdminGroupAction{Action: "unpause"}))
	_, err = a.GroupBrake(ctx)
	noErr(t, err)
	if pausedNow() {
		t.Fatal("braked again for the same people")
	}
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})
}

// Scheduled messages (§9.5): once or every week at a time of the store's
// day; offers are checked when set and again when they go; late ones are
// skipped, and the calendar says why.
func TestGroupSchedules(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.OffersDay = 1 })
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	member, _ := customer(t)
	joinGroup(t, member, brand)
	all := []int{1, 2, 3, 4, 5, 6, 7}

	_, err := a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "25:00", Weekdays: all,
		What: app.ScheduleWhat{Kind: "text", Body: "早上好"}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "10:00",
		What: app.ScheduleWhat{Kind: "text", Body: "早上好"}})
	wantCode(t, err, "VALIDATION") // no days
	_, err = a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "10:00", OnceOn: "2020-01-01",
		What: app.ScheduleWhat{Kind: "text", Body: "早上好"}})
	wantCode(t, err, "VALIDATION") // passed

	text, err := a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "10:00", Weekdays: all,
		What: app.ScheduleWhat{Kind: "text", Body: "早上好，今天也有新品"}})
	noErr(t, err)
	// offers: one a day here, so a second offer on the same days is refused when set
	coupon := app.ScheduleWhat{Kind: "perk", Perk: &app.GroupPerkIn{Kind: "coupon", Coupon: perkCoupon(500, nil)}}
	offer, err := a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "11:30", Weekdays: all, What: coupon})
	noErr(t, err)
	_, err = a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "17:30", Weekdays: []int{3}, What: coupon})
	wantCode(t, err, "SCHEDULE_TOO_MANY")
	// and none at night
	groupRules(t, func(r *app.GroupRules) { r.OffersDay = 5 })
	_, err = a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "22:00", Weekdays: all, What: coupon})
	wantCode(t, err, "SCHEDULE_QUIET")
	groupRules(t, func(r *app.GroupRules) { noQuiet(r); r.OffersDay = 1 })

	list, err := a.GroupSchedules(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if len(list) != 2 || list[0].ID != text || list[0].Offer || !list[1].Offer || list[0].NextAt == nil || list[0].By == "" {
		t.Fatalf("the calendar: %+v", list)
	}

	// its time came: sent, and moved to tomorrow
	due := func(id int64, ago string) {
		_, err := a.DB.Exec(ctx, `UPDATE group_schedules SET next_at = now() - $2::interval WHERE id=$1`, id, ago)
		noErr(t, err)
	}
	due(text, "1 second")
	n, err := a.RunGroupSchedules(ctx)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("sent %d", n)
	}
	if n, err = a.RunGroupSchedules(ctx); err != nil || n != 0 {
		t.Fatalf("sent again: %d %v", n, err)
	}
	v := groupPage(t, member, id)
	if last := v.Messages[len(v.Messages)-1]; last.Body != "早上好，今天也有新品" || last.Who.Kind != "staff" {
		t.Fatalf("the message: %+v", last)
	}
	list, err = a.GroupSchedules(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if list[0].LastResult != "sent" || list[0].Status != "active" || list[0].NextAt == nil || !list[0].NextAt.After(time.Now()) {
		t.Fatalf("after sending: %+v", list[0])
	}

	// the coupon: today's offer is used up by hand first, so it is skipped and says why
	sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})
	due(offer, "1 second")
	_, err = a.RunGroupSchedules(ctx)
	noErr(t, err)
	list, err = a.GroupSchedules(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if list[1].LastResult != "skipped" || len(list[1].LastSkips) != 1 || list[1].LastSkips[0].Why != "day_limit" {
		t.Fatalf("skipped: %+v", list[1])
	}
	// room again: it goes as a perk of the schedule
	five := 5
	noErr(t, a.SetGroupStoreLimits(ctx, adminActor(t), s.branchID, app.GroupStoreLimits{OffersDay: &five}))
	due(offer, "1 second")
	_, err = a.RunGroupSchedules(ctx)
	noErr(t, err)
	var perks int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM group_perks WHERE schedule_id=$1`, offer).Scan(&perks))
	if perks != 1 {
		t.Fatalf("%d perks of the schedule", perks)
	}
	// late (the worker was down): skipped, not sent late
	due(text, "2 hours")
	_, err = a.RunGroupSchedules(ctx)
	noErr(t, err)
	list, err = a.GroupSchedules(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if list[0].LastResult != "skipped" || list[0].LastSkips[0].Why != "late" {
		t.Fatalf("late: %+v", list[0])
	}
	// once: done after it went
	tomorrow := time.Now().Add(48 * time.Hour).Format("2006-01-02")
	once, err := a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "12:00", OnceOn: tomorrow,
		What: app.ScheduleWhat{Kind: "text", Body: "明天见"}})
	noErr(t, err)
	due(once, "1 second")
	_, err = a.RunGroupSchedules(ctx)
	noErr(t, err)
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM group_schedules WHERE id=$1`, once).Scan(&st))
	if st != "done" {
		t.Fatalf("once: %s", st)
	}
	// cancelled: never again
	noErr(t, a.CancelGroupSchedule(ctx, s.branchID, owner, text))
	due(text, "1 second")
	if n, err = a.RunGroupSchedules(ctx); err != nil || n != 0 {
		t.Fatalf("a cancelled one ran: %d %v", n, err)
	}
	// a cashier may not
	_, err = a.SaveGroupSchedule(ctx, s.branchID, nil, 0, app.GroupScheduleIn{GroupIDs: []int64{id}, At: "10:00", Weekdays: all,
		What: app.ScheduleWhat{Kind: "text", Body: "x"}})
	wantCode(t, err, "NOT_FOUND")
	// a dissolved group leaves its schedules: one for it and another group keeps the other, one for it alone is cancelled
	other, _, _ := newGroup(t, s, owner, app.GroupIn{})
	both, err := a.SaveGroupSchedule(ctx, s.branchID, owner, 0, app.GroupScheduleIn{GroupIDs: []int64{id, other}, At: "09:00", Weekdays: all,
		What: app.ScheduleWhat{Kind: "text", Body: "两个群"}})
	noErr(t, err)
	noErr(t, a.DissolveGroup(ctx, s.branchID, owner, id))
	var ids []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT group_ids, status FROM group_schedules WHERE id=$1`, both).Scan(&ids, &st))
	if len(ids) != 1 || ids[0] != other || st != "active" {
		t.Fatalf("the two groups' schedule: %v %s", ids, st)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM group_schedules WHERE id=$1`, offer).Scan(&st))
	if st != "cancelled" {
		t.Fatalf("the dissolved group's own schedule: %s", st)
	}
}

// The numbers (§9.6): members, joins and leaves, offers and taps, the coupons.
func TestGroupStats(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	everyone := "all"
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	var people []int64
	for range 4 {
		c, _ := customer(t)
		joinGroup(t, c, brand)
		people = append(people, c)
	}
	noErr(t, a.LeaveGroup(ctx, people[3], id))
	_, err := a.JoinCommunity(ctx, people[0], app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	_, err = say(people[0], id, "你好")
	noErr(t, err)
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(500, nil)})
	m := perkMsg(t, people[0], id, out.PerkID)
	noErr(t, a.TapGroupMsg(ctx, people[0], id, m.Seq))
	noErr(t, a.TapGroupMsg(ctx, people[1], id, m.Seq))
	_, err = a.ClaimGroupPerk(ctx, people[0], out.PerkID)
	noErr(t, err)

	st, err := a.GroupStatsOf(ctx, s.branchID, owner, app.GroupStatsIn{GroupID: id})
	noErr(t, err)
	if st.Members != 3 || st.Joins != 4 || st.Leaves != 1 || st.Speakers != 1 || st.Offers != 1 || len(st.OfferTaps) != 1 ||
		st.OfferTaps[0].Taps != 2 || st.Coupons.Given != 1 || st.Coupons.Used != 0 || len(st.Days) != 7 {
		t.Fatalf("the numbers: %+v", st)
	}
	_, err = a.GroupStatsOf(ctx, s.branchID, owner, app.GroupStatsIn{GroupID: 999999999})
	wantCode(t, err, "NOT_FOUND")
}

// The message assistant tells one not in the brand's group of it, with the
// joining gift, only where the store lets it bring offers up (§9.7, Q25).
func TestGroupAssistantMention(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	cust, _ := customer(t)
	fan := func(promote bool) string {
		t.Helper()
		os, err := a.AssistOfferKinds(ctx, s.branchID, 0, cust, promote)
		noErr(t, err)
		for _, o := range os {
			if o[0] == "fan_group" {
				return o[1]
			}
		}
		return ""
	}
	if fan(true) != "" {
		t.Fatal("no group yet")
	}
	_, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	if got := fan(true); got != "T粉丝福利群" {
		t.Fatalf("the group: %q", got)
	}
	if fan(false) != "" {
		t.Fatal("the store does not let it bring offers up")
	}
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 2000, ValidDays: 7}))
	if got := fan(true); got == "T粉丝福利群" || got == "" {
		t.Fatalf("with the gift: %q", got)
	}
	joinGroup(t, cust, brand)
	if fan(true) != "" {
		t.Fatal("told of the group while in it")
	}
}
