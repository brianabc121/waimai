package app

// A 商家拼单 sent to the brand's fan groups (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ10, SJ13): one of the groups' perks, of kind run. Its card reads the run
// as it is when opened: where and when, its deadline, the fee each, how many
// ordered. Like the coupons it is an offer (each group's day must have room,
// none at night); unlike them it cannot be scheduled, and it ends with the
// run: the store closes or calls off the run on the run's own page. The
// relays of §10.5 of docs/CUSTOMER_GROUP_DESIGN.md became these (Q8).

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// PerkRun is a run as its card in a group shows it.
type PerkRun struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Mode      string    `json:"mode"` // drop, pickup, own
	PlaceName string    `json:"place_name,omitempty"`
	ServeAt   time.Time `json:"serve_at"`
	ClosesAt  time.Time `json:"closes_at"`
	Fee       int64     `json:"fee"`
	MinOrder  int64     `json:"min_order"`
	Currency  string    `json:"currency"`
	Timezone  string    `json:"timezone"`
	Orders    int       `json:"orders"`
	// Counted: those that count for 成团 (GroupRun)
	Counted    int    `json:"counted"`
	MaxOrders  *int   `json:"max_orders,omitempty"`
	NeedOrders *int   `json:"need_orders,omitempty"`
	Pay        string `json:"pay"`
	Status     string `json:"status"` // open, closed, failed, cancelled, done
	Note       string `json:"note,omitempty"`
	// Pic: the first of its goods, else the store's logo (SJ9); Goods: what
	// it sells only, by name (none: all the store sells)
	Pic   string   `json:"pic,omitempty"`
	Goods []string `json:"goods,omitempty"`
	// MyRunNo: the reader's own order of it, by its number
	MyRunNo int `json:"my_run_no,omitempty"`
}

var errRunPerkEnds = Err(http.StatusConflict, "RUN_PERK_ENDS", "a group order ends on its own page: close it or call it off there")

// cleanRunPerk checks the run sent: the store's, of the groups' brand, still
// taking orders. The card's line in the lists is its words or its place.
func cleanRunPerk(ctx context.Context, q Querier, branchID int64, in *GroupPerkIn) error {
	in.Coupon, in.Poll, in.StartsIn = nil, nil, 0
	if in.RunID == 0 {
		return ErrValidation("pick the group order")
	}
	r, err := loadRun(ctx, q, in.RunID, false)
	if err != nil {
		return err
	}
	if r.branchID != branchID {
		return errRunNotFound
	}
	if r.brandID != in.BrandID {
		return ErrValidation("the group order is of another brand")
	}
	if !r.open(time.Now()) {
		return errRunClosed
	}
	in.runLast = cutText(strings.TrimSpace(firstNonEmpty(r.note, r.placeName)), 80)
	return nil
}

// perkRunView fills in a run's card. State: ok while it takes orders, gone
// when it has all the orders it takes, ended once it closed or was called off.
func (a *App) perkRunView(ctx context.Context, r groupReader, p *perkRow, v *PerkView, now time.Time) error {
	if p.runID == nil {
		v.State = "ended"
		return nil
	}
	pr, state, err := a.perkRunOf(ctx, p.branchID, p.brandID, *p.runID, r.CustomerID, r.Lang, now)
	if err != nil {
		return err
	}
	v.Run, v.Question = pr, p.question
	if state != "" {
		v.State = state
	}
	return nil
}

// perkRunOf is a run as its card shows it to a reader (customerID, 0 for
// none): in a fan group (SJ13) and in the plaza (GC7). state is "" while it
// takes orders, gone when it has all it takes, ended once it closed or was
// called off.
func (a *App) perkRunOf(ctx context.Context, branchID, brandID, runID, customerID int64, lang string, now time.Time) (*PerkRun, string, error) {
	run, err := a.GroupRunOf(ctx, branchID, runID)
	if err != nil {
		return nil, "", err
	}
	pr := &PerkRun{ID: run.ID, Code: run.Code, Mode: run.Mode, PlaceName: run.PlaceName, ServeAt: run.ServeAt, ClosesAt: run.ClosesAt,
		Fee: run.Fee, MinOrder: run.MinOrder, Currency: run.Currency, Timezone: run.Timezone, Orders: run.Orders,
		Counted:   run.Counted,
		MaxOrders: run.MaxOrders, NeedOrders: run.NeedOrders, Pay: run.Pay, Status: run.Status, Note: run.Note, Pic: run.Logo}
	var items []CardRef
	for _, it := range run.Items {
		pr.Goods = append(pr.Goods, it.Name)
		items = append(items, CardRef{K: "item", ID: it.ItemID, B: brandID})
	}
	if len(items) > 0 {
		cs, err := a.cardViewsAll(ctx, CardViewer{Kind: "store", BranchID: branchID}, items, lang)
		if err != nil {
			return nil, "", err
		}
		names := map[int64]string{}
		for _, c := range cs {
			if c.Name != "" {
				names[c.ID] = c.Name
			}
		}
		for i, it := range run.Items {
			if n := names[it.ItemID]; n != "" {
				pr.Goods[i] = n
			}
		}
		// the picture of the first of its goods that has one
		for _, it := range run.Items {
			for _, c := range cs {
				if c.ID == it.ItemID && c.Pic != "" && pr.Pic == run.Logo {
					pr.Pic = c.Pic
				}
			}
		}
	}
	if customerID != 0 {
		err := a.DB.QueryRow(ctx, `SELECT o.run_no FROM orders o WHERE o.group_run_id=$1 AND o.customer_id=$2 AND `+runLive+`
			ORDER BY o.id DESC LIMIT 1`, run.ID, customerID).Scan(&pr.MyRunNo)
		if err != nil && !isNoRows(err) {
			return nil, "", err
		}
	}
	switch {
	case run.Status != "open" || !run.ClosesAt.After(now):
		return pr, "ended", nil
	case run.MaxOrders != nil && run.Orders >= *run.MaxOrders:
		return pr, "gone", nil
	}
	return pr, "", nil
}

// notifyRunGroups tells the groups a run was sent to that its card changed:
// it closed, was called off, or is for a later time. Once it takes no more
// orders its perks end with it: the groups' pages list it no more.
func notifyRunGroups(ctx context.Context, tx pgx.Tx, r *runRow) error {
	if r.status != "open" {
		if _, err := tx.Exec(ctx, `UPDATE group_perks SET status='ended' WHERE run_id=$1 AND kind='run' AND status='active'`, r.id); err != nil {
			return err
		}
	}
	var groups []int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT g), '{}') FROM group_perks p, unnest(p.group_ids) g
		WHERE p.run_id=$1 AND p.kind='run'`, r.id).Scan(&groups); err != nil {
		return err
	}
	for _, g := range groups {
		if err := notify(ctx, tx, Event{GroupID: g, GroupBranch: r.branchID}); err != nil {
			return err
		}
	}
	return nil
}
