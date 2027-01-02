package app

import (
	"context"
	"slices"
)

// What the customer's inbox (inbox.go), 陌生消息 (strangers.go) and 联系人
// (contacts.go) have of the people on Telegram (docs/TELEGRAM_DESIGN.md
// HT8 to HT11).

const (
	// teleListMax: how many conversations a list has; the number on "消息"
	// counts the same ones (inboxCountSQL)
	teleListMax = `300`
	// teleTaken says in a query that conversation c is among its customer's
	// chats; teleStranger that it waits under 陌生消息 until they take it
	teleTaken    = `c.accepted_at IS NOT NULL AND c.blocked_at IS NULL`
	teleStranger = `c.accepted_at IS NULL AND c.ignored_at IS NULL AND c.blocked_at IS NULL`
	// teleShownSQL is the name a list has for someone on Telegram
	teleShownSQL = `coalesce(nullif(c.remark, ''), nullif(c.name, ''), '@' || nullif(c.username, ''), 'Telegram')`
)

// inboxTelegram is what the page of messages has to say of a customer's bot:
// "none" when they may connect one and have none (a line under "+"), "has"
// with one that works, "bad_token" when Telegram no longer takes its key and
// "stopped" when the platform stopped it (HT7); empty when there is nothing
// to offer.
func (a *App) inboxTelegram(ctx context.Context, customerID int64) (string, error) {
	var state, phone string
	s := &teleSwitches{}
	err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT b.state FROM telegram_bots b WHERE b.customer_id=c.id AND b.state <> 'off'), ''), c.phone, s.customers_on, s.countries_off
		FROM customers c, telegram_settings s WHERE c.id=$1`, customerID).Scan(&state, &phone, &s.Customers, &s.CountriesOff)
	switch {
	case isNoRows(err):
		return "", nil
	case err != nil:
		return "", err
	case state == "" && !s.on(TelegramOwner{CustomerID: customerID}, phoneCountry(phone)):
		return "", nil
	case state == "":
		return "none", nil
	}
	return teleSays(state), nil
}

func teleSays(state string) string {
	if slices.Contains([]string{"bad_token", "stopped"}, state) {
		return state
	}
	return "has"
}

// TelegramState is that for a store's page of messages.
func (a *App) TelegramState(ctx context.Context, o TelegramOwner) (string, error) {
	if !o.store() {
		return a.inboxTelegram(ctx, o.CustomerID)
	}
	b, err := ownerBot(ctx, a.DB, o, false, false)
	if err != nil {
		return "", err
	}
	if b != nil {
		return teleSays(b.State), nil
	}
	if _, on, err := teleOn(ctx, a.DB, o); err != nil || !on {
		return "", err
	}
	return "none", nil
}
