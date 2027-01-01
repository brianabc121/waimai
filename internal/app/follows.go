package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 关注 (docs/FOLLOW_DESIGN.md §5, §6, §17): a customer follows another
// customer or a store, one way and without being let (GS1). A person
// followed is a row of customer_follows; a store followed is the row of
// customer_favorites it always was ("收藏" = 关注店铺, GS3). The numbers a
// page shows are counted whole and kept whenever a follow of the account
// changes (GS20), and compared each night (stored_check.go).

// FollowRules are the limits and the mix, the platform's to change (GS80).
type FollowRules struct {
	// Max: how many accounts, people and stores together, one follows (GS9)
	Max int `json:"max"`
	// Day and Hour: new follows in 24 hours and in one; NewDay for an
	// account younger than NewDays days
	Day     int `json:"day"`
	NewDay  int `json:"new_day"`
	NewDays int `json:"new_days"`
	Hour    int `json:"hour"`
	// Again: follows of the same account in 24 hours (GS10)
	Again int `json:"again"`
	// Star: "特别关注" at most (GS12)
	Star int `json:"star"`
	// Mix of every 6 in "推荐", of the last MixHours hours (GS40); 0 mixes none
	Mix      int `json:"mix"`
	MixHours int `json:"mix_hours"`
	// FeedDays: how far back the page "关注" reads (GS26)
	FeedDays int `json:"feed_days"`
	// PushDay: pushes of "特别关注" a day (GS62)
	PushDay int `json:"push_day"`
	// Paused: no new follows for now (GS85); what is followed stays
	Paused bool `json:"paused"`
	// what looks made up (GS81): SuspectDay new followers in a day of whom
	// SuspectShare in a hundred never ordered and never wrote, or SuspectRing
	// who followed each other the same day; FakeDays: how long an account
	// whose followers were found made up is out of "推荐关注" (GS82)
	SuspectDay   int `json:"suspect_day"`
	SuspectShare int `json:"suspect_share"`
	SuspectRing  int `json:"suspect_ring"`
	FakeDays     int `json:"fake_days"`
}

func defaultFollowRules() FollowRules {
	return FollowRules{Max: 2000, Day: 100, NewDay: 20, NewDays: 7, Hour: 30, Again: 3, Star: 20, Mix: 2, MixHours: 72, FeedDays: 30, PushDay: 3,
		SuspectDay: 30, SuspectShare: 70, SuspectRing: 10, FakeDays: 30}
}

func readFollowRules(ctx context.Context, q Querier) (FollowRules, error) {
	r := defaultFollowRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT follow_rules FROM community_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	// saved numbers over the defaults: one added later keeps its default
	_ = json.Unmarshal(raw, &r)
	return r, nil
}

var (
	errFollowSelf    = ErrValidation("this is your own page")
	errFollowPaused  = Err(http.StatusForbidden, "FOLLOW_PAUSED", "following is paused for now")
	errFollowOff     = Err(http.StatusForbidden, "FOLLOW_OFF", "the community is switched off for this account")
	errFollowBlocked = Err(http.StatusForbidden, "FOLLOW_BLOCKED", "this account cannot be followed")
	errFollowHidden  = Err(http.StatusForbidden, "FOLLOW_HIDDEN", "their page is not public")
	errFollowClosed  = Err(http.StatusForbidden, "FOLLOW_CLOSED", "they take no new followers")
	errNotFollowing  = Err(http.StatusConflict, "NOT_FOLLOWING", "follow them first")
)

func errFollowLimit(code string, limit int) *Error {
	return ErrD(http.StatusTooManyRequests, code, "too many follows", map[string]any{"limit": limit})
}

// followSources are where a follow button is (GS14); anything else is kept
// as none. A button on a post names it: "post:<its number>".
var followSources = []string{"page", "post", "card", "store", "brand", "list", "suggest", "search", "link", "mall"}

func followSource(s string) string {
	if s, _, _ = strings.Cut(s, ":"); slices.Contains(followSources, s) {
		return s
	}
	return ""
}

// followPost is the post a follow button was pressed on (看完关注了作者: it
// counts for that post's heat, docs/PLAZA_RECO_DESIGN.md §7.1); 0 for none.
func followPost(s string) int64 {
	src, id, ok := strings.Cut(s, ":")
	if !ok || src != "post" {
		return 0
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// FollowState is what a follow button shows after it was pressed.
type FollowState struct {
	Followed bool `json:"followed"`
	// FollowsMe: they follow the reader ("回关", "互相关注")
	FollowsMe bool `json:"follows_me,omitempty"`
	Starred   bool `json:"starred,omitempty"`
	// Followers of the account followed, now
	Followers int `json:"followers"`
	// First: the first account the reader ever followed (GS46: the button
	// then says what "特别关注" is for)
	First bool `json:"first,omitempty"`
	// Gift: the coupon the store gave for this follow (关注礼, GS77)
	Gift *GiftGot `json:"gift,omitempty"`
}

// firstFollow says whether the follow just written down is the only one the
// customer made in the days the record is kept.
func firstFollow(ctx context.Context, q Querier, customerID int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM follow_log WHERE customer_id=$1 AND followed LIMIT 2) x`, customerID).Scan(&n)
	return n == 1, err
}

// followersSQL and followingSQL count a customer's (cp.customer_id) numbers
// whole, from the rows alone: who follows them; the people they follow and
// the stores they keep. An account that closes takes its rows with it
// (dropFollowsOf), and nothing but a follow or an unfollow changes a row, so
// a number kept is right until the next of them. What a store or an account
// is like is not in the count: a store that closed counts until it is let
// go, and is not in the list. Followers the platform found made up are not
// counted (GS18, GS82; fake_fans), and a number is counted again when it
// finds some or takes that back.
const (
	// the platform's accounts follow and are listed, never counted
	// (docs/OPS_API_DESIGN.md YY16, YY17); nor are the followers the platform
	// found not to be real (docs/FOLLOW_DESIGN.md GS81)
	followersSQL = `(SELECT count(*) FROM customer_follows f WHERE f.target_id = cp.customer_id AND NOT f.by_ops AND ` + notFakePersonSQL + `)`
	followingSQL = `((SELECT count(*) FROM customer_follows f WHERE f.follower_id = cp.customer_id)
		+ (SELECT count(*) FROM customer_favorites f WHERE f.customer_id = cp.customer_id))`
	// a brand's own followers
	brandFollowersSQL = `(SELECT count(*) FROM customer_favorites f WHERE f.brand_id = br.id AND NOT f.by_ops AND ` + notFakeBrandSQL + `)`
	// storeFollowersSQL is the number a store's page shows: its brand's, and
	// for an outlet of a head office brand every outlet's together (GS78;
	// the brand is followed once, at one outlet: FollowStore)
	storeFollowersSQL = `(SELECT coalesce(sum(ob.followers), 0)::int FROM brands ob
		WHERE ob.id = br.id OR (br.chain_brand_id IS NOT NULL AND ob.chain_brand_id = br.chain_brand_id))`
)

// lockProfiles takes the rows of some customers' pages (0 is nobody), in one
// order, for the rest of the transaction. Whoever changes who follows whom
// takes them first, before a row of customers and before a brand's: two follows of one account
// at once, or an unfollow beside a follow, wait for each other and neither
// stands in the other's way (review bea0966 B56-3).
func lockProfiles(ctx context.Context, q Querier, ids ...int64) error {
	_, err := q.Exec(ctx, `SELECT 1 FROM community_profiles WHERE customer_id = ANY($1) ORDER BY customer_id FOR NO KEY UPDATE`, ids)
	return err
}

// lockFollowsOf is lockProfiles of a customer's page with those of all who
// follow them or are followed by them (byOps: only the platform's accounts
// that follow them): for what ends the whole of it, which would otherwise
// take the follows first and the pages after, and its own customer's row
// before either (review 1184f67 B55b-1, -5).
func lockFollowsOf(ctx context.Context, tx pgx.Tx, customerID int64, byOps bool) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM community_profiles WHERE customer_id = $1
			OR customer_id IN (SELECT follower_id FROM customer_follows WHERE target_id = $1 AND (by_ops OR NOT $2))
			OR NOT $2 AND customer_id IN (SELECT target_id FROM customer_follows WHERE follower_id = $1)
		ORDER BY customer_id FOR NO KEY UPDATE`, customerID, byOps)
	return err
}

// recountPeople counts the kept numbers of some customers again. The rows
// are locked by a statement of its own: the count is then of what stands
// once nobody else is changing it. Counted by the statement that waited for
// the lock, it was of before the other's follow.
func recountPeople(ctx context.Context, q Querier, ids ...int64) error {
	if len(ids) == 0 {
		return nil
	}
	if err := lockProfiles(ctx, q, ids...); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE community_profiles cp SET followers = `+followersSQL+`, following = `+followingSQL+`
		WHERE cp.customer_id = ANY($1)`, ids)
	return err
}

// recountBrands counts the followers of some brands again, their rows locked
// first as recountPeople's are.
func recountBrands(ctx context.Context, q Querier, ids ...int64) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := q.Exec(ctx, `SELECT 1 FROM brands WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, ids); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE brands br SET followers = `+brandFollowersSQL+` WHERE br.id = ANY($1)`, ids)
	return err
}

// followRoom refuses a new follow past the limits (GS9, GS10). The
// follower's own row is locked first, so two presses at once count each
// other; and so is that of the person followed.
func followRoom(ctx context.Context, tx pgx.Tx, rules FollowRules, customerID int64, person, brand int64) error {
	if rules.Paused {
		return errFollowPaused
	}
	if _, err := communityProfile(ctx, tx, customerID); err != nil {
		return err
	}
	if err := lockProfiles(ctx, tx, customerID, person); err != nil {
		return err
	}
	var off bool
	var total int
	var joined time.Time
	var stopped *time.Time
	if err := tx.QueryRow(ctx, `SELECT cp.off_at IS NOT NULL, `+followingSQL+`, c.created_at, cp.follow_stop_until FROM community_profiles cp
		JOIN customers c ON c.id = cp.customer_id WHERE cp.customer_id=$1 FOR UPDATE OF cp`, customerID).Scan(&off, &total, &joined, &stopped); err != nil {
		return err
	}
	if off {
		return errFollowOff
	}
	// kept from following for a while by the platform (GS83)
	if stopped != nil && stopped.After(time.Now()) {
		return errFollowStopped(*stopped)
	}
	if total >= rules.Max {
		return errFollowLimit("FOLLOW_MAX", rules.Max)
	}
	var day, hour, again int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE at > now() - interval '1 hour'),
			count(*) FILTER (WHERE ($2::bigint <> 0 AND target_customer = $2) OR ($3::bigint <> 0 AND target_brand = $3))
		FROM follow_log WHERE customer_id=$1 AND followed AND at > now() - interval '24 hours'`, customerID, person, brand).
		Scan(&day, &hour, &again); err != nil {
		return err
	}
	limit := rules.Day
	if time.Since(joined) < time.Duration(rules.NewDays)*24*time.Hour {
		limit = rules.NewDay
	}
	switch {
	case again >= rules.Again:
		return errFollowLimit("FOLLOW_AGAIN", rules.Again)
	case hour >= rules.Hour:
		return errFollowLimit("FOLLOW_HOUR", rules.Hour)
	case day >= limit:
		return errFollowLimit("FOLLOW_DAY", limit)
	}
	return nil
}

// orFollowed is what a refused follow answers: the refusal, unless the same
// follow, pressed twice at once, went in while this one waited for its turn.
func orFollowed(refused error, state func() error, out *FollowState) error {
	if state() == nil && out.Followed {
		return nil
	}
	return refused
}

func logFollow(ctx context.Context, q Querier, customerID, person, brand int64, on bool, source string) error {
	_, err := q.Exec(ctx, `INSERT INTO follow_log (customer_id, target_customer, target_brand, followed, source)
		VALUES ($1, nullif($2::bigint, 0), nullif($3::bigint, 0), $4, $5)`, customerID, person, brand, on, source)
	return err
}

// FollowPerson follows a customer by their page's number, or stops. Pressed
// twice it is the same as once (§17.4). Nobody is asked (GS1); who may not
// be followed: oneself, one whose page is only theirs (GS6), who takes no
// new followers (GS7), who blocked the reader or is blocked (GS5), whose
// community is switched off (GS69).
func (a *App) FollowPerson(ctx context.Context, customerID int64, handle, source string, on bool) (*FollowState, error) {
	out := &FollowState{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		*out = FollowState{}
		var id int64
		var vis string
		var ok, off bool
		err := tx.QueryRow(ctx, `SELECT p.customer_id, p.visibility, p.follow_ok, p.off_at IS NOT NULL FROM community_profiles p
			JOIN customers c ON c.id = p.customer_id WHERE p.handle=$1 AND c.closed_at IS NULL`, handle).Scan(&id, &vis, &ok, &off)
		if isNoRows(err) {
			return errPersonNotFound
		}
		if err != nil {
			return err
		}
		if id == customerID {
			return errFollowSelf
		}
		state := func() error {
			return tx.QueryRow(ctx, `SELECT coalesce((SELECT starred FROM customer_follows WHERE follower_id=$1 AND target_id=$2), false),
					EXISTS (SELECT 1 FROM customer_follows WHERE follower_id=$1 AND target_id=$2),
					EXISTS (SELECT 1 FROM customer_follows WHERE follower_id=$2 AND target_id=$1),
					(SELECT followers FROM community_profiles WHERE customer_id=$2)`, customerID, id).
				Scan(&out.Starred, &out.Followed, &out.FollowsMe, &out.Followers)
		}
		if !on {
			if err := lockProfiles(ctx, tx, customerID, id); err != nil {
				return err
			}
			gone, err := endFollow(ctx, tx, customerID, id)
			if err != nil {
				return err
			}
			if gone {
				if err := logFollow(ctx, tx, customerID, id, 0, false, ""); err != nil {
					return err
				}
				if err := recountPeople(ctx, tx, customerID, id); err != nil {
					return err
				}
			}
			return state()
		}
		if err := state(); err != nil {
			return err
		}
		if out.Followed {
			return nil
		}
		var blocked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2)
			OR (customer_id=$2 AND blocked_id=$1))`, customerID, id).Scan(&blocked); err != nil {
			return err
		}
		switch {
		case blocked:
			return errFollowBlocked
		case off || vis == "self":
			return errFollowHidden
		case !ok:
			return errFollowClosed
		}
		rules, err := readFollowRules(ctx, tx)
		if err != nil {
			return err
		}
		if err := followRoom(ctx, tx, rules, customerID, id, 0); err != nil {
			return orFollowed(err, state, out)
		}
		// the post it was pressed on is kept when it is one of the person followed
		kept, err := tx.Exec(ctx, `INSERT INTO customer_follows (follower_id, target_id, source, src_post_id) VALUES ($1,$2,$3,
				(SELECT p.id FROM posts p WHERE p.id = $4 AND p.author = 'customer' AND p.customer_id = $2)) ON CONFLICT DO NOTHING`,
			customerID, id, followSource(source), followPost(source))
		if err != nil {
			return err
		}
		// pressed twice at once: the other press made it, and wrote it down
		// (review bea0966 B56-2)
		if kept.RowsAffected() == 0 {
			return state()
		}
		if err := a.tasteFollowed(ctx, tx, customerID, "c", id); err != nil {
			return err
		}
		if err := logFollow(ctx, tx, customerID, id, 0, true, followSource(source)); err != nil {
			return err
		}
		if err := recountPeople(ctx, tx, customerID, id); err != nil {
			return err
		}
		if err := state(); err != nil {
			return err
		}
		if out.FollowsMe {
			if err := tellMutual(ctx, tx, customerID, id); err != nil {
				return err
			}
		}
		out.First, err = firstFollow(ctx, tx, customerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// unfollowStore stops following a store, or every store of its chain, and
// answers which: written down here, their numbers counted by the caller.
func unfollowStore(ctx context.Context, tx pgx.Tx, customerID, brandID int64) ([]int64, error) {
	if err := lockProfiles(ctx, tx, customerID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `DELETE FROM customer_favorites f USING brands fb WHERE f.customer_id = $1 AND fb.id = f.brand_id
		AND (f.brand_id = $2 OR fb.chain_brand_id = (SELECT chain_brand_id FROM brands WHERE id = $2)) RETURNING f.brand_id, f.src_post_id, f.created_at`, customerID, brandID)
	if err != nil {
		return nil, err
	}
	type kept struct {
		brand int64
		from  *int64
		at    time.Time
	}
	was, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (kept, error) {
		var k kept
		return k, row.Scan(&k.brand, &k.from, &k.at)
	})
	if err != nil {
		return nil, err
	}
	var gone []int64
	for _, k := range was {
		gone = append(gone, k.brand)
		if err := tasteUnfollowed(ctx, tx, customerID, "b", k.brand, k.from, k.at); err != nil {
			return nil, err
		}
		if err := logFollow(ctx, tx, customerID, 0, k.brand, false, ""); err != nil {
			return nil, err
		}
	}
	return gone, nil
}

// FollowStore follows a store ("收藏" as it was, GS3) or stops. An outlet of
// a head office brand follows the brand: followed once, at the outlet it was
// followed at, and let go at every outlet (docs/CHAIN_DESIGN.md §8.3).
func (a *App) FollowStore(ctx context.Context, customerID int64, slug, source string, on bool) (*FollowState, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	out := &FollowState{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		*out = FollowState{}
		state := func() error {
			return tx.QueryRow(ctx, `SELECT `+favKept+`, coalesce((SELECT bool_or(f.starred) FROM customer_favorites f JOIN brands fb ON fb.id = f.brand_id
					WHERE f.customer_id = $1 AND (f.brand_id = br.id OR (br.chain_brand_id IS NOT NULL AND fb.chain_brand_id = br.chain_brand_id))), false),
					`+storeFollowersSQL+` FROM brands br WHERE br.id = $2`, customerID, br.ID).Scan(&out.Followed, &out.Starred, &out.Followers)
		}
		if !on {
			gone, err := unfollowStore(ctx, tx, customerID, br.ID)
			if err != nil {
				return err
			}
			if len(gone) > 0 {
				if err := recountBrands(ctx, tx, gone...); err != nil {
					return err
				}
				if err := recountPeople(ctx, tx, customerID); err != nil {
					return err
				}
			}
			return state()
		}
		if err := state(); err != nil {
			return err
		}
		if out.Followed {
			return nil
		}
		rules, err := readFollowRules(ctx, tx)
		if err != nil {
			return err
		}
		if err := followRoom(ctx, tx, rules, customerID, 0, br.ID); err != nil {
			return orFollowed(err, state, out)
		}
		// the post it was pressed on is kept when it is one of this store (or of its chain)
		kept, err := tx.Exec(ctx, `INSERT INTO customer_favorites (customer_id, branch_id, brand_id, source, src_post_id) VALUES ($1,$2,$3,$4,
				(SELECT p.id FROM posts p WHERE p.id = $5 AND p.author = 'brand' AND p.brand_id IN (SELECT x.id FROM brands x
					WHERE x.id = $3 OR x.chain_brand_id = (SELECT y.chain_brand_id FROM brands y WHERE y.id = $3))))
			ON CONFLICT DO NOTHING`, customerID, b.ID, br.ID, followSource(source), followPost(source))
		if err != nil {
			return err
		}
		// pressed twice at once, as FollowPerson has it
		if kept.RowsAffected() == 0 {
			return state()
		}
		if err := a.tasteFollowed(ctx, tx, customerID, "b", br.ID); err != nil {
			return err
		}
		if err := logFollow(ctx, tx, customerID, 0, br.ID, true, followSource(source)); err != nil {
			return err
		}
		if err := recountBrands(ctx, tx, br.ID); err != nil {
			return err
		}
		if err := recountPeople(ctx, tx, customerID); err != nil {
			return err
		}
		// the store's gift to a new follower (GS77): a coupon, once a lifetime
		gift, err := giveFollowGift(ctx, tx, b, br.ID, customerID)
		if err != nil {
			return err
		}
		if err := state(); err != nil {
			return err
		}
		out.Gift = gift
		out.First, err = firstFollow(ctx, tx, customerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// starRoom refuses one more "特别关注" past the limit (GS12): people and
// stores together. The caller holds the customer's own row, so two marked at
// once count each other. A store that closed takes no place: it is not in
// the list any more, and its mark could not be taken off (review bea0966
// B56-7, B56-9).
func starRoom(ctx context.Context, tx pgx.Tx, customerID int64) error {
	rules, err := readFollowRules(ctx, tx)
	if err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM customer_follows WHERE follower_id=$1 AND starred)
		+ (SELECT count(*) FROM customer_favorites f JOIN brands br ON br.id = f.brand_id AND br.status = 'active'
			JOIN branches b ON b.id = br.branch_id AND b.deleted_at IS NULL JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL
			WHERE f.customer_id=$1 AND f.starred)`, customerID).Scan(&n); err != nil {
		return err
	}
	if n >= rules.Star {
		return errFollowLimit("FOLLOW_STAR_MAX", rules.Star)
	}
	return nil
}

// StarPerson marks a person followed as "特别关注", or takes the mark off.
// They are not told (GS12).
func (a *App) StarPerson(ctx context.Context, customerID int64, handle string, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockProfiles(ctx, tx, customerID); err != nil {
			return err
		}
		var was bool
		err := tx.QueryRow(ctx, `SELECT f.starred FROM customer_follows f JOIN community_profiles p ON p.customer_id = f.target_id
			WHERE f.follower_id=$1 AND p.handle=$2 FOR UPDATE OF f`, customerID, handle).Scan(&was)
		if isNoRows(err) {
			return errNotFollowing
		}
		if err != nil || was == on {
			return err
		}
		if on {
			if err := starRoom(ctx, tx, customerID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE customer_follows f SET starred=$3, starred_at = CASE WHEN $3 THEN now() END FROM community_profiles p
			WHERE p.customer_id = f.target_id AND f.follower_id=$1 AND p.handle=$2`, customerID, handle, on)
		return err
	})
}

// StarStore marks a store followed as "特别关注", or takes the mark off.
func (a *App) StarStore(ctx context.Context, customerID int64, slug string, on bool) error {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return err
	}
	const kept = `f.customer_id = $1 AND f.brand_id IN (SELECT ob.id FROM brands ob, brands me WHERE me.id = $2
		AND (ob.id = me.id OR (me.chain_brand_id IS NOT NULL AND ob.chain_brand_id = me.chain_brand_id)))`
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockProfiles(ctx, tx, customerID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT f.starred FROM customer_favorites f WHERE `+kept+` FOR UPDATE`, customerID, br.ID)
		if err != nil {
			return err
		}
		was, err := pgx.CollectRows(rows, pgx.RowTo[bool])
		if err != nil {
			return err
		}
		if len(was) == 0 {
			return errNotFollowing
		}
		if slices.Contains(was, true) == on {
			return nil
		}
		if on {
			if err := starRoom(ctx, tx, customerID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE customer_favorites f SET starred=$3, starred_at = CASE WHEN $3 THEN now() END WHERE `+kept, customerID, br.ID, on)
		return err
	})
}

// RemoveFan takes a follower off the customer's own list (GS8). The
// follower is not told; they may follow again unless blocked.
func (a *App) RemoveFan(ctx context.Context, customerID int64, handle string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&id)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := lockProfiles(ctx, tx, customerID, id); err != nil {
			return err
		}
		gone, err := endFollow(ctx, tx, id, customerID)
		if err != nil || !gone {
			return err
		}
		if err := logFollow(ctx, tx, id, customerID, 0, false, "removed"); err != nil {
			return err
		}
		return recountPeople(ctx, tx, customerID, id)
	})
}

// endFollow takes the follow of one customer by another away, with what it
// had added to the follower's interests: whoever ends it, the follower by
// pressing again, the other by taking them off the list or by blocking, and
// a block by either (review 1184f67 B55b-6: only the first took it back).
// Their pages are locked already. It says whether there was one.
func endFollow(ctx context.Context, tx pgx.Tx, follower, target int64) (bool, error) {
	var from *int64
	var at time.Time
	err := tx.QueryRow(ctx, `DELETE FROM customer_follows WHERE follower_id=$1 AND target_id=$2 RETURNING src_post_id, created_at`,
		follower, target).Scan(&from, &at)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, tasteUnfollowed(ctx, tx, follower, "c", target, from, at)
}

// unfollowBoth ends the follows between two customers, both ways: one who
// blocks the other follows them no more and is followed no more (GS5, GS68).
func unfollowBoth(ctx context.Context, tx pgx.Tx, a, b int64) error {
	if err := lockProfiles(ctx, tx, a, b); err != nil {
		return err
	}
	one, err := endFollow(ctx, tx, a, b)
	if err != nil {
		return err
	}
	other, err := endFollow(ctx, tx, b, a)
	if err != nil || !one && !other {
		return err
	}
	return recountPeople(ctx, tx, a, b)
}

// dropFollowsOf ends every follow of an account that closes (GS11, GS71):
// who they follow, who follows them, the stores they keep, and the record
// of it. The numbers of the others are counted again; the pages of all of
// them are locked already (lockFollowsOf).
func dropFollowsOf(ctx context.Context, tx pgx.Tx, customerID int64) error {
	rows, err := tx.Query(ctx, `DELETE FROM customer_follows WHERE follower_id=$1 OR target_id=$1
		RETURNING CASE WHEN follower_id=$1 THEN target_id ELSE follower_id END`, customerID)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `DELETE FROM customer_favorites WHERE customer_id=$1 RETURNING brand_id`, customerID)
	if err != nil {
		return err
	}
	brands, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM follow_log WHERE customer_id=$1 OR target_customer=$1`, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM follow_skips WHERE customer_id=$1 OR (kind = 'person' AND target_id=$1)`, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM follow_mutuals WHERE low_id=$1 OR high_id=$1`, customerID); err != nil {
		return err
	}
	// what the platform thought of their followers, or of them as one
	if _, err := tx.Exec(ctx, `DELETE FROM follow_suspects WHERE customer_id=$1`, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM fake_fans WHERE customer_id=$1 OR target_customer=$1`, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE follow_suspects SET fans = array_remove(fans, $1) WHERE $1 = ANY(fans)`, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM follow_visits WHERE customer_id=$1`, customerID); err != nil {
		return err
	}
	if err := recountPeople(ctx, tx, people...); err != nil {
		return err
	}
	return recountBrands(ctx, tx, brands...)
}

// PersonFollow is what a person's page and card say of following them (GS15, GS48, GS51).
type PersonFollow struct {
	Followers int `json:"followers"`
	Following int `json:"following"`
	// Followed: the reader follows them; FollowsMe: they follow the reader;
	// Starred: "特别关注"
	Followed  bool `json:"followed,omitempty"`
	FollowsMe bool `json:"follows_me,omitempty"`
	Starred   bool `json:"starred,omitempty"`
	// Can: a follow button shows, pressed or not ("" when it does not);
	// "closed": it shows grey, they take no new followers (GS7)
	Can string `json:"can,omitempty"`
	// Lists: the reader may open their two lists (GS17)
	Lists bool `json:"lists,omitempty"`
}

// personFollow answers the numbers and the button of a page the reader may
// see (seePerson said so: not hidden).
func (a *App) personFollow(ctx context.Context, v PostViewer, s *personSeen) (*PersonFollow, error) {
	out := &PersonFollow{}
	var ok, public bool
	if err := a.DB.QueryRow(ctx, `SELECT followers, following, follow_ok, lists_public FROM community_profiles WHERE customer_id=$1`, s.id).
		Scan(&out.Followers, &out.Following, &ok, &public); err != nil {
		return nil, err
	}
	out.Lists = s.mine || public || v.Platform
	if s.mine {
		return out, nil
	}
	if v.CustomerID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT starred FROM customer_follows WHERE follower_id=$1 AND target_id=$2), false),
				EXISTS (SELECT 1 FROM customer_follows WHERE follower_id=$1 AND target_id=$2),
				EXISTS (SELECT 1 FROM customer_follows WHERE follower_id=$2 AND target_id=$1)`, v.CustomerID, s.id).
			Scan(&out.Starred, &out.Followed, &out.FollowsMe); err != nil {
			return nil, err
		}
	}
	// one not signed in sees the button too: pressing it asks them to sign in
	out.Can = "closed"
	if out.Followed || ok {
		out.Can = "yes"
	}
	return out, nil
}

// StoreFollow is what a store's page and card say of following it (GS50).
type StoreFollow struct {
	Followers int  `json:"followers"`
	Followed  bool `json:"followed,omitempty"`
	Starred   bool `json:"starred,omitempty"`
}

// StoreFollowOf answers a store's followers, and whether the customer (0:
// nobody) follows it.
func (a *App) StoreFollowOf(ctx context.Context, customerID, brandID int64) (*StoreFollow, error) {
	out := &StoreFollow{}
	err := a.DB.QueryRow(ctx, `SELECT `+storeFollowersSQL+`, $1::bigint <> 0 AND `+favKept+`,
			coalesce((SELECT bool_or(f.starred) FROM customer_favorites f JOIN brands fb ON fb.id = f.brand_id
				WHERE f.customer_id = $1 AND (f.brand_id = br.id OR (br.chain_brand_id IS NOT NULL AND fb.chain_brand_id = br.chain_brand_id))), false)
		FROM brands br WHERE br.id = $2`, customerID, brandID).Scan(&out.Followers, &out.Followed, &out.Starred)
	if isNoRows(err) {
		return out, nil
	}
	return out, err
}

// StoreFollowBySlug is StoreFollowOf for the store a page names by its
// address, the brand FollowStore would follow there: what its button "关注"
// shows, to anyone.
func (a *App) StoreFollowBySlug(ctx context.Context, customerID int64, slug string) (*StoreFollow, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	return a.StoreFollowOf(ctx, customerID, br.ID)
}

// checkFollowCounts compares the kept numbers of following with the rows
// they count (stored_check.go): those whose follows changed since a moment,
// and one part in thirty of the rest. A number that is not right is counted
// again at once and leaves a line; it is no amount. The record of follows
// older than 90 days goes with it.
func (a *App) checkFollowCounts(ctx context.Context, since time.Time, part int) (checked int, faults []storedFault, err error) {
	if _, err := a.DB.Exec(ctx, `DELETE FROM follow_log WHERE at < now() - interval '90 days'`); err != nil {
		return 0, nil, err
	}
	if _, err := a.DB.Exec(ctx, `DELETE FROM follow_skips WHERE created_at < now() - make_interval(days => $1)`, followSkipDays); err != nil {
		return 0, nil, err
	}
	// who opened the page "关注" is kept only so that nobody counts twice a day
	if _, err := a.DB.Exec(ctx, `DELETE FROM follow_visits WHERE day < current_date - 3`); err != nil {
		return 0, nil, err
	}
	var people, brands []int64
	err = rowsEach(ctx, a.DB, `SELECT cp.customer_id, cp.followers, cp.following, `+followersSQL+`, `+followingSQL+` FROM community_profiles cp
		WHERE ($2 < 0 OR cp.customer_id % $3 = $2 OR cp.customer_id IN (SELECT customer_id FROM follow_log WHERE at >= $1
			UNION SELECT target_customer FROM follow_log WHERE at >= $1 AND target_customer IS NOT NULL))`,
		[]any{since, part, storedCheckParts}, func(r pgx.Rows) error {
			var id int64
			var f, g, lf, lg int
			if err := r.Scan(&id, &f, &g, &lf, &lg); err != nil {
				return err
			}
			checked++
			if f != lf || g != lg {
				people = append(people, id)
				faults = append(faults, storedFault{Kind: faultFollowCount, RefID: id, Part: "person", Stored: fmt.Sprint(f, g), Live: fmt.Sprint(lf, lg)})
			}
			return nil
		})
	if err != nil {
		return checked, faults, err
	}
	err = rowsEach(ctx, a.DB, `SELECT br.id, br.followers, `+brandFollowersSQL+` FROM brands br
		WHERE ($2 < 0 OR br.id % $3 = $2 OR br.id IN (SELECT target_brand FROM follow_log WHERE at >= $1 AND target_brand IS NOT NULL))`,
		[]any{since, part, storedCheckParts}, func(r pgx.Rows) error {
			var id int64
			var f, lf int
			if err := r.Scan(&id, &f, &lf); err != nil {
				return err
			}
			checked++
			if f != lf {
				brands = append(brands, id)
				faults = append(faults, storedFault{Kind: faultFollowCount, RefID: id, Part: "brand", Stored: fmt.Sprint(f), Live: fmt.Sprint(lf)})
			}
			return nil
		})
	if err != nil {
		return checked, faults, err
	}
	return checked, faults, a.inTx(ctx, func(tx pgx.Tx) error {
		if err := recountPeople(ctx, tx, people...); err != nil {
			return err
		}
		return recountBrands(ctx, tx, brands...)
	})
}
