package httpapi

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Classes (课程名额, docs/SERVICE_DESIGN.md §5.11): the store's timetable
// and rosters, guests booking a seat or waiting for one, and the teacher
// checking guests in on the staff workbench.

func (s *Server) classRoutes(api, auth *gin.RouterGroup) {
	// guests
	api.GET("/stores/:slug/classes", func(c *gin.Context) {
		if _, ok := s.siteFor(c, c.Param("slug")); !ok {
			return
		}
		// signed in, the guest's own seats are marked
		phone, _ := s.customerPhone(c)
		days, _ := strconv.Atoi(c.Query("days"))
		out, err := s.App.StoreClassesOf(c, c.Param("slug"), phone, c.Query("day"), days)
		reply(c, out, err)
	})
	api.POST("/stores/:slug/classes/:cid/seats", s.limit(s.publicWrites), func(c *gin.Context) {
		phone, err := s.customerPhone(c)
		if err != nil {
			fail(c, err)
			return
		}
		id, ok := idParam(c, "cid")
		var in app.SeatInput
		if !ok || !bind(c, &in) {
			return
		}
		site, ok := s.siteFor(c, c.Param("slug"))
		if !ok {
			return
		}
		in.OwnSite = site.OwnSite()
		out, err := s.App.BookClass(c, c.Param("slug"), phone, c.GetHeader("Idempotency-Key"), id, in)
		if out != nil {
			out.Order.ForCustomer() // its order number, not our running number (docs/ORDER_NO_DESIGN.md §5.2)
		}
		reply(c, out, err)
	})
	api.POST("/stores/:slug/classes/:cid/seats/cancel", s.limit(s.publicWrites), func(c *gin.Context) {
		phone, err := s.customerPhone(c)
		if err != nil {
			fail(c, err)
			return
		}
		id, ok := idParam(c, "cid")
		if !ok {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.CancelMySeat(c, c.Param("slug"), phone, id))
	})

	// the store: the timetable (排课 needs the schedule permission), the roster
	b := "/merchant/branches/:bid"
	auth.GET(b+"/classes", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		days, _ := strconv.Atoi(c.Query("days"))
		out, err := s.App.ClassWeekOf(c, bid, c.Query("day"), days)
		reply(c, out, err)
	}))
	auth.GET(b+"/classes/:cid", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "cid")
		if !ok {
			return
		}
		out, err := s.App.ClassOf(c, bid, id)
		reply(c, out, err)
	}))
	save := func(c *gin.Context, bid int64) {
		var id int64
		if c.Param("cid") != "" {
			var ok bool
			if id, ok = idParam(c, "cid"); !ok {
				return
			}
		}
		var in app.ClassInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveClass(c, bid, id, in, staffActor(c))
		reply(c, gin.H{"id": out}, err)
	}
	auth.POST(b+"/classes", s.withBranch(pSchedule, save))
	auth.PUT(b+"/classes/:cid", s.withBranch(pSchedule, save))
	auth.POST(b+"/classes/:cid/cancel", s.withBranch(pSchedule, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "cid")
		var in struct {
			Reason string `json:"reason"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.CancelClass(c, bid, id, in.Reason, staffActor(c)))
	}))
	auth.POST(b+"/classes/:cid/seats", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "cid")
		var in app.SeatInput
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.StaffAddSeat(c, bid, id, c.GetHeader("Idempotency-Key"), in, staffActor(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/classes/:cid/seats/:sid/cancel", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "cid")
		if !ok {
			return
		}
		seat, ok := idParam(c, "sid")
		var in struct {
			Reason  string `json:"reason"`
			ByGuest bool   `json:"by_guest"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.StaffCancelSeat(c, bid, id, seat, in.ByGuest, in.Reason, staffActor(c)))
	}))
	auth.POST(b+"/classes/:cid/no-shows", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "cid")
		if !ok {
			return
		}
		n, err := s.App.MarkClassNoShows(c, bid, id, staffActor(c))
		reply(c, gin.H{"marked": n}, err)
	}))
	auth.POST(b+"/classes/:cid/card-pay", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "cid")
		if !ok {
			return
		}
		paid, left, err := s.App.ClassCardPay(c, bid, id, staffActor(c))
		reply(c, gin.H{"paid": paid, "left": left}, err)
	}))

	// the teacher on the staff workbench: check in, missed, missed taken back
	auth.POST("/work/classes/:cid/seats/:sid/:action", func(c *gin.Context) {
		id, ok := idParam(c, "cid")
		if !ok {
			return
		}
		seat, ok := idParam(c, "sid")
		if !ok {
			return
		}
		a := staffActor(c)
		a.Via = "work"
		user := currentUser(c).ID
		if err := s.App.MyClassSeat(c, user, id, seat, c.Param("action"), a); err != nil {
			fail(c, err)
			return
		}
		s.myServiceDay(c)
	})
}
