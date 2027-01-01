package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The dispatch desk (docs/DISPATCH_DESIGN.md §14): the board, giving packed
// orders to a rider, taking them back, reporting a failed delivery for the
// rider, and how many orders a trip may have.

var (
	// pDispatch reads the desk (Q1). Giving, handing over and taking back
	// are the order desk's "handle orders", wherever they are tapped (§5).
	pDispatch    = need(app.PermDeliveryDispatch)
	pDispatchAct = need(app.PermOrderHandle)
)

func (s *Server) dispatchBoard(c *gin.Context) {
	bid, ok := branchScope(c, pDispatch)
	if !ok {
		return
	}
	ids, ok := idsParam(c)
	if !ok {
		return
	}
	b, err := s.App.Dispatch(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	ridersForKey(c, b.Riders)
	if ids != nil {
		b.Only(ids)
	}
	c.JSON(200, b)
}

// dispatchDelivered is the day's deliveries done, late or not, and which
// changed rider on the way (docs/RIDER_SWAP_DESIGN.md Q12).
func (s *Server) dispatchDelivered(c *gin.Context) {
	bid, ok := branchScope(c, pDispatch)
	if !ok {
		return
	}
	l, err := s.App.DispatchDelivered(c, bid, c.Query("day"), c.Query("only"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, l)
}

func (s *Server) dispatchAssign(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in app.DispatchAssign
	if !bind(c, &in) {
		return
	}
	orders, err := s.App.BatchAssign(c, bid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"orders": orders})
}

func (s *Server) dispatchRiderQueue(c *gin.Context) {
	bid, ok := branchScope(c, pDispatch)
	if !ok || !allowed(c, bid, pDispatchAct) {
		return
	}
	var in app.RiderQueueChange
	if !bind(c, &in) {
		return
	}
	if err := s.App.SetRiderQueue(c, bid, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.Status(204)
}

// dispatchSettings sets the most orders a trip holds before the desk warns,
// what each level of busy adds (the owner's, Q6, Q14) and whether the
// ticket is checked; any of them.
func (s *Server) dispatchSettings(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in app.DispatchSettingsInput
	if !bind(c, &in) {
		return
	}
	// all checked before any is written (review 4985cb9 C-2)
	if err := s.App.SetDispatchSettings(c, bid, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"trip_max": in.TripMax, "busy_minutes": in.BusyMinutes, "handoff_check": in.HandoffCheck})
}

// dispatchBusy says how busy the store is now (Q14): who runs the desk.
func (s *Server) dispatchBusy(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in struct {
		Level *int `json:"level"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Level == nil {
		fail(c, app.ErrValidation("level is required"))
		return
	}
	out, err := s.App.SetBusy(c, bid, *in.Level, staffActor(c))
	reply(c, out, err)
}

// courierBook writes down an outside courier booked for an order, or with
// hand hands it the packed order at once (docs/COURIER_PICKUP_DESIGN.md §3,
// §10; PS5).
func (s *Server) courierBook(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in app.CourierInput
	if !bind(c, &in) {
		return
	}
	o, err := s.App.BookCourier(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// courierHand: the courier booked for the order came for it (§3.4, PS5).
func (s *Server) courierHand(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in app.CourierHandInput
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := s.App.HandCourier(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// courierEdit writes down the courier's details again ("改跑腿", §3.3).
func (s *Server) courierEdit(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in app.CourierEditInput
	if !bind(c, &in) {
		return
	}
	o, err := s.App.EditCourier(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// courierDone: the courier delivered it (PS6).
func (s *Server) courierDone(c *gin.Context) {
	s.orderCmd(c, pDispatchAct, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.CourierDone(c, id, staffActor(c), in.JobID)
	})
}

// courierFail: the courier could not deliver it and brought it back ("送失败带回",
// docs/DELIVERY_FAIL_DESIGN.md §4.5, SB1).
func (s *Server) courierFail(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in app.CourierFailInput
	if !bind(c, &in) {
		return
	}
	o, err := s.App.CourierFail(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// courierCancel: the courier did not come for it or called it off ("没来取", PS6).
func (s *Server) courierCancel(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in struct {
		Fee   *int64 `json:"fee"`
		Note  string `json:"note"`
		JobID int64  `json:"job_id"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := s.App.CourierCancel(c, id, in.Fee, in.Note, staffActor(c), in.JobID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

func (s *Server) unassignRider(c *gin.Context) {
	s.orderCmd(c, pDispatchAct, func(id int64, _ orderCommand) (*app.Order, error) {
		return s.App.UnassignRider(c, id, staffActor(c))
	})
}

func (s *Server) undoHandoff(c *gin.Context) {
	s.orderCmd(c, pDispatchAct, func(id int64, _ orderCommand) (*app.Order, error) {
		return s.App.UndoHandoff(c, id, staffActor(c))
	})
}

func (s *Server) staffFail(c *gin.Context) {
	s.orderCmd(c, pDispatchAct, func(id int64, in orderCommand) (*app.Order, error) {
		return s.App.StaffFail(c, id, app.FailInput{Code: in.Code, Reason: in.Reason}, staffActor(c))
	})
}

// riderBack confirms, for a rider back at the store, the orders they carried
// (§8, Q11, PS2): what the order desk does.
func (s *Server) riderBack(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in app.RiderBackInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RiderBack(c, bid, rid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	reply(c, out, err)
}

// riderHandIn takes in all the cash a rider holds with one tap (PS3): what
// the cash page does, so its permission.
func (s *Server) riderHandIn(c *gin.Context) {
	bid, ok := branchScope(c, pCash)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in struct {
		Returned *int64 `json:"returned"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Returned == nil {
		fail(c, app.ErrValidation("returned is required"))
		return
	}
	out, err := s.App.HandIn(c, bid, rid, c.GetHeader("Idempotency-Key"),
		app.HandInInput{Returned: *in.Returned}, staffActor(c))
	reply(c, out, err)
}

// riderFinish is a rider back at the store done in one sheet (PS10, PS11):
// the orders confirmed as riderBack does, and with what was counted the
// cash taken in as riderHandIn does, so that part needs the cash page's
// permission; without it the orders alone are confirmed (Q7).
func (s *Server) riderFinish(c *gin.Context) {
	bid, ok := branchScope(c, pDispatchAct)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in app.FinishInput
	if !bind(c, &in) {
		return
	}
	if in.Counted != nil {
		if err := permError(c, bid, pCash); err != nil {
			fail(c, err)
			return
		}
	}
	out, err := s.App.Finish(c, bid, rid, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	reply(c, out, err)
}

// riderFloatReturn writes down what of the change a rider is to hand in
// came back (LQ9).
func (s *Server) riderFloatReturn(c *gin.Context) {
	bid, ok := branchScope(c, pCash)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	// expect: the change the page showed was to come back (FLOAT_CHANGED when
	// it is another amount now)
	var in struct {
		Returned *int64 `json:"returned"`
		Expect   *int64 `json:"expect"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Returned == nil {
		fail(c, app.ErrValidation("returned is required"))
		return
	}
	out, err := s.App.ReturnFloatSeen(c, bid, rid, c.GetHeader("Idempotency-Key"), *in.Returned, in.Expect, staffActor(c))
	reply(c, out, err)
}

// settleFloat closes the gap of change that came back short (Q16): handed
// in after all, or let go.
func (s *Server) settleFloat(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	bid, err := s.App.FloatBranch(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if !allowed(c, bid, pCash) {
		return
	}
	var in struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SettleFloat(c, id, in.Action, in.Note, staffActor(c))
	reply(c, out, err)
}
