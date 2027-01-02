package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The conversations with Telegram users as the pages of a customer and of a
// store show them (docs/TELEGRAM_DESIGN.md §5.2).

// TelegramPlace is a place someone sent.
type TelegramPlace struct {
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Name    string  `json:"name,omitempty"`
	Address string  `json:"address,omitempty"`
}

// TelegramMessage is a message as its owner reads it.
type TelegramMessage struct {
	ID     int64  `json:"id"`
	Sender string `json:"sender"` // me, them, system
	Kind   string `json:"kind"`   // text, image, voice, video, location, card, other, note
	// Body is what was written: a text, or the words under a picture
	Body string    `json:"body"`
	Lang string    `json:"lang,omitempty"`
	Tr   string    `json:"tr,omitempty"`
	At   time.Time `json:"at"`
	// By: the member of staff who wrote it; Auto: what the bot said by itself
	By    string    `json:"by,omitempty"`
	Auto  string    `json:"auto,omitempty"`
	Reply *MsgQuote `json:"reply,omitempty"`
	// State and Why of what the owner sent (HT16)
	State    string `json:"state,omitempty"`
	Why      string `json:"why,omitempty"`
	Edited   bool   `json:"edited,omitempty"`
	Recalled bool   `json:"recalled,omitempty"`
	ClientID string `json:"client_id,omitempty"`
	// File: wait while a file is fetched or made, gone when it is not (or no
	// longer) there, FileWhy why
	File    string `json:"file,omitempty"`
	FileWhy string `json:"file_why,omitempty"`
	Src     string `json:"src,omitempty"`
	Small   string `json:"small,omitempty"`
	Sec     int    `json:"sec,omitempty"`
	W       int    `json:"w,omitempty"`
	H       int    `json:"h,omitempty"`
	Round   bool   `json:"round,omitempty"`
	Sticker bool   `json:"sticker,omitempty"`
	// Type: of kind other (file, audio, contact, poll), card (store), note
	Type  string         `json:"type,omitempty"`
	Place *TelegramPlace `json:"place,omitempty"`
}

const telePage = 60

// teleMessages reads a page of a conversation, oldest first: what is before
// an id, or only that one message.
func (a *App) teleMessages(ctx context.Context, o TelegramOwner, chatID, before, only int64) ([]TelegramMessage, error) {
	return a.teleMessagesBy(ctx, `m.chat_id=$1 AND ($2=0 OR m.id < $2) AND ($3=0 OR m.id=$3)`, o.store(), "", chatID, before, only)
}

func (a *App) teleMessagesBy(ctx context.Context, where string, staff bool, lang string, args ...any) ([]TelegramMessage, error) {
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.sender, m.kind, m.sealed, m.data, m.data_sealed, m.lang, m.tr, m.sent_at, coalesce(u.display_name, ''), m.state, m.why,
			m.edited_at IS NOT NULL, m.recalled_at IS NOT NULL, coalesce(m.client_id, ''), m.file_state, `+msgQuoteCol("telegram_messages")+`,
			f.token IS NOT NULL, coalesce(f.small IS NOT NULL OR f.small_object IS NOT NULL, false)
		FROM telegram_messages m LEFT JOIN users u ON u.id=m.by_user_id LEFT JOIN telegram_files f ON f.token=m.data->>'token'
		WHERE `+where+` ORDER BY m.id DESC LIMIT `+fmt.Sprint(telePage), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramMessage, error) {
		var m TelegramMessage
		var sealed, data, private, tr, quote []byte
		var has, small bool
		if err := r.Scan(&m.ID, &m.Sender, &m.Kind, &sealed, &data, &private, &m.Lang, &tr, &m.At, &m.By, &m.State, &m.Why, &m.Edited, &m.Recalled, &m.ClientID,
			&m.File, &quote, &has, &small); err != nil {
			return m, err
		}
		if !staff {
			m.By = ""
		}
		if m.Recalled {
			return TelegramMessage{ID: m.ID, Sender: m.Sender, Kind: "text", At: m.At, By: m.By, Recalled: true}, nil
		}
		m.Body = a.words(ctx, "telegram_messages", m.ID, "", sealed)
		m.Reply = a.readQuote(ctx, "telegram_messages", quote)
		if lang != "" {
			if t := a.openTrs(ctx, "telegram_messages", m.ID, tr)[lang]; t != m.Body {
				m.Tr = t
			}
		}
		var d struct {
			Token, Why, Auto, Type, Note string
			Sec, W, H                    int
			Round, Sticker               bool
		}
		_ = json.Unmarshal(data, &d)
		m.Auto, m.Type, m.Sec, m.W, m.H, m.Round, m.Sticker = d.Auto, orThis(d.Type, d.Note), d.Sec, d.W, d.H, d.Round, d.Sticker
		switch m.Kind {
		case "image", "voice", "video":
			m.FileWhy = d.Why
			switch {
			case has:
				m.Src = teleFilePath + d.Token
				if small {
					m.Small = teleFilePath + d.Token + "/small"
				}
			case m.File != "wait":
				m.File = "gone"
			}
		case "location":
			p := &TelegramPlace{}
			if json.Unmarshal(a.withPrivate(ctx, privateWhat("telegram_messages", "data_sealed", m.ID), []byte(`{}`), private), p) == nil && (p.Lat != 0 || p.Lng != 0) {
				m.Place = p
			}
		}
		return m, nil
	})
	slices.Reverse(list)
	return list, err
}

// TelegramChat is a conversation in a list.
type TelegramChat struct {
	ID int64 `json:"id"`
	// Name is the owner's name for them, or theirs; TgName theirs
	Name     string `json:"name"`
	TgName   string `json:"tg_name"`
	Username string `json:"username,omitempty"`
	Remark   string `json:"remark,omitempty"`
	CameBy   string `json:"came_by"`
	Lang     string `json:"lang,omitempty"`
	Stranger bool   `json:"stranger,omitempty"`
	Contact  bool   `json:"contact,omitempty"`
	Blocked  bool   `json:"blocked,omitempty"`
	// Gone: they stopped the bot
	Gone   bool      `json:"gone,omitempty"`
	Unread int       `json:"unread"`
	Marked bool      `json:"marked,omitempty"`
	Since  time.Time `json:"since"`
	// the last message
	Kind   string     `json:"kind"`
	Text   string     `json:"text"`
	Mine   bool       `json:"mine,omitempty"`
	State  string     `json:"state,omitempty"`
	LastAt *time.Time `json:"last_at"`
	// Linked: a store's: who of its customers they are
	Linked     int64  `json:"linked,omitempty"`
	LinkedName string `json:"linked_name,omitempty"`
}

const teleListCols = `c.id, ` + teleShownSQL + `, c.name, c.username, c.remark, c.came_by, c.lang, c.accepted_at IS NULL, c.contact_at IS NOT NULL,
	c.blocked_at IS NOT NULL, c.gone_at IS NOT NULL, c.unread, c.marked_at IS NOT NULL, c.created_at, c.last_kind, c.last_text, c.last_sealed, c.last_sender='me',
	CASE WHEN c.last_sender='me' THEN coalesce((SELECT state FROM telegram_messages WHERE id=c.last_id), '') ELSE '' END, c.last_at,
	coalesce(c.linked_id, 0), coalesce((SELECT nullif(nickname, '') FROM customers WHERE id=c.linked_id), '')`

func (a *App) teleRow(ctx context.Context, r pgx.Row) (TelegramChat, error) {
	var c TelegramChat
	var sealed []byte
	err := r.Scan(&c.ID, &c.Name, &c.TgName, &c.Username, &c.Remark, &c.CameBy, &c.Lang, &c.Stranger, &c.Contact, &c.Blocked, &c.Gone, &c.Unread, &c.Marked, &c.Since,
		&c.Kind, &c.Text, &sealed, &c.Mine, &c.State, &c.LastAt, &c.Linked, &c.LinkedName)
	c.Text = a.lastWords(ctx, "telegram_chats", c.ID, c.Text, sealed)
	return c, err
}

// TelegramChats lists an account's conversations, newest first: box "" those
// it takes part in, strangers, blocked; ids: only these.
func (a *App) TelegramChats(ctx context.Context, o TelegramOwner, box string, ids []int64) ([]TelegramChat, error) {
	where := teleTaken
	switch box {
	case "strangers":
		where = teleStranger
	case "blocked":
		where = `c.blocked_at IS NOT NULL`
	case "contacts":
		where = `c.contact_at IS NOT NULL AND c.blocked_at IS NULL`
	}
	if o.store() && box == "" {
		// a store has no strangers: whoever writes to it is a customer
		where = `c.blocked_at IS NULL`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+teleListCols+` FROM telegram_chats c WHERE c.`+o.col()+`=$1 AND c.last_at IS NOT NULL AND `+where+onlyThese("c.id", 2)+`
		ORDER BY c.last_at DESC LIMIT `+teleListMax, o.id(), ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramChat, error) { return a.teleRow(ctx, r) })
}

// TelegramUnread is what an account has not read: conversations count their
// messages, one marked unread counts one.
func (a *App) TelegramUnread(ctx context.Context, o TelegramOwner) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(CASE WHEN c.unread > 0 THEN c.unread WHEN c.marked_at IS NOT NULL THEN 1 ELSE 0 END), 0) FROM telegram_chats c
		WHERE c.`+o.col()+`=$1 AND c.last_at IS NOT NULL AND c.blocked_at IS NULL AND (c.branch_id IS NOT NULL OR c.accepted_at IS NOT NULL)`, o.id()).Scan(&n)
	return n, err
}

// TelegramView is an open conversation.
type TelegramView struct {
	TelegramChat
	LinkRemark string            `json:"link_remark,omitempty"`
	Bot        string            `json:"bot"`
	BotState   string            `json:"bot_state"` // on, paused, bad_token, stopped, off
	Off        bool              `json:"off,omitempty"`
	Messages   []TelegramMessage `json:"messages"`
	More       bool              `json:"more"`
	Voice      bool              `json:"voice"`
	Video      bool              `json:"video"`
	Translate  bool              `json:"translate"`
}

// TelegramChatOf opens a conversation, or reads the page before a message.
func (a *App) TelegramChatOf(ctx context.Context, o TelegramOwner, id, before int64, lang string) (*TelegramView, error) {
	v := &TelegramView{Translate: a.translator() != nil}
	row, err := a.teleRow(ctx, a.DB.QueryRow(ctx, `SELECT `+teleListCols+` FROM telegram_chats c WHERE c.id=$1 AND c.`+o.col()+`=$2 AND c.last_at IS NOT NULL`, id, o.id()))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.TelegramChat = row
	if o.store() {
		v.Stranger = false
	}
	if err := a.DB.QueryRow(ctx, `SELECT b.username, b.state, coalesce(l.remark, '') FROM telegram_chats c JOIN telegram_bots b ON b.id=c.bot_id
		LEFT JOIN telegram_links l ON l.id=c.link_id WHERE c.id=$1`, id).Scan(&v.Bot, &v.BotState, &v.LinkRemark); err != nil {
		return nil, err
	}
	if _, on, err := teleOn(ctx, a.DB, o); err != nil {
		return nil, err
	} else if !on {
		v.Off = true
	}
	v.Voice, v.Video = a.ChatMediaOn()
	if !IsLang(lang) {
		lang = ""
	}
	if v.Messages, err = a.teleMessagesBy(ctx, `m.chat_id=$1 AND ($2=0 OR m.id < $2)`, o.store(), lang, id, before); err != nil {
		return nil, err
	}
	v.More = len(v.Messages) == telePage
	return v, nil
}

// teleChange changes a conversation of the owner's and tells its pages.
func (a *App) teleChange(ctx context.Context, o TelegramOwner, id int64, set string, args ...any) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE telegram_chats SET `+set+` WHERE id=$1 AND `+o.col()+`=$2`, append([]any{id, o.id()}, args...)...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return teleTell(ctx, tx, o, id)
	})
}

// ReadTelegram: the owner has read up to a message (0: all).
func (a *App) ReadTelegram(ctx context.Context, o TelegramOwner, id, to int64) error {
	var had bool
	err := a.DB.QueryRow(ctx, `SELECT unread > 0 OR marked_at IS NOT NULL FROM telegram_chats WHERE id=$1 AND `+o.col()+`=$2`, id, o.id()).Scan(&had)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil || !had {
		return err
	}
	return a.teleChange(ctx, o, id, `read_id=greatest(read_id, CASE WHEN $3=0 THEN last_id ELSE least($3, last_id) END), marked_at=NULL,
		unread=(SELECT count(*) FROM telegram_messages m WHERE m.chat_id=telegram_chats.id AND m.sender='them' AND m.id > greatest(read_id, CASE WHEN $3=0 THEN last_id ELSE least($3, last_id) END))`, to)
}

// MarkTelegram marks a conversation unread for its owner.
func (a *App) MarkTelegram(ctx context.Context, o TelegramOwner, id int64) error {
	return a.teleChange(ctx, o, id, `marked_at=now()`)
}

// TelegramChatPatch is what an owner changes of a conversation.
type TelegramChatPatch struct {
	Remark  *string `json:"remark"`
	Contact *bool   `json:"contact"`
	// Take: accept a stranger, or (false) let them be
	Take    *bool `json:"take"`
	Blocked *bool `json:"blocked"`
	// Linked false: they are not the customer of the store they said (§7)
	Linked *bool `json:"linked"`
}

// SaveTelegramChat changes the owner's name for someone, whether they are a
// contact (HT11), takes a stranger in or lets them be (HT10), blocks them.
func (a *App) SaveTelegramChat(ctx context.Context, o TelegramOwner, id int64, in TelegramChatPatch) error {
	if in.Remark != nil {
		s := strings.TrimSpace(*in.Remark)
		if utf8.RuneCountInString(s) > teleRemarkMax {
			return ErrValidation("the name is at most 20 characters")
		}
		in.Remark = &s
	}
	return a.teleChange(ctx, o, id, `remark=coalesce($3, remark),
		contact_at=CASE $4::boolean WHEN true THEN coalesce(contact_at, now()) WHEN false THEN NULL ELSE contact_at END,
		accepted_at=CASE WHEN $5::boolean OR $4::boolean THEN coalesce(accepted_at, now()) ELSE accepted_at END,
		ignored_at=CASE $5::boolean WHEN true THEN NULL WHEN false THEN now() ELSE ignored_at END,
		blocked_at=CASE $6::boolean WHEN true THEN coalesce(blocked_at, now()) WHEN false THEN NULL ELSE blocked_at END,
		unread=CASE WHEN $6::boolean OR NOT $5::boolean THEN 0 ELSE unread END,
		linked_id=CASE WHEN $7::boolean IS FALSE THEN NULL ELSE linked_id END, linked_code=CASE WHEN $7::boolean IS FALSE THEN NULL ELSE linked_code END,
		linked_code_at=CASE WHEN $7::boolean IS FALSE THEN NULL ELSE linked_code_at END`, in.Remark, in.Contact, in.Take, in.Blocked, in.Linked)
}

// ---- translating (HT19): only what is tapped ----

// TranslateTelegram translates a text they wrote into lang, in the background.
func (a *App) TranslateTelegram(ctx context.Context, o TelegramOwner, chatID, msgID int64, lang string) (ChatTrState, error) {
	var st ChatTrState
	if !IsLang(lang) {
		return st, ErrValidation("which language to translate into")
	}
	var tr string
	var asked, has bool
	err := a.DB.QueryRow(ctx, `SELECT coalesce(m.tr->>$4, ''), m.tr ? $4, m.sealed IS NOT NULL FROM telegram_messages m JOIN telegram_chats c ON c.id=m.chat_id
		WHERE m.id=$1 AND c.id=$2 AND c.`+o.col()+`=$3 AND m.sender='them' AND m.recalled_at IS NULL`, msgID, chatID, o.id(), lang).Scan(&tr, &asked, &has)
	if isNoRows(err) || (err == nil && !has) {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	if tr != "" {
		st.Tr = a.openTr(ctx, "telegram_messages", msgID, lang, tr)
		return st, nil
	}
	if a.translator() == nil {
		return st, errNoTranslator
	}
	st.Pending = true
	if asked {
		return st, nil
	}
	return st, a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE telegram_messages SET tr = tr || jsonb_build_object($2::text, '') WHERE id=$1 AND NOT tr ? $2`, msgID, lang)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return enqueue(ctx, tx, "telegram_tr", teleJob{ID: msgID, Lang: lang})
	})
}

func (a *App) runTelegramTr(ctx context.Context, j teleJob) error {
	var o TelegramOwner
	var chat int64
	var from string
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT c.id, coalesce(c.customer_id, 0), coalesce(c.branch_id, 0), m.lang, m.sealed FROM telegram_messages m JOIN telegram_chats c ON c.id=m.chat_id
		WHERE m.id=$1 AND m.recalled_at IS NULL AND m.sealed IS NOT NULL`, j.ID).Scan(&chat, &o.CustomerID, &o.BranchID, &from, &sealed)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	drop := func() error {
		if _, err := a.DB.Exec(ctx, `UPDATE telegram_messages SET tr = tr - $2::text WHERE id=$1 AND tr->>$2 = ''`, j.ID, j.Lang); err != nil {
			return err
		}
		return teleTell(ctx, a.DB, o, chat)
	}
	words := a.words(ctx, "telegram_messages", j.ID, "", sealed)
	tr := a.translator()
	if tr == nil || words == "" || !IsLang(j.Lang) {
		return drop()
	}
	use := AIUse{Feature: "chat_translate", BranchID: o.BranchID, ActorKind: "system", Detail: "telegram " + from + "→" + j.Lang}
	got, err := tr.Translate(withAIUse(ctx, use), from, j.Lang, []string{words})
	if err == nil && len(got) != 1 {
		err = errors.New("telegram: no translation came back")
	}
	if err != nil {
		if lastJobTry(ctx) {
			if e := drop(); e != nil {
				return e
			}
		}
		return err
	}
	s := strings.TrimSpace(got[0])
	if s == "" {
		s = words
	}
	kept, err := a.sealTr(ctx, "telegram_messages", j.ID, j.Lang, s)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]string{j.Lang: kept})
	if _, err := a.DB.Exec(ctx, `UPDATE telegram_messages SET tr = tr || $2::jsonb WHERE id=$1`, j.ID, string(b)); err != nil {
		return err
	}
	return teleTell(ctx, a.DB, o, chat)
}

// ---- reminders ----

// runTelegramAlert rings for a conversation nobody read since.
func (a *App) runTelegramAlert(ctx context.Context, j teleJob) error {
	c, err := scanTeleChat(a.DB.QueryRow(ctx, `SELECT `+teleChatCols+` FROM telegram_chats c WHERE c.id=$1`, j.ID))
	if isNoRows(err) {
		return nil
	}
	if err != nil || c.Unread == 0 || c.Blocked != nil {
		return err
	}
	tag := fmt.Sprintf("telegram-%d", c.ID)
	if !c.Owner.store() {
		m := PushMessage{TitleKey: "sys.push.telegram.wrote", Body: c.shown(), Tag: tag, URL: fmt.Sprintf("/me/telegram/%d", c.ID)}
		return a.pushConv(ctx, c.Owner.CustomerID, InboxTelegram, c.ID, m)
	}
	users, err := usersWith(ctx, a.DB, c.Owner.BranchID, PermChatReply)
	if err != nil {
		return err
	}
	m := PushMessage{TitleKey: "sys.push.telegram.store_wrote", Body: c.shown(), Tag: tag, URL: fmt.Sprintf("/merchant/messages?tg=%d", c.ID)}
	for _, u := range users {
		if err := a.sendPush(ctx, pushJob{UserID: u, Message: m}); err != nil && err != ErrNotFound {
			continue
		}
	}
	return nil
}

// usersWith are the staff of a store who have a permission and a device to ring.
func usersWith(ctx context.Context, q Querier, branchID int64, perm string) ([]int64, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT r.user_id, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = r.user_id)`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		if slices.Contains(permsFor(conf, branchID, role), perm) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// ---- reporting (HT25) ----

var teleReasons = []string{"harassment", "spam", "fraud", "abuse", "other"}

// TelegramReport tells the platform about someone: it reads the message that
// is named, or their last ten, and nothing else.
type TelegramReport struct {
	Reason  string `json:"reason"`
	Detail  string `json:"detail"`
	Message int64  `json:"message"`
}

// ReportTelegram reports whoever is on the other side.
func (a *App) ReportTelegram(ctx context.Context, o TelegramOwner, chatID int64, in TelegramReport) error {
	in.Detail = strings.TrimSpace(in.Detail)
	if !slices.Contains(teleReasons, in.Reason) || utf8.RuneCountInString(in.Detail) > 300 {
		return ErrValidation("why")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := teleChatOf(ctx, tx, o, chatID, true)
		if err != nil {
			return err
		}
		var ids []int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(id ORDER BY id), '{}') FROM (SELECT id FROM telegram_messages WHERE chat_id=$1 AND sender='them' AND ($2=0 OR id=$2)
			ORDER BY id DESC LIMIT 10) x`, c.ID, in.Message).Scan(&ids); err != nil {
			return err
		}
		if len(ids) == 0 {
			return ErrNotFound
		}
		tag, err := tx.Exec(ctx, `INSERT INTO telegram_reports (chat_id, by_user_id, reason, detail, message_ids) SELECT $1,$2,$3,$4,$5
			WHERE (SELECT count(*) FROM telegram_reports WHERE chat_id=$1 AND closed_at IS NULL) < 5`, c.ID, nullID(o.UserID), in.Reason, in.Detail, ids)
		if err == nil && tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "ALREADY_REPORTED", "the platform is looking at it")
		}
		return err
	})
}

// ---- who of a store's customers they are ----

// teleLinkCode is the code of the store's link for one Telegram user: the
// account that says yes on its page is theirs.
func teleLinkCode(ctx context.Context, tx pgx.Tx, c *teleChat) (string, error) {
	var code string
	err := tx.QueryRow(ctx, `UPDATE telegram_chats SET linked_code=CASE WHEN linked_code_at > now() - interval '6 days' THEN linked_code ELSE $2 END,
		linked_code_at=CASE WHEN linked_code_at > now() - interval '6 days' THEN linked_code_at ELSE now() END WHERE id=$1 RETURNING linked_code`, c.ID, teleCode(12)).Scan(&code)
	return code, err
}

// TelegramLinkInfo is what the page of a store's link says.
type TelegramLinkInfo struct {
	Store  string `json:"store"`
	Slug   string `json:"slug"`
	TgName string `json:"tg_name"`
	// Done: the account of the reader is the one
	Done bool `json:"done"`
}

func teleLinkChat(ctx context.Context, q Querier, code, tail string) (id int64, in *TelegramLinkInfo, linked int64, err error) {
	in = &TelegramLinkInfo{}
	if len(code) < 10 {
		return 0, nil, 0, ErrNotFound
	}
	err = q.QueryRow(ctx, `SELECT c.id, b.name, b.slug, c.name, coalesce(c.linked_id, 0) FROM telegram_chats c JOIN branches b ON b.id=c.branch_id AND b.deleted_at IS NULL
		WHERE c.linked_code=$1 AND c.linked_code_at > now() - interval '7 days'`+tail, code).Scan(&id, &in.Store, &in.Slug, &in.TgName, &linked)
	if isNoRows(err) {
		err = ErrNotFound
	}
	return id, in, linked, err
}

// TelegramLinkOf reads a store's link for someone; customerID 0: not signed in.
func (a *App) TelegramLinkOf(ctx context.Context, code string, customerID int64, lang string) (*TelegramLinkInfo, error) {
	_, in, linked, err := teleLinkChat(ctx, a.DB, code, "")
	if err != nil {
		return nil, err
	}
	if linked != 0 && linked != customerID {
		return nil, ErrNotFound // somebody said yes already
	}
	in.Done = linked != 0
	return in, nil
}

// LinkTelegramCustomer: the signed-in customer says that this Telegram user
// is them; the store then sees their orders and membership beside the
// conversation.
func (a *App) LinkTelegramCustomer(ctx context.Context, code string, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		id, _, linked, err := teleLinkChat(ctx, tx, code, " FOR UPDATE OF c")
		if err != nil {
			return err
		}
		if linked == customerID {
			return nil
		}
		if linked != 0 {
			return ErrNotFound // once; the store sends another
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET linked_id=$2 WHERE id=$1`, id, customerID); err != nil {
			return err
		}
		c, err := scanTeleChat(tx.QueryRow(ctx, `SELECT `+teleChatCols+` FROM telegram_chats c WHERE c.id=$1`, id))
		if err != nil {
			return err
		}
		if _, err := a.teleWrite(ctx, tx, c, teleMsg{Sender: "system", Kind: "note", Data: map[string]any{"note": "linked"}, Quiet: true}); err != nil {
			return err
		}
		return teleTell(ctx, tx, c.Owner, id)
	})
}

// ---- their files ----

// mayOpenTelegramFile: the owner of the bot, a store's staff who answer its
// chat, the platform when the message was reported.
func (a *App) mayOpenTelegramFile(ctx context.Context, token string, v FileViewer) error {
	var customer, branch int64
	var reported bool
	err := a.DB.QueryRow(ctx, `SELECT coalesce(c.customer_id, 0), coalesce(c.branch_id, 0),
			EXISTS (SELECT 1 FROM telegram_reports r JOIN telegram_messages m ON m.id = ANY(r.message_ids) WHERE r.chat_id=c.id AND r.closed_at IS NULL AND m.data->>'token'=f.token)
		FROM telegram_files f JOIN telegram_chats c ON c.id=f.chat_id WHERE f.token=$1`, token).Scan(&customer, &branch, &reported)
	if isNoRows(err) {
		return ErrNotFound
	}
	switch {
	case err != nil:
		return err
	case customer != 0 && customer == v.CustomerID, branch != 0 && v.staffMay(branch, PermChatReply), v.Platform && reported:
		return nil
	}
	return errNotTheirFile
}

// OpenTelegramFile is a file of a conversation, read a piece at a time.
func (a *App) OpenTelegramFile(ctx context.Context, token string, v FileViewer) (*MediaFile, error) {
	if err := a.mayOpenTelegramFile(ctx, token, v); err != nil {
		return nil, err
	}
	f := &MediaFile{ctx: ctx, q: a.DB, token: token, table: "telegram_files"}
	var object *string
	var here bool
	err := a.DB.QueryRow(ctx, `SELECT mime, size, created_at, object, content IS NOT NULL FROM telegram_files WHERE token=$1`, token).Scan(&f.Mime, &f.Size, &f.Created, &object, &here)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if here && (object == nil || a.readMovedFromDB(ctx)) {
		object = nil
	}
	f.sealed, err = a.chatFileReader(ctx, "telegram_files", token, object)
	if errors.Is(err, ErrSealedGone) {
		return nil, ErrNotFound
	}
	return f, err
}

// TelegramSmall is a picture's small copy, or a video's still.
func (a *App) TelegramSmall(ctx context.Context, token string, v FileViewer, _ bool) (File, error) {
	if err := a.mayOpenTelegramFile(ctx, token, v); err != nil {
		return File{}, err
	}
	return a.chatFileBy(ctx, `SELECT `+pictureCols("telegram_files", true)+` FROM telegram_files WHERE token=$1 AND (kind='image' OR small IS NOT NULL OR small_object IS NOT NULL)`, token)
}

// ---- what is thrown away ----

// telegramCleanup goes with the chats' daily clean-up: kept as long as the
// other conversations (HT25); what was reported, until it is decided.
var telegramCleanup = []string{
	fmt.Sprintf(`DELETE FROM telegram_messages m WHERE m.sent_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM telegram_reports r WHERE r.chat_id=m.chat_id AND m.id = ANY(r.message_ids)
			AND (r.closed_at IS NULL OR r.closed_at > now() - interval '%d days'))`, chatKeepDays, chatReportKeepDays),
	fmt.Sprintf(`DELETE FROM telegram_files f WHERE (f.created_at < now() - interval '%d days' OR (NOT f.used AND f.created_at < now() - interval '1 day'))
		AND NOT EXISTS (SELECT 1 FROM telegram_reports r JOIN telegram_messages m ON m.id = ANY(r.message_ids) WHERE r.chat_id=f.chat_id AND m.data->>'token'=f.token
			AND (r.closed_at IS NULL OR r.closed_at > now() - interval '%d days'))`, chatImageKeepDays, chatReportKeepDays),
	// strangers nobody took in for a month (HT10), and who pressed "start"
	// and never wrote
	`DELETE FROM telegram_chats c WHERE c.customer_id IS NOT NULL AND c.accepted_at IS NULL AND c.blocked_at IS NULL AND c.contact_at IS NULL
		AND coalesce(c.last_at, c.created_at) < now() - interval '30 days'
		AND NOT EXISTS (SELECT 1 FROM telegram_reports r WHERE r.chat_id=c.id AND r.closed_at IS NULL)`,
	fmt.Sprintf(`DELETE FROM telegram_chats c WHERE coalesce(c.last_at, c.created_at) < now() - interval '%d days' AND c.blocked_at IS NULL AND c.contact_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM telegram_messages m WHERE m.chat_id=c.id)`, chatKeepDays),
	`DELETE FROM telegram_updates WHERE at < now() - interval '3 days'`,
	`DELETE FROM telegram_setups WHERE created_at < now() - interval '2 days'`,
	`DELETE FROM telegram_links WHERE once AND used_at IS NULL AND expires_at < now() - interval '1 day'`,
}
