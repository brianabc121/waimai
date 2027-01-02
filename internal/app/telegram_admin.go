package app

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/telegram"
)

// The platform's page of Telegram (docs/TELEGRAM_DESIGN.md HT27): where it
// is on, the platform's own bot, how many use it, what goes wrong, and what
// was reported. No key is ever shown, and nothing that was written but the
// messages of a report.

// TelegramAdmin is the page.
type TelegramAdmin struct {
	CustomersOn  bool     `json:"customers_on"`
	StoresOn     bool     `json:"stores_on"`
	CountriesOff []string `json:"countries_off"`
	// Manager: the username of the platform's bot; ManagerBad: its key no
	// longer works
	Manager    string `json:"manager"`
	ManagerBad bool   `json:"manager_bad,omitempty"`
	// Hook: messages are sent to our address; else they are asked for
	Hook      bool `json:"hook"`
	Customers int  `json:"customers"`
	Stores    int  `json:"stores"`
	Bad       int  `json:"bad"`
	Chats     int  `json:"chats"`
	// of the last day
	In      int `json:"in"`
	Out     int `json:"out"`
	Failed  int `json:"failed"`
	Waiting int `json:"waiting"`
	Reports int `json:"reports"`
}

// TelegramAdminOf reads the page.
func (a *App) TelegramAdminOf(ctx context.Context) (*TelegramAdmin, error) {
	v := &TelegramAdmin{Hook: a.teleHookBase() != ""}
	err := a.DB.QueryRow(ctx, `SELECT s.customers_on, s.stores_on, s.countries_off, s.manager_username, s.manager_error <> '',
			(SELECT count(*) FROM telegram_bots WHERE state IN ('on', 'paused') AND customer_id IS NOT NULL),
			(SELECT count(*) FROM telegram_bots WHERE state IN ('on', 'paused') AND branch_id IS NOT NULL),
			(SELECT count(*) FROM telegram_bots WHERE state='bad_token' OR (state IN ('on', 'paused') AND last_error_at > now() - interval '1 hour')),
			(SELECT count(*) FROM telegram_chats WHERE last_at > now() - interval '30 days'),
			m.came, m.went, m.failed, (SELECT count(*) FROM telegram_messages WHERE state='sending'), (SELECT count(*) FROM telegram_reports WHERE closed_at IS NULL)
		FROM telegram_settings s, (SELECT count(*) FILTER (WHERE sender='them') AS came, count(*) FILTER (WHERE state='sent') AS went,
			count(*) FILTER (WHERE state IN ('failed', 'unsure') AND why <> 'recalled') AS failed FROM telegram_messages WHERE sent_at > now() - interval '1 day') m`).
		Scan(&v.CustomersOn, &v.StoresOn, &v.CountriesOff, &v.Manager, &v.ManagerBad, &v.Customers, &v.Stores, &v.Bad, &v.Chats, &v.In, &v.Out, &v.Failed, &v.Waiting, &v.Reports)
	return v, err
}

// TelegramSwitches is what the platform turns on and off.
type TelegramSwitches struct {
	CustomersOn  *bool     `json:"customers_on"`
	StoresOn     *bool     `json:"stores_on"`
	CountriesOff *[]string `json:"countries_off"`
}

// SaveTelegramSwitches turns it on or off for everybody, or in a country.
// Where it is off nothing is sent and nothing connected; what comes in waits
// at Telegram for a day, and the conversations stay to read.
func (a *App) SaveTelegramSwitches(ctx context.Context, actor AdminActor, in TelegramSwitches) error {
	if in.CountriesOff != nil {
		if len(*in.CountriesOff) > 250 {
			return ErrValidation("countries")
		}
		for i, c := range *in.CountriesOff {
			if c = strings.ToUpper(strings.TrimSpace(c)); !countryRe.MatchString(c) {
				return ErrValidation("a country is two letters")
			}
			(*in.CountriesOff)[i] = c
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE telegram_settings SET customers_on=coalesce($1, customers_on), stores_on=coalesce($2, stores_on),
			countries_off=coalesce($3, countries_off), updated_at=now()`, in.CustomersOn, in.StoresOn, in.CountriesOff); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "telegram.switches", "settings", 0, in)
	})
}

// TelegramAdminBot is a bot in the platform's list.
type TelegramAdminBot struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Store    bool   `json:"store"`
	// Owner is the store's name, or the customer's nickname; Ref the store's
	// address name or the customer's page
	Owner   string     `json:"owner"`
	Ref     string     `json:"ref"`
	State   string     `json:"state"`
	Note    string     `json:"note,omitempty"`
	Error   string     `json:"error,omitempty"`
	ErrorAt *time.Time `json:"error_at,omitempty"`
	HeardAt *time.Time `json:"heard_at,omitempty"`
	Chats   int        `json:"chats"`
	Since   time.Time  `json:"since"`
}

// TelegramAdminBots lists the bots: what "" all, bad those with trouble,
// stopped; q finds a username, a store or a person.
func (a *App) TelegramAdminBots(ctx context.Context, what, q string, before int64) ([]TelegramAdminBot, error) {
	where := `b.state <> 'off'`
	switch what {
	case "bad":
		where = `(b.state='bad_token' OR (b.state IN ('on', 'paused') AND b.last_error_at > now() - interval '1 hour'))`
	case "stopped":
		where = `(b.state='stopped' OR b.stop_note <> '')`
	}
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.username, b.branch_id IS NOT NULL, coalesce(s.name, nullif(c.nickname, ''), ''), coalesce(s.slug, p.handle, ''), b.state, nullif(b.stop_note, '-'),
			b.last_error, b.last_error_at, b.heard_at, (SELECT count(*) FROM telegram_chats x WHERE x.bot_id=b.id AND x.last_at IS NOT NULL), b.created_at
		FROM telegram_bots b LEFT JOIN branches s ON s.id=b.branch_id LEFT JOIN customers c ON c.id=b.customer_id LEFT JOIN community_profiles p ON p.customer_id=b.customer_id
		WHERE `+where+` AND ($1='' OR b.username ILIKE '%'||$1||'%' OR s.name ILIKE '%'||$1||'%' OR c.nickname ILIKE '%'||$1||'%' OR p.handle=$1) AND ($2=0 OR b.id < $2)
		ORDER BY b.id DESC LIMIT 50`, strings.TrimPrefix(SearchText(q, 50), "@"), before)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramAdminBot, error) {
		var b TelegramAdminBot
		var note *string
		err := r.Scan(&b.ID, &b.Username, &b.Store, &b.Owner, &b.Ref, &b.State, &note, &b.Error, &b.ErrorAt, &b.HeardAt, &b.Chats, &b.Since)
		b.Note = deref(note)
		return b, err
	})
}

// StopTelegramBot stops an account's bot, or lets it go on. Stopped, nothing
// comes in or goes out, and its owner cannot connect another.
func (a *App) StopTelegramBot(ctx context.Context, actor AdminActor, id int64, stop bool, note string) error {
	note = firstRunes(strings.TrimSpace(note), 200)
	if stop && note == "" {
		return ErrValidation("say why")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanTeleBot(tx.QueryRow(ctx, `SELECT `+teleBotCols+` FROM telegram_bots b WHERE b.id=$1 FOR UPDATE`, id))
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if stop {
			if _, err := tx.Exec(ctx, `UPDATE telegram_bots SET state=CASE WHEN state='off' THEN 'off' ELSE 'stopped' END, stop_note=$2 WHERE id=$1`, id, note); err != nil {
				return err
			}
			if err := teleFailWaiting(ctx, tx, id, 0, "off"); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE telegram_bots SET state=CASE WHEN state='stopped' THEN 'on' ELSE state END, stop_note='', poll_until=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		if err := teleTell(ctx, tx, b.Owner, 0); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "telegram.bot", "telegram_bot", id, map[string]any{"stop": stop, "note": note, "bot": b.Username})
	})
}

// TelegramAdminReport is a report with the messages it names.
type TelegramAdminReport struct {
	ID       int64             `json:"id"`
	Bot      string            `json:"bot"`
	BotID    int64             `json:"bot_id"`
	Store    bool              `json:"store"`
	Owner    string            `json:"owner"`
	TgName   string            `json:"tg_name"`
	Username string            `json:"username,omitempty"`
	Banned   bool              `json:"banned"`
	Reason   string            `json:"reason"`
	Detail   string            `json:"detail,omitempty"`
	At       time.Time         `json:"at"`
	ClosedAt *time.Time        `json:"closed_at,omitempty"`
	Result   string            `json:"result,omitempty"`
	Messages []TelegramMessage `json:"messages"`
}

// TelegramAdminReports lists the reports, the open ones or the last closed.
func (a *App) TelegramAdminReports(ctx context.Context, closed bool) ([]TelegramAdminReport, error) {
	rows, err := a.DB.Query(ctx, `SELECT r.id, b.username, b.id, b.branch_id IS NOT NULL, coalesce(s.name, nullif(c.nickname, ''), ''), t.name, t.username,
			EXISTS (SELECT 1 FROM telegram_bans x WHERE x.tg_user_id=t.tg_user_id), r.reason, r.detail, r.created_at, r.closed_at, r.result, r.message_ids
		FROM telegram_reports r JOIN telegram_chats t ON t.id=r.chat_id JOIN telegram_bots b ON b.id=t.bot_id
			LEFT JOIN branches s ON s.id=b.branch_id LEFT JOIN customers c ON c.id=b.customer_id
		WHERE (r.closed_at IS NOT NULL)=$1 ORDER BY r.id DESC LIMIT 50`, closed)
	if err != nil {
		return nil, err
	}
	ids := map[int][]int64{}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramAdminReport, error) {
		var x TelegramAdminReport
		var msgs []int64
		err := r.Scan(&x.ID, &x.Bot, &x.BotID, &x.Store, &x.Owner, &x.TgName, &x.Username, &x.Banned, &x.Reason, &x.Detail, &x.At, &x.ClosedAt, &x.Result, &msgs)
		ids[len(ids)] = msgs
		return x, err
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Messages, err = a.teleMessagesBy(ctx, `m.id = ANY($1)`, false, "", ids[i]); err != nil {
			return nil, err
		}
		for k := range list[i].Messages {
			list[i].Messages[k].Reply = nil // what is quoted was not reported
		}
	}
	return list, nil
}

// CloseTelegramReport decides a report: none, or ban, which keeps this
// Telegram user out of every bot here.
func (a *App) CloseTelegramReport(ctx context.Context, actor AdminActor, id int64, result string) error {
	if result != "none" && result != "ban" {
		return ErrValidation("none or ban")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var tgID int64
		var name string
		err := tx.QueryRow(ctx, `UPDATE telegram_reports r SET closed_at=now(), closed_by=$2, result=$3 FROM telegram_chats c WHERE r.id=$1 AND c.id=r.chat_id AND r.closed_at IS NULL
			RETURNING c.tg_user_id, c.name`, id, actor.ID, result).Scan(&tgID, &name)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if result == "ban" {
			if _, err := tx.Exec(ctx, `INSERT INTO telegram_bans (tg_user_id, name) VALUES ($1,$2) ON CONFLICT DO NOTHING`, tgID, name); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE telegram_reports r SET closed_at=now(), closed_by=$2, result='ban' FROM telegram_chats c WHERE c.id=r.chat_id AND c.tg_user_id=$1 AND r.closed_at IS NULL`, tgID, actor.ID); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "telegram.report", "telegram_report", id, map[string]any{"result": result})
	})
}

// TelegramBan is a Telegram user kept out of every bot here.
type TelegramBan struct {
	ID   int64     `json:"id,string"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// TelegramBans lists them; UnbanTelegram lets one in again.
func (a *App) TelegramBans(ctx context.Context) ([]TelegramBan, error) {
	rows, err := a.DB.Query(ctx, `SELECT tg_user_id, name, created_at FROM telegram_bans ORDER BY created_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramBan, error) {
		var b TelegramBan
		err := r.Scan(&b.ID, &b.Name, &b.At)
		return b, err
	})
}

func (a *App) UnbanTelegram(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM telegram_bans WHERE tg_user_id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "telegram.unban", "telegram_user", id, nil)
	})
}

// ---- an account that closes ----

// dropTelegramOf ends a customer's bot with their account: the key is
// forgotten, the conversations deleted.
func (a *App) dropTelegramOf(ctx context.Context, tx pgx.Tx, customerID int64) error {
	b, err := ownerBot(ctx, tx, TelegramOwner{CustomerID: customerID}, false, true)
	if err != nil {
		return err
	}
	if b != nil {
		if token, err := a.teleToken(ctx, b); err == nil {
			// Telegram is told once the account is closed
			afterCommit(tx, func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), teleCallFor)
				defer cancel()
				if err := a.tele().Call(ctx, token, "deleteWebhook", nil, nil); err != nil {
					log.Printf("telegram: a closed account: %v", telegram.AsError(err))
				}
			})
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM telegram_bots WHERE customer_id=$1`, customerID); err != nil {
		return err
	}
	// and a store no longer knows which of its customers a Telegram user was
	_, err = tx.Exec(ctx, `UPDATE telegram_chats SET linked_id=NULL, linked_code=NULL, linked_code_at=NULL WHERE linked_id=$1`, customerID)
	return err
}
