package httpapi

// 平台运营接口第四批上③ (docs/OPS_API_DESIGN.md §12): the prices a key
// pushes for the currencies set to 接口推送, and the wrong prices it
// reports. The file is the rates page's (fx…, HL45).

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

func (s *Server) fxOpsRoutes(g *gin.RouterGroup) {
	s.opsHandle(g, "GET", "/fx/currencies", classRead, "fx", "The rates page's currencies, those pushed (feed push) first, with their last price", s.fxOpsCurrencies)
	s.opsHandle(g, "PUT", "/fx/rates", classWrite, "fx",
		"Push a weekday's prices (how much of each currency one US dollar is) of the currencies set to 接口推送; one that jumped too far waits for a person", s.fxOpsPush)
	s.opsHandle(g, "POST", "/fx/corrections", classWrite, "fx",
		"Report a wrong price of a currency on a day: it waits for a person to confirm or throw out", s.fxOpsFix)
	s.opsHandle(g, "GET", "/fx/held", classRead, "fx", "What of this key's pushes and reports waited or waits for a person; status= one state", s.fxOpsHeld)
}

func (s *Server) fxOpsCurrencies(c *gin.Context) {
	l, err := s.App.FxOpsCurrencies(c)
	reply(c, gin.H{"currencies": l}, err)
}

func (s *Server) fxOpsPush(c *gin.Context) {
	var in app.FxPushIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.FxOpsPush(c, opsKeyOf(c), in)
	reply(c, out, err)
}

func (s *Server) fxOpsFix(c *gin.Context) {
	var in app.FxFixIn
	if !bind(c, &in) {
		return
	}
	h, err := s.App.FxOpsFix(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"held": h})
}

func (s *Server) fxOpsHeld(c *gin.Context) {
	l, more, err := s.App.FxOpsHeld(c, opsKeyOf(c), c.Query("status"), int(queryInt(c, "offset")))
	reply(c, gin.H{"held": l, "more": more}, err)
}
