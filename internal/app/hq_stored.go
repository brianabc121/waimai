package app

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// The head office's top-up offers (储值方案在总部, docs/CHAIN_DESIGN.md §9.2,
// §24.18; rule W52 of docs/BALANCE_CHECK.md).
//
// While a merchant's stores of a currency share one wallet (chain_wallet.go),
// a customer tops up by the head office's offer only: a stored_campaigns row
// of the merchant and the currency (merchant_id, no store), which every store
// of the currency shows and sells at its counter. Its tiers are one set, so a
// tier's limits count over every store (per customer, how many in all) and
// "first top-up only" means the first at any of the merchant's stores of the
// currency. A top-up still belongs to the store that took the money: its
// till, its reconciliation, its journal (the journal's store is the top-up's).
// The stores' own offers are paused when the wallets go together and cannot
// be started again while they are (errHQStored); while each store keeps its
// own wallet the head office's offers are not on anywhere.

var (
	errHQStored     = Err(http.StatusForbidden, "HQ_STORED", "the stores share one wallet: the head office sets the top-up offers")
	errHQStoredMode = Err(http.StatusConflict, "HQ_STORED_MODE", "the head office sets top-up offers only for a currency whose stores share one wallet")
	errStoredGone   = Err(http.StatusConflict, "STORED_CAMPAIGN_GONE", "this top-up offer is no longer on here: ask the customer to start a new top-up")
)

// storeWallet is the store's merchant and currency and whether its stores of
// the currency share one wallet (read without the wallet's lock: a top-up
// checks again when it is paid, ConfirmTopup).
func storeWallet(ctx context.Context, q Querier, branchID int64) (merchant int64, currency string, chain bool, err error) {
	err = q.QueryRow(ctx, `SELECT b.merchant_id, b.currency, COALESCE(mw.mode = 'chain', false) FROM branches b
		LEFT JOIN merchant_wallets mw ON mw.merchant_id = b.merchant_id AND mw.currency = b.currency WHERE b.id=$1`, branchID).
		Scan(&merchant, &currency, &chain)
	if isNoRows(err) {
		err = ErrNotFound
	}
	return
}

// storedTermsAt is when the stored value terms a store sells under were
// agreed to: the store's own, or its merchant's for the shared wallet.
func storedTermsAt(ctx context.Context, q Querier, branchID int64) (*time.Time, error) {
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT CASE WHEN mw.mode = 'chain' THEN mw.stored_terms_at ELSE b.stored_terms_at END
		FROM branches b LEFT JOIN merchant_wallets mw ON mw.merchant_id = b.merchant_id AND mw.currency = b.currency
		WHERE b.id=$1`, branchID).Scan(&at)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return at, err
}

// hqCampaignsWhere picks a merchant's head office offers of a currency.
const hqCampaignsWhere = `c.merchant_id=$1 AND c.currency=$2`

// ---- the head office's page (市场营销 → 储值方案) ----

// HQStoredStore is what one store sold of the head office's offers.
type HQStoredStore struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Paid     int64  `json:"paid"`
	Given    int64  `json:"given"`
}

// HQStoredCurrency is the offers of one currency of the merchant's stores.
type HQStoredCurrency struct {
	Currency string `json:"currency"`
	// Mode is the wallet's: the head office's offers are on only in "chain"
	Mode      string            `json:"mode"`
	Stores    int               `json:"stores"`
	Enabled   bool              `json:"enabled"` // stored value is on in the stores' country
	Cap       int64             `json:"cap"`
	TermsAt   *time.Time        `json:"terms_at"`
	Timezone  string            `json:"timezone"`
	Campaigns []*StoredCampaign `json:"campaigns"`
	ByStore   []HQStoredStore   `json:"by_store"`
}

// HQStored is the head office's top-up offers page.
type HQStored struct {
	Currencies []HQStoredCurrency `json:"currencies"`
}

func (a *App) HQStoredOf(ctx context.Context, s *HQScope) (*HQStored, error) {
	if !s.Can(PermHQPromos) {
		return nil, errHQForbidden
	}
	out := &HQStored{Currencies: []HQStoredCurrency{}}
	var curs []string
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT currency FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY currency`,
		[]any{s.MerchantID}, func(r pgx.Rows) error {
			var c string
			if err := r.Scan(&c); err != nil {
				return err
			}
			curs = append(curs, c)
			return nil
		}); err != nil {
		return nil, err
	}
	for _, cur := range curs {
		c, err := hqStoredCurrency(ctx, a.DB, s.MerchantID, cur)
		if err != nil {
			return nil, err
		}
		out.Currencies = append(out.Currencies, *c)
	}
	return out, nil
}

// firstStore is the merchant's first open store of a currency: the country
// whose stored value rules the head office's offers follow.
func firstStore(ctx context.Context, q Querier, merchantID int64, currency string) (*Branch, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM branches WHERE merchant_id=$1 AND currency=$2 AND deleted_at IS NULL ORDER BY id LIMIT 1`,
		merchantID, currency).Scan(&id)
	if isNoRows(err) {
		return nil, ErrValidation("none of the merchant's stores keeps this currency")
	} else if err != nil {
		return nil, err
	}
	return readBranch(ctx, q, id)
}

func hqStoredCurrency(ctx context.Context, q Querier, merchantID int64, currency string) (*HQStoredCurrency, error) {
	b, err := firstStore(ctx, q, merchantID, currency)
	if err != nil {
		return nil, err
	}
	c := &HQStoredCurrency{Currency: currency, Mode: "store", Timezone: b.Timezone, ByStore: []HQStoredStore{}}
	if c.Enabled, c.Cap, err = storedRules(ctx, q, b); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE((SELECT mode FROM merchant_wallets WHERE merchant_id=$1 AND currency=$2), 'store'),
			(SELECT stored_terms_at FROM merchant_wallets WHERE merchant_id=$1 AND currency=$2),
			(SELECT count(*) FROM branches WHERE merchant_id=$1 AND currency=$2 AND deleted_at IS NULL)::int`,
		merchantID, currency).Scan(&c.Mode, &c.TermsAt, &c.Stores); err != nil {
		return nil, err
	}
	if c.Campaigns, err = loadCampaigns(ctx, q, hqCampaignsWhere, merchantID, currency); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT b.id, b.name, count(t.id)::int, COALESCE(sum(t.pay), 0), COALESCE(sum(t.bonus), 0)
		FROM branches b JOIN topups t ON t.branch_id = b.id AND t.status = 'paid'
		JOIN stored_campaigns sc ON sc.id = t.campaign_id AND sc.merchant_id = $1 AND sc.currency = $2
		WHERE b.merchant_id = $1 GROUP BY b.id, b.name ORDER BY b.id`, []any{merchantID, currency}, func(r pgx.Rows) error {
		var x HQStoredStore
		if err := r.Scan(&x.BranchID, &x.Name, &x.Count, &x.Paid, &x.Given); err != nil {
			return err
		}
		c.ByStore = append(c.ByStore, x)
		return nil
	})
	return c, err
}

// hqStoredWritable checks the head office may write top-up offers of the
// currency: its role, every store in reach, the stores sharing one wallet,
// stored value on in their country.
func hqStoredWritable(ctx context.Context, q Querier, s *HQScope, currency string) (*Branch, error) {
	if s.ReadOnly || !s.Can(PermHQPromos) || !s.All {
		return nil, errHQForbidden
	}
	b, err := firstStore(ctx, q, s.MerchantID, currency)
	if err != nil {
		return nil, err
	}
	var chain bool
	if err := q.QueryRow(ctx, `SELECT COALESCE((SELECT mode = 'chain' FROM merchant_wallets WHERE merchant_id=$1 AND currency=$2), false)`,
		s.MerchantID, currency).Scan(&chain); err != nil {
		return nil, err
	}
	if !chain {
		return nil, errHQStoredMode
	}
	on, _, err := storedRules(ctx, q, b)
	if err != nil {
		return nil, err
	}
	if !on {
		return nil, errStoredOff()
	}
	return b, nil
}

// HQAcceptStoredTerms is the boss agreeing to the stored value terms for
// the shared wallet: the head office issues it, any store takes the money
// and any store pays it back.
func (a *App) HQAcceptStoredTerms(ctx context.Context, s *HQScope, by *User, currency string) error {
	if s.Role != "boss" {
		return errHQForbidden
	}
	if _, err := hqStoredWritable(ctx, a.DB, s, currency); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE merchant_wallets SET stored_terms_at=now(), stored_terms_by=$3
			WHERE merchant_id=$1 AND currency=$2 AND stored_terms_at IS NULL`, s.MerchantID, currency, by.ID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "stored.terms", map[string]any{"currency": currency})
	})
}

// HQSaveStoredCampaign writes a head office offer of the currency (id 0: a
// new one). Its tiers are written as a store's are (saveStoredTiers).
func (a *App) HQSaveStoredCampaign(ctx context.Context, s *HQScope, by *User, currency string, id int64, in StoredCampaignInput) (int64, error) {
	if err := in.validate(); err != nil {
		return 0, err
	}
	if len(in.BrandIDs) > 0 {
		return 0, ErrValidation("the head office's offers are on every store's pages")
	}
	if _, err := hqStoredWritable(ctx, a.DB, s, currency); err != nil {
		return 0, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var terms *time.Time
		if err := tx.QueryRow(ctx, `SELECT stored_terms_at FROM merchant_wallets WHERE merchant_id=$1 AND currency=$2`,
			s.MerchantID, currency).Scan(&terms); err != nil {
			return err
		}
		if terms == nil {
			return Err(http.StatusConflict, "STORED_TERMS", "agree to the stored value terms first")
		}
		names := map[string]string{}
		if in.NameEn != "" {
			names["en"] = in.NameEn
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO stored_campaigns (merchant_id, currency, name, names, starts_at, ends_at, custom_ok,
				custom_min, note) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, s.MerchantID, currency, in.Name, names,
				in.StartsAt, in.EndsAt, in.CustomOK, in.CustomMin, in.Note).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE stored_campaigns SET name=$4, names=$5, starts_at=$6, ends_at=$7, custom_ok=$8,
				custom_min=$9, note=$10, updated_at=now() WHERE id=$1 AND merchant_id=$2 AND currency=$3`, id, s.MerchantID, currency,
				in.Name, names, in.StartsAt, in.EndsAt, in.CustomOK, in.CustomMin, in.Note)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if err := oneRunningHQCampaign(ctx, tx, s.MerchantID, currency, id); err != nil {
			return err
		}
		if err := saveStoredTiers(ctx, tx, id, in.Tiers); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "stored.campaign_saved", map[string]any{"id": id, "currency": currency,
			"name": in.Name, "tiers": in.Tiers})
	})
	return id, err
}

// oneRunningHQCampaign keeps the head office's offers of a currency from
// overlapping in time, as a store's (oneRunningCampaign).
func oneRunningHQCampaign(ctx context.Context, tx pgx.Tx, merchantID int64, currency string, id int64) error {
	var clash string
	err := tx.QueryRow(ctx, `SELECT o.name FROM stored_campaigns c JOIN stored_campaigns o ON o.merchant_id = c.merchant_id
			AND o.currency = c.currency AND o.id <> c.id
		WHERE c.id=$1 AND c.merchant_id=$2 AND c.currency=$3 AND c.status='active' AND o.status='active'
			AND (o.ends_at IS NULL OR o.ends_at > now())
			AND COALESCE(c.starts_at, '-infinity') < COALESCE(o.ends_at, 'infinity')
			AND COALESCE(o.starts_at, '-infinity') < COALESCE(c.ends_at, 'infinity')
		LIMIT 1`, id, merchantID, currency).Scan(&clash)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	return ErrD(http.StatusConflict, "STORED_CAMPAIGN_OVERLAP", "another campaign is on at the same time: stop it or change the dates",
		map[string]any{"name": clash})
}

// HQSetStoredCampaignStatus pauses or resumes a head office offer.
func (a *App) HQSetStoredCampaignStatus(ctx context.Context, s *HQScope, by *User, id int64, status string) error {
	if status != "active" && status != "paused" {
		return ErrValidation("status is active or paused")
	}
	var currency string
	err := a.DB.QueryRow(ctx, `SELECT currency FROM stored_campaigns WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID).Scan(&currency)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if s.ReadOnly || !s.Can(PermHQPromos) || !s.All {
		return errHQForbidden
	}
	if status == "active" {
		if _, err := hqStoredWritable(ctx, a.DB, s, currency); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE stored_campaigns SET status=$3, updated_at=now() WHERE id=$1 AND merchant_id=$2`,
			id, s.MerchantID, status); err != nil {
			return err
		}
		if status == "active" {
			if err := oneRunningHQCampaign(ctx, tx, s.MerchantID, currency, id); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "stored.campaign_"+status, map[string]any{"id": id, "currency": currency})
	})
}

// storedModeChanged follows the wallets going together or apart (in
// HQSetWallet's transaction, under the wallet's lock): together, the stores'
// own offers are paused and the top-ups waiting by them called off; apart,
// the top-ups waiting by the head office's offers are called off. A top-up
// is paid only by an offer of the wallet it goes into (W52).
func storedModeChanged(ctx context.Context, tx pgx.Tx, merchantID int64, currency, mode string, actor Actor) error {
	if mode == "chain" {
		rows, err := tx.Query(ctx, `UPDATE stored_campaigns c SET status='paused', updated_at=now() FROM branches b
			WHERE b.id = c.branch_id AND b.merchant_id=$1 AND b.currency=$2 AND c.status='active' RETURNING c.id, c.branch_id`,
			merchantID, currency)
		if err != nil {
			return err
		}
		type paused struct{ id, branch int64 }
		var ps []paused
		for rows.Next() {
			var p paused
			if err := rows.Scan(&p.id, &p.branch); err != nil {
				rows.Close()
				return err
			}
			ps = append(ps, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, p := range ps {
			if err := audit(ctx, tx, p.branch, 0, actor, "stored.campaign_paused", map[string]any{"id": p.id, "why": "hq_wallet_chain"}); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE topups t SET status='cancelled' FROM branches b
		WHERE b.id = t.branch_id AND b.merchant_id=$1 AND t.currency=$2 AND t.status='pending'
			AND EXISTS (SELECT 1 FROM stored_campaigns c WHERE c.id = t.campaign_id AND (c.merchant_id IS NOT NULL) <> ($3 = 'chain'))`,
		merchantID, currency, mode)
	return err
}

// storeCampaignFree refuses a store starting its own offer while its
// stores share one wallet.
func storeCampaignFree(ctx context.Context, q Querier, branchID int64) error {
	_, _, chain, err := storeWallet(ctx, q, branchID)
	if err != nil {
		return err
	}
	if chain {
		return errHQStored
	}
	return nil
}
