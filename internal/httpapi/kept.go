package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/keep"

	"github.com/gin-gonic/gin"
)

// Pages that add up a lot and need not be of this second are answered from
// memory for a while (docs/RECOMPUTE_DESIGN.md CF14, Q6): the head office's
// home a minute; the platform's overviews, and a few of a store's pages with
// nothing about money, five minutes. Each says when it was worked out
// (keptAt), its page shows "更新于 10:32" and a button that asks with
// ?fresh=1. A store's own takings and bills are never among them.

const (
	// keptAt says when what a page shows was worked out.
	keptAt = "X-Kept-At"

	keepHome  = time.Minute
	keepPages = 5 * time.Minute
)

// keepSeconds reads PAGE_CACHE_SECONDS: how long public pages are kept. "0",
// and nothing set (a test's server), keep nothing.
func keepSeconds(seconds string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(seconds))
	if err != nil || n < 0 {
		n = 0
	}
	return time.Duration(n) * time.Second
}

// KeepsPages says whether anything of a page is to be answered from memory.
func KeepsPages(cfg config.Config) bool { return keepSeconds(cfg.PageCacheSeconds) > 0 }

// briefly answers and lets the visitor's own browser keep the answer for as
// long as public pages are kept, at most a minute, so that going from one of
// the plaza's pages to the next does not ask the same again: the channels a
// country has, the cities, the categories (docs/PLAZA_CHANNELS_PERF_DESIGN.md
// SP18). Only for what is the same for everyone; signed in: not for a list
// that shows what is theirs.
func (s *Server) briefly(c *gin.Context, out any, err error) {
	if d := min(keepSeconds(s.Cfg.PageCacheSeconds), time.Minute); err == nil && d > 0 {
		c.Header("Cache-Control", "private, max-age="+strconv.Itoa(int(d.Seconds())))
		c.Header("Vary", "Cookie, Accept-Language")
	}
	reply(c, out, err)
}

// answers keeps pages' answers as they are sent, by who asks and what for.
type answers = keep.Store[json.RawMessage]

// newAnswers keeps answers for a time, or none when the public pages' cache
// is off too: that is the one switch for tests and for looking into a fault.
func newAnswers(d time.Duration, pageSeconds string) *answers {
	if keepSeconds(pageSeconds) == 0 {
		d = 0
	}
	return keep.New[json.RawMessage](d, 500)
}

// kept answers from memory what this person asked with this address, or
// reads it. Who they are and what they may see (more of it in of, such as the
// head office's scope) is part of what it is kept by: a role that changed
// asks anew. read must not use c, which gin uses again for another request
// while read may still run for others that wait.
func (s *Server) kept(c *gin.Context, in *answers, read func(context.Context) (any, error), of ...any) {
	u := currentUser(c)
	may, _ := json.Marshal([]any{u, of})
	// not as it is: it has their phone number, and a key may get into a log
	sum := sha256.Sum256(may)
	q := c.Request.URL.Query()
	fresh := q.Get("fresh") == "1"
	q.Del("fresh")
	key := strings.Join(append(keptBy(c, u), hex.EncodeToString(sum[:]), c.Request.URL.Path+"?"+q.Encode()), "|")
	get := in.Get
	if fresh {
		get = in.Fresh
	}
	body, at, err := get(c, key, func(ctx context.Context) (json.RawMessage, error) {
		v, err := read(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.Header(keptAt, at.UTC().Format(time.RFC3339))
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

// keptBy is whose an answer is and what it is about, by which a change
// forgets it: the person, and the store or the head office in the address.
func keptBy(c *gin.Context, u *app.User) []string {
	by := []string{"", "u" + strconv.FormatInt(u.ID, 10)}
	for _, of := range []string{"bid", "mid"} {
		if id := c.Param(of); id != "" {
			by = append(by, of+id)
		}
	}
	return by
}

// forgetKept drops what was worked out before a person's change: theirs, so
// that they see what they just did, and everybody's of that store; all there
// is after a change by the platform. Here and in the other processes, where
// their next page may come from (review bea0966 B58-5).
func (s *Server) forgetKept(c *gin.Context, u *app.User) {
	if s.keepsNothing {
		return
	}
	var by []string
	if !u.IsPlatformAdmin {
		by = keptBy(c, u)[1:]
		if len(by) == 1 {
			if !changesStore(c.FullPath()) {
				s.forgetKeptOf(by)
				return
			}
			// an order's address does not say whose store it is: one of theirs
			for _, r := range u.Roles {
				if of := "bid" + strconv.FormatInt(r.BranchID, 10); !slices.Contains(by, of) {
					by = append(by, of)
				}
			}
		}
		if len(by) > forgetMost {
			by = nil
		}
	}
	s.forgetKeptOf(by)
	s.App.TellForget(context.WithoutCancel(c), by...)
}

// changesStore: whether a write whose address names no store (an order's, a
// bill's, a delivery's) may change what a store's kept pages show. The rest
// is the person's own: where a rider is comes every few seconds, and would
// have left their store's pages never kept.
func changesStore(route string) bool {
	route = strings.TrimPrefix(route, "/api/v1")
	return slices.ContainsFunc([]string{"/merchant/", "/kitchen/", "/rider/tasks/"}, func(p string) bool { return strings.HasPrefix(route, p) })
}

// forgetMost is of how many people and stores it is said at once; more, and
// all is forgotten.
const forgetMost = 200

// forgetKeptOf drops the answers of these people and stores (nil: all).
func (s *Server) forgetKeptOf(by []string) {
	if by == nil {
		s.forgetAllKept()
		return
	}
	old := func(key string) bool {
		return slices.ContainsFunc(by, func(x string) bool { return strings.Contains(key, "|"+x+"|") })
	}
	s.home.Forget(old)
	s.overviews.Forget(old)
}

func (s *Server) forgetAllKept() {
	s.home.Forget(nil)
	s.overviews.Forget(nil)
	s.App.PlazaChanged()
}

// heard is told of the events of every process.
func (s *Server) heard(ev app.Event, missed bool) {
	s.App.HeardUsers(ev, missed)
	if ev.Forget || missed {
		s.forgetAllKept()
	} else if len(ev.ForgetOf) > 0 {
		s.forgetKeptOf(ev.ForgetOf)
	}
}
