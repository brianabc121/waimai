package app

import (
	"context"
	"slices"

	"github.com/brianabc121/waimai/internal/pricing"
)

// The head office's reconciliation and bills (docs/CHAIN_DESIGN.md §12.3,
// mockup 13): one store, or several stores together. Each store's figures
// are its own reconciliation page's (Reconciliation) and bill's
// (BillSummary) for the same days, word for word; several stores together
// are those added up, store by store, in each currency on its own, never
// converted (rule LS6, rule R of the brands carried over to stores). The
// cash drawer and the shift counts stay with each store.

// HQFinRecon is a store's reconciliation in short (by the day orders were paid).
type HQFinRecon struct {
	Count     int   `json:"count"`
	Total     int64 `json:"total"`
	Refunds   int64 `json:"refunds"`
	Net       int64 `json:"net"`
	Discounts int64 `json:"discounts"`
	// HQDiscounts is the part of Discounts the head office pays for (LS4);
	// the rest is the store's.
	HQDiscounts int64 `json:"hq_discounts"`
	StoredIn    int64 `json:"stored_in"`    // stored value taken in, less top-ups undone, with change put into balances
	StoredSpent int64 `json:"stored_spent"` // stored value spent: principal and bonus
	Commission  int64 `json:"commission"`   // the delivery platforms' commission
	Problems    int   `json:"problems"`     // online payments marked wrong
}

// StoreDiscounts is the part of Discounts the store pays for. Average is the
// takings per order (0 without orders). The pages' files read them here, so
// a sum is written once (review 5b80f72 B31-12).
func (r HQFinRecon) StoreDiscounts() int64 { return r.Discounts - r.HQDiscounts }

func (r HQFinRecon) Average() int64 {
	if r.Count == 0 {
		return 0
	}
	return pricing.MulDivRound(r.Total, 1, int64(r.Count))
}

func (r *HQFinRecon) add(x HQFinRecon) {
	r.Count += x.Count
	r.Total += x.Total
	r.Refunds += x.Refunds
	r.Net += x.Net
	r.Discounts += x.Discounts
	r.HQDiscounts += x.HQDiscounts
	r.StoredIn += x.StoredIn
	r.StoredSpent += x.StoredSpent
	r.Commission += x.Commission
	r.Problems += x.Problems
}

// HQFinBill is a store's bill in short (completed delivery, pickup and
// service orders, by the day they were placed or booked for).
type HQFinBill struct {
	Orders           int   `json:"orders"`
	Cancelled        int   `json:"cancelled"`
	Food             int64 `json:"food"`
	MerchantDiscount int64 `json:"merchant_discount"`
	PlatformDiscount int64 `json:"platform_discount"`
	Paid             int64 `json:"paid"`
	Takings          int64 `json:"takings"`
	Refunded         int64 `json:"refunded"`
}

func (b *HQFinBill) add(x HQFinBill) {
	b.Orders += x.Orders
	b.Cancelled += x.Cancelled
	b.Food += x.Food
	b.MerchantDiscount += x.MerchantDiscount
	b.PlatformDiscount += x.PlatformDiscount
	b.Paid += x.Paid
	b.Takings += x.Takings
	b.Refunded += x.Refunded
}

// HQFinMethod is what one way of paying brought, in a store or added up.
type HQFinMethod struct {
	PayType string            `json:"pay_type"`
	Name    string            `json:"name"`
	Names   map[string]string `json:"names"`
	Count   int               `json:"count"`
	Amount  int64             `json:"amount"`
}

// HQFinStore is one store's line.
type HQFinStore struct {
	BranchID int64         `json:"branch_id"`
	Name     string        `json:"name"`
	Currency string        `json:"currency"`
	Recon    HQFinRecon    `json:"recon"`
	Bill     HQFinBill     `json:"bill"`
	Methods  []HQFinMethod `json:"methods"`
}

// HQFinSum is the stores of one currency added up.
type HQFinSum struct {
	Currency string        `json:"currency"`
	Stores   int           `json:"stores"`
	Recon    HQFinRecon    `json:"recon"`
	Bill     HQFinBill     `json:"bill"`
	Methods  []HQFinMethod `json:"methods"`
}

type HQFinanceView struct {
	From   string       `json:"from"`
	To     string       `json:"to"`
	Stores []HQFinStore `json:"stores"`
	Sums   []HQFinSum   `json:"sums"`
}

// HQFinanceOf reads the stores in reach, narrowed to a group and to the
// stores picked (none picked: all of them).
func (a *App) HQFinanceOf(ctx context.Context, s *HQScope, groupID int64, picked []int64, from, to string) (*HQFinanceView, error) {
	if !s.Can(PermHQFinance) {
		return nil, errHQForbidden
	}
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	ids, err := a.pickedStores(ctx, s, groupID, picked)
	if err != nil {
		return nil, err
	}
	out := &HQFinanceView{From: from, To: to, Stores: []HQFinStore{}, Sums: []HQFinSum{}}
	stores, err := a.hqFinStores(ctx, ids, from, to)
	if err != nil {
		return nil, err
	}
	for _, st := range stores {
		out.Stores = append(out.Stores, st)
		i := slices.IndexFunc(out.Sums, func(x HQFinSum) bool { return x.Currency == st.Currency })
		if i < 0 {
			out.Sums = append(out.Sums, HQFinSum{Currency: st.Currency, Methods: []HQFinMethod{}})
			i = len(out.Sums) - 1
		}
		sum := &out.Sums[i]
		sum.Stores++
		sum.Recon.add(st.Recon)
		sum.Bill.add(st.Bill)
		for _, m := range st.Methods {
			j := slices.IndexFunc(sum.Methods, func(x HQFinMethod) bool { return x.PayType == m.PayType && x.Name == m.Name })
			if j < 0 {
				sum.Methods = append(sum.Methods, HQFinMethod{PayType: m.PayType, Name: m.Name, Names: m.Names})
				j = len(sum.Methods) - 1
			}
			sum.Methods[j].Count += m.Count
			sum.Methods[j].Amount += m.Amount
		}
	}
	return out, nil
}

// pickedStores is the stores in reach, narrowed to a group and to the
// stores picked (none picked: all of them).
func (a *App) pickedStores(ctx context.Context, s *HQScope, groupID int64, picked []int64) ([]int64, error) {
	ids, err := a.storesOf(ctx, s, groupID)
	if err != nil {
		return nil, err
	}
	if len(picked) > 0 {
		ids = slices.DeleteFunc(ids, func(id int64) bool { return !slices.Contains(picked, id) })
	}
	return ids, nil
}

// finRecon is a store's reconciliation in short, word for word.
func finRecon(r *Reconcile) HQFinRecon {
	x := HQFinRecon{Count: r.Count, Total: r.Total, Refunds: r.Refunds.Total, Net: r.Net, Discounts: r.Discounts.Total, HQDiscounts: r.Discounts.HQ,
		StoredIn: r.Stored.takenIn(), StoredSpent: r.Stored.SpentPrincipal + r.Stored.SpentBonus, Problems: r.Problems}
	for _, p := range r.Platforms {
		x.Commission += p.Commission
	}
	return x
}

// finBill is a store's bill in short, word for word.
func finBill(b BillSummary) HQFinBill {
	return HQFinBill{Orders: b.Orders, Cancelled: b.Cancelled, Food: b.Food, MerchantDiscount: b.MerchantDiscount,
		// both platforms' discounts: with what customers paid they make the takings
		PlatformDiscount: b.PlatformDiscount + b.DeliveryPlatform, Paid: b.Paid, Takings: b.Takings, Refunded: b.Refunded}
}

// hqFinStores is the stores' reconciliations and bills, whole stores (every
// brand), as their own pages give them.
func (a *App) hqFinStores(ctx context.Context, ids []int64, from, to string) ([]HQFinStore, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	days := sameDays(ids, from, to)
	recons, err := a.hqRecons(ctx, days, nil)
	if err != nil {
		return nil, err
	}
	bills, err := billSums(ctx, a.DB, reconWin{many: days}, 0, nil)
	if err != nil {
		return nil, err
	}
	names, err := a.hqStoreNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]HQFinStore, len(ids))
	for i, id := range ids {
		r := recons[id]
		out[i] = HQFinStore{BranchID: id, Name: names[id].Name, Currency: names[id].Currency, Methods: []HQFinMethod{},
			Recon: r.HQFinRecon, Bill: finBill(bills[id])}
		for _, row := range r.Rows {
			// the rows of the store's page: cash, card, each online channel and
			// platform by name, store balances, stored value, session cards
			out[i].Methods = append(out[i].Methods, HQFinMethod{PayType: row.PayType, Name: row.Name, Names: row.Names, Count: row.Count, Amount: row.Amount})
		}
	}
	return out, nil
}
