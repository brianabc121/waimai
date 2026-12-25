package app

import "sync/atomic"

// What the tests of the review's fixes (docs/reviews/R12-d70f746.md §7) reach
// inside the package: beside export_test.go, whose end every open change
// adds to.

// WeekendSQL is how the meetups' channel asks for the days of the weekend.
var WeekendSQL = weekendSQL

// LookForEmptiedOrders has the next round look again for the orders given
// back whole before 00402, as a worker just started does.
func (a *App) LookForEmptiedOrders() { atomic.StoreInt32(&a.emptiedDone, 0) }

// FeeEventText is what the merchant reads of one thing that happened to what
// it owes: the note in both languages and the push.
func FeeEventText(kind, why, currency string, left int) (zh, en, short string) {
	return feeEventText(feeEvent{Kind: kind, Why: why, Currency: currency, Due: 100, Limit: 200, Left: left}, "Asia/Manila")
}
