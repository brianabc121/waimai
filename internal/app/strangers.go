package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// 陌生消息 (docs/CONTACTS_DESIGN.md §6): a private chat (dm.go) someone else
// began, from a person who is no contact of the customer's, waits apart from
// their chats until they take it or answer. It counts in no red number and
// sends no reminder of its own: one a day at most says that people wrote.
// Until it is taken, the one who wrote sees neither whether it was read nor
// whether the other is here, and sends words only.
//
// Whether a chat is a stranger's is asked of the two people each time, not
// written down: one who becomes a contact, by hand or by following each
// other, is among the chats at once (LX24). What is written down is what the
// customer did: took it (other_accepted_at), or let it be
// (other_ignored_at). Only the side that did not begin a chat has strangers:
// deal_threads.seller_id, "other".

const (
	// strangersKeep: one nobody took for so long is let be by itself (LX23)
	strangersKeep = 30 * 24 * time.Hour
	// strangersTellEvery: the reminder that strangers wrote (LX17)
	strangersTellEvery = 24 * time.Hour
	// strangersMax: what the list shows
	strangersMax = 200
	// strangersLink is where the reminder leads
	strangersLink = "/messages?view=strangers"
)

var errDMTextOnly = Err(http.StatusConflict, "DM_TEXT_ONLY", "until they take the chat or answer, only words can be sent")

// dmWaiting says in a query that private chat t waits for its other side to
// take it: that side did not, nor is the one who wrote a contact of theirs.
var dmWaiting = `(t.other_accepted_at IS NULL AND NOT ` + contactSQL("t.seller_id", "t.customer_id") + `)`

// dmStranger says in a query that private chat t is a stranger's to
// customer $1: what MyDMs leaves out of the chats, the inbox's number
// (inboxCountSQL) out of its count, and Strangers lists.
var dmStranger = `(t.seller_id = $1 AND ` + dmWaiting + `)`

// strangersListed are the chats on the list of 陌生消息 of a customer (whose
// id is in the query as who): something was said, they did not let it be,
// and the writer is neither blocked nor gone.
func strangersListed(who string) string {
	return `t.kind = 'member' AND t.seller_id = ` + who + ` AND t.last_sender <> '' AND t.other_ignored_at IS NULL AND ` + dmWaiting + `
		AND NOT EXISTS (SELECT 1 FROM customer_blocks sb WHERE sb.customer_id = t.seller_id AND sb.blocked_id = t.customer_id)
		AND EXISTS (SELECT 1 FROM customers sc WHERE sc.id = t.customer_id AND sc.closed_at IS NULL)`
}

// dmWaits says whether a private chat still waits for its other side.
func dmWaits(ctx context.Context, q Querier, t *dealThread) (bool, error) {
	if t.Kind != "member" {
		return false, nil
	}
	var waits bool
	err := q.QueryRow(ctx, `SELECT `+dmWaiting+` FROM deal_threads t WHERE t.id=$1`, t.ID).Scan(&waits)
	if isNoRows(err) {
		return false, nil
	}
	return waits, err
}

// dmMedia refuses anything but words from the one who began a private chat
// while it waits for the other to take it (LX19).
func dmMedia(ctx context.Context, q Querier, t *dealThread, side string) error {
	if t.Kind != "member" || side != "customer" {
		return nil
	}
	waits, err := dmWaits(ctx, q, t)
	if err == nil && waits {
		return errDMTextOnly
	}
	return err
}

// InboxStrangers is the line "陌生消息" on top of the chats (LX16); nil when
// nobody waits.
type InboxStrangers struct {
	// N people wait, New of them with something not read; Names are the
	// latest two
	N     int       `json:"n"`
	New   int       `json:"new"`
	Names []string  `json:"names"`
	At    time.Time `json:"at"`
}

func (a *App) inboxStrangers(ctx context.Context, customerID int64) (*InboxStrangers, error) {
	// and who found the customer's Telegram bot by themselves (docs/TELEGRAM_DESIGN.md HT10)
	rows, err := a.DB.Query(ctx, `(SELECT t.customer_id, '', t.last_at AS at, t.other_unread > 0 FROM deal_threads t
			WHERE `+strangersListed("$1")+` ORDER BY t.last_at DESC LIMIT $2)
		UNION ALL
		(SELECT 0, `+teleShownSQL+`, c.last_at, c.unread > 0 FROM telegram_chats c
			WHERE c.customer_id=$1 AND c.last_at IS NOT NULL AND `+teleStranger+` ORDER BY c.last_at DESC LIMIT $2)
		ORDER BY at DESC LIMIT $2`, customerID, strangersMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &InboxStrangers{Names: []string{}}
	var first []int64 // of Names, 0 where the name is there already
	for rows.Next() {
		var id int64
		var name string
		var at time.Time
		var fresh bool
		if err := rows.Scan(&id, &name, &at, &fresh); err != nil {
			return nil, err
		}
		if out.N == 0 {
			out.At = at
		}
		out.N++
		if fresh {
			out.New++
		}
		if len(first) < 2 {
			first, out.Names = append(first, id), append(out.Names, name)
		}
	}
	if err := rows.Err(); err != nil || out.N == 0 {
		return nil, err
	}
	rows.Close()
	faces, err := customerFaces(ctx, a.DB, first)
	if err != nil {
		return nil, err
	}
	for i, id := range first {
		if id != 0 {
			out.Names[i] = faces[id].Name
		}
	}
	return out, nil
}

// StrangerRow is one line of 陌生消息.
type StrangerRow struct {
	*DMRow
	// Group: a group the two are both in now
	Group string `json:"group,omitempty"`
	// New: a new account (as the groups have it: some days old, no order)
	New bool `json:"new,omitempty"`
}

// Strangers lists who waits under 陌生消息, the latest first.
func (a *App) Strangers(ctx context.Context, customerID int64) ([]*StrangerRow, error) {
	list, err := a.dmRows(ctx, customerID, strangersListed("$1"), strangersMax)
	if err != nil {
		return nil, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*StrangerRow, len(list))
	at := map[int64]*StrangerRow{}
	ids := make([]int64, len(list))
	for i, d := range list {
		out[i] = &StrangerRow{DMRow: d}
		ids[i], at[d.otherID] = d.otherID, out[i]
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.created_at, EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND `+levelDoneSQL+`),
			coalesce((SELECT g.name FROM chat_group_members x
				JOIN chat_group_members y ON y.group_id = x.group_id AND y.customer_id = c.id AND y.left_at IS NULL
				JOIN chat_groups g ON g.id = x.group_id AND g.status = 'active'
				WHERE x.customer_id = $1 AND x.left_at IS NULL ORDER BY g.kind = 'own' DESC, g.id DESC LIMIT 1), '')
		FROM customers c WHERE c.id = ANY($2)`, customerID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var joined time.Time
		var ordered bool
		var group string
		if err := rows.Scan(&id, &joined, &ordered, &group); err != nil {
			return nil, err
		}
		at[id].Group, at[id].New = group, ownNewbie(rules, joined, ordered)
	}
	return out, rows.Err()
}

// StrangerAbout is what someone sees of a stranger before taking the chat
// (LX18).
type StrangerAbout struct {
	Groups []string `json:"groups"`
	// Joined is the month their account was made, 2026-09
	Joined string `json:"joined"`
	// Posts: how many posts of theirs the reader sees; left out when their
	// page is their own
	Posts *int `json:"posts,omitempty"`
	New   bool `json:"new,omitempty"`
}

func (a *App) strangerAbout(ctx context.Context, me, other int64, handle string) (*StrangerAbout, error) {
	out := &StrangerAbout{}
	var err error
	if out.Groups, err = sharedGroups(ctx, a.DB, me, other, 3); err != nil {
		return nil, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	var joined time.Time
	var ordered bool
	if err := a.DB.QueryRow(ctx, `SELECT c.created_at, EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND `+levelDoneSQL+`)
		FROM customers c WHERE c.id=$1`, other).Scan(&joined, &ordered); err != nil {
		return nil, err
	}
	out.Joined, out.New = joined.Format("2006-01"), ownNewbie(rules, joined, ordered)
	s, err := a.seePerson(ctx, PostViewer{CustomerID: me}, handle)
	if err == errPersonNotFound {
		return out, nil
	}
	if err != nil || s.hidden {
		return out, err
	}
	n := 0
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM posts p WHERE p.customer_id=$1 AND `+s.status+s.window, other).Scan(&n); err != nil {
		return nil, err
	}
	out.Posts = &n
	return out, nil
}

// TakeDM takes a stranger's chat: it is among the chats from now on (LX20).
// LeaveDM lets it be: off the list, the writer not told, and nothing more of
// it shown or reminded of (LX21). Both only for the side it was sent to; to
// do it again changes nothing.
func (a *App) TakeDM(ctx context.Context, customerID, threadID int64) error {
	return a.answerStranger(ctx, customerID, threadID, `other_accepted_at = coalesce(other_accepted_at, now()), other_ignored_at = NULL`, true)
}

func (a *App) LeaveDM(ctx context.Context, customerID, threadID int64) error {
	return a.answerStranger(ctx, customerID, threadID, `other_ignored_at = CASE WHEN other_accepted_at IS NULL THEN now() END`, false)
}

func (a *App) answerStranger(ctx context.Context, customerID, threadID int64, set string, tell bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, t, err := memberThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		if t.SellerID != customerID {
			return errNotDM
		}
		if _, err := tx.Exec(ctx, `UPDATE deal_threads SET `+set+` WHERE id=$1`, t.ID); err != nil {
			return err
		}
		if tell { // the writer's page too: they see now what was read
			return dealNotify(ctx, tx, t)
		}
		return notify(ctx, tx, Event{CustomerID: customerID, Conv: t.inboxConv(true)})
	})
}

// LeaveAllStrangers lets everyone on the list be ("全部不理会"), the ones on
// Telegram too. It says how many.
func (a *App) LeaveAllStrangers(ctx context.Context, customerID int64) (int, error) {
	tag, err := a.DB.Exec(ctx, `UPDATE deal_threads t SET other_ignored_at = now() WHERE `+strangersListed("$1"), customerID)
	if err != nil {
		return 0, err
	}
	n := int(tag.RowsAffected())
	if tag, err = a.DB.Exec(ctx, `UPDATE telegram_chats c SET ignored_at = now(), unread = 0
		WHERE c.customer_id=$1 AND c.last_at IS NOT NULL AND `+teleStranger, customerID); err != nil {
		return n, err
	}
	n += int(tag.RowsAffected())
	if n > 0 {
		err = notify(ctx, a.DB, Event{CustomerID: customerID})
	}
	return n, err
}

// StrangerSweep is the worker's task: what nobody took for a month is let
// be, and whoever has strangers waiting is told so, once a day at most and
// never at night. It answers how many were told.
func (a *App) StrangerSweep(ctx context.Context) (int, error) {
	return a.strangerSweepAt(ctx, time.Now())
}

func (a *App) strangerSweepAt(ctx context.Context, now time.Time) (int, error) {
	if _, err := a.DB.Exec(ctx, `UPDATE deal_threads t SET other_ignored_at = $1 WHERE t.kind = 'member' AND t.other_accepted_at IS NULL
		AND t.other_ignored_at IS NULL AND t.last_sender <> '' AND t.last_at < $2 AND `+dmWaiting, now, now.Add(-strangersKeep)); err != nil {
		return 0, err
	}
	if a.pushSender("web") == nil {
		return 0, nil
	}
	// who has something new since they were last told, and how many wrote it
	type due struct {
		id int64
		n  int
	}
	rows, err := a.DB.Query(ctx, `SELECT w.who, count(*) FROM (
			SELECT t.seller_id AS who, t.last_at AS at FROM deal_threads t WHERE `+strangersListed("t.seller_id")+` AND t.other_unread > 0
			UNION ALL
			SELECT c.customer_id, c.last_at FROM telegram_chats c WHERE c.customer_id IS NOT NULL AND `+teleStranger+` AND c.unread > 0
		) w JOIN community_profiles p ON p.customer_id = w.who
		WHERE p.strangers_tell AND (p.strangers_told_at IS NULL OR p.strangers_told_at <= $1)
			AND EXISTS (SELECT 1 FROM customer_devices d WHERE d.customer_id = w.who)
		GROUP BY w.who, p.strangers_told_at
		HAVING max(w.at) > greatest(coalesce(p.strangers_told_at, '-infinity'), $2::timestamptz)
		ORDER BY w.who LIMIT 500`, now.Add(-strangersTellEvery), now.Add(-2*strangersTellEvery))
	if err != nil {
		return 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.n)
	})
	if err != nil {
		return 0, err
	}
	told := 0
	var failed []error
	zones := map[int64]*time.Location{}
	for _, d := range list {
		loc, err := a.customerZone(ctx, d.id, zones)
		if err != nil {
			failed = append(failed, fmt.Errorf("strangers of customer %d: %w", d.id, err))
			continue
		}
		if quietLeft(now, loc, followQuietFrom, followQuietTo) > 0 {
			continue // in the morning
		}
		// taken before it is sent: two sweeps at once tell them once
		tag, err := a.DB.Exec(ctx, `UPDATE community_profiles SET strangers_told_at = $2 WHERE customer_id=$1
			AND (strangers_told_at IS NULL OR strangers_told_at <= $3)`, d.id, now, now.Add(-strangersTellEvery))
		if err != nil {
			failed = append(failed, fmt.Errorf("strangers of customer %d: %w", d.id, err))
			continue
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		key := "sys.push.dm.strangers"
		if d.n == 1 {
			key = "sys.push.dm.stranger1"
		}
		_ = a.pushCustomer(ctx, d.id, PushMessage{TitleKey: key, Args: []string{"n", strconv.Itoa(d.n)}, Tag: "dm-strangers", URL: strangersLink})
		told++
	}
	return told, errors.Join(failed...)
}
