package levels

import (
	"slices"
	"testing"
	"time"
)

// The hand-worked samples of docs/USER_LEVEL_DESIGN.md §6.5 (DJ-S1–DJ-S4).
// Every number below was worked out by hand from the rules' defaults, not
// copied from what the code printed.

func at(day string, hour int) time.Time {
	t, err := time.ParseInLocation("2006-01-02", day, Manila)
	if err != nil {
		panic(err)
	}
	return t.Add(time.Duration(hour) * time.Hour)
}

func php(major int64) int64 { return major * 100 }

// withoutMeetups is the defaults with the meetups' three acts off, as they
// were before the meetups' sign-in was there.
func withoutMeetups() Rules {
	r := Default()
	for _, k := range []string{AMeetupHost, AMeetupJoin, AMeetupNo} {
		a := r.Acts[k]
		a.On = false
		r.Acts[k] = a
	}
	return r
}

// DJ-S1: 小周's first month.
func TestSampleDJS1(t *testing.T) {
	facts := []Fact{
		// 12-01 ₱468, a cup of milk tea ₱120 refunded on 12-03: the order's fact
		// holds what is paid now, ₱348: ⌊348 ÷ 10⌋ + 2 = 36
		{ID: 1, Kind: KOrder, At: at("2026-12-01", 12), Amount: php(348), Currency: "PHP", Store: 1},
		// the first completed order: + 20
		{ID: 2, Kind: KFirst, At: at("2026-12-01", 12)},
		// 12-02 a review of 120 characters: 5 + 5
		{ID: 3, Kind: KReview, At: at("2026-12-02", 20), N: 120, Store: 1},
		// 12-05 started a group order, Ana and Ken ordered with him: 15; his own ₱210: ⌊210 ÷ 10⌋ + 2 = 23
		{ID: 4, Kind: KGroupHost, At: at("2026-12-05", 13), N: 2, Store: 2},
		{ID: 5, Kind: KOrder, At: at("2026-12-05", 13), Amount: php(210), Currency: "PHP", Store: 2},
		// 12-06 signed up for badminton and signed in: 8
		{ID: 6, Kind: KMeetupJoin, At: at("2026-12-06", 15)},
		// 12-07 a post showing his order: 2 + 3; 23 people liked it that day: ⌊23 ÷ 5⌋ = 4
		{ID: 7, Kind: KPost, At: at("2026-12-07", 10), Flag: true},
		{ID: 8, Kind: KLikes, At: at("2026-12-07", 12), N: 23},
	}
	now := at("2026-12-08", 9)
	s := Default().Score(facts, now)
	// 36 + 20 + 10 + 15 + 23 + 8 + 5 + 4 = 121
	want := map[string]int{Spend: 79, Review: 10, Meetup: 8, Group: 15, Plaza: 9}
	for c, v := range want {
		if s.Classes[c] != v {
			t.Fatalf("%s: %d, want %d (%+v)", c, s.Classes[c], v, s)
		}
	}
	if s.Growth != 121 || s.Orders != 2 || s.Reviews != 1 {
		t.Fatalf("growth %d orders %d reviews %d, want 121, 2, 1", s.Growth, s.Orders, s.Reviews)
	}
	r := Default()
	// 121 ≥ 50, < 200: Lv2, 79 short of Lv3
	if n := r.Reach(s); n != 2 {
		t.Fatalf("level %d, want 2", n)
	}
	// with the meetups switched off the meetup's 8 is not there: 113
	if g := withoutMeetups().Score(facts, now).Growth; g != 113 {
		t.Fatalf("meetups off: %d, want 113", g)
	}
}

// DJ-S2: the limits of an order, of a store's day and of the class's day.
func TestSampleDJS2(t *testing.T) {
	var facts []Fact
	// four orders of ₱150 at one milk tea shop the same day: ⌊150 ÷ 10⌋ + 2 = 17
	// each for the first three, the fourth not (DJ26): 51
	for i := 0; i < 4; i++ {
		facts = append(facts, Fact{ID: int64(i + 1), Kind: KOrder, At: at("2026-12-10", 10+i), Amount: php(150), Currency: "PHP", Store: 7})
	}
	// a ₱5,000 group meal elsewhere: ⌊5000 ÷ 10⌋ + 2 = 502, at most 200 (DJ24)
	facts = append(facts, Fact{ID: 5, Kind: KOrder, At: at("2026-12-10", 18), Amount: php(5000), Currency: "PHP", Store: 8})
	now := at("2026-12-11", 0)
	s := Default().Score(facts, now)
	// 51 + 200 = 251 ≤ 300: all of it counts
	if s.Growth != 251 || s.Orders != 5 {
		t.Fatalf("growth %d orders %d, want 251, 5", s.Growth, s.Orders)
	}
	if s.Lines[3].Pts != 0 || s.Lines[3].Why != WhyStoreDay || s.Lines[4].Pts != 200 || s.Lines[4].Why != WhyOrderMax {
		t.Fatalf("lines: %+v", s.Lines)
	}
	// one more of ₱1,000 at a third store that day: ⌊1000 ÷ 10⌋ + 2 = 102,
	// but the day has 300 − 251 = 49 left (DJ20): 251 + 49 = 300
	facts = append(facts, Fact{ID: 6, Kind: KOrder, At: at("2026-12-10", 20), Amount: php(1000), Currency: "PHP", Store: 9})
	s = Default().Score(facts, now)
	if s.Growth != 300 || s.Lines[5].Raw != 102 || s.Lines[5].Pts != 49 || s.Lines[5].Why != WhyDayCap {
		t.Fatalf("growth %d, line %+v; want 300 and 102 → 49", s.Growth, s.Lines[5])
	}
	// the next day is a new day: the same ₱1,000 is worth all its 102
	facts = append(facts, Fact{ID: 7, Kind: KOrder, At: at("2026-12-11", 9), Amount: php(1000), Currency: "PHP", Store: 9})
	if g := Default().Score(facts, at("2026-12-12", 0)).Growth; g != 402 {
		t.Fatalf("next day: %d, want 300 + 102 = 402", g)
	}
}

// DJ-S3: other currencies (DJ25).
func TestSampleDJS3(t *testing.T) {
	now := at("2026-12-20", 0)
	// RM 85.50 in Kuala Lumpur: ⌊85.50 ÷ 1⌋ + 2 = 87
	my := Default().Score([]Fact{{ID: 1, Kind: KOrder, At: at("2026-12-19", 12), Amount: 8550, Currency: "MYR", Store: 1}}, now)
	if my.Growth != 87 {
		t.Fatalf("MYR: %d, want 87", my.Growth)
	}
	// ฿420 in Bangkok: ⌊420 ÷ 6⌋ + 2 = 72
	th := Default().Score([]Fact{{ID: 1, Kind: KOrder, At: at("2026-12-19", 12), Amount: 42000, Currency: "THB", Store: 1}}, now)
	if th.Growth != 72 {
		t.Fatalf("THB: %d, want 72", th.Growth)
	}
	// a currency with no rate set gives the 2 alone
	xx := Default().Score([]Fact{{ID: 1, Kind: KOrder, At: at("2026-12-19", 12), Amount: 99999, Currency: "BND", Store: 1}}, now)
	if xx.Growth != 2 || xx.Lines[0].Why != WhyNoRate {
		t.Fatalf("no rate: %d %q, want 2", xx.Growth, xx.Lines[0].Why)
	}
}

// DJ-S4: 阿美 went up to Lv5 on 9-10 (1,520), then hardly came back; the
// reviews of 10-1, 11-1 and 12-1 with 1,380, which reaches Lv4.
func TestSampleDJS4(t *testing.T) {
	r := Default()
	up := at("2026-09-10", 15)
	st := State{Level: 5, HoldUntil: up.AddDate(0, 0, r.HoldDays)} // 11-09
	review := func(day string) time.Time { return at(day, 4) }

	// 10-01: 21 days after going up, inside the 60: stays, and is not told
	// (on 11-01 she would still be inside the 60)
	to, warn := r.Review(st, 4, review("2026-10-01"))
	if to != 5 || warn != nil {
		t.Fatalf("10-01: Lv%d told %v, want Lv5 not told", to, warn)
	}
	// 11-01: still inside the 60 (they end 11-09): stays; but on 12-01 she
	// would go down, so she is told now
	to, warn = r.Review(st, 4, review("2026-11-01"))
	if to != 5 || warn == nil || !warn.Equal(review("2026-11-01")) {
		t.Fatalf("11-01: Lv%d told %v, want Lv5 told on 11-01", to, warn)
	}
	st.WarnAt = warn
	// 12-01: past the 60, told 30 days before: 1,380 < 1,500, down to Lv4
	to, warn = r.Review(st, 4, review("2026-12-01"))
	if to != 4 || warn != nil {
		t.Fatalf("12-01: Lv%d told %v, want Lv4", to, warn)
	}
	// with 150 points left (Lv2) she still goes down one level only, to
	// Lv4, and is told again for 1-01
	to, warn = r.Review(st, 2, review("2026-12-01"))
	if to != 4 || warn == nil {
		t.Fatalf("12-01 with 150: Lv%d told %v, want Lv4 told", to, warn)
	}
	st2 := State{Level: 4, HoldUntil: st.HoldUntil, WarnAt: warn}
	if to, _ := r.Review(st2, 2, review("2027-01-01")); to != 3 {
		t.Fatalf("1-01: Lv%d, want Lv3", to)
	}
	// told less than 30 days before a review, it waits for the next one
	late := review("2026-11-20")
	st3 := State{Level: 5, HoldUntil: st.HoldUntil, WarnAt: &late}
	if to, _ := r.Review(st3, 4, review("2026-12-01")); to != 5 {
		t.Fatalf("told 11-20: Lv%d on 12-01, want 5", to)
	}
	// back up to 1,500 she is Lv5 again at once (DJ30)
	if to, _ := r.Settle(State{Level: 4}, 5); to != 5 {
		t.Fatalf("back up: Lv%d", to)
	}
	// frozen she keeps her level; "累计" never goes down
	if to, _ := r.Review(State{Level: 5, Frozen: true, WarnAt: st.WarnAt}, 2, review("2026-12-01")); to != 5 {
		t.Fatalf("frozen: Lv%d", to)
	}
	tot := Default()
	tot.Window = "total"
	if to, _ := tot.Review(st, 2, review("2026-12-01")); to != 5 {
		t.Fatalf("total: Lv%d", to)
	}
}

// The levels' conditions and the platform's confirmation (§7.1, DJ30).
func TestReachAndSettle(t *testing.T) {
	r := Default()
	// 3,200 points but only 4 orders and 2 reviews: Lv6 needs 10 and 5
	if n := r.Reach(Score{Growth: 3200, Orders: 4, Reviews: 2}); n != 5 {
		t.Fatalf("3,200 with 4 orders: Lv%d, want 5", n)
	}
	// 700 points of talk alone: Lv4 needs 3 orders
	if n := r.Reach(Score{Growth: 700}); n != 3 {
		t.Fatalf("700 with no orders: Lv%d, want 3", n)
	}
	// 25,000 with everything: Lv9 reached, the platform confirms it first
	to, wait := r.Settle(State{Level: 7}, r.Reach(Score{Growth: 25000, Orders: 40, Reviews: 20}))
	if to != 8 || !wait {
		t.Fatalf("Lv9 unconfirmed: Lv%d wait %v, want Lv8 waiting", to, wait)
	}
	if to, wait := r.Settle(State{Level: 8, TopOK: true}, 9); to != 9 || wait {
		t.Fatalf("Lv9 confirmed: Lv%d wait %v", to, wait)
	}
	// suspect or frozen: no going up
	if to, _ := r.Settle(State{Level: 3, Suspect: true}, 5); to != 3 {
		t.Fatalf("suspect: Lv%d", to)
	}
	if to, _ := r.Settle(State{Level: 3, Frozen: true}, 5); to != 3 {
		t.Fatalf("frozen: Lv%d", to)
	}
	// Settle never takes a level down
	if to, _ := r.Settle(State{Level: 5}, 2); to != 5 {
		t.Fatalf("down: Lv%d", to)
	}
}

// The window, things undone, the class limits and what is taken away.
func TestScoreLimits(t *testing.T) {
	r := Default()
	now := at("2026-12-24", 12)
	facts := []Fact{
		// older than 365 days: out
		{ID: 1, Kind: KOrder, At: at("2025-12-20", 12), Amount: php(1000), Currency: "PHP", Store: 1},
		// refunded to nothing: worth nothing, not an order for the conditions
		{ID: 2, Kind: KOrder, At: at("2026-12-01", 12), Amount: 0, Currency: "PHP", Store: 1},
		// a review deleted: gone
		{ID: 3, Kind: KReview, At: at("2026-12-02", 12), N: 300, Gone: true},
		// a short review: only its star
		{ID: 4, Kind: KReview, At: at("2026-12-03", 12), N: 9},
		// a post taken down: the post is gone, 10 more taken away; a strike 50
		{ID: 5, Kind: KPost, At: at("2026-12-04", 12), Gone: true},
		{ID: 6, Kind: KRemoved, At: at("2026-12-05", 12)},
		{ID: 7, Kind: KStrike, At: at("2026-12-05", 12)},
		// the platform's +100
		{ID: 8, Kind: KAdjust, At: at("2026-12-06", 12), N: 100},
	}
	s := r.Score(facts, now)
	// 1 + 100 − 60 = 41
	if s.Growth != 41 || s.Minus != 60 || s.Adjust != 100 || s.Orders != 0 || s.Reviews != 0 {
		t.Fatalf("%+v", s)
	}
	if s.Lines[0].Why != WhyOut || s.Lines[1].Why != WhyGone || s.Lines[2].Why != WhyGone {
		t.Fatalf("%+v", s.Lines)
	}
	// never below 0 (DJ21)
	s = r.Score([]Fact{{ID: 1, Kind: KStrike, At: at("2026-12-05", 12)}}, now)
	if s.Growth != 0 {
		t.Fatalf("below 0: %d", s.Growth)
	}
	// the plaza's 12 months stop at 1,500: 120 days of 3 posts (6) and 50 likes (10) a day
	facts = nil
	for d := 0; d < 120; d++ {
		day := now.AddDate(0, 0, -d-1)
		for p := 0; p < 4; p++ { // the fourth of a day does not count
			facts = append(facts, Fact{ID: int64(len(facts) + 1), Kind: KPost, At: day.Add(time.Duration(p) * time.Minute)})
		}
		facts = append(facts, Fact{ID: int64(len(facts) + 1), Kind: KLikes, At: day, N: 50})
	}
	s = r.Score(facts, now)
	// 120 × (6 + 10) = 1,920 → 1,500, 420 over
	if s.Classes[Plaza] != 1500 || s.Over[Plaza] != 420 || s.Growth != 1500 {
		t.Fatalf("plaza: %d over %d growth %d", s.Classes[Plaza], s.Over[Plaza], s.Growth)
	}
	// staff's orders switched off: they neither count nor make points
	off := Default()
	off.Staff = false
	s = off.Score([]Fact{{ID: 1, Kind: KOrder, At: at("2026-12-10", 12), Amount: php(300), Currency: "PHP", Store: 1, Flag: true}}, now)
	if s.Growth != 0 || s.Orders != 0 || s.Lines[0].Why != WhyStaff {
		t.Fatalf("staff off: %+v", s)
	}
}

func TestDefaultRulesCheck(t *testing.T) {
	r := Default()
	if err := r.Check(); err != nil {
		t.Fatal(err)
	}
	if len(r.Levels) != 9 {
		t.Fatalf("%d levels, want 9 (Lv1–Lv9)", len(r.Levels))
	}
	bad := Default()
	bad.Levels[3].Min = 100 // below Lv3's 200
	if bad.Check() == nil {
		t.Fatal("levels out of order were taken")
	}
	bad = Default()
	bad.Acts[AStrike] = Act{On: true, Pts: 5}
	if bad.Check() == nil {
		t.Fatal("a strike that gives points was taken")
	}
	// §12.6: the people behind the points are looked at from 200 points of
	// 30 days on, for more than half new accounts; "the same few" only
	// where the platform says how many
	if s := r.Suspect; !s.Crowd || s.CrowdMin != 200 || s.CrowdShare != 50 || s.CrowdSame != 0 {
		t.Fatalf("the people behind the points, as they come: %+v", s)
	}
	for _, mod := range []func(*Suspect){
		func(s *Suspect) { s.CrowdMin = 0 }, func(s *Suspect) { s.CrowdShare = 101 }, func(s *Suspect) { s.CrowdSame = -1 },
		func(s *Suspect) { s.CrowdSame = 21 },
	} {
		bad = Default()
		mod(&bad.Suspect)
		if bad.Check() == nil {
			t.Fatalf("numbers out of range were taken: %+v", bad.Suspect)
		}
	}
}

// What customers are told makes them grow is the classes with something
// switched on that gives points (DJ41).
func TestWays(t *testing.T) {
	r := Default()
	if got := r.Ways(); !slices.Equal(got, []string{Spend, Review, Meetup, Group, Plaza}) {
		t.Fatalf("the defaults: %v", got)
	}
	r.Acts[AGroupHost], r.Acts[AGroupJoin] = Act{Pts: 15}, Act{Pts: 3}
	if got := r.Ways(); !slices.Equal(got, []string{Spend, Review, Meetup, Plaza}) {
		t.Fatalf("group orders off: %v", got)
	}
	// a no-show only takes away: it is no way to grow
	r.Acts[AMeetupHost], r.Acts[AMeetupJoin] = Act{Pts: 20}, Act{Pts: 8}
	if got := r.Ways(); !slices.Equal(got, []string{Spend, Review, Plaza}) {
		t.Fatalf("meetups off but for the no-show: %v", got)
	}
}

// Once a day, at the rules' hour in Manila (DJ30); the review follows the
// run of the 1st of the month (DJ31).
func TestRunAndReviewTimes(t *testing.T) {
	r := Default()
	if n := r.NextReview(at("2026-12-24", 10)); !n.Equal(at("2027-01-01", 4)) {
		t.Fatalf("%v", n)
	}
	// at 04:00 on the 1st the review is now: the next is a month on
	if n := r.NextReview(at("2027-01-01", 4)); !n.Equal(at("2027-02-01", 4)) {
		t.Fatalf("%v", n)
	}
	if n := r.NextReview(at("2027-01-01", 3)); !n.Equal(at("2027-01-01", 4)) {
		t.Fatalf("%v", n)
	}
	// 12-24 10:00: today's run was at 04:00; at 03:59 the last was yesterday's
	if n := r.LastRun(at("2026-12-24", 10)); !n.Equal(at("2026-12-24", 4)) {
		t.Fatalf("%v", n)
	}
	if n := r.LastRun(at("2026-12-24", 4).Add(-time.Minute)); !n.Equal(at("2026-12-23", 4)) {
		t.Fatalf("%v", n)
	}
	r.Hour = 23
	if n := r.LastRun(at("2026-12-24", 10)); !n.Equal(at("2026-12-23", 23)) {
		t.Fatalf("%v", n)
	}
	r.Hour = 24
	if r.Check() == nil {
		t.Fatal("hour 24 was taken")
	}
}
