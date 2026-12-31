package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// 聊天已读/未读第二批 (docs/READ_RECEIPT_DESIGN.md §6.1, §6.2): at a store,
// and at the platform's support desk, a whole team reads one inbox. Under
// the other side's last message the team sees who of them saw it and when
// ("小林 看过 12:35"); seen and not answered for 3 minutes, the conversation
// is "已读未回" until someone answers or says it needs no answer. The other
// side never sees who: for them it is "read".

const (
	// waitAfter: seen this long ago and nobody answered, it is "已读未回"
	waitAfter = 3 * time.Minute
	// waitWithin: a message older than this is not waited on any more; a
	// "mark all read" over old conversations does not make them all wait
	waitWithin = 24 * time.Hour
	// deskSteps: how many of the team's steps the panel beside the
	// conversation shows
	deskSteps = 5
)

// deskConv is a team's inbox, as §6.1 and §6.2 see it.
type deskConv struct {
	kind    string // im_reads' kind
	side    string // im_reads' side of the team
	peer    string // im_reads' side of the other one
	threads string
	msgs    string
	theirs  string // m is a message of the other side
	ours    string // a is the team's answer: a person's, not the assistant's or the automatic one
	read    string // the team's "read up to"
	peerCol string // the other side's
	skip    string // "不用回": the other side's message that needs no answer
}

var (
	storeDesk = deskConv{kind: "store", side: "store", peer: "customer", threads: "chat_threads", msgs: "chat_messages",
		theirs: `m.sender = 'customer'`, ours: `a.sender = 'store' AND a.staff_user_id IS NOT NULL AND NOT a.bot`,
		read: "store_read_id", peerCol: "customer_read_id", skip: "store_skip_id"}
	supportDesk = deskConv{kind: "support", side: "platform", peer: "party", threads: "support_threads", msgs: "support_messages",
		theirs: `m.sender <> 'platform'`, ours: `a.sender = 'platform' AND a.staff_user_id IS NOT NULL AND NOT a.bot`,
		read: "platform_read_id", peerCol: "party_read_id", skip: "platform_skip_id"}
)

// DeskSeen is who of the team saw the other side's last message, and
// when; Waiting is how many minutes it has waited for an answer since, from
// 3 on (§6.2), and 0 when it does not wait.
type DeskSeen struct {
	ID      int64     `json:"id"` // the message
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"`
	Waiting int       `json:"waiting,omitempty"`
}

// deskSeenSQL finds, in each conversation where says, the other side's last
// message that asks for something (not a sticker, not taken back, not one
// the message assistant took), and the team's first step that reached it.
// Whether someone answered since is asked apart, of the few that may wait
// (deskAnswered).
func deskSeenSQL(d deskConv, where string) string {
	return fmt.Sprintf(`SELECT t.id, x.id, x.sent_at, r.at, COALESCE(NULLIF(u.display_name,''), u.username, ''), t.%[4]s >= x.id
		FROM %[1]s t
		CROSS JOIN LATERAL (SELECT m.id, m.sent_at FROM %[2]s m WHERE m.thread_id = t.id AND %[3]s AND NOT m.quiet
			AND m.recalled_at IS NULL AND m.kind <> 'sticker' ORDER BY m.id DESC LIMIT 1) x
		JOIN LATERAL (SELECT r.at, r.by_user FROM im_reads r WHERE r.kind = '%[5]s' AND r.thread_id = t.id AND r.side = '%[6]s'
			AND r.to_id >= x.id ORDER BY r.to_id, r.at LIMIT 1) r ON true
		LEFT JOIN users u ON u.id = r.by_user
		WHERE `, d.threads, d.msgs, d.theirs, d.skip, d.kind, d.side) + where
}

// deskAnswered takes from waiting (by conversation: the message it may wait
// on) those the team answered since. An EXISTS a row in deskSeenSQL asked it
// of every conversation, the answered and the week-old ones too, and was
// guessed at so much that the database compiled the query first
// (docs/IM_PERF_DESIGN.md LT3).
func (a *App) deskAnswered(ctx context.Context, d deskConv, waiting map[int64]*DeskSeen) error {
	if len(waiting) == 0 {
		return nil
	}
	threads, msgs := make([]int64, 0, len(waiting)), make([]int64, 0, len(waiting))
	for id, s := range waiting {
		threads, msgs = append(threads, id), append(msgs, s.ID)
	}
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT w.thread FROM unnest($1::bigint[], $2::bigint[]) w(thread, msg)
		CROSS JOIN LATERAL (SELECT 1 FROM %s a WHERE a.thread_id = w.thread AND a.id > w.msg AND %s LIMIT 1) y`, d.msgs, d.ours), threads, msgs)
	if err != nil {
		return err
	}
	answered, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	for _, id := range answered {
		delete(waiting, id)
	}
	return err
}

// deskSeen is who saw the other side's last message in the conversations
// where says, by conversation; b, for a store, counts the minutes it waited
// in its opening hours only (§6.2).
func (a *App) deskSeen(ctx context.Context, d deskConv, b *Branch, where string, args ...any) (map[int64]*DeskSeen, error) {
	rows, err := a.DB.Query(ctx, deskSeenSQL(d, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, waiting := map[int64]*DeskSeen{}, map[int64]*DeskSeen{}
	now := time.Now()
	for rows.Next() {
		var id int64
		var s DeskSeen
		var sent time.Time
		var skipped bool
		if err := rows.Scan(&id, &s.ID, &sent, &s.At, &s.By, &skipped); err != nil {
			return nil, err
		}
		out[id] = &s
		// (openMinutes counts a minute that has begun)
		if !skipped && now.Sub(sent) < waitWithin && now.Sub(s.At) > waitAfter-time.Minute {
			waiting[id] = &s
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := a.deskAnswered(ctx, d, waiting); err != nil {
		return nil, err
	}
	for _, s := range waiting {
		if n := openMinutes(b, s.At, now); n >= int(waitAfter/time.Minute) {
			s.Waiting = n
		}
	}
	return out, nil
}

// openMinutes is how many minutes from from to to the store was open; the
// platform (b nil) is always open.
func openMinutes(b *Branch, from, to time.Time) int {
	if !to.After(from) {
		return 0
	}
	if b == nil || b.OpenTime == b.CloseTime {
		return int(to.Sub(from) / time.Minute)
	}
	n := 0
	for t := from; t.Before(to); t = t.Add(time.Minute) {
		if b.isOpen(t) {
			n++
		}
	}
	return n
}

// deskWaiting is the conversations of the store (or of the platform, b
// nil) that wait for an answer: those written to in the last day at most.
func (a *App) deskWaiting(ctx context.Context, d deskConv, b *Branch) ([]int64, error) {
	where, args := `t.last_at > now() - make_interval(secs => $1)`, []any{waitWithin.Seconds()}
	if b != nil {
		where += ` AND t.branch_id = $2`
		args = append(args, b.ID)
	}
	seen, err := a.deskSeen(ctx, d, b, where, args...)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for id, s := range seen {
		if s.Waiting > 0 {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// StoreWaiting is how many of the store's conversations wait for an answer
// (§6.2), among those the person may open (brands, as in ChatFilter).
func (a *App) StoreWaiting(ctx context.Context, branchID int64, brands []int64) (int, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return 0, err
	}
	ids, err := a.deskWaiting(ctx, storeDesk, b)
	if err != nil || brands == nil || len(ids) == 0 {
		return len(ids), err
	}
	var n int
	// (with the conversation's brand joined, as chatDealt names it: without
	// it the count failed for anyone held to some brands; review 21f1e0c B38-1)
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_threads t `+threadBrand+` WHERE t.id = ANY($1) AND `+chatDealt(2), ids, brands).Scan(&n)
	return n, err
}

// SkipStoreChat: the customer's last message needs no answer ("不用回",
// §6.2); their next one is waited on again.
func (a *App) SkipStoreChat(ctx context.Context, branchID, customerID int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE chat_threads t SET store_skip_id = COALESCE((SELECT max(m.id) FROM chat_messages m
		WHERE m.thread_id = t.id AND m.sender = 'customer'), 0) WHERE t.branch_id = $1 AND t.customer_id = $2`, branchID, customerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return notify(ctx, a.DB, storeChatEvent(branchID, customerID))
}

// SkipSupport is SkipStoreChat at the platform's support desk.
func (a *App) SkipSupport(ctx context.Context, party string) error {
	tag, err := a.DB.Exec(ctx, `UPDATE support_threads t SET platform_skip_id = COALESCE((SELECT max(m.id) FROM support_messages m
		WHERE m.thread_id = t.id AND m.sender <> 'platform'), 0) WHERE t.party = $1`, party)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return notify(ctx, a.DB, Event{Platform: true})
}

// DeskReads is the panel beside a conversation, for the team only
// (docs/READ_RECEIPT_DESIGN.md 效果图 03 ⑨): who of the team read, the
// latest first, and how far the other side read.
type DeskReads struct {
	Steps []DeskStep `json:"steps"`
	// Peer: the other side read up to this message of the team's; At is
	// left out when they keep it to themselves (§11)
	Peer *DeskStep `json:"peer,omitempty"`
	// Unseen: the team's first message they have not read yet
	Unseen *DeskStep `json:"unseen,omitempty"`
}

// DeskStep is one step of reading, or one message: when, who, and the
// message in a few words (Kind when it is no text).
type DeskStep struct {
	At   *time.Time `json:"at,omitempty"`
	By   string     `json:"by,omitempty"`
	Kind string     `json:"kind"`
	Text string     `json:"text"`
}

// deskMsg is a message in a few words.
func (a *App) deskMsg(ctx context.Context, d deskConv, id int64) (DeskStep, error) {
	var s DeskStep
	var body string
	var sealed []byte
	var by *string
	var recalled bool
	err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT m.kind, m.body, m.sealed, m.recalled_at IS NOT NULL,
			(SELECT COALESCE(NULLIF(u.display_name,''), u.username) FROM users u WHERE u.id = m.staff_user_id)
		FROM %s m WHERE m.id = $1`, d.msgs), id).Scan(&s.Kind, &body, &sealed, &recalled, &by)
	if err != nil {
		return s, err
	}
	if by != nil {
		s.By = *by
	}
	if recalled {
		s.Kind = "recalled"
		return s, nil
	}
	s.Text = preview(s.Kind, a.words(ctx, d.msgs, id, body, sealed))
	return s, nil
}

// deskReads fills the panel of conversation id; hidden: the other side
// keeps when they read to themselves.
func (a *App) deskReads(ctx context.Context, d deskConv, id int64, hidden bool) (*DeskReads, error) {
	out := &DeskReads{Steps: []DeskStep{}}
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT r.at, COALESCE(NULLIF(u.display_name,''), u.username, ''),
			(SELECT max(m.id) FROM %s m WHERE m.thread_id = r.thread_id AND m.id <= r.to_id AND %s)
		FROM im_reads r LEFT JOIN users u ON u.id = r.by_user
		WHERE r.kind = $1 AND r.thread_id = $2 AND r.side = $3 ORDER BY r.to_id DESC, r.at DESC LIMIT $4`, d.msgs, d.theirs),
		d.kind, id, d.side, deskSteps)
	if err != nil {
		return nil, err
	}
	type step struct {
		at  time.Time
		by  string
		msg *int64
	}
	var steps []step
	for rows.Next() {
		var s step
		if err := rows.Scan(&s.at, &s.by, &s.msg); err != nil {
			rows.Close()
			return nil, err
		}
		steps = append(steps, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, s := range steps {
		st := DeskStep{Kind: "text"}
		if s.msg != nil {
			if st, err = a.deskMsg(ctx, d, *s.msg); err != nil {
				return nil, err
			}
		}
		at := s.at
		st.At, st.By = &at, s.by
		out.Steps = append(out.Steps, st)
	}
	// how far the other side read: the team's last message they reached,
	// and the first they have not
	var read, unseen *int64
	err = a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT (SELECT max(m.id) FROM %[1]s m WHERE m.thread_id = t.id AND m.id <= t.%[2]s AND NOT (%[3]s) AND m.sender <> 'system' AND m.recalled_at IS NULL),
			(SELECT min(m.id) FROM %[1]s m WHERE m.thread_id = t.id AND m.id > t.%[2]s AND NOT (%[3]s) AND m.sender <> 'system' AND m.recalled_at IS NULL)
		FROM %[4]s t WHERE t.id = $1`, d.msgs, d.peerCol, d.theirs, d.threads), id).Scan(&read, &unseen)
	if err != nil {
		return nil, err
	}
	if read != nil {
		st, err := a.deskMsg(ctx, d, *read)
		if err != nil {
			return nil, err
		}
		if !hidden {
			if r, err := readOne(ctx, a.DB, d.kind, id, d.peer, *read); err != nil {
				return nil, err
			} else if r != nil {
				st.At = &r.at
			}
		}
		out.Peer = &st
	}
	if unseen != nil {
		st, err := a.deskMsg(ctx, d, *unseen)
		if err != nil {
			return nil, err
		}
		var at time.Time
		if err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT sent_at FROM %s WHERE id = $1`, d.msgs), *unseen).Scan(&at); err != nil {
			return nil, err
		}
		st.At = &at
		out.Unseen = &st
	}
	return out, nil
}

// StoreChatReads is the panel beside a store's conversation with a
// customer. A customer who hides when they were online hides when they read
// (§11).
func (a *App) StoreChatReads(ctx context.Context, branchID, customerID int64) (*DeskReads, error) {
	var id int64
	var hidden bool
	err := a.DB.QueryRow(ctx, `SELECT t.id, c.online_hidden FROM chat_threads t JOIN customers c ON c.id = t.customer_id
		WHERE t.branch_id = $1 AND t.customer_id = $2`, branchID, customerID).Scan(&id, &hidden)
	if isNoRows(err) {
		return &DeskReads{Steps: []DeskStep{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return a.deskReads(ctx, storeDesk, id, hidden)
}

// SupportReads is the panel beside a support conversation at the platform,
// which sees when everyone read (§10).
func (a *App) SupportReads(ctx context.Context, party string) (*DeskReads, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM support_threads WHERE party = $1`, party).Scan(&id)
	if isNoRows(err) {
		return &DeskReads{Steps: []DeskStep{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return a.deskReads(ctx, supportDesk, id, false)
}
