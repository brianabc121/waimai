package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Parcels made quicker (提效, 快递集运第四批, docs/PARCEL_DESIGN.md §19): the
// Excel imports of a partner warehouse's records and of an upstream line's
// batch steps, read first (apply=0) and then applied (apply=1), and their
// empty sheets.

func (s *Server) parcelToolRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid/parcel"
	auth.GET(b+"/import/:kind/template", s.withBranch(pParcelRead, func(c *gin.Context, bid int64) {
		out, err := app.ParcelImportTemplate(c.Param("kind"))
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="parcel-`+c.Param("kind")+`.xlsx"`)
		c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", out)
	}))
	auth.POST(b+"/import/inbound", s.withBranch(pParcelIn, func(c *gin.Context, bid int64) {
		body, ok := readImportFile(c)
		if !ok {
			return
		}
		out, err := s.App.ImportInbound(c, bid, parcelScope(c, bid), queryInt(c, "warehouse_id"), body, c.Query("apply") == "1",
			staffActor(c))
		reply(c, out, err)
	}))
	auth.POST(b+"/import/steps", s.withBranch(pParcelBatch, func(c *gin.Context, bid int64) {
		body, ok := readImportFile(c)
		if !ok {
			return
		}
		out, err := s.App.ImportBatchSteps(c, bid, body, c.Query("apply") == "1", staffActor(c))
		reply(c, out, err)
	}))
}

// ---- 合作仓账号: one warehouse, one point, the marks only ----

// parcelScope is how much of the store the signed-in person works with
// (app.ParcelScope): the whole of it unless their role is staff.
func parcelScope(c *gin.Context, bid int64) app.ParcelScope {
	return currentUser(c).ParcelScope(bid)
}

// scopedID reads a parameter as one parcel, shipment, box or photo the
// person may work on.
func (s *Server) scopedID(c *gin.Context, bid int64, param, kind string) (int64, bool) {
	id, ok := idParam(c, param)
	if !ok {
		return 0, false
	}
	if err := s.App.ParcelInScope(c, bid, parcelScope(c, bid), kind, id); err != nil {
		fail(c, err)
		return 0, false
	}
	return id, true
}

// boxScoped checks a scanned box label the same way.
func (s *Server) boxScoped(c *gin.Context, bid int64, code string) bool {
	if err := s.App.BoxInScope(c, bid, parcelScope(c, bid), code); err != nil {
		fail(c, err)
		return false
	}
	return true
}

// replyShipment answers a shipment, without its customer for a partner.
func replyShipment(c *gin.Context, bid int64, o *app.Order, err error) {
	if err == nil {
		parcelScope(c, bid).MaskOrder(o)
		// a claim's photos are for who handles claims (review R17)
		if o.Parcel != nil && o.Parcel.Claim != nil && permError(c, bid, pParcelClaims) != nil {
			o.Parcel.Claim.Photos = []app.ParcelPhotoRef{}
		}
	}
	reply(c, o, err)
}

// replyParcel answers a parcel the same way.
func replyParcel(c *gin.Context, bid int64, p *app.ParcelView, err error) {
	if err == nil {
		parcelScope(c, bid).MaskParcel(p)
	}
	reply(c, p, err)
}

// replyBatch answers a batch the same way.
func replyBatch(c *gin.Context, bid int64, b *app.ParcelBatch, err error) {
	if err == nil {
		parcelScope(c, bid).MaskBatch(b)
	}
	reply(c, b, err)
}
