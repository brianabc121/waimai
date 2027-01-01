package app

// 店铺拼单码 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31, Q13): one code a
// brand, on a poster "扫码一起点" and under its receipts when the store turns
// that on. Scanned, the store's page (?start=<code>) opens with 发起拼单: a
// customer's group order in no group (FX1), started as on the page. A new
// code puts the old one out; the desk sees what the code brought in the last
// 30 days. Nothing here touches money.

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

// runCodeDays: the desk's counts are of so many days
const runCodeDays = 30

var errRunCodeNotFound = ErrD(http.StatusNotFound, "RUN_CODE_NOT_FOUND", "this code was changed, or its store no longer takes orders", nil)

// RunCode is a brand's 店铺拼单码 as its desk sees it.
type RunCode struct {
	BrandID int64  `json:"brand_id"`
	Brand   string `json:"brand"`
	Code    string `json:"code"`
	// Receipt: printed under the brand's receipts
	Receipt bool   `json:"receipt"`
	Slug    string `json:"slug"`
	StoreNo int    `json:"store_no"`
	Logo    string `json:"logo,omitempty"`
	// the last 30 days: scans, group orders started from it, and those ordered
	Scans  int `json:"scans"`
	Starts int `json:"starts"`
	Orders int `json:"orders"`
}

// RunCodes are the store's codes, one a brand that takes orders online (a
// code is made the first time it is asked for), of the brands the reader may
// run groups of.
func (a *App) RunCodes(ctx context.Context, branchID int64, u *User) ([]*RunCode, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND status='active' AND delivery ORDER BY is_main DESC, sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := []*RunCode{}
	for _, id := range ids {
		if groupMayUse(u, branchID, id) != nil {
			continue
		}
		if err := a.makeRunCode(ctx, id, false); err != nil {
			return nil, err
		}
		c, err := a.runCodeOf(ctx, branchID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// makeRunCode gives the brand a code: a first one, or (anew) one that puts
// the old one out.
func (a *App) makeRunCode(ctx context.Context, brandID int64, anew bool) error {
	for tries := 0; ; tries++ {
		q := `UPDATE brands SET run_code=$2 WHERE id=$1 AND run_code IS NULL`
		if anew {
			q = `UPDATE brands SET run_code=$2 WHERE id=$1`
		}
		_, err := a.DB.Exec(ctx, q, brandID, newGoCode())
		if err == nil || !isUnique(err, "brands_run_code") || tries >= 5 {
			return err
		}
	}
}

// runCodeOf is one brand's code as the desk reads it.
func (a *App) runCodeOf(ctx context.Context, branchID, brandID int64) (*RunCode, error) {
	c := &RunCode{BrandID: brandID}
	err := a.DB.QueryRow(ctx, `SELECT br.name, br.run_code, br.run_code_receipt, br.slug, br.store_no, COALESCE(NULLIF(br.logo_url, ''), b.logo_url),
			(SELECT coalesce(sum(scans), 0)::int FROM group_run_code_days d WHERE d.brand_id=br.id AND d.day > current_date - $3::int),
			(SELECT count(*)::int FROM group_carts g WHERE g.brand_id=br.id AND g.from_code AND g.created_at > now() - make_interval(days => $3)),
			(SELECT count(*)::int FROM group_carts g WHERE g.brand_id=br.id AND g.from_code AND g.created_at > now() - make_interval(days => $3)
				AND g.order_id IS NOT NULL)
		FROM brands br JOIN branches b ON b.id=br.branch_id WHERE br.id=$2 AND br.branch_id=$1`, branchID, brandID, runCodeDays).Scan(
		&c.Brand, &c.Code, &c.Receipt, &c.Slug, &c.StoreNo, &c.Logo, &c.Scans, &c.Starts, &c.Orders)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return c, err
}

// runCodeBrand is the store's brand a desk acts on, when the reader may.
func runCodeBrand(ctx context.Context, q Querier, branchID int64, u *User, brandID int64) (*Brand, error) {
	br, err := loadBrand(ctx, q, branchID, brandID)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	if br.Status != "active" || !br.Delivery {
		return nil, ErrNotFound
	}
	return br, nil
}

// ResetRunCode gives the brand a new code; the old posters and receipts open
// the store's page with nothing more (换一个码).
func (a *App) ResetRunCode(ctx context.Context, branchID int64, u *User, brandID int64) (*RunCode, error) {
	br, err := runCodeBrand(ctx, a.DB, branchID, u, brandID)
	if err != nil {
		return nil, err
	}
	if err := a.makeRunCode(ctx, br.ID, true); err != nil {
		return nil, err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.code_reset", map[string]any{"brand_id": br.ID})
	}); err != nil {
		return nil, err
	}
	return a.runCodeOf(ctx, branchID, br.ID)
}

// SetRunCodeReceipt prints the brand's code under its receipts, or stops.
func (a *App) SetRunCodeReceipt(ctx context.Context, branchID int64, u *User, brandID int64, on bool) (*RunCode, error) {
	br, err := runCodeBrand(ctx, a.DB, branchID, u, brandID)
	if err != nil {
		return nil, err
	}
	if err := a.makeRunCode(ctx, br.ID, false); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE brands SET run_code_receipt=$2 WHERE id=$1`, br.ID, on); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.code_receipt", map[string]any{"brand_id": br.ID, "on": on})
	})
	if err != nil {
		return nil, err
	}
	return a.runCodeOf(ctx, branchID, br.ID)
}

// RunCodeReceipt is the code a receipt of the brand prints: empty when the
// store does not print it.
func (a *App) RunCodeReceipt(ctx context.Context, branchID, brandID int64) (*RunCode, error) {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var on bool
	var code *string
	// 拼单 turned off, the receipt has no code of it (GJ5)
	if err := a.DB.QueryRow(ctx, `SELECT run_code_receipt AND feature_on(branch_id, 'group_runs'), run_code FROM brands WHERE id=$1`,
		br.ID).Scan(&on, &code); err != nil {
		return nil, err
	}
	if !on || code == nil || br.Status != "active" || !br.Delivery {
		return &RunCode{}, nil
	}
	return &RunCode{BrandID: br.ID, Brand: br.Name, Code: *code, Receipt: true, Slug: br.Slug, StoreNo: br.StoreNo}, nil
}

// RunCodeOpen is what a scanned code tells the store's page: whose it is.
type RunCodeOpen struct {
	BrandID int64  `json:"brand_id"`
	Slug    string `json:"slug"`
	StoreNo int    `json:"store_no"`
}

// ScanRunCode is a code scanned (the store's page opened with ?start=): it
// is counted for the desk (unless again: the same visit, back from signing
// in), and says whose it is. An old code, or one of a brand that no longer
// takes orders, is not found.
func (a *App) ScanRunCode(ctx context.Context, code string, again bool) (*RunCodeOpen, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) != 8 {
		return nil, errRunCodeNotFound
	}
	v := &RunCodeOpen{}
	if err := a.DB.QueryRow(ctx, `SELECT id, slug, store_no FROM brands WHERE run_code=$1 AND status='active' AND delivery`, code).Scan(
		&v.BrandID, &v.Slug, &v.StoreNo); err != nil {
		if isNoRows(err) {
			return nil, errRunCodeNotFound
		}
		return nil, err
	}
	if again {
		return v, nil
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO group_run_code_days (brand_id, day, scans) VALUES ($1, current_date, 1)
		ON CONFLICT (brand_id, day) DO UPDATE SET scans = group_run_code_days.scans + 1`, v.BrandID); err != nil {
		return nil, err
	}
	return v, nil
}

// fromRunCode marks a group order started on a store's page as the code's,
// when it came from the brand's code as it is now (an old one counts for
// nothing; the order starts all the same).
func fromRunCode(ctx context.Context, tx pgx.Tx, cartID int64, code string) error {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE group_carts g SET from_code = true FROM brands br
		WHERE g.id=$1 AND br.id=g.brand_id AND br.run_code=$2`, cartID, code)
	return err
}
