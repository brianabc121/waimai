package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The chain's one wallet (docs/CHAIN_DESIGN.md §9.2, §24.17; rules W47–W49
// and W51 of docs/BALANCE_CHECK.md).
//
// A merchant picks, per currency, whether its stores keep their customers'
// balances apart ("各店分开", as before) or share one wallet ("全连锁通用"):
// the refund balance and stored value then live in the merchant's book
// (wallet_accounts.merchant_id), and a customer tops up at one store, pays
// at another and is paid back at a third. Every journal of the merchant's
// book still names the store that did it (wallet_journals.branch_id), which
// the stores' reports read. Session cards, the staff's and the suppliers'
// books stay at each store.
//
// Putting the wallets together moves every customer's balances at each store
// into the merchant's book: a merge_out journal at the store and a merge_in
// journal in the merchant's book, through store_merge, so each book still
// adds up to 0; wallet_merges keeps what moved and the bonus the store had
// given since the customer's last payback there, which a payback from the
// merchant's wallet still counts (W14). Going back to a wallet per store is
// only for a merchant's book no customer holds anything in.
//
// The mode is read under a shared lock (walletBook) and changed under the
// exclusive one, so a balance being moved and the wallets being put together
// never cross: every journal before the change is in the old books, every
// one after in the new (merchant_wallet_moves.after_journal).

// PermHQWallet: the wallet's mode (the boss's; an administrator only if ticked).
const PermHQWallet = "hq.wallet"

var (
	errWalletParcel = Err(http.StatusConflict, "WALLET_PARCEL",
		"a parcel forwarder's store keeps its own balances: its claims are paid into them")
	errWalletFrozen = Err(http.StatusConflict, "WALLET_FROZEN",
		"a balance at one of the stores is frozen: the platform frees it first")
	errWalletHeld = Err(http.StatusConflict, "WALLET_HELD",
		"customers still hold money in the shared wallet: it can go back to one per store only when they hold nothing")
)

func walletLockKey(merchantID int64, currency string) string {
	return fmt.Sprintf("wallet-book:%d:%s", merchantID, currency)
}

// walletBook is the merchant of a store and whether its stores of the
// currency share one wallet. It holds the mode for the rest of the
// transaction: changing it waits until the transaction ends.
func walletBook(ctx context.Context, tx pgx.Tx, branchID int64, currency string) (int64, bool, error) {
	var merchant int64
	if err := tx.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&merchant); err != nil {
		if isNoRows(err) {
			return 0, false, ErrNotFound
		}
		return 0, false, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext($1))`, walletLockKey(merchant, currency)); err != nil {
		return 0, false, err
	}
	var chain bool
	err := tx.QueryRow(ctx, `SELECT mode = 'chain' FROM merchant_wallets WHERE merchant_id=$1 AND currency=$2`,
		merchant, currency).Scan(&chain)
	if isNoRows(err) {
		return merchant, false, nil
	}
	return merchant, chain, err
}

// inBook is the condition that wallet account w is in the books a store's
// balances are kept in: its own, or its merchant's of the store's currency.
// Only one of them holds anything for a customer: a store's are emptied
// into the merchant's when the wallets are put together, and they go back
// apart only when the merchant's are empty.
func inBook(w, branch string) string {
	return `(` + w + `.branch_id = ` + branch + ` OR ` + w + `.merchant_id = (SELECT bk.merchant_id FROM branches bk
		WHERE bk.id = ` + branch + ` AND bk.currency = ` + w + `.currency))`
}

// acctBranchSQL is the store an account w is counted at on the platform's
// pages: its own, or for a merchant's book its first store of the currency.
func acctBranchSQL(w string) string {
	return `COALESCE(` + w + `.branch_id, (SELECT min(ab.id) FROM branches ab WHERE ab.merchant_id = ` + w + `.merchant_id
		AND ab.currency = ` + w + `.currency))`
}

// ChainWallet is the shared wallet a store's balances are in, for the pages
// that say so ("一品湘全部门店通用").
type ChainWallet struct {
	MerchantID int64  `json:"merchant_id"`
	Name       string `json:"name"`
	Stores     int    `json:"stores"`
}

// chainWalletOf is the shared wallet of a store's currency, nil when the
// store keeps its own.
func chainWalletOf(ctx context.Context, q Querier, branchID int64) (*ChainWallet, error) {
	var c ChainWallet
	err := q.QueryRow(ctx, `SELECT m.id, m.name, (SELECT count(*) FROM branches x WHERE x.merchant_id = m.id
			AND x.currency = b.currency AND x.deleted_at IS NULL)::int
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		JOIN merchant_wallets mw ON mw.merchant_id = b.merchant_id AND mw.currency = b.currency AND mw.mode = 'chain'
		WHERE b.id=$1`, branchID).Scan(&c.MerchantID, &c.Name, &c.Stores)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ---- the head office's page (设置 → 钱包) ----

// HQWalletStore is one store's side of a currency: what its customers hold
// in its own book (all 0 once the wallets are together).
type HQWalletStore struct {
	BranchID  int64  `json:"branch_id"`
	Name      string `json:"name"`
	Customers int    `json:"customers"`
	Credit    int64  `json:"credit"`
	Principal int64  `json:"principal"`
	Bonus     int64  `json:"bonus"`
	Parcel    bool   `json:"parcel"`
	Frozen    bool   `json:"frozen"`
}

// HQWalletMove is one change of mode.
type HQWalletMove struct {
	ID        int64     `json:"id"`
	Mode      string    `json:"mode"`
	Customers int       `json:"customers"`
	Moved     int64     `json:"moved"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
}

// HQWalletCurrency is the wallet of the merchant's stores of one currency.
type HQWalletCurrency struct {
	Currency string          `json:"currency"`
	Mode     string          `json:"mode"`
	Stores   []HQWalletStore `json:"stores"`
	// Holders: how many customers hold something in the stores' own books
	// (one customer at two stores counts once)
	Holders int `json:"holders"`
	// what customers hold in the merchant's book
	Customers int   `json:"customers"`
	Credit    int64 `json:"credit"`
	Principal int64 `json:"principal"`
	Bonus     int64 `json:"bonus"`
	// Blocked says why it cannot change now (WALLET_PARCEL, WALLET_FROZEN,
	// WALLET_HELD), empty when it can.
	Blocked string         `json:"blocked"`
	Moves   []HQWalletMove `json:"moves"`
}

// HQWallet is the head office's wallet page.
type HQWallet struct {
	Currencies []HQWalletCurrency `json:"currencies"`
}

// HQWalletOf is the wallet page: each currency of the merchant's stores, its
// mode, what customers hold where, and what keeps it from changing.
func (a *App) HQWalletOf(ctx context.Context, s *HQScope) (*HQWallet, error) {
	if !s.Can(PermHQWallet) {
		return nil, errHQForbidden
	}
	out := &HQWallet{Currencies: []HQWalletCurrency{}}
	var curs []string
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT currency FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL
		ORDER BY currency`, []any{s.MerchantID}, func(r pgx.Rows) error {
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
		c, err := hqWalletCurrency(ctx, a.DB, s.MerchantID, cur)
		if err != nil {
			return nil, err
		}
		out.Currencies = append(out.Currencies, *c)
	}
	return out, nil
}

func hqWalletCurrency(ctx context.Context, q Querier, merchantID int64, currency string) (*HQWalletCurrency, error) {
	c := &HQWalletCurrency{Currency: currency, Mode: "store", Stores: []HQWalletStore{}, Moves: []HQWalletMove{}}
	if err := q.QueryRow(ctx, `SELECT mode FROM merchant_wallets WHERE merchant_id=$1 AND currency=$2`, merchantID, currency).
		Scan(&c.Mode); err != nil && !isNoRows(err) {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT b.id, b.name,
			(SELECT count(DISTINCT w.customer_id) FROM wallet_accounts w WHERE w.branch_id = b.id AND w.currency = b.currency
				AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND w.balance <> 0)::int,
			COALESCE((SELECT sum(w.balance) FROM wallet_accounts w WHERE w.branch_id = b.id AND w.currency = b.currency
				AND w.kind = 'store_credit'), 0),
			COALESCE((SELECT sum(w.balance) FROM wallet_accounts w WHERE w.branch_id = b.id AND w.currency = b.currency
				AND w.kind = 'stored_principal'), 0),
			COALESCE((SELECT sum(w.balance) FROM wallet_accounts w WHERE w.branch_id = b.id AND w.currency = b.currency
				AND w.kind = 'stored_bonus'), 0),
			'parcel' = ANY (b.service_modes),
			b.credit_frozen OR EXISTS (SELECT 1 FROM wallet_accounts w WHERE w.branch_id = b.id AND w.currency = b.currency
				AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND w.frozen AND w.balance <> 0)
		FROM branches b WHERE b.merchant_id=$1 AND b.currency=$2 AND b.deleted_at IS NULL ORDER BY b.id`,
		[]any{merchantID, currency}, func(r pgx.Rows) error {
			var x HQWalletStore
			if err := r.Scan(&x.BranchID, &x.Name, &x.Customers, &x.Credit, &x.Principal, &x.Bonus, &x.Parcel, &x.Frozen); err != nil {
				return err
			}
			c.Stores = append(c.Stores, x)
			return nil
		}); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT w.customer_id)::int FROM wallet_accounts w JOIN branches b ON b.id = w.branch_id
		WHERE b.merchant_id=$1 AND w.currency=$2 AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND w.balance <> 0`,
		merchantID, currency).Scan(&c.Holders); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT customer_id) FILTER (WHERE balance <> 0)::int,
			COALESCE(sum(balance) FILTER (WHERE kind = 'store_credit'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'stored_principal'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'stored_bonus'), 0)
		FROM wallet_accounts WHERE merchant_id=$1 AND currency=$2 AND customer_id IS NOT NULL`, merchantID, currency).
		Scan(&c.Customers, &c.Credit, &c.Principal, &c.Bonus); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT m.id, m.mode, m.customers, m.moved, COALESCE(u.display_name, ''), m.created_at
		FROM merchant_wallet_moves m LEFT JOIN users u ON u.id = m.by_user
		WHERE m.merchant_id=$1 AND m.currency=$2 ORDER BY m.id DESC`, []any{merchantID, currency}, func(r pgx.Rows) error {
		var x HQWalletMove
		if err := r.Scan(&x.ID, &x.Mode, &x.Customers, &x.Moved, &x.By, &x.At); err != nil {
			return err
		}
		c.Moves = append(c.Moves, x)
		return nil
	}); err != nil {
		return nil, err
	}
	if c.Mode == "store" {
		// a store closed since still counts if a customer holds a frozen balance there
		var closedFrozen bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_accounts w JOIN branches b ON b.id = w.branch_id
			WHERE b.merchant_id=$1 AND b.currency=$2 AND b.deleted_at IS NOT NULL AND w.currency = b.currency
				AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND w.frozen AND w.balance <> 0)`,
			merchantID, currency).Scan(&closedFrozen); err != nil {
			return nil, err
		}
		if closedFrozen {
			c.Blocked = "WALLET_FROZEN"
		}
		for _, x := range c.Stores {
			switch {
			case x.Parcel:
				c.Blocked = "WALLET_PARCEL"
			case x.Frozen && c.Blocked == "":
				c.Blocked = "WALLET_FROZEN"
			}
		}
	} else if c.Customers > 0 || c.Credit+c.Principal+c.Bonus != 0 {
		c.Blocked = "WALLET_HELD"
	}
	return c, nil
}

// HQSetWallet changes the mode of the merchant's wallet in a currency. To
// "chain" it puts every customer's balances at the stores into the
// merchant's book (rule W51); back to "store" only when the merchant's book
// holds nothing for any customer. Asked again with the same Idempotency-Key
// (the answer was lost) it gives the change made the first time.
func (a *App) HQSetWallet(ctx context.Context, s *HQScope, by *User, currency, mode, idemKey string) (*HQWalletMove, error) {
	if s.ReadOnly || !s.Can(PermHQWallet) {
		return nil, errHQForbidden
	}
	if mode != "store" && mode != "chain" {
		return nil, ErrValidation("the wallet is one per store (store) or one for the chain (chain)")
	}
	if idemKey == "" {
		return nil, ErrValidation("an Idempotency-Key is needed")
	}
	idem := fmt.Sprintf("hq-wallet:%d:%s:%s", s.MerchantID, currency, idemKey)
	var out *HQWalletMove
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		// no balance moves at the merchant's stores of the currency until this is done
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, walletLockKey(s.MerchantID, currency)); err != nil {
			return err
		}
		var done HQWalletMove
		err := tx.QueryRow(ctx, `SELECT m.id, m.mode, m.customers, m.moved, COALESCE(u.display_name, ''), m.created_at
			FROM merchant_wallet_moves m LEFT JOIN users u ON u.id = m.by_user WHERE m.idem_key=$1`, idem).
			Scan(&done.ID, &done.Mode, &done.Customers, &done.Moved, &done.By, &done.At)
		if err == nil {
			out = &done
			return nil
		} else if !isNoRows(err) {
			return err
		}
		var tz string
		err = tx.QueryRow(ctx, `SELECT timezone FROM branches WHERE merchant_id=$1 AND currency=$2 AND deleted_at IS NULL
			ORDER BY id LIMIT 1`, s.MerchantID, currency).Scan(&tz)
		if isNoRows(err) {
			return ErrValidation("none of the merchant's stores keeps this currency")
		} else if err != nil {
			return err
		}
		c, err := hqWalletCurrency(ctx, tx, s.MerchantID, currency)
		if err != nil {
			return err
		}
		if c.Mode == mode {
			return ErrInvalidState("the wallet is like that already")
		}
		switch c.Blocked {
		case "WALLET_PARCEL":
			return errWalletParcel
		case "WALLET_FROZEN":
			return errWalletFrozen
		case "WALLET_HELD":
			return errWalletHeld
		}
		var after, moveID int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM wallet_journals`).Scan(&after); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO merchant_wallet_moves (merchant_id, currency, mode, after_journal, idem_key, by_user)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, s.MerchantID, currency, mode, after, idem, by.ID).Scan(&moveID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_wallets (merchant_id, currency, mode, timezone) VALUES ($1,$2,$3,$4)
			ON CONFLICT (merchant_id, currency) DO UPDATE SET mode = EXCLUDED.mode, updated_at = now()`,
			s.MerchantID, currency, mode, tz); err != nil {
			return err
		}
		// top-ups by the offers of the wallet they go into (W52)
		if err := storedModeChanged(ctx, tx, s.MerchantID, currency, mode, Actor{Type: "staff", ID: by.ID}); err != nil {
			return err
		}
		var customers int
		var moved int64
		if mode == "chain" {
			// every store of the currency, a closed one too if a customer
			// still holds something there
			var stores []int64
			if err := rowsEach(ctx, tx, `SELECT id FROM branches WHERE merchant_id=$1 AND currency=$2 ORDER BY id`,
				[]any{s.MerchantID, currency}, func(r pgx.Rows) error {
					var id int64
					if err := r.Scan(&id); err != nil {
						return err
					}
					stores = append(stores, id)
					return nil
				}); err != nil {
				return err
			}
			actor := Actor{Type: "staff", ID: by.ID}
			for _, st := range stores {
				_, m, err := mergeStoreWallet(ctx, tx, moveID, s.MerchantID, st, currency, actor)
				if err != nil {
					return err
				}
				moved += m
			}
			// one customer at two stores is one customer
			if err := tx.QueryRow(ctx, `SELECT count(DISTINCT customer_id)::int FROM wallet_merges WHERE move_id=$1`, moveID).
				Scan(&customers); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE merchant_wallet_moves SET customers=$2, moved=$3 WHERE id=$1`, moveID, customers, moved); err != nil {
			return err
		}
		if err := hqLog(ctx, tx, s.MerchantID, by.ID, "wallet."+mode, map[string]any{"currency": currency, "move": moveID,
			"customers": customers, "moved": moved}); err != nil {
			return err
		}
		out = &HQWalletMove{ID: moveID, Mode: mode, Customers: customers, Moved: moved, By: by.DisplayName, At: time.Now()}
		return nil
	})
	return out, err
}

// mergeStoreWallet moves every customer's balances at one store into the
// merchant's book (B-S40): a merge_out journal at the store, a merge_in one
// in the merchant's book, each through store_merge, and a wallet_merges row
// with the bonus the store had given the customer since the last payback
// there. It returns how many customers and how much moved.
func mergeStoreWallet(ctx context.Context, tx pgx.Tx, moveID, merchantID, branchID int64, currency string, actor Actor) (int, int64, error) {
	var custs []int64
	if err := rowsEach(ctx, tx, `SELECT DISTINCT customer_id FROM wallet_accounts WHERE branch_id=$1 AND currency=$2
		AND kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND balance <> 0 ORDER BY customer_id`,
		[]any{branchID, currency}, func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			custs = append(custs, id)
			return nil
		}); err != nil {
		return 0, 0, err
	}
	var moved int64
	for _, cust := range custs {
		kinds := []string{acctCredit, acctPrincipal, acctBonus}
		from := make([]*walletAcct, len(kinds))
		to := make([]*walletAcct, len(kinds))
		var sum int64
		for i, k := range kinds {
			var err error
			if from[i], err = bookAccount(ctx, tx, k, branchID, 0, cust, currency); err != nil {
				return 0, 0, err
			}
			sum += from[i].Balance
		}
		for i, k := range kinds {
			var err error
			if to[i], err = bookAccount(ctx, tx, k, branchID, merchantID, cust, currency); err != nil {
				return 0, 0, err
			}
		}
		given, topped, err := storeGiven(ctx, tx, branchID, cust, currency, moveID)
		if err != nil {
			return 0, 0, err
		}
		storeSide, err := bookAccount(ctx, tx, acctMerge, branchID, 0, 0, currency)
		if err != nil {
			return 0, 0, err
		}
		chainSide, err := bookAccount(ctx, tx, acctMerge, branchID, merchantID, 0, currency)
		if err != nil {
			return 0, 0, err
		}
		key := fmt.Sprintf("wallet_merge:%d:%d:%d:%s", moveID, branchID, cust, currency)
		outID, _, err := postJournal(ctx, tx, journal{Kind: "merge_out", Idem: key + ":out", BranchID: branchID, Currency: currency,
			Actor: actor, Note: "into the chain's wallet"},
			posting{from[0].ID, -from[0].Balance}, posting{from[1].ID, -from[1].Balance}, posting{from[2].ID, -from[2].Balance},
			posting{storeSide.ID, sum})
		if err != nil {
			return 0, 0, err
		}
		inID, _, err := postJournal(ctx, tx, journal{Kind: "merge_in", Idem: key + ":in", BranchID: branchID, Currency: currency,
			Actor: actor, Note: "from the store's wallet"},
			posting{to[0].ID, from[0].Balance}, posting{to[1].ID, from[1].Balance}, posting{to[2].ID, from[2].Balance},
			posting{chainSide.ID, -sum})
		if err != nil {
			return 0, 0, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wallet_merges (move_id, merchant_id, branch_id, customer_id, currency, credit, principal,
			bonus, bonus_given, topped_up, out_journal, in_journal) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, moveID, merchantID,
			branchID, cust, currency, from[0].Balance, from[1].Balance, from[2].Balance, given, topped, outID, inID); err != nil {
			return 0, 0, err
		}
		moved += sum
	}
	return len(custs), moved, nil
}

// storeGiven is the bonus and the principal a store's own book gave a
// customer in top-ups since the customer's last payback there and since the
// wallets last changed (but the change except): what a payback counts as
// given (W14). A change of the wallets empties the store's book, so nothing
// before it is the store's any more.
func storeGiven(ctx context.Context, q Querier, branchID, customerID int64, currency string, except int64) (bonus, principal int64, err error) {
	err = q.QueryRow(ctx, `WITH last AS (SELECT GREATEST(
			COALESCE((SELECT max(j.id) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
				JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.kind = 'stored_cashout' AND w.branch_id = $1 AND w.customer_id = $2), 0),
			COALESCE((SELECT max(m.after_journal) FROM merchant_wallet_moves m JOIN branches b ON b.merchant_id = m.merchant_id
				WHERE b.id = $1 AND m.currency = $3 AND m.id <> $4), 0)) AS id)
		SELECT COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'stored_bonus'), 0),
			COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'stored_principal'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id, last
		WHERE j.kind IN ('topup', 'topup_revoke') AND j.id > last.id AND w.kind IN ('stored_bonus', 'stored_principal')
			AND w.branch_id = $1 AND w.customer_id = $2 AND w.currency = $3`, branchID, customerID, currency, except).Scan(&bonus, &principal)
	return max(0, bonus), max(0, principal), err
}

// chainGiven is storeGiven for a merchant's shared wallet: the top-ups into
// it since the customer's last payback from it and since the wallets were
// last put together, and what each store had given before it (wallet_merges)
// when no payback came after.
func chainGiven(ctx context.Context, q Querier, merchantID, customerID int64, currency string) (bonus, principal int64, err error) {
	err = q.QueryRow(ctx, `WITH mv AS (SELECT COALESCE(max(id), 0) AS id, COALESCE(max(after_journal), 0) AS after
			FROM merchant_wallet_moves WHERE merchant_id = $1 AND currency = $3 AND mode = 'chain'),
		paid AS (SELECT COALESCE(max(j.id), 0) AS id FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id
			WHERE j.kind = 'stored_cashout' AND w.merchant_id = $1 AND w.customer_id = $2 AND w.currency = $3)
		SELECT COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
				JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.kind IN ('topup', 'topup_revoke') AND j.id > GREATEST(mv.after, paid.id) AND w.kind = 'stored_bonus'
				AND w.merchant_id = $1 AND w.customer_id = $2 AND w.currency = $3), 0)
			+ COALESCE((SELECT sum(x.bonus_given) FROM wallet_merges x WHERE x.move_id = mv.id AND x.customer_id = $2
				AND x.in_journal > paid.id), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
				JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.kind IN ('topup', 'topup_revoke') AND j.id > GREATEST(mv.after, paid.id) AND w.kind = 'stored_principal'
				AND w.merchant_id = $1 AND w.customer_id = $2 AND w.currency = $3), 0)
			+ COALESCE((SELECT sum(x.topped_up) FROM wallet_merges x WHERE x.move_id = mv.id AND x.customer_id = $2
				AND x.in_journal > paid.id), 0)
		FROM mv, paid`, merchantID, customerID, currency).Scan(&bonus, &principal)
	return max(0, bonus), max(0, principal), err
}

// curBook is the condition that wallet account w is in the book a store's
// balances are kept in now: its merchant's of the store's currency while the
// merchant's stores of it share one wallet, else the store's own. A history
// is read from it alone (a sum may read inBook: the other holds nothing).
func curBook(w, branch string) string {
	return `((` + w + `.scope_id, ` + w + `.currency) = (SELECT CASE WHEN mw.mode = 'chain' THEN -bk.merchant_id ELSE bk.id END,
		bk.currency FROM branches bk LEFT JOIN merchant_wallets mw ON mw.merchant_id = bk.merchant_id AND mw.currency = bk.currency
		WHERE bk.id = ` + branch + `))`
}

// journalBook is the book of journal j as a scope_id: its merchant's
// (minus the merchant's id), else its store's (0 the platform's).
const journalBook = `(CASE WHEN j.merchant_id IS NOT NULL THEN -j.merchant_id ELSE COALESCE(j.branch_id, 0) END)`

// scopeTZ is the time zone a book's days close in: a store's, UTC for the
// platform's, a merchant's as written down with its first platform fee
// (wallet_books), else its shared wallet's (its first currency's). The
// database's wallet_close_day reads the same function.
func scopeTZ(scope string) string { return `wallet_book_tz(` + scope + `)` }

// bookKindsSQL lists bookKinds for SQL.
func bookKindsSQL() string {
	ks := make([]string, 0, len(bookKinds))
	for k := range bookKinds {
		ks = append(ks, "'"+k+"'")
	}
	slices.Sort(ks)
	return "(" + strings.Join(ks, ", ") + ")"
}

// checkWalletBooks checks which book each journal written after sinceJ is
// in: a journal of a merchant's shared wallet is done at one of the
// merchant's stores of its currency (W47; a platform fee's journal follows
// its order's money and is only asked whose store it is, FW6, and so is a
// journal of the merchant's balance, W70, and of its 推广金, W73), and a
// journal that moves a refund balance or stored value is in the book its
// store's balances were kept in when it was written (W49): the merchant's
// after the wallets were put together, the store's own before and after
// they went apart.
func checkWalletBooks(ctx context.Context, q Querier, sinceJ int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	if err := rowsEach(ctx, q, `SELECT j.id, j.merchant_id, COALESCE(j.branch_id, 0), j.currency FROM wallet_journals j
		WHERE j.id > $1 AND j.merchant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.id = j.branch_id
			AND b.merchant_id = j.merchant_id AND (b.currency = j.currency OR starts_with(j.kind, 'fee_')
				OR starts_with(j.kind, 'mb_') OR starts_with(j.kind, 'tg_')))`, []any{sinceJ}, func(r pgx.Rows) error {
		var id, m, b int64
		var cur string
		if err := r.Scan(&id, &m, &b, &cur); err != nil {
			return err
		}
		fail("W47 journal %d of merchant %d's wallet (%s) was done at store %d, not one of its stores of the currency", id, m, cur, b)
		return nil
	}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, q, `SELECT j.id, j.kind, COALESCE(j.branch_id, 0), j.merchant_id IS NOT NULL, COALESCE(mv.mode, 'store')
		FROM wallet_journals j JOIN branches b ON b.id = j.branch_id
		LEFT JOIN LATERAL (SELECT m.mode FROM merchant_wallet_moves m WHERE m.merchant_id = b.merchant_id AND m.currency = j.currency
			AND m.after_journal < j.id ORDER BY m.after_journal DESC, m.id DESC LIMIT 1) mv ON true
		WHERE j.id > $1 AND j.kind NOT IN ('merge_out', 'merge_in')
			AND EXISTS (SELECT 1 FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = j.id AND w.kind IN `+bookKindsSQL()+`)
			AND (j.merchant_id IS NOT NULL) <> (COALESCE(mv.mode, 'store') = 'chain')`, []any{sinceJ}, func(r pgx.Rows) error {
		var id, b int64
		var kind, mode string
		var chain bool
		if err := r.Scan(&id, &kind, &b, &chain, &mode); err != nil {
			return err
		}
		where := map[bool]string{true: "the merchant's shared wallet", false: "the store's own book"}
		fail("W49 journal %d (%s) at store %d is in %s, the wallet was %s", id, kind, b, where[chain], mode)
		return nil
	})
	if err != nil {
		return bad, err
	}
	// W52 a top-up is paid by an offer of the wallet it went into: the head
	// office's of the merchant and currency into the shared wallet, the
	// store's own into the store's; and at the store that took the money
	err = rowsEach(ctx, q, `SELECT j.id, t.id, COALESCE(c.id, 0) FROM wallet_journals j JOIN topups t ON t.id = j.topup_id
		LEFT JOIN stored_campaigns c ON c.id = t.campaign_id
		WHERE j.id > $1 AND j.kind = 'topup' AND (t.branch_id IS DISTINCT FROM j.branch_id OR t.currency <> j.currency
			OR (c.id IS NULL AND j.merchant_id IS NOT NULL)
			OR (c.id IS NOT NULL AND (c.merchant_id IS NULL) <> (j.merchant_id IS NULL))
			OR c.merchant_id <> j.merchant_id OR c.currency <> j.currency OR c.branch_id <> t.branch_id)`,
		[]any{sinceJ}, func(r pgx.Rows) error {
			var j, t, c int64
			if err := r.Scan(&j, &t, &c); err != nil {
				return err
			}
			fail("W52 top-up %d (journal %d) by offer %d is not an offer of the wallet it went into, or not of the store that took it", t, j, c)
			return nil
		})
	return bad, err
}

// checkWalletMerges checks putting the wallets together (W51): each
// customer's balances at a store went out of the store's book and into the
// merchant's, the same amounts in both, through store_merge, leaving nothing
// at the store; every merge journal is one of a pair; while the stores of
// a currency share one wallet no customer holds anything in their own
// books, and once they went apart again nothing in the merchant's.
func checkWalletMerges(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	sumOf := func(j, kind string, cust bool) string {
		c := "w.customer_id = x.customer_id"
		if !cust {
			c = "w.customer_id IS NULL"
		}
		return `COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
			WHERE p.journal_id = x.` + j + ` AND w.kind = '` + kind + `' AND ` + c + `), 0)`
	}
	if err := rowsEach(ctx, q, `SELECT x.id, x.credit, x.principal, x.bonus,
			`+sumOf("out_journal", acctCredit, true)+`, `+sumOf("out_journal", acctPrincipal, true)+`,
			`+sumOf("out_journal", acctBonus, true)+`, `+sumOf("out_journal", acctMerge, false)+`,
			`+sumOf("in_journal", acctCredit, true)+`, `+sumOf("in_journal", acctPrincipal, true)+`,
			`+sumOf("in_journal", acctBonus, true)+`, `+sumOf("in_journal", acctMerge, false)+`,
			(SELECT count(*) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = x.out_journal AND w.customer_id = x.customer_id AND p.balance_after <> 0),
			jo.kind = 'merge_out' AND jo.branch_id = x.branch_id AND jo.merchant_id IS NULL AND jo.currency = x.currency
				AND ji.kind = 'merge_in' AND ji.branch_id = x.branch_id AND ji.merchant_id = x.merchant_id AND ji.currency = x.currency
				AND m.mode = 'chain' AND m.merchant_id = x.merchant_id AND m.currency = x.currency
				AND jo.id > m.after_journal AND ji.id > m.after_journal
		FROM wallet_merges x JOIN wallet_journals jo ON jo.id = x.out_journal JOIN wallet_journals ji ON ji.id = x.in_journal
		JOIN merchant_wallet_moves m ON m.id = x.move_id`, nil, func(r pgx.Rows) error {
		var id, c, p, b, oc, op, ob, om, ic, ip, ib, im, left int64
		var ok bool
		if err := r.Scan(&id, &c, &p, &b, &oc, &op, &ob, &om, &ic, &ip, &ib, &im, &left, &ok); err != nil {
			return err
		}
		if !ok || oc != -c || op != -p || ob != -b || om != c+p+b || ic != c || ip != p || ib != b || im != -(c+p+b) || left != 0 {
			fail("W51 merge %d moved %d + %d + %d: out %d + %d + %d (store_merge %d), in %d + %d + %d (store_merge %d), %d left, journals ok %v",
				id, c, p, b, -oc, -op, -ob, om, ic, ip, ib, -im, left, ok)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j WHERE j.kind IN ('merge_out', 'merge_in')
		AND NOT EXISTS (SELECT 1 FROM wallet_merges x WHERE x.out_journal = j.id OR x.in_journal = j.id)`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W51 %s journal %d is not one of a merge's pair", kind, id)
		return nil
	}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, q, `SELECT mw.merchant_id, mw.currency, mw.mode,
			COALESCE((SELECT sum(abs(w.balance)) FROM wallet_accounts w JOIN branches b ON b.id = w.branch_id
				WHERE b.merchant_id = mw.merchant_id AND w.currency = mw.currency AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus')), 0),
			COALESCE((SELECT sum(abs(w.balance)) FROM wallet_accounts w WHERE w.merchant_id = mw.merchant_id AND w.currency = mw.currency
				AND w.customer_id IS NOT NULL), 0),
			(SELECT m.mode FROM merchant_wallet_moves m WHERE m.merchant_id = mw.merchant_id AND m.currency = mw.currency
				ORDER BY m.after_journal DESC, m.id DESC LIMIT 1)
		FROM merchant_wallets mw`, nil, func(r pgx.Rows) error {
		var m, stores, chain int64
		var cur, mode string
		var last *string
		if err := r.Scan(&m, &cur, &mode, &stores, &chain, &last); err != nil {
			return err
		}
		switch {
		case last == nil || *last != mode:
			fail("W51 merchant %d (%s) is %s, its last change says %v", m, cur, mode, last)
		case mode == "chain" && stores != 0:
			fail("W51 merchant %d (%s) shares one wallet but its stores' own books hold %d for customers", m, cur, stores)
		case mode == "store" && chain != 0:
			fail("W51 merchant %d (%s) keeps a wallet per store but its shared one holds %d for customers", m, cur, chain)
		}
		return nil
	})
	return bad, err
}

// walletNote is what a message about a customer's balance at a store says
// about where it is good: at that store, or at every store of the chain's
// shared wallet (then args say so in the reader's language too). no is the
// order's number, if any.
func walletNote(ctx context.Context, q Querier, branchID int64, no string, args map[string]string) (string, string, error) {
	cw, err := chainWalletOf(ctx, q, branchID)
	if err != nil {
		return "", "", err
	}
	zh, en := "只能在本店使用。", "It can only be spent at this store."
	if cw != nil {
		args["chain"], args["stores"] = cw.Name, strconv.Itoa(cw.Stores)
		zh, en = fmt.Sprintf("%s 全部 %d 家门店都能用。", cw.Name, cw.Stores), fmt.Sprintf("Good at all %d %s stores.", cw.Stores, cw.Name)
		args["_body"] = "msg.chain_wallet.body"
		if no != "" {
			args["_body"] = "msg.chain_wallet.body_order"
		}
	}
	if no != "" {
		zh, en = zh+"订单 "+no, en+" Order "+no
	}
	return zh, en, nil
}
