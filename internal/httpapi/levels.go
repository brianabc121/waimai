package httpapi

import (
	"strconv"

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
	admin.GET("/levels/users/:id/records", s.adminLevelRecords)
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
	// version: the one the page read; without it (a script) they are saved
	// over whatever is there
	var in struct {
		levels.Rules
		Version *int `json:"version"`
	}
	if !bind(c, &in) {
		return
	}
	save := func() (*app.LevelRulesView, error) { return s.App.SaveLevelRules(c, adminActor(c), in.Rules) }
	if in.Version != nil {
		save = func() (*app.LevelRulesView, error) {
			return s.App.SaveLevelRulesFrom(c, adminActor(c), in.Rules, *in.Version)
		}
	}
	v, err := save()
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

// adminLevelRecords is the older lines of a customer's record, before the
// line the page has last.
func (s *Server) adminLevelRecords(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	before, err := strconv.ParseInt(c.Query("before"), 10, 64)
	if err != nil || before <= 0 {
		fail(c, app.ErrValidation("before is the id of a line"))
		return
	}
	list, more, err := s.App.LevelRecordsOf(c, id, before)
	reply(c, gin.H{"records": list, "more": more}, err)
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
	in.Key = c.GetHeader("Idempotency-Key")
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

// 用户等级, the customers' routes (§9, §14.4): their own level in broad
// strokes and the ladder. Nothing of how points are earned (DJ41).
func (s *Server) levelRoutes(api *gin.RouterGroup) {
	api.GET("/customer/level", s.myLevel)
	api.GET("/customer/level/ladder", s.levelLadder)
	api.PUT("/customer/level/shown", s.setLevelShown)
	api.POST("/customer/level/seen", s.levelSeen)
	// how a level looks beside a name: anyone may read it, it names nobody
	api.GET("/levels/look", s.levelLook)
}

func (s *Server) levelLook(c *gin.Context) {
	out, err := s.App.LevelLookOf(c)
	reply(c, out, err)
}

func (s *Server) myLevel(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.MyLevelOf(c, cu.ID, c.Query("brief") != "")
	reply(c, out, err)
}

func (s *Server) levelLadder(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.LevelLadderOf(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) setLevelShown(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var in struct {
		Shown bool `json:"shown"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SetLevelShown(c, cu.ID, in.Shown); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.MyLevelOf(c, cu.ID, true)
	reply(c, out, err)
}

func (s *Server) levelSeen(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.LevelCheered(c, cu.ID))
}
