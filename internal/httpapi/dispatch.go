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
	b, err := s.App.Dispatch(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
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

// dispatchSettings sets the most orders a trip holds before the desk warns
// and what each level of busy adds (the owner's, Q6, Q14); either or both.
func (s *Server) dispatchSettings(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in struct {
		TripMax     *int  `json:"trip_max"`
		BusyMinutes []int `json:"busy_minutes"`
	}
	if !bind(c, &in) {
		return
	}
	if in.TripMax == nil && in.BusyMinutes == nil {
		fail(c, app.ErrValidation("say trip_max or busy_minutes"))
		return
	}
	if in.TripMax != nil {
		if err := s.App.SetTripMax(c, bid, *in.TripMax, staffActor(c)); err != nil {
			fail(c, err)
			return
		}
	}
	if in.BusyMinutes != nil {
		if err := s.App.SetBusyMinutes(c, bid, in.BusyMinutes, staffActor(c)); err != nil {
			fail(c, err)
			return
		}
	}
	c.JSON(200, gin.H{"trip_max": in.TripMax, "busy_minutes": in.BusyMinutes})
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

// courierHand sends a packed order with an outside courier (PS5).
func (s *Server) courierHand(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in app.CourierInput
	if !bind(c, &in) {
		return
	}
	o, err := s.App.HandToCourier(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// courierDone: the courier delivered it (PS6).
func (s *Server) courierDone(c *gin.Context) {
	s.orderCmd(c, pDispatchAct, func(id int64, _ orderCommand) (*app.Order, error) {
		return s.App.CourierDone(c, id, staffActor(c))
	})
}

// courierCancel: the courier did not take it, or brought it back (PS6).
func (s *Server) courierCancel(c *gin.Context) {
	id, ok := s.orderScope(c, pDispatchAct)
	if !ok {
		return
	}
	var in struct {
		Fee  *int64 `json:"fee"`
		Note string `json:"note"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := s.App.CourierCancel(c, id, in.Fee, in.Note, staffActor(c))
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
		return s.App.StaffFail(c, id, in.Reason, staffActor(c))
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
	out, err := s.App.HandIn(c, bid, rid, c.GetHeader("Idempotency-Key"), *in.Returned, staffActor(c))
	reply(c, out, err)
}
