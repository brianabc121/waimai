package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The heat of posts in the plaza (docs/PLAZA_RECO_DESIGN.md §7, §16; the
// pages are docs/PLAZA_HEAT_DESIGN.md's): the platform's rules, their
// "试算", the posts with a heat and what the platform does to how far one is
// read; the writer's own.
func (s *Server) heatRoutes(api, admin *gin.RouterGroup) {
	api.GET("/customer/community/heat", s.myHeat)

	admin.GET("/community/heat/rules", s.heatRules)
	admin.PUT("/community/heat/rules", s.saveHeatRules)
	admin.POST("/community/heat/try", s.tryHeatRules)
	admin.POST("/community/heat/run", s.runHeat)
	admin.GET("/community/heat/posts", s.heatPosts)
	admin.GET("/community/heat/posts/:id", s.heatPost)
	admin.POST("/community/heat/posts/:id/reach", s.setPostReach)
}

func (s *Server) myHeat(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.MyHeatOf(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) heatRules(c *gin.Context) {
	out, err := s.App.HeatRulesOf(c)
	reply(c, out, err)
}

func (s *Server) saveHeatRules(c *gin.Context) {
	var in app.HeatRules
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveHeatRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) tryHeatRules(c *gin.Context) {
	var in app.HeatRules
	if !bind(c, &in) {
		return
	}
	out, err := s.App.TryHeatRules(c, in)
	reply(c, out, err)
}

// runHeat works the heat out now, as the worker does every five minutes:
// for the platform after it changed the rules. Where the tiers start today
// is worked out first when the night has not yet done it (a new server).
func (s *Server) runHeat(c *gin.Context) {
	night, err := s.App.RunHeatNight(c)
	if err != nil {
		reply(c, nil, err)
		return
	}
	n, err := s.App.RunPostHeat(c)
	if err == nil {
		err = s.App.RecoPoolsOver(c)
	}
	reply(c, gin.H{"changed": n, "night": night}, err)
}

func (s *Server) heatPosts(c *gin.Context) {
	out, err := s.App.HeatPosts(c, app.HeatPostQuery{Country: strings.ToUpper(strings.TrimSpace(c.Query("country"))),
		Tier: int(queryInt(c, "tier")), State: c.Query("state"), Page: queryPage(c)})
	reply(c, out, err)
}

func (s *Server) heatPost(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.HeatPostOf(c, id)
	reply(c, out, err)
}

// setPostReach is the platform's hand on how far one post is read (§9.3):
// 放行, 不放, 跟着热度走, 只在本城, 推远, 认定刷热度.
func (s *Server) setPostReach(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.ReachIn
	if !ok || !bind(c, &in) {
		return
	}
	if err := s.App.SetPostReach(c, adminActor(c), id, in); err != nil {
		reply(c, nil, err)
		return
	}
	out, err := s.App.HeatPostOf(c, id)
	reply(c, out, err)
}
