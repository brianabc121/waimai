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

func (s *Server) followRoutes(api, auth, admin *gin.RouterGroup) {
	// the store's followers (§14): for whoever may see its posts (GS79)
	auth.GET("/merchant/branches/:bid/fans", s.storeFans)
	auth.POST("/merchant/branches/:bid/fans/seen", s.storeFansSeen)
	// the store's gift to new followers (GS77): read with the followers, set
	// by whoever may set its promotions (GS79)
	auth.GET("/merchant/branches/:bid/follow-gift", s.followGift)
	auth.PUT("/merchant/branches/:bid/follow-gift", s.saveFollowGift)

	// the platform's: the notices and pushes of following sent now, not at
	// the worker's next turn (§12)
	admin.POST("/community/follows/sweep", s.runFollowSweep)
	s.followAdminRoutes(admin)

	w := s.limit(s.publicWrites)
	api.PUT("/customer/follows/people/:handle", w, s.followPerson)
	api.DELETE("/customer/follows/people/:handle", w, s.followPerson)
	api.PUT("/customer/follows/people/:handle/star", w, s.starPerson)
	api.PUT("/customer/favorites/:slug/star", w, s.starStore)
	api.GET("/customer/follows", s.myFollows)
	api.DELETE("/customer/fans/:handle", w, s.removeFan)
	api.GET("/people/:handle/follows", s.personFollows)
	api.GET("/plaza/following", s.cdnImages, s.following)
	api.GET("/plaza/following/strip", s.followingStrip)
	api.POST("/plaza/following/seen", w, s.followingSeen)
	// whom to follow (§11) and the accounts a search finds (GS47): for anyone
	api.GET("/plaza/following/suggest", s.followSuggest)
	api.POST("/customer/follows/suggest/skip", w, s.followSuggestSkip)
	api.GET("/plaza/accounts", s.followSearch)
}

// storeFans: ?brand= one of the store's brands, ?q= a name, ?offset=.
func (s *Server) storeFans(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	out, err := s.App.StoreFans(c, bid, queryInt(c, "brand"), myBrands(c, bid), c.Query("q"), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) storeFansSeen(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		reply(c, gin.H{"ok": true}, s.App.StoreFansSeen(c, bid, queryInt(c, "brand"), myBrands(c, bid)))
	}
}

// pFollowGift is who may read the gift to new followers: whoever sees the
// followers or sets the promotions.
var pFollowGift = need(app.PermPostWrite, app.PermPromo)

// followGift: ?brand= one of the store's brands.
func (s *Server) followGift(c *gin.Context) {
	if bid, brand, ok := s.brandScope(c, pFollowGift, queryInt(c, "brand")); ok {
		g, err := s.App.FollowGiftOf(c, bid, brand)
		reply(c, g, err)
	}
}

func (s *Server) saveFollowGift(c *gin.Context) {
	var in app.FollowGiftIn
	if !bind(c, &in) {
		return
	}
	bid, brand, ok := s.brandScope(c, pPromo, in.BrandID)
	if !ok {
		return
	}
	in.BrandID = brand
	if err := s.App.SaveFollowGift(c, bid, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	g, err := s.App.FollowGiftOf(c, bid, brand)
	reply(c, g, err)
}

func (s *Server) runFollowSweep(c *gin.Context) {
	n, err := s.App.FollowSweep(c)
	reply(c, gin.H{"sent": n}, err)
}

// followSuggest: ?plaza= the city read, ?round= which five ("换一批").
func (s *Server) followSuggest(c *gin.Context) {
	out, err := s.App.FollowSuggest(c, s.viewer(c), queryInt(c, "plaza"), int(queryInt(c, "round")))
	reply(c, out, err)
}

func (s *Server) followSuggestSkip(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FollowSuggestSkip(c, cu.ID, in.Kind, in.ID))
}

func (s *Server) followSearch(c *gin.Context) {
	out, err := s.App.FollowSearch(c, s.viewer(c), c.Query("q"))
	reply(c, out, err)
}

// followSource is where the button pressed was (GS14): ?source=, or in the
// body of a request that has one. On a post, ?post= names it: a follow from
// a post counts for its heat (docs/PLAZA_RECO_DESIGN.md §7.1).
func followSource(c *gin.Context) string {
	s := c.Query("source")
	if post := c.Query("post"); s == "post" && post != "" {
		s += ":" + post
	}
	return s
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
	return app.FollowListQuery{Tab: c.DefaultQuery("tab", "people"), Q: c.Query("q"), Sort: c.Query("sort"), After: c.Query("after"),
		Gone: int(min(queryInt(c, "gone"), 10000))}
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
	out, err := s.App.Following(c, s.viewer(c), app.FollowingQuery{Filter: c.Query("filter"), Who: c.Query("who"), After: c.Query("after"), At: position(c),
		NoNotes: c.Query("notes") == "0"})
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
