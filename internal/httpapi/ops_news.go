package httpapi

// 平台运营接口第四批上② (docs/OPS_API_DESIGN.md §11): the leads a key
// pushes into 新闻 › 采集箱, the drafts it writes for an editor and the
// 修改稿 of the news it wrote. The key never publishes (Q12).

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

func (s *Server) opsNewsRoutes(g *gin.RouterGroup) {
	s.opsHandle(g, "GET", "/news/sources", classRead, "news", "The news's sources a lead or a draft names, with their licences in force", s.opsNewsSources)
	s.opsHandle(g, "GET", "/news/sections", classRead, "news", "The sections a draft goes in, by their code", s.opsNewsSections)
	s.opsHandle(g, "GET", "/news/editors", classRead, "news", "The editors a draft is written for: they sign it and put it out", s.opsNewsEditors)
	s.opsHandle(g, "POST", "/news/leads", classWrite, "news",
		"Push up to 100 leads into the editors' inbox; each answers new, joined (an event it had), duplicate (its address was there) or refused", s.opsNewsLeads)
	s.opsHandle(g, "POST", "/news/images", classWrite, "news", "Send a picture for a draft: a cover or one of the text (the body: a picture, 10 MB at most)", s.opsNewsImage)
	s.opsHandle(g, "POST", "/news/articles", classWrite, "news",
		"Write a draft for an editor: it waits in their 待我复核 · 来自接口 and goes out only when they put it out", s.opsCreateNews)
	s.opsHandle(g, "GET", "/news/articles", classRead, "news", "The news this key wrote, newest first; status= one state; before= the last one read", s.opsNewsList)
	s.opsHandle(g, "GET", "/news/articles/:id", classRead, "news", "One news this key wrote, and what it lacks to go out", s.opsNews)
	s.opsHandle(g, "PUT", "/news/articles/:id", classWrite, "news", "Change a draft of this key, while no editor saved it since (NEWS_TAKEN)", s.opsSaveNews)
	s.opsHandle(g, "POST", "/news/articles/:id/update", classWrite, "news",
		"Send a 修改稿 of a news of this key that is out: what is out stays until its editor puts the change out", s.opsUpdateNews)
	// the accounts' comments under the news (YY27–YY33)
	s.opsHandle(g, "GET", "/news/comments", classRead, "feed", "A news's comments as a customer signed in reads them (news_id=, as= an account)", s.opsNewsComments)
	s.opsHandle(g, "POST", "/news/comments", classWrite, "comment", "Write a comment under a news as an account", s.opsNewsComment)
	s.opsHandle(g, "DELETE", "/news/comments/:id", classWrite, "comment", "Take down a comment of an account under a news", s.opsDeleteNewsComment)
}

func (s *Server) opsNewsComments(c *gin.Context) {
	p, err := s.App.OpsNewsComments(c, opsKeyOf(c), queryInt(c, "news_id"), queryInt(c, "as"), int(queryInt(c, "offset")), c.Query("lang"))
	reply(c, p, err)
}

func (s *Server) opsNewsComment(c *gin.Context) {
	var in app.OpsNewsCommentIn
	if !bind(c, &in) {
		return
	}
	saved, err := s.App.OpsNewsComment(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"comment": saved})
}

func (s *Server) opsDeleteNewsComment(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	ok(c, s.App.OpsDeleteNewsComment(c, opsKeyOf(c), id))
}

func (s *Server) opsNewsSources(c *gin.Context) {
	l, err := s.App.OpsNewsSources(c)
	reply(c, gin.H{"sources": l}, err)
}

func (s *Server) opsNewsSections(c *gin.Context) {
	l, err := s.App.OpsNewsSections(c)
	reply(c, gin.H{"sections": l}, err)
}

func (s *Server) opsNewsEditors(c *gin.Context) {
	l, err := s.App.OpsNewsEditors(c)
	reply(c, gin.H{"editors": l}, err)
}

func (s *Server) opsNewsLeads(c *gin.Context) {
	var in struct {
		Leads []app.OpsNewsLeadIn `json:"leads"`
	}
	if !bind(c, &in) {
		return
	}
	l, err := s.App.OpsPushNewsLeads(c, opsKeyOf(c), in.Leads)
	reply(c, gin.H{"leads": l}, err)
}

func (s *Server) opsNewsImage(c *gin.Context) {
	body, ok := opsBody(c)
	if !ok {
		return
	}
	img, err := s.App.OpsSaveNewsImage(c, opsKeyOf(c), body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"image": img})
}

func (s *Server) opsCreateNews(c *gin.Context) {
	var in app.OpsNewsIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.OpsCreateNews(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	status := http.StatusCreated
	if n.Existing {
		status = http.StatusOK
	}
	c.JSON(status, gin.H{"article": n})
}

func (s *Server) opsNewsList(c *gin.Context) {
	l, more, err := s.App.OpsNewsList(c, opsKeyOf(c), c.Query("status"), queryInt(c, "before"), int(queryInt(c, "offset")))
	reply(c, gin.H{"articles": l, "more": more}, err)
}

func (s *Server) opsNews(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	n, err := s.App.OpsNewsOf(c, opsKeyOf(c), id)
	reply(c, gin.H{"article": n}, err)
}

func (s *Server) opsSaveNews(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	var in app.OpsNewsIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.OpsSaveNews(c, opsKeyOf(c), id, in)
	reply(c, gin.H{"article": n}, err)
}

func (s *Server) opsUpdateNews(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	var in app.OpsNewsUpdateIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.OpsUpdateNews(c, opsKeyOf(c), id, in)
	reply(c, gin.H{"article": n}, err)
}

// adminOpsNews is 冷启动's list of the news the keys wrote.
func (s *Server) adminOpsNews(c *gin.Context) {
	l, more, err := s.App.AdminOpsNews(c, queryInt(c, "key_id"), c.Query("status"), queryInt(c, "before"))
	reply(c, gin.H{"articles": l, "more": more}, err)
}
