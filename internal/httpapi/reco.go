package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The plaza's recommendations (docs/PLAZA_RECO_DESIGN.md): the platform's
// interest tags and keywords (§12.6).
func (s *Server) recoRoutes(admin *gin.RouterGroup) {
	admin.GET("/community/reco/board", s.recoBoard)
	admin.GET("/community/reco/tags", s.recoTags)
	admin.POST("/community/reco/tags", s.saveRecoTag)
	admin.PUT("/community/reco/tags/:id", s.saveRecoTag)
	admin.POST("/community/reco/tags/:id/merge", s.mergeRecoTag)
	admin.POST("/community/reco/tags/run", s.runRecoTags)
	admin.GET("/community/reco/keywords", s.recoKeywords)
	admin.PUT("/community/reco/keywords/:id", s.setRecoKeyword)
	admin.POST("/community/reco/keywords/:id/merge", s.mergeRecoKeyword)
}

func (s *Server) recoTags(c *gin.Context) {
	out, err := s.App.RecoTagsOf(c)
	reply(c, out, err)
}

// runRecoTags works out now what the sweep would within the minute: the
// posts that are out and not yet tagged.
func (s *Server) runRecoTags(c *gin.Context) {
	n, err := s.App.RunPostTags(c)
	reply(c, gin.H{"tagged": n}, err)
}

func (s *Server) saveRecoTag(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.RecoTagIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveRecoTag(c, adminActor(c), int(id), in)
	reply(c, out, err)
}

func (s *Server) mergeRecoTag(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Into int `json:"into"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MergeRecoTag(c, adminActor(c), int(id), in.Into))
}

func (s *Server) recoKeywords(c *gin.Context) {
	out, err := s.App.RecoKeywords(c, c.Query("q"), c.Query("state"), int(queryInt(c, "page")))
	reply(c, out, err)
}

func (s *Server) setRecoKeyword(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Off bool `json:"off"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetRecoKeyword(c, adminActor(c), id, in.Off))
}

func (s *Server) mergeRecoKeyword(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Into int64 `json:"into"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MergeRecoKeyword(c, adminActor(c), id, in.Into))
}

// "总览" of "推荐和热度" (docs/PLAZA_RECO_DESIGN.md §12.1): ?country= for one
// country; ?fresh=1 works it out again now.
func (s *Server) recoBoard(c *gin.Context) {
	out, err := s.App.RecoBoardOf(c, c.Query("country"), c.Query("fresh") == "1")
	reply(c, out, err)
}
