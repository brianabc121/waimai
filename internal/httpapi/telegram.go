package httpapi

import (
	"context"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 聊天和 Telegram 互通 (docs/TELEGRAM_DESIGN.md; app/telegram*.go): an
// account's own Telegram bot, a customer's or a store's. The same pages on
// both sides, so the same handlers: teleOwner says whose they work for. The
// key of a bot comes in and never goes out (HT24).

// telegramHookMax: an update is a few kilobytes of JSON.
const telegramHookMax = 1 << 20

// teleSide is one of the two sides of the routes: who may do what there.
type teleSide struct {
	// chat: the conversations; setup: the bot itself
	chat, setup func(c *gin.Context) (app.TelegramOwner, bool)
	actor       func(c *gin.Context, o app.TelegramOwner) app.UploadActor
}

func (s *Server) telegramRoutes(r *gin.Engine, api, auth, admin *gin.RouterGroup) {
	customer := func(c *gin.Context) (app.TelegramOwner, bool) {
		cu, ok := s.me(c)
		if !ok {
			return app.TelegramOwner{}, false
		}
		return app.TelegramOwner{CustomerID: cu.ID}, true
	}
	store := func(perms []string) func(c *gin.Context) (app.TelegramOwner, bool) {
		return func(c *gin.Context) (app.TelegramOwner, bool) {
			bid, ok := branchScope(c, perms)
			if !ok {
				return app.TelegramOwner{}, false
			}
			// The platform's people who look into a store do not read what
			// its customers write on Telegram: a report brings them that
			// (telegram_admin.go).
			if u := currentUser(c); u.PlatformView() && u.RoleIn(bid) == "" {
				fail(c, errForbidden)
				return app.TelegramOwner{}, false
			}
			return app.TelegramOwner{BranchID: bid, UserID: currentUser(c).ID}, true
		}
	}
	w := s.limit(s.publicWrites)
	s.teleSideRoutes(api.Group("/customer/telegram"), w, teleSide{chat: customer, setup: customer,
		actor: func(_ *gin.Context, o app.TelegramOwner) app.UploadActor {
			return app.UploadActor{Type: "customer", ID: o.CustomerID}
		}})
	s.teleSideRoutes(auth.Group("/merchant/branches/:bid/telegram"), func(c *gin.Context) { c.Next() }, teleSide{chat: store(pChat), setup: store(pChatSettings),
		actor: func(c *gin.Context, _ app.TelegramOwner) app.UploadActor { return uploadActor(c, "staff") }})

	// the files of the conversations, for whoever may read them
	api.GET("/tg-files/:token", func(c *gin.Context) { s.sendChatFile(c, s.App.OpenTelegramFile) })
	api.GET("/tg-files/:token/small", func(c *gin.Context) { s.sendChatPicture(c, s.App.TelegramSmall) })

	// 顾客从 Telegram 里点开店铺链接 (§7): says who they are, once
	api.GET("/telegram-link/:code", w, s.teleLinkInfo)
	api.POST("/telegram-link/:code", w, s.teleLinkDo)

	admin.GET("/telegram", s.adminTelegram)
	admin.PUT("/telegram", s.adminSaveTelegram)
	admin.PUT("/telegram/manager", s.adminTelegramManager)
	admin.GET("/telegram/bots", s.adminTelegramBots)
	admin.POST("/telegram/bots/:id/stop", s.adminStopTelegram)
	admin.GET("/telegram/reports", s.adminTelegramReports)
	admin.POST("/telegram/reports/:id/close", s.adminCloseTelegramReport)
	admin.GET("/telegram/bans", s.adminTelegramBans)
	admin.DELETE("/telegram/bans/:id", s.adminUnbanTelegram)

	// What Telegram itself sends: not a page's, so without csrf.
	r.POST("/api/v1/telegram/:key", s.telegramHook)
}

func (s *Server) teleSideRoutes(g *gin.RouterGroup, w gin.HandlerFunc, side teleSide) {
	// owned runs a handler for the account the request works for
	owned := func(who func(c *gin.Context) (app.TelegramOwner, bool), do func(c *gin.Context, o app.TelegramOwner)) gin.HandlerFunc {
		return func(c *gin.Context) {
			if o, ok := who(c); ok {
				do(c, o)
			}
		}
	}
	// done: nothing to say but that it is done
	done := func(c *gin.Context, err error) { reply(c, gin.H{"ok": true}, err) }
	// on runs a handler for one of its conversations
	on := func(do func(c *gin.Context, o app.TelegramOwner, id int64)) gin.HandlerFunc {
		return owned(side.chat, func(c *gin.Context, o app.TelegramOwner) {
			if id, ok := idParam(c, "id"); ok {
				do(c, o, id)
			}
		})
	}
	onMsg := func(do func(c *gin.Context, o app.TelegramOwner, id, msg int64)) gin.HandlerFunc {
		return on(func(c *gin.Context, o app.TelegramOwner, id int64) {
			if msg, ok := idParam(c, "mid"); ok {
				do(c, o, id, msg)
			}
		})
	}

	// the bot itself (§5.1)
	g.GET("", owned(side.chat, func(c *gin.Context, o app.TelegramOwner) {
		v, err := s.App.TelegramHomeOf(c, o, c.Query("lang"))
		reply(c, v, err)
	}))
	g.PUT("", w, owned(side.setup, func(c *gin.Context, o app.TelegramOwner) {
		var in app.TelegramPatch
		if bind(c, &in) {
			done(c, s.App.SaveTelegram(c, o, in))
		}
	}))
	g.DELETE("", w, owned(side.setup, func(c *gin.Context, o app.TelegramOwner) { done(c, s.App.DisconnectTelegram(c, o)) }))
	g.POST("/check", s.limit(s.teleLimit), owned(side.setup, func(c *gin.Context, o app.TelegramOwner) {
		var in struct {
			Token string `json:"token"`
		}
		if !bind(c, &in) {
			return
		}
		v, err := s.App.CheckTelegramBot(c, o, in.Token)
		reply(c, v, err)
	}))
	g.POST("/connect", s.limit(s.teleLimit), owned(side.setup, func(c *gin.Context, o app.TelegramOwner) {
		var in struct {
			Token string `json:"token"`
			Force bool   `json:"force"`
		}
		if bind(c, &in) {
			done(c, s.App.ConnectTelegramBot(c, o, in.Token, in.Force))
		}
	}))
	g.POST("/setup", w, owned(side.setup, func(c *gin.Context, o app.TelegramOwner) {
		v, err := s.App.StartTelegramSetup(c, o, c.Query("lang"))
		reply(c, v, err)
	}))
	g.GET("/setup/:code", owned(side.setup, func(c *gin.Context, o app.TelegramOwner) {
		v, err := s.App.TelegramSetupOf(c, o, c.Param("code"))
		reply(c, v, err)
	}))

	// the links (HT9, HT23)
	g.GET("/links", owned(side.chat, func(c *gin.Context, o app.TelegramOwner) {
		v, err := s.App.TelegramLinks(c, o)
		reply(c, gin.H{"links": v}, err)
	}))
	g.POST("/links", w, owned(side.chat, func(c *gin.Context, o app.TelegramOwner) {
		var in struct {
			Remark string `json:"remark"`
		}
		if !bind(c, &in) {
			return
		}
		v, err := s.App.AddTelegramLink(c, o, in.Remark)
		reply(c, gin.H{"link": v}, err)
	}))
	g.POST("/links/reset", w, owned(side.setup, func(c *gin.Context, o app.TelegramOwner) { done(c, s.App.ResetTelegramLink(c, o)) }))
	g.DELETE("/links/:id", w, on(func(c *gin.Context, o app.TelegramOwner, id int64) { done(c, s.App.DropTelegramLink(c, o, id)) }))

	// the conversations
	g.GET("/chats", owned(side.chat, func(c *gin.Context, o app.TelegramOwner) {
		ids, ok := idsParam(c)
		if !ok {
			return
		}
		v, err := s.App.TelegramChats(c, o, c.Query("box"), ids)
		if err != nil {
			fail(c, err)
			return
		}
		state, err := s.App.TelegramState(c, o)
		reply(c, gin.H{"chats": v, "state": state}, err)
	}))
	g.GET("/chats/:id", on(func(c *gin.Context, o app.TelegramOwner, id int64) {
		before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
		v, err := s.App.TelegramChatOf(c, o, id, before, c.Query("lang"))
		reply(c, v, err)
	}))
	g.PATCH("/chats/:id", w, on(func(c *gin.Context, o app.TelegramOwner, id int64) {
		var in app.TelegramChatPatch
		if bind(c, &in) {
			done(c, s.App.SaveTelegramChat(c, o, id, in))
		}
	}))
	g.POST("/chats/:id/read", on(func(c *gin.Context, o app.TelegramOwner, id int64) {
		var in struct {
			To int64 `json:"to"`
		}
		if bind(c, &in) {
			done(c, s.App.ReadTelegram(c, o, id, in.To))
		}
	}))
	g.POST("/chats/:id/mark", on(func(c *gin.Context, o app.TelegramOwner, id int64) { done(c, s.App.MarkTelegram(c, o, id)) }))
	g.POST("/chats/:id/report", s.limit(s.reportLimit), on(func(c *gin.Context, o app.TelegramOwner, id int64) {
		var in app.TelegramReport
		if bind(c, &in) {
			done(c, s.App.ReportTelegram(c, o, id, in))
		}
	}))
	g.POST("/chats/:id/messages", s.limit(s.chatLimit), on(func(c *gin.Context, o app.TelegramOwner, id int64) {
		var in app.TelegramSend
		if !bind(c, &in) {
			return
		}
		m, err := s.App.SendTelegram(c, o, id, in)
		reply(c, gin.H{"message": m}, err)
	}))
	g.POST("/chats/:id/messages/:mid/retry", w, onMsg(func(c *gin.Context, o app.TelegramOwner, id, msg int64) {
		done(c, s.App.RetryTelegram(c, o, id, msg))
	}))
	// a store's message: who wrote it takes it back, or who sets the chats up
	g.POST("/chats/:id/messages/:mid/recall", w, onMsg(func(c *gin.Context, o app.TelegramOwner, id, msg int64) {
		anyone := o.BranchID != 0 && permError(c, o.BranchID, pChatSettings) == nil
		done(c, s.App.RecallTelegram(c, o, id, msg, anyone))
	}))
	g.POST("/chats/:id/messages/:mid/translate", w, onMsg(func(c *gin.Context, o app.TelegramOwner, id, msg int64) {
		v, err := s.App.TranslateTelegram(c, o, id, msg, c.Query("lang"))
		reply(c, v, err)
	}))
	file := func(kind string, max int) gin.HandlerFunc {
		return on(func(c *gin.Context, o app.TelegramOwner, id int64) {
			if body, ok := recordingBody(c, max); ok {
				token, err := s.App.AddTelegramFile(c, o, id, kind, body)
				reply(c, gin.H{"token": token}, err)
			}
		})
	}
	g.POST("/chats/:id/images", w, file("image", app.ImageMaxBytes))
	g.POST("/chats/:id/voices", w, file("voice", app.RiderVoiceMaxBytes))
	g.POST("/chats/:id/videos", w, file("video", app.TelegramVideoMaxBytes))
}

// telegramHook is where Telegram sends what the bots hear: :key names the
// bot, "manager" the platform's own. Anything but 200 has Telegram send it
// again later.
func (s *Server) telegramHook(c *gin.Context) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, telegramHookMax))
	if err != nil {
		c.Status(http.StatusRequestEntityTooLarge)
		return
	}
	// a page that is closed does not stop it half way
	ctx, secret := context.WithoutCancel(c.Request.Context()), c.GetHeader("X-Telegram-Bot-Api-Secret-Token")
	if key := c.Param("key"); key == "manager" {
		err = s.App.TelegramManagerHook(ctx, secret, body)
	} else {
		err = s.App.TelegramHook(ctx, key, secret, body)
	}
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) teleLinkInfo(c *gin.Context) {
	var id int64
	if cu, err := s.customer(c); err == nil {
		id = cu.ID
	}
	v, err := s.App.TelegramLinkOf(c, c.Param("code"), id, c.Query("lang"))
	reply(c, v, err)
}

func (s *Server) teleLinkDo(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.LinkTelegramCustomer(c, c.Param("code"), cu.ID))
	}
}

// ---- the platform ----

func (s *Server) adminTelegram(c *gin.Context) {
	v, err := s.App.TelegramAdminOf(c)
	reply(c, v, err)
}

func (s *Server) adminSaveTelegram(c *gin.Context) {
	var in app.TelegramSwitches
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.SaveTelegramSwitches(c, adminActor(c), in))
	}
}

func (s *Server) adminTelegramManager(c *gin.Context) {
	var in struct {
		Token string `json:"token"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.SetTelegramManager(c, adminActor(c), in.Token))
	}
}

func (s *Server) adminTelegramBots(c *gin.Context) {
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	v, err := s.App.TelegramAdminBots(c, c.Query("what"), c.Query("q"), before)
	reply(c, gin.H{"bots": v}, err)
}

func (s *Server) adminStopTelegram(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Stop bool   `json:"stop"`
		Note string `json:"note"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.StopTelegramBot(c, adminActor(c), id, in.Stop, in.Note))
	}
}

func (s *Server) adminTelegramReports(c *gin.Context) {
	v, err := s.App.TelegramAdminReports(c, c.Query("closed") == "1")
	reply(c, gin.H{"reports": v}, err)
}

func (s *Server) adminCloseTelegramReport(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Result string `json:"result"`
	}
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.CloseTelegramReport(c, adminActor(c), id, in.Result))
	}
}

func (s *Server) adminTelegramBans(c *gin.Context) {
	v, err := s.App.TelegramBans(c)
	reply(c, gin.H{"bans": v}, err)
}

func (s *Server) adminUnbanTelegram(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.UnbanTelegram(c, adminActor(c), id))
	}
}
