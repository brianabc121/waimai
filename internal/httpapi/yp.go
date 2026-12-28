package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 黄页 (internal/app/yp*.go, docs/YELLOW_PAGES_DESIGN.md §16.3): the
// directory's pages are open to all, an entry's numbers to one signed in;
// listing and keeping entries is a customer's; the tab "黄页" is the
// platform's. An entry's recommendations, comments and reports go through
// its post (posts.go), by its post_id.

func (s *Server) ypRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/yp/home", s.limit(s.mallLimit), s.ypHome)
	api.GET("/yp/mode", s.limit(s.mallLimit), s.ypMode)
	api.GET("/yp/categories", s.limit(s.mallLimit), s.ypCategories)
	api.GET("/yp/list", s.limit(s.mallLimit), s.ypList)
	api.GET("/yp/search", s.limit(s.mallLimit), s.ypList)
	api.GET("/yp/entries/:code", s.limit(s.mallLimit), s.ypPage)
	api.POST("/yp/entries/:code/reveal", w, s.ypReveal)
	api.POST("/yp/entries/:code/hit", w, s.ypHit)
	api.GET("/customer/yp/quota", s.ypQuota)
	api.GET("/customer/yp/mine", s.myYp)
	api.POST("/customer/yp", w, s.createYp)
	api.POST("/customer/yp/check", w, s.ypCheck)
	api.POST("/customer/yp/phone-code", s.limit(s.otpLimit), s.ypPhoneCode)
	api.POST("/customer/yp/phone-check", w, s.ypPhoneCheck)
	api.PUT("/customer/yp/:code", w, s.editYp)
	api.PUT("/customer/yp/:code/pause", w, s.pauseYp)
	api.DELETE("/customer/yp/:code", w, s.deleteYp)
	api.PUT("/customer/yp/comments/:id/fold", w, s.foldYpComment)
	// keeping them true (HY33–HY36, HY39–HY43): 报错, 还在营业, 认领, 号码投诉
	api.POST("/yp/entries/:code/flag", w, s.flagYp)
	api.GET("/customer/yp/:code/flags", s.ypFlags)
	api.PUT("/customer/yp/:code/confirm", w, s.confirmYp)
	api.POST("/customer/yp/:code/feed", w, s.ypToFeed)
	api.PUT("/customer/yp/:code/flags/:id", w, s.settleYpFlag)
	api.POST("/yp/entries/:code/claim-code", s.limit(s.otpLimit), s.ypClaimCode)
	api.POST("/yp/entries/:code/claim", w, s.claimYp)
	api.POST("/yp/entries/:code/claim-ask", w, s.askYpClaim)
	api.POST("/yp/entries/:code/number-code", s.limit(s.otpLimit), s.ypNumberCode)
	api.POST("/yp/entries/:code/number", w, s.complainYpNumber)
	// 站内咨询 (yp_ask.go): a conversation of an entry, as the deals' (market.go)
	api.POST("/yp/entries/:code/ask", w, s.ypAskStart)
	api.GET("/customer/yp-asks/:id", s.ypAskView)
	api.POST("/customer/yp-asks/:id/messages", w, s.ypAskSend)
	api.POST("/customer/yp-asks/:id/messages/:mid/recall", w, s.dealRecallBy(s.ypAskThread))
	api.PUT("/customer/yp-asks/:id/messages/:mid/reaction", w, s.dealReactBy(s.ypAskThread))
	api.GET("/customer/yp-asks/:id/messages/:mid/receipt", s.dealReceipt(s.ypAskThread))
	api.POST("/customer/yp-asks/:id/reacts-seen", s.dealReactsSeen(s.ypAskThread))
	api.POST("/customer/yp-asks/:id/photo", w, s.ypAskPhoto)
	api.POST("/customer/yp-asks/:id/read", s.ypAskRead)
	api.POST("/customer/yp-asks/:id/block", w, s.ypAskBlock)
	api.POST("/customer/yp-asks/:id/report", s.limit(s.reportLimit), s.ypAskReport)
	api.POST("/customer/yp-asks/:id/typing", w, s.ypAskTyping)

	// a store's (HY44): 市场营销 → 黄页, for those who write its posts
	b := "/merchant/branches/:bid/yp"
	auth.GET(b, s.storeYps)
	auth.POST(b, s.storeCreateYp)
	auth.PUT(b+"/:code", s.storeSetYp)
	auth.PUT(b+"/:code/pause", s.storePauseYp)
	auth.DELETE(b+"/:code", s.storeDeleteYp)
	auth.PUT(b+"/:code/confirm", s.storeConfirmYp)
	auth.POST(b+"/:code/feed", s.storeYpToFeed)
	auth.PUT(b+"/:code/flags/:id", s.storeSettleYpFlag)
	auth.GET("/merchant/branches/:bid/yp-claimable", s.storeYpClaimables)
	auth.POST("/merchant/branches/:bid/yp-claim", s.storeClaimYp)

	admin.GET("/community/yp", s.adminYps)
	admin.GET("/community/yp/:id", s.adminYp)
	admin.PATCH("/community/yp/:id", s.adminSetYp)
	admin.POST("/community/yp/:id/block", s.adminYpBlock)
	admin.GET("/community/yp-claims", s.adminYpClaims)
	admin.POST("/community/yp-claims/:id", s.adminDecideYpClaim)
	admin.GET("/community/yp-numbers", s.adminYpNumbers)
	admin.POST("/community/yp-numbers/:id", s.adminDecideYpNumber)
	admin.GET("/community/yp-categories", s.adminYpCategories)
	admin.POST("/community/yp-categories", s.adminSaveYpCategory)
	admin.PUT("/community/yp-categories/:id", s.adminSaveYpCategory)
	admin.DELETE("/community/yp-categories/:id", s.adminDeleteYpCategory)
	admin.GET("/community/yp-rules", s.ypRules)
	admin.PUT("/community/yp-rules", s.saveYpRules)
	admin.GET("/community/yp-countries", s.ypCountries)
	admin.GET("/community/yp-store-map", s.ypStoreMap)
	admin.PUT("/community/yp-store-map", s.setYpStoreMap)
	admin.PUT("/community/yp-countries", s.setYpCountry)
	// the platform's own (HY60, HY61): its entries and 常用电话
	admin.POST("/community/yp", s.adminCreateYp)
	admin.PUT("/community/yp/:id", s.adminEditYp)
	admin.POST("/community/yp/:id/confirm", s.adminConfirmYp)
	admin.DELETE("/community/yp/:id", s.adminDeleteYp)
	admin.GET("/community/yp-hotlines", s.adminYpHotlines)
	admin.POST("/community/yp-hotlines", s.adminSaveYpHotline)
	admin.PUT("/community/yp-hotlines/:id", s.adminSaveYpHotline)
	admin.POST("/community/yp-hotlines/:id/check", s.adminCheckYpHotline)
	admin.DELETE("/community/yp-hotlines/:id", s.adminDeleteYpHotline)
}

func (s *Server) ypHome(c *gin.Context) {
	out, err := s.App.YpHomeOf(c, s.viewer(c).CustomerID, queryInt(c, "plaza"), position(c))
	reply(c, out, err)
}

// ypMode is the directory's mode in a country, for the plaza's bar.
func (s *Server) ypMode(c *gin.Context) {
	mode, err := s.App.YpModeOf(c, c.Query("country"))
	reply(c, gin.H{"mode": mode}, err)
}

func (s *Server) ypCategories(c *gin.Context) {
	list, err := s.App.YpCategoryTree(c)
	reply(c, gin.H{"categories": list}, err)
}

func (s *Server) ypList(c *gin.Context) {
	q := app.YpQuery{Viewer: s.viewer(c).CustomerID, At: position(c), PlazaID: queryInt(c, "plaza"), Category: c.Query("cat"),
		Sort: c.Query("sort"), Zh: c.Query("zh") == "1", Open: c.Query("open") == "1", Visit: c.Query("visit") == "1",
		Online: c.Query("online") == "1", Marked: c.Query("marked") == "1", Kind: c.Query("kind"), Q: app.SearchText(c.Query("q"), 60),
		Offset: offsetOf(c), Ads: c.Query("ads") == "1", Seen: seenQuery(c)}
	out, err := s.App.YpEntries(c, q)
	reply(c, out, err)
}

func (s *Server) ypPage(c *gin.Context) {
	v := s.viewer(c)
	out, err := s.App.YpByCode(c, v.CustomerID, strings.ToUpper(c.Param("code")), v.Lang, position(c))
	reply(c, out, err)
}

func (s *Server) ypReveal(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.RevealYp(c, cu.ID, strings.ToUpper(c.Param("code")))
		reply(c, out, err)
	}
}

func (s *Server) ypQuota(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.YpQuotaOf(c, cu.ID, c.Query("country"))
		reply(c, out, err)
	}
}

func (s *Server) myYp(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MyYp(c, cu.ID, c.Query("country"))
		reply(c, out, err)
	}
}

func (s *Server) createYp(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.YpIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateYp(c, cu.ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) ypCheck(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.YpSameIn
	if !ok || !bind(c, &in) {
		return
	}
	list, err := s.App.YpSameOf(c, cu.ID, in)
	reply(c, gin.H{"entries": list}, err)
}

type ypPhoneIn struct {
	Phone   string `json:"phone"`
	Country string `json:"country"`
	Code    string `json:"code"`
}

func (s *Server) ypPhoneCode(c *gin.Context) {
	cu, ok := s.me(c)
	var in ypPhoneIn
	if !ok || !bind(c, &in) {
		return
	}
	code, err := s.App.YpPhoneCode(c, cu.ID, in.Phone, in.Country, c.ClientIP())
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

func (s *Server) ypPhoneCheck(c *gin.Context) {
	cu, ok := s.me(c)
	var in ypPhoneIn
	if !ok || !bind(c, &in) {
		return
	}
	n, err := s.App.YpPhoneCheck(c, cu.ID, in.Phone, in.Country, in.Code)
	reply(c, gin.H{"phone": n}, err)
}

func (s *Server) editYp(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.YpIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.EditYp(c, cu.ID, strings.ToUpper(c.Param("code")), in)
	reply(c, out, err)
}

func (s *Server) pauseYp(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PauseYp(c, cu.ID, strings.ToUpper(c.Param("code")), in.On))
}

func (s *Server) deleteYp(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteYp(c, cu.ID, strings.ToUpper(c.Param("code"))))
	}
}

func (s *Server) foldYpComment(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FoldYpComment(c, cu.ID, id, in.On))
}

// ---- keeping them true ----

func (s *Server) flagYp(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.YpFlagIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.FlagYp(c, cu.ID, strings.ToUpper(c.Param("code")), in))
}

func (s *Server) ypFlags(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.YpFlagsOf(c, cu.ID, strings.ToUpper(c.Param("code")))
		reply(c, out, err)
	}
}

func (s *Server) confirmYp(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.ConfirmYp(c, cu.ID, strings.ToUpper(c.Param("code"))))
	}
}

// ypToFeed: 同时发到动态 after it was listed, once (HY26)
func (s *Server) ypToFeed(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.YpToFeed(c, cu.ID, strings.ToUpper(c.Param("code")))
		reply(c, out, err)
	}
}

func (s *Server) settleYpFlag(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	var in struct {
		Adopt bool `json:"adopt"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SettleYpFlag(c, cu.ID, strings.ToUpper(c.Param("code")), id, in.Adopt))
}

// ypCodeSent answers a code texted: with it when OTP_DEV_ECHO=true.
func ypCodeSent(c *gin.Context, code string, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := gin.H{"sent": true}
	if code != "" {
		out["dev_code"] = code
	}
	c.JSON(200, out)
}

type ypNumberIn struct {
	Phone int    `json:"phone"`
	Code  string `json:"code"`
}

func (s *Server) ypClaimCode(c *gin.Context) {
	cu, ok := s.me(c)
	var in ypNumberIn
	if !ok || !bind(c, &in) {
		return
	}
	code, err := s.App.YpClaimCode(c, cu.ID, strings.ToUpper(c.Param("code")), in.Phone, c.ClientIP())
	ypCodeSent(c, code, err)
}

func (s *Server) claimYp(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.YpClaimIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.ClaimYp(c, cu.ID, strings.ToUpper(c.Param("code")), in)
	reply(c, out, err)
}

func (s *Server) askYpClaim(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.YpClaimAsk
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.AskYpClaim(c, cu.ID, strings.ToUpper(c.Param("code")), in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) ypNumberCode(c *gin.Context) {
	cu, ok := s.me(c)
	var in ypNumberIn
	if !ok || !bind(c, &in) {
		return
	}
	code, err := s.App.YpNumberCode(c, cu.ID, strings.ToUpper(c.Param("code")), in.Phone, c.ClientIP())
	ypCodeSent(c, code, err)
}

func (s *Server) complainYpNumber(c *gin.Context) {
	cu, ok := s.me(c)
	var in ypNumberIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ComplainYpNumber(c, cu.ID, strings.ToUpper(c.Param("code")), in.Phone, in.Code))
}

// ---- the platform's ----

func (s *Server) adminYps(c *gin.Context) {
	out, err := s.App.AdminYps(c, c.Query("tab"), c.Query("q"), c.Query("country"), offsetOf(c))
	reply(c, out, err)
}

func (s *Server) adminYp(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminYpOf(c, id)
		reply(c, out, err)
	}
}

func (s *Server) adminSetYp(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.AdminYpIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminSetYp(c, adminActor(c), id, in))
}

func (s *Server) adminYpBlock(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Days int    `json:"days"`
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockYpKeeper(c, adminActor(c), id, in.Days, in.Note))
}

func (s *Server) adminCreateYp(c *gin.Context) {
	var in app.AdminYpEntryIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AdminCreateYp(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) adminEditYp(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.AdminYpEntryIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.AdminEditYp(c, adminActor(c), id, in)
	reply(c, out, err)
}

func (s *Server) adminConfirmYp(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminConfirmYp(c, adminActor(c), id))
	}
}

func (s *Server) adminDeleteYp(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteYp(c, adminActor(c), id, c.Query("note")))
	}
}

func (s *Server) adminYpHotlines(c *gin.Context) {
	list, err := s.App.AdminYpHotlines(c, c.Query("country"))
	reply(c, gin.H{"hotlines": list}, err)
}

func (s *Server) adminSaveYpHotline(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.YpHotlineIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveYpHotline(c, adminActor(c), id, in)
	reply(c, out, err)
}

func (s *Server) adminCheckYpHotline(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.CheckYpHotline(c, adminActor(c), id)
		reply(c, out, err)
	}
}

func (s *Server) adminDeleteYpHotline(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteYpHotline(c, adminActor(c), id))
	}
}

func (s *Server) adminYpClaims(c *gin.Context) {
	list, err := s.App.AdminYpClaims(c, c.Query("status"))
	reply(c, gin.H{"claims": list}, err)
}

type ypDecideIn struct {
	Yes bool   `json:"yes"`
	Why string `json:"why"`
}

func (s *Server) adminDecideYpClaim(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in ypDecideIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideYpClaim(c, adminActor(c), id, in.Yes, in.Why))
}

func (s *Server) adminYpNumbers(c *gin.Context) {
	list, err := s.App.AdminYpNumbers(c, c.Query("status"))
	reply(c, gin.H{"complaints": list}, err)
}

func (s *Server) adminDecideYpNumber(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in ypDecideIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DecideYpNumber(c, adminActor(c), id, in.Yes, in.Why))
}

func (s *Server) adminYpCategories(c *gin.Context) {
	list, err := s.App.YpCategoriesAll(c)
	reply(c, gin.H{"categories": list}, err)
}

func (s *Server) adminSaveYpCategory(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.YpCategoryIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveYpCategory(c, adminActor(c), id, in)
	reply(c, out, err)
}

func (s *Server) adminDeleteYpCategory(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteYpCategory(c, adminActor(c), id))
	}
}

func (s *Server) ypRules(c *gin.Context) {
	r, err := s.App.YpRulesOf(c)
	reply(c, r, err)
}

func (s *Server) saveYpRules(c *gin.Context) {
	// a number the page does not send stays as it is
	in, err := s.App.YpRulesOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveYpRules(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) ypCountries(c *gin.Context) {
	list, err := s.App.YpCountries(c)
	reply(c, gin.H{"countries": list}, err)
}

func (s *Server) setYpCountry(c *gin.Context) {
	var in struct {
		CountryCode string `json:"country_code"`
		Mode        string `json:"mode"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetYpCountry(c, adminActor(c), strings.TrimSpace(in.CountryCode), in.Mode))
}

// ypStoreMap is which category a shop of each kind goes in (HY59).
func (s *Server) ypStoreMap(c *gin.Context) {
	list, err := s.App.YpStoreMap(c)
	reply(c, gin.H{"map": list}, err)
}

func (s *Server) setYpStoreMap(c *gin.Context) {
	var in struct {
		Source   string `json:"source"`
		Category string `json:"category"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetYpStoreMap(c, adminActor(c), in.Source, in.Category))
}

// ypHit is a mark from an entry's page (the way asked, the store asked).
func (s *Server) ypHit(c *gin.Context) {
	var in app.YpHitIn
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.YpHit(c, s.viewer(c).CustomerID, strings.ToUpper(c.Param("code")), in))
}

func (s *Server) storeYps(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		out, err := s.App.StoreYps(c, bid)
		reply(c, out, err)
	}
}

func (s *Server) storeCreateYp(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in app.StoreYpIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.CreateStoreYp(c, bid, currentUser(c).ID, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) storeSetYp(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in app.StoreYpIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	reply(c, gin.H{"ok": true}, s.App.SetStoreYp(c, bid, currentUser(c).ID, strings.ToUpper(c.Param("code")), in))
}

func (s *Server) storePauseYp(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in struct {
		Off bool `json:"off"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.PauseStoreYp(c, bid, currentUser(c).ID, strings.ToUpper(c.Param("code")), in.Off))
}

func (s *Server) storeConfirmYp(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		reply(c, gin.H{"ok": true}, s.App.ConfirmStoreYp(c, bid, currentUser(c).ID, strings.ToUpper(c.Param("code"))))
	}
}

func (s *Server) storeYpToFeed(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		out, err := s.App.StoreYpToFeed(c, bid, currentUser(c).ID, strings.ToUpper(c.Param("code")))
		reply(c, out, err)
	}
}

func (s *Server) storeSettleYpFlag(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.SettleStoreYpFlag(c, bid, strings.ToUpper(c.Param("code")), id))
	}
}

func (s *Server) storeDeleteYp(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteStoreYp(c, bid, currentUser(c).ID, strings.ToUpper(c.Param("code"))))
	}
}

func (s *Server) storeYpClaimables(c *gin.Context) {
	if bid, ok := branchScope(c, pPost); ok {
		list, err := s.App.StoreYpClaimables(c, bid, queryInt(c, "brand"))
		reply(c, gin.H{"entries": list}, err)
	}
}

func (s *Server) storeClaimYp(c *gin.Context) {
	bid, ok := branchScope(c, pPost)
	var in struct {
		BrandID int64  `json:"brand_id"`
		Code    string `json:"code"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.ClaimYpForStore(c, bid, currentUser(c).ID, in.BrandID, strings.ToUpper(in.Code))
	reply(c, out, err)
}

// ---- 站内咨询 ----

func (s *Server) ypAskStart(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.StartYpAsk(c, cu.ID, strings.ToUpper(c.Param("code")), in)
	reply(c, out, err)
}

// ypAskThread is the customer and the conversation of an entry of the path, theirs.
func (s *Server) ypAskThread(c *gin.Context) (app.DealParty, int64, bool) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return app.DealParty{}, 0, false
	}
	if _, err := s.App.MyYpAskThread(c, cu, id); err != nil {
		fail(c, err)
		return app.DealParty{}, 0, false
	}
	return app.DealParty{CustomerID: cu}, id, true
}

func (s *Server) ypAskView(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		out, err := s.App.YpAskOf(c, cu, id, queryInt(c, "before"))
		reply(c, out, err)
	}
}

func (s *Server) ypAskSend(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.SendYpAsk(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) ypAskPhoto(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealPhotoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SendYpAskPhoto(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) ypAskRead(c *gin.Context) {
	p, id, ok := s.ypAskThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, id, to)
		reply(c, r, err)
	}
}

func (s *Server) ypAskBlock(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockYpAsk(c, cu, id, in.On))
}

func (s *Server) ypAskReport(c *gin.Context) {
	p, _, ok := s.ypAskThread(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: p.CustomerID},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

func (s *Server) ypAskTyping(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		reply(c, gin.H{"ok": true}, s.App.CustomerTyping(typingCtx(c), cu, app.InboxYp, id))
	}
}
