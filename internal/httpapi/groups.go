package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Customer groups (internal/app/groups*.go, docs/CUSTOMER_GROUP_DESIGN.md
// §17.3): joining by a code, the group's page and its stream for customers;
// the store's desk; the platform's tab of the community.

var (
	pGroupManage = need(app.PermGroupManage)
	// the desk is open to whoever talks to customers or manages the groups
	pGroupDesk = need(app.PermChatReply, app.PermGroupManage)
)

func (s *Server) groupRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/groups/join-info", s.groupJoinInfo)
	api.GET("/stores/:slug/group", s.storeGroupEntry)
	api.GET("/group-images/:token", s.groupImage)
	api.GET("/customer/groups", s.myGroups)
	api.POST("/customer/groups/join", w, s.joinGroup)
	api.GET("/customer/groups/:id", s.groupPage)
	api.GET("/customer/groups/:id/events", s.groupEvents)
	api.POST("/customer/groups/:id/messages", w, s.groupSend)
	api.POST("/customer/groups/:id/images", w, s.groupImageUp)
	api.POST("/customer/groups/:id/read", s.groupRead)
	api.POST("/customer/groups/:id/leave", w, s.groupLeave)
	api.POST("/customer/groups/:id/notify", w, s.groupNotify)
	api.POST("/customer/groups/:id/hide", w, s.groupHide)
	api.DELETE("/customer/groups/:id/hide/:handle", w, s.groupUnhide)
	api.POST("/customer/groups/:id/report", s.limit(s.reportLimit), s.groupReport)

	auth.GET("/merchant/branches/:bid/groups", s.storeGroups)
	auth.POST("/merchant/branches/:bid/groups", s.createGroup)
	auth.GET("/merchant/branches/:bid/groups/events", s.storeGroupEvents)
	auth.GET("/merchant/branches/:bid/group-badge", s.storeGroupBadge)
	auth.POST("/merchant/branches/:bid/group-codes/reset", s.resetBrandGroupCode)
	auth.GET("/merchant/branches/:bid/group-bans", s.groupBans)
	auth.POST("/merchant/branches/:bid/group-bans/:cid/unban", s.groupUnban)
	auth.PATCH("/merchant/branches/:bid/groups/:id", s.updateGroup)
	auth.POST("/merchant/branches/:bid/groups/:id/mute-all", s.groupMuteAll)
	auth.POST("/merchant/branches/:bid/groups/:id/reset-code", s.resetGroupCode)
	auth.POST("/merchant/branches/:bid/groups/:id/dissolve", s.dissolveGroup)
	auth.GET("/merchant/branches/:bid/groups/:id/messages", s.storeGroupMessages)
	auth.POST("/merchant/branches/:bid/groups/:id/messages", s.storeGroupSend)
	auth.POST("/merchant/branches/:bid/groups/:id/images", s.storeGroupImage)
	auth.POST("/merchant/branches/:bid/groups/:id/read", s.storeGroupRead)
	auth.POST("/merchant/branches/:bid/groups/:id/messages/:mid/delete", s.storeGroupDelete)
	auth.POST("/merchant/branches/:bid/groups/:id/messages/:mid/report", s.storeGroupReport)
	auth.GET("/merchant/branches/:bid/groups/:id/members", s.groupMembers)
	auth.POST("/merchant/branches/:bid/groups/:id/members/:cid/mute", s.groupMemberMute)
	auth.POST("/merchant/branches/:bid/groups/:id/members/:cid/remove", s.groupMemberRemove)
	auth.POST("/merchant/branches/:bid/groups/:id/members/:cid/ban", s.groupMemberBan)
	auth.GET("/merchant/branches/:bid/groups/:id/log", s.groupLog)

	admin.GET("/community/groups", s.adminGroups)
	admin.GET("/community/groups/:id", s.adminGroup)
	admin.POST("/community/groups/:id/action", s.adminGroupAction)
	admin.GET("/community/group-rules", s.groupRules)
	admin.PUT("/community/group-rules", s.saveGroupRules)
	admin.GET("/community/group-countries", s.groupCountries)
	admin.PUT("/community/group-countries", s.setGroupCountry)
	admin.GET("/community/group-limits/:bid", s.groupLimits)
	admin.PUT("/community/group-limits/:bid", s.setGroupLimits)
}

// ---- customers ----

func (s *Server) groupJoinInfo(c *gin.Context) {
	var cid int64
	if cu, err := s.customer(c); err == nil {
		cid = cu.ID
	}
	out, err := s.App.GroupJoinInfoOf(c, c.Query("code"), cid)
	reply(c, out, err)
}

// storeGroupEntry is the line on a store's page: null when it has no group.
func (s *Server) storeGroupEntry(c *gin.Context) {
	var cid int64
	if cu, err := s.customer(c); err == nil {
		cid = cu.ID
	}
	out, err := s.App.StoreGroupEntry(c, c.Param("slug"), queryInt(c, "brand"), cid)
	reply(c, gin.H{"group": out}, err)
}

func (s *Server) groupImage(c *gin.Context) {
	f, err := s.App.GroupImageFile(c, c.Param("token"))
	sendFile(c, f, err, "private, max-age=31536000, immutable", privateRedirect)
}

func (s *Server) myGroups(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyGroups(c, cu.ID)
	reply(c, gin.H{"groups": list}, err)
}

func (s *Server) joinGroup(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.GroupJoinIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.JoinGroup(c, cu.ID, in)
	reply(c, out, err)
}

// myGroup reads the signed-in customer and :id.
func (s *Server) myGroup(c *gin.Context) (*app.Customer, int64, bool) {
	cu, ok := s.me(c)
	if !ok {
		return nil, 0, false
	}
	id, ok := idParam(c, "id")
	return cu, id, ok
}

func (s *Server) groupPage(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	// a member's page after a hint: only what is new (§17.6)
	if after := queryInt(c, "after"); after > 0 && c.Query("news") == "1" {
		out, err := s.App.GroupNews(c, cu.ID, id, after, reqLang(c))
		reply(c, out, err)
		return
	}
	out, err := s.App.GroupOf(c, cu.ID, id, queryInt(c, "after"), queryInt(c, "before"), reqLang(c))
	reply(c, out, err)
}

// groupEvents is the stream of a group's hints, for its members.
func (s *Server) groupEvents(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if err := s.App.GroupMemberCheck(c, cu.ID, id); err != nil {
		fail(c, err)
		return
	}
	s.Hub.serve(c, &subscription{group: id})
}

func (s *Server) groupSend(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in app.GroupSendIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.GroupSend(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) groupImageUp(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if body, ok := pictureBody(c, app.UploadActor{Type: "customer", ID: cu.ID}); ok {
		out, err := s.App.CustomerGroupImage(c, cu.ID, id, body)
		reply(c, out, err)
	}
}

func (s *Server) groupRead(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Seq int64 `json:"seq"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReadGroup(c, cu.ID, id, in.Seq))
}

func (s *Server) groupLeave(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.LeaveGroup(c, cu.ID, id))
	}
}

func (s *Server) groupNotify(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetGroupNotify(c, cu.ID, id, in.On))
}

func (s *Server) groupHide(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Seq int64 `json:"seq"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HideInGroup(c, cu.ID, id, in.Seq))
}

func (s *Server) groupUnhide(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		reply(c, gin.H{"ok": true}, s.App.UnhideInGroup(c, cu.ID, id, c.Param("handle")))
	}
}

func (s *Server) groupReport(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in app.GroupReportIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportInGroup(c, cu.ID, id, in))
}

// ---- the store ----

func (s *Server) storeGroups(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupDesk); ok {
		out, err := s.App.StoreGroups(c, bid, currentUser(c))
		reply(c, out, err)
	}
}

func (s *Server) createGroup(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	var in app.GroupIn
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.CreateGroup(c, bid, currentUser(c), in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) storeGroupEvents(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupDesk); ok {
		s.Hub.serve(c, &subscription{groupBranch: bid})
	}
}

func (s *Server) storeGroupBadge(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupDesk); ok {
		out, err := s.App.StoreGroupBadge(c, bid, currentUser(c))
		reply(c, out, err)
	}
}

func (s *Server) resetBrandGroupCode(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		code, err := s.App.ResetGroupCode(c, bid, currentUser(c), 0, queryInt(c, "brand"))
		reply(c, gin.H{"code": code}, err)
	}
}

func (s *Server) groupBans(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		list, err := s.App.GroupBans(c, bid, currentUser(c), queryInt(c, "brand"))
		reply(c, gin.H{"bans": list}, err)
	}
}

func (s *Server) groupUnban(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok {
		reply(c, gin.H{"ok": true}, s.App.UnbanGroupMember(c, bid, currentUser(c), queryInt(c, "brand"), cid))
	}
}

// storeGroupScope reads :bid with the permission and :id.
func storeGroupScope(c *gin.Context, perms []string) (bid, id int64, ok bool) {
	if bid, ok = branchScope(c, perms); !ok {
		return 0, 0, false
	}
	id, ok = idParam(c, "id")
	return bid, id, ok
}

func (s *Server) updateGroup(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pGroupManage)
	var in app.GroupIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.UpdateGroup(c, bid, currentUser(c), id, in))
}

func (s *Server) groupMuteAll(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MuteAllGroup(c, bid, currentUser(c), id, in.Minutes))
}

func (s *Server) resetGroupCode(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		code, err := s.App.ResetGroupCode(c, bid, currentUser(c), id, 0)
		reply(c, gin.H{"code": code}, err)
	}
}

func (s *Server) dissolveGroup(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		reply(c, gin.H{"ok": true}, s.App.DissolveGroup(c, bid, currentUser(c), id))
	}
}

func (s *Server) storeGroupMessages(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pChat); ok {
		list, more, err := s.App.StoreGroupMessages(c, bid, currentUser(c), id, queryInt(c, "after"), queryInt(c, "before"), reqLang(c))
		reply(c, gin.H{"messages": list, "more": more}, err)
	}
}

func (s *Server) storeGroupSend(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	var in app.GroupSendIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.GroupStaffSend(c, bid, currentUser(c), id, in)
	reply(c, out, err)
}

func (s *Server) storeGroupImage(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	if body, ok := pictureBody(c, uploadActor(c, "staff")); ok {
		out, err := s.App.StaffGroupImage(c, bid, currentUser(c), id, body)
		reply(c, out, err)
	}
}

func (s *Server) storeGroupRead(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	var in struct {
		Seq int64 `json:"seq"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreGroupRead(c, bid, id, in.Seq))
}

func (s *Server) storeGroupDelete(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	if mid, ok := idParam(c, "mid"); ok {
		reply(c, gin.H{"ok": true}, s.App.StoreGroupDelete(c, bid, currentUser(c), id, mid))
	}
}

func (s *Server) storeGroupReport(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	mid, ok := idParam(c, "mid")
	var in struct {
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.StoreGroupReport(c, bid, currentUser(c), id, mid, in.Reason, in.Note))
}

func (s *Server) groupMembers(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pChat); ok {
		list, err := s.App.GroupMembers(c, bid, currentUser(c), id, c.Query("q"), c.Query("filter"))
		reply(c, gin.H{"members": list}, err)
	}
}

func (s *Server) groupMemberMute(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	cid, ok := idParam(c, "cid")
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MuteGroupMember(c, bid, currentUser(c), id, cid, in.Minutes))
}

func (s *Server) groupMemberRemove(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok {
		reply(c, gin.H{"ok": true}, s.App.RemoveGroupMember(c, bid, currentUser(c), id, cid))
	}
}

func (s *Server) groupMemberBan(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pGroupManage)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok {
		reply(c, gin.H{"ok": true}, s.App.BanGroupMember(c, bid, currentUser(c), id, cid))
	}
}

func (s *Server) groupLog(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pChat); ok {
		list, err := s.App.GroupLogOf(c, bid, currentUser(c), id)
		reply(c, gin.H{"log": list}, err)
	}
}

// ---- the platform ----

func (s *Server) adminGroups(c *gin.Context) {
	list, err := s.App.AdminGroups(c, app.AdminGroupFilter{Country: c.Query("country"), Q: c.Query("q"), Status: c.Query("status")})
	reply(c, gin.H{"groups": list}, err)
}

func (s *Server) adminGroup(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminGroupOf(c, id, queryInt(c, "before"))
		reply(c, out, err)
	}
}

func (s *Server) adminGroupAction(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.AdminGroupAction
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ActOnGroup(c, adminActor(c), id, in))
}

func (s *Server) groupRules(c *gin.Context) {
	r, err := s.App.GroupRulesOf(c)
	reply(c, r, err)
}

func (s *Server) saveGroupRules(c *gin.Context) {
	var in app.GroupRules
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveGroupRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) groupCountries(c *gin.Context) {
	list, err := s.App.GroupCountries(c)
	reply(c, gin.H{"countries": list}, err)
}

func (s *Server) setGroupCountry(c *gin.Context) {
	var in app.GroupCountry
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetGroupCountry(c, adminActor(c), in))
}

func (s *Server) groupLimits(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		out, err := s.App.GroupStoreLimitsOf(c, bid)
		reply(c, out, err)
	}
}

func (s *Server) setGroupLimits(c *gin.Context) {
	bid, ok := idParam(c, "bid")
	var in app.GroupStoreLimits
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetGroupStoreLimits(c, adminActor(c), bid, in))
}
