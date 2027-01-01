package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's page of the helper, "系统 → 功能助手" (docs/HELPER_DESIGN.md
// §13, 第四批上); its switches are keys of /admin/settings (group helper).
func (s *Server) helperAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/helper/overview", s.adminHelperOverview)
	admin.GET("/helper/misses", s.adminHelperMisses)
	admin.POST("/helper/misses/ignore", s.adminHelperIgnore)
	admin.GET("/helper/hardest", s.adminHelperHardest)
	admin.GET("/helper/hardest/asked", s.adminHelperAsked)
	admin.GET("/helper/added", s.adminHelperAdded)
	admin.POST("/helper/words", s.adminHelperAddWord)
	admin.DELETE("/helper/words/:id", s.adminHelperDropWord)
	admin.POST("/helper/cards", s.adminHelperSaveCard)
	admin.PUT("/helper/cards/:id", s.adminHelperSaveCard)
	admin.DELETE("/helper/cards/:id", s.adminHelperDropCard)
	admin.GET("/helper/tips", s.adminHelperTips)
	admin.POST("/helper/tips/:tip/pause", s.adminHelperPauseTip)
	admin.POST("/helper/tips/:tip/resume", s.adminHelperPauseTip)
	// the platform's own tips and the holiday calendar (§12.9, 第四批下)
	admin.GET("/helper/own-tips", s.adminHelperOwnTips)
	admin.POST("/helper/own-tips", s.adminHelperSaveOwnTip)
	admin.PUT("/helper/own-tips/:id", s.adminHelperSaveOwnTip)
	admin.DELETE("/helper/own-tips/:id", s.adminHelperDropOwnTip)
	admin.GET("/helper/holidays", s.adminHelperHolidays)
	admin.PUT("/helper/holidays/:id", s.adminHelperSetHoliday)
	admin.POST("/helper/own-holidays", s.adminHelperSaveHoliday)
	admin.PUT("/helper/own-holidays/:id", s.adminHelperSaveHoliday)
	admin.DELETE("/helper/own-holidays/:id", s.adminHelperDropHoliday)
	// the model evaluation and the questions people asked, for the test set (11.3, 第四批下之二)
	admin.GET("/helper/evals", s.adminHelperEvals)
	admin.POST("/helper/evals", s.adminHelperStartEval)
	admin.GET("/helper/evals/:id", s.adminHelperEval)
	admin.GET("/helper/questions", s.adminHelperQuestions)
	// the helper grows (docs/HELPER_GROW_DESIGN.md 第 12 节): the 成长 tab, and
	// the answer the platform's support marks on a question's card (ZS55)
	admin.GET("/helper/grow", s.adminHelperGrow)
	admin.POST("/support/:party/helper-asks/:id/answer", s.adminHelperSupportAnswer)
	// what it learned (第二批): the list, one with where it came from, what
	// the platform does to one, and the night's learning at once
	admin.GET("/helper/learned", s.adminHelperLearned)
	admin.GET("/helper/learned/:id", s.adminHelperLearnedOne)
	admin.POST("/helper/learned/:id/:act", s.adminHelperLearnedAct)
	admin.POST("/helper/learn/run", s.adminHelperLearnRun)
	// what people look for that the app does not have (第三批, ZS63)
	admin.GET("/helper/wishes", s.adminHelperWishes)
	admin.POST("/helper/wishes/:id/:act", s.adminHelperWishAct)
	// the weekly check at once, going on after it stopped the learning (ZS78),
	// and the list for the people who write the code (ZS64)
	admin.POST("/helper/learn/weekly", s.adminHelperWeeklyRun)
	admin.POST("/helper/learn/resume", s.adminHelperLearnResume)
	admin.GET("/helper/fixes", s.adminHelperFixes)
	admin.POST("/helper/fixes/:id/:act", s.adminHelperFixAct)
}

func (s *Server) adminHelperWeeklyRun(c *gin.Context) {
	out, err := s.App.HelperWeeklyNow(c)
	reply(c, out, err)
}

func (s *Server) adminHelperLearnResume(c *gin.Context) {
	reply(c, gin.H{"ok": true}, s.App.HelperLearnResume(c, currentUser(c).ID))
}

func (s *Server) adminHelperFixes(c *gin.Context) {
	out, err := s.App.HelperFixesOf(c, c.Query("side"))
	reply(c, gin.H{"items": out}, err)
}

func (s *Server) adminHelperFixAct(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HelperFixAct(c, currentUser(c).ID, id, c.Param("act")))
}

func (s *Server) adminHelperWishes(c *gin.Context) {
	out, err := s.App.HelperWishesOf(c, c.Query("side"), c.Query("status"))
	reply(c, gin.H{"items": out}, err)
}

func (s *Server) adminHelperWishAct(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Title string `json:"title"` // of a 没有 card
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	out, err := s.App.HelperWishAct(c, currentUser(c).ID, id, c.Param("act"), in.Title)
	reply(c, out, err)
}

func (s *Server) adminHelperLearned(c *gin.Context) {
	out, err := s.App.HelperLearnedOfAll(c, c.Query("side"), c.Query("status"), c.Query("lang"), c.Query("kind"))
	reply(c, out, err)
}

func (s *Server) adminHelperLearnedOne(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.HelperLearnedOne(c, id)
	reply(c, out, err)
}

func (s *Server) adminHelperLearnedAct(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.HelperLearnedAct(c, currentUser(c).ID, id, c.Param("act"))
	reply(c, out, err)
}

func (s *Server) adminHelperLearnRun(c *gin.Context) {
	out, err := s.App.HelperLearnNow(c)
	reply(c, out, err)
}

func (s *Server) adminHelperGrow(c *gin.Context) {
	out, err := s.App.HelperGrowOf(c, c.Query("side"))
	reply(c, out, err)
}

func (s *Server) adminHelperSupportAnswer(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HelperSupportAnswerIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.HelperSupportAnswer(c, currentUser(c).ID, c.Param("party"), id, in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) adminHelperEvals(c *gin.Context) {
	out, err := s.App.HelperEvalsOf(c)
	reply(c, out, err)
}

func (s *Server) adminHelperStartEval(c *gin.Context) {
	out, err := s.App.HelperStartEval(c, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, out)
}

func (s *Server) adminHelperEval(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.HelperEvalOf(c, id)
	reply(c, out, err)
}

func (s *Server) adminHelperQuestions(c *gin.Context) {
	out, err := s.App.HelperRealQuestions(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"questions": out})
}

func (s *Server) adminHelperOwnTips(c *gin.Context) {
	out, err := s.App.HelperOwnTipsOf(c, c.Query("side"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperSaveOwnTip(c *gin.Context) {
	id, okID := optID(c, "id")
	if !okID {
		return
	}
	var in app.HelperOwnTipIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HelperSaveOwnTip(c, currentUser(c).ID, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperDropOwnTip(c *gin.Context) {
	id, okID := idParam(c, "id")
	if !okID {
		return
	}
	ok(c, s.App.HelperDropOwnTip(c, id))
}

func (s *Server) adminHelperHolidays(c *gin.Context) {
	out, err := s.App.HelperHolidays(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperSetHoliday(c *gin.Context) {
	var in app.HelperHolidaySetIn
	if !bind(c, &in) {
		return
	}
	ok(c, s.App.HelperSetHoliday(c, currentUser(c).ID, c.Param("id"), in))
}

func (s *Server) adminHelperSaveHoliday(c *gin.Context) {
	id, okID := optID(c, "id")
	if !okID {
		return
	}
	var in app.HelperHolidayIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HelperSaveHoliday(c, currentUser(c).ID, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperDropHoliday(c *gin.Context) {
	id, okID := idParam(c, "id")
	if !okID {
		return
	}
	ok(c, s.App.HelperDropHoliday(c, id))
}

func helperDaysOf(c *gin.Context) int {
	d, _ := strconv.Atoi(c.Query("days"))
	return d
}

func (s *Server) adminHelperOverview(c *gin.Context) {
	out, err := s.App.HelperOverview(c, helperDaysOf(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperMisses(c *gin.Context) {
	out, err := s.App.HelperMisses(c, helperDaysOf(c), c.Query("side"), c.Query("lang"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (s *Server) adminHelperIgnore(c *gin.Context) {
	var in struct {
		Asks []int64 `json:"asks"`
	}
	if !bind(c, &in) {
		return
	}
	n, err := s.App.HelperIgnoreMisses(c, in.Asks)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ignored": n})
}

func (s *Server) adminHelperHardest(c *gin.Context) {
	out, err := s.App.HelperHardest(c, helperDaysOf(c), c.Query("side"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (s *Server) adminHelperAsked(c *gin.Context) {
	out, err := s.App.HelperAsked(c, helperDaysOf(c), c.Query("side"), c.Query("entry"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (s *Server) adminHelperAdded(c *gin.Context) {
	out, err := s.App.HelperAdded(c, c.Query("side"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperAddWord(c *gin.Context) {
	var in app.HelperWordIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HelperAddWord(c, currentUser(c).ID, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperDropWord(c *gin.Context) {
	id, okID := idParam(c, "id")
	if !okID {
		return
	}
	ok(c, s.App.HelperDropWord(c, currentUser(c).ID, id))
}

func (s *Server) adminHelperSaveCard(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var okID bool
		if id, okID = idParam(c, "id"); !okID {
			return
		}
	}
	var in app.HelperCardIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HelperSaveCard(c, currentUser(c).ID, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) adminHelperDropCard(c *gin.Context) {
	id, okID := idParam(c, "id")
	if !okID {
		return
	}
	ok(c, s.App.HelperDropCard(c, currentUser(c).ID, id))
}

func (s *Server) adminHelperTips(c *gin.Context) {
	out, err := s.App.HelperTips(c, helperDaysOf(c), c.Query("side"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out, "rules": gin.H{"shown": app.TipPauseShown, "ignored": app.TipPauseIgnored}})
}

func (s *Server) adminHelperPauseTip(c *gin.Context) {
	paused := strings.HasSuffix(c.Request.URL.Path, "/pause")
	ok(c, s.App.HelperPauseTip(c, currentUser(c).ID, c.Param("tip"), paused))
}
