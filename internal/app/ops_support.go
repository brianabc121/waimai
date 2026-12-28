package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 平台客服由程序接着回 (docs/OPS_API_DESIGN.md §9.1, YY49, YY50): a key with
// "support" reads the platform's support conversations and answers as the
// platform (河马客服, with the "官方" badge as ever: only the platform has
// it), for the platform's own support system or a model. What it writes is
// this system's own (auto, as the opening guide's notes): it is no
// administrator taking a conversation over. A model's words carry ai, the
// first of them ai_first (the page says "I am Hippo's AI assistant, say 转人工
// for a person" above it). The person asks for someone (转人工), the script
// hands it over, or an administrator answers: the key reads it only from
// then on, until the back office hands it back or marks it dealt with.
// The key's address hears of each message of a customer or a store
// (support.message): which conversation and message, never the words.

var (
	errSupportThread = Err(http.StatusNotFound, "THREAD_NOT_FOUND", "no such support conversation")
	errSupportHuman  = Err(http.StatusConflict, "SUPPORT_HUMAN", "a person of the platform has this conversation: the key only reads it")
)

// OpsSupportThread is a support conversation as a key reads it.
type OpsSupportThread struct {
	ID       int64     `json:"id"`
	Kind     string    `json:"kind"` // customer or store
	Name     string    `json:"name"`
	LastText string    `json:"last_text"`
	LastBy   string    `json:"last_by"` // customer, store, platform
	LastAt   time.Time `json:"last_at"`
	Unread   int       `json:"unread"`
	Resolved bool      `json:"resolved"`
	// Human: a person of the platform has it (asked, script, admin)
	Human    bool   `json:"human"`
	HumanWhy string `json:"human_why,omitempty"`
	party    string
}

const opsSupportCols = `t.id, t.party, CASE WHEN t.customer_id IS NOT NULL THEN 'customer' ELSE 'store' END,
	coalesce(CASE WHEN t.customer_id IS NOT NULL THEN nullif(c.nickname, '') ELSE b.name END, ''),
	t.last_text, t.last_sender, t.last_at, t.platform_unread, t.resolved_at IS NOT NULL, t.api_human_at IS NOT NULL, t.api_human_why, t.last_sealed`

const opsSupportFrom = ` FROM support_threads t LEFT JOIN customers c ON c.id = t.customer_id LEFT JOIN branches b ON b.id = t.branch_id`

func (a *App) scanOpsSupport(ctx context.Context, row pgx.Row) (*OpsSupportThread, error) {
	x := &OpsSupportThread{}
	var sealed []byte
	if err := row.Scan(&x.ID, &x.party, &x.Kind, &x.Name, &x.LastText, &x.LastBy, &x.LastAt, &x.Unread, &x.Resolved, &x.Human, &x.HumanWhy,
		&sealed); err != nil {
		return nil, err
	}
	x.LastText = a.lastWords(ctx, "support_threads", x.ID, x.LastText, sealed)
	return x, nil
}

// OpsSupportFilter is what a page of support conversations asks for.
type OpsSupportFilter struct {
	// Status: open (not dealt with, the default), resolved, all
	Status string
	Unread bool
	Human  string // '', yes, no
	Offset int
}

// OpsSupportThreads are the platform's support conversations, newest first.
func (a *App) OpsSupportThreads(ctx context.Context, f OpsSupportFilter) ([]*OpsSupportThread, bool, error) {
	where := []string{"t.msg_count > 0"}
	switch f.Status {
	case "", "open":
		where = append(where, "t.resolved_at IS NULL")
	case "resolved":
		where = append(where, "t.resolved_at IS NOT NULL")
	case "all":
	default:
		return nil, false, OpenFieldError("status", "open, resolved or all")
	}
	if f.Unread {
		where = append(where, "t.platform_unread > 0")
	}
	switch f.Human {
	case "yes":
		where = append(where, "t.api_human_at IS NOT NULL")
	case "no":
		where = append(where, "t.api_human_at IS NULL")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+opsSupportCols+opsSupportFrom+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY t.last_at DESC, t.id DESC LIMIT 51 OFFSET $1`, max(f.Offset, 0))
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []*OpsSupportThread{}
	for rows.Next() {
		x, err := a.scanOpsSupport(ctx, rows)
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

// OpsSupportLine is a message of a support conversation as the key reads it.
type OpsSupportLine struct {
	ID       int64     `json:"id"`
	Sender   string    `json:"sender"` // customer, store, platform
	Kind     string    `json:"kind"`
	Body     string    `json:"body"`
	AI       bool      `json:"ai,omitempty"`
	ByAPI    bool      `json:"by_api,omitempty"` // written through this API
	At       time.Time `json:"at"`
	Recalled bool      `json:"recalled,omitempty"`
}

// OpsSupportView is a support conversation and its messages.
type OpsSupportView struct {
	Thread   *OpsSupportThread `json:"thread"`
	Messages []OpsSupportLine  `json:"messages"`
	CanWrite bool              `json:"can_write"`
}

// OpsSupportOf is one support conversation, oldest first; reading it reads
// what came, while the script has it.
func (a *App) OpsSupportOf(ctx context.Context, id, before int64) (*OpsSupportView, error) {
	x, err := a.scanOpsSupport(ctx, a.DB.QueryRow(ctx, `SELECT `+opsSupportCols+opsSupportFrom+` WHERE t.id = $1`, id))
	if isNoRows(err) {
		return nil, errSupportThread
	}
	if err != nil {
		return nil, err
	}
	if before <= 0 {
		before = 1 << 62
	}
	v := &OpsSupportView{Thread: x, Messages: []OpsSupportLine{}, CanWrite: !x.Human}
	rows, err := a.DB.Query(ctx, `SELECT id, sender, kind, body, sealed, sent_at, recalled_at IS NOT NULL, coalesce(ex->>'ai', '') = 'true',
			coalesce(ex->>'api', '') = 'true'
		FROM support_messages WHERE thread_id=$1 AND id < $2 AND NOT quiet ORDER BY id DESC LIMIT 100`, id, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l OpsSupportLine
		var sealed []byte
		if err := rows.Scan(&l.ID, &l.Sender, &l.Kind, &l.Body, &sealed, &l.At, &l.Recalled, &l.AI, &l.ByAPI); err != nil {
			return nil, err
		}
		switch {
		case l.Recalled:
			l.Body = ""
		case l.Kind == "text":
			l.Body = a.words(ctx, "support_messages", l.ID, l.Body, sealed)
		default:
			l.Body = "" // a picture, an order, a card: the back office reads them
		}
		v.Messages = append(v.Messages, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(v.Messages)-1; i < j; i, j = i+1, j-1 {
		v.Messages[i], v.Messages[j] = v.Messages[j], v.Messages[i]
	}
	if !x.Human && x.Unread > 0 {
		if _, err := a.ReadSupport(ctx, x.party, true, 0, 0); err != nil {
			return nil, err
		}
		x.Unread = 0
	}
	return v, nil
}

// OpsSupportIn is the key's answer as the platform.
type OpsSupportIn struct {
	Body     string `json:"body"`
	Lang     string `json:"lang"`
	ClientID string `json:"client_id"`
	AI       bool   `json:"ai"`
}

// OpsSupportSent is the answer written.
type OpsSupportSent struct {
	ThreadID  int64 `json:"thread_id"`
	MessageID int64 `json:"message_id"`
}

// OpsSupportSend answers a support conversation as the platform.
func (a *App) OpsSupportSend(ctx context.Context, key *OpsKey, id int64, in OpsSupportIn) (*OpsSupportSent, error) {
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, OpenFieldError("body", "what to say")
	}
	if n := len([]rune(body)); n > 2000 {
		return nil, OpenFieldError("body", "at most 2,000 characters")
	}
	if in.ClientID != "" && !clientIDOK.MatchString(in.ClientID) {
		return nil, OpenFieldError("client_id", "letters, digits, - and _")
	}
	var party string
	var human, aiBefore bool
	err := a.DB.QueryRow(ctx, `SELECT party, api_human_at IS NOT NULL,
			EXISTS (SELECT 1 FROM support_messages m WHERE m.thread_id = t.id AND m.sender = 'platform' AND m.ex->>'ai' = 'true')
		FROM support_threads t WHERE id=$1`, id).Scan(&party, &human, &aiBefore)
	if isNoRows(err) {
		return nil, errSupportThread
	}
	if err != nil {
		return nil, err
	}
	if human {
		return nil, errSupportHuman
	}
	ex := map[string]any{"auto": true, "api": true}
	if in.AI {
		ex["ai"] = true
		if !aiBefore {
			ex["ai_first"] = true
		}
	}
	if IsLang(in.Lang) {
		ex["lang"] = in.Lang
	}
	exb, _ := json.Marshal(ex)
	content, _ := json.Marshal(map[string]string{"content": body})
	h, err := a.ChatDeliver(ctx, ChatIn{SendID: platformIM, RecvID: party, Ex: string(exb), ClientMsgID: in.ClientID, ContentType: imText,
		Content: string(content)})
	if err != nil {
		return nil, err
	}
	out := &OpsSupportSent{ThreadID: id}
	if err := a.DB.QueryRow(ctx, `SELECT id FROM support_messages WHERE im_msg_id=$1`, h.ServerMsgID).Scan(&out.MessageID); err != nil {
		return nil, err
	}
	return out, nil
}

// OpsSupportHandoff gives a support conversation to the platform's people.
func (a *App) OpsSupportHandoff(ctx context.Context, key *OpsKey, id int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE support_threads SET api_human_at = coalesce(api_human_at, now()),
		api_human_why = CASE WHEN api_human_at IS NULL THEN 'script' ELSE api_human_why END WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errSupportThread
	}
	if err := notify(ctx, a.DB, Event{Platform: true}); err != nil {
		return err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, Action: "support.handoff", Kind: "support", ObjectID: id}, nil)
	return nil
}

// AdminSupportHandback gives a support conversation back to the script.
func (a *App) AdminSupportHandback(ctx context.Context, actor AdminActor, id int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE support_threads SET api_human_at = NULL, api_human_why = '' WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errSupportThread
	}
	a.opsDone(ctx, opsAct{AdminID: actor.ID, Action: "support.handback", Kind: "support", ObjectID: id}, nil)
	return nil
}

// supportAPIHeard is supportKeep's part for the API, in its transaction: a
// customer's or a store's message is told to the keys with "support" while
// the script has the conversation; one that asks for someone gives it to
// the platform's people; an administrator answering takes it.
func supportAPIHeard(ctx context.Context, tx pgx.Tx, m *supportMsg, threadID, msgID int64) error {
	if m.sender == "platform" {
		if m.auto {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE support_threads SET api_human_at = now(), api_human_why = 'admin' WHERE id=$1 AND api_human_at IS NULL`, threadID)
		return err
	}
	if m.msgKind == "text" && opsAskedHuman(m.body) {
		if _, err := tx.Exec(ctx, `UPDATE support_threads SET api_human_at = now(), api_human_why = 'asked' WHERE id=$1 AND api_human_at IS NULL`,
			threadID); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(map[string]any{"thread_id": threadID, "message_id": msgID, "kind": m.msgKind, "from": m.kind})
	_, err := tx.Exec(ctx, `INSERT INTO ops_callbacks (key_id, type, data)
		SELECT k.id, 'support.message', $2 FROM ops_keys k
		WHERE (SELECT api_human_at IS NULL FROM support_threads WHERE id = $1)
			AND k.webhook_url <> '' AND k.webhook_secret IS NOT NULL AND k.revoked_at IS NULL AND k.paused_at IS NULL AND k.expires_at > now()
			AND 'support' = ANY(k.perms)`, threadID, b)
	return err
}

// opsSupportOn: some working key may answer support conversations.
const opsSupportOn = `EXISTS (SELECT 1 FROM ops_keys k WHERE 'support' = ANY(k.perms) AND k.revoked_at IS NULL AND k.expires_at > now())`

// supportResolvedBack: a conversation marked dealt with goes back to the
// script; its next question is the script's again.
const supportResolvedBack = `, api_human_at = CASE WHEN $2 THEN NULL ELSE api_human_at END,
	api_human_why = CASE WHEN $2 THEN '' ELSE api_human_why END`
