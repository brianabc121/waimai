package httpapi

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 求职招聘 (internal/app/hire*.go, deals.go, docs/SECONDHAND_JOBS_DESIGN.md
// §7, §16.2): the channel and its jobs for anyone; the job card, applying
// and the application's conversation for customers; the store's jobs and
// applications under "员工 → 招聘"; the platform's settings of the two
// channels and its page of hiring stores.

var pHire = need(app.PermHireManage)

func (s *Server) hireRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/jobs/industries", s.browse, s.jobIndustries)
	api.GET("/jobs", s.browse, s.cdnImages, s.jobs)
	api.GET("/jobs/map", s.browse, s.jobsMap)
	api.GET("/jobs/gigs", s.browse, s.cdnImages, s.jobGigs)
	api.GET("/jobs/cards", s.browse, s.cdnImages, s.jobCards)
	api.GET("/jobs/:id", s.browse, s.cdnImages, s.jobDetail)
	api.GET("/stores/:slug/jobs", s.storeJobs)
	api.POST("/jobs/:id/report", s.limit(s.reportLimit), s.reportJob)
	api.GET("/customer/seeker-card", s.mySeekerCard)
	api.PUT("/customer/seeker-card", w, s.saveSeekerCard)
	api.PUT("/customer/seeker-card/alerts", w, s.setJobAlerts)
	api.PUT("/customer/jobs/:id/fav", w, s.favJob)
	api.GET("/customer/job-favs", s.cdnImages, s.myJobFavs)
	api.POST("/customer/jobs/:id/apply", w, s.applyJob)
	api.POST("/customer/jobs/:id/ask", w, s.askJob)
	api.GET("/customer/job-applications", s.myJobApplications)
	api.GET("/customer/job-applications/:id", s.myApplication)
	api.POST("/customer/job-applications/:id/withdraw", w, s.withdrawApplication)
	api.POST("/customer/job-applications/:id/interview-reply", w, s.replyInterview)
	api.POST("/customer/job-applications/:id/share-phone", w, s.sharePhone)
	api.POST("/customer/job-applications/:id/messages", w, s.myDealSend)
	api.POST("/customer/job-applications/:id/messages/:mid/recall", w, s.dealRecallBy(s.myThread))
	api.PUT("/customer/job-applications/:id/messages/:mid/reaction", w, s.dealReactBy(s.myThread))
	api.POST("/customer/job-applications/:id/read", s.myDealRead)
	api.GET("/customer/job-applications/:id/messages/:mid/receipt", s.dealReceipt(s.myThread))
	api.POST("/customer/job-applications/:id/reacts-seen", s.dealReactsSeen(s.myThread))
	api.POST("/customer/job-applications/:id/block", w, s.myDealBlock)
	api.POST("/customer/job-applications/:id/report", s.limit(s.reportLimit), s.myDealReport)
	api.GET("/customer/deals/unread", s.myDealUnread)

	b := "/merchant/branches/:bid/hire"
	auth.GET(b+"/form", s.hireForm)
	auth.POST(b+"/check", s.hireCheck)
	auth.POST(b+"/write", s.writeJob)
	auth.GET(b+"/posts", s.hirePosts)
	auth.POST(b+"/posts", s.createJob)
	auth.GET(b+"/posts/:id", s.hirePost)
	auth.PUT(b+"/posts/:id", s.editJob)
	auth.DELETE(b+"/posts/:id", s.deleteJob)
	auth.POST(b+"/posts/:id/phase", s.jobPhase)
	auth.POST(b+"/posts/:id/renew", s.renewJob)
	auth.GET(b+"/applications", s.storeApplications)
	auth.GET(b+"/applications/:id", s.storeApplication)
	auth.POST(b+"/applications/:id/messages", s.storeDealSend)
	auth.POST(b+"/applications/:id/messages/:mid/recall", s.dealRecallBy(s.storeThread))
	auth.PUT(b+"/applications/:id/messages/:mid/reaction", s.dealReactBy(s.storeThread))
	auth.POST(b+"/applications/:id/read", s.storeDealRead)
	auth.GET(b+"/applications/:id/messages/:mid/receipt", s.dealReceipt(s.storeThread))
	auth.POST(b+"/applications/:id/reacts-seen", s.dealReactsSeen(s.storeThread))
	auth.PUT(b+"/applications/:id/mark", s.storeDealMark)
	auth.POST(b+"/applications/read-all", s.storeDealReadAll)
	auth.POST(b+"/applications/:id/block", s.storeDealBlock)
	auth.POST(b+"/applications/:id/report", s.storeDealReport)
	auth.POST(b+"/applications/:id/interview", s.setInterview)
	auth.POST(b+"/applications/:id/reject", s.rejectApplication)
	auth.POST(b+"/applications/:id/phone-ask", s.askPhone)
	auth.GET(b+"/applications/:id/hire-draft", s.hireDraft)
	auth.POST(b+"/applications/:id/hire", s.hireApplicant)
	auth.POST(b+"/seen", s.hireSeen)
	auth.GET(b+"/actions", s.hireActions)
	auth.POST(b+"/actions/:id/appeal", s.hireAppeal)

	admin.GET("/channels", s.channelSettings)
	admin.PUT("/channels/rules", s.saveChannelRules)
	admin.PUT("/channels/countries/:code", s.saveChannelCountry)
	admin.POST("/channels/min-wages", s.saveMinWage)
	admin.PUT("/channels/min-wages/:id", s.saveMinWage)
	admin.DELETE("/channels/min-wages/:id", s.deleteMinWage)
	admin.PUT("/channels/hire-tree", s.saveHireTree)
	admin.GET("/hire/stores", s.hireStores)
	admin.POST("/hire/stores/:id/off", s.stopHiring)
	admin.POST("/hire/stores/:id/on", s.resumeHiring)
}

// place reads ?lat=&lng=; both or neither.
func place(c *gin.Context) (lat, lng *float64, ok bool) {
	if c.Query("lat") == "" && c.Query("lng") == "" {
		return nil, nil, true
	}
	la, e1 := strconv.ParseFloat(c.Query("lat"), 64)
	ln, e2 := strconv.ParseFloat(c.Query("lng"), 64)
	if e1 != nil || e2 != nil || !latLngOK(la, ln) {
		fail(c, app.ErrValidation("invalid coordinates"))
		return nil, nil, false
	}
	return &la, &ln, true
}

// latLngOK says a point is on the map: a number (NaN fails every range
// test, review 5b80f72 B30-12), within ±90 and ±180.
func latLngOK(lat, lng float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lng) && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

func (s *Server) customerID(c *gin.Context) int64 {
	if cu, err := s.customer(c); err == nil {
		return cu.ID
	}
	return 0
}

// ---- anyone ----

func (s *Server) jobs(c *gin.Context) {
	if q, ok := s.jobQuery(c); ok {
		out, err := s.App.Jobs(c, q)
		reply(c, out, err)
	}
}

// jobsMap is the channel's map: a pin a store, a circle a person's job.
func (s *Server) jobsMap(c *gin.Context) {
	if q, ok := s.jobQuery(c); ok {
		out, err := s.App.JobsOnMap(c, q)
		reply(c, out, err)
	}
}

// jobGigs is the calendar of one-off jobs.
func (s *Server) jobGigs(c *gin.Context) {
	if q, ok := s.jobQuery(c); ok {
		out, err := s.App.JobGigs(c, q)
		reply(c, out, err)
	}
}

// jobCards are the cards of ?ids=1,2,3: a pin's of the map.
func (s *Server) jobCards(c *gin.Context) {
	lat, lng, ok := place(c)
	if !ok {
		return
	}
	var ids []int64
	for _, x := range strings.Split(c.Query("ids"), ",") {
		if id, err := strconv.ParseInt(x, 10, 64); err == nil && id > 0 && len(ids) < 20 {
			ids = append(ids, id)
		}
	}
	list, err := s.App.JobsByID(c, s.customerID(c), ids, lat, lng)
	reply(c, gin.H{"jobs": list}, err)
}

// jobQuery reads what the channel's page asks for: its filters, order and
// place, the part of the map (box=s,w,n,e), and who reads it.
func (s *Server) jobQuery(c *gin.Context) (app.JobQuery, bool) {
	lat, lng, ok := place(c)
	if !ok {
		return app.JobQuery{}, false
	}
	q := app.JobQuery{CustomerID: s.customerID(c), Box: boxQuery(c), Lat: lat, Lng: lng, Cat: c.Query("cat"), Ind: c.Query("ind"), Poster: c.Query("poster"), Q: c.Query("q"), Sort: c.Query("sort"), Kind: c.Query("kind"),
		Lang: c.Query("lang"), MinUnit: c.Query("min_unit"), Offset: offsetOf(c)}
	q.Q = app.SearchText(q.Q, 60)
	if p := c.Query("perks"); p != "" {
		q.Perks = strings.Split(p, ",")
		if len(q.Perks) > 5 {
			q.Perks = q.Perks[:5]
		}
	}
	q.MinPay = queryInt(c, "min_pay")
	q.DistKm = int(queryInt(c, "km"))
	q.PlazaID, q.Far = queryInt(c, "plaza"), c.Query("far") == "1"
	q.Ads, q.Seen = c.Query("ads") == "1", seenQuery(c)
	return q, true
}

func (s *Server) jobDetail(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	lat, lng, ok := place(c)
	if !ok {
		return
	}
	out, err := s.App.JobOf(c, id, s.customerID(c), lat, lng)
	reply(c, out, err)
}

// jobIndustries is the industries and their kinds of job on offer, in the
// platform's order (docs/OPEN_HIRING_DESIGN.md §5.1): the channel's row of
// industries, the forms' two-level picker, the seeker card's tabs.
func (s *Server) jobIndustries(c *gin.Context) {
	tree, err := s.App.HireTreeOf(c, false)
	s.briefly(c, tree, err)
}

func (s *Server) storeJobs(c *gin.Context) {
	list, m, err := s.App.StoreHiring(c, c.Param("slug"))
	reply(c, gin.H{"jobs": list, "merchant": m}, err)
}

func (s *Server) reportJob(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	in.Kind, in.ID = "job", id
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID}, in))
}

// ---- the applicant ----

func (s *Server) mySeekerCard(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	card, err := s.App.SeekerCardOf(c, cu.ID)
	if err != nil {
		reply(c, nil, err)
		return
	}
	// the kinds of job on offer, in the platform's order: the card page's
	// tiles, under their industries' tabs
	tree, err := s.App.HireTreeOf(c, false)
	if err != nil {
		reply(c, nil, err)
		return
	}
	codes := make([]string, len(tree.Cats))
	for i, k := range tree.Cats {
		codes[i] = k.Code
	}
	reply(c, gin.H{"card": card, "cats": codes, "tree": tree}, nil)
}

func (s *Server) saveSeekerCard(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.SeekerCard
	if !ok || !bind(c, &in) {
		return
	}
	// ?create=1: the three quick steps, which make a first card and never write over one
	card, err := s.App.SaveSeekerCard(c, cu.ID, in, c.Query("create") == "1")
	reply(c, gin.H{"card": card}, err)
}

// setJobAlerts is 有新的告诉我 of the reader's job card, for a city.
func (s *Server) setJobAlerts(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		On    bool  `json:"on"`
		Plaza int64 `json:"plaza"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"on": in.On}, s.App.SetJobAlerts(c, cu.ID, in.Plaza, in.On))
}

func (s *Server) favJob(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"on": in.On}, s.App.FavJob(c, cu.ID, id, in.On))
}

func (s *Server) myJobFavs(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyJobFavs(c, cu.ID)
		reply(c, gin.H{"jobs": list}, err)
	}
}

func (s *Server) applyJob(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ApplyIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.Apply(c, cu.ID, id, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

// askJob: {"q": "open"|"start"|"live"} (hire_ask.go)
func (s *Server) askJob(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in struct {
		Q string `json:"q"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.AskJob(c, cu.ID, id, in.Q, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) myJobApplications(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyJobApplications(c, cu.ID)
	reply(c, gin.H{"applications": list}, err)
}

func (s *Server) myApplicationID(c *gin.Context) (cu *app.Customer, id int64, ok bool) {
	if cu, ok = s.me(c); !ok {
		return
	}
	id, ok = idParam(c, "id")
	return
}

func (s *Server) myApplication(c *gin.Context) {
	cu, id, ok := s.myApplicationID(c)
	if !ok {
		return
	}
	out, err := s.App.MyApplicationOf(c, cu.ID, id)
	reply(c, out, err)
}

func (s *Server) withdrawApplication(c *gin.Context) {
	cu, id, ok := s.myApplicationID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.WithdrawApplication(c, cu.ID, id))
}

func (s *Server) replyInterview(c *gin.Context) {
	cu, id, ok := s.myApplicationID(c)
	var in app.InterviewReply
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReplyInterview(c, cu.ID, id, in))
}

func (s *Server) sharePhone(c *gin.Context) {
	cu, id, ok := s.myApplicationID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SharePhone(c, cu.ID, id))
}

// myThread is the conversation of the customer's application in the path.
func (s *Server) myThread(c *gin.Context) (party app.DealParty, thread int64, ok bool) {
	cu, id, ok := s.myApplicationID(c)
	if !ok {
		return
	}
	t, err := s.App.MyApplicationThread(c, cu.ID, id)
	if err != nil {
		fail(c, err)
		return party, 0, false
	}
	return app.DealParty{CustomerID: cu.ID}, t, true
}

func (s *Server) myDealSend(c *gin.Context) {
	p, t, ok := s.myThread(c)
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

func (s *Server) myDealRead(c *gin.Context) {
	p, t, ok := s.myThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, t, to)
		reply(c, r, err)
	}
}

func (s *Server) myDealBlock(c *gin.Context) {
	p, t, ok := s.myThread(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockDeal(c, p, t, in.On))
}

// dealReport is a report on a message of a conversation.
type dealReport struct {
	MessageID int64  `json:"message_id"`
	Reason    string `json:"reason"`
	Note      string `json:"note"`
}

func (s *Server) myDealReport(c *gin.Context) {
	cu, _, ok := s.myApplicationID(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

func (s *Server) myDealUnread(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	n, err := s.App.DealUnread(c, cu.ID)
	reply(c, gin.H{"unread": n}, err)
}

// ---- the store ----

func (s *Server) hireScope(c *gin.Context) (bid, id int64, ok bool) {
	if bid, ok = branchScope(c, pHire); !ok {
		return
	}
	id, ok = idParam(c, "id")
	return
}

func (s *Server) hireForm(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	if !ok {
		return
	}
	out, err := s.App.JobFormOf(c, bid)
	reply(c, out, err)
}

func (s *Server) hireCheck(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	var in app.JobIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.PreviewJob(c, bid, queryInt(c, "id"), in)
	reply(c, out, err)
}

func (s *Server) hirePosts(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	if !ok {
		return
	}
	list, err := s.App.StoreJobList(c, bid)
	reply(c, gin.H{"jobs": list}, err)
}

func (s *Server) hirePost(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	if !ok {
		return
	}
	out, err := s.App.StoreJobOf(c, bid, id)
	reply(c, out, err)
}

func (s *Server) createJob(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	var in app.JobIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateJob(c, bid, currentUser(c).ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) editJob(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	var in app.JobIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.EditJob(c, bid, currentUser(c).ID, id, in)
	reply(c, out, err)
}

func (s *Server) deleteJob(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteJob(c, bid, currentUser(c).ID, id))
}

func (s *Server) jobPhase(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	var in struct {
		Phase string `json:"phase"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetJobPhase(c, bid, currentUser(c).ID, id, in.Phase))
}

func (s *Server) renewJob(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RenewJob(c, bid, currentUser(c).ID, id))
}

func (s *Server) storeApplications(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	if !ok {
		return
	}
	out, err := s.App.StoreApplications(c, bid, c.Query("status"), queryInt(c, "job"))
	reply(c, out, err)
}

// noPlatformApplication: the platform's look at a store's back office does
// not open an application. Opening one is the store reading it: it is marked
// read, the applicant is told so, and what the two wrote to each other comes
// with it, with no note of who looked or why (review 5b80f72 B30-3).
func noPlatformApplication(c *gin.Context, bid int64) bool {
	if u := currentUser(c); u.RoleIn(bid) == "" && u.PlatformView() {
		fail(c, app.Err(http.StatusForbidden, "READ_ONLY", "the platform's view of a store does not open an application"))
		return true
	}
	return false
}

func (s *Server) storeApplication(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	if !ok || noPlatformApplication(c, bid) {
		return
	}
	out, err := s.App.StoreApplicationOf(c, bid, currentUser(c).ID, id)
	reply(c, out, err)
}

func (s *Server) storeThread(c *gin.Context) (party app.DealParty, thread int64, ok bool) {
	bid, id, ok := s.hireScope(c)
	if !ok {
		return
	}
	t, err := s.App.StoreApplicationThread(c, bid, id)
	if err != nil {
		fail(c, err)
		return party, 0, false
	}
	return app.DealParty{BranchID: bid, UserID: currentUser(c).ID}, t, true
}

func (s *Server) storeDealSend(c *gin.Context) {
	p, t, ok := s.storeThread(c)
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

func (s *Server) storeDealRead(c *gin.Context) {
	p, t, ok := s.storeThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, t, to)
		reply(c, r, err)
	}
}

func (s *Server) storeDealBlock(c *gin.Context) {
	p, t, ok := s.storeThread(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockDeal(c, p, t, in.On))
}

func (s *Server) storeDealReport(c *gin.Context) {
	bid, _, ok := s.hireScope(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{BranchID: bid},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

func (s *Server) setInterview(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	var in app.InterviewIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetInterview(c, bid, currentUser(c).ID, id, in))
}

func (s *Server) rejectApplication(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	var in struct {
		Reason string `json:"reason"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RejectApplication(c, bid, currentUser(c).ID, id, in.Reason))
}

func (s *Server) askPhone(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AskPhone(c, bid, currentUser(c).ID, id))
}

func (s *Server) hireDraft(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	if !ok || noPlatformApplication(c, bid) {
		return
	}
	out, err := s.App.HireDraftOf(c, bid, id)
	reply(c, out, err)
}

func (s *Server) hireApplicant(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	var in app.HireIn
	if !ok || !bind(c, &in) {
		return
	}
	// adding a member of staff is also the staff page's to give
	if in.AddStaff {
		if err := permError(c, bid, []string{app.PermStaffManage}); err != nil {
			fail(c, err)
			return
		}
	}
	out, err := s.App.Hire(c, bid, currentUser(c), id, in)
	reply(c, out, err)
}

func (s *Server) hireSeen(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SeenHire(c, bid))
}

func (s *Server) hireActions(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	if !ok {
		return
	}
	list, err := s.App.StoreHireActions(c, bid)
	reply(c, gin.H{"actions": list}, err)
}

func (s *Server) hireAppeal(c *gin.Context) {
	bid, id, ok := s.hireScope(c)
	var in app.AppealIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.Appeal(c, app.Reporter{BranchID: bid}, id, in))
}

// ---- the platform ----

func (s *Server) channelSettings(c *gin.Context) {
	out, err := s.App.ChannelSettingsOf(c)
	reply(c, out, err)
}

func (s *Server) saveChannelRules(c *gin.Context) {
	var in app.ChannelRules
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveChannelRules(c, adminActor(c), in)
	reply(c, gin.H{"rules": out}, err)
}

func (s *Server) saveChannelCountry(c *gin.Context) {
	code := strings.ToUpper(c.Param("code"))
	// what the page leaves out (the news switch, on an older page) stays
	in, err := s.App.ChannelCountryOf(c, code)
	if err != nil {
		fail(c, err)
		return
	}
	// a list read into is written over in place: never the cached one's
	in.Perks = slices.Clone(in.Perks)
	if !bind(c, &in) {
		return
	}
	in.Code = code
	out, err := s.App.SaveChannelCountry(c, adminActor(c), in)
	reply(c, gin.H{"country": out}, err)
}

func (s *Server) saveMinWage(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.MinWage
	if !bind(c, &in) {
		return
	}
	in.Country = strings.ToUpper(in.Country)
	id, err := s.App.SaveMinWage(c, adminActor(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) deleteMinWage(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteMinWage(c, adminActor(c), id))
}

func (s *Server) saveHireTree(c *gin.Context) {
	var in app.HireTree
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveHireTree(c, adminActor(c), in))
}

func (s *Server) hireStores(c *gin.Context) {
	list, err := s.App.HireStores(c, c.Query("q"), c.Query("filter"))
	reply(c, gin.H{"stores": list}, err)
}

func (s *Server) stopHiring(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HireOffIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StopHiring(c, adminActor(c), id, in))
}

func (s *Server) resumeHiring(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ResumeHiring(c, adminActor(c), id))
}

func (s *Server) writeJob(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	var in app.JobWriteIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	u := currentUser(c)
	text, err := s.App.WriteJob(c, bid, u.ID, u.DisplayName, in)
	reply(c, gin.H{"text": text}, err)
}

// dealRecallBy takes back one of the side's messages, the side being the
// one find makes of the request (docs/IM_UX_DESIGN.md §6.9).
func (s *Server) dealRecallBy(find func(*gin.Context) (app.DealParty, int64, bool)) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, t, ok := find(c)
		if !ok {
			return
		}
		if mid, ok := idParam(c, "mid"); ok {
			reply(c, gin.H{"ok": true}, s.App.DealRecall(c, p, t, mid))
		}
	}
}

// dealReactBy sets the side's reaction to a message, "" taking it back (§6.8).
func (s *Server) dealReactBy(find func(*gin.Context) (app.DealParty, int64, bool)) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, t, ok := find(c)
		if !ok {
			return
		}
		mid, ok := idParam(c, "mid")
		var in struct {
			Emoji string `json:"emoji"`
		}
		if ok && bind(c, &in) {
			reply(c, gin.H{"ok": true}, s.App.DealReact(c, p, t, mid, in.Emoji))
		}
	}
}

// dealReactsSeen: the reactions to the side's own messages seen (docs/READ_RECEIPT_DESIGN.md §9).
func (s *Server) dealReactsSeen(thread func(*gin.Context) (app.DealParty, int64, bool)) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, t, ok := thread(c)
		if !ok {
			return
		}
		if ids, ok := reactsSeenIDs(c); ok {
			reply(c, gin.H{"ok": true}, s.App.DealReactsSeen(c, p, t, ids))
		}
	}
}

// dealReceipt is a message's receipt in a listing's or an application's
// conversation, for a side of it (docs/READ_RECEIPT_DESIGN.md §5.2).
func (s *Server) dealReceipt(thread func(*gin.Context) (app.DealParty, int64, bool)) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, t, ok := thread(c)
		if !ok {
			return
		}
		if mid, ok := idParam(c, "mid"); ok {
			r, err := s.App.DealReceipt(c, p, t, mid)
			reply(c, r, err)
		}
	}
}

// storeDealMark is "标为未读" on an application's conversation, for the
// whole store; {"unread": false} takes it away (docs/READ_RECEIPT_DESIGN.md §6.3).
func (s *Server) storeDealMark(c *gin.Context) {
	p, t, ok := s.storeThread(c)
	var in struct {
		Unread bool `json:"unread"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.MarkStoreDeal(c, p.BranchID, t, p.UserID, in.Unread))
	}
}

// storeDealReadAll is "全部标为已读" on the store's applications: only those
// who handle them, a manager by default (§6.3, Q11).
func (s *Server) storeDealReadAll(c *gin.Context) {
	bid, ok := branchScope(c, pHire)
	if !ok {
		return
	}
	n, err := s.App.ReadAllStoreDeals(c, bid, currentUser(c).ID)
	reply(c, gin.H{"read": n}, err)
}
