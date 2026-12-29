package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The open API's alerts (docs/OPEN_API_DESIGN.md §9.5, Q22). The worker
// looks every minute at what the request log, the minute counts, the pushed
// orders and the webhook addresses say; what holds opens an alert, one open
// at a time for a thing. An alert is told once: to the alert webhook (the
// one the balance books use, WALLET_ALERT_WEBHOOK) and, when it is about a
// merchant's key or address, to the store owner in the platform's messages.
// It shows on the platform's 开放平台 with a red dot until an administrator
// clicks 知道了. One that has not held for 30 minutes closes; one that holds
// again within 6 hours of closing opens again without being told again.

// The kinds of alert.
const (
	AlertErrors         = "errors"          // a caller's 5xx: more than 5% and more than 20 in 5 minutes
	AlertLimited        = "limited"         // a caller limited more than 1,000 times in 5 minutes
	AlertPushRefused    = "push_refused"    // a partner's pushes refused more than 5 times in 5 minutes
	AlertMismatch       = "mismatch"        // a partner's pushes 金额不符: more than 5% (and 3) in 24 hours
	AlertWebhookFailing = "webhook_failing" // a webhook address failing for more than 24 hours
	AlertKeyCountries   = "key_countries"   // a key called from 3 countries or more in an hour
	AlertRevokedTried   = "revoked_tried"   // a revoked key still tried in the last hour
	AlertBusy           = "busy"            // the server made the open API wait (§8.5)
	// a source of the platform's accounts whose licence ends within 14 days (docs/OPS_API_DESIGN.md YY94)
	AlertOpsSourceEnding = "ops_source_ending"
	// the accounts paused by the watch, waiting for the back office (YY24)
	AlertOpsAccountWatch = "ops_account_watch"
	// a batch with more than 20% (and 5) refused, the day it finished (YY9)
	AlertOpsJobRefused = "ops_job_refused"
	// a city with more of the accounts' posts today than it may have
	AlertOpsCityOver = "ops_city_over"
	// a revoked key of the platform still tried in the last hour
	AlertOpsKeyTried = "ops_key_tried"
)

const (
	alertWindow       = 5 * time.Minute
	alertErrMin       = 20
	alertLimitedMin   = 1000
	alertRefusedMin   = 5
	alertMismatchMin  = 3
	alertMismatchDay  = 24 * time.Hour
	alertWebhookAfter = 24 * time.Hour
	alertCountriesMin = 3
	alertKeyWindow    = time.Hour
	// alertQuiet closes an alert that has not held for so long; alertAgain
	// opens one closed less than so long ago again, untold.
	alertQuiet = 30 * time.Minute
	alertAgain = 6 * time.Hour
	// alertKept is how long closed alerts are kept.
	alertKept = 90 * 24 * time.Hour
)

// alertHit is what one look found to hold.
type alertHit struct {
	kind                             string
	key, partner, endpoint, merchant int64
	facts                            map[string]any
}

// OpenAlertsCheck is the worker's look: it opens, keeps and closes the
// alerts, then tells what was opened. It returns how many it opened.
func (a *App) OpenAlertsCheck(ctx context.Context) (int, error) {
	hits, err := a.openAlertHits(ctx)
	if err != nil {
		return 0, err
	}
	opened := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		opened = 0
		// one look at a time, whichever worker
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('open_alerts'))`).Scan(&mine); err != nil || !mine {
			return err
		}
		for _, h := range hits {
			facts, err := json.Marshal(h.facts)
			if err != nil {
				return err
			}
			args := []any{h.kind, h.key, h.partner, h.endpoint, facts}
			// still so
			tag, err := tx.Exec(ctx, `UPDATE open_alerts SET seen_at = now(), facts = $5 WHERE closed_at IS NULL
				AND kind = $1 AND key_id = $2 AND partner_id = $3 AND endpoint_id = $4`, args...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				continue
			}
			// so again soon after it closed: the same alert, not told again
			tag, err = tx.Exec(ctx, `UPDATE open_alerts SET closed_at = NULL, seen_at = now(), facts = $5
				WHERE id = (SELECT id FROM open_alerts WHERE kind = $1 AND key_id = $2 AND partner_id = $3 AND endpoint_id = $4
					AND closed_at > $6 ORDER BY id DESC LIMIT 1)`, append(args, time.Now().Add(-alertAgain))...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO open_alerts (kind, key_id, partner_id, endpoint_id, merchant_id, facts)
				VALUES ($1, $2, $3, $4, $6, $5)`, append(args, h.merchant)...); err != nil {
				return err
			}
			opened++
		}
		if _, err := tx.Exec(ctx, `UPDATE open_alerts SET closed_at = now() WHERE closed_at IS NULL
			AND seen_at < $1`, time.Now().Add(-alertQuiet)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM open_alerts WHERE closed_at < $1`, time.Now().Add(-alertKept))
		return err
	})
	if err != nil {
		return 0, err
	}
	a.tellOpenAlerts(ctx)
	return opened, nil
}

// openAlertHits is what holds now, each thing once a kind.
func (a *App) openAlertHits(ctx context.Context) ([]alertHit, error) {
	var hits []alertHit
	// a caller's errors and limits, from the minute counts every process writes
	if err := rowsEach(ctx, a.DB, `SELECT s.key_id, s.partner_id, COALESCE(k.merchant_id, max(s.merchant_id)), sum(s.count)::bigint,
			COALESCE(sum(s.count) FILTER (WHERE s.class = 5), 0)::bigint, sum(s.limited)::bigint
		FROM open_api_stats s LEFT JOIN api_keys k ON k.id = s.key_id
		WHERE s.grain = 'm' AND s.bucket > $1 AND (s.key_id <> 0 OR s.partner_id <> 0)
		GROUP BY s.key_id, s.partner_id, k.merchant_id`, []any{time.Now().Add(-alertWindow)}, func(r pgx.Rows) error {
		var key, partner, merchant, calls, c5, limited int64
		if err := r.Scan(&key, &partner, &merchant, &calls, &c5, &limited); err != nil {
			return err
		}
		if c5 > alertErrMin && c5*100 > 5*calls {
			hits = append(hits, alertHit{kind: AlertErrors, key: key, partner: partner, merchant: merchant,
				facts: map[string]any{"calls": calls, "c5": c5}})
		}
		if limited > alertLimitedMin {
			hits = append(hits, alertHit{kind: AlertLimited, key: key, partner: partner, merchant: merchant,
				facts: map[string]any{"calls": calls, "limited": limited}})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// a partner's pushes refused (not limited: that is the line above)
	if err := rowsEach(ctx, a.DB, `SELECT partner_id, CASE WHEN code = '' THEN 'HTTP_' || status ELSE code END, count(*)
		FROM open_api_requests WHERE at > $1 AND partner_id <> 0 AND method = 'POST' AND route = $2
			AND status >= 400 AND status <> 429
		GROUP BY 1, 2 ORDER BY 1, 3 DESC, 2`, []any{time.Now().Add(-alertWindow), PushRoute}, func(r pgx.Rows) error {
		var partner, n int64
		var code string
		if err := r.Scan(&partner, &code, &n); err != nil {
			return err
		}
		if len(hits) > 0 && hits[len(hits)-1].kind == AlertPushRefused && hits[len(hits)-1].partner == partner {
			h := &hits[len(hits)-1]
			h.facts["refused"] = h.facts["refused"].(int64) + n
			h.facts["codes"] = append(h.facts["codes"].([]map[string]any), map[string]any{"code": code, "count": n})
			return nil
		}
		hits = append(hits, alertHit{kind: AlertPushRefused, partner: partner,
			facts: map[string]any{"refused": n, "codes": []map[string]any{{"code": code, "count": n}}}})
		return nil
	}); err != nil {
		return nil, err
	}
	kept := hits[:0]
	for _, h := range hits {
		if h.kind != AlertPushRefused || h.facts["refused"].(int64) > alertRefusedMin {
			kept = append(kept, h)
		}
	}
	hits = kept
	// a partner's pushes whose amounts disagree
	if err := rowsEach(ctx, a.DB, `SELECT partner_id, count(*), count(*) FILTER (WHERE amount_check = 'mismatch')
		FROM platform_pushes WHERE created_at > $1 GROUP BY 1`, []any{time.Now().Add(-alertMismatchDay)}, func(r pgx.Rows) error {
		var partner, pushed, mismatch int64
		if err := r.Scan(&partner, &pushed, &mismatch); err != nil {
			return err
		}
		if mismatch >= alertMismatchMin && mismatch*100 > 5*pushed {
			hits = append(hits, alertHit{kind: AlertMismatch, partner: partner, facts: map[string]any{"pushed": pushed, "mismatch": mismatch}})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// a webhook address failing for a day: in two more it turns itself off (§6.8)
	if err := rowsEach(ctx, a.DB, `SELECT id, merchant_id, url, failing_since, last_fail_at FROM webhook_endpoints
		WHERE deleted_at IS NULL AND status = 'active' AND failing_since < $1`, []any{time.Now().Add(-alertWebhookAfter)}, func(r pgx.Rows) error {
		var id, merchant int64
		var url string
		var since time.Time
		var last *time.Time
		if err := r.Scan(&id, &merchant, &url, &since, &last); err != nil {
			return err
		}
		hits = append(hits, alertHit{kind: AlertWebhookFailing, endpoint: id, merchant: merchant,
			facts: map[string]any{"url": url, "failing_since": since, "last_fail_at": last}})
		return nil
	}); err != nil {
		return nil, err
	}
	// a key called from many countries in an hour, as the CDN says
	if err := rowsEach(ctx, a.DB, `SELECT r.key_id, k.merchant_id, array_agg(DISTINCT r.country ORDER BY r.country)
		FROM open_api_requests r JOIN api_keys k ON k.id = r.key_id
		WHERE r.at > $1 AND r.key_id <> 0 AND r.country <> '' AND r.code NOT IN ('KEY_REVOKED', 'KEY_EXPIRED', 'KEY_PAUSED')
		GROUP BY 1, 2 HAVING count(DISTINCT r.country) >= $2`, []any{time.Now().Add(-alertKeyWindow), alertCountriesMin},
		func(r pgx.Rows) error {
			var key, merchant int64
			var countries []string
			if err := r.Scan(&key, &merchant, &countries); err != nil {
				return err
			}
			hits = append(hits, alertHit{kind: AlertKeyCountries, key: key, merchant: merchant, facts: map[string]any{"countries": countries}})
			return nil
		}); err != nil {
		return nil, err
	}
	// a revoked key still tried
	if err := rowsEach(ctx, a.DB, `SELECT r.key_id, k.merchant_id, count(*), max(r.at), (array_agg(r.ip ORDER BY r.at DESC))[1]
		FROM open_api_requests r JOIN api_keys k ON k.id = r.key_id
		WHERE r.at > $1 AND r.key_id <> 0 AND r.code = 'KEY_REVOKED' GROUP BY 1, 2`, []any{time.Now().Add(-alertKeyWindow)},
		func(r pgx.Rows) error {
			var key, merchant, n int64
			var last time.Time
			var ip string
			if err := r.Scan(&key, &merchant, &n, &last, &ip); err != nil {
				return err
			}
			hits = append(hits, alertHit{kind: AlertRevokedTried, key: key, merchant: merchant,
				facts: map[string]any{"tries": n, "last_at": last, "last_ip": ip}})
			return nil
		}); err != nil {
		return nil, err
	}
	// the server made the open API wait
	var busy int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM open_api_requests WHERE at > $1 AND code = 'SERVER_BUSY'`,
		time.Now().Add(-alertWindow)).Scan(&busy); err != nil {
		return nil, err
	}
	if busy > 0 {
		hits = append(hits, alertHit{kind: AlertBusy, facts: map[string]any{"refused": busy}})
	}
	ending, err := opsSourcesEnding(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if len(ending) > 0 {
		hits = append(hits, alertHit{kind: AlertOpsSourceEnding, facts: map[string]any{"sources": ending}})
	}
	ops, err := a.opsAlertHits(ctx)
	if err != nil {
		return nil, err
	}
	return append(hits, ops...), nil
}

// ---- telling ----

// ownerHears is which alerts the store owner hears of too: those about a
// key or an address of the merchant's.
func ownerHears(kind string, key, endpoint int64) bool {
	switch kind {
	case AlertErrors, AlertLimited:
		return key != 0
	case AlertWebhookFailing:
		return endpoint != 0
	case AlertKeyCountries, AlertRevokedTried:
		return true
	}
	return false
}

// tellOpenAlerts tells the open alerts nobody was told of: the alert webhook
// (tried again each look until it answers), the owner once.
func (a *App) tellOpenAlerts(ctx context.Context) {
	list, err := a.openAlertList(ctx, `a.closed_at IS NULL AND (a.sent_at IS NULL OR a.noted_at IS NULL AND a.merchant_id <> 0)`, nil, 100)
	if err != nil {
		log.Printf("open alerts: %v", err)
		return
	}
	url := a.walletAlertURL()
	for _, al := range list {
		if al.SentAt == nil && url != "" {
			a.sendOpenAlert(ctx, url, al)
		}
		if al.NotedAt == nil && al.MerchantID != 0 && ownerHears(al.Kind, al.KeyID, al.EndpointID) {
			a.noteOpenAlert(ctx, al)
		}
	}
}

// sendOpenAlert posts one alert to the alert webhook, as the books' alarm
// does ({"text", "content"} for chat bots, the alert itself for programs).
func (a *App) sendOpenAlert(ctx context.Context, url string, al OpenAlert) {
	var mine bool
	if err := a.DB.QueryRow(ctx, `UPDATE open_alerts SET sent_at = now() WHERE id = $1 AND sent_at IS NULL RETURNING true`,
		al.ID).Scan(&mine); err != nil || !mine {
		return // another worker took it
	}
	text := "河马点餐 开放平台告警：" + al.Text()
	body, _ := json.Marshal(map[string]any{"text": text, "content": text, "open_alert": al})
	ok := false
	if req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body)); err == nil {
		req.Header.Set("Content-Type", "application/json")
		if res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req); err == nil {
			res.Body.Close()
			ok = res.StatusCode < 300
			if !ok {
				log.Printf("open alert %d: the webhook answered %d", al.ID, res.StatusCode)
			}
		} else {
			log.Printf("open alert %d: %v", al.ID, err)
		}
	}
	if !ok {
		// tried again at the next look
		if _, err := a.DB.Exec(ctx, `UPDATE open_alerts SET sent_at = NULL WHERE id = $1`, al.ID); err != nil {
			log.Printf("open alert %d: %v", al.ID, err)
		}
	}
}

// noteOpenAlert tells the store owner, in the platform's messages to their
// first store, once.
func (a *App) noteOpenAlert(ctx context.Context, al OpenAlert) {
	var branch int64
	err := a.DB.QueryRow(ctx, `WITH t AS (UPDATE open_alerts SET noted_at = now() WHERE id = $1 AND noted_at IS NULL RETURNING merchant_id)
		SELECT b.id FROM t JOIN branches b ON b.merchant_id = t.merchant_id AND b.deleted_at IS NULL ORDER BY b.id LIMIT 1`,
		al.ID).Scan(&branch)
	if isNoRows(err) {
		return // another worker took it, or the merchant has no store left
	} else if err != nil {
		log.Printf("open alert %d: %v", al.ID, err)
		return
	}
	if err := a.sendPlatformNote(ctx, branch, al.OwnerText()); err != nil {
		log.Printf("open alert %d: the owner: %v", al.ID, err)
	}
}

// ---- what the platform sees ----

// OpenAlert is one alert.
type OpenAlert struct {
	ID         int64          `json:"id"`
	Kind       string         `json:"kind"`
	KeyID      int64          `json:"key_id"`
	KeyName    string         `json:"key_name"`
	PartnerID  int64          `json:"partner_id"`
	Partner    string         `json:"partner"`
	EndpointID int64          `json:"endpoint_id"`
	MerchantID int64          `json:"merchant_id"`
	Merchant   string         `json:"merchant"`
	Facts      map[string]any `json:"facts"`
	OpenedAt   time.Time      `json:"opened_at"`
	SeenAt     time.Time      `json:"seen_at"`
	ClosedAt   *time.Time     `json:"closed_at"`
	SentAt     *time.Time     `json:"sent_at"`
	NotedAt    *time.Time     `json:"noted_at"`
	ReadAt     *time.Time     `json:"read_at"`
}

func (a *App) openAlertList(ctx context.Context, where string, args []any, limit int) ([]OpenAlert, error) {
	out := []OpenAlert{}
	err := rowsEach(ctx, a.DB, `SELECT a.id, a.kind, a.key_id, COALESCE(k.name, ''), a.partner_id, COALESCE(p.name, ''),
			a.endpoint_id, a.merchant_id, COALESCE(m.name, ''), a.facts, a.opened_at, a.seen_at, a.closed_at, a.sent_at,
			a.noted_at, a.read_at
		FROM open_alerts a LEFT JOIN api_keys k ON k.id = a.key_id LEFT JOIN open_partners p ON p.id = a.partner_id
		LEFT JOIN merchants m ON m.id = a.merchant_id
		WHERE `+where+` ORDER BY a.opened_at DESC, a.id DESC LIMIT `+fmt.Sprint(limit), args, func(r pgx.Rows) error {
		var x OpenAlert
		if err := r.Scan(&x.ID, &x.Kind, &x.KeyID, &x.KeyName, &x.PartnerID, &x.Partner, &x.EndpointID, &x.MerchantID, &x.Merchant,
			&x.Facts, &x.OpenedAt, &x.SeenAt, &x.ClosedAt, &x.SentAt, &x.NotedAt, &x.ReadAt); err != nil {
			return err
		}
		if x.Facts == nil {
			x.Facts = map[string]any{}
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// OpenAlerts is the platform's view: what is open, what closed in the last
// 7 days, and how many open ones nobody has clicked 知道了 on.
type OpenAlerts struct {
	Open   []OpenAlert `json:"open"`
	Recent []OpenAlert `json:"recent"`
	Unread int         `json:"unread"`
	// Webhook says whether the alert webhook is set: without it the alerts
	// are only seen here.
	Webhook bool `json:"webhook"`
}

func (a *App) AdminOpenAlerts(ctx context.Context) (*OpenAlerts, error) {
	out := &OpenAlerts{Webhook: a.walletAlertURL() != ""}
	var err error
	if out.Open, err = a.openAlertList(ctx, `a.closed_at IS NULL`, nil, 200); err != nil {
		return nil, err
	}
	if out.Recent, err = a.openAlertList(ctx, `a.closed_at IS NOT NULL AND a.closed_at > now() - interval '7 days'`, nil, 50); err != nil {
		return nil, err
	}
	for _, x := range out.Open {
		if x.ReadAt == nil {
			out.Unread++
		}
	}
	return out, nil
}

// OpenAlertsUnread is the red dot's number.
func (a *App) OpenAlertsUnread(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM open_alerts WHERE closed_at IS NULL AND read_at IS NULL`).Scan(&n)
	return n, err
}

// ReadOpenAlert is 知道了: the red dot goes; the alert stays while it holds.
func (a *App) ReadOpenAlert(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, `UPDATE open_alerts SET read_at = COALESCE(read_at, now()), read_by = COALESCE(read_by, $2)
			WHERE id = $1 RETURNING kind`, id, actor.ID).Scan(&kind)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "open_alert.read", "open_alert", id, map[string]any{"kind": kind})
	})
}

// ---- the words ----

func factInt(f map[string]any, k string) int64 {
	switch v := f[k].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}

func factStr(f map[string]any, k string) string {
	s, _ := f[k].(string)
	return s
}

func factStrs(f map[string]any, k string) []string {
	var out []string
	switch v := f[k].(type) {
	case []string:
		out = v
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

func share(part, whole int64) string {
	if whole == 0 {
		return "0%"
	}
	return fmt.Sprintf("%.1f%%", float64(part)*100/float64(whole))
}

// who names what an alert is about, for the platform.
func (al OpenAlert) who() string {
	switch {
	case al.KeyID != 0:
		return fmt.Sprintf("商户「%s」的密钥「%s」", al.Merchant, al.KeyName)
	case al.PartnerID != 0:
		return fmt.Sprintf("接入方「%s」", al.Partner)
	case al.EndpointID != 0:
		return fmt.Sprintf("商户「%s」的 Webhook 地址 %s", al.Merchant, factStr(al.Facts, "url"))
	}
	return "开放接口"
}

// Text is the alert in a line, for the platform (the alert webhook).
func (al OpenAlert) Text() string {
	f := al.Facts
	switch al.Kind {
	case AlertErrors:
		return fmt.Sprintf("%s 5 分钟内出错（5xx）%d 次，占 %s", al.who(), factInt(f, "c5"), share(factInt(f, "c5"), factInt(f, "calls")))
	case AlertLimited:
		return fmt.Sprintf("%s 5 分钟内被限流 %d 次，多半是程序出错在不停地重试", al.who(), factInt(f, "limited"))
	case AlertPushRefused:
		return fmt.Sprintf("%s 5 分钟内推单被拒 %d 张", al.who(), factInt(f, "refused"))
	case AlertMismatch:
		return fmt.Sprintf("%s 24 小时内推单 %d 张，金额不符 %d 张（%s）", al.who(), factInt(f, "pushed"), factInt(f, "mismatch"),
			share(factInt(f, "mismatch"), factInt(f, "pushed")))
	case AlertWebhookFailing:
		return fmt.Sprintf("%s 连续失败超过 24 小时，失败满 3 天会自动停用", al.who())
	case AlertKeyCountries:
		c := factStrs(f, "countries")
		return fmt.Sprintf("%s 1 小时内从 %d 个国家调用（%s），可能泄露了", al.who(), len(c), strings.Join(c, "、"))
	case AlertRevokedTried:
		return fmt.Sprintf("已作废的%s 1 小时内还被试了 %d 次，最近一次来自 %s", al.who(), factInt(f, "tries"), factStr(f, "last_ip"))
	case AlertBusy:
		return fmt.Sprintf("服务器忙，开放接口在让路：5 分钟内 %d 次请求回了 503 SERVER_BUSY", factInt(f, "refused"))
	case AlertOpsSourceEnding:
		return fmt.Sprintf("运营内容的来源授权 14 天内到期：%s。到期后用它的内容自动收起来，要续就到“社区管理 › 冷启动 › 来源”改到期日", strings.Join(factStrs(f, "sources"), "、"))
	case AlertOpsAccountWatch:
		return fmt.Sprintf("运营号被举报或拉黑太多，已经自动暂停：%s。看过以后到“社区管理 › 冷启动 › 运营号”恢复，密钥不能自己恢复", strings.Join(factStrs(f, "accounts"), "、"))
	case AlertOpsJobRefused:
		return fmt.Sprintf("运营批量任务被拦下的超过两成：%s。多半是来源或内容有问题，看“冷启动 › 批量任务”", strings.Join(factStrs(f, "jobs"), "、"))
	case AlertOpsCityOver:
		return fmt.Sprintf("今天运营动态超过城市上限：%s。多半是上限改小了，或者真实动态少了", strings.Join(factStrs(f, "cities"), "、"))
	case AlertOpsKeyTried:
		return fmt.Sprintf("1 小时内有运营密钥被拒：%s。看看是不是还有脚本没换新密钥、换了服务器，或者密钥泄露了", strings.Join(factStrs(f, "keys"), "、"))
	}
	return al.Kind
}

// OwnerText is what the store owner reads in the platform's messages.
func (al OpenAlert) OwnerText() string {
	f := al.Facts
	switch al.Kind {
	case AlertErrors:
		return fmt.Sprintf("开放接口：密钥「%s」最近 5 分钟有 %d 次请求出错（我们这边回了 5xx）。平台已经在查；你们的程序请按 Retry-After 稍后再试。出错的请求可以在“设置 › 开放接口 › 调用记录”里看到。",
			al.KeyName, factInt(f, "c5"))
	case AlertLimited:
		return fmt.Sprintf("开放接口：密钥「%s」最近 5 分钟被限流 %d 次，多半是对接的程序出错在不停地重试。请让对接的人看看“设置 › 开放接口 › 调用记录”里被限流的请求，收到 429 时按 Retry-After 等一等再试。",
			al.KeyName, factInt(f, "limited"))
	case AlertWebhookFailing:
		return fmt.Sprintf("开放接口：Webhook 地址 %s 已经连续 24 小时以上一次都没收成功，失败满 3 天会自动停用。请到“设置 › 开放接口 › Webhook”看看出错原因。",
			factStr(f, "url"))
	case AlertKeyCountries:
		c := factStrs(f, "countries")
		return fmt.Sprintf("开放接口：密钥「%s」1 小时内从 %d 个国家调用（%s）。如果不都是你们自己的服务器，密钥可能泄露了，请马上到“设置 › 开放接口”把它作废，再建一把新的。",
			al.KeyName, len(c), strings.Join(c, "、"))
	case AlertRevokedTried:
		return fmt.Sprintf("开放接口：已经作废的密钥「%s」1 小时内还被试了 %d 次（最近一次来自 %s）。如果是你们还没换的程序，请换上新密钥；如果不是，这把密钥泄露过，好在作废后已经用不了。",
			al.KeyName, factInt(f, "tries"), factStr(f, "last_ip"))
	}
	return al.Text()
}
