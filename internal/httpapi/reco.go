package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The plaza's recommendations (docs/PLAZA_RECO_DESIGN.md): the platform's
// interest tags and keywords (§12.6).
func (s *Server) recoRoutes(api, admin *gin.RouterGroup) {
	// the reader's own (§10.3–§10.5, §16.4): "不感兴趣" and taking it back,
	// "为什么推荐这条", the page "推荐设置"
	w := s.limit(s.publicWrites)
	api.POST("/customer/posts/:id/feedback", w, s.postFeedback(true))
	api.DELETE("/customer/posts/:id/feedback", w, s.postFeedback(false))
	api.GET("/posts/:id/why", s.postWhy)
	api.GET("/customer/reco", s.recoMine)
	api.PUT("/customer/reco", w, s.saveRecoMine)
	api.POST("/customer/reco/tags", w, s.recoPick)
	api.DELETE("/customer/reco/tags/:id", w, s.recoDrop("tag"))
	api.DELETE("/customer/reco/words/:id", w, s.recoDrop("kw"))
	api.DELETE("/customer/reco/muted/:id", w, s.recoUnmute)
	api.DELETE("/customer/reco/quiet/:id", w, s.recoUnquiet)
	api.POST("/customer/reco/clear", w, s.recoClear)

	admin.GET("/community/reco/board", s.recoBoard)
	// "推荐规则", "推荐试算", "查一查" (§12.2, §12.3, §12.5)
	admin.GET("/community/reco/rules", s.recoRules)
	admin.PUT("/community/reco/rules", s.saveRecoRules)
	admin.POST("/community/reco/try", s.tryRecoRules)
	admin.GET("/community/reco/readers", s.recoReaders)
	admin.GET("/community/reco/readers/:id", s.recoReader)
	admin.GET("/community/reco/posts/:id", s.recoPost)
	admin.PUT("/community/reco/posts/:id", s.saveRecoPost)
	admin.GET("/community/reco/tags", s.recoTags)
	admin.POST("/community/reco/tags", s.saveRecoTag)
	admin.PUT("/community/reco/tags/:id", s.saveRecoTag)
	admin.POST("/community/reco/tags/:id/merge", s.mergeRecoTag)
	admin.POST("/community/reco/tags/run", s.runRecoTags)
	admin.POST("/community/reco/similar/run", s.runRecoSimilar)
	admin.GET("/community/reco/keywords", s.recoKeywords)
	admin.PUT("/community/reco/keywords/:id", s.setRecoKeyword)
	admin.POST("/community/reco/keywords/:id/merge", s.mergeRecoKeyword)
	admin.POST("/community/reco/grow", s.growRecoTags)
}

func (s *Server) recoTags(c *gin.Context) {
	out, err := s.App.RecoTagsOf(c)
	reply(c, out, err)
}

// runRecoTags works out now what the sweep would within the minute: the
// posts that are out and not yet tagged.
func (s *Server) runRecoTags(c *gin.Context) {
	n, err := s.App.RunPostTags(c)
	if over := s.App.RecoPoolsOver(c); err == nil {
		err = over
	}
	reply(c, gin.H{"tagged": n}, err)
}

// runRecoSimilar counts which posts are alike now rather than within the
// hour (the task post_similar; docs/PLAZA_RECO_DESIGN.md RC81).
func (s *Server) runRecoSimilar(c *gin.Context) {
	n, err := s.App.RunPostSimilar(c)
	if err == nil {
		err = s.App.RecoPoolsOver(c)
	}
	reply(c, gin.H{"counted": n}, err)
}

// growRecoTags has now the look the worker has once a day: whether the
// posts ask for new interest tags (docs/PLAZA_RECO_DESIGN.md §25.11).
func (s *Server) growRecoTags(c *gin.Context) {
	out, err := s.App.RecoGrowNow(c, adminActor(c))
	reply(c, out, err)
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

func (s *Server) recoRules(c *gin.Context) {
	out, err := s.App.RecoRulesOf(c)
	reply(c, out, err)
}

func (s *Server) saveRecoRules(c *gin.Context) {
	var in app.RecoRulesIn
	if !bind(c, &in) {
		return
	}
	in.Was = c.Query("was")
	r, err := s.App.SaveRecoRules(c, adminActor(c), in)
	reply(c, r, err)
}

// tryRecoRules: a first page of "推荐" by the numbers sent, beside the same
// by the rules as saved; nothing is kept of either.
func (s *Server) tryRecoRules(c *gin.Context) {
	var in app.RecoTryIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.TryRecoRules(c, adminActor(c), in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) recoReaders(c *gin.Context) {
	out, err := s.App.RecoReaders(c, c.Query("q"))
	reply(c, gin.H{"items": out}, err)
}

// recoReader: ?plaza= the city whose "推荐" to read as them (none: the one
// they read last).
func (s *Server) recoReader(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.RecoReaderOf(c, adminActor(c), id, queryInt(c, "plaza"), reqLang(c))
	reply(c, out, err)
}

func (s *Server) recoPost(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.RecoPostOf(c, id, reqLang(c))
	reply(c, out, err)
}

func (s *Server) saveRecoPost(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.RecoPostIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SaveRecoPost(c, adminActor(c), id, in, reqLang(c))
	reply(c, out, err)
}

// ---- the reader's own ----

func (s *Server) postFeedback(on bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		// tag: the kind "少看这类内容" is said of (one of the post's; none: its heaviest)
		var in struct {
			Kind string `json:"kind"`
			Tag  int64  `json:"tag"`
		}
		if on && !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.PostFeedback(c, cu.ID, id, in.Kind, in.Tag, on))
	}
}

// postWhy: ?plaza= the city whose "推荐" it is read in; lat, lng where the
// reader is.
func (s *Server) postWhy(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.PostWhyOf(c, s.viewer(c), id, queryInt(c, "plaza"), position(c))
	reply(c, out, err)
}

func (s *Server) recoMine(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.RecoMineOf(c, cu.ID, reqLang(c))
	reply(c, out, err)
}

func (s *Server) saveRecoMine(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var in app.RecoMineIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveRecoMine(c, cu.ID, in, reqLang(c))
	reply(c, out, err)
}

// recoPick: the tags picked; none is "跳过".
func (s *Server) recoPick(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var in struct {
		IDs []int `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RecoPick(c, cu.ID, in.IDs, reqLang(c))
	reply(c, out, err)
}

func (s *Server) recoDrop(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		out, err := s.App.RecoDrop(c, cu.ID, kind, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) recoUnmute(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.RecoUnmute(c, cu.ID, id, reqLang(c))
	reply(c, out, err)
}

func (s *Server) recoUnquiet(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.RecoUnquiet(c, cu.ID, id, reqLang(c))
	reply(c, out, err)
}

func (s *Server) recoClear(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.RecoClear(c, cu.ID, reqLang(c))
	reply(c, out, err)
}
