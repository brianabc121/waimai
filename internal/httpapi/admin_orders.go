package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's 订单查询 page (docs/ORDER_NO_DESIGN.md §6.3, Q10): find an
// order by its number over the platform and read it; the customer's
// contacts whole only once the platform said why (查看记录).
func (s *Server) adminOrderRoutes(admin *gin.RouterGroup) {
	admin.GET("/orders", s.adminFindOrders)
	admin.GET("/orders/:id", s.adminOrder)
	admin.GET("/orders/:id/contacts", s.looks(app.ViewOrder), s.adminOrderContacts)
}

func (s *Server) adminFindOrders(c *gin.Context) {
	l, err := s.App.AdminFindOrders(c, app.AdminOrderFind{Q: c.Query("q"), Date: c.Query("date"), Store: c.Query("store"),
		Phone: c.Query("phone")})
	reply(c, gin.H{"orders": l}, err)
}

func (s *Server) adminOrder(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	o, err := s.App.AdminOrder(c, id)
	reply(c, o, err)
}

func (s *Server) adminOrderContacts(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.AdminOrderContactsOf(c, id)
	reply(c, v, err)
}
