package app

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The open API's sandbox (docs/OPEN_API_DESIGN.md §10, batch 6下): a site of
// its own (OPEN_SANDBOX=true) where anyone signs up, makes hm_test_ keys and
// test partners, and that is rebuilt every week. Here: what a store signed
// up there starts with, and the store's side played for a delivery platform
// testing its callbacks. Neither does anything on the live site.

// SandboxStarter gives a store just signed up on the sandbox something to
// work with: the demo store's goods (cmd/seed's 马卡蒂小馆, shortened) with
// codes, a spice choice and add-ons; two tables when it seats guests; a
// delivery area of about 3 km around it when it delivers. Prices are the
// demo's, in the store's currency. A failure is only logged: the store is
// signed up either way.
func (a *App) SandboxStarter(ctx context.Context, branchID int64, modes []string) {
	if !a.OpenSandbox {
		return
	}
	if err := a.sandboxStarter(ctx, branchID, modes); err != nil {
		log.Printf("sandbox: the starter goods of store %d: %v", branchID, err)
	}
}

func (a *App) sandboxStarter(ctx context.Context, branchID int64, modes []string) error {
	sells := slices.ContainsFunc(modes, func(m string) bool { return m == "delivery" || m == "pickup" || m == "dine_in" })
	if !sells {
		return nil
	}
	spice := OptionGroupInput{Name: "辣度", NameEn: "Spice level", MinSelect: 1, MaxSelect: 1, Options: []OptionInput{
		{Name: "不辣", NameEn: "Not spicy"}, {Name: "微辣", NameEn: "Mild"}, {Name: "大辣", NameEn: "Hot"}}}
	addOns := OptionGroupInput{Name: "加料", NameEn: "Add-ons", MinSelect: 0, MaxSelect: 2, Options: []OptionInput{
		{Name: "加九层塔", NameEn: "Extra basil", PriceDelta: 1000}, {Name: "加蒜", NameEn: "Extra garlic", PriceDelta: 500}}}
	for ci, c := range []struct {
		name, en string
		items    []ItemInput
	}{
		{"炸物", "Fried", []ItemInput{
			{Code: "A1", Name: "盐酥鸡", NameEn: "Popcorn Chicken", Price: 16900, NeedsPrep: true, Groups: []OptionGroupInput{spice, addOns}},
			{Code: "A2", Name: "无盐地瓜条", NameEn: "Sweet Potato Fries", Price: 9900, NeedsPrep: true},
			{Code: "A3", Name: "黄金鸡排", NameEn: "Crispy Chicken Cutlet", Price: 18900, NeedsPrep: true, Groups: []OptionGroupInput{spice}}}},
		{"主食", "Mains", []ItemInput{
			{Code: "B1", Name: "卤肉饭", NameEn: "Braised Pork Rice", Price: 15900, NeedsPrep: true},
			{Code: "B2", Name: "牛肉面", NameEn: "Beef Noodle Soup", Price: 22900, NeedsPrep: true, Groups: []OptionGroupInput{spice}}}},
		{"饮品", "Drinks", []ItemInput{
			{Code: "C1", Name: "珍珠奶茶", NameEn: "Bubble Milk Tea", Price: 12900},
			{Code: "C2", Name: "瓶装水", NameEn: "Bottled Water", Price: 3900}}},
	} {
		cat, err := a.SaveCategory(ctx, branchID, 0, CategoryInput{Name: c.name, NameEn: c.en, Sort: ci})
		if err != nil {
			return err
		}
		for i, in := range c.items {
			in.CategoryID, in.Sort = cat, i
			in.Published, in.DeliveryAvailable, in.PickupAvailable = true, true, true
			if _, err := a.SaveItem(ctx, branchID, 0, in); err != nil {
				return err
			}
		}
	}
	if slices.Contains(modes, "dine_in") {
		for i, name := range []string{"A1", "A2"} {
			if _, err := a.SaveTable(ctx, branchID, 0, TableInput{Name: name, Active: true, Sort: i}); err != nil {
				return err
			}
		}
	}
	if slices.Contains(modes, "delivery") {
		var lat, lng *float64
		if err := a.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, branchID).Scan(&lat, &lng); err != nil {
			return err
		}
		if lat != nil && lng != nil {
			// about 3 km each way: a degree of latitude is 111 km
			const d = 0.027
			s, n, w, e := *lat-d, *lat+d, *lng-d, *lng+d
			if _, err := a.SaveZone(ctx, branchID, 0, ZoneInput{Name: "附近 3 公里", NameEn: "Within 3 km", Fee: 4900, Active: true,
				Polygon: Polygon{{n, w}, {n, e}, {s, e}, {s, w}}, Color: "#2a78d6"}); err != nil {
				return err
			}
		}
	}
	return nil
}

// SandboxActions are what a delivery platform may have the store do on the
// sandbox, for its callbacks (§10 “模拟”): accept, reject, finish (ready)
// or cancel one of its pushed orders; and, of an order the store delivers
// itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §11): give it to a rider,
// have the rider leave with it, deliver it, or fail to.
var SandboxActions = []string{"accept", "reject", "ready", "cancel", "rider-assign", "rider-pickup", "deliver", "deliver-fail"}

// SandboxStoreAction plays the store for a partner on the sandbox: the order
// changes as if the store's staff did it, and the partner's callbacks go out
// as they would. On the live site there is no such thing (404).
func (a *App) SandboxStoreAction(ctx context.Context, p *OpenPartner, no PushRef, action, reason string) (*PushResult, error) {
	if !a.OpenSandbox {
		return nil, ErrNotFound
	}
	if !slices.Contains(SandboxActions, action) {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "the sandbox's store does: "+strings.Join(SandboxActions, ", "))
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, OpenFieldError("reason", "at most 200 characters")
	}
	if reason == "" {
		reason = "sandbox"
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	actor := Actor{Type: "system"}
	switch action {
	case "accept":
		_, err = a.Accept(ctx, id, 0, actor)
	case "reject":
		_, err = a.Reject(ctx, id, 0, reason, actor)
	case "ready":
		_, err = a.ReadyAll(ctx, id, 1, actor)
	case "cancel":
		_, err = a.StaffCancel(ctx, id, 0, reason, actor)
	case "rider-assign":
		var rider int64
		if rider, err = a.sandboxRider(ctx, id); err == nil {
			_, err = a.AssignRider(ctx, id, rider, actor)
		}
	case "rider-pickup":
		// the rider leaves with the bag, its ticket's 3 digits typed
		var task, rider int64
		var no string
		err = a.DB.QueryRow(ctx, `SELECT t.id, t.rider_id, o.order_no FROM delivery_tasks t JOIN orders o ON o.id = t.order_id
			WHERE t.order_id=$1 AND t.status = 'assigned'`, id).Scan(&task, &rider, &no)
		if isNoRows(err) {
			err = Err(http.StatusConflict, "NO_RIDER", "no rider waits for this order: rider-assign first")
		} else if err == nil {
			_, err = a.RiderPickupChecked(ctx, task, rider, no[max(0, len(no)-3):])
		}
	case "deliver":
		var task, rider int64
		err = a.DB.QueryRow(ctx, `SELECT id, rider_id FROM delivery_tasks WHERE order_id=$1 AND status IN ('picked_up','arrived')`, id).
			Scan(&task, &rider)
		if isNoRows(err) {
			err = Err(http.StatusConflict, "NO_RIDER", "no rider is on the way with this order: rider-assign, then rider-pickup")
		} else if err == nil {
			_, err = a.RiderDeliver(ctx, task, rider, 0)
		}
	case "deliver-fail":
		// reason, when it is one of the riders' reasons, is the one given
		in := FailInput{Code: "unreachable"}
		if slices.Contains(FailCodes, reason) && reason != "other" {
			in.Code = reason
		}
		_, err = a.StaffFail(ctx, id, in, actor)
	}
	if err != nil {
		return nil, err
	}
	return a.pushResult(ctx, a.DB, p, id)
}

// sandboxRider is the rider the sandbox's store sends: one of the store's
// own when it has any, or one made for it ("Sandbox Rider", nobody can sign
// in as them). Only an order the store delivers itself has one.
func (a *App) sandboxRider(ctx context.Context, orderID int64) (int64, error) {
	var branchID int64
	var pickup string
	if err := a.DB.QueryRow(ctx, `SELECT branch_id, COALESCE(platform_pickup, '') FROM orders WHERE id=$1`, orderID).
		Scan(&branchID, &pickup); err != nil {
		return 0, err
	}
	if pickup != PickupStore {
		return 0, Err(http.StatusConflict, "NOT_STORE_DELIVERY", "only an order pushed with delivery.by = store has a rider of the store")
	}
	var rider int64
	err := a.DB.QueryRow(ctx, `SELECT p.user_id FROM staff_posts p JOIN users u ON u.id = p.user_id
		WHERE p.branch_id=$1 AND p.kind='rider' AND u.active ORDER BY p.user_id LIMIT 1`, branchID).Scan(&rider)
	if !isNoRows(err) {
		return rider, err
	}
	// a password nobody is told
	secret, _ := newToken()
	return a.CreateStaff(ctx, branchID, NewUser{Username: "sandbox-rider-" + strconv.FormatInt(branchID, 10),
		Password: secret, DisplayName: "Sandbox Rider", Role: "rider"})
}
