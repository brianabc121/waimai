package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 社区 → 关注 in the platform's back office (docs/FOLLOW_DESIGN.md §15): the
// rules, followers that look made up, who follows to pester, who is left
// out of "推荐关注", and the numbers.
func (s *Server) followAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/community/follows/rules", s.followRules)
	admin.PUT("/community/follows/rules", s.saveFollowRules)
	admin.POST("/community/follows/scan", s.runFollowScan)
	admin.GET("/community/follows/suspects", s.followSuspects)
	admin.GET("/community/follows/suspects/:id", s.followSuspect)
	admin.POST("/community/follows/suspects/:id/decide", s.decideFollowSuspect)
	admin.POST("/community/follows/suspects/:id/undo", s.undoFollowSuspect)
	admin.GET("/community/follows/reports", s.followReports)
	admin.POST("/community/follows/reports/:id/decide", s.decideFollowReport)
	admin.GET("/community/follows/unsuggested", s.unsuggested)
	admin.PUT("/community/follows/unsuggested", s.setUnsuggested)
	admin.GET("/community/follows/data", s.followData)
	admin.POST("/community/people/:id/follow-stop", s.followStopCustomer)
	admin.POST("/community/people/:id/follow-go", s.followGoCustomer)
}

func (s *Server) followRules(c *gin.Context) {
	out, err := s.App.FollowRulesOf(c)
	reply(c, out, err)
}

func (s *Server) saveFollowRules(c *gin.Context) {
	var in app.FollowRules
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveFollowRules(c, adminActor(c), in)
	reply(c, r, err)
}

// runFollowScan looks for followers that look made up now, not at the
// worker's next turn.
func (s *Server) runFollowScan(c *gin.Context) {
	n, err := s.App.FollowScan(c)
	reply(c, gin.H{"found": n}, err)
}

func (s *Server) followSuspects(c *gin.Context) {
	out, err := s.App.FollowSuspects(c, c.Query("status"))
	reply(c, out, err)
}

func (s *Server) followSuspect(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.FollowSuspectOf(c, adminActor(c), id)
	reply(c, out, err)
}

func (s *Server) decideFollowSuspect(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.SuspectIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideFollowSuspect(c, adminActor(c), id, in))
}

func (s *Server) undoFollowSuspect(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.UndoFollowSuspect(c, adminActor(c), id))
}

func (s *Server) followReports(c *gin.Context) {
	out, err := s.App.FollowReports(c)
	reply(c, gin.H{"rows": out}, err)
}

// decideFollowReport: {days: 0 | 7 | 30, note}.
func (s *Server) decideFollowReport(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.FollowStopIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideFollowReport(c, adminActor(c), id, in))
}

func (s *Server) unsuggested(c *gin.Context) {
	out, err := s.App.UnsuggestedList(c)
	reply(c, gin.H{"rows": out}, err)
}

func (s *Server) setUnsuggested(c *gin.Context) {
	var in app.UnsuggestIn
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetUnsuggested(c, adminActor(c), in))
}

func (s *Server) followData(c *gin.Context) {
	out, err := s.App.FollowDataOf(c)
	reply(c, out, err)
}

func (s *Server) followStopCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.FollowStopIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FollowStopCustomer(c, adminActor(c), id, in))
}

func (s *Server) followGoCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FollowGoCustomer(c, adminActor(c), id))
}
