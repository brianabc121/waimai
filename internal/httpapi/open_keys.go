package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The owner's keys to the open API (docs/OPEN_API_DESIGN.md §5.2): made,
// changed, renewed and revoked in the back office only, by the owner signed
// in with two-step sign-in and the password again. A key cannot reach these
// routes: /api/v1 signs in people only.

func (s *Server) openKeyRoutes(auth *gin.RouterGroup) {
	base := "/merchant/branches/:bid/open-keys"
	auth.GET(base, s.listOpenKeys)
	auth.POST(base, s.limit(s.openKeyLimit), s.createOpenKey)
	auth.PUT(base+"/:kid", s.limit(s.openKeyLimit), s.updateOpenKey)
	auth.POST(base+"/:kid/rotate", s.limit(s.openKeyLimit), s.rotateOpenKey)
	auth.POST(base+"/:kid/revoke", s.limit(s.openKeyLimit), s.revokeOpenKey)
}

func (s *Server) listOpenKeys(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	l, err := s.App.OpenKeys(c, currentUser(c), bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"keys": l, "mode": s.App.OpenKeyMode(), "max": app.OpenKeyMax})
}

// The key is in the answer this once; only its HMAC is kept.
func (s *Server) createOpenKey(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.OpenKeyInput
	if !bind(c, &in) {
		return
	}
	k, token, err := s.App.CreateOpenKey(c, currentUser(c), bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, gin.H{"key": k, "token": token})
}

func (s *Server) updateOpenKey(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	kid, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in app.OpenKeyInput
	if !bind(c, &in) {
		return
	}
	k, err := s.App.UpdateOpenKey(c, currentUser(c), bid, kid, in)
	s.ForgetOpenKey(kid)
	reply(c, k, err)
}

func (s *Server) rotateOpenKey(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	kid, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	k, token, err := s.App.RotateOpenKey(c, currentUser(c), bid, kid, in.Password)
	s.ForgetOpenKey(kid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"key": k, "token": token})
}

func (s *Server) revokeOpenKey(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	kid, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in struct {
		Reason   string `json:"reason"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.RevokeOpenKey(c, currentUser(c), bid, kid, in.Reason, in.Password)
	s.ForgetOpenKey(kid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
