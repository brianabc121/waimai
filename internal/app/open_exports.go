package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Exports of the open API (docs/OPEN_API_DESIGN.md §6.2, §14.1 评估 96a6f25
// 第 7 批). A read of a report gives at most 31 days (ErrOpenRange); for
// more a key asks for an export: the same report over up to 366 days, made
// in the background by an API server (httpapi's exports turn) and kept
// OpenExportHours. When it is ready the store's addresses hear export.ready.
// An export reads what the back office's pages read and moves nothing.

const (
	// OpenExportHours: a file made is kept this long
	OpenExportHours = 24
	// OpenExportMaxDays: the longest period, the back office's own (billMaxDays)
	OpenExportMaxDays = billMaxDays
	// openExportTries: an export that could not be made is tried this often
	openExportTries = 3
	// openExportWaiting: a store's exports waiting to be made at once
	openExportWaiting = 5
	// openExportLease: an export taken to be made is another server's after this
	openExportLease = 10 * time.Minute
)

// OpenExportKinds are the reports an export can be of: each is the read
// /open/v1/stores/{store}/reports/<kind> over a longer period.
var OpenExportKinds = []string{"bills", "reconciliation", "shifts"}

// OpenExport is one export asked for. Status: pending (being made), ready,
// failed (it could not be made: ask again), expired (ready, and its file
// gone after OpenExportHours).
type OpenExport struct {
	ID         int64
	MerchantID int64
	BranchID   int64
	KeyID      *int64
	Kind       string
	From       string
	To         string
	Filter     string
	Status     string
	Attempts   int
	Rows       int
	Size       int64
	CreatedAt  time.Time
	DoneAt     *time.Time
	ExpiresAt  *time.Time
}

const openExportCols = `e.id, e.merchant_id, e.branch_id, e.key_id, e.kind, e.from_day::text, e.to_day::text, e.filter,
	CASE WHEN e.status = 'ready' AND (e.expires_at < now() OR e.body IS NULL) THEN 'expired' ELSE e.status END,
	e.attempts, e.row_count, e.size, e.created_at, e.done_at, e.expires_at`

func scanOpenExport(row pgx.Row) (*OpenExport, error) {
	var e OpenExport
	err := row.Scan(&e.ID, &e.MerchantID, &e.BranchID, &e.KeyID, &e.Kind, &e.From, &e.To, &e.Filter, &e.Status, &e.Attempts, &e.Rows, &e.Size,
		&e.CreatedAt, &e.DoneAt, &e.ExpiresAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &e, err
}

// openExportPeriod checks an export's period: both days, in order, at most
// OpenExportMaxDays.
func openExportPeriod(from, to string) error {
	f, err1 := time.Parse("2006-01-02", from)
	t, err2 := time.Parse("2006-01-02", to)
	switch {
	case err1 != nil:
		return OpenFieldError("from", "a day like 2026-12-15")
	case err2 != nil:
		return OpenFieldError("to", "a day like 2026-12-15")
	case t.Before(f):
		return OpenFieldError("to", "must not be before from")
	case t.Sub(f) >= OpenExportMaxDays*24*time.Hour: // both days are read
		return ErrD(http.StatusUnprocessableEntity, "RANGE_TOO_LONG", "an export reads at most 366 days at a time",
			map[string]any{"max_days": OpenExportMaxDays})
	}
	return nil
}

// billFilters are the filters of a bill (bills).
var billFilters = []string{"", "coupon", "none", "promotion", "dish_promotion", CouponStoreFree, CouponStoreThreshold, CouponStoreDelivery,
	CouponPlatformFree}

// OpenBillFilter says whether a bill can be narrowed by it.
func OpenBillFilter(filter string) bool { return slices.Contains(billFilters, filter) }

// NewOpenExport notes an export a key asked for; an API server makes it.
func (a *App) NewOpenExport(ctx context.Context, branchID int64, keyID int64, kind, from, to, filter string) (*OpenExport, error) {
	if !slices.Contains(OpenExportKinds, kind) {
		return nil, OpenFieldError("kind", "one of bills, reconciliation, shifts")
	}
	if err := openExportPeriod(from, to); err != nil {
		return nil, err
	}
	if filter != "" && (kind != "bills" || !OpenBillFilter(filter)) {
		return nil, OpenFieldError("filter", "a filter of the bills: coupon, none, promotion, dish_promotion, store_free, store_threshold, store_delivery, platform_free")
	}
	var out *OpenExport
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one store's askings one after another, so the count holds
		var merchant int64
		if err := tx.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&merchant); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM open_exports WHERE branch_id=$1 AND status='pending'`, branchID).Scan(&waiting); err != nil {
			return err
		}
		if waiting >= openExportWaiting {
			return ErrD(http.StatusConflict, "EXPORTS_WAITING", "this store has exports being made; ask again when one is ready",
				map[string]any{"waiting": waiting, "max": openExportWaiting})
		}
		var err error
		out, err = scanOpenExport(tx.QueryRow(ctx, `INSERT INTO open_exports AS e (merchant_id, branch_id, key_id, kind, from_day, to_day, filter)
			VALUES ($1, $2, NULLIF($3, 0), $4, $5::date, $6::date, $7) RETURNING `+openExportCols, merchant, branchID, keyID, kind, from, to, filter))
		return err
	})
	return out, err
}

// OpenExportByID is an export of the store.
func (a *App) OpenExportByID(ctx context.Context, branchID, id int64) (*OpenExport, error) {
	return scanOpenExport(a.DB.QueryRow(ctx, `SELECT `+openExportCols+` FROM open_exports e WHERE e.id=$1 AND e.branch_id=$2`, id, branchID))
}

// Errors of reading an export's file.
var (
	ErrExportNotReady = Err(http.StatusConflict, "EXPORT_NOT_READY", "the export is still being made; read it again, or wait for export.ready")
	ErrExportFailed   = Err(http.StatusConflict, "EXPORT_FAILED", "the export could not be made; ask for it again")
	ErrExportExpired  = Err(http.StatusGone, "EXPORT_EXPIRED", "the export's file is kept 24 hours and is gone; ask for it again")
)

// OpenExportFile is a ready export's file, gzipped.
func (a *App) OpenExportFile(ctx context.Context, branchID, id int64) (*OpenExport, []byte, error) {
	var body []byte
	e, err := a.OpenExportByID(ctx, branchID, id)
	if err != nil {
		return nil, nil, err
	}
	switch e.Status {
	case "pending":
		return e, nil, ErrExportNotReady
	case "failed":
		return e, nil, ErrExportFailed
	case "expired":
		return e, nil, ErrExportExpired
	}
	err = a.DB.QueryRow(ctx, `SELECT body FROM open_exports WHERE id=$1 AND status='ready' AND expires_at >= now()`, id).Scan(&body)
	if isNoRows(err) || (err == nil && body == nil) {
		return e, nil, ErrExportExpired
	}
	return e, body, err
}

// ClaimOpenExport takes the oldest export waiting to be made, nil when
// there is none. Another server may take it again after openExportLease. One
// taken openExportTries times and never finished nor failed took its servers
// down with it: it is given up, not tried for ever (review d70f746 B34-7).
func (a *App) ClaimOpenExport(ctx context.Context) (*OpenExport, error) {
	if _, err := a.DB.Exec(ctx, `UPDATE open_exports SET status='failed', done_at=now(), locked_until=NULL
		WHERE status='pending' AND attempts >= $1 AND (locked_until IS NULL OR locked_until < now())`, openExportTries); err != nil {
		return nil, err
	}
	e, err := scanOpenExport(a.DB.QueryRow(ctx, `UPDATE open_exports e SET attempts = attempts + 1,
			locked_until = now() + make_interval(secs => $1)
		WHERE e.id = (SELECT id FROM open_exports WHERE status='pending' AND (locked_until IS NULL OR locked_until < now())
			ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING `+openExportCols, openExportLease.Seconds()))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return e, err
}

// FinishOpenExport keeps the file made (gz: gzipped; size: its bytes
// before) and tells the store's addresses (export.ready). An export that
// was finished meanwhile stays as it is.
func (a *App) FinishOpenExport(ctx context.Context, e *OpenExport, gz []byte, size int64, rows int) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE open_exports SET status='ready', body=$2, size=$3, row_count=$4, done_at=now(), locked_until=NULL,
				expires_at = now() + make_interval(hours => $5)
			WHERE id=$1 AND status='pending'`, e.ID, gz, size, rows, OpenExportHours)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `SELECT open_event($1, 'export.ready', 'export', $2, '{}')`, e.BranchID, e.ID)
		return err
	})
}

// FailOpenExport notes that making the export failed this time: it is
// tried again in a minute, and given up (failed) after openExportTries.
func (a *App) FailOpenExport(ctx context.Context, e *OpenExport) error {
	_, err := a.DB.Exec(ctx, `UPDATE open_exports SET
			status = CASE WHEN attempts >= $2 THEN 'failed' ELSE status END,
			done_at = CASE WHEN attempts >= $2 THEN now() ELSE done_at END,
			locked_until = CASE WHEN attempts >= $2 THEN NULL ELSE now() + interval '1 minute' END
		WHERE id=$1 AND status='pending'`, e.ID, openExportTries)
	return err
}

// ReleaseOpenExport puts back an export the server stopped making because it
// is going down (a new version, a restart): nothing is wrong with it, so the
// try does not count and another server takes it at once.
func (a *App) ReleaseOpenExport(ctx context.Context, e *OpenExport) error {
	_, err := a.DB.Exec(ctx, `UPDATE open_exports SET attempts = attempts - 1, locked_until = NULL
		WHERE id=$1 AND status='pending' AND attempts > 0`, e.ID)
	return err
}

// OpenExportBrief is an export as the open API shows it, in a read and in
// export.ready: ids and times are written by the caller (openBriefOf).
func OpenExportBrief(e *OpenExport) map[string]any {
	out := map[string]any{"id": e.ID, "store_id": e.BranchID, "kind": e.Kind, "from": e.From, "to": e.To, "status": e.Status,
		"rows": e.Rows, "size": e.Size, "created_at": e.CreatedAt, "ready_at": e.DoneAt, "expires_at": e.ExpiresAt}
	if e.Filter != "" {
		out["filter"] = e.Filter
	}
	if e.Status != "ready" && e.Status != "expired" {
		out["ready_at"] = (*time.Time)(nil)
	}
	return out
}
