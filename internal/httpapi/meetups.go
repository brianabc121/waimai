package httpapi

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 活动召集 (internal/app/meetups*.go, docs/MEETUP_DESIGN.md §14.3): the
// plaza's channel and a meetup's page are open to all; starting one,
// signing up and the host's list are a customer's; the tab "活动" is the
// platform's. People are named by their community pages' numbers.

func (s *Server) meetupRoutes(api, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/meetups", s.limit(s.mallLimit), s.cdnImages, s.meetupList)
	api.GET("/meetups/:code", s.limit(s.mallLimit), s.meetupPage)
	api.GET("/customer/meetups/quota", s.meetupQuota)
	api.GET("/customer/my-meetups", s.myMeetups)
	api.POST("/customer/meetups", w, s.createMeetup)
	api.GET("/customer/meetups/:id", s.meetupOwn)
	api.PATCH("/customer/meetups/:id", w, s.editMeetup)
	api.POST("/customer/meetups/:id/cancel", w, s.cancelMeetup)
	api.POST("/customer/meetups/:id/go", w, s.meetupGo)
	api.POST("/customer/meetups/:id/extend", w, s.meetupExtend)
	api.POST("/customer/meetups/:id/link", w, s.meetupNewLink)
	api.POST("/customer/meetups/:id/join", w, s.joinMeetup)
	api.PUT("/customer/meetups/:id/interest", w, s.meetupInterest)
	api.POST("/customer/meetups/:id/leave", w, s.leaveMeetup)
	api.POST("/customer/meetups/:id/move", w, s.meetupMoveAnswer)
	api.PUT("/customer/meetups/:id/hidden", w, s.meetupHidden)
	api.GET("/customer/meetups/:id/people", s.meetupPeople)
	api.POST("/customer/meetups/:id/people/:handle/:what", w, s.meetupDecide)
	// the day and after (第二批①)
	api.GET("/customer/meetups/:id/checkin-code", s.meetupCheckinCode)
	api.POST("/customer/meetups/:id/checkin", w, s.meetupCheckIn)
	api.POST("/customer/meetups/:id/pass", w, s.meetupPass)
	api.POST("/customer/meetups/:id/noshow-note", w, s.meetupNoShowNote)
	api.POST("/customer/meetups/:id/shots", w, s.meetupShoot)
	api.PUT("/customer/meetups/:id/shots/:post/fold", w, s.meetupFoldShot)
	// held again, every week, its group (第二批②)
	api.POST("/customer/meetups/:id/group", w, s.meetupGroup)
	api.POST("/customer/meetups/:id/group/keep", w, s.meetupGroupKeep)
	api.POST("/customer/own-groups/:id/meetup-stay", w, s.meetupGroupStay)
	// check-in the host's choice, its group before signing up (第四批①)
	api.PUT("/customer/meetups/:id/checkin-on", w, s.meetupCheckinOn)
	api.POST("/customer/meetups/:id/group/join", w, s.meetupGroupJoin)
	api.POST("/customer/meetups/:id/group/ask/withdraw", w, s.meetupGroupWithdraw)
	api.GET("/customer/meetups/:id/group/asks", s.meetupGroupAsks)
	api.POST("/customer/meetups/:id/group/asks/:rid/:what", w, s.meetupGroupAskDecide)
	api.GET("/customer/meetups/:id/group/people", s.meetupGroupPeople)
	api.PUT("/customer/meetups/:id/again-off", w, s.meetupAgainOff)
	api.POST("/customer/meetups/:id/series", w, s.meetupSeries)

	admin.GET("/community/meetups", s.adminMeetups)
	admin.GET("/community/meetups/:id", s.adminMeetup)
	admin.POST("/community/meetups/:id/block-host", s.adminMeetupBlock)
	admin.GET("/community/meetup-rules", s.meetupRules)
	admin.PUT("/community/meetup-rules", s.saveMeetupRules)
	admin.GET("/community/meetup-countries", s.meetupCountries)
	admin.PUT("/community/meetup-countries", s.setMeetupCountry)
	admin.GET("/community/meetup-noshows", s.adminNoShows)
	admin.POST("/community/meetup-noshows/:id/:customer", s.adminDecideNoShow)
}

func (s *Server) meetupList(c *gin.Context) {
	q := app.MeetupQuery{Viewer: s.viewer(c).CustomerID, At: position(c), PlazaID: queryInt(c, "plaza"), Sort: c.Query("sort"),
		Day: c.Query("day"), Category: c.Query("cat"), Free: c.Query("free") == "1", Who: c.Query("who"), Open: c.Query("open") == "1",
		Past: c.Query("past") == "1", Q: app.SearchText(c.Query("q"), 60), Offset: offsetOf(c), Country: c.Query("country"), Map: c.Query("map") == "1"}
	if codes := c.Query("codes"); codes != "" {
		q.Codes = strings.Split(codes, ",")
	}
	out, err := s.App.Meetups(c, q)
	reply(c, out, err)
}

func (s *Server) meetupPage(c *gin.Context) {
	v := s.viewer(c)
	out, err := s.App.MeetupByCode(c, v.CustomerID, c.Param("code"), v.Lang, position(c))
	reply(c, out, err)
}

func (s *Server) meetupQuota(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MeetupQuotaOf(c, cu.ID, c.Query("country"))
		reply(c, out, err)
	}
}

func (s *Server) myMeetups(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MyMeetups(c, cu.ID, c.Query("tab"), offsetOf(c))
		reply(c, out, err)
	}
}

func (s *Server) createMeetup(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.MeetupIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.CreateMeetup(c, cu.ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

// myMeetup is the signed-in customer and the meetup of the path.
func (s *Server) myMeetup(c *gin.Context) (int64, int64, bool) {
	cu, ok := s.me(c)
	if !ok {
		return 0, 0, false
	}
	id, ok := idParam(c, "id")
	return cu.ID, id, ok
}

func (s *Server) meetupOwn(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		out, err := s.App.MeetupByID(c, app.CardViewer{Kind: "customer", CustomerID: cid}, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) editMeetup(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in app.MeetupIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.EditMeetup(c, cid, id, in))
}

func (s *Server) cancelMeetup(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CancelMeetup(c, cid, id, in.Note))
}

func (s *Server) meetupGo(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.GoAnyway(c, cid, id))
	}
}

func (s *Server) meetupExtend(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		ClosesAt time.Time `json:"closes_at"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ExtendMeetup(c, cid, id, in.ClosesAt))
}

func (s *Server) meetupNewLink(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		code, err := s.App.NewMeetupLink(c, cid, id)
		reply(c, gin.H{"code": code}, err)
	}
}

func (s *Server) joinMeetup(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in app.MeetupJoinIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.JoinMeetup(c, cid, id, in)
	reply(c, out, err)
}

func (s *Server) meetupInterest(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		On   bool   `json:"on"`
		Code string `json:"code"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.InterestMeetup(c, cid, id, in.Code, in.On))
}

func (s *Server) leaveMeetup(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.LeaveMeetup(c, cid, id))
	}
}

func (s *Server) meetupMoveAnswer(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Stay bool `json:"stay"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AnswerMove(c, cid, id, in.Stay))
}

func (s *Server) meetupHidden(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Hidden bool `json:"hidden"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetMeetupHidden(c, cid, id, in.Hidden))
}

func (s *Server) meetupPeople(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		list, err := s.App.MeetupPeople(c, cid, id)
		reply(c, gin.H{"people": list}, err)
	}
}

func (s *Server) meetupDecide(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		switch what := c.Param("what"); what {
		case "arrived", "noshow", "clear":
			reply(c, gin.H{"ok": true}, s.App.MeetupMark(c, cid, id, c.Param("handle"), what))
		default:
			reply(c, gin.H{"ok": true}, s.App.MeetupDecide(c, cid, id, c.Param("handle"), what))
		}
	}
}

func (s *Server) meetupCheckinCode(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		out, err := s.App.CheckinCode(c, cid, id)
		reply(c, out, err)
	}
}

func (s *Server) meetupCheckIn(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Token string `json:"token"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CheckIn(c, cid, id, in.Token))
}

func (s *Server) meetupPass(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Pass string `json:"pass"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.CheckInPass(c, cid, id, in.Pass)
	reply(c, out, err)
}

func (s *Server) meetupNoShowNote(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SayNoShow(c, cid, id, in.Note))
}

func (s *Server) meetupShoot(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in app.MeetupShotIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.ShootMeetup(c, cid, id, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) meetupFoldShot(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	if !ok {
		return
	}
	post, ok := idParam(c, "post")
	var in struct {
		Folded bool `json:"folded"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FoldShot(c, cid, id, post, in.Folded))
}

// ---- the platform ----

func (s *Server) adminMeetups(c *gin.Context) {
	out, err := s.App.AdminMeetups(c, c.Query("tab"), c.Query("q"), c.Query("country"), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) adminMeetup(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminMeetupOf(c, id)
		reply(c, out, err)
	}
}

func (s *Server) adminMeetupBlock(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Days int    `json:"days"`
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockMeetupHost(c, adminActor(c), id, in.Days, in.Note))
}

func (s *Server) adminNoShows(c *gin.Context) {
	list, more, err := s.App.AdminNoShows(c, c.Query("tab"), offsetOf(c))
	reply(c, gin.H{"noshows": list, "more": more}, err)
}

func (s *Server) adminDecideNoShow(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	customer, ok := idParam(c, "customer")
	var in struct {
		Lift bool   `json:"lift"`
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideNoShow(c, adminActor(c), id, customer, in.Lift, in.Note))
}

func (s *Server) meetupRules(c *gin.Context) {
	r, err := s.App.MeetupRulesOf(c)
	reply(c, r, err)
}

func (s *Server) saveMeetupRules(c *gin.Context) {
	// a number the page does not send stays as it is
	in, err := s.App.MeetupRulesOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveMeetupRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) meetupCountries(c *gin.Context) {
	list, err := s.App.MeetupCountries(c)
	reply(c, gin.H{"countries": list}, err)
}

func (s *Server) setMeetupCountry(c *gin.Context) {
	var in struct {
		CountryCode string `json:"country_code"`
		Mode        string `json:"mode"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetMeetupCountry(c, adminActor(c), strings.TrimSpace(in.CountryCode), in.Mode))
}

func (s *Server) meetupGroup(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in app.MeetupGroupSet
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetMeetupGroupWith(c, cid, id, in))
}

func (s *Server) meetupCheckinOn(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetMeetupCheckin(c, cid, id, in.On))
}

func (s *Server) meetupGroupJoin(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in app.MeetupGroupIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.JoinMeetupGroup(c, cid, id, in)
	reply(c, out, err)
}

func (s *Server) meetupGroupWithdraw(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.WithdrawMeetupGroupAsk(c, cid, id))
	}
}

func (s *Server) meetupGroupAsks(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		list, err := s.App.MeetupGroupAsks(c, cid, id)
		reply(c, gin.H{"asks": list}, err)
	}
}

func (s *Server) meetupGroupAskDecide(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	what := c.Param("what")
	if what != "approve" && what != "decline" {
		fail(c, app.ErrValidation("approve or decline"))
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideMeetupGroupAsk(c, cid, id, rid, what == "approve"))
}

func (s *Server) meetupGroupPeople(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		out, err := s.App.MeetupGroupPeopleOf(c, cid, id)
		reply(c, out, err)
	}
}

func (s *Server) meetupGroupKeep(c *gin.Context) {
	if cid, id, ok := s.myMeetup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.KeepMeetupGroup(c, cid, id))
	}
}

func (s *Server) meetupGroupStay(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Stay bool `json:"stay"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StayInMeetupGroup(c, cu.ID, id, in.Stay))
}

func (s *Server) meetupAgainOff(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Off bool `json:"off"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetMeetupAgainOff(c, cid, id, in.Off))
}

func (s *Server) meetupSeries(c *gin.Context) {
	cid, id, ok := s.myMeetup(c)
	var in struct {
		Do string `json:"do"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MeetupSeriesDo(c, cid, id, in.Do))
}
