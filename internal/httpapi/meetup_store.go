package httpapi

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// A store's meetups (internal/app/meetup_store.go, docs/MEETUP_DESIGN.md
// §9): the back office's 市场营销 → 活动召集, for those who write the
// store's posts. A meetup's talk is its post's: the store answers there
// with the posts' own routes (…/posts/:id/comments), at its own meetups
// and at those customers hold at it (HZ49).

func (s *Server) storeMeetupRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid/meetups"
	auth.GET(b, s.storeMeetups)
	auth.POST(b, s.storeCreateMeetup)
	auth.GET("/merchant/branches/:bid/meetup-badge", s.storeMeetupBadge)
	auth.POST("/merchant/branches/:bid/meetup-seen", s.storeMeetupsSeen)
	auth.GET("/merchant/branches/:bid/meetup-picks", s.storeMeetupPicks)
	auth.GET(b+"/:id", s.storeMeetup)
	auth.PUT(b+"/:id", s.storeEditMeetup)
	auth.GET(b+"/:id/stats", s.storeMeetupStats)
	auth.POST(b+"/:id/cancel", s.storeCancelMeetup)
	auth.POST(b+"/:id/go", s.storeMeetupGo)
	auth.POST(b+"/:id/extend", s.storeMeetupExtend)
	auth.POST(b+"/:id/link", s.storeMeetupLink)
	auth.POST(b+"/:id/feed", s.storeMeetupFeed)
	auth.GET(b+"/:id/people", s.storeMeetupPeople)
	auth.POST(b+"/:id/people/:handle/:what", s.storeMeetupDecide)
	auth.GET(b+"/:id/checkin-code", s.storeMeetupCheckinCode)
	auth.PUT(b+"/:id/checkin-on", s.storeMeetupCheckinOn)
	auth.POST(b+"/:id/pass", s.storeMeetupPass)
	auth.PUT(b+"/:id/shots/:post/fold", s.storeMeetupFoldShot)
	auth.POST(b+"/:id/report", s.storeReportMeetup)
	// its group (docs/MEETUP_GROUP_DESIGN.md HZ89): the brand's, talked in on 客户消息
	auth.POST(b+"/:id/group", s.storeMeetupGroup)
	auth.GET(b+"/:id/group/people", s.storeMeetupGroupPeople)
	auth.GET(b+"/:id/group/asks", s.storeMeetupGroupAsks)
	auth.POST(b+"/:id/group/asks/:rid/:what", s.storeMeetupGroupAskDecide)
}

func (s *Server) storeMeetupGroup(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in app.MeetupGroupSet
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetStoreMeetupGroup(c, bid, currentUser(c).ID, id, in))
}

func (s *Server) storeMeetupGroupPeople(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		out, err := s.App.StoreMeetupGroupPeople(c, bid, id)
		reply(c, out, err)
	}
}

func (s *Server) storeMeetupGroupAsks(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		list, err := s.App.StoreMeetupGroupAsks(c, bid, id)
		reply(c, gin.H{"asks": list}, err)
	}
}

func (s *Server) storeMeetupGroupAskDecide(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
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
	reply(c, gin.H{"ok": true}, s.App.StoreDecideMeetupGroupAsk(c, bid, currentUser(c).ID, id, rid, what == "approve"))
}

// storeMeetupScope is the store and the meetup of the path, for one who writes its posts.
func (s *Server) storeMeetupScope(c *gin.Context) (int64, int64, bool) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return 0, 0, false
	}
	id, ok := idParam(c, "id")
	return bid, id, ok
}

func (s *Server) storeMeetups(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		out, err := s.App.StoreMeetups(c, bid, c.DefaultQuery("tab", "open"))
		reply(c, out, err)
	}
}

func (s *Server) storeMeetupBadge(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		n, err := s.App.StoreMeetupBadge(c, bid)
		reply(c, gin.H{"here_new": n}, err)
	}
}

func (s *Server) storeMeetupsSeen(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		reply(c, gin.H{"ok": true}, s.App.StoreMeetupsSeen(c, bid))
	}
}

// storeMeetupPicks: what the form may hang on a meetup of ?brand= (0 the main one)
func (s *Server) storeMeetupPicks(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
		out, err := s.App.StoreMeetupPicks(c, bid, brand)
		reply(c, out, err)
	}
}

func (s *Server) storeCreateMeetup(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in app.MeetupIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.StoreCreateMeetup(c, bid, currentUser(c).ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) storeMeetup(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		out, err := s.App.MeetupByID(c, app.CardViewer{Kind: "store", BranchID: bid}, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) storeEditMeetup(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in app.MeetupIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreEditMeetup(c, bid, currentUser(c).ID, id, in))
}

func (s *Server) storeMeetupStats(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		out, err := s.App.StoreMeetupStats(c, bid, id)
		reply(c, out, err)
	}
}

func (s *Server) storeCancelMeetup(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreCancelMeetup(c, bid, currentUser(c).ID, id, in.Note))
}

func (s *Server) storeMeetupCheckinOn(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreMeetupCheckin(c, bid, currentUser(c).ID, id, in.On))
}

func (s *Server) storeMeetupGo(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		reply(c, gin.H{"ok": true}, s.App.StoreGoAnyway(c, bid, currentUser(c).ID, id))
	}
}

func (s *Server) storeMeetupExtend(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in struct {
		ClosesAt time.Time `json:"closes_at"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreExtendMeetup(c, bid, currentUser(c).ID, id, in.ClosesAt))
}

func (s *Server) storeMeetupLink(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		code, err := s.App.StoreMeetupLink(c, bid, currentUser(c).ID, id)
		reply(c, gin.H{"code": code}, err)
	}
}

func (s *Server) storeMeetupFeed(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		state, err := s.App.StoreMeetupFeed(c, bid, currentUser(c).ID, id)
		reply(c, gin.H{"feed": state}, err)
	}
}

func (s *Server) storeMeetupPeople(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		list, err := s.App.StoreMeetupPeople(c, bid, id)
		reply(c, gin.H{"people": list}, err)
	}
}

func (s *Server) storeMeetupDecide(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		uid := currentUser(c).ID
		switch what := c.Param("what"); what {
		case "arrived", "noshow", "clear":
			reply(c, gin.H{"ok": true}, s.App.StoreMeetupMark(c, bid, uid, id, c.Param("handle"), what))
		default:
			reply(c, gin.H{"ok": true}, s.App.StoreMeetupDecide(c, bid, uid, id, c.Param("handle"), what))
		}
	}
}

func (s *Server) storeMeetupCheckinCode(c *gin.Context) {
	if bid, id, ok := s.storeMeetupScope(c); ok {
		out, err := s.App.StoreCheckinCode(c, bid, id)
		reply(c, out, err)
	}
}

func (s *Server) storeMeetupPass(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in struct {
		Pass string `json:"pass"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.StoreCheckInPass(c, bid, currentUser(c).ID, id, in.Pass)
	reply(c, out, err)
}

func (s *Server) storeMeetupFoldShot(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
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
	reply(c, gin.H{"ok": true}, s.App.StoreFoldShot(c, bid, currentUser(c).ID, id, post, in.Folded))
}

// storeReportMeetup is the store reporting a meetup a customer holds at it (HZ49).
func (s *Server) storeReportMeetup(c *gin.Context) {
	bid, id, ok := s.storeMeetupScope(c)
	var in struct {
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreReportMeetup(c, bid, id, in.Reason, in.Note))
}
