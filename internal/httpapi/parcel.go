package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Parcels (集运, docs/PARCEL_DESIGN.md): the customer's side under a store
// (join, the warehouse address and mark, forecasts, the parcels, unclaimed
// parcels, asking to pack) and under the order's link (the quote, paying,
// another line, a new quote, cancelling); the store's side under its branch
// (settings, warehouses, lines, extras, points, the inbound desk, packing,
// shipments, batches, arrivals and pickup).

// Two more words that are not permissions: whoever holds the warehouse post
// or the pickup point post in the store (docs/PARCEL_DESIGN.md §5.9).
const (
	needWarehouse = "warehouse"
	needPoint     = "pickup_point"
)

var (
	pParcelIn     = need(app.PermParcelInbound, needWarehouse)
	pParcelPack   = need(app.PermParcelPack, needWarehouse)
	pParcelLoad   = need(app.PermParcelBatch, needWarehouse)
	pParcelBatch  = need(app.PermParcelBatch)
	pParcelPickup = need(app.PermParcelPickup, needPoint)
	pParcelLines  = need(app.PermParcelLines)
	// Money is the back office's, never a post's: marking a quote paid or
	// to be paid when the boxes come, checking a transfer, cancelling a
	// shipment (which pays back what was paid) (docs/SECURITY_REVIEW_NEW_MODULES.md R13)
	pParcelPay    = need(app.PermParcelPickup)
	pParcelCancel = need(app.PermParcelPack)
	// pParcelRead is whoever works with parcels in any way
	pParcelRead = need(app.PermParcelInbound, app.PermParcelPack, app.PermParcelPickup, app.PermParcelBatch,
		app.PermParcelLines, needWarehouse, needPoint)
)

func (s *Server) parcelRoutes(api, auth *gin.RouterGroup) {
	// ---- the customer ----
	st := "/stores/:slug/parcel"
	api.GET(st, s.parcelStore)
	api.POST(st+"/join", s.limit(s.publicWrites), s.parcelJoin)
	api.GET(st+"/mine", s.parcelMine)
	api.POST(st+"/forecast", s.limit(s.publicWrites), s.parcelForecast)
	api.PUT(st+"/parcels/:pid", s.limit(s.publicWrites), s.parcelEdit)
	api.DELETE(st+"/parcels/:pid", s.limit(s.publicWrites), s.parcelDelete)
	api.GET(st+"/unknown", s.parcelUnknown)
	api.POST(st+"/unknown/:pid/claim", s.limit(s.publicWrites), s.parcelClaim)
	api.POST(st+"/estimate", s.limit(s.publicWrites), s.parcelEstimate)
	// the store's page: its lines priced for a parcel the customer describes
	api.GET(st+"/quote", s.limit(s.publicWrites), s.parcelQuote)
	api.POST(st+"/request", s.limit(s.publicWrites), s.parcelRequest)
	api.GET("/me/parcel-stores", s.myParcelStores)
	api.GET("/me/parcel-photos/:id", s.myParcelPhoto)
	o := "/customer/orders/:token/parcel"
	api.POST(o+"/pay-preview", s.limit(s.publicWrites), s.parcelPayPreview)
	api.POST(o+"/pay", s.limit(s.publicWrites), s.parcelPay)
	api.POST(o+"/line", s.limit(s.publicWrites), s.parcelCustomerLine)
	api.POST(o+"/requote", s.limit(s.publicWrites), s.parcelCustomerRequote)
	api.POST(o+"/cancel", s.limit(s.publicWrites), s.parcelCustomerCancel)

	// ---- the store ----
	b := "/merchant/branches/:bid/parcel"
	// settings, warehouses, lines, extras, points
	auth.GET(b+"/settings", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelSettingsOf(c, bid)
		reply(c, out, err)
	}))
	auth.PUT(b+"/settings", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelSettings
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveParcelSettings(c, bid, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.GET(b+"/warehouses", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelWarehouses(c, bid)
		reply(c, gin.H{"warehouses": out}, err)
	}))
	// the warehouses are the merchant's, for all its stores: its owners change them (review R19)
	auth.POST(b+"/warehouses", s.withBranch(pOwner, func(c *gin.Context, bid int64) {
		var in app.ParcelWarehouse
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveParcelWarehouse(c, bid, 0, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.PUT(b+"/warehouses/:id", s.withBranch(pOwner, func(c *gin.Context, bid int64) {
		var in app.ParcelWarehouse
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.SaveParcelWarehouse(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.GET(b+"/lines", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelLines(c, bid)
		reply(c, gin.H{"lines": out}, err)
	}))
	auth.POST(b+"/lines", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelLine
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveParcelLine(c, bid, 0, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.PUT(b+"/lines/:id", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelLine
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.SaveParcelLine(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/trial", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		var in struct {
			Plan  pricing.LinePlan `json:"plan"`
			Boxes []pricing.Box    `json:"boxes"`
		}
		if !bind(c, &in) {
			return
		}
		out, err := s.App.TrialFreight(in.Plan, in.Boxes)
		reply(c, out, err)
	}))
	auth.GET(b+"/extras", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelExtras(c, bid)
		reply(c, gin.H{"extras": out}, err)
	}))
	auth.POST(b+"/extras", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelExtra
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveParcelExtra(c, bid, 0, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.PUT(b+"/extras/:id", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelExtra
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.SaveParcelExtra(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.GET(b+"/points", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelPoints(c, bid)
		reply(c, gin.H{"points": out}, err)
	}))
	auth.POST(b+"/points", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelPoint
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveParcelPoint(c, bid, 0, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.PUT(b+"/points/:id", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in app.ParcelPoint
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.SaveParcelPoint(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.PUT(b+"/members/:mid/level", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in struct {
			Level int `json:"level"`
		}
		if mid, ok := idParam(c, "mid"); ok && bind(c, &in) {
			reply(c, gin.H{"ok": true}, s.App.SetParcelLevel(c, bid, mid, in.Level, staffActor(c)))
		}
	}))
	auth.PUT(b+"/members/:mid/cod", s.withBranch(pParcelLines, func(c *gin.Context, bid int64) {
		var in struct {
			On bool `json:"on"`
		}
		if mid, ok := idParam(c, "mid"); ok && bind(c, &in) {
			reply(c, gin.H{"ok": true}, s.App.SetParcelCOD(c, bid, mid, in.On, staffActor(c)))
		}
	}))

	// the inbound desk (§5.3)
	auth.GET(b+"/inbound", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		out, err := s.App.FindInboundAs(c, bid, parcelScope(c, bid), c.Query("tracking"))
		reply(c, out, err)
	}))
	auth.GET(b+"/marks", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.MarkHints(c, bid, c.Query("q"))
		parcelScope(c, bid).MaskMarks(out)
		reply(c, gin.H{"marks": out}, err)
	}))
	auth.POST(b+"/inbound", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		var in app.InboundInput
		if !bind(c, &in) {
			return
		}
		in.Keep = parcelScope(c, bid).WarehouseIDs
		out, err := s.App.TakeIn(c, bid, in, staffActor(c))
		replyParcel(c, bid, out, err)
	}))
	auth.GET(b+"/parcels", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.DeskParcels(c, bid, app.DeskFilter{View: c.Query("view"), Q: c.Query("q"), Scope: parcelScope(c, bid)})
		reply(c, gin.H{"parcels": out}, err)
	}))
	auth.POST(b+"/parcels/:pid/give", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		var in struct {
			Mark string `json:"mark"`
		}
		if pid, ok := s.scopedID(c, bid, "pid", "parcel"); ok && bind(c, &in) {
			out, err := s.App.GiveParcel(c, bid, pid, in.Mark, staffActor(c))
			replyParcel(c, bid, out, err)
		}
	}))
	auth.POST(b+"/parcels/:pid/problem", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		var in struct {
			Problem string `json:"problem"`
			Note    string `json:"note"`
		}
		if pid, ok := s.scopedID(c, bid, "pid", "parcel"); ok && bind(c, &in) {
			out, err := s.App.SetParcelProblem(c, bid, pid, in.Problem, in.Note, staffActor(c))
			replyParcel(c, bid, out, err)
		}
	}))
	auth.POST(b+"/parcels/:pid/photos", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		pid, ok := s.scopedID(c, bid, "pid", "parcel")
		if !ok {
			return
		}
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		out, err := s.App.AddParcelPhoto(c, bid, pid, c.Query("kind"), up)
		replyParcel(c, bid, out, err)
	}))
	// reading an unclaimed parcel's label (AI 读面单, §20): a new photo, or
	// the last one again (?again=1)
	auth.POST(b+"/parcels/:pid/label", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		pid, ok := s.scopedID(c, bid, "pid", "parcel")
		if !ok {
			return
		}
		var up *app.Upload
		if c.Query("again") != "1" {
			u, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
			if !ok {
				return
			}
			up = &u
		}
		out, err := s.App.ReadParcelLabel(c, bid, pid, parcelScope(c, bid), up, staffActor(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/boxes/:id/photos", s.withBranch(pParcelPack, func(c *gin.Context, bid int64) {
		id, ok := s.scopedID(c, bid, "id", "box")
		if !ok {
			return
		}
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.AddBoxPhoto(c, bid, id, up))
	}))
	auth.GET(b+"/photos/:id", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		if id, ok := s.scopedID(c, bid, "id", "photo"); ok {
			// a claim's photos are for who handles claims (review R17)
			claim, err := s.App.ParcelPhotoOfClaim(c, bid, id)
			if err != nil {
				fail(c, err)
				return
			}
			if claim && !allowed(c, bid, pParcelClaims) {
				return
			}
			f, err := s.App.StoreParcelPhoto(c, bid, id)
			sendFile(c, f, err, "private, max-age=300", "private, no-store")
		}
	}))

	// shipments (§5.4–§5.5)
	auth.GET(b+"/shipments", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelOrdersAs(c, bid, parcelScope(c, bid), c.Query("view"), c.Query("q"))
		reply(c, gin.H{"orders": out}, err)
	}))
	auth.GET(b+"/shipments/:id", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok {
			out, err := s.App.ParcelOrderOf(c, bid, id)
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/members/:mid/request", s.withBranch(pParcelPack, func(c *gin.Context, bid int64) {
		var in app.PackRequest
		if mid, ok := idParam(c, "mid"); ok && bind(c, &in) {
			// a partner does not ask on a customer's behalf (the answer
			// holds the customer's own link to the shipment)
			sc := parcelScope(c, bid)
			if sc.Partner {
				fail(c, errForbidden)
				return
			}
			for _, pid := range in.ParcelIDs {
				if err := s.App.ParcelInScope(c, bid, sc, "parcel", pid); err != nil {
					fail(c, err)
					return
				}
			}
			out, err := s.App.StaffRequestPacking(c, bid, mid, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/pack", s.withBranch(pParcelPack, func(c *gin.Context, bid int64) {
		var in app.PackInput
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok && bind(c, &in) {
			out, err := s.App.PackShipment(c, bid, id, in, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/line", s.withBranch(pParcelPack, func(c *gin.Context, bid int64) {
		var in struct {
			LineID int64 `json:"line_id"`
		}
		if id, ok := s.parcelOf(c, bid); ok && bind(c, &in) {
			out, err := s.App.ChangeLine(c, id, in.LineID, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/requote", s.withBranch(pParcelPack, func(c *gin.Context, bid int64) {
		if id, ok := s.parcelOf(c, bid); ok {
			out, err := s.App.Requote(c, id, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/cancel", s.withBranch(pParcelCancel, func(c *gin.Context, bid int64) {
		var in struct {
			Reason string `json:"reason"`
		}
		if id, ok := s.parcelOf(c, bid); ok && bind(c, &in) {
			out, err := s.App.CancelShipment(c, id, in.Reason, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/confirm-pay", s.withBranch(pParcelPay, func(c *gin.Context, bid int64) {
		var in struct {
			OK bool `json:"ok"`
		}
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok && bind(c, &in) {
			out, err := s.App.ConfirmParcelPay(c, bid, id, in.OK, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/pay", s.withBranch(pParcelPay, func(c *gin.Context, bid int64) {
		var in app.ParcelStaffPay
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok && bind(c, &in) {
			out, err := s.App.RecordParcelPay(c, bid, id, in, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/step", s.withBranch(pParcelBatch, func(c *gin.Context, bid int64) {
		var in app.StepInput
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.ShipmentStep(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/courier", s.withBranch(pParcelPickup, func(c *gin.Context, bid int64) {
		var in app.LastMileInput
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok && bind(c, &in) {
			out, err := s.App.SendByCourier(c, bid, id, in, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
	auth.POST(b+"/shipments/:id/delivered", s.withBranch(pParcelPickup, func(c *gin.Context, bid int64) {
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok {
			out, err := s.App.CourierDelivered(c, bid, id, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))

	// batches (§5.6)
	auth.GET(b+"/batches", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := s.App.ParcelBatches(c, bid, c.Query("status"))
		reply(c, gin.H{"batches": out}, err)
	}))
	auth.GET(b+"/batches/:id", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			out, err := s.App.ParcelBatchOf(c, bid, id)
			replyBatch(c, bid, out, err)
		}
	}))
	auth.POST(b+"/batches", s.withBranch(pParcelBatch, func(c *gin.Context, bid int64) {
		var in app.ShipBatchInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.CreateBatch(c, bid, in, staffActor(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/batches/:id/load", s.withBranch(pParcelLoad, func(c *gin.Context, bid int64) {
		var in struct {
			Code string `json:"code"`
		}
		if id, ok := idParam(c, "id"); ok && bind(c, &in) && s.boxScoped(c, bid, in.Code) {
			out, err := s.App.LoadBox(c, bid, id, in.Code, staffActor(c))
			replyBatch(c, bid, out, err)
		}
	}))
	auth.POST(b+"/batches/:id/unload", s.withBranch(pParcelLoad, func(c *gin.Context, bid int64) {
		var in struct {
			OrderID int64 `json:"order_id"`
		}
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			if err := s.App.ParcelInScope(c, bid, parcelScope(c, bid), "shipment", in.OrderID); err != nil {
				fail(c, err)
				return
			}
			out, err := s.App.UnloadShipment(c, bid, id, in.OrderID, staffActor(c))
			replyBatch(c, bid, out, err)
		}
	}))
	auth.POST(b+"/batches/:id/depart", s.withBranch(pParcelBatch, func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			out, err := s.App.DepartBatch(c, bid, id, staffActor(c))
			reply(c, out, err)
		}
	}))
	auth.POST(b+"/batches/:id/step", s.withBranch(pParcelBatch, func(c *gin.Context, bid int64) {
		var in app.StepInput
		if id, ok := idParam(c, "id"); ok && bind(c, &in) {
			out, err := s.App.BatchStep(c, bid, id, in, staffActor(c))
			reply(c, out, err)
		}
	}))

	// arrivals and pickup (§5.6, §5.9)
	auth.POST(b+"/arrive", s.withBranch(pParcelPickup, func(c *gin.Context, bid int64) {
		var in app.ArriveInput
		if !bind(c, &in) || !s.boxScoped(c, bid, in.Code) {
			return
		}
		out, err := s.App.ArriveBox(c, bid, in, staffActor(c))
		replyShipment(c, bid, out, err)
	}))
	auth.GET(b+"/pickup", s.withBranch(pParcelPickup, func(c *gin.Context, bid int64) {
		out, err := s.App.FindPickupAs(c, bid, parcelScope(c, bid), c.Query("code"))
		replyShipment(c, bid, out, err)
	}))
	auth.POST(b+"/shipments/:id/hand-over", s.withBranch(pParcelPickup, func(c *gin.Context, bid int64) {
		var in app.HandOverInput
		if !bind(c, &in) {
			return
		}
		// a discount, a round-off or a set amount on what is paid at the counter
		// needs what it needs at any checkout: the permission, or a manager's
		// approval code. Handing over alone let a pickup point's account set a
		// collect shipment to any amount, 0 too (review 5b80f72 B31-1).
		if in.Adjust != nil && (in.Adjust.PercentBP != 0 || in.Adjust.Mode != "") && !s.discountOK(c, bid) {
			return
		}
		if id, ok := s.scopedID(c, bid, "id", "shipment"); ok {
			out, err := s.App.HandOver(c, bid, id, in, staffActor(c))
			replyShipment(c, bid, out, err)
		}
	}))
}

// parcelOf reads :id as a shipment of the branch.
func (s *Server) parcelOf(c *gin.Context, bid int64) (int64, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return 0, false
	}
	if _, err := s.App.ParcelOrderOf(c, bid, id); err != nil {
		fail(c, err)
		return 0, false
	}
	if err := s.App.ParcelInScope(c, bid, parcelScope(c, bid), "shipment", id); err != nil {
		fail(c, err)
		return 0, false
	}
	return id, true
}

// ---- the customer's side ----

// parcelSlug checks the store's own site and reads the signed-in number
// (optional: "" when signed out).
func (s *Server) parcelSlug(c *gin.Context) (string, bool) {
	slug := c.Param("slug")
	if _, ok := s.siteFor(c, slug); !ok {
		return "", false
	}
	return slug, true
}

// parcelSignedIn is parcelSlug for what needs a signed-in customer.
func (s *Server) parcelSignedIn(c *gin.Context) (string, string, bool) {
	slug, ok := s.parcelSlug(c)
	if !ok {
		return "", "", false
	}
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return "", "", false
	}
	return slug, phone, true
}

func (s *Server) parcelStore(c *gin.Context) {
	slug, ok := s.parcelSlug(c)
	if !ok {
		return
	}
	phone, _ := s.customerPhone(c)
	out, err := s.App.ParcelStore(c, slug, c.Query("try"), phone)
	reply(c, out, err)
}

func (s *Server) parcelJoin(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
	}
	if !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		out, err := s.App.JoinParcel(c, slug, c.Query("try"), phone, in.Name)
		reply(c, out, err)
	}
}

func (s *Server) parcelMine(c *gin.Context) {
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		out, err := s.App.MyParcels(c, slug, c.Query("try"), phone)
		reply(c, out, err)
	}
}

func (s *Server) parcelForecast(c *gin.Context) {
	var in struct {
		Parcels []app.ForecastInput `json:"parcels"`
	}
	if !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		out, err := s.App.Forecast(c, slug, c.Query("try"), phone, in.Parcels)
		reply(c, gin.H{"parcels": out}, err)
	}
}

func (s *Server) parcelEdit(c *gin.Context) {
	var in app.ForecastInput
	pid, ok := idParam(c, "pid")
	if !ok || !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		out, err := s.App.EditMyParcel(c, slug, c.Query("try"), phone, pid, in)
		reply(c, out, err)
	}
}

func (s *Server) parcelDelete(c *gin.Context) {
	pid, ok := idParam(c, "pid")
	if !ok {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteForecast(c, slug, c.Query("try"), phone, pid))
	}
}

func (s *Server) parcelUnknown(c *gin.Context) {
	if slug, ok := s.parcelSlug(c); ok {
		out, err := s.App.UnknownParcels(c, slug, c.Query("try"))
		reply(c, gin.H{"parcels": out}, err)
	}
}

// parcelClaim: the tracking number in ?tracking=, and a screenshot of the
// order as the body (or ?upload=), which may be left out.
func (s *Server) parcelClaim(c *gin.Context) {
	pid, ok := idParam(c, "pid")
	if !ok {
		return
	}
	slug, phone, ok := s.parcelSignedIn(c)
	if !ok {
		return
	}
	var photo *app.Upload
	if c.Query("upload") != "" || c.Request.ContentLength != 0 { // -1: sent in chunks (B31-9)
		cu, ok := s.me(c)
		if !ok {
			return
		}
		up, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		photo = &up
	}
	reply(c, gin.H{"ok": true}, s.App.ClaimParcel(c, slug, c.Query("try"), phone, pid, c.Query("tracking"), photo))
}

func (s *Server) parcelEstimate(c *gin.Context) {
	var in struct {
		ParcelIDs []int64 `json:"parcel_ids"`
	}
	if !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		out, err := s.App.EstimateParcels(c, slug, c.Query("try"), phone, in.ParcelIDs)
		reply(c, gin.H{"lines": out}, err)
	}
}

func (s *Server) parcelRequest(c *gin.Context) {
	var in app.PackRequest
	if !bind(c, &in) {
		return
	}
	if slug, phone, ok := s.parcelSignedIn(c); ok {
		in.Lang = reqLang(c)
		// the store's own note and where the order came from are the
		// store's to write when it asks for a customer: sent by the
		// customer, the note read to the staff as one of their own
		// (review 5b80f72 B31-3)
		in.StaffNote, in.Source = "", ""
		// where it is asked for, as the server sees it (the platform's fee, FW1)
		site, ok := s.site(c)
		if !ok {
			return
		}
		in.OwnSite = site.OwnSite()
		out, err := s.App.RequestPacking(c, slug, c.Query("try"), phone, c.GetHeader("Idempotency-Key"), in)
		reply(c, out.ForCustomer(), err) // its order number, not our running number (docs/ORDER_NO_DESIGN.md §5.2)
	}
}

func (s *Server) myParcelStores(c *gin.Context) {
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.MyParcelStores(c, phone)
	reply(c, gin.H{"stores": out}, err)
}

func (s *Server) myParcelPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	f, err := s.App.CustomerParcelPhoto(c, phone, id)
	sendFile(c, f, err, "private, max-age=300", "private, no-store")
}

// parcelToken is the parcel order behind :token, for its own customer.
func (s *Server) parcelToken(c *gin.Context) (int64, string, bool) {
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return 0, "", false
	}
	id, err := s.App.ParcelOrderByToken(c, c.Param("token"), phone)
	if err != nil {
		fail(c, err)
		return 0, "", false
	}
	return id, phone, true
}

// parcelPage answers with the order's page after an action on it.
func (s *Server) parcelPage(c *gin.Context, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	o, err := s.App.OrderByToken(c, c.Param("token"))
	s.customerPage(c, o, err)
}

func (s *Server) parcelPayPreview(c *gin.Context) {
	var in struct {
		CouponIDs []int64 `json:"coupon_ids"`
	}
	if !bind(c, &in) {
		return
	}
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.PreviewParcelPay(c, c.Param("token"), phone, in.CouponIDs)
	reply(c, out, err)
}

func (s *Server) parcelPay(c *gin.Context) {
	var in app.ParcelPayInput
	if !bind(c, &in) {
		return
	}
	phone, err := s.customerPhone(c)
	if err != nil {
		fail(c, err)
		return
	}
	_, err = s.App.PayParcel(c, c.Param("token"), phone, in)
	s.parcelPage(c, err)
}

func (s *Server) parcelCustomerLine(c *gin.Context) {
	var in struct {
		LineID int64 `json:"line_id"`
	}
	if !bind(c, &in) {
		return
	}
	if id, _, ok := s.parcelToken(c); ok {
		_, err := s.App.ChangeLine(c, id, in.LineID, app.Actor{Type: "customer"})
		s.parcelPage(c, err)
	}
}

func (s *Server) parcelCustomerRequote(c *gin.Context) {
	if id, _, ok := s.parcelToken(c); ok {
		_, err := s.App.Requote(c, id, app.Actor{Type: "customer"})
		s.parcelPage(c, err)
	}
}

func (s *Server) parcelCustomerCancel(c *gin.Context) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	if id, _, ok := s.parcelToken(c); ok {
		_, err := s.App.CancelShipment(c, id, in.Reason, app.Actor{Type: "customer"})
		s.parcelPage(c, err)
	}
}
