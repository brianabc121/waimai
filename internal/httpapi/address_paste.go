package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Reading a pasted message, the second batch (docs/ADDRESS_PASTE_DESIGN.md
// sections 8, 9 and 12): what was changed before saving, "识别得不对", and
// the platform's "粘贴识别" page.

func (s *Server) pasteRoutes(api, auth, admin *gin.RouterGroup) {
	api.POST("/address-parse/:id/saved", s.limit(s.publicWrites), s.addressParseSaved)
	api.POST("/address-parse/:id/report", s.limit(s.publicWrites), s.addressParseReport)
	auth.POST("/merchant/branches/:bid/address-parse/:id/saved", s.deskAddressParseSaved)

	admin.GET("/address-parse", s.adminPasteStats)
	admin.PUT("/address-parse/settings", s.adminSavePasteSettings)
	admin.GET("/address-parse/reports", s.adminPasteReports)
	admin.DELETE("/address-parse/reports/:id", s.adminDeletePasteReport)
	admin.GET("/address-parse/cases", s.adminPasteCases)
	admin.POST("/address-parse/cases", s.adminAddPasteCase)
	admin.DELETE("/address-parse/cases/:id", s.adminDeletePasteCase)
	admin.GET("/address-parse/cases/export", s.adminExportPasteCases)
}

// addressParseSaved: the customer saved the address pasted; the fields they
// changed by hand (and, when they said it was read wrong, what they saved).
func (s *Server) addressParseSaved(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	id, ok := idParam(c, "id")
	var in app.PasteSavedIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PasteSaved(c, cu.ID, id, in))
}

// addressParseReport: "识别得不对", the words kept sealed for 7 days.
func (s *Server) addressParseReport(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	id, ok := idParam(c, "id")
	var in app.PasteReportIn
	if !ok || !bind(c, &in) {
		return
	}
	if !s.pasteLimit.allow(strconv.FormatInt(cu.ID, 10)) {
		fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many pastes, wait a moment"))
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportPaste(c, cu.ID, id, in))
}

// deskAddressParseSaved: the order was placed after a paste; the fields staff
// changed by hand.
func (s *Server) deskAddressParseSaved(c *gin.Context) {
	bid, ok := branchScope(c, pManual)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.PasteSavedIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeskPasteSaved(c, bid, id, in))
}

func (s *Server) adminPasteStats(c *gin.Context) {
	out, err := s.App.AdminPasteStats(c, int(queryInt(c, "days")))
	reply(c, out, err)
}

func (s *Server) adminSavePasteSettings(c *gin.Context) {
	var in app.PasteSettings
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AdminSavePasteSettings(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) adminPasteReports(c *gin.Context) {
	out, err := s.App.AdminPasteReports(c)
	reply(c, gin.H{"items": out}, err)
}

func (s *Server) adminDeletePasteReport(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeletePasteReport(c, adminActor(c), id))
	}
}

func (s *Server) adminPasteCases(c *gin.Context) {
	out, err := s.App.AdminPasteCases(c)
	reply(c, gin.H{"items": out}, err)
}

func (s *Server) adminAddPasteCase(c *gin.Context) {
	var in app.PasteCaseIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AdminAddPasteCase(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) adminDeletePasteCase(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeletePasteCase(c, adminActor(c), id))
	}
}

// adminExportPasteCases: the cases as a test set, for the developers
// (internal/app/testdata).
func (s *Server) adminExportPasteCases(c *gin.Context) {
	out, err := s.App.AdminExportPasteCases(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="paste-cases.json"`)
	c.JSON(200, out)
}
