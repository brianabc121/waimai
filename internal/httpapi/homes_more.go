package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 求租求购, 约看房, 看完问一句, 有人说已经租出了, 找房提醒 (internal/app/
// homes_wants.go, homes_viewings.go, homes_alerts.go; docs/HOMES_DESIGN.md
// FY9, FY35–FY45, FY49, FY50). The wants are open to all to read; writing
// one, answering one, asking for a visit and saying a home is gone are a
// customer's; a store answers wants and visits of its homes as one who may
// list homes there.

func (s *Server) homesMoreRoutes(api, auth *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/homes/wanted", s.limit(s.mallLimit), s.houseWants)
	api.GET("/homes/wanted/:code", s.limit(s.mallLimit), s.houseWant)
	api.POST("/homes/wanted/:code/answer", w, s.answerHouseWant)
	api.POST("/homes/wanted/:code/report", s.limit(s.reportLimit), s.reportHouseWant)
	api.POST("/homes/one/:code/viewing", w, s.askHouseViewing)
	api.POST("/homes/one/:code/gone", w, s.sayHouseGone)

	api.GET("/customer/homes/wants", s.myHouseWants)
	api.POST("/customer/homes/wants", w, s.createHouseWant)
	api.PUT("/customer/homes/wants/:code", w, s.editHouseWant)
	api.POST("/customer/homes/wants/:code/phase", w, s.houseWantPhase)
	api.GET("/customer/homes/wants/:code/fit", s.houseWantFit)
	api.GET("/customer/homes/viewings", s.myHouseViewings)
	api.POST("/customer/homes/viewings/:id", w, s.answerHouseViewing)
	api.POST("/customer/homes/viewings/:id/said", w, s.sayHouseViewing)
	api.POST("/customer/homes/viewings/:id/reply", w, s.replyHouseSaid)
	api.POST("/customer/homes/viewings/:id/came", w, s.houseViewingCame)
	api.GET("/customer/homes/alerts", s.houseSearches)
	api.POST("/customer/homes/alerts", w, s.keepHouseSearch)
	api.POST("/customer/homes/alerts/:id/seen", s.seeHouseSearch)
	api.DELETE("/customer/homes/alerts/:id", s.dropHouseSearch)
	api.GET("/customer/homes/:code/wants", s.myHouseWantsFor)
	api.POST("/customer/homes/:code/keep-code", s.limit(s.otpLimit), s.houseKeepCode)
	api.POST("/customer/homes/:code/keep", w, s.keepHouse)

	b := "/merchant/branches/:bid/homes"
	auth.GET(b+"/viewings", s.storeHouseViewings)
	auth.POST(b+"/viewings/:id", s.storeAnswerHouseViewing)
	auth.POST(b+"/viewings/:id/reply", s.storeReplyHouseSaid)
	auth.POST(b+"/viewings/:id/came", s.storeHouseViewingCame)
	auth.GET(b+"/one/:code/wants", s.storeHouseWantsFor)
	auth.POST(b+"/one/:code/keep", s.storeKeepHouse)
	auth.POST(b+"/wanted/:code/answer", s.storeAnswerHouseWant)
}

func wantCode(c *gin.Context) string { return homeCode(c) }

// ---- 求租求购 ----

func (s *Server) houseWants(c *gin.Context) {
	out, err := s.App.HouseWants(c, app.HouseWantQuery{Viewer: app.HouseByCustomer(s.viewer(c).CustomerID), PlazaID: queryInt(c, "plaza"),
		Far: c.Query("far") == "1", Deal: c.Query("deal"), Offset: offsetOf(c)})
	reply(c, out, err)
}

func (s *Server) houseWant(c *gin.Context) {
	out, err := s.App.HouseWantOf(c, s.viewer(c).CustomerID, wantCode(c))
	reply(c, out, err)
}

func (s *Server) answerHouseWant(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseWantAnswer
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.AnswerHouseWant(c, app.HouseByCustomer(cu.ID), wantCode(c), in)
	reply(c, out, err)
}

func (s *Server) reportHouseWant(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.HouseWantIDOf(c, wantCode(c))
	if err != nil {
		fail(c, err)
		return
	}
	in.Kind, in.ID = "house_want", id
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID}, in))
}

func (s *Server) myHouseWants(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyHouseWants(c, cu.ID)
		reply(c, gin.H{"wants": list}, err)
	}
}

func (s *Server) createHouseWant(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseWantIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateHouseWant(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) editHouseWant(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseWantIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.EditHouseWant(c, cu.ID, wantCode(c), in)
	reply(c, out, err)
}

func (s *Server) houseWantPhase(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		To string `json:"to"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HouseWantPhase(c, cu.ID, wantCode(c), in.To))
}

func (s *Server) houseWantFit(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.HouseFitWant(c, cu.ID, wantCode(c))
		reply(c, gin.H{"homes": list}, err)
	}
}

func (s *Server) myHouseWantsFor(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.HouseWantsFor(c, app.HouseByCustomer(cu.ID), homeCode(c))
		reply(c, gin.H{"wants": list}, err)
	}
}

// ---- 约看房 ----

func (s *Server) askHouseViewing(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseViewingIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.AskHouseViewing(c, cu.ID, homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) myHouseViewings(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyHouseViewings(c, cu.ID)
		reply(c, gin.H{"viewings": list}, err)
	}
}

func (s *Server) answerHouseViewing(c *gin.Context) {
	cu, ok := s.me(c)
	id, idOK := idParam(c, "id")
	var in app.HouseViewingAnswer
	if !ok || !idOK || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AnswerHouseViewing(c, app.DealParty{CustomerID: cu.ID}, id, in))
}

func (s *Server) sayHouseViewing(c *gin.Context) {
	cu, ok := s.me(c)
	id, idOK := idParam(c, "id")
	var in app.HouseSaid
	if !ok || !idOK || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SayHouseViewing(c, cu.ID, id, in))
}

type houseReplyIn struct {
	Reply string `json:"reply"`
}

// houseCameIn: Came is asked for; left out, it is not "no" (review bea0966
// B51c-25: it counted as a visit not kept)
type houseCameIn struct {
	Came *bool `json:"came" binding:"required"`
}

func (s *Server) replyHouseSaid(c *gin.Context) {
	cu, ok := s.me(c)
	id, idOK := idParam(c, "id")
	var in houseReplyIn
	if !ok || !idOK || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReplyHouseSaid(c, app.HouseByCustomer(cu.ID), id, in.Reply))
}

func (s *Server) houseViewingCame(c *gin.Context) {
	cu, ok := s.me(c)
	id, idOK := idParam(c, "id")
	var in houseCameIn
	if !ok || !idOK || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HouseViewingCame(c, app.HouseByCustomer(cu.ID), id, *in.Came))
}

// ---- 有人说已经租出了 ----

func (s *Server) sayHouseGone(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		What string `json:"what"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SayHouseGone(c, cu.ID, homeCode(c), in.What))
}

func (s *Server) houseKeepCode(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	code, err := s.App.HouseKeepCode(c, cu.ID, homeCode(c), c.ClientIP())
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

func (s *Server) keepHouse(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Code string `json:"code"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.KeepHouse(c, app.HouseByCustomer(cu.ID), homeCode(c), in.Code))
}

// ---- 找房提醒 ----

func (s *Server) houseSearches(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.HouseSearches(c, cu.ID)
		reply(c, gin.H{"alerts": list}, err)
	}
}

func (s *Server) keepHouseSearch(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseAlertIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.KeepHouseSearch(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) seeHouseSearch(c *gin.Context) {
	cu, ok := s.me(c)
	id, idOK := idParam(c, "id")
	if ok && idOK {
		reply(c, gin.H{"ok": true}, s.App.SeeHouseSearch(c, cu.ID, id))
	}
}

func (s *Server) dropHouseSearch(c *gin.Context) {
	cu, ok := s.me(c)
	id, idOK := idParam(c, "id")
	if ok && idOK {
		reply(c, gin.H{"ok": true}, s.App.DropHouseSearch(c, cu.ID, id))
	}
}

// ---- the store ----

func (s *Server) storeHouseViewings(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		list, err := s.App.StoreHouseViewings(c, bid, queryInt(c, "agent"))
		reply(c, gin.H{"viewings": list}, err)
	}
}

func (s *Server) storeAnswerHouseViewing(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.HouseViewingAnswer
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AnswerHouseViewing(c, app.DealParty{BranchID: bid, UserID: currentUser(c).ID}, id, in))
}

func (s *Server) storeReplyHouseSaid(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in houseReplyIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReplyHouseSaid(c, app.HouseByStore(bid, currentUser(c).ID), id, in.Reply))
}

func (s *Server) storeHouseViewingCame(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in houseCameIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HouseViewingCame(c, app.HouseByStore(bid, currentUser(c).ID), id, *in.Came))
}

func (s *Server) storeHouseWantsFor(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		list, err := s.App.HouseWantsFor(c, app.HouseByStore(bid, currentUser(c).ID), homeCode(c))
		reply(c, gin.H{"wants": list}, err)
	}
}

func (s *Server) storeKeepHouse(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		reply(c, gin.H{"ok": true}, s.App.KeepHouse(c, app.HouseByStore(bid, currentUser(c).ID), homeCode(c), ""))
	}
}

func (s *Server) storeAnswerHouseWant(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseWantAnswer
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.AnswerHouseWant(c, app.HouseByStore(bid, currentUser(c).ID), wantCode(c), in)
	reply(c, out, err)
}
