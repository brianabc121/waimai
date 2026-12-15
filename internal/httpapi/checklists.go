package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The daily checklists (docs/CHECKLIST_DESIGN.md §17.2): the back office's
// page under 员工, and the workbench's "清单" tab.

var (
	pCkView   = need(app.PermChecklistView, app.PermChecklistManage)
	pCkManage = need(app.PermChecklistManage)
)

func (s *Server) checklistRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	auth.GET(b+"/checklists", s.withBranch(pCkView, s.checklistPage))
	auth.GET(b+"/checklists/today", s.withBranch(pCkView, s.checklistBoard))
	auth.GET(b+"/checklists/:id", s.withBranch(pCkView, s.checklistOne))
	auth.POST(b+"/checklists", s.withBranch(pCkManage, s.saveChecklist))
	auth.PUT(b+"/checklists/:id", s.withBranch(pCkManage, s.saveChecklist))
	auth.POST(b+"/checklists/:id/status", s.withBranch(pCkManage, s.setChecklistStatus))
	auth.DELETE(b+"/checklists/:id", s.withBranch(pCkManage, s.deleteChecklist))
	auth.POST(b+"/checklist-runs/:id/remind", s.withBranch(pCkView, s.remindChecklistRun))
	auth.GET(b+"/checklist-photos/:pid", s.withBranch(pCkView, s.storeChecklistPhoto))
	auth.POST(b+"/checklist-refs", s.withBranch(pCkManage, s.addChecklistRef))
	auth.GET(b+"/checklist-refs/:rid", s.withBranch(pCkView, s.checklistRef))
	auth.GET(b+"/checklist-settings", s.withBranch(pCkView, s.checklistSettings))
	auth.PUT(b+"/checklist-settings", s.withBranch(pCkManage, s.saveChecklistSettings))
	// the second batch: the manager's look, not done (an item, a time, a
	// day), the number on the side menu, the templates
	auth.GET(b+"/checklists/badge", s.withBranch(pCkView, s.checklistBadge))
	auth.POST(b+"/checklists/day-off", s.withBranch(pCkManage, s.setChecklistDayOff))
	auth.DELETE(b+"/checklists/day-off", s.withBranch(pCkManage, s.dropChecklistDayOff))
	auth.POST(b+"/checklist-marks/:mid/review", s.withBranch(pCkManage, s.reviewChecklistMark))
	auth.POST(b+"/checklist-runs/:id/skip", s.withBranch(pCkManage, s.skipChecklistRun))
	auth.DELETE(b+"/checklist-runs/:id/skip", s.withBranch(pCkManage, s.unskipChecklistRun))
	auth.GET(b+"/checklist-templates", s.withBranch(pCkManage, s.checklistTemplates))
	auth.GET(b+"/checklist-manuals", s.withBranch(pCkManage, s.checklistManuals))
	// the kitchen screen's line of items due (§7.6)
	auth.GET("/kitchen/branches/:bid/checklists", s.kitchenChecklists)
	// the store's "other posts" (Q6): on the staff page
	auth.GET(b+"/post-names", s.withBranch(need(app.PermStaffView, app.PermChecklistView, app.PermChecklistManage), s.postNames))
	auth.POST(b+"/post-names", s.withBranch(need(app.PermStaffManage, app.PermChecklistManage), s.savePostName))
	auth.PUT(b+"/post-names/:id", s.withBranch(need(app.PermStaffManage, app.PermChecklistManage), s.savePostName))
	auth.DELETE(b+"/post-names/:id", s.withBranch(need(app.PermStaffManage, app.PermChecklistManage), s.deletePostName))

	// the workbench: what is checked is in app (the time is the person's, or
	// sent to them)
	auth.GET("/work/checklists", s.workChecklists)
	auth.GET("/work/checklist-runs/:id", s.workChecklistRun)
	auth.POST("/work/checklist-marks/:id", s.doChecklistMark)
	auth.DELETE("/work/checklist-marks/:id", s.undoChecklistMark)
	auth.POST("/work/checklist-marks/:id/skip", s.skipChecklistMark)
	auth.POST("/work/checklist-marks/:id/photos", s.addChecklistPhoto)
	auth.DELETE("/work/checklist-photos/:id", s.deleteChecklistPhoto)
	auth.GET("/work/checklist-photos/:id", s.workChecklistPhoto)
	auth.GET("/work/checklist-refs/:id", s.workChecklistRef)
	// a ticket for a photo straight to the object store, as /rider/uploads
	auth.POST("/work/uploads", s.riderBeginUpload)
}

// ---- the back office ----

func (s *Server) checklistPage(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistPage(c, currentUser(c), bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) checklistBoard(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistBoard(c, bid, c.Query("day"), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) checklistOne(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.Checklist(c, currentUser(c), bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) saveChecklist(c *gin.Context, bid int64) {
	var in app.Checklist
	if !bind(c, &in) {
		return
	}
	in.ID = 0
	if c.Param("id") != "" {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.ID = id
	}
	v, err := s.App.SaveChecklist(c, currentUser(c), bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) setChecklistStatus(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SetChecklistStatus(c, currentUser(c), bid, id, in.On)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) deleteChecklist(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.DeleteChecklist(c, currentUser(c), bid, id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) remindChecklistRun(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	n, err := s.App.RemindChecklistRun(c, currentUser(c), bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"people": n})
}

// noPlatformPhoto: the platform's look at a store's back office does not
// reach the photos of its staff (§15).
func noPlatformPhoto(c *gin.Context, bid int64) bool {
	if u := currentUser(c); u.RoleIn(bid) == "" && u.PlatformView() {
		fail(c, app.Err(http.StatusForbidden, "READ_ONLY", "the platform does not see the photos of a store's staff"))
		return true
	}
	return false
}

func (s *Server) storeChecklistPhoto(c *gin.Context, bid int64) {
	if noPlatformPhoto(c, bid) {
		return
	}
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	f, err := s.App.StoreChecklistPhoto(c, bid, id)
	sendPhoto(c, f, err)
}

func (s *Server) addChecklistRef(c *gin.Context, bid int64) {
	up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	id, err := s.App.AddChecklistRef(c, currentUser(c), bid, up)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) checklistRef(c *gin.Context, bid int64) {
	id, ok := idParam(c, "rid")
	if !ok {
		return
	}
	f, err := s.App.ChecklistRefFile(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) checklistSettings(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistSettings(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) saveChecklistSettings(c *gin.Context, bid int64) {
	var in app.ChecklistSettings
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveChecklistSettings(c, currentUser(c), bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) postNames(c *gin.Context, bid int64) {
	v, err := s.App.PostNames(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"posts": v})
}

func (s *Server) savePostName(c *gin.Context, bid int64) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in struct {
		Name string `json:"name"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SavePostName(c, currentUser(c), bid, id, in.Name)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"posts": v})
}

func (s *Server) deletePostName(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.DeletePostName(c, currentUser(c), bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"posts": v})
}

// ---- the workbench ----

func (s *Server) workChecklists(c *gin.Context) {
	bid, ok := idValue(c.Query("branch"))
	if !ok {
		fail(c, app.ErrValidation("branch is required"))
		return
	}
	v, err := s.App.WorkChecklists(c, currentUser(c), bid, c.Query("lang"), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) workChecklistRun(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	s.sendWorkRun(c, id)
}

func (s *Server) sendWorkRun(c *gin.Context, runID int64) {
	v, err := s.App.WorkChecklistRun(c, currentUser(c), runID, c.Query("lang"), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) doChecklistMark(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.CkMarkInput
	if !bind(c, &in) {
		return
	}
	// the back office's drawer ("我的清单") says so; it gives no position.
	// Only a back-office sign-in is believed: said by a workbench sign-in,
	// "desk" skipped the distance, the "not at the store" mark and the
	// clocking in (review 5b80f72 B30-7).
	in.Via = "work"
	if c.Query("via") == "desk" && currentUser(c).Entry == app.EntryOffice {
		in.Via, in.Pos = "desk", nil
	}
	runID, err := s.App.DoChecklistMark(c, currentUser(c), id, in, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	s.sendWorkRun(c, runID)
}

func (s *Server) undoChecklistMark(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	runID, err := s.App.UndoChecklistMark(c, currentUser(c), id, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	s.sendWorkRun(c, runID)
}

// addChecklistPhoto takes one photo of an item: the JPEG as the body, or
// ?upload= when it went straight to the object store. ?taken_at= is the
// phone's clock when it was taken, ?album=1 that it came from the album,
// ?shot_at= the picture file's own time, ?ph= its perceptual hash.
func (s *Server) addChecklistPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "rider"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	var taken *time.Time
	if v := c.Query("taken_at"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			taken = &t
		}
	}
	meta := app.CkPhotoMeta{TakenAt: taken}
	meta.Album, _ = strconv.ParseBool(c.Query("album"))
	// when the picture itself was shot (the file's time), and its
	// perceptual hash, 16 hex digits (docs/CHECKLIST_DESIGN.md §10)
	if v := c.Query("shot_at"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			meta.ShotAt = &t
		}
	}
	if v := c.Query("ph"); len(v) == 16 {
		if h, err := strconv.ParseUint(v, 16, 64); err == nil {
			x := int64(h)
			meta.PHash = &x
		}
	}
	pid, err := s.App.AddChecklistPhotoMeta(c, currentUser(c), id, up, meta, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": pid})
}

func (s *Server) deleteChecklistPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.DeleteChecklistPhoto(c, currentUser(c), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) workChecklistPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.WorkChecklistPhoto(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) workChecklistRef(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.ChecklistRefFile(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) skipChecklistMark(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.CkSkip
	if !bind(c, &in) {
		return
	}
	runID, err := s.App.SkipChecklistMark(c, currentUser(c), id, in, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	s.sendWorkRun(c, runID)
}

// ---- the second batch's back office ----

func (s *Server) checklistBadge(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistBadge(c, bid, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) setChecklistDayOff(c *gin.Context, bid int64) {
	var in struct {
		Day    string `json:"day"`
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SetChecklistDayOff(c, currentUser(c), bid, in.Day, in.Reason, time.Now()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) dropChecklistDayOff(c *gin.Context, bid int64) {
	if err := s.App.DropChecklistDayOff(c, currentUser(c), bid, c.Query("day"), time.Now()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) reviewChecklistMark(c *gin.Context, bid int64) {
	id, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.CkReview
	if !bind(c, &in) {
		return
	}
	runID, err := s.App.ReviewChecklistMark(c, currentUser(c), bid, id, in, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"run_id": runID})
}

func (s *Server) skipChecklistRun(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SkipChecklistRun(c, currentUser(c), bid, id, in.Reason); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) unskipChecklistRun(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.UnskipChecklistRun(c, currentUser(c), bid, id, time.Now()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) checklistTemplates(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistTemplates(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"templates": v})
}

// checklistManuals are the merchant's training manuals, for an item's
// "怎么做" (docs/CHECKLIST_DESIGN.md §5.4): their titles and steps only.
func (s *Server) checklistManuals(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistManuals(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"manuals": v})
}

func (s *Server) kitchenChecklists(c *gin.Context) {
	bid, ok := branchScope(c, pKitchen)
	if !ok {
		return
	}
	v, err := s.App.KitchenChecklists(c, bid, c.Query("lang"), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": v})
}
