package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// What a key's own address is told (docs/OPS_API_DESIGN.md YY34, YY41): a
// batch done, a post a person decided on. Written in the same transaction
// as what happened, sent by the same sender as the merchants' webhooks and
// the partners' callbacks, signed the same way (Standard Webhooks) with
// the key's own secret, tried for three days (YY10).

// OpsCallbackTypes are what an ops key's address hears.
var OpsCallbackTypes = []string{"ops.job.finished", "ops.content.decided", "ops.chat.message", "support.message"}

// OpsCallbackHours is how long a callback is tried (YY10: three days).
const OpsCallbackHours = 72

// opsCallbackWaits are the waits after the 1st, 2nd… failed try; then each hour.
var opsCallbackWaits = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// OpsCallbackWait is the wait after n failed tries.
func OpsCallbackWait(n int) time.Duration {
	if n >= 1 && n <= len(opsCallbackWaits) {
		return opsCallbackWaits[n-1]
	}
	return time.Hour
}

func opsHookWhat(id int64) string { return fmt.Sprintf("ops_keys.webhook_secret:%d", id) }

// opsTell writes what the key's address is told, when it has one.
func opsTell(ctx context.Context, q Querier, keyID int64, typ string, data map[string]any) error {
	b, _ := json.Marshal(data)
	_, err := q.Exec(ctx, `INSERT INTO ops_callbacks (key_id, type, data)
		SELECT id, $2, $3 FROM ops_keys WHERE id = $1 AND webhook_url <> '' AND webhook_secret IS NOT NULL AND revoked_at IS NULL`,
		keyID, typ, b)
	return err
}

// AdminSetOpsWebhook sets the key's address, or takes it away (url ""). A
// new address, or "换一个" (renew), makes a new secret, returned this once.
// The administrator's password again, as for the rest of a key (YY2; review
// bea0966 B54a-5).
func (a *App) AdminSetOpsWebhook(ctx context.Context, actor AdminActor, id int64, rawURL string, renew bool, password string) (*OpsKey, string, error) {
	u := ""
	if rawURL != "" {
		var err error
		if u, err = a.checkWebhookURL(rawURL); err != nil {
			return nil, "", err
		}
	}
	if err := a.opsAdminCheck(ctx, actor, password); err != nil {
		return nil, "", err
	}
	secret := ""
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var was string
		var has bool
		if err := tx.QueryRow(ctx, `SELECT webhook_url, webhook_secret IS NOT NULL FROM ops_keys WHERE id=$1 AND revoked_at IS NULL FOR UPDATE`, id).
			Scan(&was, &has); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		switch {
		case u == "":
			if _, err := tx.Exec(ctx, `UPDATE ops_keys SET webhook_url='', webhook_secret=NULL, webhook_last4='', updated_by=$2, updated_at=now()
				WHERE id=$1`, id, actor.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE ops_callbacks SET status='failed', last_error='the address was taken away', done_at=now()
				WHERE key_id=$1 AND status='pending'`, id); err != nil {
				return err
			}
		case renew || !has || u != was:
			secret = newWebhookSecret()
			sealed, err := a.sealString(ctx, "settings", opsHookWhat(id), secret)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE ops_keys SET webhook_url=$2, webhook_secret=$3, webhook_last4=$4, updated_by=$5, updated_at=now()
				WHERE id=$1`, id, u, sealed, secret[len(secret)-4:], actor.ID); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "ops_key.webhook", "ops_key", id, map[string]any{"url": u, "new_secret": secret != ""})
	})
	if err != nil {
		return nil, "", err
	}
	k, err := opsKeyByID(ctx, a.DB, id)
	return k, secret, err
}

// OpsHookTarget is where a key's callbacks go and what signs them.
type OpsHookTarget struct {
	KeyID   int64
	URL     string
	Secrets []string
	Working bool
}

// OpsHookTargetOf reads a key's address and its secret.
func (a *App) OpsHookTargetOf(ctx context.Context, keyID int64) (*OpsHookTarget, error) {
	var sealed []byte
	t := &OpsHookTarget{KeyID: keyID}
	var revoked bool
	if err := a.DB.QueryRow(ctx, `SELECT webhook_url, webhook_secret, revoked_at IS NOT NULL FROM ops_keys WHERE id=$1`, keyID).
		Scan(&t.URL, &sealed, &revoked); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	t.Working = !revoked && t.URL != "" && len(sealed) > 0
	if !t.Working {
		return t, nil
	}
	s, err := a.openString(ctx, opsHookWhat(keyID), sealed)
	if err != nil {
		return nil, err
	}
	t.Secrets = []string{s}
	return t, nil
}

// DueOpsCallback is a callback taken to be sent now.
type DueOpsCallback struct {
	ID        int64
	KeyID     int64
	Type      string
	Data      map[string]any
	Attempts  int
	CreatedAt time.Time
}

// ClaimOpsCallbacks takes up to n callbacks due, at most per of a key, for a minute.
func (a *App) ClaimOpsCallbacks(ctx context.Context, n, per int) ([]DueOpsCallback, error) {
	rows, err := a.DB.Query(ctx, `WITH cand AS (
			SELECT id, row_number() OVER (PARTITION BY key_id ORDER BY next_at, id) AS rn FROM ops_callbacks
			WHERE status = 'pending' AND next_at <= now() AND (locked_until IS NULL OR locked_until < now())),
		due AS (
			SELECT c.id FROM ops_callbacks c JOIN cand ON cand.id = c.id WHERE cand.rn <= $2
				AND c.status = 'pending' AND c.next_at <= now() AND (c.locked_until IS NULL OR c.locked_until < now())
			ORDER BY c.next_at, c.id LIMIT $1 FOR UPDATE OF c SKIP LOCKED)
		UPDATE ops_callbacks c SET locked_until = now() + interval '1 minute' FROM due WHERE c.id = due.id
		RETURNING c.id, c.key_id, c.type, c.data, c.attempts, c.created_at`, n, per)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DueOpsCallback{}
	for rows.Next() {
		var d DueOpsCallback
		if err := rows.Scan(&d.ID, &d.KeyID, &d.Type, &d.Data, &d.Attempts, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// OpsCallbackDone writes a try: done, tried again later, or given up after
// three days. One given up while it was on its way (its address was taken
// away) stays given up (review bea0966 B54a-21).
func (a *App) OpsCallbackDone(ctx context.Context, d DueOpsCallback, r DeliveryResult) error {
	r.Error = truncateRunes(r.Error, 300)
	if r.OK {
		_, err := a.DB.Exec(ctx, `UPDATE ops_callbacks SET status='ok', attempts=attempts+1, last_code=$2, last_error='', last_ms=$3,
			last_at=now(), done_at=now(), locked_until=NULL WHERE id=$1 AND status='pending'`, d.ID, r.Code, r.Ms)
		return err
	}
	n := d.Attempts + 1
	next := time.Now().Add(OpsCallbackWait(n))
	status := "pending"
	if next.After(d.CreatedAt.Add(OpsCallbackHours * time.Hour)) {
		status = "failed"
	}
	_, err := a.DB.Exec(ctx, `UPDATE ops_callbacks SET status=$2, attempts=$3, next_at=$4, last_code=$5, last_error=$6, last_ms=$7,
		last_at=now(), done_at=CASE WHEN $2 = 'failed' THEN now() END, locked_until=NULL WHERE id=$1 AND status='pending'`,
		d.ID, status, n, next, r.Code, r.Error, r.Ms)
	return err
}

// OpsCallbackHeld puts off a callback our own side could not send for now:
// not a try, given up three days after it was made all the same.
func (a *App) OpsCallbackHeld(ctx context.Context, d DueOpsCallback, why string) error {
	next := time.Now().Add(WebhookHoldWait)
	status := "pending"
	if next.After(d.CreatedAt.Add(OpsCallbackHours * time.Hour)) {
		status = "failed"
	}
	_, err := a.DB.Exec(ctx, `UPDATE ops_callbacks SET status=$2, next_at=$3, last_error=$4,
		done_at=CASE WHEN $2 = 'failed' THEN now() END, locked_until=NULL WHERE id=$1 AND status='pending'`,
		d.ID, status, next, truncateRunes(why, 300))
	return err
}

// ReleaseOpsCallbacks hands back callbacks taken and not sent this turn.
func (a *App) ReleaseOpsCallbacks(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := a.DB.Exec(ctx, `UPDATE ops_callbacks SET locked_until=NULL WHERE id = ANY($1)`, ids)
	return err
}

// DropOpsCallback gives a callback up: the key has no address any more.
func (a *App) DropOpsCallback(ctx context.Context, id int64, why string) error {
	_, err := a.DB.Exec(ctx, `UPDATE ops_callbacks SET status='failed', last_error=$2, done_at=now(), locked_until=NULL WHERE id=$1 AND status='pending'`, id, why)
	return err
}

// OpsCallbackMessage is a callback as it is posted:
//
//	{"id": "opscb_12", "type": "ops.job.finished", "created_at": "…", "api_version": "v1", "data": {…}}
func OpsCallbackMessage(d DueOpsCallback) ([]byte, error) {
	return json.Marshal(map[string]any{"id": OpsCallbackID(d.ID), "type": d.Type, "created_at": d.CreatedAt.UTC().Format(time.RFC3339),
		"api_version": "v1", "data": d.Data})
}

// OpsCallbackID is a callback's number as the key's address sees it (the webhook-id header too).
func OpsCallbackID(id int64) string { return "opscb_" + strconv.FormatInt(id, 10) }

// OpsCallbackRow is one callback as the back office lists it under its key.
type OpsCallbackRow struct {
	ID        int64      `json:"id"`
	Type      string     `json:"type"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	LastCode  int        `json:"last_code"`
	LastError string     `json:"last_error"`
	CreatedAt time.Time  `json:"created_at"`
	DoneAt    *time.Time `json:"done_at"`
}

// AdminOpsCallbacks lists a key's latest callbacks.
func (a *App) AdminOpsCallbacks(ctx context.Context, keyID int64) ([]OpsCallbackRow, error) {
	out := []OpsCallbackRow{}
	err := rowsEach(ctx, a.DB, `SELECT id, type, status, attempts, last_code, last_error, created_at, done_at FROM ops_callbacks
		WHERE key_id=$1 ORDER BY id DESC LIMIT 50`, []any{keyID}, func(r pgx.Rows) error {
		var x OpsCallbackRow
		err := r.Scan(&x.ID, &x.Type, &x.Status, &x.Attempts, &x.LastCode, &x.LastError, &x.CreatedAt, &x.DoneAt)
		out = append(out, x)
		return err
	})
	return out, err
}

// opsDecided tells the key that wrote a post what a person decided of it
// (ops.content.decided, YY41): out, taken down, or kept out of the plaza.
func opsDecided(ctx context.Context, tx pgx.Tx, postID int64, decision, outcome string, rule int) error {
	var keyID, jobID int64
	var ref string
	err := tx.QueryRow(ctx, `SELECT key_id, coalesce(job_id, 0), ref FROM ops_posts WHERE post_id=$1`, postID).Scan(&keyID, &jobID, &ref)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	data := map[string]any{"post_id": postID, "decision": decision, "outcome": outcome, "ref": ref}
	if jobID != 0 {
		data["job_id"] = jobID
	}
	if outcome == "removed" {
		data["rule"] = rule
	}
	return opsTell(ctx, tx, keyID, "ops.content.decided", data)
}
