package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reading the plaza and writing in it as an account of the platform
// (docs/OPS_API_DESIGN.md §7, YY25–YY33) and following (YY17): what a key
// reads is what a customer signed in reads; what it writes goes through
// the community's checks as anyone's, under the platform's own numbers.

// errOpsTurnedOff: the customer said no to the platform's accounts (YY18).
var errOpsTurnedOff = Err(http.StatusForbidden, "OPS_TURNED_OFF", "they said no to the platform's accounts: no comments, follows or messages")

func errOpsLimit(limit string, n int) *Error {
	return ErrD(http.StatusTooManyRequests, "OPS_LIMIT", fmt.Sprintf("that is all for today (%s: %d)", limit, n),
		map[string]any{"limit": limit, "max": n})
}

// opsDayStart is when the platform's day began.
const opsDayStart = `(date_trunc('day', now() AT TIME ZONE '` + opsZone + `') AT TIME ZONE '` + opsZone + `')`

// opsCommentRoom is what an account of the platform may write under a post
// (YY27–YY30), asked inside AddComment with the post and the writer locked:
// not under the post of one who said no; one comment of its own under a
// post and three of every account's; answers only to one who answered it;
// so many a day, of its city's, and not too soon after the last.
func opsCommentRoom(ctx context.Context, tx pgx.Tx, accountID, postID, postCustomer, replyTo int64) error {
	rules, err := readOpsRules(ctx, tx)
	if err != nil {
		return err
	}
	if rules.Off {
		return errOpsOff
	}
	if postCustomer != 0 && postCustomer != accountID {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT ops_ok FROM community_profiles WHERE customer_id=$1), true)`, postCustomer).
			Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errOpsTurnedOff
		}
	}
	var mine, all int
	if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM post_comments WHERE post_id=$2 AND customer_id=$1 AND parent_id IS NULL AND status NOT IN ('deleted', 'removed')),
			(SELECT count(*) FROM post_comments c JOIN customers o ON o.id = c.customer_id AND o.ops_at IS NOT NULL
				WHERE c.post_id=$2 AND c.parent_id IS NULL AND c.status NOT IN ('deleted', 'removed'))`, accountID, postID).Scan(&mine, &all); err != nil {
		return err
	}
	if err := opsCommentPace(ctx, tx, rules, accountID); err != nil {
		return err
	}
	if replyTo == 0 {
		if mine >= 1 {
			return ErrD(http.StatusConflict, "OPS_ONE_HERE", "an account writes one comment of its own under a post", map[string]any{"limit": "account_post"})
		}
		if all >= rules.CommentPost {
			return ErrD(http.StatusConflict, "OPS_ENOUGH_HERE", fmt.Sprintf("the platform's accounts write at most %d comments under a post", rules.CommentPost),
				map[string]any{"limit": "post_all", "max": rules.CommentPost})
		}
		return nil
	}
	// below the comments it answers only one who answered it (YY28)
	// — or who wrote under a post of its own, as the inbox lists them (YY26,
	// review bea0966 B54a-17)
	var answered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_comments c
			LEFT JOIN post_comments r ON r.id = c.reply_to LEFT JOIN post_comments t ON t.id = c.parent_id
		WHERE c.id=$2 AND c.post_id=$3 AND coalesce(c.customer_id, 0) <> $1
			AND (r.customer_id = $1 OR (t.customer_id = $1 AND c.reply_to = t.id) OR ($4 AND c.parent_id IS NULL)))`,
		accountID, replyTo, postID, postCustomer == accountID).Scan(&answered); err != nil {
		return err
	}
	if !answered {
		return ErrD(http.StatusForbidden, "OPS_REPLY_RULE", "an account of the platform answers only one who answered it", map[string]any{"field": "reply_to"})
	}
	return nil
}

// opsCommentPace: an account's comments under posts and under the news
// together (YY30): so many a day, so many of its city's, not too soon
// after its last.
func opsCommentPace(ctx context.Context, tx pgx.Tx, rules OpsRules, accountID int64) error {
	var day, city int
	var last *time.Time
	if err := tx.QueryRow(ctx, `WITH mine AS (SELECT plaza_id FROM community_profiles WHERE customer_id=$1),
			said AS (SELECT customer_id, created_at FROM post_comments WHERE created_at >= `+opsDayStart+`
				UNION ALL SELECT customer_id, created_at FROM news_comments WHERE created_at >= `+opsDayStart+` AND customer_id IS NOT NULL)
		SELECT (SELECT count(*) FROM said WHERE customer_id=$1),
			(SELECT count(*) FROM said s JOIN customers o ON o.id = s.customer_id AND o.ops_at IS NOT NULL
				JOIN community_profiles op ON op.customer_id = o.id WHERE op.plaza_id IS NOT DISTINCT FROM (SELECT plaza_id FROM mine)),
			greatest((SELECT max(created_at) FROM post_comments WHERE customer_id=$1), (SELECT max(created_at) FROM news_comments WHERE customer_id=$1))`,
		accountID).Scan(&day, &city, &last); err != nil {
		return err
	}
	switch {
	case day >= rules.CommentDay:
		return errOpsLimit("account_day", rules.CommentDay)
	case city >= rules.CommentCityDay:
		return errOpsLimit("city_day", rules.CommentCityDay)
	}
	if gap := time.Duration(rules.CommentGap) * time.Second; last != nil && time.Since(*last) < gap {
		return errTooSoon(gap - time.Since(*last))
	}
	return nil
}

// OpsCommentIn is a comment written as an account.
type OpsCommentIn struct {
	AccountID int64  `json:"account_id"`
	Body      string `json:"body"`
	Lang      string `json:"lang"`
	ReplyTo   int64  `json:"reply_to"`
	// Anyway: sent again as it is after the community's reminder (FEED_PLAZA_DESIGN §8.4)
	Anyway bool `json:"anyway"`
}

// OpsComment writes a comment as an account of the platform (YY27–YY31).
// It goes through the community's checks as a customer's does: the words,
// the contact patterns, the model's look (YY23).
func (a *App) OpsComment(ctx context.Context, key *OpsKey, postID int64, in OpsCommentIn) (*SavedComment, error) {
	o, _, err := a.opsWriter(ctx, a.DB, key, in.AccountID)
	if err != nil {
		return nil, err
	}
	saved, err := a.AddComment(ctx, o.ID, postID, CommentIn{Body: in.Body, Lang: in.Lang, ReplyTo: in.ReplyTo, Anyway: in.Anyway})
	if err != nil {
		return nil, err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "comment.create", Kind: "comment", ObjectID: saved.ID,
		PlazaID: o.PlazaID, Detail: map[string]any{"post_id": postID, "reply_to": in.ReplyTo, "status": saved.Status}}, nil)
	return saved, nil
}

// OpsDeleteComment takes down a comment one of the key's accounts wrote (YY33).
func (a *App) OpsDeleteComment(ctx context.Context, key *OpsKey, id int64) error {
	var who int64
	err := a.DB.QueryRow(ctx, `SELECT c.customer_id FROM post_comments c JOIN customers o ON o.id = c.customer_id AND o.ops_at IS NOT NULL
		WHERE c.id=$1`, id).Scan(&who)
	if isNoRows(err) {
		return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
	} else if err != nil {
		return err
	}
	o, err := a.OpsAccountOf(ctx, key, who)
	if err != nil {
		return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
	}
	if err := a.DeleteMyComment(ctx, o.ID, id); err != nil {
		return err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "comment.delete", Kind: "comment", ObjectID: id, PlazaID: o.PlazaID}, nil)
	return nil
}

// OpsPost is a post as a key reads it: as a customer signed in reads it,
// with who wrote it said plainly (YY25) and whether an account of the
// platform has written under it.
type OpsPost struct {
	FeedPost
	// AuthorKind: customer, brand, ops
	AuthorKind   string `json:"author_kind"`
	OpsCommented bool   `json:"ops_commented"`
}

// opsViewer is who the key reads as: one of its accounts (its blocks and
// the blocks of it count), or a customer signed in with none.
func (a *App) opsViewer(ctx context.Context, key *OpsKey, as int64, lang string) (PostViewer, error) {
	v := PostViewer{Lang: lang}
	if as == 0 {
		return v, nil
	}
	o, err := a.OpsAccountOf(ctx, key, as)
	if err != nil {
		return v, err
	}
	v.CustomerID = o.ID
	return v, nil
}

func (a *App) opsPosts(ctx context.Context, list []FeedPost) ([]OpsPost, error) {
	out := make([]OpsPost, len(list))
	ids := make([]int64, len(list))
	for i, p := range list {
		out[i] = OpsPost{FeedPost: p, AuthorKind: p.Author.Kind}
		if p.Author.Ops != nil {
			out[i].AuthorKind = "ops"
		}
		ids[i] = p.ID
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT c.post_id FROM post_comments c JOIN customers o ON o.id = c.customer_id AND o.ops_at IS NOT NULL
		WHERE c.post_id = ANY($1) AND c.status NOT IN ('deleted', 'removed')`, ids)
	if err != nil {
		return nil, err
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].OpsCommented = slices.Contains(done, out[i].ID)
	}
	return out, nil
}

// OpsFeedPage is a page of a city's plaza as a key reads it.
type OpsFeedPage struct {
	Posts []OpsPost `json:"posts"`
	More  bool      `json:"more"`
	City  PlazaCity `json:"city"`
}

// OpsFeed is a page of a city's plaza (YY25): tab latest (the default) or hot.
func (a *App) OpsFeed(ctx context.Context, key *OpsKey, plazaID, as int64, tab string, offset int, lang string) (*OpsFeedPage, error) {
	v, err := a.opsViewer(ctx, key, as, lang)
	if err != nil {
		return nil, err
	}
	q := PlazaQuery{Tab: "new", Offset: offset, Lang: lang, Full: true}
	switch tab {
	case "", "latest":
	case "hot":
		q.Tab = "hot"
	default:
		return nil, OpenFieldError("tab", "latest or hot")
	}
	p, err := a.PlazaFeed(ctx, v, plazaID, q)
	if err != nil {
		return nil, err
	}
	posts, err := a.opsPosts(ctx, p.Posts)
	if err != nil {
		return nil, err
	}
	return &OpsFeedPage{Posts: posts, More: p.More, City: p.City}, nil
}

// OpsPostOf is one post with every comment under it.
func (a *App) OpsPostOf(ctx context.Context, key *OpsKey, id, as int64, lang string) (*OpsPost, error) {
	v, err := a.opsViewer(ctx, key, as, lang)
	if err != nil {
		return nil, err
	}
	p, err := a.PostDetail(ctx, v, id)
	if err != nil {
		return nil, err
	}
	out, err := a.opsPosts(ctx, []FeedPost{*p})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// OpsInboxItem is one answer to an account of the platform (YY26): a
// comment under one of its posts, or an answer to one of its comments.
type OpsInboxItem struct {
	ID        int64     `json:"id"`
	PostID    int64     `json:"post_id"`
	Kind      string    `json:"kind"` // comment, reply
	AccountID int64     `json:"account_id"`
	Author    PostFace  `json:"author"`
	Body      string    `json:"body"`
	At        time.Time `json:"at"`
	// ReplyTo: the account's comment it answers
	ReplyTo int64 `json:"reply_to,omitempty"`
}

// OpsInboxHold: a comment is in the inbox once it has been out so long, so
// that one out a moment before it, its writing not finished yet, is not
// passed over.
var OpsInboxHold = 3 * time.Second

// OpsInbox lists the answers to the key's accounts that came out after
// since, oldest first, a hundred at a time; next is what to ask with the
// next time. The order is the one they came out in, not that of their
// numbers: one held for a person comes out after later ones, and a script
// that went by the numbers never read it (review bea0966 B54a-3).
func (a *App) OpsInbox(ctx context.Context, key *OpsKey, since int64) (out []OpsInboxItem, next int64, more bool, err error) {
	rows, err := a.DB.Query(ctx, `SELECT c.out_no, c.id, c.post_id, CASE WHEN r.customer_id = o.id THEN 'reply' ELSE 'comment' END, o.id,
			coalesce(c.customer_id, 0), coalesce(c.brand_id, 0), c.body, c.created_at, CASE WHEN r.customer_id = o.id THEN r.id ELSE 0 END
		FROM post_comments c JOIN posts p ON p.id = c.post_id
		LEFT JOIN post_comments r ON r.id = c.reply_to
		JOIN customers o ON o.id = CASE WHEN r.customer_id IS NOT NULL AND EXISTS (SELECT 1 FROM customers x WHERE x.id = r.customer_id
				AND x.ops_at IS NOT NULL) THEN r.customer_id ELSE p.customer_id END
			AND o.ops_at IS NOT NULL
		LEFT JOIN community_profiles op ON op.customer_id = o.id
		WHERE c.out_no > $1 AND c.out_at <= now() - make_interval(secs => $4) AND c.status = 'published' AND coalesce(c.customer_id, 0) <> o.id
			AND (r.customer_id = o.id OR (p.customer_id = o.id AND c.reply_to IS NULL))
			AND ((cardinality($2::bigint[]) = 0 AND cardinality($3::bigint[]) = 0) OR o.id = ANY($2) OR op.plaza_id = ANY($3))
		ORDER BY c.out_no LIMIT 101`, since, key.AccountIDs, key.PlazaIDs, OpsInboxHold.Seconds())
	if err != nil {
		return nil, since, false, err
	}
	type raw struct {
		OpsInboxItem
		no, customer, brand int64
	}
	var list []raw
	var people, brands []int64
	for rows.Next() {
		var x raw
		if err := rows.Scan(&x.no, &x.ID, &x.PostID, &x.Kind, &x.AccountID, &x.customer, &x.brand, &x.Body, &x.At, &x.ReplyTo); err != nil {
			rows.Close()
			return nil, since, false, err
		}
		if x.brand != 0 {
			brands = append(brands, x.brand)
		} else {
			people = append(people, x.customer)
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, since, false, err
	}
	if more = len(list) > 100; more {
		list = list[:100]
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, since, false, err
	}
	cf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, since, false, err
	}
	out, next = []OpsInboxItem{}, since
	for _, x := range list {
		next = x.no
		if x.brand != 0 {
			x.Author = bf[x.brand]
		} else {
			x.Author = cf[x.customer]
		}
		out = append(out, x.OpsInboxItem)
	}
	return out, next, more, nil
}

// ---- following (YY17) ----

// OpsFollowState is what came of a follow.
type OpsFollowState struct {
	Followed bool `json:"followed"`
}

// opsFollowRoom refuses a new follow past the account's numbers: so many a
// day, so many at all (YY17); and any while the platform stopped following
// for everyone (review bea0966 B54a-28). The pages of the account and of the
// person it follows (0: a store) are locked first, and the account after: a
// customer who follows the account this moment holds both pages and waits
// for the account's row (review 1184f67 B55b-1).
func opsFollowRoom(ctx context.Context, tx pgx.Tx, rules OpsRules, accountID, person int64) error {
	fr, err := readFollowRules(ctx, tx)
	if err != nil {
		return err
	}
	if fr.Paused {
		return errFollowPaused
	}
	if err := lockProfiles(ctx, tx, accountID, person); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, accountID); err != nil {
		return err
	}
	var day, total int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM follow_log WHERE customer_id=$1 AND followed AND at >= `+opsDayStart+`),
			`+opsFollowingSQL+``, accountID).Scan(&day, &total); err != nil {
		return err
	}
	switch {
	case day >= rules.FollowDay:
		return errOpsLimit("follow_day", rules.FollowDay)
	case total >= rules.FollowMax:
		return errOpsLimit("follow_max", rules.FollowMax)
	}
	return nil
}

const opsFollowingSQL = `((SELECT count(*) FROM customer_follows WHERE follower_id=$1) + (SELECT count(*) FROM customer_favorites WHERE customer_id=$1))`

// OpsFollowPerson follows a customer as an account of the platform, or
// stops (YY17). The one followed sees it among their followers and is told
// as of anyone's; their number does not count it (YY16). Not one who said no
// to the platform's accounts, blocked it or was blocked, whose page is only
// theirs, who takes no followers, or who took it off their list in the last
// 90 days.
func (a *App) OpsFollowPerson(ctx context.Context, key *OpsKey, accountID int64, handle string, on bool) (*OpsFollowState, error) {
	o, rules, err := a.opsWriter(ctx, a.DB, key, accountID)
	if err != nil {
		return nil, err
	}
	out := &OpsFollowState{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var vis string
		var ok, off, opsOK bool
		err := tx.QueryRow(ctx, `SELECT p.customer_id, p.visibility, p.follow_ok, p.off_at IS NOT NULL, p.ops_ok FROM community_profiles p
			JOIN customers c ON c.id = p.customer_id WHERE p.handle=$1 AND c.closed_at IS NULL`, handle).Scan(&id, &vis, &ok, &off, &opsOK)
		if isNoRows(err) {
			return errPersonNotFound
		}
		if err != nil {
			return err
		}
		if id == o.ID {
			return errFollowSelf
		}
		if !on {
			if err := lockProfiles(ctx, tx, o.ID, id); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `DELETE FROM customer_follows WHERE follower_id=$1 AND target_id=$2`, o.ID, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if err := logFollow(ctx, tx, o.ID, id, 0, false, ""); err != nil {
					return err
				}
				if err := recountPeople(ctx, tx, o.ID, id); err != nil {
					return err
				}
				return opsLog(ctx, tx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "follow.delete", Kind: "customer", ObjectID: id, PlazaID: o.PlazaID})
			}
			return nil
		}
		var followed, blocked, removed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_follows WHERE follower_id=$1 AND target_id=$2),
				EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1)),
				EXISTS (SELECT 1 FROM follow_log WHERE customer_id=$1 AND target_customer=$2 AND source='removed' AND at > now() - interval '90 days')`,
			o.ID, id).Scan(&followed, &blocked, &removed); err != nil {
			return err
		}
		out.Followed = followed
		switch {
		case followed:
			return nil
		case !opsOK:
			return errOpsTurnedOff
		case blocked:
			return errFollowBlocked
		case off || vis == "self":
			return errFollowHidden
		case !ok:
			return errFollowClosed
		case removed:
			return Err(http.StatusForbidden, "OPS_REMOVED", "they took the account off their followers in the last 90 days")
		}
		if err := opsFollowRoom(ctx, tx, rules, o.ID, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO customer_follows (follower_id, target_id, source, by_ops) VALUES ($1,$2,'ops',true)
			ON CONFLICT DO NOTHING`, o.ID, id)
		if err != nil {
			return err
		}
		// asked twice at once: the other made it, and wrote it down
		if tag.RowsAffected() == 0 {
			out.Followed = true
			return nil
		}
		if err := logFollow(ctx, tx, o.ID, id, 0, true, "ops"); err != nil {
			return err
		}
		if err := recountPeople(ctx, tx, o.ID, id); err != nil {
			return err
		}
		out.Followed = true
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "follow.create", Kind: "customer", ObjectID: id, PlazaID: o.PlazaID})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OpsFollowStore follows a store (its brand) as an account of the platform,
// or stops (YY17): in the store's list of followers, marked; never in its number.
func (a *App) OpsFollowStore(ctx context.Context, key *OpsKey, accountID int64, slug string, on bool) (*OpsFollowState, error) {
	o, rules, err := a.opsWriter(ctx, a.DB, key, accountID)
	if err != nil {
		return nil, err
	}
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	out := &OpsFollowState{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if !on {
			// a chain's stores are one, as for a customer (FollowStore; review
			// bea0966 B54a-22)
			gone, err := unfollowStore(ctx, tx, o.ID, br.ID)
			if err != nil {
				return err
			}
			if len(gone) > 0 {
				if err := recountBrands(ctx, tx, gone...); err != nil {
					return err
				}
				if err := recountPeople(ctx, tx, o.ID); err != nil {
					return err
				}
				return opsLog(ctx, tx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "follow.delete", Kind: "brand", ObjectID: br.ID, PlazaID: o.PlazaID})
			}
			return nil
		}
		var followed bool
		if err := tx.QueryRow(ctx, `SELECT `+favKept+` FROM brands br WHERE br.id=$2`, o.ID, br.ID).Scan(&followed); err != nil {
			return err
		}
		out.Followed = followed
		if followed {
			return nil
		}
		if err := opsFollowRoom(ctx, tx, rules, o.ID, 0); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO customer_favorites (customer_id, branch_id, brand_id, source, by_ops) VALUES ($1,$2,$3,'ops',true)
			ON CONFLICT DO NOTHING`, o.ID, b.ID, br.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			out.Followed = true
			return nil
		}
		if err := logFollow(ctx, tx, o.ID, 0, br.ID, true, "ops"); err != nil {
			return err
		}
		if err := recountBrands(ctx, tx, br.ID); err != nil {
			return err
		}
		if err := recountPeople(ctx, tx, o.ID); err != nil {
			return err
		}
		out.Followed = true
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "follow.create", Kind: "brand", ObjectID: br.ID, PlazaID: o.PlazaID})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OpsFollowed is one the account follows.
type OpsFollowed struct {
	Kind   string    `json:"kind"` // customer, store
	Handle string    `json:"handle,omitempty"`
	Slug   string    `json:"slug,omitempty"`
	Name   string    `json:"name"`
	At     time.Time `json:"at"`
}

// OpsFollows lists whom the account follows, newest first.
func (a *App) OpsFollows(ctx context.Context, key *OpsKey, accountID int64, offset int) ([]OpsFollowed, bool, error) {
	if _, err := a.OpsAccountOf(ctx, key, accountID); err != nil {
		return nil, false, err
	}
	if offset < 0 || offset > 5000 {
		return nil, false, ErrValidation("offset out of range")
	}
	rows, err := a.DB.Query(ctx, `SELECT * FROM (
			SELECT 'customer' AS kind, p.handle, '' AS slug, coalesce(nullif(c.nickname, ''), '食客') AS name, f.created_at AS at
			FROM customer_follows f JOIN community_profiles p ON p.customer_id = f.target_id JOIN customers c ON c.id = f.target_id
			WHERE f.follower_id = $1
			UNION ALL
			SELECT 'store', '', coalesce(br.slug, ''), br.name, f.created_at
			FROM customer_favorites f JOIN brands br ON br.id = f.brand_id WHERE f.customer_id = $1) x
		ORDER BY at DESC LIMIT 101 OFFSET $2`, accountID, offset)
	if err != nil {
		return nil, false, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (OpsFollowed, error) {
		var x OpsFollowed
		err := r.Scan(&x.Kind, &x.Handle, &x.Slug, &x.Name, &x.At)
		return x, err
	})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > 100
	if more {
		out = out[:100]
	}
	return out, more, nil
}

// OpsPlaza is a city of the plaza, for the scripts to name.
type OpsPlaza struct {
	ID      int64  `json:"id"`
	Country string `json:"country"`
	Name    string `json:"name"`
	Open    string `json:"open"`
	// Accounts: the platform's accounts in it now
	Accounts int `json:"accounts"`
}

// OpsPlazas lists the cities of the plaza, of a country or all.
func (a *App) OpsPlazas(ctx context.Context, country string) ([]OpsPlaza, error) {
	rows, err := a.DB.Query(ctx, `SELECT z.id, z.country_code, z.name, z.open,
			(SELECT count(*) FROM community_profiles p JOIN customers c ON c.id = p.customer_id
				WHERE p.plaza_id = z.id AND c.ops_at IS NOT NULL AND c.closed_at IS NULL)
		FROM plazas z WHERE $1 = '' OR z.country_code = upper($1) ORDER BY z.country_code, z.id LIMIT 1000`, country)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OpsPlaza, error) {
		var x OpsPlaza
		err := r.Scan(&x.ID, &x.Country, &x.Name, &x.Open, &x.Accounts)
		return x, err
	})
}
