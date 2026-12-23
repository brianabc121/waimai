package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store page's templates (docs/STORE_THEME_DESIGN.md §11): the owner's
// look of each channel, for the store or ?brand= one of its brands.

// themeScope: the store's look, or ?brand= a brand's, is its own to who
// works on that brand; the store's own is the main brand's (brands that
// chose none follow it). Only the permission was asked, and someone who
// works on one brand published another's (review 21f1e0c B31+B32-5).
func (s *Server) themeScope(c *gin.Context) (int64, bool) {
	bid, ok := branchScope(c, pDesign)
	if !ok || !s.mayUseBrand(c, bid, queryInt(c, "brand")) {
		return 0, false
	}
	return bid, true
}

func (s *Server) listStoreThemes(c *gin.Context) {
	bid, ok := s.themeScope(c)
	if !ok {
		return
	}
	list, err := s.App.StoreThemes(c, bid, queryInt(c, "brand"))
	if err != nil {
		fail(c, err)
		return
	}
	// the templates there are, with how many stores show each (the market)
	market, err := s.App.ThemeMarket(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// the owner's 抢先用新模板 and the templates waiting for review (§17.14)
	vol, err := s.App.ThemeVolunteer(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"channels": list, "themes": market, "volunteer": vol})
}

// setThemeVolunteer turns the store's 抢先用新模板 on or off.
func (s *Server) setThemeVolunteer(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SetThemeVolunteer(c, bid, currentUser(c).ID, in.On); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"on": in.On})
}

func (s *Server) saveThemeDraft(c *gin.Context) {
	bid, ok := s.themeScope(c)
	if !ok {
		return
	}
	var in app.ThemeLook
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveThemeDraft(c, bid, queryInt(c, "brand"), c.Param("channel"), in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeAction publishes or discards one channel's draft; check and preview
// take a look (the one being worked on): the check before publishing, and a
// link to look at it for an hour.
func (s *Server) themeAction(c *gin.Context) {
	bid, ok := s.themeScope(c)
	if !ok {
		return
	}
	brand, channel := queryInt(c, "brand"), c.Param("channel")
	switch c.Param("action") {
	case "check", "preview":
		var in app.ThemeLook
		if !bind(c, &in) {
			return
		}
		var out any
		var err error
		if c.Param("action") == "check" {
			out, err = s.App.CheckTheme(c, bid, brand, channel, in)
		} else {
			out, err = s.App.PreviewTheme(c, bid, brand, channel, in, staffActor(c))
		}
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, out)
		return
	}
	var err error
	switch c.Param("action") {
	case "publish":
		err = s.App.PublishTheme(c, bid, brand, channel, staffActor(c))
	case "discard":
		err = s.App.DiscardThemeDraft(c, bid, brand, channel)
	default:
		err = app.ErrNotFound
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeHistory are the looks published on a channel before, the live one first.
func (s *Server) themeHistory(c *gin.Context) {
	bid, ok := s.themeScope(c)
	if !ok {
		return
	}
	list, err := s.App.ThemeHistory(c, bid, queryInt(c, "brand"), c.Param("channel"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"history": list})
}

// restoreTheme goes back to a look published before.
func (s *Server) restoreTheme(c *gin.Context) {
	bid, ok := s.themeScope(c)
	if !ok {
		return
	}
	hid, ok := idParam(c, "hid")
	if !ok {
		return
	}
	if err := s.App.RestoreTheme(c, bid, queryInt(c, "brand"), c.Param("channel"), hid, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeFit is what the store has that templates are made for ("适合你吗").
func (s *Server) themeFit(c *gin.Context) {
	bid, ok := s.themeScope(c)
	if !ok {
		return
	}
	fit, err := s.App.ThemeFitOf(c, bid, queryInt(c, "brand"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, fit)
}

// saveStorePictures changes the store's picture and cover, which belong to
// the store, not to a template (Q5): whoever looks after its page or its
// settings.
func (s *Server) saveStorePictures(c *gin.Context) {
	bid, ok := branchScope(c, pPictures)
	if !ok {
		return
	}
	var in app.StorePictures
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveStorePictures(c, bid, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

// ---- the platform's review (docs/STORE_THEME_DESIGN.md §8.5, §8.6, §10) ----

func (s *Server) themeAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/themes", s.adminThemes)
	admin.GET("/themes/:key", s.adminTheme)
	admin.POST("/themes/:key/versions/:version/report", s.adminThemeReport)
	admin.GET("/themes/:key/versions/:version/shot", s.adminThemeShot)
	admin.POST("/themes/:key/versions/:version/review", s.adminReviewTheme)
	admin.GET("/themes/:key/stores", s.adminThemeStores)
	admin.POST("/themes/:key/trial", s.adminTrialTheme)
	admin.DELETE("/themes/:key/trial/:bid", s.adminEndTrial)
	admin.POST("/themes/:key/presets", s.adminAddThemePreset)
	admin.POST("/themes/:key/presets/check", s.adminCheckThemePreset)
	admin.PUT("/themes/:key/presets/:preset", s.adminSetThemePreset)
	admin.POST("/themes/:key/:action", s.adminThemeAction)
	admin.POST("/theme-alerts/:id/read", s.adminReadThemeAlert)
}

// ---- the platform's colour schemes (docs/STORE_THEME_DESIGN.md §10, §17.15) ----

// themePresetNames are the names of the colour schemes the platform added,
// for any page that shows a look's scheme.
func (s *Server) themePresetNames(c *gin.Context) {
	c.JSON(200, gin.H{"presets": app.ThemePresetNames()})
}

func (s *Server) adminCheckThemePreset(c *gin.Context) {
	var in app.ThemePresetInput
	if !bind(c, &in) {
		return
	}
	pairs, err := app.AdminCheckThemePreset(c.Param("key"), in.Tokens)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"pairs": pairs})
}

func (s *Server) adminAddThemePreset(c *gin.Context) {
	var in app.ThemePresetInput
	if !bind(c, &in) {
		return
	}
	p, err := s.App.AdminAddThemePreset(c, adminActor(c), c.Param("key"), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, p)
}

func (s *Server) adminSetThemePreset(c *gin.Context) {
	var in app.ThemePresetInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.AdminSetThemePreset(c, adminActor(c), c.Param("key"), c.Param("preset"), in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeBeacon takes what a store page's shell tells of its template
// (docs/STORE_THEME_DESIGN.md §9): counts only, nothing on the guest. What
// makes no sense is left out quietly; the page does not wait for it.
func (s *Server) themeBeacon(c *gin.Context) {
	var b app.ThemeBeacon
	if err := json.NewDecoder(io.LimitReader(c.Request.Body, 8<<10)).Decode(&b); err != nil {
		fail(c, app.ErrValidation("the counts cannot be read"))
		return
	}
	s.ThemeStats.NoteFrom(b, c.ClientIP())
	c.Status(http.StatusNoContent)
}

func (s *Server) adminReadThemeAlert(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.ReadThemeAlert(c, adminActor(c), id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) adminThemes(c *gin.Context) {
	list, err := s.App.AdminThemes(c)
	if err != nil {
		fail(c, err)
		return
	}
	alerts, err := s.App.AdminThemeAlerts(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"themes": list, "checks": app.ThemeReviewChecks, "trial_days": app.ThemeTrialDays, "alerts": alerts})
}

func (s *Server) adminTheme(c *gin.Context) {
	d, err := s.App.AdminTheme(c, c.Param("key"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, d)
}

// adminThemeReport takes the report's zip as the raw request body: the
// artifact CI keeps (theme-report), or make theme-check's folder zipped.
func (s *Server) adminThemeReport(c *gin.Context) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, app.ThemeReportMaxBytes+1))
	// too large only when it is: an upload cut on the way (the line dropped,
	// the page closed) was answered "larger than 80 MB" of a 2 MB report
	// (review 21f1e0c B31+B32-14)
	var big *http.MaxBytesError
	if errors.As(err, &big) || (err == nil && len(body) > app.ThemeReportMaxBytes) {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the report is larger than 80 MB"))
		return
	}
	if err != nil {
		fail(c, app.Err(http.StatusBadRequest, "UPLOAD_CUT", "the report did not arrive whole; send it again"))
		return
	}
	saved, err := s.App.AdminThemeReport(c, adminActor(c), c.Param("key"), c.Param("version"), body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, saved)
}

func (s *Server) adminThemeShot(c *gin.Context) {
	b, err := s.App.AdminThemeShot(c, c.Param("key"), c.Param("version"), c.Query("path"))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Data(200, "image/jpeg", b)
}

func (s *Server) adminReviewTheme(c *gin.Context) {
	var in app.ThemeReviewInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.AdminReviewTheme(c, adminActor(c), c.Param("key"), c.Param("version"), in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// adminThemeStores are the stores to pick a trial from (?q= a name).
func (s *Server) adminThemeStores(c *gin.Context) {
	list, err := s.App.AdminThemeCandidates(c, c.Param("key"), c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"stores": list})
}

func (s *Server) adminTrialTheme(c *gin.Context) {
	var in struct {
		BranchIDs []int64 `json:"branch_ids"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.AdminTrialTheme(c, adminActor(c), c.Param("key"), in.BranchIDs); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) adminEndTrial(c *gin.Context) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	if err := s.App.AdminEndTrial(c, adminActor(c), c.Param("key"), bid); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// adminThemeAction lists a template, blocks it ({reason}) or unblocks it.
func (s *Server) adminThemeAction(c *gin.Context) {
	key, actor := c.Param("key"), adminActor(c)
	var err error
	switch c.Param("action") {
	case "list":
		err = s.App.AdminListTheme(c, actor, key)
	case "block":
		var in struct {
			Reason string `json:"reason"`
		}
		if !bind(c, &in) {
			return
		}
		err = s.App.AdminBlockTheme(c, actor, key, in.Reason)
	case "unblock":
		err = s.App.AdminUnblockTheme(c, actor, key)
	default:
		err = app.ErrNotFound
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
