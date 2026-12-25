package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 关注 (docs/FOLLOW_DESIGN.md §17.4): following a person and letting go,
// "特别关注", the customer's own lists and another's, taking a follower off,
// and the plaza's page "关注" with its row of faces. Following a store is
// keeping it, as it always was (/customer/favorites/:slug, me.go).

func (s *Server) followRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.PUT("/customer/follows/people/:handle", w, s.followPerson)
	api.DELETE("/customer/follows/people/:handle", w, s.followPerson)
	api.PUT("/customer/follows/people/:handle/star", w, s.starPerson)
	api.PUT("/customer/favorites/:slug/star", w, s.starStore)
	api.GET("/customer/follows", s.myFollows)
	api.DELETE("/customer/fans/:handle", w, s.removeFan)
	api.GET("/people/:handle/follows", s.personFollows)
	api.GET("/plaza/following", s.following)
	api.GET("/plaza/following/strip", s.followingStrip)
	api.POST("/plaza/following/seen", w, s.followingSeen)
}

// followSource is where the button pressed was (GS14): ?source=, or in the
// body of a request that has one.
func followSource(c *gin.Context) string {
	return c.Query("source")
}

func (s *Server) followPerson(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.FollowPerson(c, cu.ID, c.Param("handle"), followSource(c), c.Request.Method == http.MethodPut)
		reply(c, out, err)
	}
}

func (s *Server) starPerson(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true, "starred": in.On}, s.App.StarPerson(c, cu.ID, c.Param("handle"), in.On))
}

func (s *Server) starStore(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true, "starred": in.On}, s.App.StarStore(c, cu.ID, c.Param("slug"), in.On))
}

func followListQuery(c *gin.Context) app.FollowListQuery {
	return app.FollowListQuery{Tab: c.DefaultQuery("tab", "people"), Q: c.Query("q"), Sort: c.Query("sort"), After: c.Query("after")}
}

func (s *Server) myFollows(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MyFollows(c, cu.ID, followListQuery(c))
		reply(c, out, err)
	}
}

func (s *Server) personFollows(c *gin.Context) {
	out, err := s.App.PersonFollows(c, s.viewer(c), c.Param("handle"), followListQuery(c))
	reply(c, out, err)
}

func (s *Server) removeFan(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.RemoveFan(c, cu.ID, c.Param("handle")))
	}
}

// following answers for anyone: one not signed in is told to sign in (GS30).
func (s *Server) following(c *gin.Context) {
	out, err := s.App.Following(c, s.viewer(c), app.FollowingQuery{Filter: c.Query("filter"), Who: c.Query("who"), After: c.Query("after"), At: position(c)})
	reply(c, out, err)
}

func (s *Server) followingStrip(c *gin.Context) {
	out, err := s.App.FollowingStrip(c, s.viewer(c).CustomerID)
	reply(c, out, err)
}

func (s *Server) followingSeen(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.FollowingSeen(c, cu.ID))
	}
}
