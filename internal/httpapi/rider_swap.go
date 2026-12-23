package httpapi

import (
	"strconv"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// 配送途中换骑手 (docs/RIDER_SWAP_DESIGN.md §7): the rider tells a
// breakdown, the desk sends another, the new rider takes the bags over.
// Every write takes an Idempotency-Key; the desk's need 处理订单.

// riderTrouble is the rider's "车坏了 / 出事故" (§4.1).
func (s *Server) riderTrouble(c *gin.Context) {
	var in app.TroubleInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.ReportTrouble(c, currentUser(c).ID, c.GetHeader("Idempotency-Key"), in)
	reply(c, out, err)
}

// riderTroubleFixed is the rider's "修好了" (§4.1, §4.5).
func (s *Server) riderTroubleFixed(c *gin.Context) {
	out, err := s.App.TroubleFixed(c, currentUser(c).ID, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

// riderTakeSwap is the new rider taking one bag over with the last 3
// digits of its ticket (§4.4).
func (s *Server) riderTakeSwap(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TakeInput
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := s.App.TakeSwap(c, id, currentUser(c).ID, in)
	if err == nil {
		err = s.App.ForRider(c, o)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, riderView(o))
}

// riderMissedSwap is the new rider saying they did not get a bag, or
// cannot find the rider (§4.4).
func (s *Server) riderMissedSwap(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Why string `json:"why"`
	}
	if !bind(c, &in) {
		return
	}
	// the bag is not theirs: the answer is not the order (review 21f1e0c
	// B31+B32-1, B37-7)
	reply(c, gin.H{"ok": true}, s.App.MissedSwap(c, id, currentUser(c).ID, in.Why))
}

// staffTrouble is the store telling a breakdown for its rider (§4.2).
func (s *Server) staffTrouble(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in app.TroubleInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.StaffTrouble(c, bid, rid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	reply(c, out, err)
}

// staffTroubleFixed is the desk's "车修好了" for its rider (§4.7).
func (s *Server) staffTroubleFixed(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	out, err := s.App.StaffTroubleFixed(c, bid, rid, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, out, err)
}

// swapOptions is who can come for the rider's orders and when they would
// be there (§4.3); meet_lat and meet_lng move the meeting point.
func (s *Server) swapOptions(c *gin.Context) {
	bid, ok := branchScope(c, pDispatch)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var meet *app.LatLng
	if la, lo := c.Query("meet_lat"), c.Query("meet_lng"); la != "" && lo != "" {
		lat, err1 := strconv.ParseFloat(la, 64)
		lng, err2 := strconv.ParseFloat(lo, 64)
		// latLngOK: "NaN" is a number to ParseFloat and passes every
		// comparison, and the answer with it in could not be written (200
		// and nothing; review 21f1e0c B31+B32-6)
		if err1 != nil || err2 != nil || !latLngOK(lat, lng) {
			fail(c, app.ErrValidation("invalid meeting point"))
			return
		}
		meet = &app.LatLng{lat, lng}
	}
	out, err := s.App.SwapOptions(c, bid, rid, meet)
	reply(c, out, err)
}

// arrangeSwap is the desk's "确认换骑手" (§4.3).
func (s *Server) arrangeSwap(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in app.SwapArrange
	if !bind(c, &in) {
		return
	}
	out, err := s.App.ArrangeSwap(c, bid, rid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	reply(c, out, err)
}

// swapScope is the store of a change of rider, the person allowed to
// handle its orders there.
func (s *Server) swapScope(c *gin.Context) (int64, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return 0, false
	}
	bid, err := s.App.SwapBranch(c, id)
	if err != nil {
		fail(c, err)
		return 0, false
	}
	if !allowed(c, bid, pDispatchAct) {
		return 0, false
	}
	return id, true
}

// staffTakeSwap is the store taking a bag over for the new rider, who read
// its digits on the phone (§4.4).
func (s *Server) staffTakeSwap(c *gin.Context) {
	id, ok := s.swapScope(c)
	if !ok {
		return
	}
	var in app.TakeInput
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := s.App.StaffTakeSwap(c, id, in, staffActor(c))
	reply(c, o, err)
}

// cancelSwap is the desk calling a change of rider off (§4.10).
func (s *Server) cancelSwap(c *gin.Context) {
	id, ok := s.swapScope(c)
	if !ok {
		return
	}
	out, err := s.App.CancelSwap(c, id, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, out, err)
}
