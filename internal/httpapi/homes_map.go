package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋 on a map and by its buildings (internal/app/homes_map.go,
// docs/HOMES_DESIGN.md FY8, FY75–FY78): the map and a building's page are
// open to all; the places one often goes are a customer's own; the
// buildings' names and merging them are the platform's.

func (s *Server) homesMapRoutes(api, admin *gin.RouterGroup) {
	api.GET("/homes/map", s.limit(s.mallLimit), s.homesMap)
	api.GET("/homes/buildings/:code", s.limit(s.mallLimit), s.homeBuilding)
	api.GET("/homes/buildings/:code/homes", s.limit(s.mallLimit), s.homeBuildingHomes)

	api.GET("/customer/homes/places", s.housePlaces)
	api.PUT("/customer/homes/places/:slot", s.limit(s.publicWrites), s.saveHousePlace)
	api.DELETE("/customer/homes/places/:slot", s.dropHousePlace)

	admin.GET("/community/homes-buildings", s.adminHouseBuildings)
	admin.PUT("/community/homes-buildings/:id", s.saveHouseBuilding)
	admin.POST("/community/homes-buildings/:id/merge", s.mergeHouseBuilding)
}

func (s *Server) homesMap(c *gin.Context) {
	out, err := s.App.HousesOnMap(c, s.houseQuery(c))
	reply(c, out, err)
}

func (s *Server) homeBuilding(c *gin.Context) {
	v := s.viewer(c)
	out, err := s.App.HouseBuildingOf(c, c.Param("code"), v.CustomerID, v.Lang)
	reply(c, out, err)
}

func (s *Server) homeBuildingHomes(c *gin.Context) {
	list, more, err := s.App.HouseBuildingHomes(c, c.Param("code"), s.viewer(c).CustomerID, c.Query("deal"), offsetOf(c))
	reply(c, gin.H{"homes": list, "more": more}, err)
}

func (s *Server) housePlaces(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.HousePlaces(c, cu.ID)
		reply(c, gin.H{"places": list}, err)
	}
}

func (s *Server) saveHousePlace(c *gin.Context) {
	slot, ok := idParam(c, "slot")
	var in app.HousePlaceIn
	if !ok || !bind(c, &in) {
		return
	}
	if cu, ok := s.me(c); ok {
		out, err := s.App.SaveHousePlace(c, cu.ID, int(slot), in)
		reply(c, out, err)
	}
}

func (s *Server) dropHousePlace(c *gin.Context) {
	slot, ok := idParam(c, "slot")
	if !ok {
		return
	}
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DropHousePlace(c, cu.ID, int(slot)))
	}
}

func (s *Server) adminHouseBuildings(c *gin.Context) {
	list, more, err := s.App.AdminHouseBuildings(c, app.SearchText(c.Query("q"), 80), c.Query("country"), c.Query("merged") == "1", offsetOf(c))
	reply(c, gin.H{"buildings": list, "more": more}, err)
}

func (s *Server) saveHouseBuilding(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HouseBuildingIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveHouseBuilding(c, adminActor(c), id, in))
}

func (s *Server) mergeHouseBuilding(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Into int64 `json:"into"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MergeHouseBuilding(c, adminActor(c), id, in.Into))
}
