package app

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// 竞价推广 第三批下之三 (docs/MALL_ADS_DESIGN.md §18.7): a head office brand's
// plan. One plan a head office brand (TG16), the head office's (TG14: the
// boss changes it, those who read its bills read it and may stop it): its
// cards are the brand's outlets, the nearest that delivers (TG8, the mall
// shows one card a brand), each click kept at its outlet. The 推广金 is the
// merchant's one book whichever store pays in. The head office's pages are
// served through one of its stores (HQFeeStore, as its 平台服务费 is): a new
// plan's store, whose day its budget keeps and whose currency it is in; the
// estimate's city and the search's goods are that store's.

// HQTgPlans is the head office's 推广计划 page: its head office brands, each
// with its plan, brand_id the head office brand's; today's numbers are
// those of the stores the person looks after (hqTgScope).
func (a *App) HQTgPlans(ctx context.Context, sc *HQScope, office int64) (*TgPlansPage, error) {
	b, err := a.hqTgStore(ctx, sc, office)
	if err != nil {
		return nil, err
	}
	return a.tgPlansPage(ctx, b, hqTgScope(sc))
}

// SaveHQTgPlan opens or changes a head office brand's plan (the boss's).
func (a *App) SaveHQTgPlan(ctx context.Context, user *User, sc *HQScope, office, chainID int64, in TgPlanInput) (*TgPlansPage, error) {
	b, err := a.hqTgStore(ctx, sc, office)
	if err != nil {
		return nil, err
	}
	if err := a.saveTgPlan(ctx, user, b, tgPlanOf{chain: chainID}, in); err != nil {
		return nil, err
	}
	return a.tgPlansPage(ctx, b, hqTgScope(sc))
}

// hqTgScope is what a head office person reads of the clicks: every
// store's, or those of the stores they look after, as its 平台服务费 is
// read (HQFeeLines; review bea0966 B50a-14).
func hqTgScope(sc *HQScope) *tgScope {
	return &tgScope{merchant: sc.MerchantID, some: !sc.All, only: sc.Branches}
}

// StopHQTgPlan turns a head office brand's plan off: anyone who reads the
// head office's 竞价推广 of every store of the brand may, as a store's
// manager may (TG14). One who looks after some of them may not: it would
// stop at the others too. A store that closed or a brand a store took down
// shows no card, and is no other (review 1184f67 B50a-3).
func (a *App) StopHQTgPlan(ctx context.Context, user *User, sc *HQScope, office, chainID int64) (*TgPlansPage, error) {
	b, err := a.hqTgStore(ctx, sc, office)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if !sc.All {
			var others bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands br JOIN branches b ON b.id = br.branch_id
				WHERE br.chain_brand_id = $1 AND br.status = 'active' AND b.deleted_at IS NULL AND NOT br.branch_id = ANY($2))`,
				chainID, append([]int64{}, sc.Branches...)).Scan(&others); err != nil {
				return err
			}
			if others {
				return Err(http.StatusForbidden, "FORBIDDEN", "only those who look after every store of the brand may stop it: it would stop at the others too")
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE tg_plans SET active = false, updated_by = $3, updated_at = now()
			WHERE chain_brand_id = $1 AND merchant_id = $2 AND channel = 'mall'`, chainID, sc.MerchantID, user.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return hqLog(ctx, tx, sc.MerchantID, user.ID, "tg.plan_stopped", map[string]any{"chain_brand": chainID})
	})
	if err != nil {
		return nil, err
	}
	return a.tgPlansPage(ctx, b, hqTgScope(sc))
}

// HQTgEstimate is a head office brand's estimate.
func (a *App) HQTgEstimate(ctx context.Context, sc *HQScope, office, chainID int64, in TgPlanInput) (*TgEstimate, error) {
	b, err := a.hqTgStore(ctx, sc, office)
	if err != nil {
		return nil, err
	}
	page, err := a.tgPlansPage(ctx, b, hqTgScope(sc))
	if err != nil {
		return nil, err
	}
	return a.tgEstimate(ctx, b, page, chainID, in)
}

// HQTgClicks is the clicks of the head office brands, at every outlet (the
// store on each): of one of them, of a day, paid for or not.
func (a *App) HQTgClicks(ctx context.Context, sc *HQScope, chainID int64, day, paid string, before int64) (*TgClickList, error) {
	return a.tgClicksOf(ctx, *hqTgScope(sc), chainID, day, paid, before)
}

// AppealHQTgClick is the head office's appeal of a paid click of one of
// its head office brands.
func (a *App) AppealHQTgClick(ctx context.Context, user *User, sc *HQScope, clickID int64, note, idemKey string) (*TgClick, error) {
	return a.appealTgClick(ctx, user, *hqTgScope(sc), clickID, note, idemKey)
}

// HQTgData is the head office brands' data, in the days of the store the
// page is served through.
func (a *App) HQTgData(ctx context.Context, sc *HQScope, office, chainID int64, from, to, by, channel string) (*TgData, error) {
	b, err := a.hqTgStore(ctx, sc, office)
	if err != nil {
		return nil, err
	}
	return a.tgData(ctx, *hqTgScope(sc), b, chainID, from, to, by, channel)
}

// HQTgBill is the head office brands' bill of a month.
func (a *App) HQTgBill(ctx context.Context, sc *HQScope, office int64, month string) (*TgBill, error) {
	b, err := a.hqTgStore(ctx, sc, office)
	if err != nil {
		return nil, err
	}
	return a.tgBill(ctx, *hqTgScope(sc), b, month)
}

// hqTgStore is the store the head office's 竞价推广 is served through, the
// merchant's.
func (a *App) hqTgStore(ctx context.Context, sc *HQScope, office int64) (*Branch, error) {
	b, err := a.BranchByID(ctx, office)
	if err != nil {
		return nil, err
	}
	if b.MerchantID != sc.MerchantID {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "not found")
	}
	return b, nil
}
