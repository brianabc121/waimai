package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The chain's one wallet (docs/CHAIN_DESIGN.md §9.2, §24.17).
func (s *Server) hqWalletRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/wallet", s.withHQ(app.PermHQWallet, s.hqWallet))
	auth.POST("/hq/:mid/wallet", s.withHQ(app.PermHQWallet, s.hqSetWallet))
}

func (s *Server) hqWallet(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQWalletOf(c, sc)
	reply(c, out, err)
}

func (s *Server) hqSetWallet(c *gin.Context, sc *app.HQScope) {
	var in struct {
		Currency string `json:"currency"`
		Mode     string `json:"mode"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQSetWallet(c, sc, currentUser(c), in.Currency, in.Mode, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}
