package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The relay pool as the platform keeps it (docs/AI_RELAY_POOL_DESIGN.md
// §8, §10, §11): the relays and their keys in ai_relays and ai_relay_keys,
// what happened to the lines in ai_relay_events, and the back office's page
// of them.

// relaySyncEvery is how often a process reads what the others learned of
// the lines (§11.3).
const relaySyncEvery = 5 * time.Second

// poolRows are the lines the pool is built from. pooled: the platform has
// relays (even if none of them works); without any, the environment's line
// is the model service.
type poolRows struct {
	pooled bool
	specs  []lineSpec
}

func relayKeySealName(id int64) string { return "ai_relay_key:" + strconv.FormatInt(id, 10) }

// readRelayPool reads the relays and their keys, and the signature that
// changes when the administrator changes any of them.
func (a *App) readRelayPool(ctx context.Context, q Querier) (*poolRows, string, error) {
	rows, err := q.Query(ctx, `SELECT r.id, r.name, r.kind, r.protocol, r.base_url, r.tier, r.weight, r.models_mode, r.models,
			r.model_map, r.price_ratio::float8, r.can_pdf, r.can_batch, r.enabled, r.web_model, r.web_only, r.chat_ok,
			k.id, k.secret, COALESCE(k.hint, ''), COALESCE(k.rpm, 0), COALESCE(k.tpm, 0), COALESCE(k.daily_usd, 0)::float8,
			COALESCE(k.max_inflight, 0), COALESCE(k.enabled, false), COALESCE(k.state, 'ok'), COALESCE(k.state_reason, ''),
			k.cool_until, COALESCE(k.cool_reason, ''), COALESCE(k.learned_rpm, 0), COALESCE(k.learned_tpm, 0)
		FROM ai_relays r LEFT JOIN ai_relay_keys k ON k.relay_id = r.id AND k.deleted_at IS NULL
		WHERE r.deleted_at IS NULL ORDER BY r.tier, r.id, k.id`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := &poolRows{}
	for rows.Next() {
		var s lineSpec
		var mode string
		var mapJSON []byte
		var keyID *int64
		var sealed []byte
		if err := rows.Scan(&s.RelayID, &s.RelayName, &s.Kind, &s.Protocol, &s.BaseURL, &s.Tier, &s.Weight, &mode, &s.Models,
			&mapJSON, &s.Ratio, &s.CanPDF, &s.CanBatch, &s.RelayOn, &s.WebModel, &s.WebOnly, &s.ChatOK, &keyID, &sealed, &s.Hint, &s.RPM, &s.TPM, &s.DailyUSD,
			&s.MaxInflight, &s.KeyOn, &s.State, &s.StateReason, &s.CoolUntil, &s.CoolReason, &s.LearnedRPM, &s.LearnedTPM); err != nil {
			return nil, "", err
		}
		out.pooled = true
		if keyID == nil {
			continue // a relay without a key has no line
		}
		s.KeyID, s.ModelsAll = *keyID, mode == "all"
		_ = json.Unmarshal(mapJSON, &s.ModelMap)
		if s.Key, err = a.openSetting(ctx, relayKeySealName(s.KeyID), sealed); err != nil {
			continue // sealed with another APP_SECRET: shown on the page
		}
		out.specs = append(out.specs, s)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	sig, err := a.relayPoolSig(ctx, q)
	return out, sig, err
}

// relayPoolSig changes whenever the administrator changes a relay or a key
// (not when the pool rests or turns off a key: SyncRelayPool reads those).
func (a *App) relayPoolSig(ctx context.Context, q Querier) (string, error) {
	var rn, kn int64
	var rt, kt *time.Time
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM ai_relays WHERE deleted_at IS NULL),
			(SELECT max(updated_at) FROM ai_relays),
			(SELECT count(*) FROM ai_relay_keys WHERE deleted_at IS NULL),
			(SELECT max(updated_at) FROM ai_relay_keys)`).Scan(&rn, &rt, &kn, &kt); err != nil {
		return "", err
	}
	stamp := func(t *time.Time) int64 {
		if t == nil {
			return 0
		}
		return t.UnixMicro()
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d/%d/%d/%d", rn, stamp(rt), kn, stamp(kt)))
	return fmt.Sprintf("|pool:%x", sum[:8]), nil
}

// reloadPool puts a change of the relays in use at once.
func (a *App) reloadPool(ctx context.Context) error { return a.ReloadSettings(ctx) }

// ---- moving the old settings (§10) ----

// migrateRelaySettings moves the relay and the Anthropic key saved on the
// keys page into the pool, once: the relay becomes "中转站 1" (main tier),
// Anthropic's key "Anthropic 官方" in the last resort tier (Q4). The saved
// settings stay, unread, so that an older version still finds them.
func (a *App) migrateRelaySettings(ctx context.Context) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ai_relay_migrate'))`); err != nil {
			return err
		}
		var some bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_relays)`).Scan(&some); err != nil || some {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT key, value FROM platform_settings
			WHERE key IN ('AI_RELAY_PROTOCOL', 'AI_RELAY_BASE_URL', 'AI_RELAY_API_KEY', 'ANTHROPIC_API_KEY')`)
		if err != nil {
			return err
		}
		vals := map[string]string{}
		for rows.Next() {
			var k string
			var sealed []byte
			if err := rows.Scan(&k, &sealed); err != nil {
				rows.Close()
				return err
			}
			if v, err := a.openSetting(ctx, k, sealed); err == nil {
				vals[k] = strings.TrimSpace(v)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if base := vals["AI_RELAY_BASE_URL"]; base != "" {
			protocol := strings.ToLower(vals["AI_RELAY_PROTOCOL"])
			if !validRelayProtocol(protocol) {
				protocol = "anthropic"
			}
			if _, err := relayBase(protocol, base); err == nil {
				// it takes the customers' chats as the line it replaces did
				// (review 5b80f72 B23-7)
				id, err := insertRelay(ctx, tx, AIRelayInput{Name: "中转站 1", Kind: "relay", Protocol: protocol, BaseURL: base,
					Tier: 1, Weight: 100, ModelsMode: "all", PriceRatio: 1, ChatOK: a.base.AIRelayChatOK || makerHost(base)}, 0)
				if err != nil {
					return err
				}
				if _, err := a.insertRelayKey(ctx, tx, id, AIRelayKeyInput{Key: vals["AI_RELAY_API_KEY"], Note: "从密钥设置迁来"}); err != nil {
					return err
				}
				if err := relayEventTx(ctx, tx, id, 0, "admin", "moved from the keys page", 0, ""); err != nil {
					return err
				}
			}
		}
		if key := vals["ANTHROPIC_API_KEY"]; key != "" {
			id, err := insertRelay(ctx, tx, AIRelayInput{Name: "Anthropic 官方", Kind: "anthropic", Protocol: "anthropic",
				BaseURL: anthropicBaseURL, Tier: 3, Weight: 100, ModelsMode: "all", PriceRatio: 1}, 0)
			if err != nil {
				return err
			}
			if _, err := a.insertRelayKey(ctx, tx, id, AIRelayKeyInput{Key: key, Note: "从密钥设置迁来"}); err != nil {
				return err
			}
			if err := relayEventTx(ctx, tx, id, 0, "admin", "moved from the keys page", 0, ""); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- what the pool learned, kept ----

// lineEvent keeps what happened to a line: the key's row, the relay's
// model, the line record, and an alert when a key was turned off.
func (a *App) lineEvent(ctx context.Context, e lineEvent) {
	if e.KeyID == 0 {
		if e.Kind != "" {
			log.Printf("ai pool: the environment's line: %s %s", e.Kind, e.Detail)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var cool *time.Time
	if e.Cool != nil && !e.Cool.IsZero() {
		cool = e.Cool
	}
	if _, err := a.DB.Exec(ctx, `UPDATE ai_relay_keys SET
			cool_until = CASE WHEN $2 THEN $3 ELSE cool_until END,
			cool_reason = CASE WHEN $2 THEN $4 ELSE cool_reason END,
			state = CASE WHEN $5 <> '' THEN $5 ELSE state END,
			state_reason = CASE WHEN $5 <> '' THEN $6 ELSE state_reason END,
			state_at = CASE WHEN $5 <> '' AND $5 <> state THEN now() ELSE state_at END,
			next_check_at = CASE WHEN $7::timestamptz IS NOT NULL THEN $7 WHEN $5 = 'ok' THEN NULL ELSE next_check_at END,
			learned_rpm = CASE WHEN $8 > 0 THEN $8 ELSE learned_rpm END,
			learned_tpm = CASE WHEN $9 > 0 THEN $9 ELSE learned_tpm END,
			learned_at = CASE WHEN $8 > 0 OR $9 > 0 THEN now() ELSE learned_at END
		WHERE id = $1`, e.KeyID, e.Cool != nil, cool, e.CoolReason, e.State, e.StateReason, e.NextCheck,
		e.LearnedRPM, e.LearnedTPM); err != nil {
		log.Printf("ai pool: key %d: %v", e.KeyID, err)
	}
	if e.ModelOff != nil && e.Model != "" {
		if _, err := a.DB.Exec(ctx, `INSERT INTO ai_relay_model_off (relay_id, model, until, reason) VALUES ($1, $2, $3, $4)
			ON CONFLICT (relay_id, model) DO UPDATE SET until = EXCLUDED.until, reason = EXCLUDED.reason`,
			e.RelayID, firstRunes(e.Model, 100), *e.ModelOff, firstRunes(e.Detail, 200)); err != nil {
			log.Printf("ai pool: model off: %v", err)
		}
	}
	if e.Kind != "" {
		model := ""
		if e.Kind == "model_off" || e.Kind == "disabled" {
			model = e.Model
		}
		if err := relayEventTx(ctx, a.DB, e.RelayID, e.KeyID, e.Kind, e.Detail, e.CallID, model); err != nil {
			log.Printf("ai pool: event: %v", err)
		}
	}
	if e.Kind == "disabled" {
		go a.alertKeyOff(e.KeyID, e.State)
	}
}

func relayEventTx(ctx context.Context, q Querier, relayID, keyID int64, kind, detail string, callID int64, model string) error {
	_, err := q.Exec(ctx, `INSERT INTO ai_relay_events (relay_id, key_id, kind, detail, call_id, model) VALUES ($1, $2, $3, $4, $5, $6)`,
		nullID(relayID), nullID(keyID), kind, firstRunes(detail, 300), nullID(callID), firstRunes(model, 100))
	return err
}

func (a *App) adminRelayEvent(ctx context.Context, q Querier, actor AdminActor, relayID, keyID int64, kind, detail string) error {
	_, err := q.Exec(ctx, `INSERT INTO ai_relay_events (relay_id, key_id, kind, detail, actor_id, actor_name)
		VALUES ($1, $2, $3, $4, $5, $6)`, nullID(relayID), nullID(keyID), kind, firstRunes(detail, 300), nullID(actor.ID),
		firstRunes(a.adminName(ctx, actor.ID), 80))
	return err
}

func (a *App) merchantOfBranch(ctx context.Context, branchID int64) int64 {
	var id int64
	_ = a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, branchID).Scan(&id)
	return id
}

// ---- alerts (§7.2) ----

func (a *App) alertWebhook() string {
	g := a.aiGateway()
	if g == nil {
		return ""
	}
	return g.rules.Webhook
}

// alertKeyOff tells AI_ALERT_WEBHOOK that a key was turned off, at most
// once in 6 hours for the same key. Only the relay and the key's last four
// characters are sent.
func (a *App) alertKeyOff(keyID int64, state string) {
	url := a.alertWebhook()
	if url == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var relay, hint string
	err := a.DB.QueryRow(ctx, `UPDATE ai_relay_keys k SET alerted_at = now() FROM ai_relays r
		WHERE k.id = $1 AND r.id = k.relay_id AND (k.alerted_at IS NULL OR k.alerted_at < now() - interval '6 hours')
		RETURNING r.name, k.hint`, keyID).Scan(&relay, &hint)
	if err != nil {
		return // alerted lately, or gone
	}
	why := "密钥不对或没有权限"
	if state == "quota" {
		why = "额度用完，会定时自动再试"
	}
	a.postAlert(ctx, url, fmt.Sprintf("河马点餐：中转站「%s」的密钥 …%s 已自动停用（%s），请到平台后台“模型接入”处理。", relay, hint, why),
		map[string]any{"kind": "key_off", "relay": relay, "key_hint": hint, "state": state})
}

func (a *App) postAlert(ctx context.Context, url, text string, extra map[string]any) {
	body := map[string]any{"text": text, "content": text}
	for k, v := range extra {
		body[k] = v
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		log.Printf("ai alert: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		log.Printf("ai alert: %v", err)
		return
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		log.Printf("ai alert: webhook answered %d", res.StatusCode)
	}
}

// ---- what the other processes learned (§11.3) ----

// SyncRelayPool reads what the other processes learned of the lines: the
// keys turned off or resting, the models left out, and how much each key
// and each merchant used in the last minute and each key today.
func (a *App) SyncRelayPool(ctx context.Context) error {
	g := a.aiGateway()
	if g == nil || !g.pooled {
		return nil
	}
	start := time.Now()
	type keyRow struct {
		state, reason, coolReason string
		cool                      *time.Time
		rpm, tpm                  int
	}
	keys := map[int64]keyRow{}
	rows, err := a.DB.Query(ctx, `SELECT id, state, state_reason, cool_until, cool_reason, COALESCE(learned_rpm, 0), COALESCE(learned_tpm, 0)
		FROM ai_relay_keys WHERE deleted_at IS NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var r keyRow
		if err := rows.Scan(&id, &r.state, &r.reason, &r.cool, &r.coolReason, &r.rpm, &r.tpm); err != nil {
			rows.Close()
			return err
		}
		keys[id] = r
	}
	rows.Close()
	type use struct {
		req, tok int64
		usd      float64
	}
	minute, today := map[int64]use{}, map[int64]float64{}
	// a batch's answers are written when they are read, hours after they
	// were sent: they are no load of this minute (review 5b80f72 B23-2)
	rows, err = a.DB.Query(ctx, `SELECT relay_key_id, count(*) FILTER (WHERE created_at > now() - interval '60 seconds' AND NOT batch),
			COALESCE(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens)
				FILTER (WHERE created_at > now() - interval '60 seconds' AND NOT batch), 0),
			COALESCE(sum(cost_usd), 0)::float8
		FROM ai_calls WHERE relay_key_id IS NOT NULL AND created_at >= LEAST(date_trunc('day', now()), now() - interval '60 seconds')
		GROUP BY 1`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var u use
		if err := rows.Scan(&id, &u.req, &u.tok, &u.usd); err != nil {
			rows.Close()
			return err
		}
		minute[id], today[id] = u, u.usd
	}
	rows.Close()
	merchants := map[int64]int64{}
	rows, err = a.DB.Query(ctx, `SELECT merchant_id, sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens)
		FROM ai_calls WHERE created_at > now() - interval '60 seconds' AND merchant_id IS NOT NULL AND relay_key_id IS NOT NULL AND NOT batch
		GROUP BY 1`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, tok int64
		if err := rows.Scan(&id, &tok); err != nil {
			rows.Close()
			return err
		}
		merchants[id] = tok
	}
	rows.Close()
	off := map[string]time.Time{}
	rows, err = a.DB.Query(ctx, `SELECT relay_id, model, until FROM ai_relay_model_off WHERE until > now()`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var model string
		var until time.Time
		if err := rows.Scan(&id, &model, &until); err != nil {
			rows.Close()
			return err
		}
		off[offKey(id, model)] = until
	}
	rows.Close()

	rt := g.rt
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for id, r := range keys {
		k := rt.key(id)
		// the row was read before this process last turned the key off or
		// on: its own state is the newer one (the row follows with the event)
		if k.stateAt.Before(start) {
			k.state, k.stateReason = r.state, r.reason
		}
		if r.cool != nil && r.cool.After(k.coolUntil) {
			k.coolUntil, k.coolReason = *r.cool, r.coolReason
			if k.coolStep == 0 {
				k.coolStep = 1
			}
		}
		if r.rpm > 0 {
			k.learnedRPM = r.rpm
		}
		if r.tpm > 0 {
			k.learnedTPM = r.tpm
		}
		u := minute[id]
		k.dbReq, k.dbTok, k.todayUSD = u.req, u.tok, today[id]
		// the requests still out are in no row yet: they stay counted here
		k.marks = syncMarks(k.marks, start)
	}
	for key, until := range off {
		rt.off[key] = until
	}
	rt.merchant, rt.syncedAt = merchants, start
	return nil
}

// ---- the back office: relays and keys ----

// AIRelayInput is a relay as the administrator fills it in. Keys are the
// keys to add with a new relay.
type AIRelayInput struct {
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Protocol   string            `json:"protocol"`
	BaseURL    string            `json:"base_url"`
	Tier       int               `json:"tier"`
	Weight     int               `json:"weight"`
	ModelsMode string            `json:"models_mode"`
	Models     []string          `json:"models"`
	ModelMap   map[string]string `json:"model_map"`
	PriceRatio float64           `json:"price_ratio"`
	Enabled    *bool             `json:"enabled"`
	Note       string            `json:"note"`
	Keys       []AIRelayKeyInput `json:"keys"`
	// WebModel is the model it answers web search questions with, "" for
	// none, and WebOnly keeps the relay to those (docs/GEO_DESIGN.md §8.3).
	WebModel string `json:"web_model"`
	WebOnly  bool   `json:"web_only"`
	// ChatOK: the relay may be sent customers' chats and personal details
	// (docs/SECURITY_DESIGN.md Q13): the model maker's own service, or one
	// that promised in writing to keep nothing
	ChatOK bool `json:"chat_ok"`
}

// AIRelayKeyInput is a key. On a change an empty Key keeps the key.
type AIRelayKeyInput struct {
	Key         string   `json:"key"`
	Note        string   `json:"note"`
	RPM         *int     `json:"rpm"`
	TPM         *int     `json:"tpm"`
	DailyUSD    *float64 `json:"daily_usd"`
	MaxInflight *int     `json:"max_inflight"`
	Enabled     *bool    `json:"enabled"`
}

func (in *AIRelayInput) check() error {
	in.Name, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 {
		return ErrValidation("a relay needs a name of up to 40 characters")
	}
	if utf8.RuneCountInString(in.Note) > 200 {
		return ErrValidation("the note is too long")
	}
	if in.Kind == "" {
		in.Kind = "relay"
	}
	switch in.Kind {
	case "anthropic":
		in.Protocol, in.BaseURL = "anthropic", anthropicBaseURL
	case "relay":
		in.Protocol = strings.ToLower(strings.TrimSpace(in.Protocol))
		if in.Protocol == "" {
			in.Protocol = "anthropic"
		}
		if !validRelayProtocol(in.Protocol) {
			return ErrValidation("the format must be anthropic or openai")
		}
		in.BaseURL = strings.TrimSpace(in.BaseURL)
		if _, err := relayBase(in.Protocol, in.BaseURL); err != nil {
			return ErrValidation(err.Error())
		}
	default:
		return ErrValidation("kind must be relay or anthropic")
	}
	if in.Tier == 0 {
		in.Tier = 1
	}
	if in.Tier < 1 || in.Tier > 3 {
		return ErrValidation("tier must be 1 (main), 2 (standby) or 3 (last resort)")
	}
	if in.Weight == 0 {
		in.Weight = 100
	}
	if in.Weight < 1 || in.Weight > 100 {
		return ErrValidation("weight must be from 1 to 100")
	}
	if in.ModelsMode == "" {
		in.ModelsMode = "all"
	}
	if in.ModelsMode != "all" && in.ModelsMode != "list" {
		return ErrValidation("models_mode must be all or list")
	}
	models := []string{}
	seen := map[string]bool{}
	for _, m := range in.Models {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		if !validModelName(m) {
			return ErrValidation(m + " is not a model name")
		}
		seen[m] = true
		models = append(models, m)
	}
	if len(models) > 200 {
		return ErrValidation("at most 200 models")
	}
	if in.ModelsMode == "list" && len(models) == 0 {
		return ErrValidation("list the models this relay serves, or let it serve every model")
	}
	in.Models = models
	mm := map[string]string{}
	for k, v := range in.ModelMap {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" && v == "" {
			continue
		}
		if !validModelName(k) || !validModelName(v) {
			return ErrValidation("a model's other name must be a model name")
		}
		mm[k] = v
	}
	if len(mm) > 100 {
		return ErrValidation("at most 100 other names")
	}
	in.ModelMap = mm
	if in.PriceRatio == 0 {
		in.PriceRatio = 1
	}
	if in.PriceRatio < 0.01 || in.PriceRatio > 100 {
		return ErrValidation("the price ratio must be from 0.01 to 100")
	}
	in.PriceRatio = math.Round(in.PriceRatio*1000) / 1000
	in.WebModel = strings.TrimSpace(in.WebModel)
	if in.WebModel != "" && !validModelName(in.WebModel) {
		return ErrValidation(in.WebModel + " is not a model name")
	}
	if in.WebOnly && in.WebModel == "" {
		return ErrValidation("a relay kept to web search needs its web search model")
	}
	for i := range in.Keys {
		if err := in.Keys[i].check(true); err != nil {
			return err
		}
	}
	return nil
}

func (k *AIRelayKeyInput) check(isNew bool) error {
	k.Key, k.Note = strings.TrimSpace(k.Key), strings.TrimSpace(k.Note)
	if isNew && k.Key == "" {
		return ErrValidation("a key is needed")
	}
	if len(k.Key) > 500 || strings.ContainsAny(k.Key, " \t\r\n") {
		return ErrValidation("a key is one word of up to 500 characters")
	}
	if utf8.RuneCountInString(k.Note) > 100 {
		return ErrValidation("the key's note is too long")
	}
	in := func(p *int, lo, hi int, what string) error {
		if p != nil && *p != 0 && (*p < lo || *p > hi) {
			return ErrValidation(fmt.Sprintf("%s must be from %d to %d", what, lo, hi))
		}
		return nil
	}
	if err := in(k.RPM, 1, 1_000_000, "requests a minute"); err != nil {
		return err
	}
	if err := in(k.TPM, 1, 1_000_000_000, "tokens a minute"); err != nil {
		return err
	}
	if err := in(k.MaxInflight, 1, 1000, "requests at once"); err != nil {
		return err
	}
	if k.DailyUSD != nil && *k.DailyUSD != 0 && (*k.DailyUSD < 0.01 || *k.DailyUSD > 1_000_000) {
		return ErrValidation("the daily cap must be from 0.01 to 1000000 dollars")
	}
	return nil
}

func zeroNull[T int | float64](p *T) *T {
	if p == nil || *p == 0 {
		return nil
	}
	return p
}

func insertRelay(ctx context.Context, q Querier, in AIRelayInput, by int64) (int64, error) {
	if in.Models == nil {
		in.Models = []string{}
	}
	if in.ModelMap == nil {
		in.ModelMap = map[string]string{}
	}
	mm, _ := json.Marshal(in.ModelMap)
	enabled := in.Enabled == nil || *in.Enabled
	var id int64
	err := q.QueryRow(ctx, `INSERT INTO ai_relays (name, kind, protocol, base_url, tier, weight, models_mode, models, model_map,
			price_ratio, enabled, note, updated_by, web_model, web_only, chat_ok)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16) RETURNING id`,
		in.Name, in.Kind, in.Protocol, in.BaseURL, in.Tier, in.Weight, in.ModelsMode, in.Models, mm, in.PriceRatio, enabled,
		in.Note, nullID(by), in.WebModel, in.WebOnly, in.ChatOK).Scan(&id)
	return id, err
}

// insertRelayKey seals the key under its own row's id.
func (a *App) insertRelayKey(ctx context.Context, q Querier, relayID int64, k AIRelayKeyInput) (int64, error) {
	var id int64
	if err := q.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('ai_relay_keys', 'id'))`).Scan(&id); err != nil {
		return 0, err
	}
	sealed, err := a.sealSetting(ctx, relayKeySealName(id), k.Key)
	if err != nil {
		return 0, err
	}
	enabled := k.Enabled == nil || *k.Enabled
	_, err = q.Exec(ctx, `INSERT INTO ai_relay_keys (id, relay_id, note, secret, hint, rpm, tpm, daily_usd, max_inflight, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, id, relayID, k.Note, sealed, keyHint(k.Key), zeroNull(k.RPM), zeroNull(k.TPM),
		zeroNull(k.DailyUSD), zeroNull(k.MaxInflight), enabled)
	return id, err
}

// AdminCreateRelay adds a relay with its keys.
func (a *App) AdminCreateRelay(ctx context.Context, actor AdminActor, in AIRelayInput) (*AIPoolView, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	if len(in.Keys) == 0 {
		return nil, ErrValidation("a relay needs at least one key")
	}
	if len(in.Keys) > 100 {
		return nil, ErrValidation("at most 100 keys at once")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		id, err := insertRelay(ctx, tx, in, actor.ID)
		if err != nil {
			return err
		}
		for _, k := range in.Keys {
			if _, err := a.insertRelayKey(ctx, tx, id, k); err != nil {
				return err
			}
		}
		if err := a.adminRelayEvent(ctx, tx, actor, id, 0, "admin", fmt.Sprintf("added with %d keys", len(in.Keys))); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.create", "ai_relay", id, map[string]any{"name": in.Name, "kind": in.Kind,
			"protocol": in.Protocol, "base_url": in.BaseURL, "tier": in.Tier, "weight": in.Weight, "keys": len(in.Keys), "chat_ok": in.ChatOK})
	})
	if err != nil {
		return nil, wrap("add relay", err)
	}
	return a.afterPoolChange(ctx)
}

func (a *App) afterPoolChange(ctx context.Context) (*AIPoolView, error) {
	if err := a.reloadPool(ctx); err != nil {
		return nil, Err(http.StatusUnprocessableEntity, "SETTINGS_INCOMPLETE", err.Error())
	}
	return a.AIPool(ctx, "")
}

func (a *App) relayExists(ctx context.Context, q Querier, id int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_relays WHERE id = $1 AND deleted_at IS NULL)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// AdminUpdateRelay changes a relay (its keys are changed one by one).
func (a *App) AdminUpdateRelay(ctx context.Context, actor AdminActor, id int64, in AIRelayInput) (*AIPoolView, error) {
	in.Keys = nil
	if err := in.check(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := a.relayExists(ctx, tx, id); err != nil {
			return err
		}
		mm, _ := json.Marshal(in.ModelMap)
		enabled := in.Enabled == nil || *in.Enabled
		if _, err := tx.Exec(ctx, `UPDATE ai_relays SET name = $2, kind = $3, protocol = $4, base_url = $5, tier = $6, weight = $7,
				models_mode = $8, models = $9, model_map = $10, price_ratio = $11, enabled = $12, note = $13, updated_by = $14,
				web_model = $15, web_only = $16, chat_ok = $17, updated_at = now(),
				web_ok = CASE WHEN protocol = $4 AND base_url = $5 AND web_model = $15 THEN web_ok END,
				can_pdf = CASE WHEN protocol = $4 AND base_url = $5 THEN can_pdf END,
				can_batch = CASE WHEN protocol = $4 AND base_url = $5 THEN can_batch END
			WHERE id = $1`, id, in.Name, in.Kind, in.Protocol, in.BaseURL, in.Tier, in.Weight, in.ModelsMode, in.Models, mm,
			in.PriceRatio, enabled, in.Note, nullID(actor.ID), in.WebModel, in.WebOnly, in.ChatOK); err != nil {
			return err
		}
		if err := a.adminRelayEvent(ctx, tx, actor, id, 0, "admin", "changed"); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.update", "ai_relay", id, map[string]any{"name": in.Name, "protocol": in.Protocol,
			"base_url": in.BaseURL, "tier": in.Tier, "weight": in.Weight, "models_mode": in.ModelsMode, "models": len(in.Models),
			"price_ratio": in.PriceRatio, "enabled": enabled, "web_model": in.WebModel, "web_only": in.WebOnly, "chat_ok": in.ChatOK})
	})
	if err != nil {
		return nil, wrap("change relay", err)
	}
	return a.afterPoolChange(ctx)
}

// AdminDeleteRelay takes a relay and its keys out of use; their calls keep
// the names.
func (a *App) AdminDeleteRelay(ctx context.Context, actor AdminActor, id int64) (*AIPoolView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := a.relayExists(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_relays SET deleted_at = now(), updated_at = now(), updated_by = $2 WHERE id = $1`, id,
			nullID(actor.ID)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_relay_keys SET deleted_at = now(), updated_at = now() WHERE relay_id = $1 AND deleted_at IS NULL`,
			id); err != nil {
			return err
		}
		if err := a.adminRelayEvent(ctx, tx, actor, id, 0, "admin", "taken out"); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.delete", "ai_relay", id, nil)
	})
	if err != nil {
		return nil, wrap("delete relay", err)
	}
	return a.afterPoolChange(ctx)
}

// AdminAddRelayKeys adds keys to a relay (one or many pasted at once).
func (a *App) AdminAddRelayKeys(ctx context.Context, actor AdminActor, relayID int64, keys []AIRelayKeyInput) (*AIPoolView, error) {
	if len(keys) == 0 || len(keys) > 100 {
		return nil, ErrValidation("add from 1 to 100 keys at once")
	}
	for i := range keys {
		if err := keys[i].check(true); err != nil {
			return nil, err
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := a.relayExists(ctx, tx, relayID); err != nil {
			return err
		}
		for _, k := range keys {
			id, err := a.insertRelayKey(ctx, tx, relayID, k)
			if err != nil {
				return err
			}
			if err := a.adminRelayEvent(ctx, tx, actor, relayID, id, "admin", "key added"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_relays SET updated_at = now() WHERE id = $1`, relayID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.keys_add", "ai_relay", relayID, map[string]any{"keys": len(keys)})
	})
	if err != nil {
		return nil, wrap("add keys", err)
	}
	return a.afterPoolChange(ctx)
}

func (a *App) relayOfKey(ctx context.Context, q Querier, keyID int64) (int64, error) {
	var relayID int64
	err := q.QueryRow(ctx, `SELECT k.relay_id FROM ai_relay_keys k JOIN ai_relays r ON r.id = k.relay_id
		WHERE k.id = $1 AND k.deleted_at IS NULL AND r.deleted_at IS NULL`, keyID).Scan(&relayID)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return relayID, err
}

// AdminUpdateRelayKey changes a key's limits, note or switch, or puts a
// new key in its place (which starts afresh: back on, not resting).
func (a *App) AdminUpdateRelayKey(ctx context.Context, actor AdminActor, keyID int64, k AIRelayKeyInput) (*AIPoolView, error) {
	if err := k.check(false); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		relayID, err := a.relayOfKey(ctx, tx, keyID)
		if err != nil {
			return err
		}
		enabled := k.Enabled == nil || *k.Enabled
		if _, err := tx.Exec(ctx, `UPDATE ai_relay_keys SET note = $2, rpm = $3, tpm = $4, daily_usd = $5, max_inflight = $6,
				enabled = $7, updated_at = now() WHERE id = $1`, keyID, k.Note, zeroNull(k.RPM), zeroNull(k.TPM), zeroNull(k.DailyUSD),
			zeroNull(k.MaxInflight), enabled); err != nil {
			return err
		}
		what := "changed"
		if k.Key != "" {
			sealed, err := a.sealSetting(ctx, relayKeySealName(keyID), k.Key)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE ai_relay_keys SET secret = $2, hint = $3, state = 'ok', state_reason = '', state_at = now(),
					next_check_at = NULL, cool_until = NULL, cool_reason = '', learned_rpm = NULL, learned_tpm = NULL, alerted_at = NULL
				WHERE id = $1`, keyID, sealed, keyHint(k.Key)); err != nil {
				return err
			}
			what = "new key"
		}
		if err := a.adminRelayEvent(ctx, tx, actor, relayID, keyID, "admin", what); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.key_update", "ai_relay_key", keyID, map[string]any{"relay": relayID,
			"new_key": k.Key != "", "enabled": enabled})
	})
	if err != nil {
		return nil, wrap("change key", err)
	}
	if k.Key != "" {
		a.relayRT.reset(keyID)
	}
	return a.afterPoolChange(ctx)
}

// AdminDeleteRelayKey takes a key out of use.
func (a *App) AdminDeleteRelayKey(ctx context.Context, actor AdminActor, keyID int64) (*AIPoolView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		relayID, err := a.relayOfKey(ctx, tx, keyID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_relay_keys SET deleted_at = now(), updated_at = now() WHERE id = $1`, keyID); err != nil {
			return err
		}
		if err := a.adminRelayEvent(ctx, tx, actor, relayID, keyID, "admin", "key taken out"); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.key_delete", "ai_relay_key", keyID, map[string]any{"relay": relayID})
	})
	if err != nil {
		return nil, wrap("delete key", err)
	}
	return a.afterPoolChange(ctx)
}

// AdminEnableRelayKey turns a key back on after the pool turned it off (or
// the administrator did), and lets it work at once.
func (a *App) AdminEnableRelayKey(ctx context.Context, actor AdminActor, keyID int64) (*AIPoolView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		relayID, err := a.relayOfKey(ctx, tx, keyID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_relay_keys SET enabled = true, state = 'ok', state_reason = '', state_at = now(),
				next_check_at = NULL, cool_until = NULL, cool_reason = '', updated_at = now() WHERE id = $1`, keyID); err != nil {
			return err
		}
		if err := a.adminRelayEvent(ctx, tx, actor, relayID, keyID, "recovered", "turned back on"); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ai.relay.key_enable", "ai_relay_key", keyID, map[string]any{"relay": relayID})
	})
	if err != nil {
		return nil, wrap("enable key", err)
	}
	a.relayRT.reset(keyID)
	return a.afterPoolChange(ctx)
}

// ---- trying a relay (§8.2) ----

// AIRelayTest is what a relay's test found: each key's answer, the relay's
// model list and what it can do.
type AIRelayTest struct {
	Keys []AITestResult `json:"keys"`
	// Web is what asking the relay's web search model found: ok (it cited
	// pages), none (it answered without), or the error; "" when the relay
	// has no web search model (docs/GEO_DESIGN.md §8.3).
	Web        string      `json:"web,omitempty"`
	Models     []string    `json:"models"`
	ModelsErr  string      `json:"models_error,omitempty"`
	CanPDF     *bool       `json:"can_pdf"`
	CanBatch   *bool       `json:"can_batch"`
	Pool       *AIPoolView `json:"pool"`
	TestedWith string      `json:"tested_with"`
}

// AdminTestRelay asks the model through each of the relay's keys, reads its
// model list and finds out whether it takes PDF files and batches. The
// calls are written down as relay_test, against the platform.
func (a *App) AdminTestRelay(ctx context.Context, actor AdminActor, relayID int64, model string) (*AIRelayTest, error) {
	if err := a.relayExists(ctx, a.DB, relayID); err != nil {
		return nil, err
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = a.relayTestModel(ctx, relayID)
	}
	var lines []*relayLine
	// no gateway (the settings could not be read): no key either, not a
	// crash (review 5b80f72 B23-17)
	g := a.aiGateway()
	if g != nil {
		for _, l := range g.lines {
			if l.relayID == relayID {
				lines = append(lines, l)
			}
		}
	}
	if len(lines) == 0 {
		return nil, ErrValidation("this relay has no key that can be used: add one, or replace a key that cannot be read")
	}
	out := &AIRelayTest{Keys: []AITestResult{}, Models: []string{}, TestedWith: model}
	var good *relayLine
	for _, l := range lines {
		res, err := a.tryLine(ctx, actor, model, l.keyID, "relay_test")
		if err != nil {
			return nil, err
		}
		out.Keys = append(out.Keys, *res)
		if res.OK && good == nil {
			good = l
		}
	}
	probe := good
	if probe == nil {
		probe = lines[0]
	}
	tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if list, err := probe.listModels(tctx); err == nil {
		sort.Strings(list)
		out.Models = list
	} else {
		out.ModelsErr = asAIError(err).Error()
	}
	// an OpenAI-format relay is never sent batches: it is kept as "no"
	// whatever its /batches says (review 5b80f72 B23-1)
	switch probeBatchOf(tctx, probe) {
	case "yes":
		out.CanBatch = new(bool)
		*out.CanBatch = true
	case "no":
		out.CanBatch = new(bool)
	}
	if good != nil {
		f := false
		if good.protocol != "anthropic" {
			out.CanPDF = &f
		} else {
			pctx := a.adminUse(tctx, actor, "relay_test")
			_, err := g.Call(withAIDetail(pctx, "PDF"), aiRequest{Model: model, MaxTokens: 64, Line: good.keyID,
				System: "Reply with the word in the document.", Parts: []aiPart{{Data: tinyPDF, MediaType: "application/pdf", Filename: "ok.pdf"},
					{Text: "What does it say?"}}})
			if err == nil {
				t := true
				out.CanPDF = &t
			} else if code := asAIError(err).Code; code == "bad_request" || code == "unsupported" {
				out.CanPDF = &f
			}
		}
	}
	var webOK *bool
	if probe.webModel != "" {
		// a question only a search answers, through the first key that answered
		wctx, wcancel := context.WithTimeout(a.adminUse(ctx, actor, "relay_test"), 3*time.Minute)
		res, err := g.Call(withAIDetail(wctx, "web"), aiRequest{Model: probe.webModel, MaxTokens: 400, Line: probe.keyID, WebSearch: true,
			Parts: []aiPart{{Text: "What is the latest news today? Answer in one sentence and cite the page you read."}}})
		wcancel()
		ok := err == nil && len(res.Citations) > 0
		webOK = &ok
		switch {
		case err != nil:
			out.Web = asAIError(err).Error()
		case ok:
			out.Web = "ok"
		default:
			out.Web = "none"
		}
	}
	anyOK := good != nil
	if webOK != nil {
		if _, err := a.DB.Exec(ctx, `UPDATE ai_relays SET web_ok = $2 WHERE id = $1`, relayID, *webOK); err != nil {
			return nil, err
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE ai_relays SET tested_at = now(), test_ok = $2,
			fetched_models = CASE WHEN $3::text[] IS NOT NULL AND cardinality($3::text[]) > 0 THEN $3 ELSE fetched_models END,
			fetched_at = CASE WHEN $3::text[] IS NOT NULL AND cardinality($3::text[]) > 0 THEN now() ELSE fetched_at END,
			can_pdf = COALESCE($4, can_pdf), can_batch = COALESCE($5, can_batch), updated_at = now()
		WHERE id = $1`, relayID, anyOK, out.Models, out.CanPDF, out.CanBatch); err != nil {
		return nil, err
	}
	pool, err := a.afterPoolChange(ctx)
	if err != nil {
		return nil, err
	}
	out.Pool = pool
	return out, nil
}

// relayTestModel is the model a relay is tried with: the last one that
// worked on it, the first it lists, else the one pictures are read with.
func (a *App) relayTestModel(ctx context.Context, relayID int64) string {
	var model string
	// a relay kept to web search is tried with its web search model
	if err := a.DB.QueryRow(ctx, `SELECT web_model FROM ai_relays WHERE id = $1 AND web_only`, relayID).Scan(&model); err == nil && model != "" {
		return model
	}
	if err := a.DB.QueryRow(ctx, `SELECT model FROM ai_calls WHERE relay_id = $1 AND status = 'ok' AND source <> 'stub'
		ORDER BY id DESC LIMIT 1`, relayID).Scan(&model); err == nil && model != "" {
		return model
	}
	var listed []string
	if err := a.DB.QueryRow(ctx, `SELECT models FROM ai_relays WHERE id = $1 AND models_mode = 'list'`, relayID).Scan(&listed); err == nil && len(listed) > 0 {
		return listed[0]
	}
	if r, ok := a.menuReader().(*modelMenuReader); ok {
		return r.model
	}
	return defaultVisionModel
}

// ---- the worker: trying keys out of quota, and models without a line (§7.1, §11.4) ----

// RelayCheck tries again each key the pool turned off for its quota, when
// its time comes, and alerts about models in use that no line serves.
func (a *App) RelayCheck(ctx context.Context) (int, error) {
	g := a.aiGateway()
	if g == nil || !g.pooled {
		return 0, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT k.id, k.relay_id FROM ai_relay_keys k JOIN ai_relays r ON r.id = k.relay_id
		WHERE k.deleted_at IS NULL AND r.deleted_at IS NULL AND k.enabled AND r.enabled AND k.state = 'quota'
			AND (k.next_check_at IS NULL OR k.next_check_at <= now())
		ORDER BY k.next_check_at NULLS FIRST LIMIT 20`)
	if err != nil {
		return 0, err
	}
	type due struct{ key, relay int64 }
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.key, &d.relay); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, d)
	}
	rows.Close()
	n := 0
	for _, d := range list {
		if g.line(d.key) == nil {
			continue
		}
		next := time.Now().Add(time.Duration(g.rules.CheckMinutes) * time.Minute)
		// the next try is set first: a check that never answers does not
		// hold the key in a loop
		if _, err := a.DB.Exec(ctx, `UPDATE ai_relay_keys SET next_check_at = $2 WHERE id = $1`, d.key, next); err != nil {
			return n, err
		}
		if _, err := a.tryLine(ctx, AdminActor{}, a.relayTestModel(ctx, d.relay), d.key, "relay_check"); err != nil {
			return n, err
		}
		n++
	}
	if err := a.alertModelsWithoutLine(ctx); err != nil {
		return n, err
	}
	return n, nil
}

// alertModelsWithoutLine tells AI_ALERT_WEBHOOK about a model in use that
// no line can serve, at most once in 6 hours for the same model.
func (a *App) alertModelsWithoutLine(ctx context.Context) error {
	u, err := a.AIModelUnion(ctx)
	if err != nil {
		return err
	}
	for _, m := range u.Items {
		if m.Lines > 0 || len(m.Features) == 0 {
			continue
		}
		var recent bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_relay_events WHERE kind = 'no_line' AND model = $1
			AND at > now() - interval '6 hours')`, m.Model).Scan(&recent); err != nil || recent {
			continue
		}
		if err := relayEventTx(ctx, a.DB, 0, 0, "no_line", strings.Join(m.Features, ","), 0, m.Model); err != nil {
			return err
		}
		if url := a.alertWebhook(); url != "" {
			a.postAlert(ctx, url, fmt.Sprintf("河马点餐：模型 %s 现在没有可用的中转站线路（%s 用到它），请到平台后台“模型接入”处理。",
				m.Model, strings.Join(m.Features, "、")), map[string]any{"kind": "no_line", "model": m.Model})
		}
	}
	return nil
}

// routeLimits are the bounds of the pool's number rules.
func routeLimits(key string) (int, int) {
	switch key {
	case "AI_ROUTE_MAX_SWITCH":
		return 0, 10
	case "AI_ROUTE_RATE_COOL", "AI_ROUTE_ERROR_COOL":
		return 1, 3600
	case "AI_ROUTE_RESERVE_REALTIME":
		return 0, 90
	case "AI_ROUTE_BUSY_AT":
		return 10, 100
	case "AI_RELAY_CHECK_MINUTES":
		return 1, 1440
	}
	return 1, 100
}
