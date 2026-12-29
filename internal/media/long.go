package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The videos of the plaza (docs/PLAZA_VIDEO_DESIGN.md §8), up to half an
// hour. They come in pieces the browser sent one by one: either MP4s of a
// minute each that the browser made to the standard, which are joined without
// drawing them again (2 seconds for half an hour), or slices of the file as it
// was, copied when it is to the standard and drawn again when it is not. What
// goes back is one MP4 with its index in front, a still, and the sheets of
// frames the platform's check looks at.

// Limits of the pieces.
const (
	// LongMaxSec: the longest video
	LongMaxSec = 30 * 60
	// a piece the browser made: a minute, some 16 MB
	SegMaxBytes = 40 << 20
	SegMaxParts = 31
	// a slice of the file as it was
	SliceBytes    = 32 << 20
	SliceMaxParts = 128
	// LongRawMaxBytes: the largest file sent as it was
	LongRawMaxBytes = SliceBytes * SliceMaxParts

	longSheetsMax = 16 // 180 frames, 12 a sheet
	longSheetMax  = 2 << 20
	longInfoMax   = 64 << 10
	sheetFrames   = 12

	joinTimeout   = 15 * time.Minute
	renderTimeout = 100 * time.Minute
)

// CodeRender: the pieces cannot be joined, or the file cannot be kept, without
// drawing it again, which was not asked for (LongIn.Render).
const CodeRender = "needs_render"

// Piece is one piece of a video, opened when its turn comes.
type Piece struct {
	Size int64
	Open func() (io.ReadCloser, error)
}

// LongIn says what the pieces are and what to make of them.
type LongIn struct {
	// Segs: each piece is an MP4 of its own; else they are slices of one file
	Segs bool `json:"segs"`
	// Render: it may be drawn again when it must, which takes minutes and
	// waits its turn with the training videos
	Render bool `json:"render"`
	// Start and End are the part of the file to keep, in seconds (End 0: to
	// its end); never of pieces, which are cut already
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// the standard: the short side, frames a second, the bitrate
	MaxSec int `json:"max_sec"`
	Side   int `json:"side"`
	FPS    int `json:"fps"`
	Kbps   int `json:"kbps"`
	// Every: a frame for the check each this many seconds (0: none)
	Every float64 `json:"every"`
	// SheetsOnly: the still and the sheets, no video
	SheetsOnly bool `json:"sheets_only"`
}

func (in LongIn) clean() (LongIn, error) {
	if in.MaxSec <= 0 || in.MaxSec > LongMaxSec {
		in.MaxSec = LongMaxSec
	}
	if in.Side <= 0 {
		in.Side = 720
	}
	if in.FPS <= 0 {
		in.FPS = 30
	}
	if in.Kbps <= 0 {
		in.Kbps = 2000
	}
	ok := func(v float64) bool { return !math.IsNaN(v) && v >= 0 && v <= 1e6 }
	if in.Side < 240 || in.Side > 1080 || in.FPS < 10 || in.FPS > 60 || in.Kbps < 200 || in.Kbps > 8000 ||
		!ok(in.Start) || !ok(in.End) || !ok(in.Every) || (in.End != 0 && in.End-in.Start < 0.5) || (in.Segs && (in.Start != 0 || in.End != 0)) {
		return in, fmt.Errorf("media: bad settings of a video: %+v", in)
	}
	return in, nil
}

// LongVideo is what came out. Body is the MP4 (nil with SheetsOnly), read
// once; Close when done with it.
type LongVideo struct {
	Body   io.Reader
	Poster []byte // a JPEG
	Sheets [][]byte
	LongInfo
	close func()
}

// LongInfo is what is said of a video.
type LongInfo struct {
	Size     int64   `json:"size"`
	Seconds  float64 `json:"seconds"`
	Width    int     `json:"w"`
	Height   int     `json:"h"`
	Audio    bool    `json:"audio"`
	Rendered bool    `json:"rendered"`
	// the sheets: frames in Cols by Rows of CellW by CellH, left to right and
	// down, and when each frame is
	Cols  int       `json:"cols"`
	Rows  int       `json:"rows"`
	CellW int       `json:"cell_w"`
	CellH int       `json:"cell_h"`
	Times []float64 `json:"times"`
}

// Close removes the video's files.
func (v *LongVideo) Close() {
	if v != nil && v.close != nil {
		v.close()
	}
}

// ---- the pieces on their way ----

// framed reads pieces one after the other, each after its length. A request
// reads its body in a goroutine of its own, that may still be at it when the
// answer is here and the body is closed: one at a time (review d70f746
// B49-9: the whole worker went down).
//
// A read that does not end in closeWait has its piece closed under it: the
// store may be stuck in the middle of it, and closing the piece is what ends
// the read (review bea0966 B49-18).
type framed struct {
	mu   sync.Mutex // the reader's, and drop's
	done atomic.Bool
	open atomic.Pointer[pieceOpen]
	left []Piece
	cur  io.Reader
}

// pieceOpen is a piece open for reading, closed once.
type pieceOpen struct {
	r    io.Closer
	once sync.Once
	err  error
}

func (p *pieceOpen) Close() error {
	p.once.Do(func() { p.err = p.r.Close() })
	return p.err
}

// closeWait is how long closing waits for the read under way.
var closeWait = 2 * time.Second

// errShut: read on after it was closed.
var errShut = errors.New("media: the pieces are closed")

// Pieces is the pieces as one stream, each opened when its turn comes. Close
// it: a piece may still be open.
func Pieces(pieces []Piece) io.ReadCloser { return &framed{left: pieces} }

func (f *framed) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		if f.done.Load() {
			return 0, errShut
		}
		if f.cur == nil {
			if len(f.left) == 0 {
				return 0, io.EOF
			}
			pc := f.left[0]
			f.left = f.left[1:]
			r, err := pc.Open()
			if err != nil {
				return 0, err
			}
			var n [8]byte
			binary.BigEndian.PutUint64(n[:], uint64(pc.Size)) // #nosec G115 -- a size is not negative
			f.open.Store(&pieceOpen{r: r})
			if f.done.Load() { // closed while it was opened
				_ = f.drop()
				return 0, errShut
			}
			f.cur = io.MultiReader(bytes.NewReader(n[:]), &exactly{r: r, left: pc.Size})
		}
		n, err := f.cur.Read(p)
		if err == io.EOF {
			_ = f.drop()
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (f *framed) Close() error {
	f.done.Store(true)
	mine := make(chan struct{})
	go func() { f.mu.Lock(); close(mine) }()
	var err error
	select {
	case <-mine:
	case <-time.After(closeWait):
		if p := f.open.Load(); p != nil {
			err = p.Close()
		}
		<-mine
	}
	defer f.mu.Unlock()
	if last := f.drop(); err == nil {
		err = last
	}
	return err
}

// drop closes the piece being read.
func (f *framed) drop() error {
	f.cur = nil
	if p := f.open.Swap(nil); p != nil {
		return p.Close()
	}
	return nil
}

// tooLong says that a video is longer than it may be: than it was said to be,
// most often, which is a number of seconds.
func tooLong(maxSec int) error {
	if maxSec >= 60 && maxSec%60 == 0 {
		return fail(CodeLong, fmt.Sprintf("the video is longer than %d minutes", maxSec/60))
	}
	return fail(CodeLong, fmt.Sprintf("the video is longer than %d seconds", maxSec))
}

// exactly reads the bytes a piece was said to have: fewer or more is an error.
type exactly struct {
	r    io.Reader
	left int64
}

func (e *exactly) Read(p []byte) (int, error) {
	if e.left == 0 {
		var one [1]byte
		if n, _ := e.r.Read(one[:]); n > 0 {
			return 0, errors.New("media: a piece is larger than it was said to be")
		}
		return 0, io.EOF
	}
	if int64(len(p)) > e.left {
		p = p[:e.left]
	}
	n, err := e.r.Read(p)
	e.left -= int64(n)
	if err == io.EOF && e.left > 0 {
		return n, io.ErrUnexpectedEOF
	}
	if err == io.EOF {
		err = nil
	}
	return n, err
}

// takePieces writes the pieces of a stream to dir: a file each, or one file of
// all of them.
func takePieces(dir string, in io.Reader, segs bool) ([]string, error) {
	br := bufio.NewReaderSize(in, 1<<16)
	most, each := SliceMaxParts, int64(SliceBytes)
	if segs {
		most, each = SegMaxParts, SegMaxBytes
	}
	var files []string
	var whole *os.File
	defer func() {
		if whole != nil {
			whole.Close()
		}
	}()
	for i := 0; ; i++ {
		var n [8]byte
		if _, err := io.ReadFull(br, n[:]); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		size := binary.BigEndian.Uint64(n[:])
		if i >= most || size == 0 || size > uint64(each) {
			return nil, fail(CodeBig, "the file is too large")
		}
		f := whole
		if f == nil {
			path := filepath.Join(dir, fmt.Sprintf("p%03d", i))
			var err error
			if f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600); err != nil { // #nosec G304 -- our own directory
				return nil, err
			}
			files = append(files, path)
			if !segs {
				whole = f
			}
		}
		_, err := io.CopyN(f, br, int64(size)) // #nosec G115 -- at most each
		if segs {
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, fail(CodeBad, "no file arrived")
	}
	return files, nil
}

// ---- looking at files ----

// clip is what a file holds.
type clip struct {
	path, format string
	v            vidStream
	a            *audStream
	secs         float64
}

type vidStream struct {
	codec, pix, hash, transfer string
	matrix                     string // how its colours are written (color_space); "" when it does not say
	w, h, rot                  int    // as shown: turned, square pixels
	fps, secs                  float64
	kbps                       int
}

type audStream struct {
	codec, hash string
	rate, chans int
	kbps        int
	secs, from  float64
}

func ratio(s string) float64 {
	a, b, ok := strings.Cut(s, "/")
	if !ok {
		a, b, ok = strings.Cut(s, ":")
	}
	x, err := strconv.ParseFloat(a, 64)
	if err != nil {
		return 0
	}
	if !ok {
		return x
	}
	y, err := strconv.ParseFloat(b, 64)
	if err != nil || y == 0 {
		return 0
	}
	return x / y
}

func looseFloat(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
func looseInt(s string) int       { v, _ := strconv.Atoi(s); return v }

// look reads what a file holds: its first video and its first sound.
func look(ctx context.Context, path string) (*clip, error) {
	head := make([]byte, 64)
	f, err := os.Open(path) // #nosec G304 -- our own directory
	if err != nil {
		return nil, err
	}
	n, _ := io.ReadFull(f, head)
	f.Close()
	c := &clip{path: path, format: container(head[:n])}
	if c.format != "mov" && c.format != "matroska" {
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	out, err := run(ctx, tools.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-f", c.format, "-show_streams", "-show_format",
		"-show_data_hash", "sha256", "-of", "json", path)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	var p struct {
		Streams []struct {
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			W        int    `json:"width"`
			H        int    `json:"height"`
			SAR      string `json:"sample_aspect_ratio"`
			Pix      string `json:"pix_fmt"`
			Transfer string `json:"color_transfer"`
			Matrix   string `json:"color_space"`
			Avg      string `json:"avg_frame_rate"`
			Dur      string `json:"duration"`
			Start    string `json:"start_time"`
			Rate     string `json:"bit_rate"`
			Hash     string `json:"extradata_hash"`
			Sample   string `json:"sample_rate"`
			Chans    int    `json:"channels"`
			Disp     struct {
				Still int `json:"attached_pic"`
			} `json:"disposition"`
			Side []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Dur  string `json:"duration"`
			Rate string `json:"bit_rate"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, err
	}
	c.secs = looseFloat(p.Format.Dur)
	video := false
	for _, s := range p.Streams {
		switch {
		case s.Type == "video" && !video && s.Disp.Still == 0 && s.W > 0 && s.H > 0:
			video = true
			v := vidStream{codec: s.Codec, pix: s.Pix, hash: s.Hash, transfer: s.Transfer, matrix: s.Matrix, w: s.W, h: s.H,
				fps: ratio(s.Avg), secs: looseFloat(s.Dur), kbps: looseInt(s.Rate) / 1000}
			if r := ratio(s.SAR); r > 0.01 && r < 100 && math.Abs(r-1) > 0.01 {
				v.w = int(math.Round(float64(v.w) * r))
				v.pix += "/sar" // never kept as it is
			}
			for _, d := range s.Side {
				if d.Rotation != 0 {
					v.rot = ((int(math.Round(d.Rotation)) % 360) + 360) % 360
				}
			}
			if v.rot == 90 || v.rot == 270 {
				v.w, v.h = v.h, v.w
			}
			if v.secs == 0 {
				v.secs = c.secs
			}
			if v.kbps == 0 {
				v.kbps = looseInt(p.Format.Rate) / 1000
			}
			c.v = v
		case s.Type == "audio" && c.a == nil && s.Codec != "" && s.Codec != "none":
			c.a = &audStream{codec: s.Codec, hash: s.Hash, rate: looseInt(s.Sample), chans: s.Chans, kbps: looseInt(s.Rate) / 1000,
				secs: looseFloat(s.Dur), from: looseFloat(s.Start)}
			if c.a.secs == 0 {
				c.a.secs = c.secs
			}
		}
	}
	if !video {
		return nil, fail(CodeBad, "there is no picture in the file")
	}
	return c, nil
}

// kept: the sound stays as it came.
func (a *audStream) kept() bool {
	return a.codec == "aac" && a.chans <= 2 && a.kbps <= 200 && a.rate >= 16000 && a.rate <= 48000
}

// keyTimes is when the pictures are that a player can start from, and the
// longest time between two of them.
func keyTimes(ctx context.Context, path string) ([]float64, float64, error) {
	out, err := run(ctx, tools.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-select_streams", "v:0",
		"-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", path)
	if err != nil {
		return nil, 0, err
	}
	var keys []float64
	last := 0.0
	for len(out) > 0 {
		var line []byte
		line, out, _ = bytes.Cut(out, []byte("\n"))
		ts, flags, ok := bytes.Cut(bytes.TrimSpace(line), []byte(","))
		if !ok {
			continue
		}
		t, err := strconv.ParseFloat(string(ts), 64)
		if err != nil {
			continue
		}
		last = max(last, t)
		if len(flags) > 0 && flags[0] == 'K' {
			keys = append(keys, t)
		}
	}
	gap := last
	for i, t := range keys {
		next := last
		if i+1 < len(keys) {
			next = keys[i+1]
		}
		if i == 0 {
			gap = t
		}
		gap = max(gap, next-t)
	}
	return keys, gap, nil
}

// ---- making the video ----

var (
	// two joins at a time: each is a few seconds of disk
	joinSlots = make(chan struct{}, 2)
	zscale    struct {
		once sync.Once
		ok   bool
	}
)

// toneMaps says whether ffmpeg can turn HDR into the usual colours here.
func toneMaps() bool {
	zscale.once.Do(func() {
		out, err := exec.Command(tools.ffmpeg, "-hide_banner", "-v", "error", "-filters").Output() // #nosec G204 -- a tool found at start
		zscale.ok = err == nil && bytes.Contains(out, []byte(" zscale ")) && bytes.Contains(out, []byte(" tonemap "))
	})
	return zscale.ok
}

// Long makes a video of its pieces, read one after the other (Pieces).
func (l Local) Long(ctx context.Context, pieces io.Reader, in LongIn) (*LongVideo, error) {
	in, err := in.clean()
	if err != nil {
		return nil, err
	}
	if !l.Recordings(ctx) {
		return nil, fail(CodeNoTools, "this server cannot take videos")
	}
	dir, err := os.MkdirTemp("", "long-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	files, err := takePieces(dir, pieces, in.Segs)
	if err != nil {
		return nil, err
	}
	// the turn is taken once the file is here: a slow store holds nobody up
	done, err := slotWithin(ctx, joinSlots, videoWait)
	if err != nil {
		return nil, err
	}
	free := sync.OnceFunc(done)
	defer free()
	jctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	clips := make([]*clip, len(files))
	total := 0.0
	for i, f := range files {
		if clips[i], err = look(jctx, f); err != nil {
			return nil, err
		}
		total += clips[i].v.secs
	}
	first := clips[0]
	// sure: the file says how long it is. One that does not (a browser's
	// recording often) is cut where it was asked to be: to its end, what was
	// cut off went out (review d70f746 B49-3); its length is seen once made
	sure := in.Segs || first.v.secs > 0
	if !in.Segs {
		if sure && (in.End == 0 || in.End > first.v.secs) {
			in.End = first.v.secs
		}
		if total = 0; in.End > 0 {
			total = in.End - in.Start
		}
	}
	if total > float64(in.MaxSec)+2 {
		return nil, tooLong(in.MaxSec)
	}
	dst, copied := first.path, true
	if !in.SheetsOnly {
		dst = filepath.Join(dir, "out.mp4")
		if copied, err = copyOK(jctx, clips, in); err != nil {
			return nil, err
		}
		if copied {
			if err = copyClips(jctx, dir, clips, dst); err != nil && jctx.Err() == nil {
				copied = false // not to be joined after all
			} else if err != nil {
				return nil, err
			}
		}
		// what was joined is as long as its pieces, picture and sound; if not,
		// it is drawn again
		if copied && total > 0 {
			o, err := look(jctx, dst)
			if err != nil && jctx.Err() != nil {
				return nil, err
			}
			copied = err == nil && math.Abs(o.v.secs-total) <= 1.5
		}
		if !copied {
			if !in.Render {
				return nil, fail(CodeRender, "the video has to be converted first")
			}
			// its turn with the training videos: one at a time
			free()
			cancel()
			rdone, err := slotWithin(ctx, videoSlot, videoWait)
			if err != nil {
				return nil, err
			}
			defer rdone()
			rctx, rcancel := context.WithTimeout(ctx, renderTimeout)
			defer rcancel()
			if err := render(rctx, dir, clips, in, dst); err != nil {
				if rctx.Err() != nil {
					return nil, err
				}
				return nil, fail(CodeBad, "the file could not be read as a video")
			}
			jctx = rctx
		}
		for _, f := range files {
			os.Remove(f)
		}
	}
	out, err := look(jctx, dst)
	if err != nil {
		return nil, err
	}
	d := out.v.secs
	if d < 0.5 {
		return nil, fail(CodeShort, "the video is too short")
	}
	if d > float64(in.MaxSec)+2 {
		return nil, tooLong(in.MaxSec)
	}
	// drawn again and still not as long as the file says: the file is broken
	// (one not recorded to its end), and is no better the next time (review
	// d70f746 B49-10: converted five times over, and "send it again")
	if !in.SheetsOnly && sure && total > 0 && math.Abs(d-total) > 1.5 {
		return nil, fail(CodeBad, fmt.Sprintf("%.2f s came out of %.2f s", d, total))
	}
	v := &LongVideo{LongInfo: LongInfo{Seconds: math.Round(d*1000) / 1000, Width: out.v.w, Height: out.v.h, Audio: out.a != nil, Rendered: !copied}}
	if err := v.pictures(jctx, dir, out, in.Every); err != nil {
		if jctx.Err() != nil {
			return nil, err
		}
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	v.close = func() { os.RemoveAll(dir) }
	if !in.SheetsOnly {
		f, err := os.Open(dst) // #nosec G304 -- our own directory
		if err != nil {
			return nil, err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, err
		}
		v.Body, v.Size = f, st.Size()
		v.close = func() { f.Close(); os.RemoveAll(dir) }
	}
	keep = true
	return v, nil
}

// copyOK says whether the picture can be kept as it came.
func copyOK(ctx context.Context, clips []*clip, in LongIn) (bool, error) {
	a := clips[0].v
	plain := a.codec == "h264" && (a.pix == "yuv420p" || a.pix == "yuvj420p") && a.rot == 0 && a.transfer != "smpte2084" && a.transfer != "arib-std-b67"
	if !plain || min(a.w, a.h) > in.Side+8 || max(a.w, a.h) > in.Side*16/9+16 {
		return false, nil
	}
	for _, c := range clips {
		if c.format != "mov" {
			return false, nil
		}
	}
	if in.Segs {
		// pieces of two encoders do not go into one file: a player told the
		// first one's settings draws the second one's as noise
		for _, c := range clips[1:] {
			if c.v.codec != a.codec || c.v.pix != a.pix || c.v.w != a.w || c.v.h != a.h || c.v.hash != a.hash || c.v.rot != 0 {
				return false, nil
			}
		}
		return true, nil
	}
	if in.Start > 0.01 || a.secs == 0 || in.End < a.secs-0.1 {
		return false, nil
	}
	if a.fps > float64(in.FPS)+1.5 || a.kbps == 0 || a.kbps > in.Kbps*13/10 {
		return false, nil
	}
	// a player must find a picture to start from every few seconds
	keys, gap, err := keyTimes(ctx, clips[0].path)
	if err != nil {
		return false, err
	}
	return len(keys) > 0 && keys[0] < 1 && gap <= 12, nil
}

// listOf writes ffmpeg's list of the clips to join, each as long as secs says;
// the paths are our own.
func listOf(path string, clips []*clip, secs func(*clip) float64) error {
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for _, c := range clips {
		fmt.Fprintf(&b, "file '%s'\nduration %.6f\n", c.path, secs(c))
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func videoSecs(c *clip) float64 { return c.v.secs }

var concatIn = []string{"-protocol_whitelist", "file", "-format_whitelist", "concat,mov,matroska,wav", "-f", "concat", "-safe", "0", "-i"}

// noTags: nothing of where, when and with what it was filmed goes along.
var noTags = []string{"-map_metadata", "-1", "-map_chapters", "-1", "-fflags", "+bitexact", "-dn", "-sn"}

// sound answers the input arguments and the output arguments for the sound
// of the clips joined: kept as it came when it is AAC and as long as the
// picture in every piece, else made again with each piece's sound at its
// place. No input: there is no sound.
func sound(ctx context.Context, dir string, clips []*clip) (inArgs, outArgs []string, err error) {
	var a *audStream
	for _, c := range clips {
		if c.a != nil && a == nil {
			a = c.a
		}
	}
	if a == nil {
		return nil, nil, nil
	}
	keep := true
	drift := 0.0
	for i, c := range clips {
		if c.a == nil || !c.a.kept() || c.a.hash != a.hash || c.a.rate != a.rate || c.a.chans != a.chans || c.a.from > 0.1 {
			keep = false
			break
		}
		drift += c.a.secs - c.v.secs
		// the sound of the last piece may end before its picture
		if i < len(clips)-1 && math.Abs(drift) > 0.1 || drift > 0.5 {
			keep = false
			break
		}
	}
	list := filepath.Join(dir, "a.txt")
	if keep {
		if err := listOf(list, clips, func(c *clip) float64 { return c.a.secs }); err != nil {
			return nil, nil, err
		}
		return append(append([]string{}, concatIn...), list), []string{"-c:a", "copy"}, nil
	}
	for i, c := range clips {
		wav := filepath.Join(dir, fmt.Sprintf("a%03d.wav", i))
		in := []string{"-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo"}
		if c.a != nil {
			in = []string{"-protocol_whitelist", "file", "-f", c.format, "-i", c.path}
		}
		args := append([]string{"-nostdin", "-v", "error", "-y"}, in...)
		args = append(args, "-map", "0:a:0", "-af", "aresample=48000:async=1:first_pts=0,apad", "-t", strconv.FormatFloat(c.v.secs, 'f', 6, 64),
			"-ac", "2", "-c:a", "pcm_s16le", "-f", "wav", wav)
		if _, err := run(ctx, tools.ffmpeg, args...); err != nil {
			return nil, nil, err
		}
	}
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for i := range clips {
		fmt.Fprintf(&b, "file '%s'\n", filepath.Join(dir, fmt.Sprintf("a%03d.wav", i)))
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o600); err != nil {
		return nil, nil, err
	}
	return append(append([]string{}, concatIn...), list), []string{"-c:a", "aac", "-b:a", "128k", "-ac", "2"}, nil
}

// copyClips makes the video without drawing it again.
func copyClips(ctx context.Context, dir string, clips []*clip, dst string) error {
	args := []string{"-nostdin", "-v", "error", "-y"}
	if len(clips) == 1 {
		c := clips[0]
		args = append(args, "-protocol_whitelist", "file", "-f", c.format, "-i", c.path, "-map", "0:v:0", "-map", "0:a:0?", "-c:v", "copy")
		if c.a != nil && !c.a.kept() {
			args = append(args, "-c:a", "aac", "-b:a", "128k", "-ac", "2")
		} else {
			args = append(args, "-c:a", "copy")
		}
	} else {
		list := filepath.Join(dir, "v.txt")
		if err := listOf(list, clips, videoSecs); err != nil {
			return err
		}
		ain, aout, err := sound(ctx, dir, clips)
		if err != nil {
			return err
		}
		args = append(append(args, concatIn...), list)
		args = append(args, ain...)
		args = append(args, "-map", "0:v:0", "-c:v", "copy")
		if ain != nil {
			args = append(append(args, "-map", "1:a:0"), aout...)
		}
	}
	args = append(append(args, noTags...), "-movflags", "+faststart", "-f", "mp4", dst)
	_, err := run(ctx, tools.ffmpeg, args...)
	return err
}

// fit is the size a picture of w by h is shown in: its short side at most
// side, never made larger, both even.
func fit(w, h, side int) (int, int) {
	k := math.Min(1, math.Min(float64(side)/float64(min(w, h)), float64(side)*16/9/float64(max(w, h))))
	even := func(v int) int { return max(2, int(math.Round(float64(v)*k/2))*2) }
	return even(w), even(h)
}

// colours is how the video's colours are written, as ffmpeg's scale names
// it; one that does not say is taken as players take it: the small ones as
// the old televisions', the large ones as HD.
func (v vidStream) colours() string {
	switch v.matrix {
	case "bt709", "fcc", "smpte170m", "smpte240m":
		return v.matrix
	case "bt470bg":
		return "bt470"
	case "bt2020nc", "bt2020c":
		return "bt2020"
	}
	if min(v.w, v.h) < 720 {
		return "smpte170m"
	}
	return "bt709"
}

// render draws the video again to the standard.
func render(ctx context.Context, dir string, clips []*clip, in LongIn, dst string) error {
	c := clips[0]
	for _, x := range clips {
		if x.v.w*x.v.h > c.v.w*c.v.h {
			c = x
		}
	}
	w, h := fit(c.v.w, c.v.h, in.Side)
	kbps := max(300, int(float64(in.Kbps)*math.Min(1, float64(w*h)/float64(in.Side*in.Side*16/9))))
	fps := strconv.Itoa(in.FPS)
	rate := float64(in.FPS)
	if c.v.fps >= 1 && c.v.fps < float64(in.FPS)+0.5 {
		rate = c.v.fps
		fps = strconv.FormatFloat(rate, 'f', 5, 64)
	}
	args := []string{"-nostdin", "-v", "error", "-y"}
	var aout []string
	if in.Segs {
		list := filepath.Join(dir, "v.txt")
		if err := listOf(list, clips, videoSecs); err != nil {
			return err
		}
		ain, out, err := sound(ctx, dir, clips)
		if err != nil {
			return err
		}
		args = append(append(args, concatIn...), list)
		args = append(args, ain...)
		args = append(args, "-map", "0:v:0")
		if ain != nil {
			aout = append([]string{"-map", "1:a:0"}, out...)
		}
	} else {
		if in.Start > 0 {
			args = append(args, "-ss", strconv.FormatFloat(in.Start, 'f', 3, 64))
		}
		limit := float64(in.MaxSec) + 3
		if in.End > 0 {
			limit = math.Min(limit, in.End-in.Start)
		}
		args = append(args, "-t", strconv.FormatFloat(limit, 'f', 3, 64),
			"-protocol_whitelist", "file", "-f", c.format, "-i", c.path, "-map", "0:v:0")
		aout = []string{"-map", "0:a:0?", "-c:a", "aac", "-b:a", "128k", "-ac", "2", "-af", "aresample=async=1:first_pts=0"}
		if c.a == nil {
			aout = nil
		}
	}
	vf := fmt.Sprintf("fps=%s,scale=%d:%d", fps, w, h)
	if (c.v.transfer == "smpte2084" || c.v.transfer == "arib-std-b67") && toneMaps() {
		// a phone's HDR in the usual colours, not washed out
		vf += ",zscale=t=linear:npl=203,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv"
	} else {
		// written the way it is marked below (review d70f746 B49-20: only
		// marked so, the red of a small video came out orange)
		vf += ":in_color_matrix=" + c.v.colours() + ":out_color_matrix=bt709"
	}
	vf += ",setsar=1,format=yuv420p"
	args = append(args, "-vf", vf, "-c:v", "libx264", "-preset", "veryfast", "-crf", "24",
		"-maxrate", strconv.Itoa(kbps)+"k", "-bufsize", strconv.Itoa(kbps*2)+"k",
		"-g", strconv.Itoa(int(math.Round(rate*2))), "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709")
	args = append(append(args, aout...), noTags...)
	args = append(args, "-movflags", "+faststart", "-f", "mp4", dst)
	_, err := run(ctx, tools.ffmpeg, args...)
	return err
}

// pictures takes the still and the sheets of frames out of a video.
func (v *LongVideo) pictures(ctx context.Context, dir string, c *clip, every float64) error {
	jpg := filepath.Join(dir, "poster.jpg")
	at := "0"
	if c.v.secs >= 2 {
		at = "1"
	}
	base := []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file"}
	if _, err := run(ctx, tools.ffmpeg, append(append([]string{}, base...), "-ss", at, "-f", c.format, "-i", c.path, "-frames:v", "1",
		"-vf", "scale='min(960,iw)':-2", "-q:v", "4", "-f", "mjpeg", jpg)...); err != nil {
		return err
	}
	var err error
	if v.Poster, err = os.ReadFile(jpg); err != nil { // #nosec G304 -- our own directory
		return err
	}
	if every <= 0 {
		return nil
	}
	// a short one is looked at more closely: a sheet of it at least
	every = math.Min(every, math.Max(1, c.v.secs/sheetFrames))
	// and a long one no closer than the sheets reach to its end
	every = math.Max(every, c.v.secs/(sheetFrames*longSheetsMax-sheetFrames))
	v.Cols, v.Rows, v.CellW, v.CellH = 4, 3, 320, 180
	if c.v.h > c.v.w {
		v.Cols, v.Rows, v.CellW, v.CellH = 6, 2, 180, 320
	}
	args := append([]string{}, base...)
	var keys []float64
	gap := math.Inf(1)
	if c.format == "mov" {
		if keys, gap, err = keyTimes(ctx, c.path); err != nil {
			return err
		}
	}
	// only the pictures the others are drawn from are read when there are
	// enough of them: half an hour takes seconds, not minutes
	quick := len(keys) > 0 && gap <= math.Max(2.1, every/2)
	if quick {
		args = append(args, "-skip_frame", "nokey")
	}
	if quick {
		// as the filter below picks them
		for i, t := range keys {
			if i == 0 || t-v.Times[len(v.Times)-1] >= every-0.001 {
				v.Times = append(v.Times, t)
			}
		}
	}
	if !quick {
		for t := 0.0; t < c.v.secs-0.05; t += every {
			v.Times = append(v.Times, math.Round(t*10)/10)
		}
	}
	vf := fmt.Sprintf(`select='isnan(prev_selected_t)+gte(t-prev_selected_t\,%.3f)',scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:-1:-1,setsar=1,tile=%dx%d`,
		every-0.001, v.CellW, v.CellH, v.CellW, v.CellH, v.Cols, v.Rows)
	args = append(args, "-f", c.format, "-i", c.path, "-map", "0:v:0", "-vf", vf, "-fps_mode", "vfr", "-frames:v", strconv.Itoa(longSheetsMax),
		"-q:v", "5", "-f", "image2", filepath.Join(dir, "sheet%02d.jpg"))
	if _, err := run(ctx, tools.ffmpeg, args...); err != nil {
		return err
	}
	for i := 1; i <= longSheetsMax; i++ {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("sheet%02d.jpg", i))) // #nosec G304 -- our own directory
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		v.Sheets = append(v.Sheets, b)
	}
	if len(v.Sheets) == 0 {
		return errors.New("media: no frame came out of the video")
	}
	// never more times than there are frames shown
	if most := len(v.Sheets) * sheetFrames; len(v.Times) > most {
		v.Times = v.Times[:most]
	}
	for i := range v.Times {
		v.Times[i] = math.Round(v.Times[i]*10) / 10
	}
	return nil
}

// ---- over the inside network ----

// writeLong sends a video: what is said of it, its still and its sheets, each
// after its length, then the video itself.
func writeLong(w io.Writer, v *LongVideo) error {
	info, err := json.Marshal(struct {
		LongInfo
		Sheets int `json:"sheets"`
	}{v.LongInfo, len(v.Sheets)})
	if err != nil {
		return err
	}
	for _, b := range append([][]byte{info, v.Poster}, v.Sheets...) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b))) // #nosec G115 -- small pictures
		if _, err := w.Write(n[:]); err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	if v.Body != nil {
		_, err = io.Copy(w, v.Body)
	}
	return err
}

// readLong reads what writeLong sent, checked as anything a stranger sends.
func readLong(r io.ReadCloser, in LongIn) (*LongVideo, error) {
	br := bufio.NewReaderSize(r, 1<<16)
	frame := func(max int) ([]byte, error) {
		var n [4]byte
		if _, err := io.ReadFull(br, n[:]); err != nil {
			return nil, err
		}
		size := binary.BigEndian.Uint32(n[:])
		if size < 2 || uint64(size) > uint64(max) { // #nosec G115 -- the limits above
			return nil, errors.New("media: the video that came back is not one")
		}
		b := make([]byte, size)
		_, err := io.ReadFull(br, b)
		return b, err
	}
	b, err := frame(longInfoMax)
	if err != nil {
		return nil, err
	}
	var info struct {
		LongInfo
		Sheets int `json:"sheets"`
	}
	bad := errors.New("media: the video that came back is not one")
	if err := json.Unmarshal(b, &info); err != nil {
		return nil, bad
	}
	v := &LongVideo{LongInfo: info.LongInfo, close: func() { r.Close() }}
	if v.Seconds < 0.5 || v.Seconds > float64(in.MaxSec)+2 || v.Width < 2 || v.Height < 2 || v.Width > 8192 || v.Height > 8192 ||
		info.Sheets < 0 || info.Sheets > longSheetsMax || len(v.Times) > longSheetsMax*sheetFrames || v.Size < 0 || v.Size > videoOutMax ||
		(in.SheetsOnly != (v.Size == 0)) || (info.Sheets > 0 && (v.Cols*v.Rows != sheetFrames || v.CellW < 16 || v.CellH < 16 || v.CellW > 640 || v.CellH > 640)) ||
		(!in.SheetsOnly && max(v.Width, v.Height) > in.Side*16/9+16) {
		return nil, bad
	}
	for i := 0; i <= info.Sheets; i++ {
		p, err := frame(longSheetMax)
		if err != nil {
			return nil, err
		}
		if p[0] != 0xFF || p[1] != 0xD8 {
			return nil, bad
		}
		if i == 0 {
			v.Poster = p
		} else {
			v.Sheets = append(v.Sheets, p)
		}
	}
	if v.Size > 0 {
		head, err := br.Peek(12)
		if err != nil || string(head[4:8]) != "ftyp" {
			return nil, bad
		}
		v.Body = &exactly{r: br, left: v.Size}
	}
	return v, nil
}
