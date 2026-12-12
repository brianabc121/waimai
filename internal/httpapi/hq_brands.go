package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's brands, outlets and members (docs/CHAIN_DESIGN.md §8.1,
// §9.1, §24.11).
func (s *Server) hqBrandRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/brands", s.withHQ(app.PermHQBrands, s.hqBrands))
	auth.POST("/hq/:mid/brands", s.withHQ(app.PermHQBrands, s.hqSaveBrand))
	auth.PUT("/hq/:mid/brands/:id", s.withHQ(app.PermHQBrands, s.hqSaveBrand))
	auth.GET("/hq/:mid/brands/:id/preview", s.withHQ(app.PermHQBrands, s.hqOutletPreview))
	auth.POST("/hq/:mid/brands/:id/outlets", s.withHQ(app.PermHQBrands, s.hqOpenOutlet))
	auth.PUT("/hq/:mid/brands/:id/outlets/:bid", s.withHQ(app.PermHQBrands, s.hqSaveOutlet))
	auth.GET("/hq/:mid/members", s.withHQ(app.PermHQBrands, s.hqMembers))
}

func (s *Server) hqBrands(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQBrandsOf(c, sc)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqSaveBrand(c *gin.Context, sc *app.HQScope) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.ChainBrandInput
	if !bind(c, &in) {
		return
	}
	if id != 0 {
		in.FromBrandID = 0
	}
	id, err := s.App.SaveChainBrand(c, sc, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) hqOutletPreview(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.OutletPreviewOf(c, sc, id, queryInt(c, "branch_id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqOpenOutlet(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OutletInput
	if !bind(c, &in) {
		return
	}
	bid, err := s.App.OpenChainOutlet(c, sc, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"brand_id": bid})
}

func (s *Server) hqSaveOutlet(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	var in app.OutletInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveChainOutlet(c, sc, id, bid, in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) hqMembers(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQMembersOf(c, sc, app.HQMemberFilter{ChainBrandID: queryInt(c, "brand_id"),
		UsualStore: queryInt(c, "usual"), LastStore: queryInt(c, "last"), Q: c.Query("q"), Page: queryPage(c)})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}
