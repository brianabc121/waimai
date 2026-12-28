package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The customer's own pages ("me") and the platform's side of them.

// me is the logged-in customer; the request has failed when ok is false.
func (s *Server) me(c *gin.Context) (cu *app.Customer, ok bool) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return cu, true
}

// reply writes the result of an app call.
func reply(c *gin.Context, v any, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func offsetOf(c *gin.Context) int {
	n, _ := strconv.Atoi(c.Query("offset"))
	return n
}

func (s *Server) meRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/platform/info", s.platformInfo)
	api.GET("/customer/me", s.myProfile)
	api.PUT("/customer/me", w, s.saveMyProfile)
	api.POST("/customer/uploads", w, s.customerBeginUpload)
	api.GET("/customer/avatar", s.myAvatar)
	api.POST("/customer/avatar", w, s.saveMyAvatar)
	api.DELETE("/customer/avatar", w, s.deleteMyAvatar)
	api.GET("/customer/stores", s.myStores)
	api.GET("/customer/favorites/:slug", s.myFavorite)
	api.PUT("/customer/favorites/:slug", w, s.setMyFavorite)
	api.DELETE("/customer/favorites/:slug", w, s.setMyFavorite)
	api.GET("/customer/offers", s.myOffers)
	api.GET("/customer/coupons", s.myCoupons)
	api.GET("/customer/reviews", s.myReviews)
	api.GET("/customer/messages", s.myMessages)
	api.POST("/customer/messages/read", w, s.readMyMessages)
	api.GET("/customer/feedback", s.myFeedback)
	api.POST("/customer/feedback", w, s.submitFeedback)
	api.GET("/customer/applications", s.myApplications)
	api.POST("/customer/applications", w, s.submitApplication)
	api.POST("/public/leads", s.limit(s.leadLimit), s.submitLead)
	api.GET("/customer/wallet/:account", s.myWallet)
}

func (s *Server) meAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/feedback", s.adminFeedback)
	admin.POST("/feedback/:id/reply", s.adminReplyFeedback)
	admin.GET("/applications", s.adminApplications)
	admin.POST("/applications/:id/decide", s.adminDecideApplication)
	admin.POST("/applications/:id/follow-up", s.adminFollowUpApplication)
	admin.GET("/customers", s.adminCustomers)
	admin.POST("/customers/:id/wallet", s.adminAdjustWallet)
	admin.GET("/platform-info", s.platformInfo)
	admin.PUT("/platform-info", s.adminSavePlatformInfo)
}

func (s *Server) platformInfo(c *gin.Context) {
	info, err := s.App.PlatformInfo(c)
	reply(c, info, err)
}

func (s *Server) myProfile(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		p, err := s.App.CustomerProfile(c, cu.ID)
		reply(c, p, err)
	}
}

func (s *Server) saveMyProfile(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Nickname string `json:"nickname"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	p, err := s.App.SaveNickname(c, cu.ID, in.Nickname)
	reply(c, p, err)
}

func (s *Server) myAvatar(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		image, err := s.App.Avatar(c, cu.ID)
		sendPhoto(c, image, err)
	}
}

// saveMyAvatar takes the picture as the raw request body, capped before it is read.
func (s *Server) saveMyAvatar(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	body, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, "the picture is larger than 600 KB")
	if !ok {
		return
	}
	p, err := s.App.SaveAvatar(c, cu.ID, &body)
	reply(c, p, err)
}

func (s *Server) deleteMyAvatar(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		p, err := s.App.SaveAvatar(c, cu.ID, nil)
		reply(c, p, err)
	}
}

func (s *Server) myStores(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyStores(c, cu.ID, c.Query("favorites") == "1")
		reply(c, gin.H{"stores": list}, err)
	}
}

// myFavorite answers for anyone: someone who is not logged in keeps no store.
// myFavorite is what a store's button "关注" shows: whether the customer
// follows it (nobody signed in: no), and its followers, which anyone sees
// (docs/FOLLOW_DESIGN.md GS16, GS50).
func (s *Server) myFavorite(c *gin.Context) {
	var id int64
	if cu, err := s.customer(c); err == nil {
		id = cu.ID
	}
	st, err := s.App.StoreFollowBySlug(c, id, c.Param("slug"))
	if err != nil {
		reply(c, nil, err)
		return
	}
	reply(c, gin.H{"favorite": st.Followed, "followed": st.Followed, "starred": st.Starred, "followers": st.Followers}, nil)
}

// setMyFavorite keeps a store or lets it go: following it (follows.go). The
// answer says so in the old word and the new, with the store's followers.
func (s *Server) setMyFavorite(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		on := c.Request.Method == http.MethodPut
		st, err := s.App.FollowStore(c, cu.ID, c.Param("slug"), followSource(c), on)
		if err != nil {
			reply(c, nil, err)
			return
		}
		out := gin.H{"favorite": st.Followed, "followed": st.Followed, "starred": st.Starred, "followers": st.Followers}
		if st.First { // the first account they ever follow: the button says what "特别关注" is for (GS46)
			out["first"] = true
		}
		if st.Gift != nil { // the store's coupon for this follow (关注礼)
			out["gift"] = st.Gift
		}
		reply(c, out, nil)
	}
}

func (s *Server) myOffers(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyOffers(c, cu.ID, c.Query("store"))
		reply(c, gin.H{"offers": list}, err)
	}
}

func (s *Server) myCoupons(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		site, ok := s.site(c)
		if !ok {
			return
		}
		list, err := s.App.MyCoupons(c, cu.ID)
		if err == nil && site.OwnSite() { // the store's own page shows the coupons that work there
			list, err = s.App.OwnSiteCoupons(c, list, site.Store.ID, site.Store.BrandID)
		}
		if err == nil {
			ids := make([]int64, len(list))
			for i, x := range list {
				ids[i] = x.ID
			}
			var tr map[int64]string
			if tr, err = s.App.CouponTexts(c, reqLang(c), ids); err == nil {
				for i := range list {
					list[i].NameTr = tr[list[i].ID]
				}
			}
		}
		reply(c, gin.H{"coupons": list}, err)
	}
}

func (s *Server) myReviews(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyReviews(c, cu.ID)
		reply(c, gin.H{"reviews": list}, err)
	}
}

func (s *Server) myMessages(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, more, err := s.App.MyMessages(c, cu.ID, offsetOf(c))
		reply(c, gin.H{"messages": list, "more": more}, err)
	}
}

func (s *Server) readMyMessages(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		ID int64 `json:"id"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReadMessages(c, cu.ID, in.ID))
}

func (s *Server) myFeedback(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyFeedback(c, cu.ID)
		reply(c, gin.H{"feedback": list}, err)
	}
}

func (s *Server) submitFeedback(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.FeedbackInput
	if !ok || !bind(c, &in) {
		return
	}
	f, err := s.App.SubmitFeedback(c, cu.ID, in)
	reply(c, f, err)
}

func (s *Server) myApplications(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyApplications(c, cu.ID)
		reply(c, gin.H{"applications": list}, err)
	}
}

func (s *Server) submitApplication(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.ApplicationInput
	if !ok || !bind(c, &in) {
		return
	}
	p, err := s.App.SubmitApplication(c, cu.ID, in)
	reply(c, p, err)
}

func (s *Server) myWallet(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.WalletEntries(c, cu.ID, c.Param("account"))
		reply(c, gin.H{"entries": list}, err)
	}
}

// ---- platform admin ----

func (s *Server) adminFeedback(c *gin.Context) {
	l, err := s.App.AdminFeedback(c, c.Query("status"), queryPage(c))
	reply(c, l, err)
}

func (s *Server) adminReplyFeedback(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Reply string `json:"reply"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminReplyFeedback(c, adminActor(c), id, in.Reply))
}

func (s *Server) adminApplications(c *gin.Context) {
	l, err := s.App.AdminApplications(c, app.ApplicationFilter{Status: c.Query("status"), Source: c.Query("source"),
		FollowUp: c.Query("follow_up")}, queryPage(c))
	reply(c, l, err)
}

func (s *Server) adminFollowUpApplication(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		FollowUp string `json:"follow_up"`
		Note     string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminFollowUp(c, adminActor(c), id, in.FollowUp, in.Note))
}

// submitLead takes the form on the company website (docs/WEBSITE_DESIGN.md §8).
// Anyone may send it. A filled-in hidden field ("website", which people do not
// see) or a form sent within three seconds of opening it is a robot: it is
// told all went well and nothing is saved.
func (s *Server) submitLead(c *gin.Context) {
	var in struct {
		app.LeadInput
		Website   string `json:"website"`
		ElapsedMs int64  `json:"elapsed_ms"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Website != "" || in.ElapsedMs < 3000 {
		c.JSON(200, gin.H{"ok": true})
		return
	}
	id, err := s.App.SubmitLead(c, in.LeadInput)
	reply(c, gin.H{"ok": true, "id": id}, err)
}

func (s *Server) adminDecideApplication(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Status string `json:"status"`
		Reply  string `json:"reply"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminDecideApplication(c, adminActor(c), id, in.Status, in.Reply))
}

func (s *Server) adminCustomers(c *gin.Context) {
	l, err := s.App.AdminCustomers(c, c.Query("q"), queryPage(c))
	reply(c, l, err)
}

func (s *Server) adminAdjustWallet(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.WalletAdjust
	if !ok || !bind(c, &in) {
		return
	}
	in.IdemKey = c.GetHeader("Idempotency-Key")
	w, err := s.App.AdminAdjustWallet(c, adminActor(c), id, in)
	reply(c, gin.H{"wallets": w}, err)
}

func (s *Server) adminSavePlatformInfo(c *gin.Context) {
	var in map[string]string
	if !bind(c, &in) {
		return
	}
	info, err := s.App.AdminSavePlatformInfo(c, adminActor(c), in)
	reply(c, info, err)
}
