package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The platform's keys to /ops/v1 (docs/OPS_API_DESIGN.md §5, YY1–YY5): the
// scripts the platform runs to fill a new city (冷启动) sign in with one. A
// key is made by a platform administrator, only from fixed addresses, for 90
// days at most, and ticks what it may do of nine things and which of the
// platform's accounts (运营号) it may write as. It is shown once; only an
// HMAC of it is kept. The keys live apart from the merchants' (api_keys), so
// that nothing a merchant's key may do can ever be done with one of these,
// nor the other way round.

const (
	// OpsKeyMax is how many working keys the platform may have (YY2).
	OpsKeyMax = 10
	// OpsKeyLife is the longest a key works (YY4).
	OpsKeyLife = 90 * 24 * time.Hour
	// opsKeyRange4, opsKeyRange6 are the widest ranges a key is used from
	// (YY4: from the platform's own servers)
	opsKeyRange4 = 16
	opsKeyRange6 = 32
	// OpsKeyGrace is how long the key before "换一把新的" still works.
	OpsKeyGrace = 24 * time.Hour
	// opsKeySoon: the one who made it is told this long before it ends
	opsKeySoon = 14 * 24 * time.Hour
	// opsKeyIdle: and once when nobody used it this long
	opsKeyIdle = 30 * 24 * time.Hour

	opsKeyBody = 34 // random characters after the prefix, then openKeyCheck
	// opsZone is the platform's day: the keys' daily calls, the accounts'
	// daily comments and follows (YY5, YY17, YY30)
	opsZone = "Asia/Manila"
)

// OpsPerms are what a key may do (YY3), in the order they are shown.
var OpsPerms = []string{"accounts", "feed", "comment", "post", "chat", "support", "directory", "news", "fx"}

// OpsKeyPrefix is how the keys of a mode begin: hm_ops_ on the site,
// hm_ops_test_ on the sandbox (YY1).
func OpsKeyPrefix(mode string) string {
	if mode == "test" {
		return "hm_ops_test_"
	}
	return "hm_ops_"
}

func newOpsKeyToken(mode string) string {
	prefix := OpsKeyPrefix(mode)
	body := randBase62(opsKeyBody)
	return prefix + body + openKeyChecksum(prefix+body)
}

// OpsKeyShape says whether s looks like an ops key at all: the right prefix
// and length and a check that matches. Anything else is turned away without
// a look in the database.
func OpsKeyShape(s string) (mode string, ok bool) {
	// the test prefix first: it begins as the live one does
	for _, m := range []string{"test", "live"} {
		p := OpsKeyPrefix(m)
		if !strings.HasPrefix(s, p) || len(s) != len(p)+opsKeyBody+openKeyCheck {
			continue
		}
		for i := len(p); i < len(s); i++ {
			if !strings.ContainsRune(base62, rune(s[i])) {
				return "", false
			}
		}
		if openKeyChecksum(s[:len(s)-openKeyCheck]) != s[len(s)-openKeyCheck:] {
			return "", false
		}
		return m, true
	}
	return "", false
}

func (a *App) opsKeyHash(token string) []byte {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("ops-key:"))
	m.Write([]byte(token))
	return m.Sum(nil)
}

// OpsKey is one key as the platform's administrators see it; never the key.
type OpsKey struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Mode     string     `json:"mode"`
	Hint     string     `json:"hint"`
	OldHint  string     `json:"old_hint,omitempty"`
	OldUntil *time.Time `json:"old_until,omitempty"`
	Perms    []string   `json:"perms"`
	// AccountIDs, PlazaIDs: the accounts it may write as, or those of these
	// cities; both empty is every account (YY3)
	AccountIDs []int64    `json:"account_ids"`
	PlazaIDs   []int64    `json:"plaza_ids"`
	AllowedIPs []string   `json:"allowed_ips"`
	ExpiresAt  time.Time  `json:"expires_at"`
	Note       string     `json:"note"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	RevokeWhy  string     `json:"revoke_reason,omitempty"`
	PausedAt   *time.Time `json:"paused_at,omitempty"`
	PauseWhy   string     `json:"pause_reason,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastUsedIP string     `json:"last_used_ip"`
	State      string     `json:"state"`
	// ExpiresSoon: it ends within 14 days; Unused: nobody used it for 30
	ExpiresSoon bool `json:"expires_soon,omitempty"`
	Unused      bool `json:"unused,omitempty"`
	// WebhookURL: the key's own address, told of batches done and posts
	// decided (YY34, YY41); WebhookHint the end of its signing secret
	WebhookURL  string `json:"webhook_url"`
	WebhookHint string `json:"webhook_hint,omitempty"`
	// EndsBy: the latest a change may have it end, 90 days from when it was
	// made or last renewed (YY4)
	EndsBy      time.Time `json:"ends_by"`
	createdByID int64
}

func (k *OpsKey) state(now time.Time) string {
	switch {
	case k.RevokedAt != nil:
		return KeyRevoked
	case !now.Before(k.ExpiresAt):
		return KeyExpired
	case k.PausedAt != nil:
		return KeyPaused
	}
	return KeyActive
}

// Can says the key may do one of the nine things.
func (k *OpsKey) Can(perm string) bool { return slices.Contains(k.Perms, perm) }

// AllowsIP says the key may be used from the address.
func (k *OpsKey) AllowsIP(ip string) bool {
	return len(k.AllowedIPs) > 0 && ipAllowed(k.AllowedIPs, ip)
}

const opsKeyCols = `k.id, k.name, k.mode, k.last4, k.old_last4, k.old_until, k.perms, k.account_ids, k.plaza_ids, k.allowed_ips,
	k.expires_at, k.note, k.created_by, coalesce((SELECT u.display_name FROM users u WHERE u.id = k.created_by), ''), k.created_at,
	k.updated_at, k.revoked_at, k.revoke_reason, k.paused_at, k.pause_reason, k.last_used_at, k.last_used_ip, k.webhook_url, k.webhook_last4,
	coalesce(k.renewed_at, k.created_at)`

func scanOpsKey(row pgx.Row) (*OpsKey, error) {
	k := &OpsKey{}
	var last4, oldLast4, hookLast4 string
	if err := row.Scan(&k.ID, &k.Name, &k.Mode, &last4, &oldLast4, &k.OldUntil, &k.Perms, &k.AccountIDs, &k.PlazaIDs, &k.AllowedIPs,
		&k.ExpiresAt, &k.Note, &k.createdByID, &k.CreatedBy, &k.CreatedAt, &k.UpdatedAt, &k.RevokedAt, &k.RevokeWhy, &k.PausedAt,
		&k.PauseWhy, &k.LastUsedAt, &k.LastUsedIP, &k.WebhookURL, &hookLast4, &k.EndsBy); err != nil {
		return nil, err
	}
	k.EndsBy = k.EndsBy.Add(OpsKeyLife)
	if hookLast4 != "" {
		k.WebhookHint = "whsec_…" + hookLast4
	}
	now := time.Now()
	k.Hint = OpsKeyPrefix(k.Mode) + "…" + last4
	if k.OldUntil != nil && now.Before(*k.OldUntil) && oldLast4 != "" {
		k.OldHint = OpsKeyPrefix(k.Mode) + "…" + oldLast4
	} else {
		k.OldUntil = nil
	}
	for _, l := range []*[]int64{&k.AccountIDs, &k.PlazaIDs} {
		if *l == nil {
			*l = []int64{}
		}
	}
	if k.Perms == nil {
		k.Perms = []string{}
	}
	if k.AllowedIPs == nil {
		k.AllowedIPs = []string{}
	}
	k.State = k.state(now)
	if k.State == KeyActive {
		k.ExpiresSoon = k.ExpiresAt.Sub(now) < opsKeySoon
		last := k.CreatedAt
		if k.LastUsedAt != nil {
			last = *k.LastUsedAt
		}
		k.Unused = now.Sub(last) > opsKeyIdle
	}
	return k, nil
}

func opsKeyByID(ctx context.Context, q Querier, id int64) (*OpsKey, error) {
	k, err := scanOpsKey(q.QueryRow(ctx, `SELECT `+opsKeyCols+` FROM ops_keys k WHERE k.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return k, err
}

// AdminOpsKeys lists the platform's keys, working ones first.
func (a *App) AdminOpsKeys(ctx context.Context) ([]*OpsKey, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+opsKeyCols+` FROM ops_keys k
		ORDER BY (k.revoked_at IS NULL AND k.expires_at > now()) DESC, k.id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OpsKey{}
	for rows.Next() {
		k, err := scanOpsKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// AdminOpsKey is one key.
func (a *App) AdminOpsKey(ctx context.Context, id int64) (*OpsKey, error) {
	return opsKeyByID(ctx, a.DB, id)
}

// OpsKeyInput is what an administrator fills in for a key.
type OpsKeyInput struct {
	Name       string     `json:"name"`
	Perms      []string   `json:"perms"`
	AccountIDs []int64    `json:"account_ids"`
	PlazaIDs   []int64    `json:"plaza_ids"`
	AllowedIPs []string   `json:"allowed_ips"`
	ExpiresAt  *time.Time `json:"expires_at"`
	Note       string     `json:"note"`
	// Scope is what was picked, all, some or city: with none ticked, some and
	// city are refused, not taken for all (review bea0966 F29-1). "": as the
	// lists say.
	Scope string `json:"scope"`
	// Password is the administrator's password again (YY2).
	Password string `json:"password"`
}

var (
	errOpsKeyLimit = Err(http.StatusConflict, "KEY_LIMIT", "the platform may have at most 10 working ops keys")
	errOpsKeyGone  = Err(http.StatusConflict, "KEY_REVOKED", "the key was revoked: make a new one")
	errOpsKeyEnded = Err(http.StatusConflict, "KEY_EXPIRED", "the key ended: make a new one")
)

func (a *App) checkOpsKeyInput(ctx context.Context, id int64, in *OpsKeyInput) error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 40 {
		return OpenFieldError("name", "a name of 1 to 40 characters")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 200 {
		return OpenFieldError("note", "at most 200 characters")
	}
	perms := []string{}
	for _, p := range in.Perms {
		if !slices.Contains(OpsPerms, p) {
			return OpenFieldError("perms", "unknown permission: "+p)
		}
		if !slices.Contains(perms, p) {
			perms = append(perms, p)
		}
	}
	if len(perms) == 0 {
		return OpenFieldError("perms", "tick at least one")
	}
	slices.SortFunc(perms, func(x, y string) int { return slices.Index(OpsPerms, x) - slices.Index(OpsPerms, y) })
	in.Perms = perms
	ips, err := cleanIPs(in.AllowedIPs, "allowed_ips")
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		// the scripts run on the platform's own servers (YY4)
		return OpenFieldError("allowed_ips", "give the addresses or ranges the key is used from")
	}
	for _, s := range ips {
		// 0.0.0.0/0 is no address at all (review bea0966 B54a-29)
		p, err := netip.ParsePrefix(s)
		if err != nil {
			continue // one address
		}
		least := opsKeyRange6
		if p.Addr().Is4() {
			least = opsKeyRange4
		} else if p.Addr().Is4In6() {
			least = 96 + opsKeyRange4
		}
		if p.Bits() < least {
			return OpenFieldError("allowed_ips", fmt.Sprintf("%s is too many addresses: a range of /%d (IPv4) or /%d (IPv6) at most", s, opsKeyRange4, opsKeyRange6))
		}
	}
	in.AllowedIPs = ips
	if in.ExpiresAt != nil {
		if now := time.Now(); !in.ExpiresAt.After(now) || in.ExpiresAt.Sub(now) > OpsKeyLife+time.Minute {
			return OpenFieldError("expires_at", "a key works for at most 90 days")
		}
	}
	in.AccountIDs = cleanIDs(in.AccountIDs)
	in.PlazaIDs = cleanIDs(in.PlazaIDs)
	switch {
	case in.Scope == "some" && len(in.AccountIDs) == 0:
		return OpenFieldError("account_ids", "tick at least one account")
	case in.Scope == "city" && len(in.PlazaIDs) == 0:
		return OpenFieldError("plaza_ids", "tick at least one city")
	}
	if len(in.AccountIDs) > 0 {
		var n int
		// one the key has already may be closed by now: the rest of the key
		// changes all the same (review bea0966 F29-4)
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customers c WHERE c.id = ANY($1) AND c.ops_at IS NOT NULL
				AND (c.closed_at IS NULL OR EXISTS (SELECT 1 FROM ops_keys k WHERE k.id = $2 AND c.id = ANY(k.account_ids)))`,
			in.AccountIDs, id).Scan(&n); err != nil {
			return err
		}
		if n != len(in.AccountIDs) {
			return OpenFieldError("account_ids", "not an account of the platform")
		}
	}
	if len(in.PlazaIDs) > 0 {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM plazas WHERE id = ANY($1)`, in.PlazaIDs).Scan(&n); err != nil {
			return err
		}
		if n != len(in.PlazaIDs) {
			return OpenFieldError("plaza_ids", "no such city")
		}
	}
	return nil
}

// cleanIDs drops what is not a number and the repeats, in order.
func cleanIDs(ids []int64) []int64 {
	out := []int64{}
	for _, id := range ids {
		if id > 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// opsAdminCheck is what a write of the keys asks of the administrator: two
// steps on and the password again (YY2).
func (a *App) opsAdminCheck(ctx context.Context, actor AdminActor, password string) error {
	var on bool
	if err := a.DB.QueryRow(ctx, `SELECT totp_on_at IS NOT NULL FROM users WHERE id=$1 AND is_platform_admin AND active`, actor.ID).
		Scan(&on); isNoRows(err) {
		return Err(http.StatusForbidden, "FORBIDDEN", "only a platform administrator makes ops keys")
	} else if err != nil {
		return err
	}
	if !on {
		return errTwoStepFirst
	}
	if password == "" {
		return OpenFieldError("password", "type your password again")
	}
	return a.checkPassword(ctx, actor.ID, password)
}

// AdminCreateOpsKey makes a key; the key is returned this once.
func (a *App) AdminCreateOpsKey(ctx context.Context, actor AdminActor, in OpsKeyInput) (*OpsKey, string, error) {
	if err := a.checkOpsKeyInput(ctx, 0, &in); err != nil {
		return nil, "", err
	}
	if err := a.opsAdminCheck(ctx, actor, in.Password); err != nil {
		return nil, "", err
	}
	if in.ExpiresAt == nil {
		t := time.Now().Add(OpsKeyLife).Truncate(time.Second)
		in.ExpiresAt = &t
	}
	mode := a.OpenKeyMode()
	token := newOpsKeyToken(mode)
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time: two made at once count each other
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_keys'))`); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ops_keys WHERE revoked_at IS NULL AND expires_at > now()`).Scan(&n); err != nil {
			return err
		}
		if n >= OpsKeyMax {
			return errOpsKeyLimit
		}
		if err := tx.QueryRow(ctx, `INSERT INTO ops_keys (name, mode, hash, last4, perms, account_ids, plaza_ids, allowed_ips, expires_at,
				note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			in.Name, mode, a.opsKeyHash(token), token[len(token)-4:], in.Perms, in.AccountIDs, in.PlazaIDs, in.AllowedIPs, *in.ExpiresAt,
			in.Note, actor.ID).Scan(&id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ops_key.created", "ops_key", id, map[string]any{"name": in.Name, "perms": in.Perms,
			"account_ids": in.AccountIDs, "plaza_ids": in.PlazaIDs, "allowed_ips": in.AllowedIPs, "expires_at": in.ExpiresAt})
	})
	if err != nil {
		return nil, "", err
	}
	k, err := opsKeyByID(ctx, a.DB, id)
	return k, token, err
}

// AdminUpdateOpsKey changes a key's name, permissions, accounts, addresses
// and end (as it was when not said); a revoked key, or one that ended,
// changes no more: the same secret came back to work, past the ten (review
// bea0966 B54a-6). It ends 90 days from when it was made or renewed at the
// latest.
func (a *App) AdminUpdateOpsKey(ctx context.Context, actor AdminActor, id int64, in OpsKeyInput) (*OpsKey, error) {
	if err := a.checkOpsKeyInput(ctx, id, &in); err != nil {
		return nil, err
	}
	if err := a.opsAdminCheck(ctx, actor, in.Password); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		old, err := scanOpsKey(tx.QueryRow(ctx, `SELECT `+opsKeyCols+` FROM ops_keys k WHERE k.id=$1 FOR UPDATE`, id))
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if old.RevokedAt != nil {
			return errOpsKeyGone
		}
		if old.State == KeyExpired {
			return errOpsKeyEnded
		}
		if in.ExpiresAt == nil {
			in.ExpiresAt = &old.ExpiresAt
		}
		if in.ExpiresAt.After(old.EndsBy.Add(time.Minute)) && in.ExpiresAt.After(old.ExpiresAt) {
			return ErrD(http.StatusUnprocessableEntity, "KEY_TOO_LONG", "a key works for at most 90 days from when it was made or renewed: renew it first",
				map[string]any{"field": "expires_at", "ends_by": old.EndsBy})
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_keys SET name=$2, perms=$3, account_ids=$4, plaza_ids=$5, allowed_ips=$6, expires_at=$7,
				note=$8, updated_by=$9, updated_at=now(), told_expiry_at = CASE WHEN expires_at = $7 THEN told_expiry_at END WHERE id=$1`,
			id, in.Name, in.Perms, in.AccountIDs, in.PlazaIDs, in.AllowedIPs, *in.ExpiresAt, in.Note, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ops_key.updated", "ops_key", id, map[string]any{"name": in.Name, "perms": in.Perms,
			"old_perms": old.Perms, "account_ids": in.AccountIDs, "plaza_ids": in.PlazaIDs, "allowed_ips": in.AllowedIPs,
			"old_allowed_ips": old.AllowedIPs, "expires_at": in.ExpiresAt})
	})
	if err != nil {
		return nil, err
	}
	return opsKeyByID(ctx, a.DB, id)
}

// AdminRenewOpsKey makes a new key in place of one: the old one works
// another 24 hours, so that the scripts can be moved over (YY4). Renewed
// again within them (the new one was lost before it was used), the first
// keeps the hours it was given and the one in between stops at once (review
// bea0966 B54a-20: the scripts still on the first were locked out).
func (a *App) AdminRenewOpsKey(ctx context.Context, actor AdminActor, id int64, password string) (*OpsKey, string, error) {
	if err := a.opsAdminCheck(ctx, actor, password); err != nil {
		return nil, "", err
	}
	var token string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		k, err := scanOpsKey(tx.QueryRow(ctx, `SELECT `+opsKeyCols+` FROM ops_keys k WHERE k.id=$1 FOR UPDATE`, id))
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if k.State == KeyExpired {
			return errOpsKeyEnded
		}
		if k.State != KeyActive && k.State != KeyPaused {
			return errOpsKeyGone
		}
		token = newOpsKeyToken(k.Mode)
		if _, err := tx.Exec(ctx, `UPDATE ops_keys SET old_hash = CASE WHEN old_until > now() THEN old_hash ELSE hash END,
				old_last4 = CASE WHEN old_until > now() THEN old_last4 ELSE last4 END,
				old_until = CASE WHEN old_until > now() THEN old_until ELSE now() + $2 * interval '1 second' END,
				hash=$3, last4=$4, updated_by=$5, updated_at=now(), renewed_at=now() WHERE id=$1`,
			id, OpsKeyGrace.Seconds(), a.opsKeyHash(token), token[len(token)-4:], actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ops_key.renewed", "ops_key", id, map[string]any{"name": k.Name})
	})
	if err != nil {
		return nil, "", err
	}
	k, err := opsKeyByID(ctx, a.DB, id)
	return k, token, err
}

// AdminOpsKeyAction revokes a key for good, pauses it for a while, or lets
// it work again: the password again but for the pause, which only stops.
func (a *App) AdminOpsKeyAction(ctx context.Context, actor AdminActor, id int64, action, reason, password string) (*OpsKey, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, OpenFieldError("reason", "at most 200 characters")
	}
	var q string
	args := []any{id, actor.ID, reason}
	switch action {
	case "revoke":
		if err := a.opsAdminCheck(ctx, actor, password); err != nil {
			return nil, err
		}
		q = `UPDATE ops_keys SET revoked_at=now(), revoked_by=$2, revoke_reason=$3, old_until=NULL, updated_at=now() WHERE id=$1 AND revoked_at IS NULL`
	case "pause":
		if reason == "" {
			return nil, OpenFieldError("reason", "say why")
		}
		q = `UPDATE ops_keys SET paused_at=now(), paused_by=$2, pause_reason=$3, updated_at=now() WHERE id=$1 AND revoked_at IS NULL AND paused_at IS NULL`
	case "resume":
		if err := a.opsAdminCheck(ctx, actor, password); err != nil {
			return nil, err
		}
		q = `UPDATE ops_keys SET paused_at=NULL, paused_by=NULL, pause_reason='', updated_by=$2, updated_at=now()
			WHERE id=$1 AND revoked_at IS NULL AND paused_at IS NOT NULL`
		args = args[:2]
	default:
		return nil, ErrNotFound
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if _, err := opsKeyByID(ctx, tx, id); err != nil {
				return err
			}
			return nil // already so
		}
		return adminAudit(ctx, tx, actor, "ops_key."+action, "ops_key", id, map[string]any{"reason": reason})
	})
	if err != nil {
		return nil, err
	}
	return opsKeyByID(ctx, a.DB, id)
}

// Ops sign-in errors (YY1): the open API's, with the platform's words.
var (
	ErrOpsKeyPaused = Err(http.StatusForbidden, "KEY_PAUSED", "the platform paused this key; ask the platform's administrators")
	ErrOpsKeyMode   = Err(http.StatusUnauthorized, "KEY_WRONG_SITE", "a test key works only on the sandbox, a live key only on the site")
)

// OpsKeyRefusal is a key of ours that may not be used now, for the request
// log: a revoked key still being tried is an alert (YY9).
type OpsKeyRefusal struct {
	Err   *Error
	KeyID int64
}

func (r *OpsKeyRefusal) Error() string { return r.Err.Error() }
func (r *OpsKeyRefusal) Unwrap() error { return r.Err }

// OpsKeyByToken is the key a call signs in with.
func (a *App) OpsKeyByToken(ctx context.Context, token string) (*OpsKey, error) {
	mode, ok := OpsKeyShape(token)
	if !ok {
		return nil, ErrKeyInvalid
	}
	if mode != a.OpenKeyMode() {
		return nil, ErrOpsKeyMode
	}
	h := a.opsKeyHash(token)
	k, err := scanOpsKey(a.DB.QueryRow(ctx, `SELECT `+opsKeyCols+` FROM ops_keys k
		WHERE k.hash=$1 OR (k.old_hash=$1 AND (k.old_until > now() OR k.revoked_at IS NOT NULL))`, h))
	if isNoRows(err) {
		return nil, ErrKeyInvalid
	} else if err != nil {
		return nil, err
	}
	var refuse *Error
	switch k.State {
	case KeyRevoked:
		refuse = ErrKeyRevoked
	case KeyExpired:
		refuse = ErrKeyExpired
	case KeyPaused:
		refuse = ErrOpsKeyPaused
	}
	if refuse != nil {
		return nil, &OpsKeyRefusal{Err: refuse, KeyID: k.ID}
	}
	return k, nil
}

// OpsKeyGuess says the error is a key that is none of ours.
func OpsKeyGuess(err error) bool {
	var r *OpsKeyRefusal
	return errors.Is(err, ErrKeyInvalid) && !errors.As(err, &r)
}

// TouchOpsKey notes the key's last use.
func (a *App) TouchOpsKey(ctx context.Context, id int64, ip string) error {
	_, err := a.DB.Exec(ctx, `UPDATE ops_keys SET last_used_at=now(), last_used_ip=$2 WHERE id=$1`, id, ip)
	return err
}

// opsKeyReach says whether the key may write as the account (YY3): one of
// its own, or of its cities; every account when it names neither.
func (k *OpsKey) reaches(accountID, plazaID int64) bool {
	if len(k.AccountIDs) == 0 && len(k.PlazaIDs) == 0 {
		return true
	}
	return slices.Contains(k.AccountIDs, accountID) || plazaID != 0 && slices.Contains(k.PlazaIDs, plazaID)
}
