package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Training exams (docs/TRAINING_EXAM_DESIGN.md §13.2): the question bank
// under the store's training, practice under /work (the workbench's "学习"
// and the back office's "我的学习" both).

func (s *Server) trainingExamRoutes(auth *gin.RouterGroup) {
	h := trainingHandlers{s}
	b := "/merchant/branches/:bid/training"
	auth.GET(b+"/bank", h.bank)
	auth.POST(b+"/bank", h.saveBankQuestion)
	auth.PUT(b+"/bank/:qid", h.saveBankQuestion)
	auth.DELETE(b+"/bank/:qid", h.deleteBankQuestion)
	auth.POST(b+"/bank/files", h.uploadBankPicture)
	auth.PUT(b+"/practice-settings", h.practiceSettings)

	auth.GET("/work/practice", h.practice)
	auth.POST("/work/practice/answers", h.practiceAnswers)
	auth.POST("/work/practice/mark", h.practiceMark)
	auth.GET("/work/practice/daily", h.daily)
	auth.POST("/work/practice/daily/close", h.closeDaily)
	auth.POST("/work/practice/mock", h.saveMock)

	// the exams (second batch, §7, §8)
	auth.GET(b+"/exams", h.exams)
	auth.POST(b+"/exams", h.saveExam)
	auth.GET(b+"/exams/:id", h.exam)
	auth.PUT(b+"/exams/:id", h.saveExam)
	auth.DELETE(b+"/exams/:id", h.deleteExam)
	auth.POST(b+"/exams/:id/publish", h.publishExam)
	auth.POST(b+"/exams/:id/end", h.endExam)
	auth.POST(b+"/exams/:id/copy", h.copyExam)
	auth.POST(b+"/exams/:id/nudge", h.nudgeExam)
	auth.POST(b+"/exams/:id/again", h.examAgain)
	auth.GET(b+"/exams/:id/people/:uid", h.examPerson)
	auth.GET(b+"/exam-scores", h.examScores)
	auth.GET(b+"/exam-tries/:id", h.examTryOf)

	auth.GET("/work/exams", h.myExams)
	auth.POST("/work/exams/:id/start", h.startExam)
	auth.GET("/work/exam-tries/:id", h.examTry)
	auth.PUT("/work/exam-tries/:id/answers", h.examAnswers)
	auth.POST("/work/exam-tries/:id/submit", h.submitExam)
}

func (h trainingHandlers) exams(c *gin.Context) {
	if bid, ok := h.scope(c, true); ok {
		out, err := h.s.App.TrainingExamList(c, currentUser(c), bid)
		reply(c, out, err)
	}
}

func (h trainingHandlers) exam(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		e, manuals, err := h.s.App.TrainingExamOf(c, currentUser(c), bid, id)
		reply(c, gin.H{"exam": e, "manuals": manuals}, err)
	}
}

func (h trainingHandlers) saveExam(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var id int64
	if c.Param("id") != "" {
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.ExamInput
	if bind(c, &in) {
		out, err := h.s.App.SaveTrainingExam(c, currentUser(c), bid, id, in)
		reply(c, out, err)
	}
}

func (h trainingHandlers) deleteExam(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		reply(c, gin.H{"ok": true}, h.s.App.DeleteTrainingExam(c, currentUser(c), bid, id))
	}
}

func (h trainingHandlers) publishExam(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		out, err := h.s.App.PublishTrainingExam(c, currentUser(c), bid, id)
		reply(c, out, err)
	}
}

func (h trainingHandlers) endExam(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		reply(c, gin.H{"ok": true}, h.s.App.EndTrainingExam(c, currentUser(c), bid, id))
	}
}

func (h trainingHandlers) copyExam(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		out, err := h.s.App.CopyTrainingExam(c, currentUser(c), bid, id)
		reply(c, out, err)
	}
}

func (h trainingHandlers) nudgeExam(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		n, err := h.s.App.NudgeTrainingExam(c, currentUser(c), bid, id)
		reply(c, gin.H{"reminded": n}, err)
	}
}

func (h trainingHandlers) examAgain(c *gin.Context) {
	bid, id, ok := h.manualScope(c, true)
	if !ok {
		return
	}
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, h.s.App.ExamGiveAgain(c, currentUser(c), bid, id, in.UserID))
	}
}

func (h trainingHandlers) examPerson(c *gin.Context) {
	bid, id, ok := h.manualScope(c, true)
	if !ok {
		return
	}
	if uid, ok := idParam(c, "uid"); ok {
		out, err := h.s.App.ExamPersonOf(c, currentUser(c), bid, id, uid)
		reply(c, out, err)
	}
}

func (h trainingHandlers) examScores(c *gin.Context) {
	if bid, ok := h.scope(c, true); ok {
		out, err := h.s.App.ExamScoreTable(c, currentUser(c), bid)
		reply(c, out, err)
	}
}

func (h trainingHandlers) examTryOf(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		out, err := h.s.App.ExamTryOf(c, currentUser(c), bid, id, c.Query("lang"))
		reply(c, out, err)
	}
}

func (h trainingHandlers) myExams(c *gin.Context) {
	out, err := h.s.App.MyExams(c, currentUser(c), c.Query("lang"))
	reply(c, out, err)
}

func (h trainingHandlers) startExam(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := h.s.App.StartExamOn(c, currentUser(c), id, c.Query("lang"), c.Query("device"))
		reply(c, out, err)
	}
}

func (h trainingHandlers) examTry(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := h.s.App.ExamTryOn(c, currentUser(c), id, c.Query("lang"), c.Query("device"))
		reply(c, out, err)
	}
}

func (h trainingHandlers) examAnswers(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.ExamAnswers
	if bind(c, &in) {
		out, err := h.s.App.SaveExamAnswers(c, currentUser(c), id, in)
		reply(c, out, err)
	}
}

func (h trainingHandlers) submitExam(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := h.s.App.SubmitExam(c, currentUser(c), id, c.Query("lang"))
		reply(c, out, err)
	}
}

func (h trainingHandlers) bank(c *gin.Context) {
	if bid, ok := h.scope(c, true); ok {
		out, err := h.s.App.TrainingBankOf(c, currentUser(c), bid)
		reply(c, out, err)
	}
}

func (h trainingHandlers) saveBankQuestion(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var id int64
	if c.Param("qid") != "" {
		if id, ok = idParam(c, "qid"); !ok {
			return
		}
	}
	var in app.BankQuestionInput
	if bind(c, &in) {
		out, err := h.s.App.SaveBankQuestion(c, currentUser(c), bid, id, in)
		reply(c, out, err)
	}
}

func (h trainingHandlers) deleteBankQuestion(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	if id, ok := idParam(c, "qid"); ok {
		reply(c, gin.H{"ok": true}, h.s.App.DeleteBankQuestion(c, currentUser(c), bid, id))
	}
}

func (h trainingHandlers) uploadBankPicture(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	actor := uploadActor(c, "staff")
	actor.Branch = bid
	up, ok := incoming(c, actor, app.TrainingProxyMax, "a file sent this way is at most 50 MB")
	if !ok {
		return
	}
	out, err := h.s.App.UploadBankPicture(c, currentUser(c), bid, c.Query("name"), up)
	reply(c, out, err)
}

func (h trainingHandlers) practiceSettings(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		WrongClear *int  `json:"wrong_clear"`
		Daily      *bool `json:"daily"`
	}
	if !bind(c, &in) {
		return
	}
	if in.WrongClear != nil {
		if err := h.s.App.SetWrongClear(c, currentUser(c), bid, *in.WrongClear); err != nil {
			reply(c, nil, err)
			return
		}
	}
	if in.Daily != nil {
		if err := h.s.App.SetPracticeDaily(c, currentUser(c), bid, *in.Daily); err != nil {
			reply(c, nil, err)
			return
		}
	}
	reply(c, gin.H{"wrong_clear": in.WrongClear, "daily": in.Daily}, nil)
}

func (h trainingHandlers) daily(c *gin.Context) {
	d, err := h.s.App.DailyOf(c, currentUser(c))
	reply(c, gin.H{"daily": d}, err)
}

func (h trainingHandlers) closeDaily(c *gin.Context) {
	var in struct {
		Day string `json:"day"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, h.s.App.CloseDaily(c, currentUser(c), in.Day))
	}
}

func (h trainingHandlers) saveMock(c *gin.Context) {
	var in app.MockInput
	if bind(c, &in) {
		out, err := h.s.App.SaveMock(c, currentUser(c), in)
		reply(c, out, err)
	}
}

func (h trainingHandlers) practice(c *gin.Context) {
	out, err := h.s.App.Practice(c, currentUser(c), c.Query("lang"))
	reply(c, out, err)
}

func (h trainingHandlers) practiceAnswers(c *gin.Context) {
	var in struct {
		Answers []app.PracticeAnswer `json:"answers"`
	}
	if bind(c, &in) {
		mine, err := h.s.App.PracticeAnswers(c, currentUser(c), in.Answers)
		reply(c, gin.H{"mine": mine}, err)
	}
}

func (h trainingHandlers) practiceMark(c *gin.Context) {
	var in struct {
		Key  string `json:"key"`
		Star *bool  `json:"star"`
		Out  bool   `json:"out"`
	}
	if bind(c, &in) {
		m, err := h.s.App.PracticeMark(c, currentUser(c), in.Key, in.Star, in.Out)
		reply(c, m, err)
	}
}
