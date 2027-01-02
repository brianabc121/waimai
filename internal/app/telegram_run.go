package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/brianabc121/waimai/internal/telegram"
)

// The worker's lane of Telegram (docs/TELEGRAM_DESIGN.md §8). A
// conversation does not wait for the worker's five-second turn: what is to
// go out is looked for every second, and where Telegram cannot send to our
// address (a computer at home), each bot's messages are asked for with a
// request that stays open until there are some.

const (
	teleSendEvery = time.Second
	// teleIdleEvery: how often an installation with no bot at all looks
	teleIdleEvery = 5 * time.Second
	teleFileEvery = 2 * time.Second
	// telePollFor is how long a request for messages stays open, and
	// telePollClaim how long a worker has a bot for itself
	telePollFor   = 25 * time.Second
	telePollClaim = 60 * time.Second
	telePollEvery = 3 * time.Second
	// telegramNoteEvery: how often the monitor hears of the lane
	telegramNoteEvery = time.Minute
	// telePollMax: the bots one worker asks for at a time; more than that
	// need an address
	telePollMax = 200
	teleSenders = 4
)

// runTelegram runs until ctx ends.
func (w *Worker) runTelegram(ctx context.Context) {
	a := w.app
	var wg sync.WaitGroup
	for range teleSenders {
		wg.Go(func() {
			w.teleLoop(ctx, "telegram_send", func(ctx context.Context) (int, error) { return a.teleSendDue(ctx) }, teleSendEvery)
		})
	}
	wg.Go(func() { w.teleLoop(ctx, "telegram_files", a.teleFilesDue, teleFileEvery) })
	wg.Go(func() { w.telePolls(ctx, &wg) })
	wg.Wait()
}

// teleLoop runs a step again and again, slowly while nobody has a bot. What
// it did is recorded once a minute, a failure each time.
func (w *Worker) teleLoop(ctx context.Context, name string, step func(context.Context) (int, error), every time.Duration) {
	n, told := 0, time.Time{}
	for ctx.Err() == nil {
		wait := every
		any, err := w.app.teleAny(ctx)
		if err == nil && !any {
			wait = teleIdleEvery
		}
		if err == nil && any {
			var k int
			k, err = step(ctx)
			n += k
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil || time.Since(told) > telegramNoteEvery {
			w.runTask(ctx, name, func(context.Context) (int, error) { return n, err })
			n, told = 0, time.Now()
			if err != nil {
				wait = teleIdleEvery
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

func (a *App) teleAny(ctx context.Context) (bool, error) {
	var any bool
	err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_bots)`).Scan(&any)
	return any, err
}

// telePolls starts asking for the messages of every bot no other worker asks
// for, and for the platform's own bot.
func (w *Worker) telePolls(ctx context.Context, wg *sync.WaitGroup) {
	a := w.app
	var mu sync.Mutex
	running := map[int64]bool{}
	start := func(id int64, run func()) {
		mu.Lock()
		defer mu.Unlock()
		if running[id] || len(running) >= telePollMax {
			return
		}
		running[id] = true
		wg.Go(func() {
			defer func() { mu.Lock(); delete(running, id); mu.Unlock() }()
			run()
		})
	}
	w.teleLoopAlways(ctx, "telegram_poll", func(ctx context.Context) (int, error) {
		if a.teleHookBase() != "" {
			return a.teleHooksDue(ctx)
		}
		ids, err := scanIDsOf(ctx, a.DB, `SELECT id FROM telegram_bots WHERE state IN ('on', 'paused') AND (poll_until IS NULL OR poll_until < now()) ORDER BY poll_until NULLS FIRST LIMIT $1`, telePollMax)
		if err != nil {
			return 0, err
		}
		for _, id := range ids {
			start(id, func() { w.telePoll(ctx, id) })
		}
		var manager bool
		if err := a.DB.QueryRow(ctx, `SELECT manager_sealed IS NOT NULL AND manager_error='' AND (manager_poll_until IS NULL OR manager_poll_until < now()) FROM telegram_settings`).Scan(&manager); err != nil {
			return 0, err
		}
		if manager {
			start(0, func() { w.teleManagerPoll(ctx) })
		}
		return len(ids), nil
	}, telePollEvery)
}

// teleLoopAlways is teleLoop for what runs with no bot too.
func (w *Worker) teleLoopAlways(ctx context.Context, name string, step func(context.Context) (int, error), every time.Duration) {
	n, told := 0, time.Time{}
	for ctx.Err() == nil {
		k, err := step(ctx)
		n += k
		if ctx.Err() != nil {
			return
		}
		if err != nil || time.Since(told) > telegramNoteEvery {
			w.runTask(ctx, name, func(context.Context) (int, error) { return n, err })
			n, told = 0, time.Now()
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

// teleHooksDue tells Telegram the address of bots that do not have it yet
// (it failed when they were connected, or the site's address changed).
func (a *App) teleHooksDue(ctx context.Context) (int, error) {
	base := a.teleHookBase()
	ids, err := scanIDsOf(ctx, a.DB, `UPDATE telegram_bots SET poll_until=now() + interval '10 minutes' WHERE id IN (SELECT id FROM telegram_bots
		WHERE state IN ('on', 'paused') AND hook_at <> $1 || hook_key AND (poll_until IS NULL OR poll_until < now()) LIMIT 20 FOR UPDATE SKIP LOCKED) RETURNING id`, base)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		b, err := teleBotByID(ctx, a.DB, id)
		if err != nil {
			return 0, err
		}
		token, err := a.teleToken(ctx, b)
		if err != nil {
			continue
		}
		call, cancel := context.WithTimeout(ctx, teleCallFor)
		err = a.teleReceive(call, b, token)
		cancel()
		if e := telegram.AsError(err); e != nil {
			if e.BadToken() {
				err = a.teleBadToken(ctx, b)
			} else {
				a.teleTrouble(ctx, b.ID, e)
				err = nil
			}
		}
		if err != nil {
			return 0, err
		}
	}
	return len(ids), a.teleManagerHook(ctx)
}

// telePoll asks for the messages of one bot until it is off, its key no
// longer works, or the worker stops.
func (w *Worker) telePoll(ctx context.Context, id int64) {
	a, failed := w.app, 0
	for ctx.Err() == nil {
		tag, err := a.DB.Exec(ctx, `UPDATE telegram_bots SET poll_by=$2, poll_until=now() + make_interval(secs => $3)
			WHERE id=$1 AND state IN ('on', 'paused') AND (poll_by=$2 OR poll_until IS NULL OR poll_until < now())`, id, w.instance, telePollClaim.Seconds())
		if err != nil || tag.RowsAffected() == 0 {
			return
		}
		_, err = a.telePollOnce(ctx, id, telePollFor)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			if telegram.AsError(err) == nil && !errors.Is(err, errTeleOff) {
				log.Printf("telegram: bot %d: %v", id, err)
			}
			failed++
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(min(failed*failed, 30)) * time.Second):
			}
			continue
		}
		failed = 0
	}
	// let another worker go on at once
	_, _ = a.DB.Exec(context.WithoutCancel(ctx), `UPDATE telegram_bots SET poll_by='', poll_until=NULL WHERE id=$1 AND poll_by=$2`, id, w.instance)
}

// telePollOnce asks Telegram for what came since, waiting up to wait for
// something to come, and takes it in.
func (a *App) telePollOnce(ctx context.Context, id int64, wait time.Duration) (int, error) {
	b, err := teleBotByID(ctx, a.DB, id)
	if err != nil {
		return 0, err
	}
	if _, on, err := teleOn(ctx, a.DB, b.Owner); err != nil {
		return 0, err
	} else if !on {
		return 0, errTeleOff
	}
	token, err := a.teleToken(ctx, b)
	if err != nil {
		return 0, err
	}
	if b.HookAt != "-" {
		// it may still be told to send to some address: then asking fails
		call, cancel := context.WithTimeout(ctx, teleCallFor)
		err := a.teleReceive(call, b, token)
		cancel()
		if err != nil {
			return 0, a.telePollFailed(ctx, b, err)
		}
	}
	var list []telegram.Update
	call, cancel := context.WithTimeout(ctx, wait+15*time.Second)
	err = a.tele().Call(call, token, "getUpdates", telePollFrom(b.UpdateID, wait, teleUpdateKinds), &list)
	cancel()
	if err != nil {
		return 0, a.telePollFailed(ctx, b, err)
	}
	next := int64(0)
	for _, u := range list {
		// what fails is asked for again; what was taken in is not taken twice
		if err := a.TelegramUpdate(ctx, id, u); err != nil {
			return 0, err
		}
		next = u.ID
	}
	_, err = a.DB.Exec(ctx, `UPDATE telegram_bots SET heard_at=now(), update_id=$2
		WHERE id=$1 AND (update_id <> $2 OR heard_at IS NULL OR heard_at < now() - interval '1 minute' OR last_error_at > heard_at)`, id, next)
	return len(list), err
}

// telePollFrom asks for what came after an update. The number is sent once,
// which tells Telegram that the ones up to it were taken in, and not again:
// after a quiet week it counts on from anywhere, lower too, and what is
// below the number asked from would be lost.
func telePollFrom(after int64, wait time.Duration, kinds []string) map[string]any {
	p := map[string]any{"timeout": int(wait.Seconds()), "allowed_updates": kinds}
	if after != 0 {
		p["offset"] = after + 1
		p["timeout"] = 0
	}
	return p
}

func (a *App) telePollFailed(ctx context.Context, b *teleBot, err error) error {
	e := telegram.AsError(err)
	if e == nil || ctx.Err() != nil {
		return err
	}
	if e.BadToken() {
		return a.teleBadToken(ctx, b)
	}
	a.teleTrouble(ctx, b.ID, e)
	if e.Code == http.StatusConflict {
		// it was told to send elsewhere, or somebody else asks
		if _, err := a.DB.Exec(ctx, `UPDATE telegram_bots SET hook_at='' WHERE id=$1`, b.ID); err != nil {
			return err
		}
	}
	return err
}
