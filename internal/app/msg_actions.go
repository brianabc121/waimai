package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Recalling and reacting to a message in a store's chat and in platform
// support (docs/IM_UX_DESIGN.md §6.8, §6.9). Quoting is in ChatSend (the message says which one it quotes).

// RecallWindow is how long after sending a message its sender can take it back.
const RecallWindow = 15 * time.Minute

var (
	errRecallLate = Err(http.StatusConflict, "RECALL_LATE", "a message can be recalled within 15 minutes of sending it")
	errNotYours   = Err(http.StatusForbidden, "FORBIDDEN", "only its sender can recall a message")
)

// convMsg is one message of a conversation, found by an id a page knows it by.
type convMsg struct {
	id, thread int64
	sender     string // as the table keeps it
	at         time.Time
	recalled   bool
	bot        bool
	// quiet: taken by the assistant, never counted unread (review 5b80f72 B19-7)
	quiet bool
}

// convMsg finds a message of the conversation by the id the pages know it
// by: its server id, else its client id, which either side makes up, so the
// first with it (a later copy does not stand for it). own: only self's own
// messages, for taking one back (review 5b80f72 B19-6).
func (a *App) convMsg(ctx context.Context, q Querier, c *chatConv, id string, lock, own bool) (*convMsg, error) {
	if !msgIDOK.MatchString(id) {
		return nil, ErrNotFound
	}
	where, args := "t.customer_id=$1 AND t.branch_id=$2", []any{c.customerID, c.branchID, id}
	from := "chat_messages m JOIN chat_threads t ON t.id=m.thread_id"
	if c.support {
		where, args = "t.party=$1", []any{c.party, id}
		from = "support_messages m JOIN support_threads t ON t.id=m.thread_id"
	}
	n := "$3"
	if c.support {
		n = "$2"
	}
	if own {
		mine := "m.sender = 'customer'"
		switch {
		case c.support && c.self == platformIM:
			mine = "m.sender = 'platform'"
		case c.support:
			mine = "m.sender <> 'platform'"
		case c.self != customerIM(c.customerID):
			mine = "m.sender = 'store'"
		}
		where += " AND " + mine
	}
	sql := `SELECT m.id, m.thread_id, m.sender, m.sent_at, m.recalled_at IS NOT NULL, m.bot, m.quiet FROM ` + from +
		` WHERE ` + where + ` AND (m.client_msg_id = ` + n + ` OR m.im_msg_id = ` + n + `)
		ORDER BY (m.im_msg_id = ` + n + `) DESC, m.id LIMIT 1`
	if lock {
		sql += " FOR UPDATE OF m"
	}
	var m convMsg
	err := q.QueryRow(ctx, sql, args...).Scan(&m.id, &m.thread, &m.sender, &m.at, &m.recalled, &m.bot, &m.quiet)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &m, err
}

// ChatRecall takes back one of self's messages: both sides see that it was
// recalled, the platform still reads it.
func (a *App) ChatRecall(ctx context.Context, self, peer, id string) error {
	c, err := convOf(self, peer)
	if err != nil {
		return err
	}
	table, threads := "chat_messages", "chat_threads"
	if c.support {
		table, threads = "support_messages", "support_threads"
	}
	var store Event
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.convMsg(ctx, tx, c, id, true, true)
		if errors.Is(err, ErrNotFound) {
			// none of self's own has it: the other side's is not self's to take back
			if _, other := a.convMsg(ctx, tx, c, id, false, false); other == nil {
				return errNotYours
			}
		}
		if err != nil {
			return err
		}
		switch {
		case c.account(m.sender) != self || m.bot:
			return errNotYours
		case m.recalled:
			return nil
		case time.Since(m.at) > RecallWindow:
			return errRecallLate
		}
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET recalled_at=now() WHERE id=$1`, m.id); err != nil {
			return err
		}
		// not read yet by the other side: it no longer counts as unread (§5.6)
		reader := "store"
		switch {
		case c.support && m.sender == "platform":
			reader = "party"
		case c.support:
			reader = "platform"
		case m.sender == "store":
			reader = "customer"
		}
		// one the assistant took never counted (review 5b80f72 B19-7)
		if !m.quiet {
			if _, err := tx.Exec(ctx, `UPDATE `+threads+` SET `+reader+`_unread = GREATEST(`+reader+`_unread - 1, 0)
				WHERE id=$1 AND `+reader+`_read_id < $2`, m.thread, m.id); err != nil {
				return err
			}
		}
		// the lists' last line says so when it was the last message
		if err := tx.QueryRow(ctx, `UPDATE `+threads+` t SET last_kind='recalled', last_text='', last_sealed=NULL
			WHERE t.id=$1 AND NOT EXISTS (SELECT 1 FROM `+table+` x WHERE x.thread_id=t.id AND x.id > $2)
			RETURNING 0`, m.thread, m.id).Scan(new(int)); err != nil && !isNoRows(err) {
			return err
		}
		if !c.support {
			store = storeChatEvent(c.branchID, c.customerID)
		} else if k, id := imParty(c.party); k == "desk" {
			store = supportEvent(id)
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.tellChange(ctx, c, id)
	if store.BranchID != 0 {
		_ = notify(ctx, a.DB, store)
	}
	return nil
}

// ChatReact sets self's reaction to a message; "" takes it back.
func (a *App) ChatReact(ctx context.Context, self, peer, id, emoji string) error {
	c, err := convOf(self, peer)
	if err != nil {
		return err
	}
	if emoji != "" && !emojiOK(emoji) {
		return ErrValidation("a reaction is one emoji")
	}
	kind := "store"
	if c.support {
		kind = "support"
	}
	m, err := a.convMsg(ctx, a.DB, c, id, false, false)
	if err != nil {
		return err
	}
	if m.recalled {
		return ErrNotFound
	}
	if emoji == "" {
		_, err = a.DB.Exec(ctx, `DELETE FROM msg_reactions WHERE kind=$1 AND msg_id=$2 AND who=$3`, kind, m.id, self)
	} else {
		_, err = a.DB.Exec(ctx, `INSERT INTO msg_reactions (kind, msg_id, who, emoji) VALUES ($1,$2,$3,$4)
			ON CONFLICT (kind, msg_id, who) DO UPDATE SET emoji=EXCLUDED.emoji, at=now(), seen_at=NULL`, kind, m.id, self, emoji)
	}
	if err != nil {
		return err
	}
	a.tellChange(ctx, c, id)
	return nil
}

// tellChange tells both sides' pages that a message changed: they fetch it again.
func (a *App) tellChange(ctx context.Context, c *chatConv, id string) {
	for _, to := range [][2]string{{c.self, c.peer}, {c.peer, c.self}} {
		a.tellChatHint(ctx, to[0], ChatHint{To: to[0], Peer: to[1], Edit: id})
	}
}

// emojiOK: one emoji (with its joiners and modifiers), no letters nor digits.
func emojiOK(s string) bool {
	if len(s) > 32 || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	n := 0
	for _, r := range s {
		if r < 0x80 || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			return false
		}
		n++
	}
	return n > 0 && n <= 10
}
