package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 汇率页 (internal/app/fx_*.go, docs/EXCHANGE_RATE_DESIGN.md §11.3, §12):
// the pages' three answers are open to all and cached 10 minutes, by a CDN
// too when the page asked with its country and language (else they depend
// on the visit's own); the tab “系统 → 汇率” is the platform's.

func (s *Server) fxRoutes(api, admin *gin.RouterGroup) {
	api.GET("/rates/board", s.limit(s.mallLimit), s.fxBoard)
	api.GET("/rates/history", s.limit(s.mallLimit), s.fxHistory)
	api.GET("/rates/currencies", s.limit(s.mallLimit), s.fxCurrencies)

	admin.GET("/fx/status", s.fxAdminStatus)
	admin.POST("/fx/fetch", s.fxAdminFetch)
	admin.GET("/fx/held", s.fxAdminHeld)
	admin.GET("/fx/held/:id/providers", s.fxAdminHeldProviders)
	admin.POST("/fx/held/:id/confirm", s.fxAdminDecide(true))
	admin.POST("/fx/held/:id/discard", s.fxAdminDecide(false))
	admin.GET("/fx/fetches", s.fxAdminFetches)
	admin.GET("/fx/currencies", s.fxAdminCurrencies)
	admin.PUT("/fx/currencies/:code", s.fxAdminSaveCurrency)
	admin.GET("/fx/countries", s.fxAdminCountries)
	admin.PUT("/fx/countries/:cc", s.fxAdminSaveCountry)
}

// fxCacheHeader lets a CDN keep the answer when the address says all it
// depends on; else only the visitor's browser does.
func fxCacheHeader(c *gin.Context, byAddress bool) {
	if byAddress && app.IsLang(c.Query("lang")) {
		c.Header("Cache-Control", "public, max-age=600")
		return
	}
	c.Header("Cache-Control", "private, max-age=600")
	c.Header("Vary", "Cookie, Accept-Language")
}

func (s *Server) fxBoard(c *gin.Context) {
	in := app.FxBoardIn{Country: c.Query("country"), Plaza: queryInt(c, "plaza"), List: c.Query("list"), Lang: reqLang(c)}
	if strings.TrimSpace(in.Country) == "" && in.Plaza <= 0 {
		in.IPCountry = s.callCountry(c)
	}
	out, err := s.App.FxBoardOf(c, in)
	if err == nil {
		fxCacheHeader(c, out.From == "asked")
	}
	reply(c, out, err)
}

func (s *Server) fxHistory(c *gin.Context) {
	out, err := s.App.FxHistoryOf(c, c.Query("base"), c.Query("quote"), c.Query("range"), reqLang(c))
	if err == nil {
		fxCacheHeader(c, true)
	}
	reply(c, out, err)
}

func (s *Server) fxCurrencies(c *gin.Context) {
	out, err := s.App.FxCurrencyList(c, reqLang(c))
	if err != nil {
		reply(c, nil, err)
		return
	}
	countries, err := s.App.FxCountryOptions(c)
	if err == nil {
		fxCacheHeader(c, true)
	}
	reply(c, gin.H{"currencies": out, "countries": countries}, err)
}

func (s *Server) fxAdminStatus(c *gin.Context) {
	out, err := s.App.FxAdminStatus(c)
	reply(c, out, err)
}

func (s *Server) fxAdminFetch(c *gin.Context) {
	out, err := s.App.FxFetchNow(c, adminActor(c))
	reply(c, out, err)
}

func (s *Server) fxAdminHeld(c *gin.Context) {
	out, err := s.App.FxHeldList(c)
	reply(c, gin.H{"held": out}, err)
}

func (s *Server) fxAdminHeldProviders(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.FxHeldProviders(c, id)
	reply(c, gin.H{"providers": out}, err)
}

func (s *Server) fxAdminDecide(confirm bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.FxDecideHeld(c, adminActor(c), id, confirm))
	}
}

func (s *Server) fxAdminFetches(c *gin.Context) {
	out, err := s.App.FxFetches(c, int(queryInt(c, "limit")), offsetOf(c))
	reply(c, gin.H{"fetches": out}, err)
}

func (s *Server) fxAdminCurrencies(c *gin.Context) {
	out, err := s.App.FxCurrencySettings(c)
	reply(c, gin.H{"currencies": out}, err)
}

func (s *Server) fxAdminSaveCurrency(c *gin.Context) {
	var in app.FxCurrencySet
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FxSaveCurrency(c, adminActor(c), c.Param("code"), in))
}

func (s *Server) fxAdminCountries(c *gin.Context) {
	out, err := s.App.FxCountries(c)
	reply(c, gin.H{"countries": out, "banks": app.FxBankOptions()}, err)
}

func (s *Server) fxAdminSaveCountry(c *gin.Context) {
	var in app.FxCountryIn
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FxSaveCountry(c, adminActor(c), c.Param("cc"), in))
}
