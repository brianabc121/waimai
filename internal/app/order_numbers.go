package app

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Order types (docs/ORDER_TYPES_DESIGN.md §3). The number an order shows
// everywhere (public_no) is built per type by nextOrderNo.
const (
	TypeDineIn   = "dine_in"  // DineIn-1, every business day
	TypeStaff    = "staff"    // store code + member number: YPX000123, YPX000123-2
	TypePlatform = "platform" // the platform's name and its own number: Grab GF-123
	TypeMall     = "mall"     // Hippo-1, every calendar day
	TypeWeb      = "web"      // Online-1, every business day
)

// OrderTypes lists the types in the order the pages show them.
var OrderTypes = []string{TypeDineIn, TypeStaff, TypePlatform, TypeMall, TypeWeb}

var typePrefix = map[string]string{TypeDineIn: "DineIn-", TypeMall: "Hippo-", TypeWeb: "Online-"}

// orderNo is what a new order is numbered and stamped with.
type orderNo struct {
	Type    string
	Public  string
	BizDate string // YYYY-MM-DD
}

// resetOffset is how long after midnight a reset time (04:00) is.
func resetOffset(hhmm string) time.Duration {
	h, m := 4, 0
	if hhmmRe.MatchString(hhmm) {
		fmt.Sscanf(hhmm, "%d:%d", &h, &m)
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute
}

// businessDay is the business day at t: before the store's reset time it is
// still the day before. Its date is the day; the clock is not meant to be
// read. A reset time set for later (DayResetNext) applies from DayResetFrom
// at its own time, the day before running until then (docs/ORDER_SEQ_DESIGN.md
// §4.3); SQL's branch_biz_day says the same.
func (b *Branch) businessDay(t time.Time) time.Time {
	local := t.In(b.location())
	if b.DayResetNext == "" || b.DayResetFrom == "" {
		return local.Add(-resetOffset(b.DayResetTime))
	}
	from, err := time.ParseInLocation("2006-01-02", b.DayResetFrom, local.Location())
	if err != nil {
		return local.Add(-resetOffset(b.DayResetTime))
	}
	if !local.Before(from.Add(resetOffset(b.DayResetNext))) {
		return local.Add(-resetOffset(b.DayResetNext))
	}
	day := local.Add(-resetOffset(b.DayResetTime))
	if last := from.AddDate(0, 0, -1); dateOf(day) > dateOf(last) {
		return last
	}
	return day
}

func dateOf(t time.Time) string { return t.Format("2006-01-02") }

// settleDayReset makes a reset time set for later the store's own once its
// day has begun.
func (b *Branch) settleDayReset(now time.Time) {
	if b.DayResetNext == "" {
		return
	}
	from, err := time.ParseInLocation("2006-01-02", b.DayResetFrom, b.location())
	if err == nil && now.Before(from.Add(resetOffset(b.DayResetNext))) {
		return
	}
	b.DayResetTime, b.DayResetNext, b.DayResetFrom = b.DayResetNext, "", ""
}

// counter takes the next number of a store's running number for kind in period.
func counter(ctx context.Context, tx pgx.Tx, branchID int64, kind, period string) (int, error) {
	var seq int
	err := tx.QueryRow(ctx, `INSERT INTO order_counters (branch_id, kind, period, seq) VALUES ($1, $2, $3::date, 1)
		ON CONFLICT (branch_id, kind, period) DO UPDATE SET seq = order_counters.seq + 1 RETURNING seq`,
		branchID, kind, period).Scan(&seq)
	return seq, err
}

// nextOrderNo numbers a new dine-in, mall or online order. A brand other
// than the main one has its own running numbers (docs/MULTI_BRAND_DESIGN.md §6).
func nextOrderNo(ctx context.Context, tx pgx.Tx, b *Branch, brand *Brand, typ string) (orderNo, error) {
	now := time.Now()
	biz := b.businessDay(now).Format("2006-01-02")
	period := biz
	if typ == TypeMall {
		period = now.In(b.location()).Format("2006-01-02") // midnight, as brian asked
	}
	prefix, ok := typePrefix[typ]
	if !ok {
		return orderNo{}, fmt.Errorf("nextOrderNo: no running number for %q", typ)
	}
	kind := typ
	if brand != nil && !brand.IsMain {
		kind = fmt.Sprintf("%s:%d", typ, brand.ID)
	}
	seq, err := counter(ctx, tx, b.ID, kind, period)
	if err != nil {
		return orderNo{}, err
	}
	return orderNo{Type: typ, Public: prefix + fmt.Sprint(seq), BizDate: biz}, nil
}

// staffOrderNo numbers an order staff place for a member: the brand's code
// and the member number, and -2, -3 for the member's next orders that
// business day (docs/MULTI_BRAND_DESIGN.md §6). The main brand's code is the
// store code.
//
// An outlet of a head office brand numbers with the brand's code, and the
// member's orders count over every outlet: the second that business day
// (the ordering store's) is -2 whichever outlet took the first (LS5,
// docs/CHAIN_DESIGN.md §9.1). The count is kept under the store of the
// brand's first outlet, where its members are.
func staffOrderNo(ctx context.Context, tx pgx.Tx, b *Branch, brand *Brand, memberNo int) (orderNo, error) {
	code, kind, at := brand.Code, "staff:", b.ID
	switch {
	case brand.isOutlet():
		kind = fmt.Sprintf("staff:c%d:", *brand.ChainBrandID)
		if err := tx.QueryRow(ctx, `SELECT mb.branch_id FROM chain_brands c JOIN brands mb ON mb.id = c.member_brand_id
			WHERE c.id=$1`, *brand.ChainBrandID).Scan(&at); err != nil {
			return orderNo{}, err
		}
	case brand.IsMain:
		var err error
		if code, err = ensureStoreCode(ctx, tx, b); err != nil {
			return orderNo{}, err
		}
	default:
		kind = fmt.Sprintf("staff:%d:", brand.ID)
	}
	biz := b.businessDay(time.Now()).Format("2006-01-02")
	no := fmt.Sprintf("%06d", memberNo)
	n, err := counter(ctx, tx, at, kind+no, biz)
	if err != nil {
		return orderNo{}, err
	}
	public := code + no
	if n > 1 {
		public += fmt.Sprintf("-%d", n)
	}
	return orderNo{Type: TypeStaff, Public: public, BizDate: biz}, nil
}

// seqDay is the business day an order starts being made on: its release
// time's (a pre-order is made on its day), or now's (docs/ORDER_SEQ_DESIGN.md §3.3).
func (b *Branch) seqDay(start *time.Time, now time.Time) string {
	t := now
	if start != nil && start.After(now) {
		t = *start
	}
	return dateOf(b.businessDay(t))
}

// takeDaySeq gives a goods order the store's next number of the day it
// starts being made on (docs/ORDER_SEQ_DESIGN.md §3, §6): every brand and
// type of the store counts on one number. An order with a number keeps it;
// service and parcel orders take none. The callers call it when the store
// takes the order on: accepting it (staff and platform orders are accepted
// as they are made) and a table's first round to the kitchen.
func takeDaySeq(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var kind string
	var seq *int
	var start *time.Time
	var b Branch
	err := tx.QueryRow(ctx, `SELECT o.kind, o.day_seq, COALESCE(o.release_at, o.scheduled_for), b.id, b.timezone,
			b.day_reset_time, COALESCE(b.day_reset_next, ''), COALESCE(to_char(b.day_reset_from, 'YYYY-MM-DD'), '')
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).
		Scan(&kind, &seq, &start, &b.ID, &b.Timezone, &b.DayResetTime, &b.DayResetNext, &b.DayResetFrom)
	if err != nil {
		return err
	}
	if kind != KindGoods || seq != nil {
		return nil
	}
	day := b.seqDay(start, time.Now())
	n, err := counter(ctx, tx, b.ID, "day", day)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET day_seq=$2, seq_day=$3::date WHERE id=$1`, orderID, n, day)
	return err
}

// moveDaySeq numbers an order again when its time moved it to another
// business day; its old number stays unused (§3.3). Another time on the
// same day keeps the number.
func moveDaySeq(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64) error {
	var seqDay *string
	var start *time.Time
	if err := tx.QueryRow(ctx, `SELECT to_char(seq_day, 'YYYY-MM-DD'), COALESCE(release_at, scheduled_for) FROM orders
		WHERE id=$1`, orderID).Scan(&seqDay, &start); err != nil {
		return err
	}
	if seqDay == nil || *seqDay == b.seqDay(start, time.Now()) {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET day_seq=NULL, seq_day=NULL WHERE id=$1`, orderID); err != nil {
		return err
	}
	return takeDaySeq(ctx, tx, orderID)
}

// stampOrder writes the type, the business day and, for dine-in, who opened
// it; and with the type, where the platform's fee takes the order to have
// been placed and the rate that counts for it (FW1, FW2). Every new order
// goes through here.
func stampOrder(ctx context.Context, tx pgx.Tx, orderID int64, no orderNo, dineSource string) error {
	if _, err := tx.Exec(ctx, `UPDATE orders SET order_type=$2, biz_date=$3::date, dine_source=$4 WHERE id=$1`,
		orderID, no.Type, no.BizDate, dineSource); err != nil {
		return err
	}
	return snapOrderFee(ctx, tx, orderID, "")
}

var storeCodeRe = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)

// ensureStoreCode gives the store a code from its slug the first time one is needed.
func ensureStoreCode(ctx context.Context, tx pgx.Tx, b *Branch) (string, error) {
	if b.StoreCode != "" {
		return b.StoreCode, nil
	}
	var code string
	err := tx.QueryRow(ctx, `SELECT store_code FROM branches WHERE id=$1 FOR UPDATE`, b.ID).Scan(&code)
	if err != nil || code != "" {
		b.StoreCode = code
		return code, err
	}
	base := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return -1
	}, b.Slug)
	if len(base) > 3 {
		base = base[:3]
	}
	if len(base) < 2 {
		base = "S" + base
	}
	// the link's first letters, else those and the id. Another store or brand
	// can hold both (a store that signed up by itself has "S" and its store
	// number, which can spell the same as "S10" and the id 674), so a letter
	// and the id follow, down the alphabet: the order is not refused for it
	cands := []string{base, fmt.Sprintf("%s%d", base, b.ID)}
	for c := 'A'; c <= 'Z'; c++ {
		cands = append(cands, fmt.Sprintf("%c%d", c, b.ID))
	}
	for _, c := range cands {
		tag, err := tx.Exec(ctx, `UPDATE branches SET store_code=$2 WHERE id=$1 AND NOT EXISTS
			(SELECT 1 FROM branches o WHERE o.store_code=$2 AND o.id<>$1)
			AND NOT EXISTS (SELECT 1 FROM brands br WHERE br.code=$2 AND br.branch_id<>$1)
			AND NOT EXISTS (SELECT 1 FROM chain_brands cb WHERE cb.code=$2)`, b.ID, c)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() == 1 {
			b.StoreCode = c
			return c, nil
		}
	}
	return "", fmt.Errorf("no free store code for branch %d", b.ID)
}

// OrderNumbering is the store's setting for order numbers.
type OrderNumbering struct {
	StoreCode    string `json:"store_code"`
	DayResetTime string `json:"day_reset_time"`
}

// nextResetDay is the first day a new reset time hhmm can begin: the day
// after today's business day, or the day after that when its hhmm has
// already gone by. Saved after midnight and before the old time, a reset
// moved earlier (04:00 to 01:00 at 02:00) would otherwise end today's
// business day on the spot (review 4985cb9 D2-1).
func (b *Branch) nextResetDay(now time.Time, hhmm string) time.Time {
	day := b.businessDay(now).AddDate(0, 0, 1)
	from, err := time.ParseInLocation("2006-01-02", dateOf(day), b.location())
	if err == nil && !now.Before(from.Add(resetOffset(hhmm))) {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

// SaveOrderNumbering sets the store code and the daily reset time. A new
// reset time takes effect from the next business day, so that today's
// numbers run on (docs/ORDER_SEQ_DESIGN.md §4.3); asking for today's time
// again drops one set for later.
func (a *App) SaveOrderNumbering(ctx context.Context, branchID int64, in OrderNumbering) (*Branch, error) {
	in.StoreCode = strings.ToUpper(strings.TrimSpace(in.StoreCode))
	if !storeCodeRe.MatchString(in.StoreCode) {
		return nil, ErrValidation("the store code must be 2 to 8 letters or digits")
	}
	if !hhmmRe.MatchString(in.DayResetTime) || in.DayResetTime > "08:00" {
		return nil, ErrValidation("the reset time must be between 00:00 and 08:00")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1 FOR UPDATE`, branchID))
		if err != nil {
			return err
		}
		var next, from *string
		if in.DayResetTime != b.DayResetTime {
			n, f := in.DayResetTime, dateOf(b.nextResetDay(time.Now(), in.DayResetTime))
			next, from = &n, &f
		}
		_, err = tx.Exec(ctx, `UPDATE branches SET store_code=$2, day_reset_time=$3, day_reset_next=$4,
			day_reset_from=$5::date WHERE id=$1`, branchID, in.StoreCode, b.DayResetTime, next, from)
		return err
	})
	if isUnique(err, "branches_store_code") || isUnique(err, "brands_code") {
		return nil, Err(http.StatusConflict, "STORE_CODE_TAKEN", "another store already uses this code")
	}
	if err != nil {
		return nil, err
	}
	return a.BranchByID(ctx, branchID)
}
