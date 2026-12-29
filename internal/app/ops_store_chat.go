package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 运营号私聊商家 (docs/OPS_API_DESIGN.md YY51, YY52, YY56): an account of
// the platform writes to a store as its customers do, in the store's chat
// (chat.go), the account the customer side. The store reads it in 客户消息
// with the account's tag always; it never reaches the store's reply time,
// its message assistant nor its usage, and nothing is pushed or texted to
// the account. Beside the conversation ops_store_chats keeps who began it
// and by which key. The rules of ops_chat.go, for a store:
//
//   - the account writes at most ChatFirst messages before someone at the
//     store answers, words only;
//   - one store is written to first by the platform's accounts once in 7
//     days, and not for 30 days after it did not answer one;
//   - not to a store that closed its chat or blocked the account;
//   - the first ones count in the same numbers a day as the people's.
//
// The key hears of what the store writes (ops.chat.message, kind store).

var errOpsStoreChatNotFound = Err(http.StatusNotFound, "CHAT_NOT_FOUND", "no such conversation of the key's accounts")

// opsStoreBegun: an account wrote to the store o. The conversation is there
// a moment before its first message; one that never got it (the server
// stopped in between) is not one of the day's, nor of the week's (review
// bea0966 B54b-14).
const opsStoreBegun = `(o.created_at > now() - interval '5 minutes' OR EXISTS (SELECT 1 FROM chat_threads t WHERE t.id = o.thread_id AND t.msg_count > 0))`

// opsFirstToday counts the conversations the accounts began today, with
// people and with stores, in the caller's transaction (YY56).
func opsFirstToday(ctx context.Context, tx pgx.Tx, rules OpsRules, keyID, accountID int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('opschat:first'))`); err != nil {
		return err
	}
	var mine, key, all int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE account_id = $1), count(*) FILTER (WHERE key_id = $2), count(*)
		FROM (SELECT account_id, key_id FROM ops_chats WHERE first_by = 'ops' AND created_at >= `+opsDayStart+`
			UNION ALL SELECT o.account_id, o.key_id FROM ops_store_chats o WHERE o.created_at >= `+opsDayStart+` AND `+opsStoreBegun+`) x`,
		accountID, keyID).Scan(&mine, &key, &all); err != nil {
		return err
	}
	switch {
	case mine >= rules.ChatDay:
		return errOpsLimit("chat_account_day", rules.ChatDay)
	case key >= rules.ChatKeyDay:
		return errOpsLimit("chat_key_day", rules.ChatKeyDay)
	case all >= rules.ChatAllDay:
		return errOpsLimit("chat_all_day", rules.ChatAllDay)
	}
	return nil
}

// storeAnswered: someone at the store wrote, not this system for it (the
// closed store's answer, a sending of cards, the assistant).
const storeAnswered = `sender = 'store' AND staff_user_id IS NOT NULL AND NOT bot`

// OpsStoreChatIn is a key's message to a store, by its page (slug).
type OpsStoreChatIn struct {
	As       int64  `json:"as"`
	Store    string `json:"store"`
	Body     string `json:"body"`
	Lang     string `json:"lang"`
	ClientID string `json:"client_id"`
	AI       bool   `json:"ai"`
}

// OpsStoreChatSent is a key's message to a store written.
type OpsStoreChatSent struct {
	ChatID    int64 `json:"chat_id"`
	MessageID int64 `json:"message_id"`
}

type opsStoreChat struct {
	ThreadID, AccountID, BranchID int64
}

func loadOpsStoreChat(ctx context.Context, q Querier, id int64) (*opsStoreChat, error) {
	c := &opsStoreChat{ThreadID: id}
	err := q.QueryRow(ctx, `SELECT account_id, branch_id FROM ops_store_chats WHERE thread_id=$1`, id).Scan(&c.AccountID, &c.BranchID)
	if isNoRows(err) {
		return nil, errOpsStoreChatNotFound
	}
	return c, err
}

// OpsStartStoreChat writes to a store as an account, beginning their
// conversation when there is none.
func (a *App) OpsStartStoreChat(ctx context.Context, key *OpsKey, in OpsStoreChatIn) (*OpsStoreChatSent, error) {
	in.Store = strings.TrimSpace(in.Store)
	if in.Store == "" {
		return nil, OpenFieldError("store", "the store's page, as in its address")
	}
	di := DealIn{Body: in.Body}
	if _, err := a.dealText(ctx, &di); err != nil {
		return nil, err
	}
	o, rules, err := a.opsWriter(ctx, a.DB, key, in.As)
	if err != nil {
		return nil, err
	}
	var c *opsStoreChat
	made := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var branch int64
		var on bool
		err := tx.QueryRow(ctx, `SELECT id, chat_enabled AND deleted_at IS NULL FROM branches WHERE slug=$1`, in.Store).Scan(&branch, &on)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "STORE_NOT_FOUND", "no such store")
		}
		if err != nil {
			return err
		}
		if !on {
			return errChatClosed
		}
		// the store's, whichever account writes: two at once both read that
		// nobody had written (review bea0966 B54b-4)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('opsstore:' || $1::bigint::text))`, branch); err != nil {
			return err
		}
		var thread int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT o.thread_id FROM ops_store_chats o WHERE o.account_id=$1 AND o.branch_id=$2 AND `+opsStoreBegun+`), 0)`,
			o.ID, branch).Scan(&thread); err != nil {
			return err
		}
		if thread != 0 {
			c = &opsStoreChat{ThreadID: thread, AccountID: o.ID, BranchID: branch}
			return nil
		}
		var blocked, recent, silent bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_blocks WHERE branch_id=$1 AND customer_id=$2),
				EXISTS (SELECT 1 FROM ops_store_chats o WHERE o.branch_id=$1 AND o.created_at > now() - make_interval(days => $3) AND `+opsStoreBegun+`),
				EXISTS (SELECT 1 FROM ops_store_chats o WHERE o.branch_id=$1 AND o.created_at > now() - make_interval(days => $4) AND `+opsStoreBegun+`
					AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE m.thread_id = o.thread_id AND m.`+storeAnswered+`))`,
			branch, o.ID, opsChatPersonDays, opsChatSilentDays).Scan(&blocked, &recent, &silent); err != nil {
			return err
		}
		switch {
		case blocked:
			return errChatBlocked
		case silent:
			return errOpsChatSilent
		case recent:
			return errOpsChatRecent
		}
		if err := opsFirstToday(ctx, tx, rules, key.ID, o.ID); err != nil {
			return err
		}
		// the conversation is there before its first message, so that it is
		// the account's (the store's chat keeps it as a customer's otherwise)
		if err := tx.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id, last_at, brand_id)
			VALUES ($1, $2, now(), (SELECT id FROM brands WHERE branch_id=$2 AND is_main))
			ON CONFLICT (customer_id, branch_id) DO UPDATE SET customer_id=EXCLUDED.customer_id RETURNING id`, o.ID, branch).Scan(&thread); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ops_store_chats (thread_id, account_id, branch_id, key_id) VALUES ($1, $2, $3, $4)
			ON CONFLICT (thread_id) DO UPDATE SET key_id = EXCLUDED.key_id, created_at = now()`,
			thread, o.ID, branch, key.ID); err != nil {
			return err
		}
		c, made = &opsStoreChat{ThreadID: thread, AccountID: o.ID, BranchID: branch}, true
		return nil
	})
	if err != nil {
		return nil, err
	}
	out, err := a.opsStoreSend(ctx, rules, c, in.Body, in.Lang, in.ClientID, in.AI)
	if err != nil {
		if made {
			// nothing went: no conversation of nothing on the store's list
			_, _ = a.DB.Exec(context.WithoutCancel(ctx), `DELETE FROM chat_threads WHERE id=$1 AND msg_count = 0`, c.ThreadID)
		}
		return nil, err
	}
	if made {
		a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "chat.store", Kind: "chat", ObjectID: c.ThreadID, PlazaID: o.PlazaID}, nil)
	}
	return out, nil
}

// opsStoreSend writes the account's words in its conversation with a
// store: at most ChatFirst before someone at the store answers.
func (a *App) opsStoreSend(ctx context.Context, rules OpsRules, c *opsStoreChat, body, lang, clientID string, ai bool) (*OpsStoreChatSent, error) {
	if clientID != "" && !clientIDOK.MatchString(clientID) {
		return nil, OpenFieldError("client_id", "letters, digits, - and _")
	}
	out := &OpsStoreChatSent{ChatID: c.ThreadID}
	if clientID != "" {
		// sent already: as it was, whatever came since (review bea0966 B54b-10)
		err := a.DB.QueryRow(ctx, `SELECT id FROM chat_messages WHERE thread_id=$1 AND sender='customer' AND client_msg_id=$2 ORDER BY id LIMIT 1`,
			c.ThreadID, clientID).Scan(&out.MessageID)
		if err == nil {
			return out, nil
		}
		if !isNoRows(err) {
			return nil, err
		}
	}
	var mine, answered int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE sender = 'customer'), count(*) FILTER (WHERE `+storeAnswered+`)
		FROM chat_messages WHERE thread_id=$1`, c.ThreadID).Scan(&mine, &answered); err != nil {
		return nil, err
	}
	if answered == 0 && mine >= rules.ChatFirst {
		return nil, errOpsChatWait(rules.ChatFirst)
	}
	ex := map[string]any{"ops": true}
	if ai {
		ex["ai"] = true
	}
	if IsLang(lang) {
		ex["lang"] = lang
	}
	exb, _ := json.Marshal(ex)
	content, _ := json.Marshal(map[string]string{"content": strings.TrimSpace(body)})
	h, err := a.ChatDeliver(ctx, ChatIn{SendID: customerIM(c.AccountID), RecvID: branchIM(c.BranchID), Ex: string(exb), ClientMsgID: clientID,
		ContentType: imText, Content: string(content)})
	if err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT id FROM chat_messages WHERE im_msg_id=$1`, h.ServerMsgID).Scan(&out.MessageID); err != nil {
		return nil, err
	}
	return out, nil
}

// opsStoreHeard tells the keys that reach the account, with chat and an
// address, that someone at the store wrote (ops.chat.message, with store),
// in chatKeep's transaction: which conversation and message, not the words.
func opsStoreHeard(ctx context.Context, tx pgx.Tx, threadID, accountID, msgID int64, kind string) error {
	b, _ := json.Marshal(map[string]any{"chat_id": threadID, "account_id": accountID, "message_id": msgID, "kind": kind, "with": "store"})
	_, err := tx.Exec(ctx, `INSERT INTO ops_callbacks (key_id, type, data)
		SELECT k.id, 'ops.chat.message', $2 FROM ops_keys k
		WHERE EXISTS (SELECT 1 FROM ops_store_chats WHERE thread_id = $3)
			AND k.webhook_url <> '' AND k.webhook_secret IS NOT NULL AND k.revoked_at IS NULL AND k.expires_at > now() AND 'chat' = ANY(k.perms)
			AND (cardinality(k.account_ids) = 0 AND cardinality(k.plaza_ids) = 0 OR $1 = ANY(k.account_ids)
				OR (SELECT plaza_id FROM community_profiles WHERE customer_id = $1) = ANY(k.plaza_ids))`, accountID, b, threadID)
	return err
}

// OpsStoreChatItem is a conversation with a store as a key reads it.
type OpsStoreChatItem struct {
	ID        int64  `json:"id"`
	AccountID int64  `json:"account_id"`
	Account   string `json:"account"`
	Store     struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"store"`
	LastText  string    `json:"last_text"`
	LastBy    string    `json:"last_by"` // store, account
	LastAt    time.Time `json:"last_at"`
	Unread    int       `json:"unread"`
	Answered  bool      `json:"answered"`
	Blocked   bool      `json:"blocked"` // the store blocked the account
	CreatedAt time.Time `json:"created_at"`
}

const opsStoreChatCols = `t.id, o.account_id, coalesce(ac.nickname, ''), b.slug, b.name, t.last_text, t.last_sender, t.last_at,
	t.customer_unread, EXISTS (SELECT 1 FROM chat_messages m WHERE m.thread_id = t.id AND m.` + storeAnswered + `),
	EXISTS (SELECT 1 FROM chat_blocks k WHERE k.branch_id = t.branch_id AND k.customer_id = t.customer_id), o.created_at, t.last_sealed`

const opsStoreChatFrom = ` FROM ops_store_chats o JOIN chat_threads t ON t.id = o.thread_id JOIN customers ac ON ac.id = o.account_id
	JOIN branches b ON b.id = o.branch_id`

func (a *App) scanOpsStoreChat(ctx context.Context, row pgx.Row) (*OpsStoreChatItem, error) {
	x := &OpsStoreChatItem{}
	var sender string
	var sealed []byte
	if err := row.Scan(&x.ID, &x.AccountID, &x.Account, &x.Store.Slug, &x.Store.Name, &x.LastText, &sender, &x.LastAt, &x.Unread,
		&x.Answered, &x.Blocked, &x.CreatedAt, &sealed); err != nil {
		return nil, err
	}
	x.LastBy = map[string]string{"customer": "account", "store": "store"}[sender]
	x.LastText = a.lastWords(ctx, "chat_threads", x.ID, x.LastText, sealed)
	return x, nil
}

// OpsStoreChats are the conversations of the key's accounts with stores,
// someone wrote in, newest first.
func (a *App) OpsStoreChats(ctx context.Context, key *OpsKey, f OpsChatFilter) ([]*OpsStoreChatItem, bool, error) {
	if f.AccountID != 0 {
		if _, err := a.OpsAccountOf(ctx, key, f.AccountID); err != nil {
			return nil, false, err
		}
	}
	where := []string{"t.msg_count > 0"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if f.AccountID != 0 {
		where = append(where, "o.account_id = "+arg(f.AccountID))
	}
	if key != nil && (len(key.AccountIDs) > 0 || len(key.PlazaIDs) > 0) {
		where = append(where, "(o.account_id = ANY("+arg(key.AccountIDs)+") OR (SELECT plaza_id FROM community_profiles WHERE customer_id = o.account_id) = ANY("+
			arg(key.PlazaIDs)+"))")
	}
	if f.Unread {
		where = append(where, "t.customer_unread > 0")
	}
	out := []*OpsStoreChatItem{}
	rows, err := a.DB.Query(ctx, `SELECT `+opsStoreChatCols+opsStoreChatFrom+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY t.last_at DESC, t.id DESC LIMIT 51 OFFSET `+arg(max(f.Offset, 0)), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.scanOpsStoreChat(ctx, rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	return out, more, nil
}

// OpsStoreLine is a message of a conversation with a store as the key reads it.
type OpsStoreLine struct {
	ID       int64     `json:"id"`
	Sender   string    `json:"sender"` // account, store
	Kind     string    `json:"kind"`   // text, image, order, cards, sticker, voice, video, system
	Body     string    `json:"body"`
	AI       bool      `json:"ai,omitempty"`
	At       time.Time `json:"at"`
	Recalled bool      `json:"recalled,omitempty"`
}

// OpsStoreChatView is a conversation with a store and its messages.
type OpsStoreChatView struct {
	Chat     *OpsStoreChatItem `json:"chat"`
	Messages []OpsStoreLine    `json:"messages"`
	CanWrite bool              `json:"can_write"`
}

// OpsStoreChatOf is a conversation of the key's accounts with a store,
// oldest first; reading it reads what the store wrote.
func (a *App) OpsStoreChatOf(ctx context.Context, key *OpsKey, id, before int64) (*OpsStoreChatView, error) {
	c, err := loadOpsStoreChat(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	if _, err := a.OpsAccountOf(ctx, key, c.AccountID); err != nil {
		return nil, errOpsStoreChatNotFound
	}
	x, err := a.scanOpsStoreChat(ctx, a.DB.QueryRow(ctx, `SELECT `+opsStoreChatCols+opsStoreChatFrom+` WHERE o.thread_id = $1`, id))
	if err != nil {
		return nil, err
	}
	if before <= 0 {
		before = 1 << 62
	}
	v := &OpsStoreChatView{Chat: x, Messages: []OpsStoreLine{}}
	rows, err := a.DB.Query(ctx, `SELECT id, sender, kind, body, sealed, sent_at, recalled_at IS NOT NULL, coalesce(ex->>'ai', '') = 'true'
		FROM chat_messages WHERE thread_id=$1 AND id < $2 AND NOT quiet ORDER BY id DESC LIMIT 100`, id, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l OpsStoreLine
		var sealed []byte
		if err := rows.Scan(&l.ID, &l.Sender, &l.Kind, &l.Body, &sealed, &l.At, &l.Recalled, &l.AI); err != nil {
			return nil, err
		}
		l.Sender = map[string]string{"customer": "account", "store": "store"}[l.Sender]
		switch {
		case l.Recalled:
			l.Body = ""
		case l.Kind == "text" || l.Kind == "system":
			l.Body = a.words(ctx, "chat_messages", l.ID, l.Body, sealed)
		default:
			l.Body = "" // a picture, an order, a card: the back office reads them (冷启动 › 私聊)
		}
		v.Messages = append(v.Messages, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(v.Messages)-1; i < j; i, j = i+1, j-1 {
		v.Messages[i], v.Messages[j] = v.Messages[j], v.Messages[i]
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var mine int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_messages WHERE thread_id=$1 AND sender='customer'`, id).Scan(&mine); err != nil {
		return nil, err
	}
	var on bool
	if err := a.DB.QueryRow(ctx, `SELECT chat_enabled AND deleted_at IS NULL FROM branches WHERE id=$1`, c.BranchID).Scan(&on); err != nil {
		return nil, err
	}
	v.CanWrite = on && !x.Blocked && (x.Answered || mine < rules.ChatFirst)
	if x.Unread > 0 {
		if _, err := a.ReadChat(ctx, "customer", c.BranchID, c.AccountID, 0, 0); err != nil {
			return nil, err
		}
		x.Unread = 0
	}
	return v, nil
}

// OpsSendStoreChat writes in a conversation of the key's accounts with a store.
func (a *App) OpsSendStoreChat(ctx context.Context, key *OpsKey, id int64, in OpsChatMsgIn) (*OpsStoreChatSent, error) {
	di := DealIn{Body: in.Body}
	if _, err := a.dealText(ctx, &di); err != nil {
		return nil, err
	}
	c, err := loadOpsStoreChat(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	if _, err := a.OpsAccountOf(ctx, key, c.AccountID); err != nil {
		return nil, errOpsStoreChatNotFound
	}
	_, rules, err := a.opsWriter(ctx, a.DB, key, c.AccountID)
	if err != nil {
		return nil, err
	}
	return a.opsStoreSend(ctx, rules, c, in.Body, in.Lang, in.ClientID, in.AI)
}
