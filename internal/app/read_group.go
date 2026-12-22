package app

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// 粉丝群的已读 (docs/READ_RECEIPT_DESIGN.md §7). The group belongs to the
// store: a customer's own message is ✓✓ once the store's desk saw it
// ("店员看过", Q8), never who nor when; the store sees, under each of its
// own messages, how many of the members in the group when it went out read
// it ("86/128 已读", Q9), never who. Who at the store saw what, "已读未回"
// on the questions to the store, "不用回" and "mark unread" are the store's
// chats' (§6). How far the store read is chat_groups.store_read_seq, and
// each step a row of im_reads, kind group, whose to_id is a message's seq.

// groupReadTell: the store reading the messages of at most this many
// customers tells their pages one by one; more, and every member's page
// hears it.
const groupReadTell = 50

// groupStoreRead moves the store's "read up to" in a group forward to seq,
// never past the last message. A step over a customer's message is written
// down with who (by) and answers the customers whose messages it reached;
// many is true when they are more than groupReadTell.
func groupStoreRead(ctx context.Context, tx pgx.Tx, groupID, seq, by int64) (authors []int64, many, moved bool, err error) {
	var old, last int64
	if err = tx.QueryRow(ctx, `SELECT store_read_seq, last_seq FROM chat_groups WHERE id=$1 FOR UPDATE`, groupID).Scan(&old, &last); err != nil {
		return nil, false, false, err
	}
	to := min(seq, last)
	if to <= old {
		return nil, false, false, nil
	}
	if _, err = tx.Exec(ctx, `UPDATE chat_groups SET store_read_seq=$2 WHERE id=$1`, groupID, to); err != nil {
		return nil, false, false, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT customer_id FROM chat_group_messages WHERE group_id=$1 AND seq > $2 AND seq <= $3
		AND author = 'customer' AND status IN ('published', 'folded') AND recalled_at IS NULL LIMIT $4`, groupID, old, to, groupReadTell+1)
	if err != nil {
		return nil, false, true, err
	}
	if authors, err = scanIDs(rows); err != nil || len(authors) == 0 {
		return nil, false, true, err
	}
	if err = imNoteRead(ctx, tx, "group", groupID, "store", to, by); err != nil {
		return nil, false, true, err
	}
	if len(authors) > groupReadTell {
		return nil, true, true, nil
	}
	return authors, false, true, nil
}

// groupStaffPut keeps the store's "read up to" at its own message when it
// put one in the group without looking at it (a post, a perk): only when
// nothing of the customers' lies between, which the store has not seen.
func groupStaffPut(ctx context.Context, tx pgx.Tx, groupID, seq int64) error {
	_, err := tx.Exec(ctx, `UPDATE chat_groups g SET store_read_seq = $2 WHERE g.id = $1 AND g.store_read_seq < $2
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m WHERE m.group_id = g.id AND m.seq > g.store_read_seq AND m.seq < $2
			AND m.author = 'customer' AND m.status IN ('published', 'folded'))`, groupID, seq)
	return err
}

// StoreGroupRead notes what the store's desk has seen (§4: what was on
// screen), and takes away the store's mark. The desks of the store hear it,
// and the pages of the customers whose messages it reached (their ✓✓). One
// kept to some brands reads only their groups (review 58fcf7d L3).
func (a *App) StoreGroupRead(ctx context.Context, branchID int64, u *User, id, seq int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, err := storeGroup(ctx, tx, branchID, id, false)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, g.BrandID); err != nil {
			return err
		}
		var by int64
		if u != nil {
			by = u.ID
		}
		authors, many, moved, err := groupStoreRead(ctx, tx, id, seq, by)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE chat_groups SET store_marked_at=NULL, store_marked_by=NULL WHERE id=$1 AND store_marked_at IS NOT NULL`, id)
		if err != nil {
			return err
		}
		if !moved && tag.RowsAffected() == 0 {
			return nil
		}
		ev := Event{GroupBranch: branchID}
		if len(authors) > 0 || many {
			ev.GroupID, ev.GroupFor = id, authors
		}
		return notify(ctx, tx, ev)
	})
}

// GroupViews: of the members in the group when a message of the store's
// went out who are still in it, how many read it (§7). Who joined later,
// or left, does not count.
type GroupViews struct {
	Read int `json:"read"`
	Of   int `json:"of"`
}

// groupViews counts, for the store's messages seqs of a group, the members
// who read them.
func groupViews(ctx context.Context, q Querier, groupID int64, seqs []int64) (map[int64]GroupViews, error) {
	out := map[int64]GroupViews{}
	if len(seqs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT m.seq, count(*) FILTER (WHERE gm.read_seq >= m.seq), count(*)
		FROM chat_group_messages m JOIN chat_group_members gm ON gm.group_id = m.group_id AND gm.left_at IS NULL AND gm.joined_at <= m.created_at
		WHERE m.group_id = $1 AND m.seq = ANY($2) AND m.author = 'staff' GROUP BY m.seq`, groupID, seqs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int64
		var v GroupViews
		if err := rows.Scan(&seq, &v.Read, &v.Of); err != nil {
			return nil, err
		}
		out[seq] = v
	}
	return out, rows.Err()
}

// groupViewsMax: the most messages the desk asks the counts of at once.
const groupViewsMax = 100

// StoreGroupViews is the counts again, for the desk's page that has these
// messages on screen (it asks every few seconds while the group is open).
func (a *App) StoreGroupViews(ctx context.Context, branchID int64, u *User, id int64, seqs []int64) (map[int64]GroupViews, error) {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return nil, err
	}
	if len(seqs) > groupViewsMax {
		seqs = seqs[len(seqs)-groupViewsMax:]
	}
	return groupViews(ctx, a.DB, id, seqs)
}

// dressStoreReads adds what the desk sees of reading to a page of a
// group's messages: under the store's, how many read them; on the
// customers', who at the store saw them first, and when (§6.1).
func (a *App) dressStoreReads(ctx context.Context, groupID int64, ms []*GroupMsg) error {
	var ours []int64
	from := int64(math.MaxInt64)
	for _, m := range ms {
		if m.Kind == "deleted" {
			continue
		}
		if m.Who.Kind == "staff" {
			ours = append(ours, m.Seq)
		} else if m.Seq < from {
			from = m.Seq
		}
	}
	views, err := groupViews(ctx, a.DB, groupID, ours)
	if err != nil {
		return err
	}
	var reads []imRead
	if from < math.MaxInt64 {
		rows, err := a.DB.Query(ctx, `SELECT r.to_id, r.at, COALESCE(NULLIF(u.display_name,''), u.username, '')
			FROM im_reads r LEFT JOIN users u ON u.id = r.by_user
			WHERE r.kind = 'group' AND r.thread_id = $1 AND r.side = 'store' AND r.to_id >= $2 ORDER BY r.to_id, r.at`, groupID, from)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r imRead
			if err := rows.Scan(&r.to, &r.at, &r.by); err != nil {
				return err
			}
			reads = append(reads, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for _, m := range ms {
		if v, ok := views[m.Seq]; ok && m.Who.Kind == "staff" {
			m.Views = &v
		}
		if m.Who.Kind != "staff" && m.Kind != "deleted" {
			if r := readOf(reads, m.Seq); r != nil {
				at := r.at
				m.ReadAt, m.ReadBy = &at, r.by
			}
		}
	}
	return nil
}

// groupWaiting is, of the groups ids of the store b, those whose last
// question to the store (an @ of it, or an answer to one of the staff) was
// seen at the store and not answered yet (§6.2, §7): who saw it, when, and
// how many minutes of its opening hours it waited, three at least.
func (a *App) groupWaiting(ctx context.Context, b *Branch, ids []int64) (map[int64]*DeskSeen, error) {
	out := map[int64]*DeskSeen{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT g.id, x.seq, r.at, COALESCE(NULLIF(u.display_name,''), u.username, '')
		FROM chat_groups g
		CROSS JOIN LATERAL (SELECT m.seq FROM chat_group_messages m WHERE m.group_id = g.id AND m.author = 'customer'
			AND m.status = 'published' AND m.recalled_at IS NULL AND m.kind <> 'sticker' AND m.created_at > now() - make_interval(secs => $2)
			AND (m.at_store OR EXISTS (SELECT 1 FROM chat_group_messages s WHERE s.id = m.reply_to AND s.author = 'staff'))
			ORDER BY m.seq DESC LIMIT 1) x
		JOIN LATERAL (SELECT r.at, r.by_user FROM im_reads r WHERE r.kind = 'group' AND r.thread_id = g.id AND r.side = 'store'
			AND r.to_id >= x.seq ORDER BY r.to_id, r.at LIMIT 1) r ON true
		LEFT JOIN users u ON u.id = r.by_user
		WHERE g.id = ANY($1) AND g.store_skip_seq < x.seq
			AND NOT EXISTS (SELECT 1 FROM chat_group_messages s WHERE s.group_id = g.id AND s.seq > x.seq AND s.author = 'staff'
				AND s.user_id IS NOT NULL AND s.status = 'published' AND s.kind NOT IN ('post', 'perk'))`, ids, waitWithin.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		var id int64
		var s DeskSeen
		if err := rows.Scan(&id, &s.ID, &s.At, &s.By); err != nil {
			return nil, err
		}
		if n := openMinutes(b, s.At, now); n >= int(waitAfter/time.Minute) {
			s.Waiting = n
			out[id] = &s
		}
	}
	return out, rows.Err()
}

// SkipStoreGroup is "不用回" on a group's question waiting for the store: the
// next one is waited on again.
func (a *App) SkipStoreGroup(ctx context.Context, branchID int64, u *User, id int64) error {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return err
	}
	if _, err := a.DB.Exec(ctx, `UPDATE chat_groups SET store_skip_seq = last_seq WHERE id=$1`, id); err != nil {
		return err
	}
	return notify(ctx, a.DB, Event{GroupBranch: branchID})
}

// MarkStoreGroup is "标为未读" on a group for everyone at the store (§6.3),
// or takes it away; the customers see nothing of it.
func (a *App) MarkStoreGroup(ctx context.Context, branchID int64, u *User, id int64, unread bool) error {
	g, err := storeGroup(ctx, a.DB, branchID, id, false)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, g.BrandID); err != nil {
		return err
	}
	q := `UPDATE chat_groups SET store_marked_at=NULL, store_marked_by=NULL WHERE id=$1 AND $2::bigint = $2`
	if unread {
		q = `UPDATE chat_groups SET store_marked_at=now(), store_marked_by=NULLIF($2::bigint, 0) WHERE id=$1`
	}
	var by int64
	if u != nil {
		by = u.ID
	}
	if _, err := a.DB.Exec(ctx, q, id, by); err != nil {
		return err
	}
	return notify(ctx, a.DB, Event{GroupBranch: branchID})
}

// ReadAllStoreGroups is "全部标为已读" on the store's groups of the brands
// the person works on: each read to its last message, the marks gone. It
// says how many were read.
func (a *App) ReadAllStoreGroups(ctx context.Context, branchID int64, u *User) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT g.id FROM chat_groups g WHERE g.branch_id=$1 AND g.status='active'
		AND ($2::bigint[] IS NULL OR g.brand_id = ANY($2))
		AND (g.store_marked_at IS NOT NULL OR EXISTS (SELECT 1 FROM chat_group_messages m WHERE m.group_id = g.id
			AND m.seq > g.store_read_seq AND m.author = 'customer' AND m.status IN ('published', 'folded')))`, branchID, u.BrandsOf(branchID))
	if err != nil {
		return 0, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := a.StoreGroupRead(ctx, branchID, u, id, math.MaxInt64); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
