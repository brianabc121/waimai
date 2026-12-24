package httpapi

import (
	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// 个人发布招聘 (docs/OPEN_HIRING_DESIGN.md §9, §13.3): a person's jobs and
// the applications to them, from their customer account ("我的招聘"); the
// platform's list of the people who post jobs.

func (s *Server) hirePersonRoutes(api, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	h := "/customer/hire"
	api.GET(h+"/form", s.personHireForm)
	api.POST(h+"/rules", w, s.takeHireRules)
	api.POST(h+"/check", w, s.personHireCheck)
	api.GET(h+"/posts", s.myHiringJobs)
	api.POST(h+"/posts", w, s.createPersonJob)
	api.GET(h+"/posts/:id", s.myHiringJob)
	api.PUT(h+"/posts/:id", w, s.editPersonJob)
	api.DELETE(h+"/posts/:id", w, s.deleteMyJob)
	api.POST(h+"/posts/:id/phase", w, s.myJobPhase)
	api.POST(h+"/posts/:id/renew", w, s.renewMyJob)
	api.GET(h+"/applications", s.myHiringApplications)
	api.GET(h+"/applications/:id", s.myHiringApplication)
	api.POST(h+"/applications/:id/messages", w, s.hiringDealSend)
	api.POST(h+"/applications/:id/messages/:mid/recall", w, s.dealRecallBy(s.hiringThread))
	api.PUT(h+"/applications/:id/messages/:mid/reaction", w, s.dealReactBy(s.hiringThread))
	api.POST(h+"/applications/:id/read", s.hiringDealRead)
	api.GET(h+"/applications/:id/messages/:mid/receipt", s.dealReceipt(s.hiringThread))
	api.POST(h+"/applications/:id/reacts-seen", s.dealReactsSeen(s.hiringThread))
	api.POST(h+"/applications/:id/typing", w, s.hiringDealTyping)
	api.POST(h+"/applications/:id/block", w, s.hiringDealBlock)
	api.POST(h+"/applications/:id/report", s.limit(s.reportLimit), s.hiringDealReport)
	api.POST(h+"/applications/:id/interview", w, s.myHiringInterview)
	api.GET(h+"/applications/:id/meet-spots", s.myHiringMeetSpots)
	api.POST(h+"/applications/:id/reject", w, s.myHiringReject)
	api.POST(h+"/applications/:id/phone-ask", w, s.myHiringAskPhone)
	api.POST(h+"/applications/:id/hire", w, s.myHiringHire)
	api.POST(h+"/seen", s.myHiringSeen)
	api.GET(h+"/actions", s.myHiringActions)

	admin.GET("/hire/persons", s.hirePersons)
	admin.POST("/hire/persons/:id/off", s.stopPersonHiring)
	admin.POST("/hire/persons/:id/on", s.resumePersonHiring)
}

// myID is the customer and the id in the path.
func (s *Server) myID(c *gin.Context) (cu *app.Customer, id int64, ok bool) {
	if cu, ok = s.me(c); !ok {
		return
	}
	id, ok = idParam(c, "id")
	return
}

func (s *Server) personHireForm(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	lat, lng, ok := place(c)
	if !ok {
		return
	}
	var at *app.LatLng
	if lat != nil {
		at = &app.LatLng{*lat, *lng}
	}
	out, err := s.App.PersonHireFormOf(c, cu.ID, at)
	reply(c, out, err)
}

func (s *Server) takeHireRules(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.TakeHireRules(c, cu.ID))
}

func (s *Server) personHireCheck(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.PersonJobIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.PreviewPersonJob(c, cu.ID, queryInt(c, "id"), in)
	reply(c, out, err)
}

func (s *Server) myHiringJobs(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyHiringJobs(c, cu.ID)
	reply(c, gin.H{"posts": list}, err)
}

func (s *Server) createPersonJob(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.PersonJobIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreatePersonJob(c, cu.ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) myHiringJob(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	out, err := s.App.MyHiringJobOf(c, cu.ID, id)
	reply(c, out, err)
}

func (s *Server) editPersonJob(c *gin.Context) {
	cu, id, ok := s.myID(c)
	var in app.PersonJobIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.EditPersonJob(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) deleteMyJob(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteMyJob(c, cu.ID, id))
}

func (s *Server) myJobPhase(c *gin.Context) {
	cu, id, ok := s.myID(c)
	var in struct {
		Phase string `json:"phase"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetMyJobPhase(c, cu.ID, id, in.Phase))
}

func (s *Server) renewMyJob(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RenewMyJob(c, cu.ID, id))
}

func (s *Server) myHiringApplications(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.MyHiringApplications(c, cu.ID, c.Query("status"), queryInt(c, "job"))
	reply(c, out, err)
}

func (s *Server) myHiringApplication(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	out, err := s.App.MyHiringApplicationOf(c, cu.ID, id)
	reply(c, out, err)
}

// hiringThread is the conversation of an application to one of the
// customer's jobs: they are its other side (seller_id).
func (s *Server) hiringThread(c *gin.Context) (party app.DealParty, thread int64, ok bool) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	t, err := s.App.MyHiringThread(c, cu.ID, id)
	if err != nil {
		fail(c, err)
		return party, 0, false
	}
	return app.DealParty{CustomerID: cu.ID}, t, true
}

func (s *Server) hiringDealSend(c *gin.Context) {
	p, t, ok := s.hiringThread(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.SendDeal(c, p, t, in)
	reply(c, out, err)
}

func (s *Server) hiringDealRead(c *gin.Context) {
	p, t, ok := s.hiringThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, t, to)
		reply(c, r, err)
	}
}

func (s *Server) hiringDealTyping(c *gin.Context) {
	if p, t, ok := s.hiringThread(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DealTyping(typingCtx(c), p, t))
	}
}

func (s *Server) hiringDealBlock(c *gin.Context) {
	p, t, ok := s.hiringThread(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockDeal(c, p, t, in.On))
}

func (s *Server) hiringDealReport(c *gin.Context) {
	cu, _, ok := s.myID(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

func (s *Server) myHiringInterview(c *gin.Context) {
	cu, id, ok := s.myID(c)
	var in app.InterviewIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MyHiringInterview(c, cu.ID, id, in))
}

func (s *Server) myHiringMeetSpots(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	list, err := s.App.MyHiringMeetSpots(c, cu.ID, id)
	reply(c, gin.H{"spots": list}, err)
}

func (s *Server) myHiringReject(c *gin.Context) {
	cu, id, ok := s.myID(c)
	var in struct {
		Reason string `json:"reason"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MyHiringReject(c, cu.ID, id, in.Reason))
}

func (s *Server) myHiringAskPhone(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MyHiringAskPhone(c, cu.ID, id))
}

func (s *Server) myHiringHire(c *gin.Context) {
	cu, id, ok := s.myID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MyHiringHire(c, cu.ID, id))
}

func (s *Server) myHiringSeen(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SeenMyHiring(c, cu.ID))
}

func (s *Server) myHiringActions(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyHiringActions(c, cu.ID)
	reply(c, gin.H{"actions": list}, err)
}

// ---- the platform ----

func (s *Server) hirePersons(c *gin.Context) {
	list, err := s.App.HirePersons(c, c.Query("q"), c.Query("filter"))
	reply(c, gin.H{"persons": list}, err)
}

func (s *Server) stopPersonHiring(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.MuteIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StopPersonHiring(c, adminActor(c), id, in))
}

func (s *Server) resumePersonHiring(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ResumePersonHiring(c, adminActor(c), id))
}
