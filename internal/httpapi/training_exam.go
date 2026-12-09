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
		WrongClear int `json:"wrong_clear"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"wrong_clear": in.WrongClear}, h.s.App.SetWrongClear(c, currentUser(c), bid, in.WrongClear))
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
