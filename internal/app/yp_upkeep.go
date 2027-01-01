package app

// 黄页 — keeping the entries true (docs/YELLOW_PAGES_DESIGN.md §8–§10,
// HY33–HY36, HY39–HY43, HY58): what people say is wrong with one (报错)
// and the yellow bar three of them hang; 还在营业吗 every half year; the
// owner of a shop someone else listed claiming it with a code to its
// number, or through the platform when the number changed; one saying a
// claimed shop is theirs; one whose private number was listed having it
// hidden at once. No money here (§16.7).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

var (
	// ypFlagReasons: 电话打不通、已经关门、搬走了、地址不对、营业时间不对、和另一条重复、其他
	ypFlagReasons = []string{"dead_number", "closed", "moved", "wrong_address", "wrong_hours", "duplicate", "other"}
	// ypBarReasons: FlagMin people saying one of these hang the yellow bar
	ypBarReasons = []string{"dead_number", "closed", "moved"}
	// ypFlagsDay one person tells a day, whatever the entries
	ypFlagsDay = 10
	// ypClaimsOpen one person's claims the platform looks at at once
	ypClaimsOpen = 3
)

const ypFlagNoteMax = 200

// YpFlagIn is what someone says is wrong with an entry; with a better
// address or hours its keeper may take in one tap.
type YpFlagIn struct {
	Reason  string   `json:"reason"`
	Note    string   `json:"note"`
	Address string   `json:"address,omitempty"`
	Hours   *YpHours `json:"hours,omitempty"`
}

// YpFlagFix is the better address or hours that came with a flag.
type YpFlagFix struct {
	Address string   `json:"address,omitempty"`
	Hours   *YpHours `json:"hours,omitempty"`
}

// YpFlag is one its keeper reads: what, not who.
type YpFlag struct {
	ID     int64      `json:"id"`
	Reason string     `json:"reason"`
	Note   string     `json:"note,omitempty"`
	Fix    *YpFlagFix `json:"fix,omitempty"`
	At     time.Time  `json:"at"`
}

// YpFlags is what its keeper is told of an entry: the yellow bar until
// when, for what and how many said it, and the flags still open.
type YpFlags struct {
	Bar      string     `json:"bar,omitempty"`
	BarUntil *time.Time `json:"bar_until,omitempty"`
	BarDays  []string   `json:"bar_days,omitempty"`
	Open     []YpFlag   `json:"open"`
	// Ask: it is time to say whether it is still there (HY35)
	Ask bool `json:"ask,omitempty"`
}

var errYpFlagged = Err(http.StatusConflict, "YP_FLAGGED", "you said this of the entry already")

// FlagYp says what is wrong with an entry (HY33): one person once a reason
// in 30 days, never of their own. FlagMin people saying it no longer
// answers, closed or moved within 30 days hang the yellow bar; its keeper
// is told, and has FlagDays (one listed for someone else and not claimed,
// 30) to say it is still there before it is folded. The rest only tell
// the keeper, once a day.
func (a *App) FlagYp(ctx context.Context, customerID int64, code string, in YpFlagIn) error {
	if !ypCodeOK(code) {
		return errYpNotFound
	}
	if !slices.Contains(ypFlagReasons, in.Reason) {
		return ErrValidation("pick what is wrong")
	}
	in.Note = clipRunes(strings.TrimSpace(in.Note), ypFlagNoteMax)
	fix := YpFlagFix{}
	switch in.Reason {
	case "wrong_address":
		fix.Address = clipRunes(strings.TrimSpace(in.Address), 200)
	case "wrong_hours":
		if in.Hours != nil {
			h := *in.Hours
			if err := h.clean(); err != nil {
				return err
			}
			if h.Mode != "none" {
				fix.Hours = &h
			}
		}
	}
	if in.Reason == "other" && in.Note == "" {
		return ErrValidation("say what is wrong")
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return err
	}
	var tellTo int64
	var m Message
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('yp_flag:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		e, err := loadYp(ctx, tx, `e.code = $1`, code, true)
		if err != nil {
			return err
		}
		if e.state() != "live" {
			return errYpNotFound
		}
		if e.keeps(customerID) {
			return Err(http.StatusForbidden, "YP_OWN_FLAG", "you keep this entry: change it instead")
		}
		var said bool
		var today int
		if err := tx.QueryRow(ctx, `SELECT
				EXISTS (SELECT 1 FROM yp_flags WHERE entry_id=$1 AND customer_id=$2 AND reason=$3 AND created_at > now() - interval '30 days'),
				(SELECT count(*) FROM yp_flags WHERE customer_id=$2 AND created_at > now() - interval '1 day')`,
			e.ID, customerID, in.Reason).Scan(&said, &today); err != nil {
			return err
		}
		if said {
			return errYpFlagged
		}
		if today >= ypFlagsDay {
			return errDailyLimit("yp_flag", ypFlagsDay)
		}
		fj, _ := json.Marshal(fix)
		var quiet bool
		// the keeper is told of the rest once a day
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_flags WHERE entry_id=$1 AND NOT (reason = ANY($2))
				AND created_at > now() - interval '1 day')`, e.ID, ypBarReasons).Scan(&quiet); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO yp_flags (entry_id, customer_id, reason, note, fix) VALUES ($1, $2, $3, $4, $5)`,
			e.ID, customerID, in.Reason, in.Note, fj); err != nil {
			return err
		}
		keeper := e.CustomerID
		if keeper == 0 && e.BranchID == 0 && e.ByAdmin == 0 {
			keeper = e.AddedBy // not claimed: the one who listed it (HY33)
		}
		if slices.Contains(ypBarReasons, in.Reason) && e.flag(time.Now()) == "" {
			var people int
			if err := tx.QueryRow(ctx, `SELECT count(DISTINCT coalesce(customer_id, -id)) FROM yp_flags
				WHERE entry_id=$1 AND reason=$2 AND status='open' AND created_at > now() - interval '30 days'`, e.ID, in.Reason).Scan(&people); err != nil {
				return err
			}
			if people >= yr.FlagMin {
				days := yr.FlagDays
				if !e.own() {
					days = ypUnkeptFlagDays
				}
				until := time.Now().Add(time.Duration(days) * 24 * time.Hour)
				if _, err := tx.Exec(ctx, `UPDATE yp_entries SET flag_until=$2, flag_reason=$3 WHERE id=$1`, e.ID, until, in.Reason); err != nil {
					return err
				}
				if keeper != 0 {
					tellTo = keeper
					m = Message{Kind: "community",
						Title:   fmt.Sprintf("有人说 %s 可能已经关门了：%d 天内点“还在营业”，不然先收起来", e.Name, days),
						TitleEn: fmt.Sprintf("People say %s may have closed: tap “Still open” within %d days, or it is folded", e.Name, days),
						Link:    "/directory/" + e.Code, Key: "yp.flag_bar", Args: map[string]string{"name": e.Name, "n": fmt.Sprint(days)}}
				}
				return nil
			}
		}
		if keeper != 0 && !quiet && !slices.Contains(ypBarReasons, in.Reason) {
			tellTo = keeper
			m = Message{Kind: "community", Title: fmt.Sprintf("有人说 %s 的信息不对，去看看", e.Name),
				TitleEn: fmt.Sprintf("Someone says something on %s is wrong: have a look", e.Name),
				Link:    "/directory/" + e.Code, Key: "yp.flag_note", Args: map[string]string{"name": e.Name}}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if tellTo != 0 {
		_ = tell(ctx, a.DB, tellTo, m)
	}
	return nil
}

// ypUnkeptFlagDays: one listed for someone else and not claimed is folded
// so long after the yellow bar went up, if nobody says it is still there.
const ypUnkeptFlagDays = 30

// ypFlagsOf is what its keeper is told of an entry.
func ypFlagsOf(ctx context.Context, q Querier, e *ypRow, yr YpRules) (*YpFlags, error) {
	out := &YpFlags{Open: []YpFlag{}}
	if bar := e.flag(time.Now()); bar != "" || e.FoldWhy == "flags" {
		out.Bar, out.BarUntil = e.FlagReason, e.FlagUntil
		rows, err := q.Query(ctx, `SELECT DISTINCT to_char(created_at AT TIME ZONE coalesce(nullif($3, ''), 'UTC'), 'MM-DD') d FROM yp_flags
			WHERE entry_id=$1 AND reason=$2 AND status='open' ORDER BY d`, e.ID, e.FlagReason, e.TZ)
		if err != nil {
			return nil, err
		}
		out.BarDays, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
	}
	rows, err := q.Query(ctx, `SELECT id, reason, note, fix, created_at FROM yp_flags WHERE entry_id=$1 AND status='open'
		AND NOT (reason = ANY($2)) ORDER BY created_at DESC LIMIT 20`, e.ID, ypBarReasons)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (YpFlag, error) {
		var f YpFlag
		var fix []byte
		if err := r.Scan(&f.ID, &f.Reason, &f.Note, &fix, &f.At); err != nil {
			return f, err
		}
		var x YpFlagFix
		if json.Unmarshal(fix, &x) == nil && (x.Address != "" || x.Hours != nil) {
			f.Fix = &x
		}
		return f, nil
	})
	if err != nil {
		return nil, err
	}
	out.Open = list
	out.Ask = e.BranchID == 0 && time.Since(e.ConfirmedAt) > time.Duration(yr.ConfirmDays)*24*time.Hour
	return out, nil
}

// YpFlagsOf is the keeper's view of an entry's flags.
func (a *App) YpFlagsOf(ctx context.Context, customerID int64, code string) (*YpFlags, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	e, err := loadYp(ctx, a.DB, `e.code = $1 AND e.status <> 'deleted'`, code, false)
	if err != nil {
		return nil, err
	}
	if !e.keeps(customerID) {
		return nil, errYpNotFound
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	return ypFlagsOf(ctx, a.DB, e, yr)
}

// ConfirmYp is its keeper saying it is still there (还在营业, HY33, HY35):
// the yellow bar comes down, the flags of it go, the half year starts
// again, and one folded for that is out again. A person's entry, or one
// whose number was checked, takes a code to one of its numbers again
// (YP_PHONE_UNCHECKED: send one with /customer/yp/phone-code first).
func (a *App) ConfirmYp(ctx context.Context, customerID int64, code string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := myYp(ctx, tx, customerID, code)
		if err != nil {
			return err
		}
		return ypStillThere(ctx, tx, customerID, e)
	})
}

// ypStillThere is ConfirmYp of an entry loaded and locked.
func ypStillThere(ctx context.Context, tx pgx.Tx, customerID int64, e *ypRow) error {
	if e.state() == "removed" {
		return errYpNotFound
	}
	if e.own() && ypNeedsCode(e) {
		var ok bool
		// one of its numbers is the one they sign in with, or took our code today
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id=$1 AND phone = ANY($2))
			OR EXISTS (SELECT 1 FROM yp_phone_checks WHERE customer_id=$1 AND phone = ANY($2) AND checked_at > now() - interval '1 day')`,
			customerID, phoneKeys(e.Phones)).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrD(http.StatusForbidden, "YP_PHONE_UNCHECKED", "take a code to its number first",
				map[string]any{"phones": phoneKeys(e.Phones)})
		}
	}
	return ypConfirm(ctx, tx, e)
}

// ypNeedsCode: a person's entry, or one a number of which was checked by
// code, says it is still there with a code again (HY33).
func ypNeedsCode(e *ypRow) bool {
	if len(e.Phones) == 0 {
		return false
	}
	if e.Kind == "person" {
		return true
	}
	return slices.ContainsFunc(e.Phones, func(p ypPhone) bool { return p.OK != nil })
}

// ypConfirm: the entry is still there: its yellow bar comes down, the flags
// of it are answered, and one folded for want of an answer is out again
// (one the platform folded meanwhile, once it lets it go: fold_from).
func ypConfirm(ctx context.Context, tx pgx.Tx, e *ypRow) error {
	if _, err := tx.Exec(ctx, `UPDATE yp_entries SET confirmed_at=now(), asked_at=NULL, flag_until=NULL, flag_reason='',
			status = CASE WHEN status = 'folded' AND fold_why IN ('stale', 'flags', 'unkept') THEN 'live' ELSE status END,
			fold_why = CASE WHEN status = 'folded' AND fold_why IN ('stale', 'flags', 'unkept') THEN '' ELSE fold_why END,
			fold_from = CASE WHEN fold_from IN ('stale', 'flags', 'unkept') THEN '' ELSE fold_from END,
			updated_at=now()
		WHERE id=$1`, e.ID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE yp_flags SET status='done', closed_at=now() WHERE entry_id=$1 AND status='open' AND reason = ANY($2)`,
		e.ID, ypBarReasons)
	return err
}

// ypLookedAt: an editor of the platform's looked at an entry it keeps: it is
// still there, and all that people said is wrong with it is answered. Nobody
// else could: the bar stayed up, then folded it for good (review bea0966
// B52b-4).
func ypLookedAt(ctx context.Context, tx pgx.Tx, e *ypRow) error {
	if err := ypConfirm(ctx, tx, e); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE yp_flags SET status='done', closed_at=now() WHERE entry_id=$1 AND status='open'`, e.ID)
	return err
}

// SettleYpFlag is its keeper taking in the better address or hours a flag
// brought (adopt), or setting it aside. A store's address and hours are
// its shop's: changed in its settings, never here. A number that does not
// answer, a shop closed or moved, is never set aside here: only saying it
// is still there (ConfirmYp, with its code) ends those (HY33; review
// bea0966 B52b-18).
func (a *App) SettleYpFlag(ctx context.Context, customerID int64, code string, flagID int64, adopt bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := myYp(ctx, tx, customerID, code)
		if err != nil {
			return err
		}
		return ypSettleFlag(ctx, tx, e, flagID, adopt)
	})
}

func ypSettleFlag(ctx context.Context, tx pgx.Tx, e *ypRow, flagID int64, adopt bool) error {
	var reason string
	var fixRaw []byte
	err := tx.QueryRow(ctx, `SELECT reason, fix FROM yp_flags WHERE id=$1 AND entry_id=$2 AND status='open' AND NOT (reason = ANY($3)) FOR UPDATE`,
		flagID, e.ID, ypBarReasons).Scan(&reason, &fixRaw)
	if isNoRows(err) {
		return Err(http.StatusNotFound, "YP_FLAG_NOT_FOUND", "no such flag")
	}
	if err != nil {
		return err
	}
	status := "ignored"
	if adopt {
		if e.BranchID != 0 {
			return Err(http.StatusConflict, "YP_STORE_SYNCED", "a store's address and hours are its shop's: change them in its settings")
		}
		var fix YpFlagFix
		_ = json.Unmarshal(fixRaw, &fix)
		switch {
		case reason == "wrong_address" && fix.Address != "" && e.PlaceMode == "shop":
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET address=$2, updated_at=now() WHERE id=$1`, e.ID, fix.Address); err != nil {
				return err
			}
		case reason == "wrong_hours" && fix.Hours != nil:
			hj, _ := json.Marshal(fix.Hours)
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET hours=$2, updated_at=now() WHERE id=$1`, e.ID, hj); err != nil {
				return err
			}
		default:
			return Err(http.StatusConflict, "YP_FLAG_NO_FIX", "nothing came with it to take in")
		}
		status = "done"
	}
	_, err = tx.Exec(ctx, `UPDATE yp_flags SET status=$2, closed_at=now() WHERE id=$1`, flagID, status)
	return err
}

// ---- 还在营业吗 and the yellow bar's days (HY33, HY35, HY36) ----

// ypUpkeep asks keepers whether their entries are still there, folds those
// not said to be for long, and those whose yellow bar's days ran out.
// Says how many it touched. A store's follows its shop and is never asked.
func (a *App) ypUpkeep(ctx context.Context) (int, error) {
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	type told struct {
		code, name string
		to         int64
	}
	n := 0
	run := func(sql string, msg func(t told) Message, args ...any) error {
		rows, err := a.DB.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (told, error) {
			var t told
			return t, r.Scan(&t.code, &t.name, &t.to)
		})
		if err != nil {
			return err
		}
		for _, t := range list {
			n++
			if t.to != 0 {
				_ = tell(ctx, a.DB, t.to, msg(t))
			}
		}
		return nil
	}
	keeper := `coalesce(customer_id, CASE WHEN by_admin IS NULL THEN added_by END, 0)`
	// the yellow bar's days ran out: folded until it is said to be there
	if err := run(`UPDATE yp_entries SET status='folded', fold_why='flags', updated_at=now()
		WHERE status='live' AND flag_until < now() RETURNING code, name, `+keeper, func(t told) Message {
		return Message{Kind: "community", Title: fmt.Sprintf("%s 有人报错没人处理，先收起来了：点“还在营业”马上恢复", t.name),
			TitleEn: fmt.Sprintf("%s was folded: people said it may have closed and nobody answered. Tap “Still open” to bring it back", t.name),
			Link:    "/directory/" + t.code, Key: "yp.flag_folded", Args: map[string]string{"name": t.name}}
	}); err != nil {
		return n, err
	}
	// not said to be there for long: folded
	if err := run(`UPDATE yp_entries SET status='folded', fold_why='stale', updated_at=now()
		WHERE status='live' AND branch_id IS NULL AND by_admin IS NULL AND NOT `+ypOpsKeptSQL+` AND confirmed_at < now() - make_interval(days => $1)
		RETURNING code, name, `+keeper, func(t told) Message {
		return Message{Kind: "community", Title: fmt.Sprintf("%s 很久没确认还在营业，先收起来了：点“还在营业”马上恢复", t.name),
			TitleEn: fmt.Sprintf("%s was folded: it was not said to be open for long. Tap “Still open” to bring it back", t.name),
			Link:    "/directory/" + t.code, Key: "yp.stale_folded", Args: map[string]string{"name": t.name}}
	}, yr.ConfirmDays+yr.FoldDays); err != nil {
		return n, err
	}
	// half a year: asked once
	if err := run(`UPDATE yp_entries SET asked_at=now()
		WHERE id IN (SELECT id FROM yp_entries WHERE status='live' AND branch_id IS NULL AND by_admin IS NULL AND NOT `+ypOpsKeptSQL+`
			AND confirmed_at < now() - make_interval(days => $1) AND (asked_at IS NULL OR asked_at < confirmed_at) ORDER BY id LIMIT 500)
		RETURNING code, name, `+keeper, func(t told) Message {
		return Message{Kind: "community", Title: fmt.Sprintf("%s 还在营业吗？点一下“还在营业”", t.name),
			TitleEn: fmt.Sprintf("Is %s still open? Tap “Still open”", t.name),
			Link:    "/me/directory", Key: "yp.ask", Args: map[string]string{"name": t.name}}
	}, yr.ConfirmDays); err != nil {
		return n, err
	}
	return n, nil
}

// ---- 认领 (HY39–HY43) ----

// YpClaimIn claims an entry with the code texted to one of its numbers
// (Phone: which, from 0); Role: owner (老板), manager (店长).
type YpClaimIn struct {
	Role  string `json:"role"`
	Phone int    `json:"phone"`
	Code  string `json:"code"`
}

// ypClaimable: a shop or an institution someone else listed, not claimed,
// not a store's, not the platform's, not taken down.
func ypClaimable(e *ypRow) bool {
	return e.CustomerID == 0 && e.BranchID == 0 && e.ByAdmin == 0 && e.Kind != "person" && e.there()
}

// there: not deleted, made one with another or taken down.
func (e *ypRow) there() bool {
	st := e.state()
	return st != "deleted" && st != "removed" && e.MergedInto == 0
}

// ypAppealable: a shop or an institution someone claimed, whom another says
// it is not of (HY43).
func ypAppealable(e *ypRow) bool {
	return e.CustomerID != 0 && e.BranchID == 0 && e.ByAdmin == 0 && e.Kind != "person" && e.there()
}

var errYpNotClaimable = Err(http.StatusConflict, "YP_NOT_CLAIMABLE", "this entry is not one to claim")

// ypClaimNumber is the entry's number a code goes to: one that takes texts.
func ypClaimNumber(e *ypRow, i int) (string, error) {
	if i < 0 || i >= len(e.Phones) {
		return "", ErrValidation("no such number")
	}
	n, err := phoneOf(e.Phones[i].N, e.Country, phone.SMS)
	if err != nil {
		return "", ErrD(http.StatusUnprocessableEntity, "YP_NO_TEXTS", "this number takes no texts: send photos to the platform instead", nil)
	}
	return n, nil
}

// ypCodesEach: so many codes of the directory one customer has sent a day,
// to whatever numbers: three to each of every shop kept its owner from the
// claim (review bea0966 B52b-15).
const ypCodesEach = 10

// ypSendCode texts a code to a number for the directory, CodesDay a day to
// the number, ypCodesEach a day by the customer: of those that went out
// (review 1184f67 B52b-6: the gateway down for ten minutes used up the day).
func (a *App) ypSendCode(ctx context.Context, customerID int64, n, ip string) (string, error) {
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return "", err
	}
	var try int64
	dev, err := a.sendCode(ctx, n, ip, CodeYpPhone, func(tx pgx.Tx) error {
		var today int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM phone_verifications WHERE phone=$1 AND purpose=$2 AND NOT unsent
			AND created_at > now() - interval '24 hours'`, n, CodeYpPhone).Scan(&today); err != nil {
			return err
		}
		if today >= yr.CodesDay {
			return Err(http.StatusTooManyRequests, "OTP_DAILY_LIMIT", "too many codes today, please try again tomorrow")
		}
		// after the locks of the address and the number (sendCode), always
		// last: nobody waits for one another
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('yp_code:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		var asked int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM yp_tries WHERE customer_id=$1 AND kind='code' AND at > now() - interval '1 day'`,
			customerID).Scan(&asked); err != nil {
			return err
		}
		if asked >= ypCodesEach {
			return Err(http.StatusTooManyRequests, "YP_CODES_DAY", "you asked for too many codes today, please try again tomorrow")
		}
		return tx.QueryRow(ctx, `INSERT INTO yp_tries (customer_id, kind) VALUES ($1, 'code') RETURNING id`, customerID).Scan(&try)
	})
	if err != nil && try != 0 {
		if _, derr := a.DB.Exec(context.WithoutCancel(ctx), `DELETE FROM yp_tries WHERE id=$1`, try); derr != nil {
			log.Printf("verification code: uncount the unsent: %v", derr)
		}
	}
	return dev, err
}

// YpClaimCode texts a code to the entry's number for its claim (HY39), to
// one who may keep it.
func (a *App) YpClaimCode(ctx context.Context, customerID int64, code string, i int, ip string) (string, error) {
	if !ypCodeOK(code) {
		return "", errYpNotFound
	}
	e, err := loadYp(ctx, a.DB, `e.code = $1`, code, false)
	if err != nil {
		return "", err
	}
	if !ypClaimable(e) {
		return "", errYpNotClaimable
	}
	n, err := ypClaimNumber(e, i)
	if err != nil {
		return "", err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error { return a.ypMayKeep(ctx, tx, customerID, e.Country) }); err != nil {
		return "", err
	}
	return a.ypSendCode(ctx, customerID, n, ip)
}

// ClaimYp makes the customer the keeper of a shop someone else listed, by
// the code texted to its number (HY39): marked claimed, that number
// checked, theirs to change (what changes its name or number in 30 days is
// looked at first, HY43); 平台核实 as it was, for the platform looked at
// nothing (HY9); their own recommendation of it goes (HY28); the
// one who listed it is thanked; others waiting on the platform for it are
// told it was claimed (they may appeal).
func (a *App) ClaimYp(ctx context.Context, customerID int64, code string, in YpClaimIn) (*SavedYp, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	if in.Role != "owner" && in.Role != "manager" {
		return nil, ErrValidation("say who you are")
	}
	out := &SavedYp{}
	var e *ypRow
	var others []int64
	var result error
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		e, err = loadYp(ctx, tx, `e.code = $1`, code, true)
		if err != nil {
			return err
		}
		if !ypClaimable(e) {
			return errYpNotClaimable
		}
		if err := a.ypMayKeep(ctx, tx, customerID, e.Country); err != nil {
			return err
		}
		n, err := ypClaimNumber(e, in.Phone)
		if err != nil {
			return err
		}
		ok, err := a.useCode(ctx, tx, n, in.Code, CodeYpPhone)
		if err != nil {
			return err
		}
		if !ok {
			result = errBadCode
			return nil
		}
		now := time.Now()
		phones := slices.Clone(e.Phones)
		phones[in.Phone].OK = &now
		pj, _ := json.Marshal(phones)
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET customer_id=$2, claimed_at=now(), phones=$3, updated_at=now() WHERE id=$1`,
			e.ID, customerID, pj); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO yp_claims (entry_id, customer_id, kind, role, phone, status, decided_at)
			VALUES ($1, $2, 'code', $3, $4, 'approved', now())`, e.ID, customerID, in.Role, n); err != nil {
			return err
		}
		if e.PostID != 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM post_likes WHERE post_id=$1 AND customer_id=$2`, e.PostID, customerID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET likes = (SELECT count(*) FROM post_likes WHERE post_id=$1) WHERE id=$1`, e.PostID); err != nil {
				return err
			}
			if err := ypRecount(ctx, tx, e.PostID); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `UPDATE yp_claims SET status='gone', decided_at=now() WHERE entry_id=$1 AND status='pending' AND kind='photos'
			RETURNING customer_id`, e.ID)
		if err != nil {
			return err
		}
		if others, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return err
		}
		out.ID, out.Code, out.PostID, out.Status = e.ID, e.Code, e.PostID, e.state()
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result != nil {
		return nil, result
	}
	if e.AddedBy != 0 && e.AddedBy != customerID {
		_ = tell(ctx, a.DB, e.AddedBy, Message{Kind: "community", Title: fmt.Sprintf("你推荐的 %s 被老板认领了，谢谢你", e.Name),
			TitleEn: fmt.Sprintf("The owner claimed %s, which you recommended. Thank you", e.Name),
			Link:    "/directory/" + e.Code, Key: "yp.claimed", Args: map[string]string{"name": e.Name}})
	}
	for _, c := range others {
		// not of their own claim: they asked with photos, then took the code
		// (review bea0966 B52b-19)
		if c != customerID {
			_ = tell(ctx, a.DB, c, ypClaimGone(e))
		}
	}
	return out, nil
}

func ypClaimGone(e *ypRow) Message {
	return Message{Kind: "community", Title: fmt.Sprintf("%s 已经被人用条目上的电话认领了；如果是你的店，可以在那一页申诉", e.Name),
		TitleEn: fmt.Sprintf("%s was claimed with its number by someone else; if it is yours, appeal on its page", e.Name),
		Link:    "/directory/" + e.Code, Key: "yp.claim_gone", Args: map[string]string{"name": e.Name}}
}

// ypMayKeep: the customer may keep one more entry of their own there (the
// same as listing their own: the community's steps, not kept from the
// directory, fewer than their most, HY23).
func (a *App) ypMayKeep(ctx context.Context, tx pgx.Tx, customerID int64, country string) error {
	w, _, err := a.mayWrite(ctx, tx, customerID, "yp", 0)
	if err != nil {
		return err
	}
	quota, _, _, err := a.ypQuota(ctx, tx, customerID, country)
	if err != nil {
		return err
	}
	switch quota.Why {
	case "gate":
		return errGate(quota.Gate...)
	case "closed":
		return errYpOff
	case "blocked":
		return errYpBlocked(quota.BlockedUntil)
	case "off":
		return errCommunityOff
	case "paused":
		return errCommunityPaused
	case "muted":
		return errMuted(*w.muted)
	}
	if quota.Own >= quota.Max {
		return ErrD(http.StatusConflict, "YP_LIMIT", fmt.Sprintf("%d entries of your own at once", quota.Max),
			map[string]any{"max": quota.Max, "newbie": quota.Newbie})
	}
	return nil
}

// YpClaimAsk asks the platform: Kind photos (its number changed or takes
// no texts, HY40; Phone: the number now, which the entry takes once the
// platform agrees) or appeal (one claimed by someone else is theirs,
// HY43). The pictures go through 平台客服, kept there.
type YpClaimAsk struct {
	Kind    string `json:"kind"`
	Role    string `json:"role"`
	Phone   string `json:"phone"`
	Country string `json:"country"`
	Note    string `json:"note"`
}

// AskYpClaim files a claim for the platform to look at (HY40, HY43, HY58).
func (a *App) AskYpClaim(ctx context.Context, customerID int64, code string, in YpClaimAsk) (int64, error) {
	if !ypCodeOK(code) {
		return 0, errYpNotFound
	}
	if in.Kind != "photos" && in.Kind != "appeal" {
		return 0, ErrValidation("photos or appeal")
	}
	if in.Role != "owner" && in.Role != "manager" {
		return 0, ErrValidation("say who you are")
	}
	in.Note = clipRunes(strings.TrimSpace(in.Note), 500)
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('yp_claim:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		e, err := loadYp(ctx, tx, `e.code = $1`, code, true)
		if err != nil {
			return err
		}
		switch in.Kind {
		case "photos":
			if !ypClaimable(e) {
				return errYpNotClaimable
			}
		case "appeal":
			if !ypAppealable(e) || e.CustomerID == customerID {
				return errYpNotClaimable
			}
		}
		if err := a.ypMayKeep(ctx, tx, customerID, e.Country); err != nil {
			return err
		}
		n := ""
		if raw := strings.TrimSpace(in.Phone); raw != "" {
			cc := strings.ToUpper(strings.TrimSpace(in.Country))
			if cc == "" {
				cc = e.Country
			}
			if n, err = phoneOf(raw, cc, phone.Business); err != nil {
				return err
			}
		} else if in.Kind == "photos" {
			return ErrValidation("the number the shop has now")
		}
		var pending, open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE entry_id=$1), count(*) FROM yp_claims WHERE customer_id=$2 AND status='pending'`,
			e.ID, customerID).Scan(&pending, &open); err != nil {
			return err
		}
		if pending > 0 {
			return Err(http.StatusConflict, "YP_CLAIM_PENDING", "the platform is looking at your claim already")
		}
		if open >= ypClaimsOpen {
			return Err(http.StatusTooManyRequests, "YP_CLAIMS_OPEN", "the platform is looking at enough of your claims")
		}
		return tx.QueryRow(ctx, `INSERT INTO yp_claims (entry_id, customer_id, kind, role, phone, note) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			e.ID, customerID, in.Kind, in.Role, n, in.Note).Scan(&id)
	})
	return id, err
}

// AdminYpClaim is a claim as the platform's tab shows it: the entry, who
// asks, and, for an appeal, who keeps it now and how they came to.
type AdminYpClaim struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Role      string    `json:"role"`
	Phone     string    `json:"phone,omitempty"`
	Note      string    `json:"note,omitempty"`
	Status    string    `json:"status"`
	Why       string    `json:"why,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Entry     YpCard    `json:"entry"`
	// State of the entry: deleted or removed, there is nothing to give (B52b-9)
	State   string      `json:"state"`
	Phones  []string    `json:"phones"`
	Address string      `json:"address,omitempty"`
	Who     *AdminYpWho `json:"who"`
	// an appeal's other side: who keeps it, since when, and the claim that made them
	Keeper   *AdminYpWho  `json:"keeper,omitempty"`
	KeptFrom *time.Time   `json:"kept_from,omitempty"`
	KeptBy   *YpClaimSeen `json:"kept_by,omitempty"`
}

// YpClaimSeen is how a keeper came to keep an entry.
type YpClaimSeen struct {
	Kind  string    `json:"kind"`
	Role  string    `json:"role"`
	Phone string    `json:"phone,omitempty"`
	At    time.Time `json:"at"`
}

// AdminYpClaims lists the claims waiting (status pending) or those decided.
func (a *App) AdminYpClaims(ctx context.Context, status string) ([]AdminYpClaim, error) {
	if status == "" {
		status = "pending"
	}
	if !slices.Contains([]string{"pending", "approved", "rejected", "gone"}, status) {
		return nil, ErrValidation("no such status")
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.kind, c.role, c.phone, c.note, c.status, c.why, c.created_at, c.customer_id, c.entry_id
		FROM yp_claims c WHERE c.status=$1 AND c.kind <> 'code' ORDER BY c.created_at`+map[bool]string{true: ``, false: ` DESC`}[status == "pending"]+` LIMIT 100`, status)
	if err != nil {
		return nil, err
	}
	type raw struct {
		c       AdminYpClaim
		who, at int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (raw, error) {
		var x raw
		return x, r.Scan(&x.c.ID, &x.c.Kind, &x.c.Role, &x.c.Phone, &x.c.Note, &x.c.Status, &x.c.Why, &x.c.CreatedAt, &x.who, &x.at)
	})
	if err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	out := []AdminYpClaim{}
	for _, x := range list {
		e, err := loadYp(ctx, a.DB, `e.id = $1`, x.at, false)
		if err != nil {
			return nil, err
		}
		c := x.c
		c.Entry, c.State, c.Phones, c.Address = *e.card(yr, cats, nil, time.Now()), e.state(), phoneKeys(e.Phones), e.Address
		if c.Who, err = a.adminYpWho(ctx, x.who); err != nil {
			return nil, err
		}
		if e.CustomerID != 0 && e.CustomerID != x.who {
			if c.Keeper, err = a.adminYpWho(ctx, e.CustomerID); err != nil {
				return nil, err
			}
			c.KeptFrom = e.ClaimedAt
			var s YpClaimSeen
			err := a.DB.QueryRow(ctx, `SELECT kind, role, phone, coalesce(decided_at, created_at) FROM yp_claims
				WHERE entry_id=$1 AND customer_id=$2 AND status='approved' ORDER BY id DESC LIMIT 1`, e.ID, e.CustomerID).Scan(&s.Kind, &s.Role, &s.Phone, &s.At)
			if err == nil {
				c.KeptBy = &s
			} else if !isNoRows(err) {
				return nil, err
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// DecideYpClaim is the platform's answer (HY40, HY43): agreed, a photo
// claim makes the customer its keeper with the number they gave (not
// checked until they take a code to it), an appeal moves it to them from
// whoever kept it; refused, with why. Each is told. One who may not keep
// it by now (stopped, or keeping enough already) is not agreed to:
// YP_CLAIMER_CANT says why.
func (a *App) DecideYpClaim(ctx context.Context, actor AdminActor, id int64, approve bool, why string) error {
	why = clipRunes(strings.TrimSpace(why), 200)
	if !approve && why == "" {
		return ErrValidation("say why")
	}
	type note struct {
		to int64
		m  Message
	}
	var notes []note
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, ph string
		var customerID, entryID int64
		err := tx.QueryRow(ctx, `SELECT kind, phone, customer_id, entry_id FROM yp_claims WHERE id=$1 AND status='pending' AND kind <> 'code' FOR UPDATE`, id).
			Scan(&kind, &ph, &customerID, &entryID)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "YP_CLAIM_NOT_FOUND", "no such claim waiting")
		}
		if err != nil {
			return err
		}
		e, err := loadYp(ctx, tx, `e.id = $1`, entryID, true)
		if err != nil {
			return err
		}
		if !approve {
			if _, err := tx.Exec(ctx, `UPDATE yp_claims SET status='rejected', why=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, why, actor.ID); err != nil {
				return err
			}
			notes = append(notes, note{customerID, Message{Kind: "community", Title: fmt.Sprintf("你对 %s 的认领没有通过：%s", e.Name, why),
				TitleEn: fmt.Sprintf("Your claim of %s was not agreed: %s", e.Name, why), Link: "/directory/" + e.Code,
				Key: "yp.claim_no", Args: map[string]string{"name": e.Name, "why": why}}})
			return adminAudit(ctx, tx, actor, "yp.claim_no", "yp_claims", id, map[string]string{"code": e.Code, "why": why})
		}
		if err := a.ypMayKeep(ctx, tx, customerID, e.Country); err != nil {
			// asked for three shops at once, each was fine alone (review
			// bea0966 B52b-25)
			var no *Error
			if !errors.As(err, &no) {
				return err
			}
			return ErrD(http.StatusConflict, "YP_CLAIMER_CANT", "the one who asks cannot keep it now: "+no.Message, map[string]any{"why": no.Code, "more": no.Details})
		}
		before := e.CustomerID
		switch kind {
		case "photos":
			if !ypClaimable(e) {
				return Err(http.StatusConflict, "YP_CLAIM_TAKEN", "someone claimed it meanwhile: look at it as an appeal")
			}
			phones := []ypPhone{{N: ph}}
			pj, _ := json.Marshal(phones)
			// a number somebody says is their own stays off the page until the
			// platform has looked: it may be its WhatsApp still (review
			// 1184f67 B52b-8)
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET customer_id=$2, claimed_at=now(), phones=$3, phone_keys=$4, verified=false,
					held_at = CASE WHEN EXISTS (SELECT 1 FROM yp_number_complaints WHERE entry_id=$1 AND status='open') THEN held_at END, updated_at=now()
				WHERE id=$1`, e.ID, customerID, pj, phoneKeys(phones)); err != nil {
				return err
			}
		case "appeal":
			// deleted, or taken down, since it was asked: it was moved, and the
			// one who asked had nothing (review bea0966 B52b-9)
			if !ypAppealable(e) {
				return errYpNotClaimable
			}
			set := `customer_id=$2, claimed_at=now(), updated_at=now()`
			args := []any{e.ID, customerID}
			if ph != "" {
				phones := []ypPhone{{N: ph}}
				pj, _ := json.Marshal(phones)
				set += `, phones=$3, phone_keys=$4, verified=false`
				args = append(args, pj, phoneKeys(phones))
			}
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET `+set+` WHERE id=$1`, args...); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_claims SET status='approved', why=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, why, actor.ID); err != nil {
			return err
		}
		if e.PostID != 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM post_likes WHERE post_id=$1 AND customer_id=$2`, e.PostID, customerID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET likes = (SELECT count(*) FROM post_likes WHERE post_id=$1) WHERE id=$1`, e.PostID); err != nil {
				return err
			}
			if err := ypRecount(ctx, tx, e.PostID); err != nil {
				return err
			}
		}
		notes = append(notes, note{customerID, Message{Kind: "community", Title: fmt.Sprintf("你对 %s 的认领通过了，现在由你来管", e.Name),
			TitleEn: fmt.Sprintf("Your claim of %s was agreed: it is yours to keep now", e.Name), Link: "/directory/" + e.Code,
			Key: "yp.claim_ok", Args: map[string]string{"name": e.Name}}})
		if kind == "appeal" && before != 0 {
			notes = append(notes, note{before, Message{Kind: "community", Title: fmt.Sprintf("%s 经平台核实是别人的店，已经转给对方", e.Name),
				TitleEn: fmt.Sprintf("The platform found %s to be someone else's: it is theirs now", e.Name), Link: "/me/directory",
				Key: "yp.claim_moved", Args: map[string]string{"name": e.Name}}})
		}
		if kind == "photos" && e.AddedBy != 0 && e.AddedBy != customerID {
			notes = append(notes, note{e.AddedBy, Message{Kind: "community", Title: fmt.Sprintf("你推荐的 %s 被老板认领了，谢谢你", e.Name),
				TitleEn: fmt.Sprintf("The owner claimed %s, which you recommended. Thank you", e.Name), Link: "/directory/" + e.Code,
				Key: "yp.claimed", Args: map[string]string{"name": e.Name}}})
		}
		rows, err := tx.Query(ctx, `UPDATE yp_claims SET status='gone', decided_at=now() WHERE entry_id=$1 AND status='pending' AND kind='photos' AND id <> $2
			RETURNING customer_id`, e.ID, id)
		if err != nil {
			return err
		}
		gone, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, c := range gone {
			if c != customerID {
				notes = append(notes, note{c, ypClaimGone(e)})
			}
		}
		return adminAudit(ctx, tx, actor, "yp.claim_ok", "yp_claims", id, map[string]any{"code": e.Code, "kind": kind, "from": before})
	})
	if err != nil {
		return err
	}
	for _, n := range notes {
		_ = tell(ctx, a.DB, n.to, n.m)
	}
	return nil
}

// ---- 这是我的私人号码 (HY34) ----

// YpNumberCode texts a code to one of an entry's numbers, for the one it
// is to say it is theirs and they never listed it.
func (a *App) YpNumberCode(ctx context.Context, customerID int64, code string, i int, ip string) (string, error) {
	_, n, err := a.ypComplainable(ctx, a.DB, customerID, code, i, false)
	if err != nil {
		return "", err
	}
	// whoever they are, stopped in the directory too: the number is theirs
	return a.ypSendCode(ctx, customerID, n, ip)
}

func (a *App) ypComplainable(ctx context.Context, q Querier, customerID int64, code string, i int, lock bool) (*ypRow, string, error) {
	if !ypCodeOK(code) {
		return nil, "", errYpNotFound
	}
	e, err := loadYp(ctx, q, `e.code = $1`, code, lock)
	if err != nil {
		return nil, "", err
	}
	if e.state() != "live" || e.BranchID != 0 || e.ByAdmin != 0 {
		return nil, "", errYpNotFound
	}
	if e.keeps(customerID) {
		return nil, "", Err(http.StatusForbidden, "YP_OWN_FLAG", "you keep this entry: change it instead")
	}
	if i < 0 || i >= len(e.Phones) {
		return nil, "", ErrValidation("no such number")
	}
	n, err := phoneOf(e.Phones[i].N, e.Country, phone.SMS)
	if err != nil {
		return nil, "", ErrD(http.StatusUnprocessableEntity, "YP_NO_TEXTS", "this number takes no texts", nil)
	}
	return e, n, nil
}

// ComplainYpNumber is one proving with the code that a number on an entry
// is theirs and they never listed it: its numbers are hidden at once (号码
// 核对中) and the platform looks at it; its keeper is told.
func (a *App) ComplainYpNumber(ctx context.Context, customerID int64, code string, i int, otp string) error {
	var e *ypRow
	var result error
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var n string
		var err error
		e, n, err = a.ypComplainable(ctx, tx, customerID, code, i, true)
		if err != nil {
			return err
		}
		ok, err := a.useCode(ctx, tx, n, otp, CodeYpPhone)
		if err != nil {
			return err
		}
		if !ok {
			result = errBadCode
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO yp_number_complaints (entry_id, customer_id, phone) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			e.ID, customerID, n); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE yp_entries SET held_at=coalesce(held_at, now()) WHERE id=$1`, e.ID)
		return err
	})
	if err != nil {
		return err
	}
	if result != nil {
		return result
	}
	if keeper := e.CustomerID; keeper != 0 || e.AddedBy != 0 {
		if keeper == 0 {
			keeper = e.AddedBy
		}
		_ = tell(ctx, a.DB, keeper, Message{Kind: "community", Title: fmt.Sprintf("有人说 %s 上的号码是他的私人号码：号码先藏起来，平台核对中", e.Name),
			TitleEn: fmt.Sprintf("Someone says a number on %s is their private one: it is hidden while the platform looks", e.Name),
			Link:    "/directory/" + e.Code, Key: "yp.number_held", Args: map[string]string{"name": e.Name}})
	}
	return nil
}

// AdminYpNumber is a number complaint as the platform's tab shows it.
type AdminYpNumber struct {
	ID        int64       `json:"id"`
	Phone     string      `json:"phone"`
	Status    string      `json:"status"`
	Why       string      `json:"why,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	Entry     YpCard      `json:"entry"`
	Who       *AdminYpWho `json:"who,omitempty"`
	Keeper    *AdminYpWho `json:"keeper,omitempty"`
	Adder     *AdminYpWho `json:"adder,omitempty"`
	// Verified: the keeper took a code to this number themselves
	Verified bool `json:"verified"`
}

// AdminYpNumbers lists the complaints open, or decided.
func (a *App) AdminYpNumbers(ctx context.Context, status string) ([]AdminYpNumber, error) {
	if status == "" {
		status = "open"
	}
	if !slices.Contains([]string{"open", "upheld", "rejected"}, status) {
		return nil, ErrValidation("no such status")
	}
	rows, err := a.DB.Query(ctx, `SELECT id, phone, status, why, created_at, coalesce(customer_id, 0), entry_id FROM yp_number_complaints
		WHERE status=$1 ORDER BY created_at`+map[bool]string{true: ``, false: ` DESC`}[status == "open"]+` LIMIT 100`, status)
	if err != nil {
		return nil, err
	}
	type raw struct {
		c       AdminYpNumber
		who, at int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (raw, error) {
		var x raw
		return x, r.Scan(&x.c.ID, &x.c.Phone, &x.c.Status, &x.c.Why, &x.c.CreatedAt, &x.who, &x.at)
	})
	if err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	out := []AdminYpNumber{}
	for _, x := range list {
		e, err := loadYp(ctx, a.DB, `e.id = $1`, x.at, false)
		if err != nil {
			return nil, err
		}
		c := x.c
		c.Entry = *e.card(yr, cats, nil, time.Now())
		for _, p := range e.Phones {
			if p.N == c.Phone && p.OK != nil {
				c.Verified = true
			}
		}
		if c.Who, err = a.adminYpWho(ctx, x.who); err != nil {
			return nil, err
		}
		if c.Keeper, err = a.adminYpWho(ctx, e.CustomerID); err != nil {
			return nil, err
		}
		if c.Adder, err = a.adminYpWho(ctx, e.AddedBy); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// DecideYpNumber is the platform's answer to a number complaint: upheld,
// the number comes off the entry (a person's entry left with none is
// folded); not, it shows again. The numbers stay hidden while another
// complaint of it is open.
func (a *App) DecideYpNumber(ctx context.Context, actor AdminActor, id int64, uphold bool, why string) error {
	why = clipRunes(strings.TrimSpace(why), 200)
	var keeper, who int64
	var name, code string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var ph string
		var entryID int64
		err := tx.QueryRow(ctx, `SELECT phone, entry_id, coalesce(customer_id, 0) FROM yp_number_complaints WHERE id=$1 AND status='open' FOR UPDATE`, id).
			Scan(&ph, &entryID, &who)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "YP_NUMBER_NOT_FOUND", "no such complaint open")
		}
		if err != nil {
			return err
		}
		e, err := loadYp(ctx, tx, `e.id = $1`, entryID, true)
		if err != nil {
			return err
		}
		name, code = e.Name, e.Code
		keeper = e.CustomerID
		if keeper == 0 {
			keeper = e.AddedBy
		}
		status := "rejected"
		if uphold {
			status = "upheld"
			phones := slices.DeleteFunc(slices.Clone(e.Phones), func(p ypPhone) bool { return p.N == ph })
			pj, _ := json.Marshal(phones)
			// off its WhatsApp and Viber too (review bea0966 B52b-6)
			msgs := maps.Clone(e.Messengers)
			maps.DeleteFunc(msgs, func(_, v string) bool { return v == ph })
			mj, _ := json.Marshal(msgs)
			fold := e.Kind == "person" && len(phones) == 0
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET phones=$2, phone_keys=$3, messengers=$5,
					status = CASE WHEN $4 AND status = 'live' THEN 'folded' ELSE status END,
					fold_why = CASE WHEN $4 AND status = 'live' THEN 'platform' ELSE fold_why END, updated_at=now()
				WHERE id=$1`, e.ID, pj, phoneKeys(phones), fold, mj); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_number_complaints SET status=$2, why=$3, decided_by=$4, decided_at=now() WHERE id=$1`,
			id, status, why, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET held_at=NULL WHERE id=$1
			AND NOT EXISTS (SELECT 1 FROM yp_number_complaints WHERE entry_id=$1 AND status='open')`, e.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.number_"+status, "yp_number_complaints", id, map[string]string{"code": e.Code, "why": why})
	})
	if err != nil {
		return err
	}
	if uphold && keeper != 0 {
		_ = tell(ctx, a.DB, keeper, Message{Kind: "community", Title: fmt.Sprintf("%s 上有一个号码经平台核实是别人的私人号码，已经拿掉", name),
			TitleEn: fmt.Sprintf("A number on %s was found to be someone else's private one and was taken off", name),
			Link:    "/directory/" + code, Key: "yp.number_removed", Args: map[string]string{"name": name}})
	}
	if !uphold && who != 0 {
		_ = tell(ctx, a.DB, who, Message{Kind: "community", Title: fmt.Sprintf("你说 %s 上的号码是你的：平台核对后没有拿掉。%s", name, why),
			TitleEn: fmt.Sprintf("You said a number on %s is yours: the platform looked and kept it. %s", name, why),
			Link:    "/directory/" + code, Key: "yp.number_kept", Args: map[string]string{"name": name, "why": why}})
	}
	return nil
}
