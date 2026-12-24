package httpapi

import (
	"encoding/base64"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// The stable open API's reads of batch 1 (docs/OPEN_API_DESIGN.md §6.2,
// §6.4): the key itself, stores, the catalog and orders. Ids are strings,
// money is whole cents with the currency beside it, times are RFC 3339 on
// the store's clock, lists page by cursor.

func (s *Server) openRoutes(r *gin.Engine) {
	g := r.Group("/open/v1", s.openDoor)
	g.GET("/openapi.json", s.openAPIDoc)
	s.open.routes["GET /open/v1/openapi.json"] = openRoute{Method: "GET", Path: "/open/v1/openapi.json", Class: classNone}

	s.openHandle(g, "GET", "/me", classRead, "key", "The key: its stores, permissions and limits", pAny, s.openMe)
	s.openHandle(g, "GET", "/stores", classRead, "stores", "The stores the key reaches", pAny, s.openStores)
	s.openHandle(g, "GET", "/stores/:store", classRead, "stores", "One store: hours, state, brands", pAny, s.openStoreOne)
	s.openHandle(g, "GET", "/stores/:store/catalog", classRead, "catalog", "Categories and goods with options and prices", pAny, s.openCatalog)
	s.openHandle(g, "GET", "/stores/:store/items/:item", classRead, "catalog", "One item", pAny, s.openItem)
	s.openHandle(g, "GET", "/stores/:store/orders", classRead, "orders", "Orders by status, changed since or created between", pOrderView, s.openOrders)
	s.openHandle(g, "GET", "/orders/:order", classRead, "orders", "One order with its lines, discounts, taxes and refunds", pOrderRead, s.openOrder)
	s.openHandle(g, "GET", "/orders/:order/money-events", classRead, "orders", "The order's money ledger", pOrderView, s.openMoneyEvents)
	s.openMoreRoutes(g)
	s.openWriteRoutes(g)
	s.openWriteRoutes2(g)
	s.openWriteRoutes3(g)
	s.openEditRoutes(g)
	s.openStockRoutes(g)
	s.openMoneyRoutes(g)
	s.openStoredRoutes(g)
	s.openWebhookRoutes(g)
	s.openReportRoutes(g)
	// the endpoints on their way out (§6.4)
	s.openRetire()
}

// ---- scope ----

// openStore reads :store and checks the key reaches it with one of perms;
// another merchant's store is not found (§5.5 ③).
func (s *Server) openStoreScope(c *gin.Context, perms []string) (int64, bool) {
	bid, err := strconv.ParseInt(c.Param("store"), 10, 64)
	if err != nil || bid <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	if err := s.openPerm(c, bid, perms); err != nil {
		fail(c, err)
		return 0, false
	}
	c.Set("open_branch", bid)
	return bid, true
}

// openOrderScope reads :order, the order number (docs/ORDER_NO_DESIGN.md
// §5.2; spaces allowed), and checks its store. Our running number is not
// an order here: not found, as any other.
func (s *Server) openOrderScope(c *gin.Context, perms []string) (int64, bool) {
	id, bid, err := s.App.OrderOfNo(c, c.Param("order"))
	if err != nil {
		fail(c, err)
		return 0, false
	}
	if err := s.openPerm(c, bid, perms); err != nil {
		fail(c, err)
		return 0, false
	}
	c.Set("open_branch", bid)
	return id, true
}

// openPerm is permError for a key: what it lacks is named, so that the
// owner knows what to tick (a key has no approvals, §6.6).
func (s *Server) openPerm(c *gin.Context, bid int64, perms []string) error {
	err := permError(c, bid, perms)
	if err == errForbidden {
		need := []string{}
		for _, p := range perms {
			if p != needAny && p != needKitchen {
				need = append(need, p)
			}
		}
		return app.ErrD(http.StatusForbidden, "FORBIDDEN", "the key lacks the permission this needs; the owner can tick it",
			map[string]any{"permissions": need})
	}
	return err
}

// ---- shapes ----

func sid(id int64) string { return strconv.FormatInt(id, 10) }

func sids(ids []int64) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = sid(id)
	}
	return out
}

var locCache sync.Map // time zone name → *time.Location

func storeLoc(tz string) *time.Location {
	if v, ok := locCache.Load(tz); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	locCache.Store(tz, loc)
	return loc
}

func tfmt(loc *time.Location, t time.Time) string { return t.In(loc).Format(time.RFC3339) }

func tfmtp(loc *time.Location, t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := tfmt(loc, *t)
	return &s
}

type openKeyView struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Mode        string           `json:"mode"`
	Hint        string           `json:"hint"`
	ExpiresAt   *string          `json:"expires_at"`
	AllStores   bool             `json:"all_stores"`
	StoreIDs    []string         `json:"store_ids"`
	Permissions []string         `json:"permissions"`
	Money       bool             `json:"money"`
	MoneyCaps   map[string]int64 `json:"money_caps"`
	PII         bool             `json:"customer_contacts"`
	ReadOnly    bool             `json:"read_only"`
	AllowedIPs  []string         `json:"allowed_ips"`
}

type openLimitView struct {
	Read          string `json:"read"`
	Write         string `json:"write"`
	Heavy         string `json:"heavy"`
	Quarter       int    `json:"per_15_minutes"`
	QuarterUsed   int    `json:"per_15_minutes_used"`
	Concurrent    int    `json:"concurrent"`
	Merchant      string `json:"merchant"`
	MerchantDaily int    `json:"merchant_daily"`
	DailyUsed     int    `json:"merchant_daily_used"`
}

func (s *Server) openMe(c *gin.Context) {
	caller := openCaller(c)
	k := caller.Key
	loc := storeLoc(caller.Timezone)
	stores := []string{}
	for _, r := range caller.User.Roles {
		stores = append(stores, sid(r.BranchID))
	}
	lim := s.limitTable(c).For(k.ID, k.MerchantID)
	if k.Mode == "test" {
		lim = lim.Halved()
	}
	q, d := s.OpenStats.Used(k.ID, k.MerchantID)
	perSec := func(l app.OpenLimit) string { return strconv.Itoa(l.Rate) + "/s, burst " + strconv.Itoa(l.Burst) }
	c.JSON(200, gin.H{"data": gin.H{
		"key": openKeyView{ID: sid(k.ID), Name: k.Name, Mode: k.Mode, Hint: k.Hint, ExpiresAt: tfmtp(loc, k.ExpiresAt),
			AllStores: k.AllBranches, StoreIDs: stores, Permissions: k.Perms, Money: k.Money, MoneyCaps: k.MoneyCaps,
			PII: k.PII, ReadOnly: k.ReadOnly, AllowedIPs: k.AllowedIPs},
		"merchant": gin.H{"id": sid(k.MerchantID), "name": caller.MerchantName, "timezone": caller.Timezone},
		"limits": openLimitView{Read: perSec(lim.Read), Write: perSec(lim.Write),
			Heavy:   strconv.Itoa(lim.Heavy.Rate) + "/min, burst " + strconv.Itoa(lim.Heavy.Burst),
			Quarter: lim.Quarter.Rate, QuarterUsed: q, Concurrent: lim.Concurrent.Rate, Merchant: perSec(lim.Merchant),
			MerchantDaily: lim.MerchantDaily.Rate, DailyUsed: d},
	}})
}

type openBrandView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Code      string `json:"code"`
	Main      bool   `json:"main"`
	Status    string `json:"status"`
	DineIn    bool   `json:"dine_in"`
	Delivery  bool   `json:"delivery"`
	Paused    bool   `json:"paused"`
	OpenTime  string `json:"open_time"`
	CloseTime string `json:"close_time"`
}

type openStoreView struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	NameEn          string          `json:"name_en"`
	NameLocalized   string          `json:"name_localized,omitempty"`
	Slug            string          `json:"slug"`
	StoreCode       string          `json:"store_code"`
	BusinessType    string          `json:"business_type"`
	Timezone        string          `json:"timezone"`
	Currency        string          `json:"currency"`
	CountryCode     string          `json:"country_code"`
	City            string          `json:"city"`
	Address         string          `json:"address"`
	Phone           string          `json:"phone"`
	Lat             *float64        `json:"lat"`
	Lng             *float64        `json:"lng"`
	OpenTime        string          `json:"open_time"`
	CloseTime       string          `json:"close_time"`
	DayResetTime    string          `json:"day_reset_time"`
	OpenNow         bool            `json:"open_now"`
	Paused          bool            `json:"paused"`
	Preparing       bool            `json:"preparing"`
	Suspended       bool            `json:"suspended"`
	ServiceModes    []string        `json:"service_modes"`
	DeliveryEnabled bool            `json:"delivery_enabled"`
	PickupEnabled   bool            `json:"pickup_enabled"`
	TaxRateBP       int             `json:"tax_rate_bp"`
	TaxInclusive    bool            `json:"tax_inclusive"`
	ServiceChargeBP int             `json:"service_charge_bp"`
	PackagingFee    int64           `json:"packaging_fee"`
	MinOrderAmount  int64           `json:"min_order_amount"`
	Brands          []openBrandView `json:"brands"`
}

func openStoreOf(st app.OpenStore) openStoreView {
	b := st.Branch
	v := openStoreView{ID: sid(b.ID), Name: b.Name, NameEn: b.NameEn, NameLocalized: b.NameTr, Slug: b.Slug,
		StoreCode: b.StoreCode, BusinessType: b.BusinessType, Timezone: b.Timezone, Currency: b.Currency,
		CountryCode: b.CountryCode, City: b.City, Address: b.Address, Phone: b.Phone, Lat: b.Lat, Lng: b.Lng,
		OpenTime: b.OpenTime, CloseTime: b.CloseTime, DayResetTime: b.DayResetTime, OpenNow: b.OpenNow,
		Paused: b.Paused, Preparing: b.Preparing, Suspended: b.Suspended, ServiceModes: b.ServiceModes,
		DeliveryEnabled: b.DeliveryEnabled, PickupEnabled: b.PickupEnabled, TaxRateBP: b.TaxRateBP,
		TaxInclusive: b.TaxInclusive, ServiceChargeBP: b.ServiceChargeBP, PackagingFee: b.PackagingFee,
		MinOrderAmount: b.MinOrderAmount, Brands: []openBrandView{}}
	if v.ServiceModes == nil {
		v.ServiceModes = []string{}
	}
	for _, br := range st.Brands {
		v.Brands = append(v.Brands, openBrandView{ID: sid(br.ID), Name: br.Name, NameEn: br.NameEn, Code: br.Code,
			Main: br.IsMain, Status: br.Status, DineIn: br.DineIn, Delivery: br.Delivery, Paused: br.Paused,
			OpenTime: br.OpenTime, CloseTime: br.CloseTime})
	}
	return v
}

// openLang is the language asked for in Accept-Language, "" when none.
func openLang(c *gin.Context) string {
	return app.LangFromHeader(c.GetHeader("Accept-Language"))
}

func (s *Server) openStores(c *gin.Context) {
	caller := openCaller(c)
	ids := []int64{}
	for _, r := range caller.User.Roles {
		ids = append(ids, r.BranchID)
	}
	l, err := s.App.OpenStores(c, ids, openLang(c))
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]openStoreView, len(l))
	for i, st := range l {
		out[i] = openStoreOf(st)
	}
	c.JSON(200, gin.H{"data": out})
}

func (s *Server) openStoreOne(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pAny)
	if !ok {
		return
	}
	l, err := s.App.OpenStores(c, []int64{bid}, openLang(c))
	if err != nil {
		fail(c, err)
		return
	}
	if len(l) == 0 {
		fail(c, app.ErrNotFound)
		return
	}
	c.JSON(200, gin.H{"data": openStoreOf(l[0])})
}

// ---- catalog ----

type openOptionView struct {
	ID            string `json:"id"`
	Code          string `json:"code,omitempty"`
	Name          string `json:"name"`
	NameEn        string `json:"name_en"`
	NameLocalized string `json:"name_localized,omitempty"`
	PriceDelta    int64  `json:"price_delta"`
	SoldOut       bool   `json:"sold_out"`
	Preset        bool   `json:"preset"`
}

type openGroupView struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	NameEn        string           `json:"name_en"`
	NameLocalized string           `json:"name_localized,omitempty"`
	MinSelect     int              `json:"min_select"`
	MaxSelect     int              `json:"max_select"`
	Quantities    bool             `json:"quantities"`
	Options       []openOptionView `json:"options"`
}

type openPlatformPrice struct {
	PlatformID string `json:"platform_id"`
	Price      int64  `json:"price"`
}

type openItemView struct {
	ID                   string              `json:"id"`
	CategoryID           string              `json:"category_id"`
	Code                 string              `json:"code"`
	Kind                 string              `json:"kind"`
	Name                 string              `json:"name"`
	NameEn               string              `json:"name_en"`
	NameLocalized        string              `json:"name_localized,omitempty"`
	Description          string              `json:"description"`
	DescriptionLocalized string              `json:"description_localized,omitempty"`
	ImageURL             string              `json:"image_url"`
	Currency             string              `json:"currency"`
	Price                int64               `json:"price"`
	PlatformPrices       []openPlatformPrice `json:"platform_prices"`
	Published            bool                `json:"published"`
	SoldOut              bool                `json:"sold_out"`
	StockLeft            *int64              `json:"stock_left"`
	Delivery             bool                `json:"delivery"`
	Pickup               bool                `json:"pickup"`
	DineIn               bool                `json:"dine_in"`
	Sort                 int                 `json:"sort"`
	OptionGroups         []openGroupView     `json:"option_groups"`
}

type openCategoryView struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	NameEn        string         `json:"name_en"`
	NameLocalized string         `json:"name_localized,omitempty"`
	Sort          int            `json:"sort"`
	Required      bool           `json:"required"`
	Items         []openItemView `json:"items"`
}

func openItemOf(it *app.Item, currency string) openItemView {
	v := openItemView{ID: sid(it.ID), CategoryID: sid(it.CategoryID), Code: it.Code, Kind: it.Kind, Name: it.Name,
		NameEn: it.NameEn, NameLocalized: it.NameTr, Description: it.Description, DescriptionLocalized: it.DescriptionTr,
		ImageURL: it.ImageURL, Currency: currency, Price: it.Price, PlatformPrices: []openPlatformPrice{},
		Published: it.Published, SoldOut: it.SoldOut, StockLeft: it.Left, Delivery: it.DeliveryAvailable,
		Pickup: it.PickupAvailable, DineIn: it.DineInAvailable, Sort: it.Sort, OptionGroups: []openGroupView{}}
	pids := make([]int64, 0, len(it.PlatformPrices))
	for p := range it.PlatformPrices {
		pids = append(pids, p)
	}
	slices.Sort(pids)
	for _, p := range pids {
		v.PlatformPrices = append(v.PlatformPrices, openPlatformPrice{PlatformID: sid(p), Price: it.PlatformPrices[p]})
	}
	for _, g := range it.Groups {
		gv := openGroupView{ID: sid(g.ID), Name: g.Name, NameEn: g.NameEn, NameLocalized: g.NameTr, MinSelect: g.MinSelect,
			MaxSelect: g.MaxSelect, Quantities: g.Qty, Options: []openOptionView{}}
		for _, o := range g.Options {
			gv.Options = append(gv.Options, openOptionView{ID: sid(o.ID), Code: o.Code, Name: o.Name, NameEn: o.NameEn,
				NameLocalized: o.NameTr, PriceDelta: o.PriceDelta, SoldOut: o.SoldOut, Preset: o.Preset})
		}
		v.OptionGroups = append(v.OptionGroups, gv)
	}
	return v
}

func (s *Server) storeCurrency(c *gin.Context, bid int64) string {
	for _, r := range currentUser(c).Roles {
		if r.BranchID == bid {
			return r.Currency
		}
	}
	return ""
}

func (s *Server) openCatalog(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pAny)
	if !ok {
		return
	}
	cats, err := s.App.OpenCatalog(c, bid, queryInt(c, "brand_id"), openLang(c))
	if err != nil {
		fail(c, err)
		return
	}
	cur := s.storeCurrency(c, bid)
	out := make([]openCategoryView, len(cats))
	for i, cat := range cats {
		out[i] = openCategoryView{ID: sid(cat.ID), Name: cat.Name, NameEn: cat.NameEn, NameLocalized: cat.NameTr,
			Sort: cat.Sort, Required: cat.Required, Items: []openItemView{}}
		for j := range cat.Items {
			out[i].Items = append(out[i].Items, openItemOf(&cat.Items[j], cur))
		}
	}
	var brand *string
	if b := queryInt(c, "brand_id"); b != 0 {
		brand = new(string)
		*brand = sid(b)
	}
	c.JSON(200, gin.H{"data": gin.H{"store_id": sid(bid), "brand_id": brand, "currency": cur, "categories": out}})
}

func (s *Server) openItem(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pAny)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("item"), 10, 64)
	if err != nil {
		fail(c, app.ErrNotFound)
		return
	}
	cats, err := s.App.OpenCatalog(c, bid, queryInt(c, "brand_id"), openLang(c))
	if err != nil {
		fail(c, err)
		return
	}
	for _, cat := range cats {
		for j := range cat.Items {
			if cat.Items[j].ID == id {
				c.JSON(200, gin.H{"data": openItemOf(&cat.Items[j], s.storeCurrency(c, bid))})
				return
			}
		}
	}
	fail(c, app.ErrNotFound)
}

// ---- orders ----

type openAmounts struct {
	Currency         string `json:"currency"`
	Subtotal         int64  `json:"subtotal"`
	PackagingFee     int64  `json:"packaging_fee"`
	DeliveryFee      int64  `json:"delivery_fee"`
	ServiceCharge    int64  `json:"service_charge"`
	Tax              int64  `json:"tax"`
	TaxInclusive     bool   `json:"tax_inclusive"`
	TaxRateBP        int    `json:"tax_rate_bp"`
	Discount         int64  `json:"discount"`
	MerchantDiscount int64  `json:"merchant_discount"`
	PlatformSubsidy  int64  `json:"platform_subsidy"`
	StaffDiscount    int64  `json:"staff_discount"`
	RoundOff         int64  `json:"round_off"`
	Total            int64  `json:"total"`
	Refunded         int64  `json:"refunded"`
	BalancePaid      int64  `json:"balance_paid"`
	Due              int64  `json:"due"`
}

type openDiscountView struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	FundedBy string `json:"funded_by"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

type openLineOption struct {
	Group      string `json:"group"`
	Name       string `json:"name"`
	NameEn     string `json:"name_en"`
	PriceDelta int64  `json:"price_delta"`
	Qty        int    `json:"qty"`
}

type openLineView struct {
	ID            string           `json:"id"`
	ItemID        string           `json:"item_id"`
	Kind          string           `json:"kind"`
	Name          string           `json:"name"`
	NameEn        string           `json:"name_en"`
	Qty           int              `json:"qty"`
	Currency      string           `json:"currency"`
	UnitPrice     int64            `json:"unit_price"`
	LineTotal     int64            `json:"line_total"`
	DiscountShare int64            `json:"discount_share"`
	ServiceShare  int64            `json:"service_charge_share"`
	TaxShare      int64            `json:"tax_share"`
	Gift          bool             `json:"gift"`
	Options       []openLineOption `json:"options"`
	Note          string           `json:"note"`
	PrepStatus    string           `json:"prep_status"`
	Batch         int              `json:"batch"`
}

type openRefundView struct {
	ID        string `json:"id"`
	Currency  string `json:"currency"`
	Amount    int64  `json:"amount"`
	ToBalance int64  `json:"to_balance"`
	Method    string `json:"method"`
	Reason    string `json:"reason"`
	At        string `json:"at"`
}

type openPlatformView struct {
	PlatformID string `json:"platform_id"`
	Name       string `json:"name"`
	OrderNo    string `json:"order_no"`
	Currency   string `json:"currency"`
	Receivable int64  `json:"receivable"`
	Commission int64  `json:"commission"`
	OtherFees  int64  `json:"other_fees"`
	Payout     int64  `json:"payout"`
	// Deducted and Credited are what the platform took back and added
	// since (both already in Receivable); Revision is the platform's
	// version of an order it pushed: 1 as it came, more once it changed
	// the order (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7)
	Deducted int64 `json:"deducted"`
	Credited int64 `json:"credited"`
	Revision int   `json:"revision"`
	// DeliveryBy: platform (its rider collects the order), store (the
	// store delivers it itself: the order has an address) or customer
	// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5)
	DeliveryBy string `json:"delivery_by"`
}

type openAddress struct {
	Area      string   `json:"area"`
	PlaceName string   `json:"place_name"`
	Line      string   `json:"line,omitempty"`
	Unit      string   `json:"unit,omitempty"`
	Note      string   `json:"note,omitempty"`
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
}

type openCustomer struct {
	Name     string            `json:"name"`
	Phone    string            `json:"phone"`
	MemberNo *int              `json:"member_no"`
	Contact  map[string]string `json:"contact"`
	Masked   bool              `json:"masked"`
}

type openOrderView struct {
	ID      string `json:"id"`
	StoreID string `json:"store_id"`
	Number  string `json:"number"`
	// DaySeq is the store's number of the day (#23) on its kitchen tickets
	// and pickup screen, SeqDay the business day it is of; none until the
	// store takes the order on (docs/ORDER_SEQ_DESIGN.md §5.4).
	DaySeq        *int               `json:"day_seq,omitempty"`
	SeqDay        string             `json:"seq_day,omitempty"`
	Kind          string             `json:"kind"`
	Type          string             `json:"type"`
	Channel       string             `json:"channel"`
	ServiceType   string             `json:"service_type"`
	Status        string             `json:"status"`
	Acceptance    string             `json:"acceptance_status"`
	Packing       string             `json:"packing_status"`
	Fulfillment   string             `json:"fulfillment_status"`
	Payment       string             `json:"payment_status"`
	PaymentMethod string             `json:"payment_method"`
	PayType       string             `json:"pay_type"`
	CloseReason   string             `json:"close_reason"`
	Brand         *openBrandRef      `json:"brand"`
	Customer      openCustomer       `json:"customer"`
	Address       *openAddress       `json:"address"`
	Table         string             `json:"table,omitempty"`
	Note          string             `json:"note"`
	ScheduledFor  *string            `json:"scheduled_for"`
	Amounts       openAmounts        `json:"amounts"`
	Discounts     []openDiscountView `json:"discounts"`
	Lines         []openLineView     `json:"lines"`
	Refunds       []openRefundView   `json:"refunds"`
	Platform      *openPlatformView  `json:"platform"`
	BusinessDate  string             `json:"business_date"`
	CreatedAt     string             `json:"created_at"`
	AcceptedAt    *string            `json:"accepted_at"`
	CompletedAt   *string            `json:"completed_at"`
	ClosedAt      *string            `json:"closed_at"`
	// DetailsChangedAt: when the store last changed its details
	// (docs/ORDER_EDIT_DESIGN.md §10)
	DetailsChangedAt *string `json:"details_changed_at"`
	// ChangeRequest is the customer's latest request to change the order
	// (order.change_requested, docs/ORDER_EDIT_DESIGN.md §7, §10)
	ChangeRequest *openChangeRequestView `json:"change_request,omitempty"`
	UpdatedAt     string                 `json:"updated_at"`
	// Version is what a write's expected_version compares (another change
	// since: 409 VERSION_CONFLICT); ManifestVersion moves with the goods on
	// it, which a table's checkout compares.
	Version         int `json:"version"`
	ManifestVersion int `json:"manifest_version"`
	// CashTender is what the customer said they pay the rider with (a
	// delivery paid at the door), ChangeTo how they want the change of it:
	// cash, credit (all of it into their balance at the store) or notes
	// (the notes back, the rest into the balance). Change, once the cash
	// was taken at the door: what they handed over and where the change
	// went (docs/CHANGE_TO_BALANCE_DESIGN.md §9). The change is no money
	// of the order: amounts does not count it.
	CashTender *int64                `json:"cash_tender,omitempty"`
	ChangeTo   string                `json:"change_to,omitempty"`
	Change     *openTenderChangeView `json:"change,omitempty"`
	// PlatformServiceFee is what our platform charges the merchant for the
	// order (docs/PLATFORM_FEE_DESIGN.md §4.14): null when it has none. Not
	// the delivery apps' commission, which is platform. The fee is the
	// merchant's cost and no money of the order: amounts does not count it.
	PlatformServiceFee *openServiceFeeView `json:"platform_service_fee"`
}

// openServiceFeeView is the platform's fee of an order. State: estimate
// (not completed yet: base and fee are what it would be charged as it
// stands), charged (completed: fee is what it owes for the order now,
// charged at completion less returned on refunds), none (cancelled, or
// completed and charged nothing).
type openServiceFeeView struct {
	Source    string  `json:"source"`
	RateBP    int     `json:"rate_bp"`
	Cap       int64   `json:"cap"`
	State     string  `json:"state"`
	Currency  string  `json:"currency"`
	Base      int64   `json:"base"`
	Fee       int64   `json:"fee"`
	Charged   int64   `json:"charged"`
	Returned  int64   `json:"returned"`
	ChargedAt *string `json:"charged_at"`
}

// openTenderChangeView is the change of a delivery paid at the door as it was
// given: To is the way it was given there (the customer's own choice is the
// order's change_to).
type openTenderChangeView struct {
	Currency string `json:"currency"`
	To       string `json:"to"`
	Given    int64  `json:"given"`
	Stored   int64  `json:"stored"`
	CashBack int64  `json:"cash_back"`
}

// openChangeRequestView is a customer's request to change their order:
// what they asked for (the contacts masked without the key's customer
// contacts), the money as quoted to them, until when it may be answered
// and how it ended.
type openChangeRequestView struct {
	ID           string            `json:"id"`
	Status       string            `json:"status"`
	Fields       []app.FieldChange `json:"fields"`
	ZoneFrom     string            `json:"zone_from,omitempty"`
	ZoneTo       string            `json:"zone_to,omitempty"`
	Money        *app.ChangeMoney  `json:"money,omitempty"`
	RejectReason string            `json:"reject_reason,omitempty"`
	RejectNote   string            `json:"reject_note,omitempty"`
	EndReason    string            `json:"end_reason,omitempty"`
	ExpiresAt    string            `json:"expires_at"`
	At           string            `json:"at"`
	DecidedAt    *string           `json:"decided_at"`
}

type openBrandRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// roundCoord keeps two decimals of a coordinate, about a kilometre (§6.7).
func roundCoord(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := math.Round(*p*100) / 100
	return &v
}

// openOrderOf shapes an order; without the key's customer_contacts the
// customer's phone, address and other ways to reach them are cut (§6.7).
func openOrderOf(o *app.Order, m app.OpenOrderMeta, pii bool) openOrderView {
	loc := storeLoc(o.Timezone)
	cur := o.Currency
	// id: the platform-wide order number, never our running number
	// (docs/ORDER_NO_DESIGN.md §5.2); number: the store's own (Hippo-5)
	v := openOrderView{ID: o.OrderNo, StoreID: sid(o.BranchID), Number: o.PublicNo, DaySeq: o.DaySeq, SeqDay: o.SeqDay, Kind: o.Kind,
		Type: o.OrderType, Channel: o.Channel, ServiceType: o.ServiceType, Status: o.DisplayStatus,
		Acceptance: o.AcceptanceStatus, Packing: o.PackingStatus, Fulfillment: o.FulfillmentStatus, Payment: o.PaymentStatus,
		PaymentMethod: o.PaymentMethod, PayType: o.PayType, CloseReason: o.CloseReason, Note: o.Note, Table: o.TableName,
		ScheduledFor: tfmtp(loc, o.ScheduledFor), BusinessDate: m.BusinessDate, CreatedAt: tfmt(loc, o.CreatedAt),
		AcceptedAt: tfmtp(loc, o.AcceptedAt), CompletedAt: tfmtp(loc, o.CompletedAt), ClosedAt: tfmtp(loc, o.ClosedAt),
		DetailsChangedAt: tfmtp(loc, o.DetailsChangedAt),
		UpdatedAt:        tfmt(loc, m.UpdatedAt), Discounts: []openDiscountView{}, Lines: []openLineView{}, Refunds: []openRefundView{},
		Version: o.Version, ManifestVersion: o.ManifestVersion}
	if o.BrandID != 0 {
		v.Brand = &openBrandRef{ID: sid(o.BrandID), Name: o.BrandName}
	}
	if o.ServiceType == "delivery" {
		v.CashTender, v.ChangeTo = o.CashTender, o.ChangeTo
	}
	if tc := o.TenderChange; tc != nil && tc.Done && tc.Given != nil {
		v.Change = &openTenderChangeView{Currency: cur, To: tc.To, Given: *tc.Given, Stored: tc.Store, CashBack: tc.Back}
	}
	if f := m.Fee; f != nil {
		v.PlatformServiceFee = &openServiceFeeView{Source: f.Source, RateBP: f.RateBP, Cap: f.Cap, State: f.State, Currency: f.Currency,
			Base: f.Base, Fee: f.Fee, Charged: f.Charged, Returned: f.Returned, ChargedAt: tfmtp(loc, f.ChargedAt)}
	}
	if r := o.ChangeRequest; r != nil {
		v.ChangeRequest = &openChangeRequestView{ID: sid(r.ID), Status: r.Status, Fields: maskChanges(r.Fields, pii),
			ZoneFrom: r.ZoneFrom, ZoneTo: r.ZoneTo, Money: r.Money, RejectReason: r.RejectReason, RejectNote: r.RejectNote,
			EndReason: r.EndReason, ExpiresAt: tfmt(loc, r.ExpiresAt), At: tfmt(loc, r.At), DecidedAt: tfmtp(loc, r.DecidedAt)}
	}
	t := o.Totals
	v.Amounts = openAmounts{Currency: cur, Subtotal: t.Subtotal, PackagingFee: t.PackagingFee, DeliveryFee: t.DeliveryFee,
		ServiceCharge: t.ServiceCharge, Tax: t.TaxAmount, TaxInclusive: t.TaxInclusive, TaxRateBP: t.TaxRateBP,
		Discount: t.Discount, MerchantDiscount: t.MerchantDiscount, PlatformSubsidy: t.PlatformSubsidy,
		StaffDiscount: t.StaffDiscount, RoundOff: t.RoundOff, Total: t.Total, Refunded: o.Refunded,
		BalancePaid: o.CreditPaid, Due: o.Due}
	for _, d := range o.Discounts {
		v.Discounts = append(v.Discounts, openDiscountView{Kind: d.Kind, Name: d.Name, NameEn: d.NameEn, FundedBy: d.FundedBy,
			Currency: cur, Amount: d.Amount})
	}
	for _, it := range o.Items {
		l := openLineView{ID: sid(it.ID), ItemID: sid(it.ItemID), Kind: it.LineKind, Name: it.Name, NameEn: it.NameEn,
			Qty: it.Qty, Currency: cur, UnitPrice: it.UnitPrice, LineTotal: it.LineTotal, DiscountShare: it.DiscountShare,
			ServiceShare: it.ServiceShare, TaxShare: it.TaxShare, Gift: it.Gift, Options: []openLineOption{}, Note: it.Note,
			PrepStatus: it.PrepStatus, Batch: it.BatchSeq}
		for _, op := range it.Options {
			l.Options = append(l.Options, openLineOption{Group: op.Group, Name: op.Name, NameEn: op.NameEn,
				PriceDelta: op.PriceDelta, Qty: max(1, op.Qty)})
		}
		v.Lines = append(v.Lines, l)
	}
	for _, r := range o.Refunds {
		v.Refunds = append(v.Refunds, openRefundView{ID: sid(r.ID), Currency: cur, Amount: r.Amount, ToBalance: r.ToCredit,
			Method: r.Method, Reason: r.Reason, At: tfmt(loc, r.At)})
	}
	if p := o.Platform; p != nil {
		v.Platform = &openPlatformView{PlatformID: sid(p.PlatformID), Name: p.Name, OrderNo: p.OrderNo, Currency: cur,
			Receivable: p.Receivable, Commission: p.Commission, OtherFees: p.OtherFees, Payout: p.Payout,
			Deducted: p.Deducted, Credited: p.Credited, Revision: 1, DeliveryBy: app.PushDeliveryBy(p.Pickup)}
		if p.Push != nil {
			v.Platform.Revision = p.Push.Revision
		}
	}
	v.Customer = openCustomer{Name: o.CustomerName, MemberNo: o.MemberNo, Contact: map[string]string{}, Masked: !pii}
	if o.ServiceType == "delivery" || o.AddressLine != "" || o.ZoneName != "" {
		v.Address = &openAddress{Area: o.ZoneName, PlaceName: o.PlaceName, Lat: o.DestLat, Lng: o.DestLng}
	}
	contacts := map[string]string{"phone": o.ContactPhone, "wechat": o.ContactWechat, "telegram": o.ContactTelegram,
		"line": o.ContactLine, "whatsapp": o.ContactWhatsapp}
	if pii {
		v.Customer.Phone = o.CustomerPhone
		for k, x := range contacts {
			if x != "" {
				v.Customer.Contact[k] = x
			}
		}
		// a platform's order the store delivers: the number as the platform
		// gave it when it is not one we could read (a relay number), and
		// what to type after it
		if o.ContactPhone == "" && o.CustomerPhoneRaw != "" && o.ServiceType == "delivery" {
			v.Customer.Contact["phone"] = o.CustomerPhoneRaw
		}
		if o.ContactPin != "" {
			v.Customer.Contact["phone_pin"] = o.ContactPin
		}
		if v.Address != nil {
			v.Address.Line, v.Address.Unit, v.Address.Note = o.AddressLine, o.AddressUnit, o.AddressNote
		}
	} else {
		v.Customer.Phone = app.OpenMaskPhone(o.CustomerPhone)
		if o.ContactPhone != "" {
			v.Customer.Contact["phone"] = app.OpenMaskPhone(o.ContactPhone)
		}
		if v.Address != nil {
			v.Address.Lat, v.Address.Lng = roundCoord(o.DestLat), roundCoord(o.DestLng)
		}
	}
	return v
}

// openCursor is "u" or "c" (updated or created), the time and the id.
func encodeCursor(mode string, cur *app.OpenCursor) *string {
	if cur == nil {
		return nil
	}
	s := base64.RawURLEncoding.EncodeToString([]byte(mode + ":" + strconv.FormatInt(cur.At.UnixMicro(), 10) + ":" + cur.No))
	return &s
}

func decodeCursor(mode, s string) (*app.OpenCursor, error) {
	if s == "" {
		return nil, nil
	}
	bad := app.OpenFieldError("cursor", "not a cursor of this list; start again without it")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, bad
	}
	parts := strings.Split(string(b), ":")
	if len(parts) != 3 || parts[0] != mode {
		return nil, bad
	}
	us, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, bad
	}
	// the order number (review 4985cb9 D-4)
	if !orderno.Valid(parts[2]) {
		return nil, bad
	}
	return &app.OpenCursor{At: time.UnixMicro(us), No: parts[2]}, nil
}

func openTime(c *gin.Context, name string) (*time.Time, error) {
	v := c.Query(name)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, app.OpenFieldError(name, "a time in RFC 3339, like 2026-12-15T18:20:00+08:00")
	}
	return &t, nil
}

func openLimitParam(c *gin.Context) (int, error) {
	v := c.Query("limit")
	if v == "" {
		return 50, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100 {
		return 0, app.OpenFieldError("limit", "from 1 to 100")
	}
	return n, nil
}

func (s *Server) openOrders(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pOrderView)
	if !ok {
		return
	}
	q := app.OpenOrderQuery{BranchID: bid}
	var err error
	if q.Limit, err = openLimitParam(c); err != nil {
		fail(c, err)
		return
	}
	if st := c.Query("status"); st != "" {
		for _, x := range strings.Split(st, ",") {
			x = strings.TrimSpace(x)
			if !slices.Contains(app.OpenStatuses, x) {
				fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "unknown status",
					map[string]any{"field": "status", "allowed": app.OpenStatuses}))
				return
			}
			q.Statuses = append(q.Statuses, x)
		}
	}
	if k := c.Query("kind"); k != "" {
		if !slices.Contains([]string{"goods", "service", "parcel"}, k) {
			fail(c, app.OpenFieldError("kind", "goods, service or parcel"))
			return
		}
		q.Kind = k
	}
	since, err := openTime(c, "updated_since")
	if err != nil {
		fail(c, err)
		return
	}
	from, err := openTime(c, "created_from")
	if err != nil {
		fail(c, err)
		return
	}
	to, err := openTime(c, "created_to")
	if err != nil {
		fail(c, err)
		return
	}
	mode := "c"
	if since != nil {
		if from != nil || to != nil {
			fail(c, app.OpenFieldError("updated_since", "use either updated_since or created_from/created_to"))
			return
		}
		mode, q.UpdatedSince = "u", since
	} else {
		// by default the last 7 days; one end given, the range runs from it
		switch {
		case from == nil && to == nil:
			q.CreatedTo = time.Now().Add(time.Minute)
			q.CreatedFrom = q.CreatedTo.Add(-7 * 24 * time.Hour)
		case from == nil:
			q.CreatedTo, q.CreatedFrom = *to, to.Add(-7*24*time.Hour)
		case to == nil:
			q.CreatedFrom = *from
			q.CreatedTo = time.Now().Add(time.Minute)
			if q.CreatedTo.Sub(q.CreatedFrom) > app.OpenRangeMax {
				q.CreatedTo = q.CreatedFrom.Add(app.OpenRangeMax)
			}
		default:
			q.CreatedFrom, q.CreatedTo = *from, *to
		}
	}
	if q.After, err = decodeCursor(mode, c.Query("cursor")); err != nil {
		fail(c, err)
		return
	}
	list, meta, next, err := s.App.OpenOrders(c, q)
	if err != nil {
		fail(c, err)
		return
	}
	pii := openCaller(c).Key.PII
	out := make([]openOrderView, len(list))
	ids := make([]int64, len(list))
	for i, o := range list {
		out[i] = openOrderOf(o, meta[o.ID], pii)
		ids[i] = o.ID
	}
	if pii {
		_ = s.App.NotePIIReads(c, openCaller(c).Key.ID, "order", ids)
	}
	c.JSON(200, gin.H{"data": out, "next_cursor": encodeCursor(mode, next), "has_more": next != nil})
}

func (s *Server) openOrder(c *gin.Context) {
	id, ok := s.openOrderScope(c, pOrderRead)
	if !ok {
		return
	}
	o, m, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	c.JSON(200, gin.H{"data": openOrderOf(o, m, k.PII)})
}

type openMoneyEvent struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	By               string `json:"by"`
	Currency         string `json:"currency"`
	Subtotal         int64  `json:"subtotal"`
	Discount         int64  `json:"discount"`
	MerchantDiscount int64  `json:"merchant_discount"`
	PlatformSubsidy  int64  `json:"platform_subsidy"`
	StaffDiscount    int64  `json:"staff_discount"`
	RoundOff         int64  `json:"round_off"`
	ServiceCharge    int64  `json:"service_charge"`
	Tax              int64  `json:"tax"`
	Total            int64  `json:"total"`
	Refunded         int64  `json:"refunded"`
	TotalChange      int64  `json:"total_change"`
	At               string `json:"at"`
}

func (s *Server) openMoneyEvents(c *gin.Context) {
	id, ok := s.openOrderScope(c, pOrderView)
	if !ok {
		return
	}
	o, _, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	l, err := s.App.OrderMoneyEvents(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(o.Timezone)
	out := make([]openMoneyEvent, len(l))
	for i, e := range l {
		out[i] = openMoneyEvent{ID: sid(e.ID), Kind: e.Kind, By: e.ActorType, Currency: o.Currency, Subtotal: e.Subtotal,
			Discount: e.Discount, MerchantDiscount: e.MerchantDiscount, PlatformSubsidy: e.PlatformSubsidy,
			StaffDiscount: e.StaffDiscount, RoundOff: e.RoundOff, ServiceCharge: e.ServiceCharge, Tax: e.TaxAmount,
			Total: e.Total, Refunded: e.Refunded, TotalChange: e.DeltaTotal, At: tfmt(loc, e.CreatedAt)}
	}
	c.JSON(200, gin.H{"data": out})
}

// ---- the description ----

// openAPIDoc describes the stable API as OpenAPI 3.1, from the routes as
// registered, so that it cannot drift from them (§6.9).
// specObj is an object's schema for openapi.json; a list of required
// properties only when there is one (OpenAPI takes no null there).
func specObj(props map[string]any, required ...string) map[string]any {
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// orderParamDoc says what names an order in a path: its number
// (docs/ORDER_NO_DESIGN.md §5.2), as the order's id.
const orderParamDoc = "the order's id: its 20-digit order number (订单编号), as 20261215123541482912; spaces are let through"

// dayParamDoc says what names a day in a path.
const dayParamDoc = "a business day of the store, as 2026-12-15"

func (s *Server) openAPIDoc(c *gin.Context) {
	paths := map[string]map[string]any{}
	queries := openQueryDocs()
	shapes := openShapes()
	for _, r := range s.open.list {
		p := strings.TrimPrefix(r.Path, "/open/v1")
		shape := shapes.Routes[r.Method+" "+p]
		params := []map[string]any{}
		segs := strings.Split(p, "/")
		for i, seg := range segs {
			if strings.HasPrefix(seg, ":") {
				param := map[string]any{"name": seg[1:], "in": "path", "required": true,
					"schema": map[string]any{"type": "string"}}
				if seg == ":order" {
					param["description"] = orderParamDoc
				}
				if seg == ":day" {
					param["description"] = dayParamDoc
				}
				params = append(params, param)
				segs[i] = "{" + seg[1:] + "}"
			}
		}
		p = strings.Join(segs, "/")
		for _, q := range queries[r.Method+" "+r.Path] {
			params = append(params, map[string]any{"name": q.Name, "in": "query", "description": q.Description,
				"schema": map[string]any{"type": q.Type}})
		}
		perms := []string{}
		for _, x := range r.Perms {
			if x != needAny {
				perms = append(perms, x)
			}
		}
		op := map[string]any{"summary": r.Summary, "tags": []string{r.Tag}, "parameters": params,
			"x-hippo-limit": r.Class, "x-hippo-permissions": perms,
			"responses": map[string]any{
				"200": map[string]any{"description": "OK"},
				"401": map[string]any{"$ref": "#/components/responses/Error"},
				"403": map[string]any{"$ref": "#/components/responses/Error"},
				"404": map[string]any{"$ref": "#/components/responses/Error"},
				"429": map[string]any{"$ref": "#/components/responses/Error"},
				"503": map[string]any{"$ref": "#/components/responses/Error"},
			}}
		if r.Money {
			op["x-hippo-money"] = true
		}
		if r.Reads {
			// no GET, yet a read-only key may call it (asking for an export)
			op["x-hippo-reads"] = true
		}
		if x := r.Retiring; x != nil {
			// on its way out (§6.4): its answers carry Deprecation and Sunset
			op["deprecated"] = true
			op["x-hippo-deprecated-since"] = x.Since.Format(time.DateOnly)
			op["x-hippo-sunset"] = x.Sunset.Format(time.DateOnly)
			op["x-hippo-instead"] = x.Instead
		}
		if r.Method != "GET" {
			// a write: its Idempotency-Key and its body (§6.5)
			op["parameters"] = append(params, map[string]any{"name": "Idempotency-Key", "in": "header", "required": true,
				"description": "at most 100 characters; the same key with the same body answers the first result again for 24 hours",
				"schema":      map[string]any{"type": "string", "maxLength": openIdemMax}})
			if r.Body != nil {
				// a form sent whole (no properties listed) is always required
				must, _ := r.Body["required"].([]string)
				op["requestBody"] = map[string]any{"required": len(must) > 0 || r.Body["properties"] == nil,
					"content": map[string]any{"application/json": map[string]any{"schema": r.Body}}}
			}
			resp := op["responses"].(map[string]any)
			resp["409"] = map[string]any{"$ref": "#/components/responses/Error"}
			resp["422"] = map[string]any{"$ref": "#/components/responses/Error"}
		}
		// what it answers with, as open_shapes.txt lists it from the answers
		// the tests got (评估 96a6f25 第 3 批)
		if shape.Schema != nil {
			resp := op["responses"].(map[string]any)
			delete(resp, "200")
			for _, code := range shape.Status {
				resp[code] = map[string]any{"description": "OK",
					"content": map[string]any{"application/json": map[string]any{"schema": shape.Schema}}}
			}
		}
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		paths[p][strings.ToLower(r.Method)] = op
	}
	// what an address may hear (§6.8), as OpenAPI 3.1 says webhooks
	hooks := gin.H{}
	for _, t := range app.WebhookTypes {
		hooks[t] = gin.H{"post": gin.H{"summary": t, "requestBody": gin.H{"content": gin.H{"application/json": gin.H{"schema": gin.H{
			"$ref": "#/components/schemas/Event"}}}}, "responses": gin.H{"2XX": gin.H{"description": "received; anything else is tried again for 3 days"}}}}
	}
	// the things several routes answer with (an order, an item), and a
	// webhook message
	schemas := gin.H{}
	for name, schema := range shapes.Named {
		schemas[name] = schema
	}
	schemas["Event"] = gin.H{"type": "object", "description": "Signed as Standard Webhooks: webhook-id, webhook-timestamp, " +
		"webhook-signature (v1,base64 HMAC-SHA256 of id.timestamp.body with the address's whsec_ secret)",
		"properties": gin.H{"id": gin.H{"type": "string"}, "type": gin.H{"type": "string"}, "created_at": gin.H{"type": "string", "format": "date-time"},
			"store_id": gin.H{"type": "string"}, "brand_id": gin.H{"type": []string{"string", "null"}}, "api_version": gin.H{"type": "string"},
			"data": gin.H{"type": "object", "properties": gin.H{"object_type": gin.H{"type": "string"},
				"object_id": gin.H{"type": "string", "description": "the object's id; an order's is its order number"},
				"version":   gin.H{"type": "integer", "description": "drop a message older than the one you have: the order of arrival is not promised"},
				"object": gin.H{"type": []string{"object", "null"}, "description": "the object as the reads show it when the message is sent, not as it was when the event happened: " +
					"messages of several changes to one order may carry the same object and version; null once it is gone"},
				"previous": gin.H{"type": "object", "description": "what the event changed, as it was before it; " +
					"an order status event carries status, the order's status before the change"}}}}}
	tbl := s.limitTable(c)
	// with the Chinese of what it says beside the English (open_zh.go)
	doc, err := openZhInto(gin.H{
		"openapi": "3.1.0",
		"info": gin.H{"title": "Hippo Order open API", "version": "v1",
			"description": "Merchants' API. Ids are strings, money is whole cents with its currency, times are RFC 3339. " +
				"An order's id is its 20-digit order number (订单编号), the number customers and our support name it by; " +
				"its number is the store's own (Hippo-5). " +
				"Lists page with limit (at most 100) and cursor. Every answer carries X-Request-Id and the RateLimit headers. " +
				"v1 is frozen since " + OpenFrozenSince + ": it only gains fields and endpoints, so ignore fields you do not know. " +
				"An endpoint on its way out is marked deprecated here and answers Deprecation and Sunset headers " +
				"for at least 12 months before it stops.",
			// the day from which v1 only gains (§6.4)
			"x-hippo-frozen-since": OpenFrozenSince,
			// this site is the sandbox: keys are hm_test_ and get half (§10)
			"x-hippo-sandbox": s.App.OpenSandbox,
			// where the sandbox is, on the live site (OPEN_SANDBOX_URL)
			"x-hippo-sandbox-url": s.Cfg.OpenSandboxURL},
		"servers":  []gin.H{{"url": "/open/v1"}},
		"security": []gin.H{{"key": []string{}}},
		"paths":    paths,
		"webhooks": hooks,
		// the default limits of a key, as the platform set them now (§8.2)
		"x-hippo-limits": gin.H{"key": tbl.Defaults, "partner": tbl.PartnerDefaultsOr(), "test_keys_halved": true},
		"components": gin.H{
			"schemas":         schemas,
			"securitySchemes": gin.H{"key": gin.H{"type": "http", "scheme": "bearer", "description": "hm_live_… (hm_test_… on the sandbox)"}},
			"responses": gin.H{"Error": gin.H{"description": "An error", "content": gin.H{"application/json": gin.H{"schema": gin.H{
				"type": "object", "properties": gin.H{"error": gin.H{"type": "object", "properties": gin.H{
					"code": gin.H{"type": "string"}, "message": gin.H{"type": "string"},
					"details": gin.H{"type": "object"}, "request_id": gin.H{"type": "string"}}}}}}}}},
		},
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, doc)
}
