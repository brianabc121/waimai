package httpapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The daily checklists, the third batch (docs/CHECKLIST_DESIGN.md §9.3–9.5,
// §16): the records with their export and photo wall, the numbers, several
// stores at once, one time for the back office, scanning an item's code, and
// the platform's templates.

func (s *Server) checklistRecordRoutes(auth, admin *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	auth.GET(b+"/checklists/records", s.withBranch(pCkView, s.checklistRecords))
	auth.GET(b+"/checklists/wall", s.withBranch(pCkView, s.checklistWall))
	auth.GET(b+"/checklists/stats", s.withBranch(pCkView, s.checklistStats))
	auth.GET(b+"/checklist-runs/:id", s.withBranch(pCkView, s.checklistRun))
	auth.GET("/merchant/checklists/stores", s.checklistStores)
	auth.POST("/work/checklist-scan", s.scanChecklist)

	admin.GET("/checklist-templates", s.adminChecklistTemplates)
	admin.POST("/checklist-templates", s.adminSaveChecklistTemplate)
	admin.PUT("/checklist-templates/:key", s.adminSaveChecklistTemplate)
	admin.DELETE("/checklist-templates/:key", s.adminDropChecklistTemplate)
}

func recordFilter(c *gin.Context) app.CkRecordFilter {
	f := app.CkRecordFilter{From: c.Query("from"), To: c.Query("to"), State: c.Query("state")}
	f.ListID, _ = strconv.ParseInt(c.Query("list"), 10, 64)
	f.UserID, _ = strconv.ParseInt(c.Query("user"), 10, 64)
	return f
}

func (s *Server) checklistRecords(c *gin.Context, bid int64) {
	f := recordFilter(c)
	if wantsXLSX(c) {
		ex, err := s.App.ChecklistExport(c, bid, f, time.Now())
		if err != nil {
			fail(c, err)
			return
		}
		checklistXLSX(c, ex)
		return
	}
	v, err := s.App.ChecklistRecords(c, bid, f, time.Now())
	reply(c, v, err)
}

// checklistXLSX is the records, an item a row (§9.3). A photo is a link to
// the time in the back office, which opens after signing in (§15).
func checklistXLSX(c *gin.Context, ex *app.CkExport) {
	rows := ex.Rows
	w := words(c)
	state := map[string]string{
		"done": w("完成", "done"), "late_done": w("晚了", "done late"), "abnormal": w("异常", "abnormal"),
		"returned": w("打回", "sent back"), "missed": w("漏做", "missed"), "skipped": w("跳过", "skipped"),
		"late": w("逾期", "overdue"), "soon": w("快到点", "due soon"), "todo": w("待做", "to do"), "upcoming": w("未开始", "not started"),
	}
	flag := map[string]string{
		"away": w("不在店里", "away from the store"), "no_pos": w("没有位置", "no position"), "fast": w("太快", "too fast"),
		"same_photo": w("同一张照片", "same photo"), "not_live": w("不是现拍", "not taken now"),
		"same_number": w("数字一样", "same number"), "offline": w("离线补交", "sent later (offline)"),
	}
	answer := map[string]string{"ok": w("正常", "normal"), "abnormal": w("异常", "abnormal")}
	via := map[string]string{"work": w("手机", "phone"), "desk": w("电脑", "computer"), "": ""}
	review := map[string]string{"ok": w("合格", "fine"), "redo": w("打回", "sent back"), "": ""}
	base := strings.TrimRight(pageOrigin(c), "/")
	out := [][]any{{w("日期", "Date"), w("清单", "Checklist"), w("开始", "Starts"), w("事项", "Item"), w("状态", "Status"),
		w("谁做的", "Done by"), w("几点", "At"), w("晚了（分钟）", "Late (min)"), w("数字/回答", "Number / answer"), w("处理", "Done about it"),
		w("写的", "Written"), w("照片", "Photos"), w("离店（米）", "From the store (m)"), w("在哪做的", "Done on"),
		w("可疑标记", "Flags"), w("经理看过", "Manager"), w("说明", "Note"), w("照片链接（要登录）", "Photo link (sign in)")}}
	for _, r := range rows {
		a := r.Answer
		if v, ok := answer[a]; ok {
			a = v
		}
		fl := make([]string, 0, len(r.Flags))
		for _, f := range r.Flags {
			fl = append(fl, flag[f])
		}
		var late, photos, link any
		if r.LateMin > 0 {
			late = r.LateMin
		}
		if r.Photos > 0 {
			photos = r.Photos
			link = fmt.Sprintf("%s/merchant/checklists?tab=records&run=%d", base, r.RunID)
		}
		st := state[r.Status]
		if st == "" {
			st = r.Status
		}
		out = append(out, []any{r.Day, r.List, r.Starts, r.Item, st, r.By, r.At, late, a, r.Fix, r.Text, photos,
			intOrNil(r.Distance), via[r.Via], strings.Join(fl, w("、", ", ")), review[r.Review], r.ReviewNote, link})
	}
	if ex.More {
		// cut short: said in the file, not left to be guessed (review 5b80f72 B30-8)
		out = append(out, []any{}, []any{fmt.Sprintf(w("只导出了最新的 %d 次，更早的没有导出，请缩短时间段再导出。",
			"Only the latest %d times are here; earlier ones were left out. Export a shorter range."), ex.Max)})
	}
	// the range exported, the default one too (B30-14)
	sendXLSX(c, "checklists-"+ex.From+"-"+ex.To, xlsx.Sheet{Name: w("每日清单记录", "Checklist records"), Rows: out})
}

func (s *Server) checklistWall(c *gin.Context, bid int64) {
	page, _ := strconv.Atoi(c.Query("page"))
	v, err := s.App.ChecklistWall(c, bid, recordFilter(c), page, time.Now())
	reply(c, v, err)
}

func (s *Server) checklistStats(c *gin.Context, bid int64) {
	v, err := s.App.ChecklistStats(c, bid, c.Query("from"), c.Query("to"), time.Now())
	reply(c, v, err)
}

func (s *Server) checklistRun(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.ChecklistRun(c, bid, id, time.Now())
	reply(c, v, err)
}

func (s *Server) checklistStores(c *gin.Context) {
	v, err := s.App.ChecklistStores(c, currentUser(c), time.Now())
	reply(c, gin.H{"stores": v}, err)
}

// scanChecklist does the item whose code was scanned (?branch= the store
// the workbench is in).
func (s *Server) scanChecklist(c *gin.Context) {
	bid, ok := idValue(c.Query("branch"))
	if !ok {
		fail(c, app.ErrValidation("branch is required"))
		return
	}
	var in struct {
		Code string      `json:"code"`
		Pos  *app.LatLng `json:"pos"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ScanChecklist(c, currentUser(c), bid, in.Code, in.Pos, time.Now())
	reply(c, v, err)
}

// ---- the platform's templates ----

func (s *Server) adminChecklistTemplates(c *gin.Context) {
	v, err := s.App.PlatformChecklistTemplates(c)
	reply(c, gin.H{"templates": v}, err)
}

func (s *Server) adminSaveChecklistTemplate(c *gin.Context) {
	var in app.CkTemplateInput
	if !bind(c, &in) {
		return
	}
	key, err := s.App.SavePlatformChecklistTemplate(c, adminActor(c), c.Param("key"), in)
	reply(c, gin.H{"key": key}, err)
}

func (s *Server) adminDropChecklistTemplate(c *gin.Context) {
	reply(c, gin.H{"ok": true}, s.App.DropPlatformChecklistTemplate(c, adminActor(c), c.Param("key")))
}
