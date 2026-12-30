package httpapi

import (
	"context"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Store posts and the community under them (internal/app/posts.go,
// moderation.go, docs/FEED_PLAZA_DESIGN.md): the store page's "动态" tab,
// likes, comments and reports for customers; the store's own posts and its
// answers; the platform's queue, decisions, appeals, rules and word list.

var pPost = need(app.PermPostWrite)

func (s *Server) postRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	// customers: reading needs no sign-in, writing does
	api.GET("/stores/:slug/posts", s.cdnImages, s.storeFeed)
	// ?edit=1: to be changed by who wrote it, with the pictures' addresses as
	// they are saved back
	api.GET("/posts/:id", func(c *gin.Context) {
		if c.Query("edit") != "1" {
			s.cdnImages(c)
		}
	}, s.postDetail)
	api.GET("/posts/:id/translation", s.postTranslation("post"))
	// "TA 的其他动态" under a post (docs/FOLLOW_DESIGN.md GS45)
	api.GET("/posts/:id/others", s.cdnImages, s.postOthers)
	// "更多推荐" under a post (docs/PLAZA_RECO_DESIGN.md RC70, RC71)
	api.GET("/posts/:id/more", s.cdnImages, s.postMore)
	api.GET("/post-comments/:id/translation", s.postTranslation("comment"))
	api.POST("/posts/:id/like", w, s.likePost)
	// 收藏 (docs/PLAZA_RECO_DESIGN.md Q14, §16.4)
	api.POST("/customer/posts/:id/save", w, s.savePost(true))
	api.DELETE("/customer/posts/:id/save", w, s.savePost(false))
	api.GET("/customer/saves", s.cdnImages, s.mySaves)
	api.POST("/posts/:id/comments", w, s.addComment)
	api.DELETE("/customer/post-comments/:id", w, s.deleteMyComment)
	api.POST("/community/reports", s.limit(s.reportLimit), s.reportContent)
	api.GET("/customer/community", s.myCommunity)
	api.POST("/customer/community/join", w, s.joinCommunity)
	api.GET("/customer/community/actions", s.myCommunityActions)
	api.POST("/customer/community/actions/:id/appeal", w, s.customerAppeal)
	api.GET("/people/:handle/avatar", s.communityAvatar)
	// who saw, opened, went to the store (post_stats.go)
	api.POST("/posts/events", s.limit(s.mallLimit), s.postEvents)

	// the store (§5)
	auth.GET("/merchant/branches/:bid/posts", s.storePosts)
	auth.POST("/merchant/branches/:bid/posts", s.createPosts)
	auth.PUT("/merchant/branches/:bid/posts/:id", s.editPost)
	auth.DELETE("/merchant/branches/:bid/posts/:id", s.deletePost)
	auth.POST("/merchant/branches/:bid/posts/:id/pin", s.pinPost)
	auth.GET("/merchant/branches/:bid/posts/:id/comments", s.storePostComments)
	auth.POST("/merchant/branches/:bid/posts/:id/comments", s.storeComment)
	auth.POST("/merchant/branches/:bid/post-comments/:id/fold", s.foldComment)
	auth.DELETE("/merchant/branches/:bid/post-comments/:id", s.deleteStoreComment)
	auth.POST("/merchant/branches/:bid/post-comments/:id/report", s.storeReportComment)
	auth.POST("/merchant/branches/:bid/post-seen", s.seenStoreComments)
	auth.GET("/merchant/branches/:bid/post-actions", s.storeCommunityActions)
	auth.POST("/merchant/branches/:bid/post-actions/:id/appeal", s.storeAppeal)
	auth.POST("/merchant/branches/:bid/post-videos", s.uploadPostVideo)
	auth.POST("/merchant/branches/:bid/post-videos/:id/poster", s.uploadPostVideoPoster)
	auth.GET("/merchant/branches/:bid/post-nudge", s.storePostNudge)
	auth.POST("/merchant/branches/:bid/post-write", s.writePost)

	// the platform (§11)
	admin.GET("/community/queue", s.modQueue)
	admin.POST("/community/cases", s.openPostCase)
	admin.GET("/community/cases/:id", s.modCase)
	admin.POST("/community/cases/:id/decide", s.decideCase)
	admin.GET("/community/cases/:id/translation", s.translateCase)
	admin.GET("/community/people", s.communityPeople)
	admin.GET("/community/people/:id", s.communityPerson)
	admin.POST("/community/people/:id/mute", s.muteCustomer)
	admin.POST("/community/people/:id/unmute", s.unmuteCustomer)
	admin.POST("/community/people/:id/cleanup", s.cleanupCustomer)
	admin.GET("/community/appeals", s.appeals)
	admin.POST("/community/appeals/:id/decide", s.decideAppeal)
	admin.GET("/community/settings", s.communitySettings)
	admin.PUT("/community/settings", s.saveCommunitySettings)
	admin.GET("/community/words", s.communityWords)
	admin.POST("/community/words", s.addCommunityWords)
	admin.DELETE("/community/words/:id", s.deleteCommunityWord)
	admin.POST("/community/words/scan", s.scanCommunityWords)
	admin.GET("/community/overview", s.communityOverview)
}

func (s *Server) postEvents(c *gin.Context) {
	var in app.PostEventsIn
	if !bind(c, &in) {
		return
	}
	err := s.App.RecordPostEvents(c, s.viewer(c).CustomerID, in)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) storePostNudge(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	out, err := s.App.StorePostNudge(c, bid)
	reply(c, out, err)
}

func (s *Server) writePost(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in app.PostWriteIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	u := currentUser(c)
	text, err := s.App.WritePost(c, bid, u.ID, u.DisplayName, in)
	reply(c, gin.H{"text": text}, err)
}

func (s *Server) communityOverview(c *gin.Context) {
	month := c.Query("month")
	s.kept(c, s.overviews, func(ctx context.Context) (any, error) { return s.App.CommunityOverview(ctx, month) })
}

// viewer is who reads: the signed-in customer, or nobody.
func (s *Server) viewer(c *gin.Context) app.PostViewer {
	v := app.PostViewer{Lang: reqLang(c)}
	if cu, err := s.customer(c); err == nil {
		v.CustomerID = cu.ID
	}
	return v
}

// ---- customers ----

func (s *Server) storeFeed(c *gin.Context) {
	out, err := s.App.StoreFeed(c, c.Param("slug"), queryInt(c, "brand"), s.viewer(c), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) postDetail(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	// ?plaza=: the city whose plaza it is opened from, for a hot post read
	// there from afar (docs/PLAZA_HEAT_DESIGN.md §7.3)
	out, err := s.App.PostDetailIn(c, s.viewer(c), id, queryInt(c, "plaza"), position(c))
	reply(c, out, err)
}

// "更多推荐" under a post (docs/PLAZA_RECO_DESIGN.md RC70): ?offset=, ten at
// a time; without signing in the first ten (RC71). ?plaza= and ?lat=&lng=:
// the city the reader reads and where they are, as for the post itself: a
// place more than 100 km from them is not written.
func (s *Server) postMore(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	// have: the posts of it the page shows already
	var have []int64
	for _, x := range strings.Split(c.Query("have"), ",") {
		if n, err := strconv.ParseInt(x, 10, 64); err == nil && n > 0 && len(have) <= 1000 {
			have = append(have, n)
		}
	}
	out, err := s.App.PostMore(c, s.viewer(c), id, int(min(queryInt(c, "offset"), 100000)), queryInt(c, "plaza"), position(c), have...)
	reply(c, out, err)
}

func (s *Server) postOthers(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.PostOthers(c, s.viewer(c), id)
	reply(c, gin.H{"posts": out}, err)
}

func (s *Server) postTranslation(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		text, err := s.App.TranslatePost(c, s.viewer(c), kind, id)
		reply(c, gin.H{"text": text}, err)
	}
}

func (s *Server) likePost(c *gin.Context) {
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
	n, err := s.App.LikePost(c, cu.ID, id, in.On)
	reply(c, gin.H{"likes": n, "liked": in.On}, err)
}

func (s *Server) savePost(on bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		n, err := s.App.SavePost(c, cu.ID, id, on)
		reply(c, gin.H{"saves": n, "saved": on}, err)
	}
}

func (s *Server) mySaves(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.MySaves(c, app.PostViewer{CustomerID: cu.ID, Lang: reqLang(c)}, offsetOf(c))
	reply(c, out, err)
}

func (s *Server) addComment(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.CommentIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.AddComment(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) deleteMyComment(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteMyComment(c, cu.ID, id))
}

func (s *Server) reportContent(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.Report(c, app.Reporter{CustomerID: cu.ID}, in))
}

func (s *Server) myCommunity(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.CommunityOf(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) joinCommunity(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CommunityJoin
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.JoinCommunity(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) myCommunityActions(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.MyCommunityActions(c, cu.ID)
	reply(c, gin.H{"actions": list}, err)
}

func (s *Server) customerAppeal(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.AppealIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.Appeal(c, app.Reporter{CustomerID: cu.ID}, id, in))
}

func (s *Server) communityAvatar(c *gin.Context) {
	f, err := s.App.CommunityAvatar(c, c.Param("handle"))
	sendFile(c, f, err, "public, max-age=300", "public, max-age=300")
}

// ---- the store ----

func (s *Server) postScope(c *gin.Context) (bid, id int64, ok bool) {
	if bid, ok = branchScope(c, pPost); !ok {
		return
	}
	id, ok = idParam(c, "id")
	return
}

func (s *Server) storePosts(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	out, err := s.App.StorePosts(c, bid, queryInt(c, "brand"), c.Query("status"), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) createPosts(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in app.PostIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreatePosts(c, bid, currentUser(c).ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) editPost(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	var in app.PostIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.EditPost(c, bid, id, in))
}

func (s *Server) deletePost(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeletePost(c, bid, id))
}

func (s *Server) pinPost(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PinPost(c, bid, id, in.On))
}

func (s *Server) storePostComments(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	if !ok {
		return
	}
	list, err := s.App.StorePostComments(c, bid, id)
	reply(c, gin.H{"comments": list}, err)
}

func (s *Server) storeComment(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	var in app.CommentIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.StoreComment(c, bid, currentUser(c).ID, id, in)
	reply(c, out, err)
}

func (s *Server) foldComment(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FoldComment(c, bid, id, in.On))
}

func (s *Server) deleteStoreComment(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteStoreComment(c, bid, id))
}

func (s *Server) storeReportComment(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	var in app.ReportIn
	if !ok || !bind(c, &in) {
		return
	}
	in.Kind, in.ID = "comment", id
	reply(c, gin.H{"ok": true}, s.App.Report(c, app.Reporter{BranchID: bid}, in))
}

func (s *Server) seenStoreComments(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SeenStoreComments(c, bid))
}

func (s *Server) storeCommunityActions(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	list, err := s.App.StoreCommunityActions(c, bid)
	reply(c, gin.H{"actions": list}, err)
}

func (s *Server) storeAppeal(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	var in app.AppealIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.Appeal(c, app.Reporter{BranchID: bid}, id, in))
}

func (s *Server) uploadPostVideo(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "staff"), app.MediaVideoMax, "the video is larger than 20 MB")
	if !ok {
		return
	}
	m, err := s.App.AddPostVideo(c, bid, up)
	reply(c, m, err)
}

func (s *Server) uploadPostVideoPoster(c *gin.Context) {
	bid, id, ok := s.postScope(c)
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the cover is larger than 600 KB")
	if !ok {
		return
	}
	m, err := s.App.SetPostVideoPoster(c, bid, id, up)
	reply(c, m, err)
}

// ---- the platform ----

func (s *Server) modQueue(c *gin.Context) {
	list, total, counts, err := s.App.ModQueue(c, app.ModQueueFilter{Status: c.Query("status"), Kind: c.Query("kind"),
		Source: c.Query("source"), Page: queryPage(c)})
	reply(c, gin.H{"cases": list, "total": total, "counts": counts}, err)
}

func (s *Server) modCase(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.ModCaseDetail(c, id)
	reply(c, out, err)
}

// openPostCase looks at a post by its link, without a report of it.
func (s *Server) openPostCase(c *gin.Context) {
	var in app.OpenCaseIn
	if !bind(c, &in) {
		return
	}
	id, err := s.App.OpenPostCase(c, adminActor(c), in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) decideCase(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.DecideIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideCase(c, adminActor(c), id, in))
}

func (s *Server) translateCase(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	text, err := s.App.TranslateCase(c, id)
	reply(c, gin.H{"text": text}, err)
}

func (s *Server) communityPeople(c *gin.Context) {
	list, err := s.App.CommunityPeople(c, c.Query("q"), c.Query("filter"))
	reply(c, gin.H{"people": list}, err)
}

func (s *Server) communityPerson(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.CommunityPersonOf(c, id)
	reply(c, out, err)
}

func (s *Server) muteCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.MuteIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MuteCustomer(c, adminActor(c), id, in))
}

func (s *Server) unmuteCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.UnmuteCustomer(c, adminActor(c), id))
}

func (s *Server) cleanupCustomer(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.CleanupIn
	if !ok || !bind(c, &in) {
		return
	}
	n, err := s.App.CleanupCustomer(c, adminActor(c), id, in)
	reply(c, gin.H{"removed": n}, err)
}

func (s *Server) appeals(c *gin.Context) {
	list, err := s.App.Appeals(c, c.Query("status"))
	reply(c, gin.H{"appeals": list}, err)
}

func (s *Server) decideAppeal(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.AppealDecision
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideAppeal(c, adminActor(c), id, in))
}

func (s *Server) communitySettings(c *gin.Context) {
	r, err := s.App.CommunityRulesOf(c)
	reply(c, r, err)
}

func (s *Server) saveCommunitySettings(c *gin.Context) {
	var in app.CommunityRules
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveCommunityRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) communityWords(c *gin.Context) {
	list, err := s.App.CommunityWordList(c)
	reply(c, gin.H{"words": list}, err)
}

func (s *Server) addCommunityWords(c *gin.Context) {
	var in app.WordIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.AddCommunityWords(c, adminActor(c), in)
	reply(c, gin.H{"added": n}, err)
}

func (s *Server) deleteCommunityWord(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteCommunityWord(c, adminActor(c), id))
}

func (s *Server) scanCommunityWords(c *gin.Context) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	n, err := s.App.ScanWords(c, adminActor(c), in.IDs)
	reply(c, gin.H{"found": n}, err)
}
