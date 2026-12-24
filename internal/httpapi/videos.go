package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of posts, up to half an hour (docs/PLAZA_VIDEO_DESIGN.md §14.2):
// begun, sent a piece at a time straight to the object store, handed over,
// watched; and the platform's numbers of them.
func (s *Server) videoRoutes(api, auth, admin *gin.RouterGroup) {
	api.GET("/videos/:token", s.videoFile)
	api.GET("/videos/:token/poster", s.videoPoster)

	auth.GET("/merchant/branches/:bid/videos", s.storeVideoRoom)
	auth.POST("/merchant/branches/:bid/videos", s.beginStoreVideo)
	auth.GET("/merchant/branches/:bid/videos/:id", s.storeVideo)
	auth.DELETE("/merchant/branches/:bid/videos/:id", s.cancelStoreVideo)
	auth.POST("/merchant/branches/:bid/videos/:id/parts", s.storeVideoParts)
	auth.PUT("/merchant/branches/:bid/videos/:id/parts/:n", s.putStoreVideoPart)
	auth.POST("/merchant/branches/:bid/videos/:id/parts/:n/done", s.storeVideoPartDone)
	auth.POST("/merchant/branches/:bid/videos/:id/finish", s.finishStoreVideo)
	auth.POST("/merchant/branches/:bid/videos/:id/raw", s.storeVideoToRaw)

	admin.GET("/community/video-rules", s.videoRules)
	admin.PUT("/community/video-rules", s.saveVideoRules)
}

func (s *Server) videoAt(c *gin.Context, poster bool) {
	url, err := s.App.VideoLocation(c, c.Param("token"), poster)
	if err != nil {
		fail(c, err)
		return
	}
	// the file never changes under its address; the CDN answers the pieces
	// a player asks for
	c.Header("Cache-Control", "public, max-age=86400")
	c.Redirect(http.StatusFound, url)
}

func (s *Server) videoFile(c *gin.Context)   { s.videoAt(c, false) }
func (s *Server) videoPoster(c *gin.Context) { s.videoAt(c, true) }

// videoActor is who sends a store's video: the person signed in, for this store.
func videoActor(c *gin.Context) (app.UploadActor, bool) {
	bid, ok := branchScope(c, pPost)
	by := uploadActor(c, "staff")
	by.Branch = bid
	return by, ok
}

func videoScope(c *gin.Context) (app.UploadActor, int64, bool) {
	by, ok := videoActor(c)
	if !ok {
		return by, 0, false
	}
	id, ok := idParam(c, "id")
	return by, id, ok
}

func (s *Server) storeVideoRoom(c *gin.Context) {
	by, ok := videoActor(c)
	if !ok {
		return
	}
	out, err := s.App.StoreVideoRoom(c, by.Branch, by)
	reply(c, out, err)
}

func (s *Server) beginStoreVideo(c *gin.Context) {
	by, ok := videoActor(c)
	var in app.VideoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.BeginStoreVideo(c, by.Branch, by, in)
	reply(c, out, err)
}

func (s *Server) storeVideo(c *gin.Context) {
	by, id, ok := videoScope(c)
	if !ok {
		return
	}
	out, err := s.App.Video(c, by, id)
	reply(c, out, err)
}

func (s *Server) cancelStoreVideo(c *gin.Context) {
	by, id, ok := videoScope(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CancelVideo(c, by, id))
}

func (s *Server) storeVideoParts(c *gin.Context) {
	by, id, ok := videoScope(c)
	var in struct {
		Parts []app.VideoPart `json:"parts"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.VideoParts(c, by, id, in.Parts)
	reply(c, gin.H{"parts": out}, err)
}

// putStoreVideoPart takes a piece as the request's body, for a phone that
// cannot reach the object store. It goes on to the store as it comes.
func (s *Server) putStoreVideoPart(c *gin.Context) {
	by, id, ok := videoScope(c)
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

func (s *Server) storeVideoPartDone(c *gin.Context) {
	by, id, ok := videoScope(c)
	if !ok {
		return
	}
	n, ok := idParam(c, "n")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.VideoPartDone(c, by, id, int(min(n, 1000))))
}

func (s *Server) finishStoreVideo(c *gin.Context) {
	by, id, ok := videoScope(c)
	var in app.VideoSent
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.FinishVideo(c, by, id, in)
	reply(c, out, err)
}

func (s *Server) storeVideoToRaw(c *gin.Context) {
	by, id, ok := videoScope(c)
	if !ok {
		return
	}
	out, err := s.App.VideoToRaw(c, by, id)
	reply(c, out, err)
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
