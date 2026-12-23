package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Merchants open their own store (docs/MERCHANT_SIGNUP_DESIGN.md §5, §6,
// §10.1): the code that opens a store, the sign-up itself, a forgotten
// password, adding a number to an account, and a store getting ready.

func (s *Server) signupRoutes(api, auth *gin.RouterGroup) {
	api.POST("/signup/otp", s.limit(s.otpLimit), s.signupOTP)
	api.POST("/signup", s.limit(s.loginLimit), s.signup)
	api.GET("/signup/me", s.signupMe)
	api.GET("/signup/where", s.signupWhere)
	api.GET("/signup/config", s.signupConfig)
	api.POST("/auth/password/otp", s.limit(s.otpLimit), s.passwordOTP)
	api.POST("/auth/password/reset", s.limit(s.loginLimit), s.passwordReset)
	auth.POST("/auth/phone/otp", s.limit(s.otpLimit), s.phoneOTP)
	auth.POST("/auth/phone/bind", s.limit(s.loginLimit), s.phoneBind)
	auth.GET("/merchant/branches/:bid/prep", s.storePrep)
	auth.POST("/merchant/branches/:bid/prep/try-link", s.newTryLink)
	auth.POST("/merchant/branches/:bid/open", s.openStore)
	// a merchant who only hires starts selling (docs/OPEN_HIRING_DESIGN.md §4.4)
	auth.POST("/merchant/branches/:bid/open-ordering", s.openOrdering)
	// how a store sells, goods and services (docs/ORDER_KIND_DESIGN.md §9)
	auth.PUT("/merchant/branches/:bid/modes", s.saveModes)
	// the opening guide (§7): the owner's checklist
	auth.GET("/merchant/branches/:bid/onboarding", s.onboarding)
	auth.POST("/merchant/branches/:bid/onboarding/ack", s.guideAck)
	auth.POST("/merchant/branches/:bid/onboarding/skip", s.guideSkip)
	auth.POST("/merchant/branches/:bid/onboarding/dismiss", s.guideDismiss)
	auth.POST("/auth/guide-seen", s.guideSeen)
}

// codeSent answers a request for a texted code.
func codeSent(c *gin.Context, code string, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := gin.H{"sent": true}
	if code != "" {
		out["dev_code"] = code // only when OTP_DEV_ECHO=true
	}
	c.JSON(200, out)
}

func (s *Server) signupOTP(c *gin.Context) {
	var in struct {
		Phone   string `json:"phone"`
		Captcha string `json:"captcha"`
	}
	if !bind(c, &in) {
		return
	}
	code, err := s.App.SignupOTP(c, in.Phone, c.ClientIP(), in.Captcha)
	codeSent(c, code, err)
}

// signupConfig is whether the sign-up is open, where, and the human check's
// site key.
func (s *Server) signupConfig(c *gin.Context) {
	cfg, err := s.App.SignupConfig(c)
	reply(c, cfg, err)
}

// signup opens the store and signs its owner in to the back office. Someone
// signed in as a customer who starts from "My" opens it with that number
// without another code. A hidden field filled in ("website", which people do
// not see) or a sign-up sent within three seconds of opening the page is a
// robot (§8.5), as on the website's form.
func (s *Server) signup(c *gin.Context) {
	var in struct {
		app.SignupInput
		AsCustomer bool   `json:"as_customer"`
		Website    string `json:"website"`
		ElapsedMs  int64  `json:"elapsed_ms"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Website != "" || in.ElapsedMs < 3000 {
		s.App.SignupRobot(c, c.ClientIP(), in.Device)
		fail(c, app.ErrValidation("please try again"))
		return
	}
	phone := ""
	if in.AsCustomer {
		p, err := s.customerPhone(c)
		if err != nil {
			fail(c, err)
			return
		}
		phone = p
	}
	out, err := s.App.Signup(c, in.SignupInput, phone, c.ClientIP())
	if err != nil {
		fail(c, err)
		return
	}
	s.setCookie(c, staffCookie, out.Token, int(app.SessionTTL.Seconds()))
	c.JSON(200, out)
}

// signupMe tells the customer's "open a store" page whether the signed-in
// customer's number already has a store's account.
func (s *Server) signupMe(c *gin.Context) {
	phone, err := s.customerPhone(c)
	if err != nil {
		c.JSON(200, gin.H{"verified": false})
		return
	}
	has, err := s.App.PhoneHasAccount(c, phone)
	reply(c, gin.H{"verified": true, "phone": phone, "has_account": has}, err)
}

// signupWhere is the currency and time zone a spot gives a new store, and the
// countries to choose from when there is no map.
func (s *Server) signupWhere(c *gin.Context) {
	lat, _ := strconv.ParseFloat(c.Query("lat"), 64)
	lng, _ := strconv.ParseFloat(c.Query("lng"), 64)
	w := app.SignupWhereOf(c.Query("cc"), lat, lng)
	out := gin.H{"currency": w.Currency, "timezone": w.Timezone, "countries": app.SignupCountries()}
	// what the platform charges a store opened there (docs/PLATFORM_FEE_DESIGN.md
	// §4.6), for the last step to say before the store is made
	if w.Currency != "" {
		var modes []string
		if m := c.Query("modes"); m != "" {
			modes = strings.Split(m, ",")
		}
		if fee, err := s.App.FeeSignupRates(c, c.Query("cc"), modes); err == nil {
			out["fee"] = fee
		}
	}
	c.JSON(200, out)
}

func (s *Server) passwordOTP(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	code, err := s.App.PasswordResetOTP(c, in.Phone, c.ClientIP())
	codeSent(c, code, err)
}

func (s *Server) passwordReset(c *gin.Context) {
	var in struct {
		Phone    string `json:"phone"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	username, err := s.App.ResetPassword(c, in.Phone, in.Code, in.Password)
	reply(c, gin.H{"ok": true, "username": username}, err)
}

func (s *Server) phoneOTP(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	u, ok := phoneOwner(c)
	if !ok {
		return
	}
	code, err := s.App.BindPhoneOTP(c, u.ID, in.Phone, c.ClientIP())
	codeSent(c, code, err)
}

// phoneOwner is who may add or change the number of their own account: a
// back office sign-in. A workbench is often a shared tablet, so it cannot
// (CODEX_REVIEW_979ad91 H1); the platform's admins have no number here.
func phoneOwner(c *gin.Context) (*app.User, bool) {
	u := currentUser(c)
	if u.IsPlatformAdmin {
		fail(c, errForbidden)
		return nil, false
	}
	if u.Entry == app.EntryWork {
		fail(c, app.Err(http.StatusForbidden, "WORK_SESSION", "sign in to the back office for this"))
		return nil, false
	}
	return u, true
}

func (s *Server) phoneBind(c *gin.Context) {
	var in struct {
		Phone    string `json:"phone"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	u, ok := phoneOwner(c)
	if !ok {
		return
	}
	phone, err := s.App.BindPhone(c, u.ID, in.Phone, in.Code, in.Password)
	reply(c, gin.H{"ok": true, "phone": phone}, err)
}

// storePrep is for every page of the back office: whether the store is still
// getting ready. Only the owner gets the link to try ordering.
func (s *Server) storePrep(c *gin.Context) {
	bid, ok := branchScope(c, []string{needAny})
	if !ok {
		return
	}
	p, err := s.App.StorePrep(c, bid)
	if err == nil && currentUser(c).RoleIn(bid) != "owner" {
		p.TryToken = ""
	}
	reply(c, p, err)
}

func (s *Server) newTryLink(c *gin.Context) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	p, err := s.App.NewTryLink(c, bid, staffActor(c))
	reply(c, p, err)
}

func (s *Server) openStore(c *gin.Context) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	var in struct {
		Mall bool `json:"mall"`
	}
	if !bind(c, &in) {
		return
	}
	p, err := s.App.OpenStore(c, bid, in.Mall, staffActor(c))
	reply(c, p, err)
}

func (s *Server) openOrdering(c *gin.Context) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	var in struct {
		Modes []string `json:"modes"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.OpenOrdering(c, bid, in.Modes, staffActor(c)))
}

func (s *Server) saveModes(c *gin.Context) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	var in struct {
		Modes []string `json:"modes"`
	}
	if !bind(c, &in) {
		return
	}
	modes, err := s.App.SaveModes(c, bid, in.Modes, staffActor(c))
	reply(c, gin.H{"modes": modes}, err)
}

// ---- the opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7) ----

func (s *Server) onboarding(c *gin.Context) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	o, err := s.App.Onboarding(c, bid, currentUser(c).ID)
	reply(c, o, err)
}

// guideStepChange answers with the guide as it is after a change.
func (s *Server) guideStepChange(c *gin.Context, change func(bid int64) error) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	if err := change(bid); err != nil {
		fail(c, err)
		return
	}
	o, err := s.App.Onboarding(c, bid, currentUser(c).ID)
	reply(c, o, err)
}

func (s *Server) guideAck(c *gin.Context) {
	var in struct {
		Step string `json:"step"`
	}
	if !bind(c, &in) {
		return
	}
	s.guideStepChange(c, func(bid int64) error { return s.App.GuideAck(c, bid, in.Step) })
}

func (s *Server) guideSkip(c *gin.Context) {
	var in struct {
		Step string `json:"step"`
		Skip bool   `json:"skip"`
	}
	if !bind(c, &in) {
		return
	}
	s.guideStepChange(c, func(bid int64) error { return s.App.GuideSkip(c, bid, in.Step, in.Skip) })
}

func (s *Server) guideDismiss(c *gin.Context) {
	var in struct {
		Dismiss bool `json:"dismiss"`
	}
	if !bind(c, &in) {
		return
	}
	s.guideStepChange(c, func(bid int64) error { return s.App.GuideDismiss(c, bid, in.Dismiss) })
}

// guideSeen records that the signed-in account went through a page's tips.
func (s *Server) guideSeen(c *gin.Context) {
	var in struct {
		Page string `json:"page"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.GuideSeen(c, currentUser(c).ID, in.Page))
}
