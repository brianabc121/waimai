package app

import (
	"context"
	"time"
)

// Shims for the tests of the Telegram bots: a turn of the worker's lane at a time.

func (a *App) TeleSendDue(ctx context.Context) (int, error)  { return a.teleSendDue(ctx) }
func (a *App) TeleFilesDue(ctx context.Context) (int, error) { return a.teleFilesDue(ctx) }
func (a *App) TelePollOnce(ctx context.Context, id int64) (int, error) {
	return a.telePollOnce(ctx, id, 0)
}
func (a *App) TeleManagerOnce(ctx context.Context) error {
	return a.teleManagerOnce(ctx, 0*time.Second)
}
func (a *App) TeleHooksDue(ctx context.Context) (int, error) { return a.teleHooksDue(ctx) }

func TelegramCleanup() []string { return telegramCleanup }
