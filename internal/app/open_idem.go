package app

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// The stable API's Idempotency-Key (docs/OPEN_API_DESIGN.md §6.5): every
// write carries one; sent again with the same request within 24 hours it
// gets the first answer back, with another request 409. Only what was done
// is kept: a refusal before anything happened (a wrong field, a limit, our
// error) is dropped so that it can simply be sent again. The keys of a key
// and a route live in idempotency_records apart from the back office's.

// OpenIdemHit is a first answer, given again.
type OpenIdemHit struct {
	Status int
	Body   []byte
}

// OpenIdemStale is how long a key claimed with no answer kept holds: a call
// runs at most 10 seconds (the HTTP layer's openTimeout), so one claimed
// longer ago than this was cut short (the process stopped, the answer
// could not be kept) and the request with the same key may take it over
// and run (review a8647ba A-2). The writes that move money keep their own
// key besides (openAppIdem): run again they do it once.
const OpenIdemStale = 30 * time.Second

func openIdemScope(keyID int64, route string) string { return fmt.Sprintf("open:%d:%s", keyID, route) }

// OpenIdemClaim claims the key for this request. A nil hit means go on.
func (a *App) OpenIdemClaim(ctx context.Context, keyID int64, route, key string, hash []byte) (*OpenIdemHit, error) {
	scope := openIdemScope(keyID, route)
	if _, err := a.DB.Exec(ctx, `DELETE FROM idempotency_records WHERE scope=$1 AND key=$2
		AND created_at < now() - interval '24 hours'`, scope, key); err != nil {
		return nil, err
	}
	tag, err := a.DB.Exec(ctx, `INSERT INTO idempotency_records (scope, key, request_hash) VALUES ($1,$2,$3)
		ON CONFLICT DO NOTHING`, scope, key, hash)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 1 {
		return nil, nil
	}
	var stored, resp []byte
	if err := a.DB.QueryRow(ctx, `SELECT request_hash, response FROM idempotency_records WHERE scope=$1 AND key=$2`,
		scope, key).Scan(&stored, &resp); err != nil {
		if isNoRows(err) { // dropped a moment ago: claim it again
			return a.OpenIdemClaim(ctx, keyID, route, key, hash)
		}
		return nil, err
	}
	if !hmac.Equal(stored, hash) {
		return nil, ErrD(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "this Idempotency-Key was used with another request",
			map[string]any{"field": "Idempotency-Key"})
	}
	if resp == nil {
		// cut short long ago: this request takes the key over
		tag, err := a.DB.Exec(ctx, `UPDATE idempotency_records SET created_at = now() WHERE scope=$1 AND key=$2 AND response IS NULL
			AND created_at < now() - make_interval(secs => $3)`, scope, key, OpenIdemStale.Seconds())
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 1 {
			return nil, nil
		}
		return nil, ErrD(http.StatusConflict, "IDEMPOTENCY_IN_PROGRESS", "the first request with this Idempotency-Key is still running; send it again in a moment",
			map[string]any{"retry_after": 1})
	}
	var hit struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(resp, &hit); err != nil {
		return nil, err
	}
	return &OpenIdemHit{Status: hit.Status, Body: []byte(hit.Body)}, nil
}

// OpenIdemSave keeps the answer of what was done, byte for byte (as text:
// jsonb would reorder it).
func (a *App) OpenIdemSave(ctx context.Context, keyID int64, route, key string, status int, body []byte) error {
	_, err := a.DB.Exec(ctx, `UPDATE idempotency_records SET response=jsonb_build_object('status', $3::int, 'body', $4::text)
		WHERE scope=$1 AND key=$2`, openIdemScope(keyID, route), key, status, string(body))
	return err
}

// OpenIdemDrop lets the key go: nothing was done.
func (a *App) OpenIdemDrop(ctx context.Context, keyID int64, route, key string) error {
	_, err := a.DB.Exec(ctx, `DELETE FROM idempotency_records WHERE scope=$1 AND key=$2`, openIdemScope(keyID, route), key)
	return err
}
