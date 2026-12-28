package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store's homes (docs/HOMES_DESIGN.md FY51–FY57): a real estate agent's
// back office, or "市场营销 → 房源" of any other store.

var pHouse = need(app.PermHouseWrite)

func (s *Server) homesStoreRoutes(api, auth, admin *gin.RouterGroup) {
	api.GET("/homes/brands/:id", s.limit(s.mallLimit), s.brandHomes)

	b := "/merchant/branches/:bid/homes"
	auth.GET(b+"/form", s.storeHomeForm)
	auth.GET(b, s.storeHomes)
	auth.POST(b, s.createStoreHome)
	auth.POST(b+"/bulk", s.bulkStoreHomes)
	auth.GET(b+"/stats", s.storeHomeStats)
	auth.GET(b+"/licenses", s.storeHomeLicenses)
	auth.PUT(b+"/licenses", s.saveStoreHomeLicense)
	auth.GET(b+"/actions", s.storeHomeActions)
	auth.POST(b+"/actions/:id/appeal", s.storeHomeAppeal)
	auth.GET(b+"/one/:code", s.storeHome)
	auth.PUT(b+"/one/:code", s.editStoreHome)
	auth.DELETE(b+"/one/:code", s.deleteStoreHome)
	auth.GET(b+"/one/:code/page", s.storeHomePage)
	auth.POST(b+"/one/:code/phase", s.storeHomePhase)
	auth.POST(b+"/one/:code/feed", s.storeHomeToFeed)
	auth.GET(b+"/talks", s.storeHomeTalks)
	auth.POST(b+"/talks/read-all", s.storeHomeTalksReadAll)
	auth.GET(b+"/talks/:id", s.storeHomeTalk)
	auth.POST(b+"/talks/:id/messages", s.storeHomeSend)
	auth.POST(b+"/talks/:id/messages/:mid/recall", s.dealRecallBy(s.storeHouseThread))
	auth.PUT(b+"/talks/:id/messages/:mid/reaction", s.dealReactBy(s.storeHouseThread))
	auth.POST(b+"/talks/:id/read", s.storeHomeRead)
	auth.GET(b+"/talks/:id/messages/:mid/receipt", s.dealReceipt(s.storeHouseThread))
	auth.POST(b+"/talks/:id/reacts-seen", s.dealReactsSeen(s.storeHouseThread))
	auth.PUT(b+"/talks/:id/mark", s.storeHomeMark)
	auth.POST(b+"/talks/:id/block", s.storeHomeBlock)
	auth.POST(b+"/talks/:id/report", s.storeHomeReport)

	s.homesMoreRoutes(api, auth)          // homes_more.go
	s.homesVerifyRoutes(api, auth, admin) // homes_verify.go
	s.homesImportRoutes(auth)             // homes_import.go

	admin.POST("/community/homes-stores/:bid/house-off", s.houseOffStore)
	admin.POST("/community/homes-stores/:bid/house-on", s.houseOnStore)
}

// ---- a brand's page ----

func (s *Server) brandHomes(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.BrandHouses(c, id, s.viewer(c).CustomerID, offsetOf(c))
	reply(c, out, err)
}

// ---- the store ----

func (s *Server) storeHomeForm(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHouseFormOf(c, bid, currentUser(c).ID)
		reply(c, out, err)
	}
}

func (s *Server) storeHomes(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHouses(c, bid, app.StoreHouseQuery{Tab: c.Query("tab"), AgentID: queryInt(c, "agent"),
			Q: app.SearchText(c.Query("q"), 60), Offset: offsetOf(c)})
		reply(c, out, err)
	}
}

func (s *Server) createStoreHome(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateStoreHouse(c, bid, currentUser(c).ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) bulkStoreHomes(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseBulkIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.BulkStoreHouses(c, bid, currentUser(c).ID, in)
	reply(c, out, err)
}

func (s *Server) storeHomeStats(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHouseStats(c, bid, int(queryInt(c, "days")))
		reply(c, out, err)
	}
}

func (s *Server) storeHomeLicenses(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHouseLicensesOf(c, bid)
		reply(c, out, err)
	}
}

func (s *Server) saveStoreHomeLicense(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseLicenseIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetStoreHouseLicense(c, bid, currentUser(c).ID, in))
}

func (s *Server) storeHomeActions(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		list, err := s.App.StoreHouseActions(c, bid)
		reply(c, gin.H{"actions": list}, err)
	}
}

func (s *Server) storeHomeAppeal(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.AppealIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.Appeal(c, app.Reporter{BranchID: bid}, id, in))
}

func (s *Server) storeHome(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHouseOf(c, bid, homeCode(c))
		reply(c, out, err)
	}
}

func (s *Server) editStoreHome(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.EditStoreHouse(c, bid, currentUser(c).ID, homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) deleteStoreHome(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteStoreHouse(c, bid, currentUser(c).ID, homeCode(c)))
	}
}

// storeHomePage is the home's page as the store sees it, also while it
// waits for the platform or after it ended.
func (s *Server) storeHomePage(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHousePage(c, bid, homeCode(c), reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) storeHomePhase(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HousePhaseIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetStoreHousePhase(c, bid, currentUser(c).ID, homeCode(c), in))
}

// storeHomeToFeed: 同时发到动态 as the brand's post of the day (FY29).
func (s *Server) storeHomeToFeed(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseFeedIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.HouseToFeed(c, app.HouseByStore(bid, currentUser(c).ID), homeCode(c), in)
	reply(c, out, err)
}

// ---- the conversations (FY54) ----

func (s *Server) storeHomeTalks(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		list, err := s.App.StoreHouseTalks(c, bid, strings.ToUpper(c.Query("code")), queryInt(c, "agent"))
		reply(c, gin.H{"talks": list}, err)
	}
}

// storeHouseThread reads :id, a conversation of one of the store's homes.
func (s *Server) storeHouseThread(c *gin.Context) (party app.DealParty, thread int64, ok bool) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	t, err := s.App.StoreHouseThread(c, bid, id)
	if err != nil {
		fail(c, err)
		return party, 0, false
	}
	return app.DealParty{BranchID: bid, UserID: currentUser(c).ID}, t, true
}

func (s *Server) storeHomeTalk(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok || noPlatformApplication(c, bid) {
		return
	}
	out, err := s.App.StoreHouseTalkOf(c, bid, currentUser(c).ID, id, queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) storeHomeSend(c *gin.Context) {
	p, t, ok := s.storeHouseThread(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.SendDeal(c, p, t, in)
	reply(c, out, err)
}

func (s *Server) storeHomeRead(c *gin.Context) {
	p, t, ok := s.storeHouseThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, t, to)
		reply(c, r, err)
	}
}

func (s *Server) storeHomeMark(c *gin.Context) {
	p, t, ok := s.storeHouseThread(c)
	var in struct {
		Unread bool `json:"unread"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.MarkStoreDeal(c, p.BranchID, t, p.UserID, in.Unread))
	}
}

func (s *Server) storeHomeTalksReadAll(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		n, err := s.App.ReadAllStoreHouseTalks(c, bid, currentUser(c).ID)
		reply(c, gin.H{"read": n}, err)
	}
}

func (s *Server) storeHomeBlock(c *gin.Context) {
	p, t, ok := s.storeHouseThread(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockDeal(c, p, t, in.On))
}

func (s *Server) storeHomeReport(c *gin.Context) {
	p, _, ok := s.storeHouseThread(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{BranchID: p.BranchID},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

// ---- the platform ----

func (s *Server) houseOffStore(c *gin.Context) {
	bid, ok := idParam(c, "bid")
	var in app.MuteIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HouseOffStore(c, adminActor(c), bid, in))
}

func (s *Server) houseOnStore(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		reply(c, gin.H{"ok": true}, s.App.HouseOnStore(c, adminActor(c), bid))
	}
}
