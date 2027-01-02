package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// badge is one of the numbers in the menu: who may see it, the 进阶功能 it
// belongs to ("" for the basics), and how it is counted.
type badge struct {
	perms   []string
	feature string
	count   func(c *gin.Context, bid int64) (any, error)
}

// badges are the numbers in the menu of a store's back office
// (docs/PERFORMANCE_DESIGN.md P15). The page asks for the ones that are due
// in one request (web/src/badges.ts); one of a feature the store has off is
// not counted (docs/MERCHANT_FEATURES_DESIGN.md §13, GJ19).
func (s *Server) badges() map[string]badge {
	return map[string]badge{
		// customers' messages nobody read, the platform's answers, and what
		// the message assistant wrote up
		"chat": {pChat, "", func(c *gin.Context, bid int64) (any, error) {
			unread, err := s.App.StoreUnread(c, bid)
			if err != nil {
				return nil, err
			}
			support, err := s.App.SupportUnread(c, app.StoreParty(bid))
			if err != nil {
				return nil, err
			}
			// and what the customers on Telegram wrote (docs/TELEGRAM_DESIGN.md)
			onTelegram, err := s.App.TelegramUnread(c, app.TelegramOwner{BranchID: bid})
			if err != nil {
				return nil, err
			}
			// what the message assistant wrote up: none while it is off
			var needs *app.AssistNeeds
			if !currentUser(c).FeatureAway(bid, "assistant") {
				if needs, err = s.App.StoreNeeds(c, bid); err != nil {
					return nil, err
				}
			}
			return gin.H{"unread": unread, "support_unread": support, "telegram_unread": onTelegram, "needs": needs}, nil
		}},
		"groups": {pGroupDesk, "groups", func(c *gin.Context, bid int64) (any, error) {
			return s.App.StoreGroupBadge(c, bid, currentUser(c))
		}},
		"checklists": {pCkView, "checklists", func(c *gin.Context, bid int64) (any, error) {
			return s.App.ChecklistBadge(c, bid, time.Now())
		}},
		"requests": {pAny, "requests", func(c *gin.Context, bid int64) (any, error) {
			return s.App.RequestBadge(c, currentUser(c), bid)
		}},
		// the person's own checklists today
		"mine": {pAny, "checklists", func(c *gin.Context, bid int64) (any, error) {
			v, err := s.App.WorkChecklists(c, currentUser(c), bid, "", time.Now())
			if err != nil {
				return nil, err
			}
			return gin.H{"any": v.Any || len(v.Runs) > 0, "left": v.Left, "late": v.Late}, nil
		}},
		"comments": {pPost, "posts", func(c *gin.Context, bid int64) (any, error) { return s.App.StorePostBadge(c, bid) }},
		"meetups":  {pPost, "meetups", func(c *gin.Context, bid int64) (any, error) { return s.App.StoreMeetupBadge(c, bid) }},
		"hires":    {pHire, "hiring", func(c *gin.Context, bid int64) (any, error) { return s.App.HireBadge(c, bid) }},
		// the store's directory entries people said are wrong, not yet answered
		// (docs/YELLOW_PAGES_DESIGN.md HY49)
		"yp": {pPost, "yp", func(c *gin.Context, bid int64) (any, error) { return s.App.StoreYpBadge(c, bid) }},
		// the homes' conversations nobody read (docs/HOMES_DESIGN.md FY52)
		"homes": {pHouse, "homes", func(c *gin.Context, bid int64) (any, error) { return s.App.StoreHouseBadge(c, bid) }},
		// the bar over the pages for the platform's fees (FeeLockBar.vue): how
		// it stands for those who see the bills, whether the merchant can only
		// look for everyone else at the store
		"fees": {pAny, "", func(c *gin.Context, bid int64) (any, error) {
			if permError(c, bid, pBills) == nil {
				st, err := s.App.FeeStateOf(c, bid)
				return gin.H{"state": st}, err
			}
			return gin.H{"locked": currentUser(c).FeeLockIn(bid) != nil}, nil
		}},
	}
}

// storeBadges answers ?parts=chat,groups,…. A number the person may not see
// is left out, and so is one of a feature that is off, and one that failed:
// the others still come.
//
// X-Here is the page's name for itself: the request also says that its person
// has the back office in view (在线, staffHere), so that a page open all day
// asks one thing and not three (docs/MERCHANT_PERF_DESIGN.md SD13).
func (s *Server) storeBadges(c *gin.Context, bid int64) {
	if page := c.GetHeader("X-Here"); page != "" {
		if err := s.App.HereOn(c, s.staffSeats(c, bid), page, false); err != nil && c.Request.Context().Err() == nil {
			log.Printf("badges: store %d, here: %v", bid, err)
		}
	}
	all, out := s.badges(), gin.H{}
	for _, part := range strings.Split(c.Query("parts"), ",") {
		b, ok := all[part]
		if !ok {
			continue
		}
		// each once, however often it is asked for (review bea0966 B58-3)
		delete(all, part)
		if permError(c, bid, b.perms) != nil || (b.feature != "" && currentUser(c).FeatureAway(bid, b.feature)) {
			continue
		}
		n, err := b.count(c, bid)
		if err != nil {
			if c.Request.Context().Err() != nil {
				return // the page is gone
			}
			log.Printf("badges: store %d, %s: %v", bid, part, err)
			continue
		}
		out[part] = n
	}
	jsonOr304(c, out)
}

// jsonOr304 answers what a page asks again and again: with the same answer as
// the browser has, only that it is the same.
func jsonOr304(c *gin.Context, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		fail(c, err)
		return
	}
	h := sha256.Sum256(b)
	etag := fmt.Sprintf(`W/"%x"`, h[:12])
	c.Header("ETag", etag)
	c.Header("Cache-Control", "private, no-cache")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", b)
}
