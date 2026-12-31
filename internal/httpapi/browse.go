package httpapi

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The plaza's pages (二手, 招聘, 新闻, 黄页, 房屋, 活动) are read so often a
// minute (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP15): one signed in by their
// account, wherever they are; one who is not by their address, which a whole
// shopping centre or a phone network's block of streets may share.
const (
	browseAccountMinute, browseAccountBurst = 300, 100
	browseAddressMinute, browseAddressBurst = 600, 200
	// browseWrite is how often those over are written down
	browseWrite = 30 * time.Second
)

// browseGate counts them, and holds who was over until they are written.
type browseGate struct {
	accounts, addresses *limiter
	mu                  sync.Mutex
	over                map[string]int
	wrote               time.Time
}

func newBrowseGate() *browseGate {
	return &browseGate{accounts: newLimiter(browseAccountMinute, browseAccountBurst), addresses: newLimiter(browseAddressMinute, browseAddressBurst),
		over: map[string]int{}}
}

// note counts one more over; what it answers is to be written now.
func (g *browseGate) note(who string) map[string]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.over[who]++
	if time.Since(g.wrote) < browseWrite {
		return nil
	}
	out := g.over
	g.over, g.wrote = map[string]int{}, time.Now()
	return out
}

func (s *Server) browse(c *gin.Context) {
	who, l := "ip:"+c.ClientIP(), s.browsing.addresses
	if id := s.customerID(c); id != 0 {
		who, l = "c:"+strconv.FormatInt(id, 10), s.browsing.accounts
	}
	if l.allow(who) {
		c.Next()
		return
	}
	if over := s.browsing.note(who); over != nil {
		if err := s.App.NoteBrowseOver(context.WithoutCancel(c), over); err != nil {
			log.Printf("readers over the plaza's limit: %v", err)
		}
	}
	if on, err := s.App.BrowseBlocking(c); err != nil {
		log.Printf("the plaza's limit: %v", err)
	} else if on {
		fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many requests, slow down"))
		return
	}
	c.Next()
}

func (s *Server) browseLimit(c *gin.Context) {
	out, err := s.App.BrowseLimitOf(c)
	reply(c, out, err)
}

func (s *Server) setBrowseLimit(c *gin.Context) {
	var in struct {
		Blocking bool `json:"blocking"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetBrowseBlocking(c, adminActor(c), in.Blocking)
	reply(c, out, err)
}
