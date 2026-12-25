package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The gate of a merchant that owes the platform's fee up to its limit
// (docs/PLATFORM_FEE_DESIGN.md §4.9, §4.14, §13.3; FW13 of
// docs/PRICING_CHECK.md): its stores' back offices, its head office, the
// workbench and its keys read everything and change nothing, except what is
// listed here. A write of theirs that is not listed is answered 402
// FEE_LOCKED before its handler runs. A new route is held back until it is
// listed: that is the safe way round, and TestFeeGateRoutes shows the list.
//
// What stays open, as the design's table has it:
//
//	look    marks that change nothing of the business (read, seen, typing)
//	pay     the fee's own pages and writing to the platform
//	finish  the orders, tables, bookings and shipments that were there
//	        before: accepted, made, delivered, paid, counted, called off
//	refund  money on its way back to a customer
//	reply   a text to a customer who wrote
//
// A person's own account (/api/v1/auth/…) is not behind the gate at all,
// nor is anything customers call: what customers may begin at such a store
// is decided where it is begun (Branch.takesOrders).

// feeGated: what a merchant's people and keys call.
var feeGated = []string{"/api/v1/merchant/", "/api/v1/hq/", "/api/v1/work/", "/api/v1/rider/", "/api/v1/kitchen/",
	"/api/v1/staff-actions/", "/open/v1/"}

// feeOpenUnder: every write under these stays open. Each is of something
// that was there before the merchant was stopped: an order, a table, a
// booking, a rider's round.
var feeOpenUnder = []string{
	// pay
	"/api/v1/merchant/branches/:bid/fees/",
	"/api/v1/hq/:mid/fees/",
	"/api/v1/merchant/branches/:bid/support/",
	// finish: the orders in hand, their lines and bills, the cash riders
	// bring back, the tables that are open, the bookings made
	"/api/v1/merchant/orders/:id/",
	"/api/v1/merchant/order-items/:id/",
	"/api/v1/merchant/bill-items/:id/",
	"/api/v1/merchant/cash-collections/:id/",
	"/api/v1/merchant/rider-floats/:id/",
	"/api/v1/merchant/refunds/:id/",
	"/api/v1/merchant/swaps/:id/",
	"/api/v1/merchant/table-sessions/:id",
	"/api/v1/merchant/service-orders/:id/",
	"/api/v1/kitchen/",
	"/api/v1/rider/",
	"/open/v1/orders/:order/",
	"/open/v1/table-sessions/:session",
}

const (
	bo = "/api/v1/merchant/branches/:bid/"
	wk = "/api/v1/work/"
)

// feeOpen: the other writes that stay open, one by one.
var feeOpen = map[string]bool{
	// look
	"POST " + bo + "chats/:cid/read":                   true,
	"POST " + bo + "chats/:cid/typing":                 true,
	"POST " + bo + "chats/read-all":                    true,
	"POST " + bo + "chats/login":                       true,
	"POST " + bo + "groups/:id/read":                   true,
	"POST " + bo + "groups/read-all":                   true,
	"POST " + bo + "hire/applications/:id/read":        true,
	"POST " + bo + "hire/applications/read-all":        true,
	"POST " + bo + "hire/applications/:id/reacts-seen": true,
	"POST " + bo + "hire/seen":                         true,
	"POST " + bo + "im/:peer/reacts-seen":              true,
	"POST " + bo + "im/:peer/messages/:mid/heard":      true,
	"POST " + bo + "im/:peer/messages/:mid/translate":  true,
	"POST " + bo + "post-seen":                         true,
	"POST " + bo + "presence":                          true,
	"POST " + bo + "stock/receipts/:id/seen":           true,
	"POST " + wk + "presence":                          true,
	"POST " + wk + "training/:id/progress":             true,
	"POST " + wk + "store-rules/read":                  true,
	"POST /api/v1/staff-actions/:id/translate":         true,
	// a POST only so that the phone number is not in the address: the
	// balance of a customer at an open table, or whose balance is paid out
	// (review d70f746 B28a…B32-4)
	"POST " + bo + "customer-balance": true,
	// finish: a customer who takes back their yes to paying from the
	// balance is always heard
	"POST " + bo + "customer-auto/close": true,
	// pay, finish: a ticket to send a file straight to the object store
	// (the screenshot of a transfer, a photo for an order in hand). A ticket
	// changes nothing of the business: the write that names the file is
	// open or held on its own, and a file nothing names is cleared away.
	"POST " + bo + "uploads": true,
	"POST " + wk + "uploads": true,
	// reply: a text to a customer (storeIMSend refuses a card), taking it
	// back, a reaction
	"POST " + bo + "im/:peer/messages":              true,
	"POST " + bo + "im/:peer/messages/:mid/recall":  true,
	"PUT " + bo + "im/:peer/messages/:mid/reaction": true,
	// finish: riders and what they carry
	"POST " + bo + "dispatch/assign":           true,
	"POST " + bo + "riders/:rid/back":          true,
	"POST " + bo + "riders/:rid/finish":        true,
	"POST " + bo + "riders/:rid/hand-in":       true,
	"POST " + bo + "riders/:rid/float/return":  true,
	"POST " + bo + "riders/:rid/swap":          true,
	"POST " + bo + "riders/:rid/trouble":       true,
	"POST " + bo + "riders/:rid/trouble/fixed": true,
	// finish: the numbers already taken (seating one opens a table, which
	// the store may not: openTableTx), the pickup screen
	"POST " + bo + "queue/tickets/:id/:action": true,
	"POST " + bo + "queue/pickup/:id/done":     true,
	"POST " + bo + "queue/pickup/:id/recall":   true,
	// finish: a manager's code for a void or a refund, the drawer at the
	// end of a shift, the day's cash and checks
	"POST " + bo + "approvals":           true,
	"PUT " + bo + "shift-count":          true,
	"PUT " + bo + "reconcile/cash-count": true,
	"PUT " + bo + "reconcile/checks":     true,
	// finish: the services booked before
	"POST " + bo + "service-desk/start":              true,
	"POST " + bo + "service-desk/skip":               true,
	"POST " + bo + "service-desk/break":              true,
	"POST " + bo + "service-desk/rooms/:rid/ready":   true,
	"PUT " + bo + "service-records/:line":            true,
	"POST " + bo + "service-records/:line/photos":    true,
	"POST " + bo + "home-help/:hid/handle":           true,
	"POST " + bo + "classes/:cid/cancel":             true,
	"POST " + bo + "classes/:cid/no-shows":           true,
	"POST " + bo + "classes/:cid/seats/:sid/cancel":  true,
	"POST " + wk + "classes/:cid/seats/:sid/:action": true,
	"POST " + wk + "home-orders/:id/:action":         true,
	"POST " + wk + "service-lines/:line/:action":     true,
	"POST " + wk + "service-break":                   true,
	"PUT " + wk + "service-records/:line":            true,
	"POST " + wk + "service-records/:line/photos":    true,
	// finish: the shipments asked for before, on their way
	"POST " + bo + "parcel/batches":                   true,
	"POST " + bo + "parcel/batches/:id/load":          true,
	"POST " + bo + "parcel/batches/:id/unload":        true,
	"POST " + bo + "parcel/batches/:id/depart":        true,
	"POST " + bo + "parcel/batches/:id/step":          true,
	"POST " + bo + "parcel/shipments/:id/pack":        true,
	"POST " + bo + "parcel/shipments/:id/line":        true,
	"POST " + bo + "parcel/shipments/:id/requote":     true,
	"POST " + bo + "parcel/shipments/:id/pay":         true,
	"POST " + bo + "parcel/shipments/:id/confirm-pay": true,
	"POST " + bo + "parcel/shipments/:id/step":        true,
	"POST " + bo + "parcel/shipments/:id/courier":     true,
	"POST " + bo + "parcel/shipments/:id/hand-over":   true,
	"POST " + bo + "parcel/shipments/:id/delivered":   true,
	"POST " + bo + "parcel/shipments/:id/returned":    true,
	"POST " + bo + "parcel/shipments/:id/cancel":      true,
	"POST " + bo + "parcel/shipments/:id/claims":      true,
	"POST " + bo + "parcel/parcels/:pid/give":         true,
	"POST " + bo + "parcel/parcels/:pid/problem":      true,
	"POST " + bo + "parcel/parcels/:pid/photos":       true,
	"POST " + bo + "parcel/parcels/:pid/label":        true,
	"POST " + bo + "parcel/boxes/:id/photos":          true,
	"POST " + bo + "parcel/claims/:id/photos":         true,
	"POST " + bo + "parcel/claims/:id/revoke":         true,
	// finish: the group orders and the meetups that were there before
	// (review d70f746 B28a…B32-3): customers are in them and may have paid.
	// Seeing a transfer, ending, calling off or putting off; who may come,
	// who came. A new one, and more goods or places in an old one, wait.
	"POST " + bo + "group-runs/:id/close":              true,
	"POST " + bo + "group-runs/:id/cancel":             true,
	"POST " + bo + "group-runs/:id/postpone":           true,
	"POST " + bo + "group-runs/:id/orders/:oid/pay":    true,
	"POST " + bo + "meetups/:id/cancel":                true,
	"POST " + bo + "meetups/:id/go":                    true,
	"POST " + bo + "meetups/:id/people/:handle/:what":  true,
	"PUT " + bo + "meetups/:id/checkin-on":             true,
	"POST " + bo + "meetups/:id/pass":                  true,
	"POST " + bo + "meetups/:id/group/asks/:rid/:what": true,
	"POST " + bo + "meetup-seen":                       true,
	// asking for an export of a report reads (评估 96a6f25 第 7 批)
	"POST /open/v1/stores/:store/exports": true,
	// refund: money on its way back to a customer
	"POST " + bo + "parcel/claims/:id/decide":                        true,
	"POST " + bo + "tips/:tid/refund":                                true,
	"POST " + bo + "stored/:cid/cashout":                             true,
	"POST " + bo + "topups/:id/revoke":                               true,
	"POST " + bo + "packs/:id/refund":                                true,
	"POST " + bo + "packs/:id/cancel":                                true,
	"POST /open/v1/stores/:store/customers/:customer/stored-cashout": true,
	"POST /open/v1/stores/:store/topups/:topup/revoke":               true,
}

// feeGatedRoute: is the route one a merchant's people or keys call.
func feeGatedRoute(route string) bool {
	for _, p := range feeGated {
		if strings.HasPrefix(route, p) {
			return true
		}
	}
	return false
}

// feeOpenRoute: may a merchant that can only look still do this.
func feeOpenRoute(method, route string) bool {
	if feeOpen[method+" "+route] {
		return true
	}
	for _, p := range feeOpenUnder {
		if strings.HasPrefix(route, p) {
			return true
		}
	}
	return false
}

func feeWrite(c *gin.Context) bool {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// feeOpenKey marks a request the gate let through as one of the open
// writes, so that permError does not hold it back for the store it names.
const feeOpenKey = "fee_open"

// feeGate holds back a write of a merchant that can only look, before its
// handler. It knows the merchant from the store or the head office the
// route names; a route that names something else (an order, a table, a
// task) is held back here when every merchant the person works for is
// stopped, and by permError for the store the thing is in otherwise.
func (s *Server) feeGate(c *gin.Context) bool {
	if !feeWrite(c) {
		return true
	}
	route := c.FullPath()
	if !feeGatedRoute(route) {
		return true
	}
	if feeOpenRoute(c.Request.Method, route) {
		c.Set(feeOpenKey, true)
		return true
	}
	u := currentUser(c)
	if u == nil || u.IsPlatformAdmin {
		return true
	}
	var lock *app.FeeLock
	if mid, err := strconv.ParseInt(c.Param("mid"), 10, 64); err == nil && strings.HasPrefix(route, "/api/v1/hq/") {
		lock = u.FeeLockOf(mid)
	} else if bid, err := strconv.ParseInt(c.Param("bid"), 10, 64); err == nil {
		lock = u.FeeLockIn(bid)
	} else {
		lock = u.FeeLockAll()
	}
	if lock != nil {
		fail(c, app.ErrFeeLocked(lock))
		return false
	}
	return true
}

// feeHeld is permError's part of the gate: the store a write turned out to
// be about is one that can only look, and the write is not an open one.
func feeHeld(c *gin.Context, u *app.User, branchID int64) error {
	if !feeWrite(c) || c.GetBool(feeOpenKey) || !feeGatedRoute(c.FullPath()) {
		return nil
	}
	if l := u.FeeLockIn(branchID); l != nil {
		return app.ErrFeeLocked(l)
	}
	return nil
}
