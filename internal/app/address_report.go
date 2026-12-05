package app

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// "Is a place wrong? Tell us" (docs/ADDRESS_PICK_DESIGN.md 10.4). A customer
// who sees a place in the list around the pin that has the wrong name, stands
// somewhere else or is not there at all says so. The platform's address page
// lists what was reported ("待核对"); a place three customers reported is
// not offered to anyone until the platform looked at it.

const (
	// placeReportsPerDay: one customer's reports in 24 hours
	placeReportsPerDay = 10
	// placeReportsToHold: different customers' open reports that stop a place being offered
	placeReportsToHold = 3
)

// BookReportInput is a customer's report about a place of the book.
type BookReportInput struct {
	// Reason: name (the name is wrong), place (it is somewhere else), gone (no such place), other
	Reason string `json:"reason"`
	Note   string `json:"note"`
	// where the customer says the place really is (reason place); optional
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
}

func (in *BookReportInput) check() error {
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Reason != "name" && in.Reason != "place" && in.Reason != "gone" && in.Reason != "other":
		return ErrValidation("reason must be name, place, gone or other")
	case utf8.RuneCountInString(in.Note) > 200:
		return ErrValidation("note is at most 200 characters")
	case (in.Lat == nil) != (in.Lng == nil):
		return ErrValidation("lat and lng go together")
	case in.Lat != nil && !validLatLng(LatLng{*in.Lat, *in.Lng}):
		return ErrValidation("invalid coordinates")
	}
	return nil
}

var errReportLimit = Err(http.StatusTooManyRequests, "REPORT_LIMIT", "too many reports today, try again tomorrow")

// ReportBookAddress takes a customer's report. Only a place customers are
// offered can be reported; a second report of the same place by the same
// customer replaces the first while it is open.
func (a *App) ReportBookAddress(ctx context.Context, customerID, bookID int64, in BookReportInput) error {
	if err := in.check(); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one customer's reports go one at a time, so the daily count holds
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
			return err
		}
		var offered bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM address_book a WHERE a.id=$1 AND `+publicBook+`)`,
			bookID).Scan(&offered); err != nil {
			return err
		}
		if !offered {
			return ErrNotFound
		}
		var today int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM address_book_reports
			WHERE customer_id=$1 AND created_at > now() - interval '24 hours'`, customerID).Scan(&today); err != nil {
			return err
		}
		if today >= placeReportsPerDay {
			return errReportLimit
		}
		if _, err := tx.Exec(ctx, `INSERT INTO address_book_reports (book_id, customer_id, reason, note, lat, lng)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (book_id, customer_id) WHERE status = 'open' DO UPDATE SET reason=EXCLUDED.reason, note=EXCLUDED.note,
				lat=EXCLUDED.lat, lng=EXCLUDED.lng, created_at=now()`,
			bookID, customerID, in.Reason, in.Note, in.Lat, in.Lng); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE address_book SET held = true WHERE id=$1 AND NOT held
			AND (SELECT count(*) FROM address_book_reports WHERE book_id=$1 AND status='open') >= $2`, bookID, placeReportsToHold)
		return err
	})
}

// BookReport is one report, as the platform reads it. Who sent it is not shown.
type BookReport struct {
	ID        int64      `json:"id"`
	Reason    string     `json:"reason"`
	Note      string     `json:"note"`
	Lat       *float64   `json:"lat"`
	Lng       *float64   `json:"lng"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	DoneAt    *time.Time `json:"done_at"`
}

// BookReports lists the reports about one place, open ones first.
func (a *App) BookReports(ctx context.Context, bookID int64) ([]BookReport, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, reason, note, lat, lng, status, created_at, done_at FROM address_book_reports
		WHERE book_id=$1 ORDER BY status = 'open' DESC, created_at DESC LIMIT 100`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BookReport{}
	for rows.Next() {
		var r BookReport
		if err := rows.Scan(&r.ID, &r.Reason, &r.Note, &r.Lat, &r.Lng, &r.Status, &r.CreatedAt, &r.DoneAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CheckBookAddress is the platform saying it looked at a reported place (and
// corrected it on the same page where needed): the reports are done, and the
// place is offered again.
func (a *App) CheckBookAddress(ctx context.Context, actor AdminActor, id int64) (*BookAddress, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE address_book SET held = false, updated_at = now() WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		done, err := tx.Exec(ctx, `UPDATE address_book_reports SET status='done', done_at=now(), done_by=NULLIF($2, 0)
			WHERE book_id=$1 AND status='open'`, id, actor.ID)
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "address.checked", "address", id, map[string]any{"reports": done.RowsAffected()})
	})
	if err != nil {
		return nil, err
	}
	return scanBook(a.DB.QueryRow(ctx, `SELECT `+bookCols+` FROM address_book a LEFT JOIN branches b ON b.id = a.branch_id WHERE a.id=$1`, id))
}
