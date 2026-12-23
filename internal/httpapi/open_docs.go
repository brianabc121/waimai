package httpapi

import (
	"slices"
	"strings"

	"github.com/brianabc121/waimai/internal/app"
)

// openQueryDoc is one query parameter of a stable read, for openapi.json and
// the developers' page (docs/OPEN_API_DESIGN.md §6.9).
type openQueryDoc struct {
	Name, Type, Description string
}

// openQueryDocs: the reads that take query parameters, by "METHOD path" as
// they were registered. TestOpenQueryDocs checks every route here exists.
func openQueryDocs() map[string][]openQueryDoc {
	limit := openQueryDoc{"limit", "integer", "how many to a page, 1 to 100; 50 when left out"}
	cursor := openQueryDoc{"cursor", "string", "next_cursor of the page before"}
	brand := openQueryDoc{"brand_id", "string", "the brand, when the store has several; its first one when left out"}
	from := openQueryDoc{"from", "string", "a business day of the store (2026-12-15); today when left out"}
	to := openQueryDoc{"to", "string", "the last day, at most 31 days after from; today when left out"}
	days := []openQueryDoc{from, to}
	return map[string][]openQueryDoc{
		"GET /open/v1/stores/:store/orders": {
			{"status", "string", "comma separated: " + strings.Join(app.OpenStatuses, ", ")},
			{"kind", "string", "goods, service or parcel"},
			{"updated_since", "string", "RFC 3339: the orders changed after it, oldest change first; not with created_from or created_to. A change is stamped when its transaction starts and can show up a little later, so start each pull 5 minutes before the last updated_at you saw and drop what you already have"},
			{"created_from", "string", "RFC 3339; with neither end, the last 7 days"},
			{"created_to", "string", "RFC 3339; with created_to alone, the 7 days before it"},
			limit, cursor},
		"GET /open/v1/stores/:store/members": {brand,
			{"q", "string", "a name or member number; with the key's customer contacts also a phone number, contact, address or note (without them a phone number is 403 CUSTOMER_CONTACTS_OFF)"},
			{"status", "string", "active or temp; both when left out"},
			{"sort", "string", "new (the default), recent, orders or spent"},
			limit, cursor},
		"GET /open/v1/stores/:store/members/:no":        {brand},
		"GET /open/v1/stores/:store/members/:no/orders": {brand, limit, cursor},
		"GET /open/v1/stores/:store/stock/moves": {
			{"kind", "string", "only moves of this kind (receive, sale, …)"},
			{"stock_item_id", "string", "only this stock item's"},
			limit, cursor},
		"GET /open/v1/stores/:store/attendance":             days,
		"GET /open/v1/stores/:store/reports/daily":          days,
		"GET /open/v1/stores/:store/reports/items":          days,
		"GET /open/v1/stores/:store/reports/reconciliation": days,
		"GET /open/v1/stores/:store/reports/bills": append(slices.Clone(days),
			openQueryDoc{"filter", "string", "only the orders with: coupon (any coupon), none (no discount), or one kind of discount (promotion, dish_promotion, store_free, store_threshold, store_delivery, platform_free)"}),
		"GET /open/v1/stores/:store/reports/bills/summary": days,
		"GET /open/v1/stores/:store/reports/shifts":        days,
		"GET /open/v1/stores/:store/topups": {
			{"status", "string", "pending: the top-ups waiting to be paid; left out, those paid lately"},
			{"code", "string", "the customer's own code: their waiting top-up"}},
		"GET /open/v1/stores/:store/customers/:customer/stored-cashout": {
			{"reason", "string", "customer (the default) or store: who asked for the money back"}},
		"GET /open/v1/webhooks/:webhook/deliveries": {
			{"status", "string", "ok, failed or pending"},
			{"page", "integer", "1 for the newest 50"}},
		"GET /open/v1/events": {
			{"since", "string", "an event's id (evt_1532): the events after it; the oldest of the last 30 days when left out"},
			{"types", "string", "comma separated event types; every type the key may hear when left out"},
			{"store_id", "string", "only this store's"},
			limit},
	}
}
