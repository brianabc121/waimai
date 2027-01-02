package httpapi

import (
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 关掉的功能后端也拦 (docs/MERCHANT_FEATURES_DESIGN.md GJ8, §13): a write of
// the pages of a feature the store has off answers 403 FEATURE_OFF, the
// stable API's too; reads stay, for what was done while it was on.

// featureSegs: the first part of a store's back office address after
// /merchant/branches/:bid/ → the feature whose pages make those writes.
// Every part is here or in basicSegs (TestFeatureRoutesSorted).
var featureSegs = map[string]string{
	// 点单和订单
	"platform-bindings": "platform", "platform-item-maps": "platform", "platform-orders": "platform",
	"platform-pushes": "platform", "platform-unmatched": "platform", "platforms": "platform",
	// 外卖下单: an order staff make for a customer, and its price before
	"staff-orders": "delivery_orders", "staff-quotes": "delivery_orders",
	"queue":    "queue",
	"stations": "kitchen_plus", "station-assignments": "kitchen_plus", "progress": "kitchen_plus",
	"voids": "voids_log",
	"stats": "stats",
	// 配送: the store's own riders (the rider bar's back, hand-in, change
	// and breakdowns), the dispatch desk, their chats, the addresses
	"riders":         "own_riders",
	"dispatch":       "dispatch",
	"rider-chats":    "rider_chat",
	"delivery-stats": "delivery_stats", "customer-addresses": "delivery_stats",
	// 员工
	"training":   "training",
	"checklists": "checklists", "checklist-manuals": "checklists", "checklist-marks": "checklists",
	"checklist-photos": "checklists", "checklist-refs": "checklists", "checklist-runs": "checklists",
	"checklist-settings": "checklists", "checklist-templates": "checklists",
	"rota":       "rota",
	"hire":       "hiring",
	"attendance": "attendance",
	"role-perms": "roles",
	// 申请审批和奖惩: the requests, the staff's money (paid out, handed back,
	// the month's sheet), leave, the letters and the store's rules; turned
	// off, nothing waits and nobody's account is open (GJ6), reads stay
	"requests": "requests", "request-settings": "requests", "request-files": "requests", "receipts": "requests",
	"leave": "requests", "leave-adjust": "requests", "leave-types": "requests",
	"staff-money": "requests", "staff-ledger": "requests", "payroll": "requests",
	"staff-actions": "requests", "action-files": "requests", "discipline-settings": "requests", "store-rules": "requests",
	// 班次和交班点钞: the times (switched on the 进阶功能 page), the counts, the report
	"work-shifts": "work_shifts", "shift-count": "work_shifts", "shift-report": "work_shifts",
	// 业绩提成
	"commission": "commission",
	// 库存
	"stock": "stock",
	// 会员和营销
	"card-sends": "card_sends", "card-picks": "card_sends", "card-recipients": "card_sends",
	"groups": "groups", "group-bans": "groups", "group-codes": "groups", "group-gift": "groups",
	"group-perks": "groups", "group-receipt": "groups", "group-schedules": "groups", "group-stats": "groups",
	// 优惠活动和券: the coupons of the page (its promotions share their
	// address with 商品营销's, and are held by their kind, promoFeatureHeld)
	"coupons": "promos",
	// 充值送 (its top-ups are held by the app, the counter keeps what was
	// begun: topups), 次卡 (its sales likewise: packs), 竞价推广
	"stored-campaigns": "stored", "pack-plans": "packs", "tg": "tg",
	// 拼单
	"group-runs": "group_runs", "run-codes": "group_runs", "run-goods": "group_runs", "run-places": "group_runs",
	"run-code-receipt": "group_runs",
	// 广场
	"posts": "posts", "post-actions": "posts", "post-comments": "posts", "post-nudge": "posts",
	"post-seen": "posts", "post-videos": "posts", "post-write": "posts", "fans": "posts", "follow-gift": "posts",
	"meetups": "meetups", "meetup-picks": "meetups", "meetup-seen": "meetups",
	"yp": "yp", "yp-claim": "yp", "yp-claimable": "yp",
	"homes": "homes",
	// 店铺和接入
	"media": "decor", "media-order": "decor", "themes": "decor", "theme-fit": "decor", "theme-volunteer": "decor",
	"domains": "site_link", "seo": "site_link",
	"brands": "brands", "brand-code": "brands",
	"assistant": "assistant", "assist-cases": "assistant",
	"open-keys": "open_api", "webhooks": "open_api", "open-requests": "open_api", "open-usage": "open_api",
}

// basicSegs are the parts of the back office every store has: 普通版. Some
// are a feature's page but written from a basic one as well: 会员 (外卖下单 adds and changes members); promotions are 优惠's and 商品营销's both, held by
// their kind; the counter's top-ups and cards (topups, packs) are held by
// the app where one begins, what was begun is finished, paid back, undone;
// 店铺余额 (credit, stored) is looked at and paid back whatever is on.
var basicSegs = []string{
	"address-hints", "address-parse", "approvals", "approvers", "badges", "bills", "booking-setup",
	"booking-trust", "cash-collections", "categories", "chat-auto-reply", "chat-cards", "chat-location", "chat-order",
	"chat-quick-replies", "chat-setup", "chat-unfurl", "chats", "classes", "credit", "credit-code",
	"credit-limits", "customer-auto", "customer-balance", "customer-card", "desk-zones", "dine-desk",
	"events", "facts", "features", "fees", "good-names", "help", "home-day",
	"home-help", "hq-settings", "im", "image-imports", "images", "imports", "items",
	"licences", "location", "mall", "marketing", "member-list", "members", "membership", "menu",
	"menu-imports", "menu-langs", "menu-order", "modes", "onboarding", "open", "open-ordering", "option-template-order",
	"option-templates", "order-lookup", "order-numbering", "orders", "pack-lookup", "packs", "parcel",
	"pay-codes", "pay-files", "pay-options", "pay-settings", "phone-account", "pictures", "post-names",
	"prep", "presence", "profile-cards", "profile-forms", "promotion-trial", "promotions", "reconcile",
	"record-photos", "reports", "restore", "rooms",
	"service-board", "service-desk", "service-estimate",
	"service-examples", "service-locks", "service-orders", "service-records", "service-slots", "service-staff",
	"service-staff-order", "settings", "settlements", "setup", "site", "staff",
	"staff-levels", "stickers",
	"stored", "support", "table-devices", "tables", "telegram", "tips", "topups",
	"translations", "trips", "uploads", "venues", "videos", "wallet-days", "wallet-ledger",
	"zone-batch", "zone-mode", "zone-order", "zones",
}

// openStore: the stable API's stores; of its writes only 库存's are a
// feature's. A store with 商家 API off is not reached by a key at all
// (app.OpenCaller, GJ32).
const openStore = "/open/v1/stores/:store/"

// featureKept are the writes of a feature's pages that settle what was
// done while it was on, and stay when it is off (GJ7): money the customers
// paid for a group order is still taken or given back, 推广金 asked back.
var featureKept = []string{
	"POST " + bo + "group-runs/:id/cancel", "POST " + bo + "group-runs/:id/orders/:oid/pay",
	// 推广金 is asked back, a plan stopped, a click disputed; estimating
	// writes nothing
	"POST " + bo + "tg/refunds", "POST " + bo + "tg/refunds/:id/withdraw", "POST " + bo + "tg/topups/:id/withdraw",
	"POST " + bo + "tg/plans/:brand/stop", "POST " + bo + "tg/channels/:channel/brands/:brand/stop",
	"POST " + bo + "tg/clicks/:id/appeal", "POST " + bo + "tg/plans/:brand/estimate",
}

// kitchenRoutes: the kitchen screen's and the workbench's stations and
// packing counter (厨房, §22): a dish marked, a ticket packed, a void seen;
// and the order page's 退回后厨. The order page's 做好了 is the other way
// round: only with 厨房 off (app.MadeHere)
const kitchenRoutes = "/api/v1/kitchen/"

// riderOrderRoutes: an order given to one of the store's riders, taken off
// them, back to the counter, sent again, failed on their way (配送, §22.3).
// 叫跑腿 and giving the bag to the courier are the basics'
var riderOrderRoutes = []string{"assign-rider", "unassign", "undo-handoff", "redeliver", "staff-fail"}

// staffOrderRoutes: what staff add for a customer to an order (外卖下单's
// 加单) or a table (堂食下单's rounds), §22.2. A guest's round at the table
// (扫码下单, app.AddBatch) and a customer's own 加单 are theirs, not these
var staffOrderRoutes = map[string]string{
	"/api/v1/merchant/orders/:id/append":          "delivery_orders",
	"/api/v1/merchant/orders/:id/append/quote":    "delivery_orders",
	"/api/v1/merchant/table-sessions/:id/batches": "dine_orders",
	// a table's own tablet is for the guests to order on
	"/api/v1/merchant/tables/:id/devices": "scan_orders",
}

// routeFeature is the feature whose pages make the writes of a route, ""
// for the basics.
func routeFeature(method, route string) string {
	if slices.Contains(featureKept, method+" "+route) {
		return ""
	}
	if strings.HasPrefix(route, kitchenRoutes) || route == "/api/v1/merchant/orders/:id/back-to-kitchen" {
		return "kitchen"
	}
	if key := staffOrderRoutes[route]; key != "" {
		return key
	}
	if rest, ok := strings.CutPrefix(route, "/api/v1/merchant/orders/:id/"); ok && slices.Contains(riderOrderRoutes, rest) {
		return "own_riders"
	}
	if rest, ok := strings.CutPrefix(route, bo); ok {
		seg, _, _ := strings.Cut(rest, "/")
		return featureSegs[seg]
	}
	if rest, ok := strings.CutPrefix(route, openStore); ok && strings.HasPrefix(rest, "stock/") {
		return "stock"
	}
	return ""
}

// featureHeld is permError's part of it: the write is of a feature the
// store has off. A business with no features (only hires or lists homes,
// GJ20) is not held.
func featureHeld(c *gin.Context, u *app.User, branchID int64) error {
	if !writes(c) {
		return nil
	}
	if key := routeFeature(c.Request.Method, c.FullPath()); key != "" && u.FeatureOff(branchID, key) {
		return app.ErrFeatureOff(key)
	}
	return nil
}

// workSegs: the workbench's writes of a feature, after /api/v1/work/. They
// name no store: the person's are read from the sign-in.
var workSegs = map[string]string{
	"checklist-marks": "checklists", "checklist-photos": "checklists", "checklist-scan": "checklists",
	"training": "training", "training-signoffs": "training", "exams": "training", "exam-tries": "training",
	"practice": "training",
	// 我的申请 and 奖惩: a new request and a leave asked to be called off are
	// held where they name their store (app: NewRequest, AskRevoke)
	"requests": "requests", "request-files": "requests", "actions": "requests", "store-rules": "requests",
}

// workFeatureHeld is requireUser's part of it for the workbench: a write of
// a feature that is off in every store the person works at. One store that
// has it on lets the write through; which store it is about is checked
// where it is made.
func workFeatureHeld(c *gin.Context, u *app.User) error {
	rest, ok := strings.CutPrefix(c.FullPath(), "/api/v1/work/")
	if !ok || !writes(c) || len(u.Roles) == 0 {
		return nil
	}
	seg, _, _ := strings.Cut(rest, "/")
	key := workSegs[seg]
	if key == "" {
		return nil
	}
	for _, r := range u.Roles {
		if r.Features == nil || !slices.Contains(r.Features.Off, key) {
			return nil
		}
	}
	return app.ErrFeatureOff(key)
}

// riderSegs: the workbench rider's writes of 配送 (§22.3): a task (picked
// up, at the door, delivered, failed), the ticket's 3 digits, a breakdown
// and taking over another's bags. Going on and off duty, where they are,
// their chats with customers (closed 3 hours after a delivery) stay:
// clocking off always works.
var riderSegs = []string{"tasks", "check", "trouble", "swaps"}

// riderFeatureHeld is requireUser's part of it for the workbench's rider:
// held when every store the person works at has its own riders off or has
// none.
func riderFeatureHeld(c *gin.Context, u *app.User) error {
	rest, ok := strings.CutPrefix(c.FullPath(), "/api/v1/rider/")
	if !ok || !writes(c) || len(u.Roles) == 0 {
		return nil
	}
	seg, _, _ := strings.Cut(rest, "/")
	if !slices.Contains(riderSegs, seg) {
		return nil
	}
	for _, r := range u.Roles {
		if r.Features == nil || !slices.Contains(r.Features.Off, "own_riders") && !slices.Contains(r.Features.None, "own_riders") {
			return nil
		}
	}
	return app.ErrFeatureOff("own_riders")
}
