package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// meetupHeld has a customer hold a meetup with check-in that these people
// signed in at (ticked on the host's list) and those signed up for without
// coming, and ends it: an hour after its end, done by the meetups' clock.
func meetupHeld(t *testing.T, c *meetupCity, host int64, here, away []int64) *app.SavedMeetup {
	t.Helper()
	ctx := context.Background()
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.Checkin = 12, &on })
	noErr(t, err)
	for _, who := range append(append([]int64{}, here...), away...) {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	meetupAt(t, m.ID, 30*time.Minute)
	for _, who := range here {
		noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, who), "arrived"))
	}
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	for _, who := range away {
		noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, who), "noshow"))
	}
	return m
}

// meetupAgo moves a meetup that is over, and when its people signed in, so
// many days back.
func meetupAgo(t *testing.T, id int64, days int) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE meetups SET starts_at = starts_at - make_interval(days => $2), ends_at = ends_at - make_interval(days => $2),
		closes_at = closes_at - make_interval(days => $2) WHERE id = $1`, id, days)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE meetup_people SET arrived_at = arrived_at - make_interval(days => $2) WHERE meetup_id = $1`, id, days)
	noErr(t, err)
}

// DJ7–DJ9: a meetup one held that others signed in at, one somebody else
// held that one signed in at, and one signed up for and was marked 没来 at.
// By hand, with the defaults (20 for at least 3 others, 2 for each more;
// 8 for being there; 5 taken away for not coming):
//
//	the first meetup: Ann, Bob, Cat and Eve signed in, and Ned whose account
//	is of today and never ordered; Dan and Fay did not come.
//	  the host   4 others count (not Ned): 20 + (4 − 3) × 2 = 22
//	  Ann … Eve  8 each; Ned 8 too (his own being there counts)
//	  Dan, Fay   5 taken away each: nothing to take it from, 0
//	Dan says why: not taken away while the platform has not answered, nor
//	once it lifted it. Fay says why and the platform keeps it: taken away.
//	a second meetup three days after the first, Ann, Bob and Cat again
//	(3 of 3 were at the first): the same meetup held again, nothing for the
//	host (22 still); Ann 8 + 8 = 16.
//	the first moved to eight days before the second: a week went by, the
//	second counts with its 3 others: 22 + 20 = 42.
//	the platform takes the second down: 22 again, and Ann's 8 for it gone.
func TestLevelMeetups(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	c := newMeetupCity(t)
	host := meetupHost(t)
	ann, bob, cat, dan, eve, fay, ned := old(t), old(t), old(t), old(t), old(t), old(t), old(t)
	all := []int64{host, ann, bob, cat, dan, eve, fay, ned}
	m1 := meetupHeld(t, c, host, []int64{ann, bob, cat, eve, ned}, []int64{dan, fay})
	// Ned's account is of today
	_, err := testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() WHERE id = $1`, ned)
	noErr(t, err)

	// nothing before the day's run
	leveled(t, "held, before the run", host, 1, 0)
	levelRunAt(t, levelClock(1), all...)
	u := leveled(t, "the host: 20 + 2", host, 1, 22)
	if l := levelLine(t, u, levels.KMeetupHost); l.N != 4 || l.Raw != 22 || l.Pts != 22 || l.Void != "" || l.Class != levels.Meetup ||
		l.Ref != "meetup:"+itoa(m1.ID) || u.Score.Classes[levels.Meetup] != 22 {
		t.Fatalf("the host's line: %s", toJSON(t, l))
	}
	for _, who := range []int64{ann, bob, cat, eve, ned} {
		u = leveled(t, "one who was there: 8", who, 1, 8)
		if l := levelLine(t, u, levels.KMeetupJoin); l.Raw != 8 || l.Void != "" || len(u.Records) != 1 {
			t.Fatalf("their line: %s", toJSON(t, u.Records))
		}
	}
	for _, who := range []int64{dan, fay} {
		u = leveled(t, "one who did not come: nothing to take 5 from", who, 1, 0)
		if l := levelLine(t, u, levels.KMeetupNoShow); l.Raw != -5 || l.Void != "" || u.Score.Minus != 5 {
			t.Fatalf("their line: %s (%+v)", toJSON(t, l), u.Score)
		}
	}
	// the same day again changes nothing
	levelRunAt(t, levelClock(2), all...)
	leveled(t, "a second run", host, 1, 22)

	// Dan and Fay say why: not taken away while the platform has their word
	noErr(t, testApp.SayNoShow(ctx, dan, m1.ID, "我到了，在 2 号场"))
	noErr(t, testApp.SayNoShow(ctx, fay, m1.ID, "临时加班"))
	levelRunAt(t, levelClock(3), all...)
	for _, who := range []int64{dan, fay} {
		u = leveled(t, "said why", who, 1, 0)
		if l := levelLine(t, u, levels.KMeetupNoShow); l.Void != "gone" || u.Score.Minus != 0 {
			t.Fatalf("waiting for the platform: %s (%+v)", toJSON(t, l), u.Score)
		}
	}
	// lifted for Dan, kept for Fay
	noErr(t, testApp.DecideNoShow(ctx, admin, m1.ID, dan, true, "照片里能看到他"))
	noErr(t, testApp.DecideNoShow(ctx, admin, m1.ID, fay, false, "没有提前说"))
	levelRunAt(t, levelClock(4), all...)
	if u = leveled(t, "lifted", dan, 1, 0); u.Score.Minus != 0 {
		t.Fatalf("lifted: %+v", u.Score)
	}
	if u = leveled(t, "kept", fay, 1, 0); u.Score.Minus != 5 || levelLine(t, u, levels.KMeetupNoShow).Void != "" {
		t.Fatalf("kept: %+v", u.Score)
	}

	// the same people three days later: held again, only the first counts
	meetupAgo(t, m1.ID, 3)
	m2 := meetupHeld(t, c, host, []int64{ann, bob, cat}, nil)
	levelRunAt(t, levelClock(5), all...)
	u = leveled(t, "held again within the week", host, 1, 22)
	var again *app.LevelRecord
	for i, l := range u.Records {
		if l.Ref == "meetup:"+itoa(m2.ID) {
			again = &u.Records[i]
		}
	}
	if again == nil || again.Void != "repeat" || again.N != 3 || again.Pts != 0 {
		t.Fatalf("the second meetup's line: %s", toJSON(t, u.Records))
	}
	leveled(t, "there twice: 8 + 8", ann, 1, 16)

	// a week apart: both count
	meetupAgo(t, m1.ID, 5)
	levelRunAt(t, levelClock(6), all...)
	leveled(t, "eight days apart: 22 + 20", host, 1, 42)

	// the second taken down by the platform: nothing for it any more
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET status = 'removed', end_why = 'platform' WHERE id = $1`, m2.ID)
	noErr(t, err)
	levelRunAt(t, levelClock(7), all...)
	leveled(t, "the second taken down", host, 1, 22)
	leveled(t, "and for those who were there", ann, 1, 8)

	// the three switched off: nothing of meetups counts, the facts stay
	levelRules(t, func(r *levels.Rules) {
		for _, k := range []string{levels.AMeetupHost, levels.AMeetupJoin, levels.AMeetupNo} {
			a := r.Acts[k]
			a.On = false
			r.Acts[k] = a
		}
	})
	levelRunAt(t, levelClock(8), all...)
	if u = leveled(t, "meetups switched off", host, 1, 0); len(u.Records) == 0 {
		t.Fatal("the facts stay in the record")
	}
}

// Only a meetup held with check-in counts (DJ9 with HZ74): without it
// nobody signed in, so nothing for being there or holding it, and 没来 takes
// nothing away. By hand: the first, with check-in, Ann signed in: Ann 8; the
// host 0 (one other, under 3). The second, without, Ann, Bob, Cat and Dan
// going, Ann marked 没来: Ann still 8, the host still 0, Bob 0.
func TestLevelMeetupWithoutCheckin(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	meetupHeld(t, c, host, []int64{ann}, nil)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 12 })
	noErr(t, err)
	for _, who := range []int64{ann, bob, cat, dan} {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, ann), "noshow"))
	levelRunAt(t, levelClock(1), host, ann, bob, cat, dan)
	u := leveled(t, "Ann: 8 of the first, nothing taken", ann, 1, 8)
	for _, r := range u.Records {
		if r.Kind == levels.KMeetupNoShow || r.Ref == "meetup:"+itoa(m.ID) {
			t.Fatalf("nothing of the second: %s", toJSON(t, r))
		}
	}
	if u.Score.Minus != 0 {
		t.Fatalf("nothing taken away: %+v", u.Score)
	}
	leveled(t, "the host: none signed in at the second", host, 1, 0)
	leveled(t, "Bob: nobody signed in", bob, 1, 0)
}

// A store's meetup one signed in at counts like anybody else's (DJ8), but
// not for the store's own people (DJ22's "their own store"): Ann's number
// is the owner's, Bob is a customer. By hand: Ann 0, Bob 8.
func TestLevelMeetupOfOwnStore(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	ann, bob := old(t), old(t)
	m := meetupHeld(t, c, host, []int64{ann, bob}, nil)
	// the meetup is the store's, and Ann's number its owner's
	_, err := testApp.DB.Exec(ctx, `UPDATE meetups SET host_kind = 'brand', customer_id = NULL, branch_id = $2,
		brand_id = (SELECT id FROM brands WHERE branch_id = $2 ORDER BY id LIMIT 1) WHERE id = $1`, m.ID, c.s.branchID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE users SET phone = (SELECT phone FROM customers WHERE id = $2) WHERE username = $1`, c.s.ownerName, ann)
	noErr(t, err)
	levelRunAt(t, levelClock(1), ann, bob)
	u := leveled(t, "at their own store's meetup", ann, 1, 0)
	if l := levelLine(t, u, levels.KMeetupJoin); l.Void != "own_store" || l.Pts != 0 {
		t.Fatalf("their own store's: %s", toJSON(t, l))
	}
	u = leveled(t, "at a store's meetup", bob, 1, 8)
	if l := levelLine(t, u, levels.KMeetupJoin); l.Void != "" || l.Raw != 8 {
		t.Fatalf("a store's: %s", toJSON(t, l))
	}
}

// DJ16: a post whose heat reaches the first tier, once; not one the
// platform found the heat of made up. By hand: Ann had one tea at a store
// that adds its tax: 69.00 + 10.00 packaging + 3.45 service = 82.45, 12%
// tax 9.89, 92.34 paid: ⌊9.234⌋ + 2 = 11, and 20 for her first order: 31.
// She wrote a post (2): 33. Six people a month old comment on it, 20 a
// comment here: heat 120, past the first tier's 100: 20 more, 53 and Lv2.
// Ten more comment: 320, the second tier, still 53. The platform finds the
// heat made up: 33.
func TestLevelHotPost(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	_, s, ann := heatCity(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	heatRules(t, func(r *app.HeatRules) { r.Points["comment"] = 20 })
	p, err := customerPost(t, ann, s, "夜市开了")
	noErr(t, err)
	levelRunAt(t, levelClock(1), ann)
	leveled(t, "an order and a post", ann, 1, 33)

	did(t, "comment", p.ID, crowd(t, 6, false))
	runHeat(t)
	if heat, tier := heatOf(t, p.ID); heat != 120 || tier != 1 {
		t.Fatalf("heat %d tier %d, by hand 120 and the first", heat, tier)
	}
	leveled(t, "hot, before the run", ann, 1, 33)
	levelRunAt(t, levelClock(2), ann)
	u := leveled(t, "hot: 20 more", ann, 2, 53)
	if l := levelLine(t, u, levels.KHot); l.Raw != 20 || l.Pts != 20 || l.Ref != "post:"+itoa(p.ID) || l.Class != levels.Plaza {
		t.Fatalf("the line: %s", toJSON(t, l))
	}
	// a tier further: once a post
	did(t, "comment", p.ID, crowd(t, 10, false))
	if heat, tier := heatOf(t, p.ID); heat != 320 || tier != 2 {
		t.Fatalf("heat %d tier %d, by hand 320 and the second", heat, tier)
	}
	levelRunAt(t, levelClock(3), ann)
	leveled(t, "the second tier: nothing more", ann, 2, 53)

	// made up: undone (her level goes down by the month's review, not here)
	noErr(t, testApp.SetPostReach(ctx, admin, p.ID, app.ReachIn{Do: "gamed", Note: "评论的人互相认识"}))
	levelRunAt(t, levelClock(4), ann)
	u, err = testApp.LevelUserOf(ctx, ann)
	noErr(t, err)
	if l := levelLine(t, u, levels.KHot); u.Growth != 33 || l.Void != "gamed" || l.Pts != 0 {
		t.Fatalf("found made up: %d, by hand 33; %s", u.Growth, toJSON(t, l))
	}
}

// §12.6, the third thing the system marks "可疑" for: the people behind the
// points others brought (likes, those in one's group order, those signed
// in at one's meetup) are mostly new accounts, or always the same few. It
// is looked at once those points of 30 days reach a number (200 as it
// comes; 20 here, a meetup's worth), and "the same few" only where the
// platform says how many (0 as it comes: not looked at). By hand, more
// than half each time:
//
//	Ann's meetup   3 a month old and 3 of today signed in: 20 points (the 3
//	               of today are not counted, DJ7). 6 times, 3 by new
//	               accounts: half, not more: not marked.
//	Bob's meetup   3 a month old and 4 of today: 20 points. 7 times, 4 by
//	               new accounts: 400 > 350: marked. Not while the number
//	               to reach is 200.
//	Cat's meetup   7 a month old: 20 + 4 × 2 = 28 points. 7 times, the 3
//	               who came most 3 of them: 300 < 350: not marked.
//	Dan's meetup   3 a month old: 20 points. 3 times, all by the same 3:
//	               marked once the platform looks at "the same 3", not
//	               before.
func TestLevelSuspectCrowd(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	crowd := func(n int) []int64 {
		out := make([]int64, n)
		for i := range out {
			out[i] = old(t)
		}
		return out
	}
	// held with these a month old and those of today (made so once they signed in)
	held := func(aged, fresh int) int64 {
		host := meetupHost(t)
		young := crowd(fresh)
		meetupHeld(t, c, host, append(crowd(aged), young...), nil)
		_, err := testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() WHERE id = ANY($1)`, young)
		noErr(t, err)
		return host
	}
	why := func(step string, id int64, growth int, marks ...string) *app.LevelSuspect {
		t.Helper()
		u := leveled(t, step, id, 1, growth)
		if !slices.Equal(u.Suspect, marks) && !(len(u.Suspect) == 0 && len(marks) == 0) {
			t.Fatalf("%s: marked %v, by hand %v (%s)", step, u.Suspect, marks, toJSON(t, u.SuspectWhy))
		}
		if u.SuspectWhy == nil {
			return &app.LevelSuspect{}
		}
		return u.SuspectWhy
	}
	ann, bob, cat, dan := held(3, 3), held(3, 4), held(7, 0), held(3, 0)
	all := []int64{ann, bob, cat, dan}

	// as the numbers come: 200 points to reach, nobody is looked at
	levelRunAt(t, levelClock(1), all...)
	why("20 of 200 to reach", bob, 20)
	why("20 of 200 to reach", dan, 20)

	// 20 to reach: Bob's people are mostly new accounts
	levelRules(t, func(r *levels.Rules) { r.Suspect.CrowdMin = 20 })
	for _, id := range all {
		levelTouch(t, id)
	}
	levelRunAt(t, levelClock(2), all...)
	why("half are new, not more", ann, 20)
	if w := why("4 of 7 are new", bob, 20, "crowd_new"); w.CrowdPts != 20 || w.CrowdTimes != 7 || w.CrowdPeople != 7 || w.CrowdByNew != 4 || w.CrowdSame {
		t.Fatalf("Bob's numbers: %s", toJSON(t, w))
	}
	why("seven a month old", cat, 28)
	why("the same 3, not looked at", dan, 20)

	// the same 3 looked at: Dan's, not Cat's 3 of 7; Bob stays as marked
	levelRules(t, func(r *levels.Rules) { r.Suspect.CrowdMin, r.Suspect.CrowdSame = 20, 3 })
	for _, id := range all {
		levelTouch(t, id)
	}
	levelRunAt(t, levelClock(3), all...)
	why("half are new, 3 of 6 the same", ann, 20)
	why("marked before", bob, 20, "crowd_new")
	why("3 of 7 the same", cat, 28)
	if w := why("3 of 3 the same", dan, 20, "crowd_same"); w.CrowdTimes != 3 || w.CrowdByTop != 3 || w.CrowdByNew != 0 || w.CrowdNew {
		t.Fatalf("Dan's numbers: %s", toJSON(t, w))
	}
	// marked, Dan does not go up however many points come (§12.6)
	u := levelPlus(t, dan, 100)
	if u.Level != 1 || u.Score.Growth != 120 || u.Reach != 2 {
		t.Fatalf("marked and 100 more: Lv%d, %d, reaches Lv%d", u.Level, u.Score.Growth, u.Reach)
	}
}
