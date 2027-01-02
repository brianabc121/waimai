package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/telegram"
)

// What Telegram says of a bot is taken in here (docs/TELEGRAM_DESIGN.md
// §5.2–5.4): whoever wrote, where they came from, what they wrote. Each is
// taken in once, however often it is said (telegram_updates), and only what
// one person writes to the bot: groups and channels are let be (HT5).

const (
	// telegram's messages are kept a word longer than ours may be written
	teleWordsMax = 4096
	// teleQuietAt: more than this a minute come in without a reminder (HT26);
	// beyond teleFloodAt they are not taken in at all
	teleQuietAt = 20
	teleFloodAt = 120
	// teleAutoAt: what the bot says by itself to one person in a minute; a
	// command sent again and again has no more answers
	teleAutoAt = 5
	// teleAwayEvery: how often someone is told that the owner is away
	teleAwayEvery = 24 * time.Hour
)

// teleChat is a row of telegram_chats.
type teleChat struct {
	ID, BotID                          int64
	Owner                              TelegramOwner
	TgID                               int64
	Name, Username, Lang, Remark, Came string
	Accepted, Greeted, AwayTold        *time.Time
	Blocked, Gone, Contact             *time.Time
	LinkedID, LastID, ReadID           int64
	LastAt                             *time.Time
	Unread                             int
}

const teleChatCols = `c.id, c.bot_id, coalesce(c.customer_id, 0), coalesce(c.branch_id, 0), c.tg_user_id, c.name, c.username, c.lang, c.remark, c.came_by,
	c.accepted_at, c.greeted_at, c.away_told_at, c.blocked_at, c.gone_at, c.contact_at, coalesce(c.linked_id, 0), c.last_id, c.read_id, c.last_at, c.unread`

func scanTeleChat(r pgx.Row) (*teleChat, error) {
	c := &teleChat{}
	err := r.Scan(&c.ID, &c.BotID, &c.Owner.CustomerID, &c.Owner.BranchID, &c.TgID, &c.Name, &c.Username, &c.Lang, &c.Remark, &c.Came,
		&c.Accepted, &c.Greeted, &c.AwayTold, &c.Blocked, &c.Gone, &c.Contact, &c.LinkedID, &c.LastID, &c.ReadID, &c.LastAt, &c.Unread)
	return c, err
}

// shown is the name the owner sees: their own for them, or the one in Telegram.
func (c *teleChat) shown() string {
	switch {
	case c.Remark != "":
		return c.Remark
	case c.Name != "":
		return c.Name
	case c.Username != "":
		return "@" + c.Username
	}
	return "Telegram"
}

// teleMsg is a message to write down.
type teleMsg struct {
	Sender, Kind string
	// Words are what somebody wrote, Private a place: both kept sealed
	Words   string
	Private map[string]any
	Data    map[string]any
	Lang    string
	Client  string
	By      int64
	Reply   int64
	TgID    int64
	State   string
	FileID  string
	// Making: a file of ours to be made before it goes
	Making bool
	// Quiet: not what the lists show (what the bot says by itself)
	Quiet bool
}

// teleWrite writes a message of a conversation and moves the conversation on.
func (a *App) teleWrite(ctx context.Context, tx pgx.Tx, c *teleChat, m teleMsg) (int64, error) {
	id, err := nextID(ctx, tx, "telegram_messages")
	if err != nil {
		return 0, err
	}
	var sealed []byte
	if m.Words != "" {
		if sealed, err = a.sealString(ctx, "chat", msgWhat("telegram_messages", id), m.Words); err != nil {
			return 0, err
		}
	}
	private, err := a.sealPrivate(ctx, privateWhat("telegram_messages", "data_sealed", id), m.Private)
	if err != nil {
		return 0, err
	}
	if m.Data == nil {
		m.Data = map[string]any{}
	}
	data, err := json.Marshal(m.Data)
	if err != nil {
		return 0, err
	}
	fileState := ""
	if m.FileID != "" || m.Making {
		fileState = "wait"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO telegram_messages (id, chat_id, sender, by_user_id, kind, sealed, data, data_sealed, lang, client_id, reply_to, tg_id,
			state, file_id, file_state, file_next, has_link)
		OVERRIDING SYSTEM VALUE VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,''),$11,$12,$13,$14,$15,CASE WHEN $15='wait' THEN now() END, $16)`,
		id, c.ID, m.Sender, nullID(m.By), m.Kind, sealed, data, private, m.Lang, m.Client, nullID(m.Reply), nullID(m.TgID), m.State, m.FileID, fileState, hasLink(m.Words)); err != nil {
		return 0, err
	}
	if m.State == "sending" && !m.Making {
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET next_at=coalesce(next_at, now()) WHERE id=$1`, c.ID); err != nil {
			return 0, err
		}
	}
	if m.Quiet {
		return id, nil
	}
	kind, words := m.Kind, m.Words
	if kind != "text" && kind != "other" {
		words = ""
	}
	_, last, err := a.keptLast(ctx, "telegram_chats", c.ID, "text", words)
	if err != nil {
		return 0, err
	}
	if words == "" {
		last = nil
	}
	in := m.Sender == "them"
	note, _ := m.Data["note"].(string) // which one, no words of anybody's
	_, err = tx.Exec(ctx, `UPDATE telegram_chats SET last_id=$2, last_kind=$3, last_sender=$4, last_text=$7, last_sealed=$5, last_at=now(),
			unread=CASE WHEN $6 THEN unread+1 ELSE 0 END, read_id=CASE WHEN $6 THEN read_id ELSE $2 END, marked_at=CASE WHEN $6 THEN marked_at END,
			ignored_at=CASE WHEN $6 THEN ignored_at END
		WHERE id=$1`, c.ID, id, kind, m.Sender, last, in, note)
	return id, err
}

// teleSay queues what the bot says by itself: a greeting, that it is away.
func (a *App) teleSay(ctx context.Context, tx pgx.Tx, c *teleChat, auto, words string) error {
	var lately int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT sent_at, data FROM telegram_messages WHERE chat_id=$1 ORDER BY id DESC LIMIT 20) x
		WHERE sent_at > now() - interval '1 minute' AND data ? 'auto'`, c.ID).Scan(&lately); err != nil || lately >= teleAutoAt {
		return err
	}
	_, err := a.teleWrite(ctx, tx, c, teleMsg{Sender: "me", Kind: "text", Words: words, Lang: c.Lang, Data: map[string]any{"auto": auto}, State: "sending", Quiet: true})
	return err
}

// TelegramHook takes in an update Telegram sent to a bot's address: the path
// and the secret both say that it is Telegram.
func (a *App) TelegramHook(ctx context.Context, key, secret string, body []byte) error {
	var id int64
	var want string
	err := a.DB.QueryRow(ctx, `SELECT id, hook_secret FROM telegram_bots WHERE hook_key=$1 AND state IN ('on', 'paused')`, key).Scan(&id, &want)
	if isNoRows(err) || (err == nil && !hmac.Equal([]byte(want), []byte(secret))) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var u telegram.Update
	if err := json.Unmarshal(body, &u); err != nil || u.ID == 0 {
		return ErrValidation("an update")
	}
	return a.TelegramUpdate(ctx, id, u)
}

// TelegramUpdate takes in one thing Telegram says of a bot, once.
func (a *App) TelegramUpdate(ctx context.Context, botID int64, u telegram.Update) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanTeleBot(tx.QueryRow(ctx, `SELECT `+teleBotCols+` FROM telegram_bots b WHERE b.id=$1 FOR SHARE`, botID))
		if isNoRows(err) {
			return nil
		}
		if err != nil || (b.State != "on" && b.State != "paused") {
			return err
		}
		// switched off by the platform: it waits at Telegram, for a day
		if _, on, err := teleOn(ctx, tx, b.Owner); err != nil {
			return err
		} else if !on {
			return errTeleOff
		}
		tag, err := tx.Exec(ctx, `INSERT INTO telegram_updates (bot_id, update_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, botID, u.ID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		switch {
		case u.Message != nil:
			return a.teleMessage(ctx, tx, b, u.Message)
		case u.Edited != nil:
			return a.teleEdited(ctx, tx, b, u.Edited)
		case u.MyMember != nil && u.MyMember.Chat.Private():
			return a.teleMember(ctx, tx, b, u.MyMember.From.ID, u.MyMember.New.Status)
		}
		return nil
	})
}

// teleMember: they stopped the bot, or let it write again.
func (a *App) teleMember(ctx context.Context, tx pgx.Tx, b *teleBot, tgID int64, status string) error {
	gone := status == "kicked" || status == "left"
	var id int64
	err := tx.QueryRow(ctx, `UPDATE telegram_chats SET gone_at=CASE WHEN $3 THEN coalesce(gone_at, now()) END WHERE bot_id=$1 AND tg_user_id=$2 RETURNING id`, b.ID, tgID, gone).Scan(&id)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if gone {
		if err := teleFailWaiting(ctx, tx, b.ID, id, "gone"); err != nil {
			return err
		}
	}
	return teleTell(ctx, tx, b.Owner, id)
}

// teleMessage takes in a message someone wrote to the bot.
func (a *App) teleMessage(ctx context.Context, tx pgx.Tx, b *teleBot, m *telegram.Message) error {
	if !m.Chat.Private() || m.From == nil || m.From.IsBot {
		return nil
	}
	word, rest, _ := strings.Cut(strings.TrimSpace(m.Text), " ")
	word, _, _ = strings.Cut(word, "@")
	// what we have of someone is theirs to delete, also when nothing else of
	// theirs comes in (HT22, /tg/privacy)
	forget := word == "/delete"
	var banned bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_bans WHERE tg_user_id=$1)`, m.From.ID).Scan(&banned); err != nil || banned && !forget {
		return err
	}
	lang := teleLang(m.From.Language)
	c, err := scanTeleChat(tx.QueryRow(ctx, `INSERT INTO telegram_chats AS c (bot_id, customer_id, branch_id, tg_user_id, name, username, lang)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (bot_id, tg_user_id) DO UPDATE SET name=EXCLUDED.name, username=EXCLUDED.username, lang=EXCLUDED.lang, gone_at=NULL
		RETURNING `+teleChatCols, b.ID, nullID(b.Owner.CustomerID), nullID(b.Owner.BranchID), m.From.ID, cleanName(m.From.Name()), cleanName(m.From.Username), lang))
	if err != nil {
		return err
	}
	if forget {
		return a.teleForget(ctx, tx, b, c)
	}
	if c.Blocked != nil {
		return nil // the owner wants none of it, and they are not told
	}
	if m.WriteAccess != nil && m.WriteAccess.Inviter != nil {
		// the owner asked them in, in Telegram
		if err := teleCame(ctx, tx, c, "invite", 0, ""); err != nil {
			return err
		}
		return a.teleGreet(ctx, tx, b, c)
	}
	switch word {
	case "/start":
		if err := a.teleStart(ctx, tx, b, c, strings.TrimSpace(rest)); err != nil {
			return err
		}
		return a.teleGreet(ctx, tx, b, c)
	case "/privacy":
		return a.teleSay(ctx, tx, c, "privacy", a.telePrivacyLine(ctx, tx, lang))
	}
	if b.State == "paused" {
		if c.AwayTold != nil && time.Since(*c.AwayTold) < teleAwayEvery {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET away_told_at=now() WHERE id=$1`, c.ID); err != nil {
			return err
		}
		return a.teleSay(ctx, tx, c, "away", a.sysTextIn(ctx, tx, lang, "sys.telegram.away"))
	}
	if err := a.teleGreet(ctx, tx, b, c); err != nil {
		return err
	}
	if c.Accepted == nil && b.Strangers == "chats" {
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET accepted_at=now() WHERE id=$1`, c.ID); err != nil {
			return err
		}
		now := time.Now()
		c.Accepted = &now
	}
	var lately int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT sent_at FROM telegram_messages WHERE chat_id=$1 AND sender='them' ORDER BY id DESC LIMIT $2) x
		WHERE sent_at > now() - interval '1 minute'`, c.ID, teleFloodAt).Scan(&lately); err != nil {
		return err
	}
	if lately >= teleFloodAt {
		return nil
	}
	in, ok := teleRead(m)
	if !ok {
		return nil
	}
	in.Lang, in.TgID = lang, m.ID
	if m.Reply != nil {
		err := tx.QueryRow(ctx, `SELECT id FROM telegram_messages WHERE chat_id=$1 AND tg_id=$2`, c.ID, m.Reply.ID).Scan(&in.Reply)
		if err != nil && !isNoRows(err) {
			return err
		}
	}
	if _, err := a.teleWrite(ctx, tx, c, in); err != nil {
		return err
	}
	// the first one nobody read yet rings, later ones ride on it; strangers
	// wait quietly (HT10)
	if c.Unread == 0 && c.Accepted != nil && lately < teleQuietAt {
		if err := enqueueAfter(ctx, tx, "telegram_alert", teleJob{ID: c.ID}, chatNudgeAfter); err != nil {
			return err
		}
	}
	return teleTell(ctx, tx, b.Owner, c.ID)
}

// teleJob names a conversation, or a message, in a job.
type teleJob struct {
	ID   int64  `json:"id"`
	Lang string `json:"lang,omitempty"`
}

// cleanName: a name of Telegram as a name here.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return firstRunes(strings.TrimSpace(s), 64)
}

// teleCame keeps how someone came, the first time it is known, and takes
// whoever was asked in out of the strangers (HT9).
func teleCame(ctx context.Context, tx pgx.Tx, c *teleChat, by string, link int64, remark string) error {
	if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET came_by=CASE WHEN came_by='self' THEN $2 ELSE came_by END, link_id=coalesce($3, link_id),
		remark=CASE WHEN remark='' THEN $4 ELSE remark END, accepted_at=coalesce(accepted_at, now()), ignored_at=NULL WHERE id=$1`, c.ID, by, nullID(link), remark); err != nil {
		return err
	}
	now := time.Now()
	c.Accepted = &now
	return nil
}

// teleStart is "/start" with a code: the link for anyone, or one for a
// person, which only the first to open it uses (HT23). Any other came by
// themselves.
func (a *App) teleStart(ctx context.Context, tx pgx.Tx, b *teleBot, c *teleChat, code string) error {
	if code == "" || len(code) > 64 {
		return nil
	}
	var id int64
	var once, open bool
	var remark string
	err := tx.QueryRow(ctx, `SELECT id, once, remark, used_at IS NULL AND coalesce(expires_at > now(), true) FROM telegram_links WHERE bot_id=$1 AND code=$2 FOR UPDATE`, b.ID, code).
		Scan(&id, &once, &remark, &open)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !once {
		return teleCame(ctx, tx, c, "link", 0, "")
	}
	if !open {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE telegram_links SET used_at=now(), used_by=$2 WHERE id=$1`, id, c.TgID); err != nil {
		return err
	}
	if err := teleCame(ctx, tx, c, "link", id, remark); err != nil {
		return err
	}
	return teleTell(ctx, tx, b.Owner, 0)
}

// teleGreet is the bot's first words to someone, once (HT21): the owner's
// greeting when it is on, and always what becomes of what they write.
func (a *App) teleGreet(ctx context.Context, tx pgx.Tx, b *teleBot, c *teleChat) error {
	if c.Greeted != nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET greeted_at=now() WHERE id=$1`, c.ID); err != nil {
		return err
	}
	now := time.Now()
	c.Greeted = &now
	s := a.telePrivacyLine(ctx, tx, c.Lang)
	if b.GreetingOn {
		hi, err := a.teleGreeting(ctx, tx, b, c.Lang)
		if err != nil {
			return err
		}
		s = hi + "\n\n" + s
	}
	return a.teleSay(ctx, tx, c, "greeting", s)
}

// teleForget is "/delete" (HT22): what they wrote and sent is deleted here,
// but for what was reported and not decided yet; both are told.
func (a *App) teleForget(ctx context.Context, tx pgx.Tx, b *teleBot, c *teleChat) error {
	const kept = ` AND NOT EXISTS (SELECT 1 FROM telegram_reports r WHERE r.chat_id=$1 AND r.closed_at IS NULL AND m.id = ANY(r.message_ids))`
	if _, err := tx.Exec(ctx, `DELETE FROM telegram_files f USING telegram_messages m WHERE f.chat_id=$1 AND m.chat_id=$1 AND m.sender='them' AND m.data->>'token'=f.token`+kept, c.ID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM telegram_messages m WHERE m.chat_id=$1 AND m.sender='them'`+kept, c.ID)
	if err != nil {
		return err
	}
	if err := a.teleSay(ctx, tx, c, "erased", a.sysTextIn(ctx, tx, c.Lang, "sys.telegram.erased")); err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if _, err := a.teleWrite(ctx, tx, c, teleMsg{Sender: "system", Kind: "note", Data: map[string]any{"note": "erased"}}); err != nil {
		return err
	}
	return teleTell(ctx, tx, b.Owner, c.ID)
}

// teleEdited follows what they changed of a message (HT14).
func (a *App) teleEdited(ctx context.Context, tx pgx.Tx, b *teleBot, m *telegram.Message) error {
	if !m.Chat.Private() || m.From == nil {
		return nil
	}
	var id, chat, last int64
	var kind string
	err := tx.QueryRow(ctx, `SELECT m.id, c.id, c.last_id, m.kind FROM telegram_messages m JOIN telegram_chats c ON c.id=m.chat_id
		WHERE c.bot_id=$1 AND c.tg_user_id=$2 AND c.blocked_at IS NULL AND m.tg_id=$3 AND m.sender='them' FOR UPDATE OF m, c`, b.ID, m.From.ID, m.ID).Scan(&id, &chat, &last, &kind)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	words := m.Text
	if kind != "text" {
		words = m.Caption
	}
	words = firstRunes(strings.ToValidUTF8(strings.ReplaceAll(words, "\x00", ""), ""), teleWordsMax)
	if kind == "location" || kind == "other" || (kind == "text" && words == "") {
		return nil
	}
	sealed, err := a.sealString(ctx, "chat", msgWhat("telegram_messages", id), words)
	if err != nil {
		return err
	}
	if words == "" {
		sealed = nil
	}
	if _, err := tx.Exec(ctx, `UPDATE telegram_messages SET sealed=$2, has_link=$3, tr='{}', edited_at=now() WHERE id=$1`, id, sealed, hasLink(words)); err != nil {
		return err
	}
	if last == id && kind == "text" {
		_, keep, err := a.keptLast(ctx, "telegram_chats", chat, "text", words)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET last_sealed=$2 WHERE id=$1`, chat, keep); err != nil {
			return err
		}
	}
	return teleTell(ctx, tx, b.Owner, chat)
}

// teleRead turns a message of Telegram into one of ours (HT13, HT14). What
// cannot be shown here says what it is.
func teleRead(m *telegram.Message) (teleMsg, bool) {
	words := func(s string) string {
		return firstRunes(strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), ""), teleWordsMax)
	}
	out := teleMsg{Sender: "them", Kind: "text", Data: map[string]any{}}
	file := func(kind string, f *telegram.FileRef) (teleMsg, bool) {
		out.Kind, out.Words = kind, words(m.Caption)
		if f.Duration > 0 {
			out.Data["sec"] = f.Duration
		}
		if f.Width > 0 && f.Height > 0 {
			out.Data["w"], out.Data["h"] = f.Width, f.Height
		}
		if f.Size > telegram.MaxDownload {
			// a bot is not given more than 20 MB (HT17)
			out.Data["why"] = "large"
			return out, true
		}
		out.FileID = f.FileID
		return out, true
	}
	other := func(what, name string) (teleMsg, bool) {
		out.Kind, out.Words = "other", words(name)
		out.Data["type"] = what
		return out, true
	}
	switch {
	case m.Text != "":
		out.Words = words(m.Text)
		return out, strings.TrimSpace(out.Words) != ""
	case len(m.Photo) > 0:
		// the largest copy Telegram made
		best := &m.Photo[0]
		for i := range m.Photo {
			if p := &m.Photo[i]; p.Width*p.Height > best.Width*best.Height && p.Size <= telegram.MaxDownload {
				best = p
			}
		}
		return file("image", best)
	case m.Voice != nil:
		return file("voice", m.Voice)
	case m.Video != nil:
		return file("video", m.Video)
	case m.VideoNote != nil:
		out.Data["round"] = true
		return file("video", m.VideoNote)
	case m.Animation != nil:
		return file("video", m.Animation)
	case m.Sticker != nil:
		if m.Sticker.Animated || m.Sticker.IsVideo {
			out.Words = words(orThis(m.Sticker.Emoji, "🙂"))
			return out, true
		}
		out.Data["sticker"] = true
		if m.Sticker.Emoji != "" {
			out.Data["emoji"] = m.Sticker.Emoji
		}
		return file("image", m.Sticker)
	case m.Audio != nil:
		return other("audio", orThis(m.Audio.Title, m.Audio.Name))
	case m.Document != nil:
		if strings.HasPrefix(m.Document.Mime, "image/") && m.Document.Mime != "image/svg+xml" && m.Document.Size <= telegram.MaxDownload {
			return file("image", m.Document)
		}
		return other("file", m.Document.Name)
	case m.Location != nil:
		out.Kind = "location"
		out.Private = map[string]any{"lat": m.Location.Lat, "lng": m.Location.Lng}
		if m.Venue != nil {
			out.Private["name"], out.Private["address"] = words(m.Venue.Title), words(m.Venue.Address)
		}
		return out, true
	case m.Contact != nil:
		return other("contact", strings.TrimSpace(m.Contact.FirstName+" "+m.Contact.LastName+" "+m.Contact.Phone))
	case m.Dice != nil:
		out.Words = words(m.Dice.Emoji) + " " + strconv.Itoa(m.Dice.Value)
		return out, true
	case m.Poll != nil:
		return other("poll", m.Poll.Question)
	case m.ManagedBot != nil:
		return out, false
	}
	return other("unknown", "")
}

// ---- the files they sent ----

const teleFilePath = "/api/v1/tg-files/"

// keepTeleFile keeps a file of a conversation, sealed as the others' (file_seal.go).
func (a *App) keepTeleFile(ctx context.Context, c *teleChat, sender, kind, mime string, data, still []byte, sec, w, h int, used bool) (string, error) {
	token := hex.EncodeToString(randomBytes(16))
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return "", err
	}
	by := UploadActor{Type: "customer", ID: c.Owner.CustomerID}
	if c.Owner.store() {
		by = UploadActor{Type: "staff", ID: c.Owner.UserID}
	}
	var p keptPicture
	if kind == "image" {
		got, err := a.keepChatPicture(ctx, k, "chat", Upload{Data: data, By: by}, 0, "telegram_files", token)
		if err != nil {
			return "", err
		}
		p = *got
	} else {
		got, err := a.keepChatFile(ctx, k, "chat_"+kind, Upload{Data: data, By: by}, 0, fileWhat("telegram_files", "file", token))
		if err != nil {
			return "", err
		}
		p.File = *got
		if len(still) > 0 {
			s, err := a.keepChatFile(ctx, k, "chat_"+kind, Upload{Data: still, By: by}, 0, fileWhat("telegram_files", "small", token))
			if err != nil {
				return "", err
			}
			p.Small = *s
		}
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO telegram_files (token, chat_id, sender, kind, mime, size, sec, width, height, content, object, small, small_object, sealed_key, used)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, token, c.ID, sender, kind, mime, len(data), sec, w, h, p.File.Data, p.File.Object, p.Small.Data, p.Small.Object, k.id, used)
	return token, err
}

// teleFilesDue fetches the files of messages that came without theirs yet,
// and makes the videos that are to go out (telegram_out.go); what it did.
func (a *App) teleFilesDue(ctx context.Context) (int, error) {
	n := 0
	for ctx.Err() == nil && n < 20 {
		var id int64
		err := a.DB.QueryRow(ctx, `UPDATE telegram_messages SET file_next=now() + interval '5 minutes', file_tries=file_tries+1
			WHERE id = (SELECT id FROM telegram_messages WHERE file_state='wait' AND file_next <= now() ORDER BY file_next LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id`).Scan(&id)
		if isNoRows(err) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if err := a.teleFile(ctx, id); err != nil {
			return n, err
		}
		n++
	}
	return n, ctx.Err()
}

func (a *App) teleFile(ctx context.Context, id int64) error {
	var chatID int64
	var tries int
	var sender, kind, fileID string
	var data []byte
	err := a.DB.QueryRow(ctx, `SELECT chat_id, sender, kind, file_id, file_tries, data FROM telegram_messages WHERE id=$1`, id).Scan(&chatID, &sender, &kind, &fileID, &tries, &data)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	c, err := scanTeleChat(a.DB.QueryRow(ctx, `SELECT `+teleChatCols+` FROM telegram_chats c WHERE c.id=$1`, chatID))
	if err != nil {
		return err
	}
	var token, why string
	var again bool
	set := map[string]any{}
	if sender == "them" {
		token, set, why, again = a.teleFetch(ctx, c, kind, fileID)
	} else {
		token, set, why, again = a.teleMake(ctx, c, id, data)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if again && tries < 5 {
		_, err := a.DB.Exec(ctx, `UPDATE telegram_messages SET file_next=now() + make_interval(secs => $2) WHERE id=$1`, id, 5*tries*tries)
		return err
	}
	state := ""
	if why != "" {
		state, set = "gone", map[string]any{"why": why}
	} else {
		set["token"] = token
	}
	b, err := json.Marshal(set)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE telegram_messages SET file_state=$2, file_id='', file_next=NULL, data=(data - 'raw') || $3::jsonb,
			state=CASE WHEN sender='me' AND $2='gone' THEN 'failed' ELSE state END, why=CASE WHEN sender='me' AND $2='gone' THEN $4 ELSE why END WHERE id=$1`, id, state, b, why)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			// deleted while its file was on the way: that goes too
			_, err := tx.Exec(ctx, `DELETE FROM telegram_files WHERE token=$1`, token)
			return err
		}
		if sender == "me" {
			if _, err := tx.Exec(ctx, `UPDATE telegram_chats SET next_at=coalesce(next_at, now()) WHERE id=$1`, chatID); err != nil {
				return err
			}
		}
		return teleTell(ctx, tx, c.Owner, chatID)
	})
}

// teleFetch fetches a file from Telegram and makes of it what every phone
// shows: a JPEG, an M4A, an MP4.
func (a *App) teleFetch(ctx context.Context, c *teleChat, kind, fileID string) (token string, set map[string]any, why string, again bool) {
	b, err := teleBotByID(ctx, a.DB, c.BotID)
	if err != nil {
		return "", nil, "gone", true
	}
	key, err := a.teleToken(ctx, b)
	if err != nil {
		return "", nil, "gone", false
	}
	get, cancel := context.WithTimeout(ctx, 2*time.Minute)
	raw, err := a.tele().Download(get, key, fileID)
	cancel()
	if err != nil {
		e := telegram.AsError(err)
		if e != nil && e.TooLarge() {
			return "", nil, "large", false
		}
		return "", nil, "gone", e == nil || e.Code == 0 || e.Code == http.StatusTooManyRequests || e.Code >= 500
	}
	return a.teleKeep(ctx, c, "them", kind, raw)
}

// teleKeep makes and keeps a file of either side.
func (a *App) teleKeep(ctx context.Context, c *teleChat, sender, kind string, raw []byte) (token string, set map[string]any, why string, again bool) {
	bad := func(err error) (string, map[string]any, string, bool) {
		if e := media.AsError(err); e != nil {
			if e.Code == media.CodeLong || e.Code == media.CodeBig {
				return "", nil, "large", false
			}
			return "", nil, "unreadable", false
		}
		return "", nil, "unreadable", true
	}
	var err error
	switch kind {
	case "image":
		pic, e := a.media.Picture(ctx, raw)
		if e != nil {
			return bad(e)
		}
		token, err = a.keepTeleFile(ctx, c, sender, kind, "image/jpeg", pic.Data, nil, 0, pic.W, pic.H, true)
		set = map[string]any{"w": pic.W, "h": pic.H}
	case "voice":
		rec, e := a.media.Transcode(ctx, "voice_long", raw)
		if e != nil {
			return bad(e)
		}
		token, err = a.keepTeleFile(ctx, c, sender, kind, "audio/mp4", rec.Content, nil, rec.Seconds, 0, 0, true)
		set = map[string]any{"sec": rec.Seconds}
	case "video":
		v, e := a.media.Video(ctx, bytes.NewReader(raw), teleVideoSec)
		if e != nil {
			return bad(e)
		}
		defer v.Done()
		if v.Size > telegram.MaxUpload {
			return "", nil, "large", false
		}
		out, e := io.ReadAll(v.File)
		if e != nil {
			return bad(e)
		}
		token, err = a.keepTeleFile(ctx, c, sender, kind, "video/mp4", out, v.Poster, v.Seconds, v.Width, v.Height, true)
		set = map[string]any{"sec": v.Seconds, "w": v.Width, "h": v.Height}
	default:
		return "", nil, "unreadable", false
	}
	if err != nil {
		return "", nil, "unreadable", true
	}
	return token, set, "", false
}
