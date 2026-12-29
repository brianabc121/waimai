package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Payment types, online payment methods and discounts at checkout
// (docs/CHECKOUT_DISCOUNT_DESIGN.md §5, §6).

// ---- online payment methods (platform) ----

// PayChannel is one online payment method of a country (GCash, Alipay, a bank
// transfer). Choosing it at checkout only records how the guest paid.
type PayChannel struct {
	ID      int64             `json:"id"`
	Country string            `json:"country"`
	Name    string            `json:"name"`
	Names   map[string]string `json:"names"`
	IconURL string            `json:"icon_url"`
	Sort    int               `json:"sort"`
	Active  bool              `json:"active"`
	// For the platform page: stores of the country that take it, and
	// payments made with it in the last 30 days.
	Stores int `json:"stores"`
	Uses   int `json:"uses"`
}

const payChannelCols = `c.id, c.country, c.name, c.names, c.icon_url, c.sort, c.active`

func scanChannels(rows pgx.Rows, extra bool) ([]PayChannel, error) {
	defer rows.Close()
	out := []PayChannel{}
	for rows.Next() {
		var c PayChannel
		var names []byte
		dest := []any{&c.ID, &c.Country, &c.Name, &names, &c.IconURL, &c.Sort, &c.Active}
		if extra {
			dest = append(dest, &c.Stores, &c.Uses)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		c.Names = map[string]string{}
		_ = json.Unmarshal(names, &c.Names)
		out = append(out, c)
	}
	return out, rows.Err()
}

// PayCountry is a country on the platform's payment page.
type PayCountry struct {
	Country  string `json:"country"`
	Channels int    `json:"channels"`
	Stores   int    `json:"stores"`
}

// PayCountries lists every country that has payment methods or stores.
func (a *App) PayCountries(ctx context.Context) ([]PayCountry, error) {
	// the stores still there: a country whose stores were all deleted was
	// listed with them, and the coupon page's list had dropped it (review
	// 21f1e0c B01-6)
	rows, err := a.DB.Query(ctx, `SELECT c, (SELECT count(*) FROM pay_channels p WHERE p.country = c),
		(SELECT count(*) FROM branches b WHERE upper(b.country_code) = c AND b.deleted_at IS NULL)
		FROM (SELECT country FROM pay_channels UNION SELECT upper(country_code) FROM branches
			WHERE country_code <> '' AND deleted_at IS NULL) x(c)
		ORDER BY 3 DESC, 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[PayCountry])
}

// ListPayChannels is the platform's list for one country, stopped ones included.
func (a *App) ListPayChannels(ctx context.Context, country string) ([]PayChannel, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	rows, err := a.DB.Query(ctx, `SELECT `+payChannelCols+`,
		(SELECT count(*) FROM branches b WHERE upper(b.country_code) = c.country AND b.deleted_at IS NULL
			AND NOT COALESCE(b.pay_settings->'off', '[]'::jsonb) @> to_jsonb(c.id)),
		(SELECT count(*) FROM orders o WHERE o.pay_channel_id = c.id AND o.created_at > now() - interval '30 days')
		FROM pay_channels c WHERE c.country=$1 ORDER BY c.sort, c.id`, country)
	if err != nil {
		return nil, err
	}
	return scanChannels(rows, true)
}

type PayChannelInput struct {
	Country string            `json:"country"`
	Name    string            `json:"name"`
	Names   map[string]string `json:"names"`
	IconURL string            `json:"icon_url"`
	Active  bool              `json:"active"`
}

// SavePayChannel adds (id 0) or edits a payment method. A method that was
// used is never deleted, only stopped, so old orders keep their name.
func (a *App) SavePayChannel(ctx context.Context, actor AdminActor, id int64, in PayChannelInput) (int64, error) {
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Country) != 2 || in.Country[0] < 'A' || in.Country[0] > 'Z' || in.Country[1] < 'A' || in.Country[1] > 'Z' {
		return 0, ErrValidation("country must be a 2-letter code")
	}
	if in.Name == "" || len([]rune(in.Name)) > 40 || len(in.IconURL) > 500 {
		return 0, ErrValidation("name is required (at most 40 characters)")
	}
	if in.IconURL = strings.TrimSpace(in.IconURL); in.IconURL != "" && !validImageRef(in.IconURL) {
		return 0, ErrValidation("the icon must be uploaded here or an https link")
	}
	names := map[string]string{}
	for k, v := range in.Names {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if len(k) > 10 || len([]rune(v)) > 40 {
			return 0, ErrValidation("names are at most 40 characters")
		}
		names[k] = v
	}
	raw, _ := json.Marshal(names)
	var err error
	if id == 0 {
		err = a.DB.QueryRow(ctx, `INSERT INTO pay_channels (country, name, names, icon_url, active, sort)
			VALUES ($1,$2,$3,$4,$5,(SELECT COALESCE(max(sort), 0) + 1 FROM pay_channels WHERE country=$1 AND sort < 99))
			RETURNING id`, in.Country, in.Name, raw, in.IconURL, in.Active).Scan(&id)
	} else {
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			var was bool
			err := tx.QueryRow(ctx, `SELECT active FROM pay_channels WHERE id=$1 AND country=$2 FOR UPDATE`, id, in.Country).Scan(&was)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE pay_channels SET name=$2, names=$3, icon_url=$4, active=$5 WHERE id=$1`,
				id, in.Name, raw, in.IconURL, in.Active); err != nil {
				return err
			}
			// one already off stops nobody: only its name or picture changes
			// (review d70f746 B01…-6)
			if in.Active || !was {
				return nil
			}
			// stopped: a store that takes neither cash nor cards and, of the
			// online methods, had only this one left could take no payment
			// at all. The store's own page keeps one way on (PAY_NONE); the
			// platform's did not look (review 21f1e0c B01-10)
			var n int
			var names []string
			if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE((array_agg(b.name ORDER BY b.id))[1:5], '{}')
				FROM branches b WHERE upper(b.country_code) = $1 AND b.deleted_at IS NULL
					AND b.pay_settings->>'cash' = 'false' AND b.pay_settings->>'card' = 'false'
					AND NOT COALESCE(b.pay_settings->'off', '[]'::jsonb) @> to_jsonb($2::bigint)
					AND NOT EXISTS (SELECT 1 FROM pay_channels c WHERE c.country = $1 AND c.active
						AND NOT COALESCE(b.pay_settings->'off', '[]'::jsonb) @> to_jsonb(c.id))`, in.Country, id).Scan(&n, &names); err != nil {
				return err
			}
			if n > 0 {
				return &Error{Status: http.StatusConflict, Code: "PAY_ONLY", Message: "stores that take only this method could take no payment: " +
					strings.Join(names, ", "), Details: map[string]any{"stores": n, "names": names}}
			}
			return nil
		})
	}
	if isUnique(err, "") {
		return 0, Err(http.StatusConflict, "DUPLICATE", "this country already has a method with that name")
	}
	if err != nil {
		return 0, err
	}
	return id, adminAudit(ctx, a.DB, actor, "pay_channel.saved", "pay_channel", id, in)
}

// SortPayChannels puts a country's methods in the given order.
func (a *App) SortPayChannels(ctx context.Context, actor AdminActor, country string, ids []int64) error {
	country = strings.ToUpper(country)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE pay_channels SET sort=$3 WHERE id=$1 AND country=$2`, id, country, i+1); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "pay_channel.sorted", "pay_channel", 0, map[string]any{"country": country, "ids": ids})
	})
}

// ---- what a store accepts ----

// PaySettings is what a store accepts. Nil Cash or Card means accepted; Off
// lists the online methods of its country that it does not take.
type PaySettings struct {
	Cash *bool   `json:"cash"`
	Card *bool   `json:"card"`
	Off  []int64 `json:"off"`
}

// PayOptions is what a checkout screen offers.
type PayOptions struct {
	Cash bool `json:"cash"`
	Card bool `json:"card"`
	// Channels are the online methods the store takes, in the platform's order.
	Channels []PayChannel `json:"channels"`
	// All are every active method of the store's country (settings page).
	All []PayChannel `json:"all"`
	Off []int64      `json:"off"`
	// Reasons are the discount reasons to tap; nil means the built-in ones.
	Reasons []string `json:"reasons"`
	Country string   `json:"country"`
	// CashRounding is the store's switch for taking cash to the smallest
	// unit of the country's money (docs/CASH_CHANGE_DESIGN.md §5.2, Q11);
	// CashUnit and CashMode are the country's rule once the platform checked
	// it (a unit of 0: nothing to round to, the switch does nothing).
	CashRounding bool   `json:"cash_rounding"`
	CashUnit     int64  `json:"cash_unit"`
	CashMode     string `json:"cash_mode,omitempty"`
	// Currency is the country's money, the unit's.
	Currency string `json:"currency"`
	// ChangeCredit is the store's switch for change kept as a balance: a
	// customer paying a delivery at the door with a bigger note may have
	// the change put into their balance here
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11, Q10). ChangeOn: the country
	// has it (the platform's switch, stored value on;
	// off, the store's switch does nothing); ChangeCap the most one order
	// stores.
	ChangeCredit bool  `json:"change_credit"`
	ChangeOn     bool  `json:"change_on"`
	ChangeCap    int64 `json:"change_cap"`
}

func loadPaySettings(ctx context.Context, q Querier, branchID int64) (PaySettings, []string, string, error) {
	var raw []byte
	var reasons []string
	var country string
	err := q.QueryRow(ctx, `SELECT pay_settings, discount_reasons, upper(country_code) FROM branches WHERE id=$1`, branchID).
		Scan(&raw, &reasons, &country)
	if isNoRows(err) {
		return PaySettings{}, nil, "", ErrNotFound
	}
	var ps PaySettings
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &ps)
	}
	return ps, reasons, country, err
}

func (a *App) PayOptions(ctx context.Context, branchID int64) (*PayOptions, error) {
	return payOptions(ctx, a.DB, branchID)
}

func payOptions(ctx context.Context, q Querier, branchID int64) (*PayOptions, error) {
	ps, reasons, country, err := loadPaySettings(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT `+payChannelCols+` FROM pay_channels c WHERE c.country=$1 AND c.active
		ORDER BY c.sort, c.id`, country)
	if err != nil {
		return nil, err
	}
	all, err := scanChannels(rows, false)
	if err != nil {
		return nil, err
	}
	out := &PayOptions{Cash: ps.Cash == nil || *ps.Cash, Card: ps.Card == nil || *ps.Card, All: all,
		Channels: []PayChannel{}, Off: ps.Off, Reasons: reasons, Country: country, Currency: CurrencyOf(country)}
	var unit *int64
	var mode *string
	if err := q.QueryRow(ctx, `SELECT b.cash_rounding, r.min_unit, r.rounding FROM branches b
			LEFT JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
				AND $2 = b.currency
		WHERE b.id = $1`, branchID, CurrencyOf(country)).Scan(&out.CashRounding, &unit, &mode); err != nil {
		return nil, err
	}
	if unit != nil && *unit > 1 && *mode != "none" {
		out.CashUnit, out.CashMode = *unit, *mode
	}
	cr, err := changeRuleOf(ctx, q, branchID, 0, true)
	if err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT change_credit FROM branches WHERE id=$1`, branchID).Scan(&out.ChangeCredit); err != nil {
		return nil, err
	}
	out.ChangeOn, out.ChangeCap = cr.Why != "country", cr.Max
	if out.Off == nil {
		out.Off = []int64{}
	}
	for _, c := range all {
		if !slices.Contains(ps.Off, c.ID) {
			out.Channels = append(out.Channels, c)
		}
	}
	return out, nil
}

type PaySettingsInput struct {
	Cash bool    `json:"cash"`
	Card bool    `json:"card"`
	Off  []int64 `json:"off"`
	// Reasons replaces the discount reasons; nil goes back to the built-in ones.
	Reasons []string `json:"reasons"`
	// CashRounding turns taking cash to the smallest unit on or off; nil
	// leaves it as it is.
	CashRounding *bool `json:"cash_rounding"`
	// ChangeCredit turns change kept as a balance on or off at the store;
	// nil leaves it as it is.
	ChangeCredit *bool `json:"change_credit"`
}

func (a *App) SavePaySettings(ctx context.Context, branchID int64, in PaySettingsInput, actor Actor) error {
	var reasons []string
	if in.Reasons != nil {
		c, err := cleanTags(in.Reasons)
		if err != nil {
			return err
		}
		reasons = c
	}
	if in.Off == nil {
		in.Off = []int64{}
	}
	raw, _ := json.Marshal(PaySettings{Cash: &in.Cash, Card: &in.Card, Off: in.Off})
	pay, _ := cleanSetting("pay", SettingValue{Cash: &in.Cash, Card: &in.Card, Off: in.Off})
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// the payment methods the head office locks stay as it handed them (docs/CHAIN_DESIGN.md §13)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		if err := checkHQLocks(ctx, tx, branchID, map[string]SettingValue{"pay": pay}); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE branches SET pay_settings=$2, discount_reasons=$3,
			cash_rounding=COALESCE($4, cash_rounding), change_credit=COALESCE($5, change_credit) WHERE id=$1`,
			branchID, raw, reasons, in.CashRounding, in.ChangeCredit)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// at least one way to be paid stays on, or no bill could be paid
		// (review 5b80f72 B01-13)
		if opts, err := payOptions(ctx, tx, branchID); err != nil {
			return err
		} else if !opts.Cash && !opts.Card && len(opts.Channels) == 0 {
			return Err(http.StatusUnprocessableEntity, "PAY_NONE", "keep at least one way to be paid")
		}
		if err := audit(ctx, tx, branchID, 0, actor, "pay_settings.saved", in); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// PayInput is how an order was paid, as the cashier tapped it.
type PayInput struct {
	Type      string `json:"type"` // cash, card or online
	ChannelID int64  `json:"channel_id"`
}

// resolvePay checks a payment against what the store takes. It returns the
// method's name for an online payment, which the order keeps.
func resolvePay(ctx context.Context, q Querier, branchID int64, in PayInput) (*int64, string, error) {
	opts, err := payOptions(ctx, q, branchID)
	if err != nil {
		return nil, "", err
	}
	switch in.Type {
	case "cash":
		if !opts.Cash {
			return nil, "", ErrValidation("this store does not take cash")
		}
		return nil, "", nil
	case "card":
		if !opts.Card {
			return nil, "", ErrValidation("this store does not take cards")
		}
		return nil, "", nil
	case "online":
		for _, c := range opts.Channels {
			if c.ID == in.ChannelID {
				id := c.ID
				return &id, c.Name, nil
			}
		}
		return nil, "", ErrValidation("choose one of the store's online payment methods")
	}
	return nil, "", ErrValidation("payment type must be cash, card or online")
}

// ---- discounts at checkout ----

// Adjust is the discount staff give at checkout (§5.1): a percentage off the
// dishes (PercentBP is what is still charged: 9000 = 10% off), and/or a
// round-off (Mode "round", Amount taken off the total), or the amount to pay
// typed in (Mode "set_total", Amount is that amount; on its own).
type Adjust struct {
	PercentBP int    `json:"percent_bp"`
	Mode      string `json:"mode"`
	Amount    int64  `json:"amount"`
	Reason    string `json:"reason"`
}

func (j *Adjust) empty() bool { return j == nil || (j.PercentBP == 0 && j.Mode == "") }

func (j *Adjust) validate() error {
	j.Reason = strings.TrimSpace(j.Reason)
	switch {
	case j.PercentBP < 0 || j.PercentBP >= 10000:
		return ErrValidation("the discount must be between 0% and 100%")
	case j.Mode != "" && j.Mode != "round" && j.Mode != "set_total":
		return ErrValidation("mode must be round or set_total")
	case j.Mode == "set_total" && j.PercentBP != 0:
		return ErrValidation("setting the amount to pay replaces the discount")
	case j.Mode == "set_total" && j.Reason == "":
		return ErrValidation("say why the amount to pay was changed")
	case j.Mode == "round" && j.Amount <= 0, j.Mode == "set_total" && j.Amount < 0:
		return ErrValidation("invalid amount")
	case len([]rune(j.Reason)) > 40:
		return ErrValidation("the reason is at most 40 characters")
	}
	if j.Mode == "" {
		j.Amount = 0
	}
	return nil
}

// withAdjust prices the order with discount j at checkout on top of what it
// already has (§5.2): its promotion and coupons as they are, then the
// percentage off what the dishes still cost, which also lowers service
// charge and tax, then the round-off or the typed amount, which only lowers
// what is paid.
func (m *orderMoney) withAdjust(j Adjust) (*priced, error) {
	var promo *Promotion
	var off Discount
	if m.Promo != nil && m.PromoAmount > 0 {
		promo, off = m.Promo, promoOn(m.Promo.Kind, m.PromoAmount)
	}
	in := m.input(nil, m.Dish, promo, off)
	in.StaffBP = j.PercentBP
	if j.Mode != "" {
		in.Round = &j
	}
	return priceMoney(in)
}

// writeAdjusted records who gave an order's discount at checkout, why and
// when (the amounts are saved by saveMoney).
func writeAdjusted(ctx context.Context, tx pgx.Tx, orderID int64, t Totals, reason string, actor Actor) error {
	var by, approved *int64
	var at *time.Time
	if t.AdjPercentBP > 0 || t.AdjMode != "" {
		now := time.Now()
		at = &now
		if actor.ID != 0 && actor.Type == "staff" {
			by = &actor.ID
		}
		if actor.ApprovedBy != 0 {
			approved = &actor.ApprovedBy
		}
	} else {
		reason = ""
	}
	_, err := tx.Exec(ctx, `UPDATE orders SET adj_reason=$2, adj_by=$3, adj_approved_by=$4, adj_at=$5 WHERE id=$1`,
		orderID, reason, by, approved, at)
	return err
}

// SetOrderAdjust gives, changes or takes away a delivery or pickup order's
// discount at checkout from the order page: before it leaves the store, and a
// delivery also on its way until it is delivered (docs/CASH_CHANGE_DESIGN.md §4).
func (a *App) SetOrderAdjust(ctx context.Context, orderID int64, expectedVersion int, j Adjust, actor Actor) (*Order, error) {
	return a.SetOrderAdjustExpect(ctx, orderID, expectedVersion, j, nil, actor)
}

// SetOrderAdjustExpect is SetOrderAdjust with the amount to pay the caller
// saw (the open API, §6.6): another amount answers 409 QUOTE_CHANGED and
// changes nothing.
func (a *App) SetOrderAdjustExpect(ctx context.Context, orderID int64, expectedVersion int, j Adjust, expectTotal *int64, actor Actor) (*Order, error) {
	if err := j.validate(); err != nil {
		return nil, err
	}
	var riderID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if expectedVersion != 0 && expectedVersion != o.Version {
			return ErrVersion
		}
		// a delivery on its way too, until it is delivered (LQ1)
		departed, err := adjustable(ctx, tx, o)
		if err != nil {
			return err
		}
		// after the rider set off, say why (LQ2, docs/CASH_CHANGE_DESIGN.md §4.2)
		if departed && !j.empty() && j.Reason == "" {
			return Err(http.StatusUnprocessableEntity, "REASON_REQUIRED", "say why the amount changes after the rider set off")
		}
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, o.BranchID))
		if err != nil {
			return err
		}
		m, err := loadMoney(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		p, err := m.withAdjust(j)
		if err != nil {
			return err
		}
		t := p.Totals
		if expectTotal != nil && *expectTotal != t.Total {
			return ErrD(http.StatusConflict, "QUOTE_CHANGED", "the order comes to another amount now",
				map[string]any{"expected_total": *expectTotal, "total": t.Total})
		}
		// on its way, or paid: the amount only goes down (LQ1, LQ11)
		if (departed || o.Payment == "paid") && t.Total > o.Total {
			return errAmountUp(o.Total, t.Total)
		}
		// a new amount on the way is a change the rider is told of; its
		// line in the money ledger points at it (LQ2)
		var changeID, collect0 int64
		if departed && t.Total != o.Total {
			if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('order_changes', 'id'))`).Scan(&changeID); err != nil {
				return err
			}
			if collect0, err = cashDoorDue(ctx, tx, o.ID); err != nil {
				return err
			}
		}
		if err := moneyEvent(ctx, tx, "adjust", changeID, actor); err != nil {
			return err
		}
		if err := saveMoney(ctx, tx, b, o.ID, p, false); err != nil {
			return err
		}
		if err := writeAdjusted(ctx, tx, o.ID, t, j.Reason, actor); err != nil {
			return err
		}
		detail := map[string]any{"adjust": j, "total_before": o.Total, "total_after": t.Total, "staff_discount": t.StaffDiscount,
			"round_off": t.RoundOff}
		if departed {
			detail["after_departure"] = true
		}
		if changeID != 0 {
			detail["change_id"] = changeID
			if riderID, err = a.amountChanged(ctx, tx, o, changeID, collect0, t.Total, j.Reason, actor); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.adjusted", detail); err != nil {
			return err
		}
		// a key's discount counts against its cap for the day (KF6)
		if err := keyDiscountMove(ctx, tx, o.ID, t, actor); err != nil {
			return err
		}
		ev := Event{BranchID: o.BranchID, OrderID: o.ID}
		if riderID != 0 {
			ev.RiderIDs = []int64{riderID}
		}
		return notify(ctx, tx, ev)
	})
	if err != nil {
		return nil, err
	}
	return a.GetOrder(ctx, orderID)
}

// SetOrderPayment records or corrects how a paid order was paid: a pickup
// paid by GCash at the counter, a table's bill closed as the wrong way
// (ZT5, docs/ORDER_ACTIONS_DESIGN.md §12).
func (a *App) SetOrderPayment(ctx context.Context, orderID int64, in PayInput, actor Actor) (*Order, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o.Payment != "paid" {
			return ErrInvalidState("the order is not paid yet")
		}
		// a platform order was paid on the platform: changing it would put it in the cash drawer
		var isPlatform bool
		if err := tx.QueryRow(ctx, `SELECT order_type = 'platform' FROM orders WHERE id=$1`, o.ID).Scan(&isPlatform); err != nil {
			return err
		}
		if isPlatform {
			return ErrInvalidState("a platform order is paid on the platform")
		}
		// what was taken in money: not the balance, not a session card
		// (review 5b80f72 B01-12); an order of nothing took nothing
		var total, due int64
		if err := tx.QueryRow(ctx, `SELECT total, total - credit_paid - pack_paid FROM orders WHERE id=$1`, o.ID).Scan(&total, &due); err != nil {
			return err
		}
		switch {
		case total == 0:
			return ErrInvalidState("nothing is paid on this order")
		case due <= 0:
			return ErrInvalidState("the order was paid from the store balance or a session card")
		}
		ch, name, err := resolvePay(ctx, tx, o.BranchID, in)
		if err != nil {
			return err
		}
		// paid another way than cash after all: the cash rounding taken back
		// (LQ5). What a rider collected stays cash taken, and so does the
		// difference of an order paid in advance that was taken in cash
		// (topup_cash: at the counter, or by the courier as it left): what is
		// put right is how the payment in advance was made, and the rounding
		// was of the cash. Taken back, the 208.00 by card read 208.40.
		if in.Type != "cash" {
			var cash bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cash_collections WHERE order_id=$1)
				OR (SELECT topup_cash > 0 FROM orders WHERE id=$1)`, o.ID).Scan(&cash); err != nil {
				return err
			}
			if !cash {
				var was, now *int64
				if err := tx.QueryRow(ctx, `SELECT amount_received FROM orders WHERE id=$1`, o.ID).Scan(&was); err != nil {
					return err
				}
				if err := undoCash(ctx, tx, o.ID, actor); err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, `SELECT amount_received FROM orders WHERE id=$1`, o.ID).Scan(&now); err != nil {
					return err
				}
				// an outside courier that paid as it left paid what the
				// order now says came in, the rounding too: called off, it
				// has all of that back, and nothing of it looks paid in
				// advance by the customer (PS6; review d70f746 B35+B41-5)
				if was != nil && now != nil && *now != *was {
					if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET cash = cash + $2 WHERE order_id=$1 AND paid_in
						AND status IN ('active', 'done')`, o.ID, *now-*was); err != nil {
						return err
					}
				}
			}
			// a table's check-out keeps the notes the guests gave (200.00 for
			// 174.00); by card or GCash exactly the bill came in (ZT5)
			if _, err := tx.Exec(ctx, `UPDATE orders SET amount_received = total - credit_paid - pack_paid
				WHERE id=$1 AND service_type = 'dine_in'`, o.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET pay_type=$2, pay_channel_id=$3, pay_method=$4, version=version+1,
			updated_at=now() WHERE id=$1`, o.ID, in.Type, ch, name); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.payment_recorded", map[string]any{"pay_type": in.Type, "method": name}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return a.GetOrder(ctx, orderID)
}
