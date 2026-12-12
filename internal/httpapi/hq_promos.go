package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's promotions (docs/CHAIN_DESIGN.md §10.1, §24.15).
func (s *Server) hqPromoRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/promotions", s.withHQ(app.PermHQPromos, s.hqPromotions))
	auth.POST("/hq/:mid/promotions", s.withHQ(app.PermHQPromos, s.hqSavePromotion))
	auth.PUT("/hq/:mid/promotions/:id", s.withHQ(app.PermHQPromos, s.hqSavePromotion))
	auth.POST("/hq/:mid/promotions/:id/status", s.withHQ(app.PermHQPromos, s.hqPromotionStatus))
	auth.PUT("/hq/:mid/promotion-settings", s.withHQ(app.PermHQPromos, s.hqPromoSettings))
	// the head office's coupons (docs/CHAIN_DESIGN.md §10.2, §24.16)
	auth.GET("/hq/:mid/coupons", s.withHQ(app.PermHQPromos, s.hqCoupons))
	auth.POST("/hq/:mid/coupons", s.withHQ(app.PermHQPromos, s.hqSaveCoupon))
	auth.PUT("/hq/:mid/coupons/:id", s.withHQ(app.PermHQPromos, s.hqSaveCoupon))
	auth.POST("/hq/:mid/coupons/:id/status", s.withHQ(app.PermHQPromos, s.hqCouponStatus))
}

func (s *Server) hqPromotions(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQPromotions(c, sc)
	reply(c, out, err)
}

func (s *Server) hqSavePromotion(c *gin.Context, sc *app.HQScope) {
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.HQPromotionInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.HQSavePromotion(c, sc, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqPromotionStatus(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.HQSetPromotionStatus(c, sc, currentUser(c), id, in.Status)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) hqPromoSettings(c *gin.Context, sc *app.HQScope) {
	var in app.HQPromoSettings
	if !bind(c, &in) {
		return
	}
	paused, err := s.App.HQSavePromoSettings(c, sc, currentUser(c), in)
	reply(c, gin.H{"paused": paused}, err)
}

func (s *Server) hqCoupons(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQCouponsOf(c, sc)
	reply(c, out, err)
}

func (s *Server) hqSaveCoupon(c *gin.Context, sc *app.HQScope) {
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.HQCouponInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.HQSaveCoupon(c, sc, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqCouponStatus(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.HQSetCouponStatus(c, sc, currentUser(c), id, in.Status)
	reply(c, gin.H{"ok": true}, err)
}
