package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/telegram"
)

// Answers go out through the bot here (docs/TELEGRAM_DESIGN.md §5.3). A
// message is written down and queued in one transaction; the worker sends
// each conversation's in their order, one a second. Telegram takes no number
// of ours that would keep a message from going twice, so one whose request
// had no answer is not sent again by itself: it says "may not have arrived",
// and its writer decides (§8).

const (
	teleBodyMax = 2000
	// telePerMinute: what one side writes in a conversation in a minute
	telePerMinute = 30
	// teleVideoSec is the longest video that is made for these conversations
	teleVideoSec = 300
	// TelegramVideoMaxBytes is the largest video a page may send
	TelegramVideoMaxBytes = telegram.MaxUpload
	teleFilesPerHour      = 60
	// teleEvery: Telegram wants no more than a message a second to a person
	teleEvery = time.Second
	// teleSendFor is how long a request may take; a claim lasts longer
	teleSendFor  = 60 * time.Second
	teleClaimFor = 150 * time.Second
	teleTries    = 6
	// teleRecallFor: Telegram lets a bot delete what is less than 48 hours old
	teleRecallFor = 48 * time.Hour
)

// TelegramSend is a message an owner writes.
type TelegramSend struct {
	// Kind: text, image, voice, video, location, card
	Kind     string `json:"kind"`
	Body     string `json:"body"`
	Token    string `json:"token"`
	ClientID string `json:"client_id"`
	Lang     string `json:"lang"`
	Reply    int64  `json:"reply"`
	// of a location
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Name    string  `json:"name"`
	Address string  `json:"address"`
}

func errTeleState(state string) *Error {
	e := Err(http.StatusConflict, "TG_BOT_OFF", "the bot is not connected now")
	e.Details = map[string]any{"state": state}
	return e
}

var (
	errTeleGone    = Err(http.StatusConflict, "TG_GONE", "they stopped the bot")
	errTeleBlocked = Err(http.StatusConflict, "TG_BLOCKED", "take the block off first")
	errTeleLate    = Err(http.StatusConflict, "RECALL_LATE", "it is too late to take this back")
)

// teleChatOf is a conversation of the owner's, locked with lock.
func teleChatOf(ctx context.Context, q Querier, o TelegramOwner, id int64, lock bool) (*teleChat, error) {
	tail := ""
	if lock {
		tail = " FOR UPDATE"
	}
	c, err := scanTeleChat(q.QueryRow(ctx, `SELECT `+teleChatCols+` FROM telegram_chats c WHERE c.id=$1 AND c.`+o.col()+`=$2`+tail, id, o.id()))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err == nil {
		c.Owner.UserID = o.UserID
	}
	return c, err
}

// teleMayWrite: the account may write at all, its bot is on, and the other
// can be reached.
func (a *App) teleMayWrite(ctx context.Context, q Querier, o TelegramOwner, c *teleChat) error {
	if _, on, err := teleOn(ctx, q, o); err != nil {
		return err
	} else if !on {
		return errTeleOff
	}
	if !o.store() {
		w, err := a.writer(ctx, q, o.CustomerID)
		if err != nil {
			return err
		}
		switch {
		case w.off:
			return errCommunityOff
		case w.muted != nil:
			return errMuted(*w.muted)
		}
	}
	b, err := teleBotByID(ctx, q, c.BotID)
	if err != nil {
		return err
	}
	switch {
	case b.State != "on" && b.State != "paused":
		return errTeleState(b.State)
	case c.Blocked != nil:
		return errTeleBlocked
	case c.Gone != nil:
		return errTeleGone
	}
	return nil
}

// SendTelegram writes a message and queues it; the message as it stands.
func (a *App) SendTelegram(ctx context.Context, o TelegramOwner, chatID int64, in TelegramSend) (*TelegramMessage, error) {
	in.Body = strings.TrimSpace(in.Body)
	if utf8.RuneCountInString(in.Body) > teleBodyMax {
		return nil, ErrValidation("a message is at most 2000 characters")
	}
	if utf8.RuneCountInString(in.ClientID) > 64 {
		return nil, ErrValidation("client id too long")
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	m := teleMsg{Sender: "me", Kind: in.Kind, Words: in.Body, Lang: in.Lang, Client: in.ClientID, By: o.UserID, State: "sending", Data: map[string]any{}}
	check := in.Body
	switch in.Kind {
	case "text":
		if in.Body == "" {
			return nil, ErrValidation("write something")
		}
	case "image", "voice", "video":
		if in.Token == "" {
			return nil, ErrValidation("which file")
		}
	case "location":
		if in.Lat < -90 || in.Lat > 90 || in.Lng < -180 || in.Lng > 180 || (in.Lat == 0 && in.Lng == 0) {
			return nil, ErrValidation("where it is")
		}
		in.Name, in.Address = firstRunes(strings.TrimSpace(in.Name), 100), firstRunes(strings.TrimSpace(in.Address), 200)
		m.Words, check = "", in.Name+" "+in.Address
		m.Private = map[string]any{"lat": in.Lat, "lng": in.Lng, "name": in.Name, "address": in.Address}
	case "card":
		if !o.store() {
			return nil, ErrValidation("a card of a store")
		}
		m.Words, check = "", ""
	default:
		return nil, ErrValidation("what to send")
	}
	if strings.TrimSpace(check) != "" {
		tc, err := a.checkText(ctx, check, true)
		if err != nil {
			return nil, err
		}
		if tc.Block {
			return nil, errBlocked(tc.BlockRule)
		}
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := teleChatOf(ctx, tx, o, chatID, true)
		if err != nil {
			return err
		}
		if in.ClientID != "" {
			// the page sent it again: the same message
			err := tx.QueryRow(ctx, `SELECT id FROM telegram_messages WHERE chat_id=$1 AND client_id=$2`, c.ID, in.ClientID).Scan(&id)
			if err == nil || !isNoRows(err) {
				return err
			}
		}
		if err := a.teleMayWrite(ctx, tx, o, c); err != nil {
			return err
		}
		if c.LastID == 0 {
			// they only pressed "start": nobody writes first (HT20)
			return ErrNotFound
		}
		var lately int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM telegram_messages WHERE chat_id=$1 AND sender='me' AND sent_at > now() - interval '1 minute'`, c.ID).Scan(&lately); err != nil {
			return err
		}
		if lately >= telePerMinute {
			return errTooSoon(time.Minute)
		}
		if in.Reply != 0 {
			err := tx.QueryRow(ctx, `SELECT id FROM telegram_messages WHERE id=$1 AND chat_id=$2 AND recalled_at IS NULL AND sender <> 'system'`, in.Reply, c.ID).Scan(&m.Reply)
			if err != nil && !isNoRows(err) {
				return err
			}
		}
		switch in.Kind {
		case "image", "voice", "video":
			if err := teleUseFile(ctx, tx, c, in.Kind, in.Token, &m); err != nil {
				return err
			}
		case "card":
			code, err := teleLinkCode(ctx, tx, c)
			if err != nil {
				return err
			}
			m.Data = map[string]any{"type": "store", "path": "/tg/link/" + code}
		}
		if id, err = a.teleWrite(ctx, tx, c, m); err != nil {
			return err
		}
		// to answer is to take them in (HT10)
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET accepted_at=coalesce(accepted_at, now()), ignored_at=NULL WHERE id=$1`, c.ID); err != nil {
			return err
		}
		return teleTell(ctx, tx, c.Owner, c.ID)
	})
	if err != nil {
		return nil, err
	}
	list, err := a.teleMessages(ctx, o, chatID, 0, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// teleUseFile puts an uploaded file in a message, once.
func teleUseFile(ctx context.Context, tx pgx.Tx, c *teleChat, kind, token string, m *teleMsg) error {
	var mime string
	var sec, w, h int
	err := tx.QueryRow(ctx, `UPDATE telegram_files SET used=true WHERE token=$1 AND chat_id=$2 AND sender='me' AND kind=$3 AND NOT used RETURNING mime, sec, width, height`,
		token, c.ID, kind).Scan(&mime, &sec, &w, &h)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind == "video" {
		// as it came from the phone: made into what every phone plays first
		m.Data["raw"], m.Making = token, true
		return nil
	}
	m.Data["token"] = token
	if sec > 0 {
		m.Data["sec"] = sec
	}
	if w > 0 {
		m.Data["w"], m.Data["h"] = w, h
	}
	return nil
}

// AddTelegramFile keeps what an owner is about to send: a JPEG, a voice
// recording, a video as it is on the phone.
func (a *App) AddTelegramFile(ctx context.Context, o TelegramOwner, chatID int64, kind string, data []byte) (string, error) {
	c, err := teleChatOf(ctx, a.DB, o, chatID, false)
	if err != nil {
		return "", err
	}
	if err := a.teleMayWrite(ctx, a.DB, o, c); err != nil {
		return "", err
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM telegram_files WHERE chat_id=$1 AND sender='me' AND created_at > now() - interval '1 hour'`, chatID).Scan(&n); err != nil {
		return "", err
	}
	if n >= teleFilesPerHour {
		return "", Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many files, wait a while")
	}
	tooLarge := Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	switch kind {
	case "image":
		if !isJPEG(data, ImageMaxBytes) {
			return "", ErrValidation("the picture must be a JPEG of at most 1 MB")
		}
		w, h := 0, 0
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err == nil {
			w, h = cfg.Width, cfg.Height
		}
		return a.keepTeleFile(ctx, c, "me", kind, "image/jpeg", data, nil, 0, w, h, false)
	case "voice":
		if voice, _ := a.ChatMediaOn(); !voice {
			return "", errNoMediaTools
		}
		if len(data) == 0 || len(data) > RiderVoiceMaxBytes {
			return "", tooLarge
		}
		content, _, sec, err := a.transcode(ctx, "voice", data)
		if err != nil {
			return "", err
		}
		return a.keepTeleFile(ctx, c, "me", kind, "audio/mp4", content, nil, sec, 0, 0, false)
	case "video":
		if _, video := a.ChatMediaOn(); !video {
			return "", errNoMediaTools
		}
		if len(data) == 0 || len(data) > TelegramVideoMaxBytes {
			return "", tooLarge
		}
		return a.keepTeleFile(ctx, c, "me", kind, "application/octet-stream", data, nil, 0, 0, 0, false)
	}
	return "", ErrValidation("what to send")
}

// teleMake makes the video of a message of ours out of what the phone sent.
func (a *App) teleMake(ctx context.Context, c *teleChat, id int64, data []byte) (token string, set map[string]any, why string, again bool) {
	var d struct {
		Raw string `json:"raw"`
	}
	_ = json.Unmarshal(data, &d)
	raw, err := a.teleFileBytes(ctx, d.Raw, false)
	if err != nil {
		return "", nil, "unreadable", err != ErrNotFound
	}
	if token, set, why, again = a.teleKeep(ctx, c, "me", "video", raw); why == "" || !again {
		if _, err := a.DB.Exec(ctx, `DELETE FROM telegram_files WHERE token=$1`, d.Raw); err != nil {
			log.Printf("telegram: message %d: the video as it came stays: %v", id, err)
		}
	}
	return token, set, why, again
}

func (a *App) teleFileBytes(ctx context.Context, token string, small bool) ([]byte, error) {
	f, err := a.chatFileBy(ctx, `SELECT `+pictureCols("telegram_files", small)+` FROM telegram_files WHERE token=$1`, token)
	return f.Data, err
}

// teleSendDue sends what waits to go out: of every conversation whose turn
// it is, its next message. What it sent.
func (a *App) teleSendDue(ctx context.Context) (int, error) {
	n := 0
	for ctx.Err() == nil && n < 200 {
		var id int64
		err := a.DB.QueryRow(ctx, `UPDATE telegram_chats SET busy_until=now() + make_interval(secs => $1)
			WHERE id = (SELECT c.id FROM telegram_chats c JOIN telegram_bots b ON b.id=c.bot_id
				WHERE c.next_at <= now() AND (c.busy_until IS NULL OR c.busy_until < now()) AND (b.hold_until IS NULL OR b.hold_until < now())
				ORDER BY c.next_at LIMIT 1 FOR UPDATE OF c SKIP LOCKED) RETURNING id`, teleClaimFor.Seconds()).Scan(&id)
		if isNoRows(err) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if err := a.teleSendNext(ctx, id); err != nil {
			return n, err
		}
		n++
	}
	return n, ctx.Err()
}

// teleOutgoing is a message on its way.
type teleOutgoing struct {
	id, replyTg int64
	kind, lang  string
	words       string
	tries       int
	data        struct {
		Token string `json:"token"`
		Sec   int    `json:"sec"`
		W     int    `json:"w"`
		H     int    `json:"h"`
		Type  string `json:"type"`
		Path  string `json:"path"`
	}
	place struct {
		Lat     float64 `json:"lat"`
		Lng     float64 `json:"lng"`
		Name    string  `json:"name"`
		Address string  `json:"address"`
	}
}

// teleSendNext sends the next message of a conversation this worker holds.
func (a *App) teleSendNext(ctx context.Context, chatID int64) error {
	c, err := scanTeleChat(a.DB.QueryRow(ctx, `SELECT `+teleChatCols+` FROM telegram_chats c WHERE c.id=$1`, chatID))
	if err != nil {
		return err
	}
	b, err := teleBotByID(ctx, a.DB, c.BotID)
	if err != nil {
		return err
	}
	var m teleOutgoing
	var sealed, data, private []byte
	var tried *time.Time
	var making bool
	err = a.DB.QueryRow(ctx, `SELECT m.id, m.kind, m.lang, m.sealed, m.data, m.data_sealed, m.tries, m.tried_at, m.file_state='wait', coalesce(r.tg_id, 0)
		FROM telegram_messages m LEFT JOIN telegram_messages r ON r.id=m.reply_to
		WHERE m.chat_id=$1 AND m.state='sending' ORDER BY m.id LIMIT 1`, chatID).
		Scan(&m.id, &m.kind, &m.lang, &sealed, &data, &private, &m.tries, &tried, &making, &m.replyTg)
	if isNoRows(err) || (err == nil && making) {
		// nothing, or a video that is being made, which asks again when it is
		_, err := a.DB.Exec(ctx, `UPDATE telegram_chats SET next_at=NULL, busy_until=NULL WHERE id=$1`, chatID)
		return err
	}
	if err != nil {
		return err
	}
	if tried != nil {
		// a worker stopped in the middle of it: whether it went is not known
		return a.teleSent(ctx, c, &m, 0, "unsure", "timeout", 0)
	}
	if b.State != "on" && b.State != "paused" {
		return a.teleSent(ctx, c, &m, 0, "failed", "off", 0)
	}
	token, err := a.teleToken(ctx, b)
	if err != nil {
		return a.teleSent(ctx, c, &m, 0, "failed", "token", 0)
	}
	if len(sealed) > 0 {
		if m.words, err = a.openString(ctx, msgWhat("telegram_messages", m.id), sealed); err != nil {
			return a.teleSent(ctx, c, &m, 0, "failed", "refused", 0)
		}
	}
	_ = json.Unmarshal(data, &m.data)
	if len(private) > 0 {
		_ = json.Unmarshal(a.withPrivate(ctx, privateWhat("telegram_messages", "data_sealed", m.id), []byte(`{}`), private), &m.place)
	}
	method, params, files, err := a.teleRequest(ctx, c, &m)
	if err != nil {
		log.Printf("telegram: message %d: %v", m.id, err)
		return a.teleSent(ctx, c, &m, 0, "failed", "file", 0)
	}
	// from here on a worker that stops leaves it not known (tried_at)
	if _, err := a.DB.Exec(ctx, `UPDATE telegram_messages SET tried_at=now(), tries=tries+1 WHERE id=$1`, m.id); err != nil {
		return err
	}
	m.tries++
	var got struct {
		ID int64 `json:"message_id"`
	}
	// a worker that is told to stop lets a request end
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), teleSendFor)
	err = a.tele().Call(call, token, method, params, &got, files...)
	cancel()
	ctx = context.WithoutCancel(ctx)
	if err == nil {
		return a.teleSent(ctx, c, &m, got.ID, "sent", "", 0)
	}
	e := telegram.AsError(err)
	if e == nil {
		e = &telegram.Error{Method: method, Unsure: true}
	}
	// what is wrong with the bot, not with this message or this person
	if e.Code >= 500 || e.Code == 0 && !e.Unsure {
		a.teleTrouble(ctx, b.ID, e)
	}
	switch {
	case e.BadToken():
		if err := a.teleBadToken(ctx, b); err != nil {
			return err
		}
		return a.teleSent(ctx, c, &m, 0, "failed", "token", 0)
	case e.Gone():
		if _, err := a.DB.Exec(ctx, `UPDATE telegram_chats SET gone_at=coalesce(gone_at, now()) WHERE id=$1`, chatID); err != nil {
			return err
		}
		if err := a.teleSent(ctx, c, &m, 0, "failed", "gone", 0); err != nil {
			return err
		}
		return teleFailWaiting(ctx, a.DB, b.ID, chatID, "gone")
	case e.Code == http.StatusTooManyRequests:
		// told how long to wait: all of this bot waits
		wait := time.Duration(min(max(e.RetryAfter, 1), 3600)+1) * time.Second
		if _, err := a.DB.Exec(ctx, `UPDATE telegram_bots SET hold_until=now() + make_interval(secs => $2) WHERE id=$1`, b.ID, wait.Seconds()); err != nil {
			return err
		}
		return a.teleSent(ctx, c, &m, 0, "sending", "", wait)
	case e.TooLarge():
		return a.teleSent(ctx, c, &m, 0, "failed", "large", 0)
	case e.Again() && m.tries < teleTries:
		return a.teleSent(ctx, c, &m, 0, "sending", "", time.Duration(2*m.tries*m.tries)*time.Second)
	case e.Again():
		return a.teleSent(ctx, c, &m, 0, "failed", "net", 0)
	case e.Unsure:
		return a.teleSent(ctx, c, &m, 0, "unsure", "timeout", 0)
	}
	log.Printf("telegram: message %d: %v", m.id, e)
	return a.teleSent(ctx, c, &m, 0, "failed", "refused", 0)
}

// teleSent writes down how a message went, and when the conversation's next
// may go (wait: this one again).
func (a *App) teleSent(ctx context.Context, c *teleChat, m *teleOutgoing, tgID int64, state, why string, wait time.Duration) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var recalled bool
		err := tx.QueryRow(ctx, `UPDATE telegram_messages SET state=$2, why=$3, tg_id=coalesce($4, tg_id), tried_at=CASE WHEN $2='sending' THEN NULL ELSE tried_at END
			WHERE id=$1 RETURNING recalled_at IS NOT NULL`, m.id, state, why, nullID(tgID)).Scan(&recalled)
		if err != nil && !isNoRows(err) {
			return err
		}
		if recalled && tgID != 0 {
			// taken back while it was on its way
			if err := enqueue(ctx, tx, "telegram_delete", teleJob{ID: m.id}); err != nil {
				return err
			}
		}
		if wait == 0 {
			wait = teleEvery
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET busy_until=NULL,
			next_at=CASE WHEN EXISTS (SELECT 1 FROM telegram_messages WHERE chat_id=$1 AND state='sending') THEN now() + make_interval(secs => $2) END WHERE id=$1`, c.ID, wait.Seconds()); err != nil {
			return err
		}
		if state == "sending" {
			return nil
		}
		return teleTell(ctx, tx, c.Owner, c.ID)
	})
}

// teleRequest is a message as Telegram takes it.
func (a *App) teleRequest(ctx context.Context, c *teleChat, m *teleOutgoing) (method string, p map[string]any, files []telegram.File, err error) {
	p = map[string]any{"chat_id": c.TgID}
	if m.replyTg != 0 {
		p["reply_parameters"] = map[string]any{"message_id": m.replyTg, "allow_sending_without_reply": true}
	}
	file := func(field, name string) error {
		b, err := a.teleFileBytes(ctx, m.data.Token, false)
		files = []telegram.File{{Field: field, Name: name, Data: b}}
		if m.words != "" {
			p["caption"] = firstRunes(m.words, 1024)
		}
		return err
	}
	switch m.kind {
	case "text":
		p["text"] = teleClip(m.words)
		return "sendMessage", p, nil, nil
	case "image":
		err := file("photo", "photo.jpg")
		return "sendPhoto", p, files, err
	case "voice":
		p["duration"] = m.data.Sec
		err := file("voice", "voice.m4a")
		return "sendVoice", p, files, err
	case "video":
		p["duration"], p["width"], p["height"], p["supports_streaming"] = m.data.Sec, m.data.W, m.data.H, true
		err := file("video", "video.mp4")
		return "sendVideo", p, files, err
	case "location":
		p["latitude"], p["longitude"] = m.place.Lat, m.place.Lng
		if m.place.Name == "" {
			return "sendLocation", p, nil, nil
		}
		p["title"], p["address"] = m.place.Name, orThis(m.place.Address, m.place.Name)
		return "sendVenue", p, nil, nil
	case "card":
		// our cards arrive as their name and a link (HT15)
		name, err := a.teleOwnerName(ctx, a.DB, c.Owner, c.Lang)
		if err != nil {
			return "", nil, nil, err
		}
		p["text"] = name + "\n" + a.sysText(ctx, c.Lang, "sys.telegram.store_link") + "\n" + strings.TrimRight(a.PublicBaseURL, "/") + m.data.Path
		return "sendMessage", p, nil, nil
	}
	return "", nil, nil, ErrValidation("what to send")
}

// teleTrouble remembers the last thing that went wrong with a bot, for its
// owner and the back office: what Telegram said, never what was sent.
func (a *App) teleTrouble(ctx context.Context, botID int64, e *telegram.Error) {
	if _, err := a.DB.Exec(ctx, `UPDATE telegram_bots SET last_error=$2, last_error_at=now() WHERE id=$1`, botID, truncate(e.Error(), 300)); err != nil {
		log.Printf("telegram: bot %d: %v", botID, err)
	}
}

// teleBadToken: Telegram no longer takes the key (HT7): its owner made a new
// one, or deleted the bot. Nothing goes until it is connected again.
func (a *App) teleBadToken(ctx context.Context, b *teleBot) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE telegram_bots SET state='bad_token' WHERE id=$1 AND state IN ('on', 'paused') AND token_sealed=$2`, b.ID, b.sealed)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := teleFailWaiting(ctx, tx, b.ID, 0, "token"); err != nil {
			return err
		}
		return teleTell(ctx, tx, b.Owner, 0)
	})
}

// RetryTelegram sends again what did not go, or may not have.
func (a *App) RetryTelegram(ctx context.Context, o TelegramOwner, chatID, msgID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := teleChatOf(ctx, tx, o, chatID, true)
		if err != nil {
			return err
		}
		if err := a.teleMayWrite(ctx, tx, o, c); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE telegram_messages SET state='sending', why='', tries=0, tried_at=NULL
			WHERE id=$1 AND chat_id=$2 AND sender='me' AND state IN ('failed', 'unsure') AND recalled_at IS NULL AND file_state <> 'gone'`, msgID, chatID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET next_at=coalesce(next_at, now()) WHERE id=$1`, chatID); err != nil {
			return err
		}
		return teleTell(ctx, tx, o, chatID)
	})
}

// RecallTelegram takes a message back, in Telegram too (HT18). A store's is
// taken back by whoever wrote it, or by any (any: who sets the chat up).
func (a *App) RecallTelegram(ctx context.Context, o TelegramOwner, chatID, msgID int64, anyone bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := teleChatOf(ctx, tx, o, chatID, true)
		if err != nil {
			return err
		}
		var by, tgID int64
		var at time.Time
		var state string
		var tried *time.Time
		err = tx.QueryRow(ctx, `SELECT coalesce(by_user_id, 0), coalesce(tg_id, 0), sent_at, state, tried_at FROM telegram_messages
			WHERE id=$1 AND chat_id=$2 AND sender='me' AND recalled_at IS NULL AND NOT data ? 'auto' FOR UPDATE`, msgID, chatID).Scan(&by, &tgID, &at, &state, &tried)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if o.store() && by != o.UserID && !anyone {
			return Err(http.StatusForbidden, "FORBIDDEN", "someone else wrote this")
		}
		if time.Since(at) > teleRecallFor {
			return errTeleLate
		}
		// what has not gone yet does not go
		if _, err := tx.Exec(ctx, `UPDATE telegram_messages SET recalled_at=now(), state=CASE WHEN state='sending' AND tried_at IS NULL THEN 'failed' ELSE state END,
			why=CASE WHEN state='sending' AND tried_at IS NULL THEN 'recalled' ELSE why END WHERE id=$1`, msgID); err != nil {
			return err
		}
		if c.LastID == msgID {
			if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET last_kind='recalled', last_sealed=NULL WHERE id=$1`, chatID); err != nil {
				return err
			}
		}
		if tgID != 0 {
			if err := enqueue(ctx, tx, "telegram_delete", teleJob{ID: msgID}); err != nil {
				return err
			}
		}
		return teleTell(ctx, tx, o, chatID)
	})
}

// runTelegramDelete deletes a message that was taken back in Telegram.
func (a *App) runTelegramDelete(ctx context.Context, j teleJob) error {
	var botID, tgID, user int64
	err := a.DB.QueryRow(ctx, `SELECT c.bot_id, c.tg_user_id, coalesce(m.tg_id, 0) FROM telegram_messages m JOIN telegram_chats c ON c.id=m.chat_id
		WHERE m.id=$1 AND m.recalled_at IS NOT NULL`, j.ID).Scan(&botID, &user, &tgID)
	if isNoRows(err) || (err == nil && tgID == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := teleBotByID(ctx, a.DB, botID)
	if err != nil {
		return err
	}
	token, err := a.teleToken(ctx, b)
	if err != nil {
		return nil // disconnected since
	}
	call, cancel := context.WithTimeout(ctx, teleCallFor)
	defer cancel()
	err = a.tele().Call(call, token, "deleteMessage", map[string]any{"chat_id": user, "message_id": tgID}, nil)
	if e := telegram.AsError(err); e != nil && !e.Again() && !e.Unsure {
		return nil // gone already, or too old
	}
	return err
}
