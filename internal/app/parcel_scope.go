package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// ParcelScope is how much of a parcel store one member of staff works with
// (合作仓账号, 快递集运第四批, docs/PARCEL_DESIGN.md §5.9, §19). Someone who
// works the store only through its posts (role staff) can be kept to one
// warehouse (the warehouse post) or one pickup point (the pickup point
// post); someone from a partner sees the customers' marks but not their
// names, phones or addresses. The zero scope is the whole store, as the
// owner, a manager or a cashier sees it.
type ParcelScope struct {
	// Warehouse and Point say the person holds the post; WarehouseIDs and
	// PointIDs the places it keeps them to (none: every one).
	Warehouse    bool
	WarehouseIDs []int64
	Point        bool
	PointIDs     []int64
	Partner      bool
}

// ParcelScope reads the user's scope in a parcel store from their posts.
// Only someone whose role there is staff is kept to anything. Posts at two
// warehouses keep the person to both, and a post at every warehouse to
// none, whatever order the posts come in (review 5b80f72 B15b-12: the last
// post read was the one place).
func (u *User) ParcelScope(branchID int64) ParcelScope {
	var sc ParcelScope
	allWh, allPt := false, false
	for _, r := range u.Roles {
		if r.BranchID != branchID || r.Role != "staff" {
			continue
		}
		for _, p := range r.Posts {
			switch p.Kind {
			case PostWarehouse:
				sc.Warehouse = true
				if p.WarehouseID == nil {
					allWh = true
				} else if !slices.Contains(sc.WarehouseIDs, *p.WarehouseID) {
					sc.WarehouseIDs = append(sc.WarehouseIDs, *p.WarehouseID)
				}
				sc.Partner = sc.Partner || p.Partner
			case PostPickup:
				sc.Point = true
				if p.PointID == nil {
					allPt = true
				} else if !slices.Contains(sc.PointIDs, *p.PointID) {
					sc.PointIDs = append(sc.PointIDs, *p.PointID)
				}
				sc.Partner = sc.Partner || p.Partner
			}
		}
	}
	if allWh {
		sc.WarehouseIDs = nil
	}
	if allPt {
		sc.PointIDs = nil
	}
	return sc
}

// kept says the scope keeps the person to some warehouses or points.
func (sc ParcelScope) kept() bool { return len(sc.WarehouseIDs) > 0 || len(sc.PointIDs) > 0 }

// unkept says a post of the person covers every warehouse or every point.
func (sc ParcelScope) unkept() bool {
	return (sc.Warehouse && len(sc.WarehouseIDs) == 0) || (sc.Point && len(sc.PointIDs) == 0)
}

// InWarehouse says a warehouse is one the person works in.
func (sc ParcelScope) InWarehouse(id int64) bool {
	return len(sc.WarehouseIDs) == 0 || slices.Contains(sc.WarehouseIDs, id)
}

func (sc ParcelScope) or(parts []string) string {
	if len(parts) == 0 {
		return ` AND false`
	}
	return ` AND (` + strings.Join(parts, ` OR `) + `)`
}

// parcelsWhere keeps parcels p to the scope: in the warehouse, or packed in
// a shipment for the point. "" when every parcel is.
func (sc ParcelScope) parcelsWhere(args *[]any) string {
	if !sc.kept() {
		return ""
	}
	// every warehouse or every point is every parcel: said before an
	// argument is added, so the query has no argument it does not use
	// (review 5b80f72 B15b-1)
	if sc.unkept() {
		return ""
	}
	var parts []string
	if sc.Warehouse {
		*args = append(*args, sc.WarehouseIDs)
		parts = append(parts, `p.warehouse_id = ANY($`+strconv.Itoa(len(*args))+`)`)
	}
	if sc.Point {
		*args = append(*args, sc.PointIDs)
		parts = append(parts, `p.shipment_id IN (SELECT order_id FROM parcel_shipments WHERE point_id = ANY($`+strconv.Itoa(len(*args))+`))`)
	}
	return sc.or(parts)
}

// shipmentsWhere keeps shipments (orders o) to the scope: with a parcel in
// the warehouse, or for the point.
func (sc ParcelScope) shipmentsWhere(args *[]any) string {
	if !sc.kept() {
		return ""
	}
	if sc.unkept() {
		return ""
	}
	var parts []string
	if sc.Warehouse {
		*args = append(*args, sc.WarehouseIDs)
		parts = append(parts, `o.id IN (SELECT shipment_id FROM parcels WHERE warehouse_id = ANY($`+strconv.Itoa(len(*args))+`)
			AND shipment_id IS NOT NULL)`)
	}
	if sc.Point {
		*args = append(*args, sc.PointIDs)
		parts = append(parts, `o.id IN (SELECT order_id FROM parcel_shipments WHERE point_id = ANY($`+strconv.Itoa(len(*args))+`))`)
	}
	return sc.or(parts)
}

var (
	errOutOfScope     = Err(http.StatusNotFound, "NOT_YOURS", "this is not at your warehouse or pickup point")
	errOtherWarehouse = Err(http.StatusConflict, "OTHER_WAREHOUSE", "this parcel is in another warehouse of the store")
)

// ParcelInScope checks that one parcel, shipment, box or photo of the store
// is the person's to see and work on: what is not answers as not found.
func (a *App) ParcelInScope(ctx context.Context, branchID int64, sc ParcelScope, kind string, id int64) error {
	if !sc.kept() {
		return nil
	}
	args := []any{id, branchID}
	var q string
	switch kind {
	case "parcel":
		q = `SELECT EXISTS (SELECT 1 FROM parcels p WHERE p.id=$1 AND p.branch_id=$2` + sc.parcelsWhere(&args) + `)`
	case "shipment":
		q = `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.id=$1 AND o.branch_id=$2` + sc.shipmentsWhere(&args) + `)`
	case "box":
		q = `SELECT EXISTS (SELECT 1 FROM parcel_boxes x JOIN orders o ON o.id = x.order_id WHERE x.id=$1 AND o.branch_id=$2` +
			sc.shipmentsWhere(&args) + `)`
	case "photo":
		// a parcel's photo or a box's; a claim's photos are the office's
		var parcel, box *int64
		err := a.DB.QueryRow(ctx, `SELECT parcel_id, box_id FROM parcel_photos WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&parcel, &box)
		switch {
		case isNoRows(err):
			return nil // not found below
		case err != nil:
			return err
		case parcel != nil:
			return a.ParcelInScope(ctx, branchID, sc, "parcel", *parcel)
		case box != nil:
			return a.ParcelInScope(ctx, branchID, sc, "box", *box)
		}
		return errOutOfScope
	default:
		return ErrValidation("unknown kind")
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, q, args...).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errOutOfScope
	}
	return nil
}

// BoxInScope checks a scanned box label (P-1024-1) the same way; a label
// that is no box of the store is left to the scan itself to refuse.
func (a *App) BoxInScope(ctx context.Context, branchID int64, sc ParcelScope, code string) error {
	if !sc.kept() {
		return nil
	}
	m := boxCodeRe.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(code)))
	if m == nil {
		return nil
	}
	no, _ := strconv.Atoi(m[2])
	var box int64
	err := a.DB.QueryRow(ctx, `SELECT x.id FROM orders o JOIN parcel_boxes x ON x.order_id = o.id
		WHERE o.branch_id=$1 AND o.public_no=$2 AND o.kind='parcel' AND x.no=$3`, branchID, m[1], no).Scan(&box)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return a.ParcelInScope(ctx, branchID, sc, "box", box)
}

// ---- what a partner does not see ----

// MaskParcel takes the customer's name and phone off a parcel for a
// partner; the mark stays.
func (sc ParcelScope) MaskParcel(p *ParcelView) {
	if sc.Partner && p != nil {
		p.CustomerName, p.CustomerPhone = "", ""
	}
}

// MaskParcels does it to a list.
func (sc ParcelScope) MaskParcels(ps []*ParcelView) {
	for _, p := range ps {
		sc.MaskParcel(p)
	}
}

// MaskOrder takes the customer off a shipment for a partner: their name,
// phone, ways to reach them and where they live. The mark, the boxes and
// the pickup point stay.
func (sc ParcelScope) MaskOrder(o *Order) {
	if !sc.Partner || o == nil {
		return
	}
	o.CustomerName, o.CustomerPhone, o.ContactPhone, o.ContactTitle = "", "", "", ""
	o.ContactWechat, o.ContactTelegram, o.ContactLine, o.ContactWhatsapp = "", "", "", ""
	o.AddressLine, o.AddressUnit, o.AddressNote, o.PlaceName, o.PlaceID, o.AddressPhoto = "", "", "", "", "", false
	o.DestLat, o.DestLng = nil, nil
	if o.Parcel != nil {
		sc.MaskParcels(o.Parcel.Parcels)
		// claims and transfers are the store's dealings with the customer:
		// their name, phone and payments are not the partner's
		// (docs/SECURITY_REVIEW_NEW_MODULES.md R15)
		o.Parcel.Claim, o.Parcel.PayClaim = nil, nil
	}
}

// MaskOrders does it to a list.
func (sc ParcelScope) MaskOrders(os []*Order) {
	for _, o := range os {
		sc.MaskOrder(o)
	}
}

// MaskBatch takes the customers' names off a batch's shipments.
func (sc ParcelScope) MaskBatch(b *ParcelBatch) {
	if !sc.Partner || b == nil {
		return
	}
	for i := range b.Orders {
		b.Orders[i].Name = ""
	}
}

// MaskMarks takes the names and phones off mark hints.
func (sc ParcelScope) MaskMarks(ms []MarkHint) {
	if !sc.Partner {
		return
	}
	for i := range ms {
		ms[i].Name, ms[i].Phone4 = "", ""
	}
}
