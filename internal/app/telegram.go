package app

import (
	"context"
	"encoding/hex"

	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/telegram"
)

// A customer, or a store, connects a Telegram bot of their own
// (docs/TELEGRAM_DESIGN.md): what Telegram users write to it comes into our
// conversations, and answers go out through it. This file is the bot, its
// settings and its links; telegram_in.go takes in what Telegram says,
// telegram_out.go sends, telegram_chats.go is the conversations as the pages
// show them, telegram_run.go the worker's lane, telegram_manager.go the
// platform's bot that makes the others, telegram_admin.go the back office.
//
// The conversations have tables of their own (telegram_…), beside those of
// two people who both have accounts here (deal_threads): the other side is no
// customer of ours, has not read, is not online, and cannot be reported to
// the community's rules. The tables tg_… are the ads'.

// TelegramOwner is whose bot it is: a customer, or a store, with the member
// of its staff who acts.
type TelegramOwner struct {
	CustomerID, BranchID, UserID int64
}

func (o TelegramOwner) store() bool { return o.BranchID != 0 }

func (o TelegramOwner) id() int64 {
	if o.store() {
		return o.BranchID
	}
	return o.CustomerID
}

// col is the column that names the owner in the tables.
func (o TelegramOwner) col() string {
	if o.store() {
		return "branch_id"
	}
	return "customer_id"
}

const (
	teleGreetingMax = 300
	teleRemarkMax   = 20
	// teleLinkDays is how long a link for one person is good (HT23).
	teleLinkDays = 7
	// teleLinksOpen: how many of them may wait at once
	teleLinksOpen = 50
	teleSetupFor  = 10 * time.Minute
	teleCallFor   = 20 * time.Second
)

var (
	errTeleOff        = Err(http.StatusForbidden, "TG_OFF", "Telegram is switched off here")
	errTeleNone       = Err(http.StatusNotFound, "TG_NO_BOT", "no bot is connected")
	errTeleToken      = Err(http.StatusUnprocessableEntity, "TG_BAD_TOKEN", "Telegram does not know this key")
	errTeleTaken      = Err(http.StatusConflict, "TG_BOT_TAKEN", "this bot is connected to another account")
	errTeleHave       = Err(http.StatusConflict, "TG_HAVE_BOT", "disconnect the other bot first")
	errTeleElsewhere  = Err(http.StatusConflict, "TG_BOT_ELSEWHERE", "this bot is used by another system")
	errTeleStopped    = Err(http.StatusForbidden, "TG_STOPPED", "the platform stopped this")
	errTeleNoManager  = Err(http.StatusConflict, "TG_NO_MANAGER", "making a bot with a tap is not set up")
	errTeleReach      = Err(http.StatusBadGateway, "TG_UNREACHABLE", "Telegram does not answer now")
	errTeleSetupGone  = Err(http.StatusNotFound, "TG_SETUP_GONE", "the code is used or over")
	errTeleLinksFull  = Err(http.StatusConflict, "TG_LINKS_FULL", "too many links wait already")
	errTeleNotOnWhile = Err(http.StatusConflict, "TG_BOT_OFF", "the bot is not connected now")
)

// telegramHold keeps the client, whose connections are used again.
type telegramHold struct {
	mu sync.Mutex
	c  *telegram.Client
}

// tele is the client of the Bot API: of Telegram itself, or what a test set.
func (a *App) tele() *telegram.Client {
	a.telegram.mu.Lock()
	defer a.telegram.mu.Unlock()
	if a.telegram.c == nil || a.telegram.c.Base != strings.TrimRight(orThis(a.TelegramAPI, telegram.Host), "/") {
		a.telegram.c = telegram.New(a.TelegramAPI)
	}
	return a.telegram.c
}

func orThis(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// teleBot is a row of telegram_bots.
type teleBot struct {
	ID                              int64
	Owner                           TelegramOwner
	UserID                          int64 // the bot's number in Telegram
	Username, Name, MadeBy, State   string
	StopNote, Greeting, Strangers   string
	GreetingOn                      bool
	UpdateID                        int64
	HookKey, HookSecret, HookAt     string
	LastError                       string
	HoldUntil, LastErrorAt, HeardAt *time.Time
	CreatedAt                       time.Time
	sealed                          []byte
}

const teleBotCols = `b.id, coalesce(b.customer_id, 0), coalesce(b.branch_id, 0), b.bot_user_id, b.username, b.name, b.made_by, b.state, b.stop_note,
	b.greeting, b.strangers, b.greeting_on, b.update_id, b.hook_key, b.hook_secret, b.hook_at, b.last_error, b.hold_until, b.last_error_at,
	b.heard_at, b.created_at, b.token_sealed`

func scanTeleBot(r pgx.Row) (*teleBot, error) {
	b := &teleBot{}
	err := r.Scan(&b.ID, &b.Owner.CustomerID, &b.Owner.BranchID, &b.UserID, &b.Username, &b.Name, &b.MadeBy, &b.State, &b.StopNote,
		&b.Greeting, &b.Strangers, &b.GreetingOn, &b.UpdateID, &b.HookKey, &b.HookSecret, &b.HookAt, &b.LastError, &b.HoldUntil, &b.LastErrorAt,
		&b.HeardAt, &b.CreatedAt, &b.sealed)
	return b, err
}

// ownerBot is the bot an account has, nil when it has none; the last one it
// had counts only with off.
func ownerBot(ctx context.Context, q Querier, o TelegramOwner, off, lock bool) (*teleBot, error) {
	where, tail := ` AND b.state <> 'off'`, ``
	if off {
		where = ``
	}
	if lock {
		tail = ` FOR UPDATE`
	}
	b, err := scanTeleBot(q.QueryRow(ctx, `SELECT `+teleBotCols+` FROM telegram_bots b WHERE b.`+o.col()+`=$1`+where+`
		ORDER BY b.state = 'off', b.id DESC LIMIT 1`+tail, o.id()))
	if isNoRows(err) {
		return nil, nil
	}
	return b, err
}

func teleBotByID(ctx context.Context, q Querier, id int64) (*teleBot, error) {
	b, err := scanTeleBot(q.QueryRow(ctx, `SELECT `+teleBotCols+` FROM telegram_bots b WHERE b.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return b, err
}

func teleTokenWhat(id int64) string { return "telegram_bots.token:" + strconv.FormatInt(id, 10) }

// token opens the bot's key, for a request to Telegram and nothing else.
func (a *App) teleToken(ctx context.Context, b *teleBot) (string, error) {
	if len(b.sealed) == 0 {
		return "", errTeleNotOnWhile
	}
	return a.openString(ctx, teleTokenWhat(b.ID), b.sealed)
}

// ---- where it is on ----

type teleSwitches struct {
	Customers, Stores bool
	CountriesOff      []string
	ManagerID         int64
	Manager           string
	manager           []byte
}

func teleSettings(ctx context.Context, q Querier) (*teleSwitches, error) {
	s := &teleSwitches{}
	err := q.QueryRow(ctx, `SELECT customers_on, stores_on, countries_off, manager_bot_id, manager_username, manager_sealed FROM telegram_settings`).
		Scan(&s.Customers, &s.Stores, &s.CountriesOff, &s.ManagerID, &s.Manager, &s.manager)
	return s, err
}

// teleCountry is where an account is: a store's own, a customer's by their number.
func teleCountry(ctx context.Context, q Querier, o TelegramOwner) (string, error) {
	var s string
	if o.store() {
		err := q.QueryRow(ctx, `SELECT upper(country_code) FROM branches WHERE id=$1 AND deleted_at IS NULL`, o.BranchID).Scan(&s)
		if isNoRows(err) {
			return "", ErrNotFound
		}
		return s, err
	}
	err := q.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1 AND closed_at IS NULL`, o.CustomerID).Scan(&s)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return phoneCountry(s), err
}

func (s *teleSwitches) on(o TelegramOwner, country string) bool {
	on := s.Customers
	if o.store() {
		on = s.Stores
	}
	return on && !slices.Contains(s.CountriesOff, country)
}

// teleOn says whether an account may use it now (HT27).
func teleOn(ctx context.Context, q Querier, o TelegramOwner) (*teleSwitches, bool, error) {
	s, err := teleSettings(ctx, q)
	if err != nil {
		return nil, false, err
	}
	cc, err := teleCountry(ctx, q, o)
	if err != nil {
		return nil, false, err
	}
	return s, s.on(o, cc), nil
}

// ---- the settings page ----

// TelegramBot is a bot as its owner's page shows it: never its key.
type TelegramBot struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	MadeBy   string `json:"made_by"`
	State    string `json:"state"`
	// Trouble: the last try to reach Telegram failed
	Trouble    bool       `json:"trouble,omitempty"`
	GreetingOn bool       `json:"greeting_on"`
	Greeting   string     `json:"greeting"`
	Strangers  string     `json:"strangers"`
	Since      time.Time  `json:"since"`
	HeardAt    *time.Time `json:"heard_at,omitempty"`
	Chats      int        `json:"chats"`
	Link       string     `json:"link"`
	InviteLink string     `json:"invite_link"`
}

// TelegramHome is the settings page.
type TelegramHome struct {
	// On: it may be used here now; OneTap: a bot can be made with a tap
	On     bool `json:"on"`
	OneTap bool `json:"one_tap"`
	// Stopped: the platform stopped this account's
	Stopped bool         `json:"stopped,omitempty"`
	Bot     *TelegramBot `json:"bot"`
	// Before: the bot of before, whose conversations are still there
	Before string `json:"before,omitempty"`
	// Greeting: what it says when the owner wrote nothing of their own
	Greeting string `json:"greeting"`
}

func teleMe(username string) string { return "https://t.me/" + username }

// TelegramHomeOf is the settings page of an account.
func (a *App) TelegramHomeOf(ctx context.Context, o TelegramOwner, lang string) (*TelegramHome, error) {
	s, on, err := teleOn(ctx, a.DB, o)
	if err != nil {
		return nil, err
	}
	out := &TelegramHome{On: on, OneTap: on && s.Manager != "" && len(s.manager) > 0}
	if out.Greeting, err = a.teleGreeting(ctx, a.DB, &teleBot{Owner: o}, lang); err != nil {
		return nil, err
	}
	b, err := ownerBot(ctx, a.DB, o, true, false)
	if err != nil || b == nil {
		return out, err
	}
	out.Stopped = b.StopNote != "" || b.State == "stopped"
	if b.State == "off" {
		out.Before = b.Username
		return out, nil
	}
	v := &TelegramBot{ID: b.ID, Username: b.Username, Name: b.Name, MadeBy: b.MadeBy, State: b.State, GreetingOn: b.GreetingOn, Greeting: b.Greeting,
		Strangers: b.Strangers, Since: b.CreatedAt, HeardAt: b.HeardAt,
		Trouble:    b.LastErrorAt != nil && (b.HeardAt == nil || b.HeardAt.Before(*b.LastErrorAt)) && time.Since(*b.LastErrorAt) < time.Hour,
		InviteLink: teleMe("botinvite/" + b.Username)}
	code, err := a.telePublicCode(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	v.Link = teleMe(b.Username) + "?start=" + code
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM telegram_chats WHERE bot_id=$1 AND last_at IS NOT NULL`, b.ID).Scan(&v.Chats); err != nil {
		return nil, err
	}
	out.Bot = v
	return out, nil
}

// HasTelegram: an account has, or had, a bot: its lists have a Telegram filter (HT8).
func (a *App) HasTelegram(ctx context.Context, o TelegramOwner) (bool, error) {
	var has bool
	err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_bots WHERE `+o.col()+`=$1)`, o.id()).Scan(&has)
	return has, err
}

// ---- connecting ----

// TelegramCheck is what a pasted key is, before anything is connected (HT3).
type TelegramCheck struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	// Elsewhere: another system takes its messages now; connecting it here
	// ends that
	Elsewhere bool `json:"elsewhere"`
}

// teleErr turns an error of a request to Telegram into what a page is told.
func teleErr(err error) error {
	e := telegram.AsError(err)
	switch {
	case e == nil:
		return err
	case e.BadToken():
		return errTeleToken
	}
	return errTeleReach
}

// teleLook asks Telegram which bot a key is, and who takes its messages.
func (a *App) teleLook(ctx context.Context, token string) (me telegram.User, elsewhere bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, teleCallFor)
	defer cancel()
	if err := a.tele().Call(ctx, token, "getMe", nil, &me); err != nil {
		return me, false, teleErr(err)
	}
	if !me.IsBot || me.Username == "" {
		return me, false, errTeleToken
	}
	var hook telegram.Webhook
	if err := a.tele().Call(ctx, token, "getWebhookInfo", nil, &hook); err != nil {
		return me, false, teleErr(err)
	}
	if hook.URL != "" {
		var ours bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_bots WHERE bot_user_id=$1 AND hook_at=$2)`, me.ID, hook.URL).Scan(&ours); err != nil {
			return me, false, err
		}
		elsewhere = !ours
	}
	return me, elsewhere, nil
}

// CheckTelegramBot looks at a pasted key without connecting it.
func (a *App) CheckTelegramBot(ctx context.Context, o TelegramOwner, pasted string) (*TelegramCheck, error) {
	if _, on, err := teleOn(ctx, a.DB, o); err != nil {
		return nil, err
	} else if !on {
		return nil, errTeleOff
	}
	token, _, ok := telegram.ParseToken(pasted)
	if !ok {
		return nil, errTeleToken
	}
	me, elsewhere, err := a.teleLook(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := teleMayConnect(ctx, a.DB, o, me.ID); err != nil {
		return nil, err
	}
	return &TelegramCheck{Username: me.Username, Name: me.Name(), Elsewhere: elsewhere}, nil
}

// teleMayConnect: a bot belongs to one account, an account has one bot, and
// one the platform stopped stays stopped.
func teleMayConnect(ctx context.Context, q Querier, o TelegramOwner, botID int64) error {
	var taken, have, stopped, manager bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_bots WHERE bot_user_id=$1 AND state <> 'off' AND `+o.col()+` IS DISTINCT FROM $2),
			EXISTS (SELECT 1 FROM telegram_bots WHERE `+o.col()+`=$2 AND state <> 'off' AND bot_user_id <> $1),
			EXISTS (SELECT 1 FROM telegram_bots WHERE (`+o.col()+`=$2 OR bot_user_id=$1) AND (stop_note <> '' OR state='stopped')),
			EXISTS (SELECT 1 FROM telegram_settings WHERE manager_bot_id=$1)`, botID, o.id()).Scan(&taken, &have, &stopped, &manager); err != nil {
		return err
	}
	switch {
	case stopped:
		return errTeleStopped
	case taken, manager:
		return errTeleTaken
	case have:
		return errTeleHave
	}
	return nil
}

// ConnectTelegramBot connects the bot of a pasted key. force: also one that
// another system uses now.
func (a *App) ConnectTelegramBot(ctx context.Context, o TelegramOwner, pasted string, force bool) error {
	if _, on, err := teleOn(ctx, a.DB, o); err != nil {
		return err
	} else if !on {
		return errTeleOff
	}
	token, _, ok := telegram.ParseToken(pasted)
	if !ok {
		return errTeleToken
	}
	me, elsewhere, err := a.teleLook(ctx, token)
	if err != nil {
		return err
	}
	if elsewhere && !force {
		return errTeleElsewhere
	}
	return a.connectTelegram(ctx, o, token, me, "token")
}

// connectTelegram keeps the bot and its key, then sets it up in Telegram.
func (a *App) connectTelegram(ctx context.Context, o TelegramOwner, token string, me telegram.User, madeBy string) error {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one connecting at a time for a bot, and for an account
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('telegram:bot:' || $1::bigint::text)), pg_advisory_xact_lock(hashtext('telegram:' || $2::text))`,
			me.ID, o.col()+strconv.FormatInt(o.id(), 10)); err != nil {
			return err
		}
		if err := teleMayConnect(ctx, tx, o, me.ID); err != nil {
			return err
		}
		// the same bot again: its conversations go on
		err := tx.QueryRow(ctx, `SELECT id FROM telegram_bots WHERE `+o.col()+`=$1 AND bot_user_id=$2 ORDER BY id DESC LIMIT 1 FOR UPDATE`, o.id(), me.ID).Scan(&id)
		fresh := isNoRows(err)
		if err != nil && !fresh {
			return err
		}
		if fresh {
			if id, err = nextID(ctx, tx, "telegram_bots"); err != nil {
				return err
			}
		}
		sealed, err := a.sealString(ctx, "settings", teleTokenWhat(id), token)
		if err != nil {
			return err
		}
		if fresh {
			_, err = tx.Exec(ctx, `INSERT INTO telegram_bots (id, `+o.col()+`, bot_user_id, username, name, token_sealed, made_by, added_by, hook_key, hook_secret, strangers)
				OVERRIDING SYSTEM VALUE VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, CASE WHEN $11 THEN 'chats' ELSE 'requests' END)`, id, o.id(), me.ID, me.Username, firstRunes(me.Name(), 64), sealed, madeBy, nullID(o.UserID),
				hex.EncodeToString(randomBytes(16)), hex.EncodeToString(randomBytes(24)), o.store())
		} else {
			_, err = tx.Exec(ctx, `UPDATE telegram_bots SET username=$2, name=$3, token_sealed=$4, made_by=$5, added_by=$6, state='on', off_at=NULL, hook_at='',
				poll_by='', poll_until=NULL, hold_until=NULL, last_error='', last_error_at=NULL, heard_at=NULL WHERE id=$1`,
				id, me.Username, firstRunes(me.Name(), 64), sealed, madeBy, nullID(o.UserID))
		}
		if err != nil {
			return err
		}
		if _, err := a.telePublicCode(ctx, tx, id); err != nil {
			return err
		}
		if o.store() {
			if err := audit(ctx, tx, o.BranchID, 0, Actor{Type: "staff", ID: o.UserID}, "telegram.connect", map[string]any{"bot": me.Username}); err != nil {
				return err
			}
		}
		return teleTell(ctx, tx, o, 0)
	})
	if err != nil {
		return err
	}
	b, err := teleBotByID(ctx, a.DB, id)
	if err != nil {
		return err
	}
	a.telePrepare(ctx, b, token)
	return nil
}

// telePrepare sets a bot up in Telegram: it cannot be put in groups (HT5), its
// menu has the two commands everybody is owed, and its messages are asked
// for here. What fails is tried again by the worker, or is not needed.
func (a *App) telePrepare(ctx context.Context, b *teleBot, token string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*teleCallFor)
	defer cancel()
	tell := func(what string, err error) {
		if err != nil {
			log.Printf("telegram: bot %d: %s: %v", b.ID, what, err)
		}
	}
	tell("no groups", a.tele().Call(ctx, token, "setMySettings", map[string]any{"can_join_groups": false}, nil))
	for _, l := range []string{"", "zh", "en"} {
		lang := orThis(l, "en")
		p := map[string]any{"commands": []map[string]string{
			{"command": "privacy", "description": a.sysText(ctx, lang, "sys.telegram.cmd_privacy")},
			{"command": "delete", "description": a.sysText(ctx, lang, "sys.telegram.cmd_delete")}}}
		if l != "" {
			p["language_code"] = l
		}
		tell("commands", a.tele().Call(ctx, token, "setMyCommands", p, nil))
	}
	tell("receiving", a.teleReceive(ctx, b, token))
}

// teleUpdateKinds are what a bot is told of.
var teleUpdateKinds = []string{"message", "edited_message", "my_chat_member"}

// teleHookBase is the address Telegram can send messages to: the site's own
// when it is https and not this machine. "" asks for them instead (the
// worker, telegram_run.go): a computer at home has no address Telegram
// could reach.
func (a *App) teleHookBase() string {
	u, err := url.Parse(a.PublicBaseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return ""
	}
	switch h := u.Hostname(); {
	case h == "localhost", h == "127.0.0.1", strings.HasSuffix(h, ".local"), strings.HasSuffix(h, ".localhost"), strings.HasSuffix(h, ".example.com"):
		return ""
	}
	return u.Scheme + "://" + u.Host + "/api/v1/telegram/"
}

// teleReceive has a bot's messages come here: sent to our address, or asked for.
func (a *App) teleReceive(ctx context.Context, b *teleBot, token string) error {
	base := a.teleHookBase()
	at := ""
	var err error
	if base == "" {
		err = a.tele().Call(ctx, token, "deleteWebhook", map[string]any{"drop_pending_updates": false}, nil)
	} else {
		at = base + b.HookKey
		err = a.tele().Call(ctx, token, "setWebhook", map[string]any{"url": at, "secret_token": b.HookSecret, "allowed_updates": teleUpdateKinds,
			"max_connections": 4}, nil)
	}
	if err != nil {
		return err
	}
	// "-": asked for, and nobody else is told
	_, err = a.DB.Exec(ctx, `UPDATE telegram_bots SET hook_at=$2 WHERE id=$1`, b.ID, orThis(at, "-"))
	return err
}

// TelegramPatch changes what is given.
type TelegramPatch struct {
	GreetingOn *bool   `json:"greeting_on"`
	Greeting   *string `json:"greeting"`
	Strangers  *string `json:"strangers"`
	// Paused: nothing comes in, whoever writes is told once (HT6)
	Paused *bool `json:"paused"`
}

// SaveTelegram changes the settings of an account's bot.
func (a *App) SaveTelegram(ctx context.Context, o TelegramOwner, in TelegramPatch) error {
	if in.Strangers != nil && *in.Strangers != "requests" && *in.Strangers != "chats" {
		return ErrValidation("where strangers go")
	}
	if in.Greeting != nil {
		s := strings.TrimSpace(*in.Greeting)
		if utf8.RuneCountInString(s) > teleGreetingMax {
			return ErrValidation("the greeting is at most 300 characters")
		}
		tc, err := a.checkText(ctx, s, true)
		if err != nil {
			return err
		}
		if tc.Block {
			return errBlocked(tc.BlockRule)
		}
		in.Greeting = &s
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := ownerBot(ctx, tx, o, false, true)
		if err != nil {
			return err
		}
		if b == nil {
			return errTeleNone
		}
		if in.Paused != nil {
			switch {
			case *in.Paused && b.State == "on":
				b.State = "paused"
			case !*in.Paused && b.State == "paused":
				b.State = "on"
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_bots SET greeting_on=coalesce($2, greeting_on), greeting=coalesce($3, greeting), strangers=coalesce($4, strangers), state=$5
			WHERE id=$1`, b.ID, in.GreetingOn, in.Greeting, in.Strangers, b.State); err != nil {
			return err
		}
		return teleTell(ctx, tx, o, 0)
	})
}

// DisconnectTelegram takes the bot off the account (HT6): its key is deleted,
// its conversations stay to read. The bot itself is its owner's, in Telegram.
func (a *App) DisconnectTelegram(ctx context.Context, o TelegramOwner) error {
	var token string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := ownerBot(ctx, tx, o, false, true)
		if err != nil {
			return err
		}
		if b == nil {
			return errTeleNone
		}
		token, _ = a.teleToken(ctx, b)
		if err := telePutOff(ctx, tx, b); err != nil {
			return err
		}
		if o.store() {
			if err := audit(ctx, tx, o.BranchID, 0, Actor{Type: "staff", ID: o.UserID}, "telegram.disconnect", map[string]any{"bot": b.Username}); err != nil {
				return err
			}
		}
		return teleTell(ctx, tx, o, 0)
	})
	if err == nil && token != "" {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), teleCallFor)
		defer cancel()
		if err := a.tele().Call(ctx, token, "deleteWebhook", nil, nil); err != nil && !telegram.AsError(err).BadToken() {
			log.Printf("telegram: disconnect: %v", err)
		}
	}
	return err
}

// telePutOff forgets a bot's key; what waited to go out does not any more.
func telePutOff(ctx context.Context, tx pgx.Tx, b *teleBot) error {
	if _, err := tx.Exec(ctx, `UPDATE telegram_bots SET state='off', token_sealed=NULL, off_at=now(), hook_at='', poll_by='', poll_until=NULL,
		stop_note=CASE WHEN state='stopped' AND stop_note='' THEN '-' ELSE stop_note END WHERE id=$1`, b.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM telegram_links WHERE bot_id=$1 AND once AND used_at IS NULL`, b.ID); err != nil {
		return err
	}
	return teleFailWaiting(ctx, tx, b.ID, 0, "off")
}

// teleFailWaiting says of what waits to go out (in one conversation, or all of
// a bot's) that it will not, and why.
func teleFailWaiting(ctx context.Context, q Querier, botID, chatID int64, why string) error {
	_, err := q.Exec(ctx, `WITH c AS (UPDATE telegram_chats SET next_at=NULL WHERE bot_id=$1 AND ($2=0 OR id=$2) AND next_at IS NOT NULL RETURNING id)
		UPDATE telegram_messages m SET state=CASE WHEN m.tried_at IS NULL THEN 'failed' ELSE 'unsure' END, why=$3 FROM c WHERE m.chat_id=c.id AND m.state='sending'`,
		botID, chatID, why)
	return err
}

// teleTell hints the owner's pages at a conversation (0: at the bot itself).
func teleTell(ctx context.Context, q Querier, o TelegramOwner, chatID int64) error {
	return notify(ctx, q, Event{CustomerID: o.CustomerID, BranchID: o.BranchID, Conv: teleConv(chatID)})
}

func teleConv(chatID int64) string { return "telegram:" + strconv.FormatInt(chatID, 10) }

// ---- links ----

// TelegramLink is a link for one person (HT23).
type TelegramLink struct {
	ID        int64      `json:"id"`
	URL       string     `json:"url"`
	Remark    string     `json:"remark"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	// ChatID, Name: who came by it
	ChatID int64  `json:"chat_id,omitempty"`
	Name   string `json:"name,omitempty"`
	By     string `json:"by,omitempty"`
}

func teleCode(n int) string { return hex.EncodeToString(randomBytes(n)) }

// telePublicCode is the code of the link anyone may use, made when there is none.
func (a *App) telePublicCode(ctx context.Context, q Querier, botID int64) (string, error) {
	var code string
	err := q.QueryRow(ctx, `SELECT code FROM telegram_links WHERE bot_id=$1 AND NOT once`, botID).Scan(&code)
	if isNoRows(err) {
		err = q.QueryRow(ctx, `INSERT INTO telegram_links (bot_id, code, once) VALUES ($1,$2,false)
			ON CONFLICT (bot_id) WHERE NOT once DO UPDATE SET bot_id=EXCLUDED.bot_id RETURNING code`, botID, "h"+teleCode(5)).Scan(&code)
	}
	return code, err
}

// ResetTelegramLink gives the link for anyone a new code: the old one, and
// the QR codes of it, count as found by oneself from then on.
func (a *App) ResetTelegramLink(ctx context.Context, o TelegramOwner) error {
	b, err := ownerBot(ctx, a.DB, o, false, false)
	if err != nil {
		return err
	}
	if b == nil {
		return errTeleNone
	}
	_, err = a.DB.Exec(ctx, `UPDATE telegram_links SET code=$2, created_at=now() WHERE bot_id=$1 AND NOT once`, b.ID, "h"+teleCode(5))
	return err
}

// AddTelegramLink makes a link for one person, with the name they will have here.
func (a *App) AddTelegramLink(ctx context.Context, o TelegramOwner, remark string) (*TelegramLink, error) {
	remark = strings.TrimSpace(remark)
	if utf8.RuneCountInString(remark) > teleRemarkMax {
		return nil, ErrValidation("the name is at most 20 characters")
	}
	b, err := ownerBot(ctx, a.DB, o, false, false)
	if err != nil {
		return nil, err
	}
	if b == nil || (b.State != "on" && b.State != "paused") {
		return nil, errTeleNone
	}
	var open int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM telegram_links WHERE bot_id=$1 AND once AND used_at IS NULL AND expires_at > now()`, b.ID).Scan(&open); err != nil {
		return nil, err
	}
	if open >= teleLinksOpen {
		return nil, errTeleLinksFull
	}
	l := &TelegramLink{Remark: remark}
	code := "p" + teleCode(8)
	if err := a.DB.QueryRow(ctx, `INSERT INTO telegram_links (bot_id, code, once, remark, created_by, expires_at)
		VALUES ($1,$2,true,$3,$4, now() + make_interval(days => $5)) RETURNING id, created_at, expires_at`, b.ID, code, remark, nullID(o.UserID), teleLinkDays).
		Scan(&l.ID, &l.CreatedAt, &l.ExpiresAt); err != nil {
		return nil, err
	}
	l.URL = teleMe(b.Username) + "?start=" + code
	return l, nil
}

// TelegramLinks are the links for one person: those that wait, and who came
// by one in the last month.
func (a *App) TelegramLinks(ctx context.Context, o TelegramOwner) ([]TelegramLink, error) {
	rows, err := a.DB.Query(ctx, `SELECT l.id, b.username, l.code, l.remark, l.created_at, l.expires_at, l.used_at, coalesce(c.id, 0),
			coalesce(nullif(c.remark, ''), c.name, ''), coalesce(u.display_name, '')
		FROM telegram_links l JOIN telegram_bots b ON b.id=l.bot_id LEFT JOIN telegram_chats c ON c.link_id=l.id LEFT JOIN users u ON u.id=l.created_by
		WHERE b.`+o.col()+`=$1 AND b.state <> 'off' AND l.once AND (l.used_at > now() - interval '30 days' OR (l.used_at IS NULL AND l.expires_at > now()))
		ORDER BY l.id DESC LIMIT 100`, o.id())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramLink, error) {
		var l TelegramLink
		var username, code string
		err := r.Scan(&l.ID, &username, &code, &l.Remark, &l.CreatedAt, &l.ExpiresAt, &l.UsedAt, &l.ChatID, &l.Name, &l.By)
		if l.UsedAt == nil {
			l.URL = teleMe(username) + "?start=" + code
		}
		return l, err
	})
}

// DropTelegramLink takes back a link nobody used yet.
func (a *App) DropTelegramLink(ctx context.Context, o TelegramOwner, id int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM telegram_links l USING telegram_bots b WHERE l.id=$2 AND b.id=l.bot_id AND b.`+o.col()+`=$1 AND l.once AND l.used_at IS NULL`, o.id(), id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---- what the bot says by itself ----

// teleOwnerName is the name a Telegram user knows the account by: the
// store's, the customer's own, or the bot's while they have set none.
func (a *App) teleOwnerName(ctx context.Context, q Querier, o TelegramOwner, lang string) (string, error) {
	if o.store() {
		var name string
		if err := q.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, o.BranchID).Scan(&name); err != nil {
			return "", err
		}
		if names, err := storeNames(ctx, q, lang, []int64{o.BranchID}); err == nil && names[o.BranchID] != "" {
			name = names[o.BranchID]
		}
		return name, nil
	}
	var name string
	err := q.QueryRow(ctx, `SELECT coalesce(nullif(c.nickname, ''), (SELECT nullif(b.name, '') FROM telegram_bots b WHERE b.customer_id=c.id AND b.state <> 'off'), '食客')
		FROM customers c WHERE c.id=$1`, o.CustomerID).Scan(&name)
	return name, err
}

// teleGreeting is what someone who presses "start" reads (HT21): the owner's
// own words or ours, and always where it says what becomes of what they write.
func (a *App) teleGreeting(ctx context.Context, q Querier, b *teleBot, lang string) (string, error) {
	s := b.Greeting
	if s == "" {
		name, err := a.teleOwnerName(ctx, q, b.Owner, lang)
		if err != nil {
			return "", err
		}
		key := "sys.telegram.greeting"
		if b.Owner.store() {
			key = "sys.telegram.greeting_store"
		}
		s = a.sysTextIn(ctx, q, lang, key, "name", name)
	}
	return s, nil
}

// telePrivacyLine ends the greeting and answers /privacy. Without an address of
// the site, it says the same in words.
func (a *App) telePrivacyLine(ctx context.Context, q Querier, lang string) string {
	s := a.sysTextIn(ctx, q, lang, "sys.telegram.privacy")
	if a.teleHookBase() != "" {
		s += "\n" + strings.TrimRight(a.PublicBaseURL, "/") + "/tg/privacy"
	}
	return s
}

// teleLang is our language for a Telegram client's ("zh-hans", "pt-br").
func teleLang(code string) string {
	c := strings.ToLower(code)
	switch {
	case c == "zh-hant", c == "zh-tw", c == "zh-hk":
		return "zh-Hant"
	case strings.HasPrefix(c, "zh"):
		return "zh"
	}
	c, _, _ = strings.Cut(c, "-")
	if IsLang(c) {
		return c
	}
	return "en"
}

var teleNotName = regexp.MustCompile(`[^a-z0-9_]+`)

// teleSuggest is the name and the username a bot made with a tap starts with.
func (a *App) teleSuggest(ctx context.Context, o TelegramOwner, lang string) (name, username string, err error) {
	if name, err = a.teleOwnerName(ctx, a.DB, o, lang); err != nil {
		return "", "", err
	}
	var base string
	if o.store() {
		err = a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, o.BranchID).Scan(&base)
	} else {
		name = firstRunes(name, 40) + " · " + a.sysText(ctx, lang, "sys.telegram.site")
		err = a.DB.QueryRow(ctx, `SELECT coalesce((SELECT handle FROM community_profiles WHERE customer_id=$1), '')`, o.CustomerID).Scan(&base)
	}
	if err != nil {
		return "", "", err
	}
	base = strings.Trim(teleNotName.ReplaceAllString(strings.ToLower(strings.ReplaceAll(base, "-", "_")), ""), "_")
	// 5 to 32 letters, beginning with one, "bot" at the end
	username = "hippo_" + cutText(base, 16) + "_" + teleCode(1) + "_bot"
	username = strings.ReplaceAll(username, "__", "_")
	return firstRunes(name, 64), username, nil
}

func teleClip(s string) string {
	// Telegram counts UTF-16 units
	n := 0
	for i, r := range s {
		if r > 0xFFFF {
			n++
		}
		if n++; n > telegram.TextMax {
			return s[:i]
		}
	}
	return s
}
