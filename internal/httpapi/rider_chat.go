package httpapi

import (
	"net/http"
	"strconv"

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
	api.POST("/customer/rider-chat/:order/read", w, s.riderChatRead)
	api.POST("/customer/rider-chat/:order/images", w, s.riderChatImage)
	api.GET("/rider-media/:token", s.riderMedia)
	api.GET("/rider-media/:token/poster", s.riderMediaPoster)
	// the rider names it by its number
	auth.GET("/rider/chats", s.riderChats)
	auth.GET("/rider/chat/:order", s.riderChat)
	auth.POST("/rider/chat/:order/messages", s.riderChatSend)
	auth.POST("/rider/chat/:order/read", s.riderChatRead)
	auth.POST("/rider/chat/:order/images", s.riderChatImage)
}

// customerLive is the stream of a signed-in customer: hints that a rider
// wrote or is calling, on whatever page the customer is.
func (s *Server) customerLive(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.Hub.serve(c, &subscription{customer: cu.ID})
	}
}

// riderChatWho is the customer or the rider who asks.
func (s *Server) riderChatWho(c *gin.Context) (app.RiderChatViewer, bool) {
	if u := currentUser(c); u != nil {
		return app.RiderChatViewer{RiderID: u.ID}, true
	}
	cu, ok := s.me(c)
	if !ok {
		return app.RiderChatViewer{}, false
	}
	return app.RiderChatViewer{CustomerID: cu.ID}, true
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
		view, err := s.App.RiderChat(c, v, id, max(after, 0))
		reply(c, view, err)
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
		reply(c, gin.H{"ok": true}, s.App.RiderChatRead(c, v, id))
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

func (s *Server) riderMedia(c *gin.Context) {
	f, err := s.App.OpenRiderMedia(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	h := c.Writer.Header()
	h.Set("Content-Type", f.Mime)
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	// ServeContent answers range requests, which audio and video players need.
	http.ServeContent(c.Writer, c.Request, "", f.Created, f)
}

func (s *Server) riderMediaPoster(c *gin.Context) {
	image, err := s.App.RiderMediaPoster(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, max-age=31536000, immutable")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "image/jpeg", image)
}
