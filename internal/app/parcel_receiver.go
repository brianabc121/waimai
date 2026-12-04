package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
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

func (a *App) receiverCipher() (cipher.AEAD, error) {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("parcel-receiver-id-v1"))
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func receiverAAD(orderID int64) []byte {
	return []byte("parcel_shipment:" + strconv.FormatInt(orderID, 10))
}

// sealReceiver keeps a shipment's receiver ID, sealed.
func (a *App) sealReceiver(ctx context.Context, tx pgx.Tx, orderID int64, r ReceiverID) error {
	gcm, err := a.receiverCipher()
	if err != nil {
		return err
	}
	plain, _ := json.Marshal(r)
	nonce := randomBytes(gcm.NonceSize())
	_, err = tx.Exec(ctx, `UPDATE parcel_shipments SET id_sealed=$2, id_deleted_at=NULL WHERE order_id=$1`, orderID,
		gcm.Seal(nonce, nonce, plain, receiverAAD(orderID)))
	return err
}

// ReceiverIDOf is a shipment's receiver ID for the store's staff: each
// reading is written down.
func (a *App) ReceiverIDOf(ctx context.Context, branchID, orderID int64, actor Actor) (*ReceiverID, error) {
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
	gcm, err := a.receiverCipher()
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("sealed ID too short")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], receiverAAD(orderID))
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
