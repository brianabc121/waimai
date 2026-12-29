package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 产权核验 and 执照核对 (docs/HOMES_DESIGN.md FY56, FY59, §23.10): a lister
// sends the papers of a home, one photo at a time, then all at once; the
// platform looks at them, and at the numbers the stores wrote.

func (s *Server) homesVerifyRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/homes/:code/check", s.homeCheck)
	api.POST("/customer/homes/:code/check/files", w, s.addHomeCheckFile)
	api.DELETE("/customer/homes/:code/check/files/:n", w, s.dropHomeCheckFile)
	api.POST("/customer/homes/:code/check", w, s.sendHomeCheck)
	api.DELETE("/customer/homes/:code/check", w, s.dropHomeCheck)

	b := "/merchant/branches/:bid/homes/one/:code/check"
	auth.GET(b, s.storeHomeCheck)
	auth.POST(b+"/files", s.addStoreHomeCheckFile)
	auth.DELETE(b+"/files/:n", s.dropStoreHomeCheckFile)
	auth.POST(b, s.sendStoreHomeCheck)
	auth.DELETE(b, s.dropStoreHomeCheck)

	admin.GET("/community/homes-checks", s.adminHomeChecks)
	admin.GET("/community/homes-checks/:id/files/:n", s.adminHomeCheckFile)
	admin.POST("/community/homes-checks/:id/decide", s.decideHomeCheck)
	admin.GET("/community/homes-licenses", s.adminHomeLicenses)
	admin.POST("/community/homes-licenses/:id/check", s.checkHomeLicense)
}

const homeCheckTooLarge = "the photo is larger than 600 KB"

func checkFileN(c *gin.Context) (int, bool) {
	n, ok := idParam(c, "n")
	if ok && n > app.HouseCheckFilesMax {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return int(n), ok
}

// ---- a customer's ----

func (s *Server) homeCheck(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.HouseCheckOf(c, cu.ID, homeCode(c))
		reply(c, out, err)
	}
}

func (s *Server) addHomeCheckFile(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	up, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, homeCheckTooLarge)
	if !ok {
		return
	}
	out, err := s.App.AddHouseCheckFile(c, cu.ID, homeCode(c), up)
	reply(c, out, err)
}

func (s *Server) dropHomeCheckFile(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if n, ok := checkFileN(c); ok {
		out, err := s.App.DropHouseCheckFile(c, cu.ID, homeCode(c), n)
		reply(c, out, err)
	}
}

func (s *Server) sendHomeCheck(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseCheckIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SendHouseCheck(c, cu.ID, homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) dropHomeCheck(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.DropHouseCheck(c, cu.ID, homeCode(c))
		reply(c, out, err)
	}
}

// ---- a store's ----

func (s *Server) storeHomeCheck(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.StoreHouseCheckOf(c, bid, homeCode(c))
		reply(c, out, err)
	}
}

func (s *Server) addStoreHomeCheckFile(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	u := currentUser(c)
	up, ok := incoming(c, app.UploadActor{Type: "staff", ID: u.ID, Branch: bid}, app.ProofMaxBytes, homeCheckTooLarge)
	if !ok {
		return
	}
	out, err := s.App.AddStoreHouseCheckFile(c, bid, u.ID, homeCode(c), up)
	reply(c, out, err)
}

func (s *Server) dropStoreHomeCheckFile(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	if !ok {
		return
	}
	if n, ok := checkFileN(c); ok {
		out, err := s.App.DropStoreHouseCheckFile(c, bid, currentUser(c).ID, homeCode(c), n)
		reply(c, out, err)
	}
}

func (s *Server) sendStoreHomeCheck(c *gin.Context) {
	bid, ok := branchScope(c, pHouse)
	var in app.HouseCheckIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SendStoreHouseCheck(c, bid, currentUser(c).ID, homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) dropStoreHomeCheck(c *gin.Context) {
	if bid, ok := branchScope(c, pHouse); ok {
		out, err := s.App.DropStoreHouseCheck(c, bid, currentUser(c).ID, homeCode(c))
		reply(c, out, err)
	}
}

// ---- the platform's ----

func (s *Server) adminHomeChecks(c *gin.Context) {
	list, err := s.App.AdminHouseChecks(c, c.Query("status"), offsetOf(c))
	if err != nil {
		fail(c, err)
		return
	}
	waiting, err := s.App.AdminHouseCheckCount(c)
	reply(c, gin.H{"checks": list, "waiting": waiting}, err)
}

// adminHomeCheckFile answers a photo of the papers: never kept by the browser.
func (s *Server) adminHomeCheckFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if n, ok := checkFileN(c); ok {
		f, err := s.App.AdminHouseCheckFile(c, adminActor(c), id, n)
		sendFile(c, f, err, "private, no-store", "private, no-store")
	}
}

func (s *Server) decideHomeCheck(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HouseCheckDecision
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideHouseCheck(c, adminActor(c), id, in))
}

func (s *Server) adminHomeLicenses(c *gin.Context) {
	list, err := s.App.AdminHouseLicenses(c, app.AdminHouseLicenseQuery{Todo: c.Query("todo") == "1", Presale: c.Query("of") == "presale", Country: c.Query("country"),
		Q: app.SearchText(c.Query("q"), 60), Offset: offsetOf(c)})
	reply(c, gin.H{"licenses": list}, err)
}

func (s *Server) checkHomeLicense(c *gin.Context) {
	id, ok := idParam(c, "id")
	// Of presale: a home's license to sell (FY58), id the home's
	// Number the one that was looked up
	var in struct {
		On     bool   `json:"on"`
		Of     string `json:"of"`
		Number string `json:"number"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.Of == "presale" {
		reply(c, gin.H{"ok": true}, s.App.CheckHousePresale(c, adminActor(c), id, in.Number, in.On))
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CheckHouseLicense(c, adminActor(c), id, in.Number, in.On))
}
