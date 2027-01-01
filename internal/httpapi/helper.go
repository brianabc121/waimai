package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The helper (internal/app/helper.go, docs/HELPER_DESIGN.md §16.3): the
// catalog of a side, open to everybody (but the platform's back office's, to
// those signed in to it), and a person's own switch, place and
// look. Customers keep theirs by their customer account; the back office,
// head office and workbench by the staff account, one row for all three.
// Visitors keep theirs in the browser.

func (s *Server) helperRoutes(api, auth *gin.RouterGroup) {
	api.GET("/help/catalog", s.helperCatalog)
	w := s.limit(s.publicWrites)
	api.GET("/customer/helper", s.customerHelper)
	api.PUT("/customer/helper", w, s.customerSaveHelper)
	auth.GET("/help/me", s.staffHelper)
	auth.PUT("/help/me", s.staffSaveHelper)
	// the hippo's tips (§12): what was heard and how it ended; the facts a
	// store's tips ask about
	api.POST("/customer/helper/tips", w, s.customerTipSeen)
	auth.POST("/help/tips", s.staffTipSeen)
	auth.GET("/merchant/branches/:bid/help/facts", s.withBranch(pAny, s.storeTipFacts))
	// a question for the model (§10), and what came of it
	ask := s.limit(s.helperLimit)
	api.POST("/customer/helper/ask", ask, s.customerHelperAsk)
	api.POST("/customer/helper/asks/:id/result", w, s.customerHelperResult)
	auth.POST("/help/ask", ask, s.staffHelperAsk)
	auth.POST("/help/asks/:id/result", s.staffHelperResult)
	// 问人工客服 (ZS31): the question's card to the platform's support
	api.POST("/customer/helper/support", w, s.customerHelperSupport)
	auth.POST("/help/support", s.staffHelperSupport)
	// what people do once they looked something up (docs/HELPER_GROW_DESIGN.md
	// ZS51–ZS53): typed and pressed, where 带我去 ended, "刚才问的是这个吗？"
	api.POST("/customer/helper/picks", w, s.customerHelperPicks)
	auth.POST("/help/picks", s.staffHelperPicks)
	api.POST("/customer/helper/walks", w, s.customerHelperWalk)
	auth.POST("/help/walks", s.staffHelperWalk)
	api.POST("/customer/helper/asks/:id/taught", w, s.customerHelperTaught)
	auth.POST("/help/asks/:id/taught", s.staffHelperTaught)
}

// helperCatalog: a side's catalog with the platform's switches. It changes
// only with a new build or a switch, so the browser asks with the ETag it
// has and mostly gets 304. ?lang= is the page's language: only its texts then
// (help.JSONFor); without it every language's.
func (s *Server) helperCatalog(c *gin.Context) {
	side := c.Query("side")
	// the platform's own pages, and what it wrote for its people, are for
	// those signed in to it (review bea0966 B57a-16)
	if side == "admin" {
		token, _ := readCookie(c, adminCookie)
		if u, err := s.App.UserToRead(c, token); token == "" || err != nil || u.Entry != app.EntryAdmin {
			fail(c, app.Err(http.StatusUnauthorized, "UNAUTHENTICATED", "please sign in"))
			return
		}
	}
	lang := c.Query("lang")
	b, version, err := s.App.HelperCatalog(c, side, lang)
	if err != nil {
		fail(c, err)
		return
	}
	sw := s.App.HelperSwitchesFor(side)
	tips, err := json.Marshal(sw.Tips)
	if err != nil {
		fail(c, err)
		return
	}
	th := sha256.Sum256(tips)
	etag := fmt.Sprintf(`W/"%s-%s-%t-%s-%t-%x"`, version, lang, sw.On, sw.Look, sw.Teach, th[:4])
	c.Header("ETag", etag)
	c.Header("Cache-Control", "no-cache")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	head := fmt.Sprintf(`{"on":%t,"look":%q,"teach":%t,"tip_limits":%s,`, sw.On, sw.Look, sw.Teach, tips)
	c.Data(http.StatusOK, "application/json; charset=utf-8", append([]byte(head), b[1:]...))
}

// customerHelper: a customer's choices, and what their tips may ask of the
// server (has:orders)
func (s *Server) customerHelper(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.HelperPrefsOf(c, "customer", cu.ID)
		if err != nil {
			fail(c, err)
			return
		}
		out.Facts, err = s.App.CustomerTipFacts(c, cu.ID)
		reply(c, out, err)
	}
}

func (s *Server) customerTipSeen(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.TipSeenIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.HelperTipSeen(c, "customer", cu.ID, in)
	reply(c, out, err)
}

func (s *Server) customerSaveHelper(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HelperPrefsIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SaveHelperPrefs(c, "customer", cu.ID, in)
	reply(c, out, err)
}

// staffKind: a platform administrator looking at a store keeps their own
// choices, not the store's people's.
func staffKind(u *app.User) string {
	if u.Entry == app.EntryAdmin || u.PlatformView() {
		return "admin"
	}
	return "staff"
}

func (s *Server) staffHelper(c *gin.Context) {
	u := currentUser(c)
	out, err := s.App.HelperPrefsOf(c, staffKind(u), u.ID)
	reply(c, out, err)
}

func (s *Server) staffSaveHelper(c *gin.Context) {
	u := currentUser(c)
	var in app.HelperPrefsIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveHelperPrefs(c, staffKind(u), u.ID, in)
	reply(c, out, err)
}

func (s *Server) staffTipSeen(c *gin.Context) {
	u := currentUser(c)
	var in app.TipSeenIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HelperTipSeen(c, staffKind(u), u.ID, in)
	reply(c, out, err)
}

// storeTipFacts: what a store's tips may ask of the server (used:menu_import).
func (s *Server) storeTipFacts(c *gin.Context, bid int64) {
	facts, err := s.App.StoreTipFacts(c, bid)
	reply(c, gin.H{"facts": facts}, err)
}

// customerAsker: a signed-in customer, or a visitor by their browser's device
// and their address.
func (s *Server) customerAsker(c *gin.Context, device string) app.HelperAsker {
	w := app.HelperAsker{Device: device, IP: c.ClientIP()}
	if cu, err := s.customer(c); err == nil && cu != nil {
		w.Kind, w.ID = "customer", cu.ID
	}
	return w
}

func (s *Server) customerHelperAsk(c *gin.Context) {
	var in app.HelperAskIn
	if !bind(c, &in) {
		return
	}
	if in.Side != "customer" {
		fail(c, app.ErrValidation("a customer asks on the customer side"))
		return
	}
	in.BranchID = 0
	out, err := s.App.HelperAsk(c, s.customerAsker(c, in.Device), in)
	reply(c, out, err)
}

func (s *Server) customerHelperResult(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HelperAskResultIn
	if !ok || !bind(c, &in) {
		return
	}
	err := s.App.HelperAskResult(c, s.customerAsker(c, in.Device), id, in)
	reply(c, gin.H{"ok": true}, err)
}

// staffAsker: the staff member (or the administrator looking at a store), in
// the store they say when they may see it.
func staffAsker(c *gin.Context, branchID int64) app.HelperAsker {
	u := currentUser(c)
	w := app.HelperAsker{Kind: staffKind(u), ID: u.ID, Name: u.DisplayName, IP: c.ClientIP()}
	if w.Name == "" {
		w.Name = u.Username
	}
	if branchID > 0 && permError(c, branchID, pAny) == nil {
		w.BranchID = branchID
	}
	return w
}

func (s *Server) staffHelperAsk(c *gin.Context) {
	var in app.HelperAskIn
	if !bind(c, &in) {
		return
	}
	w, ok := staffLooker(c, in.Side, in.BranchID)
	if !ok {
		return
	}
	out, err := s.App.HelperAsk(c, w, in)
	reply(c, out, err)
}

func (s *Server) staffHelperResult(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HelperAskResultIn
	if !ok || !bind(c, &in) {
		return
	}
	err := s.App.HelperAskResult(c, staffAsker(c, 0), id, in)
	reply(c, gin.H{"ok": true}, err)
}

// customerHelperSupport: a signed-in customer takes the question to the
// platform's support; a visitor logs in first.
func (s *Server) customerHelperSupport(c *gin.Context) {
	var in app.HelperSupportIn
	if !bind(c, &in) {
		return
	}
	if in.Side != "customer" {
		fail(c, app.ErrValidation("a customer asks on the customer side"))
		return
	}
	in.BranchID = 0
	out, err := s.App.HelperSupport(c, s.customerAsker(c, in.Device), in)
	reply(c, out, err)
}

// staffHelperSupport: a member of staff who may write to the platform for
// the store (平台消息) takes the question there.
func (s *Server) staffHelperSupport(c *gin.Context) {
	var in app.HelperSupportIn
	if !bind(c, &in) {
		return
	}
	if in.Side != "merchant" {
		fail(c, app.ErrValidation("a store's staff ask on the back office's side"))
		return
	}
	if in.BranchID <= 0 {
		fail(c, app.ErrValidation("say which store"))
		return
	}
	if err := permError(c, in.BranchID, pSupport); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.HelperSupport(c, staffAsker(c, in.BranchID), in)
	reply(c, out, err)
}

// ---- what people do once they looked something up (docs/HELPER_GROW_DESIGN.md ZS51–ZS53) ----

func (s *Server) customerHelperPicks(c *gin.Context) {
	var in app.HelperPicksIn
	if !bind(c, &in) {
		return
	}
	if in.Side != "customer" {
		fail(c, app.ErrValidation("a customer looks up on the customer side"))
		return
	}
	n, err := s.App.HelperPicks(c, s.customerAsker(c, in.Device), in)
	reply(c, gin.H{"kept": n}, err)
}

// staffLooker: the staff member asking, looking up or walking, on a side of
// the back office. The platform's own side is for those who sign in to it (a
// platform admin looking at a store asks on the store's side). A store's
// people ask as of a store they work at, said or not: its limit of the day
// went by what the page said (review bea0966 B57a-9). A chain's head office
// people without a store of their own (its finance) ask as of the chain:
// what three chains' finance taught was of no merchant (review 1184f67
// B57c-20).
func staffLooker(c *gin.Context, side string, branchID int64) (app.HelperAsker, bool) {
	if side == "customer" || side == "admin" && staffKind(currentUser(c)) != "admin" {
		fail(c, app.ErrValidation("the back office asks on its own side"))
		return app.HelperAsker{}, false
	}
	w := staffAsker(c, branchID)
	if u := currentUser(c); w.Kind == "staff" && w.BranchID == 0 && len(u.Roles) > 0 && (side == "merchant" || side == "work") {
		w.BranchID = u.Roles[0].BranchID
	} else if w.Kind == "staff" && w.BranchID == 0 && side == "hq" && len(u.HQ) > 0 {
		w.MerchantID = u.HQ[0].MerchantID
	}
	return w, true
}

func (s *Server) staffHelperPicks(c *gin.Context) {
	var in app.HelperPicksIn
	if !bind(c, &in) {
		return
	}
	w, ok := staffLooker(c, in.Side, in.BranchID)
	if !ok {
		return
	}
	n, err := s.App.HelperPicks(c, w, in)
	reply(c, gin.H{"kept": n}, err)
}

func (s *Server) customerHelperWalk(c *gin.Context) {
	var in app.HelperWalkIn
	if !bind(c, &in) {
		return
	}
	if in.Side != "customer" {
		fail(c, app.ErrValidation("a customer walks on the customer side"))
		return
	}
	err := s.App.HelperWalk(c, s.customerAsker(c, in.Device), in)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) staffHelperWalk(c *gin.Context) {
	var in app.HelperWalkIn
	if !bind(c, &in) {
		return
	}
	w, ok := staffLooker(c, in.Side, in.BranchID)
	if !ok {
		return
	}
	err := s.App.HelperWalk(c, w, in)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) customerHelperTaught(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HelperTaughtIn
	if !ok || !bind(c, &in) {
		return
	}
	err := s.App.HelperTaught(c, s.customerAsker(c, in.Device), id, in)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) staffHelperTaught(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.HelperTaughtIn
	if !ok || !bind(c, &in) {
		return
	}
	err := s.App.HelperTaught(c, staffAsker(c, 0), id, in)
	reply(c, gin.H{"ok": true}, err)
}
