package app

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
	"github.com/brianabc121/waimai/internal/pricing"
)

// The customer's side of parcels (docs/PARCEL_DESIGN.md §4): joining a
// store (its mark), the warehouse addresses to give the sellers, telling the
// store a parcel is coming (预报), their parcels, and claiming one nobody
// could tell was theirs (认领).

// ParcelAddress is a warehouse address as a customer writes it at the
// seller's: the name holds the mark, and the address ends with it again
// (some sellers cut the name short).
type ParcelAddress struct {
	WarehouseID int64  `json:"warehouse_id"`
	Name        string `json:"name"`
	Contact     string `json:"contact"`
	// Phone is the number as written at the seller's, its extension after
	// it ("075512345678 转 12"); PhoneExt the extension alone.
	Phone    string `json:"phone"`
	PhoneExt string `json:"phone_ext,omitempty"`
	Region   string `json:"region"`
	Address  string `json:"address"`
	Postcode string `json:"postcode"`
	// Full is all of it in one piece, as the sellers' address readers take it.
	Full string `json:"full"`
}

func addressFor(w *ParcelWarehouse, store, mark string) ParcelAddress {
	contact := strings.NewReplacer("{store}", store, "{mark}", mark).Replace(w.Contact)
	addr := w.Address + "（" + mark + "）"
	// the number as it is dialled in the warehouse's country (13800000000):
	// the sellers' address readers there take it so
	ph := phone.Local(w.Phone)
	// a switchboard's number with its extension: without it the courier
	// who rang found nobody to take the parcel (review 21f1e0c
	// B12b…B16-17). Written as the sellers there write it, and as the
	// store's own form reads it back.
	if w.PhoneExt != "" {
		ph += " 转 " + w.PhoneExt
	}
	full := contact + "，" + ph + "，" + w.Region + " " + addr
	if w.Postcode != "" {
		full += "，" + w.Postcode
	}
	return ParcelAddress{WarehouseID: w.ID, Name: w.Name, Contact: contact, Phone: ph, PhoneExt: w.PhoneExt, Region: w.Region,
		Address: addr, Postcode: w.Postcode, Full: full}
}

// ParcelMe is a customer as a member of a parcel store.
type ParcelMe struct {
	memberID int64
	Mark     string `json:"mark"`
	No       int    `json:"no"`
	// COD: the store lets this member pay when the boxes come (到付).
	COD       bool            `json:"cod"`
	Addresses []ParcelAddress `json:"addresses"`
	// Level is the member level the store put them on (JY13): its freight
	// price. nil: none.
	Level *ParcelLevel `json:"level"`
}

// ParcelStoreInfo is a parcel store as its customers see it (§4.2).
type ParcelStoreInfo struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	// The storage rules (§4.2): free days, the fee a day after them, the
	// longest a parcel is kept; and how long a quote holds.
	FreeDays  int   `json:"free_days"`
	PerDay    int64 `json:"per_day"`
	MaxDays   int   `json:"max_days"`
	QuoteDays int   `json:"quote_days"`
	// Insurable: the store has a rate for the yuan (JY8).
	Insurable  bool  `json:"insurable"`
	MinParcels int   `json:"min_parcels"`
	MinWeightG int64 `json:"min_weight_g"`
	// After sale (§4.9, §5.7): what a problem parcel nobody decided on
	// becomes, sending one back to its seller a parcel, the days to ask for
	// a claim after getting the boxes.
	ProblemDefault string         `json:"problem_default"`
	ReturnFee      int64          `json:"return_fee"`
	ClaimDays      int            `json:"claim_days"`
	Lines          []*ParcelLine  `json:"lines"`
	Extras         []*ParcelExtra `json:"extras"`
	Points         []*ParcelPoint `json:"points"`
	// Me is the customer's membership, nil when they have not joined.
	Me *ParcelMe `json:"me"`
	// The forwarder's page (§4.2): checked by the platform, what may not be
	// sent, the shipments of the last 90 days, delivery to the door, the
	// reviews. Each line carries its real times and next departure.
	Checked   bool           `json:"checked"`
	Rules     *ParcelRuleSet `json:"rules"`
	Shipped90 int            `json:"shipped_90"`
	Door      *ParcelDoor    `json:"door"`
	Reviews   *ReviewSummary `json:"reviews"`
}

// parcelStore reads the store a customer's address names, if it sends parcels.
func (a *App) parcelStore(ctx context.Context, q Querier, slug, try string) (*Branch, *Brand, error) {
	b, err := branchBySlug(ctx, q, slug)
	if err != nil {
		return nil, nil, err
	}
	if !b.SellsParcel() {
		return nil, nil, ErrNotFound
	}
	if err := a.forCustomers(b, try); err != nil {
		return nil, nil, err
	}
	br, err := brandBySlug(ctx, q, b.ID, slug)
	if err != nil {
		return nil, nil, err
	}
	return b, br, nil
}

// parcelMember is the customer's membership of the brand, nil when none.
// With two numbers for one phone (staff made one too), the one their parcels
// are under, so the mark does not change under them (review 5b80f72 B15b-13).
func parcelMember(ctx context.Context, q Querier, b *Branch, br *Brand, phone string) (*Member, error) {
	if phone == "" {
		return nil, nil
	}
	m, err := scanMember(q.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members
		WHERE branch_id=$1 AND brand_id=$2 AND phone=$3 AND status='active'
		ORDER BY EXISTS (SELECT 1 FROM parcels p WHERE p.member_id = store_members.id) DESC, member_no LIMIT 1`, b.ID, br.ID, phone))
	if err == ErrNotFound {
		return nil, nil
	}
	return m, err
}

// meOf is a member's mark and addresses.
func meOf(ctx context.Context, q Querier, b *Branch, br *Brand, m *Member) (*ParcelMe, error) {
	marks, err := marksOf(ctx, q, []int64{m.ID})
	if err != nil {
		return nil, err
	}
	me := &ParcelMe{memberID: m.ID, Mark: marks[m.ID], No: m.No, Addresses: []ParcelAddress{}}
	var level int
	if err := q.QueryRow(ctx, `SELECT parcel_cod, parcel_level FROM store_members WHERE id=$1`, m.ID).Scan(&me.COD, &level); err != nil {
		return nil, err
	}
	set, err := parcelSettings(ctx, q, b.ID)
	if err != nil {
		return nil, err
	}
	me.COD = me.COD && set.COD
	me.Level = set.level(level)
	ws, err := warehousesOf(ctx, q, b.ID, true)
	if err != nil {
		return nil, err
	}
	name := br.Name
	if br.IsMain {
		name = b.Name
	}
	for _, w := range ws {
		me.Addresses = append(me.Addresses, addressFor(w, name, me.Mark))
	}
	return me, nil
}

// ParcelStore is a parcel store for its customers; phone "" when not signed in.
func (a *App) ParcelStore(ctx context.Context, slug, try, phone string) (*ParcelStoreInfo, error) {
	b, br, err := a.parcelStore(ctx, a.DB, slug, try)
	if err != nil {
		return nil, err
	}
	set, err := parcelSettings(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	name := b.Name
	if !br.IsMain {
		name = br.Name
	}
	out := &ParcelStoreInfo{Slug: slug, Name: name, Currency: b.Currency, FreeDays: set.FreeDays, PerDay: set.PerDay,
		MaxDays: set.MaxDays, QuoteDays: set.QuoteDays, Insurable: set.CnyRate > 0, MinParcels: set.MinParcels,
		MinWeightG: set.MinWeightG, ProblemDefault: set.ProblemDefault, ReturnFee: set.ReturnFee, ClaimDays: set.ClaimDays}
	if out.Lines, err = linesOf(ctx, a.DB, b.ID, true); err != nil {
		return nil, err
	}
	if out.Extras, err = extrasOf(ctx, a.DB, b.ID, true); err != nil {
		return nil, err
	}
	if out.Points, err = pointsOf(ctx, a.DB, b.ID, true); err != nil {
		return nil, err
	}
	if err := fillParcelHome(ctx, a.DB, b, br.ID, out); err != nil {
		return nil, err
	}
	m, err := parcelMember(ctx, a.DB, b, br, phone)
	if err != nil || m == nil {
		return out, err
	}
	out.Me, err = meOf(ctx, a.DB, b, br, m)
	return out, err
}

// JoinParcel makes the customer a member of the store's brand (its mark):
// someone who is a member already (who bought there before, or whom the
// store took orders for) keeps their number (§4.3).
func (a *App) JoinParcel(ctx context.Context, slug, try, phone, name string) (*ParcelMe, error) {
	name = strings.TrimSpace(name)
	if phone == "" {
		return nil, Err(http.StatusUnauthorized, "UNAUTHENTICATED", "please sign in")
	}
	if len([]rune(name)) > 80 {
		return nil, ErrValidation("name too long")
	}
	var out *ParcelMe
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		// one number at a time per store, and the store code made once
		if _, err := tx.Exec(ctx, `SELECT id FROM branches WHERE id=$1 FOR UPDATE`, b.ID); err != nil {
			return err
		}
		if _, err := markCode(ctx, tx, b, br); err != nil {
			return err
		}
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil {
			return err
		}
		if m == nil {
			if name == "" {
				if err := tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(nickname, ''), '') FROM customers WHERE phone=$1`, phone).Scan(&name); err != nil && !isNoRows(err) {
					return err
				}
			}
			// a number staff are holding for this phone becomes theirs,
			// rather than a second one (review 5b80f72 B15b-13)
			m, err = scanMember(tx.QueryRow(ctx, `UPDATE store_members SET status='active', expires_at=NULL,
				name = CASE WHEN name = '' THEN $4 ELSE name END, updated_at=now()
				WHERE id = (SELECT id FROM store_members WHERE branch_id=$1 AND brand_id=$2 AND phone=$3 AND status='temp'
					ORDER BY member_no LIMIT 1 FOR UPDATE)
				RETURNING `+memberCols, b.ID, br.ID, phone, name))
			if err != nil && err != ErrNotFound {
				return err
			}
			if m != nil {
				if err := audit(ctx, tx, b.ID, 0, Actor{Type: "customer"}, "parcel.joined", map[string]any{"member": m.ID, "no": m.No, "held": true}); err != nil {
					return err
				}
			} else if m, err = scanMember(tx.QueryRow(ctx, `INSERT INTO store_members (branch_id, brand_id, member_no, status, phone, name, source)
				VALUES ($1, $2, (SELECT COALESCE(MAX(member_no), 0) + 1 FROM store_members WHERE brand_id=$2), 'active', $3, $4, 'parcel')
				RETURNING `+memberCols, b.ID, br.ID, phone, name)); err != nil {
				return err
			}
			if err := audit(ctx, tx, b.ID, 0, Actor{Type: "customer"}, "parcel.joined", map[string]any{"member": m.ID, "no": m.No}); err != nil {
				return err
			}
		}
		out, err = meOf(ctx, tx, b, br, m)
		return err
	})
	return out, err
}

// ParcelStoreBrief is one of the customer's parcel stores, for "my parcels".
type ParcelStoreBrief struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Mark string `json:"mark"`
	// Counts of the customer's parcels there by status, and their open shipments.
	Counts    map[string]int `json:"counts"`
	Shipments int            `json:"shipments"`
}

// MyParcelStores lists the parcel stores the customer joined.
func (a *App) MyParcelStores(ctx context.Context, phone string) ([]*ParcelStoreBrief, error) {
	out := []*ParcelStoreBrief{}
	if phone == "" {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, CASE WHEN br.is_main THEN b.slug ELSE br.slug END,
			CASE WHEN br.is_main THEN b.name ELSE br.name END,
			COALESCE((SELECT jsonb_object_agg(s, n) FROM (SELECT p.status s, count(*) n FROM parcels p
				WHERE p.member_id = m.id GROUP BY p.status) x), '{}'),
			(SELECT count(*) FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
				WHERE s.member_id = m.id AND o.acceptance_status = 'accepted' AND o.fulfillment_status NOT IN ('delivered', 'picked_up'))
		FROM store_members m JOIN brands br ON br.id = m.brand_id JOIN branches b ON b.id = m.branch_id
		WHERE m.phone=$1 AND m.status='active' AND b.deleted_at IS NULL AND 'parcel' = ANY (b.service_modes)
			AND (m.source = 'parcel' OR EXISTS (SELECT 1 FROM parcels p WHERE p.member_id = m.id))
		ORDER BY m.created_at`, phone)
	if err != nil {
		return nil, err
	}
	var ids []int64
	byID := map[int64]*ParcelStoreBrief{}
	for rows.Next() {
		s := &ParcelStoreBrief{}
		var id int64
		if err := rows.Scan(&id, &s.Slug, &s.Name, &s.Counts, &s.Shipments); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
		byID[id] = s
		out = append(out, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	marks, err := marksOf(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for id, s := range byID {
		s.Mark = marks[id]
	}
	return out, nil
}

// ---- parcels ----

// ParcelView is a parcel as its customer or the store sees it.
type ParcelView struct {
	ID            int64      `json:"id"`
	WarehouseID   int64      `json:"warehouse_id"`
	WarehouseName string     `json:"warehouse_name"`
	Courier       string     `json:"courier"`
	Tracking      string     `json:"tracking"`
	Status        string     `json:"status"`
	Problem       string     `json:"problem"`
	ProblemNote   string     `json:"problem_note"`
	Goods         string     `json:"goods"`
	GoodsEn       string     `json:"goods_en"`
	Qty           int        `json:"qty"`
	GoodsType     string     `json:"goods_type"`
	ValueCny      int64      `json:"value_cny"`
	Note          string     `json:"note"`
	WantPhoto     bool       `json:"want_photo"`
	ForecastAt    *time.Time `json:"forecast_at"`
	StoredAt      *time.Time `json:"stored_at"`
	WeightG       *int64     `json:"weight_g"`
	L             *int       `json:"l"`
	W             *int       `json:"w"`
	H             *int       `json:"h"`
	// Days it has been in the warehouse (on the warehouse's clock) and the
	// free days left (negative: days past them), while it is stored.
	Days     *int `json:"days"`
	FreeLeft *int `json:"free_left"`
	// The shipment it is packed in.
	ShipmentID *int64           `json:"shipment_id"`
	ShipmentNo string           `json:"shipment_no"`
	Photos     []ParcelPhotoRef `json:"photos"`
	// PhotoLink is a photo a partner warehouse keeps on its own site
	// (imported from its sheet, 第四批 §19).
	PhotoLink string `json:"photo_link,omitempty"`
	// For the store only: where it is shelved, whose it is, a claim waiting.
	Shelf         string     `json:"shelf,omitempty"`
	MemberID      *int64     `json:"member_id,omitempty"`
	Mark          string     `json:"mark,omitempty"`
	CustomerName  string     `json:"customer_name,omitempty"`
	CustomerPhone string     `json:"customer_phone,omitempty"`
	ClaimMark     string     `json:"claim_mark,omitempty"`
	ClaimAt       *time.Time `json:"claim_at,omitempty"`
	// DecideBy is when the store's default comes to a problem parcel its
	// customer did not decide on (§4.9).
	DecideBy    *time.Time `json:"decide_by,omitempty"`
	timezone    string
	claimMember *int64
}

// ParcelPhotoRef is a photo of a parcel or a box.
type ParcelPhotoRef struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
}

const parcelCols = `p.id, COALESCE(p.warehouse_id, 0), COALESCE(w.name, ''), p.courier, p.tracking, p.status, p.problem,
	p.problem_note, p.goods, p.goods_en, p.qty, p.goods_type, p.value_cny, p.note, p.want_photo, p.forecast_at, p.stored_at,
	p.weight_g, p.l, p.w, p.h, p.shipment_id, COALESCE((SELECT o.public_no FROM orders o WHERE o.id = p.shipment_id), ''),
	p.shelf, p.member_id, COALESCE(m.name, ''), COALESCE(m.phone, ''), p.claim_member_id, p.claim_at, COALESCE(w.timezone, 'Asia/Shanghai'),
	CASE WHEN p.status = 'problem' THEN p.problem_at + interval '7 days' END, p.photo_link` // problemDays

const parcelFrom = ` FROM parcels p LEFT JOIN parcel_warehouses w ON w.id = p.warehouse_id LEFT JOIN store_members m ON m.id = p.member_id`

// queryParcels reads parcels with their photos, marks and free days.
func queryParcels(ctx context.Context, q Querier, branchID int64, where string, args ...any) ([]*ParcelView, error) {
	rows, err := q.Query(ctx, `SELECT `+parcelCols+parcelFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []*ParcelView{}
	byID := map[int64]*ParcelView{}
	var ids, members []int64
	for rows.Next() {
		p := &ParcelView{Photos: []ParcelPhotoRef{}}
		if err := rows.Scan(&p.ID, &p.WarehouseID, &p.WarehouseName, &p.Courier, &p.Tracking, &p.Status, &p.Problem,
			&p.ProblemNote, &p.Goods, &p.GoodsEn, &p.Qty, &p.GoodsType, &p.ValueCny, &p.Note, &p.WantPhoto, &p.ForecastAt,
			&p.StoredAt, &p.WeightG, &p.L, &p.W, &p.H, &p.ShipmentID, &p.ShipmentNo, &p.Shelf, &p.MemberID, &p.CustomerName,
			&p.CustomerPhone, &p.claimMember, &p.ClaimAt, &p.timezone, &p.DecideBy, &p.PhotoLink); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
		byID[p.ID] = p
		ids = append(ids, p.ID)
		if p.MemberID != nil {
			members = append(members, *p.MemberID)
		}
		if p.claimMember != nil {
			members = append(members, *p.claimMember)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	marks, err := marksOf(ctx, q, members)
	if err != nil {
		return nil, err
	}
	set, err := parcelSettings(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for _, p := range out {
		if p.MemberID != nil {
			p.Mark = marks[*p.MemberID]
		}
		if p.claimMember != nil {
			p.ClaimMark = marks[*p.claimMember]
		}
		if p.StoredAt != nil && (p.Status == "stored" || p.Status == "problem") {
			d := pricing.StorageDays([]int{storedDays(p.timezone, *p.StoredAt, now)}, 0)
			left := set.FreeDays - d
			p.Days, p.FreeLeft = &d, &left
		}
	}
	prow, err := q.Query(ctx, `SELECT id, parcel_id, kind FROM parcel_photos WHERE parcel_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer prow.Close()
	for prow.Next() {
		var ph ParcelPhotoRef
		var pid int64
		if err := prow.Scan(&ph.ID, &pid, &ph.Kind); err != nil {
			return nil, err
		}
		byID[pid].Photos = append(byID[pid].Photos, ph)
	}
	return out, prow.Err()
}

// storedDays is the calendar days from stored to now on the warehouse's clock (JY7).
func storedDays(tz string, stored, now time.Time) int {
	return int(warehouseDay(tz, now).Sub(warehouseDay(tz, stored)).Hours() / 24)
}

// forCustomer leaves out what only the store sees, the photos the customer
// may not open among it: the screenshot someone sent to claim the parcel is
// the store's (CustomerParcelPhoto), and listed it told that someone else
// had claimed it (review 5b80f72 B15b-16).
func (p *ParcelView) forCustomer() *ParcelView {
	p.Shelf, p.MemberID, p.CustomerName, p.CustomerPhone, p.ClaimMark, p.ClaimAt = "", nil, "", "", "", nil
	p.Photos = slices.DeleteFunc(p.Photos, func(f ParcelPhotoRef) bool { return f.Kind == "claim" })
	return p
}

// ParcelMine is a customer's parcels at a store and what they need to ask
// for packing.
type ParcelMine struct {
	Store   *ParcelStoreInfo `json:"store"`
	Parcels []*ParcelView    `json:"parcels"`
}

// MyParcels is the customer's parcels at the store (§4.5), the latest first.
func (a *App) MyParcels(ctx context.Context, slug, try, phone string) (*ParcelMine, error) {
	info, err := a.ParcelStore(ctx, slug, try, phone)
	if err != nil {
		return nil, err
	}
	if info.Me == nil {
		return nil, Err(http.StatusConflict, "NOT_JOINED", "join the store first")
	}
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	out := &ParcelMine{Store: info}
	if out.Parcels, err = queryParcels(ctx, a.DB, b.ID, `p.member_id=$1 AND (p.status NOT IN ('shipped', 'returned', 'disposed')
		OR p.updated_at > now() - interval '90 days') ORDER BY COALESCE(p.stored_at, p.forecast_at) DESC, p.id DESC LIMIT 300`,
		info.Me.memberID); err != nil {
		return nil, err
	}
	for _, p := range out.Parcels {
		p.forCustomer()
	}
	return out, nil
}

// ForecastInput is a parcel the customer says is coming (§4.4).
type ForecastInput struct {
	Tracking  string `json:"tracking"`
	Courier   string `json:"courier"`
	Goods     string `json:"goods"`
	Qty       int    `json:"qty"`
	GoodsType string `json:"goods_type"`
	ValueCny  int64  `json:"value_cny"`
	Note      string `json:"note"`
	WantPhoto bool   `json:"want_photo"`
}

var trackingRe = regexp.MustCompile(`^[A-Za-z0-9-]{6,40}$`)

func cleanTracking(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "\t", "").Replace(strings.TrimSpace(s)))
}

func (in *ForecastInput) clean() error {
	in.Tracking, in.Courier = cleanTracking(in.Tracking), strings.TrimSpace(in.Courier)
	in.Goods, in.Note = strings.TrimSpace(in.Goods), strings.TrimSpace(in.Note)
	if in.Qty == 0 {
		in.Qty = 1
	}
	if in.GoodsType == "" {
		in.GoodsType = "general"
	}
	switch {
	case !trackingRe.MatchString(in.Tracking):
		return Err(http.StatusUnprocessableEntity, "BAD_TRACKING", "a tracking number is 6 to 40 letters and digits")
	case len([]rune(in.Courier)) > 30 || len([]rune(in.Goods)) > 60 || len([]rune(in.Note)) > 200:
		return ErrValidation("text too long")
	case in.Qty < 1 || in.Qty > 9999 || in.ValueCny < 0 || in.ValueCny > 10_000_000_000:
		return ErrValidation("invalid quantity or value")
	case !slices.Contains(parcelGoods, in.GoodsType):
		return ErrValidation("invalid kind of goods")
	}
	return nil
}

// courierOf guesses the courier from a tracking number (§4.4); "" when it cannot tell.
func courierOf(tracking string) string {
	t := strings.ToUpper(tracking)
	switch {
	case strings.HasPrefix(t, "SF"):
		return "顺丰"
	case strings.HasPrefix(t, "JT"):
		return "极兔"
	case strings.HasPrefix(t, "YT"):
		return "圆通"
	case strings.HasPrefix(t, "JD"):
		return "京东"
	case strings.HasPrefix(t, "DPK"):
		return "德邦"
	case strings.HasPrefix(t, "75") || strings.HasPrefix(t, "78"):
		return "中通"
	case strings.HasPrefix(t, "77"):
		return "申通"
	case strings.HasPrefix(t, "43") || strings.HasPrefix(t, "31"):
		return "韵达"
	case strings.HasPrefix(t, "98"):
		return "邮政"
	}
	return ""
}

// Forecast tells the store parcels are coming (§4.4). A number the store
// has already taken in for nobody is not claimed this way (认领 is).
func (a *App) Forecast(ctx context.Context, slug, try, phone string, in []ForecastInput) ([]*ParcelView, error) {
	if len(in) == 0 || len(in) > 50 {
		return nil, ErrValidation("forecast 1 to 50 parcels at a time")
	}
	seen := map[string]bool{}
	for i := range in {
		if err := in[i].clean(); err != nil {
			return nil, err
		}
		if seen[in[i].Tracking] {
			return nil, ErrValidation("the same tracking number twice")
		}
		seen[in[i].Tracking] = true
		if in[i].Courier == "" {
			in[i].Courier = courierOf(in[i].Tracking)
		}
	}
	var out []*ParcelView
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil {
			return err
		}
		if m == nil {
			return Err(http.StatusConflict, "NOT_JOINED", "join the store first")
		}
		// a member's parcels forecast and not in yet are a few hundred at
		// most: forecasting every number one can think of is not a way to
		// catch other people's parcels (docs/SECURITY_REVIEW_NEW_MODULES.md R14)
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM parcels WHERE member_id=$1 AND status='forecast'`, m.ID).Scan(&waiting); err != nil {
			return err
		}
		if waiting+len(in) > maxForecastWaiting {
			return Err(http.StatusConflict, "TOO_MANY_FORECASTS", "you have many parcels forecast that are not in yet")
		}
		var ids []int64
		for _, f := range in {
			var id int64
			var owner *int64
			var status string
			err := tx.QueryRow(ctx, `SELECT id, member_id, status FROM parcels WHERE branch_id=$1 AND tracking=$2 FOR UPDATE`,
				b.ID, f.Tracking).Scan(&id, &owner, &status)
			switch {
			case isNoRows(err):
				if err := tx.QueryRow(ctx, `INSERT INTO parcels (branch_id, member_id, courier, tracking, status, goods, qty,
					goods_type, value_cny, note, want_photo, forecast_at) VALUES ($1,$2,$3,$4,'forecast',$5,$6,$7,$8,$9,$10,now())
					RETURNING id`, b.ID, m.ID, f.Courier, f.Tracking, f.Goods, f.Qty, f.GoodsType, f.ValueCny, f.Note, f.WantPhoto).Scan(&id); err != nil {
					return err
				}
				if err := parcelEvent(ctx, tx, b.ID, "parcel", id, "forecast", "", Actor{Type: "customer"}); err != nil {
					return err
				}
			case err != nil:
				return err
			case owner != nil && *owner == m.ID:
				// theirs already: what they say about it now
				// the kind of goods is the warehouse's once the parcel is in
				// (R16): lines and packing go by it
				tag, err := tx.Exec(ctx, `UPDATE parcels SET goods=$2, qty=$3,
					goods_type = CASE WHEN status = 'forecast' THEN $4 ELSE goods_type END, value_cny=$5, note=$6,
					want_photo=$7, courier=COALESCE(NULLIF($8, ''), courier), updated_at=now() WHERE id=$1 AND status IN ('forecast', 'stored', 'problem')`,
					id, f.Goods, f.Qty, f.GoodsType, f.ValueCny, f.Note, f.WantPhoto, f.Courier)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					// packed or sent: what it holds is settled (review 5b80f72 B15b-17)
					return ErrInvalidState("parcel " + f.Tracking + " is packed or sent already")
				}
			default:
				// one answer whether someone forecast it or it came in without
				// a name, so trying numbers tells nobody which were forecast
				// (R14)
				return errParcelTaken
			}
			ids = append(ids, id)
		}
		if out, err = queryParcels(ctx, tx, b.ID, `p.id = ANY($1) ORDER BY p.id`, ids); err != nil {
			return err
		}
		for _, p := range out {
			p.forCustomer()
		}
		return notify(ctx, tx, Event{BranchID: b.ID})
	})
	return out, err
}

// maxForecastWaiting is the most parcels a member has forecast and not in yet.
const maxForecastWaiting = 200

var errParcelTaken = Err(http.StatusConflict, "PARCEL_TAKEN",
	"this tracking number cannot be forecast; if the parcel is yours and at the warehouse already, claim it under \"claim a parcel\"")

// EditMyParcel changes what the customer said about one of their parcels
// before it is packed: its goods, value and the opened-box photo.
func (a *App) EditMyParcel(ctx context.Context, slug, try, phone string, parcelID int64, in ForecastInput) (*ParcelView, error) {
	var out *ParcelView
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil || m == nil {
			return firstErr(err, ErrNotFound)
		}
		var tracking string
		if err := tx.QueryRow(ctx, `SELECT tracking FROM parcels WHERE id=$1 AND member_id=$2`, parcelID, m.ID).Scan(&tracking); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		in.Tracking = tracking
		if err := in.clean(); err != nil {
			return err
		}
		// what kind of goods it is is the warehouse's to say once the parcel
		// is in: the lines it may go by and the packing follow it, so the
		// customer cannot turn a battery into general goods
		// (docs/SECURITY_REVIEW_NEW_MODULES.md R16)
		tag, err := tx.Exec(ctx, `UPDATE parcels SET goods=$2, qty=$3, goods_type = CASE WHEN status = 'forecast' THEN $4 ELSE goods_type END,
			value_cny=$5, note=$6, want_photo=$7, updated_at=now() WHERE id=$1 AND status IN ('forecast', 'stored', 'problem')`, parcelID, in.Goods, in.Qty, in.GoodsType,
			in.ValueCny, in.Note, in.WantPhoto)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("the parcel is packed already")
		}
		list, err := queryParcels(ctx, tx, b.ID, `p.id=$1`, parcelID)
		if err != nil {
			return err
		}
		out = list[0].forCustomer()
		return nil
	})
	return out, err
}

// DeleteForecast takes back a forecast for a parcel not yet at the warehouse.
func (a *App) DeleteForecast(ctx context.Context, slug, try, phone string, parcelID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil || m == nil {
			return firstErr(err, ErrNotFound)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM parcels WHERE id=$1 AND member_id=$2 AND status='forecast'`, parcelID, m.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("only a parcel not yet at the warehouse can be taken back")
		}
		return nil
	})
}

// UnknownParcel is a parcel the warehouse could not tell whose it is, as
// customers see it to claim it (§4.9): never the label, which has other
// people's numbers, only the last four of its tracking number.
type UnknownParcel struct {
	ID       int64     `json:"id"`
	StoredAt time.Time `json:"stored_at"`
	Courier  string    `json:"courier"`
	Last4    string    `json:"last4"`
	WeightG  int64     `json:"weight_g"`
	// Claimed: someone asked for it already and the store is checking.
	Claimed bool `json:"claimed"`
}

// UnknownParcels lists the store's parcels without a name: when they came,
// the courier, the last four of the number and the weight. No photos: the
// outside of a parcel mostly shows its label, with someone's name, phone,
// address and the whole tracking number a claim is proved by; the photos
// are the store's (docs/SECURITY_DESIGN.md SEC-4, Q19).
func (a *App) UnknownParcels(ctx context.Context, slug, try string) ([]*UnknownParcel, error) {
	b, _, err := a.parcelStore(ctx, a.DB, slug, try)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT p.id, p.stored_at, p.courier, right(p.tracking, 4), COALESCE(p.weight_g, 0), p.claim_member_id IS NOT NULL
		FROM parcels p WHERE p.branch_id=$1 AND p.member_id IS NULL AND p.status IN ('stored', 'problem')
		ORDER BY p.stored_at DESC LIMIT 200`, b.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*UnknownParcel{}
	for rows.Next() {
		u := &UnknownParcel{}
		if err := rows.Scan(&u.ID, &u.StoredAt, &u.Courier, &u.Last4, &u.WeightG, &u.Claimed); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ClaimParcel asks the store for a parcel without a name: the customer must
// know its whole tracking number, and may add a photo of their order; the
// store checks and gives it to them (Q22).
func (a *App) ClaimParcel(ctx context.Context, slug, try, phone string, parcelID int64, tracking string, photo *Upload) error {
	tracking = cleanTracking(tracking)
	var branchID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		branchID = b.ID
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil {
			return err
		}
		if m == nil {
			return Err(http.StatusConflict, "NOT_JOINED", "join the store first")
		}
		var real string
		var claimed *int64
		if err := tx.QueryRow(ctx, `SELECT tracking, claim_member_id FROM parcels WHERE id=$1 AND branch_id=$2 AND member_id IS NULL
			AND status IN ('stored', 'problem') FOR UPDATE`, parcelID, b.ID).Scan(&real, &claimed); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if real != tracking {
			return Err(http.StatusUnprocessableEntity, "TRACKING_MISMATCH", "the tracking number does not match this parcel")
		}
		if claimed != nil && *claimed != m.ID {
			return Err(http.StatusConflict, "CLAIMED", "someone else asked for this parcel already: contact the store")
		}
		if _, err := tx.Exec(ctx, `UPDATE parcels SET claim_member_id=$2, claim_at=now(), updated_at=now() WHERE id=$1`, parcelID, m.ID); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, b.ID, "parcel", parcelID, "note", "claimed", Actor{Type: "customer"}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID})
	})
	if err != nil || photo == nil {
		return err
	}
	return a.claimPhoto(ctx, branchID, parcelID, *photo)
}

// claimPhoto keeps the screenshot of the claim being checked: one, the
// latest, apart from the store's 8 photos of the parcel, so asking again
// and again does not fill them (docs/SECURITY_REVIEW_NEW_MODULES.md R21).
func (a *App) claimPhoto(ctx context.Context, branchID, parcelID int64, up Upload) error {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	f, err := a.placePhoto(ctx, "parcel_claim", branchID, up)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM parcel_photos WHERE parcel_id=$1 AND branch_id=$2 AND kind='claim'`, parcelID, branchID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO parcel_photos (branch_id, parcel_id, kind, image, object, small, small_object) VALUES ($1,$2,'claim',$3,$4,$5,$6)`,
			branchID, parcelID, f.Data, f.Object, f.Small, f.SmallObject)
		return err
	})
}

// ParcelEstimate is what a line would cost for the chosen parcels, by their
// weights at the warehouse (§4.6): the boxes are not packed yet, so the
// sizes are not known.
type ParcelEstimate struct {
	LineID  int64 `json:"line_id"`
	ChargeG int64 `json:"charge_g"`
	Freight int64 `json:"freight"`
	// Surcharge is the line's fee for a box over its weight (JY6), the
	// parcels estimated as one box, as the comparison of stores counts it.
	Surcharge int64 `json:"surcharge"`
	Fixed     int64 `json:"fixed"`
	Storage   int64 `json:"storage"`
	Total     int64 `json:"total"`
	Takes     bool  `json:"takes"` // the line takes every kind of goods chosen
	// Problem says why the line cannot be chosen: other_warehouse, too_large
	// (cannot be priced), too_big (a parcel alone is over what the line takes
	// in one box).
	Problem string `json:"problem,omitempty"`
}

// EstimateParcels prices the customer's chosen parcels on each line.
func (a *App) EstimateParcels(ctx context.Context, slug, try, phone string, parcelIDs []int64) ([]ParcelEstimate, error) {
	b, br, err := a.parcelStore(ctx, a.DB, slug, try)
	if err != nil {
		return nil, err
	}
	m, err := parcelMember(ctx, a.DB, b, br, phone)
	if err != nil || m == nil {
		return nil, firstErr(err, Err(http.StatusConflict, "NOT_JOINED", "join the store first"))
	}
	ps, err := queryParcels(ctx, a.DB, b.ID, `p.id = ANY($1) AND p.member_id=$2 AND p.status='stored' ORDER BY p.id`, parcelIDs, m.ID)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 || len(ps) != len(slices.Compact(slices.Sorted(slices.Values(parcelIDs)))) {
		return nil, ErrValidation("choose parcels that are at the warehouse")
	}
	set, err := parcelSettings(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	lines, err := linesOf(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	lv, err := memberLevel(ctx, a.DB, &set, m.ID)
	if err != nil {
		return nil, err
	}
	out := []ParcelEstimate{}
	for _, l := range lines {
		e := ParcelEstimate{LineID: l.ID, Takes: true}
		var weight, heaviest int64
		var days []int
		for _, p := range ps {
			weight += *p.WeightG
			heaviest = max(heaviest, *p.WeightG)
			if !slices.Contains(l.Goods, p.GoodsType) {
				e.Takes = false
			}
			if p.WarehouseID != l.WarehouseID {
				e.Takes, e.Problem = false, "other_warehouse"
			}
			if p.Days != nil {
				days = append(days, *p.Days)
			}
		}
		r, err := pricing.Freight(l.Plan, []pricing.Box{{WeightG: weight, L: 1, W: 1, H: 1}})
		if err != nil {
			e.Problem = "too_large"
		} else {
			// the surcharge counts too, as the comparison and the reference prices
			// count it for the same weight (review 5b80f72 B15b-14)
			e.ChargeG, e.Freight, e.Surcharge = r.ChargeG, r.Freight, r.Surcharge
			if lv != nil {
				// the member's level's price (JY13)
				if e.Freight, err = pricing.LevelFreight(r.Freight, lv.RateBP); err != nil {
					return nil, err
				}
			}
		}
		// a parcel heavier alone than the line takes in a box cannot go on it
		// however it is packed (the weights together may yet go in several boxes)
		if e.Problem == "" && l.Plan.MaxG > 0 && heaviest > l.Plan.MaxG {
			e.Problem = "too_big"
		}
		e.Fixed = l.FixedFee
		e.Storage = int64(pricing.StorageDays(days, set.FreeDays)) * set.PerDay
		e.Total = e.Freight + e.Surcharge + e.Fixed + e.Storage
		out = append(out, e)
	}
	return out, nil
}

// parcelEvent writes a step of a parcel ("parcel"), a shipment ("order") or
// a batch ("batch") on its way.
func parcelEvent(ctx context.Context, tx pgx.Tx, branchID int64, on string, id int64, node, note string, actor Actor) error {
	var by *int64
	if actor.Type == "staff" && actor.ID != 0 {
		by = &actor.ID
	}
	col := map[string]string{"parcel": "parcel_id", "order": "order_id", "batch": "batch_id"}[on]
	_, err := tx.Exec(ctx, `INSERT INTO parcel_events (branch_id, `+col+`, node, note, created_by) VALUES ($1,$2,$3,$4,$5)`,
		branchID, id, node, note, by)
	return err
}
