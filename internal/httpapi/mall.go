package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The marketplace: what customers see, and how the merchant and the platform set it up.

func (s *Server) mallRoutes(api *gin.RouterGroup) {
	api.GET("/mall/home", s.cdnImages, s.mallHome)
	api.GET("/mall/stores", s.limit(s.mallLimit), s.cdnImages, s.mallStores)
	api.GET("/mall/regions", s.mallRegions)
	api.GET("/mall/banners/:token", s.mallBannerImage)
	// a head office brand's page and the outlet switch (docs/CHAIN_DESIGN.md §8.3)
	api.GET("/mall/b/:slug", s.limit(s.mallLimit), s.cdnImages, s.mallBrand)
	api.POST("/mall/b/:slug/carry", s.limit(s.publicWrites), s.mallCarry)
	s.cityRoutes(api)
}

func (s *Server) mallBrand(c *gin.Context) {
	at, ok := spotOf(c)
	if !ok {
		return
	}
	p, err := s.App.MallBrand(c, c.Param("slug"), at, reqLang(c))
	reply(c, p, err)
}

func (s *Server) mallCarry(c *gin.Context) {
	var in app.CarryInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.CarryCart(c, c.Param("slug"), in)
	reply(c, out, err)
}

// spotOf reads ?lat=&lng=: nil when neither is given; false (answered) when
// they are not numbers.
func spotOf(c *gin.Context) (*app.LatLng, bool) {
	if c.Query("lat") == "" && c.Query("lng") == "" {
		return nil, true
	}
	lat, err1 := strconv.ParseFloat(c.Query("lat"), 64)
	lng, err2 := strconv.ParseFloat(c.Query("lng"), 64)
	if err1 != nil || err2 != nil || !latLngOK(lat, lng) { // B31-11
		fail(c, app.ErrValidation("invalid coordinates"))
		return nil, false
	}
	return &app.LatLng{lat, lng}, true
}

func (s *Server) mallHome(c *gin.Context) {
	h, err := s.App.MallHome(c)
	if err == nil {
		err = s.App.LocalizeMallHome(c, h, reqLang(c))
	}
	reply(c, h, err)
}

func (s *Server) mallStores(c *gin.Context) {
	q := app.MallQuery{CountryCode: c.Query("country"), City: c.Query("city"), District: c.Query("district"),
		Category: c.Query("category"), Q: c.Query("q"), Sort: c.Query("sort"), Lang: reqLang(c)}
	q.Q = app.SearchText(q.Q, 60)
	if f := c.Query("filter"); f != "" {
		q.Filters = strings.Split(f, ",")
	}
	at, ok := spotOf(c)
	if !ok {
		return
	}
	q.At = at
	// a browser asks: the places for ads are held (never in the pages
	// for search engines, TG10)
	q.Ads = true
	// Someone logged in also gets the stores they use; anyone else just the list.
	if cu, err := s.customer(c); err == nil {
		q.CustomerID = cu.ID
	}
	l, err := s.App.MallStores(c, q)
	if err == nil && q.Q != "" {
		// the stores that take bookings are a list of their own (/services)
		l.Services, err = s.App.MallServiceCount(c, app.MallServiceQuery{At: q.At, CountryCode: q.CountryCode, City: q.City, Q: q.Q, Lang: q.Lang})
	}
	reply(c, l, err)
}

func (s *Server) mallRegions(c *gin.Context) {
	l, err := s.App.MallRegions(c)
	reply(c, gin.H{"countries": l}, err)
}

func (s *Server) mallBannerImage(c *gin.Context) {
	image, err := s.App.MallBannerImage(c, c.Param("token"))
	sendFile(c, image, err, "public, max-age=31536000, immutable", "public, max-age=86400")
}

// ---- merchant ----

func (s *Server) mallListing(c *gin.Context) {
	if bid, ok := branchScope(c, pMall); ok {
		l, err := s.App.MallListing(c, bid)
		reply(c, l, err)
	}
}

func (s *Server) saveMallListing(c *gin.Context) {
	bid, ok := branchScope(c, pMall)
	var in app.MallListingInput
	if !ok || !bind(c, &in) {
		return
	}
	l, err := s.App.SaveMallListing(c, bid, in)
	reply(c, l, err)
}

// ---- platform ----

func (s *Server) mallAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/mall", s.adminMall)
	admin.PUT("/mall/stores/:id", s.adminHideStore)
	admin.PUT("/mall/categories/:id", s.platformChanged, s.adminSaveMallCategory)
	admin.POST("/mall/banners", s.platformChanged, s.adminSaveBanner)
	admin.PUT("/mall/banners/:id", s.platformChanged, s.adminSaveBanner)
	admin.DELETE("/mall/banners/:id", s.platformChanged, s.adminDeleteBanner)
	admin.POST("/mall/banners/:id/image", s.adminBannerImage)
	admin.DELETE("/mall/banners/:id/image", s.adminBannerImage)
}

func (s *Server) adminMall(c *gin.Context) {
	m, err := s.App.AdminMall(c)
	reply(c, m, err)
}

func (s *Server) adminHideStore(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Hidden bool `json:"hidden"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminHideStore(c, adminActor(c), id, in.Hidden))
}

func (s *Server) adminSaveMallCategory(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.MallCategoryInput
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminSaveMallCategory(c, adminActor(c), id, in))
}

func (s *Server) adminSaveBanner(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.MallBannerInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.AdminSaveBanner(c, adminActor(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) adminDeleteBanner(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteBanner(c, adminActor(c), id))
	}
}

// adminBannerImage takes the picture as the raw request body; DELETE removes it.
func (s *Server) adminBannerImage(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var image *app.Upload
	if c.Request.Method == http.MethodPost {
		body, ok := pictureBody(c, uploadActor(c, "admin"))
		if !ok {
			return
		}
		image = &body
	}
	reply(c, gin.H{"ok": true}, s.App.AdminSetBannerImage(c, adminActor(c), id, image))
}
