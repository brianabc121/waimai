package app

import (
	"context"
	"math"
)

// The lines a store draws around its customers' balances, until its owner
// sets them: in pesos, and about as much in the store's own money
// (aboutPesos). They were one number for every currency, so a store in
// Singapore let the staff take S$2,000.00 an order without a code (some
// forty times the ₱2,000.00 meant) and one in Vietnam ₫2,000, which is
// nothing (review 21f1e0c M3-12, brian 2026-12-22).
const (
	defCreditApproveOver = 200000 // a refund into a balance above this needs a manager: ₱2,000.00
	defCreditDailyLimit  = 500000 // a person's refunds into balances a day above this need the owner: ₱5,000.00
	defAutoSpendMax      = 200000 // the most a customer may let the store take an order without a code: ₱2,000.00
	defTopupApproveOver  = 500000 // a top-up above this needs a manager: ₱5,000.00
)

// aboutPesos is an amount of pesos in a currency, roughly, to two figures:
// ₱2,000.00 is ₫860,000, ¥5,200, S$47, US$34. A currency the rough rates
// (usdRate) do not know keeps the number.
func aboutPesos(php int64, currency string) int64 {
	r, ok := usdRate[currency]
	if !ok || currency == "PHP" || php <= 0 {
		return php
	}
	x := float64(php) / 100 / usdRate["PHP"] * r
	// two figures: 862,068.97 → 860,000; 34.48 → 34
	unit := math.Pow(10, math.Floor(math.Log10(x))-1)
	return int64(math.Round(x/unit)*unit*100 + 0.5)
}

// limitOr is a limit as the owner set it, or its default in the store's money.
func limitOr(v *int64, php int64, currency string) int64 {
	if v != nil {
		return *v
	}
	return aboutPesos(php, currency)
}

// balanceLimits are a store's limits on balances as they stand: what the
// owner set, the defaults for the rest.
type balanceLimits struct {
	Currency                                       string
	ApproveOver, DailyLimit, AutoMax, TopupApprove int64
}

func readBalanceLimits(ctx context.Context, q Querier, branchID int64) (balanceLimits, error) {
	var l balanceLimits
	var over, daily, auto, topup *int64
	err := q.QueryRow(ctx, `SELECT currency, credit_approve_over, credit_daily_limit, auto_spend_max, topup_approve_over
		FROM branches WHERE id=$1`, branchID).Scan(&l.Currency, &over, &daily, &auto, &topup)
	if err != nil {
		return l, err
	}
	l.ApproveOver = limitOr(over, defCreditApproveOver, l.Currency)
	l.DailyLimit = limitOr(daily, defCreditDailyLimit, l.Currency)
	l.AutoMax = limitOr(auto, defAutoSpendMax, l.Currency)
	l.TopupApprove = limitOr(topup, defTopupApproveOver, l.Currency)
	return l, nil
}
