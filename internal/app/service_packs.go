package app

import (
	"context"
	"crypto/hmac"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Session cards and class packs (次卡、课包; docs/BOOKING_DESIGN.md §11,
// docs/SERVICE_DESIGN.md §5.12, rule BK6): "haircut ×10 for ₱2,500", bought
// once and used a visit at a time. A card is stored value of its own kind
// (docs/BALANCE_CHECK.md §2): the customer's money the store holds, paid
// out a visit at a time. It is a way to pay, not a discount: an order's
// amount, its promotion and its tax stay as they are, and the card pays the
// base part of a service line (without the level, the options and the
// extras). Of what one use pays, the principal is what is left of the card's
// price shared over the uses left, rounded up to the cent (the last use takes
// the rest); the rest is the card's discount (次卡优惠), which the store gives.
//
// The books: one pack_principal account per customer at a store holds what
// is left of the prices of all their cards there (rule W21 checks it against
// the cards); the store's side is store_pack_in (cards sold), store_pack_sales
// (orders paid with cards), store_pack_discount (the cards' discounts),
// store_pack_cashout (cards paid back in money) and store_pack_clawback (the
// discount kept back when a customer gives a card back). Pack accounts are
// locked before the refund and stored value accounts of the store.

const (
	acctPack         = "pack_principal"
	acctPackIn       = "store_pack_in"
	acctPackSales    = "store_pack_sales"
	acctPackDiscount = "store_pack_discount"
	acctPackCashout  = "store_pack_cashout"
	acctPackClawback = "store_pack_clawback"
	packSaleTTL      = 30 * time.Minute
)

// PackPlan is a card the store sells.
type PackPlan struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	NameEn    string   `json:"name_en"`
	ItemIDs   []int64  `json:"item_ids"`
	ItemNames []string `json:"item_names"`
	Uses      int      `json:"uses"`
	Price     int64    `json:"price"`
	UnitValue int64    `json:"unit_value"`
	ValidDays *int     `json:"valid_days"`
	Status    string   `json:"status"`
	Sort      int      `json:"sort"`
	// what the store sold of it and what its customers hold
	Sold      int   `json:"sold"`
	Principal int64 `json:"principal"`
}

// PackPlanInput is a card the store sets up or changes.
type PackPlanInput struct {
	Name      string  `json:"name"`
	NameEn    string  `json:"name_en"`
	ItemIDs   []int64 `json:"item_ids"`
	Uses      int     `json:"uses"`
	Price     int64   `json:"price"`
	UnitValue int64   `json:"unit_value"`
	ValidDays *int    `json:"valid_days"`
	Status    string  `json:"status"`
	Sort      int     `json:"sort"`
}

// CustomerPack is a card a customer bought.
type CustomerPack struct {
	ID            int64      `json:"id"`
	BranchID      int64      `json:"branch_id"`
	StoreName     string     `json:"store_name"`
	Slug          string     `json:"slug"`
	CustomerID    int64      `json:"customer_id"`
	Phone         string     `json:"phone"`
	Currency      string     `json:"currency"`
	Name          string     `json:"name"`
	NameEn        string     `json:"name_en"`
	ItemIDs       []int64    `json:"item_ids"`
	ItemNames     []string   `json:"item_names"`
	Uses          int        `json:"uses"`
	UsesLeft      int        `json:"uses_left"`
	Price         int64      `json:"price"`
	UnitValue     int64      `json:"unit_value"`
	PrincipalLeft int64      `json:"principal_left"`
	Status        string     `json:"status"`
	ExpiresAt     *time.Time `json:"expires_at"`
	Expired       bool       `json:"expired"`
	PayType       string     `json:"pay_type"`
	PayMethod     string     `json:"pay_method"`
	SoldBy        string     `json:"sold_by"`
	PaidAt        *time.Time `json:"paid_at"`
	RefundReason  string     `json:"refund_reason"`
	RefundPaid    int64      `json:"refund_paid"`
	RefundKept    int64      `json:"refund_kept"`
	RefundedAt    *time.Time `json:"refunded_at"`
	CreatedAt     time.Time  `json:"created_at"`
	Log           []PackUse  `json:"use_log"`
}

// PackUse is one use of a card on an order, or its return.
type PackUse struct {
	ID        int64      `json:"id"`
	OrderID   int64      `json:"order_id,omitempty"` // the store's view only (docs/ORDER_NO_DESIGN.md §5.2)
	PublicNo  string     `json:"public_no"`
	LineID    int64      `json:"line_id"`
	Service   string     `json:"service"`
	Staff     string     `json:"staff"`
	Value     int64      `json:"value"`
	Principal int64      `json:"principal"`
	Discount  int64      `json:"discount"`
	At        time.Time  `json:"at"`
	Returned  *time.Time `json:"returned_at"`
}

// packRules is whether cards are on in the store's country, the most one
// customer may hold at a store in stored value and cards together, and the
// days a card nobody used can be given back in full.
func packRules(ctx context.Context, q Querier, b *Branch) (on bool, cap int64, cooling int, err error) {
	err = q.QueryRow(ctx, `SELECT packs_enabled, cap, cooling_days FROM stored_countries WHERE country_code = upper($1)`,
		b.CountryCode).Scan(&on, &cap, &cooling)
	if isNoRows(err) {
		return false, 0, 0, nil
	}
	return
}

func errPacksOff() error {
	return Err(http.StatusConflict, "PACKS_OFF", "session cards are not available in this store's country")
}

// packItemNames are the names of the menu items ids at the store, in order.
func packItemNames(ctx context.Context, q Querier, branchID int64, ids []int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT id, name FROM menu_items WHERE branch_id=$1 AND id = ANY($2)`, branchID, ids)
	if err != nil {
		return nil, err
	}
	byID := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		byID[id] = name
	}
	rows.Close()
	out := []string{}
	for _, id := range ids {
		if n, ok := byID[id]; ok {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

// PacksInfo is what the store's card page shows above its cards: whether
// cards are on in its country, the cooling-off days, the cap (stored value
// and cards together) and the store's currency and time zone.
type PacksInfo struct {
	Enabled     bool   `json:"enabled"`
	CoolingDays int    `json:"cooling_days"`
	Cap         int64  `json:"cap"`
	Currency    string `json:"currency"`
	Timezone    string `json:"timezone"`
	// Principal is what the store's guests hold on cards.
	Principal int64 `json:"principal"`
}

// PacksInfoOf is the store's PacksInfo.
func (a *App) PacksInfoOf(ctx context.Context, branchID int64) (*PacksInfo, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &PacksInfo{Currency: b.Currency, Timezone: b.Timezone}
	if out.Enabled, out.Cap, out.CoolingDays, err = packRules(ctx, a.DB, b); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts WHERE branch_id=$1 AND kind='pack_principal'`,
		branchID).Scan(&out.Principal)
	return out, err
}

// PackPlans is the store's cards.
func (a *App) PackPlans(ctx context.Context, branchID int64) ([]PackPlan, error) {
	rows, err := a.DB.Query(ctx, `SELECT p.id, p.name, p.name_en, p.item_ids, p.uses, p.price, p.unit_value, p.valid_days,
			p.status, p.sort,
			(SELECT count(*)::int FROM customer_packs c WHERE c.plan_id = p.id AND c.paid_at IS NOT NULL),
			COALESCE((SELECT sum(c.principal_left) FROM customer_packs c WHERE c.plan_id = p.id AND c.status IN ('active', 'used_up')), 0)
		FROM pack_plans p WHERE p.branch_id=$1 ORDER BY p.status DESC, p.sort, p.id`, branchID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PackPlan, error) {
		var p PackPlan
		return p, r.Scan(&p.ID, &p.Name, &p.NameEn, &p.ItemIDs, &p.Uses, &p.Price, &p.UnitValue, &p.ValidDays, &p.Status,
			&p.Sort, &p.Sold, &p.Principal)
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].ItemNames, err = packItemNames(ctx, a.DB, branchID, out[i].ItemIDs); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []PackPlan{}
	}
	return out, nil
}

// SavePackPlan sets up a card (id 0) or changes one. Cards already sold keep
// what they were sold with.
func (a *App) SavePackPlan(ctx context.Context, branchID, id int64, in PackPlanInput, actor Actor) (int64, error) {
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	if in.Status == "" {
		in.Status = "on"
	}
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 40 || len([]rune(in.NameEn)) > 60:
		return 0, ErrValidation("name the card")
	case len(in.ItemIDs) == 0 || len(in.ItemIDs) > 20:
		return 0, ErrValidation("pick the services the card pays for")
	case in.Uses < 1 || in.Uses > 200:
		return 0, ErrValidation("uses is 1 to 200")
	case in.Price <= 0 || in.Price > 100000000 || in.UnitValue < 0 || in.UnitValue > 100000000:
		return 0, ErrValidation("price")
	case in.ValidDays != nil && (*in.ValidDays < 1 || *in.ValidDays > 3650):
		return 0, ErrValidation("valid days is 1 to 3650")
	case in.Status != "on" && in.Status != "off":
		return 0, ErrValidation("status is on or off")
	}
	first := in.ItemIDs[0] // the one the store picked first, before they are put in order (review 5b80f72 B13-12)
	slices.Sort(in.ItemIDs)
	in.ItemIDs = slices.Compact(in.ItemIDs)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the services must be the store's services; the price written on the
		// card is the first one's base price unless the store gave one
		var n int
		var base int64
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, COALESCE(min(price) FILTER (WHERE id = $3), 0)
			FROM menu_items WHERE branch_id=$1 AND id = ANY($2) AND kind = 'service'`,
			branchID, in.ItemIDs, first).Scan(&n, &base); err != nil {
			return err
		}
		if n != len(in.ItemIDs) {
			return ErrValidation("a card pays for the store's services only")
		}
		if in.UnitValue == 0 {
			in.UnitValue = base
		}
		if in.UnitValue <= 0 {
			return ErrValidation("give the price of one use")
		}
		if id == 0 {
			return tx.QueryRow(ctx, `INSERT INTO pack_plans (branch_id, name, name_en, item_ids, uses, price, unit_value,
				valid_days, status, sort) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, branchID, in.Name, in.NameEn,
				in.ItemIDs, in.Uses, in.Price, in.UnitValue, in.ValidDays, in.Status, in.Sort).Scan(&id)
		}
		tag, err := tx.Exec(ctx, `UPDATE pack_plans SET name=$3, name_en=$4, item_ids=$5, uses=$6, price=$7, unit_value=$8,
			valid_days=$9, status=$10, sort=$11, updated_at=now() WHERE id=$1 AND branch_id=$2`, id, branchID, in.Name, in.NameEn,
			in.ItemIDs, in.Uses, in.Price, in.UnitValue, in.ValidDays, in.Status, in.Sort)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return id, a.inTx(ctx, func(tx pgx.Tx) error {
		return audit(ctx, tx, branchID, 0, actor, "pack.plan", map[string]any{"plan": id, "name": in.Name, "uses": in.Uses,
			"price": in.Price, "status": in.Status})
	})
}

const packCols = `c.id, c.branch_id, b.name, b.slug, c.customer_id, cu.phone, c.currency, c.name, c.name_en, c.item_ids, c.uses,
	c.uses_left, c.price, c.unit_value, c.principal_left,
	CASE WHEN c.status = 'pending' AND c.pending_until <= now() THEN 'cancelled' ELSE c.status END,
	c.expires_at, COALESCE(c.expires_at <= now(), false), c.pay_type, c.pay_method, COALESCE(u.display_name, ''), c.paid_at,
	c.refund_reason, c.refund_paid, c.refund_kept, c.refunded_at, c.created_at`

func listPacks(ctx context.Context, q Querier, where string, args ...any) ([]CustomerPack, error) {
	rows, err := q.Query(ctx, `SELECT `+packCols+` FROM customer_packs c JOIN branches b ON b.id = c.branch_id
		JOIN customers cu ON cu.id = c.customer_id LEFT JOIN users u ON u.id = c.sold_by
		WHERE `+where+` ORDER BY (c.status IN ('active', 'used_up')) DESC, c.id DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CustomerPack, error) {
		var p CustomerPack
		return p, r.Scan(&p.ID, &p.BranchID, &p.StoreName, &p.Slug, &p.CustomerID, &p.Phone, &p.Currency, &p.Name, &p.NameEn,
			&p.ItemIDs, &p.Uses, &p.UsesLeft, &p.Price, &p.UnitValue, &p.PrincipalLeft, &p.Status, &p.ExpiresAt, &p.Expired,
			&p.PayType, &p.PayMethod, &p.SoldBy, &p.PaidAt, &p.RefundReason, &p.RefundPaid, &p.RefundKept, &p.RefundedAt,
			&p.CreatedAt)
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].ItemNames, err = packItemNames(ctx, q, out[i].BranchID, out[i].ItemIDs); err != nil {
			return nil, err
		}
		if out[i].Log, err = packUses(ctx, q, out[i].ID); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []CustomerPack{}
	}
	return out, nil
}

func packUses(ctx context.Context, q Querier, packID int64) ([]PackUse, error) {
	rows, err := q.Query(ctx, `SELECT u.id, u.order_id, o.public_no, u.order_item_id, i.name, COALESCE(s.name, ''), u.value,
			u.principal, u.discount, u.created_at, u.returned_at
		FROM pack_uses u JOIN orders o ON o.id = u.order_id JOIN order_items i ON i.id = u.order_item_id
		LEFT JOIN service_staff s ON s.id = i.staff_id WHERE u.pack_id=$1 ORDER BY u.id DESC`, packID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PackUse, error) {
		var u PackUse
		return u, r.Scan(&u.ID, &u.OrderID, &u.PublicNo, &u.LineID, &u.Service, &u.Staff, &u.Value, &u.Principal, &u.Discount,
			&u.At, &u.Returned)
	})
	if out == nil {
		out = []PackUse{}
	}
	return out, err
}

// BranchPacks is the cards sold at a store, or one customer's there.
func (a *App) BranchPacks(ctx context.Context, branchID int64, phone string) ([]CustomerPack, error) {
	if phone = strings.TrimSpace(phone); phone != "" {
		p, err := normalizeCustomerPhone(phone)
		if err != nil {
			return []CustomerPack{}, nil
		}
		return listPacks(ctx, a.DB, `c.branch_id=$1 AND cu.phone=$2 AND c.status <> 'cancelled'`, branchID, p)
	}
	return listPacks(ctx, a.DB, `c.branch_id=$1 AND c.status <> 'cancelled' AND NOT (c.status = 'pending' AND c.pending_until <= now())`,
		branchID)
}

// MyPacks is the customer's cards, at one store or everywhere (branchID 0).
func (a *App) MyPacks(ctx context.Context, customerID, branchID int64) ([]CustomerPack, error) {
	out, err := listPacks(ctx, a.DB, `c.customer_id=$1 AND ($2 = 0 OR c.branch_id=$2) AND c.status IN ('active', 'used_up', 'refunded')`,
		customerID, branchID)
	for i := range out {
		for j := range out[i].Log {
			out[i].Log[j].OrderID = 0 // the customer's page: no internal ids
		}
	}
	return out, err
}

// PackSaleInput is a card the staff sell to a customer.
type PackSaleInput struct {
	Phone  string `json:"phone"`
	PlanID int64  `json:"plan_id"`
}

// PackStarted is a card waiting for its money, and the code texted to the
// customer.
type PackStarted struct {
	Pack   *CustomerPack  `json:"pack"`
	Verify CreditCodeSent `json:"verify"`
}

// StartPackSale starts selling a card at the counter: the customer gets a
// texted code they read out, so that nobody puts a card on an account whose
// owner does not know (as a top-up the staff start, stored.go).
func (a *App) StartPackSale(ctx context.Context, branchID int64, in PackSaleInput, actor Actor) (*PackStarted, error) {
	if strings.TrimSpace(in.Phone) == "" {
		return nil, Err(http.StatusUnprocessableEntity, "CREDIT_PHONE", "enter the customer's mobile number")
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	phone, err := phoneOf(in.Phone, b.CountryCode, forSMS)
	if err != nil {
		return nil, err
	}
	// a new store does not sell stored value, cards neither (B-S10)
	if err := checkNewStoreStored(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	code, err := randomDigits(6)
	if err != nil {
		return nil, err
	}
	out := &PackStarted{}
	var plan PackPlan
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		on, cap, _, err := packRules(ctx, tx, b)
		if err != nil {
			return err
		}
		if !on {
			return errPacksOff()
		}
		if err := tx.QueryRow(ctx, `SELECT id, name, name_en, item_ids, uses, price, unit_value, valid_days FROM pack_plans
			WHERE id=$1 AND branch_id=$2 AND status='on'`, in.PlanID, branchID).Scan(&plan.ID, &plan.Name, &plan.NameEn,
			&plan.ItemIDs, &plan.Uses, &plan.Price, &plan.UnitValue, &plan.ValidDays); isNoRows(err) {
			return Err(http.StatusConflict, "PACK_PLAN_GONE", "the store no longer sells this card")
		} else if err != nil {
			return err
		}
		var cust int64
		if err := tx.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1)
			ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone RETURNING id`, phone).Scan(&cust); err != nil {
			return err
		}
		if err := a.carryStops(ctx, tx, cust, phone); err != nil {
			return err
		}
		if err := lockCustomer(ctx, tx, cust); err != nil {
			return err
		}
		if err := storeCodeAllowed(ctx, tx, branchID, phone); err != nil {
			return err
		}
		if err := packCapOK(ctx, tx, b, cust, plan.Price, cap); err != nil {
			return err
		}
		// one card waiting per customer at a store: a new one replaces it
		if _, err := tx.Exec(ctx, `UPDATE customer_packs SET status='cancelled' WHERE branch_id=$1 AND customer_id=$2
			AND status='pending'`, branchID, cust); err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO customer_packs (branch_id, plan_id, customer_id, currency, name, name_en, item_ids,
			uses, uses_left, price, unit_value, principal_left, status, pending_until, sold_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8,$9,$10,0,'pending',$11,$12) RETURNING id`, branchID, plan.ID, cust, b.Currency,
			plan.Name, plan.NameEn, plan.ItemIDs, plan.Uses, plan.Price, plan.UnitValue, time.Now().Add(packSaleTTL), by).
			Scan(&id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO wallet_verifications (pack_id, phone, purpose, code_hash, requested_by, expires_at)
			VALUES ($1,$2,'pack','\x00',$3,$4) RETURNING id`, id, phone, by, time.Now().Add(otpTTL)).Scan(&out.Verify.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE wallet_verifications SET code_hash=$2 WHERE id=$1`, out.Verify.ID,
			a.creditCodeHash(out.Verify.ID, phone, code)); err != nil {
			return err
		}
		ps, err := listPacks(ctx, tx, `c.id=$1`, id)
		if err != nil {
			return err
		}
		out.Pack = &ps[0]
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Verify.Phone = maskPhone(phone)
	amt := fmtMoney(plan.Price, b.Currency)
	msg := fmt.Sprintf("%s 要给你开一张次卡“%s”（%s），验证码 %s，5 分钟内有效，只告诉本店店员。%s is selling you the card \"%s\" (%s): code %s, valid 5 minutes. Only tell the store's staff.",
		b.Name, plan.Name, amt, code, b.Name, plan.Name, amt, code)
	if err := a.smsSender().Send(ctx, phone, msg); err != nil {
		return nil, Err(http.StatusBadGateway, "SMS_FAILED", "the code could not be sent")
	}
	if a.OTPDevEcho {
		out.Verify.DevCode = code
	}
	return out, nil
}

// packCapOK checks the country's cap: what one customer may hold at a store
// in stored value and cards together (§11).
func packCapOK(ctx context.Context, tx pgx.Tx, b *Branch, customerID, more, cap int64) error {
	if cap <= 0 {
		return nil
	}
	var holds int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(w.balance), 0) FROM wallet_accounts w WHERE `+inBook("w", "$1")+`
		AND w.customer_id=$2 AND w.currency=$3 AND w.kind IN ('stored_principal', 'stored_bonus', 'pack_principal')`, b.ID, customerID, b.Currency).
		Scan(&holds); err != nil {
		return err
	}
	if holds+more > cap {
		return ErrD(http.StatusConflict, "STORED_CAP", "this would hold more than the most one customer may hold at a store",
			map[string]any{"cap": cap, "holds": holds, "currency": b.Currency})
	}
	return nil
}

// packHeld is what is left of a customer's cards at a store.
func packHeld(ctx context.Context, q Querier, branchID, customerID int64, currency string) (int64, error) {
	var v int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts WHERE kind = 'pack_principal' AND branch_id=$1
		AND customer_id=$2 AND currency=$3`, branchID, customerID, currency).Scan(&v)
	return v, err
}

// checkPackCode checks the customer's texted code for a card being sold.
func (a *App) checkPackCode(ctx context.Context, tx pgx.Tx, packID int64, v *CreditVerify) error {
	bad := Err(http.StatusUnprocessableEntity, "OTP_INVALID", "the code is wrong or expired")
	if v == nil {
		return bad
	}
	// compared, and a wrong try counted, at the gate before this
	// transaction began (code_gate.go)
	if err := v.gated(); err != nil {
		return err
	}
	var phone string
	var hash []byte
	var attempts int
	err := tx.QueryRow(ctx, `SELECT phone, code_hash, attempts FROM wallet_verifications WHERE id=$1 AND pack_id=$2
		AND purpose='pack' AND consumed_at IS NULL AND expires_at > now()`, v.ID, packID).Scan(&phone, &hash, &attempts)
	if isNoRows(err) || (err == nil && attempts >= otpMaxAttempts) {
		return bad
	} else if err != nil {
		return err
	}
	if !hmac.Equal(hash, a.creditCodeHash(v.ID, phone, v.Code)) {
		return bad
	}
	tag, err := tx.Exec(ctx, `UPDATE wallet_verifications SET consumed_at=now() WHERE id=$1 AND consumed_at IS NULL`, v.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return bad
	}
	return nil
}

// PackConfirm is the staff saying they took the money for a card.
type PackConfirm struct {
	PayType   string        `json:"pay_type"`
	ChannelID int64         `json:"pay_channel_id"`
	Verify    *CreditVerify `json:"verify"`
	IdemKey   string        `json:"-"`
}

// ConfirmPackSale books a card as paid: its price goes into the customer's
// card principal (journal pack_buy), and the money is the store's.
func (a *App) ConfirmPackSale(ctx context.Context, branchID, id int64, in PackConfirm, actor Actor) (*CustomerPack, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if err := a.codeGate(ctx, in.Verify, codeFor{purpose: "pack", packID: id, branchID: branchID}); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("pack_confirm:%d", id)
		var done struct{ ID int64 }
		if replayed, err := idemBegin(ctx, tx, scope, in.IdemKey, hashJSON(in), &done); err != nil || replayed {
			return err
		}
		var cust, price int64
		var status, currency, name string
		var until time.Time
		var valid *int
		// the customer first, then the card: the order StartPackSale,
		// usePacks, RefundPack and forfeitPack keep (review 5b80f72 B13-9)
		if err := tx.QueryRow(ctx, `SELECT customer_id FROM customer_packs WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&cust); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := lockCustomer(ctx, tx, cust); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT c.customer_id, c.price, c.status, c.currency, c.name, c.pending_until, p.valid_days
			FROM customer_packs c LEFT JOIN pack_plans p ON p.id = c.plan_id
			WHERE c.id=$1 AND c.branch_id=$2 FOR UPDATE OF c`, id, branchID).Scan(&cust, &price, &status, &currency, &name, &until,
			&valid); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "pending" || !until.After(time.Now()) {
			return Err(http.StatusConflict, "PACK_NOT_PENDING", "this card was already paid, cancelled or has expired")
		}
		if currency != b.Currency {
			return ErrInvalidState("the store's currency changed")
		}
		on, cap, _, err := packRules(ctx, tx, b)
		if err != nil {
			return err
		}
		if !on {
			return errPacksOff()
		}
		if err := a.checkPackCode(ctx, tx, id, in.Verify); err != nil {
			return err
		}
		var approveOver int64
		if err := tx.QueryRow(ctx, `SELECT pack_approve_over FROM branches WHERE id=$1`, branchID).Scan(&approveOver); err != nil {
			return err
		}
		if price > approveOver {
			mgr, err := isManager(ctx, tx, actor.ID, branchID)
			if err != nil {
				return err
			}
			if !mgr && actor.ApprovedBy == 0 {
				return ErrD(http.StatusForbidden, "STORED_NEEDS_APPROVAL", "a card this large needs a manager",
					map[string]any{"perm": PermStoredCashout, "limit": approveOver, "currency": b.Currency})
			}
		}
		channel, method, err := resolvePay(ctx, tx, branchID, PayInput{Type: in.PayType, ChannelID: in.ChannelID})
		if err != nil {
			return err
		}
		if in.PayType == "cash" {
			method = "cash"
		}
		acct, err := walletAccount(ctx, tx, acctPack, branchID, cust, currency)
		if err != nil {
			return err
		}
		if acct.Frozen {
			return Err(http.StatusConflict, "CREDIT_FROZEN", "this store balance is frozen")
		}
		if err := packCapOK(ctx, tx, b, cust, price, cap); err != nil {
			return err
		}
		in_, err := walletAccount(ctx, tx, acctPackIn, branchID, 0, currency)
		if err != nil {
			return err
		}
		jid, _, err := postJournal(ctx, tx, journal{Kind: "pack_buy", Idem: fmt.Sprintf("pack_buy:%d", id), BranchID: branchID,
			Currency: currency, Actor: actor, Note: name}, posting{acct.ID, price}, posting{in_.ID, -price})
		if err != nil {
			return err
		}
		var expires *time.Time
		if valid != nil {
			t := time.Now().AddDate(0, 0, *valid)
			expires = &t
		}
		var approved *int64
		if actor.ApprovedBy != 0 {
			approved = &actor.ApprovedBy
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_packs SET status='active', principal_left=price, pay_type=$2, pay_channel_id=$3,
			pay_method=$4, approved_by=$5, paid_at=now(), expires_at=$6, buy_journal_id=$7 WHERE id=$1`, id, in.PayType, channel,
			method, approved, expires, jid); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "pack.sold", map[string]any{"pack": id, "price": price, "pay_type": in.PayType,
			"method": method}); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, in.IdemKey, struct{ ID int64 }{id}); err != nil {
			return err
		}
		amt := fmtMoney(price, currency)
		return tell(ctx, tx, cust, Message{Kind: "wallet",
			Title:   fmt.Sprintf("你在 %s 买了次卡“%s”（%s）", b.Name, name, amt),
			TitleEn: fmt.Sprintf("You bought the card \"%s\" at %s (%s)", name, b.Name, amt),
			Body:    "结账时店员会帮你用卡，只能在本店使用。", BodyEn: "The staff use it when you pay; it can only be used at this store.",
			Link: fmt.Sprintf("/me/store-credit/%d?tab=packs", branchID), Key: "pack_bought",
			Args: map[string]string{"store": b.Name, "card": name, "amount": amt}})
	})
	if err != nil {
		return nil, err
	}
	ps, err := listPacks(ctx, a.DB, `c.id=$1`, id)
	if err != nil || len(ps) == 0 {
		return nil, err
	}
	return &ps[0], nil
}

// CancelPackSale drops a card still waiting for its money.
func (a *App) CancelPackSale(ctx context.Context, branchID, id int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE customer_packs SET status='cancelled' WHERE id=$1 AND branch_id=$2 AND status='pending'`,
		id, branchID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidState("the card is no longer waiting")
	}
	return nil
}

// ---- using a card at checkout ----

// PackUseInput is one use of a card on a service line, at checkout.
type PackUseInput struct {
	PackID int64 `json:"pack_id"`
	LineID int64 `json:"line_id"`
}

// PackChoice is a card the guest can use on a line, with what it pays.
type PackChoice struct {
	PackID    int64  `json:"pack_id"`
	LineID    int64  `json:"line_id"`
	Name      string `json:"name"`
	UsesLeft  int    `json:"uses_left"`
	Value     int64  `json:"value"`
	Principal int64  `json:"principal"`
	Discount  int64  `json:"discount"`
}

// packLine is a service line a card may pay for.
type packLine struct {
	ID, ItemID int64
	Qty        int
	Base       int64
}

// packLines are the order's service lines that no card paid for yet, with
// their base part (BK6: the line's price without its options: no level, no
// fee for asking for someone, no options or extras).
func packLines(ctx context.Context, q Querier, orderID int64) ([]packLine, error) {
	lines, err := loadLiveLines(ctx, q, orderID)
	if err != nil {
		return nil, err
	}
	used := map[int64]bool{}
	rows, err := q.Query(ctx, `SELECT order_item_id FROM pack_uses WHERE order_id=$1 AND returned_at IS NULL`, orderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		used[id] = true
	}
	rows.Close()
	out := []packLine{}
	for _, l := range lines {
		if l.Kind != ItemService || used[l.ID] || l.ItemID == 0 {
			continue
		}
		base := l.Unit
		for _, o := range l.Options {
			base -= o.PriceDelta
		}
		out = append(out, packLine{ID: l.ID, ItemID: l.ItemID, Qty: l.Qty, Base: max(0, base)})
	}
	return out, nil
}

// packShare is what one use of a card holding principal for uses takes of
// it (BK6, pricing.CardShare).
func packShare(principal int64, uses int) int64 { return pricing.CardShare(principal, uses) }

// PackChoices are the cards the guest of a service order holds that can pay
// for its lines, a line at a time.
func (a *App) PackChoices(ctx context.Context, orderID int64) ([]PackChoice, error) {
	return packChoices(ctx, a.DB, orderID)
}

func packChoices(ctx context.Context, q Querier, orderID int64) ([]PackChoice, error) {
	var branchID int64
	var phone string
	if err := q.QueryRow(ctx, `SELECT branch_id, customer_phone FROM orders WHERE id=$1 AND kind='service'`, orderID).
		Scan(&branchID, &phone); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	out := []PackChoice{}
	if phone == "" {
		return out, nil
	}
	lines, err := packLines(ctx, q, orderID)
	if err != nil || len(lines) == 0 {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT c.id, c.name, c.item_ids, c.uses_left, c.principal_left FROM customer_packs c
		JOIN customers cu ON cu.id = c.customer_id
		WHERE c.branch_id=$1 AND cu.phone=$2 AND c.status='active' AND c.uses_left > 0
			AND (c.expires_at IS NULL OR c.expires_at > now()) ORDER BY c.expires_at NULLS LAST, c.id`, branchID, phone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, principal int64
		var name string
		var items []int64
		var left int
		if err := rows.Scan(&id, &name, &items, &left, &principal); err != nil {
			return nil, err
		}
		p := packShare(principal, left)
		for _, l := range lines {
			if l.Qty != 1 || !slices.Contains(items, l.ItemID) || l.Base < p {
				continue
			}
			out = append(out, PackChoice{PackID: id, LineID: l.ID, Name: name, UsesLeft: left, Value: l.Base, Principal: p,
				Discount: l.Base - p})
		}
	}
	return out, rows.Err()
}

// usePacks pays service lines of a service order with the guest's cards
// (the order row locked), never more than the order's amount total; it
// returns what they paid. The order's amount does not change.
func usePacks(ctx context.Context, tx pgx.Tx, orderID, total int64, uses []PackUseInput, actor Actor) (int64, error) {
	if len(uses) == 0 {
		return 0, nil
	}
	var branchID, packPaid int64
	var phone, currency string
	if err := tx.QueryRow(ctx, `SELECT branch_id, customer_phone, currency, pack_paid FROM orders WHERE id=$1`,
		orderID).Scan(&branchID, &phone, &currency, &packPaid); err != nil {
		return 0, err
	}
	if phone == "" {
		return 0, ErrValidation("the order has no customer: a card cannot pay for it")
	}
	lines, err := packLines(ctx, tx, orderID)
	if err != nil {
		return 0, err
	}
	byLine := map[int64]packLine{}
	for _, l := range lines {
		byLine[l.ID] = l
	}
	seen := map[int64]bool{}
	var paid int64
	for _, u := range uses {
		l, ok := byLine[u.LineID]
		if !ok || seen[u.LineID] {
			return 0, Err(http.StatusUnprocessableEntity, "PACK_LINE", "a card pays for one service line once")
		}
		seen[u.LineID] = true
		if l.Qty != 1 {
			return 0, Err(http.StatusUnprocessableEntity, "PACK_LINE", "a card pays for a line of one service")
		}
		var cust, principal int64
		var items []int64
		var left int
		var status, name string
		var expired bool
		err := tx.QueryRow(ctx, `SELECT c.customer_id, c.item_ids, c.uses_left, c.principal_left, c.status, c.name,
				COALESCE(c.expires_at <= now(), false)
			FROM customer_packs c JOIN customers cu ON cu.id = c.customer_id
			WHERE c.id=$1 AND c.branch_id=$2 AND cu.phone=$3 AND c.currency=$4`, u.PackID, branchID, phone, currency).
			Scan(&cust, &items, &left, &principal, &status, &name, &expired)
		if isNoRows(err) {
			return 0, Err(http.StatusUnprocessableEntity, "PACK_NOT_YOURS", "that card is not the guest's at this store")
		} else if err != nil {
			return 0, err
		}
		// customer accounts first (the customer's row), then the card
		acct, err := walletAccount(ctx, tx, acctPack, branchID, cust, currency)
		if err != nil {
			return 0, err
		}
		if err := tx.QueryRow(ctx, `SELECT uses_left, principal_left, status FROM customer_packs WHERE id=$1 FOR UPDATE`,
			u.PackID).Scan(&left, &principal, &status); err != nil {
			return 0, err
		}
		switch {
		case status != "active" || left <= 0:
			return 0, Err(http.StatusConflict, "PACK_USED_UP", "the card has no uses left")
		case expired:
			return 0, Err(http.StatusConflict, "PACK_EXPIRED", "the card has expired")
		case acct.Frozen:
			return 0, Err(http.StatusConflict, "CREDIT_FROZEN", "this store balance is frozen")
		case !slices.Contains(items, l.ItemID):
			return 0, Err(http.StatusUnprocessableEntity, "PACK_ITEM", "the card does not pay for this service")
		}
		p := packShare(principal, left)
		v := l.Base
		if v < p {
			// the service costs less now than a use of the card was paid for
			return 0, Err(http.StatusConflict, "PACK_PRICE_LOW", "this service costs less than one use of the card: take payment instead")
		}
		if packPaid+paid+v > total {
			return 0, Err(http.StatusConflict, "PACK_OVER_TOTAL", "the card would pay more than is left to pay")
		}
		d := v - p
		var useID int64
		if err := tx.QueryRow(ctx, `INSERT INTO pack_uses (pack_id, order_id, order_item_id, value, principal, discount)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, u.PackID, orderID, l.ID, v, p, d).Scan(&useID); err != nil {
			return 0, err
		}
		disc, err := walletAccount(ctx, tx, acctPackDiscount, branchID, 0, currency)
		if err != nil {
			return 0, err
		}
		sales, err := walletAccount(ctx, tx, acctPackSales, branchID, 0, currency)
		if err != nil {
			return 0, err
		}
		jid, fresh, err := postJournal(ctx, tx, journal{Kind: "pack_use", Idem: fmt.Sprintf("pack_use:%d", useID), BranchID: branchID,
			Currency: currency, OrderID: orderID, Actor: actor, Note: name},
			posting{acct.ID, -p}, posting{disc.ID, -d}, posting{sales.ID, v})
		if err != nil {
			return 0, err
		}
		if !fresh {
			return 0, Err(http.StatusConflict, "WALLET_DUPLICATE", "this balance change was already booked: look again")
		}
		if _, err := tx.Exec(ctx, `UPDATE pack_uses SET journal_id=$2 WHERE id=$1`, useID, jid); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_packs SET uses_left = uses_left - 1, principal_left = principal_left - $2,
			status = CASE WHEN uses_left - 1 = 0 THEN 'used_up' ELSE status END WHERE id=$1`, u.PackID, p); err != nil {
			return 0, err
		}
		// the guest is told of every use: no code is asked for one (review R10)
		var store, no string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(o.brand_name, ''), b.name), o.public_no FROM orders o
			JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).Scan(&store, &no); err != nil {
			return 0, err
		}
		if err := tell(ctx, tx, cust, Message{Kind: "wallet",
			Title:   fmt.Sprintf("你的次卡“%s”用了一次，还剩 %d 次", name, left-1),
			TitleEn: fmt.Sprintf("Your card \"%s\" was used once: %d left", name, left-1),
			Body:    fmt.Sprintf("%s · %s。不是你本人在用的话，请联系店家。", store, no),
			BodyEn:  fmt.Sprintf("%s · %s. If it was not you, contact the store.", store, no),
			Link:    fmt.Sprintf("/me/store-credit/%d", branchID)}); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET pack_paid = pack_paid + $2, pack_principal_paid = pack_principal_paid + $3,
			pack_discount_paid = pack_discount_paid + $4 WHERE id=$1`, orderID, v, p, d); err != nil {
			return 0, err
		}
		paid += v
	}
	return paid, nil
}

// returnPackUses gives the uses of cards on these lines back to the cards
// (an order refunded by line, refund refundID), and returns what they had
// paid. A line whose card was given back already cannot be refunded
// (PACK_REFUNDED): giving the card back settled its uses.
func returnPackUses(ctx context.Context, tx pgx.Tx, orderID, refundID int64, lineIDs []int64, actor Actor) (int64, error) {
	rows, err := tx.Query(ctx, `SELECT u.id, u.pack_id, u.value, u.principal, u.discount, c.customer_id, c.currency, c.status,
			c.branch_id, c.name
		FROM pack_uses u JOIN customer_packs c ON c.id = u.pack_id
		WHERE u.order_id=$1 AND u.order_item_id = ANY($2) AND u.returned_at IS NULL ORDER BY u.id`, orderID, lineIDs)
	if err != nil {
		return 0, err
	}
	type use struct {
		id, pack, v, p, d, cust, branch int64
		cur, status, name               string
	}
	var us []use
	for rows.Next() {
		var u use
		if err := rows.Scan(&u.id, &u.pack, &u.v, &u.p, &u.d, &u.cust, &u.cur, &u.status, &u.branch, &u.name); err != nil {
			rows.Close()
			return 0, err
		}
		us = append(us, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var back int64
	for _, u := range us {
		if u.status == "refunded" {
			return 0, Err(http.StatusConflict, "PACK_REFUNDED", "the card this line was paid with was given back already")
		}
		acct, err := walletAccount(ctx, tx, acctPack, u.branch, u.cust, u.cur)
		if err != nil {
			return 0, err
		}
		// the card as it is once it is ours: given back while this waited
		// for it, it takes no use back (it was read before the wait; the
		// database refused the card made active again, as an error nobody
		// could read: review 5b80f72 B13-2)
		if err := tx.QueryRow(ctx, `SELECT status FROM customer_packs WHERE id=$1 FOR UPDATE`, u.pack).Scan(&u.status); err != nil {
			return 0, err
		}
		if u.status == "refunded" {
			return 0, Err(http.StatusConflict, "PACK_REFUNDED", "the card this line was paid with was given back already")
		}
		disc, err := walletAccount(ctx, tx, acctPackDiscount, u.branch, 0, u.cur)
		if err != nil {
			return 0, err
		}
		sales, err := walletAccount(ctx, tx, acctPackSales, u.branch, 0, u.cur)
		if err != nil {
			return 0, err
		}
		jid, fresh, err := postJournal(ctx, tx, journal{Kind: "pack_return", Idem: fmt.Sprintf("pack_return:%d", u.id),
			BranchID: u.branch, Currency: u.cur, OrderID: orderID, RefundID: refundID, Actor: actor, Note: u.name},
			posting{acct.ID, u.p}, posting{disc.ID, u.d}, posting{sales.ID, -u.v})
		if err != nil {
			return 0, err
		}
		if !fresh {
			return 0, Err(http.StatusConflict, "WALLET_DUPLICATE", "this balance change was already booked: look again")
		}
		if _, err := tx.Exec(ctx, `UPDATE pack_uses SET returned_at=now(), refund_id=$2, return_journal_id=$3 WHERE id=$1`,
			u.id, refundID, jid); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_packs SET uses_left = uses_left + 1, principal_left = principal_left + $2,
			status = 'active' WHERE id=$1`, u.pack, u.p); err != nil {
			return 0, err
		}
		back += u.v
	}
	return back, nil
}

// packValueOf is what cards paid for these lines and was not returned yet.
func packValueOf(ctx context.Context, q Querier, orderID int64, lineIDs []int64) (int64, error) {
	var v int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(value), 0) FROM pack_uses WHERE order_id=$1 AND order_item_id = ANY($2)
		AND returned_at IS NULL`, orderID, lineIDs).Scan(&v)
	return v, err
}

// ---- giving a card back ----

// PackRefundQuote is what giving a card back pays (§11): for the customer's
// own reasons the price less what each use paid, never below 0; for the
// store's (closing, a new owner) what is left of the price; within the
// country's cooling-off days a card nobody used comes back in full.
type PackRefundQuote struct {
	Reason    string `json:"reason"`
	Principal int64  `json:"principal"`
	Used      int64  `json:"used"`
	Paid      int64  `json:"paid"`
	Kept      int64  `json:"kept"`
	Cooling   bool   `json:"cooling"`
	Currency  string `json:"currency"`
}

func packRefundQuote(ctx context.Context, q Querier, b *Branch, packID int64, reason string) (*PackRefundQuote, error) {
	var price, principal, used int64
	var uses, left int
	var status, currency string
	var paidAt *time.Time
	// a use a late cancel or a missed class took counts as used (W24)
	if err := q.QueryRow(ctx, `SELECT c.price, c.principal_left, c.uses, c.uses_left, c.status, c.currency, c.paid_at,
			COALESCE((SELECT sum(u.value) FROM pack_uses u WHERE u.pack_id = c.id AND u.returned_at IS NULL), 0)
			+ COALESCE((SELECT sum(f.principal) FROM pack_forfeits f WHERE f.pack_id = c.id AND f.returned_at IS NULL), 0)
		FROM customer_packs c WHERE c.id=$1 AND c.branch_id=$2`, packID, b.ID).Scan(&price, &principal, &uses, &left, &status,
		&currency, &paidAt, &used); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if status != "active" && status != "used_up" {
		return nil, Err(http.StatusConflict, "PACK_NOT_ACTIVE", "this card cannot be given back")
	}
	_, _, cooling, err := packRules(ctx, q, b)
	if err != nil {
		return nil, err
	}
	out := &PackRefundQuote{Reason: reason, Principal: principal, Used: used, Currency: currency}
	out.Cooling = cooling > 0 && uses == left && paidAt != nil && time.Since(*paidAt) < time.Duration(cooling)*24*time.Hour
	switch reason {
	case "store", "cooling":
		if reason == "cooling" && !out.Cooling {
			return nil, Err(http.StatusConflict, "PACK_NOT_COOLING", "the cooling-off days are over or the card was used")
		}
		out.Paid = principal
	case "customer":
		out.Paid = max(0, price-used)
	default:
		return nil, ErrValidation("reason is customer, store or cooling")
	}
	out.Paid = min(out.Paid, principal)
	out.Kept = principal - out.Paid
	return out, nil
}

// QuotePackRefund is what giving the card back would pay.
func (a *App) QuotePackRefund(ctx context.Context, branchID, packID int64, reason string) (*PackRefundQuote, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	return packRefundQuote(ctx, a.DB, b, packID, reason)
}

// PackRefundInput is a card given back.
type PackRefundInput struct {
	Reason  string `json:"reason"`
	PayType string `json:"pay_type"`
	Method  string `json:"method"`
	Note    string `json:"note"`
	// Expect is what the staff was shown would be paid back. It is worked
	// out again here, for the reason sent, and a card that would pay back
	// another amount is not given back: the money handed over is the money
	// on the screen (review 5b80f72 F03-4).
	Expect  *int64 `json:"expect"`
	IdemKey string `json:"-"`
}

// RefundPack gives a card back (journal pack_cashout): what is left of its
// price leaves the customer; what is paid back in money is store_pack_cashout,
// the discount the store keeps back store_pack_clawback. It needs a
// manager, as paying stored value back does.
func (a *App) RefundPack(ctx context.Context, branchID, packID int64, in PackRefundInput, actor Actor) (*PackRefundQuote, error) {
	in.Method, in.Note = strings.TrimSpace(in.Method), strings.TrimSpace(in.Note)
	if in.Note == "" || len([]rune(in.Note)) > 200 || len([]rune(in.Method)) > 40 {
		return nil, ErrValidation("say why the card is given back")
	}
	switch in.PayType {
	case "cash", "transfer", "online", "other":
	default:
		return nil, ErrValidation("pay_type is cash, transfer, online or other")
	}
	if in.Method == "" {
		in.Method = in.PayType
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var out *PackRefundQuote
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("pack_refund:%d", packID)
		var done PackRefundQuote
		if replayed, err := idemBegin(ctx, tx, scope, in.IdemKey, hashJSON(in), &done); err != nil || replayed {
			out = &done
			return err
		}
		mgr, err := isManager(ctx, tx, actor.ID, branchID)
		if err != nil {
			return err
		}
		if !mgr && actor.ApprovedBy == 0 {
			return ErrD(http.StatusForbidden, "STORED_NEEDS_APPROVAL", "giving a card back needs a manager",
				map[string]any{"perm": PermStoredCashout, "currency": b.Currency})
		}
		var cust int64
		var currency, name string
		if err := tx.QueryRow(ctx, `SELECT customer_id, currency, name FROM customer_packs WHERE id=$1 AND branch_id=$2`,
			packID, branchID).Scan(&cust, &currency, &name); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		acct, err := walletAccount(ctx, tx, acctPack, branchID, cust, currency)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customer_packs WHERE id=$1 FOR UPDATE`, packID); err != nil {
			return err
		}
		q, err := packRefundQuote(ctx, tx, b, packID, in.Reason)
		if err != nil {
			return err
		}
		if q.Principal <= 0 {
			return Err(http.StatusConflict, "PACK_EMPTY", "nothing is left on this card")
		}
		if in.Expect != nil && *in.Expect != q.Paid {
			return ErrD(http.StatusConflict, "PACK_QUOTE_CHANGED", "the amount to pay back is not the one shown: look again",
				map[string]any{"paid": q.Paid, "shown": *in.Expect, "currency": currency})
		}
		cash, err := walletAccount(ctx, tx, acctPackCashout, branchID, 0, currency)
		if err != nil {
			return err
		}
		claw, err := walletAccount(ctx, tx, acctPackClawback, branchID, 0, currency)
		if err != nil {
			return err
		}
		jid, fresh, err := postJournal(ctx, tx, journal{Kind: "pack_cashout", Idem: fmt.Sprintf("pack_cashout:%d", packID),
			BranchID: branchID, Currency: currency, Actor: actor, Note: in.Note},
			posting{acct.ID, -q.Principal}, posting{cash.ID, q.Paid}, posting{claw.ID, q.Kept})
		if err != nil {
			return err
		}
		if !fresh {
			return Err(http.StatusConflict, "WALLET_DUPLICATE", "this balance change was already booked: look again")
		}
		var by, approved *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if actor.ApprovedBy != 0 {
			approved = &actor.ApprovedBy
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_packs SET status='refunded', principal_left=0, refund_reason=$2, refund_paid=$3,
			refund_kept=$4, refund_pay_type=$5, refund_method=$6, refund_note=$7, refunded_by=$8, refund_approved_by=$9,
			refunded_at=now(), refund_journal_id=$10 WHERE id=$1`, packID, in.Reason, q.Paid, q.Kept, in.PayType, in.Method,
			in.Note, by, approved, jid); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "pack.refunded", map[string]any{"pack": packID, "reason": in.Reason,
			"paid": q.Paid, "kept": q.Kept, "pay_type": in.PayType}); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, in.IdemKey, q); err != nil {
			return err
		}
		out = q
		amt := fmtMoney(q.Paid, currency)
		return tell(ctx, tx, cust, Message{Kind: "wallet",
			Title:   fmt.Sprintf("%s 的次卡“%s”已退，退你 %s", b.Name, name, amt),
			TitleEn: fmt.Sprintf("Your card \"%s\" at %s was given back: %s back to you", name, b.Name, amt),
			Body:    in.Note, BodyEn: in.Note,
			Link: fmt.Sprintf("/me/store-credit/%d?tab=packs", branchID), Key: "pack_refunded",
			Args: map[string]string{"store": b.Name, "card": name, "amount": amt}})
	})
	return out, err
}

// ---- reconciliation ----

// ReconPacks is the period's cards: money taken in advance (not takings) on
// the day a card was paid, cards used to pay orders on the day the order was
// paid, and cards given back on that day.
type ReconPacks struct {
	Sold      int   `json:"sold"`
	SoldPaid  int64 `json:"sold_paid"`
	Cash      int64 `json:"cash"`
	Card      int64 `json:"card"`
	Online    int64 `json:"online"`
	Orders    int   `json:"orders"`
	Paid      int64 `json:"paid"`
	Principal int64 `json:"principal"`
	Discount  int64 `json:"discount"`
	Refunds   int   `json:"refunds"`
	PaidOut   int64 `json:"paid_out"`
	PaidCash  int64 `json:"paid_cash"`
	Kept      int64 `json:"kept"`
	// Returned is the value of uses given back to cards by refunds.
	Returned int64 `json:"returned"`
	// Forfeits are the uses late cancels and missed classes took (课包违约,
	// not takings), Unforfeits those given back; by the day they happened.
	Forfeits      int   `json:"forfeits"`
	ForfeitAmount int64 `json:"forfeit_amount"`
	Unforfeits    int   `json:"unforfeits"`
	UnforfeitAmt  int64 `json:"unforfeit_amount"`
}

func packRecon(ctx context.Context, q Querier, branchID int64, brands []int64, w reconWin, out *ReconPacks) error {
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+w.in("o.paid_at")+`), COALESCE(sum(o.pack_paid), 0),
			COALESCE(sum(o.pack_principal_paid), 0), COALESCE(sum(o.pack_discount_paid), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+w.paid()+` AND o.pack_paid > 0`,
		branchID, w.from, w.to, brands).Scan(&out.Orders, &out.Paid, &out.Principal, &out.Discount); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(r.pack_part), 0) FROM order_refunds r JOIN orders o ON o.id = r.order_id
		JOIN branches b ON b.id = r.branch_id WHERE r.branch_id = $1 AND `+w.in("r.created_at")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`, branchID, w.from, w.to, brands).Scan(&out.Returned); err != nil {
		return err
	}
	if brands != nil {
		// cards are the store's, not a brand's
		return nil
	}
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(c.price), 0),
			COALESCE(sum(c.price) FILTER (WHERE c.pay_type = 'cash'), 0),
			COALESCE(sum(c.price) FILTER (WHERE c.pay_type = 'card'), 0),
			COALESCE(sum(c.price) FILTER (WHERE c.pay_type = 'online'), 0)
		FROM customer_packs c JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND c.paid_at IS NOT NULL AND `+w.in("c.paid_at"), branchID, w.from, w.to).
		Scan(&out.Sold, &out.SoldPaid, &out.Cash, &out.Card, &out.Online); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(c.refund_paid), 0),
			COALESCE(sum(c.refund_paid) FILTER (WHERE c.refund_pay_type = 'cash'), 0), COALESCE(sum(c.refund_kept), 0)
		FROM customer_packs c JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND c.refunded_at IS NOT NULL AND `+w.in("c.refunded_at"), branchID, w.from, w.to).
		Scan(&out.Refunds, &out.PaidOut, &out.PaidCash, &out.Kept); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(f.principal), 0)
		FROM pack_forfeits f JOIN branches b ON b.id = f.branch_id
		WHERE f.branch_id = $1 AND `+w.in("f.created_at"), branchID, w.from, w.to).Scan(&out.Forfeits, &out.ForfeitAmount); err != nil {
		return err
	}
	return q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(f.principal), 0)
		FROM pack_forfeits f JOIN branches b ON b.id = f.branch_id
		WHERE f.branch_id = $1 AND f.returned_at IS NOT NULL AND `+w.in("f.returned_at"), branchID, w.from, w.to).
		Scan(&out.Unforfeits, &out.UnforfeitAmt)
}
