package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Quoting, reacting and recalling in the conversations this system always
// kept itself (docs/IM_UX_DESIGN.md §6.7–§6.9): with a rider, second-hand
// and job ones, and the groups. A page reads these by "what is new after the
// last message", so a message that changes gets a changed_at, and the page
// asks for what changed since it last read.

// MsgQuote is the message another one quotes, as the page shows it over its
// words: who wrote it, its kind and its first words.
type MsgQuote struct {
	ID       int64  `json:"id"`
	Sender   string `json:"sender"`
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Recalled bool   `json:"recalled,omitempty"`
}

// msgQuoteCol reads the quoted message of m (a row of table) as JSON.
func msgQuoteCol(table string) string {
	return `(SELECT json_build_object('id', r.id, 'sender', r.sender, 'kind', r.kind, 'body', r.body, 'recalled', r.recalled_at IS NOT NULL,
			'sealed', encode(r.sealed, 'base64'))
		FROM ` + table + ` r WHERE r.id = m.reply_to)`
}

// msgReactsCol reads the reactions to m, oldest first, as JSON.
func msgReactsCol(kind string) string {
	return `COALESCE((SELECT json_agg(json_build_object('e', x.emoji, 'w', x.who, 'n', x.seen_at IS NULL) ORDER BY x.at) FROM msg_reactions x
		WHERE x.kind='` + kind + `' AND x.msg_id=m.id), '[]')`
}

// readQuote reads msgQuoteCol of a message of table.
func (a *App) readQuote(ctx context.Context, table string, b []byte) *MsgQuote {
	if len(b) == 0 {
		return nil
	}
	var q struct {
		ID       int64  `json:"id"`
		Sender   string `json:"sender"`
		Kind     string `json:"kind"`
		Body     string `json:"body"`
		Recalled bool   `json:"recalled"`
		Sealed   []byte `json:"sealed"` // base64, as encode() gives it
	}
	if json.Unmarshal(b, &q) != nil || q.ID == 0 {
		return nil
	}
	out := &MsgQuote{ID: q.ID, Sender: q.Sender, Kind: q.Kind, Recalled: q.Recalled}
	if !q.Recalled && (q.Kind == "text" || q.Kind == "quick") {
		out.Text = cutText(a.words(ctx, table, q.ID, q.Body, q.Sealed), 120)
	}
	return out
}

func readReacts(b []byte) []Reaction {
	var out []Reaction
	_ = json.Unmarshal(b, &out)
	return out
}

// reactTo sets who's reaction to a message ("" takes it back).
func reactTo(ctx context.Context, q Querier, kind string, msgID int64, who, emoji string) error {
	if emoji == "" {
		_, err := q.Exec(ctx, `DELETE FROM msg_reactions WHERE kind=$1 AND msg_id=$2 AND who=$3`, kind, msgID, who)
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO msg_reactions (kind, msg_id, who, emoji) VALUES ($1,$2,$3,$4)
		ON CONFLICT (kind, msg_id, who) DO UPDATE SET emoji=EXCLUDED.emoji, at=now(), seen_at=NULL`, kind, msgID, who, emoji)
	return err
}

func checkEmoji(emoji string) error {
	if emoji != "" && !emojiOK(emoji) {
		return ErrValidation("a reaction is one emoji")
	}
	return nil
}

// ---- with a rider ----

// seenBy blanks a recalled message for everyone but the platform.
func (m *RiderMessage) seenBy(admin bool) {
	if !m.Recalled || admin {
		return
	}
	m.Kind, m.Body, m.URL, m.PosterURL, m.Sec, m.Loc, m.Tr, m.Reacts, m.lang = "text", "", "", "", 0, nil, "", nil, ""
	// what it quoted goes with it, as in the store's chat (review 5b80f72 B19-9)
	m.Reply = nil
}

// RiderChatRecall takes back one of the viewer's messages within 15 minutes.
func (a *App) RiderChatRecall(ctx context.Context, v RiderChatViewer, orderID, msgID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.riderChatWritable(ctx, tx, v, orderID)
		if err != nil {
			return err
		}
		side := v.side()
		var sender, kind string
		var rider *int64
		var at time.Time
		var recalled bool
		err = tx.QueryRow(ctx, `SELECT sender, kind, rider_id, sent_at, recalled_at IS NOT NULL FROM rider_messages
			WHERE id=$1 AND order_id=$2 FOR UPDATE`, msgID, orderID).Scan(&sender, &kind, &rider, &at, &recalled)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case sender != side || kind == "call" || kind == "event" || (side == "rider" && (rider == nil || *rider != v.RiderID)):
			return errNotYours
		case recalled:
			return nil
		case time.Since(at) > RecallWindow:
			return errRecallLate
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_messages SET recalled_at=now(), changed_at=now() WHERE id=$1`, msgID); err != nil {
			return err
		}
		// not read yet by the other side: no longer unread (§5.6)
		other := "rider"
		if side == "rider" {
			other = "customer"
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_threads SET `+other+`_unread = GREATEST(`+other+`_unread - 1, 0)
			WHERE order_id=$1 AND `+other+`_read_id < $2`, orderID, msgID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_threads SET last_kind='recalled', last_text='', last_sealed=NULL WHERE order_id=$1
			AND NOT EXISTS (SELECT 1 FROM rider_messages x WHERE x.order_id=$1 AND x.id > $2)`, orderID, msgID); err != nil {
			return err
		}
		return riderChatNotify(ctx, tx, t)
	})
}

// RiderChatReact sets the viewer's reaction to a message ("" takes it back).
func (a *App) RiderChatReact(ctx context.Context, v RiderChatViewer, orderID, msgID int64, emoji string) error {
	if err := checkEmoji(emoji); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.riderChatWritable(ctx, tx, v, orderID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE rider_messages SET changed_at=now() WHERE id=$1 AND order_id=$2 AND sender <> 'system' AND recalled_at IS NULL`,
			msgID, orderID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := reactTo(ctx, tx, "rider", msgID, v.side(), emoji); err != nil {
			return err
		}
		return riderChatNotify(ctx, tx, t)
	})
}

// ---- second-hand and jobs ----

// DealRecall takes back one of the side's words, photos or videos within 15 minutes.
// A store's side is the store's: any of its people who hire can take back
// what the store wrote, as in a store's chat.
func (a *App) DealRecall(ctx context.Context, p DealParty, threadID, msgID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errDealNotFound
		}
		side := t.sideOf(p)
		var sender, kind, forSide string
		var at time.Time
		var recalled bool
		err = tx.QueryRow(ctx, `SELECT sender, kind, for_side, sent_at, recalled_at IS NOT NULL FROM deal_messages
			WHERE id=$1 AND thread_id=$2 AND status='published' FOR UPDATE`, msgID, threadID).Scan(&sender, &kind, &forSide, &at, &recalled)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case sender != side || forSide != "" || (kind != "text" && kind != "photo" && kind != "video"):
			return errNotYours
		case recalled:
			return nil
		case time.Since(at) > RecallWindow:
			return errRecallLate
		}
		if _, err := tx.Exec(ctx, `UPDATE deal_messages SET recalled_at=now() WHERE id=$1`, msgID); err != nil {
			return err
		}
		other := otherSide(side)
		if _, err := tx.Exec(ctx, `UPDATE deal_threads SET `+other+`_unread = GREATEST(`+other+`_unread - 1, 0)
			WHERE id=$1 AND `+other+`_read_id < $2`, threadID, msgID); err != nil {
			return err
		}
		// the lists' last line: "[recalled]" when it was the last one both see
		if _, err := tx.Exec(ctx, `UPDATE deal_threads SET last_text='[recalled]', last_sealed=NULL WHERE id=$1
			AND NOT EXISTS (SELECT 1 FROM deal_messages x WHERE x.thread_id=$1 AND x.id > $2 AND x.for_side='' AND x.kind <> 'tip')`,
			threadID, msgID); err != nil {
			return err
		}
		return dealNotify(ctx, tx, t)
	})
}

// DealReact sets the side's reaction to a message ("" takes it back).
func (a *App) DealReact(ctx context.Context, p DealParty, threadID, msgID int64, emoji string) error {
	if err := checkEmoji(emoji); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := loadDealThread(ctx, tx, threadID, false)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errDealNotFound
		}
		if !t.open() {
			return errDealClosed
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deal_messages WHERE id=$1 AND thread_id=$2 AND sender <> 'system'
			AND for_side='' AND status='published' AND recalled_at IS NULL)`, msgID, threadID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if err := reactTo(ctx, tx, "deal", msgID, t.sideOf(p), emoji); err != nil {
			return err
		}
		return dealNotify(ctx, tx, t)
	})
}

// ---- groups ----

// GroupReact is how many reacted to a message with one emoji, and whether
// the reader is one of them: a group never says who (§6.8).
type GroupReact struct {
	Emoji string `json:"e"`
	N     int    `json:"n"`
	Mine  bool   `json:"mine,omitempty"`
	// New: of them, how many others' the message's writer has not seen yet
	// (docs/READ_RECEIPT_DESIGN.md §9)
	New int `json:"new,omitempty"`
}

func groupWho(customerID int64) string { return "c_" + idStr(customerID) }

// groupReacts counts the reactions to the messages, by message id.
func groupReacts(ctx context.Context, q Querier, r groupReader, ms []*GroupMsg) (map[int64][]GroupReact, error) {
	ids := make([]int64, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	me := ""
	if r.CustomerID != 0 {
		me = groupWho(r.CustomerID)
	}
	rows, err := q.Query(ctx, `SELECT msg_id, emoji, count(*)::int, bool_or(who = $2), (count(*) FILTER (WHERE seen_at IS NULL AND who <> $2))::int
		FROM msg_reactions WHERE kind='group' AND msg_id = ANY($1) GROUP BY msg_id, emoji ORDER BY msg_id, min(at)`, ids, me)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]GroupReact{}
	for rows.Next() {
		var id int64
		var x GroupReact
		if err := rows.Scan(&id, &x.Emoji, &x.N, &x.Mine, &x.New); err != nil {
			return nil, err
		}
		out[id] = append(out[id], x)
	}
	return out, rows.Err()
}

// groupMsgOf finds a message a member can act on, by its number in the group.
func groupMsgOf(ctx context.Context, tx pgx.Tx, customerID, groupID, seq int64) (*chatGroup, int64, error) {
	g, err := anyGroup(ctx, tx, groupID, false)
	if err != nil {
		return nil, 0, err
	}
	m, err := loadMember(ctx, tx, groupID, customerID)
	if err != nil {
		return nil, 0, err
	}
	if !m.in() {
		return nil, 0, errNotMember
	}
	var id int64
	err = tx.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND seq=$2`, groupID, seq).Scan(&id)
	if isNoRows(err) {
		return nil, 0, ErrNotFound
	}
	return g, id, err
}

// GroupRecall takes back one of the member's messages within 15 minutes: it
// goes as a message deleted by its sender, marked recalled (§6.9). The
// store's people delete any message as before.
func (a *App) GroupRecall(ctx context.Context, customerID, groupID, seq int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		g, id, err := groupMsgOf(ctx, tx, customerID, groupID, seq)
		if err != nil {
			return err
		}
		var author *int64
		var status, kind string
		var at time.Time
		var recalled bool
		if err := tx.QueryRow(ctx, `SELECT customer_id, status, created_at, recalled_at IS NOT NULL, kind FROM chat_group_messages WHERE id=$1 FOR UPDATE`, id).
			Scan(&author, &status, &at, &recalled, &kind); err != nil {
			return err
		}
		switch {
		case author == nil || *author != customerID || kind == "sys": // a grey line of an own group is nobody's to take back
			return errNotYours
		case recalled:
			return nil
		case status == "removed" || status == "deleted":
			return ErrNotFound
		case time.Since(at) > RecallWindow && !(kind == "video" && status == "pending"):
			// a video the model kept from the group is its sender's to delete at any time (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
			return errRecallLate
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_messages SET status='deleted', deleted_by='self', gone_at=now(), recalled_at=now(), changed_at=now()
			WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET last_kind='recalled', last_text='', last_sealed=NULL WHERE id=$1 AND last_msg_seq=$2`, groupID, seq); err != nil {
			return err
		}
		return groupNotify(ctx, tx, g)
	})
}

// GroupReactTo sets the member's reaction to a message ("" takes it back).
// The other members see it the next time their page reads: a reaction is
// not worth waking five hundred pages for (§17.6).
func (a *App) GroupReactTo(ctx context.Context, customerID, groupID, seq int64, emoji string) error {
	if err := checkEmoji(emoji); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, id, err := groupMsgOf(ctx, tx, customerID, groupID, seq)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE chat_group_messages SET changed_at=now() WHERE id=$1 AND status='published' AND kind NOT IN ('perk', 'sys')`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return reactTo(ctx, tx, "group", id, groupWho(customerID), emoji)
	})
}

// GroupChanged is what changed on a member's page since it last read: the
// messages up to after that were recalled or reacted to since then.
func (a *App) GroupChanged(ctx context.Context, customerID, groupID, after int64, since time.Time, lang string) ([]GroupMsg, error) {
	out := []GroupMsg{}
	if after <= 0 || since.IsZero() {
		return out, nil
	}
	// nothing for one who is no longer in the group (review 58fcf7d H3)
	if m, err := loadMember(ctx, a.DB, groupID, customerID); err != nil || !m.in() {
		return out, err
	}
	g, err := anyGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	days, err := a.historyDays(ctx, g)
	if err != nil {
		return nil, err
	}
	ms, err := a.queryGroupMsgs(ctx, a.DB, customerSees(days)+` AND m.seq <= $3 AND m.changed_at > $4 ORDER BY m.seq LIMIT 100`,
		groupID, customerID, after, since)
	if err != nil {
		return nil, err
	}
	if err := a.dressGroupMsgs(ctx, g, groupReader{CustomerID: customerID, Lang: lang}, ms); err != nil {
		return nil, err
	}
	for _, m := range ms {
		out = append(out, *m)
	}
	return out, nil
}

// changesOverlap is how far back the next "what changed since" read starts:
// a change written in a transaction that began before a read but ended after
// it carries a time before the read's.
const changesOverlap = 5 * time.Second

// ChangesSince is the "now" a page sends back as its next since, to hear
// of messages recalled or reacted to: by the database's clock, which writes
// changed_at, and a little back (a change heard twice is shown once). The
// application server's clock missed changes when it ran ahead (review
// 58fcf7d M27).
func (a *App) ChangesSince(ctx context.Context) (int64, error) {
	var at time.Time
	if err := a.DB.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
		return 0, err
	}
	return at.Add(-changesOverlap).UnixMilli(), nil
}
