package app

import (
	"context"
	"fmt"
	"log"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the owner is reminded of about a key (docs/OPEN_API_DESIGN.md §5.2;
// 评估 96a6f25 第 4 批): that it expires within OpenKeyExpirySoon, and that
// nobody has used it for OpenKeyUnusedAfter. Each is told once, in the
// platform's messages to the merchant's first store (as the open API's
// alerts are), and shows on the keys' page for as long as it holds.
const (
	OpenKeyExpirySoon  = 14 * 24 * time.Hour
	OpenKeyUnusedAfter = 90 * 24 * time.Hour
)

// expiresSoon and unused are what the keys' page marks: a key still to
// expire, within the 14 days; a key that could be used and has not been
// for the 90 days, since it was made when it never was.
func (k *OpenKey) expiresSoon(now time.Time) bool {
	return k.RevokedAt == nil && k.ExpiresAt != nil && now.Before(*k.ExpiresAt) && k.ExpiresAt.Sub(now) <= OpenKeyExpirySoon
}

func (k *OpenKey) unused(now time.Time) bool {
	if k.RevokedAt != nil || k.ExpiresAt != nil && !now.Before(*k.ExpiresAt) {
		return false
	}
	last := k.CreatedAt
	if k.LastUsedAt != nil {
		last = *k.LastUsedAt
	}
	return now.Sub(last) >= OpenKeyUnusedAfter
}

// keyReminder is one key to tell its owner of.
type keyReminder struct {
	id         int64
	merchant   int64
	name, hint string
	// expires for a key about to expire; else since is when it was last
	// used, or made when it never was (used)
	expires *time.Time
	since   time.Time
	used    bool
}

// RemindOpenKeys is the worker's look at the keys: the owner is told of
// each that expires within 14 days, once for the date it is set to, and of
// each nobody used for 90 days, once until it is used again. A key revoked
// is none of either; one already expired cannot be used and is not told as
// unused. A key is marked just before its owner is told, so that two workers
// tell nothing twice, and unmarked when the telling failed: the next look
// tells it, and one that fails keeps none of the others back (review d70f746
// B34-8). It returns how many it told, and the first thing that went wrong.
func (a *App) RemindOpenKeys(ctx context.Context) (int, error) {
	now := time.Now()
	var list []keyReminder
	if err := rowsEach(ctx, a.DB, `SELECT id, merchant_id, name, mode, last4, expires_at FROM api_keys
		WHERE revoked_at IS NULL AND expires_at > $1 AND expires_at <= $2 AND expiry_told IS DISTINCT FROM expires_at
		ORDER BY expires_at, id`, []any{now, now.Add(OpenKeyExpirySoon)},
		func(r pgx.Rows) error {
			k := keyReminder{}
			var mode, last4 string
			if err := r.Scan(&k.id, &k.merchant, &k.name, &mode, &last4, &k.expires); err != nil {
				return err
			}
			k.hint = OpenKeyHint(mode, last4)
			list = append(list, k)
			return nil
		}); err != nil {
		return 0, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT id, merchant_id, name, mode, last4, COALESCE(last_used_at, created_at), last_used_at IS NOT NULL
		FROM api_keys WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > $1)
			AND COALESCE(last_used_at, created_at) <= $2
			AND (unused_told_at IS NULL OR unused_told_at < COALESCE(last_used_at, created_at))
		ORDER BY id`,
		[]any{now, now.Add(-OpenKeyUnusedAfter)},
		func(r pgx.Rows) error {
			k := keyReminder{}
			var mode, last4 string
			if err := r.Scan(&k.id, &k.merchant, &k.name, &mode, &last4, &k.since, &k.used); err != nil {
				return err
			}
			k.hint = OpenKeyHint(mode, last4)
			list = append(list, k)
			return nil
		}); err != nil {
		return 0, err
	}
	told := 0
	var first error
	for _, k := range list {
		ok, err := a.remindOpenKey(ctx, k, now)
		if err != nil {
			log.Printf("open key reminder (%s): the owner: %v", k.hint, err)
			if first == nil {
				first = err
			}
			continue
		}
		if ok {
			told++
		}
	}
	return told, first
}

// remindOpenKey marks one key and tells its owner; false when another worker
// had it, or the merchant has no store left to be told at.
func (a *App) remindOpenKey(ctx context.Context, k keyReminder, now time.Time) (bool, error) {
	mark, back := `UPDATE api_keys SET unused_told_at=$2 WHERE id=$1 AND (unused_told_at IS NULL OR unused_told_at < COALESCE(last_used_at, created_at))`,
		`UPDATE api_keys SET unused_told_at=NULL WHERE id=$1 AND unused_told_at=$2`
	at := now
	if k.expires != nil {
		mark, back = `UPDATE api_keys SET expiry_told=$2 WHERE id=$1 AND expires_at=$2 AND expiry_told IS DISTINCT FROM $2`,
			`UPDATE api_keys SET expiry_told=NULL WHERE id=$1 AND expiry_told=$2`
		at = *k.expires
	}
	tag, err := a.DB.Exec(ctx, mark, k.id, at)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	err = func() error {
		var branch int64
		var tz string
		err := a.DB.QueryRow(ctx, `SELECT id, timezone FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL
			ORDER BY id LIMIT 1`, k.merchant).Scan(&branch, &tz)
		if err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		return a.sendPlatformNote(ctx, branch, k.text(now, loc))
	}()
	if isNoRows(err) {
		return false, nil // the merchant has no store left
	}
	if err != nil {
		if _, e := a.DB.Exec(context.WithoutCancel(ctx), back, k.id, at); e != nil {
			log.Printf("open key reminder (%s): put back: %v", k.hint, e)
		}
		return false, err
	}
	return true, nil
}

// text is what the owner reads, with the days in the store's time.
func (k keyReminder) text(now time.Time, loc *time.Location) string {
	if k.expires != nil {
		days := int(math.Ceil(k.expires.Sub(now).Hours() / 24))
		return fmt.Sprintf("开放接口：密钥「%s」（%s）还有 %d 天到期（%s）。到期后用它的程序会被拒绝（401 KEY_EXPIRED）。"+
			"还要用的话，请店主到“设置 › 开放接口”编辑这把密钥，把到期日往后改；不用了就不用管，到期后它自己失效。",
			k.name, k.hint, days, k.expires.In(loc).Format("2006-01-02"))
	}
	last := k.since.In(loc).Format("2006-01-02") + " 建好以后一次都没用过"
	if k.used {
		last = "最后一次是 " + k.since.In(loc).Format("2006-01-02")
	}
	return fmt.Sprintf("开放接口：密钥「%s」（%s）已经 %d 天没有被用过了（%s）。用不着的密钥留着是个隐患，建议店主到“设置 › 开放接口”把它作废；"+
		"还要用的话不用管这条提醒。", k.name, k.hint, int(now.Sub(k.since).Hours()/24), last)
}
