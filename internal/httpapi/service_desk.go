package httpapi

import (
	"encoding/json"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The second batch of services (docs/SERVICE_DESIGN.md §5.7–§5.8, §9;
// docs/BOOKING_DESIGN.md §9–§10, §13): the board where the desk hands out
// guests (排钟板), the cards about the guest, the pet or the car, the record
// of each service, "I'm here" from the door's code, the marketplace's
// "到店服务" and the licences.

func (s *Server) serviceDeskRoutes(api, auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	// the board
	auth.GET(b+"/service-desk", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		out, err := s.App.ServiceDeskOf(c, bid, reqLang(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/service-desk/start", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		var in app.DeskStartInput
		if !bind(c, &in) {
			return
		}
		id, err := s.App.DeskStart(c, bid, in, staffActor(c))
		reply(c, gin.H{"order_id": id}, err)
	}))
	auth.POST(b+"/service-desk/skip", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		var in app.DeskSkipInput
		if !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.DeskSkip(c, bid, in, staffActor(c)))
	}))
	auth.GET(b+"/service-desk/skips", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		out, err := s.App.DeskSkips(c, bid, c.Query("month"))
		reply(c, gin.H{"staff": out}, err)
	}))
	auth.POST(b+"/service-desk/rooms/:rid/ready", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		if rid, ok := idParam(c, "rid"); ok {
			reply(c, gin.H{"ok": true}, s.App.DeskRoomReady(c, bid, rid, staffActor(c)))
		}
	}))
	auth.POST(b+"/service-desk/break", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		var in struct {
			StaffID int64  `json:"staff_id"`
			Minutes int    `json:"minutes"`
			Note    string `json:"note"`
		}
		if !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.DeskBreak(c, bid, in.StaffID, in.Minutes, in.Note, staffActor(c)))
	}))

	// the questions about guests, pets and cars
	auth.GET(b+"/profile-forms", s.withBranch(pSvcRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ProfileForms(c, bid)
		reply(c, gin.H{"forms": out}, err)
	}))
	auth.PUT(b+"/profile-forms/:subject", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		var in app.ProfileFormInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveProfileForm(c, bid, c.Param("subject"), in, staffActor(c))
		reply(c, out, err)
	}))
	auth.DELETE(b+"/profile-cards/:cid", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		if cid, ok := idParam(c, "cid"); ok {
			reply(c, gin.H{"ok": true}, s.App.StaffDeleteCard(c, bid, cid, staffActor(c)))
		}
	}))
	// a member's bookings, records and cards (§10.1)
	auth.GET(b+"/members/:no/service", func(c *gin.Context) {
		bid, brand, ok := s.brandScope(c, pSvc, queryInt(c, "brand"))
		if !ok {
			return
		}
		no, ok := memberNo(c)
		if !ok {
			return
		}
		m, err := s.App.MemberByNo(c, bid, brand, no)
		if err != nil {
			fail(c, err)
			return
		}
		out, err := s.App.MemberServiceOf(c, bid, m.Phone)
		reply(c, out, err)
	})

	// the records of services
	auth.PUT(b+"/service-records/:line", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		line, ok := idParam(c, "line")
		var in app.RecordInput
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.SaveRecord(c, bid, line, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/service-records/:line/photos", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		line, ok := idParam(c, "line")
		if !ok {
			return
		}
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		out, err := s.App.AddRecordPhoto(c, bid, line, c.Query("stage"), up)
		reply(c, out, err)
	}))
	auth.GET(b+"/record-photos/:pid", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		if pid, ok := idParam(c, "pid"); ok {
			f, err := s.App.RecordPhotoFile(c, bid, pid)
			sendFile(c, f, err, "private, max-age=300", "private, no-store")
		}
	}))
	auth.DELETE(b+"/record-photos/:pid", s.withBranch(pSvc, func(c *gin.Context, bid int64) {
		if pid, ok := idParam(c, "pid"); ok {
			reply(c, gin.H{"ok": true}, s.App.DeleteRecordPhoto(c, bid, pid, staffActor(c)))
		}
	}))

	// licences
	auth.GET(b+"/licences", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		out, err := s.App.StoreLicences(c, bid)
		reply(c, gin.H{"needs": out}, err)
	}))
	auth.PUT(b+"/licences/:rule", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		rule, ok := idParam(c, "rule")
		var in app.LicenceInput
		if !ok || !bind(c, &in) {
			return
		}
		var photo *app.Upload
		if t := c.Query("upload"); t != "" {
			photo = &app.Upload{Token: t, By: uploadActor(c, "staff")}
		}
		out, err := s.App.SubmitLicence(c, bid, rule, in, photo, staffActor(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/licences/:rule/photo", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		rule, ok := idParam(c, "rule")
		if !ok {
			return
		}
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		// the photo comes with what is filled in, else with what was
		// filled in before
		answers, err := licenceAnswers(c)
		if err != nil {
			fail(c, err)
			return
		}
		if len(answers) == 0 {
			if needs, err := s.App.StoreLicences(c, bid); err == nil {
				for _, n := range needs {
					if n.Rule.ID == rule && n.Licence != nil {
						answers = n.Licence.Answers
					}
				}
			}
		}
		out, err := s.App.SubmitLicence(c, bid, rule, app.LicenceInput{Answers: answers}, &up, staffActor(c))
		reply(c, out, err)
	}))
	auth.GET(b+"/licences/:rule/photo", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		if rule, ok := idParam(c, "rule"); ok {
			f, err := s.App.LicencePhoto(c, bid, rule)
			sendFile(c, f, err, "private, max-age=300", "private, no-store")
		}
	}))

	// one service order: its cards and records
	o := "/merchant/service-orders/:id"
	auth.GET(o+"/cards", func(c *gin.Context) {
		if id, ok := s.orderScope(c, pSvc); ok {
			out, err := s.App.StaffOrderCards(c, id)
			reply(c, out, err)
		}
	})
	auth.PUT(o+"/cards", func(c *gin.Context) {
		id, ok := s.orderScope(c, pSvc)
		if !ok {
			return
		}
		var in struct {
			CardID int64 `json:"card_id"`
			LineID int64 `json:"line_id"`
			app.CardInput
		}
		if !bind(c, &in) {
			return
		}
		ord, err := s.App.GetOrder(c, id)
		if err != nil {
			fail(c, err)
			return
		}
		card, err := s.App.StaffSaveCard(c, ord.BranchID, ord.CustomerPhone, in.CardID, in.CardInput, id, in.LineID, staffActor(c))
		if err != nil {
			fail(c, err)
			return
		}
		out, err := s.App.StaffOrderCards(c, id)
		reply(c, gin.H{"card_id": card, "cards": out}, err)
	})
	auth.GET(o+"/records", func(c *gin.Context) {
		id, ok := s.orderScope(c, pSvc)
		if !ok {
			return
		}
		bid, err := s.App.OrderBranch(c, id)
		if err != nil {
			fail(c, err)
			return
		}
		out, err := s.App.StaffOrderRecords(c, bid, id)
		reply(c, out, err)
	})

	// a person's own phone: a break, the records of their lines
	auth.POST("/work/service-break", func(c *gin.Context) {
		var in struct {
			StaffID int64 `json:"staff_id"`
			Minutes int   `json:"minutes"`
		}
		if !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.MyBreak(c, currentUser(c).ID, in.StaffID, in.Minutes))
	})
	auth.PUT("/work/service-records/:line", func(c *gin.Context) {
		line, ok := idParam(c, "line")
		var in app.RecordInput
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.StaffSaveMyRecord(c, currentUser(c).ID, line, in)
		reply(c, out, err)
	})
	auth.POST("/work/service-records/:line/photos", func(c *gin.Context) {
		line, ok := idParam(c, "line")
		if !ok {
			return
		}
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		out, err := s.App.StaffAddMyRecordPhoto(c, currentUser(c).ID, line, c.Query("stage"), up)
		reply(c, out, err)
	})
	auth.GET("/work/record-photos/:pid", func(c *gin.Context) {
		if pid, ok := idParam(c, "pid"); ok {
			f, err := s.App.StaffRecordPhoto(c, currentUser(c).ID, pid)
			sendFile(c, f, err, "private, max-age=300", "private, no-store")
		}
	})

	// guests: "I'm here", the wait for a service, their cards
	api.GET("/stores/:slug/arrive", func(c *gin.Context) {
		if cu, ok := s.me(c); ok {
			out, err := s.App.MyBookingsToday(c, c.Param("slug"), cu.ID)
			reply(c, gin.H{"bookings": out}, err)
		}
	})
	api.POST("/stores/:slug/arrive/:id", s.limit(s.publicWrites), func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		if err := s.App.CustomerArrive(c, c.Param("slug"), cu.ID, id); err != nil {
			fail(c, err)
			return
		}
		out, err := s.App.MyBookingsToday(c, c.Param("slug"), cu.ID)
		reply(c, gin.H{"bookings": out}, err)
	})
	// worked out from the store's whole day each time: limited per address
	// like taking a ticket (docs/SECURITY_REVIEW_NEW_MODULES.md R3)
	api.GET("/queue/:slug/service-wait", s.limit(s.publicWrites), func(c *gin.Context) {
		item, _ := strconv.ParseInt(c.Query("item"), 10, 64)
		staff, _ := strconv.ParseInt(c.Query("staff"), 10, 64)
		n, err := s.App.ServiceWait(c, c.Param("slug"), item, staff, c.Query("gender"))
		reply(c, gin.H{"minutes": n}, err)
	})
	api.GET("/stores/:slug/my-cards", func(c *gin.Context) {
		if cu, ok := s.me(c); ok {
			out, err := s.App.MyStoreCards(c, c.Param("slug"), cu.ID)
			reply(c, out, err)
		}
	})
	api.PUT("/stores/:slug/my-cards/:cid", s.limit(s.publicWrites), func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		cid, err := strconv.ParseInt(c.Param("cid"), 10, 64)
		if err != nil || cid < 0 {
			fail(c, app.ErrNotFound)
			return
		}
		var in app.CardInput
		if !bind(c, &in) {
			return
		}
		id, err := s.App.SaveMyCard(c, c.Param("slug"), cu.ID, cid, in, 0, 0)
		reply(c, gin.H{"id": id}, err)
	})
	api.GET("/customer/cards", func(c *gin.Context) {
		if cu, ok := s.me(c); ok {
			out, err := s.App.MyCards(c, cu.ID)
			reply(c, gin.H{"cards": out}, err)
		}
	})
	api.DELETE("/customer/cards/:cid", func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		if cid, ok := idParam(c, "cid"); ok {
			reply(c, gin.H{"ok": true}, s.App.DeleteMyCard(c, cu.ID, cid))
		}
	})
	// the cards of an order, by its link (the booking's page asks for them)
	// (all the guest's cards at the store only signed in with the order's number)
	api.GET("/customer/orders/:token/cards", func(c *gin.Context) {
		phone, _ := s.customerPhone(c)
		out, err := s.App.OrderCardsByToken(c, c.Param("token"), phone)
		reply(c, out, err)
	})
	api.PUT("/customer/orders/:token/cards", s.limit(s.publicWrites), func(c *gin.Context) {
		var in struct {
			CardID int64 `json:"card_id"`
			LineID int64 `json:"line_id"`
			app.CardInput
		}
		if !bind(c, &in) {
			return
		}
		phone, _ := s.customerPhone(c)
		id, err := s.App.SaveOrderCardByToken(c, c.Param("token"), phone, in.CardID, in.LineID, in.CardInput)
		if err != nil {
			fail(c, err)
			return
		}
		out, err := s.App.OrderCardsByToken(c, c.Param("token"), phone)
		reply(c, gin.H{"card_id": id, "cards": out}, err)
	})

	// the marketplace's "到店服务"
	api.GET("/mall/services", s.limit(s.mallLimit), s.cdnImages, func(c *gin.Context) {
		q := app.MallServiceQuery{CountryCode: c.Query("country"), City: c.Query("city"), Industry: c.Query("industry"), Lang: reqLang(c),
			Q: app.SearchText(c.Query("q"), 60), Sort: c.Query("sort"), Today: c.Query("today") == "1", Home: c.Query("home") == "1",
			Licensed: c.Query("licensed") == "1"}
		if l := c.Query("limit"); l != "" {
			n, err := strconv.Atoi(l)
			if err != nil || n < 1 {
				fail(c, app.ErrValidation("invalid limit"))
				return
			}
			q.Limit = n
		}
		if c.Query("lat") != "" || c.Query("lng") != "" {
			lat, err1 := strconv.ParseFloat(c.Query("lat"), 64)
			lng, err2 := strconv.ParseFloat(c.Query("lng"), 64)
			if err1 != nil || err2 != nil {
				fail(c, app.ErrValidation("invalid coordinates"))
				return
			}
			q.At = &app.LatLng{lat, lng}
			// a browser at a spot: the places for ads are held (TG1, TG10)
			q.Ads = true
		}
		out, err := s.App.MallServices(c, q)
		// the few the marketplace's own search shows: it has the goods itself
		if err != nil || q.Q == "" || q.Limit > 0 {
			reply(c, out, err)
			return
		}
		// what the marketplace's delivery list finds for the same words
		goods, err := s.App.MallStores(c, app.MallQuery{At: q.At, CountryCode: q.CountryCode, City: q.City, Q: q.Q, Lang: q.Lang, All: true})
		if err != nil {
			fail(c, err)
			return
		}
		reply(c, struct {
			*app.MallServiceList
			Goods int `json:"goods"`
		}{out, len(goods.Stores)}, nil)
	})
}

// licenceAdminRoutes are the platform's rules and its check of stores' licences.
func (s *Server) licenceAdminRoutes(admin *gin.RouterGroup) {
	// home visits (§5.9, Q34): by country, the check of massage at home, help
	admin.GET("/home-visits", func(c *gin.Context) {
		out, err := s.App.HomeAdminOf(c)
		reply(c, out, err)
	})
	admin.PUT("/home-visits/countries", func(c *gin.Context) {
		var in app.HomeCountry
		if !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.SaveHomeCountry(c, in, adminActor(c)))
	})
	admin.POST("/home-visits/stores/:id/review", func(c *gin.Context) {
		id, ok := idParam(c, "id")
		var in struct {
			OK   bool   `json:"ok"`
			Note string `json:"note"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.ReviewHome(c, id, in.OK, in.Note, adminActor(c)))
	})
	admin.POST("/home-visits/help/:id/handle", func(c *gin.Context) {
		id, ok := idParam(c, "id")
		var in struct {
			Note string `json:"note"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.AdminHandleHelp(c, id, in.Note, adminActor(c)))
	})
	admin.GET("/licence-rules", func(c *gin.Context) {
		out, err := s.App.LicenceRules(c)
		reply(c, gin.H{"rules": out}, err)
	})
	save := func(c *gin.Context) {
		var id int64
		if c.Param("id") != "" {
			var ok bool
			if id, ok = idParam(c, "id"); !ok {
				return
			}
		}
		var in app.LicenceRule
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveLicenceRule(c, id, in, adminActor(c))
		reply(c, out, err)
	}
	admin.POST("/licence-rules", save)
	admin.PUT("/licence-rules/:id", save)
	admin.DELETE("/licence-rules/:id", func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			reply(c, gin.H{"ok": true}, s.App.DeleteLicenceRule(c, id, adminActor(c)))
		}
	})
	admin.GET("/licences", func(c *gin.Context) {
		out, err := s.App.AdminLicences(c, c.Query("status"))
		reply(c, gin.H{"licences": out}, err)
	})
	admin.POST("/licences/:id/review", func(c *gin.Context) {
		id, ok := idParam(c, "id")
		var in struct {
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.ReviewLicence(c, id, in.Status, in.Note, adminActor(c)))
	})
	admin.GET("/licences/:id/photo", func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			f, err := s.App.AdminLicencePhoto(c, id)
			sendFile(c, f, err, "private, max-age=300", "private, no-store")
		}
	})
}

// licenceAnswers is what is filled in that comes with a licence's photo (a
// licence's number, its holder's name): in a header, X-Licence-Answers, as
// JSON percent-encoded, never in the address, which every access log on the
// way writes down (review 5b80f72 B32-9; a phone number looked up moved to
// the body for the same reason, R37).
func licenceAnswers(c *gin.Context) (map[string]string, error) {
	answers := map[string]string{}
	if h := c.GetHeader("X-Licence-Answers"); h != "" {
		raw, err := url.QueryUnescape(h)
		if err != nil || json.Unmarshal([]byte(raw), &answers) != nil {
			return nil, app.ErrValidation("X-Licence-Answers is what is filled in, as JSON, percent-encoded")
		}
	}
	return answers, nil
}
