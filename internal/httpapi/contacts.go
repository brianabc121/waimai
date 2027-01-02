package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 联系人、群聊列表、陌生消息 (docs/CONTACTS_DESIGN.md; app/contacts.go,
// app/strangers.go). All of it is the signed-in customer's own.
func (s *Server) contactRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/contacts", s.contacts)
	api.PUT("/customer/contacts/:handle", w, s.setContact)
	api.DELETE("/customer/contacts/:handle", w, s.dropContact)
	api.GET("/customer/group-list", s.groupList)
	api.GET("/customer/strangers", s.strangers)
	api.POST("/customer/strangers/ignore-all", w, s.ignoreStrangers)
	api.POST("/customer/dms/:id/accept", w, s.acceptDM)
	api.POST("/customer/dms/:id/ignore", w, s.ignoreDM)
}

func (s *Server) contacts(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.Contacts(c, cu.ID)
	if err != nil {
		fail(c, err)
		return
	}
	tele, err := s.App.TelegramChats(c, app.TelegramOwner{CustomerID: cu.ID}, "contacts", nil)
	reply(c, gin.H{"contacts": list, "telegram": tele}, err)
}

func (s *Server) setContact(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var in app.ContactIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetContact(c, cu.ID, c.Param("handle"), in)
	reply(c, gin.H{"contact": out}, err)
}

func (s *Server) dropContact(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.SetContact(c, cu.ID, c.Param("handle"), app.ContactIn{On: new(bool)})
	reply(c, gin.H{"contact": out}, err)
}

func (s *Server) groupList(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.GroupList(c, cu.ID)
	reply(c, gin.H{"groups": list}, err)
}

func (s *Server) strangers(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	list, err := s.App.Strangers(c, cu.ID)
	if err != nil {
		fail(c, err)
		return
	}
	tele, err := s.App.TelegramChats(c, app.TelegramOwner{CustomerID: cu.ID}, "strangers", nil)
	reply(c, gin.H{"strangers": list, "telegram": tele}, err)
}

func (s *Server) ignoreStrangers(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	n, err := s.App.LeaveAllStrangers(c, cu.ID)
	reply(c, gin.H{"n": n}, err)
}

func (s *Server) acceptDM(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.TakeDM(c, cu, id))
}

func (s *Server) ignoreDM(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.LeaveDM(c, cu, id))
}
