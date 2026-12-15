package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store's rules, warnings and praise (docs/STAFF_REQUEST_DESIGN.md §8,
// §17.2): the back office's "奖惩" tab and "设置 → 店规", and the workbench's
// "我的 → 奖惩、店规". Who may do what is checked in app.

var (
	pDiscipline = need(app.PermDiscipline)
	// a person's file: whoever reads any part of it (§8.5, §11)
	pStaffFile = need(app.PermRequestApprove, app.PermDiscipline, app.PermStaffMoney)
)

func (s *Server) disciplineRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	auth.GET(b+"/store-rules", s.withBranch(pAny, s.storeRules))
	auth.POST(b+"/store-rules", s.withBranch(pOwner, s.addStoreRules))
	auth.PUT(b+"/store-rules/:id", s.withBranch(pOwner, s.saveStoreRule))
	auth.GET(b+"/discipline-settings", s.withBranch(pAny, s.disciplineSettings))
	auth.PUT(b+"/discipline-settings", s.withBranch(pOwner, s.saveDisciplineSettings))
	auth.GET(b+"/staff-actions", s.withBranch(pDiscipline, s.staffActions))
	auth.GET(b+"/staff-actions/hint", s.withBranch(pDiscipline, s.staffActionHint))
	auth.GET(b+"/staff-actions/hints", s.withBranch(pDiscipline, s.staffActionHints))
	auth.POST(b+"/staff-actions/hints/drop", s.withBranch(pDiscipline, s.dropStaffActionHint))
	auth.GET(b+"/staff/:id/file", s.withBranch(pStaffFile, s.staffFile))
	auth.POST(b+"/staff-actions", s.withBranch(pDiscipline, s.newStaffAction))
	auth.GET(b+"/staff-actions/:id", s.withBranch(pDiscipline, s.staffAction))
	auth.PUT(b+"/staff-actions/:id", s.withBranch(pDiscipline, s.saveStaffAction))
	auth.DELETE(b+"/staff-actions/:id", s.withBranch(pDiscipline, s.dropStaffAction))
	auth.POST(b+"/staff-actions/:id/refused", s.withBranch(pDiscipline, s.refusedStaffAction))
	auth.POST(b+"/staff-actions/:id/review", s.withBranch(pDiscipline, s.reviewStaffAction))
	auth.POST(b+"/staff-actions/:id/revoke", s.withBranch(pDiscipline, s.revokeStaffAction))
	auth.POST(b+"/staff-actions/:id/confirm", s.withBranch(pDiscipline, s.confirmStaffAction))
	auth.POST(b+"/staff-actions/:id/files", s.withBranch(pDiscipline, s.addStaffActionFile))
	auth.DELETE(b+"/action-files/:fid", s.withBranch(pDiscipline, s.dropStaffActionFile))

	// the person's own, and the photos and translations both sides read
	auth.GET("/work/store-rules", s.myStoreRules)
	auth.POST("/work/store-rules/read", s.readStoreRules)
	auth.GET("/work/actions", s.myStaffActions)
	auth.GET("/work/actions/:id", s.myStaffAction)
	auth.POST("/work/actions/:id/ack", s.ackStaffAction)
	auth.POST("/work/actions/:id/explain", s.explainStaffAction)
	auth.POST("/work/actions/:id/public", s.publicStaffAction)
	auth.GET("/staff-action-files/:id", s.staffActionFile)
	auth.POST("/staff-actions/:id/translate", s.translateStaffAction)
}

func (s *Server) storeRules(c *gin.Context, bid int64) {
	v, err := s.App.StoreRulesOf(c, currentUser(c), bid, reqLang(c))
	answer(c, gin.H{"rules": v}, err)
}

func (s *Server) addStoreRules(c *gin.Context, bid int64) {
	var in struct {
		Rules []app.StoreRuleInput `json:"rules"`
	}
	if !bind(c, &in) {
		return
	}
	ids, err := s.App.AddStoreRules(c, currentUser(c), bid, in.Rules)
	answer(c, gin.H{"ids": ids}, err)
}

func (s *Server) saveStoreRule(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.StoreRuleInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveStoreRule(c, currentUser(c), bid, id, in)
	answer(c, v, err)
}

func (s *Server) disciplineSettings(c *gin.Context, bid int64) {
	v, err := s.App.DisciplineSettingsOf(c, currentUser(c), bid)
	answer(c, v, err)
}

func (s *Server) saveDisciplineSettings(c *gin.Context, bid int64) {
	var in app.DisciplineSettings
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveDisciplineSettings(c, currentUser(c), bid, in)
	answer(c, v, err)
}

func (s *Server) staffActions(c *gin.Context, bid int64) {
	var q app.ActionQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		fail(c, app.ErrValidation("bad filter"))
		return
	}
	v, err := s.App.StaffActionsOf(c, currentUser(c), bid, q, time.Now())
	answer(c, v, err)
}

func (s *Server) staffActionHint(c *gin.Context, bid int64) {
	uid, ok := idValue(c.Query("user"))
	if !ok {
		fail(c, app.ErrValidation("user is required"))
		return
	}
	var rule *int64
	if c.Query("rule") != "" {
		r, ok := idValue(c.Query("rule"))
		if !ok {
			fail(c, app.ErrValidation("bad rule"))
			return
		}
		rule = &r
	}
	v, err := s.App.StaffActionHint(c, currentUser(c), bid, uid, rule, time.Now())
	answer(c, v, err)
}

func (s *Server) newStaffAction(c *gin.Context, bid int64) {
	var in app.ActionInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.NewStaffAction(c, currentUser(c), bid, in, time.Now())
	answer(c, v, err)
}

func (s *Server) staffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StaffActionOf(c, currentUser(c), bid, id, time.Now())
	answer(c, v, err)
}

func (s *Server) saveStaffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.ActionInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveStaffAction(c, currentUser(c), bid, id, in, time.Now())
	answer(c, v, err)
}

func (s *Server) dropStaffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	err := s.App.DropStaffAction(c, currentUser(c), bid, id, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) refusedStaffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		WitnessID   *int64 `json:"witness_id"`
		WitnessName string `json:"witness_name"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.RefusedStaffAction(c, currentUser(c), bid, id, in.WitnessID, in.WitnessName, time.Now())
	answer(c, v, err)
}

func (s *Server) reviewStaffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Result string `json:"result"`
		Note   string `json:"note"`
		// a fine lessened: to how much
		Amount int64 `json:"amount"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ReviewStaffActionKeyed(c, currentUser(c), bid, id, in.Result, in.Note, in.Amount, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

// confirmStaffAction: the owner's word on a manager's fine or bonus.
func (s *Server) confirmStaffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ConfirmStaffActionKeyed(c, currentUser(c), bid, id, in.OK, in.Note, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

// the platform's fines by country (§8.3)
func (s *Server) adminDisciplineCountries(c *gin.Context) {
	v, err := s.App.DisciplineCountries(c)
	answer(c, gin.H{"countries": v}, err)
}

func (s *Server) adminSaveDisciplineCountry(c *gin.Context) {
	var in struct {
		FineMoney bool   `json:"fine_money"`
		LawNote   string `json:"law_note"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveDisciplineCountry(c, currentUser(c), c.Param("cc"), in.FineMoney, in.LawNote)
	answer(c, v, err)
}

func (s *Server) revokeStaffAction(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.RevokeStaffActionKeyed(c, currentUser(c), bid, id, in.Note, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

func (s *Server) addStaffActionFile(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	fid, err := s.App.AddStaffActionFile(c, currentUser(c), bid, id, up, time.Now())
	answer(c, gin.H{"id": fid}, err)
}

func (s *Server) dropStaffActionFile(c *gin.Context, bid int64) {
	id, ok := idParam(c, "fid")
	if !ok {
		return
	}
	err := s.App.DropStaffActionFile(c, currentUser(c), bid, id, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) myStoreRules(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	v, err := s.App.MyStoreRulesOf(c, currentUser(c), bid, reqLang(c))
	answer(c, v, err)
}

func (s *Server) readStoreRules(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	if in.IDs == nil {
		in.IDs = []int64{}
	}
	n, err := s.App.ReadStoreRules(c, currentUser(c), bid, in.IDs)
	answer(c, gin.H{"read": n}, err)
}

func (s *Server) myStaffActions(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	v, err := s.App.MyStaffActionsOf(c, currentUser(c), bid, time.Now())
	answer(c, v, err)
}

func (s *Server) myStaffAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.MyStaffActionOf(c, currentUser(c), id, reqLang(c), time.Now())
	answer(c, v, err)
}

func (s *Server) ackStaffAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.AckStaffAction(c, currentUser(c), id, time.Now())
	answer(c, v, err)
}

func (s *Server) explainStaffAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ExplainStaffAction(c, currentUser(c), id, in.Text, time.Now())
	answer(c, v, err)
}

func (s *Server) staffActionFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.StaffActionFileOf(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) translateStaffAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Lang string `json:"lang"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.TranslateStaffAction(c, currentUser(c), id, in.Lang, time.Now())
	answer(c, v, err)
}

func (s *Server) staffActionHints(c *gin.Context, bid int64) {
	v, err := s.App.StaffActionHints(c, currentUser(c), bid, time.Now())
	answer(c, gin.H{"hints": v}, err)
}

func (s *Server) dropStaffActionHint(c *gin.Context, bid int64) {
	var in struct {
		Key string `json:"key"`
	}
	if !bind(c, &in) {
		return
	}
	answer(c, gin.H{"ok": true}, s.App.DropStaffActionHint(c, currentUser(c), bid, in.Key))
}

func (s *Server) publicStaffAction(c *gin.Context) {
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
	v, err := s.App.SetStaffActionPublic(c, currentUser(c), id, in.On, time.Now())
	answer(c, v, err)
}

func (s *Server) staffFile(c *gin.Context, bid int64) {
	uid, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StaffFileOf(c, currentUser(c), bid, uid, reqLang(c), time.Now())
	answer(c, v, err)
}
