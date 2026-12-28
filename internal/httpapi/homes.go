package httpapi

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋 (internal/app/homes*.go, docs/HOMES_DESIGN.md §15): the channel and
// its homes are open to all; a home's number, asking about it (聊一聊, the
// conversations of listings' pages /customer/deals/:id), keeping and
// reporting one are a customer's; listing homes is a customer's; the tab
// "房屋" of the community is the platform's.

func (s *Server) homesRoutes(api, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/homes/home", s.limit(s.mallLimit), s.homesHome)
	api.GET("/homes/mode", s.limit(s.mallLimit), s.homesMode)
	api.GET("/homes/list", s.limit(s.mallLimit), s.homesList)
	api.GET("/homes/one/:code", s.limit(s.mallLimit), s.homePage)
	api.POST("/homes/one/:code/reveal", w, s.homeReveal)
	api.POST("/homes/one/:code/chat", w, s.homeChat)
	api.PUT("/homes/one/:code/fav", w, s.homeFav)
	api.POST("/homes/one/:code/report", s.limit(s.reportLimit), s.homeReport)

	api.GET("/customer/homes/form", s.homeForm)
	api.GET("/customer/homes", s.myHomes)
	api.GET("/customer/homes/favs", s.myHomeFavs)
	api.POST("/customer/homes", w, s.createHome)
	api.GET("/customer/homes/:code", s.myHome)
	api.PUT("/customer/homes/:code", w, s.editHome)
	api.DELETE("/customer/homes/:code", w, s.deleteHome)
	api.POST("/customer/homes/:code/phase", w, s.homePhase)
	api.POST("/customer/homes/:code/renew", w, s.renewHome)
	// 同时发到动态 (FY29, homes_feed.go)
	api.POST("/customer/homes/:code/feed", w, s.homeToFeed)

	admin.GET("/community/homes", s.adminHomes)
	admin.POST("/community/homes/:id/queue", s.adminHomeQueue)
	admin.GET("/community/homes-rules", s.homesRules)
	admin.PUT("/community/homes-rules", s.saveHomesRules)
	admin.GET("/community/homes-countries", s.homesCountries)
	admin.PUT("/community/homes-countries", s.saveHomesCountry)
	admin.POST("/community/people/:id/house-off", s.houseOffCustomer)
	admin.POST("/community/people/:id/house-on", s.houseOnCustomer)
	s.homesMapRoutes(api, admin)
}

func homeCode(c *gin.Context) string { return strings.ToUpper(c.Param("code")) }

func (s *Server) homesHome(c *gin.Context) {
	out, err := s.App.HousesHomeOf(c, queryInt(c, "plaza"), position(c))
	reply(c, out, err)
}

// homesMode is the channel's mode in a country, for the plaza's bar.
func (s *Server) homesMode(c *gin.Context) {
	mode, err := s.App.HouseModeOf(c, strings.ToUpper(c.Query("country")))
	reply(c, gin.H{"mode": mode}, err)
}

// splitQuery reads a list of words a query gives separated by commas.
func splitQuery(c *gin.Context, name string) []string {
	var out []string
	for _, s := range strings.Split(c.Query(name), ",") {
		if s = strings.TrimSpace(s); s != "" && len(out) < 10 {
			out = append(out, s)
		}
	}
	return out
}

func (s *Server) homesList(c *gin.Context) {
	out, err := s.App.Houses(c, s.houseQuery(c))
	reply(c, out, err)
}

// houseQuery reads the channel's tab, filters, order, the part of the map
// (box=s,w,n,e) and the place distances are from (from=1|2).
func (s *Server) houseQuery(c *gin.Context) app.HouseQuery {
	q := app.HouseQuery{Viewer: s.viewer(c).CustomerID, At: position(c), PlazaID: queryInt(c, "plaza"), Far: c.Query("far") == "1",
		Tab: c.Query("tab"), BizDeal: c.Query("biz_deal"), Kinds: splitQuery(c, "kind"), MinPrice: queryInt(c, "min_price"), MaxPrice: queryInt(c, "max_price"),
		Furnish: c.Query("furnish"), Pets: c.Query("pets") == "1", Cook: c.Query("cook") == "1", Short: c.Query("short") == "1",
		MoveBy: c.Query("move"), Video: c.Query("video") == "1", ForeignOK: c.Query("foreign") == "1", Checked: c.Query("checked") == "1", Q: app.SearchText(c.Query("q"), 60),
		Sort: c.Query("sort"), Offset: offsetOf(c), Ads: c.Query("ads") == "1", Seen: seenQuery(c)}
	for _, b := range splitQuery(c, "beds") {
		if n, err := strconv.Atoi(b); err == nil && n >= 0 && n <= 3 {
			q.Beds = append(q.Beds, n)
		}
	}
	if b := strings.Split(c.Query("box"), ","); len(b) == 4 {
		var box [4]float64
		ok := true
		for i, x := range b {
			v, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			ok = ok && err == nil
			box[i] = v
		}
		if ok {
			q.Box = &box
		}
	}
	if f := queryInt(c, "from"); f == 1 || f == 2 {
		q.From = int(f)
	}
	return q
}

func (s *Server) homePage(c *gin.Context) {
	v := s.viewer(c)
	out, err := s.App.HouseOf(c, homeCode(c), v.CustomerID, position(c), v.Lang)
	reply(c, out, err)
}

func (s *Server) homeReveal(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.RevealHouse(c, cu.ID, homeCode(c))
		reply(c, out, err)
	}
}

func (s *Server) homeChat(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.StartHouseDeal(c, cu.ID, homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) homeFav(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FavHouse(c, cu.ID, homeCode(c), in.On))
}

func (s *Server) homeReport(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.HouseIDOf(c, homeCode(c))
	if err != nil {
		fail(c, err)
		return
	}
	in.Kind, in.ID = "house", id
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID}, in))
}

// ---- the owner ----

func (s *Server) homeForm(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.HouseFormOf(c, cu.ID, position(c))
		reply(c, out, err)
	}
}

func (s *Server) myHomes(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyHouses(c, cu.ID, c.DefaultQuery("tab", "live"))
		reply(c, gin.H{"homes": list}, err)
	}
}

func (s *Server) myHomeFavs(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyHouseFavs(c, cu.ID)
		reply(c, gin.H{"homes": list}, err)
	}
}

func (s *Server) createHome(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateHouse(c, cu.ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) myHome(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MyHouseOf(c, cu.ID, homeCode(c))
		reply(c, out, err)
	}
}

func (s *Server) editHome(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.EditHouse(c, cu.ID, homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) deleteHome(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteHouse(c, cu.ID, homeCode(c)))
	}
}

func (s *Server) homePhase(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HousePhaseIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetHousePhase(c, cu.ID, homeCode(c), in))
}

func (s *Server) homeToFeed(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HouseFeedIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.HouseToFeed(c, app.HouseByCustomer(cu.ID), homeCode(c), in)
	reply(c, out, err)
}

func (s *Server) renewHome(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.RenewHouse(c, cu.ID, homeCode(c)))
	}
}

// ---- the platform ----

func (s *Server) adminHomes(c *gin.Context) {
	list, err := s.App.AdminHouses(c, app.AdminHouseQuery{Status: c.Query("status"), Country: c.Query("country"), Q: app.SearchText(c.Query("q"), 60),
		CustomerID: queryInt(c, "customer"), BranchID: queryInt(c, "store"), Offset: offsetOf(c)})
	reply(c, gin.H{"homes": list}, err)
}

func (s *Server) adminHomeQueue(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	caseID, err := s.App.HouseToQueue(c, adminActor(c), id)
	reply(c, gin.H{"case_id": caseID}, err)
}

func (s *Server) homesRules(c *gin.Context) {
	out, err := s.App.HouseRulesOf(c)
	reply(c, out, err)
}

func (s *Server) saveHomesRules(c *gin.Context) {
	var in app.HouseRules
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveHouseRules(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) homesCountries(c *gin.Context) {
	list, err := s.App.HouseCountries(c)
	reply(c, gin.H{"countries": list}, err)
}

func (s *Server) saveHomesCountry(c *gin.Context) {
	var in app.HouseCountry
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveHouseCountry(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) houseOffCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.MuteIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HouseOffCustomer(c, adminActor(c), id, in))
}

func (s *Server) houseOnCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HouseOnCustomer(c, adminActor(c), id))
}
