package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of the chats (docs/CHAT_VIDEO_DESIGN.md §15.2): each chat's
// own address takes them, after its own checks of who may write there. The
// pieces come here, are sealed and kept; when they are all here the server
// joins them and sends the video into the conversation. The ways of a piece
// are the posts' (videos.go), for the one who sends it.
func (s *Server) chatVideoRoutes(api, auth, admin *gin.RouterGroup) {
	w, pieces := s.limit(s.publicWrites), s.limit(s.mallLimit)
	// the back office and the riders' workbench are held to their sign-in
	pass := func(c *gin.Context) { c.Next() }
	for _, r := range []struct {
		g           *gin.RouterGroup
		base        string
		to          chatTo
		write, part gin.HandlerFunc
	}{
		{api, "/customer/im/:peer", s.customerIMVideo, w, pieces},
		{auth, "/merchant/branches/:bid/im/:peer", s.storeIMVideo, pass, pass},
		{auth, "/merchant/branches/:bid/support", s.deskIMVideo, pass, pass},
		{admin, "/support/:party", platformIMVideo, pass, pass},
		{api, "/customer/rider-chat/:order", s.riderChatVideoTo, w, pieces},
		{auth, "/rider/chat/:order", s.riderChatVideoTo, pass, pass},
	} {
		who, b := r.to.actor(), r.base+"/videos"
		r.g.GET(b, s.chatVideoRoom(r.to))
		r.g.POST(b, r.write, s.beginChatVideo(r.to))
		r.g.GET(b+"/:id", s.videoOf(who))
		r.g.DELETE(b+"/:id", r.write, s.cancelVideo(who))
		r.g.POST(b+"/:id/parts", r.part, s.videoParts(who))
		r.g.PUT(b+"/:id/parts/:n", r.part, s.putVideoPart(who))
		r.g.POST(b+"/:id/finish", r.write, s.finishVideo(who))
		r.g.POST(b+"/:id/raw", r.write, s.videoToRaw(who))
	}
}

// chatTo answers where a video of a request goes and who sends it, having
// refused it otherwise (the chat's own checks of who may write there).
type chatTo func(c *gin.Context) (app.ChatVideoTo, bool)

func (t chatTo) actor() videoActor {
	return func(c *gin.Context) (app.UploadActor, bool) {
		to, ok := t(c)
		return to.By, ok
	}
}

func (s *Server) customerIMVideo(c *gin.Context) (app.ChatVideoTo, bool) {
	self, peer, ok := s.customerIMSides(c)
	if !ok {
		return app.ChatVideoTo{}, false
	}
	id, _ := app.CustomerOfParty(self)
	return app.ChatVideoTo{Kind: app.ChatVideoKindOf(self, peer), By: app.UploadActor{Type: "customer", ID: id}, Self: self, Peer: peer}, true
}

func (s *Server) storeIMVideo(c *gin.Context) (app.ChatVideoTo, bool) {
	bid, peer, ok := s.storeIMPeer(c)
	if !ok {
		return app.ChatVideoTo{}, false
	}
	u := currentUser(c)
	return app.ChatVideoTo{Kind: "store", By: app.UploadActor{Type: "staff", ID: u.ID, Branch: bid}, Staff: app.ChatStaffOf(u),
		Self: app.StoreChatParty(bid), Peer: peer}, true
}

func (s *Server) deskIMVideo(c *gin.Context) (app.ChatVideoTo, bool) {
	bid, ok := branchScope(c, pSupport)
	if !ok {
		return app.ChatVideoTo{}, false
	}
	u := currentUser(c)
	return app.ChatVideoTo{Kind: "support", By: app.UploadActor{Type: "staff", ID: u.ID, Branch: bid}, Staff: app.ChatStaffOf(u),
		Self: app.StoreParty(bid), Peer: app.PlatformParty}, true
}

func platformIMVideo(c *gin.Context) (app.ChatVideoTo, bool) {
	u := currentUser(c)
	return app.ChatVideoTo{Kind: "support", By: app.UploadActor{Type: "admin", ID: u.ID}, Staff: app.ChatStaffOf(u),
		Self: app.PlatformParty, Peer: c.Param("party")}, true
}

func (s *Server) riderChatVideoTo(c *gin.Context) (app.ChatVideoTo, bool) {
	v, id, ok := s.riderChatAs(c)
	if !ok {
		return app.ChatVideoTo{}, false
	}
	to := app.ChatVideoTo{Kind: "rider", Rider: v, Order: id, By: app.UploadActor{Type: "customer", ID: v.CustomerID}}
	if v.RiderID != 0 {
		to.By = app.UploadActor{Type: "rider", ID: v.RiderID}
	}
	return to, true
}

func (s *Server) chatVideoRoom(to chatTo) gin.HandlerFunc {
	return func(c *gin.Context) {
		t, ok := to(c)
		if !ok {
			return
		}
		out, err := s.App.ChatVideoRoomOf(c, t)
		reply(c, out, err)
	}
}

func (s *Server) beginChatVideo(to chatTo) gin.HandlerFunc {
	return func(c *gin.Context) {
		t, ok := to(c)
		var in app.ChatVideoIn
		if !ok || !bind(c, &in) {
			return
		}
		// a store that can only look for what it owes the platform answers in
		// text (docs/PLATFORM_FEE_DESIGN.md §4.9)
		if t.Kind == "store" && t.By.Type == "staff" {
			if lock := currentUser(c).FeeLockIn(t.By.Branch); lock != nil {
				fail(c, app.ErrFeeLocked(lock))
				return
			}
		}
		out, err := s.App.BeginChatVideo(c, t, in)
		reply(c, out, err)
	}
}
