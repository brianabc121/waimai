package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform opening conversations it is not part of says why, and it is
// noted (docs/SECURITY_DESIGN.md SEC-8). The store's own staff reading their
// store's conversations are at work and pass without a word.

func (s *Server) viewLogRoutes(admin *gin.RouterGroup) {
	admin.GET("/view-logs", s.viewLogs)
}

// looks goes before a route that shows a conversation's messages: the
// platform's own pages (/admin/...) and its read-only view of a store.
func (s *Server) looks(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		if u == nil || !u.PlatformView() {
			c.Next()
			return
		}
		ref := app.ViewRef{Kind: kind}
		if bid, err := strconv.ParseInt(c.Param("bid"), 10, 64); err == nil {
			if u.RoleIn(bid) != "" {
				c.Next() // the administrator works in this store too
				return
			}
			ref.BranchID = bid
		}
		switch {
		case c.Param("cid") != "":
			ref.CustomerID, _ = strconv.ParseInt(c.Param("cid"), 10, 64)
		case strings.HasPrefix(c.Param("peer"), "c_"):
			ref.CustomerID, _ = strconv.ParseInt(c.Param("peer")[2:], 10, 64)
		case c.Param("order") != "":
			ref.TargetID, _ = strconv.ParseInt(c.Param("order"), 10, 64)
		default:
			ref.TargetID, _ = strconv.ParseInt(c.Param("id"), 10, 64)
		}
		if ref.Kind == app.ViewStoreChat && ref.TargetID == 0 && ref.CustomerID == 0 {
			c.Next() // not a conversation with a customer
			return
		}
		why := app.ViewReason{Reason: c.Query("reason"), Note: c.Query("note")}
		if err := s.App.LogView(c, adminActor(c), ref, why); err != nil {
			fail(c, err)
			return
		}
		c.Next()
	}
}

// supportLook notes the platform opening its own support conversations; it
// is the platform's work, so it says nothing (reason "support").
func (s *Server) supportLook(c *gin.Context) {
	if err := s.App.LogView(c, adminActor(c), app.ViewRef{Kind: app.ViewSupport, Party: c.Param("party")},
		app.ViewReason{Reason: "support"}); err != nil {
		fail(c, err)
		return
	}
	c.Next()
}

func (s *Server) viewLogs(c *gin.Context) {
	v, err := s.App.ViewLogs(c, app.ViewLogFilter{UserID: queryInt(c, "user_id"), Kind: c.Query("kind"),
		TargetID: queryInt(c, "target_id"), Page: int(queryInt(c, "page"))})
	reply(c, v, err)
}

// fileViewer is everyone the browser is signed in as, for the files of
// conversations (docs/SECURITY_DESIGN.md SEC-7): pictures and recordings are
// loaded by the page itself and carry every cookie it has.
func (s *Server) fileViewer(c *gin.Context) app.FileViewer {
	var v app.FileViewer
	if cu, err := s.customer(c); err == nil {
		v.CustomerID = cu.ID
	}
	if token := sessionToken(c); token != "" {
		if u, err := s.App.UserToRead(c, token); err == nil && u.Entry != app.EntryAdmin {
			v.Staff = u
		}
	}
	if token, _ := readCookie(c, adminCookie); token != "" {
		if u, err := s.App.UserToRead(c, token); err == nil && u.Entry == app.EntryAdmin && u.IsPlatformAdmin {
			v.Platform = true
		}
	}
	return v
}

// How long the browser that showed a file of a conversation keeps it
// (docs/IM_PERF_DESIGN.md LT12, Q1): a small picture (the still of a video
// too) and a voice message a day, a picture opened large for a few minutes, a
// video not at all. The platform's people look at other people's
// conversations: nothing of them stays on their computers (SEC-8).
const (
	chatSmallCache = "private, max-age=86400"
	chatWholeCache = "private, max-age=300"
	chatNoCache    = "private, no-store"
)

func chatFileCache(v app.FileViewer, keep string) string {
	if v.Platform {
		return chatNoCache
	}
	return keep
}

// sendChatPicture answers a picture of a conversation, or with ?small=1 its
// small copy.
func (s *Server) sendChatPicture(c *gin.Context, open func(ctx context.Context, token string, v app.FileViewer, small bool) (app.File, error)) {
	v, small, keep := s.fileViewer(c), c.Query("small") == "1", chatWholeCache
	if small {
		keep = chatSmallCache
	}
	f, err := open(c, c.Param("token"), v, small)
	keep = chatFileCache(v, keep)
	sendFile(c, f, err, keep, chatNoCache)
}

// sendChatFile answers a voice message, a video or a picture of a
// conversation, sealed where it is kept: opened here, a piece at a time
// (file_seal.go).
func (s *Server) sendChatFile(c *gin.Context, open func(ctx context.Context, token string, v app.FileViewer) (*app.MediaFile, error)) {
	v := s.fileViewer(c)
	f, err := open(c, c.Param("token"), v)
	if err != nil {
		fail(c, err)
		return
	}
	keep := chatNoCache
	switch kind, _, _ := strings.Cut(f.Mime, "/"); kind {
	case "audio":
		keep = chatSmallCache
	case "image":
		keep = chatWholeCache
	}
	h := c.Writer.Header()
	h.Set("Content-Type", f.Mime)
	h.Set("Cache-Control", chatFileCache(v, keep))
	h.Set("X-Content-Type-Options", "nosniff")
	saveAs(c, f)
	// ServeContent answers range requests, which audio and video players need
	http.ServeContent(c.Writer, c.Request, "", f.Created, f)
}
