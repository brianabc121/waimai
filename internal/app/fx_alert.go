package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 汇率页: telling the platform (docs/EXCHANGE_RATE_DESIGN.md §11.4, HL44).
// FX_ALERT_WEBHOOK gets {"text", "content", "kind"} (WeCom, Feishu, Slack
// and the like read one of the two), each kind at most once in 6 hours:
// no read for 6 hours, prices held back, a major money that stopped.

const fxAlertEvery = 6 * time.Hour

// fxAlertErr is what went wrong without the address: it carries the hook's
// key, and the log is read by more than those who set it (review bea0966
// B53-6).
func fxAlertErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// fxAlert tells it, and says whether the hook took it. One that did not go
// out is not one told: the kind's time is put back, and the next to come up
// is sent (review bea0966 B53-3).
func (a *App) fxAlert(ctx context.Context, kind, text string) (sent bool) {
	hook := a.fxSetting("FX_ALERT_WEBHOOK")
	if hook == "" {
		return false
	}
	// claim the kind first: of two workers one sends
	var before *string
	err := a.DB.QueryRow(ctx, `WITH was AS (SELECT alerted->>($1::text) AS at FROM fx_meta FOR UPDATE)
		UPDATE fx_meta SET alerted = alerted || jsonb_build_object($1::text, now()) FROM was
		WHERE COALESCE(was.at::timestamptz, 'epoch') < now() - $2::interval RETURNING was.at`,
		kind, fmt.Sprintf("%d seconds", int(fxAlertEvery.Seconds()))).Scan(&before)
	if err != nil {
		if !isNoRows(err) {
			log.Printf("fx alert: %v", err)
		}
		return false
	}
	defer func() {
		if sent {
			return
		}
		if _, err := a.DB.Exec(context.WithoutCancel(ctx), `UPDATE fx_meta SET alerted = CASE WHEN $2::text IS NULL
			THEN alerted - $1::text ELSE alerted || jsonb_build_object($1::text, $2::text) END`, kind, before); err != nil {
			log.Printf("fx alert: %v", err)
		}
	}()
	body, _ := json.Marshal(map[string]any{"text": text, "content": text, "kind": "fx_" + kind})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, bytes.NewReader(body))
	if err != nil {
		log.Printf("fx alert: %v", fxAlertErr(err))
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		log.Printf("fx alert: %v", fxAlertErr(err))
		return false
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		log.Printf("fx alert: webhook answered %d", res.StatusCode)
		return false
	}
	return true
}

// fxTellHeld tells of the prices waiting for a person the hook was not told
// of: those that jumped, or the keys' reports (fix). Each read asks again,
// so one the hook did not take, or that came within the 6 hours of another,
// is told later, not never.
func (a *App) fxTellHeld(ctx context.Context, fix bool) {
	if a.fxSetting("FX_ALERT_WEBHOOK") == "" {
		return
	}
	var ids []int64
	var ccy, day, key string
	err := a.DB.QueryRow(ctx, `WITH w AS (SELECT h.id, h.ccy, h.day::text AS day, COALESCE(k.name, '') AS key
			FROM fx_held h LEFT JOIN ops_keys k ON k.id = h.ops_key_id
			WHERE h.status = 'pending' AND NOT h.told AND (h.kind = 'fix') = $1)
		SELECT (SELECT array_agg(id) FROM w), ccy, day, key FROM w ORDER BY id DESC LIMIT 1`, fix).Scan(&ids, &ccy, &day, &key)
	if err != nil {
		if !isNoRows(err) {
			log.Printf("fx alert: %v", err)
		}
		return
	}
	from := ""
	if key != "" {
		from = "接口（" + key + "）"
	}
	kind, text := "held", fmt.Sprintf("汇率页：有 %d 个汇率跳得太多，先扣下了，请到平台后台“系统 → 汇率 → 待确认”看一眼", len(ids))
	if from != "" {
		text = fmt.Sprintf("汇率页：%s推的汇率跳得太多，先扣下了（共 %d 个在等），请到平台后台“系统 → 汇率 → 待确认”看一眼", from, len(ids))
	}
	if fix {
		kind = "fix"
		text = fmt.Sprintf("汇率页：%s报 %s %s 的汇率不对（共 %d 个在等），请到平台后台“系统 → 汇率 → 待确认”看一眼", from, ccy, day, len(ids))
	}
	if !a.fxAlert(ctx, kind, text) {
		return
	}
	if _, err := a.DB.Exec(ctx, `UPDATE fx_held SET told = true WHERE id = ANY($1)`, ids); err != nil {
		log.Printf("fx alert: %v", err)
	}
}

// fxAlertStale tells when a major money has not moved for more than four
// trading days, once the history is in, and when a pushed one has not.
func (a *App) fxAlertStale(ctx context.Context) {
	// a currency the platform pushes that it stopped pushing (YY85)
	if pushed, err := a.fxStalePushed(ctx); err == nil && len(pushed) > 0 {
		a.fxAlert(ctx, "stale_push", "汇率页：这些接口推送的货币超过 4 个交易日没有新价："+strings.Join(pushed, "、"))
	}
	var done bool
	if err := a.DB.QueryRow(ctx, `SELECT backfill_done FROM fx_meta`).Scan(&done); err != nil || !done {
		return
	}
	stale, err := a.fxStaleMajors(ctx)
	if err != nil || len(stale) == 0 {
		return
	}
	a.fxAlert(ctx, "stale", "汇率页：这些主流货币超过 4 个交易日没有新价："+strings.Join(stale, "、"))
}
