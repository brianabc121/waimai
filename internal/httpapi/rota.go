package httpapi

import (
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// The rota (docs/STAFF_REQUEST_DESIGN.md §6.2): the back office's sheet,
// and the people's own week on the workbench.

var pRota = need(app.PermRotaManage)

func (s *Server) rotaRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid/rota"
	auth.GET(b, s.withBranch(pRota, func(c *gin.Context, bid int64) {
		v, err := s.App.RotaWeekOf(c, currentUser(c), bid, c.Query("week"), reqLang(c), time.Now())
		answer(c, v, err)
	}))
	auth.PUT(b+"/cell", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		var in app.RotaCellInput
		if !bind(c, &in) {
			return
		}
		answer(c, gin.H{"ok": true}, s.App.SetRotaCell(c, currentUser(c), bid, in))
	}))
	auth.POST(b+"/shifts/:id/:action", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		var in struct {
			Who string `json:"who"`
		}
		if !bind(c, &in) {
			return
		}
		answer(c, gin.H{"ok": true}, s.App.RotaShiftAct(c, currentUser(c), bid, id, c.Param("action"), in.Who))
	}))
	auth.POST(b+"/week/:action", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		var in struct {
			Week string `json:"week"`
		}
		if !bind(c, &in) {
			return
		}
		answer(c, gin.H{"ok": true}, s.App.RotaWeekAct(c, currentUser(c), bid, in.Week, c.Param("action")))
	}))
	auth.POST(b+"/publish", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		var in struct {
			Week string `json:"week"`
		}
		if !bind(c, &in) {
			return
		}
		n, err := s.App.PublishRota(c, currentUser(c), bid, in.Week, time.Now())
		answer(c, gin.H{"sent": n}, err)
	}))
	auth.GET(b+"/template", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		v, err := s.App.RotaTemplateOf(c, bid)
		answer(c, v, err)
	}))
	auth.PUT(b+"/template/cell", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		var in app.RotaTemplateCellInput
		if !bind(c, &in) {
			return
		}
		answer(c, gin.H{"ok": true}, s.App.SetRotaTemplateCell(c, currentUser(c), bid, in))
	}))
	auth.PUT(b+"/mins", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		var in struct {
			Mins []app.RotaMin `json:"mins"`
		}
		if !bind(c, &in) {
			return
		}
		v, err := s.App.SaveRotaMins(c, currentUser(c), bid, in.Mins)
		answer(c, gin.H{"mins": v}, err)
	}))
	auth.PUT(b+"/settings", s.withBranch(pRota, func(c *gin.Context, bid int64) {
		var in struct {
			HoursMax int  `json:"hours_max"`
			Grace    *int `json:"grace"`
		}
		if !bind(c, &in) {
			return
		}
		answer(c, gin.H{"ok": true}, s.App.SaveRotaSettings(c, currentUser(c), bid, in.HoursMax, in.Grace))
	}))

	// the person's own week, as published
	auth.GET("/work/rota", func(c *gin.Context) {
		bid, ok := branchQuery(c)
		if !ok {
			return
		}
		v, err := s.App.MyRotaOf(c, currentUser(c), bid, c.Query("week"), reqLang(c), time.Now())
		answer(c, v, err)
	})
}
