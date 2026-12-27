package httpapi

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The watch of the platform's accounts, the requests to take down what they
// wrote, and the description of /ops/v1 (docs/OPS_API_DESIGN.md YY24, YY92,
// §16).

// opsPublicRoutes: anyone, signed in or not, asks for what an account
// wrote to come down (the 关于运营号 page, an account's post's "…").
func (s *Server) opsPublicRoutes(api *gin.RouterGroup) {
	api.POST("/ops-takedowns", s.limit(s.publicWrites), s.addOpsTakedown)
	s.opsChatPersonRoutes(api)
}

func (s *Server) addOpsTakedown(c *gin.Context) {
	var in app.OpsTakedownIn
	if !bind(c, &in) {
		return
	}
	var customerID int64
	if cu, err := s.customer(c); err == nil {
		customerID = cu.ID
	}
	_, err := s.App.AddOpsTakedown(c, customerID, c.ClientIP(), in)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) opsWatchAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/ops/overview", s.adminOpsOverview)
	admin.GET("/ops/watch", s.adminOpsWatch)
	admin.GET("/ops/takedowns", s.adminOpsTakedowns)
	admin.GET("/ops/openapi.json", s.opsAPIDoc)
}

// adminOpsOverview is the cold start city by city (YY98), and the days of
// one (plaza_id) or of all.
func (s *Server) adminOpsOverview(c *gin.Context) {
	o, err := s.App.AdminOpsOverview(c, queryInt(c, "plaza_id"))
	reply(c, gin.H{"overview": o}, err)
}

func (s *Server) adminOpsWatch(c *gin.Context) {
	l, err := s.App.AdminOpsWatch(c)
	reply(c, gin.H{"accounts": l}, err)
}

func (s *Server) adminOpsTakedowns(c *gin.Context) {
	l, err := s.App.AdminOpsTakedowns(c, c.Query("status"))
	reply(c, gin.H{"takedowns": l}, err)
}

// opsAPIDoc describes /ops/v1: for a key (GET /ops/v1/openapi.json) and
// for the platform's administrators signed in (the developers' page).
func (s *Server) opsAPIDoc(c *gin.Context) {
	routes := slices.Clone(s.open.opsList)
	slices.SortFunc(routes, func(a, b opsRoute) int { return strings.Compare(a.Path+" "+a.Method, b.Path+" "+b.Method) })
	errRef := map[string]any{"$ref": "#/components/responses/Error"}
	paths := map[string]map[string]any{}
	for _, r := range routes {
		p := strings.TrimPrefix(r.Path, "/ops/v1")
		params := []map[string]any{}
		segs := strings.Split(p, "/")
		for i, seg := range segs {
			if strings.HasPrefix(seg, ":") {
				params = append(params, map[string]any{"name": seg[1:], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
				segs[i] = "{" + seg[1:] + "}"
			}
		}
		p = strings.Join(segs, "/")
		op := map[string]any{"summary": r.Summary, "parameters": params, "x-hippo-limit": r.Class,
			"responses": map[string]any{"200": map[string]any{"description": "OK"}, "401": errRef, "403": errRef, "404": errRef,
				"409": errRef, "422": errRef, "429": errRef, "503": errRef}}
		if r.Perm != "" {
			op["x-hippo-permission"] = r.Perm
		}
		if r.Method != http.MethodGet && !opsBigOf(r.Method, r.Path).noIdem {
			op["parameters"] = append(params, map[string]any{"name": "Idempotency-Key", "in": "header", "required": true,
				"schema":      map[string]any{"type": "string", "maxLength": openIdemMax},
				"description": "every write needs one (a UUID will do); sent again, it gets the first answer"})
		}
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		paths[p][strings.ToLower(r.Method)] = op
	}
	hooks := gin.H{}
	for _, t := range app.OpsCallbackTypes {
		hooks[t] = gin.H{"post": gin.H{"summary": t, "requestBody": gin.H{"content": gin.H{"application/json": gin.H{"schema": gin.H{
			"$ref": "#/components/schemas/Callback"}}}}, "responses": gin.H{"2XX": gin.H{"description": "received; anything else is tried again for 3 days"}}}}
	}
	c.JSON(http.StatusOK, gin.H{
		"openapi": "3.1.0",
		"info": gin.H{"title": "Hippo Order platform accounts API", "version": "v1",
			"description": "For the platform's own scripts filling the plaza with local information as its accounts (平台运营号). " +
				"Every post names its source; the accounts never order, rate, like or join groups, and nothing they do counts towards heat, " +
				"fans, ratings or reports. Sign in with an ops key (hm_ops_…) from the back office; times are RFC 3339."},
		"servers":  []gin.H{{"url": "/ops/v1"}},
		"security": []gin.H{{"key": []string{}}},
		"paths":    paths,
		"webhooks": hooks,
		"components": gin.H{
			"securitySchemes": gin.H{"key": gin.H{"type": "http", "scheme": "bearer", "description": "hm_ops_… made by a platform administrator"}},
			"schemas": gin.H{"Callback": gin.H{"type": "object", "description": "Signed as Standard Webhooks with the key's webhook secret (whsec_…)",
				"properties": gin.H{"id": gin.H{"type": "string"}, "type": gin.H{"type": "string"}, "created_at": gin.H{"type": "string", "format": "date-time"},
					"api_version": gin.H{"type": "string"}, "data": gin.H{"type": "object"}}}},
			"responses": gin.H{"Error": gin.H{"description": "An error", "content": gin.H{"application/json": gin.H{"schema": gin.H{
				"type": "object", "properties": gin.H{"error": gin.H{"type": "object", "properties": gin.H{
					"code": gin.H{"type": "string"}, "message": gin.H{"type": "string"},
					"details": gin.H{"type": "object"}, "request_id": gin.H{"type": "string"}}}}}}}}},
		},
	})
}
