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

	mu      sync.Mutex
	ok      bool
	checked time.Time
}

// NewRemote is the media container at base (http://media:8090): an http or
// https address of a host and nothing else. Anything else is no container,
// and every call fails.
func NewRemote(base string) *Remote {
	// never through a proxy of the environment: the container is on the inside
	tr := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 4, ResponseHeaderTimeout: 2 * time.Minute}
	return &Remote{base: mediaBase(base), http: &http.Client{Transport: tr, Timeout: 3 * time.Minute}}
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
	return r.http.Do(req) // #nosec G704 -- MEDIA_URL, see call
}

// maxAnswer caps what is read back.
const maxAnswer = 64 << 20

func (r *Remote) post(ctx context.Context, path string, in []byte) (*http.Response, error) {
	res, err := r.call(ctx, http.MethodPost, path, bytes.NewReader(in))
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
		case CodeNoTools, CodeBad, CodeShort, CodeLong, CodeNotSheet, CodeNoSheets, CodeSheet, CodeRow, CodeBig:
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
	if kind != "voice" && kind != "video" {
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
	if kind == "video" {
		limit = VideoMaxSec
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
		out.Seconds < 1 || out.Seconds > limit || (kind == "video" && !still) || (kind == "voice" && out.Poster != nil) {
		return nil, fmt.Errorf("media: the recording that came back is not one")
	}
	return out, nil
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
	bad := len(m.Files) > 4 || len(m.Problems) > 10 || m.W < 0 || m.H < 0 || m.W > stickerMaxSide || m.H > stickerMaxSide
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

// Recordings asks the container whether it has ffmpeg, once a minute.
func (r *Remote) Recordings(ctx context.Context) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.checked) < time.Minute {
		return r.ok
	}
	r.checked = time.Now()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := r.call(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		r.ok = false
		return false
	}
	defer res.Body.Close()
	var h struct {
		Recordings bool `json:"recordings"`
	}
	r.ok = res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 1<<10)).Decode(&h) == nil && h.Recordings
	return r.ok
}
