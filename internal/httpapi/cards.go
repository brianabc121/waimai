package httpapi

import (
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Card messages (internal/app/cards.go, docs/CARD_MESSAGE_DESIGN.md): the
// look-up a page of messages makes, what a customer did with a card, links
// pasted into a conversation, where a copied card can be pasted, and the
// store's card drawer.

func (s *Server) cardRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.POST("/customer/chat-cards", s.customerCards)
	api.POST("/customer/chat-cards/open", w, s.customerCardOpen)
	api.GET("/customer/chat-unfurl", s.customerUnfurl)
	api.POST("/customer/chat-paste-targets", s.customerPasteTargets)
	// saying no to stores' offers (§8.3)
	api.POST("/customer/card-optout", w, s.customerCardOptOut)
	api.GET("/customer/message-settings", s.customerMessageSettings)
	api.PUT("/customer/message-settings", w, s.customerSetMessageSettings)
	api.DELETE("/customer/card-optouts/:brand", w, s.customerCardOptIn)
	// "my location" for a store (§9.1): kept first, then sent as a card naming it
	api.POST("/customer/chat-locations", w, s.customerChatLocation)
}

func (s *Server) customerChatLocation(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		app.ChatLocation
		Slug string `json:"slug"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.AddChatLocation(c, cu.ID, in.Slug, in.ChatLocation)
	reply(c, gin.H{"id": id, "card": app.CardRef{K: "loc", ID: id}}, err)
}

func (s *Server) cardAdminRoutes(auth, admin *gin.RouterGroup) {
	auth.POST("/merchant/branches/:bid/chat-cards", s.storeCards(pChat))
	auth.POST("/merchant/branches/:bid/support/cards", s.storeCards(pSupport))
	auth.GET("/merchant/branches/:bid/chat-unfurl", s.storeUnfurl)
	auth.GET("/merchant/branches/:bid/card-picks", s.storeCardPicks)
	admin.POST("/chat-cards", s.adminCards)
	// the platform's support sends cards of any store, and gives a platform coupon (§7.4)
	admin.GET("/card-picks", s.adminCardPicks)
	admin.POST("/support/:party/platform-coupons", s.adminGiveCoupon)
	admin.GET("/chat-unfurl", s.adminUnfurl)
	// sending cards to customers (§7, §8)
	auth.POST("/merchant/branches/:bid/card-sends", s.storeSendCards)
	auth.GET("/merchant/branches/:bid/card-sends", s.storeCardSends)
	auth.GET("/merchant/branches/:bid/card-sends/:id", s.storeCardSend)
	auth.POST("/merchant/branches/:bid/card-sends/:id/:action", s.storeSetCardSend)
	auth.GET("/merchant/branches/:bid/card-recipients", s.storeCardRecipients)
	admin.GET("/card-sends", s.adminCardSends)
	admin.GET("/card-sends/:id", s.adminCardSend)
	admin.PUT("/card-send-settings", s.adminSaveCardSendSettings)
	admin.POST("/card-sends/branches/:bid/pause", s.adminPauseCardSend)
	admin.PUT("/card-sends/branches/:bid/day", s.adminCardSendDay)
}

// ownHosts are the hosts a pasted link may name to be one of ours: the one
// the page is open at, and the customer-facing one.
func (s *Server) ownHosts(c *gin.Context) []string {
	hosts := []string{c.Request.Host}
	if u, err := url.Parse(s.App.PublicBaseURL); err == nil && u.Host != "" {
		hosts = append(hosts, u.Host)
	}
	return hosts
}

func (s *Server) customerCards(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CardLook
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.LookCards(c, app.CardViewer{Kind: "customer", CustomerID: cu.ID}, in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) customerCardOpen(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CardEvent
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.NoteCardEvent(c, cu.ID, in, "open"))
}

func (s *Server) customerUnfurl(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.UnfurlCard(c, app.CardViewer{Kind: "customer", CustomerID: cu.ID}, c.Query("url"), s.ownHosts(c), reqLang(c))
	reply(c, out, err)
}

func (s *Server) customerPasteTargets(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CardRef
	if !ok || !bind(c, &in) {
		return
	}
	list, err := s.App.PasteTargets(c, cu.ID, in)
	reply(c, gin.H{"targets": list}, err)
}

// storeCards is the look-up of the store's pages: its customers' chats
// (pChat) or its conversation with the platform (pSupport).
func (s *Server) storeCards(perm []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		bid, ok := branchScope(c, perm)
		var in app.CardLook
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.LookCards(c, app.CardViewer{Kind: "store", BranchID: bid}, in, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) storeUnfurl(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	out, err := s.App.UnfurlCard(c, app.CardViewer{Kind: "store", BranchID: bid}, c.Query("url"), s.ownHosts(c), reqLang(c))
	reply(c, out, err)
}

func (s *Server) storeCardPicks(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
	customer, _ := strconv.ParseInt(c.Query("customer"), 10, 64)
	if customer != 0 && !s.chatInView(c, bid, customer) {
		return
	}
	list, err := s.App.StoreCardPicks(c, bid, brand, customer, c.DefaultQuery("tab", "item"), reqLang(c))
	reply(c, gin.H{"picks": list}, err)
}

func (s *Server) adminCards(c *gin.Context) {
	var in app.CardLook
	if !bind(c, &in) {
		return
	}
	out, err := s.App.LookCards(c, app.CardViewer{Kind: "platform"}, in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) adminCardPicks(c *gin.Context) {
	brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
	list, err := s.App.AdminCardPicks(c, c.DefaultQuery("tab", "store"), brand, c.Query("q"), reqLang(c))
	reply(c, gin.H{"picks": list}, err)
}

func (s *Server) adminGiveCoupon(c *gin.Context) {
	var in struct {
		Batch int64 `json:"batch"`
	}
	if !bind(c, &in) {
		return
	}
	cp, err := s.App.GiveSupportCoupon(c, adminActor(c), c.Param("party"), in.Batch)
	reply(c, gin.H{"coupon": cp, "card": app.CardRef{K: "pcoupon", ID: in.Batch}}, err)
}

func (s *Server) adminUnfurl(c *gin.Context) {
	out, err := s.App.UnfurlCard(c, app.CardViewer{Kind: "platform"}, c.Query("url"), s.ownHosts(c), reqLang(c))
	reply(c, out, err)
}

// ---- sending cards to customers (§7, §8) ----

var pCardSend = need(app.PermCardSend)

func (s *Server) storeSendCards(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	var in app.CardSendIn
	if !ok || !bind(c, &in) {
		return
	}
	// sending to conditions is the owner's and the managers' (§8.6)
	canTarget := permError(c, bid, pCardSend) == nil
	out, err := s.App.SendCards(c, bid, currentUser(c).ID, canTarget, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) storeCardSends(c *gin.Context) {
	if bid, ok := branchScope(c, pChat); ok {
		out, err := s.App.CardSends(c, bid)
		reply(c, out, err)
	}
}

func (s *Server) storeCardSend(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.CardSendOf(c, bid, id)
		reply(c, out, err)
	}
}

func (s *Server) storeSetCardSend(c *gin.Context) {
	bid, ok := branchScope(c, pCardSend)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.SetCardSend(c, bid, id, c.Param("action")))
	}
}

func (s *Server) storeCardRecipients(c *gin.Context) {
	if bid, ok := branchScope(c, pChat); ok {
		list, err := s.App.CardRecipients(c, bid, c.Query("q"), c.Query("promo") == "1")
		reply(c, gin.H{"recipients": list}, err)
	}
}

func (s *Server) customerCardOptOut(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Slug string `json:"slug"`
		Msg  string `json:"msg"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.CardOptOut(c, cu.ID, in.Slug, in.Msg)
	reply(c, out, err)
}

func (s *Server) customerMessageSettings(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MessageSettings(c, cu.ID)
		reply(c, out, err)
	}
}

func (s *Server) customerSetMessageSettings(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		PromoOn     *bool `json:"promo_on"`
		PushPreview *bool `json:"push_preview"`
		ShowOnline  *bool `json:"show_online"`
		FansPush    *bool `json:"fans_push"`
		StarPush    *bool `json:"star_push"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.PromoOn != nil {
		if err := s.App.SetPromoOn(c, cu.ID, *in.PromoOn); err != nil {
			reply(c, nil, err)
			return
		}
	}
	if in.PushPreview != nil {
		if err := s.App.SetPushPreview(c, cu.ID, *in.PushPreview); err != nil {
			reply(c, nil, err)
			return
		}
	}
	if in.ShowOnline != nil {
		if err := s.App.SetShowOnline(c, cu.ID, *in.ShowOnline); err != nil {
			reply(c, nil, err)
			return
		}
	}
	for which, on := range map[string]*bool{"fans": in.FansPush, "star": in.StarPush} {
		if on != nil {
			if err := s.App.SetFollowPush(c, cu.ID, which, *on); err != nil {
				reply(c, nil, err)
				return
			}
		}
	}
	out, err := s.App.MessageSettings(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) customerCardOptIn(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if id, ok := idParam(c, "brand"); ok {
		reply(c, gin.H{"ok": true}, s.App.CardOptIn(c, cu.ID, id))
	}
}

func (s *Server) adminCardSends(c *gin.Context) {
	bid, _ := strconv.ParseInt(c.Query("branch"), 10, 64)
	out, err := s.App.AdminCardSends(c, bid)
	reply(c, out, err)
}

func (s *Server) adminCardSend(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.CardSendOf(c, 0, id)
		reply(c, out, err)
	}
}

func (s *Server) adminSaveCardSendSettings(c *gin.Context) {
	var in app.CardSendSettings
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AdminSaveCardSendSettings(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) adminPauseCardSend(c *gin.Context) {
	var in struct {
		Days int    `json:"days"`
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	if bid, ok := idParam(c, "bid"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminPauseCardSend(c, adminActor(c), bid, in.Days, in.Note))
	}
}

func (s *Server) adminCardSendDay(c *gin.Context) {
	var in struct {
		Day *int `json:"day"`
	}
	if !bind(c, &in) {
		return
	}
	if bid, ok := idParam(c, "bid"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminSetCardSendDay(c, adminActor(c), bid, in.Day))
	}
}
