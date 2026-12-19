package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 常用备注 (docs/NOTE_MEMORY_DESIGN.md): a staff member's own phrases, read
// and taken out by the person signed in; nobody reads another's, and keys
// never do (keyNeverParts).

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
