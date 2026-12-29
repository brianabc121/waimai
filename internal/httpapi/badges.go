package httpapi

import (
	"log"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// badges are the numbers in the menu of a store's back office
// (docs/PERFORMANCE_DESIGN.md P15): who may see each, and how it is counted.
// The page asks for the ones that are due in one request
// (web/src/badges.ts).
func (s *Server) badges() map[string]struct {
	perms []string
	count func(c *gin.Context, bid int64) (any, error)
} {
	return map[string]struct {
		perms []string
		count func(c *gin.Context, bid int64) (any, error)
	}{
		// customers' messages nobody read, the platform's answers, and what
		// the message assistant wrote up
		"chat": {pChat, func(c *gin.Context, bid int64) (any, error) {
			unread, err := s.App.StoreUnread(c, bid)
			if err != nil {
				return nil, err
			}
			support, err := s.App.SupportUnread(c, app.StoreParty(bid))
			if err != nil {
				return nil, err
			}
			needs, err := s.App.StoreNeeds(c, bid)
			return gin.H{"unread": unread, "support_unread": support, "needs": needs}, err
		}},
		"groups": {pGroupDesk, func(c *gin.Context, bid int64) (any, error) {
			return s.App.StoreGroupBadge(c, bid, currentUser(c))
		}},
		"checklists": {pCkView, func(c *gin.Context, bid int64) (any, error) {
			return s.App.ChecklistBadge(c, bid, time.Now())
		}},
		"requests": {pAny, func(c *gin.Context, bid int64) (any, error) {
			return s.App.RequestBadge(c, currentUser(c), bid)
		}},
		// the person's own checklists today
		"mine": {pAny, func(c *gin.Context, bid int64) (any, error) {
			v, err := s.App.WorkChecklists(c, currentUser(c), bid, "", time.Now())
			if err != nil {
				return nil, err
			}
			return gin.H{"any": v.Any || len(v.Runs) > 0, "left": v.Left, "late": v.Late}, nil
		}},
		"comments": {pPost, func(c *gin.Context, bid int64) (any, error) { return s.App.StorePostBadge(c, bid) }},
		"meetups":  {pPost, func(c *gin.Context, bid int64) (any, error) { return s.App.StoreMeetupBadge(c, bid) }},
		"hires":    {pHire, func(c *gin.Context, bid int64) (any, error) { return s.App.HireBadge(c, bid) }},
		// the store's directory entries people said are wrong, not yet answered
		// (docs/YELLOW_PAGES_DESIGN.md HY49)
		"yp": {pPost, func(c *gin.Context, bid int64) (any, error) { return s.App.StoreYpBadge(c, bid) }},
		// the homes' conversations nobody read (docs/HOMES_DESIGN.md FY52)
		"homes": {pHouse, func(c *gin.Context, bid int64) (any, error) { return s.App.StoreHouseBadge(c, bid) }},
	}
}

// storeBadges answers ?parts=chat,groups,…. A number the person may not see
// is left out, and so is one that failed: the others still come.
func (s *Server) storeBadges(c *gin.Context, bid int64) {
	all, out := s.badges(), gin.H{}
	for _, part := range strings.Split(c.Query("parts"), ",") {
		b, ok := all[part]
		if !ok {
			continue
		}
		// each once, however often it is asked for (review bea0966 B58-3)
		delete(all, part)
		if permError(c, bid, b.perms) != nil {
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
	c.JSON(200, out)
}
