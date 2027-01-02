package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The back office's own API with a key (docs/OPEN_API_DESIGN.md §6.1, §6.3):
// a merchant's key may call what the store's back office calls, under
// /api/v1/merchant/… and /api/v1/kitchen/…, as the key's hidden account
// with the permissions ticked on it. It goes through the same door as the
// stable API (sign-in, limits, records) and is refused what a key never
// does (KEY_NOT_ALLOWED). Writes that move money need the key's 动钱
// switch, and only those in keyMoneyOpen are a key's (§6.6, batch 4); what
// they move counts against the key's daily cap in the functions themselves
// (app.keyMoneyMove). Every other write is a key's only when it is named in
// keyWrites (open_backoffice_writes.go): a write nobody looked at is
// refused, so the back office's new routes are closed to keys until they
// are sorted (评估 96a6f25 第 2 批).

// keyBackOffice are the parts of the API a key may call.
var keyBackOffice = []string{"/api/v1/merchant/", "/api/v1/kitchen/"}

// keyHeadOffice is the head office's API: a key the chain's boss gave head
// office work (api_keys.hq_perms) calls it too, only what is ticked (§5.2).
const keyHeadOffice = "/api/v1/hq/"

// keyHQNeverParts and keyHQNeverRoutes: at the head office a key never
// gives roles, adds people or sets the stores' permissions, opens or closes
// a store, reads a price list with the platform's model or accepts the
// stored value terms for the merchant (§6.3). Nor the head office brands'
// ads and their 推广金, as at a store (docs/MALL_ADS_DESIGN.md §17, §18.7).
var keyHQNeverParts = []string{"/roles", "/people", "/perms", "/staff", "/image-imports", "/stored/terms", "/tg/"}

var keyHQNeverRoutes = map[string]bool{
	"POST /api/v1/hq/:mid/stores":                true,
	"GET /api/v1/hq/:mid/stores/:bid/copy":       true,
	"GET /api/v1/hq/:mid/stores/:bid/close":      true,
	"POST /api/v1/hq/:mid/stores/:bid/close":     true,
	"POST /api/v1/hq/:mid/stores/:bid/stock-out": true,
	// the platform's fees are paid by the boss, as by the owner at a store
	// (docs/PLATFORM_FEE_DESIGN.md §13.4)
	"POST /api/v1/hq/:mid/fees/payments":              true,
	"POST /api/v1/hq/:mid/fees/payments/:id/withdraw": true,
	"POST /api/v1/hq/:mid/fees/proofs":                true,
}

// keyHQMoneyRoutes are the head office's writes that move money: the
// chain's wallet and the stores' accounts with each other settled (§6.6).
var keyHQMoneyRoutes = map[string]bool{
	"POST /api/v1/hq/:mid/wallet":             true,
	"POST /api/v1/hq/:mid/interstore/settled": true,
}

// keyHQHeavy are the head office's reports over every store: heavy (§7).
var keyHQHeavy = []string{"/api/v1/hq/:mid/overview", "/api/v1/hq/:mid/sales", "/api/v1/hq/:mid/finance", "/api/v1/hq/:mid/interstore"}

// keyNeverParts: routes with these in them are never a key's (§6.3).
var keyNeverParts = []string{
	// the keys themselves and the owner's own
	"/open-keys", "/open-usage", "/open-requests", "/role-perms", "/webhooks",
	// which features the store has: its owner's (docs/MERCHANT_FEATURES_DESIGN.md GJ3)
	"/features",
	// live updates: a key gets webhooks and GET /open/v1/events
	"/events",
	// customers' and staff's chats: their words stay out of the API
	"/chats", "/im/", "/support", "/rider-chats", "/messages", "/typing", "/chat-location", "/chat-order",
	"/chat-unfurl", "/chat-cards", "/memories", "/assist-cases",
	// and those with the store's customers on Telegram, its bot with them
	"/telegram",
	// the videos sent in a job application's conversation, in a customer
	// group and in a conversation about a home, as their words
	// (docs/CHAT_VIDEO_DESIGN.md 第 25、26 节, docs/HOMES_DESIGN.md §23.4)
	"/hire/applications/:id/videos", "/groups/:id/videos", "/homes/talks/:id/videos",
	// whether a number has a customer account: no list to check numbers against
	"/phone-account",
	// what spends the platform's AI tokens
	"/assistant/try", "/image-imports", "/translations/retranslate", "/translate",
	// a person at work: counting the drawer, their own requests, the notes
	// they write often (常用备注)
	"/shift-count", "/requests", "/note-memory",
	// managers' codes
	"/approvals",
	// 在线: a person with the page in view, not a program; and whether a
	// customer is online (docs/IM_UX_DESIGN.md §6.18)
	"/presence",
	// a customer's community page as a store sees it (docs/PROFILE_MOMENTS_DESIGN.md §8.4): a person tapping a picture, never a program going through customers
	"/customer-card",
	// who follows the store: a page read by a person, nothing to take away
	// (docs/FOLLOW_DESIGN.md GS74)
	"/branches/:bid/fans",
	// the numbers in the back office's menu, the chats' among them: a page's
	"/badges",
	// the 推广金, the owner's money paid ahead for the ads: the first
	// version has no ads in the open API (docs/MALL_ADS_DESIGN.md §17)
	"/tg/",
}

// keyNeverAI are the routes that ask a model on the platform's account:
// one loop would spend many tokens (§6.3).
var keyNeverAI = map[string]bool{
	"POST /api/v1/merchant/branches/:bid/hire/write":                    true,
	"POST /api/v1/merchant/branches/:bid/post-write":                    true,
	"POST /api/v1/merchant/branches/:bid/training/bank/ai":              true,
	"POST /api/v1/merchant/branches/:bid/training/manuals/:id/ai/quiz":  true,
	"POST /api/v1/merchant/branches/:bid/training/manuals/:id/ai/steps": true,
	"POST /api/v1/merchant/branches/:bid/parcel/parcels/:pid/label":     true,
}

// keyNoContacts are the parts of a store's back office that show no
// customer's phone, address or name: a key without 顾客联系方式 calls these
// and no others (§6.7), since the back office's answers are what its pages
// show. The stable API masks contacts instead.
var keyNoContacts = []string{
	"attendance", "booking-setup", "brand-code", "brands", "categories", "checklist-manuals", "checklist-marks",
	"checklist-photos", "checklist-refs", "checklist-runs", "checklist-settings", "checklist-templates", "checklists",
	"dine-desk", "discipline-settings", "domains", "facts", "good-names", "images", "items", "leave-adjust", "leave-types",
	"licences", "location", "mall", "media", "media-order", "menu", "menu-imports", "menu-langs",
	"menu-order", "modes", "onboarding", "open", "open-ordering", "option-template-order", "option-templates",
	"order-numbering", "pack-plans", "pay-options", "pay-settings", "pictures", "platforms", "promotion-trial", "promotions",
	"rota", "seo", "service-slots", "service-staff", "service-staff-order", "settings", "setup", "site", "staff",
	"staff-levels", "station-assignments", "stations", "stock", "store-rules", "stored-campaigns", "theme-fit", "themes",
	"training", "uploads", "work-shifts", "zone-batch", "zone-mode", "zone-order", "zones",
}

// keyNeedsContacts says whether a back-office route can show customers'
// contacts: everything outside keyNoContacts. Only GET … /branches/:bid
// itself (the store) is also free. At the head office only the members
// show customers.
func keyNeedsContacts(route string) bool {
	if strings.HasPrefix(route, keyHeadOffice) {
		return route == keyHeadOffice+":mid/members"
	}
	const base = "/api/v1/merchant/branches/:bid"
	if route == base {
		return false
	}
	rest, ok := strings.CutPrefix(route, base+"/")
	if !ok {
		return true
	}
	seg, _, _ := strings.Cut(rest, "/")
	return !slices.Contains(keyNoContacts, seg)
}

// keyNeverRoutes: staff accounts are made, removed and given passwords by
// people (§6.3).
var keyNeverRoutes = map[string]bool{
	"POST /api/v1/merchant/branches/:bid/staff":              true,
	"PATCH /api/v1/merchant/branches/:bid/staff/:id":         true,
	"DELETE /api/v1/merchant/branches/:bid/staff/:id":        true,
	"POST /api/v1/merchant/branches/:bid/staff/:id/password": true,
	"PUT /api/v1/merchant/branches/:bid/staff/:id/brands":    true,
	// taking an order off the store's lists and putting it back is a person's
	// (docs/ORDER_ACTIONS_DESIGN.md §5)
	"POST /api/v1/merchant/orders/:id/delete":  true,
	"POST /api/v1/merchant/orders/:id/restore": true,
	// the bags are counted by who has them in hand
	"PUT /api/v1/merchant/orders/:id/bags": true,
	// who says the bag is back at the store sees it there
	"POST /api/v1/merchant/orders/:id/back-to-counter": true,
	"POST /api/v1/merchant/orders/:id/unpack":          true,
	"POST /api/v1/merchant/orders/:id/back-to-kitchen": true,
	// a change of rider on the road is the desk's (docs/RIDER_SWAP_DESIGN.md Q14)
	"POST /api/v1/merchant/branches/:bid/riders/:rid/trouble":       true,
	"POST /api/v1/merchant/branches/:bid/riders/:rid/trouble/fixed": true,
	"POST /api/v1/merchant/branches/:bid/riders/:rid/swap":          true,
	"POST /api/v1/merchant/swaps/:id/take":                          true,
	"POST /api/v1/merchant/swaps/:id/cancel":                        true,
	// paying the platform's fee is the owner's own act: saying that a
	// transfer was made, its photo, taking that back
	// (docs/PLATFORM_FEE_DESIGN.md §4.7). A key is never the owner, and
	// reads the fee pages as before.
	"POST /api/v1/merchant/branches/:bid/fees/payments":              true,
	"POST /api/v1/merchant/branches/:bid/fees/payments/:id/withdraw": true,
	"POST /api/v1/merchant/branches/:bid/fees/proofs":                true,
	// where customers transfer to for a 商家拼单 paid first: a key changing
	// it would send their money elsewhere (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ43)
	"POST /api/v1/merchant/branches/:bid/pay-codes/files":  true,
	"PUT /api/v1/merchant/branches/:bid/pay-codes/:cid":    true,
	"DELETE /api/v1/merchant/branches/:bid/pay-codes/:cid": true,
	// the owner's own, which the back office gives to no one else: what a
	// key was refused as not the owner (OWNER_ONLY) it is told plainly
	// (评估 96a6f25 第 2 批). Opening and restoring the store, its ways of
	// selling and the opening guide; the platform's shops bound to it; the
	// terms of stored value and the merchant's membership asked for; the
	// staff's rules, leave, requests and shifts; what staff earn on sales
	// and what balances may owe; a parcel store's warehouses
	"POST /api/v1/merchant/branches/:bid/open":                                 true,
	"POST /api/v1/merchant/branches/:bid/open-ordering":                        true,
	"POST /api/v1/merchant/branches/:bid/restore":                              true,
	"PUT /api/v1/merchant/branches/:bid/modes":                                 true,
	"POST /api/v1/merchant/branches/:bid/onboarding/ack":                       true,
	"POST /api/v1/merchant/branches/:bid/onboarding/skip":                      true,
	"POST /api/v1/merchant/branches/:bid/onboarding/dismiss":                   true,
	"POST /api/v1/merchant/branches/:bid/prep/try-link":                        true,
	"POST /api/v1/merchant/branches/:bid/platform-bindings/code":               true,
	"DELETE /api/v1/merchant/branches/:bid/platform-bindings/:brand/:platform": true,
	"POST /api/v1/merchant/branches/:bid/marketing/terms":                      true,
	"POST /api/v1/merchant/branches/:bid/membership/ask":                       true,
	"POST /api/v1/merchant/branches/:bid/store-rules":                          true,
	"PUT /api/v1/merchant/branches/:bid/store-rules/:id":                       true,
	"PUT /api/v1/merchant/branches/:bid/discipline-settings":                   true,
	"POST /api/v1/merchant/branches/:bid/leave-adjust":                         true,
	"POST /api/v1/merchant/branches/:bid/leave-types":                          true,
	"PUT /api/v1/merchant/branches/:bid/leave-types/:id":                       true,
	"PUT /api/v1/merchant/branches/:bid/request-settings":                      true,
	"PUT /api/v1/merchant/branches/:bid/work-shifts":                           true,
	"PUT /api/v1/merchant/branches/:bid/commission/settings":                   true,
	"PUT /api/v1/merchant/branches/:bid/credit-limits":                         true,
	"POST /api/v1/merchant/branches/:bid/parcel/warehouses":                    true,
	"PUT /api/v1/merchant/branches/:bid/parcel/warehouses/:id":                 true,
	// whether the store takes a platform's orders that it delivers itself:
	// the owner's switch (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.4)
	"PUT /api/v1/merchant/branches/:bid/platform-bindings/:brand/:platform/store-delivery": true,
	// a code that signs a device in (a table's tablet, a queue screen): the
	// device stays signed in after the key is gone, so a person standing at
	// it pairs it. Taking a device off stays a key's.
	"POST /api/v1/merchant/tables/:id/devices":          true,
	"POST /api/v1/merchant/branches/:bid/queue/screens": true,
	// a person's word: the trainer who watched someone do the task, and
	// what is said to the platform's reviewers (a report, an appeal)
	"POST /api/v1/merchant/branches/:bid/training/signoffs/:id/:user":  true,
	"POST /api/v1/merchant/branches/:bid/hire/applications/:id/report": true,
	"POST /api/v1/merchant/branches/:bid/hire/actions/:id/appeal":      true,
	"POST /api/v1/merchant/branches/:bid/post-comments/:id/report":     true,
	"POST /api/v1/merchant/branches/:bid/meetups/:id/report":           true,
	"POST /api/v1/merchant/branches/:bid/post-actions/:id/appeal":      true,
	"POST /api/v1/merchant/branches/:bid/homes/talks/:id/report":       true,
	"POST /api/v1/merchant/branches/:bid/homes/actions/:id/appeal":     true,
	// a visit, the answer to what a visitor said, whether they came, a home
	// sent to one who wants: words to a customer (docs/HOMES_DESIGN.md FY35–FY44)
	"POST /api/v1/merchant/branches/:bid/homes/viewings/:id":        true,
	"POST /api/v1/merchant/branches/:bid/homes/viewings/:id/reply":  true,
	"POST /api/v1/merchant/branches/:bid/homes/viewings/:id/came":   true,
	"POST /api/v1/merchant/branches/:bid/homes/wanted/:code/answer": true,
	// the papers of a home, a person's to send to the platform (FY59)
	"POST /api/v1/merchant/branches/:bid/homes/one/:code/check/files":      true,
	"DELETE /api/v1/merchant/branches/:bid/homes/one/:code/check/files/:n": true,
	"POST /api/v1/merchant/branches/:bid/homes/one/:code/check":            true,
	"DELETE /api/v1/merchant/branches/:bid/homes/one/:code/check":          true,
	// a person's own stickers (the ones they keep and used last), like the
	// notes they write often
	"POST /api/v1/merchant/branches/:bid/stickers/picked":    true,
	"POST /api/v1/merchant/branches/:bid/stickers/:id/fav":   true,
	"DELETE /api/v1/merchant/branches/:bid/stickers/:id/fav": true,
}

// keyNeverFields are writes a key may make, but never with these fields
// set: a key marks an applicant hired, and the member of staff's account
// that the hire page makes with it is a person's to make, like the staff
// page's (§6.3). Set is present and neither null nor false.
var keyNeverFields = map[string][]string{
	"POST /api/v1/merchant/branches/:bid/hire/applications/:id/hire": {"add_staff"},
}

// keyMoneyParts and keyMoneyRoutes are the back office's writes that move
// money (§6.6): refunds, checkout discounts, payments taken or given back,
// stored value, cash, the staff's money, suppliers paid, platform charges.
// A key calls those in keyMoneyOpen, with 动钱 on and within its daily cap;
// never the others.
var keyMoneyParts = []string{
	"/topups", "/stored/", "/cash-collections", "/staff-money", "/payroll", "/staff-actions", "/tips/",
	"/refunds", "/platform-fees", "/platform-deductions", "/platform-commission", "/platform-payouts",
}

var keyMoneyRoutes = map[string]bool{
	"POST /api/v1/merchant/orders/:id/overpaid-refunds":            true,
	"POST /api/v1/merchant/branches/:bid/parcel/claims/:id/decide": true,
	"POST /api/v1/merchant/orders/:id/adjust-preview":              true,
	"PUT /api/v1/merchant/orders/:id/adjust":                       true,
	"PUT /api/v1/merchant/orders/:id/payment":                      true,
	// a customer's transfer for a 商家拼单 said to have come: the order paid (SJ45)
	"POST /api/v1/merchant/branches/:bid/group-runs/:id/orders/:oid/pay": true,
	// a friend's transfer for a customer's order said to have come (docs/PAY_FOR_ME_DESIGN.md DF8)
	"POST /api/v1/merchant/orders/:id/pay-ask":      true,
	"POST /api/v1/merchant/orders/:id/aftersale":    true,
	"POST /api/v1/merchant/orders/:id/close-failed": true,
	"POST /api/v1/merchant/orders/:id/credit":       true,
	"POST /api/v1/merchant/orders/:id/credit-code":  true,
	// a customer's store balance at the desk and the table: looked up, a
	// code texted to spend it (docs/BALANCE_FIRST_DESIGN.md Q2, Q3)
	"POST /api/v1/merchant/branches/:bid/customer-balance":                 true,
	"POST /api/v1/merchant/branches/:bid/credit-code":                      true,
	"GET /api/v1/merchant/table-sessions/:id/credit-guests":                true,
	"POST /api/v1/merchant/branches/:bid/customer-auto/close":              true,
	"POST /api/v1/merchant/order-items/:id/void":                           true,
	"POST /api/v1/merchant/order-items/:id/void-quote":                     true,
	"POST /api/v1/merchant/bill-items/:id/:action":                         true,
	"PUT /api/v1/merchant/branches/:bid/reconcile/cash-count":              true,
	"POST /api/v1/merchant/branches/:bid/classes/:cid/card-pay":            true,
	"POST /api/v1/merchant/branches/:bid/packs":                            true,
	"POST /api/v1/merchant/branches/:bid/packs/:id/confirm":                true,
	"POST /api/v1/merchant/branches/:bid/packs/:id/refund":                 true,
	"POST /api/v1/merchant/branches/:bid/packs/:id/cancel":                 true,
	"POST /api/v1/merchant/branches/:bid/parcel/shipments/:id/pay":         true,
	"POST /api/v1/merchant/branches/:bid/parcel/shipments/:id/confirm-pay": true,
	"POST /api/v1/merchant/branches/:bid/parcel/shipments/:id/requote":     true,
	"POST /api/v1/merchant/service-orders/:id/pay":                         true,
	"POST /api/v1/merchant/service-orders/:id/to-pay":                      true,
	"POST /api/v1/merchant/service-orders/:id/checkout-preview":            true,
	"POST /api/v1/merchant/branches/:bid/stock/suppliers/:id/money":        true,
	"POST /api/v1/merchant/branches/:bid/stock/supplier-moves/:id/undo":    true,
	"POST /api/v1/merchant/branches/:bid/stock/receipts/:id/correct":       true,
	// a rider back at the store: cash taken at the door, the cash handed in
	// (docs/DISPATCH_DESIGN.md PS2, PS3)
	"POST /api/v1/merchant/branches/:bid/riders/:rid/back":    true,
	"POST /api/v1/merchant/branches/:bid/riders/:rid/hand-in": true,
	"POST /api/v1/merchant/branches/:bid/riders/:rid/finish":  true,
	// the riders' change float: the drawer's cash (LQ8, LQ9)
	"POST /api/v1/merchant/branches/:bid/riders/:rid/float/return": true,
	"POST /api/v1/merchant/rider-floats/:id/settle":                true,
	// an order sent with an outside courier: what the courier charged is
	// written down (docs/DISPATCH_DESIGN.md PS5, PS6)
	"POST /api/v1/merchant/orders/:id/courier":        true,
	"POST /api/v1/merchant/orders/:id/courier/hand":   true,
	"POST /api/v1/merchant/orders/:id/courier/done":   true,
	"POST /api/v1/merchant/orders/:id/courier/cancel": true,
	// what was written down of the courier: its fee and who pays it
	// (docs/COURIER_PICKUP_DESIGN.md §3.3, §14.1)
	"PATCH /api/v1/merchant/orders/:id/courier": true,
	// a courier that brought it back gets what it paid back (SB1)
	"POST /api/v1/merchant/orders/:id/courier/fail": true,
}

// keyMoneyFields are writes that move money only with some fields: a
// manual order, a table's checkout or a parcel handed over with a discount
// at checkout, a stock receipt paid there and then or paying a staff
// member's purchase, a return (or a member of staff's ask made one) the
// supplier refunded on the spot. Any of these present and not null is money
// (§6.6). A table's checkout without a discount takes the guests' payment:
// the table's people do that.
var keyMoneyFields = map[string][]string{
	"POST /api/v1/merchant/branches/:bid/staff-orders":                   {"adjust", "credit"},
	"POST /api/v1/merchant/table-sessions/:id/close":                     {"adjust"},
	"POST /api/v1/merchant/branches/:bid/parcel/shipments/:id/hand-over": {"adjust"},
	"POST /api/v1/merchant/branches/:bid/stock/receipts":                 {"pay", "staff_request_id"},
	"POST /api/v1/merchant/branches/:bid/stock/returns":                  {"refund"},
	// a member of staff's ask, sent back to the supplier with the money on
	// the spot: the same return (review d70f746 B34-2)
	"POST /api/v1/merchant/branches/:bid/stock/return-requests/:id/return": {"refund"},
}

// keyMoneyOpen are the money writes a key with 动钱 on may call (§6.6):
// refunds by dish or of the whole order (to a balance too), voids, the
// discount at checkout (on an order, a manual order, a table's checkout),
// answering an after-sales request, and the platform's charges and what it
// took back. Each counts what it moves against the key's daily cap.
var keyMoneyOpen = map[string]bool{
	"POST /api/v1/merchant/orders/:id/refunds":              true,
	"POST /api/v1/merchant/order-items/:id/void-quote":      true,
	"POST /api/v1/merchant/order-items/:id/void":            true,
	"POST /api/v1/merchant/bill-items/:id/:action":          true,
	"POST /api/v1/merchant/orders/:id/adjust-preview":       true,
	"PUT /api/v1/merchant/orders/:id/adjust":                true,
	"POST /api/v1/merchant/branches/:bid/staff-orders":      true,
	"POST /api/v1/merchant/table-sessions/:id/close":        true,
	"POST /api/v1/merchant/orders/:id/aftersale":            true,
	"POST /api/v1/merchant/orders/:id/platform-fees":        true,
	"DELETE /api/v1/merchant/orders/:id/platform-fees/:fid": true,
	"POST /api/v1/merchant/orders/:id/platform-deductions":  true,
	// stored value (batch 4 下)
	"POST /api/v1/merchant/branches/:bid/topups":              true,
	"POST /api/v1/merchant/branches/:bid/topups/:id/confirm":  true,
	"POST /api/v1/merchant/branches/:bid/topups/:id/revoke":   true,
	"POST /api/v1/merchant/branches/:bid/stored/:cid/cashout": true,
}

// keyBodyField is one field of a body as it was sent.
type keyBodyField struct {
	name  string
	value string
}

// keyBodyFields reads the body's fields and puts the body back. They are
// what the handler's binding reads: the first JSON value of the body,
// whatever comes after it, and every field as often as it was sent. (What
// the check could not read, or read otherwise, once went past it and to the
// handler: review d70f746 B34-1.) A body that is not an object has none, and
// one that breaks off has what was read: the handler answers those.
func keyBodyFields(c *gin.Context) []keyBodyField {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []keyBodyField
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok {
			break
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			break
		}
		out = append(out, keyBodyField{name, strings.TrimSpace(string(v))})
	}
	return out
}

// keyBodyHas says whether the body has one of the fields with a value that
// counts. A field is matched as the handler's binding matches it, without
// regard to case ("Pay" is pay: review a8647ba B-1).
func keyBodyHas(c *gin.Context, fields []string, counts func(v string) bool) bool {
	for _, x := range keyBodyFields(c) {
		if !counts(x.value) {
			continue
		}
		for _, f := range fields {
			if strings.EqualFold(x.name, f) {
				return true
			}
		}
	}
	return false
}

// keyBodyMoves is for a route in keyMoneyFields: a field there and not null.
func keyBodyMoves(c *gin.Context, fields []string) bool {
	return keyBodyHas(c, fields, func(v string) bool { return v != "null" })
}

// keyBodySets is for a route in keyNeverFields: a field there and neither
// null nor false, so a page's {"add_staff": false} stays a key's.
func keyBodySets(c *gin.Context, fields []string) bool {
	return keyBodyHas(c, fields, func(v string) bool { return v != "null" && v != "false" })
}

// Why a key may not call a route.
const (
	keyNotBackOffice = "not_back_office"
	keyNever         = "never"
	keyMoney         = "money"
	// keyMoneyOff: a money write a key may make, with 动钱 on
	keyMoneyOff = "money_off"
	// keyUnlisted: a write nobody has sorted for keys yet (keyWrites)
	keyUnlisted = "unlisted"
	// keyReadOnly: any write, for a key the owner made read-only
	keyReadOnly = "read_only"
)

// keyRouteRule says whether a key may call the route, and if not why; hq
// says the key has head office work.
func keyRouteRule(method, route string, hq bool) string {
	mr := method + " " + route
	if strings.HasPrefix(route, keyHeadOffice) {
		switch {
		case !hq:
			return keyNotBackOffice
		case keyHQNeverRoutes[mr]:
			return keyNever
		case keyHQMoneyRoutes[mr]:
			return keyMoney
		}
		for _, p := range keyHQNeverParts {
			if strings.Contains(route, p) {
				return keyNever
			}
		}
		return keyWriteRule(method, mr)
	}
	in := false
	for _, p := range keyBackOffice {
		if strings.HasPrefix(route, p) {
			in = true
		}
	}
	if !in {
		return keyNotBackOffice
	}
	if keyNeverRoutes[mr] || keyNeverAI[mr] {
		return keyNever
	}
	for _, p := range keyNeverParts {
		if strings.Contains(route, p) {
			return keyNever
		}
	}
	// a route named in keyMoneyRoutes is a key's only with 动钱, a read too
	// (the balances of a table's guests): read after the GETs were let
	// through, the GETs named there were never looked at (review 21f1e0c
	// B31+B32-3)
	if keyMoneyRoutes[mr] {
		return keyMoney
	}
	if method == http.MethodGet || method == http.MethodHead {
		return ""
	}
	for _, p := range keyMoneyParts {
		if strings.Contains(route, p) {
			return keyMoney
		}
	}
	return keyWriteRule(method, mr)
}

// keyWriteRule is the last word on a route that is neither never nor
// money: a read is a key's, a write only when keyWrites names it.
func keyWriteRule(method, mr string) string {
	if method == http.MethodGet || method == http.MethodHead || keyWrites[mr] {
		return ""
	}
	return keyUnlisted
}

// keyMayMove says whether a key may make this money write (§6.6): one of
// keyMoneyOpen, with 动钱 on; it answers the refusal itself. fields are the
// fields that made the write money, if that is why.
func (s *Server) keyMayMove(c *gin.Context, oc *openContext, route string, fields []string) bool {
	mr := c.Request.Method + " " + route
	d := map[string]any{"route": mr}
	if fields != nil {
		d["fields"] = fields
	}
	switch {
	case !keyMoneyOpen[mr]:
		d["why"] = keyMoney
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this moves money in a way a key may not; do it in the back office", d))
		return false
	case !oc.caller.Key.Money:
		d["why"] = keyMoneyOff
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this moves money: the owner turns on 动钱 on the key", d))
		return false
	}
	return true
}

// keyToken is the request's key, when what it signs in with is one.
func keyToken(c *gin.Context) string {
	t := bearer(c)
	if _, ok := app.OpenKeyShape(t); ok {
		return t
	}
	return ""
}

// keyAtBackOffice is requireUser for a key: the open API's door, then the
// back office's routes as the key's account.
func (s *Server) keyAtBackOffice(c *gin.Context, token string) {
	start := time.Now()
	route := c.FullPath()
	oc := s.openRecord(c, start, route)
	defer oc.done()
	class := classRead
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		class = classWrite
	}
	if strings.Contains(route, "/export") || wantsXLSX(c) || slices.Contains(keyHQHeavy, route) {
		class = classHeavy
	}
	release, ok := s.openAdmit(c, oc, token, class, start)
	if !ok {
		return
	}
	defer release()
	if bid, err := strconv.ParseInt(c.Param("bid"), 10, 64); err == nil {
		c.Set("open_branch", bid)
	}
	hq := oc.caller != nil && oc.caller.User != nil && len(oc.caller.User.HQ) > 0
	switch keyRouteRule(c.Request.Method, route, hq) {
	case keyNotBackOffice:
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "a key calls the stable API (/open/v1), the store's back office (/api/v1/merchant, /api/v1/kitchen) and, with head office work ticked by the chain's boss, the head office (/api/v1/hq) only",
			map[string]any{"route": c.Request.Method + " " + route, "why": keyNotBackOffice}))
		return
	case keyNever:
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "a key may not do this: it is a person's, the owner's, or customers' words",
			map[string]any{"route": c.Request.Method + " " + route, "why": keyNever}))
		return
	case keyMoney:
		if !s.keyMayMove(c, oc, route, nil) {
			return
		}
	case keyUnlisted:
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "a key may not make this write of the back office yet: nobody has sorted it for keys; use /open/v1, or do it in the back office",
			map[string]any{"route": c.Request.Method + " " + route, "why": keyUnlisted}))
		return
	}
	if f := keyNeverFields[c.Request.Method+" "+route]; f != nil && keyBodySets(c, f) {
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "a key may not do this: it is a person's, the owner's, or customers' words",
			map[string]any{"route": c.Request.Method + " " + route, "why": keyNever, "fields": f}))
		return
	}
	if f := keyMoneyFields[c.Request.Method+" "+route]; f != nil && keyBodyMoves(c, f) && !s.keyMayMove(c, oc, route, f) {
		return
	}
	// the back office shows customers' contacts as they are: a key that may
	// not see them stays where none are (§6.7)
	if !oc.caller.Key.PII && keyNeedsContacts(route) {
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this part of the back office shows customers' contacts; turn on 顾客联系方式 on the key, or use /open/v1",
			map[string]any{"route": c.Request.Method + " " + route, "why": "customer_contacts"}))
		return
	}
	// a key has its permissions and nothing more: no manager's code (§6.6)
	if c.GetHeader("X-Approval") != "" {
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "a key cannot use a manager's code; the owner ticks the permission on the key instead",
			map[string]any{"why": "approval"}))
		return
	}
	// the merchant can only look for what it owes the platform: so can its key
	if !s.feeGate(c) {
		return
	}
	if writes(c) {
		defer s.App.StaffWriting(oc.caller.User)()
		defer s.forgetKept(c, oc.caller.User)
	}
	c.Next()
}
