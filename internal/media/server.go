package media

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"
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
// POST /transcode?kind=voice|voice_long|video, POST /sticker?kind=static|gif&still=ms
// and POST /sheet?raw=1.
func Handler(w Worker) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, http.StatusOK, map[string]bool{"recordings": w.Recordings(r.Context()), "documents": w.Documents(r.Context())})
	})
	// the training videos and PDFs (docs/TRAINING_DESIGN.md §12) take
	// minutes: the server's time limits are lifted for them
	mux.HandleFunc("POST /video", func(rw http.ResponseWriter, r *http.Request) {
		longer(rw, videoWait+videoTimeout+10*time.Minute)
		maxSec, _ := strconv.Atoi(r.URL.Query().Get("max"))
		v, err := w.Video(r.Context(), http.MaxBytesReader(rw, r.Body, TrainingVideoMaxBytes+1), maxSec)
		if err != nil {
			answerError(rw, err)
			return
		}
		defer v.Done()
		h := rw.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Length", strconv.FormatInt(v.Size, 10))
		h.Set("X-Media-Seconds", strconv.Itoa(v.Seconds))
		h.Set("X-Media-Width", strconv.Itoa(v.Width))
		h.Set("X-Media-Height", strconv.Itoa(v.Height))
		h.Set("X-Media-Poster", base64.StdEncoding.EncodeToString(v.Poster))
		_, _ = io.Copy(rw, v.File)
	})
	// a video of the plaza: its pieces in, the video, its still and its
	// sheets of frames out (long.go)
	mux.HandleFunc("POST /long", func(rw http.ResponseWriter, r *http.Request) {
		longer(rw, 2*videoWait+joinTimeout+renderTimeout+time.Hour)
		var in LongIn
		if err := json.Unmarshal([]byte(r.URL.Query().Get("in")), &in); err != nil {
			writeJSON(rw, http.StatusBadRequest, map[string]string{"code": "bad_request", "msg": "in is not JSON"})
			return
		}
		v, err := w.Long(r.Context(), http.MaxBytesReader(rw, r.Body, LongRawMaxBytes+8*SliceMaxParts), in)
		if err != nil {
			answerError(rw, err)
			return
		}
		defer v.Close()
		rw.Header().Set("Content-Type", "application/octet-stream")
		_ = writeLong(rw, v)
	})
	mux.HandleFunc("POST /pdf", func(rw http.ResponseWriter, r *http.Request) {
		longer(rw, pdfTimeout+5*time.Minute)
		maxPages, _ := strconv.Atoi(r.URL.Query().Get("max"))
		p, err := w.PDF(r.Context(), http.MaxBytesReader(rw, r.Body, TrainingPDFMaxBytes+1), maxPages)
		if err != nil {
			answerError(rw, err)
			return
		}
		defer p.Done()
		rw.Header().Set("Content-Type", "application/octet-stream")
		rw.Header().Set("X-Media-Pages", strconv.Itoa(p.Count))
		_ = writeFrames(rw, p.Files)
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
	mux.HandleFunc("POST /picture", func(rw http.ResponseWriter, r *http.Request) {
		in, ok := body(rw, r, PictureInMax+1)
		if !ok {
			return
		}
		p, err := w.Picture(r.Context(), in)
		if err != nil {
			answerError(rw, err)
			return
		}
		h := rw.Header()
		h.Set("Content-Type", "image/jpeg")
		h.Set("X-Media-Width", strconv.Itoa(p.W))
		h.Set("X-Media-Height", strconv.Itoa(p.H))
		_, _ = rw.Write(p.Data)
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

// longer lets one request take up to d to come in and go out.
func longer(rw http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(rw)
	_ = rc.SetReadDeadline(time.Now().Add(d))
	_ = rc.SetWriteDeadline(time.Now().Add(d))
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
