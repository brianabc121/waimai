package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/safeurl"
)

// Webhooks (docs/OPEN_API_DESIGN.md §6.8): what happened at a merchant's
// stores is written by the database in the same transaction as the change
// (open_events, the outbox; migration 00274), handed to the merchant's
// addresses that want it and sent from the API servers (httpapi), signed
// as Standard Webhooks sign, tried again for 3 days. GET /open/v1/events
// reads the same events back for 30 days.

// WebhookTypes are the events (§6.8): money given back on an order
// (order.refunded) came with batch 4 上, a customer's balance or stored
// value changing (wallet.changed) with batch 4 下, a pushed platform
// order's sum not matching the platform's (order.amount_mismatch) with
// batch 5 上, the store changing an order's details (order.details_changed)
// with docs/ORDER_EDIT_DESIGN.md §10, a customer asking the store to change
// them (order.change_requested) with its batch 2 below, its discount after
// the rider set off (order.amount_changed) with docs/CASH_CHANGE_DESIGN.md §9,
// a delivery that failed (order.delivery_failed) with
// docs/DELIVERY_FAIL_DESIGN.md §7, an order that changed rider on the way
// (order.rider_swapped) with docs/RIDER_SWAP_DESIGN.md §7 (Q14), a review
// its writer deleted (review.deleted) with docs/STORE_REVIEW_DESIGN.md Q8.
var WebhookTypes = []string{
	"order.created", "order.status_changed", "order.items_changed", "order.cancelled", "order.refunded", "order.amount_mismatch",
	"order.details_changed", "order.change_requested", "order.amount_changed", "order.delivery_failed", "order.rider_swapped",
	"item.updated", "item.sold_out", "item.back_in_stock",
	"member.created", "member.updated",
	"store.status_changed",
	"table.opened", "table.closed",
	"stock.doc_posted", "stock.low",
	"review.created", "review.deleted",
	"wallet.changed",
	// the merchant can only look for what it owes the platform, and works
	// again (docs/PLATFORM_FEE_DESIGN.md §4.14)
	"merchant.fee_locked", "merchant.fee_unlocked",
	// an export a key asked for is ready to be read (open_exports.go;
	// 评估 96a6f25 第 7 批)
	"export.ready",
}

const (
	// MaxWebhooks a merchant (§6.8)
	MaxWebhooks = 10
	// WebhookTryDays: an event is tried this long, then given up; an
	// address that got nothing through for as long is turned off
	WebhookTryDays = 3
	// WebhookResendDays: what may be sent again by hand
	WebhookResendDays = 15
	// OpenEventDays: what GET /open/v1/events reads back
	OpenEventDays = 30
	// webhookOldDays: a secret replaced still signs this long
	webhookOldDays = 7
)

// webhookWaits are the waits after each failure (§6.8); after the last,
// every 12 hours until WebhookTryDays.
var webhookWaits = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour, 10 * time.Hour}

// WebhookWait is the wait after the n-th failure (n from 1).
func WebhookWait(n int) time.Duration {
	if n >= 1 && n <= len(webhookWaits) {
		return webhookWaits[n-1]
	}
	return 12 * time.Hour
}

// WebhookEndpoint is a merchant's address.
type WebhookEndpoint struct {
	ID          int64      `json:"id"`
	MerchantID  int64      `json:"merchant_id"`
	KeyID       *int64     `json:"key_id"`
	KeyName     string     `json:"key_name"`
	URL         string     `json:"url"`
	Note        string     `json:"note"`
	Hint        string     `json:"hint"`
	OldUntil    *time.Time `json:"old_until"`
	Types       []string   `json:"types"`
	AllBranches bool       `json:"all_branches"`
	BranchIDs   []int64    `json:"branch_ids"`
	// Reach is the stores it reaches now: its list, or for every store
	// the stores its owner owns, or those of the key that made it (review
	// a8647ba A-7, D-1)
	Reach       []int64    `json:"reach"`
	PII         bool       `json:"pii"`
	Status      string     `json:"status"`
	DisabledAt  *time.Time `json:"disabled_at"`
	DisabledWhy string     `json:"disabled_reason"`
	FailingFrom *time.Time `json:"failing_since"`
	LastOKAt    *time.Time `json:"last_ok_at"`
	LastFailAt  *time.Time `json:"last_fail_at"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	// the last 24 hours: sent, failed (tried again or given up), waiting
	Sent24   int  `json:"sent_24h"`
	Failed24 int  `json:"failed_24h"`
	Waiting  int  `json:"waiting"`
	AvgMs24  int  `json:"avg_ms_24h"`
	CanEdit  bool `json:"can_manage"`
	// Stranded: it reaches no store now; any owner may take it away.
	Stranded bool `json:"stranded,omitempty"`

	secret, oldSecret []byte
}

const webhookCols = `w.id, w.merchant_id, w.key_id, COALESCE(k.name, ''), w.url, w.note, w.secret_last4, w.old_until, w.types,
	w.all_branches, w.branch_ids, w.pii, w.status, w.disabled_at, w.disabled_reason, w.failing_since, w.last_ok_at, w.last_fail_at,
	COALESCE(u.display_name, ''), w.created_at, w.updated_at, w.secret, w.old_secret,
	(SELECT count(*) FROM webhook_deliveries d WHERE d.endpoint_id = w.id AND d.status = 'ok' AND d.done_at > now() - interval '24 hours'),
	(SELECT count(*) FROM webhook_deliveries d WHERE d.endpoint_id = w.id AND d.attempts > 0 AND d.status <> 'ok' AND d.last_at > now() - interval '24 hours'),
	(SELECT count(*) FROM webhook_deliveries d WHERE d.endpoint_id = w.id AND d.status = 'pending'),
	(SELECT COALESCE(round(avg(d.last_ms)), 0)::int FROM webhook_deliveries d WHERE d.endpoint_id = w.id AND d.status = 'ok'
		AND d.done_at > now() - interval '24 hours'),
	CASE WHEN NOT w.all_branches THEN w.branch_ids WHEN w.key_id IS NULL THEN open_owned_stores(w.scope_by, w.merchant_id)
		WHEN k.all_branches THEN open_owned_stores(k.scope_by, k.merchant_id) ELSE k.branch_ids END`

const webhookFrom = ` FROM webhook_endpoints w LEFT JOIN api_keys k ON k.id = w.key_id LEFT JOIN users u ON u.id = w.created_by`

func scanWebhook(row pgx.Row) (*WebhookEndpoint, error) {
	w := &WebhookEndpoint{}
	var last4 string
	if err := row.Scan(&w.ID, &w.MerchantID, &w.KeyID, &w.KeyName, &w.URL, &w.Note, &last4, &w.OldUntil, &w.Types,
		&w.AllBranches, &w.BranchIDs, &w.PII, &w.Status, &w.DisabledAt, &w.DisabledWhy, &w.FailingFrom, &w.LastOKAt, &w.LastFailAt,
		&w.CreatedBy, &w.CreatedAt, &w.UpdatedAt, &w.secret, &w.oldSecret, &w.Sent24, &w.Failed24, &w.Waiting, &w.AvgMs24, &w.Reach); err != nil {
		return nil, err
	}
	w.Hint = "whsec_…" + last4
	if w.BranchIDs == nil {
		w.BranchIDs = []int64{}
	}
	if w.Reach == nil {
		w.Reach = []int64{}
	}
	if w.OldUntil != nil && !w.OldUntil.After(time.Now()) {
		w.OldUntil = nil
	}
	return w, nil
}

func scanWebhooks(rows pgx.Rows, err error) ([]*WebhookEndpoint, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*WebhookEndpoint{}
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// WebhookInput is an address as the owner or a key sets it.
type WebhookInput struct {
	URL         string   `json:"url"`
	Note        string   `json:"note"`
	Types       []string `json:"types"`
	AllBranches bool     `json:"all_branches"`
	BranchIDs   []int64  `json:"branch_ids"`
	PII         bool     `json:"pii"`
	Password    string   `json:"password"`
}

var errWebhookURL = ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the address must be https://, on the internet (not this network), with no user name or password",
	map[string]any{"field": "url"})

// checkWebhookURL: https, a name or address on the internet, no user and
// password in it (§6.8). WebhookLocal (tests) lets it be http and here.
func (a *App) checkWebhookURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 500 || u.Host == "" || u.User != nil || u.Fragment != "" {
		return "", errWebhookURL
	}
	if a.WebhookLocal {
		if u.Scheme != "https" && u.Scheme != "http" {
			return "", errWebhookURL
		}
		return u.String(), nil
	}
	if u.Scheme != "https" {
		return "", errWebhookURL
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil && !safeurl.Public(ip) {
		return "", errWebhookURL
	}
	if h := strings.ToLower(host); h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".local") || !strings.Contains(h, ".") {
		return "", errWebhookURL
	}
	return u.String(), nil
}

// tidyWebhook checks the input against the stores in reach (a key's, or
// the stores the owner owns) and the events allowed.
func (a *App) tidyWebhook(in *WebhookInput, all, reach []int64, allowed []string) error {
	u, err := a.checkWebhookURL(in.URL)
	if err != nil {
		return err
	}
	in.URL = u
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 60 {
		return ErrValidation("the note is at most 60 characters")
	}
	types := []string{}
	for _, t := range in.Types {
		if !slices.Contains(WebhookTypes, t) {
			return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "no such event: "+t, map[string]any{"field": "types"})
		}
		if allowed != nil && !slices.Contains(allowed, t) {
			return ErrD(http.StatusForbidden, "FORBIDDEN", "the key may not read what this event carries: "+t,
				map[string]any{"field": "types", "type": t})
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "pick at least one event", map[string]any{"field": "types"})
	}
	slices.Sort(types)
	in.Types = types
	if in.AllBranches {
		if len(reach) != len(all) {
			return ErrD(http.StatusForbidden, "FORBIDDEN", "all stores: only for whoever reaches every store", map[string]any{"field": "branch_ids"})
		}
		in.BranchIDs = []int64{}
		return nil
	}
	ids := []int64{}
	for _, b := range in.BranchIDs {
		if !slices.Contains(reach, b) {
			return ErrD(http.StatusUnprocessableEntity, "VALIDATION", fmt.Sprintf("store %d is not one in reach", b), map[string]any{"field": "branch_ids"})
		}
		if !slices.Contains(ids, b) {
			ids = append(ids, b)
		}
	}
	if len(ids) == 0 {
		return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "pick at least one store", map[string]any{"field": "branch_ids"})
	}
	slices.Sort(ids)
	in.BranchIDs = ids
	return nil
}

// newWebhookSecret is "whsec_" and 24 random bytes in base64, as Standard
// Webhooks writes them; what signs is the bytes.
func newWebhookSecret() string {
	return "whsec_" + base64.StdEncoding.EncodeToString(randomBytes(24))
}

func webhookWhat(id int64, old bool) string {
	if old {
		return fmt.Sprintf("webhook_endpoints.old_secret:%d", id)
	}
	return fmt.Sprintf("webhook_endpoints.secret:%d", id)
}

// WebhookSecrets are the secrets that sign what goes to the address: the
// current one, and the one before while it still signs (§6.8).
func (a *App) WebhookSecrets(ctx context.Context, w *WebhookEndpoint) ([]string, error) {
	s, err := a.openString(ctx, webhookWhat(w.ID, false), w.secret)
	if err != nil {
		return nil, err
	}
	out := []string{s}
	if w.OldUntil != nil && len(w.oldSecret) > 0 {
		if o, err := a.openString(ctx, webhookWhat(w.ID, true), w.oldSecret); err == nil {
			out = append(out, o)
		}
	}
	return out, nil
}

// ---- the owner's (the back office) ----

// strandedWebhook is an address that reaches no store now (its owner owns
// none, or its key reaches none): nothing is sent to it and it still takes
// one of the merchant's 10, so every owner of a store of the merchant sees
// it and may take it away, nothing else (review 21f1e0c B34+B35-4).
func strandedWebhook(u *User, w *WebhookEndpoint) bool {
	return len(w.Reach) == 0 && len(ownerStores(u, w.MerchantID)) > 0
}

// canManageWebhook: the owner of every store it reaches.
func canManageWebhook(u *User, w *WebhookEndpoint, all []int64) bool {
	return canManageKey(u, &OpenKey{MerchantID: w.MerchantID, AllBranches: w.AllBranches, BranchIDs: w.BranchIDs, Reach: w.Reach}, all)
}

// Webhooks lists a merchant's addresses for the owner at a store.
func (a *App) Webhooks(ctx context.Context, u *User, branchID int64) ([]*WebhookEndpoint, error) {
	if u.RoleIn(branchID) != "owner" {
		return nil, Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
	}
	mid, err := branchMerchant(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	all, err := openStoreIDs(ctx, a.DB, mid)
	if err != nil {
		return nil, err
	}
	l, err := scanWebhooks(a.DB.Query(ctx, `SELECT `+webhookCols+webhookFrom+` WHERE w.merchant_id=$1 AND w.deleted_at IS NULL ORDER BY w.id`, mid))
	if err != nil {
		return nil, err
	}
	// only those that reach a store the person owns, as the keys' list
	// (review a8647ba D-8)
	own := ownerStores(u, mid)
	out := []*WebhookEndpoint{}
	for _, w := range l {
		switch {
		case strandedWebhook(u, w):
			w.Stranded = true
		case !slices.ContainsFunc(w.Reach, func(b int64) bool { return slices.Contains(own, b) }):
			continue
		default:
			w.CanEdit = canManageWebhook(u, w, all)
		}
		out = append(out, w)
	}
	return out, nil
}

// WebhookByID reads an address of any merchant (the sender, the platform).
func (a *App) WebhookByID(ctx context.Context, id int64) (*WebhookEndpoint, error) {
	w, err := scanWebhook(a.DB.QueryRow(ctx, `SELECT `+webhookCols+webhookFrom+` WHERE w.id=$1 AND w.deleted_at IS NULL`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return w, err
}

// WebhookActor is who changes an address: the owner at a store (with the
// password again), or a key for the addresses it made.
type WebhookActor struct {
	User     *User
	BranchID int64
	Key      *OpenKey
}

func (a *App) webhookScope(ctx context.Context, by WebhookActor, password string) (mid int64, all []int64, err error) {
	if by.Key != nil {
		mid = by.Key.MerchantID
	} else if mid, err = a.keyGate(ctx, by.User, by.BranchID, password); err != nil {
		return 0, nil, err
	}
	all, err = openStoreIDs(ctx, a.DB, mid)
	return mid, all, err
}

// managedWebhook is an address the actor may change: the owner's of every
// store it reaches, or the key's own.
func (a *App) managedWebhook(ctx context.Context, by WebhookActor, mid int64, all []int64, id int64) (*WebhookEndpoint, error) {
	w, err := a.WebhookByID(ctx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case w.MerchantID != mid:
		return nil, ErrNotFound
	case by.Key != nil:
		if w.KeyID == nil || *w.KeyID != by.Key.ID {
			return nil, ErrNotFound
		}
	case !canManageWebhook(by.User, w, all):
		return nil, Err(http.StatusForbidden, "NOT_YOURS", "it reaches a store you do not own")
	}
	return w, nil
}

func (a *App) webhookAudit(ctx context.Context, tx pgx.Tx, by WebhookActor, action string, detail map[string]any) error {
	if by.Key != nil {
		// the key's first store; one of every store has none listed
		var b int64
		if len(by.Key.BranchIDs) > 0 {
			b = by.Key.BranchIDs[0]
		} else if err := tx.QueryRow(ctx, `SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id LIMIT 1`,
			by.Key.MerchantID).Scan(&b); err != nil {
			return err
		}
		return audit(ctx, tx, b, 0, Actor{Type: "staff", ID: by.Key.UserID, Via: "api"}, action, detail)
	}
	return audit(ctx, tx, by.BranchID, 0, Actor{Type: "staff", ID: by.User.ID}, action, detail)
}

// CreateWebhook adds an address; its secret is returned this once. reach
// and allowed are a key's stores and events (nil for the owner's: the
// stores the owner owns, review a8647ba D-1).
func (a *App) CreateWebhook(ctx context.Context, by WebhookActor, in WebhookInput, reach []int64, allowed []string) (*WebhookEndpoint, string, error) {
	mid, all, err := a.webhookScope(ctx, by, in.Password)
	if err != nil {
		return nil, "", err
	}
	if by.Key == nil {
		reach = ownerStores(by.User, mid)
	}
	if err := a.tidyWebhook(&in, all, reach, allowed); err != nil {
		return nil, "", err
	}
	createdBy := int64(0)
	var keyID *int64
	if by.Key != nil {
		createdBy, keyID = by.Key.UserID, &by.Key.ID
		in.PII = by.Key.PII // what the key may see, no more
	} else {
		createdBy = by.User.ID
	}
	secret := newWebhookSecret()
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('webhooks'), $1::int)`, mid); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM webhook_endpoints WHERE merchant_id=$1 AND deleted_at IS NULL`, mid).Scan(&n); err != nil {
			return err
		}
		if n >= MaxWebhooks {
			return Err(http.StatusConflict, "TOO_MANY_WEBHOOKS", fmt.Sprintf("a merchant has at most %d addresses", MaxWebhooks))
		}
		if err := tx.QueryRow(ctx, `INSERT INTO webhook_endpoints (merchant_id, key_id, url, note, secret, secret_last4, types, all_branches,
			branch_ids, pii, created_by, scope_by) VALUES ($1,$2,$3,$4,'\x',$5,$6,$7,$8,$9,$10,$10) RETURNING id`,
			mid, keyID, in.URL, in.Note, secret[len(secret)-4:], in.Types, in.AllBranches, in.BranchIDs, in.PII, createdBy).Scan(&id); err != nil {
			return err
		}
		sealed, err := a.sealString(ctx, "settings", webhookWhat(id, false), secret)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET secret=$2 WHERE id=$1`, id, sealed); err != nil {
			return err
		}
		return a.webhookAudit(ctx, tx, by, "webhook.created", map[string]any{"webhook_id": id, "url": in.URL, "types": in.Types,
			"all_branches": in.AllBranches, "branch_ids": in.BranchIDs, "pii": in.PII})
	})
	if err != nil {
		return nil, "", err
	}
	w, err := a.WebhookByID(ctx, id)
	if err == nil {
		w.CanEdit = true
	}
	return w, secret, err
}

// UpdateWebhook changes an address's place, events, stores or note.
func (a *App) UpdateWebhook(ctx context.Context, by WebhookActor, id int64, in WebhookInput, reach []int64, allowed []string) (*WebhookEndpoint, error) {
	mid, all, err := a.webhookScope(ctx, by, in.Password)
	if err != nil {
		return nil, err
	}
	w, err := a.managedWebhook(ctx, by, mid, all, id)
	if err != nil {
		return nil, err
	}
	scopeBy := int64(0)
	if by.Key == nil {
		// what it is to reach now: the stores the owner owns (review a8647ba D-1)
		reach, scopeBy = ownerStores(by.User, mid), by.User.ID
	}
	if err := a.tidyWebhook(&in, all, reach, allowed); err != nil {
		return nil, err
	}
	if by.Key != nil {
		in.PII = by.Key.PII
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET url=$2, note=$3, types=$4, all_branches=$5, branch_ids=$6, pii=$7,
			scope_by=CASE WHEN $8::bigint = 0 THEN scope_by ELSE $8 END, updated_at=now()
			WHERE id=$1`, id, in.URL, in.Note, in.Types, in.AllBranches, in.BranchIDs, in.PII, scopeBy); err != nil {
			return err
		}
		return a.webhookAudit(ctx, tx, by, "webhook.updated", map[string]any{"webhook_id": id, "url": in.URL, "types": in.Types,
			"all_branches": in.AllBranches, "branch_ids": in.BranchIDs, "pii": in.PII,
			"before": map[string]any{"url": w.URL, "types": w.Types, "branch_ids": w.BranchIDs, "pii": w.PII}})
	})
	if err != nil {
		return nil, err
	}
	out, err := a.WebhookByID(ctx, id)
	if err == nil {
		out.CanEdit = true
	}
	return out, err
}

// RotateWebhookSecret makes a new secret; the old one signs too for 7 days
// (both signatures go, space apart, §6.8). The new one is returned once.
func (a *App) RotateWebhookSecret(ctx context.Context, by WebhookActor, id int64, password string) (*WebhookEndpoint, string, error) {
	mid, all, err := a.webhookScope(ctx, by, password)
	if err != nil {
		return nil, "", err
	}
	w, err := a.managedWebhook(ctx, by, mid, all, id)
	if err != nil {
		return nil, "", err
	}
	cur, err := a.openString(ctx, webhookWhat(id, false), w.secret)
	if err != nil {
		return nil, "", err
	}
	old, err := a.sealString(ctx, "settings", webhookWhat(id, true), cur)
	if err != nil {
		return nil, "", err
	}
	secret := newWebhookSecret()
	sealed, err := a.sealString(ctx, "settings", webhookWhat(id, false), secret)
	if err != nil {
		return nil, "", err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET secret=$2, secret_last4=$3, old_secret=$4,
			old_until=now() + make_interval(days => $5), updated_at=now() WHERE id=$1`,
			id, sealed, secret[len(secret)-4:], old, webhookOldDays); err != nil {
			return err
		}
		return a.webhookAudit(ctx, tx, by, "webhook.secret_rotated", map[string]any{"webhook_id": id})
	})
	if err != nil {
		return nil, "", err
	}
	out, err := a.WebhookByID(ctx, id)
	if err == nil {
		out.CanEdit = true
	}
	return out, secret, err
}

// SetWebhookOn turns an address off, or on again; backfill sends again what
// did not get through since it started failing or was turned off (§6.8),
// within WebhookResendDays.
func (a *App) SetWebhookOn(ctx context.Context, by WebhookActor, id int64, on, backfill bool, password string) (*WebhookEndpoint, error) {
	mid, all, err := a.webhookScope(ctx, by, password)
	if err != nil {
		return nil, err
	}
	w, err := a.managedWebhook(ctx, by, mid, all, id)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if !on {
			if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET status='disabled', disabled_at=now(), disabled_reason='', updated_at=now()
				WHERE id=$1 AND status='active'`, id); err != nil {
				return err
			}
			// what waits is not sent while it is off
			if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='failed', last_error='turned off', done_at=now()
				WHERE endpoint_id=$1 AND status='pending'`, id); err != nil {
				return err
			}
			return a.webhookAudit(ctx, tx, by, "webhook.disabled", map[string]any{"webhook_id": id})
		}
		if w.Status == "active" {
			return nil
		}
		if backfill {
			from := w.DisabledAt
			if w.FailingFrom != nil && (from == nil || w.FailingFrom.Before(*from)) {
				from = w.FailingFrom
			}
			if from != nil {
				// what failed since then: the event that began the failing
				// is older than failing_since, its last try is not
				if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries d SET status='pending', next_at=now(), done_at=NULL, locked_until=NULL
					FROM open_events e WHERE e.id = d.event_id AND d.endpoint_id=$1 AND d.status='failed'
						AND (e.created_at >= $2 OR d.last_at >= $2) AND e.created_at > now() - make_interval(days => $3)`, id, *from, WebhookResendDays); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO webhook_deliveries (endpoint_id, event_id)
					SELECT w.id, e.id FROM webhook_endpoints w JOIN open_events e ON e.merchant_id = w.merchant_id
					WHERE w.id=$1 AND e.fanned_at IS NOT NULL AND e.created_at >= $2 AND e.created_at > now() - make_interval(days => $3)
						AND e.type = ANY(w.types) AND (w.all_branches OR e.branch_id = ANY(w.branch_ids)) AND `+webhookReachesSQL("e.branch_id")+`
					ON CONFLICT DO NOTHING`, id, *from, WebhookResendDays); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET status='active', disabled_at=NULL, disabled_reason='', failing_since=NULL,
			updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return a.webhookAudit(ctx, tx, by, "webhook.enabled", map[string]any{"webhook_id": id, "backfill": backfill})
	})
	if err != nil {
		return nil, err
	}
	out, err := a.WebhookByID(ctx, id)
	if err == nil {
		out.CanEdit = true
	}
	return out, err
}

// DeleteWebhook removes an address; what waits for it is not sent.
func (a *App) DeleteWebhook(ctx context.Context, by WebhookActor, id int64, password string) error {
	mid, all, err := a.webhookScope(ctx, by, password)
	if err != nil {
		return err
	}
	if _, err := a.managedWebhook(ctx, by, mid, all, id); err != nil {
		// one that reaches no store now is any owner's to take away
		w, e := a.WebhookByID(ctx, id)
		if by.Key != nil || e != nil || w.MerchantID != mid || !strandedWebhook(by.User, w) {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET deleted_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='failed', last_error='removed', done_at=now()
			WHERE endpoint_id=$1 AND status='pending'`, id); err != nil {
			return err
		}
		return a.webhookAudit(ctx, tx, by, "webhook.deleted", map[string]any{"webhook_id": id})
	})
}

// WebhookFor is an address the actor may look at (no password: reading).
func (a *App) WebhookFor(ctx context.Context, by WebhookActor, id int64) (*WebhookEndpoint, error) {
	var mid int64
	if by.Key != nil {
		mid = by.Key.MerchantID
	} else {
		if by.User.RoleIn(by.BranchID) != "owner" {
			return nil, Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
		}
		var err error
		if mid, err = branchMerchant(ctx, a.DB, by.BranchID); err != nil {
			return nil, err
		}
	}
	all, err := openStoreIDs(ctx, a.DB, mid)
	if err != nil {
		return nil, err
	}
	w, err := a.managedWebhook(ctx, by, mid, all, id)
	if err == nil {
		w.CanEdit = true
	}
	return w, err
}

// KeyWebhooks are the addresses a key made.
func (a *App) KeyWebhooks(ctx context.Context, k *OpenKey) ([]*WebhookEndpoint, error) {
	l, err := scanWebhooks(a.DB.Query(ctx, `SELECT `+webhookCols+webhookFrom+` WHERE w.key_id=$1 AND w.deleted_at IS NULL ORDER BY w.id`, k.ID))
	for _, w := range l {
		w.CanEdit = true
	}
	return l, err
}

// ---- deliveries ----

// WebhookDelivery is an event to an address, as the records show it.
type WebhookDelivery struct {
	ID       int64  `json:"id"`
	EventID  int64  `json:"event_id"`
	Type     string `json:"type"`
	BranchID int64  `json:"branch_id"`
	Object   string `json:"object"`
	ObjectID int64  `json:"object_id"`
	// ObjectNo: an order's number (订单编号), how the stable API names it
	ObjectNo  string     `json:"object_no,omitempty"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	NextAt    *time.Time `json:"next_at"`
	LastCode  int        `json:"last_code"`
	LastError string     `json:"last_error"`
	LastMs    int        `json:"last_ms"`
	LastAt    *time.Time `json:"last_at"`
	DoneAt    *time.Time `json:"done_at"`
	CreatedAt time.Time  `json:"created_at"`
	// Resend: within WebhookResendDays and not waiting
	Resend bool `json:"can_resend"`
}

// WebhookDeliveries lists an address's deliveries, newest first, 50 a page;
// status: "", ok, failed (given up or tried again), pending.
func (a *App) WebhookDeliveries(ctx context.Context, w *WebhookEndpoint, status string, page int) ([]WebhookDelivery, bool, error) {
	if page < 1 {
		page = 1
	}
	where := ""
	switch status {
	case "ok":
		where = ` AND d.status = 'ok'`
	case "pending":
		where = ` AND d.status = 'pending'`
	case "failed":
		where = ` AND d.status <> 'ok' AND d.attempts > 0`
	case "":
	default:
		return nil, false, ErrValidation("status is ok, failed or pending")
	}
	rows, err := a.DB.Query(ctx, `SELECT d.id, e.id, e.type, e.branch_id, e.object_kind, e.object_id,
			COALESCE((SELECT o.order_no FROM orders o WHERE e.object_kind = 'order' AND o.id = e.object_id), ''), d.status, d.attempts,
			CASE WHEN d.status = 'pending' THEN d.next_at END, d.last_code, d.last_error, d.last_ms, d.last_at, d.done_at, d.created_at,
			d.status <> 'pending' AND e.created_at > now() - make_interval(days => $3)
		FROM webhook_deliveries d JOIN open_events e ON e.id = d.event_id
		WHERE d.endpoint_id=$1`+where+` ORDER BY d.id DESC LIMIT 51 OFFSET $2`, w.ID, (page-1)*50, WebhookResendDays)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []WebhookDelivery{}
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.EventID, &d.Type, &d.BranchID, &d.Object, &d.ObjectID, &d.ObjectNo, &d.Status, &d.Attempts, &d.NextAt,
			&d.LastCode, &d.LastError, &d.LastMs, &d.LastAt, &d.DoneAt, &d.CreatedAt, &d.Resend); err != nil {
			return nil, false, err
		}
		out = append(out, d)
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	return out, more, rows.Err()
}

// WebhookAttempt is one try of a delivery.
type WebhookAttempt struct {
	N     int       `json:"n"`
	OK    bool      `json:"ok"`
	Code  int       `json:"code"`
	Error string    `json:"error"`
	Ms    int       `json:"ms"`
	At    time.Time `json:"at"`
}

// WebhookDeliveryDetail is a delivery of the address with its event and
// every try.
func (a *App) WebhookDeliveryDetail(ctx context.Context, w *WebhookEndpoint, id int64) (*WebhookDelivery, OpenEvent, []WebhookAttempt, error) {
	var d WebhookDelivery
	var e OpenEvent
	err := a.DB.QueryRow(ctx, `SELECT d.id, e.id, e.type, e.branch_id, e.object_kind, e.object_id,
			COALESCE((SELECT o.order_no FROM orders o WHERE e.object_kind = 'order' AND o.id = e.object_id), ''), d.status, d.attempts,
			CASE WHEN d.status = 'pending' THEN d.next_at END, d.last_code, d.last_error, d.last_ms, d.last_at, d.done_at, d.created_at,
			d.status <> 'pending' AND e.created_at > now() - make_interval(days => $3),
			e.merchant_id, e.previous, e.created_at
		FROM webhook_deliveries d JOIN open_events e ON e.id = d.event_id WHERE d.id=$1 AND d.endpoint_id=$2`, id, w.ID, WebhookResendDays).
		Scan(&d.ID, &d.EventID, &d.Type, &d.BranchID, &d.Object, &d.ObjectID, &d.ObjectNo, &d.Status, &d.Attempts, &d.NextAt, &d.LastCode, &d.LastError,
			&d.LastMs, &d.LastAt, &d.DoneAt, &d.CreatedAt, &d.Resend, &e.MerchantID, &e.Previous, &e.CreatedAt)
	if isNoRows(err) {
		return nil, e, nil, ErrNotFound
	} else if err != nil {
		return nil, e, nil, err
	}
	e.ID, e.BranchID, e.Type, e.ObjectKind, e.ObjectID = d.EventID, d.BranchID, d.Type, d.Object, d.ObjectID
	rows, err := a.DB.Query(ctx, `SELECT n, ok, code, error, ms, at FROM webhook_attempts WHERE delivery_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, e, nil, err
	}
	defer rows.Close()
	tries := []WebhookAttempt{}
	for rows.Next() {
		var x WebhookAttempt
		if err := rows.Scan(&x.N, &x.OK, &x.Code, &x.Error, &x.Ms, &x.At); err != nil {
			return nil, e, nil, err
		}
		tries = append(tries, x)
	}
	return &d, e, tries, rows.Err()
}

// ResendDelivery sends an event to the address again (within
// WebhookResendDays), whatever came of it before.
func (a *App) ResendDelivery(ctx context.Context, w *WebhookEndpoint, deliveryID int64) error {
	if w.Status != "active" {
		return ErrInvalidState("the address is turned off")
	}
	tag, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries d SET status='pending', next_at=now(), done_at=NULL, locked_until=NULL
		FROM open_events e WHERE e.id = d.event_id AND d.id=$1 AND d.endpoint_id=$2 AND d.status <> 'pending'
			AND e.created_at > now() - make_interval(days => $3)`, deliveryID, w.ID, WebhookResendDays)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return Err(http.StatusConflict, "NOT_RESENDABLE", fmt.Sprintf("only what is not waiting, from the last %d days, is sent again", WebhookResendDays))
	}
	return nil
}

// ---- the sender's side ----

// webhookReachesSQL: an address w gets an event at the store branch (a
// column) while whoever set it still reaches the store: for every store,
// the owner who set it owns the store; an address a key made, the key works
// (not revoked, paused or expired) and reaches the store now (review a8647ba
// A-7, D-2). None gets one of a store whose 商家 API is off (GJ32).
func webhookReachesSQL(branch string) string {
	return `(` + openAPIOnSQL(branch) + ` AND CASE WHEN w.key_id IS NULL THEN (NOT w.all_branches OR open_owner_of(w.scope_by, ` + branch + `))
		ELSE open_key_reaches(w.key_id, ` + branch + `) END)`
}

// FanOutEvents hands the events not yet handed to the addresses that want
// them: their merchant's, on, of their types and stores. Returns how many
// events it looked at. One API server at a time hands out (the others skip
// the turn), numbering the events it hands out (seq) after every number
// before was committed: GET /open/v1/events reads in that order, so an
// event whose transaction committed late comes after those read already,
// never behind a cursor (review a8647ba D-6).
func (a *App) FanOutEvents(ctx context.Context) (int, error) {
	var n int
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('open_events_fan_out'))`).Scan(&mine); err != nil {
			return err
		}
		if !mine {
			return nil
		}
		return tx.QueryRow(ctx, `WITH ev AS (
				SELECT id, merchant_id, branch_id, type FROM open_events WHERE fanned_at IS NULL ORDER BY id LIMIT 2000 FOR UPDATE SKIP LOCKED),
			ins AS (
				INSERT INTO webhook_deliveries (endpoint_id, event_id)
				SELECT w.id, ev.id FROM ev JOIN webhook_endpoints w ON w.merchant_id = ev.merchant_id
				WHERE w.deleted_at IS NULL AND w.status = 'active' AND ev.type = ANY(w.types) AND (w.all_branches OR ev.branch_id = ANY(w.branch_ids))
					AND `+webhookReachesSQL("ev.branch_id")+`
				ON CONFLICT DO NOTHING),
			top AS (SELECT COALESCE(max(seq), 0) AS s FROM open_events WHERE seq IS NOT NULL),
			num AS (SELECT ev.id, top.s + row_number() OVER (ORDER BY ev.id) AS seq FROM ev, top),
			up AS (UPDATE open_events o SET fanned_at = now(), seq = num.seq FROM num WHERE o.id = num.id RETURNING 1)
			SELECT count(*) FROM up`).Scan(&n)
	})
	return n, err
}

// OpenEvent is a change at a store, as written by the database.
type OpenEvent struct {
	ID         int64
	MerchantID int64
	BranchID   int64
	Type       string
	ObjectKind string
	ObjectID   int64
	Previous   map[string]any
	CreatedAt  time.Time
}

// DueDelivery is a delivery taken to be sent now.
type DueDelivery struct {
	ID         int64
	EndpointID int64
	Attempts   int
	Event      OpenEvent
}

// ClaimDeliveries takes up to n deliveries due, at most per of an address
// (one flooded address does not hold back the others), for a minute:
// another API server does not take them meanwhile. A row another server
// took or finished while this one was looking is checked again on its own
// conditions when locked, not only on what this one saw (review a8647ba
// D-5).
func (a *App) ClaimDeliveries(ctx context.Context, n, per int) ([]DueDelivery, error) {
	rows, err := a.DB.Query(ctx, `WITH cand AS (
			SELECT id, row_number() OVER (PARTITION BY endpoint_id ORDER BY next_at, id) AS rn FROM webhook_deliveries
			WHERE status = 'pending' AND next_at <= now() AND (locked_until IS NULL OR locked_until < now())),
		due AS (
			SELECT d.id FROM webhook_deliveries d JOIN cand ON cand.id = d.id WHERE cand.rn <= $2
				AND d.status = 'pending' AND d.next_at <= now() AND (d.locked_until IS NULL OR d.locked_until < now())
			ORDER BY d.next_at, d.id LIMIT $1 FOR UPDATE OF d SKIP LOCKED),
		took AS (UPDATE webhook_deliveries d SET locked_until = now() + interval '1 minute' FROM due WHERE d.id = due.id
			RETURNING d.id, d.endpoint_id, d.event_id, d.attempts)
		SELECT t.id, t.endpoint_id, t.attempts, e.id, e.merchant_id, e.branch_id, e.type, e.object_kind, e.object_id, e.previous, e.created_at
		FROM took t JOIN open_events e ON e.id = t.event_id ORDER BY t.id`, n, per)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DueDelivery{}
	for rows.Next() {
		var d DueDelivery
		if err := rows.Scan(&d.ID, &d.EndpointID, &d.Attempts, &d.Event.ID, &d.Event.MerchantID, &d.Event.BranchID, &d.Event.Type,
			&d.Event.ObjectKind, &d.Event.ObjectID, &d.Event.Previous, &d.Event.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeliveryResult is what one try came to.
type DeliveryResult struct {
	OK    bool
	Code  int
	Error string
	Ms    int
}

// DeliveryDone writes a try: done, tried again later, or given up after
// WebhookTryDays. An address that got nothing through for WebhookTryDays
// is turned off and its owner told (§6.8). Returns whether it was.
func (a *App) DeliveryDone(ctx context.Context, d DueDelivery, r DeliveryResult) (bool, error) {
	// by characters: half of one would not go into the database, and the
	// try would never be written (review a8647ba D-3)
	r.Error = truncateRunes(r.Error, 300)
	now := time.Now()
	off := false
	var branch int64
	var url string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO webhook_attempts (delivery_id, n, ok, code, error, ms) VALUES ($1,$2,$3,$4,$5,$6)`,
			d.ID, d.Attempts+1, r.OK, r.Code, r.Error, r.Ms); err != nil {
			return err
		}
		if r.OK {
			if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='ok', attempts=attempts+1, last_code=$2, last_error='', last_ms=$3,
				last_at=now(), done_at=now(), locked_until=NULL WHERE id=$1`, d.ID, r.Code, r.Ms); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET last_ok_at=now(), failing_since=NULL WHERE id=$1`, d.EndpointID)
			return err
		}
		n := d.Attempts + 1
		next := now.Add(WebhookWait(n))
		status := "pending"
		if next.After(d.Event.CreatedAt.Add(WebhookTryDays * 24 * time.Hour)) {
			status = "failed"
		}
		if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status=$2, attempts=$3, next_at=$4, last_code=$5, last_error=$6, last_ms=$7,
			last_at=now(), done_at=CASE WHEN $2 = 'failed' THEN now() END, locked_until=NULL WHERE id=$1`,
			d.ID, status, n, next, r.Code, r.Error, r.Ms); err != nil {
			return err
		}
		var since time.Time
		if err := tx.QueryRow(ctx, `UPDATE webhook_endpoints SET last_fail_at=now(), failing_since=COALESCE(failing_since, now())
			WHERE id=$1 RETURNING failing_since, url, COALESCE(branch_ids[1], 0)`, d.EndpointID).Scan(&since, &url, &branch); err != nil {
			return err
		}
		if now.Sub(since) < WebhookTryDays*24*time.Hour {
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET status='disabled', disabled_at=now(),
			disabled_reason='nothing got through for 3 days', updated_at=now() WHERE id=$1 AND status='active'`, d.EndpointID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		off = true
		if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='failed', last_error='the address was turned off', done_at=now()
			WHERE endpoint_id=$1 AND status='pending'`, d.EndpointID); err != nil {
			return err
		}
		if branch == 0 {
			if err := tx.QueryRow(ctx, `SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id LIMIT 1`,
				d.Event.MerchantID).Scan(&branch); err != nil {
				return err
			}
		}
		return audit(ctx, tx, branch, 0, Actor{Type: "system"}, "webhook.auto_disabled", map[string]any{"webhook_id": d.EndpointID, "url": url})
	})
	if err != nil || !off {
		return off, err
	}
	// the owner hears it in the platform's messages to the store
	_ = a.sendPlatformNote(ctx, branch, fmt.Sprintf("开放接口：Webhook 地址 %s 连续 %d 天一次都没收成功，已经自动停用。请到“设置 › 开放接口 › Webhook”看看出错原因，改好后点“重新启用”，可以选把停用期间的事件补发。",
		url, WebhookTryDays))
	return true, nil
}

// OpenEventsSince are a merchant's events after since (an event number),
// of these stores (nil: all) and types (nil: all), in the order they were
// published (handed out, FanOutEvents), at most limit, from the last
// OpenEventDays. An event is read once published: one still being written,
// whatever its number, comes after those read already (review a8647ba
// D-6). since is the last event read; one no longer kept counts as the
// last one published before it.
func (a *App) OpenEventsSince(ctx context.Context, merchantID int64, stores []int64, types, exports []string, since int64, limit int) ([]OpenEvent, error) {
	// $2::bigint: "$2 = 0" alone made the cursor an int4, and a cursor past
	// 2^31 an INTERNAL (review 21f1e0c B34+B35-8)
	rows, err := a.DB.Query(ctx, `WITH cur AS (SELECT CASE WHEN $2::bigint = 0 THEN 0 ELSE COALESCE(
			(SELECT seq FROM open_events WHERE id = $2::bigint AND seq IS NOT NULL),
			(SELECT seq FROM open_events WHERE id < $2::bigint AND seq IS NOT NULL ORDER BY id DESC LIMIT 1), 0) END AS s)
		SELECT e.id, e.merchant_id, e.branch_id, e.type, e.object_kind, e.object_id, e.previous, e.created_at FROM open_events e, cur
		WHERE e.merchant_id=$1 AND e.seq > cur.s AND ($3::bigint[] IS NULL OR e.branch_id = ANY($3)) AND ($4::text[] IS NULL OR e.type = ANY($4))
			AND e.created_at > now() - make_interval(days => $5)
			AND (e.object_kind <> 'export' OR COALESCE((SELECT x.kind = ANY($7) FROM open_exports x WHERE x.id = e.object_id), true))
		ORDER BY e.seq LIMIT $6`, merchantID, since, stores, types, OpenEventDays, limit, exports)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpenEvent{}
	for rows.Next() {
		var e OpenEvent
		if err := rows.Scan(&e.ID, &e.MerchantID, &e.BranchID, &e.Type, &e.ObjectKind, &e.ObjectID, &e.Previous, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// OpenObjectVersion is the object's version as an event carries it: the
// number of its latest event, which only goes up (§6.8).
func (a *App) OpenObjectVersion(ctx context.Context, kind string, id int64) (int64, error) {
	var v int64
	err := a.DB.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM open_events WHERE object_kind=$1 AND object_id=$2`, kind, id).Scan(&v)
	return v, err
}

// DeliveryNotMade writes a try that never reached the address because its
// secret never opens (another DATA_KEY, bytes changed). It counts as a
// failed try (waits longer each time, given up after WebhookTryDays), so
// that it does not come back every second and hold back the address's
// other deliveries (review a8647ba D-4). What failed on our own side for
// now is DeliveryHeld's.
func (a *App) DeliveryNotMade(ctx context.Context, d DueDelivery, why string) error {
	_, err := a.DeliveryDone(ctx, d, DeliveryResult{Error: why})
	return err
}

// WebhookHoldWait is how long a delivery waits that our own side could not
// send for now.
const WebhookHoldWait = time.Minute

// DeliveryHeld puts off a delivery our own side could not send for now:
// the database did not answer while the address, its key or the event was
// read. It comes back after WebhookHoldWait (not every second, ahead of
// the address's other deliveries) and is given up, as any, WebhookTryDays
// after its event. It is not a try: nothing goes into the address's record
// of tries, the wait does not grow, and the address's days of failing do
// not start, so a database that blinked or a server that stopped does not
// turn a working address off (review 21f1e0c B34+B35-3; it was written as
// a failed try).
func (a *App) DeliveryHeld(ctx context.Context, d DueDelivery, why string) error {
	next := time.Now().Add(WebhookHoldWait)
	status := "pending"
	if next.After(d.Event.CreatedAt.Add(WebhookTryDays * 24 * time.Hour)) {
		status = "failed"
	}
	_, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries SET status=$2, next_at=$3, last_error=$4,
		done_at=CASE WHEN $2 = 'failed' THEN now() END, locked_until=NULL WHERE id=$1 AND status='pending'`,
		d.ID, status, next, truncateRunes(why, 300))
	return err
}

// ReleaseDeliveries hands back deliveries taken but not sent now (the
// address had enough at once): they go with the next turn.
func (a *App) ReleaseDeliveries(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries SET locked_until=NULL WHERE id = ANY($1) AND status='pending'`, ids)
	return err
}

// DropDelivery gives up a delivery whose address went away meanwhile.
func (a *App) DropDelivery(ctx context.Context, id int64, why string) error {
	_, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries SET status='failed', last_error=$2, done_at=now(), locked_until=NULL
		WHERE id=$1 AND status='pending'`, id, why)
	return err
}

// OpenBrief is a small object for the events that have no read of their
// own in the stable API: a review, a stock document, a stock item (no
// quantities or costs: who may see those depends on the person). nil when
// it is gone. A review its writer deleted is its id, its order and when it
// was deleted.
func (a *App) OpenBrief(ctx context.Context, kind string, id, branchID int64) (map[string]any, string, error) {
	var tz string
	if err := a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, branchID).Scan(&tz); err != nil {
		return nil, "", err
	}
	var out map[string]any
	var err error
	switch kind {
	case "review":
		var orderNo string
		var brand *int64
		var rating, taste, pack int
		var delivery, speed, service *int
		var comment, name string
		var at time.Time
		// the order by its number, as the stable API names orders
		// (docs/ORDER_NO_DESIGN.md §5.2)
		err = a.DB.QueryRow(ctx, `SELECT COALESCE(o.order_no, ''), r.brand_id, r.rating, r.taste, r.packaging, r.delivery, r.speed,
				r.service, r.comment, r.display_name, r.created_at
			FROM reviews r LEFT JOIN orders o ON o.id = r.order_id WHERE r.id=$1 AND r.branch_id=$2`, id, branchID).Scan(&orderNo, &brand, &rating, &taste, &pack, &delivery, &speed, &service,
			&comment, &name, &at)
		out = map[string]any{"id": id, "order_id": orderNo, "brand_id": brand, "rating": rating, "taste": taste, "packaging": pack,
			"delivery": delivery, "speed": speed, "service": service, "comment": comment, "display_name": name, "created_at": at}
		if isNoRows(err) {
			// its writer deleted it (review.deleted): which one and when,
			// nothing of what it said (docs/STORE_REVIEW_DESIGN.md PJ10)
			var gone time.Time
			err = a.DB.QueryRow(ctx, `SELECT COALESCE(o.order_no, ''), x.brand_id, x.removed_at
				FROM review_removals x LEFT JOIN orders o ON o.id = x.order_id WHERE x.review_id=$1 AND x.branch_id=$2`, id, branchID).Scan(&orderNo, &brand, &gone)
			out = map[string]any{"id": id, "order_id": orderNo, "brand_id": brand, "deleted_at": gone}
		}
	case "stock_doc":
		var kindOf, status, name, note string
		var seq int
		var at time.Time
		var posted *time.Time
		var lines int
		err = a.DB.QueryRow(ctx, `SELECT d.kind, d.seq, d.status, d.name, d.note, d.created_at, d.posted_at,
				(SELECT count(*) FROM stock_doc_lines l WHERE l.doc_id = d.id)
			FROM stock_docs d WHERE d.id=$1 AND d.branch_id=$2`, id, branchID).Scan(&kindOf, &seq, &status, &name, &note, &at, &posted, &lines)
		out = map[string]any{"id": id, "kind": kindOf, "seq": seq, "status": status, "name": name, "note": note, "lines": lines,
			"created_at": at, "posted_at": posted}
	case "stock_item":
		var code, class, name, unit string
		var archived bool
		err = a.DB.QueryRow(ctx, `SELECT s.code, s.class, s.name, s.unit, s.archived FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id
			WHERE s.id=$1 AND b.id=$2`, id, branchID).Scan(&code, &class, &name, &unit, &archived)
		out = map[string]any{"id": id, "code": code, "class": class, "name": name, "unit": unit, "archived": archived}
	case "merchant":
		// stopped for what it owes the platform, or working again
		// (merchant.fee_locked, merchant.fee_unlocked): as it is now
		var l *FeeLock
		if l, err = feeLockOf(ctx, a.DB, id); err == nil {
			out = map[string]any{"id": id, "fee_locked": l != nil}
			if l != nil {
				out["currency"], out["due"], out["limit"], out["why"], out["since"] = l.Currency, l.Due, l.Limit, l.Why, l.Since
			}
		}
	case "export":
		// an export as GET /open/v1/stores/{store}/exports/{export} shows
		// it: which report, the days, whether its file can be read
		var e *OpenExport
		if e, err = a.OpenExportByID(ctx, branchID, id); err == nil {
			out = OpenExportBrief(e)
		} else if err == ErrNotFound {
			return nil, tz, nil // its record is kept a month
		}
	default:
		return nil, tz, fmt.Errorf("no brief for %s", kind)
	}
	if isNoRows(err) {
		return nil, tz, nil
	}
	return out, tz, err
}

// ---- the platform's (开放平台 › Webhook, §9.2) ----

// AdminWebhookRow is an address as the platform lists it.
type AdminWebhookRow struct {
	*WebhookEndpoint
	Merchant string `json:"merchant"`
}

// AdminWebhookSummary is every address together: how many, how the last 24
// hours went.
type AdminWebhookSummary struct {
	Endpoints int `json:"endpoints"`
	Active    int `json:"active"`
	Failing   int `json:"failing"`
	Disabled  int `json:"disabled"`
	Sent24    int `json:"sent_24h"`
	Failed24  int `json:"failed_24h"`
	AvgMs24   int `json:"avg_ms_24h"`
	Waiting   int `json:"waiting"`
}

type AdminWebhookList struct {
	Items   []AdminWebhookRow   `json:"items"`
	Total   int                 `json:"total"`
	Summary AdminWebhookSummary `json:"summary"`
}

// AdminWebhookFilter: q is a merchant's name or an address; status is
// active, failing (on, not getting through) or disabled.
type AdminWebhookFilter struct {
	Q, Status  string
	MerchantID int64
	Page
}

// AdminWebhooks lists every merchant's addresses, those failing first.
func (a *App) AdminWebhooks(ctx context.Context, f AdminWebhookFilter) (*AdminWebhookList, error) {
	cond := ""
	switch f.Status {
	case "":
	case "active":
		cond = ` AND w.status = 'active' AND w.failing_since IS NULL`
	case "failing":
		cond = ` AND w.status = 'active' AND w.failing_since IS NOT NULL`
	case "disabled":
		cond = ` AND w.status = 'disabled'`
	default:
		return nil, OpenFieldError("status", "active, failing or disabled")
	}
	q := ""
	if s := strings.TrimSpace(f.Q); s != "" {
		q = like(s)
	}
	where := ` JOIN merchants m ON m.id = w.merchant_id WHERE w.deleted_at IS NULL AND ($1::bigint = 0 OR w.merchant_id = $1)
		AND ($2 = '' OR m.name ILIKE $2 OR w.url ILIKE $2)` + cond
	out := &AdminWebhookList{Items: []AdminWebhookRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM webhook_endpoints w`+where, f.MerchantID, q).Scan(&out.Total); err != nil {
		return nil, err
	}
	limit, offset := f.limitOffset()
	rows, err := a.DB.Query(ctx, `SELECT `+webhookCols+`, m.name`+webhookFrom+where+`
		ORDER BY (w.status = 'active' AND w.failing_since IS NOT NULL) DESC, w.status, w.id DESC LIMIT $3 OFFSET $4`,
		f.MerchantID, q, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		w := &WebhookEndpoint{}
		var last4, merchant string
		if err := rows.Scan(&w.ID, &w.MerchantID, &w.KeyID, &w.KeyName, &w.URL, &w.Note, &last4, &w.OldUntil, &w.Types,
			&w.AllBranches, &w.BranchIDs, &w.PII, &w.Status, &w.DisabledAt, &w.DisabledWhy, &w.FailingFrom, &w.LastOKAt, &w.LastFailAt,
			&w.CreatedBy, &w.CreatedAt, &w.UpdatedAt, &w.secret, &w.oldSecret, &w.Sent24, &w.Failed24, &w.Waiting, &w.AvgMs24, &w.Reach, &merchant); err != nil {
			return nil, err
		}
		w.Hint = "whsec_…" + last4
		if w.BranchIDs == nil {
			w.BranchIDs = []int64{}
		}
		if w.Reach == nil {
			w.Reach = []int64{}
		}
		out.Items = append(out.Items, AdminWebhookRow{WebhookEndpoint: w, Merchant: merchant})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s := &out.Summary
	err = a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status = 'active' AND failing_since IS NULL),
			count(*) FILTER (WHERE status = 'active' AND failing_since IS NOT NULL), count(*) FILTER (WHERE status = 'disabled'),
			(SELECT count(*) FROM webhook_deliveries d WHERE d.status = 'ok' AND d.done_at > now() - interval '24 hours'),
			(SELECT count(*) FROM webhook_deliveries d WHERE d.attempts > 0 AND d.status <> 'ok' AND d.last_at > now() - interval '24 hours'),
			(SELECT COALESCE(round(avg(d.last_ms)), 0)::int FROM webhook_deliveries d WHERE d.status = 'ok' AND d.done_at > now() - interval '24 hours'),
			(SELECT count(*) FROM webhook_deliveries d WHERE d.status = 'pending')
		FROM webhook_endpoints WHERE deleted_at IS NULL`).Scan(&s.Endpoints, &s.Active, &s.Failing, &s.Disabled, &s.Sent24, &s.Failed24,
		&s.AvgMs24, &s.Waiting)
	return out, err
}

// AdminResendDelivery sends an event again for the merchant (§9.2), kept
// in the platform's log.
func (a *App) AdminResendDelivery(ctx context.Context, actor AdminActor, w *WebhookEndpoint, deliveryID int64) error {
	if err := a.ResendDelivery(ctx, w, deliveryID); err != nil {
		return err
	}
	return adminAudit(ctx, a.DB, actor, "webhook.resend", "webhook_delivery", deliveryID,
		map[string]any{"webhook_id": w.ID, "merchant_id": w.MerchantID})
}
