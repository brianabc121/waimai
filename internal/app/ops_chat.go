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

// 运营号私聊 (docs/OPS_API_DESIGN.md §9.2, YY51–YY60): a person and an
// account of the platform talk in private. It is the sixth kind of the
// conversations of deals.go ("ops"): the person its customer side, the
// account its seller side, one for a pair, kept beside it in ops_chats
// (who began it, by which key, whether a person of the platform took it
// over). The person begins one from the account's page whenever they like;
// a key begins one with its first message, and then:
//
//   - the account writes at most ChatFirst messages before the person
//     answers, words only (no link, no card, as every conversation of a
//     deal);
//   - not to one who said no to the platform's accounts (YY18), nor one the
//     community is closed to, nor one who blocked it or was blocked, nor
//     one who reported an account's message as harassment in 90 days;
//   - one person is written to first by the platform's accounts once in 7
//     days, whichever account, and not for 30 days after they did not
//     answer one;
//   - so many people first a day: an account's, a key's, the platform's;
//   - the person asks for someone ("转人工") or the script hands it over: the
//     key reads it only, the back office answers as the account (冷启动 › 私聊).
//
// The key's address hears of each message the person writes
// (ops.chat.message): which conversation and message, never the words,
// which stay sealed with the conversation (chat_seal.go); the script reads
// them with GET /ops/v1/chats/{id}/messages.

var (
	errOpsChatNotFound = Err(http.StatusNotFound, "CHAT_NOT_FOUND", "no such conversation of the key's accounts")
	errOpsChatRecent   = Err(http.StatusConflict, "OPS_CHAT_RECENT", "an account of the platform wrote to them first in the last 7 days")
	errOpsChatSilent   = Err(http.StatusConflict, "OPS_CHAT_UNANSWERED", "they did not answer an account of the platform in the last 30 days")
	errOpsChatHuman    = Err(http.StatusConflict, "OPS_CHAT_HUMAN", "a person of the platform took this conversation over: the key only reads it")
	errOpsChatNo       = Err(http.StatusForbidden, "OPS_CHAT_NO", "they may not be written to first by the platform's accounts")
	errOpsChatPerson   = Err(http.StatusNotFound, "PERSON_NOT_FOUND", "no such person")
)

func errOpsChatWait(n int) *Error {
	return ErrD(http.StatusTooManyRequests, "OPS_CHAT_WAIT", fmt.Sprintf("wait for their answer: an account writes at most %d before", n),
		map[string]any{"limit": n})
}

const (
	// opsChatPersonDays: a person is written to first once in so many days (YY52)
	opsChatPersonDays = 7
	// opsChatHarassDays: after a report of harassment nobody of the platform writes first (YY53)
	opsChatHarassDays = 90
	// opsChatSilentDays: one who did not answer is not written to first again for so long (YY52)
	opsChatSilentDays = 30
	// opsChatKeepDays a conversation is kept after its last message (YY60)
	opsChatKeepDays = 180
)

// opsHumanWords are what a person writes to ask for someone (YY50); the
// pages' "转人工" button says it in the reader's language (oc.human in
// web/src/opsChat.ts and its locales), each of those is here too.
var opsHumanWords = []string{"转人工", "轉人工", "人工客服", "人工服务", "找人工", "真人客服", "human agent", "real person", "talk to a human",
	"talk to a person", "担当者と話す", "hablar con una persona", "parler à une personne", "связаться с человеком", "gặp nhân viên",
	"คุยกับเจ้าหน้าที่", "និយាយជាមួយបុគ្គលិក", "ဝန်ထမ်းနှင့် စကားပြောရန်", "التحدث إلى موظف"}

func opsAskedHuman(body string) bool {
	b := strings.ToLower(strings.TrimSpace(body))
	for _, w := range opsHumanWords {
		if strings.Contains(b, w) {
			return true
		}
	}
	return false
}

// opsChat is what is kept beside a conversation with an account.
type opsChat struct {
	ThreadID, AccountID, PersonID int64
	FirstBy                       string
	KeyID                         int64
	HumanAt                       *time.Time
	HumanWhy                      string
}

func loadOpsChat(ctx context.Context, q Querier, threadID int64, lock bool) (*opsChat, *dealThread, error) {
	t, err := loadDealThread(ctx, q, threadID, lock)
	if err == errDealNotFound {
		return nil, nil, errOpsChatNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if t.Kind != "ops" {
		return nil, nil, errOpsChatNotFound
	}
	c := &opsChat{ThreadID: threadID}
	err = q.QueryRow(ctx, `SELECT account_id, person_id, first_by, coalesce(key_id, 0), human_at, human_why FROM ops_chats WHERE thread_id=$1`, threadID).
		Scan(&c.AccountID, &c.PersonID, &c.FirstBy, &c.KeyID, &c.HumanAt, &c.HumanWhy)
	if isNoRows(err) {
		return nil, nil, errOpsChatNotFound
	}
	return c, t, err
}

// opsChatWritable: a person writes to an account while it is there (a
// closed account's conversations are only read).
func opsChatWritable(ctx context.Context, tx pgx.Tx, t *dealThread) error {
	var closed bool
	if err := tx.QueryRow(ctx, `SELECT closed_at IS NOT NULL FROM customers WHERE id=$1`, t.SellerID).Scan(&closed); err != nil {
		return err
	}
	if closed {
		return errDealClosed
	}
	return nil
}

// opsChatCounts: how many messages the person and the account wrote.
func opsChatCounts(ctx context.Context, q Querier, threadID int64) (person, account int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE sender = 'customer'), count(*) FILTER (WHERE sender = 'other')
		FROM deal_messages WHERE thread_id=$1`, threadID).Scan(&person, &account)
	return
}

// mayOpsFirst says whether an account may write first to a person now
// (YY52, YY53, YY56), in the caller's transaction.
func mayOpsFirst(ctx context.Context, tx pgx.Tx, rules OpsRules, keyID, accountID, person int64) error {
	// one account at a time asks about a person: two at once both read that
	// nobody had written (review bea0966 B54b-4)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('opsperson:' || $1::bigint::text))`, person); err != nil {
		return err
	}
	var ok, off, blocked, harassed, recent, silent bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(p.ops_ok, true), p.off_at IS NOT NULL,
			EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1)),
			EXISTS (SELECT 1 FROM content_reports r JOIN deal_messages m ON r.target_kind = 'deal' AND m.id = r.target_id
				JOIN ops_chats o ON o.thread_id = m.thread_id
				WHERE r.customer_id = $1 AND r.reason IN ('harass', 'sexual') AND r.created_at > now() - make_interval(days => $3)),
			EXISTS (SELECT 1 FROM ops_chats WHERE person_id = $1 AND first_by = 'ops' AND created_at > now() - make_interval(days => $4)),
			EXISTS (SELECT 1 FROM ops_chats o WHERE o.person_id = $1 AND o.first_by = 'ops' AND o.created_at > now() - make_interval(days => $5)
				AND NOT EXISTS (SELECT 1 FROM deal_messages m WHERE m.thread_id = o.thread_id AND m.sender = 'customer'))
		FROM community_profiles p WHERE p.customer_id = $1`, person, accountID, opsChatHarassDays, opsChatPersonDays, opsChatSilentDays).
		Scan(&ok, &off, &blocked, &harassed, &recent, &silent); err != nil {
		if isNoRows(err) {
			return errOpsChatPerson
		}
		return err
	}
	switch {
	case blocked:
		return errOpsChatPerson // as a private chat: why is not said
	case !ok:
		return errOpsTurnedOff
	case off || harassed:
		return errOpsChatNo
	case silent:
		return errOpsChatSilent
	case recent:
		return errOpsChatRecent
	}
	// people and stores (ops_store_chat.go) together
	return opsFirstToday(ctx, tx, rules, keyID, accountID)
}

// OpsChatIn is a key's message as an account: As and Handle begin a
// conversation (or go on with the one the two have).
type OpsChatIn struct {
	As       int64  `json:"as"`
	Handle   string `json:"handle"`
	Body     string `json:"body"`
	Lang     string `json:"lang"`
	ClientID string `json:"client_id"`
	// AI: a model wrote it (YY50, YY55): the person reads "AI 回复" under it
	AI bool `json:"ai"`
}

// OpsChatSent is a key's message written.
type OpsChatSent struct {
	ChatID    int64    `json:"chat_id"`
	MessageID int64    `json:"message_id"`
	Tips      []string `json:"tips"`
}

// OpsStartChat writes to a person as an account, beginning the
// conversation of the two when there is none (YY52).
func (a *App) OpsStartChat(ctx context.Context, key *OpsKey, in OpsChatIn) (*OpsChatSent, error) {
	in.Handle = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.Handle), "@"))
	if in.Handle == "" {
		return nil, OpenFieldError("handle", "the person's handle, as on their page")
	}
	di := DealIn{Body: in.Body, Lang: in.Lang, ClientID: in.ClientID}
	tags, err := a.dealText(ctx, &di)
	if err != nil {
		return nil, err
	}
	o, rules, err := a.opsWriter(ctx, a.DB, key, in.As)
	if err != nil {
		return nil, err
	}
	cr, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &OpsChatSent{Tips: []string{}}
	started := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var person int64
		var isOps bool
		err := tx.QueryRow(ctx, `SELECT c.id, c.ops_at IS NOT NULL FROM community_profiles p JOIN customers c ON c.id = p.customer_id
			WHERE p.handle=$1 AND c.closed_at IS NULL`, in.Handle).Scan(&person, &isOps)
		if isNoRows(err) {
			return errOpsChatPerson
		}
		if err != nil {
			return err
		}
		if isOps || person == o.ID {
			return OpenFieldError("handle", "an account of the platform writes to people, not to another account")
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('opschat:' || $1::bigint::text || ':' || $2::bigint::text))`, o.ID, person); err != nil {
			return err
		}
		var threadID int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT thread_id FROM ops_chats WHERE account_id=$1 AND person_id=$2), 0)`, o.ID, person).
			Scan(&threadID); err != nil {
			return err
		}
		if threadID == 0 {
			if err := mayOpsFirst(ctx, tx, rules, key.ID, o.ID, person); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, customer_id, seller_id, delete_at)
				VALUES ('ops', $1, $2, now() + make_interval(days => $3)) RETURNING id`, person, o.ID, opsChatKeepDays).Scan(&threadID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ops_chats (thread_id, account_id, person_id, first_by, key_id) VALUES ($1, $2, $3, 'ops', $4)`,
				threadID, o.ID, person, key.ID); err != nil {
				return err
			}
			started = true
		}
		c, t, err := loadOpsChat(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		out.ChatID = threadID
		return a.opsChatSend(ctx, tx, cr, rules, key.ID, c, t, di, tags, in.AI, false, out)
	})
	if err != nil {
		return nil, err
	}
	if started {
		a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "chat.start", Kind: "chat", ObjectID: out.ChatID, PlazaID: o.PlazaID}, nil)
	}
	return out, nil
}

// opsChatSend writes the account's message, for the key (0: the back
// office): not while a person of the platform has the conversation (but for
// them, admin), at most ChatFirst before the person answers.
func (a *App) opsChatSend(ctx context.Context, tx pgx.Tx, cr ChannelRules, rules OpsRules, keyID int64, c *opsChat, t *dealThread, in DealIn, tags []string,
	ai, admin bool, out *OpsChatSent) error {
	// one that went out already is answered as it was, whatever came since
	// (review bea0966 B54b-10): as sendDealIn and ChatDeliver do
	if in.ClientID != "" {
		err := tx.QueryRow(ctx, `SELECT id FROM deal_messages WHERE thread_id=$1 AND sender='other' AND client_id=$2`, t.ID, in.ClientID).Scan(&out.MessageID)
		if !isNoRows(err) {
			return err
		}
	}
	if c.HumanAt != nil && !admin {
		return errOpsChatHuman
	}
	if c.FirstBy == "ops" && !admin {
		// they said no to the accounts after it wrote first (YY18): it
		// answers only who came to it
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT ops_ok FROM community_profiles WHERE customer_id=$1), true)`, c.PersonID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errOpsTurnedOff
		}
	}
	person, account, err := opsChatCounts(ctx, tx, t.ID)
	if err != nil {
		return err
	}
	if c.FirstBy == "person" && person == 0 && account == 0 && !admin {
		// they opened the conversation and wrote nothing: it is the account
		// that writes first, with all that asks for (review bea0966 B54b-9)
		if err := mayOpsFirst(ctx, tx, rules, keyID, c.AccountID, c.PersonID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_chats SET first_by='ops', key_id=$2, created_at=now() WHERE thread_id=$1`, c.ThreadID, keyID); err != nil {
			return err
		}
		c.FirstBy, c.KeyID = "ops", keyID
	}
	if person == 0 && account >= rules.ChatFirst {
		return errOpsChatWait(rules.ChatFirst)
	}
	data := map[string]any{}
	if ai {
		data["ai"] = true
		// the first a model writes says so first, to the person (YY50):
		// "I am Hippo's AI assistant, say 转人工 for a person"
		var before bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deal_messages WHERE thread_id=$1 AND sender='other' AND data->>'ai' = 'true')`, t.ID).
			Scan(&before); err != nil {
			return err
		}
		if !before {
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", ForSide: "customer", Data: map[string]any{"event": "ops_ai"}}); err != nil {
				return err
			}
		}
	}
	sent := &SentDeal{Tips: []string{}}
	m := dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply, Data: data}
	if err := a.sendDealIn(ctx, tx, cr, DealParty{CustomerID: c.AccountID}, t, m, tags, sent); err != nil {
		return err
	}
	out.MessageID, out.Tips = sent.ID, sent.Tips
	return nil
}

// opsChatTell tells the keys that reach the account, with chat and an
// address, that the person wrote (ops.chat.message): while the script has
// the conversation.
func opsChatTell(ctx context.Context, q Querier, c *opsChat, messageID int64, kind string) error {
	if c.HumanAt != nil {
		return nil
	}
	b, _ := json.Marshal(map[string]any{"chat_id": c.ThreadID, "account_id": c.AccountID, "message_id": messageID, "kind": kind})
	_, err := q.Exec(ctx, `INSERT INTO ops_callbacks (key_id, type, data)
		SELECT k.id, 'ops.chat.message', $2 FROM ops_keys k
		WHERE k.webhook_url <> '' AND k.webhook_secret IS NOT NULL AND k.revoked_at IS NULL AND k.expires_at > now() AND 'chat' = ANY(k.perms)
			AND (cardinality(k.account_ids) = 0 AND cardinality(k.plaza_ids) = 0 OR $1 = ANY(k.account_ids)
				OR (SELECT plaza_id FROM community_profiles WHERE customer_id = $1) = ANY(k.plaza_ids))`, c.AccountID, b)
	return err
}

// opsHandOver gives the conversation to a person of the platform: the
// person reads that someone will answer (a note for them alone).
func (a *App) opsHandOver(ctx context.Context, tx pgx.Tx, c *opsChat, t *dealThread, why string) error {
	if c.HumanAt != nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE ops_chats SET human_at = now(), human_why = $2 WHERE thread_id = $1`, c.ThreadID, why); err != nil {
		return err
	}
	now := time.Now()
	c.HumanAt, c.HumanWhy = &now, why
	_, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", ForSide: "customer", Data: map[string]any{"event": "ops_human"}})
	return err
}

// ---- the key's side ----

// OpsChatItem is a conversation as a key (or the back office) reads it.
type OpsChatItem struct {
	ID        int64  `json:"id"`
	AccountID int64  `json:"account_id"`
	Account   string `json:"account"`
	Person    struct {
		Handle string `json:"handle"`
		Name   string `json:"name"`
	} `json:"person"`
	// FirstBy: ops (the account wrote first) or person
	FirstBy string `json:"first_by"`
	// Human: a person of the platform has it (asked: the person asked;
	// script: handed over; admin: taken from the back office)
	Human     bool       `json:"human"`
	HumanWhy  string     `json:"human_why,omitempty"`
	LastText  string     `json:"last_text"`
	LastBy    string     `json:"last_by"` // person, account, ""
	LastAt    time.Time  `json:"last_at"`
	Unread    int        `json:"unread"`
	Answered  bool       `json:"answered"` // the person wrote
	Blocked   bool       `json:"blocked"`  // either way
	CreatedAt time.Time  `json:"created_at"`
	HumanAt   *time.Time `json:"human_at,omitempty"`
	sealed    []byte
}

// OpsChatFilter is what a page of conversations asks for.
type OpsChatFilter struct {
	AccountID int64
	Unread    bool
	Human     string // '', yes, no
	Offset    int
	// Before: the last one read, its last_at and its id. A page by it misses
	// none when one before it was read or answered meanwhile (review bea0966 F29-9).
	Before   time.Time
	BeforeID int64
}

const opsChatCols = `t.id, o.account_id, coalesce(ac.nickname, ''), coalesce(pp.handle, ''), coalesce(pc.nickname, ''), o.first_by,
	o.human_at, o.human_why, t.last_text, t.last_sender, t.last_at, t.other_unread,
	EXISTS (SELECT 1 FROM deal_messages m WHERE m.thread_id = t.id AND m.sender = 'customer'),
	EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = o.person_id AND k.blocked_id = o.account_id)
		OR (k.customer_id = o.account_id AND k.blocked_id = o.person_id)),
	o.created_at, t.last_sealed`

const opsChatFrom = ` FROM ops_chats o JOIN deal_threads t ON t.id = o.thread_id
	JOIN customers ac ON ac.id = o.account_id JOIN customers pc ON pc.id = o.person_id
	LEFT JOIN community_profiles pp ON pp.customer_id = o.person_id`

func (a *App) scanOpsChat(ctx context.Context, row pgx.Row) (*OpsChatItem, error) {
	x := &OpsChatItem{}
	var sender string
	if err := row.Scan(&x.ID, &x.AccountID, &x.Account, &x.Person.Handle, &x.Person.Name, &x.FirstBy, &x.HumanAt, &x.HumanWhy, &x.LastText, &sender,
		&x.LastAt, &x.Unread, &x.Answered, &x.Blocked, &x.CreatedAt, &x.sealed); err != nil {
		return nil, err
	}
	x.Human = x.HumanAt != nil
	x.LastBy = map[string]string{"customer": "person", "other": "account"}[sender]
	x.LastText = a.lastWords(ctx, "deal_threads", x.ID, x.LastText, x.sealed)
	return x, nil
}

// opsChatList reads conversations, newest first, someone wrote in; reach
// narrows them to a key's accounts.
func (a *App) opsChatList(ctx context.Context, key *OpsKey, f OpsChatFilter) ([]*OpsChatItem, bool, error) {
	where := []string{"t.last_sender <> ''"}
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
		where = append(where, "t.other_unread > 0")
	}
	switch f.Human {
	case "yes":
		where = append(where, "o.human_at IS NOT NULL")
	case "no":
		where = append(where, "o.human_at IS NULL")
	}
	if !f.Before.IsZero() {
		where = append(where, "(t.last_at, t.id) < ("+arg(f.Before)+", "+arg(f.BeforeID)+")")
	}
	out := []*OpsChatItem{}
	rows, err := a.DB.Query(ctx, `SELECT `+opsChatCols+opsChatFrom+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY t.last_at DESC, t.id DESC LIMIT 51 OFFSET `+arg(max(f.Offset, 0)), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.scanOpsChat(ctx, rows)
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

// OpsChats are the conversations of the key's accounts (YY57, YY58).
func (a *App) OpsChats(ctx context.Context, key *OpsKey, f OpsChatFilter) ([]*OpsChatItem, bool, error) {
	if f.AccountID != 0 {
		if _, err := a.OpsAccountOf(ctx, key, f.AccountID); err != nil {
			return nil, false, err
		}
	}
	return a.opsChatList(ctx, key, f)
}

// OpsChatView is a conversation with its messages, as the account reads it.
type OpsChatView struct {
	Chat     *OpsChatItem  `json:"chat"`
	Messages []DealMessage `json:"messages"`
	// CanWrite: the key may write now (not handed over, the person answered
	// or the account wrote fewer than ChatFirst, open, blocked neither way)
	CanWrite bool `json:"can_write"`
}

// opsChatOf is one conversation for a key (nil: the back office), its
// messages as the account reads them.
func (a *App) opsChatOf(ctx context.Context, key *OpsKey, id, before int64, read bool) (*OpsChatView, error) {
	c, t, err := loadOpsChat(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if key != nil {
		if _, err := a.OpsAccountOf(ctx, key, c.AccountID); err != nil {
			return nil, errOpsChatNotFound
		}
	}
	x, err := a.scanOpsChat(ctx, a.DB.QueryRow(ctx, `SELECT `+opsChatCols+opsChatFrom+` WHERE o.thread_id = $1`, id))
	if err != nil {
		return nil, err
	}
	msgs, err := a.dealMessages(ctx, a.DB, id, "other", before)
	if err != nil {
		return nil, err
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, account, err := opsChatCounts(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	v := &OpsChatView{Chat: x, Messages: msgs}
	v.CanWrite = t.open() && !x.Blocked && (key == nil || !x.Human) && (x.Answered || account < rules.ChatFirst)
	// the key does not read for the back office what a person of the platform has
	if read && x.Unread > 0 && (key == nil || !x.Human) {
		if _, err := a.ReadDeal(ctx, DealParty{CustomerID: c.AccountID}, id, 0); err != nil {
			return nil, err
		}
		x.Unread = 0
	}
	return v, nil
}

// OpsChatOf is a conversation of the key's accounts; reading it reads what
// the person wrote, while the script has it.
func (a *App) OpsChatOf(ctx context.Context, key *OpsKey, id, before int64) (*OpsChatView, error) {
	return a.opsChatOf(ctx, key, id, before, true)
}

// OpsChatMsgIn is a key's message in a conversation it has.
type OpsChatMsgIn struct {
	Body     string `json:"body"`
	Lang     string `json:"lang"`
	ClientID string `json:"client_id"`
	Reply    int64  `json:"reply"`
	AI       bool   `json:"ai"`
}

// OpsSendChat writes in a conversation of the key's accounts.
func (a *App) OpsSendChat(ctx context.Context, key *OpsKey, id int64, in OpsChatMsgIn) (*OpsChatSent, error) {
	di := DealIn{Body: in.Body, Lang: in.Lang, ClientID: in.ClientID, Reply: in.Reply}
	tags, err := a.dealText(ctx, &di)
	if err != nil {
		return nil, err
	}
	c, _, err := loadOpsChat(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if _, err := a.OpsAccountOf(ctx, key, c.AccountID); err != nil {
		return nil, errOpsChatNotFound
	}
	_, rules, err := a.opsWriter(ctx, a.DB, key, c.AccountID)
	if err != nil {
		return nil, err
	}
	cr, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &OpsChatSent{ChatID: id, Tips: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		c, t, err := loadOpsChat(ctx, tx, id, true)
		if err != nil {
			return err
		}
		return a.opsChatSend(ctx, tx, cr, rules, key.ID, c, t, di, tags, in.AI, false, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OpsChatHandoff gives a conversation to the back office (YY50): the key
// reads it only from now on.
func (a *App) OpsChatHandoff(ctx context.Context, key *OpsKey, id int64) error {
	c, _, err := loadOpsChat(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	o, err := a.OpsAccountOf(ctx, key, c.AccountID)
	if err != nil {
		return errOpsChatNotFound
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		c, t, err := loadOpsChat(ctx, tx, id, true)
		if err != nil {
			return err
		}
		return a.opsHandOver(ctx, tx, c, t, "script")
	})
	if err != nil {
		return err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "chat.handoff", Kind: "chat", ObjectID: id, PlazaID: o.PlazaID}, nil)
	return nil
}

// ---- the back office (冷启动 › 私聊, YY55) ----

// AdminOpsChats are the conversations of every account.
func (a *App) AdminOpsChats(ctx context.Context, f OpsChatFilter) ([]*OpsChatItem, bool, error) {
	return a.opsChatList(ctx, nil, f)
}

// AdminOpsChat is one conversation; reading one a person of the platform
// has reads what the person wrote.
func (a *App) AdminOpsChat(ctx context.Context, id, before int64) (*OpsChatView, error) {
	c, _, err := loadOpsChat(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	return a.opsChatOf(ctx, nil, id, before, c.HumanAt != nil)
}

// AdminOpsChatSend answers as the account from the back office: the
// conversation is the back office's from then on, until handed back.
func (a *App) AdminOpsChatSend(ctx context.Context, actor AdminActor, id int64, in OpsChatMsgIn) (*OpsChatSent, error) {
	di := DealIn{Body: in.Body, Lang: in.Lang, ClientID: in.ClientID, Reply: in.Reply}
	tags, err := a.dealText(ctx, &di)
	if err != nil {
		return nil, err
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &OpsChatSent{ChatID: id, Tips: []string{}}
	var accountID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		c, t, err := loadOpsChat(ctx, tx, id, true)
		if err != nil {
			return err
		}
		accountID = c.AccountID
		o, err := opsAccountByID(ctx, tx, c.AccountID, false)
		if err != nil {
			return err
		}
		if o.State == "closed" {
			return errDealClosed
		}
		if c.HumanAt == nil {
			if _, err := tx.Exec(ctx, `UPDATE ops_chats SET human_at = now(), human_why = 'admin' WHERE thread_id = $1`, id); err != nil {
				return err
			}
			now := time.Now()
			c.HumanAt, c.HumanWhy = &now, "admin"
		}
		return a.opsChatSend(ctx, tx, cr, rules, 0, c, t, di, tags, false, true, out)
	})
	if err != nil {
		return nil, err
	}
	a.opsDone(ctx, opsAct{AdminID: actor.ID, AccountID: accountID, Action: "chat.admin_send", Kind: "chat", ObjectID: id}, nil)
	return out, nil
}

// AdminOpsChatHandback gives a conversation back to the script.
func (a *App) AdminOpsChatHandback(ctx context.Context, actor AdminActor, id int64) error {
	c, _, err := loadOpsChat(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	if _, err := a.DB.Exec(ctx, `UPDATE ops_chats SET human_at = NULL, human_why = '' WHERE thread_id = $1`, id); err != nil {
		return err
	}
	a.opsDone(ctx, opsAct{AdminID: actor.ID, AccountID: c.AccountID, Action: "chat.handback", Kind: "chat", ObjectID: id}, nil)
	return nil
}

// ---- the person's side ----

// opsChatThread is a conversation with an account that the customer is the person of.
func opsChatThread(ctx context.Context, q Querier, customerID, threadID int64, lock bool) (DealParty, *opsChat, *dealThread, error) {
	p := DealParty{CustomerID: customerID}
	c, t, err := loadOpsChat(ctx, q, threadID, lock)
	if err == errOpsChatNotFound {
		return p, nil, nil, errNotDM
	}
	if err != nil {
		return p, nil, nil, err
	}
	if t.CustomerID != customerID {
		return p, nil, nil, errNotDM
	}
	return p, c, t, nil
}

// MyOpsChatThread checks the conversation is the customer's with an account.
func (a *App) MyOpsChatThread(ctx context.Context, customerID, threadID int64) (int64, error) {
	_, _, t, err := opsChatThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return 0, err
	}
	return t.ID, nil
}

// StartOpsChat opens the customer's conversation with an account, by its
// handle (the account's page "私聊", YY52), or answers the one they have.
// Nothing is written yet: one nobody wrote in goes after a day.
func (a *App) StartOpsChat(ctx context.Context, customerID int64, handle string) (*StartedDM, error) {
	out := &StartedDM{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := communityProfile(ctx, tx, customerID); err != nil {
			return err
		}
		var account int64
		err := tx.QueryRow(ctx, `SELECT c.id FROM community_profiles p JOIN customers c ON c.id = p.customer_id
			WHERE p.handle=$1 AND c.closed_at IS NULL AND c.ops_at IS NOT NULL`, handle).Scan(&account)
		if isNoRows(err) {
			return errPersonNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('opschat:' || $1::bigint::text || ':' || $2::bigint::text))`, account, customerID); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT thread_id FROM ops_chats WHERE account_id=$1 AND person_id=$2`, account, customerID).Scan(&out.ID)
		if err == nil || !isNoRows(err) {
			return err
		}
		var blocked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
			customerID, account).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return errPersonNotFound
		}
		if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, customer_id, seller_id, delete_at)
			VALUES ('ops', $1, $2, now() + interval '1 day') RETURNING id`, customerID, account).Scan(&out.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO ops_chats (thread_id, account_id, person_id, first_by) VALUES ($1, $2, $3, 'person')`, out.ID, account, customerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OpsChatPersonView is a conversation with an account as the person reads it.
type OpsChatPersonView struct {
	*DealView
	Other PostFace `json:"other"`
	// Human: a person of the platform answers now
	Human bool `json:"human"`
}

// PersonOpsChatOf is the customer's conversation with an account.
func (a *App) PersonOpsChatOf(ctx context.Context, customerID, threadID, before int64) (*OpsChatPersonView, error) {
	p, c, t, err := opsChatThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return nil, err
	}
	dv, err := a.dealView(ctx, p, t, before)
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, []int64{c.AccountID})
	if err != nil {
		return nil, err
	}
	var closed bool
	if err := a.DB.QueryRow(ctx, `SELECT closed_at IS NOT NULL FROM customers WHERE id=$1`, c.AccountID).Scan(&closed); err != nil {
		return nil, err
	}
	if closed {
		dv.Open = false
	}
	return &OpsChatPersonView{DealView: dv, Other: faces[c.AccountID], Human: c.HumanAt != nil}, nil
}

// SendOpsChat writes the person's message; one that asks for someone gives
// the conversation to the back office (YY50).
func (a *App) SendOpsChat(ctx context.Context, customerID, threadID int64, in DealIn) (*SentDeal, error) {
	tags, err := a.dealText(ctx, &in)
	if err != nil {
		return nil, err
	}
	return a.personOpsSend(ctx, customerID, threadID, dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply}, tags)
}

// SendOpsChatPhoto sends the person's picture, uploaded first like a post's.
func (a *App) SendOpsChatPhoto(ctx context.Context, customerID, threadID int64, in DealPhotoIn) (*SentDeal, error) {
	if len([]rune(in.ClientID)) > 64 {
		return nil, ErrValidation("client id too long")
	}
	var photo any
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		photos, _, err := listingPhotos(ctx, tx, customerID, []PostPhoto{in.Photo})
		if err == nil {
			photo = photos[0]
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.personOpsSend(ctx, customerID, threadID, dealMsg{Kind: "photo", Data: photo, Client: in.ClientID}, nil)
}

func (a *App) personOpsSend(ctx context.Context, customerID, threadID int64, m dealMsg, tags []string) (*SentDeal, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	side := ""
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, c, t, err := opsChatThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		side = t.sideOf(p)
		if err := a.sendDealIn(ctx, tx, rules, p, t, m, tags, out); err != nil {
			return err
		}
		if out.again {
			return nil // sent again: the key heard of it, and it was handed over then
		}
		if m.Kind == "text" && opsAskedHuman(m.Body) {
			if err := a.opsHandOver(ctx, tx, c, t, "asked"); err != nil {
				return err
			}
		}
		return opsChatTell(ctx, tx, c, out.ID, m.Kind)
	})
	if err != nil {
		return nil, err
	}
	typingDone(side + "d" + idStr(threadID))
	return out, nil
}

// BlockOpsChat blocks the account (the block of a person, the same
// everywhere: 不看这个运营号 too), or lets it again.
func (a *App) BlockOpsChat(ctx context.Context, customerID, threadID int64, on bool) error {
	_, _, t, err := opsChatThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return err
	}
	if !on {
		if _, err := a.DB.Exec(ctx, `DELETE FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2`, customerID, t.SellerID); err != nil {
			return err
		}
		return dealNotify(ctx, a.DB, t)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, customerID, t.SellerID); err != nil {
		return err
	}
	return dealNotify(ctx, a.DB, t)
}

// OpsChatRow is a conversation with an account in the person's list.
type OpsChatRow struct {
	ID         int64     `json:"id"`
	Other      PostFace  `json:"other"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"` // me, them
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Blocked    bool      `json:"blocked"`
	Open       bool      `json:"open"`
	otherID    int64
}

// MyOpsChats are the customer's conversations with accounts someone wrote
// in; or only these.
func (a *App) MyOpsChats(ctx context.Context, customerID int64, only ...int64) ([]*OpsChatRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.seller_id, t.last_text, t.last_sender, t.last_at, t.customer_unread, t.last_sealed,
			EXISTS (SELECT 1 FROM customer_blocks k WHERE k.customer_id = $1 AND k.blocked_id = t.seller_id), c.closed_at IS NULL
		FROM deal_threads t JOIN customers c ON c.id = t.seller_id
		WHERE t.kind = 'ops' AND t.customer_id = $1 AND t.last_sender <> ''`+onlyThese("t.id", 2)+`
		ORDER BY t.last_at DESC LIMIT 200`, customerID, only)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*OpsChatRow, error) {
		d := &OpsChatRow{}
		var sealed []byte
		if err := r.Scan(&d.ID, &d.otherID, &d.LastText, &d.LastSender, &d.LastAt, &d.Unread, &sealed, &d.Blocked, &d.Open); err != nil {
			return nil, err
		}
		d.LastText = a.lastWords(ctx, "deal_threads", d.ID, d.LastText, sealed)
		d.LastSender = map[string]string{"customer": "me", "other": "them"}[d.LastSender]
		return d, nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(list))
	for _, d := range list {
		ids = append(ids, d.otherID)
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		d.Other = faces[d.otherID]
	}
	return list, nil
}

// runOpsChatAlert reminds the person on their devices that an account
// wrote, and its name; never the words. The account's side hears by its
// key's address instead.
func (a *App) runOpsChatAlert(ctx context.Context, t *dealThread, j dealAlertJob) error {
	if j.To != "customer" || t.CustBlocked {
		return nil
	}
	var unread int
	if err := a.DB.QueryRow(ctx, `SELECT customer_unread FROM deal_threads WHERE id=$1`, t.ID).Scan(&unread); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	if unread == 0 {
		return nil
	}
	faces, err := customerFaces(ctx, a.DB, []int64{t.SellerID})
	if err != nil {
		return err
	}
	return a.pushConv(ctx, t.CustomerID, InboxOps, t.ID, PushMessage{TitleKey: "sys.push.ops.wrote", Body: faces[t.SellerID].Name,
		Tag: fmt.Sprintf("deal-%d", t.ID), URL: fmt.Sprintf("/me/ops-chats/%d", t.ID)})
}
