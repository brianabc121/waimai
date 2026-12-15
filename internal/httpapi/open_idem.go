package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"log"
	"net/http"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// openIdemMax is how long an Idempotency-Key may be (§6.5).
const openIdemMax = 100

// idemWriter keeps a copy of the answer to store it.
type idemWriter struct {
	gin.ResponseWriter
	buf bytes.Buffer
}

func (w *idemWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

func (w *idemWriter) WriteString(s string) (int, error) {
	w.buf.WriteString(s)
	return w.ResponseWriter.WriteString(s)
}

// openIdem holds a write of the stable API to its Idempotency-Key: a call
// without one is refused, one sent again gets the first answer. finish keeps
// the answer when something was done (2xx, or 409: the order had moved on)
// and lets the key go otherwise.
func (s *Server) openIdem(c *gin.Context, oc *openContext) (finish func(), ok bool) {
	key := c.GetHeader("Idempotency-Key")
	if key == "" || utf8.RuneCountInString(key) > openIdemMax {
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "every write needs an Idempotency-Key header of at most 100 characters (a UUID will do)",
			map[string]any{"field": "Idempotency-Key"}))
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		fail(c, app.ErrValidation("the request's body could not be read"))
		return nil, false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	h := sha256.New()
	h.Write([]byte(c.Request.Method + " " + c.Request.URL.Path + "?" + c.Request.URL.RawQuery + "\n"))
	h.Write(body)
	keyID, route := oc.caller.Key.ID, c.FullPath()
	hit, err := s.App.OpenIdemClaim(c, keyID, route, key, h.Sum(nil))
	if err != nil {
		fail(c, err)
		return nil, false
	}
	if hit != nil {
		oc.replayed = true
		c.Header("Idempotent-Replayed", "true")
		c.Data(hit.Status, "application/json; charset=utf-8", hit.Body)
		c.Abort()
		return nil, false
	}
	w := &idemWriter{ResponseWriter: c.Writer}
	c.Writer = w
	return func() {
		ctx := context.WithoutCancel(c.Request.Context())
		st := w.Status()
		// nothing written: it panicked or was cut short, so it may be sent again
		if w.Written() && (st >= 200 && st < 300 || st == http.StatusConflict) {
			if err := s.App.OpenIdemSave(ctx, keyID, route, key, st, w.buf.Bytes()); err != nil {
				log.Printf("open idempotency save: %v", err)
			}
			return
		}
		if err := s.App.OpenIdemDrop(ctx, keyID, route, key); err != nil {
			log.Printf("open idempotency drop: %v", err)
		}
	}, true
}
