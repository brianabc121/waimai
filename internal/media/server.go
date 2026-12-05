package media

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
)

// The media container's answers (cmd/media). It keeps nothing: each request
// brings its file and takes the result away.

// Request bodies are capped: a video of the chats is at most 25 MB, a sheet
// a few.
const (
	maxRecording = 26 << 20
	maxSheet     = 32 << 20
)

// Handler answers GET /health, and with the file as the body
// POST /transcode?kind=voice|video, POST /sticker?kind=static|gif&still=ms
// and POST /sheet?raw=1.
func Handler(w Worker) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, http.StatusOK, map[string]bool{"recordings": w.Recordings(r.Context())})
	})
	mux.HandleFunc("POST /transcode", func(rw http.ResponseWriter, r *http.Request) {
		in, ok := body(rw, r, maxRecording)
		if !ok {
			return
		}
		rec, err := w.Transcode(r.Context(), r.URL.Query().Get("kind"), in)
		if err != nil {
			answerError(rw, err)
			return
		}
		h := rw.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("X-Media-Seconds", strconv.Itoa(rec.Seconds))
		if rec.Poster != nil {
			h.Set("X-Media-Poster", base64.StdEncoding.EncodeToString(rec.Poster))
		}
		_, _ = rw.Write(rec.Content)
	})
	mux.HandleFunc("POST /sticker", func(rw http.ResponseWriter, r *http.Request) {
		in, ok := body(rw, r, GIFMaxBytes+1)
		if !ok {
			return
		}
		still, _ := strconv.Atoi(r.URL.Query().Get("still"))
		m, err := w.Sticker(r.Context(), r.URL.Query().Get("kind"), in, still)
		if err != nil {
			answerError(rw, err)
			return
		}
		writeJSON(rw, http.StatusOK, m)
	})
	mux.HandleFunc("POST /sheet", func(rw http.ResponseWriter, r *http.Request) {
		in, ok := body(rw, r, maxSheet)
		if !ok {
			return
		}
		rows, err := w.Sheet(r.Context(), in, r.URL.Query().Get("raw") == "1")
		if err != nil {
			answerError(rw, err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]any{"rows": rows})
	})
	return mux
}

func body(rw http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	in, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, limit))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(rw, http.StatusRequestEntityTooLarge, fail(CodeBig, "the file is too large"))
		} else {
			writeJSON(rw, http.StatusBadRequest, fail(CodeBad, "the file did not arrive"))
		}
		return nil, false
	}
	return in, true
}

func answerError(rw http.ResponseWriter, err error) {
	if e := AsError(err); e != nil {
		writeJSON(rw, http.StatusUnprocessableEntity, e)
		return
	}
	if errors.Is(err, errKind) || errors.Is(err, errStickerKind) {
		writeJSON(rw, http.StatusBadRequest, map[string]string{"code": "bad_request", "msg": err.Error()})
		return
	}
	log.Printf("media: %v", err)
	writeJSON(rw, http.StatusInternalServerError, map[string]string{"code": "server", "msg": "the work failed"})
}

func writeJSON(rw http.ResponseWriter, status int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(v)
}
