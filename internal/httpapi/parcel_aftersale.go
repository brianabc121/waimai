package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Parcels after sale (售后风控, docs/PARCEL_DESIGN.md §4.9, §6.3, §8.4, §18):
// the customer deciding a problem parcel, asking to send one back to its
// seller and asking for a claim; the store's claims, returns and a
// receiver's ID; the platform's watch of its parcel stores.

// pParcelClaims is who decides claims: money leaves the store.
var pParcelClaims = need(app.PermParcelClaims)

func (s *Server) parcelAftersaleRoutes(api, auth, admin *gin.RouterGroup) {
	// ---- the customer ----
	st := "/stores/:slug/parcel"
	api.POST(st+"/parcels/:pid/decide", s.limit(s.publicWrites), s.parcelDecide)
	api.POST(st+"/return", s.limit(s.publicWrites), s.parcelReturn)
	o := "/customer/orders/:token/parcel"
	api.POST(o+"/claims", s.limit(s.publicWrites), s.parcelFileClaim)
	api.POST(o+"/claims/:cid/withdraw", s.limit(s.publicWrites), s.parcelWithdrawClaim)
	api.POST(o+"/claims/:cid/photos", s.limit(s.publicWrites), s.parcelClaimPhoto)

	// ---- the store ----
	b := "/merchant/branches/:bid/parcel"
	auth.GET(b+"/claims", s.withBranch(pParcelClaims, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelClaims(c, bid, c.Query("status"))
		reply(c, gin.H{"claims": out}, err)
	}))
	auth.POST(b+"/shipments/:id/claims", s.withBranch(pParcelClaims, func(c *gin.Context, bid int64) {
		var in app.ClaimInput
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.StaffFileClaim(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/claims/:id/decide", s.withBranch(pParcelClaims, func(c *gin.Context, bid int64) {
		var in app.ClaimDecision
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			in.IdemKey = c.GetHeader("Idempotency-Key")
			out, err := s.App.DecideClaim(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/claims/:id/revoke", s.withBranch(pParcelClaims, func(c *gin.Context, bid int64) {
		var in app.ClaimRevoke
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			in.IdemKey = c.GetHeader("Idempotency-Key")
			out, err := s.App.RevokeClaim(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/claims/:id/photos", s.withBranch(pParcelClaims, func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.AddClaimPhoto(c, bid, id, c.Query("kind"), up))
	}))
	auth.POST(b+"/shipments/:id/returned", s.withBranch(pParcelPack, func(c *gin.Context, bid int64) {
		var in app.ReturnSent
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok && bind(c, &in) {
			out, err := s.App.MarkReturned(c, bid, id, in, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.GET(b+"/shipments/:id/receiver-id", s.withBranch(pParcelBatch, func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			c.Header("Cache-Control", "no-store")
			out, err := s.App.ReceiverIDOf(c, bid, id, parcelScope(c, bid), staffActor(c))
			reply(c, out, err)
		}
	}))

	// ---- the platform ----
	admin.GET("/parcel-watch", func(c *gin.Context) {
		out, err := s.App.ParcelWatch(c)
		reply(c, gin.H{"stores": out}, err)
	})
	admin.POST("/parcel-lines/:id/stop", func(c *gin.Context) {
		var in struct {
			Reason string `json:"reason"`
		}
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			reply(c, gin.H{"ok": true}, s.App.StopParcelLine(c, id, in.Reason, adminActor(c)))
		}
	})
}

func (s *Server) parcelDecide(c *gin.Context) {
	var in struct {
		Decision string `json:"decision"`
	}
	pid, ok := idParam(c, "pid")
	if !ok || !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		out, err := s.App.DecideProblem(c, slug, c.Query("try"), phone, pid, in.Decision)
		reply(c, out, err)
	}
}

func (s *Server) parcelReturn(c *gin.Context) {
	var in app.ReturnRequest
	if !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		in.Lang = reqLang(c)
		site, ok := s.site(c)
		if !ok {
			return
		}
		in.OwnSite = site.OwnSite() // the platform's fee goes by where it is asked for (FW1)
		out, err := s.App.RequestReturn(c, slug, c.Query("try"), phone, c.GetHeader("Idempotency-Key"), in)
		reply(c, out.ForCustomer(), err) // its order number, not our running number (docs/ORDER_NO_DESIGN.md §5.2)
	}
}

func (s *Server) parcelFileClaim(c *gin.Context) {
	var in app.ClaimInput
	if !bind(c, &in) {
		return
	}
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	_, err = s.App.FileClaim(c, c.Param("token"), phone, in)
	s.parcelPage(c, err)
}

func (s *Server) parcelWithdrawClaim(c *gin.Context) {
	cid, ok := idParam(c, "cid")
	if !ok {
		return
	}
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	s.parcelPage(c, s.App.WithdrawClaim(c, c.Param("token"), phone, cid))
}

func (s *Server) parcelClaimPhoto(c *gin.Context) {
	cid, ok := idParam(c, "cid")
	if !ok {
		return
	}
	cu, ok := s.me(c)
	if !ok {
		return
	}
	up, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	s.parcelPage(c, s.App.CustomerClaimPhoto(c, c.Param("token"), cu.Phone, cid, up))
}
