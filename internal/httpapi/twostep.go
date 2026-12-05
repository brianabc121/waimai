package httpapi

import (
	"github.com/gin-gonic/gin"
)

// Two-step sign-in (docs/SECURITY_DESIGN.md SEC-6): the second step of a
// sign-in, and the person's own settings. The same routes serve the stores'
// sign-ins and the platform's, which the requests tell apart (sessionFor).
func (s *Server) twoStepRoutes(api, auth, admin *gin.RouterGroup) {
	api.POST("/auth/login/code", s.limit(s.loginLimit), s.loginCode)
	api.POST("/auth/token/code", s.limit(s.loginLimit), s.loginCode)
	auth.GET("/auth/two-step", s.twoStep)
	auth.POST("/auth/two-step/new", s.newTwoStep)
	auth.POST("/auth/two-step/on", s.limit(s.loginLimit), s.twoStepOn)
	auth.POST("/auth/two-step/off", s.limit(s.loginLimit), s.twoStepOff)
	auth.POST("/auth/two-step/backup-codes", s.limit(s.loginLimit), s.newBackupCodes)
	// the platform turns it off for someone who lost their phone
	admin.POST("/users/:id/two-step/reset", s.resetTwoStep)
}

type twoStepIn struct {
	Secret   string `json:"secret"`
	Code     string `json:"code"`
	Password string `json:"password"`
}

func (s *Server) twoStep(c *gin.Context) {
	v, err := s.App.TwoStep(c, currentUser(c))
	reply(c, v, err)
}

func (s *Server) newTwoStep(c *gin.Context) {
	c.JSON(200, s.App.NewTwoStep(currentUser(c)))
}

func (s *Server) twoStepOn(c *gin.Context) {
	var in twoStepIn
	if bind(c, &in) {
		codes, err := s.App.TwoStepOn(c, currentUser(c), in.Secret, in.Code, in.Password)
		reply(c, gin.H{"backup_codes": codes}, err)
	}
}

func (s *Server) twoStepOff(c *gin.Context) {
	var in twoStepIn
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.TwoStepOff(c, currentUser(c), in.Code, in.Password))
	}
}

func (s *Server) newBackupCodes(c *gin.Context) {
	var in twoStepIn
	if bind(c, &in) {
		codes, err := s.App.NewBackupCodes(c, currentUser(c), in.Code, in.Password)
		reply(c, gin.H{"backup_codes": codes}, err)
	}
}

func (s *Server) resetTwoStep(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.ResetTwoStep(c, adminActor(c), id))
	}
}
