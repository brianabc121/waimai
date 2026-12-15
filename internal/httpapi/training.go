package httpapi

import (
	"bytes"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// Training manuals (docs/TRAINING_DESIGN.md §16.2): the back office's
// library and editor under the store, the reader's side under /work (the
// workbench's "学习" and the back office's "我的学习" both), and the files.

var pTraining = need(app.PermTrainingManage)

func (s *Server) trainingRoutes(auth *gin.RouterGroup) {
	h := trainingHandlers{s}
	b := "/merchant/branches/:bid/training"
	auth.GET(b, h.library)
	auth.POST(b+"/manuals", h.create)
	auth.GET(b+"/manuals/:id", h.manual)
	auth.PUT(b+"/manuals/:id", h.save)
	auth.DELETE(b+"/manuals/:id", h.state("delete"))
	auth.POST(b+"/manuals/:id/publish", h.publish)
	auth.POST(b+"/manuals/:id/off", h.state("off"))
	auth.POST(b+"/manuals/:id/restore", h.state("restore"))
	auth.POST(b+"/manuals/:id/copy", h.copy)
	auth.POST(b+"/manuals/:id/files", h.upload)
	auth.GET(b+"/manuals/:id/views", h.views)
	auth.GET(b+"/manuals/:id/preview", h.preview)
	auth.POST(b+"/categories", h.saveCategory)
	auth.PUT(b+"/categories/:cid", h.saveCategory)
	auth.DELETE(b+"/categories/:cid", h.deleteCategory)
	auth.PUT(b+"/settings", h.settings)
	// manuals on goods (§7, the second batch)
	auth.GET(b+"/items", h.itemCounts)
	auth.GET(b+"/items/:item", h.itemManuals)
	auth.PUT(b+"/items/:item", h.setItemManuals)
	auth.POST(b+"/items/:item/new", h.newItemManual)
	auth.GET(b+"/items/:item/recipe", h.itemRecipe)
	auth.POST(b+"/recipes", h.newRecipes)
	// who has to learn what, and how far they got (§6.3, §6.4, the third batch)
	auth.GET(b+"/progress", h.progress)
	auth.GET(b+"/progress/:id/:user", h.progressDetail)
	auth.POST(b+"/manuals/:id/nudge", h.nudge)
	// the quiz, the trainer's check, versions, asking whether it is still right (§6.6–§6.8, the fourth batch)
	auth.GET(b+"/manuals/:id/versions", h.versions)
	auth.POST(b+"/manuals/:id/versions/:v/restore", h.restoreVersion)
	auth.POST(b+"/manuals/:id/reviewed", h.reviewed)
	auth.GET(b+"/trainers", h.trainers)
	auth.PUT(b+"/trainers", h.saveTrainers)
	auth.GET(b+"/signoffs", h.signoffs)
	auth.POST(b+"/signoffs/:id/:user", h.signoff)
	auth.POST("/work/training/:id/quiz", h.quiz)
	auth.GET("/work/training-signoffs", h.signoffs)
	auth.POST("/work/training-signoffs/:id/:user", h.signoff)

	auth.GET("/work/training", h.mine)
	auth.GET("/work/training/:id", h.read)
	auth.POST("/work/training/:id/progress", h.note)
	auth.POST("/work/training/:id/done", h.done)
	auth.GET("/training/files/:fid", h.file)
	// the recipe cards of the task cards and the kitchen screen (§7.3)
	auth.GET("/work/training-items", h.cardItems)
	auth.GET("/work/training-items/:item", h.card)
	// the question bank and practice (docs/TRAINING_EXAM_DESIGN.md)
	s.trainingExamRoutes(auth)
}

type trainingHandlers struct{ s *Server }

// scope checks the person manages manuals in the store. The platform's
// read-only view of a store sees the list of manuals, never what they say:
// a store's recipes are its own (§9).
func (h trainingHandlers) scope(c *gin.Context, content bool) (int64, bool) {
	bid, ok := branchScope(c, pTraining)
	if !ok {
		return 0, false
	}
	if content && currentUser(c).RoleIn(bid) == "" {
		fail(c, app.Err(http.StatusForbidden, "TRAINING_PRIVATE", "the platform does not read a store's training manuals"))
		return 0, false
	}
	return bid, true
}

func (h trainingHandlers) manualScope(c *gin.Context, content bool) (int64, int64, bool) {
	bid, ok := h.scope(c, content)
	if !ok {
		return 0, 0, false
	}
	id, ok := idParam(c, "id")
	return bid, id, ok
}

func (h trainingHandlers) library(c *gin.Context) {
	if bid, ok := h.scope(c, false); ok {
		l, err := h.s.App.TrainingLibrary(c, currentUser(c), bid, c.Query("trash") == "1")
		reply(c, l, err)
	}
}

func (h trainingHandlers) create(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in app.NewTrainingInput
	if bind(c, &in) {
		m, err := h.s.App.CreateTrainingManual(c, currentUser(c), bid, in)
		reply(c, m, err)
	}
}

func (h trainingHandlers) manual(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		m, err := h.s.App.TrainingManual(c, currentUser(c), bid, id)
		reply(c, m, err)
	}
}

func (h trainingHandlers) save(c *gin.Context) {
	bid, id, ok := h.manualScope(c, true)
	if !ok {
		return
	}
	var in app.TrainingInput
	if bind(c, &in) {
		m, err := h.s.App.SaveTrainingManual(c, currentUser(c), bid, id, in)
		reply(c, m, err)
	}
}

func (h trainingHandlers) publish(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		var in app.TrainingPublishInput
		if c.Request.ContentLength != 0 && !bind(c, &in) { // -1: sent in chunks (B32-8)
			return
		}
		m, err := h.s.App.PublishTrainingManualWith(c, currentUser(c), bid, id, in)
		reply(c, m, err)
	}
}

// progress is the store's table (§6.4), or the workbook of it (?format=xlsx).
func (h trainingHandlers) progress(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	t, err := h.s.App.TrainingProgressTable(c, currentUser(c), bid)
	if err != nil || c.Query("format") != "xlsx" {
		reply(c, t, err)
		return
	}
	// the dates at the store's clock, as Today is (review 5b80f72 B32-4)
	b, err := h.s.App.BranchByID(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	trainingXLSX(c, t, zone(b.Timezone))
}

func (h trainingHandlers) progressDetail(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		if user, ok := idParam(c, "user"); ok {
			d, err := h.s.App.TrainingProgressDetail(c, currentUser(c), bid, id, user)
			reply(c, d, err)
		}
	}
}

func (h trainingHandlers) nudge(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		n, err := h.s.App.NudgeTraining(c, currentUser(c), bid, id)
		reply(c, gin.H{"people": n}, err)
	}
}

func (h trainingHandlers) state(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if bid, id, ok := h.manualScope(c, true); ok {
			m, err := h.s.App.SetTrainingManualState(c, currentUser(c), bid, id, action)
			reply(c, m, err)
		}
	}
}

func (h trainingHandlers) copy(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		m, err := h.s.App.CopyTrainingManual(c, currentUser(c), bid, id)
		reply(c, m, err)
	}
}

// upload takes a picture, a video or a PDF: ?kind=image|video|pdf, &name= the
// file's name, &after= the step a PDF goes after; the file is the body, or
// was sent to the object store (?upload=).
func (h trainingHandlers) upload(c *gin.Context) {
	bid, id, ok := h.manualScope(c, true)
	if !ok {
		return
	}
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	actor := uploadActor(c, "staff")
	actor.Branch = bid
	up, ok := incoming(c, actor, app.TrainingProxyMax, "a file sent this way is at most 50 MB")
	if !ok {
		return
	}
	out, err := h.s.App.UploadTrainingFile(c, currentUser(c), bid, id, c.Query("kind"), c.Query("name"), after, up)
	reply(c, out, err)
}

func (h trainingHandlers) views(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		v, err := h.s.App.TrainingViews(c, currentUser(c), bid, id)
		reply(c, gin.H{"views": v}, err)
	}
}

func (h trainingHandlers) preview(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		v, _ := strconv.Atoi(c.Query("version"))
		r, err := h.s.App.PreviewTraining(c, currentUser(c), bid, id, c.Query("lang"), v)
		reply(c, r, err)
	}
}

func (h trainingHandlers) saveCategory(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var id int64
	if c.Param("cid") != "" {
		if id, ok = idParam(c, "cid"); !ok {
			return
		}
	}
	var in struct {
		Name string `json:"name"`
	}
	if bind(c, &in) {
		cat, err := h.s.App.SaveTrainingCategory(c, currentUser(c), bid, id, in.Name)
		reply(c, cat, err)
	}
}

func (h trainingHandlers) deleteCategory(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	if id, ok := idParam(c, "cid"); ok {
		reply(c, gin.H{"ok": true}, h.s.App.DeleteTrainingCategory(c, currentUser(c), bid, id))
	}
}

func (h trainingHandlers) settings(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		Watermark bool `json:"watermark"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"watermark": in.Watermark}, h.s.App.SetTrainingWatermark(c, currentUser(c), bid, in.Watermark))
	}
}

// ---- manuals on goods ----

func (h trainingHandlers) itemCounts(c *gin.Context) {
	if bid, ok := h.scope(c, false); ok {
		n, err := h.s.App.TrainingItemManuals(c, currentUser(c), bid)
		reply(c, gin.H{"counts": n}, err)
	}
}

func (h trainingHandlers) itemScope(c *gin.Context) (int64, int64, bool) {
	bid, ok := h.scope(c, true)
	if !ok {
		return 0, 0, false
	}
	item, ok := idParam(c, "item")
	return bid, item, ok
}

func (h trainingHandlers) itemManuals(c *gin.Context) {
	if bid, item, ok := h.itemScope(c); ok {
		out, err := h.s.App.ItemTrainingManuals(c, currentUser(c), bid, item, c.Query("choices") == "1")
		reply(c, out, err)
	}
}

// itemRecipe is the good's recipe as an ingredient table (从配方带出).
func (h trainingHandlers) itemRecipe(c *gin.Context) {
	if bid, item, ok := h.itemScope(c); ok {
		if _, err := h.s.App.ItemTrainingManuals(c, currentUser(c), bid, item, false); err != nil {
			fail(c, err)
			return
		}
		out, err := h.s.App.ItemRecipeTable(c, bid, item)
		reply(c, out, err)
	}
}

func (h trainingHandlers) setItemManuals(c *gin.Context) {
	bid, item, ok := h.itemScope(c)
	if !ok {
		return
	}
	var in struct {
		Manuals []int64 `json:"manuals"`
	}
	if bind(c, &in) {
		out, err := h.s.App.SetItemTrainingManuals(c, currentUser(c), bid, item, in.Manuals)
		reply(c, out, err)
	}
}

func (h trainingHandlers) newItemManual(c *gin.Context) {
	bid, item, ok := h.itemScope(c)
	if !ok {
		return
	}
	var in struct {
		Template string `json:"template"`
	}
	if bind(c, &in) {
		m, err := h.s.App.CreateItemTrainingManual(c, currentUser(c), bid, item, in.Template)
		reply(c, m, err)
	}
}

func (h trainingHandlers) newRecipes(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		Items []int64 `json:"items"`
	}
	if bind(c, &in) {
		out, err := h.s.App.CreateItemTrainingManuals(c, currentUser(c), bid, in.Items)
		reply(c, out, err)
	}
}

// cardItems: which goods of the store (?branch=) have a manual the person may read.
func (h trainingHandlers) cardItems(c *gin.Context) {
	bid, err := strconv.ParseInt(c.Query("branch"), 10, 64)
	if err != nil || bid <= 0 {
		fail(c, app.ErrValidation("which store?"))
		return
	}
	out, err := h.s.App.TrainingItemsOf(c, currentUser(c), bid)
	reply(c, gin.H{"items": out}, err)
}

func (h trainingHandlers) card(c *gin.Context) {
	if item, ok := idParam(c, "item"); ok {
		out, err := h.s.App.TrainingCardOf(c, currentUser(c), item, c.Query("lang"))
		reply(c, out, err)
	}
}

// ---- the reader ----

func (h trainingHandlers) mine(c *gin.Context) {
	l, err := h.s.App.MyTraining(c, currentUser(c), c.Query("lang"))
	reply(c, l, err)
}

func (h trainingHandlers) read(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		r, err := h.s.App.ReadTraining(c, currentUser(c), id, c.Query("lang"))
		reply(c, r, err)
	}
}

func (h trainingHandlers) note(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TrainingNote
	if bind(c, &in) {
		p, err := h.s.App.NoteTraining(c, currentUser(c), id, in)
		reply(c, p, err)
	}
}

func (h trainingHandlers) done(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		p, err := h.s.App.TrainingDone(c, currentUser(c), id)
		reply(c, p, err)
	}
}

// file answers a file of a manual: the way to it in the object store (good
// for 5 minutes, a video's for 2 hours), or its bytes, a video's with ranges
// so that it can be played from anywhere. ?poster=1 asks for a video's still.
// Nothing keeps it: what may be read changes when a manual is switched off.
func (h trainingHandlers) file(c *gin.Context) {
	id, ok := idParam(c, "fid")
	if !ok {
		return
	}
	f, err := h.s.App.TrainingFile(c, currentUser(c), id, c.Query("poster") == "1")
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	if f.URL != "" {
		c.Header("Cache-Control", "private, no-store")
		c.Redirect(http.StatusFound, f.URL)
		return
	}
	// not kept either (review 5b80f72 B32-7: five minutes in the browser,
	// through a manual switched off or a sign-out on a shared tablet)
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Type", f.Mime)
	if f.Mime == "application/pdf" {
		name := f.Name
		if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
			name += ".pdf"
		}
		c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	}
	http.ServeContent(c.Writer, c.Request, "", f.ModTime, bytes.NewReader(f.Data))
}

// trainingXLSX is the store's table as a workbook (§6.4 "导出 Excel"): a
// row a person, a column a manual; then a row a manual.
func trainingXLSX(c *gin.Context, t *app.TrainingBoard, loc *time.Location) {
	w := words(c)
	head := []any{w("员工", "Staff")}
	for _, m := range t.Manuals {
		head = append(head, m.Title)
	}
	rows := [][]any{head}
	for _, p := range t.People {
		row := []any{p.Name}
		for _, m := range t.Manuals {
			cell, ok := p.Cells[strconv.FormatInt(m.ID, 10)]
			switch {
			case !ok:
				row = append(row, nil)
			case cell.State == "done" && cell.Check == "ok":
				row = append(row, w("学完并确认 ", "Learned and checked ")+cell.DoneAt.In(loc).Format("2006-01-02"))
			case cell.State == "done" && cell.Check == "wait":
				row = append(row, w("学完，等确认 ", "Learned, to check ")+cell.DoneAt.In(loc).Format("2006-01-02"))
			case cell.State == "done":
				row = append(row, w("学完 ", "Learned ")+cell.DoneAt.In(loc).Format("2006-01-02"))
			case cell.Overdue:
				row = append(row, w("逾期 ", "Overdue ")+fmt.Sprintf("%d/%d", cell.Seen, m.Steps))
			case cell.State == "at":
				row = append(row, fmt.Sprintf("%d/%d", cell.Seen, m.Steps))
			default:
				row = append(row, w("没开始", "Not started"))
			}
		}
		rows = append(rows, row)
	}
	sums := [][]any{{w("手册", "Manual"), w("要学的人", "To learn"), w("学完", "Learned"), w("逾期", "Overdue"), w("平均用时（分钟）", "Average time (minutes)")}}
	for _, m := range t.Manuals {
		sums = append(sums, []any{m.Title, m.Must, m.Done, m.Overdue, math.Round(float64(m.AvgSecs)/60*10) / 10})
	}
	sendXLSX(c, "training_"+t.Today, xlsx.Sheet{Name: w("学习进度", "Progress"), Rows: rows}, xlsx.Sheet{Name: w("按手册", "By manual"), Rows: sums})
}

func (h trainingHandlers) versions(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		v, err := h.s.App.TrainingVersions(c, currentUser(c), bid, id)
		reply(c, gin.H{"versions": v}, err)
	}
}

func (h trainingHandlers) restoreVersion(c *gin.Context) {
	bid, id, ok := h.manualScope(c, true)
	if !ok {
		return
	}
	v, err := strconv.Atoi(c.Param("v"))
	if err != nil || v <= 0 {
		fail(c, app.ErrValidation("which version?"))
		return
	}
	m, err := h.s.App.RestoreTrainingVersion(c, currentUser(c), bid, id, v)
	reply(c, m, err)
}

func (h trainingHandlers) reviewed(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		m, err := h.s.App.MarkTrainingReviewed(c, currentUser(c), bid, id)
		reply(c, m, err)
	}
}

func (h trainingHandlers) trainers(c *gin.Context) {
	if bid, ok := h.scope(c, true); ok {
		t, err := h.s.App.TrainingTrainers(c, currentUser(c), bid)
		reply(c, gin.H{"trainers": t}, err)
	}
}

func (h trainingHandlers) saveTrainers(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		Trainers []app.TrainingTrainer `json:"trainers"`
	}
	if bind(c, &in) {
		t, err := h.s.App.SaveTrainingTrainers(c, currentUser(c), bid, in.Trainers)
		reply(c, gin.H{"trainers": t}, err)
	}
}

// signBranch is the store of a check: the back office's, or the
// workbench's ?branch=. Who may check is the app's to say (§6.7): the owner,
// those with training.signoff, the store's trainers.
func signBranch(c *gin.Context) (int64, bool) {
	raw := c.Param("bid")
	if raw == "" {
		raw = c.Query("branch")
	}
	bid, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || bid <= 0 {
		fail(c, app.ErrValidation("which store?"))
		return 0, false
	}
	if currentUser(c).RoleIn(bid) == "" {
		fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "not a store of yours"))
		return 0, false
	}
	return bid, true
}

func (h trainingHandlers) signoffs(c *gin.Context) {
	bid, ok := signBranch(c)
	if !ok {
		return
	}
	list, signer, err := h.s.App.TrainingSignoffs(c, currentUser(c), bid, c.Query("lang"))
	reply(c, gin.H{"signer": signer, "list": list}, err)
}

func (h trainingHandlers) signoff(c *gin.Context) {
	bid, ok := signBranch(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	user, ok := idParam(c, "user")
	if !ok {
		return
	}
	var in app.TrainingSignInput
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, h.s.App.SignoffTraining(c, currentUser(c), bid, id, user, in))
	}
}

func (h trainingHandlers) quiz(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		var in app.TrainingAnswers
		if bind(c, &in) {
			r, err := h.s.App.SubmitTrainingQuiz(c, currentUser(c), id, in)
			reply(c, r, err)
		}
	}
}
