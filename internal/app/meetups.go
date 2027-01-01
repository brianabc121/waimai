package app

// 活动召集 (docs/MEETUP_DESIGN.md): a customer names a time, a place and
// what for, and how many; others sign up (meetup_people.go), and at the
// deadline it is on when enough came, or called off (meetup_clock.go). The
// platform handles no money here: a fee is words only (HZ11, HZ66).
//
// Each meetup has one post (posts.meetup_id, its card the meetup's): the
// post's comments are the meetup's talk, and the post is held, read by the
// model, reported, folded and taken down as the plaza's posts are. So a
// meetup waiting for the platform is one whose post is pending, and one the
// platform took down is one whose post was removed (the clock ends it and
// tells its people).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// meetupCategories (HZ4): store is a store's alone (its 商家活动)
var meetupCategories = []string{"food", "sport", "outdoor", "hobby", "family", "learn", "festival", "charity", "hometown", "store", "other"}

const (
	meetupTitleMin    = 4
	meetupTitleMax    = 40
	meetupIntroMax    = 1000
	meetupPhotosMax   = 10 // the cover and nine more (HZ3)
	meetupPlaceMax    = 60
	meetupLineMax     = 200
	meetupFeeMax      = 60
	meetupQuestions   = 3
	meetupQuestionMax = 60
	meetupAnswerMax   = 200
	meetupNoteMax     = 200
	meetupWordsMax    = 300
	meetupGroupsMax   = 10
	meetupItemsMax    = 6 // 本店推荐 (HZ46)
	// HZ5: it starts an hour on at least and within 90 days; it lasts 30 minutes to 3 days
	meetupLeadMin   = time.Hour
	meetupAheadMax  = 90 * 24 * time.Hour
	meetupLongMin   = 30
	meetupLongMax   = 3 * 24 * 60
	meetupLongStd   = 120
	meetupCloseMin  = 30            // the deadline is at least half an hour before the start (HZ8)
	meetupCloseMax  = 7 * 24 * 60   // and at most a week before
	meetupCloseStd  = 120           // two hours before, unless the host says (HZ8)
	meetupFixedSoon = 2 * time.Hour // no moving it within two hours of its start (HZ14)
	meetupLateHours = 24            // called off within a day: 临时取消 (HZ22)
	meetupLeaveLate = 2 * time.Hour // leaving within two hours: 临时退出 (HZ18)
	// the answers to the hosts' questions are forgotten so long after (§13)
	meetupAnswersDays = 90
)

// MeetupRules are the platform's numbers for meetups (§11).
type MeetupRules struct {
	// MaxOpen meetups of one customer not over yet; PerDay a day (HZ2, HZ63)
	MaxOpen int `json:"max_open"`
	PerDay  int `json:"per_day"`
	// a new account (younger than NewbieDays, with no finished order) holds
	// NewbieOpen of NewbiePeople at most, each looked at first (HZ2)
	NewbieDays   int `json:"newbie_days"`
	NewbieOpen   int `json:"newbie_open"`
	NewbiePeople int `json:"newbie_people"`
	// MaxPeople a customer's meetup takes, StoreMaxPeople a store's (HZ7)
	MaxPeople      int `json:"max_people"`
	StoreMaxPeople int `json:"store_max_people"`
	// AgeMin: hosts and those who sign up said they are this old (HZ59)
	AgeMin int `json:"age_min"`
	// JoinsHour: one who signed up to so many in an hour asks the host for the next (HZ63)
	JoinsHour int `json:"joins_hour"`
	// SameDay: the same title and words this many times in a day are held (HZ63)
	SameDay int `json:"same_day"`
	// a host whose meetups the platform took down RemovedMax times in 90 days
	// holds none for BlockDays (HZ54 ④)
	RemovedMax int `json:"removed_max"`
	BlockDays  int `json:"block_days"`
	// BlockWords stop a meetup; HeldWords have it looked at first (HZ55, HZ57)
	BlockWords []string `json:"block_words"`
	HeldWords  []string `json:"held_words"`
	// one marked 没来 NoShowMax times in NoShowDays has their sign-ups wait
	// for the hosts for AskDays (HZ36)
	NoShowMax  int `json:"noshow_max"`
	NoShowDays int `json:"noshow_days"`
	AskDays    int `json:"ask_days"`
	// a store's (§9): StoreOpen meetups of one brand not over yet;
	// StorePostsDay of their posts to the feed a day, the brand's own beside
	// its one plaza post (HZ13); CouponsDay coupons one customer is given a
	// day for checking in (HZ47, §11: against farming them)
	StoreOpen     int `json:"store_open"`
	StorePostsDay int `json:"store_posts_day"`
	CouponsDay    int `json:"coupons_day"`
	// a meetup's group before signing up (HZ81–HZ87): one is in PreGroups
	// of them at a time without signing up, PreGroupsNew a new account;
	// told PreWarnMins before the time is up; GroupHours the hours a host
	// starts from
	PreGroups    int `json:"pre_groups"`
	PreGroupsNew int `json:"pre_groups_new"`
	PreWarnMins  int `json:"pre_warn_mins"`
	GroupHours   int `json:"group_hours"`
}

// meetupGroupHours: the hours a host picks from for those not signed up (HZ76, Q24).
var meetupGroupHours = []int{2, 6, 12, 24, 48, 72}

func defaultMeetupRules() MeetupRules {
	return MeetupRules{MaxOpen: 3, PerDay: 2, NewbieDays: 7, NewbieOpen: 1, NewbiePeople: 10, MaxPeople: 200, StoreMaxPeople: 500,
		AgeMin: 16, JoinsHour: 10, SameDay: 3, RemovedMax: 2, BlockDays: 30, NoShowMax: 3, NoShowDays: 90, AskDays: 30,
		StoreOpen: 20, StorePostsDay: 2, CouponsDay: 3, PreGroups: 5, PreGroupsNew: 1, PreWarnMins: 120, GroupHours: 24,
		// what may not be held (HZ55): money, gambling, selling people's time.
		// Words of two that everyday ones hold are said longer: "大约会有 20
		// 人" and "自带彩笔" were refused (review d70f746 B47a-25)
		BlockWords: []string{"投资理财", "理财课", "虚拟币", "加密货币", "比特币", "币圈", "炒币", "传销", "招商加盟", "代理加盟", "贷款", "网贷",
			"赌博", "博彩", "带彩头", "百家乐", "陪玩", "陪聊", "约会交友", "一对一", "色情", "援交", "包养"},
		// what is looked at first (HZ57): money changing hands, offers too good
		HeldWords: []string{"转账", "收款码", "定金", "押金", "订金", "预付", "先付", "投资", "回报", "收益", "包吃住", "包吃包住", "高薪",
			"免费旅游", "免费体检", "保健品"},
	}
}

func (r MeetupRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(r.MaxOpen, 1, 50), !in(r.PerDay, 1, 50), !in(r.NewbieDays, 0, 90), !in(r.NewbieOpen, 0, 50), !in(r.NewbiePeople, 3, 500),
		!in(r.MaxPeople, 3, 500), !in(r.StoreMaxPeople, 3, 500), !in(r.AgeMin, 13, 21), !in(r.JoinsHour, 1, 200),
		!in(r.SameDay, 2, 50), !in(r.RemovedMax, 1, 20), !in(r.BlockDays, 1, 365), len(r.BlockWords) > 500, len(r.HeldWords) > 500,
		!in(r.NoShowMax, 1, 20), !in(r.NoShowDays, 7, 365), !in(r.AskDays, 1, 365),
		!in(r.StoreOpen, 1, 200), !in(r.StorePostsDay, 0, 20), !in(r.CouponsDay, 1, 50),
		!in(r.PreGroups, 1, 50), !in(r.PreGroupsNew, 0, 50), !in(r.PreWarnMins, 10, 720), !slices.Contains(meetupGroupHours, r.GroupHours):
		return ErrValidation("a number of the meetups' rules is out of range")
	}
	for _, w := range slices.Concat(r.BlockWords, r.HeldWords) {
		if strings.TrimSpace(w) == "" || utf8.RuneCountInString(w) > 30 {
			return ErrValidation("a word is 1 to 30 characters")
		}
	}
	return nil
}

var meetupCache = struct {
	sync.Mutex
	at    time.Time
	rules MeetupRules
}{}

// meetupRules are the rules in force, read again every half minute.
func (a *App) meetupRules(ctx context.Context) (MeetupRules, error) {
	meetupCache.Lock()
	if !meetupCache.at.IsZero() && time.Since(meetupCache.at) < communityCacheFor {
		r := meetupCache.rules
		meetupCache.Unlock()
		return r, nil
	}
	meetupCache.Unlock()
	r, err := readMeetupRules(ctx, a.DB)
	if err != nil {
		return r, err
	}
	meetupCache.Lock()
	meetupCache.rules, meetupCache.at = r, time.Now()
	meetupCache.Unlock()
	return r, nil
}

func readMeetupRules(ctx context.Context, q Querier) (MeetupRules, error) {
	r := defaultMeetupRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules FROM meetup_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(raw, &r) // saved numbers over the defaults
	return r, nil
}

func (a *App) MeetupRulesOf(ctx context.Context) (MeetupRules, error) {
	return readMeetupRules(ctx, a.DB)
}

func (a *App) SaveMeetupRules(ctx context.Context, actor AdminActor, r MeetupRules) (MeetupRules, error) {
	tidy := func(ws []string) []string {
		out := []string{}
		for _, w := range ws {
			if w = strings.TrimSpace(w); w != "" && !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
		return out
	}
	r.BlockWords, r.HeldWords = tidy(r.BlockWords), tidy(r.HeldWords)
	if err := r.check(); err != nil {
		return r, err
	}
	b, _ := json.Marshal(r)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO meetup_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=$1, updated_at=now(), updated_by=$2`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "meetup.rules", "meetup_settings", 0, r)
	})
	if err != nil {
		return r, err
	}
	meetupCache.Lock()
	meetupCache.at = time.Time{}
	meetupCache.Unlock()
	return r, nil
}

// meetupMode is the platform's switch of a country (HZ62): open, stores, off.
func meetupMode(ctx context.Context, q Querier, cc string) (string, error) {
	mode := "open"
	err := q.QueryRow(ctx, `SELECT meetup_mode FROM plaza_countries WHERE country_code=upper($1)`, cc).Scan(&mode)
	if isNoRows(err) {
		return "open", nil
	}
	return mode, err
}

// MeetupCountry is one country's switch, for the platform's settings.
type MeetupCountry struct {
	Country string `json:"country"`
	Mode    string `json:"mode"`
}

func (a *App) MeetupCountries(ctx context.Context) ([]MeetupCountry, error) {
	rows, err := a.DB.Query(ctx, `SELECT country_code, meetup_mode FROM plaza_countries ORDER BY country_code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MeetupCountry, error) {
		var c MeetupCountry
		return c, r.Scan(&c.Country, &c.Mode)
	})
}

// SetMeetupCountry sets a country's switch: those there go on as they are.
func (a *App) SetMeetupCountry(ctx context.Context, actor AdminActor, cc, mode string) error {
	defer a.PlazaChanged()
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if len(cc) != 2 || !slices.Contains([]string{"open", "stores", "off"}, mode) {
		return ErrValidation("a country code and open, stores or off")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plaza_countries (country_code, meetup_mode) VALUES ($1, $2)
			ON CONFLICT (country_code) DO UPDATE SET meetup_mode=$2`, cc, mode); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "meetup.country", "plaza_countries", 0, map[string]any{"country_code": cc, "meetup_mode": mode})
	})
}

var (
	errMeetupNotFound = Err(http.StatusNotFound, "MEETUP_NOT_FOUND", "no such meetup")
	errMeetupGroups   = Err(http.StatusForbidden, "MEETUP_GROUPS_ONLY", "this meetup is for the members of some groups")
	errMeetupNotHost  = Err(http.StatusForbidden, "MEETUP_NOT_HOST", "only its host may do this")
	errMeetupOver     = Err(http.StatusConflict, "MEETUP_OVER", "the meetup is over or called off")
	errMeetupClosed   = Err(http.StatusConflict, "MEETUP_CLOSED", "sign-ups are closed")
	errMeetupStarted  = Err(http.StatusConflict, "MEETUP_STARTED", "it has started")
	errMeetupNotes    = Err(http.StatusConflict, "MEETUP_NOTES", "read what a host answers for first")
	errMeetupOff      = Err(http.StatusForbidden, "MEETUP_OFF", "meetups cannot be started here")
	errMeetupAsk      = Err(http.StatusConflict, "MEETUP_ASK_CONTACT", "do not ask for numbers or ID papers; ask anyway?")
)

func errMeetupLimit(n int, newbie bool) *Error {
	e := Err(http.StatusConflict, "MEETUP_LIMIT", fmt.Sprintf("%d meetups not over yet at most", n))
	e.Details = map[string]any{"max": n, "newbie": newbie}
	return e
}

func errMeetupBlocked(until time.Time) *Error {
	e := Err(http.StatusForbidden, "MEETUP_BLOCKED", "the platform keeps you from holding meetups for now")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until}
	}
	return e
}

func errMeetupWords(word string) *Error {
	e := Err(http.StatusUnprocessableEntity, "MEETUP_FORBIDDEN", "this kind of meetup may not be held here")
	e.Details = map[string]any{"word": word}
	return e
}

// ---- writing a meetup ----

// MeetupIn is a meetup a customer starts or changes.
type MeetupIn struct {
	Title    string      `json:"title"`
	Intro    string      `json:"intro"`
	Category string      `json:"category"`
	Photos   []PostPhoto `json:"photos"`
	StartsAt time.Time   `json:"starts_at"`
	// Minutes it lasts (HZ5)
	Minutes int `json:"minutes"`
	// PlaceKind public, store or private (HZ6); At its point on the map
	// (public, private); StoreBrand the store it is at (store), as one of its
	// brands, or StoreSlug its page's name in the mall
	PlaceKind  string  `json:"place_kind"`
	PlaceName  string  `json:"place_name"`
	PlaceLine  string  `json:"place_line"`
	At         *LatLng `json:"at"`
	StoreBrand int64   `json:"store_brand"`
	StoreSlug  string  `json:"store_slug"`
	// MinPeople: at least so many, or it is called off at the deadline (HZ21)
	MinPeople *int `json:"min_people"`
	MaxPeople int  `json:"max_people"`
	PlusMax   int  `json:"plus_max"`
	// CloseMinutes: sign-ups close so long before it starts (HZ8)
	CloseMinutes int      `json:"close_minutes"`
	Approve      bool     `json:"approve"`
	Questions    []string `json:"questions"`
	FeeKind      string   `json:"fee_kind"`
	FeeText      string   `json:"fee_text"`
	// Audience public, groups or link (HZ12); Groups the own groups of the
	// host's it is for
	Audience  string  `json:"audience"`
	Groups    []int64 `json:"groups"`
	ListShown *bool   `json:"list_shown"`
	// Checkin: those going check in on the day (HZ34); off unless said
	// (HZ69), on with a store's coupon of checking in (HZ73)
	Checkin *bool `json:"checkin"`
	// ToFeed: its post goes to the plaza's feed too (HZ13); Words the host's
	// line on it
	ToFeed bool   `json:"to_feed"`
	Words  string `json:"words"`
	Lang   string `json:"lang"`
	// NotesOK: they read what a host answers for (HZ54), asked once
	NotesOK bool `json:"notes_ok"`
	// Group: its group, for those going (HZ40); on create left out is off,
	// on edit as it is. GroupAsk: one not signed up asks to come in
	// (HZ76; left out: asks at a private place or when sign-ups wait for
	// the host, Q26); GroupHours: they stay so long unless they sign up (0:
	// the platform's default)
	Group      *bool `json:"group"`
	GroupAsk   *bool `json:"group_ask"`
	GroupHours int   `json:"group_hours"`
	// AgainOf: held again from one of the host's that is over (HZ38): who
	// went to it is told; Weeks: every week, so many weeks with this one (HZ39)
	AgainOf int64 `json:"again_of"`
	Weeks   int   `json:"weeks"`
	// series: the week of a series the clock makes (meetup_again.go)
	series *meetupWeek
	// Anyway: send it though the community's words say it may upset, or a
	// question looks like it asks for a number (HZ10), or its title reads
	// as an offer (HZ45)
	Anyway bool `json:"anyway"`
	// a store's (§9, meetup_store.go): BrandID the brand that holds it;
	// ClassID the session of a class whose seats are its sign-ups (fee
	// class, HZ50); CouponBatch a coupon of the store's given at check-in
	// (HZ47); Items goods shown on its page (HZ46); FanGroup "进店铺粉丝群"
	// once one signed up (HZ43)
	BrandID     int64   `json:"brand_id"`
	ClassID     int64   `json:"class_id"`
	CouponBatch int64   `json:"coupon_batch"`
	Items       []int64 `json:"items"`
	FanGroup    bool    `json:"fan_group"`
	// GoCode: a group order's or a store's run's link, /go/<code> (HZ53)
	GoCode string `json:"go_code"`
	// byStore: a store's, which may be a 商家活动 and a class
	byStore bool
}

// checkinOn: check-in is held (HZ69: when the host said so). A store's
// coupon of checking in has it on (HZ73), as a class has its desk's (HZ50).
func (in *MeetupIn) checkinOn() bool {
	return in.Checkin != nil && *in.Checkin || in.CouponBatch != 0 || in.FeeKind == "class"
}

// groupSet is how its group takes those not signed up (HZ76): asking at a
// private place or when sign-ups wait for the host, unless the host said
// (Q26); for the hours the host picked, else the platform's.
func (in *MeetupIn) groupSet(mr MeetupRules) (bool, int) {
	ask := in.PlaceKind == "private" || in.Approve
	if in.GroupAsk != nil {
		ask = *in.GroupAsk
	}
	hours := in.GroupHours
	if hours == 0 {
		hours = mr.GroupHours
	}
	return ask, hours
}

func (in *MeetupIn) clean() error {
	in.Title, in.Intro = strings.TrimSpace(in.Title), strings.TrimSpace(in.Intro)
	in.PlaceName, in.PlaceLine = strings.TrimSpace(in.PlaceName), strings.TrimSpace(in.PlaceLine)
	in.FeeText, in.Words = strings.TrimSpace(in.FeeText), strings.TrimSpace(in.Words)
	n := utf8.RuneCountInString
	switch {
	case n(in.Title) < meetupTitleMin || n(in.Title) > meetupTitleMax:
		return ErrValidation(fmt.Sprintf("a title is %d to %d characters", meetupTitleMin, meetupTitleMax))
	case n(in.Intro) > meetupIntroMax:
		return ErrValidation(fmt.Sprintf("the words about it are at most %d characters", meetupIntroMax))
	case !slices.Contains(meetupCategories, in.Category) || in.Category == "store" && !in.byStore:
		return ErrValidation("pick what kind of meetup it is")
	case len(in.Photos) > meetupPhotosMax:
		return ErrValidation(fmt.Sprintf("at most %d pictures", meetupPhotosMax))
	case n(in.PlaceName) > meetupPlaceMax, n(in.PlaceLine) > meetupLineMax:
		return ErrValidation("the place's name or line is too long")
	case n(in.FeeText) > meetupFeeMax:
		return ErrValidation(fmt.Sprintf("the fee is said in %d characters at most", meetupFeeMax))
	case n(in.Words) > meetupWordsMax:
		return ErrValidation(fmt.Sprintf("the words on its post are at most %d characters", meetupWordsMax))
	}
	if in.Minutes == 0 {
		in.Minutes = meetupLongStd
	}
	// a class's is as long as the class, which may be shorter (review
	// d70f746 B47b-21)
	if (in.Minutes < meetupLongMin && !(in.byStore && in.FeeKind == "class")) || in.Minutes < 1 || in.Minutes > meetupLongMax {
		return ErrValidation("a meetup lasts 30 minutes to 3 days")
	}
	if in.CloseMinutes == 0 {
		in.CloseMinutes = meetupCloseStd
	}
	if in.CloseMinutes < meetupCloseMin || in.CloseMinutes > meetupCloseMax {
		return ErrValidation("sign-ups close half an hour to a week before it starts")
	}
	in.StartsAt = in.StartsAt.Truncate(time.Minute)
	if in.Weeks == 1 {
		in.Weeks = 0
	}
	if in.Weeks < 0 || in.Weeks > meetupWeeksMax {
		return ErrValidation(fmt.Sprintf("every week for 2 to %d weeks", meetupWeeksMax))
	}
	switch in.PlaceKind {
	case "public":
		if in.PlaceName == "" {
			return ErrValidation("name the place")
		}
		fallthrough
	case "private":
		if in.At == nil || !validLatLng(*in.At) {
			return ErrValidation("put the place on the map")
		}
		if in.PlaceKind == "private" && in.PlaceLine == "" {
			return ErrValidation("write the address: those let in see it")
		}
		in.StoreBrand, in.StoreSlug = 0, ""
	case "store":
		if in.StoreSlug = strings.TrimSpace(in.StoreSlug); in.StoreBrand <= 0 && in.StoreSlug == "" {
			return ErrValidation("pick the store")
		}
		in.At = nil
	default:
		return ErrValidation("a public place, a store or a private place")
	}
	if in.MaxPeople < 3 {
		return ErrValidation("a meetup is for 3 people at least, its host counted (HZ56)")
	}
	if in.MinPeople != nil && (*in.MinPeople < 3 || *in.MinPeople > in.MaxPeople) {
		return ErrValidation("at least 3, and no more than it takes")
	}
	if in.PlusMax < 0 || in.PlusMax > 5 {
		return ErrValidation("each brings 0 to 5 friends")
	}
	if len(in.Questions) > meetupQuestions {
		return ErrValidation(fmt.Sprintf("%d questions at most", meetupQuestions))
	}
	qs := []string{}
	for _, q := range in.Questions {
		if q = strings.TrimSpace(q); q != "" {
			if n(q) > meetupQuestionMax {
				return ErrValidation(fmt.Sprintf("a question is %d characters at most", meetupQuestionMax))
			}
			qs = append(qs, q)
		}
	}
	in.Questions = qs
	switch in.FeeKind {
	case "", "free":
		in.FeeKind, in.FeeText = "free", ""
	case "aa", "pay":
		if in.FeeText == "" {
			return ErrValidation("say about how much")
		}
	case "class":
		// a store's class (HZ50): the price is the class's, read where shown
		if !in.byStore || in.ClassID <= 0 {
			return ErrValidation("a class's seats are a store's: pick its session")
		}
		in.FeeText = ""
	default:
		return ErrValidation("free, AA or paid there")
	}
	if in.FeeKind != "class" {
		in.ClassID = 0
	}
	if in.GroupHours != 0 && !slices.Contains(meetupGroupHours, in.GroupHours) {
		return ErrValidation("2, 6, 12, 24, 48 or 72 hours")
	}
	if !in.byStore {
		in.BrandID, in.ClassID, in.CouponBatch, in.Items, in.FanGroup = 0, 0, 0, nil, false
	}
	slices.Sort(in.Items)
	if in.Items = slices.Compact(in.Items); len(in.Items) > meetupItemsMax {
		return ErrValidation(fmt.Sprintf("%d goods at most", meetupItemsMax))
	}
	if in.GoCode = strings.ToLower(strings.TrimSpace(in.GoCode)); !goCodeRe.MatchString(in.GoCode) {
		return ErrValidation("a group order's link is its code")
	}
	switch in.Audience {
	case "", "public":
		in.Audience, in.Groups = "public", nil
	case "link":
		in.Groups, in.ToFeed = nil, false
	case "groups":
		in.ToFeed = false
		if len(in.Groups) == 0 || len(in.Groups) > meetupGroupsMax {
			return ErrValidation(fmt.Sprintf("pick 1 to %d of your groups", meetupGroupsMax))
		}
		slices.Sort(in.Groups)
		in.Groups = slices.Compact(in.Groups)
	default:
		return ErrValidation("public, groups or link")
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	return nil
}

// meetupText is what of a meetup is read for the community's words: all that
// anyone may read of it. The address of a private place is for those let in.
func (in *MeetupIn) text() string {
	return strings.Join(slices.Concat([]string{in.Title, in.Intro, in.PlaceName, in.placeLine(), in.FeeText, in.Words}, in.Questions), "\n")
}

// placeLine is the address line anyone may read.
func (in *MeetupIn) placeLine() string {
	if in.PlaceKind == "private" {
		return ""
	}
	return in.PlaceLine
}

// contact is the first contact the meetup's words give away. Each box is
// read by itself: a postcode that ends one and a price that starts the next
// are no phone number (review bea0966 B46…B48-2). A building's numbers from
// one to another ("1234-1236 Pasong Tamo") are none either where the place
// is said.
func (in *MeetupIn) contact(phoneOK bool) string {
	for _, s := range slices.Concat([]string{in.Title, in.Intro, in.FeeText, in.Words}, in.Questions) {
		if c := contactIn(s, phoneOK); c != "" {
			return c
		}
	}
	for _, s := range []string{in.PlaceName, in.placeLine()} {
		if c := contactIn(noStreetRange(s), phoneOK); c != "" {
			return c
		}
	}
	return ""
}

var streetRangeRe = regexp.MustCompile(`\d+\s*[-–—~～]\s*\d+`)

// noStreetRange is an address with its buildings' numbers "from-to" said by
// the first alone: two of one length, up to five digits, the second a
// little after the first. A phone number in two halves is not one: nothing
// is left out after a word of contact or an area code ("Tel 8123-8200", "02
// 8123-8200": review 1184f67 B46-2).
func noStreetRange(s string) string {
	s = halfWidth(s)
	var b strings.Builder
	at := 0
	for _, x := range streetRangeRe.FindAllStringIndex(s, -1) {
		ends := strings.FieldsFunc(s[x[0]:x[1]], func(r rune) bool { return r < '0' || r > '9' })
		if len(ends) != 2 || len(ends[0]) != len(ends[1]) || len(ends[0]) > 5 {
			continue
		}
		from, _ := strconv.Atoi(ends[0])
		to, _ := strconv.Atoi(ends[1])
		if to <= from || to-from > 200 || houseCallRe.MatchString(s[:x[0]]) || houseAskRe.MatchString(s[:x[0]]) {
			continue
		}
		b.WriteString(s[at:x[0]])
		b.WriteString(ends[0])
		at = x[1]
	}
	return b.String() + s[at:]
}

// saysAnew: the change makes the meetup say something else, or show other
// pictures: its words and pictures, not when or where it is.
func (in *MeetupIn) saysAnew(m *meetupRow, words string) bool {
	pics := make([]string, 0, len(in.Photos))
	for _, p := range in.Photos {
		pics = append(pics, p.URL)
	}
	had := make([]string, 0, len(m.Photos))
	for _, p := range m.Photos {
		had = append(had, p.URL)
	}
	return in.Title != m.Title || in.Intro != m.Intro || in.FeeText != m.FeeText || in.Words != words ||
		!slices.Equal(in.Questions, m.Questions) || !slices.Equal(pics, had)
}

// askWords: a question with these asks for what is not to be asked (HZ10)
var askWords = []string{"电话", "手机", "微信", "whatsapp", "telegram", "viber", "line号", "证件", "身份证", "护照", "住址", "地址", "phone", "passport", "address", "id card"}

func asksContact(qs []string) bool {
	for _, q := range qs {
		l := strings.ToLower(q)
		for _, w := range askWords {
			if strings.Contains(l, w) {
				return true
			}
		}
	}
	return false
}

// meetupWordsHit is the first word of a list in the text, as the
// community's words are read (normText).
func meetupWordsHit(text string, words []string) string {
	t := normText(text)
	for _, w := range words {
		if nw := normText(w); nw != "" && strings.Contains(t, nw) {
			return w
		}
	}
	return ""
}

// meetupPlace is where a meetup is: its point, its city, the clock there.
type meetupPlace struct {
	at       LatLng
	area     string
	plazaID  int64
	country  string
	name     string
	branchID int64
	brandID  int64
}

// placeOf reads where a meetup is from what the host said: a store's own
// place, or the point on the map and the city it is in.
func (a *App) placeOf(ctx context.Context, q Querier, rules CommunityRules, in *MeetupIn) (*meetupPlace, error) {
	p := &meetupPlace{name: in.PlaceName}
	if in.PlaceKind == "store" {
		if in.StoreBrand <= 0 {
			// the store picked in the mall's list: its brand's page name
			err := q.QueryRow(ctx, `SELECT id FROM brands WHERE slug=$1 AND status='active'`, in.StoreSlug).Scan(&in.StoreBrand)
			if isNoRows(err) {
				return nil, Err(http.StatusUnprocessableEntity, "MEETUP_STORE", "that store cannot be picked")
			}
			if err != nil {
				return nil, err
			}
		}
		var name string
		err := q.QueryRow(ctx, `SELECT b.id, br.id, CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END
			FROM brands br JOIN branches b ON b.id = br.branch_id
			WHERE br.id=$1 AND br.status='active' AND `+plazaStoreSQL, in.StoreBrand).Scan(&p.branchID, &p.brandID, &name)
		if isNoRows(err) {
			return nil, Err(http.StatusUnprocessableEntity, "MEETUP_STORE", "that store cannot be picked")
		}
		if err != nil {
			return nil, err
		}
		if p.name == "" {
			p.name = name
		}
		pt, area, err := branchPoint(ctx, q, p.branchID)
		if err != nil {
			return nil, err
		}
		if pt == nil {
			return nil, Err(http.StatusUnprocessableEntity, "MEETUP_STORE", "that store is not on the map")
		}
		p.at, p.area = *pt, area
		var cc string
		if err := q.QueryRow(ctx, `SELECT upper(country_code) FROM branches WHERE id=$1`, p.branchID).Scan(&cc); err != nil {
			return nil, err
		}
		p.country = cc
		if p.plazaID, err = branchPlaza(ctx, q.(pgx.Tx), p.branchID); err != nil {
			return nil, err
		}
		return p, nil
	}
	p.at = *in.At
	pl, area, err := a.plazaAt(ctx, q, rules, p.at)
	if err != nil {
		return nil, err
	}
	if pl == nil {
		return nil, errPlazaUnknown
	}
	if pl.Mode == "closed" {
		return nil, errPlazaClosedOut
	}
	if area == "" {
		area = pl.Name
	}
	p.plazaID, p.area, p.country = pl.ID, area, pl.Country
	return p, nil
}

// meetupNewbie: the account is new, as own groups say (ZQ2): younger than
// so many days and no order finished.
func meetupNewbie(r MeetupRules, w *writerState) bool {
	return !w.hasOrder && time.Since(w.joined) < time.Duration(r.NewbieDays)*24*time.Hour
}

// MeetupQuota is what the page that starts a meetup shows first.
type MeetupQuota struct {
	// Why it cannot be started now: "", gate, muted, off, paused, closed, blocked, limit
	Why          string     `json:"why,omitempty"`
	Gate         []string   `json:"gate,omitempty"`
	BlockedUntil *time.Time `json:"blocked_until,omitempty"`
	Open         int        `json:"open"`
	Max          int        `json:"max"`
	Newbie       bool       `json:"newbie"`
	MaxPeople    int        `json:"max_people"`
	NeedNotes    bool       `json:"need_notes"`
	// AgeMin is what one hosting or signing up says they are at least: the
	// platform's number for meetups, which may be above the community's
	// (review d70f746 F20-6)
	AgeMin int `json:"age_min"`
}

func (a *App) meetupQuota(ctx context.Context, q Querier, customerID int64, country string) (*MeetupQuota, *writerState, MeetupRules, error) {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, nil, mr, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, nil, mr, err
	}
	w, err := a.writer(ctx, q, customerID)
	if err != nil {
		return nil, nil, mr, err
	}
	out := &MeetupQuota{AgeMin: mr.AgeMin}
	if !w.ageOK || w.ageMin < mr.AgeMin {
		out.Gate = append(out.Gate, "age")
	}
	if !w.rulesOK {
		out.Gate = append(out.Gate, "rules")
	}
	var notes bool
	var blocked *time.Time
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM meetups WHERE customer_id=$1 AND status IN ('open', 'on') AND ends_at > now()),
			p.meetup_ok_at IS NOT NULL, p.meetup_blocked_until
		FROM community_profiles p WHERE p.customer_id=$1`, customerID).Scan(&out.Open, &notes, &blocked); err != nil {
		return nil, nil, mr, err
	}
	out.NeedNotes = !notes
	out.Newbie = meetupNewbie(mr, w)
	out.Max, out.MaxPeople = mr.MaxOpen, mr.MaxPeople
	if out.Newbie {
		out.Max, out.MaxPeople = min(mr.NewbieOpen, mr.MaxOpen), min(mr.NewbiePeople, mr.MaxPeople)
	} else if w.level(rules) != "limited" {
		// a level may give more at once (docs/USER_LEVEL_DESIGN.md §8.1): not
		// to a new account, nor to one decided against lately
		perks, _, err := levelPerks(ctx, q, customerID)
		if err != nil {
			return nil, nil, mr, err
		}
		out.Max = max(out.Max, perks.Meetups)
	}
	mode := "open"
	if country != "" {
		if mode, err = meetupMode(ctx, q, country); err != nil {
			return nil, nil, mr, err
		}
	}
	switch {
	case w.off:
		out.Why = "off"
	case rules.Paused:
		out.Why = "paused"
	case len(out.Gate) > 0:
		out.Why = "gate"
	case w.muted != nil:
		out.Why = "muted"
	case mode != "open":
		out.Why = "closed"
	case blocked != nil && blocked.After(time.Now()):
		out.Why, out.BlockedUntil = "blocked", blocked
	case out.Open >= out.Max:
		out.Why = "limit"
	}
	return out, w, mr, nil
}

// MeetupQuotaOf answers what the customer may start, in a country when it is known.
func (a *App) MeetupQuotaOf(ctx context.Context, customerID int64, country string) (*MeetupQuota, error) {
	out, _, _, err := a.meetupQuota(ctx, a.DB, customerID, strings.ToUpper(strings.TrimSpace(country)))
	return out, err
}

// SavedMeetup is a meetup just started: Status review while the platform looks at it.
type SavedMeetup struct {
	ID     int64  `json:"id"`
	Code   string `json:"code"`
	Status string `json:"status"`
	PostID int64  `json:"post_id"`
	// Feed: where a store's post went (HZ13): in, held, out
	Feed string `json:"feed,omitempty"`
}

func newMeetupCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		// the group orders' letters, none read as another (no I, L, O, 0, 1)
		c := strings.ToUpper(newGoCode())
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetups WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

// meetupGroupsOK checks the groups a meetup is for are open groups the host is in.
func meetupGroupsOK(ctx context.Context, q Querier, customerID int64, ids []int64) error {
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM chat_groups g JOIN chat_group_members m ON m.group_id = g.id
		WHERE g.id = ANY($1) AND g.status='active' AND m.customer_id=$2 AND m.left_at IS NULL`, ids, customerID).Scan(&n); err != nil {
		return err
	}
	if n != len(ids) {
		return ErrValidation("a group picked is not one you are in")
	}
	return nil
}

// meetupChecks reads a meetup's words: words that stop it, a question that
// asks for a number, the community's words; held says it waits for the
// platform, and why.
func (a *App) meetupChecks(ctx context.Context, mr MeetupRules, in *MeetupIn) (chk *TextCheck, held string, err error) {
	text := in.text()
	if w := meetupWordsHit(text, mr.BlockWords); w != "" {
		return nil, "", errMeetupWords(w)
	}
	if asksContact(in.Questions) && !in.Anyway {
		return nil, "", errMeetupAsk
	}
	// an offer is no meetup: it goes in the store's offers (HZ45)
	if in.byStore && !in.Anyway && promoRe.MatchString(in.Title+"\n"+in.Intro) {
		return nil, "", errMeetupPromo
	}
	// a store may give its own number, as on its posts
	if chk, err = a.checkText(ctx, text, in.byStore); err != nil {
		return nil, "", err
	}
	chk.Contact = in.contact(in.byStore)
	switch {
	case chk.Contact != "":
		return nil, "", errContact(chk.Contact)
	case chk.Block:
		return nil, "", errBlocked(chk.BlockRule)
	case chk.Rude && !in.Anyway:
		return nil, "", errKindness
	}
	if w := meetupWordsHit(text, mr.HeldWords); w != "" {
		chk.Held, chk.Hits = true, append(chk.Hits, w)
	}
	if chk.Held || chk.Rude {
		held = "words"
	}
	return chk, held, nil
}

// CreateMeetup is a customer starting a meetup (HZ1–HZ14): it and its post
// are written together; a new account's, or one with words looked at first,
// waits for the platform (HZ2, HZ57).
func (a *App) CreateMeetup(ctx context.Context, customerID int64, in MeetupIn, idemKey string) (*SavedMeetup, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	if time.Until(in.StartsAt) < meetupLeadMin || time.Until(in.StartsAt) > meetupAheadMax {
		return nil, ErrValidation("it starts an hour from now at the earliest, and within 90 days")
	}
	if !in.StartsAt.Add(-time.Duration(in.CloseMinutes) * time.Minute).After(time.Now()) {
		return nil, ErrValidation("its deadline would be gone already")
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	chk, held, err := a.meetupChecks(ctx, mr, &in)
	if err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedMeetup{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("meetup:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		// a post to the feed counts as the day's post; one that is not goes by the gates alone
		kind := "meetup"
		if in.ToFeed {
			kind = "post"
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, kind, 0)
		if err != nil {
			return err
		}
		place, err := a.placeOf(ctx, tx, rules, &in)
		if err != nil {
			return err
		}
		// to the feed: as a post there is, in a city customers see (HZ13)
		if in.ToFeed {
			strict, err := a.feedPlace(ctx, tx, rules, w, customerID, place.plazaID)
			if err != nil {
				return err
			}
			if strict && held == "" {
				held = "strict"
			}
		}
		quota, _, _, err := a.meetupQuota(ctx, tx, customerID, place.country)
		if err != nil {
			return err
		}
		switch quota.Why {
		case "gate":
			return errMeetupGate(quota.AgeMin, quota.Gate...)
		case "closed":
			return errMeetupOff
		case "blocked":
			return errMeetupBlocked(*quota.BlockedUntil)
		case "limit":
			// the weeks of a series its host chose to hold, made by the clock, are not held back (HZ39)
			if in.series == nil {
				return errMeetupLimit(quota.Max, quota.Newbie)
			}
		case "off":
			return errCommunityOff
		case "paused":
			return errCommunityPaused
		}
		if in.MaxPeople > quota.MaxPeople {
			return ErrValidation(fmt.Sprintf("%d people at most", quota.MaxPeople))
		}
		if quota.NeedNotes {
			if !in.NotesOK {
				return errMeetupNotes
			}
			if _, err := tx.Exec(ctx, `UPDATE community_profiles SET meetup_ok_at=now() WHERE customer_id=$1`, customerID); err != nil {
				return err
			}
		}
		var today, same int
		key := sameKey(in.Title+" "+in.Intro, postSameLeast)
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE customer_id=$1 AND coalesce(series_no, 1) = 1),
				count(*) FILTER (WHERE $2 <> '' AND customer_id=$1 AND lower(title || ' ' || intro) = lower($3))
			FROM meetups WHERE created_at > now() - interval '1 day' AND customer_id=$1`, customerID, key, in.Title+" "+in.Intro).Scan(&today, &same); err != nil {
			return err
		}
		if today >= mr.PerDay && in.series == nil {
			return errDailyLimit("meetups", mr.PerDay)
		}
		if held == "" && same >= mr.SameDay-1 {
			held = "dupe"
		}
		if held == "" && (quota.Newbie || w.level(rules) == "limited") {
			held = "prereview"
		}
		if in.Audience == "groups" {
			if err := meetupGroupsOK(ctx, tx, customerID, in.Groups); err != nil {
				return err
			}
		}
		if in.AgainOf != 0 {
			if err := againOf(ctx, tx, customerID, in.AgainOf); err != nil {
				return err
			}
		}
		if err := goCodeOK(ctx, tx, asCustomer(customerID), in.GoCode); err != nil {
			return err
		}
		media, _, err := readPhotos(ctx, tx, customerID, in.Photos)
		if err != nil {
			return err
		}
		code, err := newMeetupCode(ctx, tx)
		if err != nil {
			return err
		}
		listShown := in.ListShown == nil || *in.ListShown
		groupAsk, groupHours := in.groupSet(mr)
		photos, _ := json.Marshal(media)
		questions, _ := json.Marshal(in.Questions)
		ends := in.StartsAt.Add(time.Duration(in.Minutes) * time.Minute)
		closes := in.StartsAt.Add(-time.Duration(in.CloseMinutes) * time.Minute)
		tz := TimezoneOf(place.country, place.at[0], place.at[1])
		if err := tx.QueryRow(ctx, `INSERT INTO meetups (code, host_kind, customer_id, title, intro, lang, category, photos, starts_at, ends_at, tz,
				place_kind, place_name, place_line, lat, lng, area, plaza_id, country_code, at_branch_id, at_brand_id,
				min_people, max_people, plus_max, closes_at, approve, questions, fee_kind, fee_text, audience, list_shown, checkin, go_code,
				group_ask, group_hours)
			VALUES ($1,'customer',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,left($16, 80),nullif($17,0),$18,nullif($19,0),nullif($20,0),
				$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34) RETURNING id`,
			code, customerID, in.Title, in.Intro, in.Lang, in.Category, photos, in.StartsAt, ends, tz,
			in.PlaceKind, place.name, in.PlaceLine, place.at[0], place.at[1], place.area, place.plazaID, place.country, place.branchID, place.brandID,
			in.MinPeople, in.MaxPeople, in.PlusMax, closes, in.Approve, questions, in.FeeKind, in.FeeText, in.Audience, listShown,
			in.checkinOn(), in.GoCode, groupAsk, groupHours).Scan(&out.ID); err != nil {
			return err
		}
		out.Code = code
		for _, g := range in.Groups {
			if _, err := tx.Exec(ctx, `INSERT INTO meetup_groups (meetup_id, group_id) VALUES ($1, $2)`, out.ID, g); err != nil {
				return err
			}
		}
		// its post: where it is (a home only near it), in the feed when the host said
		status := "published"
		switch {
		case held != "":
			status = "pending"
		case a.aiReviewOn(rules):
			status = "checking"
		}
		pt := place.at
		if in.PlaceKind == "private" {
			pt[0], pt[1] = a.blurPoint(fmt.Sprintf("meetup:%d", out.ID), pt[0], pt[1])
		}
		feed := ""
		if in.ToFeed {
			feed = "in"
		}
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, customer_id, body, lang, media, status, held, plaza_id, plaza, topic,
				tag_items, same_key, lat, lng, area, cards, meetup_id)
			VALUES ('customer',$1,$2,$3,'[]',$4,$5,nullif($6,0),$7,'meetup','[]','',$8,$9,left($10, 80),$11,$12) RETURNING id`,
			customerID, in.Words, in.Lang, status, held != "", place.plazaID, feed, pt[0], pt[1], place.area,
			cardsBody([]CardRef{{K: "meetup", ID: out.ID, N: code}}), out.ID).Scan(&out.PostID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET post_id=$2 WHERE id=$1`, out.ID, out.PostID); err != nil {
			return err
		}
		if err := a.afterCustomerPost(ctx, tx, rules, out.PostID, customerID, status, held, chk); err != nil {
			return err
		}
		if err := a.meetupMade(ctx, tx, customerID, out.ID, &in); err != nil {
			return err
		}
		out.Status = "open"
		if status == "pending" {
			out.Status = "review"
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// meetupRow is a meetup as its own functions read it.
type meetupRow struct {
	ID         int64
	Code       string
	HostKind   string
	CustomerID int64
	BrandID    int64
	BranchID   int64
	Title      string
	Intro      string
	Lang       string
	Category   string
	Photos     []PostMedia
	StartsAt   time.Time
	EndsAt     time.Time
	TZ         string
	PlaceKind  string
	PlaceName  string
	PlaceLine  string
	Lat, Lng   float64
	Area       string
	PlazaID    int64
	Country    string
	AtBranchID int64
	AtBrandID  int64
	MinPeople  *int
	MaxPeople  int
	PlusMax    int
	ClosesAt   time.Time
	Approve    bool
	Questions  []string
	FeeKind    string
	FeeText    string
	Audience   string
	ListShown  bool
	Status     string
	EndWhy     string
	EndNote    string
	EndedAt    *time.Time
	LateCancel bool
	PostID     int64
	Going      int
	Interested int
	Moves      int
	Extended   bool
	Told       []string
	CreatedAt  time.Time
	Checkin    bool
	// its post's state: published, pending, checking, folded, removed…, and
	// whether the platform kept it out of the plaza
	PostStatus string
	PostOut    bool
	// GroupOn: it has its group (HZ40); AgainOf: held again from that one
	// (HZ38); SeriesID, SeriesNo: the week of its series (HZ39)
	GroupOn bool
	// GroupAsk, GroupHours: who is not signed up asks to come into it, and
	// stays so long (HZ76)
	GroupAsk   bool
	GroupHours int
	AgainOf    int64
	SeriesID   int64
	SeriesNo   int
	// a store's (§9): the class's session (HZ50), the coupon of check-in
	// (HZ47), the goods shown (HZ46), "进店铺粉丝群" (HZ43); a group
	// order's link (HZ53)
	ClassID     int64
	CouponBatch int64
	Items       []int64
	FanGroup    bool
	GoCode      string
}

const meetupCols = `m.id, m.code, m.host_kind, coalesce(m.customer_id, 0), coalesce(m.brand_id, 0), coalesce(m.branch_id, 0),
	m.title, m.intro, m.lang, m.category, m.photos, m.starts_at, m.ends_at, m.tz, m.place_kind, m.place_name, m.place_line,
	m.lat, m.lng, m.area, coalesce(m.plaza_id, 0), m.country_code, coalesce(m.at_branch_id, 0), coalesce(m.at_brand_id, 0),
	m.min_people, m.max_people, m.plus_max, m.closes_at, m.approve, m.questions, m.fee_kind, m.fee_text, m.audience, m.list_shown,
	m.status, m.end_why, m.end_note, m.ended_at, m.late_cancel, coalesce(m.post_id, 0), m.going, m.interested, m.moves, m.extended,
	m.told, m.created_at, m.checkin, coalesce(p.status, 'deleted'), coalesce(p.plaza = 'out', false),
	m.group_on, coalesce(m.again_of, 0), coalesce(m.series_id, 0), coalesce(m.series_no, 0),
	coalesce(m.class_id, 0), coalesce(m.coupon_batch_id, 0), m.items, m.fan_group, m.go_code, m.group_ask, m.group_hours`

const meetupFrom = ` FROM meetups m LEFT JOIN posts p ON p.id = m.post_id`

func scanMeetup(r pgx.CollectableRow) (*meetupRow, error) {
	m := &meetupRow{}
	var photos, questions []byte
	if err := r.Scan(&m.ID, &m.Code, &m.HostKind, &m.CustomerID, &m.BrandID, &m.BranchID, &m.Title, &m.Intro, &m.Lang, &m.Category, &photos,
		&m.StartsAt, &m.EndsAt, &m.TZ, &m.PlaceKind, &m.PlaceName, &m.PlaceLine, &m.Lat, &m.Lng, &m.Area, &m.PlazaID, &m.Country,
		&m.AtBranchID, &m.AtBrandID, &m.MinPeople, &m.MaxPeople, &m.PlusMax, &m.ClosesAt, &m.Approve, &questions, &m.FeeKind, &m.FeeText,
		&m.Audience, &m.ListShown, &m.Status, &m.EndWhy, &m.EndNote, &m.EndedAt, &m.LateCancel, &m.PostID, &m.Going, &m.Interested,
		&m.Moves, &m.Extended, &m.Told, &m.CreatedAt, &m.Checkin, &m.PostStatus, &m.PostOut,
		&m.GroupOn, &m.AgainOf, &m.SeriesID, &m.SeriesNo, &m.ClassID, &m.CouponBatch, &m.Items, &m.FanGroup, &m.GoCode,
		&m.GroupAsk, &m.GroupHours); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(photos, &m.Photos)
	_ = json.Unmarshal(questions, &m.Questions)
	if m.Photos == nil {
		m.Photos = []PostMedia{}
	}
	if m.Questions == nil {
		m.Questions = []string{}
	}
	return m, nil
}

// loadMeetup reads a meetup; lock holds it for the transaction.
func loadMeetup(ctx context.Context, q Querier, id int64, lock bool) (*meetupRow, error) {
	return meetupWhere(ctx, q, `m.id=$1`, id, lock)
}

func meetupWhere(ctx context.Context, q Querier, where string, arg any, lock bool) (*meetupRow, error) {
	sql := `SELECT ` + meetupCols + meetupFrom + ` WHERE ` + where
	if lock {
		sql += ` FOR UPDATE OF m`
	}
	rows, err := q.Query(ctx, sql, arg)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanMeetup)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errMeetupNotFound
	}
	return list[0], nil
}

// live: open or on and not over
func (m *meetupRow) live() bool {
	return (m.Status == "open" || m.Status == "on") && m.EndsAt.After(time.Now())
}

// review: its post waits for the platform
func (m *meetupRow) review() bool { return m.PostStatus == "pending" }

// signing: sign-ups are taken now
func (m *meetupRow) signing() bool {
	return m.live() && m.ClosesAt.After(time.Now()) && m.PostStatus == "published"
}

// signedUp: anyone besides the host is going, waiting for the host or for a place
func (m *meetupRow) signedUp(ctx context.Context, q Querier) (bool, error) {
	var any bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetup_people WHERE meetup_id=$1 AND status IN ('going', 'pending', 'wait'))`, m.ID).Scan(&any)
	return any, err
}

// meetupHost is who acts as a meetup's host: a customer, or a store for
// its brands (its staff who may write its posts, HZ44).
type meetupHost struct {
	customerID int64
	branchID   int64
	userID     int64
}

func asCustomer(id int64) meetupHost { return meetupHost{customerID: id} }
func asStore(branchID, userID int64) meetupHost {
	return meetupHost{branchID: branchID, userID: userID}
}

// hosts: the meetup is theirs.
func (h meetupHost) hosts(m *meetupRow) bool {
	if h.branchID != 0 {
		return m.HostKind == "brand" && m.BranchID == h.branchID
	}
	return h.customerID != 0 && m.HostKind == "customer" && m.CustomerID == h.customerID
}

// hostMeetup loads a meetup of the host's own, locked, still to come.
func hostMeetup(ctx context.Context, tx pgx.Tx, h meetupHost, id int64) (*meetupRow, error) {
	m, err := loadMeetup(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if !h.hosts(m) {
		return nil, errMeetupNotHost
	}
	if !m.live() || m.PostStatus == "removed" || m.PostStatus == "deleted" {
		return nil, errMeetupOver
	}
	return m, nil
}

var audienceWidth = map[string]int{"groups": 0, "link": 1, "public": 2}

// EditMeetup changes a meetup of the customer's (HZ14): anything while
// nobody signed up; after, what does not take back what was promised, and
// the time or the place twice at most, each move told to everyone in it (HZ20).
func (a *App) EditMeetup(ctx context.Context, customerID, id int64, in MeetupIn) error {
	return a.editMeetup(ctx, asCustomer(customerID), id, in)
}

func (a *App) editMeetup(ctx context.Context, h meetupHost, id int64, in MeetupIn) error {
	// a store's: as one of its brands, a class's held as its session (HZ50)
	if h.branchID != 0 {
		m, err := loadMeetup(ctx, a.DB, id, false)
		if err != nil {
			return err
		}
		if !h.hosts(m) {
			return errMeetupNotHost
		}
		if err := a.storeMeetupIn(ctx, a.DB, h.branchID, m, &in); err != nil {
			return err
		}
	}
	if err := in.clean(); err != nil {
		return err
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	chk, held, err := a.meetupChecks(ctx, mr, &in)
	if err != nil {
		return err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	if rules.Paused {
		return errCommunityPaused
	}
	var moved bool
	var grew int
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time to the feed, as when it is made: so many a day
		if h.branchID != 0 && in.ToFeed {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, h.branchID); err != nil {
				return err
			}
		}
		m, err := hostMeetup(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if in.ClassID != m.ClassID {
			return Err(http.StatusConflict, "MEETUP_FIXED", "a class's meetup stays its session's")
		}
		if !m.StartsAt.After(time.Now()) {
			return errMeetupStarted
		}
		taken, err := m.signedUp(ctx, tx)
		if err != nil {
			return err
		}
		place, err := a.placeOf(ctx, tx, rules, &in)
		if err != nil {
			return err
		}
		ends := in.StartsAt.Add(time.Duration(in.Minutes) * time.Minute)
		// a class's when it starts (closes; review d70f746 B47a-13)
		closes := in.closes()
		most := mr.StoreMaxPeople
		var words, plaza string
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(body), ''), coalesce(max(plaza), 'out') FROM posts WHERE id=$1`, m.PostID).Scan(&words, &plaza); err != nil {
			return err
		}
		// it says something new: its words and pictures, or the place everyone reads the name of
		said := in.saysAnew(m, words)
		again := said || in.PlaceKind != "private" && (place.name != m.PlaceName || in.PlaceLine != m.PlaceLine)
		if h.branchID != 0 {
			if err := storeMeetupPlace(h.branchID, &in, place); err != nil {
				return err
			}
		} else {
			quota, w, _, err := a.meetupQuota(ctx, tx, h.customerID, place.country)
			if err != nil {
				return err
			}
			most = quota.MaxPeople
			// kept from writing, or their community switched off: they may
			// still say it moved, nothing else anew (HZ1)
			switch {
			case said && w.off:
				return errCommunityOff
			case said && w.muted != nil:
				return errMuted(*w.muted)
			}
			// looked at first again, as a new one of theirs is (HZ2)
			if held == "" && again && (quota.Newbie || w.level(rules) == "limited") {
				held = "prereview"
			}
			// sent to the feed now, it is a post of the day (HZ13)
			if in.ToFeed && in.Audience == "public" && plaza == "" {
				if _, _, err := a.mayWrite(ctx, tx, h.customerID, "post", 0); err != nil {
					return err
				}
				strict, err := a.feedPlace(ctx, tx, rules, w, h.customerID, place.plazaID)
				if err != nil {
					return err
				}
				if strict && held == "" {
					held = "strict"
				}
			}
		}
		if in.MaxPeople > most {
			return ErrValidation(fmt.Sprintf("%d people at most", most))
		}
		timeMoved := !in.StartsAt.Equal(m.StartsAt) || !ends.Equal(m.EndsAt)
		// a start seen already is kept: search engines are told it was
		// rescheduled, and from when (HZ67); the last five
		startMoved := !in.StartsAt.Equal(m.StartsAt) && m.PostStatus == "published"
		placeMoved := in.PlaceKind != m.PlaceKind || place.name != m.PlaceName || in.PlaceLine != m.PlaceLine ||
			metresBetween(place.at, LatLng{m.Lat, m.Lng}) > 50 || place.branchID != m.AtBranchID
		if timeMoved && (time.Until(in.StartsAt) < meetupLeadMin || time.Until(in.StartsAt) > meetupAheadMax) {
			return ErrValidation("it starts an hour from now at the earliest, and within 90 days")
		}
		moves := m.Moves
		// narrower is refused from the start: it was seen by more already, and
		// its link went out with it (HZ12)
		if audienceWidth[in.Audience] < audienceWidth[m.Audience] {
			return Err(http.StatusConflict, "MEETUP_NARROWER", "who sees it can only get wider")
		}
		if taken {
			switch {
			case in.Category != m.Category, in.PlaceKind != m.PlaceKind, in.PlusMax != m.PlusMax:
				return Err(http.StatusConflict, "MEETUP_FIXED", "what it is, the kind of place and the friends cannot change once people signed up")
			case in.MaxPeople < m.MaxPeople:
				return Err(http.StatusConflict, "MEETUP_FEWER", "it can only take more people now")
			case in.MinPeople != nil && (m.MinPeople == nil || *in.MinPeople > *m.MinPeople):
				return Err(http.StatusConflict, "MEETUP_MORE_NEEDED", "it can only need fewer people now")
			case !closes.Equal(m.ClosesAt) && closes.Before(m.ClosesAt):
				return Err(http.StatusConflict, "MEETUP_EARLIER", "its deadline can only be put off now")
			}
			if timeMoved || placeMoved {
				if time.Until(m.StartsAt) < meetupFixedSoon {
					return Err(http.StatusConflict, "MEETUP_TOO_LATE", "its time and place cannot change within two hours of its start")
				}
				if m.Moves >= 2 {
					return Err(http.StatusConflict, "MEETUP_MOVES", "its time and place were changed twice already")
				}
				moves++
				moved = true
			}
		}
		if !closes.After(time.Now()) && !closes.Equal(m.ClosesAt) {
			return ErrValidation("its deadline would be gone already")
		}
		if in.Audience == "groups" {
			if err := a.hostGroupsOK(ctx, tx, h, m.BrandID, in.Groups); err != nil {
				return err
			}
			// a group it went to stays: those in it got its card (HZ12; review
			// d70f746 B47a-37). One closed since, or its host left, may go
			if m.Audience == "groups" {
				var gone bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetup_groups x JOIN chat_groups g ON g.id = x.group_id AND g.status = 'active'
					WHERE x.meetup_id=$1 AND x.group_id <> ALL($2)
						AND ($3::bigint = 0 OR EXISTS (SELECT 1 FROM chat_group_members y WHERE y.group_id = g.id AND y.customer_id = $3 AND y.left_at IS NULL)))`,
					id, in.Groups, h.customerID).Scan(&gone); err != nil {
					return err
				}
				if gone {
					return Err(http.StatusConflict, "MEETUP_NARROWER", "who sees it can only get wider")
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM meetup_groups WHERE meetup_id=$1`, id); err != nil {
				return err
			}
			for _, g := range in.Groups {
				if _, err := tx.Exec(ctx, `INSERT INTO meetup_groups (meetup_id, group_id) VALUES ($1, $2)`, id, g); err != nil {
					return err
				}
			}
		} else if _, err := tx.Exec(ctx, `DELETE FROM meetup_groups WHERE meetup_id=$1`, id); err != nil {
			return err
		}
		// what hangs on it is read when it is hung: a group order closed or a
		// coupon stopped since holds up no other change (review d70f746
		// B47a-35, B47b-12)
		hung := in
		if hung.GoCode == m.GoCode {
			hung.GoCode = ""
		}
		if hung.CouponBatch == m.CouponBatch {
			hung.CouponBatch = 0
		}
		hung.FanGroup = hung.FanGroup && !m.FanGroup
		hung.Items = slices.DeleteFunc(slices.Clone(in.Items), func(x int64) bool { return slices.Contains(m.Items, x) })
		if err := a.meetupExtrasOK(ctx, tx, h, m.BrandID, &hung); err != nil {
			return err
		}
		media, err := a.hostPhotos(ctx, tx, h, in.Photos)
		if err != nil {
			return err
		}
		photos, _ := json.Marshal(media)
		questions, _ := json.Marshal(in.Questions)
		listShown := in.ListShown == nil || *in.ListShown
		tz := TimezoneOf(place.country, place.at[0], place.at[1])
		// check-in as it was unless said (HZ69); a coupon of checking in keeps it on (HZ73)
		checkin := m.Checkin
		if in.Checkin != nil {
			checkin = *in.Checkin
		}
		checkin = checkin || in.CouponBatch != 0 || in.FeeKind == "class"
		if m.Checkin && !checkin {
			if err := checkinMayStop(ctx, tx, m.ID); err != nil {
				return err
			}
		}
		groupAsk, groupHours := m.GroupAsk, m.GroupHours
		if in.GroupAsk != nil {
			groupAsk = *in.GroupAsk
		}
		if in.GroupHours != 0 {
			groupHours = in.GroupHours
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET title=$2, intro=$3, lang=$4, category=$5, photos=$6, starts_at=$7, ends_at=$8, tz=$9,
				place_kind=$10, place_name=$11, place_line=$12, lat=$13, lng=$14, area=left($15, 80), plaza_id=nullif($16,0), country_code=$17,
				at_branch_id=nullif($18,0), at_brand_id=nullif($19,0), min_people=$20, max_people=$21, plus_max=$22, closes_at=$23,
				approve=$24, questions=$25, fee_kind=$26, fee_text=$27, audience=$28, list_shown=$29, moves=$30,
				told = array_remove(CASE WHEN $31 THEN array_remove(array_remove(told, 'eve'), 'soon') ELSE told END, CASE WHEN $41 THEN 'closed' END),
				min_own = CASE WHEN min_people IS DISTINCT FROM $20 THEN NULL ELSE min_own END,
				checkin = $32, group_ask = $39, group_hours = $40,
				was_starts = CASE WHEN $33 THEN (was_starts || $34::timestamptz)[greatest(1, cardinality(was_starts) - 3):] ELSE was_starts END,
				go_code=$35, coupon_batch_id=nullif($36, 0), items=coalesce($37::bigint[], '{}'), fan_group=$38, updated_at=now()
			WHERE id=$1`, id, in.Title, in.Intro, in.Lang, in.Category, photos, in.StartsAt, ends, tz,
			in.PlaceKind, place.name, in.PlaceLine, place.at[0], place.at[1], place.area, place.plazaID, place.country,
			place.branchID, place.brandID, in.MinPeople, in.MaxPeople, in.PlusMax, closes,
			in.Approve, questions, in.FeeKind, in.FeeText, in.Audience, listShown, moves, timeMoved, checkin,
			startMoved, m.StartsAt, in.GoCode, in.CouponBatch, in.Items, in.FanGroup, groupAsk, groupHours,
			// sign-ups open again: their new deadline is one to come (review d70f746 B47a-14)
			closes.After(time.Now())); err != nil {
			return err
		}
		// its post follows: the place, the feed (once there it stays), its words held when they need a look
		pt := place.at
		if in.PlaceKind == "private" {
			pt[0], pt[1] = a.blurPoint(fmt.Sprintf("meetup:%d", id), pt[0], pt[1])
		}
		// a customer's goes to the feed with the post; a store's as its brand's own (HZ13)
		feedNow := in.ToFeed && in.Audience == "public"
		if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, lang=$3, lat=$4, lng=$5, area=left($6, 80), plaza_id=nullif($7,0), edited_at=now(),
				tr = CASE WHEN body = $2 AND lang = $3 THEN tr ELSE '{}' END,
				feed_at = CASE WHEN $8 AND plaza = '' THEN now() ELSE feed_at END,
				plaza = CASE WHEN $8 AND plaza = '' THEN 'in' ELSE plaza END
			WHERE id=$1`, m.PostID, in.Words, in.Lang, pt[0], pt[1], place.area, place.plazaID, feedNow && h.branchID == 0); err != nil {
			return err
		}
		// said something else: what it reached as it was, and what it was
		// translated to, went with that (review d70f746 B47a-24)
		if said {
			if err := heatEdited(ctx, tx, m.PostID); err != nil {
				return err
			}
		}
		if h.branchID != 0 {
			if feedNow && m.PostID != 0 {
				if _, err := a.meetupToPlaza(ctx, tx, rules, mr, m.PostID, h.branchID, m.BrandID, place.plazaID); err != nil {
					return err
				}
			}
			// a store's words go out and are read after, as its posts are
			if again || chk.Held || chk.Rude {
				if err := a.afterStorePost(ctx, tx, rules, m.PostID, h.branchID, chk); err != nil {
					return err
				}
			}
		} else if err := a.meetupReread(ctx, tx, rules, m, held, again, chk); err != nil {
			return err
		}
		if moved {
			if _, err := tx.Exec(ctx, `UPDATE meetup_people SET moved_ok=NULL, updated_at=now() WHERE meetup_id=$1 AND status='going'`, id); err != nil {
				return err
			}
			if err := tellMeetup(ctx, tx, id, []string{"going", "pending", "wait"}, "meetup.moved", "活动改了时间或地点：%s，还去吗？",
				"The meetup moved: %s. Still going?"); err != nil {
				return err
			}
		}
		if in.Group != nil && *in.Group != m.GroupOn {
			if *in.Group {
				err = a.openMeetupGroup(ctx, tx, m, h.userID)
			} else {
				err = a.closeMeetupGroup(ctx, tx, m, h.userID)
			}
			if err != nil {
				return err
			}
		}
		grew = in.MaxPeople - m.MaxPeople
		if grew > 0 {
			return a.fillPlaces(ctx, tx, id)
		}
		return nil
	})
	return err
}

// feedPlace checks a customer's meetup may go to the feed of its city now, as
// a post there may (HZ13): a city customers see; strict says it waits for the
// platform first.
func (a *App) feedPlace(ctx context.Context, tx pgx.Tx, rules CommunityRules, w *writerState, customerID, plazaID int64) (strict bool, err error) {
	pl, err := loadPlaza(ctx, tx, plazaID)
	if err != nil {
		return false, err
	}
	if !pl.shown(rules) {
		return false, errPlazaClosedOut
	}
	pc, err := a.checkPlace(ctx, tx, rules, w, customerID, pl, "post", true)
	if err != nil {
		return false, err
	}
	return pc.held, nil
}

// meetupReread is a customer's meetup changed being looked at again as a new
// one is (HZ2, HZ3, HZ57): held for the platform when held says why, else
// read by the model once more when it says something new (again). One folded
// stays folded, one waiting for the platform waits.
func (a *App) meetupReread(ctx context.Context, tx pgx.Tx, rules CommunityRules, m *meetupRow, held string, again bool, chk *TextCheck) error {
	out := m.PostStatus == "published" || m.PostStatus == "checking"
	status := m.PostStatus
	switch {
	case held != "" && out:
		status = "pending"
	case !again || !out && status != "pending":
		return nil
	case out && a.aiReviewOn(rules):
		status = "checking"
	}
	if status != m.PostStatus {
		if _, err := tx.Exec(ctx, `UPDATE posts SET status=$2, held=$3 WHERE id=$1`, m.PostID, status, status == "pending"); err != nil {
			return err
		}
	}
	if held == "" && status == "pending" {
		// waiting already: the case there is stays, the model reads it as it is now
		if a.aiReviewOn(rules) {
			return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "post", ID: m.PostID})
		}
		return nil
	}
	return a.afterCustomerPost(ctx, tx, rules, m.PostID, m.CustomerID, status, held, chk)
}

// CancelMeetup is its host calling it off (HZ22): with a reason everyone in
// it reads; within a day of its start it is a late one on the host's record.
func (a *App) CancelMeetup(ctx context.Context, customerID, id int64, note string) error {
	return a.cancelMeetup(ctx, asCustomer(customerID), id, note)
}

func (a *App) cancelMeetup(ctx context.Context, h meetupHost, id int64, note string) error {
	note = strings.TrimSpace(note)
	if note == "" || utf8.RuneCountInString(note) > meetupNoteMax {
		return ErrValidation(fmt.Sprintf("say why, in %d characters at most", meetupNoteMax))
	}
	// everyone who opens the meetup reads it: held to the words of its intro
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	if w := meetupWordsHit(note, mr.BlockWords); w != "" {
		return errMeetupWords(w)
	}
	chk, err := a.checkText(ctx, note, h.branchID != 0)
	if err != nil {
		return err
	}
	switch {
	case chk.Contact != "":
		return errContact(chk.Contact)
	case chk.Block:
		return errBlocked(chk.BlockRule)
	}
	if w := meetupWordsHit(note, mr.HeldWords); w != "" {
		chk.Held, chk.Hits = true, append(chk.Hits, w)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostMeetup(ctx, tx, h, id)
		if err != nil {
			return err
		}
		// a class's: the session is called off on the timetable, its seats
		// with it, as any class's (HZ52)
		if m.ClassID != 0 {
			return errMeetupClassOff
		}
		if len(chk.Hits) > 0 && (chk.Held || chk.Rude) {
			// said to all the same, and read by the platform after
			if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: m.PostID, CustomerID: h.customerID, BranchID: h.branchID, Source: "words",
				Priority: 2, Words: chk.Hits}); err != nil {
				return err
			}
		}
		late := time.Until(m.StartsAt) < meetupLateHours*time.Hour
		if _, err := tx.Exec(ctx, `UPDATE meetups SET status='cancelled', end_why='host', end_note=$2, ended_at=now(), late_cancel=$3, updated_at=now()
			WHERE id=$1`, id, note, late); err != nil {
			return err
		}
		if err := a.meetupGroupOff(ctx, tx, id, false); err != nil {
			return err
		}
		return tellMeetup(ctx, tx, id, []string{"going", "pending", "wait", "interested"}, "meetup.cancelled", "活动取消了：%s",
			"The meetup was called off: %s")
	})
}

// GoAnyway is "就这些人，去！" (HZ21): those signed up are enough, it is on now.
func (a *App) GoAnyway(ctx context.Context, customerID, id int64) error {
	return a.goAnyway(ctx, asCustomer(customerID), id)
}

func (a *App) goAnyway(ctx context.Context, h meetupHost, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostMeetup(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if m.Status != "open" {
			return Err(http.StatusConflict, "MEETUP_ON", "it is on already")
		}
		// three at least, the host one of them: a store's staff is (HZ56)
		if need := map[string]int{"customer": 3, "brand": 2}[m.HostKind]; m.Going < need {
			return Err(http.StatusConflict, "MEETUP_TOO_FEW", "a meetup is for 3 people at least")
		}
		// the fewest is those going now (HZ21), and the host's own is kept for
		// the weeks after (review d70f746 B47a-27). None asked for, none said;
		// nor of a store's two, a fewest being three at least (review bea0966
		// B46…B48-5: it was on and still said one more was needed)
		if _, err := tx.Exec(ctx, `UPDATE meetups SET status='on', min_own = coalesce(min_own, min_people),
				min_people = CASE WHEN min_people IS NOT NULL AND going >= 3 THEN least(min_people, going) END, updated_at=now()
			WHERE id=$1`, id); err != nil {
			return err
		}
		return tellMeetup(ctx, tx, id, []string{"going", "interested"}, "meetup.on", "人凑齐了：%s", "It is on: %s")
	})
}

// ExtendMeetup puts the deadline off, once, to half an hour before the start at the latest (HZ21).
func (a *App) ExtendMeetup(ctx context.Context, customerID, id int64, closesAt time.Time) error {
	return a.extendMeetup(ctx, asCustomer(customerID), id, closesAt)
}

func (a *App) extendMeetup(ctx context.Context, h meetupHost, id int64, closesAt time.Time) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostMeetup(ctx, tx, h, id)
		if err != nil {
			return err
		}
		switch {
		case m.ClassID != 0:
			return Err(http.StatusConflict, "MEETUP_CLASS", "a class's seats are taken until it starts")
		case m.Extended:
			return Err(http.StatusConflict, "MEETUP_EXTENDED", "its deadline was put off once already")
		case !closesAt.After(m.ClosesAt), closesAt.After(m.StartsAt.Add(-meetupCloseMin * time.Minute)):
			return ErrValidation("a later deadline, half an hour before it starts at the latest")
		}
		_, err = tx.Exec(ctx, `UPDATE meetups SET closes_at=$2, extended=true, told=array_remove(told, 'closed'), updated_at=now() WHERE id=$1`,
			id, closesAt.Truncate(time.Minute))
		return err
	})
}

// NewMeetupLink gives a meetup only for whoever has its link a new one:
// the old one stops at once (HZ32).
func (a *App) NewMeetupLink(ctx context.Context, customerID, id int64) (string, error) {
	return a.newMeetupLink(ctx, asCustomer(customerID), id)
}

func (a *App) newMeetupLink(ctx context.Context, h meetupHost, id int64) (string, error) {
	var code string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := hostMeetup(ctx, tx, h, id)
		if err != nil {
			return err
		}
		if m.Audience != "link" {
			return Err(http.StatusConflict, "MEETUP_NOT_LINK", "only a meetup for those with its link has its link changed")
		}
		if code, err = newMeetupCode(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET code=$2, updated_at=now() WHERE id=$1`, id, code); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE posts SET cards=$2 WHERE id=$1`, m.PostID, cardsBody([]CardRef{{K: "meetup", ID: id, N: code}}))
		return err
	})
	return code, err
}

// ---- telling people ----

// meetupWhen is a meetup's start in its own clock: "12月26日 15:00".
func meetupWhen(t time.Time, tz string) string {
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		t = t.In(loc)
	}
	return fmt.Sprintf("%d月%d日 %s", t.Month(), t.Day(), t.Format("15:04"))
}

// tellMeetup leaves a message about a meetup for those in it in these
// states and for the customers named, and for its host when the key is one
// hosts are told of; the title of the meetup fills the words in. Reminders
// are 3 a day at most for one meetup (HZ23).
func tellMeetup(ctx context.Context, tx pgx.Tx, id int64, states []string, key, zh, en string, to ...int64) error {
	return tellMeetupWith(ctx, tx, id, states, key, zh, en, nil, to...)
}

// tellMeetupWith is tellMeetup with more for the message's words (the rule
// a meetup taken down broke). The pages say the time in the reader's
// language from at and tz; when is the Chinese and English of it.
func tellMeetupWith(ctx context.Context, tx pgx.Tx, id int64, states []string, key, zh, en string, more map[string]string, to ...int64) error {
	var title, code, tz string
	var starts time.Time
	var host int64
	if err := tx.QueryRow(ctx, `SELECT title, code, tz, starts_at, coalesce(customer_id, 0) FROM meetups WHERE id=$1`, id).
		Scan(&title, &code, &tz, &starts, &host); err != nil {
		return err
	}
	ids := slices.Clone(to)
	if len(states) > 0 {
		rows, err := tx.Query(ctx, `SELECT customer_id FROM meetup_people WHERE meetup_id=$1 AND status = ANY($2) ORDER BY customer_id`, id, states)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		ids = append(ids, list...)
	}
	// the host hears when it is on, off for too few, taken down, and the reminders
	if host != 0 && slices.Contains(meetupHostKeys, key) && !slices.Contains(ids, host) {
		ids = append(ids, host)
	}
	when := meetupWhen(starts, tz)
	for _, c := range ids {
		if c == 0 {
			continue
		}
		if slices.Contains(meetupSoftKeys, key) {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND link=$2 AND msg_key = ANY($3)
				AND created_at > now() - interval '1 day'`, c, "/events/"+code, meetupSoftKeys).Scan(&n); err != nil {
				return err
			}
			if n >= meetupSoftDay {
				continue
			}
		}
		args := map[string]string{"title": title, "when": when, "at": starts.UTC().Format(time.RFC3339), "tz": tz}
		for k, v := range more {
			args[k] = v
		}
		if err := tell(ctx, tx, c, Message{Kind: "community", Title: fmt.Sprintf(zh, title), TitleEn: fmt.Sprintf(en, title),
			Body: when, BodyEn: when, Link: "/events/" + code, Key: key, Args: args}); err != nil {
			return err
		}
	}
	return nil
}

var (
	// meetupHostKeys are told to its host too
	meetupHostKeys = []string{"meetup.on", "meetup.few_off", "meetup.nobody", "meetup.unread", "meetup.removed", "meetup.eve", "meetup.soon", "meetup.after"}
	// meetupSoftKeys are the reminders, meetupSoftDay of them a day for one meetup (HZ23)
	meetupSoftKeys = []string{"meetup.few", "meetup.eve", "meetup.soon", "meetup.on"}
)

const meetupSoftDay = 3
