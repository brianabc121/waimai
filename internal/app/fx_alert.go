package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// 汇率页: telling the platform (docs/EXCHANGE_RATE_DESIGN.md §11.4, HL44).
// FX_ALERT_WEBHOOK gets {"text", "content", "kind"} (WeCom, Feishu, Slack
// and the like read one of the two), each kind at most once in 6 hours:
// no read for 6 hours, prices held back, a major money that stopped.

const fxAlertEvery = 6 * time.Hour

func (a *App) fxAlert(ctx context.Context, kind, text string) {
	url := a.fxSetting("FX_ALERT_WEBHOOK")
	if url == "" {
		return
	}
	// claim the kind first: of two workers one sends
	var claimed bool
	err := a.DB.QueryRow(ctx, `UPDATE fx_meta SET alerted = alerted || jsonb_build_object($1::text, now())
		WHERE COALESCE((alerted->>($1::text))::timestamptz, 'epoch') < now() - $2::interval RETURNING true`,
		kind, fmt.Sprintf("%d seconds", int(fxAlertEvery.Seconds()))).Scan(&claimed)
	if err != nil {
		if !isNoRows(err) {
			log.Printf("fx alert: %v", err)
		}
		return
	}
	body, _ := json.Marshal(map[string]any{"text": text, "content": text, "kind": "fx_" + kind})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		log.Printf("fx alert: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		log.Printf("fx alert: %v", err)
		return
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		log.Printf("fx alert: webhook answered %d", res.StatusCode)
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
