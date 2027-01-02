package httpapi

import "github.com/gin-gonic/gin"

// orderUnreadMost is how many orders a page asks about at once: 历史 has 100
// of each kind.
const orderUnreadMost = 500

// ordersUnread is the unread messages of the customers of some orders, ?ids=,
// for the 全部订单 page (app.OrderUnread): for who may answer customers.
func (s *Server) ordersUnread(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if ids, ok := numbersParam(c, "ids", orderUnreadMost); ok {
		out, err := s.App.OrderUnread(c, bid, ids, myBrands(c, bid))
		reply(c, gin.H{"unread": out}, err)
	}
}
