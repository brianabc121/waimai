package app

import (
	"context"
	"log"
	"net/http"
	"slices"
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
				Polygon: Polygon{{n, w}, {n, e}, {s, e}, {s, w}}, Color: "#2563eb"}); err != nil {
				return err
			}
		}
	}
	return nil
}

// SandboxActions are what a delivery platform may have the store do on the
// sandbox, for its callbacks (§10 “模拟”): accept, reject, finish (ready)
// or cancel one of its pushed orders.
var SandboxActions = []string{"accept", "reject", "ready", "cancel"}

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
	}
	if err != nil {
		return nil, err
	}
	return a.pushResult(ctx, a.DB, p, id)
}
