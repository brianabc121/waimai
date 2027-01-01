package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// A fans' group's own posts (docs/PROFILE_MOMENTS_DESIGN.md §7.4, §11.2): a
// store's post sent to some of its groups only. It is never on the store's
// page, in the plaza, on a search engine's page or the sitemap; only the
// members of those groups, the store and the platform see it. Every public
// list reads p.audience = 'public' (postPublicSQL), one post by its number
// goes through visiblePost.

const (
	// groupPostsDay: a group gets at most this many of the store's own posts
	// a day; groupPingsDay: of them, told in the group's chat (§7.4, Q6)
	groupPostsDay = 3
	groupPingsDay = 1
	// groupPostGroupsMax: the groups one post goes to
	groupPostGroupsMax = 20
)

// postPublicSQL keeps a group's own posts out of every public list.
const postPublicSQL = `p.audience = 'public'`

func errGroupPostsDay(g *chatGroup) *Error {
	e := Err(http.StatusTooManyRequests, "GROUP_POSTS_DAY", "a group takes 3 of the store's posts a day")
	e.Details = map[string]any{"group": g.Name, "limit": groupPostsDay}
	return e
}

// postGroups reads and locks the groups a store's post goes to: active
// groups of the store, all of one brand (§7.4: "只列这个品牌的群").
func postGroups(ctx context.Context, tx pgx.Tx, branchID int64, ids []int64) ([]*chatGroup, error) {
	if len(ids) == 0 {
		return nil, ErrValidation("pick the groups it goes to")
	}
	if len(ids) > groupPostGroupsMax {
		return nil, ErrValidation("too many groups")
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if err := lockGroups(ctx, tx, ids); err != nil {
		return nil, err
	}
	out := []*chatGroup{}
	for _, id := range ids {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err == ErrNotFound {
			return nil, Err(http.StatusUnprocessableEntity, "GROUP_UNKNOWN", "no such group in this store")
		}
		if err != nil {
			return nil, err
		}
		if !g.active() {
			return nil, Err(http.StatusUnprocessableEntity, "GROUP_GONE", "the group is dissolved")
		}
		if len(out) > 0 && g.BrandID != out[0].BrandID {
			return nil, ErrValidation("the groups must be of one brand")
		}
		out = append(out, g)
	}
	return out, nil
}

// PostGroup is a group a store's post went to.
type PostGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// GroupPostRoom is how many of the store's own posts a group may still
// get on a day, and of them how many told in its chat (§7.4).
type GroupPostRoom struct {
	Left  int `json:"left"`
	Pings int `json:"pings"`
}

// groupPostRoom counts the group's posts of the store's day of at: the day
// a post goes out, not the day it was written, so posts written over a
// week and all set for one noon are that noon's (review 21f1e0c B38-4).
// One taken down while it waited, for its time, its video or the platform,
// never went out and takes no room (review d70f746 B38…-8: by the time it
// was to go out, one waiting for its video took it still); except is the
// post being moved.
func groupPostRoom(ctx context.Context, q Querier, g *chatGroup, at time.Time, except int64) (GroupPostRoom, error) {
	start := storeDayStart(at, g.location())
	end := storeDayStart(start.Add(36*time.Hour), g.location())
	var n, pinged int
	if err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE pg.ping) FROM post_groups pg JOIN posts p ON p.id = pg.post_id
		WHERE pg.group_id=$1 AND pg.post_id <> $4 AND p.publish_at >= $2 AND p.publish_at < $3
			AND NOT p.never_out`,
		g.ID, start, end, except).Scan(&n, &pinged); err != nil {
		return GroupPostRoom{}, err
	}
	return GroupPostRoom{Left: max(groupPostsDay-n, 0), Pings: max(groupPingsDay-pinged, 0)}, nil
}

// putPostGroups sends a post to its groups: each takes 3 on the day it goes
// out; one with an offer takes one of the group's offers of that day and
// none while its offers are paused or at night; the first of the day may be
// told in the chat, the others only on the group's home.
func (a *App) putPostGroups(ctx context.Context, tx pgx.Tx, postID int64, gs []*chatGroup, offer, ping bool, at time.Time) error {
	rules, err := a.groupRules(ctx)
	if err != nil {
		return err
	}
	for _, g := range gs {
		room, err := a.postGroupRoom(ctx, tx, postID, g, rules, offer, at)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO post_groups (post_id, group_id, offer, ping, want_ping) VALUES ($1,$2,$3,$4,$5)`,
			postID, g.ID, offer, ping && room.Pings > 0, ping); err != nil {
			return err
		}
	}
	return nil
}

// postGroupRoom says a group can take the post on the day of at, or why not.
func (a *App) postGroupRoom(ctx context.Context, tx pgx.Tx, postID int64, g *chatGroup, rules GroupRules, offer bool, at time.Time) (GroupPostRoom, error) {
	room, err := groupPostRoom(ctx, tx, g, at, postID)
	if err != nil {
		return room, err
	}
	if room.Left == 0 {
		return room, errGroupPostsDay(g)
	}
	if offer {
		r, err := a.offerRoomBut(ctx, tx, g, rules, at, postID)
		if err != nil {
			return room, err
		}
		if r.Why != "" {
			e := errNoOffers(r)
			e.Details.(map[string]any)["group"] = g.Name
			return room, e
		}
	}
	return room, nil
}

// movePostGroups is a waiting post set for another time, or its cards
// changed: its groups are asked again for the new day, and it holds a
// reminder there only if the store asked for one and that day has one left
// (review 21f1e0c B38-4); moved again to a day that has, it holds one again
// (review d70f746 B38…-7).
func (a *App) movePostGroups(ctx context.Context, tx pgx.Tx, branchID, postID int64, offer bool, at time.Time) error {
	rows, err := tx.Query(ctx, `SELECT group_id FROM post_groups WHERE post_id=$1 ORDER BY group_id`, postID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(ids) == 0 {
		return err
	}
	if err := lockGroups(ctx, tx, ids); err != nil {
		return err
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err == ErrNotFound || (err == nil && !g.active()) {
			continue // a group gone since gets nothing
		}
		if err != nil {
			return err
		}
		room, err := a.postGroupRoom(ctx, tx, postID, g, rules, offer, at)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE post_groups SET offer=$3, ping = want_ping AND $4 WHERE post_id=$1 AND group_id=$2`,
			postID, id, offer, room.Pings > 0); err != nil {
			return err
		}
	}
	return nil
}

// pingPostGroups says in each group's chat that the post came out (§7.4):
// a line from the store that opens the post on the group's home. Run when
// the post goes out, now or at its time.
func (a *App) pingPostGroups(ctx context.Context, tx pgx.Tx, postID int64) error {
	var body, brand string
	var by int64
	err := tx.QueryRow(ctx, `SELECT p.body, coalesce(p.by_user_id, 0), coalesce(br.name, '') FROM posts p LEFT JOIN brands br ON br.id = p.brand_id
		WHERE p.id=$1 AND p.audience='groups' AND p.status='published'`, postID).Scan(&body, &by, &brand)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// the groups first, in order, as whoever posts to them now takes them: two
	// posts going out at once each found the day's still to be had (review
	// 1184f67 B38-4)
	rows, err := tx.Query(ctx, `SELECT group_id FROM post_groups WHERE post_id=$1`, postID)
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if err := lockGroups(ctx, tx, all); err != nil {
		return err
	}
	// asked again as it is sent: a group is told once a day, whatever the
	// posts were promised when they were written (review 21f1e0c B38-4). One
	// the store ticked that was promised none has it after all when the one
	// it was promised to was taken down or moved: the day's went to nobody
	// (review bea0966 B38…B36-11). What another waiting post holds stays its.
	rows, err = tx.Query(ctx, `UPDATE post_groups pg SET pinged_at=now(), ping=true FROM chat_groups g JOIN branches b ON b.id = g.branch_id
		WHERE pg.post_id=$1 AND (pg.ping OR pg.want_ping) AND pg.pinged_at IS NULL AND g.id = pg.group_id AND g.status='active'
			AND (SELECT count(*) FROM post_groups x WHERE x.group_id = pg.group_id
				AND x.pinged_at >= date_trunc('day', now() AT TIME ZONE b.timezone) AT TIME ZONE b.timezone) < $2
			AND (pg.ping OR (SELECT count(*) FROM post_groups y JOIN posts p ON p.id = y.post_id
				WHERE y.group_id = pg.group_id AND y.post_id <> pg.post_id AND y.ping AND NOT p.never_out
					AND p.publish_at >= date_trunc('day', now() AT TIME ZONE b.timezone) AT TIME ZONE b.timezone
					AND p.publish_at < (date_trunc('day', now() AT TIME ZONE b.timezone) + interval '1 day') AT TIME ZONE b.timezone) < $2)
		RETURNING pg.group_id`, postID, groupPingsDay)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return err
	}
	text := cutText(oneLine(body), 60)
	for _, gid := range ids {
		in := &GroupSendIn{Kind: "post", Body: text}
		_, seq, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: gid, Author: "staff", UserID: by, StaffName: brand, In: in,
			Status: "published", PostID: postID, LastKind: "post", LastText: text})
		if err != nil {
			return err
		}
		if err := groupStaffPut(ctx, tx, gid, seq); err != nil {
			return err
		}
		if err := queueNotify(ctx, tx, gid, seq, 0, rules.NotifyGapMinutes); err != nil {
			return err
		}
	}
	return nil
}

// groupPostSees says a customer may read a group's own post: they are in
// one of its groups now (§7.8: one who left sees it no more).
func groupPostSees(ctx context.Context, q Querier, postID, customerID int64) (bool, error) {
	if customerID == 0 {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_groups pg JOIN chat_group_members m ON m.group_id = pg.group_id
			JOIN chat_groups g ON g.id = pg.group_id
		WHERE pg.post_id=$1 AND m.customer_id=$2 AND m.left_at IS NULL AND g.status='active')`, postID, customerID).Scan(&ok)
	return ok, err
}

// groupPostGate lets a group's own post be liked by its members and
// commented on by those not muted in the group (§7.7); any other post
// passes.
func groupPostGate(ctx context.Context, q Querier, postID, customerID int64, writing bool) error {
	var audience string
	err := q.QueryRow(ctx, `SELECT audience FROM posts WHERE id=$1`, postID).Scan(&audience)
	if isNoRows(err) {
		return errPostNotFound
	}
	if err != nil || audience != "groups" {
		return err
	}
	// in more than one of the groups it went to (the brand's fans' group and
	// the one of a meetup of its): muted in any of them, no words under it
	// (review d70f746 B38…-2: it went by whichever row came first)
	var in int
	var muted *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), max(m.muted_until) FROM post_groups pg JOIN chat_group_members m ON m.group_id = pg.group_id
			JOIN chat_groups g ON g.id = pg.group_id
		WHERE pg.post_id=$1 AND m.customer_id=$2 AND m.left_at IS NULL AND g.status='active'`, postID, customerID).Scan(&in, &muted); err != nil {
		return err
	}
	if in == 0 {
		return errPostNotFound
	}
	if writing && muted != nil && muted.After(time.Now()) {
		return errCantSpeak("muted", muted)
	}
	return nil
}
