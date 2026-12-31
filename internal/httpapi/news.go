package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 河马新闻 (internal/app/news*.go, docs/NEWS_DESIGN.md): the channel and a
// news for everyone, "有用"/"收藏"/comments/forwarding for the signed-in
// customer; the desk under /admin/news for the platform's administrators
// and the news editors, who see the news only (§6.10).

func (s *Server) newsRoutes(api, auth *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/news/home", s.browse, s.newsHome)
	api.GET("/news/author/:slug", s.browse, s.newsAuthor)
	api.GET("/news/pages/:which", s.browse, s.newsTextPage)
	api.GET("/news/:id", s.browse, s.newsDetail)
	// a preview link (docs/NEWS_DESK_DESIGN.md §9): read only, not counted
	api.GET("/news/preview/:token", s.browse, s.newsPreview)
	api.GET("/news/:id/comments", s.browse, s.newsComments)
	api.POST("/news/:id/comments", w, s.addNewsComment)
	api.PUT("/news/:id/like", w, s.likeNews)
	api.PUT("/news/:id/save", w, s.keepNews)
	api.POST("/news/:id/view", w, s.viewNews)
	api.POST("/news/:id/share", s.limit(s.shareLimit), s.shareNews)
	// the second batch (docs/NEWS_DESIGN.md §13): the lists, a translation, a complaint
	api.GET("/news/list", s.browse, s.newsList)
	api.GET("/news/today", s.browse, s.newsToday)
	api.POST("/news/shares/:code/signup", w, s.newsShareSignup)
	api.POST("/news/:id/translate", w, s.translateNews)
	api.POST("/news/:id/complaints", w, s.complainNews)
	api.GET("/news-comments/:id/replies", s.browse, s.newsCommentReplies)
	api.PUT("/news-comments/:id/like", w, s.likeNewsComment)
	api.DELETE("/customer/news-comments/:id", w, s.deleteMyNewsComment)
	api.GET("/customer/news/saves", s.myNewsSaves)
	api.GET("/customer/news/comments", s.myNewsComments)
	api.GET("/customer/news/prefs", s.myNewsPrefs)
	api.PUT("/customer/news/prefs", w, s.setMyNewsPrefs)

	desk := auth.Group("/admin/news", s.requireNewsDesk)
	desk.GET("/me", s.newsDeskMe)
	desk.GET("/articles", s.newsDeskList)
	desk.POST("/articles", s.saveNews)
	desk.GET("/articles/:id", s.newsDeskArticle)
	desk.PUT("/articles/:id", s.saveNews)
	desk.DELETE("/articles/:id", s.deleteNewsDraft)
	desk.POST("/articles/:id/publish", s.newsAction("publish"))
	desk.POST("/articles/:id/submit", s.newsAction("submit"))
	desk.POST("/articles/:id/approve", s.newsAction("approve"))
	desk.POST("/articles/:id/return", s.newsAction("return"))
	desk.POST("/articles/:id/unschedule", s.newsAction("unschedule"))
	desk.POST("/articles/:id/remove", s.newsAction("remove"))
	desk.POST("/articles/:id/copy", s.copyNews)
	// the third batch (docs/NEWS_DESK_DESIGN.md §9–§11): one writer at a
	// time, the notes, the 修改稿 and 更新, a version brought back, a
	// preview link
	desk.POST("/articles/:id/lock", s.lockNews(false))
	desk.DELETE("/articles/:id/lock", s.unlockNews)
	desk.POST("/articles/:id/takeover", s.lockNews(true))
	desk.GET("/articles/:id/notes", s.newsNotes)
	desk.POST("/articles/:id/notes", s.addNewsNote)
	desk.POST("/articles/:id/update", s.updateNews)
	desk.DELETE("/articles/:id/pending", s.discardNewsPending)
	desk.POST("/articles/:id/versions/:vid/restore", s.restoreNewsVersion)
	desk.POST("/articles/:id/preview-link", s.newsPreviewLink)
	desk.PUT("/articles/:id/comment-mode", s.setNewsComments)
	desk.GET("/articles/:id/comments", s.newsDeskComments)
	desk.POST("/articles/:id/comments", s.replyNews)
	desk.PUT("/articles/:id/comments/:cid/pick", s.pickNewsComment)
	desk.POST("/articles/:id/comments/:cid/approve", s.newsCommentAction("approve"))
	desk.POST("/articles/:id/comments/:cid/hide", s.newsCommentAction("hide"))
	desk.POST("/similar", s.newsSimilar)
	desk.POST("/uploads", s.newsBeginUpload)
	desk.POST("/images", s.saveNewsImage)
	desk.GET("/sources", s.newsSources)
	desk.POST("/sources", s.saveNewsSource)
	desk.PUT("/sources/:id", s.saveNewsSource)
	desk.GET("/sections", s.newsSections)
	desk.POST("/sections", s.saveNewsSection)
	desk.PUT("/sections/:id", s.saveNewsSection)
	desk.POST("/sources/:id/fetch", s.fetchNewsSource)
	desk.GET("/inbox", s.newsInbox)
	desk.POST("/leads/:id/write", s.writeNewsLead)
	desk.POST("/leads/:id/link", s.linkNewsLead)
	desk.POST("/leads/:id/ignore", s.setNewsLead("ignore"))
	desk.POST("/leads/:id/reopen", s.setNewsLead("reopen"))
	desk.POST("/leads/:id/merge", s.setNewsLead("merge"))
	desk.GET("/licenses", s.newsLicenses)
	desk.POST("/licenses", s.saveNewsLicense)
	desk.PUT("/licenses/:id", s.saveNewsLicense)
	desk.POST("/licenses/:id/file", s.saveNewsLicenseFile)
	desk.GET("/licenses/:id/file", s.newsLicenseFile)
	desk.GET("/topics", s.newsTopics)
	desk.POST("/topics", s.saveNewsTopic)
	desk.PUT("/topics/:id", s.saveNewsTopic)
	desk.GET("/stats", s.newsStats)
	desk.GET("/complaints", s.newsComplaints)
	desk.POST("/complaints/:id", s.handleNewsComplaint)
	desk.POST("/ai-draft", s.draftNews)
	// the checks as the editor writes, the style rules (docs/NEWS_DESK_DESIGN.md §6)
	desk.POST("/check", s.checkNews)
	desk.GET("/style", s.newsStyle)
	desk.POST("/style-reports", s.reportNewsStyle)
	desk.POST("/style-reports/:id/done", requireAdmin, s.doneNewsStyleReport)
	desk.POST("/style-words", requireAdmin, s.saveNewsStyleWord)
	desk.PUT("/style-words/:id", requireAdmin, s.saveNewsStyleWord)
	desk.DELETE("/style-words/:id", requireAdmin, s.deleteNewsStyleWord)
	desk.PUT("/style-rules/:rule", requireAdmin, s.setNewsStyleRule)
	// the bylines are the administrators' (§6.10)
	desk.GET("/editors", requireAdmin, s.newsEditors)
	desk.POST("/editors", requireAdmin, s.createNewsEditor)
	desk.PUT("/editors/:uid", requireAdmin, s.saveNewsEditor)
	desk.POST("/editors/:uid/password", requireAdmin, s.resetNewsEditorPassword)
}

// ---- readers ----

// newsViewer is who reads, and where: ?cc= the country, ?plaza= the city.
func (s *Server) newsViewer(c *gin.Context) app.NewsViewer {
	v := app.NewsViewer{Lang: reqLang(c), Country: c.Query("cc"), PlazaID: queryInt(c, "plaza")}
	if cu, err := s.customer(c); err == nil {
		v.CustomerID = cu.ID
	}
	return v
}

func (s *Server) newsHome(c *gin.Context) {
	v := s.newsViewer(c)
	out, err := s.App.NewsHome(c, v, app.NewsQuery{Section: c.Query("section"), Kind: c.Query("kind"), Q: c.Query("q"),
		Offset: offsetOf(c)})
	if v.CustomerID == 0 {
		s.briefly(c, out, err)
		return
	}
	reply(c, out, err)
}

func (s *Server) newsDetail(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.NewsDetail(c, s.newsViewer(c), id)
	reply(c, out, err)
}

func (s *Server) newsPreview(c *gin.Context) {
	c.Header("X-Robots-Tag", "noindex")
	out, err := s.App.NewsPreview(c, s.newsViewer(c), c.Param("token"))
	reply(c, out, err)
}

func (s *Server) newsAuthor(c *gin.Context) {
	out, err := s.App.NewsAuthor(c, c.Param("slug"), reqLang(c), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) newsTextPage(c *gin.Context) {
	out, err := s.App.NewsTextPageOf(c, reqLang(c), c.Param("which"))
	reply(c, out, err)
}

func (s *Server) newsComments(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.NewsComments(c, s.newsViewer(c), id, c.Query("sort"), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) newsCommentReplies(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	list, err := s.App.NewsCommentReplies(c, s.newsViewer(c), id)
	reply(c, gin.H{"replies": list}, err)
}

func (s *Server) addNewsComment(c *gin.Context) {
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
	out, err := s.App.AddNewsComment(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) deleteMyNewsComment(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteMyNewsComment(c, cu.ID, id))
}

// onOff reads {"on": true|false}.
func onOff(c *gin.Context) (bool, bool) {
	var in struct {
		On bool `json:"on"`
	}
	ok := bind(c, &in)
	return in.On, ok
}

func (s *Server) likeNewsComment(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	on, ok := onOff(c)
	if !ok {
		return
	}
	n, err := s.App.LikeNewsComment(c, cu.ID, id, on)
	reply(c, gin.H{"likes": n, "liked": on}, err)
}

func (s *Server) likeNews(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	on, ok := onOff(c)
	if !ok {
		return
	}
	n, err := s.App.LikeNews(c, cu.ID, id, on)
	reply(c, gin.H{"likes": n, "liked": on}, err)
}

func (s *Server) keepNews(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	on, ok := onOff(c)
	if !ok {
		return
	}
	n, err := s.App.KeepNews(c, cu.ID, id, on)
	reply(c, gin.H{"saves": n, "saved": on}, err)
}

// viewNews counts a reading; anyone's, once a page is opened.
// viewNews counts a reading (§6.8): who is the customer, or the address and
// the browser; the country of the address when the network in front of us
// (Cloudflare) says it, else the country whose news they read.
func (s *Server) viewNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsViewIn
	if !ok || !bind(c, &in) {
		return
	}
	r := app.NewsReader{IP: c.ClientIP(), Agent: c.Request.UserAgent(), IPCountry: c.GetHeader("CF-IPCountry"), Country: c.Query("cc")}
	if cu, err := s.customer(c); err == nil {
		r.CustomerID = cu.ID
	}
	reply(c, gin.H{"ok": true}, s.App.ViewNews(c, id, r, in))
}

// shareNews counts a forwarding that left the site: a copied link, the
// phone's share sheet (§5.5; to the plaza and a chat are counted where they
// are sent).
func (s *Server) shareNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Way  string `json:"way"`
		Code string `json:"code"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	code, err := s.App.ShareNews(c, id, in.Way, in.Code)
	reply(c, gin.H{"ok": true, "code": code}, err)
}

// newsShareSignup: a new customer came by a news passed on (§5.5).
func (s *Server) newsShareSignup(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.NewsShareSignup(c, cu.ID, c.Param("code")))
	}
}

func (s *Server) newsToday(c *gin.Context) {
	list, err := s.App.NewsToday(c, s.newsViewer(c))
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) myNewsPrefs(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.NewsPrefsOf(c, cu.ID)
		reply(c, out, err)
	}
}

func (s *Server) setMyNewsPrefs(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Alert *bool `json:"alert"`
		Daily *bool `json:"daily"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SetNewsPrefs(c, cu.ID, in.Alert, in.Daily)
	reply(c, out, err)
}

func (s *Server) newsStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	out, err := s.App.NewsStats(c, newsDesk(c), app.NewsStatsQuery{Days: days})
	reply(c, out, err)
}

func (s *Server) myNewsSaves(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, more, err := s.App.MyNewsSaves(c, cu.ID, reqLang(c), offsetOf(c))
	reply(c, gin.H{"items": list, "more": more}, err)
}

func (s *Server) myNewsComments(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, more, err := s.App.MyNewsComments(c, cu.ID, offsetOf(c))
	reply(c, gin.H{"items": list, "more": more}, err)
}

// ---- the desk ----

// requireNewsDesk lets in a platform administrator or a news editor.
func (s *Server) requireNewsDesk(c *gin.Context) {
	d := app.NewsDeskOf(currentUser(c), c.ClientIP())
	if d == nil {
		fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "news editors only"))
		return
	}
	c.Set("news_desk", d)
	c.Next()
}

func newsDesk(c *gin.Context) app.NewsDesk {
	d, _ := c.Get("news_desk")
	return *d.(*app.NewsDesk)
}

func (s *Server) newsDeskMe(c *gin.Context) {
	out, err := s.App.NewsDeskInfoOf(c, newsDesk(c))
	reply(c, out, err)
}

func (s *Server) newsDeskList(c *gin.Context) {
	out, err := s.App.NewsDeskList(c, newsDesk(c), app.NewsDeskFilter{Status: c.Query("status"), Kind: c.Query("kind"),
		SectionID: queryInt(c, "section"), Country: c.Query("country"), Mine: c.Query("mine") == "1", View: c.Query("view"), Q: c.Query("q"), Page: queryPage(c)})
	reply(c, out, err)
}

func (s *Server) newsDeskArticle(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.NewsDeskArticleOf(c, newsDesk(c), id)
	reply(c, out, err)
}

// saveNews writes a new draft (POST) or changes one (PUT); the answer is the
// news as the editor's page shows it.
func (s *Server) saveNews(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.NewsIn
	if !bind(c, &in) {
		return
	}
	d := newsDesk(c)
	id, err := s.App.SaveNewsKeyed(c, d, id, in, c.GetHeader("Idempotency-Key"))
	if err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.NewsDeskArticleOf(c, d, id)
	reply(c, out, err)
}

func (s *Server) deleteNewsDraft(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteNewsDraft(c, newsDesk(c), id))
}

// newsAction moves a news on: out, to review, approved, back to its
// writer, off the schedule, taken down. The answer is the news as it is now.
func (s *Server) newsAction(what string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		var in struct {
			Note   string `json:"note"`
			Reason string `json:"reason"`
			// approving: the save the reviewer read, and for a news not out
			// yet, how much it weighs and when it goes out (nil: now)
			Rev       int        `json:"rev"`
			Weight    string     `json:"weight"`
			PublishAt *time.Time `json:"publish_at"`
		}
		if c.Request.ContentLength != 0 && !bind(c, &in) { // -1: sent in chunks (B31-9)
			return
		}
		d := newsDesk(c)
		var err error
		switch what {
		case "publish":
			_, err = s.App.PublishNews(c, d, id)
		case "submit":
			err = s.App.SubmitNews(c, d, id)
		case "approve":
			_, err = s.App.ApproveNewsAs(c, d, id, app.NewsApproveIn{Rev: in.Rev, Weight: in.Weight, PublishAt: in.PublishAt})
		case "return":
			err = s.App.ReturnNews(c, d, id, in.Note)
		case "unschedule":
			err = s.App.UnscheduleNews(c, d, id)
		case "remove":
			err = s.App.RemoveNews(c, d, id, in.Reason)
		}
		if err != nil {
			fail(c, err)
			return
		}
		out, err := s.App.NewsDeskArticleOf(c, d, id)
		reply(c, out, err)
	}
}

func (s *Server) copyNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	n, err := s.App.CopyNews(c, newsDesk(c), id)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) setNewsComments(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsCommentsIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetNewsComments(c, newsDesk(c), id, in))
}

func (s *Server) newsDeskComments(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	list, err := s.App.NewsDeskComments(c, newsDesk(c), id, c.Query("status"))
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) replyNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.ReplyNewsCommentIn
	if !ok || !bind(c, &in) {
		return
	}
	n, err := s.App.ReplyNews(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) pickNewsComment(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	cid, ok := idParam(c, "cid")
	if !ok {
		return
	}
	on, ok := onOff(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PickNewsComment(c, newsDesk(c), id, cid, on))
}

func (s *Server) newsCommentAction(what string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		cid, ok := idParam(c, "cid")
		if !ok {
			return
		}
		var err error
		if what == "approve" {
			err = s.App.ApproveNewsComment(c, newsDesk(c), id, cid)
		} else {
			err = s.App.HideNewsComment(c, newsDesk(c), id, cid)
		}
		reply(c, gin.H{"ok": true}, err)
	}
}

// newsSimilar marks, as the editor writes, the sentences too like what they pasted (§4.5).
func (s *Server) newsSimilar(c *gin.Context) {
	var in struct {
		Refs string          `json:"refs"`
		Body []app.NewsBlock `json:"body"`
	}
	if !bind(c, &in) {
		return
	}
	c.JSON(200, gin.H{"similar": app.NewsSimilarTo(in.Refs, in.Body)})
}

// newsActor is who puts the news's pictures: an administrator, or an editor.
func newsActor(c *gin.Context) app.UploadActor {
	if newsDesk(c).Admin {
		return uploadActor(c, "admin")
	}
	return uploadActor(c, "editor")
}

func (s *Server) newsBeginUpload(c *gin.Context) { s.ticket(c, newsActor(c)) }

// saveNewsImage keeps a picture the browser drew or shrank: the body, or
// the token of a direct upload in ?upload=, with its size in ?w=&h=.
func (s *Server) saveNewsImage(c *gin.Context) {
	up, ok := incoming(c, newsActor(c), app.ImageMaxBytes, "the picture is larger than 1 MB")
	if !ok {
		return
	}
	out, err := s.App.SaveNewsImage(c, newsDesk(c), up, int(queryInt(c, "w")), int(queryInt(c, "h")))
	reply(c, out, err)
}

func (s *Server) newsSources(c *gin.Context) {
	list, err := s.App.NewsSources(c, c.Query("q"))
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) saveNewsSource(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.NewsSourceRow
	if !bind(c, &in) {
		return
	}
	n, err := s.App.SaveNewsSource(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) newsSections(c *gin.Context) {
	list, err := s.App.NewsSections(c, true)
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) saveNewsSection(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.NewsSection
	if !bind(c, &in) {
		return
	}
	n, err := s.App.SaveNewsSection(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) newsEditors(c *gin.Context) {
	list, err := s.App.NewsEditors(c)
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) createNewsEditor(c *gin.Context) {
	var in app.NewsEditorIn
	if !bind(c, &in) {
		return
	}
	e, pw, err := s.App.CreateNewsEditor(c, adminActor(c), in)
	reply(c, gin.H{"editor": e, "password": pw}, err)
}

func (s *Server) saveNewsEditor(c *gin.Context) {
	uid, ok := idParam(c, "uid")
	var in app.NewsEditorIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveNewsEditor(c, adminActor(c), uid, in))
}

func (s *Server) resetNewsEditorPassword(c *gin.Context) {
	uid, ok := idParam(c, "uid")
	if !ok {
		return
	}
	pw, err := s.App.ResetNewsEditorPassword(c, adminActor(c), uid)
	reply(c, gin.H{"password": pw}, err)
}

// ---- the checks and the style rules (docs/NEWS_DESK_DESIGN.md §6) ----

func (s *Server) checkNews(c *gin.Context) {
	var in app.NewsIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.CheckNews(c, newsDesk(c), in)
	reply(c, out, err)
}

func (s *Server) newsStyle(c *gin.Context) {
	out, err := s.App.NewsStyle(c, newsDesk(c))
	reply(c, out, err)
}

func (s *Server) saveNewsStyleWord(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.NewsStyleWordIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.SaveNewsStyleWord(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) deleteNewsStyleWord(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteNewsStyleWord(c, newsDesk(c), id))
}

func (s *Server) setNewsStyleRule(c *gin.Context) {
	var in app.NewsStyleRuleIn
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetNewsStyleRule(c, newsDesk(c), c.Param("rule"), in))
}

func (s *Server) reportNewsStyle(c *gin.Context) {
	var in app.NewsStyleReportIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.ReportNewsStyle(c, newsDesk(c), in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) doneNewsStyleReport(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DoneNewsStyleReport(c, newsDesk(c), id))
}

// ---- one writer at a time, notes, 修改稿, versions, preview links ----

func (s *Server) lockNews(take bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		out, err := s.App.LockNews(c, newsDesk(c), id, take)
		reply(c, out, err)
	}
}

func (s *Server) unlockNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.UnlockNews(c, newsDesk(c), id))
}

func (s *Server) newsNotes(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.NewsNotes(c, newsDesk(c), id)
	reply(c, gin.H{"items": out}, err)
}

func (s *Server) addNewsNote(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsNoteIn
	if !ok || !bind(c, &in) {
		return
	}
	d := newsDesk(c)
	if _, err := s.App.AddNewsNote(c, d, id, in); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.NewsNotes(c, d, id)
	reply(c, gin.H{"items": out}, err)
}

// updateNews puts a published news's 修改稿 out, or sends it to a reviewer;
// the answer is the news as it is now.
func (s *Server) updateNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsUpdateIn
	if !ok || !bind(c, &in) {
		return
	}
	d := newsDesk(c)
	if _, err := s.App.UpdateNews(c, d, id, in); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.NewsDeskArticleOf(c, d, id)
	reply(c, out, err)
}

func (s *Server) discardNewsPending(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	d := newsDesk(c)
	if err := s.App.DiscardNewsPending(c, d, id); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.NewsDeskArticleOf(c, d, id)
	reply(c, out, err)
}

func (s *Server) restoreNewsVersion(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	vid, ok := idParam(c, "vid")
	if !ok {
		return
	}
	var in struct {
		Rev int `json:"rev"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	d := newsDesk(c)
	if err := s.App.RestoreNewsVersion(c, d, id, vid, in.Rev); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.NewsDeskArticleOf(c, d, id)
	reply(c, out, err)
}

func (s *Server) newsPreviewLink(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.NewsPreviewLink(c, newsDesk(c), id)
	reply(c, out, err)
}
