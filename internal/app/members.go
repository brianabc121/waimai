package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Orders the store places for a customer who sent their order over WeChat,
// LINE, WhatsApp or the phone, and the store's own members those orders are
// kept against (docs/MANUAL_ORDER_DESIGN.md).

// memberHold is how long a number taken with "new member" stays reserved
// while nobody fills it in or orders for it.
const memberHold = time.Hour

// OrderSources are where a customer asked the store for the order.
var OrderSources = []string{"wechat", "line", "whatsapp", "phone", "other"}

type Member struct {
	ID int64 `json:"id"`
	// BrandID is the brand the member belongs to: members are kept per brand
	// (docs/MULTI_BRAND_DESIGN.md §8).
	BrandID     int64  `json:"brand_id"`
	No          int    `json:"no"`
	Status      string `json:"status"`
	Phone       string `json:"phone"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Contact     string `json:"contact"`
	AddressLine string `json:"address_line"`
	AddressUnit string `json:"address_unit"`
	AddressNote string `json:"address_note"`
	// PlaceName: the leading part of AddressLine that names the place; PlaceID: Google's id of it.
	PlaceName string     `json:"place_name"`
	PlaceID   string     `json:"place_id"`
	Lat       *float64   `json:"lat"`
	Lng       *float64   `json:"lng"`
	Note      string     `json:"note"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
	// PinSource says who put the pin of the address where it is (see PinSources).
	PinSource string `json:"pin_source"`
	// Stats is only filled in when one member is looked up.
	Stats *MemberStats `json:"stats,omitempty"`
	// Lv is the level on the platform of the customer account with this
	// number, as stores see it (0: no account, or none to show; docs/USER_LEVEL_DESIGN.md
	// §10). Only filled in when one member is looked up.
	Lv int `json:"lv,omitempty"`
}

// MemberStats counts the orders of a member, and of the same phone number at
// this store: this week, this month (on the store's clock) and the last three
// months.
type MemberStats struct {
	Week      int        `json:"week"`
	Month     int        `json:"month"`
	Quarter   int        `json:"quarter"`
	Orders    int        `json:"orders"`
	Spent     int64      `json:"spent"`
	LastAt    *time.Time `json:"last_at"`
	Favorites []string   `json:"favorites"`
	// Failed: the deliveries of the member or the phone that failed through
	// their fault in the last 30 days, at every store of the merchant
	// (docs/DELIVERY_FAIL_DESIGN.md §4.6, Q9); nil none.
	Failed *FailRecord `json:"failed,omitempty"`
}

// MemberInput is what staff fill in. No is the member number; 0 takes a new one.
type MemberInput struct {
	No          int      `json:"no"`
	Phone       string   `json:"phone"`
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	Contact     string   `json:"contact"`
	AddressLine string   `json:"address_line"`
	AddressUnit string   `json:"address_unit"`
	AddressNote string   `json:"address_note"`
	PlaceName   string   `json:"place_name"`
	PlaceID     string   `json:"place_id"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
	Note        string   `json:"note"`
	// PinSource: who put the pin where it is (PinSources); '' without a pin.
	PinSource string `json:"pin_source"`
}

// PinSources are who can have put an address's pin where it is
// (docs/MANUAL_ADDRESS_DESIGN.md 14.1): an address this phone had before, a
// place of the address book, one the store delivered to before, a Google
// suggestion, a location the customer sent (pasted in, or a card in the
// chat), staff on the map, and where the rider was at the door; "compound":
// the pin of a compound used for a building of it (ADDRESS_UNIT_DESIGN.md §20).
var PinSources = []string{"mine", "book", "store", "google", "paste", "chat", "staff", "rider", "compound"}

const memberCols = `id, brand_id, member_no, status, phone, name, source, contact, address_line, address_unit, address_note,
	lat, lng, note, expires_at, created_at, place_name, place_id, pin_source`

func scanMember(row interface{ Scan(...any) error }) (*Member, error) {
	m := &Member{}
	err := row.Scan(&m.ID, &m.BrandID, &m.No, &m.Status, &m.Phone, &m.Name, &m.Source, &m.Contact, &m.AddressLine,
		&m.AddressUnit, &m.AddressNote, &m.Lat, &m.Lng, &m.Note, &m.ExpiresAt, &m.CreatedAt, &m.PlaceName, &m.PlaceID, &m.PinSource)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// A live member: active, or a temporary one still within its hour.
const liveMember = `(status = 'active' OR expires_at > now())`

// cleanMember tidies a member's details staff typed at a store.
func (a *App) cleanMember(ctx context.Context, q Querier, branchID int64, in *MemberInput, delivery bool) error {
	cc, err := storeCountry(ctx, q, branchID)
	if err != nil {
		return err
	}
	return in.clean(delivery, cc)
}

// clean tidies what staff typed. country is the store's: a number written
// without its code is one of there, and every number is kept as E.164, so the
// same customer typed "0966 802 9171" or "+63 966-802-9171" is one member,
// one wallet and one account (docs/PHONE_CHECK_DESIGN.md N1, N2).
func (in *MemberInput) clean(delivery bool, country string) error {
	p, err := phoneOf(in.Phone, country, phone.Contact)
	if err != nil {
		return err
	}
	in.Phone = p
	in.Name, in.Contact = strings.TrimSpace(in.Name), strings.TrimSpace(in.Contact)
	// a WhatsApp contact is a number (§5), kept whole like the phone: it
	// becomes the order's WhatsApp
	if in.Source == "whatsapp" && in.Contact != "" {
		w, err := phoneOf(in.Contact, country, phone.WhatsApp)
		if err != nil {
			return phoneField(err, "contact")
		}
		in.Contact = w
	}
	in.AddressLine, in.AddressUnit = strings.TrimSpace(in.AddressLine), strings.TrimSpace(in.AddressUnit)
	in.AddressNote, in.Note = strings.TrimSpace(in.AddressNote), strings.TrimSpace(in.Note)
	if in.No < 0 || in.No > 99999999 {
		return ErrValidation("invalid member number")
	}
	known := false
	for _, s := range OrderSources {
		known = known || s == in.Source
	}
	if !known {
		return Err(http.StatusUnprocessableEntity, "SOURCE_REQUIRED", "choose where the customer asked from")
	}
	if delivery && in.AddressLine == "" {
		return Err(http.StatusUnprocessableEntity, "ADDRESS_REQUIRED", "an address is required for delivery")
	}
	if (in.Lat == nil) != (in.Lng == nil) || (in.Lat != nil && !validLatLng(LatLng{*in.Lat, *in.Lng})) {
		return ErrValidation("invalid coordinates")
	}
	if len([]rune(in.Name)) > 80 || len([]rune(in.Contact)) > 80 || len([]rune(in.AddressLine)) > 300 ||
		len([]rune(in.AddressUnit)) > 100 || len([]rune(in.AddressNote)) > 300 || len([]rune(in.Note)) > 300 {
		return ErrValidation("text too long")
	}
	if in.Lat == nil {
		in.PinSource = ""
	} else if !slices.Contains(PinSources, in.PinSource) {
		// a pin from before anyone said who put it there: staff did
		in.PinSource = "staff"
	}
	in.PlaceName, in.PlaceID, err = cleanPlace(in.AddressLine, in.PlaceName, in.PlaceID)
	return err
}

// recycleMembers removes temporary members nobody filled in within the hour,
// so that "new member" pressed by mistake does not leave numbers lying about.
func recycleMembers(ctx context.Context, q Querier, branchID int64) error {
	where := `status = 'temp' AND expires_at <= now()
		AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.member_id = store_members.id)`
	args := []any{}
	if branchID != 0 {
		where += ` AND branch_id = $1`
		args = append(args, branchID)
	}
	_, err := q.Exec(ctx, `DELETE FROM store_members WHERE `+where, args...)
	return err
}

// NewMember takes the store's next member number and holds it for an hour
// as a temporary member.
func (a *App) NewMember(ctx context.Context, branchID, brandID, staffID int64) (*Member, error) {
	var m *Member
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// One number at a time per store.
		if _, err := tx.Exec(ctx, `SELECT id FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		brandID, err := memberBrand(ctx, tx, branchID, brandID)
		if err != nil {
			return err
		}
		// a head office brand's outlets number in one list
		if err := lockMemberList(ctx, tx, brandID); err != nil {
			return err
		}
		if err := recycleMembers(ctx, tx, branchID); err != nil {
			return err
		}
		m, err = scanMember(tx.QueryRow(ctx, `INSERT INTO store_members (branch_id, brand_id, member_no, status, expires_at, created_by)
			VALUES ($1, $4, (SELECT COALESCE(MAX(member_no), 0) + 1 FROM store_members WHERE brand_id=$4), 'temp',
				now() + make_interval(secs => $2), NULLIF($3, 0))
			RETURNING `+memberCols, branchID, memberHold.Seconds(), staffID, brandID))
		return err
	})
	if err != nil {
		return nil, wrap("new member", err)
	}
	return m, nil
}

// SearchMembers finds live members of the store by number, phone or name.
func (a *App) SearchMembers(ctx context.Context, branchID, brandID int64, q string) ([]*Member, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []*Member{}, nil
	}
	brandID, err := memberBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(strings.TrimLeft(q, "0"))
	if n < 1 || n > 99999999 {
		n = 0 // a phone number, not a member number (which is an INT)
	}
	rows, err := a.DB.Query(ctx, `SELECT `+memberCols+` FROM store_members
		WHERE brand_id=$1 AND `+liveMember+` AND (
			lpad(member_no::text, greatest(6, length(member_no::text)), '0') LIKE $2 || '%' OR member_no = $3
			OR `+phoneHas("phone", "$4")+` OR name ILIKE '%' || $2 || '%')
		ORDER BY (member_no = $3) DESC, updated_at DESC LIMIT 10`, brandID, q, n, phoneSearch(q))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Member{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func onlyDigits(s string) string {
	if len(s) < 3 {
		return ""
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return s
}

// GetMember looks one member up by number, with their order counts.
func (a *App) GetMember(ctx context.Context, branchID, brandID int64, no int) (*Member, error) {
	brandID, err := memberBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	m, err := scanMember(a.DB.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members
		WHERE brand_id=$1 AND member_no=$2 AND `+liveMember, brandID, no))
	if err != nil {
		return nil, err
	}
	if m.Stats, err = memberStats(ctx, a.DB, branchID, m); err != nil {
		return nil, err
	}
	if m.Phone != "" {
		err = a.DB.QueryRow(ctx, `SELECT coalesce((SELECT customer_lv(c.id) FROM customers c WHERE c.phone = $1), 0)`, m.Phone).Scan(&m.Lv)
	}
	return m, err
}

func memberStats(ctx context.Context, q Querier, branchID int64, m *Member) (*MemberStats, error) {
	st := &MemberStats{Favorites: []string{}}
	// Orders of the member's own brand only: brands do not share members. A
	// head office brand's member's are those at every outlet of it (§9.1).
	outlets, err := memberOutlets(ctx, q, m.BrandID)
	if err != nil {
		return nil, err
	}
	const mine = `o.brand_id = ANY($1)
		AND (o.member_id=$2 OR ($3 <> '' AND o.customer_phone=$3))
		AND o.acceptance_status NOT IN ('rejected','cancelled')`
	err = q.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE o.created_at >= date_trunc('week', now() AT TIME ZONE b.timezone) AT TIME ZONE b.timezone),
			count(*) FILTER (WHERE o.created_at >= date_trunc('month', now() AT TIME ZONE b.timezone) AT TIME ZONE b.timezone),
			count(*) FILTER (WHERE o.created_at >= now() - interval '3 months'),
			count(*), COALESCE(sum(o.total) FILTER (WHERE o.currency = (SELECT currency FROM branches WHERE id = $4)), 0),
			max(o.created_at)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+mine, outlets, m.ID, m.Phone, branchID).
		Scan(&st.Week, &st.Month, &st.Quarter, &st.Orders, &st.Spent, &st.LastAt)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT i.name FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE `+mine+` AND i.void_reason = '' GROUP BY i.name ORDER BY sum(i.qty) DESC, max(o.created_at) DESC LIMIT 3`,
		outlets, m.ID, m.Phone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		st.Favorites = append(st.Favorites, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var merchantID int64
	if err := q.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&merchantID); err != nil {
		return nil, err
	}
	failed, err := failRecordOf(ctx, q, merchantID, m.ID, m.Phone, 0)
	if err != nil {
		return nil, err
	}
	if failed.N > 0 {
		st.Failed = failed
	}
	return st, nil
}

// SaveMember fills in a member's details: a temporary member becomes a
// member, and a number nobody has yet is created.
func (a *App) SaveMember(ctx context.Context, branchID, brandID, staffID int64, in MemberInput) (*Member, error) {
	if err := a.cleanMember(ctx, a.DB, branchID, &in, false); err != nil {
		return nil, err
	}
	var m *Member
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		m, err = upsertMember(ctx, tx, branchID, brandID, staffID, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// upsertMember saves what staff filled in against the member number: the
// member is created when the number is free (a new number when 0), and
// changed details replace the old ones.
func upsertMember(ctx context.Context, tx pgx.Tx, branchID, brandID, staffID int64, in MemberInput) (*Member, error) {
	if _, err := tx.Exec(ctx, `SELECT id FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
		return nil, err
	}
	brandID, err := memberBrand(ctx, tx, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := lockMemberList(ctx, tx, brandID); err != nil {
		return nil, err
	}
	if err := recycleMembers(ctx, tx, branchID); err != nil {
		return nil, err
	}
	if in.No == 0 {
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(member_no), 0) + 1 FROM store_members WHERE brand_id=$1`,
			brandID).Scan(&in.No); err != nil {
			return nil, err
		}
	}
	m, err := scanMember(tx.QueryRow(ctx, `INSERT INTO store_members (branch_id, member_no, status, phone, name, source,
			contact, address_line, address_unit, address_note, lat, lng, note, created_by, brand_id, place_name, place_id, pin_source)
		VALUES ($1,$2,'active',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NULLIF($13, 0),$14,$15,$16,$17)
		ON CONFLICT (brand_id, member_no) DO UPDATE SET status='active', expires_at=NULL, phone=EXCLUDED.phone,
			name=EXCLUDED.name, source=EXCLUDED.source, contact=EXCLUDED.contact,
			address_line=EXCLUDED.address_line, address_unit=EXCLUDED.address_unit,
			address_note=EXCLUDED.address_note, lat=EXCLUDED.lat, lng=EXCLUDED.lng, note=EXCLUDED.note,
			place_name=EXCLUDED.place_name, place_id=EXCLUDED.place_id, updated_at=now(),
			pin_source=`+keptPin("store_members")+`
		RETURNING `+memberCols, branchID, in.No, in.Phone, in.Name, in.Source, in.Contact, in.AddressLine,
		in.AddressUnit, in.AddressNote, in.Lat, in.Lng, in.Note, staffID, brandID, in.PlaceName, in.PlaceID, in.PinSource))
	if err != nil {
		return nil, err
	}
	if err := keepMemberAddress(ctx, tx, m, false); err != nil {
		return nil, err
	}
	return m, nil
}

// AddressHint is an address offered while staff type one in: one this
// phone number used before, one from the platform's address book (in the
// store's region), or one the store delivered to before.
// ---- the order ----

// StaffLine is a dish as staff put it in: OptionIDs may name an option more
// than once for more of it.
type StaffLine struct {
	ItemID    int64   `json:"item_id"`
	Qty       int     `json:"qty"`
	OptionIDs []int64 `json:"option_ids"`
	Note      string  `json:"note"`
	// NoteTagIDs are the chosen flavour notes.
	NoteTagIDs []int64 `json:"note_tag_ids"`
}

type StaffOrderInput struct {
	// BrandID is the brand the order is placed under; 0 is the store's main
	// brand. The member and the order number belong to it.
	BrandID     int64       `json:"brand_id"`
	Member      MemberInput `json:"member"`
	ServiceType string      `json:"service_type"`
	// ZoneID is the delivery area, for a store that picks areas from a list.
	ZoneID       *int64      `json:"zone_id"`
	Items        []StaffLine `json:"items"`
	ScheduledFor *time.Time  `json:"scheduled_for"`
	// DeliveryFee replaces the area's fee when set ("adjust delivery fee").
	DeliveryFee *int64 `json:"delivery_fee"`
	Note        string `json:"note"`
	// NoteTagIDs are the tags picked from the store's notes for the whole
	// order offered to orders staff take (整单备注, mode manual).
	NoteTagIDs []int64 `json:"note_tag_ids"`
	StaffNote  string  `json:"staff_note"`
	// Accept accepts the order at once, as it was taken by the store itself.
	Accept bool `json:"accept"`
	// ForceStock sells what sold out by its stock anyway (仍然卖,
	// docs/INVENTORY_DESIGN.md §7.3); the caller checked the permission.
	ForceStock bool `json:"force_stock"`
	// Adjust is the discount at checkout (docs/CHECKOUT_DISCOUNT_DESIGN.md §5);
	// the caller checked who may give it.
	Adjust *Adjust `json:"adjust"`
	// Pay is set when the customer already paid online; nil means cash on
	// delivery or at the counter.
	Pay *PayInput `json:"pay"`
	// ExpectedTotal is the amount the staff member saw; another amount means
	// prices or the discount changed meanwhile.
	ExpectedTotal *int64 `json:"expected_total"`
	// CashTender is what the customer says they will pay the rider with
	// (docs/CASH_CHANGE_DESIGN.md §5.3, Q13): a delivery paid at the door only.
	CashTender *int64 `json:"cash_tender"`
	// ChangeTo is how the customer wants the change of that note, as they
	// told the staff (cash, credit: into their balance at the store, notes:
	// the notes back and the rest into the balance; "" is cash): no code is
	// asked, the money goes to them, and they are told
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4, Q8).
	ChangeTo string `json:"change_to"`
	// Credit pays the order from the store balance of the customer whose
	// texted code it carries, as it is placed (付款时优先用余额 Q3,
	// docs/BALANCE_FIRST_DESIGN.md §4.6): as much as the balance holds, up to
	// the total; the rest is paid at the door or counter, so what the rider
	// collects is right from the start. CreditExpected is what the staff saw
	// it would pay. Not with Pay. The say-so is a texted code, a balance pay
	// code or the customer's standing yes (Auto, 第三批 Q7, Q8); a pay code or
	// Auto takes the member's number when it names none. When the customer
	// took back their standing yes the order is placed all the same, the
	// balance to pay once they say so (余额待确认, CreditNote
	// CREDIT_NO_CONSENT).
	Credit         *CreditVerify `json:"credit"`
	CreditExpected *int64        `json:"credit_expected"`
	// CreditLater places it with the balance to pay once the customer reads
	// out the code (余额待确认); Credit then names the code sent, if any.
	CreditLater bool `json:"credit_later"`
	// CreditPlan, on a quote only: how the balance the staff looked up is
	// to pay, so the quote says what it pays and what is left to collect
	// (Quote.Desk).
	CreditPlan *CreditPlan `json:"credit_plan"`
}

// CreditPlan is how the staff mean a customer's store balance to pay an
// order they are about to place: How is "now" (a texted code or a pay code),
// "auto" (the customer's standing yes, up to Cap an order) or "later"
// (余额待确认); Balance and Cap are what the desk's look showed (DeskBalance:
// every look is in the audit log, so a quote does not look again).
type CreditPlan struct {
	How     string `json:"how"`
	Balance int64  `json:"balance"`
	Cap     int64  `json:"cap"`
}

// DeskMoney is how a staff order about to be placed is paid, as the desk
// shows it and prints it for the customer: the page shows these numbers and
// works out none itself (PRICING_CHECK §5 point 6; review 21f1e0c F02-16:
// the page subtracted on its own, and "the rider collects ₱145.50" was not
// the ₱145.00 the rider takes where cash is rounded).
type DeskMoney struct {
	// CreditPays is what the balance pays as the order is placed;
	// CreditWanted what it is to pay once the customer's code comes (余额待确认)
	CreditPays   int64 `json:"credit_pays"`
	CreditWanted int64 `json:"credit_wanted"`
	// Collect is what is left to take, 0 for an order paid ahead; CashCollect
	// is it in cash, to the smallest unit of the country's money (LQ4): what
	// a rider takes at the door
	Collect     int64 `json:"collect"`
	CashCollect int64 `json:"cash_collect"`
	// the promotion's two parts as the desk's summary shows them: FeeDue is
	// the delivery fee less what the promotion takes off it, OtherDiscount
	// the rest of Totals.Discount
	FeeDue        int64 `json:"fee_due"`
	OtherDiscount int64 `json:"other_discount"`
}

// deskMoney works out DeskMoney for a quote of total.
func deskMoney(ctx context.Context, q Querier, branchID int64, quote *Quote, in StaffOrderInput) (*DeskMoney, error) {
	total := quote.Totals.Total
	d := &DeskMoney{FeeDue: quote.Totals.DeliveryFee - quote.DeliveryDiscount, OtherDiscount: quote.Totals.Discount - quote.DeliveryDiscount}
	if in.Pay != nil {
		return d, nil
	}
	if p := in.CreditPlan; p != nil {
		switch p.How {
		case "now":
			d.CreditPays = pricing.DeskCredit(total, p.Balance, 0)
		case "auto":
			d.CreditPays = pricing.DeskCredit(total, p.Balance, p.Cap)
		case "later":
			d.CreditWanted = pricing.DeskCredit(total, p.Balance, 0)
		default:
			return nil, ErrValidation("credit_plan.how is now, auto or later")
		}
	}
	d.Collect = total - d.CreditPays
	unit, mode, err := branchCashRule(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	d.CashCollect = d.Collect - pricing.CashRound(d.Collect, unit, mode)
	return d, nil
}

// HasAdjust says whether the order comes with a discount at checkout.
func (in *StaffOrderInput) HasAdjust() bool { return !in.Adjust.empty() }

// staffAdjust adds the discount at checkout to a staff quote. Staff orders use
// no coupons, so the store's discount is the promotion alone.
func staffAdjust(ctx context.Context, q Querier, b *Branch, quote *Quote, j *Adjust) error {
	if j.empty() {
		return nil
	}
	t := quote.Totals
	cfg := b.taxConfig()
	cfg.PackagingFee = t.PackagingFee
	in := moneyIn{Fees: cfg, Delivery: t.DeliveryFee, StaffBP: j.PercentBP}
	for i, l := range quote.Lines {
		in.Lines = append(in.Lines, pricing.Line{Key: strconv.Itoa(i), Amount: l.LineTotal})
	}
	if quote.promo != nil {
		in.Promo, in.PromoOff = quote.promo, promoOn(quote.promo.Kind, t.PromotionDiscount)
	}
	if quote.pr != nil {
		in.Dish, in.DishPromos = quote.pr.dishIn, quote.pr.dishPromos
	}
	if j.Mode != "" {
		in.Round = j
	}
	p, err := priceMoney(in)
	if err != nil {
		return err
	}
	quote.Totals, quote.pr = p.Totals, p
	quote.DishDiscounts = p.dishDiscounts()
	return nil
}

func (in *StaffOrderInput) quoteInput() QuoteInput {
	none := []int64{}
	qi := QuoteInput{ServiceType: in.ServiceType, ScheduledFor: in.ScheduledFor, CouponIDs: &none, ZoneID: in.ZoneID,
		Lat: in.Member.Lat, Lng: in.Member.Lng, feeOverride: in.DeliveryFee, BrandID: in.BrandID}
	for _, l := range in.Items {
		qi.Items = append(qi.Items, QuoteLineInput{ItemID: l.ItemID, Qty: l.Qty, OptionIDs: l.OptionIDs,
			Note: strings.TrimSpace(l.Note), NoteTagIDs: l.NoteTagIDs, repeat: true, force: in.ForceStock})
	}
	return qi
}

func (in *StaffOrderInput) check() error {
	if in.DeliveryFee != nil && (*in.DeliveryFee < 0 || *in.DeliveryFee > 100000000) {
		return ErrValidation("invalid delivery fee")
	}
	if in.Adjust != nil {
		if err := in.Adjust.validate(); err != nil {
			return err
		}
	}
	if in.Pay != nil && in.Pay.Type != "online" {
		return ErrValidation("only an online payment can be recorded when ordering")
	}
	if len([]rune(in.Note)) > 300 || len([]rune(in.StaffNote)) > 300 {
		return ErrValidation("text too long")
	}
	if (in.Credit != nil || in.CreditLater) && in.Pay != nil {
		return ErrValidation("the store balance pays first and the rest at the door or counter: not with a payment made online")
	}
	if c := in.Credit; c != nil && !in.CreditLater && !c.Auto && !validPayCode(c.PayCode) && (c.ID <= 0 || c.Code == "") {
		return ErrValidation("the code texted to the customer, their pay code or their standing yes is needed")
	}
	if c := in.Credit; c != nil && in.CreditLater && (c.Auto || c.PayCode != "") {
		return ErrValidation("an order placed before the customer says yes names only the code texted to them")
	}
	return nil
}

// StaffQuote prices what staff have put in so far. No coupons are used: the
// customer's wallet is theirs to spend when they order themselves.
func (a *App) StaffQuote(ctx context.Context, branchID int64, in StaffOrderInput) (*Quote, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	// the customer the order will be for, by the number as it will be kept
	q, err := computeQuote(ctx, a.DB, a.forCustomer(b), in.quoteInput(), lookupPhone(in.Member.Phone, b.CountryCode))
	if err != nil {
		return nil, err
	}
	if err := staffAdjust(ctx, a.DB, b, q, in.Adjust); err != nil {
		return nil, err
	}
	q.DeliveryDiscount = q.pr.Result.Totals.DeliveryDiscount
	if q.Desk, err = deskMoney(ctx, a.DB, branchID, q, in); err != nil {
		return nil, err
	}
	// whether the change of the note the customer pays the rider with may
	// go into their balance, for the desk's three buttons: the rule as the
	// rider gets it, without what the customer holds
	if q.ServiceType == "delivery" && in.Pay == nil {
		// a number an account can be kept under (changeCustomer)
		phone := lookupPhone(in.Member.Phone, b.CountryCode)
		if !strings.HasPrefix(phone, "+") {
			phone = ""
		}
		r, err := quoteChange(ctx, a.DB, branchID, phone)
		if err != nil {
			return nil, err
		}
		tc := &TenderChange{Rule: r}
		tc.ForRider()
		q.Change = tc.Rule
	}
	return q, nil
}

// StaffOrder is the answer to placing an order for a customer.
type StaffOrder struct {
	Order       *Order  `json:"order"`
	Member      *Member `json:"member"`
	AccessToken string  `json:"access_token"`
	// CreditNote is CREDIT_NO_CONSENT when the staff asked to use the
	// customer's standing yes and there is none any more: the order is
	// placed with the balance to come (docs/BALANCE_FIRST_DESIGN.md §8.2 B-S68).
	CreditNote string `json:"credit_note,omitempty"`
}

type staffPlaced struct {
	OrderID int64 `json:"order_id"`
}

// PlaceStaffOrder saves the member (creating or updating them) and places the
// order for them, in one transaction. The idempotency key makes a double
// press place one order.
func (a *App) PlaceStaffOrder(ctx context.Context, branchID int64, actor Actor, idemKey string, in StaffOrderInput) (*StaffOrder, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	if err := a.cleanMember(ctx, a.DB, branchID, &in.Member, in.ServiceType == "delivery"); err != nil {
		return nil, err
	}
	// the customer's code is looked at before the order is placed, in a
	// transaction of its own (code_gate.go)
	if in.Credit != nil && !in.CreditLater {
		v := *in.Credit
		if v.Phone == "" && v.GuestID == 0 {
			v.Phone = in.Member.Phone
		}
		if err := a.codeGate(ctx, &v, codeFor{purpose: "spend", branchID: branchID}); err != nil {
			return nil, err
		}
		in.Credit.look = v.look
	}
	var orderID, memberID int64
	var token string
	placed := false // this call placed it (not a retry of one placed)
	creditNote := ""
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		placed = false
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
		if err != nil {
			return err
		}
		brand, err := orderBrand(ctx, tx, b.ID, in.BrandID)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("staff-order:%d", b.ID)
		var rec staffPlaced
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &rec)
		if err != nil {
			return err
		}
		if replayed {
			var nonce []byte
			var mid *int64
			if err := tx.QueryRow(ctx, `SELECT token_nonce, member_id FROM orders WHERE id=$1`, rec.OrderID).Scan(&nonce, &mid); err != nil {
				return err
			}
			orderID, token = rec.OrderID, a.orderToken(nonce)
			if mid != nil {
				memberID = *mid
			}
			return nil
		}
		phone := in.Member.Phone
		cur, err := computeQuote(ctx, tx, a.forCustomer(b), in.quoteInput(), phone)
		if err != nil {
			return err
		}
		if err := staffAdjust(ctx, tx, b, cur, in.Adjust); err != nil {
			return err
		}
		if in.ExpectedTotal != nil && *in.ExpectedTotal != cur.Totals.Total {
			return ErrD(http.StatusConflict, "QUOTE_CHANGED", "the amount changed, please confirm it again",
				map[string]any{"total": cur.Totals.Total})
		}
		var payChannel *int64
		var payName string
		if in.Pay != nil {
			if payChannel, payName, err = resolvePay(ctx, tx, b.ID, *in.Pay); err != nil {
				return err
			}
		}
		orderTags, err := pickOrderNotes(ctx, tx, b, "manual", "", in.NoteTagIDs)
		if err != nil {
			return err
		}
		m, err := upsertMember(ctx, tx, b.ID, brand.ID, actor.ID, in.Member)
		if err != nil {
			return err
		}
		memberID = m.ID
		no, err := staffOrderNo(ctx, tx, b, brand, m.No)
		if err != nil {
			return err
		}
		publicNo := no.Public
		nonce := randomBytes(16)
		token = a.orderToken(nonce)
		payMethod := "cod"
		if cur.ServiceType == "pickup" {
			payMethod = "pay_at_pickup"
		}
		if payChannel != nil {
			payMethod = "prepaid"
		}
		var wechat, line, whatsapp string
		switch m.Source {
		case "wechat":
			wechat = m.Contact
		case "line":
			line = m.Contact
		case "whatsapp":
			whatsapp = keptPhone(m.Contact, "") // kept whole since §5; one kept before, if it reads as one
		}
		addrLine, addrUnit, addrNote := m.AddressLine, m.AddressUnit, m.AddressNote
		placeName, placeID := m.PlaceName, m.PlaceID
		var lat, lng *float64
		pinSource := ""
		if cur.ServiceType == "delivery" {
			lat, lng = m.Lat, m.Lng
			if lat != nil {
				pinSource = m.PinSource
			}
		} else {
			addrLine, addrUnit, addrNote, placeName, placeID = "", "", "", "", ""
		}
		if err := moneyEvent(ctx, tx, "placed", 0, actor); err != nil {
			return err
		}
		t := cur.Totals
		err = tx.QueryRow(ctx, `INSERT INTO orders (merchant_id, branch_id, public_no, access_token_hash, token_nonce, channel, service_type, customer_name, customer_phone, zone_id, zone_name,
			address_line, address_unit, address_note, note, currency, subtotal, packaging_fee, delivery_fee,
			service_charge, tax_amount, tax_inclusive, tax_rate_bp, discount, total, payment_method, accept_deadline,
			promotion_id, promotion_name, promotion_name_en, scheduled_for, release_at, dest_lat, dest_lng,
			zone_distance_m, contact_phone, contact_wechat, contact_line, contact_whatsapp,
			member_id, order_source, placed_by, staff_note, brand_id, brand_name, place_name, place_id, pin_source)
			VALUES ($1,$2,$3,$4,$5,'staff',$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,
				now() + make_interval(mins => $26), NULLIF($27, 0), $28, $29,
				$30::timestamptz, $30::timestamptz - make_interval(mins => $31), $32, $33, $34, $35, $36, $37, $38,
				$39, $40, NULLIF($41, 0), $42, $43, $44, $45, $46, $47)
			RETURNING id`,
			b.MerchantID, b.ID, publicNo, hashToken(token), nonce, cur.ServiceType, m.Name, phone,
			cur.ZoneID, cur.ZoneName, addrLine, addrUnit, addrNote, strings.TrimSpace(in.Note), b.Currency,
			t.Subtotal, t.PackagingFee, t.DeliveryFee, t.ServiceCharge, t.TaxAmount, t.TaxInclusive, t.TaxRateBP,
			t.Discount, t.Total, payMethod, b.AcceptTimeoutMinutes, t.PromotionID, t.PromotionName,
			t.PromotionNameEn, cur.ScheduledFor, b.PrepMinutes, lat, lng, cur.ZoneDistanceM,
			phone, wechat, line, whatsapp, m.ID, m.Source, actor.ID, strings.TrimSpace(in.StaffNote), brand.ID, brand.Name,
			placeName, placeID, pinSource).Scan(&orderID)
		if err != nil {
			return wrap("insert order", err)
		}
		if err := stampOrder(ctx, tx, orderID, no, ""); err != nil {
			return err
		}
		if err := addOrderNoteTags(ctx, tx, orderID, orderTags); err != nil {
			return err
		}
		// A customer with an account at the platform sees the order in "My orders".
		if _, err := tx.Exec(ctx, `UPDATE orders o SET customer_id = c.id FROM customers c WHERE o.id=$1 AND c.phone=$2`,
			orderID, phone); err != nil {
			return wrap("link customer", err)
		}
		if cur.ServiceType == "delivery" {
			if err := keepMemberAddress(ctx, tx, m, true); err != nil {
				return err
			}
			// A new address with a pin goes into the platform's address book.
			if err := rememberAddress(ctx, tx, b, m.AddressLine, m.AddressUnit, m.PlaceName, m.PlaceID, m.PinSource, lat, lng); err != nil {
				return err
			}
		}
		if t.PromotionID != 0 {
			if err := claimPromotion(ctx, tx, b.ID, t.PromotionID, orderID, phone, t.PromotionDiscount); err != nil {
				return err
			}
		}
		if !in.Adjust.empty() {
			if err := writeAdjusted(ctx, tx, orderID, t, in.Adjust.Reason, actor); err != nil {
				return err
			}
			if err := audit(ctx, tx, b.ID, orderID, actor, "order.adjusted", map[string]any{"adjust": in.Adjust,
				"total_after": t.Total, "staff_discount": t.StaffDiscount, "round_off": t.RoundOff}); err != nil {
				return err
			}
		}
		if payChannel != nil {
			// Paid before it left: the rider collects nothing.
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid', pay_type='online', pay_channel_id=$2,
				pay_method=$3, amount_received=total WHERE id=$1`, orderID, *payChannel, payName); err != nil {
				return err
			}
		}
		var batchID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq) VALUES ($1, 1) RETURNING id`,
			orderID).Scan(&batchID); err != nil {
			return err
		}
		lineIDs := []int64{}
		for _, l := range cur.Lines {
			opts, _ := json.Marshal(l.Options)
			var lineID int64
			if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name,
				name_en, unit_price, qty, line_total, options, note, needs_prep, basket_no, name_customer, note_tags, base_name)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,1,'',$13,$14) RETURNING id`, orderID, b.ID, batchID, l.ItemID, l.Name,
				l.NameEn, l.UnitPrice, l.Qty, l.LineTotal, opts, l.Note, l.NeedsPrep, noteTagsJSON(l.NoteTags), l.BaseName).Scan(&lineID); err != nil {
				return wrap("insert order item", err)
			}
			lineIDs = append(lineIDs, lineID)
		}
		if err := markGifts(ctx, tx, cur.Lines, lineIDs); err != nil {
			return err
		}
		if err := stockSell(ctx, tx, batchID, actor, in.ForceStock); err != nil {
			return err
		}
		// the amounts with the discount at checkout, the promotion's row, each line's share
		if err := saveMoney(ctx, tx, b, orderID, quotePriced(cur, lineIDs), false); err != nil {
			return err
		}
		// the store balance first (Q1, Q3): in the same transaction, before
		// what the customer pays the rider with is checked against the rest
		switch {
		case in.CreditLater:
			var codeID int64
			if in.Credit != nil {
				codeID = in.Credit.ID
			}
			if err := creditLater(ctx, tx, b.ID, orderID, phone, codeID); err != nil {
				return err
			}
		case in.Credit != nil:
			v := *in.Credit
			if v.Phone == "" && v.GuestID == 0 {
				v.Phone = phone
			}
			err := a.deskCredit(ctx, tx, b.ID, orderID, v, in.CreditExpected, actor)
			if v.Auto && isCode(err, "CREDIT_NO_CONSENT") {
				// the customer took back their yes: placed all the same, the
				// balance to come once they say so (B-S68)
				if err = creditLater(ctx, tx, b.ID, orderID, phone, 0); err == nil {
					creditNote = "CREDIT_NO_CONSENT"
				}
			}
			if err != nil {
				return err
			}
		}
		if err := setCashTender(ctx, tx, orderID, in.CashTender); err != nil {
			return err
		}
		if err := a.staffChangeTo(ctx, tx, orderID, in.ChangeTo); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, orderID, actor, "order.placed_by_staff",
			map[string]any{"total": t.Total, "service_type": cur.ServiceType, "member_no": m.No, "source": m.Source}); err != nil {
			return err
		}
		// a key's discount at checkout counts against its cap (KF6)
		if !in.Adjust.empty() {
			if err := keyDiscountMove(ctx, tx, orderID, t, actor); err != nil {
				return err
			}
		}
		if err := idemSave(ctx, tx, scope, idemKey, staffPlaced{OrderID: orderID}); err != nil {
			return err
		}
		placed = true
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
	})
	if err != nil {
		return nil, wrap("place staff order", err)
	}
	// the words this staff member wrote, for them to tap next time
	// (docs/NOTE_MEMORY_DESIGN.md); not what a key sent
	if placed && actor.Via != "api" {
		notes := []NoteEntry{{Field: MemOrder, Text: in.Note}, {Field: MemInner, Text: in.StaffNote}}
		for _, l := range in.Items {
			notes = append(notes, NoteEntry{Field: MemItem, ItemID: l.ItemID, Text: l.Note})
		}
		a.RememberNotes(ctx, NoteOwnerStaff, actor.ID, branchID, notes)
	}
	if in.Accept {
		if _, err := a.Accept(ctx, orderID, 0, actor); err != nil {
			return nil, wrap("accept staff order", err)
		}
	}
	o, err := loadOrder(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	m, err := scanMember(a.DB.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members WHERE id=$1`, memberID))
	if err != nil && err != ErrNotFound {
		return nil, err
	}
	return &StaffOrder{Order: o, Member: m, AccessToken: token, CreditNote: creditNote}, nil
}

// lockMemberList holds the brand's member numbers while one is taken: a
// head office brand's outlets are several stores numbering in one list.
func lockMemberList(ctx context.Context, tx pgx.Tx, memberBrandID int64) error {
	_, err := tx.Exec(ctx, `SELECT id FROM brands WHERE id=$1 FOR UPDATE`, memberBrandID)
	return err
}

// memberBrand is the brand members are looked up and numbered in: brandID
// when it is one of the store's brands, the main brand for 0; for an outlet
// of a head office brand, the outlet the brand's members are kept under
// (one list for every outlet, docs/CHAIN_DESIGN.md §9.1). Given that
// outlet itself, when the store has an outlet of the brand, it stays.
func memberBrand(ctx context.Context, q Querier, branchID, brandID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT COALESCE(c.member_brand_id, br.id) FROM brands br
		LEFT JOIN chain_brands c ON c.id = br.chain_brand_id
		WHERE br.branch_id=$1 AND (br.id=$2 OR $2 = 0 AND br.is_main OR c.member_brand_id = $2)`,
		branchID, brandID).Scan(&id)
	if isNoRows(err) {
		return 0, Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
	}
	return id, err
}
