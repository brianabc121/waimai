package httpapi

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Groups customers make themselves (internal/app/owngroups*.go,
// docs/USER_GROUP_DESIGN.md §14.3). Reading a group, sending, taking back,
// reacting, pictures, leaving and the stream are the fan groups' routes
// (/customer/groups/:id/…), which go the kind's way; here is what own
// groups alone have. People are named by the numbers of their community
// pages (:handle), never by a customer's id.

func (s *Server) ownGroupRoutes(api, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/own-groups/join-info", s.ownJoinInfo)
	api.GET("/customer/own-groups/quota", s.ownQuota)
	api.POST("/customer/own-groups", w, s.createOwnGroup)
	api.POST("/customer/own-groups/join", w, s.joinOwnGroup)
	api.PATCH("/customer/own-groups/:id", w, s.updateOwnGroup)
	api.POST("/customer/own-groups/:id/avatar", w, s.ownAvatar)
	api.POST("/customer/own-groups/:id/mute-all", w, s.ownMuteAll)
	api.POST("/customer/own-groups/:id/nick", w, s.ownNick)
	api.GET("/customer/own-groups/:id/link", s.ownLink)
	api.POST("/customer/own-groups/:id/links/reset", w, s.ownLinksReset)
	api.POST("/customer/own-groups/:id/links/revoke", w, s.ownLinkRevoke)
	api.POST("/customer/own-groups/:id/links/reopen", w, s.ownLinkReopen)
	api.POST("/customer/own-groups/report", s.limit(s.reportLimit), s.ownReportByLink)

	// 群友私聊 (app/dm.go): two members of one group, a store's or one
	// customers made, in private; the messages go by the conversations' own
	// handlers (hire.go)
	api.POST("/customer/dms", w, s.dmStart)
	api.GET("/customer/dms/:id", s.dmView)
	api.POST("/customer/dms/:id/messages", w, s.dmSend)
	api.POST("/customer/dms/:id/messages/:mid/recall", w, s.dealRecallBy(s.dmThread))
	api.PUT("/customer/dms/:id/messages/:mid/reaction", w, s.dealReactBy(s.dmThread))
	api.GET("/customer/dms/:id/messages/:mid/receipt", s.dealReceipt(s.dmThread))
	api.POST("/customer/dms/:id/reacts-seen", s.dealReactsSeen(s.dmThread))
	api.POST("/customer/dms/:id/photo", w, s.dmPhoto)
	api.POST("/customer/dms/:id/read", s.dmRead)
	api.POST("/customer/dms/:id/block", w, s.dmBlock)
	api.POST("/customer/dms/:id/report", s.limit(s.reportLimit), s.dmReport)
	api.POST("/customer/dms/:id/typing", w, s.dmTyping)
	api.GET("/customer/own-groups/:id/members", s.ownMembers)
	api.POST("/customer/own-groups/:id/members/:handle/role", w, s.ownMemberRole)
	api.POST("/customer/own-groups/:id/members/:handle/mute", w, s.ownMemberMute)
	api.POST("/customer/own-groups/:id/members/:handle/remove", w, s.ownMemberRemove)
	api.GET("/customer/own-groups/:id/bans", s.ownBans)
	api.POST("/customer/own-groups/:id/bans/:handle/unban", w, s.ownUnban)
	// the group's record of the last 30 days, for its owner and admins (§8)
	api.GET("/customer/own-groups/:id/log", s.ownLog)
	// a voice message: recorded first, then sent as a message with the token
	api.POST("/customer/own-groups/:id/voice", w, s.ownVoice)
	// polls (§11.1): a poll is started as a message of kind poll
	api.GET("/customer/own-groups/:id/polls", s.ownPolls)
	api.POST("/customer/own-polls/:id/vote", w, s.ownPollVote)
	api.POST("/customer/own-polls/:id/end", w, s.ownPollEnd)
	api.GET("/customer/own-polls/stores", s.ownPollStores)
	// group orders (§11.2): one is started as a message of kind gorder; the
	// order itself is quoted and placed on the store's page like any other
	api.GET("/customer/own-groups/:id/group-orders", s.groupOrderCards)
	api.GET("/customer/group-orders/:id", s.groupOrder)
	api.PUT("/customer/group-orders/:id/mine", w, s.groupOrderMine)
	api.POST("/customer/group-orders/:id/close", w, s.groupOrderClose)
	api.POST("/customer/group-orders/:id/cancel", w, s.groupOrderCancel)
	api.DELETE("/customer/group-orders/:id/lines/:line", w, s.groupOrderRemove)
	api.POST("/customer/group-orders/:id/paid", w, s.groupOrderPaid)
	// a group order out of a group (docs/MERCHANT_GROUP_ORDER_DESIGN.md §10):
	// started on a store's page, and opened by its link (/go/<code>) by
	// whoever has it, signed in or not
	api.POST("/customer/group-orders", w, s.groupOrderStart)
	api.GET("/go-links/:code", s.limit(s.mallLimit), s.goLink)
	api.POST("/customer/go-links/:code/join", w, s.goJoin)
	api.POST("/customer/group-orders/:id/nick", w, s.groupOrderNick)
	api.POST("/customer/group-orders/:id/link", w, s.groupOrderLink)
	api.POST("/customer/group-orders/:id/link/reset", w, s.groupOrderNewLink)
	api.POST("/customer/group-orders/:id/out", w, s.groupOrderOut)
	api.POST("/customer/own-groups/:id/messages/:seq/delete", w, s.ownMsgDelete)
	api.GET("/customer/own-groups/:id/requests", s.ownRequests)
	api.POST("/customer/own-groups/:id/requests/:rid", w, s.ownRequestDecide)
	api.POST("/customer/own-groups/:id/transfer", w, s.ownTransfer)
	api.POST("/customer/own-groups/:id/transfer/answer", w, s.ownTransferAnswer)
	api.POST("/customer/own-groups/:id/dissolve", w, s.ownDissolve)

	admin.GET("/community/own-group-rules", s.ownGroupRules)
	admin.PUT("/community/own-group-rules", s.saveOwnGroupRules)
	admin.GET("/community/own-group-countries", s.ownGroupCountries)
	admin.PUT("/community/own-group-countries", s.setOwnGroupCountry)
	admin.GET("/community/own-groups", s.adminOwnGroups)
	admin.GET("/community/own-groups/:id", s.adminOwnGroup)
	// what was said around a reported message: with a reason, which is kept (ZQ26)
	admin.GET("/community/own-groups/:id/context", s.looks(app.ViewGroup), s.adminOwnContext)
	admin.POST("/community/own-groups/:id/action", s.adminOwnAction)
}

func (s *Server) ownJoinInfo(c *gin.Context) {
	var cid int64
	if cu, err := s.customer(c); err == nil {
		cid = cu.ID
	}
	out, err := s.App.OwnJoinInfoOf(c, c.Query("code"), cid)
	reply(c, out, err)
}

func (s *Server) ownQuota(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.OwnGroupQuota(c, cu.ID, c.Query("country"))
		reply(c, out, err)
	}
}

func (s *Server) createOwnGroup(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.OwnGroupIn
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.CreateOwnGroup(c, cu.ID, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) joinOwnGroup(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.OwnJoinIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.JoinOwnGroup(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) updateOwnGroup(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in app.OwnGroupPatch
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.UpdateOwnGroup(c, cu.ID, id, in))
}

func (s *Server) ownAvatar(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if body, ok := pictureBody(c, app.UploadActor{Type: "customer", ID: cu.ID}); ok {
		url, err := s.App.SetOwnAvatar(c, cu.ID, id, body)
		reply(c, gin.H{"avatar": url}, err)
	}
}

func (s *Server) ownMuteAll(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.OwnMuteAll(c, cu.ID, id, in.Minutes))
}

func (s *Server) ownNick(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Nick string `json:"nick"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetOwnNick(c, cu.ID, id, in.Nick))
}

func (s *Server) ownLink(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.OwnGroupLink(c, cu.ID, id)
		reply(c, out, err)
	}
}

func (s *Server) ownLinksReset(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.ResetOwnLinks(c, cu.ID, id))
	}
}

// ownLinkReopen: the owner or an admin lets a member whose link the brake
// stopped have a link again (ZQ17).
func (s *Server) ownLinkReopen(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Handle string `json:"handle"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReopenOwnLink(c, cu.ID, id, in.Handle))
}

// ownReportByLink: one who looks at a group's page by a link reports the
// group without coming in (ZQ22).
func (s *Server) ownReportByLink(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Code   string `json:"code"`
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportOwnByLink(c, cu.ID, in.Code, in.Reason, in.Note))
}

func (s *Server) ownLinkRevoke(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Handle string `json:"handle"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RevokeOwnLink(c, cu.ID, id, in.Handle))
}

func (s *Server) ownMembers(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.OwnGroupMembers(c, cu.ID, id)
		reply(c, out, err)
	}
}

func (s *Server) ownMemberRole(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Role string `json:"role"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetOwnRole(c, cu.ID, id, c.Param("handle"), in.Role))
}

func (s *Server) ownMemberMute(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MuteOwnMember(c, cu.ID, id, c.Param("handle"), in.Minutes))
}

func (s *Server) ownMemberRemove(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Ban bool `json:"ban"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RemoveOwnMember(c, cu.ID, id, c.Param("handle"), in.Ban))
}

func (s *Server) ownBans(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		list, err := s.App.OwnGroupBans(c, cu.ID, id)
		reply(c, gin.H{"bans": list}, err)
	}
}

func (s *Server) ownLog(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		lines, err := s.App.OwnGroupLogOf(c, cu.ID, id)
		reply(c, gin.H{"log": lines, "days": app.OwnLogDays}, err)
	}
}

func (s *Server) ownVoice(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if body, ok := recordingBody(c, app.RiderVoiceMaxBytes); ok {
		v, err := s.App.AddOwnGroupVoice(c, cu.ID, id, body)
		if err != nil {
			fail(c, err)
			return
		}
		reply(c, gin.H{"token": v.Src, "sec": v.Sec}, nil)
	}
}

func (s *Server) ownPolls(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	var ids []int64
	for _, x := range strings.Split(c.Query("ids"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	list, err := s.App.OwnPolls(c, cu.ID, id, ids, reqLang(c))
	reply(c, gin.H{"polls": list}, err)
}

func (s *Server) ownPollVote(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Choices []int `json:"choices"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.OwnPollVote(c, cu.ID, id, in.Choices, reqLang(c))
	reply(c, out, err)
}

func (s *Server) ownPollStores(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.OwnPollStores(c, cu.ID, reqLang(c))
		reply(c, gin.H{"stores": list}, err)
	}
}

func (s *Server) ownPollEnd(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.OwnPollEnd(c, cu.ID, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) groupOrderCards(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	var ids []int64
	for _, x := range strings.Split(c.Query("ids"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	list, err := s.App.GroupOrderCards(c, cu.ID, id, ids, reqLang(c))
	reply(c, gin.H{"group_orders": list}, err)
}

func (s *Server) groupOrder(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.GroupOrder(c, cu.ID, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) groupOrderMine(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Items []app.QuoteLineInput `json:"items"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GroupOrderMine(c, cu.ID, id, in.Items, reqLang(c))
	reply(c, out, err)
}

func (s *Server) groupOrderClose(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.GroupOrderClose(c, cu.ID, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) groupOrderCancel(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.GroupOrderCancel(c, cu.ID, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) groupOrderRemove(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	line, err := strconv.ParseInt(c.Param("line"), 10, 64)
	if err != nil || line <= 0 {
		fail(c, app.ErrNotFound)
		return
	}
	out, err := s.App.GroupOrderRemove(c, cu.ID, id, line, reqLang(c))
	reply(c, out, err)
}

func (s *Server) groupOrderPaid(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		// Pos: where the one it is about stands in the group order
		Pos  int  `json:"pos"`
		Paid bool `json:"paid"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GroupOrderPaid(c, cu.ID, id, in.Pos, in.Paid, reqLang(c))
	reply(c, out, err)
}

func (s *Server) groupOrderStart(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.GOrderIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GroupOrderStart(c, cu.ID, in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) goLink(c *gin.Context) {
	var cid int64
	if cu, err := s.customer(c); err == nil {
		cid = cu.ID
	}
	out, err := s.App.GoLink(c, c.Param("code"), cid, reqLang(c))
	reply(c, out, err)
}

type goNickIn struct {
	Nick string `json:"nick"`
}

func (s *Server) goJoin(c *gin.Context) {
	cu, ok := s.me(c)
	var in goNickIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GoJoin(c, cu.ID, c.Param("code"), in.Nick, reqLang(c))
	reply(c, out, err)
}

func (s *Server) groupOrderNick(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in goNickIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GroupOrderNick(c, cu.ID, id, in.Nick, reqLang(c))
	reply(c, out, err)
}

func (s *Server) groupOrderLink(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GroupOrderLink(c, cu.ID, id, in.On, reqLang(c))
	reply(c, out, err)
}

func (s *Server) groupOrderNewLink(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.GroupOrderNewLink(c, cu.ID, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) groupOrderOut(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Pos  int   `json:"pos"`
		Came int64 `json:"came"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.GroupOrderOut(c, cu.ID, id, in.Pos, in.Came, reqLang(c))
	reply(c, out, err)
}

func (s *Server) ownUnban(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.UnbanOwnMember(c, cu.ID, id, c.Param("handle")))
	}
}

func (s *Server) ownMsgDelete(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if seq, ok := idParam(c, "seq"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteOwnMsg(c, cu.ID, id, seq))
	}
}

func (s *Server) ownRequests(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		list, err := s.App.OwnGroupRequests(c, cu.ID, id)
		reply(c, gin.H{"requests": list}, err)
	}
}

func (s *Server) ownRequestDecide(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Approve bool `json:"approve"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if rid, ok := idParam(c, "rid"); ok {
		reply(c, gin.H{"ok": true}, s.App.DecideOwnRequest(c, cu.ID, id, rid, in.Approve))
	}
}

func (s *Server) ownTransfer(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Handle string `json:"handle"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.OfferOwnGroup(c, cu.ID, id, in.Handle))
}

func (s *Server) ownTransferAnswer(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Accept bool `json:"accept"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AnswerOwnOffer(c, cu.ID, id, in.Accept))
}

func (s *Server) ownDissolve(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DissolveOwnGroup(c, cu.ID, id))
	}
}

// ---- the platform ----

func (s *Server) ownGroupRules(c *gin.Context) {
	r, err := s.App.OwnGroupRulesOf(c)
	reply(c, r, err)
}

func (s *Server) saveOwnGroupRules(c *gin.Context) {
	// a number the page does not send stays as it is
	in, err := s.App.OwnGroupRulesOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveOwnGroupRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) setOwnGroupCountry(c *gin.Context) {
	var in struct {
		CountryCode string `json:"country_code"`
		OwnMode     string `json:"own_mode"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetOwnGroupCountry(c, adminActor(c), in.CountryCode, in.OwnMode))
}

func (s *Server) ownGroupCountries(c *gin.Context) {
	list, err := s.App.OwnGroupCountries(c)
	reply(c, gin.H{"countries": list}, err)
}

func (s *Server) adminOwnGroups(c *gin.Context) {
	list, err := s.App.AdminOwnGroups(c, app.AdminOwnFilter{Q: c.Query("q"), State: c.Query("state"), Pick: c.Query("pick")})
	if err != nil {
		fail(c, err)
		return
	}
	stats, err := s.App.AdminOwnStatsOf(c)
	reply(c, gin.H{"groups": list, "stats": stats}, err)
}

func (s *Server) adminOwnGroup(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminOwnGroupOf(c, id)
		reply(c, out, err)
	}
}

func (s *Server) adminOwnContext(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		list, err := s.App.AdminOwnContext(c, id, queryInt(c, "seq"))
		reply(c, gin.H{"messages": list}, err)
	}
}

func (s *Server) adminOwnAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.AdminOwnAction
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ActOnOwnGroup(c, adminActor(c), id, in))
}

// ---- 群友私聊 ----

func (s *Server) dmStart(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Handle string `json:"handle"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.StartDM(c, cu.ID, in.Handle)
	reply(c, out, err)
}

// dmThread is the customer and the private chat of the path, theirs.
func (s *Server) dmThread(c *gin.Context) (app.DealParty, int64, bool) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return app.DealParty{}, 0, false
	}
	if _, err := s.App.MyMemberThread(c, cu, id); err != nil {
		fail(c, err)
		return app.DealParty{}, 0, false
	}
	return app.DealParty{CustomerID: cu}, id, true
}

func (s *Server) dmView(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		out, err := s.App.DMOf(c, cu, id, queryInt(c, "before"))
		reply(c, out, err)
	}
}

func (s *Server) dmSend(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.SendDM(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) dmPhoto(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealPhotoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SendDMPhoto(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) dmRead(c *gin.Context) {
	p, id, ok := s.dmThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, id, to)
		reply(c, r, err)
	}
}

func (s *Server) dmBlock(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockDM(c, cu, id, in.On))
}

func (s *Server) dmReport(c *gin.Context) {
	p, _, ok := s.dmThread(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: p.CustomerID},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

func (s *Server) dmTyping(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		reply(c, gin.H{"ok": true}, s.App.CustomerTyping(typingCtx(c), cu, app.InboxDM, id))
	}
}
