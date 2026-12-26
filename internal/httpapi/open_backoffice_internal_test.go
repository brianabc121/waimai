package httpapi

import (
	"regexp"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// The back office with a key (docs/OPEN_API_DESIGN.md §6.1, §6.3, §6.6):
// every write of the back office is sorted, as never a key's, as money, or
// as a key's (keyWrites), so that a new route is closed to keys until
// someone looked at it (评估 96a6f25 第 2 批). And every write a key may make
// whose name sounds like money is named here with what it does.

// moneyish are words in a route that may mean money moves.
var moneyish = regexp.MustCompile(`refund|topup|stored|/pay|payment|credit|cash|payroll|money|adjust|void|aftersale|close|settle|commission|tip|deduction|fee|charge|wallet|quote|sell|packs|overpaid|claim|correct|undo|bill|checkout|discount|price|cancel|reject|no-show`)

// keyLookedAt are the writes a key may call although their names sound like
// money, each with what it does.
var keyLookedAt = map[string]string{
	"POST /api/v1/merchant/orders/:id/details/quote":                       "what a change of the details would do, nothing kept; another area needs the key's 动钱 (ZONE_CHANGE)",
	"POST /api/v1/merchant/orders/:id/change-requests/:rid/reject":         "the customer's request to change their details turned down, the order as it is",
	"POST /api/v1/merchant/branches/:bid/stock/counts/:id/claim":           "a count sheet taken by someone",
	"POST /api/v1/merchant/branches/:bid/stock/counts/:id/void":            "a count thrown away, stock only",
	"POST /api/v1/merchant/branches/:bid/yp-claim":                         "a directory entry someone listed of the shop made one with the brand's own, no money",
	"POST /api/v1/merchant/branches/:bid/yp/:code/feed":                    "a directory entry sent to the plaza's feed (its post of the day), no money",
	"POST /api/v1/merchant/branches/:bid/stock/wastes/:id/reject":          "stock only",
	"POST /api/v1/merchant/branches/:bid/stock/wastes/:id/undo":            "stock only",
	"POST /api/v1/merchant/branches/:bid/stock/return-requests/:id/reject": "a staff member's return request refused",
	"POST /api/v1/merchant/branches/:bid/stock/orders/:id/close":           "a purchase order closed, nothing paid",
	"POST /api/v1/merchant/branches/:bid/stock/openings/:id/undo":          "stock only",
	"POST /api/v1/merchant/branches/:bid/stock/items/:id/sell":             "a stock item sold as goods on the menu",
	"POST /api/v1/merchant/branches/:bid/stock/makes/:id/undo":             "stock only",
	"POST /api/v1/merchant/branches/:bid/stored-campaigns":                 "a top-up plan set up, no money taken",
	"POST /api/v1/merchant/branches/:bid/stored-campaigns/:id/status":      "a top-up plan on or off",
	"PUT /api/v1/merchant/branches/:bid/stored-campaigns/:id":              "a top-up plan changed",
	"POST /api/v1/merchant/branches/:bid/staff-quotes":                     "a price shown, nothing written",
	"POST /api/v1/merchant/branches/:bid/platform-orders/quote":            "a price shown, nothing written",
	"POST /api/v1/merchant/orders/:id/append/quote":                        "a price shown, nothing written",
	"POST /api/v1/merchant/branches/:bid/parcel/shipments/:id/cancel":      "only a shipment not yet paid",
	"POST /api/v1/merchant/branches/:bid/parcel/shipments/:id/claims":      "a claim opened; paying it is decide",
	"POST /api/v1/merchant/branches/:bid/parcel/claims/:id/revoke":         "a claim withdrawn",
	"POST /api/v1/merchant/branches/:bid/parcel/claims/:id/photos":         "photos",
	"POST /api/v1/merchant/branches/:bid/classes/:cid/seats/:sid/cancel":   "a seat cancelled: what the balance paid goes back, as on the desk",
	"POST /api/v1/merchant/branches/:bid/classes/:cid/cancel":              "a class cancelled: what the balance paid goes back, as on the desk",
	"POST /api/v1/merchant/branches/:bid/classes/:cid/no-shows":            "missed seats marked",
	"POST /api/v1/merchant/branches/:bid/group-schedules/:id/cancel":       "a group post not sent",
	"POST /api/v1/merchant/branches/:bid/group-runs/:id/close":             "a 商家拼单 closed now: its orders accepted together, or all refused when too few (what the balance paid goes back, as on the desk)",
	"POST /api/v1/merchant/branches/:bid/group-runs/:id/cancel":            "a 商家拼单 called off: each order refused, what the balance paid goes back, as on the desk",
	"POST /api/v1/merchant/branches/:bid/meetups/:id/cancel":               "a store's meetup called off: no money in it; a class's is called off on the timetable (MEETUP_CLASS_OFF)",
	"POST /api/v1/merchant/branches/:bid/meetups/:id/feed":                 "a store's meetup post to the plaza's feed (the word is feed, not fee)",
	"POST /api/v1/merchant/branches/:bid/homes/one/:code/feed":             "a store's home sent to the plaza's feed (the word is feed, not fee)",
	"POST /api/v1/merchant/branches/:bid/hire/applications/:id/reject":     "a job application",
	"POST /api/v1/merchant/branches/:bid/assistant/kb-runs/:id/undo":       "the assistant's notes",
	"POST /api/v1/merchant/orders/:id/cancel":                              "a stable write too (§6.2): what the balance paid goes back",
	"POST /api/v1/merchant/orders/:id/reject":                              "a stable write too (§6.2): what the balance paid goes back",
	"POST /api/v1/merchant/orders/:id/batches/:seq/reject":                 "a customer's add-on refused before it was taken",
	"POST /api/v1/merchant/service-orders/:id/cancel":                      "a booking cancelled: what the balance paid goes back",
	"POST /api/v1/merchant/service-orders/:id/no-show":                     "a booking missed: what the balance paid goes back",
	"POST /api/v1/merchant/service-orders/:id/undo-no-show":                "the booking back, nothing charged",
	"POST /api/v1/kitchen/voids/:id/ack":                                   "the kitchen saw a dish taken off",
	"POST /api/v1/merchant/orders/:id/undo-handoff":                        "a delivery taken back to the counter before the rider left, no money (DISPATCH_DESIGN §18)",
	"PUT /api/v1/merchant/branches/:bid/pay-settings":                      "which ways of paying the store takes",
	"PUT /api/v1/merchant/branches/:bid/items/:id/local-price":             "a price changed, like the menu page (§6.2 改价)",
	// the head office (§5.2)
	"POST /api/v1/hq/:mid/stored-campaigns":            "a top-up plan set up for the chain, no money taken",
	"PUT /api/v1/hq/:mid/stored-campaigns/:id":         "a top-up plan changed",
	"POST /api/v1/hq/:mid/stored-campaigns/:id/status": "a top-up plan on or off",
	"POST /api/v1/hq/:mid/publishes/:id/cancel":        "a hand-down of goods not yet done called off",
	"POST /api/v1/hq/:mid/price-plans":                 "a price plan for store groups, like the goods page",
	"PUT /api/v1/hq/:mid/price-plans/:id":              "a price plan changed",
	"PUT /api/v1/hq/:mid/price-plans-order":            "the price plans' order",
	"DELETE /api/v1/hq/:mid/price-plans/:id":           "a price plan removed",
}

func TestKeyRouteRules(t *testing.T) {
	s := NewServer(&app.App{}, config.Config{}, NewHub())
	routes := map[string]bool{}
	segs := map[string]bool{}
	var unseen []string
	for _, r := range s.Router().Routes() {
		mr := r.Method + " " + r.Path
		routes[mr] = true
		if rest, ok := strings.CutPrefix(r.Path, "/api/v1/merchant/branches/:bid/"); ok {
			seg, _, _ := strings.Cut(rest, "/")
			segs[seg] = true
		}
		rule := keyRouteRule(r.Method, r.Path, true)
		if rule != "" || r.Method == "GET" || !moneyish.MatchString(r.Path) {
			continue
		}
		if keyLookedAt[mr] == "" && keyMoneyFields[mr] == nil {
			unseen = append(unseen, mr)
		}
	}
	if len(unseen) > 0 {
		t.Fatalf("writes a key may call whose names sound like money: add them to keyMoneyRoutes, or to keyLookedAt with what they do\n  %s",
			strings.Join(unseen, "\n  "))
	}
	// every write of the back office is sorted: a new one fails here until
	// it is named as never, as money, or as a key's
	var unsorted []string
	for _, r := range s.Router().Routes() {
		if r.Method == "GET" || r.Method == "HEAD" {
			continue
		}
		if keyRouteRule(r.Method, r.Path, true) == keyUnlisted {
			unsorted = append(unsorted, r.Method+" "+r.Path)
		}
	}
	if len(unsorted) > 0 {
		t.Fatalf(`writes of the back office nobody sorted for keys. Read what each does, then name it in open_backoffice.go as never a key's (keyNeverRoutes, keyHQNeverRoutes: a person's, the owner's, customers' words, the platform's AI) or as money (keyMoneyRoutes, keyHQMoneyRoutes), or in open_backoffice_writes.go as a key's (keyWrites); docs/OPEN_API_DESIGN.md §6.3, §6.6
  %s`, strings.Join(unsorted, "\n  "))
	}
	// what keyWrites names is a write there is, and one a key may make: a
	// name that never or money already answers is a mistake
	for mr := range keyWrites {
		method, route, _ := strings.Cut(mr, " ")
		switch {
		case !routes[mr]:
			t.Errorf("keyWrites: no such route: %s", mr)
		case method == "GET" || method == "HEAD":
			t.Errorf("keyWrites names a read: %s", mr)
		case keyRouteRule(method, route, true) != "":
			t.Errorf("keyWrites names %s, which is %s", mr, keyRouteRule(method, route, true))
		}
	}
	// every route named is one there is
	named := []string{}
	for _, m := range []map[string]bool{keyMoneyRoutes, keyNeverRoutes, keyNeverAI, keyHQNeverRoutes, keyHQMoneyRoutes, keyMoneyOpen} {
		for mr := range m {
			named = append(named, mr)
		}
	}
	for mr := range keyMoneyFields {
		named = append(named, mr)
	}
	for mr := range keyLookedAt {
		named = append(named, mr)
	}
	for _, mr := range named {
		if !routes[mr] {
			t.Errorf("no such route: %s", mr)
		}
	}
	for _, r := range keyHQHeavy {
		named = append(named, "GET "+r)
	}
	// what a key with 动钱 may call is money, and only those (§6.6)
	for mr := range keyMoneyOpen {
		method, route, _ := strings.Cut(mr, " ")
		if keyRouteRule(method, route, false) != keyMoney && keyMoneyFields[mr] == nil {
			t.Errorf("keyMoneyOpen names %s, which is not money", mr)
		}
	}
	for _, seg := range keyNoContacts {
		if !segs[seg] {
			t.Errorf("keyNoContacts names %q, which no store route has", seg)
		}
	}

	for _, c := range []struct{ method, route, want string }{
		{"GET", "/api/v1/merchant/branches/:bid/orders", ""},
		{"POST", "/api/v1/merchant/orders/:id/accept", ""},
		{"POST", "/api/v1/kitchen/items/:id/:action", ""},
		{"POST", "/api/v1/merchant/orders/:id/refunds", keyMoney},
		{"POST", "/api/v1/merchant/branches/:bid/topups", keyMoney},
		{"PUT", "/api/v1/merchant/orders/:id/adjust", keyMoney},
		{"POST", "/api/v1/merchant/table-sessions/:id/close", ""}, // money with a discount (keyMoneyFields)
		{"POST", "/api/v1/merchant/orders/:id/overpaid-refunds", keyMoney},
		{"POST", "/api/v1/merchant/branches/:bid/open-keys", keyNever},
		{"GET", "/api/v1/merchant/branches/:bid/open-keys", keyNever},
		{"GET", "/api/v1/merchant/branches/:bid/events", keyNever},
		{"GET", "/api/v1/merchant/branches/:bid/chats", keyNever},
		{"GET", "/api/v1/merchant/branches/:bid/phone-account", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/staff", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/image-imports", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/hire/write", keyNever},
		{"GET", "/api/v1/merchant/branches/:bid/role-perms", keyNever},
		// 评估 96a6f25 第 2 批: the owner's own, a device paired, a person's word
		{"POST", "/api/v1/merchant/branches/:bid/open", keyNever},
		{"PUT", "/api/v1/merchant/branches/:bid/modes", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/platform-bindings/code", keyNever},
		{"PUT", "/api/v1/merchant/branches/:bid/commission/settings", keyNever},
		{"PUT", "/api/v1/merchant/branches/:bid/credit-limits", keyNever},
		{"POST", "/api/v1/merchant/tables/:id/devices", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/table-devices/:id/revoke", ""},
		{"POST", "/api/v1/merchant/branches/:bid/queue/screens", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/queue/screens/:id/revoke", ""},
		{"POST", "/api/v1/merchant/branches/:bid/training/signoffs/:id/:user", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/post-comments/:id/report", keyNever},
		{"POST", "/api/v1/merchant/branches/:bid/stickers/picked", keyNever},
		// a write nobody sorted is not a key's; a read is
		{"POST", "/api/v1/merchant/branches/:bid/not-sorted-yet", keyUnlisted},
		{"DELETE", "/api/v1/merchant/orders/:id/not-sorted-yet", keyUnlisted},
		{"PUT", "/api/v1/kitchen/not-sorted-yet", keyUnlisted},
		{"GET", "/api/v1/merchant/branches/:bid/not-sorted-yet", ""},
		{"GET", "/api/v1/me", keyNotBackOffice},
		{"POST", "/api/v1/auth/logout", keyNotBackOffice},
		{"GET", "/api/v1/hq/:mid/items", keyNotBackOffice},
		{"GET", "/api/v1/admin/merchants", keyNotBackOffice},
	} {
		if got := keyRouteRule(c.method, c.route, false); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.method, c.route, got, c.want)
		}
	}
	// a key with head office work (§5.2)
	for _, c := range []struct{ method, route, want string }{
		{"GET", "/api/v1/hq/:mid/items", ""},
		{"POST", "/api/v1/hq/:mid/items", ""},
		{"POST", "/api/v1/hq/:mid/publish", ""},
		{"GET", "/api/v1/hq/:mid/members", ""},
		{"POST", "/api/v1/hq/:mid/stored-campaigns", ""},
		{"GET", "/api/v1/hq/:mid/roles", keyNever},
		{"POST", "/api/v1/hq/:mid/roles", keyNever},
		{"GET", "/api/v1/hq/:mid/people", keyNever},
		{"PUT", "/api/v1/hq/:mid/perms", keyNever},
		{"POST", "/api/v1/hq/:mid/staff", keyNever},
		{"POST", "/api/v1/hq/:mid/stores", keyNever},
		{"POST", "/api/v1/hq/:mid/stores/:bid/close", keyNever},
		{"POST", "/api/v1/hq/:mid/image-imports", keyNever},
		{"POST", "/api/v1/hq/:mid/stored/terms", keyNever},
		{"POST", "/api/v1/hq/:mid/wallet", keyMoney},
		{"POST", "/api/v1/hq/:mid/interstore/settled", keyMoney},
		{"POST", "/api/v1/hq/:mid/not-sorted-yet", keyUnlisted},
		{"GET", "/api/v1/hq/:mid/not-sorted-yet", ""},
		{"GET", "/api/v1/me", keyNotBackOffice},
	} {
		if got := keyRouteRule(c.method, c.route, true); got != c.want {
			t.Errorf("hq %s %s: %q, want %q", c.method, c.route, got, c.want)
		}
	}
	for route, want := range map[string]bool{
		"/api/v1/merchant/branches/:bid":                      false,
		"/api/v1/merchant/branches/:bid/items/:id":            false,
		"/api/v1/merchant/branches/:bid/stock/receipts":       false,
		"/api/v1/merchant/branches/:bid/members":              true,
		"/api/v1/merchant/branches/:bid/orders":               true,
		"/api/v1/merchant/orders/:id":                         true,
		"/api/v1/kitchen/branches/:bid/board":                 true,
		"/api/v1/merchant/branches/:bid/open-keys-and-others": true,
		"/api/v1/hq/:mid/members":                             true,
		"/api/v1/hq/:mid/items":                               false,
		"/api/v1/hq/:mid/sales":                               false,
	} {
		if got := keyNeedsContacts(route); got != want {
			t.Errorf("contacts %s: %v", route, got)
		}
	}
}

// TestKeyNeverPresence: a key never says a person has the back office in
// view, nor asks whether a customer is online (docs/IM_UX_DESIGN.md §6.18).
func TestKeyNeverPresence(t *testing.T) {
	for _, r := range [][2]string{{"POST", "/api/v1/merchant/branches/:bid/presence"}, {"GET", "/api/v1/merchant/branches/:bid/orders/:oid/presence"}} {
		if got := keyRouteRule(r[0], r[1], false); got != keyNever {
			t.Fatalf("%s %s: %q", r[0], r[1], got)
		}
	}
}
