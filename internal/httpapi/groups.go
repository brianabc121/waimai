package httpapi

import (
	"strconv"
	"strings"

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
	// the group's home and its tabs (docs/PROFILE_MOMENTS_DESIGN.md §7)
	api.GET("/customer/groups/:id/home", s.groupHome)
	api.GET("/customer/groups/:id/moments", s.groupMoments)
	api.POST("/customer/groups/:id/picks/:seq/refuse", w, s.groupRefusePick)
	api.POST("/customer/groups/:id/messages", w, s.groupSend)
	api.POST("/customer/groups/:id/messages/:seq/recall", w, s.groupRecall)
	api.POST("/customer/groups/:id/messages/:seq/appeal", w, s.groupVideoAppeal)
	api.PUT("/customer/groups/:id/messages/:seq/reaction", w, s.groupReact)
	api.POST("/customer/groups/:id/images", w, s.groupImageUp)
	api.POST("/customer/groups/:id/read", s.groupRead)
	api.POST("/customer/groups/:id/news", s.groupNews)
	api.POST("/customer/groups/:id/reacts-seen", s.groupReactsSeen)
	api.POST("/customer/groups/:id/leave", w, s.groupLeave)
	api.POST("/customer/groups/:id/notify", w, s.groupNotify)
	api.POST("/customer/groups/:id/hide", w, s.groupHide)
	api.DELETE("/customer/groups/:id/hide/:handle", w, s.groupUnhide)
	api.POST("/customer/groups/:id/report", s.limit(s.reportLimit), s.groupReport)
	api.POST("/customer/groups/:id/tap", s.groupTap)
	api.GET("/customer/group-perks", s.groupPerks)
	api.POST("/customer/group-perks/:id/claim", w, s.claimGroupPerk)
	api.POST("/customer/group-perks/:id/remind", w, s.remindGroupPerk)
	api.POST("/customer/group-perks/:id/vote", w, s.voteGroupPoll)

	auth.GET("/merchant/branches/:bid/groups", s.storeGroups)
	auth.POST("/merchant/branches/:bid/groups", s.createGroup)
	auth.GET("/merchant/branches/:bid/groups/events", s.storeGroupEvents)
	auth.POST("/merchant/branches/:bid/group-codes/reset", s.resetBrandGroupCode)
	auth.GET("/merchant/branches/:bid/group-bans", s.groupBans)
	auth.POST("/merchant/branches/:bid/group-bans/:cid/unban", s.groupUnban)
	auth.PATCH("/merchant/branches/:bid/groups/:id", s.updateGroup)
	auth.POST("/merchant/branches/:bid/groups/:id/mute-all", s.groupMuteAll)
	auth.POST("/merchant/branches/:bid/groups/:id/reset-code", s.resetGroupCode)
	auth.POST("/merchant/branches/:bid/groups/:id/dissolve", s.dissolveGroup)
	auth.GET("/merchant/branches/:bid/groups/:id/messages", s.looks(app.ViewGroup), s.storeGroupMessages)
	auth.POST("/merchant/branches/:bid/groups/:id/messages", s.storeGroupSend)
	auth.POST("/merchant/branches/:bid/groups/:id/images", s.storeGroupImage)
	auth.POST("/merchant/branches/:bid/groups/:id/read", s.storeGroupRead)
	// 已读未读 (docs/READ_RECEIPT_DESIGN.md §7): how many read the store's
	// messages, "不用回", "标为未读", "全部标为已读"
	auth.GET("/merchant/branches/:bid/groups/:id/views", s.storeGroupViews)
	auth.PUT("/merchant/branches/:bid/groups/:id/skip", s.storeGroupSkip)
	auth.PUT("/merchant/branches/:bid/groups/:id/mark", s.storeGroupMark)
	auth.POST("/merchant/branches/:bid/groups/read-all", s.storeGroupReadAll)
	auth.POST("/merchant/branches/:bid/groups/:id/messages/:mid/delete", s.storeGroupDelete)
	auth.POST("/merchant/branches/:bid/groups/:id/messages/:mid/report", s.storeGroupReport)
	auth.GET("/merchant/branches/:bid/groups/:id/members", s.groupMembers)
	auth.POST("/merchant/branches/:bid/groups/:id/members/:cid/mute", s.groupMemberMute)
	auth.POST("/merchant/branches/:bid/groups/:id/members/:cid/remove", s.groupMemberRemove)
	auth.POST("/merchant/branches/:bid/groups/:id/members/:cid/ban", s.groupMemberBan)
	auth.GET("/merchant/branches/:bid/groups/:id/log", s.groupLog)
	// the group's 动态 on the desk: posts and picks (docs/PROFILE_MOMENTS_DESIGN.md §9)
	auth.GET("/merchant/branches/:bid/groups/:id/moments", s.storeGroupMoments)
	auth.POST("/merchant/branches/:bid/groups/:id/picks/:mid", s.storePick)
	auth.DELETE("/merchant/branches/:bid/groups/:id/picks/:mid", s.storePick)
	auth.PUT("/merchant/branches/:bid/groups/:id/pin", s.storeGroupPin)
	auth.GET("/merchant/branches/:bid/group-gift", s.groupGift)
	auth.PUT("/merchant/branches/:bid/group-gift", s.saveGroupGift)
	auth.GET("/merchant/branches/:bid/group-perks", s.storeGroupPerks)
	auth.POST("/merchant/branches/:bid/group-perks", s.sendGroupPerk)
	auth.POST("/merchant/branches/:bid/group-perks/:id/end", s.endGroupPerk)
	auth.POST("/merchant/branches/:bid/group-perks/:id/result", s.pollResult)
	auth.GET("/merchant/branches/:bid/group-receipt", s.groupReceipt)
	auth.PUT("/merchant/branches/:bid/group-receipt", s.setGroupReceipt)
	auth.GET("/merchant/branches/:bid/group-schedules", s.groupSchedules)
	auth.POST("/merchant/branches/:bid/group-schedules", s.saveGroupSchedule)
	auth.PUT("/merchant/branches/:bid/group-schedules/:id", s.saveGroupSchedule)
	auth.POST("/merchant/branches/:bid/group-schedules/:id/cancel", s.cancelGroupSchedule)
	auth.GET("/merchant/branches/:bid/group-stats", s.groupStats)

	admin.GET("/community/groups", s.adminGroups)
	admin.GET("/community/groups/:id", s.looks(app.ViewGroup), s.adminGroup)
	admin.POST("/community/groups/:id/action", s.adminGroupAction)
	admin.GET("/community/group-rules", s.groupRules)
	admin.PUT("/community/group-rules", s.saveGroupRules)
	admin.GET("/community/group-countries", s.groupCountries)
	admin.PUT("/community/group-countries", s.setGroupCountry)
	admin.GET("/community/group-gift-alerts", s.groupGiftAlerts)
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
	f, err := s.App.GroupImageFor(c, c.Param("token"), s.fileViewer(c))
	sendFile(c, f, err, chatFileCache, chatFileCache)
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
	in.IP = c.ClientIP()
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

func (s *Server) groupHome(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.GroupHomeOf(c, cu.ID, id, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) groupMoments(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		out, err := s.App.GroupMomentsOf(c, cu.ID, id, c.Query("tab"), int(queryInt(c, "offset")), reqLang(c))
		reply(c, out, err)
	}
}

// groupNews takes {"seq": …}, how far the member read, and answers like
// groupPage with ?news=1: in a group that talks, one request where there
// were two (docs/IM_PERF_DESIGN.md LT10).
func (s *Server) groupNews(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Seq int64 `json:"seq"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if queryInt(c, "after") <= 0 || c.Query("news") != "1" {
		fail(c, app.ErrValidation("after and news=1"))
		return
	}
	if err := s.App.ReadGroup(c, cu.ID, id, in.Seq); err != nil {
		fail(c, err)
		return
	}
	s.groupOf(c, cu, id)
}

func (s *Server) groupPage(c *gin.Context) {
	if cu, id, ok := s.myGroup(c); ok {
		s.groupOf(c, cu, id)
	}
}

func (s *Server) groupOf(c *gin.Context, cu *app.Customer, id int64) {
	// a member's page after a hint: only what is new (§17.6)
	// with what changed since the page last read (docs/IM_UX_DESIGN.md §6.8, §6.9)
	// by the database's clock, which writes when a message changed (review 58fcf7d M27)
	now, err := s.App.ChangesSince(c)
	if err != nil {
		fail(c, err)
		return
	}
	changed := func() ([]app.GroupMsg, error) {
		return s.App.GroupChanged(c, cu.ID, id, queryInt(c, "after"), sinceParam(c), reqLang(c))
	}
	if after := queryInt(c, "after"); after > 0 && c.Query("news") == "1" {
		out, err := s.App.GroupNews(c, cu.ID, id, after, reqLang(c))
		if err == nil {
			out.Now = now
			out.Changed, err = changed()
		}
		reply(c, out, err)
		return
	}
	out, err := s.App.GroupOf(c, cu.ID, id, queryInt(c, "after"), queryInt(c, "before"), reqLang(c))
	if err == nil {
		out.Now = now
		out.Changed, err = changed()
	}
	reply(c, out, err)
}

// groupRecall takes back one of the member's messages (§6.9).
func (s *Server) groupRecall(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if seq, ok := idParam(c, "seq"); ok {
		reply(c, gin.H{"ok": true}, s.App.GroupRecall(c, cu.ID, id, seq))
	}
}

// groupRefusePick is the writer's "不同意" to their message kept on the
// group's home (docs/PROFILE_MOMENTS_DESIGN.md §7.5).
func (s *Server) groupRefusePick(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	if seq, ok := idParam(c, "seq"); ok {
		reply(c, gin.H{"ok": true}, s.App.RefusePick(c, cu.ID, id, seq))
	}
}

// groupReact sets the member's reaction to a message, "" taking it back (§6.8).
func (s *Server) groupReact(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	seq, ok := idParam(c, "seq")
	var in struct {
		Emoji string `json:"emoji"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.GroupReactTo(c, cu.ID, id, seq, in.Emoji))
	}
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
	s.Hub.serve(c, &subscription{group: id, member: cu.ID, page: s.pageOfCustomer(c)})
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

// groupVideoAppeal: the sender of a video the model would not let out asks
// the platform to look at it (docs/CHAT_VIDEO_DESIGN.md §11).
func (s *Server) groupVideoAppeal(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	if !ok {
		return
	}
	seq, ok := idParam(c, "seq")
	var in struct {
		Text string `json:"text"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AppealGroupVideo(c, cu.ID, id, seq, in.Text))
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

// groupReactsSeen takes {"seqs": [...]}: the member saw the reactions to
// those of their own messages (docs/READ_RECEIPT_DESIGN.md §9).
func (s *Server) groupReactsSeen(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Seqs []int64 `json:"seqs"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.GroupReactsSeen(c, cu.ID, id, in.Seqs))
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
		// Mode, in a group customers made: all, mention, off, or "auto" for
		// what the group's size says (docs/USER_GROUP_DESIGN.md ZQ15)
		Mode string `json:"mode"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.Mode != "" {
		if in.Mode == "auto" {
			in.Mode = ""
		}
		reply(c, gin.H{"ok": true}, s.App.SetOwnNotify(c, cu.ID, id, in.Mode))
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

func (s *Server) groupTap(c *gin.Context) {
	cu, id, ok := s.myGroup(c)
	var in struct {
		Seq int64 `json:"seq"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.TapGroupMsg(c, cu.ID, id, in.Seq))
}

// groupPerks are perks as the member sees them now (?ids=1,2,3).
func (s *Server) groupPerks(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var ids []int64
	for _, x := range strings.Split(c.Query("ids"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	list, err := s.App.GroupPerks(c, cu.ID, ids, reqLang(c))
	reply(c, gin.H{"perks": list}, err)
}

// myPerk reads the signed-in customer and the perk :id.
func (s *Server) myPerk(c *gin.Context) (*app.Customer, int64, bool) {
	return s.myGroup(c)
}

func (s *Server) claimGroupPerk(c *gin.Context) {
	if cu, id, ok := s.myPerk(c); ok {
		out, err := s.App.ClaimGroupPerk(c, cu.ID, id)
		reply(c, out, err)
	}
}

func (s *Server) remindGroupPerk(c *gin.Context) {
	cu, id, ok := s.myPerk(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RemindGroupPerk(c, cu.ID, id, in.On))
}

func (s *Server) voteGroupPoll(c *gin.Context) {
	cu, id, ok := s.myPerk(c)
	var in struct {
		Choices []int `json:"choices"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.VoteGroupPoll(c, cu.ID, id, in.Choices, reqLang(c))
	reply(c, out, err)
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
		s.Hub.serve(c, &subscription{groupBranch: bid, page: pageOfUser(c)})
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
	reply(c, gin.H{"ok": true}, s.App.StoreGroupRead(c, bid, currentUser(c), id, in.Seq))
}

// storeGroupViews is "86/128 已读" again under the store's messages on
// screen, seqs=1,2,3 (docs/READ_RECEIPT_DESIGN.md §7).
func (s *Server) storeGroupViews(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	var seqs []int64
	for _, x := range strings.Split(c.Query("seqs"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && n > 0 {
			seqs = append(seqs, n)
		}
	}
	views, err := s.App.StoreGroupViews(c, bid, currentUser(c), id, seqs)
	reply(c, gin.H{"views": views}, err)
}

// storeGroupSkip is "不用回" on a group's question to the store (§6.2).
func (s *Server) storeGroupSkip(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pChat); ok {
		reply(c, gin.H{"ok": true}, s.App.SkipStoreGroup(c, bid, currentUser(c), id))
	}
}

// storeGroupMark is "标为未读" on a group, {"unread": false} takes it away (§6.3).
func (s *Server) storeGroupMark(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	var in struct {
		Unread bool `json:"unread"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.MarkStoreGroup(c, bid, currentUser(c), id, in.Unread))
	}
}

// storeGroupReadAll is "全部标为已读" on the store's groups: those who
// manage the groups, since the customers then see ✓✓ on everything (§6.3).
func (s *Server) storeGroupReadAll(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		n, err := s.App.ReadAllStoreGroups(c, bid, currentUser(c))
		reply(c, gin.H{"read": n}, err)
	}
}

func (s *Server) storeGroupMoments(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pChat); ok {
		out, err := s.App.StoreGroupMoments(c, bid, currentUser(c), id, int(queryInt(c, "offset")), reqLang(c))
		reply(c, out, err)
	}
}

// storePick picks a message for the group's home (POST) or takes it off (DELETE).
func (s *Server) storePick(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	if !ok {
		return
	}
	if mid, ok := idParam(c, "mid"); ok {
		reply(c, gin.H{"ok": true}, s.App.StorePick(c, bid, currentUser(c), id, mid, c.Request.Method == "POST"))
	}
}

func (s *Server) storeGroupPin(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pChat)
	var in struct {
		PostID int64 `json:"post_id"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PinGroupPost(c, bid, currentUser(c), id, in.PostID))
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

func (s *Server) groupGift(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		out, err := s.App.GroupGiftOf(c, bid, currentUser(c), queryInt(c, "brand"))
		reply(c, out, err)
	}
}

func (s *Server) saveGroupGift(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	var in app.GroupGiftIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveGroupGift(c, bid, currentUser(c), in))
}

func (s *Server) storeGroupPerks(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		list, err := s.App.StoreGroupPerks(c, bid, currentUser(c), queryInt(c, "brand"), reqLang(c))
		reply(c, gin.H{"perks": list}, err)
	}
}

func (s *Server) sendGroupPerk(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	var in app.GroupPerkIn
	if !ok || !bind(c, &in) {
		return
	}
	in.Key = c.GetHeader("Idempotency-Key")
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.SendGroupPerk(c, bid, currentUser(c), in)
	reply(c, out, err)
}

func (s *Server) endGroupPerk(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		reply(c, gin.H{"ok": true}, s.App.EndGroupPerk(c, bid, currentUser(c), id))
	}
}

func (s *Server) pollResult(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		reply(c, gin.H{"ok": true}, s.App.PostPollResult(c, bid, currentUser(c), id, reqLang(c)))
	}
}

// groupReceipt is the brand's group code a receipt prints (§16): anyone who
// reads the store's orders prints receipts.
func (s *Server) groupReceipt(c *gin.Context) {
	if bid, ok := branchScope(c, pOrderRead); ok {
		out, err := s.App.GroupReceipt(c, bid, queryInt(c, "brand"))
		reply(c, out, err)
	}
}

func (s *Server) setGroupReceipt(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	var in struct {
		BrandID int64 `json:"brand_id"`
		On      bool  `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetGroupReceipt(c, bid, currentUser(c), in.BrandID, in.On))
}

func (s *Server) groupSchedules(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		list, err := s.App.GroupSchedules(c, bid, currentUser(c), queryInt(c, "brand"))
		reply(c, gin.H{"schedules": list}, err)
	}
}

func (s *Server) saveGroupSchedule(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	var in app.GroupScheduleIn
	if !ok || !bind(c, &in) {
		return
	}
	var id int64
	if c.Param("id") != "" {
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	id, err := s.App.SaveGroupSchedule(c, bid, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) cancelGroupSchedule(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		reply(c, gin.H{"ok": true}, s.App.CancelGroupSchedule(c, bid, currentUser(c), id))
	}
}

func (s *Server) groupStats(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		out, err := s.App.GroupStatsOf(c, bid, currentUser(c), app.GroupStatsIn{BrandID: queryInt(c, "brand"), GroupID: queryInt(c, "group"),
			From: c.Query("from"), To: c.Query("to")})
		reply(c, out, err)
	}
}

// ---- the platform ----

func (s *Server) adminGroups(c *gin.Context) {
	list, err := s.App.AdminGroups(c, app.AdminGroupFilter{Country: c.Query("country"), Q: c.Query("q"), Status: c.Query("status")})
	reply(c, gin.H{"groups": list}, err)
}

func (s *Server) groupGiftAlerts(c *gin.Context) {
	list, err := s.App.GroupGiftAlerts(c, int(queryInt(c, "days")))
	reply(c, gin.H{"alerts": list}, err)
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
