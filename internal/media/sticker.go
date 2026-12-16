package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// The files of a sticker (docs/STICKER_DESIGN.md §12). The platform uploads
// one file; it is checked and every file a sticker is shown with is made of
// it, all with ffmpeg:
//
//	static: send 240×240 WebP (≤100 KB), which is also the panel's
//	gif:    send   animated WebP, longest side 360 (≤500 KB)
//	        panel  animated WebP, longest side 180 (≤150 KB)
//	        still  one frame as WebP, longest side 360
//	        gif    a GIF, longest side 240 (≤1 MB), for old phones
//
// Making the files again from what was uploaded strips what the upload
// carried besides the picture.

const (
	GIFMaxBytes           = 8 << 20
	StaticMaxBytes        = 2 << 20
	stickerMaxSec         = 10
	stickerMaxFrames      = 300
	stickerMinSide        = 100
	stickerMaxSide        = 1000
	StaticSide            = 240
	stickerStaticMax      = 100 << 10
	SendSide              = 360
	SendMax               = 500 << 10
	stickerPanelSide      = 180
	stickerPanelMax       = 150 << 10
	stickerGIFSide        = 240
	stickerGIFMax         = 1 << 20
	stickerConvertTimeout = 120 * time.Second
)

var errStickerKind = fmt.Errorf("media: kind must be static or gif")

// StickerFile is one file made of an upload.
type StickerFile struct {
	Role   string
	Mime   string
	Data   []byte
	W, H   int
	Ext    string
	Detail string // what was given up to fit the limit
}

// StickerMedia is what the server read of an upload, and the files made of it.
type StickerMedia struct {
	Mime     string // of the upload, as found from its bytes
	W, H     int
	Frames   int
	MS       int
	SHA      string
	PHash    uint64
	Files    []StickerFile
	Problems []string // why it cannot be taken; empty when it can
}

// stickerSniff names an upload's type by its first bytes. A text (an SVG may
// carry a script) or anything else is none of them.
func stickerSniff(b []byte) (mime, demuxer string) {
	switch {
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		if bytes.Contains(b[:min(len(b), 4096)], []byte("acTL")) {
			return "image/apng", "apng"
		}
		return "image/png", "png_pipe"
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg", "jpeg_pipe"
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "image/gif", "gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp", "webp_pipe"
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "video/mp4", "mov"
	}
	return "", ""
}

// webpAnimated reports whether a WebP has frames (its ANIM chunk).
func webpAnimated(b []byte) bool {
	return len(b) > 30 && string(b[12:16]) == "VP8X" && b[20]&0x02 != 0
}

type stickerProbe struct {
	W, H, Frames int
	MS           int
}

// probe reads the size, the frames and the length of a picture.
func probe(ctx context.Context, demuxer, path string) (*stickerProbe, error) {
	out, err := run(ctx, tools.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-f", demuxer, "-count_frames", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,nb_read_frames,duration:format=duration", "-of", "json", path)
	if err != nil {
		return nil, err
	}
	var p struct {
		Streams []struct {
			W        int    `json:"width"`
			H        int    `json:"height"`
			Frames   string `json:"nb_read_frames"`
			Duration string `json:"duration"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &p); err != nil || len(p.Streams) == 0 {
		return nil, errors.New("no picture in the file")
	}
	s := p.Streams[0]
	r := &stickerProbe{W: s.W, H: s.H}
	r.Frames, _ = strconv.Atoi(s.Frames)
	d, err := strconv.ParseFloat(s.Duration, 64)
	if err != nil || d <= 0 {
		d, _ = strconv.ParseFloat(p.Format.Duration, 64)
	}
	r.MS = int(d * 1000)
	if r.W <= 0 || r.H <= 0 {
		return nil, errors.New("no picture in the file")
	}
	return r, nil
}

// Sticker checks an upload and makes its files. kind is static or
// gif; stillMS the moment the still is taken at (gif). Problems are said in
// the back office's words (Chinese and English), not returned as errors: a
// batch lists them next to each file.
func (l Local) Sticker(ctx context.Context, kind string, in []byte, stillMS int) (*StickerMedia, error) {
	if kind != "static" && kind != "gif" {
		return nil, errStickerKind
	}
	if !l.Recordings(ctx) {
		return nil, fail(CodeNoTools, "this server has no ffmpeg to make stickers with")
	}
	f := tools
	sum := sha256.Sum256(in)
	m := &StickerMedia{SHA: hex.EncodeToString(sum[:])}
	mime, demuxer := stickerSniff(in)
	m.Mime = mime
	limit := GIFMaxBytes
	if kind == "static" {
		limit = StaticMaxBytes
	}
	switch {
	case mime == "":
		m.Problems = append(m.Problems, "格式不支持（收 GIF、PNG、JPG、WebP、APNG、MP4，不收 SVG） / Not a supported type")
		return m, nil
	case kind == "static" && (mime == "video/mp4" || mime == "image/apng"):
		m.Problems = append(m.Problems, "这是动的文件，请放到“动图” / This file moves: add it as a GIF")
		return m, nil
	case kind == "gif" && mime == "image/webp" && webpAnimated(in):
		// ffmpeg reads animated WebP from version 8 on
		m.Problems = append(m.Problems, "这台服务器读不了动的 WebP，请转成 GIF 或 MP4 再上传 / Animated WebP cannot be read here: upload a GIF or an MP4")
		return m, nil
	case len(in) > limit:
		m.Problems = append(m.Problems, fmt.Sprintf("文件超过 %d MB / Larger than %d MB", limit>>20, limit>>20))
		return m, nil
	}
	select {
	case f.slots <- struct{}{}:
		defer func() { <-f.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, stickerConvertTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "sticker-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "in")
	if err := os.WriteFile(src, in, 0o600); err != nil {
		return nil, err
	}
	p, err := probe(ctx, demuxer, src)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		m.Problems = append(m.Problems, "文件读不出来，可能已损坏 / The file cannot be read")
		return m, nil
	}
	m.W, m.H, m.Frames, m.MS = p.W, p.H, max(p.Frames, 1), p.MS
	if m.W < stickerMinSide || m.H < stickerMinSide || m.W > stickerMaxSide || m.H > stickerMaxSide {
		m.Problems = append(m.Problems, fmt.Sprintf("尺寸 %d×%d，要在 %d–%d 像素之间 / %d×%d: each side must be %d–%d px",
			m.W, m.H, stickerMinSide, stickerMaxSide, m.W, m.H, stickerMinSide, stickerMaxSide))
	}
	if m.W > 2*m.H || m.H > 2*m.W {
		m.Problems = append(m.Problems, "长宽比要在 1:2 到 2:1 之间 / Too long or too tall (1:2 to 2:1)")
	}
	if kind == "gif" {
		if m.Frames < 2 {
			m.Problems = append(m.Problems, "这张图不会动，请放到“表情” / This picture does not move: add it as a sticker")
		}
		if m.MS > stickerMaxSec*1000+500 {
			m.Problems = append(m.Problems, fmt.Sprintf("时长超过 %d 秒 / Longer than %d seconds", stickerMaxSec, stickerMaxSec))
		}
		if m.Frames > stickerMaxFrames {
			m.Problems = append(m.Problems, fmt.Sprintf("超过 %d 帧 / More than %d frames", stickerMaxFrames, stickerMaxFrames))
		}
	}
	if len(m.Problems) > 0 {
		return m, nil
	}
	base := []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", demuxer, "-i", src, "-map_metadata", "-1", "-an"}
	encode := func(name string, args ...string) ([]byte, error) {
		dst := filepath.Join(dir, name)
		if _, err := run(ctx, tools.ffmpeg, append(append(append([]string{}, base...), args...), dst)...); err != nil {
			return nil, err
		}
		return os.ReadFile(dst)
	}
	// the perceptual hash: a 9×8 grey picture of the still's frame
	// the still is the first frame that starts at or after at, else the
	// last one: a moment within the last frame picks it, not none (review
	// 5b80f72 B33-8)
	at := 0
	if kind == "gif" {
		at = min(max(stillMS, 0), max(m.MS-1, 0))
	}
	pick := fmt.Sprintf("select='gte(t\\,%.3f)+gte(n\\,%d)'", float64(at)/1000, max(m.Frames-1, 0))
	if grey, err := encode("hash.gray", "-vf", pick+",scale=9:8:flags=area,format=gray", "-frames:v", "1", "-f", "rawvideo"); err == nil && len(grey) == 72 {
		m.PHash = dHash(grey)
	}
	if kind == "static" {
		side := StaticSide
		pad := fmt.Sprintf("format=rgba,scale=%d:%d:force_original_aspect_ratio=decrease:flags=lanczos,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black@0", side, side, side, side)
		for _, q := range []string{"90", "80", "70", "55", "40"} {
			b, err := encode("send.webp", "-frames:v", "1", "-vf", pad, "-c:v", "libwebp", "-q:v", q, "-f", "webp")
			if err != nil {
				return m, stickerConvertFailed(m, ctx, err)
			}
			if len(b) <= stickerStaticMax {
				m.Files = append(m.Files, StickerFile{Role: "send", Mime: "image/webp", Data: b, W: side, H: side, Ext: ".webp"})
				return m, nil
			}
		}
		m.Problems = append(m.Problems, "压到 100 KB 以内也看不清，请换一张简单些的图 / Cannot be made small enough (100 KB)")
		return m, nil
	}
	// a GIF: the animation in two sizes, then the still and the GIF
	type try struct {
		side, fps int
		q         string
	}
	anim := func(role string, side, limit int, tries []try) error {
		for _, t := range tries {
			vf := fmt.Sprintf("fps=%d,scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease:flags=lanczos", t.fps, side, side)
			if t.side < side {
				vf = fmt.Sprintf("fps=%d,scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease:flags=lanczos", t.fps, t.side, t.side)
			}
			b, err := encode(role+".webp", "-vf", vf, "-c:v", "libwebp_anim", "-loop", "0", "-q:v", t.q, "-f", "webp")
			if err != nil {
				return err
			}
			if len(b) <= limit {
				w, h := FitSide(m.W, m.H, min(side, t.side))
				m.Files = append(m.Files, StickerFile{Role: role, Mime: "image/webp", Data: b, W: w, H: h, Ext: ".webp",
					Detail: fmt.Sprintf("%dfps q%s", t.fps, t.q)})
				return nil
			}
		}
		return errStickerTooBig
	}
	fps := 15
	if m.MS > 0 && m.Frames > 0 {
		fps = min(max(int(float64(m.Frames)*1000/float64(m.MS)+0.5), 1), 15)
	}
	steps := func(side int) []try {
		return []try{{side, fps, "75"}, {side, min(fps, 12), "60"}, {side, min(fps, 10), "50"}, {side * 5 / 6, min(fps, 10), "45"}, {side * 2 / 3, min(fps, 8), "40"}}
	}
	if err := anim("send", SendSide, SendMax, steps(SendSide)); err != nil {
		return m, stickerConvertFailed(m, ctx, err)
	}
	if err := anim("panel", stickerPanelSide, stickerPanelMax, steps(stickerPanelSide)); err != nil {
		return m, stickerConvertFailed(m, ctx, err)
	}
	sv := fmt.Sprintf("%s,scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease:flags=lanczos", pick, SendSide, SendSide)
	b, err := encode("still.webp", "-vf", sv, "-frames:v", "1", "-c:v", "libwebp", "-q:v", "80", "-f", "webp")
	if err != nil {
		return m, stickerConvertFailed(m, ctx, err)
	}
	w, h := FitSide(m.W, m.H, SendSide)
	m.Files = append(m.Files, StickerFile{Role: "still", Mime: "image/webp", Data: b, W: w, H: h, Ext: ".webp"})
	for _, t := range []try{{stickerGIFSide, min(fps, 10), ""}, {200, min(fps, 8), ""}, {160, min(fps, 6), ""}} {
		vf := fmt.Sprintf("fps=%d,scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:reserve_transparent=1[p];[b][p]paletteuse=dither=bayer",
			t.fps, t.side, t.side)
		g, err := encode("old.gif", "-vf", vf, "-loop", "0", "-f", "gif")
		if err != nil {
			return m, stickerConvertFailed(m, ctx, err)
		}
		if len(g) <= stickerGIFMax {
			w, h := FitSide(m.W, m.H, t.side)
			m.Files = append(m.Files, StickerFile{Role: "gif", Mime: "image/gif", Data: g, W: w, H: h, Ext: ".gif"})
			return m, nil
		}
	}
	m.Problems = append(m.Problems, "压到 1 MB 的 GIF 也压不下，请换一个短一些的 / The GIF for old phones cannot be made small enough")
	return m, nil
}

var errStickerTooBig = errors.New("too big")

// stickerConvertFailed says why the files could not be made.
func stickerConvertFailed(m *StickerMedia, ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errStickerTooBig) {
		m.Problems = append(m.Problems, "压到上限以内也压不下，请换一个短一些、小一些的 / Cannot be made small enough: try a shorter or smaller one")
	} else {
		m.Problems = append(m.Problems, "转换失败，文件可能已损坏 / The files could not be made from it")
	}
	m.Files = nil
	return nil
}

// FitSide is a picture's size once its longest side is at most side.
func FitSide(w, h, side int) (int, int) {
	if w <= side && h <= side {
		return w, h
	}
	if w >= h {
		return side, max(h*side/w, 1)
	}
	return max(w*side/h, 1), side
}

// dHash compares each pixel of a 9×8 grey picture with the one right of it.
func dHash(grey []byte) uint64 {
	var h uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			h <<= 1
			if grey[y*9+x] > grey[y*9+x+1] {
				h |= 1
			}
		}
	}
	return h
}
