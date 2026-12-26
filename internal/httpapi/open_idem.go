package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// openIdemMax is how long an Idempotency-Key may be (§6.5).
const openIdemMax = 100

// openIdemSecretKey: a secret in the answer (a webhook's, shown once) is
// not kept in the stored answer; the call sent again gets it hidden.
const openIdemSecretKey = "open_secret"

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
	return s.idemOf(c, oc, oc.caller.Key.ID)
}

// idemOf is openIdem for the key numbered keyID: a merchant's, or a
// platform's ops key (its routes are /ops/v1's, so the two never meet).
func (s *Server) idemOf(c *gin.Context, oc *openContext, keyID int64) (finish func(), ok bool) {
	key := c.GetHeader("Idempotency-Key")
	if key == "" || utf8.RuneCountInString(key) > openIdemMax {
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "every write needs an Idempotency-Key header of at most 100 characters (a UUID will do)",
			map[string]any{"field": "Idempotency-Key"}))
		return nil, false
	}
	// a batch's JSONL file, a picture: larger than any other write (docs/OPS_API_DESIGN.md YY34, YY43)
	limit := opsBigOf(c.Request.Method, c.FullPath()).bytes
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, limit+1))
	if err != nil {
		fail(c, app.ErrValidation("the request's body could not be read"))
		return nil, false
	}
	if int64(len(body)) > limit && limit > 1<<20 {
		fail(c, app.ErrD(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", fmt.Sprintf("the body is larger than %d MB", limit>>20),
			map[string]any{"max_bytes": limit}))
		return nil, false
	}
	body = body[:min(int64(len(body)), limit)]
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	h := sha256.New()
	h.Write([]byte(c.Request.Method + " " + c.Request.URL.Path + "?" + c.Request.URL.RawQuery + "\n"))
	h.Write(body)
	route := c.FullPath()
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
			body := w.buf.Bytes()
			if sec := c.GetString(openIdemSecretKey); sec != "" {
				body = bytes.ReplaceAll(body, []byte(sec), []byte("whsec_hidden_when_sent_again"))
			}
			// once more after a moment; still failing, the claim is
			// taken over after app.OpenIdemStale (review a8647ba A-2)
			err := s.App.OpenIdemSave(ctx, keyID, route, key, st, body)
			if err != nil {
				time.Sleep(200 * time.Millisecond)
				err = s.App.OpenIdemSave(ctx, keyID, route, key, st, body)
			}
			if err != nil {
				log.Printf("open idempotency save: %v", err)
			}
			return
		}
		if err := s.App.OpenIdemDrop(ctx, keyID, route, key); err != nil {
			log.Printf("open idempotency drop: %v", err)
		}
	}, true
}
