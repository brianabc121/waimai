package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The lists of following (docs/FOLLOW_DESIGN.md §8): the people and the
// stores an account follows, and who follows it. Its own are the account's
// to read and to tend; another's only when they said so (GS17, GS36).

const (
	followListSize = 30
	followListMax  = 5000
)

var errFollowListsPrivate = Err(http.StatusForbidden, "FOLLOW_LISTS_PRIVATE", "their lists are not public")

// FollowRow is one line of a list: a person or a store.
type FollowRow struct {
	Face PostFace `json:"face"`
	// a person's line under their name; a store's brand, and whether it
	// takes orders now
	Bio     string `json:"bio,omitempty"`
	BrandID int64  `json:"brand_id,omitempty"`
	Open    *bool  `json:"open,omitempty"`
	// Followers of the account
	Followers int `json:"followers"`
	// Followed: the reader follows them; FollowsMe: they follow the reader
	Followed  bool `json:"followed,omitempty"`
	FollowsMe bool `json:"follows_me,omitempty"`
	// Can: the line has a follow button ("closed": grey, they take no new
	// followers); none on the reader's own line
	Can string `json:"can,omitempty"`
	// in the reader's own lists: "特别关注", since when, and a follower
	// who came since the list of followers was last read (GS35)
	Starred bool       `json:"starred,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	New     bool       `json:"new,omitempty"`
	// Hidden: followed before they made their page theirs alone; they stay
	// in the reader's own list, with nothing of theirs to read (GS6)
	Hidden bool `json:"hidden,omitempty"`
}

// FollowList is a page of one of the three lists, and how long each is (GS33).
type FollowList struct {
	Rows []FollowRow `json:"rows"`
	// Next is the cursor of the next page, none at the end
	Next   string `json:"next,omitempty"`
	People int    `json:"people"`
	Stores int    `json:"stores"`
	Fans   int    `json:"fans"`
	// NewFans: followers since the reader's own list of them was last read
	NewFans int `json:"new_fans,omitempty"`
	// Mine: the lists are the reader's own; Public: and others may read
	// them too (GS17), which the page says under them
	Mine   bool `json:"mine,omitempty"`
	Public bool `json:"public,omitempty"`
}

// FollowListQuery is which list, and what of it.
type FollowListQuery struct {
	// Tab: people, stores, fans
	Tab string
	// Q: a part of a name
	Q string
	// Sort: "" the last followed first, "posted" who wrote last first (GS34)
	Sort string
	// After: the cursor the page before ended with; Gone: how many of the
	// lines read so far have left the list since
	After string
	Gone  int
}

// MyFollows is a page of the customer's own lists.
func (a *App) MyFollows(ctx context.Context, customerID int64, q FollowListQuery) (*FollowList, error) {
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	return a.followList(ctx, customerID, customerID, q)
}

// PersonFollows is a page of another's lists, for one they let read them
// (GS17): the lists are closed unless their owner opened them, and never
// read through a page the reader may not see.
func (a *App) PersonFollows(ctx context.Context, v PostViewer, handle string, q FollowListQuery) (*FollowList, error) {
	s, err := a.seePerson(ctx, v, handle)
	if err != nil {
		return nil, err
	}
	if s.mine {
		return a.followList(ctx, s.id, s.id, q)
	}
	var public bool
	if err := a.DB.QueryRow(ctx, `SELECT lists_public FROM community_profiles WHERE customer_id=$1`, s.id).Scan(&public); err != nil {
		return nil, err
	}
	if s.hidden || !public && !v.Platform {
		return nil, errFollowListsPrivate
	}
	return a.followList(ctx, s.id, v.CustomerID, q)
}

// followList reads a page of the owner's lists for a reader (0: nobody
// signed in). In another's list nobody is named whose page is theirs alone,
// nor one blocked by the reader or blocking them (GS36).
func (a *App) followList(ctx context.Context, owner, reader int64, q FollowListQuery) (*FollowList, error) {
	if !slices.Contains([]string{"people", "stores", "fans"}, q.Tab) {
		return nil, ErrValidation("unknown list")
	}
	if !slices.Contains([]string{"", "posted"}, q.Sort) {
		return nil, ErrValidation("unknown order")
	}
	q.Q = strings.TrimSpace(q.Q)
	if len([]rune(q.Q)) > 40 {
		return nil, ErrValidation("search for at most 40 characters")
	}
	// where the page starts, and, further down the owner's own followers,
	// when the list was last read before the first page was: that page made
	// it now, and those below it are no less new (review bea0966 B56-13)
	offset := 0
	var before *time.Time
	if q.After != "" {
		at, was, more := strings.Cut(q.After, ".")
		n, err := strconv.Atoi(at)
		if err != nil || n < 0 || n > followListMax {
			return nil, ErrValidation("unknown cursor")
		}
		offset = n
		if more {
			us, err := strconv.ParseInt(was, 10, 64)
			if err != nil || us < 0 {
				return nil, ErrValidation("unknown cursor")
			}
			t := time.UnixMicro(us)
			before = &t
		}
		// so many of the lines above left the list since (removed, let go):
		// the rest moved up by that (review bea0966 F30a-11)
		offset = max(offset-max(q.Gone, 0), 0)
	}
	own := owner == reader
	out := &FollowList{Rows: []FollowRow{}, Mine: own}
	var seen *time.Time
	// how long each list is: the stores as the list has them, those still open
	var public bool
	if err := a.DB.QueryRow(ctx, `SELECT cp.followers, cp.fans_seen_at, cp.lists_public, (SELECT count(*) FROM customer_follows f WHERE f.follower_id = cp.customer_id),
			(SELECT count(*) FROM customer_favorites f JOIN brands br ON br.id = f.brand_id AND br.status = 'active'
				JOIN branches b ON b.id = br.branch_id AND b.deleted_at IS NULL WHERE f.customer_id = cp.customer_id
				AND EXISTS (SELECT 1 FROM merchants m WHERE m.id = b.merchant_id AND m.deleted_at IS NULL))
		FROM community_profiles cp WHERE cp.customer_id=$1`, owner).Scan(&out.Fans, &seen, &public, &out.People, &out.Stores); err != nil {
		return nil, err
	}
	out.Public = own && public
	if before != nil {
		seen = before
	}
	if own {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_follows f
			WHERE f.target_id=$1 AND ($2::timestamptz IS NULL OR f.created_at > $2) AND `+notFakePersonSQL, owner, seen).Scan(&out.NewFans); err != nil {
			return nil, err
		}
	}
	var err error
	if q.Tab == "stores" {
		out.Rows, err = a.followStores(ctx, owner, reader, q, offset)
	} else {
		out.Rows, err = a.followPeople(ctx, owner, reader, seen, q, offset)
	}
	if err != nil {
		return nil, err
	}
	if len(out.Rows) > followListSize {
		out.Rows = out.Rows[:followListSize]
		if offset+followListSize <= followListMax {
			out.Next = strconv.Itoa(offset + followListSize)
			if own && q.Tab == "fans" {
				var us int64
				if seen != nil {
					us = seen.UnixMicro()
				}
				out.Next += "." + strconv.FormatInt(us, 10)
			}
		}
	}
	// the list of followers was read: who is in it is new no more (GS35)
	if own && q.Tab == "fans" && q.After == "" && q.Q == "" {
		if _, err := a.DB.Exec(ctx, `UPDATE community_profiles SET fans_seen_at = now() WHERE customer_id=$1`, owner); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// followPeople reads the people an account follows, or those who follow it.
func (a *App) followPeople(ctx context.Context, owner, reader int64, seen *time.Time, q FollowListQuery, offset int) ([]FollowRow, error) {
	own := owner == reader
	// x is the other end of each follow: whom the owner follows, or who follows them
	x, mine := `f.target_id`, `f.follower_id`
	real := `true`
	if q.Tab == "fans" {
		// those the platform found made up are in no list, as in no number (GS82)
		x, mine, real = `f.follower_id`, `f.target_id`, notFakePersonSQL
	}
	order := `f.created_at DESC, ` + x + ` DESC`
	if q.Sort == "posted" {
		order = `(SELECT max(p.publish_at) FROM posts p WHERE p.customer_id = ` + x + ` AND ` + followPersonPostSQL + `) DESC NULLS LAST, ` + order
	}
	type line struct {
		id  int64
		row FollowRow
	}
	var lines []line
	var ids []int64
	err := rowsEach(ctx, a.DB, `SELECT `+x+`, tp.visibility = 'self', tp.bio, tp.followers, f.starred, f.created_at, tp.follow_ok,
			EXISTS (SELECT 1 FROM customer_follows y WHERE y.follower_id = $2 AND y.target_id = `+x+`),
			EXISTS (SELECT 1 FROM customer_follows y WHERE y.follower_id = `+x+` AND y.target_id = $2)
		FROM customer_follows f JOIN community_profiles tp ON tp.customer_id = `+x+` JOIN customers c ON c.id = `+x+`
		WHERE `+mine+` = $1 AND c.closed_at IS NULL AND tp.off_at IS NULL AND `+real+`
			AND ($3 OR `+x+` = $2 OR (tp.visibility <> 'self' AND NOT EXISTS (SELECT 1 FROM customer_blocks k
				WHERE (k.customer_id = $2 AND k.blocked_id = `+x+`) OR (k.customer_id = `+x+` AND k.blocked_id = $2))))
			AND ($4 = '' OR strpos(lower(coalesce(nullif(c.nickname, ''), '食客')), lower($4)) > 0)
		ORDER BY `+order+` LIMIT $5 OFFSET $6`, []any{owner, reader, own, q.Q, followListSize + 1, offset}, func(r pgx.Rows) error {
		var l line
		var starred, ok bool
		var at time.Time
		if err := r.Scan(&l.id, &l.row.Hidden, &l.row.Bio, &l.row.Followers, &starred, &at, &ok, &l.row.Followed, &l.row.FollowsMe); err != nil {
			return err
		}
		switch {
		case l.id == reader:
		case l.row.Hidden:
			// nothing of a page that is theirs alone, and no way to follow it (GS6, GS16)
			l.row.Bio, l.row.Followers = "", 0
			if l.row.Followed {
				l.row.Can = "yes"
			}
		case l.row.Followed || ok:
			l.row.Can = "yes"
		default:
			l.row.Can = "closed"
		}
		if own {
			l.row.At = &at
			if q.Tab == "fans" {
				l.row.New = seen == nil || at.After(*seen)
			} else {
				l.row.Starred = starred
			}
		}
		lines = append(lines, l)
		ids = append(ids, l.id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	out := []FollowRow{}
	for _, l := range lines {
		l.row.Face = faces[l.id]
		out = append(out, l.row)
	}
	return out, nil
}

// followStores reads the stores an account follows: one line for the brand
// it was followed at, which for an outlet stands for its head office brand.
func (a *App) followStores(ctx context.Context, owner, reader int64, q FollowListQuery, offset int) ([]FollowRow, error) {
	own := owner == reader
	order := `f.created_at DESC, f.brand_id DESC`
	if q.Sort == "posted" {
		order = `(SELECT max(p.publish_at) FROM posts p WHERE p.brand_id = f.brand_id AND ` + followBrandPostSQL + `) DESC NULLS LAST, ` + order
	}
	type line struct {
		brand, branch int64
		row           FollowRow
	}
	var lines []line
	var brands, branches []int64
	// $1 is the reader for favKept
	err := rowsEach(ctx, a.DB, `SELECT br.id, br.branch_id, `+storeFollowersSQL+`, f.starred, f.created_at, $1::bigint <> 0 AND `+favKept+`
		FROM customer_favorites f JOIN brands br ON br.id = f.brand_id JOIN branches b ON b.id = br.branch_id
		WHERE f.customer_id = $2 AND br.status = 'active' AND b.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM merchants m WHERE m.id = b.merchant_id AND m.deleted_at IS NULL)
			AND ($3 = '' OR strpos(lower(CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name || ' ' || b.name_en
				ELSE br.name || ' ' || br.name_en END), lower($3)) > 0)
		ORDER BY `+order+` LIMIT $4 OFFSET $5`, []any{reader, owner, q.Q, followListSize + 1, offset}, func(r pgx.Rows) error {
		var l line
		var starred bool
		var at time.Time
		if err := r.Scan(&l.brand, &l.branch, &l.row.Followers, &starred, &at, &l.row.Followed); err != nil {
			return err
		}
		l.row.BrandID, l.row.Can = l.brand, "yes"
		if own {
			l.row.Starred, l.row.At = starred, &at
		}
		lines = append(lines, l)
		brands, branches = append(brands, l.brand), append(branches, l.branch)
		return nil
	})
	if err != nil {
		return nil, err
	}
	faces, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	open, err := a.branchesOpen(ctx, branches)
	if err != nil {
		return nil, err
	}
	out := []FollowRow{}
	for _, l := range lines {
		l.row.Face = faces[l.brand]
		o := open[l.branch]
		l.row.Open = &o
		out = append(out, l.row)
	}
	return out, nil
}
