package httpapi

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// The plaza (internal/app/plaza*.go, docs/FEED_PLAZA_DESIGN.md §7–§10,
// §12, §13): the cities and their posts, customers' posts, people's pages,
// privacy, blocking, closing an account; the platform's cities, countries,
// city states and the switch.

func (s *Server) plazaRoutes(api, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/plaza/cities", s.plazaCities)
	// which channels a country has, for the bar (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP1)
	api.GET("/plaza/channels", s.plazaChannels)
	api.GET("/plaza/:id/feed", s.cdnImages, s.plazaFeed)
	api.GET("/people/:handle", s.cdnImages, s.personPage)
	// tapping a picture (docs/PROFILE_MOMENTS_DESIGN.md §5, §6)
	api.GET("/people/:handle/card", s.personCard)
	api.GET("/stores/:slug/card", s.storeCard)
	api.PUT("/customer/community/look", w, s.saveLook)
	api.POST("/customer/posts", w, s.createCustomerPost)
	api.PUT("/customer/posts/:id", w, s.editCustomerPost)
	api.DELETE("/customer/posts/:id", w, s.deleteMyPost)
	api.DELETE("/customer/posts/:id/comments/:cid", w, s.deleteCommentOnMyPost)
	api.GET("/customer/posts/tag-orders", s.tagOrders)
	api.GET("/customer/posts/where", s.postWhere)
	api.POST("/customer/post-photos", w, s.savePostPhoto)
	api.GET("/customer/community/privacy", s.myPrivacy)
	api.PUT("/customer/community/privacy", w, s.saveMyPrivacy)
	api.GET("/customer/community/blocks", s.myBlocks)
	api.PUT("/people/:handle/block", w, s.blockPerson)
	api.PUT("/customer/community/hidden-brands/:id", w, s.hideBrand)
	api.POST("/customer/close", w, s.closeAccount)

	admin.GET("/community/plazas", s.adminPlazas)
	admin.PUT("/community/plazas/:id", s.savePlaza)
	admin.POST("/community/plazas/:id/state", s.setPlazaState)
	admin.PUT("/community/plazas/:id/circle", s.savePlazaCircle)
	admin.POST("/community/plazas/:id/merge", s.mergePlazas)
	admin.POST("/community/plazas/:id/split", s.splitPlaza)
	admin.POST("/community/plazas/translate", s.translatePlazaName)
	admin.PUT("/community/countries/:cc", s.savePlazaCountry)
	admin.POST("/community/pause", s.communityPause)
	admin.POST("/community/cases/:id/clean-same", s.cleanSame)
	admin.POST("/community/stores/:id/plaza-pause", s.pausePlazaStore)
	admin.POST("/community/plaza-pauses/:id/lift", s.liftPlazaPause)
}

// position is where the customer is, from ?lat=&lng=.
func position(c *gin.Context) *app.LatLng {
	lat, err1 := strconv.ParseFloat(c.Query("lat"), 64)
	lng, err2 := strconv.ParseFloat(c.Query("lng"), 64)
	if err1 != nil || err2 != nil || !latLngOK(lat, lng) { // B31-11
		return nil
	}
	return &app.LatLng{lat, lng}
}

func (s *Server) plazaCities(c *gin.Context) {
	v := s.viewer(c)
	out, err := s.App.PlazaCities(c, v.CustomerID, position(c), v.Lang)
	if v.CustomerID == 0 {
		s.briefly(c, out, err)
		return
	}
	reply(c, out, err)
}

func (s *Server) plazaChannels(c *gin.Context) {
	out, err := s.App.PlazaChannelsOf(c, c.Query("country"))
	s.briefly(c, out, err)
}

func (s *Server) plazaFeed(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v := s.viewer(c)
	out, err := s.App.PlazaFeed(c, v, id, app.PlazaQuery{Tab: c.Query("tab"), Topic: c.Query("topic"), Q: c.Query("q"),
		Offset: offsetOf(c), At: position(c), Lang: v.Lang, Far: c.Query("far") == "1",
		Cursor: c.Query("cursor"), Scope: c.Query("scope"), Sort: c.Query("sort"), Sets: int(min(queryInt(c, "sets"), 10))})
	reply(c, out, err)
}

// postWhere says where a customer's post would go (docs/PLAZA_RADIUS_DESIGN.md
// §7): about the store of ?order=, or from ?lat=&lng=, or the ?city= they look at.
func (s *Server) postWhere(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.PostWhereOf(c, cu.ID, position(c), queryInt(c, "city"), orderno.Digits(c.Query("order")), s.viewer(c).Lang)
	reply(c, out, err)
}

func (s *Server) personPage(c *gin.Context) {
	out, err := s.App.PersonPageOf(c, s.viewer(c), c.Param("handle"), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) personCard(c *gin.Context) {
	out, err := s.App.PersonCardOf(c, s.viewer(c), c.Param("handle"), queryInt(c, "group"))
	reply(c, out, err)
}

func (s *Server) storeCard(c *gin.Context) {
	out, err := s.App.StoreCardOf(c, c.Param("slug"), queryInt(c, "brand"), s.viewer(c), position(c))
	reply(c, out, err)
}

func (s *Server) saveLook(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.Look
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SaveLook(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) createCustomerPost(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CustomerPostIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateCustomerPost(c, cu.ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) editCustomerPost(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in app.CustomerPostIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.EditCustomerPost(c, cu.ID, id, in)
	reply(c, out, err)
}

func (s *Server) deleteMyPost(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteMyPost(c, cu.ID, id))
}

func (s *Server) deleteCommentOnMyPost(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "cid")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteCommentOnMyPost(c, cu.ID, id))
}

func (s *Server) tagOrders(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.TagOrders(c, cu.ID)
	reply(c, gin.H{"orders": list}, err)
}

// savePostPhoto takes a picture of a post as the raw request body (or the
// token of a direct upload), with its size in ?w=&h=.
func (s *Server) savePostPhoto(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	up, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ImageMaxBytes, "the picture is larger than 1 MB")
	if !ok {
		return
	}
	out, err := s.App.SavePostPhoto(c, cu.ID, up, int(queryInt(c, "w")), int(queryInt(c, "h")))
	reply(c, out, err)
}

func (s *Server) myPrivacy(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.PrivacyOf(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) saveMyPrivacy(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.Privacy
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SavePrivacy(c, cu.ID, in)
	reply(c, out, err)
}

func (s *Server) myBlocks(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.Blocks(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) blockPerson(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true, "blocked": in.On}, s.App.Block(c, cu.ID, c.Param("handle"), in.On))
}

func (s *Server) hideBrand(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true, "hidden": in.On}, s.App.HideBrand(c, cu.ID, id, in.On))
}

func (s *Server) closeAccount(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Confirm string `json:"confirm"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CloseAccount(c, cu.ID, in.Confirm))
}

// ---- the platform ----

func (s *Server) adminPlazas(c *gin.Context) {
	out, err := s.App.AdminPlazas(c)
	reply(c, out, err)
}

func (s *Server) savePlaza(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.PlazaIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SavePlaza(c, adminActor(c), id, in))
}

// savePlazaCircle sets a city's middle and reach (docs/PLAZA_RADIUS_DESIGN.md §11).
func (s *Server) savePlazaCircle(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.PlazaCircleIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SavePlazaCircle(c, adminActor(c), id, in))
}

func (s *Server) setPlazaState(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.PlazaStateIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetPlazaState(c, adminActor(c), id, in))
}

func (s *Server) mergePlazas(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		From []int64 `json:"from"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MergePlazas(c, adminActor(c), id, in.From))
}

func (s *Server) splitPlaza(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.PlazaPlaceIn
	if !ok || !bind(c, &in) {
		return
	}
	newID, err := s.App.SplitPlaza(c, adminActor(c), id, in)
	reply(c, gin.H{"id": newID}, err)
}

func (s *Server) translatePlazaName(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
	}
	if !bind(c, &in) {
		return
	}
	names, err := s.App.TranslatePlazaName(c, in.Name)
	reply(c, gin.H{"names": names}, err)
}

func (s *Server) savePlazaCountry(c *gin.Context) {
	var in app.PlazaCountryIn
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SavePlazaCountry(c, adminActor(c), c.Param("cc"), in))
}

func (s *Server) communityPause(c *gin.Context) {
	var in struct {
		On bool `json:"on"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true, "paused": in.On}, s.App.SetCommunityPause(c, adminActor(c), in.On))
}

func (s *Server) cleanSame(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Rule int `json:"rule"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	n, err := s.App.CleanSame(c, adminActor(c), id, in.Rule)
	reply(c, gin.H{"removed": n}, err)
}

func (s *Server) pausePlazaStore(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.PausePlazaIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PausePlazaStore(c, adminActor(c), id, in))
}

func (s *Server) liftPlazaPause(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.LiftPlazaPause(c, adminActor(c), id))
}
