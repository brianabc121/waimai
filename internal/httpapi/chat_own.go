package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store chats and platform support (docs/IM_UX_DESIGN.md §11.4): each
// side reads and sends its messages here. Who is writing comes from the
// sign-in, the conversation from the address; app.ChatSend checks the rest.

func (s *Server) chatOwnRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.chatLimit)
	api.GET("/customer/im/:peer/messages", s.customerIMMessages)
	api.POST("/customer/im/:peer/messages", w, s.customerIMSend)
	auth.GET("/merchant/branches/:bid/im/:peer/messages", s.looks(app.ViewStoreChat), s.storeIMMessages)
	auth.POST("/merchant/branches/:bid/im/:peer/messages", s.storeIMSend)
	auth.GET("/merchant/branches/:bid/support/messages", s.deskIMMessages)
	auth.POST("/merchant/branches/:bid/support/messages", s.deskIMSend)
	admin.GET("/support/:party/messages", s.supportLook, s.platformIMMessages)
	admin.POST("/support/:party/messages", s.platformIMSend)

	// recall one's own message, react to one (docs/IM_UX_DESIGN.md §6.8, §6.9)
	api.POST("/customer/im/:peer/messages/:mid/recall", w, s.imAct(s.customerIMSides, recallAct))
	api.PUT("/customer/im/:peer/messages/:mid/reaction", w, s.imAct(s.customerIMSides, reactAct))
	auth.POST("/merchant/branches/:bid/im/:peer/messages/:mid/recall", s.imAct(s.storeIMSides, recallAct))
	auth.PUT("/merchant/branches/:bid/im/:peer/messages/:mid/reaction", s.imAct(s.storeIMSides, reactAct))
	auth.POST("/merchant/branches/:bid/support/messages/:mid/recall", s.imAct(s.deskIMSides, recallAct))
	auth.PUT("/merchant/branches/:bid/support/messages/:mid/reaction", s.imAct(s.deskIMSides, reactAct))
	admin.POST("/support/:party/messages/:mid/recall", s.imAct(platformIMSides, recallAct))
	admin.PUT("/support/:party/messages/:mid/reaction", s.imAct(platformIMSides, reactAct))
	// "translate" on the other side's words, from the message's menu (§6.13)
	api.POST("/customer/im/:peer/messages/:mid/translate", w, s.imTranslate(s.customerIMSides))
	auth.POST("/merchant/branches/:bid/im/:peer/messages/:mid/translate", s.imTranslate(s.storeIMSides))
	auth.POST("/merchant/branches/:bid/support/messages/:mid/translate", s.imTranslate(s.deskIMSides))
	admin.POST("/support/:party/messages/:mid/translate", s.imTranslate(platformIMSides))
	// when a message was read, and who (docs/READ_RECEIPT_DESIGN.md §5.2)
	api.GET("/customer/im/:peer/messages/:mid/receipt", s.imReceipt(s.customerIMSides))
	auth.GET("/merchant/branches/:bid/im/:peer/messages/:mid/receipt", s.imReceipt(s.storeIMSides))
	auth.GET("/merchant/branches/:bid/support/messages/:mid/receipt", s.imReceipt(s.deskIMSides))
	admin.GET("/support/:party/messages/:mid/receipt", s.imReceipt(platformIMSides))
	// the other side's voice message (video) played once (§8), and the
	// reactions to one's own messages seen (§9)
	api.POST("/customer/im/:peer/messages/:mid/heard", w, s.imAct(s.customerIMSides, heardAct))
	auth.POST("/merchant/branches/:bid/im/:peer/messages/:mid/heard", s.imAct(s.storeIMSides, heardAct))
	auth.POST("/merchant/branches/:bid/support/messages/:mid/heard", s.imAct(s.deskIMSides, heardAct))
	admin.POST("/support/:party/messages/:mid/heard", s.imAct(platformIMSides, heardAct))
	api.POST("/customer/im/:peer/reacts-seen", w, s.imReactsSeen(s.customerIMSides))
	auth.POST("/merchant/branches/:bid/im/:peer/reacts-seen", s.imReactsSeen(s.storeIMSides))
	auth.POST("/merchant/branches/:bid/support/reacts-seen", s.imReactsSeen(s.deskIMSides))
	admin.POST("/support/:party/reacts-seen", s.imReactsSeen(platformIMSides))

	// voice messages (§6.11): recorded first, then sent as a message with the
	// token; videos go in pieces (videos_chat.go)
	api.POST("/customer/im/:peer/voice", w, s.imRecord(s.customerIMSides, "voice"))
	auth.POST("/merchant/branches/:bid/im/:peer/voice", s.imRecord(s.storeIMSides, "voice"))
	auth.POST("/merchant/branches/:bid/support/voice", s.imRecord(s.deskIMSides, "voice"))
	admin.POST("/support/:party/voice", s.imRecord(platformIMSides, "voice"))
	// by the token, as the rider chat's: who has the message has the address
	api.GET("/chat-media/:token", s.chatMedia)
	api.GET("/chat-media/:token/poster", s.chatMediaPoster)
}

// imRecord keeps a recording of one side for the message that follows.
func (s *Server) imRecord(sides imSides, kind string) gin.HandlerFunc {
	max := app.RiderVoiceMaxBytes
	return func(c *gin.Context) {
		self, peer, ok := sides(c)
		if !ok {
			return
		}
		if body, ok := recordingBody(c, max); ok {
			token, err := s.App.AddChatMedia(c, self, peer, kind, body)
			reply(c, gin.H{"token": token}, err)
		}
	}
}

func (s *Server) chatMedia(c *gin.Context) {
	f, err := s.App.OpenChatMediaFor(c, c.Param("token"), s.fileViewer(c))
	if err != nil {
		fail(c, err)
		return
	}
	// sealed where it is kept: opened here, a piece at a time (file_seal.go)
	h := c.Writer.Header()
	h.Set("Content-Type", f.Mime)
	h.Set("Cache-Control", chatFileCache)
	h.Set("X-Content-Type-Options", "nosniff")
	saveAs(c, f)
	// ServeContent answers range requests, which audio players need
	http.ServeContent(c.Writer, c.Request, "", f.Created, f)
}

// saveAs: ?save=1 has a video of a conversation downloaded, to keep on the
// phone (docs/CHAT_VIDEO_DESIGN.md §9.3, Q7); who may read it may keep it.
func saveAs(c *gin.Context, f *app.MediaFile) {
	if c.Query("save") != "1" || f.Mime != "video/mp4" {
		return
	}
	c.Writer.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="video-%s.mp4"`, f.Created.Format("20060102-150405")))
}

func (s *Server) chatMediaPoster(c *gin.Context) {
	f, err := s.App.ChatMediaPosterFor(c, c.Param("token"), s.fileViewer(c))
	if err != nil {
		fail(c, err)
		return
	}
	sendFile(c, f, nil, chatFileCache, chatFileCache)
}

// imSides works out, from the address and the sign-in, who is acting in
// which conversation; false when it answered already.
type imSides func(c *gin.Context) (self, peer string, ok bool)

func (s *Server) customerIMSides(c *gin.Context) (string, string, bool) {
	cu, ok := s.me(c)
	if !ok {
		return "", "", false
	}
	return app.CustomerParty(cu.ID), c.Param("peer"), true
}

func (s *Server) storeIMSides(c *gin.Context) (string, string, bool) {
	bid, peer, ok := s.storeIMPeer(c)
	return app.StoreChatParty(bid), peer, ok
}

func (s *Server) deskIMSides(c *gin.Context) (string, string, bool) {
	bid, ok := branchScope(c, pSupport)
	return app.StoreParty(bid), app.PlatformParty, ok
}

func platformIMSides(c *gin.Context) (string, string, bool) {
	return app.PlatformParty, c.Param("party"), true
}

type imActFn func(s *Server, c *gin.Context, self, peer, mid string) error

func recallAct(s *Server, c *gin.Context, self, peer, mid string) error {
	return s.App.ChatRecall(c, self, peer, mid)
}

func reactAct(s *Server, c *gin.Context, self, peer, mid string) error {
	var in struct {
		Emoji string `json:"emoji"`
	}
	if !bind(c, &in) {
		return errAnswered
	}
	return s.App.ChatReact(c, self, peer, mid, in.Emoji)
}

// heardAct: a voice message (video) of the other side played once; who at a
// store or the platform (docs/READ_RECEIPT_DESIGN.md §8).
func heardAct(s *Server, c *gin.Context, self, peer, mid string) error {
	var by int64
	if u := currentUser(c); u != nil {
		by = u.ID
	}
	return s.App.ChatHeard(c, self, peer, mid, by)
}

// reactsSeen takes {"ids": [...]}, the server numbers of one's own messages
// whose reactions were seen (docs/READ_RECEIPT_DESIGN.md §9).
func reactsSeenIDs(c *gin.Context) ([]int64, bool) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	return in.IDs, bind(c, &in)
}

func (s *Server) imReactsSeen(sides imSides) gin.HandlerFunc {
	return func(c *gin.Context) {
		self, peer, ok := sides(c)
		if !ok {
			return
		}
		if ids, ok := reactsSeenIDs(c); ok {
			reply(c, gin.H{"ok": true}, s.App.ChatReactsSeen(c, self, peer, ids))
		}
	}
}

func (s *Server) imAct(sides imSides, act imActFn) gin.HandlerFunc {
	return func(c *gin.Context) {
		self, peer, ok := sides(c)
		if !ok {
			return
		}
		if err := act(s, c, self, peer, c.Param("mid")); err != errAnswered {
			reply(c, gin.H{"ok": true}, err)
		}
	}
}

// imTranslate asks for one message in a language (the page's, or the one
// picked in the message settings): there, being made, or none to make.
func (s *Server) imTranslate(sides imSides) gin.HandlerFunc {
	return func(c *gin.Context) {
		self, peer, ok := sides(c)
		if !ok {
			return
		}
		var in struct {
			Lang string `json:"lang"`
		}
		if !bind(c, &in) {
			return
		}
		st, err := s.App.ChatTranslate(c, self, peer, c.Param("mid"), in.Lang)
		reply(c, st, err)
	}
}

func (s *Server) imReceipt(sides imSides) gin.HandlerFunc {
	return func(c *gin.Context) {
		self, peer, ok := sides(c)
		if !ok {
			return
		}
		r, err := s.App.ChatReceipt(c, self, peer, c.Param("mid"))
		reply(c, r, err)
	}
}

// errAnswered: the handler already answered (a body it could not read).
var errAnswered = errors.New("answered")

func (s *Server) imMessages(c *gin.Context, self, peer string) {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	before, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil {
		fail(c, app.ErrValidation("before is a message's number (seq)"))
		return
	}
	// tl: the language the page reads the other side's words in (§6.13): the
	// translations into it that were asked for come along
	list, end, err := s.App.ChatMessages(c, self, peer, app.ChatQuery{Before: before, After: after, ID: c.Query("id"), Lang: c.Query("tl")})
	reply(c, gin.H{"list": list, "end": end}, err)
}

func (s *Server) imSend(c *gin.Context, self, peer string, staff *app.ChatStaff) {
	s.imSendText(c, self, peer, staff, nil)
}

// imSendText is imSend for a store that can only look for what it owes
// the platform (lock): it answers its customers in text, and sends no card
// (docs/PLATFORM_FEE_DESIGN.md §4.9).
func (s *Server) imSendText(c *gin.Context, self, peer string, staff *app.ChatStaff, lock *app.FeeLock) {
	var in app.ChatSendIn
	if !bind(c, &in) {
		return
	}
	if lock != nil && in.Data != "" {
		fail(c, app.ErrFeeLocked(lock))
		return
	}
	in.Lang = reqLang(c) // what the writer's page is in: the other side's translations start from it
	m, err := s.App.ChatSend(c, self, peer, staff, in)
	reply(c, m, err)
}

func (s *Server) customerIMMessages(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.imMessages(c, app.CustomerParty(cu.ID), c.Param("peer"))
	}
}

func (s *Server) customerIMSend(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.imSend(c, app.CustomerParty(cu.ID), c.Param("peer"), nil)
	}
}

// storeIMPeer is the customer a store's page talks to, when the person may.
func (s *Server) storeIMPeer(c *gin.Context) (bid int64, peer string, ok bool) {
	bid, ok = branchScope(c, pChat)
	if !ok {
		return 0, "", false
	}
	peer = c.Param("peer")
	cid, isCustomer := app.CustomerOfParty(peer)
	if !isCustomer {
		fail(c, app.ErrNotFound)
		return 0, "", false
	}
	return bid, peer, s.chatInView(c, bid, cid)
}

func (s *Server) storeIMMessages(c *gin.Context) {
	if bid, peer, ok := s.storeIMPeer(c); ok {
		s.imMessages(c, app.StoreChatParty(bid), peer)
	}
}

func (s *Server) storeIMSend(c *gin.Context) {
	if bid, peer, ok := s.storeIMPeer(c); ok {
		s.imSendText(c, app.StoreChatParty(bid), peer, app.ChatStaffOf(currentUser(c)), currentUser(c).FeeLockIn(bid))
	}
}

func (s *Server) deskIMMessages(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		s.imMessages(c, app.StoreParty(bid), app.PlatformParty)
	}
}

func (s *Server) deskIMSend(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		s.imSend(c, app.StoreParty(bid), app.PlatformParty, app.ChatStaffOf(currentUser(c)))
	}
}

func (s *Server) platformIMMessages(c *gin.Context) {
	s.imMessages(c, app.PlatformParty, c.Param("party"))
}

func (s *Server) platformIMSend(c *gin.Context) {
	s.imSend(c, app.PlatformParty, c.Param("party"), app.ChatStaffOf(currentUser(c)))
}
