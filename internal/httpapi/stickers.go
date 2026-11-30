package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// Stickers and GIFs in conversations (internal/app/stickers.go,
// docs/STICKER_DESIGN.md): the panel, search, typing suggestions and
// favourites of a customer, a store and the platform's support; their files;
// the platform's page of stickers; the store membership.

// pStickers: whoever answers customers or writes to the platform
var pStickers = need(app.PermChatReply, app.PermSupport)

func (s *Server) stickerRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/sticker-files/:token", s.stickerFile)
	// a customer's panel
	s.stickerSideRoutes(api.Group("/customer/stickers"), w, func(c *gin.Context) (app.StickerSide, bool) {
		cu, ok := s.me(c)
		if !ok {
			return app.StickerSide{}, false
		}
		return app.StickerSide{Kind: "customer", CustomerID: cu.ID, Lang: reqLang(c)}, true
	})
	// a store's: the whole store's own and favourites (Q13)
	s.stickerSideRoutes(auth.Group("/merchant/branches/:bid/stickers"), w, func(c *gin.Context) (app.StickerSide, bool) {
		bid, ok := branchScope(c, pStickers)
		return app.StickerSide{Kind: "store", BranchID: bid, Lang: reqLang(c)}, ok
	})
	// the platform's support, each administrator's own
	s.stickerSideRoutes(admin.Group("/chat-stickers"), w, func(c *gin.Context) (app.StickerSide, bool) {
		return app.StickerSide{Kind: "platform", AdminID: currentUser(c).ID, Lang: reqLang(c)}, true
	})
	// a rider's, for the conversations of their orders: stickers only (Q9)
	s.stickerSideRoutes(auth.Group("/rider/stickers"), w, func(c *gin.Context) (app.StickerSide, bool) {
		return app.StickerSide{Kind: "rider", RiderID: currentUser(c).ID, Lang: reqLang(c)}, true
	})

	// the store membership
	auth.GET("/merchant/branches/:bid/membership", s.storeMembership)
	auth.POST("/merchant/branches/:bid/membership/ask", s.storeAskMembership)
	auth.GET("/merchant/branches/:bid/membership/brief", s.storeMembershipBrief)

	// the platform's page of stickers (§9)
	admin.GET("/stickers", s.adminStickers)
	admin.GET("/stickers/:id", s.adminSticker)
	admin.POST("/stickers/upload", s.adminUploadSticker)
	admin.PATCH("/stickers/:id", s.adminEditSticker)
	admin.POST("/stickers/:id/discard", s.adminDiscardSticker)
	admin.POST("/stickers/:id/delete", s.adminDeleteSticker)
	admin.POST("/stickers-bulk", s.adminBulkStickers)
	// the sheet that comes with an upload, its template, the list as a sheet (§9.1, §9.2)
	admin.POST("/stickers/sheet", s.adminStickerSheet)
	admin.GET("/stickers/sheet-template", s.adminStickerTemplate)
	admin.POST("/stickers/sheet-template", s.adminStickerTemplate)
	admin.GET("/stickers/export", s.adminStickerExport)
	// a model's suggestion for one (Q18)
	admin.POST("/stickers/:id/suggest", s.adminSuggestSticker)
	admin.GET("/sticker-groups", s.adminStickerGroups)
	admin.POST("/sticker-packs", s.adminSaveStickerPack)
	admin.PUT("/sticker-packs/:id", s.adminSaveStickerPack)
	admin.DELETE("/sticker-packs/:id", s.adminDeleteStickerPack)
	admin.POST("/sticker-cats", s.adminSaveStickerCat)
	admin.PUT("/sticker-cats/:id", s.adminSaveStickerCat)
	admin.DELETE("/sticker-cats/:id", s.adminDeleteStickerCat)
	admin.PUT("/sticker-order", s.adminSortStickers)
	admin.GET("/sticker-synonyms", s.adminStickerSynonyms)
	admin.POST("/sticker-synonyms", s.adminSaveStickerSynonyms)
	admin.PUT("/sticker-synonyms/:id", s.adminSaveStickerSynonyms)
	admin.GET("/sticker-stats", s.adminStickerStats)
	admin.POST("/sticker-words/note", s.adminNoteStickerWord)
	admin.PUT("/sticker-settings", s.adminStickerSettings)
	admin.GET("/sticker-translations/:entity/:id", s.adminStickerTranslations)
	admin.PUT("/sticker-translations/:entity/:id", s.adminSaveStickerTranslations)
	// the store membership (§9.6)
	admin.GET("/memberships", s.adminMemberships)
	admin.GET("/memberships/:bid/records", s.adminMembershipRecords)
	admin.POST("/memberships/open", s.adminOpenMembership)
	admin.POST("/memberships/:bid/stop", s.adminStopMembership)
	admin.PUT("/membership-settings", s.adminMembershipSettings)
}

type stickerSideOf func(c *gin.Context) (app.StickerSide, bool)

func (s *Server) stickerSideRoutes(g *gin.RouterGroup, w gin.HandlerFunc, side stickerSideOf) {
	g.GET("/panel", func(c *gin.Context) {
		if sd, ok := side(c); ok {
			out, err := s.App.StickerPanelOf(c, sd)
			reply(c, out, err)
		}
	})
	g.GET("", func(c *gin.Context) {
		if sd, ok := side(c); ok {
			out, err := s.App.StickersByID(c, sd, idList(c.Query("ids")))
			reply(c, gin.H{"items": out}, err)
		}
	})
	g.GET("/search", func(c *gin.Context) {
		if sd, ok := side(c); ok {
			out, err := s.App.SearchStickers(c, sd, c.Query("q"), c.DefaultQuery("kind", "all"), int(queryInt(c, "page")))
			reply(c, out, err)
		}
	})
	g.GET("/suggest", func(c *gin.Context) {
		if sd, ok := side(c); ok {
			out, err := s.App.SuggestStickers(c, sd, c.Query("q"))
			reply(c, gin.H{"items": out}, err)
		}
	})
	g.GET("/browse", func(c *gin.Context) {
		if sd, ok := side(c); ok {
			out, err := s.App.StickerBrowse(c, sd, int(queryInt(c, "page")))
			reply(c, out, err)
		}
	})
	g.GET("/categories/:id", func(c *gin.Context) {
		sd, ok := side(c)
		if !ok {
			return
		}
		if id, ok := idParam(c, "id"); ok {
			out, err := s.App.StickerCategory(c, sd, id, c.Query("tag"), int(queryInt(c, "page")))
			reply(c, out, err)
		}
	})
	fav := func(on bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			sd, ok := side(c)
			if !ok {
				return
			}
			if id, ok := idParam(c, "id"); ok {
				reply(c, gin.H{"ok": true}, s.App.SetStickerFav(c, sd, id, on))
			}
		}
	}
	g.POST("/:id/fav", w, fav(true))
	g.DELETE("/:id/fav", w, fav(false))
	// a sticker sent from a search or a suggestion: counted for the search's
	// numbers only (§9.5)
	g.POST("/picked", w, func(c *gin.Context) {
		if _, ok := side(c); !ok {
			return
		}
		var in struct {
			Q string `json:"q"`
		}
		if bind(c, &in) {
			reply(c, gin.H{"ok": true}, s.App.StickerPicked(c, in.Q))
		}
	})
}

// idList reads "1,2,3".
func idList(s string) []int64 {
	var out []int64
	for _, p := range strings.Split(s, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// stickerFile answers a file kept in the database; its name never changes,
// so it is kept a year.
func (s *Server) stickerFile(c *gin.Context) {
	f, mime, err := s.App.StickerFile(c, c.Param("token"))
	if err != nil {
		fail(c, err)
		return
	}
	if f.URL != "" {
		c.Header("Cache-Control", "public, max-age=86400")
		c.Redirect(302, f.URL)
		return
	}
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, mime, f.Data)
}

// ---- the store membership ----

func (s *Server) storeMembership(c *gin.Context) {
	if bid, ok := branchScope(c, pOwner); ok {
		out, err := s.App.StoreMembershipOf(c, bid)
		reply(c, out, err)
	}
}

func (s *Server) storeAskMembership(c *gin.Context) {
	if bid, ok := branchScope(c, pOwner); ok {
		reply(c, gin.H{"ok": true}, s.App.AskMembership(c, bid, currentUser(c).ID))
	}
}

// storeMembershipBrief is the state alone: the label over the store's
// conversations and the banner before it ends (§7.1, Q25).
func (s *Server) storeMembershipBrief(c *gin.Context) {
	if bid, ok := branchScope(c, pAny); ok {
		out, err := s.App.StoreMembershipBrief(c, bid)
		reply(c, out, err)
	}
}

// ---- the platform's page of stickers ----

func (s *Server) adminStickers(c *gin.Context) {
	out, err := s.App.AdminStickers(c, app.StickerAdminFilter{Kind: c.Query("kind"), Q: c.Query("q"), Status: c.DefaultQuery("status", "all"),
		PackID: queryInt(c, "pack"), CatID: queryInt(c, "cat"), Customer: c.Query("customer"), Store: c.Query("store"),
		Sort: c.Query("sort"), Page: int(queryInt(c, "page"))})
	reply(c, out, err)
}

func (s *Server) adminSticker(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminStickerByID(c, id)
		reply(c, out, err)
	}
}

func (s *Server) adminUploadSticker(c *gin.Context) {
	max := app.StickerGIFMaxBytes
	if c.Query("kind") == "static" {
		max = app.StickerStaticMaxBytes
	}
	body, ok := recordingBody(c, max)
	if !ok {
		return
	}
	var tags []string
	if t := strings.TrimSpace(c.Query("tags")); t != "" {
		tags = strings.Split(t, ",")
	}
	out, err := s.App.AdminUploadSticker(c, adminActor(c), app.StickerUpload{Kind: c.Query("kind"), FileName: c.Query("file"),
		Name: c.Query("name"), Meaning: c.Query("meaning"), Tags: tags, PackID: queryInt(c, "pack"), CatIDs: idList(c.Query("cats")),
		Status: c.Query("status")}, body)
	reply(c, out, err)
}

func (s *Server) adminStickerSheet(c *gin.Context) {
	body, ok := recordingBody(c, 5<<20)
	if !ok {
		return
	}
	out, err := s.App.ReadStickerSheet(c, c.Query("kind"), body)
	reply(c, out, err)
}

// adminStickerTemplate: GET gives two examples; POST {kind, files, lang}
// gives a row for each file to be uploaded.
func (s *Server) adminStickerTemplate(c *gin.Context) {
	in := struct {
		Kind  string   `json:"kind"`
		Files []string `json:"files"`
		Lang  string   `json:"lang"`
	}{Kind: c.Query("kind"), Lang: c.Query("lang")}
	if c.Request.Method == http.MethodPost && !bind(c, &in) {
		return
	}
	en := in.Lang != "" && in.Lang != "zh" && in.Lang != "zh-Hant"
	rows, help, err := s.App.StickerSheetTemplate(c, in.Kind, in.Files, en)
	if err != nil {
		fail(c, err)
		return
	}
	w := func(zh, e string) string {
		if en {
			return e
		}
		return zh
	}
	sendXLSX(c, "stickers-"+in.Kind+"-template", xlsx.Sheet{Name: w("素材", "Stickers"), Rows: rows}, xlsx.Sheet{Name: w("填写说明", "How to"), Rows: help})
}

func (s *Server) adminStickerExport(c *gin.Context) {
	w := words(c)
	rows, err := s.App.AdminStickersSheet(c, app.StickerAdminFilter{Kind: c.Query("kind"), Q: c.Query("q"), Status: c.DefaultQuery("status", "all"),
		PackID: queryInt(c, "pack"), CatID: queryInt(c, "cat"), Customer: c.Query("customer"), Store: c.Query("store"), Sort: c.Query("sort"),
		TZ: c.Query("tz")}, w("zh", "en") == "en")
	if err != nil {
		fail(c, err)
		return
	}
	sendXLSX(c, "stickers-"+c.Query("kind")+"-"+time.Now().Format("20060102"), xlsx.Sheet{Name: w("素材", "Stickers"), Rows: rows})
}

func (s *Server) adminSuggestSticker(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminSuggestSticker(c, adminActor(c), id)
		reply(c, out, err)
	}
}

func (s *Server) adminEditSticker(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.StickerEdit
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.AdminEditSticker(c, adminActor(c), id, in)
	reply(c, out, err)
}

func (s *Server) adminDiscardSticker(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDiscardSticker(c, adminActor(c), id))
	}
}

func (s *Server) adminDeleteSticker(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Reason string `json:"reason"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteSticker(c, adminActor(c), id, in.Reason))
	}
}

func (s *Server) adminBulkStickers(c *gin.Context) {
	var in app.StickerBulk
	if bind(c, &in) {
		n, err := s.App.AdminBulkStickers(c, adminActor(c), in)
		reply(c, gin.H{"changed": n}, err)
	}
}

func (s *Server) adminStickerGroups(c *gin.Context) {
	packs, cats, err := s.App.AdminStickerGroups(c)
	if err != nil {
		fail(c, err)
		return
	}
	ai, err := s.App.StickerAIState(c)
	reply(c, gin.H{"packs": packs, "cats": cats, "ai": ai}, err)
}

func (s *Server) adminSaveStickerPack(c *gin.Context) {
	id, ok := optionalID(c)
	var in app.StickerGroupInput
	if ok && bind(c, &in) {
		id, err := s.App.AdminSaveStickerPack(c, adminActor(c), id, in)
		reply(c, gin.H{"id": id}, err)
	}
}

func (s *Server) adminDeleteStickerPack(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteStickerPack(c, adminActor(c), id))
	}
}

func (s *Server) adminSaveStickerCat(c *gin.Context) {
	id, ok := optionalID(c)
	var in app.StickerGroupInput
	if ok && bind(c, &in) {
		id, err := s.App.AdminSaveStickerCat(c, adminActor(c), id, in)
		reply(c, gin.H{"id": id}, err)
	}
}

func (s *Server) adminDeleteStickerCat(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteStickerCat(c, adminActor(c), id))
	}
}

func (s *Server) adminSortStickers(c *gin.Context) {
	var in struct {
		What string  `json:"what"`
		IDs  []int64 `json:"ids"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminSortStickerGroups(c, adminActor(c), in.What, in.IDs))
	}
}

func (s *Server) adminStickerSynonyms(c *gin.Context) {
	out, err := s.App.AdminStickerSynonyms(c)
	reply(c, gin.H{"items": out}, err)
}

func (s *Server) adminSaveStickerSynonyms(c *gin.Context) {
	id, ok := optionalID(c)
	var in struct {
		Words []string `json:"words"`
	}
	if ok && bind(c, &in) {
		id, err := s.App.AdminSaveStickerSynonyms(c, adminActor(c), id, in.Words)
		reply(c, gin.H{"id": id}, err)
	}
}

func (s *Server) adminStickerStats(c *gin.Context) {
	out, err := s.App.AdminStickerStats(c)
	reply(c, out, err)
}

func (s *Server) adminNoteStickerWord(c *gin.Context) {
	var in struct {
		Term  string `json:"term"`
		Noted bool   `json:"noted"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminNoteStickerWord(c, adminActor(c), in.Term, in.Noted))
	}
}

func (s *Server) adminStickerSettings(c *gin.Context) {
	var in app.StickerSettingsInput
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminSetStickerSettings(c, adminActor(c), in))
	}
}

func (s *Server) adminStickerTranslations(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		out, err := s.App.AdminStickerTranslations(c, c.Param("entity"), id)
		reply(c, out, err)
	}
}

func (s *Server) adminSaveStickerTranslations(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Edits []app.TranslationEdit `json:"edits"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminSaveStickerTranslations(c, adminActor(c), c.Param("entity"), id, in.Edits))
	}
}

// ---- the platform's page of memberships ----

func (s *Server) adminMemberships(c *gin.Context) {
	out, err := s.App.AdminMemberships(c, app.MembershipFilter{Q: c.Query("q"), Status: c.Query("status"),
		MerchantID: queryInt(c, "merchant"), Page: int(queryInt(c, "page"))})
	reply(c, out, err)
}

func (s *Server) adminMembershipRecords(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		out, err := s.App.AdminMembershipRecords(c, bid)
		reply(c, gin.H{"items": out}, err)
	}
}

func (s *Server) adminOpenMembership(c *gin.Context) {
	var in app.MembershipOpen
	if bind(c, &in) {
		out, err := s.App.AdminOpenMembership(c, adminActor(c), in)
		reply(c, gin.H{"items": out}, err)
	}
}

func (s *Server) adminStopMembership(c *gin.Context) {
	bid, ok := idParam(c, "bid")
	var in struct {
		Reason string `json:"reason"`
	}
	if ok && bind(c, &in) {
		n, err := s.App.AdminStopMembership(c, adminActor(c), bid, in.Reason)
		reply(c, gin.H{"stopped": n}, err)
	}
}

func (s *Server) adminMembershipSettings(c *gin.Context) {
	var in app.MembershipSettings
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminSetMembershipSettings(c, adminActor(c), in))
	}
}
