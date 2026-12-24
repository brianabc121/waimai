package httpapi

import (
	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
	"github.com/gin-gonic/gin"
)

// 用户等级, the platform's routes (docs/USER_LEVEL_DESIGN.md §11, §14.4).
// What each thing is worth and each line of a customer's record are only
// here, behind requireAdmin: no customer or store route answers them (DJ41).
func (s *Server) levelAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/levels/rules", s.adminLevelRules)
	admin.PUT("/levels/rules", s.adminSaveLevelRules)
	admin.POST("/levels/try", s.adminTryLevels)
	admin.POST("/levels/run", s.adminRunLevels)
	admin.GET("/levels/users", s.adminLevelUsers)
	admin.GET("/levels/users/:id", s.adminLevelUser)
	admin.POST("/levels/users/:id/adjust", s.adminLevelAdjust)
	admin.POST("/levels/users/:id/freeze", s.adminLevelFreeze)
	admin.POST("/levels/users/:id/suspect-ok", s.adminLevelSuspectOK)
	admin.POST("/levels/users/:id/spam", s.adminLevelSpam)
	admin.POST("/levels/users/:id/top", s.adminLevelTop)
}

func (s *Server) adminLevelRules(c *gin.Context) {
	v, err := s.App.LevelRulesOf(c)
	reply(c, v, err)
}

func (s *Server) adminSaveLevelRules(c *gin.Context) {
	var in levels.Rules
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveLevelRules(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminTryLevels(c *gin.Context) {
	var in levels.Rules
	if !bind(c, &in) {
		return
	}
	v, err := s.App.TryLevels(c, in)
	reply(c, v, err)
}

func (s *Server) adminRunLevels(c *gin.Context) {
	v, err := s.App.LevelRunNow(c, adminActor(c))
	reply(c, v, err)
}

func (s *Server) adminLevelUsers(c *gin.Context) {
	list, err := s.App.LevelUsers(c, c.Query("q"), c.Query("filter"))
	reply(c, gin.H{"users": list}, err)
}

func (s *Server) adminLevelUser(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.LevelUserOf(c, id)
	reply(c, v, err)
}

func (s *Server) adminLevelAdjust(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.LevelAdjustIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdjustLevel(c, adminActor(c), id, in)
	reply(c, v, err)
}

func (s *Server) adminLevelFreeze(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.LevelFreezeIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.FreezeLevel(c, adminActor(c), id, in)
	reply(c, v, err)
}

func (s *Server) adminLevelSuspectOK(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.ClearLevelSuspect(c, adminActor(c), id)
	reply(c, v, err)
}

func (s *Server) adminLevelSpam(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.LevelSpamIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ConfirmLevelSpam(c, adminActor(c), id, in)
	reply(c, v, err)
}

func (s *Server) adminLevelTop(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Yes bool `json:"yes"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ConfirmLevelTop(c, adminActor(c), id, in.Yes)
	reply(c, v, err)
}
