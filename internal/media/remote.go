package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Remote is the media container, reached on the inside network. What it
// answers is checked as anything a stranger sends: a file made to take the
// container over could have it answer anything.
type Remote struct {
	base string // scheme://host[:port], checked by NewRemote; "" when MEDIA_URL is not one
	http *http.Client
	// long carries the training videos and PDFs, which take minutes; plaza the
	// plaza's videos, which may take an hour and a half (long.go)
	long, plaza *http.Client

	mu      sync.Mutex
	ok      bool
	docs    bool
	checked time.Time
	asking  bool
	// ask: one question to /health at a time
	ask sync.Mutex
}

// NewRemote is the media container at base (http://media:8090): an http or
// https address of a host and nothing else. Anything else is no container,
// and every call fails.
func NewRemote(base string) *Remote {
	// never through a proxy of the environment: the container is on the inside
	tr := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 4, ResponseHeaderTimeout: 2 * time.Minute}
	// a video may wait its turn there (videoWait) before its work begins
	ltr := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 2, ResponseHeaderTimeout: videoWait + videoTimeout + 5*time.Minute}
	// a plaza's video waits for a join and for its turn to be drawn again
	const plazaWait = 2*videoWait + joinTimeout + renderTimeout
	ptr := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 2, ResponseHeaderTimeout: plazaWait}
	return &Remote{base: mediaBase(base), http: &http.Client{Transport: tr, Timeout: 3 * time.Minute},
		plaza: &http.Client{Transport: ptr, Timeout: plazaWait + time.Hour},
		long:  &http.Client{Transport: ltr, Timeout: videoWait + videoTimeout + 15*time.Minute}}
}

// mediaBase is MEDIA_URL as scheme://host[:port], or "" when it is not that.
func mediaBase(raw string) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

var errNoBase = fmt.Errorf("media: MEDIA_URL is not an http address of the media container")

// call sends a request to the container. The address is the operator's own
// MEDIA_URL (checked by mediaBase) and a path of this package; nothing a
// user sends picks where it goes.
func (r *Remote) call(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	return r.callWith(ctx, r.http, method, path, body)
}

func (r *Remote) callWith(ctx context.Context, client *http.Client, method, path string, body io.Reader) (*http.Response, error) {
	if r.base == "" {
		return nil, errNoBase
	}
	req, err := http.NewRequestWithContext(ctx, method, r.base+path, body) // #nosec G704 -- MEDIA_URL, see call
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	return client.Do(req) // #nosec G704 -- MEDIA_URL, see call
}

// maxAnswer caps what is read back.
const maxAnswer = 64 << 20

func (r *Remote) post(ctx context.Context, path string, in []byte) (*http.Response, error) {
	return r.postWith(ctx, r.http, path, bytes.NewReader(in))
}

func (r *Remote) postWith(ctx context.Context, client *http.Client, path string, in io.Reader) (*http.Response, error) {
	res, err := r.callWith(ctx, client, http.MethodPost, path, in)
	if err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	defer res.Body.Close()
	var e Error
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e); err == nil && e.Code != "" {
		switch e.Code {
		case CodeNoTools, CodeBad, CodeShort, CodeLong, CodeNotSheet, CodeNoSheets, CodeSheet, CodeRow, CodeBig, CodeRender:
			return nil, &Error{Code: e.Code, Msg: cut(e.Msg, 200), Row: e.Row}
		}
	}
	return nil, fmt.Errorf("media: %s answered %d", path, res.StatusCode)
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (r *Remote) Transcode(ctx context.Context, kind string, in []byte) (*Recording, error) {
	if kind != "voice" && kind != "voice_long" && kind != "video" {
		return nil, errKind
	}
	res, err := r.post(ctx, "/transcode?kind="+url.QueryEscape(kind), in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out := &Recording{}
	if out.Content, err = io.ReadAll(io.LimitReader(res.Body, maxAnswer+1)); err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	limit := VoiceMaxSec
	switch kind {
	case "video":
		limit = VideoMaxSec
	case "voice_long":
		limit = VoiceLongMaxSec
	}
	out.Seconds, _ = strconv.Atoi(res.Header.Get("X-Media-Seconds"))
	if p := res.Header.Get("X-Media-Poster"); p != "" {
		if out.Poster, err = base64.StdEncoding.DecodeString(p); err != nil || len(out.Poster) > 1<<20 {
			return nil, fmt.Errorf("media: a still that is not one")
		}
	}
	// an MP4 or M4A of the right length, a video with its still (a JPEG)
	still := len(out.Poster) >= 3 && out.Poster[0] == 0xFF && out.Poster[1] == 0xD8
	if len(out.Content) < 12 || len(out.Content) > maxAnswer || string(out.Content[4:8]) != "ftyp" ||
		out.Seconds < 1 || out.Seconds > limit || (kind == "video" && !still) || (kind != "video" && out.Poster != nil) {
		return nil, fmt.Errorf("media: the recording that came back is not one")
	}
	return out, nil
}

func (r *Remote) Picture(ctx context.Context, in []byte) (*Picture, error) {
	res, err := r.post(ctx, "/picture", in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	p := &Picture{}
	if p.Data, err = io.ReadAll(io.LimitReader(res.Body, PictureMaxBytes+1)); err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	p.W, _ = strconv.Atoi(res.Header.Get("X-Media-Width"))
	p.H, _ = strconv.Atoi(res.Header.Get("X-Media-Height"))
	// a JPEG within the limits, and no more
	if len(p.Data) < 3 || len(p.Data) > PictureMaxBytes || pictureSniff(p.Data) != "jpeg" ||
		p.W < 1 || p.H < 1 || p.W > PictureMaxSide || p.H > PictureMaxSide {
		return nil, fmt.Errorf("media: the picture that came back is not one")
	}
	return p, nil
}

func (r *Remote) Sticker(ctx context.Context, kind string, in []byte, stillMS int) (*StickerMedia, error) {
	if kind != "static" && kind != "gif" {
		return nil, errStickerKind
	}
	res, err := r.post(ctx, "/sticker?kind="+url.QueryEscape(kind)+"&still="+strconv.Itoa(stillMS), in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var m StickerMedia
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&m); err != nil {
		return nil, fmt.Errorf("media: the sticker that came back: %w", err)
	}
	// what a sticker's files can be, and no more
	roles := map[string]bool{"send": true, "panel": true, "still": true, "gif": true}
	// a picture too large comes back with its size and the problem that
	// says so (Local.Sticker); one without problems is within the sides
	// (review 5b80f72 B33-4)
	bad := len(m.Files) > 4 || len(m.Problems) > 10 || m.W < 0 || m.H < 0 ||
		(len(m.Problems) == 0 && (m.W > stickerMaxSide || m.H > stickerMaxSide))
	for i, f := range m.Files {
		ext := map[string]string{"image/webp": ".webp", "image/gif": ".gif"}[f.Mime]
		bad = bad || !roles[f.Role] || ext == "" || f.Ext != ext || len(f.Data) == 0 || len(f.Data) > 2<<20 ||
			f.W < 1 || f.H < 1 || f.W > SendSide || f.H > SendSide
		m.Files[i].Detail = cut(f.Detail, 40)
	}
	for i, p := range m.Problems {
		m.Problems[i] = cut(p, 300)
	}
	if bad {
		return nil, fmt.Errorf("media: the sticker that came back is not one")
	}
	return &m, nil
}

func (r *Remote) Sheet(ctx context.Context, in []byte, raw bool) ([][]string, error) {
	q := "/sheet"
	if raw {
		q += "?raw=1"
	}
	res, err := r.post(ctx, q, in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Rows [][]string `json:"rows"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&out); err != nil {
		return nil, fmt.Errorf("media: the rows that came back: %w", err)
	}
	cells := 0
	for _, row := range out.Rows {
		cells += len(row)
	}
	if len(out.Rows) > SheetMaxRows || cells > SheetMaxCells {
		return nil, fmt.Errorf("media: more rows came back than a sheet may have")
	}
	if out.Rows == nil {
		out.Rows = [][]string{}
	}
	return out.Rows, nil
}

// Recordings asks the container whether it has ffmpeg, once a minute. The
// question is the server's own, not the request's that came at the time: a
// visitor who leaves does not answer "no" for everyone. While one asks, the
// others take the last answer; nobody waits on a lock while it is asked. A
// container that cannot be reached is asked again after a few seconds, not
// a minute (review 5b80f72 B33-5).
func (r *Remote) Recordings(ctx context.Context) bool {
	r.mu.Lock()
	if time.Since(r.checked) < time.Minute || (r.asking && !r.checked.IsZero()) {
		ok := r.ok
		r.mu.Unlock()
		return ok
	}
	r.mu.Unlock()
	// the first answer is waited for, one asking at a time
	r.ask.Lock()
	defer r.ask.Unlock()
	r.mu.Lock()
	if time.Since(r.checked) < time.Minute {
		ok := r.ok
		r.mu.Unlock()
		return ok
	}
	r.asking = true
	r.mu.Unlock()
	ok, docs, err := r.health(context.WithoutCancel(ctx))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asking = false
	r.ok, r.docs, r.checked = ok, docs, time.Now()
	if err != nil {
		r.checked = r.checked.Add(-time.Minute + healthRetry)
	}
	return r.ok
}

// healthRetry: how soon a container that could not be reached is asked again.
const healthRetry = 5 * time.Second

func (r *Remote) health(ctx context.Context) (ok, docs bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := r.call(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return false, false, err
	}
	defer res.Body.Close()
	var h struct {
		Recordings bool `json:"recordings"`
		Documents  bool `json:"documents"`
	}
	good := res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 1<<10)).Decode(&h) == nil
	return good && h.Recordings, good && h.Documents, nil
}

// Documents asks the container whether it can draw PDFs, with Recordings.
func (r *Remote) Documents(ctx context.Context) bool {
	r.Recordings(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.docs
}

func (r *Remote) Video(ctx context.Context, in io.Reader, maxSec int) (*Video, error) {
	if maxSec <= 0 || maxSec > TrainingVideoMaxSec {
		maxSec = TrainingVideoMaxSec
	}
	res, err := r.postWith(ctx, r.long, "/video?max="+strconv.Itoa(maxSec), in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	dir, err := os.MkdirTemp("", "training-")
	if err != nil {
		return nil, err
	}
	v := &Video{dir: dir}
	ok := false
	defer func() {
		if !ok {
			v.Done()
		}
	}()
	if v.File, err = os.Create(filepath.Join(dir, "out.mp4")); err != nil {
		return nil, err
	}
	if v.Size, err = io.Copy(v.File, io.LimitReader(res.Body, videoOutMax+1)); err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	v.Seconds, _ = strconv.Atoi(res.Header.Get("X-Media-Seconds"))
	v.Width, _ = strconv.Atoi(res.Header.Get("X-Media-Width"))
	v.Height, _ = strconv.Atoi(res.Header.Get("X-Media-Height"))
	if v.Poster, err = base64.StdEncoding.DecodeString(res.Header.Get("X-Media-Poster")); err != nil || len(v.Poster) > 1<<20 {
		return nil, fmt.Errorf("media: a still that is not one")
	}
	head := make([]byte, 12)
	if _, err := v.File.ReadAt(head, 0); err != nil {
		return nil, fmt.Errorf("media: the video that came back is not one")
	}
	// an MP4 of the right length and size, with a JPEG still
	still := len(v.Poster) >= 3 && v.Poster[0] == 0xFF && v.Poster[1] == 0xD8
	if v.Size > videoOutMax || string(head[4:8]) != "ftyp" || !still || v.Seconds < 1 || v.Seconds > maxSec+2 ||
		v.Width < 2 || v.Height < 2 || v.Width > 1280 || v.Height > 1280 {
		return nil, fmt.Errorf("media: the video that came back is not one")
	}
	if _, err := v.File.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	ok = true
	return v, nil
}

// Long sends the pieces as they are read from the store and answers the
// video as it comes back: neither is kept here.
func (r *Remote) Long(ctx context.Context, pieces io.Reader, in LongIn) (*LongVideo, error) {
	in, err := in.clean()
	if err != nil {
		return nil, err
	}
	q, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	res, err := r.postWith(ctx, r.plaza, "/long?in="+url.QueryEscape(string(q)), pieces)
	if err != nil {
		return nil, err
	}
	v, err := readLong(res.Body, in)
	if err != nil {
		res.Body.Close()
		return nil, err
	}
	return v, nil
}

func (r *Remote) PDF(ctx context.Context, in io.Reader, maxPages int) (*Pages, error) {
	if maxPages <= 0 || maxPages > TrainingPDFMaxPages {
		maxPages = TrainingPDFMaxPages
	}
	res, err := r.postWith(ctx, r.long, "/pdf?max="+strconv.Itoa(maxPages), in)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	dir, err := os.MkdirTemp("", "pdf-")
	if err != nil {
		return nil, err
	}
	p := &Pages{Dir: dir}
	p.Count, _ = strconv.Atoi(res.Header.Get("X-Media-Pages"))
	if p.Files, err = readFrames(io.LimitReader(res.Body, int64(maxPages)*(pageOutMax+4)), dir, maxPages); err != nil {
		p.Done()
		return nil, fmt.Errorf("media: %w", err)
	}
	if len(p.Files) == 0 || p.Count < len(p.Files) || p.Count > 100000 || (p.Count > len(p.Files) && len(p.Files) < maxPages) {
		p.Done()
		return nil, fmt.Errorf("media: the pages that came back are not the PDF's")
	}
	return p, nil
}
