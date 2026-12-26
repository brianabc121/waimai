package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 二手闲置 (internal/app/market*.go, docs/SECONDHAND_JOBS_DESIGN.md §6,
// §16.2): the channel and its listings for anyone; listing, editing and the
// seller's switches, wanting, and the conversations of listings for
// customers; stopping a customer's market for the platform.

func (s *Server) marketRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/market/home", s.marketHome)
	api.GET("/market/listings", s.marketListings)
	api.GET("/market/listings/:id", s.marketListing)
	api.POST("/market/listings/:id/report", s.limit(s.reportLimit), s.reportListing)
	api.GET("/people/:handle/listings", s.personListings)

	api.GET("/customer/market/form", s.marketForm)
	api.GET("/customer/market/listings", s.myListings)
	api.POST("/customer/market/listings", w, s.createListing)
	api.GET("/customer/market/listings/:id", s.myListing)
	api.PUT("/customer/market/listings/:id", w, s.editListing)
	api.DELETE("/customer/market/listings/:id", w, s.deleteListing)
	api.POST("/customer/market/listings/:id/phase", w, s.listingPhase)
	api.POST("/customer/market/listings/:id/renew", w, s.renewListing)
	api.GET("/customer/market/listings/:id/deals", s.listingDeals)
	api.POST("/customer/market/take-all-off", w, s.takeAllOff)
	api.PUT("/market/listings/:id/want", w, s.wantListing)
	api.GET("/customer/market/wants", s.myWants)

	api.POST("/market/listings/:id/deal", w, s.startDeal)
	api.GET("/customer/deals", s.myDeals)
	api.GET("/customer/deals/:id", s.myDeal)
	api.POST("/customer/deals/:id/messages", w, s.dealSend)
	api.POST("/customer/deals/:id/messages/:mid/recall", w, s.dealRecallBy(s.listingThread))
	api.PUT("/customer/deals/:id/messages/:mid/reaction", w, s.dealReactBy(s.listingThread))
	api.POST("/customer/deals/:id/photo", w, s.dealPhoto)
	api.POST("/customer/deals/:id/meet", w, s.dealMeet)
	api.POST("/customer/deals/:id/meet/:mid", w, s.dealMeetReply)
	api.POST("/customer/deals/:id/read", s.dealRead)
	api.GET("/customer/deals/:id/messages/:mid/receipt", s.dealReceipt(s.listingThread))
	api.POST("/customer/deals/:id/reacts-seen", s.dealReactsSeen(s.listingThread))
	api.POST("/customer/deals/:id/block", w, s.dealBlock)
	api.POST("/customer/deals/:id/report", s.limit(s.reportLimit), s.dealReport)
	api.GET("/customer/deals/:id/meet-spots", s.dealMeetSpots)
	api.POST("/customer/deals/:id/review", w, s.dealReview)
	api.POST("/market/reviews/:id/report", s.limit(s.reportLimit), s.reportReview)
	api.POST("/customer/market/fill", w, s.fillListing)

	auth.PUT("/merchant/branches/:bid/meet-spot", s.setMeetSpot)

	admin.POST("/community/people/:id/market-off", s.marketOffCustomer)
	admin.POST("/community/people/:id/market-on", s.marketOnCustomer)
}

func (s *Server) marketHome(c *gin.Context) {
	out, err := s.App.MarketHomeOf(c, position(c), strings.ToUpper(c.Query("country")))
	reply(c, out, err)
}

func (s *Server) marketListings(c *gin.Context) {
	q := app.ListingQuery{Viewer: s.viewer(c).CustomerID, At: position(c), Cat: c.Query("cat"), Q: c.Query("q"), Tab: c.Query("tab"),
		Condition: c.Query("condition"), MinPrice: queryInt(c, "min_price"), MaxPrice: queryInt(c, "max_price"), DistKm: int(queryInt(c, "km")),
		Deliver: c.Query("deliver") == "1", Leaving: c.Query("leaving") == "1", Offset: offsetOf(c), PlazaID: queryInt(c, "plaza"), Far: c.Query("far") == "1",
		Ads: c.Query("ads") == "1", Seen: seenQuery(c)}
	q.Q = app.SearchText(q.Q, 60)
	out, err := s.App.Listings(c, q)
	reply(c, out, err)
}

func (s *Server) marketListing(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.ListingOf(c, id, s.viewer(c).CustomerID, position(c))
	reply(c, out, err)
}

func (s *Server) reportListing(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	in.Kind, in.ID = "listing", id
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID}, in))
}

func (s *Server) personListings(c *gin.Context) {
	list, err := s.App.SellerListings(c, s.viewer(c).CustomerID, c.Param("handle"), position(c))
	reply(c, gin.H{"listings": list}, err)
}

// ---- the seller ----

func (s *Server) marketForm(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.MarketFormOf(c, cu.ID, position(c))
	reply(c, out, err)
}

func (s *Server) myListings(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	tab := c.DefaultQuery("tab", "selling")
	list, err := s.App.MyListings(c, cu.ID, tab)
	reply(c, gin.H{"listings": list}, err)
}

func (s *Server) createListing(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.ListingIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateListing(c, cu.ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) myListing(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.MyListingOf(c, cu.ID, id)
	reply(c, out, err)
}

func (s *Server) editListing(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ListingIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.EditListing(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) deleteListing(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteListing(c, cu.ID, id))
}

func (s *Server) listingPhase(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ListingPhaseIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetListingPhase(c, cu.ID, id, in))
}

func (s *Server) renewListing(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RenewListing(c, cu.ID, id))
}

func (s *Server) listingDeals(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	list, err := s.App.MyDeals(c, cu.ID, id)
	reply(c, gin.H{"deals": list}, err)
}

func (s *Server) takeAllOff(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	n, err := s.App.TakeAllOff(c, cu.ID)
	reply(c, gin.H{"ok": true, "n": n}, err)
}

func (s *Server) wantListing(c *gin.Context) {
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
	n, err := s.App.WantListing(c, cu.ID, id, in.On)
	reply(c, gin.H{"ok": true, "wanted": in.On, "wants": n}, err)
}

func (s *Server) myWants(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyWants(c, cu.ID, position(c))
	reply(c, gin.H{"listings": list}, err)
}

// ---- the conversations of listings ----

func (s *Server) startDeal(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.StartListingDeal(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) myDeals(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyDeals(c, cu.ID, 0)
	reply(c, gin.H{"deals": list}, err)
}

// myDealID is the customer and the conversation of the path.
func (s *Server) myDealID(c *gin.Context) (int64, int64, bool) {
	cu, ok := s.me(c)
	if !ok {
		return 0, 0, false
	}
	id, ok := idParam(c, "id")
	return cu.ID, id, ok
}

func (s *Server) myDeal(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return
	}
	out, err := s.App.ListingDealOf(c, cu, id, queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) dealSend(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	if _, err := s.App.MyListingThread(c, cu, id); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.SendDeal(c, app.DealParty{CustomerID: cu}, id, in)
	reply(c, out, err)
}

func (s *Server) dealPhoto(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealPhotoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SendDealPhoto(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) dealMeet(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.MeetIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.ProposeMeet(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) dealMeetReply(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return
	}
	mid, ok := idParam(c, "mid")
	var in struct {
		OK bool `json:"ok"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReplyMeet(c, cu, id, mid, in.OK))
}

func (s *Server) dealRead(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return
	}
	if _, err := s.App.MyListingThread(c, cu, id); err != nil {
		fail(c, err)
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, app.DealParty{CustomerID: cu}, id, to)
		reply(c, r, err)
	}
}

func (s *Server) dealBlock(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true, "blocked": in.On}, s.App.BlockListingDeal(c, cu, id, in.On))
}

func (s *Server) dealReport(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	if _, err := s.App.MyListingThread(c, cu, id); err != nil {
		fail(c, err)
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

// ---- the platform ----

func (s *Server) marketOffCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.MuteIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MarketOffCustomer(c, adminActor(c), id, in))
}

func (s *Server) marketOnCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MarketOnCustomer(c, adminActor(c), id))
}

// ---- 第三批: places to meet, reviews, filling in from the picture ----

func (s *Server) dealMeetSpots(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	list, err := s.App.MeetSpotsFor(c, cu.ID, id)
	reply(c, gin.H{"spots": list}, err)
}

func (s *Server) dealReview(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ReviewIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.ReviewDeal(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) reportReview(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	in.Kind, in.ID = "review", id
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: cu.ID}, in))
}

func (s *Server) fillListing(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.FillIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.FillListing(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) setMeetSpot(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"meet_spot": in.On}, s.App.SetMeetSpot(c, bid, in.On))
}

// listingThread is a second-hand conversation of the customer who asks.
func (s *Server) listingThread(c *gin.Context) (app.DealParty, int64, bool) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return app.DealParty{}, 0, false
	}
	if _, err := s.App.MyListingThread(c, cu, id); err != nil {
		fail(c, err)
		return app.DealParty{}, 0, false
	}
	return app.DealParty{CustomerID: cu}, id, true
}
