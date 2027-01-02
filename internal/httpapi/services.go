package httpapi

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Services and service orders (docs/ORDER_KIND_DESIGN.md §12.3,
// docs/BOOKING_DESIGN.md §15.3): what guests book, the store's set-up, the
// day's service orders and the calendar, and a person's own day.

var (
	pSvc      = need(app.PermServiceOrders)
	pSchedule = need(app.PermSchedule)
	// the set-up pages read who serves and the rooms: anyone in the store
	pSvcRead = pAny
)

func (s *Server) serviceRoutes(api, auth *gin.RouterGroup) {
	// guests
	api.GET("/stores/:slug/booking", s.storeBooking)
	api.GET("/stores/:slug/booking/soon", s.bookingSoon)
	api.POST("/stores/:slug/booking/slots", s.limit(s.publicWrites), s.bookingSlots)
	api.POST("/stores/:slug/booking/estimate", s.limit(s.publicWrites), s.bookingEstimate)
	api.POST("/stores/:slug/service-orders", s.limit(s.publicWrites), s.book)
	api.POST("/customer/orders/:token/booking/move", s.limit(s.publicWrites), s.customerMoveBooking)
	api.POST("/customer/orders/:token/booking/cancel", s.limit(s.publicWrites), s.customerCancelBooking)

	// the store's set-up
	b := "/merchant/branches/:bid"
	auth.GET(b+"/booking-setup", s.withBranch(pSvcRead, s.bookingSetup))
	auth.PUT(b+"/booking-setup", s.withBranch(pSettings, s.saveBookingSetup))
	auth.POST(b+"/service-examples", s.withBranch(pAny, s.addServiceExamples))
	auth.GET(b+"/staff-levels", s.withBranch(pSvcRead, s.staffLevels))
	auth.PUT(b+"/staff-levels", s.withBranch(pSchedule, s.saveStaffLevels))
	auth.GET(b+"/service-staff", s.withBranch(pSvcRead, s.serviceStaff))
	auth.POST(b+"/service-staff", s.withBranch(pSchedule, s.saveServiceStaff))
	auth.PUT(b+"/service-staff/:sid", s.withBranch(pSchedule, s.saveServiceStaff))
	auth.PUT(b+"/service-staff-order", s.withBranch(pSchedule, s.sortServiceStaff))
	auth.PUT(b+"/service-staff/:sid/days/:day", s.withBranch(need(app.PermRotaManage), s.setStaffDay))
	auth.GET(b+"/rooms", s.withBranch(pSvcRead, s.roomKinds))
	auth.POST(b+"/rooms", s.withBranch(pSettings, s.saveRoomKind))
	auth.PUT(b+"/rooms/:kid", s.withBranch(pSettings, s.saveRoomKind))
	auth.DELETE(b+"/rooms/:kid", s.withBranch(pSettings, s.archiveRoomKind))
	auth.POST(b+"/service-locks", s.withBranch(pSchedule, s.addLock))
	auth.DELETE(b+"/service-locks/:lid", s.withBranch(pSchedule, s.deleteLock))
	auth.POST(b+"/booking-trust", s.withBranch(pSvc, s.trustGuest))

	// the day's service orders and the calendar
	auth.GET(b+"/service-orders", s.withBranch(pSvc, s.serviceDay))
	auth.GET(b+"/service-board", s.withBranch(pSvc, s.serviceBoard))
	auth.POST(b+"/service-slots", s.withBranch(pSvc, s.staffSlots))
	auth.POST(b+"/service-estimate", s.withBranch(pSvc, s.staffEstimate))
	auth.POST(b+"/service-orders", s.withBranch(pSvc, s.staffBook))
	// the tables page (场地状态, G6): what each table is doing, opening one
	auth.GET(b+"/venues", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		out, err := s.App.VenueBoardOf(c, bid)
		reply(c, out, err)
	}))
	auth.POST(b+"/venues/open", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		var in app.OpenVenueInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.OpenVenueTable(c, bid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
		reply(c, out, err)
	}))

	// one service order
	o := "/merchant/service-orders/:id"
	auth.POST(o+"/move", s.svcOrder(func(c *gin.Context, id int64) error {
		var in app.MoveInput
		if !bind(c, &in) {
			return errBound
		}
		return s.App.MoveService(c, id, in, staffActor(c))
	}))
	auth.POST(o+"/confirm", s.svcOrder(func(c *gin.Context, id int64) error {
		var in struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
		}
		if !bind(c, &in) {
			return errBound
		}
		return s.App.ConfirmService(c, id, in.OK, in.Reason, staffActor(c))
	}))
	auth.POST(o+"/cancel", s.svcOrder(func(c *gin.Context, id int64) error {
		var in struct {
			Reason string `json:"reason"`
			// ByGuest: the guest asked the store to cancel it
			ByGuest bool `json:"by_guest"`
		}
		if !bind(c, &in) {
			return errBound
		}
		by := "store"
		if in.ByGuest {
			by = "customer"
		}
		return s.App.CancelService(c, id, by, in.Reason, staffActor(c))
	}))
	auth.POST(o+"/no-show", s.svcOrder(func(c *gin.Context, id int64) error {
		return s.App.NoShowService(c, id, staffActor(c))
	}))
	auth.POST(o+"/undo-no-show", s.svcOrder(func(c *gin.Context, id int64) error {
		return s.App.UndoNoShow(c, id, staffActor(c))
	}))
	auth.POST(o+"/arrive", s.svcOrder(func(c *gin.Context, id int64) error {
		return s.App.ArriveService(c, id, staffActor(c))
	}))
	auth.POST(o+"/lines/:line/:action", s.svcOrder(func(c *gin.Context, id int64) error {
		line, ok := idParam(c, "line")
		if !ok {
			return errBound
		}
		return s.App.LineAction(c, id, line, c.Param("action"), 0, staffActor(c))
	}))
	auth.POST(o+"/to-pay", s.svcOrder(func(c *gin.Context, id int64) error {
		return s.App.ToPayService(c, id, staffActor(c))
	}))
	// a table charged by the time (G6): start, pause, resume, switch, stop, undo
	auth.POST(o+"/timed", s.svcOrder(func(c *gin.Context, id int64) error {
		var in app.TimedInput
		if !bind(c, &in) {
			return errBound
		}
		return s.App.TimedAction(c, id, in, staffActor(c))
	}))
	auth.POST(o+"/add", s.svcOrder(func(c *gin.Context, id int64) error {
		var in app.ServiceAddInput
		if !bind(c, &in) {
			return errBound
		}
		return s.App.AddToService(c, id, in, staffActor(c))
	}))
	auth.POST(o+"/checkout-preview", s.serviceCheckoutPreview)
	auth.POST(o+"/pay", s.svcOrder(func(c *gin.Context, id int64) error {
		var in app.ServicePayInput
		if !bind(c, &in) {
			return errBound
		}
		if in.Adjust != nil && (in.Adjust.PercentBP != 0 || in.Adjust.Mode != "") {
			bid, err := s.App.OrderBranch(c, id)
			if err != nil {
				return err
			}
			if !s.discountOK(c, bid) {
				return errBound
			}
		}
		return s.App.PayService(c, id, in, staffActor(c))
	}))

	// a person's own day on the staff workbench
	auth.GET("/work/service-day", s.myServiceDay)
	auth.POST("/work/service-lines/:line/:action", s.myServiceLine)

	// home visits (上门, docs/SERVICE_DESIGN.md §5.9): the way there, arriving
	// where the phone says, help; the store's day of visits; the customer's help
	auth.POST("/work/home-orders/:id/:action", s.myHomeAction)
	auth.GET(b+"/home-day", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		out, err := s.App.HomeDayOf(c, bid, c.Query("day"))
		reply(c, out, err)
	}))
	auth.POST(b+"/home-help/:hid/handle", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "hid")
		var in struct {
			Note string `json:"note"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.HandleHelp(c, bid, id, in.Note, staffActor(c)))
	}))
	api.POST("/customer/orders/:token/booking/help", s.limit(s.publicWrites), func(c *gin.Context) {
		var in app.HelpInput
		if !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.CustomerHelp(c, c.Param("token"), in))
	})
}

// myHomeAction is the person on a home visit setting off (depart), arriving
// (arrive, with where the phone is) or calling for help (help); it answers
// with their day.
func (s *Server) myHomeAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Lat  *float64 `json:"lat"`
		Lng  *float64 `json:"lng"`
		Note string   `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	a := staffActor(c)
	a.Via = "work"
	user := currentUser(c).ID
	var err error
	switch c.Param("action") {
	case "depart":
		err = s.App.HomeDepart(c, id, user, a)
	case "arrive":
		var pos *app.LatLng
		if in.Lat != nil && in.Lng != nil {
			pos = &app.LatLng{*in.Lat, *in.Lng}
		}
		_, err = s.App.HomeArrive(c, id, user, pos, a)
	case "help":
		h := app.HelpInput{Note: in.Note}
		if in.Lat != nil && in.Lng != nil {
			h.Lat, h.Lng = *in.Lat, *in.Lng
		}
		err = s.App.StaffHelp(c, id, user, h, a)
	default:
		err = app.ErrValidation("depart, arrive or help")
	}
	if err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.MyServiceDayOf(c, user, c.Query("day"))
	if err == nil {
		// as the day itself is given (myServiceDay): by hand only the two
		// phone numbers were emptied (review 5b80f72 B32-1)
		for _, o := range out.Orders {
			workerView(o)
		}
	}
	reply(c, out, err)
}

// errBound says the handler already answered (a bad body, a refusal).
var errBound = app.Err(0, "", "")

// svcOrder runs fn on a service order the caller may handle, and answers
// with the order as it is now.
func (s *Server) svcOrder(fn func(c *gin.Context, id int64) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := s.orderScope(c, pSvc)
		if !ok {
			return
		}
		if err := fn(c, id); err == errBound {
			return
		} else if err != nil {
			fail(c, err)
			return
		}
		o, err := s.App.GetOrder(c, id)
		reply(c, o, err)
	}
}

// ---- guests ----

func (s *Server) storeBooking(c *gin.Context) {
	if _, ok := s.siteFor(c, c.Param("slug")); !ok {
		return
	}
	out, err := s.App.StoreBookingInfo(c, c.Param("slug"), reqLang(c))
	reply(c, out, err)
}

// bookingSoon is the store page's "最早可约" (docs/SERVICE_STORE_STYLE_DESIGN.md FD3, FD7).
func (s *Server) bookingSoon(c *gin.Context) {
	if _, ok := s.siteFor(c, c.Param("slug")); !ok {
		return
	}
	out, err := s.App.BookingSoon(c, c.Param("slug"))
	reply(c, out, err)
}

func (s *Server) bookingSlots(c *gin.Context) {
	var in app.SlotsInput
	if !bind(c, &in) {
		return
	}
	if _, ok := s.siteFor(c, c.Param("slug")); !ok {
		return
	}
	days, err := s.App.BookingSlots(c, c.Param("slug"), in)
	reply(c, gin.H{"days": days}, err)
}

func (s *Server) bookingEstimate(c *gin.Context) {
	var in app.BookingInput
	if !bind(c, &in) {
		return
	}
	if _, ok := s.siteFor(c, c.Param("slug")); !ok {
		return
	}
	// signed in, the guest's own coupons and limits count; else none
	phone, _ := s.customerPhone(c)
	out, err := s.App.EstimateBooking(c, c.Param("slug"), phone, in)
	reply(c, out, err)
}

func (s *Server) book(c *gin.Context) {
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in app.BookingInput
	if !bind(c, &in) {
		return
	}
	site, ok := s.siteFor(c, c.Param("slug"))
	if !ok {
		return
	}
	in.OwnSite = site.OwnSite()
	out, err := s.App.Book(c, c.Param("slug"), phone, c.GetHeader("Idempotency-Key"), in)
	reply(c, out.ForCustomer(), err) // its order number, not our running number (docs/ORDER_NO_DESIGN.md §5.2)
}

func (s *Server) customerMoveBooking(c *gin.Context) {
	var in struct {
		Start time.Time `json:"start"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.CustomerMoveService(c, c.Param("token"), in.Start)
	if err != nil {
		fail(c, err)
		return
	}
	o, err := s.App.OrderByToken(c, c.Param("token"))
	s.customerPage(c, o, err)
}

func (s *Server) customerCancelBooking(c *gin.Context) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.CustomerCancelService(c, c.Param("token"), in.Reason); err != nil {
		fail(c, err)
		return
	}
	o, err := s.App.OrderByToken(c, c.Param("token"))
	s.customerPage(c, o, err)
}

// ---- the store's set-up ----

func (s *Server) bookingSetup(c *gin.Context, bid int64) {
	out, err := s.App.BookingSetupOf(c, bid)
	reply(c, out, err)
}

func (s *Server) saveBookingSetup(c *gin.Context, bid int64) {
	var in app.BookingSetup
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveBookingSetup(c, bid, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.BookingSetupOf(c, bid)
	reply(c, out, err)
}

func (s *Server) addServiceExamples(c *gin.Context, bid int64) {
	var in struct {
		What string `json:"what"`
	}
	if !bind(c, &in) {
		return
	}
	// examples of services are goods of the menu; people and levels the
	// timetable's; rooms the settings'
	perms := pSettings
	switch in.What {
	case "services":
		perms = pMenuEdit
	case "levels":
		perms = pSchedule
	}
	if !allowed(c, bid, perms) {
		return
	}
	n, err := s.App.AddServiceExamples(c, bid, in.What, staffActor(c))
	reply(c, gin.H{"added": n}, err)
}

func (s *Server) staffLevels(c *gin.Context, bid int64) {
	l, err := s.App.StaffLevels(c, bid)
	reply(c, gin.H{"levels": l}, err)
}

func (s *Server) saveStaffLevels(c *gin.Context, bid int64) {
	var in struct {
		Levels []app.StaffLevel `json:"levels"`
	}
	if !bind(c, &in) {
		return
	}
	l, err := s.App.SaveStaffLevels(c, bid, in.Levels, staffActor(c))
	reply(c, gin.H{"levels": l}, err)
}

func (s *Server) serviceStaff(c *gin.Context, bid int64) {
	l, err := s.App.ServiceStaffOf(c, bid, c.Query("all") == "1")
	reply(c, gin.H{"staff": l}, err)
}

func (s *Server) saveServiceStaff(c *gin.Context, bid int64) {
	var id int64
	if c.Param("sid") != "" {
		var ok bool
		if id, ok = idParam(c, "sid"); !ok {
			return
		}
	}
	var in app.ServiceStaffInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveServiceStaff(c, bid, id, in, staffActor(c))
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) sortServiceStaff(c *gin.Context, bid int64) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SortServiceStaff(c, bid, in.IDs))
}

func (s *Server) setStaffDay(c *gin.Context, bid int64) {
	sid, ok := idParam(c, "sid")
	if !ok {
		return
	}
	var in struct {
		// Hours nil puts the day back to the week's; [] is a day off.
		Hours *[]app.Span `json:"hours"`
		Note  string      `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetStaffDay(c, bid, sid, c.Param("day"), in.Hours, in.Note, staffActor(c)))
}

func (s *Server) roomKinds(c *gin.Context, bid int64) {
	l, err := s.App.ResourceKinds(c, bid)
	reply(c, gin.H{"kinds": l}, err)
}

func (s *Server) saveRoomKind(c *gin.Context, bid int64) {
	var id int64
	if c.Param("kid") != "" {
		var ok bool
		if id, ok = idParam(c, "kid"); !ok {
			return
		}
	}
	var in app.ResourceKind
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveResourceKind(c, bid, id, in, staffActor(c))
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) archiveRoomKind(c *gin.Context, bid int64) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ArchiveResourceKind(c, bid, id, staffActor(c)))
}

func (s *Server) addLock(c *gin.Context, bid int64) {
	var in app.Lock
	if !bind(c, &in) {
		return
	}
	id, err := s.App.AddLock(c, bid, in, staffActor(c))
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) deleteLock(c *gin.Context, bid int64) {
	id, ok := idParam(c, "lid")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteLock(c, bid, id, staffActor(c)))
}

func (s *Server) trustGuest(c *gin.Context, bid int64) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.TrustGuest(c, bid, in.Phone, staffActor(c)))
}

// ---- the day's service orders ----

func (s *Server) serviceDay(c *gin.Context, bid int64) {
	staff, _ := strconv.ParseInt(c.Query("staff"), 10, 64)
	out, err := s.App.ServiceDayOf(c, bid, c.Query("day"), app.ServiceDayFilter{Status: c.Query("status"), StaffID: staff,
		Search: c.Query("q")})
	reply(c, out, err)
}

func (s *Server) serviceBoard(c *gin.Context, bid int64) {
	out, err := s.App.ServiceBoardOf(c, bid, c.Query("day"), reqLang(c))
	reply(c, out, err)
}

func (s *Server) staffSlots(c *gin.Context, bid int64) {
	var in app.SlotsInput
	if !bind(c, &in) {
		return
	}
	days, err := s.App.StaffSlots(c, bid, in)
	reply(c, gin.H{"days": days}, err)
}

// staffEstimate and staffBook: a booking for a brand the person does not
// work on is refused, as at the goods orders' desk (codex review 08d6ec0 H03).
func (s *Server) staffEstimate(c *gin.Context, bid int64) {
	var in app.BookingInput
	if !bind(c, &in) || !s.mayUseBrand(c, bid, in.BrandID) {
		return
	}
	out, err := s.App.StaffEstimate(c, bid, in)
	reply(c, out, err)
}

func (s *Server) staffBook(c *gin.Context, bid int64) {
	var in app.BookingInput
	if !bind(c, &in) || !s.mayUseBrand(c, bid, in.BrandID) {
		return
	}
	out, err := s.App.StaffBook(c, bid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	reply(c, out, err)
}

func (s *Server) serviceCheckoutPreview(c *gin.Context) {
	id, ok := s.orderScope(c, pSvc)
	if !ok {
		return
	}
	var in struct {
		CouponIDs []int64     `json:"coupon_ids"`
		Adjust    *app.Adjust `json:"adjust"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.PreviewServiceCheckout(c, id, in.CouponIDs, in.Adjust)
	reply(c, out, err)
}

// ---- a person's own day ----

func (s *Server) myServiceDay(c *gin.Context) {
	out, err := s.App.MyServiceDayOf(c, currentUser(c).ID, c.Query("day"))
	if err == nil {
		for _, o := range out.Orders {
			workerView(o)
		}
	}
	reply(c, out, err)
}

// workerView: the workbench shows the guest by name; the phone and every
// other way to reach them stay at the desk (the guest is reached through the
// visit's chat), and once the service is over the place of a home visit goes
// too, as the rider's does after a delivery (docs/SECURITY_REVIEW_NEW_MODULES.md R5).
func workerView(o *app.Order) *app.Order {
	o.CustomerPhone, o.ContactPhone = "", ""
	o.Courier = nil
	o.ContactWechat, o.ContactTelegram, o.ContactLine, o.ContactWhatsapp = "", "", "", ""
	over := o.Service != nil && (o.Service.Status == "to_pay" || o.Service.Status == "done")
	if over {
		o.AddressLine, o.AddressUnit, o.AddressNote, o.PlaceName, o.PlaceID = "", "", "", "", ""
		o.AddressPhoto, o.DestLat, o.DestLng = false, nil, nil
		o.OldAddress = nil
	}
	// a change of the details, as the rest: never the phone or the other
	// ways to reach the guest before or after, and the place before and
	// after only while the place is shown (review 4985cb9 A-1); a customer's
	// request is the desk's
	o.ChangeRequest = nil
	if ch := o.Changed; ch != nil {
		var keep []app.FieldChange
		for _, d := range ch.Diff {
			if !app.ContactField(d.Field) || (!over && app.PlaceField(d.Field)) {
				keep = append(keep, d)
			}
		}
		ch.Diff = keep
	}
	return o
}

func (s *Server) myServiceLine(c *gin.Context) {
	line, ok := idParam(c, "line")
	if !ok {
		return
	}
	orderID, _, err := s.App.ItemOrder(c, line)
	if err != nil {
		fail(c, err)
		return
	}
	a := staffActor(c)
	a.Via = "work"
	if err := s.App.LineAction(c, orderID, line, c.Param("action"), currentUser(c).ID, a); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.MyServiceDayOf(c, currentUser(c).ID, c.Query("day"))
	if err == nil {
		// as the day itself is given (myServiceDay): by hand only the two
		// phone numbers were emptied (review 5b80f72 B32-1)
		for _, o := range out.Orders {
			workerView(o)
		}
	}
	reply(c, out, err)
}
