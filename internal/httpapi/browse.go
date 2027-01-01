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

// browseTick: how often it is looked whether there is something to write (a
// variable for the tests)
var browseTick = browseWrite

// browseGate counts them, and holds who was over until they are written
// (RunBrowse): by the clock, not as the next comes, or the last of them were
// not seen before somebody else was over, or never (review 1184f67 B59-2).
type browseGate struct {
	accounts, addresses *limiter
	mu                  sync.Mutex
	over                map[string]int
}

func newBrowseGate() *browseGate {
	return &browseGate{accounts: newLimiter(browseAccountMinute, browseAccountBurst), addresses: newLimiter(browseAddressMinute, browseAddressBurst),
		over: map[string]int{}}
}

// note counts so many more over.
func (g *browseGate) note(who string, n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.over[who] += n
}

// take empties it.
func (g *browseGate) take() map[string]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.over
	g.over = map[string]int{}
	return out
}

// RunBrowse writes down who was over, until ctx is cancelled, then once more.
func (s *Server) RunBrowse(ctx context.Context) {
	tick := time.NewTicker(browseTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			s.writeBrowse(last)
			cancel()
			return
		case <-tick.C:
			s.writeBrowse(ctx)
		}
	}
}

// writeBrowse writes those held; what could not be waits for the next time.
func (s *Server) writeBrowse(ctx context.Context) {
	over := s.browsing.take()
	if len(over) == 0 {
		return
	}
	if err := s.App.NoteBrowseOver(ctx, over); err != nil {
		log.Printf("readers over the plaza's limit: %v", err)
		for who, n := range over {
			s.browsing.note(who, n)
		}
	}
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
	// a search engine reads as it likes (SP15), known by the addresses it
	// publishes: the name alone is anyone's to write (review 1184f67 B59-7)
	if s.Geo.SearchEngine(c.Request.UserAgent(), c.ClientIP()) {
		c.Next()
		return
	}
	s.browsing.note(who, 1)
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
