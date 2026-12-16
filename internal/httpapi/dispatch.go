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

func (s *Server) dispatchSettings(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in struct {
		TripMax int `json:"trip_max"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SetTripMax(c, bid, in.TripMax, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"trip_max": in.TripMax})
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
