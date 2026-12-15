package app

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The receiver's ID (收件人证件, docs/PARCEL_DESIGN.md §9, Q18): a line that
// clears customs with it asks for the receiver's name and ID number when
// packing is asked for. It is kept sealed (AES-GCM under a key of its own
// made from the server's secret, bound to its shipment), read only by
// staff who work with parcels, each reading written down, and deleted 90
// days after the shipment is taken, or when it is cancelled.

// receiverKeepDays is how long after the shipment is taken the ID is kept.
const receiverKeepDays = 90

// ReceiverID is the receiver's name and ID number as the line needs them.
type ReceiverID struct {
	Name string `json:"name"`
	No   string `json:"no"`
}

var idNoRe = regexp.MustCompile(`^[A-Za-z0-9-]{4,40}$`)

func (r *ReceiverID) clean() error {
	r.Name, r.No = strings.TrimSpace(r.Name), strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(r.No), " ", ""))
	if r.Name == "" || len([]rune(r.Name)) > 80 || !idNoRe.MatchString(r.No) {
		return Err(http.StatusUnprocessableEntity, "ID_NEEDED", "this line needs the receiver's name and ID number")
	}
	return nil
}

func receiverWhat(orderID int64) string {
	return "parcel_shipments.id_sealed:" + strconv.FormatInt(orderID, 10)
}

// sealReceiver keeps a shipment's receiver ID, sealed with the IDs' data
// key (vault.go).
func (a *App) sealReceiver(ctx context.Context, tx pgx.Tx, orderID int64, r ReceiverID) error {
	plain, _ := json.Marshal(r)
	sealed, err := a.seal(ctx, "id", receiverWhat(orderID), plain)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE parcel_shipments SET id_sealed=$2, id_deleted_at=NULL WHERE order_id=$1`, orderID, sealed)
	return err
}

// ReceiverIDOf is a shipment's receiver ID for the store's staff: each
// reading is written down. Someone kept to a warehouse or a point reads only
// the shipments there, and a partner's people none: they see the marks, not
// who the parcels are for (review 5b80f72 B15b-2).
func (a *App) ReceiverIDOf(ctx context.Context, branchID, orderID int64, sc ParcelScope, actor Actor) (*ReceiverID, error) {
	if sc.Partner {
		return nil, errOutOfScope
	}
	if err := a.ParcelInScope(ctx, branchID, sc, "shipment", orderID); err != nil {
		return nil, err
	}
	var sealed []byte
	var deleted *time.Time
	err := a.DB.QueryRow(ctx, `SELECT id_sealed, id_deleted_at FROM parcel_shipments WHERE order_id=$1 AND branch_id=$2`,
		orderID, branchID).Scan(&sealed, &deleted)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if deleted != nil {
		return nil, Err(http.StatusGone, "ID_DELETED", "the receiver's ID was deleted")
	}
	if len(sealed) == 0 {
		return nil, Err(http.StatusNotFound, "NO_ID", "this shipment has no receiver's ID")
	}
	plain, err := a.open(ctx, receiverWhat(orderID), sealed)
	if err != nil {
		return nil, err
	}
	var r ReceiverID
	if err := json.Unmarshal(plain, &r); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		return audit(ctx, tx, branchID, orderID, actor, "parcel.id_viewed", nil)
	})
	return &r, err
}

// forgetReceivers deletes the IDs of shipments taken receiverKeepDays ago
// or cancelled.
func (a *App) forgetReceivers(ctx context.Context) error {
	_, err := a.DB.Exec(ctx, `UPDATE parcel_shipments s SET id_sealed=NULL, id_deleted_at=now()
		FROM orders o WHERE o.id = s.order_id AND s.id_sealed IS NOT NULL
			AND (s.status = 'cancelled' OR o.acceptance_status IN ('cancelled', 'rejected')
				OR o.completed_at < now() - make_interval(days => $1))`, receiverKeepDays)
	return err
}
