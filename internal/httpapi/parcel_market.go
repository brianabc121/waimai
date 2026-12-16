package httpapi

import (
	"math"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Choosing a forwarder (集运第二批, docs/PARCEL_DESIGN.md §4.1, §6): the
// comparison, the store's own list of what it will not send, and the
// platform's table.

func (s *Server) parcelMarketRoutes(api, auth *gin.RouterGroup) {
	// public, and each reads up to 200 stores: limited per address and kept a short while (review R18)
	api.GET("/ship", s.limit(s.heavyLimit), s.shipCompare)
	b := "/merchant/branches/:bid/parcel"
	auth.GET(b+"/rules", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		own, err := s.App.StoreParcelRules(c, bid)
		if err != nil {
			fail(c, err)
			return
		}
		set, err := s.App.ParcelRuleSetOf(c, bid)
		reply(c, gin.H{"own": own, "platform": set}, err)
	}))
	save := func(c *gin.Context, bid int64) {
		var id int64
		if c.Param("id") != "" {
			var ok bool
			if id, ok = idParam(c, "id"); !ok {
				return
			}
		}
		var in app.StoreParcelRule
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveStoreParcelRule(c, bid, id, in, staffActor(c))
		reply(c, out, err)
	}
	// the usual lines, off and without prices (§5.1)
	auth.POST(b+"/examples", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		n, err := s.App.AddParcelExamples(c, bid, staffActor(c))
		reply(c, gin.H{"added": n}, err)
	}))
	auth.POST(b+"/rules", s.withBranch(pParcelLines, save))
	auth.PUT(b+"/rules/:id", s.withBranch(pParcelLines, save))
	auth.DELETE(b+"/rules/:id", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			reply(c, gin.H{"ok": true}, s.App.DeleteStoreParcelRule(c, bid, id, staffActor(c)))
		}
	}))
}

// shipCompare answers /ship?country=PH&goods=general,battery&kg=2.5&l=40&w=30&h=20
// &lat=&lng=&sort=price&mode=air&tax=1&door=1&pickup=1.
func (s *Server) shipCompare(c *gin.Context) {
	key := c.Request.URL.RawQuery
	if v, ok := s.ships.get(key); ok {
		c.JSON(200, v)
		return
	}
	lat, lng, ok := place(c)
	if !ok {
		return
	}
	in := app.ShipQuery{Country: c.Query("country"), Sort: c.Query("sort"), Mode: c.Query("mode"),
		Tax: c.Query("tax") == "1", Door: c.Query("door") == "1", Pickup: c.Query("pickup") == "1"}
	if lat != nil {
		in.At = &app.LatLng{*lat, *lng}
	}
	for _, g := range strings.Split(c.Query("goods"), ",") {
		if g = strings.TrimSpace(g); g != "" {
			in.Goods = append(in.Goods, g)
		}
	}
	if in.WeightG, in.L, in.W, in.H, ok = parcelSize(c); !ok {
		return
	}
	out, err := s.App.ShipCompare(c, in)
	if err == nil {
		s.ships.put(key, out)
	}
	reply(c, out, err)
}

// parcelSize reads ?kg=2.5&l=40&w=30&h=20 as grams and whole centimetres
// (each side rounded up), as the comparison and a store's page take them.
func parcelSize(c *gin.Context) (weightG, l, w, h int64, ok bool) {
	num := func(k string) (float64, bool) {
		v := strings.TrimSpace(c.Query(k))
		if v == "" {
			return 0, true
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || math.IsNaN(f) || f > 1e6 {
			fail(c, app.ErrValidation("invalid "+k))
			return 0, false
		}
		return f, true
	}
	kg, ok1 := num("kg")
	if !ok1 {
		return 0, 0, 0, 0, false
	}
	lf, ok2 := num("l")
	if !ok2 {
		return 0, 0, 0, 0, false
	}
	wf, ok3 := num("w")
	if !ok3 {
		return 0, 0, 0, 0, false
	}
	hf, ok4 := num("h")
	if !ok4 {
		return 0, 0, 0, 0, false
	}
	return int64(math.Round(kg * 1000)), int64(math.Ceil(lf)), int64(math.Ceil(wf)), int64(math.Ceil(hf)), true
}

// parcelQuote answers /stores/:slug/parcel/quote?kg=3.6&l=40&w=30&h=25: the
// store's lines priced for that parcel, as the comparison prices them.
func (s *Server) parcelQuote(c *gin.Context) {
	slug, ok := s.parcelSlug(c)
	if !ok {
		return
	}
	g, l, w, h, ok := parcelSize(c)
	if !ok {
		return
	}
	out, err := s.App.QuoteParcelStore(c, slug, c.Query("try"), g, l, w, h)
	reply(c, out, err)
}

func (s *Server) parcelAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/parcel-rules", func(c *gin.Context) {
		out, err := s.App.ParcelRules(c, c.Query("country"))
		reply(c, gin.H{"rules": out}, err)
	})
	save := func(c *gin.Context) {
		var id int64
		if c.Param("id") != "" {
			var ok bool
			if id, ok = idParam(c, "id"); !ok {
				return
			}
		}
		var in app.ParcelRule
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveParcelRule(c, id, in, adminActor(c))
		reply(c, out, err)
	}
	admin.POST("/parcel-rules", save)
	admin.PUT("/parcel-rules/:id", save)
	admin.DELETE("/parcel-rules/:id", func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			reply(c, gin.H{"ok": true}, s.App.DeleteParcelRule(c, id, adminActor(c)))
		}
	})
}
