package httpapi

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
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
	// the third batch's second half (§5.1, §8.2): Excel, AI drafts, analysis
	auth.GET(b+"/bank/template", h.bankTemplate)
	auth.POST(b+"/bank/import", h.bankImport)
	auth.POST(b+"/bank/ai", h.bankAI)
	auth.POST(b+"/bank/keep", h.bankKeep)
	auth.GET(b+"/exams/:id/analysis", h.examAnalysis)
	auth.GET(b+"/exam-scores/export", h.examScoresExport)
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
		out, err := h.s.App.SubmitExam(c, currentUser(c), id, c.Query("lang"), c.Query("device"))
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

// bankTemplate is an empty sheet of questions with three rows as examples.
func (h trainingHandlers) bankTemplate(c *gin.Context) {
	if _, ok := h.scope(c, true); !ok {
		return
	}
	w := words(c)
	rows := [][]any{
		{"章节 Chapter", "题型 Kind", "题目 Question", "选项A", "选项B", "选项C", "选项D", "选项E", "选项F", "答案 Answer", "解析 Explanation", "只考不练 Exam only"},
		{w("开店检查", "Opening checks"), w("判断", "yesno"), w("开店前先洗手 20 秒", "Wash hands for 20 seconds before opening"), "", "", "", "", "", "",
			w("对", "yes"), w("手上的细菌会进到食物里", "Germs on hands get into food"), ""},
		{w("开店检查", "Opening checks"), w("单选", "one"), w("冷藏柜应该是几度？", "How cold is the fridge?"), w("0–4 度", "0–4 °C"),
			w("5–8 度", "5–8 °C"), w("10 度以上", "10 °C or more"), "", "", "", "A", "", ""},
		{"", w("多选", "many"), w("哪些每天都要清洁？", "What is cleaned every day?"), w("地面", "The floor"), w("冰箱把手", "Fridge handles"),
			w("天花板", "The ceiling"), "", "", "", "AB", "", w("是", "yes")},
	}
	notes := [][]any{
		{w("怎么填", "How to fill it in")},
		{w("章节：手册的标题，和培训手册里一样；空着或写“其他”＝不属于哪份手册", "Chapter: a manual's title as in the training manuals; empty or 其他 for no manual")},
		{w("题型：判断、单选、多选", "Kind: yesno (判断), one (单选), many (多选)")},
		{w("选项：单选、多选写 2–6 个，从选项A 开始连着写；判断题不写选项", "Options: 2 to 6 for one and many, from A on without gaps; none for yesno")},
		{w("答案：判断写“对”或“错”；单选写一个字母（A）；多选写几个字母（AC）", "Answer: yes or no for yesno; one letter (A) for one; letters (AC) for many")},
		{w("只考不练：写“是”的题只在正式考试里出", "Exam only: yes asks it in exams only")},
		{w("图片导入后在题库里给题目加", "Pictures are added in the bank after the import")},
	}
	sendXLSX(c, "question-bank", xlsx.Sheet{Name: w("题库", "Questions"), Rows: rows}, xlsx.Sheet{Name: w("说明", "Notes"), Rows: notes})
}

func (h trainingHandlers) bankImport(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	body, ok := readImportFile(c)
	if !ok {
		return
	}
	out, err := h.s.App.ImportBankSheet(c, currentUser(c), bid, body, c.Query("apply") == "1")
	reply(c, out, err)
}

func (h trainingHandlers) bankAI(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in app.BankAIIn
	if bind(c, &in) {
		out, err := h.s.App.TrainingBankAI(c, currentUser(c), bid, in)
		reply(c, out, err)
	}
}

func (h trainingHandlers) bankKeep(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if bind(c, &in) {
		n, err := h.s.App.KeepBankDrafts(c, currentUser(c), bid, in.IDs)
		reply(c, gin.H{"kept": n}, err)
	}
}

func (h trainingHandlers) examAnalysis(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		out, err := h.s.App.ExamAnalysisOf(c, currentUser(c), bid, id)
		reply(c, out, err)
	}
}

// examScoresExport: the scores, each person and exam a row, and each
// question of each exam with its share right (§8.2 导出 Excel).
func (h trainingHandlers) examScoresExport(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	table, rates, err := h.s.App.ExamScoresExport(c, currentUser(c), bid)
	if err != nil {
		fail(c, err)
		return
	}
	w := words(c)
	state := func(x app.ExamCell) string {
		switch {
		case !x.Active && x.Best == nil:
			return w("不用考", "not asked")
		case x.State == "passed" && x.Expired:
			return w("已过期", "expired")
		case x.State == "passed":
			return w("合格", "passed")
		case x.Renew && !x.Overdue:
			return w("复考", "retake")
		case x.State == "open":
			return w("考试中", "taking it")
		case x.Overdue:
			return w("逾期", "overdue")
		case x.State == "new":
			return w("未考", "not yet")
		}
		return w("没过", "not passed")
	}
	scores := [][]any{{w("员工", "Staff"), w("考试", "Exam"), w("状态", "Status"), w("最高分", "Best"), w("考了几次", "Tries"),
		w("截止", "Due"), w("合格日期", "Passed on"), w("有效到", "Valid to"), w("离开页面超过 3 次", "Left the page over 3 times")}}
	for _, p := range table.People {
		for _, e := range table.Exams {
			x, ok := p.Cells[fmt.Sprint(e.ID)]
			if !ok {
				continue
			}
			var best, due, passed, valid, flag any
			if x.Best != nil {
				best = *x.Best
			}
			if x.DueOn != nil {
				due = *x.DueOn
			}
			if x.PassedOn != nil && (x.State == "passed" || x.Renew) {
				passed = *x.PassedOn
			}
			if x.ValidTo != nil {
				valid = *x.ValidTo
			}
			if x.Flag {
				flag = w("是", "yes")
			}
			scores = append(scores, []any{p.Name, e.Title, state(x), best, x.Tries, due, passed, valid, flag})
		}
	}
	kind := map[string]string{"yesno": w("判断", "Yes/no"), "one": w("单选", "One answer"), "many": w("多选", "Several answers")}
	qs := [][]any{{w("考试", "Exam"), w("题型", "Kind"), w("题目", "Question"), w("手册", "Manual"), w("答了几次", "Answered"),
		w("答对", "Right"), w("正确率", "Share right")}}
	for _, r := range rates {
		var rate any
		if r.Asked > 0 {
			rate = fmt.Sprintf("%d%%", (r.Rights*200+r.Asked)/(r.Asked*2))
		}
		qs = append(qs, []any{r.Exam, kind[r.Kind], r.Text, r.ManualTitle, r.Asked, r.Rights, rate})
	}
	sendXLSX(c, "exam-scores-"+time.Now().Format("20060102"), xlsx.Sheet{Name: w("成绩", "Scores"), Rows: scores},
		xlsx.Sheet{Name: w("每题正确率", "Questions"), Rows: qs})
}
