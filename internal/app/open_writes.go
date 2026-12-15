package app

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// The open API's writes of batch 2 that have no button of their own in the
// back office (docs/OPEN_API_DESIGN.md §6.2).

// StoreOpenPatch changes when a store takes orders: paused stops new orders
// at once (the settings page's 暂停接单), the hours are the store's day.
// nil keeps what is set.
type StoreOpenPatch struct {
	Paused    *bool   `json:"paused"`
	OpenTime  *string `json:"open_time"`
	CloseTime *string `json:"close_time"`
}

// PatchStoreOpen is the settings page's pause switch and opening hours,
// without the rest of the page: the hours a licence allows and the hours the
// head office locks hold as they do there.
func (a *App) PatchStoreOpen(ctx context.Context, branchID int64, in StoreOpenPatch) error {
	for _, t := range []*string{in.OpenTime, in.CloseTime} {
		if t != nil && !hhmmRe.MatchString(*t) {
			return ErrValidation("times are HH:MM")
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var open, close string
		if err := tx.QueryRow(ctx, `SELECT open_time, close_time FROM branches WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`,
			branchID).Scan(&open, &close); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if in.OpenTime != nil || in.CloseTime != nil {
			if in.OpenTime != nil {
				open = *in.OpenTime
			}
			if in.CloseTime != nil {
				close = *in.CloseTime
			}
			if err := checkLicenceHours(ctx, tx, branchID, open, close); err != nil {
				return err
			}
			if err := checkHQLocks(ctx, tx, branchID, map[string]SettingValue{"hours": {Open: open, Close: close}}); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE branches SET paused=coalesce($2, paused), open_time=$3, close_time=$4 WHERE id=$1`,
			branchID, in.Paused, open, close)
		return err
	})
}

// MemberInputOf is a member's details as the form holds them, for a change
// that sends only some of them.
func MemberInputOf(r *MemberRow) MemberInput {
	m := r.Member
	return MemberInput{No: m.No, Phone: m.Phone, Name: m.Name, Source: m.Source, Contact: m.Contact,
		AddressLine: m.AddressLine, AddressUnit: m.AddressUnit, AddressNote: m.AddressNote, PlaceName: m.PlaceName,
		PlaceID: m.PlaceID, Lat: m.Lat, Lng: m.Lng, Note: m.Note, PinSource: m.PinSource}
}
