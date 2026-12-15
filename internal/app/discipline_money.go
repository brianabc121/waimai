package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Fines and bonuses (docs/STAFF_REQUEST_DESIGN.md §8.3, §8.4; the books:
// docs/BALANCE_CHECK.md §2, staff_fine, staff_reward, W35–W36). A fine
// stands on a rule and first gives the person days to explain; reviewed
// (kept, lessened, dropped), it takes effect. A bonus takes effect once
// sent. Either, given by someone who does not decide the staff's money (a
// manager), waits for the owner — or someone with "员工往来" — to confirm.
// Taking effect books one journal on the person's account: a fine −amount
// against store_staff_fine, a bonus +amount against store_staff_reward; a
// fine "recorded only" books nothing. Revoked once in effect, a
// staff_reverse books it back. The money itself moves as any other between
// the store and the person — a bonus paid, a fine handed in — through
// staff_money_moves, marked with the fine or bonus (action_id); or with the
// wages, on the month's sheet. Fines with money can be turned off per
// country by the platform, which also writes what the local law says.

const (
	acctStaffReward = "store_staff_reward" // bonuses given (≤ 0)
	acctStaffFine   = "store_staff_fine"   // fines in effect (≥ 0)
)

var (
	fineWays  = []string{"cash", "payroll", "record"}
	bonusWays = []string{"cash", "payroll"}
)

// DisciplineCountry is what the platform set for fines in a country (§8.3).
// LawNote empty: the system's own words for the country.
type DisciplineCountry struct {
	Country   string     `json:"country"`
	FineMoney bool       `json:"fine_money"`
	LawNote   string     `json:"law_note"`
	Stores    int        `json:"stores"`
	UpdatedAt *time.Time `json:"updated_at"`
}

func disciplineCountry(ctx context.Context, q Querier, country string) (*DisciplineCountry, error) {
	c := &DisciplineCountry{Country: strings.ToUpper(country), FineMoney: true}
	err := q.QueryRow(ctx, `SELECT fine_money, law_note, updated_at FROM discipline_countries WHERE country_code=$1`, c.Country).
		Scan(&c.FineMoney, &c.LawNote, &c.UpdatedAt)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	return c, nil
}

// DisciplineCountries lists, for the platform, every country with stores
// or set before.
func (a *App) DisciplineCountries(ctx context.Context) ([]DisciplineCountry, error) {
	out := []DisciplineCountry{}
	err := rowsEach(ctx, a.DB, `WITH c AS (SELECT upper(country_code) AS cc, count(*) AS n FROM branches
			WHERE country_code ~* '^[a-z]{2}$' GROUP BY 1)
		SELECT COALESCE(d.country_code, c.cc), COALESCE(d.fine_money, true), COALESCE(d.law_note, ''), COALESCE(c.n, 0), d.updated_at
		FROM c FULL JOIN discipline_countries d ON d.country_code = c.cc ORDER BY 4 DESC, 1`, nil, func(r pgx.Rows) error {
		var c DisciplineCountry
		if err := r.Scan(&c.Country, &c.FineMoney, &c.LawNote, &c.Stores, &c.UpdatedAt); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// SaveDisciplineCountry sets a country's fines: whether they carry money,
// and the local law's note (empty: the system's words).
func (a *App) SaveDisciplineCountry(ctx context.Context, u *User, country string, fineMoney bool, lawNote string) (*DisciplineCountry, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if len(country) != 2 || strings.Trim(country, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return nil, ErrValidation("a country is two letters")
	}
	note, err := cleanText(lawNote, 600, "the note")
	if err != nil {
		return nil, err
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO discipline_countries (country_code, fine_money, law_note, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,now()) ON CONFLICT (country_code) DO UPDATE SET fine_money=$2, law_note=$3, updated_by=$4, updated_at=now()`,
		country, fineMoney, note, u.ID); err != nil {
		return nil, err
	}
	return disciplineCountry(ctx, a.DB, country)
}

// decidesMoney: the owner, or someone with "员工往来", gives fines and
// bonuses without anyone confirming them, and confirms others' (§8.3, §11).
func decidesMoney(u *User, branchID int64) bool {
	return u.RoleIn(branchID) == "owner" || u.Can(branchID, PermStaffMoney)
}

// moneyLevel: a fine, or a bonus.
func moneyLevel(level string) bool { return level == "fine" || level == "bonus" }

// checkMoney reads a fine's or a bonus's money as written.
func checkMoney(ctx context.Context, q Querier, b *rqBranch, in *ActionInput, send bool) error {
	switch in.Level {
	case "fine":
		c, err := disciplineCountry(ctx, q, b.country)
		if err != nil {
			return err
		}
		if !c.FineMoney {
			// fines here are written down only, as warnings are (§8.3)
			if in.How != "" && in.How != "record" || in.Amount != 0 {
				return Err(http.StatusUnprocessableEntity, "FINE_NO_MONEY", "fines in this country carry no money")
			}
			in.How = "record"
		}
		if in.How != "" && !slices.Contains(fineWays, in.How) {
			return ErrValidation("a fine is handed in cash, taken off the pay, or recorded only")
		}
	case "bonus":
		if in.How != "" && !slices.Contains(bonusWays, in.How) {
			return ErrValidation("a bonus is paid in cash or with the pay")
		}
	default:
		in.Amount, in.How = 0, ""
		return nil
	}
	if in.Amount < 0 || in.Amount > moneyMax {
		return ErrValidation("say how much")
	}
	if send && (in.How == "" || (in.How != "record" && in.Amount == 0)) {
		return ErrValidation("say how much, and how the money moves")
	}
	return nil
}

// effectAction makes a fine or bonus take effect: its journal on the
// person's account (none for a fine recorded only), and the person told.
func effectAction(ctx context.Context, tx pgx.Tx, x *actRow, by *User, now time.Time) error {
	var jid *int64
	if x.Amount > 0 && x.How != "record" {
		// The platform's switch for the country is read when the money is
		// booked, not only when the fine was written: turned off since, a
		// fine with money does not take effect (it is revoked, and written
		// again to be recorded only; review 5b80f72 B05-13).
		if x.Level == "fine" {
			var country string
			if err := tx.QueryRow(ctx, `SELECT country_code FROM branches WHERE id=$1`, x.branchID).Scan(&country); err != nil {
				return err
			}
			c, err := disciplineCountry(ctx, tx, country)
			if err != nil {
				return err
			}
			if !c.FineMoney {
				return Err(http.StatusUnprocessableEntity, "FINE_NO_MONEY", "fines in this country carry no money")
			}
		}
		kind, other, due := "staff_fine", acctStaffFine, -x.Amount
		if x.Level == "bonus" {
			kind, other, due = "staff_reward", acctStaffReward, x.Amount
		}
		j, err := postStaff(ctx, tx, kind, fmt.Sprintf("%s:%d", kind, x.ID), x.branchID, x.UserID, x.Currency, other, due,
			Actor{Type: "staff", ID: by.ID}, x.No, 0)
		if err != nil {
			return err
		}
		jid = &j
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_actions SET status='effective', effective_at=$2, journal_id=$3, updated_at=now() WHERE id=$1`,
		x.ID, now, jid); err != nil {
		return err
	}
	if err := audit(ctx, tx, x.branchID, 0, Actor{Type: "staff", ID: by.ID}, "staff."+x.Level,
		map[string]any{"action": x.ID, "user": x.UserID, "amount": x.Amount, "how": x.How}); err != nil {
		return err
	}
	title := "sys.push.jg.fine_effective"
	if x.Level == "bonus" {
		title = "sys.push.jg.bonus"
	}
	return pushAction(ctx, tx, x.UserID, x, title, []string{"no", x.No, "amount", fmtMoney(x.Amount, x.Currency)}, false)
}

// toConfirm puts a fine or bonus before the owner (§8.3: a manager's fines
// and bonuses are confirmed first).
func toConfirm(ctx context.Context, tx pgx.Tx, x *actRow, by *User) error {
	if _, err := tx.Exec(ctx, `UPDATE staff_actions SET status='pending_owner', updated_at=now() WHERE id=$1`, x.ID); err != nil {
		return err
	}
	owners, err := requestApprovers(ctx, tx, x.branchID, x.UserID, true)
	if err != nil {
		return err
	}
	for _, o := range owners {
		if o == by.ID {
			continue
		}
		if err := pushAction(ctx, tx, o, x, "sys.push.jg.confirm_ask",
			[]string{"no", x.No, "name", x.UserName, "by", by.DisplayName, "amount", fmtMoney(x.Amount, x.Currency)}, true); err != nil {
			return err
		}
	}
	return nil
}

// settleMoney: once reviewed (a fine) or sent (a bonus), it takes effect,
// or waits to be confirmed when whoever decided it does not decide money.
func settleMoney(ctx context.Context, tx pgx.Tx, x *actRow, by *User, now time.Time) error {
	if x.How != "record" && x.Amount > 0 && !decidesMoney(by, x.branchID) {
		return toConfirm(ctx, tx, x, by)
	}
	// the owner deciding a manager's: that is their confirming it
	if decidesMoney(by, x.branchID) && by.ID != x.IssuedByID {
		if _, err := tx.Exec(ctx, `UPDATE staff_actions SET confirmed_by=$2, confirmed_at=$3 WHERE id=$1`, x.ID, by.ID, now); err != nil {
			return err
		}
	}
	return effectAction(ctx, tx, x, by, now)
}

// ConfirmStaffAction is the owner's word on a manager's fine or bonus: in
// effect, or not (revoked, with why).
func (a *App) ConfirmStaffAction(ctx context.Context, u *User, branchID, id int64, ok bool, note string, now time.Time) (*StaffAction, error) {
	return a.ConfirmStaffActionKeyed(ctx, u, branchID, id, ok, note, "", now)
}

// ConfirmStaffActionKeyed is ConfirmStaffAction for a button: sent again
// with the same Idempotency-Key it answers with the letter as it is.
func (a *App) ConfirmStaffActionKeyed(ctx context.Context, u *User, branchID, id int64, ok bool, note, idemKey string, now time.Time) (*StaffAction, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	note, err := cleanText(note, actNoteMax, "the reason")
	if err != nil {
		return nil, err
	}
	if !ok && note == "" {
		return nil, ErrValidation("say why")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("action_confirm:%d", id), idemKey, map[string]any{"ok": ok, "note": note}, func() error {
			x, err := lockAction(ctx, tx, id)
			if err != nil || x.branchID != branchID {
				return orNotFound(err)
			}
			if !x.view(u, now, true).CanConfirm {
				return ErrInvalidState("it is not waiting to be confirmed, or not yours to confirm")
			}
			if !ok {
				if _, err := tx.Exec(ctx, `UPDATE staff_actions SET status='revoked', revoked_by=$2, revoked_at=$3, revoke_note=$4,
				updated_at=now() WHERE id=$1`, id, u.ID, now, note); err != nil {
					return err
				}
				if err := pushAction(ctx, tx, x.IssuedByID, x, "sys.push.jg.revoked", []string{"no", x.No}, true); err != nil {
					return err
				}
				if x.Level == "fine" {
					// the person knew of it: it is off
					return pushAction(ctx, tx, x.UserID, x, "sys.push.jg.revoked", []string{"no", x.No}, false)
				}
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE staff_actions SET confirmed_by=$2, confirmed_at=$3 WHERE id=$1`, id, u.ID, now); err != nil {
				return err
			}
			return effectAction(ctx, tx, x, u, now)
		})
	})
	if err != nil {
		return nil, err
	}
	return a.StaffActionOf(ctx, u, branchID, id, now)
}

// reverseMoney books a fine's or bonus's journal back when it is revoked
// in effect. Money already handed in or paid against it stays as it moved:
// the person's account shows what is now between them and the store.
func reverseMoney(ctx context.Context, tx pgx.Tx, x *actRow, by *User, note string) (*int64, error) {
	if x.journalID == nil {
		return nil, nil
	}
	other, due := acctStaffFine, x.Amount
	if x.Level == "bonus" {
		other, due = acctStaffReward, -x.Amount
	}
	j, err := postStaff(ctx, tx, "staff_reverse", fmt.Sprintf("staff_reverse:action:%d", x.ID), x.branchID, x.UserID, x.Currency, other, due,
		Actor{Type: "staff", ID: by.ID}, note, *x.journalID)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// actionMoveCheck reads a payment or a hand-in against a fine or bonus
// (§8.3, §8.4): a cash bonus in effect is paid to its person, a cash fine
// in effect is handed in by its person, neither beyond its amount, in the
// money it was written in (W44).
func actionMoveCheck(ctx context.Context, tx pgx.Tx, branchID, actionID int64, receive bool, amount int64) (int64, string, error) {
	x, err := lockAction(ctx, tx, actionID)
	if err != nil || x.branchID != branchID {
		return 0, "", orNotFound(err)
	}
	if x.Status != "effective" || !moneyLevel(x.Level) || x.How != "cash" || x.Amount == 0 {
		// with the pay: on the month's sheet
		return 0, "", ErrInvalidState("only a fine or bonus in effect, in cash")
	}
	if receive != (x.Level == "fine") {
		return 0, "", ErrValidation("a fine is handed in, a bonus is paid")
	}
	if amount > x.Amount-x.Moved {
		if receive {
			return 0, "", errNothingOwed(max(0, x.Amount-x.Moved))
		}
		return 0, "", errPayTooMuch(max(0, x.Amount-x.Moved))
	}
	return x.UserID, x.Currency, nil
}

// moneyMonth reads, for the month's sheet, the fines to come off the pay
// and the bonuses to go with it that took effect in the month and stand.
func moneyMonth(ctx context.Context, q Querier, branchID int64, start, end time.Time) (map[int64][2]int64, error) {
	out := map[int64][2]int64{}
	err := rowsEach(ctx, q, `SELECT user_id, COALESCE(sum(amount) FILTER (WHERE level = 'fine'), 0),
			COALESCE(sum(amount) FILTER (WHERE level = 'bonus'), 0)
		FROM staff_actions WHERE branch_id=$1 AND status='effective' AND how='payroll' AND journal_id IS NOT NULL
			AND effective_at >= $2 AND effective_at < $3 GROUP BY user_id`, []any{branchID, start, end}, func(r pgx.Rows) error {
		var id, fines, bonuses int64
		if err := r.Scan(&id, &fines, &bonuses); err != nil {
			return err
		}
		out[id] = [2]int64{fines, bonuses}
		return nil
	})
	return out, err
}
