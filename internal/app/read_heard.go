package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// 听过没 and the "❤" button (docs/READ_RECEIPT_DESIGN.md §8, §9).
//
// A voice message (or a video) played once by the side it was sent to is
// heard: the red dot goes on every device of that side, the grey dot after
// the sender's own goes, and the sender's long press says when ("对方 18:40
// 听过"); at a store or the platform anyone of them counts, and who is kept
// for them. Only in the one-to-one conversations that carry voice: a
// store's chat, platform support, an order's with its rider.
//
// The other side's reaction to one's own message is new until its writer
// saw it (msg_reactions.seen_at): the conversation's "❤" button counts those
// and goes to each in turn. A changed reaction is new again. Nothing of it is
// unread in red, nor pushed (IM_UX §6.8).

// heardOf fills a receipt's line of a voice message or a video: whether it
// was played, when unless hidden, and who when named.
func heardOf(ctx context.Context, q Querier, table string, id int64, out *MsgReceipt, named, hidden bool) error {
	var at *time.Time
	var kind, by string
	err := q.QueryRow(ctx, `SELECT m.kind, m.heard_at, COALESCE(NULLIF(u.display_name,''), u.username, '') FROM `+table+` m
		LEFT JOIN users u ON u.id = m.heard_by WHERE m.id=$1 AND m.kind IN ('voice', 'video')`, id).Scan(&kind, &at, &by)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	out.Media = kind
	if at == nil {
		return nil
	}
	out.Heard = true
	if !hidden {
		out.HeardAt = at
	}
	if named {
		out.HeardBy = by
	}
	return nil
}

// notNew: whether a reaction is new is its message's writer's business only.
func notNew(rs []Reaction) {
	for i := range rs {
		rs[i].New = false
	}
}

// nullUser is a user's id for a column, nil for nobody.
func nullUser(by int64) *int64 {
	if by == 0 {
		return nil
	}
	return &by
}

// ChatHeard: self played the other side's voice message (a video) in a
// store's chat or support for the first time; by is who at a store or the
// platform. Both sides' pages hear that it changed.
func (a *App) ChatHeard(ctx context.Context, self, peer, id string, by int64) error {
	c, err := convOf(self, peer)
	if err != nil {
		return err
	}
	m, err := a.convMsg(ctx, a.DB, c, id, false, false)
	if err != nil {
		return err
	}
	if c.account(m.sender) == self || m.recalled {
		return nil
	}
	table := "chat_messages"
	if c.support {
		table = "support_messages"
	}
	tag, err := a.DB.Exec(ctx, `UPDATE `+table+` SET heard_at=now(), heard_by=$2 WHERE id=$1 AND kind IN ('voice', 'video') AND heard_at IS NULL`,
		m.id, nullUser(by))
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		a.tellChange(ctx, c, id)
	}
	return nil
}

// RiderChatHeard: the customer or the rider played the other's voice
// message (a video) in an order's conversation for the first time.
func (a *App) RiderChatHeard(ctx context.Context, v RiderChatViewer, orderID, msgID int64) error {
	side := v.side()
	if side == "staff" {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := riderThreadFor(ctx, tx, v, orderID, false)
		if err != nil {
			return err
		}
		// a rider who was replaced hears what was sent while the order was
		// theirs, which is all they are shown: not what the customer sent
		// the rider after them (review 21f1e0c B38-3)
		until, ok := t.formerUntil()
		if !ok {
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE rider_messages SET heard_at=now(), heard_by=$3, changed_at=now() WHERE id=$1 AND order_id=$2
			AND kind IN ('voice', 'video') AND sender NOT IN ($4, 'system') AND heard_at IS NULL AND recalled_at IS NULL
			AND ($5::timestamptz IS NULL OR sent_at <= $5)`,
			msgID, orderID, nullUser(v.RiderID), side, until)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return riderChatNotify(ctx, tx, t)
	})
}

// reactsSeen marks the reactions of kind to the messages ids seen, as their
// writer saw them: not the writer's own (who), only messages mine says are
// theirs, of the conversation where says.
func reactsSeen(ctx context.Context, q Querier, kind, table, where, who string, ids []int64, args ...any) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > 200 {
		ids = ids[:200]
	}
	n := len(args)
	args = append(args, kind, who, ids)
	_, err := q.Exec(ctx, `UPDATE msg_reactions x SET seen_at=now() WHERE x.kind=$`+idStr(int64(n+1))+` AND x.who <> $`+idStr(int64(n+2))+`
		AND x.seen_at IS NULL AND x.msg_id = ANY($`+idStr(int64(n+3))+`)
		AND x.msg_id IN (SELECT m.id FROM `+table+` WHERE `+where+`)`, args...)
	return err
}

// ChatReactsSeen: self saw the reactions to their own messages ids (server
// numbers) in a store's chat or support.
func (a *App) ChatReactsSeen(ctx context.Context, self, peer string, ids []int64) error {
	c, err := convOf(self, peer)
	if err != nil {
		return err
	}
	if c.support {
		mine := "m.sender <> 'platform'"
		if c.self == platformIM {
			mine = "m.sender = 'platform'"
		}
		return reactsSeen(ctx, a.DB, "support", "support_messages m JOIN support_threads t ON t.id = m.thread_id",
			"t.party = $1 AND "+mine, self, ids, c.party)
	}
	mine := "m.sender = 'customer'"
	if c.self != customerIM(c.customerID) {
		mine = "m.sender = 'store'"
	}
	return reactsSeen(ctx, a.DB, "store", "chat_messages m JOIN chat_threads t ON t.id = m.thread_id",
		"t.customer_id = $1 AND t.branch_id = $2 AND "+mine, self, ids, c.customerID, c.branchID)
}

// RiderReactsSeen is ChatReactsSeen in an order's conversation with its rider.
func (a *App) RiderReactsSeen(ctx context.Context, v RiderChatViewer, orderID int64, ids []int64) error {
	side := v.side()
	if side == "staff" {
		return ErrNotFound
	}
	if _, err := riderThreadFor(ctx, a.DB, v, orderID, false); err != nil {
		return err
	}
	if side == "rider" {
		// a rider's own messages, not those of the rider before or after
		// them (review 21f1e0c B38-3)
		return reactsSeen(ctx, a.DB, "rider", "rider_messages m", "m.order_id = $1 AND m.sender = $2 AND m.rider_id = $3", side, ids,
			orderID, side, v.RiderID)
	}
	return reactsSeen(ctx, a.DB, "rider", "rider_messages m", "m.order_id = $1 AND m.sender = $2", side, ids, orderID, side)
}

// DealReactsSeen is ChatReactsSeen in a listing's or an application's conversation.
func (a *App) DealReactsSeen(ctx context.Context, p DealParty, threadID int64, ids []int64) error {
	t, err := loadDealThread(ctx, a.DB, threadID, false)
	if err != nil {
		return err
	}
	if !t.belongs(p) {
		return errDealNotFound
	}
	side := t.sideOf(p)
	return reactsSeen(ctx, a.DB, "deal", "deal_messages m", "m.thread_id = $1 AND m.sender = $2", side, ids, threadID, side)
}

// GroupReactsSeen: a member saw the reactions to their own messages seqs in a group.
func (a *App) GroupReactsSeen(ctx context.Context, customerID, groupID int64, seqs []int64) error {
	if len(seqs) == 0 {
		return nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		ids, err := scanIDsOf(ctx, tx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND customer_id=$2 AND seq = ANY($3)`, groupID, customerID, seqs)
		if err != nil {
			return err
		}
		return reactsSeen(ctx, tx, "group", "chat_group_messages m", "m.group_id = $1 AND m.customer_id = $2", groupWho(customerID), ids, groupID, customerID)
	})
}

// scanIDsOf runs a query of ids.
func scanIDsOf(ctx context.Context, q Querier, sql string, args ...any) ([]int64, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}
