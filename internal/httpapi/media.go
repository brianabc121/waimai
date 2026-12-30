package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// Promotional media of the store page. The files are public and never change
// under the same address, so browsers and proxies may keep them.

func (s *Server) mediaFile(c *gin.Context) {
	f, err := s.App.OpenMedia(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	if f.URL != "" {
		// in the object store: the CDN answers range requests itself
		c.Header("Cache-Control", "public, max-age=86400")
		c.Redirect(http.StatusFound, f.URL)
		return
	}
	h := c.Writer.Header()
	h.Set("Content-Type", f.Mime)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	keepADay(c, "public, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	// ServeContent answers range requests, which video players need.
	http.ServeContent(c.Writer, c.Request, "", f.Created, f)
}

func (s *Server) mediaPoster(c *gin.Context) {
	image, err := s.App.MediaPoster(c, c.Param("token"))
	// The cover is replaced when the merchant crops again.
	sendFile(c, image, err, "public, max-age=300", "public, max-age=300")
}

func (s *Server) listMedia(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	list, err := s.App.ListMedia(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"media": list, "max": app.MediaMaxPerStore})
}

// uploadMedia takes the file as the request body and its title, crop and
// trim as JSON in the "meta" query parameter.
func (s *Server) uploadMedia(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	var in app.MediaInput
	if meta := c.Query("meta"); meta != "" {
		if err := json.Unmarshal([]byte(meta), &in); err != nil {
			fail(c, app.ErrValidation("invalid meta"))
			return
		}
	}
	up, ok := incoming(c, uploadActor(c, "staff"), app.MediaVideoMax, "the file is too large")
	if !ok {
		return
	}
	m, err := s.App.AddMedia(c, bid, up, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) mediaScope(c *gin.Context) (bid, id int64, ok bool) {
	if bid, ok = branchScope(c, pDesign); !ok {
		return
	}
	id, ok = idParam(c, "id")
	return
}

func (s *Server) updateMedia(c *gin.Context) {
	bid, id, ok := s.mediaScope(c)
	if !ok {
		return
	}
	var in app.MediaInput
	if !bind(c, &in) {
		return
	}
	m, err := s.App.UpdateMedia(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) uploadMediaPoster(c *gin.Context) {
	bid, id, ok := s.mediaScope(c)
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the cover is larger than 600 KB")
	if !ok {
		return
	}
	m, err := s.App.SetMediaPoster(c, bid, id, up)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) deleteMedia(c *gin.Context) {
	bid, id, ok := s.mediaScope(c)
	if !ok {
		return
	}
	if err := s.App.DeleteMedia(c, bid, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) reorderMedia(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	list, err := s.App.ReorderMedia(c, bid, in.IDs)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"media": list})
}

// ---- pictures of dishes, the logo and the cover ----

func (s *Server) image(c *gin.Context) {
	// A picture kept in the object store has a longer token; its address
	// here leads to the CDN. A day, not for ever: the CDN's domain can change.
	if token := c.Param("token"); len(token) == 32 {
		to, err := s.App.ImageLocation(c, token)
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.Redirect(http.StatusFound, to)
		return
	}
	image, err := s.App.Image(c, c.Param("token"))
	sendFile(c, image, err, "public, max-age=31536000, immutable", "public, max-age=86400")
}

// smallImage answers the small copy of a picture, for lists
// (docs/PERFORMANCE_DESIGN.md P11), or the middle one, for cards
// (docs/PLAZA_PERF_DESIGN.md PF8). While there is none it is the picture
// itself, asked for again before long.
func (s *Server) smallImage(mid bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		f, standIn, err := s.App.SmallImage(c, c.Param("token"), mid)
		if standIn {
			sendFile(c, f, err, "public, max-age=600", "public, max-age=600")
			return
		}
		sendFile(c, f, err, "public, max-age=31536000, immutable", "public, max-age=86400")
	}
}

func uploadActor(c *gin.Context, kind string) app.UploadActor {
	return app.UploadActor{Type: kind, ID: currentUser(c).ID}
}

// incoming reads the file of an upload: the token in ?upload= when the
// browser has sent the file to the object store with a ticket, the request
// body otherwise, capped before it is read.
func incoming(c *gin.Context, by app.UploadActor, max int, tooLarge string) (app.Upload, bool) {
	if token := c.Query("upload"); token != "" {
		return app.Upload{Token: token, By: by}, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, int64(max)+1))
	if err != nil || len(body) > max {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", tooLarge))
		return app.Upload{}, false
	}
	return app.Upload{Data: body, By: by}, true
}

// sendFile answers a stored file: its bytes, or the way to where it is. The
// address of a private file is good for a few minutes, so nothing may keep
// the redirect for longer.
func sendFile(c *gin.Context, f app.File, err error, cache, cacheRedirect string) {
	if err != nil {
		fail(c, err)
		return
	}
	if f.URL != "" {
		c.Header("Cache-Control", cacheRedirect)
		c.Redirect(http.StatusFound, f.URL)
		return
	}
	c.Header("Cache-Control", cache)
	keepADay(c, cache)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "image/jpeg", f.Data)
}

// keepADay tells Nginx in front, which keeps public pictures (deploy/nginx.conf,
// docs/PERFORMANCE_DESIGN.md P12), to ask for one a browser may keep for ever
// again after a day: one that was taken away is gone from there by then.
func keepADay(c *gin.Context, cache string) {
	if strings.HasPrefix(cache, "public") && strings.HasSuffix(cache, "immutable") {
		c.Header("X-Accel-Expires", "86400")
	}
}

// ticket gives out a ticket for a file that belongs to no store.
func (s *Server) ticket(c *gin.Context, by app.UploadActor) { s.beginUpload(c, 0, by) }

func (s *Server) customerBeginUpload(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.ticket(c, app.UploadActor{Type: "customer", ID: cu.ID})
	}
}

func (s *Server) riderBeginUpload(c *gin.Context) { s.ticket(c, uploadActor(c, "rider")) }

func (s *Server) adminBeginPlatformUpload(c *gin.Context) { s.ticket(c, uploadActor(c, "admin")) }

func (s *Server) saveImage(c *gin.Context, bid int64, actor app.UploadActor) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, app.ImageMaxBytes+1))
	if err != nil || len(body) > app.ImageMaxBytes {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the picture is larger than 1 MB"))
		return
	}
	url, err := s.App.AddImage(c, actor, bid, body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"url": url})
}

func (s *Server) uploadImage(c *gin.Context) {
	if bid, ok := branchScope(c, pImage); ok {
		s.saveImage(c, bid, uploadActor(c, "staff"))
	}
}

// adminUploadImage lets the platform back office add a picture to a dish of any store.
func (s *Server) adminUploadImage(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		s.saveImage(c, bid, uploadActor(c, "admin"))
	}
}

// ---- uploads straight to the object store (docs/OBJECT_STORAGE_DESIGN.md) ----

// beginUpload answers a ticket: an address the browser PUTs the file to, or
// "proxy" when files go through this server.
func (s *Server) beginUpload(c *gin.Context, bid int64, actor app.UploadActor) {
	var in struct {
		Kind string `json:"kind"`
		Mime string `json:"mime"`
		Size int64  `json:"size"`
	}
	if !bind(c, &in) {
		return
	}
	t, err := s.App.BeginUpload(c, actor, bid, in.Kind, in.Mime, in.Size)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, t)
}

func (s *Server) completeUpload(c *gin.Context, actor app.UploadActor) {
	url, err := s.App.CompleteUpload(c, actor, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"url": url})
}

func (s *Server) merchantBeginUpload(c *gin.Context) {
	if bid, ok := branchScope(c, pUpload); ok {
		s.beginUpload(c, bid, uploadActor(c, "staff"))
	}
}

func (s *Server) merchantCompleteUpload(c *gin.Context) {
	if bid, ok := branchScope(c, pImage); ok {
		actor := uploadActor(c, "staff")
		actor.Branch = bid // only an upload started for this store (L2)
		s.completeUpload(c, actor)
	}
}

func (s *Server) adminBeginUpload(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		s.beginUpload(c, bid, uploadActor(c, "admin"))
	}
}

func (s *Server) adminCompleteUpload(c *gin.Context) { s.completeUpload(c, uploadActor(c, "admin")) }

// ---- the back office page "object storage and CDN" ----

// pageOrigin is the site the back office page is open on. For signed-in
// pages of the back office only: what anyone may read is built from
// requestOrigin.
func pageOrigin(c *gin.Context) string {
	if o := c.GetHeader("Origin"); o != "" {
		return o
	}
	return requestOrigin(c)
}

// requestOrigin is the address the request came to: its scheme and Host.
// What anyone may read (a link's preview, the pages search engines read,
// robots.txt, the sitemaps, a store's canonical address) is built from it
// and never from the Origin header, which is the caller's to write: a page
// built from it and kept by a shared cache sent every later reader to the
// caller's site (review 5b80f72 B31-5).
func requestOrigin(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func (s *Server) adminStorage(c *gin.Context) {
	v, err := s.App.AdminStorage(c, pageOrigin(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminSaveStorage(c *gin.Context) {
	var in app.StorageInput
	if !bind(c, &in) {
		return
	}
	v, checks, err := s.App.AdminSaveStorage(c, adminActor(c), in, pageOrigin(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"storage": v, "checks": checks})
}

// adminTestStorage tries the store with the form's values when a body is
// sent, with the saved ones otherwise.
func (s *Server) adminTestStorage(c *gin.Context) {
	var in *app.StorageInput
	if c.Request.ContentLength != 0 {
		in = &app.StorageInput{}
		if !bind(c, in) {
			return
		}
	}
	checks, err := s.App.AdminTestStorage(c, in, pageOrigin(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"checks": checks})
}

func (s *Server) adminSetupStorage(c *gin.Context) {
	checks, err := s.App.AdminSetupStorage(c, adminActor(c), pageOrigin(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"checks": checks})
}

// ---- the "files and clean-up" tab ----

func (s *Server) adminStorageFiles(c *gin.Context) {
	v, err := s.App.AdminStorageFiles(c)
	reply(c, v, err)
}

func (s *Server) adminStorageTrash(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	list, total, err := s.App.AdminStorageTrash(c, c.Query("q"), page)
	reply(c, gin.H{"files": list, "total": total}, err)
}

func (s *Server) adminRestoreUpload(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		url, err := s.App.AdminRestoreUpload(c, adminActor(c), id)
		reply(c, gin.H{"url": url}, err)
	}
}

func (s *Server) adminReconcileStorage(c *gin.Context) {
	res, err := s.App.AdminReconcileStorage(c, adminActor(c))
	reply(c, res, err)
}

func (s *Server) adminResolveStray(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminResolveStray(c, adminActor(c), id))
	}
}

// ---- the "move the old files" tab ----

func (s *Server) adminStorageMove(c *gin.Context) {
	v, err := s.App.AdminStorageMove(c)
	reply(c, v, err)
}

func (s *Server) adminMoveFiles(c *gin.Context) {
	if c.Param("action") == "clear" {
		var in struct {
			Confirm string `json:"confirm"`
		}
		if !bind(c, &in) {
			return
		}
		v, err := s.App.AdminClearMoved(c, adminActor(c), in.Confirm)
		reply(c, v, err)
		return
	}
	v, err := s.App.AdminMoveFiles(c, adminActor(c), c.Param("action"))
	reply(c, v, err)
}
