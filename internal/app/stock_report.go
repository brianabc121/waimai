package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/brianabc121/waimai/internal/stock"
)

// Inventory reports (docs/INVENTORY_DESIGN.md §14.2, 效果图 08): 进销存汇总,
// 理论 vs 实际, 商品成本和毛利, 进货和进价. They only read: the moves, the
// counts, the receipts and the orders' lines as the pricing engine shared
// their money out. Nothing here changes an order, a book or a balance.
// Quantities are thousandths of the base unit, amounts cents; amounts are
// nil for whoever may not see costs (inventory.cost).

// QtyAmt is a quantity and what it is worth.
type QtyAmt struct {
	Qty    int64  `json:"qty"`
	Amount *int64 `json:"amount"`
}

type qa struct{ q, a int64 }

func (x qa) plus(y qa) qa  { return qa{x.q + y.q, x.a + y.a} }
func (x qa) minus(y qa) qa { return qa{x.q - y.q, x.a - y.a} }
func (x qa) show(costs bool) QtyAmt {
	out := QtyAmt{Qty: x.q}
	if costs {
		a := x.a
		out.Amount = &a
	}
	return out
}

func showAmt(costs bool, v int64) *int64 {
	if !costs {
		return nil
	}
	return &v
}

// bpOf is part ÷ whole in hundredths of a percent, rounded; nil when the
// whole is 0.
func bpOf(part, whole int64) *int {
	if whole == 0 {
		return nil
	}
	v := int(stock.MulDiv(part, 10000, whole))
	return &v
}

// moveKey names a move for the reports: an Excel opening (QC-) and its
// undoing are "opening", else the move's kind.
const moveKey = `CASE WHEN d.kind = 'opening' AND m.kind IN ('receive', 'adjust') THEN 'opening' ELSE m.kind END`

// stockPeriod is the store's days from..to: from 00:00 of the first to 00:00
// after the last, in the store's time.
func stockPeriod(b *Branch, from, to string) (time.Time, time.Time, error) {
	if err := billDays(from, to); err != nil {
		return time.Time{}, time.Time{}, err
	}
	loc := b.location()
	f, _ := time.ParseInLocation("2006-01-02", from, loc)
	t, _ := time.ParseInLocation("2006-01-02", to, loc)
	return f, t.AddDate(0, 0, 1), nil
}

// StockReportDays is the period of a report: from..to when given, else the
// preset's days in the store's time (this_week from Monday, last_week,
// this_month, last_month, last_7, last_30; this_week by default), so that
// a browser in another time zone asks for the store's days.
func (a *App) StockReportDays(ctx context.Context, branchID int64, from, to, preset string, now time.Time) (string, string, error) {
	if from != "" || to != "" {
		return from, to, nil
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return "", "", err
	}
	l := now.In(b.location())
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, l.Location())
	month := time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, l.Location())
	monday := weekStart(now, b.location())
	f, t := monday, today
	switch preset {
	case "", "this_week":
	case "last_week":
		f, t = monday.AddDate(0, 0, -7), monday.AddDate(0, 0, -1)
	case "this_month":
		f = month
	case "last_month":
		f, t = month.AddDate(0, -1, 0), month.AddDate(0, 0, -1)
	case "last_7":
		f = today.AddDate(0, 0, -6)
	case "last_30":
		f = today.AddDate(0, 0, -29)
	default:
		return "", "", ErrValidation("unknown period")
	}
	return f.Format("2006-01-02"), t.Format("2006-01-02"), nil
}

// ---- 进销存汇总 (KC13) ----

// FlowCols are the columns of 进销存汇总, in order. Every kind of move falls
// in exactly one (flowColOf), so 期初 + the columns = 期末 for the quantity
// and the amount alike (KC13); 成本补差 moves only an amount.
var FlowCols = []string{"import", "in", "make_in", "transfer", "sale", "make_out", "waste", "count", "back", "adjust", "cost"}

var flowColOf = map[string]string{
	"opening": "import",                   // 期初导入 (QC-) and its undoing
	"receive": "in", "receive_back": "in", // 入库 and 更正 (KC12)
	"sale": "sale", "sale_back": "sale", // 销售净出库 (KC6)
	"make_in": "make_in", "make_out": "make_out", // 加工入、加工用掉 (KC11) and their undoing
	"transfer_out": "transfer", "transfer_in": "transfer", // 调出、调入 and calling back (KC10)
	"waste": "waste", "waste_back": "waste", "void_waste": "waste", "fail_waste": "waste", // 报损, 退货损耗 (KC14), 送失败损耗 (SB5)
	"count_gain": "count", "count_loss": "count", // 盘盈盘亏 (KC9)
	"supplier_return": "back",                       // 退回供应商 (KC12)
	"adjust":          "adjust", "refill": "adjust", // 改数量、每天补满
	"cost_adjust": "cost", // 成本补差 (KC3)
}

// flowCol is the column of a kind of move; a kind with none is an error, so
// that a new kind cannot quietly drop out of the table (KC13).
func flowCol(kind string) (string, error) {
	c, ok := flowColOf[kind]
	if !ok {
		return "", fmt.Errorf("KC13: stock move kind %q has no column in 进销存", kind)
	}
	return c, nil
}

// StockMoveRole is where a kind of move goes in 进销存 (its column) and in
// 理论 vs 实际 (in, theory, waste or other); ok is false for a kind neither
// knows. The test reads every kind the database allows (KC13).
func StockMoveRole(kind string) (col, role string, ok bool) {
	col, ok1 := flowColOf[kind]
	role, ok2 := gapRoleOf[kind]
	return col, role, ok1 && ok2
}

// StockFlowRow is one stock item of 进销存汇总.
type StockFlowRow struct {
	StockItemID int64             `json:"stock_item_id"`
	Name        string            `json:"name"`
	Unit        string            `json:"unit"`
	CategoryID  *int64            `json:"category_id"`
	Open        QtyAmt            `json:"open"`
	Cols        map[string]QtyAmt `json:"cols"`
	Close       QtyAmt            `json:"close"`
}

// StockFlow is 进销存汇总 of the store's days From..To.
type StockFlow struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	Cols    []string       `json:"cols"`
	Rows    []StockFlowRow `json:"rows"`
	CanCost bool           `json:"can_cost"`
	// the amounts of every row added up
	Open      *int64            `json:"open"`
	ColTotals map[string]*int64 `json:"col_totals"`
	Close     *int64            `json:"close"`
}

type flowAcc struct {
	open, close qa
	cols        map[string]qa
}

// flowOf adds up the store's moves before start (期初) and from start to
// end by column. A stock item with nothing in either is left out.
func flowOf(ctx context.Context, q Querier, branchID int64, start, end time.Time) (map[int64]*flowAcc, error) {
	acc := map[int64]*flowAcc{}
	err := rowsEach(ctx, q, `SELECT m.stock_item_id, `+moveKey+`, m.created_at < $2, sum(m.qty), sum(m.amount)
		FROM stock_moves m LEFT JOIN stock_docs d ON d.id = m.doc_id
		WHERE m.branch_id = $1 AND m.created_at < $3 GROUP BY 1, 2, 3`, []any{branchID, start, end}, func(r pgx.Rows) error {
		var id int64
		var kind string
		var before bool
		var v qa
		if err := r.Scan(&id, &kind, &before, &v.q, &v.a); err != nil {
			return err
		}
		col, err := flowCol(kind)
		if err != nil {
			return err
		}
		x := acc[id]
		if x == nil {
			x = &flowAcc{cols: map[string]qa{}}
			acc[id] = x
		}
		x.close = x.close.plus(v)
		if before {
			x.open = x.open.plus(v)
		} else {
			x.cols[col] = x.cols[col].plus(v)
		}
		return nil
	})
	return acc, err
}

// StockFlowReport is 进销存汇总 for the store's days from..to.
func (a *App) StockFlowReport(ctx context.Context, u *User, branchID int64, from, to string) (*StockFlow, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	start, end, err := stockPeriod(b, from, to)
	if err != nil {
		return nil, err
	}
	costs := canCost(u, branchID)
	acc, err := flowOf(ctx, a.DB, branchID, start, end)
	if err != nil {
		return nil, err
	}
	out := &StockFlow{From: from, To: to, Cols: FlowCols, Rows: []StockFlowRow{}, CanCost: costs, ColTotals: map[string]*int64{}}
	names, err := stockNames(ctx, a.DB, keysOf(acc))
	if err != nil {
		return nil, err
	}
	var open, close qa
	cols := map[string]qa{}
	for id, x := range acc {
		// KC13: 期初 + every column = 期末, by construction; checked all the same
		sum := x.open
		row := StockFlowRow{StockItemID: id, Open: x.open.show(costs), Cols: map[string]QtyAmt{}, Close: x.close.show(costs)}
		for _, c := range FlowCols {
			sum = sum.plus(x.cols[c])
			row.Cols[c] = x.cols[c].show(costs)
			cols[c] = cols[c].plus(x.cols[c])
		}
		if sum != x.close {
			return nil, fmt.Errorf("KC13: stock item %d: %v + the columns is not %v", id, x.open, x.close)
		}
		if x.open == (qa{}) && x.close == (qa{}) && len(x.cols) == 0 {
			continue
		}
		n := names[id]
		row.Name, row.Unit, row.CategoryID = n.name, n.unit, n.category
		open, close = open.plus(x.open), close.plus(x.close)
		out.Rows = append(out.Rows, row)
	}
	slices.SortFunc(out.Rows, func(x, y StockFlowRow) int {
		if c := strings.Compare(x.Name, y.Name); c != 0 {
			return c
		}
		return cmp.Compare(x.StockItemID, y.StockItemID)
	})
	out.Open, out.Close = showAmt(costs, open.a), showAmt(costs, close.a)
	for _, c := range FlowCols {
		out.ColTotals[c] = showAmt(costs, cols[c].a)
	}
	return out, nil
}

func keysOf[V any](m map[int64]V) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

type stockName struct {
	name, unit string
	category   *int64
}

func stockNames(ctx context.Context, q Querier, ids []int64) (map[int64]stockName, error) {
	out := map[int64]stockName{}
	err := rowsEach(ctx, q, `SELECT id, name, unit, category_id FROM stock_items WHERE id = ANY($1)`, []any{ids},
		func(r pgx.Rows) error {
			var id int64
			var n stockName
			if err := r.Scan(&id, &n.name, &n.unit, &n.category); err != nil {
				return err
			}
			out[id] = n
			return nil
		})
	return out, err
}

// ---- 理论 vs 实际 (效果图 08) ----

// gapRole is what a move is in 理论 vs 实际: in (not used: goods in, back to
// the supplier, refilled, the opening), theory (sold, by the recipes, and
// the cost true-ups of what was sold below 0), waste (registered), other
// (the rest is the unexplained: counts in between, set by hand).
var gapRoleOf = map[string]string{
	"opening": "in", "receive": "in", "receive_back": "in", "supplier_return": "in", "refill": "in",
	// a batch made moves goods from the parts to the semi-finished item: not
	// used (KC11), or every batch would count twice, in its parts and in what
	// was sold of it
	"make_in": "in", "make_out": "in",
	// goods between the stores of the merchant are not used either (KC10);
	// what was lost on the way is the transfer's, not a move
	"transfer_out": "in", "transfer_in": "in",
	"sale": "theory", "sale_back": "theory", "cost_adjust": "theory",
	"waste": "waste", "waste_back": "waste", "void_waste": "waste", "fail_waste": "waste",
	"count_gain": "other", "count_loss": "other", "adjust": "other",
}

// StockCountPick is a count taken, to start or end 理论 vs 实际 with.
type StockCountPick struct {
	ID      int64     `json:"id"`
	No      string    `json:"no"`
	Name    string    `json:"name"`
	SheetID *int64    `json:"sheet_id"`
	Full    bool      `json:"full"`
	At      time.Time `json:"at"`
	Lines   int       `json:"lines"`
}

// StockGapRow is one stock item counted at both ends. Actual = Open + In −
// Close; Unknown = Actual − Theory − Waste; Pct is Unknown over Theory +
// Waste (what it should have used), in hundredths of a percent.
type StockGapRow struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	CategoryID  *int64 `json:"category_id"`
	Open        QtyAmt `json:"open"`
	In          QtyAmt `json:"in"`
	Close       QtyAmt `json:"close"`
	Theory      QtyAmt `json:"theory"`
	Actual      QtyAmt `json:"actual"`
	Waste       QtyAmt `json:"waste"`
	Unknown     QtyAmt `json:"unknown"`
	PctBP       *int   `json:"pct_bp"`
	// Flag: more than 5% of what it should have used is unexplained
	Flag bool `json:"flag"`
	// each by its own last two counts (G5): between which and when
	FromNo string     `json:"from_no,omitempty"`
	ToNo   string     `json:"to_no,omitempty"`
	FromAt *time.Time `json:"from_at,omitempty"`
	ToAt   *time.Time `json:"to_at,omitempty"`
}

// StockGapWindow is one span between two counts of a sheet, for the cost
// rates week after week.
type StockGapWindow struct {
	FromNo   string    `json:"from_no"`
	ToNo     string    `json:"to_no"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Sales    *int64    `json:"sales"`
	TheoryBP *int      `json:"theory_bp"`
	ActualBP *int      `json:"actual_bp"`
}

// StockGapHint is where to look first for the item with the most unexplained.
type StockGapHint struct {
	StockItemID int64    `json:"stock_item_id"`
	Name        string   `json:"name"`
	Receipts    int      `json:"receipts"`
	Products    int      `json:"products"`
	Sheets      []string `json:"sheets"`
}

// StockGap is 理论 vs 实际 between two counts taken.
type StockGap struct {
	Counts  []StockCountPick `json:"counts"`
	From    *StockCountPick  `json:"from"`
	To      *StockCountPick  `json:"to"`
	Start   *time.Time       `json:"start"`
	End     *time.Time       `json:"end"`
	Rows    []StockGapRow    `json:"rows"`
	CanCost bool             `json:"can_cost"`
	// what was sold in the span (不含税: the lines as the pricing engine
	// shared the order out, less their tax when prices include it, less
	// their share of the round-off), and the totals of the rows
	Sales    *int64           `json:"sales"`
	Theory   *int64           `json:"theory"`
	Actual   *int64           `json:"actual"`
	Waste    *int64           `json:"waste"`
	Unknown  *int64           `json:"unknown"`
	TheoryBP *int             `json:"theory_bp"`
	ActualBP *int             `json:"actual_bp"`
	Windows  []StockGapWindow `json:"windows"`
	Top      *StockGapHint    `json:"top"`
	// ByItem: each stock item between its own last two counts taken
	// (counted in turn, Q5), not between two counts
	ByItem bool `json:"by_item"`
}

type gapItem struct {
	open, in, close, theory, actual, waste, unknown qa
}

type gapCalc struct {
	start, end time.Time
	items      map[int64]*gapItem
}

// gapPair is a stock item between two lines of counts taken: the counts
// and the moments the lines were written down.
type gapPair struct {
	item, docA, docB int64
	ta, tb           time.Time
	noA, noB         string
}

// gapOf works 理论 vs 实际 out for the items counted in both counts, each
// from the moment it was written down in the first to the moment it was
// written down in the second (KC9: the count's difference is as of then).
// The counts' own moves (盘盈 / 盘亏 and their 成本补差) are the books put
// right at those moments, whenever they were taken. A line another count
// was taken over (overtaken_by, 27.17) put nothing right: left out.
//
//	期初 = the moves up to the first moment + the first count's
//	期末 = the moves up to the second moment + both counts'
//	实际用量 = 期初 + in − 期末
func gapOf(ctx context.Context, q Querier, branchID, from, to int64) (*gapCalc, error) {
	var pairs []gapPair
	if err := rowsEach(ctx, q, `SELECT la.stock_item_id, la.counted_at, lb.counted_at
		FROM stock_count_lines la JOIN stock_count_lines lb ON lb.stock_item_id = la.stock_item_id AND lb.doc_id = $2
		WHERE la.doc_id = $1 AND la.qty IS NOT NULL AND lb.qty IS NOT NULL AND la.counted_at < lb.counted_at
			AND la.overtaken_by IS NULL AND lb.overtaken_by IS NULL`,
		[]any{from, to}, func(r pgx.Rows) error {
			p := gapPair{docA: from, docB: to}
			err := r.Scan(&p.item, &p.ta, &p.tb)
			pairs = append(pairs, p)
			return err
		}); err != nil {
		return nil, err
	}
	return gapOfPairs(ctx, q, branchID, pairs)
}

// gapOfPairs works 理论 vs 实际 out for stock items each between two lines
// of counts taken (gapOf: of the same two counts; by item: each its own
// last two, G5).
func gapOfPairs(ctx context.Context, q Querier, branchID int64, pairs []gapPair) (*gapCalc, error) {
	g := &gapCalc{items: map[int64]*gapItem{}}
	if len(pairs) == 0 {
		return g, nil
	}
	n := len(pairs)
	ids, docA, docB := make([]int64, n), make([]int64, n), make([]int64, n)
	ta, tb := make([]time.Time, n), make([]time.Time, n)
	for i, p := range pairs {
		ids[i], docA[i], docB[i], ta[i], tb[i] = p.item, p.docA, p.docB, p.ta, p.tb
		if p.ta.After(g.start) {
			g.start = p.ta
		}
		if p.tb.After(g.end) {
			g.end = p.tb
		}
	}
	type part struct {
		early, dA, dB qa
		window        map[string]qa
	}
	parts := map[int64]*part{}
	for _, id := range ids {
		parts[id] = &part{window: map[string]qa{}}
	}
	if err := rowsEach(ctx, q, `WITH l AS (
			SELECT * FROM unnest($2::bigint[], $3::bigint[], $4::bigint[], $5::timestamptz[], $6::timestamptz[]) AS l(stock_item_id, da, db, ta, tb))
		SELECT m.stock_item_id, CASE WHEN m.doc_id = l.da THEN 'A' WHEN m.doc_id = l.db THEN 'B' ELSE `+moveKey+` END,
			m.created_at <= l.ta, sum(m.qty), sum(m.amount)
		FROM stock_moves m JOIN l ON l.stock_item_id = m.stock_item_id LEFT JOIN stock_docs d ON d.id = m.doc_id
		WHERE m.branch_id = $1 AND (m.created_at <= l.tb OR m.doc_id IN (l.da, l.db))
		GROUP BY 1, 2, 3`, []any{branchID, ids, docA, docB, ta, tb}, func(r pgx.Rows) error {
		var id int64
		var key string
		var early bool
		var v qa
		if err := r.Scan(&id, &key, &early, &v.q, &v.a); err != nil {
			return err
		}
		p := parts[id]
		switch {
		case key == "A":
			p.dA = p.dA.plus(v)
		case key == "B":
			p.dB = p.dB.plus(v)
		case early:
			p.early = p.early.plus(v)
		default:
			if _, ok := gapRoleOf[key]; !ok {
				return fmt.Errorf("理论 vs 实际: stock move kind %q has no place", key)
			}
			p.window[key] = p.window[key].plus(v)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for id, p := range parts {
		var x gapItem
		var all qa
		for k, v := range p.window {
			all = all.plus(v)
			switch gapRoleOf[k] {
			case "in":
				x.in = x.in.plus(v)
			case "theory":
				x.theory = x.theory.minus(v)
			case "waste":
				x.waste = x.waste.minus(v)
			}
		}
		x.open = p.early.plus(p.dA)
		x.close = p.early.plus(all).plus(p.dA).plus(p.dB)
		x.actual = x.open.plus(x.in).minus(x.close)
		x.unknown = x.actual.minus(x.theory).minus(x.waste)
		g.items[id] = &x
	}
	return g, nil
}

// salesBetween is what the store sold from start to end, 不含税 (BK5, the
// same as 提成: each line's net after the store's discounts, less its tax
// when prices include tax, less its share of the round-off; pricing.
// StaffBases): by the order's time, orders not refused or cancelled, lines
// not voided. by is per menu item (0: a line of no item); lines is per line.
type salesLine struct {
	id, order, item int64
	name            string
	qty             int
	base            int64
}

func salesLines(ctx context.Context, q Querier, branchID int64, start, end time.Time, brand int64, endIn bool) ([]salesLine, error) {
	cmp := "<"
	if endIn {
		cmp = "<="
	}
	type ord struct {
		round int64
		incl  bool
		lines []salesLine
		nets  []int64
		taxes []int64
	}
	var orders []*ord
	byID := map[int64]*ord{}
	if err := rowsEach(ctx, q, `SELECT i.id, i.order_id, COALESCE(i.item_id, 0), i.name, i.qty, i.line_total - i.discount_share, i.tax_share,
			o.round_off + o.cash_round, o.tax_inclusive
		FROM orders o JOIN order_items i ON i.order_id = o.id
		WHERE o.branch_id = $1 AND o.created_at > $2 AND o.created_at `+cmp+` $3
			AND o.acceptance_status NOT IN ('cancelled', 'rejected') AND o.kind <> 'parcel' AND ($4 = 0 OR o.brand_id = $4)
			AND i.prep_status <> 'cancelled'
		ORDER BY i.order_id, i.id`, []any{branchID, start, end, brand}, func(r pgx.Rows) error {
		var l salesLine
		var net, tax, round int64
		var incl bool
		if err := r.Scan(&l.id, &l.order, &l.item, &l.name, &l.qty, &net, &tax, &round, &incl); err != nil {
			return err
		}
		o := byID[l.order]
		if o == nil {
			o = &ord{round: round, incl: incl}
			byID[l.order] = o
			orders = append(orders, o)
		}
		o.lines = append(o.lines, l)
		o.nets = append(o.nets, net)
		o.taxes = append(o.taxes, tax)
		return nil
	}); err != nil {
		return nil, err
	}
	var out []salesLine
	for _, o := range orders {
		bases, _ := pricing.StaffBases(o.nets, o.taxes, o.round, o.incl)
		for i, l := range o.lines {
			l.base = bases[i]
			out = append(out, l)
		}
	}
	return out, nil
}

func salesTotal(ls []salesLine) int64 {
	var s int64
	for _, l := range ls {
		s += l.base
	}
	return s
}

// countPicks are the store's counts taken, the latest first.
func countPicks(ctx context.Context, q Querier, branchID int64) ([]StockCountPick, error) {
	var out []StockCountPick
	err := rowsEach(ctx, q, `SELECT d.id, d.seq, d.name, d.sheet_id, COALESCE(s.full_count, false), max(l.counted_at), count(l.id)
		FROM stock_docs d LEFT JOIN count_sheets s ON s.id = d.sheet_id
		JOIN stock_count_lines l ON l.doc_id = d.id AND l.qty IS NOT NULL
		WHERE d.branch_id = $1 AND d.kind = 'count' AND d.status = 'posted'
		GROUP BY d.id, s.full_count ORDER BY max(l.counted_at) DESC LIMIT 60`, []any{branchID}, func(r pgx.Rows) error {
		var c StockCountPick
		var seq int
		if err := r.Scan(&c.ID, &seq, &c.Name, &c.SheetID, &c.Full, &c.At, &c.Lines); err != nil {
			return err
		}
		c.No = docNo("count", seq)
		out = append(out, c)
		return nil
	})
	return out, err
}

// before is the count taken before c: of the same sheet when there is one.
func countBefore(list []StockCountPick, c StockCountPick) *StockCountPick {
	var first *StockCountPick
	for i := range list {
		x := &list[i]
		if !x.At.Before(c.At) {
			continue
		}
		if c.SheetID != nil && x.SheetID != nil && *x.SheetID == *c.SheetID {
			return x
		}
		if first == nil {
			first = x
		}
	}
	return first
}

// StockGapReport is 理论 vs 实际 between counts from and to (0: the latest
// taken and the one before it, of the same sheet when there is one), or,
// byItem, each stock item between its own last two counts taken (G5).
func (a *App) StockGapReport(ctx context.Context, u *User, branchID, from, to int64, byItem bool) (*StockGap, error) {
	costs := canCost(u, branchID)
	out := &StockGap{Counts: []StockCountPick{}, Rows: []StockGapRow{}, Windows: []StockGapWindow{}, CanCost: costs, ByItem: byItem}
	var err error
	if out.Counts, err = countPicks(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Counts == nil {
		out.Counts = []StockCountPick{}
	}
	if byItem {
		return a.gapByItem(ctx, branchID, costs, out)
	}
	find := func(id int64) *StockCountPick {
		for i := range out.Counts {
			if out.Counts[i].ID == id {
				return &out.Counts[i]
			}
		}
		return nil
	}
	switch {
	case to != 0:
		if out.To = find(to); out.To == nil {
			return nil, ErrNotFound
		}
	case len(out.Counts) > 0:
		out.To = &out.Counts[0]
	}
	if out.To == nil {
		return out, nil
	}
	if from != 0 {
		if out.From = find(from); out.From == nil {
			return nil, ErrNotFound
		}
		if !out.From.At.Before(out.To.At) {
			return nil, ErrValidation("the first count must be taken before the second")
		}
	} else {
		out.From = countBefore(out.Counts, *out.To)
	}
	if out.From == nil {
		return out, nil
	}
	g, err := gapOf(ctx, a.DB, branchID, out.From.ID, out.To.ID)
	if err != nil {
		return nil, err
	}
	if len(g.items) == 0 {
		return out, nil
	}
	out.Start, out.End = &g.start, &g.end
	theory, actual, err := gapRows(ctx, a.DB, costs, g, nil, out)
	if err != nil {
		return nil, err
	}
	if costs {
		ls, err := salesLines(ctx, a.DB, branchID, g.start, g.end, 0, true)
		if err != nil {
			return nil, err
		}
		sales := salesTotal(ls)
		out.Sales = &sales
		out.TheoryBP, out.ActualBP = bpOf(theory.a, sales), bpOf(actual.a, sales)
		if out.Windows, err = a.gapWindows(ctx, branchID, out.Counts, *out.To); err != nil {
			return nil, err
		}
	}
	if err := a.gapTop(ctx, branchID, g, out); err != nil {
		return nil, err
	}
	return out, nil
}

// gapRows are the rows of 理论 vs 实际, the most unexplained first, and the
// totals (by item: each row says between which counts); theory and actual
// in all.
func gapRows(ctx context.Context, q Querier, costs bool, g *gapCalc, pairs map[int64]gapPair, out *StockGap) (qa, qa, error) {
	names, err := stockNames(ctx, q, keysOf(g.items))
	if err != nil {
		return qa{}, qa{}, err
	}
	var theory, actual, waste, unknown qa
	for id, x := range g.items {
		n := names[id]
		row := StockGapRow{StockItemID: id, Name: n.name, Unit: n.unit, CategoryID: n.category, Open: x.open.show(costs),
			In: x.in.show(costs), Close: x.close.show(costs), Theory: x.theory.show(costs), Actual: x.actual.show(costs),
			Waste: x.waste.show(costs), Unknown: x.unknown.show(costs), PctBP: bpOf(x.unknown.q, x.theory.q+x.waste.q)}
		row.Flag = row.PctBP != nil && *row.PctBP > 500 || row.PctBP == nil && x.unknown.q != 0
		if p, ok := pairs[id]; ok {
			ta, tb := p.ta, p.tb
			row.FromNo, row.ToNo, row.FromAt, row.ToAt = p.noA, p.noB, &ta, &tb
		}
		theory, actual, waste, unknown = theory.plus(x.theory), actual.plus(x.actual), waste.plus(x.waste), unknown.plus(x.unknown)
		out.Rows = append(out.Rows, row)
	}
	// the most unexplained first: by amount, or by share without costs
	key := func(r StockGapRow) int64 {
		if r.Unknown.Amount != nil {
			return *r.Unknown.Amount
		}
		if r.PctBP != nil {
			return int64(*r.PctBP)
		}
		return 0
	}
	slices.SortStableFunc(out.Rows, func(x, y StockGapRow) int {
		if kx, ky := key(x), key(y); kx != ky {
			if kx > ky {
				return -1
			}
			return 1
		}
		// the same order every time: the name, then the stock item (review 5b80f72 B08-10)
		if c := strings.Compare(x.Name, y.Name); c != 0 {
			return c
		}
		return cmp.Compare(x.StockItemID, y.StockItemID)
	})
	out.Theory, out.Actual = showAmt(costs, theory.a), showAmt(costs, actual.a)
	out.Waste, out.Unknown = showAmt(costs, waste.a), showAmt(costs, unknown.a)
	return theory, actual, nil
}

// gapByItem is 理论 vs 实际 of each stock item between its own last two
// lines of counts taken (a line another count took first not counting): a
// store counting in turn has no two counts of everything (Q5). Each row its
// own span, so no sales and cost rates.
func (a *App) gapByItem(ctx context.Context, branchID int64, costs bool, out *StockGap) (*StockGap, error) {
	last := map[int64][]gapPair{}
	if err := rowsEach(ctx, a.DB, `SELECT stock_item_id, doc_id, seq, counted_at FROM (
			SELECT l.stock_item_id, l.doc_id, d.seq, l.counted_at,
				row_number() OVER (PARTITION BY l.stock_item_id ORDER BY l.counted_at DESC, l.id DESC) AS n
			FROM stock_count_lines l JOIN stock_docs d ON d.id = l.doc_id
			WHERE d.branch_id = $1 AND d.kind = 'count' AND d.status = 'posted' AND l.qty IS NOT NULL AND l.overtaken_by IS NULL) x
		WHERE n <= 2 ORDER BY stock_item_id, n`, []any{branchID}, func(r pgx.Rows) error {
		var item, doc int64
		var seq int
		var at time.Time
		if err := r.Scan(&item, &doc, &seq, &at); err != nil {
			return err
		}
		last[item] = append(last[item], gapPair{item: item, docB: doc, tb: at, noB: docNo("count", seq)})
		return nil
	}); err != nil {
		return nil, err
	}
	var pairs []gapPair
	byID := map[int64]gapPair{}
	for id, ls := range last {
		if len(ls) < 2 || !ls[1].tb.Before(ls[0].tb) || ls[0].docB == ls[1].docB {
			continue
		}
		p := gapPair{item: id, docA: ls[1].docB, ta: ls[1].tb, noA: ls[1].noB, docB: ls[0].docB, tb: ls[0].tb, noB: ls[0].noB}
		pairs = append(pairs, p)
		byID[id] = p
	}
	g, err := gapOfPairs(ctx, a.DB, branchID, pairs)
	if err != nil {
		return nil, err
	}
	if len(g.items) == 0 {
		return out, nil
	}
	if _, _, err := gapRows(ctx, a.DB, costs, g, byID, out); err != nil {
		return nil, err
	}
	if err := a.gapTop(ctx, branchID, g, out); err != nil {
		return nil, err
	}
	return out, nil
}

// gapTop is where to look first for the item with the most unexplained.
func (a *App) gapTop(ctx context.Context, branchID int64, g *gapCalc, out *StockGap) error {
	if top := out.Rows[0]; top.Unknown.Qty > 0 {
		h := &StockGapHint{StockItemID: top.StockItemID, Name: top.Name, Sheets: []string{}}
		start, end := g.start, g.end
		if top.FromAt != nil {
			start, end = *top.FromAt, *top.ToAt
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT d.id) FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.branch_id = $1 AND d.kind = 'receive' AND l.stock_item_id = $2 AND d.created_at > $3 AND d.created_at <= $4`,
			branchID, top.StockItemID, start, end).Scan(&h.Receipts); err != nil {
			return err
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT i.id) FROM menu_items i
			LEFT JOIN recipe_lines r ON r.item_id = i.id LEFT JOIN menu_item_stock s ON s.item_id = i.id
			WHERE i.branch_id = $1 AND NOT i.archived AND (r.stock_item_id = $2 OR s.stock_item_id = $2)`,
			branchID, top.StockItemID).Scan(&h.Products); err != nil {
			return err
		}
		if err := rowsEach(ctx, a.DB, `SELECT name FROM count_sheets WHERE branch_id = $1 AND NOT archived
			AND (full_count OR $2 = ANY(item_ids)) ORDER BY sort, id`, []any{branchID, top.StockItemID}, func(r pgx.Rows) error {
			var n string
			err := r.Scan(&n)
			h.Sheets = append(h.Sheets, n)
			return err
		}); err != nil {
			return err
		}
		out.Top = h
	}
	return nil
}

// gapWindows are the cost rates of the spans between the last counts of
// to's sheet (or of any count when it has none), the latest first.
func (a *App) gapWindows(ctx context.Context, branchID int64, counts []StockCountPick, to StockCountPick) ([]StockGapWindow, error) {
	var same []StockCountPick
	for _, c := range counts {
		if !c.At.After(to.At) && (to.SheetID == nil || c.SheetID != nil && *c.SheetID == *to.SheetID) {
			same = append(same, c)
		}
	}
	out := []StockGapWindow{}
	for i := 0; i+1 < len(same) && len(out) < 6; i++ {
		b, f := same[i], same[i+1]
		g, err := gapOf(ctx, a.DB, branchID, f.ID, b.ID)
		if err != nil {
			return nil, err
		}
		if len(g.items) == 0 {
			continue
		}
		var theory, actual int64
		for _, x := range g.items {
			theory += x.theory.a
			actual += x.actual.a
		}
		ls, err := salesLines(ctx, a.DB, branchID, g.start, g.end, 0, true)
		if err != nil {
			return nil, err
		}
		sales := salesTotal(ls)
		out = append(out, StockGapWindow{FromNo: f.No, ToNo: b.No, Start: g.start, End: g.end, Sales: &sales,
			TheoryBP: bpOf(theory, sales), ActualBP: bpOf(actual, sales)})
	}
	return out, nil
}

// ---- 商品成本和毛利 ----

// StockMarginRow is one item sold in the period: its recipe's cost now at
// the average costs (Cost, of one portion of the plain item), and what the
// portions sold brought in (Sales, 不含税) and took out of stock (SoldCost:
// their sale moves less what was given back, KC4, KC6).
type StockMarginRow struct {
	ItemID   int64  `json:"item_id"`
	Name     string `json:"name"`
	Price    int64  `json:"price"`
	Mode     string `json:"mode"`
	Cost     *int64 `json:"cost"`
	CostBP   *int   `json:"cost_bp"`
	Qty      int    `json:"qty"`
	Sales    int64  `json:"sales"`
	SoldCost int64  `json:"sold_cost"`
	Margin   int64  `json:"margin"`
	RateBP   *int   `json:"rate_bp"`
}

type StockBrandPick struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// StockMargin is 商品成本和毛利 of the store's days From..To. Extras is
// what went with whole orders (外卖袋); Untracked counts the items that take
// nothing from the stock.
type StockMargin struct {
	From      string           `json:"from"`
	To        string           `json:"to"`
	Brand     int64            `json:"brand"`
	Brands    []StockBrandPick `json:"brands"`
	Rows      []StockMarginRow `json:"rows"`
	Sales     int64            `json:"sales"`
	SoldCost  int64            `json:"sold_cost"`
	Extras    int64            `json:"extras"`
	Margin    int64            `json:"margin"`
	RateBP    *int             `json:"rate_bp"`
	Untracked int              `json:"untracked"`
}

func (a *App) StockMarginReport(ctx context.Context, u *User, branchID int64, from, to string, brand int64) (*StockMargin, error) {
	if !canCost(u, branchID) {
		return nil, errStockForbidden
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	start, end, err := stockPeriod(b, from, to)
	if err != nil {
		return nil, err
	}
	out := &StockMargin{From: from, To: to, Brand: brand, Brands: []StockBrandPick{}, Rows: []StockMarginRow{}}
	if err := rowsEach(ctx, a.DB, `SELECT id, name FROM brands WHERE branch_id = $1 ORDER BY is_main DESC, id`, []any{branchID},
		func(r pgx.Rows) error {
			var x StockBrandPick
			err := r.Scan(&x.ID, &x.Name)
			out.Brands = append(out.Brands, x)
			return err
		}); err != nil {
		return nil, err
	}
	// orders from start (inclusive) to end (exclusive): the store's days
	ls, err := salesLines(ctx, a.DB, branchID, start.Add(-time.Nanosecond), end, brand, false)
	if err != nil {
		return nil, err
	}
	orderIDs := []int64{}
	seen := map[int64]bool{}
	for _, l := range ls {
		if !seen[l.order] {
			seen[l.order] = true
			orderIDs = append(orderIDs, l.order)
		}
	}
	lineCost := map[int64]int64{}
	if err := rowsEach(ctx, a.DB, `SELECT COALESCE(order_item_id, 0), -sum(amount) FROM stock_moves
		WHERE order_id = ANY($1) AND kind IN ('sale', 'sale_back') GROUP BY 1`, []any{orderIDs}, func(r pgx.Rows) error {
		var id, v int64
		if err := r.Scan(&id, &v); err != nil {
			return err
		}
		lineCost[id] = v
		return nil
	}); err != nil {
		return nil, err
	}
	out.Extras = lineCost[0]
	rows := map[int64]*StockMarginRow{}
	var keys []int64
	for _, l := range ls {
		r := rows[l.item]
		if r == nil {
			r = &StockMarginRow{ItemID: l.item, Name: l.name}
			rows[l.item] = r
			keys = append(keys, l.item)
		}
		r.Qty += l.qty
		r.Sales += l.base
		r.SoldCost += lineCost[l.id]
	}
	// the items: price, how they take stock, a portion's cost now
	items := []int64{}
	for _, k := range keys {
		if k != 0 {
			items = append(items, k)
		}
	}
	if err := rowsEach(ctx, a.DB, `SELECT i.id, i.name, i.price, COALESCE(s.mode, '') FROM menu_items i
		LEFT JOIN menu_item_stock s ON s.item_id = i.id WHERE i.id = ANY($1)`, []any{items}, func(r pgx.Rows) error {
		var id int64
		var x StockMarginRow
		if err := r.Scan(&id, &x.Name, &x.Price, &x.Mode); err != nil {
			return err
		}
		row := rows[id]
		row.Name, row.Price, row.Mode = x.Name, x.Price, x.Mode
		return nil
	}); err != nil {
		return nil, err
	}
	m, err := loadStockModel(ctx, a.DB, branchID, items)
	if err != nil {
		return nil, err
	}
	levels, err := readLevels(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		r := rows[k]
		if r.Mode != "" {
			var c int64
			for id, q := range m.need(k, map[int64]int{}, false) {
				c += levels[id].Level.Worth(q)
			}
			r.Cost = &c
			r.CostBP = bpOf(c, r.Price)
		} else if r.SoldCost == 0 {
			out.Untracked++
		}
		r.Margin = r.Sales - r.SoldCost
		r.RateBP = bpOf(r.SoldCost, r.Sales)
		out.Sales += r.Sales
		out.SoldCost += r.SoldCost
		out.Rows = append(out.Rows, *r)
	}
	slices.SortStableFunc(out.Rows, func(x, y StockMarginRow) int {
		if x.Sales != y.Sales {
			if x.Sales > y.Sales {
				return -1
			}
			return 1
		}
		// the same order every time: the name, then the stock item (review 5b80f72 B08-10)
		if c := strings.Compare(x.Name, y.Name); c != 0 {
			return c
		}
		return cmp.Compare(x.ItemID, y.ItemID)
	})
	out.Margin = out.Sales - out.SoldCost - out.Extras
	out.RateBP = bpOf(out.SoldCost+out.Extras, out.Sales)
	return out, nil
}

// ---- 进货和进价 ----

// StockBuySupplier is what came from one supplier in the period (a receipt
// put right counts as its correction; 只写名字的 under their names).
type StockBuySupplier struct {
	SupplierID *int64 `json:"supplier_id"`
	Name       string `json:"name"`
	Market     bool   `json:"market"`
	Receipts   int    `json:"receipts"`
	Goods      int64  `json:"goods"`
	Fees       int64  `json:"fees"`
	Returns    int64  `json:"returns"`
	// ReturnDiff is what the supplier took the returns back at less what
	// they were worth on the book (退回差价, §9.4): more is a gain
	ReturnDiff int64 `json:"return_diff"`
	Net        int64 `json:"net"`
}

// StockPricePoint is one receipt line's price of one base unit, in
// thousandths of a cent.
type StockPricePoint struct {
	At       time.Time `json:"at"`
	Price    int64     `json:"price"`
	Supplier string    `json:"supplier"`
	DocNo    string    `json:"doc_no"`
}

// StockPriceRow is a stock item's prices in the period, oldest first.
type StockPriceRow struct {
	StockItemID int64             `json:"stock_item_id"`
	Name        string            `json:"name"`
	Unit        string            `json:"unit"`
	Points      []StockPricePoint `json:"points"`
	Min         int64             `json:"min"`
	Max         int64             `json:"max"`
	First       int64             `json:"first"`
	Last        int64             `json:"last"`
	ChangeBP    *int              `json:"change_bp"`
	Spent       int64             `json:"spent"`
}

type StockBuyReport struct {
	From       string             `json:"from"`
	To         string             `json:"to"`
	Suppliers  []StockBuySupplier `json:"suppliers"`
	Items      []StockPriceRow    `json:"items"`
	Goods      int64              `json:"goods"`
	Fees       int64              `json:"fees"`
	Returns    int64              `json:"returns"`
	ReturnDiff int64              `json:"return_diff"`
}

func (a *App) StockBuyReport(ctx context.Context, u *User, branchID int64, from, to string) (*StockBuyReport, error) {
	if !canCost(u, branchID) {
		return nil, errStockForbidden
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	start, end, err := stockPeriod(b, from, to)
	if err != nil {
		return nil, err
	}
	out := &StockBuyReport{From: from, To: to, Suppliers: []StockBuySupplier{}, Items: []StockPriceRow{}}
	sups := map[string]*StockBuySupplier{}
	var order []string
	sup := func(id *int64, name string, market bool) *StockBuySupplier {
		k := "n:" + name
		if id != nil {
			k = fmt.Sprint("s:", *id)
		}
		s := sups[k]
		if s == nil {
			s = &StockBuySupplier{SupplierID: id, Name: name, Market: market}
			sups[k] = s
			order = append(order, k)
		}
		return s
	}
	// receipts not put right since (a correction stands in for its receipt)
	// and returns, by supplier
	if err := rowsEach(ctx, a.DB, `SELECT d.kind, d.supplier_id, COALESCE(s.name, d.supplier_name), COALESCE(s.market, false),
			d.total, d.fee, COALESCE((SELECT -sum(m.amount) FROM stock_moves m WHERE m.doc_id = d.id AND m.kind = 'supplier_return'), 0)
		FROM stock_docs d LEFT JOIN suppliers s ON s.id = d.supplier_id
		WHERE d.branch_id = $1 AND d.created_at >= $2 AND d.created_at < $3 AND d.status = 'posted'
			AND (d.kind = 'return' OR d.kind = 'receive' AND NOT EXISTS (SELECT 1 FROM stock_docs c WHERE c.corrects = d.id))
		ORDER BY d.id`, []any{branchID, start, end}, func(r pgx.Rows) error {
		var kind, name string
		var id *int64
		var market bool
		var total, fee, out int64
		if err := r.Scan(&kind, &id, &name, &market, &total, &fee, &out); err != nil {
			return err
		}
		s := sup(id, name, market)
		if kind == "return" {
			s.Returns += total
			s.ReturnDiff += total - out
		} else {
			s.Receipts++
			s.Goods += total
			s.Fees += fee
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, k := range order {
		s := sups[k]
		s.Net = s.Goods + s.Fees - s.Returns
		out.Goods, out.Fees, out.Returns = out.Goods+s.Goods, out.Fees+s.Fees, out.Returns+s.Returns
		out.ReturnDiff += s.ReturnDiff
		out.Suppliers = append(out.Suppliers, *s)
	}
	slices.SortStableFunc(out.Suppliers, func(x, y StockBuySupplier) int {
		switch {
		case x.Net > y.Net:
			return -1
		case x.Net < y.Net:
			return 1
		}
		return 0
	})
	// each stock item's prices: the receipt lines taken in (not refused)
	rows := map[int64]*StockPriceRow{}
	var ids []int64
	if err := rowsEach(ctx, a.DB, `SELECT l.stock_item_id, s.name, s.unit, d.created_at, d.seq, COALESCE(sp.name, d.supplier_name),
			l.qty, l.amount
		FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id JOIN stock_items s ON s.id = l.stock_item_id
		LEFT JOIN suppliers sp ON sp.id = d.supplier_id
		WHERE d.branch_id = $1 AND d.kind = 'receive' AND d.status = 'posted' AND d.created_at >= $2 AND d.created_at < $3
			AND NOT EXISTS (SELECT 1 FROM stock_docs c WHERE c.corrects = d.id) AND l.qty > 0
		ORDER BY d.created_at, l.id`, []any{branchID, start, end}, func(r pgx.Rows) error {
		var id, q, amt int64
		var seq int
		var name, unit string
		var p StockPricePoint
		if err := r.Scan(&id, &name, &unit, &p.At, &seq, &p.Supplier, &q, &amt); err != nil {
			return err
		}
		p.DocNo = docNo("receive", seq)
		p.Price = unitPrice(amt, q)
		x := rows[id]
		if x == nil {
			x = &StockPriceRow{StockItemID: id, Name: name, Unit: unit, Min: p.Price, Max: p.Price, First: p.Price}
			rows[id] = x
			ids = append(ids, id)
		}
		x.Points = append(x.Points, p)
		x.Min, x.Max, x.Last = min(x.Min, p.Price), max(x.Max, p.Price), p.Price
		x.Spent += amt
		return nil
	}); err != nil {
		return nil, err
	}
	for _, id := range ids {
		x := rows[id]
		x.ChangeBP = bpOf(x.Last-x.First, x.First)
		out.Items = append(out.Items, *x)
	}
	slices.SortStableFunc(out.Items, func(x, y StockPriceRow) int {
		switch {
		case x.Spent > y.Spent:
			return -1
		case x.Spent < y.Spent:
			return 1
		}
		return 0
	})
	return out, nil
}
