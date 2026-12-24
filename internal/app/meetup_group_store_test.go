package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家活动的活动群 (docs/MEETUP_GROUP_DESIGN.md HZ89): the brand's 粉丝群 of
// the meetup, its staff speaking as the store; those going in it, those who
// only want to come first on their time, asking the store when it says so.
// None of the brand's groups: its code, its count, its default, its gift and
// its group coupons leave it out, and one in it is in the brand's own too.

func memberBrand(t *testing.T, groupID, customerID int64) *int64 {
	t.Helper()
	var b *int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT brand_id FROM chat_group_members WHERE group_id=$1 AND customer_id=$2`,
		groupID, customerID).Scan(&b))
	return b
}

func deskItem(t *testing.T, s *store, u *app.User, groupID int64) *app.GroupDeskItem {
	t.Helper()
	desk, err := testApp.StoreGroups(context.Background(), s.branchID, u)
	noErr(t, err)
	for i := range desk.Groups {
		if desk.Groups[i].ID == groupID {
			return &desk.Groups[i]
		}
	}
	return nil
}

func TestStoreMeetupGroup(t *testing.T) {
	need(t)
	ctx := context.Background()
	groupRules(t, noQuiet) // the coupon below is tried at any hour, the night's quiet too
	c := newMeetupCity(t)
	s := c.s
	owner := userByLogin(t, s.ownerName)
	brand := brandOf(t, s.branchID)
	fan, brandCode, _ := newGroup(t, s, owner, app.GroupIn{})

	on := true
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	page, err := testApp.MeetupByID(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, m.ID, "zh")
	noErr(t, err)
	if !page.GroupOn || !page.GroupLive || page.GroupMembers != 0 || page.GroupAsk || page.GroupHours != 24 {
		t.Fatalf("the store's meetup has its group, none of its staff in it, straight in for 24 hours: %v %v %d %v %d",
			page.GroupOn, page.GroupLive, page.GroupMembers, page.GroupAsk, page.GroupHours)
	}
	ann, bob, cat := old(t), old(t), old(t)

	// ann comes in before signing up: the brand's group of the meetup
	j, err := testApp.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	gid := j.GroupID
	aboutAt(t, "ann's time", j.Until, time.Now().Add(24*time.Hour))
	var kind string
	var gBrand, gBranch int64
	var isDefault bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT kind, brand_id, branch_id, is_default FROM chat_groups WHERE id=$1`, gid).
		Scan(&kind, &gBrand, &gBranch, &isDefault))
	if gid == fan || kind != "fan" || gBrand != brand || gBranch != s.branchID || isDefault {
		t.Fatalf("a fan group of the brand, not its default: %s %d %d %v", kind, gBrand, gBranch, isDefault)
	}
	// in it by the meetup: the brand's own group is still hers to join, by its code
	if memberBrand(t, gid, ann) != nil {
		t.Fatal("not counted as the brand's group of hers")
	}
	if got := joinGroup(t, ann, brandCode); got != fan {
		t.Fatalf("the brand's code fills its own group, not the meetup's: %d", got)
	}
	if !inGroup(t, gid, ann) || !inGroup(t, fan, ann) {
		t.Fatal("ann is in both")
	}
	// her page: the meetup's bar as a customer's meetup's group has it, no gift to pass on
	v := groupPage(t, ann, gid)
	if v.Meetup == nil || v.Meetup.ID != m.ID || v.Meetup.PreUntil == nil || v.Meetup.Pre != 1 || v.JoinGift != nil || v.Code != "" {
		t.Fatalf("her page of it: %+v", v.Meetup)
	}
	if groupPage(t, ann, fan).Meetup != nil {
		t.Fatal("the brand's own group is no meetup's")
	}

	// the store's desk: under the brand's group, with its meetup; no code of its own
	it := deskItem(t, s, owner, gid)
	if it == nil || it.Meetup == nil || it.Meetup.ID != m.ID || it.Meetup.Code != m.Code || it.Meetup.Title == "" || it.Meetup.Pre != 1 || it.Code != "" {
		t.Fatalf("on the desk: %+v", it)
	}
	desk, err := testApp.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if desk.Groups[0].ID != fan {
		t.Fatalf("the brand's group first, then the meetup's: %d", desk.Groups[0].ID)
	}
	staffSay(t, s, owner, gid, app.GroupSendIn{Body: "周六见，店里留好位子了"})
	isTrue := true
	wantCode(t, testApp.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{IsDefault: &isTrue}), "MEETUP_GROUP_STORE")
	_, err = testApp.ResetGroupCode(ctx, s.branchID, owner, gid, 0)
	wantCode(t, err, "MEETUP_GROUP_STORE")
	// no group coupons in it (HZ89); a poll is as in any group
	dry := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", BrandID: brand, GroupIDs: []int64{fan, gid}, Coupon: perkCoupon(1000, nil), DryRun: true})
	if len(dry.Checks) != 2 || !dry.Checks[0].OK || dry.Checks[1].OK || dry.Checks[1].Why != "meetup" {
		t.Fatalf("the coupon: %+v", dry.Checks)
	}

	// bob signs up: in it as one going, with no time
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if !inGroup(t, gid, bob) || preUntilOf(t, gid, bob) != nil || memberBrand(t, gid, bob) != nil {
		t.Fatal("bob going is in it for good")
	}
	people, err := testApp.StoreMeetupGroupPeople(ctx, s.branchID, m.ID)
	noErr(t, err)
	if people.GroupID != gid || people.Signed != 1 || len(people.Pre) != 1 || people.Pre[0].Who.Handle != handleOf(t, ann) {
		t.Fatalf("the store sees who is not signed up: %+v", people)
	}
	_, err = testApp.StoreMeetupGroupPeople(ctx, c.stores[1].branchID, m.ID)
	wantCode(t, err, "MEETUP_NOT_HOST")
	// not in private while she has not signed up (HZ86)
	_, err = testApp.StartDM(ctx, bob, handleOf(t, ann))
	wantCode(t, err, "DM_MEETUP_PRE")

	// the store asks those not signed up to ask first
	ask := true
	noErr(t, testApp.SetStoreMeetupGroup(ctx, s.branchID, owner.ID, m.ID, app.MeetupGroupSet{On: true, Ask: &ask, Hours: 6}))
	jc, err := testApp.JoinMeetupGroup(ctx, cat, m.ID, app.MeetupGroupIn{Note: "想先问问要不要带杯子"})
	noErr(t, err)
	if !jc.Asked || jc.GroupID != 0 || inGroup(t, gid, cat) {
		t.Fatalf("cat asks: %+v", jc)
	}
	if it := deskItem(t, s, owner, gid); it.Meetup.Asks != 1 {
		t.Fatalf("the desk counts her: %+v", it.Meetup)
	}
	asks, err := testApp.StoreMeetupGroupAsks(ctx, s.branchID, m.ID)
	noErr(t, err)
	if len(asks) != 1 || asks[0].Who.Handle != handleOf(t, cat) || asks[0].Note != "想先问问要不要带杯子" {
		t.Fatalf("her ask: %+v", asks)
	}
	noErr(t, testApp.StoreDecideMeetupGroupAsk(ctx, s.branchID, owner.ID, m.ID, asks[0].ID, true))
	if !inGroup(t, gid, cat) || msgs(t, cat, "meetup.group_in") != 1 {
		t.Fatal("let in, told")
	}
	aboutAt(t, "cat's time, the store's 6 hours", preUntilOf(t, gid, cat), time.Now().Add(6*time.Hour))
	var by *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT by_user FROM chat_group_log WHERE group_id=$1 AND customer_id=$2 AND action='approve'`, gid, cat).Scan(&by))
	if by == nil || *by != owner.ID {
		t.Fatal("the record says who let her in")
	}

	// her time is up: let go, back by signing up only
	preAt(t, gid, cat, -time.Minute, 7*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if inGroup(t, gid, cat) || msgs(t, cat, "meetup.group_out") != 1 {
		t.Fatal("cat let go at her time")
	}
	_, err = testApp.JoinMeetupGroup(ctx, cat, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_PRE_OUT")

	// bob going leaves the group: the meetup's next change does not bring him back
	noErr(t, testApp.LeaveGroup(ctx, bob, gid))
	var noGroup bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT no_group FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, bob).Scan(&noGroup))
	if inGroup(t, gid, bob) || !noGroup {
		t.Fatal("bob left the group, still going")
	}

	// banned by the brand: out of its groups, the meetup's too, and kept out of it
	noErr(t, testApp.BanGroupMember(ctx, s.branchID, owner, fan, ann))
	if inGroup(t, gid, ann) || inGroup(t, fan, ann) {
		t.Fatal("ann banned is out of both")
	}
	_, err = testApp.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "GROUP_BANNED")
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if inGroup(t, gid, ann) {
		t.Fatal("going, still kept out of the brand's group of it")
	}

	// the brand's own group closed: its next default is none of a meetup's
	noErr(t, testApp.DissolveGroup(ctx, s.branchID, owner, fan))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT is_default FROM chat_groups WHERE id=$1`, gid).Scan(&isDefault))
	if isDefault {
		t.Fatal("a meetup's group is never the brand's default")
	}

	// the store turns it off: closed, the meetup has none
	noErr(t, testApp.SetStoreMeetupGroup(ctx, s.branchID, owner.ID, m.ID, app.MeetupGroupSet{On: false}))
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, gid).Scan(&status))
	page, err = testApp.MeetupByID(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, m.ID, "zh")
	noErr(t, err)
	if status != "dissolved" || page.GroupOn {
		t.Fatalf("closed: %s %v", status, page.GroupOn)
	}
	_, err = testApp.StoreMeetupGroupPeople(ctx, s.branchID, m.ID)
	wantCode(t, err, "MEETUP_GROUP_NONE")
}

// It closes a week after the meetup, never kept (HZ89); called off, three
// days after; taken down by the platform, at once.
func TestStoreMeetupGroupCloses(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	on := true
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	ann := old(t)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	gid := groupOfMeetup(t, m.ID)
	if !inGroup(t, gid, ann) {
		t.Fatal("ann going is in it")
	}
	// over: the store may not keep it, nor anyone
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	wantCode(t, testApp.KeepMeetupGroup(ctx, ann, m.ID), "MEETUP_NOT_HOST")
	if v := groupPage(t, ann, gid); v.Meetup == nil || v.Meetup.MayKeep || v.Meetup.Until == nil {
		t.Fatalf("over: it says when it closes, nobody keeps it: %+v", v.Meetup)
	}
	// a day before the week is out it says so, then it closes
	endedAgo(t, m.ID, 6*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var warned *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT meetup_warned_at FROM chat_groups WHERE id=$1`, gid).Scan(&warned))
	if warned == nil {
		t.Fatal("said the day before")
	}
	endedAgo(t, m.ID, 7*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, gid).Scan(&status))
	if status != "dissolved" || inGroup(t, gid, ann) {
		t.Fatalf("closed a week after: %s", status)
	}

	// called off: its group says so and closes three days after
	m2, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, ann, m2.ID, app.MeetupJoinIn{})
	noErr(t, err)
	g2 := groupOfMeetup(t, m2.ID)
	noErr(t, testApp.StoreCancelMeetup(ctx, s.branchID, 0, m2.ID, "下雨了"))
	if !inGroup(t, g2, ann) {
		t.Fatal("called off: open a while, to talk it over")
	}
	endedAgo(t, m2.ID, 3*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, g2).Scan(&status))
	if status != "dissolved" {
		t.Fatalf("closed three days after it was called off: %s", status)
	}
}

func groupOfMeetup(t *testing.T, meetupID int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM chat_groups WHERE meetup_id=$1 AND status='active'`, meetupID).Scan(&id))
	return id
}
