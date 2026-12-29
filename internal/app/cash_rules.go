package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// The cash tables of the countries (docs/CASH_CHANGE_DESIGN.md §5.1, §6, batch
// 2): the notes and coins people use, what cash is taken to, the notes
// customers usually hold (the change given for an order is worked out to
// them). The platform keeps them on 付款方式 → 现金和零钱; a country's table
// counts once the platform checked it (Q9). The quick amounts of every cash
// box (the rider at the door, the bill at the table, the customer's "what
// will you pay with") come from the store's country.

// CashRule is a country's cash table. Amounts in the currency's cents.
type CashRule struct {
	Country  string `json:"country"`
	Currency string `json:"currency"`
	// Notes and Coins: the ones people use, smallest first.
	Notes []int64 `json:"notes"`
	Coins []int64 `json:"coins"`
	// MinUnit is what cash is taken to; Rounding how (down, nearest, none).
	MinUnit  int64  `json:"min_unit"`
	Rounding string `json:"rounding"`
	// BigNotes: the notes customers usually hold, the most common first;
	// the change given for an order the customer said nothing of is worked
	// out to one of them (docs/RIDER_FINISH_DESIGN.md §4.1, PS8).
	BigNotes []int64 `json:"big_notes"`
	Habit    string  `json:"habit"`
	// Verified: the platform checked it, so it counts.
	Verified   bool       `json:"verified"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	VerifiedBy string     `json:"verified_by,omitempty"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
	// Stores: how many stores stand in the country (the platform's list).
	Stores int `json:"stores,omitempty"`
	// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11):
	// ChangeCredit, the country's switch; ChangeMax the most one order
	// stores as the platform set it (0: the biggest note less what cash is
	// taken to) and ChangeCap what that comes to; ChangeNotes whether "the
	// notes back, the rest stored" is offered. Stored and StoredCap are the
	// country's stored value (on, the most one customer holds at a store):
	// change is stored only where that is on (ChangeOn says both hold);
	// "the notes back" also needs the table checked.
	ChangeCredit bool  `json:"change_credit"`
	ChangeMax    int64 `json:"change_max"`
	ChangeNotes  bool  `json:"change_notes"`
	ChangeCap    int64 `json:"change_cap"`
	Stored       bool  `json:"stored"`
	StoredCap    int64 `json:"stored_cap"`
	ChangeOn     bool  `json:"change_on"`
}

const cashRuleCols = `r.country, r.notes, r.coins, r.min_unit, r.rounding, r.big_notes, r.habit,
	r.verified_at, COALESCE(v.display_name, v.username, ''), r.updated_at, r.change_credit, r.change_max, r.change_notes,
	COALESCE((SELECT sc.enabled FROM stored_countries sc WHERE sc.country_code = r.country), false),
	COALESCE((SELECT sc.cap FROM stored_countries sc WHERE sc.country_code = r.country), 0)`

func scanCashRule(row pgx.Row, extra ...any) (*CashRule, error) {
	r := &CashRule{}
	err := row.Scan(append([]any{&r.Country, &r.Notes, &r.Coins, &r.MinUnit, &r.Rounding, &r.BigNotes,
		&r.Habit, &r.VerifiedAt, &r.VerifiedBy, &r.UpdatedAt, &r.ChangeCredit, &r.ChangeMax, &r.ChangeNotes,
		&r.Stored, &r.StoredCap}, extra...)...)
	if err != nil {
		return nil, err
	}
	r.Currency = CurrencyOf(r.Country)
	r.Verified = r.VerifiedAt != nil
	r.changeSet()
	return r, nil
}

// changeSet works out what the change switches come to.
func (r *CashRule) changeSet() {
	r.ChangeCap = pricing.ChangeMax(r.ChangeMax, r.Notes, r.MinUnit)
	r.ChangeOn = r.ChangeCredit && r.Stored && r.ChangeCap > 0
}

// CashRules is the platform's list: every country with a table or a store.
func (a *App) CashRules(ctx context.Context) ([]*CashRule, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.c, r.country, r.notes, r.coins, r.min_unit, r.rounding, r.big_notes, r.habit,
			r.verified_at, COALESCE(v.display_name, v.username, ''), r.updated_at,
			(SELECT count(*) FROM branches b WHERE upper(b.country_code) = c.c) AS stores,
			r.change_credit, r.change_max, r.change_notes,
			COALESCE((SELECT sc.enabled FROM stored_countries sc WHERE sc.country_code = c.c), false),
			COALESCE((SELECT sc.cap FROM stored_countries sc WHERE sc.country_code = c.c), 0)
		FROM (SELECT country FROM cash_rules UNION SELECT upper(country_code) FROM branches WHERE country_code <> '') c(c)
		LEFT JOIN cash_rules r ON r.country = c.c LEFT JOIN users v ON v.id = r.verified_by
		ORDER BY stores DESC, 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CashRule{}
	for rows.Next() {
		var cc string
		var notes, coins, big []int64
		var minUnit, changeMax *int64
		var rounding, habit, by *string
		var credit, changeNotes *bool
		r := &CashRule{}
		if err := rows.Scan(&cc, new(*string), &notes, &coins, &minUnit, &rounding, &big, &habit, &r.VerifiedAt, &by,
			&r.UpdatedAt, &r.Stores, &credit, &changeMax, &changeNotes, &r.Stored, &r.StoredCap); err != nil {
			return nil, err
		}
		r.Country, r.Currency, r.Notes, r.Coins, r.BigNotes = cc, CurrencyOf(cc), orEmpty(notes), orEmpty(coins), orEmpty(big)
		if minUnit == nil {
			// a country with stores and no table yet: an empty one, not checked
			r.MinUnit, r.Rounding, r.ChangeNotes = 1, "down", true
		} else {
			r.MinUnit, r.Rounding, r.Habit = *minUnit, *rounding, *habit
			r.ChangeCredit, r.ChangeMax, r.ChangeNotes = *credit, *changeMax, *changeNotes
		}
		if by != nil {
			r.VerifiedBy = *by
		}
		r.Verified = r.VerifiedAt != nil
		r.changeSet()
		out = append(out, r)
	}
	return out, rows.Err()
}

// CashRuleOf is a country's table as it is kept (nil when there is none).
func (a *App) CashRuleOf(ctx context.Context, country string) (*CashRule, error) {
	r, err := scanCashRule(a.DB.QueryRow(ctx, `SELECT `+cashRuleCols+` FROM cash_rules r LEFT JOIN users v ON v.id = r.verified_by
		WHERE r.country = $1`, strings.ToUpper(country)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// BranchCashRule is what counts for a store: its country's table once the
// platform checked it; otherwise only the country and currency, no notes
// (the pages work out quick amounts from the currency) and no rounding.
func (a *App) BranchCashRule(ctx context.Context, branchID int64) (*CashRule, error) {
	var country, currency string
	// a store taken down, or of a merchant taken down, is none: as its
	// shop page (review 4985cb9 B-2)
	if err := a.DB.QueryRow(ctx, `SELECT upper(b.country_code), b.currency FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.id=$1 AND b.deleted_at IS NULL AND m.deleted_at IS NULL`, branchID).
		Scan(&country, &currency); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r, err := a.CashRuleOf(ctx, country)
	if err != nil {
		return nil, err
	}
	if r == nil || !r.Verified || r.Currency != currency {
		// not checked, or the store keeps another money than its country's
		return &CashRule{Country: country, Currency: currency, Notes: []int64{}, Coins: []int64{}, BigNotes: []int64{},
			MinUnit: 1, Rounding: "none"}, nil
	}
	r.VerifiedBy, r.UpdatedAt = "", nil
	return r, nil
}

// CashRuleInput is the platform's form for one country.
type CashRuleInput struct {
	Notes    []int64 `json:"notes"`
	Coins    []int64 `json:"coins"`
	MinUnit  int64   `json:"min_unit"`
	Rounding string  `json:"rounding"`
	BigNotes []int64 `json:"big_notes"`
	Habit    string  `json:"habit"`
	// Verified: checked by the platform; saving without it takes the check away.
	Verified bool `json:"verified"`
	// The change switches (CashRule); left out, they stay as they are.
	ChangeCredit *bool  `json:"change_credit"`
	ChangeMax    *int64 `json:"change_max"`
	ChangeNotes  *bool  `json:"change_notes"`
}

// cleanAmounts sorts a list of notes or coins and drops the ones repeated.
func cleanAmounts(v []int64) ([]int64, bool) {
	out := slices.Clone(v)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > 20 || (len(out) > 0 && (out[0] <= 0 || out[len(out)-1] > 100_000_000_00)) {
		return nil, false
	}
	if out == nil {
		out = []int64{}
	}
	return out, true
}

// SaveCashRule writes a country's cash table.
func (a *App) SaveCashRule(ctx context.Context, actor AdminActor, country string, in CashRuleInput) (*CashRule, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return nil, ErrValidation("country must be a 2-letter code")
	}
	if CurrencyOf(country) == "" {
		return nil, ErrValidation("no money is known for this country")
	}
	var ok bool
	if in.Notes, ok = cleanAmounts(in.Notes); !ok || len(in.Notes) == 0 {
		return nil, ErrValidation("at least one note, each more than 0")
	}
	if in.Coins, ok = cleanAmounts(in.Coins); !ok {
		return nil, ErrValidation("coins must be more than 0")
	}
	big, ok := cleanAmounts(in.BigNotes)
	if !ok {
		return nil, ErrValidation("big notes must be more than 0")
	}
	for _, b := range big {
		if !slices.Contains(in.Notes, b) {
			return nil, ErrValidation("the notes customers hold must be among the notes")
		}
	}
	// the most common first, as typed
	in.BigNotes = slices.DeleteFunc(slices.Compact(slices.Clone(in.BigNotes)), func(b int64) bool { return !slices.Contains(big, b) })
	if in.BigNotes == nil {
		// left out or null: none (the column holds a list, review 4985cb9 B-1)
		in.BigNotes = []int64{}
	}
	if in.MinUnit <= 0 || in.MinUnit > in.Notes[0] {
		return nil, ErrValidation("cash is taken to more than 0 and no more than the smallest note")
	}
	if !slices.Contains([]string{"down", "nearest", "none"}, in.Rounding) {
		return nil, ErrValidation("rounding is down, nearest or none")
	}
	if in.Habit = strings.TrimSpace(in.Habit); len([]rune(in.Habit)) > 200 {
		return nil, ErrValidation("the habit is at most 200 characters")
	}
	if in.ChangeMax != nil && (*in.ChangeMax < 0 || *in.ChangeMax > 100_000_000_00) {
		return nil, ErrValidation("the most one order stores of its change must not be negative")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// change goes into stored value: only where the country has that,
		// and one order stores no more than one customer may hold
		var stored bool
		var cap int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM stored_countries WHERE country_code = $1), false),
			COALESCE((SELECT cap FROM stored_countries WHERE country_code = $1), 0)`, country).Scan(&stored, &cap); err != nil {
			return err
		}
		if in.ChangeCredit != nil && *in.ChangeCredit && !stored {
			return Err(http.StatusConflict, "CHANGE_NEEDS_STORED", "change is kept as stored value: turn stored value on for the country first")
		}
		if in.ChangeMax != nil && cap > 0 && *in.ChangeMax > cap {
			return ErrD(http.StatusUnprocessableEntity, "CHANGE_MAX_OVER", "one order stores no more than one customer may hold at a store",
				map[string]any{"cap": cap})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cash_rules (country, notes, coins, min_unit, rounding, big_notes, habit,
				verified_by, verified_at, updated_by, updated_at, change_credit, change_max, change_notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, CASE WHEN $8 THEN $9::bigint END, CASE WHEN $8 THEN now() END, $9, now(),
				COALESCE($10, false), COALESCE($11, 0), COALESCE($12, true))
			ON CONFLICT (country) DO UPDATE SET notes=EXCLUDED.notes, coins=EXCLUDED.coins, min_unit=EXCLUDED.min_unit,
				rounding=EXCLUDED.rounding, big_notes=EXCLUDED.big_notes, habit=EXCLUDED.habit,
				verified_by=EXCLUDED.verified_by, verified_at=EXCLUDED.verified_at, updated_by=EXCLUDED.updated_by,
				updated_at=EXCLUDED.updated_at, change_credit=COALESCE($10, cash_rules.change_credit),
				change_max=COALESCE($11, cash_rules.change_max), change_notes=COALESCE($12, cash_rules.change_notes)`,
			country, in.Notes, in.Coins, in.MinUnit, in.Rounding, in.BigNotes, in.Habit, in.Verified,
			actor.ID, in.ChangeCredit, in.ChangeMax, in.ChangeNotes); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "cash_rule.saved", "cash_rule", 0, map[string]any{"country": country, "rule": in})
	})
	if err != nil {
		return nil, err
	}
	return a.CashRuleOf(ctx, country)
}

// errTenderShort: the customer said they pay with less than is left to take.
func errTenderShort(due int64) error {
	return ErrD(http.StatusUnprocessableEntity, "TENDER_SHORT", "what the customer pays with is less than the amount to collect",
		map[string]any{"due": due})
}

// setCashTender keeps what the customer says they will pay the rider with
// (LQ7): a delivery with something left to take at the door, no less than
// that; never in any amount. Nothing said, or nothing to take: nothing kept.
func setCashTender(ctx context.Context, tx pgx.Tx, orderID int64, tender *int64) error {
	if tender == nil {
		return nil
	}
	var delivery bool
	if err := tx.QueryRow(ctx, `SELECT service_type = 'delivery' FROM orders WHERE id=$1`, orderID).Scan(&delivery); err != nil {
		return err
	}
	if !delivery {
		return ErrValidation("cash_tender is for a delivery paid at the door")
	}
	due, err := cashDoorDue(ctx, tx, orderID)
	if err != nil || due == 0 {
		return err
	}
	if *tender < due {
		return errTenderShort(due)
	}
	if *tender > 100_000_000_00 {
		return ErrValidation("cash_tender is too big")
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET cash_tender=$2 WHERE id=$1`, orderID, *tender)
	return err
}

// tenderShort: the customer said they pay with less than due, the amount to
// take at the door now; the rider calls them first (LQ7, LQ-S9).
func tenderShort(ctx context.Context, tx pgx.Tx, orderID, due int64) (bool, error) {
	var tender *int64
	if err := tx.QueryRow(ctx, `SELECT cash_tender FROM orders WHERE id=$1`, orderID).Scan(&tender); err != nil {
		return false, err
	}
	return tender != nil && due > 0 && *tender < due, nil
}
