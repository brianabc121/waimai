package app

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// 聊天已读/未读 (docs/READ_RECEIPT_DESIGN.md). How far a side read is a
// message number that only moves forward ("read up to"): a page reports the
// last message it had on screen (§4), sending reads what came before, and
// "mark read" reads to the last one. Each step forward is a row of im_reads,
// with when and, at a store or the platform, who: when a message was read is
// the earliest row of the other side that reaches it (§12.2).

// readConv is one kind of conversation, as reading sees it.
type readConv struct {
	kind    string // what im_reads calls it
	threads string // the conversations
	msgs    string // their messages
	key     string // the column of msgs naming the conversation
	tkey    string // the column of threads that msgs names
}

// readSide is one side of a kind of conversation.
type readSide struct {
	side string // what im_reads calls it
	col  string // the conversation's <col>_read_id and <col>_unread
	// theirs: which of the conversation's messages, m, this side has to
	// read: the other side's, with the conversation as t. Taken back ones
	// never count (§5.6).
	theirs string
}

var (
	storeConv   = readConv{kind: "store", threads: "chat_threads", msgs: "chat_messages", key: "thread_id", tkey: "id"}
	supportConv = readConv{kind: "support", threads: "support_threads", msgs: "support_messages", key: "thread_id", tkey: "id"}

	// a customer reads the store's messages since they last removed the
	// conversation from their list; the store reads the customer's, but
	// not those the message assistant took (review 5b80f72 B19-7)
	storeCustomerSide = readSide{side: "customer", col: "customer",
		theirs: `m.sender <> 'customer' AND m.sent_at > COALESCE(t.customer_hidden_at, '-infinity')`}
	storeStoreSide   = readSide{side: "store", col: "store", theirs: `m.sender = 'customer' AND NOT m.quiet`}
	supportPartySide = readSide{side: "party", col: "party", theirs: `m.sender = 'platform'`}
	supportOwnSide   = readSide{side: "platform", col: "platform", theirs: `m.sender <> 'platform' AND NOT m.quiet`}
)

// ReadResult is where a side's reading of a conversation stands.
type ReadResult struct {
	ReadID int64 `json:"read_id"`
	Unread int   `json:"unread"`
	moved  bool
}

// readTo moves s's "read up to" in conversation id forward to the message
// to (0: the last one), never back and never past the last message; writes
// the step down with when and by whom (0: the reader themselves), and counts
// again what s has not read. Nothing moves when nothing new was reached.
func readTo(ctx context.Context, tx pgx.Tx, c readConv, s readSide, id, to, by int64) (ReadResult, error) {
	var old, last int64
	err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT t.%[1]s_read_id, COALESCE((SELECT max(m.id) FROM %[2]s m WHERE m.%[3]s = t.%[4]s), 0)
		FROM %[5]s t WHERE t.%[4]s = $1 FOR UPDATE`, s.col, c.msgs, c.key, c.tkey, c.threads), id).Scan(&old, &last)
	if isNoRows(err) {
		return ReadResult{}, nil
	}
	if err != nil {
		return ReadResult{}, err
	}
	want := to
	if want <= 0 || want > last {
		want = last
	}
	out := ReadResult{ReadID: max(old, want)}
	if want > old {
		if out.moved, err = readReaches(ctx, tx, c, s, id, old, want); err != nil {
			return out, err
		}
	}
	err = tx.QueryRow(ctx, fmt.Sprintf(`UPDATE %[1]s t SET %[2]s_read_id = $2,
			%[2]s_unread = (SELECT count(*) FROM %[3]s m WHERE m.%[4]s = t.%[5]s AND m.id > $2 AND m.recalled_at IS NULL AND %[6]s)
		WHERE t.%[5]s = $1 RETURNING %[2]s_unread`, c.threads, s.col, c.msgs, c.key, c.tkey, s.theirs), id, out.ReadID).Scan(&out.Unread)
	if err != nil {
		return out, err
	}
	if out.moved {
		err = imNoteRead(ctx, tx, c.kind, id, s.side, out.ReadID, by)
	}
	return out, err
}

// readReaches says whether reading conversation id on from message from up
// to message to reaches any message s has to read: a step over nothing but
// one's own is no step, written down nowhere and told to nobody.
func readReaches(ctx context.Context, q Querier, c readConv, s readSide, id, from, to int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %[1]s m JOIN %[2]s t ON t.%[3]s = m.%[4]s
		WHERE m.%[4]s = $1 AND m.id > $2 AND m.id <= $3 AND m.recalled_at IS NULL AND %[5]s)`,
		c.msgs, c.threads, c.tkey, c.key, s.theirs), id, from, to).Scan(&ok)
	return ok, err
}

// readBySending: who writes message msgID in conversation id read what came
// before (§12.1). When that reached something of the other side's, the step
// is written down and the message is what the other side is told.
func readBySending(ctx context.Context, q Querier, c readConv, s readSide, id, msgID, by int64) (int64, error) {
	var old int64
	if err := q.QueryRow(ctx, fmt.Sprintf(`SELECT %s_read_id FROM %s WHERE %s = $1`, s.col, c.threads, c.tkey), id).Scan(&old); err != nil {
		return 0, err
	}
	ok, err := readReaches(ctx, q, c, s, id, old, msgID)
	if err != nil || !ok {
		return 0, err
	}
	return msgID, imNoteRead(ctx, q, c.kind, id, s.side, msgID, by)
}

// imNoteRead writes down that side read conversation id up to message to.
func imNoteRead(ctx context.Context, q Querier, kind string, id int64, side string, to, by int64) error {
	var who *int64
	if by != 0 {
		who = &by
	}
	_, err := q.Exec(ctx, `INSERT INTO im_reads (kind, thread_id, side, to_id, by_user) VALUES ($1,$2,$3,$4,$5)`, kind, id, side, to, who)
	return err
}

// imRead is one step of a side's reading.
type imRead struct {
	to int64
	at time.Time
	by string // the member of staff or administrator, by name
}

// readsOf reads a side's steps in a conversation, in order.
func readsOf(ctx context.Context, q Querier, kind string, id int64, side string) ([]imRead, error) {
	rows, err := q.Query(ctx, `SELECT r.to_id, r.at, COALESCE(NULLIF(u.display_name,''), u.username, '')
		FROM im_reads r LEFT JOIN users u ON u.id = r.by_user
		WHERE r.kind=$1 AND r.thread_id=$2 AND r.side=$3 ORDER BY r.to_id, r.at`, kind, id, side)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []imRead
	for rows.Next() {
		var r imRead
		if err := rows.Scan(&r.to, &r.at, &r.by); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// readOf is the first step that reached message id: when it was read, and
// by whom. "Read up to" only moves forward, so the steps in the order of
// their to are also in the order of time.
func readOf(reads []imRead, id int64) *imRead {
	i := sort.Search(len(reads), func(i int) bool { return reads[i].to >= id })
	if i == len(reads) {
		return nil
	}
	return &reads[i]
}

// readOne is readOf for one message.
func readOne(ctx context.Context, q Querier, kind string, id int64, side string, msgID int64) (*imRead, error) {
	var r imRead
	err := q.QueryRow(ctx, `SELECT r.to_id, r.at, COALESCE(NULLIF(u.display_name,''), u.username, '')
		FROM im_reads r LEFT JOIN users u ON u.id = r.by_user
		WHERE r.kind=$1 AND r.thread_id=$2 AND r.side=$3 AND r.to_id >= $4 ORDER BY r.to_id, r.at LIMIT 1`, kind, id, side, msgID).
		Scan(&r.to, &r.at, &r.by)
	if isNoRows(err) {
		return nil, nil
	}
	return &r, err
}

// readCleanup: the steps of reading outlive no conversation (the longest
// kept is a reported one, chat_alerts.go).
var readCleanup = []string{
	fmt.Sprintf(`DELETE FROM im_reads WHERE at < now() - interval '%d days'`, chatKeepDays+chatReportKeepDays+30),
}

// MsgReceipt is what the menu of one message says about its reading
// (docs/READ_RECEIPT_DESIGN.md §5.2): of the reader's own message, whether
// the other side read it and when; of the other side's, when the reader's
// side read it, and at a store or the platform who (§6.1).
type MsgReceipt struct {
	Mine   bool       `json:"mine"`
	SentAt time.Time  `json:"sent_at"`
	Read   bool       `json:"read"`
	At     *time.Time `json:"at,omitempty"` // none when the reader keeps it to themselves (§11)
	By     string     `json:"by,omitempty"` // who on a store's or the platform's side
}

// ChatReceipt is a message's receipt in a store's chat or in platform
// support, as self sees it. Who at the store read is for the store, who at
// the platform for the platform: a customer sees "read", a store "客服已读".
// A customer who hides when they were online hides when they read (§11),
// but not from the platform; a store that blocked a customer is hidden from
// them, as it is online (IM_UX §6.18).
func (a *App) ChatReceipt(ctx context.Context, self, peer, id string) (*MsgReceipt, error) {
	c, err := convOf(self, peer)
	if err != nil {
		return nil, err
	}
	m, err := a.convMsg(ctx, a.DB, c, id, false, false)
	if err != nil {
		return nil, err
	}
	out := &MsgReceipt{Mine: c.account(m.sender) == self, SentAt: m.at}
	// the side that reads a message is the one that did not send it
	kind, side := "store", "store"
	switch {
	case c.support && m.sender == "platform":
		kind, side = "support", "party"
	case c.support:
		kind, side = "support", "platform"
	case m.sender == "store":
		side = "customer"
	}
	r, err := readOne(ctx, a.DB, kind, m.thread, side, m.id)
	if err != nil || r == nil {
		return out, err
	}
	out.Read, out.At = true, &r.at
	selfKind, _ := imParty(self)
	// who read: for their own side's colleagues, and for the platform
	if self == platformIM || !out.Mine && selfKind != "customer" {
		out.By = r.by
	}
	if self == platformIM || !out.Mine {
		return out, nil
	}
	// the reader keeps when they read to themselves
	hidden := false
	switch side {
	case "customer":
		err = a.DB.QueryRow(ctx, `SELECT online_hidden FROM customers WHERE id=$1`, c.customerID).Scan(&hidden)
	case "store":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_blocks WHERE branch_id=$1 AND customer_id=$2)`, c.branchID, c.customerID).Scan(&hidden)
	case "party":
		if k, cid := imParty(c.party); k == "customer" {
			err = a.DB.QueryRow(ctx, `SELECT online_hidden FROM customers WHERE id=$1`, cid).Scan(&hidden)
		}
	}
	if hidden {
		out.At = nil
	}
	return out, err
}
