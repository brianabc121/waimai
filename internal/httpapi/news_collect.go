package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 河马新闻, the second batch (docs/NEWS_DESIGN.md §13): the lists of a
// country, a section, a city and a topic; "查看翻译"; complaints; and on the
// desk the inbox, the licences, the topics, the complaints and the AI's
// first draft.

// ---- readers ----

func (s *Server) newsList(c *gin.Context) {
	out, err := s.App.NewsList(c, reqLang(c), app.NewsListQuery{Place: c.Query("place"), Sub: c.Query("sub"), Topic: c.Query("topic"),
		Offset: offsetOf(c)})
	reply(c, out, err)
}

func (s *Server) translateNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Lang string `json:"lang"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.TranslateNews(c, id, in.Lang)
	reply(c, out, err)
}

// complainNews takes a complaint from anyone, signed in or not (§4.6).
func (s *Server) complainNews(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsComplaintIn
	if !ok || !bind(c, &in) {
		return
	}
	var customerID int64
	if cu, err := s.customer(c); err == nil {
		customerID = cu.ID
	}
	_, err := s.App.AddNewsComplaint(c, id, customerID, c.ClientIP(), in)
	reply(c, gin.H{"ok": true}, err)
}

// ---- the desk ----

func (s *Server) fetchNewsSource(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	n, msg, err := s.App.FetchNewsSourceNow(c, newsDesk(c), id)
	reply(c, gin.H{"new": n, "error": msg}, err)
}

func (s *Server) newsInbox(c *gin.Context) {
	out, err := s.App.NewsInbox(c, app.NewsInboxFilter{Status: c.Query("status"), SectionID: queryInt(c, "section"), Country: c.Query("country"),
		Weight: c.Query("weight"), Q: c.Query("q"), Page: int(queryInt(c, "page"))})
	reply(c, out, err)
}

func (s *Server) writeNewsLead(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	n, err := s.App.WriteNewsLead(c, newsDesk(c), id)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) linkNewsLead(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsLinkIn
	if !ok || !bind(c, &in) {
		return
	}
	n, status, err := s.App.LinkNewsLead(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n, "status": status}, err)
}

func (s *Server) setNewsLead(what string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		var in struct {
			Into int64 `json:"into"`
		}
		if c.Request.ContentLength != 0 && !bind(c, &in) { // -1: sent in chunks (B31-9)
			return
		}
		reply(c, gin.H{"ok": true}, s.App.SetNewsLead(c, newsDesk(c), id, what, in.Into))
	}
}

func (s *Server) newsLicenses(c *gin.Context) {
	list, err := s.App.NewsLicenses(c, newsDesk(c), queryInt(c, "source"))
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) saveNewsLicense(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.NewsLicenseIn
	if !bind(c, &in) {
		return
	}
	n, err := s.App.SaveNewsLicense(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) saveNewsLicenseFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	up, ok := incoming(c, newsActor(c), app.ProofMaxBytes, "the picture is too large")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveNewsLicenseFile(c, newsDesk(c), id, up))
}

func (s *Server) newsLicenseFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.NewsLicenseFile(c, newsDesk(c), id)
	sendFile(c, f, err, "private, no-store", "private, no-store")
}

func (s *Server) newsTopics(c *gin.Context) {
	list, err := s.App.NewsTopics(c, true)
	reply(c, gin.H{"items": list}, err)
}

func (s *Server) saveNewsTopic(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.NewsTopic
	if !bind(c, &in) {
		return
	}
	n, err := s.App.SaveNewsTopic(c, newsDesk(c), id, in)
	reply(c, gin.H{"id": n}, err)
}

func (s *Server) newsComplaints(c *gin.Context) {
	list, total, err := s.App.NewsComplaints(c, newsDesk(c), c.Query("status"), int(queryInt(c, "page")))
	reply(c, gin.H{"items": list, "total": total}, err)
}

func (s *Server) handleNewsComplaint(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.NewsComplaintAction
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HandleNewsComplaint(c, newsDesk(c), id, in))
}

func (s *Server) draftNews(c *gin.Context) {
	var in app.NewsDraftIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.DraftNews(c, newsDesk(c), in)
	reply(c, out, err)
}
