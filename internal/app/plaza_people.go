package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// A customer's page and who may see it, blocking, the stores they hide, the
// name they go by and closing the account (docs/FEED_PLAZA_DESIGN.md §8.5,
// §9). A page shows posts within what its owner allows (Q14, Q15); a post
// already in the plaza is shown there as it is.

const (
	personPageSize = 30
	// nameEveryDays: a name is changed once in this many days (§9.3)
	nameEveryDays = 7
	personStores  = 10
)

var errPersonNotFound = Err(http.StatusNotFound, "PERSON_NOT_FOUND", "no such page")

// PersonPage is a customer's page (§9.1), with the cover and the line about
// themselves (docs/PROFILE_MOMENTS_DESIGN.md §6).
type PersonPage struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	Avatar bool   `json:"avatar"`
	// Lv: their level, where others may see it (DJ37); never more of it
	Lv    int    `json:"lv,omitempty"`
	City  string `json:"city,omitempty"`
	Bio   string `json:"bio,omitempty"`
	Cover string `json:"cover,omitempty"`
	Posts int    `json:"posts"`
	Likes int    `json:"likes"`
	// Selling: what they have up in the market (docs/SECONDHAND_JOBS_DESIGN.md §13)
	Selling int `json:"selling"`
	// Hidden: "TA 没有公开主页" (only their name and picture, the cover and the line)
	Hidden bool `json:"hidden"`
	// Visibility is the owner's choice, told to the owner and as "最近 30 天" to others
	Visibility string     `json:"visibility"`
	Stores     []PostFace `json:"stores"`
	Grid       []FeedPost `json:"grid"`
	More       bool       `json:"more"`
	Mine       bool       `json:"mine,omitempty"`
	// Blocked: the reader blocked them
	Blocked bool `json:"blocked,omitempty"`
	// Follow: the numbers under their name and the follow button
	// (docs/FOLLOW_DESIGN.md GS15, GS48); nil on a page that is not public
	Follow *PersonFollow `json:"follow,omitempty"`
	// DM: whether the reader may write to them in private, as on their card:
	// the two follow each other, or are in a group together (GS48)
	DM *PersonDM `json:"dm,omitempty"`
	// Ops: an account of the platform says so at the top of its page,
	// whatever its label shows (docs/OPS_API_DESIGN.md YY12a, YY13)
	Ops *OpsProfile `json:"ops,omitempty"`
}

// PersonPageOf is a customer's page as the reader may see it.
func (a *App) PersonPageOf(ctx context.Context, v PostViewer, handle string, offset int) (*PersonPage, error) {
	if offset < 0 || offset > 3000 {
		return nil, ErrValidation("offset out of range")
	}
	s, err := a.seePerson(ctx, v, handle)
	if err != nil {
		return nil, err
	}
	out := &PersonPage{Handle: handle, Name: s.face.Name, Avatar: s.face.Avatar, Lv: s.face.Lv, Bio: s.bio, Cover: s.cover, Visibility: s.vis,
		Stores: []PostFace{}, Grid: []FeedPost{}, Mine: s.mine, Blocked: s.blocked}
	if out.Ops, err = opsProfileOf(ctx, a.DB, s); err != nil {
		return nil, err
	}
	if s.hidden {
		out.Hidden, out.Visibility = true, ""
		return out, nil
	}
	id := s.id
	if out.Follow, err = a.personFollow(ctx, v, s); err != nil {
		return nil, err
	}
	if v.CustomerID != 0 && !s.mine && !s.plain && offset == 0 {
		if out.DM, err = a.personDM(ctx, v.CustomerID, id); err != nil {
			return nil, err
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), coalesce(sum(likes), 0) FROM posts p WHERE p.customer_id=$1 AND `+s.status+s.window, id).
		Scan(&out.Posts, &out.Likes); err != nil {
		return nil, err
	}
	if out.Selling, err = sellingCount(ctx, a.DB, id); err != nil {
		return nil, err
	}
	ps, err := a.personPosts(ctx, s, personPageSize+1, offset)
	if err != nil {
		return nil, err
	}
	if len(ps) > personPageSize {
		ps, out.More = ps[:personPageSize], true
	}
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
	out.Grid = postsOf(ps)
	if s.showCity || out.Mine {
		if out.City, err = a.personCity(ctx, s, v.Lang); err != nil {
			return nil, err
		}
	}
	// their own page shows them what is hidden from others, as the city
	// (review 5b80f72 B24-27)
	if s.showStores || out.Mine {
		// "吃过的店": the brands of their last orders, by name only
		rows, err := a.DB.Query(ctx, `SELECT o.brand_id FROM orders o JOIN brands br ON br.id = o.brand_id AND br.status = 'active'
			WHERE o.customer_id=$1 AND o.fulfillment_status IN ('delivered', 'picked_up')
			GROUP BY o.brand_id ORDER BY max(o.created_at) DESC LIMIT $2`, id, personStores)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, err
		}
		bf, err := brandFaces(ctx, a.DB, ids)
		if err != nil {
			return nil, err
		}
		for _, b := range ids {
			if f, ok := bf[b]; ok {
				out.Stores = append(out.Stores, PostFace{Kind: "brand", Slug: f.Slug, Name: f.Name, NameEn: f.NameEn})
			}
		}
	}
	return out, nil
}

// ---- privacy ----

// Privacy is who may see a customer's page (§9.2).
type Privacy struct {
	Visibility string `json:"visibility"` // all, month, self
	ShowCity   bool   `json:"show_city"`
	ShowStores bool   `json:"show_stores"`
	// Search: search engines (Google…) may show what they write
	// (docs/SEO_DESIGN.md §8.5, Q11); left out of a change, it stays.
	Search *bool `json:"search"`
	// ShopsSee: stores they deal with may see their posts when they tap
	// their picture (docs/PROFILE_MOMENTS_DESIGN.md §6.3, §8.4); left out
	// of a change, it stays.
	ShopsSee *bool `json:"shops_see"`
	// DMWho: who may begin a private chat with them (dm.go): mates (people
	// in a group with them, and contacts), contacts, or none; StrangersTell:
	// they are told, once a day, that strangers wrote (strangers.go). Left
	// out of a change, each stays.
	DMWho         *string `json:"dm_who"`
	StrangersTell *bool   `json:"strangers_tell"`
	// Far: when a post of theirs is hot, cities further away may read it
	// (docs/PLAZA_HEAT_DESIGN.md §8); left out of a change, it stays.
	Far *bool `json:"far"`
	// following (docs/FOLLOW_DESIGN.md GS66): FollowOK, others may follow
	// them; ListsPublic, others may open the lists of whom they follow and
	// who follows them (off unless they say so); SuggestOK, they may be
	// suggested to others; FansNotify, they are told of new followers;
	// TellPosted, their followers are told of the jobs, homes and yellow
	// pages they put up (GS32: off unless they say so, those say a phone
	// number and are tied to their page nowhere else). Left out of a
	// change, each stays.
	FollowOK    *bool `json:"follow_ok"`
	ListsPublic *bool `json:"lists_public"`
	SuggestOK   *bool `json:"suggest_ok"`
	FansNotify  *bool `json:"fans_notify"`
	// OpsOK: the platform's accounts may comment on their posts, follow
	// them and write to them (docs/OPS_API_DESIGN.md YY18); on unless they
	// say no. Left out of a change, it stays.
	OpsOK      *bool `json:"ops_ok"`
	TellPosted *bool `json:"tell_posted"`
}

// PrivacyOf answers a customer's settings.
func (a *App) PrivacyOf(ctx context.Context, customerID int64) (*Privacy, error) {
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	p := &Privacy{Search: new(bool), ShopsSee: new(bool), DMWho: new(string), StrangersTell: new(bool), Far: new(bool),
		FollowOK: new(bool), ListsPublic: new(bool), SuggestOK: new(bool), FansNotify: new(bool), OpsOK: new(bool), TellPosted: new(bool)}
	err := a.DB.QueryRow(ctx, `SELECT visibility, show_city, show_stores, search_ok, shops_see, dm_who, strangers_tell, far_ok,
			follow_ok, lists_public, suggest_ok, fans_notify, ops_ok, tell_posted FROM community_profiles WHERE customer_id=$1`, customerID).
		Scan(&p.Visibility, &p.ShowCity, &p.ShowStores, p.Search, p.ShopsSee, p.DMWho, p.StrangersTell, p.Far, p.FollowOK, p.ListsPublic, p.SuggestOK, p.FansNotify,
			p.OpsOK, p.TellPosted)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// SavePrivacy changes who may see a customer's page.
func (a *App) SavePrivacy(ctx context.Context, customerID int64, in Privacy) (*Privacy, error) {
	if !slices.Contains([]string{"all", "month", "self"}, in.Visibility) {
		return nil, ErrValidation("unknown visibility")
	}
	if in.DMWho != nil && !slices.Contains([]string{"mates", "contacts", "none"}, *in.DMWho) {
		return nil, ErrValidation("dm_who is mates, contacts or none")
	}
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.OpsOK != nil && !*in.OpsOK {
			if err := lockFollowsOf(ctx, tx, customerID, true); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET visibility=$2, show_city=$3, show_stores=$4, search_ok=coalesce($5, search_ok),
			shops_see=coalesce($6, shops_see), dm_who=coalesce($7, dm_who), far_ok=coalesce($8, far_ok),
			follow_ok=coalesce($9, follow_ok), lists_public=coalesce($10, lists_public), suggest_ok=coalesce($11, suggest_ok),
			fans_notify=coalesce($12, fans_notify), ops_ok=coalesce($13, ops_ok), tell_posted=coalesce($14, tell_posted),
			strangers_tell=coalesce($15, strangers_tell) WHERE customer_id=$1`,
			customerID, in.Visibility, in.ShowCity, in.ShowStores, in.Search, in.ShopsSee, in.DMWho, in.Far,
			in.FollowOK, in.ListsPublic, in.SuggestOK, in.FansNotify, in.OpsOK, in.TellPosted, in.StrangersTell); err != nil {
			return err
		}
		// no means no from now on: the platform's accounts follow them no
		// more either (docs/OPS_API_DESIGN.md YY18)
		if in.OpsOK != nil && !*in.OpsOK {
			if err := opsUnfollowAll(ctx, tx, customerID); err != nil {
				return err
			}
		}
		if in.Far == nil || *in.Far {
			return nil
		}
		// switched off, what is read further away comes back at once (the
		// worker keeps it there, reach), and the post's record says why
		if _, err := tx.Exec(ctx, `INSERT INTO post_heat_log (post_id, heat, tier, reach_km, what)
			SELECT id, heat, heat_tier, 0, 'far_off' FROM posts WHERE customer_id=$1 AND reach_km > 0`, customerID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE posts SET reach_km=0, reach_wait='' WHERE customer_id=$1 AND (reach_km > 0 OR reach_wait <> '')`, customerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.PrivacyOf(ctx, customerID)
}

// ---- blocking ----

// BlockedPerson is one of a customer's block list.
type BlockedPerson struct {
	Handle string    `json:"handle"`
	Name   string    `json:"name"`
	Avatar bool      `json:"avatar"`
	At     time.Time `json:"at"`
}

// HiddenBrand is a store a customer no longer sees in the plaza.
type HiddenBrand struct {
	ID   int64     `json:"id"`
	Face PostFace  `json:"store"`
	At   time.Time `json:"at"`
}

// BlockList is a customer's blocks and hidden stores.
type BlockList struct {
	People []BlockedPerson `json:"people"`
	Brands []HiddenBrand   `json:"brands"`
}

// Blocks lists who a customer blocked and the stores they hid.
func (a *App) Blocks(ctx context.Context, customerID int64) (*BlockList, error) {
	rows, err := a.DB.Query(ctx, `SELECT p.handle, coalesce(nullif(c.nickname, ''), '食客'), c.avatar_at IS NOT NULL, k.created_at
		FROM customer_blocks k JOIN customers c ON c.id = k.blocked_id JOIN community_profiles p ON p.customer_id = k.blocked_id
		WHERE k.customer_id=$1 ORDER BY k.created_at DESC`, customerID)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (BlockedPerson, error) {
		var b BlockedPerson
		return b, r.Scan(&b.Handle, &b.Name, &b.Avatar, &b.At)
	})
	if err != nil {
		return nil, err
	}
	out := &BlockList{People: people, Brands: []HiddenBrand{}}
	rows, err = a.DB.Query(ctx, `SELECT brand_id, created_at FROM customer_hidden_brands WHERE customer_id=$1 ORDER BY created_at DESC`, customerID)
	if err != nil {
		return nil, err
	}
	hidden, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HiddenBrand, error) {
		var h HiddenBrand
		return h, r.Scan(&h.ID, &h.At)
	})
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, h := range hidden {
		ids = append(ids, h.ID)
	}
	faces, err := brandFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, h := range hidden {
		h.Face = faces[h.ID]
		out.Brands = append(out.Brands, h)
	}
	return out, nil
}

// Block blocks a person, or takes the block off (§8.5). Nobody is told.
func (a *App) Block(ctx context.Context, customerID int64, handle string, on bool) error {
	var id int64
	if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&id); isNoRows(err) {
		return errPersonNotFound
	} else if err != nil {
		return err
	}
	if id == customerID {
		return ErrValidation("this is your own page")
	}
	if !on {
		if _, err := a.DB.Exec(ctx, `DELETE FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2`, customerID, id); err != nil {
			return err
		}
		return recoPoolsOver(ctx, a.DB, customerID)
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_blocks WHERE customer_id=$1`, customerID).Scan(&n); err != nil {
		return err
	}
	if n >= 1000 {
		return ErrValidation("the block list is full")
	}
	// blocking ends the follows between the two, both ways; neither is told
	// (docs/FOLLOW_DESIGN.md GS5, GS68)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, customerID, id); err != nil {
			return err
		}
		return unfollowBoth(ctx, tx, customerID, id)
	})
}

// HideBrand hides a store's posts from the customer in the plaza ("不看这家店"), or shows them again.
func (a *App) HideBrand(ctx context.Context, customerID, brandID int64, on bool) error {
	if !on {
		if _, err := a.DB.Exec(ctx, `DELETE FROM customer_hidden_brands WHERE customer_id=$1 AND brand_id=$2`, customerID, brandID); err != nil {
			return err
		}
		return recoPoolsOver(ctx, a.DB, customerID)
	}
	tag, err := a.DB.Exec(ctx, `INSERT INTO customer_hidden_brands (customer_id, brand_id) SELECT $1, id FROM brands WHERE id=$2
		ON CONFLICT DO NOTHING`, customerID, brandID)
	if err == nil && tag.RowsAffected() == 0 {
		var ok bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE id=$1)`, brandID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return Err(http.StatusNotFound, "BRAND_UNKNOWN", "no such store")
		}
	}
	return err
}

// ---- the name ----

// errNameTooSoon: a name is changed once in seven days (§9.3), so a
// decision is not got round by a new name the next minute.
func errNameTooSoon(next time.Time) *Error {
	e := Err(http.StatusTooManyRequests, "NAME_TOO_SOON", "the name can be changed once in 7 days")
	e.Details = map[string]any{"next": next}
	return e
}

// checkNewName checks a name a customer in the community changes to: not
// while muted, once in 7 days, through the word list. answers whether the
// customer is in the community (their change is then dated).
func (a *App) checkNewName(ctx context.Context, customerID int64, name string) (bool, error) {
	var joined bool
	var nameAt, muted *time.Time
	var cur string
	err := a.DB.QueryRow(ctx, `SELECT p.rules_ok_at IS NOT NULL, p.name_at, p.muted_until, c.nickname FROM customers c
		JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID).Scan(&joined, &nameAt, &muted, &cur)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil || !joined || cur == name {
		return false, err
	}
	if muted != nil && muted.After(time.Now()) {
		return false, errMuted(*muted)
	}
	if nameAt != nil {
		if next := nameAt.Add(nameEveryDays * 24 * time.Hour); next.After(time.Now()) {
			return false, errNameTooSoon(next)
		}
	}
	if name != "" {
		chk, err := a.checkText(ctx, name, false)
		if err != nil {
			return false, err
		}
		if chk.Contact != "" {
			return false, errContact(chk.Contact)
		}
		if chk.Block {
			return false, errBlocked(chk.BlockRule)
		}
	}
	return true, nil
}

// ---- closing the account ----

var (
	errCloseBalance = Err(http.StatusConflict, "ACCOUNT_HAS_BALANCE", "spend or take out the balance first")
	errCloseOrders  = Err(http.StatusConflict, "ACCOUNT_HAS_ORDERS", "wait for the orders under way to finish")
	// a mute, or a stop in the market or the jobs, runs out first: the
	// number signed up again would start with none (review 5b80f72 B24-4).
	// One for ever never runs out: that account may be closed, and the
	// stop is kept under the number (stopsOf, carryStops)
	errCloseStopped = Err(http.StatusConflict, "ACCOUNT_STOPPED", "wait for the platform's stop on the account to end")
)

// stopForEver is the "until" of a stop with no end (mute, market_mod.go,
// hire_person.go write it).
var stopForEver = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// phoneStops are the platform's stops for ever that an account was closed
// under: kept by the number, for the account that signs up with it next.
type phoneStops struct {
	Muted    bool
	MuteRule int
	Market   bool
	Hire     bool
	// the rules the two went by, as MuteRule
	MarketRule, HireRule, HouseRule int
	// Groups: they make no groups of their own, Meetups: they hold no meetups
	Groups  bool
	Meetups bool
	// Houses: they list no homes (docs/HOMES_DESIGN.md FY68)
	Houses bool
	// Yp: they list nothing in the directory (docs/YELLOW_PAGES_DESIGN.md HY53)
	Yp bool
}

func (st phoneStops) any() bool {
	return st.Muted || st.Market || st.Hire || st.Groups || st.Meetups || st.Houses || st.Yp
}

func (a *App) phoneStopHash(phone string) []byte {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("stop:" + phone))
	return m.Sum(nil)
}

// stopsOf reads the stops running on an account as it is closed: those for
// ever, to keep under the number; timed says one with an end still runs
// (the account waits for it). Every stop the platform puts on an account is
// read here: one left out ends with the account (review d70f746 B24-11, M3-3:
// the stops on videos, own groups and meetups were not).
func stopsOf(ctx context.Context, tx pgx.Tx, customerID int64) (st phoneStops, timed bool, err error) {
	var muted, market, hire, meetups, houses, yp, follow *time.Time
	if err := tx.QueryRow(ctx, `SELECT (SELECT muted_until FROM community_profiles WHERE customer_id=$1),
			(SELECT market_off_until FROM community_profiles WHERE customer_id=$1),
			(SELECT hire_off_until FROM customers WHERE id=$1),
			(SELECT meetup_blocked_until FROM community_profiles WHERE customer_id=$1),
			(SELECT house_off_until FROM community_profiles WHERE customer_id=$1),
			(SELECT yp_blocked_until FROM community_profiles WHERE customer_id=$1),
			(SELECT follow_stop_until FROM community_profiles WHERE customer_id=$1)`, customerID).
		Scan(&muted, &market, &hire, &meetups, &houses, &yp, &follow); err != nil {
		return st, false, err
	}
	rules, err := readOwnRules(ctx, tx)
	if err != nil {
		return st, false, err
	}
	noGroups, groups, err := ownBlock(ctx, tx, rules, customerID)
	if err != nil {
		return st, false, err
	}
	if noGroups && groups == nil {
		groups = &stopForEver
	}
	videos, err := videoStop(ctx, tx, customerID, 0)
	if err != nil {
		return st, false, err
	}
	now := time.Now()
	read := func(until *time.Time) bool {
		switch {
		case until == nil || !until.After(now):
			return false
		case until.Before(stopForEver):
			timed = true
			return false
		}
		return true
	}
	st.Muted, st.Market, st.Hire, st.Groups, st.Meetups, st.Houses = read(muted), read(market), read(hire), read(groups), read(meetups), read(houses)
	st.Yp = read(yp)
	// these always have an end
	read(videos)
	read(follow)
	if st.Muted {
		err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT rule FROM moderation_actions WHERE customer_id=$1 AND kind IN ('mute', 'severe')
			AND days < 0 AND lifted_at IS NULL AND appeal <> 'overturned' ORDER BY id DESC LIMIT 1), 0)`, customerID).Scan(&st.MuteRule)
		if err != nil {
			return st, false, err
		}
	}
	if st.Market || st.Hire || st.Houses {
		err = tx.QueryRow(ctx, `SELECT COALESCE(max(rule) FILTER (WHERE kind='market_off'), 0), COALESCE(max(rule) FILTER (WHERE kind='hire_off_customer'), 0),
				COALESCE(max(rule) FILTER (WHERE kind='house_off'), 0)
			FROM (SELECT DISTINCT ON (kind) kind, rule FROM moderation_actions WHERE customer_id=$1 AND kind IN ('market_off', 'hire_off_customer', 'house_off')
				AND lifted_at IS NULL AND appeal <> 'overturned' ORDER BY kind, id DESC) x`, customerID).Scan(&st.MarketRule, &st.HireRule, &st.HouseRule)
	}
	return st, timed, err
}

// carryStops gives a customer the stops kept under their number: the
// account of that number before was closed while stopped for ever (review
// 21f1e0c B22b…B27-10: such a customer could never close their account;
// now they can, and the number signed up again starts where it left off).
// The mute is written down as one of the new account's, so that it is told
// why, can appeal, and a later mute lifted does not take this one with it;
// and so are the stops on the market and on hiring (review d70f746 B24-12:
// they were set, with no word of it anywhere to appeal).
func (a *App) carryStops(ctx context.Context, tx pgx.Tx, customerID int64, phone string) error {
	var st phoneStops
	err := tx.QueryRow(ctx, `DELETE FROM phone_stops WHERE phone_hash=$1 RETURNING muted, mute_rule, market_off, market_rule, hire_off, hire_rule,
			groups_off, meetups_off, house_off, yp_off, house_rule`, a.phoneStopHash(phone)).Scan(&st.Muted, &st.MuteRule, &st.Market, &st.MarketRule, &st.Hire, &st.HireRule,
		&st.Groups, &st.Meetups, &st.Houses, &st.Yp, &st.HouseRule)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	if st.Hire {
		if _, err := tx.Exec(ctx, `UPDATE customers SET hire_off_until=$2 WHERE id=$1`, customerID, stopForEver); err != nil {
			return err
		}
		until := stopForEver
		if _, err := a.recordAction(ctx, tx, actionIn{Kind: "hire_off_customer", Target: &modTarget{Kind: "job", CustomerID: customerID},
			Rule: st.HireRule, Auto: true, Until: &until, Days: -1, Note: "这个号码以前的账号注销时还在永久停用招聘，随号码保留"}); err != nil {
			return err
		}
	}
	if st.Groups {
		if _, err := tx.Exec(ctx, `INSERT INTO own_group_blocks (customer_id, until, note) VALUES ($1, NULL, '这个号码以前的账号注销时还不能建群，随号码保留')
			ON CONFLICT (customer_id) DO UPDATE SET until=NULL`, customerID); err != nil {
			return err
		}
	}
	if !st.Muted && !st.Market && !st.Meetups && !st.Houses && !st.Yp {
		return nil
	}
	if _, err := communityProfile(ctx, tx, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE community_profiles SET muted_until = CASE WHEN $2 THEN $4 ELSE muted_until END,
			market_off_until = CASE WHEN $3 THEN $4 ELSE market_off_until END,
			meetup_blocked_until = CASE WHEN $5 THEN $6 ELSE meetup_blocked_until END,
			house_off_until = CASE WHEN $7 THEN $4 ELSE house_off_until END,
			yp_blocked_until = CASE WHEN $8 THEN $9 ELSE yp_blocked_until END WHERE customer_id=$1`,
		customerID, st.Muted, st.Market, stopForEver, st.Meetups, meetupForever, st.Houses, st.Yp, ypForever); err != nil {
		return err
	}
	if st.Market {
		until := stopForEver
		if _, err := a.recordAction(ctx, tx, actionIn{Kind: "market_off", CustomerID: customerID, Rule: st.MarketRule, Auto: true, Until: &until, Days: -1,
			Note: "这个号码以前的账号注销时还在永久停用二手，随号码保留"}); err != nil {
			return err
		}
	}
	// and on homes (review bea0966 B24-6). A stop on meetups is no decision
	// written down when it is made either: there is nothing of it to carry
	if st.Houses {
		until := stopForEver
		if _, err := a.recordAction(ctx, tx, actionIn{Kind: "house_off", CustomerID: customerID, Rule: st.HouseRule, Auto: true, Until: &until, Days: -1,
			Note: "这个号码以前的账号注销时还在永久停用房屋，随号码保留"}); err != nil {
			return err
		}
	}
	if st.Muted {
		until := stopForEver
		if _, err := a.recordAction(ctx, tx, actionIn{Kind: "mute", CustomerID: customerID, Rule: st.MuteRule, Auto: true, Until: &until, Days: -1,
			Note: "这个号码以前的账号注销时还在永久禁言，禁言随号码保留"}); err != nil {
			return err
		}
	}
	return nil
}

// CloseAccount closes a customer's account (§9.4): what they wrote and liked
// is taken down (the platform keeps it 90 days), their page, picture,
// addresses and favourites go, their sessions end, and the number is free
// to sign up again. Their orders stay with the stores. An account with
// money on it, or an order under way, is not closed: the balances are only
// read here, nothing is posted to the ledger. Money on it is also a
// 个人推广金 that holds some, is asked back or waits for a transfer to be
// confirmed (TG95); what came in, was spent and went back are only counts.
func (a *App) CloseAccount(ctx context.Context, customerID int64, confirm string) error {
	if strings.TrimSpace(confirm) == "" || utf8.RuneCountInString(confirm) > 20 {
		return ErrValidation("type the word asked to confirm")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var phone string
		var closed *time.Time
		// the pages before the account, as whoever follows takes them
		if err := lockFollowsOf(ctx, tx, customerID, false); err != nil {
			return err
		}
		// an order of long ago nobody finished does not hold the account;
		// a booking or a class's seat for a day to come does, however long
		// ago it was made (review bea0966 B46…B48-10)
		if err := tx.QueryRow(ctx, `SELECT phone, closed_at FROM customers WHERE id=$1 FOR UPDATE`, customerID).Scan(&phone, &closed); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if closed != nil {
			return ErrNotFound
		}
		var money, orders bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_accounts WHERE customer_id=$1 AND balance <> 0
					AND kind NOT IN ('tgc_paid', 'tgc_spent', 'tgc_out'))
				OR EXISTS (SELECT 1 FROM tgc_refunds WHERE customer_id=$1 AND status = 'asked')
				OR EXISTS (SELECT 1 FROM tgc_topups WHERE customer_id=$1 AND status = 'submitted'),
				EXISTS (SELECT 1 FROM orders WHERE (customer_id=$1 OR payer_customer_id=$1) AND acceptance_status IN ('pending', 'accepted')
					AND closed_at IS NULL AND completed_at IS NULL AND (created_at > now() - interval '30 days' OR starts_at > now()))`, customerID).Scan(&money, &orders); err != nil {
			return err
		}
		if money {
			return errCloseBalance
		}
		if orders {
			return errCloseOrders
		}
		// a stop with an end is waited for; one for ever is kept under the
		// number (review 21f1e0c B22b…B27-10)
		stops, timed, err := stopsOf(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if timed {
			return errCloseStopped
		}
		if stops.any() {
			if _, err := tx.Exec(ctx, `INSERT INTO phone_stops (phone_hash, muted, mute_rule, market_off, hire_off, groups_off, meetups_off, market_rule, hire_rule,
					house_off, yp_off, house_rule)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
				ON CONFLICT (phone_hash) DO UPDATE SET muted = phone_stops.muted OR EXCLUDED.muted,
					mute_rule = CASE WHEN EXCLUDED.muted THEN EXCLUDED.mute_rule ELSE phone_stops.mute_rule END,
					market_rule = CASE WHEN EXCLUDED.market_off THEN EXCLUDED.market_rule ELSE phone_stops.market_rule END,
					hire_rule = CASE WHEN EXCLUDED.hire_off THEN EXCLUDED.hire_rule ELSE phone_stops.hire_rule END,
					house_rule = CASE WHEN EXCLUDED.house_off THEN EXCLUDED.house_rule ELSE phone_stops.house_rule END,
					market_off = phone_stops.market_off OR EXCLUDED.market_off, hire_off = phone_stops.hire_off OR EXCLUDED.hire_off,
					groups_off = phone_stops.groups_off OR EXCLUDED.groups_off, meetups_off = phone_stops.meetups_off OR EXCLUDED.meetups_off,
					house_off = phone_stops.house_off OR EXCLUDED.house_off, yp_off = phone_stops.yp_off OR EXCLUDED.yp_off, kept_at = now()`,
				a.phoneStopHash(phone), stops.Muted, stops.MuteRule, stops.Market, stops.Hire, stops.Groups, stops.Meetups,
				stops.MarketRule, stops.HireRule, stops.Houses, stops.Yp, stops.HouseRule); err != nil {
				return err
			}
		}
		if err := a.leaveAllMeetups(ctx, tx, customerID); err != nil {
			return err
		}
		// who they follow and who follows them, and the numbers of the others
		// (docs/FOLLOW_DESIGN.md GS11, GS71)
		if err := dropFollowsOf(ctx, tx, customerID); err != nil {
			return err
		}
		// their Telegram bot and its conversations (telegram_admin.go)
		if err := a.dropTelegramOf(ctx, tx, customerID); err != nil {
			return err
		}
		for _, q := range []string{
			// their videos on their way, and what the file was called
			`UPDATE videos SET state='failed', error='cancelled', touched_at=now() WHERE actor_type='customer' AND actor_id=$1 AND state NOT IN ('ready', 'failed')`,
			`UPDATE videos SET source = source - 'name' WHERE actor_type='customer' AND actor_id=$1`,
			// the directory (docs/YELLOW_PAGES_DESIGN.md §15): their own entries
			// go with their posts (below); a shop they recommended stays, kept by
			// no one and no longer theirs, its post (its recommendations and
			// talk) with it
			`UPDATE yp_entries SET status='deleted', fold_why='', updated_at=now() WHERE customer_id=$1 AND status <> 'deleted'`,
			`DELETE FROM yp_reveals WHERE customer_id=$1`,
			`DELETE FROM yp_phone_checks WHERE customer_id=$1`,
			`DELETE FROM yp_tries WHERE customer_id=$1`,
			// what they liked; how much an entry of the directory is
			// recommended is counted again by the next sweep (ypRecsDue)
			`UPDATE yp_entries e SET rec_at='-infinity' FROM post_likes l WHERE l.post_id = e.post_id AND l.customer_id = $1`,
			`UPDATE posts p SET likes = greatest(p.likes - 1, 0) FROM post_likes l WHERE l.post_id = p.id AND l.customer_id = $1`,
			`DELETE FROM post_likes WHERE customer_id=$1`,
			// and kept (review bea0966 B24-2, M3-7)
			`UPDATE posts p SET saves = greatest(p.saves - 1, 0) FROM post_saves s WHERE s.post_id = p.id AND s.customer_id = $1`,
			`DELETE FROM post_saves WHERE customer_id=$1`,
			// what they wrote: kept 90 days for the platform, then gone (Q30)
			`UPDATE posts SET status='deleted', gone_at=now(), pinned_at=NULL WHERE customer_id=$1 AND status NOT IN ('deleted', 'removed')
				AND NOT EXISTS (SELECT 1 FROM yp_entries e WHERE e.post_id = posts.id AND e.added_by = $1 AND e.customer_id IS NULL)`,
			`UPDATE yp_entries SET added_by = NULL, updated_at=now() WHERE added_by=$1`,
			`UPDATE post_comments SET status='deleted', gone_at=now() WHERE customer_id=$1 AND status NOT IN ('deleted', 'removed')`,
			`UPDATE posts p SET comments = (SELECT count(*) FROM post_comments c WHERE c.post_id = p.id AND c.status = 'published')
				WHERE p.id IN (SELECT DISTINCT post_id FROM post_comments WHERE customer_id=$1)`,
			// the news' comments too (review 5b80f72 B24-5)
			`UPDATE news_comments SET status='deleted', gone_at=now() WHERE customer_id=$1 AND status NOT IN ('deleted', 'removed')`,
			// counted as recountNewsComments counts: an answer under a
			// comment that just went shows nowhere (review 21f1e0c
			// B22b…B27-11: the count stayed too high)
			`UPDATE news_articles n SET comments = (SELECT count(*) FROM news_comments c WHERE c.article_id = n.id AND c.status = 'published'
					AND (c.parent_id IS NULL OR EXISTS (SELECT 1 FROM news_comments p WHERE p.id = c.parent_id AND p.status = 'published')))
				WHERE n.id IN (SELECT DISTINCT article_id FROM news_comments WHERE customer_id=$1)`,
			// and what they said in the stores' groups, which they leave (below)
			`UPDATE chat_group_messages SET status='deleted', deleted_by='self', gone_at=now() WHERE customer_id=$1
				AND status NOT IN ('deleted', 'removed') AND kind <> 'sys'`,
			`UPDATE moderation_cases SET status='closed', closed_at=now(), note='账号已注销' WHERE customer_id=$1 AND status='open'`,
			// the group orders they started and did not order: only they could,
			// and one of a store's page went on by its link (review d70f746 B42-13)
			// told no more of the runs at a place (review d70f746 B43-29)
			`DELETE FROM group_run_watchers WHERE customer_id=$1`,
			`UPDATE group_carts SET status='cancelled', ended_at=now() WHERE customer_id=$1 AND status='open'`,
			`DELETE FROM customer_blocks WHERE customer_id=$1 OR blocked_id=$1`,
			`DELETE FROM customer_hidden_brands WHERE customer_id=$1`,
			`DELETE FROM community_profiles WHERE customer_id=$1`,
			`DELETE FROM customer_avatars WHERE customer_id=$1`,
			`DELETE FROM customer_favorites WHERE customer_id=$1`,
			// the helper's switch and place, and the tips they heard (docs/HELPER_DESIGN.md §16.1)
			`DELETE FROM helper_prefs WHERE account_kind='customer' AND account_id=$1`,
			`DELETE FROM helper_tip_seen WHERE account_kind='customer' AND account_id=$1`,
			// what they asked it, typed and walked: as after 30 days (helperCleanup),
			// the counts stay (review 1184f67 B57a-8)
			`UPDATE helper_asks SET text_veiled='', say='', feedback_note='', account_kind=NULL, account_id=NULL, device='', net=''
				WHERE account_kind='customer' AND account_id=$1`,
			`UPDATE helper_picks SET q_veiled='', account_kind=NULL, account_id=NULL, device='', net='' WHERE account_kind='customer' AND account_id=$1`,
			`UPDATE helper_walks SET account_kind=NULL, account_id=NULL, device='' WHERE account_kind='customer' AND account_id=$1`,
			`DELETE FROM helper_ask_quota WHERE kind='c' AND who=$1::bigint::text`,
			// the notes they wrote and kept to tap again (docs/NOTE_MEMORY_DESIGN.md §7)
			`DELETE FROM note_memory WHERE owner_kind='customer' AND owner_id=$1`,
			`DELETE FROM customer_sessions WHERE customer_id=$1`,
			// the market and the jobs: listings, conversations, the card, the applications (docs/SECONDHAND_JOBS_DESIGN.md §10)
			`UPDATE market_listings l SET wants = greatest(l.wants - 1, 0) FROM market_wants w WHERE w.listing_id = l.id AND w.customer_id = $1`,
			`DELETE FROM market_wants WHERE customer_id=$1`,
			`DELETE FROM market_views WHERE customer_id=$1`,
			`DELETE FROM deal_threads WHERE customer_id=$1 OR seller_id=$1`,
			`DELETE FROM market_listings WHERE customer_id=$1`,
			// the homes: those they listed, kept, looked at, whose numbers they saw (docs/HOMES_DESIGN.md §16)
			`UPDATE house_listings h SET favs = greatest(h.favs - 1, 0) FROM house_favs f WHERE f.house_id = h.id AND f.customer_id = $1`,
			`DELETE FROM house_favs WHERE customer_id=$1`,
			`DELETE FROM house_views WHERE customer_id=$1`,
			`DELETE FROM house_reveals WHERE customer_id=$1`,
			// what they looked for, the searches they kept, the places they
			// often go (§23.6, FY78); their visits went with the conversations
			`DELETE FROM house_wants WHERE customer_id=$1`,
			`DELETE FROM house_alerts WHERE customer_id=$1`,
			`DELETE FROM house_places WHERE customer_id=$1`,
			`DELETE FROM house_listings WHERE customer_id=$1`,
			`DELETE FROM hire_applications WHERE customer_id=$1 OR poster_id=$1`,
			`DELETE FROM seeker_cards WHERE customer_id=$1`,
			`DELETE FROM hire_favs WHERE customer_id=$1`,
			// the jobs they posted for their home (docs/OPEN_HIRING_DESIGN.md §10)
			`DELETE FROM hire_posts WHERE customer_id=$1`,
			// the places of the address book they were counted at, and their reports (docs/ADDRESS_PICK_DESIGN.md 10.3)
			`UPDATE address_book a SET customers = greatest(a.customers - 1, 0) FROM address_book_customers c
				WHERE c.book_id = a.id AND c.customer_id = $1`,
			`DELETE FROM address_book_customers WHERE customer_id=$1`,
			`DELETE FROM address_book_reports WHERE customer_id=$1`,
		} {
			if _, err := tx.Exec(ctx, q, customerID); err != nil {
				return err
			}
		}
		// who asked for what an account of the platform wrote to come down is
		// answered (review bea0966 B54a-12)
		if err := opsTakedownsGone(ctx, tx, `account_id = $4`, customerID); err != nil {
			return err
		}
		// what "推荐" had learnt of them (docs/PLAZA_RECO_DESIGN.md RC47): the
		// customer's row stays, so nothing went by itself (review bea0966 B55b-2)
		if err := recoForget(ctx, tx, customerID); err != nil {
			return err
		}
		// what they asked for is over with the account (review d70f746 B48-8)
		if _, err := tx.Exec(ctx, `UPDATE group_join_requests SET status='expired', decided_at=now() WHERE customer_id=$1 AND status='pending'`, customerID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT group_id FROM chat_group_members WHERE customer_id=$1 AND left_at IS NULL`, customerID)
		if err != nil {
			return err
		}
		groups, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, g := range groups {
			// a group customers made: one they own goes to its next owner, or
			// closes with them (owngroups_members.go, ZQ16)
			if done, err := a.ownGroupQuit(ctx, tx, g, customerID); err != nil {
				return err
			} else if done {
				continue
			}
			if err := leaveGroup(ctx, tx, g, customerID, "self", 0); err != nil {
				return err
			}
		}
		// the addresses: orders point at them, so they are marked gone, and the photos of the doors deleted
		if _, err := tx.Exec(ctx, `DELETE FROM customer_address_photos WHERE address_id IN (SELECT id FROM customer_addresses WHERE customer_id=$1)`,
			customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_addresses SET deleted_at = coalesce(deleted_at, now()), is_default = false WHERE customer_id=$1`,
			customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM customer_sessions WHERE phone=$1`, phone); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE customers SET phone = 'closed:' || id, nickname = '', avatar_at = NULL, closed_at = now() WHERE id=$1`, customerID)
		return err
	})
}
