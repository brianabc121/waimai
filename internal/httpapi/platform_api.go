package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The delivery platforms' API (docs/OPEN_API_DESIGN.md §5.3, §5.4, §7): a
// partner the platform's admin made signs in with its client id and secret
// for a token of an hour, connects a store with the code the store's owner
// gave it, and pushes the orders its customers placed. The door is the open
// API's: the same wrong-key lock, request log and busy check, with the
// partner's own buckets (§7.9): pushes apart from everything else, each
// store's pushes a minute, and pushes the last to be turned away.

// Classes of the partner's routes.
const (
	classToken = "token" // signing in: no partner yet, by address
	classCalls = "calls" // reads, bindings, status updates
	classPush  = "push"  // a pushed order
)

// pushShedP95 is how slow the last minute's calls are before even pushed
// orders are turned away (§8.5: 非常忙).
const pushShedP95 = 3 * time.Second

// platformRoute is one route of the partner's API.
type platformRoute struct {
	Method, Path, Class, Summary string
	// Body is its JSON body, for the description (openapi.json)
	Body map[string]any
}

func (s *Server) pushRoutes(r *gin.Engine) {
	g := r.Group("/platform/v1", s.platformDoor)
	s.platformHandle(g, "POST", "/oauth/token", classToken, "Your client id and secret for a token of an hour", s.platformToken)
	s.platformHandle(g, "POST", "/bindings", classCalls, "Connect your shop to a store with the code its owner gave you", s.platformBind)
	s.platformHandle(g, "DELETE", "/bindings/:shop", classCalls, "Take your shop off: its orders are no longer taken", s.platformUnbind)
	s.platformHandle(g, "GET", "/stores/:shop/status", classCalls,
		"Open, paused or closed; and whether the store takes orders it delivers itself (store_delivery)", s.platformStoreStatus)
	s.platformHandle(g, "GET", "/stores/:shop/catalog", classCalls, "The shop's goods at their prices on your platform, with our codes",
		s.platformCatalog)
	s.platformHandle(g, "POST", "/orders", classPush, "Push an order your customer placed", s.platformPush)
	s.platformHandle(g, "GET", "/orders/:no", classCalls, "One of your orders: its state and our amounts", s.pushedOrder)
	s.platformHandle(g, "PUT", "/orders/:no", classCalls,
		"Change an order you pushed: send the whole order as it is now with your version number of it (revision), until it is handed over "+
			"(409 ALREADY_DELIVERED after; 422 LINE_REF_NEEDED when its lines were pushed without line_ref; 422 DELIVERY_BY_FIXED when delivery.by differs)",
		s.platformReplace)
	s.platformHandle(g, "POST", "/orders/:no/cancel", classCalls,
		"The customer or the platform called the order off (until your rider, or the store's, left with it)", s.platformCancel)
	s.platformHandle(g, "POST", "/orders/:no/rider", classCalls,
		"Your rider: assigned, arrived, picked up, delivered, failed, or unassigned (no longer coming); another rider_ref is another rider "+
			"(not of an order the store delivers: 409 NOT_PLATFORM_DELIVERY)", s.platformRider)
	s.platformHandle(g, "PATCH", "/orders/:no/delivery", classCalls,
		"Change where an order the store delivers goes, who receives it or its delivery fee, until it is delivered "+
			"(409 NOT_STORE_DELIVERY of an order it does not deliver, 409 EDIT_CLOSED once delivered or called off)", s.platformDelivery)
	s.platformHandle(g, "POST", "/orders/:no/adjustments", classCalls,
		"Money you took back from the store after the order (kind deduction, the default), or money you add to what you owe it (kind credit)",
		s.platformAdjust)
	// the sandbox only: the store's side played, for the callbacks (§10);
	// 404 and out of the description on the live site
	for _, act := range app.SandboxActions {
		s.platformHandle(g, "POST", "/sandbox/orders/:no/"+act, classCalls, sandboxSummary[act], s.platformSandbox(act))
	}
	s.platformBodies()
	// the description, read without a token (docs/OPEN_API_DESIGN.md §6.9)
	r.GET("/platform/v1/openapi.json", s.platformAPIDoc)
}

func (s *Server) platformHandle(g *gin.RouterGroup, method, path, class, summary string, h gin.HandlerFunc) {
	full := "/platform/v1" + path
	s.open.platform[method+" "+full] = platformRoute{Method: method, Path: full, Class: class, Summary: summary}
	g.Handle(method, path, h)
}

// platformBodies describes what each write takes, for openapi.json and the
// developers' page.
func (s *Server) platformBodies() {
	obj := specObj
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	cents := func(d string) map[string]any {
		return map[string]any{"type": "integer", "description": d + ", in cents"}
	}
	when := func(d string) map[string]any {
		return map[string]any{"type": "string", "format": "date-time", "description": d}
	}
	option := obj(map[string]any{"ref": str("your option's id"), "code": str("our option's code, when you have it"),
		"name": str("as your customer saw it"), "qty": map[string]any{"type": "integer", "default": 1},
		"price": cents("what it added, already in the line's unit price")}, "name")
	line := obj(map[string]any{"line_ref": str("your id of this line in this order, at most 60 characters: a changed order (PUT) names by it " +
		"the line that is still the same. Every line has one, each its own, or none has; an order pushed without them cannot be changed"),
		"ref": str("your item's id: matched to ours once, kept"), "code": str("our item's code, from the catalog"),
		"name": str("as your customer saw it"), "qty": map[string]any{"type": "integer", "minimum": 1},
		"unit_price": cents("one of it on your platform, its options' prices in it; your price is the order's (§7.4)"),
		"options":    map[string]any{"type": "array", "items": option}, "note": str("the customer's note on the line")},
		"ref", "name", "qty", "unit_price")
	for _, d := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/oauth/token", obj(map[string]any{"grant_type": str("client_credentials"), "client_id": str("hp_cli_…"),
			"client_secret": str("hp_sec_…")}, "client_id", "client_secret")},
		{"POST", "/bindings", obj(map[string]any{"code": str("the binding code the owner gave you (ABCD-EFGH, 30 minutes)"),
			"shop_ref": str("your number of the shop, no “/”")}, "code", "shop_ref")},
		{"POST", "/orders", obj(map[string]any{
			"platform_order_no": str("your order's number: the same number twice is the same order"),
			"shop_ref":          str("the shop it is for, as you connected it"),
			"platform":          str("which of your platforms, when you serve several"),
			"placed_at":         when("when the customer ordered"),
			"pickup":            str("platform_rider (default) or customer; the older way to say delivery.by (the two may not differ)"),
			"scheduled_for":     when("for later: when it is wanted"),
			"currency":          str("the shop's; another is refused"),
			"customer":          obj(map[string]any{"name": str("as you show it"), "phone": str("masked as you show it")}),
			"items":             map[string]any{"type": "array", "items": line, "minItems": 1},
			"packaging_fee":     cents("the store's packaging fee on your platform"),
			"merchant_promo":    cents("what the store gave off"),
			"platform_promo":    cents("what your platform gave off"),
			"customer_paid":     cents("what you say the customer paid: we check our total against it (金额不符)"),
			"commission":        cents("what you take, when you say it"),
			"note":              str("the customer's note"),
			"delivery": obj(map[string]any{
				"by": str("who brings it to the customer: platform (your rider collects it; default), store (the store delivers it itself) or customer (they collect it). " +
					"store is refused with 422 STORE_DELIVERY_OFF until the owner turns it on for your shop (GET /stores/{shop}/status says store_delivery)"),
				"address": obj(map[string]any{"line": str("the street address, as your customer wrote it; needed when by = store"),
					"unit": str("the unit, floor or room"), "note": str("how to get in, where to leave it"),
					"lat": map[string]any{"type": "number", "description": "the point, when you have it (lat and lng together); without it the rider goes by the address as written"},
					"lng": map[string]any{"type": "number"}}, "line"),
				"recipient": obj(map[string]any{"name": str("who receives it"),
					"phone":     str("the number the rider calls: the customer's, or your relay number; needed when by = store"),
					"phone_pin": str("what to type after a relay number, when there is one")}, "phone"),
				"fee":        cents("the delivery fee your customer paid, which is the store's (0 when there is none); needed when by = store, part of the order's total"),
				"deliver_by": when("when you promised it to your customer: shown to the store and its rider"),
				"payment":    str("prepaid (default): you have the customer's money. cod is refused with 422: the store's rider collects nothing for you"),
			}, "by"),
		}, "platform_order_no", "shop_ref", "items")},
		{"PUT", "/orders/:no", obj(map[string]any{
			"revision": map[string]any{"type": "integer", "minimum": 2, "description": "your version number of the order: 2 or more, greater with " +
				"each change. One not greater than the version the order stands at changes nothing and is answered with the order as it is (replayed: true)"},
			"reason": str("why, shown to the store; 1 to 200 characters"),
			"items": map[string]any{"type": "array", "items": line, "minItems": 1, "description": "every line of the order as it is now, each " +
				"with its line_ref. More of a line, or a new one, goes to the kitchen as an add-on; fewer, or a line gone, is taken off (made " +
				"already: the store's loss, settle it with a credit); another unit_price alone moves no line"},
			"packaging_fee":  cents("the store's packaging fee now"),
			"merchant_promo": cents("what the store gives off now"),
			"platform_promo": cents("what your platform gives off now"),
			"customer_paid":  cents("what you say the customer paid in all now: we check our total of the changed order against it"),
			"commission":     cents("what you take now, when you say it; left out, the shop's rate"),
			"delivery": obj(map[string]any{"by": str("as it was pushed: who delivers an order does not change (422 DELIVERY_BY_FIXED)"),
				"fee": cents("of an order the store delivers: the delivery fee now (needed). Where it goes is changed with PATCH /orders/{no}/delivery")}),
			"currency": str("the shop's; another is refused"),
		}, "revision", "reason", "items", "customer_paid")},
		{"POST", "/orders/:no/cancel", obj(map[string]any{"reason": str("why"), "occurred_at": when("when")}, "reason")},
		{"POST", "/orders/:no/rider", obj(map[string]any{
			"status": str("assigned, arrived, picked_up, delivered or failed; unassigned when the rider no longer comes and nobody does yet"),
			"rider_ref": str("your own id of the rider, at most 60 characters: another id is another rider, another spelling of the " +
				"name is not; without it riders are told apart by name"),
			"rider_name":  str("your rider's name"),
			"rider_phone": str("a number the store can reach the rider on, masked or a relay number as you see fit; at most 40 characters"),
			"plate":       str("the rider's plate, at most 20 characters"),
			"eta":         when("when the rider is due at the store"),
			"occurred_at": when("when; an older update than the latest is ignored")}, "status")},
		{"PATCH", "/orders/:no/delivery", obj(map[string]any{
			"address": obj(map[string]any{"line": str("the new street address; it comes with its own point (lat, lng), or with none: the old point is not kept"),
				"unit": str("the unit, floor or room"), "note": str("how to get in, where to leave it"),
				"lat": map[string]any{"type": "number", "description": "the point (lat and lng together); alone, it moves the pin of the same address"},
				"lng": map[string]any{"type": "number"}}),
			"recipient": obj(map[string]any{"name": str("who receives it now"),
				"phone":     str("the number the rider calls now; it comes with its own phone_pin, or with none"),
				"phone_pin": str("what to type after a relay number")}),
			"fee":           cents("the delivery fee your customer pays now, when it changed: part of the order's total; left out, the fee stays whatever the new address"),
			"customer_paid": cents("what your customer paid in all now: needed with a new fee, and checked against our total again"),
			"deliver_by":    str("when you promised it now (RFC 3339), \"\" for no promise; only until the kitchen starts (409 EDIT_CLOSED after)"),
			"reason":        str("why, shown to the store"),
			"occurred_at":   when("when it changed on your side; a change older than the latest we made is ignored (ignored: true)"),
		})},
		{"POST", "/sandbox/orders/:no/reject", obj(map[string]any{"reason": str("why, at most 200 characters; “sandbox” when left out")})},
		{"POST", "/sandbox/orders/:no/cancel", obj(map[string]any{"reason": str("why, at most 200 characters; “sandbox” when left out")})},
		{"POST", "/sandbox/orders/:no/deliver-fail", obj(map[string]any{"reason": str("unreachable (default), refused, address or vehicle")})},
		{"POST", "/orders/:no/adjustments", obj(map[string]any{
			"kind": map[string]any{"type": "string", "enum": []string{"deduction", "credit"}, "description": "deduction (the default): money you " +
				"took back from the store. credit: money you add to what you owe the store for the order (a line you took off that was made " +
				"already, a mistake of yours, an offer you pay back); the order's own amounts do not move"},
			"amount": cents("how much, more than 0"), "reason": str("why, shown to the store"),
			"ref": str("your number of it: the same number twice is the same adjustment, not one more; with another amount or the other " +
				"kind it is refused (409 IDEMPOTENCY_CONFLICT)")}, "amount", "reason", "ref")},
	} {
		key := d.method + " /platform/v1" + d.path
		r := s.open.platform[key]
		r.Body = d.body
		s.open.platform[key] = r
	}
}

// platformAPIDoc is the delivery platforms' API as OpenAPI 3.1: routes,
// bodies, the callbacks a partner hears, its default limits.
func (s *Server) platformAPIDoc(c *gin.Context) {
	keys := make([]string, 0, len(s.open.platform))
	for k := range s.open.platform {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	paths := map[string]map[string]any{}
	for _, k := range keys {
		r := s.open.platform[k]
		p := strings.TrimPrefix(r.Path, "/platform/v1")
		if strings.HasPrefix(p, "/sandbox/") && !s.App.OpenSandbox {
			continue
		}
		params := []map[string]any{}
		segs := strings.Split(p, "/")
		for i, seg := range segs {
			if strings.HasPrefix(seg, ":") {
				params = append(params, map[string]any{"name": seg[1:], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
				segs[i] = "{" + seg[1:] + "}"
			}
		}
		p = strings.Join(segs, "/")
		if strings.Contains(p, "/orders/{no}") {
			params = append(params, map[string]any{"name": "platform", "in": "query", "required": false, "schema": map[string]any{"type": "string"},
				"description": "which of your platforms gave the number, when you push for several: two of them may give the same number"})
		}
		if strings.Contains(p, "{shop}") {
			params = append(params, map[string]any{"name": "platform", "in": "query", "required": false, "schema": map[string]any{"type": "string"},
				"description": "which of your platforms the shop number is of, when two of them use the same number (else 409 PLATFORM_NEEDED)"})
		}
		op := map[string]any{"summary": r.Summary, "parameters": params, "x-hippo-limit": r.Class,
			"responses": map[string]any{"200": map[string]any{"description": "OK"}, "401": map[string]any{"$ref": "#/components/responses/Error"},
				"403": map[string]any{"$ref": "#/components/responses/Error"}, "404": map[string]any{"$ref": "#/components/responses/Error"},
				"422": map[string]any{"$ref": "#/components/responses/Error"}, "429": map[string]any{"$ref": "#/components/responses/Error"},
				"503": map[string]any{"$ref": "#/components/responses/Error"}}}
		if r.Class == classToken {
			op["security"] = []any{}
		}
		if r.Body != nil {
			op["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": r.Body}}}
		}
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		paths[p][strings.ToLower(r.Method)] = op
	}
	hooks := gin.H{}
	for _, t := range append(slices.Clone(app.PartnerCallbackTypes), "callback.test") {
		hooks[t] = gin.H{"post": gin.H{"summary": t, "requestBody": gin.H{"content": gin.H{"application/json": gin.H{"schema": gin.H{
			"$ref": "#/components/schemas/Callback"}}}}, "responses": gin.H{"2XX": gin.H{"description": "received; anything else is tried again for 24 hours"}}}}
	}
	c.JSON(200, gin.H{
		"openapi": "3.1.0",
		"info": gin.H{"title": "Hippo Order delivery platform API", "version": "v1", "x-hippo-sandbox": s.App.OpenSandbox, "x-hippo-sandbox-url": s.Cfg.OpenSandboxURL,
			"description": "For delivery platforms and aggregators pushing their orders to the stores they connected. " +
				"Sign in with your client id and secret for a token of an hour; money is whole cents; times are RFC 3339. " +
				"You name your orders by your own number (platform_order_no); our order_id, in the answers and the callbacks, " +
				"is our 20-digit order number (订单编号): tell it our support when you ask about an order."},
		"servers":        []gin.H{{"url": "/platform/v1"}},
		"security":       []gin.H{{"token": []string{}}},
		"paths":          paths,
		"webhooks":       hooks,
		"x-hippo-limits": gin.H{"partner": s.limitTable(c).PartnerDefaultsOr(), "test_partners_halved": true},
		"components": gin.H{
			"securitySchemes": gin.H{"token": gin.H{"type": "http", "scheme": "bearer", "description": "hp_tok_… from POST /oauth/token, for an hour"}},
			"schemas": gin.H{"Callback": gin.H{"type": "object", "description": "Signed as Standard Webhooks with your callback secret (whsec_…)",
				"properties": gin.H{"id": gin.H{"type": "string"}, "type": gin.H{"type": "string"}, "created_at": gin.H{"type": "string", "format": "date-time"},
					"api_version": gin.H{"type": "string"}, "platform": gin.H{"type": "string"}, "shop_ref": gin.H{"type": "string"},
					"data": gin.H{"type": "object"}}}},
			"responses": gin.H{"Error": gin.H{"description": "An error", "content": gin.H{"application/json": gin.H{"schema": gin.H{
				"type": "object", "properties": gin.H{"error": gin.H{"type": "object", "properties": gin.H{
					"code": gin.H{"type": "string"}, "message": gin.H{"type": "string"},
					"details": gin.H{"type": "object"}, "request_id": gin.H{"type": "string"}}}}}}}}},
		},
	})
}

// partnerOf is the partner signed in for the call.
func partnerOf(c *gin.Context) *app.OpenPartner {
	if oc := openCtx(c); oc != nil {
		return oc.partner
	}
	return nil
}

// platformDoor is the middleware of /platform/v1: record, sign in, limit.
func (s *Server) platformDoor(c *gin.Context) {
	start := time.Now()
	c.Header("Hippo-Api-Version", "v1")
	c.Header("Cache-Control", "no-store")
	route := c.FullPath()
	r, known := s.open.platform[c.Request.Method+" "+route]
	oc := s.openRecord(c, start, route)
	defer oc.done()
	if !known {
		c.Next()
		return
	}
	ip := c.ClientIP()
	if wait := s.open.fails.locked(ip, start); wait > 0 {
		oc.layer = "auth"
		openTooMany(c, "auth", wait, "too many wrong credentials from this address; try again later")
		return
	}
	if r.Class == classToken {
		// signing in: at most a few a second from an address, the token
		// lives an hour and is to be kept (§5.3)
		if ok, _, wait, _ := s.open.buckets.take("tok:"+ip, 2, 10, start); !ok {
			oc.layer = "token"
			openTooMany(c, "token", wait, "too many sign-ins; keep the token for its hour")
			return
		}
		c.Next()
		return
	}
	token := bearer(c)
	if token == "" {
		s.open.fails.add(ip, start)
		fail(c, app.Err(http.StatusUnauthorized, "UNAUTHENTICATED", "send your token as Authorization: Bearer hp_tok_…; POST /platform/v1/oauth/token gives one"))
		return
	}
	p, err := s.partnerFor(c, token)
	if err != nil {
		if app.PartnerGuess(err) {
			s.open.fails.add(ip, start)
		}
		fail(c, err)
		return
	}
	if !p.AllowsIP(ip) {
		fail(c, app.ErrD(http.StatusForbidden, "IP_NOT_ALLOWED", "the partner may not call from this address", map[string]any{"ip": ip}))
		return
	}
	oc.partner = p
	s.touchPartner(c, p.ID, ip, start)

	// busy: the platform's calls wait like the open API's; its pushed
	// orders only when the server is very busy (§8.5)
	if r.Class == classPush && s.pushBusy(c.Request.Context()) || r.Class != classPush && s.openBusy(c.Request.Context()) {
		oc.layer = "busy"
		c.Header("Retry-After", strconv.Itoa(openShedWait))
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a few seconds",
			map[string]any{"retry_after": openShedWait}))
		return
	}
	lim := s.limitTable(c).ForPartner(p.ID)
	if p.Mode == "test" {
		lim = lim.Halved()
	}
	if !s.partnerLimit(c, oc, p, r.Class, lim, start) {
		return
	}
	share := 1
	if s.OpenStats != nil {
		share = s.OpenStats.Instances()
	}
	// a partner's calls at once; pushes may use more of the database than
	// the open API's half, so that they are the last to wait (§7.9)
	all := max(1, int(s.App.DB.Config().MaxConns)/2)
	if r.Class == classPush {
		all = max(1, int(s.App.DB.Config().MaxConns)*3/4)
	}
	release, full := s.open.enter(-p.ID, max(1, lim.Concurrent.Rate/share), all)
	switch full {
	case "concurrent":
		oc.layer, oc.remaining = "concurrent", intp(0)
		openTooMany(c, "concurrent", 1, "too many of your calls at once; wait for one to finish")
		return
	case "busy":
		oc.layer = "busy"
		c.Header("Retry-After", "1")
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a second",
			map[string]any{"retry_after": 1}))
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), openTimeout)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// pushBusy says the server is so busy that even pushed orders wait: no
// connection of the database comes free within pushPoolWait (poolWatch), or
// the last minute's calls were that slow.
func (s *Server) pushBusy(ctx context.Context) bool {
	if s.open.forcePushBusy.Load() {
		return true
	}
	if s.open.poolPush.stuck(ctx, s.App.DB, pushPoolWait) {
		return true
	}
	return s.open.latency.slowOver(time.Now(), pushShedP95)
}

// SetPushBusy makes the door act as if the server were very busy (tests).
func (s *Server) SetPushBusy(on bool) { s.open.forcePushBusy.Store(on) }

// partnerLimit takes the call from the partner's buckets and quota.
func (s *Server) partnerLimit(c *gin.Context, oc *openContext, p *app.OpenPartner, class string, lim app.PartnerLimits, now time.Time) bool {
	share := float64(1)
	if s.OpenStats != nil {
		share = float64(s.OpenStats.Instances())
	}
	b := lim.Calls
	quarterLeft, untilQuarter := 0, 0
	if class == classPush {
		b = lim.Push
	} else if lim.Quarter.Rate > 0 {
		used := 0
		if s.OpenStats != nil {
			used = s.OpenStats.PartnerUsed(p.ID)
		}
		quarterLeft = lim.Quarter.Rate - used
		untilQuarter = int(math.Ceil(time.Until(s.openQuarterEnds()).Seconds()))
		if quarterLeft <= 0 {
			oc.layer, oc.remaining = "15m", intp(0)
			openTooMany(c, "15m", untilQuarter, "you used your calls of these 15 minutes; pushed orders still go through")
			return false
		}
	}
	rate, burst := float64(b.Rate)/share, math.Max(1, float64(b.Burst)/share)
	ok, left, wait, full := s.open.buckets.take(fmt.Sprintf("p%d:%s", p.ID, class), rate, burst, now)
	if !ok {
		oc.layer, oc.remaining = class, intp(0)
		openTooMany(c, class, wait, "too many requests, slow down")
		return false
	}
	oc.remaining = intp(left)
	window := 1
	if rate > 0 {
		window = max(1, int(math.Ceil(burst/rate)))
	}
	policy := fmt.Sprintf(`"%s";q=%d;w=%d`, class, int(burst), window)
	state := rateLimitItem(class, left, full)
	if class != classPush && lim.Quarter.Rate > 0 {
		policy += fmt.Sprintf(`, "15m";q=%d;w=900`, lim.Quarter.Rate)
		state += ", " + rateLimitItem("15m", max(0, quarterLeft-1), untilQuarter)
	}
	c.Header("RateLimit-Policy", policy)
	c.Header("RateLimit", state)
	return true
}

// pushStoreLimit takes a pushed order from its store's minute (§7.9): one
// store far past any real kitchen's orders is a loop on the platform's side.
func (s *Server) pushStoreLimit(c *gin.Context, p *app.OpenPartner, shopRef string) bool {
	lim := s.partnerLimits(c, p)
	return s.storeMinute(c, p, shopRef, "push_store", "ps", lim.PushStore, "too many orders for one store this minute")
}

// partnerLimits are the partner's numbers, halved for test credentials.
func (s *Server) partnerLimits(c *gin.Context, p *app.OpenPartner) app.PartnerLimits {
	lim := s.limitTable(c).ForPartner(p.ID)
	if p.Mode == "test" {
		lim = lim.Halved()
	}
	return lim
}

// storeMinute takes one from a shop's bucket of so many a minute.
func (s *Server) storeMinute(c *gin.Context, p *app.OpenPartner, shopRef, layer, tag string, l app.OpenLimit, msg string) bool {
	oc := openCtx(c)
	share := float64(1)
	if s.OpenStats != nil {
		share = float64(s.OpenStats.Instances())
	}
	rate := float64(l.Rate) / 60 / share
	burst := math.Max(1, float64(l.Burst)/share)
	h := sha256.Sum256([]byte(shopRef))
	if ok, _, wait, _ := s.open.buckets.take(fmt.Sprintf("%s%d:%x", tag, p.ID, h[:8]), rate, burst, time.Now()); !ok {
		oc.layer, oc.remaining = layer, intp(0)
		openTooMany(c, layer, wait, msg)
		return false
	}
	return true
}

// partnerFor looks the token up, or takes what was looked up lately.
func (s *Server) partnerFor(ctx context.Context, token string) (*app.OpenPartner, error) {
	h := sha256.Sum256([]byte("p:" + token))
	now := time.Now()
	s.open.mu.Lock()
	if cached, ok := s.open.partners[h]; ok && now.Sub(cached.at) < openCallerTTL {
		s.open.mu.Unlock()
		return cached.partner, cached.err
	}
	s.open.mu.Unlock()
	p, err := s.App.PartnerByToken(ctx, token)
	var ae *app.Error
	if err != nil && !errors.As(err, &ae) {
		return nil, err
	}
	s.open.mu.Lock()
	if len(s.open.partners) >= 10000 {
		for k, v := range s.open.partners {
			if now.Sub(v.at) >= openCallerTTL {
				delete(s.open.partners, k)
			}
		}
	}
	if len(s.open.partners) < 10000 {
		s.open.partners[h] = partnerCached{partner: p, err: err, at: now}
	}
	s.open.mu.Unlock()
	return p, err
}

// ForgetPartner drops what this process remembers of a partner's tokens,
// after the platform changed, paused or stopped it.
func (s *Server) ForgetPartner(id int64) {
	s.open.mu.Lock()
	defer s.open.mu.Unlock()
	for h, c := range s.open.partners {
		if c.partner == nil || c.partner.ID == id {
			delete(s.open.partners, h)
		}
	}
}

// touchPartner notes the partner's last call, at most once a minute.
func (s *Server) touchPartner(ctx context.Context, id int64, ip string, now time.Time) {
	s.open.mu.Lock()
	last := s.open.touched[-id]
	due := now.Sub(last) >= time.Minute
	if due {
		s.open.touched[-id] = now
	}
	s.open.mu.Unlock()
	if due {
		_ = s.App.TouchPartner(context.WithoutCancel(ctx), id, ip)
	}
}

// ---- the routes ----

// platformToken trades the client id and secret for a token (OAuth 2.0
// client credentials): in the form, as JSON, or as HTTP Basic.
func (s *Server) platformToken(c *gin.Context) {
	var in struct {
		GrantType    string `json:"grant_type" form:"grant_type"`
		ClientID     string `json:"client_id" form:"client_id"`
		ClientSecret string `json:"client_secret" form:"client_secret"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if strings.HasPrefix(c.ContentType(), "application/json") {
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
			return
		}
	} else if err := c.ShouldBind(&in); err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid form"))
		return
	}
	if id, secret, ok := c.Request.BasicAuth(); ok {
		in.ClientID, in.ClientSecret = id, secret
	}
	if in.GrantType != "" && in.GrantType != "client_credentials" {
		fail(c, app.OpenFieldError("grant_type", "client_credentials"))
		return
	}
	ip := c.ClientIP()
	tok, p, err := s.App.PartnerSignIn(c, in.ClientID, in.ClientSecret, ip)
	if p != nil {
		openCtx(c).partner = p
	}
	if err != nil {
		if app.PartnerGuess(err) {
			s.open.fails.add(ip, time.Now())
		}
		fail(c, err)
		return
	}
	s.touchPartner(c, p.ID, ip, time.Now())
	c.JSON(200, tok)
}

func (s *Server) platformBind(c *gin.Context) {
	var in struct {
		Code    string `json:"code"`
		ShopRef string `json:"shop_ref"`
	}
	if !bind(c, &in) {
		return
	}
	shop, err := s.App.BindShop(c, partnerOf(c), in.Code, in.ShopRef)
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("open_branch", shop.Branch())
	c.JSON(201, gin.H{"data": shop})
}

func (s *Server) platformUnbind(c *gin.Context) {
	if err := s.App.PartnerUnbind(c, partnerOf(c), shopRefOf(c)); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) platformStoreStatus(c *gin.Context) {
	st, err := s.App.PartnerShopStatus(c, partnerOf(c), shopRefOf(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": st})
}

// platformCatalog is a shop's catalog on the platform, each shop's a few
// times a minute (§7.3, Q11): catalog.changed says when to read it again.
func (s *Server) platformCatalog(c *gin.Context) {
	p := partnerOf(c)
	shop := strings.TrimSpace(c.Param("shop"))
	if !s.storeMinute(c, p, shop, "catalog", "pc", s.partnerLimits(c, p).Catalog,
		"the catalog of one store is read at most this often; catalog.changed says when it changed") {
		return
	}
	cat, err := s.App.PartnerCatalog(c, p, shopRefOf(c), c.Query("lang"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": cat})
}

// platformPush takes a pushed order: 201 the first time, 200 and the same
// order when it comes again (§7.7).
func (s *Server) platformPush(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "TOO_LARGE", "the order is at most 1 MB"))
		return
	}
	var in app.PushInput
	if err := json.Unmarshal(raw, &in); err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
		return
	}
	p := partnerOf(c)
	if !s.pushStoreLimit(c, p, strings.TrimSpace(in.ShopRef)) {
		return
	}
	r, err := s.App.PushOrder(c, p, in, raw)
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("open_branch", r.BranchID)
	status := http.StatusCreated
	if r.Replayed {
		status = http.StatusOK
		openCtx(c).replayed = true
	}
	c.JSON(status, gin.H{"data": r})
}

func (s *Server) pushReply(c *gin.Context, r *app.PushResult, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("open_branch", r.BranchID)
	c.JSON(200, gin.H{"data": r})
}

var sandboxSummary = map[string]string{
	"accept": "Sandbox only: the store accepts the order (order.accepted comes back)",
	"reject": "Sandbox only: the store rejects the order (order.rejected)",
	"ready":  "Sandbox only: the store has the order ready (order.ready)",
	"cancel": "Sandbox only: the store cancels the order (order.cancelled_by_store)",
	// of an order pushed with delivery.by = store
	"rider-assign": "Sandbox only: the store gives the packed order to its rider (delivery.assigned)",
	"rider-pickup": "Sandbox only: the store's rider leaves with the order (delivery.picked_up)",
	"deliver":      "Sandbox only: the store's rider delivered the order (delivery.delivered)",
	"deliver-fail": "Sandbox only: the store's rider could not deliver the order and brings it back (delivery.failed)",
}

// platformSandbox has the sandbox's store do something to a pushed order.
func (s *Server) platformSandbox(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Reason string `json:"reason"`
		}
		if c.Request.ContentLength != 0 && !bind(c, &in) {
			return
		}
		r, err := s.App.SandboxStoreAction(c, partnerOf(c), pushRef(c), action, in.Reason)
		s.pushReply(c, r, err)
	}
}

// shopRefOf is the shop a partner names: its number in the path, the
// platform in ?platform= when two of its platforms use the number (review
// a8647ba E-2).
func shopRefOf(c *gin.Context) app.ShopRef {
	return app.ShopRef{Ref: c.Param("shop"), Platform: c.Query("platform")}
}

// pushRef is the order a partner names: its number in the path, the
// platform in ?platform= when two of the partner's platforms gave the same
// number (review a8647ba E-1).
func pushRef(c *gin.Context) app.PushRef {
	return app.PushRef{No: c.Param("no"), Platform: c.Query("platform")}
}

func (s *Server) pushedOrder(c *gin.Context) {
	r, err := s.App.PushedOrder(c, partnerOf(c), pushRef(c))
	s.pushReply(c, r, err)
}

func (s *Server) platformCancel(c *gin.Context) {
	var in struct {
		Reason     string     `json:"reason"`
		OccurredAt *time.Time `json:"occurred_at"`
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.App.PushCancel(c, partnerOf(c), pushRef(c), in.Reason, in.OccurredAt)
	s.pushReply(c, r, err)
}

func (s *Server) platformRider(c *gin.Context) {
	var in app.PushRiderInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.PushRider(c, partnerOf(c), pushRef(c), in)
	s.pushReply(c, r, err)
}

// platformReplace changes a pushed order to what its platform says it is
// now (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7.1): what came is kept as it
// came, as a push is.
func (s *Server) platformReplace(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "TOO_LARGE", "the order is at most 1 MB"))
		return
	}
	var in app.PushReplaceInput
	if err := json.Unmarshal(raw, &in); err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
		return
	}
	r, err := s.App.PushReplace(c, partnerOf(c), pushRef(c), in, raw)
	// six changes of one order a minute (§11): told when to come back, as
	// the other limits are
	var ae *app.Error
	if errors.As(err, &ae) && ae.Code == "RATE_LIMITED" {
		if d, _ := ae.Details.(map[string]any); d != nil {
			if wait, ok := d["retry_after"].(int); ok {
				c.Header("Retry-After", strconv.Itoa(max(1, wait)))
			}
		}
	}
	s.pushReply(c, r, err)
}

// platformDelivery changes the delivery of an order the store delivers
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6): what came is kept as it came.
func (s *Server) platformDelivery(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "TOO_LARGE", "the change is at most 64 KB"))
		return
	}
	var in app.PushDeliveryChange
	if err := json.Unmarshal(raw, &in); err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
		return
	}
	r, err := s.App.PushChangeDelivery(c, partnerOf(c), pushRef(c), in, raw)
	s.pushReply(c, r, err)
}

func (s *Server) platformAdjust(c *gin.Context) {
	var in app.PushAdjustInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.PushAdjust(c, partnerOf(c), pushRef(c), in)
	s.pushReply(c, r, err)
}

// ---- the platform's admin: partners (§5.3) ----

func (s *Server) partnerAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/open-api/partners", s.adminPartners)
	admin.POST("/open-api/partners", s.adminCreatePartner)
	admin.GET("/open-api/partners/:pid", s.adminPartner)
	admin.PUT("/open-api/partners/:pid", s.adminUpdatePartner)
	admin.POST("/open-api/partners/:pid/secret", s.adminRenewPartnerSecret)
	admin.POST("/open-api/partners/:pid/callback-secret", s.adminRenewCallbackSecret)
	admin.POST("/open-api/partners/:pid/callback-test", s.adminTestCallback)
	admin.GET("/open-api/partners/:pid/callbacks", s.adminPartnerCallbacks)
	admin.POST("/open-api/partners/:pid/callbacks/:cid/resend", s.adminResendCallback)
	admin.POST("/open-api/partners/:pid/:action", s.adminPartnerAction) // pause, resume, disable
	admin.GET("/open-api/pushes/summary", s.adminPushSummary)
	admin.GET("/open-api/pushes", s.adminPushes)
	admin.GET("/open-api/pushes/:oid", s.adminPushDetail)
}

// The callback secret is in the answer this once.
func (s *Server) adminRenewCallbackSecret(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	p, err := s.App.AdminRenewCallbackSecret(c, adminActor(c), id)
	reply(c, gin.H{"partner": p}, err)
}

// adminTestCallback posts a callback.test to the partner's address now.
func (s *Server) adminTestCallback(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	p, err := s.App.AdminOpenPartner(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if p.CallbackURL == "" || p.CallbackHint == "" {
		fail(c, app.Err(http.StatusConflict, "NO_CALLBACK", "set the callback address and make its secret first"))
		return
	}
	r, err := s.Webhooks.TestPartner(c, p)
	reply(c, gin.H{"ok": r.OK, "code": r.Code, "error": r.Error, "ms": r.Ms}, err)
}

func (s *Server) adminPartnerCallbacks(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	l, more, err := s.App.AdminPartnerCallbacks(c, id, c.Query("status"), int(queryInt(c, "page")))
	reply(c, gin.H{"callbacks": l, "more": more, "waits_seconds": partnerWaitSeconds()}, err)
}

func partnerWaitSeconds() []int {
	out := []int{}
	for n := 1; n <= 7; n++ {
		out = append(out, int(app.PartnerCallbackWait(n).Seconds()))
	}
	return out
}

func (s *Server) adminResendCallback(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	cid, ok := idParam(c, "cid")
	if !ok {
		return
	}
	if err := s.App.AdminResendPartnerCallback(c, adminActor(c), id, cid); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// pushSince is the start of the time asked: hours=1, 24 (the default), 168
// or 720 back from now.
func pushSince(c *gin.Context) (time.Time, bool) {
	h := queryInt(c, "hours")
	switch h {
	case 0:
		h = 24
	case 1, 24, 168, 720:
	default:
		fail(c, app.ErrValidation("hours is 1, 24, 168 or 720"))
		return time.Time{}, false
	}
	return time.Now().Add(-time.Duration(h) * time.Hour), true
}

func (s *Server) adminPushSummary(c *gin.Context) {
	since, ok := pushSince(c)
	if !ok {
		return
	}
	l, err := s.App.AdminPushSummary(c, since)
	reply(c, gin.H{"partners": l, "since": since}, err)
}

func (s *Server) adminPushes(c *gin.Context) {
	since, ok := pushSince(c)
	if !ok {
		return
	}
	l, more, err := s.App.AdminPushes(c, app.AdminPushFilter{PartnerID: queryInt(c, "partner_id"), What: c.Query("what"),
		Since: since, Page: int(queryInt(c, "page"))})
	reply(c, gin.H{"pushes": l, "more": more}, err)
}

// adminPushDetail shows what the platform pushed (the customer's name in
// it): the one who read it is written down.
func (s *Server) adminPushDetail(c *gin.Context) {
	id, ok := idParam(c, "oid")
	if !ok {
		return
	}
	d, err := s.App.AdminPushDetail(c, adminActor(c), id)
	reply(c, gin.H{"push": d}, err)
}

func (s *Server) adminPartners(c *gin.Context) {
	l, err := s.App.AdminOpenPartners(c)
	reply(c, gin.H{"partners": l, "mode": s.App.OpenKeyMode()}, err)
}

func (s *Server) adminPartner(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	p, err := s.App.AdminOpenPartner(c, id)
	reply(c, gin.H{"partner": p}, err)
}

// The secret is in the answer this once; only its HMAC is kept.
func (s *Server) adminCreatePartner(c *gin.Context) {
	var in app.OpenPartnerInput
	if !bind(c, &in) {
		return
	}
	p, secret, err := s.App.AdminCreatePartner(c, adminActor(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, gin.H{"partner": p, "client_secret": secret})
}

func (s *Server) adminUpdatePartner(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	var in app.OpenPartnerInput
	if !bind(c, &in) {
		return
	}
	p, err := s.App.AdminUpdatePartner(c, adminActor(c), id, in)
	s.ForgetPartner(id)
	reply(c, gin.H{"partner": p}, err)
}

func (s *Server) adminRenewPartnerSecret(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	p, secret, err := s.App.AdminRenewPartnerSecret(c, adminActor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"partner": p, "client_secret": secret})
}

func (s *Server) adminPartnerAction(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	p, err := s.App.AdminPartnerAction(c, adminActor(c), id, c.Param("action"), in.Reason)
	s.ForgetPartner(id)
	reply(c, gin.H{"partner": p}, err)
}

// ---- the store's owner: connecting the store (§5.4) ----

func (s *Server) platformBindingRoutes(auth *gin.RouterGroup) {
	base := "/merchant/branches/:bid/platform-bindings"
	auth.GET(base, s.listPlatformBindings)
	auth.POST(base+"/code", s.limit(s.openKeyLimit), s.newBindingCode)
	auth.DELETE(base+"/:brand/:platform", s.limit(s.openKeyLimit), s.unbindPlatformShop)
	auth.PUT(base+"/:brand/:platform/store-delivery", s.limit(s.openKeyLimit), s.setStoreDelivery)
	// 未对应商品 and what was matched (§7.5); 金额不符 (§7.6)
	auth.GET("/merchant/branches/:bid/platform-unmatched", s.platformUnmatched)
	auth.GET("/merchant/branches/:bid/platform-item-maps", s.platformItemMaps)
	auth.POST("/merchant/branches/:bid/platform-item-maps", s.matchPlatformItem)
	auth.DELETE("/merchant/branches/:bid/platform-item-maps", s.forgetPlatformItem)
	auth.GET("/merchant/branches/:bid/platform-pushes", s.platformPushes)
}

func (s *Server) platformUnmatched(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	l, err := s.App.PlatformUnmatched(c, bid)
	reply(c, gin.H{"unmatched": l, "days": app.PlatformMatchDays}, err)
}

func (s *Server) platformItemMaps(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	l, err := s.App.PlatformItemMaps(c, bid)
	reply(c, gin.H{"maps": l}, err)
}

func (s *Server) matchPlatformItem(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	var in app.PlatformMatchInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.MatchPlatformItem(c, currentUser(c), bid, in)
	reply(c, r, err)
}

func (s *Server) forgetPlatformItem(c *gin.Context) {
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return
	}
	if err := s.App.ForgetPlatformItemMap(c, currentUser(c), bid, queryInt(c, "brand_id"), queryInt(c, "platform_id"),
		c.Query("ref")); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// platformPushes lists the store's pushed orders of the days from..to
// (YYYY-MM-DD, the store's days; the last 7 by default, at most 31).
func (s *Server) platformPushes(c *gin.Context) {
	bid, ok := branchScope(c, pReconcile)
	if !ok {
		return
	}
	l, from, to, err := s.App.PlatformPushes(c, bid, c.Query("what"), c.Query("from"), c.Query("to"))
	// total: how many there are, of which a full list is only the latest
	total := len(l)
	if err == nil && total >= app.PlatformPushesMax {
		total, err = s.App.PlatformPushTotal(c, bid, c.Query("what"), from, to)
	}
	reply(c, gin.H{"pushes": l, "from": from, "to": to, "total": total}, err)
}

func (s *Server) listPlatformBindings(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	l, err := s.App.PlatformBindings(c, bid)
	reply(c, gin.H{"bindings": l}, err)
}

func (s *Server) newBindingCode(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in struct {
		BrandID    int64  `json:"brand_id"`
		PlatformID int64  `json:"platform_id"`
		Password   string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	code, err := s.App.NewBindingCode(c, currentUser(c), bid, in.BrandID, in.PlatformID, in.Password)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, code)
}

func (s *Server) unbindPlatformShop(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	platform, ok := idParam(c, "platform")
	if !ok {
		return
	}
	if err := s.App.UnbindShop(c, currentUser(c), bid, brand, platform); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// setStoreDelivery: the owner's switch 接这个平台由本店配送的单
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.4).
func (s *Server) setStoreDelivery(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	platform, ok := idParam(c, "platform")
	if !ok {
		return
	}
	var in struct {
		On *bool `json:"on"`
	}
	if !bind(c, &in) {
		return
	}
	if in.On == nil {
		fail(c, app.ErrValidation("on: true or false"))
		return
	}
	if err := s.App.SetStoreDelivery(c, currentUser(c), bid, brand, platform, *in.On); err != nil {
		fail(c, err)
		return
	}
	l, err := s.App.PlatformBindings(c, bid)
	reply(c, gin.H{"bindings": l}, err)
}
