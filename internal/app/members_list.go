package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The member pages: a store's own members in the back office, and every
// store's members in the platform's back office.

// MemberFilter narrows the member list. BranchID 0 is every store (the
// platform only).
type MemberFilter struct {
	BranchID int64
	// BrandID narrows to one brand's members; 0 is every brand (the platform
	// only: a store's page always names a brand).
	BrandID    int64
	MerchantID int64
	Q          string
	// NameOnly finds by the name and the member number only, not the phone,
	// contacts, address or note: for a key without the customers' contacts,
	// which could otherwise piece a number together (review a8647ba B-3).
	NameOnly bool
	// Status is "active", "temp" or "" for both.
	Status string
	Source string
	// Sort is "new" (newest first, the default), "recent" (last order),
	// "orders" or "spent".
	Sort string
	Page
}

// MemberRow is a member with their store and what they have ordered there:
// orders kept against the member and orders from the same phone number,
// leaving out declined and cancelled ones.
type MemberRow struct {
	*Member
	BranchID     int64  `json:"branch_id"`
	BranchName   string `json:"branch_name"`
	BrandName    string `json:"brand_name"`
	BrandCode    string `json:"brand_code"`
	MerchantName string `json:"merchant_name"`
	Currency     string `json:"currency"`
	// Timezone is the store's: the page writes times by its clock (review 5b80f72 F02-37)
	Timezone     string     `json:"timezone"`
	Orders       int        `json:"orders"`
	Spent        int64      `json:"spent"`
	LastAt       *time.Time `json:"last_at"`
	AddressCount int        `json:"address_count"`
	// Addresses is only filled in when one member is looked up.
	Addresses []MemberAddress `json:"addresses,omitempty"`
}

type MemberList struct {
	Items []MemberRow `json:"items"`
	Total int         `json:"total"`
	// Temp counts the temporary members among Total's, whatever Status says.
	Temp int `json:"temp"`
}

// memberColsM is memberCols on the alias m.
var memberColsM = func() string {
	parts := strings.Split(memberCols, ",")
	for i, p := range parts {
		parts[i] = "m." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}()

// A head office brand's member is the brand's (docs/CHAIN_DESIGN.md §9.1):
// their orders are those at every outlet of it, the store is where they
// joined, and what they spent is in that store's currency.
const memberRowFrom = `FROM store_members m
	JOIN branches b ON b.id = m.branch_id
	JOIN brands br ON br.id = m.brand_id
	LEFT JOIN chain_brands cb ON cb.id = br.chain_brand_id
	JOIN merchants mc ON mc.id = b.merchant_id`

const memberRowCols = `, b.id, b.name, COALESCE(cb.name, br.name), br.code, mc.name, b.currency, b.timezone, s.orders, s.spent, s.last_at,
	(SELECT count(*) FROM store_member_addresses ad WHERE ad.member_id = m.id)`

// memberRows reads these members in this order, what they ordered worked
// out from the orders now.
func (a *App) memberRows(ctx context.Context, ids []int64) ([]MemberRow, error) {
	out := []MemberRow{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, a.DB, `SELECT `+memberColsM+memberRowCols+` `+memberRowFrom+`
		JOIN `+memberTotalsSQL("$1::bigint[]")+` s ON s.member_id = m.id ORDER BY array_position($1::bigint[], m.id)`, []any{ids},
		func(rows pgx.Rows) error {
			r, err := scanMemberRow(rows)
			if err == nil {
				out = append(out, *r)
			}
			return err
		})
	return out, err
}

func scanMemberRow(row interface{ Scan(...any) error }) (*MemberRow, error) {
	m := &Member{}
	r := &MemberRow{Member: m}
	err := row.Scan(&m.ID, &m.BrandID, &m.No, &m.Status, &m.Phone, &m.Name, &m.Source, &m.Contact, &m.AddressLine,
		&m.AddressUnit, &m.AddressNote, &m.Lat, &m.Lng, &m.Note, &m.ExpiresAt, &m.CreatedAt, &m.PlaceName, &m.PlaceID, &m.PinSource,
		&r.BranchID, &r.BranchName, &r.BrandName, &r.BrandCode, &r.MerchantName, &r.Currency, &r.Timezone, &r.Orders, &r.Spent, &r.LastAt, &r.AddressCount)
	return r, err
}

// ListMembers pages through live members (temporary ones only while their
// hour lasts).
func (a *App) ListMembers(ctx context.Context, f MemberFilter) (*MemberList, error) {
	// a head office brand's members stay its own when the store they joined at closes
	where := []string{`(m.status = 'active' OR m.expires_at > now())`,
		`(b.deleted_at IS NULL OR EXISTS (SELECT 1 FROM chain_brands c WHERE c.member_brand_id = m.brand_id))`}
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.BranchID != 0 {
		// the store's brands' members: a head office brand's whichever
		// outlet they joined at
		where = append(where, "m.brand_id IN "+storeMemberBrands(arg(f.BranchID)))
	}
	if f.MerchantID != 0 {
		where = append(where, "b.merchant_id = "+arg(f.MerchantID))
	}
	if f.BrandID != 0 {
		where = append(where, "m.brand_id = "+memberBrandSQL(arg(f.BrandID)))
	}
	if f.Source != "" {
		where = append(where, "m.source = "+arg(f.Source))
	}
	if q := SearchText(f.Q, 100); q != "" {
		cond := []string{"m.name ILIKE " + arg(like(q))}
		if !f.NameOnly {
			n := strconv.Itoa(len(args))
			cond = append(cond, "m.contact ILIKE $"+n, "m.address_line ILIKE $"+n, "m.note ILIKE $"+n)
		}
		if n, err := strconv.Atoi(strings.TrimLeft(q, "0")); err == nil && n > 0 && n <= 99999999 {
			cond = append(cond, "m.member_no = "+arg(n))
		}
		if d := phoneLook(q); d != "" && !f.NameOnly {
			cond = append(cond, phoneHas("m.phone", arg(d)+"::text"))
		}
		where = append(where, "("+strings.Join(cond, " OR ")+")")
	}
	base := strings.Join(where, " AND ")
	out := &MemberList{Items: []MemberRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE m.status = 'temp')
		FROM store_members m JOIN branches b ON b.id = m.branch_id WHERE `+base, args...).
		Scan(&out.Total, &out.Temp); err != nil {
		return nil, err
	}
	switch f.Status {
	case "active", "temp":
		base += " AND m.status = " + arg(f.Status)
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM store_members m JOIN branches b ON b.id = m.branch_id
			WHERE `+base, args...).Scan(&out.Total); err != nil {
			return nil, err
		}
	}
	// which twenty first, then what those twenty ordered: worked out for
	// every member, a list of 15,000 took half a minute (docs/RECOMPUTE_DESIGN.md
	// CF5). The sorts that need it of everybody go by what is kept (CF8).
	order, kept := "m.created_at DESC, m.id DESC", ""
	// the brands the members listed are kept under
	brands := ""
	var of []any
	switch {
	case f.BranchID != 0:
		brands, of = storeMemberBrands("$1"), []any{f.BranchID}
	case f.BrandID != 0:
		brands, of = "("+memberBrandSQL("$1::bigint")+")", []any{f.BrandID}
	case f.MerchantID != 0:
		brands, of = "(SELECT br.id FROM brands br JOIN branches b ON b.id = br.branch_id WHERE b.merchant_id = $1)", []any{f.MerchantID}
	}
	switch f.Sort {
	case "recent":
		order, kept = "s.last_at DESC NULLS LAST, m.id DESC", "member_totals"
	case "orders":
		order, kept = "COALESCE(s.orders, 0) DESC, m.id DESC", "member_totals"
	case "spent":
		order, kept = "COALESCE(s.spent, 0) DESC, m.id DESC", "member_totals"
		sure, err := memberSpentSure(ctx, a.DB, brands, of...)
		if err != nil {
			return nil, err
		}
		if !sure {
			// a kept amount did not match the orders: nobody is sorted by
			// them until the platform looked (stored_check.go)
			kept = memberTotalsSQL(`ARRAY(SELECT m.id FROM store_members m JOIN branches b ON b.id = m.branch_id WHERE ` + base + `)`)
		}
	case "no":
		order = "b.id, m.member_no"
	}
	if kept != "" {
		a.settleMembersFirst(ctx, brands, of...)
		kept = " LEFT JOIN " + kept + " s ON s.member_id = m.id"
	}
	limit, offset := f.limitOffset()
	var ids []int64
	if err := rowsEach(ctx, a.DB, `SELECT m.id FROM store_members m JOIN branches b ON b.id = m.branch_id`+kept+`
		WHERE `+base+` ORDER BY `+order+` LIMIT `+arg(limit)+` OFFSET `+arg(offset), args, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		ids = append(ids, id)
		return err
	}); err != nil {
		return nil, err
	}
	var err error
	out.Items, err = a.memberRows(ctx, ids)
	return out, err
}

// MemberDetail is one member with their store, counts and favourite dishes.
func (a *App) MemberDetail(ctx context.Context, id int64) (*MemberRow, error) {
	var live bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_members m WHERE m.id = $1 AND (m.status = 'active' OR m.expires_at > now()))`, id).
		Scan(&live); err != nil {
		return nil, err
	}
	if !live {
		return nil, ErrNotFound
	}
	rows, err := a.memberRows(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	r := &rows[0]
	if r.Stats, err = memberStats(ctx, a.DB, r.BranchID, r.Member); err != nil {
		return nil, err
	}
	r.Addresses, err = memberAddresses(ctx, a.DB, r.Member)
	return r, err
}

// MemberByNo is MemberDetail for a store's member number.
func (a *App) MemberByNo(ctx context.Context, branchID, brandID int64, no int) (*MemberRow, error) {
	id, err := a.MemberIDByNo(ctx, branchID, brandID, no)
	if err != nil {
		return nil, err
	}
	return a.MemberDetail(ctx, id)
}

// MemberOrder is a line of a member's order history.
type MemberOrder struct {
	ID                int64     `json:"id"`
	OrderNo           string    `json:"order_no"`
	PublicNo          string    `json:"public_no"`
	CreatedAt         time.Time `json:"created_at"`
	Channel           string    `json:"channel"`
	OrderSource       string    `json:"order_source"`
	ServiceType       string    `json:"service_type"`
	AcceptanceStatus  string    `json:"acceptance_status"`
	FulfillmentStatus string    `json:"fulfillment_status"`
	Total             int64     `json:"total"`
	Currency          string    `json:"currency"`
	Items             string    `json:"items"`
	AddressLine       string    `json:"address_line"`
	// Linked: kept against the member; otherwise it only shares the phone.
	Linked bool `json:"linked"`
	// BranchID, StoreName: the store the order was at (a head office
	// brand's member orders at several).
	BranchID  int64  `json:"branch_id"`
	StoreName string `json:"store_name"`
	Timezone  string `json:"timezone"` // the store's clock (F02-37)
}

type MemberOrders struct {
	Items []MemberOrder `json:"items"`
	Total int           `json:"total"`
}

// MemberOrderHistory lists a member's orders at their store, newest first,
// with declined and cancelled ones too.
//
// A head office brand's member's orders are those at every outlet of it,
// each with the store it was at (Q14).
func (a *App) MemberOrderHistory(ctx context.Context, memberID int64, p Page) (*MemberOrders, error) {
	return a.MemberOrderHistoryIn(ctx, memberID, nil, p)
}

// MemberOrderHistoryIn is MemberOrderHistory at these stores only (nil:
// every outlet): a key sees the orders of the stores it reaches, not the
// chain's others (review a8647ba B-2).
func (a *App) MemberOrderHistoryIn(ctx context.Context, memberID int64, stores []int64, p Page) (*MemberOrders, error) {
	var brandID int64
	var phone string
	err := a.DB.QueryRow(ctx, `SELECT brand_id, phone FROM store_members WHERE id=$1`, memberID).
		Scan(&brandID, &phone)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	outlets, err := memberOutlets(ctx, a.DB, brandID)
	if err != nil {
		return nil, err
	}
	const mine = `o.brand_id = ANY($1) AND (o.member_id=$2 OR ($3 <> '' AND o.customer_phone=$3))
		AND ($4::bigint[] IS NULL OR o.branch_id = ANY($4))`
	out := &MemberOrders{Items: []MemberOrder{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM orders o WHERE `+mine, outlets, memberID, phone, stores).
		Scan(&out.Total); err != nil {
		return nil, err
	}
	limit, offset := p.limitOffset()
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.created_at, o.channel, o.order_source, o.service_type,
			o.acceptance_status, o.fulfillment_status, o.total, o.currency, o.address_line,
			COALESCE(o.member_id = $2, false),
			COALESCE((SELECT string_agg(i.name || ' ×' || i.qty, '、' ORDER BY i.id) FROM order_items i
				WHERE i.order_id = o.id AND i.void_reason = ''), ''), o.branch_id, b.name, b.timezone
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+mine+` ORDER BY o.created_at DESC, o.id DESC LIMIT $5 OFFSET $6`,
		outlets, memberID, phone, stores, limit, offset)
	if err != nil {
		return nil, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MemberOrder, error) {
		var o MemberOrder
		err := r.Scan(&o.ID, &o.OrderNo, &o.PublicNo, &o.CreatedAt, &o.Channel, &o.OrderSource, &o.ServiceType,
			&o.AcceptanceStatus, &o.FulfillmentStatus, &o.Total, &o.Currency, &o.AddressLine, &o.Linked, &o.Items,
			&o.BranchID, &o.StoreName, &o.Timezone)
		return o, err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// MemberIDByNo finds a live member of the store.
func (a *App) MemberIDByNo(ctx context.Context, branchID, brandID int64, no int) (int64, error) {
	brandID, err := memberBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.DB.QueryRow(ctx, `SELECT id FROM store_members WHERE brand_id=$1 AND member_no=$2 AND `+liveMember,
		brandID, no).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// AdminSaveMember changes a member's details from the platform's back
// office. Like the store's own form, it makes a temporary member a member.
func (a *App) AdminSaveMember(ctx context.Context, actor AdminActor, id int64, in MemberInput) (*MemberRow, error) {
	var branchID, brandID int64
	var no int
	// the store of the brand they are kept under (a head office brand's
	// first outlet's, wherever they joined)
	err := a.DB.QueryRow(ctx, `SELECT br.branch_id, m.brand_id, m.member_no FROM store_members m JOIN brands br ON br.id = m.brand_id
		WHERE m.id=$1 AND `+liveMemberM, id).
		Scan(&branchID, &brandID, &no)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	in.No = no
	if err := a.cleanMember(ctx, a.DB, branchID, &in, false); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := upsertMember(ctx, tx, branchID, brandID, 0, in); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "member.update", "member", id,
			map[string]any{"branch_id": branchID, "member_no": no, "phone": in.Phone, "name": in.Name})
	})
	if err != nil {
		return nil, wrap("save member", err)
	}
	return a.MemberDetail(ctx, id)
}

// MemberAddress is one of the addresses a member has had orders delivered
// to, or that staff saved for them.
type MemberAddress struct {
	ID         int64     `json:"id"`
	Line       string    `json:"line"`
	Unit       string    `json:"unit"`
	Note       string    `json:"note"`
	Lat        *float64  `json:"lat"`
	Lng        *float64  `json:"lng"`
	Uses       int       `json:"uses"`
	LastUsedAt time.Time `json:"last_used_at"`
	// Current: the address now on the member (the one used last).
	Current bool `json:"current"`
	// PlaceName: the leading part of Line that names the place; PlaceID: Google's id of it.
	PlaceName string `json:"place_name"`
	PlaceID   string `json:"place_id"`
	// PinSource: who put the pin where it is (PinSources).
	PinSource string `json:"pin_source"`
}

// keepMemberAddress saves the member's address in their address book unless
// it is there already (same address and unit, ignoring case and spaces); a
// known one takes the newer note and pin. used counts a delivery to it.
func keepMemberAddress(ctx context.Context, q Querier, m *Member, used bool) error {
	if strings.TrimSpace(m.AddressLine) == "" {
		return nil
	}
	uses := 0
	if used {
		uses = 1
	}
	_, err := q.Exec(ctx, `INSERT INTO store_member_addresses (member_id, address_line, address_unit, address_note, lat, lng, uses,
			place_name, place_id, pin_source)
		VALUES ($1, btrim($2), btrim($3), $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (member_id, lower(btrim(address_line)), lower(btrim(address_unit))) DO UPDATE SET
			address_note = CASE WHEN EXCLUDED.address_note <> '' THEN EXCLUDED.address_note ELSE store_member_addresses.address_note END,
			lat = COALESCE(EXCLUDED.lat, store_member_addresses.lat), lng = COALESCE(EXCLUDED.lng, store_member_addresses.lng),
			place_name = CASE WHEN EXCLUDED.place_name <> '' THEN EXCLUDED.place_name ELSE store_member_addresses.place_name END,
			place_id = CASE WHEN EXCLUDED.place_id <> '' THEN EXCLUDED.place_id ELSE store_member_addresses.place_id END,
			uses = store_member_addresses.uses + EXCLUDED.uses, last_used_at = now(),
			pin_source = CASE WHEN EXCLUDED.lat IS NULL THEN store_member_addresses.pin_source
				ELSE `+keptPin("store_member_addresses")+` END,
			-- a pin put somewhere else is no longer the one a rider's drop was far from
			drop_lat = CASE WHEN `+pinMoved+` THEN NULL ELSE store_member_addresses.drop_lat END,
			drop_lng = CASE WHEN `+pinMoved+` THEN NULL ELSE store_member_addresses.drop_lng END,
			drop_at = CASE WHEN `+pinMoved+` THEN NULL ELSE store_member_addresses.drop_at END`,
		m.ID, m.AddressLine, m.AddressUnit, m.AddressNote, m.Lat, m.Lng, uses, m.PlaceName, m.PlaceID, m.PinSource)
	return err
}

// pinMoved: an upsert into store_member_addresses puts the pin somewhere else.
const pinMoved = `(EXCLUDED.lat IS NOT NULL AND (store_member_addresses.lat IS DISTINCT FROM EXCLUDED.lat
	OR store_member_addresses.lng IS DISTINCT FROM EXCLUDED.lng))`

// keptPin is the pin_source an upsert into table leaves: the one given,
// except where the pin did not move and the one kept is surer (a location
// the customer confirmed is not made "picked from the list" by picking it).
func keptPin(table string) string {
	return `CASE WHEN ` + table + `.lat IS NOT DISTINCT FROM EXCLUDED.lat AND ` + table + `.lng IS NOT DISTINCT FROM EXCLUDED.lng
		AND pin_rank(` + table + `.pin_source) > pin_rank(EXCLUDED.pin_source) THEN ` + table + `.pin_source ELSE EXCLUDED.pin_source END`
}

func memberAddresses(ctx context.Context, q Querier, m *Member) ([]MemberAddress, error) {
	rows, err := q.Query(ctx, `SELECT id, address_line, address_unit, address_note, lat, lng, uses, last_used_at,
			lower(btrim(address_line)) = lower(btrim($2)) AND lower(btrim(address_unit)) = lower(btrim($3)), place_name, place_id, pin_source
		FROM store_member_addresses WHERE member_id=$1 ORDER BY last_used_at DESC, id DESC`, m.ID, m.AddressLine, m.AddressUnit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MemberAddress, error) {
		var a MemberAddress
		err := r.Scan(&a.ID, &a.Line, &a.Unit, &a.Note, &a.Lat, &a.Lng, &a.Uses, &a.LastUsedAt, &a.Current, &a.PlaceName, &a.PlaceID, &a.PinSource)
		return a, err
	})
}

// DeleteMemberAddress removes an address from a member's address book. The
// address now on the member stays: it is the one the next order fills in.
func (a *App) DeleteMemberAddress(ctx context.Context, memberID, addressID int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM store_member_addresses ad USING store_members m
		WHERE ad.id=$2 AND ad.member_id=$1 AND m.id=ad.member_id
			AND NOT (lower(btrim(ad.address_line)) = lower(btrim(m.address_line))
				AND lower(btrim(ad.address_unit)) = lower(btrim(m.address_unit)))`, memberID, addressID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
