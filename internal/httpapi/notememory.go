package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 常用备注 (docs/NOTE_MEMORY_DESIGN.md): a staff member's or a customer's
// own phrases, read and taken out by the person signed in; nobody reads
// another's, and keys never do (keyNeverParts).

func (s *Server) staffNoteMemory(c *gin.Context) {
	out, err := s.App.NoteMemory(c, app.NoteOwnerStaff, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) forgetStaffNote(c *gin.Context) {
	var in struct {
		Field string `json:"field"`
		Text  string `json:"text"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.ForgetNote(c, app.NoteOwnerStaff, currentUser(c).ID, in.Field, in.Text); err != nil {
		fail(c, err)
		return
	}
	s.staffNoteMemory(c)
}

func (s *Server) customerNoteMemory(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.CustomerNoteMemory(c, cu.ID)
	reply(c, out, err)
}

func (s *Server) forgetCustomerNote(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Field string `json:"field"`
		Text  string `json:"text"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if err := s.App.ForgetNote(c, app.NoteOwnerCustomer, cu.ID, in.Field, in.Text); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.CustomerNoteMemory(c, cu.ID)
	reply(c, out, err)
}

// forgetAllCustomerNotes is 清空全部.
func (s *Server) forgetAllCustomerNotes(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if err := s.App.ForgetAllNotes(c, app.NoteOwnerCustomer, cu.ID); err != nil {
		fail(c, err)
		return
	}
	out, err := s.App.CustomerNoteMemory(c, cu.ID)
	reply(c, out, err)
}

// customerNoteSettings is 记住我写的备注 (Q10).
func (s *Server) customerNoteSettings(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Remember *bool `json:"remember"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.Remember == nil {
		fail(c, app.ErrValidation("remember is required"))
		return
	}
	out, err := s.App.SetRememberNotes(c, cu.ID, *in.Remember)
	reply(c, out, err)
}
