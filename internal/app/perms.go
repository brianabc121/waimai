package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Role permissions (docs/STAFF_ACCESS_DESIGN.md §6): the owner of a store
// decides what its managers and order takers may do in the back office. The
// owner can do everything; staff without a back-office role can do none of it.
const (
	PermOrderView     = "order.view"
	PermOrderProgress = "order.progress"
	PermOrderHandle   = "order.handle"
	PermOrderManual   = "order.manual"
	// PermOrderPlatform enters orders taken on a delivery platform
	// (docs/ORDER_TYPES_DESIGN.md §7.1).
	PermOrderPlatform  = "order.platform"
	PermOrderCancel    = "order.cancel"
	PermOrderAftersale = "order.aftersale"
	// PermOrderEdit changes who to reach, the address within its delivery
	// area, the note and the time of an order after it was placed
	// (docs/ORDER_EDIT_DESIGN.md §5.1).
	PermOrderEdit = "order.edit"
	// PermCheckoutDiscount gives a discount, a round-off or a set amount at
	// checkout (docs/CHECKOUT_DISCOUNT_DESIGN.md §5.3).
	PermCheckoutDiscount = "checkout.discount"
	PermOrderVoid        = "order.void"
	PermTableUse         = "table.use"
	PermTableManage      = "table.manage"
	// The queue display (docs/QUEUE_DISPLAY_DESIGN.md §10).
	PermQueueUse     = "queue.use"
	PermQueueJump    = "queue.jump"
	PermQueueManage  = "queue.manage"
	PermMemberView   = "member.view"
	PermMemberEdit   = "member.edit"
	PermChatReply    = "chat.reply"
	PermChatSettings = "chat.settings"
	// PermChatAssistant: the message assistant's settings
	// (docs/MESSAGE_ASSISTANT_DESIGN.md §7.5).
	PermChatAssistant = "chat.assistant"
	// PermCardSend sends cards to customers picked by conditions
	// (docs/CARD_MESSAGE_DESIGN.md §8.6).
	PermCardSend = "card.send"
	PermSupport  = "support"
	// PermRiderChat: read the conversations between customers and riders
	// (docs/RIDER_CHAT_DESIGN.md §7.1). Nobody in the store writes in them.
	PermRiderChat     = "chat.rider_view"
	PermMenuSoldOut   = "menu.soldout"
	PermMenuEdit      = "menu.edit"
	PermMenuTranslate = "menu.translate"
	PermStoreDesign   = "store.design"
	PermPromo         = "promo"
	PermMall          = "mall"
	// PermPostWrite writes the store's posts and answers their comments
	// (docs/FEED_PLAZA_DESIGN.md §5.1).
	PermPostWrite = "post.write"
	// PermGroupManage makes customer groups, changes their settings, bans
	// customers from them and closes them (docs/CUSTOMER_GROUP_DESIGN.md §9.1)
	PermGroupManage = "group.manage"
	// PermHireManage posts the store's jobs and handles the applications
	// (docs/SECONDHAND_JOBS_DESIGN.md §7.2, Q33).
	PermHireManage = "hire.manage"
	// PermHouseWrite lists the store's homes, answers who asks about them
	// and reads their numbers (docs/HOMES_DESIGN.md FY52).
	PermHouseWrite = "house.write"
	// Training manuals (docs/TRAINING_DESIGN.md §9, Q20): write, publish and
	// switch off manuals and see who read them; and confirm that someone can
	// do what a manual teaches (the fourth batch).
	PermTrainingManage  = "training.manage"
	PermTrainingSignoff = "training.signoff"
	PermCash            = "cash"
	PermBills           = "bills"
	PermReconcile       = "reconcile"
	// PermCashCount counts the drawer at the end of a shift
	// (docs/SHIFT_DESIGN.md §8); who reconciles may do it anyway.
	PermCashCount   = "cash.count"
	PermRiderView   = "rider.view"
	PermDeliveryMap = "delivery.map"
	// PermDeliveryDispatch uses the dispatch desk: gives packed orders to
	// riders, takes them back, reports failed deliveries for them
	// (docs/DISPATCH_DESIGN.md §5).
	PermDeliveryDispatch = "delivery.dispatch"
	PermStaffView        = "staff.view"
	PermStaffManage      = "staff.manage"
	PermStaffAttend      = "staff.attendance"
	PermStaffReports     = "staff.reports"
	PermSettings         = "settings"
	PermKitchenScreen    = "kitchen.screen"
	// PermBrandManage: add, rename and switch off the store's brands
	// (docs/MULTI_BRAND_DESIGN.md §13); the owner's unless given.
	PermBrandManage = "brand.manage"
	// Store credit (docs/REFUND_BALANCE_DESIGN.md §6.4): refund into a
	// customer's store balance, and see the balances.
	PermWalletRefund = "wallet.refund"
	PermWalletView   = "wallet.view"
	// Service orders (docs/ORDER_KIND_DESIGN.md §8.5): see, book for guests,
	// check in and take payment; the timetable of the people who serve.
	PermServiceOrders = "service.orders"
	PermSchedule      = "service.schedule"
	// Parcels (docs/PARCEL_DESIGN.md §5.6): taking parcels in, packing,
	// the arrivals, pickup and payments, the batches, and the lines, prices,
	// warehouses and points.
	PermParcelInbound = "parcel.inbound"
	PermParcelPack    = "parcel.pack"
	PermParcelPickup  = "parcel.pickup"
	PermParcelBatch   = "parcel.batch"
	PermParcelLines   = "parcel.lines"
	PermParcelClaims  = "parcel.claims"
)

// PermDef is one line of the role permissions table.
type PermDef struct {
	Code  string `json:"code"`
	Group string `json:"group"`
	// Defaults for an order taker (cashier) and a manager: what the role could
	// do before permissions were configurable, so that nobody's access changed.
	Cashier bool `json:"cashier"`
	Manager bool `json:"manager"`
	// Locked permissions are always on for the role and cannot be taken away.
	LockedCashier bool `json:"locked_cashier,omitempty"`
	// Requires lists permissions this one needs: ticking it ticks them,
	// unticking one of them unticks this.
	Requires []string `json:"requires,omitempty"`
}

var PermCatalog = []PermDef{
	{Code: PermOrderView, Group: "order", Cashier: true, Manager: true, LockedCashier: true},
	{Code: PermOrderProgress, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderHandle, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderManual, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderPlatform, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderCancel, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderAftersale, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderEdit, Group: "order", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermOrderVoid, Group: "order", Cashier: false, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermCheckoutDiscount, Group: "order", Cashier: false, Manager: true},
	{Code: PermTableUse, Group: "table", Cashier: true, Manager: true},
	{Code: PermTableManage, Group: "table", Cashier: false, Manager: true, Requires: []string{PermTableUse}},
	{Code: PermServiceOrders, Group: "service", Cashier: true, Manager: true},
	{Code: PermSchedule, Group: "service", Cashier: false, Manager: true, Requires: []string{PermServiceOrders}},
	{Code: PermParcelInbound, Group: "parcel", Cashier: true, Manager: true},
	{Code: PermParcelPack, Group: "parcel", Cashier: true, Manager: true},
	{Code: PermParcelPickup, Group: "parcel", Cashier: true, Manager: true},
	{Code: PermParcelBatch, Group: "parcel", Cashier: false, Manager: true},
	{Code: PermParcelLines, Group: "parcel", Cashier: false, Manager: true},
	{Code: PermParcelClaims, Group: "parcel", Cashier: false, Manager: true},
	{Code: PermQueueUse, Group: "queue", Cashier: true, Manager: true},
	{Code: PermQueueJump, Group: "queue", Cashier: false, Manager: true, Requires: []string{PermQueueUse}},
	{Code: PermQueueManage, Group: "queue", Cashier: false, Manager: true, Requires: []string{PermQueueUse}},
	{Code: PermMemberView, Group: "customer", Cashier: true, Manager: true},
	{Code: PermMemberEdit, Group: "customer", Cashier: true, Manager: true, Requires: []string{PermMemberView}},
	{Code: PermChatReply, Group: "customer", Cashier: true, Manager: true},
	{Code: PermChatSettings, Group: "customer", Cashier: false, Manager: true, Requires: []string{PermChatReply}},
	{Code: PermChatAssistant, Group: "customer", Cashier: false, Manager: true, Requires: []string{PermChatReply}},
	{Code: PermCardSend, Group: "customer", Cashier: false, Manager: true, Requires: []string{PermChatReply}},
	{Code: PermGroupManage, Group: "customer", Cashier: false, Manager: true, Requires: []string{PermChatReply}},
	{Code: PermSupport, Group: "customer", Cashier: true, Manager: true},
	{Code: PermRiderChat, Group: "customer", Cashier: false, Manager: true},
	{Code: PermMenuSoldOut, Group: "menu", Cashier: true, Manager: true},
	{Code: PermMenuEdit, Group: "menu", Cashier: false, Manager: true, Requires: []string{PermMenuSoldOut}},
	{Code: PermMenuTranslate, Group: "menu", Cashier: false, Manager: true},
	{Code: PermStoreDesign, Group: "store", Cashier: false, Manager: true},
	{Code: PermPromo, Group: "store", Cashier: false, Manager: true},
	{Code: PermMall, Group: "store", Cashier: false, Manager: true},
	{Code: PermPostWrite, Group: "store", Cashier: false, Manager: true},
	{Code: PermHouseWrite, Group: "store", Cashier: false, Manager: true},
	{Code: PermCash, Group: "money", Cashier: false, Manager: true},
	{Code: PermBills, Group: "money", Cashier: false, Manager: true},
	{Code: PermReconcile, Group: "money", Cashier: false, Manager: true},
	// 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4.1)
	{Code: PermReportView, Group: "money", Cashier: false, Manager: true},
	{Code: PermCashCount, Group: "money", Cashier: false, Manager: true},
	{Code: PermWalletRefund, Group: "money", Cashier: false, Manager: true, Requires: []string{PermOrderAftersale}},
	{Code: PermWalletView, Group: "money", Cashier: false, Manager: true},
	{Code: PermStoredTopup, Group: "money", Cashier: true, Manager: true},
	{Code: PermStoredCashout, Group: "money", Cashier: false, Manager: true},
	{Code: PermRiderView, Group: "delivery", Cashier: true, Manager: true},
	{Code: PermDeliveryDispatch, Group: "delivery", Cashier: true, Manager: true, Requires: []string{PermOrderView}},
	{Code: PermDeliveryMap, Group: "delivery", Cashier: false, Manager: true},
	{Code: PermStaffView, Group: "staff", Cashier: false, Manager: true},
	{Code: PermStaffManage, Group: "staff", Cashier: false, Manager: true, Requires: []string{PermStaffView}},
	{Code: PermStaffAttend, Group: "staff", Cashier: false, Manager: true, Requires: []string{PermStaffView}},
	{Code: PermStaffReports, Group: "staff", Cashier: false, Manager: true, Requires: []string{PermStaffView}},
	{Code: PermHireManage, Group: "staff", Cashier: false, Manager: true},
	{Code: PermTrainingManage, Group: "staff", Cashier: false, Manager: true},
	{Code: PermTrainingSignoff, Group: "staff", Cashier: false, Manager: true},
	{Code: PermChecklistView, Group: "staff", Cashier: false, Manager: true},
	{Code: PermChecklistManage, Group: "staff", Cashier: false, Manager: true, Requires: []string{PermChecklistView}},
	{Code: PermRequestApprove, Group: "staff", Cashier: false, Manager: true},
	{Code: PermRotaManage, Group: "staff", Cashier: false, Manager: true},
	{Code: PermRequestPay, Group: "staff", Cashier: false, Manager: true},
	{Code: PermStaffMoney, Group: "staff", Cashier: false, Manager: false},
	{Code: PermDiscipline, Group: "staff", Cashier: false, Manager: true},
	// inventory (docs/INVENTORY_DESIGN.md §16, Q19): what it cost and paying
	// suppliers are the owner's unless given
	{Code: PermInventoryDaily, Group: "stock", Cashier: false, Manager: true},
	{Code: PermInventoryManage, Group: "stock", Cashier: false, Manager: true, Requires: []string{PermInventoryDaily}},
	{Code: PermInventoryCost, Group: "stock", Cashier: false, Manager: false, Requires: []string{PermInventoryDaily}},
	{Code: PermInventoryPurchase, Group: "stock", Cashier: false, Manager: false, Requires: []string{PermInventoryDaily}},
	{Code: PermInventoryReturnConfirm, Group: "stock", Cashier: false, Manager: true, Requires: []string{PermInventoryDaily}},
	{Code: PermSettings, Group: "branch", Cashier: false, Manager: true},
	{Code: PermKitchenScreen, Group: "branch", Cashier: true, Manager: true},
	{Code: PermBrandManage, Group: "branch", Cashier: false, Manager: false},
}

func permDef(code string) (PermDef, bool) {
	for _, d := range PermCatalog {
		if d.Code == code {
			return d, true
		}
	}
	return PermDef{}, false
}

// AllPerms is the owner's list.
func AllPerms() []string {
	out := make([]string, len(PermCatalog))
	for i, d := range PermCatalog {
		out[i] = d.Code
	}
	return out
}

// DefaultPerms is what a role can do in a store whose owner changed nothing.
func DefaultPerms(role string) []string {
	switch role {
	case "owner":
		return AllPerms()
	case "manager", "cashier":
		out := []string{}
		for _, d := range PermCatalog {
			if (role == "manager" && d.Manager) || (role == "cashier" && d.Cashier) {
				out = append(out, d.Code)
			}
		}
		return out
	}
	return []string{}
}

// normalizePerms keeps known codes in catalog order, adds what they require
// and the role's locked permissions.
func normalizePerms(role string, in []string) []string {
	want := map[string]bool{}
	var add func(code string)
	add = func(code string) {
		d, ok := permDef(code)
		if !ok || want[code] {
			return
		}
		want[code] = true
		for _, r := range d.Requires {
			add(r)
		}
	}
	for _, c := range in {
		add(c)
	}
	out := []string{}
	for _, d := range PermCatalog {
		if want[d.Code] || (role == "cashier" && d.LockedCashier) {
			out = append(out, d.Code)
		}
	}
	return out
}

// Can reports whether the user may do something in a branch.
func (u *User) Can(branchID int64, perm string) bool {
	for _, r := range u.Roles {
		if r.BranchID == branchID {
			return slices.Contains(r.Perms, perm)
		}
	}
	return false
}

type permRow struct {
	branch int64
	role   string
}

// branchPerms reads the configured permissions of these branches.
func branchPerms(ctx context.Context, q Querier, branchIDs []int64) (map[permRow][]string, error) {
	out := map[permRow][]string{}
	if len(branchIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT branch_id, role, perms FROM branch_role_perms WHERE branch_id = ANY($1)`, branchIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k permRow
		var p []string
		if err := rows.Scan(&k.branch, &k.role, &p); err != nil {
			return nil, err
		}
		out[k] = normalizePerms(k.role, p)
	}
	return out, rows.Err()
}

func permsFor(conf map[permRow][]string, branchID int64, role string) []string {
	if role == "manager" || role == "cashier" {
		if p, ok := conf[permRow{branchID, role}]; ok {
			return p
		}
	}
	return DefaultPerms(role)
}

// RolePerms is the table on the "role permissions" page.
type RolePerms struct {
	Catalog []PermDef `json:"catalog"`
	Cashier []string  `json:"cashier"`
	Manager []string  `json:"manager"`
	// Counts of people holding each role in the store.
	CashierCount int `json:"cashier_count"`
	ManagerCount int `json:"manager_count"`
	// Who changed it last; empty while the store uses the defaults.
	UpdatedBy string     `json:"updated_by,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	// HQ: the head office hands the store its table (docs/CHAIN_DESIGN.md
	// §11.3); nil when it does not.
	HQ *StorePermsHQ `json:"hq,omitempty"`
}

func (a *App) RolePerms(ctx context.Context, branchID int64) (*RolePerms, error) {
	conf, err := branchPerms(ctx, a.DB, []int64{branchID})
	if err != nil {
		return nil, err
	}
	out := &RolePerms{Catalog: PermCatalog, Cashier: permsFor(conf, branchID, "cashier"), Manager: permsFor(conf, branchID, "manager")}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE r.role='cashier'), count(*) FILTER (WHERE r.role='manager')
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL`,
		branchID).Scan(&out.CashierCount, &out.ManagerCount); err != nil {
		return nil, err
	}
	var by string
	var at time.Time
	err = a.DB.QueryRow(ctx, `SELECT coalesce(u.display_name, ''), p.updated_at FROM branch_role_perms p
		LEFT JOIN users u ON u.id = p.updated_by WHERE p.branch_id=$1 ORDER BY p.updated_at DESC LIMIT 1`, branchID).Scan(&by, &at)
	if err == nil {
		out.UpdatedBy, out.UpdatedAt = by, &at
	} else if !isNoRows(err) {
		return nil, err
	}
	if out.HQ, err = storePermsHQ(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

type RolePermsInput struct {
	Cashier []string `json:"cashier"`
	Manager []string `json:"manager"`
}

// SaveRolePerms replaces the table of a store. Only the owner calls it (the
// HTTP layer checks). Every change is written to the store's staff log.
func (a *App) SaveRolePerms(ctx context.Context, actor int64, branchID int64, in RolePermsInput) (*RolePerms, error) {
	if in.Cashier == nil || in.Manager == nil {
		return nil, ErrValidation("both roles are needed")
	}
	for _, c := range append(slices.Clone(in.Cashier), in.Manager...) {
		if _, ok := permDef(c); !ok {
			return nil, ErrValidation("unknown permission " + c)
		}
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := storePermsLocked(ctx, tx, branchID); err != nil {
			return err
		}
		return saveRolePerms(ctx, tx, actor, branchID, in)
	}); err != nil {
		return nil, err
	}
	return a.RolePerms(ctx, branchID)
}

// saveRolePerms writes one store's table in the caller's transaction; actor
// 0 is the platform (a store it opened takes the head office's table).
func saveRolePerms(ctx context.Context, tx pgx.Tx, actor int64, branchID int64, in RolePermsInput) error {
	conf, err := branchPerms(ctx, tx, []int64{branchID})
	if err != nil {
		return err
	}
	for _, role := range []string{"cashier", "manager"} {
		next := normalizePerms(role, in.Cashier)
		if role == "manager" {
			next = normalizePerms(role, in.Manager)
		}
		prev := permsFor(conf, branchID, role)
		if slices.Equal(prev, next) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO branch_role_perms (branch_id, role, perms, updated_by, updated_at)
			VALUES ($1,$2,$3,NULLIF($4::bigint, 0),now()) ON CONFLICT (branch_id, role) DO UPDATE SET perms=EXCLUDED.perms,
			updated_by=EXCLUDED.updated_by, updated_at=now()`, branchID, role, next, actor); err != nil {
			return err
		}
		added, removed := diffPerms(prev, next)
		if _, err := tx.Exec(ctx, `INSERT INTO role_perm_log (branch_id, role, actor_id, added, removed) VALUES ($1,$2,NULLIF($3::bigint, 0),$4,$5)`,
			branchID, role, actor, added, removed); err != nil {
			return err
		}
	}
	// open back offices refresh their menus, and hear what they may now
	return notify(ctx, tx, Event{BranchID: branchID, ReauthAll: true})
}

func diffPerms(prev, next []string) (added, removed []string) {
	added, removed = []string{}, []string{}
	for _, c := range next {
		if !slices.Contains(prev, c) {
			added = append(added, c)
		}
	}
	for _, c := range prev {
		if !slices.Contains(next, c) {
			removed = append(removed, c)
		}
	}
	return
}

// CopyRolePerms applies one store's table to other stores the same person owns.
func (a *App) CopyRolePerms(ctx context.Context, u *User, from int64, to []int64) error {
	if u.RoleIn(from) != "owner" {
		return ErrNotFound
	}
	for _, b := range to {
		if u.RoleIn(b) != "owner" {
			return Err(http.StatusForbidden, "FORBIDDEN", "you are not the owner of every store you picked")
		}
	}
	src, err := a.RolePerms(ctx, from)
	if err != nil {
		return err
	}
	// every store or none: one that fails leaves the others as they were
	// (review 58fcf7d L32)
	in := RolePermsInput{Cashier: src.Cashier, Manager: src.Manager}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var done []int64
		for _, b := range to {
			if b == from || slices.Contains(done, b) {
				continue
			}
			if err := storePermsLocked(ctx, tx, b); err != nil {
				return err
			}
			if err := saveRolePerms(ctx, tx, u.ID, b, in); err != nil {
				return err
			}
			done = append(done, b)
		}
		return nil
	})
}
