package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API's order writes of batch 2 (docs/OPEN_API_DESIGN.md
// §6.2, §6.5): accept, reject, ready, hand over, cancel. Each calls the
// function the order desk's button calls, so the amounts, the stock and the
// balances move exactly as they do there; the door has already held the
// call to its Idempotency-Key.

// pReady is who may say an order is ready: whoever handles orders at the
// desk, or works the kitchen screen.
var pReady = need(app.PermOrderHandle, app.PermKitchenScreen)

func (s *Server) openWriteRoutes(g *gin.RouterGroup) {
	body := func(props map[string]any, required ...string) map[string]any {
		return specObj(props, required...)
	}
	ver := map[string]any{"type": "integer", "description": "the order's version you saw; another change since answers 409 VERSION_CONFLICT. 0 or absent skips the check"}
	reason := map[string]any{"type": "string", "description": "why, shown to the customer"}
	s.openWrite(g, "POST", "/orders/:order/accept", "orders", "Accept a pending order: it goes to the kitchen",
		pHandle, body(map[string]any{"expected_version": ver}), s.openAccept)
	s.openWrite(g, "POST", "/orders/:order/reject", "orders", "Reject a pending order; what it was paid from the store's balance goes back",
		pHandle, body(map[string]any{"expected_version": ver, "reason": reason}, "reason"), s.openReject)
	s.openWrite(g, "POST", "/orders/:order/ready", "orders", "Every dish is made and the order is packed in its bags",
		pReady, body(map[string]any{"bags": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 1}}), s.openReady)
	s.openWrite(g, "POST", "/orders/:order/handoff", "orders", "Handed to the rider (delivery) or picked up and paid at the counter (pickup)",
		pHandle, body(map[string]any{"check_digits": map[string]any{"type": "string", "pattern": "^[0-9]{3}$",
			"description": "a delivery of a store that checks the ticket before it leaves: the last 3 digits of the order number on the bag's ticket. " +
				"Missing answers 422 CHECK_REQUIRED, wrong 422 CHECK_WRONG (5 wrong in a row: 429 CHECK_WAIT for a minute). Not needed when the rider checked it on their phone, nor for a pickup"}}), s.openHandoff)
	s.openWrite(g, "POST", "/orders/:order/cancel", "orders", "Cancel an accepted order before it left the store; what it was paid from the store's balance goes back",
		pCancel, body(map[string]any{"expected_version": ver, "reason": reason}, "reason"), s.openCancel)
}

// openWrite registers a write of the stable API with its body for the
// description.
func (s *Server) openWrite(g *gin.RouterGroup, method, path, tag, summary string, perms []string, schema map[string]any, h gin.HandlerFunc) {
	s.openHandle(g, method, path, classWrite, tag, summary, perms, func(c *gin.Context) {
		openNumberIDs(c)
		h(c)
	})
	key := method + " /open/v1" + path
	r := s.open.routes[key]
	r.Body = schema
	s.open.routes[key] = r
	s.open.list[len(s.open.list)-1] = r
}

type openOrderIn struct {
	ExpectedVersion int    `json:"expected_version"`
	Reason          string `json:"reason"`
	Bags            int    `json:"bags"`
	// CheckDigits: a delivery handed to its rider, the last 3 digits of the
	// order number on the bag's ticket (docs/HANDOFF_CHECK_DESIGN.md §6.1)
	CheckDigits string `json:"check_digits"`
}

// openOrderWrite reads the body, runs fn as the key, and answers with the
// order as the reads show it.
func (s *Server) openOrderWrite(c *gin.Context, perms []string, fn func(id int64, in openOrderIn, actor app.Actor) error) {
	id, ok := s.openOrderScope(c, perms)
	if !ok {
		return
	}
	var in openOrderIn
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	if err := fn(id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	o, m, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	c.JSON(200, gin.H{"data": openOrderOf(o, m, k.PII)})
}

func (s *Server) openAccept(c *gin.Context) {
	s.openOrderWrite(c, pHandle, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.Accept(c, id, in.ExpectedVersion, actor)
		return err
	})
}

func (s *Server) openReject(c *gin.Context) {
	s.openOrderWrite(c, pHandle, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.Reject(c, id, in.ExpectedVersion, in.Reason, actor)
		return err
	})
}

func (s *Server) openReady(c *gin.Context) {
	s.openOrderWrite(c, pReady, func(id int64, in openOrderIn, actor app.Actor) error {
		if in.Bags == 0 {
			in.Bags = 1
		}
		_, err := s.App.ReadyAll(c, id, in.Bags, actor)
		return err
	})
}

func (s *Server) openHandoff(c *gin.Context) {
	s.openOrderWrite(c, pHandle, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.StaffHandoffChecked(c, id, in.CheckDigits, actor)
		return err
	})
}

func (s *Server) openCancel(c *gin.Context) {
	s.openOrderWrite(c, pCancel, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.StaffCancel(c, id, in.ExpectedVersion, in.Reason, actor)
		return err
	})
}

// openIDRe is an id as the reads write it: a string of digits (§6.4).
var openIDRe = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

// openNumberIDs lets a write's body name things the way the reads answer
// them: "id", "…_id", "to_branch" and the items of "…_ids" may be strings of digits, and
// become numbers before the back office's form types read the body. Other
// strings, and a body that is not a JSON object, are left for bind to judge.
func openNumberIDs(c *gin.Context) {
	if c.Request.Body == nil {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20+1))
	_ = c.Request.Body.Close()
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || len(raw) > 1<<20 {
		return
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v map[string]any
	if d.Decode(&v) != nil || d.More() {
		return
	}
	if !openIDsAsNumbers(v) {
		return
	}
	if b, err := json.Marshal(v); err == nil {
		c.Request.Body = io.NopCloser(bytes.NewReader(b))
		c.Request.ContentLength = int64(len(b))
	}
}

// openOwnPlaceID turns the body's "place_id" into a number where it is ours
// (a store's place of stock), not Google's, which openNumberIDs leaves.
func openOwnPlaceID(c *gin.Context) {
	if c.Request.Body == nil {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20+1))
	_ = c.Request.Body.Close()
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || len(raw) > 1<<20 {
		return
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v map[string]any
	if d.Decode(&v) != nil || d.More() {
		return
	}
	s, ok := v["place_id"].(string)
	if !ok || !openIDRe.MatchString(s) {
		return
	}
	v["place_id"] = json.Number(s)
	if b, err := json.Marshal(v); err == nil {
		c.Request.Body = io.NopCloser(bytes.NewReader(b))
		c.Request.ContentLength = int64(len(b))
	}
}

// openIDsAsNumbers turns the ids in v into numbers; it says whether any was.
func openIDsAsNumbers(v any) bool {
	changed := false
	num := func(x any) (any, bool) {
		if s, ok := x.(string); ok && openIDRe.MatchString(s) {
			return json.Number(s), true
		}
		return x, false
	}
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			switch {
			case k == "place_id":
				// Google's, a string of its own
			case k == "id" || k == "to_branch" || strings.HasSuffix(k, "_id"):
				if n, ok := num(x); ok {
					t[k], changed = n, true
					continue
				}
			case strings.HasSuffix(k, "_ids"):
				if l, ok := x.([]any); ok {
					for i := range l {
						if n, ok := num(l[i]); ok {
							l[i], changed = n, true
						}
					}
					continue
				}
			}
			changed = openIDsAsNumbers(x) || changed
		}
	case []any:
		for _, x := range t {
			changed = openIDsAsNumbers(x) || changed
		}
	}
	return changed
}
