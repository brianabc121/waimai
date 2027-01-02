package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/help"
)

// ---- customer ----

func (s *Server) storefront(c *gin.Context) {
	// ?brand= is one of the store's brands (docs/MULTI_BRAND_DESIGN.md §5):
	// staff ordering under it see its menu, names and prices
	// ?service=dine_in: the table's menu and the dine-in desk, sold out by
	// what eating here takes (docs/PRICING_CHECK.md KC8)
	sf, err := s.App.StorefrontFor(c, c.Param("slug"), queryInt(c, "brand"), c.Query("service"))
	if err != nil {
		fail(c, err)
		return
	}
	// How the store divides its delivery area is the store's business. Where
	// the pin decides, customers get no areas at all; where they choose from a
	// list, they get the list without the outlines.
	if sf.Branch.ZoneMode == "map" {
		sf.Zones = []app.Zone{}
	}
	for i := range sf.Zones {
		sf.Zones[i].Polygon, sf.Zones[i].Color = nil, ""
	}
	if err := s.App.LocalizeStorefront(c, sf, reqLang(c)); err != nil {
		fail(c, err)
		return
	}
	// the owner's link to try ordering while the store gets ready
	sf.TryMode = s.App.TryOK(sf.Branch, c.Query("try"))
	// the address search engines should know the page by (docs/SEO_DESIGN.md §5.2)
	if sf.Canonical, err = s.App.StoreHome(c, sf.Brand.ID, requestOrigin(c)); err != nil {
		fail(c, err)
		return
	}
	// ?channel=qr|ipad: the table's menu and tablet are drawn with their own
	// template (docs/STORE_THEME_DESIGN.md §11)
	if ch := c.Query("channel"); ch != "" && ch != "delivery" {
		if sf.Theme, err = s.App.StoreThemeAt(c, sf.Branch, sf.Brand, ch); err != nil {
			fail(c, err)
			return
		}
	}
	// ?preview=: the owner's link to look at a look before it is published
	// (docs/STORE_THEME_DESIGN.md §7.2); only the page is drawn with it
	theme, preview, err := s.App.PreviewedTheme(c, c.Query("preview"), sf.Branch.ID, sf.Brand, c.Query("channel"))
	if err != nil {
		fail(c, err)
		return
	}
	if theme != nil {
		sf.Theme = theme
	}
	// the owner's words on the page, in the guest's language
	if err := s.App.LocalizeTheme(c, sf.Branch, sf.Theme, reqLang(c)); err != nil {
		fail(c, err)
		return
	}
	out, err := guestStore(sf)
	if err != nil {
		fail(c, err)
		return
	}
	out.Preview = preview
	c.JSON(200, out)
}

// staffOnlyBranch are the store's settings for its own staff: how orders are
// taken, numbered and cooked, how riders go and what the platform thinks of
// it. The public store page does not give them out (docs/STORE_THEME_DESIGN.md
// Q4, docs/STORE_THEME_API.md R8); the back office reads them from its own
// pages.
var staffOnlyBranch = []string{"merchant_id", "accept_timeout_minutes", "notify_sms", "addon_confirm_minutes",
	"cook_target_minutes", "kitchen_slow_minutes", "detour_percent", "detour_meters", "prep_minutes", "store_code",
	"day_reset_time", "day_reset_next", "day_reset_from", "home_review", "menu_langs_off", "suspended"}

// guestStorefront is a store page as guests get it: the store without its
// staff's settings.
type guestStorefront struct {
	*app.Storefront
	Branch map[string]json.RawMessage `json:"branch"`
	// Preview: "on" when the page is drawn with a preview link's look,
	// "expired" when the link no longer works (the published look is shown).
	Preview string `json:"preview,omitempty"`
}

func guestStore(sf *app.Storefront) (*guestStorefront, error) {
	raw, err := json.Marshal(sf.Branch)
	if err != nil {
		return nil, err
	}
	var b map[string]json.RawMessage
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	for _, k := range staffOnlyBranch {
		delete(b, k)
	}
	return &guestStorefront{Storefront: sf, Branch: b}, nil
}

func (s *Server) otpRequest(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	code, err := s.App.RequestOTP(c, in.Phone, c.ClientIP())
	if err != nil {
		fail(c, err)
		return
	}
	out := gin.H{"sent": true}
	if code != "" {
		out["dev_code"] = code // only when OTP_DEV_ECHO=true
	}
	c.JSON(200, out)
}

func (s *Server) otpVerify(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if !bind(c, &in) {
		return
	}
	token, phone, err := s.App.VerifyOTP(c, in.Phone, in.Code)
	if err != nil {
		fail(c, err)
		return
	}
	s.setCookie(c, customerCookie, token, int(app.CustomerSessionTTL.Seconds()))
	c.JSON(200, gin.H{"verified": true, "phone": phone})
}

func (s *Server) customerPhone(c *gin.Context) (string, error) {
	token, err := readCookie(c, customerCookie)
	if err != nil || token == "" {
		return "", app.Err(http.StatusForbidden, "PHONE_NOT_VERIFIED", "verify your phone number first")
	}
	return s.App.CustomerPhone(c, token)
}

// customer is the logged-in customer of this request, asked for once.
func (s *Server) customer(c *gin.Context) (*app.Customer, error) {
	if cu, ok := c.Get(customerKey); ok {
		return cu.(*app.Customer), nil
	}
	token, err := readCookie(c, customerCookie)
	if err != nil || token == "" {
		return nil, app.Err(http.StatusForbidden, "PHONE_NOT_VERIFIED", "verify your phone number first")
	}
	cu, err := s.App.CustomerBySession(c, token)
	if err == nil {
		c.Set(customerKey, cu)
	}
	return cu, err
}

func (s *Server) customerSession(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		c.JSON(200, gin.H{"verified": false})
		return
	}
	lang, _ := s.App.CustomerLang(c, cu.ID)
	c.JSON(200, gin.H{"verified": true, "phone": cu.Phone, "customer_id": cu.ID, "lang": lang})
}

// saveCustomerLang remembers the language a signed-in customer picked, so a
// new phone or browser opens in it too.
func (s *Server) saveCustomerLang(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in struct {
		Lang string `json:"lang"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveCustomerLang(c, cu.ID, in.Lang); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"lang": in.Lang})
}

func (s *Server) customerLogout(c *gin.Context) {
	// A sign-out that did not reach the database is not a sign-out: the
	// cookie stays and the page is told, so that nobody walks away from a
	// shared device believing they are out (CODE_REVIEW_FIX_PLAN M15).
	if token, err := readCookie(c, customerCookie); err == nil && token != "" {
		if err := s.App.CustomerLogout(c, token); err != nil {
			fail(c, err)
			return
		}
	}
	s.setCookie(c, customerCookie, "", -1)
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) createQuote(c *gin.Context) {
	var in app.QuoteInput
	if !bind(c, &in) {
		return
	}
	if !app.IsLang(in.Lang) {
		in.Lang = reqLang(c)
	}
	// The phone is optional here: a verified customer gets promotions checked
	// against their own usage; an anonymous one is checked again when ordering.
	phone, _ := s.customerPhone(c)
	site, ok := s.siteFor(c, c.Param("slug"))
	if !ok {
		return
	}
	in.OwnSite, in.BrandID = site.OwnSite(), 0 // the brand is the one the slug names (CreateQuote)
	q, err := s.App.CreateQuote(c, c.Param("slug"), in, phone)
	if err != nil {
		fail(c, hideZones(err))
		return
	}
	if q.ZoneDistanceM != nil || q.Input.Lat != nil || q.Input.AddressID != nil {
		// decided by the pin: the customer is not told which area it was
		q.ZoneID, q.ZoneName, q.ZoneColor, q.ZoneDistanceM = nil, "", "", nil
	}
	if err := s.App.QuoteFriendPay(c, q); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, q)
}

// hideZones drops what an error says about the store's delivery areas.
func hideZones(err error) error {
	var e *app.Error
	if errors.As(err, &e) && e.Code == "OUT_OF_ZONE" && e.Details != nil {
		return app.Err(e.Status, e.Code, e.Message)
	}
	return err
}

// placedOrder answers "did my order go through?" for a request whose answer
// never arrived.
func (s *Server) placedOrder(c *gin.Context) {
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.PlacedOrder(c, c.Param("slug"), phone, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) placeOrder(c *gin.Context) {
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in app.PlaceOrderInput
	if !bind(c, &in) {
		return
	}
	site, ok := s.siteFor(c, c.Param("slug"))
	if !ok {
		return
	}
	in.OwnSite = site.OwnSite()
	out, err := s.App.PlaceOrder(c, c.Param("slug"), phone, c.GetHeader("Idempotency-Key"), in)
	if err != nil {
		fail(c, hideZones(err))
		return
	}
	c.JSON(200, out)
}

// customerView removes store-internal data from an order.
func customerView(o *app.Order) *app.Order {
	o.Cash = nil
	// which delivery area an address fell in is the store's business
	o.ZoneName, o.ZoneColor, o.ZoneDistanceM = "", "", nil
	o.StaffNote, o.PlacedBy = "", ""
	o.DeletedAt, o.DeletedBy = nil, ""
	o.CreditWanted, o.CreditVerifyID = 0, 0
	o.PayAsk = nil // the store's side of a friend paying it; theirs is FriendPay
	o.ShiftDay, o.ShiftID, o.ShiftName, o.ShiftColor = "", 0, "", ""
	o.AdjReason, o.AdjBy, o.AdjApprovedBy, o.PayCheck, o.PayCheckNote = "", "", "", "", ""
	// who in the store added a batch, and its kitchen tags, stay in the store
	for i := range o.Batches {
		o.Batches[i].By, o.Batches[i].RoundTags = "", []string{}
	}
	for i := range o.Items {
		o.Items[i].BatchBy, o.Items[i].RoundTags = "", []string{}
		o.Items[i].StartedBy, o.Items[i].ReadyBy = "", ""
		// a service's tidying after and who sold what stay in the store
		if sv := o.Items[i].Svc; sv != nil {
			sv.TidyTo, sv.SoldBy, sv.BookedUnit = nil, "", nil
		}
	}
	// who voided or refunded, and the kitchen's side of it, too
	for i := range o.Voids {
		v := &o.Voids[i]
		v.By, v.ApprovedBy, v.AckBy, v.Wasted, v.WasStatus, v.NeedsAck, v.AckAt, v.StationID = "", "", "", false, "", false, nil, nil
	}
	for i := range o.Refunds {
		o.Refunds[i].By, o.Refunds[i].ApprovedBy = "", ""
	}
	// and who gave back what was paid over (review 5b80f72 B30-5)
	for i := range o.OverpaidRefunds {
		o.OverpaidRefunds[i].By = ""
	}
	o.VoidOpen, o.RefundOpen, o.OverpaidOpen = false, false, false
	// what an outside courier handed over too much is between the store and
	// the courier (docs/PRICING_CHECK.md PS12)
	o.CourierOver, o.CourierOverBack, o.CourierOverOwed, o.CourierOverOpen, o.CourierOverRefunds = 0, 0, 0, false, nil
	o.CourierOverCash, o.CourierOverBy = 0, ""
	// a delivery that failed: why, not the rider's own words, who said so,
	// whose fault the store takes it to be (docs/DELIVERY_FAIL_DESIGN.md §4.2)
	o.FailFault, o.FailRecord = "", nil
	if d := o.Delivery; d != nil {
		d.FailReason, d.FailedBy, d.RemindAt, d.PhotoLater, d.Calls, d.Texts, d.WaitFor = "", "", nil, false, 0, 0, 0
		// the rider is the customer's to reach once they are on the way;
		// before that the store is (docs/RIDER_VERIFY_DESIGN.md §9)
		if d.Status == "assigned" && o.Kind == app.KindGoods {
			d.RiderPhone = ""
		}
	}
	// a change of rider on the road: that it happens, who comes and when it
	// should be there (docs/RIDER_SWAP_DESIGN.md §4.6); not the breakdown
	o.Trouble = nil
	if o.Swap != nil {
		o.Swap.ForCustomer()
	}
	// an outside courier that brought it back: why, not which courier, its
	// fee or who of the staff said so (§4.5)
	if f := o.CourierFail; f != nil {
		f.Service, f.Rider, f.Reason, f.FailedBy, f.Fee, f.RemindAt = "", "", "", "", 0, nil
	}
	// nor the courier booked for it or on the way: the customer's page has
	// no courier (docs/COURIER_PICKUP_DESIGN.md §7)
	o.Courier = nil
	// the store's number of the day is a pickup number: a delivery's
	// customer has no use for it (docs/ORDER_SEQ_DESIGN.md §5.3)
	if o.ServiceType == "delivery" {
		o.DaySeq, o.SeqDay, o.SeqToday = nil, "", false
	}
	// the store's change of the details: the customer was told which fields
	o.Changed, o.NoteChange = nil, nil
	// the address before: not the rider who had the order then, nor when
	// they saw it (review 4985cb9 A-2: another rider's id, once it changed hands)
	if oa := o.OldAddress; oa != nil {
		oa.RiderID, oa.RiderSeenAt = 0, nil
	}
	// their own request to change it, without the store's areas and people
	if o.ChangeRequest != nil {
		o.ChangeRequest.ForCustomer()
	}
	// a parcel's shelf and the store's notes on it stay in the store
	if o.Parcel != nil {
		o.Parcel.ForCustomer()
	}
	// the order's running number in our database would tell anyone how many
	// orders the platform takes (docs/ORDER_NO_DESIGN.md §5.2, Q9): the
	// customer knows the order by its order number and its link
	o.ID = 0
	return o
}

// customerPage answers with an order as its customer's page shows it.
func (s *Server) customerPage(c *gin.Context, o *app.Order, err error) {
	if err == nil {
		err = s.App.CustomerOrderView(c, o)
	}
	if err == nil {
		err = s.App.LocalizeOrderStore(c, o, reqLang(c))
	}
	if err == nil {
		err = s.App.RiderChatBriefs(c, "customer", o)
	}
	if err == nil {
		err = s.App.FriendPayView(c, o, s.customerID(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, customerView(o))
}

func (s *Server) customerOrder(c *gin.Context) {
	o, err := s.App.OrderByToken(c, c.Param("token"))
	s.customerPage(c, o, err)
}

func (s *Server) customerCancel(c *gin.Context) {
	o, err := s.App.CustomerCancel(c, c.Param("token"))
	s.customerPage(c, o, err)
}

// customerRedeliver is the customer's "I am here, bring it again" on a
// delivery that failed (docs/DELIVERY_FAIL_DESIGN.md §4.2).
func (s *Server) customerRedeliver(c *gin.Context) {
	o, err := s.App.CustomerRedeliver(c, c.Param("token"))
	s.customerPage(c, o, err)
}

// customerChangeTo is the customer choosing another way for the change of
// the note they said they pay with, until the order is given to a rider
// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.3).
func (s *Server) customerChangeTo(c *gin.Context) {
	var in struct {
		ChangeTo string `json:"change_to"`
	}
	if !bind(c, &in) {
		return
	}
	o, err := s.App.CustomerSetChangeTo(c, c.Param("token"), in.ChangeTo)
	s.customerPage(c, o, err)
}

// customerChangeDispute is the customer saying the change stored for them
// from an order is not right ("不是我同意的", §4.9).
func (s *Server) customerChangeDispute(c *gin.Context) {
	o, err := s.App.DisputeChange(c, c.Param("token"))
	s.customerPage(c, o, err)
}

// customerOrders lists the logged-in customer's orders.
func (s *Server) customerOrders(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	site, ok := s.site(c)
	if !ok {
		return
	}
	var store, brand int64
	if site.OwnSite() {
		store, brand = site.Store.ID, site.Store.BrandID // the brand's own page shows its orders only
	}
	page, err := s.App.CustomerOrdersAt(c, cu.ID, store, brand, c.Query("tab"), c.Query("q"), max(before, 0))
	if err == nil {
		err = s.App.LocalizeOrderCards(c, page, reqLang(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, page)
}

func (s *Server) customerReorder(c *gin.Context) {
	r, err := s.App.Reorder(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, r)
}

func (s *Server) customerAftersale(c *gin.Context) {
	var in app.AftersaleInput
	if !bind(c, &in) {
		return
	}
	o, err := s.App.RequestAftersale(c, c.Param("token"), in)
	s.customerPage(c, o, err)
}

func (s *Server) handleAftersale(c *gin.Context) {
	id, ok := s.orderScope(c, pAftersale)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		Reply  string `json:"reply"`
	}
	if !bind(c, &in) {
		return
	}
	o, err := s.App.HandleAftersale(c, id, in.Status, in.Reply, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, o)
}

func (s *Server) storeReviews(c *gin.Context) {
	offset, _ := strconv.Atoi(c.Query("offset"))
	// a signed-in customer's own are marked, with the link that deletes them
	page, err := s.App.StoreReviewsFor(c, c.Param("slug"), c.Query("filter"), offset, s.customerID(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, page)
}

func (s *Server) reportStore(c *gin.Context) {
	var in app.ReportInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.ReportStore(c, c.Param("slug"), in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) orderReview(c *gin.Context) {
	r, err := s.App.OrderReview(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, r)
}

func (s *Server) submitReview(c *gin.Context) {
	var in app.ReviewInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SubmitReview(c, c.Param("token"), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, r)
}

// removeReview deletes the order's review for whoever holds its link; who
// is signed in is kept with it.
func (s *Server) removeReview(c *gin.Context) {
	r, err := s.App.RemoveReview(c, c.Param("token"), s.customerID(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, r)
}

func (s *Server) customerEvents(c *gin.Context) {
	o, err := s.App.OrderByToken(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	s.Hub.serve(c, &subscription{order: o.ID, page: s.pageOfCustomer(c)})
}

// ---- auth ----

// login signs in to a store's back office ("office", the default) or the
// staff workbench ("work"). The platform signs in at adminLogin. An account
// with two steps gets a ticket for loginCode instead of a session.
func (s *Server) login(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Entry    string `json:"entry"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Entry == "" {
		in.Entry = app.EntryOffice
	}
	if in.Entry != app.EntryOffice && in.Entry != app.EntryWork {
		fail(c, app.ErrValidation("entry must be office or work"))
		return
	}
	res, err := s.App.SignInTo(c, in.Username, in.Password, in.Entry)
	s.signedIn(c, res, err)
}

// adminLogin is the platform's own sign-in, kept in its own cookie. Its
// accounts always take the second step (docs/SECURITY_DESIGN.md SEC-6).
func (s *Server) adminLogin(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	res, err := s.App.SignInTo(c, in.Username, in.Password, app.EntryAdmin)
	s.signedIn(c, res, err)
}

// loginCode is the second step of any sign-in.
func (s *Server) loginCode(c *gin.Context) {
	var in struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if !bind(c, &in) {
		return
	}
	res, err := s.App.SignInCode(c, in.Ticket, in.Code)
	s.signedIn(c, res, err)
}

// signedIn answers a sign-in: the step to take next, or the session in a
// cookie (the browser) or in the body (the app). After a setup the backup
// codes come with the person.
func (s *Server) signedIn(c *gin.Context, res *app.SignIn, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	if res.Step != "" {
		c.JSON(200, res)
		return
	}
	if strings.HasPrefix(c.Request.URL.Path, "/api/v1/auth/token") {
		c.JSON(200, gin.H{"token": res.Token, "expires_at": res.Expires, "user": res.User, "backup_codes": res.BackupCodes})
		return
	}
	name, ttl := staffCookie, app.SessionTTL
	if res.Entry == app.EntryAdmin {
		name, ttl = adminCookie, app.AdminSessionTTL
	}
	s.setCookie(c, name, res.Token, int(ttl.Seconds()))
	if res.BackupCodes != nil {
		c.JSON(200, gin.H{"user": res.User, "backup_codes": res.BackupCodes})
		return
	}
	c.JSON(200, res.User)
}

func (s *Server) adminLogout(c *gin.Context) {
	if token, _ := readCookie(c, adminCookie); token != "" {
		if err := s.App.Logout(c, token); err != nil {
			fail(c, err)
			return
		}
	}
	s.setCookie(c, adminCookie, "", -1)
	c.JSON(200, gin.H{"ok": true})
}

// switchEntry moves the sign-in between the back office and the workbench.
func (s *Server) switchEntry(c *gin.Context) {
	var in struct {
		Entry    string `json:"entry"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	token, _ := sessionFor(c)
	u, err := s.App.SwitchEntry(c, token, in.Entry, in.Password)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, u)
}

// tokenLogin is the app's sign-in: the session token comes back in the body
// and no cookie is set. With two steps, the ticket goes to /auth/token/code.
func (s *Server) tokenLogin(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	res, err := s.App.TokenSignIn(c, in.Username, in.Password)
	s.signedIn(c, res, err)
}

func (s *Server) logout(c *gin.Context) {
	if token := sessionToken(c); token != "" {
		if err := s.App.Logout(c, token); err != nil {
			fail(c, err)
			return
		}
	}
	s.setCookie(c, staffCookie, "", -1)
	c.JSON(200, gin.H{"ok": true})
}

// ---- merchant order desk ----

// orderLookup finds the store's orders by their platform-wide number, whole
// or its last 6 digits (docs/ORDER_NO_DESIGN.md §4.6, §6.2).
func (s *Server) orderLookup(c *gin.Context) {
	bid, ok := branchScope(c, pOrderRead)
	if !ok {
		return
	}
	hits, err := s.App.LookupOrderNo(c, bid, c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"orders": hits})
}

func (s *Server) listOrders(c *gin.Context) {
	bid, ok := branchScope(c, pOrderView)
	if !ok {
		return
	}
	// 已删除 is for who may cancel (docs/ORDER_ACTIONS_DESIGN.md §5); the page
	// hid its button, and the list answered anyone who asked for it (review
	// 1184f67 B58-3)
	if c.Query("scope") == "deleted" && !allowed(c, bid, pCancel) {
		return
	}
	ids, ok := idsParam(c)
	if !ok {
		return
	}
	var orders []*app.Order
	var err error
	if c.Query("all") == "1" {
		// the 全部订单 page: every kind, those of the pages the person may open.
		// Who is kept to a warehouse or a point, or is a partner's, has the
		// shipments on their own page only, cut to what they may see.
		sc := parcelScope(c, bid)
		orders, err = s.App.ListAllOrders(c, bid, c.Query("scope"), app.AllKinds{
			Service: permError(c, bid, pSvc) == nil,
			Parcel:  permError(c, bid, pParcelRead) == nil && len(sc.WarehouseIDs) == 0 && len(sc.PointIDs) == 0 && !sc.Partner,
		}, ids...)
	} else {
		orders, err = s.App.ListOrders(c, bid, c.Query("scope"), ids...)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"orders": orders})
}

// idsParam reads ?ids=1,2: the orders a hint named, to read again just those
// (docs/PERFORMANCE_DESIGN.md P14); none: the whole list.
func idsParam(c *gin.Context) ([]int64, bool) { return numbersParam(c, "ids", changedMost) }

// numbersParam reads up to most numbers of a parameter, "1,2".
func numbersParam(c *gin.Context, name string, most int) ([]int64, bool) {
	q := c.Query(name)
	if q == "" {
		return nil, true
	}
	parts := strings.Split(q, ",")
	if len(parts) > most {
		fail(c, app.ErrValidation("too many "+name))
		return nil, false
	}
	ids := make([]int64, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n <= 0 {
			fail(c, app.ErrValidation(name+" must be numbers"))
			return nil, false
		}
		ids[i] = n
	}
	return ids, true
}

func (s *Server) branchEvents(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	// the hints with data are of what the person may see (review 2e50bcc M05)
	sub := &subscription{branch: bid, typing: true, scoped: true,
		chat: permError(c, bid, pChat) == nil, support: permError(c, bid, pSupport) == nil, hire: permError(c, bid, pHire) == nil, riderTalk: permError(c, bid, pRiderChat) == nil,
		house: permError(c, bid, pHouse) == nil}
	sub.brands, sub.user, sub.page = myBrands(c, bid), currentUser(c).ID, pageOfUser(c)
	// whoever may read an order of the store may be told its number, and the
	// kitchen, whose screen reads just the tickets that changed
	sub.orders = permError(c, bid, pOrderRead) == nil || permError(c, bid, pKitchen) == nil
	s.Hub.serve(c, sub)
}

func (s *Server) listRiders(c *gin.Context) {
	bid, ok := branchScope(c, pRiders)
	if !ok {
		return
	}
	// in the order they get the next delivery (docs/DISPATCH_DESIGN.md §7.2)
	riders, store, err := s.App.RiderQueue(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	ridersForKey(c, riders)
	if c.Query("bar") != "1" {
		c.JSON(200, gin.H{"riders": riders, "store": store})
		return
	}
	// the rider bar on the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md §11):
	// the store's orders on their hands, their trip, today's shift, and the
	// orders out with outside couriers
	bar, err := s.App.RiderBar(c, bid, riders)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"riders": riders, "store": store, "couriers": bar.Couriers, "rota_kept": bar.RotaKept,
		"delivers": bar.Delivers, "timezone": bar.Timezone, "handoff_check": bar.HandoffCheck, "courier_names": bar.CourierNames})
}

// ridersForKey takes the riders' phones and the names they sign in with off
// for a key: those of the staff are never a key's, whatever it may read of
// the customers (listStaff; docs/OPEN_API_DESIGN.md §6.2; review d70f746
// B28a…-5).
func ridersForKey(c *gin.Context, riders []app.QueuedRider) {
	if openCaller(c) == nil {
		return
	}
	for i := range riders {
		riders[i].Username, riders[i].Phone = "", ""
	}
}

// getOrder is the whole order, contact details and money included: for the
// desk's people, not for everyone with a role in the store. A station, the
// packing counter and a rider have their own, smaller, views
// (docs/CODE_REVIEW_FIX_PLAN.md H02).
func (s *Server) getOrder(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderRead)
	if !ok {
		return
	}
	o, err := s.App.DeskOrder(c, id)
	reply(c, o, err)
}

// decidePayAsk is the store saying the transfer of a customer's friend came
// or did not (docs/PAY_FOR_ME_DESIGN.md DF8).
func (s *Server) decidePayAsk(c *gin.Context) {
	id, ok := s.orderScope(c, pHandle)
	var in app.RunPayDecision
	if !ok || !bind(c, &in) {
		return
	}
	bid, err := s.App.OrderBranch(c, id)
	if err == nil {
		_, err = s.App.DecidePayAsk(c, bid, id, in, currentUser(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	o, err := s.App.DeskOrder(c, id)
	reply(c, o, err)
}

// orderFailRecord lists the failed deliveries of the order's customer in
// the last 30 days (docs/DELIVERY_FAIL_DESIGN.md §4.6).
func (s *Server) orderFailRecord(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderRead)
	if !ok {
		return
	}
	r, err := s.App.OrderFailRecord(c, id)
	reply(c, r, err)
}

type orderCommand struct {
	ExpectedVersion int    `json:"expected_version"`
	Reason          string `json:"reason"`
	// Code is why a delivery failed (app.FailCodes), with Reason the words
	// (docs/DELIVERY_FAIL_DESIGN.md §4.1)
	Code    string `json:"code"`
	RiderID int64  `json:"rider_id"`
	// JobID is the outside courier the desk had on screen (F14-5 of review
	// bea0966)
	JobID int64 `json:"job_id"`
	// Revision is the newest change of the platform the desk had on screen
	Revision int `json:"revision"`
	// closing a failed delivery (§4.4): whose fault, what is kept of what
	// was paid, and what the dialog showed as paid
	Fault      string `json:"fault"`
	Kept       int64  `json:"kept"`
	ExpectPaid *int64 `json:"expect_paid"`
	// and what came back with it (docs/FAIL_WASTE_STATS_DESIGN.md §3):
	// what of each line goes back into stock (the rest is wasted), photos
	Back     []app.FailBackLine `json:"back"`
	PhotoIDs []int64            `json:"photo_ids"`
	// CheckDigits: handing a delivery to its rider, the last 3 digits on
	// the bag's ticket (docs/HANDOFF_CHECK_DESIGN.md §6.1)
	CheckDigits string `json:"check_digits"`
	// Returned: an order taken back from a rider who left, its bag is at
	// the store again (docs/ORDER_ACTIONS_DESIGN.md §9)
	Returned bool `json:"returned"`
}

func (s *Server) orderCmd(c *gin.Context, roles []string, fn func(id int64, in orderCommand) (*app.Order, error)) {
	id, ok := s.orderScope(c, roles)
	if !ok {
		return
	}
	var in orderCommand
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := fn(id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// kitchenView leaves on an order what a station and the packing counter
// work with: the dishes, the notes, the table or the number, who carries
// it. Who the customer is, where they live and what was paid are taken off.
func kitchenView(o *app.Order) *app.Order {
	o.CustomerPhone, o.ContactPhone, o.ContactTitle = "", "", ""
	o.CustomerPhoneRaw, o.ContactPin = "", ""
	o.ContactWechat, o.ContactTelegram, o.ContactLine, o.ContactWhatsapp = "", "", "", ""
	o.AddressLine, o.AddressUnit, o.AddressNote, o.AddressPhoto = "", "", "", false
	o.PlaceName, o.PlaceID = "", ""
	o.DestLat, o.DestLng, o.ZoneDistanceM = nil, nil, nil
	o.Cash, o.Aftersale, o.MemberNo = nil, nil, nil
	o.Totals = app.Totals{}
	o.AmountReceived, o.PaymentNote, o.PayMethod, o.PayType, o.PayChannelID = nil, "", "", "", 0
	o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid, o.Due, o.FailKept = 0, 0, 0, 0, 0
	// what the customer pays with and where their change goes (review
	// d70f746 B01…-2)
	o.CashTender, o.ChangeTo, o.TenderChange, o.DoorRule, o.ChangeOpen = nil, "", nil, nil, nil
	o.CashDue, o.CashOff = nil, 0
	o.PackPaid, o.PackPrincipalPaid, o.PackDiscountPaid, o.Tips = 0, 0, 0, nil
	o.PayCheck, o.PayCheckNote, o.AdjReason, o.AdjBy, o.AdjApprovedBy, o.AdjAt = "", "", "", "", "", nil
	o.Discounts, o.Refunds, o.Refunded, o.RefundOpen = nil, nil, 0, false
	// what was paid over and given back is money too (review 5b80f72 B30-5)
	o.Overpaid, o.OverpaidBack, o.OverpaidOwed, o.OverpaidOpen, o.OverpaidRefunds = 0, 0, 0, false, nil
	o.CourierOver, o.CourierOverBack, o.CourierOverOwed, o.CourierOverOpen, o.CourierOverRefunds = 0, 0, 0, false, nil
	o.CourierOverCash, o.CourierOverBy = 0, ""
	// a delivery platform's order shows the platform's name on its ticket
	// (docs/KITCHEN_SCREEN_DESIGN.md KS9), none of its money
	if o.Platform != nil {
		o.Platform = &app.PlatformInfo{PlatformID: o.Platform.PlatformID, Name: o.Platform.Name, Names: o.Platform.Names, Color: o.Platform.Color}
	}
	o.OldAddress, o.ChangeRequest = nil, nil
	// the page of its customer's 商家拼单: what is left to transfer, their
	// screenshot, the coupon it earned
	o.RunPay, o.Run, o.Gift = nil, nil, nil
	// who pays it is the till's (docs/PAY_FOR_ME_DESIGN.md DF3): the kitchen
	// gets an order once it is accepted, and then nobody is waited for
	o.AwaitingPayer, o.PayAsk, o.FriendPay = false, nil, nil
	// of goods taken off the kitchen sees which, how many and why
	for i := range o.Voids {
		o.Voids[i].Amount, o.Voids[i].Before, o.Voids[i].After = 0, 0, 0
	}
	for i := range o.Batches {
		o.Batches[i].Before, o.Batches[i].After = nil, nil
	}
	if o.Delivery != nil {
		o.Delivery.Change = 0
	}
	// the balance waiting on the customer's word and what the courier was
	// paid are money too (review 21f1e0c B28a…B30-11)
	o.CreditWanted, o.CreditVerifyID = 0, 0
	if o.CourierFail != nil {
		o.CourierFail.Fee = 0
	}
	// the courier booked for it: who comes for the bag (the kitchen's pass,
	// docs/COURIER_PICKUP_DESIGN.md §6); none of the money, and not the link to
	// follow them by: it shows where the customer lives, which the kitchen is
	// not told either (review 1184f67 B28b-3)
	if o.Courier != nil {
		o.Courier.TrackURL = ""
		o.Courier.Cash, o.Courier.PaidIn, o.Courier.Fee, o.Courier.FeeCash, o.Courier.FeeBack, o.Courier.FeeMore = 0, false, 0, 0, 0, 0
	}
	// of a change of rider the kitchen sees that the order is made again:
	// not the customer's address, the riders' numbers or the digits of the
	// ticket (review 21f1e0c B37-8)
	if o.Swap != nil {
		o.Swap = &app.SwapLine{Mode: o.Swap.Mode, Status: o.Swap.Status}
	}
	// the table's id is for the 全部订单 page, and who took an order off the
	// store's lists for the store (docs/ORDER_ACTIONS_DESIGN.md §5)
	o.TableID, o.DeletedAt, o.DeletedBy = 0, nil, ""
	// of a change of the details, the kitchen sees the note's
	if ch := o.Changed; ch != nil {
		var keep []app.FieldChange
		for _, d := range ch.Diff {
			if d.Field == app.FieldNote {
				keep = append(keep, d)
			}
		}
		ch.Diff, ch.Money, ch.Amount = keep, nil, nil
	}
	return o
}

// forKitchen answers an action a station or the packing counter may take
// with the kitchen's view of the order, unless the person may read orders
// at the desk anyway.
func forKitchen(c *gin.Context, bid int64, o *app.Order) *app.Order {
	if o == nil || permError(c, bid, pOrderRead) == nil {
		return o
	}
	return kitchenView(o)
}

func (s *Server) acceptOrder(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.Accept(c, id, in.ExpectedVersion, staffActor(c))
	})
}

func (s *Server) rejectOrder(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.Reject(c, id, in.ExpectedVersion, in.Reason, staffActor(c))
	})
}

// cancelOrder cancels an order still at the store, or calls a whole table off.
func (s *Server) cancelOrder(c *gin.Context) {
	s.callOff(c, s.App.StaffCancel, s.App.CancelTable)
}

// callOff is orderCmd for what ends an order without a sale (cancel, delete):
// goods by whoever may cancel orders; a dine-in bill (table) by them as well,
// its dishes already made only by who may void those, or either once with a
// manager's approval. An approval to void them covers the cancel too.
func (s *Server) callOff(c *gin.Context, goods func(ctx context.Context, id int64, version int, reason string, actor app.Actor) (*app.Order, error),
	table func(ctx context.Context, id int64, version int, reason string, actor app.Actor, canMade bool) (*app.Order, error)) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	bid, dine, err := s.App.OrderDineIn(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	// a key never ends a table: the tables' own calls are for that
	if !dine || currentUser(c).Entry == app.EntryAPI {
		s.orderCmd(c, pCancel, func(id int64, in orderCommand) (*app.Order, error) {
			return goods(c, id, in.ExpectedVersion, in.Reason, staffActor(c))
		})
		return
	}
	canMade, err := s.callOffTable(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	var in orderCommand
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := table(c, id, in.ExpectedVersion, in.Reason, staffActor(c), canMade)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// callOffTable says whether the person may call a table off, and whether with
// dishes already made, using up the approval they brought when it is needed.
func (s *Server) callOffTable(c *gin.Context, bid int64) (canMade bool, err error) {
	err = permError(c, bid, pCancel)
	if err != nil && err != errForbidden {
		return false, err
	}
	canMade = permError(c, bid, pVoid) == nil
	tok := c.GetHeader("X-Approval")
	if tok == "" || err == nil && canMade {
		return canMade, err
	}
	made, aerr := s.App.ApprovalGood(c, tok, bid, currentUser(c).ID, pVoid)
	if aerr != nil {
		return false, aerr
	}
	perms := pVoid
	if err != nil {
		perms = need(app.PermOrderCancel, app.PermOrderVoid)
	}
	if aerr := s.useApproval(c, bid, perms); aerr != nil {
		return false, aerr
	}
	return canMade || made, nil
}

// deleteOrder takes an order off the store's lists, restoreOrder puts it back
// (docs/ORDER_ACTIONS_DESIGN.md §5).
func (s *Server) deleteOrder(c *gin.Context) {
	s.callOff(c, s.App.DeleteOrder, s.App.DeleteTable)
}

// backToCounter, unpack and backToKitchen take an order a step back
// (docs/ORDER_ACTIONS_DESIGN.md §9).
func (s *Server) backToCounter(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.BackToCounter(c, id, in.ExpectedVersion, in.Returned, staffActor(c))
	})
}

func (s *Server) unpackOrder(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.Unpack(c, id, in.ExpectedVersion, staffActor(c))
	})
}

func (s *Server) backToKitchen(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.BackToKitchen(c, id, in.ExpectedVersion, staffActor(c))
	})
}

// madeHere is 做好了 on the order page of a store with 厨房 off: the dishes
// made and the order packed, in as many bags as said (1 unless said).
func (s *Server) madeHere(c *gin.Context) {
	id, ok := s.orderScope(c, pHandle)
	var in struct {
		Bags int `json:"bags"`
	}
	if !ok || (c.Request.ContentLength != 0 && !bind(c, &in)) {
		return
	}
	if in.Bags == 0 {
		in.Bags = 1
	}
	o, err := s.App.MadeHere(c, id, in.Bags, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// setBags corrects how many bags an order was packed in, before it leaves
// (docs/ORDER_ACTIONS_DESIGN.md §8).
func (s *Server) setBags(c *gin.Context) {
	id, ok := s.orderScope(c, pHandle)
	var in struct {
		ExpectedVersion int `json:"expected_version"`
		Bags            int `json:"bags"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	o, err := s.App.SetBags(c, id, in.ExpectedVersion, in.Bags, staffActor(c))
	reply(c, o, err)
}

func (s *Server) restoreOrder(c *gin.Context) {
	s.orderCmd(c, pCancel, func(id int64, _ orderCommand) (*app.Order, error) {
		return s.App.RestoreOrder(c, id, staffActor(c))
	})
}

func (s *Server) assignRider(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.AssignRider(c, id, in.RiderID, staffActor(c))
	})
}

func (s *Server) handoffOrder(c *gin.Context) {
	s.orderCmd(c, pHandoff, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.StaffHandoffChecked(c, id, in.CheckDigits, staffActor(c))
	})
}

// ---- merchant configuration ----

func (s *Server) adminMenu(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	m, err := s.App.AdminMenu(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

// storeSetup and goodNames are the short answers for pages that do not show
// the items themselves (docs/MERCHANT_PERF_DESIGN.md SD11).
func (s *Server) storeSetup(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	m, err := s.App.StoreSetup(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) goodNames(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	cats, err := s.App.GoodNames(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"categories": cats})
}

// optionalID reads :id when the route has one (PUT) and returns 0 otherwise (POST).
func optionalID(c *gin.Context) (int64, bool) {
	if c.Param("id") == "" {
		return 0, true
	}
	return idParam(c, "id")
}

func (s *Server) saveCategory(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.CategoryInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveCategory(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) saveItem(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.ItemInput
	if !bind(c, &in) {
		return
	}
	in.By = currentUser(c).ID // 上下架记录
	id, err := s.App.SaveItem(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

// menuEditError is the stronger check of the two handlers below, which the
// sold-out permission lets in: putting goods on or off sale or deleting them
// is the menu editor's, from the back office. Asked as every other handler
// asks (permError), a workbench sign-in is told to sign in to the back
// office; the permission alone, whatever the sign-in, let a phone's sign-in
// delete goods (review 5b80f72 B30-6).
func menuEditError(c *gin.Context, bid int64, msg string) error {
	err := permError(c, bid, pMenuEdit)
	if ae := (*app.Error)(nil); errors.As(err, &ae) && ae.Code == "FORBIDDEN" {
		return app.Err(http.StatusForbidden, "FORBIDDEN", msg)
	}
	return err
}

// patchItem covers the quick sold-out toggle, which kitchen staff may also use.
func (s *Server) patchItem(c *gin.Context) {
	bid, ok := branchScope(c, pSoldOut)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.ItemPatch
	if !bind(c, &in) {
		return
	}
	if in.Published != nil || in.Archived != nil {
		if err := menuEditError(c, bid, "only people who may edit the menu can publish or remove items"); err != nil {
			fail(c, err)
			return
		}
	}
	if err := s.App.PatchItem(c, bid, id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// bulkItems puts many goods on or off sale at once (docs/BULK_OFFSALE_DESIGN.md
// §4.3). 售罄 and 恢复供应 need the sold-out permission, the rest the menu
// editor's; without it the whole request is refused, not skipped by the good.
func (s *Server) bulkItems(c *gin.Context) {
	bid, ok := branchScope(c, pSoldOut)
	if !ok {
		return
	}
	var in struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"`
	}
	if !bind(c, &in) {
		return
	}
	if !app.BulkSoldOut(in.Action) {
		if err := menuEditError(c, bid, "only people who may edit the menu can put goods on or off sale or delete them"); err != nil {
			fail(c, err)
			return
		}
	}
	res, err := s.App.BulkItems(c, bid, in.IDs, in.Action, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, res)
}

// deletedItems lists the store's own deleted goods (已删除), for bringing back.
// saleLog is 上下架记录 (docs/BULK_OFFSALE_DESIGN.md §12): the last 3 days,
// at most 5000; ?q= name or code, change=on|off|sold|deleted, latest=1 one
// line a good, page=.
func (s *Server) saleLog(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	out, err := s.App.ItemSaleLog(c, bid, app.SaleLogFilter{Q: c.Query("q"), Change: c.Query("change"), Latest: c.Query("latest") == "1", Page: page})
	reply(c, out, err)
}

// stationGoods is 按工作台上下架: the stations, who works them and who is in,
// and the goods of ?ids= (stations).
func (s *Server) stationGoods(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	out, err := s.App.StationGoods(c, bid, idList(c.Query("ids")))
	reply(c, out, err)
}

// stationSale puts the goods ticked on or off sale for the stations named.
func (s *Server) stationSale(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	var in struct {
		ItemIDs    []int64 `json:"item_ids"`
		StationIDs []int64 `json:"station_ids"`
		Action     string  `json:"action"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.StationSale(c, bid, in.ItemIDs, in.StationIDs, in.Action, staffActor(c))
	reply(c, out, err)
}

func (s *Server) deletedItems(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	items, err := s.App.DeletedItems(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": items})
}

func (s *Server) saveZone(c *gin.Context) {
	bid, ok := branchScope(c, pMap)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.ZoneInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveZone(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

// saveZones changes several zones as one (see app.ZoneBatch).
func (s *Server) saveZones(c *gin.Context) {
	bid, ok := branchScope(c, pMap)
	if !ok {
		return
	}
	var in app.ZoneBatch
	if !bind(c, &in) {
		return
	}
	ids, err := s.App.SaveZones(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ids": ids})
}

func (s *Server) deleteZone(c *gin.Context) {
	bid, ok := branchScope(c, pMap)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.DeleteZone(c, bid, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// reorderMenu stores the order of the categories and dishes dragged on the menu page.
func (s *Server) reorderMenu(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	var in struct {
		Categories []app.MenuOrderCategory `json:"categories"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.ReorderMenu(c, bid, in.Categories); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) reorderZones(c *gin.Context) {
	bid, ok := branchScope(c, pMap)
	if !ok {
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.ReorderZones(c, bid, in.IDs); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) saveLocation(c *gin.Context) {
	bid, ok := branchScope(c, pMap)
	if !ok {
		return
	}
	var in app.LocationInput
	if !bind(c, &in) {
		return
	}
	b, err := s.App.SaveLocation(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
}

func (s *Server) saveZoneMode(c *gin.Context) {
	bid, ok := branchScope(c, pMap)
	if !ok {
		return
	}
	var in app.ZoneModeInput
	if !bind(c, &in) {
		return
	}
	b, err := s.App.SaveZoneMode(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
}

// publicConfig is what every page may know before anyone signs in.
func (s *Server) publicConfig(c *gin.Context) {
	mapsKey, pushKey, appPush := s.App.PublicConfig(s.Cfg)
	// sandbox: the open API's sandbox site, whose pages say so (§10); helper:
	// the sides the platform turned the feature helper on for, so that a page
	// downloads none of it where it is off (docs/HELPER_DESIGN.md §5), and
	// helper_look: how its button looks to one who did not choose (pet, plain),
	// so that the first button (HelperStub) is the right one before the catalog
	helper := gin.H{}
	for _, side := range help.Sides {
		helper[side] = s.App.HelperSwitchesFor(side).On
	}
	c.JSON(200, gin.H{"maps_key": mapsKey, "push_key": pushKey, "app_push": appPush, "sandbox": s.App.OpenSandbox, "helper": helper,
		"helper_look": s.App.HelperSwitchesFor("customer").Look})
}

func (s *Server) locate(c *gin.Context) {
	var in struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Lat == nil || in.Lng == nil {
		fail(c, app.ErrValidation("lat and lng are required"))
		return
	}
	terms, err := s.App.DeliveryTermsAt(c, c.Param("slug"), *in.Lat, *in.Lng)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, terms)
}

// ---- the customer's address book ----

func (s *Server) listAddresses(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	list, err := s.App.ListAddresses(c, cu.ID, c.Query("store"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"addresses": list, "limit": app.MaxAddresses})
}

func (s *Server) saveAddress(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	var id int64
	if p := c.Param("id"); p != "" {
		if id, err = strconv.ParseInt(p, 10, 64); err != nil || id <= 0 {
			fail(c, app.Err(http.StatusNotFound, "ADDRESS_NOT_FOUND", "this address no longer exists"))
			return
		}
	}
	var in app.AddressInput
	if !bind(c, &in) {
		return
	}
	ad, err := s.App.SaveAddress(c, cu.ID, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, ad)
}

func (s *Server) deleteAddress(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		fail(c, app.Err(http.StatusNotFound, "ADDRESS_NOT_FOUND", "this address no longer exists"))
		return
	}
	if err := s.App.DeleteAddress(c, cu.ID, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) saveSettings(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in app.SettingsInput
	if !bind(c, &in) {
		return
	}
	b, err := s.App.SaveSettings(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	// saving the store's details confirms that step of the opening guide
	if err := s.App.GuideAck(c, bid, "profile"); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
}

func (s *Server) saveOrderNumbering(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in app.OrderNumbering
	if !bind(c, &in) {
		return
	}
	b, err := s.App.SaveOrderNumbering(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
}

// Work shifts (docs/SHIFT_DESIGN.md §4): anyone in the back office reads
// them (the top bar shows the running shift); only the owner changes them.
func (s *Server) getWorkShifts(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	out, err := s.App.WorkShifts(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) saveWorkShifts(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.WorkShiftInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveWorkShifts(c, bid, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) listStaff(c *gin.Context) {
	bid, ok := branchScope(c, pStaffView)
	if !ok {
		return
	}
	staff, err := s.App.ListStaff(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// a key reads who works in the store, never their phones nor the names
	// they sign in with, here as at /open/v1 (docs/OPEN_API_DESIGN.md §6.2;
	// 评估 96a6f25 第 2 批): 顾客联系方式 is the customers', not the staff's
	if openCaller(c) != nil {
		for i := range staff {
			staff[i].Username, staff[i].Phone = "", ""
		}
	}
	c.JSON(200, gin.H{"staff": staff})
}

func (s *Server) createStaff(c *gin.Context) {
	bid, ok := branchScope(c, pStaffManage)
	if !ok {
		return
	}
	var in app.NewUser
	if !bind(c, &in) {
		return
	}
	id, err := s.App.CreateStaffBy(c, bid, in, currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

// staffScope resolves the branch and the staff member's id.
func staffScope(c *gin.Context, need []string) (bid, id int64, ok bool) {
	if bid, ok = branchScope(c, need); !ok {
		return
	}
	id, ok = idParam(c, "id")
	return
}

func (s *Server) patchStaff(c *gin.Context) {
	bid, id, ok := staffScope(c, pStaffManage)
	if !ok {
		return
	}
	var in app.StaffPatch
	if !bind(c, &in) {
		return
	}
	if err := s.App.UpdateStaff(c, bid, id, in, currentUser(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) deleteStaff(c *gin.Context) {
	bid, id, ok := staffScope(c, pStaffManage)
	if !ok {
		return
	}
	// money still between them and the store: only when the remover says
	// so, written down as their leaving (docs/STAFF_REQUEST_DESIGN.md §7.7)
	if err := s.App.DeleteStaffWith(c, bid, id, currentUser(c), c.Query("unsettled") == "1", time.Now()); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) resetStaffPassword(c *gin.Context) {
	bid, id, ok := staffScope(c, pStaffManage)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
		// Current: the password now, for one's own
		Current string `json:"current"`
	}
	if !bind(c, &in) {
		return
	}
	u := currentUser(c)
	var err error
	if id == u.ID {
		token, _ := sessionFor(c)
		err = s.App.ChangeOwnPassword(c, bid, in.Password, app.OwnPassword{Current: in.Current, Session: token}, u)
	} else {
		err = s.App.ResetStaffPassword(c, bid, id, in.Password, u)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) listCash(c *gin.Context) {
	bid, ok := branchScope(c, pCash)
	if !ok {
		return
	}
	cash, err := s.App.ListCash(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// orders paid in advance that owe their customer money back stay on the
	// cash page until it went back (docs/PRICING_CHECK.md P6)
	over, err := s.App.OverpaidOrders(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// the change given to riders, order by order: out, short, and the last
	// ones back (LQ9, PS8)
	floats, err := s.App.ListFloats(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"collections": cash, "overpaid": over, "floats": floats})
}

// settleShort closes an order the rider collected too little for: the store
// got the rest, or lets it go.
func (s *Server) settleShort(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	bid, err := s.App.CashBranch(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if !allowed(c, bid, pCash) {
		return
	}
	var in struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SettleShort(c, id, in.Action, in.Note, staffActor(c))
	reply(c, out, err)
}

func (s *Server) reconcile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	bid, err := s.App.CashBranch(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if !allowed(c, bid, pCash) {
		return
	}
	var in struct {
		AmountReturned int64  `json:"amount_returned"`
		Note           string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.Reconcile(c, id, in.AmountReturned, in.Note, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

// cashScope reads the collection named by the path and checks the caller
// may count the store's cash.
func (s *Server) cashScope(c *gin.Context) (int64, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return 0, false
	}
	bid, err := s.App.CashBranch(c, id)
	if err != nil {
		fail(c, err)
		return 0, false
	}
	return id, allowed(c, bid, pCash)
}

// changeFix corrects what the rider wrote down as handed over at the door
// and how the change was given, before the cash is counted
// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.10, W61); changeFixPreview says what
// that would come to and does nothing.
func (s *Server) changeFix(c *gin.Context) {
	id, ok := s.cashScope(c)
	var in app.ChangeFixInput
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.FixChange(c, id, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) changeFixPreview(c *gin.Context) {
	id, ok := s.cashScope(c)
	var in app.ChangeFixInput
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.PreviewChangeFix(c, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) changeFixes(c *gin.Context) {
	id, ok := s.cashScope(c)
	if !ok {
		return
	}
	out, err := s.App.ChangeFixes(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": out})
}

// changeDisputeDone: the store looked into what the customer said about
// their change, and says what it found (§4.9).
func (s *Server) changeDisputeDone(c *gin.Context) {
	id, ok := s.cashScope(c)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.CloseChangeDispute(c, id, in.Note, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

// staffChangeTo is the desk writing down what the customer pays the rider
// with and how they want the change, until the rider leaves (§4.4).
// staffChange is what the desk's "改给法" shows of an order (GET).
func (s *Server) staffChange(c *gin.Context) {
	id, ok := s.orderScope(c, pChangeTo)
	if !ok {
		return
	}
	v, err := s.App.StaffChange(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) staffChangeTo(c *gin.Context) {
	id, ok := s.orderScope(c, pChangeTo)
	var in app.StaffChangeInput
	if !ok || !bind(c, &in) {
		return
	}
	o, err := s.App.StaffSetChange(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// ---- kitchen ----

func (s *Server) kitchenBoard(c *gin.Context) {
	bid, ok := branchScope(c, pKitchen)
	if !ok {
		return
	}
	// ?ids=: just the orders a hint named, those of them still on the board
	// (docs/MERCHANT_PERF_DESIGN.md SD14)
	ids, ok := idsParam(c)
	if !ok {
		return
	}
	orders, err := s.App.KitchenBoard(c, bid, ids...)
	if err != nil {
		fail(c, err)
		return
	}
	// The kitchen needs dishes and notes, not the customer's contact details.
	for _, o := range orders {
		kitchenView(o)
	}
	// The timers turn yellow and red by the store's cooking target.
	target := 15
	if b, err := s.App.BranchByID(c, bid); err == nil {
		target = b.CookTargetMinutes
	}
	// the packing counter says whether a delivery's rider is at the store
	// (docs/KITCHEN_SCREEN_DESIGN.md KS25, Q14): the dispatch desk's word
	in := []int64{}
	ask := slices.ContainsFunc(orders, func(o *app.Order) bool { return o.Delivery != nil && o.Delivery.RiderID != 0 })
	// one of those named has left the board: with its rider, it may be, who
	// is then not at the store for the others
	left := len(ids) > len(orders)
	// or the screen has a rider's order on it which was not named: one comes
	// and goes without a word about the order (review 1184f67 B28b-2)
	more := c.Query("riders") == "1"
	if ask || left || more {
		if q, _, err := s.App.RiderQueue(c, bid); err == nil {
			for _, r := range q {
				if r.State == "in" {
					in = append(in, r.ID)
				}
			}
		}
	}
	out := gin.H{"orders": orders, "target_minutes": target}
	if ids == nil || ask || left || more {
		out["riders_in"] = in // else the screen keeps what it has
	}
	c.JSON(200, out)
}

func (s *Server) itemAction(c *gin.Context) {
	itemID, ok := idParam(c, "id")
	if !ok {
		return
	}
	orderID, bid, err := s.App.ItemOrder(c, itemID)
	if err != nil {
		fail(c, err)
		return
	}
	if !allowed(c, bid, pKitchen) {
		return
	}
	var o *app.Order
	if c.Param("action") == "station" {
		var in struct {
			StationID *int64 `json:"station_id"`
			Reason    string `json:"reason"`
		}
		if !bind(c, &in) {
			return
		}
		o, err = s.App.MoveItemStation(c, orderID, itemID, in.StationID, in.Reason, staffActor(c))
	} else {
		o, err = s.App.SetItemStatus(c, orderID, itemID, c.Param("action"), staffActor(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, bid, o))
}

// readyLines marks the lines a ticket showed ready at once, under the
// manifest version the screen read them with (KS11).
func (s *Server) readyLines(c *gin.Context) {
	id, ok := s.orderScope(c, pKitchen)
	if !ok {
		return
	}
	var in struct {
		Items           []int64 `json:"items"`
		ManifestVersion int     `json:"manifest_version"`
	}
	if !bind(c, &in) {
		return
	}
	o, err := s.App.ReadyLines(c, id, in.Items, in.ManifestVersion, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

func (s *Server) packOrder(c *gin.Context) {
	id, ok := s.orderScope(c, pKitchen)
	if !ok {
		return
	}
	var in struct {
		Bags            int `json:"bags"`
		ManifestVersion int `json:"manifest_version"`
	}
	if !bind(c, &in) {
		return
	}
	o, err := s.App.Pack(c, id, in.Bags, in.ManifestVersion, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// ---- rider ----

// riderView gives the rider what the delivery needs and hides the customer's
// contact details once the task is over. Before it begins, while the order
// waits for the digits of its ticket, App.ForRider took them off
// (docs/RIDER_VERIFY_DESIGN.md §3.1).
func riderView(o *app.Order) *app.Order {
	o.Cash = nil
	o.Courier = nil
	// the digits a bag is taken over by are read off its ticket, never told
	// to a rider's phone (review 21f1e0c B37-6)
	if o.Swap != nil {
		o.Swap.Tail = ""
	}
	// what the customer asked for counts once the store said yes; the
	// kitchen's 备注已改 is the kitchen's
	o.ChangeRequest, o.NoteChange = nil, nil
	// the change of the customer's note: what the door needs, not what
	// the customer holds
	o.TenderChange.ForRider()
	if o.Delivery != nil && (o.Delivery.Status == "delivered" || o.Delivery.Status == "failed") {
		o.CustomerPhone, o.AddressUnit, o.AddressNote = "", "", ""
		o.CustomerPhoneRaw, o.ContactPin = "", ""
		o.ContactPhone, o.ContactWechat, o.ContactTelegram, o.AddressPhoto = "", "", "", false
		o.ContactLine, o.ContactWhatsapp = "", ""
		// what a change was before and after, too
		if o.Changed != nil {
			o.Changed.Diff, o.Changed.Money, o.Changed.Amount = nil, nil, nil
		}
		o.OldAddress = nil
	}
	return o
}

func (s *Server) riderTasks(c *gin.Context) {
	orders, err := s.App.RiderTasks(c, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	if err := s.App.RiderChatBriefs(c, "rider", orders...); err != nil {
		fail(c, err)
		return
	}
	// an order at the counter: the rider checks its ticket before it leaves (docs/HANDOFF_CHECK_DESIGN.md §5.1)
	if err := s.App.ForRider(c, orders...); err != nil {
		fail(c, err)
		return
	}
	for _, o := range orders {
		riderView(o)
	}
	// the store's cash the rider holds, store by store (我的零钱 · 手里现金, LQ10)
	cash, err := s.App.RiderMyCash(c, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	// their own breakdown not dealt with, and the bags they are sent to take
	// over (docs/RIDER_SWAP_DESIGN.md §4.1, §4.4)
	trouble, err := s.App.RiderOwnTrouble(c, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	takeovers, err := s.App.RiderTakeovers(c, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"tasks": orders, "cash": cash, "trouble": trouble, "takeovers": takeovers})
}

func (s *Server) riderEvents(c *gin.Context) {
	s.Hub.serve(c, &subscription{rider: currentUser(c).ID, typing: true, page: pageOfUser(c)})
}

func (s *Server) riderAction(c *gin.Context) {
	taskID, ok := idParam(c, "id")
	if !ok {
		return
	}
	if c.Param("action") == "proof" {
		s.riderProof(c, taskID)
		return
	}
	var in struct {
		CollectedAmount int64  `json:"collected_amount"`
		Reason          string `json:"reason"`
		// Pay is how the customer paid at the door, nil for cash.
		Pay *app.PayInput `json:"pay"`
		// ExpectDue is what the rider's page showed to collect at the door
		// (docs/CASH_CHANGE_DESIGN.md §4.4, LQ3)
		ExpectDue *int64 `json:"expect_due"`
		// Given is what the customer handed over in cash, and ChangeTo the
		// way the change was given when it was changed at the door
		// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.5): what is taken is worked
		// out from it, and the change stored when the customer chose so
		Given    *int64 `json:"given"`
		ChangeTo string `json:"change_to"`
		// Agreed: the customer said yes at the door to a way that stores
		// more than they chose when they ordered (§4.5, Q6)
		Agreed bool `json:"agreed"`
		// CheckDigits: the last 3 digits of the ticket, typed and checked on
		// a phone without signal (docs/HANDOFF_CHECK_DESIGN.md Q9); Digits:
		// typed on the delivery's page (§5.3)
		CheckDigits string `json:"check_digits"`
		Digits      string `json:"digits"`
		// Code: why it failed; PhotoLater: the door photo waits on the
		// phone for a signal; Kind: a call or a text while waiting at the
		// door; At: when the phone took the step, sent with a step taken
		// without signal (docs/DELIVERY_FAIL_DESIGN.md §4.1)
		Code       string     `json:"code"`
		PhotoLater bool       `json:"photo_later"`
		Kind       string     `json:"kind"`
		At         *time.Time `json:"at"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	riderID := currentUser(c).ID
	var o *app.Order
	var err error
	switch c.Param("action") {
	case "check":
		res, err := s.App.RiderCheckTask(c, taskID, riderID, in.Digits)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, res)
		return
	case "pickup":
		o, err = s.App.RiderPickupChecked(c, taskID, riderID, in.CheckDigits)
	case "arrive":
		o, err = s.App.RiderArrive(c, taskID, riderID)
	case "leave":
		// a 商家拼单's paid bag nobody came for, left at its shelf (SJ30)
		o, err = s.App.RunLeave(c, taskID, riderID)
	case "deliver":
		// a rider app that does not say what it collects is out of date (Q7)
		if in.ExpectDue == nil {
			err = app.ErrD(http.StatusUnprocessableEntity, "UPDATE_APP",
				"update the rider app: it does not say the amount it collects", map[string]any{"field": "expect_due"})
			break
		}
		if in.Given != nil && (in.Pay == nil || in.Pay.Type == "cash") {
			o, err = s.App.RiderDeliverGiven(c, taskID, riderID, app.DoorCash{Given: *in.Given, ChangeTo: in.ChangeTo, Agreed: in.Agreed},
				*in.ExpectDue)
			break
		}
		o, err = s.App.RiderDeliverChecked(c, taskID, riderID, in.CollectedAmount, in.Pay, *in.ExpectDue)
	case "fail":
		o, err = s.App.RiderFail(c, taskID, riderID, app.FailInput{Code: in.Code, Reason: in.Reason, PhotoLater: in.PhotoLater})
	case "wait":
		o, err = s.App.RiderWait(c, taskID, riderID, in.At)
	case "contact":
		o, err = s.App.RiderContact(c, taskID, riderID, in.Kind)
	case "changes-seen":
		// the rider opened the task after the store changed its details
		o, err = s.App.RiderChangesSeen(c, taskID, riderID)
	default:
		err = app.ErrNotFound
	}
	if err == nil {
		err = s.App.ForRider(c, o)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, riderView(o))
}

// riderCheck checks 3 digits typed on the rider's list against every order
// of theirs waiting at the counter (docs/HANDOFF_CHECK_DESIGN.md §5.2).
func (s *Server) riderCheck(c *gin.Context) {
	var in struct {
		Digits string `json:"digits"`
	}
	if !bind(c, &in) {
		return
	}
	res, err := s.App.RiderCheck(c, currentUser(c).ID, in.Digits)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, res)
}

// ticketPrinted records that a ticket of the order was printed
// (docs/HANDOFF_CHECK_DESIGN.md Q12).
func (s *Server) ticketPrinted(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderRead)
	if !ok {
		return
	}
	if err := s.App.TicketPrinted(c, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// staffCheckOrder checks one row of the desk's sheet: the 3 digits typed
// from one bag before "出发" is sent (docs/HANDOFF_CHECK_DESIGN.md §6.1).
// Whoever hands bags over may, at the counter or the kitchen's screen.
func (s *Server) staffCheckOrder(c *gin.Context) {
	id, ok := s.orderScope(c, pHandoff)
	if !ok {
		return
	}
	var in struct {
		CheckDigits string `json:"check_digits"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.StaffCheckOrder(c, id, in.CheckDigits, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// ---- failed deliveries ----

func (s *Server) redeliverOrder(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.Redeliver(c, id, in.RiderID, staffActor(c))
	})
}

func (s *Server) closeFailedOrder(c *gin.Context) {
	s.orderCmd(c, pHandle, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.CloseFailed(c, id, app.CloseFailInput{Code: in.Code, Reason: in.Reason, Fault: in.Fault, Kept: in.Kept,
			ExpectPaid: in.ExpectPaid, Back: in.Back, PhotoIDs: in.PhotoIDs}, staffActor(c))
	})
}

// failCloseQuote is what the close dialog of a failed delivery shows: what
// was paid, the delivery fee, what of the stock goes out as waste.
func (s *Server) failCloseQuote(c *gin.Context) {
	id, ok := s.orderScope(c, pHandle)
	if !ok {
		return
	}
	// what the staff picked so far (?fault=customer&kept=20000&back=12:1,13:2,
	// a line's id and how many of it go back): the answer carries the plan of
	// that close, so the dialog shows the server's numbers and works out none
	pick := app.CloseFailInput{Fault: c.Query("fault")}
	if v := c.Query("kept"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			fail(c, app.ErrValidation("kept is an amount in the smallest unit"))
			return
		}
		pick.Kept = n
	}
	if v := c.Query("back"); v != "" {
		for _, part := range strings.Split(v, ",") {
			line, n, found := strings.Cut(part, ":")
			lid, err1 := strconv.ParseInt(line, 10, 64)
			k, err2 := strconv.Atoi(n)
			if !found || err1 != nil || err2 != nil {
				fail(c, app.ErrValidation("back is line:portions, line:portions"))
				return
			}
			pick.Back = append(pick.Back, app.FailBackLine{ItemID: lid, PutBack: k})
		}
	}
	q, err := s.App.FailCloseQuoteFor(c, currentUser(c), id, pick)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, q)
}

// ---- kitchen stations ----

func (s *Server) listStations(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	st, err := s.App.ListStations(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"stations": st})
}

func (s *Server) saveStation(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.StationInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveStation(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) assignStation(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in struct {
		ItemIDs   []int64 `json:"item_ids"`
		StationID *int64  `json:"station_id"`
	}
	if !bind(c, &in) {
		return
	}
	n, err := s.App.AssignStation(c, bid, in.ItemIDs, in.StationID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"updated": n})
}

// ---- promotions ----

func (s *Server) listPromotions(c *gin.Context) {
	bid, ok := branchScope(c, pPromo)
	if !ok {
		return
	}
	ps, err := s.App.ListPromotions(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// someone who works on some brands sees those brands' promotions
	mine := ps[:0]
	for _, p := range ps {
		if s.seesBrands(c, bid, p.BrandIDs) {
			mine = append(mine, p)
		}
	}
	// whether the head office lets the store run its own (docs/CHAIN_DESIGN.md §10.1)
	local, err := s.App.StoreLocalPromos(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"promotions": mine, "local_promos": local})
}

func (s *Server) savePromotion(c *gin.Context) {
	bid, ok := branchScope(c, pPromo)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.PromotionInput
	if !bind(c, &in) {
		return
	}
	// the brands it was for and the brands it will be for
	if !s.promotionMine(c, bid, id) || !s.mayUseBrands(c, bid, in.BrandIDs) {
		return
	}
	id, err := s.App.SavePromotion(c, bid, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

// promotionMine checks that the person works on every brand of an existing
// promotion (id 0: a new one, nothing to check).
func (s *Server) promotionMine(c *gin.Context, bid, id int64) bool {
	if id == 0 || currentUser(c).AllBrands(bid) {
		return true
	}
	brands, err := s.App.PromotionBrands(c, bid, id)
	if err != nil {
		fail(c, err)
		return false
	}
	return s.mayUseBrands(c, bid, brands)
}

func (s *Server) setPromotionStatus(c *gin.Context) {
	bid, ok := branchScope(c, pPromo)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !bind(c, &in) {
		return
	}
	if !s.promotionMine(c, bid, id) {
		return
	}
	if err := s.App.SetPromotionStatus(c, bid, id, in.Status, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) trialPromotions(c *gin.Context) {
	bid, ok := branchScope(c, pPromo)
	if !ok {
		return
	}
	var in app.TrialInput
	if !bind(c, &in) {
		return
	}
	res, err := s.App.TrialPromotions(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, res)
}

// ---- menu import (Excel) ----

func (s *Server) menuImportTemplate(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	sendMenuTemplate(c, s.App, bid)
}

// sendMenuTemplate sends the store's template; ?with=menu fills in every
// current dish so the file can be edited and imported back.
func sendMenuTemplate(c *gin.Context, a *app.App, bid int64) {
	withMenu := c.Query("with") == "menu"
	b, err := a.MenuTemplate(c, bid, withMenu)
	if err != nil {
		fail(c, err)
		return
	}
	name := "menu-template.xlsx"
	if withMenu {
		name = "menu-" + time.Now().Format("20060102") + ".xlsx"
	}
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
}

// readImportFile reads the .xlsx request body, capped before it is read.
func readImportFile(c *gin.Context) ([]byte, bool) {
	const limit = 2 << 20
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, limit+1))
	if err != nil || len(body) > limit {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is larger than 2 MB"))
		return nil, false
	}
	return body, true
}

// uploadMenuImport takes the .xlsx as the raw request body; the file name
// comes in the query string. The body is capped before it is read.
func (s *Server) uploadMenuImport(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	body, ok := readImportFile(c)
	if !ok {
		return
	}
	id, err := s.App.CreateMenuImport(c, bid, c.Query("filename"), body, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) listMenuImports(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	list, err := s.App.ListMenuImports(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"imports": list})
}

func (s *Server) getMenuImport(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	m, err := s.App.GetMenuImport(c, bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) applyMenuImport(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	m, err := s.App.ApplyMenuImport(c, bid, id, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

// ---- rider duty, position and devices ----

func (s *Server) riderDuty(c *gin.Context) {
	st, err := s.App.RiderStatus(c, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, st)
}

func (s *Server) setRiderDuty(c *gin.Context) {
	var in struct {
		OnDuty *bool `json:"on_duty"`
	}
	if !bind(c, &in) {
		return
	}
	if in.OnDuty == nil {
		fail(c, app.ErrValidation("on_duty is required"))
		return
	}
	st, err := s.App.SetDuty(c, currentUser(c).ID, *in.OnDuty, sessionToken(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, st)
}

func (s *Server) riderLocations(c *gin.Context) {
	var in struct {
		Points []app.LocationPoint `json:"points"`
	}
	if !bind(c, &in) {
		return
	}
	n, err := s.App.ReportLocations(c, currentUser(c).ID, in.Points)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"accepted": n})
}

func (s *Server) registerDevice(c *gin.Context) {
	var in struct {
		Platform   string `json:"platform"`
		Token      string `json:"token"`
		AppVersion string `json:"app_version"`
	}
	if !bind(c, &in) {
		return
	}
	d, err := s.App.RegisterDevice(c, currentUser(c).ID, in.Platform, in.Token, in.AppVersion, sessionToken(c))
	if err == nil {
		err = s.App.SetDeviceLang(c, true, d.ID, reqLang(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, d)
}

func (s *Server) removeDevice(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.RemoveDevice(c, currentUser(c).ID, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) riderSeen(c *gin.Context) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.MarkSeen(c, currentUser(c).ID, in.IDs); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) customerTracking(c *gin.Context) {
	t, err := s.App.OrderTracking(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, t)
}

// riderProof takes the photo as the raw request body, capped before it is read.
func (s *Server) riderProof(c *gin.Context, taskID int64) {
	body, ok := incoming(c, uploadActor(c, "rider"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	o, err := s.App.SaveProof(c, taskID, currentUser(c).ID, body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, riderView(o))
}

func sendPhoto(c *gin.Context, image app.File, err error) {
	sendFile(c, image, err, "private, no-store", "private, no-store")
}

// askSmall says a page asks for the small copy of a photo (?small=1).
func askSmall(c *gin.Context) bool { return c.Query("small") == "1" }

// sendStaffPhoto answers a photo that staff took (docs/MERCHANT_PERF_DESIGN.md
// SD17): the browser that showed it keeps its small copy a day, the photo
// itself five minutes, one that is its owner's alone not at all.
func sendStaffPhoto(c *gin.Context, f app.File, err error) {
	cache := "private, max-age=300"
	if f.Fresh {
		cache = "private, no-store"
	} else if f.Small {
		cache = "private, max-age=86400"
	}
	sendFile(c, f, err, cache, "private, no-store")
}

func (s *Server) riderProofPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	image, err := s.App.RiderProof(c, id, currentUser(c).ID)
	sendPhoto(c, image, err)
}

// ---- photo of the customer's door ----

func (s *Server) addressID(c *gin.Context) (cu *app.Customer, id int64, ok bool) {
	cu, err := s.customer(c)
	if err == nil {
		id, err = strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			err = app.Err(http.StatusNotFound, "ADDRESS_NOT_FOUND", "this address no longer exists")
		}
	}
	if err != nil {
		fail(c, err)
		return nil, 0, false
	}
	return cu, id, true
}

// saveAddressPhoto takes the photo as the raw request body, capped before it is read.
func (s *Server) saveAddressPhoto(c *gin.Context) {
	cu, id, ok := s.addressID(c)
	if !ok {
		return
	}
	body, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	ad, err := s.App.SaveAddressPhoto(c, cu.ID, id, body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, ad)
}

func (s *Server) deleteAddressPhoto(c *gin.Context) {
	cu, id, ok := s.addressID(c)
	if !ok {
		return
	}
	if err := s.App.DeleteAddressPhoto(c, cu.ID, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) addressPhoto(c *gin.Context) {
	cu, id, ok := s.addressID(c)
	if !ok {
		return
	}
	image, err := s.App.AddressPhoto(c, cu.ID, id)
	sendPhoto(c, image, err)
}

func (s *Server) orderAddressPhoto(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderView)
	if !ok {
		return
	}
	image, err := s.App.OrderAddressPhoto(c, id)
	sendPhoto(c, image, err)
}

func (s *Server) riderAddressPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	image, err := s.App.RiderAddressPhoto(c, id, currentUser(c).ID)
	sendPhoto(c, image, err)
}

func (s *Server) orderProofPhoto(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderView)
	if !ok {
		return
	}
	image, err := s.App.OrderProof(c, id)
	sendPhoto(c, image, err)
}

// a store's own price for a head office good (docs/CHAIN_DESIGN.md §7.3, LS1)
func (s *Server) setLocalPrice(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.LocalPriceInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetLocalPrice(c, bid, id, in, staffActor(c))
	reply(c, out, err)
}
