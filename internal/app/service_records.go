package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The record of a service (服务档案, docs/BOOKING_DESIGN.md §10.1): what was
// done for the guest each time (the colour, how long it stayed) and photos
// before and after, at most four. The store's alone: the guest never sees
// it. Photos are taken only once staff ticked that the guest agreed, and
// are kept in the private bucket; the store deletes one when asked.
//
// The person who serves sees the guest's last record on their phone, and
// the alerts on the guest's cards (§5.8 of SERVICE_DESIGN).

// recordPhotosMax is how many photos one record keeps.
const recordPhotosMax = 4

// ServiceRecord is one service's record.
type ServiceRecord struct {
	ID           int64         `json:"id"`
	LineID       int64         `json:"line_id"`
	OrderID      int64         `json:"order_id"`
	PublicNo     string        `json:"public_no"`
	Service      string        `json:"service"`
	StaffID      *int64        `json:"staff_id"`
	Staff        string        `json:"staff"`
	Note         string        `json:"note"`
	PhotoConsent bool          `json:"photo_consent"`
	Photos       []RecordPhoto `json:"photos"`
	At           time.Time     `json:"at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

// RecordPhoto is one photo of a record; its bytes come from its own address.
type RecordPhoto struct {
	ID    int64  `json:"id"`
	Stage string `json:"stage"`
}

const recordCols = `r.id, r.order_item_id, i.order_id, o.public_no, i.name, r.staff_id, COALESCE(s.name, ''), r.note,
	r.photo_consent, COALESCE(i.starts_at, r.created_at), r.updated_at`

const recordFrom = ` FROM service_records r JOIN order_items i ON i.id = r.order_item_id JOIN orders o ON o.id = i.order_id
	LEFT JOIN service_staff s ON s.id = r.staff_id`

func scanRecords(ctx context.Context, q Querier, where string, args ...any) ([]*ServiceRecord, error) {
	rows, err := q.Query(ctx, `SELECT `+recordCols+recordFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []*ServiceRecord{}
	byID := map[int64]*ServiceRecord{}
	ids := []int64{}
	for rows.Next() {
		r := &ServiceRecord{Photos: []RecordPhoto{}}
		if err := rows.Scan(&r.ID, &r.LineID, &r.OrderID, &r.PublicNo, &r.Service, &r.StaffID, &r.Staff, &r.Note,
			&r.PhotoConsent, &r.At, &r.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
		byID[r.ID] = r
		ids = append(ids, r.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return out, err
	}
	rows, err = q.Query(ctx, `SELECT id, record_id, stage FROM service_record_photos WHERE record_id = ANY($1) ORDER BY stage DESC, id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p RecordPhoto
		var rec int64
		if err := rows.Scan(&p.ID, &rec, &p.Stage); err != nil {
			return nil, err
		}
		byID[rec].Photos = append(byID[rec].Photos, p)
	}
	return out, rows.Err()
}

// RecordInput is what staff write about a service.
type RecordInput struct {
	Note string `json:"note"`
	// PhotoConsent: the guest agreed to photos (needed before any photo).
	PhotoConsent bool `json:"photo_consent"`
}

// serviceLineOf finds a service line of the store, with its order's phone
// and the person on it.
func serviceLineOf(ctx context.Context, q Querier, branchID, lineID int64) (phone string, staff *int64, err error) {
	err = q.QueryRow(ctx, `SELECT o.customer_phone, i.staff_id FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.id=$1 AND o.branch_id=$2 AND o.kind='service' AND i.line_kind='service'`, lineID, branchID).Scan(&phone, &staff)
	if isNoRows(err) {
		return "", nil, ErrNotFound
	}
	return phone, staff, err
}

// SaveRecord writes (or rewrites) the record of a service line.
func (a *App) SaveRecord(ctx context.Context, branchID, lineID int64, in RecordInput, actor Actor) (*ServiceRecord, error) {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 500 {
		return nil, ErrValidation("the note is at most 500 characters")
	}
	var out *ServiceRecord
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		phone, staff, err := serviceLineOf(ctx, tx, branchID, lineID)
		if err != nil {
			return err
		}
		var by *int64
		if actor.Type == "staff" && actor.ID != 0 {
			by = &actor.ID
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO service_records (branch_id, order_item_id, phone, staff_id, note, photo_consent, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (order_item_id) DO UPDATE SET note=EXCLUDED.note, photo_consent=EXCLUDED.photo_consent,
				staff_id=COALESCE(service_records.staff_id, EXCLUDED.staff_id), updated_at=now()
			RETURNING id`, branchID, lineID, phone, staff, in.Note, in.PhotoConsent, by).Scan(&id); err != nil {
			return err
		}
		// no consent any more: the photos go
		if !in.PhotoConsent {
			if _, err := tx.Exec(ctx, `DELETE FROM service_record_photos WHERE record_id=$1`, id); err != nil {
				return err
			}
		}
		list, err := scanRecords(ctx, tx, `r.id=$1`, id)
		if err != nil {
			return err
		}
		out = list[0]
		return nil
	})
	return out, err
}

var errNoConsent = Err(http.StatusConflict, "NO_PHOTO_CONSENT", "tick that the guest agreed to photos first")

// AddRecordPhoto keeps a photo before or after the service.
func (a *App) AddRecordPhoto(ctx context.Context, branchID, lineID int64, stage string, up Upload) (*ServiceRecord, error) {
	if stage != "before" && stage != "after" {
		return nil, ErrValidation("before or after")
	}
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return nil, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	var rec int64
	var consent bool
	err := a.DB.QueryRow(ctx, `SELECT r.id, r.photo_consent FROM service_records r WHERE r.order_item_id=$1 AND r.branch_id=$2`,
		lineID, branchID).Scan(&rec, &consent)
	if isNoRows(err) || (err == nil && !consent) {
		return nil, errNoConsent
	}
	if err != nil {
		return nil, err
	}
	f, err := a.place(ctx, "svc_photo", branchID, up, jpegOnly)
	if err != nil {
		return nil, err
	}
	var out *ServiceRecord
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM service_record_photos WHERE record_id=$1`, rec).Scan(&n); err != nil {
			return err
		}
		if n >= recordPhotosMax {
			return Err(http.StatusConflict, "TOO_MANY_PHOTOS", "a record keeps at most 4 photos")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO service_record_photos (record_id, stage, image, object) VALUES ($1,$2,$3,$4)`,
			rec, stage, f.Data, f.Object); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE service_records SET updated_at=now() WHERE id=$1`, rec); err != nil {
			return err
		}
		list, err := scanRecords(ctx, tx, `r.id=$1`, rec)
		if err != nil {
			return err
		}
		out = list[0]
		return nil
	})
	return out, err
}

// DeleteRecordPhoto deletes a photo (the guest asked).
func (a *App) DeleteRecordPhoto(ctx context.Context, branchID, photoID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM service_record_photos p USING service_records r
			WHERE p.id=$1 AND r.id = p.record_id AND r.branch_id=$2`, photoID, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, actor, "service.record_photo_deleted", map[string]any{"photo": photoID})
	})
}

// RecordPhotoFile answers a photo to the store it belongs to.
func (a *App) RecordPhotoFile(ctx context.Context, branchID, photoID int64) (File, error) {
	return a.fileBy(ctx, errNoPhoto, `SELECT p.image, p.object FROM service_record_photos p JOIN service_records r ON r.id = p.record_id
		WHERE p.id=$1 AND r.branch_id=$2`, photoID, branchID)
}

// StaffRecordPhoto answers a photo to a person who serves its guest: the
// record is theirs, or the guest has a service of theirs that has begun or
// begins within the week ahead (the days the workbench looks at). Others at the store (ids count up) do not get the
// store's guests' photos, which may show their bodies
// (docs/SECURITY_REVIEW_NEW_MODULES.md R7); the desk has them all.
func (a *App) StaffRecordPhoto(ctx context.Context, userID, photoID int64) (File, error) {
	return a.fileBy(ctx, errNoPhoto, `SELECT p.image, p.object FROM service_record_photos p JOIN service_records r ON r.id = p.record_id
		WHERE p.id=$1 AND EXISTS (SELECT 1 FROM service_staff s WHERE s.user_id=$2 AND s.branch_id = r.branch_id AND s.active
			AND (s.id = r.staff_id OR (r.phone <> '' AND EXISTS (SELECT 1 FROM order_items i JOIN orders o ON o.id = i.order_id
				WHERE o.branch_id = r.branch_id AND o.kind='service' AND o.customer_phone = r.phone AND i.staff_id = s.id
					AND i.line_kind='service' AND i.prep_status <> 'cancelled' AND i.starts_at < now() + interval '7 days'))))`,
		photoID, userID)
}

// GuestRecords lists a guest's records at a store, the latest first.
func (a *App) GuestRecords(ctx context.Context, branchID int64, phone string, limit int) ([]*ServiceRecord, error) {
	if phone == "" {
		return []*ServiceRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	return scanRecords(ctx, a.DB, `r.branch_id=$1 AND r.phone=$2 ORDER BY COALESCE(i.starts_at, r.created_at) DESC, r.id DESC LIMIT $3`,
		branchID, phone, limit)
}

// OrderRecords is the records of an order's lines, and the guest's last one
// before it, for the order's panel.
type OrderRecords struct {
	Lines []*ServiceRecord `json:"lines"`
	Last  *ServiceRecord   `json:"last"`
}

// StaffOrderRecords reads an order's records for the store.
func (a *App) StaffOrderRecords(ctx context.Context, branchID, orderID int64) (*OrderRecords, error) {
	var phone string
	var starts time.Time
	err := a.DB.QueryRow(ctx, `SELECT customer_phone, COALESCE(starts_at, created_at) FROM orders WHERE id=$1 AND branch_id=$2 AND kind='service'`,
		orderID, branchID).Scan(&phone, &starts)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &OrderRecords{}
	if out.Lines, err = scanRecords(ctx, a.DB, `i.order_id=$1 ORDER BY i.starts_at, r.id`, orderID); err != nil {
		return nil, err
	}
	out.Last, err = lastRecord(ctx, a.DB, branchID, phone, orderID)
	return out, err
}

// lastRecord is a guest's latest record at the store from another order.
func lastRecord(ctx context.Context, q Querier, branchID int64, phone string, notOrder int64) (*ServiceRecord, error) {
	if phone == "" {
		return nil, nil
	}
	list, err := scanRecords(ctx, q, `r.branch_id=$1 AND r.phone=$2 AND i.order_id <> $3
		ORDER BY COALESCE(i.starts_at, r.created_at) DESC, r.id DESC LIMIT 1`, branchID, phone, notOrder)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// GuestNotes is what the person who serves should know about a guest:
// the alerts on their cards, the cards' names and their last record.
type GuestNotes struct {
	Alerts []string       `json:"alerts"`
	Cards  []string       `json:"cards"`
	Last   *ServiceRecord `json:"last"`
	// Records are this order's own records (what the person wrote today).
	Records []*ServiceRecord `json:"records"`
}

// guestNotes reads the notes for each order of the day.
func (a *App) guestNotes(ctx context.Context, q Querier, orders []*Order) (map[int64]*GuestNotes, error) {
	out := map[int64]*GuestNotes{}
	for _, o := range orders {
		n := &GuestNotes{Alerts: []string{}, Cards: []string{}}
		rows, err := q.Query(ctx, `SELECT DISTINCT c.id, c.name, c.sealed FROM profile_cards c
			WHERE c.branch_id=$2 AND (c.id IN (SELECT card_id FROM order_items WHERE order_id=$1 AND card_id IS NOT NULL)
				OR (c.subject='person' AND c.phone=$3 AND $3 <> ''))
			ORDER BY c.id`, o.ID, o.BranchID, o.CustomerPhone)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var name string
			var sealed []byte
			if err := rows.Scan(&id, &name, &sealed); err != nil {
				rows.Close()
				return nil, err
			}
			if name != "" {
				n.Cards = append(n.Cards, name)
			}
			n.Alerts = append(n.Alerts, a.openCard(ctx, id, sealed).Alerts...)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if n.Last, err = lastRecord(ctx, q, o.BranchID, o.CustomerPhone, o.ID); err != nil {
			return nil, err
		}
		if n.Records, err = scanRecords(ctx, q, `i.order_id=$1 ORDER BY r.id`, o.ID); err != nil {
			return nil, err
		}
		if len(n.Alerts) > 0 || len(n.Cards) > 0 || n.Last != nil || len(n.Records) > 0 {
			out[o.ID] = n
		}
	}
	return out, nil
}

// StaffSaveMyRecord lets the person on a line write its record from the phone,
// while they serve at the store: one taken off the store's people does not
// rewrite their old records nor take the guests' photos away (saving with
// photo_consent false drops them; review 5b80f72 B14-13), as they no longer
// see the photos either (StaffRecordPhoto).
func (a *App) StaffSaveMyRecord(ctx context.Context, userID, lineID int64, in RecordInput) (*ServiceRecord, error) {
	var branchID int64
	err := a.DB.QueryRow(ctx, `SELECT s.branch_id FROM order_items i JOIN service_staff s ON s.id = i.staff_id
		WHERE i.id=$1 AND s.user_id=$2 AND s.active`, lineID, userID).Scan(&branchID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return a.SaveRecord(ctx, branchID, lineID, in, Actor{Type: "staff", ID: userID})
}

// StaffAddMyRecordPhoto is AddRecordPhoto from the phone of the person on the line.
func (a *App) StaffAddMyRecordPhoto(ctx context.Context, userID, lineID int64, stage string, up Upload) (*ServiceRecord, error) {
	var branchID int64
	err := a.DB.QueryRow(ctx, `SELECT s.branch_id FROM order_items i JOIN service_staff s ON s.id = i.staff_id
		WHERE i.id=$1 AND s.user_id=$2 AND s.active`, lineID, userID).Scan(&branchID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return a.AddRecordPhoto(ctx, branchID, lineID, stage, up)
}

// MemberService is a member's service side on the member's page: their
// bookings, the records and the cards (§10.1).
type MemberService struct {
	Bookings []MemberBooking  `json:"bookings"`
	Records  []*ServiceRecord `json:"records"`
	Cards    *StoreCards      `json:"cards"`
}

// MemberBooking is one service order of a member.
type MemberBooking struct {
	OrderID  int64     `json:"order_id"`
	PublicNo string    `json:"public_no"`
	Status   string    `json:"status"`
	StartsAt time.Time `json:"starts_at"`
	Services []string  `json:"services"`
	Staff    []string  `json:"staff"`
	Total    int64     `json:"total"`
}

// MemberServiceOf reads a member's bookings, records and cards at the store.
func (a *App) MemberServiceOf(ctx context.Context, branchID int64, phone string) (*MemberService, error) {
	out := &MemberService{Bookings: []MemberBooking{}}
	if phone != "" {
		rows, err := a.DB.Query(ctx, `SELECT o.id, o.public_no, o.service_status, o.starts_at, o.total,
			COALESCE((SELECT array_agg(i.name ORDER BY i.id) FROM order_items i WHERE i.order_id=o.id AND i.line_kind='service'
				AND i.prep_status <> 'cancelled'), '{}'),
			COALESCE((SELECT array_agg(DISTINCT s.name) FROM order_items i JOIN service_staff s ON s.id = i.staff_id
				WHERE i.order_id=o.id AND i.prep_status <> 'cancelled'), '{}')
			FROM orders o WHERE o.branch_id=$1 AND o.customer_phone=$2 AND o.kind='service'
			ORDER BY o.starts_at DESC LIMIT 50`, branchID, phone)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x MemberBooking
			if err := rows.Scan(&x.OrderID, &x.PublicNo, &x.Status, &x.StartsAt, &x.Total, &x.Services, &x.Staff); err != nil {
				rows.Close()
				return nil, err
			}
			out.Bookings = append(out.Bookings, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	var err error
	if out.Records, err = a.GuestRecords(ctx, branchID, phone, 30); err != nil {
		return nil, err
	}
	out.Cards, err = a.storeCards(ctx, branchID, phone)
	return out, err
}
