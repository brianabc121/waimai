package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Pushed platform orders (docs/OPEN_API_DESIGN.md §7): a partner pushes an
// order a customer placed and paid on its platform into the store that is
// connected to the platform's number of the shop. The order is a platform
// order like one staff copy from the platform's tablet, with two changes:
// each line is at the platform's own unit price (rule KF1: the platform
// sold it at that price; ours may differ), and what the platform says the
// customer paid is kept beside what we work out (KF3), never refused for
// it. A line whose item we cannot tell hangs on the store's 未对应商品
// (KF4). The platform's number of an order is one order for ever (KF2).

const (
	// pushBodyDays is how long what was pushed is kept, sealed (§9.3).
	pushBodyDays = 30
	// PushCommissionReason is the reason on a commission the platform gave.
	PushCommissionReason = "平台推送"
	pushMaxLines         = 100
)

// PushInput is a pushed order (§7.4). Amounts are in cents of the store's
// currency.
type PushInput struct {
	PlatformOrderNo string       `json:"platform_order_no"`
	Platform        string       `json:"platform"`
	ShopRef         string       `json:"shop_ref"`
	PlacedAt        *time.Time   `json:"placed_at"`
	Pickup          string       `json:"pickup"` // platform_rider (default) or customer
	ScheduledFor    *time.Time   `json:"scheduled_for"`
	Currency        string       `json:"currency"`
	Customer        PushCustomer `json:"customer"`
	Items           []PushLine   `json:"items"`
	PackagingFee    int64        `json:"packaging_fee"`
	MerchantPromo   int64        `json:"merchant_promo"`
	PlatformPromo   int64        `json:"platform_promo"`
	// CustomerPaid is what the platform says the customer paid (KF3).
	CustomerPaid *int64 `json:"customer_paid"`
	// Commission is what the platform takes, when it says (KF5).
	Commission *int64 `json:"commission"`
	Note       string `json:"note"`
}

// PushCustomer is who ordered, as the platform shows them (masked).
type PushCustomer struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// PushLine is one line as pushed: UnitPrice is one of it, the options'
// extra prices in it already.
type PushLine struct {
	Ref       string       `json:"ref"`
	Code      string       `json:"code"`
	Name      string       `json:"name"`
	Qty       int          `json:"qty"`
	UnitPrice *int64       `json:"unit_price"`
	Options   []PushOption `json:"options"`
	Note      string       `json:"note"`
}

// PushOption is a choice on a pushed line; its price only says what it was.
type PushOption struct {
	Ref   string `json:"ref"`
	Code  string `json:"code"`
	Name  string `json:"name"`
	Qty   int    `json:"qty"`
	Price int64  `json:"price"`
}

// PushResult is what the partner is told of a pushed order.
type PushResult struct {
	// OrderID is the order's platform-wide number (订单编号), never our
	// running number (docs/ORDER_NO_DESIGN.md §5.2, §6.4): the one the
	// partner's support and ours name the order by
	OrderID  string `json:"order_id"`
	PublicNo string `json:"public_no"`
	// DaySeq is the store's number of the day once it took the order on
	// (docs/ORDER_SEQ_DESIGN.md §5.4): what its kitchen and counter call it.
	DaySeq          *int       `json:"day_seq,omitempty"`
	PlatformOrderNo string     `json:"platform_order_no"`
	ShopRef         string     `json:"shop_ref"`
	Status          string     `json:"status"`
	AmountCheck     string     `json:"amount_check"`
	PlatformPaid    int64      `json:"platform_paid"`
	OurTotal        int64      `json:"our_total"`
	Difference      int64      `json:"difference"`
	Total           int64      `json:"total"`
	Currency        string     `json:"currency"`
	Commission      int64      `json:"commission"`
	Deducted        int64      `json:"deducted"`
	Payout          int64      `json:"payout"`
	UnmatchedLines  int        `json:"unmatched_lines"`
	RiderStatus     string     `json:"rider_status"`
	CancelReason    string     `json:"cancel_reason,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ReadyAt         *time.Time `json:"ready_at"`
	Replayed        bool       `json:"replayed"`
	// TypedFirst: the store had typed this order in from the platform's
	// tablet before it came: the push hangs on that order, nothing new was
	// made, the amounts are the store's (review a8647ba E-3).
	TypedFirst bool `json:"typed_first"`
	Ignored    bool `json:"ignored,omitempty"`
	// BranchID is the store's, for the request log only.
	BranchID int64 `json:"-"`

	orderID int64
}

func pushText(s string, max int, field string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", OpenFieldError(field, fmt.Sprintf("at most %d characters", max))
	}
	return s, nil
}

// check puts the pushed order in shape, field by field.
func (in *PushInput) check() error {
	in.PlatformOrderNo = strings.TrimSpace(in.PlatformOrderNo)
	// no / in it: the number is in the address of the order's other calls
	if !platformNoRe.MatchString(in.PlatformOrderNo) || strings.Contains(in.PlatformOrderNo, "/") {
		return OpenFieldError("platform_order_no", "the platform's number of the order: 1 to 40 letters, digits or - _ # . and spaces")
	}
	in.ShopRef = strings.TrimSpace(in.ShopRef)
	if in.ShopRef == "" {
		return OpenFieldError("shop_ref", "the platform's number of the shop")
	}
	switch in.Pickup {
	case "", "platform_rider", "rider":
		in.Pickup = "rider"
	case "customer":
	default:
		return OpenFieldError("pickup", "platform_rider or customer")
	}
	var err error
	if in.Customer.Name, err = pushText(in.Customer.Name, 60, "customer.name"); err != nil {
		return err
	}
	// the number as it came: never a reason to refuse the order (it is
	// often hidden in part or a relay number); only cut to 40 characters
	in.Customer.Phone = truncRunes(strings.TrimSpace(in.Customer.Phone), 40)
	if in.Note, err = pushText(in.Note, 300, "note"); err != nil {
		return err
	}
	if len(in.Items) == 0 {
		return OpenFieldError("items", "at least one line")
	}
	if len(in.Items) > pushMaxLines {
		return OpenFieldError("items", fmt.Sprintf("at most %d lines", pushMaxLines))
	}
	for i := range in.Items {
		l := &in.Items[i]
		f := fmt.Sprintf("items[%d].", i)
		if l.Ref, err = pushText(l.Ref, 80, f+"ref"); err != nil {
			return err
		}
		if l.Code, err = pushText(l.Code, 40, f+"code"); err != nil {
			return err
		}
		if l.Name, err = pushText(l.Name, 80, f+"name"); err != nil {
			return err
		}
		if l.Name == "" {
			return OpenFieldError(f+"name", "the line's name")
		}
		if l.Note, err = pushText(l.Note, 200, f+"note"); err != nil {
			return err
		}
		if l.Qty < 1 || l.Qty > 999 {
			return OpenFieldError(f+"qty", "1 to 999")
		}
		if l.UnitPrice == nil || *l.UnitPrice < 0 || *l.UnitPrice > 100_000_000 {
			return OpenFieldError(f+"unit_price", "one of it, options included, in cents: 0 to 100000000")
		}
		if len(l.Options) > 30 {
			return OpenFieldError(f+"options", "at most 30")
		}
		for j := range l.Options {
			o := &l.Options[j]
			g := fmt.Sprintf("%soptions[%d].", f, j)
			if o.Code, err = pushText(o.Code, 40, g+"code"); err != nil {
				return err
			}
			if o.Name, err = pushText(o.Name, 80, g+"name"); err != nil {
				return err
			}
			if o.Ref, err = pushText(o.Ref, 80, g+"ref"); err != nil {
				return err
			}
			if o.Name == "" && o.Code == "" {
				return OpenFieldError(g+"name", "the option's name")
			}
			if o.Qty < 0 || o.Qty > 99 {
				return OpenFieldError(g+"qty", "0 to 99")
			}
		}
	}
	for f, v := range map[string]int64{"packaging_fee": in.PackagingFee, "merchant_promo": in.MerchantPromo,
		"platform_promo": in.PlatformPromo} {
		if v < 0 || v > 100_000_000 {
			return OpenFieldError(f, "0 to 100000000 cents")
		}
	}
	if in.CustomerPaid == nil || *in.CustomerPaid < 0 || *in.CustomerPaid > 1_000_000_000 {
		return OpenFieldError("customer_paid", "what the customer paid on the platform, in cents")
	}
	if in.Commission != nil && (*in.Commission < 0 || *in.Commission > 100_000_000) {
		return OpenFieldError("commission", "0 to 100000000 cents")
	}
	return nil
}

// pushPlatform is the platform a push names, of the partner's: by its
// prefix or name, or the partner's only one when it names none.
func pushPlatform(ctx context.Context, q Querier, p *OpenPartner, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		if len(p.PlatformIDs) == 1 {
			return p.PlatformIDs[0], nil
		}
		return 0, OpenFieldError("platform", "say which platform: you push for several")
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE id = ANY($1)
		AND (lower(prefix) = lower($2) OR lower(name) = lower($2) OR lower(replace(name, ' ', '')) = lower(replace($2, ' ', '')))
		ORDER BY id LIMIT 1`, p.PlatformIDs, name).Scan(&id)
	if isNoRows(err) {
		return 0, OpenFieldError("platform", "not a platform you push orders for: "+name)
	}
	return id, err
}

// placeholderItem is the store's 未对应商品 (§7.5): made the first time.
func placeholderItem(ctx context.Context, tx pgx.Tx, branchID int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND placeholder`, branchID).Scan(&id)
	if err == nil || !isNoRows(err) {
		return id, err
	}
	var cat int64
	if err := tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort, archived)
		VALUES ($1, '未对应商品', 'Not matched', 9999, true) RETURNING id`, branchID).Scan(&cat); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, price, published, archived, kind,
		needs_prep, delivery_available, pickup_available, dine_in_available, placeholder)
		VALUES ($1, $2, '未对应商品', 'Not matched', 0, false, true, 'goods', true, false, false, false, true)
		ON CONFLICT (branch_id) WHERE placeholder DO NOTHING RETURNING id`, branchID, cat).Scan(&id)
	if isNoRows(err) {
		// made at the same moment by another push
		err = tx.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND placeholder`, branchID).Scan(&id)
	}
	return id, err
}

// pushedLine is a pushed line matched to ours.
type pushedLine struct {
	in      PushLine
	matched string // code, map, none
	line    QuoteLine
}

// matchPushLines finds our item of each line (§7.5, Q9): by our code, by
// the platform's number matched before, or the 未对应商品. A line is priced
// at its unit price as pushed (KF1); its options are what the kitchen
// reads, priced in the line already. A brand with a menu of its own finds
// by code only the goods it sells, and names them as it does, the store's
// name kept beside as an order of staff or a customer has it (review
// a8647ba E2-8).
func matchPushLines(ctx context.Context, tx pgx.Tx, branchID int64, brand *Brand, platformID int64, platformName string, items []PushLine) ([]pushedLine, error) {
	out := make([]pushedLine, 0, len(items))
	var placeholder int64
	for _, l := range items {
		pl := pushedLine{in: l, matched: "none"}
		var id int64
		var name, nameEn, baseName string
		var prep bool
		err := pgx.ErrNoRows
		if l.Code != "" {
			err = tx.QueryRow(ctx, `SELECT i.id, i.name, i.name_en, i.needs_prep FROM menu_items i WHERE i.branch_id=$1
				AND upper(i.code) = upper($2) AND i.code <> '' AND NOT i.archived AND NOT i.placeholder AND i.kind = 'goods'
				AND (NOT $3 OR EXISTS (SELECT 1 FROM brand_items bi WHERE bi.brand_id = $4 AND bi.item_id = i.id))
				ORDER BY i.id LIMIT 1`, branchID, l.Code, brand.OwnMenu, brand.ID).Scan(&id, &name, &nameEn, &prep)
			if err == nil {
				pl.matched = "code"
			}
		}
		if isNoRows(err) && l.Ref != "" {
			err = tx.QueryRow(ctx, `SELECT i.id, i.name, i.name_en, i.needs_prep FROM platform_item_maps m
				JOIN menu_items i ON i.id = m.item_id AND NOT i.archived
				WHERE m.branch_id=$1 AND m.brand_id=$2 AND m.platform_id=$3 AND m.ref=$4`,
				branchID, brand.ID, platformID, l.Ref).Scan(&id, &name, &nameEn, &prep)
			if err == nil {
				pl.matched = "map"
			}
		}
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if pl.matched != "none" && brand.OwnMenu {
			// the brand's name of it, as brandItems gives it
			var bName, bNameEn string
			err := tx.QueryRow(ctx, `SELECT name, name_en FROM brand_items WHERE brand_id=$1 AND item_id=$2`, brand.ID, id).Scan(&bName, &bNameEn)
			switch {
			case err != nil && !isNoRows(err):
				return nil, err
			case err != nil:
			case bName != "" && bName != name:
				baseName, name, nameEn = name, bName, bNameEn
			case bNameEn != "":
				nameEn = bNameEn
			}
		}
		note := l.Note
		if pl.matched == "none" {
			if placeholder == 0 {
				if placeholder, err = placeholderItem(ctx, tx, branchID); err != nil {
					return nil, err
				}
			}
			id, prep = placeholder, true
			name = truncateRunes(l.Name+"（"+platformName+"）", 80)
			nameEn = name
		}
		opts := []LineOption{}
		unknown := []string{}
		for _, o := range l.Options {
			lo := LineOption{Name: o.Name, NameEn: o.Name}
			if o.Qty > 1 {
				lo.Qty = o.Qty
			}
			known := false
			if pl.matched != "none" && (o.Code != "" || o.Name != "") {
				// the item's own option: by its code, else by its name (in
				// either language); its price is in the line's already
				err := tx.QueryRow(ctx, `SELECT o.id, g.name, g.name_en, o.name, o.name_en FROM options o
					JOIN option_groups g ON g.id = o.group_id
					WHERE g.item_id=$1 AND ((o.code <> '' AND upper(o.code) = upper($2))
						OR ($3 <> '' AND (lower(o.name) = lower($3) OR (o.name_en <> '' AND lower(o.name_en) = lower($3)))))
					ORDER BY o.code <> '' AND upper(o.code) = upper($2) DESC, g.sort, o.sort, o.id LIMIT 1`,
					id, o.Code, strings.TrimSpace(o.Name)).Scan(&lo.OptionID, &lo.Group, &lo.GroupEn, &lo.Name, &lo.NameEn)
				if err == nil {
					known = true
				} else if !isNoRows(err) {
					return nil, err
				}
				if known && o.Qty > 1 {
					lo.Name += " ×" + strconv.Itoa(o.Qty)
					lo.NameEn += " ×" + strconv.Itoa(o.Qty)
				}
			}
			if !known {
				n := o.Name
				if n == "" {
					n = o.Code
				}
				if o.Qty > 1 {
					n += " ×" + strconv.Itoa(o.Qty)
				}
				unknown = append(unknown, n)
				continue
			}
			opts = append(opts, lo)
		}
		if len(unknown) > 0 {
			extra := "未对应选项：" + strings.Join(unknown, "、")
			if note != "" {
				note = extra + "；" + note
			} else {
				note = extra
			}
			note = truncateRunes(note, 300)
		}
		unit := *l.UnitPrice
		pl.line = QuoteLine{ItemID: id, Name: name, NameEn: nameEn, UnitPrice: unit, Qty: l.Qty, LineTotal: unit * int64(l.Qty),
			Options: opts, Note: note, NoteTags: []LineNoteTag{}, NeedsPrep: prep, BaseName: baseName}
		out = append(out, pl)
	}
	return out, nil
}

// PushOrder takes a pushed order (§7.2 ①). The same number of the partner
// on the same platform again is answered with the order made the first time
// (replayed), the order unchanged whatever came this time (KF2): an
// aggregator's two platforms may give the same number, each is its own order
// (review a8647ba E-1). raw is what came, kept sealed for 30 days.
func (a *App) PushOrder(ctx context.Context, p *OpenPartner, in PushInput, raw []byte) (*PushResult, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	if raw == nil {
		raw, _ = json.Marshal(in)
	}
	actor := partnerActor(p)
	var orderID int64
	replayed := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		platformID, err := pushPlatform(ctx, tx, p, in.Platform)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			fmt.Sprintf("platform-push:%d:%d:%s", p.ID, platformID, in.PlatformOrderNo)); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT order_id FROM platform_pushes WHERE partner_id=$1 AND platform_id=$2 AND platform_order_no=$3`,
			p.ID, platformID, in.PlatformOrderNo).Scan(&orderID)
		if err == nil {
			replayed = true
			return nil
		} else if !isNoRows(err) {
			return err
		}
		shop, err := partnerShopIn(ctx, tx, p, platformID, in.ShopRef)
		if err != nil {
			return err
		}
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, shop.branchID))
		if err != nil {
			return err
		}
		if in.Currency != "" && !strings.EqualFold(in.Currency, b.Currency) {
			return ErrD(http.StatusUnprocessableEntity, "CURRENCY_MISMATCH", "the store sells in "+b.Currency,
				map[string]any{"field": "currency", "currency": b.Currency})
		}
		brand, err := loadBrand(ctx, tx, b.ID, shop.brandID)
		if err != nil {
			return err
		}
		list, err := branchPlatforms(ctx, tx, b.ID, brand.ID, false)
		if err != nil {
			return err
		}
		var bp *BranchPlatform
		for i := range list {
			if list[i].ID == shop.platformID {
				bp = &list[i]
			}
		}
		if bp == nil {
			return ErrStoreNotBound
		}
		// the store stopped selling on the platform (设置 › 外卖平台), or the
		// platform is off: its orders are not taken, as staff typing one are
		// told (review a8647ba E-4); a store paused for a while still takes
		// them (§7.8)
		if !bp.Enabled || !bp.Active {
			return ErrD(http.StatusUnprocessableEntity, "PLATFORM_OFF", "the store does not sell on "+bp.Name+" now",
				map[string]any{"shop_ref": shop.ShopRef})
		}
		// staff typed this order in from the platform's tablet already (the
		// same number of the platform the same business day): the push hangs
		// on that order instead of making a second one (review a8647ba E-3).
		// The lock is the one staff take typing it in.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			fmt.Sprintf("platform-no:%d:%d:%s", b.ID, bp.ID, strings.ToLower(in.PlatformOrderNo))); err != nil {
			return err
		}
		typed, err := platformDuplicate(ctx, tx, b, bp.ID, in.PlatformOrderNo)
		if err != nil {
			return err
		}
		if typed != nil {
			orderID = typed.OrderID
			return a.hangPushOn(ctx, tx, p, b, bp, shop, in, raw, typed)
		}
		// a merchant that can only look for what it owes the platform takes
		// no new order, a pushed one neither (docs/PLATFORM_FEE_DESIGN.md
		// §4.14, FW13). The partner is told the store does not sell now,
		// not why; its status read says paused (shopStatus).
		if b.FeeLocked {
			return ErrD(http.StatusUnprocessableEntity, "PLATFORM_OFF", "the store does not sell on "+bp.Name+" now",
				map[string]any{"shop_ref": shop.ShopRef})
		}
		pp, err := loadPlatformPricer(ctx, tx, b.ID, bp.ID, bp.Markup, bp.RoundStep, brand.IsMain)
		if err != nil {
			return err
		}
		pushed, err := matchPushLines(ctx, tx, b.ID, brand, bp.ID, bp.Name, in.Items)
		if err != nil {
			return err
		}
		lines := make([]QuoteLine, len(pushed))
		var sub int64
		unmatched := 0
		for i, l := range pushed {
			lines[i] = l.line
			sub += l.line.LineTotal
			if l.matched == "none" {
				unmatched++
			}
		}
		if in.MerchantPromo > sub {
			return OpenFieldError("merchant_promo", "the store's offer is more than the lines")
		}
		po := PlatformOrderInput{PlatformID: bp.ID, BrandID: brand.ID, PlatformNo: in.PlatformOrderNo, Pickup: in.Pickup,
			ScheduledFor: in.ScheduledFor, CustomerName: in.Customer.Name, CustomerPhoneRaw: in.Customer.Phone, Note: in.Note, PackagingFee: in.PackagingFee,
			// a number that reads as one (often it is hidden in part) is
			// also kept whole as the number to call (Q9): not as the
			// order's customer_phone, which a customer signing in with it
			// would take the order by
			ContactPhone:  keptPhone(in.Customer.Phone, b.CountryCode),
			MerchantPromo: in.MerchantPromo, PlatformPromo: in.PlatformPromo, Commission: in.Commission}
		if in.Commission != nil {
			po.CommissionReason = PushCommissionReason
		}
		cur, err := platformMoney(b, bp, brand, pp, po, lines)
		if err != nil {
			if ae, ok := err.(*Error); ok && ae.Code == "VALIDATION" && strings.Contains(ae.Message, "platform's discount") {
				return OpenFieldError("platform_promo", "the platform's discount is more than the order")
			}
			return err
		}
		if cur.Payout < 0 {
			return OpenFieldError("commission", "the commission is more than the store receives for this order")
		}
		check := "ok"
		if cur.Totals.Total != *in.CustomerPaid {
			check = "mismatch"
		}
		var lineIDs []int64
		if orderID, lineIDs, err = insertPlatformOrder(ctx, tx, a, b, actor, cur, po, "platform_push"); err != nil {
			return err
		}
		body, err := a.seal(ctx, "platform_push", pushBodyWhat(orderID), raw)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform_pushes (order_id, partner_id, branch_id, platform_id, platform_order_no,
			shop_ref, platform_paid, our_total, amount_check, unmatched_lines, commission_given, body, accept_mode)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, orderID, p.ID, b.ID, bp.ID, in.PlatformOrderNo, shop.ShopRef,
			*in.CustomerPaid, cur.Totals.Total, check, unmatched, in.Commission, body, p.AcceptMode); err != nil {
			return err
		}
		for i, l := range pushed {
			if _, err := tx.Exec(ctx, `INSERT INTO platform_push_lines (order_item_id, order_id, seq, ref, code, name, qty,
				unit_price, matched) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, lineIDs[i], orderID, i+1, l.in.Ref, l.in.Code, l.in.Name,
				l.in.Qty, *l.in.UnitPrice, l.matched); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, b.ID, orderID, actor, "order.platform_pushed", map[string]any{"partner_id": p.ID,
			"partner": p.Name, "platform": bp.Name, "platform_no": in.PlatformOrderNo, "total": cur.Totals.Total,
			"platform_paid": *in.CustomerPaid, "amount_check": check, "unmatched_lines": unmatched,
			"commission": cur.Commission, "commission_given": in.Commission != nil}); err != nil {
			return err
		}
		// auto: taken on the platform already, straight to the kitchen; store:
		// staff accept or reject it here (§7.8), the order desk told at once
		// as of any new order (review a8647ba E2-1)
		if p.AcceptMode == "store" {
			return notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
		}
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return a.acceptTx(ctx, tx, o, actor)
	})
	if err != nil {
		return nil, err
	}
	r, err := a.pushResult(ctx, a.DB, p, orderID)
	if err != nil {
		return nil, err
	}
	r.Replayed = replayed
	return r, nil
}

// hangPushOn records a push of an order staff typed in already: the order
// stays as staff made it (its lines, amounts and commission are theirs), the
// push only says which partner's number it is, so that the platform's
// cancel, rider and adjustments find it. our_total is what the order came to
// when it was made (KF3), 金额不符 when the platform says otherwise.
func (a *App) hangPushOn(ctx context.Context, tx pgx.Tx, p *OpenPartner, b *Branch, bp *BranchPlatform, shop *PartnerShop,
	in PushInput, raw []byte, typed *PlatformDuplicate) error {
	var pushed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1)`, typed.OrderID).Scan(&pushed); err != nil {
		return err
	}
	if pushed {
		// pushed by another partner of the same platform (the shop was
		// connected again since): one order has one push
		return ErrD(http.StatusConflict, "DUPLICATE", "this platform order came already", typed)
	}
	var ours int64
	if err := tx.QueryRow(ctx, `SELECT e.total FROM order_money_events e WHERE e.order_id = $1 AND e.tx = (SELECT f.tx
		FROM order_money_events f WHERE f.order_id = $1 ORDER BY f.id LIMIT 1) ORDER BY e.id DESC LIMIT 1`, typed.OrderID).Scan(&ours); err != nil {
		return err
	}
	check := "ok"
	if ours != *in.CustomerPaid {
		check = "mismatch"
	}
	body, err := a.seal(ctx, "platform_push", pushBodyWhat(typed.OrderID), raw)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO platform_pushes (order_id, partner_id, branch_id, platform_id, platform_order_no,
		shop_ref, platform_paid, our_total, amount_check, unmatched_lines, commission_given, body, accept_mode, typed_first)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,0,NULL,$10,$11,true)`, typed.OrderID, p.ID, b.ID, bp.ID, in.PlatformOrderNo, shop.ShopRef,
		*in.CustomerPaid, ours, check, body, p.AcceptMode); err != nil {
		return err
	}
	if err := audit(ctx, tx, b.ID, typed.OrderID, partnerActor(p), "order.platform_push_typed", map[string]any{"partner_id": p.ID,
		"partner": p.Name, "platform": bp.Name, "platform_no": in.PlatformOrderNo, "total": ours,
		"platform_paid": *in.CustomerPaid, "amount_check": check}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: b.ID, OrderID: typed.OrderID})
}

func pushBodyWhat(orderID int64) string {
	return "platform_pushes.body:" + strconv.FormatInt(orderID, 10)
}

// pushResult is a pushed order as its partner sees it.
func (a *App) pushResult(ctx context.Context, q Querier, p *OpenPartner, orderID int64) (*PushResult, error) {
	var r PushResult
	var acc, ful, pack string
	err := q.QueryRow(ctx, `SELECT pp.order_id, o.order_no, o.public_no, pp.platform_order_no, pp.shop_ref, pp.amount_check, pp.platform_paid,
		pp.our_total, o.total, o.currency, pp.unmatched_lines, pp.rider_status, pp.cancel_reason, pp.created_at, o.packed_at,
		o.acceptance_status, o.fulfillment_status, o.packing_status, o.branch_id, pp.typed_first, o.day_seq
		FROM platform_pushes pp JOIN orders o ON o.id = pp.order_id WHERE pp.order_id=$1 AND pp.partner_id=$2`, orderID, p.ID).
		Scan(&r.orderID, &r.OrderID, &r.PublicNo, &r.PlatformOrderNo, &r.ShopRef, &r.AmountCheck, &r.PlatformPaid, &r.OurTotal, &r.Total,
			&r.Currency, &r.UnmatchedLines, &r.RiderStatus, &r.CancelReason, &r.CreatedAt, &r.ReadyAt, &acc, &ful, &pack, &r.BranchID,
			&r.TypedFirst, &r.DaySeq)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	r.Difference = r.OurTotal - r.PlatformPaid
	r.Status = pushStatus(acc, ful, pack)
	info, err := platformInfo(ctx, q, []int64{orderID})
	if err != nil {
		return nil, err
	}
	if x := info[orderID]; x != nil {
		r.Commission, r.Deducted, r.Payout = x.Commission, x.Deducted, x.Payout
	}
	return &r, nil
}

// pushStatus is an order's state in the partner's words.
func pushStatus(acceptance, fulfillment, packing string) string {
	switch {
	case acceptance == "pending":
		return "pending"
	case acceptance == "rejected":
		return "rejected"
	case acceptance == "cancelled":
		return "cancelled"
	case fulfillment == "picked_up":
		return "completed"
	case packing == "packed":
		return "ready"
	}
	return "accepted"
}

// PushRef names a partner's order: its number, and the platform when the
// partner pushes for several (two of them may give the same number: review
// a8647ba E-1).
type PushRef struct {
	No       string
	Platform string
}

// pushOrderOf is the order of a partner's number. Without the platform, a
// number two of the partner's platforms gave is not guessed.
func pushOrderOf(ctx context.Context, q Querier, p *OpenPartner, ref PushRef) (int64, error) {
	var platformID int64
	if strings.TrimSpace(ref.Platform) != "" {
		var err error
		if platformID, err = pushPlatform(ctx, q, p, ref.Platform); err != nil {
			return 0, err
		}
	}
	rows, err := q.Query(ctx, `SELECT order_id FROM platform_pushes WHERE partner_id=$1 AND platform_order_no=$2
		AND ($3 = 0 OR platform_id = $3) ORDER BY order_id LIMIT 2`, p.ID, strings.TrimSpace(ref.No), platformID)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	switch len(ids) {
	case 0:
		return 0, Err(http.StatusNotFound, "ORDER_NOT_FOUND", "no order of yours has this number")
	case 1:
		return ids[0], nil
	}
	return 0, ErrD(http.StatusConflict, "PLATFORM_NEEDED", "two of your platforms gave this number: say which with ?platform=",
		map[string]any{"field": "platform"})
}

// PushedOrder is the partner's look at one of its orders (§7.2 ⑦).
func (a *App) PushedOrder(ctx context.Context, p *OpenPartner, no PushRef) (*PushResult, error) {
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	return a.pushResult(ctx, a.DB, p, id)
}

// PushCancel is the platform cancelling an order (§7.2 ⑤): the customer
// or the platform called it off. Already handed over, or taken away by the
// platform's rider (handed over or not: review a8647ba E-5):
// ALREADY_DELIVERED, the platform takes the money back with an adjustment
// instead. Cancelled already: the same answer again.
func (a *App) PushCancel(ctx context.Context, p *OpenPartner, no PushRef, reason string, at *time.Time) (*PushResult, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 1 || n > 200 {
		return nil, OpenFieldError("reason", "why, in 1 to 200 characters")
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	actor := partnerActor(p)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		var rider string
		if err := tx.QueryRow(ctx, `SELECT rider_status FROM platform_pushes WHERE order_id=$1`, id).Scan(&rider); err != nil {
			return err
		}
		switch {
		case o.Acceptance == "cancelled" || o.Acceptance == "rejected":
			return nil
		case o.Fulfillment == "picked_up" || rider == "picked_up" || rider == "delivered":
			return Err(http.StatusConflict, "ALREADY_DELIVERED", "the order was handed over already; take the money back with an adjustment")
		}
		// first: the platform called it off, it is not told back (order.cancelled_by_store)
		if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET cancelled_at=COALESCE($2, now()), cancel_reason=$3 WHERE order_id=$1`,
			id, at, reason); err != nil {
			return err
		}
		return a.closeOrder(ctx, tx, o, "cancelled", "平台取消："+reason, actor)
	})
	if err != nil {
		return nil, err
	}
	return a.pushResult(ctx, a.DB, p, id)
}

// PushRiderInput is what the platform says of its rider (§7.2 ④).
type PushRiderInput struct {
	Status     string     `json:"status"` // assigned, arrived, picked_up, delivered, failed
	RiderName  string     `json:"rider_name"`
	OccurredAt *time.Time `json:"occurred_at"`
}

var pushRiderOrder = map[string]int{"assigned": 1, "arrived": 2, "picked_up": 3, "delivered": 4, "failed": 4}

// pushClockSkew is how far ahead of ours a platform's clock may be.
const pushClockSkew = 2 * time.Minute

// riderBehind says a rider update at at is behind the one kept: older
// (but a status further on within pushClockSkew of it is two clocks a
// little apart: it stands, at the kept time); at the same time and not
// further on; or going back from taken away. It returns the time to keep.
func riderBehind(status string, at time.Time, kept string, keptAt time.Time) (bool, time.Time) {
	rank, keptRank := pushRiderOrder[status], pushRiderOrder[kept]
	switch {
	case (kept == "picked_up" || kept == "delivered") && rank < keptRank:
		return true, at
	case at.Before(keptAt) && rank > keptRank && keptAt.Sub(at) <= pushClockSkew:
		return false, keptAt
	case at.Before(keptAt):
		return true, at
	case at.Equal(keptAt) && rank < keptRank:
		return true, at
	}
	return false, at
}

// PushRider notes the platform's rider. An update older than the newest
// one kept is ignored (§7.7). A time ahead of ours by more than
// pushClockSkew is taken as now; a status further on stands at the same
// time or up to pushClockSkew before the kept one (one update with the
// platform's time, the next without, ours); and once the rider took the
// order away (picked_up, delivered) no earlier status goes back over it
// (review a8647ba E-6). When the rider
// took a packed order away the order is handed over, as staff would tap it.
func (a *App) PushRider(ctx context.Context, p *OpenPartner, no PushRef, in PushRiderInput) (*PushResult, error) {
	if _, ok := pushRiderOrder[in.Status]; !ok {
		return nil, OpenFieldError("status", "assigned, arrived, picked_up, delivered or failed")
	}
	name, err := pushText(in.RiderName, 60, "rider_name")
	if err != nil {
		return nil, err
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	at := time.Now()
	if in.OccurredAt != nil && !in.OccurredAt.After(at.Add(pushClockSkew)) {
		at = *in.OccurredAt
	}
	ignored := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		var last *time.Time
		var kept string
		if err := tx.QueryRow(ctx, `SELECT rider_at, rider_status FROM platform_pushes WHERE order_id=$1 FOR UPDATE`, id).Scan(&last, &kept); err != nil {
			return err
		}
		if last != nil {
			var behind bool
			if behind, at = riderBehind(in.Status, at, kept, *last); behind {
				ignored = true
				return nil
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET rider_status=$2, rider_name=CASE WHEN $3 <> '' THEN $3 ELSE rider_name END,
			rider_at=$4 WHERE order_id=$1`, id, in.Status, name, at); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, id, partnerActor(p), "order.platform_rider",
			map[string]any{"status": in.Status, "rider": name}); err != nil {
			return err
		}
		if (in.Status == "picked_up" || in.Status == "delivered") && o.Acceptance == "accepted" && o.Fulfillment == "awaiting_pickup" {
			return a.handoff(ctx, tx, o, partnerActor(p))
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: id})
	})
	if err != nil {
		return nil, err
	}
	r, err := a.pushResult(ctx, a.DB, p, id)
	if err != nil {
		return nil, err
	}
	r.Ignored = ignored
	return r, nil
}

// PushAdjustInput is money the platform took back from the store after the
// order (§7.2 ⑥): Ref is the platform's number of it, so that it is
// recorded once.
type PushAdjustInput struct {
	Amount int64  `json:"amount"`
	Reason string `json:"reason"`
	Ref    string `json:"ref"`
}

// PushAdjust records what the platform took back as a platform deduction
// (KF5: what RecordPlatformDeduction does for staff, D7 and D11 as ever).
// Its number is kept as long as the order: the same number again, however
// late, is the same deduction, and with another amount a conflict (review
// a8647ba E2-5).
func (a *App) PushAdjust(ctx context.Context, p *OpenPartner, no PushRef, in PushAdjustInput) (*PushResult, error) {
	ref, err := pushText(in.Ref, 80, "ref")
	if err != nil {
		return nil, err
	}
	if ref == "" {
		return nil, OpenFieldError("ref", "your number of the adjustment")
	}
	reason, err := pushText(in.Reason, 180, "reason")
	if err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, OpenFieldError("reason", "why")
	}
	if in.Amount <= 0 || in.Amount > 100_000_000 {
		return nil, OpenFieldError("amount", "more than 0, in cents")
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	actor := partnerActor(p)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		var had int64
		err = tx.QueryRow(ctx, `SELECT amount FROM platform_adjust_refs WHERE order_id=$1 AND ref=$2`, id, ref).Scan(&had)
		if err == nil {
			if had != in.Amount {
				return ErrD(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "this adjustment number was recorded with another amount",
					map[string]any{"field": "ref", "amount": had})
			}
			return nil
		} else if !isNoRows(err) {
			return err
		}
		refundID, err := recordPlatformDeduction(ctx, tx, o, in.Amount, PushCommissionReason+"："+reason, actor)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform_adjust_refs (order_id, ref, partner_id, amount, refund_id)
			VALUES ($1,$2,$3,$4,$5)`, id, ref, p.ID, in.Amount, refundID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return a.pushResult(ctx, a.DB, p, id)
}
