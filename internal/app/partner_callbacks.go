package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// 回调 (docs/OPEN_API_DESIGN.md §7.3): what we tell a delivery platform of
// the stores it pushes for. The database writes them (migration 00281: the
// orders it pushed accepted, rejected, ready, cancelled by the store; items
// sold out and back; a store paused, its hours; a catalog changed), the same
// sender as the merchants' webhooks posts them, signed the same way
// (Standard Webhooks) with the partner's own secret. Tried more urgently
// than a webhook: an order's news means nothing after a day.

// PartnerCallbackTypes are what a partner hears.
var PartnerCallbackTypes = []string{"order.accepted", "order.rejected", "order.ready", "order.cancelled_by_store",
	"catalog.changed", "item.sold_out", "item.back_in_stock", "store.status_changed",
	// of an order the store delivers itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.3)
	"delivery.assigned", "delivery.unassigned", "delivery.picked_up", "delivery.delivered", "delivery.failed"}

const (
	// PartnerCallbackHours is how long a callback is tried.
	PartnerCallbackHours = 24
	// CatalogQuiet is how long a catalog stays unchanged before the partner
	// hears catalog.changed: a merchant editing goods one by one is told once.
	CatalogQuiet = 30 * time.Second
)

// partnerCallbackWaits are the waits after the 1st, 2nd… failed try; then
// each hour.
var partnerCallbackWaits = []time.Duration{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// PartnerCallbackWait is the wait after n failed tries.
func PartnerCallbackWait(n int) time.Duration {
	if n >= 1 && n <= len(partnerCallbackWaits) {
		return partnerCallbackWaits[n-1]
	}
	return time.Hour
}

func callbackWhat(id int64, old bool) string {
	if old {
		return fmt.Sprintf("open_partners.old_callback_secret:%d", id)
	}
	return fmt.Sprintf("open_partners.callback_secret:%d", id)
}

// PartnerCallbackSecrets sign what goes to a partner: its secret, and the
// one before while it still signs. None: the partner has no secret yet.
func (a *App) PartnerCallbackSecrets(ctx context.Context, partnerID int64) ([]string, error) {
	var cur, old []byte
	var until *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT callback_secret, old_callback_secret, old_callback_until FROM open_partners WHERE id=$1`,
		partnerID).Scan(&cur, &old, &until); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if len(cur) == 0 {
		return nil, nil
	}
	s, err := a.openString(ctx, callbackWhat(partnerID, false), cur)
	if err != nil {
		return nil, err
	}
	out := []string{s}
	if until != nil && until.After(time.Now()) && len(old) > 0 {
		if o, err := a.openString(ctx, callbackWhat(partnerID, true), old); err == nil {
			out = append(out, o)
		}
	}
	return out, nil
}

// AdminRenewCallbackSecret makes a new callback secret, returned this once;
// the one before signs too for 24 hours.
func (a *App) AdminRenewCallbackSecret(ctx context.Context, actor AdminActor, id int64) (*OpenPartner, error) {
	cb := newWebhookSecret()
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var cur []byte
		if err := tx.QueryRow(ctx, `SELECT callback_secret FROM open_partners WHERE id=$1 AND status <> 'disabled' FOR UPDATE`, id).
			Scan(&cur); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		var old []byte
		if len(cur) > 0 {
			plain, err := a.openString(ctx, callbackWhat(id, false), cur)
			if err != nil {
				return err
			}
			if old, err = a.sealString(ctx, "settings", callbackWhat(id, true), plain); err != nil {
				return err
			}
		}
		sealed, err := a.sealString(ctx, "settings", callbackWhat(id, false), cb)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE open_partners SET old_callback_secret=$2,
			old_callback_until=CASE WHEN $2::bytea IS NULL THEN NULL ELSE now() + make_interval(secs => $5) END,
			callback_secret=$3, callback_last4=$4, updated_at=now() WHERE id=$1`,
			id, old, sealed, cb[len(cb)-4:], PartnerSecretGrace.Seconds()); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "open_partner.callback_secret_renewed", "open_partner", id, nil)
	})
	if err != nil {
		return nil, err
	}
	p, err := a.partnerByID(ctx, a.DB, id)
	if p != nil {
		p.CallbackSecret = cb
	}
	return p, err
}

// PartnerCatalogDue writes catalog.changed for each connected shop whose
// catalog changed and then stayed the same for CatalogQuiet, unless one is
// still waiting to go. Returns how many shops were looked at. A change is
// counted (catalog_seq), not compared by time: a transaction's time is its
// start, which may be before the partner was last told while the change was
// still to commit (review a8647ba F-2).
func (a *App) PartnerCatalogDue(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `WITH due AS (
			SELECT bp.brand_id, bp.platform_id, bp.catalog_seq FROM branch_platforms bp
			WHERE bp.partner_id IS NOT NULL AND bp.catalog_seq > bp.catalog_told_seq
				AND bp.catalog_changed_at <= now() - make_interval(secs => $1)
			ORDER BY bp.catalog_changed_at LIMIT 500 FOR UPDATE OF bp SKIP LOCKED),
		up AS (
			UPDATE branch_platforms bp SET catalog_told_at = now(), catalog_told_seq = due.catalog_seq FROM due
			WHERE bp.brand_id = due.brand_id AND bp.platform_id = due.platform_id
			RETURNING bp.partner_id, bp.branch_id, bp.platform_id, bp.shop_ref),
		ins AS (
			INSERT INTO partner_callbacks (partner_id, branch_id, platform_id, shop_ref, type, object_id)
			SELECT up.partner_id, up.branch_id, up.platform_id, up.shop_ref, 'catalog.changed', up.branch_id
			FROM up JOIN open_partners p ON p.id = up.partner_id
			WHERE p.status = 'active' AND p.callback_url <> '' AND p.callback_secret IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM partner_callbacks c WHERE c.partner_id = up.partner_id AND c.platform_id = up.platform_id
					AND c.shop_ref = up.shop_ref AND c.type = 'catalog.changed' AND c.status = 'pending')
			RETURNING 1)
		SELECT count(*) FROM up`, CatalogQuiet.Seconds()).Scan(&n)
	return n, err
}

// DueCallback is a callback taken to be sent now.
type DueCallback struct {
	ID         int64
	PartnerID  int64
	BranchID   int64
	PlatformID int64
	ShopRef    string
	Type       string
	ObjectID   *int64
	Data       map[string]any
	Attempts   int
	CreatedAt  time.Time
}

// ClaimPartnerCallbacks takes up to n callbacks due, at most per of a
// partner, for a minute (another API server leaves them meanwhile: a row
// is checked again on its own conditions when locked, review a8647ba D-5).
func (a *App) ClaimPartnerCallbacks(ctx context.Context, n, per int) ([]DueCallback, error) {
	rows, err := a.DB.Query(ctx, `WITH cand AS (
			SELECT id, row_number() OVER (PARTITION BY partner_id ORDER BY next_at, id) AS rn FROM partner_callbacks
			WHERE status = 'pending' AND next_at <= now() AND (locked_until IS NULL OR locked_until < now())),
		due AS (
			SELECT c.id FROM partner_callbacks c JOIN cand ON cand.id = c.id WHERE cand.rn <= $2
				AND c.status = 'pending' AND c.next_at <= now() AND (c.locked_until IS NULL OR c.locked_until < now())
			ORDER BY c.next_at, c.id LIMIT $1 FOR UPDATE OF c SKIP LOCKED)
		UPDATE partner_callbacks c SET locked_until = now() + interval '1 minute' FROM due WHERE c.id = due.id
		RETURNING c.id, c.partner_id, c.branch_id, c.platform_id, c.shop_ref, c.type, c.object_id, c.data, c.attempts, c.created_at`, n, per)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DueCallback{}
	for rows.Next() {
		var d DueCallback
		if err := rows.Scan(&d.ID, &d.PartnerID, &d.BranchID, &d.PlatformID, &d.ShopRef, &d.Type, &d.ObjectID, &d.Data, &d.Attempts,
			&d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// PartnerCallbackDone writes a try: done, tried again later, or given up
// after PartnerCallbackHours.
func (a *App) PartnerCallbackDone(ctx context.Context, d DueCallback, r DeliveryResult) error {
	if len(r.Error) > 300 {
		r.Error = truncateRunes(r.Error, 300)
	}
	if r.OK {
		_, err := a.DB.Exec(ctx, `UPDATE partner_callbacks SET status='ok', attempts=attempts+1, last_code=$2, last_error='', last_ms=$3,
			last_at=now(), done_at=now(), locked_until=NULL WHERE id=$1`, d.ID, r.Code, r.Ms)
		return err
	}
	n := d.Attempts + 1
	next := time.Now().Add(PartnerCallbackWait(n))
	status := "pending"
	if next.After(d.CreatedAt.Add(PartnerCallbackHours * time.Hour)) {
		status = "failed"
	}
	_, err := a.DB.Exec(ctx, `UPDATE partner_callbacks SET status=$2, attempts=$3, next_at=$4, last_code=$5, last_error=$6, last_ms=$7,
		last_at=now(), done_at=CASE WHEN $2 = 'failed' THEN now() END, locked_until=NULL WHERE id=$1`,
		d.ID, status, n, next, r.Code, r.Error, r.Ms)
	return err
}

// PartnerCallbackNotMade writes a try that never reached the partner
// because its secret never opens: a failed try, not one taken again every
// second (review a8647ba D-4). What failed on our own side for now is
// PartnerCallbackHeld's.
func (a *App) PartnerCallbackNotMade(ctx context.Context, d DueCallback, why string) error {
	return a.PartnerCallbackDone(ctx, d, DeliveryResult{Error: why})
}

// PartnerCallbackHeld puts off a callback our own side could not send for
// now (the database did not answer): it comes back after WebhookHoldWait,
// is not a try, and is given up PartnerCallbackHours after it was made
// (review 21f1e0c B34+B35-3, as DeliveryHeld).
func (a *App) PartnerCallbackHeld(ctx context.Context, d DueCallback, why string) error {
	next := time.Now().Add(WebhookHoldWait)
	status := "pending"
	if next.After(d.CreatedAt.Add(PartnerCallbackHours * time.Hour)) {
		status = "failed"
	}
	_, err := a.DB.Exec(ctx, `UPDATE partner_callbacks SET status=$2, next_at=$3, last_error=$4,
		done_at=CASE WHEN $2 = 'failed' THEN now() END, locked_until=NULL WHERE id=$1 AND status='pending'`,
		d.ID, status, next, truncateRunes(why, 300))
	return err
}

// ReleasePartnerCallbacks hands back callbacks taken and not sent this turn.
func (a *App) ReleasePartnerCallbacks(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := a.DB.Exec(ctx, `UPDATE partner_callbacks SET locked_until=NULL WHERE id = ANY($1)`, ids)
	return err
}

// DropPartnerCallback gives a callback up: there is no one to send it to.
func (a *App) DropPartnerCallback(ctx context.Context, id int64, why string) error {
	_, err := a.DB.Exec(ctx, `UPDATE partner_callbacks SET status='failed', last_error=$2, done_at=now(), locked_until=NULL WHERE id=$1`,
		id, why)
	return err
}

// PartnerCallbackMessage is a callback as it is posted:
//
//	{"id": "cb_12", "type": "order.ready", "created_at": "…", "api_version": "v1",
//	 "platform": "Grab", "shop_ref": "GF-4412", "data": {…}}
//
// An order's data is its number and state now; an item's its number, code,
// name and whether it is sold out now; a store's its state now (or
// "disconnected" when the store took the shop off); a catalog's where to
// read it.
func (a *App) PartnerCallbackMessage(ctx context.Context, p *OpenPartner, d DueCallback) ([]byte, error) {
	var platform string
	if err := a.DB.QueryRow(ctx, `SELECT name FROM delivery_platforms WHERE id=$1`, d.PlatformID).Scan(&platform); err != nil {
		return nil, err
	}
	data := map[string]any{}
	for k, v := range d.Data {
		data[k] = v
	}
	switch d.Type {
	case "order.accepted", "order.rejected", "order.ready", "order.cancelled_by_store":
		if d.ObjectID != nil {
			r, err := a.pushResult(ctx, a.DB, p, *d.ObjectID)
			if err != nil {
				return nil, err
			}
			data["order_id"] = r.OrderID
			data["platform_order_no"] = r.PlatformOrderNo
			data["status"] = r.Status
			if r.DaySeq != nil {
				data["day_seq"] = *r.DaySeq
			}
			if d.Type == "order.rejected" || d.Type == "order.cancelled_by_store" {
				var why string
				if err := a.DB.QueryRow(ctx, `SELECT COALESCE(close_reason, '') FROM orders WHERE id=$1`, *d.ObjectID).Scan(&why); err != nil {
					return nil, err
				}
				data["reason"] = why
			}
		}
	case "item.sold_out", "item.back_in_stock":
		if d.ObjectID != nil {
			var manual, byStock bool
			err := a.DB.QueryRow(ctx, `SELECT i.sold_out, EXISTS (SELECT 1 FROM stock_sold_out s WHERE s.branch_id = i.branch_id
				AND s.key = 'i' || i.id) FROM menu_items i WHERE i.id=$1`, *d.ObjectID).Scan(&manual, &byStock)
			if err != nil && !isNoRows(err) {
				return nil, err
			}
			data["sold_out"] = manual || byStock
		}
	case "catalog.changed":
		data["catalog"] = "/platform/v1/stores/" + d.ShopRef + "/catalog"
	case "store.status_changed":
		if _, ok := data["status"]; !ok {
			shop, err := partnerShopIn(ctx, a.DB, p, d.PlatformID, d.ShopRef)
			if err == ErrStoreNotBound {
				data["status"] = "disconnected"
			} else if err != nil {
				return nil, err
			} else if data["status"], err = a.shopStatus(ctx, shop); err != nil {
				return nil, err
			}
		}
	}
	return json.Marshal(map[string]any{"id": CallbackMessageID(d.ID), "type": d.Type, "created_at": d.CreatedAt.UTC().Format(time.RFC3339),
		"api_version": "v1", "platform": platform, "shop_ref": d.ShopRef, "data": data})
}

// CallbackMessageID is a callback's number as the partner sees it (the
// webhook-id header too).
func CallbackMessageID(id int64) string { return "cb_" + strconv.FormatInt(id, 10) }

// ---- the platform's page ----

// PartnerCallback is one callback as the platform's page lists it.
type PartnerCallback struct {
	ID        int64      `json:"id"`
	Type      string     `json:"type"`
	ShopRef   string     `json:"shop_ref"`
	Platform  string     `json:"platform"`
	ObjectID  *int64     `json:"object_id"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	NextAt    *time.Time `json:"next_at"`
	LastCode  int        `json:"last_code"`
	LastError string     `json:"last_error"`
	LastMs    int        `json:"last_ms"`
	LastAt    *time.Time `json:"last_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// AdminPartnerCallbacks lists a partner's callbacks, the newest first, 50
// a page; status narrows them (pending, ok, failed).
func (a *App) AdminPartnerCallbacks(ctx context.Context, partnerID int64, status string, page int) ([]PartnerCallback, bool, error) {
	if page < 1 {
		page = 1
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.type, c.shop_ref, d.name, c.object_id, c.status, c.attempts,
			CASE WHEN c.status = 'pending' THEN c.next_at END, c.last_code, c.last_error, c.last_ms, c.last_at, c.created_at
		FROM partner_callbacks c JOIN delivery_platforms d ON d.id = c.platform_id
		WHERE c.partner_id=$1 AND ($2 = '' OR c.status = $2) ORDER BY c.id DESC LIMIT 51 OFFSET $3`, partnerID, status, (page-1)*50)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []PartnerCallback{}
	for rows.Next() {
		var c PartnerCallback
		if err := rows.Scan(&c.ID, &c.Type, &c.ShopRef, &c.Platform, &c.ObjectID, &c.Status, &c.Attempts, &c.NextAt, &c.LastCode,
			&c.LastError, &c.LastMs, &c.LastAt, &c.CreatedAt); err != nil {
			return nil, false, err
		}
		out = append(out, c)
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	return out, more, rows.Err()
}

// AdminResendPartnerCallback sends a given-up callback again now (its 24
// hours start again).
func (a *App) AdminResendPartnerCallback(ctx context.Context, actor AdminActor, partnerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE partner_callbacks SET status='pending', next_at=now(), created_at=now(), attempts=0,
			locked_until=NULL, done_at=NULL WHERE id=$1 AND partner_id=$2 AND status = 'failed'`, id, partnerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "open_partner.callback_resent", "open_partner", partnerID, map[string]any{"callback_id": id})
	})
}
