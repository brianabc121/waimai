package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/telegram"
)

// A bot with a tap (docs/TELEGRAM_DESIGN.md HT2): the platform has a bot of
// its own ("河马助手", with bot management turned on in BotFather). A page
// gives a link with a code that is good once, for ten minutes; whoever opens
// it in Telegram gets a button that makes a bot, theirs, which the
// platform's may ask the key of. So nobody copies a key.

var teleManagerKinds = []string{"message", "managed_bot"}

// TelegramSetup is the way from our page to the bot and back.
type TelegramSetup struct {
	Code    string    `json:"code"`
	URL     string    `json:"url,omitempty"`
	State   string    `json:"state"` // new, opened, done, failed, over
	Why     string    `json:"why,omitempty"`
	Expires time.Time `json:"expires_at"`
}

const teleManagerWhat = "telegram_settings.manager"

func (a *App) teleManagerToken(ctx context.Context) (string, *teleSwitches, error) {
	s, err := teleSettings(ctx, a.DB)
	if err != nil {
		return "", nil, err
	}
	if len(s.manager) == 0 {
		return "", s, errTeleNoManager
	}
	t, err := a.openString(ctx, teleManagerWhat, s.manager)
	return t, s, err
}

// StartTelegramSetup makes the code and the link.
func (a *App) StartTelegramSetup(ctx context.Context, o TelegramOwner, lang string) (*TelegramSetup, error) {
	s, on, err := teleOn(ctx, a.DB, o)
	if err != nil {
		return nil, err
	}
	switch {
	case !on:
		return nil, errTeleOff
	case len(s.manager) == 0:
		return nil, errTeleNoManager
	}
	b, err := ownerBot(ctx, a.DB, o, true, false)
	if err != nil {
		return nil, err
	}
	if b != nil && (b.StopNote != "" || b.State == "stopped") {
		return nil, errTeleStopped
	}
	if b != nil && b.State != "off" && b.State != "bad_token" {
		return nil, errTeleHave
	}
	name, username, err := a.teleSuggest(ctx, o, lang)
	if err != nil {
		return nil, err
	}
	out := &TelegramSetup{Code: teleCode(12), State: "new", Expires: time.Now().Add(teleSetupFor)}
	out.URL = teleMe(s.Manager) + "?start=s_" + out.Code
	return out, a.inTx(ctx, func(tx pgx.Tx) error {
		// a new code ends the one before
		if _, err := tx.Exec(ctx, `DELETE FROM telegram_setups WHERE `+o.col()+`=$1 AND state IN ('new', 'opened')`, o.id()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO telegram_setups (code, `+o.col()+`, user_id, bot_name, bot_username, expires_at) VALUES ($1,$2,$3,$4,$5,$6)`,
			out.Code, o.id(), nullID(o.UserID), name, username, out.Expires)
		return err
	})
}

// TelegramSetupOf is how far it is; the page asks while it is open.
func (a *App) TelegramSetupOf(ctx context.Context, o TelegramOwner, code string) (*TelegramSetup, error) {
	out := &TelegramSetup{Code: code}
	err := a.DB.QueryRow(ctx, `SELECT state, why, expires_at FROM telegram_setups WHERE code=$1 AND `+o.col()+`=$2`, code, o.id()).Scan(&out.State, &out.Why, &out.Expires)
	if isNoRows(err) {
		return nil, errTeleSetupGone
	}
	if (out.State == "new" || out.State == "opened") && time.Now().After(out.Expires) {
		out.State = "over"
	}
	return out, err
}

// SetTelegramManager saves the platform's bot; "" takes it off.
func (a *App) SetTelegramManager(ctx context.Context, actor AdminActor, pasted string) error {
	if strings.TrimSpace(pasted) == "" {
		return a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE telegram_settings SET manager_bot_id=0, manager_username='', manager_sealed=NULL, manager_error='', manager_poll_by='', manager_poll_until=NULL,
				hook_base='', updated_at=now()`); err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "telegram.manager_off", "settings", 0, nil)
		})
	}
	token, _, ok := telegram.ParseToken(pasted)
	if !ok {
		return errTeleToken
	}
	me, _, err := a.teleLook(ctx, token)
	if err != nil {
		return err
	}
	if !me.CanManageBots {
		return Err(422, "TG_NO_MANAGE", "turn on bot management for it in BotFather first")
	}
	var used bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_bots WHERE bot_user_id=$1 AND state <> 'off')`, me.ID).Scan(&used); err != nil {
		return err
	}
	if used {
		return errTeleTaken
	}
	sealed, err := a.sealString(ctx, "settings", teleManagerWhat, token)
	if err != nil {
		return err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE telegram_settings SET manager_bot_id=$1, manager_username=$2, manager_sealed=$3, manager_error='', manager_poll_by='', manager_poll_until=NULL,
			manager_update_id=CASE WHEN manager_bot_id=$1 THEN manager_update_id ELSE 0 END, hook_base='', updated_at=now()`, me.ID, me.Username, sealed); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "telegram.manager", "settings", 0, map[string]any{"bot": me.Username})
	}); err != nil {
		return err
	}
	if err := a.teleManagerReceive(ctx, token); err != nil {
		log.Printf("telegram: the platform's bot: %v", err)
	}
	return nil
}

func (a *App) teleManagerReceive(ctx context.Context, token string) error {
	call, cancel := context.WithTimeout(ctx, teleCallFor)
	defer cancel()
	base := a.teleHookBase()
	var err error
	if base == "" {
		err = a.tele().Call(call, token, "deleteWebhook", nil, nil)
	} else {
		err = a.tele().Call(call, token, "setWebhook", map[string]any{"url": base + "manager", "secret_token": a.teleManagerSecret(token), "allowed_updates": teleManagerKinds}, nil)
	}
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `UPDATE telegram_settings SET hook_base=$1`, orThis(base, "-"))
	return err
}

// teleManagerHook tells Telegram the address of the platform's bot when it
// does not have it.
func (a *App) teleManagerHook(ctx context.Context) error {
	var due bool
	if err := a.DB.QueryRow(ctx, `SELECT manager_sealed IS NOT NULL AND manager_error='' AND hook_base <> $1 FROM telegram_settings`, a.teleHookBase()).Scan(&due); err != nil || !due {
		return err
	}
	token, _, err := a.teleManagerToken(ctx)
	if err != nil {
		return err
	}
	return a.teleManagerFailed(ctx, a.teleManagerReceive(ctx, token))
}

// teleManagerSecret is the word Telegram sends along with what the
// platform's bot hears: made of its key, so that it needs no place of its own.
func (a *App) teleManagerSecret(token string) string {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("telegram manager:" + token))
	return hex.EncodeToString(m.Sum(nil))
}

// TelegramManagerHook takes in what Telegram sent to the address of the platform's bot.
func (a *App) TelegramManagerHook(ctx context.Context, secret string, body []byte) error {
	token, _, err := a.teleManagerToken(ctx)
	if err != nil || !hmac.Equal([]byte(a.teleManagerSecret(token)), []byte(secret)) {
		return ErrNotFound
	}
	var u telegram.Update
	if err := json.Unmarshal(body, &u); err != nil {
		return ErrValidation("an update")
	}
	return a.teleManagerUpdate(ctx, token, u)
}

// teleManagerPoll asks for what the platform's bot hears, as telePoll.
func (w *Worker) teleManagerPoll(ctx context.Context) {
	a, failed := w.app, 0
	for ctx.Err() == nil {
		tag, err := a.DB.Exec(ctx, `UPDATE telegram_settings SET manager_poll_by=$1, manager_poll_until=now() + make_interval(secs => $2)
			WHERE manager_sealed IS NOT NULL AND manager_error='' AND (manager_poll_by=$1 OR manager_poll_until IS NULL OR manager_poll_until < now())`, w.instance, telePollClaim.Seconds())
		if err != nil || tag.RowsAffected() == 0 {
			return
		}
		if err := a.teleManagerOnce(ctx, telePollFor); err != nil && ctx.Err() == nil {
			failed++
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(min(failed*failed, 30)) * time.Second):
			}
			continue
		}
		failed = 0
	}
	_, _ = a.DB.Exec(context.WithoutCancel(ctx), `UPDATE telegram_settings SET manager_poll_by='', manager_poll_until=NULL WHERE manager_poll_by=$1`, w.instance)
}

func (a *App) teleManagerOnce(ctx context.Context, wait time.Duration) error {
	token, _, err := a.teleManagerToken(ctx)
	if err != nil {
		return err
	}
	var at int64
	var hook string
	if err := a.DB.QueryRow(ctx, `SELECT manager_update_id, hook_base FROM telegram_settings`).Scan(&at, &hook); err != nil {
		return err
	}
	if hook != "-" {
		if err := a.teleManagerReceive(ctx, token); err != nil {
			return a.teleManagerFailed(ctx, err)
		}
	}
	var list []telegram.Update
	call, cancel := context.WithTimeout(ctx, wait+15*time.Second)
	err = a.tele().Call(call, token, "getUpdates", telePollFrom(at, wait, teleManagerKinds), &list)
	cancel()
	if err != nil {
		return a.teleManagerFailed(ctx, err)
	}
	next := int64(0)
	for _, u := range list {
		if err := a.teleManagerUpdate(ctx, token, u); err != nil {
			log.Printf("telegram: the platform's bot: %v", err)
		}
		next = u.ID
	}
	if next == at {
		return nil
	}
	_, err = a.DB.Exec(ctx, `UPDATE telegram_settings SET manager_update_id=$1`, next)
	return err
}

func (a *App) teleManagerFailed(ctx context.Context, err error) error {
	if e := telegram.AsError(err); e != nil && e.BadToken() {
		_, _ = a.DB.Exec(ctx, `UPDATE telegram_settings SET manager_error='bad_token'`)
	}
	return err
}

// teleManagerUpdate: someone came with a code, or made their bot.
func (a *App) teleManagerUpdate(ctx context.Context, token string, u telegram.Update) error {
	say := func(to int64, lang, key string, markup any) error {
		p := map[string]any{"chat_id": to, "text": a.sysText(ctx, lang, "sys.telegram."+key)}
		if markup != nil {
			p["reply_markup"] = markup
		}
		call, cancel := context.WithTimeout(ctx, teleCallFor)
		defer cancel()
		return a.tele().Call(call, token, "sendMessage", p, nil)
	}
	gone := map[string]any{"remove_keyboard": true}
	if m := u.Message; m != nil && m.Chat.Private() && m.From != nil && !m.From.IsBot {
		lang := teleLang(m.From.Language)
		word, code, _ := strings.Cut(strings.TrimSpace(m.Text), " ")
		if word == "/privacy" {
			return say(m.From.ID, lang, "manager_privacy", nil)
		}
		if m.ManagedBot != nil {
			return nil // said by managed_bot too
		}
		code, ok := strings.CutPrefix(strings.TrimSpace(code), "s_")
		if word != "/start" || !ok {
			return say(m.From.ID, lang, "manager_hello", nil)
		}
		var name, username string
		err := a.DB.QueryRow(ctx, `UPDATE telegram_setups SET tg_user_id=$2, state='opened' WHERE code=$1 AND expires_at > now() AND (state='new' OR (state='opened' AND tg_user_id=$2))
			RETURNING bot_name, bot_username`, code, m.From.ID).Scan(&name, &username)
		if isNoRows(err) {
			return say(m.From.ID, lang, "manager_over", gone)
		}
		if err != nil {
			return err
		}
		return say(m.From.ID, lang, "manager_make", map[string]any{"resize_keyboard": true, "one_time_keyboard": true, "keyboard": [][]map[string]any{{{
			"text":                a.sysText(ctx, lang, "sys.telegram.manager_button"),
			"request_managed_bot": map[string]any{"request_id": 1, "suggested_name": name, "suggested_username": username}}}}})
	}
	if u.ManagedBot == nil {
		return nil
	}
	who, bot := u.ManagedBot.User, u.ManagedBot.Bot
	lang := teleLang(who.Language)
	var key string
	call, cancel := context.WithTimeout(ctx, teleCallFor)
	err := a.tele().Call(call, token, "getManagedBotToken", map[string]any{"user_id": bot.ID}, &key)
	cancel()
	if err != nil {
		return err
	}
	// one that is connected already has a new key
	if b, err := scanTeleBot(a.DB.QueryRow(ctx, `SELECT `+teleBotCols+` FROM telegram_bots b WHERE b.bot_user_id=$1 AND b.state <> 'off'`, bot.ID)); err == nil {
		sealed, err := a.sealString(ctx, "settings", teleTokenWhat(b.ID), key)
		if err != nil {
			return err
		}
		if _, err := a.DB.Exec(ctx, `UPDATE telegram_bots SET token_sealed=$2, hook_at='', poll_until=NULL, state=CASE WHEN state='bad_token' THEN 'on' ELSE state END WHERE id=$1`, b.ID, sealed); err != nil {
			return err
		}
		return teleTell(ctx, a.DB, b.Owner, 0)
	} else if !isNoRows(err) {
		return err
	}
	var o TelegramOwner
	var code string
	err = a.DB.QueryRow(ctx, `SELECT code, coalesce(customer_id, 0), coalesce(branch_id, 0), coalesce(user_id, 0) FROM telegram_setups
		WHERE tg_user_id=$1 AND state='opened' AND expires_at > now() - interval '5 minutes' ORDER BY created_at DESC LIMIT 1`, who.ID).Scan(&code, &o.CustomerID, &o.BranchID, &o.UserID)
	if isNoRows(err) {
		return say(who.ID, lang, "manager_over", gone)
	}
	if err != nil {
		return err
	}
	me, _, err := a.teleLook(ctx, key)
	if err == nil {
		err = a.connectTelegram(ctx, o, key, me, "managed")
	}
	state, why, line := "done", "", "manager_done"
	if err != nil {
		state, why, line = "failed", "TG_UNREACHABLE", "manager_failed"
		if e, ok := err.(*Error); ok {
			why = e.Code
		} else {
			log.Printf("telegram: a bot made with a tap: %v", err)
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE telegram_setups SET state=$2, why=$3 WHERE code=$1`, code, state, why); err != nil {
		return err
	}
	if err := teleTell(ctx, a.DB, o, 0); err != nil {
		return err
	}
	return say(who.ID, lang, line, gone)
}
