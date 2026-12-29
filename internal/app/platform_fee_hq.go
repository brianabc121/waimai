package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The head office's 平台服务费 page (docs/PLATFORM_FEE_DESIGN.md §4.6,
// §13.4). A merchant's fee books are one for all its stores, so the head
// office reads what any of its stores reads and pays the same way; only the
// lines differ: the fees of every store in reach, each with its store.

// HQFeeStore is the store the head office's fee pages are served through:
// the first of those in reach, one that is not closed when there is one.
// What it reads of the books is the merchant's whichever store it is; a
// payment sent in from the head office names it.
func (a *App) HQFeeStore(ctx context.Context, sc *HQScope) (int64, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT b.id FROM branches b WHERE b.merchant_id = $1 AND b.id = ANY($2)
		ORDER BY b.deleted_at IS NOT NULL, b.id LIMIT 1`, sc.MerchantID, sc.Branches).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// HQFeeLines lists the lines of the merchant's fee book for its head
// office: the fees of the orders of every store in reach (or of one of
// them, f.BranchID), and everything else of the book. Days are in the time
// zone of the store the page is served through (office, HQFeeStore), which
// is the one its summary gives.
func (a *App) HQFeeLines(ctx context.Context, sc *HQScope, office int64, f FeeLineFilter) (*FeeLineList, error) {
	if f.BranchID != 0 && !sc.Has(f.BranchID) {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "not found")
	}
	b, err := a.BranchByID(ctx, office)
	if err != nil {
		return nil, err
	}
	f.MerchantID, f.Branches, f.tz = sc.MerchantID, nil, b.Timezone
	if f.BranchID == 0 && !sc.All {
		f.Branches = slices.Clone(sc.Branches)
	}
	l, err := a.feeLines(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range l.Lines {
		l.Lines[i].MerchantName = "" // the head office's own
	}
	return l, nil
}

// FeeBookZone is the zone a merchant's fee book counts its days in: what
// the platform's files of one merchant write their times in.
func (a *App) FeeBookZone(ctx context.Context, merchantID int64) string {
	tz := "UTC"
	if err := a.DB.QueryRow(ctx, `SELECT `+feeBookZone("$1::bigint"), merchantID).Scan(&tz); err != nil {
		return "UTC"
	}
	return tz
}

// FeeLinkRates is what the store's 店铺链接 page, and the last step of
// opening a store, say of the platform's fee (docs/PLATFORM_FEE_DESIGN.md
// §4.6): what an order of the kind the store takes is charged now by where
// it is placed. The numbers are the rates', never an amount worked out.
type FeeLinkRates struct {
	Kind string `json:"kind"` // goods, service, parcel: the kind told
	Mall int    `json:"mall_bp"`
	Web  int    `json:"web_bp"`
	// Own is the highest rate of the orders the store's own people enter
	// (staff, tables, walk-ins): 0 unless the platform set one.
	Own int `json:"own_bp"`
	// FreeUntil: when neither the mall's orders nor the store link's are
	// charged now (a country made free to win its first stores, or the
	// merchant's own 0% for a while), the first moment a rate saved
	// already charges one of them: a rate to come, or the own one running
	// out. None: no such rate is saved yet. The last step of opening a
	// store says it with "free" (docs/PLATFORM_FEE_DESIGN.md §4.13).
	FreeUntil *time.Time `json:"free_until,omitempty"`
}

// feeKindOf is the kind of order a store's fee is told for: goods when it
// sells goods, else parcels, else services.
func feeKindOf(b *Branch) string {
	switch {
	case b.SellsGoods():
		return "goods"
	case b.SellsParcel():
		return "parcel"
	case b.SellsServices():
		return "service"
	}
	return "goods"
}

func feeLinkRates(ctx context.Context, q Querier, merchantID int64, country, kind string) (*FeeLinkRates, error) {
	out := &FeeLinkRates{Kind: kind}
	err := q.QueryRow(ctx, `SELECT COALESCE(max(r.rate_bp) FILTER (WHERE s.source = 'mall'), 0),
			COALESCE(max(r.rate_bp) FILTER (WHERE s.source = 'web'), 0),
			COALESCE(max(r.rate_bp) FILTER (WHERE s.source IN ('staff', 'dine_in', 'walk_in')), 0)
		FROM unnest(ARRAY['mall', 'web', 'staff', 'dine_in', 'walk_in']) s(source)
			LEFT JOIN LATERAL fee_rate_at($1, $2, $3, s.source, now()) r ON true`, merchantID, country, kind).Scan(&out.Mall, &out.Web, &out.Own)
	if err != nil || out.Mall != 0 || out.Web != 0 {
		return out, err
	}
	// free now: when it stops being, by the moments a rate saved for here
	// begins or the merchant's own runs out, the first one that charges a
	// mall or a store link order (fee_rate_at, the same rate an order
	// placed then takes)
	err = q.QueryRow(ctx, `SELECT min(c.at) FROM (
			SELECT x.starts_at AS at, x.source FROM fee_rates x
				WHERE x.kind = $3 AND x.source IN ('mall', 'web') AND x.cancelled_at IS NULL AND x.starts_at > now()
					AND (x.scope = 'default' OR (x.scope = 'country' AND x.country = upper($2))
						OR (x.scope = 'merchant' AND x.merchant_id = $1))
			UNION SELECT x.ends_at, x.source FROM fee_rates x
				WHERE x.kind = $3 AND x.source IN ('mall', 'web') AND x.cancelled_at IS NULL AND x.ends_at > now()
					AND x.scope = 'merchant' AND x.merchant_id = $1) c
			CROSS JOIN LATERAL fee_rate_at($1, $2, $3, c.source, c.at) r
		WHERE r.rate_bp > 0`, merchantID, country, kind).Scan(&out.FreeUntil)
	return out, err
}

// FeeLinkRates reads the rates for a store's orders.
func (a *App) FeeLinkRates(ctx context.Context, branchID int64) (*FeeLinkRates, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	var country string
	if err := a.DB.QueryRow(ctx, `SELECT country_code FROM branches WHERE id = $1`, branchID).Scan(&country); err != nil {
		return nil, err
	}
	return feeLinkRates(ctx, a.DB, b.MerchantID, country, feeKindOf(b))
}

// FeeSignupRates reads the rates a store opened now in a country, selling
// in these ways, would be charged: no merchant's own rate counts yet.
func (a *App) FeeSignupRates(ctx context.Context, country string, modes []string) (*FeeLinkRates, error) {
	return feeLinkRates(ctx, a.DB, 0, strings.ToUpper(strings.TrimSpace(country)), feeKindOf(&Branch{ServiceModes: modes}))
}
