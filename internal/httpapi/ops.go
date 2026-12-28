package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/media"
)

// The platform's own API (docs/OPS_API_DESIGN.md §5, §16): the scripts that
// fill a new city sign in with a platform's ops key (hm_ops_…). The door is
// the open API's: the same wrong-key lock, request log and busy check, with
// the key's own buckets, and the first to wait when the server is busy
// (YY5). What it does goes through the same functions as the customers'
// pages, as one of the platform's accounts (运营号).

// opsShedP95: the ops keys wait already when the last minute's calls are
// this slow, before anyone else does (YY5: lowest of all).
const opsShedP95 = 500 * time.Millisecond

// opsRoute is one route of the platform's API.
type opsRoute struct {
	Method, Path, Class, Perm, Summary string
}

type opsCached struct {
	key *app.OpsKey
	err error
	at  time.Time
}

// opsSlot is where an ops key's calls at work and last use are kept beside
// the merchants' keys (positive) and the partners' (negative).
func opsSlot(id int64) int64 { return -(1 << 40) - id }

func (s *Server) opsHandle(g *gin.RouterGroup, method, path, class, perm, summary string, h gin.HandlerFunc) {
	r := opsRoute{Method: method, Path: "/ops/v1" + path, Class: class, Perm: perm, Summary: summary}
	s.open.ops[method+" "+r.Path] = r
	s.open.opsList = append(s.open.opsList, r)
	g.Handle(method, path, h)
}

func (s *Server) opsRoutes(r *gin.Engine) {
	g := r.Group("/ops/v1", s.opsDoor)
	s.opsHandle(g, "GET", "/me", classRead, "", "This key: its permissions, accounts and what it used today", s.opsMe)
	s.opsHandle(g, "GET", "/plazas", classRead, "", "The cities of the plaza", s.opsPlazas)
	s.opsHandle(g, "GET", "/openapi.json", classRead, "", "This description", s.opsAPIDoc)
	// the accounts (YY11–YY24)
	s.opsHandle(g, "GET", "/accounts", classRead, "accounts", "The accounts of the platform this key writes as", s.opsAccounts)
	s.opsHandle(g, "POST", "/accounts/batch", classWrite, "accounts", "Make up to 100 accounts; validate_only checks them only", s.opsCreateAccounts)
	s.opsHandle(g, "GET", "/accounts/:id", classRead, "accounts", "One account", s.opsAccount)
	s.opsHandle(g, "PATCH", "/accounts/:id", classWrite, "accounts", "Change an account: its name once in 30 days, its label, city, intro", s.opsPatchAccount)
	s.opsHandle(g, "POST", "/accounts/:id/pause", classWrite, "accounts", "Pause an account: it writes nothing, what it wrote stays", s.opsAccountState("pause"))
	s.opsHandle(g, "POST", "/accounts/:id/resume", classWrite, "accounts", "Let a paused account write again", s.opsAccountState("resume"))
	s.opsHandle(g, "DELETE", "/accounts/:id", classWrite, "accounts", "Close an account: what it wrote is taken down", s.opsAccountState("close"))
	// following (YY17)
	s.opsHandle(g, "GET", "/accounts/:id/follows", classRead, "comment", "Whom the account follows", s.opsFollows)
	s.opsHandle(g, "PUT", "/accounts/:id/follows/:handle", classWrite, "comment", "Follow a customer as the account", s.opsFollowPerson(true))
	s.opsHandle(g, "DELETE", "/accounts/:id/follows/:handle", classWrite, "comment", "Stop following a customer", s.opsFollowPerson(false))
	s.opsHandle(g, "PUT", "/accounts/:id/stores/:slug", classWrite, "comment", "Follow a store as the account", s.opsFollowStore(true))
	s.opsHandle(g, "DELETE", "/accounts/:id/stores/:slug", classWrite, "comment", "Stop following a store", s.opsFollowStore(false))
	// reading (YY25, YY26)
	s.opsHandle(g, "GET", "/feed", classRead, "feed", "A page of a city's plaza, as a customer signed in reads it", s.opsFeed)
	s.opsHandle(g, "GET", "/posts/:id", classRead, "feed", "One post with its comments", s.opsPost)
	s.opsHandle(g, "GET", "/inbox", classRead, "feed", "Comments under the accounts' posts and answers to their comments; since= the next the last read answered", s.opsInbox)
	// commenting (YY27–YY33)
	s.opsHandle(g, "POST", "/posts/:id/comments", classWrite, "comment", "Write a comment as an account", s.opsComment)
	s.opsHandle(g, "DELETE", "/comments/:id", classWrite, "comment", "Take down a comment of an account", s.opsDeleteComment)
	// posting (YY34–YY48, §13)
	s.opsHandle(g, "GET", "/sources", classRead, "", "The sources a post or an entry may name now", s.opsSources)
	s.opsHandle(g, "GET", "/plazas/:id/today", classRead, "post", "How many posts the accounts wrote in a city today, and may", s.opsCityToday)
	s.opsHandle(g, "POST", "/posts", classWrite, "post", "Write a post as an account; publish_at puts it off", s.opsCreatePost)
	s.opsHandle(g, "PATCH", "/posts/:id", classWrite, "post", "Change the words of a post of an account", s.opsEditPost)
	s.opsHandle(g, "DELETE", "/posts/:id", classWrite, "post", "Take down a post of an account", s.opsDeletePost)
	// pictures and videos (YY43–YY45), the accounts' faces (YY14)
	s.opsHandle(g, "POST", "/photos", classWrite, "post", "Send a picture for an account's posts (the body: JPEG, PNG, WebP or GIF, 10 MB at most; as= the account)", s.opsPhoto)
	s.opsHandle(g, "PUT", "/accounts/:id/avatar", classWrite, "accounts", "Give an account its face (the body: a picture, 10 MB at most)", s.opsAvatar)
	s.opsHandle(g, "POST", "/videos", classWrite, "post", "Write a video down before its pieces are sent (route copy or raw)", s.opsBeginVideo)
	s.opsHandle(g, "GET", "/videos/:id", classRead, "post", "A video and how far it is", s.videoOf(s.opsVideoActor))
	s.opsHandle(g, "DELETE", "/videos/:id", classWrite, "post", "Give a video up", s.cancelVideo(s.opsVideoActor))
	s.opsHandle(g, "POST", "/videos/:id/parts", classWrite, "post", "Where to send pieces of the video", s.videoParts(s.opsVideoActor))
	s.opsHandle(g, "PUT", "/videos/:id/parts/:n", classWrite, "post", "Send a piece through this server (the body; 40 MB at most)", s.putVideoPart(s.opsVideoActor))
	s.opsHandle(g, "POST", "/videos/:id/parts/:n/done", classWrite, "post", "A piece sent to the object store", s.videoPartDone(s.opsVideoActor))
	s.opsHandle(g, "POST", "/videos/:id/finish", classWrite, "post", "Every piece is sent: make the video", s.finishVideo(s.opsVideoActor))
	// batches (YY34, YY40)
	s.opsHandle(g, "POST", "/jobs", classWrite, "", "Start a batch (kind posts: post; directory: directory; news_leads: news): up to 100 items, or a JSONL file of 2,000 (Content-Type application/x-ndjson)", s.opsCreateJob)
	s.opsHandle(g, "GET", "/jobs", classRead, "", "The key's batches, newest first; before= the last one read", s.opsJobs)
	s.opsHandle(g, "GET", "/jobs/:id", classRead, "", "A batch and how far it is", s.opsJob)
	s.opsHandle(g, "GET", "/jobs/:id/items", classRead, "", "A batch's items and what came of each; status= only one result", s.opsJobItems)
	s.opsHandle(g, "POST", "/jobs/:id/cancel", classWrite, "", "Stop a batch: what is not written is not, what is stays", s.opsCancelJob)
	// private chats (YY51–YY60)
	s.opsChatRoutes(g)
	// the directory (YY61–YY70)
	s.opsDirectoryRoutes(g)
	// the news (YY71–YY79)
	s.opsNewsRoutes(g)
	// the rates (YY80–YY88)
	s.fxOpsRoutes(g)
}

func opsKeyOf(c *gin.Context) *app.OpsKey {
	if oc := openCtx(c); oc != nil {
		return oc.ops
	}
	return nil
}

// opsRulesNow are the platform's numbers, read again when older than half a minute.
func (s *Server) opsRulesNow(ctx context.Context) app.OpsRules {
	r := s.open.opsRules.Load()
	if r == nil || time.Since(time.Unix(0, s.open.opsRulesAt.Load())) > 30*time.Second {
		if n, err := s.App.OpsRulesOf(ctx); err == nil {
			s.open.opsRules.Store(&n)
			s.open.opsRulesAt.Store(time.Now().UnixNano())
			return n
		}
		if r == nil {
			n, _ := s.App.OpsRulesOf(context.WithoutCancel(ctx))
			return n
		}
	}
	return *r
}

// ForgetOpsRules has the numbers read again at the next call.
func (s *Server) ForgetOpsRules() { s.open.opsRulesAt.Store(0) }

// opsDoor is the middleware of /ops/v1: record, sign in, permission, limit.
func (s *Server) opsDoor(c *gin.Context) {
	start := time.Now()
	c.Header("Hippo-Api-Version", "v1")
	c.Header("Cache-Control", "no-store")
	route := c.FullPath()
	r, known := s.open.ops[c.Request.Method+" "+route]
	oc := s.openRecord(c, start, route)
	defer oc.done()
	if !known {
		c.Next()
		return
	}
	ip := c.ClientIP()
	if wait := s.open.fails.locked(ip, start); wait > 0 {
		oc.layer = "auth"
		openTooMany(c, "auth", wait, "too many wrong keys from this address; try again later")
		return
	}
	token := bearer(c)
	if token == "" {
		s.open.fails.add(ip, start)
		fail(c, app.Err(http.StatusUnauthorized, "UNAUTHENTICATED", "send your key as Authorization: Bearer hm_ops_…"))
		return
	}
	k, err := s.opsKeyFor(c, token)
	if err != nil {
		var kr *app.OpsKeyRefusal
		if errors.As(err, &kr) {
			oc.opsRefused = kr
		}
		if app.OpsKeyGuess(err) {
			s.open.fails.add(ip, start)
		}
		fail(c, err)
		return
	}
	// the addresses first: a key from anywhere else does nothing (YY4)
	if !k.AllowsIP(ip) {
		// written down under the key, not against its limits: a key that got
		// out showed no call at all (review bea0966 B54a-15)
		no := app.ErrD(http.StatusForbidden, "IP_NOT_ALLOWED", "the key may not be used from this address", map[string]any{"ip": ip})
		oc.opsRefused = &app.OpsKeyRefusal{Err: no, KeyID: k.ID}
		fail(c, no)
		return
	}
	oc.ops = k
	s.touchOpsKey(c, k.ID, ip, start)
	if r.Perm != "" && !k.Can(r.Perm) {
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this key may not do this", map[string]any{"perm": r.Perm}))
		return
	}
	// busy: the platform's own scripts are the first to wait (YY5)
	if s.openBusy(c.Request.Context()) || s.open.latency.slowOver(time.Now(), opsShedP95) {
		oc.layer = "busy"
		c.Header("Retry-After", strconv.Itoa(openShedWait))
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a few seconds",
			map[string]any{"retry_after": openShedWait}))
		return
	}
	rules := s.opsRulesNow(c)
	// the platform's switch: reads go on, writes wait (YY10)
	if rules.Off && r.Class == classWrite {
		fail(c, app.ErrOpsOff)
		return
	}
	if !s.opsLimit(c, oc, k, r.Class, rules, start) {
		return
	}
	share := 1
	if s.OpenStats != nil {
		share = s.OpenStats.Instances()
	}
	running := rules.Running
	if k.Mode == "test" {
		running = max(1, running/2)
	}
	release, full := s.open.enter(opsSlot(k.ID), max(1, running/share), max(1, int(s.App.DB.Config().MaxConns)/4))
	switch full {
	case "concurrent":
		oc.layer, oc.remaining = "concurrent", intp(0)
		openTooMany(c, "concurrent", 1, "too many calls of this key at once; wait for one to finish")
		return
	case "busy":
		oc.layer = "busy"
		c.Header("Retry-After", "1")
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a second",
			map[string]any{"retry_after": 1}))
		return
	}
	defer release()
	big := opsBigOf(c.Request.Method, route)
	// slow by what it is: it says nothing of how busy the site is (review
	// bea0966 B54a-11: a video sent in pieces had the stores' calls told to
	// wait)
	oc.heavy = big.wait > 0
	ctx, cancel := context.WithTimeout(c.Request.Context(), max(openTimeout, big.wait))
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	// every write carries its Idempotency-Key (YY8), but a piece of a
	// video: the same piece sent again is the same piece
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && !big.noIdem {
		finish, ok := s.idemOf(c, oc, opsSlot(k.ID))
		if !ok {
			return
		}
		defer finish()
	}
	c.Next()
}

// opsBig is a route that takes more than a JSON body, or longer than a
// call is given: a file of a batch, a picture, a piece of a video, a post
// whose pictures are fetched from a source's site.
type opsBig struct {
	bytes  int64
	wait   time.Duration
	noIdem bool
}

func opsBigOf(method, route string) opsBig {
	switch method + " " + route {
	case "POST /ops/v1/jobs":
		return opsBig{bytes: app.OpsJobFileBytes, wait: 30 * time.Second}
	case "POST /ops/v1/photos", "PUT /ops/v1/accounts/:id/avatar", "POST /ops/v1/news/images":
		return opsBig{bytes: media.PictureInMax, wait: time.Minute}
	case "POST /ops/v1/posts":
		return opsBig{bytes: 1 << 20, wait: 2 * time.Minute}
	case "PUT /ops/v1/videos/:id/parts/:n":
		return opsBig{bytes: app.VideoPartMax, wait: 3 * time.Minute, noIdem: true}
	}
	return opsBig{bytes: 1 << 20}
}

// opsLimit takes the call from the key's day and its bucket of reads or
// writes a second (YY5); it answers 429 and returns false when one is used up.
func (s *Server) opsLimit(c *gin.Context, oc *openContext, k *app.OpsKey, class string, rules app.OpsRules, now time.Time) bool {
	share := float64(1)
	if s.OpenStats != nil {
		share = float64(s.OpenStats.Instances())
	}
	daily, rate := rules.Daily, rules.Read
	if class == classWrite {
		rate = rules.Write
	}
	if k.Mode == "test" {
		daily, rate = max(1, daily/2), max(1, rate/2)
	}
	used := 0
	if s.OpenStats != nil {
		used = s.OpenStats.OpsUsed(k.ID)
	}
	untilDay := secondsToMidnight("Asia/Manila", now)
	if daily > 0 && used >= daily {
		oc.layer, oc.remaining = "day", intp(0)
		openTooMany(c, "day", untilDay, "the key used its calls of today")
		return false
	}
	burst := math.Max(1, float64(rate*2)/share)
	ok, left, wait, full := s.open.buckets.take(fmt.Sprintf("o%d:%s", k.ID, class), float64(rate)/share, burst, now)
	if !ok {
		oc.layer, oc.remaining = class, intp(0)
		openTooMany(c, class, wait, "too many requests, slow down")
		return false
	}
	oc.remaining = intp(left)
	c.Header("RateLimit-Policy", fmt.Sprintf(`"%s";q=%d;w=%d, "day";q=%d;w=86400`, class, int(burst), max(1, int(math.Ceil(burst/float64(rate)))), daily))
	c.Header("RateLimit", rateLimitItem(class, left, full)+", "+rateLimitItem("day", max(0, daily-used-1), untilDay))
	return true
}

// opsKeyFor looks the key up, or takes what was looked up lately.
func (s *Server) opsKeyFor(ctx context.Context, token string) (*app.OpsKey, error) {
	h := sha256.Sum256([]byte("o:" + token))
	now := time.Now()
	s.open.mu.Lock()
	if cached, ok := s.open.opsKeys[h]; ok && now.Sub(cached.at) < openCallerTTL {
		s.open.mu.Unlock()
		return cached.key, cached.err
	}
	s.open.mu.Unlock()
	k, err := s.App.OpsKeyByToken(ctx, token)
	var ae *app.Error
	if err != nil && !errors.As(err, &ae) {
		return nil, err
	}
	if app.OpsKeyGuess(err) {
		return nil, err // none of ours: not kept
	}
	s.open.mu.Lock()
	if len(s.open.opsKeys) >= 1000 {
		for x, v := range s.open.opsKeys {
			if now.Sub(v.at) >= openCallerTTL {
				delete(s.open.opsKeys, x)
			}
		}
	}
	if len(s.open.opsKeys) < 1000 {
		s.open.opsKeys[h] = opsCached{key: k, err: err, at: now}
	}
	s.open.mu.Unlock()
	return k, err
}

// ForgetOpsKey drops what this process remembers of an ops key, after the
// platform changed, renewed, paused or revoked it.
func (s *Server) ForgetOpsKey(id int64) {
	s.open.mu.Lock()
	defer s.open.mu.Unlock()
	for h, c := range s.open.opsKeys {
		if c.key == nil || c.key.ID == id {
			delete(s.open.opsKeys, h)
		}
	}
}

// touchOpsKey notes the key's last use, at most once a minute.
func (s *Server) touchOpsKey(ctx context.Context, id int64, ip string, now time.Time) {
	slot := opsSlot(id)
	s.open.mu.Lock()
	due := now.Sub(s.open.touched[slot]) >= time.Minute
	if due {
		s.open.touched[slot] = now
	}
	s.open.mu.Unlock()
	if due {
		_ = s.App.TouchOpsKey(context.WithoutCancel(ctx), id, ip)
	}
}

// ---- the routes ----

func (s *Server) opsMe(c *gin.Context) {
	k := opsKeyOf(c)
	used := 0
	if s.OpenStats != nil {
		used = s.OpenStats.OpsUsed(k.ID)
	}
	rules := s.opsRulesNow(c)
	c.JSON(http.StatusOK, gin.H{"key": gin.H{"id": k.ID, "name": k.Name, "mode": k.Mode, "hint": k.Hint, "perms": k.Perms,
		"account_ids": k.AccountIDs, "plaza_ids": k.PlazaIDs, "expires_at": k.ExpiresAt},
		"today": gin.H{"calls": used, "max": rules.Daily}, "rules": rules})
}

func (s *Server) opsPlazas(c *gin.Context) {
	l, err := s.App.OpsPlazas(c, c.Query("country"))
	reply(c, gin.H{"plazas": l}, err)
}

func (s *Server) opsAccounts(c *gin.Context) {
	l, more, err := s.App.OpsAccounts(c, opsKeyOf(c), app.OpsAccountFilter{PlazaID: queryInt(c, "plaza_id"), State: c.Query("state"),
		Q: c.Query("q"), Offset: int(queryInt(c, "offset"))})
	reply(c, gin.H{"accounts": l, "more": more}, err)
}

func (s *Server) opsCreateAccounts(c *gin.Context) {
	var in struct {
		Accounts     []app.OpsAccountIn `json:"accounts"`
		ValidateOnly bool               `json:"validate_only"`
	}
	if !bind(c, &in) {
		return
	}
	l, err := s.App.OpsCreateAccounts(c, opsKeyOf(c), in.Accounts, in.ValidateOnly)
	if err != nil {
		fail(c, err)
		return
	}
	made, failed := 0, 0
	for _, r := range l {
		if r.OK {
			made++
		} else {
			failed++
		}
	}
	c.JSON(http.StatusOK, gin.H{"results": l, "ok": made, "failed": failed, "validate_only": in.ValidateOnly})
}

func (s *Server) opsAccount(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	o, err := s.App.OpsAccountOf(c, opsKeyOf(c), id)
	reply(c, gin.H{"account": o}, err)
}

func (s *Server) opsPatchAccount(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OpsAccountPatch
	if !bind(c, &in) {
		return
	}
	o, err := s.App.OpsPatchAccount(c, opsKeyOf(c), nil, id, in)
	reply(c, gin.H{"account": o}, err)
}

func (s *Server) opsAccountState(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		var in struct {
			Reason string `json:"reason"`
		}
		// -1: sent without its length (chunked); it was taken for none, and
		// the reason lost (review bea0966 B54a-24)
		if c.Request.ContentLength != 0 {
			raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
			if err != nil {
				fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
				return
			}
			if len(bytes.TrimSpace(raw)) > 0 {
				c.Request.Body = io.NopCloser(bytes.NewReader(raw))
				if !bind(c, &in) {
					return
				}
			}
		}
		o, err := s.App.OpsAccountState(c, opsKeyOf(c), nil, id, action, in.Reason)
		reply(c, gin.H{"account": o}, err)
	}
}

func (s *Server) opsFollows(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	l, more, err := s.App.OpsFollows(c, opsKeyOf(c), id, int(queryInt(c, "offset")))
	reply(c, gin.H{"follows": l, "more": more}, err)
}

func (s *Server) opsFollowPerson(on bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		st, err := s.App.OpsFollowPerson(c, opsKeyOf(c), id, c.Param("handle"), on)
		reply(c, st, err)
	}
}

func (s *Server) opsFollowStore(on bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		st, err := s.App.OpsFollowStore(c, opsKeyOf(c), id, c.Param("slug"), on)
		reply(c, st, err)
	}
}

func (s *Server) opsFeed(c *gin.Context) {
	plaza := queryInt(c, "plaza_id")
	if plaza == 0 {
		fail(c, app.OpenFieldError("plaza_id", "which city of the plaza"))
		return
	}
	p, err := s.App.OpsFeed(c, opsKeyOf(c), plaza, queryInt(c, "as"), c.Query("tab"), int(queryInt(c, "offset")), opsLang(c))
	reply(c, p, err)
}

func (s *Server) opsPost(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	p, err := s.App.OpsPostOf(c, opsKeyOf(c), id, queryInt(c, "as"), opsLang(c))
	reply(c, gin.H{"post": p}, err)
}

func (s *Server) opsInbox(c *gin.Context) {
	l, next, more, err := s.App.OpsInbox(c, opsKeyOf(c), queryInt(c, "since"))
	reply(c, gin.H{"items": l, "next": next, "more": more}, err)
}

func (s *Server) opsComment(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OpsCommentIn
	if !bind(c, &in) {
		return
	}
	saved, err := s.App.OpsComment(c, opsKeyOf(c), id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"comment": saved})
}

func (s *Server) opsDeleteComment(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	ok(c, s.App.OpsDeleteComment(c, opsKeyOf(c), id))
}

func (s *Server) opsSources(c *gin.Context) {
	l, err := s.App.OpsSources(c, false)
	reply(c, gin.H{"sources": l}, err)
}

func (s *Server) opsCityToday(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	d, err := s.App.OpsCityToday(c, id)
	reply(c, gin.H{"today": d}, err)
}

func (s *Server) opsCreatePost(c *gin.Context) {
	var in app.OpsPostIn
	if !bind(c, &in) {
		return
	}
	saved, err := s.App.OpsCreatePost(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	status := http.StatusCreated
	if saved.Existing {
		status = http.StatusOK
	}
	c.JSON(status, gin.H{"post": saved})
}

func (s *Server) opsEditPost(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OpsPostPatch
	if !bind(c, &in) {
		return
	}
	saved, err := s.App.OpsEditPost(c, opsKeyOf(c), id, in)
	reply(c, gin.H{"post": saved}, err)
}

func (s *Server) opsDeletePost(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	ok(c, s.App.OpsDeletePost(c, opsKeyOf(c), id))
}

// opsBody is the request's body as a picture is sent.
func opsBody(c *gin.Context) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, media.PictureInMax+1))
	if err != nil || len(body) > media.PictureInMax {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "a picture is 10 MB at most"))
		return nil, false
	}
	return body, true
}

func (s *Server) opsPhoto(c *gin.Context) {
	body, ok := opsBody(c)
	if !ok {
		return
	}
	p, err := s.App.OpsSavePhoto(c, opsKeyOf(c), queryInt(c, "as"), body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"photo": p})
}

func (s *Server) opsAvatar(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	body, ok := opsBody(c)
	if !ok {
		return
	}
	o, err := s.App.OpsSaveAvatar(c, opsKeyOf(c), id, body)
	reply(c, gin.H{"account": o}, err)
}

func (s *Server) opsBeginVideo(c *gin.Context) {
	var in app.OpsVideoIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.OpsBeginVideo(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, v)
}

// opsVideoActor: the video is one of an account the key writes as.
func (s *Server) opsVideoActor(c *gin.Context) (app.UploadActor, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return app.UploadActor{}, false
	}
	by, err := s.App.OpsVideoActor(c, opsKeyOf(c), id)
	if err != nil {
		fail(c, err)
		return by, false
	}
	return by, true
}

// opsCreateJob takes a batch as JSON ({"kind", "items", …}) or as a JSONL
// file of items with the rest in the address (kind, validate_only, note,
// publish_at, spread_from, spread_to).
func (s *Server) opsCreateJob(c *gin.Context) {
	var in app.OpsJobIn
	file := strings.HasPrefix(c.ContentType(), "application/x-ndjson") || strings.HasPrefix(c.ContentType(), "application/jsonl")
	if file {
		in = app.OpsJobIn{Kind: c.Query("kind"), Note: c.Query("note")}
		var err error
		if v := c.Query("validate_only"); v != "" {
			// 1, True: a check too, never taken for a batch to write (review bea0966 B54a-7)
			if in.ValidateOnly, err = strconv.ParseBool(v); err != nil {
				fail(c, app.OpenFieldError("validate_only", "true or false"))
				return
			}
		}
		switch in.Kind {
		case "directory":
			in.Entries, err = app.ParseOpsYpFile(c.Request.Body)
		case "news_leads":
			in.Leads, err = app.ParseOpsLeadFile(c.Request.Body)
		default:
			in.Items, err = app.ParseOpsJobFile(c.Request.Body)
		}
		if err != nil {
			fail(c, err)
			return
		}
		at := func(name string) (*time.Time, bool) {
			v := c.Query(name)
			if v == "" {
				return nil, true
			}
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				fail(c, app.OpenFieldError(name, "a time like 2026-01-02T15:04:05+08:00"))
				return nil, false
			}
			return &t, true
		}
		var ok bool
		if in.PublishAt, ok = at("publish_at"); !ok {
			return
		}
		from, ok := at("spread_from")
		if !ok {
			return
		}
		to, ok := at("spread_to")
		if !ok {
			return
		}
		if (from == nil) != (to == nil) {
			fail(c, app.OpenFieldError("spread", "spread_from and spread_to together"))
			return
		}
		if from != nil {
			in.Spread = &app.OpsSpread{From: *from, To: *to}
		}
	} else if !bind(c, &in) {
		return
	}
	j, err := s.App.OpsCreateJob(c, opsKeyOf(c), in, file)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"job": j})
}

func (s *Server) opsJobs(c *gin.Context) {
	l, more, err := s.App.OpsJobs(c, opsKeyOf(c), queryInt(c, "before"), int(queryInt(c, "offset")))
	reply(c, gin.H{"jobs": l, "more": more}, err)
}

func (s *Server) opsJob(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	j, err := s.App.OpsJobOf(c, opsKeyOf(c), id)
	reply(c, gin.H{"job": j}, err)
}

func (s *Server) opsJobItems(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	l, more, err := s.App.OpsJobItems(c, opsKeyOf(c), id, c.Query("status"), int(queryInt(c, "offset")))
	reply(c, gin.H{"items": l, "more": more}, err)
}

func (s *Server) opsCancelJob(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	j, err := s.App.OpsCancelJob(c, opsKeyOf(c), id)
	reply(c, gin.H{"job": j}, err)
}

// opsLang is the language the key reads in: ?lang=, else Chinese.
func opsLang(c *gin.Context) string {
	if l := c.Query("lang"); app.IsLang(l) {
		return l
	}
	return "zh"
}

// ---- the platform's back office: 开放平台 → 运营密钥, 社区 → 冷启动 ----

func (s *Server) opsAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/ops/keys", s.adminOpsKeys)
	admin.POST("/ops/keys", s.adminCreateOpsKey)
	admin.GET("/ops/keys/:kid", s.adminOpsKey)
	admin.PUT("/ops/keys/:kid", s.adminUpdateOpsKey)
	admin.POST("/ops/keys/:kid/renew", s.adminRenewOpsKey)
	admin.POST("/ops/keys/:kid/:action", s.adminOpsKeyAction) // pause, resume, revoke
	admin.GET("/ops/accounts", s.adminOpsAccounts)
	admin.GET("/ops/accounts/:cid", s.adminOpsAccount)
	admin.PATCH("/ops/accounts/:cid", s.adminPatchOpsAccount)
	admin.POST("/ops/accounts/:cid/:action", s.adminOpsAccountState) // pause, resume, close
	admin.GET("/ops/actions", s.adminOpsActions)
	admin.GET("/ops/rules", s.adminOpsRules)
	admin.PUT("/ops/rules", s.adminSaveOpsRules)
	admin.GET("/ops/sources", s.adminOpsSources)
	admin.POST("/ops/sources", s.adminSaveOpsSource)
	admin.PUT("/ops/sources/:sid", s.adminSaveOpsSource)
	admin.POST("/ops/sources/:sid/:action", s.adminOpsSourceOff) // off, on
	admin.GET("/ops/posts", s.adminOpsPosts)
	admin.GET("/ops/plazas/:pid/today", s.adminOpsCityToday)
	admin.GET("/ops/jobs", s.adminOpsJobs)
	admin.GET("/ops/jobs/:jid", s.adminOpsJob)
	admin.GET("/ops/jobs/:jid/items", s.adminOpsJobItems)
	admin.POST("/ops/jobs/:jid/cancel", s.adminOpsCancelJob)
	admin.PUT("/ops/keys/:kid/webhook", s.adminSetOpsWebhook)
	admin.GET("/ops/keys/:kid/callbacks", s.adminOpsCallbacks)
	s.opsWatchAdminRoutes(admin)
	s.opsChatAdminRoutes(admin)
	s.opsDirectoryAdminRoutes(admin)
	admin.GET("/ops/news", s.adminOpsNews)
}

// The back office sees every key's batches, and stops any.
func (s *Server) adminOpsJobs(c *gin.Context) {
	l, more, err := s.App.OpsJobs(c, nil, queryInt(c, "before"), 0)
	reply(c, gin.H{"jobs": l, "more": more}, err)
}

func (s *Server) adminOpsJob(c *gin.Context) {
	id, ok := idParam(c, "jid")
	if !ok {
		return
	}
	j, err := s.App.OpsJobOf(c, nil, id)
	reply(c, gin.H{"job": j}, err)
}

func (s *Server) adminOpsJobItems(c *gin.Context) {
	id, ok := idParam(c, "jid")
	if !ok {
		return
	}
	l, more, err := s.App.OpsJobItems(c, nil, id, c.Query("status"), int(queryInt(c, "offset")))
	reply(c, gin.H{"items": l, "more": more}, err)
}

func (s *Server) adminOpsCancelJob(c *gin.Context) {
	id, ok := idParam(c, "jid")
	if !ok {
		return
	}
	j, err := s.App.AdminOpsCancelJob(c, adminActor(c), id)
	reply(c, gin.H{"job": j}, err)
}

// The key's address; the secret is in the answer this once.
func (s *Server) adminSetOpsWebhook(c *gin.Context) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in struct {
		URL      string `json:"url"`
		Renew    bool   `json:"renew"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	k, secret, err := s.App.AdminSetOpsWebhook(c, adminActor(c), id, in.URL, in.Renew, in.Password)
	if err == nil {
		s.ForgetOpsKey(id)
	}
	reply(c, gin.H{"key": k, "secret": secret}, err)
}

func (s *Server) adminOpsCallbacks(c *gin.Context) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	l, err := s.App.AdminOpsCallbacks(c, id)
	reply(c, gin.H{"callbacks": l}, err)
}

func (s *Server) adminOpsSources(c *gin.Context) {
	l, err := s.App.OpsSources(c, true)
	reply(c, gin.H{"sources": l, "kinds": app.OpsSourceKinds, "uses": app.OpsSourceUses}, err)
}

func (s *Server) adminSaveOpsSource(c *gin.Context) {
	var id int64
	if c.Param("sid") != "" {
		var ok bool
		if id, ok = idParam(c, "sid"); !ok {
			return
		}
	}
	var in app.OpsSourceInput
	if !bind(c, &in) {
		return
	}
	src, err := s.App.AdminSaveOpsSource(c, adminActor(c), id, in)
	reply(c, gin.H{"source": src}, err)
}

func (s *Server) adminOpsSourceOff(c *gin.Context) {
	id, ok := idParam(c, "sid")
	if !ok {
		return
	}
	action := c.Param("action")
	if action != "off" && action != "on" {
		fail(c, app.ErrNotFound)
		return
	}
	src, err := s.App.AdminOpsSourceOff(c, adminActor(c), id, action == "off")
	reply(c, gin.H{"source": src}, err)
}

func (s *Server) adminOpsPosts(c *gin.Context) {
	l, more, err := s.App.AdminOpsPosts(c, app.OpsPostFilter{AccountID: queryInt(c, "account_id"), KeyID: queryInt(c, "key_id"),
		PlazaID: queryInt(c, "plaza_id"), SourceID: queryInt(c, "source_id"), Status: c.Query("status"), Before: queryInt(c, "before")})
	reply(c, gin.H{"posts": l, "more": more}, err)
}

func (s *Server) adminOpsCityToday(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	d, err := s.App.OpsCityToday(c, id)
	reply(c, gin.H{"today": d}, err)
}

func (s *Server) adminOpsKeys(c *gin.Context) {
	l, err := s.App.AdminOpsKeys(c)
	reply(c, gin.H{"keys": l, "mode": s.App.OpenKeyMode(), "perms": app.OpsPerms, "max": app.OpsKeyMax}, err)
}

func (s *Server) adminOpsKey(c *gin.Context) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	k, err := s.App.AdminOpsKey(c, id)
	reply(c, gin.H{"key": k}, err)
}

// The key is in the answer this once; only its HMAC is kept.
func (s *Server) adminCreateOpsKey(c *gin.Context) {
	var in app.OpsKeyInput
	if !bind(c, &in) {
		return
	}
	k, token, err := s.App.AdminCreateOpsKey(c, adminActor(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"key": k, "token": token})
}

func (s *Server) adminUpdateOpsKey(c *gin.Context) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in app.OpsKeyInput
	if !bind(c, &in) {
		return
	}
	k, err := s.App.AdminUpdateOpsKey(c, adminActor(c), id, in)
	s.ForgetOpsKey(id)
	reply(c, gin.H{"key": k}, err)
}

func (s *Server) adminRenewOpsKey(c *gin.Context) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	k, token, err := s.App.AdminRenewOpsKey(c, adminActor(c), id, in.Password)
	s.ForgetOpsKey(id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": k, "token": token})
}

func (s *Server) adminOpsKeyAction(c *gin.Context) {
	id, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in struct {
		Reason   string `json:"reason"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	k, err := s.App.AdminOpsKeyAction(c, adminActor(c), id, c.Param("action"), in.Reason, in.Password)
	s.ForgetOpsKey(id)
	reply(c, gin.H{"key": k}, err)
}

func (s *Server) adminOpsAccounts(c *gin.Context) {
	l, more, err := s.App.OpsAccounts(c, nil, app.OpsAccountFilter{PlazaID: queryInt(c, "plaza_id"), State: c.Query("state"),
		Q: c.Query("q"), Offset: int(queryInt(c, "offset"))})
	if err != nil {
		fail(c, err)
		return
	}
	total, err := s.App.OpsAccountTotal(c)
	if err != nil {
		fail(c, err)
		return
	}
	rules, err := s.App.OpsRulesOf(c)
	reply(c, gin.H{"accounts": l, "more": more, "total": total, "rules": rules, "label_texts": app.OpsLabelTexts, "team": app.OpsTeam}, err)
}

func (s *Server) adminOpsAccount(c *gin.Context) {
	id, ok := idParam(c, "cid")
	if !ok {
		return
	}
	o, err := s.App.OpsAccountOf(c, nil, id)
	reply(c, gin.H{"account": o}, err)
}

func (s *Server) adminPatchOpsAccount(c *gin.Context) {
	id, ok := idParam(c, "cid")
	if !ok {
		return
	}
	var in app.OpsAccountPatch
	if !bind(c, &in) {
		return
	}
	actor := adminActor(c)
	o, err := s.App.OpsPatchAccount(c, nil, &actor, id, in)
	reply(c, gin.H{"account": o}, err)
}

func (s *Server) adminOpsAccountState(c *gin.Context) {
	id, ok := idParam(c, "cid")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	actor := adminActor(c)
	o, err := s.App.OpsAccountState(c, nil, &actor, id, c.Param("action"), in.Reason)
	reply(c, gin.H{"account": o}, err)
}

func (s *Server) adminOpsActions(c *gin.Context) {
	l, more, err := s.App.AdminOpsActions(c, app.OpsActionFilter{KeyID: queryInt(c, "key_id"), AccountID: queryInt(c, "account_id"),
		Action: c.Query("action"), Before: queryInt(c, "before")})
	reply(c, gin.H{"actions": l, "more": more}, err)
}

func (s *Server) adminOpsRules(c *gin.Context) {
	r, err := s.App.OpsRulesOf(c)
	reply(c, gin.H{"rules": r}, err)
}

func (s *Server) adminSaveOpsRules(c *gin.Context) {
	// only what is said changes
	var in json.RawMessage
	if !bind(c, &in) {
		return
	}
	r, err := s.App.AdminChangeOpsRules(c, adminActor(c), in)
	s.ForgetOpsRules()
	reply(c, gin.H{"rules": r}, err)
}
