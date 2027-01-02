package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"
)

type Branch struct {
	// brandID is the brand the store is shown as (forBrand); brandNamed says
	// it goes by that brand's own name.
	brandID              int64
	brandNamed           bool
	brandIntro           string
	ID                   int64  `json:"id"`
	MerchantID           int64  `json:"merchant_id"`
	Slug                 string `json:"slug"`
	Name                 string `json:"name"`
	NameEn               string `json:"name_en"`
	Address              string `json:"address"`
	Phone                string `json:"phone"`
	PhoneExt             string `json:"phone_ext"`
	Timezone             string `json:"timezone"`
	Currency             string `json:"currency"`
	TaxRateBP            int    `json:"tax_rate_bp"`
	TaxInclusive         bool   `json:"tax_inclusive"`
	ServiceChargeBP      int    `json:"service_charge_bp"`
	PackagingFee         int64  `json:"packaging_fee"`
	MinOrderAmount       int64  `json:"min_order_amount"`
	AcceptTimeoutMinutes int    `json:"accept_timeout_minutes"`
	DeliveryEnabled      bool   `json:"delivery_enabled"`
	PickupEnabled        bool   `json:"pickup_enabled"`
	Paused               bool   `json:"paused"`
	OpenTime             string `json:"open_time"`
	CloseTime            string `json:"close_time"`
	NotifySMS            bool   `json:"notify_sms"`
	SchedulingEnabled    bool   `json:"scheduling_enabled"`
	PrepMinutes          int    `json:"prep_minutes"`
	// AddonConfirmMinutes is how long the store has to confirm a customer's topping.
	AddonConfirmMinutes int `json:"addon_confirm_minutes"`
	// CookTargetMinutes is how long an order should take in the kitchen.
	CookTargetMinutes int `json:"cook_target_minutes"`
	// What the work summaries count as a slow dish and as a detour.
	KitchenSlowMinutes int  `json:"kitchen_slow_minutes"`
	DetourPercent      int  `json:"detour_percent"`
	DetourMeters       int  `json:"detour_meters"`
	OpenNow            bool `json:"open_now"`
	// MeetSpot: the store says it is a public place for second-hand buyers
	// and sellers to meet (docs/SECONDHAND_JOBS_DESIGN.md §6.5)
	MeetSpot bool `json:"meet_spot"`
	// Lat/Lng is where the store is, set on the delivery map page.
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
	// Where that is in words, read off the map when the location is saved.
	// CountryCode is ISO 3166-1 alpha-2; all are empty until then.
	CountryCode string `json:"country_code"`
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
	District    string `json:"district"`
	PostalCode  string `json:"postal_code"`
	// ZoneMode is "map": the delivery address's pin decides the zone
	// (matchZone). "list" (the customer picks a zone by name) is what
	// customers get only where the platform has no map key.
	ZoneMode       string `json:"zone_mode"`
	ZoneToleranceM int    `json:"zone_tolerance_m"`
	// Notice scrolls under the store's name; Intro is "about the store".
	Notice string `json:"notice"`
	Intro  string `json:"intro"`
	// LogoURL and CoverURL are the store's picture and its cover: the store's
	// own, whatever template its page uses (docs/STORE_THEME_DESIGN.md Q5).
	LogoURL  string `json:"logo_url"`
	CoverURL string `json:"cover_url"`
	// BasketsEnabled lets a customer split one order into baskets.
	BasketsEnabled bool `json:"baskets_enabled"`
	// ContactFields are the other ways to reach a customer that the address
	// form asks for here (see ContactFields); none unless the store set them.
	ContactFields []string `json:"contact_fields"`
	// Suspended is set by the platform on the whole merchant. Customers cannot
	// order; staff can still sign in and finish the orders already in progress.
	Suspended bool `json:"suspended"`
	// FeeLocked: the merchant owes the platform's fee up to its limit and
	// can only look (docs/PLATFORM_FEE_DESIGN.md §4.9, §4.10). No new order,
	// booking, number or table is begun, by customers or by staff; what was
	// begun before goes on, and an order or a table already there may still
	// add. Customers are told only that the store is not taking orders, so
	// this never leaves the server.
	FeeLocked bool `json:"-"`
	// MenuLang is the language the merchant writes the menu in; customers
	// reading one of MenuLangsOff get the English menu (docs/I18N_DESIGN.md §6).
	MenuLang     string   `json:"menu_lang"`
	MenuLangsOff []string `json:"menu_langs_off"`
	// The name, notice and introduction in the customer's language, when they
	// differ (customer pages only).
	NameTr   string `json:"name_tr,omitempty"`
	NoticeTr string `json:"notice_tr,omitempty"`
	IntroTr  string `json:"intro_tr,omitempty"`
	// StoreCode starts staff order numbers (YPX000123); DayResetTime is when
	// DineIn- and Online- numbers start from 1 again (docs/ORDER_TYPES_DESIGN.md §4).
	StoreCode string `json:"store_code"`
	// StoreNo names the store's own page: <store_no>.<site domain>.
	StoreNo      int    `json:"store_no"`
	DayResetTime string `json:"day_reset_time"`
	// DayResetNext is a new reset time, taking effect on the business day
	// DayResetFrom (docs/ORDER_SEQ_DESIGN.md §4.3); empty when none is set.
	DayResetNext string `json:"day_reset_next,omitempty"`
	DayResetFrom string `json:"day_reset_from,omitempty"`
	// OpenedAt is when the owner opened the store to customers; nil while it
	// is getting ready (docs/MERCHANT_SIGNUP_DESIGN.md §6). Preparing says
	// the same for the pages.
	OpenedAt  *time.Time `json:"opened_at"`
	Preparing bool       `json:"preparing"`
	// BusinessType and ServiceModes are what the owner said when signing up
	// (quick, full, tea, bakery, mart, other; delivery, pickup, dine_in).
	BusinessType string   `json:"business_type"`
	ServiceModes []string `json:"service_modes"`
	// HomeReview is the platform's check of home visits for a kind of store
	// that needs one (massage, Q34): "", pending, approved or rejected.
	HomeReview string `json:"home_review"`
	// BookingSettings are the rules for bookings (docs/BOOKING_DESIGN.md §7.3),
	// read through booking(); ServiceFeeOnService: service orders take the
	// service charge too (K4).
	BookingSettings     BookingSettings `json:"booking_settings"`
	ServiceFeeOnService bool            `json:"service_fee_on_service"`
	// BusyAdd is the minutes how busy the store is now adds to the time a
	// delivery takes (docs/DISPATCH_DESIGN.md Q14): what customers are told
	// (etaFor). Nothing of the money (PS7).
	BusyAdd int `json:"-"`
	// tryNonce makes the link to try ordering while the store gets ready.
	tryNonce []byte
	// decor: 店铺装修 is on (F31 of docs/MERCHANT_FEATURES_DESIGN.md): off,
	// guests see the default template and no promotional media
	decor bool
	// OnlineOff: customers look at the store's page but order with its staff
	// (客户端下单 off, docs/MERCHANT_FEATURES_DESIGN.md §22.4)
	OnlineOff bool `json:"online_off,omitempty"`
}

// HireOnly says the merchant signed up only to hire (docs/OPEN_HIRING_DESIGN.md
// §4.3): it sells nothing, is in no mall and never opens.
func (b *Branch) HireOnly() bool { return slices.Contains(b.ServiceModes, "hire") }

// HomesOnly says the store only lists homes, a real estate agent's
// (docs/HOMES_DESIGN.md FY55): like one that only hires, it sells nothing,
// is in no mall and never opens.
func (b *Branch) HomesOnly() bool { return slices.Contains(b.ServiceModes, "homes") }

var errOpeningSoon = Err(http.StatusConflict, "STORE_OPENING_SOON", "this store is opening soon and does not take orders yet")

// errOnlineOff: 客户端下单 off (docs/MERCHANT_FEATURES_DESIGN.md §22.4)
var errOnlineOff = Err(http.StatusConflict, "ONLINE_OFF", "this store takes no orders online; please order with its staff")

var errStoreClosed = Err(http.StatusConflict, "STORE_CLOSED", "the store is not taking orders right now")

// takesOrders is false while the store paused itself, the platform
// suspended the merchant, or the merchant can only look for what it owes
// the platform (FW13).
func (b *Branch) takesOrders() bool { return !b.Paused && !b.Suspended && !b.FeeLocked }

// takesMore: an order or a table that is there already may add to itself.
// A store that paused itself or was suspended takes nothing more; one that
// can only look for its fees finishes what it has in hand, an add-on
// included (docs/PLATFORM_FEE_DESIGN.md §4.9).
func (b *Branch) takesMore() bool { return !b.Paused && !b.Suspended }

func (b *Branch) taxConfig() TaxConfig {
	return TaxConfig{TaxRateBP: b.TaxRateBP, TaxInclusive: b.TaxInclusive,
		ServiceChargeBP: b.ServiceChargeBP, PackagingFee: b.PackagingFee}
}

func (b *Branch) location() *time.Location {
	loc, err := time.LoadLocation(b.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// isOpen interprets open/close in the branch's local time. Equal values mean
// open all day; close < open means the window crosses midnight.
func (b *Branch) isOpen(now time.Time) bool {
	if b.OpenTime == b.CloseTime {
		return true
	}
	cur := now.In(b.location()).Format("15:04")
	if b.OpenTime < b.CloseTime {
		return cur >= b.OpenTime && cur < b.CloseTime
	}
	return cur >= b.OpenTime || cur < b.CloseTime
}

const slotStep = 15 * time.Minute

// scheduleLimit is the last moment an order can be scheduled for: the end of
// tomorrow in the branch's local time.
func (b *Branch) scheduleLimit(now time.Time) time.Time {
	l := now.In(b.location())
	return time.Date(l.Year(), l.Month(), l.Day()+2, 0, 0, 0, 0, l.Location())
}

// Slots lists the times a customer can schedule an order for: every 15
// minutes from "now plus preparation time" to the end of tomorrow, inside
// opening hours.
func (b *Branch) Slots(now time.Time) []time.Time {
	out := []time.Time{}
	if !b.SchedulingEnabled || b.OnlineOff || !b.takesOrders() {
		return out
	}
	t := now.Add(time.Duration(b.PrepMinutes) * time.Minute).Truncate(slotStep).Add(slotStep)
	for limit := b.scheduleLimit(now); t.Before(limit); t = t.Add(slotStep) {
		if b.isOpen(t) {
			out = append(out, t.UTC())
		}
	}
	return out
}

// checkSchedule validates a requested time. The lead time is relaxed by the
// quote's lifetime so that a slot offered a few minutes ago is still accepted
// when the customer confirms.
func (b *Branch) checkSchedule(now, at time.Time) error {
	bad := func(msg string) error { return Err(http.StatusUnprocessableEntity, "SCHEDULE_INVALID", msg) }
	switch {
	case !b.SchedulingEnabled:
		return bad("this store does not take scheduled orders")
	case at.Before(now.Add(time.Duration(b.PrepMinutes)*time.Minute - quoteTTL)):
		return bad("that time is too soon, please pick a later one")
	case !at.Before(b.scheduleLimit(now)):
		return bad("orders can be scheduled up to the end of tomorrow")
	case !b.isOpen(at):
		return bad("the store is closed at that time")
	}
	return nil
}

const branchCols = `id, merchant_id, slug, name, name_en, address, phone, phone_ext, timezone, currency, tax_rate_bp,
	tax_inclusive, service_charge_bp, packaging_fee, min_order_amount, accept_timeout_minutes,
	delivery_enabled, pickup_enabled, paused, open_time, close_time, notify_sms, feature_on(id, 'scheduled'), prep_minutes,
	lat, lng, zone_mode, zone_tolerance_m, kitchen_slow_minutes, detour_percent, detour_meters,
	notice, intro, feature_on(id, 'baskets'), country_code, country, province, city, district, postal_code, contact_fields,
	menu_lang, menu_langs_off, addon_confirm_minutes, cook_target_minutes, (SELECT m.status = 'suspended' FROM merchants m WHERE m.id = branches.merchant_id),
	store_code, day_reset_time, store_no, opened_at, business_type, service_modes, try_nonce, feature_on(id, 'meet_spot'),
	booking_settings, service_fee_on_service, home_review, busy_minutes[busy_level + 1], COALESCE(day_reset_next, ''),
	COALESCE(to_char(day_reset_from, 'YYYY-MM-DD'), ''), logo_url, cover_url, fee_locked(merchant_id) IS NOT NULL,
	feature_on(id, 'decor'), NOT feature_on(id, 'online_orders')`

func scanBranch(row interface{ Scan(...any) error }) (*Branch, error) {
	var b Branch
	err := row.Scan(&b.ID, &b.MerchantID, &b.Slug, &b.Name, &b.NameEn, &b.Address, &b.Phone, &b.PhoneExt, &b.Timezone,
		&b.Currency, &b.TaxRateBP, &b.TaxInclusive, &b.ServiceChargeBP, &b.PackagingFee, &b.MinOrderAmount,
		&b.AcceptTimeoutMinutes, &b.DeliveryEnabled, &b.PickupEnabled, &b.Paused, &b.OpenTime, &b.CloseTime, &b.NotifySMS,
		&b.SchedulingEnabled, &b.PrepMinutes, &b.Lat, &b.Lng, &b.ZoneMode, &b.ZoneToleranceM,
		&b.KitchenSlowMinutes, &b.DetourPercent, &b.DetourMeters, &b.Notice, &b.Intro, &b.BasketsEnabled,
		&b.CountryCode, &b.Country, &b.Province, &b.City, &b.District, &b.PostalCode, &b.ContactFields, &b.MenuLang, &b.MenuLangsOff, &b.AddonConfirmMinutes, &b.CookTargetMinutes, &b.Suspended, &b.StoreCode, &b.DayResetTime, &b.StoreNo,
		&b.OpenedAt, &b.BusinessType, &b.ServiceModes, &b.tryNonce, &b.MeetSpot, &b.BookingSettings, &b.ServiceFeeOnService, &b.HomeReview, &b.BusyAdd,
		&b.DayResetNext, &b.DayResetFrom, &b.LogoURL, &b.CoverURL, &b.FeeLocked, &b.decor, &b.OnlineOff)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b.OpenNow = b.isOpen(time.Now())
	b.Preparing = b.OpenedAt == nil
	b.OnlineOff = b.OnlineOff && featStoreOf(b.ServiceModes).goods // one that sells no goods has no such switch
	b.settleDayReset(time.Now())
	return &b, nil
}

// etaFor is the minutes a customer is told a delivery to an area takes: the
// area's own, and how busy the store is now (Q14), never under 5. An area
// without minutes tells none.
func (b *Branch) etaFor(minutes *int) *int {
	if minutes == nil || b.BusyAdd == 0 {
		return minutes
	}
	m := max(5, *minutes+b.BusyAdd)
	return &m
}

// latLng is the store's position, nil until the merchant has set it.
func (b *Branch) latLng() *LatLng {
	if b.Lat == nil || b.Lng == nil {
		return nil
	}
	return &LatLng{*b.Lat, *b.Lng}
}

func branchBySlug(ctx context.Context, q Querier, slug string) (*Branch, error) {
	// a brand's slug names its store too (the brand is read with brandBySlug)
	return scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches
		WHERE (slug=$1 OR id = (SELECT br.branch_id FROM brands br WHERE br.slug=$1 AND br.status='active'))
		AND deleted_at IS NULL AND EXISTS (SELECT 1 FROM merchants m WHERE m.id = branches.merchant_id AND m.deleted_at IS NULL)`, slug))
}

func (a *App) BranchByID(ctx context.Context, id int64) (*Branch, error) {
	return scanBranch(a.DB.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, id))
}

type Zone struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Fee      int64  `json:"fee"`
	MinOrder int64  `json:"min_order"`
	Active   bool   `json:"active"`
	Sort     int    `json:"sort"`
	// Polygon is the outline drawn on the map; empty while not drawn.
	Polygon    Polygon `json:"polygon"`
	Color      string  `json:"color"`
	EtaMinutes *int    `json:"eta_minutes"`
}

type Option struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	PriceDelta int64  `json:"price_delta"`
	SoldOut    bool   `json:"sold_out"`
	// NameTr is the name in the customer's language, when it differs.
	NameTr string `json:"name_tr,omitempty"`
	// Code is the choice's code (AC02), for options from an option template.
	Code string `json:"code,omitempty"`
	// ExtraMin is how many minutes the choice adds (services); Preset: picked
	// to start with; PriceCustom: the item set its own price of a template's
	// choice (T3).
	ExtraMin    int  `json:"extra_min,omitempty"`
	Preset      bool `json:"preset,omitempty"`
	PriceCustom bool `json:"price_custom,omitempty"`
	// TemplateItemID is the template's choice the option was copied from.
	TemplateItemID *int64 `json:"template_item_id,omitempty"`
	// Left and AutoOut: what its stock allows (stock_avail.go).
	Left    *int64 `json:"left,omitempty"`
	AutoOut bool   `json:"auto_out,omitempty"`
}

type OptionGroup struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	NameEn    string   `json:"name_en"`
	MinSelect int      `json:"min_select"`
	MaxSelect int      `json:"max_select"`
	Options   []Option `json:"options"`
	NameTr    string   `json:"name_tr,omitempty"`
	// TemplateID is set when the group comes from a priced option template
	// (option_templates.go): the item form does not edit it, the template does.
	TemplateID *int64 `json:"template_id,omitempty"`
	// TemplatePurpose keeps a priced template's role even when the store renames it.
	TemplatePurpose string `json:"template_purpose,omitempty"`
	// Qty: one choice may be taken more than once (珍珠 ×2), as the template says.
	Qty bool `json:"qty,omitempty"`
	// Pos orders the item's option groups and its free templates (NoteGroup.Pos).
	Pos int `json:"pos"`
}

type Item struct {
	ID         int64 `json:"id"`
	CategoryID int64 `json:"category_id"`
	// Code is the short code staff type to find the dish (B1); may be empty.
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	NameEn      string   `json:"name_en"`
	Description string   `json:"description"`
	ImageURL    string   `json:"image_url"`
	Photos      []string `json:"photos"`
	Details     string   `json:"details"`
	Price       int64    `json:"price"`
	Published   bool     `json:"published"`
	SoldOut     bool     `json:"sold_out"`
	// Left is how many can still be made (还能做, docs/INVENTORY_DESIGN.md
	// §8), nil when nothing stops it; AutoOut: sold out by its stock (自动
	// 售罄), OutWhy names what ran out. Customers see SoldOut, and Left from
	// the store's hint down (仅剩 N 份).
	Left    *int64 `json:"left,omitempty"`
	AutoOut bool   `json:"auto_out,omitempty"`
	OutWhy  string `json:"out_why,omitempty"`
	// StockMode is how the store takes it from stock: count (按件),
	// recipe, or nothing; the store's pages only.
	StockMode         string `json:"stock_mode,omitempty"`
	NeedsPrep         bool   `json:"needs_prep"`
	DeliveryAvailable bool   `json:"delivery_available"`
	PickupAvailable   bool   `json:"pickup_available"`
	DineInAvailable   bool   `json:"dine_in_available"`
	Sort              int    `json:"sort"`
	// BaseName is the store's own name of a dish a brand renamed.
	BaseName string `json:"base_name,omitempty"`
	// brandKey names the brand's name of it in the translations (brandItemKey).
	brandKey int64
	// stock: what its stock allows to go and eaten here (stock_avail.go)
	stock     *itemStock
	StationID *int64        `json:"station_id"`
	Groups    []OptionGroup `json:"groups"`
	// TemplateIDs are the option templates the item uses, in order
	// (option_templates.go): the priced ones are among Groups, the free ones
	// in Notes with their tags on offer, and the store's item note last.
	TemplateIDs []int64     `json:"template_ids"`
	Notes       []NoteGroup `json:"notes"`
	// TemplateOverrides are what the item changes of its templates' choices
	// (T3); only the back office's menu fills them in.
	TemplateOverrides []OptionOverride `json:"template_overrides,omitempty"`
	// PlatformPrices are the prices set by hand on delivery platforms, by
	// platform id; only the back office's menu fills them in.
	PlatformPrices map[int64]int64 `json:"platform_prices,omitempty"`
	// HQ: the good comes from the head office (docs/CHAIN_DESIGN.md §7.8);
	// only the back office's menu fills it in.
	HQ *ItemHQ `json:"hq,omitempty"`
	// PlatformAuto is the price on each platform the store sells on when
	// none is set by hand: the store price with the markup, rounded.
	PlatformAuto map[int64]int64 `json:"platform_auto,omitempty"`
	// Sold is how many were ordered so far; only the storefront fills it in.
	Sold int `json:"sold"`
	// The name, description and details in the customer's language, when
	// they differ from the merchant's (menu_translate.go).
	NameTr        string `json:"name_tr,omitempty"`
	DescriptionTr string `json:"description_tr,omitempty"`
	DetailsTr     string `json:"details_tr,omitempty"`
	// Kind is goods or service (docs/BOOKING_DESIGN.md §5.1); Service is
	// what a service has more (service_items.go).
	Kind    string       `json:"kind"`
	Service *ServiceSpec `json:"service,omitempty"`
}

// available reports whether the item can be ordered right now for a service
// type. A service is only ever booked (a service order, "visit"); goods are
// sold in a service order too, on the spot.
func (it *Item) available(serviceType string) bool {
	if !it.Published || it.SoldOut || it.AutoOut || it.Kind == ItemFee {
		return false
	}
	if it.Kind == ItemService || isService(serviceType) {
		return isService(serviceType)
	}
	switch serviceType {
	case "delivery":
		return it.DeliveryAvailable
	case "dine_in":
		return it.DineInAvailable
	}
	return it.PickupAvailable
}

type Category struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Sort   int    `json:"sort"`
	// Required: an order must contain something from this category.
	Required bool   `json:"required"`
	Items    []Item `json:"items"`
	NameTr   string `json:"name_tr,omitempty"`
	// brand: a category of a brand's own menu (brand_menu.go), not the store's.
	brand bool
}

func loadZones(ctx context.Context, q Querier, branchID int64, activeOnly bool) ([]Zone, error) {
	rows, err := q.Query(ctx, `SELECT id, name, name_en, fee, min_order, active, sort, polygon, color, eta_minutes
		FROM delivery_zones
		WHERE branch_id=$1 AND (active OR NOT $2) ORDER BY sort, id`, branchID, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	zones := []Zone{}
	for rows.Next() {
		var z Zone
		var poly []byte
		if err := rows.Scan(&z.ID, &z.Name, &z.NameEn, &z.Fee, &z.MinOrder, &z.Active, &z.Sort, &poly, &z.Color,
			&z.EtaMinutes); err != nil {
			return nil, err
		}
		z.Polygon = Polygon{}
		if poly != nil {
			if err := json.Unmarshal(poly, &z.Polygon); err != nil {
				return nil, wrap("zone polygon", err)
			}
		}
		zones = append(zones, z)
	}
	return zones, rows.Err()
}

// loadItems returns non-archived items of a branch keyed by id, with option
// groups. publishedOnly hides drafts (customer view).
func loadItems(ctx context.Context, q Querier, branchID int64, publishedOnly bool) ([]*Item, error) {
	rows, err := q.Query(ctx, `SELECT id, category_id, name, name_en, description, image_url, price, published,
		sold_out, needs_prep, delivery_available, pickup_available, sort, station_id, photos, details, dine_in_available, code,
		kind, dur_do, dur_wait, dur_do2, buffer_min, online_bookable, price_from, staff_need, chosen_fee, book_shape, svc_where
		FROM menu_items WHERE branch_id=$1 AND NOT archived AND (published OR NOT $2) ORDER BY sort, id`,
		branchID, publishedOnly)
	if err != nil {
		return nil, err
	}
	items := []*Item{}
	byID := map[int64]*Item{}
	for rows.Next() {
		it := &Item{Groups: []OptionGroup{}, TemplateIDs: []int64{}, Notes: []NoteGroup{}}
		var sp ServiceSpec
		if err := rows.Scan(&it.ID, &it.CategoryID, &it.Name, &it.NameEn, &it.Description, &it.ImageURL,
			&it.Price, &it.Published, &it.SoldOut, &it.NeedsPrep, &it.DeliveryAvailable,
			&it.PickupAvailable, &it.Sort, &it.StationID, &it.Photos, &it.Details, &it.DineInAvailable, &it.Code,
			&it.Kind, &sp.DurDo, &sp.DurWait, &sp.DurDo2, &sp.Buffer, &sp.OnlineBookable, &sp.PriceFrom, &sp.StaffNeed,
			&sp.ChosenFee, &sp.BookShape, &sp.Where); err != nil {
			rows.Close()
			return nil, err
		}
		if it.Kind == ItemService {
			sp.LevelPrices, sp.StaffIDs, sp.RoomKinds = []LevelPrice{}, []int64{}, []int64{}
			it.Service = &sp
		}
		items = append(items, it)
		byID[it.ID] = it
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.Query(ctx, `SELECT g.id, g.item_id, g.name, g.name_en, g.min_select, g.max_select, g.template_id,
		COALESCE(t.purpose, ''), COALESCE(t.allow_qty, false), g.sort
		FROM option_groups g JOIN menu_items i ON i.id = g.item_id LEFT JOIN option_templates t ON t.id = g.template_id
		WHERE i.branch_id=$1 AND NOT i.archived ORDER BY g.sort, g.id`, branchID)
	if err != nil {
		return nil, err
	}
	type gref struct {
		item *Item
		idx  int
	}
	groups := map[int64]gref{}
	for rows.Next() {
		var g OptionGroup
		var itemID int64
		if err := rows.Scan(&g.ID, &itemID, &g.Name, &g.NameEn, &g.MinSelect, &g.MaxSelect, &g.TemplateID, &g.TemplatePurpose, &g.Qty, &g.Pos); err != nil {
			rows.Close()
			return nil, err
		}
		g.Options = []Option{}
		if it, ok := byID[itemID]; ok {
			it.Groups = append(it.Groups, g)
			groups[g.ID] = gref{it, len(it.Groups) - 1}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.Query(ctx, `SELECT o.id, o.group_id, o.name, o.name_en, o.price_delta, o.sold_out, o.code, o.template_item_id,
		o.extra_min, o.preset, o.price_custom
		FROM options o JOIN option_groups g ON g.id = o.group_id JOIN menu_items i ON i.id = g.item_id
		WHERE i.branch_id=$1 AND NOT i.archived ORDER BY o.sort, o.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o Option
		var groupID int64
		if err := rows.Scan(&o.ID, &groupID, &o.Name, &o.NameEn, &o.PriceDelta, &o.SoldOut, &o.Code, &o.TemplateItemID,
			&o.ExtraMin, &o.Preset, &o.PriceCustom); err != nil {
			return nil, err
		}
		if ref, ok := groups[groupID]; ok {
			ref.item.Groups[ref.idx].Options = append(ref.item.Groups[ref.idx].Options, o)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := attachNotes(ctx, q, branchID, items); err != nil {
		return nil, err
	}
	if err := attachServiceSpecs(ctx, q, branchID, byID); err != nil {
		return nil, err
	}
	if err := attachStock(ctx, q, branchID, items); err != nil {
		return nil, err
	}
	if !publishedOnly {
		if err := attachOverrides(ctx, q, branchID, byID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func loadMenu(ctx context.Context, q Querier, branchID int64, publishedOnly bool) ([]Category, error) {
	rows, err := q.Query(ctx, `SELECT id, name, name_en, sort, required FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	cats := []Category{}
	idx := map[int64]int{}
	for rows.Next() {
		c := Category{Items: []Item{}}
		if err := rows.Scan(&c.ID, &c.Name, &c.NameEn, &c.Sort, &c.Required); err != nil {
			rows.Close()
			return nil, err
		}
		idx[c.ID] = len(cats)
		cats = append(cats, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	items, err := loadItems(ctx, q, branchID, publishedOnly)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if i, ok := idx[it.CategoryID]; ok {
			cats[i].Items = append(cats[i].Items, *it)
		}
	}
	return cats, nil
}

// Storefront is the anonymous, cacheable view of a branch.
type Storefront struct {
	Branch *Branch `json:"branch"`
	// Brand is the brand whose menu and promotions these are.
	Brand *BrandRef `json:"brand"`
	// Chain is the head office brand this brand is an outlet of: the page
	// offers to switch outlets when it has more than one (docs/CHAIN_DESIGN.md §8.3).
	Chain      *ChainRef   `json:"chain,omitempty"`
	Zones      []Zone      `json:"zones"`
	Categories []Category  `json:"categories"`
	Promotions []Promotion `json:"promotions"`
	// DinePromotions are the dine-in offers running now, shown on the table's
	// QR menu; the delivery storefront never shows them.
	DinePromotions []Promotion `json:"dine_promotions"`
	// ItemLimits are the purchase limits on items running now (item_limits.go)
	// for delivery and pickup orders; DineItemLimits those of table bills.
	ItemLimits     []ItemLimit `json:"item_limits"`
	DineItemLimits []ItemLimit `json:"dine_item_limits"`
	// ItemGifts are what buying an item comes with for free right now
	// (gifts.go), for delivery and pickup orders; DineItemGifts at the table.
	ItemGifts     []ItemGift `json:"item_gifts"`
	DineItemGifts []ItemGift `json:"dine_item_gifts"`
	// Slots are the times an order can be scheduled for (empty when the store
	// does not take scheduled orders).
	Slots []time.Time `json:"slots"`
	// Logo and Cover are the page's picture and cover: a brand's own, else
	// the store's (docs/STORE_THEME_DESIGN.md Q5).
	Logo  string `json:"logo"`
	Cover string `json:"cover"`
	// Theme is the template the page is drawn with, and how the owner set it
	// up: the delivery channel's, another's by ?channel= (StoreThemeFor).
	Theme *StoreTheme `json:"theme"`
	// Sales is the number of orders the store has taken; Rating sums up its reviews.
	Sales  int           `json:"sales"`
	Rating ReviewSummary `json:"rating"`
	// Media are the promotional pictures and videos at the top of the page.
	Media []Media `json:"media"`
	// Feed says whether the brand has posts, for the "动态" tab (docs/FEED_PLAZA_DESIGN.md §6.1).
	Feed StoreFeedInfo `json:"feed"`
	// OrderNotes are the store's notes for the whole order (整单备注) and
	// where each is offered: delivery, pickup, dine_in (ordering at a table).
	OrderNotes []OrderNote `json:"order_notes"`
	// MachineTranslated: some of the menu is shown machine translated.
	MachineTranslated bool `json:"machine_translated"`
	// TryMode: the page was opened with the store's link to try ordering
	// while it gets ready (set by the server from ?try=).
	TryMode bool `json:"try_mode"`
	// Canonical is the address search engines should know the page by: the
	// store's own domain, its number page, or its page in the mall
	// (docs/SEO_DESIGN.md §5.2; set by the server).
	Canonical string `json:"canonical,omitempty"`
}

func (a *App) Storefront(ctx context.Context, slug string) (*Storefront, error) {
	return a.StorefrontOf(ctx, slug, 0)
}

// StorefrontOf is the storefront of one of the store's brands (0 = the one
// the slug names, the main one for the store's own slug): its menu, names and
// prices, and its promotions. A brand other than the main one looks like a
// shop of its own (docs/MULTI_BRAND_DESIGN.md §9).
func (a *App) StorefrontOf(ctx context.Context, slug string, brandID int64) (*Storefront, error) {
	return a.StorefrontFor(ctx, slug, brandID, "")
}

// StorefrontFor is StorefrontOf for one way of selling: what the stock
// allows eaten here for dine_in (the table's menu, the dine-in desk), to go
// otherwise (stockFor, KC8).
func (a *App) StorefrontFor(ctx context.Context, slug string, brandID int64, service string) (*Storefront, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	var brand *Brand
	if brandID == 0 {
		brand, err = brandBySlug(ctx, a.DB, b.ID, slug)
	} else {
		brand, err = loadBrand(ctx, a.DB, b.ID, brandID)
	}
	if err == ErrNotFound {
		return nil, Err(http.StatusNotFound, "BRAND_UNKNOWN", "no such brand in this store")
	}
	if err != nil {
		return nil, err
	}
	// The storefront shows a suspended merchant the same way as a paused store.
	b.forBrand(brand)
	b.Paused = !b.takesOrders()
	a.forCustomer(b)
	zones, err := loadZones(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	for i := range zones {
		zones[i].EtaMinutes = b.etaFor(zones[i].EtaMinutes)
	}
	cats, err := brandMenuCategories(ctx, a.DB, b.ID, brand, true)
	if err != nil {
		return nil, err
	}
	// Categories with nothing published (for example only drafts) are not shown.
	shown := cats[:0]
	for _, c := range cats {
		if len(c.Items) > 0 {
			shown = append(shown, c)
		}
	}
	cats = shown
	sold, sales, err := a.storeSales(ctx, b.ID, brand.ID)
	if err != nil {
		return nil, err
	}
	inv, err := inventorySettings(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	hint := inv.LeftHint
	for i := range cats {
		for j := range cats[i].Items {
			it := &cats[i].Items[j]
			it.stockFor(service)
			it.forCustomers(hint)
			it.StationID = nil
			it.Sold = sold[it.ID]
		}
	}
	rating, err := reviewSummary(ctx, a.DB, b.ID, brand.ID)
	if err != nil {
		return nil, err
	}
	promos, err := livePromotions(ctx, a.DB, b, brand.ID, "delivery")
	if err != nil {
		return nil, err
	}
	dinePromos, err := livePromotions(ctx, a.DB, b, brand.ID, "dine_in")
	if err != nil {
		return nil, err
	}
	limits, err := storeLimits(ctx, a.DB, b, brand.ID, "delivery")
	if err != nil {
		return nil, err
	}
	dineLimits, err := storeLimits(ctx, a.DB, b, brand.ID, "dine_in")
	if err != nil {
		return nil, err
	}
	gifts, err := storeGifts(ctx, a.DB, b, brand.ID, "delivery")
	if err != nil {
		return nil, err
	}
	dineGifts, err := storeGifts(ctx, a.DB, b, brand.ID, "dine_in")
	if err != nil {
		return nil, err
	}
	ref := brand.Ref()
	theme, err := a.StoreThemeAt(ctx, b, &ref, "delivery")
	if err != nil {
		return nil, err
	}
	media, err := listMedia(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	logo, cover := b.LogoURL, b.CoverURL
	if !brand.IsMain {
		// the store's pictures are of its main brand
		media = []Media{}
		if brand.LogoURL != "" {
			logo = brand.LogoURL
		}
		if brand.CoverURL != "" {
			cover = brand.CoverURL
		}
	}
	feed, err := storeFeedInfo(ctx, a.DB, brand.ID)
	if err != nil {
		return nil, err
	}
	notes, err := orderNotes(ctx, a.DB, b.ID, "")
	if err != nil {
		return nil, err
	}
	chain, err := storeChain(ctx, a.DB, brand)
	if err != nil {
		return nil, err
	}
	return &Storefront{Brand: &ref, Chain: chain, Branch: b, Zones: zones, Categories: cats, Promotions: promos, DinePromotions: dinePromos, ItemLimits: limits, DineItemLimits: dineLimits, ItemGifts: gifts, DineItemGifts: dineGifts, Slots: b.Slots(time.Now()), Logo: logo, Cover: cover, Theme: theme,
		Sales: sales, Rating: *rating, Media: media, Feed: feed, OrderNotes: notes}, nil
}
