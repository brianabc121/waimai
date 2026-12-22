package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家评分 (docs/RATING_DESIGN.md): the platform's rules of a store's score
// and the stores' scores under them, on /admin/ratings.

func (s *Server) ratingRoutes(admin *gin.RouterGroup) {
	admin.GET("/rating-rules", s.adminRatingRules)
	admin.PUT("/rating-rules", s.adminSaveRatingRules)
	admin.GET("/rating-stores", s.adminRatingStores)
}

func (s *Server) adminRatingRules(c *gin.Context) {
	v, err := s.App.AdminRatingRules(c)
	reply(c, v, err)
}

func (s *Server) adminSaveRatingRules(c *gin.Context) {
	var in app.RatingRules
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminSaveRatingRules(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminRatingStores(c *gin.Context) {
	l, err := s.App.AdminRatingStores(c, app.RatingStoreFilter{Q: c.Query("q"), Show: c.Query("show"), Page: queryPage(c)})
	reply(c, l, err)
}
