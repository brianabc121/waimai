package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Counts (docs/INVENTORY_DESIGN.md §10, rule KC9): a count sheet (盘点表) is
// what to count and by whom; a count (盘点单 PD-) is one going round the
// shelves. Each line keeps the book of the moment it was written down and
// what orders not made yet had taken of it then (已下单未出餐: taken from the
// book, still on the shelf), so selling on while counting changes nothing:
// the difference is what was counted − (that book + that pending − what
// wastes waiting to be approved held then: off the shelf, still on the book,
// 27.18). Taken (生效), each difference is one move, 盘盈 in at what it is
// worth, 盘亏 out at the average cost of that moment (KC4); later moves stay
// as they are. Counting while the store is open: stock_count_live.go.

const (
	countSheetsMax  = 50
	countRecountMax = 50
	// a count not handed in within a day is dropped (§10)
	countStaleAfter = 24 * time.Hour
)

type CountSheet struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Full        bool    `json:"full"`
	ItemIDs     []int64 `json:"item_ids"`
	PlaceIDs    []int64 `json:"place_ids"`
	CategoryIDs []int64 `json:"category_ids"`
	UserIDs     []int64 `json:"user_ids"`
	Blind       bool    `json:"blind"`
	AutoPost    bool    `json:"auto_post"`
	// the route (Q11) and who counts each place (Q10): stock_count_route.go
	PlaceOrder []int64       `json:"place_order"`
	ItemOrder  []int64       `json:"item_order"`
	People     []PlacePerson `json:"people"`
	// how many stock items it covers now
	Items int `json:"items"`
	// RotateDays: counted in turn (轮着盘, Q5), every item once in so many
	// days, the A class every time; PerDay: how many a count of it covers
	// today
	RotateDays *int `json:"rotate_days"`
	PerDay     int  `json:"per_day,omitempty"`
	// the count of it going on or waiting to be checked, and when it was
	// last taken
	Open     *StockCountBrief `json:"open,omitempty"`
	LastDone *time.Time       `json:"last_done,omitempty"`
}

type CountSheetInput struct {
	Name        string  `json:"name"`
	Full        bool    `json:"full"`
	ItemIDs     []int64 `json:"item_ids"`
	PlaceIDs    []int64 `json:"place_ids"`
	CategoryIDs []int64 `json:"category_ids"`
	UserIDs     []int64 `json:"user_ids"`
	// Blind: the one who counts does not see the book (default)
	Blind    *bool `json:"blind"`
	AutoPost bool  `json:"auto_post"`
	// RotateDays: 轮着盘 (2–60 days; nil: everything each time)
	RotateDays *int `json:"rotate_days"`
}

type StockCountBrief struct {
	ID          int64      `json:"id"`
	No          string     `json:"no"`
	Name        string     `json:"name"`
	SheetID     *int64     `json:"sheet_id"`
	Status      string     `json:"status"`
	Blind       bool       `json:"blind"`
	By          string     `json:"by"`
	CreatedAt   time.Time  `json:"created_at"`
	SubmittedAt *time.Time `json:"submitted_at,omitempty"`
	PostedAt    *time.Time `json:"posted_at,omitempty"`
	Lines       int        `json:"lines"`
	Counted     int        `json:"counted"`
	// lines over the line (§10), once handed in
	Over int `json:"over"`
	// what it came to: 盘亏 (≤ 0) and 盘盈 (≥ 0), for who may see costs
	Loss *int64 `json:"loss,omitempty"`
	Gain *int64 `json:"gain,omitempty"`
}

type StockCount struct {
	StockCountBrief
	// SeeBook: the books show (a count not blind, or one handed in, to who
	// checks it); Recounting: only the lines asked again may be written
	SeeBook    bool             `json:"see_book"`
	Recounting bool             `json:"recounting"`
	CanCheck   bool             `json:"can_check"`
	Lines      []StockCountLine `json:"lines"`
	// the places of its lines in their order: who counts and took each (Q10)
	Places []CountPlace `json:"places"`
	// Split: the sheet gives places to people (the phone starts from the places)
	Split    bool         `json:"split"`
	Settings *CountLimits `json:"limits,omitempty"`
	// Overtaken: the lines another count taken since has counted first
	// (KC9): they change nothing when this one is taken
	Overtaken int `json:"overtaken"`
	// Cutoff: what to look at before counting (截点, Q2), while it is counted
	Cutoff []CountHint `json:"cutoff"`
}

type CountLimits struct {
	Amount int64 `json:"amount"`
	Pct    int   `json:"pct"`
}

type StockCountLine struct {
	StockItemID int64       `json:"stock_item_id"`
	Name        string      `json:"name"`
	Unit        string      `json:"unit"`
	Units       []StockUnit `json:"units"`
	Barcodes    []string    `json:"barcodes"`
	Place       string      `json:"place"`
	PlaceID     int64       `json:"place_id"`
	Qty         *int64      `json:"qty"`
	Typed       string      `json:"typed"`
	CountedAt   *time.Time  `json:"counted_at,omitempty"`
	CountedBy   string      `json:"counted_by,omitempty"`
	Recount     bool        `json:"recount"`
	RecountBy   *int64      `json:"recount_by,omitempty"`
	// Parts: kept in several places, what was counted in each (G4); the
	// line is what they add up to once each is written
	Parts []CountPart `json:"parts,omitempty"`
	// WrittenAt: written with no network, when it was written on the
	// phone (its book is of then); Late: a day or more before it came in,
	// its book is of when it came in (G3)
	WrittenAt *time.Time `json:"written_at,omitempty"`
	Late      bool       `json:"late,omitempty"`
	// Hints: what to look at before counting it (Q2), while it is counted
	Hints []CountHint `json:"hints,omitempty"`
	// what is seen only when the books show; Making: of what orders not
	// made yet hold, what is being made (G6); Waiting: what wastes waiting
	// to be approved hold (G1)
	Book     *int64 `json:"book,omitempty"`
	Pending  *int64 `json:"pending,omitempty"`
	Making   *int64 `json:"making,omitempty"`
	Waiting  *int64 `json:"waiting,omitempty"`
	FirstQty *int64 `json:"first_qty,omitempty"`
	Diff     *int64 `json:"diff,omitempty"`
	// Pct: the difference as a share of what there should have been, in
	// tenths of a percent; Over: past the store's line
	Pct    *int64 `json:"pct,omitempty"`
	Over   bool   `json:"over,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
	// Overtaken: another count (its number) was taken after this line was
	// written, and changed this book: taking this count leaves the line as
	// it is (KC9, 27.17); counted again, it counts again
	Overtaken string `json:"overtaken,omitempty"`
}

func readCountLimits(ctx context.Context, q Querier, branchID int64) (CountLimits, error) {
	l := CountLimits{Amount: 50000, Pct: 10}
	err := q.QueryRow(ctx, `SELECT count_amount, count_pct FROM inventory_settings WHERE branch_id=$1`, branchID).Scan(&l.Amount, &l.Pct)
	if isNoRows(err) {
		return l, nil
	}
	return l, err
}

// over: a difference of so much (amount, its worth) from what there should
// have been is past the line: its worth or its share (§10). A line 0 is off.
func (l CountLimits) over(diff, expected, amount int64) bool {
	if diff == 0 {
		return false
	}
	if l.Amount > 0 && abs64(amount) >= l.Amount {
		return true
	}
	if l.Pct > 0 {
		return expected == 0 || abs64(diff)*100 >= int64(l.Pct)*abs64(expected)
	}
	return false
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func canManageStock(u *User, branchID int64) bool {
	return u == nil || u.Entry != EntryWork && u.Can(branchID, PermInventoryManage)
}

// ---- count sheets ----

func (a *App) CountSheets(ctx context.Context, u *User, branchID int64, mine bool) ([]CountSheet, error) {
	if err := a.dropStaleCounts(ctx, branchID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, name, full_count, item_ids, place_ids, category_ids, user_ids, blind, auto_post,
		(SELECT max(d.posted_at) FROM stock_docs d WHERE d.sheet_id = c.id AND d.status = 'posted'), place_order, item_order, rotate_days
		FROM count_sheets c WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CountSheet, error) {
		var c CountSheet
		c.People = []PlacePerson{}
		err := r.Scan(&c.ID, &c.Name, &c.Full, &c.ItemIDs, &c.PlaceIDs, &c.CategoryIDs, &c.UserIDs, &c.Blind, &c.AutoPost, &c.LastDone,
			&c.PlaceOrder, &c.ItemOrder, &c.RotateDays)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	if mine && u != nil {
		out = slices.DeleteFunc(out, func(c CountSheet) bool { return len(c.UserIDs) > 0 && !slices.Contains(c.UserIDs, u.ID) })
	}
	if err := sheetPeople(ctx, a.DB, out); err != nil {
		return nil, err
	}
	for i := range out {
		items, err := sheetItems(ctx, a.DB, branchID, &out[i])
		if err != nil {
			return nil, err
		}
		out[i].Items = len(items)
		if d := out[i].RotateDays; d != nil {
			if items, err = rotatePick(ctx, a.DB, branchID, items, *d); err != nil {
				return nil, err
			}
			out[i].PerDay = len(items)
		}
	}
	open, err := countBriefs(ctx, a.DB, branchID, `d.status IN ('counting', 'submitted') AND d.sheet_id IS NOT NULL`, 100, canCost(u, branchID))
	if err != nil {
		return nil, err
	}
	for _, b := range open {
		for i := range out {
			if b.SheetID != nil && *b.SheetID == out[i].ID && out[i].Open == nil {
				x := b
				out[i].Open = &x
			}
		}
	}
	return out, nil
}

// CountPerson is someone of the store a count sheet or a count asked again
// may go to.
type CountPerson struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func (a *App) CountPeople(ctx context.Context, branchID int64) ([]CountPerson, error) {
	rows, err := a.DB.Query(ctx, `SELECT u.id, COALESCE(NULLIF(u.display_name, ''), u.username), r.role
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.deleted_at IS NULL AND u.active ORDER BY u.id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CountPerson])
}

func (a *App) SaveCountSheet(ctx context.Context, branchID, id int64, in CountSheetInput, actor Actor) (*CountSheet, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 {
		return nil, ErrValidation("a count sheet has a name of up to 40 characters")
	}
	norm := func(xs []int64) []int64 {
		if xs == nil {
			return []int64{}
		}
		xs = slices.Clone(xs)
		slices.Sort(xs)
		return slices.Compact(xs)
	}
	in.ItemIDs, in.PlaceIDs, in.CategoryIDs, in.UserIDs = norm(in.ItemIDs), norm(in.PlaceIDs), norm(in.CategoryIDs), norm(in.UserIDs)
	if in.Full {
		in.ItemIDs, in.PlaceIDs, in.CategoryIDs = []int64{}, []int64{}, []int64{}
	} else if len(in.ItemIDs)+len(in.PlaceIDs)+len(in.CategoryIDs) == 0 {
		return nil, ErrValidation("choose stock items, places or categories, or count everything")
	}
	if len(in.ItemIDs) > 500 || len(in.UserIDs) > 50 || len(in.PlaceIDs) > 50 || len(in.CategoryIDs) > 50 {
		return nil, ErrValidation("too many in one count sheet")
	}
	blind := in.Blind == nil || *in.Blind
	if d := in.RotateDays; d != nil && (*d < 2 || *d > 60) {
		return nil, ErrValidation("a sheet counted in turn goes round in 2 to 60 days")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		// what it names is the merchant's and the store's
		if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM stock_items WHERE id = ANY($2) AND merchant_id=$1 AND NOT archived) +
			(SELECT count(*) FROM stock_places WHERE id = ANY($3) AND branch_id=$4 AND NOT archived) +
			(SELECT count(*) FROM stock_categories WHERE id = ANY($5) AND merchant_id=$1 AND NOT archived) +
			(SELECT count(DISTINCT user_id) FROM user_branch_roles WHERE user_id = ANY($6) AND branch_id=$4)`,
			mid, in.ItemIDs, in.PlaceIDs, branchID, in.CategoryIDs, in.UserIDs).Scan(&n); err != nil {
			return err
		}
		if n != len(in.ItemIDs)+len(in.PlaceIDs)+len(in.CategoryIDs)+len(in.UserIDs) {
			return ErrValidation("a stock item, place, category or person is not this store's")
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM count_sheets WHERE branch_id=$1 AND NOT archived`, branchID).Scan(&n); err != nil {
				return err
			}
			if n >= countSheetsMax {
				return ErrValidation("at most 50 count sheets")
			}
			return tx.QueryRow(ctx, `INSERT INTO count_sheets (branch_id, name, full_count, item_ids, place_ids, category_ids, user_ids,
				blind, auto_post, sort, created_by, rotate_days) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,
				(SELECT COALESCE(max(sort), 0) + 1 FROM count_sheets WHERE branch_id=$1), $10, $11) RETURNING id`,
				branchID, in.Name, in.Full, in.ItemIDs, in.PlaceIDs, in.CategoryIDs, in.UserIDs, blind, in.AutoPost,
				nullID(actor.ID), in.RotateDays).Scan(&id)
		}
		tag, err := tx.Exec(ctx, `UPDATE count_sheets SET name=$3, full_count=$4, item_ids=$5, place_ids=$6, category_ids=$7, user_ids=$8,
			blind=$9, auto_post=$10, rotate_days=$11, updated_at=now() WHERE id=$1 AND branch_id=$2 AND NOT archived`,
			id, branchID, in.Name, in.Full, in.ItemIDs, in.PlaceIDs, in.CategoryIDs, in.UserIDs, blind, in.AutoPost, in.RotateDays)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	all, err := a.CountSheets(ctx, nil, branchID, false)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		if c.ID == id {
			return &c, nil
		}
	}
	return nil, ErrNotFound
}

// ArchiveCountSheet takes a count sheet away; its counts stay.
func (a *App) ArchiveCountSheet(ctx context.Context, branchID, id int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE count_sheets SET archived=true, updated_at=now() WHERE id=$1 AND branch_id=$2 AND NOT archived`,
		id, branchID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

type countItem struct {
	id      int64
	place   string
	placeID *int64
	name    string
	unit    string
}

// sheetItems are the stock items a count sheet covers in the store, in the
// order one walks the store: by the first place each is kept, the places in
// the sheet's route (then as the store sorts them), the items of a place as
// the route has them (then by category and name). A prepared item made as it
// is sold has no book of its own and is not counted; nor what the store does
// not use.
func sheetItems(ctx context.Context, q Querier, branchID int64, c *CountSheet) ([]countItem, error) {
	var out []countItem
	err := rowsEach(ctx, q, `SELECT s.id, COALESCE(p.name, ''), p.id, s.name, s.unit
		FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id AND b.id = $1
		LEFT JOIN stock_levels l ON l.branch_id = b.id AND l.stock_item_id = s.id
		LEFT JOIN stock_places p ON p.id = l.places[1] AND NOT p.archived
		LEFT JOIN stock_categories c ON c.id = s.category_id
		WHERE NOT s.archived AND NOT (s.class = 'semi' AND s.semi_mode = 'expand') AND NOT COALESCE(l.unused, false)
			AND ($2 OR s.id = ANY($3) OR l.places && $4::bigint[] OR s.category_id = ANY($5))
		ORDER BY p.id IS NULL, array_position($6::bigint[], p.id) NULLS LAST, p.sort, p.id,
			array_position($7::bigint[], s.id) NULLS LAST, c.sort NULLS LAST, s.name, s.id`,
		[]any{branchID, c.Full, c.ItemIDs, c.PlaceIDs, c.CategoryIDs, c.PlaceOrder, c.ItemOrder}, func(r pgx.Rows) error {
			var x countItem
			if err := r.Scan(&x.id, &x.place, &x.placeID, &x.name, &x.unit); err != nil {
				return err
			}
			out = append(out, x)
			return nil
		})
	return out, err
}

// ---- counts ----

// dropStaleCounts voids the counts being counted that nobody touched for a
// day (§10): begun, a line written, or asked again (复盘) more than a day
// ago (27.17: from when it was last touched, not from when it was begun,
// so a count asked again late is not dropped with what was counted).
func (a *App) dropStaleCounts(ctx context.Context, branchID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE stock_docs d SET status='voided', voided_at=now()
		WHERE d.branch_id=$1 AND d.kind='count' AND d.status='counting'
			AND GREATEST(d.created_at, COALESCE(d.recount_at, d.created_at),
				COALESCE((SELECT max(l.counted_at) FROM stock_count_lines l WHERE l.doc_id = d.id), d.created_at),
				-- a place of a line kept in several written is touching it too (review 5b80f72 B08-4)
				COALESCE((SELECT max(p.counted_at) FROM stock_count_parts p WHERE p.doc_id = d.id), d.created_at)) < now() - $2::interval`,
		branchID, fmt.Sprintf("%d seconds", int(countStaleAfter.Seconds())))
	return err
}

// StartCount begins a count of a sheet, or gives back the one going on.
func (a *App) StartCount(ctx context.Context, u *User, branchID, sheetID int64, actor Actor) (*StockCount, error) {
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, Err(http.StatusConflict, "INVENTORY_OFF", "inventory is off")
	}
	if err := a.dropStaleCounts(ctx, branchID); err != nil {
		return nil, err
	}
	var docID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var c CountSheet
		err := tx.QueryRow(ctx, `SELECT id, name, full_count, item_ids, place_ids, category_ids, user_ids, blind, auto_post, place_order, item_order,
			rotate_days FROM count_sheets WHERE id=$1 AND branch_id=$2 AND NOT archived FOR UPDATE`, sheetID, branchID).
			Scan(&c.ID, &c.Name, &c.Full, &c.ItemIDs, &c.PlaceIDs, &c.CategoryIDs, &c.UserIDs, &c.Blind, &c.AutoPost, &c.PlaceOrder, &c.ItemOrder,
				&c.RotateDays)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if u != nil && len(c.UserIDs) > 0 && !slices.Contains(c.UserIDs, u.ID) && !canManageStock(u, branchID) {
			return Err(http.StatusForbidden, "NOT_YOUR_COUNT", "this count sheet is counted by others")
		}
		var status string
		err = tx.QueryRow(ctx, `SELECT id, status FROM stock_docs WHERE sheet_id=$1 AND status IN ('counting', 'submitted')
			ORDER BY id DESC LIMIT 1`, sheetID).Scan(&docID, &status)
		if err == nil {
			if status == "submitted" {
				return Err(http.StatusConflict, "COUNT_WAITING", "the last count of this sheet waits to be checked")
			}
			return nil
		} else if !isNoRows(err) {
			return err
		}
		items, err := sheetItems(ctx, tx, branchID, &c)
		if err != nil {
			return err
		}
		// counted in turn: today's part (Q5)
		if c.RotateDays != nil {
			if items, err = rotatePick(ctx, tx, branchID, items, *c.RotateDays); err != nil {
				return err
			}
		}
		if len(items) == 0 {
			return Err(http.StatusUnprocessableEntity, "COUNT_EMPTY", "the count sheet covers no stock item")
		}
		seq, err := nextDocSeq(ctx, tx, branchID, "count")
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, name, sheet_id, blind, auto_post, created_by)
			VALUES ($1, 'count', $2, 'counting', $3, $4, $5, $6, $7) RETURNING id`, branchID, seq, c.Name, c.ID, c.Blind, c.AutoPost,
			nullID(actor.ID)).Scan(&docID); err != nil {
			return err
		}
		for i, x := range items {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_count_lines (doc_id, stock_item_id, sort, place, place_id) VALUES ($1,$2,$3,$4,$5)`,
				docID, x.id, i, x.place, x.placeID); err != nil {
				return err
			}
		}
		// kept in several places: counted in each (G4)
		return addParts(ctx, tx, branchID, docID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// nextDocSeq is the next number of a kind of document in the store.
func nextDocSeq(ctx context.Context, tx pgx.Tx, branchID int64, kind string) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('stock_doc'), $1::int)`, int32(branchID)); err != nil {
		return 0, err
	}
	var seq int
	err := tx.QueryRow(ctx, `SELECT COALESCE(max(seq), 0) + 1 FROM stock_docs WHERE branch_id=$1 AND kind=$2`, branchID, kind).Scan(&seq)
	return seq, err
}

func countBriefs(ctx context.Context, q Querier, branchID int64, where string, limit int, costs bool, args ...any) ([]StockCountBrief, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.seq, d.name, d.sheet_id, d.status, d.blind, COALESCE(NULLIF(u.display_name, ''), u.username, ''), d.created_at,
		d.submitted_at, d.posted_at,
		(SELECT count(*) FROM stock_count_lines l WHERE l.doc_id = d.id),
		(SELECT count(*) FROM stock_count_lines l WHERE l.doc_id = d.id AND l.qty IS NOT NULL),
		(SELECT COALESCE(sum(l.amount) FILTER (WHERE l.amount < 0), 0) FROM stock_count_lines l WHERE l.doc_id = d.id),
		(SELECT COALESCE(sum(l.amount) FILTER (WHERE l.amount > 0), 0) FROM stock_count_lines l WHERE l.doc_id = d.id)
		FROM stock_docs d LEFT JOIN users u ON u.id = d.created_by
		WHERE d.branch_id=$1 AND d.kind='count' AND `+where+` ORDER BY d.id DESC LIMIT `+fmt.Sprint(limit), append([]any{branchID}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockCountBrief, error) {
		var b StockCountBrief
		var seq int
		var loss, gain int64
		err := r.Scan(&b.ID, &seq, &b.Name, &b.SheetID, &b.Status, &b.Blind, &b.By, &b.CreatedAt, &b.SubmittedAt, &b.PostedAt,
			&b.Lines, &b.Counted, &loss, &gain)
		b.No = docNo("count", seq)
		if costs && b.Status == "posted" {
			b.Loss, b.Gain = &loss, &gain
		}
		return b, err
	})
}

// StockCounts are the store's latest counts.
func (a *App) StockCounts(ctx context.Context, u *User, branchID int64) ([]StockCountBrief, error) {
	if err := a.dropStaleCounts(ctx, branchID); err != nil {
		return nil, err
	}
	out, err := countBriefs(ctx, a.DB, branchID, "true", 100, canCost(u, branchID))
	if err != nil {
		return nil, err
	}
	// how many lines of the ones waiting are over the line: for whoever
	// checks them. Of a blind count that says how many of the numbers handed
	// in are off the books, which the one who counted is not to know
	// (review 5b80f72 B08-11)
	manage := canManageStock(u, branchID)
	for i := range out {
		if out[i].Status != "submitted" || (out[i].Blind && !manage) {
			continue
		}
		c, err := a.StockCountOne(ctx, nil, branchID, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Over = c.Over
	}
	return out, nil
}

// StockCountOne is a count with its lines. The books (and so the
// differences) show when the count is not blind, or, handed in, to whoever
// checks it; amounts to who may see costs.
func (a *App) StockCountOne(ctx context.Context, u *User, branchID, docID int64) (*StockCount, error) {
	return stockCountOne(ctx, a.DB, u, branchID, docID)
}

func stockCountOne(ctx context.Context, q Querier, u *User, branchID, docID int64) (*StockCount, error) {
	costs := canCost(u, branchID)
	bs, err := countBriefs(ctx, q, branchID, "d.id=$2", 1, costs, docID)
	if err != nil {
		return nil, err
	}
	if len(bs) == 0 {
		return nil, ErrNotFound
	}
	c := &StockCount{StockCountBrief: bs[0], Lines: []StockCountLine{}, Cutoff: []CountHint{}}
	c.CanCheck = canManageStock(u, branchID)
	c.SeeBook = !c.Blind || c.Status != "counting" && c.CanCheck
	c.Recounting = c.Status == "counting" && c.SubmittedAt != nil
	lim, err := readCountLimits(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	if c.CanCheck {
		c.Settings = &lim
	}
	levels, err := readLevels(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	type raw struct {
		StockCountLine
		book, pending, first, diff, amount *int64
		pendingV, making, waiting, seq     int64
		taken                              *int
	}
	var rs []raw
	err = rowsEach(ctx, q, `SELECT l.stock_item_id, s.name, s.unit, l.place, COALESCE(l.place_id, 0), l.qty, l.typed, l.counted_at,
		COALESCE(NULLIF(u.display_name, ''), u.username, ''), l.recount, l.recount_by, l.book, l.pending, l.first_qty, l.diff, l.amount,
		COALESCE(l.count_seq, 0), od.seq, l.making, l.waiting, l.written_at, l.late
		FROM stock_count_lines l JOIN stock_items s ON s.id = l.stock_item_id LEFT JOIN users u ON u.id = l.counted_by
		LEFT JOIN stock_docs od ON od.id = l.overtaken_by
		WHERE l.doc_id=$1 ORDER BY l.sort, l.id`, []any{docID}, func(r pgx.Rows) error {
		var x raw
		x.Units, x.Barcodes = []StockUnit{}, []string{}
		if err := r.Scan(&x.StockItemID, &x.Name, &x.Unit, &x.Place, &x.PlaceID, &x.Qty, &x.Typed, &x.CountedAt, &x.CountedBy, &x.Recount,
			&x.RecountBy, &x.book, &x.pendingV, &x.first, &x.diff, &x.amount, &x.seq, &x.taken, &x.making, &x.waiting, &x.WrittenAt,
			&x.Late); err != nil {
			return err
		}
		rs = append(rs, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rs))
	var open []int64
	for i, x := range rs {
		ids[i] = x.StockItemID
		if x.Qty == nil {
			open = append(open, x.StockItemID)
		}
	}
	units, codes, err := unitsAndCodes(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	// not taken yet: the lines whose book another count changed since
	// they were written (KC9)
	var counted map[int64]countMark
	if c.Status == "counting" || c.Status == "submitted" {
		if counted, err = countMarks(ctx, q, branchID, ids); err != nil {
			return nil, err
		}
	}
	// not written yet, the books showing: what orders not made yet hold
	// now, and wastes waiting
	var pendingNow map[int64]pend
	var waitingNow map[int64]int64
	if c.SeeBook && c.Status == "counting" && len(open) > 0 {
		if pendingNow, err = pendingAt(ctx, q, branchID, open, nil); err != nil {
			return nil, err
		}
		if waitingNow, err = waitingFor(ctx, q, branchID, open); err != nil {
			return nil, err
		}
	}
	// kept in several places (G4); while it is counted, what to look at
	// first (Q2)
	parts, err := countParts(ctx, q, docID)
	if err != nil {
		return nil, err
	}
	var hints map[int64][]CountHint
	if c.Status == "counting" {
		if c.Cutoff, hints, err = countHints(ctx, q, branchID, ids); err != nil {
			return nil, err
		}
	}
	for _, x := range rs {
		l := x.StockCountLine
		if us := units[l.StockItemID]; us != nil {
			l.Units = us
		}
		if cs := codes[l.StockItemID]; cs != nil {
			l.Barcodes = cs
		}
		l.Parts, l.Hints = parts[l.StockItemID], hints[l.StockItemID]
		if x.taken != nil { // taken: left as it was, another count took it first
			l.Overtaken = docNo("count", *x.taken)
		} else if m, ok := counted[l.StockItemID]; ok && l.Qty != nil && m.seq != x.seq {
			l.Overtaken = m.no
		}
		if l.Overtaken != "" {
			c.Overtaken++
		}
		if c.SeeBook {
			l.FirstQty = x.first
			if x.book != nil {
				b, p, mk, w := *x.book, x.pendingV, x.making, x.waiting
				l.Book, l.Pending, l.Making, l.Waiting = &b, &p, &mk, &w
			} else if c.Status == "counting" {
				// not written yet: the book of now, for who counts with it,
				// what orders not made yet hold of it now and wastes waiting
				b := levels[l.StockItemID].Avail()
				l.Book = &b
				if p := pendingNow[l.StockItemID]; p.qty != 0 {
					l.Pending, l.Making = &p.qty, &p.making
				}
				if w := waitingNow[l.StockItemID]; w != 0 {
					l.Waiting = &w
				}
			}
			// a line another count got to first comes to nothing: no
			// difference, no amount (taken, it is stored as 0)
			if l.Qty != nil && x.book != nil && l.Overtaken == "" {
				expected := countSnap{book: *x.book, pending: x.pendingV, waiting: x.waiting}.expected()
				diff := *l.Qty - expected
				amt := levels[l.StockItemID].Worth(diff)
				if x.diff != nil { // taken: as it was taken
					diff, amt = *x.diff, *x.amount
				}
				l.Diff = &diff
				if expected != 0 {
					pct := stock.MulDiv(diff, 1000, abs64(expected))
					l.Pct = &pct
				}
				l.Over = lim.over(diff, expected, amt)
				if l.Over {
					c.Over++
				}
				if costs {
					l.Amount = &amt
				}
			}
		}
		c.Lines = append(c.Lines, l)
	}
	if err := countPlaces(ctx, q, u, c); err != nil {
		return nil, err
	}
	// handed in: what it would come to, for who checks it and may see costs
	if costs && c.SeeBook && c.Status == "submitted" {
		var loss, gain int64
		for _, l := range c.Lines {
			if l.Amount != nil && *l.Amount < 0 {
				loss += *l.Amount
			} else if l.Amount != nil {
				gain += *l.Amount
			}
		}
		c.Loss, c.Gain = &loss, &gain
	}
	return c, nil
}

// unitsAndCodes are the packing units and barcodes of stock items.
func unitsAndCodes(ctx context.Context, q Querier, ids []int64) (map[int64][]StockUnit, map[int64][]string, error) {
	units, codes := map[int64][]StockUnit{}, map[int64][]string{}
	if err := rowsEach(ctx, q, `SELECT stock_item_id, id, name, factor, COALESCE(b.code, '') FROM stock_units u
		LEFT JOIN LATERAL (SELECT code FROM stock_barcodes WHERE unit_id = u.id ORDER BY id LIMIT 1) b ON true
		WHERE stock_item_id = ANY($1) ORDER BY stock_item_id, factor DESC, id`, []any{ids}, func(r pgx.Rows) error {
		var item int64
		var x StockUnit
		if err := r.Scan(&item, &x.ID, &x.Name, &x.Factor, &x.Barcode); err != nil {
			return err
		}
		units[item] = append(units[item], x)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	err := rowsEach(ctx, q, `SELECT stock_item_id, code FROM stock_barcodes WHERE stock_item_id = ANY($1) AND unit_id IS NULL ORDER BY id`,
		[]any{ids}, func(r pgx.Rows) error {
			var item int64
			var code string
			if err := r.Scan(&item, &code); err != nil {
				return err
			}
			codes[item] = append(codes[item], code)
			return nil
		})
	return units, codes, err
}

type CountLineInput struct {
	// Qty: what was counted, in thousandths of the base unit; nil clears it
	Qty   *int64 `json:"qty"`
	Typed string `json:"typed"`
	// PlaceID: of a stock item kept in several places, the place counted (G4)
	PlaceID *int64 `json:"place_id"`
	// Ago: how many milliseconds before it was sent it was written (no
	// network, G3); nil or within a minute: now
	Ago *int64 `json:"ago"`
}

// blindCounted are the store's stock items on a blind count being counted
// (27.17): their quantities do not show in 查库存, the overview or an item's
// batches until it is handed in, or a blind count is no blind count. Who
// checks counts (管理库存, in the back office) sees them.
func blindCounted(ctx context.Context, q Querier, u *User, branchID int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if canManageStock(u, branchID) {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT DISTINCT l.stock_item_id FROM stock_count_lines l JOIN stock_docs d ON d.id = l.doc_id
		WHERE d.branch_id = $1 AND d.kind = 'count' AND d.status = 'counting' AND d.blind`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		out[id] = true
		return nil
	})
	return out, err
}

// countMark is how often counts changed a book (count_seq) and the number
// of the last one that did (KC9, 27.17).
type countMark struct {
	seq int64
	doc *int64
	no  string
}

// countMarks are the count marks of the store's books of stock items; a
// book never counted has none (seq 0).
func countMarks(ctx context.Context, q Querier, branchID int64, itemIDs []int64) (map[int64]countMark, error) {
	out := map[int64]countMark{}
	err := rowsEach(ctx, q, `SELECT v.stock_item_id, v.count_seq, v.count_doc, d.seq FROM stock_levels v
		LEFT JOIN stock_docs d ON d.id = v.count_doc WHERE v.branch_id = $1 AND v.stock_item_id = ANY($2)`,
		[]any{branchID, itemIDs}, func(r pgx.Rows) error {
			var item int64
			var m countMark
			var seq *int
			if err := r.Scan(&item, &m.seq, &m.doc, &seq); err != nil {
				return err
			}
			if seq != nil {
				m.no = docNo("count", *seq)
			}
			out[item] = m
			return nil
		})
	return out, err
}

// CountLine writes down what was counted of a line: with it the book of
// this moment and what orders not made yet hold.
func (a *App) CountLine(ctx context.Context, u *User, branchID, docID, itemID int64, in CountLineInput, actor Actor) (*StockCount, error) {
	in.Typed = strings.TrimSpace(in.Typed)
	if in.Qty != nil && (*in.Qty < 0 || *in.Qty > stockQtyMax) || utf8.RuneCountInString(in.Typed) > 120 {
		return nil, ErrValidation("a count is a quantity from 0")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var created time.Time
		var submitted, recountAt *time.Time
		err := tx.QueryRow(ctx, `SELECT status, created_at, submitted_at, recount_at FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='count'
			FOR UPDATE`, docID, branchID).Scan(&status, &created, &submitted, &recountAt)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "counting" {
			return Err(http.StatusConflict, "COUNT_CLOSED", "the count was handed in")
		}
		var recount bool
		if err := tx.QueryRow(ctx, `SELECT recount FROM stock_count_lines WHERE doc_id=$1 AND stock_item_id=$2`, docID, itemID).
			Scan(&recount); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// asked again: only those lines are counted again
		if submitted != nil && !recount {
			return Err(http.StatusConflict, "COUNT_CLOSED", "only the lines asked again are counted now")
		}
		// written with no network: not before the count was begun, nor a
		// line asked again before it was asked (G3)
		since := created
		if recount && recountAt != nil {
			since = *recountAt
		}
		return writeLine(ctx, tx, branchID, docID, itemID, in, since, actor)
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// SubmitCount hands a count in. With 交了就生效 and no line over the line,
// it is taken at once.
func (a *App) SubmitCount(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*StockCount, error) {
	var auto bool
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status, auto_post FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='count' FOR UPDATE`,
			docID, branchID).Scan(&status, &auto)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "counting" {
			return Err(http.StatusConflict, "COUNT_CLOSED", "the count was handed in")
		}
		var counted, waiting int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE qty IS NOT NULL), count(*) FILTER (WHERE recount AND qty IS NULL)
			FROM stock_count_lines WHERE doc_id=$1`, docID).Scan(&counted, &waiting); err != nil {
			return err
		}
		if counted == 0 || waiting > 0 {
			return Err(http.StatusUnprocessableEntity, "COUNT_UNFINISHED", "count the lines first")
		}
		var name string
		var seq int
		if err := tx.QueryRow(ctx, `UPDATE stock_docs SET status='submitted', submitted_at=now(), submitted_by=$2 WHERE id=$1
			RETURNING name, seq`, docID, moveUser(actor)).Scan(&name, &seq); err != nil {
			return err
		}
		// handed in: the checklist's 收档盘点 of this sheet is done
		return tickStockMarks(ctx, tx, branchID, "count", name, "", docID, docNo("count", seq), actor)
	})
	if err != nil {
		return nil, err
	}
	c, err := a.StockCountOne(ctx, nil, branchID, docID)
	if err != nil {
		return nil, err
	}
	// a line another count took first waits for who checks it (KC9)
	if auto && c.Over == 0 && c.Overtaken == 0 {
		return a.postCount(ctx, u, branchID, docID, actor)
	}
	// who checks counts hears of it
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		who, err := stockPeople(ctx, tx, branchID, PermInventoryManage)
		if err != nil {
			return err
		}
		who = slices.DeleteFunc(who, func(id int64) bool { return id == actor.ID })
		return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.count", BodyKey: "sys.push.kc.count_body",
			Args: []string{"no", c.No, "name", c.Name}, Tag: fmt.Sprintf("stock-count-%d", docID), URL: "/merchant/stock/count"})
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// RecountCount asks for lines to be counted again (复盘, blind too), by
// someone or by whoever; the first count of each is kept.
func (a *App) RecountCount(ctx context.Context, u *User, branchID, docID int64, itemIDs []int64, by *int64, actor Actor) (*StockCount, error) {
	if len(itemIDs) == 0 || len(itemIDs) > countRecountMax {
		return nil, ErrValidation("choose the lines to count again")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='count' FOR UPDATE`, docID, branchID).
			Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "submitted" {
			return Err(http.StatusConflict, "COUNT_NOT_WAITING", "only a count handed in is counted again")
		}
		if by != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE user_id=$1 AND branch_id=$2)`, *by, branchID).
				Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("no such person in the store")
			}
		}
		// only the lines named now: those asked again the last time were
		// looked at since, and are not open to be changed once more
		// (review 5b80f72 B08-1)
		if _, err := tx.Exec(ctx, `UPDATE stock_count_lines SET recount=false, recount_by=NULL WHERE doc_id=$1 AND recount`, docID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_count_lines SET recount=true, recount_by=$3, first_qty=COALESCE(first_qty, qty),
			qty=NULL, typed='', counted_at=NULL, counted_by=NULL, book=NULL, pending=0, count_seq=NULL, waiting=0, making=0,
			written_at=NULL, late=false
			WHERE doc_id=$1 AND stock_item_id = ANY($2) AND qty IS NOT NULL`, docID, itemIDs, by)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != int64(len(itemIDs)) {
			return ErrValidation("only counted lines of the count are counted again")
		}
		// kept in several places: each counted again (G4)
		if _, err := tx.Exec(ctx, `UPDATE stock_count_parts SET qty=NULL, typed='', counted_at=NULL, counted_by=NULL, written_at=NULL,
			late=false WHERE doc_id=$1 AND stock_item_id = ANY($2)`, docID, itemIDs); err != nil {
			return err
		}
		var seq int
		var name string
		if err := tx.QueryRow(ctx, `UPDATE stock_docs SET status='counting', recount_at=now() WHERE id=$1 RETURNING seq, name`, docID).Scan(&seq, &name); err != nil {
			return err
		}
		// the one asked counts them again on the workbench
		if by == nil || *by == actor.ID {
			return nil
		}
		return pushStock(ctx, tx, []int64{*by}, PushMessage{TitleKey: "sys.push.kc.recount", BodyKey: "sys.push.kc.recount_body",
			Args: []string{"n", fmt.Sprint(len(itemIDs)), "no", docNo("count", seq), "name", name},
			Tag:  fmt.Sprintf("stock-count-%d", docID), URL: "/work?tab=me"})
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// PostCount takes a count handed in (生效).
func (a *App) PostCount(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*StockCount, error) {
	return a.postCount(ctx, u, branchID, docID, actor)
}

// postCount: every counted line's difference is one move (KC9): 盘亏 out
// at the average cost of now (KC4), 盘盈 in at what it is worth now (the
// average, or the last price when the book is not above zero), a book
// below zero made good as goods coming in are.
func (a *App) postCount(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*StockCount, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var seq int
		err := tx.QueryRow(ctx, `SELECT status, seq FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='count' FOR UPDATE`, docID, branchID).
			Scan(&status, &seq)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "submitted" {
			return Err(http.StatusConflict, "COUNT_NOT_WAITING", "only a count handed in is taken")
		}
		type line struct {
			id, item, diff, seq int64
		}
		var lines []line
		// what was counted − what there should have been (KC9, 27.18)
		if err := rowsEach(ctx, tx, `SELECT id, stock_item_id, qty - book - pending + waiting, COALESCE(count_seq, 0) FROM stock_count_lines
			WHERE doc_id=$1 AND qty IS NOT NULL ORDER BY sort, id`, []any{docID}, func(r pgx.Rows) error {
			var l line
			err := r.Scan(&l.id, &l.item, &l.diff, &l.seq)
			lines = append(lines, l)
			return err
		}); err != nil {
			return err
		}
		ids := make([]int64, len(lines))
		for i, l := range lines {
			ids[i] = l.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		// the books locked: which another count changed since a line was written
		marks, err := countMarks(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		user, no := moveUser(actor), docNo("count", seq)
		var total int64
		for _, l := range lines {
			// another count taken since this line was written changed its
			// book: what this line found short (or over) is in the book
			// already, taken again it would be twice (KC9). Left as it is.
			if m := marks[l.item]; m.seq != l.seq {
				if _, err := tx.Exec(ctx, `UPDATE stock_count_lines SET diff=0, amount=0, overtaken_by=$2 WHERE id=$1`, l.id, m.doc); err != nil {
					return err
				}
				continue
			}
			lv := levels[l.item]
			var amt, adj int64
			doc := docID
			switch {
			case l.diff < 0:
				var out int64
				lv.Level, out = stock.Out(lv.Level, -l.diff)
				amt = -out
				err = postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "count_loss", qty: l.diff, amount: amt,
					docID: &doc, userID: user, note: no, idem: fmt.Sprintf("count:%d", l.id)})
			case l.diff > 0:
				amt = lv.Worth(l.diff)
				lv.Level, adj = stock.In(lv.Level, l.diff, amt, false)
				err = postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "count_gain", qty: l.diff, amount: amt,
					docID: &doc, userID: user, note: no, idem: fmt.Sprintf("count:%d", l.id)})
				if err == nil && adj != 0 {
					err = postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "cost_adjust", amount: adj,
						docID: &doc, userID: user, note: no, idem: fmt.Sprintf("count:%d:adj", l.id)})
				}
			}
			if err != nil {
				return err
			}
			levels[l.item] = lv
			total += amt
			if _, err := tx.Exec(ctx, `UPDATE stock_count_lines SET diff=$2, amount=$3 WHERE id=$1`, l.id, l.diff, amt); err != nil {
				return err
			}
			// the book counted: a line of another count written before now is overtaken
			if l.diff != 0 {
				if _, err := tx.Exec(ctx, `UPDATE stock_levels SET count_seq = count_seq + 1, count_doc = $3
					WHERE branch_id = $1 AND stock_item_id = $2`, branchID, l.item, docID); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='posted', posted_at=now(), posted_by=$2, total=$3 WHERE id=$1`,
			docID, moveUser(actor), total); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// VoidCount drops a count not taken: by who checks counts, or, while it is
// counted, by who began it.
func (a *App) VoidCount(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*StockCount, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var by *int64
		err := tx.QueryRow(ctx, `SELECT status, created_by FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='count' FOR UPDATE`,
			docID, branchID).Scan(&status, &by)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "counting" && status != "submitted" {
			return Err(http.StatusConflict, "COUNT_CLOSED", "the count was taken or dropped already")
		}
		mine := u != nil && by != nil && *by == u.ID && status == "counting"
		if !canManageStock(u, branchID) && !mine {
			return errStockForbidden
		}
		_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now(), voided_by=$2 WHERE id=$1`, docID, nullID(actor.ID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

var errStockForbidden = Err(http.StatusForbidden, "FORBIDDEN", "you may not do this")

// ---- ABC (§10) ----

// StockABC is what the store took out of each stock item in the last 30
// days (sold, net of what came back, and the waste of voids): the items
// worth the first 80% of it are A (count them every day), the next 15% B,
// the rest C.
type StockABCRow struct {
	StockItemID int64  `json:"stock_item_id"`
	Class       string `json:"class"`
	Amount      *int64 `json:"amount,omitempty"`
}

func (a *App) StockABC(ctx context.Context, u *User, branchID int64) ([]StockABCRow, error) {
	costs := canCost(u, branchID)
	rs, err := stockABC(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := make([]StockABCRow, len(rs))
	for i, x := range rs {
		out[i] = StockABCRow{StockItemID: x.id, Class: x.class}
		if costs {
			amt := x.amt
			out[i].Amount = &amt
		}
	}
	return out, nil
}

type abcRow struct {
	id, amt int64
	class   string
}

func stockABC(ctx context.Context, q Querier, branchID int64) ([]abcRow, error) {
	var rs []abcRow
	var total int64
	err := rowsEach(ctx, q, `SELECT s.id, COALESCE(-m.amount, 0) AS out
		FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id AND b.id = $1
		LEFT JOIN (SELECT stock_item_id, sum(amount) AS amount FROM stock_moves WHERE branch_id=$1
			AND kind IN ('sale', 'sale_back', 'void_waste', 'fail_waste') AND created_at > now() - interval '30 days'
			GROUP BY stock_item_id) m ON m.stock_item_id = s.id
		WHERE NOT s.archived AND NOT (s.class = 'semi' AND s.semi_mode = 'expand') ORDER BY out DESC, s.id`, []any{branchID},
		func(r pgx.Rows) error {
			var x abcRow
			if err := r.Scan(&x.id, &x.amt); err != nil {
				return err
			}
			if x.amt > 0 {
				total += x.amt
			}
			rs = append(rs, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	var before int64
	for i, x := range rs {
		class := "C"
		if x.amt > 0 && total > 0 {
			// by where the item starts: the one that crosses 80% is still A
			switch {
			case before*100 < 80*total:
				class = "A"
			case before*100 < 95*total:
				class = "B"
			}
			before += x.amt
		}
		rs[i].class = class
	}
	return rs, nil
}
