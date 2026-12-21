package app

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// A fans' group's picks (精华, docs/PROFILE_MOMENTS_DESIGN.md §7.5, §9): the
// store keeps a message of the chat on the group's home, where every member
// sees it, newcomers too. Its writer sees a line under it that only they
// see, with "不同意": then it is off and the store may not pick it again. A
// message taken back, deleted or taken down takes its pick with it. A live
// pick keeps its message past the chat's keeping days while the group lives
// (groupCleanup). The home's 动态 mixes the picks with the posts by time,
// the one the store pinned first; the store's desk lists the same with
// their numbers.

// GroupPicksMax is how many picks a group keeps (§7.5); a test lowers it.
var GroupPicksMax = 200

var (
	errPickRefused = Err(http.StatusConflict, "PICK_REFUSED", "its writer said no: it cannot be picked again")
	errPicksFull   = Err(http.StatusConflict, "GROUP_PICKS_FULL", "the group has as many picks as it may keep: take one off first")
	errCantPick    = Err(http.StatusUnprocessableEntity, "CANT_PICK", "this message cannot be picked")
)

// pickLiveSQL is a pick (k) the home shows, of its message (m): on, and the
// message out and not taken back.
const pickLiveSQL = `k.undone_at IS NULL AND m.status = 'published' AND m.recalled_at IS NULL`

// StorePick picks a message of the group, or takes its pick off.
func (a *App) StorePick(ctx context.Context, branchID int64, u *User, groupID, msgID int64, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// the group locked: two picks at once do not make 201
		g, err := storeGroup(ctx, tx, branchID, groupID, true)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		if !g.active() {
			return errGroupGone
		}
		var seq int64
		var kind, status string
		var recalled bool
		var author *int64
		err = tx.QueryRow(ctx, `SELECT seq, kind, status, recalled_at IS NOT NULL, customer_id FROM chat_group_messages WHERE id=$1 AND group_id=$2`,
			msgID, groupID).Scan(&seq, &kind, &status, &recalled, &author)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var undoneBy *string
		err = tx.QueryRow(ctx, `SELECT undone_by FROM group_picks WHERE group_id=$1 AND msg_id=$2`, groupID, msgID).Scan(&undoneBy)
		had := err == nil
		if err != nil && !isNoRows(err) {
			return err
		}
		var c int64
		if author != nil {
			c = *author
		}
		if on {
			switch {
			case kind == "post" || status != "published" || recalled:
				return errCantPick
			case had && undoneBy == nil:
				return nil
			case had && *undoneBy == "author":
				return errPickRefused
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM group_picks k JOIN chat_group_messages m ON m.id = k.msg_id
				WHERE k.group_id=$1 AND `+pickLiveSQL, groupID).Scan(&n); err != nil {
				return err
			}
			if n >= GroupPicksMax {
				return errPicksFull
			}
			name, _, err := staffName(ctx, tx, branchID, u)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO group_picks (group_id, msg_id, by_user, by_name) VALUES ($1,$2,$3,$4)
				ON CONFLICT (group_id, msg_id) DO UPDATE SET by_user=EXCLUDED.by_user, by_name=EXCLUDED.by_name, created_at=now(), undone_at=NULL, undone_by=NULL`,
				groupID, msgID, u.ID, name); err != nil {
				return err
			}
		} else {
			if !had || undoneBy != nil {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE group_picks SET undone_at=now(), undone_by='staff' WHERE group_id=$1 AND msg_id=$2`, groupID, msgID); err != nil {
				return err
			}
		}
		action := "pick"
		if !on {
			action = "unpick"
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: c, Action: action, By: u.ID, Detail: map[string]any{"seq": seq}}); err != nil {
			return err
		}
		// its writer's page hears of it: the line under it comes or goes
		if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET changed_at=now() WHERE id=$1`, msgID); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// RefusePick is the writer's "不同意": their message is no longer a pick,
// and the store may not pick it again.
func (a *App) RefusePick(ctx context.Context, customerID, groupID, seq int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, id, err := groupMsgOf(ctx, tx, customerID, groupID, seq)
		if err != nil {
			return err
		}
		var author *int64
		if err := tx.QueryRow(ctx, `SELECT customer_id FROM chat_group_messages WHERE id=$1`, id).Scan(&author); err != nil {
			return err
		}
		if author == nil || *author != customerID {
			return errNotYours
		}
		tag, err := tx.Exec(ctx, `UPDATE group_picks SET undone_at=now(), undone_by='author' WHERE group_id=$1 AND msg_id=$2 AND undone_at IS NULL`, groupID, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			// said no before: the same
			var by *string
			err := tx.QueryRow(ctx, `SELECT undone_by FROM group_picks WHERE group_id=$1 AND msg_id=$2`, groupID, id).Scan(&by)
			if err == nil && by != nil && *by == "author" {
				return nil
			}
			if err != nil && !isNoRows(err) {
				return err
			}
			return ErrNotFound
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: customerID, Action: "pick_no", Detail: map[string]any{"seq": seq}}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET changed_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// pickedOf says which of the messages are picks now.
func pickedOf(ctx context.Context, q Querier, ms []*GroupMsg) (map[int64]bool, error) {
	out := map[int64]bool{}
	ids := make([]int64, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT msg_id FROM group_picks WHERE msg_id = ANY($1) AND undone_at IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	for _, id := range got {
		out[id] = true
	}
	return out, err
}

// ---- the home's 动态: posts and picks ----

// HomePick is a message of the chat the store keeps on the group's home,
// as its reader sees it in the chat; By is who of the staff picked it.
type HomePick struct {
	Msg GroupMsg  `json:"msg"`
	By  string    `json:"by"`
	At  time.Time `json:"at"`
}

// HomeItem is one of the home's 动态: a post (the group's own or the
// brand's public one) or a pick. Kind: group, public, pick.
type HomeItem struct {
	Kind   string    `json:"kind"`
	Post   *FeedPost `json:"post,omitempty"`
	Pick   *HomePick `json:"pick,omitempty"`
	Pinned bool      `json:"pinned,omitempty"`
}

// homeItems reads a page of the group's 动态 for a member (r.CustomerID) or
// the store (r.BranchID): the pinned post first, then the newest. A member
// does not see the picks of those they hid.
func (a *App) homeItems(ctx context.Context, g *chatGroup, r groupReader, offset, limit int) ([]HomeItem, bool, error) {
	var pinned int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(pinned_post, 0) FROM chat_groups WHERE id=$1`, g.ID).Scan(&pinned); err != nil {
		return nil, false, err
	}
	type ref struct {
		kind   string
		id     int64
		pinned bool
	}
	var refs []ref
	err := rowsEach(ctx, a.DB, `SELECT k, id, (k <> 'pick' AND id = $3) FROM (
			SELECT CASE WHEN p.audience = 'groups' THEN 'group' ELSE 'public' END k, p.id, p.publish_at at FROM posts p WHERE `+groupPostsSQL+`
			UNION ALL
			SELECT 'pick', m.id, k.created_at FROM group_picks k JOIN chat_group_messages m ON m.id = k.msg_id
			WHERE k.group_id = $1 AND `+pickLiveSQL+`
				AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = $1 AND h.customer_id = $4 AND h.hidden_id = m.customer_id)
		) x ORDER BY 3 DESC, at DESC, id DESC LIMIT `+strconv.Itoa(limit+1)+` OFFSET `+strconv.Itoa(offset),
		[]any{g.ID, g.BrandID, pinned, r.CustomerID}, func(row pgx.Rows) error {
			var x ref
			if err := row.Scan(&x.kind, &x.id, &x.pinned); err != nil {
				return err
			}
			refs = append(refs, x)
			return nil
		})
	if err != nil {
		return nil, false, err
	}
	more := len(refs) > limit
	if more {
		refs = refs[:limit]
	}
	var postIDs, msgIDs []int64
	for _, x := range refs {
		if x.kind == "pick" {
			msgIDs = append(msgIDs, x.id)
		} else {
			postIDs = append(postIDs, x.id)
		}
	}
	posts := map[int64]*FeedPost{}
	if len(postIDs) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.id = ANY($1)`, postIDs)
		if err != nil {
			return nil, false, err
		}
		ps, err := pgx.CollectRows(rows, scanPost)
		if err != nil {
			return nil, false, err
		}
		v := PostViewer{CustomerID: r.CustomerID, BranchID: r.BranchID, Lang: r.Lang}
		if err := a.dressPosts(ctx, v, ps, false); err != nil {
			return nil, false, err
		}
		for _, fp := range postsOf(ps) {
			posts[fp.ID] = &fp
		}
	}
	picks := map[int64]*HomePick{}
	if len(msgIDs) > 0 {
		ms, err := a.queryGroupMsgs(ctx, a.DB, `m.id = ANY($1)`, msgIDs)
		if err != nil {
			return nil, false, err
		}
		if err := a.dressGroupMsgs(ctx, g, r, ms); err != nil {
			return nil, false, err
		}
		for _, m := range ms {
			picks[m.ID] = &HomePick{Msg: *m}
		}
		err = rowsEach(ctx, a.DB, `SELECT msg_id, by_name, created_at FROM group_picks WHERE group_id=$1 AND msg_id = ANY($2)`,
			[]any{g.ID, msgIDs}, func(row pgx.Rows) error {
				var id int64
				var by string
				var at time.Time
				if err := row.Scan(&id, &by, &at); err != nil {
					return err
				}
				if p := picks[id]; p != nil {
					p.By, p.At = by, at
				}
				return nil
			})
		if err != nil {
			return nil, false, err
		}
	}
	out := make([]HomeItem, 0, len(refs))
	for _, x := range refs {
		it := HomeItem{Kind: x.kind, Pinned: x.pinned}
		if x.kind == "pick" {
			it.Pick = picks[x.id]
		} else {
			it.Post = posts[x.id]
		}
		if it.Post != nil || it.Pick != nil {
			out = append(out, it)
		}
	}
	return out, more, nil
}

// livePicks counts a group's picks its home shows.
func livePicks(ctx context.Context, q Querier, groupID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM group_picks k JOIN chat_group_messages m ON m.id = k.msg_id WHERE k.group_id=$1 AND `+pickLiveSQL,
		groupID).Scan(&n)
	return n, err
}

// homeNew says the group's home has 动态 the member has not seen: a post or
// a pick since they last opened it, or since they came (§7.9).
func homeNew(ctx context.Context, q Querier, g *chatGroup, customerID int64) (bool, error) {
	var yes bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts p WHERE `+groupPostsSQL+` AND p.publish_at > s.since)
			OR EXISTS (SELECT 1 FROM group_picks k JOIN chat_group_messages m ON m.id = k.msg_id WHERE k.group_id = $1 AND `+pickLiveSQL+` AND k.created_at > s.since)
		FROM (SELECT coalesce(home_seen_at, joined_at) since FROM chat_group_members WHERE group_id=$1 AND customer_id=$3) s`,
		g.ID, g.BrandID, customerID).Scan(&yes)
	if isNoRows(err) {
		return false, nil
	}
	return yes, err
}

// ---- the store's desk: the group's 动态 (§9) ----

// DeskMoments is the "群动态" tab of the store's desk: the home's 动态 with
// each post's numbers, how many picks of how many it may keep.
type DeskMoments struct {
	Items    []HomeItem `json:"items"`
	More     bool       `json:"more"`
	Picks    int        `json:"picks"`
	PicksMax int        `json:"picks_max"`
	Pinned   int64      `json:"pinned"`
}

// StoreGroupMoments reads a page of a group's 动态 for the store.
func (a *App) StoreGroupMoments(ctx context.Context, branchID int64, u *User, groupID int64, offset int, lang string) (*DeskMoments, error) {
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	g, err := storeGroup(ctx, a.DB, branchID, groupID, false)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return nil, err
	}
	out := &DeskMoments{PicksMax: GroupPicksMax}
	if out.Items, out.More, err = a.homeItems(ctx, g, groupReader{BranchID: branchID, Lang: lang}, offset, groupHomePage*2); err != nil {
		return nil, err
	}
	var ids []int64
	for _, it := range out.Items {
		if it.Post != nil {
			ids = append(ids, it.Post.ID)
		}
		if it.Pinned {
			out.Pinned = it.Post.ID
		}
	}
	stats, err := a.postStatsOf(ctx, branchID, ids)
	if err != nil {
		return nil, err
	}
	for _, it := range out.Items {
		if it.Post != nil {
			it.Post.Stats = stats[it.Post.ID]
		}
	}
	if out.Picks, err = livePicks(ctx, a.DB, groupID); err != nil {
		return nil, err
	}
	if out.Pinned == 0 {
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(pinned_post, 0) FROM chat_groups WHERE id=$1`, groupID).Scan(&out.Pinned); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PinGroupPost puts one of the home's posts first (0 takes the pin off).
func (a *App) PinGroupPost(ctx context.Context, branchID int64, u *User, groupID, postID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, groupID, true)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		if !g.active() {
			return errGroupGone
		}
		if postID != 0 {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts p WHERE p.id = $3 AND `+groupPostsSQL+`)`, groupID, g.BrandID, postID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return errPostNotFound
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET pinned_post = nullif($2, 0) WHERE id=$1`, groupID, postID); err != nil {
			return err
		}
		return groupLog(ctx, tx, groupLogIn{GroupID: groupID, Action: "pin", By: u.ID, Detail: map[string]any{"post": postID}})
	})
}
