package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office of a chain (docs/CHAIN_DESIGN.md §5, §18.2): /hq/:mid/…,
// for the merchant's head office people; the platform looks, read only.
func (s *Server) hqRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/overview", s.withHQ("", s.hqOverview))
	auth.GET("/hq/:mid/stores", s.withHQ("", s.hqStores))
	auth.POST("/hq/:mid/stores", s.withHQ(app.PermHQOpen, s.hqOpenStore))
	auth.GET("/hq/:mid/stores/:bid/copy", s.withHQ(app.PermHQOpen, s.hqCopyPreview))
	auth.GET("/hq/:mid/people", s.withHQ(app.PermHQOpen, s.hqPeople))
	auth.GET("/hq/:mid/stores/:bid/close", s.withHQ(app.PermHQOpen, s.hqCloseCheck))
	auth.POST("/hq/:mid/stores/:bid/close", s.withHQ(app.PermHQOpen, s.hqCloseStore))
	auth.POST("/hq/:mid/groups", s.withHQ(app.PermHQStores, s.hqSaveGroup))
	auth.PUT("/hq/:mid/groups/:gid", s.withHQ(app.PermHQStores, s.hqSaveGroup))
	auth.DELETE("/hq/:mid/groups/:gid", s.withHQ(app.PermHQStores, s.hqDeleteGroup))
	auth.GET("/hq/:mid/roles", s.withHQ("", s.hqRoles))
	auth.GET("/hq/:mid/roles/candidates", s.withHQ(hqBoss, s.hqCandidates))
	auth.POST("/hq/:mid/roles", s.withHQ(hqBoss, s.hqSaveRole))
	auth.DELETE("/hq/:mid/roles/:uid", s.withHQ(hqBoss, s.hqDeleteRole))
}

// hqBoss is not a permission: the route is the boss's own.
const hqBoss = "boss"

// withHQ resolves the head office the request is about and what the person
// may reach there. Someone with no role there finds nothing; a workbench
// sign-in does not reach the head office; the platform reads only.
func (s *Server) withHQ(perm string, h func(*gin.Context, *app.HQScope)) gin.HandlerFunc {
	return func(c *gin.Context) {
		mid, ok := idParam(c, "mid")
		if !ok {
			return
		}
		u := currentUser(c)
		sc, err := s.App.HQScopeFor(c, u, mid)
		if err != nil {
			fail(c, err)
			return
		}
		if sc.ReadOnly && c.Request.Method != http.MethodGet {
			fail(c, app.Err(http.StatusForbidden, "READ_ONLY", "the platform view of a head office is read-only"))
			return
		}
		if !sc.ReadOnly && u.Entry == app.EntryWork {
			fail(c, app.Err(http.StatusForbidden, "WORK_SESSION", "sign in to the back office for this"))
			return
		}
		switch {
		case perm == "":
		case perm == hqBoss:
			if sc.Role != app.HQBoss {
				fail(c, app.Err(http.StatusForbidden, "BOSS_ONLY", "only the boss can do this"))
				return
			}
		case !sc.Can(perm):
			fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "your head office role cannot do this"))
			return
		}
		h(c, sc)
	}
}

func (s *Server) hqOverview(c *gin.Context, sc *app.HQScope) {
	group, _ := strconv.ParseInt(c.Query("group"), 10, 64)
	out, err := s.App.HQOverviewOf(c, sc, currentUser(c), c.Query("period"), group, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqStores(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQStoreList(c, sc)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqSaveGroup(c *gin.Context, sc *app.HQScope) {
	var id int64
	if c.Param("gid") != "" {
		var ok bool
		if id, ok = idParam(c, "gid"); !ok {
			return
		}
	}
	var in app.StoreGroupInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveStoreGroup(c, sc, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) hqDeleteGroup(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "gid")
	if !ok {
		return
	}
	if err := s.App.DeleteStoreGroup(c, sc, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) hqRoles(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.ListHQRoles(c, sc)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqCandidates(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQCandidates(c, sc, c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"people": out})
}

func (s *Server) hqSaveRole(c *gin.Context, sc *app.HQScope) {
	var in app.HQRoleInput
	if !bind(c, &in) {
		return
	}
	uid, err := s.App.SaveHQRole(c, sc, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"user_id": uid})
}

func (s *Server) hqDeleteRole(c *gin.Context, sc *app.HQScope) {
	uid, ok := idParam(c, "uid")
	if !ok {
		return
	}
	if uid == currentUser(c).ID {
		fail(c, app.ErrValidation("you cannot take away your own head office role"))
		return
	}
	if err := s.App.DeleteHQRole(c, sc, uid); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) hqOpenStore(c *gin.Context, sc *app.HQScope) {
	var in app.HQOpenInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQOpenStore(c, sc, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqCopyPreview(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	out, err := s.App.HQCopyPreview(c, sc, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqPeople(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQPeople(c, sc, c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"people": out})
}

func (s *Server) hqCloseCheck(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	b, err := s.App.HQCloseCheck(c, sc, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
}

func (s *Server) hqCloseStore(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	if err := s.App.HQCloseStore(c, sc, bid); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
