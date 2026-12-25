package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's fee, third batch (docs/PLATFORM_FEE_DESIGN.md §4.4,
// §4.8–§4.11, §13.3): a merchant that owes up to its limit can only look.
//
// Each fee book (a merchant's fees in one currency) has a state
// (fee_book_states). It is stopped the moment what is owed reaches the
// limit, or when its oldest unpaid fee has stood too long (FW12); it works
// again when it is paid off, never for paying a part (FW14). A merchant is
// stopped while one of its books is, unless the platform lets it through
// for some days (fee_locked() in the database, which everything asks).
// Nothing here moves money: the books are what they were (W63–W68), and
// W69 checks that the states follow them.

const (
	// feePassMax: the longest the platform may let a stopped merchant work (§4.11)
	feePassMax = 7 * 24 * time.Hour
	// feeGrace: a limit that went down below what a merchant owes stops it
	// only after this long (§4.9)
	feeGrace = 3 * 24 * time.Hour
	// the two reminders before the oldest unpaid fee has stood too long:
	// this many days before (§4.8), sooner where it may stand only a few
	// days (lateLines)
	feeLateFirst = 15
	feeLateLast  = 5
)

// feeOwnEnded is why a book was given feeGrace: not the platform's hand
// now, but a wider limit of the merchant's own that ran out.
const feeOwnEnded = "own_ended"

// feeLimit is what counts for a book now: the limit, the two reminder
// lines in percent of it, how many days its oldest unpaid fee may stand (0:
// no such rule) and what is too little to be stopped for standing long.
type feeLimit struct {
	Limit        int64
	Warn1, Warn2 int
	OverdueDays  int
	Small        int64
}

// feeLimitOf reads a merchant's limit in a currency: its own while that
// lasts, else the currency's; nil when the platform set none.
func feeLimitOf(ctx context.Context, q Querier, merchantID int64, currency string) (*feeLimit, error) {
	var l feeLimit
	var lim *int64
	err := q.QueryRow(ctx, `SELECT fee_limit_of($1, $2), COALESCE(l.warn1_pct, 70), COALESCE(l.warn2_pct, 90), COALESCE(l.overdue_days, 0),
		COALESCE(l.small_amount, 0) FROM (SELECT 1) x LEFT JOIN fee_limits l ON l.currency = $2`, merchantID, currency).
		Scan(&lim, &l.Warn1, &l.Warn2, &l.OverdueDays, &l.Small)
	if err != nil {
		return nil, wrap("fee limit", err)
	}
	if lim == nil {
		return nil, nil
	}
	l.Limit = *lim
	return &l, nil
}

// warnLevel is which reminder what is owed has reached: 0, 1 or 2.
func (l *feeLimit) warnLevel(due int64) int {
	switch {
	case l == nil || due <= 0:
		return 0
	case due*100 >= l.Limit*int64(l.Warn2):
		return 2
	case due*100 >= l.Limit*int64(l.Warn1):
		return 1
	}
	return 0
}

// lateLines are how many days before the oldest unpaid fee has stood too
// long the two reminders go: 15 and 5, and no more than half and a quarter
// of the days it may stand. With five days to stand, "5 days left" was said
// of every fee the moment it was booked (review d70f746 B44-17).
func (l *feeLimit) lateLines() (first, last int) {
	return min(feeLateFirst, l.OverdueDays/2), min(feeLateLast, l.OverdueDays/4)
}

// feeSync says what else is known when a book's state is looked at again.
type feeSync struct {
	// PaidOff: a payment was just confirmed at no less than what was owed
	// when the merchant sent it in, which was then. For a book stopped
	// before that it counts as paid off, although orders completed
	// meanwhile added a little; one sent in before the book was stopped is
	// a part like any other (FW14; brian, 2026-12-25, B44-12).
	PaidOff *time.Time
	// Late: also look at how long the oldest unpaid fee has stood. Time
	// moves that, not the books, so the watch (every ten minutes) asks, and whoever
	// changes a limit; a fee booked does not.
	Late bool
	// Relimit: the limit was just changed by the platform. A book stopped
	// for the limit that is below the new one works again; one above a
	// lower one is given feeGrace first.
	Relimit bool
	// By is the administrator behind it, when there is one.
	By AdminActor
	// At: look as of this time and not now (FeeWatchMerchant).
	At *time.Time
}

// feeBookState is a row of fee_book_states.
type feeBookState struct {
	Warned, LateWarned int
	LockedAt           *time.Time
	LockWhy            string
	GraceUntil         *time.Time
	// SeenLimit is the limit the book was last looked at with, nil for none.
	SeenLimit *int64
}

// feeBookSync brings one book's state in line with what it owes now
// (FW12, FW14), in the caller's transaction: stopped, working again, or
// reminded. It is called after everything that changes what is owed (the
// book's fee_due account is locked by then, which keeps two of these apart),
// by the watch and when a limit changes. What it tells the merchant
// (the platform's note, a push, a text message) is queued in the same
// transaction, so nothing is said of a change that did not happen.
func feeBookSync(ctx context.Context, tx pgx.Tx, merchantID int64, currency string, opt feeSync) error {
	var acct, due int64
	err := tx.QueryRow(ctx, `SELECT id, balance FROM wallet_accounts WHERE merchant_id = $1 AND kind = 'fee_due' AND currency = $2
		FOR UPDATE`, merchantID, currency).Scan(&acct, &due)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return wrap("fee book", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO fee_book_states (merchant_id, currency) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		merchantID, currency); err != nil {
		return wrap("fee book state", err)
	}
	var st feeBookState
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT warned, late_warned, locked_at, lock_why, grace_until, seen_limit, now() FROM fee_book_states
		WHERE merchant_id = $1 AND currency = $2 FOR UPDATE`, merchantID, currency).
		Scan(&st.Warned, &st.LateWarned, &st.LockedAt, &st.LockWhy, &st.GraceUntil, &st.SeenLimit, &now); err != nil {
		return wrap("fee book state", err)
	}
	if opt.At != nil {
		now = *opt.At
	}
	lim, err := feeLimitOf(ctx, tx, merchantID, currency)
	if err != nil {
		return err
	}
	over := lim != nil && due >= lim.Limit
	var seen *int64
	if lim != nil {
		seen = &lim.Limit
	}
	if !samePtr(seen, st.SeenLimit) {
		if _, err := tx.Exec(ctx, `UPDATE fee_book_states SET seen_limit = $3 WHERE merchant_id = $1 AND currency = $2`,
			merchantID, currency, seen); err != nil {
			return wrap("fee book state", err)
		}
	}
	// a wider limit of the merchant's own ran out since: what counts now is
	// lower without anybody having set it, and the merchant is given the
	// same time as when the platform lowers it (§13.3; review d70f746 B44-1)
	ranOut := !opt.Relimit && lim != nil && st.SeenLimit != nil && *st.SeenLimit > lim.Limit && due < *st.SeenLimit
	// how long the oldest unpaid fee has stood, in whole days
	age := -1
	if opt.Late && lim != nil && lim.OverdueDays > 0 && due > lim.Small {
		var oldest *time.Time
		if err := tx.QueryRow(ctx, `SELECT fee_oldest_unpaid($1)`, acct).Scan(&oldest); err != nil {
			return wrap("fee book age", err)
		}
		if oldest != nil {
			age = int(now.Sub(*oldest) / (24 * time.Hour))
		}
	}
	late := age >= 0 && age >= lim.OverdueDays

	if st.LockedAt != nil {
		paid := due <= 0 || (opt.PaidOff != nil && opt.PaidOff.After(*st.LockedAt))
		raised := opt.Relimit && st.LockWhy == "limit" && !over && !late
		if (paid && !over) || raised {
			why := "paid"
			if raised && !paid {
				why = "limit_up"
			}
			return feeUnlock(ctx, tx, merchantID, currency, due, lim, why, opt.By)
		}
		return nil
	}

	grace := st.GraceUntil != nil && st.GraceUntil.After(now)
	if (opt.Relimit || ranOut) && over && !grace {
		// the limit went down below what is owed (or was set for the first
		// time below it, or a wider one ran out): told now, stopped in feeGrace unless it is paid
		// down meanwhile (§4.9). A book that was under its limit a moment
		// ago is never stopped by the platform's own hand at once.
		until := now.Add(feeGrace)
		if _, err := tx.Exec(ctx, `UPDATE fee_book_states SET grace_until = $3, warned = 2 WHERE merchant_id = $1 AND currency = $2`,
			merchantID, currency, until); err != nil {
			return wrap("fee book grace", err)
		}
		why := ""
		if ranOut {
			why = feeOwnEnded
		}
		return feeTell(ctx, tx, feeEvent{MerchantID: merchantID, Currency: currency, Kind: "limit_down", Why: why, Due: due,
			Limit: lim.Limit, Until: &until, By: opt.By})
	}
	switch {
	case over && !grace:
		return feeLock(ctx, tx, merchantID, currency, "limit", due, lim, age)
	case late:
		return feeLock(ctx, tx, merchantID, currency, "overdue", due, lim, age)
	}

	// the reminders, each once on the way up; back under a line, it may be
	// said again the next time
	level := lim.warnLevel(due)
	lateLevel := 0
	if age >= 0 {
		first, last := lim.lateLines()
		switch left := lim.OverdueDays - age; {
		case left <= last:
			lateLevel = 2
		case left <= first:
			lateLevel = 1
		}
	} else if !opt.Late && lim != nil && due > lim.Small {
		lateLevel = st.LateWarned // not looked at now: as it was
	}
	clear := st.GraceUntil != nil && !grace
	if grace {
		level = max(level, st.Warned) // told when the limit went down
	}
	if level != st.Warned || lateLevel != st.LateWarned || clear {
		if _, err := tx.Exec(ctx, `UPDATE fee_book_states SET warned = $3, late_warned = $4,
			grace_until = CASE WHEN $5 THEN NULL ELSE grace_until END WHERE merchant_id = $1 AND currency = $2`,
			merchantID, currency, level, lateLevel, clear); err != nil {
			return wrap("fee book state", err)
		}
	}
	if level > st.Warned {
		if err := feeTell(ctx, tx, feeEvent{MerchantID: merchantID, Currency: currency, Kind: fmt.Sprintf("warn%d", level), Due: due,
			Limit: lim.Limit, Pct: map[int]int{1: lim.Warn1, 2: lim.Warn2}[level]}); err != nil {
			return err
		}
	}
	if lateLevel > st.LateWarned {
		return feeTell(ctx, tx, feeEvent{MerchantID: merchantID, Currency: currency, Kind: fmt.Sprintf("late%d", lateLevel), Due: due,
			Limit: lim.Limit, Days: lim.OverdueDays, Left: max(lim.OverdueDays-age, 0)})
	}
	return nil
}

// feeLock stops a book (FW12): from now on its merchant can only look,
// unless the platform is letting it through.
func feeLock(ctx context.Context, tx pgx.Tx, merchantID int64, currency, why string, due int64, lim *feeLimit, age int) error {
	was, err := feeLockedTx(ctx, tx, merchantID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE fee_book_states SET locked_at = now(), lock_why = $3, lock_due = $4, lock_limit = $5, warned = 2,
		grace_until = NULL WHERE merchant_id = $1 AND currency = $2`, merchantID, currency, why, due, lim.Limit); err != nil {
		return wrap("fee lock", err)
	}
	ev := feeEvent{MerchantID: merchantID, Currency: currency, Kind: "locked", Why: why, Due: due, Limit: lim.Limit, Days: lim.OverdueDays}
	if err := tx.QueryRow(ctx, `SELECT m.fee_pass_until FROM merchants m WHERE m.id = $1 AND m.fee_pass_until > now()`, merchantID).
		Scan(&ev.Until); err != nil && !isNoRows(err) {
		return wrap("fee lock", err)
	}
	if err := feeTell(ctx, tx, ev); err != nil {
		return err
	}
	return feeLockChanged(ctx, tx, merchantID, was)
}

// feeUnlock lets a book work again (FW14). When it was the merchant's last
// stopped book, a pass the platform gave has nothing left to do.
func feeUnlock(ctx context.Context, tx pgx.Tx, merchantID int64, currency string, due int64, lim *feeLimit, why string, by AdminActor) error {
	was, err := feeLockedTx(ctx, tx, merchantID)
	if err != nil {
		return err
	}
	level := lim.warnLevel(due)
	if _, err := tx.Exec(ctx, `UPDATE fee_book_states SET locked_at = NULL, lock_why = '', lock_due = 0, lock_limit = 0, warned = $3,
		late_warned = 0, grace_until = NULL WHERE merchant_id = $1 AND currency = $2`, merchantID, currency, level); err != nil {
		return wrap("fee unlock", err)
	}
	var left int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM fee_book_states WHERE merchant_id = $1 AND locked_at IS NOT NULL`, merchantID).
		Scan(&left); err != nil {
		return wrap("fee unlock", err)
	}
	if left == 0 {
		if _, err := tx.Exec(ctx, `UPDATE merchants SET fee_pass_until = NULL, fee_pass_note = '', fee_pass_by = NULL, fee_pass_at = NULL
			WHERE id = $1 AND fee_pass_until IS NOT NULL`, merchantID); err != nil {
			return wrap("fee unlock", err)
		}
	}
	ev := feeEvent{MerchantID: merchantID, Currency: currency, Kind: "unlocked", Why: why, Due: due, Left: left, By: by}
	if lim != nil {
		ev.Limit = lim.Limit
	}
	if err := feeTell(ctx, tx, ev); err != nil {
		return err
	}
	return feeLockChanged(ctx, tx, merchantID, was)
}

// feeLockedTx: is the merchant stopped now, as the transaction sees it.
func feeLockedTx(ctx context.Context, q Querier, merchantID int64) (bool, error) {
	var locked bool
	err := q.QueryRow(ctx, `SELECT fee_locked($1) IS NOT NULL`, merchantID).Scan(&locked)
	return locked, wrap("fee locked", err)
}

// feeLockChanged follows a change that may have stopped a merchant or let
// it work again (was: how it stood before): every open page of it reads
// again, and whoever listens with a key or an address is told
// (merchant.fee_locked, merchant.fee_unlocked; §4.14). The event is written
// once for each of the merchant's stores: keys and addresses are of stores,
// and one that reaches only the second store hears of it like the others.
func feeLockChanged(ctx context.Context, tx pgx.Tx, merchantID int64, was bool) error {
	now, err := feeLockedTx(ctx, tx, merchantID)
	if err != nil || now == was {
		return err
	}
	if err := merchantChanged(ctx, tx, merchantID); err != nil {
		return err
	}
	typ := "merchant.fee_unlocked"
	if now {
		typ = "merchant.fee_locked"
	}
	_, err = tx.Exec(ctx, `SELECT open_event(b.id, $2, 'merchant', $1, '{}')
		FROM (SELECT id FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL ORDER BY id) b`, merchantID, typ)
	return wrap("fee lock event", err)
}

// ---- what the merchant is told (§4.8) ----

// feeEvent is one thing that happened to a merchant for what it owes: kept
// (fee_events) and told.
type feeEvent struct {
	MerchantID int64
	Currency   string
	Kind       string
	Why        string
	Due, Limit int64
	Pct        int        // the reminder's line, percent of the limit
	Days, Left int        // how long the oldest fee may stand, the days left (or, of unlocked, the books still stopped)
	Until      *time.Time // a pass or a grace ends
	Note       string
	By         AdminActor
}

// feeTell keeps an event and queues what tells the merchant of it: the
// platform's note to every store; from the second reminder on a push to
// the owners; a text message to them only when the merchant is stopped.
func feeTell(ctx context.Context, tx pgx.Tx, e feeEvent) error {
	var byID *int64
	var byName string
	if e.By.ID != 0 {
		byID = &e.By.ID
		if err := tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(display_name, ''), username) FROM users WHERE id = $1`, e.By.ID).
			Scan(&byName); err != nil && !isNoRows(err) {
			return wrap("fee event", err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO fee_events (merchant_id, currency, kind, why, due, limit_amount, until, note, by_id, by_name)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, e.MerchantID, e.Currency, e.Kind, e.Why, e.Due, e.Limit, e.Until, e.Note,
		byID, byName); err != nil {
		return wrap("fee event", err)
	}
	var tz string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(wallet_book_tz(-$1::bigint), (SELECT b.timezone FROM branches b WHERE b.merchant_id = $1
		ORDER BY b.deleted_at IS NOT NULL, b.id LIMIT 1), 'UTC')`, e.MerchantID).Scan(&tz); err != nil {
		return wrap("fee event", err)
	}
	zh, en, short := feeEventText(e, tz)
	if zh == "" {
		return nil
	}
	var stores []int64
	if err := pgxCollectInt64(ctx, tx, &stores, `SELECT id FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL ORDER BY id`,
		e.MerchantID); err != nil {
		return wrap("fee event", err)
	}
	for _, id := range stores {
		if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: id, Text: zh + "\n" + en}); err != nil {
			return err
		}
	}
	push := e.Kind == "warn2" || e.Kind == "locked" || e.Kind == "unlocked" || e.Kind == "late2" || e.Kind == "pass_end"
	sms := e.Kind == "locked" && e.Until == nil
	if !push && !sms {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT u.id, u.phone FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
			JOIN users u ON u.id = r.user_id
		WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND r.role = 'owner' AND u.active ORDER BY u.id`, e.MerchantID)
	if err != nil {
		return wrap("fee event", err)
	}
	type owner struct {
		id    int64
		phone string
	}
	var owners []owner
	for rows.Next() {
		var o owner
		if err := rows.Scan(&o.id, &o.phone); err != nil {
			rows.Close()
			return wrap("fee event", err)
		}
		owners = append(owners, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return wrap("fee event", err)
	}
	for _, o := range owners {
		if push {
			if err := enqueue(ctx, tx, "push", pushJob{UserID: o.id, Message: PushMessage{Title: "平台服务费 · Platform service fee",
				Body: short, Tag: "fee", URL: "/merchant/fees"}}); err != nil {
				return err
			}
		}
		if sms && o.phone != "" {
			if err := enqueue(ctx, tx, "sms", smsJob{Phone: o.phone, Message: short}); err != nil {
				return err
			}
		}
	}
	return nil
}

// feeWhen writes a moment for a merchant, in its book's time zone.
func feeWhen(t *time.Time, tz string) string {
	if t == nil {
		return ""
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

// feeEventText is what a merchant reads of an event: the platform's note in
// Chinese and English, and one short line for a push or a text message.
func feeEventText(e feeEvent, tz string) (zh, en, short string) {
	due, lim := fmtMoney(e.Due, e.Currency), fmtMoney(e.Limit, e.Currency)
	const where, whereEn = "请在“财务 → 平台服务费”付款。", "Pay in Finance → Platform service fee."
	const only = "到上限后店铺只能查看、不能接新单。"
	const onlyEn = "At the limit the store can only be looked at and takes no new orders."
	switch e.Kind {
	case "warn1", "warn2":
		zh = fmt.Sprintf("【平台服务费】欠费 %s，已到上限 %s 的 %d%%。%s%s", due, lim, e.Pct, only, where)
		en = fmt.Sprintf("[Platform service fee] You owe %s, %d%% of the limit of %s. %s %s", due, e.Pct, lim, onlyEn, whereEn)
		short = fmt.Sprintf("平台服务费欠 %s，已到上限 %s 的 %d%%，到上限后店铺只能查看。Platform fee owed: %s of %s.", due, lim, e.Pct, due, lim)
	case "late1", "late2":
		zh = fmt.Sprintf("【平台服务费】最早一笔服务费再过 %d 天就拖满 %d 天，到时店铺只能查看、不能接新单。现在欠 %s。%s", e.Left, e.Days, due, where)
		en = fmt.Sprintf("[Platform service fee] Your oldest unpaid fee will have stood %d days in %d days; the store can then only be looked at and takes no new orders. You owe %s now. %s",
			e.Days, e.Left, due, whereEn)
		short = fmt.Sprintf("平台服务费最早一笔再过 %d 天拖满 %d 天，到时店铺只能查看；现在欠 %s。Platform fee overdue in %d days: %s.", e.Left, e.Days, due, e.Left, due)
	case "locked":
		reason := fmt.Sprintf("欠费 %s，达到上限 %s", due, lim)
		reasonEn := fmt.Sprintf("you owe %s, the limit is %s", due, lim)
		if e.Why == "overdue" {
			reason = fmt.Sprintf("最早一笔服务费已拖欠 %d 天，现在欠 %s", e.Days, due)
			reasonEn = fmt.Sprintf("your oldest unpaid fee has stood %d days, you owe %s now", e.Days, due)
		}
		if e.Until != nil {
			at := feeWhen(e.Until, tz)
			zh = fmt.Sprintf("【平台服务费】%s。平台已放行到 %s，到时还没付清，店铺只能查看。%s", reason, at, where)
			en = fmt.Sprintf("[Platform service fee] %s. The platform lets the store work until %s; unpaid by then, it can only be looked at. %s",
				upperFirst(reasonEn), at, whereEn)
			short = fmt.Sprintf("平台服务费：%s，放行到 %s。Platform fee: %s.", reason, at, reasonEn)
			break
		}
		zh = fmt.Sprintf("【平台服务费】店铺已停用：%s。现在只能查看，手上的单可以做完；付清后自动恢复。%s", reason, where)
		en = fmt.Sprintf("[Platform service fee] The store is stopped: %s. It can only be looked at now, and the orders in hand can be finished; it works again by itself once paid off. %s",
			reasonEn, whereEn)
		short = fmt.Sprintf("店铺已停用：平台服务费%s。付清后自动恢复，请到后台“财务 → 平台服务费”付款。Store stopped: platform fee, %s.", reason, reasonEn)
	case "unlocked":
		dz, de := feeDueText(e.Due, e.Currency)
		how, howEn := "欠费已付清", "The fee is paid off"
		if e.Why == "limit_up" {
			how, howEn = "平台调高了欠费上限", "The platform raised the limit"
		}
		if e.Left > 0 {
			zh = fmt.Sprintf("【平台服务费】%s（%s 的账，%s），但还有另一种货币的欠费到了上限，店铺仍然只能查看。", how, e.Currency, dz)
			en = fmt.Sprintf("[Platform service fee] %s (%s; %s), but what you owe in another currency is at its limit: the store can still only be looked at.",
				howEn, e.Currency, de)
			short = fmt.Sprintf("平台服务费：%s（%s 的账），另一种货币仍到上限，店铺仍只能查看。%s (%s), another currency is still at its limit.",
				how, e.Currency, howEn, e.Currency)
			break
		}
		zh = fmt.Sprintf("【平台服务费】%s，店铺已恢复，可以正常使用。%s。", how, dz)
		en = fmt.Sprintf("[Platform service fee] %s: the store works again. %s.", howEn, upperFirst(de))
		short = fmt.Sprintf("%s，店铺已恢复。%s: the store works again.", how, howEn)
	case "pass":
		at := feeWhen(e.Until, tz)
		// why (e.Note) is the platform's own: its form says the merchant does
		// not see it, and the store's page does not show it (feeLockView;
		// review d70f746 B44-4)
		zh = fmt.Sprintf("【平台服务费】平台已临时放行到 %s，到时还没付清，店铺只能查看。现在欠 %s。%s", at, due, where)
		en = fmt.Sprintf("[Platform service fee] The platform lets the store work until %s. Unpaid by then, it can only be looked at. You owe %s now. %s",
			at, due, whereEn)
	case "pass_off", "pass_end":
		how, howEn := "临时放行已到期", "The time the platform let the store work is over"
		if e.Kind == "pass_off" {
			how, howEn = "平台结束了临时放行", "The platform ended the time it let the store work"
		}
		zh = fmt.Sprintf("【平台服务费】%s，欠费还没付清（%s），店铺现在只能查看。%s", how, due, where)
		en = fmt.Sprintf("[Platform service fee] %s and the fee is not paid off (%s): the store can only be looked at now. %s", howEn, due, whereEn)
		short = fmt.Sprintf("%s，平台服务费还欠 %s，店铺现在只能查看。%s; platform fee owed: %s.", how, due, howEn, due)
	case "limit_down":
		at := feeWhen(e.Until, tz)
		how, howEn := "平台把欠费上限调到 "+lim, "The platform set the limit to "+lim
		if e.Why == feeOwnEnded {
			how, howEn = "给你单独放宽的欠费上限到期了，现在的上限是 "+lim, "The wider limit agreed for you is over, the limit is "+lim+" now"
		}
		zh = fmt.Sprintf("【平台服务费】%s，现在欠 %s，已经超过。请在 %s 前付款，否则店铺只能查看。%s", how, due, at, where)
		en = fmt.Sprintf("[Platform service fee] %s; you owe %s, which is over it. Pay before %s, or the store can only be looked at. %s",
			howEn, due, at, whereEn)
	}
	return zh, en, short
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ---- the gate (FW13) ----

// FeeLock is why a merchant can only look: the book that stopped it.
type FeeLock struct {
	MerchantID int64     `json:"merchant_id"`
	Currency   string    `json:"currency"`
	Due        int64     `json:"due"`
	Limit      int64     `json:"limit"`
	Why        string    `json:"why"` // limit, overdue
	Since      time.Time `json:"since"`
}

// FeeLockOf is the book a merchant is stopped for (the one stopped
// first), nil when it is not stopped.
func (a *App) FeeLockOf(ctx context.Context, merchantID int64) (*FeeLock, error) {
	return feeLockOf(ctx, a.DB, merchantID)
}

func feeLockOf(ctx context.Context, q Querier, merchantID int64) (*FeeLock, error) {
	l := FeeLock{MerchantID: merchantID}
	var lim *int64
	err := q.QueryRow(ctx, `SELECT s.currency, COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = s.merchant_id
			AND w.kind = 'fee_due' AND w.currency = s.currency), 0), fee_limit_of(s.merchant_id, s.currency), s.lock_limit, s.lock_why, s.locked_at
		FROM fee_book_states s WHERE s.merchant_id = $1 AND s.locked_at IS NOT NULL AND fee_locked($1) IS NOT NULL
		ORDER BY s.locked_at, s.currency LIMIT 1`, merchantID).Scan(&l.Currency, &l.Due, &lim, &l.Limit, &l.Why, &l.Since)
	if isNoRows(err) {
		return nil, nil
	} else if err != nil {
		return nil, wrap("fee lock", err)
	}
	if lim != nil {
		l.Limit = *lim
	}
	return &l, nil
}

// ErrFeeLocked is what a write is answered with while the merchant can
// only look (§4.9, §4.14): 402, with what is owed, the limit and the currency.
func ErrFeeLocked(l *FeeLock) *Error {
	var d any
	if l != nil {
		d = l
	}
	return ErrD(http.StatusPaymentRequired, "FEE_LOCKED",
		"the store can only be looked at until the platform service fee is paid off", d)
}

// FeeLockError answers a write the gate holds back.
func (a *App) FeeLockError(ctx context.Context, merchantID int64) error {
	l, err := a.FeeLockOf(ctx, merchantID)
	if err != nil {
		return err
	}
	return ErrFeeLocked(l)
}

// MerchantFeeLocked: is the merchant of a store stopped now. For what has
// no signed-in member of the merchant to ask (a key, a platform's push).
func (a *App) MerchantFeeLocked(ctx context.Context, merchantID int64) (bool, error) {
	return feeLockedTx(ctx, a.DB, merchantID)
}

// feeLockedStore refuses in a transaction what a stopped merchant's store
// may not begin (a new table, a booking the staff write): the routes are
// held back before they get here, this is for whatever comes another way.
func feeLockedStore(ctx context.Context, q Querier, b *Branch) error {
	if !b.FeeLocked {
		return nil
	}
	l, err := feeLockOf(ctx, q, b.MerchantID)
	if err != nil {
		return err
	}
	return ErrFeeLocked(l)
}

// ---- the limits (§4.4) ----

// FeeLimit is the limit of a currency as the platform set it.
type FeeLimit struct {
	Currency    string     `json:"currency"`
	Limit       int64      `json:"limit"`
	Warn1       int        `json:"warn1_pct"`
	Warn2       int        `json:"warn2_pct"`
	OverdueDays int        `json:"overdue_days"`
	Small       int64      `json:"small"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	UpdatedBy   string     `json:"updated_by,omitempty"`
	// Books, Owing, Locked: the merchants that keep fees in the currency,
	// those that owe now and those stopped for it.
	Books  int `json:"books"`
	Owing  int `json:"owing"`
	Locked int `json:"locked"`
}

// FeeLimitBoard is the platform's 欠费上限 block: the limits set, and the
// currencies that have stores or fees and no limit yet (nobody is stopped
// for those), each with what the design suggests to begin with.
type FeeLimitBoard struct {
	Limits  []FeeLimit `json:"limits"`
	Missing []FeeLimit `json:"missing"`
}

// feeLimitStart are the limits the design suggests to begin with (§4.4):
// the limit and what is too little to stop for standing long. A site has
// them from the day its administrator is made (BeginFeeLimits); a currency
// that is left without a limit is listed with them on the platform's page.
var feeLimitStart = map[string][2]int64{"PHP": {200000, 10000}, "SGD": {5000, 300}, "MYR": {15000, 1000}}

// feeLimitSuggested is the limit the design suggests for a currency to
// begin with: the two reminders and the days are the same everywhere, the
// amounts are those of feeLimitStart (none for a currency it does not name).
func feeLimitSuggested(currency string) (FeeLimitInput, bool) {
	s, ok := feeLimitStart[currency]
	return FeeLimitInput{Limit: s[0], Warn1: 70, Warn2: 90, OverdueDays: 60, Small: s[1]}, ok
}

// FeeLimits lists the limits.
func (a *App) FeeLimits(ctx context.Context) (*FeeLimitBoard, error) {
	out := &FeeLimitBoard{Limits: []FeeLimit{}, Missing: []FeeLimit{}}
	err := rowsEach(ctx, a.DB, `SELECT c.currency, l.limit_amount, l.warn1_pct, l.warn2_pct, l.overdue_days, l.small_amount, l.updated_at,
			COALESCE((SELECT COALESCE(NULLIF(u.display_name, ''), u.username) FROM users u WHERE u.id = l.updated_by), ''),
			(SELECT count(*) FROM wallet_accounts w WHERE w.kind = 'fee_due' AND w.currency = c.currency)::int,
			(SELECT count(*) FROM wallet_accounts w WHERE w.kind = 'fee_due' AND w.currency = c.currency AND w.balance > 0)::int,
			(SELECT count(*) FROM fee_book_states s WHERE s.currency = c.currency AND s.locked_at IS NOT NULL)::int
		FROM (SELECT currency FROM fee_limits UNION SELECT currency FROM wallet_accounts WHERE kind = 'fee_due'
			UNION SELECT b.currency FROM branches b JOIN merchants m ON m.id = b.merchant_id
				WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL) c
			LEFT JOIN fee_limits l ON l.currency = c.currency
		ORDER BY c.currency`, nil, func(r pgx.Rows) error {
		var x FeeLimit
		var lim, small *int64
		var w1, w2, days *int
		if err := r.Scan(&x.Currency, &lim, &w1, &w2, &days, &small, &x.UpdatedAt, &x.UpdatedBy, &x.Books, &x.Owing, &x.Locked); err != nil {
			return err
		}
		if lim == nil {
			in, _ := feeLimitSuggested(x.Currency)
			x.Limit, x.Warn1, x.Warn2, x.OverdueDays, x.Small = in.Limit, in.Warn1, in.Warn2, in.OverdueDays, in.Small
			out.Missing = append(out.Missing, x)
			return nil
		}
		x.Limit, x.Warn1, x.Warn2, x.OverdueDays, x.Small = *lim, *w1, *w2, *days, *small
		out.Limits = append(out.Limits, x)
		return nil
	})
	return out, err
}

// FeeLimitInput is a currency's limit as the platform writes it.
type FeeLimitInput struct {
	Limit       int64 `json:"limit"`
	Warn1       int   `json:"warn1_pct"`
	Warn2       int   `json:"warn2_pct"`
	OverdueDays int   `json:"overdue_days"`
	Small       int64 `json:"small"`
}

// SaveFeeLimit sets a currency's limit (§4.4). Every book of the currency
// is looked at again at once: one under a higher limit works again, one
// over a lower limit is told and given three days.
func (a *App) SaveFeeLimit(ctx context.Context, actor AdminActor, currency string, in FeeLimitInput) (*FeeLimitBoard, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	switch {
	case !knownCurrency(currency):
		return nil, ErrValidation("no such currency")
	case in.Limit <= 0 || in.Limit > moneyMax:
		return nil, ErrValidation("the limit is an amount above 0")
	case in.Warn1 < 1 || in.Warn2 > 99 || in.Warn1 >= in.Warn2:
		return nil, ErrValidation("the two reminders are percents of the limit, the first below the second, both below 100")
	case in.OverdueDays < 0 || in.OverdueDays > 3650:
		return nil, ErrValidation("the days the oldest fee may stand are 0 (no such rule) to 3650")
	case in.Small < 0 || in.Small >= in.Limit:
		return nil, ErrValidation("what is too little to stop for is below the limit")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error { return saveFeeLimit(ctx, tx, actor, currency, in) })
	if err != nil {
		return nil, err
	}
	return a.FeeLimits(ctx)
}

// saveFeeLimit writes a currency's limit, which the caller has looked over,
// and looks at every book of the currency again.
func saveFeeLimit(ctx context.Context, tx pgx.Tx, actor AdminActor, currency string, in FeeLimitInput) error {
	var was *FeeLimitInput
	var w FeeLimitInput
	err := tx.QueryRow(ctx, `SELECT limit_amount, warn1_pct, warn2_pct, overdue_days, small_amount FROM fee_limits WHERE currency = $1
		FOR UPDATE`, currency).Scan(&w.Limit, &w.Warn1, &w.Warn2, &w.OverdueDays, &w.Small)
	if err == nil {
		was = &w
	} else if !isNoRows(err) {
		return err
	}
	if was != nil && *was == in {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO fee_limits (currency, limit_amount, warn1_pct, warn2_pct, overdue_days, small_amount, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (currency) DO UPDATE SET limit_amount = EXCLUDED.limit_amount, warn1_pct = EXCLUDED.warn1_pct,
			warn2_pct = EXCLUDED.warn2_pct, overdue_days = EXCLUDED.overdue_days, small_amount = EXCLUDED.small_amount,
			updated_by = EXCLUDED.updated_by, updated_at = now()`, currency, in.Limit, in.Warn1, in.Warn2, in.OverdueDays, in.Small,
		actor.ID); err != nil {
		return wrap("fee limit", err)
	}
	if err := adminAudit(ctx, tx, actor, "fee.limit", "fee_limit", 0, map[string]any{"currency": currency, "from": was, "to": in}); err != nil {
		return err
	}
	var merchants []int64
	if err := pgxCollectInt64(ctx, tx, &merchants, `SELECT merchant_id FROM wallet_accounts WHERE kind = 'fee_due' AND currency = $1
		ORDER BY merchant_id`, currency); err != nil {
		return err
	}
	for _, m := range merchants {
		if err := feeBookSync(ctx, tx, m, currency, feeSync{Late: true, Relimit: true, By: actor}); err != nil {
			return err
		}
	}
	return nil
}

// BeginFeeLimits gives a site on which no limit was ever set the limits the
// design suggests to begin with (§4.4, §13.5), in the name of the platform
// administrator username, and returns them. Where a limit is there already
// it does nothing and returns none: what the platform set stays as it is,
// and so does a currency it left without a limit. cmd/admin calls it when
// it makes the administrator, which is how a new site stops a merchant at
// the limit from its first day without anyone opening the page. A book
// that already owes its new limit is told and given three days, as when
// the platform sets a limit by hand (feeBookSync).
func (a *App) BeginFeeLimits(ctx context.Context, username string) ([]FeeLimit, error) {
	var out []FeeLimit
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = beginFeeLimits(ctx, tx, username)
		return err
	})
	return out, err
}

func beginFeeLimits(ctx context.Context, tx pgx.Tx, username string) ([]FeeLimit, error) {
	var actor AdminActor
	err := tx.QueryRow(ctx, `SELECT id FROM users WHERE username = $1 AND is_platform_admin`,
		strings.ToLower(strings.TrimSpace(username))).Scan(&actor.ID)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, wrap("fee limits", err)
	}
	var set bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fee_limits)`).Scan(&set); err != nil {
		return nil, wrap("fee limits", err)
	}
	if set {
		return nil, nil
	}
	var out []FeeLimit
	for _, currency := range slices.Sorted(maps.Keys(feeLimitStart)) {
		in, _ := feeLimitSuggested(currency)
		if err := saveFeeLimit(ctx, tx, actor, currency, in); err != nil {
			return nil, err
		}
		out = append(out, FeeLimit{Currency: currency, Limit: in.Limit, Warn1: in.Warn1, Warn2: in.Warn2, OverdueDays: in.OverdueDays,
			Small: in.Small})
	}
	return out, nil
}

// FeeOwnLimitInput is a limit of one merchant's own; Limit 0 takes it away.
type FeeOwnLimitInput struct {
	Currency string     `json:"currency"`
	Limit    int64      `json:"limit"`
	Until    *time.Time `json:"until"`
	Note     string     `json:"note"`
}

// SaveFeeOwnLimit gives a merchant a limit of its own in a currency, until
// a day or until it is taken away (Limit 0), with why.
func (a *App) SaveFeeOwnLimit(ctx context.Context, actor AdminActor, merchantID int64, in FeeOwnLimitInput) (*FeeSummary, error) {
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	note, err := feeReason(in.Note)
	if err != nil {
		return nil, err
	}
	in.Note = note
	if in.Limit < 0 || in.Limit > moneyMax {
		return nil, ErrValidation("the limit is an amount above 0")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now() FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).Scan(&now); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if ok, err := feeBookOf(ctx, tx, merchantID, in.Currency); err != nil {
			return err
		} else if !ok {
			return ErrValidation("the merchant keeps no fees in that currency")
		}
		if in.Limit > 0 && in.Until != nil && !in.Until.After(now) {
			return ErrValidation("the day it lasts until is to come")
		}
		if in.Limit == 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM fee_merchant_limits WHERE merchant_id = $1 AND currency = $2`, merchantID, in.Currency); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `INSERT INTO fee_merchant_limits (merchant_id, currency, limit_amount, until, note, set_by)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (merchant_id, currency) DO UPDATE SET limit_amount = EXCLUDED.limit_amount, until = EXCLUDED.until,
				note = EXCLUDED.note, set_by = EXCLUDED.set_by, set_at = now()`, merchantID, in.Currency, in.Limit, in.Until, in.Note,
			actor.ID); err != nil {
			return wrap("fee own limit", err)
		}
		if err := adminAudit(ctx, tx, actor, "fee.own_limit", "merchant", merchantID, in); err != nil {
			return err
		}
		return feeBookSync(ctx, tx, merchantID, in.Currency, feeSync{Late: true, Relimit: true, By: actor})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminFeeMerchant(ctx, merchantID)
}

// ---- let through (§4.11) ----

// FeePassInput: until when, and why.
type FeePassInput struct {
	Until time.Time `json:"until"`
	Note  string    `json:"note"`
}

// SetFeePass lets a stopped merchant work until a time, at most feePassMax
// from now, with why. It is stopped again by itself when the time comes and
// it has not paid off.
func (a *App) SetFeePass(ctx context.Context, actor AdminActor, merchantID int64, in FeePassInput) (*FeeSummary, error) {
	note, err := feeReason(in.Note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now() FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).Scan(&now); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !in.Until.After(now) {
			return ErrValidation("the time it is let through until is to come")
		}
		if in.Until.After(now.Add(feePassMax + time.Minute)) {
			return ErrD(http.StatusUnprocessableEntity, "FEE_PASS_LONG", "a merchant is let through for at most 7 days",
				map[string]any{"most_days": int(feePassMax / (24 * time.Hour))})
		}
		var cur string
		var due, lim int64
		err := tx.QueryRow(ctx, `SELECT s.currency, COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = s.merchant_id
				AND w.kind = 'fee_due' AND w.currency = s.currency), 0), s.lock_limit
			FROM fee_book_states s WHERE s.merchant_id = $1 AND s.locked_at IS NOT NULL ORDER BY s.locked_at, s.currency LIMIT 1`,
			merchantID).Scan(&cur, &due, &lim)
		if isNoRows(err) {
			return Err(http.StatusConflict, "FEE_NOT_LOCKED", "the merchant is not stopped for its fees")
		} else if err != nil {
			return err
		}
		was, err := feeLockedTx(ctx, tx, merchantID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE merchants SET fee_pass_until = $2, fee_pass_note = $3, fee_pass_by = $4, fee_pass_at = now()
			WHERE id = $1`, merchantID, in.Until, note, actor.ID); err != nil {
			return wrap("fee pass", err)
		}
		if err := adminAudit(ctx, tx, actor, "fee.pass", "merchant", merchantID, map[string]any{"until": in.Until, "note": note,
			"currency": cur, "due": due}); err != nil {
			return err
		}
		until := in.Until
		if err := feeTell(ctx, tx, feeEvent{MerchantID: merchantID, Currency: cur, Kind: "pass", Due: due, Limit: lim, Until: &until,
			Note: note, By: actor}); err != nil {
			return err
		}
		return feeLockChanged(ctx, tx, merchantID, was)
	})
	if err != nil {
		return nil, err
	}
	return a.AdminFeeMerchant(ctx, merchantID)
}

// EndFeePass ends a pass before its time: the merchant is stopped again.
func (a *App) EndFeePass(ctx context.Context, actor AdminActor, merchantID int64) (*FeeSummary, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return feePassEnd(ctx, tx, merchantID, "pass_off", actor)
	})
	if err != nil {
		return nil, err
	}
	return a.AdminFeeMerchant(ctx, merchantID)
}

// feePassEnd takes a merchant's pass away (ended by the platform, or its
// time came) and says so when the merchant is stopped again for it.
func feePassEnd(ctx context.Context, tx pgx.Tx, merchantID int64, kind string, actor AdminActor) error {
	var until *time.Time
	if err := tx.QueryRow(ctx, `SELECT fee_pass_until FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).Scan(&until); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if until == nil {
		return nil
	}
	// what the pages and whoever listens were last told: it works. Its time
	// may have come since (fee_locked() reads the clock), and nobody said so
	// yet, whether the watch or an administrator ends it (review d70f746 B44-9)
	const was = false
	if _, err := tx.Exec(ctx, `UPDATE merchants SET fee_pass_until = NULL, fee_pass_note = '', fee_pass_by = NULL, fee_pass_at = NULL
		WHERE id = $1`, merchantID); err != nil {
		return wrap("fee pass", err)
	}
	if actor.ID != 0 {
		if err := adminAudit(ctx, tx, actor, "fee.pass_off", "merchant", merchantID, map[string]any{"until": until}); err != nil {
			return err
		}
	}
	var cur string
	var due, lim int64
	err := tx.QueryRow(ctx, `SELECT s.currency, COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = s.merchant_id
			AND w.kind = 'fee_due' AND w.currency = s.currency), 0), s.lock_limit
		FROM fee_book_states s WHERE s.merchant_id = $1 AND s.locked_at IS NOT NULL ORDER BY s.locked_at, s.currency LIMIT 1`,
		merchantID).Scan(&cur, &due, &lim)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := feeTell(ctx, tx, feeEvent{MerchantID: merchantID, Currency: cur, Kind: kind, Due: due, Limit: lim, By: actor}); err != nil {
		return err
	}
	return feeLockChanged(ctx, tx, merchantID, was)
}

// ---- the watch (§8) ----

// FeeWatch is the worker's task for what time changes, not the books: a
// pass whose time came; a limit of a merchant's own that ran out, or the
// three days after a limit went down; the oldest unpaid fee standing too
// long, and its two reminders. It answers how many books changed.
func (a *App) FeeWatch(ctx context.Context) (int, error) {
	var merchants []int64
	if err := pgxCollectInt64(ctx, a.DB, &merchants, `SELECT id FROM merchants WHERE fee_pass_until IS NOT NULL AND fee_pass_until <= now()
		UNION
		SELECT w.merchant_id FROM wallet_accounts w
			LEFT JOIN fee_book_states s ON s.merchant_id = w.merchant_id AND s.currency = w.currency
		WHERE w.kind = 'fee_due' AND (w.balance > 0 OR s.locked_at IS NOT NULL OR s.warned > 0 OR s.late_warned > 0
			OR s.grace_until IS NOT NULL)
		ORDER BY 1`); err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, m := range merchants {
		// one merchant whose book cannot be looked at does not keep the
		// others from it (review d70f746 B44-10)
		k, err := a.FeeWatchMerchant(ctx, m, time.Time{})
		if n += k; err != nil {
			failed = append(failed, fmt.Errorf("merchant %d: %w", m, err))
			if ctx.Err() != nil {
				break
			}
		}
	}
	// the platform hears of who was stopped and of the payments that wait
	if _, err := a.FeeTellPlatform(ctx); err != nil {
		log.Printf("fee watch: telling the platform: %v", err)
	}
	return n, errors.Join(failed...)
}

// FeeWatchMerchant is FeeWatch for one merchant, as of a time (zero: now).
// Only the tests look from a time to come: nothing else waits sixty days.
func (a *App) FeeWatchMerchant(ctx context.Context, merchantID int64, at time.Time) (int, error) {
	opt := feeSync{Late: true}
	if !at.IsZero() {
		opt.At = &at
	}
	n := 0
	ended := false
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		var until *time.Time
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT fee_pass_until, now() FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).
			Scan(&until, &now); isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		if opt.At != nil {
			now = *opt.At
		}
		if until == nil || until.After(now) {
			return nil
		}
		ended = true
		return feePassEnd(ctx, tx, merchantID, "pass_end", AdminActor{})
	}); err != nil {
		return 0, err
	}
	if ended {
		n++
	}
	var books []string
	if err := rowsEach(ctx, a.DB, `SELECT currency FROM wallet_accounts WHERE merchant_id = $1 AND kind = 'fee_due' ORDER BY currency`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var cur string
			if err := r.Scan(&cur); err != nil {
				return err
			}
			books = append(books, cur)
			return nil
		}); err != nil {
		return n, err
	}
	for _, cur := range books {
		var before, after int64
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM fee_events WHERE merchant_id = $1`, merchantID).Scan(&before); err != nil {
				return err
			}
			if err := feeBookSync(ctx, tx, merchantID, cur, opt); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM fee_events WHERE merchant_id = $1`, merchantID).Scan(&after)
		}); err != nil {
			return n, err
		}
		if after != before {
			n++
		}
	}
	return n, nil
}

// ---- W69, FW12–FW14: the states follow the books ----

// checkFeeLocks checks every book's state against what it owes now: a book
// stopped owes something (paid off, it works again, FW14); a book that owes
// its limit or more is stopped, unless the limit just went down (FW12); and
// no order was placed at a merchant while it was stopped (FW13). What only
// time brings about (the oldest fee standing too long, a limit of a
// merchant's own running out) is the watch's, so a book is given a
// day before it is called late here.
func checkFeeLocks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	err := rowsEach(ctx, q, `SELECT w.merchant_id, w.currency, w.balance, s.locked_at IS NOT NULL, COALESCE(s.lock_why, ''),
			fee_limit_of(w.merchant_id, w.currency), COALESCE(s.grace_until > now(), false),
			COALESCE((SELECT x.until > now() - interval '2 hours' FROM fee_merchant_limits x WHERE x.merchant_id = w.merchant_id
				AND x.currency = w.currency AND x.until <= now()), false),
			COALESCE(l.overdue_days, 0), COALESCE(l.small_amount, 0),
			CASE WHEN w.balance > 0 AND l.overdue_days > 0 THEN fee_oldest_unpaid(w.id) END, now()
		FROM wallet_accounts w LEFT JOIN fee_book_states s ON s.merchant_id = w.merchant_id AND s.currency = w.currency
			LEFT JOIN fee_limits l ON l.currency = w.currency
		WHERE w.kind = 'fee_due' AND (s.locked_at IS NOT NULL OR w.balance > 0) ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, due, small int64
		var cur, why string
		var locked, grace, ranOut bool
		var lim *int64
		var days int
		var oldest *time.Time
		var now time.Time
		if err := r.Scan(&m, &cur, &due, &locked, &why, &lim, &grace, &ranOut, &days, &small, &oldest, &now); err != nil {
			return err
		}
		switch {
		case locked && due <= 0:
			fail("W69 merchant %d (%s) is stopped for its fees (%s) and owes %d: paid off, it works again", m, cur, why, due)
		case !locked && lim != nil && due >= *lim && !grace && !ranOut:
			fail("W69 merchant %d (%s) owes %d, its limit is %d, and it is not stopped", m, cur, due, *lim)
		case !locked && lim != nil && days > 0 && due > small && oldest != nil && now.Sub(*oldest) >= time.Duration(days+1)*24*time.Hour:
			fail("W69 merchant %d (%s) has owed since %s, more than %d days, and is not stopped", m, cur, oldest.Format(time.RFC3339), days)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// FW13 no order begun while the merchant was stopped: after its book
	// was, and not in a time the platform let it through. An order placed
	// in the moment the book was stopped (its transaction began before the
	// other's was in) is not one: a minute is left for that.
	err = rowsEach(ctx, q, `SELECT o.id, b.merchant_id, o.created_at, s.locked_at
		FROM fee_book_states s JOIN branches b ON b.merchant_id = s.merchant_id
			JOIN orders o ON o.branch_id = b.id AND o.created_at > s.locked_at + interval '1 minute'
				AND o.created_at > now() - interval '2 days'
		WHERE s.locked_at IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM fee_events e WHERE e.merchant_id = s.merchant_id AND e.kind = 'pass' AND e.at <= o.created_at
				AND COALESCE(LEAST(e.until, (SELECT min(x.at) FROM fee_events x WHERE x.merchant_id = e.merchant_id
					AND x.kind IN ('pass_off', 'pass_end') AND x.id > e.id)), e.until) > o.created_at)
		ORDER BY o.id LIMIT 20`, nil, func(r pgx.Rows) error {
		var id, m int64
		var at, since time.Time
		if err := r.Scan(&id, &m, &at, &since); err != nil {
			return err
		}
		fail("FW13 order %d was placed at %s at merchant %d, stopped for its fees since %s", id, at.Format(time.RFC3339), m,
			since.Format(time.RFC3339))
		return nil
	})
	return bad, err
}
