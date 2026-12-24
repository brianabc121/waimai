// Package levels works out a customer's 成长值 and 等级 (docs/USER_LEVEL_DESIGN.md):
// pure functions of the platform's rules and of the facts of what the
// customer did. Nothing here reads a database or the clock; the caller
// gives "now". The facts are what happened (an order completed for so
// much, a review of so many characters); what they are worth is worked
// out here each time from the rules, so that rules changed later are
// applied to everything (DJ32), and "试算" is the same function with
// rules not yet saved.
//
// 成长值 is not money: it cannot be spent, changed or given, and nothing
// here touches a price, an order's amount or a balance (§16).
package levels

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// The five classes of what a customer does (§6.1), and the deductions.
const (
	Spend  = "spend"  // 消费
	Review = "review" // 评价
	Meetup = "meetup" // 活动（召集）
	Group  = "group"  // 拼单
	Plaza  = "plaza"  // 广场
)

// Classes in the order they are shown.
var Classes = []string{Spend, Review, Meetup, Group, Plaza}

// The kinds of facts (docs/USER_LEVEL_DESIGN.md §14.1).
const (
	KOrder        = "order"         // DJ1, DJ2, DJ22–DJ26: a completed order, paid less refunded
	KFirst        = "first"         // DJ6: the first completed order, once in a lifetime
	KReview       = "review"        // DJ3–DJ5: N is how many characters it has
	KMeetupHost   = "meetup_host"   // DJ7: N people (others) signed in
	KMeetupJoin   = "meetup_join"   // DJ8
	KMeetupNoShow = "meetup_noshow" // DJ9
	KGroupHost    = "gorder_host"   // DJ10: N others ordered with them
	KGroupJoin    = "gorder_join"   // DJ11
	KPost         = "post"          // DJ12, DJ13 (Flag: it shows one's own order, 晒单)
	KLikes        = "likes"         // DJ14: N people liked one's posts that day
	KComment      = "comment"       // DJ15
	KHot          = "post_hot"      // DJ16
	KRemoved      = "removed"       // DJ18: taken down by the platform for its rules
	KStrike       = "strike"        // DJ19: a decision of the platform against them
	KAdjust       = "adjust"        // the platform's own plus or minus (§11.4)
)

// Kinds lists every kind of fact.
var Kinds = []string{KOrder, KFirst, KReview, KMeetupHost, KMeetupJoin, KMeetupNoShow, KGroupHost, KGroupJoin,
	KPost, KLikes, KComment, KHot, KRemoved, KStrike, KAdjust}

// The acts of the rules: what each thing is worth (§6.1). An order's Pts
// is the 2 added to each order; a review's three are only stars, 15
// characters, and 100 characters (on top of the 15's).
const (
	AOrder       = "order"
	AFirst       = "first"
	AReviewStar  = "review_star"
	AReviewWords = "review_words"
	AReviewLong  = "review_long"
	AMeetupHost  = "meetup_host"
	AMeetupJoin  = "meetup_join"
	AMeetupNo    = "meetup_noshow"
	AGroupHost   = "gorder_host"
	AGroupJoin   = "gorder_join"
	APost        = "post"
	APostOrder   = "post_order"
	ALikes       = "likes"
	AComment     = "comment"
	AHot         = "post_hot"
	ARemoved     = "removed"
	AStrike      = "strike"
)

// Acts lists the rules' acts in the order the back office shows them.
var Acts = []string{AOrder, AFirst, AReviewStar, AReviewWords, AReviewLong, AMeetupHost, AMeetupJoin, AMeetupNo,
	AGroupHost, AGroupJoin, APost, APostOrder, ALikes, AComment, AHot, ARemoved, AStrike}

// minusActs take points away: their Pts are 0 or below.
var minusActs = []string{AMeetupNo, ARemoved, AStrike}

// WordsShort and WordsLong are the characters a review needs to count as
// written (DJ4) and as long (DJ5).
const (
	WordsShort = 15
	WordsLong  = 100
)

// WindowDays: the rolling window (DJ28).
const WindowDays = 365

// NoticeDays: a customer is told at least this long before a level goes
// down (DJ31).
const NoticeDays = 30

// Manila is the day the daily limits count by (DJ20).
var Manila = time.FixedZone("PHT", 8*3600)

// Act is one thing a customer does and what it is worth.
type Act struct {
	On  bool `json:"on"`
	Pts int  `json:"pts"`
	// DayMax: posts and comments, how many of them count a day (3, 5);
	// likes, how many points they make a day at most (10)
	DayMax int `json:"day_max,omitempty"`
}

// Perks are what a level gives that costs nothing (§8.1); the coupons are
// the third part's.
type Perks struct {
	Frame bool `json:"frame"` // 头像框
	// Posts, Comments: a day, on top of the community's "普通"
	Posts    int `json:"posts"`
	Comments int `json:"comments"`
	// Meetups: open meetups at once; 0 keeps the meetups' own number (HZ2)
	Meetups int  `json:"meetups"`
	Support bool `json:"support"` // 平台客服优先
}

// Coupon is one level coupon: Value off an order whose goods come to Min
// or more, in minor units of the country's money. Value 0: none.
type Coupon struct {
	Value int64 `json:"value"`
	Min   int64 `json:"min"`
}

// Coupons are the level coupons of one country (§8.2, DJ35). They are
// platform coupons, which the platform pays for, so each country is
// switched on by itself; a country the rules do not name gives none.
type Coupons struct {
	On bool `json:"on"`
	// Days: an upgrade coupon lasts so many days (30); the month's coupon
	// lasts to the end of its month
	Days int `json:"days"`
	// Up: given once, the first time a customer goes up to the level;
	// Month: given each month to those at the level. By level, Lv1 first,
	// which has none.
	Up    []Coupon `json:"up"`
	Month []Coupon `json:"month"`
}

// CouponDays is how long an upgrade coupon lasts where nothing else is set.
const CouponDays = 30

// Level is one level of the table (§7.1). Its name is "Lv" and its number
// (brian 2026-12-24): there is nothing else to name.
type Level struct {
	Min int `json:"min"` // 成长值门槛
	// in the window: completed orders, reviews of 15 characters or more
	Orders  int `json:"orders"`
	Reviews int `json:"reviews"`
	// Confirm: reached, it shows only once the platform confirmed it
	Confirm bool   `json:"confirm"`
	Color   string `json:"color"`
	Perks   Perks  `json:"perks"`
}

// Suspect are the platform's numbers for marking a customer "可疑" (§12.6).
type Suspect struct {
	// Gain: so many points in 7 days, Times the average week of the 90 days before
	Gain      bool `json:"gain"`
	GainMin   int  `json:"gain_min"`
	GainTimes int  `json:"gain_times"`
	// Store: more than Share% of the points of spending from one store
	// open less than StoreDays
	Store     bool `json:"store"`
	StoreDays int  `json:"store_days"`
	Share     int  `json:"share"`
	// Crowd: looked at once the points other people brought in 30 days
	// (likes, those in a group order one started, those signed in at
	// one's meetup) reach CrowdMin. Each time one of those people counts
	// is a time: more than CrowdShare% of the times are by accounts new
	// then, or by the CrowdSame people who came most (0: the same people
	// are not looked at)
	Crowd      bool `json:"crowd"`
	CrowdMin   int  `json:"crowd_min"`
	CrowdShare int  `json:"crowd_share"`
	CrowdSame  int  `json:"crowd_same"`
}

// Rules are the platform's numbers (§11): every one of them is set in the
// back office.
type Rules struct {
	// Mode: off (nothing is worked out), watch (worked out, only the
	// platform sees it), on (customers and stores see it) — DJ40
	Mode string `json:"mode"`
	// Window: rolling (the last 12 months, levels go down) or total (all
	// time, never down)
	Window string `json:"window"`
	// Hour: the scores and levels are worked out once a day, at this hour
	// in Manila, not as things happen (DJ30)
	Hour   int     `json:"hour"`
	Levels []Level `json:"levels"`
	// MaxDown: levels at most at one review; HoldDays: no going down so
	// long after going up; Notice: told 30 days before (DJ31)
	MaxDown  int  `json:"max_down"`
	HoldDays int  `json:"hold_days"`
	Notice   bool `json:"notice"`
	// Acts: what each thing is worth, by the act's name
	Acts map[string]Act `json:"acts"`
	// Per: how much money makes 1 point, in minor units, by currency (DJ25)
	Per map[string]int64 `json:"per"`
	// OrderMax: points of one order at most (DJ24); StoreDay: orders of a
	// store a day that count (DJ26); Staff: the orders staff placed for the
	// customer's number count (DJ22)
	OrderMax int  `json:"order_max"`
	StoreDay int  `json:"store_day"`
	Staff    bool `json:"staff"`
	// MeetupMin: other people who must sign in for a meetup to count;
	// MeetupEach a further person is worth, MeetupEachMax at most (DJ7)
	MeetupMin     int `json:"meetup_min"`
	MeetupEach    int `json:"meetup_each"`
	MeetupEachMax int `json:"meetup_each_max"`
	// GroupMin: other people who must order with the one who started it (DJ10)
	GroupMin int `json:"group_min"`
	// LikesPer: people who like one's posts in a day for 1 point (DJ14)
	LikesPer int `json:"likes_per"`
	// DayCaps: points of a class a day at most (DJ20); Caps: in the window
	// (DJ27). 0 is no limit.
	DayCaps map[string]int `json:"day_caps"`
	Caps    map[string]int `json:"caps"`
	Suspect Suspect        `json:"suspect"`
	// Coupons: the level coupons, by the country's code (PH); none before
	// the platform sets a country's (DJ35)
	Coupons map[string]Coupons `json:"coupons"`
}

// Default is the rules before the platform changed anything (§6, §7, §8):
// nine levels, Lv1 to Lv9 (brian 2026-12-24).
func Default() Rules {
	return Rules{
		Mode:   "watch",
		Window: "rolling",
		Hour:   4,
		Levels: []Level{
			{Min: 0, Color: "#8a8f98"},
			{Min: 50, Color: "#3f8f5a"},
			{Min: 200, Color: "#2a8584"},
			{Min: 600, Orders: 3, Color: "#3b6fb6", Perks: Perks{Posts: 2, Comments: 20}},
			{Min: 1500, Orders: 3, Color: "#d79a2c", Perks: Perks{Posts: 2, Comments: 20, Meetups: 5}},
			{Min: 3000, Orders: 10, Reviews: 5, Color: "#b0700e", Perks: Perks{Frame: true, Posts: 5, Comments: 50, Meetups: 5, Support: true}},
			{Min: 6000, Orders: 10, Reviews: 5, Color: "#c0392b", Perks: Perks{Frame: true, Posts: 5, Comments: 50, Meetups: 5, Support: true}},
			{Min: 12000, Orders: 10, Reviews: 5, Color: "#6d3a8c", Perks: Perks{Frame: true, Posts: 5, Comments: 50, Meetups: 5, Support: true}},
			{Min: 20000, Orders: 10, Reviews: 5, Confirm: true, Color: "#2b2118", Perks: Perks{Frame: true, Posts: 5, Comments: 50, Meetups: 5, Support: true}},
		},
		Coupons: map[string]Coupons{},
		MaxDown: 1, HoldDays: 60, Notice: true,
		Acts: map[string]Act{
			AOrder: {On: true, Pts: 2}, AFirst: {On: true, Pts: 20},
			AReviewStar: {On: true, Pts: 1}, AReviewWords: {On: true, Pts: 5}, AReviewLong: {On: true, Pts: 5},
			AMeetupHost: {On: true, Pts: 20}, AMeetupJoin: {On: true, Pts: 8}, AMeetupNo: {On: true, Pts: -5},
			AGroupHost: {On: true, Pts: 15}, AGroupJoin: {On: true, Pts: 3},
			APost: {On: true, Pts: 2, DayMax: 3}, APostOrder: {On: true, Pts: 3},
			ALikes: {On: true, Pts: 1, DayMax: 10}, AComment: {On: true, Pts: 1, DayMax: 5},
			AHot:     {On: true, Pts: 20},
			ARemoved: {On: true, Pts: -10}, AStrike: {On: true, Pts: -50},
		},
		Per: map[string]int64{
			"PHP": 1000, "CNY": 150, "USD": 20, "MYR": 100, "THB": 600, "SGD": 25, "KHR": 80000, "MMK": 40000,
			"VND": 500000, "IDR": 300000, "LAK": 400000, "HKD": 150, "TWD": 600, "JPY": 3000, "KRW": 30000,
			"AED": 70, "SAR": 70, "EUR": 20, "GBP": 15, "AUD": 30, "CAD": 30, "NZD": 35,
		},
		OrderMax: 200, StoreDay: 3, Staff: true,
		MeetupMin: 3, MeetupEach: 2, MeetupEachMax: 20,
		GroupMin: 2, LikesPer: 5,
		DayCaps: map[string]int{Spend: 300, Review: 30, Meetup: 60, Group: 45, Plaza: 40},
		Caps:    map[string]int{Spend: 0, Review: 3000, Meetup: 2000, Group: 2000, Plaza: 1500},
		Suspect: Suspect{Gain: true, GainMin: 500, GainTimes: 5, Store: true, StoreDays: 30, Share: 50,
			Crowd: true, CrowdMin: 200, CrowdShare: 50},
	}
}

// MaxLevels: the platform may have 3 to 12 levels (DJ29).
const (
	MinLevels = 3
	MaxLevels = 12
)

// Check says what is wrong with the rules, or nil.
func (r Rules) Check() error {
	if !slices.Contains([]string{"off", "watch", "on"}, r.Mode) {
		return fmt.Errorf("the switch is off, watch or on")
	}
	if r.Window != "rolling" && r.Window != "total" {
		return fmt.Errorf("the window is rolling or total")
	}
	if r.Hour < 0 || r.Hour > 23 {
		return fmt.Errorf("the hour of the day's run is 0 to 23")
	}
	if len(r.Levels) < MinLevels || len(r.Levels) > MaxLevels {
		return fmt.Errorf("%d to %d levels", MinLevels, MaxLevels)
	}
	for i, l := range r.Levels {
		if i == 0 && (l.Min != 0 || l.Orders != 0 || l.Reviews != 0 || l.Confirm) {
			return fmt.Errorf("Lv1 is everyone's: no threshold, no conditions")
		}
		if i > 0 && l.Min <= r.Levels[i-1].Min {
			return fmt.Errorf("each level needs more points than the one before")
		}
		if l.Min < 0 || l.Min > 10000000 || l.Orders < 0 || l.Orders > 1000 || l.Reviews < 0 || l.Reviews > 1000 {
			return fmt.Errorf("a level's numbers are out of range")
		}
		if !colorOK(l.Color) {
			return fmt.Errorf("a level's color is like #3b6fb6")
		}
		p := l.Perks
		if p.Posts < 0 || p.Posts > 50 || p.Comments < 0 || p.Comments > 500 || p.Meetups < 0 || p.Meetups > 20 {
			return fmt.Errorf("a level's perks are out of range")
		}
	}
	if r.MaxDown < 1 || r.MaxDown > MaxLevels || r.HoldDays < 0 || r.HoldDays > 365 {
		return fmt.Errorf("a review takes 1 or more levels away; no going down for 0 to 365 days")
	}
	if len(r.Acts) != len(Acts) {
		return fmt.Errorf("the rules name every act")
	}
	for _, k := range Acts {
		a, ok := r.Acts[k]
		if !ok {
			return fmt.Errorf("the rules name every act")
		}
		if slices.Contains(minusActs, k) {
			if a.Pts > 0 || a.Pts < -1000 {
				return fmt.Errorf("%s takes 0 to 1000 points away", k)
			}
		} else if a.Pts < 0 || a.Pts > 1000 {
			return fmt.Errorf("%s is worth 0 to 1000 points", k)
		}
		if a.DayMax < 0 || a.DayMax > 1000 {
			return fmt.Errorf("%s: a day's limit is out of range", k)
		}
	}
	for c, v := range r.Per {
		if len(c) != 3 || v < 1 || v > 1000000000 {
			return fmt.Errorf("money for 1 point is above 0, by a currency's code")
		}
	}
	if r.OrderMax < 1 || r.OrderMax > 100000 || r.StoreDay < 1 || r.StoreDay > 100 {
		return fmt.Errorf("an order's points or a store's orders a day are out of range")
	}
	if r.MeetupMin < 1 || r.MeetupMin > 100 || r.MeetupEach < 0 || r.MeetupEach > 100 || r.MeetupEachMax < 0 || r.MeetupEachMax > 1000 {
		return fmt.Errorf("the meetups' numbers are out of range")
	}
	if r.GroupMin < 1 || r.GroupMin > 50 || r.LikesPer < 1 || r.LikesPer > 1000 {
		return fmt.Errorf("the group orders' or the likes' numbers are out of range")
	}
	for _, m := range []map[string]int{r.DayCaps, r.Caps} {
		if len(m) != len(Classes) {
			return fmt.Errorf("the limits name every class")
		}
		for _, c := range Classes {
			if v, ok := m[c]; !ok || v < 0 || v > 10000000 {
				return fmt.Errorf("the limits name every class, 0 or more")
			}
		}
	}
	for cc, c := range r.Coupons {
		if len(cc) != 2 || strings.ToUpper(cc) != cc {
			return fmt.Errorf("level coupons are set by a country's code, like PH")
		}
		if c.Days < 1 || c.Days > 365 {
			return fmt.Errorf("%s: an upgrade coupon lasts 1 to 365 days", cc)
		}
		if len(c.Up) != len(r.Levels) || len(c.Month) != len(r.Levels) {
			return fmt.Errorf("%s: the level coupons name every level", cc)
		}
		for _, list := range [][]Coupon{c.Up, c.Month} {
			for i, x := range list {
				switch {
				case x.Value < 0 || x.Min < 0 || x.Value > 100000000 || x.Min > 1000000000:
					return fmt.Errorf("%s: a level coupon's amounts are out of range", cc)
				case i == 0 && x.Value != 0:
					return fmt.Errorf("%s: Lv1 has no level coupon", cc)
				case x.Value == 0 && x.Min != 0:
					return fmt.Errorf("%s: Lv%d has a minimum spend and no amount off", cc, i+1)
				case x.Min != 0 && x.Min < x.Value:
					return fmt.Errorf("%s: Lv%d's minimum spend is less than the amount off", cc, i+1)
				}
			}
		}
	}
	s := r.Suspect
	if s.GainMin < 1 || s.GainMin > 1000000 || s.GainTimes < 1 || s.GainTimes > 100 || s.StoreDays < 1 || s.StoreDays > 365 ||
		s.Share < 1 || s.Share > 100 || s.CrowdMin < 1 || s.CrowdMin > 1000000 || s.CrowdShare < 1 || s.CrowdShare > 100 ||
		s.CrowdSame < 0 || s.CrowdSame > 20 {
		return fmt.Errorf("the numbers of 可疑 are out of range")
	}
	return nil
}

func colorOK(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// ClassOf is the class a kind of fact counts in; "minus" for what only
// takes away, "adjust" for the platform's own.
func ClassOf(kind string) string {
	switch kind {
	case KOrder, KFirst:
		return Spend
	case KReview:
		return Review
	case KMeetupHost, KMeetupJoin:
		return Meetup
	case KGroupHost, KGroupJoin:
		return Group
	case KPost, KLikes, KComment, KHot:
		return Plaza
	case KAdjust:
		return "adjust"
	}
	return "minus" // KMeetupNoShow, KRemoved, KStrike
}

// Ways is the classes of things that earn points as the rules stand, in
// the order they are shown: what a customer is told makes them grow, and no
// more than that (DJ41). A class with nothing switched on is not theirs to
// be sent to.
func (r Rules) Ways() []string {
	acts := map[string][]string{
		Spend:  {AOrder, AFirst},
		Review: {AReviewStar, AReviewWords, AReviewLong},
		Meetup: {AMeetupHost, AMeetupJoin},
		Group:  {AGroupHost, AGroupJoin},
		Plaza:  {APost, APostOrder, ALikes, AComment, AHot},
	}
	out := []string{}
	for _, c := range Classes {
		if slices.ContainsFunc(acts[c], func(a string) bool { return r.Acts[a].On && r.Acts[a].Pts > 0 }) {
			out = append(out, c)
		}
	}
	return out
}

// Fact is one thing a customer did, as the score needs it.
type Fact struct {
	ID   int64
	Kind string
	At   time.Time
	// an order: paid less refunded, in minor units, and its currency
	Amount   int64
	Currency string
	// a review: characters; likes, meetups, group orders: people; an
	// adjustment: its points
	N int
	// the store: an order's (DJ26), a group order's
	Store int64
	// a post that shows one's own order (晒单); an order placed by staff
	Flag bool
	// Gone: undone (cancelled, refunded to nothing, deleted, taken down,
	// or struck by the platform as gamed): worth nothing
	Gone bool
}

// Why a line is worth less than its act: the codes the back office and
// the growth record read.
const (
	WhyOut      = "out"       // older than the window
	WhyGone     = "gone"      // undone
	WhyOff      = "off"       // the act is switched off
	WhyNoRate   = "no_rate"   // no money for 1 point set for the currency: only the 2
	WhyOrderMax = "order_max" // one order's points at most
	WhyStoreDay = "store_day" // more of a store's orders a day than count
	WhyCountDay = "count_day" // more posts or comments a day than count
	WhyFew      = "few"       // too few other people
	WhyDayCap   = "day_cap"   // the class's day was full
	WhyStaff    = "staff"     // staff's orders do not count
)

// Line is what one fact was worth.
type Line struct {
	Raw int    // by its act alone
	Pts int    // after the limits of its day (the window's limit is the class's)
	Why string // why Pts is less than the act would give, or ""
}

// Score is a customer's 成长值 and what it is made of.
type Score struct {
	Growth int `json:"growth"`
	// Classes: each class's points in the window, after its limit;
	// Over: what was more than the limit
	Classes map[string]int `json:"classes"`
	Over    map[string]int `json:"over"`
	// Minus: points taken away (a number 0 or above); Adjust: the
	// platform's plus or minus
	Minus  int `json:"minus"`
	Adjust int `json:"adjust"`
	// for the levels' conditions, in the window: completed orders, reviews
	// of WordsShort characters or more
	Orders  int `json:"orders"`
	Reviews int `json:"reviews"`
	// Lines: one for each fact, in the order the facts were given
	Lines []Line `json:"-"`
}

// Day is the Manila day of a time, as "2026-12-24".
func Day(t time.Time) string { return t.In(Manila).Format("2006-01-02") }

// Score works out a customer's 成长值 at now from their facts (§14.3):
// each fact by its act, then the limits of each day and each class, then
// what is taken away, never below 0 (DJ21).
func (r Rules) Score(facts []Fact, now time.Time) Score {
	s := Score{Classes: map[string]int{}, Over: map[string]int{}, Lines: make([]Line, len(facts))}
	idx := make([]int, len(facts))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		fa, fb := facts[idx[a]], facts[idx[b]]
		if !fa.At.Equal(fb.At) {
			return fa.At.Before(fb.At)
		}
		return fa.ID < fb.ID
	})
	from := now.AddDate(0, 0, -WindowDays)
	storeDay := map[string]int{} // orders of a store a day; group orders started at a store a day
	countDay := map[string]int{} // posts, comments of a day
	dayUsed := map[string]int{}  // a class's points of a day
	raw := map[string]int{}
	minus, adjust := 0, 0
	for _, i := range idx {
		f := facts[i]
		ln := &s.Lines[i]
		if r.Window == "rolling" && (f.At.Before(from) || f.At.After(now)) {
			ln.Why = WhyOut
			continue
		}
		if f.Gone || (f.Kind == KOrder && f.Amount <= 0) {
			ln.Why = WhyGone
			continue
		}
		day := Day(f.At)
		act := func(k string) (Act, bool) {
			a := r.Acts[k]
			if !a.On {
				ln.Why = WhyOff
			}
			return a, a.On
		}
		switch f.Kind {
		case KOrder:
			if f.Flag && !r.Staff {
				ln.Why = WhyStaff
				continue
			}
			s.Orders++
			a, on := act(AOrder)
			if !on {
				continue
			}
			key := fmt.Sprintf("o%d/%s", f.Store, day)
			storeDay[key]++
			if storeDay[key] > r.StoreDay {
				ln.Why = WhyStoreDay
				continue
			}
			per := r.Per[f.Currency]
			if per <= 0 {
				ln.Raw, ln.Why = a.Pts, WhyNoRate
			} else {
				ln.Raw = int(f.Amount/per) + a.Pts
			}
			if ln.Raw > r.OrderMax {
				ln.Raw, ln.Why = r.OrderMax, WhyOrderMax
			}
		case KFirst:
			if a, on := act(AFirst); on {
				ln.Raw = a.Pts
			}
		case KReview:
			if f.N >= WordsShort {
				s.Reviews++
			}
			switch {
			case f.N >= WordsShort:
				if a, on := act(AReviewWords); on {
					ln.Raw = a.Pts
				}
				if f.N >= WordsLong {
					if a := r.Acts[AReviewLong]; a.On {
						ln.Raw += a.Pts
					}
				}
			default:
				if a, on := act(AReviewStar); on {
					ln.Raw = a.Pts
				}
			}
		case KMeetupHost:
			a, on := act(AMeetupHost)
			if !on {
				continue
			}
			if f.N < r.MeetupMin {
				ln.Why = WhyFew
				continue
			}
			ln.Raw = a.Pts + min((f.N-r.MeetupMin)*r.MeetupEach, r.MeetupEachMax)
		case KMeetupJoin:
			if a, on := act(AMeetupJoin); on {
				ln.Raw = a.Pts
			}
		case KGroupHost:
			a, on := act(AGroupHost)
			if !on {
				continue
			}
			if f.N < r.GroupMin {
				ln.Why = WhyFew
				continue
			}
			// the same store a day counts once (§12.5)
			key := fmt.Sprintf("g%d/%s", f.Store, day)
			storeDay[key]++
			if storeDay[key] > 1 {
				ln.Why = WhyStoreDay
				continue
			}
			ln.Raw = a.Pts
		case KGroupJoin:
			if a, on := act(AGroupJoin); on {
				ln.Raw = a.Pts
			}
		case KPost, KComment:
			k := APost
			if f.Kind == KComment {
				k = AComment
			}
			a, on := act(k)
			if !on {
				continue
			}
			key := f.Kind + "/" + day
			countDay[key]++
			if a.DayMax > 0 && countDay[key] > a.DayMax {
				ln.Why = WhyCountDay
				continue
			}
			ln.Raw = a.Pts
			if f.Kind == KPost && f.Flag {
				if b := r.Acts[APostOrder]; b.On {
					ln.Raw += b.Pts
				}
			}
		case KLikes:
			a, on := act(ALikes)
			if !on {
				continue
			}
			ln.Raw = f.N / r.LikesPer * a.Pts
			if a.DayMax > 0 && ln.Raw > a.DayMax {
				ln.Raw, ln.Why = a.DayMax, WhyCountDay
			}
		case KHot:
			if a, on := act(AHot); on {
				ln.Raw = a.Pts
			}
		case KMeetupNoShow, KRemoved, KStrike:
			k := map[string]string{KMeetupNoShow: AMeetupNo, KRemoved: ARemoved, KStrike: AStrike}[f.Kind]
			if a, on := act(k); on {
				ln.Raw, ln.Pts = a.Pts, a.Pts
				minus -= a.Pts
			}
			continue
		case KAdjust:
			ln.Raw, ln.Pts = f.N, f.N
			adjust += f.N
			continue
		default:
			continue
		}
		// the class's day (DJ20)
		c := ClassOf(f.Kind)
		ln.Pts = ln.Raw
		if lim := r.DayCaps[c]; lim > 0 && ln.Raw > 0 {
			key := c + "/" + day
			left := max(lim-dayUsed[key], 0)
			if ln.Raw > left {
				ln.Pts, ln.Why = left, WhyDayCap
			}
			dayUsed[key] += ln.Pts
		}
		raw[c] += ln.Pts
	}
	total := 0
	for _, c := range Classes {
		v := raw[c]
		if lim := r.Caps[c]; lim > 0 && v > lim {
			s.Over[c] = v - lim
			v = lim
		}
		s.Classes[c] = v
		total += v
	}
	s.Minus, s.Adjust = minus, adjust
	s.Growth = max(total+adjust-minus, 0)
	return s
}

// Reach is the level a score's numbers reach, counted from 1: every level
// up to it has its points and its conditions (§7.1). Whether the platform
// still has to confirm it is Settle's.
func (r Rules) Reach(s Score) int {
	n := 1
	for i := 1; i < len(r.Levels); i++ {
		l := r.Levels[i]
		if s.Growth < l.Min || s.Orders < l.Orders || s.Reviews < l.Reviews {
			break
		}
		n = i + 1
	}
	return n
}

// State is where a customer's level stands.
type State struct {
	Level int
	// HoldUntil: no going down before (set when going up, DJ31)
	HoldUntil time.Time
	// WarnAt: told the level would go down (nil: not told)
	WarnAt *time.Time
	// TopOK: the platform confirmed them for the levels it confirms
	TopOK bool
	// Frozen, Suspect: no going up (DJ33, §12.6)
	Frozen  bool
	Suspect bool
}

// Settle is the level after a score changed (DJ30): up at once to what
// it reaches, except that a level the platform confirms waits for it
// (wait), and a frozen or suspect customer goes nowhere. Going down is
// the monthly review's (Review), never here.
func (r Rules) Settle(st State, reach int) (to int, wait bool) {
	to = max(st.Level, 1)
	if st.Frozen || st.Suspect || reach <= to {
		return to, false
	}
	for t := reach; t > to; t-- {
		if r.Levels[t-1].Confirm && !st.TopOK {
			wait = true
			continue
		}
		return t, wait
	}
	return to, wait
}

// LastRun is the day's run at or before t: scores and levels are worked
// out once a day, at the rules' hour in Manila (DJ30). A run is due when
// the last one done is before it.
func (r Rules) LastRun(t time.Time) time.Time {
	m := t.In(Manila)
	run := time.Date(m.Year(), m.Month(), m.Day(), r.Hour, 0, 0, 0, Manila)
	if m.Before(run) {
		run = run.AddDate(0, 0, -1)
	}
	return run
}

// NextReview is the first review after t: the levels are reviewed after
// the run of the first day of each month (DJ31).
func (r Rules) NextReview(t time.Time) time.Time {
	m := t.In(Manila)
	first := time.Date(m.Year(), m.Month(), 1, r.Hour, 0, 0, 0, Manila)
	if !m.Before(first) {
		first = first.AddDate(0, 1, 0)
	}
	return first
}

// Review is the monthly review of one customer at t (DJ31): a level above
// what the score reaches goes down, by MaxDown at most, once the hold
// after going up has passed and the customer was told at least NoticeDays
// before; one who would go down at the next review is told now (warnAt).
// Frozen customers keep their level; under "total" levels never go down.
func (r Rules) Review(st State, reach int, t time.Time) (to int, warnAt *time.Time) {
	to, warnAt = st.Level, st.WarnAt
	if r.Window == "total" || st.Frozen {
		return to, nil
	}
	if reach >= st.Level {
		return to, nil
	}
	told := !r.Notice || (warnAt != nil && !t.Before(warnAt.AddDate(0, 0, NoticeDays)))
	if !t.Before(st.HoldUntil) && told {
		to = max(reach, st.Level-r.MaxDown, 1)
		if to > reach {
			// still above: told now for the next one
			tt := t
			return to, &tt
		}
		return to, nil
	}
	if warnAt == nil && r.Notice && !r.NextReview(t).Before(st.HoldUntil) {
		tt := t
		warnAt = &tt
	}
	return to, warnAt
}
