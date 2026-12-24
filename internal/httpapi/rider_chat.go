package httpapi

import (
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Customer and rider write to each other about an order
// (docs/RIDER_CHAT_DESIGN.md). Both sides use the same handlers: riderChatAs
// says who is asking and which order they mean.

func (s *Server) riderChatRoutes(api, auth *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	// the customer names the order by the token of its page
	api.GET("/customer/events", s.customerLive)
	api.GET("/customer/rider-chats", s.riderChats)
	api.GET("/customer/rider-chat/:order", s.riderChat)
	api.POST("/customer/rider-chat/:order/messages", w, s.riderChatSend)
	api.POST("/customer/rider-chat/:order/messages/:mid/recall", w, s.riderChatRecall)
	api.PUT("/customer/rider-chat/:order/messages/:mid/reaction", w, s.riderChatReact)
	api.POST("/customer/rider-chat/:order/messages/:mid/translate", w, s.riderChatTranslate)
	api.POST("/customer/rider-chat/:order/read", w, s.riderChatRead)
	api.GET("/customer/rider-chat/:order/messages/:mid/receipt", s.riderChatReceipt)
	api.POST("/customer/rider-chat/:order/messages/:mid/heard", w, s.riderChatHeard)
	api.POST("/customer/rider-chat/:order/reacts-seen", w, s.riderReactsSeen)
	api.POST("/customer/rider-chat/:order/images", w, s.riderChatImage)
	api.POST("/customer/rider-chat/:order/voice", w, s.riderChatVoice)
	api.POST("/customer/rider-chat/:order/video", w, s.riderChatVideo)
	api.POST("/customer/rider-chat/:order/block", w, s.riderChatBlock)
	api.POST("/customer/rider-chat/:order/report", s.limit(s.reportLimit), s.riderChatReport)
	api.POST("/customer/rider-chat/:order/call", w, s.riderCallStart)
	api.GET("/customer/rider-call", s.riderCallCurrent)
	api.POST("/customer/rider-call/:id/answer", w, s.riderCallAnswer)
	api.POST("/customer/rider-call/:id/end", w, s.riderCallEnd)
	api.GET("/rider-media/:token", s.riderMedia)
	api.GET("/rider-media/:token/poster", s.riderMediaPoster)
	// the rider names it by its number
	auth.GET("/rider/chats", s.riderChats)
	auth.GET("/rider/chat/:order", s.riderChat)
	auth.POST("/rider/chat/:order/messages", s.riderChatSend)
	auth.POST("/rider/chat/:order/messages/:mid/recall", s.riderChatRecall)
	auth.PUT("/rider/chat/:order/messages/:mid/reaction", s.riderChatReact)
	auth.POST("/rider/chat/:order/messages/:mid/translate", s.riderChatTranslate)
	auth.POST("/rider/chat/:order/read", s.riderChatRead)
	auth.GET("/rider/chat/:order/messages/:mid/receipt", s.riderChatReceipt)
	auth.POST("/rider/chat/:order/messages/:mid/heard", s.riderChatHeard)
	auth.POST("/rider/chat/:order/reacts-seen", s.riderReactsSeen)
	auth.POST("/rider/chat/:order/images", s.riderChatImage)
	auth.POST("/rider/chat/:order/voice", s.riderChatVoice)
	auth.POST("/rider/chat/:order/video", s.riderChatVideo)
	auth.POST("/rider/chat/:order/block", s.riderChatBlock)
	auth.POST("/rider/chat/:order/report", s.riderChatReport)
	auth.POST("/rider/chat/:order/call", s.riderCallStart)
	auth.GET("/rider/call", s.riderCallCurrent)
	auth.POST("/rider/call/:id/answer", s.riderCallAnswer)
	auth.POST("/rider/call/:id/end", s.riderCallEnd)
}

// customerLive is the stream of a signed-in customer: hints that a rider
// wrote or is calling, on whatever page the customer is.
func (s *Server) customerLive(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.Hub.serve(c, &subscription{customer: cu.ID, typing: true})
	}
}

// riderChatWho is the customer or the rider who asks.
func (s *Server) riderChatWho(c *gin.Context) (app.RiderChatViewer, bool) {
	if u := currentUser(c); u != nil {
		return app.RiderChatViewer{RiderID: u.ID, Lang: reqLang(c)}, true
	}
	cu, ok := s.me(c)
	if !ok {
		return app.RiderChatViewer{}, false
	}
	return app.RiderChatViewer{CustomerID: cu.ID, Lang: reqLang(c)}, true
}

// riderChatAs also finds the order in the address.
func (s *Server) riderChatAs(c *gin.Context) (app.RiderChatViewer, int64, bool) {
	v, ok := s.riderChatWho(c)
	if !ok {
		return v, 0, false
	}
	if v.RiderID != 0 {
		id, ok := idParam(c, "order")
		return v, id, ok
	}
	id, err := s.App.RiderChatOrder(c, c.Param("order"))
	if err != nil {
		fail(c, err)
		return v, 0, false
	}
	return v, id, true
}

func (s *Server) riderChats(c *gin.Context) {
	if v, ok := s.riderChatWho(c); ok {
		list, err := s.App.RiderChats(c, v)
		reply(c, gin.H{"chats": list}, err)
	}
}

func (s *Server) riderChat(c *gin.Context) {
	if v, id, ok := s.riderChatAs(c); ok {
		after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
		view, err := s.App.RiderChatSince(c, v, id, max(after, 0), sinceParam(c))
		reply(c, view, err)
	}
}

// sinceParam is when the page last read (ms), to hear what changed since.
func sinceParam(c *gin.Context) time.Time {
	ms, _ := strconv.ParseInt(c.Query("since"), 10, 64)
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// riderChatRecall takes back one of one's messages (docs/IM_UX_DESIGN.md §6.9).
func (s *Server) riderChatRecall(c *gin.Context) {
	if v, id, ok := s.riderChatAs(c); ok {
		if mid, ok := idParam(c, "mid"); ok {
			reply(c, gin.H{"ok": true}, s.App.RiderChatRecall(c, v, id, mid))
		}
	}
}

// riderChatTranslate is "translate" on one of the other side's messages,
// into the page's language (docs/IM_UX_DESIGN.md §6.13).
func (s *Server) riderChatTranslate(c *gin.Context) {
	if v, id, ok := s.riderChatAs(c); ok {
		if mid, ok := idParam(c, "mid"); ok {
			st, err := s.App.RiderChatTranslate(c, v, id, mid)
			reply(c, st, err)
		}
	}
}

// riderChatReact sets one's reaction to a message, "" taking it back (§6.8).
func (s *Server) riderChatReact(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	mid, ok := idParam(c, "mid")
	var in struct {
		Emoji string `json:"emoji"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.RiderChatReact(c, v, id, mid, in.Emoji))
	}
}

func (s *Server) riderChatSend(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	var in app.RiderChatInput
	if !bind(c, &in) {
		return
	}
	m, err := s.App.RiderChatSend(c, v, id, in)
	reply(c, m, err)
}

func (s *Server) riderChatRead(c *gin.Context) {
	if v, id, ok := s.riderChatAs(c); ok {
		if to, ok := readUpTo(c); ok {
			r, err := s.App.RiderChatRead(c, v, id, to)
			reply(c, r, err)
		}
	}
}

func (s *Server) riderChatImage(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	// These pictures stay in the database for now, so only the bytes count
	// (docs/OBJECT_STORAGE_DESIGN.md 16.6).
	if body, ok := pictureBody(c, app.UploadActor{}); ok {
		token, err := s.App.AddRiderChatImage(c, v, id, body.Data)
		reply(c, gin.H{"token": token}, err)
	}
}

// recordingBody reads an uploaded recording of at most max bytes.
func recordingBody(c *gin.Context, max int) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, int64(max)+1))
	if err != nil || len(body) > max {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large"))
		return nil, false
	}
	return body, true
}

func (s *Server) riderChatVoice(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	if body, ok := recordingBody(c, app.RiderVoiceMaxBytes); ok {
		token, err := s.App.AddRiderChatVoice(c, v, id, body)
		reply(c, gin.H{"token": token}, err)
	}
}

func (s *Server) riderChatVideo(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	if body, ok := recordingBody(c, app.RiderVideoMaxBytes); ok {
		token, err := s.App.AddRiderChatVideo(c, v, id, body)
		reply(c, gin.H{"token": token}, err)
	}
}

func (s *Server) riderChatBlock(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	var in struct {
		Blocked bool `json:"blocked"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RiderChatBlock(c, v, id, in.Blocked))
}

func (s *Server) riderChatReport(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RiderChatReport(c, v, id, in.Reason, in.Detail))
}

func (s *Server) riderMedia(c *gin.Context) {
	f, err := s.App.OpenRiderMediaFor(c, c.Param("token"), s.fileViewer(c))
	if err != nil {
		fail(c, err)
		return
	}
	h := c.Writer.Header()
	h.Set("Content-Type", f.Mime)
	h.Set("Cache-Control", chatFileCache)
	h.Set("X-Content-Type-Options", "nosniff")
	saveAs(c, f)
	// ServeContent answers range requests, which audio and video players need.
	http.ServeContent(c.Writer, c.Request, "", f.Created, f)
}

func (s *Server) riderMediaPoster(c *gin.Context) {
	image, err := s.App.RiderMediaPosterFor(c, c.Param("token"), s.fileViewer(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", chatFileCache)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "image/jpeg", image)
}

// ---- voice calls ----

func (s *Server) riderCallStart(c *gin.Context) {
	if v, id, ok := s.riderChatAs(c); ok {
		call, err := s.App.RiderCallStart(c, v, id)
		reply(c, call, err)
	}
}

// riderCallCurrent is asked by every signed-in page, often: no caching.
func (s *Server) riderCallCurrent(c *gin.Context) {
	if v, ok := s.riderChatWho(c); ok {
		known, _ := strconv.ParseInt(c.Query("id"), 10, 64)
		calls, err := s.App.RiderCallCurrent(c, v, max(known, 0))
		reply(c, calls, err)
	}
}

func (s *Server) riderCallAnswer(c *gin.Context) {
	v, ok := s.riderChatWho(c)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		call, err := s.App.RiderCallAnswer(c, v, id)
		reply(c, call, err)
	}
}

func (s *Server) riderCallEnd(c *gin.Context) {
	v, ok := s.riderChatWho(c)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		call, err := s.App.RiderCallEnd(c, v, id)
		reply(c, call, err)
	}
}

// ---- the store's and the platform's read-only pages ----

func (s *Server) riderChatDeskRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/rider-chats", s.storeRiderChats)
	auth.GET("/merchant/branches/:bid/rider-chats/:order", s.looks(app.ViewRiderChat), s.storeRiderChat)
	admin.GET("/rider-chats", s.adminRiderChats)
	admin.GET("/rider-chats/:order", s.looks(app.ViewRiderChat), s.adminRiderChat)
	admin.POST("/rider-chats/:order/resolve", s.adminRiderChatResolve)
	admin.POST("/rider-chats/:order/rider-off", s.adminRiderChatOff)
}

func riderChatFilter(c *gin.Context) app.RiderChatFilter {
	return app.RiderChatFilter{Q: c.Query("q"), State: c.Query("state"), Missed: c.Query("missed") == "1",
		Reported: c.Query("reported") == "1", RiderID: queryInt(c, "rider"), Page: queryPage(c)}
}

func (s *Server) storeRiderChats(c *gin.Context) {
	bid, ok := branchScope(c, pRiderChat)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	f := riderChatFilter(c)
	f.BranchID, f.Brands = bid, brands
	l, err := s.App.StoreRiderChats(c, f)
	reply(c, l, err)
}

// storeRiderChat is a conversation for the store: read only, and reading it
// marks nothing as read for either side.
func (s *Server) storeRiderChat(c *gin.Context) {
	bid, ok := branchScope(c, pRiderChat)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	if id, ok := idParam(c, "order"); ok {
		after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
		v, err := s.App.RiderChatSince(c, app.RiderChatViewer{BranchID: bid, Brands: brands, Lang: reqLang(c)}, id, max(after, 0), sinceParam(c))
		reply(c, v, err)
	}
}

func (s *Server) adminRiderChats(c *gin.Context) {
	f := riderChatFilter(c)
	f.BranchID = queryInt(c, "branch_id")
	l, err := s.App.AdminRiderChats(c, f)
	reply(c, l, err)
}

func (s *Server) adminRiderChat(c *gin.Context) {
	if id, ok := idParam(c, "order"); ok {
		after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
		v, err := s.App.AdminRiderChat(c, adminActor(c), id, max(after, 0), sinceParam(c))
		reply(c, v, err)
	}
}

func (s *Server) adminRiderChatResolve(c *gin.Context) {
	if id, ok := idParam(c, "order"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminResolveRiderReports(c, adminActor(c), id))
	}
}

func (s *Server) adminRiderChatOff(c *gin.Context) {
	id, ok := idParam(c, "order")
	var in struct {
		Off bool `json:"off"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminRiderChatOff(c, adminActor(c), id, in.Off))
}

// riderChatHeard: the other's voice message (video) played once (§8).
func (s *Server) riderChatHeard(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	if mid, ok := idParam(c, "mid"); ok {
		reply(c, gin.H{"ok": true}, s.App.RiderChatHeard(c, v, id, mid))
	}
}

// riderReactsSeen: the reactions to one's own messages seen (§9).
func (s *Server) riderReactsSeen(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	if ids, ok := reactsSeenIDs(c); ok {
		reply(c, gin.H{"ok": true}, s.App.RiderReactsSeen(c, v, id, ids))
	}
}

// riderChatReceipt is a message's receipt, for the customer or the rider
// (docs/READ_RECEIPT_DESIGN.md §5.2).
func (s *Server) riderChatReceipt(c *gin.Context) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return
	}
	if mid, ok := idParam(c, "mid"); ok {
		r, err := s.App.RiderReceipt(c, v, id, mid)
		reply(c, r, err)
	}
}
