package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of posts, up to half an hour (docs/PLAZA_VIDEO_DESIGN.md §14.2):
// begun, sent a piece at a time straight to the object store, handed over,
// watched; and the platform's numbers of them.
func (s *Server) videoRoutes(api, auth, admin *gin.RouterGroup) {
	api.GET("/videos/:token", s.videoFile)
	api.GET("/videos/:token/poster", s.videoPoster)
	api.GET("/videos/:token/small", s.videoSmall)

	// a store's, and a customer's: the same way of a video, begun by its own rules
	auth.GET("/merchant/branches/:bid/videos", s.storeVideoRoom)
	auth.POST("/merchant/branches/:bid/videos", s.beginStoreVideo)
	auth.GET("/merchant/branches/:bid/videos/:id", s.videoOf(storeVideoActor))
	auth.DELETE("/merchant/branches/:bid/videos/:id", s.cancelVideo(storeVideoActor))
	auth.POST("/merchant/branches/:bid/videos/:id/parts", s.videoParts(storeVideoActor))
	auth.PUT("/merchant/branches/:bid/videos/:id/parts/:n", s.putVideoPart(storeVideoActor))
	auth.POST("/merchant/branches/:bid/videos/:id/parts/:n/done", s.videoPartDone(storeVideoActor))
	auth.POST("/merchant/branches/:bid/videos/:id/finish", s.finishVideo(storeVideoActor))
	auth.POST("/merchant/branches/:bid/videos/:id/raw", s.videoToRaw(storeVideoActor))

	// the pieces of half an hour are some eighty requests in a few minutes:
	// more than a customer's writes are held to
	w, pieces := s.limit(s.publicWrites), s.limit(s.mallLimit)
	api.GET("/customer/videos", s.customerVideoRoom)
	api.POST("/customer/videos", w, s.beginCustomerVideo)
	api.GET("/customer/videos/:id", s.videoOf(s.customerVideoActor))
	api.DELETE("/customer/videos/:id", w, s.cancelVideo(s.customerVideoActor))
	api.POST("/customer/videos/:id/parts", pieces, s.videoParts(s.customerVideoActor))
	api.PUT("/customer/videos/:id/parts/:n", pieces, s.putVideoPart(s.customerVideoActor))
	api.POST("/customer/videos/:id/parts/:n/done", pieces, s.videoPartDone(s.customerVideoActor))
	api.POST("/customer/videos/:id/finish", w, s.finishVideo(s.customerVideoActor))
	api.POST("/customer/videos/:id/raw", w, s.videoToRaw(s.customerVideoActor))

	admin.GET("/community/video-rules", s.videoRules)
	admin.PUT("/community/video-rules", s.saveVideoRules)
	admin.GET("/community/video-use", s.videoUse)
}

func (s *Server) videoAt(c *gin.Context, file string) {
	url, err := s.App.VideoLocation(c, c.Param("token"), file, app.FileViewer{})
	if err != nil {
		// not out in a post: whose it is, or the platform, is asked for only now
		if who := s.fileViewer(c); who.CustomerID != 0 || who.Staff != nil || who.Platform {
			url, err = s.App.VideoLocation(c, c.Param("token"), file, who)
		}
	}
	if err != nil {
		fail(c, err)
		return
	}
	// the file never changes under its address, and the CDN answers the pieces
	// a player asks for; but one taken down is soon given out no more
	c.Header("Cache-Control", "private, max-age=300")
	c.Redirect(http.StatusFound, url)
}

func (s *Server) videoFile(c *gin.Context)   { s.videoAt(c, "") }
func (s *Server) videoPoster(c *gin.Context) { s.videoAt(c, "poster") }
func (s *Server) videoSmall(c *gin.Context)  { s.videoAt(c, "small") }

// videoActor answers who sends the video of a request, having refused it otherwise.
type videoActor func(c *gin.Context) (app.UploadActor, bool)

// storeVideoActor: the person signed in, for this store.
func storeVideoActor(c *gin.Context) (app.UploadActor, bool) {
	bid, ok := branchScope(c, pPost)
	by := uploadActor(c, "staff")
	by.Branch = bid
	return by, ok
}

func (s *Server) customerVideoActor(c *gin.Context) (app.UploadActor, bool) {
	cu, ok := s.me(c)
	if !ok {
		return app.UploadActor{}, false
	}
	return app.UploadActor{Type: "customer", ID: cu.ID}, true
}

// scope is who sends the video, and which.
func (who videoActor) scope(c *gin.Context) (app.UploadActor, int64, bool) {
	by, ok := who(c)
	if !ok {
		return by, 0, false
	}
	// a conversation of two people names itself :id: its video is :video
	p := "id"
	if c.Param("video") != "" {
		p = "video"
	}
	id, ok := idParam(c, p)
	return by, id, ok
}

func (s *Server) storeVideoRoom(c *gin.Context) {
	by, ok := storeVideoActor(c)
	if !ok {
		return
	}
	out, err := s.App.StoreVideoRoom(c, by)
	reply(c, out, err)
}

func (s *Server) beginStoreVideo(c *gin.Context) {
	by, ok := storeVideoActor(c)
	var in app.VideoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.BeginStoreVideo(c, by, in)
	reply(c, out, err)
}

// customerVideoRoom: ?plaza_id= is the city their page shows.
func (s *Server) customerVideoRoom(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	plazaID, _ := strconv.ParseInt(c.Query("plaza_id"), 10, 64)
	out, err := s.App.CustomerVideoRoom(c, cu.ID, max(plazaID, 0))
	reply(c, out, err)
}

func (s *Server) beginCustomerVideo(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.VideoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.BeginCustomerVideo(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) videoOf(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		if !ok {
			return
		}
		out, err := s.App.Video(c, by, id)
		reply(c, out, err)
	}
}

func (s *Server) cancelVideo(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		if !ok {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.CancelVideo(c, by, id))
	}
}

func (s *Server) videoParts(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		var in struct {
			Parts []app.VideoPart `json:"parts"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.VideoParts(c, by, id, in.Parts)
		reply(c, gin.H{"parts": out}, err)
	}
}

// putVideoPart takes a piece as the request's body, for a phone that cannot
// reach the object store. It goes on to the store as it comes.
func (s *Server) putVideoPart(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		if !ok {
			return
		}
		n, ok := idParam(c, "n")
		if !ok {
			return
		}
		size := c.Request.ContentLength
		if size <= 0 || size > app.VideoPartMax || n > 1000 {
			fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "a piece of the video is 40 MB at most, and says how large it is"))
			return
		}
		err := s.App.PutVideoPart(c, by, id, app.VideoPart{N: int(n), Size: size}, http.MaxBytesReader(c.Writer, c.Request.Body, app.VideoPartMax))
		reply(c, gin.H{"ok": true}, err)
	}
}

func (s *Server) videoPartDone(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		if !ok {
			return
		}
		n, ok := idParam(c, "n")
		if !ok {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.VideoPartDone(c, by, id, int(min(n, 1000))))
	}
}

func (s *Server) finishVideo(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		var in app.VideoSent
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.FinishVideo(c, by, id, in)
		reply(c, out, err)
	}
}

func (s *Server) videoToRaw(who videoActor) gin.HandlerFunc {
	return func(c *gin.Context) {
		by, id, ok := who.scope(c)
		if !ok {
			return
		}
		out, err := s.App.VideoToRaw(c, by, id)
		reply(c, out, err)
	}
}

func (s *Server) videoRules(c *gin.Context) {
	out, err := s.App.VideoRulesOf(c)
	reply(c, out, err)
}

func (s *Server) saveVideoRules(c *gin.Context) {
	var in app.VideoRules
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveVideoRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) videoUse(c *gin.Context) {
	if c.Query("use") == "chat" {
		// the chats' last 24 hours, numbers only (docs/CHAT_VIDEO_DESIGN.md §13)
		u, err := s.App.ChatVideoUseOf(c)
		reply(c, u, err)
		return
	}
	days, err := strconv.Atoi(c.DefaultQuery("days", "30"))
	if err != nil {
		fail(c, app.ErrValidation("1 to 366 days"))
		return
	}
	u, err := s.App.VideoUseOf(c, days, c.Query("tz"))
	reply(c, u, err)
}
